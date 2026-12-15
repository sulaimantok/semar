package openstack

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/contracttest"
)

func TestPowerContract(t *testing.T) {
	c := newFakeCloud(t)
	c.servers = 6
	contracttest.RunPower(t, func(t *testing.T) contract.CloudDriver {
		return c.driver(t, func(cfg *Config) { cfg.EnablePower = true })
	})
}

func TestPowerOptInDisabled(t *testing.T) {
	c := newFakeCloud(t)
	d := c.driver(t)
	if d.Capabilities().PowerOperations {
		t.Fatal("default OpenStack driver advertised PowerOperations=true")
	}
	if _, ok := contract.SupportsPower(d); ok {
		t.Fatal("contract.SupportsPower returned true with EnablePower=false")
	}
	if _, err := d.PowerAction(context.Background(), "srv-00000", contract.PowerStart); !errors.Is(err, contract.ErrPowerUnsupported) {
		t.Fatalf("PowerAction with EnablePower=false: got %v, want ErrPowerUnsupported", err)
	}
	if c.auths.Load() != 0 {
		t.Fatalf("auth calls = %d, want 0 when power is disabled", c.auths.Load())
	}
}

func TestPowerPayloadsAndAccepted202(t *testing.T) {
	c := newFakeCloud(t)
	c.servers = 2 // srv-00000 is ACTIVE, srv-00001 is SHUTOFF
	fixedNow := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	var seenBodies []string
	var seenPaths []string
	c.actionHook = func(r *http.Request) (int, any) {
		var payload any
		_ = json.NewDecoder(r.Body).Decode(&payload)
		raw, _ := json.Marshal(payload)
		seenBodies = append(seenBodies, string(raw))
		seenPaths = append(seenPaths, r.URL.Path)
		return http.StatusAccepted, nil
	}

	d := c.driver(t, func(cfg *Config) {
		cfg.EnablePower = true
		cfg.Now = func() time.Time { return fixedNow }
	})
	ctx := context.Background()

	res, err := d.PowerAction(ctx, "srv-00001", contract.PowerStart)
	if err != nil || !res.Changed || res.Status != contract.VMRunning || !res.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("start = %+v, %v", res, err)
	}
	res, err = d.PowerAction(ctx, "srv-00000", contract.PowerStop)
	if err != nil || !res.Changed || res.Status != contract.VMStopped {
		t.Fatalf("stop = %+v, %v", res, err)
	}
	res, err = d.PowerAction(ctx, "srv-00000", contract.PowerReboot)
	if err != nil || !res.Changed || res.Status != contract.VMRunning {
		t.Fatalf("reboot = %+v, %v", res, err)
	}

	wantBodies := []string{
		`{"os-start":null}`,
		`{"os-stop":null}`,
		`{"reboot":{"type":"SOFT"}}`,
	}
	if strings.Join(seenBodies, "|") != strings.Join(wantBodies, "|") {
		t.Fatalf("Nova payloads = %v, want %v", seenBodies, wantBodies)
	}
	if seenPaths[0] != "/compute/v2.1/servers/srv-00001/action" || seenPaths[1] != "/compute/v2.1/servers/srv-00000/action" {
		t.Fatalf("Nova action paths = %v", seenPaths)
	}
}

func TestPowerHTTPStatusMappingAndSecretRedaction(t *testing.T) {
	c := newFakeCloud(t)
	c.servers = 2
	d := c.driver(t, func(cfg *Config) {
		cfg.EnablePower = true
		cfg.ApplicationCredentialSecret = "app-secret-never-leak"
	})
	ctx := context.Background()

	if _, err := d.PowerAction(ctx, "srv-missing", contract.PowerStart); !errors.Is(err, contract.ErrNotFound) {
		t.Fatalf("404: got %v, want ErrNotFound", err)
	}

	c.actionHook = func(*http.Request) (int, any) {
		return http.StatusConflict, map[string]any{"conflictingRequest": map[string]any{"message": "Instance is locked"}}
	}
	if _, err := d.PowerAction(ctx, "srv-00001", contract.PowerStart); !errors.Is(err, contract.ErrInvalidVMState) {
		t.Fatalf("409: got %v, want ErrInvalidVMState", err)
	}

	// Auth errors must drop provider error bodies that could echo tokens.
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		c.actionHook = func(*http.Request) (int, any) {
			return code, map[string]any{"error": map[string]any{"message": "bad token tok-1 tok-2 app-secret-never-leak"}}
		}
		_, err := d.PowerAction(ctx, "srv-00001", contract.PowerStart)
		if !errors.Is(err, contract.ErrUnauthorized) {
			t.Fatalf("HTTP %d: got %v, want ErrUnauthorized", code, err)
		}
		if strings.Contains(err.Error(), "tok-") || strings.Contains(err.Error(), "app-secret-never-leak") {
			t.Fatalf("HTTP %d leaked secret/token in error: %q", code, err.Error())
		}
	}

	// 500 echoing secret in message -> ErrUnavailable with secret scrubbed
	c.actionHook = func(*http.Request) (int, any) {
		return http.StatusInternalServerError, map[string]any{"computeFault": map[string]any{"message": "internal error for app-secret-never-leak"}}
	}
	_, err := d.PowerAction(ctx, "srv-00001", contract.PowerStart)
	if !errors.Is(err, contract.ErrUnavailable) || strings.Contains(err.Error(), "app-secret-never-leak") {
		t.Fatalf("500 secret redaction failed: %v", err)
	}

	// Keystone 401 with password secret echoed in body -> redacted ErrUnauthorized
	c2 := newFakeCloud(t)
	c2.authHook = func(map[string]any) (int, any) {
		return http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "bad password pw-secret-xyz"}}
	}
	d2 := c2.driver(t, func(cfg *Config) {
		cfg.EnablePower = true
		cfg.ApplicationCredentialID = ""
		cfg.ApplicationCredentialSecret = ""
		cfg.Username = "semar"
		cfg.Password = "pw-secret-xyz"
		cfg.UserDomainName = "Default"
		cfg.ProjectName = "proj-0"
	})
	_, err = d2.PowerAction(ctx, "srv-00000", contract.PowerStop)
	if !errors.Is(err, contract.ErrUnauthorized) || strings.Contains(err.Error(), "pw-secret-xyz") {
		t.Fatalf("keystone 401 redaction failed: %v", err)
	}
}

func TestPowerRejectsTraversalAndInvalidIDs(t *testing.T) {
	c := newFakeCloud(t)
	d := c.driver(t, func(cfg *Config) { cfg.EnablePower = true })
	ctx := context.Background()

	for _, badID := range []string{
		"",
		".",
		"..",
		"../srv-00000",
		"srv-00000/../other",
		"srv/00000",
		`srv\00000`,
		"srv-00000?force=true",
		"srv-00000#frag",
		"srv-00000%2f..",
		"srv 00000",
		"srv\n00000",
	} {
		if _, err := d.PowerAction(ctx, badID, contract.PowerStart); !errors.Is(err, contract.ErrNotFound) {
			t.Errorf("badID %q: got %v, want ErrNotFound", badID, err)
		}
	}
	if c.auths.Load() != 0 {
		t.Fatalf("invalid IDs triggered %d auth calls, want 0", c.auths.Load())
	}
}
