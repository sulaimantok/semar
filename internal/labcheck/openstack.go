package labcheck

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/httpx"
	"github.com/sulaimantok/semar/internal/driver/openstack"
)

func runOpenStackSuite(ctx context.Context, cfg OpenStackConfig, timeout time.Duration) []CheckResult {
	hasCreds := cfg.AppCred != nil || cfg.Password != nil
	if cfg.AuthURL == "" && !hasCreds {
		return []CheckResult{{
			ID:       "openstack.suite",
			Provider: "openstack",
			Spike:    "S2",
			Name:     "OpenStack read-only discovery suite",
			Status:   StatusSkip,
			Duration: "0s",
			Summary:  "OpenStack not configured (set SEMAR_LAB_OS_AUTH_URL and credentials)",
		}}
	}
	if cfg.AuthURL == "" {
		return []CheckResult{{
			ID:       "openstack.config",
			Provider: "openstack",
			Spike:    "S2",
			Name:     "OpenStack configuration",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "SEMAR_LAB_OS_AUTH_URL is required when OpenStack credentials are set",
			Error:    "missing auth URL",
		}}
	}
	if !hasCreds {
		return []CheckResult{{
			ID:       "openstack.config",
			Provider: "openstack",
			Spike:    "S2",
			Name:     "OpenStack configuration",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "OpenStack AuthURL is configured without discovery credentials",
			Error:    "missing application credential or password credential",
		}}
	}

	client, err := httpx.Client(timeout, cfg.TLSFingerprint)
	if err != nil {
		return []CheckResult{{
			ID:       "openstack.tls_config",
			Provider: "openstack",
			Spike:    "S2",
			Name:     "OpenStack HTTP/TLS client configuration",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "Failed to configure OpenStack HTTP client",
			Error:    classifyError(err),
		}}
	}

	var results []CheckResult
	var primaryDrv *openstack.Driver
	var primaryInfo contract.ProviderInfo

	appRes, appDrv, appInfo := runOpenStackAuthCheck(ctx, client, cfg, "app_credential")
	results = append(results, appRes)
	if appDrv != nil {
		primaryDrv = appDrv
		primaryInfo = appInfo
	}

	pwRes, pwDrv, pwInfo := runOpenStackAuthCheck(ctx, client, cfg, "password")
	results = append(results, pwRes)
	if primaryDrv == nil && pwDrv != nil {
		primaryDrv = pwDrv
		primaryInfo = pwInfo
	}

	if primaryDrv == nil {
		for _, spec := range []struct {
			id, spike, name string
		}{
			{"openstack.nova_placement", "S2", "Nova microversion & Placement capacity"},
			{"openstack.nova_glance", "S2/S3", "Nova servers & Glance images"},
			{"openstack.neutron", "S2", "Neutron networks & security groups"},
			{"openstack.cinder", "S2", "Cinder volumes"},
		} {
			results = append(results, CheckResult{
				ID:       spec.id,
				Provider: "openstack",
				Spike:    spec.spike,
				Name:     spec.name,
				Status:   StatusSkip,
				Duration: "0s",
				Summary:  "Skipped because Keystone v3 authentication failed",
			})
		}
		return results
	}

	results = append(results,
		checkOpenStackNovaPlacement(ctx, primaryDrv, primaryInfo),
		checkOpenStackNovaGlance(ctx, primaryDrv, primaryInfo, cfg.AllProjects),
		checkOpenStackNeutron(ctx, primaryDrv, primaryInfo),
		checkOpenStackCinder(ctx, primaryDrv, primaryInfo, cfg.AllProjects),
	)
	return results
}

