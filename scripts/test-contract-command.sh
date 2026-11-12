#!/usr/bin/env bash
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
command_path="$script_dir/contract-command.sh"
fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/gul-contract-command.XXXXXX")
cleanup() { rm -rf "$fixture_dir"; }
trap cleanup EXIT HUP INT TERM

set +e
"$command_path" invalid >"$fixture_dir/out" 2>"$fixture_dir/err"
fixture_rc=$?
set -e
if [ "$fixture_rc" -ne 2 ] || ! grep -q '<generate|check|check-drift>' "$fixture_dir/err"; then
  printf 'ERROR contract command usage branch did not fail closed\n' >&2
  exit 1
fi

mkdir -p "$fixture_dir/scripts" "$fixture_dir/contract" "$fixture_dir/bin"
cp "$command_path" "$fixture_dir/scripts/contract-command.sh"
for mode in generate check check-drift; do
  set +e
  "$fixture_dir/scripts/contract-command.sh" "$mode" >"$fixture_dir/out" 2>"$fixture_dir/err"
  fixture_rc=$?
  set -e
  if [ "$fixture_rc" -ne 2 ] || ! grep -q "contract $mode delegate is missing or not executable" "$fixture_dir/err"; then
    printf 'ERROR contract %s missing-delegate branch did not fail closed\n' "$mode" >&2
    exit 1
  fi
done

calls="$fixture_dir/calls"
export GUL_CONTRACT_FIXTURE_CALLS="$calls"
for delegate in generate check; do
  cat >"$fixture_dir/contract/$delegate.sh" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >"$GUL_CONTRACT_FIXTURE_CALLS"
exit 17
STUB
  chmod +x "$fixture_dir/contract/$delegate.sh"
done
for mode in generate check check-drift; do
  set +e
  "$fixture_dir/scripts/contract-command.sh" "$mode"
  fixture_rc=$?
  set -e
  [ "$fixture_rc" -eq 17 ] || { printf 'ERROR delegate status lost\n' >&2; exit 1; }
  expected=
  [ "$mode" != check-drift ] || expected=--drift-only
  [ "$(cat "$calls")" = "$expected" ] || { printf 'ERROR delegate arguments changed\n' >&2; exit 1; }
done

cp "$script_dir/../contract/check.sh" "$fixture_dir/contract/check.sh"
mkdir "$fixture_dir/contract/generated"
printf 'fixture\n' >"$fixture_dir/contract/generated/value"
cat >"$fixture_dir/contract/generate.sh" <<'STUB'
#!/usr/bin/env bash
printf 'generate\n' >>"$GUL_CONTRACT_FIXTURE_CALLS"
mkdir -p "$1"
printf 'fixture\n' >"$1/value"
STUB
cat >"$fixture_dir/scripts/h1-schema-check.sh" <<'STUB'
#!/usr/bin/env bash
printf 'schema:%s\n' "$*" >>"$GUL_CONTRACT_FIXTURE_CALLS"
STUB
cat >"$fixture_dir/bin/go" <<'STUB'
#!/usr/bin/env bash
printf 'go:%s\n' "$*" >>"$GUL_CONTRACT_FIXTURE_CALLS"
[ "${GUL_CONTRACT_FIXTURE_FAIL-}" != go ] || exit 19
STUB
cat >"$fixture_dir/bin/bun" <<'STUB'
#!/usr/bin/env bash
printf 'bun:%s\n' "$*" >>"$GUL_CONTRACT_FIXTURE_CALLS"
[ "${GUL_CONTRACT_FIXTURE_FAIL-}" != bun ] || exit 23
STUB
chmod +x "$fixture_dir/contract/generate.sh" "$fixture_dir/scripts/h1-schema-check.sh" "$fixture_dir/bin/go" "$fixture_dir/bin/bun"
export PATH="$fixture_dir/bin:$PATH"

: >"$calls"
"$fixture_dir/scripts/contract-command.sh" check >"$fixture_dir/out"
grep -qx 'go:test -race ./...' "$calls"
grep -qx 'schema:check' "$calls"
grep -qx 'bun:run typecheck' "$calls"
grep -qx 'bun:scripts/validate-contract.mjs' "$calls"
: >"$calls"
"$fixture_dir/scripts/contract-command.sh" check-drift >"$fixture_dir/out"
if grep -q '^go:' "$calls"; then printf 'ERROR drift-only repeated contract tests\n' >&2; exit 1; fi
grep -qx 'generate' "$calls"
grep -qx 'schema:check' "$calls"
grep -qx 'bun:run typecheck' "$calls"
grep -qx 'bun:scripts/validate-contract.mjs' "$calls"

for spec in 'check go 19' 'check-drift bun 23'; do
  set -- $spec
  set +e
  GUL_CONTRACT_FIXTURE_FAIL="$2" "$fixture_dir/scripts/contract-command.sh" "$1" >"$fixture_dir/out" 2>"$fixture_dir/err"
  fixture_rc=$?
  set -e
  [ "$fixture_rc" -eq "$3" ] || { printf 'ERROR contract failure status lost\n' >&2; exit 1; }
done
: >"$calls"
set +e
"$fixture_dir/contract/check.sh" --unsafe >"$fixture_dir/out" 2>"$fixture_dir/err"
fixture_rc=$?
set -e
[ "$fixture_rc" -eq 2 ] && [ ! -s "$calls" ] || { printf 'ERROR unknown check flag had effects\n' >&2; exit 1; }
: >"$calls"
set +e
"$fixture_dir/scripts/contract-command.sh" check --unsafe >"$fixture_dir/out" 2>"$fixture_dir/err"
fixture_rc=$?
set -e
[ "$fixture_rc" -eq 2 ] && [ ! -s "$calls" ] || { printf 'ERROR extra facade argument accepted\n' >&2; exit 1; }

printf 'contract command full/drift routing and failure fixtures passed\n'
