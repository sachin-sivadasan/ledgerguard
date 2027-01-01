package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"go.uber.org/zap"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Database   DatabaseConfig   `yaml:"database"`
	Firebase   FirebaseConfig   `yaml:"firebase"`
	Shopify    ShopifyConfig    `yaml:"shopify"`
	Encryption EncryptionConfig `yaml:"encryption"`
	OpenAI     OpenAIConfig     `yaml:"openai"`
	Chat       ChatConfig       `yaml:"chat"`
	Razorpay   RazorpayConfig   `yaml:"razorpay"`
	Redis      RedisConfig      `yaml:"redis"`
	Queue      QueueConfig      `yaml:"queue"`
	Mixpanel   MixpanelConfig   `yaml:"mixpanel"`
	Audit      AuditConfig      `yaml:"audit"`
	Session    SessionConfig    `yaml:"session"`
	Log        LogConfig        `yaml:"log"`
	Webhook    WebhookConfig    `yaml:"webhook"`
	Role       string           `yaml:"role"` // "api", "worker", "scheduler", "all" (default "all")
}

type LogConfig struct {
	// Level: debug|info|warn|error (default info). Set via LOG_LEVEL.
	Level string `yaml:"level"`
}

// SessionConfig is the client session policy, served to clients by GET /me.
//
// It lives here and not in the Flutter build because a compiled-in value needs
// an app release to change — and for the APK that is an app-store release with
// no way to hot-fix. A security control nobody can adjust without shipping a
// binary is one that never gets adjusted. Backend env var plus a restart
// instead; clients pick it up on their next /me.
type SessionConfig struct {
	// IdleTimeoutMinutes is how long a client may sit with no interaction
	// before it signs the user out. Set via IDLE_TIMEOUT_MINUTES.
	//
	// There is deliberately NO "0 disables it". Unset, zero, negative and
	// unparseable all fall back to this default — see the loader. The
	// AUDIT_RETENTION_DAYS default of 0 meant "keep forever" and so an absent
	// decision read as a cautious one for months; the same shape here would let
	// a typo in a compose file silently remove the control while looking like
	// configuration.
	IdleTimeoutMinutes int `yaml:"idle_timeout_minutes"`

	// WarnBeforeSeconds is how long the client warns before signing out, so an
	// idle timeout does not silently discard someone's work.
	WarnBeforeSeconds int `yaml:"warn_before_seconds"`
}

type AuditConfig struct {
	// RetentionDays prunes rows older than this many days, on a daily schedule,
	// from every audit table that registers a pruner. Set via AUDIT_RETENTION_DAYS.
	//
	// Default 0 = keep forever. That is the ABSENCE of a decision, not a cautious
	// one: indefinite retention of personal data cuts against DPDPA minimisation,
	// and an operator who never sets the variable has not chosen anything. The
	// comment here used to call it an opt-in compliance stance, which read as
	// deliberate. The deployed value is set in deploy/cohost (180 days).
	RetentionDays int `yaml:"retention_days"`
}

type MixpanelConfig struct {
	Token string `yaml:"token"`
}

type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

type QueueConfig struct {
	// Enabled is a deprecated alias: QUEUE_ENABLED keeps setting both OwnsSync
	// and RunsWorkers below for backward compatibility (there is a live .env
	// on Hetzner that sets it), and this field itself is still read by the
	// two call sites that do not yet need the role split. Prefer OwnsSync /
	// RunsWorkers in new code.
	Enabled bool `yaml:"enabled"`

	// OwnsSync says whether the queue — not the legacy in-process
	// SyncScheduler/SyncHandler path — owns syncing for this deployment.
	// A process can have OwnsSync=true while RunsWorkers=false (e.g. a
	// future ROLE=api instance): it must refuse the legacy sync routes
	// without itself running worker pools.
	OwnsSync bool `yaml:"owns_sync"`

	// RunsWorkers says whether this process should start the queue's worker
	// pools and recovery service. Independent of OwnsSync so a non-worker
	// process can still defer to the queue for sync ownership.
	RunsWorkers           bool   `yaml:"runs_workers"`
	NumWorkers            int    `yaml:"num_workers"`
	FullSyncWorkers       int    `yaml:"full_sync_workers"`
	RecoveryInterval      string `yaml:"recovery_interval"`       // e.g. "10m"
	ProgressRedisInterval string `yaml:"progress_redis_interval"` // e.g. "2s"
	ProgressDBInterval    string `yaml:"progress_db_interval"`    // e.g. "30s"
}

