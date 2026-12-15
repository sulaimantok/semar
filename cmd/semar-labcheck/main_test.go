package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sulaimantok/semar/internal/labcheck"
)

func TestCLIRejectsSecretFlagsAndHandlesExitCodes(t *testing.T) {
	var stdout, stderr bytes.Buffer

	// Unconfigured run skips all suites and exits 2.
	code := run(nil, func(string) string { return "" }, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit 2 when all checks skipped, got %d (stderr=%s)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "[SKIP]") {
		t.Fatalf("expected [SKIP] in human output, got:\n%s", stdout.String())
	}

	// Secret flags must not exist on the CLI.
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"--password=supersecret"}, func(string) string { return "" }, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit 1 on unknown --password flag, got %d", code)
	}

	// Valid JSON output against a minimal PVE endpoint.
	pve := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=semar@pve!ro=toksec" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		p := strings.TrimPrefix(r.URL.Path, "/api2/json")
		switch p {
		case "/version":
			_, _ = w.Write([]byte(`{"data":{"version":"9.2.1"}}`))
		case "/cluster/status":
			_, _ = w.Write([]byte(`{"data":[{"type":"node","name":"pve","ip":"192.0.2.5"}]}`))
		case "/cluster/resources":
			_, _ = w.Write([]byte(`{"data":[{"id":"node/pve","type":"node","node":"pve","status":"online","maxcpu":8,"maxmem":17179869184}]}`))
		case "/nodes/pve/status":
			_, _ = w.Write([]byte(`{"data":{"current-kernel":{"machine":"x86_64"}}}`))
		case "/nodes/pve/network":
			_, _ = w.Write([]byte(`{"data":[{"iface":"vmbr0","type":"bridge"}]}`))
		case "/cluster/sdn/vnets":
			w.WriteHeader(http.StatusNotImplemented)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer pve.Close()

	env := map[string]string{ //nolint:gosec // G101: test fixture
		"SEMAR_LAB_PVE_ENDPOINTS":    pve.URL,
		"SEMAR_LAB_PVE_TOKEN_ID":     "semar@pve!ro",
		"SEMAR_LAB_PVE_TOKEN_SECRET": "toksec",
	}
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"--provider", "proxmox", "--json"}, func(k string) string { return env[k] }, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), "toksec") || strings.Contains(stdout.String(), "semar@pve!ro") {
		t.Fatalf("secret leaked in JSON stdout:\n%s", stdout.String())
	}
	var rep labcheck.Report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout.String())
	}
	if rep.Status != labcheck.StatusPass {
		t.Fatalf("expected pass status in JSON, got %s", rep.Status)
	}
}
