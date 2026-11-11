#!/usr/bin/env python3
"""Real-browser Case 7 D4 600s load, focus-handoff, and paint-correlation harness for M2.

Connects 3 isolated authenticated browser contexts (via Playwright CLI against
real Chrome) to the live Gul HTTPS origin over the 10-session active native pool +
500 synthetic CLOSED Gul-cache rows, enforces the 6-watched-session cap, rotates
normal UI focus across all 10 active sessions, drives foreground answer and
approval turns, and records clock-bracketed S -> R_pub -> G_commit -> T_paint
latency receipts.

Authentication is performed in Python over HTTPS (verifying the server SPKI pin)
to create three independent owner-only 0600 Playwright storageState files; the
Gul password is never passed in CLI argv or interpolated into run-code scripts.
"""
import base64
import hashlib
import http.client
import json
import math
import os
import pathlib
import plistlib
import re
import ssl
import stat
import subprocess
import sys
import tempfile
import time
import urllib.request

sys.dont_write_bytecode = True

HERE = pathlib.Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))
import live as gate_b_live
import m2_live

D4_SPEC_SCHEMA = "gul.native-m2-d4-telemetry-spec/v1"
D4_STORAGE_SPEC_SCHEMA = "gul.native-m2-d4-storage-spec/v1"
D4_RECEIPT_SCHEMA = "gul.native-m2-d4-browser-receipt/v1"
D4_POOL_SEAM_INPUT_SCHEMA = "gul.native-m2-d4-pool-seam-input/v1"
D4_LOAD_CAMPAIGN_RECEIPT_SCHEMA = "gul.native-m2-d4-load-campaign-receipt/v1"

REQUIRED_BROWSER_RUNTIME_IDENTITIES = ("python", "node", "playwright_cli", "chrome")

# Authoritative gul.v2 RPC routes, enums, and UI selectors verified against
# api/proto/gul/v2/gul.proto, frontend/src/i18n/ko.ts, frontend/src/read-app.tsx,
# and frontend/src/read-operator.tsx.
V2_ROUTES = {
    "auth_login": "/gul.v2.AuthService/Login",
    "auth_get_session": "/gul.v2.AuthService/GetSession",
    "list_sessions": "/gul.v2.SessionService/ListSessions",
    "get_session": "/gul.v2.SessionService/GetSession",
    "get_draft": "/gul.v2.SessionService/GetDraft",
    "save_draft": "/gul.v2.SessionService/SaveDraft",
    "submit": "/gul.v2.SessionService/Submit",
    "list_interactions": "/gul.v2.OperatorService/ListInteractions",
    "get_interaction": "/gul.v2.OperatorService/GetInteraction",
    "resolve_interaction": "/gul.v2.OperatorService/ResolveInteraction",
    "list_conversation": "/gul.v2.ConversationService/ListConversation",
    "events_focus": "/gul.v2.EventsService/Focus",
}

V2_ENUMS = {
    "session_state_idle": "SESSION_STATE_IDLE",
    "session_state_active": "SESSION_STATE_ACTIVE",
    "session_state_needs_attention": "SESSION_STATE_NEEDS_ATTENTION",
    "session_state_closed": "SESSION_STATE_CLOSED",
    "attempt_status_accepted": "ATTEMPT_STATUS_ACCEPTED",
    "interaction_state_pending": "INTERACTION_STATE_PENDING",
    "interaction_decision_accept_once": "INTERACTION_DECISION_ACCEPT_ONCE",
}

UI_SELECTORS = {
    "app_root": "div.read-app",
    "main_shell": "main.read-main",
    "connection_status": '.read-connection[role="status"]',
    "session_detail": "section.read-detail",
    "timeline": "#read-timeline",
    "answer_message": "article.read-message.read-answer",
    "approval_card": "article.read-approval[data-interaction-id]",
    "composer_label": "지시사항 초안",
    "save_draft_button": "초안 저장",
    "send_button": "전송",
    "accept_once_button": "이번만 승인",
    "command_approval_heading": "명령 실행 승인",
    "connected_text": "연결됨",
}


def certificate_spki_pin(host, port):
    pem = ssl.get_server_certificate((host, int(port)))
    der = ssl.PEM_cert_to_DER_cert(pem)
    proc = subprocess.run(
        ["/usr/bin/openssl", "x509", "-inform", "DER", "-pubkey", "-noout"],
        input=der,
        capture_output=True,
        check=True,
        timeout=10,
    )
    lines = [
        line.strip()
        for line in proc.stdout.decode("ascii").splitlines()
        if line and not line.startswith("-----")
    ]
    spki_der = base64.b64decode("".join(lines))
    return base64.b64encode(hashlib.sha256(spki_der).digest()).decode("ascii")


