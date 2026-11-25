"""Offline isolation and dispatch checks for the finite native functional path."""
import io
import hashlib
import json
import os
import pathlib
import plistlib
import shutil
import sys
import tempfile
import threading
import unittest
from concurrent.futures import ThreadPoolExecutor
from unittest.mock import patch

import live
import loopback
import m2_live
import m2_loopback
import recovery_live
import specialist_bootstrap as bootstrap
import target_manifest


class ObservationFunctionalTests(unittest.TestCase):
    def set_up_transport(self, case):
        emissions = []
        transport = m2_loopback.FunctionalTransport({"workspace": "/private/tmp/fixture"},
                                                   {"functional_case": case}, None)
        transport.frames = lambda handler, identifier, item: emissions.append(item)
        return transport, emissions

    def test_release_history_requires_the_exact_next_turn(self):
        transport, emissions = self.set_up_transport(live.RELEASE_HISTORY_CASE)
        first = {"input": [{"role": "user", "content": "GUL_E16_HISTORY_TURN_001"}]}
        transport.responses(None, first)
        text = emissions[0]["content"][0]["text"]
        self.assertGreater(len(text.encode()), 256 << 10)
        self.assertTrue(text.endswith("end of isolated original"))
        with self.assertRaisesRegex(ValueError, "duplicate request"):
            transport.responses(None, first)
        self.assertEqual(len(emissions), 1)
        with self.assertRaisesRegex(ValueError, "does not permit MCP"):
            transport.mcp(None, {"method": "tools/call"})

    def test_watch_fixture_allows_one_background_turn_and_no_tool_calls(self):
        transport, emissions = self.set_up_transport(live.OBSERVATION_CASE)
        background = {"input": [{"role": "user", "content": "GUL_E16_WATCH_BACKGROUND"}]}
        transport.responses(None, background)
        self.assertEqual([item["type"] for item in emissions], ["message"])
        with self.assertRaisesRegex(ValueError, "budget exhausted"):
            transport.responses(None, background)
        with self.assertRaisesRegex(ValueError, "does not permit MCP"):
            transport.mcp(None, {"method": "tools/call"})

    def test_history_fault_fixture_uses_two_turns_and_one_protected_input(self):
        baseline = {"role": "user", "content": "GUL_E16_HISTORY_BASELINE"}
        protected = {"role": "user", "content": "GUL_E16_HISTORY_PROTECTED_INPUT"}
        output = {"type": "custom_tool_call_output", "call_id": "gul-e16-history-input"}
        tool = {"method": "tools/call", "params": {"name": "ask"}}
        with patch.object(loopback.Transport, "mcp", autospec=True) as mcp:
            transport, emissions = self.set_up_transport(live.HISTORY_FAULT_CASE)
            with self.assertRaisesRegex(ValueError, "second Turn"):
                transport.mcp(None, tool)
            transport.responses(None, {"input": [baseline]})
            text = emissions[0]["content"][0]["text"]
            self.assertGreater(len(text.encode()), 256 << 10)
            self.assertTrue(text.endswith("end of isolated original"))
            transport.responses(None, {"input": [protected]})
            transport.mcp(None, tool)
            mcp.assert_called_once_with(transport, None, tool)
            with self.assertRaisesRegex(ValueError, "one fixture input call"):
                transport.mcp(None, tool)
            transport.pending[7901] = threading.Event()
            transport.mcp(None, {"id": 7901, "result": {"action": "accept"}})
            transport.decisions = 1
            transport.responses(None, {"input": [protected, output]})
            self.assertEqual([item["type"] for item in emissions], ["message", "custom_tool_call", "message"])
            self.assertEqual(emissions[1]["input"], "text(await tools.mcp__fixture__ask({}));")
            with self.assertRaisesRegex(ValueError, "budget exhausted"):
                transport.responses(None, {"input": [baseline]})

    def test_history_fault_refuses_continuation_after_fixture_decline(self):
        baseline = {"role": "user", "content": "GUL_E16_HISTORY_BASELINE"}
        protected = {"role": "user", "content": "GUL_E16_HISTORY_PROTECTED_INPUT"}
        output = {"type": "custom_tool_call_output", "call_id": "gul-e16-history-input"}
        with patch.object(loopback.Transport, "mcp", autospec=True):
            transport, _ = self.set_up_transport(live.HISTORY_FAULT_CASE)
            transport.responses(None, {"input": [baseline]})
            transport.responses(None, {"input": [protected]})
            transport.pending[7901] = threading.Event()
            transport.mcp(None, {"id": 7901, "result": {"action": "decline"}})
            transport.decisions = 1
            with self.assertRaisesRegex(ValueError, "did not receive its protected answer"):
                transport.responses(None, {"input": [protected, output]})


class NativeTargetManifestTests(unittest.TestCase):
    def test_exports_only_verified_package_and_admitted_target_identities(self):
        with tempfile.TemporaryDirectory(prefix="gul-native-target-", dir="/tmp") as directory:
            root = pathlib.Path(directory).resolve()
            binary = root / target_manifest.APP_BINARY
            binary.parent.mkdir(parents=True)
            binary.write_bytes(b"fixture app binary")
            binary.chmod(0o755)
            plist = root / "Gul.app/Contents/Info.plist"
            plist.write_bytes(plistlib.dumps({"CFBundleIdentifier": "xyz.rootkernel.gul",
                                             "CFBundleExecutable": "gul", "CFBundleShortVersionString": "0.1.0"}))
            plist.chmod(0o644)
            package = root / "package-manifest.json"
            package.write_text(json.dumps({"schema": "gul.app-package/v1", "version": "0.1.0", "channel": "production",
                "platform": "darwin/arm64", "bundle_identifier": "xyz.rootkernel.gul", "build_tags": ["release"],
                "source": {"commit": "a" * 40},
                "files": [{"path": name, "sha256": live.digest(root / name), "mode": mode}
                          for name, mode in target_manifest.PACKAGE_FILES.items()]}))
            package.chmod(0o600)
            request = root / "request.json"
            request.write_text(json.dumps({"schema": recovery_live.SCHEMA}))
            request.chmod(0o600)
            packet = {"gul_revision": "a" * 40, "h3_commit": "b" * 40, "functional_case": recovery_live.CASE,
                      "approval_sha256": "c" * 64, "request_sha256": "d" * 64, "descriptor_sha256": "e" * 64,
                      "contract_pin": {"lock_sha256": "f" * 64},
                      "images": {"gul": {"path": str(binary), "sha256": live.digest(binary)}},
                      "harness_sources": {"test/native/recovery_live.py": "1" * 64},
                      "recovery": {"source_version": 12, **{
                          role: {"path": str(root / role), "sha256": "2" * 64}
                          for role in ("seed", "backup_script", "python")}},
                      "operator_carrier_sha256": "3" * 64,
                      **{role + "_sha256": "4" * 64 for role in (
                          "provisioning", "policy", "configuration", "observer_configuration")}}
            with patch.object(recovery_live, "preflight", return_value=packet) as admitted:
                result = target_manifest.preflight_target(str(package), str(request))
            admitted.assert_called_once_with({"schema": recovery_live.SCHEMA})
            self.assertEqual(result["images"]["gul"], live.digest(binary))
            self.assertEqual(result["gul_package_manifest_sha256"], live.digest(package))
            self.assertEqual(result["inputs"]["seed"], "2" * 64)
            self.assertEqual(result["legacy_schema_version"], 12)
            self.assertNotIn(str(root), json.dumps(result))
            self.assertNotIn("3" * 64, json.dumps(result))
            legacy = live.checked_json(package)
            legacy.pop("channel")
            package.write_text(json.dumps(legacy))
            self.assertEqual(target_manifest.export_target(str(package), packet)["images"]["gul"], live.digest(binary))
            with self.assertRaisesRegex(ValueError, "preflight Gul identities"):
                target_manifest.export_target(str(package), {**packet, "gul_revision": "5" * 40})
            binary.write_bytes(b"different fixture binary")
            with self.assertRaisesRegex(ValueError, "file checksum"):
                target_manifest.export_target(str(package), packet)


