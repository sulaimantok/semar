package workflow

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/openstack"
	"github.com/sulaimantok/semar/internal/driver/proxmox"
	"github.com/sulaimantok/semar/internal/metrics"
	"github.com/sulaimantok/semar/internal/store"
)

// openStackAPI is a one-host cloud with one resource of every kind.
var openStackAPI = map[string]string{
	"/compute/v2.1": `{"version": {"id": "v2.1", "version": "2.96"}}`,
	"/compute/v2.1/os-hypervisors/detail": `{"hypervisors": [{"id": "hv-1", "hypervisor_hostname": "cmp-1", "state": "up",
		"cpu_info": {"arch": "x86_64"}}]}`,
	"/compute/v2.1/servers/detail": `{"servers": [{"id": "srv-1", "name": "web", "status": "ACTIVE", "tenant_id": "proj-1",
		"OS-EXT-SRV-ATTR:hypervisor_hostname": "cmp-1", "image": {"id": "img-1"}, "flavor": {"vcpus": 2, "ram": 4096}}]}`,
	"/placement/resource_providers/hv-1/inventories": `{"inventories": {"VCPU": {"total": 32}, "MEMORY_MB": {"total": 65536}}}`,
	"/placement/resource_providers/hv-1/usages":      `{"usages": {"VCPU": 2, "MEMORY_MB": 4096}}`,
	"/placement/resource_providers/hv-1/traits":      `{"traits": []}`,
	"/image/v2/images":                               `{"images": [{"id": "img-1", "name": "ubuntu", "hw_architecture": "x86_64"}]}`,
	"/network/v2.0/networks":                         `{"networks": [{"id": "net-1", "name": "net"}]}`,
	"/network/v2.0/subnets":                          `{"subnets": []}`,
	"/network/v2.0/security-groups":                  `{"security_groups": [{"id": "sg-1", "name": "default"}]}`,
	"/volume/v3/volumes/detail":                      `{"volumes": [{"id": "vol-1", "name": "data", "size": 10}]}`,
}

// proxmoxAPI is a one-node cluster with one VM.
var proxmoxAPI = map[string]string{
	"/api2/json/cluster/resources": `{"data": [{"type": "node", "node": "pve1", "status": "online", "maxcpu": 8, "maxmem": 17179869184},
		{"type": "qemu", "vmid": 100, "name": "web", "node": "pve1", "status": "stopped", "maxcpu": 2, "maxmem": 4294967296},
		{"type": "qemu", "vmid": 9000, "name": "ubuntu", "node": "pve1", "template": 1}]}`,
	"/api2/json/nodes/pve1/status":          `{"data": {"current-kernel": {"machine": "x86_64"}}}`,
	"/api2/json/nodes/pve1/network":         `{"data": [{"iface": "vmbr0", "type": "bridge"}]}`,
	"/api2/json/cluster/sdn/vnets":          `{"data": [{"vnet": "vnet0"}]}`,
	"/api2/json/nodes/pve1/qemu/100/config": `{"data": {"scsi0": "local-lvm:vm-100-disk-0,size=32G"}}`,
}

