package labcheck

import (
	"context"
	"time"
)

// Run executes the configured read-only verification checks against OpenStack
// and/or Proxmox VE and returns a secret-scrubbed report.
func Run(ctx context.Context, cfg Config) Report {
	started := time.Now().UTC()
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	var checks []CheckResult
	if cfg.Provider == "" || cfg.Provider == ProviderAll || cfg.Provider == ProviderOpenStack {
		checks = append(checks, runOpenStackSuite(ctx, cfg.OpenStack, timeout)...)
	}
	if cfg.Provider == "" || cfg.Provider == ProviderAll || cfg.Provider == ProviderProxmox {
		checks = append(checks, runProxmoxSuite(ctx, cfg.Proxmox, timeout)...)
	}

	rep := Report{
		StartedAt:  started,
		FinishedAt: time.Now().UTC(),
		Checks:     checks,
	}
	rep.finalize(NewRedactor(cfg))
	return rep
}
