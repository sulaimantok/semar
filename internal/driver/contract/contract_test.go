package contract

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestNormalizeArch(t *testing.T) {
	cases := map[string]Arch{
		"x86_64":   ArchAMD64,
		"AMD64":    ArchAMD64,
		" aarch64": ArchARM64,
		"arm64":    ArchARM64,
		"ppc64le":  ArchUnknown,
		"":         ArchUnknown,
	}
	for in, want := range cases {
		if got := NormalizeArch(in); got != want {
			t.Errorf("NormalizeArch(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsRetryable(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{fmt.Errorf("list servers: %w", ErrUnavailable), true},
		{fmt.Errorf("list servers: %w", ErrRateLimited), true},
		{context.DeadlineExceeded, true},
		{fmt.Errorf("auth: %w", ErrUnauthorized), false},
		{ErrNotFound, false},
		{context.Canceled, false},
	}
	for _, c := range cases {
		if got := IsRetryable(c.err); got != c.want {
			t.Errorf("IsRetryable(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

type stubReadOnlyDriver struct{ caps Capabilities }

func (s stubReadOnlyDriver) Type() ProviderType         { return ProviderFake }
func (s stubReadOnlyDriver) Capabilities() Capabilities { return s.caps }
func (s stubReadOnlyDriver) Validate(context.Context) (ProviderInfo, error) {
	return ProviderInfo{}, nil
}
func (s stubReadOnlyDriver) ListHypervisors(context.Context) ([]HypervisorNode, error) {
	return nil, nil
}
func (s stubReadOnlyDriver) ListVMs(context.Context) ([]VirtualMachine, error)      { return nil, nil }
func (s stubReadOnlyDriver) ListImages(context.Context) ([]MachineImage, error)     { return nil, nil }
func (s stubReadOnlyDriver) ListNetworks(context.Context) ([]VirtualNetwork, error) { return nil, nil }
func (s stubReadOnlyDriver) ListVolumes(context.Context) ([]Volume, error)          { return nil, nil }

type stubPowerDriver struct{ stubReadOnlyDriver }

func (stubPowerDriver) PowerAction(context.Context, string, PowerAction) (PowerResult, error) {
	return PowerResult{}, nil
}

func TestPowerActionValidAndSupportsPower(t *testing.T) {
	for _, a := range []PowerAction{PowerStart, PowerStop, PowerReboot} {
		if !a.Valid() {
			t.Errorf("PowerAction(%q).Valid() = false, want true", a)
		}
	}
	for _, a := range []PowerAction{"", "reset", "START"} {
		if a.Valid() {
			t.Errorf("PowerAction(%q).Valid() = true, want false", a)
		}
	}

	if _, ok := SupportsPower(nil); ok {
		t.Error("SupportsPower(nil) = true, want false")
	}
	if _, ok := SupportsPower(stubReadOnlyDriver{caps: Capabilities{PowerOperations: true}}); ok {
		t.Error("SupportsPower(read-only driver claiming PowerOperations) = true, want false")
	}
	if _, ok := SupportsPower(stubPowerDriver{stubReadOnlyDriver{caps: Capabilities{PowerOperations: false}}}); ok {
		t.Error("SupportsPower(PowerDriver without capability flag) = true, want false")
	}
	if pd, ok := SupportsPower(stubPowerDriver{stubReadOnlyDriver{caps: Capabilities{PowerOperations: true}}}); !ok || pd == nil {
		t.Error("SupportsPower(valid PowerDriver) = false, want true")
	}
}

func TestTransitionPower(t *testing.T) {
	cases := []struct {
		cur     VMStatus
		action  PowerAction
		want    VMStatus
		changed bool
		wantErr error
	}{
		{VMRunning, PowerStart, VMRunning, false, nil},
		{VMStopped, PowerStart, VMRunning, true, nil},
		{VMPaused, PowerStart, VMRunning, true, nil},
		{VMStopped, PowerStop, VMStopped, false, nil},
		{VMRunning, PowerStop, VMStopped, true, nil},
		{VMPaused, PowerStop, VMStopped, true, nil},
		{VMRunning, PowerReboot, VMRunning, true, nil},
		{VMStopped, PowerReboot, "", false, ErrInvalidVMState},
		{VMBuilding, PowerStart, "", false, ErrInvalidVMState},
		{VMError, PowerStop, "", false, ErrInvalidVMState},
		{VMRunning, PowerAction("hibernate"), "", false, ErrInvalidPowerAction},
	}
	for _, tc := range cases {
		got, changed, err := TransitionPower(tc.cur, tc.action)
		if tc.wantErr != nil {
			if err == nil || !errors.Is(err, tc.wantErr) {
				t.Errorf("TransitionPower(%q, %q) err = %v, want %v", tc.cur, tc.action, err, tc.wantErr)
			}
			continue
		}
		if err != nil || got != tc.want || changed != tc.changed {
			t.Errorf("TransitionPower(%q, %q) = (%q, %v, %v), want (%q, %v, nil)", tc.cur, tc.action, got, changed, err, tc.want, tc.changed)
		}
	}
}

func TestAccessDeniedIsAlsoUnauthorized(t *testing.T) {
	cause := errors.New("HTTP 403")
	err := fmt.Errorf("list: %w", AccessDenied(cause))
	for _, want := range []error{ErrAccessDenied, ErrUnauthorized, cause} {
		if !errors.Is(err, want) {
			t.Errorf("AccessDenied is not %v", want)
		}
	}
	if err.Error() != "list: HTTP 403" || IsRetryable(err) || errors.Is(ErrUnauthorized, ErrAccessDenied) {
		t.Errorf("AccessDenied = %q, retryable %t", err, IsRetryable(err))
	}
}
