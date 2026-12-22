.PHONY: app check toolchain-check generate-frontend frontend-check generate-api api-check test-prepare test-unit test-int test-e2e-system test-e2e-ui test-e2e test test-deploy-unit test-deploy-int test-deploy-e2e-system test-deploy-e2e-ui test-deploy-e2e test-deploy test-serial test-ui test-library-shell test-desktop-webview test-sot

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
	@node scripts/test-build-contracts.mjs
	@node scripts/test-validate-frontend-config.mjs
	@node scripts/check-frontend-boundaries.mjs --self-test
	@node scripts/check-frontend-boundaries.mjs --enforce-no-spawn-sync
	@GOTOOLCHAIN=local go test -timeout=5m ./internal/archtest
	@GOTOOLCHAIN=local go mod download
	@bun install --frozen-lockfile --ignore-scripts

test-unit:
	@./scripts/toolchain-check.sh --backup-only
	@./scripts/toolchain-check.sh --go-only
	@./scripts/test-toolchain-check.sh --mode routine
	@python3 -B e2e/test_run.py
	@python3 scripts/test-backup-gul.py --mode routine
	@python3 -B scripts/test-package-app.py
	@node scripts/test-validate-product-go-manifest.mjs
	@node scripts/test-validate-product-package.mjs
	@bash scripts/test-run-hermetic-go-test.sh
	@node scripts/test-validate-frontend-config.mjs
	@bun run typecheck
	@bun run test
	@bash scripts/run-hermetic-go-test.sh go test -race -timeout=10m -skip '^TestDeploy(Unit|Int)_' $$(bash scripts/go-test-tiers.sh unit)
	@bash scripts/run-hermetic-go-test.sh go test -race -timeout=5m -tags release -skip '^TestDeploy(Unit|Int)_' ./cmd/gul

check:
	@./scripts/toolchain-check.sh
	@bash scripts/check-go.sh
	@bun run typecheck
	@$(MAKE) --no-print-directory frontend-check
	@$(MAKE) --no-print-directory api-check
	@git --no-pager diff --check

test-int:
	@./scripts/toolchain-check.sh --go-only
	@bash scripts/run-hermetic-go-test.sh go test -race -timeout=15m -skip '^TestDeploy(Unit|Int)_' $$(bash scripts/go-test-tiers.sh int)

test-deploy-unit:
	@bash scripts/with-test-go.sh ./scripts/toolchain-check.sh --backup-only
	@bash scripts/with-test-go.sh ./scripts/toolchain-check.sh --go-only
	@bash scripts/with-test-go.sh ./scripts/test-toolchain-check.sh --mode deploy
	@python3 scripts/test-backup-gul.py --mode deploy
	@GUL_TEST_DEPLOY=1 bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=15m -count=1 -run '^TestDeployUnit_' $$(bash scripts/go-test-tiers.sh deploy-unit)

test-deploy-int:
	@bash scripts/with-test-go.sh ./scripts/toolchain-check.sh --go-only
	@GUL_TEST_DEPLOY=1 GUL_REQUIRE_APFS_ANCHOR_TEST=1 bash scripts/with-test-go.sh bash scripts/run-hermetic-go-test.sh go test -race -timeout=25m -count=1 -run '^TestDeployInt_' $$(bash scripts/go-test-tiers.sh deploy-int)

test-e2e-system:
	@GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh go test -race -timeout=10m -tags gul_test_probe -count=1 -skip '^(TestBranchBWKWebViewLiveHaeryong|TestInit02NativeWailsK2)$$' ./internal/desktop
	@bash scripts/with-test-go.sh python3 -B scripts/verify-cli-smoke.py

test-e2e-ui:
	@bash scripts/with-test-go.sh bash -c 'set -euo pipefail; test -f internal/delivery/web/dist/bundle-manifest.json || { echo "missing checked frontend bundle; run make generate-frontend" >&2; exit 1; }; bin=$$(mktemp -d /tmp/gul-e2e-bin.XXXXXX); trap "rm -rf \"$$bin\"" EXIT; go build -o "$$bin/v2-acceptance" ./test/acceptance/v2; go build -o "$$bin/fixture-host" ./test/acceptance/library/cmd/fixture-host; GUL_E2E_BIN_DIR="$$bin" python3 -B e2e/run.py; GUL_E2E_BIN_DIR="$$bin" python3 -B frontend/browser/verify-library-shell.py --mode routine'

test-e2e:
	@$(MAKE) --no-print-directory test-e2e-system
	@$(MAKE) --no-print-directory test-e2e-ui

test-deploy-e2e-system:
	@bash scripts/with-test-go.sh bash -c 'set -euo pipefail; tmp=$$(mktemp -d /tmp/gul-deploy-sys.XXXXXX); trap "rm -rf \"$$tmp\"" EXIT; make --no-print-directory app APP_OUTPUT="$$tmp/app" APP_CHANNEL=candidate; python3 -B scripts/verify-cli-smoke.py --binary "$$tmp/app/Gul Candidate.app/Contents/MacOS/gul" --manifest "$$tmp/app/package-manifest.json" --verify-release'
	@if [ -f "../.producer-packets/k10-haeryong-epic018/haeryong" ]; then GUL_RUN_NATIVE_WAILS_TEST=1 bash scripts/with-test-go.sh go test -race -timeout=15m -tags gul_test_probe -count=1 -run '^TestBranchBWKWebViewLiveHaeryong$$' ./internal/desktop; else echo "SKIP TestBranchBWKWebViewLiveHaeryong (../.producer-packets/k10-haeryong-epic018/haeryong not present)"; fi

test-deploy-e2e-ui:
	@bash scripts/with-test-go.sh bash -c 'set -euo pipefail; test -f internal/delivery/web/dist/bundle-manifest.json || { echo "missing checked frontend bundle; run make generate-frontend" >&2; exit 1; }; bin=$$(mktemp -d /tmp/gul-deploy-e2e-bin.XXXXXX); trap "rm -rf \"$$bin\"" EXIT; go build -o "$$bin/fixture-host" ./test/acceptance/library/cmd/fixture-host; GUL_E2E_BIN_DIR="$$bin" python3 -B frontend/browser/verify-library-shell.py --mode deploy; python3 -B frontend/browser/verify-correlation.py'

test-deploy-e2e:
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-deploy-e2e-system
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-deploy-e2e-ui

test-deploy:
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-deploy-unit
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-deploy-int
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-deploy-e2e

test-ui:
	@$(MAKE) --no-print-directory test-e2e-ui

test:
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-serial

test-serial:
	@$(MAKE) --no-print-directory test-prepare
	@$(MAKE) --no-print-directory check
	@$(MAKE) --no-print-directory test-sot
	@$(MAKE) --no-print-directory test-unit
	@$(MAKE) --no-print-directory test-int
	@$(MAKE) --no-print-directory test-e2e


test-sot:
	@./scripts/check-sot.sh
	@bun scripts/test-sot.mjs

test-library-shell:
	@bash scripts/with-test-go.sh python3 -B frontend/browser/verify-library-shell.py --mode all

test-desktop-webview:
	@$(MAKE) --no-print-directory test-e2e-system
