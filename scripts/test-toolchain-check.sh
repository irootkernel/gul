#!/usr/bin/env bash
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
checker="$script_dir/toolchain-check.sh"
manifest="$script_dir/../toolchain/versions.env"

mode="all"
while [ "$#" -gt 0 ]; do
  case "$1" in
    --mode)
      [ "$#" -ge 2 ] || { printf 'Usage: %s [--mode all|routine|deploy]\n' "$0" >&2; exit 2; }
      mode="$2"
      shift 2
      ;;
    --mode=*)
      mode="${1#--mode=}"
      shift
      ;;
    *)
      printf 'Usage: %s [--mode all|routine|deploy]\n' "$0" >&2
      exit 2
      ;;
  esac
done

case "$mode" in
  all|routine|deploy) ;;
  *)
    printf 'Usage: %s [--mode all|routine|deploy]\n' "$0" >&2
    exit 2
    ;;
esac

# shellcheck disable=SC1090
. "$manifest"

fixture_dir=$(mktemp -d "${TMPDIR:-/tmp}/gul-toolchain.XXXXXX")
cleanup() { rm -rf "$fixture_dir"; }
trap cleanup EXIT HUP INT TERM

write_command() {
  local name=$1
  local output=$2
  local command_path="$fixture_dir/$name"
  printf '#!/bin/sh\nprintf "%%s\\n" "%s"\n' "$output" > "$command_path"
  chmod +x "$command_path"
}

write_unavailable_command() {
  local command_path="$fixture_dir/$1"
  printf '#!/bin/sh\nexit 127\n' > "$command_path"
  chmod +x "$command_path"
}

cat > "$fixture_dir/uname" <<'EOF'
#!/bin/sh
case "${1-}" in
  -s) printf '%s\n' Darwin ;;
  -m) printf '%s\n' arm64 ;;
  *) exit 2 ;;
esac
EOF
chmod +x "$fixture_dir/uname"
write_command sw_vers 14.7.5
write_command go "go version go$GUL_GO_VERSION darwin/arm64"
write_command wails3 "v$GUL_WAILS_MIN_VERSION"
write_command node "v$GUL_NODE_MIN_VERSION"
write_command bun "$GUL_BUN_MIN_VERSION"
write_command buf 1.69.0
write_command protoc "libprotoc $GUL_PROTOC_MIN_VERSION"
write_command git "git version $GUL_GIT_MIN_VERSION"
write_command python3 "Python $GUL_PYTHON_MIN_VERSION"

if [ "$mode" = "all" ] || [ "$mode" = "routine" ]; then

if [ "$GUL_GO_VERSION" != "1.27.1" ]; then
  printf 'ERROR Go must remain exactly pinned to 1.27.1, found %s\n' "$GUL_GO_VERSION" >&2
  exit 1
fi

if [ "$GUL_BUN_MIN_VERSION" != "1.4.2" ]; then
  printf 'ERROR Bun minimum must remain 1.4.2, found %s\n' "$GUL_BUN_MIN_VERSION" >&2
  exit 1
fi

if [ "$GUL_TYPESCRIPT_VERSION" != "7.0.2" ] ||
  [ "$GUL_REACT_VERSION" != "19.2.7" ] ||
  [ "$GUL_REACT_DOM_VERSION" != "19.2.7" ] ||
  [ "$GUL_REACT_TYPES_VERSION" != "19.3.0" ] ||
  [ "$GUL_REACT_DOM_TYPES_VERSION" != "19.3.0" ] ||
  [ "$GUL_BUN_TYPES_VERSION" != "1.4.2" ]; then
  printf 'ERROR frontend dependency authority drifted from the accepted E1-T2 pins\n' >&2
  exit 1
fi

expect_version_at_least() {
  if ! "$checker" --version-at-least "$1" "$2"; then
    printf 'ERROR expected version %s to satisfy minimum %s\n' "$1" "$2" >&2
    exit 1
  fi
}

expect_version_below() {
  if "$checker" --version-at-least "$1" "$2"; then
    printf 'ERROR expected version %s to be below minimum %s\n' "$1" "$2" >&2
    exit 1
  fi
}

expect_version_at_least 3.0.0-beta.10 "$GUL_WAILS_MIN_VERSION"
expect_version_at_least 3.0.0 "$GUL_WAILS_MIN_VERSION"
expect_version_below 3.0.0-beta.7 "$GUL_WAILS_MIN_VERSION"
expect_version_below 1.27.1-rc.1 "$GUL_GO_VERSION"
expect_version_below 35.1-rc1 "$GUL_PROTOC_MIN_VERSION"
expect_version_below 35.1rc1 "$GUL_PROTOC_MIN_VERSION"
expect_version_below 1.66.1-rc.1 "$GUL_BUF_MIN_VERSION"

