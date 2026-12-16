import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, problem, renderRoutes, stubApi } from "@/shared/test/render";

import { LoginPage } from "./login";

const routes = [
  { path: "/login", element: <LoginPage /> },
  { path: "/compute", element: <p>compute page</p> },
  { path: "/", element: <p>home page</p> },
];

function fillAndSubmit(username: string, password: string) {
  fireEvent.change(screen.getByLabelText("Username"), { target: { value: username } });
  fireEvent.change(screen.getByLabelText("Password"), { target: { value: password } });
  fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("LoginPage", () => {
  it("shows a uniform message for bad credentials", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "POST /api/v1/auth/login": () => problem(401, "Unauthorized", "invalid username or password"),
    });
    renderRoutes(routes, "/login");
    fillAndSubmit("admin", "wrong");
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "Invalid username or password.");
  });

  it("explains rate limiting", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "POST /api/v1/auth/login": () => problem(429, "Too Many Requests"),
    });
    renderRoutes(routes, "/login");
    fillAndSubmit("admin", "x");
    expect((await screen.findByRole("alert")).textContent).toContain("Too many attempts");
  });

  it("signs in, sends the CSRF header and returns to next", async () => {
    const calls = stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "POST /api/v1/auth/login": () => json(200, { username: "admin", roles: [{ role: "admin" }] }),
    });
    const router = renderRoutes(routes, "/login?next=%2Fcompute");
    fillAndSubmit("admin", "correct-password");
    await waitFor(() => expect(router.state.location.pathname).toBe("/compute"));
    const loginCall = calls.find((c) => c.method === "POST");
    expect(loginCall?.headers.get("X-Requested-By")).toBe("semar-web");
  });

  it("refuses off-site redirect targets", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "POST /api/v1/auth/login": () => json(200, { username: "admin", roles: [] }),
    });
    const router = renderRoutes(routes, "/login?next=%2F%2Fevil.example");
    fillAndSubmit("admin", "correct-password");
    await waitFor(() => expect(router.state.location.pathname).toBe("/"));
  });

  it("hides SSO button when OIDC is disabled", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "GET /api/v1/auth/providers": () => json(200, { local: true, oidc: { enabled: false, displayName: "" } }),
    });
    renderRoutes(routes, "/login");
    await waitFor(() => expect(screen.getByRole("button", { name: "Sign in" })).toBeTruthy());
    expect(screen.queryByRole("link", { name: /Sign in with/ })).toBeNull();
  });

  it("renders SSO link with custom displayName and safe next forwarding", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "GET /api/v1/auth/providers": () => json(200, { local: true, oidc: { enabled: true, displayName: "Keycloak" } }),
    });
    renderRoutes(routes, "/login?next=%2Fcompute");
    const ssoLink = await screen.findByRole("link", { name: "Sign in with Keycloak" });
    expect(ssoLink.getAttribute("href")).toBe("/api/v1/auth/oidc/login?next=%2Fcompute");
  });

  it("defaults SSO label and strips unsafe next targets", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "GET /api/v1/auth/providers": () => json(200, { local: true, oidc: { enabled: true, displayName: "" } }),
    });
    renderRoutes(routes, "/login?next=%2F%2Fevil.example");
    const ssoLink = await screen.findByRole("link", { name: "Sign in with SSO" });
    expect(ssoLink.getAttribute("href")).toBe("/api/v1/auth/oidc/login");
  });

  it("maps oidc_error safely via static messages without reflecting raw query text", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "GET /api/v1/auth/providers": () => json(200, { local: true, oidc: { enabled: true, displayName: "SSO" } }),
    });
    renderRoutes(routes, "/login?oidc_error=access_denied");
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toBe("Single sign-on was cancelled or denied.");

    cleanup();
    renderRoutes(routes, "/login?oidc_error=%3Cscript%3Ealert(1)%3C%2Fscript%3E");
    const fallbackAlert = await screen.findByRole("alert");
    expect(fallbackAlert.textContent).toBe("Single sign-on failed. Please try again.");
    expect(fallbackAlert.textContent).not.toContain("<script>");
  });

  it("keeps the credential form anchored before async OIDC resolution and wraps long provider labels", async () => {
    let resolveProviders: ((res: Response) => void) | undefined;
    stubApi({
      "GET /api/v1/auth/me": () => problem(401, "Unauthorized"),
      "GET /api/v1/auth/providers": () =>
        new Promise<Response>((resolve) => {
          resolveProviders = resolve;
        }),
    });

    renderRoutes(routes, "/login");

    const submitBtn = screen.getByRole("button", { name: "Sign in" });
    const form = submitBtn.closest("form")!;
    expect(screen.getByTestId("sso-placeholder")).toBeTruthy();
    expect(form.compareDocumentPosition(screen.getByTestId("sso-placeholder")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    const longName = "Enterprise-Identity-Provider-Northwind-Holdings-Production";
    resolveProviders!(json(200, { local: true, oidc: { enabled: true, displayName: longName } }));

    const ssoLink = await screen.findByRole("link", { name: `Sign in with ${longName}` });
    expect(screen.queryByTestId("sso-placeholder")).toBeNull();
    expect(form.compareDocumentPosition(ssoLink) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const labelSpan = ssoLink.querySelector("span")!;
    expect(labelSpan.className).toContain("min-w-0");
    expect(labelSpan.className).toContain("break-words");
  });
});
