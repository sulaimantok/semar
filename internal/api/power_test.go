package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/api/gen"
	"github.com/sulaimantok/semar/internal/auth"
	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/fake"
	"github.com/sulaimantok/semar/internal/driver/registry"
	"github.com/sulaimantok/semar/internal/model"
	"github.com/sulaimantok/semar/internal/secret"
	"github.com/sulaimantok/semar/internal/store"
)

type memPowerStore struct {
	mu        sync.Mutex
	sessions  map[string]*auth.Principal
	providers map[string]model.Provider
	resources []store.Resource
	auditErr  error
	events    []store.AuditEvent
}

func newMemPowerStore() *memPowerStore {
	return &memPowerStore{
		sessions:  map[string]*auth.Principal{},
		providers: map[string]model.Provider{},
	}
}

func (m *memPowerStore) addSession(token string, p *auth.Principal) *http.Cookie {
	m.mu.Lock()
	defer m.mu.Unlock()
	sum := auth.HashSessionToken(token)
	m.sessions[string(sum)] = p
	return &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    token,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	}
}

func (m *memPowerStore) UserByUsername(context.Context, string) (store.User, error) {
	return store.User{}, store.ErrNotFound
}
func (m *memPowerStore) CreateSession(context.Context, []byte, string, time.Time) error { return nil }
func (m *memPowerStore) DeleteSession(context.Context, []byte) (string, error)          { return "", nil }
func (m *memPowerStore) DeleteExpiredSessions(context.Context) (int64, error)           { return 0, nil }

func (m *memPowerStore) PrincipalForSession(_ context.Context, tokenHash []byte) (*auth.Principal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.sessions[string(tokenHash)]
	if !ok {
		return nil, store.ErrNotFound
	}
	return p, nil
}

func (m *memPowerStore) AppendAudit(_ context.Context, e store.AuditEvent) (store.AuditEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.auditErr != nil {
		return store.AuditEvent{}, m.auditErr
	}
	prev := make([]byte, sha256.Size)
	if len(m.events) > 0 {
		prev = m.events[len(m.events)-1].Hash
	}
	if e.OccurredAt.IsZero() {
		e.OccurredAt = time.Now().UTC()
	}
	if e.Details == nil {
		e.Details = map[string]string{}
	}
	canonical, err := json.Marshal([]any{
		e.OccurredAt.UTC().Format(time.RFC3339Nano), e.Actor, e.Action, e.Target,
		string(e.Outcome), e.RequestID, e.Details,
	})
	if err != nil {
		return store.AuditEvent{}, err
	}
	h := sha256.New()
	h.Write(prev)
	h.Write(canonical)
	e.ID = int64(len(m.events) + 1)
	e.PrevHash = prev
	e.Hash = h.Sum(nil)
	m.events = append(m.events, e)
	return e, nil
}

func (m *memPowerStore) verifyChain(t *testing.T) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := make([]byte, sha256.Size)
	for i, e := range m.events {
		if !bytes.Equal(e.PrevHash, prev) {
			t.Fatalf("audit event %d prev_hash mismatch", i)
		}
		if len(e.Hash) != sha256.Size {
			t.Fatalf("audit event %d missing hash", i)
		}
		prev = e.Hash
	}
}

