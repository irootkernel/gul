"""Bounded headed Session fixtures; separate from functional and M2 campaigns."""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import time

import cleanup
import live
import loopback
import m2_browser

FIRST = "GUL_UI_FIRST"
SECOND = "GUL_UI_SECOND"
ACTIONS = {"open", "state-load", "goto", "snapshot", "click", "fill", "press",
           "screenshot", "reload", "close", "tab-list"}


def publish(path, value):
    raw = value if isinstance(value, bytes) else live.canonical(value)
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600), "wb") as out:
        out.write(raw)


class BrowserTransport(loopback.Transport):
    def __init__(self, request):
        super().__init__(request)
        self.prompts = []

    def responses(self, handler, body):
        user = [item for item in body.get("input", [])
                if isinstance(item, dict) and item.get("role") == "user"]
        latest = user[-1] if user else {}
        content = latest.get("content", [])
        text = "".join(part.get("text", "") for part in content
                       if isinstance(part, dict) and part.get("type") in ("input_text", "text"))
        expected = (FIRST, SECOND)
        with self.lock:
            if self.calls >= 2 or text != expected[self.calls]:
                raise ValueError("browser fixture prompt/order/budget differs")
            self.prompts.append(text)
            self.calls += 1
            ordinal = self.calls
        token = hashlib.sha256(json.dumps(latest, ensure_ascii=False).encode()).hexdigest()[:16]
        self.frames(handler, "browser-response-" + str(ordinal),
                    {"type": "message", "role": "assistant", "id": "browser-final-" + str(ordinal),
                     "content": [{"type": "output_text", "text": "GUL_GATE_B_FINAL " + token}]})


def owned_chrome_temporary(root, request, created_after):
    """Bind Chrome's OS socket directory to this private profile without reading cookie bytes."""
    profile = root / "browser" / "chrome-user-data"
    link = profile / "SingletonSocket"
    if not link.is_symlink():
        return None
    target = Path(os.readlink(link))
    temporary = Path(request["account_environment"]["TMPDIR"]).resolve(strict=True)
    directory = target.parent.resolve(strict=True)
    if (not target.is_absolute() or target.name != "SingletonSocket" or directory.parent != temporary
            or not directory.name.startswith("com.google.Chrome.")):
        raise ValueError("Chrome socket directory is outside its OS temporary boundary")
    mode = directory.lstat()
    if (not stat.S_ISDIR(mode.st_mode) or mode.st_uid != os.getuid()
            or stat.S_IMODE(mode.st_mode) != 0o700 or mode.st_birthtime < created_after
            or set(p.name for p in directory.iterdir()) != {"SingletonSocket", "SingletonCookie"}):
        raise ValueError("Chrome temporary directory identity or inventory differs")
    socket = directory / "SingletonSocket"
    cookie = directory / "SingletonCookie"
    profile_cookie = profile / "SingletonCookie"
    socket_mode = socket.lstat()
    if (socket_mode.st_uid != os.getuid() or not stat.S_ISSOCK(socket_mode.st_mode)
            or not cookie.is_symlink() or not profile_cookie.is_symlink()
            or cookie.lstat().st_uid != os.getuid() or profile_cookie.lstat().st_uid != os.getuid()
            or not os.readlink(cookie) or os.readlink(cookie) != os.readlink(profile_cookie)):
        raise ValueError("Chrome private profile/socket binding differs")
    return {"path": str(directory), "inode": mode.st_ino, "uid": mode.st_uid,
            "socket_inode": socket_mode.st_ino, "cookie_inode": cookie.lstat().st_ino,
            "profile_binding": True,
            "cookie_link_sha256": hashlib.sha256(os.fsencode(os.readlink(cookie))).hexdigest()}


def remove_chrome_temporary(root, request, created_after, absence):
    if not absence.get("physical_absence"):
        raise ValueError("owned browser absence required before socket removal")
    captured = owned_chrome_temporary(root, request, created_after)
    if captured is None:
        return None
    # Recheck the full exact binding immediately before removing only these two entries.
    if owned_chrome_temporary(root, request, created_after) != captured:
        raise ValueError("Chrome temporary identity changed")
    directory = Path(captured["path"])
    (directory / "SingletonSocket").unlink()
    (directory / "SingletonCookie").unlink()
    directory.rmdir()
    return {**captured, "removed": True}


