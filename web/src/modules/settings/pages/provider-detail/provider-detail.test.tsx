import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render as rtlRender, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { json, problem, renderRoutes, stubApi } from "@/shared/test/render";

import { CredentialsSection } from "./components/credentials-section";
import { ProviderDetailPage } from "./provider-detail";

const admin = { username: "admin", roles: [{ role: "admin" }] };
const operator = { username: "op", roles: [{ role: "operator" }] };
const provider = {
  id: "pve-lab",
  type: "proxmox",
  name: "PVE Lab",
  endpoints: ["https://pve1.example.com:8006"],
  regionName: "",
  fingerprint: "proxmox:abc",
  tlsFingerprint: "",
  createdAt: "",
  updatedAt: "",
};
const credential = {
  id: "8f8c5a1e-4b7e-4c55-9d38-0c1f3f4c2b11",
  purpose: "discovery",
  scope: "provider",
  owner: "semar@pve",
  kekVersion: "k1",
  createdAt: new Date().toISOString(),
  rotatedAt: new Date().toISOString(),
};

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function render(me: unknown, extra: Parameters<typeof stubApi>[0] = {}) {
  const calls = stubApi({
    "GET /api/v1/auth/me": () => json(200, me),
    "GET /api/v1/sites": () => json(200, { items: [] }),
    "GET /api/v1/providers/pve-lab": () => json(200, provider),
    "GET /api/v1/providers/pve-lab/sync-status": () =>
      json(200, {
        providerId: "pve-lab",
        status: "degraded",
        lastAttemptAt: new Date().toISOString(),
        consecutiveFailures: 1,
        lastError: "",
        deniedLists: ["hypervisor_capacity", "network"],
      }),
    "GET /api/v1/providers/pve-lab/credentials": () => json(200, { items: [credential] }),
    ...extra,
  });
  renderRoutes(
    [
      { path: "/settings/providers/:providerId", element: <ProviderDetailPage /> },
      { path: "/settings/providers", element: <p>providers list</p> },
    ],
    "/settings/providers/pve-lab",
  );
  return calls;
}

