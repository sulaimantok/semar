import { useQuery } from "@tanstack/react-query";

import { runInCurrentAuthSession, useAuthSessionScope } from "@/modules/auth";

import { fetchProjectOptions, fetchSiteOptions } from "../services/filter-options-service";

import { globalFilterKeys } from "./global-filter-keys";

export function useSiteOptions() {
  const sessionScope = useAuthSessionScope();
  return useQuery({
    queryKey: globalFilterKeys.sites(sessionScope),
    queryFn: ({ signal }) => runInCurrentAuthSession(() => fetchSiteOptions(signal)),
    staleTime: 60_000,
  });
}

export function useProjectOptions() {
  const sessionScope = useAuthSessionScope();
  return useQuery({
    queryKey: globalFilterKeys.projects(sessionScope),
    queryFn: ({ signal }) => runInCurrentAuthSession(() => fetchProjectOptions(signal)),
    staleTime: 60_000,
  });
}
