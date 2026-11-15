"""Offline legacy publication correlation, finite calls and cleanup ownership."""
import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import browser_live
import cleanup
import live
import publication_cleanup
import publication_results as publication

ROOT = "00000000-0000-7000-8000-000000000001"
MEMBER = "00000000-0000-7000-8000-000000000002"
TASK = "00000000-0000-7000-8000-000000000003"
OPERATION = "00000000-0000-7000-8000-000000000004"
APPROVAL = "a" * 64


class PublicationTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="gul-publication-test-", dir="/tmp")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.home = self.root / "home"
        self.home.mkdir(mode=0o700)
        self.request = {"home": str(self.home), "workspace": str(self.root / "workspace"), "cases": [live.PUBLICATION_CASE],
                        "qualified_profile_server_key": "c" * 64}
        self.transport = publication.PublicationTransport(self.request, APPROVAL)
        self.frames = []
        self.transport.frames = lambda handler, identifier, item: self.frames.append(item)

    def body(self, result=None, *, text=publication.PRIMARY):
        items = [{"role": "user", "content": [{"type": "input_text", "text": text}]},
                 {"type": "additional_tools", "tools": [{"name": "functions", "tools": [
                     {"type": "custom", "name": "exec", "description": "ALL_TOOLS"}]}]}]
        if result is not None:
            call_id = self.transport.native_pending[1]
            items.append({"type": "custom_tool_call_output", "call_id": call_id, "output": [
                {"type": "input_text", "text": "Script completed\nWall time 0.1 seconds\nOutput:\n"},
                {"type": "input_text", "text": json.dumps({"label": call_id, "result": result})}]})
        return {"input": items}

    def send(self, result=None, **kw):
        self.transport.responses(None, self.body(result, **kw))
        return self.frames[-1]

    def complete(self):
        self.send()
        self.send([publication.TOOL])
        request = {"operation": "request_specialist_result", "specialist_operation": {
            "operation_id": OPERATION, "role_ref": "observer", "state": "ready", "safe_error_code": None,
            "specialist_run_id": MEMBER}}
        self.send(json.dumps(request))
        self.send(json.dumps({"operation": "await_specialist_operations_result", "pending": [], "operations": [
            request["specialist_operation"]]}))
        self.send(json.dumps({"operation": "assign_specialist_task_result", "state": "accepted",
                              "task_id": TASK, "target_run_id": MEMBER}))
        specialist = self.send(text=publication.TASK)
        self.assertEqual(specialist["content"][0]["text"], publication.FINAL)
        final = self.send(json.dumps({"operation": "await_specialist_tasks_result", "pending": [], "tasks": [
            {"task_id": TASK, "target_run_id": MEMBER, "state": "completed", "safe_error_code": None,
             "result_artifact_ref": "actual-artifact"}]}))
        self.assertEqual(final["type"], "message")
        self.assertIn("GUL_GATE_B_FINAL", final["content"][0]["text"])
        return live.checked_json(self.home / "publication-native-receipt.json")

    def test_one_original_native_task_and_no_manual_release(self):
        proof = self.complete()
        self.assertTrue(self.transport.completed)
        self.assertEqual(proof["member_run_id"], MEMBER)
        self.assertEqual(proof["task_id"], TASK)
        self.assertEqual(proof["specialist_turns"], 1)
        self.assertEqual(proof["native_tool_calls"], 5)
        self.assertEqual(proof["final_byte_length"], len(publication.FINAL.encode()))
        calls = [frame["input"] for frame in self.frames if frame["type"] == "custom_tool_call"]
        self.assertFalse(any("release_specialist" in call for call in calls))
        for text in (publication.PRIMARY, publication.TASK):
            with self.assertRaises(ValueError):
                self.send(text=text)
        # Base transport's MCP rendezvous remains a dict; ordinary stop is safe.
        self.transport.stop()

    def test_failed_or_foreign_acceptance_never_advances_to_task_wait(self):
        self.transport.tool = publication.TOOL
        self.transport.member = MEMBER
        self.transport.step = 4
        for index, (target, state) in enumerate(((ROOT, "accepted"), (MEMBER, "failed"))):
            self.transport.native_pending = ("assign_specialist_task", "refused-" + str(index))
            with self.assertRaises(ValueError):
                self.transport.returned(self.body({"operation": "assign_specialist_task_result",
                    "task_id": TASK, "target_run_id": target, "state": state}))
        self.assertIsNone(self.transport.task)

    def test_public_cleanup_requires_original_task_and_complete_closed_inventory(self):
        proof = self.complete()
        runs = [
            {"run_id": ROOT, "profile": live.PROFILE, "state": "closed", "writer_authority": {"state": "none"}},
            {"run_id": MEMBER, "requested_access": "read-only", "writer_state": "none",
             "thread_id": "actual-thread", "instruction_identity": {"schema": "dolgorae.instructions/v2"}}]
        identity = {"schema": "gul.native-publication-inventory/v1", "approval_sha256": APPROVAL,
                    "request_sha256": hashlib.sha256(live.canonical(self.request)).hexdigest(),
                    "gul_session_id": "gul-session", "root_run_id": ROOT, "member_run_id": MEMBER,
                    "task_id": TASK, "actual_public_inventory": {"ok": True, "data": {"items": runs}}}
        def write(name, value):
            p = self.home / name
            p.write_bytes(live.canonical(value))
            p.chmod(0o600)
        write("publication-identity.json", identity)
        terminal = {
            "schema": "gul.native-publication-terminal/v1", "request_sha256": identity["request_sha256"],
            "approval_sha256": APPROVAL, "gul_session_id": "gul-session", "root_run_id": ROOT,
            "member_run_id": MEMBER, "task_id": TASK, "child_lifecycle_observed": False,
            "retirement_authority": "terminal aggregate",
            "aggregate": {"session_id": ROOT, "primary_run": {"run_id": ROOT,
                "workspace": {"absolute_path": self.request["workspace"], "expected_workspace_id": "ws"}},
                "aggregate_revision": "2", "source_revision": "2", "captured_at": "2026-11-16T00:00:00Z",
                "availability": "ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE",
                "composition": "ORCHESTRATED_SESSION_COMPOSITION_STANDALONE_PRIMARY", "nonretired_member_count": 1,
                "nonterminal_spawn_count": 0, "pending_approval_count": 0, "accepted_unfinished_task_count": 0,
                "unknown_outcome_task_count": 0, "recovery_classification": "RECOVERY_CLASSIFICATION_NONE",
                "required_action": "REQUIRED_CLIENT_ACTION_NONE", "close_operation_id": OPERATION,
                "lifecycle": "ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED", "close_intent": "SESSION_CLOSE_INTENT_COMPLETE",
                "close_progress": "SESSION_CLOSE_PROGRESS_COMPLETED"},
            "Root": {"run_id": ROOT, "workspace_id": "ws", "lifecycle": "RUN_LIFECYCLE_CLOSED",
                "pending_interaction_count": 0, "writer_authority": {"state": "WRITER_AUTHORITY_STATE_NONE"},
                "recovery": {"state": "RECOVERY_STATE_NOT_REQUIRED"}},
            "workspace_writer": {"workspace_id": "ws", "authority_state": "WRITER_AUTHORITY_STATE_NONE"}}
        write("publication-terminal.json", terminal)
        packet = {"browser_case": live.PUBLICATION_CASE, "browser_approval_sha256": APPROVAL}
        self.assertEqual(cleanup.primary_runs(self.request, packet, runs), [runs[0]])
        for missing in ([], [runs[0]]):
            with self.assertRaises(ValueError):
                publication_cleanup.primary_runs(self.request, packet, missing)
        for change in ("extra", "writer", "thread", "original-task", "approval", "terminal-task", "unknown", "member-remains", "mixed-close", "workspace-writer"):
            changed = copy.deepcopy(runs)
            current_proof = copy.deepcopy(proof)
            current_packet = dict(packet)
            current_terminal = copy.deepcopy(terminal)
            if change == "extra":
                changed.append({**runs[0], "run_id": OPERATION})
            elif change == "writer":
                changed[1]["writer_state"] = "active"
            elif change == "thread":
                changed[1]["thread_id"] = ""
            elif change == "terminal-task":
                current_terminal["task_id"] = ROOT
            elif change == "unknown":
                current_terminal["aggregate"]["unknown_outcome_task_count"] = 1
            elif change == "member-remains":
                current_terminal["aggregate"]["nonretired_member_count"] = 2
            elif change == "mixed-close":
                current_terminal["aggregate"]["close_intent"] = "SESSION_CLOSE_INTENT_ABORT"
            elif change == "workspace-writer":
                current_terminal["workspace_writer"]["owner_run_id"] = MEMBER
            elif change == "original-task":
                current_proof["original_outputs"][3]["result"] = {"operation": "assign_specialist_task_result",
                    "state": "accepted", "task_id": ROOT, "target_run_id": MEMBER}
            else:
                current_packet["browser_approval_sha256"] = "b" * 64
            write("publication-native-receipt.json", current_proof)
            write("publication-terminal.json", current_terminal)
            with self.assertRaises(ValueError):
                publication_cleanup.primary_runs(self.request, current_packet, changed)

    def test_preallocation_shape_cannot_hide_dispatched_or_unknown_work(self):
        packet = {"browser_case": live.PUBLICATION_CASE, "browser_approval_sha256": APPROVAL}
        root = {"run_id": ROOT, "profile": live.PROFILE, "state": "closed", "writer_authority": {"state": "none"}}
        self.assertEqual(publication_cleanup.primary_runs(self.request, packet, []), [])
        self.assertEqual(publication_cleanup.primary_runs(self.request, packet, [root]), [root])
        with self.assertRaises(ValueError):
            publication_cleanup.primary_runs(self.request, {**packet, "browser_approval_sha256": "b" * 64}, [])
        self.transport.tool = publication.TOOL
        self.transport.invoke(self.body(), "request_specialist", {"operation": "request_specialist"})
        for inventory in ([], [root]):
            with self.assertRaises(ValueError):
                publication_cleanup.primary_runs(self.request, packet, inventory)

    def test_supervisor_root_mismatch_has_no_files_or_process_effects(self):
        request = self.root / "request.json"
        request.write_bytes(live.canonical({"run_root": str(self.root / "different")}))
        request.chmod(0o600)
        before = sorted(str(path.relative_to(self.root)) for path in self.root.rglob("*"))
        with patch.object(browser_live.Path, "mkdir", side_effect=AssertionError("directory effect")), \
             patch.object(browser_live.subprocess, "Popen", side_effect=AssertionError("process effect")), \
             patch.object(browser_live.loopback.Transport, "start", side_effect=AssertionError("transport effect")):
            with self.assertRaisesRegex(ValueError, "canonical browser root"):
                browser_live.run(self.root)
        self.assertEqual(before, sorted(str(path.relative_to(self.root)) for path in self.root.rglob("*")))

    def test_prior_browser_or_group_fixture_cannot_arm_this_namespace(self):
        fresh = self.root / "fresh-home"
        fresh.mkdir(mode=0o700)
        live.functional_fixture_unstarted(fresh)
        for name in ("group-spec.json", "group-result.json", "publication-native-receipt.json",
                     "publication-preallocation.json", "publication-allocation-intent.json", "browser-events.jsonl"):
            path = fresh / name
            path.write_text("{}")
            with self.assertRaises(ValueError):
                live.functional_fixture_unstarted(fresh)
            path.unlink()
            live.functional_fixture_unstarted(fresh)

    def test_new_browser_case_has_closed_tuple_and_enabled_exact_policy(self):
        policy = live.functional_policy(live.PUBLICATION_CASE)
        self.assertEqual(policy["max_active_specialists"], 1)
        self.assertEqual(policy["approval_policy"], "fully_delegated")
        self.assertTrue(policy["roles"][0]["primary_may_request"])
        self.assertFalse(policy["roles"][0]["collaboration_source"])
        self.assertFalse(policy["roles"][0]["collaboration_target"])
        request = {"development_candidate": live.SPECIALIST_CANDIDATE, "h3_commit": live.SPECIALIST_COMMIT,
                   "images": {name: {"sha256": digest} for name, digest in (
                       ("h3", live.SPECIALIST_H3_SHA), ("codex", live.CURRENT_CODEX_SHA),
                       ("companion", live.CURRENT_COMPANION_SHA))}}
        self.assertEqual(live.native_runtime(request, browser=True, selected=live.PUBLICATION_CASE)[1], live.SPECIALIST_COMMIT)
        for selected in ("unknown", live.GROUP_CASE, "core"):
            with self.assertRaises(ValueError):
                live.native_runtime(request, browser=True, selected=selected)


if __name__ == "__main__":
    unittest.main()
