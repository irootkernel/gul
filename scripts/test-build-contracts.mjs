import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

const requiredTargets = [
  "app",
  "toolchain-check",
  "generate-frontend",
  "frontend-check",
  "generate-api",
  "api-check",
  "test-prepare",
  "test-unit",
  "test-int",
  "test-deploy-unit",
  "test-deploy-int",
  "test-e2e",
  "test",
  "test-serial",
  "check",
  "test-sot",
  "test-ui",
  "test-library-shell",
  "test-desktop-webview",
];

/** Extracts Make target names from a Makefile source string. */
export function parseMakefileTargets(source) {
  const targets = new Set();
  for (const line of source.split("\n")) {
    const match = line.match(/^([A-Za-z0-9_.-]+)\s*:(?!=)/);
    if (match && match[1] !== ".PHONY") targets.add(match[1]);
  }
  return targets;
}

/**
 * Parses `command: ["make", "<target>", ...]` entries under `commands:` in
 * `.gaori/tester.yaml` without external YAML dependencies.
 */
export function parseGaoriMakeTargets(yamlSource) {
  const mappings = [];
  let inCommands = false;
  let currentEntry = null;
  for (const rawLine of yamlSource.split("\n")) {
    const line = rawLine.replace(/#.*$/, "");
    if (!line.trim()) continue;
    if (/^commands:\s*$/.test(line)) {
      inCommands = true;
      currentEntry = null;
      continue;
    }
    if (inCommands && /^\S/.test(line)) {
      inCommands = false;
      currentEntry = null;
      continue;
    }
    if (!inCommands) continue;
    const entryMatch = line.match(/^  ([A-Za-z0-9_.-]+):\s*$/);
    if (entryMatch) {
      currentEntry = entryMatch[1];
      continue;
    }
    const cmdMatch = line.match(/^\s+command:\s*\[([^\]]*)\]\s*$/);
    if (cmdMatch && currentEntry) {
      const items = [...cmdMatch[1].matchAll(/"([^"]*)"|'([^']*)'|([^,\s]+)/g)]
        .map(m => m[1] ?? m[2] ?? m[3]);
      mappings.push({entry: currentEntry, command: items});
    }
  }
  return mappings;
}

export function validateBuildContracts(makefileSource, gaoriYamlSource) {
  const targets = parseMakefileTargets(makefileSource);
  for (const target of requiredTargets) {
    if (!targets.has(target)) {
      throw new Error(`Makefile is missing required target: ${target}`);
    }
  }
  const mappings = parseGaoriMakeTargets(gaoriYamlSource);
  if (mappings.length === 0) {
    throw new Error(".gaori/tester.yaml defines no commands");
  }
  const gaoriTargets = [];
  for (const {entry, command} of mappings) {
    if (command[0] !== "make" || !command[1]) {
      throw new Error(`.gaori/tester.yaml entry ${entry} must invoke make <target>`);
    }
    const target = command[1];
    if (!targets.has(target)) {
      throw new Error(`.gaori/tester.yaml entry ${entry} maps to missing Makefile target: ${target}`);
    }
    gaoriTargets.push(target);
  }
  return {targets, gaoriTargets};
}

function dryRunTarget(root, target) {
  return execFileSync("make", ["-n", "--no-print-directory", target], {
    cwd: root,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  });
}

export function validateDryRunPlans(plans) {
  const prepare = plans.get("test-prepare") ?? "";
  const unit = plans.get("test-unit") ?? "";
  const integration = plans.get("test-int") ?? "";
  const deployUnit = plans.get("test-deploy-unit") ?? "";
  const deployInt = plans.get("test-deploy-int") ?? "";
  const serial = plans.get("test-serial") ?? "";

  assert.match(prepare, /\bnode scripts\/test-build-contracts\.mjs\b/, "test-prepare must run test-build-contracts.mjs");
  assert.match(prepare, /\bnode scripts\/check-frontend-boundaries\.mjs --enforce-no-spawn-sync\b/, "test-prepare must enforce --enforce-no-spawn-sync");
  assert.match(unit, /^bash scripts\/test-run-hermetic-go-test\.sh$/m, "test-unit must run test-run-hermetic-go-test.sh");
  assert.match(
    unit,
    /^bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=10m -skip '\^TestDeploy\(Unit\|Int\)_' \$\(bash scripts\/go-test-tiers\.sh unit\)$/m,
    "test-unit must wrap tiered unit go test in bash scripts/run-hermetic-go-test.sh",
  );
  assert.match(
    unit,
    /^bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=5m -tags release -skip '\^TestDeploy\(Unit\|Int\)_' \.\/cmd\/gul$/m,
    "test-unit must wrap go test -race -tags release ./cmd/gul in bash scripts/run-hermetic-go-test.sh",
  );
  assert.match(
    integration,
    /^bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=15m -skip '\^TestDeploy\(Unit\|Int\)_' \$\(bash scripts\/go-test-tiers\.sh int\)$/m,
    "test-int must wrap tiered int go test in bash scripts/run-hermetic-go-test.sh",
  );
  assert.match(
    deployUnit,
    /^GUL_TEST_DEPLOY=1 bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=15m -count=1 -run '\^TestDeployUnit_' \$\(bash scripts\/go-test-tiers\.sh deploy-unit\)$/m,
    "test-deploy-unit must wrap TestDeployUnit_ go test in bash scripts/run-hermetic-go-test.sh",
  );
  assert.match(
    deployInt,
    /^GUL_TEST_DEPLOY=1 GUL_REQUIRE_APFS_ANCHOR_TEST=1 bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=25m -count=1 -run '\^TestDeployInt_' \$\(bash scripts\/go-test-tiers\.sh deploy-int\)$/m,
    "test-deploy-int must wrap TestDeployInt_ go test in bash scripts/run-hermetic-go-test.sh",
  );
  for (const stage of ["test-prepare", "test-unit", "test-int", "test-e2e", "test-library-shell", "test-desktop-webview"]) {
    assert.match(serial, new RegExp(`\\b${stage}\\b`), `test-serial must invoke ${stage}`);
  }
  assert.doesNotMatch(prepare, /validate-product-makefile\.mjs/);
  assert.doesNotMatch(unit, /validate-product-makefile\.mjs/);
}