class RecoveryTests(unittest.TestCase):
    def test_recovery_duplicate_before_admission_is_atomic(self):
        transport = recovery_live.RecoveryTransport({})
        frames = []
        transport.frames = lambda handler, identifier, item: frames.append(item)
        entered, release = threading.Event(), threading.Event()
        original = loopback.Transport.responses

        def held_response(instance, handler, body):
            if handler == "held":
                entered.set()
                if not release.wait(5):
                    raise RuntimeError("concurrent response test did not release")
            return original(instance, handler, body)

        def call(handler, text):
            body = {"input": [{"role": "user", "content": [{"type": "input_text", "text": text}]}]}
            try:
                transport.responses(handler, body)
                return True
            except ValueError:
                return False

        with patch.object(loopback.Transport, "responses", held_response), ThreadPoolExecutor(2) as workers:
            first = workers.submit(call, "held", recovery_live.BEFORE)
            try:
                self.assertTrue(entered.wait(5))
                second = workers.submit(call, "second", recovery_live.BEFORE).result(timeout=5)
            finally:
                release.set()
            accepted = int(first.result(timeout=5)) + int(second)
        self.assertEqual(accepted, 1)
        self.assertEqual(transport.calls, 1)
        self.assertEqual(len(frames), 1)
        self.assertTrue(call(None, recovery_live.AFTER))
        self.assertFalse(call(None, recovery_live.AFTER))
        self.assertEqual(transport.calls, 2)

    def materials(self, root):
        seed = root / "legacy-gul.sqlite"
        shutil.copyfile(pathlib.Path(__file__).resolve().parents[2] /
                        "internal/storage/testdata/v12.golden.sqlite", seed)
        seed.chmod(0o600)
        paths = {"seed": seed, "backup_script": pathlib.Path(__file__).resolve().parents[2] /
                 "scripts/backup-gul.py", "python": pathlib.Path(sys.executable).resolve()}
        return {"source_version": 12, **{key: {"path": str(path), "sha256": live.digest(path)}
                                            for key, path in paths.items()}}

    def test_seed_admission_is_private_immutable_and_has_fresh_outputs(self):
        with tempfile.TemporaryDirectory(prefix="gul-recovery-test-", dir="/tmp") as directory:
            root = pathlib.Path(directory).resolve()
            materials = self.materials(root)
            before = sorted(p.name for p in root.iterdir())
            with patch.object(live.subprocess, "run", side_effect=AssertionError("started child")):
                self.assertEqual(recovery_live.validate_materials(materials, root), materials)
            self.assertEqual(sorted(p.name for p in root.iterdir()), before)
            for change in ("checksum", "version", "mode", "hardlink", "output"):
                with self.subTest(change=change):
                    altered = json.loads(json.dumps(materials))
                    seed = root / "legacy-gul.sqlite"
                    if change == "checksum": altered["seed"]["sha256"] = "0" * 64
                    if change == "version": altered["source_version"] = 13
                    if change == "mode": seed.chmod(0o644)
                    if change == "hardlink": os.link(seed, root / "alias")
                    if change == "output": (root / "recovery-restored").mkdir()
                    try:
                        with self.assertRaises(ValueError): recovery_live.validate_materials(altered, root)
                    finally:
                        seed.chmod(0o600)
                        if (root / "alias").exists(): (root / "alias").unlink()

    def test_distinct_packet_seals_original_request_and_finite_effects(self):
        with tempfile.TemporaryDirectory(prefix="gul-recovery-test-", dir="/tmp") as directory:
            root = pathlib.Path(directory).resolve()
            request = {key: None for key in live.FIELDS}
            request.update(schema=recovery_live.SCHEMA, cases=[recovery_live.CASE], run_root=str(root),
                           development_candidate=live.CODEX169_CANDIDATE, primary_profile_server_key="fixture",
                           recovery=self.materials(root))
            base = {"approval_sha256": "base", "functional_fault": {}, "write_command": "base"}
            with patch.object(live, "preflight", return_value=base) as checked:
                packet = recovery_live.preflight(request)
            self.assertEqual(checked.call_args.args[0]["cases"], [live.RELEASE_LIFECYCLE_CASE])
            self.assertEqual(packet["driver_args"], ["-release-recovery"])
            self.assertEqual(packet["request_sha256"], hashlib.sha256(live.canonical(request)).hexdigest())
            self.assertEqual(packet["limits"], {"responses_requests": 2, "accepted_sessions": 1,
                                                "write_effects": 0, "injected_replay": False})
            approval = packet.pop("approval_sha256")
            self.assertEqual(approval, hashlib.sha256(live.canonical(packet)).hexdigest())
            with self.assertRaises(ValueError): live.functional_case(request)

    def test_response_order_budget_and_message_only_transport(self):
        transport = recovery_live.RecoveryTransport({})
        frames = []
        transport.frames = lambda handler, identifier, item: frames.append(item)
        def body(text):
            return {"input": [{"role": "user", "content": [{"type": "input_text", "text": text}]}]}
        with self.assertRaises(ValueError): transport.responses(None, body(recovery_live.AFTER))
        self.assertEqual(transport.calls, 0)
        for prompt in (recovery_live.BEFORE, recovery_live.AFTER): transport.responses(None, body(prompt))
        with self.assertRaises(ValueError): transport.responses(None, body(recovery_live.AFTER))
        self.assertEqual(transport.calls, 2)
        self.assertEqual([frame["type"] for frame in frames], ["message", "message"])


