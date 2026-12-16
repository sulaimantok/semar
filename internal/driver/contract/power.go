package contract

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// PowerAction is a VM day-2 power lifecycle operation.
type PowerAction string

const (
	PowerStart  PowerAction = "start"
	PowerStop   PowerAction = "stop"
	PowerReboot PowerAction = "reboot"
)

// Valid reports whether a is a supported Phase 2 v1 power action.
func (a PowerAction) Valid() bool {
	return a == PowerStart || a == PowerStop || a == PowerReboot
}

// PowerResult describes the VM power state after a PowerAction call.
type PowerResult struct {
	Status    VMStatus
	Changed   bool
	UpdatedAt time.Time
}

// PowerDriver is an optional interface implemented by drivers that support
// VM power lifecycle mutations without altering the read-only CloudDriver contract.
type PowerDriver interface {
	PowerAction(ctx context.Context, vmExternalID string, action PowerAction) (PowerResult, error)
}

var (
	// ErrPowerUnsupported is returned when a driver does not support VM power operations.
	ErrPowerUnsupported = errors.New("provider: power operations not supported")
	// ErrInvalidPowerAction is returned for an unrecognized PowerAction.
	ErrInvalidPowerAction = errors.New("provider: invalid power action")
	// ErrInvalidVMState is returned when a VM cannot accept the requested power action.
	ErrInvalidVMState = errors.New("provider: invalid VM state for power action")
)

// SupportsPower returns the PowerDriver interface when d both implements
// PowerDriver and advertises PowerOperations in its Capabilities.
func SupportsPower(d CloudDriver) (PowerDriver, bool) {
	if d == nil || !d.Capabilities().PowerOperations {
		return nil, false
	}
	pd, ok := d.(PowerDriver)
	return pd, ok
}

// TransitionPower computes the target VMStatus and whether a state mutation is
// required for action given the VM's current status (ADR-0008).
func TransitionPower(current VMStatus, action PowerAction) (VMStatus, bool, error) {
	if !action.Valid() {
		return "", false, fmt.Errorf("%q: %w", action, ErrInvalidPowerAction)
	}
	switch action {
	case PowerStart:
		switch current {
		case VMRunning:
			return VMRunning, false, nil
		case VMStopped, VMPaused:
			return VMRunning, true, nil
		}
	case PowerStop:
		switch current {
		case VMStopped:
			return VMStopped, false, nil
		case VMRunning, VMPaused:
			return VMStopped, true, nil
		}
	case PowerReboot:
		if current == VMRunning {
			return VMRunning, true, nil
		}
	}
	return "", false, fmt.Errorf("cannot %s vm in state %q: %w", action, current, ErrInvalidVMState)
}
