import { useState, type FormEvent } from "react";
import { Navigate, useNavigate, useSearchParams } from "react-router";

import { ApiError } from "@/shared/api-client";

import { useAuthProviders } from "../../hooks/use-auth-providers";
import { useLogin } from "../../hooks/use-login";
import { useMe } from "../../hooks/use-me";

import { loginStyles as styles } from "./login.styles";

const OIDC_ERROR_MESSAGES: Record<string, string> = {
  access_denied: "Single sign-on was cancelled or denied.",
  account_disabled: "This account is disabled. Contact an administrator.",
  invalid_state: "Your sign-in session expired or could not be verified. Please try again.",
  idp_error: "The identity provider returned an error. Please try again.",
  callback_failed: "Single sign-on could not be completed. Please try again.",
};

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

/** Only same-app paths are accepted as redirect targets (no open redirect). */
function safeNext(next: string | null): string {
  if (!next || !next.startsWith("/") || next.startsWith("//") || next.includes("\\") || hasControlChar(next)) {
    return "/";
  }
  return next;
}

function oidcLoginHref(next: string): string {
  if (next === "/") return "/api/v1/auth/oidc/login";
  return `/api/v1/auth/oidc/login?next=${encodeURIComponent(next)}`;
}

function oidcErrorMessage(code: string | null): string | null {
  if (!code) return null;
  if (Object.hasOwn(OIDC_ERROR_MESSAGES, code)) {
    return OIDC_ERROR_MESSAGES[code] ?? "Single sign-on failed. Please try again.";
  }
  return "Single sign-on failed. Please try again.";
}

function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 401) return "Invalid username or password.";
    if (err.status === 429) return "Too many attempts. Wait a few minutes and try again.";
    return err.message;
  }
  return "Cannot reach the SEMAR API.";
}

export function LoginPage() {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const { data: me } = useMe();
  const { data: providers, isPending: providersPending } = useAuthProviders();
  const login = useLogin();
  const next = safeNext(params.get("next"));
  const ssoError = oidcErrorMessage(params.get("oidc_error"));

  if (me) return <Navigate to={next} replace />;

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    login.mutate({ username, password }, { onSuccess: () => navigate(next, { replace: true }) });
  };

  const oidcEnabled = providers?.oidc.enabled === true;
  const oidcLabel = `Sign in with ${providers?.oidc.displayName.trim() || "SSO"}`;
  const alertText = login.isError ? errorMessage(login.error) : ssoError;

  return (
    <main className={styles.page}>
      <section className={styles.card} aria-labelledby="login-title">
        <header className={styles.header}>
          <h1 id="login-title" className={styles.title}>
            Sign in to SEMAR
          </h1>
          <p className={styles.subtitle}>Unified cloud control plane</p>
        </header>
        <div className={styles.alertSlot}>
          {alertText && (
            <p className={styles.error} role="alert">
              {alertText}
            </p>
          )}
        </div>
        <form className={styles.form} onSubmit={onSubmit}>
          <label className={styles.field}>
            <span className={styles.label}>Username</span>
            <input
              className={styles.input}
              name="username"
              autoComplete="username"
              required
              value={username}
              onChange={(e) => setUsername(e.target.value)}
            />
          </label>
          <label className={styles.field}>
            <span className={styles.label}>Password</span>
            <input
              className={styles.input}
              name="password"
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </label>
          <button type="submit" className={styles.submit} disabled={login.isPending}>
            {login.isPending ? "Signing in…" : "Sign in"}
          </button>
        </form>
        {providersPending ? (
          <div className={styles.ssoPlaceholder} data-testid="sso-placeholder" aria-hidden="true">
            <div className={styles.ssoPlaceholderDivider} />
            <div className={styles.ssoPlaceholderButton} />
          </div>
        ) : (
          oidcEnabled && (
            <div className={styles.ssoSection}>
              <div className={styles.divider} aria-hidden="true">
                <span className={styles.dividerLine} />
                <span>or</span>
                <span className={styles.dividerLine} />
              </div>
              <a className={styles.ssoButton} href={oidcLoginHref(next)}>
                <span className={styles.ssoLabel}>{oidcLabel}</span>
              </a>
            </div>
          )
        )}
      </section>
    </main>
  );
}
