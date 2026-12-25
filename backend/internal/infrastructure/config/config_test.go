package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_Defaults(t *testing.T) {
	// Clear any env vars that might interfere
	os.Clearenv()

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Server.Port != "8080" {
		t.Errorf("expected default port '8080', got '%s'", cfg.Server.Port)
	}

	if cfg.Database.Host != "localhost" {
		t.Errorf("expected default host 'localhost', got '%s'", cfg.Database.Host)
	}

	if cfg.Database.Port != "5432" {
		t.Errorf("expected default port '5432', got '%s'", cfg.Database.Port)
	}

	if cfg.Database.SSLMode != "disable" {
		t.Errorf("expected default sslmode 'disable', got '%s'", cfg.Database.SSLMode)
	}
}

func TestLoad_FromYAMLFile(t *testing.T) {
	os.Clearenv()

	// Create temp config file
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	yamlContent := `
server:
  port: "9090"

database:
  host: "db.example.com"
  port: "5433"
  user: "testuser"
  password: "testpass"
  name: "testdb"
  sslmode: "require"

firebase:
  credentials_file: "/path/to/creds.json"
`
	if err := os.WriteFile(configPath, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Server.Port != "9090" {
		t.Errorf("expected port '9090', got '%s'", cfg.Server.Port)
	}

	if cfg.Database.Host != "db.example.com" {
		t.Errorf("expected host 'db.example.com', got '%s'", cfg.Database.Host)
	}

	if cfg.Database.Port != "5433" {
		t.Errorf("expected port '5433', got '%s'", cfg.Database.Port)
	}

	if cfg.Database.User != "testuser" {
		t.Errorf("expected user 'testuser', got '%s'", cfg.Database.User)
	}

	if cfg.Database.Password != "testpass" {
		t.Errorf("expected password 'testpass', got '%s'", cfg.Database.Password)
	}

	if cfg.Database.SSLMode != "require" {
		t.Errorf("expected sslmode 'require', got '%s'", cfg.Database.SSLMode)
	}

	if cfg.Firebase.CredentialsFile != "/path/to/creds.json" {
		t.Errorf("expected credentials file '/path/to/creds.json', got '%s'", cfg.Firebase.CredentialsFile)
	}
}

func TestLoad_EnvOverridesFile(t *testing.T) {
	// Create temp config file
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	yamlContent := `
server:
  port: "9090"

database:
  host: "db.example.com"
  user: "fileuser"
`
	if err := os.WriteFile(configPath, []byte(yamlContent), 0644); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	// Set env vars to override
	os.Setenv("SERVER_PORT", "7070")
	os.Setenv("DB_USER", "envuser")
	defer os.Clearenv()

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Env should override file
	if cfg.Server.Port != "7070" {
		t.Errorf("expected port '7070' (from env), got '%s'", cfg.Server.Port)
	}

	if cfg.Database.User != "envuser" {
		t.Errorf("expected user 'envuser' (from env), got '%s'", cfg.Database.User)
	}

	// File value should be used when no env override
	if cfg.Database.Host != "db.example.com" {
		t.Errorf("expected host 'db.example.com' (from file), got '%s'", cfg.Database.Host)
	}
}

func TestLoad_EnvOnly(t *testing.T) {
	os.Clearenv()
	os.Setenv("SERVER_PORT", "3000")
	os.Setenv("DB_HOST", "envhost")
	os.Setenv("DB_PASSWORD", "envpass")
	os.Setenv("FIREBASE_CREDENTIALS_FILE", "/env/creds.json")
	defer os.Clearenv()

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Server.Port != "3000" {
		t.Errorf("expected port '3000', got '%s'", cfg.Server.Port)
	}

	if cfg.Database.Host != "envhost" {
		t.Errorf("expected host 'envhost', got '%s'", cfg.Database.Host)
	}

	if cfg.Database.Password != "envpass" {
		t.Errorf("expected password 'envpass', got '%s'", cfg.Database.Password)
	}

	if cfg.Firebase.CredentialsFile != "/env/creds.json" {
		t.Errorf("expected credentials file '/env/creds.json', got '%s'", cfg.Firebase.CredentialsFile)
	}
}

func TestLoad_FirebaseRequireEmailVerified(t *testing.T) {
	// Default OFF (opt-in, avoids locking out existing/unverified users).
	os.Clearenv()
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Firebase.RequireEmailVerified {
		t.Error("expected RequireEmailVerified to default to false")
	}

	// Env can enable it.
	os.Clearenv()
	os.Setenv("FIREBASE_REQUIRE_EMAIL_VERIFIED", "true")
	defer os.Clearenv()
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Firebase.RequireEmailVerified {
		t.Error("expected FIREBASE_REQUIRE_EMAIL_VERIFIED=true to enable the gate")
	}
}

func TestLoad_FirebaseCheckRevoked(t *testing.T) {
	// Default: secure-by-default (revocation check ON).
	os.Clearenv()
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Firebase.CheckRevoked {
		t.Error("expected CheckRevoked to default to true")
	}

	// Env can disable it (latency trade-off).
	os.Clearenv()
	os.Setenv("FIREBASE_CHECK_REVOKED", "false")
	defer os.Clearenv()
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Firebase.CheckRevoked {
		t.Error("expected FIREBASE_CHECK_REVOKED=false to disable the check")
	}

	// And re-enable explicitly.
	os.Setenv("FIREBASE_CHECK_REVOKED", "true")
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg.Firebase.CheckRevoked {
		t.Error("expected FIREBASE_CHECK_REVOKED=true to enable the check")
	}
}

func TestLoad_AuditRetentionDays(t *testing.T) {
	// Default: keep forever (0), never auto-delete compliance data.
	os.Clearenv()
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Audit.RetentionDays != 0 {
		t.Errorf("expected default RetentionDays 0 (keep forever), got %d", cfg.Audit.RetentionDays)
	}

	// Env can set a window.
	os.Clearenv()
	os.Setenv("AUDIT_RETENTION_DAYS", "90")
	defer os.Clearenv()
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Audit.RetentionDays != 90 {
		t.Errorf("expected RetentionDays 90 from env, got %d", cfg.Audit.RetentionDays)
	}
}

func TestLoad_LogLevel(t *testing.T) {
	// Default: info (structured logging on, but not debug-noisy).
	os.Clearenv()
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Log.Level != "info" {
		t.Errorf("expected Log.Level to default to \"info\", got %q", cfg.Log.Level)
	}

	// Env overrides the level.
	os.Clearenv()
	os.Setenv("LOG_LEVEL", "debug")
	defer os.Clearenv()
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("expected LOG_LEVEL=debug to override to \"debug\", got %q", cfg.Log.Level)
	}
}

