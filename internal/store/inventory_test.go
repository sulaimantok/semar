package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
	"github.com/sulaimantok/semar/internal/store/storetest"
)

var t0 = time.Date(2026, 10, 14, 8, 0, 0, 0, time.UTC)

func vm(id, name, scope string, vcpus int) store.ObservedResource {
	return store.ObservedResource{Kind: store.KindVM, ExternalID: id, Name: name, ExternalScope: scope,
		Arch: "amd64", Status: "running", Spec: map[string]any{"vcpus": vcpus}}
}

func snapshot(at time.Time, rs ...store.ObservedResource) store.Snapshot {
	return store.Snapshot{ProviderID: "pve-lab", ObservedAt: at, Resources: rs}
}

func inventoryStore(t *testing.T) *store.Store {
	t.Helper()
	st := storetest.New(t)
	mustCreate(t, st, provider("pve-lab", "fp-pve"))
	return st
}

func listVMs(t *testing.T, st *store.Store, f store.ResourceFilter) []store.Resource {
	t.Helper()
	f.Kind = store.KindVM
	if !f.Visibility.AllAssigned && len(f.Visibility.Grants) == 0 {
		f.Visibility.All = true
	}
	rs, err := st.ListResources(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func changes(t *testing.T, st *store.Store, id string) []string {
	t.Helper()
	cs, err := st.ListResourceChanges(context.Background(), "pve-lab", store.KindVM, id)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Change)
	}
	return out
}

func TestApplySnapshotCreatesUpdatesAndRecordsHistory(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()

	res, err := st.ApplySnapshot(ctx, snapshot(t0, vm("100", "web", "", 2), vm("101", "db", "", 4)), 3)
	if err != nil || res.Created != 2 {
		t.Fatalf("first sync = %+v, %v", res, err)
	}
	res, err = st.ApplySnapshot(ctx, snapshot(t0.Add(time.Minute), vm("100", "web", "", 2), vm("101", "db", "", 8)), 3)
	if err != nil || res.Unchanged != 1 || res.Updated != 1 {
		t.Fatalf("second sync = %+v, %v", res, err)
	}
	if got := changes(t, st, "101"); len(got) != 2 || got[1] != "updated" {
		t.Fatalf("history of 101 = %v", got)
	}
	if got := changes(t, st, "100"); len(got) != 1 {
		t.Fatalf("unchanged resource got history entries: %v", got)
	}
	vms := listVMs(t, st, store.ResourceFilter{})
	if len(vms) != 2 || vms[1].Spec["vcpus"].(float64) != 8 || !vms[1].ObservedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("cached VMs = %+v", vms)
	}
	status, err := st.GetSyncStatus(ctx, "pve-lab")
	if err != nil || status.Status != store.SyncHealthy || !status.LastObservedAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("sync status = %+v, %v", status, err)
	}
}

func TestApplySnapshotRejectsStaleSnapshots(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, vm("100", "new", "", 2)), 3); err != nil {
		t.Fatal(err)
	}
	// A retried activity finishing late must not overwrite newer data.
	for _, at := range []time.Time{t0, t0.Add(-time.Minute)} {
		if _, err := st.ApplySnapshot(ctx, snapshot(at, vm("100", "old", "", 1)), 3); !errors.Is(err, store.ErrStaleSnapshot) {
			t.Fatalf("snapshot at %s: %v, want ErrStaleSnapshot", at, err)
		}
	}
	if vms := listVMs(t, st, store.ResourceFilter{}); vms[0].Name != "new" {
		t.Fatalf("stale snapshot overwrote data: %+v", vms[0])
	}
}

