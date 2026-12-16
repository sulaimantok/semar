import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, renderRoutes, stubApi } from "@/shared/test/render";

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
});
