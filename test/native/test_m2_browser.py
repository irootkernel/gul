#!/usr/bin/env python3
"""Unit tests for M2 Case 7 D4 real-browser load, focus-handoff, and paint-correlation harness."""
import copy
import hashlib
import json
import os
import pathlib
import plistlib
import stat
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.dont_write_bytecode = True

FIX_DIR = pathlib.Path(__file__).resolve().parent
REPO_ROOT = FIX_DIR.parent.parent
NATIVE_DIR = REPO_ROOT / "test" / "native"

# Load the candidate m2_browser module from FIX_DIR first, with test/native on sys.path for live/m2_live.
if str(FIX_DIR) not in sys.path:
    sys.path.insert(0, str(FIX_DIR))
if str(NATIVE_DIR) not in sys.path:
    sys.path.insert(1, str(NATIVE_DIR))

import m2_browser  # noqa: E402


def _make_runtime_fixture(root_dir):
    """Builds a self-contained read-only browser_runtime inventory fixture under root_dir."""
    root = pathlib.Path(root_dir).resolve(strict=True)
    py_path = pathlib.Path(sys.executable).resolve(strict=True)
    py_ver = f"{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro}"
    py_sha = hashlib.sha256(py_path.read_bytes()).hexdigest()

    node_path = root / "bin" / "node"
    node_path.parent.mkdir(parents=True, exist_ok=True)
    node_path.write_bytes(b"#!/bin/sh\necho v26.7.0\n")
    node_sha = hashlib.sha256(node_path.read_bytes()).hexdigest()

    cli_path = root / "lib" / "playwright-cli.js"
    cli_path.parent.mkdir(parents=True, exist_ok=True)
    cli_path.write_bytes(b"// playwright-cli fixture\n")
    cli_sha = hashlib.sha256(cli_path.read_bytes()).hexdigest()
    (cli_path.parent / "package.json").write_text('{"version":"0.1.1"}', encoding="utf-8")

    chrome_contents = root / "Google Chrome.app" / "Contents"
    chrome_macos = chrome_contents / "MacOS"
    chrome_macos.mkdir(parents=True, exist_ok=True)
    chrome_bin = chrome_macos / "Google Chrome"
    chrome_bin.write_bytes(b"chrome-binary-fixture")
    chrome_sha = hashlib.sha256(chrome_bin.read_bytes()).hexdigest()
    info_plist = chrome_contents / "Info.plist"
    info_plist.write_bytes(plistlib.dumps({"CFBundleShortVersionString": "157.0.8103.38"}))

    return {
        "python": {"path": str(py_path), "version": py_ver, "sha256": py_sha},
        "node": {"path": str(node_path), "version": "v26.7.0", "sha256": node_sha},
        "playwright_cli": {"path": str(cli_path), "version": "0.1.1", "sha256": cli_sha},
        "chrome": {"path": str(chrome_bin), "version": "157.0.8103.38", "sha256": chrome_sha},
    }


def _make_valid_receipt():
    return {
        "schema": m2_browser.D4_RECEIPT_SCHEMA,
        "approval_sha256": "a" * 64,
        "h3_sha256": "b" * 64,
        "browser_clients": 3,
        "watched_session_cap": 6,
        "active_session_count": 10,
        "synthetic_closed_session_count": 500,
        "warmup_elapsed_seconds": 30.2,
        "measurement_elapsed_seconds": 600.4,
        "measurement_start_monotonic_ns": 100_000_000_000,
        "measurement_finish_monotonic_ns": 700_400_000_000,
        "browser_teardown": {
            "closed": True,
            "cli_close_ok": True,
            "error_class": "",
            "physical_absence": True,
            "absence_samples": 5,
            "remaining_pids": [],
            "cleanup_failed": False,
            "auth_state_files_removed": True,
        },
        "foreground_paint_summary": {
            "verdict": "passed",
            "campaign_verdict": "passed",
            "sample_count": 12,
            "answer_sample_count": 8,
            "approval_sample_count": 4,
            "missing_stage_count": 0,
            "p95_s_to_paint_upper_ms": 420.0,
            "max_s_to_paint_upper_ms": 610.0,
        },
        "list_sessions_metrics": {
            "sample_count": 180,
            "p95_ms": 85.0,
            "max_ms": 210.0,
            "error_count": 0,
            "status_429_count": 0,
        },
        "cold_open_metrics": {
            "sample_count": 6,
            "min_ms": 95.4,
            "p95_ms": 640.0,
            "max_ms": 790.0,
        },
        "focus_handoff_metrics": {
            "handoff_cycles": 6,
            "distinct_focused_sessions": 10,
            "max_streaming_sessions_observed": 6,
            "min_active_or_attention_pool_sessions": 10,
        },
        "background_convergence_metrics": {
            "unleased_turn_count": 4,
            "p95_convergence_ms": 3200.0,
            "max_convergence_ms": 4800.0,
        },
        "gateway_telemetry_summary": {
            "schema": "gul.native-m2-d4-telemetry-summary/v1",
            "peak_watch_streams": 6,
            "closed_session_polls": 0,
            "get_run_warm_count": 120,
            "get_run_warm_p95_ms": 14.2,
            "get_profile_warm_count": 20,
            "get_profile_warm_p95_ms": 18.5,
            "get_orchestrated_session_warm_count": 40,
            "get_orchestrated_session_warm_p95_ms": 31.0,
            "unleased_background_attempt_count": 80,
            "unleased_background_attempt_p95_ms": 5100.0,
            "unleased_background_attempt_max_ms": 6200.0,
            "max_outstanding_unleased_ms": 4900.0,
        },
        "profile_probe": {
            "schema": "gul.native-m2-warm-profile-receipt/v1",
            "sample_count": 200,
            "warmup_call_count": 20,
            "warmup_error_count": 0,
            "error_count": 0,
            "p95_ms": 19.0,
        },
        "actor_read_measurement": {
            "schema": "gul.native-m2-actor-read-measurement/v1",
            "coexisting_synthetic_closed_rows": 500,
            "active_native_session_count": 10,
            "all_queries_scoped_by_session_id": True,
            "unscoped_history_scans": 0,
            "queries_per_read": 1.0,
            "rows_per_read": 1.0,
        },
        "common_ui_checks": {
            "desktop_1440x900_ok": True,
            "mobile_390x844_ok": True,
            "storage_clean": True,
            "privacy_copy_clean": True,
        },
    }


