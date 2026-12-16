import { useQuery } from "@tanstack/react-query";

import { fetchAuthProviders } from "../services/auth-service";

import { authKeys } from "./auth-keys";

export function useAuthProviders() {
  return useQuery({
    queryKey: authKeys.providers(),
    queryFn: fetchAuthProviders,
    staleTime: 60_000,
    retry: false,
  });
}