func TestDatabaseConfig_DSN(t *testing.T) {
	cfg := DatabaseConfig{
		Host:     "localhost",
		Port:     "5432",
		User:     "testuser",
		Password: "testpass",
		DBName:   "testdb",
		SSLMode:  "disable",
	}

	expected := "postgres://testuser:testpass@localhost:5432/testdb?sslmode=disable"
	if cfg.DSN() != expected {
		t.Errorf("expected DSN '%s', got '%s'", expected, cfg.DSN())
	}
}

// The idle timeout is served to clients by /me, so it can be changed with a
// backend env var and a restart.
//
// Baking it into the Flutter build would mean an app-store release and a full
// rollout to change a security control — and the APK path cannot be hot-fixed
// at all. The number therefore lives here.
func TestLoad_SessionIdleTimeout(t *testing.T) {
	// A conservative default, NOT zero. An operator who sets nothing must get a
	// timeout, not an unlimited session — the AUDIT_RETENTION_DAYS=0 mistake,
	// where "unset" silently meant "the most permissive option".
	os.Clearenv()
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Session.IdleTimeoutMinutes != 30 {
		t.Errorf("default IdleTimeoutMinutes = %d, want 30. Unset must mean a timeout, "+
			"never an unlimited session.", cfg.Session.IdleTimeoutMinutes)
	}
	if cfg.Session.WarnBeforeSeconds != 60 {
		t.Errorf("default WarnBeforeSeconds = %d, want 60", cfg.Session.WarnBeforeSeconds)
	}

	// Env overrides.
	os.Clearenv()
	t.Setenv("IDLE_TIMEOUT_MINUTES", "15")
	t.Setenv("IDLE_WARN_BEFORE_SECONDS", "30")
	cfg, err = Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Session.IdleTimeoutMinutes != 15 {
		t.Errorf("IdleTimeoutMinutes = %d, want 15", cfg.Session.IdleTimeoutMinutes)
	}
	if cfg.Session.WarnBeforeSeconds != 30 {
		t.Errorf("WarnBeforeSeconds = %d, want 30", cfg.Session.WarnBeforeSeconds)
	}
}

// Zero and negative must not disable the timeout.
//
// "0 means off" is the convention that made AUDIT_RETENTION_DAYS inert for
// months, and here it would be worse: a typo in a compose file would silently
// remove a security control and look like configuration.
func TestLoad_SessionIdleTimeout_RefusesToBeDisabled(t *testing.T) {
	for _, v := range []string{"0", "-1", "notanumber"} {
		os.Clearenv()
		t.Setenv("IDLE_TIMEOUT_MINUTES", v)
		cfg, err := Load("")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Session.IdleTimeoutMinutes != 30 {
			t.Errorf("IDLE_TIMEOUT_MINUTES=%q gave %d; a value that cannot be honoured "+
				"must fall back to the default, never to 'no timeout'",
				v, cfg.Session.IdleTimeoutMinutes)
		}
	}
}

// TestLoad_RefusesNonPositiveRateLimitRPS covers the gap SHOPIFY_RATE_LIMIT_RPS's
// own guard (applyEnvOverrides: `rps > 0` before accepting it) does not close: a
// YAML config file sets cfg.Shopify.RateLimitRPS directly via yaml.Unmarshal, with
// no such check. rate_limit_rps: 0 would otherwise reach
// external.RedisRateLimiter.Wait, whose Lua script divides by the refill rate on
// every blocked call — 0 is a division by zero (Lua's +Inf), not a merely-missing
// value like the fields config.Validate() warns about. Load must refuse it with an
// error, not warn and continue.
func TestLoad_RefusesNonPositiveRateLimitRPS(t *testing.T) {
	for _, rps := range []string{"0", "-1", "-3.5"} {
		tmpDir := t.TempDir()
		configPath := filepath.Join(tmpDir, "config.yaml")
		yamlContent := "shopify:\n  rate_limit_rps: " + rps + "\n"
		if err := os.WriteFile(configPath, []byte(yamlContent), 0644); err != nil {
			t.Fatalf("failed to write config file: %v", err)
		}

		os.Clearenv()
		if _, err := Load(configPath); err == nil {
			t.Errorf("shopify.rate_limit_rps: %s in the config file: want Load to refuse it with "+
				"an error (it would divide-by-zero / go negative in the Redis rate limiter's Lua "+
				"script), got nil error", rps)
		}
	}
}

// The default (no file, no env) must still load cleanly — the new check must not
// reject the zero-value path that every other test in this file relies on.
func TestLoad_Defaults_RateLimitRPSPositive(t *testing.T) {
	os.Clearenv()
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Shopify.RateLimitRPS <= 0 {
		t.Fatalf("default shopify.rate_limit_rps = %v, want > 0", cfg.Shopify.RateLimitRPS)
	}
}
