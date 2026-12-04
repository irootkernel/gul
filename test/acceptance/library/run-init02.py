#!/usr/bin/env python3
"""Run the isolated dual-binary INIT-02 acceptance or verify its evidence."""

import argparse
import contextlib
import json
import os
from pathlib import Path
import re
import signal
import shutil
import socket
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True

from init02_evidence import (
    DOLGORAE, PORTS, PROTECTED, ROOT, assert_unchanged, digest,
    physical, protected_metadata, require, verify_delivery, verify_package,
    verify_reservations,
)

SYSTEM_PATH = "/usr/bin:/bin:/usr/sbin:/sbin"
CHROME = Path("/Applications/Google Chrome.app")


def checked(argv, *, env=None, cwd=ROOT, body=None, timeout=30):
    result = subprocess.run(argv, cwd=cwd, env=env, input=body, capture_output=True, timeout=timeout)
    require(result.returncode == 0, f"{Path(argv[0]).name} {argv[1]} exited {result.returncode}")
    return result.stdout


def check_ports():
    with contextlib.ExitStack() as stack:
        for port in sorted(PORTS):
            listener = stack.enter_context(socket.socket(socket.AF_INET, socket.SOCK_STREAM))
            listener.bind(("127.0.0.1", port))


def preflight(delivery, dolgorae):
    require(sys.platform == "darwin" and os.uname().machine == "arm64", "INIT-02 requires macOS arm64")
    verify_delivery(delivery)
    require(digest(physical(dolgorae)) == DOLGORAE["sha256"], "Dolgorae binary pin mismatch")
    chrome_version = checked(["/usr/libexec/PlistBuddy", "-c", "Print CFBundleShortVersionString",
                              CHROME / "Contents/Info.plist"]).decode().strip()
    require(chrome_version.startswith("158."), "INIT-02 requires the observed Chrome 158 build")
    verify_reservations()
    check_ports()
    return chrome_version


def sandbox_command(argv):
    # Defense in depth for real binaries that can resolve an account via
    # getpwuid, independently of the explicit scratch HOME and CLI flags.
    rules = ["(version 1)", "(allow default)"]
    for path in PROTECTED.values():
        rules.append(f"(deny file-write* (subpath {json.dumps(str(path))}))")
    return ["/usr/bin/sandbox-exec", "-p", " ".join(rules), *argv]


def provider_preflight(track, binary):
    version = json.loads(checked(sandbox_command([binary, "version", "--json"]), env=track.env, cwd=track.root))
    require(version == {"name": "dolgorae", "version": DOLGORAE["version"], "api_version": DOLGORAE["api_version"]},
            "Dolgorae version or API version differs from the approved v2 binary")
    return {"version": version["version"], "api_version": version["api_version"], "sha256": digest(binary)}


