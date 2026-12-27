import { useMutation, useQueryClient } from "@tanstack/react-query";

import { ApiError } from "@/shared/api-client";

import { logout } from "../services/auth-service";
import { getAuthSessionGeneration, suspendAuthSession, transitionAuthSession } from "../stores/auth-session";

/**
 * Signs out of the given session only once the server confirms it; on failure the user stays
 * signed in and can retry. If the browser has another session by now, this tab moves to that one.
 */
export function useLogout() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: logout,
    onMutate: () => ({ authGeneration: getAuthSessionGeneration() }),
    onSuccess: (_data, _sessionId, context) => {
      // A slow logout must not sign out whoever signed in after it started.
      if (context.authGeneration !== getAuthSessionGeneration()) return;
      transitionAuthSession(queryClient, null);
    },
    onError: (err, _sessionId, context) => {
      if (!(err instanceof ApiError) || err.status !== 409) return;
      if (context?.authGeneration !== getAuthSessionGeneration()) return;
      suspendAuthSession(queryClient, { signOutRefused: true });
    },
  });
}
