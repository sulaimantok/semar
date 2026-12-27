import { useInfiniteQuery } from "@tanstack/react-query";

import { runInCurrentAuthSession, useAuthSessionScope } from "@/modules/auth";

import { fetchVms, type IVmFilter } from "../services/compute-service";

import { computeKeys } from "./compute-keys";

/** Cursor-paginated VM list from the inventory cache. */
export function useVmPages(filter: IVmFilter, enabled = true) {
  const sessionScope = useAuthSessionScope();
  return useInfiniteQuery({
    queryKey: computeKeys.vmList(filter, sessionScope),
    queryFn: ({ pageParam, signal }) => runInCurrentAuthSession(() => fetchVms({ ...filter, cursor: pageParam }, signal)),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    enabled,
    // Inventory syncs every minute; refresh in the background.
    refetchInterval: 60_000,
  });
}
