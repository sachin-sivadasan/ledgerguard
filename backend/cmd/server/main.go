package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/sachin-sivadasan/ledgerguard/internal/application/scheduler"
	appservice "github.com/sachin-sivadasan/ledgerguard/internal/application/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/chat"
	chatgraphql "github.com/sachin-sivadasan/ledgerguard/internal/chat/graphql"
	chatapps "github.com/sachin-sivadasan/ledgerguard/internal/chat/modules/apps"
	chatearnings "github.com/sachin-sivadasan/ledgerguard/internal/chat/modules/earnings"
	chatmetrics "github.com/sachin-sivadasan/ledgerguard/internal/chat/modules/metrics"
	chatrisk "github.com/sachin-sivadasan/ledgerguard/internal/chat/modules/risk"
	chatstorehealth "github.com/sachin-sivadasan/ledgerguard/internal/chat/modules/store_health"
	chatsubs "github.com/sachin-sivadasan/ledgerguard/internal/chat/modules/subscriptions"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/currency"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/repository"
	domainservice "github.com/sachin-sivadasan/ledgerguard/internal/domain/service"
	"github.com/sachin-sivadasan/ledgerguard/internal/domain/valueobject"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/config"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/external"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/logging"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/metrics"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/persistence"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue"
	"github.com/sachin-sivadasan/ledgerguard/internal/infrastructure/queue/processors"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/router"
	apikeysvc "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/application/service"
	apikeypersist "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/infrastructure/persistence"
	revenueGraphQL "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/interfaces/graphql"
	apikeyhandler "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/interfaces/http/handler"
	revenueMiddleware "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/interfaces/http/middleware"
	"github.com/sachin-sivadasan/ledgerguard/pkg/crypto"
	"go.uber.org/zap"
)

// version is the build version stamped into structured logs (override via -ldflags).
var version = "dev"

func main() {
	if err := run(); err != nil {
		log.Fatalf("application error: %v", err)
	}
}

