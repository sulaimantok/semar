import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { transitionAuthSession } from "@/modules/auth";
import { json, stubApi } from "@/shared/test/render";

import { settingsKeys } from "./settings-keys";
import { useUpdateProvider, useValidateProvider } from "./use-settings-mutations";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("late provider changes", () => {
  it.each([
    ["update", "PATCH /api/v1/providers/pve-lab"],
    ["validation", "POST /api/v1/providers/pve-lab/validate"],
  ])("does not hand alice's %s result to bob", async (kind, route) => {
    let release: ((res: Response) => void) | undefined;
    stubApi({ [route]: () => new Promise<Response>((resolve) => (release = resolve)) });
    const qc = new QueryClient();
    transitionAuthSession(qc, { username: "alice", sessionId: "s-alice", roles: [{ role: "admin" }] });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(
      () => ({ update: useUpdateProvider("pve-lab"), validation: useValidateProvider("pve-lab") }),
      { wrapper },
    );
    act(() => {
      if (kind === "update") result.current.update.mutate({ name: "secret-a" });
      else result.current.validation.mutate();
    });
    await waitFor(() => expect(release).toBeDefined());

    act(() => transitionAuthSession(qc, { username: "bob", sessionId: "s-bob", roles: [{ role: "viewer" }] }));
    await act(async () => release!(json(200, { id: "pve-lab", name: "secret-a" })));
    await waitFor(() => expect(qc.isMutating()).toBe(0));
    expect(qc.getQueryData(settingsKeys.provider("pve-lab"))).toBeUndefined();
  });
});
