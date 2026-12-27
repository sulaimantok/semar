import { QueryClient } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { authKeys } from "../hooks/auth-keys";
import type { IMe } from "../services/auth-service";

import { syncAuthIdentity, transitionAuthSession, watchOtherTabs } from "./auth-session";

const alice: IMe = { username: "alice", sessionId: "s-alice", roles: [] };
const bob: IMe = { username: "bob", sessionId: "s-bob", roles: [] };
const rows = ["settings", "sites"];

/** Stands in for the browser's channel; messages from other tabs arrive through onmessage. */
class FakeChannel {
  static last: FakeChannel;
  onmessage: ((event: { data: unknown }) => void) | null = null;
  postMessage = vi.fn();
  close = vi.fn();
  constructor() {
    FakeChannel.last = this;
  }
}

let qc: QueryClient;
let stop: () => void;
const hear = (data: unknown) => FakeChannel.last.onmessage!({ data });
const known = () => [qc.getQueryData(authKeys.me()), qc.getQueryData(rows)];

beforeEach(() => {
  vi.stubGlobal("BroadcastChannel", FakeChannel);
  qc = new QueryClient();
  stop = watchOtherTabs(qc);
  transitionAuthSession(qc, alice);
  qc.setQueryData(rows, ["secret-a"]);
});

afterEach(() => {
  stop();
  vi.unstubAllGlobals();
});

describe("watchOtherTabs", () => {
  it.each([
    ["another user signs in", { current: "s-bob" }],
    ["the same user signs in again", { current: "s-alice-2" }],
    ["this session is signed out", { ended: "s-alice" }],
  ])("drops alice's data when %s", (_label, news) => {
    hear(news);
    expect(known()).toEqual([undefined, undefined]);
  });

  it("keeps the session on news about itself or about an older one", () => {
    hear({ current: "s-alice" });
    hear({ ended: "s-older" });
    expect(known()).toEqual([alice, ["secret-a"]]);
  });

  it.each([
    [null],
    [undefined],
    ["s-bob"],
    [42],
    [true],
    [[]],
    [["current"]],
    [{}],
    [{ current: null }],
    [{ current: 7 }],
    [{ current: "" }],
    [{ ended: { id: "s-alice" } }],
    [{ ended: undefined, current: "s-bob" }],
  ])("ignores the malformed message %j", (message) => {
    expect(() => hear(message)).not.toThrow();
    expect(known()).toEqual([alice, ["secret-a"]]);
  });

  it.each([
    ["is missing", undefined],
    [
      "is blocked",
      class {
        constructor() {
          throw new DOMException("denied", "SecurityError");
        }
      },
    ],
  ])("still works in this tab when BroadcastChannel %s", (_label, impl) => {
    stop();
    vi.stubGlobal("BroadcastChannel", impl);
    stop = watchOtherTabs(qc);
    transitionAuthSession(qc, bob);
    expect(known()).toEqual([bob, undefined]);
    window.dispatchEvent(Object.assign(new Event("pageshow"), { persisted: true }));
    expect(known()).toEqual([undefined, undefined]);
  });

  it("checks again when Back restores a frozen page, but not on a normal load", () => {
    const show = (persisted: boolean) => window.dispatchEvent(Object.assign(new Event("pageshow"), { persisted }));
    show(false);
    expect(known()).toEqual([alice, ["secret-a"]]);
    show(true);
    expect(known()).toEqual([undefined, undefined]);
  });

  it("announces sign-ins, sign-outs and what /auth/me reports", () => {
    const sent = FakeChannel.last.postMessage;
    expect(sent).toHaveBeenLastCalledWith({ current: "s-alice" });
    transitionAuthSession(qc, null);
    expect(sent).toHaveBeenLastCalledWith({ ended: "s-alice" });
    syncAuthIdentity(bob);
    expect(sent).toHaveBeenLastCalledWith({ current: "s-bob" });
  });
});
