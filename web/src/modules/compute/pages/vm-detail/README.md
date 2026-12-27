# VM detail page

- **Route:** `/compute/vms/:providerId/:externalId`
- **Permissions:** signed in; the API answers 404 for VMs outside the caller's scope, shown the same as a missing VM
- **Data:** `useVm()` → `GET /api/v1/resources/{providerId}/vm/{externalId}` (resource + latest 50 changes, refreshed every 60 s); provider, site and project names from `useProviders()` and the global-filter options
- **Shows:** target and freshness summary (provider, project, Last observed) directly above power controls, followed by location and ownership, specification, data age, and history; orphaned VMs carry a banner and stay reachable for their history
- **Actions:** VNC and serial console links plus day-2 power controls (`Start`, `Stop`, `Reboot`) for Admin/Operator bindings covering the VM (`canOperate`), hidden for orphaned VMs. `Start` runs immediately; `Stop` and `Reboot` require an accessible confirmation dialog that displays provider name and ID (when different), project name and ID (when different), external scope (when present), VM ID, and Last observed age; power state updates the VM detail cache immediately and refreshes on `409 Conflict`. OpenStack and Proxmox providers return `501` by default (`SEMAR_ENABLE_PROVIDER_POWER=false`) until real lab verification is completed.
