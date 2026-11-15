#!/usr/bin/env python3
"""Opt-in M2 native fault/handoff/legacy/load preflight and clock-correlation evaluator.

Default mode is read-only preflight: it validates a closed M2 request and prints
the canonical effect packet (`gul.native-m2-effect-packet/v1`) without starting
any process or mutating any file. Execution requires both `GUL_LIVE_EXECUTE=1`
and `GUL_LIVE_APPROVAL_SHA256=<packet approval_sha256>`.
"""
import hashlib
import json
import os
import pathlib
import plistlib
import pwd
import stat
import sys

sys.dont_write_bytecode = True

HERE = pathlib.Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))
import live as gate_b_live
import m2_provisioning

H3_COMMIT = gate_b_live.H3_COMMIT
H3_SHA = gate_b_live.H3_SHA
CODEX_SHA = gate_b_live.CODEX_SHA
COMPANION_SHA = gate_b_live.COMPANION_SHA
PROFILE = gate_b_live.PROFILE
OBSERVER_PROFILE = gate_b_live.OBSERVER_PROFILE

TASK093_H3_COMMIT = "9c9b9de96624c31b74f77f91d5843c2227c85da5"
TASK093_H3_SHA = "e4a760cbb0bddd198a00ef8541b651a985b0b8c1c615c357c841847ce278c061"

V013_SOURCE_COMMIT = "07dc31331d03aae9ed7c0c862a0cbe8a5184024e"
V013_EXECUTABLE_SHA = "8154564ffaa3014bef235aed6a8cc0da017cdc1501267fa9c85aa927227bc824"
V013_ARCHIVE_SHA = "91fff11625ec546730d7bc18c68c51f5b367a6623700b09661a2b9589ce35bd2"

M2_CASES = [
    "case1_first_write_approval_and_accepted_turn",
    "case2_gateway_loss_mid_submit_and_authoritative_lookup",
    "case3_worker_loss_orphaned_admission_and_permitted_recovery",
    "case4_different_build_handoff_busy_refusal_and_safe_idle_receipts",
    "case5_mixed_workspace_v013_seed_upgrade_and_compatibility",
    "case6_30_turn_500_item_timeline_and_partial_history_fault",
    "case7_saturated_pool_10_active_500_closed_actor_reads_and_d4_seam",
]


def validate_clock_bracket_sample(sample):
    if not isinstance(sample, dict) or set(sample) != {"host_send_ns", "browser_perf_ns", "host_recv_ns"}:
        raise ValueError("clock bracket sample requires exact host_send_ns, browser_perf_ns, host_recv_ns")
    s_ns = sample["host_send_ns"]
    b_ns = sample["browser_perf_ns"]
    r_ns = sample["host_recv_ns"]
    if not all(type(v) is int and v >= 0 for v in (s_ns, b_ns, r_ns)):
        raise ValueError("clock bracket sample timestamps must be non-negative integers")
    if r_ns < s_ns:
        raise ValueError("clock bracket host_recv_ns precedes host_send_ns")
    return {
        "host_send_ns": s_ns,
        "browser_perf_ns": b_ns,
        "host_recv_ns": r_ns,
        "offset_lower_ns": s_ns - b_ns,
        "offset_upper_ns": r_ns - b_ns,
        "rtt_ns": r_ns - s_ns,
    }


