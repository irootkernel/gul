"""Identity-bound fault signaling and 3-phase cleanup for the M2 native campaign.

Every fault kill (owned H3 gateway mid-Submit, owned run worker loss, secondary
TASK-093 gateway boundary stop) resolves its target through OwnedProcessRegistry
and rechecks UID, PID, PGID, birth (both ps lstart and macOS kern.proc.pid
seconds/microseconds), full argv, and executable SHA256 immediately before
sending SIGTERM. Foreign or preexisting processes are refused.
"""
import ctypes
import errno
import json
import os
import pathlib
import shlex
import signal
import stat
import struct
import subprocess
import sys
import tempfile
import time

import cleanup
import live
import m2_live

_LIBC = None

_CTL_KERN = 1
_KERN_PROC = 14
_KERN_PROC_PID = 1
_KINFO_PROC_SIZE = 648
_SZOMB = 5


def _get_libc():
    global _LIBC
    if _LIBC is None:
        libc = ctypes.CDLL("/usr/lib/libSystem.B.dylib", use_errno=True)
        libc.sysctl.argtypes = [
            ctypes.POINTER(ctypes.c_int),
            ctypes.c_uint,
            ctypes.c_void_p,
            ctypes.POINTER(ctypes.c_size_t),
            ctypes.c_void_p,
            ctypes.c_size_t,
        ]
        libc.sysctl.restype = ctypes.c_int
        _LIBC = libc
    return _LIBC


def _unique_json_pairs(pairs):
    out = {}
    for key, value in pairs:
        if key in out:
            raise ValueError("duplicate JSON field")
        out[key] = value
    return out


def write_private_receipt(path, payload):
    """Publish a complete private receipt; readers never see partial JSON."""
    path = pathlib.Path(path)
    try:
        prior = path.lstat()
    except FileNotFoundError:
        prior = None
    if prior is not None and (
        not stat.S_ISREG(prior.st_mode)
        or stat.S_IMODE(prior.st_mode) != 0o600
        or prior.st_uid != os.getuid()
        or prior.st_nlink != 1
    ):
        raise ValueError("refusing to replace an unsafe receipt")
    descriptor, temporary = tempfile.mkstemp(prefix="." + path.name + ".", dir=path.parent)
    try:
        with os.fdopen(descriptor, "w", encoding="utf-8") as output:
            json.dump(payload, output, sort_keys=True)
            output.flush()
            os.fsync(output.fileno())
        os.replace(temporary, path)
    finally:
        pathlib.Path(temporary).unlink(missing_ok=True)


def read_mid_submit_pending(home, approval_sha256):
    """Use the actual forwarded RPC identity, never IDs embedded in a prompt."""
    path = pathlib.Path(home) / "m2-mid-submit-pending.json"
    descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(descriptor, "r", encoding="utf-8") as source:
        info = os.fstat(source.fileno())
        if (
            not stat.S_ISREG(info.st_mode)
            or stat.S_IMODE(info.st_mode) != 0o600
            or info.st_uid != os.getuid()
            or info.st_nlink != 1
            or info.st_size > 4096
        ):
            raise ValueError("unsafe mid-Submit pending receipt")
        pending = json.load(source, object_pairs_hook=_unique_json_pairs)
    if (
        set(pending) != {"schema", "approval_sha256", "run_id", "idempotency_key", "request_sha256", "forwarded"}
        or pending["schema"] != "gul.native-m2-pending/v1"
        or pending["approval_sha256"] != approval_sha256
        or pending["forwarded"] is not False
        or not isinstance(pending["run_id"], str)
        or not pending["run_id"]
        or not isinstance(pending["idempotency_key"], str)
        or not pending["idempotency_key"]
        or not isinstance(pending["request_sha256"], str)
        or len(pending["request_sha256"]) != 64
        or any(c not in "0123456789abcdef" for c in pending["request_sha256"])
    ):
        raise ValueError("mid-Submit pending receipt does not match the approved request")
    return pending


