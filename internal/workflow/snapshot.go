package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sulaimantok/semar/internal/driver/contract"
	"github.com/sulaimantok/semar/internal/store"
)

// inventory is one provider's listing.
type inventory struct {
	hypervisors []contract.HypervisorNode
	vms         []contract.VirtualMachine
	images      []contract.MachineImage
	networks    []contract.VirtualNetwork
	volumes     []contract.Volume
	secGroups   []contract.SecurityGroup
	// denied names the lists the provider refused; what they did return is
	// still in the fields above.
	denied []store.DeniedList
	// refusals holds the provider's answers behind denied, for the log.
	refusals []error
}

// collect lists everything. A refused list is noted in denied; any other
// error, or every list being refused, aborts the sync.
func collect(ctx context.Context, d contract.CloudDriver) (inventory, error) {
	var inv inventory
	lists := 0
	check := func(kind store.ResourceKind, op string, err error) error {
		lists++
		if err == nil {
			return nil
		}
		if contract.IsRetryable(err) || !errors.Is(err, contract.ErrAccessDenied) {
			return classify(op, err)
		}
		inv.denied = append(inv.denied, store.DeniedList(kind))
		inv.refusals = append(inv.refusals, fmt.Errorf("%s: %w", op, err))
		return nil
	}
	var err error
	inv.hypervisors, err = d.ListHypervisors(ctx)
	if err = check(store.KindHypervisor, "list hypervisors", err); err != nil {
		return inv, err
	}
	inv.vms, err = d.ListVMs(ctx)
	if err = check(store.KindVM, "list vms", err); err != nil {
		return inv, err
	}
	inv.images, err = d.ListImages(ctx)
	if err = check(store.KindImage, "list images", err); err != nil {
		return inv, err
	}
	inv.networks, err = d.ListNetworks(ctx)
	if err = check(store.KindNetwork, "list networks", err); err != nil {
		return inv, err
	}
	inv.volumes, err = d.ListVolumes(ctx)
	if err = check(store.KindVolume, "list volumes", err); err != nil {
		return inv, err
	}
	if sg, ok := d.(contract.SecurityGroupLister); ok {
		inv.secGroups, err = sg.ListSecurityGroups(ctx)
		if err = check(store.KindSecurityGroup, "list security groups", err); err != nil {
			return inv, err
		}
	}
	if len(inv.denied) == lists {
		return inv, classify("read inventory", errors.Join(inv.refusals...))
	}
	if slices.ContainsFunc(inv.hypervisors, func(h contract.HypervisorNode) bool { return h.CapacityUnknown }) {
		inv.denied = append(inv.denied, store.DeniedHypervisorCapacity)
	}
	return inv, nil
}

// refused reports whether any of these lists was refused.
func (inv inventory) refused(kinds ...store.ResourceKind) bool {
	return slices.ContainsFunc(kinds, func(k store.ResourceKind) bool {
		return slices.Contains(inv.denied, store.DeniedList(k))
	})
}

// snapshot converts the driver model into store resources.
func (inv inventory) snapshot(providerID string, observedAt time.Time) store.Snapshot {
	n := len(inv.hypervisors) + len(inv.vms) + len(inv.images) + len(inv.networks) + len(inv.volumes) + len(inv.secGroups)
	rs := make([]store.ObservedResource, 0, n)
	for _, h := range inv.hypervisors {
		r := store.ObservedResource{
			Kind: store.KindHypervisor, ExternalID: h.ExternalID, Name: h.Name, Arch: string(h.Arch), Status: string(h.Status),
			Spec: map[string]any{"vcpus": h.VCPUs, "vcpusUsed": h.VCPUsUsed, "memoryMiB": h.MemoryMiB, "memoryMiBUsed": h.MemoryMiBUsed},
		}
		if h.CapacityUnknown {
			r.Spec, r.UnknownSpec = map[string]any{}, []string{"vcpus", "vcpusUsed", "memoryMiB", "memoryMiBUsed"}
			// Placement also reports the architecture.
			r.UnknownArch = h.Arch == contract.ArchUnknown
		}
		rs = append(rs, r)
	}
	noHosts := inv.refused(store.KindHypervisor)
	// Drivers derive a VM's architecture from these lists.
	noArch := inv.refused(store.KindHypervisor, store.KindImage, store.KindVolume)
	for _, v := range inv.vms {
		spec := map[string]any{"vcpus": v.VCPUs, "memoryMiB": v.MemoryMiB}
		if v.HypervisorID != "" {
			spec["hypervisorId"] = v.HypervisorID
		}
		if v.ImageID != "" {
			spec["imageId"] = v.ImageID
		}
		if len(v.IPAddresses) > 0 {
			spec["ipAddresses"] = v.IPAddresses
		}
		if len(v.Tags) > 0 {
			spec["tags"] = v.Tags
		}
		r := store.ObservedResource{
			Kind: store.KindVM, ExternalID: v.ExternalID, Name: v.Name, ExternalScope: v.ExternalScope,
			Arch: string(v.Arch), Status: string(v.Status), Spec: spec,
			UnknownArch: noArch && v.Arch == contract.ArchUnknown,
		}
		if noHosts && v.HypervisorID == "" {
			r.UnknownSpec = []string{"hypervisorId"}
		}
		rs = append(rs, r)
	}
	for _, img := range inv.images {
		rs = append(rs, store.ObservedResource{
			Kind: store.KindImage, ExternalID: img.ExternalID, Name: img.Name, ExternalScope: img.ExternalScope,
			Arch: string(img.Arch), Spec: map[string]any{},
		})
	}
	for _, n := range inv.networks {
		spec := map[string]any{}
		if len(n.CIDRs) > 0 {
			spec["cidrs"] = n.CIDRs
		}
		rs = append(rs, store.ObservedResource{
			Kind: store.KindNetwork, ExternalID: n.ExternalID, Name: n.Name, ExternalScope: n.ExternalScope, Spec: spec,
		})
	}
	for _, v := range inv.volumes {
		spec := map[string]any{"sizeGiB": v.SizeGiB}
		if v.AttachedTo != "" {
			spec["attachedTo"] = v.AttachedTo
		}
		rs = append(rs, store.ObservedResource{
			Kind: store.KindVolume, ExternalID: v.ExternalID, Name: v.Name, ExternalScope: v.ExternalScope, Spec: spec,
		})
	}
	for _, g := range inv.secGroups {
		rules := make([]map[string]any, len(g.Rules))
		for i, r := range g.Rules {
			rule := map[string]any{"direction": r.Direction}
			for k, v := range map[string]string{"protocol": r.Protocol, "remote": r.Remote, "etherType": r.EtherType} {
				if v != "" {
					rule[k] = v
				}
			}
			if r.PortMin != 0 || r.PortMax != 0 {
				rule["portMin"], rule["portMax"] = r.PortMin, r.PortMax
			}
			rules[i] = rule
		}
		spec := map[string]any{"rules": rules}
		if g.Description != "" {
			spec["description"] = g.Description
		}
		rs = append(rs, store.ObservedResource{
			Kind: store.KindSecurityGroup, ExternalID: g.ExternalID, Name: g.Name, ExternalScope: g.ExternalScope, Spec: spec,
		})
	}
	return store.Snapshot{ProviderID: providerID, ObservedAt: observedAt, Resources: rs, Denied: inv.denied}
}
