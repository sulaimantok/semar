// Command semar-labcheck executes read-only S1-S3 verification checks against
// OpenStack and Proxmox VE labs before tagging a release.
//
// Credentials must come from environment variables or JSON secret files;
// secret values are never accepted as CLI flags.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/sulaimantok/semar/internal/labcheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("semar-labcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		provider      = fs.String("provider", "", "provider suite to verify: all, openstack, or proxmox (default all or SEMAR_LAB_PROVIDER)")
		jsonOut       = fs.Bool("json", false, "emit machine-readable JSON output")
		timeout       = fs.Duration("timeout", 0, "per-request HTTP timeout (default 30s or SEMAR_LAB_TIMEOUT)")
		allProjects   = fs.String("os-all-projects", "", "override OpenStack all_projects discovery mode (true or false)")
		osSecretFile  = fs.String("os-secret-file", "", "path to OpenStack discovery credential JSON file")
		osPwFile      = fs.String("os-password-secret-file", "", "path to optional OpenStack password-auth JSON file")
		pveSecretFile = fs.String("pve-secret-file", "", "path to Proxmox VE API token JSON file")
	)

	if err := fs.Parse(args); err != nil {
		return 1
	}

	cfg, err := labcheck.LoadConfig(getenv, labcheck.Overrides{
		Provider:              *provider,
		Timeout:               *timeout,
		OpenStackAllProjects:  *allProjects,
		OpenStackSecretFile:   *osSecretFile,
		OpenStackPasswordFile: *osPwFile,
		ProxmoxSecretFile:     *pveSecretFile,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "semar-labcheck: %v\n", err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	report := labcheck.Run(ctx, cfg)
	if *jsonOut {
		if err := labcheck.WriteJSON(stdout, report); err != nil {
			_, _ = fmt.Fprintf(stderr, "semar-labcheck: write json: %v\n", err)
			return 1
		}
	} else {
		if err := labcheck.WriteHuman(stdout, report); err != nil {
			_, _ = fmt.Fprintf(stderr, "semar-labcheck: write report: %v\n", err)
			return 1
		}
	}

	switch report.Status {
	case labcheck.StatusPass:
		return 0
	case labcheck.StatusSkip:
		return 2
	default:
		return 1
	}
}