def kernel_process_identity(pid):
    """Read macOS arm64 kern.proc.pid 648-byte kinfo_proc identity matching internal/gateway/ownership_darwin.go."""
    if sys.platform != "darwin" or os.uname().machine != "arm64":
        raise ValueError("kern.proc.pid 648-byte kinfo_proc ABI requires darwin/arm64")
    if type(pid) is not int or pid <= 1:
        raise ValueError("invalid PID for kernel process identity")
    libc = _get_libc()
    mib = (ctypes.c_int * 4)(_CTL_KERN, _KERN_PROC, _KERN_PROC_PID, pid)
    size = ctypes.c_size_t(_KINFO_PROC_SIZE)
    buf = ctypes.create_string_buffer(_KINFO_PROC_SIZE)
    rc = libc.sysctl(mib, 4, buf, ctypes.byref(size), None, 0)
    if rc != 0:
        err = ctypes.get_errno()
        if err == errno.ESRCH:
            return None
        raise OSError(err, os.strerror(err))
    if size.value == 0:
        return None
    if size.value != _KINFO_PROC_SIZE:
        raise ValueError(f"unexpected kinfo_proc size: {size.value}")
    raw = buf.raw
    seconds, microseconds = struct.unpack_from("<qi", raw, 0)
    p_stat = struct.unpack_from("<b", raw, 36)[0]
    p_pid = struct.unpack_from("<i", raw, 40)[0]
    uid = struct.unpack_from("<I", raw, 420)[0]
    ppid = struct.unpack_from("<i", raw, 560)[0]
    pgid = struct.unpack_from("<i", raw, 564)[0]
    if p_pid != pid or p_stat == _SZOMB:
        return None
    return {
        "uid": int(uid),
        "pid": int(p_pid),
        "ppid": int(ppid),
        "pgid": int(pgid),
        "seconds": int(seconds),
        "microseconds": int(microseconds),
    }


def read_gateway_owner(owner_file, expected_sha256=live.H3_SHA):
    """Read and validate a private 0600 single-link gateway owner.json without following symlinks."""
    path = pathlib.Path(owner_file)
    parent = path.parent
    try:
        parent_stat = parent.lstat()
    except OSError as exc:
        raise ValueError("gateway owner parent directory missing or inaccessible") from exc
    if (
        not stat.S_ISDIR(parent_stat.st_mode)
        or parent_stat.st_uid != os.getuid()
        or (parent_stat.st_mode & 0o022) != 0
    ):
        raise ValueError("unsafe gateway owner parent directory")

    try:
        descriptor = os.open(path, os.O_RDONLY | os.O_NOFOLLOW)
    except OSError as exc:
        raise ValueError("unsafe or unreadable gateway owner.json") from exc

    with os.fdopen(descriptor, "r", encoding="utf-8") as source:
        info = os.fstat(source.fileno())
        if (
            not stat.S_ISREG(info.st_mode)
            or stat.S_IMODE(info.st_mode) != 0o600
            or info.st_uid != os.getuid()
            or info.st_nlink != 1
            or info.st_size <= 0
            or info.st_size > 4096
        ):
            raise ValueError("unsafe gateway owner.json")
        try:
            owner_data = json.load(source, object_pairs_hook=_unique_json_pairs)
        except Exception as exc:
            raise ValueError("invalid gateway owner.json encoding") from exc

    if (
        not isinstance(owner_data, dict)
        or set(owner_data) != {"version", "host", "child", "executable_sha256"}
        or type(owner_data["version"]) is not int
        or owner_data["version"] != 1
        or owner_data["executable_sha256"] != expected_sha256
    ):
        raise ValueError("gateway owner.json does not match required version:1/executable_sha256 schema")

    for role_key in ("host", "child"):
        ident = owner_data[role_key]
        if (
            not isinstance(ident, dict)
            or set(ident) != {"pid", "seconds", "microseconds"}
            or type(ident["pid"]) is not int
            or ident["pid"] <= 1
            or type(ident["seconds"]) is not int
            or ident["seconds"] <= 0
            or type(ident["microseconds"]) is not int
            or not 0 <= ident["microseconds"] < 1_000_000
        ):
            raise ValueError(f"gateway owner.json has invalid {role_key} identity")

    if owner_data["host"]["pid"] == owner_data["child"]["pid"]:
        raise ValueError("gateway owner.json host and child PIDs must be distinct")

    return owner_data


