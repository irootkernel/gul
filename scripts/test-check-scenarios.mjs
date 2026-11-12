import assert from "node:assert/strict";
import fs from "node:fs";
import {validateScenarios} from "./check-scenarios.mjs";

const original = JSON.parse(fs.readFileSync(new URL("../e2e/scenarios.json", import.meta.url), "utf8"));
assert.equal(validateScenarios(original).length, 5);
const changed = change => {const copy = structuredClone(original); change(copy); return copy;};
assert.throws(() => validateScenarios(changed(m => m.campaigns.pop())), /five functional/);
assert.throws(() => validateScenarios(changed(m => m.campaigns.push(m.campaigns[0]))), /five functional/);
assert.throws(() => validateScenarios(changed(m => {m.campaigns[0].script = "test/native/live.py";})), /five functional/);
assert.throws(() => validateScenarios(changed(m => {m.campaigns[3].cases = m.campaigns[3].cases.filter(c => c.id !== "S9");})), /missing scenario S9/);
assert.throws(() => validateScenarios(changed(m => {m.campaigns[0].cases[0].title = "First run";})), /original scenario ID/);
assert.throws(() => validateScenarios(changed(m => m.campaigns[0].cases.push(m.campaigns[0].cases[0]))), /duplicate case/);
console.log("scenario admission fixtures passed");
