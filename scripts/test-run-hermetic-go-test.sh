#!/usr/bin/env bash
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
runner="$script_dir/run-hermetic-go-test.sh"

# 1. Missing command must fail non-zero.
if "$runner" >/dev/null 2>&1; then
  echo "FAIL: runner accepted empty command" >&2
  exit 1
fi

# 2. All explicit + dynamic opt-in/API-key vars must be unset; offline Go vars
#    must be forced; test-tier and diagnostic vars must be preserved.
explicit_vars=(
  GUL_RUN_NATIVE_WAILS_TEST
  GUL_RUN_INSTALLED_PWA_TEST
  GUL_RUN_V2_CAMPAIGN
  GUL_E2_DOLGORAE_EXECUTABLE
  GUL_E2_DOLGORAE_ARCHIVE
  GUL_E2_DOLGORAE_SOURCE
  GUL_LIVE_DOLGORAE_E2E
  GUL_LIVE_DOLGORAE_BIN
  GUL_E26_HAEPARI_BIN
  GUL_E26_MULGAE_BIN
  GUL_E27_HAEPARI_BIN
  GUL_E27_MULGAE_BIN
  GUL_E29_SORAGE_BIN
  GUL_E29_SORAGE_V016_BIN
  GUL_E30_PODWAY_BIN
  GUL_E30_LIVE_QUALIFICATION
  GUL_E31_GAORI_BIN
  GUL_E31_SORAGE_BIN
  GUL_E31_LIVE_ACCEPTANCE
  GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS
  GUL_E32_PARITY_PREFLIGHT
  GUL_E32_HAERYONG_BIN
  GUL_E32_SORAGE_BIN
  GUL_E32_EVIDENCE_OUT
  GUL_E33_INIT08_ACCEPTANCE
  GUL_E33_WAILS_ACCEPTANCE
  GUL_E33_SORAGE_BIN
  GUL_E33_SORAGE_PREV_BIN
  GUL_E33_SORAGE_V016_BIN
  GUL_E33_HAERYONG_BIN
  GUL_E33_HAERYONG_K10_BIN
  GUL_E33_EVIDENCE_OUT
  GUL_E36_SORAGE_BIN
  GUL_K1_DOLGORAE_E2E
  GUL_K1_DOLGORAE_BIN
  GUL_HAERYONG_K2_ROOT
  GUL_INIT01_ACCEPTANCE
  GUL_INIT01_DOLGORAE_BIN
  GUL_INIT01_REPORT_OUT
  GUL_INIT02_ACCEPTANCE
  GUL_INIT02_K2_ROOT
  DOLGORAE_SOCKET
  DOLGORAE_HOME
  DOLGORAE_BIN
  OPENAI_API_KEY
  ANTHROPIC_API_KEY
  XAI_API_KEY
  GEMINI_API_KEY
)

dynamic_vars=(
  GUL_RUN_SYNTHETIC_CHECK
  GUL_LIVE_SYNTHETIC_CHECK
  GUL_E99_CUSTOM_OPTIN
  GUL_K9_CUSTOM_OPTIN
  GUL_INIT09_CUSTOM_OPTIN
  GUL_HAERYONG_CUSTOM_ROOT
  DOLGORAE_CUSTOM_OPTIN
)

env_setup=(
  "GOTOOLCHAIN=auto"
  "GOPROXY=https://example.invalid"
  "GOSUMDB=sum.golang.org"
  "GUL_TEST_DEPLOY=1"
  "GUL_REQUIRE_APFS_ANCHOR_TEST=1"
  "GUL_TEST_FAILURE_DIR=/private/tmp/gul-hermetic-fixture"
)
for name in "${explicit_vars[@]}" "${dynamic_vars[@]}"; do
  env_setup+=("${name}=fixture-value")
done

env "${env_setup[@]}" "$runner" node -e '
  const assert = require("node:assert/strict");
  const scrubbed = process.argv.slice(1);
  for (const name of scrubbed) {
    assert.equal(process.env[name], undefined, `expected ${name} to be unset`);
  }
  assert.equal(process.env.GOTOOLCHAIN, "local");
  assert.equal(process.env.GOPROXY, "off");
  assert.equal(process.env.GOSUMDB, "off");
  assert.equal(process.env.GUL_TEST_DEPLOY, "1");
  assert.equal(process.env.GUL_REQUIRE_APFS_ANCHOR_TEST, "1");
  assert.equal(process.env.GUL_TEST_FAILURE_DIR, "/private/tmp/gul-hermetic-fixture");
' "${explicit_vars[@]}" "${dynamic_vars[@]}"

# 3. Exit codes must propagate verbatim.
set +e
"$runner" bash -c 'exit 42'
status=$?
set -e
if [ "$status" -ne 42 ]; then
  echo "FAIL: expected exit code 42, got $status" >&2
  exit 1
fi

echo "run-hermetic-go-test.sh fixtures passed"
