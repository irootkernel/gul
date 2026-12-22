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
  "test-e2e-system",
  "test-e2e-ui",
  "test-e2e",
  "test",
  "test-deploy-unit",
  "test-deploy-int",
  "test-deploy-e2e-system",
  "test-deploy-e2e-ui",
  "test-deploy-e2e",
  "test-deploy",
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
 * Parses `command: ["make", "<target>", ...]` and `timeout_sec:` entries under
 * `commands:` in `.gaori/tester.yaml` without external YAML dependencies.
 */
export function parseGaoriCommands(yamlSource) {
  const entries = [];
  let inCommands = false;
  let current = null;
  for (const rawLine of yamlSource.split("\n")) {
    const line = rawLine.replace(/#.*$/, "");
    if (!line.trim()) continue;
    if (/^commands:\s*$/.test(line)) {
      inCommands = true;
      current = null;
      continue;
    }
    if (inCommands && /^\S/.test(line)) {
      inCommands = false;
      current = null;
      continue;
    }
    if (!inCommands) continue;
    const entryMatch = line.match(/^  ([A-Za-z0-9_.-]+):\s*$/);
    if (entryMatch) {
      current = {entry: entryMatch[1], command: [], timeoutSec: null};
      entries.push(current);
      continue;
    }
    if (!current) continue;
    const cmdMatch = line.match(/^\s+command:\s*\[([^\]]*)\]\s*$/);
    if (cmdMatch) {
      current.command = [...cmdMatch[1].matchAll(/"([^"]*)"|'([^']*)'|([^,\s]+)/g)]
        .map(m => m[1] ?? m[2] ?? m[3]);
      continue;
    }
    const timeoutMatch = line.match(/^\s+timeout_sec:\s*(\d+)\s*$/);
    if (timeoutMatch) {
      current.timeoutSec = Number(timeoutMatch[1]);
    }
  }
  return entries;
}

export function parseGaoriMakeTargets(yamlSource) {
  return parseGaoriCommands(yamlSource).map(({entry, command}) => ({entry, command}));
}

export function validateGaoriTimeouts(commands) {
  const byEntry = new Map(commands.map(item => [item.entry, item.timeoutSec]));
  const hierarchies = [
    ["test-e2e", ["test-e2e-system", "test-e2e-ui"]],
    ["test", ["test-prepare", "test-unit", "test-int", "test-e2e"]],
    ["test-deploy-e2e", ["test-deploy-e2e-system", "test-deploy-e2e-ui"]],
    ["test-deploy", ["test-deploy-unit", "test-deploy-int", "test-deploy-e2e"]],
  ];
  for (const [parent, children] of hierarchies) {
    const parentTimeout = byEntry.get(parent);
    if (typeof parentTimeout !== "number" || !Number.isFinite(parentTimeout)) {
      throw new Error(`.gaori/tester.yaml entry ${parent} is missing numeric timeout_sec`);
    }
    let childSum = 0;
    for (const child of children) {
      const childTimeout = byEntry.get(child);
      if (typeof childTimeout !== "number" || !Number.isFinite(childTimeout)) {
        throw new Error(`.gaori/tester.yaml entry ${child} is missing numeric timeout_sec`);
      }
      childSum += childTimeout;
    }
    if (parentTimeout < childSum) {
      throw new Error(`.gaori/tester.yaml entry ${parent} timeout_sec (${parentTimeout}) must be >= sum of children (${childSum})`);
    }
  }
}

export function validateBuildContracts(makefileSource, gaoriYamlSource) {
  const targets = parseMakefileTargets(makefileSource);
  for (const target of requiredTargets) {
    if (!targets.has(target)) {
      throw new Error(`Makefile is missing required target: ${target}`);
    }
  }
  const commands = parseGaoriCommands(gaoriYamlSource);
  if (commands.length === 0) {
    throw new Error(".gaori/tester.yaml defines no commands");
  }
  const gaoriTargets = [];
  for (const {entry, command} of commands) {
    if (command[0] !== "make" || !command[1]) {
      throw new Error(`.gaori/tester.yaml entry ${entry} must invoke make <target>`);
    }
    const target = command[1];
    if (target !== entry) {
      throw new Error(`.gaori/tester.yaml entry ${entry} must invoke make ${entry}, got make ${target}`);
    }
    if (!targets.has(target)) {
      throw new Error(`.gaori/tester.yaml entry ${entry} maps to missing Makefile target: ${target}`);
    }
    gaoriTargets.push(target);
  }
  validateGaoriTimeouts(commands);
  return {targets, gaoriTargets, commands};
}

