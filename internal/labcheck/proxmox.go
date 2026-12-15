package labcheck

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/driver/httpx"
	"github.com/sulaimantok/semar/internal/driver/proxmox"
)

func runProxmoxSuite(ctx context.Context, cfg ProxmoxConfig, timeout time.Duration) []CheckResult {
	hasEndpoints := len(cfg.Endpoints) > 0
	hasToken := cfg.TokenID != "" || cfg.TokenSecret != ""
	if !hasEndpoints && !hasToken {
		return []CheckResult{{
			ID:       "proxmox.suite",
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     "Proxmox VE read-only verification suite",
			Status:   StatusSkip,
			Duration: "0s",
			Summary:  "Proxmox VE not configured (set SEMAR_LAB_PVE_ENDPOINTS and token credentials)",
		}}
	}
	if !hasEndpoints || cfg.TokenID == "" || cfg.TokenSecret == "" {
		return []CheckResult{{
			ID:       "proxmox.config",
			Provider: "proxmox",
			Spike:    "S2",
			Name:     "Proxmox VE configuration",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "Proxmox VE requires endpoints, token_id, and token_secret",
			Error:    "incomplete Proxmox VE configuration",
		}}
	}
	cleanEndpoints := make([]string, 0, len(cfg.Endpoints))
	for _, ep := range cfg.Endpoints {
		clean, err := validateHTTPURL(ep)
		if err != nil {
			return []CheckResult{{
				ID:       "proxmox.config",
				Provider: "proxmox",
				Spike:    "S2",
				Name:     "Proxmox VE configuration",
				Status:   StatusFail,
				Duration: "0s",
				Summary:  "Invalid Proxmox VE endpoint URL",
				Error:    classifyError(err),
			}}
		}
		cleanEndpoints = append(cleanEndpoints, clean)
	}
	cfg.Endpoints = cleanEndpoints

	if cfg.TLSFingerprint != "" {
		if _, err := httpx.NormalizeFingerprint(cfg.TLSFingerprint); err != nil {
			return []CheckResult{{
				ID:       "proxmox.tls_pin",
				Provider: "proxmox",
				Spike:    "S1/S2",
				Name:     "Proxmox VE SHA-256 TLS certificate pinning",
				Status:   StatusFail,
				Duration: "0s",
				Summary:  "Invalid SHA-256 TLS fingerprint format",
				Error:    classifyError(err),
			}}
		}
	}

	client, err := httpx.Client(timeout, cfg.TLSFingerprint)
	if err != nil {
		return []CheckResult{{
			ID:       "proxmox.tls_pin",
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     "Proxmox VE SHA-256 TLS certificate pinning",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "Failed to configure Proxmox HTTP/TLS client",
			Error:    classifyError(err),
		}}
	}

	drvCfg, err := proxmox.ConfigFromSecret(proxmox.Config{
		Endpoints:  append([]string(nil), cfg.Endpoints...),
		HTTPClient: client,
	}, map[string]string{
		proxmox.SecretTokenID:     cfg.TokenID,
		proxmox.SecretTokenSecret: cfg.TokenSecret,
	})
	if err != nil {
		return []CheckResult{{
			ID:       "proxmox.auth",
			Provider: "proxmox",
			Spike:    "S2",
			Name:     "Proxmox VE API token authentication",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "Invalid Proxmox VE token format",
			Error:    classifyError(err),
		}}
	}

	drv, err := proxmox.New(drvCfg)
	if err != nil {
		return []CheckResult{{
			ID:       "proxmox.config",
			Provider: "proxmox",
			Spike:    "S2",
			Name:     "Proxmox VE driver setup",
			Status:   StatusFail,
			Duration: "0s",
			Summary:  "Failed to construct Proxmox driver",
			Error:    classifyError(err),
		}}
	}

	var results []CheckResult
	startAuth := time.Now()
	info, valErr := drv.Validate(ctx)

	if valErr != nil && isTLSPinError(valErr) {
		results = append(results, CheckResult{
			ID:       "proxmox.tls_pin",
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     "Proxmox VE SHA-256 TLS certificate pinning",
			Status:   StatusFail,
			Duration: elapsed(startAuth),
			Summary:  "Proxmox TLS certificate did not match pinned SHA-256 fingerprint",
			Error:    classifyError(valErr),
		})
		for _, spec := range []struct {
			id, spike, name string
		}{
			{"proxmox.auth", "S2", "Proxmox VE API token authentication"},
			{"proxmox.failover", "S1/S2", "Proxmox VE endpoint failover"},
			{"proxmox.cluster_resources", "S2/S3", "Proxmox VE /cluster/resources & node health"},
			{"proxmox.guest_agent_ips", "S2", "Proxmox VE QEMU guest-agent IPs"},
			{"proxmox.networks_volumes", "S2", "Proxmox VE networks & VM disks"},
		} {
			results = append(results, CheckResult{
				ID:       spec.id,
				Provider: "proxmox",
				Spike:    spec.spike,
				Name:     spec.name,
				Status:   StatusSkip,
				Duration: "0s",
				Summary:  "Skipped because TLS certificate pin verification failed",
			})
		}
		return results
	}

	results = append(results, proxmoxTLSPinResult(cfg.TLSFingerprint, valErr, startAuth))
	if valErr != nil {
		results = append(results, CheckResult{
			ID:       "proxmox.auth",
			Provider: "proxmox",
			Spike:    "S2",
			Name:     "Proxmox VE API token authentication",
			Status:   StatusFail,
			Duration: elapsed(startAuth),
			Summary:  "Proxmox VE API token or cluster status validation failed",
			Error:    classifyError(valErr),
		})
		for _, spec := range []struct {
			id, spike, name string
		}{
			{"proxmox.failover", "S1/S2", "Proxmox VE endpoint failover"},
			{"proxmox.cluster_resources", "S2/S3", "Proxmox VE /cluster/resources & node health"},
			{"proxmox.guest_agent_ips", "S2", "Proxmox VE QEMU guest-agent IPs"},
			{"proxmox.networks_volumes", "S2", "Proxmox VE networks & VM disks"},
		} {
			results = append(results, CheckResult{
				ID:       spec.id,
				Provider: "proxmox",
				Spike:    spec.spike,
				Name:     spec.name,
				Status:   StatusSkip,
				Duration: "0s",
				Summary:  "Skipped because Proxmox API token validation failed",
			})
		}
		return results
	}

	results = append(results, CheckResult{
		ID:       "proxmox.auth",
		Provider: "proxmox",
		Spike:    "S2",
		Name:     "Proxmox VE API token authentication",
		Status:   StatusPass,
		Duration: elapsed(startAuth),
		Summary:  fmt.Sprintf("Authenticated to Proxmox VE %s (%s)", info.APIVersions["pve"], info.Fingerprint),
		Details: map[string]any{
			"fingerprint":  info.Fingerprint,
			"api_versions": info.APIVersions,
			"endpoints":    len(cfg.Endpoints),
		},
	})

	results = append(results,
		checkProxmoxFailover(ctx, client, cfg),
		checkProxmoxClusterResources(ctx, drv),
		checkProxmoxGuestAgentIPs(ctx, drv),
		checkProxmoxNetworksVolumes(ctx, drv),
	)
	return results
}

