#!/usr/bin/env bash
# Runs Go tests with local offline toolchain settings and scrubs external
# opt-in campaign and provider API-key variables while preserving test-tier
# and diagnostic directory controls.
set -eu

if [ "$#" -eq 0 ]; then
  echo "Usage: bash scripts/run-hermetic-go-test.sh <command> [args...]" >&2
  exit 2
fi

unset_args=()
add_unset() {
  unset_args+=(-u "$1")
}

for name in \
  GUL_RUN_NATIVE_WAILS_TEST \
  GUL_RUN_INSTALLED_PWA_TEST \
  GUL_RUN_V2_CAMPAIGN \
  GUL_E2_DOLGORAE_EXECUTABLE \
  GUL_E2_DOLGORAE_ARCHIVE \
  GUL_E2_DOLGORAE_SOURCE \
  GUL_LIVE_DOLGORAE_E2E \
  GUL_LIVE_DOLGORAE_BIN \
  GUL_E26_HAEPARI_BIN \
  GUL_E26_MULGAE_BIN \
  GUL_E27_HAEPARI_BIN \
  GUL_E27_MULGAE_BIN \
  GUL_E29_SORAGE_BIN \
  GUL_E29_SORAGE_V016_BIN \
  GUL_E30_PODWAY_BIN \
  GUL_E30_LIVE_QUALIFICATION \
  GUL_E31_GAORI_BIN \
  GUL_E31_SORAGE_BIN \
  GUL_E31_LIVE_ACCEPTANCE \
  GUL_E31_EXTERNAL_CONCURRENT_SIBLINGS \
  GUL_E32_PARITY_PREFLIGHT \
  GUL_E32_HAERYONG_BIN \
  GUL_E32_SORAGE_BIN \
  GUL_E32_EVIDENCE_OUT \
  GUL_E33_INIT08_ACCEPTANCE \
  GUL_E33_WAILS_ACCEPTANCE \
  GUL_E33_SORAGE_BIN \
  GUL_E33_SORAGE_PREV_BIN \
  GUL_E33_SORAGE_V016_BIN \
  GUL_E33_HAERYONG_BIN \
  GUL_E33_HAERYONG_K10_BIN \
  GUL_E33_EVIDENCE_OUT \
  GUL_E36_SORAGE_BIN \
  GUL_K1_DOLGORAE_E2E \
  GUL_K1_DOLGORAE_BIN \
  GUL_HAERYONG_K2_ROOT \
  GUL_INIT01_ACCEPTANCE \
  GUL_INIT01_DOLGORAE_BIN \
  GUL_INIT01_REPORT_OUT \
  GUL_INIT02_ACCEPTANCE \
  GUL_INIT02_K2_ROOT \
  DOLGORAE_SOCKET \
  DOLGORAE_HOME \
  DOLGORAE_BIN \
  OPENAI_API_KEY \
  ANTHROPIC_API_KEY \
  XAI_API_KEY \
  GEMINI_API_KEY
do
  add_unset "$name"
done

while IFS= read -r name; do
  case "$name" in
    GUL_RUN_*|GUL_LIVE_*|GUL_E[0-9]*_*|GUL_K[0-9]*_*|GUL_INIT0[0-9]*_*|GUL_HAERYONG_*|DOLGORAE_*)
      add_unset "$name"
      ;;
  esac
done < <(compgen -e)

exec env "${unset_args[@]}" GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off "$@"
