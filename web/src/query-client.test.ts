import { describe, expect, it } from "vitest";

import { authKeys, transitionAuthSession } from "@/modules/auth";
import { ApiError } from "@/shared/api-client";

import { createQueryClient } from "./query-client";

const alice = { username: "alice", sessionId: "s-alice", roles: [] };
const bob = { username: "bob", sessionId: "s-bob", roles: [] };
const rows = ["settings", "sites"];

function startMutation() {
  const qc = createQueryClient();
  transitionAuthSession(qc, alice);
  qc.setQueryData(rows, ["secret-a"]);
  let fail: ((err: Error) => void) | undefined;
  const done = qc
    .getMutationCache()
    .build(qc, { mutationFn: () => new Promise<void>((_resolve, reject) => (fail = reject)) })
    .execute(undefined)
    .catch(() => undefined);
  const settle = async (status: number) => {
    await new Promise((resolve) => setTimeout(resolve));
    fail!(new ApiError(status));
    await done;
  };
  return { qc, settle };
}

describe("createQueryClient", () => {
  it("ends the session and drops its data when a change answers 401", async () => {
    const { qc, settle } = startMutation();
    await settle(401);
    expect(qc.getQueryData(authKeys.me())).toBeNull();
    expect(qc.getQueryData(rows)).toBeUndefined();
  });

  it("keeps the session when a change answers 503", async () => {
    const { qc, settle } = startMutation();
    await settle(503);
    expect(qc.getQueryData(authKeys.me())).toEqual(alice);
    expect(qc.getQueryData(rows)).toEqual(["secret-a"]);
  });

  it("does not sign bob out when alice's change answers 401 late", async () => {
    const { qc, settle } = startMutation();
    transitionAuthSession(qc, bob);
    await settle(401);
    expect(qc.getQueryData(authKeys.me())).toEqual(bob);
  });
});