describe("ProviderDetailPage", () => {
  it("shows facts and sync status but no credentials to non-admins", async () => {
    const calls = render(operator);
    expect(await screen.findByText("proxmox:abc")).toBeTruthy();
    expect(await screen.findByText("degraded")).toBeTruthy();
    expect(screen.getByText(/^hypervisor capacity, networks\. /)).toBeTruthy();
    expect(screen.getByText(/Only global admins can view or manage credentials/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Remove provider" })).toBeNull();
    expect(calls.some((r) => new URL(r.url).pathname.endsWith("/credentials"))).toBe(false);
  });

  it("explains a provider that was never synced", async () => {
    render(admin, { "GET /api/v1/providers/pve-lab/sync-status": () => problem(404, "Not Found") });
    expect(await screen.findByText(/Not synced yet/)).toBeTruthy();
  });

  it("stores a write-only credential and clears the secret inputs", async () => {
    let sent: Record<string, unknown> | undefined;
    render(admin, {
      "PUT /api/v1/providers/pve-lab/credentials": async (req) => {
        sent = await req.json();
        return json(200, credential);
      },
    });

    const table = (await screen.findByText("semar@pve")).closest("table")!;
    expect(within(table).getByText("provider")).toBeTruthy();

    const tokenId = screen.getByLabelText("token_id") as HTMLInputElement;
    const tokenSecret = screen.getByLabelText("token_secret") as HTMLInputElement;
    expect(tokenSecret.type).toBe("password");
    fireEvent.change(tokenId, { target: { value: "semar@pve!discovery" } });
    fireEvent.change(tokenSecret, { target: { value: "s3cret" } });
    fireEvent.click(screen.getByRole("button", { name: "Store credential" }));

    expect(await screen.findByText(/Stored discovery credential/)).toBeTruthy();
    expect(sent).toEqual({
      purpose: "discovery",
      scope: "provider",
      secret: { token_id: "semar@pve!discovery", token_secret: "s3cret" },
    });
    expect(tokenSecret.value).toBe("");
    expect(screen.queryByDisplayValue("s3cret")).toBeNull();
  });

  async function openRemoval() {
    const trigger = await screen.findByRole("button", { name: "Remove provider" });
    fireEvent.click(trigger);
    return {
      trigger,
      input: screen.getByLabelText("Type PVE Lab to continue") as HTMLInputElement,
      confirm: screen.getByRole("button", { name: "Remove PVE Lab" }) as HTMLButtonElement,
    };
  }

  it("removes the provider only after its exact name is typed", async () => {
    const deleted = vi.fn(() => new Response(null, { status: 204 }));
    render(admin, { "DELETE /api/v1/providers/pve-lab": deleted });

    const { trigger, input, confirm } = await openRemoval();
    expect(document.activeElement).toBe(input);
    expect(trigger.getAttribute("aria-expanded")).toBe("true");
    const warning = document.getElementById(input.getAttribute("aria-describedby")!);
    expect(warning?.textContent).toMatch(/history are deleted/);

    for (const wrong of ["", "PVE", "pve lab", "PVE Lab ", "PVE  Lab", "pve-lab"]) {
      fireEvent.change(input, { target: { value: wrong } });
      expect(confirm.disabled, wrong).toBe(true);
      fireEvent.submit(input.form!);
    }
    expect(deleted).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { value: "PVE Lab" } });
    expect(confirm.disabled).toBe(false);
    fireEvent.click(confirm);
    expect(await screen.findByText("providers list")).toBeTruthy();
    expect(deleted).toHaveBeenCalledOnce();
  });

  it("forgets the typed name when removal is cancelled", async () => {
    render(admin);
    const cancels: Record<string, () => void> = {
      button: () => fireEvent.click(screen.getByRole("button", { name: "Cancel" })),
      escape: () => fireEvent.keyDown(document.activeElement!, { key: "Escape" }),
      trigger: () => fireEvent.click(screen.getByRole("button", { name: "Remove provider" })),
    };
    for (const [how, cancel] of Object.entries(cancels)) {
      const { trigger, input, confirm } = await openRemoval();
      expect(input.value, how).toBe("");
      expect(confirm.disabled, how).toBe(true);
      fireEvent.change(input, { target: { value: "PVE Lab" } });
      cancel();
      expect(screen.queryByLabelText("Type PVE Lab to continue"), how).toBeNull();
      expect(document.activeElement, how).toBe(trigger);
    }
  });

  it("keeps Cancel usable while removing and after a failure", async () => {
    let answer: (r: Response) => void = () => {};
    render(admin, { "DELETE /api/v1/providers/pve-lab": () => new Promise<Response>((resolve) => (answer = resolve)) });
    const { input, confirm } = await openRemoval();
    fireEvent.change(input, { target: { value: "PVE Lab" } });
    fireEvent.click(confirm);
    expect(((await screen.findByRole("button", { name: "Removing…" })) as HTMLButtonElement).disabled).toBe(true);
    const cancel = screen.getByRole("button", { name: "Cancel" }) as HTMLButtonElement;
    expect(cancel.disabled).toBe(false);

    answer(problem(500, "Internal Server Error"));
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(document.activeElement).toBe(input);
    fireEvent.click(cancel);
    await openRemoval();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("edits only the changed fields", async () => {
    let sent: unknown;
    render(admin, {
      "PATCH /api/v1/providers/pve-lab": async (req) => {
        sent = await req.json();
        return json(200, { ...provider, name: "PVE Lab (prod)" });
      },
    });

    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "PVE Lab (prod)" } });
    const save = screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement;
    expect(save.disabled).toBe(false);
    fireEvent.change(screen.getByLabelText(/^Endpoints/), { target: { value: "https://pve2.example.com:8006" } });
    expect(screen.getByText(/clears the last connection check/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText(/^Endpoints/), { target: { value: "https://pve1.example.com:8006\n" } });
    fireEvent.click(save);

    // The form closes on success; the page then refetches the provider.
    await vi.waitFor(() => expect(screen.queryByRole("heading", { name: "Edit provider" })).toBeNull());
    expect(sent).toEqual({ name: "PVE Lab (prod)" });
  });

  it("checks the connection and shows the recorded identity", async () => {
    const validated = {
      ...provider,
      cloudFingerprint: "fake://seed-42",
      validatedAt: new Date().toISOString(),
      apiVersions: { compute: "fake-1.0" },
    };
    render(admin, { "POST /api/v1/providers/pve-lab/validate": () => json(200, validated) });

    expect(await screen.findByText(/Not checked since/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Check connection" }));
    expect(await screen.findByText("fake://seed-42")).toBeTruthy();
    expect(screen.getByText("compute fake-1.0")).toBeTruthy();
  });

  it("shows why a connection check failed", async () => {
    render(admin, {
      "POST /api/v1/providers/pve-lab/validate": () => problem(502, "Bad Gateway", "the provider refused the credentials"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Check connection" }));
    expect((await screen.findByRole("alert")).textContent).toMatch(/refused the credentials/);
  });

  it("hides editing and checks from non-admins", async () => {
    render(operator);
    expect(await screen.findByText(/Not checked since/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Check connection" })).toBeNull();
  });

  it("confirms credential deletion inline with typed key, visible provider id, inline error retention, and focus restore", async () => {
    let attempts = 0;
    let deletedQuery = "";
    let items = [credential];
    render(admin, {
      "GET /api/v1/providers/pve-lab/credentials": () => json(200, { items }),
      "DELETE /api/v1/providers/pve-lab/credentials": (req) => {
        attempts += 1;
        deletedQuery = new URL(req.url).search;
        if (attempts === 1) {
          return problem(500, "Internal Server Error", "could not delete credential right now");
        }
        items = [];
        return new Response(null, { status: 204 });
      },
    });

    const deleteBtn = await screen.findByRole("button", { name: "Delete discovery credential for provider" });
    const table = deleteBtn.closest("table")!;
    expect(table.querySelectorAll("thead th")).toHaveLength(6);
    expect(deleteBtn.closest("tr")!.querySelectorAll("td")).toHaveLength(6);

    deleteBtn.focus();
    fireEvent.click(deleteBtn);

    // Inline danger box, never a modal dialog.
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(deleteBtn.getAttribute("aria-expanded")).toBe("true");
    const form = document.getElementById(deleteBtn.getAttribute("aria-controls")!)!;
    expect(form.closest("td")?.getAttribute("colspan")).toBe("6");
    expect(within(form).getAllByText("pve-lab").length).toBeGreaterThanOrEqual(1);
    expect(within(form).getByText("discovery")).toBeTruthy();
    expect(within(form).getByText("provider")).toBeTruthy();
    expect(form.textContent).toMatch(/stops future inventory syncs/i);
    expect(form.textContent).not.toContain("s3cret");

    const input = within(form).getByLabelText("Type discovery:provider to continue") as HTMLInputElement;
    const submitBtn = within(form).getByRole("button", { name: "Delete discovery:provider" }) as HTMLButtonElement;
    expect(document.activeElement).toBe(input);
    expect(submitBtn.disabled).toBe(true);

    // Escape closes inline box and restores focus without deleting.
    fireEvent.change(input, { target: { value: "discovery:provider" } });
    expect(submitBtn.disabled).toBe(false);
    fireEvent.keyDown(input, { key: "Escape" });
    expect(screen.queryByLabelText("Type discovery:provider to continue")).toBeNull();
    expect(document.activeElement).toBe(deleteBtn);
    expect(attempts).toBe(0);

    // Reopen: input cleared, wrong value stays disabled.
    fireEvent.click(deleteBtn);
    const reopenedForm = document.getElementById(deleteBtn.getAttribute("aria-controls")!)!;
    const reopenedInput = within(reopenedForm).getByLabelText("Type discovery:provider to continue") as HTMLInputElement;
    const reopenedSubmit = within(reopenedForm).getByRole("button", { name: "Delete discovery:provider" }) as HTMLButtonElement;
    expect(reopenedInput.value).toBe("");
    fireEvent.change(reopenedInput, { target: { value: "provider" } });
    expect(reopenedSubmit.disabled).toBe(true);

    // Failed delete keeps the inline box open with input retained, submit enabled, and error right next to the action.
    fireEvent.change(reopenedInput, { target: { value: "discovery:provider" } });
    fireEvent.click(reopenedSubmit);
    expect((await within(reopenedForm).findByRole("alert")).textContent).toMatch(/could not delete credential/i);
    expect(reopenedInput.value).toBe("discovery:provider");
    expect(reopenedSubmit.disabled).toBe(false);
    expect(document.activeElement).toBe(reopenedInput);
    expect(attempts).toBe(1);

    // Retry succeeds, closes box, announces status, and focuses the heading.
    fireEvent.click(reopenedSubmit);
    await vi.waitFor(() => expect(attempts).toBe(2));
    expect(deletedQuery).toBe("?purpose=discovery&scope=provider");
    expect(await screen.findByText("Deleted discovery:provider credential.")).toBeTruthy();
    expect(await screen.findByText(/No credentials stored/)).toBeTruthy();
    expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Credentials" }));
  });

  it("renders mobile credential cards, encodes detail IDs, and resets expanded state on provider change", async () => {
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
    const credShared = { ...credential, id: "cred/a 1" };
    stubApi({
      "GET /api/v1/providers/pve-lab/credentials": () => json(200, { items: [credShared] }),
      "GET /api/v1/providers/pve-two/credentials": () => json(200, { items: [{ ...credShared, owner: "other@pve" }] }),
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = rtlRender(
      <QueryClientProvider client={client}>
        <CredentialsSection provider={provider as never} enabled />
      </QueryClientProvider>,
    );

    const list = await screen.findByRole("list", { name: "Stored credentials" });
    expect(screen.queryByRole("table")).toBeNull();
    const detailsBtn = within(list).getByRole("button", { name: "Show details for discovery credential provider" });
    expect(detailsBtn.getAttribute("aria-expanded")).toBe("false");
    expect(detailsBtn.className).toContain("min-h-11");
    expect(within(list).getByRole("button", { name: "Delete discovery credential for provider" }).className).toContain("min-h-11");
    fireEvent.click(detailsBtn);
    expect(detailsBtn.getAttribute("aria-expanded")).toBe("true");
    const controlsId = detailsBtn.getAttribute("aria-controls")!;
    expect(controlsId).toBe("credential-details-cred%2Fa%201");
    expect(within(document.getElementById(controlsId)!).getByText("semar@pve")).toBeTruthy();

    // Switching providers resets expandedIds even when credential IDs match.
    view.rerender(
      <QueryClientProvider client={client}>
        <CredentialsSection provider={{ ...provider, id: "pve-two", name: "PVE Two" } as never} enabled />
      </QueryClientProvider>,
    );
    const resetBtn = await screen.findByRole("button", { name: "Show details for discovery credential provider" });
    expect(resetBtn.getAttribute("aria-expanded")).toBe("false");
  });

  it("ignores Escape and Cancel while credential deletion is pending", async () => {
    let finishDelete: (res: Response) => void = () => {};
    render(admin, {
      "DELETE /api/v1/providers/pve-lab/credentials": () =>
        new Promise<Response>((resolve) => {
          finishDelete = resolve;
        }),
    });

    const deleteBtn = await screen.findByRole("button", { name: "Delete discovery credential for provider" });
    fireEvent.click(deleteBtn);
    const form = document.getElementById(deleteBtn.getAttribute("aria-controls")!)!;
    const input = within(form).getByLabelText("Type discovery:provider to continue") as HTMLInputElement;
    fireEvent.change(input, { target: { value: "discovery:provider" } });
    fireEvent.click(within(form).getByRole("button", { name: "Delete discovery:provider" }));

    const pendingSubmit = (await within(form).findByRole("button", { name: "Deleting…" })) as HTMLButtonElement;
    const cancelBtn = within(form).getByRole("button", { name: "Cancel" }) as HTMLButtonElement;
    expect(pendingSubmit.disabled).toBe(true);
    expect(cancelBtn.disabled).toBe(true);
    expect((deleteBtn as HTMLButtonElement).disabled).toBe(true);

    fireEvent.keyDown(input, { key: "Escape" });
    fireEvent.click(cancelBtn);
    expect(document.getElementById(form.id)).toBeTruthy();

    finishDelete(problem(500, "Internal Server Error", "still failed"));
    expect((await within(form).findByRole("alert")).textContent).toMatch(/still failed/);
    expect(cancelBtn.disabled).toBe(false);
    expect(input.value).toBe("discovery:provider");
    expect((within(form).getByRole("button", { name: "Delete discovery:provider" }) as HTMLButtonElement).disabled).toBe(false);
  });

  it("isolates in-flight credential delete success and error callbacks across provider switches", async () => {
    let resolveA: (res: Response) => void = () => {};
    let rejectA: (res: Response) => void = () => {};
    let callNum = 0;
    stubApi({
      "GET /api/v1/providers/pve-lab/credentials": () => json(200, { items: [credential] }),
      "GET /api/v1/providers/pve-two/credentials": () =>
        json(200, { items: [{ ...credential, id: "cred-b" }] }),
      "DELETE /api/v1/providers/pve-lab/credentials": () =>
        new Promise<Response>((resolve) => {
          callNum += 1;
          if (callNum === 1) resolveA = resolve;
          else rejectA = resolve;
        }),
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const view = rtlRender(
      <QueryClientProvider client={client}>
        <CredentialsSection provider={provider as never} enabled />
      </QueryClientProvider>,
    );

    // Case 1: Late success from Provider A does not touch Provider B.
    fireEvent.click(await screen.findByRole("button", { name: "Delete discovery credential for provider" }));
    fireEvent.change(screen.getByLabelText("Type discovery:provider to continue"), {
      target: { value: "discovery:provider" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Delete discovery:provider" }));
    await screen.findByRole("button", { name: "Deleting…" });

    view.rerender(
      <QueryClientProvider client={client}>
        <CredentialsSection provider={{ ...provider, id: "pve-two", name: "PVE Two" } as never} enabled />
      </QueryClientProvider>,
    );
    const deleteBtnB = await screen.findByRole("button", { name: "Delete discovery credential for provider" });
    expect((deleteBtnB as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(deleteBtnB);
    const inputB = screen.getByLabelText("Type discovery:provider to continue") as HTMLInputElement;
    expect(document.activeElement).toBe(inputB);

    resolveA(new Response(null, { status: 204 }));
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByText("Deleted discovery:provider credential.")).toBeNull();
    expect(screen.getByLabelText("Type discovery:provider to continue")).toBeTruthy();
    expect(document.activeElement).toBe(inputB);

    // Case 2: Late failure from Provider A does not bleed into Provider B.
    view.rerender(
      <QueryClientProvider client={client}>
        <CredentialsSection provider={provider as never} enabled />
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole("button", { name: "Delete discovery credential for provider" }));
    fireEvent.change(screen.getByLabelText("Type discovery:provider to continue"), {
      target: { value: "discovery:provider" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Delete discovery:provider" }));
    await screen.findByRole("button", { name: "Deleting…" });

    view.rerender(
      <QueryClientProvider client={client}>
        <CredentialsSection provider={{ ...provider, id: "pve-two", name: "PVE Two" } as never} enabled />
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole("button", { name: "Delete discovery credential for provider" }));
    rejectA(problem(500, "Internal Server Error", "provider-a-error"));
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("names a legacy provider the same way in the credential deletion box as in its heading", async () => {
    render(admin, {
      "GET /api/v1/providers/pve-lab": () => json(200, { ...provider, name: "PVE\r\nLab" }),
    });

    expect(await screen.findByRole("heading", { level: 2, name: "PVE\\r\\nLab" })).toBeTruthy();
    const deleteBtn = await screen.findByRole("button", { name: "Delete discovery credential for provider" });
    fireEvent.click(deleteBtn);

    const form = document.getElementById(deleteBtn.getAttribute("aria-controls")!)!;
    expect(within(form).getByRole("heading").textContent).toBe(
      "Delete discovery:provider credential from PVE\\r\\nLabpve-lab",
    );
    expect(within(form).getByText("PVE\\r\\nLab")).toBeTruthy();
  });

  it("removes a legacy provider whose name contains CRLF using its escaped single-line form", async () => {
    const legacy = { ...provider, name: "PVE\r\nLab" };
    const deleted = vi.fn(() => new Response(null, { status: 204 }));
    render(admin, {
      "GET /api/v1/providers/pve-lab": () => json(200, legacy),
      "DELETE /api/v1/providers/pve-lab": deleted,
    });

    expect(await screen.findByRole("heading", { level: 2, name: "PVE\\r\\nLab" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Remove provider" }));

    const input = screen.getByLabelText("Type PVE\\r\\nLab to continue") as HTMLInputElement;
    const confirm = screen.getByRole("button", { name: "Remove PVE\\r\\nLab" }) as HTMLButtonElement;
    const describedIds = (input.getAttribute("aria-describedby") ?? "").split(/\s+/);
    const describedText = describedIds.map((id) => document.getElementById(id)?.textContent ?? "").join(" ");
    expect(describedText).toMatch(/contains line breaks/);

    for (const wrong of ["", "PVELab", "PVE Lab", "PVE\\nLab", "PVE\\r\\nLab "]) {
      fireEvent.change(input, { target: { value: wrong } });
      expect(confirm.disabled, wrong).toBe(true);
      fireEvent.submit(input.form!);
    }
    expect(deleted).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { value: "PVE\\r\\nLab" } });
    expect(confirm.disabled).toBe(false);
    fireEvent.click(confirm);
    expect(await screen.findByText("providers list")).toBeTruthy();
    expect(deleted).toHaveBeenCalledOnce();
  });

  it("escapes literal backslashes when confirming a legacy provider with line breaks", async () => {
    const legacy = { ...provider, name: "PVE\\n\nLab" };
    const deleted = vi.fn(() => new Response(null, { status: 204 }));
    render(admin, {
      "GET /api/v1/providers/pve-lab": () => json(200, legacy),
      "DELETE /api/v1/providers/pve-lab": deleted,
    });

    fireEvent.click(await screen.findByRole("button", { name: "Remove provider" }));
    const input = screen.getByLabelText("Type PVE\\\\n\\nLab to continue") as HTMLInputElement;
    const confirm = screen.getByRole("button", { name: "Remove PVE\\\\n\\nLab" }) as HTMLButtonElement;

    fireEvent.change(input, { target: { value: "PVE\\n\\nLab" } });
    expect(confirm.disabled).toBe(true);
    fireEvent.change(input, { target: { value: "PVE\\\\n\\nLab" } });
    expect(confirm.disabled).toBe(false);
    fireEvent.click(confirm);
    expect(await screen.findByText("providers list")).toBeTruthy();
    expect(deleted).toHaveBeenCalledOnce();
  });

  it("keeps literal backslash-n confirmation distinct from a real newline", async () => {
    const literal = { ...provider, name: "A\\nB" };
    const deleted = vi.fn(() => new Response(null, { status: 204 }));
    render(admin, {
      "GET /api/v1/providers/pve-lab": () => json(200, literal),
      "DELETE /api/v1/providers/pve-lab": deleted,
    });

    expect(await screen.findByRole("heading", { level: 2, name: "A\\\\nB" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Remove provider" }));

    const input = screen.getByLabelText("Type A\\\\nB to continue") as HTMLInputElement;
    const confirm = screen.getByRole("button", { name: "Remove A\\\\nB" }) as HTMLButtonElement;
    const describedIds = (input.getAttribute("aria-describedby") ?? "").split(/\s+/);
    const describedText = describedIds.map((id) => document.getElementById(id)?.textContent ?? "").join(" ");
    expect(describedText).toMatch(/Backslashes in this provider name are doubled/);

    fireEvent.change(input, { target: { value: "A\\nB" } });
    expect(confirm.disabled).toBe(true);
    fireEvent.change(input, { target: { value: "A\\\\nB" } });
    expect(confirm.disabled).toBe(false);
    fireEvent.click(confirm);
    expect(await screen.findByText("providers list")).toBeTruthy();
    expect(deleted).toHaveBeenCalledOnce();
  });

  it("explains legacy line breaks in the edit form and blocks whitespace-only renames", async () => {
    const patched = vi.fn();
    render(admin, {
      "GET /api/v1/providers/pve-lab": () => json(200, { ...provider, name: "PVE\nLab" }),
      "PATCH /api/v1/providers/pve-lab": patched,
    });

    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    expect(screen.getByRole("note").textContent).toMatch(/legacy name contains line breaks/);

    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "   " } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect((await screen.findByRole("alert")).textContent).toMatch(/required/);
    expect(patched).not.toHaveBeenCalled();
  });

  it("blocks editing only the site on a legacy provider with line breaks until its name is corrected", async () => {
    let sent: unknown;
    const patched = vi.fn(async (req: Request) => {
      sent = await req.json();
      return json(200, { ...provider, name: "PVE Lab", siteId: "site-a" });
    });
    render(admin, {
      "GET /api/v1/sites": () => json(200, { items: [{ id: "site-a", name: "Site A", labels: {}, createdAt: "", updatedAt: "" }] }),
      "GET /api/v1/providers/pve-lab": () => json(200, { ...provider, name: "PVE\r\nLab" }),
      "PATCH /api/v1/providers/pve-lab": patched,
    });

    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    await screen.findByRole("option", { name: "Site A" });
    fireEvent.change(screen.getByLabelText(/^Site/), { target: { value: "site-a" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    expect((await screen.findByRole("alert")).textContent).toMatch(/legacy provider name contains line breaks/i);
    expect(patched).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText(/^Name/), { target: { value: "PVE Lab" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

    await vi.waitFor(() => expect(screen.queryByRole("heading", { name: "Edit provider" })).toBeNull());
    expect(patched).toHaveBeenCalledOnce();
    expect(sent).toEqual({ name: "PVE Lab", siteId: "site-a" });
  });
});
