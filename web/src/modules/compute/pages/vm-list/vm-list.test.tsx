import { act, cleanup, fireEvent, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { GlobalFilterBar, globalFilterStore } from "@/modules/global-filter";
import { json, problem, renderRoutes, stubApi as stubRoutes } from "@/shared/test/render";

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

const completeCapacity = () =>
  json(200, { vms: { total: 1, vcpus: 0, memoryMiB: 0, byStatus: [], byArch: [], incomplete: false } });

/** Stubs the API with a complete inventory summary unless a test overrides it. */
const stubApi = (routes: Parameters<typeof stubRoutes>[0]) =>
  stubRoutes({ "GET /api/v1/capacity": completeCapacity, ...routes });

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

  it("uses concise sync copy, matching column counts, last-row border exception, and high-contrast orphan badge", async () => {
    stubApi({
      "GET /api/v1/providers": () =>
        json(200, { items: [{ id: "pve-lab", name: "PVE Lab", type: "proxmox", siteId: "site-a", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": () => json(200, { items: [vm("100", { projectId: "payment", orphanedAt: "2026-10-03T00:00:00Z" })] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");

    expect(await screen.findByText("Status as of the last provider sync.")).toBeTruthy();
    const row = (await screen.findByText("vm-100")).closest("tr")!;
    const table = row.closest("table")!;
    expect(table.querySelectorAll("thead th")).toHaveLength(10);
    expect(row.querySelectorAll("td")).toHaveLength(10);
    expect(row.className).toContain("last:[&>td]:border-b-0");
    const orphanBadge = within(row).getByText("orphaned");
    expect(orphanBadge.className).toContain("text-amber-900");
    expect(orphanBadge.parentElement?.className).toContain("flex-wrap");
  });

  it("renders a semantic mobile list with expandable details at narrow viewports", async () => {
    vi.stubGlobal(
      "matchMedia",
      vi.fn().mockImplementation((query: string) => ({
        matches: query.includes("max-width: 767px"),
        media: query,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        addListener: vi.fn(),
        removeListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    );
    stubApi({
      "GET /api/v1/providers": () =>
        json(200, { items: [{ id: "pve-lab", name: "PVE Lab", type: "proxmox", siteId: "site-a", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": () => json(200, { items: [vm("100", { projectId: "payment" })] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");

    const list = await screen.findByRole("list", { name: "Virtual machines" });
    expect(screen.queryByRole("table")).toBeNull();
    const detailsBtn = within(list).getByRole("button", { name: "Show details for vm-100" });
    expect(detailsBtn.getAttribute("aria-expanded")).toBe("false");
    expect(detailsBtn.className).toContain("min-h-11");
    fireEvent.click(detailsBtn);
    expect(detailsBtn.getAttribute("aria-expanded")).toBe("true");
    const detailsPanel = document.getElementById(detailsBtn.getAttribute("aria-controls")!)!;
    expect(within(detailsPanel).getByText("PVE Lab")).toBeTruthy();
    expect(within(detailsPanel).getByText("Site A")).toBeTruthy();
    expect(within(detailsPanel).getByText("payment")).toBeTruthy();
  });

  it("searches across >50 VMs on the server, combines filters with status, and clears individual or all filters", async () => {
    const fiftyVms = Array.from({ length: 50 }, (_, idx) => vm(`vm-${String(idx + 1).padStart(2, "0")}`));
    const vm51 = vm("550e8400-e29b-41d4-a716-446655440051", {
      name: "edge-pay-51",
      status: "error",
      projectId: "payment",
      spec: { vcpus: 4, memoryMiB: 8192, ipAddresses: ["10.20.0.51", "192.168.20.51"] },
    });

    const calls = stubApi({
      "GET /api/v1/providers": () =>
        json(200, {
          items: [{ id: "pve-lab", name: "PVE Lab", type: "proxmox", siteId: "site-a", endpoints: [], regionName: "", fingerprint: "", createdAt: "", updatedAt: "" }],
        }),
      "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/projects": () => json(200, { items: [{ id: "payment", name: "Payment", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": (req) => {
        const sp = new URL(req.url).searchParams;
        const q = sp.get("q");
        if (q === "192.168.20.51" || q === "edge-pay-51") {
          return json(200, { items: [vm51] });
        }
        return json(200, { items: fiftyVms, nextCursor: "cursor-50" });
      },
    });

    const router = renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?status=error&siteId=site-a&projectId=payment");
    expect(await screen.findByText("vm-vm-01")).toBeTruthy();
    expect(screen.queryByText("edge-pay-51")).toBeNull();
    expect((screen.getByLabelText("Status") as HTMLSelectElement).value).toBe("error");
    expect(globalFilterStore.get()).toEqual({ siteId: "site-a", projectId: "payment" });

    // Submit immediately via Enter to find VM #51 by secondary IP (not on page 1).
    const searchInput = screen.getByLabelText("Search");
    fireEvent.change(searchInput, { target: { value: "  192.168.20.51  " } });
    fireEvent.submit(searchInput.closest("form")!);

    expect(await screen.findByText("edge-pay-51")).toBeTruthy();
    const vmReq = calls.filter((c) => new URL(c.url).pathname === "/api/v1/resources").at(-1)!;
    const qp = new URL(vmReq.url).searchParams;
    expect([qp.get("q"), qp.get("status"), qp.get("siteId"), qp.get("projectId")]).toEqual([
      "192.168.20.51",
      "error",
      "site-a",
      "payment",
    ]);

    // Back restores URL before search submission.
    await router.navigate(-1);
    await vi.waitFor(() => {
      expect((screen.getByLabelText("Search") as HTMLInputElement).value).toBe("");
      expect(screen.getByText("vm-vm-01")).toBeTruthy();
    });

    // Clear all clears URL, status, and global Site/Project filters.
    fireEvent.click(screen.getByRole("button", { name: "Clear all" }));
    await vi.waitFor(() => {
      expect(globalFilterStore.get()).toEqual({});
      expect(router.state.location.search).toBe("");
      expect((screen.getByLabelText("Status") as HTMLSelectElement).value).toBe("");
    });
  });

  it("ignores stale responses and aborts superseded requests during rapid search changes", async () => {
    const resolvers = new Map<string, (res: Response) => void>();
    const abortedQueries: string[] = [];

    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": (req) => {
        const q = new URL(req.url).searchParams.get("q") ?? "";
        req.signal.addEventListener("abort", () => abortedQueries.push(q));
        if (q === "") return json(200, { items: [vm("initial")] });
        return new Promise<Response>((resolve) => {
          resolvers.set(q, resolve);
        });
      },
    });

    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");
    expect(await screen.findByText("vm-initial")).toBeTruthy();

    const searchInput = screen.getByLabelText("Search");
    fireEvent.change(searchInput, { target: { value: "first" } });
    fireEvent.submit(searchInput.closest("form")!);
    await vi.waitFor(() => expect(resolvers.has("first")).toBe(true));

    fireEvent.change(searchInput, { target: { value: "second" } });
    fireEvent.submit(searchInput.closest("form")!);
    await vi.waitFor(() => expect(resolvers.has("second")).toBe(true));
    expect(abortedQueries).toContain("first");

    // Second response resolves first; late first response must never overwrite it.
    resolvers.get("second")!(json(200, { items: [vm("second-result")] }));
    expect(await screen.findByText("vm-second-result")).toBeTruthy();

    resolvers.get("first")!(json(200, { items: [vm("stale-first")] }));
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.getByText("vm-second-result")).toBeTruthy();
    expect(screen.queryByText("vm-stale-first")).toBeNull();
  });

  it("handles a zero-result search cleanly", async () => {
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=nonexistent-vm");
    expect(await screen.findByText("No virtual machines match the active filters.")).toBeTruthy();
  });

  it("shows partial and unknown inventory indicators, zero-result state, and distinct unknown status", async () => {
    let total = 1;
    let items: unknown[] = [vm("unk-1", { status: "unknown" })];
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items }),
      "GET /api/v1/capacity": () =>
        json(200, {
          vms: { total, vcpus: 0, memoryMiB: 0, byStatus: [], byArch: [], incomplete: true },
        }),
    });

    const router = renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");
    expect(await screen.findByText(/Partial inventory: a provider refused access/)).toBeTruthy();
    const row = (await screen.findByText("vm-unk-1")).closest("tr")!;
    const statusText = within(row).getByText("unknown", { selector: "span" });
    expect(statusText.querySelector("span")?.className).toContain("border-slate-500");

    // Zero matching results under partial inventory warns results may be incomplete (not plain "no matches").
    items = [];
    await router.navigate("/compute?q=missing");
    expect(await screen.findByText(/Matching virtual machines may exist outside the returned results/)).toBeTruthy();
    expect(screen.queryByText("No virtual machines match the active filters.")).toBeNull();
    expect(screen.getAllByText(/Partial inventory: a provider refused access/)).toHaveLength(1);

    // Fresh scope with total=0 and incomplete=true displays Inventory unknown (not plain "no matches").
    cleanup();
    total = 0;
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=missing");
    expect(await screen.findByText(/Inventory unknown: a provider refused access/)).toBeTruthy();
    expect(screen.queryByText("No virtual machines match the active filters.")).toBeNull();
  });

  it("distinguishes pending, denied, error, and overlong states without showing no-matches", async () => {
    // 403 denied
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => problem(403, "Forbidden", "not allowed"),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=secret");
    expect(await screen.findByText(/Access denied: you do not have permission/)).toBeTruthy();
    expect(screen.queryByText(/No virtual machines/)).toBeNull();

    // 500 error
    cleanup();
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => problem(500, "Internal Server Error"),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=boom");
    expect(await screen.findByText("Could not load virtual machines.")).toBeTruthy();
    expect(screen.queryByText(/No virtual machines/)).toBeNull();

    // Capacity denied prevents claiming plain "no matches"
    cleanup();
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
      "GET /api/v1/capacity": () => problem(403, "Forbidden"),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=missing");
    expect(await screen.findByText(/access to the capacity summary was denied/)).toBeTruthy();
    expect(screen.queryByText("No virtual machines match the active filters.")).toBeNull();
  });

  it("keeps Site/Project when the Compute link is followed from Compute, while Back still clears them", async () => {
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    const router = renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute");
    await screen.findByLabelText("Search");
    await router.navigate("/compute?siteId=site-a&projectId=payment");
    await vi.waitFor(() => expect(globalFilterStore.get()).toEqual({ siteId: "site-a", projectId: "payment" }));

    // Within act, so that the page has rendered its own URL update before Back is pressed.
    await act(() => router.navigate("/compute"));
    await vi.waitFor(() => expect(router.state.location.search).toBe("?siteId=site-a&projectId=payment"));
    expect(globalFilterStore.get()).toEqual({ siteId: "site-a", projectId: "payment" });

    await router.navigate(-2);
    await vi.waitFor(() => expect(globalFilterStore.get()).toEqual({}));
    expect(router.state.location.search).toBe("");
  });

  it("waits for the capacity summary before claiming no matches", async () => {
    let releaseCapacity: ((res: Response) => void) | undefined;
    const calls = stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
      "GET /api/v1/capacity": () => new Promise<Response>((resolve) => (releaseCapacity = resolve)),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=missing");
    await vi.waitFor(() => {
      expect(calls.some((c) => new URL(c.url).pathname === "/api/v1/resources")).toBe(true);
      expect(releaseCapacity).toBeDefined();
    });
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.getByRole("status", { name: "Loading virtual machines" })).toBeTruthy();
    expect(screen.queryByText(/No virtual machines/)).toBeNull();

    releaseCapacity!(completeCapacity());
    expect(await screen.findByText("No virtual machines match the active filters.")).toBeTruthy();
  });

  it.each([404, 500])("does not claim no matches when the capacity summary fails with %i", async (status) => {
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
      "GET /api/v1/capacity": () => problem(status, "Failed"),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=missing");
    expect(await screen.findByText(/could not load the capacity summary/)).toBeTruthy();
    expect(screen.queryByText("No virtual machines match the active filters.")).toBeNull();
  });

  it("preserves concurrent filter changes during search debounce and cancels debounce on Back", async () => {
    const calls = stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/projects": () => json(200, { items: [{ id: "payment", name: "Payment", createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    const router = renderRoutes(
      [{ path: "/compute", element: <><GlobalFilterBar /><VmListPage /></> }],
      "/compute",
    );
    await screen.findByLabelText("Search");
    await screen.findByRole("option", { name: "Site A" });
    await screen.findByRole("option", { name: "Payment" });

    // Type search query, then change Status, Site, and Project before the 250ms debounce fires.
    fireEvent.change(screen.getByLabelText("Search"), { target: { value: "web" } });
    fireEvent.change(screen.getByLabelText("Status"), { target: { value: "error" } });
    fireEvent.change(screen.getByLabelText("Site"), { target: { value: "site-a" } });
    fireEvent.change(screen.getByLabelText("Project"), { target: { value: "payment" } });
    await vi.waitFor(() => {
      const sp = new URLSearchParams(router.state.location.search);
      expect([sp.get("status"), sp.get("siteId"), sp.get("projectId")]).toEqual(["error", "site-a", "payment"]);
    });

    // Wait for debounce to commit q only onto the latest URL.
    await vi.waitFor(
      () => {
        const sp = new URLSearchParams(router.state.location.search);
        expect([sp.get("status"), sp.get("siteId"), sp.get("projectId"), sp.get("q")]).toEqual([
          "error",
          "site-a",
          "payment",
          "web",
        ]);
      },
      { timeout: 1000 },
    );
    await vi.waitFor(() => {
      const sp = new URL(calls.filter((c) => new URL(c.url).pathname === "/api/v1/resources").at(-1)!.url).searchParams;
      expect([sp.get("status"), sp.get("siteId"), sp.get("projectId"), sp.get("q")]).toEqual([
        "error",
        "site-a",
        "payment",
        "web",
      ]);
    });

    // Navigate Back while a new debounce timer is pending; pending timer must be cancelled.
    fireEvent.change(screen.getByLabelText("Search"), { target: { value: "stale-after-back" } });
    await router.navigate(-1);
    await new Promise((r) => setTimeout(r, 320));
    const backSp = new URLSearchParams(router.state.location.search);
    expect(backSp.get("q")).toBeNull();
  });

  it("validates search query length by Unicode code points (128, 129, 255 vs 256 supplementary chars)", async () => {
    const astral = String.fromCodePoint(0x1f680);
    const astral128 = astral.repeat(128); // 256 UTF-16 code units, 128 code points
    const astral129 = astral.repeat(129); // 258 UTF-16 code units, 129 code points
    const astral255 = astral.repeat(255); // 510 UTF-16 code units, 255 code points
    const astral256 = astral.repeat(256); // 512 UTF-16 code units, 256 code points

    for (const q of [astral128, astral129, astral255]) {
      cleanup();
      const calls = stubApi({
        "GET /api/v1/providers": () => json(200, { items: [] }),
        "GET /api/v1/resources": () => json(200, { items: [] }),
      });
      renderRoutes([{ path: "/compute", element: <VmListPage /> }], `/compute?q=${encodeURIComponent(q)}`);
      expect(await screen.findByText("No virtual machines match the active filters.")).toBeTruthy();
      expect(screen.queryByText(/at most 255 characters/)).toBeNull();
      const vmCalls = calls.filter((c) => new URL(c.url).pathname === "/api/v1/resources");
      expect(vmCalls).toHaveLength(1);
      expect(new URL(vmCalls[0]!.url).searchParams.get("q")).toBe(q);
    }

    cleanup();
    const blockedCalls = stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], `/compute?q=${encodeURIComponent(astral256)}`);
    expect(await screen.findByText(/at most 255 characters/)).toBeTruthy();
    expect(screen.queryByText(/No virtual machines/)).toBeNull();
    expect(blockedCalls.filter((c) => new URL(c.url).pathname === "/api/v1/resources")).toHaveLength(0);
  });

  it("ignores invalid status/arch URL values and blocks overlong search queries", async () => {
    const calls = stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });

    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?status=bogus&arch=sparc");
    expect(await screen.findByText(/No virtual machines yet/)).toBeTruthy();
    const reqUrl = new URL(calls.filter((c) => new URL(c.url).pathname === "/api/v1/resources")[0]!.url);
    expect(reqUrl.searchParams.get("status")).toBeNull();
    expect(reqUrl.searchParams.get("arch")).toBeNull();

    cleanup();
    const overlongCalls = stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], `/compute?q=${"a".repeat(256)}`);
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(screen.getByText(/at most 255 characters/)).toBeTruthy();
    expect(screen.queryByText(/No virtual machines/)).toBeNull();
    expect(overlongCalls.filter((c) => new URL(c.url).pathname === "/api/v1/resources")).toHaveLength(0);
  });

  it("exposes accessible labels, clear-search control, and 44px tap targets on search/status controls", async () => {
    stubApi({
      "GET /api/v1/providers": () => json(200, { items: [] }),
      "GET /api/v1/resources": () => json(200, { items: [] }),
    });
    renderRoutes([{ path: "/compute", element: <VmListPage /> }], "/compute?q=alpha");
    const search = await screen.findByLabelText("Search");
    expect(search.className).toContain("min-h-11");
    expect(screen.getByLabelText("Status").className).toContain("min-h-11");
    const clearBtn = screen.getByRole("button", { name: "Clear search" });
    expect(clearBtn.className).toContain("size-11");
    fireEvent.click(clearBtn);
    expect((screen.getByLabelText("Search") as HTMLInputElement).value).toBe("");
    expect(await screen.findByText(/No virtual machines yet/)).toBeTruthy();
  });
});
