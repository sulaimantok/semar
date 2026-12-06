package proxmox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/contracttest"
	"github.com/sulaimantok/semar/internal/driver/httpx"
)

func newPowerDriver(t *testing.T, endpoints ...string) *Driver {
	t.Helper()
	cfg, err := ConfigFromSecret(Config{Endpoints: endpoints, EnablePower: true},
		map[string]string{SecretTokenID: "semar@pve!discovery", SecretTokenSecret: "s3cret"}) //nolint:gosec // G101: test fixture
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPowerContract(t *testing.T) {
	srv := httptest.NewServer(&fakePVE{t: t})
	t.Cleanup(srv.Close)
	contracttest.RunPower(t, func(t *testing.T) contract.CloudDriver { return newPowerDriver(t, srv.URL) })
}

func TestPowerOptInDisabled(t *testing.T) {
	f := &fakePVE{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	d := newDriver(t, srv.URL)
	if d.Capabilities().PowerOperations {
		t.Fatal("default Proxmox driver advertised PowerOperations=true")
	}
	if _, ok := contract.SupportsPower(d); ok {
		t.Fatal("contract.SupportsPower returned true with EnablePower=false")
	}
	if _, err := d.PowerAction(context.Background(), "100", contract.PowerStop); !errors.Is(err, contract.ErrPowerUnsupported) {
		t.Fatalf("PowerAction with EnablePower=false: got %v, want ErrPowerUnsupported", err)
	}
	if f.calls.Load() != 0 {
		t.Fatalf("HTTP calls = %d, want 0 when power is disabled", f.calls.Load())
	}
}

func TestPowerQEMUAndLXCPaths(t *testing.T) {
	f := &fakePVE{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	fixedNow := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	d := newPowerDriver(t, srv.URL)
	d.cfg.Now = func() time.Time { return fixedNow }
	ctx := context.Background()

	res, err := d.PowerAction(ctx, "101", contract.PowerStart)
	if err != nil || !res.Changed || res.Status != contract.VMRunning || !res.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("qemu start = %+v, %v", res, err)
	}
	res, err = d.PowerAction(ctx, "100", contract.PowerReboot)
	if err != nil || !res.Changed || res.Status != contract.VMRunning {
		t.Fatalf("qemu reboot = %+v, %v", res, err)
	}
	res, err = d.PowerAction(ctx, "100", contract.PowerStop)
	if err != nil || !res.Changed || res.Status != contract.VMStopped {
		t.Fatalf("qemu stop = %+v, %v", res, err)
	}
	res, err = d.PowerAction(ctx, "200", contract.PowerStop)
	if err != nil || !res.Changed || res.Status != contract.VMStopped {
		t.Fatalf("lxc stop = %+v, %v", res, err)
	}
	res, err = d.PowerAction(ctx, "200", contract.PowerStart)
	if err != nil || !res.Changed || res.Status != contract.VMRunning {
		t.Fatalf("lxc start = %+v, %v", res, err)
	}
	// Templates must not be actionable as VMs.
	if _, err := d.PowerAction(ctx, "9000", contract.PowerStart); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("template power = %v, want ErrNotFound", err)
	}

	wantPaths := []string{
		"/nodes/pve1/qemu/101/status/start",
		"/nodes/pve1/qemu/100/status/reboot",
		"/nodes/pve1/qemu/100/status/stop",
		"/nodes/pve1/lxc/200/status/stop",
		"/nodes/pve1/lxc/200/status/start",
	}
	if !slices.Equal(f.powerPaths, wantPaths) {
		t.Fatalf("power paths = %v, want %v", f.powerPaths, wantPaths)
	}
}

func TestPowerHTTPStatusMappingFailoverAndRedaction(t *testing.T) {
	f := &fakePVE{t: t}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(down.Close)
	up := httptest.NewServer(f)
	t.Cleanup(up.Close)

	// Failover from 502 node to healthy node
	d := newPowerDriver(t, down.URL, up.URL)
	ctx := context.Background()
	if res, err := d.PowerAction(ctx, "101", contract.PowerStart); err != nil || !res.Changed {
		t.Fatalf("failover power start = %+v, %v", res, err)
	}

	// Locked VM (102) -> ErrInvalidVMState before calling POST
	if _, err := d.PowerAction(ctx, "102", contract.PowerStop); !errors.Is(err, contract.ErrInvalidVMState) {
		t.Fatalf("locked VM: got %v, want ErrInvalidVMState", err)
	}

	if _, err := d.PowerAction(ctx, "999", contract.PowerStart); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("404: got %v, want ErrNotFound", err)
	}

	// 409 Conflict must not retry the mutation on another cluster node.
	var secondNodeCalled bool
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		secondNodeCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(second.Close)
	f.powerHook = func(*http.Request) (int, any) {
		return http.StatusConflict, map[string]any{"message": "VM is locked"}
	}
	dConflict := newPowerDriver(t, up.URL, second.URL)
	if _, err := dConflict.PowerAction(ctx, "100", contract.PowerStop); !errors.Is(err, contract.ErrInvalidVMState) {
		t.Fatalf("409: got %v, want ErrInvalidVMState", err)
	}
	if secondNodeCalled {
		t.Fatal("409 Conflict triggered failover to second node")
	}

	// 401 and 403 -> redacted ErrUnauthorized without leaking API token
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		f.powerHook = func(*http.Request) (int, any) {
			return code, map[string]any{"message": "bad token " + token}
		}
		_, err := d.PowerAction(ctx, "100", contract.PowerStop)
		if !errors.Is(err, contract.ErrUnauthorized) {
			t.Fatalf("HTTP %d: got %v, want ErrUnauthorized", code, err)
		}
		if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "semar@pve!discovery") {
			t.Fatalf("HTTP %d leaked API token in error: %q", code, err.Error())
		}
	}

	// 500 echoing token in body -> ErrUnavailable with token redacted
	f.powerHook = func(*http.Request) (int, any) {
		return http.StatusInternalServerError, map[string]any{"message": "boom with " + token}
	}
	_, err := d.PowerAction(ctx, "100", contract.PowerStop)
	if !errors.Is(err, contract.ErrUnavailable) || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "semar@pve!discovery") {
		t.Fatalf("500 secret redaction failed: %v", err)
	}
}

