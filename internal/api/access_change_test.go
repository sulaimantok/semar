package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/console"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

func recheckEverySecond(o *Options) { o.ConsoleRecheckEvery = time.Second }

func (c *consoleAPI) openSerial(t *testing.T) *websocket.Conn {
	t.Helper()
	conn, status, err := c.dial(t, c.token(t, "serial", http.StatusCreated).Token, c.srv.URL)
	if err != nil {
		t.Fatalf("open console: %v (HTTP %d)", err, status)
	}
	return conn
}

func expectRevoked(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if got := websocket.CloseStatus(err); got != console.CloseRevoked {
				t.Errorf("console ended with %v, want close code %d", err, console.CloseRevoked)
			}
			return
		}
	}
}

func TestRevokedMappingEndsAccessWhileVMsAreRefused(t *testing.T) {
	for _, rule := range []string{"scope", "tag:env", "name:*"} {
		t.Run(rule, func(t *testing.T) {
			c := newConsoleAPI(t, recheckEverySecond)
			ctx := t.Context()
			ms, err := c.st.ListProjectMappings(ctx, "payment")
			if err != nil || len(ms) != 1 {
				t.Fatalf("mappings = %v, %v", ms, err)
			}
			m := ms[0]
			if rule != "scope" {
				if m, err = c.st.UpdateProjectMapping(ctx, "payment", m.ID, m.ProviderID, rule); err != nil {
					t.Fatal(err)
				}
			}
			c.loginAs(t, "operator", auth.RoleBinding{Role: auth.RoleOperator, ProjectID: "payment"})
			power := "/api/v1/vms/fake-c:" + c.vmID + "/power"
			// The VM is still being built: refused for its state, not for access.
			c.expect(c.call("POST", power, `{"action":"stop"}`), http.StatusConflict, nil)
			unused := c.token(t, "serial", http.StatusCreated)
			conn := c.openSerial(t)

			refuse := func() {
				t.Helper()
				snap := store.Snapshot{ProviderID: "fake-c", ObservedAt: time.Now(), Denied: []store.DeniedList{store.DeniedList(store.KindVM)}}
				if _, err := c.st.ApplySnapshot(ctx, snap, 1); err != nil {
					t.Fatal(err)
				}
			}
			refuse()
			c.expect(c.call("GET", "/api/v1/resources/fake-c/vm/"+c.vmID, ""), http.StatusOK, nil)
			if err := c.st.DeleteProjectMapping(ctx, "payment", m.ID); err != nil {
				t.Fatal(err)
			}

			for _, step := range []string{"at once", "after another sync"} {
				if got := c.resourceIDs(t, "kind=vm&includeOrphaned=true"); len(got) != 0 {
					t.Errorf("%s: operator still lists %v", step, got)
				}
				c.expect(c.call("GET", "/api/v1/resources/fake-c/vm/"+c.vmID, ""), http.StatusNotFound, nil)
				c.expect(c.call("POST", power, `{"action":"stop"}`), http.StatusNotFound, nil)
				c.token(t, "serial", http.StatusNotFound)
				refuse()
			}
			if _, status, err := c.dial(t, unused.Token, c.srv.URL); err == nil || status != http.StatusNotFound {
				t.Errorf("token issued before the change: %v (HTTP %d), want 404", err, status)
			}
			expectRevoked(t, conn)
		})
	}
}

// The new provider holds the same VM, so only the registration tells the
// session that its cloud is gone.
func TestOpenConsoleClosesWhenProviderIsReplaced(t *testing.T) {
	c := newConsoleAPI(t, recheckEverySecond)
	ctx := t.Context()
	p, err := c.st.GetProvider(ctx, "fake-c")
	if err != nil {
		t.Fatal(err)
	}
	conn := c.openSerial(t)
	if err := c.st.DeleteProvider(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.st.CreateProvider(ctx, model.Provider{ID: p.ID, Type: p.Type, Name: p.Name, Endpoints: p.Endpoints, Fingerprint: p.Fingerprint}); err != nil {
		t.Fatal(err)
	}
	vm := store.ObservedResource{Kind: store.KindVM, ExternalID: c.vmID, Name: "same ID", Status: "running"}
	if _, err := c.st.ApplySnapshot(ctx, store.Snapshot{ProviderID: p.ID, ObservedAt: time.Now(), Resources: []store.ObservedResource{vm}}, 1); err != nil {
		t.Fatal(err)
	}
	expectRevoked(t, conn)
}
