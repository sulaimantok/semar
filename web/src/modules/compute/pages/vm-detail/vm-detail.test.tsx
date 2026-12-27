import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, problem, renderRoutes, stubApi } from "@/shared/test/render";

import { VmDetailPage } from "./vm-detail";

const resource = {
  providerId: "pve-lab",
  kind: "vm",
  externalId: "100",
  name: "web-1",
  externalScope: "pool:payment",
  projectId: "payment",
  arch: "arm64",
  status: "running",
  spec: { vcpus: 4, memoryMiB: 8192, ipAddresses: ["192.0.2.10"], hypervisorId: "pve1", tags: ["prod"] },
  observedAt: new Date(Date.now() - 30_000).toISOString(),
  firstSeenAt: "2026-10-01T00:00:00Z",
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function render(
  detail: () => Response,
  me: unknown = { username: "v", roles: [{ role: "viewer" }] },
  extraRoutes: Record<string, (req: Request) => Response | Promise<Response>> = {},
) {
  const calls = stubApi({
    "GET /api/v1/auth/me": () => json(200, me),
    "GET /api/v1/resources/pve-lab/vm/100": detail,
    "GET /api/v1/providers": () =>
      json(200, {
        items: [{ id: "pve-lab", type: "proxmox", name: "PVE Lab", siteId: "site-a", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }],
      }),
    "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
    "GET /api/v1/projects": () => json(200, { items: [{ id: "payment", name: "Payment", createdAt: "", updatedAt: "" }] }),
    ...extraRoutes,
  });
  renderRoutes([{ path: "/compute/vms/:providerId/:externalId", element: <VmDetailPage /> }], "/compute/vms/pve-lab/100");
  return calls;
}

describe("VmDetailPage", () => {
  it("shows location, spec and history", async () => {
    render(() =>
      json(200, {
        resource,
        changes: [
          { id: 2, change: "updated", observedAt: "2026-10-02T00:00:00Z", projectId: "payment" },
          { id: 1, change: "created", observedAt: "2026-10-01T00:00:00Z" },
        ],
      }),
    );
    expect(await screen.findByRole("heading", { name: "web-1" })).toBeTruthy();
    const context = screen.getByLabelText("VM target and freshness");
    expect(await within(context).findByText("PVE Lab")).toBeTruthy();
    expect(await within(context).findByText("Payment")).toBeTruthy();
    expect(within(context).getByText(/s ago$/)).toBeTruthy();
    expect(await screen.findByText("Site A")).toBeTruthy();
    expect(screen.getAllByText("Payment").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText("8 GiB")).toBeTruthy();
    expect(screen.getByText("192.0.2.10")).toBeTruthy();
    expect(screen.getByText("updated")).toBeTruthy();
    expect(screen.getByText("created")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("flags an orphaned VM", async () => {
    render(() => json(200, { resource: { ...resource, orphanedAt: "2026-10-03T00:00:00Z" }, changes: [] }));
    expect((await screen.findByRole("alert")).textContent).toMatch(/Not reported by the provider/);
  });

  it("treats a hidden VM like a missing one", async () => {
    render(() => problem(404, "Not Found", "not found"));
    expect(await screen.findByText(/does not exist or is outside the projects you can see/)).toBeTruthy();
  });

  it("offers consoles to operators of the VM only", async () => {
    render(() => json(200, { resource, changes: [] }), { username: "op", roles: [{ role: "operator", projectId: "payment" }] });
    const link = await screen.findByRole("link", { name: "VNC console" });
    expect(link.getAttribute("href")).toBe("/compute/vms/pve-lab/100/console/vnc");
    expect(screen.getByRole("link", { name: "Serial console" })).toBeTruthy();
  });

  it("hides consoles and power controls from viewers", async () => {
    render(() => json(200, { resource, changes: [] }));
    expect(await screen.findByRole("heading", { name: "web-1" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "VNC console" })).toBeNull();
    expect(screen.queryByRole("heading", { name: "Power controls" })).toBeNull();
  });

  it("hides power controls on orphaned VMs even for admins", async () => {
    render(
      () => json(200, { resource: { ...resource, orphanedAt: "2026-10-03T00:00:00Z" }, changes: [] }),
      { username: "admin", roles: [{ role: "admin" }] },
    );
    expect((await screen.findByRole("alert")).textContent).toMatch(/Not reported by the provider/);
    expect(screen.queryByRole("heading", { name: "Power controls" })).toBeNull();
  });

  it("updates VM status badge and button enablement immediately after Start", async () => {
    const calls = render(
      () => json(200, { resource: { ...resource, status: "stopped" }, changes: [] }),
      { username: "op", roles: [{ role: "operator", projectId: "payment" }] },
      {
        "POST /api/v1/vms/pve-lab%3A100/power": () =>
          json(200, {
            providerId: "pve-lab",
            externalId: "100",
            action: "start",
            status: "running",
            changed: true,
            updatedAt: "2026-10-04T00:00:00Z",
          }),
      },
    );

    const startBtn = (await screen.findByRole("button", { name: "Start" })) as HTMLButtonElement;
    expect(startBtn.disabled).toBe(false);
    expect((screen.getByRole("button", { name: "Stop" }) as HTMLButtonElement).disabled).toBe(true);

    const detailGetsBefore = calls.filter((c) => c.method === "GET" && new URL(c.url).pathname === "/api/v1/resources/pve-lab/vm/100").length;
    fireEvent.click(startBtn);

    await waitFor(() => {
      const statuses = screen.getAllByRole("status");
      expect(statuses.some((s) => s.textContent?.trim() === "running")).toBe(true);
    });
    expect(startBtn.disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Stop" }) as HTMLButtonElement).disabled).toBe(false);
    expect((screen.getByRole("button", { name: "Reboot" }) as HTMLButtonElement).disabled).toBe(false);

    const detailGetsAfter = calls.filter((c) => c.method === "GET" && new URL(c.url).pathname === "/api/v1/resources/pve-lab/vm/100").length;
    expect(detailGetsAfter).toBe(detailGetsBefore);
  });

  it("refetches VM detail on 409 Conflict from power mutation", async () => {
    let currentStatus = "running";
    const calls = render(
      () => json(200, { resource: { ...resource, status: currentStatus }, changes: [] }),
      { username: "op", roles: [{ role: "operator", projectId: "payment" }] },
      {
        "POST /api/v1/vms/pve-lab%3A100/power": () => {
          currentStatus = "stopped";
          return json(
            409,
            {
              type: "about:blank",
              title: "Conflict",
              status: 409,
              detail: "VM is already stopped",
              requestId: "req-409-detail",
            },
            "application/problem+json",
          );
        },
      },
    );

    expect(await screen.findByRole("link", { name: "VNC console" })).toBeTruthy();
    const context = screen.getByLabelText("VM target and freshness");
    const powerHeading = screen.getByRole("heading", { name: "Power controls" });
    expect(context.compareDocumentPosition(powerHeading) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("PVE Lab")).toBeTruthy();
    expect(within(dialog).getByText("pve-lab")).toBeTruthy();
    expect(within(dialog).getByText("Payment")).toBeTruthy();
    expect(within(dialog).getByText("payment")).toBeTruthy();
    expect(within(dialog).getByText("pool:payment")).toBeTruthy();
    fireEvent.click(within(dialog).getByRole("button", { name: "Confirm Stop" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("Request ID: req-409-detail");

    await waitFor(() => {
      const statuses = screen.getAllByRole("status");
      expect(statuses.some((s) => s.textContent?.trim() === "stopped")).toBe(true);
    });
    expect(calls.filter((c) => c.method === "GET" && new URL(c.url).pathname === "/api/v1/resources/pve-lab/vm/100").length).toBeGreaterThanOrEqual(2);
  });
});
