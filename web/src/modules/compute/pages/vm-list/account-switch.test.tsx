import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LoginPage, RequireAuth, UserMenu } from "@/modules/auth";
import { GlobalFilterBar, globalFilterStore } from "@/modules/global-filter";
import { json, problem, renderRoutes, stubApi } from "@/shared/test/render";

import { VmListPage } from "./vm-list";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  globalFilterStore.reload();
});

const item = (id: string) => ({ id, name: id, labels: {}, createdAt: "", updatedAt: "" });

function setup(path: string) {
  let user: string | null = "alice";
  const calls = stubApi({
    "GET /api/v1/auth/providers": () => json(200, { local: true, oidc: { enabled: false, displayName: "" } }),
    "GET /api/v1/auth/me": () => (user ? json(200, { username: user, roles: [] }) : problem(401, "Unauthorized")),
    "POST /api/v1/auth/login": async (req) => {
      user = ((await req.json()) as { username: string }).username;
      return json(200, { username: user, roles: [] });
    },
    "POST /api/v1/auth/logout": () => {
      user = null;
      return new Response(null, { status: 204 });
    },
    "GET /api/v1/sites": () => json(200, { items: [item("site-a")] }),
    "GET /api/v1/projects": () => json(200, { items: [item("secret")] }),
    "GET /api/v1/providers": () => json(200, { items: [] }),
    "GET /api/v1/resources": () => json(200, { items: [] }),
    "GET /api/v1/capacity": () =>
      json(200, { vms: { total: 0, vcpus: 0, memoryMiB: 0, byStatus: [], byArch: [], incomplete: false } }),
  });
  const page = (
    <RequireAuth>
      <GlobalFilterBar />
      <UserMenu />
      <VmListPage />
    </RequireAuth>
  );
  const router = renderRoutes([{ path: "/login", element: <LoginPage /> }, { path: "/compute", element: page }], path);
  const scopes = () =>
    calls
      .map((c) => new URL(c.url))
      .filter((u) => ["/api/v1/resources", "/api/v1/capacity"].includes(u.pathname))
      .map((u) => [u.searchParams.get("siteId"), u.searchParams.get("projectId")]);
  const signOutThenIn = async (username: string) => {
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    const name = await screen.findByLabelText("Username");
    calls.length = 0;
    fireEvent.change(name, { target: { value: username } });
    fireEvent.change(screen.getByLabelText("Password"), { target: { value: "pw" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => expect(router.state.location.pathname).not.toBe("/login"));
    if (router.state.location.pathname !== "/compute") await router.navigate("/compute");
    await waitFor(() => expect(scopes().length).toBeGreaterThanOrEqual(2));
  };
  return { router, scopes, signOutThenIn };
}

describe("Site/Project across accounts", () => {
  it("never sends or shows alice's scope for bob, and restores it for alice", async () => {
    localStorage.setItem("semar.global-filter.v1", '{"siteId":"site-legacy"}');
    const { router, scopes, signOutThenIn } = setup("/compute?siteId=site-a&projectId=secret");
    await waitFor(() => expect(scopes()).toContainEqual(["site-a", "secret"]));
    expect(localStorage.getItem("semar.global-filter.v1")).toBeNull();

    await signOutThenIn("bob");
    expect(await screen.findByText(/No virtual machines yet/)).toBeTruthy();
    expect(scopes().every(([site, project]) => site === null && project === null)).toBe(true);
    expect(router.state.location.search).toBe("");
    expect(screen.queryByRole("list", { name: "Active filters" })).toBeNull();

    await signOutThenIn("alice");
    await waitFor(() => expect(router.state.location.search).toBe("?siteId=site-a&projectId=secret"));
    expect(scopes().every(([site, project]) => site === "site-a" && project === "secret")).toBe(true);
  });
});