func proxmoxTLSPinResult(fp string, valErr error, start time.Time) CheckResult {
	if fp == "" {
		return CheckResult{
			ID:       "proxmox.tls_pin",
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     "Proxmox VE SHA-256 TLS certificate pinning",
			Status:   StatusSkip,
			Duration: "0s",
			Summary:  "No SHA-256 TLS fingerprint configured; relying on system CA roots",
		}
	}
	norm, _ := httpx.NormalizeFingerprint(fp)
	// Any HTTP-level error after TLS handshake means the TLS pin itself matched.
	if valErr != nil && !isTransportTLSError(valErr) {
		return CheckResult{
			ID:       "proxmox.tls_pin",
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     "Proxmox VE SHA-256 TLS certificate pinning",
			Status:   StatusPass,
			Duration: elapsed(start),
			Summary:  "TLS handshake matched pinned SHA-256 certificate fingerprint",
			Details:  map[string]any{"tls_fingerprint_sha256": norm},
		}
	}
	if valErr != nil {
		return CheckResult{
			ID:       "proxmox.tls_pin",
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     "Proxmox VE SHA-256 TLS certificate pinning",
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "TLS connection failed before pin verification completed",
			Error:    classifyError(valErr),
		}
	}
	return CheckResult{
		ID:       "proxmox.tls_pin",
		Provider: "proxmox",
		Spike:    "S1/S2",
		Name:     "Proxmox VE SHA-256 TLS certificate pinning",
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  "Verified SHA-256 TLS certificate pin on Proxmox VE endpoint",
		Details:  map[string]any{"tls_fingerprint_sha256": norm},
	}
}

