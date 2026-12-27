import { getAuthSessionIdentity } from "@/modules/auth";

/**
 * The global Site / Project filter (roadmap §3.5). It is UI state, not
 * server data: a choice kept in localStorage under the signed-in user's name,
 * so it survives reloads and never reaches another account. Storage may be
 * unavailable (private mode), so every access is guarded and the filter
 * falls back to "All".
 */
export interface IGlobalFilter {
  siteId?: string;
  projectId?: string;
}

// v1 did not record whose choice it was, so it is dropped instead of migrated.
const LEGACY_KEY = "semar.global-filter.v1";

function storageKey(user: string): string {
  return `semar.global-filter.v2:${user}`;
}

function load(user: string | null): IGlobalFilter {
  try {
    globalThis.localStorage?.removeItem(LEGACY_KEY);
    if (user === null) return {};
    const raw = globalThis.localStorage?.getItem(storageKey(user));
    if (!raw) return {};
    const v = JSON.parse(raw) as unknown;
    if (typeof v !== "object" || v === null) return {};
    const { siteId, projectId } = v as Record<string, unknown>;
    return {
      siteId: typeof siteId === "string" && siteId ? siteId : undefined,
      projectId: typeof projectId === "string" && projectId ? projectId : undefined,
    };
  } catch {
    return {};
  }
}

function save(user: string | null, f: IGlobalFilter) {
  if (user === null) return;
  try {
    globalThis.localStorage?.setItem(storageKey(user), JSON.stringify(f));
  } catch {
    // Not persisted; the filter still applies for this session.
  }
}

let owner = getAuthSessionIdentity();
let state: IGlobalFilter = load(owner);
const listeners = new Set<() => void>();

// Checked on every read, so no render or request can see the previous user's choice.
function current(): IGlobalFilter {
  const user = getAuthSessionIdentity();
  if (user !== owner) {
    owner = user;
    state = load(user);
  }
  return state;
}

export const globalFilterStore = {
  get: current,
  subscribe(listener: () => void): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
  set(patch: IGlobalFilter) {
    state = { ...current(), ...patch };
    if (!state.siteId) delete state.siteId;
    if (!state.projectId) delete state.projectId;
    save(owner, state);
    listeners.forEach((l) => l());
  },
  reset() {
    globalFilterStore.set({ siteId: undefined, projectId: undefined });
  },
  /** Re-reads storage; for tests. */
  reload() {
    owner = getAuthSessionIdentity();
    state = load(owner);
    listeners.forEach((l) => l());
  },
};
