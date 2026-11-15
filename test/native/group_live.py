"""One explicitly granted Group/native/headed-reader campaign, outside other modes."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time

import browser_live
import cleanup
import group_cleanup
import group_results
import live
import loopback
import m2_browser


def record_platform_additions(records, additions):
    if additions:
        records.append({"kind": "shared-platform-temporary-observation", "added_names": sorted(additions),
                        "attribution": "unattributed; presence alone proves neither this run's write nor failed owned cleanup",
                        "removed": False})


def group_campaign_pass(driver_exit, inspection, probe, requests, errors, samples):
    count = len(probe.released)
    return bool(driver_exit == 0 and inspection.get("functional_pass")
                and probe.finished == {"prep", "release"} and probe.issued == {"a", "b", "synthesis"}
                and count in (1, 2) and probe.calls == 5 + count and requests == 10 + count
                and not probe.protocol_failures and not errors and not any(samples))


def settle_native(request, base, approval, baseline, public, records, errors):
    """One ordinary observer Stop, then the unchanged Root-only teardown."""
    try:
        listed = public(["run", "list", "--workspace", request["workspace"]])
        group_cleanup.primary_runs(request, listed["items"], approval)
    except Exception as error:
        errors.append("Group logical cleanup unproved: " + str(error))
        return
    try:
        census = {"data": public(["runtime", "orphan", "inspect"])}
        binding = group_cleanup.observer_identity(request, census, baseline)
        records.append({"kind": "retained-observer-launch-identity", "receipt": binding})
        public(["profile", "server", "stop", live.OBSERVER_PROFILE, "--operator-file", request["operator_file"],
                "--confirm-server-key", request["qualified_profile_server_key"]])
    except Exception as error:
        errors.append("exact observer public Stop: " + str(error))
    try:
        records.append({"kind": "Root-only fixture cleanup",
            "receipt": cleanup.stop_primary_fixture(request, {**base, "group_approval_sha256": approval}, baseline)})
    except Exception as error:
        errors.append("strict Root fixture cleanup: " + str(error))


def run(root):
    request = live.checked_json(root / "request.json")
    if str(root) != request.get("run_root") or root.resolve() != root:
        raise ValueError("canonical supervisor root differs from approved request")
    base = live.checked_json(root / "effect-packet.json")
    packet = live.checked_json(root / "browser-packet.json")
    grant = live.checked_json(root / "co-group-grant.json")
    unsigned = {key: value for key, value in packet.items() if key != "approval_sha256"}
    if (hashlib.sha256(live.canonical(unsigned)).hexdigest() != packet["approval_sha256"]
            or grant.get("packet_sha256") != packet["approval_sha256"]
            or packet.get("base_packet_sha256") != base["approval_sha256"]
            or live.preflight(request, group=True) != base
            or live.digest(__file__) != packet.get("supervisor_sha256")):
        raise ValueError("exact Group effect grant/source differs")
    runtime = m2_browser.verify_browser_runtime_environment(packet["browser_runtime"])
    browser = root / "browser"
    evidence = root / "browser-evidence"
    for directory in (browser, evidence, browser / "home", browser / "tmp", root / "p"):
        directory.mkdir(mode=0o700, exist_ok=True)
    table = subprocess.check_output(["/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,command="], text=True)
    baseline = {int(a[1]): " ".join(a[2:7]) for row in table.splitlines()
                if len(a := row.strip().split(None, 7)) == 8 and a[0] == str(os.getuid())}
    browser_baseline = {row["pid"]: row["birth"] for row in m2_browser.snapshot_process_table()}
    before = loopback.platform_temporary_inventory(request)
    started = time.time()
    transport = group_results.GroupTransport(request, packet["approval_sha256"])
    records = []
    errors = []
    driver = None
    observer_started = False

    def public(args):
        result = subprocess.run([request["images"]["h3"]["path"], *args], env=base["environment"],
                                cwd=request["workspace"], capture_output=True, text=True, timeout=120)
        envelope = json.loads(result.stdout)
        records.append({"argv": args, "exit_code": result.returncode, "public_envelope": envelope})
        if result.returncode or not envelope.get("ok"):
            raise ValueError("public Group fixture lifecycle failed: " + str(args[:3]))
        return envelope["data"]

    try:
        transport.start()
        observer_started = True
        public(["profile", "server", "start", live.OBSERVER_PROFILE, "--confirm-server-key",
                request["qualified_profile_server_key"]])
        for args in (["specialist", "policy", "validate", "--workspace", request["workspace"], "--file", request["policy_file"]],
                     ["specialist", "policy", "show", live.PROFILE, "--workspace", request["workspace"]]):
            captured = public(args)
            if (captured.get("policy", {}).get("policy_name") != live.PROFILE
                    or "sha256:" + str(captured.get("snapshot_sha256")) != base["captured_policy_snapshot_digest"]):
                raise ValueError("native Group preparation Policy capture changed")
        browser_live.publish(Path(request["home"]) / "gate-b-approved-request.json", live.canonical(request))
        env = {**base["environment"], "GUL_NATIVE_APPROVED_REQUEST": str(Path(request["home"]) / "gate-b-approved-request.json"),
               "GUL_NATIVE_APPROVED_REQUEST_SHA256": base["request_sha256"],
               "GUL_NATIVE_APPROVED_PACKET": packet["approval_sha256"]}
        with open(evidence / "driver-output.jsonl", "ab", buffering=0) as log:
            driver = subprocess.Popen([request["images"]["driver"]["path"], "-group-fixture"],
                                      env=env, cwd=request["workspace"], stdout=log, stderr=log)
            ready_path = Path(request["home"]) / "browser-ready.json"
            deadline = time.monotonic() + 480
            while not ready_path.exists():
                if driver.poll() is not None:
                    raise RuntimeError("Group driver exited before browser rendezvous")
                if time.monotonic() >= deadline:
                    raise RuntimeError("Group preparation operation expired")
                time.sleep(.1)
            ready = live.checked_json(ready_path)
            if m2_browser.certificate_spki_pin("127.0.0.1", request["ports"]["gul"]) != ready["spki_pin"]:
                raise ValueError("Group fixture certificate differs")
            config = {"browser": {"browserName": "chromium", "isolated": False,
                "userDataDir": str(browser / "chrome-user-data"),
                "launchOptions": {"executablePath": runtime["chrome"]["path"], "headless": False,
                    "args": ["--ignore-certificate-errors-spki-list=" + ready["spki_pin"], "--disable-background-networking"]},
                "contextOptions": {"viewport": {"width": 1440, "height": 900}}}}
            browser_live.publish(browser / "playwright.json", config)
            browser_live.publish(root / "browser-ready.json", ready)
            print("READY headed Group readers " + ready["origin"] + "/s/" + ready["session_id"], flush=True)
            driver.wait(timeout=850)
    except Exception as error:
        errors.append(type(error).__name__ + ": " + str(error))
        transport.probe.stop()
        if driver is not None and driver.poll() is None:
            if (root / "browser-ready.json").exists() and not (root / "browser-stop").exists():
                browser_live.publish(root / "browser-stop", {})
            try:
                driver.wait(timeout=300)
            except subprocess.TimeoutExpired:
                errors.append("owned driver alive; preserve exact fixture custody")
    finally:
        if (root / "browser-ready.json").exists():
            try:
                if browser_live.cli(root, ["close"]):
                    errors.append("owned Group browser CLI close failed")
                absent = m2_browser.verify_owned_browser_absence(
                    baseline_identity=browser_baseline, markers=[str(browser), str(root / "p")])
                records.append({"kind": "owned-browser-absence", "result": absent})
                if not absent["physical_absence"]:
                    errors.append("owned browser remains")
                else:
                    removed = browser_live.remove_chrome_temporary(root, request, started, absent)
                    if removed is not None:
                        records.append({"kind": "owned-Chrome-socket-cleanup", "receipt": removed})
            except Exception as error:
                errors.append("browser cleanup: " + str(error))
        # Never stop a Profile still backing an unknown/active Group member.
        if observer_started:
            settle_native(request, base, packet["approval_sha256"], baseline, public, records, errors)
        transport.stop()
        samples = []
        for _ in range(5):
            table = subprocess.check_output(["/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,command="], text=True)
            samples.append(loopback.remaining_processes(request, table, os.getuid(), os.getpid(), baseline))
            time.sleep(.1)
        additions = set(loopback.platform_temporary_inventory(request)) - set(before)
        record_platform_additions(records, additions)
        inspection = live.checked_json(root / "browser-inspection.json") if (root / "browser-inspection.json").exists() else {}
        probe = transport.probe
        count = len(probe.released)
        passed = bool(driver is not None and not transport.failures and group_campaign_pass(
            driver.returncode, inspection, probe, transport.calls, errors, samples))
        browser_live.publish(evidence / "public-records.json", {"records": records, "cleanup_errors": errors,
            "whole_owned_absence_samples": samples, "responses_requests": transport.calls, "native_tool_calls": probe.calls,
            "specialist_turns": probe.specialist_turns, "unique_members": count,
            "protocol_failures": transport.failures + probe.protocol_failures,
            "platform_temporary_added_names": sorted(additions)})
        browser_live.publish(root / "group-campaign-result.json", {"schema": "gul.native-group-campaign-result/v1",
            "status": "passed" if passed else "failed", "driver_exit": driver.returncode if driver else None,
            "inspection": inspection, "cleanup_errors": errors, "full_f7_pass": False, "full_task_pass": False})
        print(json.dumps({"group_result": "passed" if passed else "failed", "cleanup_errors": errors}), flush=True)
    return 0 if passed else 1


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: group_live.py ROOT")
    raise SystemExit(run(live.private(sys.argv[1])))
