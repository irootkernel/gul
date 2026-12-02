"""Scratch-owned K1 inputs, provider observations and cleanup for INIT-01."""

import ctypes
import hashlib
import json
import os
from pathlib import Path
import shlex
import shutil
import signal
import socket as uds
import stat
import struct
import subprocess
import sys
import tempfile
import time

K1_SHA = "92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066"
K1_COMMIT = "2e5235a3b9d2d51cb463bee6bbe2ca145b219622"
FAKE_SHA = "d22a06bacbd1a96d7e07bc37474b127a5e037b3f59aaec37a3f5760315384941"
FAKE = Path(__file__).resolve().parents[4] / "dolgorae/crates/drivers/driver-codex-app/tests/fake_codex.py"
SYSTEM_PATH = "/usr/bin:/bin:/usr/sbin:/sbin"
ACTOR_CANARY = "init01-isolated-actor-canary"
STALE_CONTEXT = '{"v":1,"refs":["aq:gaori:run:stale-init01-canary"]}'


def digest(path):
    with Path(path).open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def atomic_json(path, value):
    path = Path(path)
    with tempfile.NamedTemporaryFile(mode="w", dir=path.parent, delete=False) as file:
        scratch = Path(file.name)
        try:
            json.dump(value, file, indent=2)
            file.write("\n")
            file.flush()
            os.fsync(file.fileno())
            file.close()
            scratch.replace(path)
        finally:
            scratch.unlink(missing_ok=True)


def verify_root(root):
    info = root.lstat()
    if (not stat.S_ISDIR(info.st_mode) or root.resolve() != root
            or root.parent != Path("/tmp").resolve() or not root.name.startswith("gul-init01-")
            or info.st_mode & 0o077 or info.st_uid != os.getuid()):
        raise RuntimeError("INIT-01 requires a private, physical scratch directory")


def prepare(root, binary, fake=FAKE):
    verify_root(root)
    for directory in ("bin", "home", "tmp", "captures"):
        (root / directory).mkdir(mode=0o700)
    pinned = root / "bin/dolgorae"
    staged_fake = root / "fake_codex.py"
    for source, dest, sha, mode in ((binary, pinned, K1_SHA, 0o700),
                                    (fake, staged_fake, FAKE_SHA, 0o600)):
        shutil.copyfile(source, dest)
        dest.chmod(mode)
        if digest(dest) != sha:
            raise RuntimeError(f"pin mismatch for {dest.name}")

    executable = Path(sys.executable).resolve()
    shim = root / "bin/codex"
    shim.write_text(f"#!{executable}\n" + """import json
import os
from pathlib import Path
import sys
import uuid

root = Path(__file__).resolve().parents[1]
environment = dict(os.environ)
pid = os.getpid()
capture = root / "captures" / f"{pid}-{uuid.uuid4().hex}.json"
with os.fdopen(os.open(capture, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as out:
    json.dump({"argv": sys.argv[1:], "env": environment, "pid": pid, "pgid": os.getpgrp()}, out)
# The original fixture provides its own wire observer. Only fixture-owned
# exec plumbing is added after recording the exact inherited OS environment.
os.umask(0o077)
os.environ["FAKE_CODEX_LOG"] = str(root / "captures" / f"{pid}.wire")
os.environ["FAKE_CODEX_ENV_DUMP"] = str(root / "codex-env.jsonl")
os.execv(sys.executable, [sys.executable, str(root / "fake_codex.py"), *sys.argv[1:]])
""", encoding="utf-8")
    shim.chmod(0o700)


def daemon_env(root):
    return {"HOME": str(root / "home"), "PATH": f"{root / 'bin'}:{SYSTEM_PATH}",
            "TMPDIR": str(root / "tmp"), "USER": "gul-init01", "LANG": "en_US.UTF-8",
            "DOLGORAE_ACTOR_TOKEN": ACTOR_CANARY, "AQUARIUM_CONTEXT": STALE_CONTEXT}


def process_rows(pid=None):
    selection = ["-p", str(pid)] if pid is not None else ["-ax"]
    result = subprocess.run(
        ["/bin/ps", "-ww", *selection, "-o", "pid=", "-o", "pgid=", "-o", "lstart=", "-o", "command="],
        env={"PATH": SYSTEM_PATH, "LC_ALL": "C"}, capture_output=True, text=True, timeout=5,
    )
    if pid is not None and result.returncode == 1 and not result.stdout and not result.stderr:
        return
    result.check_returncode()
    for line in result.stdout.splitlines():
        fields = line.strip().split(None, 7)
        if len(fields) == 8:
            observed_pid, pgid = map(int, fields[:2])
            yield observed_pid, pgid, " ".join(fields[2:7]), fields[7]


