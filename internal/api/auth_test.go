package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
)

func TestEveryOperationHasAnAccessPolicy(t *testing.T) {
	ops := reflect.TypeOf((*gen.StrictServerInterface)(nil)).Elem()
	for i := 0; i < ops.NumMethod(); i++ {
		name := ops.Method(i).Name
		if _, ok := operationAccess[name]; !ok {
			t.Errorf("operation %s has no entry in operationAccess (it would be refused)", name)
		}
	}
	if len(operationAccess) != ops.NumMethod() {
		t.Errorf("operationAccess has %d entries, the spec has %d operations", len(operationAccess), ops.NumMethod())
	}
}

func TestLoginSetsSecureSessionCookie(t *testing.T) {
	a := newAnonymousAPI(t)
	rec := a.login("Admin", adminPassword) // usernames are case-insensitive
	var me gen.Me
	a.expect(rec, http.StatusOK, &me)
	if me.Username != "admin" || len(me.Roles) != 1 || me.Roles[0].Role != gen.Admin {
		t.Fatalf("me = %+v", me)
	}
	c := a.cookie
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Value == "" {
		t.Fatalf("session cookie = %+v", c)
	}
	var again gen.Me
	a.expect(a.call("GET", "/api/v1/auth/me", ""), http.StatusOK, &again)
	if again.Username != "admin" {
		t.Fatalf("GET /me = %+v", again)
	}
}

func TestLoginFailuresAreUniformAndAudited(t *testing.T) {
	a := newAnonymousAPI(t)
	var wrong, unknown gen.Problem
	a.expect(a.login("admin", "not-the-password"), http.StatusUnauthorized, &wrong)
	a.expect(a.login("nobody", "whatever-password"), http.StatusUnauthorized, &unknown)
	if *wrong.Detail != *unknown.Detail {
		t.Fatalf("failure messages differ: %q vs %q (reveals which usernames exist)", *wrong.Detail, *unknown.Detail)
	}
	if a.cookie != nil {
		t.Fatal("failed login set a session cookie")
	}
	a.expect(a.callWith("POST", "/api/v1/auth/login", "{", http.Header{CSRFHeader: {"x"}}), http.StatusBadRequest, nil)

	if n, err := a.st.VerifyAuditChain(context.Background()); err != nil || n != 2 {
		t.Fatalf("audit chain = %d events, %v; want 2 failed logins", n, err)
	}
}

func TestViewerCannotMutateSettings(t *testing.T) {
	a := newAnonymousAPI(t)
	ctx := context.Background()
	hash, _ := auth.HashPassword("viewer-password-1", fastArgon2)
	u, err := a.st.CreateUser(ctx, "vera", hash)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.CreateRoleBinding(ctx, u.ID, auth.RoleBinding{Role: auth.RoleViewer}); err != nil {
		t.Fatal(err)
	}
	a.expect(a.login("vera", "viewer-password-1"), http.StatusOK, nil)

	a.expect(a.call("GET", "/api/v1/sites", ""), http.StatusOK, nil)
	a.expect(a.call("POST", "/api/v1/sites", `{"id":"jkt","name":"Jakarta"}`), http.StatusForbidden, nil)
	a.expect(a.call("DELETE", "/api/v1/providers/x", ""), http.StatusForbidden, nil)
}

func TestCSRFProtection(t *testing.T) {
	a := newSettingsAPI(t)
	// No CSRF header → refused even with a valid session.
	a.expect(a.callWith("POST", "/api/v1/sites", `{"id":"jkt","name":"J"}`, nil), http.StatusForbidden, nil)
	// Cross-origin browser request → refused.
	a.expect(a.callWith("POST", "/api/v1/sites", `{"id":"jkt","name":"J"}`,
		http.Header{CSRFHeader: {"x"}, "Origin": {"https://evil.example"}}), http.StatusForbidden, nil)
	// Same origin (httptest host is example.com) → allowed.
	a.expect(a.callWith("POST", "/api/v1/sites", `{"id":"jkt","name":"J"}`,
		http.Header{CSRFHeader: {"x"}, "Origin": {"http://example.com"}}), http.StatusCreated, nil)
	// Safe methods need no header.
	a.expect(a.callWith("GET", "/api/v1/sites", "", nil), http.StatusOK, nil)
}

func TestLogoutRevokesSession(t *testing.T) {
	a := newSettingsAPI(t)
	old := a.cookie
	rec := a.call("POST", "/api/v1/auth/logout", logoutBody(a.sessionID()))
	a.expect(rec, http.StatusNoContent, nil)
	if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
		t.Fatalf("logout set %d cookies, want none (a late response could remove a newer session)", len(got))
	}
	// Replaying the old token must not work.
	a.cookie = old
	a.expect(a.call("GET", "/api/v1/auth/me", ""), http.StatusUnauthorized, nil)
	// A forged token is anonymous too.
	a.cookie = &http.Cookie{Name: auth.SessionCookie, Value: "forged"} //nolint:gosec // deliberately forged test cookie
	a.expect(a.call("GET", "/api/v1/auth/me", ""), http.StatusUnauthorized, nil)
	forged := logoutBody(auth.SessionID(auth.HashSessionToken("forged")))
	a.expect(a.call("POST", "/api/v1/auth/logout", forged), http.StatusNoContent, nil)
}

