import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { globalFilterStore } from "@/modules/global-filter";
import { json, renderRoutes, stubApi } from "@/shared/test/render";

import { VmListPage } from "./vm-list";

const vm = (id: string, extra: Record<string, unknown> = {}) => ({
  providerId: "pve-lab",
  kind: "vm",
  externalId: id,
  name: `vm-${id}`,
  externalScope: "",
  arch: "arm64",
  status: "running",
  spec: { vcpus: 4, memoryMiB: 8192, ipAddresses: ["10.0.0.5"] },
  observedAt: new Date(Date.now() - 30_000).toISOString(),
  firstSeenAt: new Date().toISOString(),
  ...extra,
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  globalFilterStore.reload();
});

describe("VmListPage", () => {
  it("renders VMs with provider names, data age and unassigned badge", async () => {
    stubApi({
      "GET /api/v1/providers": () =>
        json(200, { items: [{ id: "pve-lab", name: "PVE Lab", type: "proxmox", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": () => json(200, { items: [vm("100", { projectId: "payment" }), vm("101")] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");

    const row = (await screen.findByText("vm-100")).closest("tr")!;
    const cells = within(row);
    expect(await cells.findByText("PVE Lab")).toBeTruthy();
    expect(cells.getByText("payment")).toBeTruthy();
    expect(cells.getByText("8 GiB")).toBeTruthy();
    expect(cells.getByText("10.0.0.5")).toBeTruthy();
    expect(cells.getByText(/s ago$/)).toBeTruthy();
    expect(within(screen.getByText("vm-101").closest("tr")!).getByText("unassigned")).toBeTruthy();
  });

  it("loads further pages with the cursor", async () => {
    const calls = stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": (req) =>
        new URL(req.url).searchParams.get("cursor") === "c1"
          ? json(200, { items: [vm("2")] })
          : json(200, { items: [vm("1")], nextCursor: "c1" }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");
    fireEvent.click(await screen.findByRole("button", { name: "Load more" }));
    expect(await screen.findByText("vm-2")).toBeTruthy();
    expect(screen.getByText("2 shown")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
    const vmCalls = calls.filter((c) => new URL(c.url).pathname === "/api/v1/resources");
    expect(new URL(vmCalls[0]!.url).searchParams.get("kind")).toBe("vm");
  });

  it("shows an empty state", async () => {
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");
    expect(await screen.findByText(/No virtual machines yet/)).toBeTruthy();
  });

  it("applies global and page filters, shows them as chips and links to the detail page", async () => {
    globalFilterStore.set({ siteId: "site-a", projectId: "payment" });
    const calls = stubApi({
      "GET /api/v1/providers": () =>
        json(200, {
          items: [{ id: "pve-lab", name: "PVE Lab", type: "proxmox", siteId: "site-a", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }],
        }),
      "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/projects": () => json(200, { items: [{ id: "payment", name: "Payment", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": () => json(200, { items: [vm("100", { projectId: "payment" })] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");

    const row = (await screen.findByText("vm-100")).closest("tr")!;
    expect(await within(row).findByText("Site A")).toBeTruthy();
    expect(screen.getByRole("link", { name: "vm-100" }).getAttribute("href")).toBe("/compute/vms/pve-lab/100");

    fireEvent.change(screen.getByLabelText("Arch"), { target: { value: "arm64" } });
    const chips = screen.getByRole("list", { name: "Active filters" });
    expect(await within(chips).findByText("Site: Site A")).toBeTruthy();
    expect(within(chips).getByText("Project: Payment")).toBeTruthy();
    expect(within(chips).getByText("Arch: arm64")).toBeTruthy();

    await vi.waitFor(() => {
      const last = calls.filter((c) => new URL(c.url).pathname === "/api/v1/resources").at(-1)!;
      const q = new URL(last.url).searchParams;
      expect([q.get("siteId"), q.get("projectId"), q.get("arch")]).toEqual(["site-a", "payment", "arm64"]);
    });

    fireEvent.click(within(chips).getByRole("button", { name: "Remove filter Project: Payment" }));
    expect(globalFilterStore.get()).toEqual({ siteId: "site-a" });
  });

  it("handles worst-case VM strings with wrapping, title fallbacks, non-wrapping badges, and tabular numerals", async () => {
    const longVmName = "prod-kubernetes-worker-node-eu-west-1a-compute-cluster-01.northwind-industries-holdings.example.com";
    const longProvider = "ProxmoxClusterEuropeWestPrimaryInfrastructureProvider01";
    const longIps = "2001:0db8:85a3:0000:0000:8a2e:0370:7334, 192.168.100.254";

    stubApi({
      "GET /api/v1/providers": () =>
        json(200, { items: [{ id: "pve-long", name: longProvider, type: "proxmox", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": () =>
        json(200, {
          items: [
            vm("100", {
              providerId: "pve-long",
              name: longVmName,
              orphanedAt: "2026-10-03T00:00:00Z",
              spec: { vcpus: 16, memoryMiB: 32768, ipAddresses: longIps.split(", ") },
            }),
          ],
        }),
    });

    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");

    const nameLink = await screen.findByRole("link", { name: longVmName });
    expect(nameLink.getAttribute("title")).toBe(longVmName);
    expect(nameLink.className).toContain("min-w-0");
    expect(nameLink.className).toContain("[overflow-wrap:anywhere]");

    const row = nameLink.closest("tr")!;
    const orphanBadge = within(row).getByText("orphaned");
    expect(orphanBadge.className).toContain("whitespace-nowrap");
    expect(orphanBadge.className).toContain("shrink-0");

    const unassignedBadge = within(row).getByText("unassigned");
    expect(unassignedBadge.className).toContain("whitespace-nowrap");
    expect(unassignedBadge.className).toContain("shrink-0");

    expect(within(row).getByText(longProvider).getAttribute("title")).toBe(longProvider);
    expect(within(row).getByText(longIps).getAttribute("title")).toBe(longIps);
    expect(within(row).getByText("16").className).toContain("tabular-nums");
    expect(within(row).getByText("32 GiB").className).toContain("tabular-nums");
    expect(within(row).getByText(/s ago$/).className).toContain("tabular-nums");
  });
});
