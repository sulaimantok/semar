package api

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/sulaimantok/semar/internal/store"
	"github.com/sulaimantok/semar/internal/store/storetest"
)

// outageAPI is a signed-in client on its own database, whose failures are
// caused in PostgreSQL itself and touch no other database.
type outageAPI struct {
	*settingsAPI
	t     *testing.T
	name  string
	id    string    // the session the client signs out of
	admin *pgx.Conn // the server's default database, usable during an outage
	db    *pgx.Conn // the test's own database
}

func newOutageAPI(t *testing.T) *outageAPI {
	t.Helper()
	ctx := t.Context()
	dbURL := storetest.NewDatabase(t)
	if err := store.Migrate(ctx, dbURL); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	o := &outageAPI{t: t, name: strings.TrimPrefix(u.Path, "/"), settingsAPI: newAnonymousAPIOn(t, st)}
	o.db = o.connect(u.String())
	u.Path = "/postgres"
	o.admin = o.connect(u.String())
	o.expect(o.login("admin", adminPassword), http.StatusOK, nil)
	o.id = o.sessionID()
	return o
}

func (o *outageAPI) connect(dbURL string) *pgx.Conn {
	o.t.Helper()
	conn, err := pgx.Connect(o.t.Context(), dbURL)
	if err != nil {
		o.t.Fatal(err)
	}
	o.t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func (o *outageAPI) exec(conn *pgx.Conn, sql string) {
	o.t.Helper()
	if _, err := conn.Exec(o.t.Context(), sql); err != nil {
		o.t.Fatal(err)
	}
}

func (o *outageAPI) stopDatabase() {
	o.t.Helper()
	o.exec(o.admin, "ALTER DATABASE "+pgx.Identifier{o.name}.Sanitize()+" ALLOW_CONNECTIONS false")
	o.exec(o.admin, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '"+o.name+"'")
}

func (o *outageAPI) startDatabase() {
	o.t.Helper()
	o.exec(o.admin, "ALTER DATABASE "+pgx.Identifier{o.name}.Sanitize()+" ALLOW_CONNECTIONS true")
}

func (o *outageAPI) breakPrincipalLookup() {
	o.t.Helper()
	o.exec(o.db, "ALTER TABLE role_bindings RENAME TO role_bindings_broken")
}

func (o *outageAPI) fixPrincipalLookup() {
	o.t.Helper()
	o.exec(o.db, "ALTER TABLE role_bindings_broken RENAME TO role_bindings")
}

func (o *outageAPI) sessions() int {
	o.t.Helper()
	var n int
	if err := o.db.QueryRow(o.t.Context(), "SELECT count(*) FROM sessions").Scan(&n); err != nil {
		o.t.Fatal(err)
	}
	return n
}

func (o *outageAPI) logout(status int) {
	o.t.Helper()
	rec := o.call("POST", "/api/v1/auth/logout", logoutBody(o.id))
	o.expect(rec, status, nil)
	if len(rec.Header().Values("Set-Cookie")) != 0 {
		o.t.Fatal("logout touched the cookie")
	}
}

func (o *outageAPI) me(status int) {
	o.t.Helper()
	o.expect(o.call("GET", "/api/v1/auth/me", ""), status, nil)
}

func TestLogoutRevokesWhenPrincipalLookupFails(t *testing.T) {
	o := newOutageAPI(t)
	o.breakPrincipalLookup()
	o.logout(http.StatusNoContent)
	if n := o.sessions(); n != 0 {
		t.Fatalf("logout answered 204 but left %d session(s)", n)
	}
	o.fixPrincipalLookup()
	o.me(http.StatusUnauthorized)
	if events := o.auditActions(t); !slices.Contains(events, "admin auth.logout admin success") {
		t.Fatalf("logout not audited with its user: %v", events)
	}
}

func TestLogoutReportsFailedRevocation(t *testing.T) {
	o := newOutageAPI(t)
	o.exec(o.db, `CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''refused''; END'`)
	o.exec(o.db, "CREATE TRIGGER refuse BEFORE DELETE ON sessions FOR EACH ROW EXECUTE FUNCTION refuse()")

	o.logout(http.StatusInternalServerError)
	o.me(http.StatusOK)
	o.breakPrincipalLookup()
	o.logout(http.StatusInternalServerError)
	o.fixPrincipalLookup()
	if events := o.auditActions(t); slices.Contains(events, "admin auth.logout admin success") {
		t.Fatalf("failed logout audited as a success: %v", events)
	}

	o.exec(o.db, "DROP TRIGGER refuse ON sessions")
	o.logout(http.StatusNoContent)
	o.me(http.StatusUnauthorized)
}

func TestLogoutDuringDatabaseOutage(t *testing.T) {
	o := newOutageAPI(t)
	o.stopDatabase()
	o.logout(http.StatusInternalServerError)
	// Not 401: that would present a live session as ended.
	o.me(http.StatusServiceUnavailable)

	o.startDatabase()
	o.me(http.StatusOK)
	o.logout(http.StatusNoContent)
	o.me(http.StatusUnauthorized)
}

func TestLogoutIsIdempotentAndCSRFProtected(t *testing.T) {
	o := newOutageAPI(t)
	o.expect(o.callWith("POST", "/api/v1/auth/logout", "", nil), http.StatusForbidden, nil)
	o.expect(o.callWith("POST", "/api/v1/auth/logout", "",
		http.Header{CSRFHeader: {"x"}, "Origin": {"https://evil.example"}}), http.StatusForbidden, nil)
	o.me(http.StatusOK)

	o.logout(http.StatusNoContent)
	o.logout(http.StatusNoContent)
	o.cookie = nil
	o.logout(http.StatusNoContent)

	logouts := 0
	for _, e := range o.auditActions(t) {
		if strings.Contains(e, "auth.logout") {
			logouts++
		}
	}
	if logouts != 1 {
		t.Fatalf("%d logouts audited, want 1", logouts)
	}
}