def browser_environment(base, root, runtime):
    browser = root / "browser"
    return {**base["environment"], "HOME": str(browser / "home"), "TMPDIR": str(browser / "tmp"),
            "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(root / "p"),
            "PLAYWRIGHT_DAEMON_SESSION_DIR": str(browser / "cli-sessions"),
            "PATH": str(Path(runtime["node"]["path"]).parent) + ":/usr/bin:/bin:/usr/sbin:/sbin"}


def cli(root, args):
    if not args or args[0] not in ACTIONS:
        raise ValueError("bounded explicit browser CLI action required")
    packet = live.checked_json(root / "browser-packet.json")
    base = live.checked_json(root / "effect-packet.json")
    ready = live.checked_json(root / "browser-ready.json")
    runtime = m2_browser.verify_browser_runtime_environment(packet["browser_runtime"])
    browser = root / "browser"
    # Cookie carriers may be loaded only from this fixture's exact private file.
    if args[0] == "state-load" and args != ["state-load", str(browser / "auth-state.json")]:
        raise ValueError("only this fixture's private storageState is admitted")
    if args[0] in ("open", "goto") and (len(args) < 2 or (args[1].split("/s/")[0] != ready["origin"] and not (ready.get("fresh_creation") and args[1] in (ready["origin"]+"/new", ready["origin"]+"/settings")))):
        raise ValueError("only the owned loopback Gul origin is admitted")
    command = [runtime["node"]["path"], runtime["playwright_cli"]["path"], "--config",
               str(browser / "playwright.json"), "-s=" + packet["browser_session"], *args]
    result = subprocess.run(command, env=browser_environment(base, root, runtime), cwd=browser,
                            capture_output=True, text=True, timeout=60)
    output = result.stdout + result.stderr
    publish(root / "browser-evidence" / (str(time.time_ns()) + "-" + args[0] + ".json"),
            {"argv": command, "exit_code": result.returncode, "output": output})
    print(output)
    for relative in re.findall(r'\((\.playwright-cli/[^)\n]+\.ya?ml)\)', output):
        path = (browser / relative).resolve()
        if path.is_relative_to(browser) and path.is_file():
            print(path.read_text())
    return result.returncode


