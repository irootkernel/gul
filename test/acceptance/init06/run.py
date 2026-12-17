#!/usr/bin/env python3
"""Build and exercise the isolated INIT-06 Candidate.app or verify its evidence."""

import argparse
import contextlib
import ctypes
import importlib.util
import json
import os
from pathlib import Path
import platform
import re
import secrets
import select
import shlex
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True

from evidence import (
    APP, BASE_HEAD, K6, K6_CANDIDATE_COMMIT, K6_CLOSEOUT_COMMIT, PROMOTION, ROOT,
    check_k6_pins, diff_tree_rows, encode, manifest_for, pinned_bins, protected_snapshot,
    render_parity_markdown, require, sandbox_profiles, sha, source_inventory, verify_app,
    verify_package, verify_seatbelt_denial,
)

# Reuse the checked browser login, authenticated RPC, and Playwright error helpers.
init01_path = ROOT / "test/acceptance/init01"
spec = importlib.util.spec_from_file_location("gul_init01", init01_path / "run.py")
init01 = importlib.util.module_from_spec(spec)
sys.path.insert(0, str(init01_path))
try:
    spec.loader.exec_module(init01)
finally:
    sys.path.pop(0)

HERE = Path(__file__).resolve().parent
REMOTE = "gul-init06.fixture.ts.net"
CHROME = Path("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
GO = ["bash", "scripts/with-test-go.sh", "go"]
SETTINGS = "SettingsService"
WORKSPACES = "WorkspaceService"
SESSIONS = "SessionService"
AUTH = "AuthService"


class Interrupted(RuntimeError):
    pass


def interrupted(signum, _frame):
    raise Interrupted(f"signal {signum}")


@contextlib.contextmanager
def defer_signals():
    pending = []
    watched = (signal.SIGINT, signal.SIGTERM, signal.SIGALRM)
    previous = {sig: signal.signal(sig, lambda signum, _: pending.append(signum)) for sig in watched}
    try:
        yield
    finally:
        for sig, handler in previous.items():
            signal.signal(sig, handler)
    if pending:
        interrupted(pending[0], None)


def read_json(path):
    return json.loads(Path(path).read_bytes())


class Processes:
    """Track all process groups and verify 0/0/0 teardown (processes, sockets, scratch)."""

    def __init__(self, root):
        self.root = root
        self.roots = [root]
        self.children = {}
        self.groups = set()
        self.ports = set()
        self.sequence = 0
        # E26-FB-004: record any killpg PermissionError so cleanup still completes its 0/0/0 census.
        self.suppressed_eperm = []

    def track_root(self, path):
        resolved = Path(path).resolve()
        if resolved not in self.roots:
            self.roots.append(resolved)

    def start(self, argv, env, cwd, *, control=False, stdin=None):
        self.sequence += 1
        log = self.root / f"process-{self.sequence}.log"
        with defer_signals(), contextlib.ExitStack() as files:
            stream = files.enter_context(log.open("wb"))
            errors = stream if control else files.enter_context(log.with_suffix(".err").open("wb"))
            proc = subprocess.Popen(
                [str(a) for a in argv], env=env, cwd=cwd, start_new_session=True,
                stdin=subprocess.PIPE if control or stdin is not None else subprocess.DEVNULL,
                stdout=subprocess.PIPE if control else stream, stderr=errors,
            )
            self.children[proc] = log
            self.groups.add(proc.pid)
        if stdin is not None:
            proc.stdin.write(stdin)
            proc.stdin.close()
        return proc

    def output(self, proc, timeout, expected):
        status = proc.wait(timeout=timeout)
        if status != expected:
            err_path = self.children[proc].with_suffix(".err")
            err_tail = err_path.read_text(errors="replace")[-360:].strip() if err_path.exists() else ""
            out_tail = self.children[proc].read_text(errors="replace")[-360:].strip()
            detail = err_tail or out_tail
            raise ValueError(f"child exit {status}, expected {expected} (process {self.children[proc].stem}): {detail}")
        out = self.children[proc].read_text()
        if expected != 0 and not out.strip():
            err_path = self.children[proc].with_suffix(".err")
            if err_path.exists():
                return err_path.read_text()
        return out

    def receive(self, proc, timeout=12):
        require(select.select([proc.stdout], [], [], timeout)[0], "fixture control timed out")
        raw = proc.stdout.readline()
        if not raw:
            try:
                status = proc.wait(timeout=min(timeout, 1))
            except subprocess.TimeoutExpired:
                status = "unavailable (process still running)"
            print(f"INIT-06: fixture control closed, exit code {status}", flush=True)
            raise ValueError("fixture control closed")
        return json.loads(raw)

    def signal_group(self, pgid, sig, command=""):
        """Signal a process group; suppress ProcessLookupError and PermissionError (E26-FB-004)."""
        try:
            os.killpg(pgid, sig)
        except ProcessLookupError:
            pass
        except PermissionError:
            cmd_hint = Path(command.split()[0]).name if command and command.split() else ""
            self.suppressed_eperm.append({"pgid": pgid, "signal": int(sig), "command": cmd_hint})

    def signal_pid(self, pid, sig):
        with contextlib.suppress(ProcessLookupError, PermissionError):
            os.kill(pid, sig)

    def stop(self, proc, *, wait_seconds=4):
        self.signal_group(proc.pid, signal.SIGTERM)
        try:
            proc.wait(timeout=wait_seconds)
        except subprocess.TimeoutExpired:
            self.signal_group(proc.pid, signal.SIGKILL)
            self.signal_pid(proc.pid, signal.SIGKILL)
            proc.wait(timeout=3)

    def owned(self):
        for proc in self.children:
            proc.poll()
        listing = subprocess.check_output(
            ["/bin/ps", "-axww", "-o", "pid=,ppid=,pgid=,state=,command="],
            text=True, timeout=4,
        )
        rows = []
        for line in listing.splitlines():
            fields = line.split(None, 4)
            if len(fields) == 5:
                pid, parent, group = map(int, fields[:3])
                rows.append((pid, parent, group, fields[3], fields[4]))
        require(os.getpgrp() not in self.groups, "unsafe cleanup group")
        pids = {p.pid for p in self.children if p.returncode is None}
        while True:
            additions = {
                pid for pid, parent, group, _, _ in rows
                if pid != os.getpid()
                and group != os.getpgrp()
                and (group in self.groups or parent in pids)
            }
            if additions <= pids:
                break
            pids |= additions
        return [row for row in rows if row[0] in pids]

    def cleanup(self):
        census_error = None
        for sig, duration in ((signal.SIGTERM, 4), (signal.SIGKILL, 4)):
            deadline = time.monotonic() + duration
            while time.monotonic() < deadline:
                try:
                    rows = self.owned()
                except (OSError, subprocess.SubprocessError) as exc:
                    census_error = exc
                    for group in sorted(self.groups):
                        self.signal_group(group, sig)
                    break
                if not rows:
                    break
                for pid, _, group, state, command in rows:
                    if not state.startswith("Z"):
                        if group in self.groups:
                            self.signal_group(group, sig, command)
                        self.signal_pid(pid, sig)
                time.sleep(0.05)
        for proc in self.children:
            try:
                proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                self.signal_pid(proc.pid, signal.SIGKILL)
                proc.wait(timeout=2)
            for stream in (proc.stdin, proc.stdout):
                if stream is not None:
                    stream.close()
        require(census_error is None, "process census was unavailable during cleanup")
        survivors = self.owned()
        require(not survivors, f"owned process groups survived cleanup ({len(survivors)})")
        for tracked_root in self.roots:
            if tracked_root.exists():
                lsof = subprocess.run(["/usr/sbin/lsof", "-nP", "+D", str(tracked_root)], capture_output=True, timeout=12)
                require(
                    lsof.returncode == 1 and not lsof.stdout and not lsof.stderr,
                    "lsof could not prove there were no open campaign files",
                )
        for port in sorted(self.ports):
            with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
                probe.settimeout(0.5)
                require(probe.connect_ex(("127.0.0.1", port)) != 0, f"campaign port {port} still listening after cleanup")
        return {
            "remaining_processes": 0,
            "remaining_sockets": 0,
            "remaining_scratch": 0,
            "suppressed_eperm_count": len(self.suppressed_eperm),
        }


def until(check, message, timeout=15):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        value = check()
        if value:
            return value
        time.sleep(0.08)
    raise ValueError(message)


class AX:
    """Read and operate the Candidate.app accessibility tree by its exact PID."""

    def __init__(self, pid=None):
        self.ax = ctypes.CDLL("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices")
        self.cf = ctypes.CDLL("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
        self.bind(self.ax, "AXIsProcessTrusted", ctypes.c_bool)
        self.trusted = bool(self.ax.AXIsProcessTrusted())
        if pid is None:
            return
        require(self.trusted, "AXIsProcessTrusted() is false for the runner")
        ptr, integer = ctypes.c_void_p, ctypes.c_long
        self.bind(self.ax, "AXUIElementCreateApplication", ptr, ctypes.c_int)
        self.bind(self.ax, "AXUIElementCopyAttributeValue", ctypes.c_int, ptr, ptr, ctypes.POINTER(ptr))
        self.bind(self.ax, "AXUIElementSetAttributeValue", ctypes.c_int, ptr, ptr, ptr)
        self.bind(self.ax, "AXUIElementPerformAction", ctypes.c_int, ptr, ptr)
        self.bind(self.cf, "CFStringCreateWithCString", ptr, ptr, ctypes.c_char_p, ctypes.c_uint32)
        self.bind(self.cf, "CFStringGetCString", ctypes.c_bool, ptr, ctypes.c_char_p, integer, ctypes.c_uint32)
        self.bind(self.cf, "CFGetTypeID", ctypes.c_ulong, ptr)
        self.bind(self.cf, "CFStringGetTypeID", ctypes.c_ulong)
        self.bind(self.cf, "CFBooleanGetValue", ctypes.c_bool, ptr)
        self.bind(self.cf, "CFArrayGetTypeID", ctypes.c_ulong)
        self.bind(self.cf, "CFArrayGetCount", integer, ptr)
        self.bind(self.cf, "CFArrayGetValueAtIndex", ptr, ptr, integer)
        self.bind(self.cf, "CFRelease", None, ptr)
        self.bind(self.cf, "CFRetain", ptr, ptr)
        self.app = self.ax.AXUIElementCreateApplication(pid)
        self.strings = {
            s: self.string(s)
            for s in (
                "AXWindows", "AXChildren", "AXContents", "AXRole", "AXTitle",
                "AXValue", "AXDescription", "AXPress", "AXDOMIdentifier",
                "AXFocused", "AXFrontmost", "AXSubrole",
            )
        }
        self.frontmost_error = self.make_frontmost()

    def make_frontmost(self):
        true = ctypes.c_void_p.in_dll(self.cf, "kCFBooleanTrue")
        return self.ax.AXUIElementSetAttributeValue(self.app, self.strings["AXFrontmost"], true)

    @staticmethod
    def bind(dll, name, restype, *argtypes):
        method = getattr(dll, name)
        method.restype, method.argtypes = restype, argtypes

    def string(self, value):
        return self.cf.CFStringCreateWithCString(None, value.encode(), 0x08000100)

    def copy(self, node, attr):
        result = ctypes.c_void_p()
        status = self.ax.AXUIElementCopyAttributeValue(node, self.strings[attr], ctypes.byref(result))
        return result.value if status == 0 else None

    def text(self, node, attr):
        value = self.copy(node, attr)
        if not value:
            return ""
        try:
            buf = ctypes.create_string_buffer(8192)
            if self.cf.CFGetTypeID(value) == self.cf.CFStringGetTypeID() and self.cf.CFStringGetCString(
                value, buf, len(buf), 0x08000100
            ):
                return buf.value.decode()
            return ""
        finally:
            self.cf.CFRelease(value)

    def walk(self, node, attrs=("AXWindows",), depth=0):
        if depth > 42:
            return
        for attr in attrs:
            children = self.copy(node, attr)
            if not children:
                continue
            try:
                if self.cf.CFGetTypeID(children) != self.cf.CFArrayGetTypeID():
                    continue
                for index in range(self.cf.CFArrayGetCount(children)):
                    child = self.cf.CFArrayGetValueAtIndex(children, index)
                    yield child
                    yield from self.walk(child, ("AXChildren", "AXContents"), depth + 1)
            finally:
                self.cf.CFRelease(children)

    def match(self, label, roles=(), *, return_node=False):
        for element in self.walk(self.app):
            if roles and self.text(element, "AXRole") not in roles:
                continue
            for attr in ("AXTitle", "AXDescription", "AXValue", "AXDOMIdentifier"):
                value = self.text(element, attr).strip()
                if value == label or (not roles and attr != "AXDOMIdentifier" and label in value):
                    return self.cf.CFRetain(element) if return_node else label
        return None

    def press(self, label):
        node = until(
            lambda: self.match(label, ("AXButton", "AXLink", "AXRadioButton", "AXMenuItem", "AXTab"), return_node=True),
            f"AX control absent: {label}",
        )
        try:
            status = self.ax.AXUIElementPerformAction(node, self.strings["AXPress"])
            require(status == 0, f"AXPress failed for {label} (AX error {status})")
        finally:
            self.cf.CFRelease(node)

    def login(self, password):
        roles = ("AXTextField", "AXSecureTextField")
        next_activation = time.monotonic() + 0.5

        def find_field():
            nonlocal next_activation
            now = time.monotonic()
            if self.frontmost_error and now >= next_activation:
                self.frontmost_error = self.make_frontmost()
                next_activation = now + 0.5
            return (
                self.match("login-password", roles, return_node=True)
                or self.match("비밀번호", roles, return_node=True)
            )

        field = until(find_field, "AX password field absent", timeout=10)
        value = self.string(password)
        try:
            focused = ctypes.c_void_p.in_dll(self.cf, "kCFBooleanTrue")
            self.ax.AXUIElementSetAttributeValue(field, self.strings["AXFocused"], focused)
            status = self.ax.AXUIElementSetAttributeValue(field, self.strings["AXValue"], value)
            require(status == 0, f"AX login field rejected its value (AX error {status})")
        finally:
            self.cf.CFRelease(value)
            self.cf.CFRelease(field)
        self.press("Gul에 로그인")
        until(lambda: self.match("받은함"), "native login did not reach Gul")


PROBE_TEST = r"""
//go:build darwin && !ios && !server && !release && gul_test_probe

package desktop

import (
    "bufio"
    "context"
    "encoding/json"
    "os"
    "path/filepath"
    "testing"
    "time"

    "github.com/rootkernel/gul/internal/host"
)

func TestInit06WKProbe(t *testing.T) {
    root := os.Getenv("GUL_INIT06_PROBE_ROOT")
    cwd, err := os.Getwd()
    if root == "" || err != nil || cwd != root || filepath.Dir(root) != "/private/tmp" ||
        os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" {
        t.Fatal("private INIT-06 probe root required")
    }
    ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
    defer cancel()
    a, err := host.Attach(ctx, filepath.Join(root, "gul"))
    if err != nil {
        t.Fatal("isolated owner did not verify")
    }
    desktop := WailsHost{URL: a.Origin, CertificateDER: a.CertificateDER,
        DesktopCredential: a.DesktopCredential, LibraryOrigin: a.LibraryOrigin}
    visible := make(chan struct{})
    call := nativeInvocation{done: make(chan error, 1), run: func() error {
        return desktop.run(ctx, nil, 15*time.Second, func() { close(visible) })
    }}
    nativeMain <- call
    select {
    case <-visible:
    case <-ctx.Done():
        t.Fatal("probe window did not render")
    }
    out := json.NewEncoder(os.Stdout)
    if err := out.Encode(true); err != nil {
        t.Fatal("probe pipe closed")
    }
    in := bufio.NewScanner(os.Stdin)
    for in.Scan() {
        var source string
        if json.Unmarshal(in.Bytes(), &source) != nil {
            t.Fatal("invalid probe request")
        }
        if source == "close" {
            break
        }
        if err := out.Encode(probeLibraryEvaluate("Gul", source)); err != nil {
            t.Fatal("probe pipe closed")
        }
    }
    cancel()
    select {
    case <-call.done:
    case <-time.After(5 * time.Second):
        t.Fatal("probe window did not close")
    }
}
"""


class WKProbe:
    def __init__(self, runtime):
        self.runtime = runtime
        work = runtime.root / "probe"
        work.mkdir()
        source, overlay, binary = (work / name for name in ("probe_test.go", "overlay.json", "wk-probe"))
        source.write_text(PROBE_TEST.lstrip())
        overlay.write_bytes(encode({"Replace": {str(ROOT / "internal/desktop/init06_overlay_test.go"): str(source)}}))
        runtime.command(
            [*GO, "test", "-c", "-tags", "gul_test_probe", "-overlay", overlay, "-o", binary, "./internal/desktop"],
            sandbox=None, cwd=ROOT, env=runtime.build_env, timeout=95,
        )
        self.digest = "sha256:" + sha(binary)
        self.process = runtime.start(
            [binary, "-test.run=^TestInit06WKProbe$", "-test.timeout=70s"],
            sandbox="gul", control=True,
            env={**runtime.env, "GUL_RUN_NATIVE_WAILS_TEST": "1", "GUL_INIT06_PROBE_ROOT": str(runtime.root)},
        )
        require(runtime.processes.receive(self.process, timeout=17) is True, "WKWebView fallback did not start")

    def evaluate(self, js):
        return self.runtime.fixture_control(self.process, json.dumps(js))

    def match(self, label):
        quoted = json.dumps(label)
        return self.evaluate(f"""(()=>{{
            const label = {quoted};
            const elements = document.querySelectorAll('button,a,h1,h2,h3,h4,code,p,li,summary,label,span,div');
            const found = [...elements].some(e => e.getClientRects().length && getComputedStyle(e).visibility === 'visible' &&
                e.textContent?.trim() === label);
            return found || document.body?.innerText.includes(label) ? 'rendered' : '';
        }})()""")

    def press(self, label):
        quoted = json.dumps(label)
        until(lambda: self.evaluate(f"""(()=>{{
            const control = [...document.querySelectorAll('button,a[href],[role=tab]')].find(e =>
                e.getClientRects().length && getComputedStyle(e).visibility === 'visible' &&
                !e.matches(':disabled,[aria-disabled=true]') &&
                e.textContent?.trim() === {quoted});
            if (!control) return '';
            control.click();
            return 'pressed';
        }})()"""), f"WKWebView control absent: {label}")

    def login(self, password):
        quoted = json.dumps(password)
        until(lambda: self.evaluate(f"""(()=>{{
            const field = document.querySelector('#login-password');
            const submit = field?.form?.querySelector('button[type=submit]');
            if (!submit || submit.disabled) return '';
            field.value = {quoted};
            submit.click();
            return 'submitted';
        }})()"""), "WKWebView login form absent")
        until(lambda: self.match("받은함"), "WKWebView login did not reach Gul")

    def close(self):
        self.process.stdin.write(b'"close"\n')
        self.process.stdin.flush()
        require(self.process.wait(timeout=7) == 0, "WKWebView fallback failed to close")


class Chrome(init01.Browser):
    def __init__(self, runtime, width, height, role, *, origin=None, extra_allowed_origins=()):
        self.runtime = runtime
        target_origin = origin or runtime.origin
        super().__init__(runtime.root, target_origin, width, height, runtime.env, role=role)
        config = read_json(self.config)
        flags = config["browser"]["launchOptions"]["args"]
        flags[:] = [flag for flag in flags if not flag.startswith("--host-resolver-rules")]
        if not target_origin.startswith("https://127.0.0.1:"):
            flags.append(f"--host-resolver-rules=MAP {REMOTE} 127.0.0.1, MAP * ~NOTFOUND")
        for vis_flag in (
            "--disable-features=CalculateNativeWinOcclusion",
            "--disable-backgrounding-occluded-windows",
        ):
            if vis_flag not in flags:
                flags.append(vis_flag)
        config["browser"]["launchOptions"].update(executablePath=str(CHROME))
        if extra_allowed_origins:
            allowed = config.setdefault("network", {}).setdefault("allowedOrigins", [target_origin])
            for extra in extra_allowed_origins:
                if extra not in allowed:
                    allowed.append(extra)
        self.config.write_bytes(encode(config))

    def cli(self, *args, step=None, private=()):
        label = step or args[0]
        command = [self.runtime.playwright, "--config", self.config, f"-s={self.name}", *args]
        proc = self.runtime.processes.start(command, self.env, self.directory)
        status = proc.wait(timeout=40)
        raw = self.runtime.processes.children[proc].read_text()
        result = subprocess.CompletedProcess(command, status, raw, "")
        error = init01.playwright_error(result, closing=args[0] == "close")
        if error:
            headline = init01.redact_error(error, self.runtime.private | set(private))
            raise ValueError(f"Chrome / {label}: {headline[:220]}")
        if args[0] == "open":
            self.runtime.processes.owned()
        return raw


class Runtime:
    def __init__(self, root, processes, bins):
        self.root, self.processes, self.bins = root, processes, bins
        self.profiles = sandbox_profiles(root)
        self.seatbelt_proof = None
        self.env = {
            "PATH": str(root / "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin",
            "LANG": "en_US.UTF-8",
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_CONFIG_GLOBAL": "/dev/null",
        }
        for key, name in (
            ("HOME", "home"), ("TMPDIR", "tmp"), ("XDG_CONFIG_HOME", "xc"),
            ("XDG_CACHE_HOME", "xk"), ("XDG_DATA_HOME", "xd"), ("XDG_STATE_HOME", "xs"),
            ("XDG_RUNTIME_DIR", "xr"),
        ):
            path = root / name
            path.mkdir(mode=0o700)
            self.env[key] = str(path)
        self.env["CFFIXED_USER_HOME"] = self.env["HOME"]
        self.data = root / "gul"
        self.data.mkdir(mode=0o700)
        (root / "provider").mkdir(mode=0o700)
        (root / "ws").mkdir()
        (root / "bin").mkdir()

        self.playwright = shutil.which("playwright-cli")
        self.browser_path = os.environ["PATH"]
        init01.PASSWORD = secrets.token_urlsafe(24)
        self.private = {
            init01.PASSWORD, str(root), "/tmp/" + root.name, str(Path.home()), str(ROOT),
        }
        self.fixture = root / "fixture"
        self.output = root / "app-out"
        self.app = self.output / APP
        self.browsers = []

    def command(self, argv, *, sandbox="fixture", cwd=None, env=None, timeout=25, expected=0, stdin=None):
        proc = self.start(argv, sandbox=sandbox, cwd=cwd, env=env, stdin=stdin)
        return self.processes.output(proc, timeout, expected)

    def start(self, argv, *, sandbox="fixture", cwd=None, env=None, control=False, stdin=None):
        if sandbox:
            argv = ["/usr/bin/sandbox-exec", "-f", self.profiles[sandbox], *argv]
        return self.processes.start(argv, env or self.env, cwd or self.root, control=control, stdin=stdin)

    def helper(self, role, *args):
        return [self.fixture, "--root", self.root, "--role", role, *args]

    def fixture_control(self, proc, action):
        payload = action if isinstance(action, str) else json.dumps(action)
        proc.stdin.write((payload + "\n").encode())
        proc.stdin.flush()
        return self.processes.receive(proc)

    def remember(self, value):
        if isinstance(value, dict):
            for key, item in value.items():
                if key.lower() in {
                    "csrftoken", "session_cookie", "desktopcredential", "setupcredential",
                    "secret", "token", "url", "workspaceid", "installationid", "installation_id",
                }:
                    if isinstance(item, str) and len(item) >= 8:
                        self.private.add(item)
                if isinstance(item, (dict, list)):
                    self.remember(item)
        elif isinstance(value, list):
            for item in value:
                self.remember(item)

    def preflight(self):
        require(platform.system() == "Darwin" and platform.machine() == "arm64", "interactive macOS arm64 required")
        require(self.playwright and CHROME.is_file(), "Chrome and playwright-cli are required")
        self.command(["/usr/bin/true"])
        self.command(["/usr/bin/true"], sandbox="gul")
        self.seatbelt_proof = verify_seatbelt_denial(self.profiles["gul"], self.profiles["canary"])
        self.ax_trusted = AX().trusted
        self.chrome_version = self.command([CHROME, "--version"], sandbox=None).strip()
        match = re.search(r"\b(\d+)\.", self.chrome_version)
        require(match is not None and int(match.group(1)) >= 130, f"unexpected Chrome version: {self.chrome_version}")
        self.chrome_major = match.group(1)

        pins = {}
        clean_env = {
            "PATH": "/usr/bin:/bin",
            "HOME": self.env["HOME"],
            "TMPDIR": self.env["TMPDIR"],
            "SORAGE_HOME": str(self.root / "preflight-none"),
        }
        for name, path in self.bins.items():
            _, expect_sha, is_exec, _ = K6[name]
            if is_exec:
                observed = json.loads(self.command([path, "version", "--json"], env=clean_env))
                row = {
                    "sha256": "sha256:" + expect_sha,
                    "name": observed["name"],
                    "version": observed["version"],
                }
                if name == "sorage-epic026":
                    row["candidate_commit"] = K6_CANDIDATE_COMMIT
                    row["closeout_commit"] = K6_CLOSEOUT_COMMIT
                pins[name] = row
            elif name == "sorage-epic026-operations":
                doc = read_json(path)
                pins[name] = {
                    "sha256": "sha256:" + expect_sha,
                    "schema": doc["schema"],
                    "operation_count": len(doc["operations"]),
                    "remote_count": sum(1 for op in doc["operations"] if op.get("remote") is True),
                    "error_count": len(doc["errors"]),
                }
            elif name == "sorage-epic026-describe":
                doc = read_json(path)
                pins[name] = {
                    "sha256": "sha256:" + expect_sha,
                    "schema": doc["schema"],
                    "peer_check": doc["peer_check"],
                    "contract_digest": doc["api"][0]["digest"],
                    "capabilities": doc["capabilities"],
                }
            else:
                doc = read_json(path)
                pins[name] = {
                    "sha256": "sha256:" + expect_sha,
                    "openapi": doc.get("openapi", ""),
                    "path_count": len(doc.get("paths", {})),
                }
        check_k6_pins(pins)
        return pins

    def start_host(self):
        self.command(self.helper("cert"))
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            self.port = listener.getsockname()[1]
        self.processes.ports.add(self.port)
        self.origin = f"https://{REMOTE}:{self.port}"
        self.local_origin = f"https://127.0.0.1:{self.port}"
        identity = {
            "majorMinorPatch": "1.104.2", "gitCommit": "a" * 40,
            "long": "1.104.2-taaaaaaaaa-gbbbbbbbbb", "daemonLong": "1.104.2-taaaaaaaaa-gbbbbbbbbb",
        }
        node = {
            "BackendState": "Running",
            "Self": {"DNSName": REMOTE + ".", "Online": True, "TailscaleIPs": ["100.64.0.1"]},
            "TailscaleIPs": ["100.64.0.1"],
        }
        serve = {
            "TCP": {str(self.port): {"HTTPS": True}},
            "Web": {f"{REMOTE}:{self.port}": {"Handlers": {"/": {"Proxy": f"https+insecure://127.0.0.1:{self.port}"}}}},
        }
        stub = self.root / "bin/tailscale"
        source = "#!/bin/sh\ncase \"$*\" in\n"
        for args, result in (
            ("version --daemon --json", identity),
            ("status --json", node),
            ("serve status --json", serve),
        ):
            source += f"  {shlex.quote(args)}) printf '%s\\n' {shlex.quote(json.dumps(result))} ;;\n"
        stub.write_text(source + "  *) exit 1 ;;\nesac\n")
        stub.chmod(0o500)
        self.dolgorae = self.start(self.helper("dolgorae"), control=True)
        require(self.processes.receive(self.dolgorae)["ready"], "Dolgorae fixture failed")
        self.flags = [
            "--data-directory", self.data, "--port", self.port, "--library-port=-1",
            "--tailnet-host", f"{REMOTE}:{self.port}", "--workspace-root", self.root / "ws",
            "--dolgorae-socket", self.root / "dolgorae.sock", "--provider-home", self.root / "provider",
        ]
        self.serve = self.start([self.app, "serve", *self.flags], sandbox="gul", env=self.env)

        def attach():
            require(self.serve.poll() is None, "Candidate.app serve exited")
            try:
                return json.loads(self.command(self.helper("attach"), timeout=4))
            except ValueError:
                return None

        info = until(attach, "Candidate.app did not become attachable")
        self.remember(info)
        self.local = init01.DirectRPC(info)
        self.local.login(setup=True)
        self.private.update({self.local.csrf, *(cookie.value for cookie in self.local.jar)})
        settings = self.local.rpc(SETTINGS, "Get")
        self.local.rpc(SETTINGS, "CompleteSetup", {"expectedRevision": settings["revision"]})
        self.command([self.app, "diagnose", "--data-directory", self.data], sandbox="gul")

    def open_chrome(self, width, height, role, *, origin=None, extra_allowed_origins=()):
        browser = Chrome(self, width, height, role, origin=origin, extra_allowed_origins=extra_allowed_origins)
        browser.env["PATH"] = self.browser_path
        browser.__enter__()
        self.browsers.append(browser)
        self.private.update({browser.csrf, browser.observed_cookie, browser.name})
        result = browser.js("""
            const version = (await page.context().newCDPSession(page));
            const browser = await version.send('Browser.getVersion');
            const view = await page.evaluate(() => ({
                viewport: [innerWidth, innerHeight], bootstrap: typeof window.__GUL_NATIVE_BOOTSTRAP__
            }));
            await version.detach();
            return {product: browser.product, ...view};
        """, step=f"read actual Chrome viewport ({width}x{height}) and authority")
        require(
            result["product"].startswith(f"Chrome/{self.chrome_major}.")
            and result["viewport"] == [width, height]
            and result["bootstrap"] == "undefined",
            f"Chrome {role} build, viewport, or authority differs: {result}",
        )
        if role == "remote":
            listing = browser.rpc(SETTINGS, "ListTools")
            require(not listing.get("desktop"), "remote session received desktop authority")
        return browser

    def close_browsers(self):
        while self.browsers:
            browser = self.browsers.pop()
            browser.close()


def receipt_target(path):
    require(path.is_absolute() and path.parent.is_dir() and not path.is_symlink(), "receipt needs an absolute scratch path")
    target = path.parent.resolve() / path.name
    require(target.is_relative_to("/private/tmp") and not target.exists(), "receipt must be a new file under /tmp")
    return target


def write_receipt(path, receipt):
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as file:
        file.write(encode(receipt))


def promote(root, documents, logs, parity_md, expected_head, private_values, destination):
    executable = documents["pins"]["candidate_sha256"]
    directory = root / executable[7:]
    directory.mkdir(mode=0o700)
    for name, value in documents.items():
        (directory / (name + ".json")).write_bytes(encode(value))
    (directory / "parity-record.md").write_text(parity_md, encoding="utf-8")
    (directory / "redacted-logs.txt").write_text(logs, encoding="utf-8")
    canonical_rel = (PROMOTION / "external-handoff" / directory.name).relative_to(ROOT)
    (directory / "manifest.json").write_bytes(encode(manifest_for(canonical_rel, directory, expected_head, executable)))
    verify_package(directory, expected_head, private_values=private_values, linked=False, placed=False)
    return directory, destination / "external-handoff" / directory.name


def install_package(directory, target, expected_head, private_values, *, canonical_place):
    require(not target.exists(), "evidence target already exists")
    target.parent.mkdir(parents=True, exist_ok=True)
    require(target.parent.resolve() == target.parent, "evidence target parent is redirected")
    created = False
    try:
        with defer_signals():
            target.mkdir()
            created = True
        for artifact in directory.iterdir():
            shutil.copyfile(artifact, target / artifact.name)
        verify_package(target, expected_head, private_values=private_values, linked=False, placed=canonical_place)
        if canonical_place:
            subprocess.run(["/usr/bin/git", "diff", "--check", "HEAD"], cwd=ROOT, check=True, timeout=30)
    except BaseException:
        with defer_signals():
            if created:
                shutil.rmtree(target)
        raise
    return str(target.relative_to(ROOT)) if canonical_place else str(target)


def campaign(args, bins, receipt):
    from scenarios import Campaign

    before, sys_hp_before, sys_sor_before, sys_hp_before_rows, sys_sor_before_rows = protected_snapshot(with_rows=True)
    root = None
    processes = None
    runtime = None
    documents, logs, parity_md, cleanup, error = None, "", "", None, None
    after, sys_hp_after, sys_sor_after, sys_hp_after_rows, sys_sor_after_rows = None, None, None, None, None
    step = "preflight"
    live = None
    status = {
        "status": "failed",
        "physical_handset": "unverified",
    }
    try:
        with defer_signals():
            root = Path(tempfile.mkdtemp(prefix="gul-e29-", dir="/tmp")).resolve()
            root.chmod(0o700)
            processes = Processes(root)
        runtime = Runtime(root, processes, bins)
        k6_pins = runtime.preflight()
        status["native_ax_trusted"] = runtime.ax_trusted
        if not args.preflight:
            step = "candidate build and repository gates"
            print("INIT-06: building Candidate.app, fixture, and checking source", flush=True)
            inventory = source_inventory(args.expected_head, args.allow_dirty)
            runtime.build_env = {**os.environ, "GOTOOLCHAIN": "local", "TMPDIR": runtime.env["TMPDIR"]}
            commands = {}
            for key, argv, timeout in (
                ("make app", ["bash", "scripts/with-test-go.sh", "make", "app", "APP_CHANNEL=candidate", f"APP_OUTPUT={runtime.output}"], 600),
                ("fixture", [*GO, "build", "-o", runtime.fixture, "./test/acceptance/init06/cmd/fixture"], 180),
                ("make check", ["bash", "scripts/with-test-go.sh", "make", "check"], 480),
                ("TestSoragePoliciesAndEvents", [*GO, "test", "./internal/archtest", "-run", "^TestSoragePoliciesAndEvents$"], 120),
                ("scripts/check-sot.sh", ["bash", "scripts/check-sot.sh"], 30),
                ("scripts/test-sot.mjs", ["node", "scripts/test-sot.mjs"], 30),
                ("git diff --check", ["/usr/bin/git", "diff", "--check", "HEAD"], 30),
            ):
                runtime.command(argv, sandbox=None, cwd=ROOT, env=runtime.build_env, timeout=timeout)
                if key != "fixture":
                    commands[key] = 0
            require(source_inventory(args.expected_head, args.allow_dirty) == inventory, "source changed during build/checks")
            app = verify_app(runtime.output, inventory)
            executable = "sha256:" + app["files"][APP]["sha256"]

            step = "live campaign"
            live_start = time.monotonic()
            signal.alarm(600)
            live = Campaign(runtime, expected_head=args.expected_head, candidate_sha256=executable, k6_pins=k6_pins)
            live.run()
            runtime.close_browsers()
            require(source_inventory(args.expected_head, args.allow_dirty) == inventory, "source changed during live campaign")
            require(verify_app(runtime.output, inventory) == app, "app changed during live campaign")
            parity_md = render_parity_markdown(live.parity_record)
            documents = {
                "pins": {
                    "candidate_sha256": executable,
                    "git_head": args.expected_head,
                    "source": inventory,
                    "app": app,
                    "k6": k6_pins,
                    "fixture_sha256": "sha256:" + sha(runtime.fixture),
                    "verified_k6_sha256": {name: row["sha256"] for name, row in k6_pins.items()},
                    "direct_registrations": ["sorage-epic026"],
                },
                "captures": live.captures,
                "scenarios": {
                    "physical_handset": "unverified",
                    "results": live.results,
                    "producers": {
                        "dolgorae": "fixture",
                        "providers": "fixture",
                        "serve": "fixture",
                        "sorage": "pinned-gate-k6",
                    },
                },
                "parity-record": live.parity_record,
                "checks": {
                    "commands": commands,
                    "chrome_version": runtime.chrome_version,
                    "native_ax_trusted": runtime.ax_trusted,
                    "system_haepari_isolation": {
                        "gul_seatbelt_write_denied_for_haepari_release": bool(
                            runtime.seatbelt_proof["canary_write_denied"]
                            and runtime.seatbelt_proof["profile_covers_haepari_release"]
                        ),
                        "seatbelt_canary_write_denied": bool(runtime.seatbelt_proof["canary_write_denied"]),
                        "seatbelt_profile_covers_protected_roots": bool(
                            runtime.seatbelt_proof["profile_covers_all_protected_roots"]
                        ),
                        "zero_haepari_integration": (
                            (runtime.data / "config.json").is_file()
                            and "haepari" not in (runtime.data / "config.json").read_text(errors="replace").lower()
                        ),
                    },
                    "system_sorage_isolation": live.sorage_isolation_report,
                },
            }
            logs = "".join(f"{case} passed\n" for case in sorted(live.results))
    except BaseException as exc:
        error = exc
        status["step"] = live.step if live else step
        if type(exc) in (ValueError, AssertionError):
            status["failure"] = init01.redact_error(str(exc), runtime.private if runtime else ())
        if isinstance(exc, Interrupted):
            status["interrupted"] = str(exc)
    finally:
        signal.alarm(0)
        watched = (signal.SIGINT, signal.SIGTERM, signal.SIGALRM)
        during_cleanup = []
        previous = {sig: signal.signal(sig, lambda signum, _: during_cleanup.append(signum)) for sig in watched}
        try:
            try:
                if runtime is not None:
                    with contextlib.suppress(Exception):
                        runtime.close_browsers()
                if live is not None:
                    with contextlib.suppress(Exception):
                        live.stop_sorage_daemons()
                if processes:
                    cleanup = processes.cleanup()
            finally:
                try:
                    if processes:
                        for tracked_root in list(processes.roots):
                            if tracked_root.exists():
                                shutil.rmtree(tracked_root)
                finally:
                    after, sys_hp_after, sys_sor_after, sys_hp_after_rows, sys_sor_after_rows = protected_snapshot(with_rows=True)
            remaining_scratch = sum(1 for r in (processes.roots if processes else ()) if r.exists())
            if cleanup is not None:
                cleanup["remaining_scratch"] = remaining_scratch
            require(remaining_scratch == 0 and before == after, "scratch survived or immutable protected trees changed")
        except Exception as exc:
            status["teardown_failure"] = str(exc) if type(exc) is ValueError else type(exc).__name__
            if error is None:
                error, status["step"] = exc, "teardown"
        finally:
            for sig, handler in previous.items():
                signal.signal(sig, handler)
        if during_cleanup and error is None:
            error = Interrupted(f"signal {during_cleanup[0]} during teardown")
            status["step"] = "teardown"
            status["interrupted"] = str(error)

    try:
        if error is None and documents is not None:
            documents["checks"].update(
                cleanup=cleanup,
                protected_before=before,
                protected_after=after,
                system_haepari_before=sys_hp_before,
                system_haepari_after=sys_hp_after,
                system_sorage_before=sys_sor_before,
                system_sorage_after=sys_sor_after,
                live_seconds=round(time.monotonic() - live_start, 3),
            )
            hp_diff = diff_tree_rows(sys_hp_before_rows["haepari-release"], sys_hp_after_rows["haepari-release"])
            sor_diff = diff_tree_rows(sys_sor_before_rows["sorage-home"], sys_sor_after_rows["sorage-home"])
            documents["checks"]["system_haepari_isolation"]["metadata_changed_during_run"] = hp_diff["metadata_changed_during_run"]
            documents["checks"]["system_haepari_isolation"]["metadata_diff"] = hp_diff
            documents["checks"]["system_sorage_isolation"]["metadata_changed_during_run"] = sor_diff["metadata_changed_during_run"]
            documents["checks"]["system_sorage_isolation"]["metadata_diff"] = sor_diff
            require(documents["checks"]["live_seconds"] <= 600, "live campaign exceeded 600 seconds")
            status["candidate_sha256"] = documents["pins"]["candidate_sha256"]
            if args.promote_dir:
                with tempfile.TemporaryDirectory(prefix="gul-init06-promotion.", dir="/tmp") as staging:
                    package, target = promote(
                        Path(staging), documents, logs, parity_md,
                        args.expected_head, runtime.private, args.promote_dir,
                    )
                    canonical_place = args.promote_dir == PROMOTION
                    placed_path = install_package(
                        package, target, args.expected_head, runtime.private, canonical_place=canonical_place,
                    )
                    status["manifest"] = placed_path + "/manifest.json"
            else:
                with tempfile.TemporaryDirectory(prefix="gul-init06-verify.", dir="/tmp") as staging:
                    promote(
                        Path(staging), documents, logs, parity_md,
                        args.expected_head, runtime.private, PROMOTION,
                    )
                status["evidence"] = documents
    except Exception as exc:
        error = exc
        status["step"] = "evidence verification or placement"
        if type(exc) is ValueError:
            status["failure"] = str(exc)
    status.update(
        cleanup=cleanup,
        protected_trees_unchanged=before == after,
        system_haepari_metadata_changed=sys_hp_before != sys_hp_after,
        system_sorage_metadata_changed=sys_sor_before != sys_sor_after,
    )
    if error is None:
        status["status"] = "passed"
    if receipt:
        write_receipt(receipt, status)
    if error is not None:
        raise error
    if args.preflight and not runtime.ax_trusted:
        print("INIT-06 preflight: AX permission unavailable, WKWebView fallback required", flush=True)
    print("INIT-06 preflight passed" if args.preflight else "INIT-06 live acceptance passed", flush=True)


def default_bins_dir():
    local = ROOT.parent / ".producer-packets/init06-bins"
    if local.is_dir():
        return local
    try:
        common = subprocess.check_output(
            ["/usr/bin/git", "rev-parse", "--path-format=absolute", "--git-common-dir"],
            cwd=ROOT, text=True, timeout=10,
        ).strip()
        candidate = Path(common).resolve().parents[1] / ".producer-packets/init06-bins"
        if candidate.is_dir():
            return candidate
    except (OSError, subprocess.SubprocessError, IndexError):
        pass
    return local


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--preflight", action="store_true")
    mode.add_argument("--verify", type=Path, metavar="PACKAGE_OR_MANIFEST")
    parser.add_argument(
        "--bins-dir",
        type=Path,
        default=default_bins_dir(),
    )
    parser.add_argument("--receipt", type=Path)
    parser.add_argument("--allow-dirty", action="store_true")
    parser.add_argument("--expected-head", default=BASE_HEAD)
    parser.add_argument("--promote-dir", type=Path)
    parser.add_argument("--require-link", action="store_true")
    args = parser.parse_args()
    require(re.fullmatch(r"[0-9a-f]{40}", args.expected_head), "expected HEAD must be a full lowercase Git hash")
    if args.verify:
        require(not args.receipt and not args.promote_dir and not args.allow_dirty, "--verify is read-only")
        require(not args.verify.is_symlink(), "package path must not be a symlink")
        target = args.verify.resolve()
        if target.is_file():
            require(target.name == "manifest.json", "--verify file must be manifest.json")
            target = target.parent
        is_canonical = target.parent == (PROMOTION / "external-handoff").resolve()
        verify_package(target, args.expected_head, linked=args.require_link, placed=is_canonical)
        print("INIT-06 promoted evidence verified")
        return
    require(args.preflight or args.receipt, "live mode requires --receipt")
    if args.promote_dir:
        require(not args.preflight, "--promote-dir cannot be combined with --preflight")
        args.promote_dir = args.promote_dir.resolve()
        is_tmp = args.promote_dir.is_relative_to("/private/tmp")
        require(
            args.promote_dir == PROMOTION.resolve() or is_tmp,
            "--promote-dir must be the repository E29-T3 evidence root or a /tmp directory",
        )
    receipt = receipt_target(args.receipt) if args.receipt else None
    for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGALRM):
        signal.signal(sig, interrupted)
    campaign(args, pinned_bins(args.bins_dir), receipt)


if __name__ == "__main__":
    sys.modules.setdefault("init06_runner", sys.modules[__name__])
    try:
        main()
    except (
        Interrupted, ValueError, AssertionError, KeyError, TypeError, AttributeError,
        OSError, subprocess.SubprocessError,
    ) as exc:
        message = str(exc) if type(exc) in (ValueError, Interrupted) else type(exc).__name__
        print(f"INIT-06: {message}", file=sys.stderr)
        sys.exit(1)
