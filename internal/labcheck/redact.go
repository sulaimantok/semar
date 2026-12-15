package labcheck

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

const redactedMask = "[REDACTED]"

var (
	pveAuthHeaderPattern = regexp.MustCompile(`PVEAPIToken=[^\s"']+`)
	xAuthHeaderPattern   = regexp.MustCompile(`(?i)(X-(?:Auth|Subject)-Token:\s*)([^\s"']+)`)
)

// Redactor scrubs credential values and token patterns from diagnostic text.
type Redactor struct {
	replacer *strings.Replacer
}

// NewRedactor builds a Redactor from the sensitive fields present in cfg.
func NewRedactor(cfg Config) *Redactor {
	seen := map[string]struct{}{}
	add := func(s string) {
		if len(s) < 3 {
			return
		}
		seen[s] = struct{}{}
	}
	if cfg.OpenStack.AppCred != nil {
		add(cfg.OpenStack.AppCred.ID)
		add(cfg.OpenStack.AppCred.Secret)
	}
	if cfg.OpenStack.Password != nil {
		add(cfg.OpenStack.Password.Password)
	}
	add(cfg.Proxmox.TokenID)
	add(cfg.Proxmox.TokenSecret)

	// Scrub the secret segment of a Proxmox token ID independently in case it
	// appears without the user@realm! prefix.
	if _, tokenName, ok := strings.Cut(cfg.Proxmox.TokenID, "!"); ok && len(tokenName) >= 3 {
		add(tokenName)
	}

	secrets := make([]string, 0, len(seen))
	for s := range seen {
		secrets = append(secrets, s)
	}
	sort.Slice(secrets, func(i, j int) bool {
		if len(secrets[i]) != len(secrets[j]) {
			return len(secrets[i]) > len(secrets[j])
		}
		return secrets[i] < secrets[j]
	})

	pairs := make([]string, 0, len(secrets)*2)
	for _, s := range secrets {
		pairs = append(pairs, s, redactedMask)
	}
	return &Redactor{replacer: strings.NewReplacer(pairs...)}
}

// Scrub removes known secrets and token header patterns from s.
func (r *Redactor) Scrub(s string) string {
	if s == "" {
		return ""
	}
	out := pveAuthHeaderPattern.ReplaceAllString(s, "PVEAPIToken="+redactedMask)
	out = xAuthHeaderPattern.ReplaceAllString(out, "${1}"+redactedMask)
	if r != nil && r.replacer != nil {
		out = r.replacer.Replace(out)
	}
	return out
}

// validateHTTPURL ensures raw is an http or https URL without embedded userinfo.
func validateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errInvalidURL
	}
	if u.User != nil {
		return "", errURLHasCredentials
	}
	return strings.TrimRight(trimmed, "/"), nil
}
