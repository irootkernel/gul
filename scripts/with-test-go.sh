#!/usr/bin/env bash
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
checker="$script_dir/toolchain-check.sh"
export GOTOOLCHAIN=local

if ! "$checker" --go-only >/dev/null 2>&1 && command -v mise >/dev/null 2>&1; then
  if pinned=$(awk -F= '$1 == "GUL_GO_VERSION" { print $2 }' "$script_dir/../toolchain/versions.env") &&
    [[ $pinned =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] &&
    go_root=$(mise where "go@$pinned" 2>/dev/null) &&
    [[ $go_root == /* && -x "$go_root/bin/go" ]] &&
    PATH="$go_root/bin:$PATH" "$checker" --go-only >/dev/null 2>&1; then
    export PATH="$go_root/bin:$PATH"
  fi
fi

exec "$@"