def write_private_json(path, payload):
    path = pathlib.Path(path)
    try:
        prior = path.lstat()
    except FileNotFoundError:
        prior = None
    if prior is not None and (
        not stat.S_ISREG(prior.st_mode)
        or stat.S_IMODE(prior.st_mode) != 0o600
        or prior.st_uid != os.getuid()
        or prior.st_nlink != 1
    ):
        raise ValueError(f"refusing to overwrite unsafe file: {path}")
    fd, tmp = tempfile.mkstemp(prefix="." + path.name + ".", dir=str(path.parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            json.dump(payload, f, sort_keys=True)
            f.write("\n")
            f.flush()
            os.fsync(f.fileno())
        os.chmod(tmp, 0o600)
        os.replace(tmp, path)
    finally:
        pathlib.Path(tmp).unlink(missing_ok=True)


def read_jsonl_records(path):
    path = pathlib.Path(path)
    if not path.exists():
        return []
    out = []
    for raw in path.read_text(encoding="utf-8").splitlines():
        raw = raw.strip()
        if raw:
            out.append(json.loads(raw))
    return out


def p95_and_max(values):
    if not values:
        return 0.0, 0.0
    ordered = sorted(float(v) for v in values)
    idx = max(0, min(len(ordered) - 1, int(math.ceil(0.95 * len(ordered))) - 1))
    return round(ordered[idx], 3), round(ordered[-1], 3)


def inspect_chrome_bundle_version(chrome_executable):
    exe_path = pathlib.Path(chrome_executable)
    info_plist = exe_path.parent.parent / "Info.plist"
    if not info_plist.is_file():
        raise ValueError(f"Chrome Info.plist not found at {info_plist}")
    with open(info_plist, "rb") as fp:
        pl = plistlib.load(fp)
    version = str(pl.get("CFBundleShortVersionString") or "")
    if not version:
        raise ValueError(f"CFBundleShortVersionString missing in {info_plist}")
    return version


def verify_browser_runtime_environment(browser_runtime):
    """Verifies explicit closed browser_runtime (python, node, playwright_cli, chrome) paths, versions, and SHA-256 digests without launching Chrome."""
    if not isinstance(browser_runtime, dict) or set(browser_runtime) != set(REQUIRED_BROWSER_RUNTIME_IDENTITIES):
        raise ValueError(
            "browser_runtime requires exact python, node, playwright_cli, and chrome entries; refusing PATH/default fallback"
        )
    verified = {}
    for name in REQUIRED_BROWSER_RUNTIME_IDENTITIES:
        entry = browser_runtime.get(name)
        if not isinstance(entry, dict) or set(entry) != {"path", "version", "sha256"}:
            raise ValueError(f"browser_runtime.{name} requires exact path, version, and sha256")
        raw_path = entry["path"]
        version = entry["version"]
        sha256_hex = entry["sha256"]
        if (
            not isinstance(raw_path, str)
            or not raw_path
            or not isinstance(version, str)
            or not version
            or not isinstance(sha256_hex, str)
            or not re.fullmatch(r"[0-9a-f]{64}", sha256_hex)
        ):
            raise ValueError(f"browser_runtime.{name} requires non-empty path/version and 64-hex sha256")
        p = pathlib.Path(raw_path)
        if not p.is_absolute():
            raise ValueError(f"browser_runtime.{name}.path must be an absolute path")
        resolved = p.resolve(strict=True)
        if str(resolved) != raw_path or not resolved.is_file():
            raise ValueError(f"browser_runtime.{name}.path must be a canonical physical file path")
        actual_sha = gate_b_live.digest(resolved)
        if actual_sha != sha256_hex:
            raise ValueError(f"browser_runtime.{name} digest mismatch: {actual_sha} != {sha256_hex}")
        verified[name] = {
            "path": raw_path,
            "version": version,
            "sha256": actual_sha,
        }

    running_py = pathlib.Path(sys.executable).resolve(strict=True)
    running_py_ver = f"{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro}"
    if str(running_py) != verified["python"]["path"]:
        raise ValueError(f"running Python executable {running_py} does not match browser_runtime.python.path")
    if running_py_ver != verified["python"]["version"]:
        raise ValueError(f"running Python version {running_py_ver} does not match browser_runtime.python.version")

    pw_pkg_path = pathlib.Path(verified["playwright_cli"]["path"]).parent / "package.json"
    if not pw_pkg_path.is_file():
        raise ValueError(f"playwright-cli package.json not found at {pw_pkg_path}")
    pw_pkg = json.loads(pw_pkg_path.read_text(encoding="utf-8"))
    actual_pw_ver = str(pw_pkg.get("version") or "")
    if actual_pw_ver != verified["playwright_cli"]["version"]:
        raise ValueError(f"playwright-cli version mismatch: {actual_pw_ver} != {verified['playwright_cli']['version']}")

    actual_chrome_ver = inspect_chrome_bundle_version(verified["chrome"]["path"])
    if actual_chrome_ver != verified["chrome"]["version"]:
        raise ValueError(f"Chrome version mismatch: {actual_chrome_ver} != {verified['chrome']['version']}")

    return verified


def fetch_loopback_emissions_snapshot(responses_port, timeout=10.0):
    """Fetches loopback /v1/m2-emissions from the Python host over HTTP (never inside browser DOM)."""
    url = f"http://127.0.0.1:{int(responses_port)}/v1/m2-emissions"
    req = urllib.request.Request(url, method="GET")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        if resp.status != 200:
            raise RuntimeError(f"emissions endpoint HTTP {resp.status}")
        body = json.loads(resp.read().decode("utf-8"))
    if not isinstance(body, dict) or not isinstance(body.get("emissions"), dict):
        raise RuntimeError("invalid /v1/m2-emissions payload")
    return body


def parse_session_cookie_from_headers(headers):
    """Extracts __Host-gul-session value from HTTP response headers."""
    cookies = []
    if hasattr(headers, "get_all"):
        cookies = headers.get_all("Set-Cookie") or []
    elif isinstance(headers, dict):
        raw = headers.get("Set-Cookie") or headers.get("set-cookie") or []
        cookies = [raw] if isinstance(raw, str) else list(raw)
    for header in cookies:
        for part in header.split(";"):
            part = part.strip()
            if part.startswith("__Host-gul-session="):
                val = part.split("=", 1)[1].strip()
                if val:
                    return val
    raise ValueError("AuthService.Login response missing __Host-gul-session Set-Cookie")


def login_and_write_storage_state(
    *,
    host,
    port,
    password,
    expected_spki_pin,
    storage_state_path,
):
    """Authenticates against /gul.v2.AuthService/Login in Python over HTTPS and writes a 0600 Playwright storageState file.

    Never exposes the password or session token in subprocess argv.
    """
    if not password:
        raise ValueError("non-empty Gul password required for D4 login")
    actual_pin = certificate_spki_pin(host, port)
    if expected_spki_pin and actual_pin != expected_spki_pin:
        raise ValueError(f"TLS SPKI pin mismatch for {host}:{port}: {actual_pin} != {expected_spki_pin}")

    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE
    conn = http.client.HTTPSConnection(host, int(port), timeout=15, context=ctx)
    try:
        body = json.dumps({"password": base64.b64encode(password.encode("utf-8")).decode("ascii")}).encode("utf-8")
        conn.request(
            "POST",
            V2_ROUTES["auth_login"],
            body=body,
            headers={
                "Content-Type": "application/json",
                "Connect-Protocol-Version": "1",
                "X-Gul-Request": "1",
                "Origin": f"https://{host}:{int(port)}",
            },
        )
        resp = conn.getresponse()
        raw = resp.read()
        if resp.status != 200:
            raise ValueError(f"AuthService.Login failed with HTTP {resp.status}")
        cookie_value = parse_session_cookie_from_headers(resp.headers)
        payload = json.loads(raw.decode("utf-8"))
        session_obj = payload.get("session") or {}
        if not session_obj.get("authenticated") or not session_obj.get("csrfToken"):
            raise ValueError("AuthService.Login did not return an authenticated session with csrfToken")
    finally:
        conn.close()

    storage_state = {
        "cookies": [
            {
                "name": "__Host-gul-session",
                "value": cookie_value,
                "domain": host,
                "path": "/",
                "expires": -1,
                "httpOnly": True,
                "secure": True,
                "sameSite": "Strict",
            }
        ],
        "origins": [],
    }
    write_private_json(storage_state_path, storage_state)
    return str(storage_state_path)


def snapshot_process_table():
    completed = subprocess.run(
        ["/bin/ps", "-ww", "-axo", "uid=,pid=,pgid=,lstart=,command="],
        capture_output=True,
        check=True,
        text=True,
        timeout=10,
    )
    rows = []
    for line in completed.stdout.splitlines():
        fields = line.strip().split(None, 8)
        if len(fields) == 9:
            try:
                rows.append(
                    {
                        "uid": int(fields[0]),
                        "pid": int(fields[1]),
                        "pgid": int(fields[2]),
                        "birth": " ".join(fields[3:8]),
                        "command": fields[8],
                    }
                )
            except ValueError:
                continue
    return rows


def find_owned_browser_processes(process_rows, *, uid, self_pid, baseline_identity, markers):
    """Finds owned Chrome / playwright-cli processes matching private markers without splitting paths on spaces."""
    active_markers = [str(m) for m in markers if m]
    if not active_markers:
        raise ValueError("at least one private marker is required for owned browser process discovery")
    owned = []
    for row in process_rows:
        if row["uid"] != uid or row["pid"] == self_pid or row["pid"] <= 1:
            continue
        if (baseline_identity or {}).get(row["pid"]) == row["birth"]:
            continue
        cmd = row["command"]
        if any(marker in cmd for marker in active_markers):
            owned.append(row)
    return owned


def verify_owned_browser_absence(
    *,
    markers,
    baseline_identity,
    required_samples=5,
    timeout_sec=15.0,
    ps_runner=snapshot_process_table,
    sleep_fn=time.sleep,
):
    """Read-only 5-sample physical process absence census after playwright-cli/context close.

    Never sends OS signals. Any lingering process matching the owned session markers
    after timeout returns physical_absence=False and cleanup_failed=True.
    """
    uid = os.getuid()
    self_pid = os.getpid()
    deadline = time.monotonic() + timeout_sec
    consecutive = 0
    last_remaining = []
    while time.monotonic() < deadline:
        rows = ps_runner()
        remaining = find_owned_browser_processes(
            rows,
            uid=uid,
            self_pid=self_pid,
            baseline_identity=baseline_identity,
            markers=markers,
        )
        last_remaining = [r["pid"] for r in remaining]
        if not last_remaining:
            consecutive += 1
            if consecutive >= required_samples:
                return {
                    "physical_absence": True,
                    "absence_samples": consecutive,
                    "remaining_pids": [],
                    "cleanup_failed": False,
                }
        else:
            consecutive = 0
        sleep_fn(0.1)

    return {
        "physical_absence": False,
        "absence_samples": consecutive,
        "remaining_pids": last_remaining,
        "cleanup_failed": True,
    }


def link_causal_clock_stages(
    *,
    event_id,
    kind,
    token,
    session_id,
    run_id,
    turn_id,
    emissions_snapshot,
    gateway_events,
    storage_commits,
    paint_observation,
    clock_brackets,
    bound_ms=1000.0,
    interaction_id="",
    known_interaction_ids=None,
):
    """Joins the 4 causal timestamps (S -> R_pub -> G_commit -> T_paint) for one observed UI paint.

    - Requires exact non-empty token, session_id, run_id, turn_id, and (for approval) interaction_id.
    - Uses ONLY stage-specific loopback emission key `f"{token}:{kind}"` (zero generic token fallback).
    - Requires observed NEW interaction_id in approval storage commit (never pending_approvals count alone).
    - Proves causal order `G_commit <= T_paint` via conservative lower bound `paint_host_lower_ns >= gul_commit_ns`
      (uncertainty overlap is marked inconclusive, never a false pass; `paint_host_upper_ns < gul_commit_ns` fails).
    """
    if kind not in {"answer", "approval"}:
        raise ValueError(f"unsupported foreground paint event kind: {kind}")
    if not isinstance(token, str) or not token:
        raise ValueError("non-empty token required for causal stage correlation")
    if not isinstance(session_id, str) or not session_id or not isinstance(run_id, str) or not run_id:
        raise ValueError("non-empty session_id and run_id required for causal stage correlation")
    if not isinstance(turn_id, str) or not turn_id:
        raise ValueError("non-empty turn_id required for causal stage correlation")

    if not isinstance(paint_observation, dict) or paint_observation.get("token") != token:
        raise ValueError("paint_observation must carry exact matching non-empty token")
    paint_perf_ns = paint_observation.get("browser_paint_perf_ns")
    if type(paint_perf_ns) is not int or paint_perf_ns <= 0:
        raise ValueError("missing or invalid browser_paint_perf_ns in paint_observation")
    if int(paint_observation.get("raf_depth", 0)) < 2:
        raise ValueError("browser paint observation must use double-requestAnimationFrame (raf_depth >= 2)")

    stage_key = f"{token}:{kind}"
    emission = (emissions_snapshot or {}).get(stage_key)
    if not isinstance(emission, dict) or type(emission.get("loopback_emit_ns")) is not int or emission["loopback_emit_ns"] <= 0:
        raise ValueError(f"missing stage-specific loopback emission S for key={stage_key}")
    loopback_emit_ns = emission["loopback_emit_ns"]

    obs_interaction_id = str(interaction_id or paint_observation.get("interaction_id") or "")
    if kind == "approval":
        if not obs_interaction_id:
            raise ValueError("approval paint observation requires exact non-empty interaction_id")
        if known_interaction_ids and obs_interaction_id in set(known_interaction_ids):
            raise ValueError(f"approval paint matched preexisting stale interaction_id {obs_interaction_id}")

    raw_interaction_id = obs_interaction_id
    if kind == "approval":
        mapped_ids = {
            c.get("interaction_references", {}).get(obs_interaction_id)
            for c in storage_commits or []
            if isinstance(c, dict) and c.get("session_id") == session_id
            and isinstance(c.get("interaction_references"), dict)
        } - {None, ""}
        if len(mapped_ids) != 1:
            raise ValueError("approval requires one exact committed public-to-provider interaction reference")
        raw_interaction_id = mapped_ids.pop()

    # Match gateway event R_pub strictly by exact IDs (zero run_id fallback):
    gw_candidates = []
    for ev in gateway_events or []:
        if not isinstance(ev, dict) or ev.get("run_id") != run_id:
            continue
        pub_ns = int(ev.get("public_receive_ns", 0))
        if kind == "answer" and ev.get("kind") == "timeline_item_observed":
            if ev.get("token") != token or ev.get("turn_id") != turn_id:
                continue
        elif kind == "approval" and ev.get("kind") == "pending_interaction_observed":
            if ev.get("interaction_id") != raw_interaction_id:
                continue
            observed_turn = ev.get("turn_id")
            if not observed_turn:
                # The first pending RPC can precede its watch event. Join immutable
                # identities only; the earlier RPC keeps its own timestamp.
                turns = {
                    w.get("turn_id") for w in gateway_events or []
                    if isinstance(w, dict) and w.get("kind") == "watch_event_received"
                    and w.get("run_id") == run_id and w.get("interaction_id") == raw_interaction_id
                    and w.get("turn_id")
                }
                if turns != {turn_id}:
                    continue
            elif observed_turn != turn_id:
                continue
            if ev.get("token") and ev.get("token") != token:
                continue
        else:
            continue
        if "gateway_complete_ns" in ev:
            exact_watch = any(
                isinstance(w, dict) and w.get("kind") == "watch_event_received"
                and w.get("run_id") == run_id and w.get("turn_id") == turn_id
                and w.get("public_receive_ns") == pub_ns
                and (w.get("interaction_id") == raw_interaction_id if kind == "approval" else w.get("token") == token)
                for w in gateway_events or []
            )
            if not exact_watch:
                complete = ev["gateway_complete_ns"]
                if type(complete) is not int or complete <= 0 or complete < pub_ns:
                    raise ValueError("invalid gateway response completion timestamp")
                pub_ns = complete
        if pub_ns >= loopback_emit_ns:
            gw_candidates.append({**ev, "public_receive_ns": pub_ns})

    if not gw_candidates:
        raise ValueError(
            f"missing exact gateway public_receive_ns event for kind={kind} run_id={run_id} turn_id={turn_id} token={token} interaction_id={obs_interaction_id}"
        )
    gw_event = min(gw_candidates, key=lambda e: int(e["public_receive_ns"]))
    public_receive_ns = int(gw_event["public_receive_ns"])

    # Match storage commit G_commit strictly by exact IDs (and observed NEW interaction_id for approval):
    session_commits = [
        c for c in (storage_commits or []) if isinstance(c, dict) and c.get("session_id") == session_id
    ]
    session_commits.sort(key=lambda c: (int(c.get("gul_commit_ns", 0)), int(c.get("revision", 0))))
    seen_interaction_ids = set(known_interaction_ids or [])
    commit_candidates = []
    for c in session_commits:
        c_ns = int(c.get("gul_commit_ns", 0))
        c_iids = [str(x) for x in (c.get("interaction_ids") or []) if x]
        references = c.get("interaction_references") or {}
        c_turns = [str(x) for x in (c.get("turn_ids") or []) if x]
        c_tokens = [str(x) for x in (c.get("tokens") or []) if x]
        if kind == "answer":
            if c_ns >= public_receive_ns and token in c_tokens and turn_id in c_turns:
                commit_candidates.append(c)
        elif kind == "approval":
            is_new_interaction = (raw_interaction_id in c_iids and references.get(obs_interaction_id) == raw_interaction_id
                                  and obs_interaction_id not in seen_interaction_ids)
            if (
                not c.get("history_only", False)
                and int(c.get("pending_approvals", 0)) > 0
                and is_new_interaction
                and turn_id in c_turns
                and c_ns >= public_receive_ns
            ):
                commit_candidates.append(c)
        seen_interaction_ids.update(references)

    if not commit_candidates:
        raise ValueError(
            f"missing SQLite commit timestamp G_commit for session_id={session_id} kind={kind} turn_id={turn_id} token={token} interaction_id={obs_interaction_id}"
        )
    commit_rec = min(commit_candidates, key=lambda c: int(c["gul_commit_ns"]))
    gul_commit_ns = int(commit_rec["gul_commit_ns"])

    evaluated = m2_live.evaluate_clock_bracketed_sample(
        event_id=event_id,
        run_id=run_id,
        turn_id=turn_id,
        loopback_emit_ns=loopback_emit_ns,
        public_receive_ns=public_receive_ns,
        gul_publish_ns=gul_commit_ns,
        paint_perf_ns=paint_perf_ns,
        bracket_samples=clock_brackets,
        budget_ms=bound_ms,
    )
    paint_host_lower_ns = int(paint_perf_ns) + int(evaluated["offset_min_ns"])
    paint_host_upper_ns = int(paint_perf_ns) + int(evaluated["offset_max_ns"])
    if paint_host_upper_ns < gul_commit_ns:
        raise ValueError(
            f"causal ordering violated: mapped browser paint upper bound ({paint_host_upper_ns}) precedes gul_commit_ns ({gul_commit_ns})"
        )
    # Conservative causal order proof: require paint_host_lower_ns >= gul_commit_ns;
    # clock-uncertainty overlap [paint_host_lower_ns < gul_commit_ns <= paint_host_upper_ns] is inconclusive, never a false pass.
    if paint_host_lower_ns < gul_commit_ns:
        evaluated["verdict"] = "inconclusive"
        evaluated["causal_order_proven"] = False
    else:
        evaluated["causal_order_proven"] = True

    evaluated["kind"] = kind
    evaluated["session_id"] = session_id
    evaluated["token"] = token
    if obs_interaction_id:
        evaluated["interaction_id"] = obs_interaction_id
    evaluated["gul_commit_ns"] = gul_commit_ns
    evaluated["gul_commit_to_paint_lower_ms"] = round(
        (paint_host_lower_ns - gul_commit_ns) / 1_000_000.0, 3
    )
    evaluated["gul_commit_to_paint_upper_ms"] = round(
        (paint_host_upper_ns - gul_commit_ns) / 1_000_000.0, 3
    )
    return evaluated


def evaluate_d4_campaign_receipt(receipt):
    """Evaluates all hard D4 pass/fail predicates over a completed D4 browser receipt."""
    defects = []
    if not isinstance(receipt, dict) or receipt.get("schema") != D4_RECEIPT_SCHEMA:
        return {"native_pass": False, "functional_complete": False, "defects": ["invalid_receipt_schema"]}

    if int(receipt.get("browser_clients", 0)) != 3:
        defects.append("browser_clients_not_3")
    if int(receipt.get("watched_session_cap", 0)) != 6:
        defects.append("watched_session_cap_not_6")
    if int(receipt.get("active_session_count", 0)) != 10:
        defects.append("active_session_count_not_10")
    if int(receipt.get("synthetic_closed_session_count", 0)) != 500:
        defects.append("synthetic_closed_session_count_not_500")

    warmup_s = float(receipt.get("warmup_elapsed_seconds", 0.0))
    if not (10.0 <= warmup_s <= 120.0):
        defects.append(f"warmup_elapsed_seconds_out_of_range:{warmup_s:.2f}")

    measured_s = float(receipt.get("measurement_elapsed_seconds", 0.0))
    if measured_s < 600.0:
        defects.append(f"measurement_elapsed_seconds_below_600:{measured_s:.2f}")

    teardown = receipt.get("browser_teardown") or {}
    if (
        not teardown.get("closed", False)
        or not teardown.get("physical_absence", False)
        or teardown.get("cleanup_failed", False)
        or int(teardown.get("absence_samples", 0)) < 5
        or len(teardown.get("remaining_pids") or []) > 0
        or not teardown.get("auth_state_files_removed", False)
    ):
        defects.append("browser_teardown_incomplete")

    fg = receipt.get("foreground_paint_summary") or {}
    if fg.get("verdict") != "passed":
        defects.append(f"foreground_paint_verdict:{fg.get('verdict')}")
    if int(fg.get("answer_sample_count", 0)) < 1:
        defects.append("missing_foreground_answer_paint_samples")
    if int(fg.get("approval_sample_count", 0)) < 1:
        defects.append("missing_foreground_approval_paint_samples")
    if int(fg.get("missing_stage_count", 0)) > 0:
        defects.append(f"missing_causal_clock_stages:{fg.get('missing_stage_count')}")
    if float(fg.get("max_s_to_paint_upper_ms", 999999.0)) > 1000.0:
        defects.append(f"foreground_paint_upper_exceeds_1000ms:{fg.get('max_s_to_paint_upper_ms')}")

    ls = receipt.get("list_sessions_metrics") or {}
    if int(ls.get("sample_count", 0)) < 30:
        defects.append("insufficient_list_sessions_samples")
    if int(ls.get("error_count", 0)) > 0:
        defects.append(f"list_sessions_errors:{ls.get('error_count')}")
    if int(ls.get("status_429_count", 0)) > 0:
        defects.append(f"list_sessions_429_throttled:{ls.get('status_429_count')}")
    if float(ls.get("p95_ms", 999999.0)) > 1500.0:
        defects.append(f"list_sessions_p95_exceeds_1500ms:{ls.get('p95_ms')}")

    co = receipt.get("cold_open_metrics") or {}
    if int(co.get("sample_count", 0)) < 6:
        defects.append("insufficient_cold_open_samples")
    if float(co.get("min_ms", 0.0)) <= 0.0:
        defects.append(f"invalid_non_positive_cold_open_sample:{co.get('min_ms')}")
    if float(co.get("p95_ms", 999999.0)) > 2000.0 or float(co.get("max_ms", 999999.0)) > 2000.0:
        defects.append(f"cold_open_exceeds_2000ms:p95={co.get('p95_ms')},max={co.get('max_ms')}")

    fh = receipt.get("focus_handoff_metrics") or {}
    if int(fh.get("handoff_cycles", 0)) < 2:
        defects.append("insufficient_focus_handoff_cycles")
    if int(fh.get("distinct_focused_sessions", 0)) < 10:
        defects.append(f"focus_rotation_did_not_cover_10_sessions:{fh.get('distinct_focused_sessions')}")
    if int(fh.get("max_streaming_sessions_observed", 99)) > 6:
        defects.append(f"streaming_sessions_exceeded_6:{fh.get('max_streaming_sessions_observed')}")
    if int(fh.get("min_active_or_attention_pool_sessions", 0)) < 10:
        defects.append(
            f"pool_sessions_not_all_active_or_attention:{fh.get('min_active_or_attention_pool_sessions')}"
        )

    bg = receipt.get("background_convergence_metrics") or {}
    if int(bg.get("unleased_turn_count", 0)) < 2:
        defects.append("insufficient_unleased_background_turns")
    if float(bg.get("max_convergence_ms", 999999.0)) > 10000.0:
        defects.append(f"unleased_background_convergence_exceeds_10000ms:{bg.get('max_convergence_ms')}")

    gw = receipt.get("gateway_telemetry_summary") or {}
    if int(gw.get("peak_watch_streams", 99)) > 6 or int(gw.get("peak_watch_streams", 0)) < 1:
        defects.append(f"gateway_peak_watch_streams_invalid:{gw.get('peak_watch_streams')}")
    if int(gw.get("closed_session_polls", 99)) != 0:
        defects.append(f"closed_session_provider_polls_nonzero:{gw.get('closed_session_polls')}")
    if int(gw.get("get_run_warm_count", 0)) < 10 or float(gw.get("get_run_warm_p95_ms", 999999.0)) > 50.0:
        defects.append(
            f"get_run_warm_budget_failed:count={gw.get('get_run_warm_count')},p95={gw.get('get_run_warm_p95_ms')}"
        )
    if (
        int(gw.get("get_orchestrated_session_warm_count", 0)) < 5
        or float(gw.get("get_orchestrated_session_warm_p95_ms", 999999.0)) > 100.0
    ):
        defects.append(
            f"get_orchestrated_session_warm_budget_failed:count={gw.get('get_orchestrated_session_warm_count')},p95={gw.get('get_orchestrated_session_warm_p95_ms')}"
        )
    if (
        int(gw.get("unleased_background_attempt_count", 0)) < 1
        or float(gw.get("unleased_background_attempt_max_ms", 999999.0)) > 10000.0
        or float(gw.get("max_outstanding_unleased_ms", 0.0)) > 10000.0
    ):
        defects.append(
            f"unleased_background_poll_interval_exceeds_10000ms:count={gw.get('unleased_background_attempt_count')},max={gw.get('unleased_background_attempt_max_ms')},outstanding={gw.get('max_outstanding_unleased_ms')}"
        )

    prof = receipt.get("profile_probe") or {}
    if (
        prof.get("schema") != "gul.native-m2-warm-profile-receipt/v1"
        or int(prof.get("sample_count", 0)) < 200
        or int(prof.get("warmup_call_count", 0)) < 20
        or int(prof.get("error_count", 0)) != 0
        or int(prof.get("warmup_error_count", 0)) != 0
        or float(prof.get("p95_ms", 999999.0)) > 50.0
    ):
        defects.append("missing_or_slow_warm_profile_probe")

    ar = receipt.get("actor_read_measurement") or {}
    if (
        not ar.get("all_queries_scoped_by_session_id", False)
        or int(ar.get("unscoped_history_scans", 99)) != 0
        or float(ar.get("queries_per_read", 99.0)) != 1.0
        or float(ar.get("rows_per_read", 99.0)) != 1.0
    ):
        defects.append("local_actor_read_index_invariants_failed")

    ui = receipt.get("common_ui_checks") or {}
    if not (
        ui.get("desktop_1440x900_ok", False)
        and ui.get("mobile_390x844_ok", False)
        and ui.get("storage_clean", False)
        and ui.get("privacy_copy_clean", False)
    ):
        defects.append("common_ui_or_privacy_checks_failed")

    passed = len(defects) == 0
    return {
        "native_pass": passed,
        "functional_complete": passed,
        "defects": defects,
    }


class M2BrowserRunner:
    """Executes the 3-browser, 10-active-session + 500-closed-session D4 load campaign."""

    def __init__(
        self,
        *,
        origin,
        gul_port,
        password,
        responses_port,
        home,
        data_dir,
        run_root,
        approval_sha256,
        h3_sha256,
        active_sessions,
        browser_runtime,
        warmup_seconds=30,
        measurement_seconds=600,
    ):
        if len(active_sessions) != 10:
            raise ValueError("M2BrowserRunner requires exactly 10 active session/run entries")
        if not (10 <= int(warmup_seconds) <= 120):
            raise ValueError("warmup_seconds must be within 10..120s")
        if int(measurement_seconds) < 600:
            raise ValueError("measurement_seconds must be >= 600s")
        if not isinstance(browser_runtime, dict) or set(browser_runtime) != set(REQUIRED_BROWSER_RUNTIME_IDENTITIES):
            raise ValueError("M2BrowserRunner requires explicit browser_runtime with python, node, playwright_cli, and chrome")
        for key in REQUIRED_BROWSER_RUNTIME_IDENTITIES:
            entry = browser_runtime.get(key)
            if not isinstance(entry, dict) or set(entry) != {"path", "version", "sha256"}:
                raise ValueError(f"browser_runtime.{key} requires exact path, version, and sha256")

        self.origin = origin.rstrip("/")
        self.gul_port = int(gul_port)
        self.password = password
        self.responses_port = int(responses_port)
        self.home = pathlib.Path(home)
        self.data_dir = pathlib.Path(data_dir)
        self.run_root = pathlib.Path(run_root)
        self.approval_sha256 = approval_sha256
        self.h3_sha256 = h3_sha256
        self.active_sessions = list(active_sessions)
        self.browser_runtime = dict(browser_runtime)
        self.warmup_seconds = int(warmup_seconds)
        self.measurement_seconds = int(measurement_seconds)
        self.chrome_executable = browser_runtime["chrome"]["path"]
        self.playwright_cli = browser_runtime["playwright_cli"]["path"]
        self.node_executable = browser_runtime["node"]["path"]
        self.node_bin_dir = str(pathlib.Path(self.node_executable).parent)
        self.session_name = f"m2d4_{self.gul_port}_{os.getpid()}"
        self.browser_dir = self.run_root / "d4-browser"
        self.socket_dir = self.run_root / "p"
        self.user_data_dir = self.browser_dir / "chrome-user-data"
        self.config_path = self.browser_dir / "playwright.json"
        self.auth_state_paths = [
            self.browser_dir / f"auth-state-client-{idx}.json" for idx in range(3)
        ]

    def _cli(self, *args, timeout=45):
        if self.password and any(self.password in str(a) for a in args):
            raise ValueError("refusing to expose Gul password in playwright-cli argv")
        # Darwin sockaddr_un.sun_path is 104 bytes including the terminator.
        socket_path = self.socket_dir / ("0" * 16) / (self.session_name + ".sock")
        if sys.platform == "darwin" and len(os.fsencode(socket_path)) >= 104:
            raise ValueError("M2 run_root is too long for the Playwright daemon socket; choose a shorter private root")
        self.socket_dir.mkdir(mode=0o700, exist_ok=True)
        gate_b_live.private(str(self.socket_dir), True)
        env = dict(os.environ)
        env["TMPDIR"] = str(self.browser_dir)
        env["PLAYWRIGHT_DAEMON_SOCKETS_DIR"] = str(self.socket_dir)
        env["PLAYWRIGHT_DAEMON_SESSION_DIR"] = str(self.browser_dir / "cli-sessions")
        env["PATH"] = f"{self.node_bin_dir}:/usr/bin:/bin:/usr/sbin:/sbin"
        result = subprocess.run(
            [
                self.node_executable,
                self.playwright_cli,
                "--config",
                str(self.config_path),
                f"-s={self.session_name}",
                *args,
            ],
            cwd=str(self.browser_dir),
            env=env,
            text=True,
            capture_output=True,
            timeout=timeout,
        )
        if result.returncode != 0 or "### Error" in result.stdout or result.stdout.strip() == "Session closed":
            raise RuntimeError(f"playwright-cli {args[0] if args else ''} failed: {result.stdout}\n{result.stderr}")
        return result.stdout

    def _unpack(self, reply):
        if "### Result\n" not in reply:
            return None
        raw = reply.split("### Result\n", 1)[1].split("\n###", 1)[0].strip()
        return json.loads(raw) if raw and raw != "undefined" else None

    def _run_js(self, js_func_source, timeout=60):
        return self._unpack(self._cli("run-code", js_func_source, timeout=timeout))

    def _remove_auth_state_files(self):
        for p in self.auth_state_paths:
            try:
                p.unlink(missing_ok=True)
            except OSError:
                pass
        return all(not p.exists() for p in self.auth_state_paths)

    def _capture_clock_bracket(self, client_idx, tab_idx):
        """Samples [host_send_ns, browser_perf_ns, host_recv_ns] using Python host CLOCK_UPTIME_RAW and browser performance.now() without any cross-origin browser fetch."""
        payload = json.dumps({"clientIdx": int(client_idx), "tabIdx": int(tab_idx),
                              "clockUrl": f"http://127.0.0.1:{self.responses_port}/v1/m2-emissions"})
        js = f"""async (page) => {{
          const req = {payload};
          const state = page.__m2D4;
          const tab = state.clients[req.clientIdx].pages[req.tabIdx].page;
          // The CLI root context is anonymous; its Node request client avoids page CSP and credentials.
          if ((await page.context().cookies()).some(c => c.name === "__Host-gul-session")) {{
            throw new Error("clock request context must remain anonymous");
          }}
          const before = await (await page.context().request.get(req.clockUrl, {{ headers: {{ "X-Gul-M2-Clock": "1" }} }})).json();
          const bPerfNs = await tab.evaluate(() => Math.round(performance.now() * 1e6));
          const after = await (await page.context().request.get(req.clockUrl, {{ headers: {{ "X-Gul-M2-Clock": "1" }} }})).json();
          return {{ browser_perf_ns: bPerfNs, host_send_ns: before.host_now_ns, host_recv_ns: after.host_now_ns }};
        }}"""
        res = self._run_js(js, timeout=15)
        if not isinstance(res, dict) or type(res.get("browser_perf_ns")) is not int:
            raise RuntimeError("failed to sample browser_perf_ns for clock bracket")
        sample = {
            "host_send_ns": res["host_send_ns"],
            "browser_perf_ns": res["browser_perf_ns"],
            "host_recv_ns": res["host_recv_ns"],
        }
        m2_live.validate_clock_bracket_sample(sample)
        return sample

    def arm_telemetry_specs(self, warmup_end_monotonic_ns):
        gw_spec = {
            "schema": D4_SPEC_SCHEMA,
            "approval_sha256": self.approval_sha256,
            "h3_sha256": self.h3_sha256,
            "warmup_end_monotonic_ns": int(warmup_end_monotonic_ns),
            "active_run_ids": [item["run_id"] for item in self.active_sessions],
            "closed_session_prefix": "m2-synthetic-closed-",
        }
        st_spec = {
            "schema": D4_STORAGE_SPEC_SCHEMA,
            "approval_sha256": self.approval_sha256,
            "warmup_end_monotonic_ns": int(warmup_end_monotonic_ns),
            "closed_session_prefix": "m2-synthetic-closed-",
        }
        write_private_json(self.home / "m2-d4-telemetry-spec.json", gw_spec)
        write_private_json(self.data_dir / "m2-d4-storage-meter-spec.json", st_spec)

    def _measure_single_cold_open(self, client_idx, tab_idx, session_id):
        """Measures cold navigation + session render + double-rAF on a single host monotonic clock."""
        payload = json.dumps(
            {
                "clientIdx": int(client_idx),
                "tabIdx": int(tab_idx),
                "sessionId": str(session_id),
            }
        )
        js = f"""async (page) => {{
          const req = {payload};
          const state = page.__m2D4;
          const client = state.clients[req.clientIdx];
          const tab = await client.context.newPage();
          tab.setDefaultTimeout(20000);
          await tab.goto(state.cfg.origin + "/s/" + encodeURIComponent(req.sessionId));
          await tab.waitForSelector("main.read-main", {{ timeout: 15000 }});
          await tab.waitForSelector("section.read-detail", {{ timeout: 15000 }});
          await tab.getByLabel("지시사항 초안", {{ exact: true }}).waitFor({{ timeout: 15000 }});
          await tab.evaluate(() => new Promise(resolve => {{
            requestAnimationFrame(() => requestAnimationFrame(() => resolve(true)));
          }}));
          if (!client.csrfToken) {{
            const csrf = await tab.evaluate(async () => {{
              const resp = await fetch("/gul.v2.AuthService/GetSession", {{
                method: "POST",
                credentials: "same-origin",
                headers: {{
                  "Content-Type": "application/json",
                  "Connect-Protocol-Version": "1",
                  "X-Gul-Request": "1",
                }},
                body: "{{}}",
              }});
              if (resp.status !== 200) {{
                throw new Error("AuthService.GetSession HTTP " + resp.status);
              }}
              const data = await resp.json();
              if (!data.session || !data.session.authenticated || !data.session.csrfToken) {{
                throw new Error("unauthenticated browser context");
              }}
              return data.session.csrfToken;
            }});
            client.csrfToken = csrf;
          }}
          client.pages[req.tabIdx] = {{ sessionId: req.sessionId, page: tab }};
          return {{ ok: true, sessionId: req.sessionId }};
        }}"""
        t0_ns = time.monotonic_ns()
        res = self._run_js(js, timeout=45)
        t1_ns = time.monotonic_ns()
        if not isinstance(res, dict) or not res.get("ok"):
            raise RuntimeError(f"cold open failed for client={client_idx} tab={tab_idx} session={session_id}")
        elapsed_ms = (t1_ns - t0_ns) / 1_000_000.0
        if elapsed_ms <= 0.0:
            raise RuntimeError(f"non-positive cold open sample: {elapsed_ms}ms")
        return round(elapsed_ms, 3)

    def _init_three_browser_clients(self, spki_pin):
        """Creates 3 isolated authenticated contexts from 0600 storageState files, measures cold opens, and arms all 10 sessions."""
        for idx, state_path in enumerate(self.auth_state_paths):
            login_and_write_storage_state(
                host="127.0.0.1",
                port=self.gul_port,
                password=self.password,
                expected_spki_pin=spki_pin,
                storage_state_path=state_path,
            )

        all_ids = [item["session_id"] for item in self.active_sessions]
        payload = json.dumps(
            {
                "origin": self.origin,
                "allSessionIds": all_ids,
                "initialWatched": [all_ids[0:2], all_ids[2:4], all_ids[4:6]],
                "storageStatePaths": [str(p) for p in self.auth_state_paths],
            }
        )
        setup_js = f"""async (page) => {{
          const cfg = {payload};
          const browser = page.context().browser();
          const clients = [];
          for (let cIdx = 0; cIdx < 3; cIdx++) {{
            const vp = cIdx === 2 ? {{ width: 390, height: 844 }} : {{ width: 1440, height: 900 }};
            const ctx = await browser.newContext({{
              viewport: vp,
              storageState: cfg.storageStatePaths[cIdx],
            }});
            clients.push({{ clientIdx: cIdx, context: ctx, csrfToken: "", pages: [null, null] }});
          }}

          const apiCall = async (tab, csrf, path, bodyObj) => {{
            const method = path.slice(path.lastIndexOf("/") + 1);
            if (!/^(Get|List|Read|Watch)/.test(method) && path !== "/gul.v2.EventsService/Focus") {{
              // The authenticated product boundary permits two mutations per second.
              await tab.waitForTimeout(550);
            }}
            return await tab.evaluate(async ({{ path, csrf, bodyObj }}) => {{
              const headers = {{
                "Content-Type": "application/json",
                "Connect-Protocol-Version": "1",
                "X-Gul-Request": "1",
              }};
              if (csrf) headers["X-Gul-CSRF"] = csrf;
              const resp = await fetch(path, {{
                method: "POST",
                credentials: "same-origin",
                headers,
                body: JSON.stringify(bodyObj || {{}}),
              }});
              if (resp.status !== 200) {{
                const errTxt = await resp.text().catch(() => "");
                throw new Error("HTTP " + resp.status + " from " + path + ": " + errTxt.slice(0, 200));
              }}
              return await resp.json();
            }}, {{ path, csrf, bodyObj }});
          }};

          const settleUnknownSubmit = async (tab, csrf, sessionId, submitted) => {{
            const original = submitted.attempt;
            if (!["ATTEMPT_STATUS_UNKNOWN", 2, "ATTEMPT_STATUS_PENDING", 1].includes(original?.status)) return submitted;
            if (!original.attemptId || !original.clientAttemptId || original.sessionId !== sessionId) {{
              throw new Error("Unknown Submit lacks its original operation identity");
            }}
            const deadline = Date.now() + 30000;
            while (Date.now() < deadline) {{
              const observed = await apiCall(tab, csrf, "/gul.v2.SessionService/ResolveUnknownSubmit", {{
                sessionId, attemptId: original.attemptId,
                action: "SUBMIT_RECOVERY_ACTION_CHECK_STATUS",
              }});
              const current = observed.attempt;
              if (current?.attemptId !== original.attemptId || current?.clientAttemptId !== original.clientAttemptId || current?.sessionId !== sessionId) {{
                throw new Error("Submit status check changed the original operation identity");
              }}
              if (current.status === "ATTEMPT_STATUS_ACCEPTED" || current.status === 3) {{
                if (!current.acceptedTurnId) throw new Error("accepted Submit lacks its original Turn");
                return observed;
              }}
              if (!["ATTEMPT_STATUS_UNKNOWN", 2, "ATTEMPT_STATUS_PENDING", 1].includes(current.status)) {{
                throw new Error("original Submit was not accepted: " + JSON.stringify(observed));
              }}
              await tab.waitForTimeout(200);
            }}
            throw new Error("original Submit status remained Unknown; no replay issued");
          }};

          const readUiSubmitTurn = async (tab, csrf, sessionId, expectedPromptText, knownTurnIds) => {{
            const deadline = Date.now() + 30000;
            while (Date.now() < deadline) {{
              const current = await apiCall(tab, csrf, "/gul.v2.SessionService/GetSession", {{ sessionId }});
              const open = current.openSubmit;
              if (open?.status === "ATTEMPT_STATUS_PENDING" || open?.status === 1) {{
                await tab.waitForTimeout(200);
                continue;
              }}
              if (open) {{
                const checked = await settleUnknownSubmit(tab, csrf, sessionId, {{ attempt: open }});
                if (checked.attempt.status !== "ATTEMPT_STATUS_ACCEPTED" && checked.attempt.status !== 3) {{
                  throw new Error("UI Submit has an unresolved or rejected original attempt");
                }}
              }}
              const conversation = await apiCall(tab, csrf, "/gul.v2.ConversationService/ListConversation", {{ sessionId, limit: 20 }});
              const user = (conversation.items || []).find(item =>
                (item.kind === "CONVERSATION_KIND_USER" || item.kind === 1) &&
                item.text === expectedPromptText && item.turnId && !knownTurnIds.includes(item.turnId));
              if (user) return user.turnId;
              await tab.waitForTimeout(200);
            }}
            throw new Error("UI Submit has no new accepted conversation Turn; no replay issued");
          }};

          const readUiInteractionAttempt = async (tab, csrf, sessionId, interactionId, knownAttemptIds) => {{
            const deadline = Date.now() + 30000;
            while (Date.now() < deadline) {{
              const listed = await apiCall(tab, csrf, "/gul.v2.OperatorService/ListInteractions", {{ sessionId }});
              let attempt = (listed.attempts || []).find(a => a.interactionId === interactionId && !knownAttemptIds.includes(a.attemptId));
              if (attempt?.status === "ATTEMPT_STATUS_UNKNOWN" || attempt?.status === 2) {{
                const originalId = attempt.attemptId;
                const checked = await apiCall(tab, csrf, "/gul.v2.OperatorService/RecoverInteraction", {{
                  sessionId, attemptId: originalId, action: "INTERACTION_RECOVERY_ACTION_CHECK_STATUS",
                }});
                attempt = checked.attempt;
                if (attempt?.attemptId !== originalId || attempt?.interactionId !== interactionId) {{
                  throw new Error("Interaction status check changed the original operation identity");
                }}
              }}
              if (attempt?.status === "ATTEMPT_STATUS_ACCEPTED" || attempt?.status === 3) return attempt;
              if (attempt && attempt.status !== "ATTEMPT_STATUS_UNKNOWN" && attempt.status !== 2 &&
                  attempt.status !== "ATTEMPT_STATUS_PENDING" && attempt.status !== 1) {{
                throw new Error("approval UI did not accept the current permission card: " + JSON.stringify(attempt));
              }}
              await tab.waitForTimeout(200);
            }}
            throw new Error("original Interaction outcome remained unresolved; no answer replay issued");
          }};

          const submitPromptViaApi = async (tab, csrf, sessionId, promptText, attemptPrefix) => {{
            if (promptText.startsWith("GUL_GATE_B_WRITE")) {{
              const index = cfg.allSessionIds.indexOf(sessionId);
              if (index < 0) throw new Error("unknown pool workspace for write");
              promptText += " M2_POOL_WORKSPACE_INDEX=" + index;
            }}
            const draft = await apiCall(tab, csrf, "/gul.v2.SessionService/GetDraft", {{ sessionId }});
            let saved = await apiCall(tab, csrf, "/gul.v2.SessionService/SaveDraft", {{
              sessionId,
              expectedRevision: String(draft.revision || "0"),
              content: promptText,
              replaceAttachments: false,
            }});
            if (saved.conflict) {{
              saved = await apiCall(tab, csrf, "/gul.v2.SessionService/SaveDraft", {{
                sessionId,
                expectedRevision: String(saved.revision || "0"),
                content: promptText,
                replaceAttachments: false,
              }});
            }}
            if (saved.conflict) {{
              throw new Error("SaveDraft conflict on session " + sessionId);
            }}
            const deadline = Date.now() + 20000;
            let eligible = false;
            while (Date.now() < deadline) {{
              const sess = await apiCall(tab, csrf, "/gul.v2.SessionService/GetSession", {{ sessionId }});
              if (sess.sendEligible) {{ eligible = true; break; }}
              await tab.waitForTimeout(150);
            }}
            if (!eligible) throw new Error("Session did not become send-eligible after Draft save; no Submit issued");
            const clientAttemptId = attemptPrefix + "-" + await tab.evaluate(() => crypto.randomUUID());
            let sub;
            try {{
              sub = await apiCall(tab, csrf, "/gul.v2.SessionService/Submit", {{
                sessionId,
                consumedDraftRevision: String(saved.revision || "0"),
                clientAttemptId,
              }});
            }} catch (submitError) {{
              // A lost HTTP response supplies no outcome. Find this original operation;
              // never redispatch Submit or substitute another client key.
              const observed = await apiCall(tab, csrf, "/gul.v2.SessionService/GetSession", {{ sessionId }});
              const matches = (observed.submitAttempts || []).filter(a =>
                a.clientAttemptId === clientAttemptId && a.sessionId === sessionId && a.attemptId);
              if (matches.length !== 1) throw submitError;
              sub = {{ attempt: matches[0] }};
            }}
            sub = await settleUnknownSubmit(tab, csrf, sessionId, sub);
            const st = sub.attempt ? sub.attempt.status : "";
            if (st !== "ATTEMPT_STATUS_ACCEPTED" && st !== 3) {{
              throw new Error("SessionService.Submit not accepted on " + sessionId + ": " + JSON.stringify(sub));
            }}
            return sub;
          }};

          const settlePendingApprovalIfAny = async (tab, csrf, sessionId) => {{
            const listed = await apiCall(tab, csrf, "/gul.v2.OperatorService/ListInteractions", {{ sessionId }});
            const cards = Array.isArray(listed.cards) ? listed.cards : [];
            for (const summary of cards) {{
              if (!summary || !summary.interactionId) continue;
              const got = await apiCall(tab, csrf, "/gul.v2.OperatorService/GetInteraction", {{
                sessionId,
                interactionId: summary.interactionId,
              }});
              const detail = got.card;
              if (!detail || (detail.state !== "INTERACTION_STATE_PENDING" && detail.state !== 1)) continue;
              const resolved = await apiCall(tab, csrf, "/gul.v2.OperatorService/ResolveInteraction", {{
                sessionId,
                interactionId: detail.interactionId,
                clientAttemptId: "m2-settle-" + await tab.evaluate(() => crypto.randomUUID()),
                interactionRevision: String(detail.interactionRevision || "1"),
                runRevision: String(detail.runRevision || "1"),
                threadGeneration: String(detail.threadGeneration || "1"),
                turnRef: detail.turnRef || "",
                decision: "INTERACTION_DECISION_ACCEPT_ONCE",
                answers: [],
                grantedPermissions: detail.permission?.requestedPermissions || [],
              }});
              const aStatus = resolved.attempt ? resolved.attempt.status : "";
              if (aStatus !== "ATTEMPT_STATUS_ACCEPTED" && aStatus !== 3) {{
                throw new Error("ResolveInteraction not accepted on " + sessionId + ": " + JSON.stringify(resolved));
              }}
            }}
            const deadline = Date.now() + 25000;
            while (Date.now() < deadline) {{
              const cur = await apiCall(tab, csrf, "/gul.v2.SessionService/GetSession", {{ sessionId }});
              const st = cur.session ? cur.session.state : "";
              const pending = cur.session ? (cur.session.pendingApprovals || 0) : 0;
              if (cur.sendEligible && pending === 0) {{
                return true;
              }}
              await tab.waitForTimeout(150);
            }}
            throw new Error("session did not settle to IDLE + sendEligible after approval resolution: " + sessionId);
          }};

          const ensureSessionActiveInBackground = async (tab, csrf, sessionId, tag, forceNewTurn = false) => {{
            const cur = await apiCall(tab, csrf, "/gul.v2.SessionService/GetSession", {{ sessionId }});
            const st = cur.session ? cur.session.state : "";
            const pending = cur.session ? (cur.session.pendingApprovals || 0) : 0;
            if (!forceNewTurn && !cur.sendEligible && (st === "SESSION_STATE_ACTIVE" || st === 2 || st === "SESSION_STATE_NEEDS_ATTENTION" || st === 3 || pending > 0)) {{
              return true;
            }}
            await submitPromptViaApi(
              tab,
              csrf,
              sessionId,
              "GUL_GATE_B_WRITE m2-pool-hold-" + tag + "-" + Date.now(),
              "m2-hold-" + tag
            );
            const deadline = Date.now() + 20000;
            while (Date.now() < deadline) {{
              const check = await apiCall(tab, csrf, "/gul.v2.SessionService/GetSession", {{ sessionId }});
              const sState = check.session ? check.session.state : "";
              const sPending = check.session ? (check.session.pendingApprovals || 0) : 0;
              if (!check.sendEligible && (sState === "SESSION_STATE_ACTIVE" || sState === 2 || sState === "SESSION_STATE_NEEDS_ATTENTION" || sState === 3 || sPending > 0)) {{
                return true;
              }}
              await tab.waitForTimeout(150);
            }}
            throw new Error("session failed to enter ACTIVE or NEEDS_ATTENTION state: " + sessionId);
          }};

          page.__m2D4 = {{
            cfg,
            clients,
            focusedIds: [...cfg.initialWatched[0], ...cfg.initialWatched[1], ...cfg.initialWatched[2]],
            apiCall,
            settleUnknownSubmit,
            readUiSubmitTurn,
            readUiInteractionAttempt,
            submitPromptViaApi,
            settlePendingApprovalIfAny,
            ensureSessionActiveInBackground,
          }};
          return {{ contextsCreated: clients.length }};
        }}"""
        self._run_js(setup_js, timeout=45)

        cold_open_samples_ms = []
        initial_watched = [all_ids[0:2], all_ids[2:4], all_ids[4:6]]
        for c_idx in range(3):
            for t_idx in range(2):
                sid = initial_watched[c_idx][t_idx]
                cold_ms = self._measure_single_cold_open(c_idx, t_idx, sid)
                cold_open_samples_ms.append(cold_ms)

        self._remove_auth_state_files()

        # Arm all 10 pool sessions so every session is genuinely SESSION_STATE_ACTIVE or SESSION_STATE_NEEDS_ATTENTION:
        arm_all_js = """async (page) => {
          const state = page.__m2D4;
          const ctrlTab = state.clients[0].pages[0].page;
          const csrf = state.clients[0].csrfToken;
          for (const sid of state.cfg.allSessionIds) {
            await state.ensureSessionActiveInBackground(ctrlTab, csrf, sid, "init");
          }
          return { armedCount: state.cfg.allSessionIds.length };
        }"""
        self._run_js(arm_all_js, timeout=180)
        return {"cold_open_samples_ms": cold_open_samples_ms}

    def _sample_list_sessions_all_clients(self):
        js = """async (page) => {
          const state = page.__m2D4;
          const poolSet = new Set(state.cfg.allSessionIds);
          const fSet = new Set(state.focusedIds || []);
          const samples = [];
          for (let cIdx = 0; cIdx < state.clients.length; cIdx++) {
            const client = state.clients[cIdx];
            const tab = client.pages[0].page;
            const res = await tab.evaluate(async ({ csrf, poolIds, focusedIds }) => {
              const pSet = new Set(poolIds);
              const fSetLocal = new Set(focusedIds);
              const t0 = performance.now();
              const resp = await fetch("/gul.v2.SessionService/ListSessions", {
                method: "POST",
                credentials: "same-origin",
                headers: {
                  "Content-Type": "application/json",
                  "Connect-Protocol-Version": "1",
                  "X-Gul-Request": "1",
                  "X-Gul-CSRF": csrf,
                },
                body: JSON.stringify({ limit: 100 }),
              });
              const elapsedMs = performance.now() - t0;
              let sessions = [];
              if (resp.status === 200) {
                const body = await resp.json();
                sessions = Array.isArray(body.sessions) ? body.sessions : [];
              }
              let streamingCount = 0;
              let activePoolCount = 0;
              const unleasedPollingIds = [];
              for (const s of sessions) {
                const sid = s.sessionId || s.session_id || "";
                const st = s.state;
                const pending = s.pendingApprovals || s.pending_approvals || 0;
                const isActiveOrAttention = (
                  st === "SESSION_STATE_ACTIVE" ||
                  st === 2 ||
                  st === "SESSION_STATE_NEEDS_ATTENTION" ||
                  st === 3 ||
                  pending > 0
                );
                if (pSet.has(sid)) {
                  if (isActiveOrAttention) {
                    activePoolCount += 1;
                  }
                  if (fSetLocal.has(sid)) {
                    streamingCount += 1;
                  } else if (isActiveOrAttention) {
                    unleasedPollingIds.push(sid);
                  }
                }
              }
              return {
                status: resp.status,
                elapsed_ms: elapsedMs,
                total_returned: sessions.length,
                streaming_count: streamingCount,
                active_or_attention_pool_count: activePoolCount,
                unleased_polling_pool_ids: unleasedPollingIds,
              };
            }, { csrf: client.csrfToken, poolIds: Array.from(poolSet), focusedIds: Array.from(fSet) });
            res.client_idx = cIdx;
            samples.push(res);
          }
          return samples;
        }"""
        return self._run_js(js, timeout=45)

    def _rotate_focus_window(self, next_three_session_ids, tick_tag="rot"):
        """Rotates tab[1] across the 3 browser clients while keeping all 10 sessions active/attention."""
        payload = json.dumps({"nextIds": list(next_three_session_ids), "tag": str(tick_tag)})
        js = f"""async (page) => {{
          const req = {payload};
          const state = page.__m2D4;
          const ctrlTab = state.clients[0].pages[0].page;
          const csrf = state.clients[0].csrfToken;
          const prevIds = state.clients.map(c => c.pages[1].sessionId);
          for (const prevSid of prevIds) {{
            await state.ensureSessionActiveInBackground(ctrlTab, csrf, prevSid, req.tag);
          }}
          for (let cIdx = 0; cIdx < 3; cIdx++) {{
            const client = state.clients[cIdx];
            const nextSid = req.nextIds[cIdx];
            await state.ensureSessionActiveInBackground(ctrlTab, csrf, nextSid, req.tag + "-in");
            const tab = client.pages[1].page;
            await tab.goto(state.cfg.origin + "/s/" + encodeURIComponent(nextSid));
            await tab.waitForSelector("section.read-detail", {{ timeout: 15000 }});
            await tab.getByLabel("지시사항 초안", {{ exact: true }}).waitFor({{ timeout: 15000 }});
            client.pages[1].sessionId = nextSid;
          }}
          state.focusedIds = [
            state.clients[0].pages[0].sessionId,
            state.clients[0].pages[1].sessionId,
            state.clients[1].pages[0].sessionId,
            state.clients[1].pages[1].sessionId,
            state.clients[2].pages[0].sessionId,
            state.clients[2].pages[1].sessionId,
          ];
          return state.focusedIds;
        }}"""
        return self._run_js(js, timeout=90)

    def _execute_foreground_answer_turn(self, client_idx, tab_idx, prompt_text, tick_tag="fg-ans"):
        before_emissions = fetch_loopback_emissions_snapshot(self.responses_port).get("emissions") or {}
        known_tokens = list(before_emissions.keys())
        prep_payload = json.dumps(
            {
                "clientIdx": int(client_idx),
                "tabIdx": int(tab_idx),
                "promptText": str(prompt_text),
                "knownTokens": known_tokens,
            }
        )
        prep_js = f"""async (page) => {{
          const req = {prep_payload};
          const state = page.__m2D4;
          const client = state.clients[req.clientIdx];
          const slot = client.pages[req.tabIdx];
          const tab = slot.page;

          await tab.bringToFront();
          await state.settlePendingApprovalIfAny(tab, client.csrfToken, slot.sessionId);
          await tab.reload();
          await tab.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "초안 저장" && !b.disabled), null, {{ timeout: 15000 }});
          const beforeConversation = await state.apiCall(tab, client.csrfToken, "/gul.v2.ConversationService/ListConversation", {{ sessionId: slot.sessionId, limit: 20 }});
          const knownTurnIds = (beforeConversation.items || []).map(item => item.turnId).filter(Boolean);
          await tab.evaluate((known) => {{
            window.__m2PaintPromise = new Promise((resolve) => {{
              let settled = false;
              const checkDom = () => {{
                const nodes = document.querySelectorAll("article.read-message.read-answer");
                for (const el of nodes) {{
                  const txt = el.textContent || "";
                  const m = txt.match(/M2_FINAL\\s+([0-9a-f]{{16}})/);
                  if (m && !known.includes(m[1]) && el.getBoundingClientRect().height > 0) {{
                    return {{ matched_text: txt, token: m[1] }};
                  }}
                }}
                return null;
              }};
              const finish = (hit, mutationPerfNs) => {{
                if (settled) return;
                settled = true;
                observer.disconnect();
                requestAnimationFrame(() => {{
                  requestAnimationFrame(() => {{
                    resolve({{
                      kind: "answer",
                      token: hit.token,
                      matched_text: hit.matched_text,
                      mutation_perf_ns: mutationPerfNs,
                      browser_paint_perf_ns: Math.round(performance.now() * 1e6),
                      raf_depth: 2,
                    }});
                  }});
                }});
              }};
              const observer = new MutationObserver(() => {{
                const hit = checkDom();
                if (hit !== null) finish(hit, Math.round(performance.now() * 1e6));
              }});
              observer.observe(document.body, {{ childList: true, subtree: true, characterData: true }});
              const initial = checkDom();
              if (initial !== null) finish(initial, Math.round(performance.now() * 1e6));
            }});
          }}, req.knownTokens);

          const composer = tab.getByLabel("지시사항 초안", {{ exact: true }});
          await composer.fill(req.promptText);
          await tab.waitForFunction(
            () => [...document.querySelectorAll("button")].some(b => b.textContent === "전송" && !b.disabled),
            {{ timeout: 15000 }}
          );
          return {{ sessionId: slot.sessionId, knownTurnIds }};
        }}"""
        prep_res = self._run_js(prep_js, timeout=45)
        b1 = self._capture_clock_bracket(client_idx, tab_idx)

        exec_payload = json.dumps(
            {
                "clientIdx": int(client_idx),
                "tabIdx": int(tab_idx),
                "tag": str(tick_tag),
                "expectedPromptText": str(prompt_text),
                "knownTurnIds": prep_res["knownTurnIds"],
            }
        )
        exec_js = f"""async (page) => {{
          const req = {exec_payload};
          const state = page.__m2D4;
          const client = state.clients[req.clientIdx];
          const slot = client.pages[req.tabIdx];
          const tab = slot.page;

          const submitRespPromise = tab.waitForResponse(
            r => r.url().endsWith("/gul.v2.SessionService/Submit"),
            {{ timeout: 20000 }}
          );
          await tab.getByRole("button", {{ name: "전송", exact: true }}).click();
          const submitResp = await submitRespPromise;
          if (submitResp.status() !== 200) {{
            throw new Error("foreground answer Submit HTTP " + submitResp.status());
          }}
          const turnId = await state.readUiSubmitTurn(tab, client.csrfToken, slot.sessionId, req.expectedPromptText, req.knownTurnIds);
          const paintObs = await tab.evaluate(() => window.__m2PaintPromise);
          await state.ensureSessionActiveInBackground(tab, client.csrfToken, slot.sessionId, req.tag + "-rearm", true);
          return {{
            session_id: slot.sessionId,
            turn_id: turnId,
            paint_observation: paintObs,
          }};
        }}"""
        turn_res = self._run_js(exec_js, timeout=90)
        b2 = self._capture_clock_bracket(client_idx, tab_idx)
        after_emissions = fetch_loopback_emissions_snapshot(self.responses_port).get("emissions") or {}
        return {
            "session_id": turn_res["session_id"],
            "turn_id": turn_res.get("turn_id", ""),
            "paint_observation": turn_res["paint_observation"],
            "clock_brackets": [b1, b2],
            "emissions": after_emissions,
        }

    def _execute_foreground_approval_turn(self, client_idx, tab_idx, prompt_text, tick_tag="fg-app"):
        before_emissions = fetch_loopback_emissions_snapshot(self.responses_port).get("emissions") or {}
        known_tokens = list(before_emissions.keys())
        prep_payload = json.dumps(
            {
                "clientIdx": int(client_idx),
                "tabIdx": int(tab_idx),
                "promptText": str(prompt_text),
                "knownTokens": known_tokens,
            }
        )
        prep_js = f"""async (page) => {{
          const req = {prep_payload};
          const state = page.__m2D4;
          const client = state.clients[req.clientIdx];
          const slot = client.pages[req.tabIdx];
          const tab = slot.page;

          await tab.bringToFront();
          await state.settlePendingApprovalIfAny(tab, client.csrfToken, slot.sessionId);
          await tab.reload();
          await tab.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "초안 저장" && !b.disabled), null, {{ timeout: 15000 }});
          const beforeConversation = await state.apiCall(tab, client.csrfToken, "/gul.v2.ConversationService/ListConversation", {{ sessionId: slot.sessionId, limit: 20 }});
          const knownTurnIds = (beforeConversation.items || []).map(item => item.turnId).filter(Boolean);
          const beforeInteractions = await state.apiCall(
            tab,
            client.csrfToken,
            "/gul.v2.OperatorService/ListInteractions",
            {{ sessionId: slot.sessionId }}
          );
          const domIds = await tab.evaluate(() =>
            [...document.querySelectorAll("article.read-approval[data-interaction-id]")]
              .map(el => el.getAttribute("data-interaction-id") || "")
              .filter(Boolean)
          );
          const apiIds = ((beforeInteractions && beforeInteractions.cards) || [])
            .map(c => c.interactionId || "")
            .filter(Boolean);
          const knownInteractionIds = Array.from(new Set([...domIds, ...apiIds]));

          await tab.evaluate(({{ knownIids, knownToks }}) => {{
            window.__m2PaintPromise = new Promise((resolve) => {{
              let settled = false;
              const checkDom = () => {{
                const nodes = document.querySelectorAll("article.read-approval[data-interaction-id]");
                for (const el of nodes) {{
                  const iid = el.getAttribute("data-interaction-id") || "";
                  if (!iid || knownIids.includes(iid)) continue;
                  if (el.getBoundingClientRect().height <= 0) continue;
                  const txt = el.textContent || "";
                  const m = txt.match(/m2-once-([0-9a-f]{{16}})\\.txt/);
                  const hasBtn = [...el.querySelectorAll("button")].some(b => b.textContent === "이번만 승인" && !b.disabled);
                  if (m && !knownToks.includes(m[1]) && hasBtn) {{
                    return {{ interaction_id: iid, token: m[1], matched_text: txt }};
                  }}
                }}
                return null;
              }};
              const finish = (hit, mutationPerfNs) => {{
                if (settled) return;
                settled = true;
                observer.disconnect();
                requestAnimationFrame(() => {{
                  requestAnimationFrame(() => {{
                    resolve({{
                      kind: "approval",
                      interaction_id: hit.interaction_id,
                      token: hit.token,
                      matched_text: hit.matched_text,
                      mutation_perf_ns: mutationPerfNs,
                      browser_paint_perf_ns: Math.round(performance.now() * 1e6),
                      raf_depth: 2,
                    }});
                  }});
                }});
              }};
              const observer = new MutationObserver(() => {{
                const hit = checkDom();
                if (hit !== null) finish(hit, Math.round(performance.now() * 1e6));
              }});
              observer.observe(document.body, {{ childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ["disabled"] }});
              const initial = checkDom();
              if (initial !== null) finish(initial, Math.round(performance.now() * 1e6));
            }});
          }}, {{ knownIids: knownInteractionIds, knownToks: req.knownTokens }});

          const composer = tab.getByLabel("지시사항 초안", {{ exact: true }});
          const poolIndex = state.cfg.allSessionIds.indexOf(slot.sessionId);
          if (poolIndex < 0) throw new Error("unknown pool workspace for approval");
          const submittedPromptText = req.promptText + " M2_POOL_WORKSPACE_INDEX=" + poolIndex;
          await composer.fill(submittedPromptText);
          await tab.waitForFunction(
            () => [...document.querySelectorAll("button")].some(b => b.textContent === "전송" && !b.disabled),
            {{ timeout: 15000 }}
          );
          return {{ knownInteractionIds, knownTurnIds, submittedPromptText }};
        }}"""
        prep_res = self._run_js(prep_js, timeout=45)
        known_interaction_ids = list((prep_res or {}).get("knownInteractionIds") or [])

        b1 = self._capture_clock_bracket(client_idx, tab_idx)

        step1_payload = json.dumps(
            {
                "clientIdx": int(client_idx),
                "tabIdx": int(tab_idx),
                "knownTokens": known_tokens,
                "knownTurnIds": prep_res["knownTurnIds"],
                "expectedPromptText": prep_res["submittedPromptText"],
            }
        )
        step1_js = f"""async (page) => {{
          const req = {step1_payload};
          const state = page.__m2D4;
          const client = state.clients[req.clientIdx];
          const slot = client.pages[req.tabIdx];
          const tab = slot.page;

          const submitRespPromise = tab.waitForResponse(
            r => r.url().endsWith("/gul.v2.SessionService/Submit"),
            {{ timeout: 20000 }}
          );
          await tab.getByRole("button", {{ name: "전송", exact: true }}).click();
          const submitResp = await submitRespPromise;
          if (submitResp.status() !== 200) {{
            throw new Error("foreground approval Submit HTTP " + submitResp.status());
          }}
          const submitTurnId = await state.readUiSubmitTurn(tab, client.csrfToken, slot.sessionId, req.expectedPromptText, req.knownTurnIds);
          const approvalPaintObs = await tab.evaluate(async () => {{
            let timer;
            try {{
              return await Promise.race([
                window.__m2PaintPromise,
                new Promise((_, reject) => {{
                  timer = setTimeout(() => reject(new Error("approval paint timeout: " + JSON.stringify({{
                    visibility: document.visibilityState,
                    cards: [...document.querySelectorAll("article.read-approval")].map(el => ({{
                      interaction_id: el.getAttribute("data-interaction-id"),
                      text: (el.textContent || "").slice(0, 500),
                      buttons: [...el.querySelectorAll("button")].map(b => ({{ text: b.textContent, disabled: b.disabled }})),
                    }})),
                  }}))), 20000);
                }}),
              ]);
            }} finally {{ clearTimeout(timer); }}
          }});

          const cardDetailResp = await state.apiCall(
            tab,
            client.csrfToken,
            "/gul.v2.OperatorService/GetInteraction",
            {{ sessionId: slot.sessionId, interactionId: approvalPaintObs.interaction_id }}
          );
          const turnRef = submitTurnId;
          if (!turnRef) throw new Error("approval Submit response lacks raw acceptedTurnId");

          await tab.evaluate(({{ expectedToken, knownToks }}) => {{
            window.__m2PaintPromise = new Promise((resolve) => {{
              let settled = false;
              const checkDom = () => {{
                const nodes = document.querySelectorAll("article.read-message.read-answer");
                for (const el of nodes) {{
                  const txt = el.textContent || "";
                  const m = txt.match(/M2_FINAL\\s+([0-9a-f]{{16}})/);
                  if (m && (m[1] === expectedToken || !knownToks.includes(m[1])) && el.getBoundingClientRect().height > 0) {{
                    return {{ matched_text: txt, token: m[1] }};
                  }}
                }}
                return null;
              }};
              const finish = (hit, mutationPerfNs) => {{
                if (settled) return;
                settled = true;
                observer.disconnect();
                requestAnimationFrame(() => {{
                  requestAnimationFrame(() => {{
                    resolve({{
                      kind: "answer",
                      token: hit.token,
                      matched_text: hit.matched_text,
                      mutation_perf_ns: mutationPerfNs,
                      browser_paint_perf_ns: Math.round(performance.now() * 1e6),
                      raf_depth: 2,
                    }});
                  }});
                }});
              }};
              const observer = new MutationObserver(() => {{
                const hit = checkDom();
                if (hit !== null) finish(hit, Math.round(performance.now() * 1e6));
              }});
              observer.observe(document.body, {{ childList: true, subtree: true, characterData: true }});
            }});
          }}, {{ expectedToken: approvalPaintObs.token, knownToks: req.knownTokens }});

          return {{
            session_id: slot.sessionId,
            turn_id: turnRef,
            approval_paint_observation: approvalPaintObs,
          }};
        }}"""
        step1_res = self._run_js(step1_js, timeout=75)
        b2 = self._capture_clock_bracket(client_idx, tab_idx)
        mid_emissions = fetch_loopback_emissions_snapshot(self.responses_port).get("emissions") or {}

        approval_obs = step1_res["approval_paint_observation"]
        b3 = self._capture_clock_bracket(client_idx, tab_idx)

        step2_payload = json.dumps(
            {
                "clientIdx": int(client_idx),
                "tabIdx": int(tab_idx),
                "interactionId": approval_obs["interaction_id"],
                "tag": str(tick_tag),
            }
        )
        step2_js = f"""async (page) => {{
          const req = {step2_payload};
          const state = page.__m2D4;
          const client = state.clients[req.clientIdx];
          const slot = client.pages[req.tabIdx];
          const tab = slot.page;

          const targetCard = tab.locator('article.read-approval[data-interaction-id="' + req.interactionId + '"]');
          for (const checkbox of await targetCard.getByRole("checkbox").all()) {{
            await checkbox.check();
          }}
          const beforeResolution = await state.apiCall(tab, client.csrfToken, "/gul.v2.OperatorService/ListInteractions", {{ sessionId: slot.sessionId }});
          const knownAttemptIds = (beforeResolution.attempts || []).map(a => a.attemptId);
          const resolveRespPromise = tab.waitForResponse(
            r => r.url().endsWith("/gul.v2.OperatorService/ResolveInteraction"),
            {{ timeout: 20000 }}
          );
          await targetCard.getByRole("button", {{ name: "이번만 승인", exact: true }}).click();
          const resolveResp = await resolveRespPromise;
          if (resolveResp.status() !== 200) {{
            throw new Error("ResolveInteraction HTTP " + resolveResp.status());
          }}
          await state.readUiInteractionAttempt(tab, client.csrfToken, slot.sessionId, req.interactionId, knownAttemptIds);
          const answerPaintObs = await tab.evaluate(() => window.__m2PaintPromise);
          await state.ensureSessionActiveInBackground(tab, client.csrfToken, slot.sessionId, req.tag + "-rearm", true);
          return {{
            answer_paint_observation: answerPaintObs,
          }};
        }}"""
        step2_res = self._run_js(step2_js, timeout=75)
        b4 = self._capture_clock_bracket(client_idx, tab_idx)
        final_emissions = fetch_loopback_emissions_snapshot(self.responses_port).get("emissions") or {}

        answer_obs = step2_res["answer_paint_observation"]
        return {
            "session_id": step1_res["session_id"],
            "turn_id": step1_res["turn_id"],
            "interaction_id": approval_obs["interaction_id"],
            "known_interaction_ids": known_interaction_ids,
            "token": answer_obs.get("token") or approval_obs.get("token"),
            "approval_paint_observation": approval_obs,
            "approval_clock_brackets": [b1, b2],
            "mid_emissions": mid_emissions,
            "answer_paint_observation": answer_obs,
            "answer_clock_brackets": [b3, b4],
            "final_emissions": final_emissions,
        }

    def _execute_unleased_background_turn(self, unleased_session_id, prompt_text, tick_tag="bg"):
        payload = json.dumps(
            {
                "sessionId": str(unleased_session_id),
                "promptText": str(prompt_text),
                "tag": str(tick_tag),
            }
        )
        js = f"""async (page) => {{
          const req = {payload};
          const state = page.__m2D4;
          const client = state.clients[0];
          const tab = client.pages[0].page;
          const csrf = client.csrfToken;

          await state.settlePendingApprovalIfAny(tab, csrf, req.sessionId);
          const beforeConv = await state.apiCall(tab, csrf, "/gul.v2.ConversationService/ListConversation", {{
            sessionId: req.sessionId,
            before: "",
            after: "",
            limit: 20,
          }});
          const seenCursors = new Set(((beforeConv && beforeConv.items) || []).map(i => i.cursor));

          const t0 = await tab.evaluate(() => performance.now());
          await state.submitPromptViaApi(tab, csrf, req.sessionId, req.promptText, "m2-bg-" + req.tag);

          const result = await tab.evaluate(async ({{ csrf, sessionId, seen, t0 }}) => {{
            const seenSet = new Set(seen);
            const deadline = performance.now() + 12000;
            while (performance.now() < deadline) {{
              await new Promise(r => setTimeout(r, 250));
              const convResp = await fetch("/gul.v2.ConversationService/ListConversation", {{
                method: "POST",
                credentials: "same-origin",
                headers: {{
                  "Content-Type": "application/json",
                  "Connect-Protocol-Version": "1",
                  "X-Gul-Request": "1",
                  "X-Gul-CSRF": csrf,
                }},
                body: JSON.stringify({{ sessionId, before: "", after: "", limit: 20 }}),
              }});
              if (convResp.status !== 200) {{
                throw new Error("ListConversation HTTP " + convResp.status);
              }}
              const data = await convResp.json();
              const items = Array.isArray(data.items) ? data.items : [];
              if (items.some(i => !seenSet.has(i.cursor) && (i.text || "").includes("M2_FINAL "))) {{
                return {{ ok: true, status: 200, convergence_ms: performance.now() - t0 }};
              }}
            }}
            return {{ ok: false, status: 408, convergence_ms: performance.now() - t0 }};
          }}, {{ csrf, sessionId: req.sessionId, seen: Array.from(seenCursors), t0 }});

          await state.ensureSessionActiveInBackground(tab, csrf, req.sessionId, req.tag + "-rearm", true);
          if (!result.ok) {{
            throw new Error("unleased background turn did not converge within 10s on " + req.sessionId);
          }}
          return result;
        }}"""
        return self._run_js(js, timeout=75)

    def _settle_all_pool_sessions(self):
        js = """async (page) => {
          const state = page.__m2D4;
          const tab = state.clients[0].pages[0].page;
          const csrf = state.clients[0].csrfToken;
          for (const sid of state.cfg.allSessionIds) {
            await state.settlePendingApprovalIfAny(tab, csrf, sid);
          }
          return { settled: state.cfg.allSessionIds.length };
        }"""
        return self._run_js(js, timeout=180)

    def _run_common_ui_checks(self):
        js = """async (page) => {
          const state = page.__m2D4;
          const tab = state.clients[0].pages[0].page;
          const checkViewport = async (w, h) => {
            await tab.setViewportSize({ width: w, height: h });
            await tab.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
            return await tab.evaluate(() => {
              const paneOverflow = [...document.querySelectorAll('.read-main,.read-detail-center,.read-detail-content,[role=tabpanel]')]
                .some(e => e.scrollWidth > e.clientWidth + 1);
              const noOverflow = document.documentElement.scrollWidth <= window.innerWidth + 1 && !paneOverflow;
              const text = document.body.innerText || "";
              const rawEnums = /\\b(?:(?:RUN_LIFECYCLE|SESSION_STATE|INTERACTION_STATE|OPERATION_KIND|ATTEMPT_STATUS|ATTEMPT_SUBSTATE|OPERATOR_ACTION|SUBMIT_RECOVERY_ACTION|CREATION_RECOVERY_ACTION|INTERACTION_RECOVERY_ACTION|RUN_ACTION_STATUS|INTERACTION_KIND|INTERACTION_DECISION|SESSION_MODE|HEALTH|DELTA_KIND|CONVERSATION_KIND|ERROR_CODE|ACTION_CLASS)_[A-Z_]+)\\b/.test(text);
              const pathLeak = /\\/(?:private|Volumes|Users|tmp)\\//.test(text);
              return noOverflow && !rawEnums && !pathLeak;
            });
          };
          const desktopOk = await checkViewport(1440, 900);
          const mobileOk = await checkViewport(390, 844);
          await tab.setViewportSize({ width: 1440, height: 900 });
          const storageAudit = await tab.evaluate(async () => {
            const ls = window.localStorage.length;
            const ss = window.sessionStorage.length;
            const dbs = window.indexedDB.databases ? (await window.indexedDB.databases()).length : 0;
            const caches = window.caches ? (await window.caches.keys()).length : 0;
            const registrations = navigator.serviceWorker ? await navigator.serviceWorker.getRegistrations() : [];
            const workerUrl = new URL("/service-worker.js", location.origin).href;
            const statelessWorkerOnly = registrations.length <= 1 && registrations.every(reg =>
              reg.scope === location.origin + "/" && [reg.active, reg.waiting, reg.installing]
                .filter(Boolean).every(worker => worker.scriptURL === workerUrl));
            return {local_storage: ls, session_storage: ss, indexed_databases: dbs, caches,
                    service_workers: registrations.length, stateless_worker_only: statelessWorkerOnly,
                    clean: ls === 0 && ss === 0 && dbs === 0 && caches === 0 && statelessWorkerOnly};
          });
          return {
            desktop_1440x900_ok: desktopOk,
            mobile_390x844_ok: mobileOk,
            storage_clean: storageAudit.clean,
            storage_audit: storageAudit,
            privacy_copy_clean: desktopOk && mobileOk,
          };
        }"""
        return self._run_js(js, timeout=45)

    def build_playwright_cli_config(self, spki_pin):
        """Builds Playwright CLI configuration using browser.userDataDir without forbidden --user-data-dir launchOptions.args."""
        return {
            "browser": {
                "browserName": "chromium",
                "isolated": False,
                "userDataDir": str(self.user_data_dir),
                "launchOptions": {
                    "executablePath": self.chrome_executable,
                    "headless": True,
                    "args": [
                        f"--ignore-certificate-errors-spki-list={spki_pin}",
                    ],
                },
            }
        }

    def run_campaign(self):
        """Runs browser setup, warmup (10..120s), and 600s real-browser Case 7 measurement window."""
        runtime_info = verify_browser_runtime_environment(self.browser_runtime)
        baseline_rows = snapshot_process_table()
        baseline_identity = {r["pid"]: r["birth"] for r in baseline_rows}

        self.browser_dir.mkdir(parents=True, exist_ok=True)
        os.chmod(self.browser_dir, 0o700)
        self.user_data_dir.mkdir(parents=True, exist_ok=True)
        os.chmod(self.user_data_dir, 0o700)

        spki_pin = certificate_spki_pin("127.0.0.1", self.gul_port)
        write_private_json(
            self.config_path,
            self.build_playwright_cli_config(spki_pin),
        )

        session_by_id = {item["session_id"]: item for item in self.active_sessions}
        all_session_ids = [item["session_id"] for item in self.active_sessions]

        warmup_start_ns = 0
        measurement_start_ns = 0
        measurement_finish_ns = 0
        cold_open_samples = []
        list_latencies_ms = []
        list_error_count = 0
        list_429_count = 0
        max_streaming_observed = 0
        min_active_pool_sessions = None
        last_unleased_polling_ids = []
        distinct_focused = set(all_session_ids[:6])
        handoff_cycles = 0
        rotation_offset = 0
        foreground_samples = []
        answer_sample_count = 0
        approval_sample_count = 0
        missing_stage_count = 0
        unleased_turn_convergences_ms = []
        common_checks = {}
        execution_error = ""

        try:
            # Open root "/" (not nonexistent /login) and initialize 3 authenticated contexts + 10 active pool sessions BEFORE warmup timer starts:
            self._cli("open", self.origin, timeout=60)
            init_info = self._init_three_browser_clients(spki_pin)
            cold_open_samples = list(init_info.get("cold_open_samples_ms") or [])

            # Fail before the long window if actual answer or approval UI cannot finish.
            # These unmeasured checks never count as campaign paint samples.
            self._execute_foreground_answer_turn(
                0, 0, "M2_D4_PREFLIGHT_ANSWER", tick_tag="preflight-answer"
            )
            self._execute_foreground_approval_turn(
                0, 0, "GUL_GATE_B_WRITE M2_D4_PREFLIGHT_APPROVAL",
                tick_tag="preflight-approval",
            )

            # Verify all 10 sessions are active/attention before starting warmup clock (D-4, D-10):
            pre_warmup_samples = self._sample_list_sessions_all_clients() or []
            if not pre_warmup_samples or any(
                int(s.get("status", 0)) != 200 or int(s.get("active_or_attention_pool_count", 0)) < 10
                for s in pre_warmup_samples
            ):
                raise RuntimeError("all 10 pool sessions were not active/attention prior to warmup start")

            warmup_start_ns = time.monotonic_ns()
            planned_warmup_end_ns = warmup_start_ns + int(self.warmup_seconds * 1e9)
            self.arm_telemetry_specs(planned_warmup_end_ns)

            while time.monotonic_ns() < planned_warmup_end_ns:
                self._sample_list_sessions_all_clients()
                time.sleep(1.0)

            measurement_start_ns = time.monotonic_ns()
            self.arm_telemetry_specs(measurement_start_ns)
            write_private_json(
                self.home / "m2-d4-profile-measurement-spec.json",
                json.loads((self.home / "m2-d4-telemetry-spec.json").read_text(encoding="utf-8")),
            )
            measurement_end_ns = measurement_start_ns + int(self.measurement_seconds * 1e9)

            tick = 0
            while time.monotonic_ns() < measurement_end_ns:
                tick += 1
                iter_start_ns = time.monotonic_ns()

                list_batch = self._sample_list_sessions_all_clients() or []
                if not list_batch:
                    list_error_count += 1
                for sample in list_batch:
                    status = int(sample.get("status", 0))
                    if status == 429:
                        list_429_count += 1
                    elif status != 200:
                        list_error_count += 1
                    else:
                        list_latencies_ms.append(float(sample.get("elapsed_ms", 0.0)))
                        max_streaming_observed = max(max_streaming_observed, int(sample.get("streaming_count", 0)))
                        active_cnt = int(sample.get("active_or_attention_pool_count", 0))
                        if min_active_pool_sessions is None:
                            min_active_pool_sessions = active_cnt
                        else:
                            min_active_pool_sessions = min(min_active_pool_sessions, active_cnt)
                        if sample.get("unleased_polling_pool_ids"):
                            last_unleased_polling_ids = list(sample["unleased_polling_pool_ids"])

                if tick % 45 == 0:
                    rotation_offset = (rotation_offset + 3) % len(all_session_ids)
                    ordered = all_session_ids[rotation_offset:] + all_session_ids[:rotation_offset]
                    focused_now = self._rotate_focus_window(ordered[:3], tick_tag=f"t{tick}") or ordered[:3]
                    distinct_focused.update(focused_now)
                    handoff_cycles += 1

                if tick % 60 == 15:
                    client_idx = (tick // 60) % 3
                    tab_idx = 0
                    prompt = f"M2_D4_FG_ANSWER_{tick}_{time.monotonic_ns()}"
                    try:
                        fg = self._execute_foreground_answer_turn(
                            client_idx, tab_idx, prompt, tick_tag=f"ans-{tick}"
                        )
                        write_private_json(self.home / f"m2-d4-foreground-raw-answer-{tick}.json", fg)
                        sid = fg["session_id"]
                        run_id = session_by_id.get(sid, {}).get("run_id", sid)
                        tok = fg["paint_observation"].get("token", "")
                        turn_id = fg.get("turn_id", "")
                        gw_events = read_jsonl_records(self.home / "m2-d4-telemetry-events.jsonl")
                        st_commits = read_jsonl_records(self.data_dir / "m2-d4-storage-commits.jsonl")
                        ev = link_causal_clock_stages(
                            event_id=f"d4-fg-answer-{tick}",
                            kind="answer",
                            token=tok,
                            session_id=sid,
                            run_id=run_id,
                            turn_id=turn_id,
                            emissions_snapshot=fg["emissions"],
                            gateway_events=gw_events,
                            storage_commits=st_commits,
                            paint_observation=fg["paint_observation"],
                            clock_brackets=fg["clock_brackets"],
                            bound_ms=1000.0,
                        )
                        foreground_samples.append(ev)
                        answer_sample_count += 1
                    except Exception:
                        missing_stage_count += 1

                elif tick % 120 == 40:
                    client_idx = (tick // 120) % 3
                    tab_idx = 0
                    prompt = f"GUL_GATE_B_WRITE M2_D4_FG_APPROVAL_{tick}_{time.monotonic_ns()}"
                    try:
                        fg = self._execute_foreground_approval_turn(
                            client_idx, tab_idx, prompt, tick_tag=f"app-{tick}"
                        )
                        write_private_json(self.home / f"m2-d4-foreground-raw-approval-{tick}.json", fg)
                        sid = fg["session_id"]
                        run_id = session_by_id.get(sid, {}).get("run_id", sid)
                        tok = fg.get("token", "")
                        turn_id = fg.get("turn_id", "")
                        inter_id = fg.get("interaction_id", "")
                        known_iids = fg.get("known_interaction_ids") or []
                        gw_events = read_jsonl_records(self.home / "m2-d4-telemetry-events.jsonl")
                        st_commits = read_jsonl_records(self.data_dir / "m2-d4-storage-commits.jsonl")
                        ap_ev = link_causal_clock_stages(
                            event_id=f"d4-fg-approval-card-{tick}",
                            kind="approval",
                            token=tok,
                            session_id=sid,
                            run_id=run_id,
                            turn_id=turn_id,
                            interaction_id=inter_id,
                            known_interaction_ids=known_iids,
                            emissions_snapshot=fg["mid_emissions"],
                            gateway_events=gw_events,
                            storage_commits=st_commits,
                            paint_observation=fg["approval_paint_observation"],
                            clock_brackets=fg["approval_clock_brackets"],
                            bound_ms=1000.0,
                        )
                        foreground_samples.append(ap_ev)
                        approval_sample_count += 1

                        ans_ev = link_causal_clock_stages(
                            event_id=f"d4-fg-approval-answer-{tick}",
                            kind="answer",
                            token=tok,
                            session_id=sid,
                            run_id=run_id,
                            turn_id=turn_id,
                            emissions_snapshot=fg["final_emissions"],
                            gateway_events=gw_events,
                            storage_commits=st_commits,
                            paint_observation=fg["answer_paint_observation"],
                            clock_brackets=fg["answer_clock_brackets"],
                            bound_ms=1000.0,
                        )
                        foreground_samples.append(ans_ev)
                        answer_sample_count += 1
                    except Exception:
                        missing_stage_count += 1

                elif tick % 150 == 90:
                    ordered = all_session_ids[rotation_offset:] + all_session_ids[:rotation_offset]
                    unleased_sid = last_unleased_polling_ids[0] if last_unleased_polling_ids else ordered[-1]
                    try:
                        bg_res = self._execute_unleased_background_turn(
                            unleased_sid,
                            f"M2_D4_BG_UNLEASED_{tick}_{time.monotonic_ns()}",
                            tick_tag=f"bg-{tick}",
                        )
                        unleased_turn_convergences_ms.append(float(bg_res.get("convergence_ms", 999999.0)))
                    except Exception:
                        unleased_turn_convergences_ms.append(999999.0)

                elapsed_iter_s = (time.monotonic_ns() - iter_start_ns) / 1e9
                if elapsed_iter_s < 1.0:
                    time.sleep(1.0 - elapsed_iter_s)

            common_checks = self._run_common_ui_checks() or {}
            self._settle_all_pool_sessions()
            measurement_finish_ns = time.monotonic_ns()
        except BaseException as error:
            execution_error = f"{type(error).__name__}: {error}"
        finally:
            auth_files_removed = self._remove_auth_state_files()
            try:
                self._run_js(
                    """async (page) => {
                      const state = page.__m2D4;
                      if (state && Array.isArray(state.clients)) {
                        for (const c of state.clients) {
                          try { await c.context.close(); } catch {}
                        }
                      }
                      return { contextsClosed: true };
                    }""",
                    timeout=15,
                )
            except Exception:
                pass
            browser_closed = False
            browser_close_error = ""
            try:
                self._cli("close", timeout=30)
                browser_closed = True
            except Exception as error:
                browser_close_error = type(error).__name__
            try:
                absence_info = verify_owned_browser_absence(
                    markers=[str(self.user_data_dir), str(self.browser_dir), str(self.socket_dir), f"-s={self.session_name}"],
                    baseline_identity=baseline_identity,
                    required_samples=5,
                    timeout_sec=15.0,
                )
            except BaseException as error:
                absence_info = {"physical_absence": False, "absence_samples": 0,
                                "remaining_pids": [], "cleanup_failed": True,
                                "error": type(error).__name__}

        if measurement_finish_ns == 0:
            measurement_finish_ns = time.monotonic_ns()
        if min_active_pool_sessions is None:
            min_active_pool_sessions = 0

        gw_summary_path = self.home / "m2-d4-telemetry-summary.json"
        gw_summary = json.loads(gw_summary_path.read_text(encoding="utf-8")) if gw_summary_path.exists() else {}
        profile_path = self.home / "m2-warm-profile-receipt.json"
        profile_probe = json.loads(profile_path.read_text(encoding="utf-8")) if profile_path.exists() else {}
        actor_path = self.home / "m2-actor-read-measurement.json"
        actor_measurement = json.loads(actor_path.read_text(encoding="utf-8")) if actor_path.exists() else {}

        paint_summary = (
            m2_live.summarize_clock_bracketed_campaign(foreground_samples)
            if foreground_samples
            else {
                "verdict": "failed",
                "campaign_verdict": "failed",
                "sample_count": 0,
                "max_s_to_paint_upper_ms": 999999.0,
            }
        )
        paint_summary["verdict"] = paint_summary.get("campaign_verdict", paint_summary.get("verdict", "failed"))
        paint_summary["answer_sample_count"] = answer_sample_count
        paint_summary["approval_sample_count"] = approval_sample_count
        paint_summary["missing_stage_count"] = missing_stage_count

        list_p95, list_max = p95_and_max(list_latencies_ms)
        cold_p95, cold_max = p95_and_max(cold_open_samples)
        cold_min = round(min(float(v) for v in cold_open_samples), 3) if cold_open_samples else 0.0
        bg_p95, bg_max = p95_and_max(unleased_turn_convergences_ms)

        teardown_settled = (
            browser_closed
            and bool(absence_info["physical_absence"])
            and not bool(absence_info.get("cleanup_failed", False))
            and int(absence_info["absence_samples"]) >= 5
            and len(absence_info["remaining_pids"]) == 0
            and auth_files_removed
        )
        warmup_elapsed_s = (
            (measurement_start_ns - warmup_start_ns) / 1e9
            if (warmup_start_ns > 0 and measurement_start_ns >= warmup_start_ns)
            else 0.0
        )
        measurement_elapsed_s = (
            (measurement_finish_ns - measurement_start_ns) / 1e9
            if (measurement_start_ns > 0 and measurement_finish_ns >= measurement_start_ns)
            else 0.0
        )

        receipt = {
            "schema": D4_RECEIPT_SCHEMA,
            "approval_sha256": self.approval_sha256,
            "h3_sha256": self.h3_sha256,
            "browser_runtime": runtime_info,
            "profile_probe": profile_probe,
            "browser_teardown": {
                "closed": teardown_settled,
                "cli_close_ok": browser_closed,
                "error_class": browser_close_error,
                "physical_absence": absence_info["physical_absence"],
                "absence_samples": absence_info["absence_samples"],
                "remaining_pids": absence_info["remaining_pids"],
                "cleanup_failed": absence_info.get("cleanup_failed", False),
                "auth_state_files_removed": auth_files_removed,
                "user_data_dir": str(self.user_data_dir),
            },
            "browser_clients": 3,
            "watched_session_cap": 6,
            "active_session_count": len(self.active_sessions),
            "synthetic_closed_session_count": 500,
            "warmup_elapsed_seconds": warmup_elapsed_s,
            "measurement_elapsed_seconds": measurement_elapsed_s,
            "measurement_start_monotonic_ns": measurement_start_ns,
            "measurement_finish_monotonic_ns": measurement_finish_ns,
            "foreground_paint_summary": paint_summary,
            "foreground_paint_samples": foreground_samples,
            "list_sessions_metrics": {
                "sample_count": len(list_latencies_ms),
                "p95_ms": list_p95,
                "max_ms": list_max,
                "error_count": list_error_count,
                "status_429_count": list_429_count,
            },
            "cold_open_metrics": {
                "sample_count": len(cold_open_samples),
                "min_ms": cold_min,
                "p95_ms": cold_p95,
                "max_ms": cold_max,
            },
            "focus_handoff_metrics": {
                "handoff_cycles": handoff_cycles,
                "distinct_focused_sessions": len(distinct_focused),
                "max_streaming_sessions_observed": max_streaming_observed,
                "min_active_or_attention_pool_sessions": min_active_pool_sessions,
            },
            "background_convergence_metrics": {
                "unleased_turn_count": len(unleased_turn_convergences_ms),
                "p95_convergence_ms": bg_p95,
                "max_convergence_ms": bg_max,
            },
            "gateway_telemetry_summary": gw_summary,
            "actor_read_measurement": actor_measurement,
            "common_ui_checks": common_checks,
        }
        verdict = evaluate_d4_campaign_receipt(receipt)
        if execution_error:
            receipt["execution_error"] = execution_error
            verdict["defects"].append("execution_error:" + execution_error)
            verdict["native_pass"] = False
        receipt["evaluation"] = verdict
        write_private_json(self.home / "m2-d4-browser-receipt.json", receipt)

        campaign_verdict = "passed" if verdict.get("native_pass") else "failed"
        if not verdict.get("native_pass") and paint_summary.get("verdict") == "inconclusive":
            campaign_verdict = "inconclusive"
        load_campaign_receipt = {
            "schema": D4_LOAD_CAMPAIGN_RECEIPT_SCHEMA,
            "approval_sha256": self.approval_sha256,
            "active_session_ids": [item["session_id"] for item in self.active_sessions],
            "browser_client_count": 3,
            "watched_sessions_total": 6,
            "max_provider_streams": int(gw_summary.get("peak_watch_streams", 0)),
            "warmup_seconds": float(receipt["warmup_elapsed_seconds"]),
            "measured_duration_seconds": float(receipt["measurement_elapsed_seconds"]),
            "campaign_verdict": campaign_verdict,
            "detailed_browser_receipt_path": str(self.home / "m2-d4-browser-receipt.json"),
            "defects": verdict.get("defects", []),
        }
        expected_load_path = getattr(self, "expected_load_receipt_path", None) or (
            self.home / "m2-d4-load-campaign-receipt.json"
        )
        write_private_json(expected_load_path, load_campaign_receipt)
        return receipt


def build_runner_from_seam_or_spec(payload, seam_path=None):
    """Builds M2BrowserRunner from either gul.native-m2-d4-pool-seam-input/v1 or explicit spec dict."""
    if payload.get("schema") == D4_POOL_SEAM_INPUT_SCHEMA:
        home = (
            pathlib.Path(seam_path).resolve().parent
            if seam_path
            else pathlib.Path(payload["closed_seed_receipt_path"]).resolve().parent
        )
        approved_req_path = home / "m2-approved-request.json"
        req = json.loads(approved_req_path.read_text(encoding="utf-8")) if approved_req_path.exists() else {}
        origin = payload["gul_origin"]
        gul_port = int(origin.rsplit(":", 1)[-1].split("/")[0])
        emissions_url = payload["loopback_emissions_url"]
        responses_port = int(emissions_url.split("127.0.0.1:", 1)[1].split("/", 1)[0])
        data_dir = pathlib.Path(payload["sqlite_db_path"]).resolve().parent
        run_root = pathlib.Path(req.get("run_root") or home.parent)
        password = payload.get("password") or req.get("password", "")
        h3_sha = payload.get("h3_sha256") or req.get("images", {}).get("h3", {}).get("sha256", "")
        browser_runtime = payload.get("browser_runtime") or req.get("browser_runtime")
        active_sessions = payload.get("active_sessions")
        if (
            not isinstance(active_sessions, list)
            or len(active_sessions) != 10
            or any(
                not isinstance(item, dict)
                or set(item) != {"session_id", "run_id"}
                or not all(isinstance(v, str) and v for v in item.values())
                for item in active_sessions
            )
            or len({item["session_id"] for item in active_sessions}) != 10
            or len({item["run_id"] for item in active_sessions}) != 10
            or {item["session_id"] for item in active_sessions} != set(payload["active_session_ids"])
        ):
            raise ValueError("D4 requires ten actual persisted Gul session/provider Run bindings")
        runner = M2BrowserRunner(
            origin=origin,
            gul_port=gul_port,
            password=password,
            responses_port=responses_port,
            home=home,
            data_dir=data_dir,
            run_root=run_root,
            approval_sha256=payload["approval_sha256"],
            h3_sha256=h3_sha,
            active_sessions=active_sessions,
            browser_runtime=browser_runtime,
            warmup_seconds=payload.get("warmup_seconds", 30),
            measurement_seconds=payload.get("measured_duration_seconds", 600),
        )
        runner.expected_load_receipt_path = pathlib.Path(
            payload.get("expected_load_receipt_path") or (home / "m2-d4-load-campaign-receipt.json")
        )
        return runner

    runner = M2BrowserRunner(
        origin=payload["origin"],
        gul_port=payload["gul_port"],
        password=payload["password"],
        responses_port=payload["responses_port"],
        home=payload["home"],
        data_dir=payload["data_dir"],
        run_root=payload["run_root"],
        approval_sha256=payload["approval_sha256"],
        h3_sha256=payload["h3_sha256"],
        active_sessions=payload["active_sessions"],
        browser_runtime=payload.get("browser_runtime"),
        warmup_seconds=payload.get("warmup_seconds", 30),
        measurement_seconds=payload.get("measurement_seconds", 600),
    )
    if payload.get("expected_load_receipt_path"):
        runner.expected_load_receipt_path = pathlib.Path(payload["expected_load_receipt_path"])
    return runner


def main(argv=None):
    import argparse

    parser = argparse.ArgumentParser(description="Run M2 Case 7 D4 real-browser campaign.")
    parser.add_argument("--spec", help="Path to owner-0600 JSON input spec or pool seam input.")
    parser.add_argument("--seam-input", help="Path to m2-d4-pool-seam-input.json.")
    args = parser.parse_args(argv)

    input_path_str = args.seam_input or args.spec
    if not input_path_str:
        raise SystemExit("either --seam-input or --spec is required")
    spec_path = pathlib.Path(input_path_str)
    spec = json.loads(spec_path.read_text(encoding="utf-8"))
    runner = build_runner_from_seam_or_spec(spec, seam_path=spec_path)
    receipt = runner.run_campaign()
    sys.stdout.write(json.dumps(receipt["evaluation"], sort_keys=True) + "\n")
    sys.exit(0 if receipt["evaluation"].get("native_pass") else 1)


if __name__ == "__main__":
    main()
