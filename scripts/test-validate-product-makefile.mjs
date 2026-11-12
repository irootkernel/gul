import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";
import {validateContractCheck, validateProductMakefile} from "./validate-product-makefile.mjs";

const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const current = fs.readFileSync(path.join(sourceRoot, "Makefile"), "utf8");
const contractCheck = fs.readFileSync(path.join(sourceRoot, "contract/check.sh"), "utf8");

assert.doesNotThrow(() => validateProductMakefile(current));
for (const [name, mutate, pattern] of [
  ["app bypasses packaging", source => source.replace('@bash scripts/package-app.sh "$(APP_OUTPUT)"', "@true"), /app recipe drifted/],
  ["test-unit drops packaging safety", source => source.replace("\t@python3 -B scripts/test-package-app.py\n", ""), /packaging safety checks/],
  ["test-unit drops native admission", source => source.replace("\t@python3 -B test/native/test_preflight.py\n", ""), /offline native admission checks/],
  ["test-unit drops native cleanup", source => source.replace("\t@python3 -B test/native/test_cleanup.py\n", ""), /offline native cleanup checks/],
  ["test-unit drops native replay variant", source => source.replace("\t@GOTOOLCHAIN=local go test -race -tags native_gate_b ./internal/gateway -run TestNativeReplay\n", ""), /native replay variant checks/],
  ["test-unit drops release replay isolation", source => source.replace("\t@GOTOOLCHAIN=local go test -race -tags release,native_gate_b ./internal/gateway -run TestNativeReplay\n", ""), /release replay isolation checks/],
  ["test-ui drops push campaign", source => source.replace("\t@python3 -B frontend/browser/verify-push.py\n", ""), /test-ui recipe drifted/],
  ["test-ui drops settings campaign", source => source.replace("\t@python3 -B frontend/browser/verify-settings.py\n", ""), /test-ui recipe drifted/],
  ["default test pulls in UI", source => source.replace("test:\n", "test:\n\t@$(MAKE) --no-print-directory test-ui\n"), /test recipe drifted/],
  ["test-live becomes default", source => source.replace("test-e2e:\n", "test-e2e:\n\t@$(MAKE) --no-print-directory test-live\n"), /test-e2e recipe drifted/],
  ["test-unit drops backup safety", source => source.replace("\t@python3 scripts/test-backup-gul.py\n", ""), /paired backup safety checks/],
  ["test-unit drops backup prerequisites", source => source.replaceAll("\t@./scripts/toolchain-check.sh --backup-only\n", ""), /backup prerequisites/],
  ["generation skips package validation", source => source.replace("\t@node scripts/validate-product-package.mjs\n", ""), /generate-frontend recipe drifted/],
  ["drift check skips the builder", source => source.replace("\t@bun frontend\/scripts\/check-bundle.mjs", "\t@true"), /frontend-check recipe drifted/],
  ["test-unit bypasses the package command", source => source.replace("\t@bun run test", "\t@bun test frontend"), /package-owned frontend test/],
  ["test-unit drops typechecking", source => source.replace("\t@bun run typecheck\n", ""), /retain frontend typechecking/],
  ["test-unit drops the race detector", source => source.replace("go test -race ./...", "go test ./..."), /race-enabled product Go tests/],
  ["test-unit drops release selection", source => source.replace("\t@GOTOOLCHAIN=local go test -race -tags release ./cmd/gul\n", ""), /release command selection checks/],
  ["test-unit drops contract race coverage", source => source.replace("cd contract && GOTOOLCHAIN=local go test -race ./...", "cd contract && GOTOOLCHAIN=local go test ./..."), /race-enabled contract Go tests/],
  ["test-int drops bundle drift", source => source.replace("\t@\$\(MAKE\) --no-print-directory frontend-check\n", ""), /retain the frontend drift gate/],
  ["test-int drops API drift", source => source.replace("\t@\$\(MAKE\) --no-print-directory api-check\n", ""), /retain the Gul API drift gate/],
  ["generation skips accepted errors", source => source.replace("\t@node contract/port/generate-errors.mjs generate\n", ""), /generate-api recipe drifted/],
  ["check skips accepted errors", source => source.replace("\t@node contract/port/generate-errors.mjs check\n", ""), /api-check recipe drifted/],
]) {
  assert.throws(() => validateProductMakefile(mutate(current)), pattern, name);
}

assert.doesNotThrow(() => validateContractCheck(contractCheck));
assert.throws(() => validateContractCheck(contractCheck.replace("go test -race ./...", "go test ./...")), /race-enabled contract Go tests/);

console.log("product Makefile fixtures passed");
