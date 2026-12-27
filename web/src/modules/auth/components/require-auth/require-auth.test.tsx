import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { createMemoryRouter, RouterProvider, useLocation } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, problem, renderRoutes, stubApi } from "@/shared/test/render";

import { suspendAuthSession, transitionAuthSession } from "../../stores/auth-session";

import { RequireAuth } from "./require-auth";

const routes = [
  { path: "/login", element: <p>login page</p> },
  { path: "/compute", element: <RequireAuth><p>secret page</p></RequireAuth> },
];

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("RequireAuth", () => {
  it("redirects anonymous users to /login with next", async () => {
    stubApi({ "GET /api/v1/auth/me": () => problem(401, "Unauthorized") });
    // Must stay the first test: no session has ended yet, so the deep link keeps its Site.
    const router = renderRoutes(routes, "/compute?siteId=site-a");
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    expect(router.state.location.search).toBe("?next=%2Fcompute%3FsiteId%3Dsite-a");
  });

  it("renders the page for signed-in users", async () => {
    stubApi({ "GET /api/v1/auth/me": () => json(200, { username: "admin", sessionId: "s-admin", roles: [] }) });
    renderRoutes(routes, "/compute");
    expect(await screen.findByText("secret page")).toBeTruthy();
  });

  it("drops Site/Project from next once a session has ended in this tab", async () => {
    transitionAuthSession(new QueryClient(), { username: "alice", sessionId: "s-alice", roles: [] });
    transitionAuthSession(new QueryClient(), null);
    stubApi({ "GET /api/v1/auth/me": () => problem(401, "Unauthorized") });
    const router = renderRoutes(routes, "/compute?status=error&siteId=site-a&projectId=secret");
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    expect(new URLSearchParams(router.state.location.search).get("next")).toBe("/compute?status=error");
  });

  it("offers a retry instead of /login when the session check fails", async () => {
    let healthy = false;
    stubApi({
      "GET /api/v1/auth/me": () =>
        healthy ? json(200, { username: "alice", sessionId: "s-alice", roles: [] }) : problem(503, "Service Unavailable"),
    });
    const router = renderRoutes(routes, "/compute");
    expect((await screen.findByRole("alert")).textContent).toContain("Could not check your session");
    expect(router.state.location.pathname).toBe("/compute");

    healthy = true;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("secret page")).toBeTruthy();
  });

  it("keeps a known user on the page when a later session check fails", async () => {
    stubApi({ "GET /api/v1/auth/me": () => problem(503, "Service Unavailable") });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    transitionAuthSession(qc, { username: "alice", sessionId: "s-alice", roles: [] });
    await qc.invalidateQueries();
    const router = createMemoryRouter(routes, { initialEntries: ["/compute"] });
    render(
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
    await waitFor(() => expect(qc.getQueryState(["auth", "me"])?.status).toBe("error"));
    expect(screen.getByText("secret page")).toBeTruthy();
    expect(router.state.location.pathname).toBe("/compute");
  });

  it("remounts protected children when the session identity or generation changes", async () => {
    function StatefulChild() {
      const [draft, setDraft] = useState("initial");
      return (
        <button type="button" onClick={() => setDraft("alice-local-state")}>
          state:{draft}
        </button>
      );
    }

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    transitionAuthSession(qc, { username: "alice", sessionId: "s-alice", roles: [{ role: "admin" }] });
    const router = createMemoryRouter(
      [
        { path: "/login", element: <p>login page</p> },
        { path: "/compute", element: <RequireAuth><StatefulChild /></RequireAuth> },
      ],
      { initialEntries: ["/compute"] },
    );

    render(
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );

    const btn = await screen.findByRole("button", { name: "state:initial" });
    act(() => btn.click());
    expect(screen.getByRole("button", { name: "state:alice-local-state" })).toBeTruthy();

    act(() => {
      transitionAuthSession(qc, { username: "bob", sessionId: "s-bob", roles: [{ role: "viewer" }] });
    });

    expect(await screen.findByRole("button", { name: "state:initial" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "state:alice-local-state" })).toBeNull();
  });

  it.each([
    ["bob", "?status=error"],
    ["alice", "?status=error&siteId=site-a&projectId=secret"],
  ])("when %s takes over the tab, the URL becomes %s", async (user, search) => {
    let me = { username: "alice", sessionId: "s-1", roles: [] };
    stubApi({ "GET /api/v1/auth/me": () => json(200, me) });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const seen: string[] = [];
    function Child() {
      seen.push(useLocation().search);
      return <p>secret page</p>;
    }
    const router = createMemoryRouter([{ path: "/compute", element: <RequireAuth><Child /></RequireAuth> }], {
      initialEntries: ["/compute?status=error&siteId=site-a&projectId=secret"],
    });
    render(
      <QueryClientProvider client={qc}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );
    await screen.findByText("secret page");
    expect(router.state.location.search).toContain("siteId=site-a");

    me = { username: user, sessionId: "s-2", roles: [] };
    seen.length = 0;
    act(() => suspendAuthSession(qc));
    expect(screen.queryByText("secret page")).toBeNull();
    await screen.findByText("secret page");
    expect(router.state.location.search).toBe(search);
    expect(new Set(seen)).toEqual(new Set([search]));
    // The new user's own choice stays.
    await act(() => router.navigate("/compute?siteId=site-b"));
    expect(router.state.location.search).toBe("?siteId=site-b");
  });
});
