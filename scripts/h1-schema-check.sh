#!/usr/bin/env bash
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
contract_root="$script_dir/../contract"
environment="$contract_root/.venv-h1"
requirements="$contract_root/h1/source/tools/validation/requirements.txt"

case "${1-}" in
  prepare)
    "$script_dir/toolchain-check.sh" --backup-only
    python3 -m venv "$environment"
    "$environment/bin/python" -I -m pip install --disable-pip-version-check -r "$requirements"
    ;;
  check|test)
    if [ ! -x "$environment/bin/python" ]; then
      printf 'ERROR H1 validation environment missing; run make test-prepare\n' >&2
      exit 2
    fi
    "$environment/bin/python" -I -B - "$requirements" <<'PY'
import importlib.metadata
from pathlib import Path
import sys

for pin in Path(sys.argv[1]).read_text().splitlines():
    name, version = pin.split("==")
    if importlib.metadata.version(name) != version:
        raise SystemExit(f"H1 validation dependency changed: {name}; run make test-prepare")
PY
    if [ "$1" = check ]; then
      exec "$environment/bin/python" -I -B "$contract_root/h1/source/tools/validators/validate_h1_contract.py"
    fi
    exec "$environment/bin/python" -I -B "$script_dir/test-h1-schema-check.py"
    ;;
  *) printf 'usage: %s <prepare|check|test>\n' "$0" >&2; exit 2 ;;
esac
