package labcheck

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sulaimantok/semar/internal/driver/openstack"
	"github.com/sulaimantok/semar/internal/driver/proxmox"
)

const (
	defaultTimeout    = 30 * time.Second
	maxSecretFileSize = 64 << 10
)

var (
	errInvalidURL        = errors.New("endpoint URL must use http or https with a non-empty host")
	errURLHasCredentials = errors.New("endpoint URL must not embed credentials")
)

// ProviderFilter selects which provider suites to execute.
const (
	ProviderAll       = "all"
	ProviderOpenStack = "openstack"
	ProviderProxmox   = "proxmox"
)

// OpenStackAppCred holds Keystone v3 application credential fields.
type OpenStackAppCred struct {
	ID     string
	Secret string
}

// LogValue implements slog.LogValuer without exposing credentials.
func (c OpenStackAppCred) LogValue() slog.Value {
	return slog.GroupValue(slog.Bool("configured", c.ID != "" && c.Secret != ""))
}

// String implements fmt.Stringer without exposing credentials.
func (c OpenStackAppCred) String() string {
	return fmt.Sprintf("OpenStackAppCred{configured:%t}", c.ID != "" && c.Secret != "")
}

// OpenStackPasswordAuth holds Keystone v3 project-scoped password auth fields.
type OpenStackPasswordAuth struct {
	Username          string
	Password          string
	UserDomainName    string
	ProjectID         string
	ProjectName       string
	ProjectDomainName string
}

// LogValue implements slog.LogValuer without exposing credentials.
func (c OpenStackPasswordAuth) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Bool("configured", c.Username != "" && c.Password != ""),
		slog.String("user_domain", c.UserDomainName),
		slog.String("project_domain", c.ProjectDomainName),
		slog.Bool("has_project_id", c.ProjectID != ""),
		slog.Bool("has_project_name", c.ProjectName != ""),
	)
}

// String implements fmt.Stringer without exposing credentials.
func (c OpenStackPasswordAuth) String() string {
	return fmt.Sprintf("OpenStackPasswordAuth{configured:%t UserDomain:%q ProjectDomain:%q}",
		c.Username != "" && c.Password != "", c.UserDomainName, c.ProjectDomainName)
}

// OpenStackConfig describes how to reach and authenticate to OpenStack.
type OpenStackConfig struct {
	AuthURL        string
	Region         string
	Interface      string
	TLSFingerprint string
	AllProjects    bool
	AppCred        *OpenStackAppCred
	Password       *OpenStackPasswordAuth
}

// LogValue implements slog.LogValuer without exposing credentials.
func (c OpenStackConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("auth_url", c.AuthURL),
		slog.String("region", c.Region),
		slog.String("interface", c.Interface),
		slog.Bool("tls_pinned", c.TLSFingerprint != ""),
		slog.Bool("all_projects", c.AllProjects),
		slog.Bool("has_app_cred", c.AppCred != nil),
		slog.Bool("has_password", c.Password != nil),
	)
}

// String implements fmt.Stringer without exposing credentials.
func (c OpenStackConfig) String() string {
	return fmt.Sprintf("OpenStackConfig{AuthURL:%q Region:%q Interface:%q AllProjects:%t AppCred:%t Password:%t}",
		c.AuthURL, c.Region, c.Interface, c.AllProjects, c.AppCred != nil, c.Password != nil)
}

// ProxmoxConfig describes how to reach and authenticate to Proxmox VE.
type ProxmoxConfig struct {
	Endpoints      []string
	TLSFingerprint string
	TokenID        string
	TokenSecret    string
}

// LogValue implements slog.LogValuer without exposing credentials.
func (c ProxmoxConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Int("endpoints", len(c.Endpoints)),
		slog.Bool("tls_pinned", c.TLSFingerprint != ""),
		slog.Bool("has_token", c.TokenID != "" && c.TokenSecret != ""),
	)
}

// String implements fmt.Stringer without exposing credentials.
func (c ProxmoxConfig) String() string {
	return fmt.Sprintf("ProxmoxConfig{Endpoints:%d TLSPinned:%t HasToken:%t}",
		len(c.Endpoints), c.TLSFingerprint != "", c.TokenID != "" && c.TokenSecret != "")
}

// Config configures one lab verification run.
type Config struct {
	Provider  string
	Timeout   time.Duration
	OpenStack OpenStackConfig
	Proxmox   ProxmoxConfig
}

// LogValue implements slog.LogValuer without exposing credentials.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("provider", c.Provider),
		slog.Duration("timeout", c.Timeout),
		slog.Any("openstack", c.OpenStack),
		slog.Any("proxmox", c.Proxmox),
	)
}

// String implements fmt.Stringer without exposing credentials.
func (c Config) String() string {
	return fmt.Sprintf("Config{Provider:%q Timeout:%s OpenStack:%s Proxmox:%s}",
		c.Provider, c.Timeout, c.OpenStack.String(), c.Proxmox.String())
}

