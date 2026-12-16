package openstack

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/httpx"
)

var novaPowerPayloads = map[contract.PowerAction]any{
	contract.PowerStart:  map[string]any{"os-start": nil},
	contract.PowerStop:   map[string]any{"os-stop": nil},
	contract.PowerReboot: map[string]any{"reboot": map[string]string{"type": "SOFT"}},
}

// PowerAction implements contract.PowerDriver via Nova server actions when
// EnablePower is explicitly opted in.
func (d *Driver) PowerAction(ctx context.Context, vmExternalID string, action contract.PowerAction) (contract.PowerResult, error) {
	if !d.cfg.EnablePower {
		return contract.PowerResult{}, contract.ErrPowerUnsupported
	}
	if err := ctx.Err(); err != nil {
		return contract.PowerResult{}, err
	}
	if !action.Valid() {
		return contract.PowerResult{}, fmt.Errorf("%q: %w", action, contract.ErrInvalidPowerAction)
	}
	if err := validateServerID(vmExternalID); err != nil {
		return contract.PowerResult{}, err
	}

	op := "nova power " + string(action)
	v, err := d.discoverVersions(ctx)
	if err != nil {
		return contract.PowerResult{}, httpx.SanitizeError(op, err, d.secrets()...)
	}
	mv := computeHeader(minVersion(v.compute, maxComputeServers))
	serverPath := "/servers/" + url.PathEscape(vmExternalID)

	var srv struct {
		Server struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"server"`
	}
	if err := d.call(ctx, "compute", serverPath, mv, &srv); err != nil {
		return contract.PowerResult{}, httpx.SanitizeError(op, err, d.secrets()...)
	}

	next, changed, err := contract.TransitionPower(vmStatus(srv.Server.Status), action)
	if err != nil {
		return contract.PowerResult{}, err
	}
	if !changed {
		return contract.PowerResult{
			Status:    next,
			Changed:   false,
			UpdatedAt: d.now().UTC(),
		}, nil
	}

	if err := d.send(ctx, http.MethodPost, "compute", serverPath+"/action", mv, novaPowerPayloads[action], nil); err != nil {
		return contract.PowerResult{}, httpx.SanitizeError(op, err, d.secrets()...)
	}
	return contract.PowerResult{
		Status:    next,
		Changed:   true,
		UpdatedAt: d.now().UTC(),
	}, nil
}

func (d *Driver) now() time.Time {
	if d.cfg.Now != nil {
		return d.cfg.Now()
	}
	return time.Now()
}

func validateServerID(id string) error {
	if id == "" || id == "." || id == ".." || strings.Contains(id, "..") {
		return fmt.Errorf("invalid server id: %w", contract.ErrNotFound)
	}
	if strings.ContainsAny(id, `/\?#%`) {
		return fmt.Errorf("invalid server id: %w", contract.ErrNotFound)
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return fmt.Errorf("invalid server id: %w", contract.ErrNotFound)
		}
	}
	return nil
}

func (d *Driver) secrets() []string {
	d.mu.Lock()
	tok := ""
	if d.tok != nil {
		tok = d.tok.value
	}
	d.mu.Unlock()
	return []string{d.cfg.ApplicationCredentialSecret, d.cfg.Password, tok}
}
