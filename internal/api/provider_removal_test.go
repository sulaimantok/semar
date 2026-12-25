package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/fake"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

func TestRemovedProviderDisappearsForEveryRole(t *testing.T) {
	a := newInventoryAPI(t)
	a.expect(a.call("DELETE", "/api/v1/providers/pve-lab", ""), http.StatusNoContent, nil)

	check := func(t *testing.T, wantVMs string) {
		t.Helper()
		a.t = t
		if got := strings.Join(a.resourceIDs(t, "kind=vm"), " "); got != wantVMs {
			t.Errorf("VMs = %q, want %q", got, wantVMs)
		}
		if got := strings.Join(a.resourceIDs(t, "kind=vm&includeOrphaned=true&providerId=pve-lab"), " "); got != "" {
			t.Errorf("VMs of the removed provider = %q", got)
		}
		if got := strings.Join(a.resourceIDs(t, "kind=hypervisor"), " "); got != "" {
			t.Errorf("hypervisors = %q, want none", got)
		}
		a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/p1", ""), http.StatusNotFound, nil)
		a.expect(a.call("GET", "/api/v1/providers/pve-lab/sync-status", ""), http.StatusNotFound, nil)
		a.expect(a.call("POST", "/api/v1/resources/pve-lab/vm/p1/console", `{"kind":"vnc"}`), http.StatusNotFound, nil)
		for _, id := range []string{"pve-lab:p1", "p1"} {
			a.expect(a.call("POST", "/api/v1/vms/"+id+"/power", `{"action":"stop"}`), http.StatusNotFound, nil)
		}
		var c gen.Capacity
		a.expect(a.call("GET", "/api/v1/capacity", ""), http.StatusOK, &c)
		if int(c.Vms.Total) != len(strings.Fields(wantVMs)) {
			t.Errorf("capacity counts %d VMs, want %q", c.Vms.Total, wantVMs)
		}
		if c.Hypervisors != nil && c.Hypervisors.Total != 0 {
			t.Errorf("capacity counts %d hypervisors, want 0", c.Hypervisors.Total)
		}
	}

	t.Run("admin", func(t *testing.T) { check(t, "p2") })
	for _, c := range []struct {
		user    string
		binding auth.RoleBinding
	}{
		{"op", auth.RoleBinding{Role: auth.RoleOperator}},
		{"globalviewer", auth.RoleBinding{Role: auth.RoleViewer}},
		{"payop", auth.RoleBinding{Role: auth.RoleOperator, ProjectID: "payment"}},
	} {
		t.Run(c.user, func(t *testing.T) {
			a.t = t
			a.loginAs(t, c.user, c.binding)
			check(t, "p2")
		})
	}
}