// Overrides carries non-secret CLI overrides applied on top of env/file settings.
type Overrides struct {
	Provider              string
	Timeout               time.Duration
	OpenStackAllProjects  string // "", "true", or "false"
	OpenStackSecretFile   string
	OpenStackPasswordFile string
	ProxmoxSecretFile     string
}

// LoadConfig reads non-secret options and credentials from env vars and secret files.
func LoadConfig(getenv func(string) string, ov Overrides) (Config, error) {
	cfg := Config{
		Provider: ProviderAll,
		Timeout:  defaultTimeout,
	}
	if p := strings.ToLower(strings.TrimSpace(ov.Provider)); p != "" {
		cfg.Provider = p
	} else if p := strings.ToLower(strings.TrimSpace(getenv("SEMAR_LAB_PROVIDER"))); p != "" {
		cfg.Provider = p
	}
	switch cfg.Provider {
	case ProviderAll, ProviderOpenStack, ProviderProxmox:
	default:
		return Config{}, fmt.Errorf("invalid provider %q (want all, openstack, or proxmox)", cfg.Provider)
	}

	if ov.Timeout > 0 {
		cfg.Timeout = ov.Timeout
	} else if raw := strings.TrimSpace(getenv("SEMAR_LAB_TIMEOUT")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("invalid SEMAR_LAB_TIMEOUT %q", raw)
		}
		cfg.Timeout = d
	}

	osCfg, err := loadOpenStackConfig(getenv, ov)
	if err != nil {
		return Config{}, err
	}
	cfg.OpenStack = osCfg

	pveCfg, err := loadProxmoxConfig(getenv, ov)
	if err != nil {
		return Config{}, err
	}
	cfg.Proxmox = pveCfg
	return cfg, nil
}

func loadOpenStackConfig(getenv func(string) string, ov Overrides) (OpenStackConfig, error) {
	cfg := OpenStackConfig{
		AuthURL:        strings.TrimSpace(getenv("SEMAR_LAB_OS_AUTH_URL")),
		Region:         strings.TrimSpace(getenv("SEMAR_LAB_OS_REGION")),
		Interface:      strings.TrimSpace(getenv("SEMAR_LAB_OS_INTERFACE")),
		TLSFingerprint: strings.TrimSpace(getenv("SEMAR_LAB_OS_TLS_FINGERPRINT")),
	}
	if cfg.AuthURL != "" {
		clean, err := validateHTTPURL(cfg.AuthURL)
		if err != nil {
			return OpenStackConfig{}, fmt.Errorf("openstack AuthURL: %w", err)
		}
		cfg.AuthURL = clean
	}

	secretFile := firstNonEmpty(ov.OpenStackSecretFile, getenv("SEMAR_LAB_OS_SECRET_FILE"))
	if secretFile != "" {
		sec, err := readSecretFile(secretFile)
		if err != nil {
			return OpenStackConfig{}, fmt.Errorf("openstack secret file: %w", err)
		}
		if err := applyOpenStackSecretMap(&cfg, sec); err != nil {
			return OpenStackConfig{}, err
		}
	}

	pwFile := firstNonEmpty(ov.OpenStackPasswordFile, getenv("SEMAR_LAB_OS_PASSWORD_SECRET_FILE"))
	if pwFile != "" {
		sec, err := readSecretFile(pwFile)
		if err != nil {
			return OpenStackConfig{}, fmt.Errorf("openstack password secret file: %w", err)
		}
		if err := applyOpenStackPasswordMap(&cfg, sec); err != nil {
			return OpenStackConfig{}, err
		}
	}

	// Environment variables fill any auth mode not already populated from files.
	if id, sec := getenv("SEMAR_LAB_OS_APP_CRED_ID"), getenv("SEMAR_LAB_OS_APP_CRED_SECRET"); id != "" || sec != "" {
		if cfg.AppCred == nil {
			cfg.AppCred = &OpenStackAppCred{}
		}
		if id != "" {
			cfg.AppCred.ID = id
		}
		if sec != "" {
			cfg.AppCred.Secret = sec
		}
	}
	if u, p := getenv("SEMAR_LAB_OS_USERNAME"), getenv("SEMAR_LAB_OS_PASSWORD"); u != "" || p != "" ||
		getenv("SEMAR_LAB_OS_PROJECT_ID") != "" || getenv("SEMAR_LAB_OS_PROJECT_NAME") != "" {
		if cfg.Password == nil {
			cfg.Password = &OpenStackPasswordAuth{}
		}
		if u != "" {
			cfg.Password.Username = u
		}
		if p != "" {
			cfg.Password.Password = p
		}
		if v := getenv("SEMAR_LAB_OS_USER_DOMAIN"); v != "" {
			cfg.Password.UserDomainName = v
		}
		if v := getenv("SEMAR_LAB_OS_PROJECT_ID"); v != "" {
			cfg.Password.ProjectID = v
		}
		if v := getenv("SEMAR_LAB_OS_PROJECT_NAME"); v != "" {
			cfg.Password.ProjectName = v
		}
		if v := getenv("SEMAR_LAB_OS_PROJECT_DOMAIN"); v != "" {
			cfg.Password.ProjectDomainName = v
		}
	}

	if raw := strings.TrimSpace(getenv("SEMAR_LAB_OS_ALL_PROJECTS")); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return OpenStackConfig{}, fmt.Errorf("invalid SEMAR_LAB_OS_ALL_PROJECTS value (want true or false)")
		}
		cfg.AllProjects = v
	}
	if raw := strings.TrimSpace(ov.OpenStackAllProjects); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return OpenStackConfig{}, fmt.Errorf("invalid --os-all-projects value (want true or false)")
		}
		cfg.AllProjects = v
	}
	return cfg, nil
}

