package labcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeOpenStack struct {
	srv            *httptest.Server
	noPlacement    bool
	denyPlacement  bool
	failNeutron    int
	failCinder     int
	failAuth       bool
	mu             sync.Mutex
	seenAllTenants []string
}

func newFakeOpenStack(t *testing.T) *fakeOpenStack {
	t.Helper()
	f := &fakeOpenStack{}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOpenStack) serve(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if r.Method == http.MethodPost && p == "/identity/v3/auth/tokens" {
		if f.failAuth {
			writeFakeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": map[string]any{"message": "invalid credentials for app-secret-value"},
			})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		authMap, _ := body["auth"].(map[string]any)
		ident, _ := authMap["identity"].(map[string]any)
		methods, _ := ident["methods"].([]any)
		if len(methods) == 1 && methods[0] == "password" {
			scope, _ := authMap["scope"].(map[string]any)
			if _, ok := scope["project"]; !ok {
				writeFakeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "project scope required"}})
				return
			}
		}

		ep := func(id, path string) []map[string]any {
			return []map[string]any{{"id": id, "interface": "public", "region_id": "RegionOne", "url": f.srv.URL + path}}
		}
		catalog := []map[string]any{
			{"type": "compute", "endpoints": ep("ep-compute", "/compute/v2.1")},
			{"type": "image", "endpoints": ep("ep-image", "/image")},
			{"type": "network", "endpoints": ep("ep-network", "/network")},
			{"type": "volumev3", "endpoints": ep("ep-volume", "/volume/v3/proj-1")},
		}
		if !f.noPlacement {
			catalog = append(catalog, map[string]any{"type": "placement", "endpoints": ep("ep-placement", "/placement")})
		}
		w.Header().Set("X-Subject-Token", "keystone-tok-secret-999")
		writeFakeJSON(w, http.StatusCreated, map[string]any{
			"token": map[string]any{
				"expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
				"catalog":    catalog,
			},
		})
		return
	}

	switch p {
	case "/volume/":
		writeFakeJSON(w, http.StatusMultipleChoices, map[string]any{"versions": []map[string]any{{"id": "v3.0", "status": "CURRENT", "version": "3.70"}}})
		return
	case "/image/":
		writeFakeJSON(w, http.StatusMultipleChoices, map[string]any{"versions": []map[string]any{{"id": "v2.16", "status": "CURRENT"}}})
		return
	case "/network/":
		writeFakeJSON(w, http.StatusOK, map[string]any{"versions": []map[string]any{{"id": "v2.0", "status": "CURRENT"}}})
		return
	}

	if r.Header.Get("X-Auth-Token") != "keystone-tok-secret-999" {
		writeFakeJSON(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "unauthorized"}})
		return
	}

	switch {
	case p == "/compute/v2.1":
		writeFakeJSON(w, http.StatusOK, map[string]any{"version": map[string]any{"id": "v2.1", "version": "2.96", "min_version": "2.1"}})
	case p == "/placement/":
		writeFakeJSON(w, http.StatusOK, map[string]any{"versions": []map[string]any{{"id": "v1.0", "max_version": "1.39", "min_version": "1.0"}}})
	case p == "/compute/v2.1/os-hypervisors/detail":
		writeFakeJSON(w, http.StatusOK, map[string]any{
			"hypervisors": []map[string]any{
				{"id": "11111111-1111-1111-1111-111111111111", "hypervisor_hostname": "cmp-arm", "state": "up", "cpu_info": map[string]any{"arch": "aarch64"}},
			},
		})
	case f.denyPlacement && strings.HasPrefix(p, "/placement/resource_providers/"):
		writeFakeJSON(w, http.StatusForbidden, map[string]any{"message": "forbidden"})
	case strings.HasPrefix(p, "/placement/resource_providers/") && strings.HasSuffix(p, "/inventories"):
		writeFakeJSON(w, http.StatusOK, map[string]any{
			"inventories": map[string]any{
				"VCPU":      map[string]any{"total": 32, "reserved": 0, "allocation_ratio": 4.0},
				"MEMORY_MB": map[string]any{"total": 65536, "reserved": 2048, "allocation_ratio": 1.0},
			},
		})
	case strings.HasPrefix(p, "/placement/resource_providers/") && strings.HasSuffix(p, "/usages"):
		writeFakeJSON(w, http.StatusOK, map[string]any{"usages": map[string]int{"VCPU": 8, "MEMORY_MB": 8192}})
	case strings.HasPrefix(p, "/placement/resource_providers/") && strings.HasSuffix(p, "/traits"):
		writeFakeJSON(w, http.StatusOK, map[string]any{"traits": []string{"HW_ARCH_AARCH64"}})
	case p == "/compute/v2.1/servers/detail":
		f.mu.Lock()
		f.seenAllTenants = append(f.seenAllTenants, r.URL.Query().Get("all_tenants"))
		f.mu.Unlock()
		writeFakeJSON(w, http.StatusOK, map[string]any{
			"servers": []map[string]any{
				{
					"id": "vm-1", "name": "arm-app", "status": "ACTIVE", "tenant_id": "proj-1",
					"OS-EXT-SRV-ATTR:hypervisor_hostname": "cmp-arm",
					"image":                               map[string]any{"id": "img-1"},
					"flavor":                              map[string]any{"vcpus": 4, "ram": 4096},
				},
			},
		})
	case p == "/image/v2/images":
		writeFakeJSON(w, http.StatusOK, map[string]any{
			"images": []map[string]any{{"id": "img-1", "name": "ubuntu-24.04-arm64", "owner": "proj-1", "hw_architecture": "aarch64"}},
		})
	case strings.HasPrefix(p, "/network/"):
		if f.failNeutron != 0 {
			writeFakeJSON(w, f.failNeutron, map[string]any{"message": "neutron error"})
			return
		}
		switch p {
		case "/network/v2.0/networks":
			writeFakeJSON(w, http.StatusOK, map[string]any{"networks": []map[string]any{{"id": "net-1", "name": "private", "project_id": "proj-1"}}})
		case "/network/v2.0/subnets":
			writeFakeJSON(w, http.StatusOK, map[string]any{"subnets": []map[string]any{{"id": "sub-1", "network_id": "net-1", "cidr": "10.0.0.0/24"}}})
		case "/network/v2.0/security-groups":
			writeFakeJSON(w, http.StatusOK, map[string]any{"security_groups": []map[string]any{{"id": "sg-1", "name": "default", "project_id": "proj-1"}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	case p == "/volume/v3/proj-1/volumes/detail":
		if f.failCinder != 0 {
			writeFakeJSON(w, f.failCinder, map[string]any{"message": "cinder error"})
			return
		}
		f.mu.Lock()
		f.seenAllTenants = append(f.seenAllTenants, r.URL.Query().Get("all_tenants"))
		f.mu.Unlock()
		writeFakeJSON(w, http.StatusOK, map[string]any{
			"volumes": []map[string]any{
				{"id": "vol-1", "name": "data", "size": 20, "os-vol-tenant-attr:tenant_id": "proj-1", "attachments": []map[string]any{{"server_id": "vm-1"}}},
			},
		})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type fakePVE struct {
	srv          *httptest.Server
	expectedAuth string
	failAgent    bool
	unhealthy    bool
}

func newFakePVE(t *testing.T, tokenID, tokenSecret string) *fakePVE {
	t.Helper()
	f := &fakePVE{expectedAuth: "PVEAPIToken=" + tokenID + "=" + tokenSecret}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakePVE) serve(w http.ResponseWriter, r *http.Request) {
	if f.unhealthy {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if r.Header.Get("Authorization") != f.expectedAuth {
		writeFakeJSON(w, http.StatusUnauthorized, map[string]any{"errors": map[string]string{"auth": "invalid token " + r.Header.Get("Authorization")}})
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/api2/json")
	switch p {
	case "/version":
		writePVEData(w, map[string]any{"version": "9.2.1", "release": "9.2"})
	case "/cluster/status":
		writePVEData(w, []map[string]any{
			{"type": "cluster", "name": "lab-pve"},
			{"type": "node", "name": "pve1", "ip": "192.0.2.11"},
			{"type": "node", "name": "pve2", "ip": "192.0.2.12"},
		})
	case "/cluster/resources":
		nodes := []map[string]any{
			{"id": "node/pve1", "type": "node", "node": "pve1", "status": "online", "maxcpu": 32, "maxmem": 128 << 30},
			{"id": "node/pve2", "type": "node", "node": "pve2", "status": "offline", "maxcpu": 16, "maxmem": 64 << 30},
		}
		if r.URL.Query().Get("type") == "node" {
			writePVEData(w, nodes)
			return
		}
		writePVEData(w, append(nodes,
			map[string]any{"id": "qemu/100", "type": "qemu", "vmid": 100, "name": "web-1", "node": "pve1", "status": "running", "maxcpu": 4, "maxmem": 8 << 30, "pool": "core"},
			map[string]any{"id": "qemu/9000", "type": "qemu", "vmid": 9000, "name": "ubuntu-tmpl", "node": "pve1", "status": "stopped", "maxcpu": 2, "maxmem": 2 << 30, "template": 1},
		))
	case "/nodes/pve1/status":
		writePVEData(w, map[string]any{"current-kernel": map[string]any{"machine": "x86_64"}})
	case "/nodes/pve1/qemu/100/agent/network-get-interfaces":
		if f.failAgent {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writePVEData(w, map[string]any{"result": []map[string]any{
			{"name": "lo", "ip-addresses": []map[string]any{{"ip-address": "127.0.0.1"}}},
			{"name": "eth0", "ip-addresses": []map[string]any{{"ip-address": "192.0.2.50"}}},
		}})
	case "/nodes/pve1/network":
		writePVEData(w, []map[string]any{{"iface": "vmbr0", "type": "bridge", "cidr": "192.0.2.0/24"}})
	case "/cluster/sdn/vnets":
		writePVEData(w, []map[string]any{{"vnet": "vnet10", "alias": "tenant-a"}})
	case "/nodes/pve1/qemu/100/config":
		writePVEData(w, map[string]any{"scsi0": "local-lvm:vm-100-disk-0,size=32G"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeFakeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writePVEData(w http.ResponseWriter, v any) {
	writeFakeJSON(w, http.StatusOK, map[string]any{"data": v})
}

func certSHA256(srv *httptest.Server) string {
	sum := sha256.Sum256(srv.Certificate().Raw)
	return hex.EncodeToString(sum[:])
}

func findCheck(t *testing.T, rep Report, id string) CheckResult {
	t.Helper()
	for _, c := range rep.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("missing check %q in report", id)
	return CheckResult{}
}

func assertNoSecrets(t *testing.T, rep Report, cfg Config, secrets ...string) {
	t.Helper()
	var humanBuf, jsonBuf, logBuf bytes.Buffer
	if err := WriteHuman(&humanBuf, rep); err != nil {
		t.Fatal(err)
	}
	if err := WriteJSON(&jsonBuf, rep); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	logger.Info("labcheck", "config", cfg, "config_str", fmt.Sprint(cfg))

	combined := humanBuf.String() + "\n" + jsonBuf.String() + "\n" + logBuf.String()
	for _, s := range secrets {
		if s == "" {
			continue
		}
		if strings.Contains(combined, s) {
			t.Fatalf("secret %q leaked in output/logs:\n%s", s, combined)
		}
	}
}

func TestRunHealthy(t *testing.T) {
	osCloud := newFakeOpenStack(t)
	pve1 := newFakePVE(t, "semar@pve!discovery", "pve-secret-token-xyz")
	pve2 := newFakePVE(t, "semar@pve!discovery", "pve-secret-token-xyz")

	cfg := Config{
		Provider: ProviderAll,
		Timeout:  5 * time.Second,
		OpenStack: OpenStackConfig{
			AuthURL:        osCloud.srv.URL + "/identity/v3",
			Region:         "RegionOne",
			Interface:      "public",
			TLSFingerprint: certSHA256(osCloud.srv),
			AllProjects:    true,
			AppCred:        &OpenStackAppCred{ID: "app-id-secret-123", Secret: "app-secret-value-456"},
			Password:       &OpenStackPasswordAuth{Username: "semar-reader", Password: "pw-secret-value-789", ProjectName: "service"},
		},
		Proxmox: ProxmoxConfig{ //nolint:gosec // G101: test fixture
			Endpoints:      []string{pve1.srv.URL, pve2.srv.URL},
			TLSFingerprint: certSHA256(pve1.srv),
			TokenID:        "semar@pve!discovery",
			TokenSecret:    "pve-secret-token-xyz",
		},
	}

	rep := Run(context.Background(), cfg)
	if rep.Status != StatusPass {
		var buf bytes.Buffer
		_ = WriteHuman(&buf, rep)
		t.Fatalf("expected pass, got %s:\n%s", rep.Status, buf.String())
	}
	if rep.Summary.Failed != 0 || rep.Summary.Skipped != 0 {
		t.Fatalf("unexpected summary counts: %+v", rep.Summary)
	}
	if got := findCheck(t, rep, "openstack.auth.app_credential").Status; got != StatusPass {
		t.Fatalf("openstack.auth.app_credential = %s", got)
	}
	if got := findCheck(t, rep, "openstack.auth.password").Status; got != StatusPass {
		t.Fatalf("openstack.auth.password = %s", got)
	}
	if got := findCheck(t, rep, "proxmox.tls_pin").Status; got != StatusPass {
		t.Fatalf("proxmox.tls_pin = %s", got)
	}
	if got := findCheck(t, rep, "proxmox.guest_agent_ips").Status; got != StatusPass {
		t.Fatalf("proxmox.guest_agent_ips = %s", got)
	}
	osCloud.mu.Lock()
	seenTenants := append([]string(nil), osCloud.seenAllTenants...)
	osCloud.mu.Unlock()
	if len(seenTenants) != 2 || seenTenants[0] != "1" || seenTenants[1] != "1" {
		t.Fatalf("expected all_tenants=1 on Nova and Cinder, got %v", seenTenants)
	}

	assertNoSecrets(t, rep, cfg,
		"app-id-secret-123", "app-secret-value-456", "pw-secret-value-789",
		"keystone-tok-secret-999", "semar@pve!discovery", "pve-secret-token-xyz",
	)

	osCloud.denyPlacement = true
	if c := findCheck(t, Run(context.Background(), cfg), "openstack.nova_placement"); c.Status != StatusFail || !strings.Contains(c.Error, "unauthorized") {
		t.Fatalf("refused Placement = %+v, want a failed check", c)
	}
}

func TestRunAuthFailure(t *testing.T) {
	osCloud := newFakeOpenStack(t)
	osCloud.failAuth = true
	pve := newFakePVE(t, "semar@pve!discovery", "expected-pve-secret")

	cfg := Config{
		Provider: ProviderAll,
		Timeout:  5 * time.Second,
		OpenStack: OpenStackConfig{
			AuthURL:        osCloud.srv.URL + "/identity/v3",
			Region:         "RegionOne",
			TLSFingerprint: certSHA256(osCloud.srv),
			AppCred:        &OpenStackAppCred{ID: "bad-app-id", Secret: "app-secret-value"},
		},
		Proxmox: ProxmoxConfig{ //nolint:gosec // G101: test fixture
			Endpoints:      []string{pve.srv.URL},
			TLSFingerprint: certSHA256(pve.srv),
			TokenID:        "semar@pve!discovery",
			TokenSecret:    "wrong-pve-secret-999",
		},
	}

	rep := Run(context.Background(), cfg)
	if rep.Status != StatusFail {
		t.Fatalf("expected fail, got %s", rep.Status)
	}
	if c := findCheck(t, rep, "openstack.auth.app_credential"); c.Status != StatusFail || !strings.Contains(c.Error, "unauthorized") {
		t.Fatalf("unexpected openstack auth result: %+v", c)
	}
	if c := findCheck(t, rep, "openstack.nova_placement"); c.Status != StatusSkip {
		t.Fatalf("expected skipped downstream openstack check, got %s", c.Status)
	}
	if c := findCheck(t, rep, "proxmox.tls_pin"); c.Status != StatusPass {
		t.Fatalf("expected tls_pin pass before 401, got %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.auth"); c.Status != StatusFail || !strings.Contains(c.Error, "unauthorized") {
		t.Fatalf("unexpected proxmox auth result: %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.cluster_resources"); c.Status != StatusSkip {
		t.Fatalf("expected skipped downstream proxmox check, got %s", c.Status)
	}

	assertNoSecrets(t, rep, cfg, "bad-app-id", "app-secret-value", "wrong-pve-secret-999", "semar@pve!discovery")
}

func TestRunTLSPinMismatch(t *testing.T) {
	osCloud := newFakeOpenStack(t)
	pve := newFakePVE(t, "semar@pve!discovery", "pve-secret-token")
	wrongPin := strings.Repeat("0", 64)

	cfg := Config{
		Provider: ProviderAll,
		Timeout:  5 * time.Second,
		OpenStack: OpenStackConfig{
			AuthURL:        osCloud.srv.URL + "/identity/v3",
			Region:         "RegionOne",
			TLSFingerprint: wrongPin,
			AppCred:        &OpenStackAppCred{ID: "app-id", Secret: "app-secret"},
		},
		Proxmox: ProxmoxConfig{ //nolint:gosec // G101: test fixture
			Endpoints:      []string{pve.srv.URL},
			TLSFingerprint: wrongPin,
			TokenID:        "semar@pve!discovery",
			TokenSecret:    "pve-secret-token",
		},
	}

	rep := Run(context.Background(), cfg)
	if rep.Status != StatusFail {
		t.Fatalf("expected fail on TLS pin mismatch, got %s", rep.Status)
	}
	if c := findCheck(t, rep, "openstack.auth.app_credential"); c.Status != StatusFail || !strings.Contains(c.Error, "tls_pin_mismatch") {
		t.Fatalf("expected openstack tls_pin_mismatch, got %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.tls_pin"); c.Status != StatusFail || !strings.Contains(c.Error, "tls_pin_mismatch") {
		t.Fatalf("expected proxmox tls_pin_mismatch, got %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.auth"); c.Status != StatusSkip {
		t.Fatalf("expected proxmox.auth skipped on TLS mismatch, got %s", c.Status)
	}
	assertNoSecrets(t, rep, cfg, "app-secret", "pve-secret-token", "semar@pve!discovery")
}

func TestRunPartialProviderFailureAndFailover(t *testing.T) {
	osCloud := newFakeOpenStack(t)
	osCloud.noPlacement = true
	osCloud.failNeutron = http.StatusForbidden

	pveDown := newFakePVE(t, "semar@pve!discovery", "pve-secret-token")
	pveDown.unhealthy = true
	pveUp := newFakePVE(t, "semar@pve!discovery", "pve-secret-token")
	pveUp.failAgent = true

	cfg := Config{
		Provider: ProviderAll,
		Timeout:  5 * time.Second,
		OpenStack: OpenStackConfig{
			AuthURL:        osCloud.srv.URL + "/identity/v3",
			Region:         "RegionOne",
			TLSFingerprint: certSHA256(osCloud.srv),
			AppCred:        &OpenStackAppCred{ID: "app-id", Secret: "app-secret"},
		},
		Proxmox: ProxmoxConfig{ //nolint:gosec // G101: test fixture
			Endpoints:      []string{pveDown.srv.URL, pveUp.srv.URL},
			TLSFingerprint: certSHA256(pveUp.srv),
			TokenID:        "semar@pve!discovery",
			TokenSecret:    "pve-secret-token",
		},
	}

	rep := Run(context.Background(), cfg)
	if rep.Status != StatusFail {
		t.Fatalf("expected overall fail on partial provider failure, got %s", rep.Status)
	}
	if c := findCheck(t, rep, "openstack.nova_placement"); c.Status != StatusFail {
		t.Fatalf("expected Placement failure when absent from catalog, got %+v", c)
	}
	if c := findCheck(t, rep, "openstack.neutron"); c.Status != StatusFail || !strings.Contains(c.Error, "unauthorized") {
		t.Fatalf("expected Neutron 403 failure, got %+v", c)
	}
	if c := findCheck(t, rep, "openstack.cinder"); c.Status != StatusPass {
		t.Fatalf("expected Cinder pass despite Neutron failure, got %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.failover"); c.Status != StatusPass {
		t.Fatalf("expected proxmox failover pass with 1/2 endpoints up, got %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.cluster_resources"); c.Status != StatusPass {
		t.Fatalf("expected proxmox cluster_resources pass via failover, got %+v", c)
	}
	if c := findCheck(t, rep, "proxmox.guest_agent_ips"); c.Status != StatusFail {
		t.Fatalf("expected proxmox guest_agent_ips failure when agent returns 500, got %+v", c)
	}
}

func TestLoadConfigSecretFilesAndURLValidation(t *testing.T) {
	dir := t.TempDir()
	osFile := filepath.Join(dir, "os-appcred.json")
	pwFile := filepath.Join(dir, "os-password.json")
	pveFile := filepath.Join(dir, "pve.json")

	if err := os.WriteFile(osFile, []byte(`{"application_credential_id":"ac-1","application_credential_secret":"ac-sec","all_projects":"true"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pwFile, []byte(`{"username":"reader","password":"pw-sec","project_name":"ops"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pveFile, []byte(`{"token_id":"semar@pve!ro","token_secret":"pve-sec"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	env := map[string]string{
		"SEMAR_LAB_OS_AUTH_URL":             "https://keystone.lab.local:5000/v3/",
		"SEMAR_LAB_OS_REGION":               "RegionOne",
		"SEMAR_LAB_OS_SECRET_FILE":          osFile,
		"SEMAR_LAB_OS_PASSWORD_SECRET_FILE": pwFile,
		"SEMAR_LAB_PVE_ENDPOINTS":           "https://pve1.lab.local:8006/, https://pve2.lab.local:8006",
		"SEMAR_LAB_PVE_SECRET_FILE":         pveFile,
	}
	cfg, err := LoadConfig(func(k string) string { return env[k] }, Overrides{})
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if !cfg.OpenStack.AllProjects || cfg.OpenStack.AppCred == nil || cfg.OpenStack.Password == nil {
		t.Fatalf("unexpected OpenStack config: %+v", cfg.OpenStack)
	}
	if len(cfg.Proxmox.Endpoints) != 2 || cfg.Proxmox.TokenID != "semar@pve!ro" {
		t.Fatalf("unexpected Proxmox config: %+v", cfg.Proxmox)
	}

	mixedFile := filepath.Join(dir, "mixed.json")
	if err := os.WriteFile(mixedFile, []byte(`{"application_credential_id":"ac-1","username":"reader"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(func(k string) string {
		if k == "SEMAR_LAB_OS_SECRET_FILE" {
			return mixedFile
		}
		return ""
	}, Overrides{}); err == nil {
		t.Fatal("expected error when secret file mixes app_cred and password")
	}

	if _, err := LoadConfig(func(k string) string {
		if k == "SEMAR_LAB_OS_AUTH_URL" {
			return "https://admin:topsecret@keystone.lab.local:5000/v3"
		}
		return ""
	}, Overrides{}); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("expected embedded URL credential rejection without echoing secret, got %v", err)
	}

	if _, err := LoadConfig(func(k string) string {
		if k == "SEMAR_LAB_PVE_ENDPOINTS" {
			return "https://root:topsecret@pve.lab.local:8006"
		}
		return ""
	}, Overrides{}); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("expected embedded Proxmox URL credential rejection without echoing secret, got %v", err)
	}
}