func TestApplySnapshotOrphansAfterRepeatedMissesAndRestores(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	at := t0
	apply := func(rs ...store.ObservedResource) store.SyncResult {
		t.Helper()
		at = at.Add(time.Minute)
		res, err := st.ApplySnapshot(ctx, snapshot(at, rs...), 3)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	apply(vm("100", "web", "", 2), vm("101", "db", "", 4))
	if r := apply(vm("100", "web", "", 2)); r.Missed != 1 || r.Orphaned != 0 {
		t.Fatalf("1st miss = %+v", r)
	}
	apply(vm("100", "web", "", 2))
	if r := apply(vm("100", "web", "", 2)); r.Orphaned != 1 {
		t.Fatalf("3rd miss = %+v, want orphaned", r)
	}
	if vms := listVMs(t, st, store.ResourceFilter{}); len(vms) != 1 {
		t.Fatalf("orphaned VM still listed: %+v", vms)
	}
	if vms := listVMs(t, st, store.ResourceFilter{IncludeOrphaned: true}); len(vms) != 2 || vms[1].OrphanedAt == nil {
		t.Fatalf("orphaned VM not kept: %+v", vms)
	}
	if r := apply(vm("100", "web", "", 2), vm("101", "db", "", 4)); r.Restored != 1 {
		t.Fatalf("reappearing VM = %+v, want restored", r)
	}
	if got := changes(t, st, "101"); len(got) != 3 || got[1] != "orphaned" || got[2] != "restored" {
		t.Fatalf("history of 101 = %v", got)
	}
}

func TestApplySnapshotDerivesProjectsFromMappings(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	if _, err := st.CreateProject(ctx, model.Project{ID: "payment", Name: "Payment"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, vm("100", "web", "pool:payment", 2), vm("101", "x", "pool:other", 2)), 3); err != nil {
		t.Fatal(err)
	}
	if vms := listVMs(t, st, store.ResourceFilter{}); vms[0].ProjectID != "" {
		t.Fatalf("project assigned before mapping: %+v", vms[0])
	}
	if _, err := st.CreateProjectMapping(ctx, model.ProjectMapping{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: "pool:payment"}); err != nil {
		t.Fatal(err)
	}
	res, err := st.ApplySnapshot(ctx, snapshot(t0.Add(time.Minute), vm("100", "web", "pool:payment", 2), vm("101", "x", "pool:other", 2)), 3)
	if err != nil || res.Unchanged != 2 {
		t.Fatalf("sync after mapping = %+v, %v (the mapping itself changed the owner)", res, err)
	}
	if got := changes(t, st, "100"); len(got) != 2 || got[1] != "updated" {
		t.Fatalf("history of 100 = %v, want the ownership change", got)
	}
	payment := listVMs(t, st, store.ResourceFilter{ProjectIDs: []string{"payment"}})
	if len(payment) != 1 || payment[0].ExternalID != "100" {
		t.Fatalf("payment VMs = %+v", payment)
	}
	if none := listVMs(t, st, store.ResourceFilter{ProjectIDs: []string{}}); len(none) != 0 {
		t.Fatalf("empty project scope returned %d VMs, want none", len(none))
	}
}

func TestApplySnapshotRespectsLeases(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, vm("100", "web", "", 2)), 1); err != nil {
		t.Fatal(err)
	}
	if err := st.SetResourceLease(ctx, "pve-lab", store.KindVM, "100", "wf-resize-1"); err != nil {
		t.Fatal(err)
	}
	// Neither a changed spec nor its absence may touch a leased resource.
	if r, err := st.ApplySnapshot(ctx, snapshot(t0.Add(time.Minute), vm("100", "web", "", 16)), 1); err != nil || r.Leased != 1 {
		t.Fatalf("leased update = %+v, %v", r, err)
	}
	if r, err := st.ApplySnapshot(ctx, snapshot(t0.Add(2*time.Minute)), 1); err != nil || r.Orphaned != 0 {
		t.Fatalf("leased miss = %+v, %v", r, err)
	}
	if vms := listVMs(t, st, store.ResourceFilter{}); len(vms) != 1 || vms[0].Spec["vcpus"].(float64) != 2 {
		t.Fatalf("leased VM was modified: %+v", vms)
	}
	if err := st.SetResourceLease(ctx, "pve-lab", store.KindVM, "100", ""); err != nil {
		t.Fatal(err)
	}
	if r, _ := st.ApplySnapshot(ctx, snapshot(t0.Add(3*time.Minute), vm("100", "web", "", 16)), 1); r.Updated != 1 {
		t.Fatalf("after lease release = %+v", r)
	}
}

