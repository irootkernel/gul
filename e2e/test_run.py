"""Verify default opt-in exclusion, exact dispatch, failure propagation, and offline E2E helpers."""
import base64
import contextlib
import importlib.util
import io
import json
import pathlib
import subprocess
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("e2e_run", ROOT / "e2e/run.py")
facade = importlib.util.module_from_spec(spec)
spec.loader.exec_module(facade)

v2_spec = importlib.util.spec_from_file_location("verify_v2_acceptance", ROOT / "frontend/browser/verify-v2-acceptance.py")
v2 = importlib.util.module_from_spec(v2_spec)
v2_spec.loader.exec_module(v2)

CAMPAIGNS = json.loads((ROOT / "e2e/scenarios.json").read_text())["campaigns"]


class FunctionalDispatchTests(unittest.TestCase):
    def test_order_once_and_optins_removed(self):
        calls = []
        def fake(argv, **kwargs):
            calls.append((argv, kwargs))
        with contextlib.redirect_stdout(io.StringIO()) as output:
            facade.run_campaigns(CAMPAIGNS, fake, {
                "GUL_RUN_INSTALLED_PWA_TEST": "1", "GUL_RUN_NATIVE_WAILS_TEST": "1", "GUL_RUN_V2_CAMPAIGN": "1",
                "GUL_E2_DOLGORAE_EXECUTABLE": "fixture-opt-in", "GUL_E2_DOLGORAE_ARCHIVE": "fixture-opt-in",
                "GUL_E2_DOLGORAE_SOURCE": "fixture-opt-in", "PATH": "fixture-path"})
        self.assertNotIn("PASS ", output.getvalue())
        self.assertEqual(sum(line.startswith("COMPLETED ") for line in output.getvalue().splitlines()), 2)
        self.assertEqual([pathlib.Path(a[0][-1]).relative_to(ROOT).as_posix() for a in calls],
                         [c["script"] for c in CAMPAIGNS])
        self.assertEqual(len(calls), 2)
        for _, kwargs in calls:
            self.assertNotIn("GUL_RUN_INSTALLED_PWA_TEST", kwargs["env"])
            self.assertNotIn("GUL_RUN_NATIVE_WAILS_TEST", kwargs["env"])
            self.assertNotIn("GUL_RUN_V2_CAMPAIGN", kwargs["env"])
            self.assertNotIn("GUL_E2_DOLGORAE_EXECUTABLE", kwargs["env"])
            self.assertNotIn("GUL_E2_DOLGORAE_ARCHIVE", kwargs["env"])
            self.assertNotIn("GUL_E2_DOLGORAE_SOURCE", kwargs["env"])
            self.assertEqual(kwargs["env"]["PATH"], "fixture-path")
            self.assertTrue(kwargs["check"])
            self.assertEqual(kwargs["cwd"], ROOT)

    def test_failure_stops_remaining_campaigns(self):
        calls = []
        def failed(argv, **kwargs):
            calls.append(argv)
            raise subprocess.CalledProcessError(9, argv)
        with contextlib.redirect_stdout(io.StringIO()), self.assertRaises(subprocess.CalledProcessError) as raised:
            facade.run_campaigns(CAMPAIGNS, failed, {})
        self.assertEqual(raised.exception.returncode, 9)
        self.assertEqual(len(calls), 1)

    def test_e2e_bin_dir_preserved(self):
        calls = []
        def fake(argv, **kwargs):
            calls.append(kwargs["env"])
        with contextlib.redirect_stdout(io.StringIO()):
            facade.run_campaigns(CAMPAIGNS, fake, {"GUL_E2E_BIN_DIR": "/tmp/fixture-bin", "PATH": "p"})
        for env in calls:
            self.assertEqual(env["GUL_E2E_BIN_DIR"], "/tmp/fixture-bin")


class DecodeRegisteredWorkspaceIDTests(unittest.TestCase):
    def _b64(self, obj):
        return base64.b64encode(json.dumps(obj).encode("utf-8")).decode("ascii")

    def test_json_skips_hidden_and_returns_first_visible_camel(self):
        payload = self._b64({
            "workspaces": [
                {"workspaceId": "ws-hidden", "hidden": True},
                {"workspaceId": "ws-visible", "hidden": False},
            ]
        })
        self.assertEqual(v2.decode_registered_workspace_id(payload, "application/json"), "ws-visible")

    def test_json_accepts_snake_case_workspace_id(self):
        payload = self._b64({"workspaces": [{"workspace_id": "ws-snake"}]})
        self.assertEqual(v2.decode_registered_workspace_id(payload, "application/json; charset=utf-8"), "ws-snake")

    def test_empty_payload_raises(self):
        with self.assertRaises(ValueError):
            v2.decode_registered_workspace_id("", "application/json")

    def test_only_hidden_workspaces_raises(self):
        payload = self._b64({"workspaces": [{"workspaceId": "ws-hidden", "hidden": True}]})
        with self.assertRaises(ValueError):
            v2.decode_registered_workspace_id(payload, "application/json")


if __name__ == "__main__":
    unittest.main()
