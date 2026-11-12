#!/usr/bin/env bash
set -euo pipefail

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo_root"
unformatted=$(git ls-files -z --cached --others --exclude-standard -- '*.go' | xargs -0 gofmt -l)
if [ -n "$unformatted" ]; then
  printf 'ERROR Go formatting differs:\n%s\n' "$unformatted" >&2
  exit 1
fi
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go mod tidy -diff
(
  cd contract
  GOTOOLCHAIN=local go vet ./...
  GOTOOLCHAIN=local go mod tidy -diff
)