def _argv_has_option_value(argv, flag, expected_value):
    for idx, token in enumerate(argv):
        if token == flag and idx + 1 < len(argv) and argv[idx + 1] == expected_value:
            return True
        if token == f"{flag}={expected_value}":
            return True
    return False


def inspect_process_row(pid):
    completed = subprocess.run(
        ["/bin/ps", "-ww", "-p", str(pid), "-o", "uid=,pid=,pgid=,lstart=,command="],
        capture_output=True,
        text=True,
        timeout=10,
    )
    if not completed.stdout.strip():
        return None
    fields = completed.stdout.strip().split(None, 8)
    if len(fields) != 9:
        raise ValueError("unexpected ps column layout")
    return {
        "uid": int(fields[0]),
        "pid": int(fields[1]),
        "pgid": int(fields[2]),
        "birth": " ".join(fields[3:8]),
        "argv": shlex.split(fields[8]),
    }


def verify_gul_host_process(
    host_ident,
    *,
    home,
    registry,
    gul_image_path,
    gul_image_sha256,
):
    """Verify that owner.json host is the actual live owned Gul host running the pinned Gul image."""
    if (
        not isinstance(gul_image_sha256, str)
        or len(gul_image_sha256) != 64
        or any(c not in "0123456789abcdef" for c in gul_image_sha256)
    ):
        raise ValueError("invalid pinned Gul host SHA256")

    gul_img = pathlib.Path(gul_image_path)
    if (
        not gul_img.is_absolute()
        or gul_img.is_symlink()
        or not gul_img.is_file()
        or not gul_img.is_relative_to(registry.allowed_root)
    ):
        raise ValueError("Gul host image must be a physical regular file under allowed root")
    gul_stat = gul_img.lstat()
    if gul_stat.st_uid != os.getuid() or (gul_stat.st_mode & 0o022) != 0 or (gul_stat.st_mode & 0o100) == 0:
        raise ValueError("Gul host image must be an owned non-group/world-writable executable")
    if live.digest(gul_img) != gul_image_sha256:
        raise ValueError("Gul host image SHA256 mismatch")

    host_pid = host_ident["pid"]
    expected_birth = (host_ident["seconds"], host_ident["microseconds"])

    host_kernel = kernel_process_identity(host_pid)
    if (
        host_kernel is None
        or host_kernel["uid"] != os.getuid()
        or host_kernel["pid"] != host_pid
        or (host_kernel["seconds"], host_kernel["microseconds"]) != expected_birth
    ):
        raise ValueError("gateway owner.json host does not match live kernel process identity")

    host_row = inspect_process_row(host_pid)
    if (
        host_row is None
        or host_row["uid"] != os.getuid()
        or host_row["pid"] != host_pid
        or type(host_row["pgid"]) is not int
        or host_row["pgid"] <= 1
        or ("pgid" in host_kernel and host_kernel["pgid"] != host_row["pgid"])
    ):
        raise ValueError("gateway owner.json host process row mismatch")

    if (
        registry.baseline_identity.get(host_pid) == host_row["birth"]
        or registry.baseline_identity.get(host_pid) == expected_birth
    ):
        raise ValueError("gateway owner.json host matches preexisting baseline process")

    host_argv = host_row["argv"]
    home_str = str(pathlib.Path(home))
    if (
        not isinstance(host_argv, list)
        or len(host_argv) < 4
        or host_argv[0] != str(gul_img)
        or host_argv[1] != "serve"
        or not _argv_has_option_value(host_argv, "--provider-home", home_str)
    ):
        raise ValueError("gateway owner.json host argv does not match pinned Gul serve for isolated HOME")

    verified_host = cleanup.identity(host_pid, host_row["pgid"], host_argv)
    if (
        verified_host is None
        or verified_host["uid"] != os.getuid()
        or verified_host["birth"] != host_row["birth"]
    ):
        raise ValueError("gateway owner.json host identity recheck failed")

    return {
        "uid": verified_host["uid"],
        "pid": host_pid,
        "pgid": host_row["pgid"],
        "birth": verified_host["birth"],
        "seconds": host_ident["seconds"],
        "microseconds": host_ident["microseconds"],
        "argv": list(host_argv),
        "image_path": str(gul_img),
        "image_sha256": gul_image_sha256,
    }