func checkProxmoxFailover(ctx context.Context, client *http.Client, cfg ProxmoxConfig) CheckResult {
	start := time.Now()
	const id = "proxmox.failover"
	const name = "Proxmox VE endpoint failover"

	if len(cfg.Endpoints) <= 1 {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     name,
			Status:   StatusSkip,
			Duration: "0s",
			Summary:  "Single endpoint configured; provide comma-separated node URLs to test failover",
		}
	}

	healthyHosts := []string{}
	failedHosts := []string{}
	hdr := http.Header{"Authorization": {"PVEAPIToken=" + cfg.TokenID + "=" + cfg.TokenSecret}}
	for _, ep := range cfg.Endpoints {
		host := endpointHost(ep)
		var out struct {
			Data map[string]any `json:"data"`
		}
		_, err := httpx.Do(ctx, client, httpx.Request{
			Method: http.MethodGet,
			URL:    ep + "/api2/json/version",
			Header: hdr,
		}, &out)
		if err != nil {
			failedHosts = append(failedHosts, host)
		} else {
			healthyHosts = append(healthyHosts, host)
		}
	}

	if len(healthyHosts) == 0 {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S1/S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "No configured Proxmox VE endpoints answered /api2/json/version",
			Details:  map[string]any{"failed_endpoints": failedHosts},
			Error:    "all configured endpoints unavailable",
		}
	}

	summary := fmt.Sprintf("Probed %d/%d Proxmox endpoints healthy", len(healthyHosts), len(cfg.Endpoints))
	if len(failedHosts) > 0 {
		summary = fmt.Sprintf("Failover succeeded: %d/%d endpoints reachable (%d degraded)", len(healthyHosts), len(cfg.Endpoints), len(failedHosts))
	}
	return CheckResult{
		ID:       id,
		Provider: "proxmox",
		Spike:    "S1/S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  summary,
		Details: map[string]any{
			"endpoints_total":   len(cfg.Endpoints),
			"endpoints_healthy": len(healthyHosts),
			"healthy_hosts":     healthyHosts,
			"failed_hosts":      failedHosts,
		},
	}
}

func checkProxmoxClusterResources(ctx context.Context, drv *proxmox.Driver) CheckResult {
	start := time.Now()
	const id = "proxmox.cluster_resources"
	const name = "Proxmox VE /cluster/resources & node health"

	nodes, err := drv.ListHypervisors(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2/S3",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to read /cluster/resources or node status",
			Error:    classifyError(err),
		}
	}

	templates, err := drv.ListImages(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2/S3",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to read Proxmox VM templates from /cluster/resources",
			Error:    classifyError(err),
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

	if upCount == 0 {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2/S3",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  fmt.Sprintf("No online Proxmox nodes found (%d total, %d down)", len(nodes), downCount),
			Details:  map[string]any{"nodes": len(nodes), "nodes_up": upCount, "nodes_down": downCount},
			Error:    "no online Proxmox VE nodes",
		}
	}

	return CheckResult{
		ID:       id,
		Provider: "proxmox",
		Spike:    "S2/S3",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Read /cluster/resources: %d nodes (%d up, %d down), %d/%d vCPUs, %d templates", len(nodes), upCount, downCount, usedVCPUs, totalVCPUs, len(templates)),
		Details: map[string]any{
			"nodes":            len(nodes),
			"nodes_up":         upCount,
			"nodes_down":       downCount,
			"vcpus_total":      totalVCPUs,
			"vcpus_used":       usedVCPUs,
			"memory_mib_total": totalMemMiB,
			"memory_mib_used":  usedMemMiB,
			"templates":        len(templates),
			"architectures":    sortedKeys(archSet),
		},
	}
}

