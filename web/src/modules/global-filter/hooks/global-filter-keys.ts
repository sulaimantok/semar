import { getAuthSessionScope } from "@/modules/auth";

export const globalFilterKeys = {
  all: ["global-filter"] as const,
  scoped: (scope = getAuthSessionScope()) => ["global-filter", scope] as const,
  sites: (scope = getAuthSessionScope()) => [...globalFilterKeys.scoped(scope), "sites"] as const,
  projects: (scope = getAuthSessionScope()) => [...globalFilterKeys.scoped(scope), "projects"] as const,
} as const;