write_unavailable_command go
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR missing Go unexpectedly passed the host check\n' >&2
  exit 1
fi
if ! grep -q "Go: missing command 'go'" "$fixture_dir/err"; then
  printf 'ERROR missing Go was not reported precisely by the host check\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
write_command go "go version go$GUL_GO_VERSION darwin/arm64"

PATH="$fixture_dir:/usr/bin:/bin" "$checker" >/dev/null

write_command gofmt "gofmt"
PATH="$fixture_dir:/usr/bin:/bin" "$checker" --api-only >/dev/null

write_unavailable_command gofmt
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --api-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR API generator accepted missing gofmt\n' >&2
  exit 1
fi
if ! grep -q "gofmt: missing command 'gofmt'" "$fixture_dir/err"; then
  printf 'ERROR missing gofmt was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
write_command gofmt "gofmt"

write_command buf 1.65.0
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --api-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR API generator accepted old Buf\n' >&2
  exit 1
fi
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR unsupported old Buf unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "Buf: expected >= $GUL_BUF_MIN_VERSION, found 1.65.0" "$fixture_dir/err"; then
  printf 'ERROR old Buf mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi

write_command buf 99.0.0
PATH="$fixture_dir:/usr/bin:/bin" "$checker" >/dev/null

write_command go "go version go$GUL_GO_VERSION darwin/arm64"
write_command wails3 'v3.0.0-beta.10'
write_command node 'v99.0.0'
write_command protoc 'libprotoc 99.0'
write_command git 'git version 99.0.0'
PATH="$fixture_dir:/usr/bin:/bin" "$checker" >/dev/null

write_command wails3 'v3.0.0'
PATH="$fixture_dir:/usr/bin:/bin" "$checker" >/dev/null

write_command go 'go version go1.28.0 darwin/arm64'
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR newer non-pinned Go unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "Go: expected exactly $GUL_GO_VERSION, found 1.28.0" "$fixture_dir/err"; then
  printf 'ERROR exact Go mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --go-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR newer non-pinned Go unexpectedly passed --go-only\n' >&2
  exit 1
fi
if ! grep -q "Go: expected exactly $GUL_GO_VERSION, found 1.28.0" "$fixture_dir/err"; then
  printf 'ERROR exact Go --go-only mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi

pinned_root="$fixture_dir/pinned Go"
mkdir -p "$pinned_root/bin"
cat > "$pinned_root/bin/go" <<EOF
#!/bin/sh
[ "\${GOTOOLCHAIN-}" = local ] || exit 1
printf '%s\n' 'go version go$GUL_GO_VERSION darwin/arm64'
EOF
chmod +x "$pinned_root/bin/go"
cat > "$fixture_dir/mise" <<EOF
#!/bin/sh
[ "\$#" -eq 2 ] && [ "\$1" = where ] && [ "\$2" = 'go@$GUL_GO_VERSION' ] || exit 2
printf '%s\n' "\$FIXTURE_GO_ROOT"
EOF
chmod +x "$fixture_dir/mise"

FIXTURE_GO_ROOT="$pinned_root" PATH="$fixture_dir:/usr/bin:/bin" \
  bash "$script_dir/with-test-go.sh" "$checker" --go-only >/dev/null
if FIXTURE_GO_ROOT="$fixture_dir/missing" PATH="$fixture_dir:/usr/bin:/bin" \
  bash "$script_dir/with-test-go.sh" "$checker" --go-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR test accepted newer Go without the pinned installation\n' >&2
  exit 1
fi
grep -q "Go: expected exactly $GUL_GO_VERSION, found 1.28.0" "$fixture_dir/err"

write_command go "go version go$GUL_GO_VERSION darwin/arm64"
PATH="$fixture_dir:/usr/bin:/bin" "$checker" --go-only >/dev/null
write_command wails3 "v$GUL_WAILS_MIN_VERSION"
write_command node "v$GUL_NODE_MIN_VERSION"
write_command buf 1.69.0
write_command protoc "libprotoc $GUL_PROTOC_MIN_VERSION"
write_command git "git version $GUL_GIT_MIN_VERSION"
write_command python3 "Python $GUL_PYTHON_MIN_VERSION"

