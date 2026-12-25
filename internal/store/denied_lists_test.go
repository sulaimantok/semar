package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/store"
)

func TestDeniedListsKeepTheirResources(t *testing.T) {
	st := inventoryStore(t)
	ctx := context.Background()
	hv := store.ObservedResource{Kind: store.KindHypervisor, ExternalID: "hv", Name: "hv", Arch: "arm64", Status: "up",
		Spec: map[string]any{"vcpus": 32, "vcpusUsed": 4}}
	net := store.ObservedResource{Kind: store.KindNetwork, ExternalID: "net", Name: "net"}
	web := vm("web", "web", "", 2)
	web.Spec["hypervisorId"] = "hv"
	if _, err := st.ApplySnapshot(ctx, snapshot(t0, web, vm("gone", "gone", "", 1), hv, net), 1); err != nil {
		t.Fatal(err)
	}

	// Networks are refused, and with them what hv and web take from elsewhere.
	hvUnknown, webUnknown := hv, vm("web", "web", "", 2)
	hvUnknown.Spec, hvUnknown.UnknownSpec = map[string]any{}, []string{"vcpus", "vcpusUsed"}
	webUnknown.Arch, webUnknown.UnknownArch, webUnknown.UnknownSpec = "unknown", true, []string{"hypervisorId"}
	added := hvUnknown
	added.ExternalID = "hv-new"
	snap := snapshot(t0.Add(time.Minute), webUnknown, hvUnknown, added)
	snap.Denied = []store.DeniedList{store.DeniedList(store.KindNetwork), store.DeniedHypervisorCapacity}
	res, err := st.ApplySnapshot(ctx, snap, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := (store.SyncResult{Created: 1, Unchanged: 2, Orphaned: 1}); res != want {
		t.Errorf("sync = %+v, want %+v (only the missing VM is orphaned)", res, want)
	}
	all := store.Visibility{All: true}
	if r, err := st.GetResource(ctx, "pve-lab", store.KindNetwork, "net", all); err != nil || r.OrphanedAt != nil || !r.ObservedAt.Equal(t0) {
		t.Errorf("refused network = %+v, %v", r, err)
	}
	if r, err := st.GetResource(ctx, "pve-lab", store.KindVM, "web", all); err != nil || r.Arch != "amd64" || r.Spec["hypervisorId"] != "hv" {
		t.Errorf("VM lost what was known: %+v, %v", r, err)
	}
	if r, err := st.GetResource(ctx, "pve-lab", store.KindHypervisor, "hv-new", all); err != nil || len(r.Spec) != 0 {
		t.Errorf("new hypervisor without capacity = %+v, %v", r, err)
	}
	if got := changes(t, st, "web"); len(got) != 1 {
		t.Errorf("history of web = %v", got)
	}
	status, err := st.GetSyncStatus(ctx, "pve-lab")
	if err != nil || status.Status != store.SyncDegraded || status.ConsecutiveFailures != 0 || !slices.Equal(status.DeniedLists, snap.Denied) {
		t.Errorf("sync status = %+v, %v", status, err)
	}

	// With access back, missing networks count again.
	if _, err := st.ApplySnapshot(ctx, snapshot(t0.Add(2*time.Minute), web, hv), 1); err != nil {
		t.Fatal(err)
	}
	if r, err := st.GetResource(ctx, "pve-lab", store.KindNetwork, "net", all); err != nil || r.OrphanedAt == nil {
		t.Errorf("network after a full sync = %+v, %v", r, err)
	}
	status, err = st.GetSyncStatus(ctx, "pve-lab")
	if err != nil || status.Status != store.SyncHealthy || len(status.DeniedLists) != 0 {
		t.Errorf("sync status after a full sync = %+v, %v", status, err)
	}
}