def evaluate_clock_bracketed_sample(
    *,
    event_id,
    run_id,
    turn_id,
    loopback_emit_ns,
    public_receive_ns,
    gul_publish_ns,
    paint_perf_ns,
    bracket_samples,
    budget_ms=1000.0,
):
    """Apply the producer clock-correlation agreement (stronger upper bound):
    - Each bracket ping exchange yields offset in [T_host_send - T_browser_perf, T_host_recv - T_browser_perf].
    - Combined offset interval across the bracket window is [min(offset_lower_ns), max(offset_upper_ns)].
    - Stronger Pass: S_to_paint_upper_ms <= budget_ms.
    - Stronger Fail: R_pub_to_paint_lower_ms > budget_ms.
    - Otherwise: inconclusive (evidence-needed).
    """
    if not isinstance(event_id, str) or not event_id or not isinstance(run_id, str) or not run_id:
        raise ValueError("clock-correlated event requires non-empty event_id and run_id")
    if not all(type(v) is int and v >= 0 for v in (loopback_emit_ns, public_receive_ns, gul_publish_ns, paint_perf_ns)):
        raise ValueError("event timestamps must be non-negative integer nanoseconds")
    if not (loopback_emit_ns <= public_receive_ns <= gul_publish_ns):
        raise ValueError("causal ordering violated: expected loopback_emit_ns <= public_receive_ns <= gul_publish_ns")
    if not isinstance(bracket_samples, list) or len(bracket_samples) < 2:
        raise ValueError("at least two pre/post clock-bracket samples are required per measured window")
    validated = [validate_clock_bracket_sample(s) for s in bracket_samples]
    offset_min_ns = min(s["offset_lower_ns"] for s in validated)
    offset_max_ns = max(s["offset_upper_ns"] for s in validated)
    max_rtt_ns = max(s["rtt_ns"] for s in validated)

    paint_host_lower_ns = paint_perf_ns + offset_min_ns
    paint_host_upper_ns = paint_perf_ns + offset_max_ns

    s_to_paint_lower_ms = (paint_host_lower_ns - loopback_emit_ns) / 1_000_000.0
    s_to_paint_upper_ms = (paint_host_upper_ns - loopback_emit_ns) / 1_000_000.0
    r_pub_to_paint_lower_ms = (paint_host_lower_ns - public_receive_ns) / 1_000_000.0
    r_pub_to_paint_upper_ms = (paint_host_upper_ns - public_receive_ns) / 1_000_000.0

    if paint_host_upper_ns < gul_publish_ns:
        raise ValueError("mapped browser paint upper bound precedes gul_publish_ns")
    if paint_host_lower_ns < gul_publish_ns:
        verdict = "inconclusive"
    elif s_to_paint_upper_ms <= budget_ms:
        verdict = "passed"
    elif r_pub_to_paint_lower_ms > budget_ms:
        verdict = "failed"
    else:
        verdict = "inconclusive"

    return {
        "event_id": event_id,
        "run_id": run_id,
        "turn_id": turn_id,
        "loopback_emit_ns": loopback_emit_ns,
        "public_receive_ns": public_receive_ns,
        "gul_publish_ns": gul_publish_ns,
        "paint_perf_ns": paint_perf_ns,
        "offset_min_ns": offset_min_ns,
        "offset_max_ns": offset_max_ns,
        "uncertainty_width_ms": (offset_max_ns - offset_min_ns) / 1_000_000.0,
        "max_bracket_rtt_ms": max_rtt_ns / 1_000_000.0,
        "s_to_paint_lower_ms": round(s_to_paint_lower_ms, 3),
        "s_to_paint_upper_ms": round(s_to_paint_upper_ms, 3),
        "r_pub_to_paint_lower_ms": round(r_pub_to_paint_lower_ms, 3),
        "r_pub_to_paint_upper_ms": round(r_pub_to_paint_upper_ms, 3),
        "budget_ms": budget_ms,
        "verdict": verdict,
    }


