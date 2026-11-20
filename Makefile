.PHONY: app check toolchain-check generate-contract contract-check generate-frontend frontend-check generate-api api-check test-prepare test-unit test-int test-e2e test test-serial test-ui test-live test-live-m2

app:
	@bash scripts/package-app.sh "$(APP_OUTPUT)" "$(APP_CHANNEL)"

toolchain-check:
	@./scripts/toolchain-check.sh

generate-contract:
	@./scripts/contract-command.sh generate

contract-check:
	@./scripts/contract-command.sh check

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
	@cd contract && bun install --frozen-lockfile --ignore-scripts
	@node api/scripts/api-command.mjs generate
	@node contract/port/generate-errors.mjs generate

api-check:
	@./scripts/toolchain-check.sh --api-only
	@cd contract && bun install --frozen-lockfile --ignore-scripts
	@node api/scripts/api-command.mjs check
	@node contract/port/generate-errors.mjs check

test-prepare:
	@./scripts/toolchain-check.sh --backup-only
	@./scripts/toolchain-check.sh --manifest-only
	@./scripts/toolchain-check.sh --go-only
	@./scripts/toolchain-check.sh --bun-only
	@bash -n scripts/*.sh
	@bash -n contract/*.sh
	@node scripts/test-validate-product-go-manifest.mjs
	@node scripts/test-validate-product-package.mjs
	@node scripts/test-validate-product-makefile.mjs
	@node scripts/test-validate-frontend-config.mjs
	@GOTOOLCHAIN=local go test ./internal/archtest
	@node contract/scripts/test-validate-go-manifest.mjs
	@GOTOOLCHAIN=local go mod download
	@bun install --frozen-lockfile --ignore-scripts
	@cd contract && GOTOOLCHAIN=local go mod download
	@cd contract && bun install --frozen-lockfile --ignore-scripts
	@./scripts/h1-schema-check.sh prepare

test-unit:
	@./scripts/toolchain-check.sh --backup-only
	@./scripts/toolchain-check.sh --go-only
	@./scripts/test-toolchain-check.sh
	@python3 -B e2e/test_run.py
	@node scripts/test-check-scenarios.mjs
	@python3 scripts/test-backup-gul.py
	@python3 -B scripts/test-package-app.py
	@./scripts/h1-schema-check.sh test
	@python3 -B scripts/test-export-h2.py
	@python3 -B test/native/test_preflight.py
	@python3 -B test/native/test_functional.py
	@python3 -B test/native/test_browser_live.py
	@python3 -B test/native/test_group_results.py
	@python3 -B test/native/test_publication.py
	@python3 -B test/native/test_collaboration.py
	@python3 -B test/native/test_cleanup.py
	@python3 -B test/native/test_m2_preflight.py
	@python3 -B test/native/test_m2_provisioning.py
	@python3 -B test/native/test_m2_cleanup.py
	@python3 -B test/native/test_m2_browser.py
	@node contract/scripts/test-release-policy.mjs
	@node scripts/test-validate-product-go-manifest.mjs
	@node scripts/test-validate-product-package.mjs
	@node scripts/test-validate-product-makefile.mjs
	@node scripts/test-validate-frontend-config.mjs
	@node contract/scripts/test-validate-go-manifest.mjs
	@bun run typecheck
	@bun run test
	@env -u GUL_RUN_NATIVE_WAILS_TEST -u GUL_RUN_V2_CAMPAIGN -u GUL_E2_DOLGORAE_EXECUTABLE -u GUL_E2_DOLGORAE_ARCHIVE -u GUL_E2_DOLGORAE_SOURCE GOTOOLCHAIN=local go test -race -timeout=20m ./...
	@GOTOOLCHAIN=local go test -race -tags release ./cmd/gul
	@GOTOOLCHAIN=local go test -race -tags native_gate_b ./internal/gateway -run TestNativeReplay
	@GOTOOLCHAIN=local go test -race -tags release,native_gate_b ./internal/gateway -run TestNativeReplay
	@GOTOOLCHAIN=local go test -race -tags native_gate_b ./internal/gateway -run 'TestNativeM2|TestNativeTimeline'
	@GOTOOLCHAIN=local go test -race -tags release,native_gate_b ./internal/gateway -run 'TestNativeM2|TestNativeTimeline'
	@GOTOOLCHAIN=local go test -race -tags native_gate_b ./internal/storage -run 'TestNativeM2'
	@GOTOOLCHAIN=local go test -race -tags native_gate_b ./test/native/driver -run 'TestFunctional|TestM2|TestValidateD4'
	@cd contract && GOTOOLCHAIN=local go test -race ./...
	@./contract/test-breaking-check.sh
	@./scripts/test-contract-command.sh

check:
	@./scripts/toolchain-check.sh
	@bash scripts/check-go.sh
	@bun run typecheck
	@$(MAKE) --no-print-directory frontend-check
	@$(MAKE) --no-print-directory api-check
	@node scripts/test-sot.mjs
	@./scripts/check-sot.sh
	@./scripts/contract-command.sh check-drift
	@node scripts/check-scenarios.mjs
	@git --no-pager diff --check

test-int:
	@$(MAKE) --no-print-directory check

test-e2e:
	@./scripts/toolchain-check.sh --go-only
	@$(MAKE) --no-print-directory frontend-check
	@python3 -B e2e/run.py

test-ui:
	@$(MAKE) --no-print-directory test-e2e

test-live:
	@python3 -B test/native/live.py

test-live-m2:
	@python3 -B test/native/m2_live.py

test:
	@bash scripts/with-test-go.sh $(MAKE) --no-print-directory test-serial

test-serial:
	@$(MAKE) --no-print-directory test-prepare
	@$(MAKE) --no-print-directory check
	@env -u GUL_RUN_NATIVE_WAILS_TEST -u GUL_RUN_INSTALLED_PWA_TEST -u GUL_RUN_V2_CAMPAIGN -u GUL_E2_DOLGORAE_EXECUTABLE -u GUL_E2_DOLGORAE_ARCHIVE -u GUL_E2_DOLGORAE_SOURCE $(MAKE) --no-print-directory test-unit
	@$(MAKE) --no-print-directory test-e2e