class FunctionalTests(unittest.TestCase):
    def test_release_lifecycle_budget_is_atomic_at_concurrent_boundary(self):
        transport = m2_loopback.FunctionalTransport({}, {"functional_case": live.RELEASE_LIFECYCLE_CASE}, None)
        transport.calls = 15
        frames = []
        transport.frames = lambda handler, identifier, item: frames.append(item)
        entered, release = threading.Event(), threading.Event()
        owner = []

        class PausingUnlock:
            def __init__(self):
                self.lock = threading.Lock()
                self.paused = False

            def __enter__(self):
                self.lock.acquire()

            def __exit__(self, *failure):
                self.lock.release()
                if threading.get_ident() == owner[0] and not self.paused:
                    self.paused = True
                    entered.set()
                    if not release.wait(5):
                        raise RuntimeError("concurrent budget test did not release")

        transport.lock = PausingUnlock()
        body = {"input": [{"role": "user", "content": [{"type": "input_text", "text": "GUL_GATE_B_NEXT bounded"}]}]}

        def call(first=False):
            if first:
                owner.append(threading.get_ident())
            try:
                transport.responses(None, body)
                return True
            except ValueError:
                return False

        with ThreadPoolExecutor(2) as workers:
            first = workers.submit(call, True)
            try:
                self.assertTrue(entered.wait(5))
                second = workers.submit(call).result(timeout=5)
            finally:
                release.set()
            accepted = int(first.result(timeout=5)) + int(second)
        self.assertEqual(accepted, 1)
        self.assertEqual(transport.calls, 16)
        self.assertEqual(len(frames), 1)

    def test_release_lifecycle_enforces_its_response_budget(self):
        transport=m2_loopback.FunctionalTransport({}, {"functional_case":live.RELEASE_LIFECYCLE_CASE}, None)
        frames=[]
        transport.frames=lambda handler,identifier,item:frames.append(item)
        body={"input":[{"role":"user","content":[{"type":"input_text","text":"GUL_GATE_B_NEXT bounded"}]}]}
        for _ in range(16):
            transport.responses(None,body)
        with self.assertRaisesRegex(ValueError,"budget"):
            transport.responses(None,body)
        self.assertEqual(transport.calls,16)
        self.assertEqual(len(frames),16)

    def test_release_lifecycle_has_one_explicit_successor_and_no_mode_fallback(self):
        request={"development_candidate":live.CODEX169_CANDIDATE,"h3_commit":live.CODEX169_COMMIT,
                 "images":{name:{"sha256":digest} for name,digest in
                 (("h3",live.CODEX169_H3_SHA),("codex",live.CODEX169_SHA),
                  ("companion",live.CODEX169_COMPANION_SHA))}}
        with patch.object(live.subprocess,"run",side_effect=AssertionError("native process started")):
            self.assertEqual(live.native_runtime(request,functional=True,selected=live.RELEASE_LIFECYCLE_CASE)[0],
                             live.CODEX169_CANDIDATE)
            for change in ({}, {"browser":True}, {"group":True}):
                with self.assertRaises(ValueError):
                    live.native_runtime(request,selected=live.RELEASE_LIFECYCLE_CASE,**change)
            for candidate in (None,"",live.CURRENT_CANDIDATE,live.SPECIALIST_CANDIDATE):
                wrong={**request,"development_candidate":candidate}
                with self.assertRaises(ValueError):
                    live.native_runtime(wrong,functional=True,selected=live.RELEASE_LIFECYCLE_CASE)
            for name in request["images"]:
                wrong={**request,"images":{**request["images"],name:{"sha256":"0"*64}}}
                with self.assertRaises(ValueError):
                    live.native_runtime(wrong,functional=True,selected=live.RELEASE_LIFECYCLE_CASE)
            h3_request={"development_candidate":live.H3_RELEASE_CANDIDATE,"h3_commit":live.H3_RELEASE_COMMIT,
                        "images":{name:{"sha256":digest} for name,digest in
                        (("h3",live.H3_RELEASE_H3_SHA),("codex",live.CODEX172_SHA),
                         ("companion",live.CODEX172_COMPANION_SHA))}}
            self.assertEqual(live.native_runtime(h3_request,functional=True,selected=live.RELEASE_LIFECYCLE_CASE)[0],
                             live.H3_RELEASE_CANDIDATE)
            self.assertEqual(live.native_runtime(h3_request,functional=True,selected=live.RELEASE_HISTORY_CASE)[0],
                             live.H3_RELEASE_CANDIDATE)
            old_codex={**h3_request,"images":{**h3_request["images"],"codex":{"sha256":live.CODEX169_SHA},
                                              "companion":{"sha256":live.CODEX169_COMPANION_SHA}}}
            with self.assertRaises(ValueError):
                live.native_runtime(old_codex,functional=True,selected=live.RELEASE_LIFECYCLE_CASE)

    def test_selection_is_closed_and_never_selects_measurement_campaigns(self):
        for selected in live.FUNCTIONAL_CASES:
            self.assertEqual(live.functional_case({"cases": [selected]}), selected)
        for cases in (None, [], ["core", "worker-recovery"], ["-m2"], ["pool"], ["unknown"]):
            with self.assertRaises(ValueError):
                live.functional_case({"cases": cases})

    def test_new_runtime_requires_a_supported_case_and_complete_tuple(self):
        old={"h3_commit":live.H3_COMMIT,"images":{
            name:{"sha256":digest} for name,digest in
            (("h3",live.H3_SHA),("codex",live.CODEX_SHA),("companion",live.COMPANION_SHA))}}
        new={"development_candidate":live.CURRENT_CANDIDATE,"h3_commit":live.CURRENT_COMMIT,
             "images":{name:{"sha256":digest} for name,digest in
             (("h3",live.CURRENT_H3_SHA),("codex",live.CURRENT_CODEX_SHA),
              ("companion",live.CURRENT_COMPANION_SHA))}}
        self.assertEqual(live.native_runtime(old)[1],live.H3_COMMIT)
        self.assertEqual(live.native_runtime(new,functional=True,selected="core")[0],live.CURRENT_CANDIDATE)
        self.assertEqual(live.native_runtime(new,functional=True,selected="specialist-bootstrap")[0],live.CURRENT_CANDIDATE)
        with self.assertRaises(ValueError):
            live.native_runtime(old,functional=True,selected="specialist-bootstrap")
        with patch.object(live.subprocess,"run",side_effect=AssertionError("native process started")):
            for selected in live.FUNCTIONAL_CASES:
                if selected not in ("core","specialist-bootstrap"):
                    with self.assertRaises(ValueError):
                        live.native_runtime(new,functional=True,selected=selected)
            with self.assertRaises(ValueError):
                live.native_runtime(new)
            for candidate in ("", "unknown", None):
                with self.assertRaises(ValueError):
                    live.native_runtime({**new,"development_candidate":candidate},functional=True,selected="core")
            with self.assertRaises(ValueError):
                live.native_runtime({**new,"h3_commit":live.H3_COMMIT},functional=True,selected="core")
            for name in ("h3","codex","companion"):
                mixed={**new,"images":{**new["images"],name:old["images"][name]}}
                with self.assertRaises(ValueError):
                    live.native_runtime(mixed,functional=True,selected="core")
            with self.assertRaises(ValueError):
                live.native_runtime({**old,"images":new["images"]},functional=True,selected="core")

    def test_native_home_path_budget_refuses_overlong_gateway_socket_before_launch(self):
        live.native_gateway_path_budget("/private/tmp/gul-t14-br-12345678/home")
        with self.assertRaisesRegex(ValueError,"Unix socket path budget"):
            live.native_gateway_path_budget("/private/tmp/gul-e16-t14-gul-build-replacement-abjnlgd6/home")
        with self.assertRaises(ValueError):
            live.native_gateway_path_budget("/private/tmp/"+("가"*40)+"/home")

    def test_historical_image_is_closed_and_available_only_to_replacement(self):
        images={name:{"path":"/private/"+name,"sha256":str(i)*64}
                for i,name in enumerate(sorted(live.IMAGE_FIELDS|{"previous_gul"}))}
        request={"images":images,"previous_gul_source_commit":live.PREVIOUS_GUL_COMMIT}
        self.assertEqual(live.functional_image_names(request,"gul-build-replacement"),
                         live.IMAGE_FIELDS|{"previous_gul"})
        for selected in live.FUNCTIONAL_CASES:
            if selected!="gul-build-replacement":
                with self.assertRaises(ValueError):
                    live.functional_image_names(request,selected)
        for bad in ("", "unknown"):
            with self.assertRaises(ValueError):
                live.functional_image_names({**request,"previous_gul_source_commit":bad},
                                            "gul-build-replacement")
        for field in ("path","sha256"):
            changed={**images,"previous_gul":{**images["previous_gul"],field:images["gul"][field]}}
            with self.assertRaises(ValueError):
                live.functional_image_names({**request,"images":changed},"gul-build-replacement")
        with self.assertRaises(ValueError):
            live.functional_image_names({**request,"images":{**images,"unknown":{}}},
                                        "gul-build-replacement")
        plain={"images":{k:v for k,v in images.items() if k!="previous_gul"}}
        self.assertEqual(live.functional_image_names(plain,"core"),live.IMAGE_FIELDS)

    def test_functional_admission_keeps_its_own_schema_and_all_base_fields(self):
        with patch.object(live.subprocess, "run", side_effect=AssertionError("native command started")):
            for request in (
                {"schema": live.SCHEMA},
                {"schema": live.FUNCTIONAL_SCHEMA, "arbitrary_home_exception": True},
            ):
                with self.assertRaisesRegex(ValueError, "closed"):
                    m2_live.preflight_functional(request)
            with self.assertRaisesRegex(ValueError, "closed"):
                live.preflight({"schema": live.FUNCTIONAL_SCHEMA})

    def test_stale_marker_and_dangling_alias_refuse_the_fixture_before_execution(self):
        with tempfile.TemporaryDirectory(prefix="gul-functional-fresh-", dir="/tmp") as directory:
            home = pathlib.Path(directory).resolve()
            live.functional_fixture_unstarted(home)
            marker = home / "m2-accepted-deadline.json"
            marker.write_text("{}")
            with self.assertRaisesRegex(ValueError, "fresh"):
                live.functional_fixture_unstarted(home)
            marker.unlink()
            marker.symlink_to(home / "absent-target")
            with self.assertRaisesRegex(ValueError, "fresh"):
                live.functional_fixture_unstarted(home)

    def test_functional_dispatch_requires_the_bound_case(self):
        request = {"cases": ["worker-recovery"]}
        with patch.object(loopback, "run_native", side_effect=AssertionError("native run started")):
            with self.assertRaisesRegex(ValueError, "differs"):
                m2_loopback.run_functional_native(request, {"functional_case": "core"})

    def test_transport_preserves_base_tools_and_uses_native_faults_only_for_m2_prompts(self):
        transport = m2_loopback.FunctionalTransport({}, {}, None)
        with patch.object(loopback.Transport, "responses") as base:
            with patch.object(m2_loopback.M2Transport, "responses") as native:
                transport.responses(None, {"input": [{"role": "user", "content": "GUL_GATE_B_SECRET"}]})
                base.assert_called_once()
                native.assert_not_called()
                transport.responses(None, {"input": [{"role": "user", "content": "M2_FUNCTIONAL_ACCEPTED_DEADLINE"}]})
                self.assertEqual(base.call_count, 1)
                native.assert_called_once()

    def test_functional_policy_is_prepared_and_rechecked_without_republication(self):
        request={"workspace":"/workspace", "policy_file":"/private/policy",
                 "qualified_profile_server_key":"a"*64}
        packet={"functional_case":"core", "functional_policy_snapshot_digest":"sha256:"+"b"*64}
        commands=loopback.policy_bootstrap_commands(request,packet)
        self.assertFalse(any(command[:3]==["specialist","policy","add"] for command in commands))
        self.assertTrue(any(command[:3]==["specialist","policy","add"]
                            for command in loopback.policy_bootstrap_commands(request,{})))
        capture={"policy":{"policy_name":live.PROFILE},"snapshot_sha256":"b"*64}
        steps=[{},{"public_envelope":{"data":capture}},{"public_envelope":{"data":capture}}]
        loopback.verify_functional_policy_capture(packet,steps)
        for bad in ("c"*64, None):
            changed={"policy":{"policy_name":live.PROFILE},"snapshot_sha256":bad}
            with self.assertRaisesRegex(ValueError,"changed"):
                loopback.verify_functional_policy_capture(packet,[{},{"public_envelope":{"data":changed}}])

    def test_functional_policy_pair_is_required_before_execution(self):
        with tempfile.TemporaryDirectory(prefix="gul-functional-policy-",dir="/tmp") as directory:
            path=pathlib.Path(directory).resolve()/"provisioning.json"
            entry={"selection":{"policy_name":live.PROFILE,"policy_snapshot_digest":"sha256:"+"a"*64}}
            document={"schema":"gul.v2.provisioning-inputs/v1","inputs":[entry]}
            path.write_text(json.dumps(document))
            path.chmod(0o600)
            self.assertEqual(live.functional_policy_digest({"provisioning_file":str(path)}),"sha256:"+"a"*64)
            for selection in ({"policy_name":live.PROFILE},
                              {"policy_name":"foreign","policy_snapshot_digest":"sha256:"+"a"*64}):
                path.write_text(json.dumps({"schema":document["schema"],"inputs":[{"selection":selection}]}))
                with self.assertRaisesRegex(ValueError,"together"):
                    live.functional_policy_digest({"provisioning_file":str(path)})

    def test_functional_preflight_mode_does_not_start_a_runtime(self):
        request = {"schema": live.FUNCTIONAL_SCHEMA}
        with patch.dict(m2_live.os.environ, {"GUL_FUNCTIONAL_LIVE_REQUEST": "/private/request", "GUL_LIVE_EXECUTE": "0"}, clear=True):
            with patch.object(live, "private", return_value="/private/request"):
                with patch.object(live, "checked_json", return_value=request):
                    with patch.object(m2_live, "preflight_functional", return_value={"approval_sha256": "fixture"}):
                        with patch.object(m2_loopback, "run_functional_native", side_effect=AssertionError("native run started")):
                            with patch("sys.stdout", new=io.StringIO()) as output:
                                m2_live.functional_main()
                            self.assertEqual(json.loads(output.getvalue()), {"approval_sha256": "fixture"})