class OwnedProcessRegistry:
    """Tracks owned processes started during this M2 run and fences fault signals."""

    def __init__(self, baseline_identity, allowed_root="/private/tmp"):
        self.baseline_identity = dict(baseline_identity or {})
        self.allowed_root = pathlib.Path(allowed_root)
        self.entries = {}
        self.kernel_births = {}
        self.signal_log = []

    def register(self, role, pid, pgid, argv, image_path, expected_image_sha256, *, kernel_birth=None):
        if type(pid) is not int or pid <= 1 or type(pgid) is not int or pgid <= 1:
            raise ValueError("invalid PID or PGID for owned process registration")
        if not isinstance(argv, list) or not argv or not all(isinstance(a, str) and a for a in argv):
            raise ValueError("non-empty argv list required for owned process registration")

        img = pathlib.Path(image_path)
        if not img.is_absolute() or img.is_symlink() or not img.is_file() or not img.is_relative_to(self.allowed_root):
            raise ValueError("owned process image must be a physical regular file under allowed root")
        if live.digest(img) != expected_image_sha256:
            raise ValueError("owned process image SHA256 mismatch")
        if argv[0] != str(img):
            raise ValueError("owned process argv[0] must match verified image_path")

        verified = cleanup.identity(pid, pgid, argv)
        if verified is None:
            raise ValueError("process disappeared before registration")
        if verified["uid"] != os.getuid():
            raise ValueError("foreign UID refused")
        if self.baseline_identity.get(pid) == verified["birth"]:
            raise ValueError("preexisting process from baseline refused")

        kident = kernel_process_identity(pid)
        if kident is None:
            raise ValueError("process kernel identity disappeared before registration")
        if kident["uid"] != os.getuid() or kident["pid"] != pid:
            raise ValueError("process kernel UID/PID mismatch")
        if "pgid" in kident and kident["pgid"] != pgid:
            raise ValueError("process kernel PGID mismatch")
        actual_kernel_birth = (kident["seconds"], kident["microseconds"])
        if (
            type(actual_kernel_birth[0]) is not int
            or actual_kernel_birth[0] <= 0
            or type(actual_kernel_birth[1]) is not int
            or not 0 <= actual_kernel_birth[1] < 1_000_000
        ):
            raise ValueError("invalid kernel process birth timestamp")
        if kernel_birth is not None and actual_kernel_birth != tuple(kernel_birth):
            raise ValueError("process kernel birth (seconds, microseconds) mismatch")
        if self.baseline_identity.get(pid) == actual_kernel_birth:
            raise ValueError("preexisting process kernel birth from baseline refused")

        entry = {
            "role": role,
            "uid": verified["uid"],
            "pid": pid,
            "pgid": pgid,
            "birth": verified["birth"],
            "argv": list(argv),
            "image_path": str(img),
            "image_sha256": expected_image_sha256,
        }
        self.entries[(role, pid)] = entry
        self.kernel_births[(role, pid)] = actual_kernel_birth
        return dict(entry)

    def signal_owned(self, role, pid, sig=signal.SIGTERM, verify_group=False, timeout_sec=15.0):
        entry = self.entries.get((role, pid))
        if entry is None:
            raise ValueError(f"refusing to signal unregistered process ({role}, pid={pid})")
        if entry["uid"] != os.getuid():
            raise ValueError("registered process UID mismatch")
        expected_kernel_birth = self.kernel_births.get((role, pid))
        if expected_kernel_birth is None:
            raise ValueError("registered process missing kernel birth identity")
        if (
            self.baseline_identity.get(pid) == entry["birth"]
            or self.baseline_identity.get(pid) == expected_kernel_birth
        ):
            raise ValueError("registered process matches preexisting baseline identity")

        img = pathlib.Path(entry["image_path"])
        if img.is_symlink() or not img.is_file() or live.digest(img) != entry["image_sha256"]:
            raise ValueError("owned process image changed before signal")

        rechecked = cleanup.identity(pid, entry["pgid"], entry["argv"])
        if rechecked is None or rechecked["birth"] != entry["birth"] or rechecked["uid"] != entry["uid"]:
            raise ValueError("owned process identity changed or disappeared before signal")

        rechecked_kernel = kernel_process_identity(pid)
        if (
            rechecked_kernel is None
            or rechecked_kernel["uid"] != entry["uid"]
            or rechecked_kernel["pid"] != pid
            or ("pgid" in rechecked_kernel and rechecked_kernel["pgid"] != entry["pgid"])
            or (rechecked_kernel["seconds"], rechecked_kernel["microseconds"]) != expected_kernel_birth
        ):
            raise ValueError("owned process kernel identity changed or disappeared before signal")

        signaled_at_ns = time.monotonic_ns()
        os.kill(pid, sig)
        deadline = time.monotonic() + timeout_sec
        absence_samples = 0
        while time.monotonic() < deadline:
            absent = cleanup.pid_absent(pid) and (not verify_group or cleanup.group_absent(entry["pgid"]))
            absence_samples = absence_samples + 1 if absent else 0
            if absence_samples >= 5:
                record = {
                    "role": role,
                    "pid": pid,
                    "pgid": entry["pgid"],
                    "birth": entry["birth"],
                    "image_sha256": entry["image_sha256"],
                    "signal": signal.Signals(sig).name,
                    "identity_rechecked": True,
                    "physical_absence": True,
                    "absence_samples": absence_samples,
                    "signaled_at_ns": signaled_at_ns,
                }
                self.signal_log.append(record)
                return record
            time.sleep(0.05)
        raise ValueError(f"owned process ({role}, pid={pid}) did not exit within {timeout_sec}s")


