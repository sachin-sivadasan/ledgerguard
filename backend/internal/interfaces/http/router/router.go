package router

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/handler"
	lgmw "github.com/sachin-sivadasan/ledgerguard/internal/interfaces/http/middleware"
	apikeyhandler "github.com/sachin-sivadasan/ledgerguard/internal/revenue_api/interfaces/http/handler"
)

type Config struct {
	HealthHandler                  *handler.HealthHandler
	MeHandler                      *handler.MeHandler
	LogoutHandler                  *handler.LogoutHandler
	ManualTokenHandler             *handler.ManualTokenHandler
	IntegrationStatusHandler       *handler.IntegrationStatusHandler
	AppHandler                     *handler.AppHandler
	MetricsHandler                 *handler.MetricsHandler
	DemoHandler                    *handler.DemoHandler
	RevenueHandler                 *handler.RevenueHandler
	SyncHandler                    *handler.SyncHandler
	SubscriptionHandler            *handler.SubscriptionHandler
	StoreHealthHandler             *handler.StoreHealthHandler
	FeeHandler                     *handler.FeeHandler
	UserPreferencesHandler         *handler.UserPreferencesHandler
	NotificationPreferencesHandler *handler.NotificationPreferencesHandler
	DeviceHandler                  *handler.DeviceHandler
	InsightHandler                 *handler.InsightHandler
	WebhookHandler                 *handler.WebhookHandler
	// WebhookVerifyEnabled mirrors config.WebhookConfig.Enabled(). When false
	// — the default — the webhook routes are not mounted at all (F74).
	WebhookVerifyEnabled bool
	// AppRepo resolves a webhook delivery's token to an app. Only the webhook
	// identity middleware uses it; it is typed as the narrow lookup interface
	// so the router does not widen its dependency on the repository.
	AppRepo          lgmw.WebhookAppLookup
	BillingHandler   *handler.BillingHandler
	ReviewHandler    *handler.ReviewHandler
	APIKeyHandler    *apikeyhandler.APIKeyHandler
	QueueSyncHandler *handler.QueueSyncHandler
	AdminHandler     *handler.AdminHandler
	// AuditHandler serves the platform audit log. Mounted inside the /admin
	// group only - it returns every user's actions across every tenant.
	AuditHandler                  *handler.AuditHandler
	TransactionHandler            *handler.TransactionHandler
	StoreHandler                  *handler.StoreHandler
	EventHandler                  *handler.EventHandler
	CohortHandler                 *handler.CohortHandler
	ForecastHandler               *handler.ForecastHandler
	RevenueAtRiskHandler          *handler.RevenueAtRiskHandler
	ChurnHandler                  *handler.ChurnHandler
	RetentionHandler              *handler.RetentionHandler
	MRRReportHandler              *handler.MRRReportHandler
	ActiveCustomersReportHandler  *handler.ActiveCustomersReportHandler
	EarningsReportHandler         *handler.EarningsReportHandler
	RevenueMixReportHandler       *handler.RevenueMixReportHandler
	UsageReportHandler            *handler.UsageReportHandler
	UsageTrendsReportHandler      *handler.UsageTrendsReportHandler
	SubscriptionsReportHandler    *handler.SubscriptionsReportHandler
	PayoutScheduleReportHandler   *handler.PayoutScheduleReportHandler
	PayoutHistoryReportHandler    *handler.PayoutHistoryReportHandler
	UninstallContextHandler       *handler.UninstallContextHandler
	InstallsReportHandler         *handler.InstallsReportHandler
	FeeAuditReportHandler         *handler.FeeAuditReportHandler
	LedgerReconReportHandler      *handler.LedgerReconciliationReportHandler
	CustomerInsightsReportHandler *handler.CustomerInsightsReportHandler
	PlanLabelHandler              *handler.PlanLabelHandler
	MobileReviewsHandler          *handler.MobileReviewsHandler
	ActivationReportHandler       *handler.ActivationReportHandler
	NetNewSubsReportHandler       *handler.NetNewSubsReportHandler
	RiskHandler                   *handler.RiskHandler
	WebhookDeliveryListHandler    *handler.WebhookDeliveryListHandler
	OrgHandler                    *handler.OrgHandler
	OrgAuditHandler               *handler.OrgAuditHandler
	OrgContextMW                  func(next http.Handler) http.Handler // Org resolution + membership check
	GraphQLHandler                http.Handler                         // Internal chat GraphQL endpoint
	ChatHandler                   http.HandlerFunc                     // POST /api/v1/chat (SSE)
	ChatModulesHandler            http.HandlerFunc                     // GET /api/v1/chat/modules
	// ChatRateLimiterMW bounds POST /api/v1/chat per authenticated user (every call is
	// a paid model call). Mounted only on the POST route, not /modules (static
	// metadata, no model call). Deliberately NOT the API-key RateLimiter below — that
	// one keys on APIKeyFromContext and is a silent no-op for Firebase-authenticated
	// chat callers, who never carry an API key (see ChatRateLimiter's doc comment).
	ChatRateLimiterMW func(next http.Handler) http.Handler
	// Revenue API handlers (external, API key auth)
	SubscriptionStatusHandler *apikeyhandler.SubscriptionStatusHandler
	UsageStatusHandler        *apikeyhandler.UsageStatusHandler
	RevenueAPIGraphQLHandler  http.Handler
	AuthMW                    func(next http.Handler) http.Handler
	AdminMW                   func(next http.Handler) http.Handler // RequirePlatformAdmin(allowlist) — cross-tenant /admin only
	OrgAdminMW                func(next http.Handler) http.Handler // RequireRoles(ADMIN, OWNER) — in-org privileged routes
	InternalMW                func(next http.Handler) http.Handler // Internal key authentication
	APIKeyAuthMW              func(next http.Handler) http.Handler // API key validation
	APIKeyRateLimiterMW       func(next http.Handler) http.Handler // Per-key rate limiting
	APIKeyAuditLoggerMW       func(next http.Handler) http.Handler // API audit logging
	// PrometheusHandler serves GET /metrics in Prometheus exposition format
	// (metrics.Registry.Handler()). Mounted ONLY when InternalMW is also
	// non-nil (below) — /metrics would otherwise be public: /health is
	// already unauthenticated and nginx proxies `location /`, and metrics
	// leak tenant counts, sync volumes and timings. A deployment with no
	// INTERNAL_KEY configured gets no /metrics at all rather than an
	// unguarded one.
	PrometheusHandler http.Handler
}