type RazorpayConfig struct {
	KeyID         string `yaml:"key_id"`
	KeySecret     string `yaml:"key_secret"`
	WebhookSecret string `yaml:"webhook_secret"`
	StarterPlanID string `yaml:"starter_plan_id"`
	ProPlanID     string `yaml:"pro_plan_id"`
}

type OpenAIConfig struct {
	APIKey string `yaml:"api_key"`
	Model  string `yaml:"model"` // default "gpt-4o"
}

// ChatConfig bounds the AI spend exposure on POST /api/v1/chat (see
// internal/chat/handler.go and internal/interfaces/http/middleware/chat_rate_limiter.go).
// Two independent bounds, both configurable rather than hardcoded:
//   - RateLimitPerUser / RateLimitWindowSeconds: how many chat requests one
//     authenticated user may issue per window, enforced fleet-wide via Redis.
//   - MaxTokens: the completion-size cap sent to the AI provider on every call,
//     including every iteration of the tool-call loop (maxToolIterations bounds the
//     COUNT of paid calls; this bounds the SIZE of each one).
type ChatConfig struct {
	RateLimitPerUser       int `yaml:"rate_limit_per_user"`       // default 20
	RateLimitWindowSeconds int `yaml:"rate_limit_window_seconds"` // default 600 (10 min)
	MaxTokens              int `yaml:"max_tokens"`                // default 1024
}

type ServerConfig struct {
	Port        string `yaml:"port"`
	InternalKey string `yaml:"internal_key"` // Key for internal service authentication
	// PlatformAdmins are the email addresses allowed on /api/v1/admin — the
	// cross-tenant operator surface. This is NOT an org role: every signup is
	// RoleOwner, so the role table cannot express "runs LedgerGuard". Empty
	// means nobody, which is the correct default. Set via PLATFORM_ADMIN_EMAILS
	// as a comma-separated list.
	PlatformAdmins []string `yaml:"platform_admins"`
}

type DatabaseConfig struct {
	Host           string `yaml:"host"`
	Port           string `yaml:"port"`
	User           string `yaml:"user"`
	Password       string `yaml:"password"`
	DBName         string `yaml:"name"`
	SSLMode        string `yaml:"sslmode"`
	MigrationsPath string `yaml:"migrations_path"`
	// MaxConns/MinConns size this process's pgxpool. Defaults (25/5) keep a
	// single ROLE=all instance's behaviour unchanged from before these
	// existed. A multi-instance deployment (Task 7) sets them per role via
	// DB_MAX_CONNS/DB_MIN_CONNS so N replicas' pools sum to less than
	// Postgres's max_connections — see the compose file's connection-budget
	// comment for the arithmetic.
	MaxConns int `yaml:"max_conns"`
	MinConns int `yaml:"min_conns"`
}

type FirebaseConfig struct {
	CredentialsFile string `yaml:"credentials_file"`
	// CheckRevoked verifies ID tokens against Firebase revocation on every request
	// (rejects signed-out/disabled sessions before natural ~1h expiry). Costs one
	// Firebase GetUser call per authenticated request; default true. Set
	// FIREBASE_CHECK_REVOKED=false to trade the check for lower latency.
	CheckRevoked bool `yaml:"check_revoked"`
	// RequireEmailVerified rejects authenticated requests whose Firebase token reports
	// an unverified email. Default false (opt-in): enabling it requires the client to
	// send verification emails AND existing users to verify, or they lock out. Set via
	// FIREBASE_REQUIRE_EMAIL_VERIFIED=true once those are in place.
	RequireEmailVerified bool `yaml:"require_email_verified"`
}

type ShopifyConfig struct {
	ClientID          string  `yaml:"client_id"`
	ClientSecret      string  `yaml:"client_secret"`
	RedirectURI       string  `yaml:"redirect_uri"`
	Scopes            string  `yaml:"scopes"`
	RateLimitRPS      float64 `yaml:"rate_limit_rps"`      // Requests per second for Partner API (default: 3)
	PartnerAPIURL     string  `yaml:"partner_api_url"`     // Override base URL (for mock server)
	StorefrontBaseURL string  `yaml:"storefront_base_url"` // Override storefront URL (for mock server)
}

