package api

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/secret"
	"github.com/sulaimantok/semar/internal/store"
)

type memOIDCStore struct {
	mu         sync.Mutex
	usersByID  map[string]store.User
	usersByUn  map[string]string
	oidcByKey  map[string]string
	bindings   map[string][]auth.RoleBinding
	sessions   map[string]memSession
	audits     []store.AuditEvent
	nextUserNo int
}

type memSession struct {
	userID    string
	expiresAt time.Time
}

func newMemOIDCStore() *memOIDCStore {
	return &memOIDCStore{
		usersByID: make(map[string]store.User),
		usersByUn: make(map[string]string),
		oidcByKey: make(map[string]string),
		bindings:  make(map[string][]auth.RoleBinding),
		sessions:  make(map[string]memSession),
	}
}

func (m *memOIDCStore) UserByUsername(_ context.Context, username string) (store.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.usersByUn[username]
	if !ok {
		return store.User{}, store.ErrNotFound
	}
	return m.usersByID[id], nil
}

func (m *memOIDCStore) CreateSession(_ context.Context, tokenHash []byte, userID string, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[string(tokenHash)] = memSession{userID: userID, expiresAt: expiresAt}
	return nil
}

func (m *memOIDCStore) PrincipalForSession(_ context.Context, tokenHash []byte) (*auth.Principal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[string(tokenHash)]
	if !ok || !s.expiresAt.After(time.Now()) {
		return nil, store.ErrNotFound
	}
	u, ok := m.usersByID[s.userID]
	if !ok || u.Disabled {
		return nil, store.ErrNotFound
	}
	return &auth.Principal{
		UserID:   u.ID,
		Username: u.Username,
		Bindings: slices.Clone(m.bindings[u.ID]),
	}, nil
}

func (m *memOIDCStore) DeleteSession(_ context.Context, tokenHash []byte) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, string(tokenHash))
	return "", nil
}

func (m *memOIDCStore) DeleteExpiredSessions(_ context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	now := time.Now()
	for k, s := range m.sessions {
		if !s.expiresAt.After(now) {
			delete(m.sessions, k)
			n++
		}
	}
	return n, nil
}

func (m *memOIDCStore) UpsertOIDCUser(_ context.Context, identity store.OIDCIdentity, roles []auth.Role) (store.User, error) {
	if len(roles) == 0 {
		return store.User{}, store.ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := identity.Issuer + "\x00" + identity.Subject
	uid, exists := m.oidcByKey[key]
	if !exists {
		m.nextUserNo++
		uid = fmt.Sprintf("00000000-0000-4000-8000-%012d", m.nextUserNo)
		slug := strings.ToLower(identity.PreferredUsername)
		if slug == "" {
			slug = "user"
		}
		uname := fmt.Sprintf("oidc-%s-%08x", slug, m.nextUserNo)
		u := store.User{
			ID:           uid,
			Username:     uname,
			PasswordHash: auth.NoLocalPassword,
			CreatedAt:    time.Now(),
		}
		m.usersByID[uid] = u
		m.usersByUn[uname] = uid
		m.oidcByKey[key] = uid
	}
	u := m.usersByID[uid]
	if u.Disabled {
		return store.User{}, store.ErrUserDisabled
	}
	var updated []auth.RoleBinding
	for _, b := range m.bindings[uid] {
		if !b.Global() {
			updated = append(updated, b)
		}
	}
	for _, r := range roles {
		updated = append(updated, auth.RoleBinding{Role: r})
	}
	m.bindings[uid] = updated
	return u, nil
}

func (m *memOIDCStore) setDisabled(userID string, disabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.usersByID[userID]
	u.Disabled = disabled
	m.usersByID[userID] = u
}

func (m *memOIDCStore) AppendAudit(_ context.Context, e store.AuditEvent) (store.AuditEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audits = append(m.audits, e)
	return e, nil
}

func (m *memOIDCStore) auditCopy() []store.AuditEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.audits)
}

type apiTestIdP struct {
	mu      sync.Mutex
	server  *httptest.Server
	rsaKey  *rsa.PrivateKey
	ecKey   *ecdsa.PrivateKey
	alg     string
	kid     string
	subject string
	groups  []string
	nonces  map[string]string // code -> nonce
	seq     int
}

