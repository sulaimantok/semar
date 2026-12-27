import { QueryClient } from "@tanstack/react-query";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { transitionAuthSession } from "@/modules/auth";

import { globalFilterStore } from "./global-filter-store";

const LEGACY_KEY = "semar.global-filter.v1";
const keyOf = (user: string) => `semar.global-filter.v2:${user}`;

function signIn(username: string | null) {
  transitionAuthSession(new QueryClient(), username ? { username, sessionId: `s-${username}`, roles: [] } : null);
}

beforeEach(() => signIn("alice"));

afterEach(() => {
  signIn(null);
  localStorage.clear();
  globalFilterStore.reload();
});

describe("globalFilterStore", () => {
  it("defaults to All and persists choices for the signed-in user", () => {
    expect(globalFilterStore.get()).toEqual({});
    globalFilterStore.set({ siteId: "site-a" });
    globalFilterStore.set({ projectId: "payment" });
    expect(JSON.parse(localStorage.getItem(keyOf("alice"))!)).toEqual({ siteId: "site-a", projectId: "payment" });

    globalFilterStore.reload();
    expect(globalFilterStore.get()).toEqual({ siteId: "site-a", projectId: "payment" });
  });

  it("resets and ignores malformed storage", () => {
    globalFilterStore.set({ siteId: "site-a" });
    globalFilterStore.reset();
    expect(globalFilterStore.get()).toEqual({});

    localStorage.setItem(keyOf("alice"), '{"siteId": 7}');
    globalFilterStore.reload();
    expect(globalFilterStore.get()).toEqual({});
    localStorage.setItem(keyOf("alice"), "not json");
    globalFilterStore.reload();
    expect(globalFilterStore.get()).toEqual({});
  });

  it("notifies subscribers", () => {
    let calls = 0;
    const unsubscribe = globalFilterStore.subscribe(() => calls++);
    globalFilterStore.set({ projectId: "search" });
    unsubscribe();
    globalFilterStore.set({ projectId: "payment" });
    expect(calls).toBe(1);
  });

  it("keeps each account's choice to itself and restores it on return", () => {
    globalFilterStore.set({ siteId: "site-a", projectId: "secret" });

    signIn(null);
    expect(globalFilterStore.get()).toEqual({});
    signIn("bob");
    expect(globalFilterStore.get()).toEqual({});
    globalFilterStore.set({ siteId: "site-b" });
    expect(JSON.parse(localStorage.getItem(keyOf("bob"))!)).toEqual({ siteId: "site-b" });

    signIn("alice");
    expect(globalFilterStore.get()).toEqual({ siteId: "site-a", projectId: "secret" });
  });

  it("does not merge the previous user's choice when the first call is a set", () => {
    globalFilterStore.set({ siteId: "site-a", projectId: "secret" });
    signIn("bob");
    globalFilterStore.set({ siteId: "site-b" });
    expect(globalFilterStore.get()).toEqual({ siteId: "site-b" });
  });

  it("drops the legacy entry, whose owner is unknown", () => {
    localStorage.setItem(LEGACY_KEY, '{"siteId":"site-a","projectId":"secret"}');
    signIn("bob");
    expect(globalFilterStore.get()).toEqual({});
    expect(localStorage.getItem(LEGACY_KEY)).toBeNull();
  });

  it("does not persist a choice made while signed out", () => {
    signIn(null);
    globalFilterStore.set({ siteId: "site-a" });
    expect(localStorage).toHaveLength(0);
  });
});