def run(root):
    request = live.checked_json(root / "request.json")
    if root.resolve(strict=True) != root or request.get("run_root") != str(root):
        raise ValueError("canonical browser root must equal request.run_root")
    base = live.checked_json(root / "effect-packet.json")
    packet = live.checked_json(root / "browser-packet.json")
    grant = live.checked_json(root / "co-browser-grant.json")
    unsigned = {key: value for key, value in packet.items() if key != "approval_sha256"}
    if (hashlib.sha256(live.canonical(unsigned)).hexdigest() != packet["approval_sha256"]
            or grant.get("packet_sha256") != packet["approval_sha256"]
            or packet["base_packet_sha256"] != base["approval_sha256"]
            or live.preflight(request, browser=True) != base
            or live.digest(__file__) != packet["supervisor_sha256"]):
        raise ValueError("exact browser effect grant/source differs")
    runtime = m2_browser.verify_browser_runtime_environment(packet["browser_runtime"])
    browser = root / "browser"
    evidence = root / "browser-evidence"
    for directory in (browser, evidence, browser / "home", browser / "tmp", root / "p"):
        directory.mkdir(mode=0o700, exist_ok=True)
    baseline_table = subprocess.check_output(["/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,command="], text=True)
    baseline = {int(a[1]): " ".join(a[2:7]) for row in baseline_table.splitlines()
                if len(a := row.strip().split(None, 7)) == 8 and a[0] == str(os.getuid())}
    browser_baseline = {row["pid"]: row["birth"] for row in m2_browser.snapshot_process_table()}
    temporary_before = loopback.platform_temporary_inventory(request)
    started_at = time.time()
    records = []
    errors = []
    publication = request["cases"] == [live.PUBLICATION_CASE]
    if publication:
        from publication_results import PublicationTransport, source_hashes
        if packet.get("publication_sources") != source_hashes():
            raise ValueError("exact publication Python source set differs")
        transport = PublicationTransport(request, packet["approval_sha256"])
    else:
        transport = BrowserTransport(request)
    cleanup_packet = {**base, "browser_approval_sha256": packet["approval_sha256"]} if publication else base
    driver = None
    observer_started = False
    def public(args):
        result = subprocess.run([request["images"]["h3"]["path"], *args], env=base["environment"],
                                cwd=request["workspace"], capture_output=True, text=True, timeout=120)
        value = json.loads(result.stdout)
        records.append({"argv": args, "exit_code": result.returncode, "public_envelope": value})
        if result.returncode or not value.get("ok"):
            raise ValueError("public fixture lifecycle failed: " + str(args[:3]))
        return value["data"]
    try:
        transport.start()
        observer_started = True
        public(["profile", "server", "start", live.OBSERVER_PROFILE, "--confirm-server-key",
                request["qualified_profile_server_key"]])
        for args in (["specialist", "policy", "validate", "--workspace", request["workspace"], "--file", request["policy_file"]],
                     ["specialist", "policy", "show", live.PROFILE, "--workspace", request["workspace"]]):
            captured = public(args)
            if ("sha256:" + str(captured.get("snapshot_sha256")) != base["captured_policy_snapshot_digest"]
                    or captured.get("policy", {}).get("policy_name") != live.PROFILE):
                raise ValueError("prepared browser Policy capture differs")
        prepared = loopback.start_creation_profile(request, base)
        if prepared is not None:
            records.append({"kind": "exact Primary preparation", "receipt": prepared})
        publish(Path(request["home"]) / "gate-b-approved-request.json", live.canonical(request))
        env = {**base["environment"], "GUL_NATIVE_APPROVED_REQUEST": str(Path(request["home"]) / "gate-b-approved-request.json"),
               "GUL_NATIVE_APPROVED_REQUEST_SHA256": base["request_sha256"],
               "GUL_NATIVE_APPROVED_PACKET": packet["approval_sha256"]}
        with open(evidence / "driver-output.jsonl", "ab", buffering=0) as log:
            driver = subprocess.Popen([request["images"]["driver"]["path"], "-browser-fixture"],
                                      env=env, cwd=request["workspace"], stdout=log, stderr=log)
            deadline = time.monotonic() + 240
            ready_path = Path(request["home"]) / "browser-ready.json"
            while not ready_path.exists():
                if driver.poll() is not None:
                    raise RuntimeError("browser driver exited before ready")
                if time.monotonic() >= deadline:
                    raise RuntimeError("browser driver readiness operation expired")
                time.sleep(.1)
            ready = live.checked_json(ready_path)
            if m2_browser.certificate_spki_pin("127.0.0.1", request["ports"]["gul"]) != ready["spki_pin"]:
                raise ValueError("fixture certificate differs")
            config = {"browser": {"browserName": "chromium", "isolated": False,
                "userDataDir": str(browser / "chrome-user-data"),
                "launchOptions": {"executablePath": runtime["chrome"]["path"], "headless": False,
                    "args": ["--ignore-certificate-errors-spki-list=" + ready["spki_pin"], "--disable-background-networking"]},
                "contextOptions": {"viewport": {"width": 1440, "height": 900}}}}
            publish(browser / "playwright.json", config)
            publish(root / "browser-ready.json", ready)
            route = "/new" if ready.get("fresh_creation") else "/s/" + ready["session_id"]
            print("READY headed browser fixture " + ready["origin"] + route, flush=True)
            # Driver owns the 600-second UI operation deadline and seeded-only cleanup.
            driver.wait(timeout=850)
    except Exception as error:
        errors.append(type(error).__name__ + ": " + str(error))
        if driver is not None and driver.poll() is None:
            # Signal only the driver's input rendezvous; it settles the same owned Session.
            if not (root / "browser-stop").exists():
                publish(root / "browser-stop", {})
            try:
                driver.wait(timeout=250)
            except subprocess.TimeoutExpired:
                errors.append("driver remains alive; preserve exact fixture custody")
    finally:
        if (root / "browser-ready.json").exists():
            try:
                if cli(root, ["close"]):
                    errors.append("owned browser CLI close failed")
                absent = m2_browser.verify_owned_browser_absence(
                    baseline_identity=browser_baseline, markers=[str(browser), str(root / "p")])
                records.append({"kind": "browser-absence", "result": absent})
                if not absent["physical_absence"]:
                    errors.append("owned browser remains")
                else:
                    removed = remove_chrome_temporary(root, request, started_at, absent)
                    if removed is not None:
                        records.append({"kind": "owned Chrome platform socket cleanup", "receipt": removed})
            except Exception as error:
                errors.append("browser cleanup: " + str(error))
        cleanup_authorized = not publication
        if observer_started:
            try:
                if publication:
                    from group_cleanup import observer_identity
                    inventory = public(["run", "list", "--workspace", request["workspace"]])
                    cleanup.primary_runs(request, cleanup_packet, inventory["items"])
                    observed = cleanup.public(request, base["environment"], ["runtime", "orphan", "inspect"])
                    records.append({"kind": "publication observer binding", "receipt": observer_identity(request, observed, baseline)})
                    cleanup_authorized = True
                public(["profile", "server", "stop", live.OBSERVER_PROFILE, "--operator-file", request["operator_file"],
                        "--confirm-server-key", request["qualified_profile_server_key"]])
            except Exception as error:
                errors.append("observer cleanup: " + str(error))
        try:
            if not cleanup_authorized:
                raise ValueError("publication outcomes/ownership unresolved; preserve fixture custody")
            records.append({"kind": "Primary cleanup",
                            "receipt": cleanup.stop_primary_fixture(request, cleanup_packet, baseline,
                                direct_drainer=request.get("development_candidate") == live.CODEX169_CANDIDATE)})
        except Exception as error:
            errors.append("Primary cleanup: " + str(error))
        transport.stop()
        samples = []
        for _ in range(5):
            table = subprocess.check_output(["/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,command="], text=True)
            samples.append(loopback.remaining_processes(request, table, os.getuid(), os.getpid(), baseline))
            time.sleep(.1)
        additions = set(loopback.platform_temporary_inventory(request)) - set(temporary_before)
        if additions:
            if publication or request["cases"] == [live.FRESH_BROWSER_CASE]:
                records.append({"kind": "shared-platform-temporary-observation", "added_names": sorted(additions),
                    "attribution": "unattributed; presence alone does not establish owned writes or failed cleanup", "removed": False})
            else:
                errors.append("unattributed platform temporary additions")
        inspection = live.checked_json(root / "browser-inspection.json") if (root / "browser-inspection.json").exists() else {}
        protocol_complete = (transport.completed and transport.specialist_turns == 1 and transport.native_calls <= 12
                             if publication else transport.calls == 2 and transport.prompts == [FIRST, SECOND])
        passed = bool(driver is not None and driver.returncode == 0 and inspection.get("functional_pass")
                      and protocol_complete and not transport.failures and not errors and not any(samples))
        publish(evidence / "public-records.json", {"records": records, "cleanup_errors": errors,
            "absence_samples": samples, "responses_requests": transport.calls, "prompts": getattr(transport, "prompts", []),
            "browser_case": request["cases"][0],
            "protocol_failures": transport.failures, "platform_temporary_additions": len(additions),
            "platform_temporary_added_names": sorted(additions)})
        publish(root / "browser-result.json", {"schema": "gul.native-headed-browser-result/v1",
            "status": "passed" if passed else "failed", "driver_exit": driver.returncode if driver else None,
            "inspection": inspection, "cleanup_errors": errors, "full_task_pass": False})
        print(json.dumps({"browser_result": "passed" if passed else "failed", "cleanup_errors": errors}), flush=True)
    return 0 if passed else 1


if __name__ == "__main__":
    if len(sys.argv) < 3 or sys.argv[1] not in ("run", "cli"):
        raise SystemExit("usage: browser_live.py run ROOT | cli ROOT ACTION ...")
    root = live.private(sys.argv[2])
    raise SystemExit(run(root) if sys.argv[1] == "run" else cli(root, sys.argv[3:]))