function dryRunTarget(root, target) {
  return execFileSync("make", ["-n", "--no-print-directory", target], {
    cwd: root,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  });
}

function countMatches(text, pattern) {
  return [...text.matchAll(pattern)].length;
}

export function validateDryRunPlans(plans) {
  const prepare = plans.get("test-prepare") ?? "";
  const unit = plans.get("test-unit") ?? "";
  const integration = plans.get("test-int") ?? "";
  const e2eSystem = plans.get("test-e2e-system") ?? "";
  const e2eUI = plans.get("test-e2e-ui") ?? "";
  const e2e = plans.get("test-e2e") ?? "";
  const test = plans.get("test") ?? "";
  const deployUnit = plans.get("test-deploy-unit") ?? "";
  const deployInt = plans.get("test-deploy-int") ?? "";
  const deployE2eSystem = plans.get("test-deploy-e2e-system") ?? "";
  const deployE2eUI = plans.get("test-deploy-e2e-ui") ?? "";
  const deployE2e = plans.get("test-deploy-e2e") ?? "";
  const deploy = plans.get("test-deploy") ?? "";
  const serial = plans.get("test-serial") ?? "";

  assert.equal(
    countMatches(prepare, /scripts\/toolchain-check\.sh\b/g),
    1,
    "test-prepare must run toolchain-check.sh exactly once",
  );
  assert.doesNotMatch(
    prepare,
    /scripts\/toolchain-check\.sh\s+--(?:backup|manifest|go|bun|api)-only\b/,
    "test-prepare must run full toolchain-check.sh without --*-only flags",
  );
  assert.doesNotMatch(prepare, /\bgo mod download\b/, "test-prepare must not run unconditional go mod download");
  assert.doesNotMatch(prepare, /^(?:env\s+\S+\s+)?bun install\b/m, "test-prepare must not run unconditional bun install");
  assert.match(prepare, /\bscripts\/check-go\.sh\b/, "test-prepare must run check-go.sh");
  assert.match(prepare, /\bnode scripts\/test-build-contracts\.mjs\b/, "test-prepare must run test-build-contracts.mjs");
  assert.match(prepare, /\bnode scripts\/check-frontend-boundaries\.mjs --enforce-no-spawn-sync\b/, "test-prepare must enforce --enforce-no-spawn-sync");
  assert.match(prepare, /\bscripts\/check-sot\.sh\b/, "test-prepare must run check-sot.sh");
  assert.match(prepare, /\bnode scripts\/test-sot\.mjs\b/, "test-prepare must run test-sot.mjs");
  assert.match(prepare, /\bnode scripts\/check-scenarios\.mjs\b/, "test-prepare must run check-scenarios.mjs");
  assert.match(prepare, /\bnode api\/scripts\/api-command\.mjs check\b/, "test-prepare must run api-command.mjs check");
  assert.match(prepare, /\bbun run typecheck\b/, "test-prepare must run bun run typecheck");
  assert.match(prepare, /\bbun frontend\/scripts\/check-bundle\.mjs\b/, "test-prepare must run check-bundle.mjs");
  assert.match(prepare, /\bgo test\b[^\n]*-timeout=\d+[smh]\b[^\n]*\.\/internal\/archtest\b/, "test-prepare must run ./internal/archtest with explicit -timeout");

  assert.doesNotMatch(unit, /scripts\/toolchain-check\.sh\b/, "test-unit must not re-run toolchain-check.sh");
  assert.doesNotMatch(unit, /test-validate-product-go-manifest\.mjs/, "test-unit must not re-run test-validate-product-go-manifest.mjs");
  assert.doesNotMatch(unit, /test-validate-product-package\.mjs/, "test-unit must not re-run test-validate-product-package.mjs");
  assert.doesNotMatch(unit, /test-validate-frontend-config\.mjs/, "test-unit must not re-run test-validate-frontend-config.mjs");
  assert.doesNotMatch(unit, /\bbun run typecheck\b/, "test-unit must not re-run bun run typecheck");
  assert.match(unit, /\bpython3 -B e2e\/test_run\.py\b/, "test-unit must run e2e/test_run.py");
  assert.match(unit, /\bpython3 scripts\/test-backup-gul\.py --mode routine\b/, "test-unit must run test-backup-gul.py --mode routine");
  assert.match(unit, /\bpython3 -B scripts\/test-package-app\.py\b/, "test-unit must run test-package-app.py");
  assert.match(unit, /\bpython3 -B frontend\/browser\/test_harness_artifacts\.py\b/, "test-unit must run frontend/browser/test_harness_artifacts.py");
  assert.match(unit, /^bash scripts\/test-run-hermetic-go-test\.sh$/m, "test-unit must run test-run-hermetic-go-test.sh");
  assert.match(unit, /\bbun run test\b/, "test-unit must run bun run test");
  assert.match(
    unit,
    /^(?:bash scripts\/with-test-go\.sh )?bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=10m -skip '\^TestDeploy\(Unit\|Int\)_' \$\(bash scripts\/go-test-tiers\.sh unit\)$/m,
    "test-unit must wrap tiered unit go test in bash scripts/run-hermetic-go-test.sh",
  );
  assert.match(
    unit,
    /^(?:bash scripts\/with-test-go\.sh )?bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=5m -tags release -skip '\^TestDeploy\(Unit\|Int\)_' \.\/cmd\/gul$/m,
    "test-unit must wrap go test -race -tags release ./cmd/gul in bash scripts/run-hermetic-go-test.sh",
  );

  assert.doesNotMatch(integration, /scripts\/toolchain-check\.sh\b/, "test-int must not re-run toolchain-check.sh");
  assert.match(
    integration,
    /^(?:bash scripts\/with-test-go\.sh )?bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=15m -skip '\^TestDeploy\(Unit\|Int\)_' \$\(bash scripts\/go-test-tiers\.sh int\)$/m,
    "test-int must wrap tiered int go test in bash scripts/run-hermetic-go-test.sh",
  );

  assert.doesNotMatch(deployUnit, /scripts\/toolchain-check\.sh\b/, "test-deploy-unit must not re-run toolchain-check.sh");
  assert.doesNotMatch(deployInt, /scripts\/toolchain-check\.sh\b/, "test-deploy-int must not re-run toolchain-check.sh");
  assert.match(deployUnit, /\bscripts\/test-toolchain-check\.sh --mode deploy\b/, "test-deploy-unit must run test-toolchain-check.sh --mode deploy");
  assert.match(deployUnit, /\bpython3 scripts\/test-backup-gul\.py --mode deploy\b/, "test-deploy-unit must run test-backup-gul.py --mode deploy");
  assert.match(
    deployUnit,
    /^GUL_TEST_DEPLOY=1 (?:bash scripts\/with-test-go\.sh )?bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=15m -count=1 -run '\^TestDeployUnit_' \$\(bash scripts\/go-test-tiers\.sh deploy-unit\)$/m,
    "test-deploy-unit must wrap TestDeployUnit_ go test in bash scripts/run-hermetic-go-test.sh",
  );
  assert.match(
    deployInt,
    /^GUL_TEST_DEPLOY=1 GUL_REQUIRE_APFS_ANCHOR_TEST=1 (?:bash scripts\/with-test-go\.sh )?bash scripts\/run-hermetic-go-test\.sh go test -race -timeout=25m -count=1 -run '\^TestDeployInt_' \$\(bash scripts\/go-test-tiers\.sh deploy-int\)$/m,
    "test-deploy-int must wrap TestDeployInt_ go test in bash scripts/run-hermetic-go-test.sh",
  );

  assert.match(e2eSystem, /go test\b[^\n]*-timeout=\d+[smh]\b[^\n]*\/internal\/desktop\b/, "test-e2e-system must run native desktop go test with explicit -timeout");
  assert.match(e2eSystem, /scripts\/verify-cli-smoke\.py/, "test-e2e-system must run verify-cli-smoke.py");
  assert.match(e2eUI, /\be2e\/run\.py\b/, "test-e2e-ui must run e2e/run.py");
  assert.match(e2eUI, /verify-library-shell\.py --mode routine/, "test-e2e-ui must run verify-library-shell.py --mode routine");
  assert.match(e2eUI, /GUL_E2E_BIN_DIR=/, "test-e2e-ui must pass GUL_E2E_BIN_DIR");
  assert.match(e2e, /\btest-e2e-system\b/, "test-e2e must invoke test-e2e-system");
  assert.match(e2e, /\btest-e2e-ui\b/, "test-e2e must invoke test-e2e-ui");

  const standaloneAliases = ["check", "test-sot", "test-ui", "test-library-shell", "test-desktop-webview", "test-serial"];
  const token = name => `(?<![A-Za-z0-9_-])${name}(?![A-Za-z0-9_-])`;
  const routineStages = ["test-prepare", "test-unit", "test-int", "test-e2e"];
  const deployStages = ["test-deploy-unit", "test-deploy-int", "test-deploy-e2e"];
  for (const stage of routineStages) {
    assert.equal(
      countMatches(test, new RegExp(`^.*\\bmake\\b[^\\n]*${token(stage)}.*$`, "gm")),
      1,
      `test must invoke ${stage} exactly once on its own recipe line`,
    );
  }
  for (const line of test.split("\n")) {
    if (!/\bmake\b/.test(line)) continue;
    const matched = routineStages.filter(stage => new RegExp(token(stage)).test(line));
    assert.ok(matched.length <= 1, `test must not combine multiple stages on one recipe line: ${line}`);
  }
  for (const alias of standaloneAliases) {
    assert.doesNotMatch(test, new RegExp(`\\bmake\\b[^\\n]*${token(alias)}`), `test must not invoke standalone alias ${alias}`);
  }
  assert.equal(countMatches(test, /scripts\/toolchain-check\.sh\b/g), 1, "test must run toolchain-check.sh exactly once");
  assert.doesNotMatch(test, new RegExp(token("test-library-shell")), "test must not re-invoke test-library-shell");
  assert.doesNotMatch(test, new RegExp(token("test-desktop-webview")), "test must not re-invoke test-desktop-webview");

  assert.match(deployE2eSystem, /APP_CHANNEL=candidate/, "test-deploy-e2e-system must package candidate app");
  assert.match(deployE2eSystem, /verify-cli-smoke\.py\b.*--verify-release/, "test-deploy-e2e-system must run verify-cli-smoke.py --verify-release");
  assert.match(deployE2eSystem, /TestBranchBWKWebViewLiveHaeryong/, "test-deploy-e2e-system must retain conditional K10 WKWebView check");
  assert.match(deployE2eUI, /verify-library-shell\.py --mode deploy/, "test-deploy-e2e-ui must run verify-library-shell.py --mode deploy");
  assert.match(deployE2eUI, /verify-correlation\.py/, "test-deploy-e2e-ui must run verify-correlation.py");
  assert.match(deployE2e, new RegExp(token("test-deploy-e2e-system")), "test-deploy-e2e must invoke test-deploy-e2e-system");
  assert.match(deployE2e, new RegExp(token("test-deploy-e2e-ui")), "test-deploy-e2e must invoke test-deploy-e2e-ui");
  for (const stage of deployStages) {
    assert.equal(
      countMatches(deploy, new RegExp(`^.*\\bmake\\b[^\\n]*${token(stage)}.*$`, "gm")),
      1,
      `test-deploy must invoke ${stage} exactly once on its own recipe line`,
    );
  }
  for (const line of deploy.split("\n")) {
    if (!/\bmake\b/.test(line)) continue;
    const matched = deployStages.filter(stage => new RegExp(token(stage)).test(line));
    assert.ok(matched.length <= 1, `test-deploy must not combine multiple stages on one recipe line: ${line}`);
  }
  for (const forbidden of ["test-prepare", "test-unit", "test-int", "test-e2e", ...standaloneAliases]) {
    assert.doesNotMatch(deploy, new RegExp(`\\bmake\\b[^\\n]*${token(forbidden)}`), `test-deploy must not invoke ${forbidden}`);
  }
  assert.doesNotMatch(deploy, /scripts\/toolchain-check\.sh\b/, "test-deploy must not run duplicate toolchain-check.sh calls");

  for (const stage of ["test-prepare", "test-unit", "test-int", "test-e2e"]) {
    assert.match(serial, new RegExp(`\\b${stage}\\b`), `test-serial must invoke ${stage}`);
  }
  assert.doesNotMatch(serial, /\bmake\b[^\n]*\b(check|test-sot)\b/, "test-serial must not invoke check or test-sot");
  assert.doesNotMatch(serial, /\btest-library-shell\b/, "test-serial must not re-invoke test-library-shell");
  assert.doesNotMatch(serial, /\btest-desktop-webview\b/, "test-serial must not re-invoke test-desktop-webview");
  assert.doesNotMatch(prepare, /validate-product-makefile\.mjs/);
  assert.doesNotMatch(unit, /validate-product-makefile\.mjs/);
}

