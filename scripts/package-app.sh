#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -gt 2 ]; then
  printf 'usage: bash scripts/package-app.sh [new-output-directory] [production|candidate]\n' >&2
  exit 2
fi
gul_source_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
exec python3 - "$gul_source_root" "${1-}" "${2-production}" <<'PY'
import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import shutil
import stat
import subprocess
import sys
import tempfile

ROOT = Path(sys.argv[1])
VERSION = "0.1.0"
CHANNEL = sys.argv[3] or "production"


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT)


def source_identity(output):
    untracked = []
    for name in git("ls-files", "--others", "--exclude-standard", "-z").split(b"\0"):
        if not name:
            continue
        relative = os.fsdecode(name)
        path = ROOT / relative
        if output == path or output in path.parents:
            continue
        data = os.fsencode(os.readlink(path)) if path.is_symlink() else path.read_bytes()
        untracked.append({"path": relative, "sha256": hashlib.sha256(data).hexdigest()})
    diff = git("diff", "--binary", "--no-ext-diff", "--no-textconv", "HEAD", "--")
    return {
        "commit": git("rev-parse", "HEAD").decode().strip(),
        "dirty": bool(diff or untracked),
        "working_diff_sha256": hashlib.sha256(diff).hexdigest(),
        "untracked_files": untracked,
    }


def run(argv, env=None):
    subprocess.run(argv, cwd=ROOT, env=env, check=True)


def package():
    if sys.version_info < (3, 10):
        raise ValueError("Python 3.10 or newer is required")
    if sys.platform != "darwin" or platform.machine() != "arm64":
        raise ValueError("Gul.app requires a native macOS arm64 build host")
    if CHANNEL not in ("production", "candidate"):
        raise ValueError("channel must be production or candidate")
    os.umask(0o077)
    requested = sys.argv[2]
    if requested:
        target = Path(requested)
        if not target.is_absolute() or target.name in ("", ".", ".."):
            raise ValueError("output must name a new absolute directory")
        if os.path.lexists(target):
            raise ValueError("packaging never replaces an existing output")
        output = target.parent.resolve(strict=True) / target.name
        output.mkdir(mode=0o700)
    else:
        output = Path(tempfile.mkdtemp(prefix="gul-app.", dir="/tmp")).resolve()
    owned = output.stat()
    try:
        source = source_identity(output)
        run(["bash", "scripts/toolchain-check.sh", "--go-only"])
        run(["make", "--no-print-directory", "frontend-check"])
        name = "Gul Candidate" if CHANNEL == "candidate" else "Gul"
        app = output / (name + ".app")
        contents = app / "Contents"
        executable = contents / "MacOS" / "gul"
        executable.parent.mkdir(parents=True, mode=0o755)
        for directory in (app, contents, executable.parent):
            directory.chmod(0o755)
        build_temp = output / ".build"
        build_temp.mkdir(mode=0o700)
        env = dict(os.environ, GOTOOLCHAIN="local", GOWORK="off", GOFLAGS="",
                   GOOS="darwin", GOARCH="arm64", CGO_ENABLED="1",
                   MACOSX_DEPLOYMENT_TARGET="14.0",
                   GOTMPDIR=str(build_temp), TMPDIR=str(build_temp))
        run(["go", "build", "-trimpath", "-tags", "release",
             f"-ldflags=-extldflags=-mmacosx-version-min=14.0 -X github.com/rootkernel/gul/internal/delivery/api.packagedVersion={VERSION} -X main.packageChannel={CHANNEL}",
             "-o", str(executable), "./cmd/gul"], env)
        shutil.rmtree(build_temp)
        executable.chmod(0o755)
        info = {
            "CFBundleExecutable": "gul",
            "CFBundleIdentifier": "xyz.rootkernel.gul.candidate.quiescence" if CHANNEL == "candidate" else "xyz.rootkernel.gul",
            "CFBundleName": name,
            "CFBundlePackageType": "APPL",
            "CFBundleInfoDictionaryVersion": "6.0",
            "CFBundleShortVersionString": VERSION,
            "CFBundleVersion": VERSION,
            "LSMinimumSystemVersion": "14.0.0",
            "NSHighResolutionCapable": True,
        }
        plist = contents / "Info.plist"
        plist.write_bytes(plistlib.dumps(info))
        plist.chmod(0o644)
        if source_identity(output) != source:
            raise ValueError("source changed during packaging; rebuild the current candidate")
        files = [
            {"path": str(path.relative_to(output)), "sha256": digest(path),
             "mode": format(stat.S_IMODE(path.stat().st_mode), "04o")}
            for path in (plist, executable)
        ]
        manifest = {
            "schema": "gul.app-package/v1",
            "version": VERSION,
            "channel": CHANNEL,
            "bundle_identifier": info["CFBundleIdentifier"],
            "platform": "darwin/arm64",
            "minimum_macos": info["LSMinimumSystemVersion"],
            "build_tags": ["release"],
            "go_version": subprocess.check_output(["go", "version"], env=env, text=True).strip(),
            "source": source,
            "toolchain_manifest_sha256": digest(ROOT / "toolchain/versions.env"),
            "frontend_manifest_sha256": digest(ROOT / "internal/delivery/web/dist/bundle-manifest.json"),
            "files": files,
        }
        (output / "package-manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
        print(json.dumps({"package_directory": str(output), "application": str(app),
                          "manifest": str(output / "package-manifest.json")}))
    except Exception:
        current = output.lstat()
        if stat.S_ISDIR(current.st_mode) and (current.st_dev, current.st_ino) == (owned.st_dev, owned.st_ino):
            shutil.rmtree(output)
        raise


if __name__ == "__main__":
    try:
        package()
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        print("Gul packaging failed: " + str(error), file=sys.stderr)
        sys.exit(1)
PY
