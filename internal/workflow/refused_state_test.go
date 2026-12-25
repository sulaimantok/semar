package workflow

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/store"
	"github.com/sulaimantok/semar/internal/store/storetest"
)

// syncedStore applies real driver output to a real store.
type syncedStore struct {
	*store.Store
	at time.Time
}

func newSyncedStore(t *testing.T) *syncedStore {
	t.Helper()
	st := storetest.New(t)
	p := model.Provider{ID: "p1", Type: contract.ProviderFake, Name: "p1", Endpoints: []string{"https://cloud.example.com"}, Fingerprint: "f"}
	if _, err := st.CreateProvider(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return &syncedStore{Store: st, at: time.Now().Add(-time.Hour)}
}

func (s *syncedStore) sync(t *testing.T, d contract.CloudDriver) store.SyncStatus {
	t.Helper()
	inv, err := collect(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	s.at = s.at.Add(time.Minute)
	if _, err := s.ApplySnapshot(t.Context(), inv.snapshot("p1", s.at), 1); err != nil {
		t.Fatal(err)
	}
	status, err := s.GetSyncStatus(t.Context(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func (s *syncedStore) resource(t *testing.T, kind store.ResourceKind, id string) store.Resource {
	t.Helper()
	r, err := s.GetResource(t.Context(), "p1", kind, id, store.Visibility{All: true})
	if err != nil {
		t.Fatalf("%s %s: %v", kind, id, err)
	}
	return r
}

func with(routes map[string]string, path, body string) map[string]string {
	routes = maps.Clone(routes)
	routes[path] = body
	return routes
}

// proxmoxNoAudit is what PVE lists for proxmoxAPI's nodes, plus one that is
// down, to a token without Sys.Audit.
var proxmoxNoAudit = with(proxmoxAPI, "/api2/json/cluster/resources", `{"data": [{"type": "node", "node": "pve1", "status": "online"},
	{"type": "node", "node": "pve2", "status": "offline"},
	{"type": "qemu", "vmid": 100, "name": "web", "node": "pve1", "status": "stopped", "maxcpu": 2, "maxmem": 4294967296},
	{"type": "qemu", "vmid": 9000, "name": "ubuntu", "node": "pve1", "template": 1}]}`)

func TestRefusedDetailsKeepWhatWasKnown(t *testing.T) {
	emulated := with(openStackAPI, "/image/v2/images", `{"images": [{"id": "img-1", "name": "ubuntu", "hw_architecture": "aarch64"}]}`)
	traitsOnly := with(with(openStackAPI,
		"/compute/v2.1/os-hypervisors/detail", `{"hypervisors": [{"id": "hv-1", "hypervisor_hostname": "cmp-1", "state": "up"}]}`),
		"/placement/resource_providers/hv-1/traits", `{"traits": ["HW_ARCH_X86_64"]}`)
	volumeBoot := with(with(openStackAPI,
		"/compute/v2.1/servers/detail", `{"servers": [{"id": "srv-1", "name": "web", "status": "ACTIVE", "tenant_id": "proj-1",
			"OS-EXT-SRV-ATTR:hypervisor_hostname": "cmp-1", "image": "", "os-extended-volumes:volumes_attached": [{"id": "vol-1"}]}]}`),
		"/volume/v3/volumes/detail", `{"volumes": [{"id": "vol-1", "name": "data", "size": 10,
			"volume_image_metadata": {"hw_architecture": "aarch64"}}]}`)

	for name, tc := range map[string]struct {
		full, refused contract.CloudDriver
		denied        []store.DeniedList
		arch          map[store.ResourceKind]string
	}{
		"proxmox without Sys.Audit": {
			full:    proxmoxDriver(t, nil),
			refused: proxmoxCloud(t, proxmoxNoAudit, map[string]int{"/api2/json/nodes/pve1/status": 403}),
			denied:  []store.DeniedList{"hypervisor_capacity", "hypervisor_arch"},
			arch:    map[store.ResourceKind]string{store.KindHypervisor: "amd64", store.KindVM: "amd64", store.KindImage: "amd64"},
		},
		"proxmox node status": {
			full:    proxmoxDriver(t, nil),
			refused: proxmoxDriver(t, map[string]int{"/api2/json/nodes/pve1/status": 403}),
			denied:  []store.DeniedList{"hypervisor_arch"},
			arch:    map[store.ResourceKind]string{store.KindHypervisor: "amd64", store.KindVM: "amd64", store.KindImage: "amd64"},
		},
		"image architecture differs from the host": {
			full:    openStackCloud(t, emulated, nil),
			refused: openStackCloud(t, emulated, map[string]int{"/image": 403}),
			denied:  []store.DeniedList{"image"},
			arch:    map[store.ResourceKind]string{store.KindVM: "arm64"},
		},
		"volume architecture differs from the host": {
			full:    openStackCloud(t, volumeBoot, nil),
			refused: openStackCloud(t, volumeBoot, map[string]int{"/compute/v2.1/os-hypervisors": 403}),
			denied:  []store.DeniedList{"hypervisor"},
			arch:    map[store.ResourceKind]string{store.KindVM: "amd64"},
		},
		"placement traits": {
			full:    openStackCloud(t, traitsOnly, nil),
			refused: openStackCloud(t, traitsOnly, map[string]int{"/placement/resource_providers/hv-1/traits": 403}),
			denied:  []store.DeniedList{"hypervisor_arch"},
			arch:    map[store.ResourceKind]string{store.KindHypervisor: "amd64"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			st := newSyncedStore(t)
			ids := map[store.ResourceKind]string{}
			for _, d := range []contract.CloudDriver{tc.full, tc.refused, tc.full} {
				status := st.sync(t, d)
				wantHealth, wantDenied := store.SyncHealthy, []store.DeniedList{}
				if d == tc.refused {
					wantHealth, wantDenied = store.SyncDegraded, tc.denied
				}
				if status.Status != wantHealth || !slices.Equal(status.DeniedLists, wantDenied) {
					t.Errorf("status = %s %v, want %s %v", status.Status, status.DeniedLists, wantHealth, wantDenied)
				}
				for kind, arch := range tc.arch {
					if ids[kind] == "" {
						rs, err := st.ListResources(t.Context(), store.ResourceFilter{Kind: kind, Visibility: store.Visibility{All: true}})
						if err != nil || len(rs) != 1 {
							t.Fatalf("%s: %+v, %v", kind, rs, err)
						}
						ids[kind] = rs[0].ExternalID
					}
					r := st.resource(t, kind, ids[kind])
					if r.Arch != arch {
						t.Errorf("%s architecture = %s, want %s", kind, r.Arch, arch)
					}
					if n, _ := r.Spec["vcpus"].(float64); kind == store.KindHypervisor && n == 0 {
						t.Errorf("hypervisor spec = %v, want its last capacity", r.Spec)
					}
					cs, err := st.ListResourceChanges(t.Context(), "p1", kind, ids[kind])
					if err != nil || len(cs) != 1 {
						t.Errorf("%s history = %+v, %v; want only its creation", kind, cs, err)
					}
				}
			}
		})
	}
}

func TestProxmoxWithoutAuditStartsUnknown(t *testing.T) {
	st := newSyncedStore(t)
	st.sync(t, proxmoxCloud(t, proxmoxNoAudit, map[string]int{"/api2/json/nodes/pve1/status": 403}))
	for _, node := range []string{"pve1", "pve2"} {
		if r := st.resource(t, store.KindHypervisor, node); len(r.Spec) != 0 || r.Arch != "unknown" {
			t.Errorf("%s = %s %v, want nothing known", node, r.Arch, r.Spec)
		}
	}
	c, err := st.CapacitySummary(t.Context(), store.CapacityFilter{VMs: store.Visibility{All: true}, Hypervisors: true})
	if err != nil {
		t.Fatal(err)
	}
	if h := c.Hypervisors; h.Total != 2 || h.Known != 0 || !h.Incomplete {
		t.Errorf("hypervisor capacity = %+v, want 2 hosts of unknown capacity", h)
	}
}

// A guess made while images are refused gives way to the image's own value.
func TestGuessedArchitectureIsCorrected(t *testing.T) {
	routes := with(openStackAPI, "/image/v2/images", `{"images": [{"id": "img-1", "name": "ubuntu", "hw_architecture": "aarch64"}]}`)
	st := newSyncedStore(t)
	for _, step := range []struct {
		refused map[string]int
		arch    string
	}{
		{map[string]int{"/image": 403, "/compute/v2.1/os-hypervisors": 403}, "unknown"},
		{map[string]int{"/image": 403}, "amd64"},
		{nil, "arm64"},
	} {
		st.sync(t, openStackCloud(t, routes, step.refused))
		if r := st.resource(t, store.KindVM, "srv-1"); r.Arch != step.arch {
			t.Errorf("architecture with %v refused = %s, want %s", step.refused, r.Arch, step.arch)
		}
	}
}
