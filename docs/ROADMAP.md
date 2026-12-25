# Roadmap

This is the plan as it stands, without dates. The order and contents can change. No version has been released yet.

## Where things stand

- **Works:** everything on the built-in Fake provider, and inventory, capacity, and VNC consoles on one real OpenStack lab, using a credential with admin-level rights.
- **Built, not confirmed on real systems:** Proxmox VE, OpenStack with less than admin rights, OpenStack serial consoles, power actions, and OIDC sign-in.
- **Not built:** everything from v0.2.5 on.

## v0.1.0: inventory and consoles

The features are built. What is left is checking them:

- [ ] VM counts in SEMAR match the cloud's own on an OpenStack and a Proxmox VE lab
- [x] One refused list no longer stops the rest of a sync, tested against mock APIs
- [ ] OpenStack syncs with `reader`, and with a custom read-only role, instead of admin-level rights
- [ ] VNC and serial consoles open on both, and no provider URL or ticket reaches the browser
- [ ] The shared read-only driver tests pass on both labs

## v0.2.0: changing VMs, and single sign-on

- [x] Start, stop, and reboot, tested against mock APIs and off by default
- [x] OIDC sign-in with groups mapped to roles, tested against a mock identity provider and off by default
- [ ] Try both on real systems
- [ ] Create and delete VMs, with protection against accidental deletion
- [ ] Resize VMs, grow disks, take snapshots, and capture images
- [ ] Floating IPs, security groups, and Proxmox VE bridges and firewall
- [ ] Run changes as Temporal workflows, so a retry or a double click never creates a second VM

## v0.2.5: VM and hypervisor metrics

- CPU, memory, and network charts on the VM page
- Metrics limited to the projects a person may see

## v0.3.0: Kubernetes on OpenStack

- Create, scale, upgrade, and delete RKE2 clusters through [Cluster API](https://cluster-api.sigs.k8s.io/)
- Replace failed nodes automatically
- Leave no VMs, volumes, or load balancers behind after a delete

## v0.3.5: Kubernetes on Proxmox VE, and access

- The same cluster lifecycle on Proxmox VE
- Clusters that mix amd64 and arm64 workers
- Cluster access through OIDC, and a web terminal
- Import of existing clusters, view only

## v0.4.0: Kubernetes metrics and logs

- Node and workload health
- Logs next to the VM or cluster they belong to
- Embedded Grafana that keeps the same access limits

## v0.5.0 and later

- An application catalog based on Helm
- Drivers for Harvester and Apache CloudStack
- Usage and cost reports per project

## Smaller ideas

- Saved views and a search palette
- Capacity grouped by site, provider, or project

## Not planned

- One Kubernetes cluster stretched across several clouds. Use one cluster per cloud.
- A home-made Kubernetes installer. Cluster API does that work.
- Enforcing quotas. The clouds stay in charge of them; SEMAR only shows usage.
- Covering every OpenStack or Proxmox VE feature.