class TestM2BrowserD1ThroughD12(unittest.TestCase):
    def test_d1_routes_enums_selectors_csp_and_playwright_config(self):
        """Verifies all RPC routes, enums, UI selectors, CSP compliance, and Playwright launch config."""
        proto_text = (REPO_ROOT / "api/proto/gul/v2/gul.proto").read_text(encoding="utf-8")
        ko_text = (REPO_ROOT / "frontend/src/i18n/ko.ts").read_text(encoding="utf-8")
        read_app_text = (REPO_ROOT / "frontend/src/read-app.tsx").read_text(encoding="utf-8")
        read_op_text = (REPO_ROOT / "frontend/src/read-operator.tsx").read_text(encoding="utf-8")
        read_write_text = (REPO_ROOT / "frontend/src/read-write.tsx").read_text(encoding="utf-8")
        harness_source = pathlib.Path(m2_browser.__file__).read_text(encoding="utf-8")

        # 1. Verify every V2_ROUTES procedure exists in api/proto/gul/v2/gul.proto:
        for key, route in m2_browser.V2_ROUTES.items():
            self.assertTrue(route.startswith("/gul.v2."), f"route {key}={route} must be in gul.v2")
            service_and_rpc = route.removeprefix("/gul.v2.")
            service_name, rpc_name = service_and_rpc.split("/", 1)
            self.assertIn(f"service {service_name}", proto_text)
            self.assertIn(f"rpc {rpc_name}(", proto_text)

        # 2. Verify every V2_ENUMS constant exists in api/proto/gul/v2/gul.proto:
        for key, enum_name in m2_browser.V2_ENUMS.items():
            self.assertIn(enum_name, proto_text, f"enum {key}={enum_name} missing from gul.proto")

        # 3. Verify every Korean label in UI_SELECTORS exists in frontend/src/i18n/ko.ts or frontend/src/read-operator.tsx:
        combined_ui_copy = ko_text + "\n" + read_op_text
        for label_key in (
            "composer_label",
            "save_draft_button",
            "send_button",
            "accept_once_button",
            "command_approval_heading",
            "connected_text",
        ):
            ko_val = m2_browser.UI_SELECTORS[label_key]
            self.assertIn(ko_val, combined_ui_copy, f"Korean UI string {label_key}={ko_val!r} missing from ko.ts/read-operator.tsx")

        # 4. Verify DOM classes and attributes exist in frontend TSX sources:
        combined_tsx = read_app_text + "\n" + read_op_text + "\n" + read_write_text
        for dom_token in (
            "read-app",
            "read-main",
            "read-connection",
            "read-detail",
            "read-timeline",
            "read-message",
            "read-answer",
            "read-approval",
            "data-interaction-id",
        ):
            self.assertIn(dom_token, combined_tsx, f"DOM selector token {dom_token!r} missing from TSX")

        # 5. Verify zero bogus routes, enums, labels, cross-origin browser fetches, or hardcoded user paths:
        forbidden_tokens = (
            "/gul.v2.TurnService/",
            "/gul.v2.InteractionService/",
            "/gul.v1.SessionService/ListSessions",
            "/gul.v1.ConversationService/GetConversation",
            "main.read-shell",
            "section.read-panel",
            "SESSION_STATE_WORKING",
            "SESSION_STATE_WAITING_APPROVAL",
            "SESSION_STATE_WAITING_INPUT",
            "APPROVAL_DECISION_APPROVE_ONCE",
            '"프롬프트"',
            '"보내기"',
            "fetch(\"http://127.0.0.1:",
            "/Users/draccoon",
            "--user-data-dir=",
        )
        for bad in forbidden_tokens:
            self.assertNotIn(bad, harness_source, f"forbidden token {bad!r} still in m2_browser.py")

        # 6. Verify Playwright config uses browser.userDataDir and never passes --user-data-dir in launchOptions.args:
        active = [{"session_id": f"sess-{i}", "run_id": f"run-{i}"} for i in range(10)]
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runtime_cfg = _make_runtime_fixture(tmp)
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:18443",
                gul_port=18443,
                password="test-password-123",
                responses_port=18080,
                home=tmp,
                data_dir=tmp,
                run_root=tmp,
                approval_sha256="a" * 64,
                h3_sha256="b" * 64,
                active_sessions=active,
                browser_runtime=runtime_cfg,
            )
            pw_cfg = runner.build_playwright_cli_config("pin123")
            self.assertEqual(pw_cfg["browser"]["userDataDir"], str(runner.user_data_dir))
            self.assertFalse(pw_cfg["browser"]["isolated"])
            launch_args = pw_cfg["browser"]["launchOptions"]["args"]
            self.assertEqual(launch_args, ["--ignore-certificate-errors-spki-list=pin123"])
            self.assertFalse(any(a.startswith("--user-data-dir") for a in launch_args))

    def test_pending_permission_settlement_preserves_requested_grants(self):
        active = [{"session_id": f"sess-{i}", "run_id": f"run-{i}"} for i in range(10)]
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:18443", gul_port=18443,
                password="test-password-123", responses_port=18080,
                home=tmp, data_dir=tmp, run_root=tmp,
                approval_sha256="a" * 64, h3_sha256="b" * 64,
                active_sessions=active, browser_runtime=_make_runtime_fixture(tmp),
            )
            with mock.patch.object(m2_browser, "login_and_write_storage_state"), \
                    mock.patch.object(runner, "_measure_single_cold_open", return_value=1), \
                    mock.patch.object(runner, "_run_js") as run_js:
                runner._init_three_browser_clients("fixture-pin")
            setup = run_js.call_args_list[0].args[0]
            # Execute the actual generated helper, rather than matching its source text.
            script = """
import assert from "node:assert/strict";
const page = {context: () => ({browser: () => ({newContext: async () => ({})})})};
await (""" + setup + """)(page);
const original = {attemptId: "attempt", clientAttemptId: "original-key", sessionId: "sess-0", status: "ATTEMPT_STATUS_UNKNOWN", replayAllowed: true};
const requests = [];
const statusTab = {
  waitForTimeout: async () => {},
  evaluate: async (_fn, arg) => {
    requests.push(arg);
    return {attempt: requests.length === 1 ? original : {...original, status: "ATTEMPT_STATUS_ACCEPTED", acceptedTurnId: "original-turn"}};
  },
};
const checked = await page.__m2D4.settleUnknownSubmit(statusTab, "fixture-csrf", "sess-0", {attempt: original});
assert.equal(checked.attempt.acceptedTurnId, "original-turn");
assert.equal(requests.length, 2);
for (const q of requests) {
  assert.equal(q.path, "/gul.v2.SessionService/ResolveUnknownSubmit");
  assert.deepEqual(q.bodyObj, {sessionId: "sess-0", attemptId: "attempt", action: "SUBMIT_RECOVERY_ACTION_CHECK_STATUS"});
}
statusTab.evaluate = async () => ({attempt: {...original, attemptId: "another", status: "ATTEMPT_STATUS_ACCEPTED", acceptedTurnId: "turn"}});
await assert.rejects(page.__m2D4.settleUnknownSubmit(statusTab, "fixture-csrf", "sess-0", {attempt: original}), /changed the original/);
const now = Date.now;
let clock = 0;
Date.now = () => clock += 31000;
await assert.rejects(page.__m2D4.settleUnknownSubmit(statusTab, "fixture-csrf", "sess-0", {attempt: original}), /no replay issued/);
Date.now = now;
const readRequests = [];
const readTab = {waitForTimeout: async () => {}, evaluate: async (_fn, arg) => {
  readRequests.push(arg);
  if (arg.path.endsWith("/GetSession")) return {openSubmit: original};
  if (arg.path.endsWith("/ResolveUnknownSubmit")) return {attempt: {...original, status: 3, acceptedTurnId: "new-turn"}};
  if (arg.path.endsWith("/ListConversation")) return {items: [
    {kind: "CONVERSATION_KIND_USER", text: "expected prompt", turnId: "old-turn"},
    {kind: "CONVERSATION_KIND_USER", text: "expected prompt", turnId: "new-turn"},
  ]};
  throw new Error("unexpected UI read route");
}};
assert.equal(await page.__m2D4.readUiSubmitTurn(readTab, "fixture-csrf", "sess-0", "expected prompt", ["old-turn"]), "new-turn");
assert.equal(readRequests.filter(q => q.path.endsWith("/ResolveUnknownSubmit")).length, 1);
const interactionRequests = [];
const interactionTab = {waitForTimeout: async () => {}, evaluate: async (_fn, arg) => {
  interactionRequests.push(arg);
  if (arg.path.endsWith("/ListInteractions")) return {attempts: [
    {attemptId: "old", interactionId: "card", status: 3},
    {attemptId: "new", interactionId: "card", status: 2},
  ]};
  return {attempt: {attemptId: "new", interactionId: "card", status: 3}};
}};
assert.equal((await page.__m2D4.readUiInteractionAttempt(interactionTab, "fixture-csrf", "sess-0", "card", ["old"])).attemptId, "new");
assert.deepEqual(interactionRequests[1].bodyObj, {sessionId: "sess-0", attemptId: "new", action: "INTERACTION_RECOVERY_ACTION_CHECK_STATUS"});
const submissionCalls = [];
const submissionTab = {waitForTimeout: async () => {}, evaluate: async (_fn, arg) => {
  if (!arg) return "fixture-client-key";
  submissionCalls.push(arg);
  if (arg.path.endsWith("/GetDraft")) return {revision: "1"};
  if (arg.path.endsWith("/SaveDraft")) return {revision: "2"};
  if (arg.path.endsWith("/GetSession")) return {sendEligible: true};
  if (arg.path.endsWith("/Submit")) return {attempt: {status: "ATTEMPT_STATUS_ACCEPTED"}};
  throw new Error("unexpected submission route");
}};
await page.__m2D4.submitPromptViaApi(submissionTab, "fixture-csrf", "sess-0", "fixture prompt", "fixture");
assert.deepEqual(submissionCalls.map(q => q.path.split("/").pop()), ["GetDraft", "SaveDraft", "GetSession", "Submit"]);
submissionCalls.length = 0;
clock = 0;
Date.now = () => clock += 21000;
await assert.rejects(page.__m2D4.submitPromptViaApi(submissionTab, "fixture-csrf", "sess-0", "fixture prompt", "fixture"), /no Submit issued/);
Date.now = now;
assert.deepEqual(submissionCalls.map(q => q.path.split("/").pop()), ["GetDraft", "SaveDraft"]);
const lostCalls = [];
let submitLost = false;
let retainedSession = "sess-0";
const pending = {attemptId: "retained-attempt", clientAttemptId: "lost-client-key", sessionId: "sess-0", status: 1};
const lostTab = {waitForTimeout: async () => {}, evaluate: async (_fn, arg) => {
  if (!arg) return "client-key";
  lostCalls.push(arg);
  if (arg.path.endsWith("/GetDraft")) return {revision: "1"};
  if (arg.path.endsWith("/SaveDraft")) return {revision: "2"};
  if (arg.path.endsWith("/GetSession")) return {sendEligible: true, submitAttempts: submitLost ? [{...pending, sessionId: retainedSession}] : []};
  if (arg.path.endsWith("/Submit")) { submitLost = true; throw new Error("HTTP 503 or lost Submit response"); }
  if (arg.path.endsWith("/ResolveUnknownSubmit")) return {attempt: {...pending, status: 3, acceptedTurnId: "retained-turn"}};
  throw new Error("unexpected lost-response route");
}};
const recovered = await page.__m2D4.submitPromptViaApi(lostTab, "fixture-csrf", "sess-0", "fixture prompt", "lost");
assert.equal(recovered.attempt.acceptedTurnId, "retained-turn");
assert.equal(lostCalls.filter(q => q.path.endsWith("/Submit")).length, 1);
const recoveryCalls = lostCalls.filter(q => q.path.endsWith("/ResolveUnknownSubmit"));
assert.equal(recoveryCalls.length, 1);
assert.deepEqual(recoveryCalls[0].bodyObj, {sessionId: "sess-0", attemptId: "retained-attempt", action: "SUBMIT_RECOVERY_ACTION_CHECK_STATUS"});
for (const mismatch of ["other-session", ""]) {
  lostCalls.length = 0; submitLost = false; retainedSession = mismatch;
  await assert.rejects(page.__m2D4.submitPromptViaApi(lostTab, "fixture-csrf", "sess-0", "fixture prompt", "lost"), /HTTP 503 or lost Submit/);
  assert.equal(lostCalls.filter(q => q.path.endsWith("/Submit")).length, 1);
  assert.equal(lostCalls.filter(q => q.path.endsWith("/ResolveUnknownSubmit")).length, 0);
}
for (const requested of [["permission-network", "permission-workspace"], undefined]) {
  let answer;
  const tab = {
    waitForTimeout: async () => {},
    evaluate: async (_fn, arg) => {
      if (!arg) return "fixture-attempt";
      if (arg.path.endsWith("/ListInteractions")) return {cards: [{interactionId: "card"}]};
      if (arg.path.endsWith("/GetInteraction")) return {card: {
        interactionId: "card", state: 1, interactionRevision: "23", runRevision: "23",
        threadGeneration: "2", turnRef: "turn",
        ...(requested ? {permission: {requestedPermissions: requested}} : {}),
      }};
      if (arg.path.endsWith("/ResolveInteraction")) {
        answer = arg.bodyObj;
        return {attempt: {status: "ATTEMPT_STATUS_ACCEPTED"}};
      }
      if (arg.path.endsWith("/GetSession")) return {sendEligible: true, session: {pendingApprovals: 0}};
      throw new Error("unexpected route: " + arg.path);
    },
  };
  await page.__m2D4.settlePendingApprovalIfAny(tab, "fixture-csrf", "sess-0");
  assert.deepEqual(answer.grantedPermissions, requested || []);
  assert.equal(answer.decision, "INTERACTION_DECISION_ACCEPT_ONCE");
  assert.equal(answer.interactionRevision, "23");
}
"""
            subprocess.run(
                ["node", "--input-type=module"], input=script,
                text=True, capture_output=True, check=True, timeout=10,
            )

    def test_approval_ui_selects_target_permissions_and_rejects_failed_attempt(self):
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:18443", gul_port=18443,
                password="test-password-123", responses_port=18080,
                home=tmp, data_dir=tmp, run_root=tmp,
                approval_sha256="a"*64, h3_sha256="b"*64,
                active_sessions=[{"session_id":f"sess-{i}", "run_id":f"run-{i}"} for i in range(10)],
                browser_runtime=_make_runtime_fixture(tmp))
            responses = [
                {"knownInteractionIds": [], "knownTurnIds": [], "submittedPromptText": "GUL_GATE_B_WRITE fixture M2_POOL_WORKSPACE_INDEX=0"},
                {"session_id": "sess-0", "turn_id": "turn", "approval_paint_observation": {"interaction_id": "card", "token": "token"}},
                {"answer_paint_observation": {"token": "token"}},
            ]
            with mock.patch.object(m2_browser, "fetch_loopback_emissions_snapshot", return_value={"emissions": {}}), \
                    mock.patch.object(runner, "_capture_clock_bracket", return_value={}), \
                    mock.patch.object(runner, "_run_js", side_effect=responses) as run_js:
                runner._execute_foreground_approval_turn(0, 0, "GUL_GATE_B_WRITE fixture")
            prep = run_js.call_args_list[0].args[0]
            approval_pattern = prep.split("const m = txt.match(", 1)[1].split(");", 1)[0]
            observer_source = prep.split("await tab.evaluate(({ knownIids, knownToks }) => {", 1)[1].split("}, { knownIids:", 1)[0]
            observer_source = "({ knownIids, knownToks }) => {" + observer_source + "}"
            submit_step = run_js.call_args_list[1].args[0]
            step = run_js.call_args_list[2].args[0]
            sources = json.dumps([call.args[0] for call in run_js.call_args_list])
            script = """
import assert from "node:assert/strict";
for (const source of """ + sources + """) new Function("return (" + source + ")")();
assert.match("Bounded isolated M2 workspace write m2-once-0123456789abcdef.txt", """ + approval_pattern + """);
let callback, observerOptions;
const button = {textContent: "이번만 승인", disabled: true};
const element = {
  getAttribute: () => "new-card", getBoundingClientRect: () => ({height: 100}),
  textContent: "Bounded isolated M2 workspace write m2-once-0123456789abcdef.txt",
  querySelectorAll: () => [button],
};
globalThis.document = {body: {}, querySelectorAll: () => [element]};
globalThis.window = {};
globalThis.MutationObserver = class {
  constructor(fn) {callback = fn;}
  observe(_target, options) {observerOptions = options;}
  disconnect() {}
};
globalThis.requestAnimationFrame = fn => queueMicrotask(fn);
const observeApproval = """ + observer_source + """;
observeApproval({knownIids: [], knownToks: []});
button.disabled = false;
if (observerOptions.attributes && (!observerOptions.attributeFilter || observerOptions.attributeFilter.includes("disabled"))) {
  callback([{type: "attributes", attributeName: "disabled"}]);
}
const observation = await Promise.race([
  window.__m2PaintPromise,
  new Promise((_, reject) => setTimeout(() => reject(new Error("disabled-to-enabled transition was missed")), 25)),
]);
assert.equal(observation.token, "0123456789abcdef");
let binaryReads = 0;
const binaryResponse = {status: () => 200, json: async () => {binaryReads++; throw new Error("binary protobuf response");}};
const submitTab = {
  waitForResponse: async () => binaryResponse,
  getByRole: () => ({click: async () => {}}),
  evaluate: async (_fn, arg) => arg ? undefined : {interaction_id: "card", token: "token"},
};
const submitPage = {__m2D4: {
  clients: [{pages: [{sessionId: "sess-0", page: submitTab}], csrfToken: "fixture-csrf"}],
  apiCall: async () => ({}),
  readUiSubmitTurn: async (_tab, _csrf, session, prompt, known) => {
    assert.equal(session, "sess-0");
    assert.equal(prompt, "GUL_GATE_B_WRITE fixture M2_POOL_WORKSPACE_INDEX=0");
    assert.deepEqual(known, []);
    return "original-accepted-turn";
  },
}};
assert.equal((await (""" + submit_step + """)(submitPage)).turn_id, "original-accepted-turn");
for (const accepted of [true, false]) {
  const events = [];
  const card = {getByRole: (role) => role === "checkbox"
    ? {all: async () => [0, 1].map(i => ({check: async () => events.push("check" + i)}))}
    : {click: async () => events.push("click")}};
  const tab = {
    locator: selector => {
      assert.equal(selector, 'article.read-approval[data-interaction-id="card"]');
      return card;
    },
    waitForResponse: async () => binaryResponse,
    evaluate: async () => {events.push("paint"); return {token: "token"};},
  };
  const page = {__m2D4: {
    clients: [{pages: [{sessionId: "sess-0", page: tab}], csrfToken: "fixture-csrf"}],
    apiCall: async () => ({attempts: []}),
    readUiInteractionAttempt: async () => {if (!accepted) throw new Error("approval UI did not accept");},
    ensureSessionActiveInBackground: async () => events.push("rearm"),
  }};
  const execute = """ + step + """;
  if (accepted) {
    await execute(page);
    assert.deepEqual(events, ["check0", "check1", "click", "paint", "rearm"]);
  } else {
    await assert.rejects(execute(page), /did not accept/);
    assert.deepEqual(events, ["check0", "check1", "click"]);
  }
}
assert.equal(binaryReads, 0);
"""
            completed = subprocess.run(
                ["node", "--input-type=module"], input=script,
                text=True, capture_output=True, timeout=10)
            self.assertEqual(completed.returncode, 0, completed.stderr)

    def test_d2_cold_open_measured_on_single_host_monotonic_clock(self):
        """Verifies _measure_single_cold_open uses host time.monotonic_ns() and rejects non-positive latencies."""
        active = [{"session_id": f"sess-{i}", "run_id": f"run-{i}"} for i in range(10)]
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runtime_cfg = _make_runtime_fixture(tmp)
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:18443",
                gul_port=18443,
                password="test-password-123",
                responses_port=18080,
                home=tmp,
                data_dir=tmp,
                run_root=tmp,
                approval_sha256="a" * 64,
                h3_sha256="b" * 64,
                active_sessions=active,
                browser_runtime=runtime_cfg,
                warmup_seconds=30,
                measurement_seconds=600,
            )
            with (
                mock.patch.object(runner, "_run_js", return_value={"ok": True, "sessionId": "sess-0"}) as run_js_mock,
                mock.patch("m2_browser.time.monotonic_ns", side_effect=[1_000_000_000, 1_245_600_000]),
            ):
                ms = runner._measure_single_cold_open(0, 0, "sess-0")
                self.assertAlmostEqual(ms, 245.6, places=2)
                js_arg = run_js_mock.call_args[0][0]
                self.assertIn("section.read-detail", js_arg)
                self.assertIn("지시사항 초안", js_arg)
                self.assertIn("requestAnimationFrame", js_arg)

            # The actual sampler must feed the strict evaluator without derived fields.
            raw = {"host_send_ns": 1_000_000_000, "browser_perf_ns": 500_000_000, "host_recv_ns": 1_002_000_000}
            with mock.patch.object(runner, "_run_js", return_value=raw):
                sampled = runner._capture_clock_bracket(0, 0)
            self.assertEqual(m2_browser.m2_live.validate_clock_bracket_sample(sampled)["rtt_ns"], 2_000_000)

            # Non-positive clock delta must fail closed:
            with (
                mock.patch.object(runner, "_run_js", return_value={"ok": True, "sessionId": "sess-0"}),
                mock.patch("m2_browser.time.monotonic_ns", side_effect=[2_000_000_000, 2_000_000_000]),
            ):
                with self.assertRaisesRegex(RuntimeError, "non-positive cold open sample"):
                    runner._measure_single_cold_open(0, 0, "sess-0")

        # Evaluator rejects cold_open min_ms <= 0:
        bad_receipt = _make_valid_receipt()
        bad_receipt["cold_open_metrics"]["min_ms"] = 0.0
        res = m2_browser.evaluate_d4_campaign_receipt(bad_receipt)
        self.assertFalse(res["native_pass"])
        self.assertTrue(any("invalid_non_positive_cold_open_sample" in d for d in res["defects"]))

    def test_d3_and_d6_causal_clock_stages_exact_correlation_and_paint_order(self):
        """Verifies exact S -> R_pub -> G_commit -> T_paint matching, stage-specific S, NEW interaction_id, and causal ordering."""
        tok = "0123456789abcdef"
        brackets = [
            {"host_send_ns": 1_000_000_000, "browser_perf_ns": 500_000_000, "host_recv_ns": 1_002_000_000},
            {"host_send_ns": 1_200_000_000, "browser_perf_ns": 700_000_000, "host_recv_ns": 1_202_000_000},
        ]
        # Offset interval is [500_000_000, 502_000_000].
        emissions = {
            f"{tok}:approval": {"token": tok, "loopback_emit_ns": 1_010_000_000},
            f"{tok}:answer": {"token": tok, "loopback_emit_ns": 1_100_000_000},
            tok: {"token": tok, "loopback_emit_ns": 999_999_999_000},
        }
        gw_events = [
            {
                "kind": "pending_interaction_observed",
                "run_id": "run-1",
                "turn_id": "turn-1",
                "interaction_id": "provider-inter-1",
                "public_receive_ns": 1_020_000_000,
                "gateway_complete_ns": 1_022_000_000,
            },
            {
                "kind": "timeline_item_observed",
                "run_id": "run-1",
                "turn_id": "turn-1",
                "token": tok,
                "public_receive_ns": 1_110_000_000,
                "gateway_complete_ns": 1_112_000_000,
            },
        ]
        st_commits = [
            {
                "session_id": "sess-1",
                "history_only": False,
                "pending_approvals": 1,
                "interaction_ids": ["provider-inter-1"],
                "interaction_references": {"inter-new-1": "provider-inter-1"},
                "turn_ids": ["turn-1"],
                "tokens": [],
                "gul_commit_ns": 1_030_000_000,
            },
            {
                "session_id": "sess-1",
                "history_only": True,
                "pending_approvals": 0,
                "interaction_ids": [],
                "turn_ids": ["turn-1"],
                "tokens": [tok],
                "gul_commit_ns": 1_120_000_000,
            },
        ]

        # 1. Valid approval paint correlation (uses S_approval = 1_010_000_000 and inter-new-1):
        ap_eval = m2_browser.link_causal_clock_stages(
            event_id="ev-ap-1",
            kind="approval",
            token=tok,
            session_id="sess-1",
            run_id="run-1",
            turn_id="turn-1",
            interaction_id="inter-new-1",
            known_interaction_ids=["inter-old-0"],
            emissions_snapshot=emissions,
            gateway_events=gw_events,
            storage_commits=st_commits,
            paint_observation={
                "kind": "approval",
                "interaction_id": "inter-new-1",
                "token": tok,
                "browser_paint_perf_ns": 550_000_000,  # host [1_050_000_000, 1_052_000_000] >= 1_030_000_000
                "raf_depth": 2,
            },
            clock_brackets=brackets,
            bound_ms=1000.0,
        )
        self.assertEqual(ap_eval["verdict"], "passed")
        self.assertTrue(ap_eval["causal_order_proven"])
        self.assertEqual(ap_eval["loopback_emit_ns"], 1_010_000_000)
        self.assertEqual(ap_eval["public_receive_ns"], 1_022_000_000)

        # A later exact watch binds an earlier RPC without moving its receive time.
        race = copy.deepcopy(gw_events)
        del race[0]["turn_id"]
        watch = {"kind": "watch_event_received", "run_id": "run-1", "turn_id": "turn-1",
                 "interaction_id": "provider-inter-1", "public_receive_ns": 1_040_000_000}
        race.append(watch)
        args = dict(event_id="race", kind="approval", token=tok, session_id="sess-1", run_id="run-1",
                    turn_id="turn-1", interaction_id="inter-new-1", emissions_snapshot=emissions,
                    storage_commits=st_commits, clock_brackets=brackets,
                    paint_observation={"token": tok, "interaction_id": "inter-new-1",
                                       "browser_paint_perf_ns": 550_000_000, "raf_depth": 2})
        joined = m2_browser.link_causal_clock_stages(gateway_events=race, **args)
        self.assertEqual(joined["public_receive_ns"], 1_022_000_000)
        self.assertEqual(joined["verdict"], "passed")
        self.assertNotIn("turn_id", race[0])
        for conflicting in ([{**watch, "turn_id": "other-turn"}], [watch, {**watch, "turn_id": "other-turn"}]):
            with self.assertRaisesRegex(ValueError, "missing exact gateway"):
                m2_browser.link_causal_clock_stages(gateway_events=race[:2] + conflicting, **args)
        self.assertEqual(ap_eval["gul_commit_ns"], 1_030_000_000)

        # 2. Missing stage-specific key must NOT fall back to generic emissions[tok]:
        with self.assertRaisesRegex(ValueError, "missing stage-specific loopback emission S"):
            m2_browser.link_causal_clock_stages(
                event_id="ev-no-stage-fallback",
                kind="approval",
                token=tok,
                session_id="sess-1",
                run_id="run-1",
                turn_id="turn-1",
                interaction_id="inter-new-1",
                known_interaction_ids=[],
                emissions_snapshot={tok: {"token": tok, "loopback_emit_ns": 1_010_000_000}},
                gateway_events=gw_events,
                storage_commits=st_commits,
                paint_observation={
                    "kind": "approval",
                    "interaction_id": "inter-new-1",
                    "token": tok,
                    "browser_paint_perf_ns": 550_000_000,
                    "raf_depth": 2,
                },
                clock_brackets=brackets,
            )

        # 3. Approval storage commit missing the exact NEW interaction_id must NOT match:
        with self.assertRaisesRegex(ValueError, "missing SQLite commit timestamp G_commit"):
            m2_browser.link_causal_clock_stages(
                event_id="ev-ap-wrong-commit-id",
                kind="approval",
                token=tok,
                session_id="sess-1",
                run_id="run-1",
                turn_id="turn-1",
                interaction_id="inter-new-1",
                known_interaction_ids=[],
                emissions_snapshot=emissions,
                gateway_events=gw_events,
                storage_commits=[
                    {
                        "session_id": "sess-1",
                        "history_only": False,
                        "pending_approvals": 1,
                        "interaction_ids": ["inter-other-999"],
                        "interaction_references": {"inter-new-1": "provider-inter-1"},
                        "turn_ids": ["turn-1"],
                        "tokens": [tok],
                        "gul_commit_ns": 1_030_000_000,
                    }
                ],
                paint_observation={
                    "kind": "approval",
                    "interaction_id": "inter-new-1",
                    "token": tok,
                    "browser_paint_perf_ns": 550_000_000,
                    "raf_depth": 2,
                },
                clock_brackets=brackets,
            )

        # 4. Stale/preexisting interaction_id in known_interaction_ids must fail closed:
        with self.assertRaisesRegex(ValueError, "preexisting stale interaction_id"):
            m2_browser.link_causal_clock_stages(
                event_id="ev-ap-stale",
                kind="approval",
                token=tok,
                session_id="sess-1",
                run_id="run-1",
                turn_id="turn-1",
                interaction_id="inter-new-1",
                known_interaction_ids=["inter-new-1"],
                emissions_snapshot=emissions,
                gateway_events=gw_events,
                storage_commits=st_commits,
                paint_observation={
                    "kind": "approval",
                    "interaction_id": "inter-new-1",
                    "token": tok,
                    "browser_paint_perf_ns": 550_000_000,
                    "raf_depth": 2,
                },
                clock_brackets=brackets,
            )

        # 5. Unrelated watch_event_received on same run_id must NOT match (zero run_id fallback):
        with self.assertRaisesRegex(ValueError, "missing exact gateway public_receive_ns event"):
            m2_browser.link_causal_clock_stages(
                event_id="ev-ans-missing",
                kind="answer",
                token=tok,
                session_id="sess-1",
                run_id="run-1",
                turn_id="turn-1",
                emissions_snapshot=emissions,
                gateway_events=[
                    {
                        "kind": "watch_event_received",
                        "run_id": "run-1",
                        "public_receive_ns": 1_105_000_000,
                    }
                ],
                storage_commits=st_commits,
                paint_observation={
                    "kind": "answer",
                    "token": tok,
                    "browser_paint_perf_ns": 650_000_000,
                    "raf_depth": 2,
                },
                clock_brackets=brackets,
            )

        # 6. Overlapping bracket interval where paint_host_lower_ns < gul_commit_ns <= paint_host_upper_ns
        # must be marked inconclusive (causal_order_proven=False), never a false pass:
        overlap_eval = m2_browser.link_causal_clock_stages(
            event_id="ev-ans-overlap",
            kind="answer",
            token=tok,
            session_id="sess-1",
            run_id="run-1",
            turn_id="turn-1",
            emissions_snapshot=emissions,
            gateway_events=gw_events,
            storage_commits=st_commits,
            paint_observation={
                "kind": "answer",
                "token": tok,
                "browser_paint_perf_ns": 619_000_000,  # host [1_119_000_000, 1_121_000_000] overlaps 1_120_000_000
                "raf_depth": 2,
            },
            clock_brackets=brackets,
        )
        self.assertEqual(overlap_eval["verdict"], "inconclusive")
        self.assertFalse(overlap_eval["causal_order_proven"])

        # 7. Browser paint upper bound preceding gul_commit_ns must fail closed (D-6 / C-F13):
        with self.assertRaisesRegex(ValueError, "mapped browser paint upper bound.*precedes gul_"):
            m2_browser.link_causal_clock_stages(
                event_id="ev-ans-causal-violation",
                kind="answer",
                token=tok,
                session_id="sess-1",
                run_id="run-1",
                turn_id="turn-1",
                emissions_snapshot=emissions,
                gateway_events=gw_events,
                storage_commits=st_commits,
                paint_observation={
                    "kind": "answer",
                    "token": tok,
                    "browser_paint_perf_ns": 615_000_000,  # upper host = 1_117_000_000 < gul_commit_ns 1_120_000_000
                    "raf_depth": 2,
                },
                clock_brackets=brackets,
            )

    def test_d4_and_d5_pool_activity_and_never_polled_background_session_predicates(self):
        """Verifies all 10 pool sessions must be active/attention and outstanding unleased age > 10s fails."""
        valid = _make_valid_receipt()
        res_ok = m2_browser.evaluate_d4_campaign_receipt(valid)
        self.assertTrue(res_ok["native_pass"], f"expected valid receipt to pass, got {res_ok}")

        # D-4: If only 6 focused sessions are counted and 4 unleased sessions are IDLE, fail:
        idle_pool = copy.deepcopy(valid)
        idle_pool["focus_handoff_metrics"]["min_active_or_attention_pool_sessions"] = 6
        res_idle = m2_browser.evaluate_d4_campaign_receipt(idle_pool)
        self.assertFalse(res_idle["native_pass"])
        self.assertIn("pool_sessions_not_all_active_or_attention:6", res_idle["defects"])

        # D-5: If one unleased session is never polled so max_outstanding_unleased_ms > 10000ms, fail:
        stalled_unleased = copy.deepcopy(valid)
        stalled_unleased["gateway_telemetry_summary"]["max_outstanding_unleased_ms"] = 14500.0
        res_stalled = m2_browser.evaluate_d4_campaign_receipt(stalled_unleased)
        self.assertFalse(res_stalled["native_pass"])
        self.assertTrue(
            any("unleased_background_poll_interval_exceeds_10000ms" in d for d in res_stalled["defects"])
        )

    def test_d7_verify_browser_runtime_environment_explicit_contract(self):
        """Verifies explicit browser_runtime contract checking without hardcoded paths or PATH fallbacks."""
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runtime_cfg = _make_runtime_fixture(tmp)
            info = m2_browser.verify_browser_runtime_environment(runtime_cfg)
            self.assertEqual(info, runtime_cfg)
            self.assertEqual(info["chrome"]["version"], "157.0.8103.38")

            # Missing browser_runtime must fail closed (no PATH fallback):
            with self.assertRaisesRegex(ValueError, "browser_runtime requires exact"):
                m2_browser.verify_browser_runtime_environment(None)

            # Digest mismatch must fail closed:
            bad_cfg = copy.deepcopy(runtime_cfg)
            bad_cfg["chrome"]["sha256"] = "0" * 64
            with self.assertRaisesRegex(ValueError, "browser_runtime.chrome digest mismatch"):
                m2_browser.verify_browser_runtime_environment(bad_cfg)

    def test_d8_owned_browser_absence_is_read_only_with_zero_signals(self):
        """Verifies 5-sample read-only physical absence census sends ZERO signals even when a process lingers."""
        uid = os.getuid()
        user_data_dir = "/private/tmp/gul-m2-test/d4-browser/chrome-user-data"
        browser_dir = "/private/tmp/gul-m2-test/d4-browser"
        session_marker = "-s=m2d4_18443_999"
        baseline = {1111: "Mon Nov 10 03:00:00 2026"}

        row_preexisting = {
            "uid": uid,
            "pid": 1111,
            "pgid": 1111,
            "birth": "Mon Nov 10 03:00:00 2026",
            "command": f"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome --user-data-dir={user_data_dir}",
        }
        row_foreign_chrome = {
            "uid": uid,
            "pid": 2222,
            "pgid": 2222,
            "birth": "Mon Nov 10 03:10:00 2026",
            "command": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome --profile-directory=Default",
        }
        row_owned_chrome = {
            "uid": uid,
            "pid": 3333,
            "pgid": 3333,
            "birth": "Mon Nov 10 03:11:00 2026",
            "command": (
                "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome "
                f"--headless --user-data-dir={user_data_dir}"
            ),
        }

        # Case 1: Process exits naturally after 2 samples -> 5 consecutive absent samples succeed with ZERO signals:
        calls = {"count": 0}

        def fake_ps_exits():
            calls["count"] += 1
            if calls["count"] <= 2:
                return [row_preexisting, row_foreign_chrome, row_owned_chrome]
            return [row_preexisting, row_foreign_chrome]

        with mock.patch("os.kill") as kill_mock:
            absence = m2_browser.verify_owned_browser_absence(
                markers=[user_data_dir, browser_dir, session_marker],
                baseline_identity=baseline,
                required_samples=5,
                timeout_sec=5.0,
                ps_runner=fake_ps_exits,
                sleep_fn=lambda _s: None,
            )
            kill_mock.assert_not_called()
        self.assertTrue(absence["physical_absence"])
        self.assertFalse(absence["cleanup_failed"])
        self.assertEqual(absence["absence_samples"], 5)
        self.assertEqual(absence["remaining_pids"], [])

        # Case 2: Process lingers across timeout -> ZERO signals sent, cleanup_failed=True, evaluator fails:
        clock_ticks = iter([0.0, 0.2, 0.4, 0.6, 0.8, 1.2])
        with (
            mock.patch("os.kill") as kill_mock,
            mock.patch("m2_browser.time.monotonic", side_effect=lambda: next(clock_ticks)),
        ):
            lingering = m2_browser.verify_owned_browser_absence(
                markers=[user_data_dir, browser_dir, session_marker],
                baseline_identity=baseline,
                required_samples=5,
                timeout_sec=1.0,
                ps_runner=lambda: [row_preexisting, row_foreign_chrome, row_owned_chrome],
                sleep_fn=lambda _s: None,
            )
            kill_mock.assert_not_called()
        self.assertFalse(lingering["physical_absence"])
        self.assertTrue(lingering["cleanup_failed"])
        self.assertEqual(lingering["remaining_pids"], [3333])

        bad_receipt = _make_valid_receipt()
        bad_receipt["browser_teardown"]["physical_absence"] = False
        bad_receipt["browser_teardown"]["cleanup_failed"] = True
        bad_receipt["browser_teardown"]["remaining_pids"] = [3333]
        eval_res = m2_browser.evaluate_d4_campaign_receipt(bad_receipt)
        self.assertFalse(eval_res["native_pass"])
        self.assertIn("browser_teardown_incomplete", eval_res["defects"])

    def test_interrupted_campaign_publishes_failed_receipt_after_cleanup(self):
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runtime = _make_runtime_fixture(tmp)
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:19423", gul_port=19423, password="fixture password",
                responses_port=19424, home=tmp, data_dir=tmp, run_root=tmp,
                approval_sha256="a"*64, h3_sha256="b"*64,
                active_sessions=[{"session_id":f"s{i}", "run_id":f"r{i}"} for i in range(10)],
                browser_runtime=runtime)
            def cli(*args, **kwargs):
                if args[0] == "open":
                    raise KeyboardInterrupt("fixture interruption")
                return ""
            with mock.patch.object(m2_browser, "verify_browser_runtime_environment", return_value=runtime), \
                    mock.patch.object(m2_browser, "snapshot_process_table", return_value=[]), \
                    mock.patch.object(m2_browser, "certificate_spki_pin", return_value="fixture-pin"), \
                    mock.patch.object(runner, "_cli", side_effect=cli), \
                    mock.patch.object(runner, "_run_js", return_value=None), \
                    mock.patch.object(m2_browser, "verify_owned_browser_absence", return_value={
                        "physical_absence":True, "absence_samples":5, "remaining_pids":[], "cleanup_failed":False}):
                receipt = runner.run_campaign()
            self.assertFalse(receipt["evaluation"]["native_pass"])
            self.assertIn("KeyboardInterrupt", receipt["execution_error"])
            saved = json.loads((pathlib.Path(tmp) / "m2-d4-browser-receipt.json").read_text())
            self.assertEqual(saved["execution_error"], receipt["execution_error"])

    def test_failed_ui_preflight_skips_long_measurement_and_keeps_cleanup(self):
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runtime = _make_runtime_fixture(tmp)
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:19423", gul_port=19423, password="fixture password",
                responses_port=19424, home=tmp, data_dir=tmp, run_root=tmp,
                approval_sha256="a"*64, h3_sha256="b"*64,
                active_sessions=[{"session_id":f"s{i}", "run_id":f"r{i}"} for i in range(10)],
                browser_runtime=runtime)
            with mock.patch.object(m2_browser, "verify_browser_runtime_environment", return_value=runtime), \
                    mock.patch.object(m2_browser, "snapshot_process_table", return_value=[]), \
                    mock.patch.object(m2_browser, "certificate_spki_pin", return_value="fixture-pin"), \
                    mock.patch.object(runner, "_cli"), \
                    mock.patch.object(runner, "_run_js"), \
                    mock.patch.object(runner, "_init_three_browser_clients", return_value={}), \
                    mock.patch.object(runner, "_execute_foreground_answer_turn", side_effect=RuntimeError("fixture UI failure")), \
                    mock.patch.object(runner, "_execute_foreground_approval_turn") as approval, \
                    mock.patch.object(m2_browser.time, "sleep") as sleep, \
                    mock.patch.object(m2_browser, "verify_owned_browser_absence", return_value={
                        "physical_absence":True, "absence_samples":5, "remaining_pids":[], "cleanup_failed":False}):
                receipt = runner.run_campaign()
            approval.assert_not_called()
            sleep.assert_not_called()
            self.assertEqual(receipt["measurement_elapsed_seconds"], 0)
            self.assertIn("fixture UI failure", receipt["execution_error"])
            self.assertTrue(receipt["browser_teardown"]["closed"])
            self.assertFalse(receipt["evaluation"]["native_pass"])

    def test_login_uses_protojson_bytes_and_exact_origin(self):
        response = mock.Mock(status=200)
        response.headers = {"Set-Cookie": ["__Host-gul-session=fixture-token; Path=/; Secure; HttpOnly"]}
        response.read.return_value = b'{"session":{"authenticated":true,"csrfToken":"fixture-csrf"}}'
        connection = mock.Mock()
        connection.getresponse.return_value = response
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp, \
                mock.patch.object(m2_browser, "certificate_spki_pin", return_value="fixture-pin"), \
                mock.patch.object(m2_browser.http.client, "HTTPSConnection", return_value=connection):
            path = pathlib.Path(tmp) / "storage-state.json"
            m2_browser.login_and_write_storage_state(
                host="127.0.0.1", port=19423, password="fixture password",
                expected_spki_pin="fixture-pin", storage_state_path=path)
            request = connection.request.call_args
            payload = json.loads(request.kwargs["body"])
            self.assertNotEqual(payload["password"], "fixture password")
            self.assertEqual(m2_browser.base64.b64decode(payload["password"]), b"fixture password")
            self.assertEqual(request.kwargs["headers"]["Origin"], "https://127.0.0.1:19423")
            self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o600)
        connection.close.assert_called_once()

    def test_d11_cookie_parsing_zero_password_in_cli_argv_and_auth_file_cleanup(self):
        """Verifies cookie extraction, CLI argv password guard, and 0600 storageState file cleanup."""
        cookie = m2_browser.parse_session_cookie_from_headers(
            {"Set-Cookie": ["__Host-gul-session=tok_abc123; Path=/; HttpOnly; Secure; SameSite=Strict"]}
        )
        self.assertEqual(cookie, "tok_abc123")

        active = [{"session_id": f"sess-{i}", "run_id": f"run-{i}"} for i in range(10)]
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            runtime_cfg = _make_runtime_fixture(tmp)
            runner = m2_browser.M2BrowserRunner(
                origin="https://127.0.0.1:18443",
                gul_port=18443,
                password="super-secret-gul-pw",
                responses_port=18080,
                home=tmp,
                data_dir=tmp,
                run_root=tmp,
                approval_sha256="a" * 64,
                h3_sha256="b" * 64,
                active_sessions=active,
                browser_runtime=runtime_cfg,
            )
            runner.browser_dir.mkdir(parents=True, exist_ok=True)
            for p in runner.auth_state_paths:
                m2_browser.write_private_json(p, {"cookies": [], "origins": []})
                st = p.lstat()
                self.assertEqual(stat.S_IMODE(st.st_mode), 0o600)

            with self.assertRaisesRegex(ValueError, "refusing to expose Gul password in playwright-cli argv"):
                runner._cli("run-code", "super-secret-gul-pw")

            self.assertTrue(runner._remove_auth_state_files())
            for p in runner.auth_state_paths:
                self.assertFalse(p.exists())

    def test_build_runner_from_seam_input_validates_ten_persisted_bindings_and_runtime(self):
        """Verifies build_runner_from_seam_or_spec enforces 10 distinct session_id/run_id bindings and browser_runtime."""
        with tempfile.TemporaryDirectory(dir="/tmp") as tmp:
            tmp_path = pathlib.Path(tmp)
            runtime_cfg = _make_runtime_fixture(tmp_path)
            seam_path = tmp_path / "m2-d4-pool-seam-input.json"
            active_ids = [f"sess-{i}" for i in range(10)]
            active_bindings = [{"session_id": f"sess-{i}", "run_id": f"run-{i}"} for i in range(10)]
            seam_payload = {
                "schema": m2_browser.D4_POOL_SEAM_INPUT_SCHEMA,
                "approval_sha256": "a" * 64,
                "gul_origin": "https://127.0.0.1:18443",
                "loopback_emissions_url": "http://127.0.0.1:18080/v1/m2-emissions",
                "sqlite_db_path": str(tmp_path / "gul.sqlite"),
                "active_session_ids": active_ids,
                "active_sessions": active_bindings,
                "browser_runtime": runtime_cfg,
                "password": "pw",
                "h3_sha256": "b" * 64,
                "warmup_seconds": 30,
                "measured_duration_seconds": 600,
                "closed_seed_receipt_path": str(tmp_path / "m2-closed-seed-receipt.json"),
                "actor_read_receipt_path": str(tmp_path / "m2-actor-read-measurement.json"),
                "expected_load_receipt_path": str(tmp_path / "m2-d4-load-campaign-receipt.json"),
            }
            runner = m2_browser.build_runner_from_seam_or_spec(seam_payload, seam_path=seam_path)
            self.assertEqual(len(runner.active_sessions), 10)
            self.assertEqual(runner.gul_port, 18443)
            self.assertEqual(runner.responses_port, 18080)

            bad_payload = copy.deepcopy(seam_payload)
            bad_payload["active_sessions"] = active_bindings[:9]
            with self.assertRaisesRegex(ValueError, "ten actual persisted Gul session/provider Run bindings"):
                m2_browser.build_runner_from_seam_or_spec(bad_payload, seam_path=seam_path)


if __name__ == "__main__":
    unittest.main()
