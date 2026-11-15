import copy
import hashlib
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.dont_write_bytecode = True

PROVISION_FIX_NATIVE = pathlib.Path(__file__).resolve().parent
for p in (PROVISION_FIX_NATIVE,):
    p_str = str(p)
    while p_str in sys.path:
        sys.path.remove(p_str)
    sys.path.insert(0, p_str)

import live
import m2_live
import m2_loopback
import m2_provisioning


def make_synthetic_capture_snapshot(home_dir: str, codex_home: str, server_key: str = "a" * 64) -> dict:
    common_bytes = m2_provisioning.COMMON_TEMPLATE_BYTES
    role_bytes = m2_provisioning.GENERAL_TEMPLATE_BYTES
    role_snapshot = {
        "schema": m2_provisioning.ROLE_SNAPSHOT_SCHEMA,
        "role_body": m2_provisioning.content_reference(role_bytes),
        "dependencies": [],
        "selected_guidance": [],
    }
    role_snapshot_digest = m2_provisioning.domain_digest(role_snapshot)
    instruction_identity = {
        "schema": m2_provisioning.INSTRUCTION_IDENTITY_SCHEMA,
        "core_version": 2,
        "core": m2_provisioning.content_reference(m2_provisioning.CORE_INSTRUCTION_BYTES),
        "common": m2_provisioning.content_reference(common_bytes),
        "role_snapshot_digest": role_snapshot_digest,
        "dependency_order": [],
        "guidance_order": [],
        "composition_version": m2_provisioning.COMPOSITION_VERSION,
        "composition": m2_provisioning.content_reference(
            b"\n\n".join([m2_provisioning.CORE_INSTRUCTION_BYTES, common_bytes, role_bytes])
        ),
    }
    instruction_identity_digest = m2_provisioning.domain_digest(instruction_identity)

    profile_binding = {
        "definition": {
            "argv": ["/private/tmp/codex-bin"],
            "codex_home": codex_home,
            "environment": {"LANG": "C", "LC_ALL": "C", "PATH": "/usr/bin:/bin:/usr/sbin:/sbin"},
            "native_subagents": "enabled",
        },
        "launch_snapshot": {
            "canonical_codex_home": codex_home,
            "derived_launch_cwd": f"{home_dir}/.dolgorae/profiles/{server_key}",
            "sanitized_environment": {
                "CODEX_HOME": codex_home,
                "LANG": "C",
                "LC_ALL": "C",
                "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            },
            "server_key": server_key,
        },
        "profile_name": live.PROFILE,
    }
    binding_digest = m2_provisioning.sha256_prefixed(m2_provisioning.canonical_json_bytes(profile_binding))

    admitted = {
        "schema": m2_provisioning.ADMITTED_CONFIG_SCHEMA,
        "profile_name": live.PROFILE,
        "profile_binding_digest": binding_digest,
        "role_name": "general",
        "purpose_kind": "interactive",
        "purpose_label": None,
        "execution_lane": "dedicated",
        "requested_access": "canonical_workspace_write",
        "required_assurance": "best_effort_personal_alpha",
        "required_capabilities": [],
        "model": None,
        "effort": None,
        "native_subagent_policy": "enabled",
        "instruction_identity_digest": instruction_identity_digest,
    }
    return {
        "schema": m2_provisioning.CAPTURE_SNAPSHOT_SCHEMA,
        "profile": live.PROFILE,
        "admitted": admitted,
        "profile_binding": profile_binding,
        "common": {"body": common_bytes.decode("utf-8")},
        "role": {"name": "general", "body": role_bytes.decode("utf-8")},
    }


class M2ProvisioningAndPreludeTests(unittest.TestCase):
    def setUp(self):
        self.tmp_parent = pathlib.Path(tempfile.mkdtemp(prefix="gul-m2-prov-test-", dir="/private/tmp"))
        os.chmod(self.tmp_parent, 0o700)

    def tearDown(self):
        import shutil

        shutil.rmtree(self.tmp_parent, ignore_errors=True)

    def _ws_id(self, seed: str) -> str:
        return hashlib.sha256(seed.encode("utf-8")).hexdigest()

    def test_native_policy_selection_binds_the_actual_capture_pair(self):
        home, codex = str(self.tmp_parent / "home"), str(self.tmp_parent / "codex")
        snapshot = make_synthetic_capture_snapshot(home, codex)
        args = {"workspace_path": str(self.tmp_parent / "workspace"),
                "expected_workspace_id": self._ws_id("policy")}
        capture = {"policy": {"policy_name": live.PROFILE}, "snapshot_sha256": "a" * 64}
        entry = m2_provisioning.convert_capture_snapshot_to_provisioning_entry(
            snapshot, policy_capture=capture, **args)
        self.assertEqual(entry["selection"]["policy_name"], live.PROFILE)
        self.assertEqual(entry["selection"]["policy_snapshot_digest"], "sha256:" + "a" * 64)
        for bad in ({}, {"policy": {"policy_name": "foreign"}, "snapshot_sha256": "a" * 64},
                    {"policy": {"policy_name": live.PROFILE}, "snapshot_sha256": "bad"}):
            with self.assertRaisesRegex(ValueError, "Policy capture"):
                m2_provisioning.convert_capture_snapshot_to_provisioning_entry(
                    snapshot, policy_capture=bad, **args)

    def test_assemble_13_provisioning_entries_and_verify_coverage(self):
        primary_home = str(self.tmp_parent / "home")
        primary_codex = str(self.tmp_parent / "codex")
        sec_home = str(self.tmp_parent / "secondary-home")
        sec_codex = str(self.tmp_parent / "secondary-home" / "codex")
        leg_home = str(self.tmp_parent / "legacy-home")
        leg_codex = str(self.tmp_parent / "legacy-home" / "codex")

        prim_snap = make_synthetic_capture_snapshot(primary_home, primary_codex, "1" * 64)
        sec_snap = make_synthetic_capture_snapshot(sec_home, sec_codex, "2" * 64)
        leg_snap = make_synthetic_capture_snapshot(leg_home, leg_codex, "3" * 64)

        primary_ws = {
            "absolute_path": str(self.tmp_parent / "workspace"),
            "expected_workspace_id": self._ws_id("primary"),
        }
        pool_ws = [
            {
                "absolute_path": str(self.tmp_parent / f"pool-workspace-{idx:02d}"),
                "expected_workspace_id": self._ws_id(f"pool-{idx}"),
            }
            for idx in range(1, 11)
        ]
        sec_ws = {
            "absolute_path": str(self.tmp_parent / "secondary-workspace"),
            "expected_workspace_id": self._ws_id("secondary"),
        }
        leg_ws = {
            "absolute_path": str(self.tmp_parent / "legacy-workspace"),
            "expected_workspace_id": self._ws_id("legacy"),
        }

        doc = m2_provisioning.assemble_m2_provisioning_inputs(
            primary_snapshot=prim_snap,
            primary_workspace=primary_ws,
            pool_workspaces=pool_ws,
            secondary_snapshot=sec_snap,
            secondary_workspace=sec_ws,
            legacy_snapshot=leg_snap,
            legacy_workspace=leg_ws,
            primary_home=primary_home,
            primary_codex_home=primary_codex,
            secondary_home=sec_home,
            secondary_codex_home=sec_codex,
            legacy_home=leg_home,
            legacy_codex_home=leg_codex,
        )
        self.assertEqual(doc["schema"], m2_provisioning.PROVISIONING_SCHEMA)
        self.assertEqual(len(doc["inputs"]), 13)
        accesses = {entry["workspace"]["absolute_path"]:
                    entry["selection"]["configuration"]["requested_access"]
                    for entry in doc["inputs"]}
        self.assertEqual(accesses[sec_ws["absolute_path"]], "CREATION_MODE_READ_ONLY")
        self.assertEqual(accesses[primary_ws["absolute_path"]], "CREATION_MODE_WRITABLE")
        self.assertEqual(accesses[leg_ws["absolute_path"]], "CREATION_MODE_WRITABLE")
        secondary = next(entry for entry in doc["inputs"]
                         if entry["workspace"]["absolute_path"] == sec_ws["absolute_path"])
        read_config = dict(sec_snap["admitted"])
        read_config["requested_access"] = "read_only"
        self.assertEqual(secondary["selection"]["agent_configuration_digest"],
                         m2_provisioning.domain_digest(read_config))

        request = {
            "workspace": primary_ws["absolute_path"],
            "pool_workspaces": [w["absolute_path"] for w in pool_ws],
            "secondary_handoff": {"workspace": sec_ws["absolute_path"]},
            "legacy_seed": {"seed_workspace": leg_ws["absolute_path"]},
        }
        ws_map = m2_provisioning.verify_provisioning_coverage_for_request(
            request,
            doc,
            expected_secondary_workspace_id=sec_ws["expected_workspace_id"],
            expected_legacy_workspace_id=leg_ws["expected_workspace_id"],
        )
        self.assertEqual(len(ws_map), 13)
        self.assertEqual(ws_map[leg_ws["absolute_path"]], leg_ws["expected_workspace_id"])

        # Reject cloned primary binding for secondary or legacy root (C-F6).
        with self.assertRaisesRegex(ValueError, "distinct profile_binding_digest"):
            m2_provisioning.assemble_m2_provisioning_inputs(
                primary_snapshot=prim_snap,
                primary_workspace=primary_ws,
                pool_workspaces=pool_ws,
                secondary_snapshot=prim_snap,
                secondary_workspace=sec_ws,
                legacy_snapshot=leg_snap,
                legacy_workspace=leg_ws,
            )

        # Reject missing pool workspace entry (C-F3).
        truncated_doc = copy.deepcopy(doc)
        truncated_doc["inputs"] = truncated_doc["inputs"][1:]
        with self.assertRaisesRegex(ValueError, "requires at least 13"):
            m2_provisioning.verify_provisioning_coverage_for_request(request, truncated_doc)

    def test_isolated_root_and_instruction_templates_without_workspace_init(self):
        primary_codex = self.tmp_parent / "primary-codex"
        primary_codex.mkdir(mode=0o700)
        cfg = primary_codex / "config.toml"
        cfg.write_bytes(b'model = "gpt-5.6-luna"\n')
        os.chmod(cfg, 0o600)

        leg_home = self.tmp_parent / "legacy-home"
        leg_home.mkdir(mode=0o700)
        codex_dir, obs_dir, tmp_dir = m2_provisioning.ensure_isolated_root_codex_and_tmp(leg_home, primary_codex)
        self.assertEqual(codex_dir, leg_home / "codex")
        self.assertEqual(obs_dir, leg_home / "observer-codex")
        self.assertEqual(tmp_dir, leg_home / "tmp")
        self.assertEqual((codex_dir / "config.toml").read_bytes(), b'model = "gpt-5.6-luna"\n')

        m2_provisioning.ensure_instruction_templates_without_workspace_init(leg_home)
        self.assertTrue((leg_home / ".dolgorae" / "home" / "AGENTS.md").is_file())
        self.assertTrue((leg_home / ".dolgorae" / "roles" / "general" / "AGENTS.md").is_file())
        self.assertTrue((leg_home / ".dolgorae" / "roles" / "reviewer" / "AGENTS.md").is_file())
        self.assertFalse((leg_home / ".dolgorae" / "workspaces").exists())

    def test_profile_census_scopes_global_metadata_to_current_home_and_live_identity(self):
        prefix = "/private/tmp/isolated-home/.dolgorae"
        own = {"profile": live.OBSERVER_PROFILE, "verdict": "owned", "owner_root": prefix + "/profiles/key"}
        unknown = {**own, "verdict": "unknown"}
        observed = {"candidates": [own, unknown, {**own, "verdict": "absent"},
                                  {**own, "owner_root": prefix + "-other/profiles/key"},
                                  {**own, "owner_root": "/private/tmp/another-home/.dolgorae/profiles/key"}]}
        self.assertEqual(m2_loopback._private_profile_candidates(observed, {"DOLGORAE_HOME": prefix},
                                                                 live.OBSERVER_PROFILE), [own, unknown])

    def test_policy_retry_reuses_only_identical_compiled_policy(self):
        expected = {"policy": {"policy_name": live.PROFILE}, "role_captures": [], "snapshot_sha256": "a" * 64}
        for existing, should_add, fails in (([], True, False), ([expected], False, False),
                                          ([{**expected, "snapshot_sha256": "b" * 64}], False, True)):
            calls = []
            def step(_binary, args, *_rest):
                calls.append(args[2])
                return {"items": existing} if args[2] == "list" else expected
            with mock.patch.object(m2_loopback, "_run_checked_h3_step", side_effect=step):
                if fails:
                    with self.assertRaisesRegex(ValueError, "differs"):
                        m2_loopback._ensure_private_policy("h3", "workspace", "policy", {}, "cwd", [], "receipt")
                else:
                    m2_loopback._ensure_private_policy("h3", "workspace", "policy", {}, "cwd", [], "receipt")
            self.assertEqual("add" in calls, should_add)

    def test_pool_workload_configuration_is_explicit_and_existing_choices_are_preserved(self):
        home = self.tmp_parent / "pool-home"
        home.mkdir(mode=0o700)
        (home / ".dolgorae").mkdir(mode=0o700)
        result = m2_provisioning.ensure_pool_configuration(home, 10)
        config_path = pathlib.Path(result["path"])
        self.assertEqual(config_path.stat().st_mode & 0o777, 0o600)
        self.assertEqual(result["configuration"]["dedicated_generation_cap"], 10)
        self.assertEqual(result["configuration"]["readonly_server_limit"], 1)
        before = config_path.read_bytes()
        self.assertEqual(m2_provisioning.ensure_pool_configuration(home, 10), result)
        with self.assertRaisesRegex(ValueError, "existing operator"):
            m2_provisioning.ensure_pool_configuration(home, 8)
        self.assertEqual(config_path.read_bytes(), before)
        for cap in (0, 33, True):
            with self.assertRaises(ValueError):
                m2_provisioning.pool_configuration_for_workload(cap)

    def test_seed_legacy_v013_isolation_stop_check_and_receipt_reuse(self):
        seed_home = self.tmp_parent / "legacy-home"
        seed_ws = self.tmp_parent / "legacy-workspace"
        prim_codex = self.tmp_parent / "codex"
        for d in (seed_home, seed_ws, prim_codex):
            d.mkdir(mode=0o700)
        cfg = prim_codex / "config.toml"
        cfg.write_bytes(b'model = "gpt-5.6-luna"\ncli_auth_credentials_store = "file"\n')
        os.chmod(cfg, 0o600)

        v013_bin = self.tmp_parent / "dolgorae-v0.1.3"
        v013_bin.write_bytes(b"fake-v013")
        os.chmod(v013_bin, 0o700)
        fake_v013_sha = live.digest(v013_bin)

        manifest_path = self.tmp_parent / "legacy-manifest.json"
        manifest_path.write_text('{"schema":"gul.native-prepared-input/v1"}', encoding="utf-8")
        os.chmod(manifest_path, 0o600)
        receipt_path = seed_home / "m2-legacy-seed-receipt.json"

        request = {
            "codex_home": str(prim_codex),
            "images": {
                "legacy_v013": {"path": str(v013_bin), "sha256": fake_v013_sha},
                "codex": {"path": "/private/tmp/codex-bin", "sha256": "c" * 64},
            },
            "legacy_seed": {
                "source_commit": m2_live.V013_SOURCE_COMMIT,
                "prepared_input_manifest": str(manifest_path),
                "seed_workspace": str(seed_ws),
                "seed_home": str(seed_home),
                "seed_receipt_path": str(receipt_path),
                "seed_specs": [
                    {
                        "label": "legacy_idle_recoverable",
                        "profile_name": live.PROFILE,
                        "control_mode": "direct-interactive",
                        "execution_lane": "dedicated",
                        "required_assurance": "best-effort-personal-alpha",
                        "purpose": "interactive",
                        "idempotency_key": "m2-v013-seed-run-1",
                        "expected_compatibility": "RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE",
                    }
                ],
                "migration_backup_glob": ".gul-migration-v12-*.sqlite",
            },
        }

        ws_id = self._ws_id("legacy-seeded-ws")
        observed_calls = []

        def fake_run(cmd, env=None, cwd=None, **_kwargs):
            observed_calls.append((list(cmd), dict(env or {}), cwd))
            if cmd[1] == "init":
                data = {"workspace_id": ws_id, "canonical_path": str(seed_ws)}
                schema_ver = 2
            elif cmd[1:3] == ["profile", "list"]:
                data = {"profiles": []}
                schema_ver = 2
            elif cmd[1:3] == ["profile", "show"]:
                data = {"argv": [request["images"]["codex"]["path"]], "codex_home": str(seed_home / "codex"),
                        "environment": {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "C", "LC_ALL": "C"},
                        "native_subagents": "enabled"}
                schema_ver = 2
            elif cmd[1:4] == ["profile", "server", "status"]:
                data = {"lifecycle": "stopped", "state": None, "server_key": "d" * 64}
                schema_ver = 2
            elif cmd[1:4] == ["operator", "credential", "initialize"]:
                operator = pathlib.Path(cmd[cmd.index("--output") + 1])
                operator.write_text("{}")
                operator.chmod(0o600)
                data = {}
                schema_ver = 2
            elif cmd[1:3] == ["profile", "add"]:
                data = {"profile": live.PROFILE}
                schema_ver = 2
            elif cmd[1:4] == ["profile", "server", "start"]:
                self.assertNotIn(b"cli_auth_credentials_store", (seed_home / "codex" / "config.toml").read_bytes())
                data = {"started": True}
                schema_ver = 2
            elif cmd[1:4] == ["controller", "credential", "create"]:
                out_idx = cmd.index("--output") + 1
                c_path = pathlib.Path(cmd[out_idx])
                c_path.write_text('{"controller_id":"ctrl-v013-1","kind":"interactive_client","instance_id":"m2-v013-seed-client","subject_id":"m2-v013-seed-subject"}', encoding="utf-8")
                os.chmod(c_path, 0o600)
                data = {"controller": {"controller_id": "ctrl-v013-1", "generation": 1}}
                schema_ver = 2
            elif cmd[1] == "run":
                data = {
                    "run_id": "0196ed00-0000-7000-8000-000000000001",
                    "workspace_id": ws_id,
                    "controller": {"controller_id": "ctrl-v013-1", "generation": 1},
                    "state": "idle",
                    "state_variant": "idle",
                }
                schema_ver = 2
            elif cmd[1:4] == ["profile", "server", "stop"]:
                self.assertEqual(cmd[5:], ["--operator-file", str(seed_home / "v013-operator-carrier.json"), "--interrupt", "--confirm-server-key", "d" * 64])
                data = {"stopped": True}
                schema_ver = 2
            else:
                raise AssertionError(f"unexpected command: {cmd}")
            stdout = json.dumps({"schema_version": schema_ver, "ok": True, "data": data})
            return subprocess.CompletedProcess(cmd, 0, stdout=stdout, stderr="")

        with mock.patch.object(m2_live, "V013_EXECUTABLE_SHA", fake_v013_sha), mock.patch.object(
            subprocess, "run", side_effect=fake_run
        ):
            receipt = m2_loopback.seed_legacy_v013_records(request, packet=None)
            self.assertTrue(receipt["profile_server_stopped"])
            self.assertEqual((seed_home / "codex" / "config.toml").read_bytes(), cfg.read_bytes())
            self.assertEqual(receipt["seed_codex_home"], str(seed_home / "codex"))
            self.assertEqual(receipt["seed_tmpdir"], str(seed_home / "tmp"))
            self.assertEqual(receipt["workspace_id"], ws_id)

            # Verify `profile add --codex-home` received isolated seed_home/codex, not primary codex_home.
            profile_add_call = [c for c in observed_calls if c[0][1:3] == ["profile", "add"]][0]
            codex_arg_idx = profile_add_call[0].index("--codex-home") + 1
            self.assertEqual(profile_add_call[0][codex_arg_idx], str(seed_home / "codex"))
            self.assertEqual(profile_add_call[1]["HOME"], str(seed_home))
            self.assertEqual(profile_add_call[1]["TMPDIR"], str(seed_home / "tmp"))
            self.assertEqual(profile_add_call[1]["CODEX_HOME"], str(seed_home / "codex"))

            # Verify validate_or_reuse_legacy_v013_seed_receipt reuses the receipt without re-invoking subprocess.run.
            call_count_before = len(observed_calls)
            reused = m2_loopback.validate_or_reuse_legacy_v013_seed_receipt(request, packet=None)
            self.assertEqual(len(observed_calls), call_count_before)
            self.assertEqual(reused["workspace_id"], ws_id)

        # Verify explicit failure when `profile server stop` fails in finally (C-F5).
        receipt_path.unlink()

        def fake_run_stop_fails(cmd, env=None, cwd=None, **_kwargs):
            if cmd[1:4] == ["profile", "server", "stop"]:
                return subprocess.CompletedProcess(cmd, 1, stdout=json.dumps({"schema_version": 2, "ok": False, "error": {"code": "STOP_FAILED"}}), stderr="")
            return fake_run(cmd, env=env, cwd=cwd)

        with mock.patch.object(m2_live, "V013_EXECUTABLE_SHA", fake_v013_sha), mock.patch.object(
            subprocess, "run", side_effect=fake_run_stop_fails
        ):
            with self.assertRaisesRegex(ValueError, "published v0.1.3 seed command failed.*stop"):
                m2_loopback.seed_legacy_v013_records(request, packet=None)



if __name__ == "__main__":
    unittest.main()
