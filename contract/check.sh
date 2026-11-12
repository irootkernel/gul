#!/usr/bin/env bash
set -eu

mode=full
if [ "$#" -eq 1 ] && [ "$1" = --drift-only ]; then
  mode=drift
elif [ "$#" -ne 0 ]; then
  printf 'usage: %s [--drift-only]\n' "$0" >&2
  exit 2
fi

contract_root=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/gul-contract-check.XXXXXX")
cleanup() { rm -rf "$fixture_dir"; }
trap cleanup EXIT HUP INT TERM

"$contract_root/generate.sh" "$fixture_dir/generated"
if ! diff -ru "$contract_root/generated" "$fixture_dir/generated"; then
  printf 'ERROR generated contract drift detected\n' >&2
  exit 1
fi

cd "$contract_root"
"$contract_root/../scripts/h1-schema-check.sh" check
if [ "$mode" = full ]; then
GOTOOLCHAIN=local go test -race ./...
fi
bun run typecheck
bun scripts/validate-contract.mjs
printf 'contract %s checks passed\n' "$mode"