func runOpenStackAuthCheck(ctx context.Context, client *http.Client, cfg OpenStackConfig, mode string) (CheckResult, *openstack.Driver, contract.ProviderInfo) {
	start := time.Now()
	id := "openstack.auth." + mode
	name := "Keystone v3 application credential authentication"
	if mode == "password" {
		name = "Keystone v3 project-scoped password authentication"
	}

	drvCfg := openstack.Config{
		AuthURL:     cfg.AuthURL,
		Region:      cfg.Region,
		Interface:   cfg.Interface,
		AllProjects: cfg.AllProjects,
		HTTPClient:  client,
	}
	switch mode {
	case "app_credential":
		if cfg.AppCred == nil {
			return CheckResult{
				ID:       id,
				Provider: "openstack",
				Spike:    "S2",
				Name:     name,
				Status:   StatusSkip,
				Duration: "0s",
				Summary:  "Application credential not configured",
			}, nil, contract.ProviderInfo{}
		}
		drvCfg.ApplicationCredentialID = cfg.AppCred.ID
		drvCfg.ApplicationCredentialSecret = cfg.AppCred.Secret
	case "password":
		if cfg.Password == nil {
			return CheckResult{
				ID:       id,
				Provider: "openstack",
				Spike:    "S2",
				Name:     name,
				Status:   StatusSkip,
				Duration: "0s",
				Summary:  "Project-scoped password credential not configured",
			}, nil, contract.ProviderInfo{}
		}
		drvCfg.Username = cfg.Password.Username
		drvCfg.Password = cfg.Password.Password
		drvCfg.UserDomainName = cfg.Password.UserDomainName
		drvCfg.ProjectID = cfg.Password.ProjectID
		drvCfg.ProjectName = cfg.Password.ProjectName
		drvCfg.ProjectDomainName = cfg.Password.ProjectDomainName
	}

	drv, err := openstack.New(drvCfg)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Invalid OpenStack driver configuration",
			Error:    classifyError(err),
		}, nil, contract.ProviderInfo{}
	}

	info, err := drv.Validate(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Keystone v3 authentication or Nova version validation failed",
			Error:    classifyError(err),
		}, nil, contract.ProviderInfo{}
	}

	return CheckResult{
		ID:       id,
		Provider: "openstack",
		Spike:    "S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Authenticated via Keystone v3 (Nova %s, all_projects=%t)", info.APIVersions["compute"], cfg.AllProjects),
		Details: map[string]any{
			"fingerprint":  info.Fingerprint,
			"all_projects": cfg.AllProjects,
			"tls_pinned":   cfg.TLSFingerprint != "",
			"api_versions": info.APIVersions,
		},
	}, drv, info
}

func checkOpenStackNovaPlacement(ctx context.Context, drv *openstack.Driver, info contract.ProviderInfo) CheckResult {
	start := time.Now()
	const id = "openstack.nova_placement"
	const name = "Nova microversion & Placement capacity"

	computeVer := info.APIVersions["compute"]
	placementVer := info.APIVersions["placement"]
	if placementVer == "" {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Placement service missing from Keystone catalog or version endpoint unreachable",
			Details:  map[string]any{"compute_version": computeVer},
			Error:    "placement API version not discovered",
		}
	}

	nodes, err := drv.ListHypervisors(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to read Nova hypervisors or Placement capacity",
			Details:  map[string]any{"compute_version": computeVer, "placement_version": placementVer},
			Error:    classifyError(err),
		}
	}

	if slices.ContainsFunc(nodes, func(n contract.HypervisorNode) bool { return n.CapacityUnknown }) {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Listed Nova hypervisors, but Placement refused access to their capacity",
			Details:  map[string]any{"compute_version": computeVer, "placement_version": placementVer, "hypervisors": len(nodes)},
			Error:    "unauthorized: Placement refused the hypervisor capacity",
		}
	}

	var upCount, downCount, totalVCPUs, usedVCPUs int
	var totalMemMiB, usedMemMiB int64
	archSet := map[string]struct{}{}
	for _, n := range nodes {
		switch n.Status {
		case contract.NodeUp:
			upCount++
		case contract.NodeDown:
			downCount++
		}
		totalVCPUs += n.VCPUs
		usedVCPUs += n.VCPUsUsed
		totalMemMiB += n.MemoryMiB
		usedMemMiB += n.MemoryMiBUsed
		archSet[string(n.Arch)] = struct{}{}
	}

	return CheckResult{
		ID:       id,
		Provider: "openstack",
		Spike:    "S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Read %d hypervisors (%d up, %d down), %d/%d vCPUs, %d/%d MiB via Nova %s & Placement %s", len(nodes), upCount, downCount, usedVCPUs, totalVCPUs, usedMemMiB, totalMemMiB, computeVer, placementVer),
		Details: map[string]any{
			"compute_version":   computeVer,
			"placement_version": placementVer,
			"hypervisors":       len(nodes),
			"nodes_up":          upCount,
			"nodes_down":        downCount,
			"vcpus_total":       totalVCPUs,
			"vcpus_used":        usedVCPUs,
			"memory_mib_total":  totalMemMiB,
			"memory_mib_used":   usedMemMiB,
			"architectures":     sortedKeys(archSet),
		},
	}
}

