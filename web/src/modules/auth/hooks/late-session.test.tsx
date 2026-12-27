import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, problem, stubApi } from "@/shared/test/render";

import type { IMe } from "../services/auth-service";
import { getAuthSessionIdentity, getAuthSessionScope, transitionAuthSession } from "../stores/auth-session";

import { authKeys } from "./auth-keys";
import { useLogout } from "./use-logout";
import { useMe } from "./use-me";

const alice: IMe = { username: "alice", sessionId: "s-alice", roles: [{ role: "admin" }] };
const bob: IMe = { username: "bob", sessionId: "s-bob", roles: [{ role: "viewer", projectId: "payment" }] };

function setup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  transitionAuthSession(qc, alice);
  return { qc, wrapper };
}

/** Reads every asserted field during render, since React Query re-renders only for fields in use. */
function useMeState() {
  const { data, isError, fetchStatus, refetch } = useMe();
  return { data, isError, fetchStatus, refetch };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("late answers from an earlier session", () => {
  it.each([
    ["alice's profile", () => json(200, alice)],
    ["a 401", () => problem(401, "Unauthorized")],
    ["a 500", () => problem(500, "Internal Server Error")],
  ])("keeps bob signed in when /auth/me answers late with %s", async (_label, late) => {
    let release: ((res: Response) => void) | undefined;
    stubApi({ "GET /api/v1/auth/me": () => new Promise<Response>((resolve) => (release = resolve)) });
    const { qc, wrapper } = setup();
    const { result } = renderHook(() => useMeState(), { wrapper });
    act(() => void result.current.refetch());
    await waitFor(() => expect(release).toBeDefined());

    act(() => transitionAuthSession(qc, null));
    act(() => transitionAuthSession(qc, bob));
    const bobScope = getAuthSessionScope();
    expect(qc.isFetching()).toBe(1);
    await act(async () => release!(late()));

    await waitFor(() => {
      expect(qc.isFetching()).toBe(0);
      expect(result.current.fetchStatus).toBe("idle");
    });
    expect(result.current.isError).toBe(false);
    expect(result.current.data).toEqual(bob);
    expect(getAuthSessionScope()).toBe(bobScope);
  });

  it("clears alice's data when /auth/me reports that her session expired", async () => {
    stubApi({ "GET /api/v1/auth/me": () => problem(401, "Unauthorized") });
    const { qc, wrapper } = setup();
    const key = ["compute", getAuthSessionScope(), "vms"];
    qc.setQueryData(key, { items: ["secret-a"] });
    const { result } = renderHook(() => useMeState(), { wrapper });
    act(() => void result.current.refetch());

    await waitFor(() => expect(result.current.data).toBeNull());
    expect(qc.getQueryData(key)).toBeUndefined();
  });

  it("does not sign bob out when alice's logout settles late", async () => {
    let release: ((res: Response) => void) | undefined;
    stubApi({ "POST /api/v1/auth/logout": () => new Promise<Response>((resolve) => (release = resolve)) });
    const { qc, wrapper } = setup();
    const { result } = renderHook(() => useLogout(), { wrapper });
    act(() => result.current.mutate(alice.sessionId));
    await waitFor(() => expect(release).toBeDefined());

    act(() => transitionAuthSession(qc, bob));
    await act(async () => release!(new Response(null, { status: 204 })));

    await waitFor(() => expect(result.current.isPending).toBe(false));
    expect(qc.getQueryData(authKeys.me())).toEqual(bob);
  });

  it("starts a new generation when /auth/me reports a newer session of the same user", async () => {
    stubApi({ "GET /api/v1/auth/me": () => json(200, { ...alice, sessionId: "s-alice-2" }) });
    const { qc, wrapper } = setup();
    const scope = getAuthSessionScope();
    const { result } = renderHook(() => useMeState(), { wrapper });
    act(() => void result.current.refetch());

    await waitFor(() => expect(result.current.data?.sessionId).toBe("s-alice-2"));
    expect(getAuthSessionScope()).not.toBe(scope);
    expect(qc.isFetching()).toBe(0);
  });

  it.each(["succeeds", "fails"])("forgets alice at once on a 409, also when /auth/me %s later", async (outcome) => {
    let release: ((res: Response) => void) | undefined;
    stubApi({
      "GET /api/v1/auth/me": () => new Promise<Response>((resolve) => (release = resolve)),
      "POST /api/v1/auth/logout": () => problem(409, "Conflict"),
    });
    const { qc, wrapper } = setup();
    const key = ["compute", getAuthSessionScope(), "vms"];
    qc.setQueryData(key, { items: ["secret-a"] });
    const { result } = renderHook(() => ({ me: useMeState(), logout: useLogout() }), { wrapper });
    act(() => result.current.logout.mutate(alice.sessionId));

    await waitFor(() => expect(release).toBeDefined());
    expect(qc.getQueryData(key)).toBeUndefined();
    expect(result.current.me.data).toBeUndefined();
    expect(getAuthSessionIdentity()).toBeNull();
    await act(async () => release!(outcome === "succeeds" ? json(200, bob) : problem(503, "Service Unavailable")));
    await waitFor(() => expect(result.current.me.fetchStatus).toBe("idle"));
    expect(result.current.me.data).toEqual(outcome === "succeeds" ? bob : undefined);
    expect(result.current.me.isError).toBe(outcome === "fails");
  });
});
