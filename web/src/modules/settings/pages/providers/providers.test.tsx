import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, renderRoutes, stubApi } from "@/shared/test/render";

import { ProvidersPage } from "./providers";

const admin = { username: "admin", roles: [{ role: "admin" }] };
const viewer = { username: "v", roles: [{ role: "viewer", projectId: "payment" }] };
const provider = {
  id: "pve-lab",
  type: "proxmox",
  name: "PVE Lab",
  siteId: "site-a",
  endpoints: ["https://pve1.example.com:8006"],
  regionName: "",
  fingerprint: "fp",
  tlsFingerprint: "",
  createdAt: "",
  updatedAt: "",
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function stub(me: unknown, onCreate?: (body: unknown) => void) {
  return stubApi({
    "GET /api/v1/auth/me": () => json(200, me),
    "GET /api/v1/providers": () => json(200, { items: [provider] }),
    "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
    "POST /api/v1/providers": async (req) => {
      const body = await req.json();
      onCreate?.(body);
      return json(201, { ...provider, ...body });
    },
  });
}

describe("ProvidersPage", () => {
  it("lists providers with their site and links to the detail page", async () => {
    stub(viewer);
    renderRoutes([{ path: "/settings/providers", element: <ProvidersPage /> }], "/settings/providers");

    const link = await screen.findByRole("link", { name: "PVE Lab" });
    expect(link.getAttribute("href")).toBe("/settings/providers/pve-lab");
    expect(await screen.findByText("Site A")).toBeTruthy();
    expect(screen.queryByText("Register a provider")).toBeNull();
  });

  it("registers an OpenStack provider as admin", async () => {
    let sent: Record<string, unknown> | undefined;
    stub(admin, (b) => (sent = b as Record<string, unknown>));
    renderRoutes([{ path: "/settings/providers", element: <ProvidersPage /> }], "/settings/providers");

    await screen.findByText("Register a provider");
    fireEvent.change(screen.getByLabelText(/^ID/), { target: { value: "os-a" } });
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "OpenStack A" } });
    fireEvent.change(screen.getByLabelText(/^Endpoints/), { target: { value: " https://keystone.example.com:5000/v3 \n\n" } });
    fireEvent.change(screen.getByLabelText(/^Region/), { target: { value: "RegionOne" } });
    fireEvent.click(screen.getByRole("button", { name: "Register provider" }));

    expect(await screen.findByRole("status")).toBeTruthy();
    expect(sent).toEqual({
      id: "os-a",
      name: "OpenStack A",
      type: "openstack",
      endpoints: ["https://keystone.example.com:5000/v3"],
      regionName: "RegionOne",
    });
  });

  it("sends a pinned TLS fingerprint for a self-signed Proxmox cluster", async () => {
    let sent: Record<string, unknown> | undefined;
    stub(admin, (b) => (sent = b as Record<string, unknown>));
    renderRoutes([{ path: "/settings/providers", element: <ProvidersPage /> }], "/settings/providers");

    await screen.findByText("Register a provider");
    fireEvent.change(screen.getByLabelText(/^ID/), { target: { value: "pve-a" } });
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "PVE A" } });
    fireEvent.change(screen.getByLabelText(/^Type/), { target: { value: "proxmox" } });
    fireEvent.change(screen.getByLabelText(/^Endpoints/), { target: { value: "https://pve1.example.com:8006" } });
    fireEvent.change(screen.getByLabelText(/^TLS fingerprint/), { target: { value: " AB:CD " } });
    expect(screen.queryByLabelText(/^Region/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Register provider" }));

    await vi.waitFor(() =>
      expect(sent).toEqual({
        id: "pve-a",
        name: "PVE A",
        type: "proxmox",
        endpoints: ["https://pve1.example.com:8006"],
        tlsFingerprint: "AB:CD",
      }),
    );
  });

  it("displays legacy line breaks and literal backslash sequences distinctly", async () => {
    stubApi({
      "GET /api/v1/auth/me": () => json(200, viewer),
      "GET /api/v1/providers": () =>
        json(200, {
          items: [
            { ...provider, id: "p-lf", name: "A\nB" },
            { ...provider, id: "p-lit", name: "A\\nB" },
            { ...provider, id: "p-crlf", name: "PVE\r\nLab" },
          ],
        }),
      "GET /api/v1/sites": () => json(200, { items: [] }),
    });
    renderRoutes([{ path: "/settings/providers", element: <ProvidersPage /> }], "/settings/providers");

    expect((await screen.findByRole("link", { name: "A\\nB" })).getAttribute("href")).toBe("/settings/providers/p-lf");
    expect(screen.getByRole("link", { name: "A\\\\nB" }).getAttribute("href")).toBe("/settings/providers/p-lit");
    expect(screen.getByRole("link", { name: "PVE\\r\\nLab" }).getAttribute("href")).toBe("/settings/providers/p-crlf");
  });

  it("rejects whitespace-only provider names before calling the API", async () => {
    const createSpy = vi.fn();
    stub(admin, createSpy);
    renderRoutes([{ path: "/settings/providers", element: <ProvidersPage /> }], "/settings/providers");

    await screen.findByText("Register a provider");
    fireEvent.change(screen.getByLabelText(/^ID/), { target: { value: "pve-ws" } });
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "   " } });
    fireEvent.change(screen.getByLabelText(/^Type/), { target: { value: "proxmox" } });
    fireEvent.change(screen.getByLabelText(/^Endpoints/), { target: { value: "https://pve1.example.com:8006" } });
    fireEvent.click(screen.getByRole("button", { name: "Register provider" }));

    expect((await screen.findByRole("alert")).textContent).toMatch(/required/);
    expect(createSpy).not.toHaveBeenCalled();
  });
});