def kill_owned_h3_gateway_mid_submit(
    *,
    home,
    registry,
    approval_sha256,
    run_id,
    idempotency_key,
    request_sha256,
    gul_image_path,
    gul_image_sha256,
):
    """Terminates the actual owned H3 gateway mid-Submit after loopback Responses handoff.

    Verifies the gateway owner.json (O_NOFOLLOW, 0600, UID, single-link, exact schema),
    the live owned Gul host identity (pinned Gul image + kernel birth + argv), and the
    live owned H3 child identity (pinned H3 image + kernel birth + PPID + argv) before
    signaling, then writes the mid-Submit fault receipt.
    """
    home_path = pathlib.Path(home)
    runtime_root = home_path / "Library/Caches/Gul/runtime"
    if not runtime_root.exists():
        raise ValueError("no Gul runtime gateway owner.json found under isolated HOME")

    for parent in (
        home_path,
        home_path / "Library",
        home_path / "Library/Caches",
        home_path / "Library/Caches/Gul",
        runtime_root,
    ):
        st = parent.lstat()
        if not stat.S_ISDIR(st.st_mode) or st.st_uid != os.getuid() or (st.st_mode & 0o022) != 0:
            raise ValueError("unsafe Gul runtime directory chain under isolated HOME")

    g_dirs = sorted(entry for entry in runtime_root.iterdir() if entry.name.startswith("g-"))
    owner_files = []
    for g_dir in g_dirs:
        g_stat = g_dir.lstat()
        if not stat.S_ISDIR(g_stat.st_mode) or g_stat.st_uid != os.getuid() or (g_stat.st_mode & 0o022) != 0:
            raise ValueError("unsafe Gul runtime gateway directory")
        candidate = g_dir / "owner.json"
        try:
            candidate.lstat()
        except FileNotFoundError:
            continue
        owner_files.append(candidate)

    if not owner_files:
        raise ValueError("no Gul runtime gateway owner.json found under isolated HOME")

    expected_h3_copy = runtime_root / ("i-" + live.H3_SHA[:10]) / "dolgorae"
    matched_children = []
    for owner_file in owner_files:
        owner_data = read_gateway_owner(owner_file, expected_sha256=live.H3_SHA)
        verify_gul_host_process(
            owner_data["host"],
            home=home_path,
            registry=registry,
            gul_image_path=gul_image_path,
            gul_image_sha256=gul_image_sha256,
        )
        child = owner_data["child"]
        child_pid = child["pid"]
        child_birth = (child["seconds"], child["microseconds"])
        child_kernel = kernel_process_identity(child_pid)
        if child_kernel is None:
            continue
        if (
            child_kernel["uid"] != os.getuid()
            or child_kernel["pid"] != child_pid
            or child_kernel.get("ppid") != owner_data["host"]["pid"]
            or (child_kernel["seconds"], child_kernel["microseconds"]) != child_birth
        ):
            raise ValueError("gateway owner.json child does not match live kernel process identity")

        row = inspect_process_row(child_pid)
        if (
            row is None
            or row["uid"] != os.getuid()
            or row["pid"] != child_pid
            or ("pgid" in child_kernel and child_kernel["pgid"] != row["pgid"])
        ):
            raise ValueError("gateway owner.json child process row mismatch")
        if (
            len(row["argv"]) != 4
            or row["argv"][:3] != [str(expected_h3_copy), "serve", "--socket"]
        ):
            raise ValueError("gateway owner.json child argv does not match pinned H3 gateway")

        matched_children.append((row, child_birth))

    if len(matched_children) != 1:
        raise ValueError("no live owned H3 gateway process matched owner.json and pinned H3 digest")

    row, child_birth = matched_children[0]
    target_entry = registry.register(
        "h3_gateway",
        row["pid"],
        row["pgid"],
        row["argv"],
        expected_h3_copy,
        live.H3_SHA,
        kernel_birth=child_birth,
    )

    signal_record = registry.signal_owned("h3_gateway", target_entry["pid"], sig=signal.SIGTERM, verify_group=False)

    fault_receipt = {
        "schema": "gul.native-m2-mid-submit-gateway-loss-receipt/v1",
        "approval_sha256": approval_sha256,
        "h3_sha256": live.H3_SHA,
        "run_id": run_id,
        "idempotency_key": idempotency_key,
        "forwarded_to_h3": True,
        "handoff_observed_at_loopback": True,
        "gateway_process": target_entry,
        "signal_record": signal_record,
    }
    write_private_receipt(home_path / "m2-mid-submit-gateway-loss-receipt.json", fault_receipt)
    return fault_receipt


