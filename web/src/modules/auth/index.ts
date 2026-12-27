// Pages
export { LoginPage } from "./pages/login";

// Components
export { RequireAuth } from "./components/require-auth";
export { UserMenu } from "./components/user-menu";

// Hooks
export { authKeys } from "./hooks/auth-keys";
export { useIsAdmin } from "./hooks/use-is-admin";
export { useMe } from "./hooks/use-me";

// Session
export {
  extractAuthGeneration,
  getAuthSessionGeneration,
  getAuthSessionIdentity,
  getAuthSessionScope,
  runInCurrentAuthSession,
  suspendAuthSession,
  syncAuthIdentity,
  transitionAuthSession,
  useAuthSessionScope,
  watchOtherTabs,
} from "./stores/auth-session";

// Utils
export { canOperate, isGlobalAdmin } from "./utils/roles";

// Types
export type { IAuthProviders, IMe } from "./services/auth-service";