func New(cfg Config) *chi.Mux {
	r := chi.NewRouter()

	// Every authenticated route group below is registered only when AuthMW is
	// non-nil. When Firebase credentials are missing, main.go logs and carries
	// on, so those paths simply do not exist — and chi's default answer was a
	// bare `404 page not found` in text/plain, which the client renders as
	// "Connect Your First App". A rebuilt host with no credentials file was
	// therefore indistinguishable from a brand-new account (F88).
	//
	// A 404 is a claim about the resource; this is a claim about the host.
	authUnavailable := cfg.AuthMW == nil
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if authUnavailable && strings.HasPrefix(req.URL.Path, "/api/v1/") {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "authentication is not configured on this host, so no authenticated routes are registered — " +
					"check that firebase-credentials.json is present and mounted (see docs/DISASTER_RECOVERY.md §2)",
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
	})

	// CORS configuration
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"http://localhost:*", "https://*.ledgerspear.com", "https://*.ledgerguard.app", "https://ledgerguard-c7557.web.app", "https://ledgerguard-c7557.firebaseapp.com"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-Request-ID", "X-API-Key", "X-Org-Id"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	r.Use(chimw.Recoverer)
	r.Use(chimw.RequestID)
	r.Use(lgmw.RequestLogger)  // attach a request-scoped zap logger (request_id) to context
	r.Use(lgmw.ResponseLogger) // the access log — structured, and carries request_id
	// NOTE: chimw.Logger is deliberately NOT registered. It duplicated ResponseLogger
	// (method/path/status/bytes/elapsed) but held its OWN log.Logger instance, which
	// zap.RedirectStdLog does not bridge (it redirects only the stdlib package-global
	// logger) — so it emitted plain ANSI-coloured text, not ECS JSON, and ran before
	// chimw.RequestID so it never carried a request id either. See
	// docs/derivations/logging-and-log-search.md, centrepiece category 6.

	// Public routes
	r.Get("/health", cfg.HealthHandler.Health)

	// Prometheus metrics. Deliberately gated behind InternalMW, unlike
	// /health above: /health answers "is this process up" (safe for an
	// unauthenticated load balancer probe), while /metrics answers "how much
	// is flowing through this process, for which apps" — tenant counts,
	// sync durations, rate-limit contention. nginx proxies `location /`, so
	// without this gate /metrics would be reachable from the public
	// internet exactly like every other unauthenticated route here.
	//
	// Both PrometheusHandler and InternalMW must be present. This mux
	// (router.New) is itself only ever reached by the api (or all) role —
	// cmd/server/main.go gives every other role router.NewHealthOnly
	// instead, which does not define this route at all.
	if cfg.PrometheusHandler != nil && cfg.InternalMW != nil {
		r.With(cfg.InternalMW).Get("/metrics", cfg.PrometheusHandler.ServeHTTP)
	}

	// Shopify webhook routes (F74, F147).
	//
	// Mounted ONLY when WEBHOOK_VERIFY_MODE=on. Off is the default and means
	// these paths do not exist at all — no surface to protect, rather than a
	// surface protected by a check.
	//
	// The five unauthenticated routes that used to live here are GONE. They
	// validated nothing (ValidateHMAC had no callers, so the old comment "no
	// auth - validated via HMAC" described nothing) and they had never received
	// a single delivery, because the webhooks were never registered with
	// Shopify. Deleting rather than keeping them is what lets F147 close
	// completely instead of staying true for the legacy paths.
	//
	// {token} is both the app identity and the credential — a Shopify webhook
	// names the shop and never the app. WebhookIdentity resolves it; everything
	// that does not resolve is refused before any handler runs.
	if cfg.WebhookHandler != nil && cfg.WebhookVerifyEnabled {
		r.Route("/webhooks/shopify/t/{"+lgmw.WebhookTokenURLParam+"}", func(r chi.Router) {
			r.Use(lgmw.WebhookIdentity(cfg.AppRepo))
			r.Post("/", cfg.WebhookHandler.HandleWebhook)
			r.Post("/installed", cfg.WebhookHandler.HandleAppInstalled)
			r.Post("/subscriptions", cfg.WebhookHandler.HandleSubscriptionUpdate)
			r.Post("/uninstalled", cfg.WebhookHandler.HandleAppUninstalled)
			r.Post("/billing-failure", cfg.WebhookHandler.HandleBillingFailure)
		})
	}

	// Razorpay webhook route (no auth - validated via HMAC)
	if cfg.BillingHandler != nil {
		r.Post("/webhooks/razorpay", cfg.BillingHandler.HandleWebhook)
	}

	// Internal chat GraphQL endpoint (requires auth)
	if cfg.GraphQLHandler != nil && cfg.AuthMW != nil {
		r.Route("/graphql", func(r chi.Router) {
			r.Use(cfg.AuthMW)
			r.Handle("/*", cfg.GraphQLHandler)
			r.Handle("/", cfg.GraphQLHandler)
		})
	}

	// API v1 routes
	r.Route("/api/v1", func(r chi.Router) {
		// Me endpoint (current user profile)
		if cfg.MeHandler != nil && cfg.AuthMW != nil {
			r.With(cfg.AuthMW).Get("/me", cfg.MeHandler.GetMe)
		}

		// Logout: server-side revoke of the caller's refresh tokens (force-logout)
		if cfg.LogoutHandler != nil && cfg.AuthMW != nil {
			r.With(cfg.AuthMW).Post("/auth/logout", cfg.LogoutHandler.Logout)
		}

		// User preferences routes
		if cfg.UserPreferencesHandler != nil && cfg.AuthMW != nil {
			r.Route("/user/preferences", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Get("/dashboard", cfg.UserPreferencesHandler.GetDashboardPreferences)
				r.Put("/dashboard", cfg.UserPreferencesHandler.SaveDashboardPreferences)
				r.Get("/default-app", cfg.UserPreferencesHandler.GetDefaultApp)
				r.Put("/default-app", cfg.UserPreferencesHandler.SetDefaultApp)
				r.Get("/selected-org", cfg.UserPreferencesHandler.GetSelectedOrg)
				r.Put("/selected-org", cfg.UserPreferencesHandler.SetSelectedOrg)
				r.Get("/settings", cfg.UserPreferencesHandler.GetSyncWorkspacePreferences)
				r.Put("/settings", cfg.UserPreferencesHandler.SaveSyncWorkspacePreferences)
			})
		}

		// Notification preferences routes (plural "users" to match frontend)
		if cfg.NotificationPreferencesHandler != nil && cfg.AuthMW != nil {
			r.With(cfg.AuthMW).Get("/users/notification-preferences", cfg.NotificationPreferencesHandler.GetNotificationPreferences)
			r.With(cfg.AuthMW).Put("/users/notification-preferences", cfg.NotificationPreferencesHandler.SaveNotificationPreferences)
		}

		// Device registration routes for push notifications
		if cfg.DeviceHandler != nil && cfg.AuthMW != nil {
			r.Route("/devices", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Post("/", cfg.DeviceHandler.RegisterDevice)
				r.Delete("/", cfg.DeviceHandler.UnregisterDevice)
			})
		}

		// Shopify integration routes
		r.Route("/integrations/shopify", func(r chi.Router) {
			// Integration status (user accessible, org-scoped when available)
			if cfg.IntegrationStatusHandler != nil && cfg.AuthMW != nil {
				mws := []func(http.Handler) http.Handler{cfg.AuthMW}
				if cfg.OrgContextMW != nil {
					mws = append(mws, cfg.OrgContextMW)
				}
				r.With(mws...).Get("/status", cfg.IntegrationStatusHandler.GetStatus)
			}

			// Manual token routes (org ADMIN/OWNER, org-scoped when available).
			// These are customer-facing — the caller stores their OWN Partner API
			// token — so they take OrgAdminMW, not the platform-operator gate.
			if cfg.ManualTokenHandler != nil && cfg.AuthMW != nil && cfg.OrgAdminMW != nil {
				mws := []func(http.Handler) http.Handler{cfg.AuthMW, cfg.OrgAdminMW}
				if cfg.OrgContextMW != nil {
					mws = append(mws, cfg.OrgContextMW)
				}
				r.With(mws...).Post("/token", cfg.ManualTokenHandler.AddToken)
				r.With(mws...).Get("/token", cfg.ManualTokenHandler.GetToken)
				r.With(mws...).Delete("/token", cfg.ManualTokenHandler.RevokeToken)
			}
		})

		// Aggregate metrics (across all apps, org-scoped when available)
		if cfg.MetricsHandler != nil && cfg.AuthMW != nil {
			mws := []func(http.Handler) http.Handler{cfg.AuthMW}
			if cfg.OrgContextMW != nil {
				mws = append(mws, cfg.OrgContextMW)
			}
			r.With(mws...).Get("/metrics/aggregate", cfg.MetricsHandler.GetAggregateMetrics)
		}

		// Demo mode toggle (org-scoped when available). The demo app itself is an
		// ordinary app, so everything else about it goes through /apps.
		if cfg.DemoHandler != nil && cfg.AuthMW != nil {
			mws := []func(http.Handler) http.Handler{cfg.AuthMW}
			if cfg.OrgContextMW != nil {
				mws = append(mws, cfg.OrgContextMW)
			}
			r.With(mws...).Post("/demo", cfg.DemoHandler.Enable)
			r.With(mws...).Delete("/demo", cfg.DemoHandler.Disable)
		}

		// App routes (requires auth, org-scoped when available)
		if cfg.AppHandler != nil && cfg.AuthMW != nil {
			r.Route("/apps", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				if cfg.OrgContextMW != nil {
					r.Use(cfg.OrgContextMW)
				}
				r.Get("/available", cfg.AppHandler.GetAvailableApps)
				r.Post("/select", cfg.AppHandler.SelectApp)
				r.Get("/", cfg.AppHandler.ListApps)

				// App settings routes
				r.Patch("/{appID}/tier", cfg.AppHandler.UpdateAppTier)

				// Webhook URL token (F74, ADR-063). Authenticated and
				// ownership-checked like every other route in this group:
				// this endpoint CREATES a credential that grants write
				// access to an app's subscriptions, so minting one for an
				// app you do not own would be the F6/F7/F8/F72 shape on the
				// worst possible endpoint.
				//
				// Mounted regardless of WEBHOOK_VERIFY_MODE, deliberately:
				// an operator has to be able to mint a token BEFORE turning
				// ingestion on, or enabling the feature means a window with
				// no app able to receive anything.
				r.Post("/{appID}/webhook-token", cfg.AppHandler.MintWebhookToken)
				r.Delete("/{appID}/webhook-token", cfg.AppHandler.RevokeWebhookToken)

				// Metrics routes (appID is numeric, backend adds gid://partners/App/ prefix)
				if cfg.MetricsHandler != nil {
					r.Get("/{appID}/metrics/latest", cfg.MetricsHandler.GetLatestMetrics)
					r.Get("/{appID}/metrics/trend", cfg.MetricsHandler.GetMetricsTrend)
					r.Get("/{appID}/metrics", cfg.MetricsHandler.GetMetricsByPeriod)
				}

				// Subscription routes
				if cfg.SubscriptionHandler != nil {
					r.Get("/{appID}/subscriptions/summary", cfg.SubscriptionHandler.Summary)
					r.Get("/{appID}/subscriptions/price-stats", cfg.SubscriptionHandler.PriceStats)
					r.Get("/{appID}/subscriptions", cfg.SubscriptionHandler.List)
					r.Get("/{appID}/subscriptions/{subscriptionID}", cfg.SubscriptionHandler.GetByID)
					// Registered at last. Both handlers and SubscriptionDetailService
					// were written and tested, and nothing routed them — so the
					// client invented a payment history and a risk timeline for real
					// stores instead (F144). Neither handler authorized, because
					// unwired code gets no authorization review; both now resolve the
					// app and assert the subscription belongs to it, like GetByID.
					r.Get("/{appID}/subscriptions/{subscriptionID}/history", cfg.SubscriptionHandler.GetPaymentHistory)
					r.Get("/{appID}/subscriptions/{subscriptionID}/risk-timeline", cfg.SubscriptionHandler.GetRiskTimeline)
				}

				// Earnings timeline routes
				if cfg.RevenueHandler != nil {
					r.Get("/{appID}/earnings", cfg.RevenueHandler.GetEarnings)
					r.Get("/{appID}/earnings/periods", cfg.RevenueHandler.GetEarningPeriods)
					r.Get("/{appID}/earnings/status", cfg.RevenueHandler.GetEarningsStatus)
					r.Get("/{appID}/revenue/concentration", cfg.RevenueHandler.GetRevenueConcentration)
				}

				// Fee breakdown routes
				if cfg.FeeHandler != nil {
					r.Get("/{appID}/fees/summary", cfg.FeeHandler.GetFeeSummary)
					r.Get("/{appID}/fees/breakdown", cfg.FeeHandler.GetTierBreakdown)
					r.Get("/{appID}/fees/monthly", cfg.FeeHandler.GetMonthlyProfitBreakdown)
				}

				// Store health routes
				if cfg.StoreHealthHandler != nil {
					r.Get("/{appID}/stores/{domain}/health", cfg.StoreHealthHandler.GetStoreHealth)
				}

				// Transaction list route
				if cfg.TransactionHandler != nil {
					r.Get("/{appID}/transactions", cfg.TransactionHandler.List)
					r.Get("/{appID}/transactions/summary", cfg.TransactionHandler.Summary)
				}

				// Store list route
				if cfg.StoreHandler != nil {
					r.Get("/{appID}/stores", cfg.StoreHandler.List)
				}

				// Event list route
				if cfg.EventHandler != nil {
					r.Get("/{appID}/events", cfg.EventHandler.List)
				}

				// Forecast route
				if cfg.ForecastHandler != nil {
					r.Get("/{appID}/forecast", cfg.ForecastHandler.GetForecast)
				}

				// Revenue at Risk report route
				if cfg.RevenueAtRiskHandler != nil {
					r.Get("/{appID}/reports/revenue-at-risk", cfg.RevenueAtRiskHandler.GetRevenueAtRisk)
				}

				// Churn report route
				if cfg.ChurnHandler != nil {
					r.Get("/{appID}/reports/churn", cfg.ChurnHandler.GetChurn)
				}

				// Retention/Renewal report route
				if cfg.RetentionHandler != nil {
					r.Get("/{appID}/reports/retention", cfg.RetentionHandler.GetRetention)
				}

				// Webhooks page: list deliveries for one app (webhook-deliveries part 2/3).
				if cfg.WebhookDeliveryListHandler != nil {
					r.Get("/{appID}/webhook-deliveries", cfg.WebhookDeliveryListHandler.ListDeliveries)
				}

				// MRR report route
				if cfg.MRRReportHandler != nil {
					r.Get("/{appID}/reports/mrr", cfg.MRRReportHandler.GetMRRReport)
				}

				// Active Customers report route
				if cfg.ActiveCustomersReportHandler != nil {
					r.Get("/{appID}/reports/active-customers", cfg.ActiveCustomersReportHandler.GetActiveCustomersReport)
				}

				// Earnings report route
				if cfg.EarningsReportHandler != nil {
					r.Get("/{appID}/reports/earnings", cfg.EarningsReportHandler.GetEarningsReport)
				}

				// Revenue Mix report route
				if cfg.RevenueMixReportHandler != nil {
					r.Get("/{appID}/reports/revenue-mix", cfg.RevenueMixReportHandler.GetRevenueMix)
				}

				// Usage & One-Time Charges report route
				if cfg.UsageReportHandler != nil {
					r.Get("/{appID}/reports/usage", cfg.UsageReportHandler.GetUsageReport)
				}

				// Usage Trends report route (Archetype A — weekly momentum)
				if cfg.UsageTrendsReportHandler != nil {
					r.Get("/{appID}/reports/usage-trends", cfg.UsageTrendsReportHandler.GetUsageTrends)
				}

				// Subscriptions (ARPU / LTV) report route (Archetype B — composition)
				if cfg.SubscriptionsReportHandler != nil {
					r.Get("/{appID}/reports/subscriptions", cfg.SubscriptionsReportHandler.GetSubscriptions)
				}

				// Payout Schedule report route (Archetype D — schedule/timeline)
				if cfg.PayoutScheduleReportHandler != nil {
					r.Get("/{appID}/reports/payout-schedule", cfg.PayoutScheduleReportHandler.GetPayoutSchedule)
				}

				// Payout History report route (Archetype D — completed payouts)
				if cfg.PayoutHistoryReportHandler != nil {
					r.Get("/{appID}/reports/payout-history", cfg.PayoutHistoryReportHandler.GetPayoutHistory)
				}

				// Uninstall Context report route
				if cfg.UninstallContextHandler != nil {
					r.Get("/{appID}/reports/uninstall-context", cfg.UninstallContextHandler.GetUninstallContext)
				}

				// Installs report route (Growth, Archetype A — install/uninstall trend)
				if cfg.InstallsReportHandler != nil {
					r.Get("/{appID}/reports/installs", cfg.InstallsReportHandler.GetInstalls)
				}

				// Activation report route (Growth, Archetype E — install→paid funnel)
				if cfg.ActivationReportHandler != nil {
					r.Get("/{appID}/reports/activation", cfg.ActivationReportHandler.GetActivation)
				}

				// Fee Audit report route (Guard — actual vs expected Shopify fees)
				if cfg.FeeAuditReportHandler != nil {
					r.Get("/{appID}/reports/fee-audit", cfg.FeeAuditReportHandler.GetFeeAudit)
				}

				// Customer Insights report route (Customers — segmentation)
				if cfg.CustomerInsightsReportHandler != nil {
					r.Get("/{appID}/reports/customer-insights", cfg.CustomerInsightsReportHandler.GetCustomerInsights)
				}

				// Plan-label settings: name your price tiers (feeds the plan-based reports)
				if cfg.PlanLabelHandler != nil {
					r.Get("/{appID}/plan-labels", cfg.PlanLabelHandler.GetPlanLabels)
					r.Put("/{appID}/plan-labels", cfg.PlanLabelHandler.PutPlanLabels)
				}

				// Mobile ratings & reviews (public App Store / Google Play — no creds)
				if cfg.MobileReviewsHandler != nil {
					r.Get("/{appID}/mobile/reviews", cfg.MobileReviewsHandler.GetMobileReviews)
					r.Put("/{appID}/mobile/links", cfg.MobileReviewsHandler.PutMobileLinks)
				}

				// Ledger Reconciliation report route (Guard — gross = net + revenue share + processing)
				if cfg.LedgerReconReportHandler != nil {
					r.Get("/{appID}/reports/ledger-reconciliation", cfg.LedgerReconReportHandler.GetLedgerReconciliation)
				}

				// Net-New Subscriptions report route (Growth, Archetype A — new vs churned)
				if cfg.NetNewSubsReportHandler != nil {
					r.Get("/{appID}/reports/net-new-subscriptions", cfg.NetNewSubsReportHandler.GetNetNewSubs)
				}

				// Cohort retention route. Both paths hit the same handler: /cohorts is
				// used by the analytics tab; /reports/cohorts gives the reports API a
				// uniform path alongside the other reports.
				if cfg.CohortHandler != nil {
					r.Get("/{appID}/cohorts", cfg.CohortHandler.GetCohorts)
					r.Get("/{appID}/reports/cohorts", cfg.CohortHandler.GetCohorts)
				}

				// Risk summary route
				if cfg.RiskHandler != nil {
					r.Get("/{appID}/risk/summary", cfg.RiskHandler.Summary)
				}

				// Insights routes
				if cfg.InsightHandler != nil {
					r.Get("/{appID}/insights/daily", cfg.InsightHandler.GetDailyInsight)
				}

				// Install count routes
				// install count is now derived from the app-wide event stream during
				// event_sync (see EventProcessor / CountInstalls); the old manual
				// Partner-API refresh (FetchInstallCount, set-difference) is retired
				// as it produced a divergent number.
				r.Get("/{appID}/install-count", cfg.AppHandler.GetInstallCount)

				// App store slug route
				r.Patch("/{appID}/store-slug", cfg.AppHandler.UpdateStoreSlug)

				// Review routes
				if cfg.ReviewHandler != nil {
					r.Get("/{appID}/reviews", cfg.ReviewHandler.List)
					r.Post("/{appID}/reviews/scrape", cfg.ReviewHandler.Scrape)
					r.Get("/{appID}/reports/reviews", cfg.ReviewHandler.GetReviewsReport)
				}
			})
		}

		// Billing routes (requires auth)
		if cfg.BillingHandler != nil && cfg.AuthMW != nil {
			r.Route("/billing", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Post("/checkout", cfg.BillingHandler.CreateCheckout)
				r.Get("/status", cfg.BillingHandler.GetStatus)
			})
		}

		// Organization routes (requires auth)
		if cfg.OrgHandler != nil && cfg.AuthMW != nil {
			// Top-level org routes (no org context needed)
			r.Route("/orgs", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Post("/", cfg.OrgHandler.CreateOrg)
				r.Get("/", cfg.OrgHandler.ListOrgs)

				// Org-scoped routes (require org context)
				if cfg.OrgContextMW != nil {
					r.Route("/{orgId}", func(r chi.Router) {
						r.Use(cfg.OrgContextMW)
						// Reads: any active member.
						r.Get("/", cfg.OrgHandler.GetOrg)
						r.Get("/members", cfg.OrgHandler.ListMembers)

						// Org settings: OWNER only.
						r.With(lgmw.RequireOrgOwner()).Put("/", cfg.OrgHandler.UpdateOrg)
						r.With(lgmw.RequireOrgOwner()).Delete("/", cfg.OrgHandler.DeleteOrg)
						r.With(lgmw.RequireOrgOwner()).Put("/webhooks", cfg.OrgHandler.ConfigureWebhook)

						// Member management: ADMIN or OWNER (role changes: OWNER only).
						r.With(lgmw.RequireOrgAdmin()).Delete("/members/{userId}", cfg.OrgHandler.RemoveMember)
						r.With(lgmw.RequireOrgOwner()).Put("/members/{userId}/role", cfg.OrgHandler.ChangeRole)
						r.With(lgmw.RequireOrgAdmin()).Put("/members/{userId}/suspend", cfg.OrgHandler.SuspendMember)
						r.With(lgmw.RequireOrgAdmin()).Put("/members/{userId}/unsuspend", cfg.OrgHandler.UnsuspendMember)
						// Notification prefs: self-or-admin enforced in the handler.
						r.Put("/members/{userId}/notifications", cfg.OrgHandler.UpdateNotificationPrefs)

						// Invitations: ADMIN or OWNER.
						r.With(lgmw.RequireOrgAdmin()).Post("/invitations", cfg.OrgHandler.InviteMember)
						r.With(lgmw.RequireOrgAdmin()).Delete("/invitations/{id}", cfg.OrgHandler.RevokeInvitation)

						// Audit log: ADMIN or OWNER (CanViewAuditLog).
						if cfg.OrgAuditHandler != nil {
							r.With(lgmw.RequireOrgAdmin()).Get("/audit-log", cfg.OrgAuditHandler.ListAuditLog)
						}
					})
				}
			})

			// Accept invitation (outside org scope — token-based)
			r.With(cfg.AuthMW).Post("/invitations/{token}/accept", cfg.OrgHandler.AcceptInvitation)
		}

		// Tiers route (public info)
		if cfg.FeeHandler != nil {
			r.Get("/tiers", cfg.FeeHandler.ListAvailableTiers)
		}

		// Sync routes (requires auth, org-scoped when available)
		if cfg.SyncHandler != nil && cfg.AuthMW != nil {
			r.Route("/sync", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				if cfg.OrgContextMW != nil {
					r.Use(cfg.OrgContextMW)
				}
				r.Post("/", cfg.SyncHandler.SyncAllApps)
				r.Post("/{appID}", cfg.SyncHandler.SyncApp)

				// Queue-based sync routes (alongside existing sync — zero breakage)
				if cfg.QueueSyncHandler != nil {
					r.Post("/enqueue/{appID}", cfg.QueueSyncHandler.EnqueueSync)
					r.Get("/jobs", cfg.QueueSyncHandler.ListJobs)
					r.Get("/jobs/{jobID}", cfg.QueueSyncHandler.GetJobStatus)
					r.Get("/jobs/{jobID}/progress", cfg.QueueSyncHandler.GetJobProgress)
					r.Post("/jobs/{jobID}/cancel", cfg.QueueSyncHandler.CancelJob)
				}
			})
		}

		// Chat routes (requires auth, SSE streaming)
		if cfg.ChatHandler != nil && cfg.AuthMW != nil {
			r.Route("/chat", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Group(func(r chi.Router) {
					if cfg.ChatRateLimiterMW != nil {
						r.Use(cfg.ChatRateLimiterMW)
					}
					r.Post("/", cfg.ChatHandler)
				})
				if cfg.ChatModulesHandler != nil {
					r.Get("/modules", cfg.ChatModulesHandler)
				}
			})
		}

		// API key routes (requires auth)
		if cfg.APIKeyHandler != nil && cfg.AuthMW != nil {
			r.Route("/api-keys", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Get("/", cfg.APIKeyHandler.List)
				r.Post("/", cfg.APIKeyHandler.Create)
				r.Delete("/{id}", cfg.APIKeyHandler.Revoke)
			})
		}

		// Admin dashboard routes (requires auth + admin role)
		if cfg.AdminHandler != nil && cfg.AuthMW != nil && cfg.AdminMW != nil {
			r.Route("/admin", func(r chi.Router) {
				r.Use(cfg.AuthMW)
				r.Use(cfg.AdminMW)
				r.Get("/users", cfg.AdminHandler.ListUsers)
				// The platform audit log's first reader. Deliberately in this
				// group and nowhere else: cross-tenant read.
				if cfg.AuditHandler != nil {
					r.Get("/audit", cfg.AuditHandler.ListAudit)
				}
				r.Get("/onboarding", cfg.AdminHandler.OnboardingFunnel)
				r.Get("/sync", cfg.AdminHandler.ListSyncJobs)
				r.Get("/billing", cfg.AdminHandler.ListBilling)
				r.Delete("/apps/{appID}/data", cfg.AdminHandler.ResetAppData)
				r.Post("/apps/{appID}/rebuild-read-model", cfg.AdminHandler.RebuildReadModel)
				r.Post("/notifications/daily-summary", cfg.AdminHandler.TriggerDailySummary)
				r.Post("/sync/daily-catchup", cfg.AdminHandler.TriggerDailyCatchup)
			})
		}

		// Revenue API public endpoints (API key auth, rate limited, audit logged)
		if cfg.APIKeyAuthMW != nil {
			r.Group(func(r chi.Router) {
				r.Use(cfg.APIKeyAuthMW)
				if cfg.APIKeyRateLimiterMW != nil {
					r.Use(cfg.APIKeyRateLimiterMW)
				}
				if cfg.APIKeyAuditLoggerMW != nil {
					r.Use(cfg.APIKeyAuditLoggerMW)
				}

				if cfg.SubscriptionStatusHandler != nil {
					r.Get("/subscriptions/{shopify_gid}", cfg.SubscriptionStatusHandler.GetByGID)
					r.Get("/subscriptions/status", cfg.SubscriptionStatusHandler.GetByDomain)
					r.Post("/subscriptions/batch", cfg.SubscriptionStatusHandler.GetBatch)
				}
				if cfg.UsageStatusHandler != nil {
					r.Get("/usages", cfg.UsageStatusHandler.GetBySubscription)
					r.Get("/usages/{shopify_gid}", cfg.UsageStatusHandler.GetByGID)
					r.Post("/usages/batch", cfg.UsageStatusHandler.GetBatch)
				}
				if cfg.RevenueAPIGraphQLHandler != nil {
					r.Method("POST", "/graphql", cfg.RevenueAPIGraphQLHandler)
				}
			})
		}

		// Internal routes (authenticated via X-Internal-Key header)
		// Used for service-to-service calls and internal testing
		if cfg.InternalMW != nil {
			r.Route("/internal", func(r chi.Router) {
				r.Use(cfg.InternalMW)

				// Refresh install count for all apps or a specific app
				if cfg.SyncHandler != nil {
					r.Post("/sync/transactions", cfg.SyncHandler.SyncAllApps)
					r.Post("/sync/transactions/{appID}", cfg.SyncHandler.SyncApp)
				}

				// Daily catchup sync (Cloud Scheduler trigger)
				if cfg.AdminHandler != nil {
					r.Post("/sync/daily-catchup", cfg.AdminHandler.TriggerDailyCatchup)
				}
			})
		}
	})

	return r
}