def summarize_clock_bracketed_campaign(evaluated_samples):
    if not evaluated_samples:
        raise ValueError("clock-bracketed campaign summary requires at least one evaluated sample")
    verdicts = [s["verdict"] for s in evaluated_samples]
    s_upper = sorted(s["s_to_paint_upper_ms"] for s in evaluated_samples)
    r_lower = sorted(s["r_pub_to_paint_lower_ms"] for s in evaluated_samples)
    p95_index = max(0, int((len(s_upper) * 95 + 99) // 100) - 1)
    if any(v == "failed" for v in verdicts):
        campaign_verdict = "failed"
    elif any(v == "inconclusive" for v in verdicts):
        campaign_verdict = "inconclusive"
    else:
        campaign_verdict = "passed"
    return {
        "sample_count": len(evaluated_samples),
        "passed_count": sum(1 for v in verdicts if v == "passed"),
        "inconclusive_count": sum(1 for v in verdicts if v == "inconclusive"),
        "failed_count": sum(1 for v in verdicts if v == "failed"),
        "p95_s_to_paint_upper_ms": s_upper[p95_index],
        "max_s_to_paint_upper_ms": s_upper[-1],
        "p95_r_pub_to_paint_lower_ms": r_lower[p95_index],
        "max_r_pub_to_paint_lower_ms": r_lower[-1],
        "campaign_verdict": campaign_verdict,
    }


def validate_legacy_seed_spec(legacy, root, images):
    expected_keys = {
        "source_commit",
        "prepared_input_manifest",
        "seed_workspace",
        "seed_home",
        "seed_receipt_path",
        "seed_specs",
        "migration_backup_glob",
    }
    if not isinstance(legacy, dict) or set(legacy) != expected_keys:
        raise ValueError("legacy_seed requires exact v0.1.3 preflight fields without circular preaccepted run IDs")
    if legacy["source_commit"] != V013_SOURCE_COMMIT:
        raise ValueError("legacy_seed source_commit must match published v0.1.3 commit " + V013_SOURCE_COMMIT)

    manifest_path = gate_b_live.private(legacy["prepared_input_manifest"], False)
    manifest = gate_b_live.checked_json(manifest_path)
    if (
        manifest.get("schema") != "gul.native-prepared-input/v1"
        or manifest.get("sha256") != V013_EXECUTABLE_SHA
        or manifest.get("published_version") != "0.1.3"
        or manifest.get("release_source") != V013_SOURCE_COMMIT
        or manifest.get("frozen") != images["legacy_v013"]["path"]
    ):
        raise ValueError("prepared_input_manifest must match gul.native-prepared-input/v1 and frozen v0.1.3 binary")

    seed_ws = gate_b_live.private(legacy["seed_workspace"], True)
    seed_home = gate_b_live.private(legacy["seed_home"], True)
    if seed_ws.parent != root or seed_home.parent != root or seed_ws == seed_home:
        raise ValueError("legacy_seed workspace and home must be distinct private directories under run_root")

    receipt_path = pathlib.Path(legacy["seed_receipt_path"])
    if not receipt_path.is_absolute() or receipt_path.parent != gate_b_live.private(str(receipt_path.parent), True):
        raise ValueError("legacy_seed seed_receipt_path must reside in an owned private directory")
    if receipt_path.parent != seed_home and receipt_path.parent.parent != root:
        raise ValueError("legacy_seed seed_receipt_path must reside under run_root")

    specs = legacy["seed_specs"]
    if not isinstance(specs, list) or len(specs) < 1:
        raise ValueError("legacy_seed requires at least one v0.1.3 seed specification")
    seen_keys = set()
    for entry in specs:
        if "run_id" in entry or "synthetic_records" in entry:
            raise ValueError("preflight seed_specs must not contain pre-populated run_id or synthetic_records")
        req_entry_keys = {
            "label",
            "profile_name",
            "control_mode",
            "execution_lane",
            "required_assurance",
            "purpose",
            "idempotency_key",
            "expected_compatibility",
        }
        if not isinstance(entry, dict) or set(entry) != req_entry_keys:
            raise ValueError("each legacy_seed seed_spec requires exact v0.1.3 CLI seed parameters")
        if (
            not isinstance(entry["label"], str)
            or not entry["label"]
            or entry["profile_name"] != PROFILE
            or entry["control_mode"] != "direct-interactive"
            or entry["execution_lane"] != "dedicated"
            or entry["required_assurance"] != "best-effort-personal-alpha"
            or entry["purpose"] not in {"implementation", "interactive"}
            or not isinstance(entry["idempotency_key"], str)
            or not entry["idempotency_key"]
            or entry["idempotency_key"] in seen_keys
        ):
            raise ValueError("invalid or duplicate v0.1.3 CLI seed parameter in seed_specs")
        seen_keys.add(entry["idempotency_key"])
        if entry["expected_compatibility"] not in {"RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE", "RECORD_COMPATIBILITY_UNSUPPORTED_SCHEMA"}:
            raise ValueError("expected_compatibility must be an explicit public.v2 legacy RecordCompatibility value")
    if legacy["migration_backup_glob"] != ".gul-migration-v12-*.sqlite":
        raise ValueError("legacy_seed migration_backup_glob must be .gul-migration-v12-*.sqlite")
    return manifest_path


def validate_secondary_handoff_spec(handoff, root):
    if not isinstance(handoff, dict) or set(handoff) != {
        "source_commit",
        "home",
        "workspace",
        "gul_rc_admission_widened",
        "boundaries",
    }:
        raise ValueError("secondary_handoff requires exact TASK-093 handoff fields")
    if handoff["source_commit"] != TASK093_H3_COMMIT:
        raise ValueError("secondary_handoff source_commit must match pinned TASK-093 commit " + TASK093_H3_COMMIT)
    if handoff["gul_rc_admission_widened"] is not False:
        raise ValueError("Gul RC or production runtime admission must never be widened to accept TASK-093")
    sec_home = gate_b_live.private(handoff["home"], True)
    sec_ws = gate_b_live.private(handoff["workspace"], True)
    if sec_home.parent != root or sec_ws.parent != root or sec_home == sec_ws:
        raise ValueError("secondary_handoff home and workspace must be distinct private directories under run_root")
    if handoff["boundaries"] != ["busy_refusal_without_duplicate_run", "safe_idle_handoff_and_retained_receipt"]:
        raise ValueError("secondary_handoff boundaries must cover both busy refusal and safe-idle receipt handoff")


def validate_workload_spec(workload):
    expected_keys = {
        "active_sessions",
        "browser_clients",
        "watched_sessions_per_client",
        "provider_stream_cap",
        "synthetic_closed_rows",
        "warmup_seconds",
        "measured_duration_seconds",
        "large_timeline_min_turns",
        "large_timeline_target_items",
        "budgets_ms",
    }
    if not isinstance(workload, dict) or set(workload) != expected_keys:
        raise ValueError("workload requires exact D3/D4 saturated pool and timeline parameters")
    if (
        workload["active_sessions"] != 10
        or workload["browser_clients"] != 3
        or workload["watched_sessions_per_client"] != 2
        or workload["provider_stream_cap"] != 6
        or workload["synthetic_closed_rows"] != 500
        or type(workload["warmup_seconds"]) is not int
        or workload["warmup_seconds"] < 15
        or workload["measured_duration_seconds"] != 600
        or type(workload["large_timeline_min_turns"]) is not int
        or workload["large_timeline_min_turns"] < 30
        or workload["large_timeline_target_items"] != 500
    ):
        raise ValueError("workload parameters violate locked D3/D4 pool, 600s duration, or 30+ turn / 500-item bounds")
    budgets = workload["budgets_ms"]
    expected_budgets = {
        "warm_get_run_p95": 50,
        "warm_profile_p95": 50,
        "warm_aggregate_p95": 100,
        "focused_answer_paint_upper": 1000,
        "focused_approval_paint_upper": 1000,
        "background_status_convergence_max": 10000,
    }
    if budgets != expected_budgets:
        raise ValueError("workload budgets_ms must match exact required-specs D4 latency thresholds")


def validate_pool_workspaces_spec(pool_workspaces, root, reserved_dirs, expected_count=10):
    if not isinstance(pool_workspaces, list) or len(pool_workspaces) != expected_count:
        raise ValueError(f"pool_workspaces requires exactly {expected_count} distinct private workspace roots under run_root")
    resolved = []
    seen = set()
    for raw_ws in pool_workspaces:
        if not isinstance(raw_ws, str) or not raw_ws:
            raise ValueError("pool_workspaces entries must be non-empty path strings")
        ws_path = gate_b_live.private(raw_ws, True)
        if ws_path.parent != root:
            raise ValueError("each pool_workspaces directory must be a direct private child of run_root")
        if ws_path in seen or ws_path in reserved_dirs:
            raise ValueError("each pool_workspaces directory must be unique and distinct from primary, secondary, and legacy directories")
        seen.add(ws_path)
        resolved.append(ws_path)
    return resolved


def validate_distinct_roots(paths):
    """Each declared primary, secondary, legacy and pool root has one owner."""
    paths = [pathlib.Path(path) for path in paths]
    for index, path in enumerate(paths):
        for prior in paths[:index]:
            if path == prior or path.is_relative_to(prior) or prior.is_relative_to(path):
                raise ValueError("M2 private roots must be distinct and must not overlap")


def validate_browser_runtime_spec(browser_runtime):
    required_tools = {"python", "node", "playwright_cli", "chrome"}
    if not isinstance(browser_runtime, dict) or set(browser_runtime) != required_tools:
        raise ValueError("browser_runtime requires exact python, node, playwright_cli, and chrome entries")
    verified = {}
    for name in ("python", "node", "playwright_cli", "chrome"):
        entry = browser_runtime[name]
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
            or len(sha256_hex) != 64
            or any(c not in "0123456789abcdef" for c in sha256_hex)
        ):
            raise ValueError(f"browser_runtime.{name} fields must be non-empty strings with 64-hex sha256")
        path = pathlib.Path(raw_path)
        if not path.is_absolute() or str(path.resolve(strict=True)) != raw_path or not path.is_file():
            raise ValueError(f"browser_runtime.{name}.path must be a canonical physical file path")
        if gate_b_live.digest(path) != sha256_hex:
            raise ValueError(f"browser_runtime.{name} sha256 mismatch")
        verified[name] = {"path": raw_path, "version": version, "sha256": sha256_hex}

    running_py = pathlib.Path(sys.executable).resolve(strict=True)
    running_py_ver = f"{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro}"
    if str(running_py) != verified["python"]["path"] or running_py_ver != verified["python"]["version"]:
        raise ValueError("browser_runtime.python must match the running Python interpreter path and version")

    pw_pkg = pathlib.Path(verified["playwright_cli"]["path"]).parent / "package.json"
    if not pw_pkg.is_file() or json.loads(pw_pkg.read_text(encoding="utf-8")).get("version") != verified["playwright_cli"]["version"]:
        raise ValueError("browser_runtime.playwright_cli.version must match @playwright/cli package.json")

    info_plist = pathlib.Path(verified["chrome"]["path"]).parent.parent / "Info.plist"
    if not info_plist.is_file():
        raise ValueError("Chrome Info.plist not found for browser_runtime.chrome")
    with open(info_plist, "rb") as fp:
        chrome_ver = str(plistlib.load(fp).get("CFBundleShortVersionString") or "")
    if chrome_ver != verified["chrome"]["version"]:
        raise ValueError("browser_runtime.chrome.version must match Chrome Info.plist CFBundleShortVersionString")
    return verified


def preflight_m2(request):
    expected_top_keys = {
        "schema",
        "gul_revision",
        "run_root",
        "home",
        "tmpdir",
        "codex_home",
        "observer_codex_home",
        "account_environment",
        "data",
        "workspace",
        "pool_workspaces",
        "operator_file",
        "policy_file",
        "provisioning_file",
        "qualified_profile_server_key",
        "isolated_profile_server_keys",
        "images",
        "ports",
        "secondary_handoff",
        "legacy_seed",
        "workload",
        "browser_runtime",
    }
    if not isinstance(request, dict) or request.get("schema") != "gul.native-m2-request/v1" or set(request) != expected_top_keys:
        raise ValueError("closed gul.native-m2-request/v1 fields required")

    isolated_keys = request["isolated_profile_server_keys"]
    if (not isinstance(isolated_keys, dict) or set(isolated_keys) != {"secondary", "legacy"}
            or any(not isinstance(keys, dict) or set(keys) != {"primary", "observer"}
                   or any(not isinstance(key, str) or len(key) != 64
                          or any(c not in "0123456789abcdef" for c in key) for key in keys.values())
                   for keys in isolated_keys.values())):
        raise ValueError("isolated_profile_server_keys requires exact secondary/legacy primary/observer qualified keys")

    required_images = {
        "gul",
        "h3",
        "secondary_h3",
        "legacy_v013",
        "codex",
        "companion",
        "driver",
    }
    optional_images = {"legacy_v013_archive"}
    images = request["images"]
    if (
        not isinstance(images, dict)
        or not (required_images <= set(images) <= (required_images | optional_images))
    ):
        raise ValueError("exact M2 binary image set required (gul, h3, secondary_h3, legacy_v013, codex, companion, driver)")
    for name, img in images.items():
        if name == "legacy_v013_archive":
            archive_path = gate_b_live.private(img["path"], False)
            if gate_b_live.digest(archive_path) != img["sha256"] or img["sha256"] != V013_ARCHIVE_SHA:
                raise ValueError("legacy_v013_archive SHA256 must match contract/dependency-lock.json")
            continue
        if not isinstance(img, dict) or set(img) != {"path", "sha256"}:
            raise ValueError(f"image {name} requires exact path and sha256")
        path = pathlib.Path(img["path"])
        if str(path) != img["path"] or not path.is_absolute() or str(path) != str(path.resolve(strict=True)) or not path.is_file():
            raise ValueError(f"image aliases and non-files refused for {name}")
        mode = path.lstat()
        if mode.st_uid != os.getuid() or mode.st_mode & 0o022 or not mode.st_mode & 0o100 or not path.is_relative_to(pathlib.Path("/private/tmp")):
            raise ValueError(f"owned pinned executable under physical /private/tmp required for {name}")
        parent = path.parent
        while parent != pathlib.Path("/private/tmp"):
            mode = parent.lstat()
            if mode.st_uid != os.getuid() or mode.st_mode & 0o022 or not stat.S_ISDIR(mode.st_mode):
                raise ValueError("unsafe borrowed image parent")
            parent = parent.parent
        if gate_b_live.digest(path) != img["sha256"]:
            raise ValueError(f"image digest differs for {name}")

    for name, expected in (
        ("h3", H3_SHA),
        ("secondary_h3", TASK093_H3_SHA),
        ("legacy_v013", V013_EXECUTABLE_SHA),
        ("codex", CODEX_SHA),
        ("companion", COMPANION_SHA),
    ):
        if images[name]["sha256"] != expected:
            raise ValueError(f"fixed native runtime identity differs for {name}")

    base_request = {
        k: request[k]
        for k in (
            "gul_revision",
            "run_root",
            "home",
            "tmpdir",
            "codex_home",
            "observer_codex_home",
            "account_environment",
            "data",
            "workspace",
            "operator_file",
            "policy_file",
            "provisioning_file",
            "qualified_profile_server_key",
            "ports",
        )
    }
    base_request["schema"] = "gul.native-gate-b-request/v4"
    base_request["h3_commit"] = H3_COMMIT
    base_request["cases"] = gate_b_live.CASES
    base_request["images"] = {k: images[k] for k in ("gul", "h3", "codex", "companion", "driver")}
    base_packet = gate_b_live.preflight(base_request)

    root = gate_b_live.private(request["run_root"], True)
    validate_secondary_handoff_spec(request["secondary_handoff"], root)
    manifest_path = validate_legacy_seed_spec(request["legacy_seed"], root, images)
    validate_workload_spec(request["workload"])
    browser_runtime = validate_browser_runtime_spec(request["browser_runtime"])

    declared_roots = [
        gate_b_live.private(request[k], True)
        for k in ("home", "tmpdir", "codex_home", "observer_codex_home", "data", "workspace")
    ] + [
        gate_b_live.private(request["secondary_handoff"]["home"], True),
        gate_b_live.private(request["secondary_handoff"]["workspace"], True),
        gate_b_live.private(request["legacy_seed"]["seed_home"], True),
        gate_b_live.private(request["legacy_seed"]["seed_workspace"], True),
    ]
    validate_distinct_roots(declared_roots)
    reserved_dirs = set(declared_roots)
    pool_workspaces = validate_pool_workspaces_spec(
        request["pool_workspaces"],
        root,
        reserved_dirs,
        expected_count=request["workload"]["active_sessions"],
    )
    validate_distinct_roots(declared_roots + list(pool_workspaces))
    pool_ws_args = []
    for ws in pool_workspaces:
        pool_ws_args.extend(["--workspace-root", str(ws)])
    m2_argv = (
        base_packet["argv"][:8]
        + pool_ws_args
        + base_packet["argv"][8:]
    )

    packet = {
        "schema": "gul.native-m2-effect-packet/v1",
        "request_sha256": hashlib.sha256(gate_b_live.canonical(request)).hexdigest(),
        "base_gate_b_packet_sha256": base_packet["approval_sha256"],
        "images": images,
        "browser_runtime": browser_runtime,
        "gul_revision": request["gul_revision"],
        "h3_commit": H3_COMMIT,
        "secondary_h3_commit": TASK093_H3_COMMIT,
        "legacy_v013_commit": V013_SOURCE_COMMIT,
        "legacy_prepared_input_manifest": str(manifest_path),
        "legacy_prepared_input_manifest_sha256": gate_b_live.digest(manifest_path),
        "provisioning_sha256": base_packet["provisioning_sha256"],
        "policy_sha256": base_packet["policy_sha256"],
        "policy_name": PROFILE,
        "primary_profile": PROFILE,
        "observer_profile": OBSERVER_PROFILE,
        "observer_codex_home": base_packet["observer_codex_home"],
        "observer_configuration_sha256": base_packet["observer_configuration_sha256"],
        "qualified_profile_server_key": request["qualified_profile_server_key"],
        "configuration_sha256": base_packet["configuration_sha256"],
        "operator_carrier_sha256": base_packet["operator_carrier_sha256"],
        "run_root": str(root),
        "pool_workspaces": [str(ws) for ws in pool_workspaces],
        "pool_configuration": m2_provisioning.pool_configuration_for_workload(request["workload"]["active_sessions"]),
        "native_account_environment": base_packet["native_account_environment"],
        "contract_pin": base_packet["contract_pin"],
        "descriptor_sha256": base_packet["descriptor_sha256"],
        "harness_sources": base_packet["harness_sources"],
        "isolated_profile_server_keys": isolated_keys,
        "driver_runtime": base_packet["driver_runtime"],
        "argv": m2_argv,
        "driver_argv": [images["driver"]["path"], "-m2"],
        "environment": base_packet["environment"],
        "ports": request["ports"],
        "secondary_handoff": request["secondary_handoff"],
        "legacy_seed": request["legacy_seed"],
        "workload": request["workload"],
        "cases": M2_CASES,
        "gul_build_variant": "native_gate_b: induced pre-forward/mid-Submit/timeline faults and SQLite actor read meter; normal and release images are inert",
        "fault_seams": {
            "mid_submit_gateway_loss": {
                "method": "RunService.SubmitTurn",
                "trigger": "loopback /v1/responses mid-turn gateway SIGTERM on exact owned fixed-H3 PID/PGID/birth/argv/SHA256",
                "receipt": "HOME/m2-mid-submit-gateway-loss-receipt.json",
                "request_identity": "HOME/m2-mid-submit-pending.json",
                "lookup_evidence": "HOME/m2-mid-submit-lookups.jsonl",
            },
            "worker_loss_orphaned_admission": {
                "trigger": "exact owned run worker SIGTERM after Turn admission with identity verification",
                "receipt": "HOME/m2-worker-loss-receipt.json",
            },
            "partial_history_timeline_fault": {
                "method": "ObservationService.ListRunTimelineItems",
                "spec": "HOME/m2-timeline-fault.json",
                "receipt": "HOME/m2-timeline-fault-receipt.json",
            },
            "closed_history_actor_read_meter": {
                "db": "DATA/gul.sqlite",
                "synthetic_closed_rows": 500,
                "seed_receipt": "HOME/m2-closed-seed-receipt.json",
                "measurement_receipt": "HOME/m2-actor-read-measurement.json",
                "d4_pool_seam_input": "HOME/m2-d4-pool-seam-input.json",
                "d4_load_campaign_receipt": "HOME/m2-d4-load-campaign-receipt.json",
            },
        },
        "effects": base_packet["effects"]
        + [
            "Secondary different-build H3 (9c9b9de96624c31b74f77f91d5843c2227c85da5) busy-boundary refusal and safe-idle handoff to current fixed H3 without widening Gul RC runtime admission",
            "Published v0.1.3 (07dc31331d03aae9ed7c0c862a0cbe8a5184024e) provider-produced seed execution writing OUTPUT seed_receipt_path and mixed-workspace upgrade verification",
            "Bind the declared specialist policy in the isolated secondary workspace and, only after legacy upgrade/read observations, in the legacy workspace for its modern controller carrier",
            "30+ turn / 500-item timeline pagination and a client timeline read fault held through newer Run/Interaction/aggregate progress, then explicitly removed",
            "Verify 13 provisioned workspace IDs and HOME-specific Profile bindings, initialize only missing primary/pool roots, and run 10 active native sessions, 500 synthetic CLOSED Gul-cache rows, and the actual 600s three-browser D4 campaign",
        ],
        "cleanup": base_packet["cleanup"]
        + [
            "Verify exact owned process registry (UID, PID, PGID, birth, full argv, executable SHA256) before every induced fault and teardown signal",
            "Stop secondary TASK-093 gateway and v0.1.3 legacy seed server with 5-sample physical process absence verification",
        ],
        "not_authorized": base_packet["not_authorized"]
        + [
            "widening Gul RC or production runtime admission to accept 9c9b9de96624c31b74f77f91d5843c2227c85da5",
            "synthetic SQLite/JSON pre-accepted legacy run injection in place of real v0.1.3 provider seed",
        ],
    }
    packet["approval_sha256"] = hashlib.sha256(gate_b_live.canonical(packet)).hexdigest()
    return packet


def preflight_functional(request):
    return gate_b_live.preflight(request, functional=True)


def functional_main():
    path = os.environ.get("GUL_FUNCTIONAL_LIVE_REQUEST")
    if not path:
        raise ValueError("GUL_FUNCTIONAL_LIVE_REQUEST must name a private closed functional request")
    request = gate_b_live.checked_json(gate_b_live.private(path, False))
    packet = preflight_functional(request)
    print(json.dumps(packet, sort_keys=True), flush=True)
    if os.environ.get("GUL_LIVE_EXECUTE") != "1":
        return
    if os.environ.get("GUL_LIVE_APPROVAL_SHA256") != packet["approval_sha256"]:
        raise ValueError("operation-time approval must bind this exact functional effect packet")
    from m2_loopback import run_functional_native
    run_functional_native(request, packet)


def main():
    if "--functional" in sys.argv[1:]:
        if sys.argv[1:] != ["--functional"]:
            raise ValueError("functional mode accepts only --functional")
        return functional_main()
    path = os.environ.get("GUL_M2_LIVE_REQUEST")
    if not path:
        raise ValueError("GUL_M2_LIVE_REQUEST must name a private closed M2 request; default mode is read-only preflight")
    request = gate_b_live.checked_json(gate_b_live.private(path, False))
    packet = preflight_m2(request)
    print(json.dumps(packet, sort_keys=True), flush=True)
    if os.environ.get("GUL_LIVE_EXECUTE") != "1":
        return
    if os.environ.get("GUL_LIVE_APPROVAL_SHA256") != packet["approval_sha256"]:
        raise ValueError("operation-time Master approval must bind this exact M2 effect packet")
    from m2_loopback import run_m2_native

    run_m2_native(request, packet)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(
            json.dumps(
                {
                    "schema": "gul.native-m2-preflight-failure/v1",
                    "status": "failed",
                    "reason": str(error),
                    "native_pass": False,
                }
            ),
            file=sys.stderr,
        )
        sys.exit(1)
