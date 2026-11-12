"""Verify default opt-in exclusion, exact dispatch and failure propagation without browsers."""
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
        self.assertEqual(sum(line.startswith("COMPLETED ") for line in output.getvalue().splitlines()), 5)
        self.assertEqual([pathlib.Path(a[0][-1]).relative_to(ROOT).as_posix() for a in calls],
                         [c["script"] for c in CAMPAIGNS])
        self.assertEqual(len(calls), 5)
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


if __name__ == "__main__":
    unittest.main()