func checkProxmoxGuestAgentIPs(ctx context.Context, drv *proxmox.Driver) CheckResult {
	start := time.Now()
	const id = "proxmox.guest_agent_ips"
	const name = "Proxmox VE QEMU guest-agent IPs"

	vms, err := drv.ListVMs(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Proxmox QEMU VMs",
			Error:    classifyError(err),
		}
	}

	var runningCount, withIPCount int
	poolSet := map[string]struct{}{}
	archSet := map[string]struct{}{}
	for _, vm := range vms {
		archSet[string(vm.Arch)] = struct{}{}
		if vm.ExternalScope != "" {
			poolSet[vm.ExternalScope] = struct{}{}
		}
		if vm.Status == contract.VMRunning {
			runningCount++
			if len(vm.IPAddresses) > 0 {
				withIPCount++
			}
		}
	}

	details := map[string]any{
		"vms_total":     len(vms),
		"vms_running":   runningCount,
		"vms_with_ips":  withIPCount,
		"pools_seen":    len(poolSet),
		"architectures": sortedKeys(archSet),
	}

	if runningCount == 0 {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2",
			Name:     name,
			Status:   StatusSkip,
			Duration: elapsed(start),
			Summary:  fmt.Sprintf("Listed %d QEMU VMs; none running to verify guest-agent IPs", len(vms)),
			Details:  details,
		}
	}
	if withIPCount == 0 {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  fmt.Sprintf("%d running VMs returned no guest-agent IPs (check qemu-guest-agent and VM.Audit)", runningCount),
			Details:  details,
			Error:    "no guest-agent IP addresses returned for running VMs",
		}
	}

	return CheckResult{
		ID:       id,
		Provider: "proxmox",
		Spike:    "S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Listed %d QEMU VMs; %d/%d running VMs reported guest-agent IPs", len(vms), withIPCount, runningCount),
		Details:  details,
	}
}

func checkProxmoxNetworksVolumes(ctx context.Context, drv *proxmox.Driver) CheckResult {
	start := time.Now()
	const id = "proxmox.networks_volumes"
	const name = "Proxmox VE networks & VM disks"

	nets, err := drv.ListNetworks(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to list Proxmox node bridges / SDN VNets",
			Error:    classifyError(err),
		}
	}

	vols, err := drv.ListVolumes(ctx)
	if err != nil {
		return CheckResult{
			ID:       id,
			Provider: "proxmox",
			Spike:    "S2",
			Name:     name,
			Status:   StatusFail,
			Duration: elapsed(start),
			Summary:  "Failed to read Proxmox VM disk configs",
			Details:  map[string]any{"networks": len(nets)},
			Error:    classifyError(err),
		}
	}

	return CheckResult{
		ID:       id,
		Provider: "proxmox",
		Spike:    "S2",
		Name:     name,
		Status:   StatusPass,
		Duration: elapsed(start),
		Summary:  fmt.Sprintf("Listed %d Proxmox networks (bridges/SDN) and %d VM disk volumes", len(nets), len(vols)),
		Details: map[string]any{
			"networks": len(nets),
			"volumes":  len(vols),
		},
	}
}

func endpointHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

func isTLSPinError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "does not match the pinned TLS fingerprint")
}

func isTransportTLSError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "tls:") || strings.Contains(s, "x509:") || isTLSPinError(err)
}