func TestPowerRejectsTraversalAndInvalidInputs(t *testing.T) {
	f := &fakePVE{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	d := newPowerDriver(t, srv.URL)
	ctx := context.Background()

	// Invalid or traversal VMIDs rejected before any HTTP call
	for _, badVMID := range []string{
		"",
		"0",
		"-1",
		"+100",
		"abc",
		"../100",
		"100/../200",
		"100/status",
		`100\evil`,
		"100?a=1",
		"100#frag",
		"100 ",
	} {
		if _, err := d.PowerAction(ctx, badVMID, contract.PowerStart); !errors.Is(err, contract.ErrNotFound) {
			t.Errorf("badVMID %q: got %v, want ErrNotFound", badVMID, err)
		}
	}
	if f.calls.Load() != 0 {
		t.Fatalf("invalid VMIDs triggered %d HTTP calls, want 0", f.calls.Load())
	}

	// Malicious node name from cluster resources rejected before POST /nodes/...
	for _, badNode := range []string{"", ".", "..", "../pve1", "pve1/../pve2", "pve1/evil", `pve1\evil`, "pve1?x=1", "pve1#frag", "-bad", "bad-"} {
		f.resourcesHook = func() []map[string]any {
			return []map[string]any{{"id": "qemu/100", "type": "qemu", "vmid": 100, "node": badNode, "status": "stopped"}}
		}
		if _, err := d.PowerAction(ctx, "100", contract.PowerStart); err == nil {
			t.Errorf("badNode %q accepted, want error", badNode)
		}
	}
	if len(f.powerPaths) != 0 {
		t.Fatalf("malicious node names triggered POST calls: %v", f.powerPaths)
	}
}

func TestPowerTLSPinning(t *testing.T) {
	f := &fakePVE{t: t}
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)

	sum := sha256.Sum256(srv.Certificate().Raw)
	pin := strings.Join(splitEvery(strings.ToUpper(hex.EncodeToString(sum[:])), 2), ":")

	pinnedClient, err := httpx.Client(0, pin)
	if err != nil {
		t.Fatal(err)
	}
	d := newPowerDriver(t, srv.URL)
	d.cfg.HTTPClient = pinnedClient
	if res, err := d.PowerAction(context.Background(), "101", contract.PowerStart); err != nil || !res.Changed {
		t.Fatalf("pinned TLS power start = %+v, %v", res, err)
	}

	wrongClient, err := httpx.Client(0, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	dWrong := newPowerDriver(t, srv.URL)
	dWrong.cfg.HTTPClient = wrongClient
	beforeCalls := f.calls.Load()
	if _, err := dWrong.PowerAction(context.Background(), "100", contract.PowerStop); !errors.Is(err, contract.ErrUnavailable) {
		t.Fatalf("TLS pin mismatch: got %v, want ErrUnavailable", err)
	}
	if f.calls.Load() != beforeCalls {
		t.Fatalf("TLS pin mismatch reached server (%d -> %d)", beforeCalls, f.calls.Load())
	}

	unpinnedClient, err := httpx.Client(0, "")
	if err != nil {
		t.Fatal(err)
	}
	dUnpinned := newPowerDriver(t, srv.URL)
	dUnpinned.cfg.HTTPClient = unpinnedClient
	if _, err := dUnpinned.PowerAction(context.Background(), "100", contract.PowerStop); err == nil {
		t.Fatal("self-signed TLS server accepted without pin")
	}
}