class SpecialistResultsTests(unittest.TestCase):
    def test_third_tuple_is_limited_to_new_cases_and_base_policy_stays_disabled(self):
        new={"development_candidate":live.SPECIALIST_CANDIDATE,"h3_commit":live.SPECIALIST_COMMIT,
             "images":{name:{"sha256":digest} for name,digest in
             (("h3",live.SPECIALIST_H3_SHA),("codex",live.CURRENT_CODEX_SHA),
              ("companion",live.CURRENT_COMPANION_SHA))}}
        for selected in live.SPECIALIST_CASES:
            self.assertEqual(live.native_runtime(new,functional=True,selected=selected)[0],live.SPECIALIST_CANDIDATE)
            for field in ("h3","codex","companion"):
                bad={**new,"images":{**new["images"],field:{"sha256":"0"*64}}}
                with self.assertRaises(ValueError):live.native_runtime(bad,functional=True,selected=selected)
            with self.assertRaises(ValueError):
                live.native_runtime({k:v for k,v in new.items() if k!="development_candidate"},
                                    functional=True,selected=selected)
        for selected in live.FUNCTIONAL_CASES:
            if selected not in live.SPECIALIST_CASES:
                with self.assertRaises(ValueError):live.native_runtime(new,functional=True,selected=selected)
        with self.assertRaises(ValueError):live.native_runtime(new)
        base=live.native_policy()
        self.assertEqual(live.canonical(live.functional_policy("specialist-disabled")),live.canonical(base))
        positive=live.functional_policy("specialist-results")
        self.assertEqual(live.functional_policy("specialist-queue"),positive)
        self.assertEqual(base["roles"][0]["activation_policy"],"never")
        role=positive["roles"][0]
        self.assertEqual((positive["approval_policy"],role["activation_policy"],role["allowed_access"]),
                         ("fully_delegated","keep_resident",["read_only"]))
        self.assertTrue(role["primary_may_request"])
        self.assertTrue(role["auto_approve_when_fully_delegated"])
        self.assertEqual(live.native_policy(),base)

    def test_new_carrier_bound_is_explicit_and_default_remains_small(self):
        body=SpecialistBootstrapTests().body("large","x"*20000)
        with self.assertRaises(ValueError):bootstrap.returned(body,"large")
        self.assertEqual(bootstrap.returned(body,"large",limit=512<<10),"x"*20000)
        with self.assertRaises(ValueError):bootstrap.returned(body,"large",limit=100)

    def test_strict_public_responses_reject_conflicts_and_cross_scope(self):
        import specialist_results as results
        root="019c1000-0000-7000-8000-000000000001"
        data={"kind":"context","mode":"native_only","context_ref":None,
              "allowed_role_refs":[],"scope":{"scope_kind":"orchestrated_session","scope_ref":root}}
        response={"schema":"dolgorae.consumer-control-response/v1","action":"status",
                  "ok":True,"request_id":None,"data":data}
        self.assertEqual(results.status_response(json.dumps(response),True),data["scope"])
        for change in ({"error":{}},{"ok":False},{"request_id":"foreign"}):
            with self.assertRaises(ValueError):results.status_response(json.dumps({**response,**change}),True)
        with self.assertRaises(ValueError):results.status_response(json.dumps(response),False)
        prepared={"schema":"dolgorae.managed-preparation-response/v1","operation":"prepare_provisioning",
                  "ok":True,"scope":data["scope"],"sources":{}}
        with self.assertRaises(ValueError):
            results.native_response(json.dumps({**prepared,"error":{}}),"prepare_provisioning",preparation=True)
        with self.assertRaises(ValueError):
            results.native_response(json.dumps({**prepared,"ok":False,"error":{}}),"prepare_provisioning",preparation=True)
        with self.assertRaises(ValueError):
            results.native_response(prepared,"prepare_provisioning",preparation=True)
        with self.assertRaises(ValueError):
            results.native_response(json.dumps(prepared),"prepare_assignment",preparation=True)
        with tempfile.TemporaryDirectory(prefix="gul-f7-protocol-",dir="/tmp") as directory:
            p=results.Probe({"home":directory,"cases":["specialist-results"]})
            p.scope={"scope_kind":"orchestrated_session","scope_ref":root}
            p.pending=("inline","prepare_provisioning","call")
            wrong={**prepared,"scope":{**p.scope,"scope_ref":"019c1000-0000-7000-8000-000000000002"}}
            with self.assertRaisesRegex(ValueError,"authority"):
                p.response(SpecialistBootstrapTests().body("call",json.dumps(wrong)),"inline")
            self.assertTrue((pathlib.Path(directory)/"call-raw.json").is_file())

    def test_positive_flow_reuses_actual_member_and_releases_after_two_tasks(self):
        import specialist_results as results
        root="019c1000-0000-7000-8000-000000000001"
        worker="019c1000-0000-7000-8000-000000000002"
        member="019c1000-0000-7000-8000-000000000003"
        scope={"scope_kind":"orchestrated_session","scope_ref":root}
        binding={"member_ref":member,"run_ref":worker,**scope,"role_ref":"observer",
                 "role_snapshot_digest":"sha256:"+"a"*64,"agent_configuration_digest":"sha256:"+"b"*64,
                 "state":"idle","revision":1}
        accepted={"schema":"dolgorae.accepted-task/v1","execution_intent":"read_only",
                  "admitted_model":"gpt-5.6-luna","admitted_effort":"low",
                  "role_snapshot_digest":binding["role_snapshot_digest"],
                  "agent_configuration_digest":binding["agent_configuration_digest"]}
        with tempfile.TemporaryDirectory(prefix="gul-f7-two-tasks-",dir="/tmp") as directory:
            p=results.Probe({"home":directory,"cases":["specialist-results"]})
            def body(case,call=None,value=None):
                b=SpecialistBootstrapTests().body(call,value)
                b["input"].append({"role":"user","content":"GUL_F7_PRIMARY_"+case.upper()})
                return b
            for case in ("inline","artifact"):
                item=p.next(body(case))
                operations=[]
                while item["type"]=="custom_tool_call":
                    operation=p.pending[1];operations.append(operation)
                    task={"task_ref":"task-"+case,"member_ref":member,"accepted_task_digest":"sha256:"+"c"*64,
                          "state":"completed","result_digest":"sha256:"+"d"*64,"content_availability":"available"}
                    if operation=="metadata":value=[results.NATIVE,results.CONTROL]
                    elif operation=="status":
                        value={"schema":"dolgorae.consumer-control-response/v1","action":"status",
                               "ok":True,"request_id":None,"data":{"kind":"context","mode":"native_only",
                               "context_ref":None,"allowed_role_refs":["observer"],"scope":scope}}
                    elif operation=="prepare_provisioning":
                        value={"schema":"dolgorae.managed-preparation-response/v1","operation":operation,
                               "ok":True,"scope":scope,"sources":{}}
                    elif operation=="prepare_assignment":
                        value={"schema":"dolgorae.managed-preparation-response/v1","operation":operation,
                               "ok":True,"scope":scope,"accepted_task_identity":accepted}
                    else:
                        if operation=="install_provisioning":
                            facts={"candidate":{"provisioning_ref":"provisioning:actual","installed":True,
                                                "agent_configuration_digest":binding["agent_configuration_digest"]}}
                        elif operation=="spawn_specialist":facts={"member":binding}
                        elif operation=="release_specialist":facts={"member":{**binding,"state":"released"}}
                        else:facts={"task":task}
                        effect=("accepted" if operation in ("install_provisioning","spawn_specialist","assign_specialist_task")
                                else "observed" if operation=="release_specialist" else "none")
                        value={"schema":"dolgorae.native-specialist-response/v1","operation":operation,
                               "ok":True,"facts":facts,"evidence":None,"presentation_error":None,
                               "semantic":{"schema":"dolgorae.external-specialist-response/v5",
                                           "classification":"Success","effect":effect,"operation_ref":None,"error":None}}
                        if operation=="collect_specialist_task":value["evidence"]={"result_digest":task["result_digest"]}
                        if operation=="await_specialist_task":
                            child=p.next({"input":[{"role":"user","content":"GUL_F7_TASK_"+case.upper()}]})
                            content=child["content"][0]["text"]
                            expected=("GUL_F7_SPECIALIST_INLINE" if case=="inline"
                                      else "GUL_F7_SPECIALIST_ARTIFACT:"+"λ"*600000)
                            self.assertEqual(content,expected)
                    item=p.next(body(case,item["call_id"],value if operation=="metadata" else json.dumps(value)))
                receipt=json.loads((pathlib.Path(directory)/("specialist-"+case+".json")).read_text())
                self.assertEqual(receipt["outcome"],"complete")
                self.assertEqual(receipt["task"]["task_ref"],"task-"+case)
                self.assertEqual(receipt["member"]["member_ref"],member)
                self.assertEqual("release_specialist" in operations,case=="artifact")
            self.assertEqual((p.specialist_turns,len(p.tasks)),(2,2))
            self.assertEqual(p.release["facts"]["member"]["state"],"released")

    def test_disabled_flow_never_dispatches_activation(self):
        import specialist_results as results
        with tempfile.TemporaryDirectory(prefix="gul-f7-disabled-",dir="/tmp") as directory:
            p=results.Probe({"home":directory,"cases":["specialist-disabled"]})
            def body(call=None,value=None):
                b=SpecialistBootstrapTests().body(call,value)
                b["input"].append({"role":"user","content":"GUL_F7_PRIMARY_DISABLED"})
                return b
            item=p.next(body())
            item=p.next(body(item["call_id"],[results.NATIVE,results.CONTROL]))
            status={"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":True,"request_id":None,
                    "data":{"kind":"context","mode":"native_only","context_ref":None,"allowed_role_refs":[],
                            "scope":{"scope_kind":"orchestrated_session","scope_ref":"019c1000-0000-7000-8000-000000000001"}}}
            item=p.next(body(item["call_id"],json.dumps(status)))
            self.assertIn("prepare_provisioning",item["input"])
            denied={"schema":"dolgorae.managed-preparation-response/v1","operation":"prepare_provisioning","ok":False,
                    "error":{"code":"SPECIALIST_POLICY_DENIED","effect":"none",
                             "classification":"Rejected","required_action":"fix_request",
                             "schema":"dolgorae.successor-error/v1","retry_new_key":False}}
            final=p.next(body(item["call_id"],json.dumps(denied)))
            self.assertEqual(final["type"],"message")
            receipt=json.loads((pathlib.Path(directory)/"specialist-disabled.json").read_text())
            self.assertEqual((receipt["outcome"],receipt["specialist_turns"],p.calls),("complete",0,3))
            self.assertIsNone(receipt["member"])
            self.assertIsNone(receipt["task"])


