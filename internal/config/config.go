// Package config loads process configuration from the environment.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// API is the configuration of semar-api.
type API struct {
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
	// DatabaseURL is a PostgreSQL connection URL (required).
	DatabaseURL string
	// MigrateOnStart applies pending migrations before serving.
	MigrateOnStart bool
	// BootstrapAdminPassword creates the "admin" user on first start when no
	// user exists. Remove it from the environment afterwards.
	BootstrapAdminPassword string
	// SessionTTL is the lifetime of a login session.
	SessionTTL time.Duration
	// CookieSecure marks the session cookie Secure; disable only for plain
	// HTTP on localhost.
	CookieSecure bool
	// KEKID identifies KEKs[KEKID], the key-encryption key that seals new
	// provider credentials (ADR-0004).
	KEKID string
	// KEKs holds the current KEK and previous ones kept for decryption until
	// `semar-api kek-rewrap` has moved every credential to the current KEK.
	KEKs map[string][]byte
	// TrustedOrigins are the public browser origins allowed to send
	// state-changing requests, for deployments behind a reverse proxy that
	// rewrites Host. Empty compares Origin with the request's Host.
	TrustedOrigins []string
	// MetricsAddr is the listen address of the separate /metrics listener;
	// empty disables it.
	MetricsAddr string
	// ConsoleIdleTimeout and ConsoleMaxDuration bound console sessions.
	ConsoleIdleTimeout time.Duration
	ConsoleMaxDuration time.Duration
	// AuditWebhookURL receives a copy of every audit event; empty disables
	// streaming. AuditWebhookSecret signs deliveries (HMAC-SHA256).
	AuditWebhookURL    string
	AuditWebhookSecret string
	// EnableProviderPower opts into OpenStack and Proxmox VM power mutations
	// (default false keeps real providers read-only for day-2 power).
	EnableProviderPower bool
}

// LoadAPI reads SEMAR_* variables via getenv (os.Getenv in production).
func LoadAPI(getenv func(string) string) (API, error) {
	cfg := API{
		HTTPAddr:        ":8080",
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 15 * time.Second,
		MigrateOnStart:  true,
		SessionTTL:      12 * time.Hour,
		CookieSecure:    true,
		KEKID:           "k1",
	}
	setString(getenv, "SEMAR_KEK_ID", &cfg.KEKID)
	keks, err := loadKeys(getenv, cfg.KEKID, "SEMAR_KEK", "SEMAR_KEK_PREVIOUS")
	if err != nil {
		return API{}, err
	}
	cfg.KEKs = keks
	cfg.BootstrapAdminPassword = getenv("SEMAR_BOOTSTRAP_ADMIN_PASSWORD")
	if v := getenv("SEMAR_SESSION_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return API{}, fmt.Errorf("SEMAR_SESSION_TTL: %w", err)
		}
		if d < time.Minute || d > 7*24*time.Hour {
			return API{}, fmt.Errorf("SEMAR_SESSION_TTL: must be between 1m and 168h, got %s", d)
		}
		cfg.SessionTTL = d
	}
	if v := getenv("SEMAR_COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return API{}, fmt.Errorf("SEMAR_COOKIE_SECURE: %w", err)
		}
		cfg.CookieSecure = b
	}
	if v := getenv("SEMAR_TRUSTED_ORIGINS"); v != "" {
		origins, err := parseOrigins(v)
		if err != nil {
			return API{}, fmt.Errorf("SEMAR_TRUSTED_ORIGINS: %w", err)
		}
		cfg.TrustedOrigins = origins
	}
	cfg.MetricsAddr = getenv("SEMAR_METRICS_ADDR")
	if v := getenv("SEMAR_AUDIT_WEBHOOK_URL"); v != "" {
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return API{}, fmt.Errorf("SEMAR_AUDIT_WEBHOOK_URL: want an http(s) URL, got %q", v)
		}
		cfg.AuditWebhookURL = v
		cfg.AuditWebhookSecret = getenv("SEMAR_AUDIT_WEBHOOK_SECRET")
		if cfg.AuditWebhookSecret != "" && len(cfg.AuditWebhookSecret) < 32 {
			return API{}, errors.New("SEMAR_AUDIT_WEBHOOK_SECRET: use at least 32 characters")
		}
	}
	for _, d := range []struct {
		name     string
		dst      *time.Duration
		def, min time.Duration
	}{
		{"SEMAR_CONSOLE_IDLE_TIMEOUT", &cfg.ConsoleIdleTimeout, 15 * time.Minute, 30 * time.Second},
		{"SEMAR_CONSOLE_MAX_DURATION", &cfg.ConsoleMaxDuration, 4 * time.Hour, time.Minute},
	} {
		*d.dst = d.def
		if v := getenv(d.name); v != "" {
			x, err := time.ParseDuration(v)
			if err != nil || x < d.min || x > 24*time.Hour {
				return API{}, fmt.Errorf("%s: want a duration between %s and 24h, got %q", d.name, d.min, v)
			}
			*d.dst = x
		}
	}
	cfg.DatabaseURL = getenv("SEMAR_DATABASE_URL")
	if cfg.DatabaseURL == "" {
		return API{}, errors.New("SEMAR_DATABASE_URL is required (postgres://user:password@host:5432/semar)")
	}
	if v := getenv("SEMAR_MIGRATE_ON_START"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return API{}, fmt.Errorf("SEMAR_MIGRATE_ON_START: %w", err)
		}
		cfg.MigrateOnStart = b
	}
	if v := getenv("SEMAR_ENABLE_PROVIDER_POWER"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return API{}, fmt.Errorf("SEMAR_ENABLE_PROVIDER_POWER: %w", err)
		}
		cfg.EnableProviderPower = b
	}
	if v := getenv("SEMAR_HTTP_ADDR"); v != "" {
		cfg.HTTPAddr = v
	}
	if v := getenv("SEMAR_LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(strings.ToUpper(v))); err != nil {
			return API{}, fmt.Errorf("SEMAR_LOG_LEVEL: %w", err)
		}
	}
	if v := getenv("SEMAR_SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return API{}, fmt.Errorf("SEMAR_SHUTDOWN_TIMEOUT: %w", err)
		}
		if d <= 0 {
			return API{}, fmt.Errorf("SEMAR_SHUTDOWN_TIMEOUT: must be positive, got %s", d)
		}
		cfg.ShutdownTimeout = d
	}
	return cfg, nil
}

// parseOrigins reads a comma-separated list of origins such as
// "https://semar.example.com,https://semar.example.com:8443". Each must be
// scheme://host[:port] exactly, as browsers send it in the Origin header.
func parseOrigins(v string) ([]string, error) {
	var out []string
	for _, o := range strings.Split(v, ",") {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		u, err := url.Parse(o)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
			(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("%q is not an origin (scheme://host[:port])", o)
		}
		out = append(out, strings.ToLower(u.Scheme+"://"+u.Host))
	}
	if len(out) == 0 {
		return nil, errors.New("no origin given")
	}
	return out, nil
}
