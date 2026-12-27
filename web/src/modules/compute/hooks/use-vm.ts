import { useQuery } from "@tanstack/react-query";

import { runInCurrentAuthSession, useAuthSessionScope } from "@/modules/auth";

import { fetchVm } from "../services/compute-service";

import { computeKeys } from "./compute-keys";

export function useVm(providerId: string, externalId: string) {
  const sessionScope = useAuthSessionScope();
  return useQuery({
    queryKey: computeKeys.vm(providerId, externalId, sessionScope),
    queryFn: ({ signal }) => runInCurrentAuthSession(() => fetchVm(providerId, externalId, signal)),
    refetchInterval: 60_000,
  });
}
