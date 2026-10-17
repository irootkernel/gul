#!/usr/bin/env python3
"""Exercise the selected portable validator's failure boundaries."""

import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

SOURCE = Path(__file__).resolve().parents[1] / "contract/h1/source"
LOCK = "docs/protocol/dolgorae-gul-consumer-v2.lock.json"
INVENTORY = "docs/protocol/dolgorae-v014-release-proof-fixtures-v1.json"


class SchemaCheckTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="gul-h1-schema-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name) / "source"
        shutil.copytree(SOURCE, self.root)

    def write_selected(self, name, value):
        content = (json.dumps(value, indent=2) + "\n").encode()
        (self.root / name).write_bytes(content)
        lock = json.loads((self.root / LOCK).read_bytes())
        for item in lock["artifacts"] + lock["frozen_v1_artifacts"]:
            if item["path"] == name:
                item["sha256"] = hashlib.sha256(content).hexdigest()
        (self.root / LOCK).write_text(json.dumps(lock) + "\n")

    def validate(self):
        return subprocess.run(
            [sys.executable, "-I", "-B", str(self.root / "tools/validators/validate_h1_contract.py")],
            capture_output=True, text=True,
        )

    def test_selected_package_passes(self):
        result = self.validate()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("112 fixed cases", result.stdout)

    def test_unbound_bytes_fail(self):
        with (self.root / INVENTORY).open("ab") as stream:
            stream.write(b"\n")
        result = self.validate()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("byte binding mismatch", result.stderr)

    def test_missing_required_case_fails_after_rebinding(self):
        inventory = json.loads((self.root / INVENTORY).read_bytes())
        inventory["cases"].pop()
        self.write_selected(INVENTORY, inventory)
        result = self.validate()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("release fixture coverage/outcome drift", result.stderr)

    def test_invalid_positive_fails_after_rebinding(self):
        name = "docs/protocol/examples/v014-identity-release-external-idle.valid.json"
        value = json.loads((self.root / name).read_bytes())
        value["unexpected"] = True
        self.write_selected(name, value)
        result = self.validate()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("external-idle", result.stderr)

    def test_accepted_negative_fails_after_rebinding(self):
        inventory = json.loads((self.root / INVENTORY).read_bytes())
        negative = next(case for case in inventory["cases"] if case["id"] == "external-released-null")
        positive = next(case for case in inventory["cases"] if case["id"] == "external-released")
        self.write_selected(negative["path"], json.loads((self.root / positive["path"]).read_bytes()))
        result = self.validate()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("external-released-null", result.stderr)


if __name__ == "__main__":
    unittest.main()
