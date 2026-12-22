.PHONY: app check toolchain-check generate-frontend frontend-check generate-api api-check test-prepare test-unit test-int test-e2e test test-serial test-ui test-library-shell test-desktop-webview test-sot

app:
	@bash scripts/package-app.sh "$(APP_OUTPUT)" "$(APP_CHANNEL)"

toolchain-check:
	@./scripts/toolchain-check.sh

generate-frontend:
	@./scripts/toolchain-check.sh --bun-only
	@bun install --frozen-lockfile --ignore-scripts
	@node scripts/validate-product-package.mjs
	@bun frontend/scripts/build.mjs

frontend-check:
	@./scripts/toolchain-check.sh --bun-only
	@bun install --frozen-lockfile --ignore-scripts
	@node scripts/validate-product-package.mjs
	@bun frontend/scripts/check-bundle.mjs

generate-api:
	@./scripts/toolchain-check.sh --api-only
	@node api/scripts/api-command.mjs generate

api-check:
	@./scripts/toolchain-check.sh --api-only
	@node api/scripts/api-command.mjs check

test-prepare:
	@./scripts/toolchain-check.sh --backup-only
	@./scripts/toolchain-check.sh --manifest-only
	@./scripts/toolchain-check.sh --go-only
	@./scripts/toolchain-check.sh --bun-only
	@bash -n scripts/*.sh
	@node scripts/test-validate-product-go-manifest.mjs
	@node scripts/test-validate-product-package.mjs
	@node scripts/test-validate-product-makefile.mjs
	@node scripts/test-validate-frontend-config.mjs
	@GOTOOLCHAIN=local go test ./internal/archtest
	@GOTOOLCHAIN=local go mod download
	@bun install --frozen-lockfile --ignore-scripts

test-unit:
	@./scripts/toolchain-check.sh --backup-only
	@./scripts/toolchain-check.sh --go-only
	@./scripts/test-toolchain-check.sh
	@python3 -B e2e/test_run.py
	@python3 scripts/test-backup-gul.py
	@python3 -B scripts/test-package-app.py
	@node scripts/test-validate-product-go-manifest.mjs
	@node scripts/test-validate-product-package.mjs
	@node scripts/test-validate-product-makefile.mjs
	@node scripts/test-validate-frontend-config.mjs
	@bun run typecheck
	@bun run test
	@env -u GUL_RUN_NATIVE_WAILS_TEST -u GUL_RUN_V2_CAMPAIGN -u GUL_E2_DOLGORAE_EXECUTABLE -u GUL_E2_DOLGORAE_ARCHIVE -u GUL_E2_DOLGORAE_SOURCE -u GUL_LIVE_DOLGORAE_E2E -u GUL_LIVE_DOLGORAE_BIN -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN -u GUL_E27_HAEPARI_BIN -u GUL_E27_MULGAE_BIN -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN -u GUL_E30_PODWAY_BIN -u GUL_E30_LIVE_QUALIFICATION -u GUL_E31_GAORI_BIN -u GUL_E31_SORAGE_BIN -u GUL_E31_LIVE_ACCEPTANCE -u GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS GOTOOLCHAIN=local go test -race -timeout=20m ./...
	@GOTOOLCHAIN=local go test -race -tags release ./cmd/gul

check:
	@./scripts/toolchain-check.sh
	@bash scripts/check-go.sh
	@bun run typecheck
	@$(MAKE) --no-print-directory frontend-check
	@$(MAKE) --no-print-directory api-check
	@git --no-pager diff --check

test-int:
	@$(MAKE) --no-print-directory check

test-e2e:
	@./scripts/toolchain-check.sh --go-only
	@$(MAKE) --no-print-directory frontend-check
	@python3 -B e2e/run.py

test-ui:
	@$(MAKE) --no-print-directory test-e2e

test:
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-serial

test-serial:
	@$(MAKE) --no-print-directory test-prepare
	@$(MAKE) --no-print-directory check
	@$(MAKE) --no-print-directory test-sot
	@env -u GUL_RUN_NATIVE_WAILS_TEST -u GUL_RUN_INSTALLED_PWA_TEST -u GUL_RUN_V2_CAMPAIGN -u GUL_E2_DOLGORAE_EXECUTABLE -u GUL_E2_DOLGORAE_ARCHIVE -u GUL_E2_DOLGORAE_SOURCE -u GUL_LIVE_DOLGORAE_E2E -u GUL_LIVE_DOLGORAE_BIN -u GUL_E26_HAEPARI_BIN -u GUL_E26_MULGAE_BIN -u GUL_E27_HAEPARI_BIN -u GUL_E27_MULGAE_BIN -u GUL_E29_SORAGE_BIN -u GUL_E29_SORAGE_V016_BIN -u GUL_E30_PODWAY_BIN -u GUL_E30_LIVE_QUALIFICATION -u GUL_E31_GAORI_BIN -u GUL_E31_SORAGE_BIN -u GUL_E31_LIVE_ACCEPTANCE -u GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS $(MAKE) --no-print-directory test-unit
	@$(MAKE) --no-print-directory test-e2e
	@$(MAKE) --no-print-directory test-library-shell
	@$(MAKE) --no-print-directory test-desktop-webview


test-sot:
	@./scripts/check-sot.sh
	@bun scripts/test-sot.mjs

test-library-shell:
	@bash scripts/with-test-go.sh python3 -B frontend/browser/verify-library-shell.py

test-desktop-webview:
	@GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh go test -race -tags gul_test_probe -count=1 -run '^TestNativeWailsHTTPS$$' ./internal/desktop
	@if [ -f "../.producer-packets/k10-haeryong-epic018/haeryong" ]; then GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh go test -race -tags gul_test_probe -count=1 -run '^TestBranchBWKWebViewLiveHaeryong$$' ./internal/desktop; else echo "SKIP TestBranchBWKWebViewLiveHaeryong (../.producer-packets/k10-haeryong-epic018/haeryong not present)"; fi
