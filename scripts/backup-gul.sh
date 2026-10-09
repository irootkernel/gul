#!/usr/bin/env bash
set -euo pipefail
umask 077

if [ -L "$0" ]; then
  echo 'Run the repository backup script directly, without a file symlink.' >&2
  exit 1
fi
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)

if ! command -v python3 >/dev/null 2>&1; then
  echo 'Gul backup requires Python 3.10 or newer.' >&2
  exit 1
fi
exec python3 "$script_dir/backup-gul.py" "$@"
