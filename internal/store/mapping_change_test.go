package store_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
)

// mappedVMs is an inventory whose VMs every mapping rule can reach. The VM
// list is refused after the first sync.
func mappedVMs(t *testing.T) *store.Store {
	t.Helper()
	st := inventoryStore(t)
	ctx := context.Background()
	for _, p := range []string{"payment", "search"} {
		if _, err := st.CreateProject(ctx, model.Project{ID: p, Name: p}); err != nil {
			t.Fatal(err)
		}
	}
	scoped, tagged, named := vm("scoped", "a", "pool:pay", 1), vm("tagged", "b", "", 1), vm("named", "pay-1", "", 1)
	tagged.Spec["tags"] = map[string]string{"pay": ""}
	vol := store.ObservedResource{Kind: store.KindVolume, ExternalID: "disk", Name: "disk", ExternalScope: "pool:pay"}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, scoped, tagged, named, vol, vm("gone", "c", "pool:pay", 1), vm("leased", "d", "pool:pay", 1)), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplySnapshot(ctx, snapshot(t0.Add(time.Second), scoped, tagged, named, vol, vm("leased", "d", "pool:pay", 1)), 1); err != nil {
		t.Fatal(err)
	}
	if err := st.SetResourceLease(ctx, "pve-lab", store.KindVM, "leased", "wf-1"); err != nil {
		t.Fatal(err)
	}
	refuseVMs(t, st, time.Minute, vol)
	return st
}

func refuseVMs(t *testing.T, st *store.Store, after time.Duration, rs ...store.ObservedResource) store.SyncResult {
	t.Helper()
	snap := snapshot(t0.Add(after), rs...)
	snap.Denied = []store.DeniedList{store.DeniedList(store.KindVM)}
	res, err := st.ApplySnapshot(context.Background(), snap, 1)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func visibleVMs(t *testing.T, st *store.Store, project string) string {
	t.Helper()
	rs, err := st.ListResources(context.Background(), store.ResourceFilter{Kind: store.KindVM, IncludeOrphaned: true,
		Visibility: store.Visibility{Grants: []store.Grant{{ProjectID: project}}}})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.ExternalID
	}
	return strings.Join(ids, " ")
}

func TestMappingChangesApplyToStoredResources(t *testing.T) {
	ctx := context.Background()
	for scope, want := range map[string]string{
		"pool:pay":   "gone leased scoped",
		"tag:pay":    "tagged",
		"name:pay-*": "named",
	} {
		t.Run(scope, func(t *testing.T) {
			st := mappedVMs(t)
			check := func(step, payment, search string) {
				t.Helper()
				if got := visibleVMs(t, st, "payment"); got != payment {
					t.Errorf("%s: payment sees %q, want %q", step, got, payment)
				}
				if got := visibleVMs(t, st, "search"); got != search {
					t.Errorf("%s: search sees %q, want %q", step, got, search)
				}
			}
			first, _, _ := strings.Cut(want, " ")
			before := len(changes(t, st, first))

			m, err := st.CreateProjectMapping(ctx, model.ProjectMapping{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: scope})
			if err != nil {
				t.Fatal(err)
			}
			check("mapped", want, "")
			if _, err := st.UpdateProjectMapping(ctx, "payment", m.ID, "pve-lab", "pool:elsewhere"); err != nil {
				t.Fatal(err)
			}
			check("moved away", "", "")
			if _, err := st.UpdateProjectMapping(ctx, "payment", m.ID, "pve-lab", scope); err != nil {
				t.Fatal(err)
			}
			check("moved back", want, "")
			if err := st.DeleteProjectMapping(ctx, "payment", m.ID); err != nil {
				t.Fatal(err)
			}
			check("removed", "", "")
			if _, err := st.CreateProjectMapping(ctx, model.ProjectMapping{ProjectID: "search", ProviderID: "pve-lab", ExternalScope: scope}); err != nil {
				t.Fatal(err)
			}
			check("mapped to another project", "", want)
			if got := changes(t, st, first); len(got) != before+5 || got[len(got)-1] != "updated" {
				t.Errorf("history of %s = %v, want one entry per ownership change", first, got)
			}

			// The stored hash matches, so the next full listing changes nothing.
			if got := changes(t, st, first); scope == "tag:pay" {
				tagged := vm("tagged", "b", "", 1)
				tagged.Spec["tags"] = map[string]string{"pay": ""}
				if r, err := st.ApplySnapshot(ctx, snapshot(t0.Add(time.Hour), tagged), 5); err != nil || r.Unchanged != 1 {
					t.Errorf("sync after the change = %+v, %v", r, err)
				}
				if after := changes(t, st, first); !slices.Equal(after, got) {
					t.Errorf("history grew from %v to %v", got, after)
				}
			}
		})
	}
}

func TestMappingMovedToAnotherProvider(t *testing.T) {
	ctx := context.Background()
	st := mappedVMs(t)
	if _, err := st.CreateProvider(ctx, model.Provider{ID: "other", Type: "fake", Name: "o", Endpoints: []string{"https://o.example.com"}, Fingerprint: "o"}); err != nil {
		t.Fatal(err)
	}
	snap := snapshot(t0, vm("there", "x", "pool:pay", 1))
	snap.ProviderID = "other"
	if _, err := st.ApplySnapshot(ctx, snap, 1); err != nil {
		t.Fatal(err)
	}
	m, err := st.CreateProjectMapping(ctx, model.ProjectMapping{ProjectID: "payment", ProviderID: "pve-lab", ExternalScope: "pool:pay"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateProjectMapping(ctx, "payment", m.ID, "other", "pool:pay"); err != nil {
		t.Fatal(err)
	}
	if got := visibleVMs(t, st, "payment"); got != "there" {
		t.Errorf("payment sees %q, want only the new provider's VM", got)
	}
}

// Rows can hold an owner the mappings no longer give, for example when an
// older version changed the mapping.
func TestRefusedSyncCorrectsOwnership(t *testing.T) {
	ctx := context.Background()
	st := mappedVMs(t)
	if err := st.ExecForTest(ctx, `UPDATE resources SET project_id = 'payment' WHERE external_id IN ('tagged', 'gone', 'leased')`); err != nil {
		t.Fatal(err)
	}
	refuseVMs(t, st, 2*time.Minute)
	if got := visibleVMs(t, st, "payment"); got != "" {
		t.Errorf("payment still sees %q without a mapping", got)
	}
}
