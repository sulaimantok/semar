import type { QueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";

import { authKeys } from "../hooks/auth-keys";
import type { IMe } from "../services/auth-service";

let generation = 0;
let identity: string | null = null;
let sessionEnded = false;
let signOutSuperseded = false;
const listeners = new Set<() => void>();

function emit() {
  listeners.forEach((listener) => listener());
}

function isAuthProvidersKey(queryKey: readonly unknown[]): boolean {
  return queryKey[0] === "auth" && queryKey[1] === "providers";
}

function isAuthMeKey(queryKey: readonly unknown[]): boolean {
  return queryKey[0] === "auth" && queryKey[1] === "me";
}

function setIdentity(next: string | null) {
  sessionEnded = next === null && (identity !== null || sessionEnded);
  identity = next;
}

/** Monotonic counter bumped on every auth session transition. */
export function getAuthSessionGeneration(): number {
  return generation;
}

/** Current username, or null when signed out. */
export function getAuthSessionIdentity(): string | null {
  return identity;
}

/** True when signed out after a session in this tab, false on a fresh anonymous visit. */
export function hasAuthSessionEnded(): boolean {
  return sessionEnded;
}

export function dismissSignOutSuperseded(): void {
  signOutSuperseded = false;
  emit();
}

/** True after a sign-out was refused because the browser already had a newer session. */
const getSignOutSuperseded = () => signOutSuperseded;

export function useSignOutSuperseded(): boolean {
  return useSyncExternalStore(subscribeAuthSession, getSignOutSuperseded, getSignOutSuperseded);
}

/** Cache-key segment isolating query entries by user identity and session generation. */
export function getAuthSessionScope(): string {
  return `${identity ?? "anon"}:${generation}`;
}

export function subscribeAuthSession(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useAuthSessionScope(): string {
  return useSyncExternalStore(subscribeAuthSession, getAuthSessionScope, getAuthSessionScope);
}

/** Extracts the numeric session generation suffix from a scoped query key, if present. */
export function extractAuthGeneration(queryKey: readonly unknown[]): number | undefined {
  const scope = queryKey[1];
  if (typeof scope !== "string") return undefined;
  const match = /:(\d+)$/.exec(scope);
  return match ? Number(match[1]) : undefined;
}

/** Updates identity when /auth/me resolves without clobbering active cache for the same user. */
export function syncAuthIdentity(me: IMe | null): void {
  if (me) announceSession({ current: me.sessionId });
  const nextIdentity = me?.username ?? null;
  if (nextIdentity === identity) return;
  setIdentity(nextIdentity);
  generation += 1;
  emit();
}

// The generation moves first so late answers are discarded.
function dropSession(queryClient: QueryClient, nextIdentity: string | null) {
  generation += 1;
  setIdentity(nextIdentity);
  const dropPredicate = (query: { queryKey: readonly unknown[] }) =>
    !isAuthProvidersKey(query.queryKey) && !isAuthMeKey(query.queryKey);
  void queryClient.cancelQueries({ predicate: dropPredicate });
  queryClient.removeQueries({ predicate: dropPredicate });
}

/** Starts a new session on login, logout, or expiry. */
export function transitionAuthSession(queryClient: QueryClient, nextMe: IMe | null): void {
  const previous = queryClient.getQueryData<IMe | null>(authKeys.me());
  dropSession(queryClient, nextMe?.username ?? null);
  signOutSuperseded = false;
  queryClient.setQueryData(authKeys.me(), nextMe);
  emit();
  if (nextMe) announceSession({ current: nextMe.sessionId });
  else if (previous) announceSession({ ended: previous.sessionId });
}

/**
 * For when the browser no longer holds the session this tab shows. Drops everything of the old
 * user at once, their profile included, and asks the server who is signed in now. Until it
 * answers nobody is known, so RequireAuth renders no protected page.
 */
export function suspendAuthSession(queryClient: QueryClient, { signOutRefused = false } = {}): void {
  dropSession(queryClient, null);
  signOutSuperseded = signOutRefused;
  void queryClient.resetQueries({ queryKey: authKeys.me() });
  emit();
}

type ISessionNews = { current: string } | { ended: string };

// Any script of this origin can post here, such as a tab running another release.
function isSessionNews(value: unknown): value is ISessionNews {
  if (typeof value !== "object" || value === null) return false;
  const id = "ended" in value ? value.ended : "current" in value ? value.current : undefined;
  return typeof id === "string" && id !== "";
}

let channel: BroadcastChannel | undefined;

/** Undefined where the browser lacks the API or blocks it; tabs then learn of changes from the server alone. */
function openChannel(): BroadcastChannel | undefined {
  try {
    return new BroadcastChannel("semar.auth-session");
  } catch {
    return undefined;
  }
}

function announceSession(news: ISessionNews) {
  channel?.postMessage(news);
}

/**
 * Follows sign-ins and sign-outs in the browser's other tabs, which share this tab's cookie.
 * Session IDs are no credentials, and the channel stays within the origin.
 */
export function watchOtherTabs(queryClient: QueryClient): () => void {
  const own = openChannel();
  channel = own;
  if (own) {
    own.onmessage = ({ data: news }: MessageEvent<unknown>) => {
      const shown = queryClient.getQueryData<IMe | null>(authKeys.me())?.sessionId;
      if (!shown || !isSessionNews(news)) return;
      if ("ended" in news ? news.ended === shown : news.current !== shown) suspendAuthSession(queryClient);
    };
  }
  // A page restored by Back or Forward missed all of that, so check as on a fresh load.
  const onPageShow = (event: PageTransitionEvent) => {
    if (event.persisted && identity !== null) suspendAuthSession(queryClient);
  };
  globalThis.addEventListener("pageshow", onPageShow);
  return () => {
    own?.close();
    if (channel === own) channel = undefined;
    globalThis.removeEventListener("pageshow", onPageShow);
  };
}

/** Discards results that resolve after the session generation has changed. */
export async function runInCurrentAuthSession<T>(fn: () => Promise<T>): Promise<T> {
  const startGeneration = generation;
  const result = await fn();
  if (generation !== startGeneration) {
    throw new DOMException("Session changed while request was in flight", "AbortError");
  }
  return result;
}
