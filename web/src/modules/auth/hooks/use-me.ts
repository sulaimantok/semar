import { useQuery, useQueryClient } from "@tanstack/react-query";

import { fetchMe, type IMe } from "../services/auth-service";
import { getAuthSessionGeneration, syncAuthIdentity, transitionAuthSession } from "../stores/auth-session";

import { authKeys } from "./auth-keys";

export function useMe() {
  const queryClient = useQueryClient();
  return useQuery({
    queryKey: authKeys.me(),
    queryFn: async () => {
      const startGeneration = getAuthSessionGeneration();
      const cached = () => queryClient.getQueryData<IMe | null>(authKeys.me()) ?? null;
      let me: IMe | null;
      try {
        me = await fetchMe();
      } catch (err) {
        if (getAuthSessionGeneration() !== startGeneration) return cached();
        throw err;
      }
      // A late answer from an earlier session must neither replace nor fail the current one.
      if (getAuthSessionGeneration() !== startGeneration) return cached();

      // Covers expiry and sign-ins outside useLogin/useLogout (OIDC callback, another tab), also as the same user.
      const prev = cached();
      if (prev && (prev.username !== me?.username || prev.sessionId !== me.sessionId)) transitionAuthSession(queryClient, me);
      else syncAuthIdentity(me);
      return me;
    },
    staleTime: 60_000,
    retry: false,
  });
}