class SpecialistBootstrapTests(unittest.TestCase):
    def body(self, call_id=None, result=None):
        body={"input":[{"type":"additional_tools","tools":[{"name":"functions","tools":[
            {"type":"custom","name":"exec","description":"ALL_TOOLS","format":{"type":"grammar"}}]}]}]}
        if call_id:
            body["input"].append({"type":"custom_tool_call_output","call_id":call_id,"output":[
                {"type":"input_text","text":"Script completed\nWall time 0.1 seconds\nOutput:\n"},
                {"type":"input_text","text":json.dumps({"label":call_id,"result":result})}]})
        return body

    def native_result(self, response):
        return json.dumps(response)

    def test_missing_or_ambiguous_metadata_never_dispatches_status(self):
        with tempfile.TemporaryDirectory(prefix="gul-f7-test-",dir="/tmp") as directory:
            probe=bootstrap.Probe({"home":directory})
            self.assertEqual(probe.next(self.body())["call_id"],bootstrap.META_CALL)
            final=probe.next(self.body(bootstrap.META_CALL,[]))
            self.assertEqual(final["type"],"message")
            receipt=json.loads((pathlib.Path(directory)/"specialist-bootstrap.json").read_text())
            self.assertEqual((receipt["outcome"],receipt["status_calls"]),("not_advertised",0))
            self.assertFalse(receipt["full_f7_pass"])
            with self.assertRaises(ValueError):
                probe.next(self.body())
        for names in ([None],["foreign"],["dolgorae_specialist_consumer"]*2,
                      ["dolgorae_specialist_consumer","mcp__dolgorae__dolgorae_specialist_consumer"]):
            with self.assertRaises(ValueError):
                bootstrap.consumer_name(names)

    def test_only_one_correlated_public_context_status_can_finish(self):
        response={"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":False,
                  "request_id":None,"error":{"code":"authority_refused","phase":"authority",
                                             "effect":"not_called","recovery":"fix_request"}}
        with tempfile.TemporaryDirectory(prefix="gul-f7-test-",dir="/tmp") as directory:
            probe=bootstrap.Probe({"home":directory})
            probe.next(self.body())
            selected="dolgorae_specialist_consumer"
            call=probe.next(self.body(bootstrap.META_CALL,[selected]))
            self.assertEqual(call["call_id"],bootstrap.STATUS_CALL)
            self.assertIn("tools."+selected+"(",call["input"])
            self.assertIn(json.dumps(bootstrap.STATUS,separators=(",",":")),call["input"])
            result=self.native_result(response)
            probe.next(self.body(bootstrap.STATUS_CALL,result))
            receipt=json.loads((pathlib.Path(directory)/"specialist-bootstrap.json").read_text())
            self.assertEqual((receipt["outcome"],receipt["status_calls"]),("typed_refusal",1))
            self.assertEqual(receipt["original_native_result"],result)
            retained=json.loads((pathlib.Path(directory)/"specialist-bootstrap-status.json").read_text())
            self.assertEqual(retained,{"call_id":bootstrap.STATUS_CALL,"returned_result":result})
            with self.assertRaises(ValueError):
                bootstrap.context_outcome({"content":[{"type":"text","text":json.dumps(response)}]})
            with self.assertRaises(ValueError):
                bootstrap.context_outcome({"success":False,"contentItems":[{"type":"inputText","text":result}]})

    def test_native_only_and_delegated_are_distinct_from_refusal(self):
        for mode,reference in (("native_only",None),("delegated","opaque-context")):
            response={"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":True,
                      "request_id":None,"data":{"kind":"context","mode":mode,"context_ref":reference}}
            self.assertEqual(bootstrap.context_outcome(self.native_result(response))[0],mode)
        for response in ({}, {"schema":"dolgorae.consumer-control-response/v1","action":"inspect","ok":False},
                         {"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":False},
                         {"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":True,
                          "data":{"kind":"context","mode":"native_only","context_ref":"foreign"}}):
            with self.assertRaises(ValueError):
                bootstrap.context_outcome(self.native_result(response))

    def test_conflicting_status_envelopes_and_foreign_request_are_refused(self):
        data={"kind":"context","mode":"native_only","context_ref":None}
        error={"code":"unauthorized","phase":"authority","effect":"not_called","recovery":"fix_request"}
        success={"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":True,
                 "request_id":None,"data":data}
        failure={"schema":"dolgorae.consumer-control-response/v1","action":"status","ok":False,
                 "request_id":None,"error":error}
        for response in ({**success,"error":error},{**failure,"data":data},
                         {**failure,"request_id":"foreign-request"},
                         {**success,"data":{**data,"unexpected":True}}):
            with self.assertRaises(ValueError):
                bootstrap.context_outcome(self.native_result(response))

    def test_correlated_malformed_return_is_saved_before_json_decoding(self):
        with tempfile.TemporaryDirectory(prefix="gul-f7-test-",dir="/tmp") as directory:
            probe=bootstrap.Probe({"home":directory})
            probe.next(self.body())
            body=self.body(bootstrap.META_CALL,[])
            body["input"][-1]["output"][1]["text"]="{invalid"
            with self.assertRaises(ValueError):
                probe.next(body)
            retained=json.loads((pathlib.Path(directory)/"specialist-bootstrap-metadata-raw.json").read_text())
            self.assertEqual(retained,{"call_id":bootstrap.META_CALL,"returned_result":"{invalid"})
        with patch.object(bootstrap.os,"open",side_effect=OSError("fixture storage failed")):
            with self.assertRaises(OSError):
                bootstrap.Probe({"home":"/unused"}).retain("receipt","call",{})

    def test_protocol_failure_retains_failure_and_finishes_only_for_cleanup(self):
        with tempfile.TemporaryDirectory(prefix="gul-f7-test-",dir="/tmp") as directory:
            transport=m2_loopback.FunctionalTransport({"home":directory},{"functional_case":"specialist-bootstrap"},None)
            with patch.object(transport,"frames") as frames:
                transport.responses(None,{"input":[{"role":"user","content":"GUL_F7_BOOTSTRAP"}]})
            self.assertEqual(frames.call_args.args[2]["type"],"message")
            self.assertEqual(len(transport.failures),1)
            receipt=json.loads((pathlib.Path(directory)/"specialist-bootstrap.json").read_text())
            self.assertEqual((receipt["outcome"],receipt["status_calls"]),("protocol_failure",0))

    def test_protocol_failure_and_bad_correlation_are_never_typed_refusal(self):
        with self.assertRaises(ValueError):
            bootstrap.returned(self.body("other",{}),bootstrap.STATUS_CALL)
        duplicated=self.body(bootstrap.STATUS_CALL,{})
        duplicated["input"].append(duplicated["input"][-1])
        with self.assertRaises(ValueError):
            bootstrap.returned(duplicated,bootstrap.STATUS_CALL)
        for text in ("Script failed", "Script running", "Script completed"):
            body=self.body(bootstrap.STATUS_CALL,{})
            body["input"][-1]["output"][0]["text"]=text
            with self.assertRaises(ValueError):
                bootstrap.returned(body,bootstrap.STATUS_CALL)
        for text in ('{"same":1,"same":2}',"x"*(bootstrap.LIMIT+1)):
            with self.assertRaises(ValueError):
                bootstrap.decode(text)
        with self.assertRaises(ValueError):
            bootstrap.Probe({}).next({"input":[]})