func TestReregisteredProviderInheritsNothing(t *testing.T) {
	a := newInventoryAPI(t)
	ctx := t.Context()
	a.expect(a.call("PUT", "/api/v1/providers/pve-lab/credentials",
		`{"purpose":"discovery","scope":"provider","secret":{"token_id":"semar@pve!d","token_secret":"old-secret"}}`), http.StatusOK, nil)
	a.loginAs(t, "pvelead", auth.RoleBinding{Role: auth.RoleOperator, ProviderID: "pve-lab"})
	lead := a.cookie
	a.login("admin", adminPassword)

	a.expect(a.call("DELETE", "/api/v1/providers/pve-lab", ""), http.StatusNoContent, nil)
	a.expect(a.call("POST", "/api/v1/providers",
		`{"id":"pve-lab","type":"proxmox","name":"PVE again","endpoints":["https://pve1.lab:8006"]}`), http.StatusCreated, nil)

	var creds gen.CredentialList
	a.expect(a.call("GET", "/api/v1/providers/pve-lab/credentials", ""), http.StatusOK, &creds)
	if len(creds.Items) != 0 {
		t.Errorf("credentials = %+v, want none", creds.Items)
	}
	if _, _, err := a.st.OpenCredential(ctx, a.keyring, "pve-lab", model.PurposeDiscovery, "provider"); err == nil {
		t.Error("the removed provider's credential still opens")
	}
	a.expect(a.call("GET", "/api/v1/providers/pve-lab/sync-status", ""), http.StatusNotFound, nil)
	if got := a.resourceIDs(t, "kind=vm&providerId=pve-lab&includeOrphaned=true"); len(got) != 0 {
		t.Errorf("resources = %v, want none", got)
	}
	for _, project := range []string{"payment", "search"} {
		ms, err := a.st.ListProjectMappings(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if m.ProviderID == "pve-lab" {
				t.Errorf("mapping survived: %+v", m)
			}
		}
	}

	// The new cloud may hold a VM with the same ID; its history starts now.
	snap := store.Snapshot{ProviderID: "pve-lab", ObservedAt: time.Now(), Resources: []store.ObservedResource{
		{Kind: store.KindVM, ExternalID: "p1", Name: "p1", ExternalScope: "pool:payment", Status: "running"},
	}}
	if _, err := a.st.ApplySnapshot(ctx, snap, 3); err != nil {
		t.Fatal(err)
	}
	var d gen.ResourceDetail
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/p1", ""), http.StatusOK, &d)
	if len(d.Changes) != 1 || d.Changes[0].Change != gen.Created || d.Resource.ProjectId != nil {
		t.Errorf("resource = %+v, history = %+v; want one unassigned created entry", d.Resource, d.Changes)
	}

	// A role on the removed provider does not carry over.
	a.cookie = lead
	a.expect(a.call("GET", "/api/v1/providers/pve-lab/sync-status", ""), http.StatusNotFound, nil)

	if n, err := a.st.VerifyAuditChain(ctx); err != nil || n == 0 {
		t.Errorf("audit chain: %d events, %v", n, err)
	}
	if !containsString(a.auditActions(t), "admin provider.delete pve-lab success") {
		t.Error("the removal is missing from the audit log")
	}
}

// slowDriver runs during before it answers a connection check.
type slowDriver struct {
	*fake.Driver
	during func()
}

func (d slowDriver) Validate(ctx context.Context) (contract.ProviderInfo, error) {
	d.during()
	return d.Driver.Validate(ctx)
}

func TestConnectionCheckOfRemovedProviderIsDropped(t *testing.T) {
	const body = `{"id":"fake-a","type":"fake","name":"Fake","endpoints":["https://fake.example.com"]}`
	var a *settingsAPI
	a = newSettingsAPI(t, func(o *Options) {
		o.Drivers = func(context.Context, model.Provider) (contract.CloudDriver, error) {
			return slowDriver{fake.New(fake.Config{}), func() {
				a.expect(a.call("DELETE", "/api/v1/providers/fake-a", ""), http.StatusNoContent, nil)
				a.expect(a.call("POST", "/api/v1/providers", body), http.StatusCreated, nil)
			}}, nil
		}
	})
	a.expect(a.call("POST", "/api/v1/providers", body), http.StatusCreated, nil)
	a.expect(a.call("POST", "/api/v1/providers/fake-a/validate", ""), http.StatusNotFound, nil)
	var p gen.Provider
	a.expect(a.call("GET", "/api/v1/providers/fake-a", ""), http.StatusOK, &p)
	if p.CloudFingerprint != nil || p.ValidatedAt != nil {
		t.Fatalf("the new provider took over the old check: %+v", p)
	}
}

func TestOpenConsoleStopsWhenProviderIsReplaced(t *testing.T) {
	a := newInventoryAPI(t)
	s := &server{opts: Options{Settings: a.st}}
	old, err := a.st.GetProvider(t.Context(), "pve-lab")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.stillRegistered(t.Context(), old); err != nil {
		t.Fatalf("active provider: %v", err)
	}
	if err := a.st.DeleteProvider(t.Context(), "pve-lab"); err != nil {
		t.Fatal(err)
	}
	if err := s.stillRegistered(t.Context(), old); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removed provider: %v, want ErrNotFound", err)
	}
	again := old
	if _, err := a.st.CreateProvider(t.Context(), again); err != nil {
		t.Fatal(err)
	}
	if err := s.stillRegistered(t.Context(), old); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("replaced provider: %v, want ErrNotFound", err)
	}
}
