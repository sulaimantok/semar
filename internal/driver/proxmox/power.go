package proxmox

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/httpx"
)

var pveNodePattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

// PowerAction implements contract.PowerDriver via PVE node status endpoints
// when EnablePower is explicitly opted in.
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
	vmid, err := parseVMID(vmExternalID)
	if err != nil {
		return contract.PowerResult{}, err
	}

	op := "proxmox power " + string(action)
	var rs []resource
	if err := d.get(ctx, "/cluster/resources?type=vm", &rs); err != nil {
		return contract.PowerResult{}, httpx.SanitizeError(op, err, d.secrets()...)
	}

	var target *resource
	for i := range rs {
		r := &rs[i]
		if (r.Type == "qemu" || r.Type == "lxc") && r.VMID == vmid && r.Template == 0 {
			target = r
			break
		}
	}
	if target == nil {
		return contract.PowerResult{}, fmt.Errorf("vm %d: %w", vmid, contract.ErrNotFound)
	}
	if err := validateNodeName(target.Node); err != nil {
		return contract.PowerResult{}, err
	}

	curStatus := vmStatus(*target)
	if target.Lock != "" && curStatus != contract.VMBuilding {
		curStatus = contract.VMBuilding
	}
	next, changed, err := contract.TransitionPower(curStatus, action)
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

	path := "/nodes/" + url.PathEscape(target.Node) + "/" + target.Type + "/" + strconv.Itoa(vmid) + "/status/" + string(action)
	if _, err := d.do(ctx, http.MethodPost, path, nil, nil); err != nil {
		return contract.PowerResult{}, httpx.SanitizeError(op, err, d.secrets()...)
	}
	return contract.PowerResult{
		Status:    next,
		Changed:   true,
		UpdatedAt: d.now().UTC(),
	}, nil
}

func parseVMID(raw string) (int, error) {
	if raw == "" {
		return 0, fmt.Errorf("invalid vm id: %w", contract.ErrNotFound)
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("invalid vm id: %w", contract.ErrNotFound)
		}
	}
	vmid, err := strconv.Atoi(raw)
	if err != nil || vmid <= 0 {
		return 0, fmt.Errorf("invalid vm id: %w", contract.ErrNotFound)
	}
	return vmid, nil
}

func validateNodeName(node string) error {
	if len(node) == 0 || len(node) > 253 || !pveNodePattern.MatchString(node) {
		return fmt.Errorf("invalid proxmox node name: %w", contract.ErrUnavailable)
	}
	return nil
}

func (d *Driver) now() time.Time {
	if d.cfg.Now != nil {
		return d.cfg.Now()
	}
	return time.Now()
}

func (d *Driver) secrets() []string {
	full := ""
	if d.cfg.TokenID != "" || d.cfg.TokenSecret != "" {
		full = "PVEAPIToken=" + d.cfg.TokenID + "=" + d.cfg.TokenSecret
	}
	return []string{full, d.cfg.TokenSecret, d.cfg.TokenID}
}
