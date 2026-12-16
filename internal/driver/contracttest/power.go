package contracttest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
)

// RunPower verifies the optional Phase 2 PowerDriver contract against drivers
// built by newDriver. Drivers without power support are skipped.
func RunPower(t *testing.T, newDriver Factory) {
	t.Helper()

	t.Run("CapabilityMatchesInterface", func(t *testing.T) {
		d := newDriver(t)
		_, implements := d.(contract.PowerDriver)
		advertises := d.Capabilities().PowerOperations
		if implements != advertises {
			t.Fatalf("PowerDriver implementation (%v) disagrees with Capabilities.PowerOperations (%v)", implements, advertises)
		}
	})

	t.Run("LifecycleAndIdempotency", func(t *testing.T) {
		d := newDriver(t)
		pd, ok := contract.SupportsPower(d)
		if !ok {
			t.Skip("driver does not support PowerDriver")
		}
		ctx := context.Background()
		vmID := findVMWithStatus(t, d, contract.VMRunning)
		if vmID == "" {
			t.Skip("no running VM in driver inventory")
		}

		res, err := pd.PowerAction(ctx, vmID, contract.PowerStart)
		if err != nil {
			t.Fatalf("idempotent start on running VM: %v", err)
		}
		if res.Status != contract.VMRunning || res.Changed {
			t.Fatalf("idempotent start = %+v, want running with Changed=false", res)
		}

		res, err = pd.PowerAction(ctx, vmID, contract.PowerReboot)
		if err != nil {
			t.Fatalf("reboot running VM: %v", err)
		}
		if res.Status != contract.VMRunning || !res.Changed {
			t.Fatalf("reboot = %+v, want running with Changed=true", res)
		}

		res, err = pd.PowerAction(ctx, vmID, contract.PowerStop)
		if err != nil {
			t.Fatalf("stop running VM: %v", err)
		}
		if res.Status != contract.VMStopped || !res.Changed {
			t.Fatalf("stop = %+v, want stopped with Changed=true", res)
		}
		assertVMStatus(t, d, vmID, contract.VMStopped)

		res, err = pd.PowerAction(ctx, vmID, contract.PowerStop)
		if err != nil {
			t.Fatalf("idempotent stop on stopped VM: %v", err)
		}
		if res.Status != contract.VMStopped || res.Changed {
			t.Fatalf("idempotent stop = %+v, want stopped with Changed=false", res)
		}

		if _, err := pd.PowerAction(ctx, vmID, contract.PowerReboot); !errors.Is(err, contract.ErrInvalidVMState) {
			t.Fatalf("reboot stopped VM: got %v, want ErrInvalidVMState", err)
		}

		res, err = pd.PowerAction(ctx, vmID, contract.PowerStart)
		if err != nil {
			t.Fatalf("start stopped VM: %v", err)
		}
		if res.Status != contract.VMRunning || !res.Changed {
			t.Fatalf("start = %+v, want running with Changed=true", res)
		}
		assertVMStatus(t, d, vmID, contract.VMRunning)
	})

	t.Run("UnknownVMAndInvalidAction", func(t *testing.T) {
		d := newDriver(t)
		pd, ok := contract.SupportsPower(d)
		if !ok {
			t.Skip("driver does not support PowerDriver")
		}
		ctx := context.Background()
		if _, err := pd.PowerAction(ctx, "does-not-exist", contract.PowerStart); !errors.Is(err, contract.ErrNotFound) {
			t.Fatalf("unknown VM: got %v, want ErrNotFound", err)
		}
		if _, err := pd.PowerAction(ctx, "does-not-exist", contract.PowerAction("hibernate")); !errors.Is(err, contract.ErrInvalidPowerAction) {
			t.Fatalf("invalid action: got %v, want ErrInvalidPowerAction", err)
		}
	})

	t.Run("HonoursCanceledContext", func(t *testing.T) {
		d := newDriver(t)
		pd, ok := contract.SupportsPower(d)
		if !ok {
			t.Skip("driver does not support PowerDriver")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		done := make(chan error, 1)
		go func() {
			_, err := pd.PowerAction(ctx, "any", contract.PowerStart)
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("PowerAction with canceled ctx: got %v, want context.Canceled", err)
			}
		case <-time.After(cancelDeadline):
			t.Fatalf("PowerAction ignored canceled context for %s", cancelDeadline)
		}
	})
}

func findVMWithStatus(t *testing.T, d contract.CloudDriver, want contract.VMStatus) string {
	t.Helper()
	for _, vm := range mustListVMs(t, d) {
		if vm.Status == want {
			return vm.ExternalID
		}
	}
	return ""
}

func assertVMStatus(t *testing.T, d contract.CloudDriver, vmID string, want contract.VMStatus) {
	t.Helper()
	for _, vm := range mustListVMs(t, d) {
		if vm.ExternalID == vmID {
			if vm.Status != want {
				t.Fatalf("vm %s status = %q, want %q", vmID, vm.Status, want)
			}
			return
		}
	}
	t.Fatalf("vm %s disappeared from ListVMs", vmID)
}