def lsof(args):
    return subprocess.run(["/usr/sbin/lsof", "-nP", *args], capture_output=True, timeout=10)


def k1_command(command, binary, home):
    # Scratch paths contain no spaces. Compare complete argv words so that
    # neither a different executable nor a sibling home can match by prefix.
    # Only parse plausible candidates. Other processes can have unmatched
    # quotes in their rendered command line.
    if "dolgorae" not in command or " serve " not in command:
        return False
    try:
        argv = shlex.split(command)
    except ValueError:
        return False
    return (len(argv) >= 4 and argv[1:3] == ["serve", "--home"]
            and Path(argv[0]).resolve() == binary and Path(argv[3]).resolve() == home)


def k1_executable_matches(pid, staged):
    # Darwin reports the executable independently of argv and lsof's text
    # mappings. Compare filesystem identity across /tmp and /private/tmp.
    proc_pidpath = ctypes.CDLL("/usr/lib/libproc.dylib", use_errno=True).proc_pidpath
    proc_pidpath.argtypes = (ctypes.c_int, ctypes.c_void_p, ctypes.c_uint32)
    proc_pidpath.restype = ctypes.c_int
    path = ctypes.create_string_buffer(4096)
    return (proc_pidpath(pid, path, len(path)) > 0
            and os.path.samefile(os.fsdecode(path.value), staged))


def socket_identity(path, pid):
    # Darwin's SOL_LOCAL/LOCAL_PEERPID (sys/un.h) returns the kernel peer
    # PID for this connection. Confirm the path still names the same socket.
    before = path.lstat()
    if not stat.S_ISSOCK(before.st_mode):
        return None
    with uds.socket(uds.AF_UNIX, uds.SOCK_STREAM) as connection:
        connection.settimeout(2)
        connection.connect(os.fspath(path))
        peer_pid, = struct.unpack("=i", connection.getsockopt(0, 2, 4))
        after = path.lstat()
    if peer_pid == pid and stat.S_ISSOCK(after.st_mode) and os.path.samestat(before, after):
        return after.st_dev, after.st_ino
    return None


def k1_identity(root, pid, home, socket=None):
    binary = root / "bin/dolgorae"
    for row in process_rows(pid):
        this_pid, group, started, command = row
        if this_pid != pid or not k1_command(command, binary, home):
            continue
        try:
            if not k1_executable_matches(pid, binary) or digest(binary) != K1_SHA:
                continue
            identity = pid, group, started
            if socket is not None:
                endpoint = socket_identity(socket, pid)
                if endpoint is None:
                    continue
                identity += endpoint
            # Guard against exit or reuse between the independent probes.
            if next(process_rows(pid), None) == row:
                return identity
        except OSError:
            continue
    return None


def captures(root):
    for path in sorted((root / "captures").glob("*.json")):
        if path.stat().st_mode & 0o777 != 0o600:
            raise AssertionError("provider capture has unsafe permissions")
        try:
            yield json.loads(path.read_text())
        except json.JSONDecodeError:
            # The shim may still be writing its private, exclusive file.
            continue


def assert_context(root, session, stored):
    wanted = [f"aq:dolgorae:session:{session}", f"aq:dolgorae:root-session:{session}"]
    for ref in stored:
        if len(wanted) == 16 or len(json.dumps({"v": 1, "refs": wanted + [ref]},
                                              ensure_ascii=False, separators=(",", ":")).encode()) > 4096:
            break
        wanted.append(ref)
    want = json.dumps({"v": 1, "refs": wanted}, ensure_ascii=False, separators=(",", ":"))
    probe = match = False
    for capture in captures(root):
        env, argv = capture["env"], capture["argv"]
        if any(name.startswith("DOLGORAE_") for name in env):
            raise AssertionError("Dolgorae environment key reached a provider process")
        if argv == ["--version"]:
            probe = True
            if "AQUARIUM_CONTEXT" in env:
                raise AssertionError("context reached provider probe")
        if argv == ["app-server", "--stdio"]:
            raw = env.get("AQUARIUM_CONTEXT", "")
            data = json.loads(raw)
            if (set(data) != {"v", "refs"} or data["v"] != 1
                    or not 2 <= len(data["refs"]) <= 16 or len(raw.encode()) > 4096
                    or not data["refs"][0].startswith("aq:dolgorae:session:")
                    or not data["refs"][1].startswith("aq:dolgorae:root-session:")):
                raise AssertionError("invalid app-server context envelope")
            if data["refs"][0] == wanted[0]:
                if raw != want:
                    raise AssertionError("provider context differs from stored refs and lineage")
                match = True
    if not probe or not match:
        raise AssertionError("missing version or same-session provider observation")



