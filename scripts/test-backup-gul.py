#!/usr/bin/env python3
"""Exercise backup safety with isolated SQLite/provider fixtures only."""

from contextlib import closing, redirect_stdout
import importlib.util
import io
import json
import os
from pathlib import Path
import socket
import sqlite3
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch


sys.dont_write_bytecode = True
spec = importlib.util.spec_from_file_location("gul_backup", Path(__file__).with_name("backup-gul.py"))
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)


def fixture_parent(volume=Path("/Volumes/RootKernel")):
    if os.path.ismount(volume) and os.access(volume, os.W_OK):
        parent = volume / "tmp"
        parent.mkdir(exist_ok=True)
        return parent
    return Path(tempfile.gettempdir())


class BackupTests(unittest.TestCase):
    def setUp(self):
        os.umask(0o077)
        parent = fixture_parent()
        self.temporary = tempfile.TemporaryDirectory(prefix="gul-e15-backup-test-", dir=parent)
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name).resolve()
        self.data = self.mkdir("data")
        self.home = self.mkdir("home")
        self.provider = self.mkdir("home/.dolgorae")
        self.workspace = self.mkdir("workspace")
        self.mkdir("workspace/.dolgorae")
        self.parent = self.mkdir("backups")
        self.scratch = self.mkdir("scratch")
        self.carriers = self.mkdir("home/.dolgorae/controller-carriers/gul/installation")
        (self.carriers / "controller.json").write_text('{"capability":"fixture-private"}')
        (self.provider / "config.json").write_text('{"fixture":true}')
        (self.workspace / ".dolgorae/state.json").write_text('{"fixture":true}')
        (self.data / "core.json").write_text('{"port":17423}')
        (self.data / "core.lock").write_text("stale fixture")
        self.db = self.data / "gul.sqlite"
        self.connection = sqlite3.connect(self.db)
        self.addCleanup(self.connection.close)
        self.connection.execute("PRAGMA journal_mode=WAL")
        self.connection.execute("PRAGMA wal_autocheckpoint=0")
        self.connection.executescript("PRAGMA user_version=12; CREATE TABLE sessions(id TEXT); CREATE TABLE attempts(state TEXT); INSERT INTO sessions VALUES ('first'), ('second'); INSERT INTO attempts VALUES ('pending');")
        self.connection.commit()

    def mkdir(self, relative):
        path = self.root / relative
        path.mkdir(mode=0o700, parents=True)
        return path

    def take(self):
        with redirect_stdout(io.StringIO()) as output:
            backup.backup(SimpleNamespace(data_directory=str(self.data), provider_home=str(self.home),
                                         workspace_root=[str(self.workspace)], destination=str(self.parent)))
        return Path(output.getvalue().strip())

    def restore(self, package, destination):
        with redirect_stdout(io.StringIO()):
            backup.restore(SimpleNamespace(backup=str(package), destination=str(destination)))

    def source_bytes(self):
        return {str(path.relative_to(self.root)): path.read_bytes()
                for source in (self.data, self.provider, self.workspace)
                for path in source.rglob("*") if path.is_file()}

    def test_wal_snapshot_and_gul_only_restore_preserve_originals(self):
        before = self.source_bytes()
        package = self.take()
        self.assertEqual(before, self.source_bytes())
        backup.verify(package)
        self.assertFalse((package / "gul/core.json").exists())
        self.assertFalse((package / "gul/core.lock").exists())
        self.assertFalse((package / "gul/gul.sqlite-wal").exists())
        carriers = json.loads((package / "carriers.json").read_text())
        self.assertEqual(carriers[0]["controller_id"], "controller")
        self.assertEqual(carriers[0]["mode"], 0o600)
        self.assertEqual(carriers[0]["owner"], os.getuid())
        destination = self.scratch / "restored"
        self.restore(package, destination)
        with closing(sqlite3.connect(destination / "gul.sqlite")) as restored:
            self.assertEqual(restored.execute("SELECT id FROM sessions ORDER BY id").fetchall(), [("first",), ("second",)])
            self.assertEqual(restored.execute("SELECT state FROM attempts").fetchall(), [("pending",)])
            self.assertEqual(restored.execute("PRAGMA user_version").fetchone()[0], 12)
        self.assertFalse((destination / ".dolgorae").exists())
        self.assertEqual(before, self.source_bytes())
        backup.verify(package)
        for path in package.rglob("*"):
            self.assertEqual(path.stat().st_mode & 0o777, 0o700 if path.is_dir() else 0o600)

    def test_closed_wal_source_does_not_acquire_sidecars(self):
        self.connection.close()
        before = self.source_bytes()
        package = self.take()
        self.assertEqual(before, self.source_bytes())
        backup.verify(package)

    def test_missing_or_damaged_required_gul_database_refuses_backup(self):
        self.connection.close()
        for content in (None, b"SQLite format", b"damaged header!!" + b"\0" * 4096):
            with self.subTest(content=content is None):
                if self.db.exists():
                    self.db.unlink()
                if content is not None:
                    self.db.write_bytes(content)
                before = self.source_bytes()
                with self.assertRaisesRegex(ValueError, "required Gul database"):
                    self.take()
                self.assertEqual(list(self.parent.iterdir()), [])
                self.assertEqual(before, self.source_bytes())

    def test_sealed_package_requires_valid_gul_database_header(self):
        package = self.take()
        db = package / "gul/gul.sqlite"
        sentinel = self.scratch / "preexisting"
        sentinel.mkdir(mode=0o700)
        for content in (None, b"SQLite format", b"damaged header!!" + b"\0" * 4096):
            with self.subTest(content=content is None):
                if db.exists():
                    db.unlink()
                if content is not None:
                    db.write_bytes(content)
                manifest = json.loads((package / "manifest.json").read_text())
                manifest["files"] = [entry for entry in backup.file_manifest(package)
                                     if entry["path"] not in ("manifest.json", "manifest.sha256.json")]
                (package / "manifest.json").write_text(json.dumps(manifest))
                (package / "manifest.sha256.json").write_text(json.dumps({"sha256": backup.digest(package / "manifest.json")}))
                before = backup.file_manifest(package)
                with self.assertRaisesRegex(ValueError, "required Gul database"):
                    backup.verify(package)
                with self.assertRaisesRegex(ValueError, "required Gul database"):
                    self.restore(package, self.scratch / "restored")
                self.assertEqual(list(self.scratch.iterdir()), [sentinel])
                self.assertEqual(before, backup.file_manifest(package))

    def test_mounted_volume_prepares_missing_fixture_parent(self):
        volume = self.mkdir("fixture-volume")
        with patch.object(os.path, "ismount", return_value=True), patch.object(os, "access", return_value=True):
            parent = fixture_parent(volume)
        self.assertEqual(parent, volume / "tmp")
        with tempfile.TemporaryDirectory(prefix="fixture-", dir=parent) as temporary:
            self.assertTrue(Path(temporary).is_dir())
        self.assertTrue(parent.is_dir())
        self.assertEqual(list(parent.iterdir()), [])

    def test_wal_without_shm_does_not_acquire_sidecars(self):
        # Keep an independent raw crash-style copy; never remove an open DB's SHM.
        raw = self.mkdir("crash-data")
        for suffix in ("", "-wal"):
            (raw / ("gul.sqlite" + suffix)).write_bytes(Path(str(self.db) + suffix).read_bytes())
        self.data = raw
        before = self.source_bytes()
        package = self.take()
        self.assertEqual(before, self.source_bytes())
        with closing(sqlite3.connect(package / "gul/gul.sqlite")) as snapshot:
            self.assertEqual(snapshot.execute("SELECT count(*) FROM sessions").fetchone()[0], 2)

    def test_corruption_and_permissions_are_refused(self):
        package = self.take()
        file = package / "provider/config.json"
        file.write_text("changed")
        with self.assertRaises(ValueError):
            backup.verify(package)
        package = self.take()
        (package / "gul/gul.sqlite").chmod(0o644)
        with self.assertRaises(ValueError):
            backup.verify(package)
        package = self.take()
        (package / "manifest.json").write_text("[]")
        with self.assertRaises(ValueError):
            backup.verify(package)
        package = self.take()
        (package / "manifest.json").chmod(0o644)
        with self.assertRaisesRegex(ValueError, "metadata must have mode 0600"):
            backup.verify(package)

    def test_symlink_source_is_refused_and_partial_package_removed(self):
        (self.workspace / ".dolgorae/escape").symlink_to(self.provider / "config.json")
        with self.assertRaises(ValueError):
            self.take()
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_socket_is_omitted(self):
        with socket.socket(socket.AF_UNIX) as listener:
            listener.bind(str(self.data / "host.sock"))
            package = self.take()
        self.assertFalse((package / "gul/host.sock").exists())
        backup.verify(package)

    def test_restore_never_overwrites_or_changes_backup(self):
        package = self.take()
        for destination in (self.scratch, package / "restored"):
            with self.assertRaises(ValueError):
                self.restore(package, destination)
            backup.verify(package)
        target = self.scratch / "link"
        target.symlink_to(self.data)
        with self.assertRaises(ValueError):
            self.restore(package, target)

    def test_changes_after_first_source_copy_fail_entire_pair(self):
        original = backup.copy_tree

        def copy_and_mutate(source, target, **kwargs):
            result = original(source, target, **kwargs)
            if source == self.provider:
                self.connection.execute("INSERT INTO sessions VALUES ('changed')")
                self.connection.commit()
            return result

        with patch.object(backup, "copy_tree", side_effect=copy_and_mutate):
            with self.assertRaisesRegex(ValueError, "paired sources changed"):
                self.take()
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_copy_failure_removes_only_owned_package(self):
        sentinel = self.parent / "preexisting"
        sentinel.mkdir(mode=0o700)
        with patch.object(backup, "sqlite_snapshot", side_effect=ValueError("injected failure")):
            with self.assertRaises(ValueError):
                self.take()
        self.assertEqual(list(self.parent.iterdir()), [sentinel])

    def test_cli_handles_quoted_paths_and_rejects_missing_backup(self):
        # Provider-owned workspace directories commonly use 0755; never chmod them.
        workspace_data = self.workspace / ".dolgorae"
        workspace_data.chmod(0o755)
        self.parent = self.mkdir('private backups "quoted" 한국어')
        script = Path(__file__).with_name("backup-gul.sh")
        result = subprocess.run([str(script), "backup", "--data-directory", str(self.data),
                                 "--provider-home", str(self.home), "--workspace-root", str(self.workspace),
                                 "--destination", str(self.parent)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        package = Path(result.stdout.strip())
        backup.verify(package)
        self.assertEqual(workspace_data.stat().st_mode & 0o777, 0o755)
        self.assertEqual((package / "workspaces/0").stat().st_mode & 0o777, 0o700)
        result = subprocess.run([str(script), "verify", "--backup", str(self.root / "missing")],
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertNotIn(str(self.root), result.stderr)
        self.assertNotIn("fixture-private", result.stderr)
        destination = self.scratch / "cli-restored"
        result = subprocess.run([str(script), "restore-data", "--backup", str(package),
                                 "--destination", str(destination)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        with closing(sqlite3.connect(destination / "gul.sqlite")) as restored:
            self.assertEqual(restored.execute("SELECT count(*) FROM sessions").fetchone()[0], 2)

    def test_other_user_writable_source_is_refused(self):
        (self.workspace / ".dolgorae").chmod(0o777)
        with self.assertRaisesRegex(ValueError, "writable by another user"):
            self.take()
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_control_character_database_names_preserve_contents(self):
        name = 'extra\x07 "한국어".sqlite'
        with closing(sqlite3.connect(self.data / name)) as database:
            database.executescript("CREATE TABLE required_data(value TEXT); INSERT INTO required_data VALUES ('must-survive');")
            database.commit()
        before = self.source_bytes()
        package = self.take()
        destination = self.scratch / "restored"
        self.restore(package, destination)
        self.assertEqual({p.name for p in (package / "gul").iterdir()}, {"gul.sqlite", name})
        for root in (package / "gul", destination):
            with closing(sqlite3.connect(root / name)) as restored:
                self.assertEqual(restored.execute("SELECT value FROM required_data").fetchall(), [("must-survive",)])
        self.assertEqual(before, self.source_bytes())

    def test_missing_sqlite_output_cannot_become_an_empty_database(self):
        result = subprocess.CompletedProcess([], 0, b"", b"")
        with patch.object(backup.subprocess, "run", return_value=result) as command:
            with self.assertRaisesRegex(ValueError, "regular snapshot"):
                self.take()
        self.assertEqual(command.call_count, 1)
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_private_source_and_backup_parent_require_0700(self):
        for path in (self.data, self.parent):
            with self.subTest(path=path.name):
                path.chmod(0o755)
                try:
                    with self.assertRaisesRegex(ValueError, "0700"):
                        self.take()
                    self.assertEqual(list(self.parent.iterdir()), [])
                finally:
                    path.chmod(0o700)

    def test_restore_parent_requires_0700_before_creation(self):
        package = self.take()
        self.scratch.chmod(0o755)
        destination = self.scratch / "restored"
        with self.assertRaisesRegex(ValueError, "0700"):
            self.restore(package, destination)
        self.assertFalse(destination.exists())
        backup.verify(package)

    def test_insecure_carrier_fails_before_copying(self):
        carrier = self.carriers / "controller.json"
        carrier.chmod(0o644)
        with patch.object(backup, "copy_tree") as copy:
            with self.assertRaisesRegex(ValueError, "carrier.*0600"):
                self.take()
            copy.assert_not_called()
        self.assertEqual(carrier.stat().st_mode & 0o777, 0o644)
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_restore_failure_removes_only_its_output(self):
        package = self.take()
        before = backup.file_manifest(package)
        sentinel = self.scratch / "preexisting"
        sentinel.mkdir(mode=0o700)
        destination = self.scratch / "restored"
        with patch.object(backup, "sqlite_snapshot", side_effect=ValueError("injected failure")):
            with self.assertRaises(ValueError):
                self.restore(package, destination)
        self.assertEqual(list(self.scratch.iterdir()), [sentinel])
        self.assertEqual(before, backup.file_manifest(package))
        backup.verify(package)

    def test_overlapping_destination_and_duplicate_sources_are_refused(self):
        original_parent = self.parent
        self.parent = self.mkdir("data/backups")
        with self.assertRaisesRegex(ValueError, "overlap"):
            self.take()
        self.assertEqual(list(self.parent.iterdir()), [])
        self.parent = original_parent
        with redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(ValueError, "distinct"):
                backup.backup(SimpleNamespace(data_directory=str(self.data), provider_home=str(self.home),
                                             workspace_root=[str(self.workspace), str(self.workspace)],
                                             destination=str(self.parent)))
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_source_change_during_file_copy_is_refused(self):
        source = self.provider / "config.json"
        before = source.lstat()
        original = backup.shutil.copyfileobj

        def copy_and_mutate(stream, output):
            original(stream, output)
            source.write_text("changed source length")

        with patch.object(backup.shutil, "copyfileobj", side_effect=copy_and_mutate):
            with self.assertRaisesRegex(ValueError, "changed while copying"):
                backup.copy_file(source, self.scratch / "copy", before)

    def test_unsupported_manifest_with_valid_seal_is_refused(self):
        package = self.take()
        path = package / "manifest.json"
        manifest = json.loads(path.read_text())
        manifest["schema"] = "unsupported"
        path.write_text(json.dumps(manifest))
        (package / "manifest.sha256.json").write_text(json.dumps({"sha256": backup.digest(path)}))
        with self.assertRaisesRegex(ValueError, "unsupported"):
            backup.verify(package)

    def test_wrapper_path_lookup_and_symlink_refusal(self):
        script = Path(__file__).with_name("backup-gul.sh").resolve()
        environment = dict(os.environ, PATH=str(script.parent) + os.pathsep + os.environ["PATH"])
        result = subprocess.run([script.name, "--help"], cwd=self.scratch, env=environment,
                                capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        link = self.scratch / "backup-link"
        link.symlink_to(script)
        result = subprocess.run([str(link), "--help"], capture_output=True, text=True)
        self.assertEqual(result.returncode, 1)
        self.assertIn("without a file symlink", result.stderr)

    def test_sqlite_startup_configuration_cannot_escape_private_copy(self):
        unsafe_home = self.mkdir("sqlite-user-home")
        configuration = self.mkdir("sqlite-user-config/sqlite3")
        sentinel = self.root / "sentinel.sqlite"
        with closing(sqlite3.connect(sentinel)) as database:
            database.executescript("CREATE TABLE sentinel(value TEXT); INSERT INTO sentinel VALUES ('unchanged');")
            database.commit()
        before = sentinel.read_bytes()
        initialization = '.open "' + str(sentinel) + '"\nUPDATE sentinel SET value = \'changed\';\n'
        (unsafe_home / ".sqliterc").write_text(initialization)
        (configuration / "sqliterc").write_text(initialization)
        with patch.dict(os.environ, {"HOME": str(unsafe_home), "XDG_CONFIG_HOME": str(configuration.parent)}):
            package = self.take()
            destination = self.scratch / "restored"
            self.restore(package, destination)
        self.assertEqual(before, sentinel.read_bytes())
        with closing(sqlite3.connect(destination / "gul.sqlite")) as restored:
            self.assertEqual(restored.execute("SELECT count(*) FROM sessions").fetchone()[0], 2)

    def test_ordinary_shm_named_file_changes_fail_entire_pair(self):
        source = self.provider / "notes-shm"
        source.write_text("before")
        original = backup.copy_tree

        def copy_and_mutate(root, target, **kwargs):
            result = original(root, target, **kwargs)
            if root == self.workspace / ".dolgorae":
                source.write_text("after!")
            return result

        with patch.object(backup, "copy_tree", side_effect=copy_and_mutate):
            with self.assertRaisesRegex(ValueError, "paired sources changed"):
                self.take()
        self.assertEqual(list(self.parent.iterdir()), [])

    def test_restore_rejects_package_change_after_initial_verification(self):
        (self.data / "note.txt").write_text("verified data")
        package = self.take()
        sentinel = self.scratch / "preexisting"
        sentinel.mkdir(mode=0o700)
        original = backup.verify
        changed = False

        def verify_then_mutate(path):
            nonlocal changed
            root = original(path)
            if not changed:
                (root / "gul/note.txt").write_text("changed data")
                changed = True
            return root

        with patch.object(backup, "verify", side_effect=verify_then_mutate):
            with self.assertRaisesRegex(ValueError, "mismatch"):
                self.restore(package, self.scratch / "restored")
        self.assertEqual(list(self.scratch.iterdir()), [sentinel])
        self.assertEqual((package / "gul/note.txt").read_text(), "changed data")


DEPLOY_TESTS = frozenset({
    "test_cli_handles_quoted_paths_and_rejects_missing_backup",
    "test_control_character_database_names_preserve_contents",
    "test_corruption_and_permissions_are_refused",
    "test_missing_or_damaged_required_gul_database_refuses_backup",
    "test_ordinary_shm_named_file_changes_fail_entire_pair",
    "test_restore_rejects_package_change_after_initial_verification",
    "test_sealed_package_requires_valid_gul_database_header",
    "test_sqlite_startup_configuration_cannot_escape_private_copy",
    "test_wal_without_shm_does_not_acquire_sidecars",
    "test_wrapper_path_lookup_and_symlink_refusal",
})


if __name__ == "__main__":
    import argparse

    parser = argparse.ArgumentParser(description="Run isolated Gul backup tests.")
    parser.add_argument("--mode", choices=("all", "routine", "deploy"), default="all")
    args = parser.parse_args()

    loader = unittest.defaultTestLoader
    all_names = loader.getTestCaseNames(BackupTests)
    if args.mode == "routine":
        names = [name for name in all_names if name not in DEPLOY_TESTS]
    elif args.mode == "deploy":
        names = [name for name in all_names if name in DEPLOY_TESTS]
    else:
        names = list(all_names)
    suite = unittest.TestSuite(BackupTests(name) for name in names)
    result = unittest.TextTestRunner(verbosity=1).run(suite)
    sys.exit(0 if result.wasSuccessful() else 1)
