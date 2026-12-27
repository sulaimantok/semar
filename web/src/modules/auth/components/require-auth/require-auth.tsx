import { Fragment, type ReactNode, useState } from "react";
import { Navigate, useLocation } from "react-router";

import { useMe } from "../../hooks/use-me";
import { hasAuthSessionEnded, useAuthSessionScope } from "../../stores/auth-session";

import { requireAuthStyles as styles } from "./require-auth.styles";

/** Global filter parameters, which belong to the user who chose them. */
const USER_SCOPE_PARAMS = ["siteId", "projectId"];

// The next user in this tab must not inherit the last one's Site / Project.
function withoutUserScope(search: string): string {
  const params = new URLSearchParams(search);
  if (!USER_SCOPE_PARAMS.some((key) => params.has(key))) return search;
  USER_SCOPE_PARAMS.forEach((key) => params.delete(key));
  const rest = params.toString();
  return rest ? `?${rest}` : "";
}

/** Renders children for signed-in users and sends others to /login. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const { data: me, isPending, isError, refetch } = useMe();
  const location = useLocation();
  const sessionScope = useAuthSessionScope();
  // The user the current URL belongs to; null until someone is known, so deep links keep their Site / Project.
  const [urlOwner, setUrlOwner] = useState<string | null>(null);

  if (isPending) return <div className={styles.pending}>Loading…</div>;
  // A failed check says nothing about the session, so keep a known user and never imply a sign-out.
  if (isError && me === undefined) {
    return (
      <div className={styles.pending}>
        <div className={styles.failure}>
          <p role="alert">Could not check your session. You may still be signed in.</p>
          <button type="button" className={styles.retry} onClick={() => void refetch()}>
            Try again
          </button>
        </div>
      </div>
    );
  }
  if (!me) {
    // Deep links opened while signed out keep their Site / Project.
    const search = hasAuthSessionEnded() ? withoutUserScope(location.search) : location.search;
    const next = encodeURIComponent(location.pathname + search);
    return <Navigate to={`/login?next=${next}`} replace />;
  }
  if (me.username !== urlOwner) {
    const search = withoutUserScope(location.search);
    if (urlOwner !== null && search !== location.search) {
      return <Navigate to={location.pathname + search} replace />;
    }
    setUrlOwner(me.username);
  }
  // Key by session scope so switching accounts unmounts local component state immediately.
  return <Fragment key={sessionScope}>{children}</Fragment>;
}