func run() error {
	ctx := context.Background()

	// Parse command line flags
	configPath := flag.String("config", "", "Path to config file (yaml)")
	migrateOnly := flag.Bool("migrate-only", false, "Run database migrations to completion, log the resulting schema version, and exit. Used by the dedicated one-shot \"migrate\" compose service; app services wait on it via depends_on: condition: service_completed_successfully instead of each racing Up() at boot.")
	flag.Parse()

	// Allow CONFIG_PATH env var as fallback
	if *configPath == "" {
		*configPath = os.Getenv("CONFIG_PATH")
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// --migrate-only short-circuits everything below: no role parsing, no
	// HTTP server, no queue wiring — just the migration job this flag exists
	// to run, then exit. Kept as a call into a separate function (not inlined
	// here) so the AST boot guard in
	// internal/infrastructure/persistence/schema_boot_guard_test.go, which
	// expects exactly one call to migrator.Up() inside run(), is unaffected.
	if *migrateOnly {
		_, logCleanup := logging.Init(cfg.Log.Level, version)
		defer logCleanup()
		return runMigrateOnly(cfg)
	}

	// Parse and validate the role early. An unrecognised role is an error,
	// not a default, so the process refuses to boot on a typo.
	role, err := parseRole(cfg.Role)
	if err != nil {
		return fmt.Errorf("failed to parse role: %w", err)
	}

	// A dedicated scheduler process that never constructs the daily catch-up
	// scheduler would otherwise boot healthy, pass its health probe and
	// acquire the scheduler lease, while the nightly catch-up silently never
	// fires; a dedicated worker with neither queue flag set would otherwise
	// boot healthy and drain nothing — see requireBootableRoleConfig's own
	// comment for why the predicates are the literal role values and must
	// stay that way.
	if err := requireBootableRoleConfig(role, cfg.Queue.OwnsSync, cfg.Queue.RunsWorkers); err != nil {
		return err
	}

	// Structured logging: install zap globally + redirect the stdlib log into it, so
	// every existing log.Printf becomes structured JSON (ECS fields) immediately.
	_, logCleanup := logging.Init(cfg.Log.Level, version)
	defer logCleanup()

	if *configPath != "" {
		zap.L().Info("loaded config", zap.String("path", *configPath))
	}

	zap.L().Info("process role", zap.String("role", string(role)))

	// F55: Validate() has existed since before this file did, with warnings
	// for a blank DB password, missing Firebase credentials, missing Shopify
	// OAuth secrets, and a missing/short encryption master key — but nothing
	// ever called it, so a misconfigured operator saw a silent boot and a
	// confusing failure downstream instead. Never refused: ADR-068
	// deliberately keeps the process bootable without a database (or with
	// other critical config missing) so an operator can still reach /health
	// and the Revenue API on a host where Postgres is down; turning any of
	// these into a log.Fatalf would reproduce the exact boot loop ADR-068
	// chose against. Placed after logging.Init (so zap.L() actually writes
	// somewhere) and before the database connect below, so these are the
	// first things an operator sees if something is missing.
	//
	// Severity (logConfigWarning, below) tracks warning.IsCritical()
	// (config.go's single criticalConfigFields list), not a blanket Error: a
	// dev box with no Shopify OAuth creds is a healthy configuration, and
	// logging it at Error on every boot would train operators to scroll past
	// Error lines — recreating, with extra noise, the exact silence this
	// task exists to remove. Only database.password /
	// firebase.credentials_file / encryption.master_key are critical enough
	// for Error; everything else is Warn.
	for _, warning := range cfg.Validate() {
		logConfigWarning(warning)
	}

	// Initialize database connection
	var db *persistence.PostgresDB
	db, err = persistence.NewPostgresDB(ctx, cfg.Database.DSN(), int32(cfg.Database.MaxConns), int32(cfg.Database.MinConns))
	if err != nil {
		// I2 (final review): this is the exact branch that sets db = nil
		// below, which healthHandler.WithDatabaseConfigured(db != nil)
		// downstream turns into /health reporting 503 "degraded" (Task 4).
		// It must log at Error, not Warn, so the log and /health agree: an
		// operator grepping logs for Error on a host /health already
		// reports degraded must find this line, not a whisper underneath
		// it. See TestDBConnectFailureLogsAtErrorLikeHealthDegrades in
		// boot_validation_test.go for the guard pinning this.
		zap.L().Error("failed to connect to database", zap.Error(err))
		zap.L().Info("Server will start without database connection")
		// ADR-068: the schema guard below never runs on this path — there is
		// no DB to run it against. That is not a silent bypass of the guard;
		// it is a documented consequence of the (separate, earlier) decision
		// to let the server boot without a database at all. Said plainly so
		// a reader does not mistake "no DB" for "schema verified."
		zap.L().Error("schema guard did not run: no database connection, so the schema was never checked against this binary")
		db = nil
	} else {
		defer db.Close()
		zap.L().Info("Connected to PostgreSQL")

		// Run database migrations
		if cfg.Database.MigrationsPath == "" {
			// ADR-068: same bypass as the no-DB branch above, for the
			// opposite reason — DB is reachable, but no migrations path was
			// configured, so the migrator (and VerifyVersion) never run.
			zap.L().Error("schema guard did not run: MigrationsPath is empty, so the schema was never checked against this binary")
		}
		if cfg.Database.MigrationsPath != "" {
			// migratorErr deliberately does NOT reuse the function-scoped `err`
			// name: run() shadows/reuses `err` for several non-fatal checks
			// elsewhere (Firebase, etc.), and the AST boot guard
			// (schema_boot_guard_test.go) matches `if <name> != nil` by
			// variable name — a shared name would make it also inspect those
			// unrelated, intentionally-non-fatal branches.
			migrator, migratorErr := persistence.NewMigrator(cfg.Database.DSN(), cfg.Database.MigrationsPath)
			if migratorErr != nil {
				// Same policy as migrator.Up()/VerifyVersion below: a migrator
				// that cannot even be constructed means the schema guard did
				// not run, which is the exact defect this guard exists to
				// close. Warn-and-continue let the process boot green having
				// never checked its own schema.
				return fmt.Errorf("failed to initialize migrator: %w", migratorErr)
			} else {
				// I2 (2026-12-26): logged before Up() is invoked, not
				// after, for the same reason runMigrateOnly logs this —
				// golang-migrate's Up() takes a Postgres advisory lock
				// (pg_advisory_lock) before applying anything and blocks on
				// it INDEFINITELY if another migrator process already holds
				// it. EVERY role calls Up() here on every normal boot, not
				// only the one-shot "migrate" compose job: depends_on:
				// condition: service_completed_successfully only serialises
				// the DEPLOY case, where every role service waits on that
				// job's own Up() to finish first. It does nothing for a
				// replica started afterwards — `docker compose --scale
				// ledgerguard-api=2`, the exact exercise multi-instance
				// phase 2 exists to enable — whose new instance calls this
				// Up() itself, racing whatever else might be migrating.
				// Against a schema already at ExpectedSchemaVersion this is
				// a fast no-op; against one a migration is actively
				// applying to, it blocks on this same lock, silently, like
				// a hung boot, unless this line says so first.
				zap.L().Info(migrationLockWaitLogMsg)
				migrateErr := migrator.Up()
				var verifyErr error
				if migrateErr == nil {
					verifyErr = migrator.VerifyVersion(ctx)
				}
				migrator.Close()

				// A failed Up() or a schema still behind the binary after
				// Up() means this process cannot safely serve: it would
				// boot green and fail only on whatever shipped most
				// recently (the defect this guard exists to close). Both
				// are returned from run(), not logged-and-continued.
				if migrateErr != nil {
					return fmt.Errorf("failed to run migrations: %w", migrateErr)
				}
				if verifyErr != nil {
					return fmt.Errorf("refusing to serve: %w", verifyErr)
				}
				zap.L().Info("Database migrations applied successfully")
			}
		}
	}

	// Initialize Firebase Auth (optional - will fail gracefully if not configured)
	var firebaseAuth *external.FirebaseAuthService
	firebaseAuth, err = external.NewFirebaseAuthService(ctx, cfg.Firebase.CredentialsFile, cfg.Firebase.CheckRevoked)
	if err != nil {
		// Error, not Warn: this is not a degraded feature, it is the whole
		// authenticated surface. authMW stays nil below, so NONE of the
		// guarded route groups are registered — while /health stayed green and
		// the Revenue API kept serving, because its key middleware has no
		// Firebase dependency. A rebuilt host looked like a new account (F88).
		//
		// Deliberately still non-fatal: refusing to boot would also take down
		// the Revenue API and the health endpoint an operator needs to see
		// what is wrong. /health now reports it and unregistered /api/v1 paths
		// answer 503 with the reason.
		zap.L().Error("Firebase Auth FAILED to initialize — every authenticated route will be absent from this host",
			zap.String("credentials_file", cfg.Firebase.CredentialsFile),
			zap.String("fix", "ensure firebase-credentials.json exists and is mounted — see docs/DISASTER_RECOVERY.md §2"),
			zap.Error(err))
	} else {
		zap.L().Info("Firebase Auth initialized", zap.Bool("token_revocation_check", cfg.Firebase.CheckRevoked))
	}

	// Initialize Firebase Messaging for push notifications (optional)
	var firebaseMessaging *external.FirebaseMessagingService
	if cfg.Firebase.CredentialsFile != "" {
		firebaseMessaging, err = external.NewFirebaseMessagingService(ctx, cfg.Firebase.CredentialsFile)
		if err != nil {
			zap.L().Warn("Firebase Messaging not configured", zap.Error(err))
			zap.L().Info("Push notifications will not work")
		} else {
			zap.L().Info("Firebase Messaging initialized")
		}
	}

	// Initialize encryption
	var encryptor *crypto.AESEncryptor
	if cfg.Encryption.MasterKey != "" {
		encryptor, err = crypto.NewAESEncryptor([]byte(cfg.Encryption.MasterKey))
		if err != nil {
			zap.L().Warn("Failed to initialize encryption", zap.Error(err))
		} else {
			zap.L().Info("Encryption initialized")
		}
	}

	// Initialize Redis client (optional — for queue-based sync)
	var redisClient *redis.Client
	if cfg.Queue.Enabled && cfg.Redis.Addr != "" {
		redisClient, err = queue.NewRedisClient(ctx, cfg.Redis)
		if err != nil {
			zap.L().Warn("Redis not available", zap.Error(err))
			zap.L().Warn("Queue-based sync requires Redis — install and start Redis to enable")
			redisClient = nil
		}
	}

	// Metrics registry (Task 8). Built unconditionally — the two instruments
	// that don't depend on redis (RateLimitWaitSeconds, FullSyncDuration)
	// always exist, so partnerClient and the full-sync processor always have
	// something to report to, whether or not /metrics ends up reachable
	// (that depends on InternalMW, decided far below at router wiring).
	metricsRegistry := metrics.NewRegistry()
	if redisClient != nil {
		metricsRegistry.RegisterQueueDepth(redisClient, map[string]string{
			queue.RegularQueueKey:  "regular",
			queue.FullSyncQueueKey: "full_sync",
		})
	}

	// schedulerLocks is the lease store that makes MORE THAN ONE scheduler-role
	// instance safe: Role.RunsSchedulers() decides whether this process is in
	// the running at all, and the lease decides which of those instances is the
	// active one. Constructed here, before any scheduler, because the
	// notification scheduler is wired several hundred lines before the queue's
	// own lock manager exists.
	//
	// nil when Redis is absent (queue disabled). The schedulers then fall back
	// to their own unleased loops, which is correct for the single-instance
	// deployment that configuration describes -- there is nothing to exclude.
	// Running N instances with Redis off is the one unsafe combination, and it
	// is logged as such at every scheduler start.
	var schedulerLocks *queue.LockManager
	if redisClient != nil {
		schedulerLocks = queue.NewLockManager(redisClient)
	}

	// leasedSchedulers collects every LeasedScheduler for the shutdown drain.
	var leasedSchedulers []*scheduler.LeasedScheduler

	// startLeased starts work behind the named lease when Redis is available,
	// and falls back to fallback() (the scheduler's own loop) when it is not.
	// installGate, when non-nil, receives the predicate the wrapped scheduler
	// must consult BETWEEN units of work inside a pass. It is installed before
	// Start, and deliberately not in the unleased fallback: with no lease there
	// is nothing to lose mid-pass.
	startLeased := func(name string, interval time.Duration, work func(context.Context), installGate func(func() bool), fallback func()) {
		if schedulerLocks == nil {
			zap.L().Warn("scheduler started WITHOUT a lease (Redis unavailable): safe for one instance only",
				zap.String("scheduler", name))
			fallback()
			return
		}
		ls := scheduler.NewLeasedScheduler(name, schedulerLocks, interval, work)
		if installGate != nil {
			installGate(ls.HoldsLease)
		}
		if err := ls.Start(ctx); err != nil {
			// A refusal here means the wiring is wrong, not that the lease is
			// contended (standing by is a silent, normal outcome). Falling back
			// to the unleased loop would start on every instance, so this
			// starts nothing at all.
			zap.L().Error("refusing to start scheduler: leased wrapper rejected the wiring",
				zap.String("scheduler", name), zap.Error(err))
			return
		}
		leasedSchedulers = append(leasedSchedulers, ls)
	}

	// Initialize repositories
	var userRepo *persistence.PostgresUserRepository
	var partnerRepo *persistence.PostgresPartnerAccountRepository
	var appRepo *persistence.PostgresAppRepository
	var txRepo *persistence.PostgresTransactionRepository
	var subscriptionRepo *persistence.PostgresSubscriptionRepository
	var planLabelRepo *persistence.PostgresPlanLabelRepository
	var snapshotRepo *persistence.PostgresDailyMetricsSnapshotRepository
	var shopRepo *persistence.PostgresShopRepository
	var billingSubRepo *persistence.PostgresBillingSubscriptionRepository
	var reviewRepo *persistence.PostgresAppReviewRepository
	var syncJobRepo *persistence.PostgresSyncJobRepository
	var appEventRepo *persistence.PostgresAppEventRepository
	var subscriptionEventRepo *persistence.PostgresSubscriptionEventRepository
	var adminRepo repository.AdminRepository

	if db != nil {
		userRepo = persistence.NewPostgresUserRepository(db.Pool)
		partnerRepo = persistence.NewPostgresPartnerAccountRepository(db.Pool)
		appRepo = persistence.NewPostgresAppRepository(db.Pool)
		txRepo = persistence.NewPostgresTransactionRepository(db.Pool)
		subscriptionRepo = persistence.NewPostgresSubscriptionRepository(db.Pool)
		planLabelRepo = persistence.NewPostgresPlanLabelRepository(db.Pool)
		snapshotRepo = persistence.NewPostgresDailyMetricsSnapshotRepository(db.Pool)
		shopRepo = persistence.NewPostgresShopRepository(db.Pool)
		billingSubRepo = persistence.NewPostgresBillingSubscriptionRepository(db.Pool)
		reviewRepo = persistence.NewPostgresAppReviewRepository(db.Pool)
		syncJobRepo = persistence.NewPostgresSyncJobRepository(db.Pool)
		appEventRepo = persistence.NewPostgresAppEventRepository(db.Pool)
		subscriptionEventRepo = persistence.NewPostgresSubscriptionEventRepository(db.Pool)
		adminRepo = persistence.NewPostgresAdminRepository(db.Pool)
	}

	// Initialize event tracker (Mixpanel or Noop)
	var tracker domainservice.EventTracker
	if cfg.Mixpanel.Token != "" {
		tracker = external.NewMixpanelClient(cfg.Mixpanel.Token)
		zap.L().Info("Mixpanel event tracker initialized")
	} else {
		tracker = external.NewNoopTracker()
		zap.L().Info("Event tracker: noop (MIXPANEL_TOKEN not set)")
	}

	// Initialize handlers
	// F52: db is a typed *persistence.PostgresDB, possibly nil on the
	// unparseable-DSN boot path above. Passed straight into NewHealthHandler,
	// a nil pointer still makes the DBChecker interface non-nil, so Health's
	// old h.db != nil check was true and Ping ran on a nil receiver.
	// WithDatabaseConfigured(db != nil) doesn't clear anything — it tells
	// Health to check dbReported/dbConfigured before ever touching h.db, so
	// a configured-but-absent database short-circuits around Ping (and the
	// nil receiver) entirely and reports degraded instead. See its doc
	// comment in health.go.
	healthHandler := handler.NewHealthHandler(db).WithDatabaseConfigured(db != nil)
	meHandler := handler.NewMeHandler(handler.SessionPolicy{
		IdleTimeoutMinutes: cfg.Session.IdleTimeoutMinutes,
		WarnBeforeSeconds:  cfg.Session.WarnBeforeSeconds,
	})
	var logoutHandler *handler.LogoutHandler
	if firebaseAuth != nil {
		logoutHandler = handler.NewLogoutHandler(firebaseAuth)
	}

	var manualTokenHandler *handler.ManualTokenHandler
	if encryptor != nil && partnerRepo != nil {
		manualTokenHandler = handler.NewManualTokenHandler(encryptor, partnerRepo)
		zap.L().Info("Manual token handler initialized")
	}

	var integrationStatusHandler *handler.IntegrationStatusHandler
	if partnerRepo != nil {
		integrationStatusHandler = handler.NewIntegrationStatusHandler(partnerRepo)
		zap.L().Info("Integration status handler initialized")
	}

	// Initialize Shopify Partner client for fetching apps with rate limiting
	partnerClientOpts := []external.ShopifyPartnerClientOption{
		external.WithRequestsPerSecond(cfg.Shopify.RateLimitRPS),
		external.WithRateLimitWaitMetric(metricsRegistry.RateLimitWaitSeconds),
	}
	if cfg.Shopify.PartnerAPIURL != "" {
		partnerClientOpts = append(partnerClientOpts, external.WithBaseURL(cfg.Shopify.PartnerAPIURL))
	}
	// A fleet-wide (Redis-backed) limiter replaces the legacy in-process one
	// whenever Redis is available. Two apps belonging to the same partner
	// org sync concurrently by design (the sync lock is keyed by app, the
	// rate limiter by org — see PartnerRateLimiter's doc comment), so with
	// more than one process the in-process bucket alone is no longer
	// correct. redisClient == nil (ROLE=all / local dev / no Redis
	// configured) keeps the legacy behavior.
	if redisClient != nil {
		burst := max(int(cfg.Shopify.RateLimitRPS), 1)
		partnerClientOpts = append(partnerClientOpts, external.WithPartnerRateLimiter(
			external.NewRedisRateLimiter(redisClient, cfg.Shopify.RateLimitRPS, burst,
				external.WithRedisRateLimiterMetric(metricsRegistry.RateLimitWaitSeconds),
			),
		))
	}
	partnerClient := external.NewShopifyPartnerClient(partnerClientOpts...)

	var appHandler *handler.AppHandler
	if partnerRepo != nil && appRepo != nil && encryptor != nil {
		appHandler = handler.NewAppHandler(partnerClient, partnerRepo, appRepo, encryptor)
		appHandler.SetTracker(tracker)
		if syncJobRepo != nil {
			// Populates sync_status/last_sync_at on ListApps from the latest
			// full_sync job per app (F49) — without this, the Flutter client's
			// defaults ('synced' / null) make the badge always green.
			appHandler.SetSyncJobRepo(syncJobRepo)
		}
		zap.L().Info("App handler initialized with Partner client")
	}

	// Initialize metrics aggregation service and handler
	var metricsHandler *handler.MetricsHandler
	if snapshotRepo != nil && appRepo != nil && partnerRepo != nil && txRepo != nil {
		metricsEngine := domainservice.NewMetricsEngine()
		metricsAggregator := appservice.NewMetricsAggregationService(snapshotRepo, txRepo, metricsEngine)
		metricsHandler = handler.NewMetricsHandler(metricsAggregator, appRepo, partnerRepo)
		// Supplies the display currency: the snapshot stores cents with no
		// currency column, so the unit comes from the subscriptions.
		if subscriptionRepo != nil {
			metricsHandler.SetSubscriptionRepo(subscriptionRepo)
		}
		metricsHandler.SetTrendProvider(metricsAggregator)
		zap.L().Info("Metrics handler initialized with aggregation service")
	} else {
		// Fallback to a handler with no aggregator. Every metrics route then answers
		// 503 rather than inventing figures — the fabrication this used to fall back
		// on was deleted in ADR-055.
		metricsHandler = handler.NewMetricsHandler(nil, appRepo, partnerRepo)
		zap.L().Info("Metrics handler initialized (without aggregator)")
	}
	if metricsHandler != nil {
		metricsHandler.SetTracker(tracker)
	}

	// Initialize sync service and handler
	var syncService *appservice.SyncService
	var syncHandler *handler.SyncHandler
	var syncScheduler *scheduler.SyncScheduler
	var notificationScheduler *scheduler.NotificationScheduler
	// Hoisted out of the block below so the demo seeder can reuse the same rebuild
	// path a real sync uses — the demo app's numbers must come from the production
	// ledger, not from a second code path.
	var ledgerService *domainservice.LedgerService

	if txRepo != nil && appRepo != nil && partnerRepo != nil && encryptor != nil && subscriptionRepo != nil {
		// Initialize ledger service for rebuilding after sync
		ledgerService = domainservice.NewLedgerService(txRepo, subscriptionRepo)
		if snapshotRepo != nil {
			ledgerService = ledgerService.WithSnapshotRepository(snapshotRepo)
		}

		// Initialize sync service with Shopify Partner client for live transaction fetching
		syncService = appservice.NewSyncService(
			partnerClient, // ShopifyPartnerClient implements TransactionFetcher
			txRepo,
			appRepo,
			partnerRepo,
			encryptor,
			ledgerService,
		)

		// Wire subscription repo for status enrichment and brand fetch
		syncService = syncService.WithSubscriptionRepo(subscriptionRepo)

		// Wire shop brand fetcher for logo sync
		if shopRepo != nil {
			storefrontClient := external.NewShopifyStorefrontClient(cfg.Shopify.StorefrontBaseURL)
			syncService = syncService.WithShopBrandFetcher(storefrontClient, shopRepo)
			zap.L().Info("Shop brand fetcher initialized")
		}

		// Wire review scraper for app store review sync
		if reviewRepo != nil {
			syncAppStoreScraper := external.NewShopifyAppStoreClient()
			syncService = syncService.WithReviewScraper(syncAppStoreScraper, reviewRepo)
			zap.L().Info("Review scraper initialized for sync")
		}

		// SyncService has no lock manager (ADR-073). While the queue owns
		// syncing, this legacy route must refuse rather than race the
		// queue's locked path for the same app. QueueOwnsSync is a required
		// argument precisely so this cannot be forgotten.
		syncHandler = handler.NewSyncHandler(syncService, partnerRepo, appRepo,
			handler.QueueOwnsSync(cfg.Queue.OwnsSync))
		zap.L().Info("Sync handler initialized")

		// Initialize and start scheduler (skip if queue-based sync owns
		// syncing for this deployment, or if this process runs the queue's
		// worker pools itself). SyncScheduler.Start always errors (ADR-073 —
		// SyncService has no lock manager), so reaching the call below is
		// fatal at boot: this condition must therefore be true (skip) for
		// EVERY config where something else already handles sync, including
		// a future ROLE=api process with OwnsSync=true, RunsWorkers=false —
		// keying this on RunsWorkers alone would call Start() for exactly
		// that config and crash it at boot, which is the defect this task
		// exists to remove.
		if !cfg.Queue.OwnsSync && !cfg.Queue.RunsWorkers {
			syncScheduler = scheduler.NewSyncScheduler(syncService, partnerRepo)
			if err := syncScheduler.Start(ctx); err != nil {
				return err
			}
			zap.L().Info("Sync scheduler started (12-hour interval)")
		} else if redisClient == nil {
			zap.L().Warn("Sync scheduler skipped — queue enabled but Redis unavailable; no background sync will run")
		} else {
			zap.L().Info("Sync scheduler skipped — queue-based sync handles scheduling")
		}
	}

	// Initialize subscription handler
	var subscriptionHandler *handler.SubscriptionHandler
	if subscriptionRepo != nil && partnerRepo != nil && appRepo != nil {
		subscriptionHandler = handler.NewSubscriptionHandler(subscriptionRepo, partnerRepo, appRepo)
		if shopRepo != nil {
			subscriptionHandler.SetShopRepo(shopRepo)
		}
		// Payment history and risk timeline are served by the detail service. Without
		// this the two routes answer 503 — they were registered but unwired (F145).
		if txRepo != nil && subscriptionEventRepo != nil {
			subscriptionHandler.SetDetailService(appservice.NewSubscriptionDetailService(
				subscriptionRepo, txRepo, subscriptionEventRepo,
			))
			zap.L().Info("Subscription detail service initialized")
		} else {
			zap.L().Warn("Subscription detail service skipped — transaction or event repo unavailable; /history and /risk-timeline will return 503")
		}
		zap.L().Info("Subscription handler initialized")
	}

	// Initialize store health handler
	var storeHealthHandler *handler.StoreHealthHandler
	if subscriptionRepo != nil && txRepo != nil && partnerRepo != nil && appRepo != nil {
		storeHealthHandler = handler.NewStoreHealthHandler(subscriptionRepo, txRepo, partnerRepo, appRepo)
		if shopRepo != nil {
			storeHealthHandler.SetShopRepo(shopRepo)
		}
		zap.L().Info("Store health handler initialized")
	}

	// Initialize revenue (earnings timeline) handler
	var revenueHandler *handler.RevenueHandler
	if db != nil && partnerRepo != nil && appRepo != nil {
		revenueRepo := persistence.NewPostgresRevenueRepository(db.Pool)
		revenueSvc := appservice.NewRevenueMetricsServiceWithTransactions(revenueRepo, txRepo)
		revenueHandler = handler.NewRevenueHandler(revenueSvc, partnerRepo, appRepo)
		zap.L().Info("Revenue handler initialized")
	}

	// Initialize fee handler
	var feeHandler *handler.FeeHandler
	if appRepo != nil && partnerRepo != nil && txRepo != nil {
		feeService := domainservice.NewFeeVerificationService()
		feeHandler = handler.NewFeeHandler(appRepo, partnerRepo, txRepo, feeService)
		zap.L().Info("Fee handler initialized")
	}

	// Initialize transaction handler
	var transactionHandler *handler.TransactionHandler
	if txRepo != nil && partnerRepo != nil && appRepo != nil {
		transactionHandler = handler.NewTransactionHandler(txRepo, partnerRepo, appRepo)
		zap.L().Info("Transaction handler initialized")
	}

	// Initialize store handler
	var storeHandler *handler.StoreHandler
	if subscriptionRepo != nil && txRepo != nil && partnerRepo != nil && appRepo != nil {
		// Guard against a typed-nil interface: only pass the event repo when it
		// was actually constructed, so the handler's nil check behaves.
		var storeEventRepo repository.AppEventRepository
		if appEventRepo != nil {
			storeEventRepo = appEventRepo
		}
		storeHandler = handler.NewStoreHandler(subscriptionRepo, txRepo, storeEventRepo, partnerRepo, appRepo)
		zap.L().Info("Store handler initialized")
	}

	// Initialize event handler
	var eventHandler *handler.EventHandler
	if appEventRepo != nil && partnerRepo != nil && appRepo != nil {
		eventHandler = handler.NewEventHandler(appEventRepo, partnerRepo, appRepo, subscriptionRepo)
		zap.L().Info("Event handler initialized")
	}

	// Initialize cohort handler
	var cohortHandler *handler.CohortHandler
	if subscriptionRepo != nil && appRepo != nil && partnerRepo != nil {
		cohortHandler = handler.NewCohortHandler(subscriptionRepo, appRepo, partnerRepo)
		zap.L().Info("Cohort handler initialized")
	}

	// Initialize forecast handler
	var forecastHandler *handler.ForecastHandler
	if snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		forecastHandler = handler.NewForecastHandler(snapshotRepo, appRepo, partnerRepo)
		zap.L().Info("Forecast handler initialized")
	}

	// Initialize revenue-at-risk report handler
	var revenueAtRiskHandler *handler.RevenueAtRiskHandler
	if subscriptionRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		revenueAtRiskHandler = handler.NewRevenueAtRiskHandler(subscriptionRepo, snapshotRepo, appRepo, partnerRepo)
		zap.L().Info("Revenue at Risk handler initialized")
	}

	// Initialize churn report handler
	var churnHandler *handler.ChurnHandler
	if subscriptionRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil && txRepo != nil {
		churnHandler = handler.NewChurnHandler(subscriptionRepo, snapshotRepo, appRepo, partnerRepo, txRepo)
		zap.L().Info("Churn handler initialized")
	}

	// Initialize retention/renewal report handler
	var retentionHandler *handler.RetentionHandler
	if subscriptionRepo != nil && snapshotRepo != nil && appEventRepo != nil && appRepo != nil && partnerRepo != nil {
		retentionHandler = handler.NewRetentionHandler(subscriptionRepo, snapshotRepo, appEventRepo, appRepo, partnerRepo)
		// F28: Retention-by-Plan groups by the raw (live-data-empty)
		// Subscription.PlanName without this — same plan-label system as
		// Active Customers/Customer Insights/Subscriptions below.
		retentionHandler.SetPlanLabelRepo(planLabelRepo)
		zap.L().Info("Retention handler initialized")
	}

	// Initialize MRR report handler
	var mrrReportHandler *handler.MRRReportHandler
	if subscriptionRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		mrrReportHandler = handler.NewMRRReportHandler(subscriptionRepo, snapshotRepo, appRepo, partnerRepo)
		// F28: MRR-by-Plan groups by the raw (live-data-empty)
		// Subscription.PlanName without this.
		mrrReportHandler.SetPlanLabelRepo(planLabelRepo)
		zap.L().Info("MRR report handler initialized")
	}

	var activeCustomersReportHandler *handler.ActiveCustomersReportHandler
	if subscriptionRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		activeCustomersReportHandler = handler.NewActiveCustomersReportHandler(subscriptionRepo, snapshotRepo, appRepo, partnerRepo, planLabelRepo)
		zap.L().Info("Active Customers report handler initialized")
	}

	// Initialize earnings report handler
	var earningsReportHandler *handler.EarningsReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		earningsReportHandler = handler.NewEarningsReportHandler(txRepo, appRepo, partnerRepo)
		zap.L().Info("Earnings report handler initialized")
	}

	// Initialize payout schedule report handler (Archetype D — schedule/timeline)
	var payoutScheduleReportHandler *handler.PayoutScheduleReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		payoutScheduleReportHandler = handler.NewPayoutScheduleReportHandler(txRepo, appRepo, partnerRepo)
		zap.L().Info("Payout schedule report handler initialized")
	}

	// Initialize payout history report handler (Archetype D — completed payouts)
	var payoutHistoryReportHandler *handler.PayoutHistoryReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		payoutHistoryReportHandler = handler.NewPayoutHistoryReportHandler(txRepo, appRepo, partnerRepo)
		zap.L().Info("Payout history report handler initialized")
	}

	// Initialize revenue mix report handler
	var revenueMixReportHandler *handler.RevenueMixReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		revenueMixReportHandler = handler.NewRevenueMixReportHandler(txRepo, appRepo, partnerRepo)
		zap.L().Info("Revenue mix report handler initialized")
	}

	// Initialize usage & one-time charges report handler
	var usageReportHandler *handler.UsageReportHandler
	if txRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		usageReportHandler = handler.NewUsageReportHandler(txRepo, snapshotRepo, appRepo, partnerRepo)
		zap.L().Info("Usage report handler initialized")
	}

	// Initialize subscriptions (ARPU / LTV) report handler (Archetype B — composition)
	var subscriptionsReportHandler *handler.SubscriptionsReportHandler
	if subscriptionRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		subscriptionsReportHandler = handler.NewSubscriptionsReportHandler(subscriptionRepo, snapshotRepo, appRepo, partnerRepo, planLabelRepo)
		zap.L().Info("Subscriptions report handler initialized")
	}

	// Initialize usage trends report handler (Archetype A — weekly momentum, no snapshot repo)
	var usageTrendsReportHandler *handler.UsageTrendsReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		usageTrendsReportHandler = handler.NewUsageTrendsReportHandler(txRepo, appRepo, partnerRepo)
		zap.L().Info("Usage trends report handler initialized")
	}

	// Initialize uninstall context report handler
	var uninstallContextHandler *handler.UninstallContextHandler
	if subscriptionRepo != nil && appEventRepo != nil && appRepo != nil && partnerRepo != nil {
		uninstallContextHandler = handler.NewUninstallContextHandler(subscriptionRepo, appEventRepo, appRepo, partnerRepo)
		zap.L().Info("Uninstall context handler initialized")
	}

	// Initialize installs report handler (Growth, Archetype A — install/uninstall trend)
	var installsReportHandler *handler.InstallsReportHandler
	if subscriptionRepo != nil && appEventRepo != nil && appRepo != nil && partnerRepo != nil {
		installsReportHandler = handler.NewInstallsReportHandler(subscriptionRepo, appEventRepo, appRepo, partnerRepo)
		zap.L().Info("Installs report handler initialized")
	}

	// Initialize fee audit report handler (Guard — actual vs expected Shopify fees)
	var feeAuditReportHandler *handler.FeeAuditReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		feeAuditReportHandler = handler.NewFeeAuditReportHandler(txRepo, appRepo, partnerRepo, domainservice.NewFeeVerificationService())
		zap.L().Info("Fee audit report handler initialized")
	}

	var ledgerReconReportHandler *handler.LedgerReconciliationReportHandler
	if txRepo != nil && appRepo != nil && partnerRepo != nil {
		ledgerReconReportHandler = handler.NewLedgerReconciliationReportHandler(txRepo, appRepo, partnerRepo, domainservice.NewFeeVerificationService())
		zap.L().Info("Ledger reconciliation report handler initialized")
	}

	var customerInsightsReportHandler *handler.CustomerInsightsReportHandler
	if subscriptionRepo != nil && appRepo != nil && partnerRepo != nil {
		customerInsightsReportHandler = handler.NewCustomerInsightsReportHandler(subscriptionRepo, appRepo, partnerRepo, planLabelRepo)
		zap.L().Info("Customer insights report handler initialized")
	}

	var planLabelHandler *handler.PlanLabelHandler
	if subscriptionRepo != nil && planLabelRepo != nil && appRepo != nil && partnerRepo != nil {
		planLabelHandler = handler.NewPlanLabelHandler(subscriptionRepo, planLabelRepo, appRepo, partnerRepo)
		zap.L().Info("Plan label handler initialized")
	}

	var mobileReviewsHandler *handler.MobileReviewsHandler
	if db != nil && appRepo != nil && partnerRepo != nil {
		mobileLinksRepo := persistence.NewPostgresMobileLinksRepository(db.Pool)
		mobileReviewsHandler = handler.NewMobileReviewsHandler(
			mobileLinksRepo, external.NewMobileStoreClient(), appRepo, partnerRepo)
		zap.L().Info("Mobile reviews handler initialized")
	}

	// Initialize activation report handler (Growth, Archetype E — install→paid funnel)
	var activationReportHandler *handler.ActivationReportHandler
	if subscriptionRepo != nil && appEventRepo != nil && appRepo != nil && partnerRepo != nil {
		activationReportHandler = handler.NewActivationReportHandler(subscriptionRepo, appEventRepo, appRepo, partnerRepo)
		zap.L().Info("Activation report handler initialized")
	}

	// Initialize net-new subscriptions report handler (Growth, Archetype A — new vs churned)
	var netNewSubsReportHandler *handler.NetNewSubsReportHandler
	if subscriptionRepo != nil && appRepo != nil && partnerRepo != nil {
		netNewSubsReportHandler = handler.NewNetNewSubsReportHandler(subscriptionRepo, appRepo, partnerRepo, planLabelRepo)
		zap.L().Info("Net-new subscriptions report handler initialized")
	}

	// Initialize risk handler
	var riskHandler *handler.RiskHandler
	if subscriptionRepo != nil && partnerRepo != nil && appRepo != nil {
		riskRiskEngine := domainservice.NewRiskEngine()
		var riskEventRepo repository.AppEventRepository
		if appEventRepo != nil {
			riskEventRepo = appEventRepo
		}
		riskHandler = handler.NewRiskHandler(subscriptionRepo, riskEventRepo, partnerRepo, appRepo, riskRiskEngine)
		zap.L().Info("Risk handler initialized")
	}

	// Initialize API key service and handler
	var apiKeyHandler *apikeyhandler.APIKeyHandler
	var apiKeySvc *apikeysvc.APIKeyService
	if db != nil {
		apiKeyRepo := apikeypersist.NewPostgresAPIKeyRepository(db.Pool)
		apiKeySvc = apikeysvc.NewAPIKeyService(apiKeyRepo)
		apiKeyHandler = apikeyhandler.NewAPIKeyHandler(apiKeySvc)
		zap.L().Info("API key handler initialized")
	}

	// Initialize Revenue API handlers and middleware (external API, API key auth)
	var subscriptionStatusHandler *apikeyhandler.SubscriptionStatusHandler
	var usageStatusHandler *apikeyhandler.UsageStatusHandler
	var revenueAPIGraphQLHandler *revenueGraphQL.Handler
	var apiKeyAuthMW *revenueMiddleware.APIKeyAuth
	var rateLimiterMW *revenueMiddleware.RateLimiter
	var auditLoggerMW *revenueMiddleware.AuditLogger
	var readModelBuilder *apikeysvc.ReadModelBuilder
	var auditPruners []appservice.NamedAuditPruner // S7: audit-retention prune targets
	// Hoisted so disabling demo mode can clear the Revenue API's read model. Its
	// app_id had no foreign key before migration 000050, so nothing cascaded demo
	// rows away — and this is the table the PUBLIC API serves from.
	var subStatusRepo *apikeypersist.PostgresSubscriptionStatusRepository

	if db != nil && apiKeySvc != nil && appRepo != nil && partnerRepo != nil {
		subStatusRepo = apikeypersist.NewPostgresSubscriptionStatusRepository(db.Pool)
		usageStatusRepo := apikeypersist.NewPostgresUsageStatusRepository(db.Pool)
		auditLogRepo := apikeypersist.NewPostgresAuditLogRepository(db.Pool)
		auditPruners = append(auditPruners, appservice.NamedAuditPruner{Name: "api_audit_log", Prune: auditLogRepo.DeleteOlderThan})

		subStatusSvc := apikeysvc.NewSubscriptionStatusService(subStatusRepo, appRepo, partnerRepo)
		usageStatusSvc := apikeysvc.NewUsageStatusService(usageStatusRepo, subStatusRepo, appRepo, partnerRepo)

		subscriptionStatusHandler = apikeyhandler.NewSubscriptionStatusHandler(subStatusSvc)
		usageStatusHandler = apikeyhandler.NewUsageStatusHandler(usageStatusSvc)
		revenueAPIGraphQLHandler = revenueGraphQL.NewHandler(revenueGraphQL.NewResolver(subStatusSvc, usageStatusSvc))

		apiKeyAuthMW = revenueMiddleware.NewAPIKeyAuth(apiKeySvc)
		// Prefer the shared Redis store so per-key limits hold across instances;
		// fall back to in-memory (single-instance only) when Redis isn't configured.
		var rateLimitStore revenueMiddleware.RateLimitStore = revenueMiddleware.NewInMemoryRateLimitStore()
		if redisClient != nil {
			rateLimitStore = revenueMiddleware.NewRedisRateLimitStore(redisClient)
			zap.L().Info("Revenue API rate limiter using Redis (multi-instance safe)")
		} else {
			zap.L().Info("Revenue API rate limiter using in-memory store (single-instance only)")
		}
		rateLimiterMW = revenueMiddleware.NewRateLimiter(rateLimitStore, 60, 60)
		auditLoggerMW = revenueMiddleware.NewAuditLogger(auditLogRepo)

		// Build read model builder for populating Revenue API tables after sync
		if subscriptionRepo != nil && txRepo != nil {
			readModelBuilder = apikeysvc.NewReadModelBuilder(subscriptionRepo, txRepo, subStatusRepo, usageStatusRepo)
		}

		zap.L().Info("Revenue API handlers initialized (subscriptions, usages, graphql)")
	}

	// Wire read model builder into sync service (for direct sync path)
	if readModelBuilder != nil && syncService != nil {
		syncService = syncService.WithReadModelBuilder(readModelBuilder)
	}

	// Initialize demo mode (a seeded app, not fabricated numbers)
	var demoHandler *handler.DemoHandler
	if appRepo != nil && txRepo != nil && partnerRepo != nil && ledgerService != nil {
		if snapshotRepo == nil {
			// Without a snapshot repository BOTH of the rebuild's snapshot paths
			// silently no-op, so the demo app would seed with zero metrics: a
			// dashboard of flat zeros that reads as a real app with no customers.
			zap.L().Warn("Demo mode disabled: no snapshot repository, so a seeded app would have no metrics")
		} else {
			// subStatusRepo may be nil when the Revenue API is not configured; the
			// service treats that as "no read model to clear".
			var readModelCleaner appservice.DemoReadModelCleaner
			if subStatusRepo != nil {
				readModelCleaner = subStatusRepo
			}
			demoService := appservice.NewDemoService(appRepo, txRepo, ledgerService, readModelCleaner)
			demoHandler = handler.NewDemoHandler(demoService, partnerRepo)
			zap.L().Info("Demo mode initialized (seeded app)")
		}
	}

	// Initialize user preferences handler
	var userPreferencesHandler *handler.UserPreferencesHandler
	if db != nil {
		userPreferencesHandler = handler.NewUserPreferencesHandler(db.Pool)
		zap.L().Info("User preferences handler initialized")
	}

	// Initialize notification preferences handler
	var notificationPreferencesHandler *handler.NotificationPreferencesHandler
	var notificationPrefsRepo *persistence.PostgresNotificationPreferencesRepository
	if db != nil {
		notificationPrefsRepo = persistence.NewPostgresNotificationPreferencesRepository(db.Pool)
		notificationPreferencesHandler = handler.NewNotificationPreferencesHandler(notificationPrefsRepo)
		zap.L().Info("Notification preferences handler initialized")
	}

	// Initialize notification service and device handler
	var notificationService *appservice.NotificationService
	var deviceHandler *handler.DeviceHandler
	if db != nil && notificationPrefsRepo != nil {
		deviceTokenRepo := persistence.NewPostgresDeviceTokenRepository(db.Pool)

		// Create notification service with optional Firebase push provider
		var pushProvider appservice.PushNotificationProvider
		if firebaseMessaging != nil {
			pushProvider = firebaseMessaging
		}

		notificationService = appservice.NewNotificationService(
			deviceTokenRepo,
			notificationPrefsRepo,
			pushProvider,
		)

		// Add Slack notification support
		slackProvider := external.NewSlackNotificationProvider()
		notificationService = notificationService.WithSlackNotifier(slackProvider)

		// Restart-safe dedupe for scheduled per-user notifications (Task 5,
		// multi-instance phase 2): a redeploy mid-hour used to resend every
		// daily summary, because lastCheckedHour lived only in the dead
		// process's memory. The claim lives in Postgres instead, so it
		// survives the restart that defeated the in-memory version.
		sentNotificationRepo := persistence.NewPostgresSentNotificationRepository(db.Pool)
		notificationService = notificationService.WithSentNotificationClaimer(sentNotificationRepo)
		auditPruners = append(auditPruners, appservice.NamedAuditPruner{
			Name: "sent_notifications", Prune: sentNotificationRepo.DeleteOlderThan})

		deviceHandler = handler.NewDeviceHandler(notificationService)
		zap.L().Info("Notification service and device handler initialized")

		// Initialize notification scheduler for daily summaries.
		//
		// CONSTRUCTED on any role, STARTED only on the scheduler role: the
		// scheduler role's admin-trigger consumer needs the handle to answer a
		// manual trigger, and constructing it starts nothing. The ticker is
		// what must not run on N api instances — it sends a push per user per
		// day, so N instances send N copies.
		if snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
			notificationScheduler = scheduler.NewNotificationScheduler(
				notificationService,
				notificationPrefsRepo,
				snapshotRepo,
				appRepo,
				partnerRepo,
			)
			if role.RunsSchedulers() {
				// The one scheduler that is genuinely unsafe at N instances:
				// lastCheckedHour is per-process, so N instances send N copies
				// of every daily summary. CheckOnce (not RunOnce, which forces
				// a resend) is one pass; the lease gate also stops a pass
				// part-way through the user list if the lease is lost.
				startLeased(scheduler.LeaseNameNotification,
					notificationScheduler.Interval(),
					func(c context.Context) { notificationScheduler.CheckOnce(c) },
					func(gate func() bool) { notificationScheduler.WithLeaseGate(gate) },
					func() { notificationScheduler.Start(ctx) })
				zap.L().Info("Notification scheduler started (15-minute check interval)")
			}
		}
	}

	// Webhooks page storage (webhook-deliveries part 1/2/3): one repository,
	// shared by every provider's handler (Shopify's webhookHandler below,
	// Razorpay's billingHandler further down) and by the list endpoint
	// (webhookDeliveryListHandler), so there is exactly one table and one
	// retention pruner for "every inbound webhook, success and failure."
	// Retention window: the shared AUDIT_RETENTION_DAYS config (0 = keep
	// forever by default; see config.go's RetentionDays doc) — same pruner
	// pool as processed_webhooks, org_audit_log, etc., registered below.
	var webhookDeliveryRepo *persistence.PostgresWebhookDeliveryRepository
	if db != nil {
		webhookDeliveryRepo = persistence.NewPostgresWebhookDeliveryRepository(db.Pool)
		auditPruners = append(auditPruners, appservice.NamedAuditPruner{
			Name: "webhook_deliveries", Prune: webhookDeliveryRepo.DeleteOlderThan})
	}

	// Initialize webhook handler for Shopify Partner webhooks
	var webhookHandler *handler.WebhookHandler
	if subscriptionRepo != nil && appRepo != nil {
		webhookSvc := appservice.NewWebhookService(subscriptionRepo, appRepo)
		if subscriptionEventRepo != nil {
			webhookSvc = webhookSvc.WithSubscriptionEventRepo(subscriptionEventRepo)
		}
		if appEventRepo != nil {
			webhookSvc = webhookSvc.WithAppEventRepo(appEventRepo)
		}
		if partnerRepo != nil && notificationService != nil {
			webhookSvc = webhookSvc.WithNotificationService(partnerRepo, notificationService)
		}
		webhookHandler = handler.NewWebhookHandler(webhookSvc)
		zap.L().Info("Webhook handler initialized")

		// Recording must never fail the webhook response — see
		// recordWebhookDelivery's doc comment.
		if webhookDeliveryRepo != nil {
			webhookHandler.SetDeliveryRecorder(webhookDeliveryRepo)
		}
	}

	// Webhooks page: list deliveries for one app (webhook-deliveries part
	// 2/3). Same ownership check every other app-scoped handler uses
	// (resolveAppFromRequest), via partnerRepo/appRepo.
	var webhookDeliveryListHandler *handler.WebhookDeliveryListHandler
	if webhookDeliveryRepo != nil && appRepo != nil && partnerRepo != nil {
		webhookDeliveryListHandler = handler.NewWebhookDeliveryListHandler(webhookDeliveryRepo, appRepo, partnerRepo, cfg.Webhook.Enabled())
		zap.L().Info("Webhook delivery list handler initialized")
	}

	// Initialize insight handler
	var insightHandler *handler.InsightHandler
	if db != nil && appRepo != nil && partnerRepo != nil {
		dailyInsightRepo := persistence.NewPostgresDailyInsightRepository(db.Pool)
		insightHandler = handler.NewInsightHandler(dailyInsightRepo, appRepo, partnerRepo)
		zap.L().Info("Insight handler initialized")
	}

	// Initialize Razorpay billing (optional — gracefully skipped if not configured)
	var billingHandler *handler.BillingHandler
	// Hoisted so platformAuditService (constructed later) can be wired in once
	// it exists — this block runs before that one in this function.
	var billingService *appservice.BillingService
	if cfg.Razorpay.KeyID != "" && billingSubRepo != nil && userRepo != nil {
		razorpayClient := external.NewRazorpayClient(cfg.Razorpay.KeyID, cfg.Razorpay.KeySecret)
		billingService = appservice.NewBillingService(
			razorpayClient,
			billingSubRepo,
			userRepo,
			cfg.Razorpay.WebhookSecret,
			cfg.Razorpay.StarterPlanID,
			cfg.Razorpay.ProPlanID,
		)
		billingService.SetTracker(tracker)
		billingHandler = handler.NewBillingHandler(billingService)

		// Webhooks page storage (webhook-deliveries part 2/3): Razorpay was
		// not instrumented at all in part 1. Same shared repository/table as
		// webhookHandler's Shopify deliveries above — see its construction
		// comment for the retention pruner.
		if webhookDeliveryRepo != nil {
			billingHandler.SetDeliveryRecorder(webhookDeliveryRepo)
		}

		// Dedupe: a duplicate Razorpay delivery must not re-run the handler.
		// Provider-generic (ClaimDelivery takes "razorpay" as its provider
		// key), so the same table and pruner can later cover Shopify's
		// webhooks once they are wired up (see future.md).
		if db != nil {
			processedWebhookRepo := persistence.NewPostgresProcessedWebhookRepository(db.Pool)
			billingHandler.SetDeliveryClaimer(processedWebhookRepo)
			auditPruners = append(auditPruners, appservice.NamedAuditPruner{
				Name: "processed_webhooks", Prune: processedWebhookRepo.DeleteOlderThan})
		}

		// The webhook secret is deliberately NOT a condition for constructing
		// this handler — checkout should still work while webhooks are being
		// configured. But an unconfigured secret means every webhook is now
		// rejected (VerifyWebhookSignature refuses an empty key rather than
		// authenticating the whole internet with it), so a subscription will
		// never activate and that must not be a surprise (F102).
		if cfg.Razorpay.WebhookSecret == "" {
			zap.L().Error("RAZORPAY_WEBHOOK_SECRET is not set — every Razorpay webhook will be REJECTED, so no subscription will ever activate",
				zap.String("fix", "set RAZORPAY_WEBHOOK_SECRET to the secret configured in the Razorpay dashboard"))
		}
		zap.L().Info("Razorpay billing handler initialized",
			zap.Bool("webhook_secret_configured", cfg.Razorpay.WebhookSecret != ""))
	}

	// Initialize organization repos, services, handlers, and middleware
	var orgHandler *handler.OrgHandler
	var orgAuditHandler *handler.OrgAuditHandler
	var orgContextMW func(http.Handler) http.Handler
	var orgService *appservice.OrgService // also used to provision a default org for new users
	// Hoisted out of the org block so the chat GraphQL resolver can resolve the
	// caller's org memberships (authorizeApp).
	var chatMemberRepo repository.MemberRepository
	// Hoisted out of the org block so billingService (constructed earlier in
	// this function) can be wired to sync plan tier onto the orgs the paying
	// user owns (F29) — see SetOrgEntitlementSync.
	var orgRepoForBilling repository.OrganizationRepository
	var memberRepoForBilling repository.MemberRepository
	if db != nil && userRepo != nil {
		orgRepo := persistence.NewPostgresOrganizationRepository(db.Pool)
		memberRepo := persistence.NewPostgresMemberRepository(db.Pool)
		orgRepoForBilling = orgRepo
		memberRepoForBilling = memberRepo
		invitationRepo := persistence.NewPostgresInvitationRepository(db.Pool)
		orgAuditRepo := persistence.NewPostgresOrgAuditRepository(db.Pool)
		auditPruners = append(auditPruners, appservice.NamedAuditPruner{Name: "org_audit_log", Prune: orgAuditRepo.DeleteOlderThan})

		orgAuditService := appservice.NewOrgAuditService(orgAuditRepo)
		orgService = appservice.NewOrgService(orgRepo, memberRepo, invitationRepo, orgAuditService)
		// Email delivery seam: no-op by default (logs; token still returned in the API
		// response). Swap NewNoopEmailSender for a real SMTP/SendGrid sender to enable
		// invitation emails — no call sites change.
		orgService.SetEmailSender(external.NewNoopEmailSender())

		orgHandler = handler.NewOrgHandler(orgService)
		orgAuditHandler = handler.NewOrgAuditHandler(orgAuditService)
		chatMemberRepo = memberRepo
		orgContextMiddleware := middleware.NewOrgContextMiddleware(orgRepo, memberRepo)
		orgContextMW = orgContextMiddleware.RequireOrg

		zap.L().Info("Organization handler initialized")
	}

	// F29: a billing event must also flip organization.PlanTier for every org
	// this user owns, not just users.PlanTier — see SetOrgEntitlementSync.
	if billingService != nil && orgRepoForBilling != nil && memberRepoForBilling != nil {
		billingService.SetOrgEntitlementSync(memberRepoForBilling, orgRepoForBilling)
	}

	// Initialize review handler with Shopify App Store scraper
	var reviewHandler *handler.ReviewHandler
	appStoreScraper := external.NewShopifyAppStoreClient()
	if reviewRepo != nil && appRepo != nil && partnerRepo != nil {
		reviewHandler = handler.NewReviewHandler(reviewRepo, appRepo, partnerRepo, appStoreScraper)
		zap.L().Info("Review handler initialized")
	}

	// Initialize the platform audit reader.
	//
	// AuditService had never been constructed anywhere — the platform audit_log
	// had neither a writer nor a reader, which is how the most destructive
	// action in the product came to have no record. ResetAppData now writes
	// (inside its own transaction, in the repository), and this serves the read.
	var auditHandler *handler.AuditHandler
	var platformAuditService *appservice.AuditService
	if db != nil {
		platformAuditRepo := persistence.NewPostgresAuditLogRepository(db.Pool)
		// Hoisted to a variable rather than constructed inline: the admin
		// handler needs the same service to record its cross-tenant actions.
		platformAuditService = appservice.NewAuditService(platformAuditRepo)
		// The same service records reads OF the audit log. Reading every
		// tenant's activity is the most sensitive read on the platform and was
		// the only cross-tenant one recording nothing.
		auditHandler = handler.NewAuditHandler(platformAuditService).
			WithAuditor(platformAuditService)
		// audit_log had no pruner while the other two audit tables did, so it
		// grew without bound regardless of AUDIT_RETENTION_DAYS.
		auditPruners = append(auditPruners, appservice.NamedAuditPruner{
			Name: "audit_log", Prune: platformAuditRepo.DeleteOlderThan})

		// The activity handlers are constructed earlier (lines ~212-238), before
		// this service exists, so the auditor is bound here rather than passed
		// to their constructors. Each setter is nil-safe and each handler skips
		// the call when unset — these are best-effort activity records, not the
		// admin surface's gating ones (ADR-065).
		//
		// Wiring is the whole point of this change: 12 of 15 AuditService
		// helpers had no caller, and a helper with no caller reads exactly like
		// a working feature.
		if appHandler != nil {
			appHandler.SetAuditor(platformAuditService)
		}
		if billingService != nil {
			// A Razorpay delivery moving a user between paid tiers wrote no
			// audit record at all until this task — see
			// entity.AuditActionBillingPlanChanged.
			billingService.SetAuditService(platformAuditService)
		}
		if logoutHandler != nil {
			logoutHandler.SetAuditor(platformAuditService)
		}
		if manualTokenHandler != nil {
			manualTokenHandler.SetAuditor(platformAuditService)
		}

		zap.L().Info("platform audit reader initialized")
	}

	// Initialize admin handler
	var adminHandler *handler.AdminHandler
	if adminRepo != nil {
		adminHandler = handler.NewAdminHandler(adminRepo)
		// Every /admin route is cross-tenant. Without this the mutating ones
		// refuse outright and the reads log that they went unrecorded — a
		// deliberate choice over letting them run silently unaudited.
		if platformAuditService != nil {
			adminHandler.WithAuditor(platformAuditService)
		}
		// The admin trigger endpoints publish to the scheduler role rather
		// than calling the schedulers in-process; on ROLE=api those handles do
		// not exist. See admin_triggers.go.
		if redisClient != nil {
			adminHandler.WithTriggerPublisher(redisAdminTriggerPublisher{rdb: redisClient})
		} else {
			zap.L().Warn("admin scheduler triggers disabled: no redis client (they answer 503)")
		}
		if readModelBuilder != nil {
			adminHandler.SetReadModelBuilder(readModelBuilder)
		}
		zap.L().Info("Admin handler initialized")
	}

	// Initialize queue-based sync system (optional — requires Redis + Queue enabled)
	var queueSyncHandler *handler.QueueSyncHandler
	var queueSyncService *appservice.QueueSyncService
	var regularWorkerPool *queue.WorkerPool
	var fullSyncWorkerPool *queue.WorkerPool
	var recoveryService *queue.RecoveryService
	var dailyCatchupScheduler *scheduler.DailyCatchupScheduler
	var fxRateScheduler *scheduler.FXRateScheduler
	var auditRetentionScheduler *scheduler.AuditRetentionScheduler
	var adminTriggerConsumer *adminTriggerConsumer

	// CONSTRUCTION vs STARTUP, stated once for the whole block below.
	//
	// This outer condition decides CONSTRUCTION: does this deployment use the
	// queue at all, for anything — enqueueing (OwnsSync) or draining
	// (RunsWorkers)? It must be an OR. Keying it on RunsWorkers alone (the
	// defect this task exists to fix) made it a deployment-wide "do workers
	// run anywhere" switch, so a ROLE=api process (OwnsSync=true,
	// RunsWorkers=false — queue_flags_test.go pins this exact pairing) built
	// NONE of queueSyncService, queueSyncHandler or dailyCatchupScheduler:
	// the router then mounted none of /enqueue, /jobs, /jobs/{id},
	// /jobs/{id}/progress, /jobs/{id}/cancel (router.go's queueSyncHandler
	// nil-check) with the legacy route already refusing on OwnsSync — no sync
	// surface at all, while the live Flutter app calls /enqueue and /jobs.
	// Each construction inside this block is commented with which side of
	// the construction/startup line it sits on; `role.RunsWorkers()` and
	// `role.RunsSchedulers()` below gate STARTUP only, never construction.
	if (cfg.Queue.OwnsSync || cfg.Queue.RunsWorkers) && redisClient != nil && syncJobRepo != nil && appRepo != nil && partnerRepo != nil && encryptor != nil {
		lockManager := queue.NewLockManager(redisClient)
		progressTracker := queue.NewProgressTracker(redisClient, syncJobRepo, 2*time.Second, 30*time.Second)
		processorRegistry := queue.NewProcessorRegistry()

		// Register processors
		if txRepo != nil && subscriptionRepo != nil {
			ledgerServiceForQueue := domainservice.NewLedgerService(txRepo, subscriptionRepo)
			if snapshotRepo != nil {
				ledgerServiceForQueue = ledgerServiceForQueue.WithSnapshotRepository(snapshotRepo)
			}

			txProcessor := processors.NewTransactionProcessor(
				partnerClient, txRepo, appRepo, partnerRepo, encryptor, ledgerServiceForQueue,
				syncJobRepo, lockManager, progressTracker,
			)
			if readModelBuilder != nil {
				txProcessor.WithReadModelBuilder(readModelBuilder)
			}
			processorRegistry.Register(txProcessor)
			processorRegistry.Register(processors.NewSnapshotProcessor(
				txRepo, appRepo, partnerRepo, encryptor, ledgerServiceForQueue,
				syncJobRepo, lockManager, progressTracker,
			))
			statusProcessor := processors.NewStatusProcessor(
				partnerClient, subscriptionRepo, appRepo, partnerRepo, encryptor,
				syncJobRepo, lockManager, progressTracker,
			)
			if readModelBuilder != nil {
				// Wave 2 corrects statuses; without this the Revenue API keeps
				// serving the pre-correction read model built in Wave 1 (F136).
				statusProcessor.WithReadModelBuilder(readModelBuilder)
			}
			processorRegistry.Register(statusProcessor)
			processorRegistry.Register(processors.NewStoreProcessor(
				external.NewShopifyStorefrontClient(cfg.Shopify.StorefrontBaseURL), shopRepo, subscriptionRepo,
				appRepo, partnerRepo, encryptor,
				syncJobRepo, lockManager, progressTracker,
			))

			if appEventRepo != nil {
				processorRegistry.Register(processors.NewEventProcessor(
					partnerClient, appEventRepo, subscriptionRepo,
					appRepo, partnerRepo, encryptor,
					syncJobRepo, lockManager, progressTracker,
				))
			}
		}

		if reviewRepo != nil {
			processorRegistry.Register(processors.NewReviewProcessor(
				external.NewShopifyAppStoreClient(), reviewRepo, appRepo,
				syncJobRepo, lockManager, progressTracker,
			))
		}

		fullSyncProcessor := processors.NewFullSyncProcessor(
			syncJobRepo, redisClient, lockManager, progressTracker,
		)
		fullSyncProcessor.SetMetrics(metricsRegistry.FullSyncDuration)
		processorRegistry.Register(fullSyncProcessor)

		// Recovery runs before THIS instance starts its workers, but with the
		// multi-instance sweep lease (queue.sweepLeaseName) the invariant is
		// weaker than it looks: one instance's startup sweep clears stale
		// locks for the whole fleet, not necessarily this one's. If every
		// instance boots concurrently, N-1 of them decline the lease and
		// start workers having done no startup recovery themselves — normally
		// harmless, since the one that acquired it did the work. The
		// degradation window is a holder dying mid-sweep: the lease key then
		// survives for its TTL (sweepLeaseTTL, 5 minutes), during which a
		// booting instance can decline a stale lease, skip startup recovery
		// entirely, and run with stale locks until the 10-minute periodic
		// sweep picks them up. Deliberately not retried or waited on here —
		// that would trade a rare degraded boot for a guaranteed slow one.
		//
		// STARTUP side of the line. Recovery and both worker pools are the
		// one thing in this block that only a draining process may run: a
		// second instance recovering stale locks or draining the same queue
		// races the one already doing it. role.RunsWorkers() says THIS
		// process is the drainer; the enclosing if (CONSTRUCTION, see the
		// comment above it) only says the deployment uses the queue at all.
		// An api instance still needs everything constructed above it — the
		// lock manager, the progress tracker — and queueSyncService/
		// queueSyncHandler below, to ENQUEUE.
		if role.RunsWorkers() {
			recoveryService = queue.NewRecoveryService(syncJobRepo, redisClient, lockManager, 10*time.Minute)
			recoveryService.RecoverOnStartup(ctx)
			recoveryService.StartPeriodicRecovery(ctx)

			// Start worker pools (after recovery clears stale locks)
			regularWorkerPool = queue.NewWorkerPool(
				"regular", queue.RegularQueueKey, cfg.Queue.NumWorkers,
				redisClient, syncJobRepo, lockManager, progressTracker, processorRegistry,
			)
			regularWorkerPool.Start(ctx)

			fullSyncWorkerPool = queue.NewWorkerPool(
				"full", queue.FullSyncQueueKey, cfg.Queue.FullSyncWorkers,
				redisClient, syncJobRepo, lockManager, progressTracker, processorRegistry,
			)
			fullSyncWorkerPool.Start(ctx)
		}

		// CONSTRUCTION side of the line, deliberately NOT inside
		// `if role.RunsWorkers()` above. An api instance (OwnsSync=true,
		// RunsWorkers=false) must SERVE /enqueue and /jobs — it never drains
		// a queue, but it is the thing that puts work on one — so
		// queueSyncHandler must exist whenever this outer block's
		// dependencies exist, independent of which role is doing the
		// draining. This is the exact pair the task-5b review found still
		// nested one level too deep, under the role gate meant only for
		// worker pools/recovery.
		queueSyncService = appservice.NewQueueSyncService(
			syncJobRepo, appRepo, partnerRepo, redisClient, lockManager, progressTracker,
		)
		queueSyncService.SetTracker(tracker)
		queueSyncHandler = handler.NewQueueSyncHandler(queueSyncService, partnerRepo, appRepo)

		// CONSTRUCTION side of the line, same reasoning: the admin-trigger
		// consumer and, on the scheduler role, the nightly ticker both need
		// this handle, so it is built on every role that reaches this outer
		// block. driven by a durable watermark (scheduler_runs) rather than
		// an in-memory lastRunDate — a process down across the whole of the
		// target hour used to skip the night with no catch-up at all (Task
		// 7). db is guaranteed non-nil here: syncJobRepo (checked above) is
		// only constructed from db.Pool.
		//
		// STARTUP side of the line is the `if role.RunsSchedulers()` just
		// below: only the scheduler role runs the nightly ticker itself — N
		// instances behind a load balancer would otherwise each enqueue the
		// whole catch-up at 3 AM.
		schedulerRunRepo := persistence.NewPostgresSchedulerRunRepository(db.Pool)
		dailyCatchupScheduler = scheduler.NewDailyCatchupScheduler(queueSyncService, appRepo, partnerRepo, schedulerRunRepo)
		if role.RunsSchedulers() {
			startLeased(scheduler.LeaseNameDailyCatchup,
				dailyCatchupScheduler.Interval(),
				func(c context.Context) { dailyCatchupScheduler.CheckOnce(c) },
				func(gate func() bool) { dailyCatchupScheduler.WithLeaseGate(gate) },
				func() { dailyCatchupScheduler.Start(ctx) })
			zap.L().Info("Daily catchup scheduler started (3 AM UTC earliest, durable watermark)")
		}

		zap.L().Info("Queue-based sync system initialized")
	}

	// Audit-log retention: a daily prune of every table registered in auditPruners
	// above, opt-in (default 0 = keep forever, nothing auto-deleted).
	//
	// This comment used to list "org_audit_log + api_audit_log" — which was the bug:
	// audit_log was missing from both the list and the wiring, and the list made the
	// omission read as intentional. The registrations are the enumeration; a prose
	// copy of them only goes stale.
	// Scheduler role only: a daily prune is one job, and N instances running it
	// concurrently is N concurrent DELETEs over the same rows.
	if role.RunsSchedulers() && cfg.Audit.RetentionDays > 0 && len(auditPruners) > 0 {
		auditRetentionSvc := appservice.NewAuditRetentionService(cfg.Audit.RetentionDays, auditPruners...)
		auditRetentionScheduler = scheduler.NewAuditRetentionScheduler(auditRetentionSvc)
		// No mid-pass gate to install: a prune is a single DELETE per table,
		// not a walk over per-tenant units of work.
		startLeased(scheduler.LeaseNameAuditRetention,
			auditRetentionScheduler.Interval(),
			func(c context.Context) { auditRetentionScheduler.PruneOnce(c) },
			nil,
			func() { auditRetentionScheduler.Start(ctx) })
		zap.L().Info("audit retention enabled", zap.Int("stores", len(auditPruners)), zap.Int("retention_days", cfg.Audit.RetentionDays))
	}

	// FX rate sync: keeps fx_rates current for the currency-display feature
	// (ADR-067). Watermark-driven — see FXRateScheduler's doc comment — so it
	// is also the backfill: the same Start() call fetches everything missing
	// since the last successful run, whether that is six hours or six months.
	if db != nil {
		frankfurterClient := external.NewFrankfurterClient("https://api.frankfurter.dev", &http.Client{Timeout: 30 * time.Second})
		fxRateRepo := persistence.NewPostgresFXRateRepository(db.Pool)
		fxRateScheduler = scheduler.NewFXRateScheduler(frankfurterClient, fxRateRepo)
		// Scheduler role only. The currencyConverter wired below is a READ of
		// fx_rates and stays on every role; it is the fetch-and-write loop
		// that must have exactly one owner.
		if role.RunsSchedulers() {
			// NOT "safe -- append-only": fx_rates' primary key includes
			// observed_at DEFAULT NOW(), so two instances inserting the same
			// ECB rate write two rows and ON CONFLICT DO NOTHING never fires.
			startLeased(scheduler.LeaseNameFXRate,
				fxRateScheduler.Interval(),
				func(c context.Context) { fxRateScheduler.RunOnce(c) },
				nil,
				func() { fxRateScheduler.Start(ctx) })
			zap.L().Info("fx rate scheduler started")
		}

		// Task 4e: wire the converter into the three response-assembly points
		// that can answer ?display_currency= (ADR-067) -- the dashboard
		// metrics endpoint, the earnings report and the MRR report. Optional
		// like every other dependency here: nil when the database is absent,
		// in which case each handler answers 503 rather than native figures
		// mislabelled with the requested currency.
		currencyConverter := currency.NewConverter(fxRateRepo)
		if metricsHandler != nil {
			metricsHandler.SetCurrencyConverter(currencyConverter)
		}
		if mrrReportHandler != nil {
			mrrReportHandler.SetCurrencyConverter(currencyConverter)
		}
		if earningsReportHandler != nil {
			earningsReportHandler.SetCurrencyConverter(currencyConverter)
		}
	}

	// The scheduler role consumes operator-initiated trigger requests published
	// by whichever process serves /admin. Wired here, after the queue block,
	// because dailyCatchupScheduler is constructed in it.
	//
	// Each handle is nil-checked as a CONCRETE pointer before being boxed into
	// the consumer's interface field — a nil *DailyCatchupScheduler inside a
	// non-nil interface would pass the consumer's own nil check and panic. Same
	// trap as appendDrain below.
	if role.RunsSchedulers() && redisClient != nil {
		adminTriggerConsumer = newAdminTriggerConsumer(redisClient)
		if notificationScheduler != nil {
			adminTriggerConsumer.WithDailySummary(notificationScheduler)
		}
		if dailyCatchupScheduler != nil {
			adminTriggerConsumer.WithDailyCatchup(dailyCatchupScheduler)
		}
		adminTriggerConsumer.Start(ctx)
		zap.L().Info("admin trigger consumer started",
			zap.Bool("daily_summary", notificationScheduler != nil),
			zap.Bool("daily_catchup", dailyCatchupScheduler != nil))
	}

	// Initialize chat GraphQL handler and chat handler
	var graphqlHandler http.Handler
	var chatHandler *chat.Handler
	if subscriptionRepo != nil && txRepo != nil && snapshotRepo != nil && appRepo != nil && partnerRepo != nil {
		riskEngine := domainservice.NewRiskEngine()
		metricsEngine := domainservice.NewMetricsEngine()

		chatResolver := &chatgraphql.Resolver{
			SubscriptionRepo:      subscriptionRepo,
			TransactionRepo:       txRepo,
			SnapshotRepo:          snapshotRepo,
			AppRepo:               appRepo,
			PartnerAccountRepo:    partnerRepo,
			MemberRepo:            chatMemberRepo,
			SubscriptionEventRepo: subscriptionEventRepo,
			RiskEngine:            riskEngine,
			MetricsEngine:         metricsEngine,
		}
		graphqlHandler = chatgraphql.NewHandler(chatResolver)
		zap.L().Info("Chat GraphQL handler initialized")

		// Set up module registry and chat handler
		gqlExecutor := chat.NewGraphQLExecutor(graphqlHandler)
		moduleRegistry := chat.NewRegistry()
		moduleRegistry.Register(chatapps.New(gqlExecutor))
		moduleRegistry.Register(chatrisk.New(gqlExecutor))
		moduleRegistry.Register(chatsubs.New(gqlExecutor))
		moduleRegistry.Register(chatmetrics.New(gqlExecutor))
		moduleRegistry.Register(chatstorehealth.New(gqlExecutor))
		moduleRegistry.Register(chatearnings.New(gqlExecutor))

		// Set up AI provider
		aiProviders := chat.NewAIProviderRegistry("openai")
		if cfg.OpenAI.APIKey != "" {
			openaiClient := external.NewOpenAIClient(cfg.OpenAI.APIKey, cfg.OpenAI.Model)
			aiProviders.Register("openai", openaiClient)
			zap.L().Info("OpenAI chat provider registered")
		}

		chatHandler = chat.NewHandler(moduleRegistry, aiProviders)
		chatHandler.SetMaxTokens(cfg.Chat.MaxTokens)
		zap.L().Info("chat handler initialized", zap.Int("modules", len(moduleRegistry.Modules())), zap.Int("max_tokens", cfg.Chat.MaxTokens))
	}

	// Chat rate limiter: bounds POST /api/v1/chat per authenticated user — see
	// internal/interfaces/http/middleware/chat_rate_limiter.go for why this is NOT
	// the Revenue API's APIKeyFromContext-keyed RateLimiter. Shares the same Redis
	// store as that limiter when available, so the budget holds fleet-wide across
	// api replicas; falls back to in-memory (single-instance only) otherwise.
	var chatRateLimiterMW *middleware.ChatRateLimiter
	if chatHandler != nil {
		var chatRateLimitStore revenueMiddleware.RateLimitStore = revenueMiddleware.NewInMemoryRateLimitStore()
		if redisClient != nil {
			chatRateLimitStore = revenueMiddleware.NewRedisRateLimitStore(redisClient)
			zap.L().Info("Chat rate limiter using Redis (multi-instance safe)")
		} else {
			zap.L().Info("Chat rate limiter using in-memory store (single-instance only)")
		}
		chatRateLimiterMW = middleware.NewChatRateLimiter(
			chatRateLimitStore,
			cfg.Chat.RateLimitPerUser,
			time.Duration(cfg.Chat.RateLimitWindowSeconds)*time.Second,
		)
		zap.L().Info("chat rate limiter initialized",
			zap.Int("limit_per_user", cfg.Chat.RateLimitPerUser),
			zap.Int("window_seconds", cfg.Chat.RateLimitWindowSeconds))
	}

	// Initialize auth middleware
	var authMW func(http.Handler) http.Handler
	if firebaseAuth != nil && userRepo != nil {
		authMiddleware := middleware.NewAuthMiddleware(firebaseAuth, userRepo)
		authMiddleware.SetTracker(tracker)
		authMiddleware.SetRequireEmailVerified(cfg.Firebase.RequireEmailVerified)
		if orgService != nil {
			// Provision a default org for each new user on first login.
			authMiddleware.SetOrgProvisioner(orgService)
		}
		authMW = authMiddleware.Authenticate
		zap.L().Info("auth middleware initialized", zap.Bool("require_email_verified", cfg.Firebase.RequireEmailVerified))
	} else {
		zap.L().Error("auth middleware NOT initialized — every authenticated route will be absent from this host",
			zap.Bool("firebase_auth", firebaseAuth != nil),
			zap.Bool("user_repo", userRepo != nil),
			zap.String("fix", "see docs/DISASTER_RECOVERY.md §2"))
	}

	// Report the real thing to /health: whether the router will register the
	// authenticated groups at all. Derived from authMW rather than from
	// Firebase alone, because a missing userRepo produces the same outcome
	// (F88).
	healthHandler.WithAuthConfigured(authMW != nil)

	// Initialize admin middleware. /admin is the cross-tenant operator surface,
	// so it is gated on an explicit email allowlist, not on an org role: every
	// signup is RoleOwner, which RequireRoles admits unconditionally.
	adminMW := middleware.RequirePlatformAdmin(cfg.Server.PlatformAdmins)
	// In-org privileged routes (a customer acting on their own org) keep the role
	// check. Every signup is OWNER, so today this admits every authenticated user —
	// which is what those routes require; it is only the cross-tenant surface that
	// needed a different axis.
	orgAdminMW := middleware.RequireRoles(valueobject.RoleAdmin, valueobject.RoleOwner)
	if len(cfg.Server.PlatformAdmins) == 0 {
		zap.L().Warn("no platform admins configured; /api/v1/admin is closed to everyone (set PLATFORM_ADMIN_EMAILS)")
	} else {
		zap.L().Info("platform admin allowlist loaded", zap.Int("count", len(cfg.Server.PlatformAdmins)))
	}

	// Initialize internal key middleware for service-to-service calls
	var internalMW func(http.Handler) http.Handler
	if cfg.Server.InternalKey != "" {
		internalKeyMiddleware := middleware.NewInternalKeyMiddleware(cfg.Server.InternalKey)
		internalMW = internalKeyMiddleware.Authenticate
		zap.L().Info("Internal key middleware initialized")
	}

	// Wire auto-sync trigger on app selection. See chooseSyncTriggerMode for
	// the decision table — in particular, this must NOT fall back to the
	// unlocked SyncService when cfg.Queue.Enabled is true but Redis was
	// unavailable at boot (queueSyncService == nil in that case, logged
	// above as a Warn, not fatal): that fallback was a fifth unguarded
	// RebuildFromTransactions caller, reachable via POST /api/v1/apps/select
	// -> AppHandler.SelectApp -> SyncTrigger.TriggerSync, that ADR-073's
	// SyncHandler guard never touches (fixed as part of the same task).
	if appHandler != nil {
		switch chooseSyncTriggerMode(syncWiring{
			QueueEnabled:         cfg.Queue.Enabled,
			HaveQueueSyncService: queueSyncService != nil,
			HaveSyncService:      syncService != nil,
		}) {
		case syncTriggerModeQueue:
			appHandler.SetSyncTrigger(queueSyncService)
			zap.L().Info("Auto-sync trigger wired (queue mode)")
		case syncTriggerModeDirect:
			appHandler.SetSyncTrigger(syncService)
			zap.L().Info("Auto-sync trigger wired (direct mode)")
		case syncTriggerModeRefused:
			zap.L().Warn("Auto-sync trigger not wired: queue enabled but queue sync service unavailable (Redis down?); refusing to fall back to the unlocked direct-sync path (ADR-073)")
		case syncTriggerModeNone:
			// No sync service of either kind exists; nothing to wire.
		}
	}

	// Build router config
	routerCfg := router.Config{
		HealthHandler:                  healthHandler,
		MeHandler:                      meHandler,
		LogoutHandler:                  logoutHandler,
		ManualTokenHandler:             manualTokenHandler,
		IntegrationStatusHandler:       integrationStatusHandler,
		AppHandler:                     appHandler,
		MetricsHandler:                 metricsHandler,
		DemoHandler:                    demoHandler,
		RevenueHandler:                 revenueHandler,
		FeeHandler:                     feeHandler,
		SyncHandler:                    syncHandler,
		SubscriptionHandler:            subscriptionHandler,
		StoreHealthHandler:             storeHealthHandler,
		UserPreferencesHandler:         userPreferencesHandler,
		NotificationPreferencesHandler: notificationPreferencesHandler,
		DeviceHandler:                  deviceHandler,
		InsightHandler:                 insightHandler,
		WebhookHandler:                 webhookHandler,
		// Off unless WEBHOOK_VERIFY_MODE=on (F74). Off means the routes are
		// never mounted, so a deployment that does not opt in has no webhook
		// ingress surface at all.
		WebhookVerifyEnabled:          cfg.Webhook.Enabled(),
		AppRepo:                       appRepo,
		BillingHandler:                billingHandler,
		ReviewHandler:                 reviewHandler,
		TransactionHandler:            transactionHandler,
		StoreHandler:                  storeHandler,
		EventHandler:                  eventHandler,
		CohortHandler:                 cohortHandler,
		ForecastHandler:               forecastHandler,
		RevenueAtRiskHandler:          revenueAtRiskHandler,
		ChurnHandler:                  churnHandler,
		RetentionHandler:              retentionHandler,
		WebhookDeliveryListHandler:    webhookDeliveryListHandler,
		MRRReportHandler:              mrrReportHandler,
		ActiveCustomersReportHandler:  activeCustomersReportHandler,
		EarningsReportHandler:         earningsReportHandler,
		RevenueMixReportHandler:       revenueMixReportHandler,
		UsageReportHandler:            usageReportHandler,
		UsageTrendsReportHandler:      usageTrendsReportHandler,
		SubscriptionsReportHandler:    subscriptionsReportHandler,
		PayoutScheduleReportHandler:   payoutScheduleReportHandler,
		PayoutHistoryReportHandler:    payoutHistoryReportHandler,
		UninstallContextHandler:       uninstallContextHandler,
		InstallsReportHandler:         installsReportHandler,
		FeeAuditReportHandler:         feeAuditReportHandler,
		LedgerReconReportHandler:      ledgerReconReportHandler,
		CustomerInsightsReportHandler: customerInsightsReportHandler,
		PlanLabelHandler:              planLabelHandler,
		MobileReviewsHandler:          mobileReviewsHandler,
		ActivationReportHandler:       activationReportHandler,
		NetNewSubsReportHandler:       netNewSubsReportHandler,
		RiskHandler:                   riskHandler,
		OrgHandler:                    orgHandler,
		OrgAuditHandler:               orgAuditHandler,
		OrgContextMW:                  orgContextMW,
		QueueSyncHandler:              queueSyncHandler,
		AdminHandler:                  adminHandler,
		AuditHandler:                  auditHandler,
		APIKeyHandler:                 apiKeyHandler,
		GraphQLHandler:                graphqlHandler,
		SubscriptionStatusHandler:     subscriptionStatusHandler,
		UsageStatusHandler:            usageStatusHandler,
		RevenueAPIGraphQLHandler:      revenueAPIGraphQLHandler,
		AuthMW:                        authMW,
		AdminMW:                       adminMW,
		OrgAdminMW:                    orgAdminMW,
		InternalMW:                    internalMW,
		PrometheusHandler:             metricsRegistry.Handler(),
	}

	// Wire Revenue API middleware (API key auth, rate limiting, audit logging)
	if apiKeyAuthMW != nil {
		routerCfg.APIKeyAuthMW = apiKeyAuthMW.Middleware
	}
	if rateLimiterMW != nil {
		routerCfg.APIKeyRateLimiterMW = rateLimiterMW.Middleware
	}
	if auditLoggerMW != nil {
		routerCfg.APIKeyAuditLoggerMW = auditLoggerMW.Middleware
	}

	// Wire chat handler if available
	if chatHandler != nil {
		routerCfg.ChatHandler = chatHandler.HandleChat
		routerCfg.ChatModulesHandler = chatHandler.HandleListModules
	}
	if chatRateLimiterMW != nil {
		routerCfg.ChatRateLimiterMW = chatRateLimiterMW.Middleware
	}

	// A non-api role still needs a listener. compose probes
	// `wget http://localhost:8080/health` on every service under
	// restart: unless-stopped, so a process with no listener is permanently
	// unhealthy and restarts forever — see router.NewHealthOnly.
	var r http.Handler
	if role.ServesOnlyHealth() {
		// Same PrometheusHandler and InternalMW the api role gets (routerCfg
		// above) — two of the three instruments (FullSyncDuration,
		// RateLimitWaitSeconds) are produced inside THIS process for
		// worker/scheduler, and the only way to scrape them is here. See
		// router.NewHealthOnly's comment.
		r = router.NewHealthOnly(healthHandler, string(role), metricsRegistry.Handler(), internalMW)
		zap.L().Info("serving /health only", zap.String("role", string(role)))
	} else {
		r = router.New(routerCfg)
	}

	server := &http.Server{
		Addr:         ":" + cfg.Server.Port,
		Handler:      r,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// DELIBERATELY NOT RECOVERED: a panic in the serving loop must terminate the
	// process. A recovered ListenAndServe goroutine leaves a live process that
	// serves nothing and still passes liveness checks. Supervision belongs above
	// the process (docker restart policy), not inside it.
	go func() {
		zap.L().Info("server starting", zap.String("port", cfg.Server.Port))
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			zap.L().Fatal("server error", zap.Error(err))
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	zap.L().Info("Shutting down server...")

	// The audit flush used to run LAST, behind two unbounded wg.Wait() calls
	// (worker pools) and several Stop()s with no timeout of their own, with
	// only a 10s budget against Docker's default 10s SIGKILL grace period —
	// so on a busy box it never ran at all, silently, along with the error
	// log meant to catch exactly that. shutdownSequence (shutdown.go) now
	// stops the HTTP server, flushes the audit log on its OWN bounded
	// budget, and only then runs the unbounded drains, so a slow-draining
	// pool can no longer starve the flush. Losing audit writes is lost
	// evidence, not a tidiness problem.
	var flusher auditFlusher
	if platformAuditService != nil {
		flusher = platformAuditService
	}

	// appendDrain takes the concrete nil-check at the call site, BEFORE the
	// value is boxed into the drainer interface: a nil *WorkerPool wrapped
	// in a drainer is a non-nil interface holding a nil pointer, so a nil
	// check done after boxing would never fire and every drainer.Stop()
	// call here would panic on a disabled subsystem.
	var drains []drainer
	appendDrain := func(stop func(), label string) {
		drains = append(drains, drainerFunc(func() {
			stop()
			zap.L().Info(label + " stopped")
		}))
	}
	if regularWorkerPool != nil {
		appendDrain(regularWorkerPool.Stop, "Regular worker pool")
	}
	if fullSyncWorkerPool != nil {
		appendDrain(fullSyncWorkerPool.Stop, "Full sync worker pool")
	}
	if recoveryService != nil {
		appendDrain(recoveryService.Stop, "Recovery service")
	}
	if syncScheduler != nil {
		appendDrain(syncScheduler.Stop, "Sync scheduler")
	}
	if notificationScheduler != nil {
		appendDrain(notificationScheduler.Stop, "Notification scheduler")
	}
	if dailyCatchupScheduler != nil {
		appendDrain(dailyCatchupScheduler.Stop, "Daily catchup scheduler")
	}
	if fxRateScheduler != nil {
		appendDrain(fxRateScheduler.Stop, "FX rate scheduler")
	}
	for _, ls := range leasedSchedulers {
		appendDrain(ls.Stop, "Leased scheduler")
	}
	if auditRetentionScheduler != nil {
		appendDrain(auditRetentionScheduler.Stop, "Audit retention scheduler")
	}
	if adminTriggerConsumer != nil {
		appendDrain(adminTriggerConsumer.Stop, "Admin trigger consumer")
	}

	// flushTimeout (20s) deliberately exceeds auditWriteTimeout (15s,
	// audit_service.go) — a budget shorter than the timeout it is meant to
	// outlast could expire before a single slow-but-legitimate write ever
	// gets the chance to finish.
	err = shutdownSequence(ctx, shutdownPlan{
		ShutdownTimeout: 30 * time.Second,
		StopServer:      server.Shutdown,
		Flush:           flusher,
		FlushTimeout:    20 * time.Second,
		OnFlushResult: func(waited time.Duration, flushErr error) {
			if flushErr != nil {
				zap.L().Error("audit writes abandoned at shutdown — rows were lost",
					zap.Duration("waited", waited), zap.Error(flushErr))
			} else {
				zap.L().Info("audit writes flushed", zap.Duration("waited", waited))
			}
		},
		Drains: drains,
	})
	if err != nil {
		return fmt.Errorf("server shutdown error: %w", err)
	}

	if redisClient != nil {
		if err := redisClient.Close(); err != nil {
			zap.L().Error("redis client close error", zap.Error(err))
		} else {
			zap.L().Info("Redis client closed")
		}
	}

	zap.L().Info("Server stopped")
	return nil
}

// logConfigWarning logs a single config.ValidationWarning at the severity
// its field's criticality warrants: Error for a field in config.go's
// criticalConfigFields (database.password, firebase.credentials_file,
// encryption.master_key — a misconfiguration worth an operator's
// attention), Warn for everything else (e.g. missing Shopify OAuth creds on
// a dev box, which is a healthy configuration, not a broken one). Extracted
// from the loop in run() so boot_validation_test.go can assert on the
// chosen level directly via zaptest/observer, without needing to drive all
// of run() to exercise it.
func logConfigWarning(warning config.ValidationWarning) {
	fields := []zap.Field{
		zap.String("field", warning.Field),
		zap.String("message", warning.Message),
	}
	if warning.IsCritical() {
		zap.L().Error("configuration warning", fields...)
	} else {
		zap.L().Warn("configuration warning", fields...)
	}
}
