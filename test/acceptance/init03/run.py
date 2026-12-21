#!/usr/bin/env python3
"""Build and exercise the isolated INIT-03 Candidate.app or verify its evidence."""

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
    APP, ARCHIVE_HEADING, BASE_HEAD, INIT, K3, PROMOTION, ROOT, check_cli_pins, digest, encode, manifest_for,
    pinned_bins, protected_snapshot, require, sandbox_profiles, sha, source_inventory, verify_app, verify_package,
)

# Reuse the checked browser login, authenticated RPC and Watch transport.
init01_path = ROOT / "test/acceptance/init01"
spec = importlib.util.spec_from_file_location("gul_init01", init01_path / "run.py")
init01 = importlib.util.module_from_spec(spec)
sys.path.insert(0, str(init01_path))
try:
    spec.loader.exec_module(init01)
finally:
    sys.path.pop(0)

HERE = Path(__file__).resolve().parent
REMOTE = "gul-init03.fixture.ts.net"
CHROME = Path("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
GO = ["bash", "scripts/with-test-go.sh", "go"]
SETTINGS = "SettingsService"
WORKSPACES = "WorkspaceService"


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
    """Track all process groups, including independently grouped check children."""

    def __init__(self, root):
        self.root = root
        self.children = {}
        self.groups = set()
        self.gates = set()
        self.check_groups = set()
        self.command_tokens = {str(root), "/tmp/" + root.name}
        self.sequence = 0

    def start(self, argv, env, cwd, *, control=False, stdin=None):
        self.sequence += 1
        log = self.root / f"process-{self.sequence}.log"
        with defer_signals(), contextlib.ExitStack() as files:
            stream = files.enter_context(log.open("wb"))
            errors = stream if control else files.enter_context(log.with_suffix(".err").open("wb"))
            proc = subprocess.Popen([str(a) for a in argv], env=env, cwd=cwd, start_new_session=True,
                                    stdin=subprocess.PIPE if control or stdin is not None else subprocess.DEVNULL,
                                    stdout=subprocess.PIPE if control else stream, stderr=errors)
            self.children[proc] = log
            self.groups.add(proc.pid)
        if stdin is not None:
            proc.stdin.write(stdin)
            proc.stdin.close()
        return proc

    def output(self, proc, timeout, expected):
        status = proc.wait(timeout=timeout)
        require(status == expected, f"child exit {status}, expected {expected} (process {self.children[proc].stem})")
        return self.children[proc].read_text()

    def receive(self, proc, timeout=8):
        require(select.select([proc.stdout], [], [], timeout)[0], "fixture control timed out")
        raw = proc.stdout.readline()
        if not raw:
            try:
                status = proc.wait(timeout=min(timeout, 1))
            except subprocess.TimeoutExpired:
                status = "unavailable (process still running)"
            print(f"INIT-03: fixture control closed, exit code {status}", flush=True)
            raise ValueError("fixture control closed")
        return json.loads(raw)

    def signal_group(self, pgid, sig):
        with contextlib.suppress(ProcessLookupError):
            os.killpg(pgid, sig)

    def stop(self, proc):
        self.signal_group(proc.pid, signal.SIGTERM)
        try:
            proc.wait(timeout=2)
        except subprocess.TimeoutExpired:
            self.signal_group(proc.pid, signal.SIGKILL)
            proc.wait(timeout=2)

    def owned(self):
        for proc in self.children:
            proc.poll()
        listing = subprocess.check_output(["/bin/ps", "-axww", "-o", "pid=,ppid=,pgid=,state=,command="],
                                          text=True, timeout=4)
        rows = []
        for line in listing.splitlines():
            fields = line.split(None, 4)
            if len(fields) == 5:
                pid, parent, group = map(int, fields[:3])
                rows.append((pid, parent, group, fields[3], fields[4]))
        require(os.getpgrp() not in self.groups, "unsafe cleanup group")
        for gate in self.gates:
            for file in (gate / "ready", gate / "ready.tmp"):
                try:
                    ready = read_json(file)
                except (OSError, ValueError):
                    continue
                for pid, _, group, _, command in rows:
                    if pid == ready["pid"] == ready["pgid"] == group and str(gate) in command:
                        self.groups.add(group)
                        self.check_groups.add(group)
        # A check can fork before publishing ready. Playwright can also detach
        # its daemon and Chrome from the launcher process group.
        pids = {p.pid for p in self.children if p.returncode is None}
        while True:
            additions = {pid for pid, parent, group, _, command in rows if pid != os.getpid()
                         and group != os.getpgrp()
                         and (group in self.groups or parent in pids or any(token in command for token in self.command_tokens))}
            if additions <= pids:
                break
            pids |= additions
        self.groups.update(group for pid, _, group, _, _ in rows if pid in pids)
        return [row for row in rows if row[0] in pids]

    def record_ready_groups(self):
        for gate in self.gates:
            for name in ("ready", "ready.tmp"):
                try:
                    ready = read_json(gate / name)
                    pid = ready["pid"]
                    if type(pid) is int and pid > 1 and pid != os.getpgrp() and pid == ready["pgid"] == os.getpgid(pid):
                        self.check_groups.add(pid)
                except (OSError, ValueError, KeyError):
                    continue

    def cleanup(self):
        self.record_ready_groups()
        for gate in self.gates:
            if gate.is_dir():
                (gate / "release").touch()
        if self.gates:
            time.sleep(0.15)
            self.record_ready_groups()
        census_error = None
        for sig, duration in ((signal.SIGTERM, 3), (signal.SIGKILL, 4)):
            deadline = time.monotonic() + duration
            while time.monotonic() < deadline:
                try:
                    rows = self.owned()
                except (OSError, subprocess.SubprocessError) as exc:
                    census_error = exc
                    self.record_ready_groups()
                    for group in self.check_groups | {p.pid for p in self.children if p.poll() is None}:
                        self.signal_group(group, sig)
                    break
                if not rows:
                    break
                for _, _, group, state, _ in rows:
                    if not state.startswith("Z"):
                        self.signal_group(group, sig)
                time.sleep(0.05)
        for proc in self.children:
            proc.wait(timeout=2)
            for stream in (proc.stdin, proc.stdout):
                if stream is not None:
                    stream.close()
        require(census_error is None, "process census was unavailable during cleanup")
        require(not self.owned(), "owned process groups survived cleanup")
        lsof = subprocess.run(["/usr/sbin/lsof", "-nP", "+D", str(self.root)], capture_output=True, timeout=12)
        require(lsof.returncode == 1 and not lsof.stdout and not lsof.stderr,
                "lsof could not prove there were no open campaign files")
        return {"remaining_processes": 0, "remaining_scratch": 0, "open_files": 0}


def until(check, message, timeout=12):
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
        self.strings = {s: self.string(s) for s in ("AXWindows", "AXChildren", "AXContents", "AXRole", "AXTitle",
                                                   "AXValue", "AXDescription", "AXPress", "AXDOMIdentifier",
                                                   "AXFocused", "AXFrontmost", "AXSubrole")}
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
                    value, buf, len(buf), 0x08000100):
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
                    # WKWebView can expose the AXWebArea through a scroll area's contents.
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
        node = until(lambda: self.match(label, ("AXButton", "AXLink", "AXRadioButton", "AXMenuItem"),
                                        return_node=True), f"AX control absent: {label}")
        try:
            status = self.ax.AXUIElementPerformAction(node, self.strings["AXPress"])
            require(status == 0, f"AXPress failed for {label} (AX error {status})")
        finally:
            self.cf.CFRelease(node)

    def login(self, password):
        roles = ("AXTextField", "AXSecureTextField")
        initial_error = self.frontmost_error
        next_activation = time.monotonic() + 0.5

        def find_field():
            nonlocal next_activation
            now = time.monotonic()
            if self.frontmost_error and now >= next_activation:
                self.frontmost_error = self.make_frontmost()
                next_activation = now + 0.5
            return (self.match("login-password", roles, return_node=True)
                    or self.match("비밀번호", roles, return_node=True))

        message = "AX password field absent"
        try:
            field = until(find_field, message, timeout=8)
        except ValueError as exc:
            if str(exc) != message:
                raise
            windows = web_areas = secure_fields = 0
            for node in self.walk(self.app):
                role = self.text(node, "AXRole")
                windows += role == "AXWindow"
                web_areas += role == "AXWebArea"
                secure_fields += (role == "AXSecureTextField" or
                                  role == "AXTextField" and self.text(node, "AXSubrole") == "AXSecureTextField")
            frontmost = self.copy(self.app, "AXFrontmost")
            try:
                active = bool(self.cf.CFBooleanGetValue(frontmost)) if frontmost else None
            finally:
                if frontmost:
                    self.cf.CFRelease(frontmost)
            raise ValueError(f"{message} (AXFrontmost initial={initial_error}, last={self.frontmost_error}, "
                             f"active={active}, windows={windows}, web_areas={web_areas}, "
                             f"secure_fields={secure_fields})") from None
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


