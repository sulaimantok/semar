package api

import (
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"github.com/sulaimantok/semar/internal/auth"
)

// One browser, one cookie: a sign-in in another tab replaces the cookie
// while this tab still wants to sign out of the earlier session.
func TestLogoutLeavesNewerSessionActive(t *testing.T) {
	for _, user := range []string{"bob", "admin"} {
		for _, revoked := range []bool{true, false} {
			name := "sign-in as " + user + " after the first sign-out "
			if revoked {
				name += "worked but its response was lost"
			} else {
				name += "failed"
			}
			t.Run(name, func(t *testing.T) {
				o := newOutageAPI(t)
				hash, err := auth.HashPassword(adminPassword, fastArgon2)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := o.st.CreateUser(t.Context(), "bob", hash); err != nil {
					t.Fatal(err)
				}
				first, cookieA := o.id, o.cookie
				statusA := http.StatusOK
				if revoked {
					o.logout(http.StatusNoContent)
					statusA = http.StatusUnauthorized
				}

				o.expect(o.login(user, adminPassword), http.StatusOK, nil)
				cookieB := o.cookie
				before := o.logoutsAudited()
				o.logout(http.StatusConflict)
				o.logout(http.StatusConflict)
				o.me(http.StatusOK)
				if n := o.logoutsAudited(); n != before {
					t.Fatalf("refused sign-out audited: %d entries, want %d", n, before)
				}
				o.cookie = cookieA
				o.me(statusA)

				// The refusal needs no database, so an outage cannot blur it.
				o.cookie = cookieB
				o.stopDatabase()
				o.logout(http.StatusConflict)
				o.startDatabase()
				o.me(http.StatusOK)

				o.id = o.sessionID()
				if o.id == first {
					t.Fatal("two sessions share an ID")
				}
				o.logout(http.StatusNoContent)
				o.me(http.StatusUnauthorized)
			})
		}
	}
}

func TestLogoutRequiresSessionID(t *testing.T) {
	o := newOutageAPI(t)
	for _, body := range []string{"", "{}", `{"sessionId":""}`} {
		o.expect(o.call("POST", "/api/v1/auth/logout", body), http.StatusBadRequest, nil)
	}
	o.me(http.StatusOK)
}

func TestSessionIDRevealsNoCredential(t *testing.T) {
	a := newAnonymousAPI(t)
	login := a.login("admin", adminPassword)
	a.expect(login, http.StatusOK, nil)
	id, token := a.sessionID(), a.cookie.Value
	me := a.call("GET", "/api/v1/auth/me", "").Body.String()
	if !strings.Contains(login.Body.String(), id) {
		t.Fatal("sign-in and /auth/me disagree on the session ID")
	}
	for _, body := range []string{login.Body.String(), me} {
		if strings.Contains(body, token) {
			t.Fatal("response body contains the session token")
		}
	}
	if id == hex.EncodeToString(auth.HashSessionToken(token)) {
		t.Fatal("session ID is the stored token hash")
	}
	a.cookie = &http.Cookie{Name: auth.SessionCookie, Value: id} //nolint:gosec // proves the ID is no token
	a.expect(a.call("GET", "/api/v1/auth/me", ""), http.StatusUnauthorized, nil)
}

func (o *outageAPI) logoutsAudited() int {
	o.t.Helper()
	n := 0
	for _, e := range o.auditActions(o.t) {
		if strings.Contains(e, "auth.logout") {
			n++
		}
	}
	return n
}