type EncryptionConfig struct {
	MasterKey string `yaml:"master_key"`
}

// Load loads configuration from file and environment variables.
// Priority: defaults < config file < environment variables
func Load(configPath string) (*Config, error) {
	// Start with defaults
	cfg := &Config{
		Server: ServerConfig{
			Port: "8080",
		},
		Session: SessionConfig{
			// Not zero. Unset must mean "a timeout", never "unlimited".
			IdleTimeoutMinutes: 30,
			WarnBeforeSeconds:  60,
		},
		Database: DatabaseConfig{
			Host:           "localhost",
			Port:           "5432",
			User:           "postgres",
			DBName:         "ledgerguard",
			SSLMode:        "disable",
			MigrationsPath: "migrations",
			MaxConns:       25,
			MinConns:       5,
		},
		Shopify: ShopifyConfig{
			RateLimitRPS: 3.0, // Default 3 requests per second for Partner API
		},
		OpenAI: OpenAIConfig{
			Model: "gpt-4o",
		},
		Chat: ChatConfig{
			// 20 requests / 10 minutes: generous enough for an interactive back-and-forth
			// (a message every ~30s), tight enough to cut off a script hammering the
			// endpoint at wire speed, each request being up to maxToolIterations (5) paid
			// model calls. Deliberately not per-minute like the API-key limiter (60/60s) —
			// that limit is sized for machine-to-machine polling, this one for a human
			// typing.
			RateLimitPerUser:       20,
			RateLimitWindowSeconds: 600,
			MaxTokens:              1024,
		},
		Queue: QueueConfig{
			Enabled:               false,
			OwnsSync:              false,
			RunsWorkers:           false,
			NumWorkers:            3,
			FullSyncWorkers:       1,
			RecoveryInterval:      "10m",
			ProgressRedisInterval: "2s",
			ProgressDBInterval:    "30s",
		},
		Firebase: FirebaseConfig{
			CheckRevoked: true, // secure by default; disable via FIREBASE_CHECK_REVOKED=false
		},
		Log: LogConfig{
			Level: "info",
		},
		Role: "all", // Default role is "all" for backward compatibility
	}

	// Load from file if provided
	if configPath != "" {
		if err := loadFromFile(configPath, cfg); err != nil {
			return nil, fmt.Errorf("failed to load config file: %w", err)
		}
	}

	// Override with environment variables
	applyEnvOverrides(cfg)

	// RateLimitRPS must be strictly positive. applyEnvOverrides already guards
	// the env var path (SHOPIFY_RATE_LIMIT_RPS is ignored unless > 0), but a
	// YAML config file is unmarshalled straight into cfg.Shopify.RateLimitRPS
	// with no such guard, so `rate_limit_rps: 0` (or a negative value) sails
	// through silently. That is not a merely-missing value like the fields
	// Validate() below warns about — it is a value that makes the Partner API
	// rate limiter's math undefined: the Redis Lua bucket's unmet-wait branch
	// computes (1 - tokens) / refill_rate, so refill_rate == 0 divides by
	// zero (Lua's +inf), and the legacy in-process limiter's token bucket
	// would stop refilling entirely. Refuse it here, at the same place that
	// already turns a load failure into a hard error, rather than let a
	// config typo surface as an unbounded wait or a +Inf Duration conversion
	// deep inside the rate limiter.
	if cfg.Shopify.RateLimitRPS <= 0 {
		return nil, fmt.Errorf("shopify.rate_limit_rps must be greater than 0, got %v", cfg.Shopify.RateLimitRPS)
	}

	return cfg, nil
}

func loadFromFile(path string, cfg *Config) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return fmt.Errorf("failed to parse yaml: %w", err)
	}

	return nil
}

