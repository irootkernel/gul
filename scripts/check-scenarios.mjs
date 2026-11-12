import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

export const campaignScripts = [
  "frontend/browser/verify-settings.py",
  "frontend/browser/verify-operator.py",
  "frontend/browser/verify-session-management.py",
  "frontend/browser/verify-v2-acceptance.py",
  "frontend/browser/verify-push.py",
];

export function validateScenarios(manifest) {
  if (manifest?.schema !== "gul.e2e-scenarios/v1" || !Array.isArray(manifest.campaigns)) {
    throw new Error("invalid scenario manifest");
  }
  const scripts = manifest.campaigns.map(c => c.script);
  if (JSON.stringify(scripts) !== JSON.stringify(campaignScripts)) {
    throw new Error("campaigns must run the five functional scripts once in order");
  }
  const ids = new Set(), titles = new Set();
  for (const campaign of manifest.campaigns) {
    if (!Array.isArray(campaign.cases) || !campaign.cases.length) throw new Error("campaign has no cases");
    for (const test of campaign.cases) {
      if (!/^S(?:[1-9]|10)$/.test(test.id) || typeof test.title !== "string" || !test.title.startsWith(test.id + ": ")) {
        throw new Error("case title must name its original scenario ID");
      }
      if (titles.has(test.title)) throw new Error("duplicate case title");
      titles.add(test.title);
      ids.add(test.id);
    }
  }
  for (let n = 1; n <= 10; n++) if (!ids.has("S" + n)) throw new Error("missing scenario S" + n);
  return manifest.campaigns;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const campaigns = validateScenarios(JSON.parse(fs.readFileSync(path.join(root, "e2e/scenarios.json"), "utf8")));
  for (const campaign of campaigns) if (!fs.statSync(path.join(root, campaign.script)).isFile()) throw new Error("missing campaign");
  if (process.argv.length > 3 || process.argv[2] && process.argv[2] !== "--json") throw new Error("usage: check-scenarios.mjs [--json]");
  console.log(process.argv[2] === "--json" ? JSON.stringify(campaigns) : "S1..S10 registration checked; behavior requires e2e execution");
}
