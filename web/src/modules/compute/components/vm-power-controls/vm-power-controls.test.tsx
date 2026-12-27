import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, stubApi } from "@/shared/test/render";

import { computeKeys } from "../../hooks/compute-keys";
import type { IResource, IResourceDetail } from "../../services/compute-service";

import { VmPowerControls } from "./vm-power-controls";

const baseVm: IResource = {
  providerId: "pve-lab",
  kind: "vm",
  externalId: "100",
  name: "web-1",
  externalScope: "pool:payment",
  projectId: "payment",
  arch: "arm64",
  status: "running",
  spec: {},
  observedAt: "2026-10-02T00:00:00Z",
  firstSeenAt: "2026-10-01T00:00:00Z",
};

const operatorMe = { username: "op", roles: [{ role: "operator", projectId: "payment" }] };
const adminMe = { username: "admin", roles: [{ role: "admin" }] };

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function renderControls(
  vm: IResource = baseVm,
  me: unknown = operatorMe,
  extraRoutes: Record<string, (req: Request) => Response | Promise<Response>> = {},
) {
  const calls = stubApi({
    "GET /api/v1/auth/me": () => json(200, me),
    ...extraRoutes,
  });
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <VmPowerControls resource={vm} />
    </QueryClientProvider>,
  );
  return { calls, client, ...view };
}

