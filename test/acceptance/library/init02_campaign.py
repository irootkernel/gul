"""Orchestration and safe receipt generation for the live INIT-02 campaign."""

import hashlib
import json
import os
from pathlib import Path
import tempfile

from init02_evidence import (
    BASE, EVIDENCE, K2 as PINS, ROOT, assert_unchanged, digest, manifest_for, physical, protected_metadata,
    redacted, require, verify_package,
)
from init02_k2 import K2
from init02_runtime import Runtime
from init02_scenarios import CampaignChecks


GO = ["bash", "scripts/with-test-go.sh", "env", "GOTOOLCHAIN=local", "go"]


def file_inventory(names):
    paths = sorted(os.fsdecode(name) for name in names.split(b"\0") if name)
    return [{"path": path, "sha256": digest(physical(ROOT / path))} for path in paths]


def source_identity(checked):
    head = checked(["git", "rev-parse", "HEAD"]).decode().strip()
    require(head == BASE, "campaign HEAD differs from the approved baseline")
    raw = checked(["git", "diff", "--binary", "--no-ext-diff", "--no-textconv", "HEAD", "--"])
    tracked = file_inventory(checked(["git", "diff", "--name-only", "-z", "HEAD", "--"]))
    untracked = file_inventory(checked(["git", "ls-files", "--others", "--exclude-standard", "-z"]))
    source = {"commit": head, "dirty": bool(raw or untracked), "working_diff_sha256": hashlib.sha256(raw).hexdigest(),
              "untracked_files": untracked}
    return source, tracked


def receipt_path(path):
    require(path.is_absolute(), "campaign receipt must be an absolute scratch path")
    parent = path.parent.resolve(strict=True)
    temp = Path("/tmp").resolve(strict=True)
    require(parent != temp and parent.is_relative_to(temp) and parent.stat().st_uid == os.getuid()
            and parent.stat().st_mode & 0o777 == 0o700, "campaign receipt needs its own private scratch directory")
    final = parent / path.name
    require(not os.path.lexists(final), "campaign receipt already exists")
    return final


def write_json(path, data):
    raw = json.dumps(data, indent=2, sort_keys=True) + "\n"
    redacted(raw)
    with path.open("x") as file:
        file.write(raw)


