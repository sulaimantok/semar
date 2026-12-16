package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeIdP struct {
	mu           sync.Mutex
	server       *httptest.Server
	issuer       string
	rsaKey       *rsa.PrivateKey
	ecKey        *ecdsa.PrivateKey
	activeKid    string
	activeAlg    string
	jwksKeys     []map[string]any
	authMethods  []string
	lastForm     url.Values
	lastBasicU   string
	lastBasicP   string
	jwksHits     atomic.Int32
	discHits     atomic.Int32
	nextToken    string
	redirectJWKS string
	oversizeJWKS bool
}

func newFakeIdP(t *testing.T, tlsServer bool) *fakeIdP {
	t.Helper()
	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{
		rsaKey:    rsaPriv,
		ecKey:     ecPriv,
		activeKid: "rsa-1",
		activeAlg: "RS256",
	}
	idp.resetDefaultJWKS()

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		idp.discHits.Add(1)
		idp.mu.Lock()
		iss := idp.issuer
		methods := idp.authMethods
		idp.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                iss,
			"authorization_endpoint":                iss + "/authorize",
			"token_endpoint":                        iss + "/token",
			"jwks_uri":                              iss + "/jwks",
			"token_endpoint_auth_methods_supported": methods,
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		idp.jwksHits.Add(1)
		idp.mu.Lock()
		redir := idp.redirectJWKS
		oversize := idp.oversizeJWKS
		keys := idp.jwksKeys
		idp.mu.Unlock()
		if redir != "" {
			http.Redirect(w, r, redir, http.StatusFound)
			return
		}
		if oversize {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"keys":[]}` + strings.Repeat(" ", maxJWKSBytes+10)))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		u, p, ok := r.BasicAuth()
		idp.mu.Lock()
		idp.lastForm = r.PostForm
		if ok {
			idp.lastBasicU = u
			idp.lastBasicP = p
		} else {
			idp.lastBasicU = ""
			idp.lastBasicP = ""
		}
		tok := idp.nextToken
		idp.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "acc",
			"token_type":   "Bearer",
			"id_token":     tok,
		})
	})

	if tlsServer {
		idp.server = httptest.NewTLSServer(mux)
	} else {
		idp.server = httptest.NewServer(mux)
	}
	t.Cleanup(idp.server.Close)
	idp.issuer = idp.server.URL
	return idp
}

func (f *fakeIdP) resetDefaultJWKS() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jwksKeys = []map[string]any{
		rsaJWKMap("rsa-1", &f.rsaKey.PublicKey),
		ecJWKMap("ec-1", &f.ecKey.PublicKey),
	}
}

func rsaJWKMap(kid string, pub *rsa.PublicKey) map[string]any {
	return map[string]any{
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"kid": kid,
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func ecJWKMap(kid string, pub *ecdsa.PublicKey) map[string]any {
	raw, err := pub.Bytes()
	if err != nil {
		panic(err)
	}
	if len(raw) != 65 || raw[0] != 0x04 {
		panic("unexpected P-256 public key encoding")
	}
	return map[string]any{
		"kty": "EC",
		"use": "sig",
		"alg": "ES256",
		"kid": kid,
		"crv": "P-256",
		"x":   base64.RawURLEncoding.EncodeToString(raw[1:33]),
		"y":   base64.RawURLEncoding.EncodeToString(raw[33:65]),
	}
}

func (f *fakeIdP) signJWT(t *testing.T, alg, kid string, hdrExtra map[string]any, claims map[string]any) string {
	t.Helper()
	hdr := map[string]any{"alg": alg, "typ": "JWT"}
	if kid != "" {
		hdr["kid"] = kid
	}
	for k, v := range hdrExtra {
		hdr[k] = v
	}
	hb, _ := json.Marshal(hdr)
	pb, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	sum := sha256.Sum256([]byte(input))

	var sig []byte
	switch alg {
	case "RS256":
		var err error
		sig, err = rsa.SignPKCS1v15(rand.Reader, f.rsaKey, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatal(err)
		}
	case "ES256":
		r, s, err := ecdsa.Sign(rand.Reader, f.ecKey, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		sig = make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
	case "HS256":
		mac := hmac.New(sha256.New, []byte("secret"))
		_, _ = mac.Write([]byte(input))
		sig = mac.Sum(nil)
	case "none":
		sig = nil
	default:
		t.Fatalf("unsupported test alg %q", alg)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func newTestProvider(t *testing.T, idp *fakeIdP, nowFn func() time.Time, tweak ...func(*OIDCConfig)) *OIDCProvider {
	t.Helper()
	cfg := OIDCConfig{ //nolint:gosec // G101: test fixture
		IssuerURL:      idp.issuer,
		ClientID:       "semar-client",
		ClientSecret:   "super-secret+value",
		RedirectURL:    "https://semar.example.com/api/v1/auth/oidc/callback",
		DisplayName:    "Corp SSO",
		Scopes:         []string{"profile", "email"},
		GroupsClaim:    "groups",
		AdminGroups:    []string{"semar-admins"},
		OperatorGroups: []string{"semar-ops"},
		ViewerGroups:   []string{"semar-viewers"},
		HTTPClient:     idp.server.Client(),
		Now:            nowFn,
	}
	for _, fn := range tweak {
		fn(&cfg)
	}
	p, err := NewOIDCProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOIDCFullFlowRS256AndES256(t *testing.T) {
	idp := newFakeIdP(t, true)
	fixedNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	p := newTestProvider(t, idp, func() time.Time { return fixedNow })

	ctx := context.Background()
	authURL, tx, err := p.StartAuth(ctx, "/compute")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != "semar-client" ||
		q.Get("code_challenge_method") != "S256" || q.Get("state") != tx.State || q.Get("nonce") != tx.Nonce {
		t.Fatalf("unexpected authorize query: %v", q)
	}
	if !slices.Contains(strings.Fields(q.Get("scope")), "openid") {
		t.Fatalf("openid scope not enforced: %q", q.Get("scope"))
	}
	sum := sha256.Sum256([]byte(tx.CodeVerifier))
	wantChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if q.Get("code_challenge") != wantChallenge || len(tx.CodeVerifier) != 43 {
		t.Fatalf("PKCE mismatch: verifier len=%d challenge=%q want=%q", len(tx.CodeVerifier), q.Get("code_challenge"), wantChallenge)
	}

	for _, tc := range []struct {
		alg string
		kid string
	}{
		{"RS256", "rsa-1"},
		{"ES256", "ec-1"},
	} {
		t.Run(tc.alg, func(t *testing.T) {
			token := idp.signJWT(t, tc.alg, tc.kid, nil, map[string]any{
				"iss":                idp.issuer,
				"sub":                "user-123",
				"aud":                "semar-client",
				"exp":                fixedNow.Add(5 * time.Minute).Unix(),
				"iat":                fixedNow.Unix(),
				"nonce":              tx.Nonce,
				"email":              "alice@example.com",
				"preferred_username": "alice",
				"name":               "Alice",
				"groups":             []string{"semar-ops"},
			})
			idp.mu.Lock()
			idp.nextToken = token
			idp.mu.Unlock()

			tokResp, err := p.ExchangeCode(ctx, "auth-code-1", tx.CodeVerifier)
			if err != nil {
				t.Fatal(err)
			}
			idp.mu.Lock()
			gotBasicU, gotBasicP := idp.lastBasicU, idp.lastBasicP
			gotVerifier := idp.lastForm.Get("code_verifier")
			idp.mu.Unlock()
			if gotBasicU != url.QueryEscape("semar-client") || gotBasicP != url.QueryEscape("super-secret+value") {
				t.Fatalf("unexpected client_secret_basic auth: %q:%q", gotBasicU, gotBasicP)
			}
			if gotVerifier != tx.CodeVerifier {
				t.Fatalf("code_verifier mismatch: %q", gotVerifier)
			}

			claims, err := p.VerifyIDToken(ctx, tokResp.IDToken, tx.Nonce)
			if err != nil {
				t.Fatal(err)
			}
			if claims.Subject != "user-123" || claims.Email != "alice@example.com" || claims.PreferredUsername != "alice" {
				t.Fatalf("unexpected claims: %+v", claims)
			}
			if roles := p.MapRoles(claims.Groups); !slices.Equal(roles, []Role{RoleOperator}) {
				t.Fatalf("roles = %v, want [operator]", roles)
			}
		})
	}
}

func TestOIDCClientSecretPostFallback(t *testing.T) {
	idp := newFakeIdP(t, true)
	idp.mu.Lock()
	idp.authMethods = []string{"client_secret_post"}
	idp.nextToken = "dummy.jwt.tok"
	idp.mu.Unlock()

	p := newTestProvider(t, idp, time.Now)
	if _, err := p.ExchangeCode(context.Background(), "code-1", "verifier-1"); err != nil {
		t.Fatal(err)
	}
	idp.mu.Lock()
	defer idp.mu.Unlock()
	if idp.lastBasicU != "" || idp.lastForm.Get("client_id") != "semar-client" || idp.lastForm.Get("client_secret") != "super-secret+value" {
		t.Fatalf("expected client_secret_post form auth, got basic=%q form=%v", idp.lastBasicU, idp.lastForm)
	}
}

func TestOIDCJWKSRotationRateLimitAndConcurrency(t *testing.T) {
	idp := newFakeIdP(t, false)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	getNow := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		nowMu.Lock()
		now = now.Add(d)
		nowMu.Unlock()
	}

	p := newTestProvider(t, idp, getNow, func(c *OIDCConfig) {
		c.JWKSMinRefresh = 30 * time.Second
	})

	ctx := context.Background()
	claims := map[string]any{
		"iss": idp.issuer, "sub": "u1", "aud": "semar-client",
		"exp": now.Add(5 * time.Minute).Unix(), "iat": now.Unix(), "nonce": "n1",
	}
	tok1 := idp.signJWT(t, "RS256", "rsa-1", nil, claims)
	if _, err := p.VerifyIDToken(ctx, tok1, "n1"); err != nil {
		t.Fatal(err)
	}
	if hits := idp.jwksHits.Load(); hits != 1 {
		t.Fatalf("initial jwks hits = %d, want 1", hits)
	}

	// Unknown kid inside minRefresh window must be rate-limited (no JWKS fetch).
	tokMissing := idp.signJWT(t, "RS256", "unknown-1", nil, claims)
	if _, err := p.VerifyIDToken(ctx, tokMissing, "n1"); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("expected ErrUnknownKeyID, got %v", err)
	}
	if hits := idp.jwksHits.Load(); hits != 1 {
		t.Fatalf("rate-limited probe fetched JWKS (%d hits)", hits)
	}

	// Advance past minRefresh and rotate key to rsa-2.
	advance(31 * time.Second)
	newKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp.mu.Lock()
	idp.rsaKey = newKey
	idp.jwksKeys = []map[string]any{rsaJWKMap("rsa-2", &newKey.PublicKey)}
	idp.mu.Unlock()

	claims["exp"] = getNow().Add(5 * time.Minute).Unix()
	tok2 := idp.signJWT(t, "RS256", "rsa-2", nil, claims)

	// Concurrent verification of rotated key triggers only one JWKS refresh.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := p.VerifyIDToken(ctx, tok2, "n1"); err != nil {
				t.Errorf("concurrent VerifyIDToken: %v", err)
			}
		}()
	}
	wg.Wait()
	if hits := idp.jwksHits.Load(); hits != 2 {
		t.Fatalf("rotated key jwks hits = %d, want 2", hits)
	}

	// Subsequent unknown-kid probes are rate-limited again.
	for range 5 {
		if _, err := p.VerifyIDToken(ctx, tokMissing, "n1"); err == nil {
			t.Fatal("expected error for unknown kid")
		}
	}
	if hits := idp.jwksHits.Load(); hits != 2 {
		t.Fatalf("unknown kid probes triggered extra fetches (%d)", hits)
	}
}

func TestOIDCIDTokenRejections(t *testing.T) {
	idp := newFakeIdP(t, false)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	p := newTestProvider(t, idp, func() time.Time { return now })
	ctx := context.Background()

	baseClaims := func() map[string]any {
		return map[string]any{
			"iss":   idp.issuer,
			"sub":   "user-1",
			"aud":   "semar-client",
			"exp":   now.Add(5 * time.Minute).Unix(),
			"iat":   now.Unix(),
			"nonce": "nonce-1",
		}
	}

	// Within 60s clock skew: accepted.
	withinSkew := baseClaims()
	withinSkew["exp"] = now.Add(-60 * time.Second).Unix()
	if _, err := p.VerifyIDToken(ctx, idp.signJWT(t, "RS256", "rsa-1", nil, withinSkew), "nonce-1"); err != nil {
		t.Fatalf("token at exact 60s skew boundary should pass: %v", err)
	}

	// Multi-aud with matching azp: accepted.
	multiAudOK := baseClaims()
	multiAudOK["aud"] = []string{"semar-client", "other"}
	multiAudOK["azp"] = "semar-client"
	if _, err := p.VerifyIDToken(ctx, idp.signJWT(t, "RS256", "rsa-1", nil, multiAudOK), "nonce-1"); err != nil {
		t.Fatalf("multi-aud with valid azp should pass: %v", err)
	}

	cases := []struct {
		name  string
		token string
	}{
		{"alg=none", idp.signJWT(t, "none", "rsa-1", nil, baseClaims())},
		{"alg=HS256", idp.signJWT(t, "HS256", "rsa-1", nil, baseClaims())},
		{"alg/key mismatch", idp.signJWT(t, "ES256", "rsa-1", nil, baseClaims())},
		{"crit header", idp.signJWT(t, "RS256", "rsa-1", map[string]any{"crit": []string{"exp"}}, baseClaims())},
		{"tampered sig", func() string {
			tok := idp.signJWT(t, "RS256", "rsa-1", nil, baseClaims())
			return tok[:len(tok)-2] + "AA"
		}()},
		{"wrong iss", func() string {
			c := baseClaims()
			c["iss"] = "https://evil.example"
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"wrong aud", func() string {
			c := baseClaims()
			c["aud"] = "other-client"
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"multi-aud missing azp", func() string {
			c := baseClaims()
			c["aud"] = []string{"semar-client", "other"}
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"multi-aud wrong azp", func() string {
			c := baseClaims()
			c["aud"] = []string{"semar-client", "other"}
			c["azp"] = "other"
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"expired beyond skew", func() string {
			c := baseClaims()
			c["exp"] = now.Add(-61 * time.Second).Unix()
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"nbf in future", func() string {
			c := baseClaims()
			c["nbf"] = now.Add(61 * time.Second).Unix()
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"missing iat", func() string {
			c := baseClaims()
			delete(c, "iat")
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"iat in future", func() string {
			c := baseClaims()
			c["iat"] = now.Add(61 * time.Second).Unix()
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"missing nonce", func() string {
			c := baseClaims()
			delete(c, "nonce")
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"wrong nonce", func() string {
			c := baseClaims()
			c["nonce"] = "wrong"
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
		{"empty sub", func() string {
			c := baseClaims()
			c["sub"] = ""
			return idp.signJWT(t, "RS256", "rsa-1", nil, c)
		}()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := p.VerifyIDToken(ctx, tc.token, "nonce-1"); err == nil {
				t.Fatalf("%s: expected error, got nil", tc.name)
			}
		})
	}
}

func TestOIDCJWKSRejectsWeakRSAAndInvalidECPoint(t *testing.T) {
	idp := newFakeIdP(t, false)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()

	// Weak 1024-bit RSA key must be skipped/rejected fail-closed.
	weakRSA, err := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // G403: intentionally weak key to test <2048-bit rejection
	if err != nil {
		t.Fatal(err)
	}
	idp.mu.Lock()
	idp.jwksKeys = []map[string]any{rsaJWKMap("weak", &weakRSA.PublicKey)}
	idp.mu.Unlock()
	p := newTestProvider(t, idp, func() time.Time { return now })
	if _, err := p.jwks.Key(ctx, idp.issuer+"/jwks", "weak"); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("expected ErrUnknownKeyID for <2048-bit RSA key, got %v", err)
	}

	// Off-curve P-256 point must be skipped/rejected fail-closed.
	x := make([]byte, 32)
	y := make([]byte, 32)
	x[31] = 1
	y[31] = 2
	badECJWK := map[string]any{
		"kty": "EC", "use": "sig", "alg": "ES256", "kid": "bad-ec", "crv": "P-256",
		"x": base64.RawURLEncoding.EncodeToString(x),
		"y": base64.RawURLEncoding.EncodeToString(y),
	}
	idp.mu.Lock()
	idp.jwksKeys = []map[string]any{badECJWK}
	idp.mu.Unlock()
	p2 := newTestProvider(t, idp, func() time.Time { return now })
	if _, err := p2.jwks.Key(ctx, idp.issuer+"/jwks", "bad-ec"); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("expected ErrUnknownKeyID for off-curve EC point, got %v", err)
	}

	// Mixed JWKS: invalid/weak entries are skipped without breaking valid keys,
	// while tokens referencing skipped kids fail closed with ErrUnknownKeyID.
	idp.mu.Lock()
	idp.jwksKeys = []map[string]any{
		rsaJWKMap("weak", &weakRSA.PublicKey),
		badECJWK,
		rsaJWKMap("rsa-1", &idp.rsaKey.PublicKey),
		ecJWKMap("ec-1", &idp.ecKey.PublicKey),
	}
	idp.mu.Unlock()
	pMixed := newTestProvider(t, idp, func() time.Time { return now })
	mixedClaims := map[string]any{
		"iss": idp.issuer, "sub": "u1", "aud": "semar-client",
		"exp": now.Add(time.Minute).Unix(), "iat": now.Unix(), "nonce": "n1",
	}
	if _, err := pMixed.VerifyIDToken(ctx, idp.signJWT(t, "RS256", "rsa-1", nil, mixedClaims), "n1"); err != nil {
		t.Fatalf("valid RS256 key in mixed JWKS failed: %v", err)
	}
	if _, err := pMixed.VerifyIDToken(ctx, idp.signJWT(t, "ES256", "ec-1", nil, mixedClaims), "n1"); err != nil {
		t.Fatalf("valid ES256 key in mixed JWKS failed: %v", err)
	}
	if _, err := pMixed.VerifyIDToken(ctx, idp.signJWT(t, "RS256", "weak", nil, mixedClaims), "n1"); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("skipped weak RSA kid should fail with ErrUnknownKeyID, got %v", err)
	}
	if _, err := pMixed.VerifyIDToken(ctx, idp.signJWT(t, "ES256", "bad-ec", nil, mixedClaims), "n1"); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("skipped bad EC kid should fail with ErrUnknownKeyID, got %v", err)
	}

	// Single keyless JWK works only when JWT header also omits kid.
	idp.mu.Lock()
	idp.jwksKeys = []map[string]any{{
		"kty": "RSA", "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(idp.rsaKey.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(idp.rsaKey.E)).Bytes()),
	}}
	idp.mu.Unlock()
	p3 := newTestProvider(t, idp, func() time.Time { return now })
	tokNoKid := idp.signJWT(t, "RS256", "", nil, map[string]any{
		"iss": idp.issuer, "sub": "u1", "aud": "semar-client",
		"exp": now.Add(time.Minute).Unix(), "iat": now.Unix(), "nonce": "n1",
	})
	if _, err := p3.VerifyIDToken(ctx, tokNoKid, "n1"); err != nil {
		t.Fatalf("single keyless JWK with kidless JWT failed: %v", err)
	}
	tokWithKid := idp.signJWT(t, "RS256", "k1", nil, map[string]any{
		"iss": idp.issuer, "sub": "u1", "aud": "semar-client",
		"exp": now.Add(time.Minute).Unix(), "iat": now.Unix(), "nonce": "n1",
	})
	if _, err := p3.VerifyIDToken(ctx, tokWithKid, "n1"); err == nil {
		t.Fatal("keyless JWK must not satisfy JWT with kid")
	}
}

func TestValidateOIDCURLAndSSRFGuards(t *testing.T) {
	for _, good := range []string{
		"https://idp.example.com/realms/semar",
		"http://localhost:8080/realms/semar",
		"http://LOCALHOST:8080/realms/semar",
		"http://127.0.0.1:8080/callback",
		"http://[::1]:8080/callback",
	} {
		if _, err := ValidateOIDCURL(good); err != nil {
			t.Errorf("ValidateOIDCURL(%q) failed: %v", good, err)
		}
	}
	for _, bad := range []string{
		"",
		"http://idp.example.com/realms/semar",
		"http://10.0.0.1:8080/realms/semar",
		"https://user:pass@idp.example.com", //nolint:gosec // G101: test fixture
		"https://idp.example.com/auth#frag",
		"https://idp.example.com/auth#",
		"ftp://idp.example.com/auth",
		"https://",
	} {
		if _, err := ValidateOIDCURL(bad); err == nil {
			t.Errorf("ValidateOIDCURL(%q) succeeded, want error", bad)
		}
	}

	// Cross-host GET redirect refused.
	idp := newFakeIdP(t, false)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"keys":[]}`))
	}))
	defer other.Close()

	idp.mu.Lock()
	idp.redirectJWKS = other.URL
	idp.mu.Unlock()
	p := newTestProvider(t, idp, time.Now)
	if _, err := p.jwks.Key(context.Background(), idp.issuer+"/jwks", "rsa-1"); err == nil {
		t.Fatal("expected cross-host redirect to be refused")
	}

	// Oversized JWKS body refused.
	idp.mu.Lock()
	idp.redirectJWKS = ""
	idp.oversizeJWKS = true
	idp.mu.Unlock()
	if _, err := p.jwks.Key(context.Background(), idp.issuer+"/jwks", "rsa-1"); err == nil {
		t.Fatal("expected oversized JWKS body to be refused")
	}

	// Redirect https -> http downgrade refused by CheckRedirect.
	pTLS := newTestProvider(t, newFakeIdP(t, true), time.Now)
	prevReq, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://localhost:8443/jwks", nil)
	nextReq, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://localhost:8443/jwks", nil)
	if err := pTLS.getClient.CheckRedirect(nextReq, []*http.Request{prevReq}); err == nil {
		t.Fatal("expected https->http redirect downgrade to be refused")
	}

	// POST token endpoint redirect refused.
	redirTokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			u := "http://" + r.Host
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 u,
				"authorization_endpoint": u + "/auth",
				"token_endpoint":         u + "/token",
				"jwks_uri":               u + "/jwks",
			})
		case "/token":
			http.Redirect(w, r, "/token2", http.StatusFound)
		default:
			_, _ = w.Write([]byte(`{"id_token":"should-not-follow"}`))
		}
	}))
	defer redirTokenSrv.Close()
	pRedir, err := NewOIDCProvider(OIDCConfig{ //nolint:gosec // G101: test fixture
		IssuerURL:    redirTokenSrv.URL,
		ClientID:     "c",
		ClientSecret: "s",
		RedirectURL:  "https://semar.example.com/cb",
		HTTPClient:   redirTokenSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pRedir.ExchangeCode(context.Background(), "code", "verifier"); err == nil {
		t.Fatal("expected token endpoint redirect to be refused")
	}
}

func TestOIDCNestedGroupsAndFailClosedRoleMapping(t *testing.T) {
	idp := newFakeIdP(t, false)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	p := newTestProvider(t, idp, func() time.Time { return now }, func(c *OIDCConfig) {
		c.GroupsClaim = "realm_access.roles"
	})

	tok := idp.signJWT(t, "RS256", "rsa-1", nil, map[string]any{
		"iss": idp.issuer, "sub": "u1", "aud": "semar-client",
		"exp": now.Add(5 * time.Minute).Unix(), "iat": now.Unix(), "nonce": "n1",
		"realm_access": map[string]any{
			"roles": []string{"semar-viewers", "semar-admins", "unmapped"},
		},
	})
	claims, err := p.VerifyIDToken(context.Background(), tok, "n1")
	if err != nil {
		t.Fatal(err)
	}
	roles := p.MapRoles(claims.Groups)
	if !slices.Equal(roles, []Role{RoleAdmin, RoleViewer}) {
		t.Fatalf("roles = %v, want [admin viewer]", roles)
	}
	if empty := p.MapRoles([]string{"unknown-group"}); len(empty) != 0 {
		t.Fatalf("unmapped groups returned roles %v, want empty", empty)
	}
	if empty := p.MapRoles(nil); len(empty) != 0 {
		t.Fatalf("nil groups returned roles %v, want empty", empty)
	}
}