// splitList parses a comma-separated env value, dropping empty entries.
func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func applyEnvOverrides(cfg *Config) {
	// Server
	if v := os.Getenv("SERVER_PORT"); v != "" {
		cfg.Server.Port = v
	}
	if v := os.Getenv("INTERNAL_KEY"); v != "" {
		cfg.Server.InternalKey = v
	}
	if v := os.Getenv("PLATFORM_ADMIN_EMAILS"); v != "" {
		cfg.Server.PlatformAdmins = splitList(v)
	}

	// Database
	if v := os.Getenv("DB_HOST"); v != "" {
		cfg.Database.Host = v
	}
	if v := os.Getenv("DB_PORT"); v != "" {
		cfg.Database.Port = v
	}
	if v := os.Getenv("DB_USER"); v != "" {
		cfg.Database.User = v
	}
	if v := os.Getenv("DB_PASSWORD"); v != "" {
		cfg.Database.Password = v
	}
	if v := os.Getenv("DB_NAME"); v != "" {
		cfg.Database.DBName = v
	}
	if v := os.Getenv("DB_SSLMODE"); v != "" {
		cfg.Database.SSLMode = v
	}
	if v := os.Getenv("DB_MIGRATIONS_PATH"); v != "" {
		cfg.Database.MigrationsPath = v
	}
	if v := os.Getenv("DB_MAX_CONNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Database.MaxConns = n
		}
	}
	if v := os.Getenv("DB_MIN_CONNS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Database.MinConns = n
		}
	}

	// Firebase
	if v := os.Getenv("FIREBASE_CREDENTIALS_FILE"); v != "" {
		cfg.Firebase.CredentialsFile = v
	}
	if v := os.Getenv("FIREBASE_CHECK_REVOKED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Firebase.CheckRevoked = b
		}
	}
	if v := os.Getenv("FIREBASE_REQUIRE_EMAIL_VERIFIED"); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Firebase.RequireEmailVerified = b
		}
	}

	// Shopify
	if v := os.Getenv("SHOPIFY_CLIENT_ID"); v != "" {
		cfg.Shopify.ClientID = v
	}
	if v := os.Getenv("SHOPIFY_CLIENT_SECRET"); v != "" {
		cfg.Shopify.ClientSecret = v
	}
	if v := os.Getenv("SHOPIFY_REDIRECT_URI"); v != "" {
		cfg.Shopify.RedirectURI = v
	}
	if v := os.Getenv("SHOPIFY_SCOPES"); v != "" {
		cfg.Shopify.Scopes = v
	}
	if v := os.Getenv("SHOPIFY_RATE_LIMIT_RPS"); v != "" {
		if rps, err := strconv.ParseFloat(v, 64); err == nil && rps > 0 {
			cfg.Shopify.RateLimitRPS = rps
		}
	}
	if v := os.Getenv("SHOPIFY_PARTNER_API_URL"); v != "" {
		cfg.Shopify.PartnerAPIURL = v
	}

	// Encryption
	if v := os.Getenv("ENCRYPTION_MASTER_KEY"); v != "" {
		cfg.Encryption.MasterKey = v
	}

	// OpenAI
	if v := os.Getenv("OPENAI_API_KEY"); v != "" {
		cfg.OpenAI.APIKey = v
	}
	if v := os.Getenv("OPENAI_MODEL"); v != "" {
		cfg.OpenAI.Model = v
	}

	// Chat (AI-spend bounds — see ChatConfig doc comment)
	if v := os.Getenv("CHAT_RATE_LIMIT_PER_USER"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Chat.RateLimitPerUser = n
		}
	}
	if v := os.Getenv("CHAT_RATE_LIMIT_WINDOW_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Chat.RateLimitWindowSeconds = n
		}
	}
	if v := os.Getenv("CHAT_MAX_TOKENS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Chat.MaxTokens = n
		}
	}

	// Razorpay
	if v := os.Getenv("RAZORPAY_KEY_ID"); v != "" {
		cfg.Razorpay.KeyID = v
	}
	if v := os.Getenv("RAZORPAY_KEY_SECRET"); v != "" {
		cfg.Razorpay.KeySecret = v
	}
	if v := os.Getenv("RAZORPAY_WEBHOOK_SECRET"); v != "" {
		cfg.Razorpay.WebhookSecret = v
	}
	if v := os.Getenv("RAZORPAY_STARTER_PLAN_ID"); v != "" {
		cfg.Razorpay.StarterPlanID = v
	}
	if v := os.Getenv("RAZORPAY_PRO_PLAN_ID"); v != "" {
		cfg.Razorpay.ProPlanID = v
	}

	// Redis
	if v := os.Getenv("REDIS_ADDR"); v != "" {
		cfg.Redis.Addr = v
	}
	if v := os.Getenv("REDIS_PASSWORD"); v != "" {
		cfg.Redis.Password = v
	}
	if v := os.Getenv("REDIS_DB"); v != "" {
		if db, err := strconv.Atoi(v); err == nil {
			cfg.Redis.DB = db
		}
	}

	// Mixpanel
	if v := os.Getenv("MIXPANEL_TOKEN"); v != "" {
		cfg.Mixpanel.Token = v
	}

	// Session policy. A value that cannot be honoured keeps the default rather
	// than disabling the timeout; see SessionConfig.
	if v := os.Getenv("IDLE_TIMEOUT_MINUTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Session.IdleTimeoutMinutes = n
		}
	}
	if v := os.Getenv("IDLE_WARN_BEFORE_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Session.WarnBeforeSeconds = n
		}
	}

	// Audit retention
	if v := os.Getenv("AUDIT_RETENTION_DAYS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.Audit.RetentionDays = n
		}
	}

	// Logging
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		cfg.Log.Level = v
	}

	// Role (process role: api, worker, scheduler, all). Set via ROLE.
	if v := os.Getenv("ROLE"); v != "" {
		cfg.Role = v
	}

	// Shopify webhook ingestion (F74). Its own function because, unlike every
	// override above, an UNSET variable is meaningful here: it must produce
	// "off" explicitly rather than leave whatever the YAML or the zero value
	// happened to hold.
	applyWebhookEnv(cfg)

	// Queue. QUEUE_ENABLED is the existing operator-facing switch and keeps
	// setting all three fields, so a deployment that only ever set this var
	// (there is a live one on Hetzner) does not change behaviour from this
	// split alone. QUEUE_OWNS_SYNC / QUEUE_RUNS_WORKERS let a process set the
	// two meanings independently — applied after, so they can override the
	// alias — which one boolean could not express (ROLE=api needs
	// OwnsSync=true, RunsWorkers=false).
	if v := os.Getenv("QUEUE_ENABLED"); v != "" {
		b := v == "true" || v == "1"
		cfg.Queue.Enabled = b
		cfg.Queue.OwnsSync = b
		cfg.Queue.RunsWorkers = b
	}
	if v := os.Getenv("QUEUE_OWNS_SYNC"); v != "" {
		cfg.Queue.OwnsSync = v == "true" || v == "1"
	}
	if v := os.Getenv("QUEUE_RUNS_WORKERS"); v != "" {
		cfg.Queue.RunsWorkers = v == "true" || v == "1"
	}
	if v := os.Getenv("QUEUE_NUM_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Queue.NumWorkers = n
		}
	}
	if v := os.Getenv("QUEUE_FULL_SYNC_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Queue.FullSyncWorkers = n
		}
	}
}

