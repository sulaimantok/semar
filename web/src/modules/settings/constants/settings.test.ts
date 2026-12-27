import { readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

import { ENTITY_ID_PATTERN } from "./settings";

// How browsers compile the pattern attribute.
const attribute = new RegExp(`^(?:${ENTITY_ID_PATTERN})$`, "v");

const spec = readFileSync(`${import.meta.dirname}/../../../../../api/openapi.yaml`, "utf8");
const serverPattern = /\n {4}EntityId:\n {6}type: string\n {6}pattern: "([^"]+)"/.exec(spec)?.[1];

describe("ENTITY_ID_PATTERN", () => {
  it.each([
    ["a", true],
    ["0", true],
    ["site-a", true],
    ["a-", true],
    ["a--b", true],
    ["a".repeat(63), true],
    ["a".repeat(64), false],
    ["", false],
    ["-a", false],
    ["Site-a", false],
    ["site_a", false],
    ["site a", false],
    ["site.a", false],
    ["a\\", false],
    ["s\u00edte", false],
    ["site-a\n", false],
  ])("treats %j as the API does (%s)", (id, valid) => {
    expect(serverPattern).toBeDefined();
    expect(new RegExp(serverPattern!).test(id)).toBe(valid);
    expect(attribute.test(id)).toBe(valid);
  });
});