describe("VmPowerControls", () => {
  it("hides controls for viewers and out-of-scope operators", async () => {
    const { calls } = renderControls(baseVm, { username: "v", roles: [{ role: "viewer" }] });
    await waitFor(() => expect(calls.length).toBeGreaterThan(0));
    expect(screen.queryByRole("heading", { name: "Power controls" })).toBeNull();

    cleanup();
    const outOfScope = renderControls(baseVm, { username: "op2", roles: [{ role: "operator", projectId: "billing" }] });
    await waitFor(() => expect(outOfScope.calls.length).toBeGreaterThan(0));
    expect(screen.queryByRole("heading", { name: "Power controls" })).toBeNull();
  });

  it("hides controls for orphaned VMs even for global admins", async () => {
    const { calls } = renderControls({ ...baseVm, orphanedAt: "2026-10-03T00:00:00Z" }, adminMe);
    await waitFor(() => expect(calls.length).toBeGreaterThan(0));
    expect(screen.queryByRole("heading", { name: "Power controls" })).toBeNull();
  });

  it("enforces the status transition matrix for Start, Stop, and Reboot", async () => {
    const cases: Array<{
      status: string;
      startDisabled: boolean;
      stopDisabled: boolean;
      rebootDisabled: boolean;
      unavailable: boolean;
    }> = [
      { status: "running", startDisabled: true, stopDisabled: false, rebootDisabled: false, unavailable: false },
      { status: "stopped", startDisabled: false, stopDisabled: true, rebootDisabled: true, unavailable: false },
      { status: "paused", startDisabled: false, stopDisabled: false, rebootDisabled: true, unavailable: false },
      { status: "building", startDisabled: true, stopDisabled: true, rebootDisabled: true, unavailable: true },
      { status: "error", startDisabled: true, stopDisabled: true, rebootDisabled: true, unavailable: true },
      { status: "unknown", startDisabled: true, stopDisabled: true, rebootDisabled: true, unavailable: true },
    ];

    for (const c of cases) {
      renderControls({ ...baseVm, status: c.status }, adminMe);
      const startBtn = (await screen.findByRole("button", { name: "Start" })) as HTMLButtonElement;
      const stopBtn = screen.getByRole("button", { name: "Stop" }) as HTMLButtonElement;
      const rebootBtn = screen.getByRole("button", { name: "Reboot" }) as HTMLButtonElement;
      expect(startBtn.disabled).toBe(c.startDisabled);
      expect(stopBtn.disabled).toBe(c.stopDisabled);
      expect(rebootBtn.disabled).toBe(c.rebootDisabled);
      if (c.unavailable) {
        expect(screen.getByText(/Power controls are unavailable/)).toBeTruthy();
      } else {
        expect(screen.queryByText(/Power controls are unavailable/)).toBeNull();
      }
      cleanup();
    }
  });

  it("executes Start directly with CSRF header and handles changed=true and changed=false", async () => {
    let changed = true;
    const { calls } = renderControls({ ...baseVm, status: "stopped" }, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        json(200, {
          providerId: "pve-lab",
          externalId: "100",
          action: "start",
          status: "running",
          changed,
          updatedAt: "2026-10-04T00:00:00Z",
        }),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    expect(screen.queryByRole("dialog")).toBeNull();

    const status = await screen.findByRole("status");
    expect(status.textContent).toContain("VM started (status: running)");

    const postCall = calls.find((req) => req.method === "POST");
    expect(postCall).toBeTruthy();
    expect(new URL(postCall!.url).pathname).toBe("/api/v1/vms/pve-lab%3A100/power");
    expect(postCall!.headers.get("X-Requested-By")).toBe("semar-web");
    expect(await postCall!.clone().json()).toEqual({ action: "start" });

    fireEvent.click(screen.getByRole("button", { name: "Dismiss power status message" }));
    expect(screen.queryByRole("status")).toBeNull();

    cleanup();
    changed = false;
    renderControls({ ...baseVm, status: "paused" }, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        json(200, {
          providerId: "pve-lab",
          externalId: "100",
          action: "start",
          status: "running",
          changed: false,
          updatedAt: "2026-10-04T00:00:00Z",
        }),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    expect((await screen.findByRole("status")).textContent).toContain("VM is already running (no change)");
  });

  it("opens accessible confirmation dialogs for Stop and Reboot with focus trap, Escape, Cancel, and loading state", async () => {
    let resolvePower: ((res: Response) => void) | undefined;
    const { calls } = renderControls(baseVm, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        new Promise<Response>((resolve) => {
          resolvePower = resolve;
        }),
    });

    const stopBtn = await screen.findByRole("button", { name: "Stop" });
    stopBtn.focus();
    fireEvent.click(stopBtn);

    const dialog = screen.getByRole("dialog");
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    expect(dialog.textContent).toContain("web-1");
    expect(dialog.textContent).toContain("pve-lab");
    expect(dialog.textContent).toContain("payment");
    expect(dialog.textContent).toContain("pool:payment");
    expect(dialog.getAttribute("aria-labelledby")).toBeTruthy();
    expect(dialog.getAttribute("aria-describedby")).toBeTruthy();

    const cancelBtn = within(dialog).getByRole("button", { name: "Cancel" });
    const confirmStopBtn = within(dialog).getByRole("button", { name: "Confirm Stop" });
    expect(document.activeElement).toBe(cancelBtn);

    // Tab wraps cleanly between Cancel and Confirm Stop inside the dialog.
    fireEvent.keyDown(document, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(confirmStopBtn);
    fireEvent.keyDown(document, { key: "Tab" });
    expect(document.activeElement).toBe(cancelBtn);

    // Escape closes dialog without calling API and restores focus to Stop button.
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(stopBtn);
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);

    // Cancel also closes Reboot dialog and restores focus to Reboot button.
    const rebootBtn = screen.getByRole("button", { name: "Reboot" });
    rebootBtn.focus();
    fireEvent.click(rebootBtn);
    const rebootDialog = screen.getByRole("dialog");
    expect(rebootDialog.textContent).toContain("web-1");
    fireEvent.click(within(rebootDialog).getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(rebootBtn);
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);

    // Backdrop click closes dialog without calling API.
    fireEvent.click(rebootBtn);
    const backdrop = screen.getByRole("dialog").parentElement!;
    fireEvent.click(backdrop);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);

    // Confirm Reboot sends request, sets loading state, and ignores Escape while pending.
    fireEvent.click(rebootBtn);
    const openDialog = screen.getByRole("dialog");
    fireEvent.click(within(openDialog).getByRole("button", { name: "Confirm Reboot" }));

    expect(await screen.findByRole("button", { name: "Rebooting..." })).toBeTruthy();
    expect((screen.getByRole("button", { name: "Start" }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Stop" }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Reboot" }) as HTMLButtonElement).disabled).toBe(true);
    expect(openDialog.getAttribute("aria-busy")).toBe("true");

    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.getByRole("dialog")).toBeTruthy();

    resolvePower!(
      json(200, {
        providerId: "pve-lab",
        externalId: "100",
        action: "reboot",
        status: "running",
        changed: true,
        updatedAt: "2026-10-04T00:00:00Z",
      }),
    );

    expect((await screen.findByRole("status")).textContent).toContain("VM rebooted (status: running)");
    expect(screen.queryByRole("dialog")).toBeNull();
    const postCall = calls.find((c) => c.method === "POST");
    expect(await postCall!.clone().json()).toEqual({ action: "reboot" });
  });

  it("shows clear alerts with requestId for 501, 409, and 403 responses", async () => {
    renderControls({ ...baseVm, status: "stopped" }, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        json(
          501,
          {
            type: "about:blank",
            title: "Not Implemented",
            status: 501,
            detail: "provider power disabled",
            requestId: "req-501",
          },
          "application/problem+json",
        ),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    const alert501 = await screen.findByRole("alert");
    expect(alert501.textContent).toContain("SEMAR_ENABLE_PROVIDER_POWER=false");
    expect(alert501.textContent).toContain("Request ID: req-501");

    cleanup();
    renderControls({ ...baseVm, status: "stopped" }, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        json(
          409,
          {
            type: "about:blank",
            title: "Conflict",
            status: 409,
            detail: "invalid state",
            requestId: "req-409",
          },
          "application/problem+json",
        ),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    const alert409 = await screen.findByRole("alert");
    expect(alert409.textContent).toContain("not in a valid state");
    expect(alert409.textContent).toContain("Request ID: req-409");

    cleanup();
    renderControls({ ...baseVm, status: "stopped" }, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        json(
          403,
          {
            type: "about:blank",
            title: "Forbidden",
            status: 403,
            detail: "forbidden",
            requestId: "req-403",
          },
          "application/problem+json",
        ),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    const alert403 = await screen.findByRole("alert");
    expect(alert403.textContent).toContain("Admin or Operator role");
    expect(alert403.textContent).toContain("Request ID: req-403");
  });

  it("closes an open confirmation dialog when switching to another VM", async () => {
    const vmA: IResource = { ...baseVm, externalId: "100", name: "web-1", status: "running" };
    const vmB: IResource = { ...baseVm, externalId: "200", name: "web-2", status: "running" };
    const { calls, client, rerender } = renderControls(vmA, operatorMe);

    fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
    expect(screen.getByRole("dialog").textContent).toContain("web-1");

    rerender(
      <QueryClientProvider client={client}>
        <VmPowerControls resource={vmB} />
      </QueryClientProvider>,
    );

    expect(screen.queryByRole("dialog")).toBeNull();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(0);
  });

  it("isolates in-flight mutation success and error results when switching VMs", async () => {
    let resolveStart: ((res: Response) => void) | undefined;
    const vmA: IResource = { ...baseVm, externalId: "100", name: "web-1", status: "stopped" };
    const vmB: IResource = { ...baseVm, externalId: "200", name: "web-2", status: "stopped" };

    const { client, rerender } = renderControls(vmA, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        new Promise<Response>((resolve) => {
          resolveStart = resolve;
        }),
    });

    client.setQueryData<IResourceDetail>(computeKeys.vm("pve-lab", "100"), { resource: vmA, changes: [] });
    client.setQueryData<IResourceDetail>(computeKeys.vm("pve-lab", "200"), { resource: vmB, changes: [] });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    expect(screen.getByRole("button", { name: "Starting..." })).toBeTruthy();
    await waitFor(() => expect(resolveStart).toBeTypeOf("function"));

    rerender(
      <QueryClientProvider client={client}>
        <VmPowerControls resource={vmB} />
      </QueryClientProvider>,
    );

    const startBtnB = screen.getByRole("button", { name: "Start" }) as HTMLButtonElement;
    expect(startBtnB.disabled).toBe(false);

    resolveStart!(
      json(200, {
        providerId: "pve-lab",
        externalId: "100",
        action: "start",
        status: "running",
        changed: true,
        updatedAt: "2026-10-04T00:00:00Z",
      }),
    );

    await waitFor(() => {
      expect(client.getQueryData<IResourceDetail>(computeKeys.vm("pve-lab", "100"))?.resource.status).toBe("running");
    });
    expect(client.getQueryData<IResourceDetail>(computeKeys.vm("pve-lab", "200"))?.resource.status).toBe("stopped");
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();

    cleanup();
    let rejectStart: ((reason?: unknown) => void) | undefined;
    const errRun = renderControls(vmA, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        new Promise<Response>((_resolve, reject) => {
          rejectStart = reject;
        }),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    expect(screen.getByRole("button", { name: "Starting..." })).toBeTruthy();
    await waitFor(() => expect(rejectStart).toBeTypeOf("function"));

    errRun.rerender(
      <QueryClientProvider client={errRun.client}>
        <VmPowerControls resource={vmB} />
      </QueryClientProvider>,
    );

    expect((screen.getByRole("button", { name: "Start" }) as HTMLButtonElement).disabled).toBe(false);
    rejectStart!(new Error("network failure"));

    await waitFor(() => {
      expect(errRun.calls.some((c) => c.method === "POST")).toBe(true);
    });
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("renders Dismiss button with a 44px minimum tap target and closes the success banner", async () => {
    renderControls({ ...baseVm, status: "stopped" }, operatorMe, {
      "POST /api/v1/vms/pve-lab%3A100/power": () =>
        json(200, {
          providerId: "pve-lab",
          externalId: "100",
          action: "start",
          status: "running",
          changed: true,
          updatedAt: "2026-10-04T00:00:00Z",
        }),
    });

    fireEvent.click(await screen.findByRole("button", { name: "Start" }));
    await screen.findByRole("status");

    const dismissBtn = screen.getByRole("button", { name: "Dismiss power status message" });
    expect(dismissBtn.className).toContain("min-h-11");
    fireEvent.click(dismissBtn);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("applies modal transition classes and restores body scroll lock on close and unmount", async () => {
    document.body.style.overflow = "auto";
    const { unmount } = renderControls(baseVm, operatorMe);

    fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
    const dialog = screen.getByRole("dialog");
    expect(dialog.className).toContain("ui-modal-panel");
    expect(dialog.parentElement?.className).toContain("ui-modal-backdrop");
    expect(document.body.style.overflow).toBe("hidden");

    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.body.style.overflow).toBe("auto");

    fireEvent.click(screen.getByRole("button", { name: "Reboot" }));
    expect(document.body.style.overflow).toBe("hidden");
    unmount();
    expect(document.body.style.overflow).toBe("auto");
    document.body.style.overflow = "";
  });

  it("displays visible providerId and projectId alongside colliding display names in the confirmation dialog", async () => {
    const view = renderControls(baseVm, operatorMe);
    view.rerender(
      <QueryClientProvider client={view.client}>
        <VmPowerControls resource={baseVm} providerName="Shared PVE" projectName="Shared Project" />
      </QueryClientProvider>,
    );

    fireEvent.click(await screen.findByRole("button", { name: "Stop" }));
    const dialog = screen.getByRole("dialog");
    expect(within(dialog).getByText("Shared PVE")).toBeTruthy();
    expect(within(dialog).getByText("pve-lab")).toBeTruthy();
    expect(within(dialog).getByText("Shared Project")).toBeTruthy();
    expect(within(dialog).getByText("payment")).toBeTruthy();
  });
});
