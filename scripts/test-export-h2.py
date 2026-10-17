#!/usr/bin/env python3
"""Check committed H2 selection and refuse changed export identities."""

import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
EXPORTER = ROOT / "scripts/export-e15-h2.py"
ORIGINAL_GUL = "33a0910e85ca547a136fd6158600c45bf0298b92"


class ExportTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temporary = tempfile.TemporaryDirectory(prefix="gul-h2-export-")
        cls.addClassCleanup(cls.temporary.cleanup)
        cls.root = Path(cls.temporary.name) / "repo"
        subprocess.run(["git", "clone", "--quiet", "--shared", str(ROOT), str(cls.root)], check=True)
        shutil.copytree(ROOT / "contract/h1", cls.root / "contract/h1", dirs_exist_ok=True)
        for name in ("contract/generated/generated-lock.json", "docs/handoffs/E17-H2.md", "scripts/export-e15-h2.py"):
            shutil.copy2(ROOT / name, cls.root / name)
        cls.commit()

    @classmethod
    def git(cls, *args):
        return subprocess.check_output(["git", *args], cwd=cls.root)

    @classmethod
    def commit(cls):
        cls.git("add", "contract/h1", "contract/generated/generated-lock.json", "docs/handoffs/E17-H2.md", "scripts/export-e15-h2.py")
        if cls.git("diff", "--cached", "--name-only"):
            cls.git("-c", "user.name=Gul fixture", "-c", "user.email=fixture@example.invalid", "commit", "--no-gpg-sign", "-qm", "H2 fixture")

    def export(self, *args):
        return subprocess.run([sys.executable, "-I", "-B", str(EXPORTER), *args], cwd=self.root, capture_output=True, text=True)

    def test_corrected_committed_selection(self):
        result = self.export()
        self.assertEqual(result.returncode, 0, result.stderr)
        value = json.loads(result.stdout)
        self.assertEqual(value["schema"], "gul.h2-correction-export/v1")
        self.assertEqual(value["work_unit"], "E17-T1")
        self.assertEqual(len(value["artifact_delta"]["added"]), 117)
        self.assertEqual(len(value["artifact_delta"]["changed"]), 17)
        self.assertFalse(value["artifact_delta"]["removed"])
        self.assertFalse(value["gate_a_delta_accepted"])

    def test_historical_selection_remains_reproducible(self):
        result = self.export("--revision", ORIGINAL_GUL)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads(result.stdout)["schema"], "gul.h2-foundation-export/v1")

    def test_worktree_changes_cannot_change_committed_export(self):
        before = self.export()
        pin = self.root / "contract/h1/pin.json"
        original = pin.read_bytes()
        try:
            pin.write_text("{}\n")
            after = self.export()
            self.assertEqual(after.returncode, 0, after.stderr)
            self.assertEqual(after.stdout, before.stdout)
        finally:
            pin.write_bytes(original)

    def test_verify_rejects_changed_target(self):
        value = json.loads(self.export().stdout)
        value["target"]["content_sha256"] = "sha256:" + "0" * 64
        path = Path(self.temporary.name) / "changed.json"
        path.write_text(json.dumps(value))
        result = self.export("--verify", str(path))
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("native H2 target or payload changed", result.stderr)


if __name__ == "__main__":
    unittest.main()
