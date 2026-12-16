package auth

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// OIDCTxCookie holds the sealed OIDC authorization transaction state.
	OIDCTxCookie = "semar_oidc_tx"

	defaultClockSkew    = 60 * time.Second
	maxClockSkew        = 60 * time.Second
	defaultDiscoveryTTL = time.Hour
	defaultHTTPTimeout  = 10 * time.Second
	maxDiscoveryBytes   = 1 << 20   // 1 MiB
	maxTokenRespBytes   = 256 << 10 // 256 KiB
	maxIDTokenBytes     = 64 << 10  // 64 KiB
	maxSubjectLen       = 255
	maxRedirects        = 3
)

// OIDCConfig configures the opt-in OIDC confidential client.
type OIDCConfig struct {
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
	ClockSkew      time.Duration
	DiscoveryTTL   time.Duration
	JWKSTTL        time.Duration
	JWKSMinRefresh time.Duration
	HTTPClient     *http.Client
	Now            func() time.Time
}

// OIDCDiscovery holds the validated subset of OpenID Provider metadata.
type OIDCDiscovery struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	JWKSURI                           string   `json:"jwks_uri"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
}

// OIDCTokenResponse holds the ID token returned by the token endpoint.
type OIDCTokenResponse struct {
	IDToken string `json:"id_token"`
}

// OIDCAuthTx carries the per-login state sealed into OIDCTxCookie.
type OIDCAuthTx struct {
	State        string `json:"state"`
	Nonce        string `json:"nonce"`
	CodeVerifier string `json:"code_verifier"`
	Next         string `json:"next"`
	ExpiresAt    int64  `json:"exp"`
}

// IDTokenClaims contains validated OIDC identity claims.
type IDTokenClaims struct {
	Issuer            string
	Subject           string
	Email             string
	PreferredUsername string
	Name              string
	Groups            []string
}

// OIDCProvider performs lazy discovery, PKCE authorization URL generation,
// code exchange, ID-token signature/claim verification, and role mapping.
type OIDCProvider struct {
	cfg        OIDCConfig
	issuerURL  *url.URL
	getClient  *http.Client
	postClient *http.Client
	jwks       *JWKSCache
	now        func() time.Time

	discFetchMu   sync.Mutex
	discMu        sync.Mutex
	disc          OIDCDiscovery
	discFetchedAt time.Time
}

// ValidateOIDCURL validates that raw is an https URL (or http only for loopback
// addresses), with a host and without userinfo, fragments, or control chars.
func ValidateOIDCURL(raw string) (*url.URL, error) {
	if raw == "" || strings.TrimSpace(raw) != raw {
		return nil, errors.New("oidc: URL must not be empty or have surrounding whitespace")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return nil, errors.New("oidc: URL contains control characters")
		}
	}
	if strings.Contains(raw, "#") {
		return nil, errors.New("oidc: URL must not contain a fragment")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("oidc: invalid URL: %w", err)
	}
	if u.User != nil {
		return nil, errors.New("oidc: URL must not contain userinfo")
	}
	if u.Host == "" || u.Hostname() == "" {
		return nil, errors.New("oidc: URL host is required")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return nil, errors.New("oidc: http:// is only allowed for loopback hosts")
		}
	default:
		return nil, fmt.Errorf("oidc: unsupported URL scheme %q", u.Scheme)
	}
	return u, nil
}

func validateBaseOIDCURL(raw string) (*url.URL, error) {
	if strings.Contains(raw, "?") {
		return nil, errors.New("oidc: URL must not contain a query string")
	}
	u, err := ValidateOIDCURL(raw)
	if err != nil {
		return nil, err
	}
	if u.RawQuery != "" {
		return nil, errors.New("oidc: URL must not contain a query string")
	}
	return u, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

// NewOIDCProvider validates cfg and returns an OIDCProvider ready for lazy
// discovery and token verification.
func NewOIDCProvider(cfg OIDCConfig) (*OIDCProvider, error) {
	issuerU, err := validateBaseOIDCURL(cfg.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("issuer URL: %w", err)
	}
	if _, err := validateBaseOIDCURL(cfg.RedirectURL); err != nil {
		return nil, fmt.Errorf("redirect URL: %w", err)
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("oidc: client ID is required")
	}
	if cfg.ClientSecret == "" {
		return nil, errors.New("oidc: client secret is required")
	}
	if cfg.DisplayName == "" {
		cfg.DisplayName = "SSO"
	}
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = "groups"
	}
	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{"openid", "profile", "email"}
	} else {
		cfg.Scopes = ensureOpenIDScope(cfg.Scopes)
	}
	if cfg.ClockSkew < 0 {
		return nil, errors.New("oidc: clock skew must not be negative")
	}
	if cfg.ClockSkew == 0 {
		cfg.ClockSkew = defaultClockSkew
	}
	if cfg.ClockSkew > maxClockSkew {
		cfg.ClockSkew = maxClockSkew
	}
	if cfg.DiscoveryTTL <= 0 {
		cfg.DiscoveryTTL = defaultDiscoveryTTL
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	getClient, postClient := buildOIDCHTTPClients(cfg.HTTPClient)
	return &OIDCProvider{
		cfg:        cfg,
		issuerURL:  issuerU,
		getClient:  getClient,
		postClient: postClient,
		jwks:       NewJWKSCache(getClient, cfg.JWKSTTL, cfg.JWKSMinRefresh, now),
		now:        now,
	}, nil
}

func ensureOpenIDScope(in []string) []string {
	out := make([]string, 0, len(in)+1)
	hasOpenID := false
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if s == "openid" {
			hasOpenID = true
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	if !hasOpenID {
		out = append([]string{"openid"}, out...)
	}
	return out
}

func buildOIDCHTTPClients(base *http.Client) (getClient, postClient *http.Client) {
	if base == nil {
		tr := &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			TLSHandshakeTimeout: 5 * time.Second,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		}
		base = &http.Client{
			Timeout:   defaultHTTPTimeout,
			Transport: tr,
		}
	}

	gc := *base
	if gc.Timeout <= 0 {
		gc.Timeout = defaultHTTPTimeout
	}
	origCheck := base.CheckRedirect
	gc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return errors.New("oidc: too many redirects")
		}
		if len(via) > 0 {
			prev := via[len(via)-1].URL
			if !strings.EqualFold(req.URL.Host, prev.Host) {
				return errors.New("oidc: cross-host redirect refused")
			}
			if strings.EqualFold(prev.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
				return errors.New("oidc: https to http redirect downgrade refused")
			}
		}
		if _, err := ValidateOIDCURL(req.URL.String()); err != nil {
			return err
		}
		if origCheck != nil {
			return origCheck(req, via)
		}
		return nil
	}

	pc := *base
	if pc.Timeout <= 0 {
		pc.Timeout = defaultHTTPTimeout
	}
	pc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return errors.New("oidc: token endpoint redirect refused")
	}
	return &gc, &pc
}

// DisplayName returns the UI label configured for this OIDC provider.
func (p *OIDCProvider) DisplayName() string { return p.cfg.DisplayName }

// NewRandomToken returns a 32-byte cryptographically random base64url token.
func NewRandomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NewPKCE returns a random 32-byte base64url code_verifier (43 chars) and its
// S256 code_challenge.
func NewPKCE() (verifier, challenge string, err error) {
	verifier, err = NewRandomToken()
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// StartAuth discovers provider endpoints, generates fresh state/nonce/PKCE
// values, and builds the authorization URL alongside the transaction record.
func (p *OIDCProvider) StartAuth(ctx context.Context, next string) (string, OIDCAuthTx, error) {
	state, err := NewRandomToken()
	if err != nil {
		return "", OIDCAuthTx{}, err
	}
	nonce, err := NewRandomToken()
	if err != nil {
		return "", OIDCAuthTx{}, err
	}
	verifier, challenge, err := NewPKCE()
	if err != nil {
		return "", OIDCAuthTx{}, err
	}
	authURL, err := p.AuthorizeURL(ctx, state, nonce, challenge)
	if err != nil {
		return "", OIDCAuthTx{}, err
	}
	tx := OIDCAuthTx{
		State:        state,
		Nonce:        nonce,
		CodeVerifier: verifier,
		Next:         next,
		ExpiresAt:    p.now().Add(10 * time.Minute).Unix(),
	}
	return authURL, tx, nil
}

// AuthorizeURL builds the OIDC authorization redirect URL using cached
// discovery metadata and the supplied PKCE challenge.
func (p *OIDCProvider) AuthorizeURL(ctx context.Context, state, nonce, codeChallenge string) (string, error) {
	if state == "" || nonce == "" || codeChallenge == "" {
		return "", errors.New("oidc: state, nonce, and code_challenge are required")
	}
	disc, err := p.Discover(ctx)
	if err != nil {
		return "", err
	}
	u, err := ValidateOIDCURL(disc.AuthorizationEndpoint)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.cfg.ClientID)
	q.Set("redirect_uri", p.cfg.RedirectURL)
	q.Set("scope", strings.Join(p.cfg.Scopes, " "))
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", codeChallenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Discover returns cached OIDC provider metadata, fetching it lazily when stale.
func (p *OIDCProvider) Discover(ctx context.Context) (OIDCDiscovery, error) {
	p.discMu.Lock()
	if !p.discFetchedAt.IsZero() && p.now().Sub(p.discFetchedAt) < p.cfg.DiscoveryTTL {
		doc := p.disc
		p.discMu.Unlock()
		return doc, nil
	}
	p.discMu.Unlock()

	p.discFetchMu.Lock()
	defer p.discFetchMu.Unlock()

	p.discMu.Lock()
	if !p.discFetchedAt.IsZero() && p.now().Sub(p.discFetchedAt) < p.cfg.DiscoveryTTL {
		doc := p.disc
		p.discMu.Unlock()
		return doc, nil
	}
	p.discMu.Unlock()

	doc, err := p.fetchDiscovery(ctx)
	if err != nil {
		return OIDCDiscovery{}, err
	}

	p.discMu.Lock()
	p.disc = doc
	p.discFetchedAt = p.now()
	p.discMu.Unlock()
	return doc, nil
}

func (p *OIDCProvider) fetchDiscovery(ctx context.Context) (OIDCDiscovery, error) {
	discURL := strings.TrimRight(p.cfg.IssuerURL, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discURL, nil)
	if err != nil {
		return OIDCDiscovery{}, fmt.Errorf("oidc: build discovery request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := p.getClient.Do(req)
	if err != nil {
		return OIDCDiscovery{}, fmt.Errorf("oidc: discovery request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return OIDCDiscovery{}, fmt.Errorf("oidc: discovery returned HTTP %d", resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxDiscoveryBytes)
	if err != nil {
		return OIDCDiscovery{}, fmt.Errorf("oidc: read discovery: %w", err)
	}
	var doc OIDCDiscovery
	if err := json.Unmarshal(body, &doc); err != nil {
		return OIDCDiscovery{}, fmt.Errorf("oidc: decode discovery: %w", err)
	}
	if doc.Issuer != p.cfg.IssuerURL {
		return OIDCDiscovery{}, fmt.Errorf("oidc: discovery issuer %q does not match configured %q", doc.Issuer, p.cfg.IssuerURL)
	}
	for _, ep := range []struct {
		name string
		raw  string
	}{
		{"authorization_endpoint", doc.AuthorizationEndpoint},
		{"token_endpoint", doc.TokenEndpoint},
		{"jwks_uri", doc.JWKSURI},
	} {
		u, err := ValidateOIDCURL(ep.raw)
		if err != nil {
			return OIDCDiscovery{}, fmt.Errorf("oidc: invalid %s: %w", ep.name, err)
		}
		if strings.EqualFold(p.issuerURL.Scheme, "https") && !strings.EqualFold(u.Scheme, "https") {
			return OIDCDiscovery{}, fmt.Errorf("oidc: %s downgraded scheme from https", ep.name)
		}
	}
	return doc, nil
}

// ExchangeCode exchanges an authorization code and PKCE verifier at the token
// endpoint, using client_secret_basic by default or client_secret_post when
// advertised exclusively by discovery.
func (p *OIDCProvider) ExchangeCode(ctx context.Context, code, codeVerifier string) (OIDCTokenResponse, error) {
	if code == "" || codeVerifier == "" {
		return OIDCTokenResponse{}, errors.New("oidc: authorization code and verifier are required")
	}
	disc, err := p.Discover(ctx)
	if err != nil {
		return OIDCTokenResponse{}, err
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", p.cfg.RedirectURL)
	form.Set("code_verifier", codeVerifier)

	usePostAuth := usesClientSecretPostOnly(disc.TokenEndpointAuthMethodsSupported)
	if usePostAuth {
		form.Set("client_id", p.cfg.ClientID)
		form.Set("client_secret", p.cfg.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, disc.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return OIDCTokenResponse{}, fmt.Errorf("oidc: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if !usePostAuth {
		req.SetBasicAuth(url.QueryEscape(p.cfg.ClientID), url.QueryEscape(p.cfg.ClientSecret))
	}

	resp, err := p.postClient.Do(req)
	if err != nil {
		return OIDCTokenResponse{}, fmt.Errorf("oidc: token exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return OIDCTokenResponse{}, fmt.Errorf("oidc: token endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxTokenRespBytes)
	if err != nil {
		return OIDCTokenResponse{}, fmt.Errorf("oidc: read token response: %w", err)
	}
	var tok OIDCTokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return OIDCTokenResponse{}, fmt.Errorf("oidc: decode token response: %w", err)
	}
	if tok.IDToken == "" {
		return OIDCTokenResponse{}, errors.New("oidc: token response missing id_token")
	}
	return tok, nil
}

func usesClientSecretPostOnly(methods []string) bool {
	if len(methods) == 0 {
		return false
	}
	hasPost := false
	hasBasic := false
	for _, m := range methods {
		switch m {
		case "client_secret_post":
			hasPost = true
		case "client_secret_basic":
			hasBasic = true
		}
	}
	return hasPost && !hasBasic
}

type jwtHeader struct {
	Alg  string          `json:"alg"`
	Kid  string          `json:"kid"`
	Typ  string          `json:"typ"`
	Crit json.RawMessage `json:"crit"`
}

// VerifyIDToken verifies the ID token signature against cached JWKS keys
// before trusting or validating its claims.
func (p *OIDCProvider) VerifyIDToken(ctx context.Context, rawToken, expectedNonce string) (IDTokenClaims, error) {
	if expectedNonce == "" {
		return IDTokenClaims{}, errors.New("oidc: expected nonce is required")
	}
	if len(rawToken) == 0 || len(rawToken) > maxIDTokenBytes {
		return IDTokenClaims{}, errors.New("oidc: id_token empty or exceeds maximum length")
	}
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return IDTokenClaims{}, errors.New("oidc: malformed JWT")
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return IDTokenClaims{}, fmt.Errorf("oidc: decode JWT header: %w", err)
	}
	var hdr jwtHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return IDTokenClaims{}, fmt.Errorf("oidc: parse JWT header: %w", err)
	}
	if crit := bytes.TrimSpace(hdr.Crit); len(crit) > 0 && !bytes.Equal(crit, []byte("null")) {
		return IDTokenClaims{}, errors.New("oidc: unsupported critical header parameter")
	}
	if strings.EqualFold(hdr.Alg, "none") {
		return IDTokenClaims{}, errors.New("oidc: alg=none is forbidden")
	}
	if hdr.Alg != "RS256" && hdr.Alg != "ES256" {
		return IDTokenClaims{}, fmt.Errorf("oidc: unsupported signing algorithm %q", hdr.Alg)
	}

	disc, err := p.Discover(ctx)
	if err != nil {
		return IDTokenClaims{}, err
	}
	jwk, err := p.jwks.Key(ctx, disc.JWKSURI, hdr.Kid)
	if err != nil {
		return IDTokenClaims{}, err
	}
	if jwk.Alg != "" && jwk.Alg != hdr.Alg {
		return IDTokenClaims{}, fmt.Errorf("oidc: JWK alg %q does not match token alg %q", jwk.Alg, hdr.Alg)
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return IDTokenClaims{}, fmt.Errorf("oidc: decode signature: %w", err)
	}
	if err := verifyJWTSignature(hdr.Alg, jwk.Key, parts[0]+"."+parts[1], sigBytes); err != nil {
		return IDTokenClaims{}, err
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return IDTokenClaims{}, fmt.Errorf("oidc: decode claims: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(payloadBytes))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return IDTokenClaims{}, fmt.Errorf("oidc: parse claims: %w", err)
	}
	return p.validateClaims(raw, expectedNonce)
}

func verifyJWTSignature(alg string, key crypto.PublicKey, signingInput string, sig []byte) error {
	sum := sha256.Sum256([]byte(signingInput))
	switch alg {
	case "RS256":
		pub, ok := key.(*rsa.PublicKey)
		if !ok {
			return errors.New("oidc: key type mismatch for RS256")
		}
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
			return fmt.Errorf("oidc: invalid RS256 signature: %w", err)
		}
		return nil
	case "ES256":
		pub, ok := key.(*ecdsa.PublicKey)
		if !ok || pub.Curve != elliptic.P256() {
			return errors.New("oidc: key type mismatch for ES256")
		}
		if len(sig) != 64 {
			return errors.New("oidc: invalid ES256 signature length")
		}
		r := new(big.Int).SetBytes(sig[:32])
		s := new(big.Int).SetBytes(sig[32:])
		if !ecdsa.Verify(pub, sum[:], r, s) {
			return errors.New("oidc: invalid ES256 signature")
		}
		return nil
	default:
		return fmt.Errorf("oidc: unsupported signing algorithm %q", alg)
	}
}

func (p *OIDCProvider) validateClaims(raw map[string]any, expectedNonce string) (IDTokenClaims, error) {
	iss, _ := raw["iss"].(string)
	if iss != p.cfg.IssuerURL {
		return IDTokenClaims{}, fmt.Errorf("oidc: issuer mismatch %q", iss)
	}
	sub, _ := raw["sub"].(string)
	if sub == "" || len(sub) > maxSubjectLen {
		return IDTokenClaims{}, errors.New("oidc: invalid subject claim")
	}

	auds, err := parseAudience(raw["aud"])
	if err != nil {
		return IDTokenClaims{}, err
	}
	if !slices.Contains(auds, p.cfg.ClientID) {
		return IDTokenClaims{}, errors.New("oidc: client_id missing from audience")
	}
	if azpVal, hasAzp := raw["azp"]; hasAzp {
		azp, ok := azpVal.(string)
		if !ok || azp != p.cfg.ClientID {
			return IDTokenClaims{}, errors.New("oidc: azp claim mismatch")
		}
	} else if len(auds) > 1 {
		return IDTokenClaims{}, errors.New("oidc: azp claim required for multi-audience token")
	}

	now := p.now()
	skew := p.cfg.ClockSkew

	exp, ok := parseNumericDate(raw["exp"])
	if !ok {
		return IDTokenClaims{}, errors.New("oidc: missing or invalid exp claim")
	}
	if now.After(exp.Add(skew)) {
		return IDTokenClaims{}, errors.New("oidc: id_token expired")
	}
	if nbfVal, hasNbf := raw["nbf"]; hasNbf {
		nbf, ok := parseNumericDate(nbfVal)
		if !ok {
			return IDTokenClaims{}, errors.New("oidc: invalid nbf claim")
		}
		if now.Add(skew).Before(nbf) {
			return IDTokenClaims{}, errors.New("oidc: id_token not yet valid")
		}
	}
	iat, ok := parseNumericDate(raw["iat"])
	if !ok || iat.Unix() <= 0 {
		return IDTokenClaims{}, errors.New("oidc: missing or invalid iat claim")
	}
	if iat.After(now.Add(skew)) {
		return IDTokenClaims{}, errors.New("oidc: id_token issued in the future")
	}

	nonce, _ := raw["nonce"].(string)
	if nonce == "" || subtle.ConstantTimeCompare([]byte(nonce), []byte(expectedNonce)) != 1 {
		return IDTokenClaims{}, errors.New("oidc: nonce mismatch")
	}

	email, _ := raw["email"].(string)
	preferredUsername, _ := raw["preferred_username"].(string)
	name, _ := raw["name"].(string)
	return IDTokenClaims{
		Issuer:            iss,
		Subject:           sub,
		Email:             email,
		PreferredUsername: preferredUsername,
		Name:              name,
		Groups:            extractGroups(raw, p.cfg.GroupsClaim),
	}, nil
}

func parseAudience(v any) ([]string, error) {
	switch a := v.(type) {
	case string:
		if a == "" {
			return nil, errors.New("oidc: empty aud claim")
		}
		return []string{a}, nil
	case []any:
		if len(a) == 0 {
			return nil, errors.New("oidc: empty aud array")
		}
		out := make([]string, 0, len(a))
		for _, item := range a {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, errors.New("oidc: invalid aud element")
			}
			out = append(out, s)
		}
		return out, nil
	default:
		return nil, errors.New("oidc: missing or invalid aud claim")
	}
}

func parseNumericDate(v any) (time.Time, bool) {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return time.Unix(i, 0).UTC(), true
		}
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return time.Time{}, false
		}
		return time.Unix(int64(f), 0).UTC(), true
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return time.Time{}, false
		}
		return time.Unix(int64(n), 0).UTC(), true
	default:
		return time.Time{}, false
	}
}

func extractGroups(raw map[string]any, claim string) []string {
	if claim == "" {
		claim = "groups"
	}
	val, ok := raw[claim]
	if !ok && strings.Contains(claim, ".") {
		cur := any(raw)
		for _, part := range strings.Split(claim, ".") {
			m, isMap := cur.(map[string]any)
			if !isMap {
				cur = nil
				break
			}
			next, exists := m[part]
			if !exists {
				cur = nil
				break
			}
			cur = next
		}
		val = cur
	}
	switch g := val.(type) {
	case string:
		if g == "" {
			return nil
		}
		return []string{g}
	case []any:
		out := make([]string, 0, len(g))
		for _, item := range g {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// MapRoles maps IdP groups to deterministic SEMAR roles. Zero matching groups
// yields an empty slice (fail-closed; no implicit admin or viewer grant).
func (p *OIDCProvider) MapRoles(groups []string) []Role {
	if len(groups) == 0 {
		return nil
	}
	var roles []Role
	addIfMatched := func(role Role, allowed []string) {
		for _, g := range groups {
			if slices.Contains(allowed, g) {
				if !slices.Contains(roles, role) {
					roles = append(roles, role)
				}
				return
			}
		}
	}
	addIfMatched(RoleAdmin, p.cfg.AdminGroups)
	addIfMatched(RoleOperator, p.cfg.OperatorGroups)
	addIfMatched(RoleViewer, p.cfg.ViewerGroups)
	slices.Sort(roles)
	return roles
}
