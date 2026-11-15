"""Offline Group identity, finite responder and teardown authority checks."""
import copy
import hashlib
import json
import os
from pathlib import Path
import tempfile
import threading
import unittest
from types import SimpleNamespace
from unittest.mock import patch

import cleanup
import group_cleanup
import group_live
import group_results
import live

APPROVAL = "a" * 64
ROOT = "00000000-0000-7000-8000-000000000001"
SCOPE = "00000000-0000-7000-8000-000000000002"
WORKERS = ["00000000-0000-7000-8000-000000000003", "00000000-0000-7000-8000-000000000004"]
RUNS = ["00000000-0000-7000-8000-000000000005", "00000000-0000-7000-8000-000000000006"]


class GroupTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="gul-group-test-", dir="/tmp")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.home = self.root / "home"
        self.home.mkdir(mode=0o700)
        self.workspace = self.root / "workspace"
        self.workspace.mkdir(mode=0o700)
        self.request = {"cases": [live.GROUP_CASE], "run_root": str(self.root), "home": str(self.home), "workspace": str(self.workspace),
                        "qualified_profile_server_key": "c" * 64, "observer_codex_home": str(self.root / "observer"),
                        "operator_file": str(self.root / "operator"),
                        "images": {"h3": {"path": "/fixture/dolgorae"}}}
        self.candidate = {"provisioning_ref": ROOT, "role_snapshot_digest": "sha256:" + "d" * 64,
                          "agent_configuration_digest": "sha256:" + "e" * 64}

    def write(self, name, value):
        path = self.home / name
        path.write_bytes(live.canonical(value))
        path.chmod(0o600)

    def fixture(self, count=1):
        coverage = [{"entry_key": key, "worker_ref": WORKERS[index % count], "task_ref": "task-" + key,
                     **{name: self.candidate[name] for name in ("role_snapshot_digest", "agent_configuration_digest")},
                     "accepted_task_digest": "sha256:" + str(index + 1) * 64}
                    for index, key in enumerate(("a", "b"))]
        assigned = {"group": {"group_id": "group", "assignment": {"scope_kind": "orchestrated_session",
                    "scope_ref": SCOPE, "entries": coverage}, "coverage": coverage}}
        self.write("group-assigned.json", assigned)
        self.write("group-capture.json", {"schema": "gul.native-group-capture/v1", "root_run_id": ROOT,
                   "approval_sha256": APPROVAL, "request_sha256": hashlib.sha256(live.canonical(self.request)).hexdigest()})
        self.write("group-member-bindings.json", {"schema": "gul.native-group-member-bindings/v1",
                   "scope_ref": SCOPE, "approval_sha256": APPROVAL, "root_run_id": ROOT,
                   "members": dict(zip(WORKERS[:count], RUNS[:count]))})
        self.write("group-release-plan.json", {"schema": "gul.native-group-release-plan/v1", "approval_sha256": APPROVAL,
                   "scope_kind": "orchestrated_session", "scope_ref": SCOPE, "group_id": "group",
                   "source_revision": 4, "members": WORKERS[:count]})
        members = [{"member_ref": WORKERS[index], "run_ref": RUNS[index], "state": "released", "revision": 5 + index}
                   for index in range(count)]
        self.write("group-native-releases.json", {"schema": "gul.native-group-releases/v1",
                   "scope_ref": SCOPE, "approval_sha256": APPROVAL, "members": members})
        for index, member in enumerate(members):
            self.write("group-native-release-" + str(index) + ".json", {
                "schema": "dolgorae.native-specialist-response/v1", "operation": "release_specialist", "ok": True,
                "semantic": {"classification": "Success", "effect": "observed"},
                "facts": {"member": {**member, "scope_kind": "orchestrated_session", "scope_ref": SCOPE,
                          "role_ref": "observer", **{name: self.candidate[name] for name in
                          ("role_snapshot_digest", "agent_configuration_digest")}}}})
        retained = {"server_key": self.request["qualified_profile_server_key"],
                    "canonical_codex_home": self.request["observer_codex_home"],
                    "derived_launch_cwd": str(self.home / ".dolgorae/profiles" / self.request["qualified_profile_server_key"]),
                    "normalized_argv": ["/fixture/codex", "--strict-config"]}
        path = self.root / "public-snapshots.json"
        path.write_bytes(live.canonical({"profiles": {live.OBSERVER_PROFILE: retained}}))
        path.chmod(0o600)
        return [{"run_id": ROOT, "profile": live.PROFILE, "state": "closed", "writer_authority": {"state": "none"}}] + [
            {"run_id": run, "profile": live.OBSERVER_PROFILE, "state": "closed", "writer_authority": {"state": "none"},
             "recovery": {"recorded_server_key": self.request["qualified_profile_server_key"]}} for run in RUNS[:count]]

    def test_closed_mode_tuple_and_prepared_canonical_task_sources(self):
        request = {"development_candidate": live.SPECIALIST_CANDIDATE, "h3_commit": live.SPECIALIST_COMMIT,
                   "images": {name: {"sha256": digest} for name, digest in
                       (("h3", live.SPECIALIST_H3_SHA), ("codex", live.CURRENT_CODEX_SHA),
                        ("companion", live.CURRENT_COMPANION_SHA))}}
        self.assertEqual(live.native_runtime(request, group=True, selected=live.GROUP_CASE)[1], live.SPECIALIST_COMMIT)
        for modes in ({"group": True, "browser": True}, {"group": True, "functional": True},
                      {"group": True, "selected": live.BROWSER_CASE}, {"functional": True}):
            with self.assertRaises(ValueError):
                live.native_runtime(request, **modes)
        group_results.prepare_group(self.request, APPROVAL, {"scope_kind": "orchestrated_session", "scope_ref": SCOPE}, self.candidate)
        plan = group_results.read(self.home / "group-plan-prepared.json")
        self.assertEqual(plan["synthesis"]["identity"]["execution_intent"], "CREATION_MODE_READ_ONLY")
        for source, entry in zip(plan["inputs"], plan["assignment"]["entries"]):
            raw = Path(source["absolute_file_path"]).read_bytes()
            material = json.loads(raw)
            identity = material["assignment"]["accepted_task_identity"]
            self.assertEqual(source["content"], group_results.canonical.content_reference(raw))
            self.assertEqual(entry["accepted_task_digest"], group_results.canonical.domain_digest(identity))
            self.assertEqual(identity["contexts"][0]["identity"], "C1")
            self.assertEqual(identity["contexts"][0]["content"],
                             group_results.canonical.content_reference(group_results.CONTEXT.encode()))

    def test_observer_launch_pair_requires_retained_snapshot_and_exact_os_argv(self):
        self.fixture()
        owner = str(self.home / ".dolgorae/profiles" / self.request["qualified_profile_server_key"])
        pair = [{"kind": kind, "owner_root": owner, "pid": pid, "process_group_id": pid,
                 "profile": live.OBSERVER_PROFILE, "run_id": None, "verdict": "owned",
                 "socket": "/fixture/socket" if kind == "profile_server" else None}
                for kind, pid in (("profile_server", 100), ("profile_log_drainer", 101))]
        observed = {"data": {"candidates": pair}}
        def identity(pid, pgid, argv):
            expected = (["/fixture/codex", "--strict-config", "app-server", "--listen", "unix:///fixture/socket"]
                        if pid == 100 else ["/fixture/dolgorae", "__profile-log-drainer", "--root", owner])
            self.assertEqual(argv, expected)
            return {"pid": pid, "argv": argv, "birth": "fixture"}
        with patch.object(group_cleanup.cleanup, "identity", side_effect=identity):
            result = group_cleanup.observer_identity(self.request, observed, {})
            self.assertEqual(result["signals"], [])
            self.assertEqual(len(result["processes"]), 2)
        for field, value in (("owner_root", owner + "-other"), ("profile", live.PROFILE),
                             ("verdict", "orphan"), ("run_id", ROOT)):
            changed = copy.deepcopy(observed)
            changed["data"]["candidates"][0][field] = value
            with patch.object(group_cleanup.cleanup, "identity", side_effect=AssertionError("OS identity used")):
                with self.assertRaises(ValueError):
                    group_cleanup.observer_identity(self.request, changed, {})

    def test_complete_actual_inventory_accepts_one_or_two_shared_members(self):
        for count in (1, 2):
            runs = self.fixture(count)
            self.assertEqual(group_cleanup.primary_runs(self.request, runs, APPROVAL), runs[:1])
            packet = {"group_case": live.GROUP_CASE, "group_approval_sha256": APPROVAL}
            self.assertEqual(cleanup.primary_runs(self.request, packet, runs), runs[:1])
            plan, bindings = group_results.checked_release_plan(self.request, APPROVAL, {"scope_ref": SCOPE})
            self.assertEqual(set(plan["members"]), set(bindings))

    def test_foreign_approval_member_run_scope_configuration_and_inventory_refused(self):
        baseline = self.fixture(2)
        changes = [
            ("group-capture.json", lambda d: d.pop("approval_sha256")),
            ("group-capture.json", lambda d: d.update(request_sha256="f" * 64)),
            ("group-native-releases.json", lambda d: d.update(approval_sha256="b" * 64)),
            ("group-native-releases.json", lambda d: d["members"][0].update(run_ref=ROOT)),
            ("group-native-releases.json", lambda d: d["members"][1].update(run_ref=RUNS[0])),
            ("group-native-release-0.json", lambda d: d["facts"]["member"].update(scope_ref=ROOT)),
            ("group-native-release-0.json", lambda d: d["facts"]["member"].update(agent_configuration_digest="sha256:" + "f" * 64)),
        ]
        for name, mutate in changes:
            with self.subTest(name=name):
                original = json.loads((self.home / name).read_text())
                changed = copy.deepcopy(original)
                mutate(changed)
                self.write(name, changed)
                with self.assertRaises(ValueError):
                    group_cleanup.primary_runs(self.request, baseline, APPROVAL)
                self.write(name, original)
        for mutate in (lambda d: d.append(copy.deepcopy(d[1])), lambda d: d.pop(),
                       lambda d: d[1].update(state="running"),
                       lambda d: d[1]["recovery"].update(recorded_server_key="f" * 64)):
            runs = copy.deepcopy(baseline)
            mutate(runs)
            with self.assertRaises(ValueError):
                group_cleanup.primary_runs(self.request, runs, APPROVAL)
        with self.assertRaises(ValueError):
            group_cleanup.primary_runs(self.request, baseline, None)

    def test_release_cue_wrong_group_or_member_never_dispatches_native_tool(self):
        self.fixture()
        original = json.loads((self.home / "group-release-plan.json").read_text())
        for change in ({"group_id": "other"}, {"members": [WORKERS[1]]}, {"scope_ref": ROOT},
                       {"approval_sha256": "b" * 64}):
            self.write("group-release-plan.json", {**original, **change})
            probe = group_results.GroupProbe(self.request, APPROVAL)
            probe.scope = {"scope_kind": "orchestrated_session", "scope_ref": SCOPE}
            with patch.object(probe, "call", side_effect=AssertionError("native tool dispatched")) as call:
                with self.assertRaises(ValueError):
                    probe.root({}, "release")
                self.assertEqual(call.call_count, 0)

    def test_held_b_gate_releases_once_and_unknown_markers_never_issue(self):
        probe = group_results.GroupProbe(self.request, APPROVAL)
        held = threading.Event()
        done = threading.Event()
        result = []
        original = group_results.atomic
        def publish(path, value):
            original(path, value)
            if Path(path).name == "group-b-held.json":
                held.set()
        def execute():
            result.append(probe.next({"input": [{"role": "user", "content": group_results.MARKERS["b"]}]}))
            done.set()
        with patch.object(group_results, "atomic", side_effect=publish):
            thread = threading.Thread(target=execute)
            thread.start()
            try:
                self.assertTrue(held.wait(3))
                self.assertFalse(done.is_set())
                original(self.home / "group-release-b.json", {"schema": "gul.native-group-notice/v1",
                         "approval_sha256": APPROVAL, "marker": "normal"})
                self.assertTrue(done.wait(3))
            finally:
                probe.stop()
                thread.join(3)
        self.assertFalse(probe.protocol_failures)
        self.assertEqual(json.loads(result[0]["content"][0]["text"]), group_results.findings("b"))
        for marker in (group_results.MARKERS["b"], "unknown"):
            with self.assertRaises(ValueError):
                probe.next({"input": [{"role": "user", "content": marker}]})
        self.assertEqual(probe.issued, {"b"})

    def test_shared_tmp_observation_is_not_owned_cleanup_failure(self):
        probe = SimpleNamespace(released=["member"], finished={"prep", "release"}, issued={"a", "b", "synthesis"},
                                calls=6, protocol_failures=[])
        records = []
        group_live.record_platform_additions(records, {"unrelated-daemon.log", "unknown"})
        self.assertEqual(records[0]["added_names"], ["unknown", "unrelated-daemon.log"])
        self.assertFalse(records[0]["removed"])
        self.assertIn("unattributed", records[0]["attribution"])
        self.assertTrue(group_live.group_campaign_pass(0, {"functional_pass": True}, probe, 11, [], [[], [], [], [], []]))
        self.assertFalse(group_live.group_campaign_pass(0, {"functional_pass": True}, probe, 11, ["observer Stop failed"], [[]]))
        self.assertFalse(group_live.group_campaign_pass(0, {"functional_pass": True}, probe, 11, [], [[{"pid": 1}]]))
        self.assertFalse(group_live.group_campaign_pass(1, {"functional_pass": True}, probe, 11, [], [[]]))
        probe.protocol_failures.append("unexpected native tool")
        self.assertFalse(group_live.group_campaign_pass(0, {"functional_pass": True}, probe, 11, [], [[]]))

    def test_supervisor_root_mismatch_has_no_effects(self):
        request = {**self.request, "run_root": str(self.root / "other")}
        (self.root / "request.json").write_bytes(live.canonical(request))
        with patch.object(group_live.subprocess, "Popen", side_effect=AssertionError("process created")), \
             patch.object(group_live.group_results, "GroupTransport", side_effect=AssertionError("transport created")):
            with self.assertRaises(ValueError):
                group_live.run(self.root)
        self.assertFalse((self.root / "browser").exists())

    def test_teardown_failure_never_stops_or_signals_and_success_stops_observer_once(self):
        runs = self.fixture()
        calls = []
        def public(argv):
            calls.append(argv)
            return {"items": runs} if argv[:2] == ["run", "list"] else {"candidates": []}
        with patch.object(group_live.cleanup, "stop_primary_fixture", return_value={"signals": ["Root-only"]}) as stop, \
             patch.object(group_live.group_cleanup, "observer_identity", return_value={"signals": []}), \
             patch.object(group_live.group_cleanup, "primary_runs", side_effect=ValueError("live member")):
            errors = []
            group_live.settle_native(self.request, {}, APPROVAL, {}, public, [], errors)
            self.assertTrue(errors)
            self.assertEqual(len(calls), 1)
            self.assertEqual(stop.call_count, 0)
        calls.clear()
        with patch.object(group_live.cleanup, "stop_primary_fixture", return_value={}) as stop, \
             patch.object(group_live.group_cleanup, "observer_identity", return_value={"signals": []}):
            errors = []
            group_live.settle_native(self.request, {}, APPROVAL, {}, public, [], errors)
            self.assertFalse(errors)
            self.assertEqual(sum(argv[:3] == ["profile", "server", "stop"] for argv in calls), 1)
            self.assertEqual(stop.call_count, 1)
            self.assertEqual(stop.call_args.args[1]["group_approval_sha256"], APPROVAL)


if __name__ == "__main__":
    unittest.main()
