package fake

import (
	"context"
	"fmt"

	"github.com/sulaimantok/semar/internal/driver/contract"
)

// PowerAction implements contract.PowerDriver with deterministic state
// transitions and idempotency for start/stop.
func (d *Driver) PowerAction(ctx context.Context, vmID string, action contract.PowerAction) (contract.PowerResult, error) {
	if err := ctx.Err(); err != nil {
		return contract.PowerResult{}, err
	}
	if !action.Valid() {
		return contract.PowerResult{}, fmt.Errorf("%q: %w", action, contract.ErrInvalidPowerAction)
	}
	if err := d.inject(ctx, "power "+string(action)); err != nil {
		return contract.PowerResult{}, err
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	vm, ok := d.vms[vmID]
	if !ok {
		return contract.PowerResult{}, fmt.Errorf("vm %s: %w", vmID, contract.ErrNotFound)
	}

	next, changed, err := transitionPower(vm.Status, action)
	if err != nil {
		return contract.PowerResult{}, err
	}
	if changed {
		vm.Status = next
		vm.UpdatedAt = d.now()
		d.vms[vmID] = vm
	}
	return contract.PowerResult{
		Status:    vm.Status,
		Changed:   changed,
		UpdatedAt: vm.UpdatedAt,
	}, nil
}

func transitionPower(current contract.VMStatus, action contract.PowerAction) (contract.VMStatus, bool, error) {
	switch action {
	case contract.PowerStart:
		switch current {
		case contract.VMRunning:
			return contract.VMRunning, false, nil
		case contract.VMStopped, contract.VMPaused:
			return contract.VMRunning, true, nil
		}
	case contract.PowerStop:
		switch current {
		case contract.VMStopped:
			return contract.VMStopped, false, nil
		case contract.VMRunning, contract.VMPaused:
			return contract.VMStopped, true, nil
		}
	case contract.PowerReboot:
		if current == contract.VMRunning {
			return contract.VMRunning, true, nil
		}
	}
	return "", false, fmt.Errorf("cannot %s vm in state %q: %w", action, current, contract.ErrInvalidVMState)
}