def observed_reply(root, session):
    for capture in captures(root):
        raw = capture["env"].get("AQUARIUM_CONTEXT")
        if not raw or json.loads(raw)["refs"][0] != f"aq:dolgorae:session:{session}":
            continue
        wire = root / "captures" / f'{capture["pid"]}.wire'
        if not wire.exists():
            continue
        for line in wire.read_text().splitlines():
            try:
                message = json.loads(line).get("msg", {})
            except json.JSONDecodeError:
                continue
            answer = message.get("result", {}).get("answers", {}).get("q-secret", {})
            if message.get("id") == 104 and answer.get("answers") == ["use-env"]:
                return True
    return False

def owned_groups(root, rows, provider_groups):
    binary = root / "bin/dolgorae"
    verified = set()
    for pid, group, _, command in rows:
        for name in ("home/.dolgorae", "d"):
            home = root / name
            if not k1_command(command, binary, home):
                continue
            # This probe intentionally also works before bind and after the
            # listener closes. Never use argv or an unverified PID alone.
            identity = k1_identity(root, pid, home)
            if identity is None:
                if next(process_rows(pid), None) is not None:
                    raise RuntimeError("scratch K1 executable or start identity could not be verified")
                continue
            if identity[1] != group or group == os.getpgrp() or group <= 1:
                raise RuntimeError("unsafe scratch K1 process group")
            verified.add(group)
        provider = any(str(root / name) in command for name in ("fake_codex.py", "bin/codex", "codex-real"))
        if provider and group in provider_groups and group != os.getpgrp() and group > 1:
            verified.add(group)
    return verified


def cleanup(root):
    verify_root(root)
    provider_groups = {entry["pgid"] for entry in captures(root)} if (root / "captures").exists() else set()
    verified = owned_groups(root, process_rows(), provider_groups)
    for group in verified:
        try:
            os.killpg(group, signal.SIGTERM)
        except ProcessLookupError:
            pass
    for force in (False, True):
        deadline = time.monotonic() + (3 if force else 5)
        while True:
            active = [row for row in process_rows() if row[1] in verified and not row[3].endswith("<defunct>")]
            if not active or time.monotonic() >= deadline:
                break
            time.sleep(0.05)
        if not active:
            break
        if not force:
            # Reverify ownership before escalation, even if the socket never
            # appeared. Group IDs can be reused after a process exits.
            for group in owned_groups(root, active, provider_groups) & verified:
                try:
                    os.killpg(group, signal.SIGKILL)
                except ProcessLookupError:
                    pass
        else:
            raise RuntimeError("owned process group survived termination")

    files = lsof(["-t", "+D", str(root)])
    if files.returncode != 1 or files.stdout or files.stderr:
        raise RuntimeError("scratch process scan was not empty")
    # A crash or forced stop can leave socket nodes from any fixture.
    # Only remove owned sockets within the audited, private scratch root.
    for socket in root.rglob("*.sock"):
        node = socket.lstat()
        if not stat.S_ISSOCK(node.st_mode) or node.st_uid != os.getuid() or socket.resolve() != socket:
            raise RuntimeError("unexpected node at a scratch socket path")
        socket.unlink()
    if any(root.rglob("*.sock")):
        raise RuntimeError("scratch socket remained after process cleanup")


if __name__ == "__main__":
    action, root, *args = sys.argv[1:]
    root = Path(root)
    if action == "prepare":
        prepare(root, Path(args[0]), Path(args[1]))
    elif action == "cleanup":
        try:
            cleanup(root)
        except RuntimeError as error:
            raise SystemExit(str(error)) from None
    elif action == "identity":
        identity = k1_identity(root, int(args[0]), Path(args[1]), Path(args[2]))
        if not identity:
            if k1_identity(root, int(args[0]), Path(args[1])) is None:
                raise SystemExit("K1 PID, executable, argv or start identity did not match")
            raise SystemExit("K1 socket inode or Darwin peer PID did not match")
        print(json.dumps(identity))
    elif action == "reply":
        sys.exit(0 if observed_reply(root, args[0]) else 1)
    elif action == "context":
        assert_context(root, args[0], json.loads(args[1]))
    else:
        raise SystemExit("unknown isolation operation")