// Two tabs share one cookie jar. Tab A signs out, its response is held back,
// tab B signs in, and only then does A's logout response arrive.
func TestLateLogoutResponseKeepsNewerSession(t *testing.T) {
	a := newAnonymousAPI(t)
	ctx := t.Context()
	hash, err := auth.HashPassword("bob-password-123", fastArgon2)
	if err != nil {
		t.Fatal(err)
	}
	bob, err := a.st.CreateUser(ctx, "bob", hash)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.CreateRoleBinding(ctx, bob.ID, auth.RoleBinding{Role: auth.RoleViewer}); err != nil {
		t.Fatal(err)
	}

	handled, release := make(chan struct{}), make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/auth/logout" {
			a.h.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, r)
		close(handled)
		<-release
		for k, vs := range rec.Header() {
			w.Header()[k] = vs
		}
		w.WriteHeader(rec.Code)
	}))
	defer srv.Close()
	defer releaseOnce()

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	send := func(c *http.Client, method, path, body string, cookie *http.Cookie) (int, string, error) {
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			return 0, "", err
		}
		req.Header.Set(CSRFHeader, "semar-web")
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, err := c.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = res.Body.Close() }()
		var me gen.Me
		if res.StatusCode == http.StatusOK {
			err = json.NewDecoder(res.Body).Decode(&me)
		}
		return res.StatusCode, me.Username, err
	}
	expect := func(step string, wantStatus int, wantUser string, c *http.Client, method, path, body string, cookie *http.Cookie) {
		t.Helper()
		status, user, err := send(c, method, path, body, cookie)
		if err != nil || status != wantStatus || user != wantUser {
			t.Fatalf("%s: status %d, user %q, err %v; want %d, %q", step, status, user, err, wantStatus, wantUser)
		}
	}
	sessionCookie := func() *http.Cookie {
		t.Helper()
		for _, c := range jar.Cookies(base) {
			if c.Name == auth.SessionCookie {
				return c
			}
		}
		t.Fatal("cookie jar has no session cookie")
		return nil
	}

	expect("A signs in", http.StatusOK, "admin", browser, "POST", "/api/v1/auth/login",
		`{"username":"admin","password":"`+adminPassword+`"}`, nil)
	cookieA := sessionCookie()

	logout := logoutBody(auth.SessionID(auth.HashSessionToken(cookieA.Value)))
	logoutDone := make(chan error, 1)
	go func() {
		status, _, err := send(browser, "POST", "/api/v1/auth/logout", logout, nil)
		if err == nil && status != http.StatusNoContent {
			err = fmt.Errorf("logout status %d", status)
		}
		logoutDone <- err
	}()
	select {
	case <-handled:
	case err := <-logoutDone:
		t.Fatalf("logout ended before it was held: %v", err)
	}

	expect("B signs in", http.StatusOK, "bob", browser, "POST", "/api/v1/auth/login",
		`{"username":"bob","password":"bob-password-123"}`, nil)
	cookieB := sessionCookie()
	releaseOnce()
	if err := <-logoutDone; err != nil {
		t.Fatal(err)
	}

	if sessionCookie().Value != cookieB.Value {
		t.Fatal("A's late logout response replaced B's cookie")
	}
	expect("B after A's logout", http.StatusOK, "bob", browser, "GET", "/api/v1/auth/me", "", nil)
	noJar := &http.Client{Timeout: 30 * time.Second}
	expect("A's token replayed", http.StatusUnauthorized, "", noJar, "GET", "/api/v1/auth/me", "", cookieA)
}

func TestSettingsMutationsAreAudited(t *testing.T) {
	a := newSettingsAPI(t)
	a.expect(a.call("POST", "/api/v1/sites", `{"id":"jkt","name":"Jakarta"}`), http.StatusCreated, nil)
	a.expect(a.call("POST", "/api/v1/sites", `{"id":"jkt","name":"again"}`), http.StatusConflict, nil)

	events := a.auditActions(t)
	want := []string{
		"admin auth.login admin success",
		"admin site.create jkt requested",
		"admin site.create jkt success",
		"admin site.create jkt requested",
		"admin site.create jkt failure",
	}
	if strings.Join(events, "\n") != strings.Join(want, "\n") {
		t.Fatalf("audit events:\n%s\nwant:\n%s", strings.Join(events, "\n"), strings.Join(want, "\n"))
	}
	if _, err := a.st.VerifyAuditChain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	a := newAnonymousAPI(t)
	for i := 0; i < 5; i++ {
		a.expect(a.login("admin", "wrong-password-123"), http.StatusUnauthorized, nil)
	}
	// The username is now locked, even with the right password.
	a.expect(a.login("admin", adminPassword), http.StatusTooManyRequests, nil)
	if a.cookie != nil {
		t.Fatal("locked account received a session")
	}
	// The per-address limit (10/min) also applies to other usernames. The
	// refused attempt above was stopped by the username lock before it
	// counted against the address, so 5 more attempts exhaust it.
	for i := 0; i < 5; i++ {
		a.expect(a.login("someone", "whatever-password"), http.StatusUnauthorized, nil)
	}
	a.expect(a.login("someone-else", "whatever-password"), http.StatusTooManyRequests, nil)
}

func TestFailedLoginAuditBoundsAttackerInput(t *testing.T) {
	a := newAnonymousAPI(t)
	long := strings.Repeat("x", 10_000)
	a.expect(a.login(long, "whatever-password"), http.StatusUnauthorized, nil)
	events, err := a.st.ListAuditEvents(context.Background(), 0, 0)
	if err != nil || len(events) != 1 {
		t.Fatalf("events = %d, %v", len(events), err)
	}
	if len(events[0].Actor) > maxActorLen || len(events[0].Target) > maxActorLen {
		t.Fatalf("audit stored %d/%d bytes of attacker input", len(events[0].Actor), len(events[0].Target))
	}
}
