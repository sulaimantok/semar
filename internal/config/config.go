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

	"github.com/sulaimantok/semar/internal/auth"
)

// OIDC configures optional OpenID Connect single sign-on for semar-api.
type OIDC struct {
	Enabled        bool
	IssuerURL      string
	ClientID       string
	ClientSecret   string
	RedirectURL    string
	DisplayName    string
	Scopes         []string
	GroupsClaim    string
	AdminGroups    []string
	OperatorGroups []string
	ViewerGroups   []string
}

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
	// OIDC holds opt-in OpenID Connect SSO settings (disabled by default).
	OIDC OIDC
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
	oidcCfg, err := loadOIDC(getenv)
	if err != nil {
		return API{}, err
	}
	cfg.OIDC = oidcCfg
	return cfg, nil
}

const maxOIDCDisplayNameLen = 64

func loadOIDC(getenv func(string) string) (OIDC, error) {
	otherVars := []string{
		"SEMAR_OIDC_ISSUER_URL",
		"SEMAR_OIDC_CLIENT_ID",
		"SEMAR_OIDC_CLIENT_SECRET",
		"SEMAR_OIDC_REDIRECT_URL",
		"SEMAR_OIDC_DISPLAY_NAME",
		"SEMAR_OIDC_SCOPES",
		"SEMAR_OIDC_GROUPS_CLAIM",
		"SEMAR_OIDC_ADMIN_GROUPS",
		"SEMAR_OIDC_OPERATOR_GROUPS",
		"SEMAR_OIDC_VIEWER_GROUPS",
	}
	hasOther := false
	for _, k := range otherVars {
		if getenv(k) != "" {
			hasOther = true
			break
		}
	}

	rawEnabled := getenv("SEMAR_OIDC_ENABLED")
	if rawEnabled == "" {
		if hasOther {
			return OIDC{}, errors.New("SEMAR_OIDC_ENABLED must be set explicitly when other SEMAR_OIDC_* variables are present")
		}
		return OIDC{}, nil
	}
	enabled, err := strconv.ParseBool(rawEnabled)
	if err != nil {
		return OIDC{}, fmt.Errorf("SEMAR_OIDC_ENABLED: %w", err)
	}
	if !enabled {
		return OIDC{Enabled: false}, nil
	}

	issuer := getenv("SEMAR_OIDC_ISSUER_URL")
	if err := validateConfigOIDCURL("SEMAR_OIDC_ISSUER_URL", issuer); err != nil {
		return OIDC{}, err
	}
	clientID := getenv("SEMAR_OIDC_CLIENT_ID")
	if err := validateNoControl("SEMAR_OIDC_CLIENT_ID", clientID); err != nil {
		return OIDC{}, err
	}
	if strings.TrimSpace(clientID) == "" {
		return OIDC{}, errors.New("SEMAR_OIDC_CLIENT_ID is required when SEMAR_OIDC_ENABLED=true")
	}
	clientSecret := getenv("SEMAR_OIDC_CLIENT_SECRET")
	if clientSecret == "" {
		return OIDC{}, errors.New("SEMAR_OIDC_CLIENT_SECRET is required when SEMAR_OIDC_ENABLED=true")
	}
	if hasControlChars(clientSecret) {
		return OIDC{}, errors.New("SEMAR_OIDC_CLIENT_SECRET contains invalid control characters")
	}
	redirectURL := getenv("SEMAR_OIDC_REDIRECT_URL")
	if err := validateConfigOIDCURL("SEMAR_OIDC_REDIRECT_URL", redirectURL); err != nil {
		return OIDC{}, err
	}

	displayName := "SSO"
	if v := getenv("SEMAR_OIDC_DISPLAY_NAME"); v != "" {
		if err := validateNoControl("SEMAR_OIDC_DISPLAY_NAME", v); err != nil {
			return OIDC{}, err
		}
		trimmed := strings.TrimSpace(v)
		if trimmed == "" || len(trimmed) > maxOIDCDisplayNameLen {
			return OIDC{}, fmt.Errorf("SEMAR_OIDC_DISPLAY_NAME: must be 1..%d characters", maxOIDCDisplayNameLen)
		}
		displayName = trimmed
	}

	scopes := []string{"openid", "profile", "email"}
	if v := getenv("SEMAR_OIDC_SCOPES"); v != "" {
		if err := validateNoControl("SEMAR_OIDC_SCOPES", v); err != nil {
			return OIDC{}, err
		}
		parsed := splitList(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
		if len(parsed) == 0 {
			return OIDC{}, errors.New("SEMAR_OIDC_SCOPES must not be empty")
		}
		hasOpenID := false
		for _, s := range parsed {
			if s == "openid" {
				hasOpenID = true
				break
			}
		}
		if !hasOpenID {
			parsed = append([]string{"openid"}, parsed...)
		}
		scopes = parsed
	}

	groupsClaim := "groups"
	if v := getenv("SEMAR_OIDC_GROUPS_CLAIM"); v != "" {
		if err := validateNoControl("SEMAR_OIDC_GROUPS_CLAIM", v); err != nil {
			return OIDC{}, err
		}
		trimmed := strings.TrimSpace(v)
		if trimmed == "" || strings.ContainsAny(trimmed, " \t") {
			return OIDC{}, errors.New("SEMAR_OIDC_GROUPS_CLAIM must be a non-empty claim path without spaces")
		}
		groupsClaim = trimmed
	}

	adminGroups, err := parseGroupList("SEMAR_OIDC_ADMIN_GROUPS", getenv("SEMAR_OIDC_ADMIN_GROUPS"))
	if err != nil {
		return OIDC{}, err
	}
	operatorGroups, err := parseGroupList("SEMAR_OIDC_OPERATOR_GROUPS", getenv("SEMAR_OIDC_OPERATOR_GROUPS"))
	if err != nil {
		return OIDC{}, err
	}
	viewerGroups, err := parseGroupList("SEMAR_OIDC_VIEWER_GROUPS", getenv("SEMAR_OIDC_VIEWER_GROUPS"))
	if err != nil {
		return OIDC{}, err
	}
	if len(adminGroups)+len(operatorGroups)+len(viewerGroups) == 0 {
		return OIDC{}, errors.New("at least one of SEMAR_OIDC_ADMIN_GROUPS, SEMAR_OIDC_OPERATOR_GROUPS, or SEMAR_OIDC_VIEWER_GROUPS must be non-empty")
	}

	return OIDC{
		Enabled:        true,
		IssuerURL:      issuer,
		ClientID:       clientID,
		ClientSecret:   clientSecret,
		RedirectURL:    redirectURL,
		DisplayName:    displayName,
		Scopes:         scopes,
		GroupsClaim:    groupsClaim,
		AdminGroups:    adminGroups,
		OperatorGroups: operatorGroups,
		ViewerGroups:   viewerGroups,
	}, nil
}

func validateConfigOIDCURL(name, raw string) error {
	if raw == "" {
		return fmt.Errorf("%s is required when SEMAR_OIDC_ENABLED=true", name)
	}
	if strings.Contains(raw, "?") {
		return fmt.Errorf("%s: query strings are not allowed", name)
	}
	u, err := auth.ValidateOIDCURL(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if u.RawQuery != "" {
		return fmt.Errorf("%s: query strings are not allowed", name)
	}
	return nil
}

func parseGroupList(name, raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	if err := validateNoControl(name, raw); err != nil {
		return nil, err
	}
	return splitList(raw, func(r rune) bool { return r == ',' }), nil
}

func splitList(raw string, sep func(rune) bool) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, sep) {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func validateNoControl(name, s string) error {
	if hasControlChars(s) {
		return fmt.Errorf("%s contains control characters", name)
	}
	return nil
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