func TestApplySnapshotValidation(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	cases := map[string]store.Snapshot{
		"duplicate":   snapshot(t0, vm("1", "a", "", 1), vm("1", "b", "", 1)),
		"bad kind":    snapshot(t0, store.ObservedResource{Kind: "router", ExternalID: "1"}),
		"empty id":    snapshot(t0, store.ObservedResource{Kind: store.KindVM}),
		"no observed": {ProviderID: "pve-lab"},
	}
	for name, snap := range cases {
		if _, err := st.ApplySnapshot(ctx, snap, 3); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{ProviderID: "ghost", ObservedAt: t0}, 3); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown provider: %v, want ErrNotFound", err)
	}
}

func TestSyncFailuresDegradeThenUnreachable(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	for i, want := range []store.SyncHealth{store.SyncDegraded, store.SyncDegraded, store.SyncUnreachable} {
		got, err := st.RecordSyncFailure(ctx, "pve-lab", time.Time{}, "dial tcp: timeout")
		if err != nil || got != want {
			t.Fatalf("failure %d = %s, %v; want %s", i+1, got, err, want)
		}
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0), 3); err != nil {
		t.Fatal(err)
	}
	s, err := st.GetSyncStatus(ctx, "pve-lab")
	if err != nil || s.Status != store.SyncHealthy || s.ConsecutiveFailures != 0 || s.LastError != "" {
		t.Fatalf("after recovery = %+v, %v", s, err)
	}
}

func TestListResourcesPaginates(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	var rs []store.ObservedResource
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		rs = append(rs, vm(id, id, "", 1))
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, rs...), 3); err != nil {
		t.Fatal(err)
	}
	var got []string
	after := ""
	for {
		page := listVMs(t, st, store.ResourceFilter{Limit: 2, AfterProvider: "pve-lab", AfterExternalID: after})
		if len(page) == 0 {
			break
		}
		for _, r := range page {
			got = append(got, r.ExternalID)
		}
		after = page[len(page)-1].ExternalID
	}
	if len(got) != 5 || got[0] != "a" || got[4] != "e" {
		t.Fatalf("paged IDs = %v", got)
	}
}

func TestDeletedProviderCannotSync(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	if err := st.DeleteProvider(ctx, "pve-lab"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, vm("1", "a", "", 1)), 3); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("sync of deleted provider: %v, want ErrNotFound", err)
	}
}

