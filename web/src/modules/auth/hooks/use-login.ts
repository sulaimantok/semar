import { useMutation, useQueryClient } from "@tanstack/react-query";

import { login } from "../services/auth-service";
import { transitionAuthSession } from "../stores/auth-session";

export function useLogin() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ username, password }: { username: string; password: string }) => login(username, password),
    onSuccess: (me) => {
      // Cancel and clear any prior session cache before navigating as the new user.
      transitionAuthSession(queryClient, me);
    },
  });
}
