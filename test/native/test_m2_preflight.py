import hashlib
import json
import os
import pathlib
import plistlib
import pwd
import sys
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))
import live as gate_b_live
import m2_live


def write_private_file(path: pathlib.Path, content: bytes, executable: bool = False) -> str:
    path.parent.mkdir(parents=True, exist_ok=True)
    cur = path.parent
    while str(cur).startswith("/private/tmp/") and cur != pathlib.Path("/private/tmp"):
        os.chmod(cur, 0o700)
        cur = cur.parent
    path.write_bytes(content)
    os.chmod(path, 0o700 if executable else 0o600)
    return hashlib.sha256(content).hexdigest()


class M2PreflightAndClockTests(unittest.TestCase):
    def setUp(self):
        self._orig_h3 = m2_live.H3_SHA
        self._orig_gate_h3 = gate_b_live.H3_SHA
        self._orig_sec = m2_live.TASK093_H3_SHA
        self._orig_v013_exe = m2_live.V013_EXECUTABLE_SHA
        self._orig_codex = m2_live.CODEX_SHA
        self._orig_gate_codex = gate_b_live.CODEX_SHA
        self._orig_comp = m2_live.COMPANION_SHA
        self._orig_gate_comp = gate_b_live.COMPANION_SHA
        self._env_backup = dict(os.environ)
        for k in gate_b_live.forbidden_environment(os.environ):
            os.environ.pop(k, None)

    def tearDown(self):
        m2_live.H3_SHA = self._orig_h3
        gate_b_live.H3_SHA = self._orig_gate_h3
        m2_live.TASK093_H3_SHA = self._orig_sec
        m2_live.V013_EXECUTABLE_SHA = self._orig_v013_exe
        m2_live.CODEX_SHA = self._orig_codex
        gate_b_live.CODEX_SHA = self._orig_gate_codex
        m2_live.COMPANION_SHA = self._orig_comp
        gate_b_live.COMPANION_SHA = self._orig_gate_comp
        os.environ.clear()
        os.environ.update(self._env_backup)

    def _build_fixture_request(self, root: pathlib.Path) -> dict:
        os.chmod(root, 0o700)
        pool_workspaces = [str(root / f"pool-workspace-{idx:02d}") for idx in range(1, 11)]
        for sub in (
            "home",
            "tmp",
            "codex",
            "observer-codex",
            "data",
            "workspace",
            "secondary-home",
            "secondary-workspace",
            "legacy-home",
            "legacy-workspace",
            *(f"pool-workspace-{idx:02d}" for idx in range(1, 11)),
        ):
            d = root / sub
            d.mkdir(parents=True, exist_ok=True)
            os.chmod(d, 0o700)

        ports = {"gul": 19423, "responses": 19424, "mcp": 19425}
        toml_body = (
            'model = "gpt-5.6-luna"\n'
            'model_reasoning_effort = "low"\n'
            'model_provider = "gul_native_fixture"\n'
            'cli_auth_credentials_store = "file"\n'
            "[model_providers.gul_native_fixture]\n"
            'name = "Gul Native Fixture"\n'
            f'base_url = "http://127.0.0.1:{ports["responses"]}/v1"\n'
            'wire_api = "responses"\n'
            "requires_openai_auth = false\n"
            "supports_websockets = false\n"
            "request_max_retries = 0\n"
            "stream_max_retries = 0\n"
            "[mcp_servers.fixture]\n"
            f'url = "http://127.0.0.1:{ports["mcp"]}/mcp"\n'
            'default_tools_approval_mode = "approve"\n'
            "[features]\n"
            "plugins = false\n"
            "shell_snapshot = false\n"
            "request_permissions_tool = true\n"
            "tool_search_always_defer_mcp_tools = false\n"
        ).encode()
        write_private_file(root / "codex/config.toml", toml_body)
        write_private_file(root / "observer-codex/config.toml", toml_body)

        carrier_path = root / "operator-carrier.json"
        write_private_file(carrier_path, b'{"kind":"operator"}')
        policy_path = root / "policy.json"
        write_private_file(policy_path, json.dumps(gate_b_live.native_policy()).encode())
        prov_path = root / "provisioning-input.json"
        write_private_file(prov_path, b'{"schema":"gul.v2.provisioning-inputs/v1","inputs":[]}')

        images = {}
        for name in ("gul", "h3", "secondary_h3", "legacy_v013", "codex", "companion", "driver"):
            p = root / "bin" / name
            sha = write_private_file(p, f"#!/bin/sh\n# {name}\n".encode(), executable=True)
            images[name] = {"path": str(p), "sha256": sha}

        m2_live.H3_SHA = gate_b_live.H3_SHA = images["h3"]["sha256"]
        m2_live.TASK093_H3_SHA = images["secondary_h3"]["sha256"]
        m2_live.V013_EXECUTABLE_SHA = images["legacy_v013"]["sha256"]
        m2_live.CODEX_SHA = gate_b_live.CODEX_SHA = images["codex"]["sha256"]
        m2_live.COMPANION_SHA = gate_b_live.COMPANION_SHA = images["companion"]["sha256"]

        prepared_manifest = root / "legacy-artifact-prepared.json"
        write_private_file(
            prepared_manifest,
            json.dumps(
                {
                    "schema": "gul.native-prepared-input/v1",
                    "source": "/Users/draccoon/.local/bin/dolgorae",
                    "frozen": images["legacy_v013"]["path"],
                    "sha256": images["legacy_v013"]["sha256"],
                    "bytes": 24,
                    "uid": os.getuid(),
                    "published_version": "0.1.3",
                    "release_source": m2_live.V013_SOURCE_COMMIT,
                    "authority": "contract/dependency-lock.json release.executable.sha256 exact match",
                    "execution": "not executed; isolated provider-produced seed commands and operation-time approval still due",
                    "borrowed_original": "retain untouched",
                }
            ).encode(),
        )

        runtime = {}
        for name in ("node", "playwright_cli", "chrome"):
            path = root / "browser" / name / "bin"
            sha = write_private_file(path, ("fixture-" + name).encode(), executable=True)
            runtime[name] = {"path": str(path), "sha256": sha, "version": "fixture-v1"}
        write_private_file(pathlib.Path(runtime["playwright_cli"]["path"]).parent / "package.json",
                           b'{"version":"fixture-v1"}')
        write_private_file(pathlib.Path(runtime["chrome"]["path"]).parent.parent / "Info.plist",
                           plistlib.dumps({"CFBundleShortVersionString": "fixture-v1"}))
        python_path = pathlib.Path(sys.executable).resolve(strict=True)
        runtime["python"] = {
            "path": str(python_path),
            "sha256": gate_b_live.digest(python_path),
            "version": f"{sys.version_info.major}.{sys.version_info.minor}.{sys.version_info.micro}",
        }
        account = pwd.getpwuid(os.getuid())
        return {
            "schema": "gul.native-m2-request/v1",
            "gul_revision": "e65fea859de61381cc8ef575c398642a07622351",
            "run_root": str(root),
            "home": str(root / "home"),
            "tmpdir": str(root / "tmp"),
            "codex_home": str(root / "codex"),
            "observer_codex_home": str(root / "observer-codex"),
            "account_environment": {
                "HOME": account.pw_dir,
                "USER": account.pw_name,
                "LOGNAME": account.pw_name,
                "SHELL": account.pw_shell,
                "TMPDIR": os.confstr(65537),
            },
            "data": str(root / "data"),
            "workspace": str(root / "workspace"),
            "pool_workspaces": pool_workspaces,
            "operator_file": str(carrier_path),
            "policy_file": str(policy_path),
            "provisioning_file": str(prov_path),
            "qualified_profile_server_key": "a" * 64,
            "isolated_profile_server_keys": {scope: {role: "b" * 64 for role in ("primary", "observer")}
                                              for scope in ("secondary", "legacy")},
            "images": images,
            "browser_runtime": runtime,
            "ports": ports,
            "secondary_handoff": {
                "source_commit": m2_live.TASK093_H3_COMMIT,
                "home": str(root / "secondary-home"),
                "workspace": str(root / "secondary-workspace"),
                "gul_rc_admission_widened": False,
                "boundaries": [
                    "busy_refusal_without_duplicate_run",
                    "safe_idle_handoff_and_retained_receipt",
                ],
            },
            "legacy_seed": {
                "source_commit": m2_live.V013_SOURCE_COMMIT,
                "prepared_input_manifest": str(prepared_manifest),
                "seed_workspace": str(root / "legacy-workspace"),
                "seed_home": str(root / "legacy-home"),
                "seed_receipt_path": str(root / "legacy-home" / "m2-legacy-seed-receipt.json"),
                "seed_specs": [
                    {
                        "label": "legacy-v013-migrated-verified",
                        "profile_name": gate_b_live.PROFILE,
                        "control_mode": "direct-interactive",
                        "execution_lane": "dedicated",
                        "required_assurance": "best-effort-personal-alpha",
                        "purpose": "implementation",
                        "idempotency_key": "m2-legacy-v013-seed-1",
                        "expected_compatibility": "RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE",
                    }
                ],
                "migration_backup_glob": ".gul-migration-v12-*.sqlite",
            },
            "workload": {
                "active_sessions": 10,
                "browser_clients": 3,
                "watched_sessions_per_client": 2,
                "provider_stream_cap": 6,
                "synthetic_closed_rows": 500,
                "warmup_seconds": 30,
                "measured_duration_seconds": 600,
                "large_timeline_min_turns": 30,
                "large_timeline_target_items": 500,
                "budgets_ms": {
                    "warm_get_run_p95": 50,
                    "warm_profile_p95": 50,
                    "warm_aggregate_p95": 100,
                    "focused_answer_paint_upper": 1000,
                    "focused_approval_paint_upper": 1000,
                    "background_status_convergence_max": 10000,
                },
            },
        }

    def test_preflight_m2_builds_deterministic_packet_without_circular_preaccepted_runs(self):
        with tempfile.TemporaryDirectory(dir="/private/tmp", prefix="gul-m2-test-") as tmp:
            root = pathlib.Path(tmp).resolve(strict=True)
            req = self._build_fixture_request(root)
            pkt1 = m2_live.preflight_m2(req)
            pkt2 = m2_live.preflight_m2(req)
            self.assertEqual(pkt1["approval_sha256"], pkt2["approval_sha256"])
            self.assertEqual(pkt1["schema"], "gul.native-m2-effect-packet/v1")
            self.assertEqual(pkt1["secondary_h3_commit"], m2_live.TASK093_H3_COMMIT)
            self.assertEqual(pkt1["legacy_v013_commit"], m2_live.V013_SOURCE_COMMIT)
            self.assertEqual(len(pkt1["pool_workspaces"]), 10)
            self.assertEqual(pkt1["argv"].count("--workspace-root"), 11)
            self.assertTrue((root / "legacy-home" / "m2-legacy-seed-receipt.json").exists() is False)

    def test_preflight_m2_rejects_widened_rc_admission_or_circular_run_id_or_invalid_pool_workspaces(self):
        with tempfile.TemporaryDirectory(dir="/private/tmp", prefix="gul-m2-test-") as tmp:
            root = pathlib.Path(tmp).resolve(strict=True)
            req = self._build_fixture_request(root)

            bad_rc = json.loads(json.dumps(req))
            bad_rc["secondary_handoff"]["gul_rc_admission_widened"] = True
            with self.assertRaisesRegex(ValueError, "never be widened"):
                m2_live.preflight_m2(bad_rc)

            bad_legacy = json.loads(json.dumps(req))
            bad_legacy["legacy_seed"]["seed_specs"][0]["run_id"] = "preaccepted-circular-id"
            with self.assertRaisesRegex(ValueError, "must not contain pre-populated run_id"):
                m2_live.preflight_m2(bad_legacy)

            bad_pool_dup = json.loads(json.dumps(req))
            bad_pool_dup["pool_workspaces"][1] = bad_pool_dup["pool_workspaces"][0]
            with self.assertRaisesRegex(ValueError, "unique and distinct"):
                m2_live.preflight_m2(bad_pool_dup)

            bad_pool_count = json.loads(json.dumps(req))
            bad_pool_count["pool_workspaces"] = bad_pool_count["pool_workspaces"][:9]
            with self.assertRaisesRegex(ValueError, "pool_workspaces requires exactly 10"):
                m2_live.preflight_m2(bad_pool_count)

    def test_root_separation_rejects_aliases_and_nested_owners(self):
        m2_live.validate_distinct_roots(["/private/tmp/m2/home", "/private/tmp/m2/legacy"])
        for paths in (
            ["/private/tmp/m2/home", "/private/tmp/m2/home"],
            ["/private/tmp/m2/home", "/private/tmp/m2/home/legacy"],
            ["/private/tmp/m2/home/legacy", "/private/tmp/m2/home"],
        ):
            with self.subTest(paths=paths), self.assertRaises(ValueError):
                m2_live.validate_distinct_roots(paths)

    def test_clock_bracketed_evaluator_distinguishes_passed_inconclusive_and_failed(self):
        brackets = [
            {"host_send_ns": 100_000_000, "browser_perf_ns": 50_000_000, "host_recv_ns": 102_000_000},
            {"host_send_ns": 200_000_000, "browser_perf_ns": 150_000_000, "host_recv_ns": 202_000_000},
        ]
        passed = m2_live.evaluate_clock_bracketed_sample(
            event_id="ev-1",
            run_id="run-1",
            turn_id="turn-1",
            loopback_emit_ns=300_000_000,
            public_receive_ns=340_000_000,
            gul_publish_ns=350_000_000,
            paint_perf_ns=420_000_000,
            bracket_samples=brackets,
            budget_ms=1000.0,
        )
        self.assertEqual(passed["verdict"], "passed")
        self.assertLessEqual(passed["s_to_paint_upper_ms"], 1000.0)

        inconclusive = m2_live.evaluate_clock_bracketed_sample(
            event_id="ev-2",
            run_id="run-1",
            turn_id="turn-2",
            loopback_emit_ns=300_000_000,
            public_receive_ns=920_000_000,
            gul_publish_ns=940_000_000,
            paint_perf_ns=1_300_000_000,
            bracket_samples=brackets,
            budget_ms=1000.0,
        )
        self.assertEqual(inconclusive["verdict"], "inconclusive")

        failed = m2_live.evaluate_clock_bracketed_sample(
            event_id="ev-3",
            run_id="run-1",
            turn_id="turn-3",
            loopback_emit_ns=300_000_000,
            public_receive_ns=340_000_000,
            gul_publish_ns=360_000_000,
            paint_perf_ns=1_400_000_000,
            bracket_samples=brackets,
            budget_ms=1000.0,
        )
        self.assertEqual(failed["verdict"], "failed")

        summary = m2_live.summarize_clock_bracketed_campaign([passed, inconclusive])
        self.assertEqual(summary["campaign_verdict"], "inconclusive")
        summary_fail = m2_live.summarize_clock_bracketed_campaign([passed, failed])
        self.assertEqual(summary_fail["campaign_verdict"], "failed")


if __name__ == "__main__":
    unittest.main()