func (d *DatabaseConfig) DSN() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?sslmode=%s",
		d.User, d.Password, d.Host, d.Port, d.DBName, d.SSLMode,
	)
}

// criticalConfigFields is the single list of config fields whose absence is
// critical (vs. merely worth a Warn) — the ONE list of critical fields in
// this package. Both ValidationWarning.IsCritical (which the boot-time log
// in cmd/server/main.go uses to pick Error vs Warn) and HasCriticalWarnings
// read this same var, so there is no second list to drift out of sync with
// it.
var criticalConfigFields = map[string]bool{
	"database.password":         true,
	"firebase.credentials_file": true,
	"encryption.master_key":     true,
}

// ValidationWarning represents a configuration validation warning
type ValidationWarning struct {
	Field   string
	Message string
}

// IsCritical reports whether this warning is for a field in
// criticalConfigFields — i.e. whether its absence should be treated as an
// operational error rather than a merely-worth-noting gap (e.g. a dev box
// with no Shopify OAuth creds is a healthy configuration, not a broken one).
func (w ValidationWarning) IsCritical() bool {
	return criticalConfigFields[w.Field]
}

// Validate checks the configuration and returns warnings for missing critical values.
// This does not return an error - warnings are informational.
func (c *Config) Validate() []ValidationWarning {
	var warnings []ValidationWarning

	// Database password is critical for production
	if c.Database.Password == "" {
		warnings = append(warnings, ValidationWarning{
			Field:   "database.password",
			Message: "Database password is empty. Set DB_PASSWORD environment variable.",
		})
	}

	// Firebase credentials are required for authentication
	if c.Firebase.CredentialsFile == "" {
		warnings = append(warnings, ValidationWarning{
			Field:   "firebase.credentials_file",
			Message: "Firebase credentials file not set. Set FIREBASE_CREDENTIALS_FILE environment variable.",
		})
	}

	// Shopify OAuth credentials are required for partner integration
	if c.Shopify.ClientID == "" {
		warnings = append(warnings, ValidationWarning{
			Field:   "shopify.client_id",
			Message: "Shopify client ID not set. Set SHOPIFY_CLIENT_ID environment variable.",
		})
	}
	if c.Shopify.ClientSecret == "" {
		warnings = append(warnings, ValidationWarning{
			Field:   "shopify.client_secret",
			Message: "Shopify client secret not set. Set SHOPIFY_CLIENT_SECRET environment variable.",
		})
	}

	// Encryption key is critical for token security
	if c.Encryption.MasterKey == "" {
		warnings = append(warnings, ValidationWarning{
			Field:   "encryption.master_key",
			Message: "Encryption master key not set. Set ENCRYPTION_MASTER_KEY environment variable.",
		})
	} else if len(c.Encryption.MasterKey) < 32 {
		warnings = append(warnings, ValidationWarning{
			Field:   "encryption.master_key",
			Message: "Encryption master key should be at least 32 characters for AES-256.",
		})
	}

	return warnings
}

