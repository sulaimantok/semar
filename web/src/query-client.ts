import { MutationCache, QueryCache, QueryClient } from "@tanstack/react-query";

import {
  extractAuthGeneration,
  getAuthSessionGeneration,
  getAuthSessionIdentity,
  transitionAuthSession,
} from "@/modules/auth";
import { ApiError } from "@/shared/api-client";

export function createQueryClient(): QueryClient {
  // An expired session surfaces as 401: ignore stale 401s from prior generations,
  // otherwise clear cached data and redirect back to /login.
  const onUnauthorized = (err: unknown, startedIn: number | undefined) => {
    if (!(err instanceof ApiError) || err.status !== 401) return;
    if (startedIn !== undefined && startedIn !== getAuthSessionGeneration()) return;
    transitionAuthSession(queryClient, null);
  };
  const mutationGenerations = new WeakMap<object, number>();
  const queryClient: QueryClient = new QueryClient({
    queryCache: new QueryCache({
      onError: (err, query) => onUnauthorized(err, extractAuthGeneration(query.queryKey)),
    }),
    mutationCache: new MutationCache({
      onMutate: (_vars, mutation) => {
        mutationGenerations.set(mutation, getAuthSessionGeneration());
      },
      onError: (err, _vars, _context, mutation) => {
        // While signed out, a 401 is a rejected sign-in.
        if (getAuthSessionIdentity() !== null) onUnauthorized(err, mutationGenerations.get(mutation));
      },
    }),
    defaultOptions: {
      queries: {
        retry: (count, err) => {
          if (err instanceof DOMException && err.name === "AbortError") return false;
          return !(err instanceof ApiError && err.status < 500) && count < 1;
        },
        refetchOnWindowFocus: false,
      },
    },
  });
  return queryClient;
}
