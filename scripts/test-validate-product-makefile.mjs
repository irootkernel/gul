import assert from "node:assert/strict";
import fs from "node:fs";
import {execFileSync} from "node:child_process";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {validateContractCheck, validateProductMakefile} from "./validate-product-makefile.mjs";

const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const current = fs.readFileSync(path.join(sourceRoot, "Makefile"), "utf8");
const contractCheck = fs.readFileSync(path.join(sourceRoot, "contract/check.sh"), "utf8");

assert.doesNotThrow(() => validateProductMakefile(current));
for (const [name, mutate, pattern] of [
  ["app bypasses packaging", source => source.replace('@bash scripts/package-app.sh "$(APP_OUTPUT)" "$(APP_CHANNEL)"', "@true"), /app recipe drifted/],
  ["app drops channel", source => source.replace(' "$(APP_CHANNEL)"', ""), /app recipe drifted/],
  ["test-unit drops packaging safety", source => source.replace("\t@python3 -B scripts/test-package-app.py\n", ""), /packaging safety checks/],
  ["test-unit drops native admission", source => source.replace("\t@python3 -B test/native/test_preflight.py\n", ""), /offline native admission checks/],
  ["test-unit drops native cleanup", source => source.replace("\t@python3 -B test/native/test_cleanup.py\n", ""), /offline native cleanup checks/],
  ["test-unit drops native replay variant", source => source.replace("\t@GOTOOLCHAIN=local go test -race -tags native_gate_b ./internal/gateway -run TestNativeReplay\n", ""), /native replay variant checks/],
  ["test-unit drops release replay isolation", source => source.replace("\t@GOTOOLCHAIN=local go test -race -tags release,native_gate_b ./internal/gateway -run TestNativeReplay\n", ""), /release replay isolation checks/],
  ["test-ui bypasses real e2e", source => source.replace("test-ui:\n\t@$(MAKE) --no-print-directory test-e2e", "test-ui:\n\t@true"), /test-ui recipe drifted/],
  ["test-e2e pulls in load", source => source.replace("test-e2e:\n", "test-e2e:\n\t@python3 -B frontend/browser/verify-v2-load.py\n"), /test-e2e recipe drifted/],
  ["default test duplicates UI", source => source.replace("test:\n", "test:\n\t@$(MAKE) --no-print-directory test-ui\n"), /test recipe drifted/],
  ["test-live becomes default", source => source.replace("test-e2e:\n", "test-e2e:\n\t@$(MAKE) --no-print-directory test-live\n"), /test-e2e recipe drifted/],
  ["test-unit drops backup safety", source => source.replace("\t@python3 scripts/test-backup-gul.py\n", ""), /paired backup safety checks/],
  ["test-unit drops backup prerequisites", source => source.replaceAll("\t@./scripts/toolchain-check.sh --backup-only\n", ""), /backup prerequisites/],
  ["generation skips package validation", source => source.replace("\t@node scripts/validate-product-package.mjs\n", ""), /generate-frontend recipe drifted/],
  ["drift check skips the builder", source => source.replace("\t@bun frontend\/scripts\/check-bundle.mjs", "\t@true"), /frontend-check recipe drifted/],
  ["test-unit bypasses the package command", source => source.replace("\t@bun run test", "\t@bun test frontend"), /package-owned frontend test/],
  ["test-unit drops typechecking", source => source.replace("\t@bun run typecheck\n", ""), /retain frontend typechecking/],
  ["test-unit drops the race detector", source => source.replace("go test -race -timeout=20m ./...", "go test -timeout=20m ./..."), /race-enabled product Go tests/],
  ["test-unit drops release selection", source => source.replace("\t@GOTOOLCHAIN=local go test -race -tags release ./cmd/gul\n", ""), /release command selection checks/],
  ["test-unit drops contract race coverage", source => source.replace("cd contract && GOTOOLCHAIN=local go test -race ./...", "cd contract && GOTOOLCHAIN=local go test ./..."), /race-enabled contract Go tests/],
  ["check drops bundle drift", source => source.replace("\t@\$\(MAKE\) --no-print-directory frontend-check\n", ""), /check recipe drifted/],
  ["check drops API drift", source => source.replace("\t@\$\(MAKE\) --no-print-directory api-check\n", ""), /check recipe drifted/],
  ["generation skips accepted errors", source => source.replace("\t@node contract/port/generate-errors.mjs generate\n", ""), /generate-api recipe drifted/],
  ["check skips accepted errors", source => source.replace("\t@node contract/port/generate-errors.mjs check\n", ""), /api-check recipe drifted/],
]) {
  assert.throws(() => validateProductMakefile(mutate(current)), pattern, name);
}

const excludedOptins = ["GUL_RUN_NATIVE_WAILS_TEST", "GUL_RUN_V2_CAMPAIGN",
  "GUL_E2_DOLGORAE_EXECUTABLE", "GUL_E2_DOLGORAE_ARCHIVE", "GUL_E2_DOLGORAE_SOURCE"];
for (const suffix of ["go test -race -timeout=20m ./...", "$(MAKE) --no-print-directory test-unit"]) {
  const recipe = current.split("\n").find(line => line.endsWith(suffix) && line.trim().startsWith("@env "));
  assert.ok(recipe, "default command must have an explicit child environment");
  const prefix = recipe.trim().slice(1, -suffix.length).trim().split(/\s+/);
  const absent = suffix.startsWith("$(MAKE)") ? [...excludedOptins, "GUL_RUN_INSTALLED_PWA_TEST"] : excludedOptins;
  const probe = "process.stdout.write(JSON.stringify(" + JSON.stringify(absent) + ".map(name => process.env[name] ?? null)))";
  const output = execFileSync(prefix[0], [...prefix.slice(1), process.execPath, "-e", probe], {
    encoding: "utf8", env: {...process.env, ...Object.fromEntries(absent.map(name => [name, "fixture-opt-in"]))},
  });
  assert.deepEqual(JSON.parse(output), absent.map(() => null), "actual default environment must strip opt-ins");
}

assert.doesNotThrow(() => validateContractCheck(contractCheck));
assert.throws(() => validateContractCheck(contractCheck.replace("go test -race ./...", "go test ./...")), /race-enabled contract Go tests/);

console.log("product Makefile fixtures passed");