func (m *memPowerStore) ListSites(context.Context) ([]model.Site, error) { return nil, nil }
func (m *memPowerStore) CreateSite(context.Context, model.Site) (model.Site, error) {
	return model.Site{}, nil
}
func (m *memPowerStore) ListProjects(context.Context) ([]model.Project, error) { return nil, nil }
func (m *memPowerStore) GetProject(context.Context, string) (model.Project, error) {
	return model.Project{}, store.ErrNotFound
}
func (m *memPowerStore) CreateProject(context.Context, model.Project) (model.Project, error) {
	return model.Project{}, nil
}
func (m *memPowerStore) ListProjectMappings(context.Context, string) ([]model.ProjectMapping, error) {
	return nil, nil
}
func (m *memPowerStore) CreateProjectMapping(context.Context, model.ProjectMapping) (model.ProjectMapping, error) {
	return model.ProjectMapping{}, nil
}
func (m *memPowerStore) GetProjectMapping(context.Context, string, int64) (model.ProjectMapping, error) {
	return model.ProjectMapping{}, store.ErrNotFound
}
func (m *memPowerStore) UpdateProjectMapping(context.Context, string, int64, string, string) (model.ProjectMapping, error) {
	return model.ProjectMapping{}, store.ErrNotFound
}
func (m *memPowerStore) DeleteProjectMapping(context.Context, string, int64) error {
	return store.ErrNotFound
}
func (m *memPowerStore) ListProviders(context.Context) ([]model.Provider, error) { return nil, nil }
func (m *memPowerStore) CreateProvider(context.Context, model.Provider) (model.Provider, error) {
	return model.Provider{}, nil
}
func (m *memPowerStore) UpdateProvider(context.Context, model.Provider) (model.Provider, error) {
	return model.Provider{}, nil
}
func (m *memPowerStore) DeleteProvider(context.Context, string) error { return nil }
func (m *memPowerStore) RecordProviderValidation(context.Context, model.Provider, string, map[string]string) (model.Provider, error) {
	return model.Provider{}, nil
}
func (m *memPowerStore) ProviderByCloudFingerprint(context.Context, string) (model.Provider, error) {
	return model.Provider{}, store.ErrNotFound
}

func (m *memPowerStore) GetProvider(_ context.Context, id string) (model.Provider, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.providers[id]
	if !ok {
		return model.Provider{}, store.ErrNotFound
	}
	return p, nil
}

func (m *memPowerStore) GetSyncStatus(context.Context, string) (store.SyncStatus, error) {
	return store.SyncStatus{}, store.ErrNotFound
}
func (m *memPowerStore) CapacitySummary(context.Context, store.CapacityFilter) (store.Capacity, error) {
	return store.Capacity{}, nil
}
func (m *memPowerStore) RecentResourceChanges(context.Context, string, store.ResourceKind, string, int) ([]store.ResourceChange, error) {
	return nil, nil
}

func visibleInMem(r store.Resource, v store.Visibility) bool {
	if v.All {
		return true
	}
	if v.AllAssigned && r.ProjectID != "" {
		return true
	}
	if r.ProjectID == "" {
		return false
	}
	for _, g := range v.Grants {
		if (g.ProjectID == "" || g.ProjectID == r.ProjectID) && (g.ProviderID == "" || g.ProviderID == r.ProviderID) {
			return true
		}
	}
	return false
}

func (m *memPowerStore) GetResource(_ context.Context, providerID string, kind store.ResourceKind, externalID string, v store.Visibility) (store.Resource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.resources {
		if r.ProviderID == providerID && r.Kind == kind && r.ExternalID == externalID && visibleInMem(r, v) {
			return r, nil
		}
	}
	return store.Resource{}, store.ErrNotFound
}

func (m *memPowerStore) ListResources(_ context.Context, f store.ResourceFilter) ([]store.Resource, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.Resource
	for _, r := range m.resources {
		if r.Kind != f.Kind {
			continue
		}
		if !f.IncludeOrphaned && r.OrphanedAt != nil {
			continue
		}
		if !visibleInMem(r, f.Visibility) {
			continue
		}
		if f.AfterProvider != "" || f.AfterExternalID != "" {
			if r.ProviderID < f.AfterProvider || (r.ProviderID == f.AfterProvider && r.ExternalID <= f.AfterExternalID) {
				continue
			}
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b store.Resource) int {
		if a.ProviderID != b.ProviderID {
			return strings.Compare(a.ProviderID, b.ProviderID)
		}
		return strings.Compare(a.ExternalID, b.ExternalID)
	})
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, nil
}