func newAPITestIdP(t *testing.T) *apiTestIdP {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	idp := &apiTestIdP{
		rsaKey:  rsaKey,
		ecKey:   ecKey,
		alg:     "RS256",
		kid:     "rsa-1",
		subject: "sub-alice",
		groups:  []string{"semar-admins"},
		nonces:  make(map[string]string),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		iss := idp.server.URL
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 iss,
			"authorization_endpoint": iss + "/authorize",
			"token_endpoint":         iss + "/token",
			"jwks_uri":               iss + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		rawEC, err := idp.ecKey.PublicKey.Bytes()
		if err != nil || len(rawEC) != 65 || rawEC[0] != 0x04 {
			http.Error(w, "invalid EC public key", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "rsa-1",
					"n": base64.RawURLEncoding.EncodeToString(idp.rsaKey.N.Bytes()),
					"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(idp.rsaKey.E)).Bytes()),
				},
				{
					"kty": "EC", "use": "sig", "alg": "ES256", "kid": "ec-1", "crv": "P-256",
					"x": base64.RawURLEncoding.EncodeToString(rawEC[1:33]),
					"y": base64.RawURLEncoding.EncodeToString(rawEC[33:65]),
				},
			},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		code := r.PostForm.Get("code")
		idp.mu.Lock()
		nonce := idp.nonces[code]
		alg, kid, sub, groups := idp.alg, idp.kid, idp.subject, slices.Clone(idp.groups)
		idp.mu.Unlock()
		now := time.Now()
		tok := signAPITestJWT(t, alg, kid, idp.rsaKey, idp.ecKey, map[string]any{
			"iss":                idp.server.URL,
			"sub":                sub,
			"aud":                "semar-web",
			"exp":                now.Add(5 * time.Minute).Unix(),
			"iat":                now.Unix(),
			"nonce":              nonce,
			"preferred_username": "alice",
			"email":              "alice@example.com",
			"name":               "Alice Admin",
			"groups":             groups,
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id_token": tok, "token_type": "Bearer"})
	})
	idp.server = httptest.NewServer(mux)
	t.Cleanup(idp.server.Close)
	return idp
}

func (f *apiTestIdP) issueCodeForAuthURL(t *testing.T, authLocation string) (code, state string) {
	t.Helper()
	u, err := url.Parse(authLocation)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	state = q.Get("state")
	nonce := q.Get("nonce")
	f.mu.Lock()
	f.seq++
	code = fmt.Sprintf("code-%d", f.seq)
	f.nonces[code] = nonce
	f.mu.Unlock()
	return code, state
}

func signAPITestJWT(t *testing.T, alg, kid string, rsaKey *rsa.PrivateKey, ecKey *ecdsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	hb, _ := json.Marshal(map[string]any{"alg": alg, "kid": kid, "typ": "JWT"})
	pb, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(pb)
	sum := sha256.Sum256([]byte(input))
	var sig []byte
	switch alg {
	case "RS256":
		var err error
		sig, err = rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, sum[:])
		if err != nil {
			t.Fatal(err)
		}
	case "ES256":
		r, s, err := ecdsa.Sign(rand.Reader, ecKey, sum[:])
		if err != nil {
			t.Fatal(err)
		}
		sig = make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
	default:
		t.Fatalf("unsupported alg %q", alg)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func newTestOIDCAPI(t *testing.T, enabled bool) (http.Handler, *memOIDCStore, *secret.Keyring, *apiTestIdP) {
	t.Helper()
	st := newMemOIDCStore()
	keyring, err := secret.NewKeyring("k1", map[string][]byte{"k1": bytes.Repeat([]byte{9}, 32)})
	if err != nil {
		t.Fatal(err)
	}
	var idp *apiTestIdP
	var prov *auth.OIDCProvider
	if enabled {
		idp = newAPITestIdP(t)
		prov, err = auth.NewOIDCProvider(auth.OIDCConfig{ //nolint:gosec // G101: test fixture
			IssuerURL:      idp.server.URL,
			ClientID:       "semar-web",
			ClientSecret:   "client-secret-test",
			RedirectURL:    "https://semar.example.com/api/v1/auth/oidc/callback",
			DisplayName:    "Corp SSO",
			GroupsClaim:    "groups",
			AdminGroups:    []string{"semar-admins"},
			OperatorGroups: []string{"semar-ops"},
			ViewerGroups:   []string{"semar-viewers"},
			HTTPClient:     idp.server.Client(),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	h := NewHandler(Options{
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth:         st,
		OIDC:         prov,
		OIDCUsers:    st,
		Audit:        st,
		Secrets:      keyring,
		CookieSecure: true,
	})
	return h, st, keyring, idp
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestOIDCDisabledEndpoints(t *testing.T) {
	h, _, _, _ := newTestOIDCAPI(t, false)

	rec := do(t, h, http.MethodGet, "/api/v1/auth/providers", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("providers status = %d, want 200", rec.Code)
	}
	var providers gen.AuthProviders
	if err := json.NewDecoder(rec.Body).Decode(&providers); err != nil {
		t.Fatal(err)
	}
	if !providers.Local || providers.Oidc.Enabled || providers.Oidc.DisplayName != "" {
		t.Fatalf("unexpected providers: %+v", providers)
	}

	for _, path := range []string{"/api/v1/auth/oidc/login", "/api/v1/auth/oidc/callback?code=a&state=b"} {
		rec = do(t, h, http.MethodGet, path, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rec.Code)
		}
		decodeProblem(t, rec)
	}
}

func TestOIDCEndToEndFlowRSAAndECDSA(t *testing.T) {
	h, st, _, idp := newTestOIDCAPI(t, true)

	// Providers endpoint exposes only public display metadata.
	rec := do(t, h, http.MethodGet, "/api/v1/auth/providers", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("providers status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "client-secret") || strings.Contains(body, idp.server.URL) {
		t.Fatalf("providers response leaked internal config: %s", body)
	}
	var providers gen.AuthProviders
	if err := json.Unmarshal([]byte(body), &providers); err != nil {
		t.Fatal(err)
	}
	if !providers.Local || !providers.Oidc.Enabled || providers.Oidc.DisplayName != "Corp SSO" {
		t.Fatalf("providers = %+v", providers)
	}

	for _, tc := range []struct {
		alg string
		kid string
	}{
		{"RS256", "rsa-1"},
		{"ES256", "ec-1"},
	} {
		t.Run(tc.alg, func(t *testing.T) {
			idp.mu.Lock()
			idp.alg = tc.alg
			idp.kid = tc.kid
			idp.mu.Unlock()

			loginRec := do(t, h, http.MethodGet, "/api/v1/auth/oidc/login?next=%2Fcompute", nil)
			if loginRec.Code != http.StatusFound {
				t.Fatalf("login status = %d, want 302", loginRec.Code)
			}
			if loginRec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("missing Cache-Control: no-store")
			}
			txCookie := findCookie(loginRec.Result().Cookies(), auth.OIDCTxCookie)
			if txCookie == nil || !txCookie.HttpOnly || txCookie.SameSite != http.SameSiteLaxMode || !txCookie.Secure || txCookie.Path != "/api/v1/auth/oidc" {
				t.Fatalf("unexpected tx cookie: %+v", txCookie)
			}

			code, state := idp.issueCodeForAuthURL(t, loginRec.Header().Get("Location"))
			cbReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				fmt.Sprintf("/api/v1/auth/oidc/callback?code=%s&state=%s", url.QueryEscape(code), url.QueryEscape(state)), nil)
			cbReq.AddCookie(txCookie)
			cbRec := httptest.NewRecorder()
			h.ServeHTTP(cbRec, cbReq)

			if cbRec.Code != http.StatusFound || cbRec.Header().Get("Location") != "/compute" {
				t.Fatalf("callback status=%d location=%q", cbRec.Code, cbRec.Header().Get("Location"))
			}
			if cbRec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("callback missing Cache-Control: no-store")
			}
			cookies := cbRec.Result().Cookies()
			clearedTx := findCookie(cookies, auth.OIDCTxCookie)
			sessCookie := findCookie(cookies, auth.SessionCookie)
			if clearedTx == nil || clearedTx.MaxAge >= 0 {
				t.Fatalf("tx cookie was not cleared: %+v", clearedTx)
			}
			if sessCookie == nil || !sessCookie.HttpOnly || sessCookie.SameSite != http.SameSiteStrictMode || !sessCookie.Secure || sessCookie.Path != "/" || sessCookie.Value == "" {
				t.Fatalf("unexpected session cookie: %+v", sessCookie)
			}

			// Verify /auth/me works with the issued session cookie.
			meReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/auth/me", nil)
			meReq.AddCookie(sessCookie)
			meRec := httptest.NewRecorder()
			h.ServeHTTP(meRec, meReq)
			if meRec.Code != http.StatusOK {
				t.Fatalf("GET /me status = %d", meRec.Code)
			}
			var me gen.Me
			if err := json.NewDecoder(meRec.Body).Decode(&me); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(me.Username, "oidc-alice-") || len(me.Roles) != 1 || me.Roles[0].Role != gen.Admin {
				t.Fatalf("unexpected me: %+v", me)
			}
		})
	}

	audits := st.auditCopy()
	if len(audits) != 2 || audits[0].Action != "auth.oidc.login" || audits[0].Outcome != store.AuditSuccess {
		t.Fatalf("unexpected audits: %+v", audits)
	}

	// Local password login for OIDC user must return uniform 401.
	u, err := st.UserByUsername(context.Background(), st.usersByID[st.oidcByKey[idp.server.URL+"\x00sub-alice"]].Username)
	if err != nil {
		t.Fatal(err)
	}
	loginLocal := func(username string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/auth/login",
			strings.NewReader(fmt.Sprintf(`{"username":%q,"password":"any-password-123"}`, username)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(CSRFHeader, "test")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	rOIDC := loginLocal(u.Username)
	rUnknown := loginLocal("does-not-exist")
	if rOIDC.Code != http.StatusUnauthorized || rUnknown.Code != http.StatusUnauthorized {
		t.Fatalf("local login statuses = %d / %d, want 401", rOIDC.Code, rUnknown.Code)
	}
	p1 := decodeProblem(t, rOIDC)
	p2 := decodeProblem(t, rUnknown)
	if *p1.Detail != *p2.Detail {
		t.Fatalf("local login details differ for OIDC vs unknown user: %q vs %q", *p1.Detail, *p2.Detail)
	}
	if findCookie(rOIDC.Result().Cookies(), auth.SessionCookie) != nil {
		t.Fatal("local login for OIDC user issued session cookie")
	}
}

func TestOIDCCallbackFailureCasesAndOpenRedirect(t *testing.T) {
	h, st, keyring, idp := newTestOIDCAPI(t, true)

	startFlow := func(nextQuery string) (*http.Cookie, string, string) {
		path := "/api/v1/auth/oidc/login" + nextQuery
		rec := do(t, h, http.MethodGet, path, nil)
		if rec.Code != http.StatusFound {
			t.Fatalf("login status = %d", rec.Code)
		}
		c := findCookie(rec.Result().Cookies(), auth.OIDCTxCookie)
		code, state := idp.issueCodeForAuthURL(t, rec.Header().Get("Location"))
		return c, code, state
	}

	// Open redirect sanitized to "/".
	txCookie, code, state := startFlow("?next=%2F%2Fevil.example")
	cbReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		fmt.Sprintf("/api/v1/auth/oidc/callback?code=%s&state=%s", code, state), nil)
	cbReq.AddCookie(txCookie)
	cbRec := httptest.NewRecorder()
	h.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound || cbRec.Header().Get("Location") != "/" {
		t.Fatalf("open redirect not sanitized: status=%d location=%q", cbRec.Code, cbRec.Header().Get("Location"))
	}

	assertFail := func(name string, req *http.Request, wantCode string) {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302", rec.Code)
			}
			wantLoc := "/login?oidc_error=" + wantCode
			if rec.Header().Get("Location") != wantLoc {
				t.Fatalf("location = %q, want %q", rec.Header().Get("Location"), wantLoc)
			}
			if findCookie(rec.Result().Cookies(), auth.SessionCookie) != nil {
				t.Fatal("failure issued session cookie")
			}
			cleared := findCookie(rec.Result().Cookies(), auth.OIDCTxCookie)
			if cleared == nil || cleared.MaxAge >= 0 {
				t.Fatalf("tx cookie not cleared on failure: %+v", cleared)
			}
		})
	}

	// Missing tx cookie.
	assertFail("missing_cookie",
		httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/auth/oidc/callback?code=c&state=s", nil),
		"invalid_state")

	// Tampered tx cookie.
	tamperedReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/auth/oidc/callback?code=c&state=s", nil)
	tamperedReq.AddCookie(&http.Cookie{Name: auth.OIDCTxCookie, Value: "tampered"}) //nolint:gosec // G124: inbound test request cookie
	assertFail("tampered_cookie", tamperedReq, "invalid_state")

	// Expired tx cookie.
	expiredVal, err := sealOIDCTx(keyring, auth.OIDCAuthTx{
		State: "s1", Nonce: "n1", CodeVerifier: "v1", Next: "/", ExpiresAt: time.Now().Add(-time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	expiredReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/auth/oidc/callback?code=c&state=s1", nil)
	expiredReq.AddCookie(&http.Cookie{Name: auth.OIDCTxCookie, Value: expiredVal}) //nolint:gosec // G124: inbound test request cookie
	assertFail("expired_cookie", expiredReq, "invalid_state")

	// State mismatch.
	c1, code1, _ := startFlow("")
	mismatchReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		fmt.Sprintf("/api/v1/auth/oidc/callback?code=%s&state=wrong-state", code1), nil)
	mismatchReq.AddCookie(c1)
	assertFail("state_mismatch", mismatchReq, "invalid_state")

	// IdP access_denied.
	c2, _, state2 := startFlow("")
	deniedReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		fmt.Sprintf("/api/v1/auth/oidc/callback?error=access_denied&state=%s", state2), nil)
	deniedReq.AddCookie(c2)
	assertFail("idp_access_denied", deniedReq, "access_denied")

	// IdP error with raw description (must not leak in redirect).
	c3, _, state3 := startFlow("")
	idpErrReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		fmt.Sprintf("/api/v1/auth/oidc/callback?error=server_error&error_description=secret+stack+trace&state=%s", state3), nil)
	idpErrReq.AddCookie(c3)
	assertFail("idp_error", idpErrReq, "idp_error")

	// Unmapped groups -> fail-closed (access_denied, no user/session created).
	idp.mu.Lock()
	idp.subject = "sub-unmapped"
	idp.groups = []string{"unrelated-group"}
	idp.mu.Unlock()
	c4, code4, state4 := startFlow("")
	unmappedReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		fmt.Sprintf("/api/v1/auth/oidc/callback?code=%s&state=%s", code4, state4), nil)
	unmappedReq.AddCookie(c4)
	assertFail("unmapped_groups", unmappedReq, "access_denied")
	if _, exists := st.oidcByKey[idp.server.URL+"\x00sub-unmapped"]; exists {
		t.Fatal("unmapped OIDC user should not have been provisioned")
	}
	audits := st.auditCopy()
	lastAudit := audits[len(audits)-1]
	if lastAudit.Action != "auth.oidc.login" || lastAudit.Outcome != store.AuditFailure || lastAudit.Details["reason"] != "access_denied" {
		t.Fatalf("unexpected audit for unmapped groups: %+v", lastAudit)
	}

	// Disabled existing OIDC user.
	idp.mu.Lock()
	idp.subject = "sub-alice"
	idp.groups = []string{"semar-admins"}
	idp.mu.Unlock()
	aliceID := st.oidcByKey[idp.server.URL+"\x00sub-alice"]
	st.setDisabled(aliceID, true)
	c5, code5, state5 := startFlow("")
	disabledReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		fmt.Sprintf("/api/v1/auth/oidc/callback?code=%s&state=%s", code5, state5), nil)
	disabledReq.AddCookie(c5)
	assertFail("disabled_user", disabledReq, "account_disabled")
}
