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

Until those lab checks are done, SEMAR is tested with the Fake provider and mock APIs. If v0.1.0 is released before them, its release notes will say which checks are still open.

## v0.2.0: changing VMs, and single sign-on

- [x] Start, stop, and reboot, tested against mock APIs and off by default
- [x] OIDC sign-in with groups mapped to roles, tested against a mock identity provider and off by default
- [ ] Try both on real systems
- [ ] Create and delete VMs, with protection against accidental deletion
- [ ] Resize VMs, grow disks, take and roll back snapshots, and capture images
- [ ] Floating IPs, security groups, and Proxmox VE bridges and firewall
- [ ] Run changes as Temporal workflows, so a retry or a double click never creates a second VM

## v0.2.5: VM metrics

- CPU, memory, and network charts on the VM page
- Metrics limited to the projects a person may see

## v0.3.0: moving VMs from VMware to OpenStack

- Connect to vCenter or ESXi, pick VMs, and map networks, volume types, and flavors
- A readiness check before any data is copied
- Copy while the source VM keeps running, then a short cutover at a time you choose
- The source VM is never deleted, so you can go back to it
- The copying is meant to be done by [migratekit](https://github.com/vexxhost/migratekit), on a machine separate from the SEMAR server

## v0.3.5: moving VMs from VMware to Proxmox VE

- The same steps, using the import that Proxmox VE already has

## v0.4.0: backup and recovery

- Protection status, backup, and restore on the VM page, through [ops-dras](https://github.com/sulaimantok/ops-dras)
- OpenStack first. ops-dras stays a separate application, and SEMAR works without it

## v0.5.0: container hosts

- One wizard for the whole container platform: pick a type, version, provider, and project, then follow each step and its log
- Create a VM with Docker or Podman ready to use
- Host health, container status and logs, and start, stop, and restart

## v0.5.5: Kubernetes on OpenStack

- Create, scale, upgrade, and delete RKE2 clusters from the same wizard, through [Cluster API](https://cluster-api.sigs.k8s.io/)
- Node health, failing pods, events, and recent pod logs
- Replace failed nodes automatically
- Cluster access through OIDC
- Leave no VMs, volumes, or load balancers behind after a delete

## v0.6.0 and later

- kubeadm as a second Kubernetes distribution, and Kubernetes on Proxmox VE
- Deploy applications to container hosts and clusters
- A look at Nomad as a lighter option
- Clusters that mix amd64 and arm64 workers, a web terminal, and view-only import of existing clusters
- Kubernetes metrics and log history, with embedded Grafana that keeps the same access limits
- Moving VMs from OVA files, and between OpenStack and Proxmox VE
- Drivers for Harvester and Apache CloudStack
- Usage and cost reports per project

## Smaller ideas

- Saved views and a search palette
- Capacity grouped by site, provider, or project

## Not planned

- One Kubernetes cluster stretched across several clouds. Use one cluster per cloud.
- A home-made Kubernetes installer. Cluster API does that work.
- A home-made disk copier or backup engine. SEMAR drives existing tools.
- Enforcing quotas. The clouds stay in charge of them; SEMAR only shows usage.
- Covering every OpenStack or Proxmox VE feature.
