"""Unit tests for failure-only artifact retention in harness_artifacts.py."""

from __future__ import annotations

from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import sqlite3
import stat
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import harness_artifacts  # noqa: E402


class HarnessArtifactsTest(unittest.TestCase):
    def test_pass_leaves_zero_retained_artifacts_and_cleans_workdir(self) -> None:
        with tempfile.TemporaryDirectory() as failure_root:
            buf = io.StringIO()
            work_path: Path | None = None
            with redirect_stdout(buf):
                with harness_artifacts.failure_artifacts(
                    "pass-case", failure_dir=failure_root, run_id="py-run-pass"
                ) as session:
                    work_path = session.dir
                    (session.dir / "gul.log").write_text("ok\n", encoding="utf-8")
                    session.record_url("https://127.0.0.1:17423/")

            self.assertIsNotNone(work_path)
            self.assertFalse(work_path.exists())
            self.assertEqual(list(Path(failure_root).iterdir()), [])
            self.assertEqual(buf.getvalue(), "")

    def test_failure_retains_redacted_diagnostics_and_excludes_secrets(self) -> None:
        with tempfile.TemporaryDirectory() as failure_root:
            buf = io.StringIO()
            work_path: Path | None = None
            with redirect_stdout(buf):
                with self.assertRaisesRegex(RuntimeError, "boom"):
                    with harness_artifacts.failure_artifacts(
                        "fail-case/sub", failure_dir=failure_root, run_id="py-run-fail"
                    ) as session:
                        work_path = session.dir
                        (session.dir / "gul.log").write_text(
                            "\n".join([
                                "Authorization: Bearer py-secret-token",
                                "Cookie: __Host-gul-session=py-cookie-secret",
                                "Set-Cookie: __Host-gul-session=py-setcookie-secret; Path=/",
                                "X-Gul-CSRF: py-csrf-secret",
                                "X-Gul-Desktop: py-desktop-secret",
                                "X-Gul-Setup: py-setup-secret",
                                "X-Gul-Native-Host: py-native-secret",
                                "X-Gul-Library-Grant: py-grant-secret",
                                "safe line",
                            ])
                            + "\n",
                            encoding="utf-8",
                        )
                        (session.dir / "localhost.pem").write_text("KEY", encoding="utf-8")
                        (session.dir / "auth.carrier").write_text("CARRIER", encoding="utf-8")
                        profile = session.dir / "browser-profile"
                        profile.mkdir(mode=0o700)
                        (profile / "Cookies").write_text("browser", encoding="utf-8")

                        db_path = session.dir / "gul.sqlite"
                        conn = sqlite3.connect(db_path)
                        conn.execute("CREATE TABLE schema_migrations(version INTEGER)")
                        conn.executemany(
                            "INSERT INTO schema_migrations VALUES (?)", [(1,), (2,)]
                        )
                        conn.execute("CREATE TABLE docs(id INTEGER)")
                        conn.executemany("INSERT INTO docs VALUES (?)", [(1,), (2,), (3,)])
                        conn.execute("PRAGMA user_version = 2")
                        conn.commit()
                        conn.close()
                        (session.dir / "gul.sqlite-wal").write_bytes(b"wal")

                        session.record_url("https://127.0.0.1:17423/settings")
                        session.record_console("error", "Authorization: Bearer console-secret")
                        session.record_http_rejection("POST", "/rpc", 403, "csrf_denied")
                        session.record_dom("<html><body>failed</body></html>")
                        session.record_screenshot(b"\x89PNG\r\n\x1a\n")
                        raise RuntimeError("boom")

            self.assertIsNotNone(work_path)
            self.assertFalse(work_path.exists())

            lines = [ln for ln in buf.getvalue().splitlines() if ln.strip()]
            self.assertEqual(len(lines), 1)
            self.assertTrue(lines[0].startswith("FAILURE_ARTIFACTS="))
            artifact_dir = Path(lines[0].split("=", 1)[1])
            self.assertEqual(stat.S_IMODE(artifact_dir.stat().st_mode), 0o700)

            for excluded in (
                "localhost.pem",
                "auth.carrier",
                "browser-profile",
                "gul.sqlite",
                "gul.sqlite-wal",
            ):
                self.assertFalse((artifact_dir / excluded).exists(), f"{excluded} leaked")

            gul_log = (artifact_dir / "gul.log").read_text(encoding="utf-8")
            for secret in (
                "py-secret-token",
                "py-cookie-secret",
                "py-setcookie-secret",
                "py-csrf-secret",
                "py-desktop-secret",
                "py-setup-secret",
                "py-native-secret",
                "py-grant-secret",
            ):
                self.assertNotIn(secret, gul_log)
            self.assertIn("[REDACTED]", gul_log)
            self.assertIn("safe line", gul_log)
            self.assertEqual(stat.S_IMODE((artifact_dir / "gul.log").stat().st_mode), 0o600)

            console_text = (artifact_dir / "console.json").read_text(encoding="utf-8")
            self.assertNotIn("console-secret", console_text)
            self.assertTrue((artifact_dir / "http_rejections.json").is_file())
            self.assertEqual(
                (artifact_dir / "last_url.txt").read_text(encoding="utf-8").strip(),
                "https://127.0.0.1:17423/settings",
            )
            self.assertIn("failed", (artifact_dir / "dom.html").read_text(encoding="utf-8"))
            self.assertTrue((artifact_dir / "screenshot.png").is_file())

            db_summary = json.loads(
                (artifact_dir / "gul.sqlite.summary.json").read_text(encoding="utf-8")
            )
            self.assertEqual(db_summary["inspection"], "ok")
            self.assertEqual(db_summary["user_version"], 2)
            self.assertEqual(db_summary["migrations"], [1, 2])
            self.assertEqual(db_summary["table_row_counts"]["docs"], 3)

            summary = json.loads((artifact_dir / "summary.json").read_text(encoding="utf-8"))
            self.assertGreaterEqual(summary["excluded_count"], 5)
            self.assertEqual(stat.S_IMODE((artifact_dir / "summary.json").stat().st_mode), 0o600)

    def test_review_fixes_f1_to_f7(self) -> None:
        import socket

        with tempfile.TemporaryDirectory() as failure_root:
            # F6: start with a non-existent nested failure_dir to verify every created component is 0700.
            nested_root = Path(failure_root) / "nested" / "failures"
            buf = io.StringIO()
            old_umask = os.umask(0o022)
            try:
                with redirect_stdout(buf):
                    with self.assertRaisesRegex(RuntimeError, "original-boom"):
                        with harness_artifacts.failure_artifacts(
                            "review-fixes", failure_dir=str(nested_root), run_id="py-run-fixes"
                        ) as session:
                            # F1: FIFO and Unix socket skipped without blocking or masking exception.
                            os.mkfifo(session.dir / "event.fifo", 0o600)
                            sock_path = session.dir / "ipc.sock"
                            srv = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
                            srv.bind(str(sock_path))
                            srv.close()

                            # F2: excluded names and content-sniffed SQLite / private key.
                            (session.dir / "core.json").write_text(
                                '{"capability":"cap-secret"}', encoding="utf-8"
                            )
                            state_dir = session.dir / "state"
                            state_dir.mkdir(mode=0o700)
                            (state_dir / "api-token").write_text("tok-secret", encoding="utf-8")
                            (session.dir / "data.sqlite3").write_bytes(b"SQLite format 3\x00")
                            (session.dir / "data.sqlite3-wal").write_bytes(b"wal")
                            (session.dir / ".gul-backup-abc").write_text("backup", encoding="utf-8")
                            (session.dir / ".gul-state-xyz").write_text("state", encoding="utf-8")
                            (session.dir / "disguised.bin").write_bytes(b"SQLite format 3\x00pad")
                            (session.dir / "disguised-key.txt").write_text(
                                "-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
                                encoding="utf-8",
                            )

                            # F3: rotated log, JSON arrays, Python dict reprs, camel/snake creds, pre-json.dumps.
                            (session.dir / "gul.log.1").write_text(
                                "\n".join([
                                    '{"X-Gul-CSRF":["arr-csrf"],"Authorization":["Bearer arr-bearer"]}',
                                    "{'X-Gul-CSRF': 'py-csrf', 'Cookie': 'py-cookie'}",
                                    '{"csrfToken":"camel-csrf","csrf_token":"snake-csrf","desktopCredential":"desk-c","desktop_credential":"desk-s","setupCredential":"set-c","setup_credential":"set-s","capability":"cap-v"}',
                                    "rotated ok",
                                ])
                                + "\n",
                                encoding="utf-8",
                            )
                            session.record_console(
                                "error",
                                '{"X-Gul-CSRF":"pre-json-secret","csrfToken":"pre-json-camel"}',
                            )
                            session.record_http_rejection(
                                "POST",
                                "/rpc",
                                403,
                                "Authorization: Bearer http-secret",
                            )

                            # F4: repo browser profile dirs and Local State dir.
                            for dname in ("browser", "browser-blocked"):
                                d = session.dir / dname
                                d.mkdir(mode=0o700)
                                (d / "Cookies").write_text("c", encoding="utf-8")
                            ls_dir = session.dir / "any-profile"
                            ls_dir.mkdir(mode=0o700)
                            (ls_dir / "Local State").write_text("{}", encoding="utf-8")
                            (ls_dir / "inner.txt").write_text("skip", encoding="utf-8")

                            # F7: SQLite DB with non-empty sibling -wal file.
                            waldb = session.dir / "waldb.sqlite"
                            conn = sqlite3.connect(waldb)
                            conn.execute("CREATE TABLE t(id INTEGER)")
                            conn.execute("PRAGMA user_version = 9")
                            conn.commit()
                            conn.close()
                            (session.dir / "waldb.sqlite-wal").write_bytes(b"non-empty-wal")

                            raise RuntimeError("original-boom")
            finally:
                os.umask(old_umask)

            lines = [ln for ln in buf.getvalue().splitlines() if ln.strip()]
            self.assertEqual(len(lines), 1)
            artifact_dir = Path(lines[0].split("=", 1)[1])

            # F6: every newly created parent dir component must be 0700.
            for component in (
                Path(failure_root) / "nested",
                nested_root,
                nested_root / "py-run-fixes",
                artifact_dir,
            ):
                self.assertEqual(stat.S_IMODE(component.stat().st_mode), 0o700, str(component))

            # F1/F2/F4 exclusions.
            for excluded in (
                "event.fifo",
                "ipc.sock",
                "core.json",
                "state/api-token",
                "data.sqlite3",
                "data.sqlite3-wal",
                ".gul-backup-abc",
                ".gul-state-xyz",
                "disguised.bin",
                "disguised-key.txt",
                "browser",
                "browser-blocked",
                "any-profile",
                "waldb.sqlite",
                "waldb.sqlite-wal",
            ):
                self.assertFalse((artifact_dir / excluded).exists(), f"{excluded} leaked")

            self.assertTrue((artifact_dir / "disguised.bin.summary.json").is_file())

            # F3 redactions.
            rot = (artifact_dir / "gul.log.1").read_text(encoding="utf-8")
            for secret in (
                "arr-csrf",
                "arr-bearer",
                "py-csrf",
                "py-cookie",
                "camel-csrf",
                "snake-csrf",
                "desk-c",
                "desk-s",
                "set-c",
                "set-s",
                "cap-v",
            ):
                self.assertNotIn(secret, rot)
            self.assertIn("rotated ok", rot)

            console_text = (artifact_dir / "console.json").read_text(encoding="utf-8")
            self.assertNotIn("pre-json-secret", console_text)
            self.assertNotIn("pre-json-camel", console_text)

            http_text = (artifact_dir / "http_rejections.json").read_text(encoding="utf-8")
            self.assertNotIn("http-secret", http_text)

            # F7 WAL staleness warning.
            wal_summary = json.loads(
                (artifact_dir / "waldb.sqlite.summary.json").read_text(encoding="utf-8")
            )
            self.assertTrue(wal_summary.get("wal_present"))
            self.assertIn("immutable=1", wal_summary.get("stale_risk", ""))

            # F4 skipped_count & truncated_count present.
            summary = json.loads((artifact_dir / "summary.json").read_text(encoding="utf-8"))
            self.assertGreaterEqual(summary["skipped_count"], 2)  # fifo + sock
            self.assertEqual(summary["truncated_count"], 0)


if __name__ == "__main__":
    unittest.main()