def kill_owned_run_worker(*, request, packet, registry, run_id):
    """Terminates the actual owned Dolgorae Run worker for run_id.

    Discovers the worker via Dolgorae's public orphan inspection, verifies that it
    belongs to run_id under isolated HOME/.dolgorae, is not preexisting, and runs
    the pinned cached Dolgorae executable before sending SIGTERM.
    """
    home_path = pathlib.Path(request["home"])
    prefix = home_path / ".dolgorae"
    observed = cleanup.public(request, packet["environment"], ["runtime", "orphan", "inspect"])
    candidates = [
        c
        for c in observed.get("data", {}).get("candidates", [])
        if c.get("verdict") == "owned"
        and c.get("kind") == "worker"
        and c.get("run_id") == run_id
        and pathlib.Path(c.get("owner_root", "")).is_relative_to(prefix)
    ]
    if len(candidates) != 1:
        raise ValueError(f"expected exactly 1 owned worker for run_id={run_id}, found {len(candidates)}")

    worker = candidates[0]
    pid = worker.get("pid")
    pgid = worker.get("process_group_id")
    if type(pid) is not int or pid <= 1 or pgid != pid:
        raise ValueError("owned worker candidate has invalid PID/PGID")

    row = inspect_process_row(pid)
    if row is None:
        raise ValueError("owned worker disappeared before registration")
    worker_image = home_path / "Library/Caches/Gul/runtime" / ("i-" + live.H3_SHA[:10]) / "dolgorae"
    if row["argv"][:2] != [str(worker_image), "__worker"]:
        raise ValueError("owned Run worker must be the pinned cached Dolgorae __worker")
    entry = registry.register(
        "run_worker", pid, pgid, row["argv"], worker_image, live.H3_SHA,
    )
    signal_record = registry.signal_owned("run_worker", pid, sig=signal.SIGTERM, verify_group=True)
    receipt = {
        "schema": "gul.native-m2-worker-loss-receipt/v1",
        "approval_sha256": packet["approval_sha256"],
        "run_id": run_id,
        "worker_process": entry,
        "signal_record": signal_record,
    }
    write_private_receipt(home_path / "m2-worker-loss-receipt.json", receipt)
    return receipt


