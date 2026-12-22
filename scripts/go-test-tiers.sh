#!/usr/bin/env bash
set -eu

# Canonical exclusive Go test package partition (E35-T3).
# Total test-bearing packages: 35 (33 original baseline + 2 E35-T1 testutil packages):
#   - prepare:    1 (./internal/archtest)
#   - unit:      18 (17 original + ./internal/testutil [stdlib-only])
#   - int:       15 (14 original + ./internal/testutil/hostseed [SQLite/Argon2id/TLS])
#   - e2e-system: 1 (./internal/desktop)
#
# Zero-test packages (18) are excluded from routine `go test` package lists.
# Deploy selectors run disjoint `^TestDeployUnit_` / `^TestDeployInt_` subsets
# strictly on the packages declaring those functions.

PREPARE_GO_PACKAGES=(
  ./internal/archtest
)

UNIT_GO_PACKAGES=(
  ./cmd/gul
  ./internal/app
  ./internal/auth
  ./internal/cockpit/contracts
  ./internal/cockpit/correlation
  ./internal/cockpit/fanin
  ./internal/cockpit/router
  ./internal/config
  ./internal/delivery/api
  ./internal/delivery/web
  ./internal/deployment
  ./internal/domain
  ./internal/engine
  ./internal/logging
  ./internal/push
  ./internal/settings
  ./internal/testutil
  ./internal/workspace
)

INT_GO_PACKAGES=(
  ./internal/cockpit/anchors
  ./internal/cockpit/clirunner
  ./internal/cockpit/serviceclient
  ./internal/dolgoraev2
  ./internal/files
  ./internal/host
  ./internal/storage
  ./internal/testutil/hostseed
  ./test/acceptance/checks
  ./test/acceptance/handoffs
  ./test/acceptance/library/cmd/init02-host
  ./test/acceptance/library/fixture-renderer
  ./test/acceptance/resources
  ./test/acceptance/reviews
  ./test/acceptance/v2/mockdolgorae
)

E2E_SYSTEM_GO_PACKAGES=(
  ./internal/desktop
)

DEPLOY_UNIT_GO_PACKAGES=(
  ./internal/delivery/api
  ./internal/logging
)

DEPLOY_INT_GO_PACKAGES=(
  ./internal/cockpit/anchors
  ./internal/host
)

tier=${1-}
case "$tier" in
  prepare)
    printf '%s\n' "${PREPARE_GO_PACKAGES[*]}"
    ;;
  unit)
    printf '%s\n' "${UNIT_GO_PACKAGES[*]}"
    ;;
  int)
    printf '%s\n' "${INT_GO_PACKAGES[*]}"
    ;;
  e2e-system)
    printf '%s\n' "${E2E_SYSTEM_GO_PACKAGES[*]}"
    ;;
  deploy-unit)
    printf '%s\n' "${DEPLOY_UNIT_GO_PACKAGES[*]}"
    ;;
  deploy-int)
    printf '%s\n' "${DEPLOY_INT_GO_PACKAGES[*]}"
    ;;
  *)
    printf 'Usage: %s {prepare|unit|int|e2e-system|deploy-unit|deploy-int}\n' "$0" >&2
    exit 2
    ;;
esac