// HasCriticalWarnings returns true if any validation warning is for a critical field
func (c *Config) HasCriticalWarnings() bool {
	for _, w := range c.Validate() {
		if w.IsCritical() {
			return true
		}
	}
	return false
}

// Webhook verification modes (F74).
const (
	// WebhookVerifyOff is the DEFAULT. The token-scoped webhook routes are not
	// mounted at all, so there is no ingress surface rather than a protected
	// one. This matches the behaviour before F74: the webhooks have never been
	// registered with Shopify, so nothing is lost by it.
	WebhookVerifyOff = "off"

	// WebhookVerifyOn mounts the routes. A delivery must carry a token that
	// resolves to an app or it is refused with 401 and no handler runs.
	WebhookVerifyOn = "on"
)

// WebhookConfig controls Shopify webhook ingestion.
type WebhookConfig struct {
	// VerifyMode is "off" (default) or "on" — see the constants above.
	VerifyMode string `yaml:"verify_mode"`
}

// Enabled reports whether the token-scoped webhook routes should be mounted.
func (w WebhookConfig) Enabled() bool { return w.VerifyMode == WebhookVerifyOn }

// applyWebhookEnv reads WEBHOOK_VERIFY_MODE.
//
// Anything that is not exactly "on" — after trimming and lowercasing — means
// OFF. That is deliberate in both directions:
//
//   - A typo ("enforce", "true", "1") must not be what exposes an ingress
//     endpoint, so unknown values fail CLOSED.
//   - But case and surrounding whitespace are the two mistakes an operator
//     actually makes in a .env file, and neither should silently disable the
//     thing they just tried to enable. "ON" and " on " mean on.
//
// An unrecognised non-empty value is logged at Error rather than ignored: the
// operator believes webhooks are live, and silence would let them keep
// believing it.
func applyWebhookEnv(cfg *Config) {
	cfg.Webhook.VerifyMode = WebhookVerifyOff

	raw, set := os.LookupEnv("WEBHOOK_VERIFY_MODE")
	if !set {
		return
	}
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "":
		return
	case WebhookVerifyOn:
		cfg.Webhook.VerifyMode = WebhookVerifyOn
	case WebhookVerifyOff:
		return
	default:
		zap.L().Error("WEBHOOK_VERIFY_MODE is not a recognised value; webhook ingestion stays OFF",
			zap.String("received", raw),
			zap.String("expected", "on | off"),
			zap.String("effective", WebhookVerifyOff))
	}
}