write_command git 'git version 2.38.9'
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR old Git unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "Git: expected >= $GUL_GIT_MIN_VERSION, found 2.38.9" "$fixture_dir/err"; then
  printf 'ERROR old Git mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
write_unavailable_command git
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR missing Git unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "missing command 'git'" "$fixture_dir/err"; then
  printf 'ERROR missing Git was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
write_command git "git version $GUL_GIT_MIN_VERSION"
write_command python3 "Python $GUL_PYTHON_MIN_VERSION"

write_command bun 99.0.0
PATH="$fixture_dir:/usr/bin:/bin" "$checker" >/dev/null
PATH="$fixture_dir:/usr/bin:/bin" "$checker" --bun-only >/dev/null

write_command bun 1.4.3
PATH="$fixture_dir:/usr/bin:/bin" "$checker" >/dev/null
PATH="$fixture_dir:/usr/bin:/bin" "$checker" --bun-only >/dev/null

write_command bun 1.4.1
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR unsupported old Bun unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "Bun: expected >= $GUL_BUN_MIN_VERSION, found 1.4.1" "$fixture_dir/err"; then
  printf 'ERROR old Bun mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --bun-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR unsupported old Bun unexpectedly passed --bun-only\n' >&2
  exit 1
fi
if ! grep -q "Bun: expected >= $GUL_BUN_MIN_VERSION, found 1.4.1" "$fixture_dir/err"; then
  printf 'ERROR old Bun --bun-only mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi

write_command bun "$GUL_BUN_MIN_VERSION"
write_command go "go version go$GUL_GO_VERSION darwin/arm64"
write_command buf 1.69.0
PATH="$fixture_dir:/usr/bin:/bin" "$checker" --bun-only >/dev/null

rm "$fixture_dir/bun"
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --bun-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR missing Bun unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "missing command 'bun'" "$fixture_dir/err"; then
  printf 'ERROR missing Bun was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi
write_command bun "$GUL_BUN_MIN_VERSION"

write_command wails3 v3.0.0-beta.7
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR mismatched Wails unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "Wails: expected >= $GUL_WAILS_MIN_VERSION, found 3.0.0-beta.7" "$fixture_dir/err"; then
  printf 'ERROR Wails mismatch was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi

rm -f "$fixture_dir/wails3"
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR missing Wails unexpectedly passed\n' >&2
  exit 1
fi
if ! grep -q "missing command 'wails3'" "$fixture_dir/err"; then
  printf 'ERROR missing Wails was not reported precisely\n' >&2
  cat "$fixture_dir/err" >&2
  exit 1
fi

fi

if [ "$mode" = "all" ] || [ "$mode" = "deploy" ]; then

bun_only_dir="$fixture_dir/bun-only"
mkdir "$bun_only_dir"
cat > "$bun_only_dir/bun" <<EOF
#!/bin/sh
printf '%s\\n' '$GUL_BUN_MIN_VERSION'
EOF
chmod +x "$bun_only_dir/bun"
PATH="$bun_only_dir:/usr/bin:/bin" "$checker" --bun-only >/dev/null
if PATH="$bun_only_dir:/usr/bin:/bin" "$checker" >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR --bun-only fixture did not isolate Bun from the full toolchain\n' >&2
  exit 1
fi

write_command bun 1.4.1
if PATH="$fixture_dir:$PATH" make -C "$script_dir/.." test-prepare >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR test-prepare accepted an old system Bun\n' >&2
  exit 1
fi
if ! grep -q "Bun: expected >= $GUL_BUN_MIN_VERSION, found 1.4.1" "$fixture_dir/err"; then
  printf 'ERROR test-prepare did not stop at the Bun minimum gate\n' >&2
  exit 1
fi
write_command bun "$GUL_BUN_MIN_VERSION"

write_unavailable_command python3
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --backup-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR backup accepted missing Python\n' >&2
  exit 1
fi
write_command python3 "Python 3.9.9"
if PATH="$fixture_dir:/usr/bin:/bin" "$checker" --backup-only >"$fixture_dir/out" 2>"$fixture_dir/err"; then
  printf 'ERROR backup accepted unsupported Python\n' >&2
  exit 1
fi
write_command python3 "Python $GUL_PYTHON_MIN_VERSION"
PATH="$fixture_dir:/usr/bin:/bin" "$checker" --backup-only >/dev/null

fi

printf 'toolchain checker fixtures passed (mode=%s)\n' "$mode"
