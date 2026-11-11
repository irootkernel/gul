#!/usr/bin/env python3
"""Packaging failure paths use CLI stubs; real app builds are checked separately."""
import os
from pathlib import Path
import shutil
import shlex
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent.parent


@unittest.skipUnless(sys.platform == "darwin", "Gul.app requires macOS")
class PackageFailureTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="gul-package-test.", dir="/tmp")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.bin = self.root / "bin"
        self.bin.mkdir()
        real_go = shutil.which("go")
        self.assertIsNotNone(real_go)
        # The real pinned version check runs, then the fake compiler leaves a
        # partial executable and fails. No frontend or product source changes.
        go = self.bin / "go"
        go.write_text(
            "#!/bin/bash\n"
            "if [ \"$1\" = version ]; then exec " + shlex.quote(real_go) + " version; fi\n"
            "test -z \"$GOFLAGS\" || exit 99\n"
            "while [ \"$#\" -gt 0 ]; do\n"
            "  if [ \"$1\" = -o ]; then shift; printf partial > \"$1\"; break; fi\n"
            "  shift\n"
            "done\n"
            "exit 42\n"
        )
        go.chmod(0o700)
        make = self.bin / "make"
        make.write_text("#!/bin/bash\nexit 0\n")
        make.chmod(0o700)
        self.env = {**os.environ, "PATH": str(self.bin) + os.pathsep + os.environ["PATH"],
                    "GOFLAGS": "-tags=native_gate_b"}

    def package(self, destination):
        return subprocess.run(["bash", str(ROOT / "scripts/package-app.sh"), str(destination)],
                              cwd=ROOT, env=self.env, capture_output=True, text=True)

    def test_existing_output_is_unchanged(self):
        output = self.root / "existing"
        output.mkdir()
        canary = output / "keep"
        canary.write_text("existing output")
        result = self.package(output)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("never replaces", result.stderr)
        self.assertEqual(canary.read_text(), "existing output")
        self.assertEqual(list(output.iterdir()), [canary])

    def test_symlink_output_is_unchanged(self):
        target = self.root / "target"
        target.mkdir()
        output = self.root / "alias"
        output.symlink_to(target, target_is_directory=True)
        result = self.package(output)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("never replaces", result.stderr)
        self.assertTrue(output.is_symlink())
        self.assertEqual(list(target.iterdir()), [])

    def test_failed_build_removes_only_new_output(self):
        output = self.root / "new output"
        keep = self.root / "keep"
        keep.write_text("unrelated")
        result = self.package(output)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("exit status 42", result.stderr)
        self.assertFalse(output.exists())
        self.assertEqual(keep.read_text(), "unrelated")


if __name__ == "__main__":
    unittest.main()