func checkOpenStackNovaGlance(ctx context.Context, drv *openstack.Driver, info contract.ProviderInfo, allProjects bool) CheckResult {
	start := time.Now()
	const id = "openstack.nova_glance"
	const name = "Nova servers & Glance images"

	if info.APIVersions["image"] == "" {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2/S3",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Glance image service missing from Keystone catalog or version endpoint unreachable",
			Error:    "image API version not discovered",
		}
	}

	images, err := drv.ListImages(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2/S3",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Glance images",
			Error:    classifyError(err),
		}
	}

	vms, err := drv.ListVMs(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2/S3",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Nova servers",
			Details:  map[string]any{"all_projects": allProjects, "images": len(images)},
			Error:    classifyError(err),
		}
	}

	archSet := map[string]struct{}{}
	projectSet := map[string]struct{}{}
	for _, img := range images {
		archSet[string(img.Arch)] = struct{}{}
	}
	for _, vm := range vms {
		archSet[string(vm.Arch)] = struct{}{}
		if vm.ExternalScope != "" {
			projectSet[vm.ExternalScope] = struct{}{}
		}
	}

	return CheckResult{
		ID:       id,
		Provider: "openstack",
		Spike:    "S2/S3",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Listed %d servers across %d project(s) and %d Glance images (all_projects=%t)", len(vms), len(projectSet), len(images), allProjects),
		Details: map[string]any{
			"image_version": info.APIVersions["image"],
			"all_projects":  allProjects,
			"servers":       len(vms),
			"projects_seen": len(projectSet),
			"images":        len(images),
			"architectures": sortedKeys(archSet),
		},
	}
}

func checkOpenStackNeutron(ctx context.Context, drv *openstack.Driver, info contract.ProviderInfo) CheckResult {
	start := time.Now()
	const id = "openstack.neutron"
	const name = "Neutron networks & security groups"

	if info.APIVersions["network"] == "" {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Neutron network service missing from Keystone catalog or version endpoint unreachable",
			Error:    "network API version not discovered",
		}
	}

	nets, err := drv.ListNetworks(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Neutron networks/subnets",
			Error:    classifyError(err),
		}
	}

	sgs, err := drv.ListSecurityGroups(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Neutron security groups",
			Details:  map[string]any{"networks": len(nets)},
			Error:    classifyError(err),
		}
	}

	cidrCount := 0
	for _, n := range nets {
		cidrCount += len(n.CIDRs)
	}

	return CheckResult{
		ID:       id,
		Provider: "openstack",
		Spike:    "S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Listed %d Neutron networks (%d subnet CIDRs) and %d security groups", len(nets), cidrCount, len(sgs)),
		Details: map[string]any{
			"network_version": info.APIVersions["network"],
			"networks":        len(nets),
			"subnet_cidrs":    cidrCount,
			"security_groups": len(sgs),
		},
	}
}

func checkOpenStackCinder(ctx context.Context, drv *openstack.Driver, info contract.ProviderInfo, allProjects bool) CheckResult {
	start := time.Now()
	const id = "openstack.cinder"
	const name = "Cinder volumes"

	if info.APIVersions["volume"] == "" {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Cinder volumev3 service missing from Keystone catalog or version endpoint unreachable",
			Error:    "volume API version not discovered",
		}
	}

	vols, err := drv.ListVolumes(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "openstack",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Cinder volumes",
			Details:  map[string]any{"all_projects": allProjects},
			Error:    classifyError(err),
		}
	}

	attached := 0
	for _, v := range vols {
		if v.AttachedTo != "" {
			attached++
		}
	}

	return CheckResult{
		ID:       id,
		Provider: "openstack",
		Spike:    "S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Listed %d Cinder volumes (%d attached, all_projects=%t)", len(vols), attached, allProjects),
		Details: map[string]any{
			"volume_version": info.APIVersions["volume"],
			"all_projects":   allProjects,
			"volumes":        len(vols),
			"attached":       attached,
		},
	}
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func elapsed(start time.Time) string {
	return time.Since(start).Round(time.Millisecond).String()
}

func classifyError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "does not match the pinned TLS fingerprint"):
		return "tls_pin_mismatch: " + msg
	case errors.Is(err, contract.ErrUnauthorized):
		return "unauthorized: " + msg
	case errors.Is(err, contract.ErrNotFound):
		return "not_found: " + msg
	case errors.Is(err, contract.ErrRateLimited):
		return "rate_limited: " + msg
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout: " + msg
	case errors.Is(err, contract.ErrUnavailable):
		return "unavailable: " + msg
	default:
		return msg
	}
}
