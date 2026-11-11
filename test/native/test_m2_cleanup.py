"""Offline no-process unit tests for M2 identity-bound fault signaling and cleanup."""
import hashlib
import json
import os
import pathlib
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

HERE = pathlib.Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

import cleanup
import live
import m2_cleanup
import m2_live
import m2_loopback


class M2CleanupAndFaultTests(unittest.TestCase):
    def setUp(self):
        self.tempdir = tempfile.TemporaryDirectory(prefix="gul-m2-cleanup-", dir="/private/tmp")
        self.addCleanup(self.tempdir.cleanup)
        self.root = pathlib.Path(self.tempdir.name).resolve()
        self.root.chmod(0o700)
        self.home = self.root / "home"
        self.home.mkdir(mode=0o700)

        self.gul_bin = self.root / "gul"
        self.gul_bin.write_bytes(b"simulated-gul-host-binary")
        self.gul_bin.chmod(0o700)
        self.gul_sha = live.digest(self.gul_bin)

        self.h3_runtime_copy = self.home / "Library/Caches/Gul/runtime" / ("i-" + live.H3_SHA[:10]) / "dolgorae"
        self.h3_runtime_copy.parent.mkdir(parents=True)
        self.h3_runtime_copy.write_bytes(b"simulated-h3-runtime-binary")
        self.h3_runtime_copy.chmod(0o700)

        self.codex_bin = self.root / "codex"
        self.codex_bin.write_bytes(b"simulated-codex-binary")
        self.codex_bin.chmod(0o700)

    def test_receipt_publication_keeps_previous_json_until_encoding_finishes(self):
        path = self.home / "atomic-receipt.json"
        m2_cleanup.write_private_receipt(path, {"version": 1})

        def inspect_during_write(payload, output, **kwargs):
            output.write('{"incomplete":')
            output.flush()
            self.assertEqual(json.loads(path.read_text()), {"version": 1})
            raise RuntimeError("simulated encoder failure")

        with patch.object(m2_cleanup.json, "dump", side_effect=inspect_during_write):
            with self.assertRaisesRegex(RuntimeError, "encoder failure"):
                m2_cleanup.write_private_receipt(path, {"version": 2})
        self.assertEqual(json.loads(path.read_text()), {"version": 1})
        self.assertEqual(list(self.home.glob(".atomic-receipt.json.*")), [])
        m2_cleanup.write_private_receipt(path, {"version": 2})
        self.assertEqual(json.loads(path.read_text()), {"version": 2})
        self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_write_fixture_requests_permission_then_executes_once_before_final(self):
        transport = object.__new__(m2_loopback.M2Transport)
        transport.request = {"workspace": str(self.root / "workspace")}
        transport.lock = threading.Lock()
        transport.calls = 0
        emitted, stages = [], []
        def record(_handler, _response, items, _token, **kw):
            emitted.append(items[0])
            stages.append(kw.get("stage"))
        transport.frames_with_emission = record
        inputs = [{"role": "user", "content": "M2_FIRST_WRITE_APPROVAL first"}]
        transport.responses(None, {"input": inputs})
        permission = emitted[-1]
        self.assertIn("tools.request_permissions(", permission["input"])
        self.assertIn('"write":[', permission["input"])
        inputs.append({"type": "custom_tool_call_output", "call_id": permission["call_id"], "output": "approved"})
        transport.responses(None, {"input": inputs})
        command = emitted[-1]
        self.assertIn("tools.exec_command(", command["input"])
        self.assertNotEqual(command["call_id"], permission["call_id"])
        inputs.append({"type": "custom_tool_call_output", "call_id": command["call_id"], "output": "exit 0"})
        transport.responses(None, {"input": inputs})
        self.assertEqual(emitted[-1]["type"], "message")
        self.assertEqual(stages, ["approval", None, "answer"])

    def test_pool_permission_uses_selected_owned_workspace_and_rejects_unknown_slot(self):
        transport = object.__new__(m2_loopback.M2Transport)
        pool = [str(self.root / ("pool-%02d" % i)) for i in range(10)]
        transport.request = {"workspace": str(self.root / "primary"), "pool_workspaces": pool}
        transport.lock = threading.Lock()
        transport.calls = 0
        emitted = []
        transport.frames_with_emission = lambda _h, _r, items, _t, **_kw: emitted.extend(items)
        transport.responses(None, {"input": [{"role": "user", "content": "GUL_GATE_B_WRITE M2_POOL_WORKSPACE_INDEX=4"}]})
        self.assertIn(json.dumps(pool[4]), emitted[0]["input"])
        self.assertNotIn(json.dumps(transport.request["workspace"]), emitted[0]["input"])
        self.assertIn("m2-once-", emitted[0]["input"])
        with self.assertRaisesRegex(ValueError, "unapproved"):
            transport.responses(None, {"input": [{"role": "user", "content": "GUL_GATE_B_WRITE M2_POOL_WORKSPACE_INDEX=10"}]})

    def test_responses_fault_uses_actual_pending_rpc_identity(self):
        pending = {
            "schema": "gul.native-m2-pending/v1",
            "approval_sha256": "c" * 64,
            "run_id": "actual-provider-run",
            "idempotency_key": "actual-operation-key",
            "request_sha256": "d" * 64,
            "forwarded": False,
        }
        path = self.home / "m2-mid-submit-pending.json"
        m2_cleanup.write_private_receipt(path, pending)
        self.assertEqual(m2_cleanup.read_mid_submit_pending(self.home, "c" * 64), pending)
        with self.assertRaisesRegex(ValueError, "approved request"):
            m2_cleanup.read_mid_submit_pending(self.home, "e" * 64)
        transport = object.__new__(m2_loopback.M2Transport)
        transport.request = {
            "home": str(self.home),
            "images": {"gul": {"path": str(self.gul_bin), "sha256": self.gul_sha}},
        }
        transport.packet = {"approval_sha256": "c" * 64}
        transport.registry = object()
        transport.lock = threading.Lock()
        transport.mid_submit_killed_keys = set()
        transport.calls = 0
        transport.frames_with_emission = lambda *_args, **_kwargs: None
        with patch.object(m2_cleanup, "kill_owned_h3_gateway_mid_submit") as kill:
            transport.responses(None, {"input": [{"role": "user", "content": "M2_MID_SUBMIT_KILL_GATEWAY|guessed-run|guessed-key|bad"}]})
            self.assertEqual(kill.call_args.kwargs["run_id"], pending["run_id"])
            self.assertEqual(kill.call_args.kwargs["idempotency_key"], pending["idempotency_key"])
            self.assertEqual(kill.call_args.kwargs["request_sha256"], pending["request_sha256"])
            self.assertEqual(kill.call_args.kwargs["gul_image_path"], str(self.gul_bin))
            self.assertEqual(kill.call_args.kwargs["gul_image_sha256"], self.gul_sha)
        path.chmod(0o644)
        with self.assertRaisesRegex(ValueError, "unsafe"):
            m2_cleanup.read_mid_submit_pending(self.home, "c" * 64)

    def test_kernel_process_identity_reads_self_and_fails_closed_on_other_layout(self):
        self_ident = m2_cleanup.kernel_process_identity(os.getpid())
        self.assertIsNotNone(self_ident)
        self.assertEqual(self_ident["pid"], os.getpid())
        self.assertEqual(self_ident["uid"], os.getuid())
        self.assertEqual(self_ident["pgid"], os.getpgrp())
        self.assertGreater(self_ident["seconds"], 0)
        self.assertTrue(0 <= self_ident["microseconds"] < 1_000_000)
        self.assertIsNone(m2_cleanup.kernel_process_identity(999999))
        with self.assertRaisesRegex(ValueError, "invalid PID"):
            m2_cleanup.kernel_process_identity(1)
        with patch.object(m2_cleanup.sys, "platform", "linux"):
            with self.assertRaisesRegex(ValueError, "darwin/arm64"):
                m2_cleanup.kernel_process_identity(os.getpid())

    def test_owned_process_registry_refuses_preexisting_foreign_or_changed_birth(self):
        baseline = {41001: "Mon Nov 9 10:00:00 2026"}
        registry = m2_cleanup.OwnedProcessRegistry(baseline, allowed_root="/private/tmp")
        argv = [str(self.codex_bin), "app-server"]
        digest = live.digest(self.codex_bin)

        # Preexisting PID with same birth is refused
        with (
            patch.object(
                cleanup,
                "identity",
                return_value={"uid": os.getuid(), "pid": 41001, "pgid": 41001, "birth": "Mon Nov 9 10:00:00 2026", "argv": argv},
            ),
            patch.object(
                m2_cleanup,
                "kernel_process_identity",
                return_value={"uid": os.getuid(), "pid": 41001, "pgid": 41001, "seconds": 1700000000, "microseconds": 100},
            ),
        ):
            with self.assertRaisesRegex(ValueError, "preexisting"):
                registry.register("run_worker", 41001, 41001, argv, self.codex_bin, digest)

        # Foreign UID is refused
        with (
            patch.object(
                cleanup,
                "identity",
                return_value={"uid": os.getuid() + 1, "pid": 41002, "pgid": 41002, "birth": "Mon Nov 9 10:05:00 2026", "argv": argv},
            ),
            patch.object(
                m2_cleanup,
                "kernel_process_identity",
                return_value={"uid": os.getuid() + 1, "pid": 41002, "pgid": 41002, "seconds": 1700000300, "microseconds": 100},
            ),
        ):
            with self.assertRaisesRegex(ValueError, "foreign UID"):
                registry.register("run_worker", 41002, 41002, argv, self.codex_bin, digest)

        # Valid registration followed by ps birth change before signal is refused without calling os.kill
        calls = 0

        def changing_identity(pid, pgid, expected_argv):
            nonlocal calls
            calls += 1
            birth = "Mon Nov 9 10:05:00 2026" if calls == 1 else "Mon Nov 9 10:06:00 2026"
            return {"uid": os.getuid(), "pid": pid, "pgid": pgid, "birth": birth, "argv": expected_argv}

        with (
            patch.object(cleanup, "identity", side_effect=changing_identity),
            patch.object(
                m2_cleanup,
                "kernel_process_identity",
                return_value={"uid": os.getuid(), "pid": 41003, "pgid": 41003, "seconds": 1700000300, "microseconds": 250},
            ),
            patch.object(m2_cleanup.os, "kill") as mock_kill,
        ):
            registry.register("run_worker", 41003, 41003, argv, self.codex_bin, digest)
            with self.assertRaisesRegex(ValueError, "identity changed"):
                registry.signal_owned("run_worker", 41003)
            mock_kill.assert_not_called()

        # Valid registration followed by microsecond-only kernel birth change (same seconds and lstart) is refused before os.kill
        kcalls = 0

        def changing_kernel_usec(pid):
            nonlocal kcalls
            kcalls += 1
            usec = 500123 if kcalls == 1 else 500124
            return {"uid": os.getuid(), "pid": pid, "pgid": pid, "seconds": 1700000300, "microseconds": usec}

        with (
            patch.object(
                cleanup,
                "identity",
                return_value={"uid": os.getuid(), "pid": 41004, "pgid": 41004, "birth": "Mon Nov 9 10:05:00 2026", "argv": argv},
            ),
            patch.object(m2_cleanup, "kernel_process_identity", side_effect=changing_kernel_usec),
            patch.object(m2_cleanup.os, "kill") as mock_kill,
        ):
            registry.register("run_worker", 41004, 41004, argv, self.codex_bin, digest)
            with self.assertRaisesRegex(ValueError, "kernel identity changed"):
                registry.signal_owned("run_worker", 41004)
            mock_kill.assert_not_called()

    def test_signal_owned_captures_signaled_at_ns_before_kill_and_enforces_five_absence_samples(self):
        registry = m2_cleanup.OwnedProcessRegistry({}, allowed_root="/private/tmp")
        argv = [str(self.codex_bin), "app-server"]
        digest = live.digest(self.codex_bin)
        fixed_row = {"uid": os.getuid(), "pid": 42001, "pgid": 42001, "birth": "Mon Nov 9 10:15:00 2026", "argv": argv}
        fixed_kident = {"uid": os.getuid(), "pid": 42001, "pgid": 42001, "seconds": 1700000900, "microseconds": 333444}

        events = []
        clock_ns = [1_000_000_000]
        kill_seen_at_ns = []

        def fake_monotonic_ns():
            val = clock_ns[0]
            events.append(("monotonic_ns", val))
            clock_ns[0] += 1_000
            return val

        def fake_kill(pid, sig):
            kill_ns = clock_ns[0]
            kill_seen_at_ns.append(kill_ns)
            events.append(("os.kill", pid, sig, kill_ns))
            clock_ns[0] += 10_000

        # Simulate transient survival on sample 2 so consecutive counter resets and requires 5 consecutive samples
        absent_sequence = [True, False, True, True, True, True, True]
        sample_idx = [0]

        def fake_pid_absent(pid):
            idx = sample_idx[0]
            sample_idx[0] += 1
            is_absent = absent_sequence[idx]
            events.append(("pid_absent", pid, is_absent, clock_ns[0]))
            clock_ns[0] += 50_000_000
            return is_absent

        with (
            patch.object(cleanup, "identity", return_value=fixed_row),
            patch.object(m2_cleanup, "kernel_process_identity", return_value=fixed_kident),
            patch.object(cleanup, "pid_absent", side_effect=fake_pid_absent),
            patch.object(cleanup, "group_absent", return_value=True),
            patch.object(m2_cleanup.os, "kill", side_effect=fake_kill),
            patch.object(m2_cleanup.time, "monotonic_ns", side_effect=fake_monotonic_ns),
            patch.object(m2_cleanup.time, "sleep"),
        ):
            registry.register("run_worker", 42001, 42001, argv, self.codex_bin, digest)
            record = registry.signal_owned("run_worker", 42001, verify_group=True)

        self.assertEqual(len(kill_seen_at_ns), 1)
        self.assertLess(record["signaled_at_ns"], kill_seen_at_ns[0])
        self.assertEqual(events[0][0], "monotonic_ns")
        self.assertEqual(events[1][0], "os.kill")
        self.assertEqual(events[2][0], "pid_absent")
        self.assertEqual(sample_idx[0], 7)
        self.assertEqual(record["absence_samples"], 5)
        self.assertTrue(record["physical_absence"])
        self.assertEqual(
            set(record),
            {
                "role",
                "pid",
                "pgid",
                "birth",
                "image_sha256",
                "signal",
                "identity_rechecked",
                "physical_absence",
                "absence_samples",
                "signaled_at_ns",
            },
        )

    def test_mid_submit_gateway_kill_verifies_owner_json_host_and_child_and_writes_lookup_binding_receipt(self):
        owner_dir = self.home / "Library/Caches/Gul/runtime/g-001"
        owner_dir.mkdir(parents=True)
        owner_file = owner_dir / "owner.json"
        m2_cleanup.write_private_receipt(
            owner_file,
            {
                "version": 1,
                "host": {"pid": 50000, "seconds": 1700000001, "microseconds": 123456},
                "child": {"pid": 50001, "seconds": 1700000002, "microseconds": 654321},
                "executable_sha256": live.H3_SHA,
            },
        )

        host_argv = [
            str(self.gul_bin),
            "serve",
            "--data-directory",
            str(self.root / "data"),
            "--provider-home",
            str(self.home),
        ]
        child_argv = [str(self.h3_runtime_copy), "serve", "--socket", "/private/tmp/s.sock"]
        host_row = {"uid": os.getuid(), "pid": 50000, "pgid": 50000, "birth": "Mon Nov 9 10:59:59 2026", "argv": host_argv}
        child_row = {"uid": os.getuid(), "pid": 50001, "pgid": 50001, "birth": "Mon Nov 9 11:00:00 2026", "argv": child_argv}
        host_kident = {"uid": os.getuid(), "pid": 50000, "ppid": 40000, "pgid": 50000, "seconds": 1700000001, "microseconds": 123456}
        child_kident = {"uid": os.getuid(), "pid": 50001, "ppid": 50000, "pgid": 50001, "seconds": 1700000002, "microseconds": 654321}

        registry = m2_cleanup.OwnedProcessRegistry({}, allowed_root="/private/tmp")
        real_digest = live.digest

        def fake_digest(path):
            if pathlib.Path(path) == self.h3_runtime_copy:
                return live.H3_SHA
            return real_digest(path)

        def fake_inspect_row(pid):
            return {50000: host_row, 50001: child_row}.get(pid)

        def fake_cleanup_identity(pid, pgid, expected_argv):
            row = {50000: host_row, 50001: child_row}.get(pid)
            if row is None or row["pgid"] != pgid or row["argv"] != expected_argv:
                raise ValueError("fixture process identity differs")
            return dict(row)

        def fake_kernel_identity(pid):
            return {50000: host_kident, 50001: child_kident}.get(pid)

        with (
            patch.object(m2_cleanup, "inspect_process_row", side_effect=fake_inspect_row),
            patch.object(cleanup, "identity", side_effect=fake_cleanup_identity),
            patch.object(m2_cleanup, "kernel_process_identity", side_effect=fake_kernel_identity),
            patch.object(cleanup, "pid_absent", return_value=True),
            patch.object(live, "digest", side_effect=fake_digest),
            patch.object(m2_cleanup.os, "kill") as mock_kill,
            patch.object(m2_cleanup.time, "sleep"),
        ):
            receipt = m2_cleanup.kill_owned_h3_gateway_mid_submit(
                home=self.home,
                registry=registry,
                approval_sha256="c" * 64,
                run_id="run-mid-submit-1",
                idempotency_key="idem-mid-submit-1",
                request_sha256="d" * 64,
                gul_image_path=self.gul_bin,
                gul_image_sha256=self.gul_sha,
            )
            mock_kill.assert_called_once_with(50001, m2_cleanup.signal.SIGTERM)
            self.assertTrue(receipt["handoff_observed_at_loopback"])
            self.assertEqual(receipt["idempotency_key"], "idem-mid-submit-1")

        loss_receipt_path = self.home / "m2-mid-submit-gateway-loss-receipt.json"
        self.assertTrue(loss_receipt_path.exists())
        self.assertEqual(loss_receipt_path.stat().st_mode & 0o777, 0o600)
        self.assertFalse((self.home / "m2-mid-submit-receipt.json").exists())

    def test_mid_submit_gateway_kill_refuses_owner_symlink_mode_uid_nlink_host_and_usec_mismatches_before_signal(self):
        owner_dir = self.home / "Library/Caches/Gul/runtime/g-001"
        owner_dir.mkdir(parents=True)
        owner_file = owner_dir / "owner.json"
        valid_owner = {
            "version": 1,
            "host": {"pid": 50000, "seconds": 1700000001, "microseconds": 123456},
            "child": {"pid": 50001, "seconds": 1700000002, "microseconds": 654321},
            "executable_sha256": live.H3_SHA,
        }
        host_argv = [str(self.gul_bin), "serve", "--provider-home", str(self.home)]
        child_argv = [str(self.h3_runtime_copy), "serve", "--socket", "/private/tmp/s.sock"]
        host_row = {"uid": os.getuid(), "pid": 50000, "pgid": 50000, "birth": "Mon Nov 9 10:59:59 2026", "argv": host_argv}
        child_row = {"uid": os.getuid(), "pid": 50001, "pgid": 50001, "birth": "Mon Nov 9 11:00:00 2026", "argv": child_argv}
        host_kident = {"uid": os.getuid(), "pid": 50000, "ppid": 40000, "pgid": 50000, "seconds": 1700000001, "microseconds": 123456}
        child_kident = {"uid": os.getuid(), "pid": 50001, "ppid": 50000, "pgid": 50001, "seconds": 1700000002, "microseconds": 654321}

        real_digest = live.digest

        def fake_digest(path):
            if pathlib.Path(path) == self.h3_runtime_copy:
                return live.H3_SHA
            return real_digest(path)

        def call_kill(registry=None):
            reg = registry or m2_cleanup.OwnedProcessRegistry({}, allowed_root="/private/tmp")
            return m2_cleanup.kill_owned_h3_gateway_mid_submit(
                home=self.home,
                registry=reg,
                approval_sha256="c" * 64,
                run_id="run-mid-submit-1",
                idempotency_key="idem-mid-submit-1",
                request_sha256="d" * 64,
                gul_image_path=self.gul_bin,
                gul_image_sha256=self.gul_sha,
            )

        with (
            patch.object(m2_cleanup, "inspect_process_row", side_effect=lambda pid: {50000: host_row, 50001: child_row}.get(pid)),
            patch.object(cleanup, "identity", side_effect=lambda pid, pgid, argv: dict({50000: host_row, 50001: child_row}[pid])),
            patch.object(m2_cleanup, "kernel_process_identity", side_effect=lambda pid: {50000: host_kident, 50001: child_kident}.get(pid)),
            patch.object(live, "digest", side_effect=fake_digest),
            patch.object(m2_cleanup.os, "kill") as mock_kill,
        ):
            # 1. Symlink owner.json refused via O_NOFOLLOW
            target_json = self.root / "real-owner.json"
            m2_cleanup.write_private_receipt(target_json, valid_owner)
            owner_file.symlink_to(target_json)
            with self.assertRaisesRegex(ValueError, "unsafe or unreadable gateway owner.json"):
                call_kill()
            owner_file.unlink()

            # 2. Mode != 0600 refused
            m2_cleanup.write_private_receipt(owner_file, valid_owner)
            owner_file.chmod(0o644)
            with self.assertRaisesRegex(ValueError, "unsafe gateway owner.json"):
                call_kill()
            owner_file.chmod(0o600)

            # 3. Hardlink (st_nlink > 1) refused
            hardlink_path = owner_dir / "owner-link.json"
            os.link(owner_file, hardlink_path)
            with self.assertRaisesRegex(ValueError, "unsafe gateway owner.json"):
                call_kill()
            hardlink_path.unlink()

            # 4. Foreign UID on owner.json refused
            real_fstat = os.fstat

            def fake_foreign_fstat(fd):
                st = real_fstat(fd)
                return os.stat_result((st.st_mode, st.st_ino, st.st_dev, st.st_nlink, st.st_uid + 1, st.st_gid, st.st_size, st.st_atime, st.st_mtime, st.st_ctime))

            with patch.object(m2_cleanup.os, "fstat", side_effect=fake_foreign_fstat):
                with self.assertRaisesRegex(ValueError, "unsafe gateway owner.json"):
                    call_kill()

            # 5. Host kernel microsecond mismatch (same seconds, different microseconds) refused
            bad_host_usec = {**host_kident, "microseconds": 123457}
            with patch.object(
                m2_cleanup,
                "kernel_process_identity",
                side_effect=lambda pid: {50000: bad_host_usec, 50001: child_kident}.get(pid),
            ):
                with self.assertRaisesRegex(ValueError, "host does not match live kernel"):
                    call_kill()

            # 6. Host unverified binary / wrong argv (never infer from process name or child) refused
            unverified_host_row = {**host_row, "argv": ["/usr/local/bin/gul", "serve", "--provider-home", str(self.home)]}
            with patch.object(
                m2_cleanup,
                "inspect_process_row",
                side_effect=lambda pid: {50000: unverified_host_row, 50001: child_row}.get(pid),
            ):
                with self.assertRaisesRegex(ValueError, "host argv does not match pinned Gul"):
                    call_kill()

            # 7. Host preexisting in baseline refused
            baseline_reg = m2_cleanup.OwnedProcessRegistry({50000: host_row["birth"]}, allowed_root="/private/tmp")
            with self.assertRaisesRegex(ValueError, "host matches preexisting baseline"):
                call_kill(registry=baseline_reg)

            # 8. Child microsecond birth mismatch (same seconds/lstart, different microseconds) refused
            bad_child_usec = {**child_kident, "microseconds": 654322}
            with patch.object(
                m2_cleanup,
                "kernel_process_identity",
                side_effect=lambda pid: {50000: host_kident, 50001: bad_child_usec}.get(pid),
            ):
                with self.assertRaisesRegex(ValueError, "child does not match live kernel"):
                    call_kill()

            # 9. Child PPID mismatch against owner.json host.pid refused
            bad_child_ppid = {**child_kident, "ppid": 49999}
            with patch.object(
                m2_cleanup,
                "kernel_process_identity",
                side_effect=lambda pid: {50000: host_kident, 50001: bad_child_ppid}.get(pid),
            ):
                with self.assertRaisesRegex(ValueError, "child does not match live kernel"):
                    call_kill()

            mock_kill.assert_not_called()

    def test_secondary_gateway_stop_receipt_omits_unobserved_admitted_worker_preserved(self):
        registry = m2_cleanup.OwnedProcessRegistry({}, allowed_root="/private/tmp")
        sec_bin = self.root / "dolgorae-task093"
        sec_bin.write_bytes(b"simulated-task093-binary")
        sec_bin.chmod(0o700)
        argv = [str(sec_bin), "serve", "--socket", "/private/tmp/sec.sock"]
        row = {"uid": os.getuid(), "pid": 70001, "pgid": 70001, "birth": "Mon Nov 9 11:20:00 2026", "argv": argv}
        kident = {"uid": os.getuid(), "pid": 70001, "pgid": 70001, "seconds": 1700001200, "microseconds": 777}

        with (
            patch.object(cleanup, "identity", return_value=row),
            patch.object(m2_cleanup, "kernel_process_identity", return_value=kident),
            patch.object(cleanup, "pid_absent", return_value=True),
            patch.object(live, "digest", return_value=m2_live.TASK093_H3_SHA),
            patch.object(m2_cleanup.os, "kill") as mock_kill,
            patch.object(m2_cleanup.time, "sleep"),
        ):
            registry.register("secondary_h3_gateway", 70001, 70001, argv, sec_bin, m2_live.TASK093_H3_SHA)
            receipt = m2_cleanup.stop_secondary_h3_gateway_only(home=self.home, registry=registry, pid=70001)
            mock_kill.assert_called_once_with(70001, m2_cleanup.signal.SIGTERM)

        self.assertNotIn("admitted_worker_preserved", receipt)
        self.assertEqual(set(receipt), {"schema", "secondary_h3_sha256", "signal_record"})
        persisted = json.loads((self.home / "m2-secondary-gateway-stop-receipt.json").read_text())
        self.assertNotIn("admitted_worker_preserved", persisted)
        self.assertEqual(set(persisted), {"schema", "secondary_h3_sha256", "signal_record"})

    def test_worker_loss_kills_only_verified_run_worker_and_records_0600_receipt(self):
        request = {
            "home": str(self.home),
            "workspace": str(self.root / "ws"),
            "images": {
                "h3": {"path": "/private/tmp/h3", "sha256": live.H3_SHA},
                "codex": {"path": str(self.codex_bin), "sha256": live.CODEX_SHA},
            },
        }
        packet = {"environment": {}, "approval_sha256": "e" * 64}
        registry = m2_cleanup.OwnedProcessRegistry({}, allowed_root="/private/tmp")
        worker_image = self.home / "Library/Caches/Gul/runtime" / ("i-" + live.H3_SHA[:10]) / "dolgorae"
        argv = [str(worker_image), "__worker", "--bootstrap", str(self.home / "worker-bootstrap.json")]
        row = {"uid": os.getuid(), "pid": 60001, "pgid": 60001, "birth": "Mon Nov 9 11:10:00 2026", "argv": argv}
        kident = {"uid": os.getuid(), "pid": 60001, "pgid": 60001, "seconds": 1700000600, "microseconds": 888999}
        orphan_obs = {
            "ok": True,
            "data": {
                "candidates": [
                    {
                        "verdict": "owned",
                        "kind": "worker",
                        "run_id": "run-worker-loss-1",
                        "owner_root": str(self.home / ".dolgorae"),
                        "pid": 60001,
                        "process_group_id": 60001,
                    }
                ]
            },
        }

        with (
            patch.object(cleanup, "public", return_value=orphan_obs),
            patch.object(m2_cleanup, "inspect_process_row", return_value=row),
            patch.object(cleanup, "identity", return_value=row),
            patch.object(m2_cleanup, "kernel_process_identity", return_value=kident),
            patch.object(cleanup, "pid_absent", return_value=True),
            patch.object(cleanup, "group_absent", return_value=True),
            patch.object(live, "digest", return_value=live.H3_SHA),
            patch.object(m2_cleanup.os, "kill") as mock_kill,
            patch.object(m2_cleanup.time, "sleep"),
        ):
            receipt = m2_cleanup.kill_owned_run_worker(
                request=request,
                packet=packet,
                registry=registry,
                run_id="run-worker-loss-1",
            )
            mock_kill.assert_called_once_with(60001, m2_cleanup.signal.SIGTERM)
            self.assertEqual(receipt["run_id"], "run-worker-loss-1")
            self.assertTrue(receipt["signal_record"]["physical_absence"])
            self.assertEqual((self.home / "m2-worker-loss-receipt.json").stat().st_mode & 0o777, 0o600)

    def test_legacy_v013_seeding_executes_exact_cli_order_and_writes_output_receipt(self):
        seed_home = self.root / "legacy-home"
        seed_ws = self.root / "legacy-ws"
        seed_home.mkdir(mode=0o700)
        seed_ws.mkdir(mode=0o700)
        v013_bin = self.root / "dolgorae-v0.1.3"
        v013_bin.write_bytes(b"simulated-v013-binary")
        v013_bin.chmod(0o700)

        receipt_path = seed_home / "m2-legacy-seed-receipt.json"
        codex_home = self.root / "codex-home"
        codex_home.mkdir(mode=0o700)
        (codex_home / "config.toml").write_text("fixture = true\n")
        (codex_home / "config.toml").chmod(0o600)
        request = {
            "codex_home": str(codex_home),
            "images": {
                "legacy_v013": {"path": str(v013_bin), "sha256": m2_live.V013_EXECUTABLE_SHA},
                "codex": {"path": str(self.codex_bin), "sha256": live.CODEX_SHA},
            },
            "legacy_seed": {
                "source_commit": m2_live.V013_SOURCE_COMMIT,
                "prepared_input_manifest": str(self.root / "legacy-artifact-prepared.json"),
                "seed_workspace": str(seed_ws),
                "seed_home": str(seed_home),
                "seed_receipt_path": str(receipt_path),
                "seed_specs": [
                    {
                        "label": "legacy-v013-migrated-verified",
                        "profile_name": live.PROFILE,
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
        }
        packet = {
            "environment": {"PATH": "/usr/bin:/bin"},
            "legacy_prepared_input_manifest_sha256": "f" * 64,
        }

        real_digest = live.digest

        def fake_digest(p):
            if pathlib.Path(p) == v013_bin:
                return m2_live.V013_EXECUTABLE_SHA
            return real_digest(p)

        recorded_cmds = []

        class FakeCompleted:
            def __init__(self, stdout):
                self.returncode = 0
                self.stdout = stdout
                self.stderr = ""

        def fake_run(cmd, **_kwargs):
            recorded_cmds.append(list(cmd))
            if cmd[1:3] == ["init", str(seed_ws)]:
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {"workspace_id": "ws-013", "canonical_path": str(seed_ws)}}))
            if cmd[1:3] == ["profile", "list"]:
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {"profiles": []}}))
            if cmd[1:3] == ["profile", "show"]:
                data = {"argv": [str(self.codex_bin)], "codex_home": str(seed_home / "codex"),
                        "environment": {"PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "LANG": "C", "LC_ALL": "C"},
                        "native_subagents": "enabled"}
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": data}))
            if cmd[1:4] == ["profile", "server", "status"]:
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {"lifecycle": "stopped", "state": None, "server_key": "d" * 64}}))
            if cmd[1:4] == ["operator", "credential", "initialize"]:
                operator = pathlib.Path(cmd[cmd.index("--output") + 1])
                operator.write_text("{}")
                operator.chmod(0o600)
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {}}))
            if cmd[1:3] == ["profile", "add"]:
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {"profile_name": live.PROFILE}}))
            if cmd[1:4] == ["profile", "server", "start"]:
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {"state": "ready"}}))
            if cmd[1:4] == ["controller", "credential", "create"]:
                out_idx = cmd.index("--output") + 1
                cpath = pathlib.Path(cmd[out_idx])
                cpath.write_text('{"schema_version":1,"controller_id":"ctrl-013"}')
                cpath.chmod(0o600)
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {"controller": {"controller_id": "ctrl-013", "generation": 1}}}))
            if cmd[1] == "run":
                return FakeCompleted(
                    json.dumps(
                        {
                            "schema_version": 2,
                            "ok": True,
                            "data": {
                                "run_id": "01950000-0000-7000-8000-000000000013",
                                "workspace_id": "ws-013",
                                "state": "idle",
                                "state_variant": "dedicated_unstarted",
                                "controller": {"controller_id": "ctrl-013", "generation": 1},
                            },
                        }
                    )
                )
            if cmd[1:4] == ["profile", "server", "stop"]:
                return FakeCompleted(json.dumps({"schema_version": 2, "ok": True, "data": {}}))
            raise AssertionError(f"unexpected command: {cmd}")

        with (
            patch.object(live, "digest", side_effect=fake_digest),
            patch.object(m2_loopback.subprocess, "run", side_effect=fake_run),
        ):
            receipt = m2_loopback.seed_legacy_v013_records(request, packet)

        run_cmd = [c for c in recorded_cmds if c[1] == "run"][0]
        # Verify exact v0.1.3 CLI order: run --controller-file C start --workspace W ...
        self.assertEqual(run_cmd[1:4], ["run", "--controller-file", str(seed_home / "v013-interactive-carrier.json")])
        self.assertEqual(run_cmd[4], "start")
        self.assertEqual(receipt["schema"], "gul.native-m2-legacy-seed-receipt/v1")
        self.assertFalse(receipt["synthetic_records"])
        self.assertEqual(receipt["seeded_records"][0]["run_id"], "01950000-0000-7000-8000-000000000013")
        self.assertTrue(receipt_path.exists())
        self.assertEqual(receipt_path.stat().st_mode & 0o777, 0o600)


if __name__ == "__main__":
    unittest.main()