# The fallback adds a test file through a Go overlay in scratch. It reuses
# Gul's existing test-only WKWebView probe and main-thread test harness.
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

func TestInit03WKProbe(t *testing.T) {
    root := os.Getenv("GUL_INIT03_PROBE_ROOT")
    cwd, err := os.Getwd()
    if root == "" || err != nil || cwd != root || filepath.Dir(root) != "/private/tmp" ||
        os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" {
        t.Fatal("private INIT-03 probe root required")
    }
    ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
    defer cancel()
    a, err := host.Attach(ctx, filepath.Join(root, "gul"))
    if err != nil {
        t.Fatal("isolated owner did not verify")
    }
    desktop := WailsHost{URL:a.Origin, CertificateDER:a.CertificateDER,
        DesktopCredential:a.DesktopCredential, LibraryOrigin:a.LibraryOrigin}
    visible := make(chan struct{})
    call := nativeInvocation{done:make(chan error,1), run:func() error {
        return desktop.run(ctx,nil,15*time.Second,func(){close(visible)})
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
        if err := out.Encode(probeLibraryEvaluate("Gul",source)); err != nil {
            t.Fatal("probe pipe closed")
        }
    }
    cancel()
    select {
    case <-call.done:
    case <-time.After(5*time.Second):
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
        overlay.write_bytes(encode({"Replace": {str(ROOT / "internal/desktop/init03_overlay_test.go"): str(source)}}))
        runtime.command([*GO, "test", "-c", "-tags", "gul_test_probe", "-overlay", overlay,
                         "-o", binary, "./internal/desktop"], sandbox=None, cwd=ROOT, env=runtime.build_env, timeout=95)
        self.digest = "sha256:" + sha(binary)
        self.process = runtime.start([binary, "-test.run=^TestInit03WKProbe$", "-test.timeout=70s"],
                                     sandbox="gul", control=True, env={**runtime.env,
                                         "GUL_RUN_NATIVE_WAILS_TEST": "1", "GUL_INIT03_PROBE_ROOT": str(runtime.root)})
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
            const control = [...document.querySelectorAll('button,a[href]')].find(e =>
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
    def __init__(self, runtime, origins):
        self.runtime = runtime
        super().__init__(runtime.root, runtime.origin, 390, 844, runtime.env, role="remote")
        self.runtime.processes.command_tokens.add(self.name)
        config = read_json(self.config)
        config["network"]["allowedOrigins"] += origins
        flags = config["browser"]["launchOptions"]["args"]
        flags[:] = [flag for flag in flags if not flag.startswith("--host-resolver-rules")]
        flags.append(f"--host-resolver-rules=MAP {REMOTE} 127.0.0.1, MAP * ~NOTFOUND")
        config["browser"]["launchOptions"].update(executablePath=str(CHROME))
        self.config.write_bytes(encode(config))

    def cli(self, *args, step=None, private=()):
        label = step or args[0]
        command = [self.runtime.playwright, "--config", self.config, f"-s={self.name}", *args]
        proc = self.runtime.processes.start(command, self.env, self.directory)
        status = proc.wait(timeout=20)
        raw = self.runtime.processes.children[proc].read_text()
        result = subprocess.CompletedProcess(command, status, raw, "")
        error = init01.playwright_error(result, closing=args[0] == "close")
        if error:
            headline = init01.redact_error(error, self.runtime.private | set(private))
            raise ValueError(f"Chrome / {label}: {headline[:180]}")
        if args[0] == "open":
            self.runtime.processes.owned()
        return raw


class Runtime:
    def __init__(self, root, processes, bins):
        self.root, self.processes, self.bins = root, processes, bins
        self.profiles = sandbox_profiles(root)
        self.env = {"PATH": str(root / "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin",
                    "LANG": "en_US.UTF-8", "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null"}
        for key, name in (("HOME", "home"), ("TMPDIR", "tmp"), ("XDG_CONFIG_HOME", "xc"),
                          ("XDG_CACHE_HOME", "xk"), ("XDG_DATA_HOME", "xd"), ("XDG_STATE_HOME", "xs"),
                          ("XDG_RUNTIME_DIR", "xr")):
            path = root / name
            path.mkdir(mode=0o700)
            self.env[key] = str(path)
        self.env["CFFIXED_USER_HOME"] = self.env["HOME"]
        self.data = root / "gul"
        self.data.mkdir(mode=0o700)
        (root / "haeryong").mkdir(mode=0o700)
        (root / "provider").mkdir(mode=0o700)
        (root / "ws").mkdir()
        (root / "bin").mkdir()
        (root / "pw").mkdir()
        self.playwright = shutil.which("playwright-cli")
        # The CLI's shebang may need the host's Node. Gul and producer CLIs use the closed PATH above.
        self.browser_path = os.environ["PATH"]
        init01.PASSWORD = secrets.token_urlsafe(24)
        self.private = {init01.PASSWORD, str(root), "/tmp/" + root.name, str(Path.home()), str(ROOT)}
        self.fixture = root / "fixture"
        self.output = root / "app-out"
        self.app = self.output / APP
        self.registration_bins = {}
        self.chrome = None

    def command(self, argv, *, sandbox="fixture", cwd=None, env=None, timeout=15, expected=0, stdin=None):
        proc = self.start(argv, sandbox=sandbox, cwd=cwd, env=env, stdin=stdin)
        return self.processes.output(proc, timeout, expected)

    def start(self, argv, *, sandbox="fixture", cwd=None, env=None, control=False, stdin=None):
        if sandbox:
            argv = ["/usr/bin/sandbox-exec", "-f", self.profiles[sandbox], *argv]
        return self.processes.start(argv, env or self.env, cwd or self.root, control=control, stdin=stdin)

    def helper(self, role, *args):
        return [self.fixture, "--root", self.root, "--role", role, *args]

    def fixture_control(self, proc, action):
        proc.stdin.write((action + "\n").encode())
        proc.stdin.flush()
        return self.processes.receive(proc)

    def remember(self, value):
        # All retained material is assembled from allowlisted observations.
        # Keep the actual native secrets as an independent final deny set.
        if isinstance(value, dict):
            for key, item in value.items():
                if key.lower() in {"next_page_token", "page_token", "next_cursor", "cursor", "csrftoken",
                                    "session_cookie", "desktopcredential", "setupcredential", "secret", "handoff_secret"}:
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
        self.ax_trusted = AX().trusted
        self.chrome_version = self.command([CHROME, "--version"], sandbox=None).strip()
        require(re.search(r"\b158\.", self.chrome_version), "Chrome major version must be 158")
        pins = {}
        for name, path in self.bins.items():
            expect_sha, _, contract = K3[name]
            argv = [path, "version", "--json"]
            if contract:
                argv.append("--identity")
            wrapped = json.loads(self.command(argv))
            observed = wrapped.get("result", wrapped)
            row = pins[name] = {"sha256": "sha256:" + expect_sha, "version": observed["version"]}
            if contract:
                require(observed["contract_manifest_digest"] == contract, "Podway identity differs")
                row["contract_manifest_digest"] = contract
                if name == "podway-panel":
                    self.panel_profile = json.loads(self.command([path, "version", "--json", "--read-schemas"]))
                    require(self.panel_profile["result"]["contract_manifest_digest"] == contract,
                            "Podway read-profile digest differs")
                    row["read_schemas"] = self.panel_profile["result"]["read_schemas"]
            else:
                row.update(read_schemas=observed.get("read_schemas", []), errors=observed.get("errors", []))
                if name == "gaori-obsrv006":
                    self.gaori_profile = observed
        check_cli_pins(pins)
        return pins

    def prepare_binaries(self):
        for name, path in self.bins.items():
            target = self.root / "bin" / name
            shutil.copyfile(path, target)
            target.chmod(0o500)
            require(sha(target) == K3[name][0], "copied K3 pin differs")
            self.registration_bins[name] = target

    def start_host(self):
        self.command(self.helper("cert"))
        with socket.socket() as primary, socket.socket() as library:
            for listener in (primary, library):
                listener.bind(("127.0.0.1", 0))
            self.port, self.library_port = (s.getsockname()[1] for s in (primary, library))
        self.origin = f"https://{REMOTE}:{self.port}"
        identity = {"majorMinorPatch": "1.104.2", "gitCommit": "a" * 40,
                    "long": "1.104.2-taaaaaaaaa-gbbbbbbbbb", "daemonLong": "1.104.2-taaaaaaaaa-gbbbbbbbbb"}
        node = {"BackendState": "Running", "Self": {"DNSName": REMOTE + ".", "Online": True,
                                                    "TailscaleIPs": ["100.64.0.1"]},
                "TailscaleIPs": ["100.64.0.1"]}
        serve = {"TCP": {str(self.port): {"HTTPS": True}},
                 "Web": {f"{REMOTE}:{self.port}": {"Handlers": {"/": {"Proxy":
                     f"https+insecure://127.0.0.1:{self.port}"}}}}}
        stub = self.root / "bin/tailscale"
        source = "#!/bin/sh\ncase \"$*\" in\n"
        for args, result in (("version --daemon --json", identity), ("status --json", node), ("serve status --json", serve)):
            source += f"  {shlex.quote(args)}) printf '%s\\n' {shlex.quote(json.dumps(result))} ;;\n"
        stub.write_text(source + "  *) exit 1 ;;\nesac\n")
        stub.chmod(0o500)
        self.dolgorae = self.start(self.helper("dolgorae"), control=True)
        require(self.processes.receive(self.dolgorae)["ready"], "Dolgorae fixture failed")
        self.start_library()
        self.flags = ["--data-directory", self.data, "--port", self.port, "--library-port", self.library_port,
                      "--tailnet-host", f"{REMOTE}:{self.port}", "--workspace-root", self.root / "ws",
                      "--dolgorae-socket", self.root / "dolgorae.sock", "--provider-home", self.root / "provider"]
        self.serve = self.start([self.app, "serve", *self.flags], sandbox="gul")

        def attach():
            require(self.serve.poll() is None, "Candidate.app serve exited")
            try:
                return json.loads(self.command(self.helper("attach"), timeout=4))
            except ValueError:
                return None

        info = until(attach, "Candidate.app did not become attachable")
        require(info["LibraryOrigin"] == f"http://127.0.0.1:{self.library_port}",
                "Gul did not attach its isolated Library listener")
        self.remember(info)
        self.local = init01.DirectRPC(info)
        self.local.login(setup=True)
        self.private.update({self.local.csrf, *(cookie.value for cookie in self.local.jar)})
        settings = self.local.rpc(SETTINGS, "Get")
        self.local.rpc(SETTINGS, "CompleteSetup", {"expectedRevision": settings["revision"]})
        self.command([self.app, "diagnose", "--data-directory", self.data], sandbox="gul")

    def start_library(self):
        self.library = self.start(self.helper("library", "--port", self.port,
                                              "--library-port", self.library_port), control=True)
        self.library_info = self.processes.receive(self.library)
        self.private.update(self.library_info[key] for key in ("root", "socket", "origin"))

    def start_chrome(self):
        self.chrome = Chrome(self, [self.library_info["origin"]])
        self.chrome.env["PATH"] = self.browser_path
        self.chrome.__enter__()
        self.private.update({self.chrome.csrf, self.chrome.observed_cookie, self.chrome.name})
        result = self.chrome.js("""
            const version = (await page.context().newCDPSession(page));
            const browser = await version.send('Browser.getVersion');
            const view = await page.evaluate(() => ({
                viewport: [innerWidth, innerHeight], bootstrap: typeof window.__GUL_NATIVE_BOOTSTRAP__
            }));
            await version.detach();
            return {product:browser.product, ...view};
        """, step="read actual Chrome viewport and authority")
        require(result["product"].startswith("Chrome/158.") and result["viewport"] == [390, 844]
                and result["bootstrap"] == "undefined", "remote browser build, viewport or authority differs")
        listing = self.chrome.rpc(SETTINGS, "ListTools")
        require(not listing.get("desktop"), "remote session received desktop authority")

    def stop_chrome(self):
        if self.chrome is not None:
            chrome, self.chrome = self.chrome, None
            chrome.close()


def receipt_target(path):
    require(path.is_absolute() and path.parent.is_dir() and not path.is_symlink(), "receipt needs an absolute scratch path")
    target = path.parent.resolve() / path.name
    require(target.is_relative_to("/private/tmp") and not target.exists(), "receipt must be a new file under /tmp")
    return target


def write_receipt(path, receipt):
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as file:
        file.write(encode(receipt))


def promote(root, documents, logs, expected_head, private_values, destination):
    executable = documents["pins"]["candidate_sha256"]
    directory = root / executable[7:]
    directory.mkdir(mode=0o700)
    for name, value in documents.items():
        (directory / (name + ".json")).write_bytes(encode(value))
    (directory / "redacted-logs.txt").write_text(logs)
    target = destination / "external-handoff" / directory.name
    relative = target.relative_to(ROOT)
    (directory / "manifest.json").write_bytes(encode(manifest_for(relative, directory, expected_head, executable)))
    verify_package(directory, expected_head, private_values=private_values, linked=False, placed=False)
    return directory, target


def install_package(directory, target, expected_head, private_values):
    require(not target.exists() and target.parent.resolve() == target.parent, "evidence target already exists or is redirected")
    previous = INIT.read_bytes()
    text = previous.decode()
    require(ARCHIVE_HEADING in text, "Initiatives §10.3 archive heading missing")
    prefix, rest = text.split(ARCHIVE_HEADING, 1)
    idx_h3 = rest.find("\n### ")
    idx_h2 = rest.find("\n## ")
    cut = min([i for i in (idx_h3, idx_h2) if i >= 0], default=-1)
    section, tail = (rest[:cut], rest[cut:]) if cut >= 0 else (rest, "")
    link = os.path.relpath(target / "manifest.json", INIT.parent)
    if re.search(r"\]\(" + re.escape(link) + r"\)", section):
        updated = text
    else:
        updated = prefix + ARCHIVE_HEADING + section.rstrip() + f"\n\n[Promoted E23-T4 evidence]({link})" + ("\n" + tail if tail else "\n")
    target.parent.mkdir(parents=True, exist_ok=True)
    created = False
    try:
        with defer_signals():
            target.mkdir()
            created = True
        for artifact in directory.iterdir():
            shutil.copyfile(artifact, target / artifact.name)
        require(INIT.read_bytes() == previous, "INIT-03 changed during evidence placement")
        INIT.write_text(updated)
        verify_package(target, expected_head, private_values=private_values)
        subprocess.run(["/usr/bin/git", "diff", "--check", "HEAD"], cwd=ROOT, check=True, timeout=30)
    except BaseException:
        with defer_signals():
            if INIT.read_bytes() == updated.encode():
                INIT.write_bytes(previous)
            if created:
                shutil.rmtree(target)
        raise
    return str(target.relative_to(ROOT))


def campaign(args, bins, receipt):
    from scenarios import Campaign

    before = protected_snapshot()
    root = None
    processes = None
    runtime = None
    documents, logs, cleanup, error = None, "", None, None
    after = None
    step = "preflight"
    live = None
    status = {"status": "failed", "physical_handset": "unverified"}
    try:
        with defer_signals():
            root = Path(tempfile.mkdtemp(prefix="gul-e23-", dir="/tmp")).resolve()
            processes = Processes(root)
        runtime = Runtime(root, processes, bins)
        cli = runtime.preflight()
        status["native_ax_trusted"] = runtime.ax_trusted
        if not args.preflight:
            step = "candidate build and repository gates"
            print("INIT-03: building Candidate.app and checking source", flush=True)
            inventory = source_inventory(args.expected_head, args.allow_dirty)
            runtime.build_env = {**os.environ, "GOTOOLCHAIN": "local", "TMPDIR": runtime.env["TMPDIR"]}
            commands = {}
            for key, argv, timeout in (
                ("make app", ["make", "app", "APP_CHANNEL=candidate", f"APP_OUTPUT={runtime.output}"], 600),
                ("fixture", [*GO, "build", "-o", runtime.fixture, "./test/acceptance/init03/cmd/fixture"], 180),
                ("make check", ["make", "check"], 480),
                ("TestToolReadOnly", [*GO, "test", "./internal/archtest", "-run", "^TestToolReadOnly$"], 120),
                ("scripts/check-sot.sh", ["bash", "scripts/check-sot.sh"], 30),
                ("scripts/test-sot.mjs", ["node", "scripts/test-sot.mjs"], 30),
                ("git diff --check", ["/usr/bin/git", "diff", "--check", "HEAD"], 30),
            ):
                runtime.command(argv, sandbox=None, cwd=ROOT, env=runtime.build_env, timeout=timeout)
                if key != "fixture":
                    commands[key] = 0
            require(source_inventory(args.expected_head, args.allow_dirty) == inventory, "source changed during build/checks")
            app = verify_app(runtime.output, inventory)
            runtime.prepare_binaries()
            step = "live campaign"
            live_start = time.monotonic()
            signal.alarm(600)
            live = Campaign(runtime)
            live.run()
            runtime.stop_chrome()
            require(source_inventory(args.expected_head, args.allow_dirty) == inventory, "source changed during live campaign")
            require(verify_app(runtime.output, inventory) == app, "app changed during live campaign")
            executable = "sha256:" + app["files"][APP]["sha256"]
            documents = {
                "pins": {"candidate_sha256": executable, "git_head": args.expected_head, "source": inventory,
                         "app": app, "cli": cli, "fixture_sha256": "sha256:" + sha(runtime.fixture),
                         "argv_trace": {"verified_binary_sha256": {name: row["sha256"] for name, row in cli.items()}},
                         "direct_registrations": ["podway-panel", "gaori-obsrv006"]},
                "captures": live.captures,
                "scenarios": {"physical_handset": "unverified", "results": live.results,
                              "producers": {"dolgorae": "fixture", "haeryong": "fixture"}},
                "checks": {"commands": commands, "chrome_version": runtime.chrome_version},
            }
            logs = "".join(f"{case} passed\n" for case in live.results)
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
                if processes:
                    cleanup = processes.cleanup()
            finally:
                try:
                    if root:
                        shutil.rmtree(root)
                finally:
                    after = protected_snapshot()
            require((not root or not root.exists()) and before == after, "scratch survived or protected trees changed")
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
            documents["checks"].update(cleanup=cleanup, protected_before=before, protected_after=after,
                                       live_seconds=round(time.monotonic() - live_start, 3))
            require(documents["checks"]["live_seconds"] <= 600, "live campaign exceeded 600 seconds")
            status["candidate_sha256"] = documents["pins"]["candidate_sha256"]
            if args.promote_dir:
                with tempfile.TemporaryDirectory(prefix="gul-init03-promotion.", dir="/tmp") as staging:
                    package, target = promote(Path(staging), documents, logs, args.expected_head, runtime.private, args.promote_dir)
                    status["manifest"] = install_package(package, target, args.expected_head, runtime.private) + "/manifest.json"
            else:
                with tempfile.TemporaryDirectory(prefix="gul-init03-verify.", dir="/tmp") as staging:
                    promote(Path(staging), documents, logs, args.expected_head, runtime.private, PROMOTION)
                status["evidence"] = documents
    except Exception as exc:
        error = exc
        status["step"] = "evidence verification or placement"
        if type(exc) is ValueError:
            status["failure"] = str(exc)
    status.update(cleanup=cleanup, protected_trees_unchanged=before == after)
    if error is None:
        status["status"] = "passed"
    if receipt:
        write_receipt(receipt, status)
    if error is not None:
        raise error
    if args.preflight and not runtime.ax_trusted:
        print("INIT-03 preflight: AX permission unavailable, WKWebView fallback required", flush=True)
    print("INIT-03 preflight passed" if args.preflight else "INIT-03 live acceptance passed", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--preflight", action="store_true")
    mode.add_argument("--verify", type=Path, metavar="PACKAGE_DIR")
    parser.add_argument("--bins-dir", type=Path, default=Path("/tmp/init03-isolated-bins"))
    parser.add_argument("--receipt", type=Path)
    parser.add_argument("--allow-dirty", action="store_true")
    parser.add_argument("--expected-head", default=BASE_HEAD)
    parser.add_argument("--promote-dir", type=Path)
    args = parser.parse_args()
    require(re.fullmatch(r"[0-9a-f]{40}", args.expected_head), "expected HEAD must be a full lowercase Git hash")
    if args.verify:
        require(not args.receipt and not args.promote_dir and not args.allow_dirty, "--verify is read-only")
        verify_package(args.verify, args.expected_head)
        print("INIT-03 promoted evidence verified")
        return
    require(args.preflight or args.receipt, "live mode requires --receipt")
    if args.promote_dir:
        args.promote_dir = args.promote_dir.resolve()
        require(not args.preflight and args.promote_dir == PROMOTION,
                "--promote-dir must be the repository E23-T4 evidence root")
    receipt = receipt_target(args.receipt) if args.receipt else None
    for sig in (signal.SIGINT, signal.SIGTERM, signal.SIGALRM):
        signal.signal(sig, interrupted)
    campaign(args, pinned_bins(args.bins_dir), receipt)


if __name__ == "__main__":
    # Load this module once under its normal name when the entry point is a script.
    sys.modules.setdefault("init03_runner", sys.modules[__name__])
    try:
        main()
    except (Interrupted, ValueError, AssertionError, KeyError, TypeError, AttributeError,
            OSError, subprocess.SubprocessError) as exc:
        # Source and protocol parsing failures can include private values.
        message = str(exc) if type(exc) in (ValueError, Interrupted) else type(exc).__name__
        print(f"INIT-03: {message}", file=sys.stderr)
        sys.exit(1)