function runSelfChecks() {
  assert.throws(
    () => validateBuildContracts("all:\n\t@true\n", "version: 2\ncommands:\n  test:\n    command: [\"make\", \"test\"]\n"),
    /missing required target/,
  );
  const minimalMakefile = requiredTargets.map(t => `${t}:\n\t@true\n`).join("\n");
  assert.throws(
    () => validateBuildContracts(minimalMakefile, "version: 2\ncommands:\n  bogus:\n    command: [\"make\", \"does-not-exist\"]\n"),
    /missing Makefile target: does-not-exist/,
  );
  assert.throws(
    () => validateBuildContracts(minimalMakefile, "version: 2\ncommands:\n  nonmake:\n    command: [\"echo\", \"hi\"]\n"),
    /must invoke make/,
  );

  const validPlans = new Map([
    ["test-prepare", "node scripts/test-build-contracts.mjs\nnode scripts/check-frontend-boundaries.mjs --enforce-no-spawn-sync\n"],
    ["test-unit", [
      "bash scripts/test-run-hermetic-go-test.sh",
      "bash scripts/run-hermetic-go-test.sh go test -race -timeout=10m -skip '^TestDeploy(Unit|Int)_' $(bash scripts/go-test-tiers.sh unit)",
      "bash scripts/run-hermetic-go-test.sh go test -race -timeout=5m -tags release -skip '^TestDeploy(Unit|Int)_' ./cmd/gul",
    ].join("\n")],
    ["test-int", "bash scripts/run-hermetic-go-test.sh go test -race -timeout=15m -skip '^TestDeploy(Unit|Int)_' $(bash scripts/go-test-tiers.sh int)\n"],
    ["test-deploy-unit", "GUL_TEST_DEPLOY=1 bash scripts/run-hermetic-go-test.sh go test -race -timeout=15m -count=1 -run '^TestDeployUnit_' $(bash scripts/go-test-tiers.sh deploy-unit)\n"],
    ["test-deploy-int", "GUL_TEST_DEPLOY=1 GUL_REQUIRE_APFS_ANCHOR_TEST=1 bash scripts/run-hermetic-go-test.sh go test -race -timeout=25m -count=1 -run '^TestDeployInt_' $(bash scripts/go-test-tiers.sh deploy-int)\n"],
    ["test-serial", "test-prepare\ntest-unit\ntest-int\ntest-e2e\ntest-library-shell\ntest-desktop-webview\n"],
  ]);
  assert.doesNotThrow(() => validateDryRunPlans(validPlans));
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-unit", validPlans.get("test-unit").replace(
        "bash scripts/run-hermetic-go-test.sh go test -race -timeout=10m",
        "go test -race -timeout=10m",
      )],
    ])),
    /wrap tiered unit go test in bash scripts\/run-hermetic-go-test\.sh/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-int", validPlans.get("test-int").replace(
        "bash scripts/run-hermetic-go-test.sh go test",
        "go test",
      )],
    ])),
    /wrap tiered int go test in bash scripts\/run-hermetic-go-test\.sh/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-deploy-unit", validPlans.get("test-deploy-unit").replace(
        "bash scripts/run-hermetic-go-test.sh go test",
        "go test",
      )],
    ])),
    /wrap TestDeployUnit_ go test in bash scripts\/run-hermetic-go-test\.sh/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-deploy-int", validPlans.get("test-deploy-int").replace(
        "bash scripts/run-hermetic-go-test.sh go test",
        "go test",
      )],
    ])),
    /wrap TestDeployInt_ go test in bash scripts\/run-hermetic-go-test\.sh/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-serial", "test-prepare\ntest-unit\n"],
    ])),
    /test-serial must invoke test-int/,
  );
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  runSelfChecks();
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  const makefile = fs.readFileSync(path.join(root, "Makefile"), "utf8");
  const gaoriYaml = fs.readFileSync(path.join(root, ".gaori", "tester.yaml"), "utf8");
  const {gaoriTargets} = validateBuildContracts(makefile, gaoriYaml);

  const uniqueDryRun = [...new Set([...requiredTargets, ...gaoriTargets])];
  const plans = new Map();
  for (const target of uniqueDryRun) {
    plans.set(target, dryRunTarget(root, target));
  }

  validateDryRunPlans(plans);

  console.log(`build contract checks passed (${uniqueDryRun.length} targets dry-run verified, ${gaoriTargets.length} Gaori mappings checked)`);
}
