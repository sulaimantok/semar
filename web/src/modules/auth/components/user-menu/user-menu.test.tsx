import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, problem, renderRoutes, stubApi } from "@/shared/test/render";

import { RequireAuth } from "../require-auth";

import { UserMenu } from "./user-menu";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("UserMenu", () => {
  it("renders title attributes on truncated username and roles and meets the 44px logout tap target", async () => {
    const longUsername = "aleksandra.wisniewska-kowalczyk@northwind-industries-holdings.example.com";
    const calls = stubApi({
      "GET /api/v1/auth/me": () =>
        json(200, {
          username: longUsername,
          roles: [
            { role: "operator", projectId: "northwind-platform-prod-eu-west-1" },
            { role: "viewer", projectId: "northwind-staging" },
          ],
        }),
      "POST /api/v1/auth/logout": () => new Response(null, { status: 204 }),
    });

    const router = renderRoutes(
      [
        { path: "/", element: <UserMenu /> },
        { path: "/login", element: <p>login page</p> },
      ],
      "/",
    );

    const nameEl = await screen.findByText(longUsername);
    expect(nameEl.getAttribute("title")).toBe(longUsername);
    expect(nameEl.className).toContain("truncate");
    expect(nameEl.parentElement?.className).toContain("min-w-0");

    const roleText = "operator · northwind-platform-prod-eu-west-1, viewer · northwind-staging";
    const roleEl = screen.getByText(roleText);
    expect(roleEl.getAttribute("title")).toBe(roleText);
    expect(roleEl.className).toContain("truncate");

    const logoutBtn = screen.getByRole("button", { name: "Sign out" });
    expect(logoutBtn.className).toContain("min-h-11");
    expect(logoutBtn.className).toContain("shrink-0");

    fireEvent.click(logoutBtn);
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    expect(calls.some((c) => c.method === "POST" && new URL(c.url).pathname === "/api/v1/auth/logout")).toBe(true);
  });

  it.each([
    ["the server refuses", () => problem(500, "Internal Server Error", "sign-out failed")],
    ["the network fails", () => Promise.reject(new TypeError("Failed to fetch"))],
  ])("stays signed in and offers a retry when %s", async (_label, fail) => {
    let healthy = false;
    let release: (() => void) | undefined;
    stubApi({
      "GET /api/v1/auth/me": () => json(200, { username: "alice", roles: [] }),
      "POST /api/v1/auth/logout": async () => {
        if (!healthy) return fail();
        await new Promise<void>((resolve) => (release = resolve));
        return new Response(null, { status: 204 });
      },
    });
    const router = renderRoutes(
      [
        { path: "/", element: <UserMenu /> },
        { path: "/login", element: <p>login page</p> },
      ],
      "/",
    );

    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Sign-out failed. Your session may still be active.");
    expect(router.state.location.pathname).toBe("/");
    expect(screen.getByText("alice")).toBeTruthy();

    healthy = true;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect((await screen.findByRole("button", { name: "Signing out…" })).getAttribute("aria-disabled")).toBe("true");
    expect(router.state.location.pathname).toBe("/");
    await waitFor(() => expect(release).toBeDefined());
    release!();
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
  });

  it.each(["bob", "alice"])("leaves a newer session of %s active when an earlier sign-out is retried", async (user) => {
    // As the server does it: the cookie decides, and the body must name the same session.
    let cookie = { username: "alice", sessionId: "s-1", roles: [] };
    let online = false;
    const bodies: unknown[] = [];
    const ended: string[] = [];
    stubApi({
      "GET /api/v1/auth/me": () => json(200, cookie),
      "POST /api/v1/auth/logout": async (req) => {
        const body = (await req.json()) as { sessionId: string };
        bodies.push(body);
        if (!online) throw new TypeError("Failed to fetch");
        if (body.sessionId !== cookie.sessionId) return problem(409, "Conflict");
        ended.push(cookie.sessionId);
        return new Response(null, { status: 204 });
      },
    });
    const menu = (
      <RequireAuth>
        <UserMenu />
      </RequireAuth>
    );
    const router = renderRoutes(
      [
        { path: "/", element: menu },
        { path: "/login", element: <p>login page</p> },
      ],
      "/",
    );
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    await screen.findByRole("alert");

    cookie = { username: user, sessionId: "s-2", roles: [] };
    online = true;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect((await screen.findByRole("status")).textContent).toContain("It was not signed out.");
    expect(bodies).toEqual([{ sessionId: "s-1" }, { sessionId: "s-1" }]);
    expect(ended).toEqual([]);
    expect(router.state.location.pathname).toBe("/");
    expect(screen.getByText(user)).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("status")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Sign out" }));
    await waitFor(() => expect(router.state.location.pathname).toBe("/login"));
    expect(ended).toEqual(["s-2"]);
  });

  it.each(["bob", "alice"])("shows nothing of the old session while %s's is unknown after a 409", async (user) => {
    let me: () => Response | Promise<Response> = () => json(200, { username: "alice", sessionId: "s-1", roles: [] });
    stubApi({
      "GET /api/v1/auth/me": () => me(),
      "POST /api/v1/auth/logout": () => problem(409, "Conflict"),
    });
    const page = (
      <RequireAuth>
        <p>secret of the old session</p>
        <UserMenu />
      </RequireAuth>
    );
    renderRoutes([{ path: "/", element: page }], "/");
    const signOut = await screen.findByRole("button", { name: "Sign out" });
    let answer: ((res: Response) => void) | undefined;
    me = () => new Promise<Response>((resolve) => (answer = resolve));
    fireEvent.click(signOut);

    await screen.findByText("Loading…");
    const expectNothingOld = () => expect(document.body.textContent).not.toMatch(/secret|alice/);
    expectNothingOld();
    await waitFor(() => expect(answer).toBeDefined());
    answer!(problem(503, "Service Unavailable"));
    expect((await screen.findByRole("alert")).textContent).toContain("Could not check your session.");
    expectNothingOld();

    me = () => json(200, { username: user, sessionId: "s-2", roles: [] });
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(user)).toBeTruthy();
    expect(screen.getByRole("status").textContent).toContain("It was not signed out.");
  });
});