func TestListResourcesEnforcesVisibility(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	mustCreate(t, st, provider("os-jkt", "fp-os"))
	for _, p := range []string{"payment", "search"} {
		if _, err := st.CreateProject(ctx, model.Project{ID: p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []model.ProjectMapping{
		{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: "pool:payment"},
		{ProjectID: "search", ProviderID: "pve-lab", ExternalScope: "pool:search"},
		{ProjectID: "payment", ProviderID: "os-jkt", ExternalScope: "proj-pay"},
	} {
		if _, err := st.CreateProjectMapping(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, vm("p1", "pay", "pool:payment", 1), vm("s1", "search", "pool:search", 1), vm("u1", "unassigned", "", 1)), 3); err != nil {
		t.Fatal(err)
	}
	osSnap := store.Snapshot{ProviderID: "os-jkt", ObservedAt: t0, Resources: []store.ObservedResource{vm("p2", "pay-os", "proj-pay", 1)}}
	if _, err := st.ApplySnapshot(ctx, osSnap, 3); err != nil {
		t.Fatal(err)
	}

	ids := func(v store.Visibility) []string {
		t.Helper()
		rs, err := st.ListResources(ctx, store.ResourceFilter{Kind: store.KindVM, Visibility: v})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, r := range rs {
			out = append(out, r.ExternalID)
		}
		return out
	}
	cases := map[string]struct {
		v    store.Visibility
		want string
	}{
		"nothing":               {store.Visibility{}, ""},
		"admin sees all":        {store.Visibility{All: true}, "p2 p1 s1 u1"},
		"viewer: assigned only": {store.Visibility{AllAssigned: true}, "p2 p1 s1"},
		"project grant":         {store.Visibility{Grants: []store.Grant{{ProjectID: "payment"}}}, "p2 p1"},
		"provider grant":        {store.Visibility{Grants: []store.Grant{{ProviderID: "pve-lab"}}}, "p1 s1"},
		"project in provider":   {store.Visibility{Grants: []store.Grant{{ProjectID: "payment", ProviderID: "os-jkt"}}}, "p2"},
		"two grants":            {store.Visibility{Grants: []store.Grant{{ProjectID: "search"}, {ProjectID: "payment", ProviderID: "os-jkt"}}}, "p2 s1"},
	}
	for name, c := range cases {
		if got := strings.Join(ids(c.v), " "); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestSnapshotAppliesTagAndNameRules(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	mustCreate(t, st, provider("pve-lab", "fp-rules"))
	for _, p := range []string{"payment", "web"} {
		if _, err := st.CreateProject(ctx, projectModel(p)); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []model.ProjectMapping{
		{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: "tag:payment"},
		{ProjectID: "web", ProviderID: "pve-lab", ExternalScope: "name:web-*"},
	} {
		if _, err := st.CreateProjectMapping(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.CreateProjectMapping(ctx, model.ProjectMapping{ProjectID: "web", ProviderID: "pve-lab", ExternalScope: "name:[x"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("malformed pattern accepted: %v", err)
	}
	snap := store.Snapshot{ProviderID: "pve-lab", ObservedAt: time.Now(), Resources: []store.ObservedResource{
		{Kind: store.KindVM, ExternalID: "100", Name: "db-1", Spec: map[string]any{"tags": map[string]string{"payment": ""}}},
		{Kind: store.KindVM, ExternalID: "101", Name: "web-1"},
		{Kind: store.KindVM, ExternalID: "102", Name: "misc"},
	}}
	if _, err := st.ApplySnapshot(ctx, snap, 3); err != nil {
		t.Fatal(err)
	}
	rs, err := st.ListResources(ctx, store.ResourceFilter{Kind: store.KindVM, Visibility: store.Visibility{All: true}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rs {
		got[r.ExternalID] = r.ProjectID
	}
	if got["100"] != "payment" || got["101"] != "web" || got["102"] != "" {
		t.Fatalf("projects = %v", got)
	}
}

func TestListResourcesSearchStatusAndPaginationOver50(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	mustCreate(t, st, provider("os-jkt", "fp-os-search"))
	for _, p := range []string{"payment", "search"} {
		if _, err := st.CreateProject(ctx, model.Project{ID: p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []model.ProjectMapping{
		{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: "pool:payment"},
		{ProjectID: "search", ProviderID: "pve-lab", ExternalScope: "pool:search"},
		{ProjectID: "payment", ProviderID: "os-jkt", ExternalScope: "proj-pay"},
	} {
		if _, err := st.CreateProjectMapping(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	const vm51ExternalID = "550e8400-e29b-41d4-a716-446655440051"
	var pveResources []store.ObservedResource
	for i := 1; i <= 54; i++ {
		id := fmt.Sprintf("0000-%02d", i)
		name := fmt.Sprintf("worker-%02d", i)
		scope := "pool:payment"
		status := "running"
		arch := "amd64"
		spec := map[string]any{"vcpus": 2, "ipAddresses": []string{fmt.Sprintf("10.50.0.%d", i)}}
		if i%5 == 0 {
			status = "error"
		}
		if i%7 == 0 {
			arch = "arm64"
		}
		if i == 51 {
			id = vm51ExternalID
			name = "Needle-Pay-51_prod%"
			status = "error"
			arch = "arm64"
			spec["ipAddresses"] = []string{"10.50.0.51", "192.168.50.51", "2001:db8::51"}
		}
		if i == 52 {
			// Malformed non-array ipAddresses must not break JSONB search.
			spec["ipAddresses"] = "not-an-array"
		}
		if i == 53 {
			scope = "pool:search"
			name = "secret-search-53"
			spec["ipAddresses"] = []string{"10.99.0.53", "192.168.99.53"}
		}
		if i == 54 {
			scope = ""
			name = "unassigned-54"
			spec["ipAddresses"] = []string{"10.99.0.54"}
		}
		pveResources = append(pveResources, store.ObservedResource{
			Kind: store.KindVM, ExternalID: id, Name: name, ExternalScope: scope, Arch: arch, Status: status, Spec: spec,
		})
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, pveResources...), 3); err != nil {
		t.Fatal(err)
	}
	osSnap := store.Snapshot{
		ProviderID: "os-jkt", ObservedAt: t0,
		Resources: []store.ObservedResource{
			{
				Kind: store.KindVM, ExternalID: "os-vm-1", Name: "needle-os-error", ExternalScope: "proj-pay",
				Arch: "arm64", Status: "error", Spec: map[string]any{"vcpus": 4, "ipAddresses": []string{"172.16.0.10"}},
			},
		},
	}
	if _, err := st.ApplySnapshot(ctx, osSnap, 3); err != nil {
		t.Fatal(err)
	}

	// Page 1 (limit 50) must not contain VM #51 because it sorts past index 50.
	page1 := listVMs(t, st, store.ResourceFilter{ProviderID: "pve-lab", Limit: 50})
	if len(page1) != 50 {
		t.Fatalf("page1 len = %d, want 50", len(page1))
	}
	for _, r := range page1 {
		if r.ExternalID == vm51ExternalID {
			t.Fatalf("VM #51 unexpectedly appeared on unfiltered page 1")
		}
	}

	// Search runs before pagination for substring, full external ID, primary/secondary/IPv6 IP.
	for name, q := range map[string]string{
		"name substring case-insensitive": "NEEDLE-PAY-51",
		"literal wildcard chars":          "_prod%",
		"full external ID":                vm51ExternalID,
		"primary IP":                      "10.50.0.51",
		"secondary IP":                    "192.168.50.51",
		"IPv6 case-insensitive":           "2001:DB8::51",
	} {
		t.Run(name, func(t *testing.T) {
			got := listVMs(t, st, store.ResourceFilter{Search: q, Limit: 50})
			if len(got) != 1 || got[0].ExternalID != vm51ExternalID {
				t.Fatalf("search %q got %+v, want [%s]", q, got, vm51ExternalID)
			}
		})
	}

	// Partial external ID and partial/prefix IP must not match.
	for _, q := range []string{"550e8400-e29b", "192.168.50", "192.168.50.5", "not-an-array", "%%"} {
		if got := listVMs(t, st, store.ResourceFilter{Search: q, Limit: 50}); len(got) != 0 {
			t.Fatalf("search %q unexpectedly matched %d rows", q, len(got))
		}
	}

	// Combined filters: provider + arch + status + project + search.
	combined := listVMs(t, st, store.ResourceFilter{
		ProviderID: "pve-lab", ProjectIDs: []string{"payment"}, Arch: "arm64", Status: "error", Search: "needle",
	})
	if len(combined) != 1 || combined[0].ExternalID != vm51ExternalID {
		t.Fatalf("combined filter got %+v, want [%s]", combined, vm51ExternalID)
	}

	// RBAC: payment viewer cannot discover search or unassigned VMs via name, ID, or secondary IP.
	payVis := store.Visibility{Grants: []store.Grant{{ProjectID: "payment"}}}
	for _, q := range []string{"secret-search-53", "0000-53", "192.168.99.53", "unassigned-54", "0000-54", "10.99.0.54"} {
		got, err := st.ListResources(ctx, store.ResourceFilter{Kind: store.KindVM, Visibility: payVis, Search: q})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Fatalf("RBAC leak for payment viewer searching %q: %+v", q, got)
		}
	}

	// Deterministic pagination across all 55 VMs: no duplicates, no skipped items, sorted order.
	var paged []string
	var afterP, afterE string
	for {
		batch, err := st.ListResources(ctx, store.ResourceFilter{
			Kind: store.KindVM, Visibility: store.Visibility{All: true},
			AfterProvider: afterP, AfterExternalID: afterE, Limit: 7,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(batch) == 0 {
			break
		}
		for _, r := range batch {
			paged = append(paged, r.ProviderID+"/"+r.ExternalID)
		}
		last := batch[len(batch)-1]
		afterP, afterE = last.ProviderID, last.ExternalID
	}
	if len(paged) != 55 {
		t.Fatalf("paged count = %d, want 55", len(paged))
	}
	sorted := slices.Clone(paged)
	slices.Sort(sorted)
	compacted := slices.Compact(slices.Clone(paged))
	if !slices.Equal(paged, sorted) || len(compacted) != 55 {
		t.Fatalf("pagination not deterministic or has duplicates (unique=%d)", len(compacted))
	}
}