class Track:
    def __init__(self, name):
        self.name = name
        self.root = None
        self.children = []
        self.cleanup_result = None

    def __enter__(self):
        self.before = protected_metadata()
        self.tmp = Path("/tmp").resolve(strict=True)
        self.prior_roots = set(self.tmp.glob("gul-e21-*"))
        # Compare the ledger before any campaign listener is acquired.
        verify_reservations()
        check_ports()
        self.root = Path(tempfile.mkdtemp(prefix="gul-e21-", dir="/tmp")).resolve(strict=True)
        try:
            physical(self.root, directory=True)
            info = self.root.stat()
            require(self.root.parent == self.tmp and info.st_uid == os.getuid()
                    and info.st_mode & 0o777 == 0o700, "campaign root is not owner-only 0700")
            for name in ("k2", "proxy", "home", "config", "cache", "client", "tmp", "dolgorae-home"):
                (self.root / name).mkdir(mode=0o700)
            for name in ("k2", "proxy"):
                require(len(os.fsencode(self.root / name / "cockpit/api.sock")) <= 103,
                        "campaign socket path exceeds sun_path")
            self.env = {
                "HOME": str(self.root / "home"),
                "CFFIXED_USER_HOME": str(self.root / "home"),
                "XDG_CONFIG_HOME": str(self.root / "config"),
                "XDG_CACHE_HOME": str(self.root / "cache"),
                "TMPDIR": str(self.root / "tmp"),
                "PATH": SYSTEM_PATH,
                "LANG": "en_US.UTF-8",
            }
            if self.name == "B":
                (self.root / "origin-state").mkdir(mode=0o700)
                self.env["HAERYONG_TEST_STATE_DIR"] = str(self.root / "origin-state")
        except BaseException:
            self.__exit__(*sys.exc_info())
            raise
        return self

    def start(self, argv, name, *, env=None, pipe=False, protected=False):
        if protected:
            argv = sandbox_command(argv)
        with (self.root / f"{name}.log").open("xb") as log:
            process = subprocess.Popen(argv, cwd=self.root, env=self.env if env is None else env,
                                       start_new_session=True, text=True,
                                       stdin=subprocess.PIPE if pipe else subprocess.DEVNULL,
                                       stdout=subprocess.PIPE if pipe else log, stderr=log)
        self.children.append((name, process))
        return process

    def stop(self, process):
        if process.poll() is None:
            with contextlib.suppress(ProcessLookupError):
                os.killpg(process.pid, signal.SIGTERM)
        try:
            code = process.wait(timeout=10)
        except subprocess.TimeoutExpired:
            with contextlib.suppress(ProcessLookupError):
                os.killpg(process.pid, signal.SIGKILL)
            process.wait(timeout=5)
            raise ValueError("owned process required SIGKILL")
        for pipe in (process.stdin, process.stdout):
            if pipe:
                pipe.close()
        with contextlib.suppress(ProcessLookupError):
            os.killpg(process.pid, 0)
            raise ValueError("owned process group remains")
        return code

    def __exit__(self, *_):
        failures = []
        for name, process in reversed(self.children):
            try:
                self.stop(process)
            except (ValueError, OSError) as error:
                failures.append(f"{name}: {error}")
        for _ in range(25):
            open_files = subprocess.run(["/usr/sbin/lsof", "-nP", "-t", "+D", self.root],
                                        capture_output=True, timeout=15)
            if open_files.returncode == 1 and not open_files.stdout and not open_files.stderr:
                break
            time.sleep(0.12)
        else:
            self.reap_browser_helpers()
            open_files = subprocess.run(["/usr/sbin/lsof", "-nP", "-t", "+D", self.root],
                                        capture_output=True, timeout=15)
            if open_files.returncode != 1 or open_files.stdout or open_files.stderr:
                failures.append("owned scratch open-file scan did not clear")
        if not failures:
            shutil.rmtree(self.root)
        if set(self.tmp.glob("gul-e21-*")) - self.prior_roots:
            failures.append("campaign temporary roots remain")
        unchanged = assert_unchanged(self.before)
        require(not failures, "; ".join(failures))
        self.cleanup_result = {"protected_trees": unchanged, "owned_processes": 0, "scratch_leftovers": 0}

    def reap_browser_helpers(self):
        root = re.escape(str(self.root))
        markers = re.compile(
            rf"(?:--user-data-dir={root}/chrome-[a-z-]+/profile(?:\s|$)"
            rf"|--daemon-session={root}/chrome-[a-z-]+/d/[^\s]+\.session(?:\s|$)"
            rf"|^{root}/wk-[0-9]+/init02-wails\.test(?:\s|$))"
        )
        raw = checked(["/bin/ps", "-axo", "pid,pgid,command"]).decode()
        for row in raw.splitlines()[1:]:
            pid, group, command = row.split(maxsplit=2)
            if pid == group and int(pid) > 1 and markers.search(command):
                with contextlib.suppress(ProcessLookupError):
                    os.killpg(int(pid), signal.SIGTERM)
        time.sleep(0.3)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verify", type=Path)
    parser.add_argument("--preflight", action="store_true")
    parser.add_argument("--k2-root", type=Path)
    parser.add_argument("--dolgorae-bin", type=Path)
    parser.add_argument("--dolgorae-sha256", default=DOLGORAE["sha256"])
    parser.add_argument("--receipt", type=Path)
    parser.add_argument("--allow-dirty", action="store_true")
    args = parser.parse_args()
    if args.verify is not None:
        require(not (args.preflight or args.k2_root or args.dolgorae_bin or args.receipt or args.allow_dirty)
                and args.dolgorae_sha256 == DOLGORAE["sha256"], "--verify is read-only")
        verify_package(args.verify.absolute(), placed=True)
        print("INIT-02 promoted evidence verified")
        return
    def interrupt(signum, _frame):
        raise InterruptedError(f"campaign interrupted by signal {signum}")

    signal.signal(signal.SIGTERM, interrupt)
    require(args.k2_root is not None and args.k2_root.is_absolute(), "an absolute --k2-root is required")
    require(args.dolgorae_bin is not None and args.dolgorae_bin.is_absolute(), "an absolute --dolgorae-bin is required")
    require(args.dolgorae_sha256 == DOLGORAE["sha256"], "Dolgorae SHA-256 must match the approved pin")
    before = protected_metadata()
    try:
        version = preflight(args.k2_root, args.dolgorae_bin)
    finally:
        assert_unchanged(before)
    print(f"INIT-02 artifact and port preflight passed with Chrome {version}", flush=True)
    if args.preflight:
        with Track("A") as track:
            provider_preflight(track, args.dolgorae_bin)
        print("INIT-02 Dolgorae v2 version pin passed", flush=True)
    else:
        require(args.receipt is not None, "--receipt is required for a live campaign")
        from init02_campaign import run_campaign

        run_campaign(args, version, checked, Track, sandbox_command, provider_preflight)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.SubprocessError) as error:
        sys.exit(str(error))
