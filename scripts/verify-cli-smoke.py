#!/usr/bin/env python3
"""Compiled `gul` CLI boundary smoke test with isolated host environment.

Builds `./cmd/gul` into a disposable temp directory (or verifies a supplied
release binary via `--binary`), runs every child invocation under isolated
HOME/CFFIXED_USER_HOME/TMPDIR, scrubbed DOLGORAE_* env vars, minimal PATH, a
temporary 0700 data directory pre-seeded with `dolgorae_enabled: false` and
`dolgorae_auto_start: false`, a free ephemeral non-reserved port, and
`--library-port=-1`. Uses `harness_artifacts.py` for failure-only retention
and guarantees 0/0/0 temp/socket/process cleanup on pass.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import pathlib
import plistlib
import secrets
import signal
import socket
import ssl
import stat
import subprocess
import sys
import time
import urllib.error
import urllib.request

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[1]
if str(ROOT / "frontend/browser") not in sys.path:
    sys.path.insert(0, str(ROOT / "frontend/browser"))
from harness_artifacts import failure_artifacts

RESERVED_PORTS = frozenset({17423, 17425})
MINIMAL_PATH = "/usr/bin:/bin:/usr/sbin:/sbin"


def free_dev_port() -> int:
    for _ in range(32):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
            sock.bind(("127.0.0.1", 0))
            port = int(sock.getsockname()[1])
        if port not in RESERVED_PORTS:
            return port
    raise RuntimeError("could not allocate an unreserved ephemeral port")


def isolated_env(home_dir: pathlib.Path, tmp_dir: pathlib.Path) -> dict[str, str]:
    env = {
        "HOME": str(home_dir),
        "CFFIXED_USER_HOME": str(home_dir),
        "TMPDIR": str(tmp_dir),
        "PATH": MINIMAL_PATH,
    }
    # Explicitly omit all DOLGORAE_*, GUL_*, and inherited user tool paths.
    return env


def write_private_config(data_dir: pathlib.Path, port: int) -> pathlib.Path:
    data_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
    os.chmod(data_dir, 0o700)
    cfg = {
        "schema": "gul.config/v1",
        "revision": 1,
        "port": port,
        "tailnet_host": "",
        "dolgorae_executable": "",
        "dolgorae_enabled": False,
        "dolgorae_auto_start": False,
        "workspace_roots": [],
        "policies": [],
        "defaults": {
            "profile": "",
            "model": "",
            "effort": "",
            "role": "",
            "policy": "",
            "enter_to_send": True,
        },
        "setup_complete": False,
    }
    cfg_path = data_dir / "config.json"
    cfg_path.write_text(json.dumps(cfg, indent=2) + "\n", encoding="utf-8")
    os.chmod(cfg_path, 0o600)
    return cfg_path


def verify_release_manifest(binary: pathlib.Path, manifest_path: pathlib.Path) -> str:
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    if manifest.get("schema") != "gul.app-package/v1":
        raise AssertionError(f"unexpected package manifest schema: {manifest.get('schema')}")
    channel = manifest.get("channel")
    if channel not in ("candidate", "production"):
        raise AssertionError(f"unexpected package channel: {channel}")
    if "release" not in (manifest.get("build_tags") or []):
        raise AssertionError(f"package manifest missing release build tag: {manifest.get('build_tags')}")
    base_dir = manifest_path.parent
    files = manifest.get("files") or []
    if not files:
        raise AssertionError("package manifest lists no files")
    for entry in files:
        rel = entry["path"]
        target = base_dir / rel
        digest = hashlib.sha256(target.read_bytes()).hexdigest()
        if digest != entry["sha256"]:
            raise AssertionError(f"SHA-256 mismatch for {rel}: {digest} != {entry['sha256']}")
        mode = format(stat.S_IMODE(target.stat().st_mode), "04o")
        if mode != entry["mode"]:
            raise AssertionError(f"mode mismatch for {rel}: {mode} != {entry['mode']}")

    meta = subprocess.run(
        ["go", "version", "-m", str(binary)],
        cwd=ROOT,
        capture_output=True,
        text=True,
        check=True,
    ).stdout
    if "\t-tags=release" not in meta and " -tags=release" not in meta:
        raise AssertionError(f"release binary missing -tags=release build setting:\n{meta}")
    return channel


def check_port_closed(port: int) -> bool:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.settimeout(0.5)
        return sock.connect_ex(("127.0.0.1", port)) != 0


def run_smoke(binary: pathlib.Path | None, manifest: pathlib.Path | None, verify_release: bool) -> None:
    label = "verify-cli-smoke-release" if verify_release else "verify-cli-smoke"
    with failure_artifacts(label, prefix="gul-cli-smoke-") as artifacts:
        work = artifacts.dir
        home_dir = work / "home"
        tmp_dir = work / "tmp"
        data_dir = work / "data"
        home_dir.mkdir(mode=0o700)
        tmp_dir.mkdir(mode=0o700)
        port = free_dev_port()
        write_private_config(data_dir, port)

        if binary is None:
            build_dir = work / "build"
            build_dir.mkdir(mode=0o700)
            binary = build_dir / "gul"
            build_env = dict(os.environ, GOTOOLCHAIN="local", GOWORK="off", TMPDIR=str(tmp_dir))
            subprocess.run(
                ["go", "build", "-o", str(binary), "./cmd/gul"],
                cwd=ROOT,
                env=build_env,
                check=True,
                capture_output=True,
                text=True,
            )

        release_channel = None
        if verify_release:
            if manifest is None:
                raise ValueError("--verify-release requires --manifest")
            release_channel = verify_release_manifest(binary, manifest)

        env = isolated_env(home_dir, tmp_dir)
        common_args = [
            "--data-directory", str(data_dir),
            "--port", str(port),
            "--library-port=-1",
        ]

        # 1. launchd-plist renders valid XML plist scoped to isolated HOME/data/port,
        #    and refuses an arbitrary data directory outside Application Support.
        #    For candidate release builds, RenderLaunchdPlist requires "Gul" while
        #    packageDefaults returns "Gul-candidate", so main_darwin.go sets
        #    logDirectory to <data-directory>/logs. For production release builds,
        #    packageDefaults returns "Gul", so logDirectory is ~/Library/Logs/Gul.
        plist_name = "Gul" if verify_release else "Gul-dev"
        plist_data_dir = home_dir / "Library" / "Application Support" / plist_name
        plist_log_dir = (plist_data_dir / "logs") if release_channel == "candidate" else (home_dir / "Library" / "Logs" / plist_name)
        for d in (home_dir / "Library", home_dir / "Library" / "Application Support",
                  home_dir / "Library" / "Logs"):
            d.mkdir(mode=0o755, parents=True, exist_ok=True)
        plist_data_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(plist_data_dir, 0o700)
        plist_log_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
        os.chmod(plist_log_dir, 0o700)
        for log_name in ("stdout.log", "stderr.log"):
            log_file = plist_log_dir / log_name
            log_file.write_bytes(b"")
            os.chmod(log_file, 0o600)
        plist_proc = subprocess.run(
            [str(binary), "launchd-plist", "--data-directory", str(plist_data_dir),
             "--port", str(port), "--library-port=-1"],
            cwd=work, env=env, capture_output=True, text=True, timeout=30,
        )
        if plist_proc.returncode != 0:
            raise AssertionError(f"launchd-plist failed ({plist_proc.returncode}): {plist_proc.stderr}")
        plist_data = plistlib.loads(plist_proc.stdout.encode("utf-8"))
        prog_args = plist_data.get("ProgramArguments") or []
        if str(plist_data_dir) not in prog_args or str(port) not in prog_args:
            raise AssertionError(f"launchd-plist missing isolated args: {prog_args}")
        bad_plist = subprocess.run(
            [str(binary), "launchd-plist", *common_args],
            cwd=work, env=env, capture_output=True, text=True, timeout=30,
        )
        if bad_plist.returncode == 0:
            raise AssertionError("launchd-plist unexpectedly accepted non-standard data dir")

        # 2. diagnose --json before serve reports valid schema and not_bound.
        pre_diag = subprocess.run(
            [str(binary), "diagnose", "--json", *common_args],
            cwd=work, env=env, capture_output=True, text=True, timeout=30,
        )
        pre_report = json.loads(pre_diag.stdout)
        if pre_report.get("schema") != "gul.diagnose/v1":
            raise AssertionError(f"unexpected diagnose schema: {pre_report}")
        if pre_report.get("bound", {}).get("status") != "not_bound":
            raise AssertionError(f"expected not_bound before serve: {pre_report}")

        # 3. Development build refuses production data dir and reserved port.
        if not verify_release:
            prod_data = home_dir / "Library" / "Application Support" / "Gul"
            guard_data = subprocess.run(
                [str(binary), "diagnose", "--json", "--data-directory", str(prod_data),
                 "--port", str(port), "--library-port=-1"],
                cwd=work, env=env, capture_output=True, text=True, timeout=30,
            )
            if guard_data.returncode == 0 or "refuse production" not in guard_data.stderr:
                raise AssertionError(f"dev guard did not refuse production data dir: rc={guard_data.returncode} stderr={guard_data.stderr}")
            if prod_data.exists():
                raise AssertionError("dev guard created production data directory")

            guard_port = subprocess.run(
                [str(binary), "diagnose", "--json", "--data-directory", str(data_dir),
                 "--port", "17423", "--library-port=-1"],
                cwd=work, env=env, capture_output=True, text=True, timeout=30,
            )
            if guard_port.returncode == 0 or "refuse production" not in guard_port.stderr:
                raise AssertionError(f"dev guard did not refuse reserved port: rc={guard_port.returncode} stderr={guard_port.stderr}")

        # 4. serve health check + diagnose --json + clean SIGTERM shutdown.
        serve_log = work / "serve.log"
        with serve_log.open("wb") as log_fh:
            proc = subprocess.Popen(
                [str(binary), "serve", *common_args],
                cwd=work,
                env=env,
                stdout=log_fh,
                stderr=subprocess.STDOUT,
                start_new_session=True,
            )
            try:
                deadline = time.monotonic() + 20.0
                report = None
                last_err = ""
                while time.monotonic() < deadline:
                    if proc.poll() is not None:
                        raise AssertionError(f"gul serve exited early ({proc.returncode}): {serve_log.read_text(errors='replace')}")
                    diag = subprocess.run(
                        [str(binary), "diagnose", "--json", *common_args],
                        cwd=work, env=env, capture_output=True, text=True, timeout=10,
                    )
                    if diag.returncode == 0:
                        candidate = json.loads(diag.stdout)
                        if (
                            candidate.get("schema") == "gul.diagnose/v1"
                            and candidate.get("ok") is True
                            and candidate.get("bound", {}).get("status") == "bound"
                            and candidate.get("local_delivery", {}).get("status") == "verified"
                            and candidate.get("bound", {}).get("port") == port
                        ):
                            report = candidate
                            break
                    last_err = diag.stdout + diag.stderr
                    time.sleep(0.15)
                if report is None:
                    raise AssertionError(f"gul serve did not pass diagnose --json: {last_err}")

                # Verify runtime owner state file permissions and live Attach bootstrap contract.
                state_path = data_dir / "core.json"
                st = state_path.lstat()
                if not stat.S_ISREG(st.st_mode) or stat.S_IMODE(st.st_mode) != 0o600 or st.st_uid != os.getuid():
                    raise AssertionError(f"unexpected core.json mode/uid: {oct(st.st_mode)} uid={st.st_uid}")
                owner = json.loads(state_path.read_text())

                # Verify loopback HTTPS serves cleanly using the host's public cert pin.
                cert_path = data_dir / "localhost.pem"
                tls = ssl.create_default_context(cafile=str(cert_path))
                req = urllib.request.Request(
                    f"https://127.0.0.1:{port}/",
                    headers={"Host": f"127.0.0.1:{port}"},
                )
                try:
                    with urllib.request.urlopen(req, context=tls, timeout=5) as resp:
                        if resp.status not in (200, 302, 303):
                            raise AssertionError(f"unexpected HTTPS root status: {resp.status}")
                except urllib.error.HTTPError as err:
                    raise AssertionError(f"HTTPS root failed: {err.code}") from err

                # Exercise live Attach endpoint (/_gul/native-bootstrap): valid capability succeeds,
                # wrong capability is rejected.
                challenge = secrets.token_urlsafe(32)
                attach_req = urllib.request.Request(
                    f"https://127.0.0.1:{port}/_gul/native-bootstrap",
                    data=json.dumps({"challenge": challenge}).encode("utf-8"),
                    headers={
                        "Host": f"127.0.0.1:{port}",
                        "Content-Type": "application/json",
                        "X-Gul-Native-Host": owner["capability"],
                    },
                    method="POST",
                )
                with urllib.request.urlopen(attach_req, context=tls, timeout=5) as resp:
                    if resp.status != 200:
                        raise AssertionError(f"native-bootstrap unexpected status: {resp.status}")
                    boot = json.loads(resp.read(4097).decode("utf-8"))
                if (
                    boot.get("instance") != owner["instance"]
                    or boot.get("challenge") != challenge
                    or not isinstance(boot.get("desktopCredential"), str)
                    or len(boot["desktopCredential"]) < 32
                    or boot.get("runtime") is not None
                ):
                    raise AssertionError("native-bootstrap response failed Attach contract validation")

                bad_attach_req = urllib.request.Request(
                    f"https://127.0.0.1:{port}/_gul/native-bootstrap",
                    data=json.dumps({"challenge": challenge}).encode("utf-8"),
                    headers={
                        "Host": f"127.0.0.1:{port}",
                        "Content-Type": "application/json",
                        "X-Gul-Native-Host": "0" * len(owner["capability"]),
                    },
                    method="POST",
                )
                try:
                    with urllib.request.urlopen(bad_attach_req, context=tls, timeout=5) as resp:
                        raise AssertionError(f"wrong native capability unexpectedly succeeded: {resp.status}")
                except urllib.error.HTTPError as err:
                    if err.code not in (401, 403):
                        raise AssertionError(f"wrong native capability returned unexpected HTTP {err.code}") from err
            finally:
                if proc.poll() is None:
                    os.killpg(proc.pid, signal.SIGTERM)
                    try:
                        proc.wait(timeout=15)
                    except subprocess.TimeoutExpired:
                        os.killpg(proc.pid, signal.SIGKILL)
                        proc.wait(timeout=5)
            if proc.returncode != 0:
                raise AssertionError(f"gul serve exited non-zero on SIGTERM ({proc.returncode}): {serve_log.read_text(errors='replace')}")
            if not check_port_closed(port):
                raise AssertionError(f"port {port} remained bound after SIGTERM shutdown")

        print(f"CLI smoke passed ({label}, port={port})", flush=True)


def main() -> None:
    def _handle_sigterm(_signum, _frame):
        raise SystemExit(143)
    signal.signal(signal.SIGTERM, _handle_sigterm)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=pathlib.Path, default=None, help="pre-built gul executable to test")
    parser.add_argument("--manifest", type=pathlib.Path, default=None, help="package-manifest.json for --verify-release")
    parser.add_argument("--verify-release", action="store_true", help="verify release (candidate or production) manifest and -tags=release")
    args = parser.parse_args()
    run_smoke(args.binary, args.manifest, args.verify_release)


if __name__ == "__main__":
    main()
