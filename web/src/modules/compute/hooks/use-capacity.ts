import { useQuery } from "@tanstack/react-query";

import { runInCurrentAuthSession, useAuthSessionScope } from "@/modules/auth";

import { fetchCapacity, type ICapacityQuery } from "../services/compute-service";

import { computeKeys } from "./compute-keys";

// Aggregates follow the inventory cache, which syncs about once a minute.
export function useCapacity(query: ICapacityQuery = {}) {
  const sessionScope = useAuthSessionScope();
  return useQuery({
    queryKey: computeKeys.capacity(query, sessionScope),
    queryFn: ({ signal }) => runInCurrentAuthSession(() => fetchCapacity(query, signal)),
    staleTime: 30_000,
    refetchInterval: 60_000,
  });
}
