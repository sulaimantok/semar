import { cleanup, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { globalFilterStore } from "@/modules/global-filter";
import { json, renderRoutes, stubApi } from "@/shared/test/render";

import { CapacityOverview } from "./capacity-overview";

const vms = {
  total: 3,
  vcpus: 12,
  memoryMiB: 24576,
  byStatus: [
    { key: "running", count: 2 },
    { key: "stopped", count: 1 },
  ],
  byArch: [{ key: "arm64", count: 3 }],
  incomplete: false,
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  localStorage.clear();
  globalFilterStore.reload();
});

describe("CapacityOverview", () => {
  it("shows VM totals and physical capacity for global roles", async () => {
    stubApi({
      "GET /api/v1/capacity": () =>
        json(200, {
          vms,
          hypervisors: { total: 2, vcpus: 64, vcpusUsed: 16, memoryMiB: 262144, memoryMiBUsed: 65536, byArch: [{ key: "arm64", count: 2 }], incomplete: false },
        }),
    });
    renderRoutes([{ path: "/", element: <CapacityOverview /> }], "/");

    expect(await screen.findByText("running · 2")).toBeTruthy();
    expect(screen.getByText("24 GiB memory")).toBeTruthy();
    expect(screen.getByText("16 / 64 (25%)")).toBeTruthy();
    expect(screen.getByLabelText("Memory used").getAttribute("value")).toBe("25");
  });

  it("omits physical capacity for scoped roles", async () => {
    stubApi({ "GET /api/v1/capacity": () => json(200, { vms }) });
    renderRoutes([{ path: "/", element: <CapacityOverview /> }], "/");

    expect(await screen.findByText("arm64 · 3")).toBeTruthy();
    expect(screen.queryByText("Hypervisors")).toBeNull();
  });

  it("shows refused data as unknown, not as zero", async () => {
    stubApi({
      "GET /api/v1/capacity": () =>
        json(200, {
          vms: { total: 0, vcpus: 0, memoryMiB: 0, byStatus: [], byArch: [], incomplete: true },
          hypervisors: { total: 2, byArch: [{ key: "arm64", count: 2 }], incomplete: true },
        }),
    });
    renderRoutes([{ path: "/", element: <CapacityOverview /> }], "/");

    expect(await screen.findByText(/refused access to its VM list/)).toBeTruthy();
    expect(screen.getByText(/refused access to its hypervisors or their capacity/)).toBeTruthy();
    // VMs, allocated, and the two meters.
    expect(screen.getAllByText("Unknown")).toHaveLength(4);
    expect(screen.queryByText("0")).toBeNull();
    expect(screen.queryByRole("progressbar")).toBeNull();
  });

  it("explains an empty inventory", async () => {
    stubApi({
      "GET /api/v1/capacity": () => json(200, { vms: { total: 0, vcpus: 0, memoryMiB: 0, byStatus: [], byArch: [], incomplete: false } }),
    });
    renderRoutes([{ path: "/", element: <CapacityOverview /> }], "/");

    expect(await screen.findByText(/No inventory yet/)).toBeTruthy();
  });

  it("links error counts to Compute with status=error and preserves Site/Project scope", async () => {
    globalFilterStore.set({ siteId: "site-a", projectId: "payment" });
    stubApi({
      "GET /api/v1/capacity": () =>
        json(200, {
          vms: {
            total: 7,
            vcpus: 14,
            memoryMiB: 16384,
            byStatus: [
              { key: "running", count: 2 },
              { key: "error", count: 5 },
            ],
            byArch: [{ key: "amd64", count: 7 }],
            incomplete: false,
          },
        }),
    });
    renderRoutes([{ path: "/", element: <CapacityOverview /> }], "/");

    expect(await screen.findByText("5 virtual machines are in error state.")).toBeTruthy();
    const errorChip = screen.getByRole("link", { name: "error · 5" });
    const bannerLink = screen.getByRole("link", { name: "View error VMs" });
    expect(errorChip.className).toContain("text-red-900");
    expect(errorChip.getAttribute("href")).toBe("/compute?status=error&siteId=site-a&projectId=payment");
    expect(bannerLink.getAttribute("href")).toBe("/compute?status=error&siteId=site-a&projectId=payment");
  });

  it("links error counts to /compute?status=error when no global scope is set", async () => {
    stubApi({
      "GET /api/v1/capacity": () =>
        json(200, {
          vms: {
            total: 2,
            vcpus: 4,
            memoryMiB: 4096,
            byStatus: [{ key: "error", count: 1 }],
            byArch: [{ key: "amd64", count: 2 }],
            incomplete: false,
          },
        }),
    });
    renderRoutes([{ path: "/", element: <CapacityOverview /> }], "/");

    expect(await screen.findByText("1 virtual machine is in error state.")).toBeTruthy();
    expect(screen.getByRole("link", { name: "error · 1" }).getAttribute("href")).toBe("/compute?status=error");
  });
});
