import fs from "node:fs";
import path from "node:path";
import {fileURLToPath} from "node:url";

const expectedRecipes = {
  "app": ['@bash scripts/package-app.sh "$(APP_OUTPUT)" "$(APP_CHANNEL)"'],
  "test-ui": ["@$(MAKE) --no-print-directory test-e2e"],
  "test-int": ["@$(MAKE) --no-print-directory check"],
  "check": [
    "@./scripts/toolchain-check.sh",
    "@bash scripts/check-go.sh",
    "@bun run typecheck",
    "@$(MAKE) --no-print-directory frontend-check",
    "@$(MAKE) --no-print-directory api-check",
    "@git --no-pager diff --check",
  ],
  "test": ["@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-serial"],
  "test-serial": [
    "@$(MAKE) --no-print-directory test-prepare",
    "@$(MAKE) --no-print-directory check",
    "@$(MAKE) --no-print-directory test-sot",
    "@env -u GUL_RUN_NATIVE_WAILS_TEST -u GUL_RUN_INSTALLED_PWA_TEST -u GUL_RUN_V2_CAMPAIGN -u GUL_E2_DOLGORAE_EXECUTABLE -u GUL_E2_DOLGORAE_ARCHIVE -u GUL_E2_DOLGORAE_SOURCE -u GUL_LIVE_DOLGORAE_E2E -u GUL_LIVE_DOLGORAE_BIN -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN -u GUL_E27_HAEPARI_BIN -u GUL_E27_MULGAE_BIN -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN -u GUL_E30_PODWAY_BIN -u GUL_E30_LIVE_QUALIFICATION -u GUL_E31_GAORI_BIN -u GUL_E31_SORAGE_BIN -u GUL_E31_LIVE_ACCEPTANCE -u GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS $(MAKE) --no-print-directory test-unit",
    "@$(MAKE) --no-print-directory test-e2e",
    "@$(MAKE) --no-print-directory test-library-shell",
    "@$(MAKE) --no-print-directory test-desktop-webview",
  ],
  "test-sot": [
    "@./scripts/check-sot.sh",
    "@bun scripts/test-sot.mjs",
  ],
  "test-library-shell": [
    "@bash scripts/with-test-go.sh python3 -B frontend/browser/verify-library-shell.py",
  ],
  "test-desktop-webview": [
    "@GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh go test -race -tags gul_test_probe -count=1 -run '^TestNativeWailsHTTPS$$' ./internal/desktop",
    "@if [ -f \"../.producer-packets/k10-haeryong-epic018/haeryong\" ]; then GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh go test -race -tags gul_test_probe -count=1 -run '^TestBranchBWKWebViewLiveHaeryong$$' ./internal/desktop; else echo \"SKIP TestBranchBWKWebViewLiveHaeryong (../.producer-packets/k10-haeryong-epic018/haeryong not present)\"; fi",
  ],
  "test-e2e": [
    "@./scripts/toolchain-check.sh --go-only",
    "@$(MAKE) --no-print-directory frontend-check",
    "@python3 -B e2e/run.py",
  ],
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
    "@node api/scripts/api-command.mjs generate",
  ],
  "api-check": [
    "@./scripts/toolchain-check.sh --api-only",
    "@node api/scripts/api-command.mjs check",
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
  if (!testUnit.includes("@python3 scripts/test-backup-gul.py")) throw new Error("test-unit must retain paired backup safety checks");
  if (!testUnit.includes("@python3 -B scripts/test-package-app.py")) throw new Error("test-unit must retain packaging safety checks");
  if (!testUnit.includes("@./scripts/toolchain-check.sh --backup-only")) throw new Error("test-unit must retain backup prerequisites");
  if (!testUnit.includes("@bun run typecheck")) throw new Error("test-unit must retain frontend typechecking");
  if (!testUnit.includes("@bun run test")) throw new Error("test-unit must use the package-owned frontend test command");
  if (!testUnit.includes("@env -u GUL_RUN_NATIVE_WAILS_TEST -u GUL_RUN_V2_CAMPAIGN -u GUL_E2_DOLGORAE_EXECUTABLE -u GUL_E2_DOLGORAE_ARCHIVE -u GUL_E2_DOLGORAE_SOURCE -u GUL_LIVE_DOLGORAE_E2E -u GUL_LIVE_DOLGORAE_BIN -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN -u GUL_E27_HAEPARI_BIN -u GUL_E27_MULGAE_BIN -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN -u GUL_E30_PODWAY_BIN -u GUL_E30_LIVE_QUALIFICATION -u GUL_E31_GAORI_BIN -u GUL_E31_SORAGE_BIN -u GUL_E31_LIVE_ACCEPTANCE -u GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS GOTOOLCHAIN=local go test -race -timeout=20m ./...")) throw new Error("test-unit must retain race-enabled product Go tests");
  if (!testUnit.includes("@GOTOOLCHAIN=local go test -race -tags release ./cmd/gul")) throw new Error("test-unit must retain release command selection checks");
  if (!testUnit.includes("@./scripts/test-toolchain-check.sh")) throw new Error("test-unit must retain toolchain command fixtures");
  if (!testUnit.includes("@python3 -B e2e/test_run.py")) throw new Error("test-unit must retain functional dispatch safety");
}

function readRecipe(source, target) {
  const match = source.match(new RegExp(`^${target}:\\n((?:\\t[^\\n]*\\n)+)`, "m"));
  if (!match) throw new Error(`${target} recipe is missing`);
  return match[1].trimEnd().split("\n").map(line => line.slice(1));
}

if (process.argv[1] && fileURLToPath(import.meta.url) === path.resolve(process.argv[1])) {
  const sourceRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
  validateProductMakefile(fs.readFileSync(path.join(sourceRoot, "Makefile"), "utf8"));
}
