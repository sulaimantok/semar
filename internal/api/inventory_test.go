package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

var syncedAt = time.Date(2026, 10, 14, 9, 0, 0, 0, time.UTC)

// newInventoryAPI registers two providers and two projects and syncs:
// pve-lab: p1 (payment), s1 (search), u1 (unassigned), hypervisor hv1
// os-jkt:  p2 (payment)
func newInventoryAPI(t *testing.T) *settingsAPI {
	t.Helper()
	a := newSettingsAPI(t)
	ctx := context.Background()
	for _, body := range []string{
		`{"id":"pve-lab","type":"proxmox","name":"PVE","endpoints":["https://pve1.lab:8006"]}`,
		`{"id":"os-jkt","type":"openstack","name":"OS","endpoints":["https://keystone.jkt:5000/v3"],"regionName":"RegionOne"}`,
	} {
		a.expect(a.call("POST", "/api/v1/providers", body), http.StatusCreated, nil)
	}
	for _, p := range []string{"payment", "search"} {
		a.expect(a.call("POST", "/api/v1/projects", `{"id":"`+p+`","name":"`+p+`"}`), http.StatusCreated, nil)
	}
	for _, m := range []model.ProjectMapping{
		{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: "pool:payment"},
		{ProjectID: "search", ProviderID: "pve-lab", ExternalScope: "pool:search"},
		{ProjectID: "payment", ProviderID: "os-jkt", ExternalScope: "proj-pay"},
	} {
		if _, err := a.st.CreateProjectMapping(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	vm := func(id, scope string) store.ObservedResource {
		return store.ObservedResource{Kind: store.KindVM, ExternalID: id, Name: id, ExternalScope: scope, Arch: "arm64",
			Status: "running", Spec: map[string]any{"vcpus": 2, "ipAddresses": []string{"10.0.0.1"}}}
	}
	pve := store.Snapshot{ProviderID: "pve-lab", ObservedAt: syncedAt, Resources: []store.ObservedResource{
		vm("p1", "pool:payment"), vm("s1", "pool:search"), vm("u1", ""),
		{Kind: store.KindHypervisor, ExternalID: "hv1", Name: "pve1", Arch: "arm64", Status: "up"},
	}}
	osSnap := store.Snapshot{ProviderID: "os-jkt", ObservedAt: syncedAt, Resources: []store.ObservedResource{vm("p2", "proj-pay")}}
	for _, snap := range []store.Snapshot{pve, osSnap} {
		if _, err := a.st.ApplySnapshot(ctx, snap, 3); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

// loginAs creates a user with the given bindings and switches the session.
func (a *settingsAPI) loginAs(t *testing.T, username string, bindings ...auth.RoleBinding) {
	t.Helper()
	ctx := context.Background()
	hash, err := auth.HashPassword(username+"-password-1", fastArgon2)
	if err != nil {
		t.Fatal(err)
	}
	u, err := a.st.CreateUser(ctx, username, hash)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bindings {
		if err := a.st.CreateRoleBinding(ctx, u.ID, b); err != nil {
			t.Fatal(err)
		}
	}
	a.cookie = nil
	a.expect(a.login(username, username+"-password-1"), http.StatusOK, nil)
}

func (a *settingsAPI) resourceIDs(t *testing.T, query string) []string {
	t.Helper()
	var list gen.ResourceList
	a.expect(a.call("GET", "/api/v1/resources?"+query, ""), http.StatusOK, &list)
	ids := []string{}
	for _, r := range list.Items {
		ids = append(ids, r.ExternalId)
	}
	slices.Sort(ids)
	return ids
}

func TestResourcesAreScopedByRoleBindings(t *testing.T) {
	a := newInventoryAPI(t)
	cases := []struct {
		user     string
		bindings []auth.RoleBinding
		vms, hvs string
	}{
		{"op", []auth.RoleBinding{{Role: auth.RoleOperator}}, "p1 p2 s1 u1", "hv1"},
		{"globalviewer", []auth.RoleBinding{{Role: auth.RoleViewer}}, "p1 p2 s1", "hv1"},
		{"payviewer", []auth.RoleBinding{{Role: auth.RoleViewer, ProjectID: "payment"}}, "p1 p2", ""},
		{"pvelead", []auth.RoleBinding{{Role: auth.RoleOperator, ProviderID: "pve-lab"}}, "p1 s1", ""},
		{"nobody", nil, "", ""},
	}
	for _, c := range cases {
		t.Run(c.user, func(t *testing.T) {
			a.t = t
			a.loginAs(t, c.user, c.bindings...)
			if got := strings.Join(a.resourceIDs(t, "kind=vm"), " "); got != c.vms {
				t.Errorf("VMs = %q, want %q", got, c.vms)
			}
			if got := strings.Join(a.resourceIDs(t, "kind=hypervisor"), " "); got != c.hvs {
				t.Errorf("hypervisors = %q, want %q", got, c.hvs)
			}
		})
	}
}

func TestResourcesFiltersAndShape(t *testing.T) {
	a := newInventoryAPI(t)
	if got := strings.Join(a.resourceIDs(t, "kind=vm&providerId=os-jkt"), " "); got != "p2" {
		t.Fatalf("provider filter = %q", got)
	}
	if got := strings.Join(a.resourceIDs(t, "kind=vm&projectId=payment"), " "); got != "p1 p2" {
		t.Fatalf("project filter = %q", got)
	}
	var list gen.ResourceList
	a.expect(a.call("GET", "/api/v1/resources?kind=vm&providerId=os-jkt", ""), http.StatusOK, &list)
	r := list.Items[0]
	if r.ProjectId == nil || *r.ProjectId != "payment" || r.Arch != "arm64" || r.Spec["vcpus"] != float64(2) ||
		!r.ObservedAt.Equal(syncedAt) || r.OrphanedAt != nil {
		t.Fatalf("resource = %+v", r)
	}
}

func TestResourcesPagination(t *testing.T) {
	a := newInventoryAPI(t)
	var all []string
	query := "kind=vm&limit=1"
	for pages := 0; pages < 10; pages++ {
		var list gen.ResourceList
		a.expect(a.call("GET", "/api/v1/resources?"+query, ""), http.StatusOK, &list)
		for _, r := range list.Items {
			all = append(all, r.ProviderId+"/"+r.ExternalId)
		}
		if list.NextCursor == nil {
			break
		}
		query = "kind=vm&limit=1&cursor=" + url.QueryEscape(*list.NextCursor)
	}
	want := []string{"os-jkt/p2", "pve-lab/p1", "pve-lab/s1", "pve-lab/u1"}
	if !slices.Equal(all, want) {
		t.Fatalf("paged = %v, want %v", all, want)
	}
}

func TestResourcesValidation(t *testing.T) {
	a := newInventoryAPI(t)
	for _, q := range []string{"kind=router", "", "kind=vm&limit=0", "kind=vm&limit=501", "kind=vm&cursor=not-a-cursor"} {
		a.expect(a.call("GET", "/api/v1/resources?"+q, ""), http.StatusBadRequest, nil)
	}
	a.cookie = nil
	a.expect(a.call("GET", "/api/v1/resources?kind=vm", ""), http.StatusUnauthorized, nil)
}

func TestProviderSyncStatus(t *testing.T) {
	a := newInventoryAPI(t)
	var st gen.SyncStatus
	a.expect(a.call("GET", "/api/v1/providers/pve-lab/sync-status", ""), http.StatusOK, &st)
	if st.Status != gen.Healthy || st.LastObservedAt == nil || !st.LastObservedAt.Equal(syncedAt) {
		t.Fatalf("sync status = %+v", st)
	}
	a.expect(a.call("POST", "/api/v1/providers", `{"id":"fresh","type":"fake","name":"Fresh","endpoints":["https://fresh.lab"]}`), http.StatusCreated, nil)
	a.expect(a.call("GET", "/api/v1/providers/fresh/sync-status", ""), http.StatusNotFound, nil)
	a.expect(a.call("GET", "/api/v1/providers/ghost/sync-status", ""), http.StatusNotFound, nil)
}

func TestCapacityTotals(t *testing.T) {
	a := newInventoryAPI(t)
	var c gen.Capacity
	a.expect(a.call("GET", "/api/v1/capacity", ""), http.StatusOK, &c)
	want := gen.VMCapacity{Total: 4, Vcpus: 8, MemoryMiB: 0,
		ByStatus: []gen.CountByKey{{Key: "running", Count: 4}},
		ByArch:   []gen.CountByKey{{Key: "arm64", Count: 4}}}
	if !reflect.DeepEqual(c.Vms, want) {
		t.Fatalf("vms = %+v, want %+v", c.Vms, want)
	}
	if c.Hypervisors == nil || c.Hypervisors.Total != 1 || c.Hypervisors.ByArch[0] != (gen.CountByKey{Key: "arm64", Count: 1}) {
		t.Fatalf("hypervisors = %+v", c.Hypervisors)
	}

	a.expect(a.call("GET", "/api/v1/capacity?providerId=os-jkt", ""), http.StatusOK, &c)
	if c.Vms.Total != 1 || c.Hypervisors == nil || c.Hypervisors.Total != 0 {
		t.Fatalf("os-jkt capacity = %+v", c)
	}
	c = gen.Capacity{}
	a.expect(a.call("GET", "/api/v1/capacity?projectId=payment", ""), http.StatusOK, &c)
	if c.Vms.Total != 2 || c.Hypervisors != nil {
		t.Fatalf("payment capacity = %+v", c)
	}

	// Orphaned VMs are not counted.
	if _, err := a.st.ApplySnapshot(t.Context(), store.Snapshot{ProviderID: "os-jkt", ObservedAt: syncedAt.Add(time.Minute)}, 1); err != nil {
		t.Fatal(err)
	}
	a.expect(a.call("GET", "/api/v1/capacity?providerId=os-jkt", ""), http.StatusOK, &c)
	if c.Vms.Total != 0 || len(c.Vms.ByArch) != 0 {
		t.Fatalf("capacity after orphaning = %+v", c.Vms)
	}
}

func TestRefusedListsAreVisibleToTheirProvidersOnly(t *testing.T) {
	a := newInventoryAPI(t)
	refused := store.Snapshot{ProviderID: "os-jkt", ObservedAt: syncedAt.Add(time.Minute),
		Resources: []store.ObservedResource{{Kind: store.KindHypervisor, ExternalID: "hv", Name: "hv", Status: "up"}},
		Denied:    []store.DeniedList{store.DeniedList(store.KindVM), store.DeniedHypervisorCapacity}}
	if _, err := a.st.ApplySnapshot(t.Context(), refused, 1); err != nil {
		t.Fatal(err)
	}
	capacity := func(query string) gen.Capacity {
		t.Helper()
		var c gen.Capacity
		a.expect(a.call("GET", "/api/v1/capacity"+query, ""), http.StatusOK, &c)
		return c
	}

	var st gen.SyncStatus
	a.expect(a.call("GET", "/api/v1/providers/os-jkt/sync-status", ""), http.StatusOK, &st)
	if st.Status != gen.Degraded || !reflect.DeepEqual(st.DeniedLists, []gen.DeniedList{"vm", "hypervisor_capacity"}) {
		t.Errorf("sync status = %+v", st)
	}
	c := capacity("?providerId=os-jkt")
	if h := c.Hypervisors; c.Vms.Total != 1 || !c.Vms.Incomplete || !h.Incomplete || h.Total != 1 || h.Vcpus != nil || h.MemoryMiBUsed != nil {
		t.Errorf("capacity with refused lists = %+v / %+v", c.Vms, h)
	}
	if c := capacity("?providerId=pve-lab"); c.Vms.Incomplete || c.Hypervisors.Incomplete {
		t.Errorf("capacity of the other provider = %+v / %+v", c.Vms, c.Hypervisors)
	}

	for _, tc := range []struct {
		user, query string
		binding     auth.RoleBinding
		want        bool
	}{
		{"viewer", "", auth.RoleBinding{Role: auth.RoleViewer}, true},
		{"payment", "", auth.RoleBinding{Role: auth.RoleViewer, ProjectID: "payment"}, true},
		{"os", "", auth.RoleBinding{Role: auth.RoleViewer, ProviderID: "os-jkt"}, true},
		// search is not mapped to os-jkt, and must not learn who is.
		{"search", "", auth.RoleBinding{Role: auth.RoleViewer, ProjectID: "search"}, false},
		{"search2", "?projectId=payment", auth.RoleBinding{Role: auth.RoleViewer, ProjectID: "search"}, false},
		{"pve", "?providerId=os-jkt", auth.RoleBinding{Role: auth.RoleViewer, ProviderID: "pve-lab"}, false},
	} {
		a.loginAs(t, tc.user, tc.binding)
		if got := capacity(tc.query).Vms.Incomplete; got != tc.want {
			t.Errorf("%s%s: incomplete = %t, want %t", tc.user, tc.query, got, tc.want)
		}
	}
}

func TestResourcesSiteAndArchFilters(t *testing.T) {
	a := newInventoryAPI(t)
	a.expect(a.call("POST", "/api/v1/sites", `{"id":"site-b","name":"Site B"}`), http.StatusCreated, nil)
	a.expect(a.call("POST", "/api/v1/providers", `{"id":"edge","type":"fake","name":"Edge","siteId":"site-b","endpoints":["https://edge.example.com"]}`), http.StatusCreated, nil)
	snap := store.Snapshot{ProviderID: "edge", ObservedAt: syncedAt, Resources: []store.ObservedResource{
		{Kind: store.KindVM, ExternalID: "e1", Name: "e1", Arch: "amd64", Status: "running", Spec: map[string]any{"vcpus": 1}},
		{Kind: store.KindHypervisor, ExternalID: "ehv", Name: "edge-hv", Arch: "amd64", Status: "up", Spec: map[string]any{"vcpus": 16}},
	}}
	if _, err := a.st.ApplySnapshot(t.Context(), snap, 3); err != nil {
		t.Fatal(err)
	}

	if got := strings.Join(a.resourceIDs(t, "kind=vm&siteId=site-b"), " "); got != "e1" {
		t.Fatalf("site filter = %q", got)
	}
	if got := strings.Join(a.resourceIDs(t, "kind=vm&arch=amd64"), " "); got != "e1" {
		t.Fatalf("arch filter = %q", got)
	}
	if got := strings.Join(a.resourceIDs(t, "kind=vm&siteId=unknown-site"), " "); got != "" {
		t.Fatalf("unknown site = %q", got)
	}
	a.expect(a.call("GET", "/api/v1/resources?kind=vm&arch=sparc", ""), http.StatusBadRequest, nil)

	var c gen.Capacity
	a.expect(a.call("GET", "/api/v1/capacity?siteId=site-b", ""), http.StatusOK, &c)
	if c.Vms.Total != 1 || c.Hypervisors == nil || c.Hypervisors.Total != 1 || c.Hypervisors.Vcpus == nil || *c.Hypervisors.Vcpus != 16 {
		t.Fatalf("site capacity = %+v / %+v", c.Vms, c.Hypervisors)
	}
}

func TestGetResourceWithHistoryAndVisibility(t *testing.T) {
	a := newInventoryAPI(t)
	// A second sync renames p1, and a third drops u1 until it is orphaned.
	next := store.Snapshot{ProviderID: "pve-lab", ObservedAt: syncedAt.Add(time.Minute), Resources: []store.ObservedResource{
		{Kind: store.KindVM, ExternalID: "p1", Name: "p1-renamed", ExternalScope: "pool:payment", Arch: "arm64", Status: "running"},
		{Kind: store.KindVM, ExternalID: "s1", Name: "s1", ExternalScope: "pool:search", Arch: "arm64", Status: "running",
			Spec: map[string]any{"vcpus": 2, "ipAddresses": []string{"10.0.0.1"}}},
	}}
	if _, err := a.st.ApplySnapshot(t.Context(), next, 1); err != nil {
		t.Fatal(err)
	}

	var d gen.ResourceDetail
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/p1", ""), http.StatusOK, &d)
	if d.Resource.Name != "p1-renamed" || d.Resource.ProjectId == nil || *d.Resource.ProjectId != "payment" {
		t.Fatalf("resource = %+v", d.Resource)
	}
	if len(d.Changes) != 2 || d.Changes[0].Change != gen.Updated || d.Changes[1].Change != gen.Created ||
		d.Changes[0].ProjectId == nil || *d.Changes[0].ProjectId != "payment" {
		t.Fatalf("changes = %+v, want updated then created", d.Changes)
	}

	// Orphaned resources stay reachable for admins and operators.
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/u1", ""), http.StatusOK, &d)
	if d.Resource.OrphanedAt == nil || d.Changes[0].Change != gen.Orphaned {
		t.Fatalf("orphaned resource = %+v, changes %+v", d.Resource, d.Changes)
	}
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/ghost", ""), http.StatusNotFound, nil)
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/router/p1", ""), http.StatusBadRequest, nil)

	// A project viewer sees their project's VM; others are indistinguishable
	// from missing ones.
	a.loginAs(t, "payviewer", auth.RoleBinding{Role: auth.RoleViewer, ProjectID: "payment"})
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/p1", ""), http.StatusOK, nil)
	var p404 gen.Problem
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/s1", ""), http.StatusNotFound, &p404)
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/hypervisor/hv1", ""), http.StatusNotFound, nil)
	var ghost gen.Problem
	a.expect(a.call("GET", "/api/v1/resources/pve-lab/vm/ghost", ""), http.StatusNotFound, &ghost)
	if *p404.Detail != *ghost.Detail {
		t.Fatalf("hidden and missing resources differ: %q vs %q", *p404.Detail, *ghost.Detail)
	}
}

func TestResourcesSearchStatusOver50AndRBAC(t *testing.T) {
	a := newInventoryAPI(t)
	a.expect(a.call("POST", "/api/v1/sites", `{"id":"site-a","name":"Site A"}`), http.StatusCreated, nil)
	a.expect(a.call("PATCH", "/api/v1/providers/pve-lab", `{"siteId":"site-a"}`), http.StatusOK, nil)

	const vm51ID = "zz550e84-e29b-41d4-a716-446655440051"
	rs := make([]store.ObservedResource, 0, 54)
	for i := 1; i <= 54; i++ {
		id := fmt.Sprintf("vm-%02d", i)
		name := fmt.Sprintf("node-%02d", i)
		scope := "pool:payment"
		status := "running"
		arch := "amd64"
		ipList := []string{fmt.Sprintf("10.20.0.%d", i)}
		if i == 51 {
			id = vm51ID
			name = "Edge-Pay-51"
			status = "error"
			arch = "arm64"
			ipList = []string{"10.20.0.51", "192.168.20.51"}
		} else if i == 52 {
			scope = "pool:search"
			name = "Hidden-Search-52"
			status = "error"
			ipList = []string{"10.20.0.52", "192.168.20.52"}
		} else if i%10 == 0 {
			status = "unknown"
		}
		rs = append(rs, store.ObservedResource{
			Kind: store.KindVM, ExternalID: id, Name: name, ExternalScope: scope, Arch: arch, Status: status,
			Spec: map[string]any{"vcpus": 2, "ipAddresses": ipList},
		})
	}
	if _, err := a.st.ApplySnapshot(t.Context(), store.Snapshot{ProviderID: "pve-lab", ObservedAt: syncedAt.Add(time.Minute), Resources: rs}, 3); err != nil {
		t.Fatal(err)
	}

	// Unfiltered page 1 (limit=50) does not reach VM #51 on pve-lab.
	var page1 gen.ResourceList
	a.expect(a.call("GET", "/api/v1/resources?kind=vm&providerId=pve-lab&limit=50", ""), http.StatusOK, &page1)
	if len(page1.Items) != 50 || page1.NextCursor == nil {
		t.Fatalf("page1 len=%d nextCursor=%v, want 50 with nextCursor", len(page1.Items), page1.NextCursor)
	}
	for _, item := range page1.Items {
		if item.ExternalId == vm51ID {
			t.Fatalf("VM #51 should not be on unfiltered page 1")
		}
	}

	// Searching finds VM #51 across the full authorized inventory before pagination.
	for _, q := range []string{"edge-pay-51", vm51ID, "192.168.20.51"} {
		got := a.resourceIDs(t, "kind=vm&limit=50&q="+url.QueryEscape(q))
		if !slices.Equal(got, []string{vm51ID}) {
			t.Fatalf("q=%q got %v, want [%s]", q, got, vm51ID)
		}
	}

	// Combined filters: site + project + provider + arch + status + q.
	if got := a.resourceIDs(t, "kind=vm&siteId=site-a&projectId=payment&providerId=pve-lab&arch=arm64&status=error&q=edge-pay"); !slices.Equal(got, []string{vm51ID}) {
		t.Fatalf("combined filter got %v, want [%s]", got, vm51ID)
	}
	if got := a.resourceIDs(t, "kind=vm&status=unknown"); len(got) != 5 {
		t.Fatalf("status=unknown got %d items (%v), want 5", len(got), got)
	}

	// Input validation.
	tooLong := strings.Repeat("a", 256)
	for _, query := range []string{
		"kind=vm&status=bogus",
		"kind=vm&q=" + tooLong,
		"kind=vm&q=" + url.QueryEscape(strings.Repeat("\U0001F680", 256)),
		"kind=vm&q=bad%00query",
	} {
		a.expect(a.call("GET", "/api/v1/resources?"+query, ""), http.StatusBadRequest, nil)
	}
	// Supplementary Unicode code points (128, 129, 255) are allowed (UTF-8 runes <= 255).
	for _, count := range []int{128, 129, 255} {
		a.expect(a.call("GET", "/api/v1/resources?kind=vm&q="+url.QueryEscape(strings.Repeat("\U0001F680", count)), ""), http.StatusOK, nil)
	}
	// Whitespace-only q is treated as no search filter.
	var wsPage gen.ResourceList
	a.expect(a.call("GET", "/api/v1/resources?kind=vm&providerId=pve-lab&limit=50&q=%20%20", ""), http.StatusOK, &wsPage)
	if len(wsPage.Items) != 50 {
		t.Fatalf("whitespace q returned %d items, want 50", len(wsPage.Items))
	}

	// Deterministic pagination with status filter (limit=2).
	var errorKeys []string
	query := "kind=vm&status=error&limit=2"
	for pages := 0; pages < 10; pages++ {
		var list gen.ResourceList
		a.expect(a.call("GET", "/api/v1/resources?"+query, ""), http.StatusOK, &list)
		for _, r := range list.Items {
			errorKeys = append(errorKeys, r.ProviderId+"/"+r.ExternalId)
		}
		if list.NextCursor == nil {
			break
		}
		query = "kind=vm&status=error&limit=2&cursor=" + url.QueryEscape(*list.NextCursor)
	}
	wantErrors := []string{"pve-lab/vm-52", "pve-lab/" + vm51ID}
	if !slices.Equal(errorKeys, wantErrors) {
		t.Fatalf("paged error VMs = %v, want %v", errorKeys, wantErrors)
	}

	// Cross-scope RBAC: payment viewer cannot locate search VM #52 by name, external ID, or secondary IP.
	a.loginAs(t, "payonly", auth.RoleBinding{Role: auth.RoleViewer, ProjectID: "payment"})
	for _, q := range []string{"Hidden-Search-52", "vm-52", "192.168.20.52"} {
		if got := a.resourceIDs(t, "kind=vm&status=error&q="+url.QueryEscape(q)); len(got) != 0 {
			t.Fatalf("cross-scope RBAC leak for q=%q: %v", q, got)
		}
	}
	if got := a.resourceIDs(t, "kind=vm&status=error"); !slices.Equal(got, []string{vm51ID}) {
		t.Fatalf("payment viewer error VMs = %v, want [%s]", got, vm51ID)
	}
}

// The q limit counts Unicode code points, not bytes or UTF-16 units.
func TestSearchLengthBoundaryOverHTTP(t *testing.T) {
	a := newSettingsAPI(t)
	srv := httptest.NewServer(a.h)
	defer srv.Close()
	for name, char := range map[string]string{"ascii": "a", "two-byte": "\u00e9", "supplementary": "\U0001F680"} {
		for _, tc := range []struct{ count, status int }{
			{255, http.StatusOK},
			{256, http.StatusBadRequest},
		} {
			t.Run(fmt.Sprintf("%s/%d", name, tc.count), func(t *testing.T) {
				q := url.Values{"kind": {"vm"}, "q": {strings.Repeat(char, tc.count)}}
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/v1/resources?"+q.Encode(), nil)
				if err != nil {
					t.Fatal(err)
				}
				req.AddCookie(a.cookie)
				res, err := srv.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = res.Body.Close() }()
				if res.StatusCode != tc.status {
					t.Fatalf("status = %d, want %d", res.StatusCode, tc.status)
				}
			})
		}
	}
}
