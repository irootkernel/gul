import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

const expectedRecipes = {
  "app": ['@bash scripts/package-app.sh "$(APP_OUTPUT)"'],
  "test-ui": [
    "@./scripts/toolchain-check.sh --go-only",
    "@$(MAKE) --no-print-directory frontend-check",
    "@python3 -B frontend/browser/verify-settings.py",
    "@python3 -B frontend/browser/verify-operator.py",
    "@python3 -B frontend/browser/verify-session-management.py",
    "@python3 -B frontend/browser/verify-v2-acceptance.py",
    "@python3 -B frontend/browser/verify-push.py",
  ],
  "test-live": ["@python3 -B test/native/live.py"],
  "test-live-m2": ["@python3 -B test/native/m2_live.py"],
  "test": [
    "@$(MAKE) --no-print-directory test-prepare",
    "@$(MAKE) --no-print-directory test-unit",
    "@$(MAKE) --no-print-directory test-int",
    "@$(MAKE) --no-print-directory test-e2e",
  ],
  "test-e2e": ["@./scripts/test-toolchain-check.sh"],
  "generate-frontend": [
    "@./scripts/toolchain-check.sh --bun-only",
    "@bun install --frozen-lockfile --ignore-scripts",
    "@node scripts/validate-product-package.mjs",
    "@bun frontend/scripts/build.mjs",
  ],
  "frontend-check": [
    "@./scripts/toolchain-check.sh --bun-only",
    "@bun install --frozen-lockfile --ignore-scripts",
    "@node scripts/validate-product-package.mjs",
    "@bun frontend/scripts/check-bundle.mjs",
  ],
  "generate-api": [
    "@./scripts/toolchain-check.sh --api-only",
    "@cd contract && bun install --frozen-lockfile --ignore-scripts",
    "@node api/scripts/api-command.mjs generate",
    "@node contract/port/generate-errors.mjs generate",
  ],
  "api-check": [
    "@./scripts/toolchain-check.sh --api-only",
    "@cd contract && bun install --frozen-lockfile --ignore-scripts",
    "@node api/scripts/api-command.mjs check",
    "@node contract/port/generate-errors.mjs check",
  ],
};

export function validateProductMakefile(source) {
  for (const [target, expected] of Object.entries(expectedRecipes)) {
    const recipe = readRecipe(source, target);
    if (JSON.stringify(recipe) !== JSON.stringify(expected)) {
      throw new Error(`${target} recipe drifted`);
    }
  }
  const testUnit = readRecipe(source, "test-unit");
  if (!testUnit.includes("@python3 -B test/native/test_preflight.py")) throw new Error("test-unit must retain offline native admission checks");
  if (!testUnit.includes("@python3 -B test/native/test_cleanup.py")) throw new Error("test-unit must retain offline native cleanup checks");
  if (!testUnit.includes("@GOTOOLCHAIN=local go test -race -tags native_gate_b ./internal/gateway -run TestNativeReplay")) throw new Error("test-unit must retain native replay variant checks");
  if (!testUnit.includes("@GOTOOLCHAIN=local go test -race -tags release,native_gate_b ./internal/gateway -run TestNativeReplay")) throw new Error("test-unit must retain release replay isolation checks");
  if (!testUnit.includes("@python3 scripts/test-backup-gul.py")) throw new Error("test-unit must retain paired backup safety checks");
  if (!testUnit.includes("@python3 -B scripts/test-package-app.py")) throw new Error("test-unit must retain packaging safety checks");
  if (!testUnit.includes("@./scripts/toolchain-check.sh --backup-only")) throw new Error("test-unit must retain backup prerequisites");
  if (!testUnit.includes("@bun run typecheck")) throw new Error("test-unit must retain frontend typechecking");
  if (!testUnit.includes("@bun run test")) throw new Error("test-unit must use the package-owned frontend test command");
  if (!testUnit.includes("@GOTOOLCHAIN=local go test -race ./...")) throw new Error("test-unit must retain race-enabled product Go tests");
  if (!testUnit.includes("@GOTOOLCHAIN=local go test -race -tags release ./cmd/gul")) throw new Error("test-unit must retain release command selection checks");
  if (!testUnit.includes("@cd contract && GOTOOLCHAIN=local go test -race ./...")) throw new Error("test-unit must retain race-enabled contract Go tests");
  const testIntegration = readRecipe(source, "test-int");
  if (!testIntegration.includes("@$(MAKE) --no-print-directory frontend-check")) {
    throw new Error("test-int must retain the frontend drift gate");
  }
  if (!testIntegration.includes("@$(MAKE) --no-print-directory api-check")) {
    throw new Error("test-int must retain the Gul API drift gate");
  }
}

export function validateContractCheck(source) {
  if (!source.split("\n").includes("GOTOOLCHAIN=local go test -race ./...")) {
    throw new Error("contract-check must retain race-enabled contract Go tests");
  }
}

function readRecipe(source, target) {
  const match = source.match(new RegExp(`^${target}:\\n((?:\\t[^\\n]*\\n)+)`, "m"));
  if (!match) throw new Error(`${target} recipe is missing`);
  return match[1].trimEnd().split("\n").map(line => line.slice(1));
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  validateProductMakefile(fs.readFileSync(path.join(sourceRoot, "Makefile"), "utf8"));
  validateContractCheck(fs.readFileSync(path.join(sourceRoot, "contract/check.sh"), "utf8"));
}