class SpecialistQueueTests(unittest.TestCase):
    def test_active_queue_and_abort_paths_drain_before_primary_final(self):
        import specialist_results as results
        for arrival in ("early", "late"):
            for notice in ("observed", "aborted", "invalid"):
                with self.subTest(arrival=arrival, notice=notice):
                    with tempfile.TemporaryDirectory(prefix="gul-f7-queue-", dir="/tmp") as directory:
                        p = results.QueueProbe({"home": str(pathlib.Path(directory).resolve()),
                                                "cases": ["specialist-queue"]})
                        scope = {"scope_kind": "orchestrated_session",
                                 "scope_ref": "019c1000-0000-7000-8000-000000000001"}
                        member = {"member_ref": "019c1000-0000-7000-8000-000000000002",
                                  "run_ref": "019c1000-0000-7000-8000-000000000003",
                                  **scope, "role_ref": "observer", "state": "idle", "revision": 1,
                                  "role_snapshot_digest": "sha256:" + "a" * 64,
                                  "agent_configuration_digest": "sha256:" + "b" * 64}
                        accepted = {"schema": "dolgorae.accepted-task/v1", "execution_intent": "read_only",
                                    "admitted_model": "gpt-5.6-luna", "admitted_effort": "low",
                                    "role_snapshot_digest": member["role_snapshot_digest"],
                                    "agent_configuration_digest": member["agent_configuration_digest"]}
                        def body(call=None, value=None):
                            b = SpecialistBootstrapTests().body(call, value)
                            b["input"].append({"role": "user", "content": "GUL_F7_PRIMARY_QUEUE"})
                            return b
                        def response(operation, case):
                            if operation == "metadata":
                                return [results.NATIVE, results.CONTROL]
                            if operation == "status":
                                return json.dumps({"schema": "dolgorae.consumer-control-response/v1",
                                    "action": "status", "ok": True, "request_id": None,
                                    "data": {"kind": "context", "mode": "native_only", "context_ref": None,
                                             "allowed_role_refs": ["observer"], "scope": scope}})
                            if operation.startswith("prepare_"):
                                value = {"schema": "dolgorae.managed-preparation-response/v1",
                                         "operation": operation, "ok": True, "scope": scope}
                                value["sources" if operation == "prepare_provisioning" else "accepted_task_identity"] = (
                                    {} if operation == "prepare_provisioning" else accepted)
                                return json.dumps(value)
                            task = {"task_ref": "task-" + case, "member_ref": member["member_ref"],
                                    "accepted_task_digest": "sha256:" + ("c" if case == "inline" else "d") * 64,
                                    "state": "completed", "result_digest": "sha256:" + "e" * 64,
                                    "content_availability": "available"}
                            if operation == "install_provisioning":
                                facts = {"candidate": {"provisioning_ref": "actual-prepared", "installed": True,
                                         "agent_configuration_digest": member["agent_configuration_digest"]}}
                            elif operation == "spawn_specialist":
                                facts = {"member": member}
                            elif operation == "release_specialist":
                                facts = {"member": {**member, "state": "released"}}
                            else:
                                facts = {"task": task}
                                if operation == "assign_specialist_task":
                                    task["state"] = "queued"
                                if operation == "await_specialist_task":
                                    observing = p.last_step.startswith("observe-")
                                    facts["wait_timed_out"] = observing
                                    if observing:
                                        task["state"] = "running" if case == "inline" else "queued"
                            effect = ("accepted" if operation in ("install_provisioning", "spawn_specialist", "assign_specialist_task")
                                      else "observed" if operation == "release_specialist" else "none")
                            return json.dumps({"schema": "dolgorae.native-specialist-response/v1",
                                "operation": operation, "ok": True, "facts": facts,
                                "evidence": {"result_digest": task["result_digest"]} if operation == "collect_specialist_task" else None,
                                "presentation_error": None, "semantic": {"schema": "dolgorae.external-specialist-response/v5",
                                "classification": "Success", "effect": effect, "operation_ref": None, "error": None}})
                        child, errors, root_result = [], [], []
                        def run_child():
                            try:
                                child.append(p.next({"input": [{"role": "user", "content": "GUL_F7_TASK_INLINE"}]}))
                            except BaseException as error:
                                errors.append(error)
                        worker = threading.Thread(target=run_child, daemon=True)
                        self.addCleanup(p.gate.set)
                        item = p.next(body())
                        operations = []
                        b_started = False
                        while item["type"] == "custom_tool_call":
                            case, operation, call_id = p.pending
                            operations.append(operation)
                            reply = body(call_id, response(operation, case))
                            if p.last_step == "assign-a":
                                if arrival == "early":
                                    worker.start()
                                    self.assertTrue(p.first_entered.wait(timeout=2))
                                    item = p.next(reply)
                                else:
                                    waiting = threading.Event()
                                    original_wait = p.first_entered.wait
                                    def wait(timeout=None):
                                        waiting.set()
                                        return original_wait(timeout)
                                    with patch.object(p.first_entered, "wait", side_effect=wait):
                                        thread = threading.Thread(target=lambda: root_result.append(p.next(reply)), daemon=True)
                                        thread.start()
                                        self.assertTrue(waiting.wait(timeout=2))
                                        worker.start()
                                        thread.join(timeout=2)
                                        self.assertFalse(thread.is_alive(), "Primary wait blocked native entry")
                                    item = root_result.pop()
                                held = live.checked_json(pathlib.Path(directory) / "specialist-queue-held.json")
                                self.assertEqual(held["task"]["task_ref"], "task-inline")
                                self.assertTrue(held["first_native_entered"])
                                value = {"schema": "gul.native-queue-observation/v1", "request_sha256": p.request_sha,
                                         "outcome": notice if notice != "invalid" else "observed",
                                         "scope": scope, "member_ref": member["member_ref"], "run_ref": member["run_ref"]}
                                if notice == "invalid":
                                    value["request_sha256"] = "foreign"
                                p.retain("specialist-queue-" + ("abort" if notice == "aborted" else "observed") + ".json", value)
                            else:
                                item = p.next(reply)
                            if p.last_step == "await-a" and not b_started:
                                worker.join(timeout=2)
                                self.assertFalse(worker.is_alive(), "A gate remained held after queue observation")
                                self.assertFalse(errors, errors)
                                p.next({"input": [{"role": "user", "content": "GUL_F7_TASK_ARTIFACT"}]})
                                b_started = True
                        self.assertEqual(p.specialist_turns, 2)
                        self.assertEqual(p.release["facts"]["member"]["state"], "released")
                        self.assertEqual(operations[-1], "release_specialist")
                        proof = live.checked_json(pathlib.Path(directory) / "specialist-queue-order.json")
                        self.assertEqual([e["kind"] for e in proof["events"]],
                                         ["a-entered", "b-queued-observed", "gate-released", "b-entered"])
                        self.assertEqual(bool(proof["failures"]), notice != "observed")
                        self.assertEqual(proof["environment_observation"], "observed" if notice == "observed"
                                         else "aborted" if notice == "aborted" else None)
                        # A semantic observation failure does not erase the real
                        # completed Task and release proof used by owned teardown.
                        final = live.checked_json(pathlib.Path(directory) / "specialist-queue-artifact.json")
                        self.assertEqual((final["outcome"], final["release"]["facts"]["member"]["state"]),
                                         ("complete", "released"))

    def test_shutdown_unblocks_only_owned_gate_and_preserves_failure(self):
        import specialist_results as results
        p = results.QueueProbe({"home": "/unused", "cases": ["specialist-queue"]})
        worker = threading.Thread(target=lambda: p.native_turn("inline"), daemon=True)
        self.addCleanup(p.gate.set)
        worker.start()
        self.assertTrue(p.first_entered.wait(timeout=2))
        p.stop()
        worker.join(timeout=2)
        self.assertFalse(worker.is_alive())
        self.assertIn("shutdown_before_queue_release", p.failures)
        self.assertEqual(len(p.issued), 1)

    def test_missing_ack_latches_failure_and_never_claims_observed(self):
        import specialist_results as results
        with tempfile.TemporaryDirectory(prefix="gul-f7-queue-ack-", dir="/tmp") as directory:
            p = results.QueueProbe({"home": directory, "cases": ["specialist-queue"]})
            p.observe_ack(budget=0)
            self.assertIsNone(p.ack)
            self.assertEqual(p.failures, ["environment_notice_missing"])

if __name__ == "__main__":
    unittest.main()
