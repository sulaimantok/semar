package config

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

const testDBURL = "postgres://semar@localhost:5432/semar"

// apiEnv returns the minimal valid API environment plus extra.
func apiEnv(extra map[string]string) func(string) string {
	m := map[string]string{"SEMAR_DATABASE_URL": testDBURL, "SEMAR_KEK": b64key(7)}
	for k, v := range extra {
		m[k] = v
	}
	return env(m)
}

func TestLoadAPIRequiresDatabaseURL(t *testing.T) {
	if _, err := LoadAPI(env(nil)); err == nil {
		t.Fatal("LoadAPI without SEMAR_DATABASE_URL succeeded")
	}
}

func TestLoadAPIDefaults(t *testing.T) {
	cfg, err := LoadAPI(apiEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8080" || cfg.LogLevel != slog.LevelInfo || cfg.ShutdownTimeout != 15*time.Second ||
		cfg.DatabaseURL != testDBURL || !cfg.MigrateOnStart || cfg.SessionTTL != 12*time.Hour || !cfg.CookieSecure ||
		cfg.BootstrapAdminPassword != "" || cfg.KEKID != "k1" || len(cfg.KEKs["k1"]) != 32 || cfg.EnableProviderPower {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadAPIOverrides(t *testing.T) {
	cfg, err := LoadAPI(apiEnv(map[string]string{
		"SEMAR_HTTP_ADDR":             "127.0.0.1:9000",
		"SEMAR_LOG_LEVEL":             "debug",
		"SEMAR_SHUTDOWN_TIMEOUT":      "3s",
		"SEMAR_DATABASE_URL":          testDBURL,
		"SEMAR_MIGRATE_ON_START":      "false",
		"SEMAR_SESSION_TTL":           "30m",
		"SEMAR_COOKIE_SECURE":         "false",
		"SEMAR_ENABLE_PROVIDER_POWER": "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 3*time.Second || cfg.MigrateOnStart ||
		cfg.SessionTTL != 30*time.Minute || cfg.CookieSecure || !cfg.EnableProviderPower {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}

func TestLoadAPIRejectsInvalid(t *testing.T) {
	for _, m := range []map[string]string{
		{"SEMAR_LOG_LEVEL": "loud"},
		{"SEMAR_SHUTDOWN_TIMEOUT": "soon"},
		{"SEMAR_SHUTDOWN_TIMEOUT": "-1s"},
		{"SEMAR_MIGRATE_ON_START": "maybe"},
		{"SEMAR_SESSION_TTL": "10s"},
		{"SEMAR_SESSION_TTL": "720h"},
		{"SEMAR_COOKIE_SECURE": "sometimes"},
		{"SEMAR_KEK": "short"},
		{"SEMAR_KEK_PREVIOUS": "k0"},
		{"SEMAR_TRUSTED_ORIGINS": "semar.example.com"},
		{"SEMAR_TRUSTED_ORIGINS": "https://semar.example.com/app"},
		{"SEMAR_TRUSTED_ORIGINS": "ftp://semar.example.com"},
		{"SEMAR_TRUSTED_ORIGINS": " , "},
		{"SEMAR_AUDIT_WEBHOOK_URL": "siem.example.com"},
		{"SEMAR_AUDIT_WEBHOOK_URL": "https://siem.example.com/semar", "SEMAR_AUDIT_WEBHOOK_SECRET": "short"},
		{"SEMAR_CONSOLE_IDLE_TIMEOUT": "1s"},
		{"SEMAR_CONSOLE_MAX_DURATION": "48h"},
		{"SEMAR_ENABLE_PROVIDER_POWER": "yes-please"},
	} {
		m["SEMAR_DATABASE_URL"] = testDBURL
		if _, ok := m["SEMAR_KEK"]; !ok {
			m["SEMAR_KEK"] = b64key(7)
		}
		if _, err := LoadAPI(env(m)); err == nil {
			t.Errorf("LoadAPI(%v) succeeded, want error", m)
		}
	}
}

func TestLoadAPIRequiresKEK(t *testing.T) {
	if _, err := LoadAPI(env(map[string]string{"SEMAR_DATABASE_URL": testDBURL})); err == nil {
		t.Fatal("LoadAPI without SEMAR_KEK succeeded")
	}
}

func TestLoadAPIKEKRotation(t *testing.T) {
	cfg, err := LoadAPI(apiEnv(map[string]string{
		"SEMAR_KEK_ID":       "k2",
		"SEMAR_KEK":          b64key(2),
		"SEMAR_KEK_PREVIOUS": "k1=" + b64key(1),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.KEKID != "k2" || len(cfg.KEKs) != 2 || cfg.KEKs["k1"][0] != 1 || cfg.KEKs["k2"][0] != 2 {
		t.Fatalf("KEKs = %v (current %s)", cfg.KEKs, cfg.KEKID)
	}
}

func TestLoadAPITrustedOrigins(t *testing.T) {
	cfg, err := LoadAPI(apiEnv(map[string]string{
		"SEMAR_TRUSTED_ORIGINS": "https://SEMAR.example.com/, http://127.0.0.1:5173",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedOrigins) != 2 || cfg.TrustedOrigins[0] != "https://semar.example.com" || cfg.TrustedOrigins[1] != "http://127.0.0.1:5173" {
		t.Fatalf("TrustedOrigins = %v", cfg.TrustedOrigins)
	}
}

func TestLoadAPIOIDCConfig(t *testing.T) {
	// Default disabled.
	cfg, err := LoadAPI(apiEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.Enabled {
		t.Fatal("OIDC enabled by default")
	}

	// Explicit false with extra vars allowed (stays disabled).
	cfg, err = LoadAPI(apiEnv(map[string]string{
		"SEMAR_OIDC_ENABLED":    "false",
		"SEMAR_OIDC_ISSUER_URL": "https://idp.example.com",
	}))
	if err != nil {
		t.Fatalf("explicit disabled OIDC failed: %v", err)
	}
	if cfg.OIDC.Enabled {
		t.Fatal("OIDC enabled when explicitly false")
	}

	// Valid enabled configuration.
	cfg, err = LoadAPI(apiEnv(map[string]string{ //nolint:gosec // G101: test fixture
		"SEMAR_OIDC_ENABLED":       "true",
		"SEMAR_OIDC_ISSUER_URL":    "https://idp.example.com/realms/semar",
		"SEMAR_OIDC_CLIENT_ID":     "semar",
		"SEMAR_OIDC_CLIENT_SECRET": "secret-val",
		"SEMAR_OIDC_REDIRECT_URL":  "http://localhost:8080/api/v1/auth/oidc/callback",
		"SEMAR_OIDC_ADMIN_GROUPS":  "platform-admins, ops-leads",
		"SEMAR_OIDC_VIEWER_GROUPS": "readonly",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OIDC.Enabled || cfg.OIDC.DisplayName != "SSO" || cfg.OIDC.GroupsClaim != "groups" ||
		!slices.Equal(cfg.OIDC.Scopes, []string{"openid", "profile", "email"}) ||
		!slices.Equal(cfg.OIDC.AdminGroups, []string{"platform-admins", "ops-leads"}) ||
		!slices.Equal(cfg.OIDC.ViewerGroups, []string{"readonly"}) {
		t.Fatalf("unexpected OIDC config: %+v", cfg.OIDC)
	}

	// Missing openid in custom scopes is prepended automatically.
	cfg, err = LoadAPI(apiEnv(map[string]string{ //nolint:gosec // G101: test fixture
		"SEMAR_OIDC_ENABLED":         "true",
		"SEMAR_OIDC_ISSUER_URL":      "https://idp.example.com",
		"SEMAR_OIDC_CLIENT_ID":       "semar",
		"SEMAR_OIDC_CLIENT_SECRET":   "secret-val",
		"SEMAR_OIDC_REDIRECT_URL":    "https://semar.example.com/api/v1/auth/oidc/callback",
		"SEMAR_OIDC_SCOPES":          "email groups",
		"SEMAR_OIDC_DISPLAY_NAME":    "Keycloak",
		"SEMAR_OIDC_GROUPS_CLAIM":    "realm_access.roles",
		"SEMAR_OIDC_OPERATOR_GROUPS": "semar-ops",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.OIDC.Scopes, []string{"openid", "email", "groups"}) ||
		cfg.OIDC.DisplayName != "Keycloak" || cfg.OIDC.GroupsClaim != "realm_access.roles" {
		t.Fatalf("unexpected custom OIDC config: %+v", cfg.OIDC)
	}
}

func TestLoadAPIOIDCRejectsPartialAndUnsafe(t *testing.T) {
	secretMarker := "super-secret-value-never-leak" //nolint:gosec // G101: test fixture
	cases := []map[string]string{
		// Unset SEMAR_OIDC_ENABLED with partial OIDC vars.
		{"SEMAR_OIDC_ISSUER_URL": "https://idp.example.com"},
		{"SEMAR_OIDC_CLIENT_SECRET": secretMarker},
		{"SEMAR_OIDC_ENABLED": "maybe"},
		// Enabled but missing required fields.
		{"SEMAR_OIDC_ENABLED": "true"},
		{
			"SEMAR_OIDC_ENABLED": "true", "SEMAR_OIDC_ISSUER_URL": "https://idp.example.com",
			"SEMAR_OIDC_CLIENT_ID": "c", "SEMAR_OIDC_CLIENT_SECRET": secretMarker,
			"SEMAR_OIDC_REDIRECT_URL": "https://semar.example.com/cb",
			// No role groups mapped.
		},
		{
			"SEMAR_OIDC_ENABLED": "true", "SEMAR_OIDC_ISSUER_URL": "http://idp.example.com",
			"SEMAR_OIDC_CLIENT_ID": "c", "SEMAR_OIDC_CLIENT_SECRET": secretMarker,
			"SEMAR_OIDC_REDIRECT_URL": "https://semar.example.com/cb",
			"SEMAR_OIDC_ADMIN_GROUPS": "admins",
		},
		{
			"SEMAR_OIDC_ENABLED": "true", "SEMAR_OIDC_ISSUER_URL": "https://idp.example.com?q=1",
			"SEMAR_OIDC_CLIENT_ID": "c", "SEMAR_OIDC_CLIENT_SECRET": secretMarker,
			"SEMAR_OIDC_REDIRECT_URL": "https://semar.example.com/cb",
			"SEMAR_OIDC_ADMIN_GROUPS": "admins",
		},
		{ //nolint:gosec // G101: test fixture
			"SEMAR_OIDC_ENABLED": "true", "SEMAR_OIDC_ISSUER_URL": "https://idp.example.com",
			"SEMAR_OIDC_CLIENT_ID": "c", "SEMAR_OIDC_CLIENT_SECRET": "bad\nsecret",
			"SEMAR_OIDC_REDIRECT_URL": "https://semar.example.com/cb",
			"SEMAR_OIDC_ADMIN_GROUPS": "admins",
		},
		{
			"SEMAR_OIDC_ENABLED": "true", "SEMAR_OIDC_ISSUER_URL": "https://idp.example.com",
			"SEMAR_OIDC_CLIENT_ID": "c", "SEMAR_OIDC_CLIENT_SECRET": secretMarker,
			"SEMAR_OIDC_REDIRECT_URL": "https://semar.example.com/cb#frag",
			"SEMAR_OIDC_ADMIN_GROUPS": "admins",
		},
		{
			"SEMAR_OIDC_ENABLED": "true", "SEMAR_OIDC_ISSUER_URL": "https://idp.example.com",
			"SEMAR_OIDC_CLIENT_ID": "c", "SEMAR_OIDC_CLIENT_SECRET": secretMarker,
			"SEMAR_OIDC_REDIRECT_URL": "https://semar.example.com/cb",
			"SEMAR_OIDC_DISPLAY_NAME": strings.Repeat("x", 65),
			"SEMAR_OIDC_ADMIN_GROUPS": "admins",
		},
	}
	for _, m := range cases {
		_, err := LoadAPI(apiEnv(m))
		if err == nil {
			t.Errorf("LoadAPI(%v) succeeded, want error", m)
			continue
		}
		if strings.Contains(err.Error(), secretMarker) || strings.Contains(err.Error(), "bad\nsecret") {
			t.Fatalf("error message leaked client secret: %v", err)
		}
	}
}
