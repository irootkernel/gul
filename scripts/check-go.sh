#!/usr/bin/env bash
set -euo pipefail

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"
unformatted=$(
  git ls-files -z --cached --others --exclude-standard -- '*.go' |
    while IFS= read -r -d '' path; do
      if [ -f "$path" ]; then
        printf '%s\0' "$path"
      fi
    done |
    xargs -0 gofmt -l
)
if [ -n "$unformatted" ]; then
  printf 'ERROR Go formatting differs:\n%s\n' "$unformatted" >&2
  exit 1
fi
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go mod tidy -diff
