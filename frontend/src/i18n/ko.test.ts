import {expect, test} from "bun:test";
import {ConversationKind, DeltaKind, Health, InteractionState, SessionMode, SessionState} from "../../../api/generated/ts/gul/v2/gul_pb";
import {conversationCopy, deltaCopy, healthCopy, ko, modeCopy, shellCopy, stateCopy, cockpitCopy} from "./ko";
import {interactionStateCopy} from "../read-operator";

const approvedNonHangulTokens = new Set([
  "Role",
  "STEP",
  "Podway",
  "podway",
  "Gaori",
  "gaori",
  "Mulgae",
  "mulgae",
  "haepari",
  "haeryong",
  "sorage",
  "sanho",
  "gaebokchi",
  "Gul",
  "v0.2",
]);

function collectStringLeaves(value: unknown, prefix: string, out: [string, string][] = []): [string, string][] {
  if (typeof value === "string") {
    out.push([prefix, value]);
    return out;
  }
  if (value && typeof value === "object") {
    for (const [key, entry] of Object.entries(value)) {
      collectStringLeaves(entry, `${prefix}.${key}`, out);
    }
  }
  return out;
}

for (const [name, values, catalog] of [
  ["mode", SessionMode, modeCopy], ["session", SessionState, stateCopy],
  ["health", Health, healthCopy], ["conversation", ConversationKind, conversationCopy],
  ["delta", DeltaKind, deltaCopy], ["interaction", InteractionState, interactionStateCopy],
] as const) test(name + " catalog covers every generated value with Korean copy", () => {
  const numbers = Object.values(values).filter(value => typeof value === "number");
  expect(Object.keys(catalog).length).toBe(numbers.length);
  for (const value of numbers) {
    const copy = (catalog as Record<number, string>)[value];
    expect(copy).toMatch(/[가-힣]/);
    expect(copy).not.toMatch(/UNSPECIFIED|STATE_|MODE_|ACTION_|HEALTH_/);
  }
});

test("every exported ko and cockpitCopy leaf is non-empty UTF-8 Hangul or approved identifier with zero leaked enum tokens", () => {
  const leaves = [
    ...collectStringLeaves(ko, "ko"),
    ...collectStringLeaves(cockpitCopy, "cockpitCopy"),
  ];
  expect(leaves.length).toBeGreaterThan(0);
  for (const [path, value] of leaves) {
    expect(value.trim().length, `${path} must be non-empty`).toBeGreaterThan(0);
    expect(value, `${path} leaked enum token`).not.toMatch(/UNSPECIFIED|STATE_|MODE_|ACTION_|HEALTH_/);
    const hasHangul = /[가-힣]/.test(value);
    expect(
      hasHangul || approvedNonHangulTokens.has(value),
      `${path}=${JSON.stringify(value)} must contain Hangul or be an approved identifier`,
    ).toBe(true);
  }
});

test("E34-T2 brand, UI version v0.2, and direct tool names are applied", () => {
  expect(shellCopy.brand).toBe("Gul");
  expect(shellCopy.version).toBe("v0.2");
  expect(cockpitCopy.areas.workflows.label).toBe("Podway");
  expect(cockpitCopy.areas.checks.label).toBe("Gaori");
  expect(cockpitCopy.areas.reviews.label).toBe("Mulgae");
});
