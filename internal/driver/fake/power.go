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

	next, changed, err := contract.TransitionPower(vm.Status, action)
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