function runSelfChecks() {
  const validGaori = [
    "version: 2",
    "commands:",
    "  test-prepare:",
    '    command: ["make", "test-prepare"]',
    "    timeout_sec: 100",
    "  test-unit:",
    '    command: ["make", "test-unit"]',
    "    timeout_sec: 100",
    "  test-int:",
    '    command: ["make", "test-int"]',
    "    timeout_sec: 100",
    "  test-e2e-system:",
    '    command: ["make", "test-e2e-system"]',
    "    timeout_sec: 100",
    "  test-e2e-ui:",
    '    command: ["make", "test-e2e-ui"]',
    "    timeout_sec: 100",
    "  test-e2e:",
    '    command: ["make", "test-e2e"]',
    "    timeout_sec: 200",
    "  test:",
    '    command: ["make", "test"]',
    "    timeout_sec: 500",
    "  test-deploy-unit:",
    '    command: ["make", "test-deploy-unit"]',
    "    timeout_sec: 100",
    "  test-deploy-int:",
    '    command: ["make", "test-deploy-int"]',
    "    timeout_sec: 100",
    "  test-deploy-e2e-system:",
    '    command: ["make", "test-deploy-e2e-system"]',
    "    timeout_sec: 100",
    "  test-deploy-e2e-ui:",
    '    command: ["make", "test-deploy-e2e-ui"]',
    "    timeout_sec: 100",
    "  test-deploy-e2e:",
    '    command: ["make", "test-deploy-e2e"]',
    "    timeout_sec: 200",
    "  test-deploy:",
    '    command: ["make", "test-deploy"]',
    "    timeout_sec: 400",
  ].join("\n");
  assert.throws(
    () => validateBuildContracts("all:\n\t@true\n", "version: 2\ncommands:\n  test:\n    command: [\"make\", \"test\"]\n"),
    /missing required target/,
  );
  const minimalMakefile = requiredTargets.map(t => `${t}:\n\t@true\n`).join("\n");
  assert.throws(
    () => validateBuildContracts(minimalMakefile, "version: 2\ncommands:\n  bogus:\n    command: [\"make\", \"does-not-exist\"]\n"),
    /must invoke make bogus, got make does-not-exist/,
  );
  assert.throws(
    () => validateBuildContracts(minimalMakefile, "version: 2\ncommands:\n  does-not-exist:\n    command: [\"make\", \"does-not-exist\"]\n"),
    /missing Makefile target: does-not-exist/,
  );
  assert.throws(
    () => validateBuildContracts(minimalMakefile, "version: 2\ncommands:\n  nonmake:\n    command: [\"echo\", \"hi\"]\n"),
    /must invoke make/,
  );
  assert.doesNotThrow(() => validateBuildContracts(minimalMakefile, validGaori));
  assert.throws(
    () => validateBuildContracts(minimalMakefile, validGaori.replace("timeout_sec: 500", "timeout_sec: 499")),
    /test timeout_sec \(499\) must be >= sum of children \(500\)/,
  );
  assert.throws(
    () => validateBuildContracts(minimalMakefile, validGaori.replace("timeout_sec: 400", "timeout_sec: 399")),
    /test-deploy timeout_sec \(399\) must be >= sum of children \(400\)/,
  );

  const validPlans = new Map([
    ["test-prepare", [
      "bash scripts/with-test-go.sh ./scripts/toolchain-check.sh",
      'test -d node_modules || { echo "missing node_modules; run bun install --frozen-lockfile --ignore-scripts" >&2; exit 1; }',
      "bash scripts/with-test-go.sh bash scripts/check-go.sh",
      "node scripts/test-build-contracts.mjs",
      "node scripts/check-frontend-boundaries.mjs --enforce-no-spawn-sync",
      "bash scripts/check-sot.sh",
      "node scripts/test-sot.mjs",
      "node scripts/check-scenarios.mjs",
      "bash scripts/with-test-go.sh node api/scripts/api-command.mjs check",
      "bun run typecheck",
      "bun frontend/scripts/check-bundle.mjs",
      "bash scripts/with-test-go.sh env GOTOOLCHAIN=local go test -timeout=5m ./internal/archtest",
    ].join("\n")],
    ["test-unit", [
      "python3 -B e2e/test_run.py",
      "python3 scripts/test-backup-gul.py --mode routine",
      "python3 -B scripts/test-package-app.py",
      "python3 -B frontend/browser/test_harness_artifacts.py",
      "bash scripts/test-run-hermetic-go-test.sh",
      "bun run test",
      "bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=10m -skip '^TestDeploy(Unit|Int)_' $(bash scripts/go-test-tiers.sh unit)",
      "bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=5m -tags release -skip '^TestDeploy(Unit|Int)_' ./cmd/gul",
    ].join("\n")],
    ["test-int", "bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=15m -skip '^TestDeploy(Unit|Int)_' $(bash scripts/go-test-tiers.sh int)\n"],
    ["test-e2e-system", "go test -race -timeout=10m -tags gul_test_probe ./internal/desktop\npython3 -B scripts/verify-cli-smoke.py\n"],
    ["test-e2e-ui", "GUL_E2E_BIN_DIR=\"$bin\" python3 -B e2e/run.py\nGUL_E2E_BIN_DIR=\"$bin\" python3 -B frontend/browser/verify-library-shell.py --mode routine\n"],
    ["test-e2e", "test-e2e-system\ntest-e2e-ui\n"],
    ["test", [
      "make --no-print-directory test-prepare",
      "bash scripts/with-test-go.sh ./scripts/toolchain-check.sh",
      "make --no-print-directory test-unit",
      "make --no-print-directory test-int",
      "make --no-print-directory test-e2e",
    ].join("\n")],
    ["test-deploy-unit", "bash scripts/with-test-go.sh ./scripts/test-toolchain-check.sh --mode deploy\npython3 scripts/test-backup-gul.py --mode deploy\nGUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=15m -count=1 -run '^TestDeployUnit_' $(bash scripts/go-test-tiers.sh deploy-unit)\n"],
    ["test-deploy-int", "GUL_TEST_DEPLOY=1 GUL_REQUIRE_APFS_ANCHOR_TEST=1 bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=25m -count=1 -run '^TestDeployInt_' $(bash scripts/go-test-tiers.sh deploy-int)\n"],
    ["test-deploy-e2e-system", "make app APP_OUTPUT=/tmp/x APP_CHANNEL=candidate\npython3 -B scripts/verify-cli-smoke.py --verify-release\nTestBranchBWKWebViewLiveHaeryong\n"],
    ["test-deploy-e2e-ui", "verify-library-shell.py --mode deploy\nverify-correlation.py\n"],
    ["test-deploy-e2e", "test-deploy-e2e-system\ntest-deploy-e2e-ui\n"],
    ["test-deploy", [
      "make --no-print-directory test-deploy-unit",
      "make --no-print-directory test-deploy-int",
      "make --no-print-directory test-deploy-e2e",
    ].join("\n")],
    ["test-serial", "test-prepare\ntest-unit\ntest-int\ntest-e2e\n"],
  ]);
  assert.doesNotThrow(() => validateDryRunPlans(validPlans));
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-prepare", validPlans.get("test-prepare") + "\nbash scripts/with-test-go.sh ./scripts/toolchain-check.sh --go-only\n"],
    ])),
    /toolchain-check\.sh exactly once/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-prepare", validPlans.get("test-prepare") + "\ngot=1\nbun install --frozen-lockfile --ignore-scripts\n"],
    ])),
    /unconditional bun install/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-unit", validPlans.get("test-unit") + "\nbun run typecheck\n"],
    ])),
    /test-unit must not re-run bun run typecheck/,
  );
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
      ["test", validPlans.get("test") + "\nmake --no-print-directory check\n"],
    ])),
    /test must not invoke standalone alias check/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test", validPlans.get("test") + "\nmake --no-print-directory test-int\n"],
    ])),
    /test must invoke test-int exactly once/,
  );
  assert.throws(
    () => validateDryRunPlans(new Map([
      ...validPlans,
      ["test-deploy", validPlans.get("test-deploy") + "\nmake --no-print-directory test-unit\n"],
    ])),
    /test-deploy must not invoke test-unit/,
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
  assert.equal(gaoriTargets.length, 14, ".gaori/tester.yaml must define exactly 14 commands");

  const uniqueDryRun = [...new Set([...requiredTargets, ...gaoriTargets])];
  const plans = new Map();
  for (const target of uniqueDryRun) {
    plans.set(target, dryRunTarget(root, target));
  }

  validateDryRunPlans(plans);

  console.log(`build contract checks passed (${uniqueDryRun.length} targets dry-run verified, ${gaoriTargets.length} Gaori mappings checked)`);
}
