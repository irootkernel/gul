import {expect, test} from "bun:test";
import {ConversationKind, DeltaKind, Health, InteractionState, SessionMode, SessionState} from "../../../api/generated/ts/gul/v2/gul_pb";
import {conversationCopy, deltaCopy, healthCopy, ko, modeCopy, shellCopy, stateCopy, cockpitCopy} from "./ko";
import {interactionStateCopy} from "../read-operator";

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

test("action and error copy remains useful Korean text", () => {
  for (const key of ["readError", "writeInvalid", "writeUnknown", "writeConflict", "providerBlocked", "draftSaveError", "operatorStopAndClose", "operatorCloseConsentHint"] as const) {
    expect(ko[key]).toMatch(/[가-힣]/);
    expect(ko[key].length).toBeGreaterThan(3);
  }
});

test("E34-T2 brand, UI version v0.2, and direct tool names are applied", () => {
  expect(shellCopy.brand).toBe("Gul");
  expect(shellCopy.version).toBe("v0.2");
  expect(cockpitCopy.areas.workflows.label).toBe("Podway");
  expect(cockpitCopy.areas.checks.label).toBe("Gaori");
  expect(cockpitCopy.areas.reviews.label).toBe("Mulgae");
});
