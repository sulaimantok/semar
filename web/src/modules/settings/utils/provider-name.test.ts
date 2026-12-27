import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { describe, expect, it } from "vitest";

import {
  formatProviderNameForDisplay,
  hasLineBreak,
  matchesProviderConfirmation,
  trimProviderName,
  validateProviderName,
} from "./provider-name";

interface IProviderNameCase {
  name: string;
  valid: boolean;
  trimmed?: string;
  reason?: string;
}

function loadOpenAPIProviderNamePatterns(): string[] {
  const spec = readFileSync(resolve(process.cwd(), "../api/openapi.yaml"), "utf8");
  const patterns: string[] = [];
  let schema = "";
  let inName = false;
  for (const line of spec.split("\n")) {
    if (line === "    ProviderCreate:" || line === "    ProviderUpdate:") {
      schema = line.trim().slice(0, -1);
      inName = false;
    } else if (line === "        name:" && schema) {
      inName = true;
    } else {
      if (line.startsWith("    ") && !line.startsWith("      ") && line.trim()) {
        schema = "";
        inName = false;
      } else if (line.startsWith("        ") && !line.startsWith("          ") && line.trim()) {
        inName = false;
      }
      if (inName && line.startsWith("          pattern: ")) {
        patterns.push(JSON.parse(line.slice("          pattern: ".length)) as string);
      }
    }
  }
  return patterns;
}

describe("provider-name helpers", () => {
  it("detects CR and LF line breaks", () => {
    expect(hasLineBreak("PVE Lab")).toBe(false);
    expect(hasLineBreak("PVE\\nLab")).toBe(false);
    expect(hasLineBreak("PVE\nLab")).toBe(true);
    expect(hasLineBreak("PVE\rLab")).toBe(true);
    expect(hasLineBreak("PVE\r\nLab")).toBe(true);
  });

  it("matches shared cross-layer cases and OpenAPI patterns", () => {
    const cases = JSON.parse(
      readFileSync(resolve(process.cwd(), "../api/testdata/provider_name_cases.json"), "utf8"),
    ) as IProviderNameCase[];
    const patterns = loadOpenAPIProviderNamePatterns();
    expect(patterns).toHaveLength(2);
    expect(patterns[0]).toBe(patterns[1]);
    const re = new RegExp(patterns[0]!);

    for (const tc of cases) {
      const err = validateProviderName(tc.name);
      if (tc.valid) {
        expect(err, JSON.stringify(tc.name)).toBeNull();
        expect(trimProviderName(tc.name), JSON.stringify(tc.name)).toBe(tc.trimmed);
        expect(re.test(tc.name), JSON.stringify(tc.name)).toBe(true);
      } else {
        expect(err, JSON.stringify(tc.name)).toContain(tc.reason);
        expect(re.test(tc.name), JSON.stringify(tc.name)).toBe(false);
      }
    }
  });

  it("keeps plain names unchanged and escapes backslash and CR/LF injectively", () => {
    expect(formatProviderNameForDisplay("PVE Lab")).toBe("PVE Lab");
    expect(formatProviderNameForDisplay("PVE  Lab")).toBe("PVE  Lab");
    expect(formatProviderNameForDisplay("A\nB")).toBe("A\\nB");
    expect(formatProviderNameForDisplay("A\\nB")).toBe("A\\\\nB");
    expect(formatProviderNameForDisplay("A\rB")).toBe("A\\rB");
    expect(formatProviderNameForDisplay("A\\rB")).toBe("A\\\\rB");
    expect(formatProviderNameForDisplay("A\r\nB")).toBe("A\\r\\nB");
    expect(formatProviderNameForDisplay("A\\r\\nB")).toBe("A\\\\r\\\\nB");
    expect(formatProviderNameForDisplay("A\\B")).toBe("A\\\\B");
    expect(formatProviderNameForDisplay("A\\\\B")).toBe("A\\\\\\\\B");
    expect(formatProviderNameForDisplay("PVE\\n\nLab")).toBe("PVE\\\\n\\nLab");
    expect(formatProviderNameForDisplay("Prod\nType ok")).toBe("Prod\\nType ok");
  });

  it("never collides between real line breaks and literal backslash sequences", () => {
    const distinctNames = [
      "A\nB",
      "A\\nB",
      "A\rB",
      "A\\rB",
      "A\r\nB",
      "A\\r\\nB",
      "A\\B",
      "A\\\\B",
      "A\\n\nB",
      "A\\\\n\\nB",
      "A B",
      "AB",
    ];
    const displayed = distinctNames.map((n) => formatProviderNameForDisplay(n));
    expect(new Set(displayed).size).toBe(distinctNames.length);

    for (const [i, name] of distinctNames.entries()) {
      for (const [j, candidate] of displayed.entries()) {
        expect(matchesProviderConfirmation(name, candidate), `${i} vs ${j}`).toBe(i === j);
      }
    }
  });

  it("matches confirmation strictly against the displayed form", () => {
    expect(matchesProviderConfirmation("PVE Lab", "PVE Lab")).toBe(true);
    expect(matchesProviderConfirmation("PVE Lab", "PVE Lab ")).toBe(false);

    const legacy = "Legacy\r\nProvider";
    expect(matchesProviderConfirmation(legacy, "LegacyProvider")).toBe(false);
    expect(matchesProviderConfirmation(legacy, "Legacy Provider")).toBe(false);
    expect(matchesProviderConfirmation(legacy, "Legacy\\nProvider")).toBe(false);
    expect(matchesProviderConfirmation(legacy, "Legacy\\r\\nProvider")).toBe(true);

    expect(matchesProviderConfirmation("PVE\n", "PVE")).toBe(false);
    expect(matchesProviderConfirmation("PVE\n", "PVE\\n")).toBe(true);

    expect(matchesProviderConfirmation("PVE\\n\nLab", "PVE\\n\\nLab")).toBe(false);
    expect(matchesProviderConfirmation("PVE\\n\nLab", "PVE\\\\n\\nLab")).toBe(true);

    expect(matchesProviderConfirmation("\r\n", "")).toBe(false);
    expect(matchesProviderConfirmation("\r\n", "\\r\\n")).toBe(true);
  });
});