def stop_owned_gateway_process(*, home, registry, role, pid):
    """Stops an identity-bound gateway process registered in OwnedProcessRegistry."""
    signal_record = registry.signal_owned(role, pid, sig=signal.SIGTERM, verify_group=False)
    receipt = {
        "schema": "gul.native-m2-owned-gateway-stop-receipt/v1",
        "role": role,
        "pid": pid,
        "signal_record": signal_record,
    }
    write_private_receipt(pathlib.Path(home) / f"m2-{role}-{pid}-stop-receipt.json", receipt)
    return receipt


def stop_secondary_h3_gateway_only(*, home, registry, pid):
    """Stops only the identity-bound secondary TASK-093 gateway at the busy boundary."""
    signal_record = registry.signal_owned("secondary_h3_gateway", pid, sig=signal.SIGTERM, verify_group=False)
    receipt = {
        "schema": "gul.native-m2-secondary-gateway-stop-receipt/v1",
        "secondary_h3_sha256": m2_live.TASK093_H3_SHA,
        "signal_record": signal_record,
    }
    write_private_receipt(pathlib.Path(home) / "m2-secondary-gateway-stop-receipt.json", receipt)
    return receipt


def sample_owned_physical_absence(request, baseline_identity, required_samples=5):
    home = pathlib.Path(request["home"])
    sec_home = pathlib.Path(request["secondary_handoff"]["home"])
    legacy_home = pathlib.Path(request["legacy_seed"]["seed_home"])
    roots = (
        [image["path"] for image in request["images"].values()]
        + [
            str(home / ".dolgorae"),
            str(pathlib.Path(request["run_root"]) / "d4-browser"),
            str(home / "Library/Caches/Gul/runtime"),
            str(sec_home / ".dolgorae"),
            str(legacy_home / ".dolgorae"),
            request["data"],
            request["codex_home"],
            request["observer_codex_home"],
            request["workspace"],
            request["secondary_handoff"]["workspace"],
            request["legacy_seed"]["seed_workspace"],
        ]
        + list(request.get("pool_workspaces", []))
    )
    uid = os.getuid()
    self_pid = os.getpid()
    consecutive = 0
    last_remaining = []
    for _ in range(required_samples * 4):
        table = subprocess.run(
            ["/bin/ps", "-ww", "-axo", "uid=,pid=,lstart=,command="],
            capture_output=True,
            check=True,
            text=True,
        ).stdout
        remaining = []
        for line in table.splitlines():
            fields = line.strip().split(None, 7)
            if (
                len(fields) == 8
                and fields[0] == str(uid)
                and fields[1] != str(self_pid)
                and (baseline_identity or {}).get(int(fields[1])) != " ".join(fields[2:7])
                and any(root in fields[7] for root in roots)
            ):
                remaining.append(int(fields[1]))
        last_remaining = remaining
        if not remaining:
            consecutive += 1
            if consecutive >= required_samples:
                return {"physical_absence": True, "absence_samples": consecutive, "remaining_pids": []}
        else:
            consecutive = 0
        time.sleep(0.1)
    return {"physical_absence": False, "absence_samples": consecutive, "remaining_pids": last_remaining}
