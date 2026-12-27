import { ApiError, apiClient, isProblem, type components } from "@/shared/api-client";

export type IMe = components["schemas"]["Me"];
export type IAuthProviders = components["schemas"]["AuthProviders"];

/** Public auth capabilities and OIDC display metadata. */
export async function fetchAuthProviders(): Promise<IAuthProviders> {
  const { data, error, response } = await apiClient.GET("/api/v1/auth/providers");
  if (data) return data;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

/** The signed-in user, or null when there is no valid session. */
export async function fetchMe(): Promise<IMe | null> {
  const { data, error, response } = await apiClient.GET("/api/v1/auth/me");
  if (data) return data;
  if (response.status === 401) return null;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

export async function login(username: string, password: string): Promise<IMe> {
  const { data, error, response } = await apiClient.POST("/api/v1/auth/login", { body: { username, password } });
  if (data) return data;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

const LOGOUT_TIMEOUT_MS = 15_000;

/**
 * Ends the given session on the server. Rejects when that is not confirmed; safe to repeat.
 * A 409 means the browser has since signed in again, and that newer session was left alone.
 */
export async function logout(sessionId: string): Promise<void> {
  const { error, response } = await apiClient.POST("/api/v1/auth/logout", {
    body: { sessionId },
    signal: AbortSignal.timeout(LOGOUT_TIMEOUT_MS),
  });
  if (!response.ok) throw new ApiError(response.status, isProblem(error) ? error : undefined);
}