def run_campaign(args, chrome, checked, Track, sandbox_command, provider_preflight):
    receipt = receipt_path(args.receipt)
    original_umask = os.umask(0o077)
    before = protected_metadata()
    status = {"scenarios": {}, "tracks": {}, "commands": {}, "chrome": chrome}
    stage = "initialization"
    existing = set(Path("/tmp").resolve().glob("gul-e21-*"))
    try:
        with tempfile.TemporaryDirectory(prefix="gul-e21-build-", dir="/tmp") as temporary:
            output = Path(temporary).resolve()
            stage = "candidate build"
            source, tracked = source_identity(checked)
            require(args.allow_dirty or not source["dirty"], "--allow-dirty is required for an inventoried working candidate")
            print("INIT-02 building Candidate.app and race companion", flush=True)
            package = output / "app"
            checked(["make", "app", "APP_CHANNEL=candidate", f"APP_OUTPUT={package}"], timeout=720)
            status["commands"]["make app APP_CHANNEL=candidate"] = 0
            manifest = json.loads((package / "package-manifest.json").read_text())
            require(manifest["source"] == source and manifest["channel"] == "candidate"
                    and manifest["build_tags"] == ["release"], "app package manifest differs from the source inventory")
            exe = package / "Gul Candidate.app/Contents/MacOS/gul"
            candidate = digest(exe)
            expected_exe = next(item for item in manifest["files"] if item["path"].endswith("/MacOS/gul"))
            require(expected_exe["sha256"] == candidate, "packaged executable differs from app manifest")
            release_sources = json.loads(checked([*GO, "list", "-tags", "release", "-json", "./internal/desktop"]))
            probe_sources = {"library_probe_darwin.go", "library_probe_darwin.m", "init02_wails_darwin_test.go"}
            require(not probe_sources.intersection(name for kind in ("CgoFiles", "MFiles", "TestGoFiles")
                                                   for name in release_sources.get(kind, [])),
                    "release package includes native test probe sources")
            markers = (b"gulProbeLibraryEvaluate", b"gulProbeMarker", b"gulRegisterLibraryProbe", b"TestInit02NativeWailsK2")
            released = exe.read_bytes()
            require(not any(marker in released for marker in markers), "Candidate.app includes native test probe code")
            del released
            native = output / "init02-wails.test"
            checked([*GO, "test", "-c", "-race", "-tags", "gul_test_probe", "-o", native, "./internal/desktop"], timeout=240)
            native_bytes = native.read_bytes()
            require(all(marker in native_bytes for marker in markers), "tagged WKWebView test lacks the native probe positive control")
            del native_bytes
            status["commands"]["go test -c -race -tags gul_test_probe ./internal/desktop"] = 0
            status["release_probe_audit"] = {"release_sources": 0, "release_binary_markers": 0, "tagged_test_binary_markers": len(markers)}
            checks = CampaignChecks(checked, status, native)
            companion = output / "init02-host"
            checked([*GO, "build", "-race", "-o", companion, "./test/acceptance/library/cmd/init02-host"], timeout=240)
            status["commands"]["go build -race init02-host"] = 0

            for name in ("A", "B"):
                stage = f"Track {name} setup"
                print(f"INIT-02 Track {name} allocating scratch and seeding pinned K2", flush=True)
                track = Track(name)
                try:
                    with track:
                        provider_pin = provider_preflight(track, args.dolgorae_bin)
                        k2 = K2(track, args.k2_root, checked, sandbox_command)
                        k2.command("init")
                        k2.launch()
                        k2.pair()
                        rows = k2.install_fixtures()
                        if name == "B":
                            k2.configure_origins(rows["mapped"]["version"])
                        runtime = Runtime(track, companion, checked)
                        runtime.start_proxy()
                        if name == "A":
                            checks.track_a(runtime, k2, rows, exe, args.dolgorae_bin)
                        else:
                            runtime.certificate(track.root / "renderer.pem")
                            runtime.start("renderer")
                            checks.track_b(runtime, k2, rows)
                except (ValueError, OSError) as error:
                    if track.cleanup_result is None:
                        raise
                    reason = str(error)
                    try:
                        redacted(reason)
                    except ValueError:
                        reason = type(error).__name__ + " with private diagnostics"
                    status.setdefault("track_failures", {})[name] = reason
                    print(f"INIT-02 Track {name} stopped: {reason}", flush=True)
                finally:
                    status["tracks"][name] = track.cleanup_result or {"status": "cleanup_not_verified"}

            stage = "evidence assembly"
            require(source_identity(checked) == (source, tracked), "working source changed during the live campaign")
            require(not status.get("track_failures")
                    and set(status["scenarios"]) == {f"S{i}" for i in range(1, 13)} | {"5.3", "5.4"}
                    and all(row["status"] == "pass" for row in status["scenarios"].values()),
                    "at least one live acceptance observation did not pass")
            target = receipt.parent / candidate
            target.mkdir(mode=0o700)
            write_json(target / "scenarios.json", status["scenarios"])
            write_json(target / "checks.json", {
                "commands": status["commands"], "tracks": status["tracks"], "compatibility": checks.compatibility,
                "chrome": chrome, "release_probe_audit": status["release_probe_audit"],
            })
            write_json(target / "pins.json", {
                "candidate_sha256": candidate, "git_head": source["commit"], "source_dirty": source["dirty"],
                "working_diff_sha256": source["working_diff_sha256"], "untracked_files": source["untracked_files"],
                "tracked_files": tracked,
                "package_manifest_sha256": digest(package / "package-manifest.json"), "k2": PINS,
                "k2_twin_difference": "same producer archive and release flags; haeryong_test_state selects cmd/haeryong/state_test_state.go in place of cmd/haeryong/state_prod.go",
                "dolgorae": provider_pin,
                "dolgorae_plan_departure": "v0.1.3 exposed v1 machine_cli and local_grpc; the shipped Gul requires v2 local HTTP over UDS",
                "track_a_opens": status["tracks"]["A_proxy"],
                "binary_sha256": {"candidate_app": candidate, "init02-host": digest(companion),
                                  "TestInit02NativeWailsK2": digest(native)},
                "executables": checks.executables,
            })
            write_json(target / "frame-policies.json", checks.frame)
            summary = "\n".join(checks.logs) + "\n"
            redacted(summary)
            (target / "redacted-logs.txt").write_text(summary)
            write_json(target / "manifest.json", manifest_for(target, source["commit"]))
            verify_package(target, placed=False)
            status["package"] = (EVIDENCE / candidate).as_posix()
    except BaseException:
        status["failed_stage"] = stage
        raise
    finally:
        try:
            status["protected_trees"] = assert_unchanged(before)
            require(not set(Path("/tmp").resolve().glob("gul-e21-*")) - existing, "owned campaign roots remain")
        finally:
            write_json(receipt, status)
            os.umask(original_umask)
