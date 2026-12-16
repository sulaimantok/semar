# Module: compute

Owns virtual machines (and later images and templates).

- **Routes:** `/compute`, `/compute/vms/:providerId/:externalId`, `/compute/vms/:providerId/:externalId/console/:kind`
- **Components:** `CapacityOverview` (exported; rendered on the system Overview page), `VmPowerControls` (internal to VM detail: `Start`, `Stop`, `Reboot` with `Stop`/`Reboot` confirmation dialogs, status transition matrix, and `501`/`409`/`403` handling; OpenStack/Proxmox power remains disabled with `SEMAR_ENABLE_PROVIDER_POWER=false` while real lab verification is open)
- **Uses:** `useMe`, `canOperate` from `@/modules/auth` (console buttons and VM power controls); `useGlobalFilter`, `useSiteOptions`, `useProjectOptions` from `@/modules/global-filter` (lists and capacity follow the global Site / Project filter)
- **Data:** `GET /api/v1/resources?kind=vm`, `GET /api/v1/resources/{providerId}/vm/{externalId}`, `POST /api/v1/vms/{id}/power`, `GET /api/v1/capacity`, `GET /api/v1/providers` via `services/compute-service.ts`; query keys in `hooks/compute-keys.ts`
- **Rules:** inventory comes from SEMAR's cache; always show its age. Aggregates are scoped by the API exactly like lists; never compute totals client-side from a partial page.
