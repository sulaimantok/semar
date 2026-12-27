import { QueryClient } from "@tanstack/react-query";
import { describe, expect, it, vi } from "vitest";

import { authKeys } from "../hooks/auth-keys";

import {
  extractAuthGeneration,
  getAuthSessionGeneration,
  getAuthSessionScope,
  runInCurrentAuthSession,
  transitionAuthSession,
} from "./auth-session";

describe("auth-session", () => {
  it("bumps generation, clears non-provider queries, and cancels in-flight requests on transition", async () => {
    const qc = new QueryClient();
    const cancelSpy = vi.spyOn(qc, "cancelQueries");

    transitionAuthSession(qc, { username: "alice", sessionId: "s-alice", roles: [{ role: "admin" }] });
    const aliceGen = getAuthSessionGeneration();
    const aliceScope = getAuthSessionScope();
    expect(aliceScope).toBe(`alice:${aliceGen}`);

    qc.setQueryData(authKeys.providers(), { local: true, oidc: { enabled: false, displayName: "" } });
    qc.setQueryData(["compute", aliceScope, "vms"], { items: ["secret-a"] });
    qc.setQueryData(["global-filter", aliceScope, "sites"], [{ id: "site-a", name: "Site A" }]);

    // Expiry clears alice's data while preserving auth provider metadata.
    transitionAuthSession(qc, null);
    expect(getAuthSessionGeneration()).toBe(aliceGen + 1);
    expect(getAuthSessionScope()).toBe(`anon:${aliceGen + 1}`);
    expect(cancelSpy).toHaveBeenCalled();
    expect(qc.getQueryData(["compute", aliceScope, "vms"])).toBeUndefined();
    expect(qc.getQueryData(["global-filter", aliceScope, "sites"])).toBeUndefined();
    expect(qc.getQueryData(authKeys.providers())).toBeTruthy();
    expect(qc.getQueryData(authKeys.me())).toBeNull();

    // New login gets a distinct generation and identity scope.
    transitionAuthSession(qc, { username: "bob", sessionId: "s-bob", roles: [{ role: "viewer", projectId: "payment" }] });
    expect(getAuthSessionGeneration()).toBe(aliceGen + 2);
    expect(getAuthSessionScope()).toBe(`bob:${aliceGen + 2}`);
  });

  it("discards late in-flight responses from a previous session generation", async () => {
    const qc = new QueryClient();
    transitionAuthSession(qc, { username: "alice", sessionId: "s-alice", roles: [{ role: "admin" }] });

    let resolveLate: ((value: string) => void) | undefined;
    const inflight = runInCurrentAuthSession(
      () =>
        new Promise<string>((resolve) => {
          resolveLate = resolve;
        }),
    );

    transitionAuthSession(qc, { username: "bob", sessionId: "s-bob", roles: [{ role: "viewer" }] });
    resolveLate!("alice-secret-vm");

    await expect(inflight).rejects.toMatchObject({ name: "AbortError" });
  });

  it("extracts generation numbers from scoped query keys", () => {
    expect(extractAuthGeneration(["compute", "alice:7", "vms"])).toBe(7);
    expect(extractAuthGeneration(["global-filter", "anon:0", "sites"])).toBe(0);
    expect(extractAuthGeneration(["auth", "me"])).toBeUndefined();
    expect(extractAuthGeneration(["settings", "providers"])).toBeUndefined();
  });
});
