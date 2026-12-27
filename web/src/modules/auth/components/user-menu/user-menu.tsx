import { LogOut } from "lucide-react";
import { useState } from "react";
import { useNavigate } from "react-router";

import { ApiError } from "@/shared/api-client";

import { useLogout } from "../../hooks/use-logout";
import { useMe } from "../../hooks/use-me";
import { dismissSignOutSuperseded, useSignOutSuperseded } from "../../stores/auth-session";

import { userMenuStyles as styles } from "./user-menu.styles";

export function UserMenu() {
  const { data: me } = useMe();
  const logout = useLogout();
  const navigate = useNavigate();
  // Kept outside the mutation, which forgets its error as soon as a retry starts.
  // A retry belongs to the session whose sign-out failed, never to a later one.
  const [failed, setFailed] = useState<{ error: Error; sessionId: string } | null>(null);
  const superseded = useSignOutSuperseded();
  if (!me) return null;

  const roles = me.roles.map((r) => (r.projectId ? `${r.role} · ${r.projectId}` : r.role)).join(", ");
  const roleLabel = roles || "no roles";
  const failure = failed && failed.sessionId === me.sessionId ? failed.error : null;
  const requestId = failure instanceof ApiError ? failure.requestId : undefined;
  const signOut = () =>
    logout.mutate(me.sessionId, {
      onSuccess: () => navigate("/login", { replace: true }),
      onError: (error, sessionId) => setFailed({ error, sessionId }),
    });
  return (
    <div className={styles.root}>
      {failure && (
        <div className={styles.failure}>
          <p role="alert">
            Sign-out failed. Your session may still be active.
            {requestId && <span className={styles.requestId}>Request ID: {requestId}</span>}
          </p>
          <button
            type="button"
            className={styles.retry}
            aria-disabled={logout.isPending}
            onClick={() => !logout.isPending && signOut()}
          >
            {logout.isPending ? "Signing out…" : "Try again"}
          </button>
        </div>
      )}
      {superseded && (
        <div className={styles.notice}>
          <p role="status">
            This browser has a newer sign-in, shown below. It was not signed out. Your earlier session may still be
            active until it expires.
          </p>
          <button type="button" className={styles.retry} onClick={dismissSignOutSuperseded}>
            Dismiss
          </button>
        </div>
      )}
      <div className={styles.row}>
        <div className={styles.who}>
          <div className={styles.name} title={me.username}>
            {me.username}
          </div>
          <div className={styles.role} title={roleLabel}>
            {roleLabel}
          </div>
        </div>
        <button
          type="button"
          className={styles.logout}
          disabled={logout.isPending}
          onClick={signOut}
          aria-label="Sign out"
        >
          <LogOut className={styles.logoutIcon} aria-hidden="true" />
        </button>
      </div>
    </div>
  );
}
