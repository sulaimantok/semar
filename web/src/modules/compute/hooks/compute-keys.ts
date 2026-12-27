import { getAuthSessionScope } from "@/modules/auth";

import type { ICapacityQuery, IVmFilter } from "../services/compute-service";

export const computeKeys = {
  all: ["compute"] as const,
  scoped: (scope = getAuthSessionScope()) => ["compute", scope] as const,
  vms: (scope = getAuthSessionScope()) => [...computeKeys.scoped(scope), "vms"] as const,
  vmList: (f: IVmFilter, scope = getAuthSessionScope()) =>
    [
      ...computeKeys.vms(scope),
      {
        providerId: f.providerId ?? null,
        siteId: f.siteId ?? null,
        projectId: f.projectId ?? null,
        arch: f.arch ?? null,
        status: f.status ?? null,
        q: f.q?.trim() || null,
      },
    ] as const,
  vm: (providerId: string, externalId: string, scope = getAuthSessionScope()) =>
    [...computeKeys.vms(scope), "detail", providerId, externalId] as const,
  providers: (scope = getAuthSessionScope()) => [...computeKeys.scoped(scope), "providers"] as const,
  capacities: (scope = getAuthSessionScope()) => [...computeKeys.scoped(scope), "capacity"] as const,
  capacity: (q: ICapacityQuery, scope = getAuthSessionScope()) =>
    [
      ...computeKeys.capacities(scope),
      { providerId: q.providerId ?? null, siteId: q.siteId ?? null, projectId: q.projectId ?? null },
    ] as const,
} as const;