func applyOpenStackSecretMap(cfg *OpenStackConfig, sec map[string]string) error {
	if raw, ok := sec[openstack.SecretAllProjects]; ok && strings.TrimSpace(raw) != "" {
		v, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("openstack secret %s must be true or false", openstack.SecretAllProjects)
		}
		cfg.AllProjects = v
	}
	hasApp := sec[openstack.SecretAppCredID] != "" || sec[openstack.SecretAppCredSecret] != ""
	hasPw := sec[openstack.SecretUsername] != "" || sec[openstack.SecretPassword] != ""
	if hasApp && hasPw {
		return errors.New("openstack secret file must not mix application_credential and password fields")
	}
	if hasApp {
		cfg.AppCred = &OpenStackAppCred{
			ID:     sec[openstack.SecretAppCredID],
			Secret: sec[openstack.SecretAppCredSecret],
		}
	}
	if hasPw {
		if err := applyOpenStackPasswordMap(cfg, sec); err != nil {
			return err
		}
	}
	return nil
}

func applyOpenStackPasswordMap(cfg *OpenStackConfig, sec map[string]string) error {
	if sec[openstack.SecretAppCredID] != "" || sec[openstack.SecretAppCredSecret] != "" {
		return errors.New("openstack password secret file must not contain application_credential fields")
	}
	if raw, ok := sec[openstack.SecretAllProjects]; ok && strings.TrimSpace(raw) != "" {
		v, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return fmt.Errorf("openstack password secret %s must be true or false", openstack.SecretAllProjects)
		}
		cfg.AllProjects = v
	}
	cfg.Password = &OpenStackPasswordAuth{
		Username:          sec[openstack.SecretUsername],
		Password:          sec[openstack.SecretPassword],
		UserDomainName:    sec[openstack.SecretUserDomain],
		ProjectID:         sec[openstack.SecretProjectID],
		ProjectName:       sec[openstack.SecretProjectName],
		ProjectDomainName: sec[openstack.SecretProjectDomain],
	}
	return nil
}

func loadProxmoxConfig(getenv func(string) string, ov Overrides) (ProxmoxConfig, error) {
	cfg := ProxmoxConfig{
		TLSFingerprint: strings.TrimSpace(getenv("SEMAR_LAB_PVE_TLS_FINGERPRINT")),
	}
	if raw := strings.TrimSpace(getenv("SEMAR_LAB_PVE_ENDPOINTS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			clean, err := validateHTTPURL(part)
			if err != nil {
				return ProxmoxConfig{}, fmt.Errorf("proxmox endpoint: %w", err)
			}
			cfg.Endpoints = append(cfg.Endpoints, clean)
		}
	}
	secretFile := firstNonEmpty(ov.ProxmoxSecretFile, getenv("SEMAR_LAB_PVE_SECRET_FILE"))
	if secretFile != "" {
		sec, err := readSecretFile(secretFile)
		if err != nil {
			return ProxmoxConfig{}, fmt.Errorf("proxmox secret file: %w", err)
		}
		cfg.TokenID = sec[proxmox.SecretTokenID]
		cfg.TokenSecret = sec[proxmox.SecretTokenSecret]
	}
	if v := strings.TrimSpace(getenv("SEMAR_LAB_PVE_TOKEN_ID")); v != "" {
		cfg.TokenID = v
	}
	if v := strings.TrimSpace(getenv("SEMAR_LAB_PVE_TOKEN_SECRET")); v != "" {
		cfg.TokenSecret = v
	}
	return cfg, nil
}

func readSecretFile(path string) (map[string]string, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(path))
	f, err := os.Open(cleanPath) //nolint:gosec // G304: user-supplied credential file path is intentional
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxSecretFileSize+1))
	if err != nil {
		return nil, err
	}
	defer clear(data)
	if len(data) > maxSecretFileSize {
		return nil, fmt.Errorf("secret file exceeds %d bytes", maxSecretFileSize)
	}
	var out map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, errors.New("secret file must be a JSON object of string key/value pairs")
	}
	if out == nil {
		return nil, errors.New("secret file JSON object is empty")
	}
	return out, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
