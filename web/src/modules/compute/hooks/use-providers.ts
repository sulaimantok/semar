import { useQuery } from "@tanstack/react-query";

import { runInCurrentAuthSession, useAuthSessionScope } from "@/modules/auth";

import { fetchProviders } from "../services/compute-service";

import { computeKeys } from "./compute-keys";

export function useProviders() {
  const sessionScope = useAuthSessionScope();
  return useQuery({
    queryKey: computeKeys.providers(sessionScope),
    queryFn: ({ signal }) => runInCurrentAuthSession(() => fetchProviders(signal)),
    staleTime: 5 * 60_000,
  });
}