// serveAPI answers from routes, and with refused[prefix] where one matches.
func serveAPI(t *testing.T, routes map[string]string, refused map[string]int) string {
	t.Helper()
	var base string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for prefix, status := range refused {
			if strings.HasPrefix(r.URL.Path, prefix) {
				w.WriteHeader(status)
				return
			}
		}
		if r.URL.Path == "/identity/v3/auth/tokens" {
			w.Header().Set("X-Subject-Token", "tok")
			w.WriteHeader(http.StatusCreated)
			var services []string
			for svc, path := range map[string]string{"compute": "/compute/v2.1", "placement": "/placement", "image": "/image", "network": "/network", "volumev3": "/volume/v3"} {
				services = append(services, `{"type": "`+svc+`", "endpoints": [{"interface": "public", "region_id": "R1", "url": "`+base+path+`"}]}`)
			}
			_, _ = w.Write([]byte(`{"token": {"expires_at": "2099-01-01T00:00:00Z", "catalog": [` + strings.Join(services, ",") + `]}}`))
			return
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	base = srv.URL
	return base
}

func openStackDriver(t *testing.T, refused map[string]int) contract.CloudDriver {
	return openStackCloud(t, openStackAPI, refused)
}

func openStackCloud(t *testing.T, routes map[string]string, refused map[string]int) contract.CloudDriver {
	t.Helper()
	d, err := openstack.New(openstack.Config{AuthURL: serveAPI(t, routes, refused) + "/identity/v3", Region: "R1",
		ApplicationCredentialID: "id", ApplicationCredentialSecret: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func proxmoxDriver(t *testing.T, refused map[string]int) contract.CloudDriver {
	return proxmoxCloud(t, proxmoxAPI, refused)
}

func proxmoxCloud(t *testing.T, routes map[string]string, refused map[string]int) contract.CloudDriver {
	t.Helper()
	cfg := proxmox.Config{Endpoints: []string{serveAPI(t, routes, refused)}, TokenID: "semar@pve!d", TokenSecret: "secret"} //nolint:gosec // G101: test fixture
	d, err := proxmox.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRefusedListDoesNotStopTheOthers(t *testing.T) {
	all := []store.ResourceKind{store.KindHypervisor, store.KindVM, store.KindImage, store.KindNetwork, store.KindVolume}
	withGroups := append([]store.ResourceKind{store.KindSecurityGroup}, all...)
	for name, tc := range map[string]struct {
		driver  func(*testing.T, map[string]int) contract.CloudDriver
		path    string
		status  int
		kinds   []store.ResourceKind
		missing store.ResourceKind
	}{
		"nova hypervisors":     {openStackDriver, "/compute/v2.1/os-hypervisors", 403, withGroups, store.KindHypervisor},
		"nova servers":         {openStackDriver, "/compute/v2.1/servers", 403, withGroups, store.KindVM},
		"placement":            {openStackDriver, "/placement", 403, withGroups, ""},
		"glance images":        {openStackDriver, "/image", 403, withGroups, store.KindImage},
		"neutron networks":     {openStackDriver, "/network/v2.0/networks", 403, withGroups, store.KindNetwork},
		"neutron subnets":      {openStackDriver, "/network/v2.0/subnets", 403, withGroups, store.KindNetwork},
		"neutron groups":       {openStackDriver, "/network/v2.0/security-groups", 403, withGroups, store.KindSecurityGroup},
		"cinder volumes":       {openStackDriver, "/volume", 403, withGroups, store.KindVolume},
		"cinder rejects token": {openStackDriver, "/volume", 401, withGroups, store.KindVolume},
		"proxmox vm config":    {proxmoxDriver, "/api2/json/nodes/pve1/qemu/100/config", 403, all, store.KindVolume},
		"proxmox network":      {proxmoxDriver, "/api2/json/nodes/pve1/network", 403, all, ""},
	} {
		t.Run(name, func(t *testing.T) {
			inv := &recordingInventory{}
			env := newEnvWithInventory(t, StaticDrivers{"p1": tc.driver(t, map[string]int{tc.path: tc.status})}, inv)
			env.ExecuteWorkflow(SyncProviderWorkflow, SyncInput{ProviderID: "p1"})
			if err := env.GetWorkflowError(); err != nil {
				t.Fatalf("sync failed: %v", err)
			}
			if len(inv.snapshots) != 1 {
				t.Fatalf("snapshots = %d, want 1", len(inv.snapshots))
			}
			got := map[store.ResourceKind]bool{}
			for _, r := range inv.snapshots[0].Resources {
				got[r.Kind] = true
			}
			for _, k := range tc.kinds {
				if got[k] == (k == tc.missing) {
					t.Errorf("%s in snapshot = %t", k, got[k])
				}
			}
		})
	}
}

func TestFailuresOtherThanRefusedListsFailTheSync(t *testing.T) {
	for name, tc := range map[string]struct {
		refused   map[string]int
		errorType string
	}{
		"login refused":               {map[string]int{"/identity": 401}, errTypeProviderNonRetryable},
		"every list refused":          {map[string]int{"/compute": 403, "/image": 403, "/network": 403, "/volume": 403}, errTypeProviderNonRetryable},
		"service down":                {map[string]int{"/network": 503}, errTypeProviderRetryable},
		"one refused and one is down": {map[string]int{"/image": 403, "/volume": 503}, errTypeProviderRetryable},
		"placement down":              {map[string]int{"/placement": 503}, errTypeProviderRetryable},
	} {
		t.Run(name, func(t *testing.T) {
			inv := &recordingInventory{}
			a := &Activities{Drivers: StaticDrivers{"p1": openStackDriver(t, tc.refused)}, Inventory: inv}
			_, err := a.CollectInventory(t.Context(), SyncInput{ProviderID: "p1"})
			if got := applicationErrorType(err); got != tc.errorType {
				t.Fatalf("error = %v (type %q), want type %q", err, got, tc.errorType)
			}
			if len(inv.snapshots) != 0 || len(inv.failures) != 1 {
				t.Fatalf("snapshots = %d, failures = %v", len(inv.snapshots), inv.failures)
			}
		})
	}
}

func TestRefusedListsAreReportedAndUnknownsMarked(t *testing.T) {
	inv := &recordingInventory{}
	reg := metrics.NewRegistry("test", "test")
	a := &Activities{Inventory: inv, Metrics: NewSyncMetrics(reg)}
	collect := func(refused map[string]int) (InventorySummary, store.Snapshot) {
		t.Helper()
		var s testsuite.WorkflowTestSuite
		env := s.NewTestActivityEnvironment()
		a.Drivers = StaticDrivers{"p1": openStackDriver(t, refused)}
		env.RegisterActivity(a)
		v, err := env.ExecuteActivity(a.CollectInventory, SyncInput{ProviderID: "p1"})
		if err != nil {
			t.Fatal(err)
		}
		var sum InventorySummary
		if err := v.Get(&sum); err != nil {
			t.Fatal(err)
		}
		return sum, inv.snapshots[len(inv.snapshots)-1]
	}
	find := func(snap store.Snapshot, kind store.ResourceKind) store.ObservedResource {
		t.Helper()
		for _, r := range snap.Resources {
			if r.Kind == kind {
				return r
			}
		}
		t.Fatalf("no %s in the snapshot", kind)
		return store.ObservedResource{}
	}

	sum, snap := collect(map[string]int{"/placement": 403, "/network": 403})
	want := []store.DeniedList{"network", "security_group", store.DeniedHypervisorCapacity}
	if !slices.Equal(sum.Denied, want) || !slices.Equal(snap.Denied, want) {
		t.Errorf("denied = %v / %v, want %v", sum.Denied, snap.Denied, want)
	}
	if hv := find(snap, store.KindHypervisor); len(hv.Spec) != 0 || !slices.Contains(hv.UnknownSpec, "vcpus") {
		t.Errorf("hypervisor without capacity = %+v", hv)
	}

	_, snap = collect(map[string]int{"/compute/v2.1/os-hypervisors": 403, "/image": 403})
	vm := find(snap, store.KindVM)
	if !vm.UnknownArch || !slices.Equal(vm.UnknownSpec, []string{"hypervisorId"}) {
		t.Errorf("VM without hypervisor and image access = %+v", vm)
	}

	// The VM gauge keeps its last value when VMs could not be listed.
	collect(map[string]int{"/compute/v2.1/servers": 403})
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	for _, line := range []string{`semar_inventory_vms{provider="p1"} 1`, `semar_inventory_syncs_total{provider="p1",outcome="partial"} 3`} {
		if !strings.Contains(rec.Body.String(), line) {
			t.Errorf("metrics lack %q:\n%s", line, rec.Body)
		}
	}
}

func applicationErrorType(err error) string {
	var app *temporal.ApplicationError
	if errors.As(err, &app) {
		return app.Type()
	}
	return ""
}