func callPower(t *testing.T, h http.Handler, cookie *http.Cookie, path, body string, hdr http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, vs := range hdr {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func newPowerTestEnv(t *testing.T, tweak ...func(*Options)) (*memPowerStore, http.Handler, string) {
	t.Helper()
	st := newMemPowerStore()
	fakeProv := model.Provider{ID: "fake-1", Type: contract.ProviderFake, Name: "Fake", Endpoints: []string{"https://fake.example"}}
	st.providers["fake-1"] = fakeProv
	st.providers["pve-1"] = model.Provider{ID: "pve-1", Type: contract.ProviderProxmox, Name: "PVE", Endpoints: []string{"https://pve.example:8006"}}
	st.providers["os-1"] = model.Provider{ID: "os-1", Type: contract.ProviderOpenStack, Name: "OS", Endpoints: []string{"https://os.example:5000/v3"}}
	st.providers["unknown-1"] = model.Provider{ID: "unknown-1", Type: contract.ProviderType("vmware"), Name: "VMware", Endpoints: []string{"https://vc.example"}}

	fd, err := registry.New(fakeProv)
	if err != nil {
		t.Fatal(err)
	}
	vms, err := fd.ListVMs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var stoppedID string
	for _, vm := range vms {
		if vm.Status == contract.VMStopped {
			stoppedID = vm.ExternalID
			break
		}
	}
	if stoppedID == "" {
		t.Fatal("expected at least one stopped VM in FakeDriver inventory")
	}
	orphanedAt := time.Now().UTC()
	st.resources = []store.Resource{
		{ProviderID: "fake-1", Kind: store.KindVM, ExternalID: stoppedID, Name: "vm-pay", ProjectID: "payment", ExternalScope: "proj-a"},
		{ProviderID: "fake-1", Kind: store.KindVM, ExternalID: "unassigned-vm", Name: "vm-free"},
		{ProviderID: "fake-1", Kind: store.KindVM, ExternalID: "orphaned-vm", Name: "vm-orphaned", ProjectID: "payment", OrphanedAt: &orphanedAt},
		{ProviderID: "pve-1", Kind: store.KindVM, ExternalID: "100", Name: "pve-vm", ProjectID: "payment", ExternalScope: "pool:payment"},
		{ProviderID: "os-1", Kind: store.KindVM, ExternalID: "os-vm-1", Name: "os-vm", ProjectID: "payment", ExternalScope: "proj-pay"},
		{ProviderID: "unknown-1", Kind: store.KindVM, ExternalID: "vc-vm-1", Name: "vc-vm", ProjectID: "payment"},
		{ProviderID: "fake-1", Kind: store.KindVM, ExternalID: "shared-id", Name: "shared-a", ProjectID: "payment"},
		{ProviderID: "pve-1", Kind: store.KindVM, ExternalID: "shared-id", Name: "shared-b", ProjectID: "payment"},
	}

	opts := Options{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Settings:  st,
		Auth:      st,
		Audit:     st,
		Inventory: st,
	}
	for _, f := range tweak {
		f(&opts)
	}
	return st, NewHandler(opts), stoppedID
}

func TestPowerVM_RBACAndCSRF(t *testing.T) {
	driverCalled := false
	fd := fake.New(fake.Config{Seed: registry.SeedFor("fake-1")})
	fd.UpsertVM(contract.VirtualMachine{ExternalID: "unassigned-vm", Name: "vm-free", Status: contract.VMRunning, Arch: contract.ArchAMD64})
	st, h, vmID := newPowerTestEnv(t, func(o *Options) {
		o.PowerDrivers = func(ctx context.Context, p model.Provider, scope string) (contract.CloudDriver, error) {
			driverCalled = true
			return fd, nil
		}
	})

	viewer := st.addSession("tok-viewer", &auth.Principal{UserID: "u1", Username: "vera", Bindings: []auth.RoleBinding{{Role: auth.RoleViewer}}})
	projViewer := st.addSession("tok-pviewer", &auth.Principal{UserID: "u2", Username: "pvera", Bindings: []auth.RoleBinding{{Role: auth.RoleViewer, ProjectID: "payment"}}})
	searchViewer := st.addSession("tok-sviewer", &auth.Principal{UserID: "u3", Username: "svera", Bindings: []auth.RoleBinding{{Role: auth.RoleViewer, ProjectID: "search"}}})
	nobody := st.addSession("tok-nobody", &auth.Principal{UserID: "u4", Username: "nobody"})
	projOp := st.addSession("tok-projop", &auth.Principal{UserID: "u5", Username: "op-pay", Bindings: []auth.RoleBinding{{Role: auth.RoleOperator, ProjectID: "payment"}}})
	globalOp := st.addSession("tok-globalop", &auth.Principal{UserID: "u6", Username: "op", Bindings: []auth.RoleBinding{{Role: auth.RoleOperator}}})
	globalAdmin := st.addSession("tok-admin", &auth.Principal{UserID: "u7", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})

	csrf := http.Header{CSRFHeader: {"semar-web"}}
	path := "/api/v1/vms/fake-1:" + vmID + "/power"

	rec := callPower(t, h, nil, path, `{"action":"start"}`, csrf)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", rec.Code)
	}
	rec = callPower(t, h, globalAdmin, path, `{"action":"start"}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d, want 403", rec.Code)
	}
	rec = callPower(t, h, globalAdmin, path, `{"action":"start"}`, http.Header{CSRFHeader: {"x"}, "Origin": {"https://evil.example"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", rec.Code)
	}
	for name, cookie := range map[string]*http.Cookie{"globalviewer": viewer, "projectviewer": projViewer} {
		rec = callPower(t, h, cookie, path, `{"action":"start"}`, csrf)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s status = %d, want 403; body=%s", name, rec.Code, rec.Body.String())
		}
		decodeProblem(t, rec)
	}
	for name, cookie := range map[string]*http.Cookie{"other-project-viewer": searchViewer, "nobody": nobody} {
		rec = callPower(t, h, cookie, path, `{"action":"start"}`, csrf)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404; body=%s", name, rec.Code, rec.Body.String())
		}
	}
	rec = callPower(t, h, projOp, "/api/v1/vms/fake-1:unassigned-vm/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("scoped operator on unassigned VM = %d, want 404", rec.Code)
	}
	if driverCalled {
		t.Fatal("driver was called for unauthorized/unscoped callers")
	}

	rec = callPower(t, h, projOp, path, `{"action":"start"}`, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("project operator start = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	rec = callPower(t, h, globalOp, "/api/v1/vms/fake-1:unassigned-vm/power", `{"action":"stop"}`, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("global operator on unassigned VM = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	rec = callPower(t, h, globalAdmin, path, `{"action":"reboot"}`, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("global admin reboot = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	st.verifyChain(t)
}

func TestPowerVM_FakeDriverLifecycleAndIdempotency(t *testing.T) {
	st, h, vmID := newPowerTestEnv(t)
	admin := st.addSession("tok-admin", &auth.Principal{UserID: "u1", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})
	csrf := http.Header{CSRFHeader: {"semar-web"}}
	path := "/api/v1/vms/" + vmID + "/power" // also exercises unqualified <externalId> lookup

	var res gen.VMPowerResult
	rec := callPower(t, h, admin, path, `{"action":"start"}`, csrf)
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&res) != nil {
		t.Fatalf("start status=%d body=%s", rec.Code, rec.Body.String())
	}
	if res.Status != "running" || !res.Changed || res.ProviderId != "fake-1" || res.ExternalId != vmID || res.Action != gen.Start {
		t.Fatalf("unexpected start result: %+v", res)
	}

	// Second start is idempotent (Changed == false).
	res = gen.VMPowerResult{}
	rec = callPower(t, h, admin, path, `{"action":"start"}`, csrf)
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&res) != nil {
		t.Fatalf("idempotent start status=%d", rec.Code)
	}
	if res.Status != "running" || res.Changed {
		t.Fatalf("idempotent start = %+v, want changed=false", res)
	}

	// Reboot running VM succeeds.
	res = gen.VMPowerResult{}
	rec = callPower(t, h, admin, path, `{"action":"reboot"}`, csrf)
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&res) != nil || !res.Changed || res.Status != "running" {
		t.Fatalf("reboot = %d, %+v", rec.Code, res)
	}

	// Stop transitions to stopped, second stop is idempotent.
	res = gen.VMPowerResult{}
	rec = callPower(t, h, admin, path, `{"action":"stop"}`, csrf)
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&res) != nil || !res.Changed || res.Status != "stopped" {
		t.Fatalf("stop = %d, %+v", rec.Code, res)
	}
	res = gen.VMPowerResult{}
	rec = callPower(t, h, admin, path, `{"action":"stop"}`, csrf)
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&res) != nil || res.Changed || res.Status != "stopped" {
		t.Fatalf("idempotent stop = %d, %+v", rec.Code, res)
	}

	// Rebooting a stopped VM returns 409 Conflict RFC 9457.
	rec = callPower(t, h, admin, path, `{"action":"reboot"}`, csrf)
	if rec.Code != http.StatusConflict {
		t.Fatalf("reboot stopped status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	decodeProblem(t, rec)

	// Ambiguous unqualified ID across providers returns 409 Conflict.
	rec = callPower(t, h, admin, "/api/v1/vms/shared-id/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusConflict {
		t.Fatalf("ambiguous id status = %d, want 409", rec.Code)
	}
	decodeProblem(t, rec)

	st.verifyChain(t)
	if len(st.events) == 0 {
		t.Fatal("expected audit events to be recorded")
	}
	var actions []string
	for _, e := range st.events {
		actions = append(actions, e.Actor+" "+e.Action+" "+string(e.Outcome))
	}
	if !slices.Contains(actions, "admin vm.power.start requested") || !slices.Contains(actions, "admin vm.power.start success") {
		t.Fatalf("missing start audit events: %v", actions)
	}
	if !slices.Contains(actions, "admin vm.power.reboot failure") {
		t.Fatalf("missing reboot failure audit event: %v", actions)
	}
}

type readOnlyStub struct{ caps contract.Capabilities }

func (s readOnlyStub) Type() contract.ProviderType         { return contract.ProviderFake }
func (s readOnlyStub) Capabilities() contract.Capabilities { return s.caps }
func (s readOnlyStub) Validate(context.Context) (contract.ProviderInfo, error) {
	return contract.ProviderInfo{}, nil
}
func (s readOnlyStub) ListHypervisors(context.Context) ([]contract.HypervisorNode, error) {
	return nil, nil
}
func (s readOnlyStub) ListVMs(context.Context) ([]contract.VirtualMachine, error)  { return nil, nil }
func (s readOnlyStub) ListImages(context.Context) ([]contract.MachineImage, error) { return nil, nil }
func (s readOnlyStub) ListNetworks(context.Context) ([]contract.VirtualNetwork, error) {
	return nil, nil
}
func (s readOnlyStub) ListVolumes(context.Context) ([]contract.Volume, error) { return nil, nil }

type powerStubNoCap struct{ readOnlyStub }

func (powerStubNoCap) PowerAction(context.Context, string, contract.PowerAction) (contract.PowerResult, error) {
	return contract.PowerResult{}, nil
}

func TestPowerVM_UnsupportedAndUnknownDriversFailClosed(t *testing.T) {
	csrf := http.Header{CSRFHeader: {"semar-web"}}

	// Default Resolver: Proxmox, OpenStack, and unknown provider types fail closed with 501.
	st, h, _ := newPowerTestEnv(t)
	admin := st.addSession("tok-admin", &auth.Principal{UserID: "u1", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})
	for _, id := range []string{"pve-1:100", "os-1:os-vm-1", "unknown-1:vc-vm-1"} {
		rec := callPower(t, h, admin, "/api/v1/vms/"+id+"/power", `{"action":"start"}`, csrf)
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("%s status = %d, want 501; body=%s", id, rec.Code, rec.Body.String())
		}
		decodeProblem(t, rec)
	}

	// Custom drivers lacking either PowerDriver or Capabilities.PowerOperations fail closed with 501.
	for name, drv := range map[string]contract.CloudDriver{
		"no-interface": readOnlyStub{caps: contract.Capabilities{PowerOperations: true}},
		"no-cap-flag":  powerStubNoCap{readOnlyStub{caps: contract.Capabilities{PowerOperations: false}}},
	} {
		t.Run(name, func(t *testing.T) {
			st2, h2, vmID := newPowerTestEnv(t, func(o *Options) {
				o.PowerDrivers = func(context.Context, model.Provider, string) (contract.CloudDriver, error) {
					return drv, nil
				}
			})
			adm := st2.addSession("tok-adm", &auth.Principal{UserID: "u1", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})
			rec := callPower(t, h2, adm, "/api/v1/vms/fake-1:"+vmID+"/power", `{"action":"start"}`, csrf)
			if rec.Code != http.StatusNotImplemented {
				t.Fatalf("%s status = %d, want 501; body=%s", name, rec.Code, rec.Body.String())
			}
			decodeProblem(t, rec)
		})
	}
}

func TestPowerVM_InvalidInputsOrphanedFaultsAndAuditFailClosed(t *testing.T) {
	csrf := http.Header{CSRFHeader: {"semar-web"}}

	fd := fake.New(fake.Config{Seed: registry.SeedFor("fake-1")})
	called := false
	st, h, vmID := newPowerTestEnv(t, func(o *Options) {
		o.PowerTimeout = 25 * time.Millisecond
		o.PowerDrivers = func(context.Context, model.Provider, string) (contract.CloudDriver, error) {
			called = true
			return fd, nil
		}
	})
	admin := st.addSession("tok-admin", &auth.Principal{UserID: "u1", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})

	// Invalid action -> 400
	rec := callPower(t, h, admin, "/api/v1/vms/fake-1:"+vmID+"/power", `{"action":"hibernate"}`, csrf)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid action = %d, want 400", rec.Code)
	}
	// Orphaned VM -> 409
	rec = callPower(t, h, admin, "/api/v1/vms/fake-1:orphaned-vm/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusConflict {
		t.Fatalf("orphaned VM = %d, want 409", rec.Code)
	}
	// Fault injection: FailNext -> 502 without leaking driver details, then retry succeeds.
	fd.SetFaults(fake.Faults{FailNext: 1})
	rec = callPower(t, h, admin, "/api/v1/vms/fake-1:"+vmID+"/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("FailNext status = %d, want 502", rec.Code)
	}
	rec = callPower(t, h, admin, "/api/v1/vms/fake-1:"+vmID+"/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("retry after FailNext status = %d, want 200", rec.Code)
	}
	// Latency timeout -> 504
	fd.SetFaults(fake.Faults{Latency: 200 * time.Millisecond})
	rec = callPower(t, h, admin, "/api/v1/vms/fake-1:"+vmID+"/power", `{"action":"stop"}`, csrf)
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("latency timeout status = %d, want 504", rec.Code)
	}
	fd.SetFaults(fake.Faults{})

	// Audit log unavailable -> 500 and driver MUST NOT be called (fail-closed).
	called = false
	st.mu.Lock()
	st.auditErr = errors.New("audit db down")
	st.mu.Unlock()
	rec = callPower(t, h, admin, "/api/v1/vms/fake-1:"+vmID+"/power", `{"action":"stop"}`, csrf)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("audit failure status = %d, want 500", rec.Code)
	}
	if called {
		t.Fatal("driver was invoked despite audit log failure")
	}
}

type memPowerCreds struct {
	*memPowerStore
	secrets map[string]string
}

func (m memPowerCreds) Seal([]byte, []byte) (secret.Sealed, error) { return secret.Sealed{}, nil }
func (m memPowerCreds) Open(secret.Sealed, []byte) ([]byte, error) { return nil, nil }
func (m memPowerCreds) Rewrap(s secret.Sealed, _ []byte) (secret.Sealed, bool, error) {
	return s, false, nil
}
func (m memPowerCreds) CurrentVersion() string { return "k1" }
func (m memPowerCreds) PutCredential(context.Context, secret.Store, model.ProviderCredential, []byte) (model.ProviderCredential, error) {
	return model.ProviderCredential{}, nil
}
func (m memPowerCreds) ListCredentials(context.Context, string) ([]model.ProviderCredential, error) {
	return nil, nil
}
func (m memPowerCreds) DeleteCredential(context.Context, string, model.CredentialPurpose, string) error {
	return nil
}
func (m memPowerCreds) OpenCredential(_ context.Context, _ secret.Store, providerID string, purpose model.CredentialPurpose, scope string) (model.ProviderCredential, []byte, error) {
	s, ok := m.secrets[providerID+"|"+string(purpose)+"|"+scope]
	if !ok {
		return model.ProviderCredential{}, nil, store.ErrNotFound
	}
	return model.ProviderCredential{ID: "cred-" + providerID}, []byte(s), nil
}

func TestPowerVM_OptInRealProviderGate(t *testing.T) {
	csrf := http.Header{CSRFHeader: {"semar-web"}}

	pveFake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=semar@pve!mut=mut-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api2/json")
		switch {
		case r.Method == http.MethodGet && p == "/cluster/resources":
			_, _ = w.Write([]byte(`{"data":[{"id":"qemu/100","type":"qemu","vmid":100,"node":"pve1","status":"stopped","template":0}]}`))
		case r.Method == http.MethodPost && p == "/nodes/pve1/qemu/100/status/start":
			_, _ = w.Write([]byte(`{"data":"UPID:pve1:1:1:1:qmstart:100:semar@pve!mut:"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(pveFake.Close)

	// Opt-out (default): 501 Not Implemented even when credentials exist
	stOff, hOff, _ := newPowerTestEnv(t, func(o *Options) {
		c := memPowerCreds{memPowerStore: o.Settings.(*memPowerStore), secrets: map[string]string{
			"pve-1|mutate|pool:payment": `{"token_id":"semar@pve!mut","token_secret":"mut-secret"}`,
		}}
		o.Credentials = c
		o.Secrets = c
	})
	stOff.providers["pve-1"] = model.Provider{ID: "pve-1", Type: contract.ProviderProxmox, Name: "PVE", Endpoints: []string{pveFake.URL}}
	admOff := stOff.addSession("tok-adm", &auth.Principal{UserID: "u1", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})
	rec := callPower(t, hOff, admOff, "/api/v1/vms/pve-1:100/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("opt-out pve power = %d, want 501; body=%s", rec.Code, rec.Body.String())
	}

	// Opt-in: executes power start through registry.Resolver -> Proxmox PowerDriver
	stOn, hOn, _ := newPowerTestEnv(t, func(o *Options) {
		c := memPowerCreds{memPowerStore: o.Settings.(*memPowerStore), secrets: map[string]string{
			"pve-1|mutate|pool:payment": `{"token_id":"semar@pve!mut","token_secret":"mut-secret"}`,
		}}
		o.Credentials = c
		o.Secrets = c
		o.EnableProviderPower = true
	})
	stOn.providers["pve-1"] = model.Provider{ID: "pve-1", Type: contract.ProviderProxmox, Name: "PVE", Endpoints: []string{pveFake.URL}}
	admOn := stOn.addSession("tok-adm", &auth.Principal{UserID: "u1", Username: "admin", Bindings: []auth.RoleBinding{{Role: auth.RoleAdmin}}})
	rec = callPower(t, hOn, admOn, "/api/v1/vms/pve-1:100/power", `{"action":"start"}`, csrf)
	if rec.Code != http.StatusOK {
		t.Fatalf("opt-in pve power = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var out gen.VMPowerResult
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.Changed || out.Status != "running" || out.ProviderId != "pve-1" || out.ExternalId != "100" {
		t.Fatalf("unexpected opt-in result: %+v", out)
	}
	stOn.verifyChain(t)
}
