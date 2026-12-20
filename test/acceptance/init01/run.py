#!/usr/bin/env python3
"""Run the approval-gated INIT-01 server, app, web and dashboard campaign."""

import argparse
import base64
import contextlib
import gzip
import hashlib
import http.cookiejar
import http.server
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import select
import shutil
import signal
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import traceback
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zlib

sys.dont_write_bytecode = True

from isolation import (
    ACTOR_CANARY, FAKE_SHA, K1_COMMIT, K1_SHA, STALE_CONTEXT, assert_context, atomic_json, cleanup, daemon_env, digest,
    k1_identity, observed_reply, prepare, process_rows,
)

ROOT = Path(__file__).resolve().parents[3]
BROWSER_HELPERS = ROOT / "frontend/browser/verify-v2-acceptance.py"
SPEC = importlib.util.spec_from_file_location("gul_browser", BROWSER_HELPERS)
browser_helpers = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(browser_helpers)
PASSWORD = "isolated cockpit platform password"
AUTH = "AuthService"
SETTINGS = "SettingsService"
SESSIONS = "SessionService"
WORKSPACES = "WorkspaceService"
OPERATOR = "OperatorService"
CONVERSATION = "ConversationService"
DOLGORAE_HEALTH = "/v2/health"


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def eventually(check, message, timeout=25):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        result = check()
        if result:
            return result
        time.sleep(0.12)
    raise AssertionError(message() if callable(message) else message)


class Processes:
    def __init__(self, root):
        self.root = root
        self.children = []

    def start(self, argv, env, cwd=None, pipe=False):
        with tempfile.NamedTemporaryFile(dir=self.root, prefix="process-", suffix=".log", delete=False) as log:
            proc = subprocess.Popen(
                argv, cwd=cwd or self.root, env=env, start_new_session=True, text=True,
                stdin=subprocess.PIPE if pipe else subprocess.DEVNULL,
                stdout=subprocess.PIPE if pipe else log, stderr=log,
            )
            self.children.append(proc)
        return proc

    @staticmethod
    def stop(proc):
        if proc.poll() is None:
            try:
                os.killpg(proc.pid, signal.SIGTERM)
            except ProcessLookupError:
                pass
            try:
                proc.wait(10)
            except subprocess.TimeoutExpired:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait(5)
                raise AssertionError("owned process required SIGKILL")
        require(proc.returncode == 0, "owned process exited unsuccessfully")

    def close(self):
        errors = []
        for proc in reversed(self.children):
            try:
                self.stop(proc)
            except Exception as error:
                errors.append(error)
            finally:
                if proc.stdin:
                    proc.stdin.close()
                if proc.stdout:
                    proc.stdout.close()
        for _, group, _, command in process_rows():
            if group in {proc.pid for proc in self.children} and not command.endswith("<defunct>"):
                errors.append(AssertionError("owned child group remained after termination"))
                if str(self.root) + "/" in command:
                    try:
                        os.killpg(group, signal.SIGKILL)
                    except ProcessLookupError:
                        pass
        if errors:
            raise ExceptionGroup("child process cleanup", errors)


def execute(argv, env, timeout=300, cwd=ROOT):
    with subprocess.Popen(argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE, text=True, start_new_session=True) as process:
        try:
            stdout, stderr = process.communicate(timeout=timeout)
        except (subprocess.TimeoutExpired, InterruptedError):
            # A make or Go wrapper can still have children when its deadline expires.
            with contextlib.suppress(ProcessLookupError):
                os.killpg(process.pid, signal.SIGKILL)
            process.wait()
            raise
        if process.returncode:
            raise subprocess.CalledProcessError(process.returncode, argv, stdout, stderr)
        return stdout


def go_args(*args):
    return ["bash", "scripts/with-test-go.sh", "env", "GOTOOLCHAIN=local", "go", *args]


def private_go_env(root):
    original = dict(os.environ)
    toolchain, modules = execute(go_args("env", "GOROOT", "GOMODCACHE"), original).splitlines()
    for directory in ("go-cache", "build-home", "build-tmp"):
        (root / directory).mkdir(mode=0o700)
    return {
        "PATH": f"{Path(toolchain) / 'bin'}:{original['PATH']}", "HOME": str(root / "build-home"),
        "CFFIXED_USER_HOME": str(root / "build-home"), "TMPDIR": str(root / "build-tmp"),
        "GOCACHE": str(root / "go-cache"), "GOMODCACHE": modules,
        "GOTOOLCHAIN": "local", "GOPROXY": "off", "GOSUMDB": "off", "LANG": "en_US.UTF-8",
    }


def health(socket):
    result = subprocess.run(
        ["/usr/bin/curl", "--silent", "--fail", "--max-time", "2",
         "--unix-socket", str(socket), f"http://localhost{DOLGORAE_HEALTH}"],
        env={"PATH": "/usr/bin:/bin"}, capture_output=True, text=True, timeout=3,
    )
    if result.returncode != 0:
        return None
    decoded = json.loads(result.stdout)
    require(decoded["status"] == "ok" and decoded["version"] == "0.2.0"
            and decoded["api_version"] == "v2" and decoded["pid"] > 0, "K1 health fields differ from the pin")
    return decoded["pid"]


def verified_k1(root, home, socket, expected_pid=None):
    pid = eventually(lambda: health(socket), "pinned K1 socket did not become healthy")
    require(expected_pid is None or expected_pid == pid, "K1 health PID disagrees with its owned child")
    identity = k1_identity(root, pid, home, socket)
    require(identity is not None, "K1 PID does not own both staged binary and isolated socket")
    return identity


def restore_dolgorae_stdio(root, codex_bin, codex_sha):
    real = root / "codex-real"
    shutil.copyfile(codex_bin, real)
    real.chmod(0o700)
    require(digest(real) == codex_sha, "installed Codex digest differs from the supplied pin")
    shim = root / "bin/codex"
    original = shim.read_text()
    shim.write_text(original[:original.index("os.execv(")] + """
real = root / "codex-real"
os.execv(str(real), [str(real), *sys.argv[1:]])
""")


@contextlib.contextmanager
def responses_fixture():
    """Replay the ordinary accountless Responses stream used in E16."""
    calls = []
    marker = "GUL_INIT01_SCRIPTED_RESPONSE"
    model = "gpt-5.6-luna"
    limit = 1 << 20

    class Handler(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args):
            return

        def reply(self, status, payload, content_type="application/json"):
            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            self.wfile.flush()

        def do_GET(self):
            if self.path == "/v1/models" and not self.headers.get("Authorization"):
                self.reply(200, json.dumps({"data": [
                    {"id": model, "object": "model", "owned_by": "bounded-loopback"},
                ]}).encode())
            else:
                self.reply(404, b"{}")

        def do_POST(self):
            try:
                size = int(self.headers.get("Content-Length", "0"))
                if self.path != "/v1/responses" or not 0 < size <= limit or self.headers.get("Authorization"):
                    raise ValueError("bounded accountless request required")
                raw = self.rfile.read(size)
                encoding = self.headers.get("Content-Encoding", "identity")
                if encoding == "gzip":
                    with gzip.GzipFile(fileobj=io.BytesIO(raw)) as stream:
                        raw = stream.read(limit + 1)
                elif encoding != "identity":
                    raise ValueError("unsupported request encoding")
                if len(raw) > limit:
                    raise ValueError("decoded request exceeds byte bound")
                request = json.loads(raw)
                if not isinstance(request, dict) or not isinstance(request.get("input"), list):
                    raise ValueError("invalid Responses request")
            except (ValueError, EOFError, OSError, zlib.error):
                self.reply(400, b'{"error":"bounded fixture protocol failure"}')
                return
            user = [item for item in request["input"] if isinstance(item, dict) and item.get("role") == "user"]
            if not user or marker not in json.dumps(user[-1]):
                self.reply(422, b'{"error":"scripted user input missing"}')
                return
            calls.append(1)
            response_id = "init01-response"
            item = {"type": "message", "role": "assistant", "id": "init01-final",
                    "content": [{"type": "output_text", "text": marker}]}
            frames = [
                {"type": "response.created", "response": {"id": response_id}},
                {"type": "response.output_item.done", "item": item},
                {"type": "response.completed", "response": {"id": response_id, "usage": {
                    "input_tokens": 0, "output_tokens": 0, "total_tokens": 0,
                    "input_tokens_details": None, "output_tokens_details": None,
                }}},
            ]
            payload = "".join(f"event: {frame['type']}\ndata: {json.dumps(frame)}\n\n" for frame in frames).encode()
            self.reply(200, payload, "text/event-stream")

    class FixtureServer(http.server.ThreadingHTTPServer):
        def handle_error(self, request, client_address):
            log_failure(sys.exception())

    with FixtureServer(("127.0.0.1", 0), Handler) as server:
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield server.server_port, calls, marker, model
        finally:
            server.shutdown()
            worker.join(5)


class DirectRPC:
    def __init__(self, attachment):
        self.origin = attachment["Origin"]
        pinned = ssl.create_default_context(cadata=ssl.DER_cert_to_PEM_cert(base64.b64decode(attachment["CertificateDER"])))
        self.jar = http.cookiejar.CookieJar()
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}),
            urllib.request.HTTPSHandler(context=pinned), urllib.request.HTTPCookieProcessor(self.jar))
        self.desktop = attachment["DesktopCredential"]
        self.setup = attachment["SetupCredential"]
        self.csrf = ""
        self.next_mutation = 0

    def rpc(self, service, method, body=None, *, status=200, extra=None):
        if (service, method) in MUTATIONS:
            time.sleep(max(0, self.next_mutation - time.monotonic()))
            self.next_mutation = time.monotonic() + 0.65
        path = f"/gul.v2.{service}/{method}"
        request = urllib.request.Request(self.origin + path, data=json.dumps(body or {}).encode(), headers={
            "Origin": self.origin, "Content-Type": "application/json", "Connect-Protocol-Version": "1",
            "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
            "X-Gul-Request": "1", "X-Gul-Desktop": self.desktop, "X-Gul-CSRF": self.csrf, **(extra or {}),
        })
        try:
            response = self.opener.open(request, timeout=10)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            require(response.code == status, f"{service}/{method} HTTP status {response.code}, expected {status}")
            return json.loads(response.read() or b"{}")

    def login(self, setup=False):
        password = {"password": base64.b64encode(PASSWORD.encode()).decode()}
        if setup:
            self.rpc(AUTH, "FirstRunSetup", password, extra={"X-Gul-Setup": self.setup})
        self.csrf = self.rpc(AUTH, "Login", password)["session"]["csrfToken"]


MUTATIONS = {(SETTINGS, "SaveTool"), (SETTINGS, "CompleteSetup"), (WORKSPACES, "Register"), (SESSIONS, "CreateSession"),
             (SESSIONS, "SaveDraft"), (SESSIONS, "Submit"), (OPERATOR, "Close"), (OPERATOR, "ResolveInteraction")}


def register(client, relative):
    roots = client.rpc(WORKSPACES, "ListRoots")["roots"]
    require(len(roots) == 1, "expected one approved Workspace root")
    return client.rpc(WORKSPACES, "Register", {"relativePath": relative, "rootId": roots[0]["rootId"]})["workspace"]["workspaceId"]


def create(client, workspace, refs=(), name="INIT-01 isolated session", *, edit=False):
    options = client.rpc(SESSIONS, "GetCreationOptions", {"workspaceId": workspace})
    require(options.get("contextRefsSupported"), "Gul did not expose the K1 context capability")
    return client.rpc(SESSIONS, "CreateSession", {
        "workspaceId": workspace, "name": name,
        "mode": "SESSION_MODE_CAN_EDIT" if edit else "SESSION_MODE_READ_ONLY", "driver": "codex-app",
        "approvalPolicy": "interactive", "contextRefs": list(refs), "clientAttemptId": str(uuid.uuid4()),
    })["session"]["sessionId"]


def turn(client, session, prompt):
    draft = client.rpc(SESSIONS, "GetDraft", {"sessionId": session})
    saved = client.rpc(SESSIONS, "SaveDraft", {
        "sessionId": session, "expectedRevision": draft.get("revision", "0"), "content": prompt,
    })
    require(not saved.get("conflict"), "K1 draft conflicted")
    attempt = client.rpc(SESSIONS, "Submit", {
        "sessionId": session, "consumedDraftRevision": saved["revision"], "clientAttemptId": str(uuid.uuid4()),
    })["attempt"]
    require(attempt["status"] == "ATTEMPT_STATUS_ACCEPTED", "K1 turn was not accepted")


def history(client, session, text='{"ok":true}'):
    def observed():
        items = client.rpc(CONVERSATION, "ListConversation", {"sessionId": session, "limit": 50}).get("items", [])
        return any(text in item.get("text", "") and item.get("kind") != "CONVERSATION_KIND_USER" for item in items)
    eventually(observed, "K1 assistant response is missing")


def close_session(client, session):
    result = client.rpc(OPERATOR, "Close", {
        "sessionId": session, "confirmed": True, "interruptConsent": True, "clientRequestId": str(uuid.uuid4()),
    })
    require(result.get("status") == "RUN_ACTION_STATUS_CONFIRMED", "K1 session close was not confirmed")


def row(client, tool, workspace=None):
    body = {"toolId": tool}
    if workspace:
        body["workspaceId"] = workspace
    matches = client.rpc(SETTINGS, "ListTools", body).get("tools", [])
    require(len(matches) == 1, f"missing tool row for {tool}")
    return matches[0]


def shipped_campaign(root, process, gul, demo, *, prompt="basic_stream", response='{"ok":true}',
                     restart=True, verify_dashboard=None):
    port = browser_helpers.free_port()
    home = root / "home/.dolgorae"
    socket = home / "run/dolgorae.sock"
    workspace = root / "shipped-work"
    workspace.mkdir(mode=0o700)
    args = [str(gul), "serve", "--port", str(port), "--library-port=-1",
            "--data-directory", str(root / "shipped-data"),
            "--workspace-root", str(workspace), "--provider-home", str(home)]
    # Deliberately omit both the executable and socket flags.
    env = daemon_env(root)

    def attach():
        proc = process.start(args, env)
        identity = verified_k1(root, home, socket)
        def attach_ready():
            if proc.poll() is not None:
                raise AssertionError("shipped Gul exited before attachment")
            attached = subprocess.run([demo, "--root", root, "--attach-shipped"],
                                      env=env, capture_output=True, text=True, timeout=10)
            return json.loads(attached.stdout) if attached.returncode == 0 else None

        view = eventually(attach_ready, "shipped host Attach failed")
        return proc, identity, DirectRPC(view)

    def wait_registry(client):
        # The direct health check and Gul's cached capability probe run
        # independently. Wait for the shipped registry without forcing a probe.
        def compatible():
            provider = row(client, "dolgorae")
            require(provider["registration"]["locator"]["path"] == str(socket),
                    "shipped PATH discovery did not expose the isolated default socket")
            status = provider["health"]
            require(status in {"compatible", "stopped", "unavailable"},
                    f"unexpected shipped K1 registry health {status}")
            return status == "compatible"

        eventually(compatible, "shipped K1 registry did not complete its capability probe", timeout=12)

    proc, identity, client = attach()
    client.login(setup=True)
    wait_registry(client)
    ws = register(client, ".")
    settings = client.rpc(SETTINGS, "Get")
    client.rpc(SETTINGS, "CompleteSetup", {"expectedRevision": settings["revision"]})
    refs = ["aq:gaori:run:init01-shipped", "aq:podway:task:init01-shipped"]
    session = create(client, ws, refs)
    turn(client, session, prompt)
    history(client, session, response)
    require(client.rpc(SESSIONS, "GetSession", {"sessionId": session})["session"]["contextRefs"] == refs,
            "shipped Gul did not read back the explicit refs in order")
    for constraint in ({"workspaceId": ws}, {"contextRef": refs[0]}, {"workspaceId": ws, "contextRef": refs[0]}):
        result = client.rpc(SESSIONS, "ListSessions", constraint)
        require([s["sessionId"] for s in result.get("sessions", [])] == [session], "shipped K1 filter membership differs")
    if restart:
        assert_context(root, session, refs)
        process.stop(proc)
        successor, after, client = attach()
        require(after == identity, "shipped Gul restart changed K1 PID/start identity/socket owner")
        client.login()
        wait_registry(client)
        history(client, session, response)
        if verify_dashboard:
            verify_dashboard(client.origin, session)
        close_session(client, session)
        history(client, session, response)
        process.stop(successor)
    else:
        close_session(client, session)
        process.stop(proc)


class Control:
    def __init__(self, proc):
        self.proc = proc
        self.info = self.receive()

    def receive(self, action="startup"):
        require(select.select([self.proc.stdout], [], [], 20)[0], f"demo-host {action} control timed out")
        line = self.proc.stdout.readline()
        require(bool(line), "demo host exited before its control reply")
        result = json.loads(line)
        if not result.get("ok"):
            raise AssertionError(f"demo-host {action} rejected: {redact_error(str(result.get('error', 'no detail')))}")
        return result

    def call(self, action, **fields):
        self.proc.stdin.write(json.dumps({"action": action, **fields}) + "\n")
        self.proc.stdin.flush()
        return self.receive(action)

    def counters(self):
        return self.call("counters")

    def traffic(self, operation):
        return [call for call in (self.counters()["traffic"] or []) if call["path"] == f"/api/v1/{operation}"]


def redact_error(headline, private_values=()):
    headline = re.sub(r"\x1b\[[0-?]*[ -/]*[@-~]", "", headline)
    headline = re.sub(r"[\x00-\x1f\x7f]", " ", headline)
    values = {encoded for value in (PASSWORD, ACTOR_CANARY, STALE_CONTEXT, *private_values) if value for encoded in (
        value, json.dumps(value)[1:-1], urllib.parse.quote(value, safe=""),
        base64.b64encode(value.encode()).decode(),
    )}
    for value in sorted(values, key=len, reverse=True):
        headline = headline.replace(value, "[redacted]")
    headline = re.sub(
        r"""(?i)\b(?:authorization|set-cookie|cookies?|__Host-gul-session|password|secret|credential|"""
        r"""(?:access[_-]?|refresh[_-]?|csrf)?token|desktopCredential|api[_-]?key|"""
        r"""x-gul-(?:csrf|desktop|setup|carrier))\b["']?\s*[:=].*""",
        "[redacted credential]", headline)
    headline = re.sub(r"(?i)\bbearer\s+[^\s,;]+", "Bearer [redacted]", headline)
    headline = re.sub(r"\bsk-[A-Za-z0-9_-]+", "[redacted]", headline)
    headline = re.sub(r"""(?i)https?://[^\s"'<>]+""", "[url]", headline)
    headline = re.sub(r"""(["'`])(?:file://)?/(?:private|tmp|var|Users|Volumes)/[^"'`]*\1""", "[path]", headline)
    headline = re.sub(r"""(?:file://)?/(?:private|tmp|var|Users|Volumes)/[^\s"'<>),;]+""", "[path]", headline)
    return re.sub(r"[A-Za-z0-9_+/-]{32,}={0,2}", "[redacted]", headline).strip()[:300]


def log_failure(error):
    locations = [(Path(frame.f_code.co_filename).name, frame.f_code.co_name, line)
                 for frame, line in traceback.walk_tb(error.__traceback__)
                 if frame.f_globals.get("__name__") in {__name__, "isolation"}
                 and frame.f_code.co_name != "require"]
    filename, function, line = locations[-1] if locations else ("run.py", "main", 0)
    location = f"{filename}:{line} in {function}"
    if isinstance(error, (subprocess.CalledProcessError, subprocess.TimeoutExpired)):
        command = error.cmd if isinstance(error.cmd, (list, tuple)) else []
        tool = Path(command[0]).name if command else "subprocess"
        if isinstance(error, subprocess.TimeoutExpired):
            reason = f"{tool} timed out after {error.timeout} seconds"
        else:
            reason = f"{tool} exited with status {error.returncode}"
            for detail in (error.stderr or b"").splitlines():
                if isinstance(detail, bytes):
                    detail = detail.decode(errors="replace")
                if detail.strip():
                    reason += f" ({redact_error(detail)})"
                    break
    elif isinstance(error, urllib.error.HTTPError):
        reason = f"HTTP status {error.code}"
    elif isinstance(error, urllib.error.URLError):
        reason = str(error.reason) if isinstance(error.reason, OSError) else "URL request failed"
    elif isinstance(error, OSError):
        reason = error.strerror or str(error)
    elif isinstance(error, json.JSONDecodeError):
        reason = f"{error.msg} at JSON line {error.lineno}, column {error.colno}"
    elif isinstance(error, KeyError):
        reason = "expected response field is missing"
    else:
        reason = str(error)
    headline = redact_error(reason.splitlines()[0]) if reason else ""
    print(f"INIT-01 {location}: {type(error).__name__}: {headline or 'failure detail unavailable'}",
          file=sys.stderr, flush=True)
    if isinstance(error, BaseExceptionGroup):
        for child in error.exceptions:
            log_failure(child)
    elif error.__cause__ is not None:
        log_failure(error.__cause__)
    elif error.__context__ is not None and not error.__suppress_context__:
        log_failure(error.__context__)
    return location, headline


def playwright_error(result, closing):
    for output in (result.stdout, result.stderr):
        error = re.search(r"(?m)^### Error[ \t]*(?::[ \t]*(.*))?$", output)
        if error:
            lines = [error.group(1) or "", *output[error.end():].splitlines()]
            for line in lines:
                line = line.strip()
                if line.startswith("###"):
                    break
                if line and not line.startswith("```"):
                    return line
            return "Playwright returned an error without a headline"
    if not closing:
        for line in (result.stdout + "\n" + result.stderr).splitlines():
            if re.match(r"(?i)^(?:error: )?(?:session closed\b|(?:the )?browser .+ is not open\b)", line.strip()):
                return line
    if result.returncode:
        return next((line.strip() for line in (result.stderr + "\n" + result.stdout).splitlines()
                     if line.strip()), f"CLI exited with status {result.returncode}")
    return None


class Browser:
    def __init__(self, root, origin, width, height, build_env, desktop=None, *, role):
        self.origin, self.width, self.height, self.desktop = origin, width, height, desktop
        self.role = role
        self.directory = Path(tempfile.mkdtemp(prefix="b", dir=root))
        self.config = self.directory / "playwright.json"
        self.name = f"gi{uuid.uuid4().hex[:8]}"
        self.next_mutation = 0
        self.csrf = ""
        self.observed_cookie = ""
        self.env = {**build_env, "HOME": str(self.directory), "CFFIXED_USER_HOME": str(self.directory),
                    "TMPDIR": str(self.directory), "XDG_CACHE_HOME": str(self.directory),
                    "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(root / "pw"),
                    "PLAYWRIGHT_DAEMON_SESSION_DIR": str(self.directory / "pw-session")}
        url = urllib.parse.urlsplit(origin)
        try:
            pin = browser_helpers.certificate_spki_pin(url.port)
        except (OSError, subprocess.SubprocessError):
            self.fail("read HTTPS pin", "could not read the fixture's TLS certificate")
        flags = [f"--ignore-certificate-errors-spki-list={pin}", "--no-proxy-server",
                 "--disable-background-networking", "--disable-sync"]
        if url.hostname != "127.0.0.1":
            flags.append("--host-resolver-rules=MAP gul-init01.fixture.ts.net 127.0.0.1, MAP * ~NOTFOUND")
        self.config.write_text(json.dumps({"browser": {
            "browserName": "chromium",
            "isolated": False,
            "userDataDir": str(self.directory / "profile"),
            "contextOptions": {"serviceWorkers": "block"},
            "launchOptions": {"channel": "chrome", "headless": os.environ.get("GUL_TEST_HEADED") != "1", "args": flags},
        }, "network": {"allowedOrigins": [origin]}}))

    def fail(self, step, headline, private=()):
        headline = redact_error(headline, (self.desktop, self.csrf, self.observed_cookie, self.name, *private))
        message = f"Playwright {self.role} / {step}: {headline or 'failure detail unavailable'}"
        print(message, file=sys.stderr, flush=True)
        raise AssertionError(message) from None

    def cli(self, *args, step=None, private=()):
        step = step or args[0]
        try:
            result = subprocess.run(["playwright-cli", "--config", str(self.config), f"-s={self.name}", *args],
                                    cwd=self.directory, env=self.env, capture_output=True, text=True, timeout=60)
        except subprocess.TimeoutExpired:
            self.fail(step, "CLI timed out after 60 seconds")
        except OSError as error:
            self.fail(step, error.strerror or "could not start the CLI")
        headline = playwright_error(result, closing=args[0] == "close")
        if headline:
            self.fail(step, headline, private)
        return result.stdout

    def js(self, code, args=None, *, step, private=()):
        # Playwright CLI validates navigation URLs before resolving a base URL.
        source = (
            "async page => { page.setDefaultTimeout(15000);\n"
            f"const fixtureOrigin = {json.dumps(self.origin)};\n"
            f"const input = {json.dumps(args)};\n{code}\n}}"
        )
        output = self.cli("run-code", source, step=step, private=private)
        try:
            return browser_helpers.unpack(output)
        except (IndexError, json.JSONDecodeError):
            self.fail(step, "run-code returned no valid JSON result")

    def __enter__(self):
        try:
            self.cli("open", self.origin, step="open pinned HTTPS")
            self.cli("resize", str(self.width), str(self.height))
            login = self.js("""
                if (input.desktop) {
                  await page.addInitScript(({origin, credential}) => {
                    if (location.origin === origin) Object.defineProperty(window, '__GUL_NATIVE_BOOTSTRAP__',
                      {value: {desktopCredential: credential}, configurable: true});
                  }, {origin: input.origin, credential: input.desktop});
                  await page.reload();
                }
                await page.getByLabel('비밀번호',{exact:true}).fill(input.password);
                const login = page.waitForResponse(r => r.url() === input.origin + '/gul.v2.AuthService/Login');
                await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();
                const response = await login;
                if (!response.ok()) throw Error('isolated browser login HTTP ' + response.status());
                await page.getByRole('heading',{name:'받은함',exact:true}).waitFor();
                const session = await page.evaluate(async () => {
                    const response = await fetch('/gul.v2.AuthService/GetSession', {method:'POST',
                        headers:{'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1'},body:'{}'});
                    if (!response.ok) throw Error('isolated session read HTTP ' + response.status);
                    return (await response.json()).session;
                });
                if (!session?.authenticated || !session.csrfToken) throw Error('isolated authenticated session unavailable');
                return {csrf:session.csrfToken,
                        cookies:(await page.context().cookies(input.origin)).filter(c=>c.name==='__Host-gul-session')};
            """, {"origin": self.origin, "desktop": self.desktop, "password": PASSWORD}, step="sign in through Gul")
            self.login_result(login)
        except Exception:
            with contextlib.suppress(Exception):
                self.close()
            raise
        return self

    def login_result(self, login):
        self.csrf = login["csrf"]
        if len(login["cookies"]) != 1:
            self.fail("sign in through Gul", "browser did not receive a private login cookie")
        self.observed_cookie = login["cookies"][0]["value"]

    def close(self):
        self.cli("close")
        eventually(lambda: not any((self.directory.parent / "pw").glob(f"*/{self.name}.sock")),
                   "isolated Playwright daemon socket remained after close", timeout=8)

    def __exit__(self, error_type, *_exc):
        if error_type is None:
            self.close()
        else:
            with contextlib.suppress(Exception):
                self.close()

    def rpc(self, service, method, body=None, *, status=200, extra=None):
        if (service, method) in MUTATIONS:
            self.pace()
        result = self.post(f"/gul.v2.{service}/{method}", body or {}, extra)
        require(result["status"] == status, f"browser {service}/{method} HTTP status {result['status']}, expected {status}")
        return result["body"]

    def pace(self):
        time.sleep(max(0, self.next_mutation - time.monotonic()))
        self.next_mutation = time.monotonic() + 0.65

    def post(self, path, body, headers=None):
        return self.js("""
          return await page.evaluate(async ({path, body, headers}) => {
            const r = await fetch(path, {method:'POST',headers,body:JSON.stringify(body)});
            const raw = await r.text();
            let data; try {data = JSON.parse(raw)} catch {data = {}}
            return {status:r.status,body:data,raw};
          }, input);
        """, {"path": path, "body": body, "headers": self.headers(headers)},
            step=f"POST {path.rsplit('/', 1)[-1]}", private=tuple((headers or {}).values()))

    def headers(self, other=None):
        headers = {"Content-Type": "application/json", "Connect-Protocol-Version": "1",
                   "X-Gul-Request": "1", "X-Gul-CSRF": self.csrf}
        if self.desktop:
            headers["X-Gul-Desktop"] = self.desktop
        return {**headers, **(other or {})}

    def invoke(self, tool, op, status=200, **fields):
        self.pace()
        result = self.post("/gul.v2.Cockpit/Invoke", {"tool": tool, "operation": op, **fields})
        require(result["status"] == status, f"browser cockpit {op} HTTP status {result['status']}, expected {status}")
        return result

    def step_up(self):
        return self.rpc(AUTH, "StepUp", {"password": base64.b64encode(PASSWORD.encode()).decode()})

    def watch(self, key, workspace="", after="", visibility=False):
        self.js(r"""
            await page.evaluate(async ({key,workspace,after,headers,visibility}) => {
              const watches = window.init01Watches ??= {};
              const controller = new AbortController();
              const state = watches[key] = {controller,frames:[],focus:[],visibility:[]};
              const r = await fetch('/gul.v2.Cockpit/Watch', {method:'POST',headers,signal:controller.signal,
                body:JSON.stringify({workspace,after,focus:'focused'})});
              if (!r.ok || !r.headers.get('content-type')?.startsWith('application/x-ndjson')) throw Error('watch refused');
              const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
              let carry = '';
              state.setFocus = async focus => {
                const update = [focus, null];
                state.focus.push(update);
                try {
                  const r = await fetch('/gul.v2.Cockpit/Focus', {method:'POST',headers,signal:controller.signal,
                      credentials:'same-origin',
                      body:JSON.stringify({subscription:state.id,focus})});
                  update[1] = r.status;
                } catch {
                  update[1] = 'network error';
                }
                return update[1];
              };
              state.change = () => {
                state.visibility.push(document.visibilityState);
                void state.setFocus(document.hidden ? 'hidden' : 'focused');
              };
              (async () => {
                for (;;) {
                  const {done,value} = await reader.read();
                  if (done) {
                    state.ended = true;
                    break;
                  }
                  carry += value;
                  for (let at; (at = carry.indexOf('\n')) >= 0;) {
                    const line = carry.slice(0,at); carry = carry.slice(at+1);
                    if (!line) continue;
                    const frame = JSON.parse(line);
                    state.frames.push(frame);
                    if (frame.type === 'ready') {
                      state.id = frame.subscription;
                      if (visibility) document.addEventListener('visibilitychange',state.change);
                    }
                  }
                }
              })().catch(() => { state.ended = true });
            }, input);
            await page.waitForFunction(key => !!window.init01Watches[key].id, input.key, {polling:100});
            return true;
        """, {"key": key, "workspace": workspace, "after": after, "headers": self.headers(), "visibility": visibility},
            step=f"open Watch {key}")

    def stream(self, key):
        return self.js("""
            const tab=page.context().pages().find(tab=>tab.url().startsWith(input.origin + '/'));
            return await tab.evaluate(key=>{
              const watch = window.init01Watches[key];
              return {frames:watch.frames,focus:watch.focus,visibility:watch.visibility,ended:!!watch.ended};
            }, input.key);
        """, {"key": key, "origin": self.origin}, step=f"read Watch {key}")

    def wait_watch_focus(self, key, expected):
        state = {}
        hidden = expected == "hidden"

        def observe():
            nonlocal state
            state = self.js("""
                const pages = page.context().pages();
                const tab = pages.find(tab => tab.url().startsWith(fixtureOrigin + '/'));
                const selected = {watchTabSelected: tab === page, tabCount: pages.length};
                if (!tab || selected.watchTabSelected === input.hidden ||
                    selected.tabCount !== (input.hidden ? 2 : 1)) return selected;
                const visibility = await tab.evaluate(async ({key,hidden}) => {
                  const watch = window.init01Watches[key];
                  const state = {hidden: document.hidden, visibilityState: document.visibilityState,
                    hasFocus: document.hasFocus(), events: watch.visibility.slice(-4),
                    focus: watch.focus.slice(-4), ended: !!watch.ended};
                  if (!state.ended && !state.hidden && state.visibilityState === 'visible' &&
                      (!hidden || !state.hasFocus)) {
                    state.probeStatus = await watch.setFocus(hidden ? 'hidden' : 'focused');
                  }
                  return state;
                }, input);
                return {...selected, ...visibility};
            """, {"key": key, "hidden": hidden}, step=f"confirm {expected} Watch Focus {key}")
            if "probeStatus" in state:
                require(state["probeStatus"] == 204, failure())
                return "tab_switch_authenticated_focus_probe"
            if (hidden and state.get("hidden") is True and state["visibilityState"] == "hidden"
                    and not state["hasFocus"] and not state["ended"]
                    and state["events"][-1:] == ["hidden"] and state["focus"][-1:] == [["hidden", 204]]):
                return "native_visibilitychange"
            return None

        def failure():
            return f"Watch {key} did not confirm {expected} Focus. Last state {redact_error(json.dumps(state))}"

        return eventually(observe, failure, timeout=20)

    def close_watch(self, key):
        self.js("""
            const tab=page.context().pages().find(tab=>tab.url().startsWith(input.origin + '/'));
            return await tab.evaluate(key=>{
              const watch=window.init01Watches[key];
              document.removeEventListener('visibilitychange',watch.change);
              watch.controller.abort();
              return true;
            }, input.key);
        """, {"key": key, "origin": self.origin}, step=f"close Watch {key}")


def frame(client, key, *, tool=None, type=None, title=None, timeout=25):
    def match():
        for entry in client.stream(key)["frames"]:
            data = entry.get("data", {})
            label = data.get("title")
            if entry.get("tool") == "gaori" and data.get("runs"):
                label = data["runs"][0].get("command_id")
            if ((tool is None or entry.get("tool") == tool) and (type is None or entry.get("type") == type)
                    and (title is None or label == title)):
                return entry
        return None
    return eventually(match, "cockpit Watch did not emit its expected frame", timeout=timeout)


def desktop_operations(browser, control):
    initial = browser.rpc(SETTINGS, "ListTools")
    require(initial.get("desktop"), "loopback desktop authentication was absent")
    revision = initial["revision"]
    for registration in control.info["registrations"]:
        result = browser.rpc(SETTINGS, "SaveTool", {"expectedRevision": revision, "registration": registration})
        revision = result["revision"]
        saved = next(tool for tool in result["tools"] if tool["toolId"] == registration["toolId"])
        require(saved["health"] == "compatible" and saved["registration"]["pin"] == registration["pin"],
                "desktop registration or pinned health was not confirmed")
        if registration["toolId"] == "gaori":
            require(saved["registration"]["cli"]["handshakeArgv"] == registration["cli"]["handshakeArgv"],
                    "I4 handshake argv did not survive registration")
    require(int(revision) == int(initial["revision"]) + 2, "desktop registration advanced an unexpected revision")
    require(control.counters()["adminState"] == 0, "fake admin modified state by itself")
    browser.invoke("sorage", "runtime.reload", 403, confirmed=True)
    browser.step_up()
    browser.invoke("sorage", "runtime.reload", 403, confirmed=False)
    require(len(control.traffic("admin")) == 0, "admin reached the fixture without explicit authorization")
    browser.invoke("sorage", "runtime.reload", confirmed=True)
    require(control.counters()["adminState"] == 1, "confirmed Mac-local admin did not cause exactly one state change")
    request = control.traffic("admin")
    require(len(request) == 1 and header(request[0], "Aquarium-Origin") == "local"
            and header(request[0], "Aquarium-Auth-Strength") == "step-up", "admin delivery lacked its elevated local I2 context")
    return revision


def header(traffic, name):
    return next((values[0] for key, values in traffic["headers"].items() if key.lower() == name.lower()), "")


def require_static_cockpit_error(reply, code, action_class):
    body = reply["body"]
    require(body == {"code": code, "class": action_class, "retryable": False} and body["retryable"] is False,
            f"cockpit {code} response differed from the static error contract")


def protected_request(client, workspace):
    session = create(client, workspace, edit=True)
    turn(client, session, "interactive_all")
    for kind, decision, protected in (
            ("COMMAND", "ACCEPT_ONCE", False), ("FILE", "DECLINE", False), ("PERMISSION", "DECLINE", True)):
        client.rpc(OPERATOR, "ResolveInteraction", pending(client, session, kind, decision, protected=protected))
    request = pending(client, session, "INPUT", "ANSWER", protected=True)
    detail = client.rpc(OPERATOR, "GetInteraction", {
        "sessionId": session, "interactionId": request["interactionId"],
    })["card"]
    question_id = "q-secret"
    require(detail.get("containsProtectedInput") is True
            and any(q.get("questionId") == question_id and q.get("isSecret") is True
                    for q in detail.get("input", {}).get("questions", [])),
            "K1 did not expose the expected protected question")
    request["answers"] = [{"questionId": question_id, "values": ["use-env"]}]
    return request


def pending(client, session, kind, decision, *, protected):
    def card():
        cards = client.rpc(OPERATOR, "ListInteractions", {"sessionId": session}).get("cards", [])
        return next((c for c in cards if c.get("state") == "INTERACTION_STATE_PENDING"), None)
    item = eventually(card, f"pending K1 {kind} card did not arrive")
    choice = "INTERACTION_DECISION_" + decision
    require(item.get("kind") == "INTERACTION_KIND_" + kind, f"unexpected pending K1 card kind while waiting for {kind}")
    require(choice in item.get("decisions", []), f"pending K1 {kind} card did not offer {choice}")
    require(item.get("containsProtectedInput", False) is protected,
            f"pending K1 {kind} card protection did not match containsProtectedInput={str(protected).lower()}")
    return {"sessionId": session, "clientAttemptId": str(uuid.uuid4()), "decision": choice,
            **{key: item[key] for key in ("interactionId", "interactionRevision", "runRevision", "threadGeneration", "turnRef")}}


def finish_protected(client, session):
    client.rpc(OPERATOR, "ResolveInteraction", pending(client, session, "MCP", "DECLINE", protected=True))
    close_session(client, session)


def web_boundary(root, local, remote, desktop, control, ws, revision):
    remote.js("""
        await page.goto(fixtureOrigin + '/settings');
        await page.getByText('도구 등록은 Mac의 Gul 앱에서 할 수 있습니다.',{exact:true}).waitFor();
        if (await page.locator('#settings-tools button').filter({hasText:'편집'}).count()) throw Error('remote tool editor');
        return true;
    """, step="verify remote Settings registration copy")
    registration = control.info["registrations"][0]
    exposed = remote.rpc(SETTINGS, "ListTools")
    require(not exposed.get("desktop") and not exposed.get("revision") and
            all("registration" not in item for item in exposed.get("tools", [])), "remote received registration metadata")
    remote.rpc(SETTINGS, "SaveTool", {"expectedRevision": revision, "registration": registration},
               status=403, extra={"X-Gul-Desktop": desktop.desktop})
    require(desktop.rpc(SETTINGS, "ListTools")["revision"] == revision, "remote registration changed the registry revision")

    for operation, route, method, want in (("handoff.get", "snapshot", "GET", '"title"'), ("handoff.pin", "action", "POST", '"handoffId"')):
        before = len(control.traffic(route))
        result = remote.invoke("sorage", operation)
        calls = control.traffic(route)
        require(len(calls) == before + 1 and calls[-1]["method"] == method and want in result["raw"],
                "remote allowlisted operation failed")
        call = calls[-1]
        for key, value in {"Aquarium-Origin": "remote", "Aquarium-Shell-Origin": remote.origin,
                           "Aquarium-Auth-Strength": "session", "Aquarium-Actor": "user",
                           "Aquarium-Actor-Via": "gul", "Aquarium-Client": "gul/0.2.0"}.items():
            require(header(call, key) == value, "remote operation was missing a required I2 header")
        require(header(call, "Aquarium-Principal-Ref") and header(call, "Aquarium-Request-Id")
                and not header(call, "Aquarium-Step-Up-At") and not header(call, "Aquarium-Passive-Read"),
                "remote I2 request or grant metadata is incorrect")
    for operation, route in (("memo.list", "provider-read"), ("memo.get", "local-snapshot")):
        before = len(control.traffic(route))
        remote.invoke("sorage", operation, 403)
        require(len(control.traffic(route)) == before, "first-release ceiling sent a forbidden upstream request")

    request = protected_request(local, ws)

    def check(boundary, item, status):
        deletes = len(control.traffic("delete"))
        remote.invoke("sorage", "handoff.deletion_approve", status, confirmed=True)
        result = remote.rpc(OPERATOR, "ResolveInteraction", item, status=status)
        if status == 403:
            require(result.get("code") == "permission_denied", "protected answer did not return PermissionDenied")
        path = f"/v2/sessions/{item['sessionId']}/interactions/{item['interactionId']}/answer"
        delta = int(status == 200)
        require(control.call("counters", path=path)["answers"] == delta
                and len(control.traffic("delete")) == deletes + delta, f"D47/D48 upstream count disagreed at {boundary}")

    check("missing grant", request, 403)
    remote.step_up()
    remote.invoke("sorage", "runtime.reload", 403, confirmed=True)
    require(control.counters()["adminState"] == 1, "remote step-up reached the I1 admin operation")
    control.call("clock", milliseconds=299999)
    check("5m-1ms", request, 200)
    eventually(lambda: observed_reply(root, request["sessionId"]), "native provider missed the valid remote answer")
    finish_protected(local, request["sessionId"])
    expired = protected_request(local, ws)
    control.call("clock", milliseconds=1)
    check("exact 5m", expired, 403)
    close_session(local, expired["sessionId"])
    mac = protected_request(local, ws)
    local.rpc(OPERATOR, "ResolveInteraction", mac)
    path = f"/v2/sessions/{mac['sessionId']}/interactions/{mac['interactionId']}/answer"
    require(control.call("counters", path=path)["answers"] == 1, "Mac-local answer did not reach K1 exactly once")
    eventually(lambda: observed_reply(root, mac["sessionId"]), "native provider missed the Mac-local answer")
    finish_protected(local, mac["sessionId"])

    credential = "fixture-browser-credential-canary"
    carrier = str(root / "private-carrier-canary")
    blocked = remote.invoke("sorage", "handoff.artifact", 404, arguments={"headers": {
        "Authorization": "Bearer " + credential, "Aquarium-Origin": "local",
        "Aquarium-Principal-Ref": "forged-fixture-principal", "X-Gul-Carrier": carrier,
        "X-Extension": "valid-extension",
    }})
    require_static_cockpit_error(blocked, "NOT_FOUND", "target_missing")
    redirected = remote.invoke("sorage", "project.get", 502)
    require_static_cockpit_error(redirected, "tool_redirect", "operator_repair")
    require(control.counters()["redirectHits"] == 0, "off-endpoint redirect was not refused")
    call = control.traffic("failure")[-1]
    require(header(call, "X-Extension") == "valid-extension" and header(call, "Aquarium-Origin") == "remote",
            "remote request lost trusted classification or a permitted extension")
    for name in ("Cookie", "Authorization", "X-Gul-CSRF", "X-Gul-Desktop", "X-Gul-Carrier", "X-Forwarded-For"):
        require(not header(call, name), "reserved header left Gul's boundary")
    outputs = blocked["raw"] + redirected["raw"] + json.dumps(control.counters().get("traffic", []))
    for logfile in (root / "logs").glob("*"):
        if logfile.is_file():
            outputs += logfile.read_text(errors="replace")
    for secret in (credential, carrier, PASSWORD, remote.csrf, remote.observed_cookie, desktop.desktop,
                   "native-private-canary", "forged-fixture-principal", str(root / "i1.sock"), str(root / "relay.sock"), str(root / "d/k1.sock")):
        require(secret not in outputs, "credential, cookie, carrier or socket escaped into tool traffic, log or remote output")


def browser_event_privacy(remote, desktop, control):
    # A private handle must never appear even when the adjacent public schema
    # field is present. The host acceptance adds an authenticated owner control.
    control.call("snapshot", title="unowned-snapshot-canary", handle="unowned-handle-canary")
    remote.watch("remote-privacy")
    desktop.watch("local-privacy")
    try:
        frame(desktop, "local-privacy", type="snapshot", title="local-only-snapshot")
        frame(desktop, "local-privacy", type="event", title="local-only-event")
        control.call("event", id="private-one", title="unowned-event-canary", handle="unowned-handle-canary")
        control.call("event", id="public-one", title="public-event-one")
        cursor = frame(remote, "remote-privacy", type="event", title="public-event-one")["cursor"]
        control.call("event", id="private-two", title="unowned-replay-canary", handle="unowned-handle-canary")
        control.call("event", id="public-two", title="public-event-two")
        frame(remote, "remote-privacy", type="event", title="public-event-two")
        remote.watch("remote-replay", after=cursor)
        try:
            frame(remote, "remote-replay", type="event", title="public-event-two")
            for key in ("remote-privacy", "remote-replay"):
                observed = json.dumps(remote.stream(key)["frames"])
                require(not any(secret in observed for secret in ("local-only", "unowned-")),
                        "remote event serializer exposed an origin- or handle-filtered frame")
        finally:
            remote.close_watch("remote-replay")
        state = desktop.rpc(SETTINGS, "ListTools")
        registration = dict(control.info["registrations"][0], remote=False)
        updated = desktop.rpc(SETTINGS, "SaveTool", {"expectedRevision": state["revision"], "registration": registration})
        control.call("event", id="disabled-exposure", title="exposure-disabled-canary")
        frame(desktop, "local-privacy", type="event", title="exposure-disabled-canary")
        remote.watch("exposure-disabled", after=cursor)
        try:
            time.sleep(0.45)
            for key in ("remote-privacy", "exposure-disabled"):
                observed = remote.stream(key)
                require(all(item["type"] == "ready" for item in observed["frames"]) if key == "exposure-disabled"
                        else "exposure-disabled-canary" not in json.dumps(observed["frames"]),
                        "remote exposure toggle failed to filter a current or replayed event")
        finally:
            remote.close_watch("exposure-disabled")
        desktop.rpc(SETTINGS, "SaveTool", {"expectedRevision": updated["revision"], "registration": dict(registration, remote=True)})
    finally:
        desktop.close_watch("local-privacy")
        remote.close_watch("remote-privacy")
        control.call("snapshot", title="sorage-initial")


def approved_workspace(root, build_env):
    work = root / "Workspace"
    work.mkdir(mode=0o700)
    (work / "Plain").mkdir(mode=0o700)
    (work / "Other").mkdir(mode=0o700)
    (root / "workspace-link").symlink_to(work, target_is_directory=True)
    repo = work / "Repository"
    repo.mkdir(mode=0o700)
    env = {**build_env, "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
           "GIT_TEMPLATE_DIR": str(root / "empty-template")}
    (root / "empty-template").mkdir(mode=0o700)

    def git(*args, directory=repo):
        execute(["/usr/bin/git", "-c", "core.hooksPath=/dev/null", "-c", "user.name=Gul fixture",
                 "-c", "user.email=fixture@gul.invalid", *args], env, cwd=directory)

    git("init", "--quiet", directory=work)
    git("init", "--quiet", directory=work / "Other")
    git("init", "--quiet")
    git("commit", "--quiet", "--allow-empty", "-m", "Anchor fixture")
    for name in ("First-Worktree", "Second-Worktree"):
        git("worktree", "add", "--quiet", "--detach", str(work / name))
        require((root / "workspace-link" / name.lower()).samefile(work / name),
                "linked worktree case alias did not resolve on the fixture volume")


def nav(browser):
    browser.js("""
        const names=['워크플로','점검','리뷰','리소스','라이브러리','핸드오프·메모','문서 동기화','사용량'];
        const menu=page.getByRole('button',{name:'콕핏 메뉴',exact:true});
        const nav=page.getByRole('navigation',{name:'콕핏 메뉴',exact:true});
        for (const name of names) {
            if (input.mobile) await menu.click();
            await nav.getByRole('link',{name,exact:true}).click();
            await page.getByRole('heading',{name,exact:true}).waitFor();
            await page.locator('[data-cockpit-state=unavailable]').waitFor();
        }
        if (await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)) throw Error('navigation overflows');
        return true;
    """, {"mobile": browser.width < 768}, step="navigate Korean cockpit menu")


def area(browser, name, state, workspace=None):
    browser.js("""
        await page.goto(fixtureOrigin + input.path);
        await page.locator('[data-cockpit-state=' + input.state + ']').waitFor();
        if (await page.getByText('unknown-schema-partial',{exact:true}).count()) throw Error('partial data visible');
        return true;
    """, {"path": f"/cockpit/{name}" + (f"?workspace={workspace}" if workspace else ""), "state": state},
        step=f"verify {name} {state} view")


def settings_health(browser, tool, text):
    browser.js("""
        await page.goto(fixtureOrigin + '/settings');
        await page.getByRole('heading',{name:'도구 등록 및 상태',exact:true}).waitFor();
        const row=page.locator('#settings-tools > section').filter({has:page.getByText(input.tool,{exact:true})});
        await row.getByText(input.tool + ' · ' + input.text,{exact:true}).waitFor();
        return true;
    """, {"tool": tool, "text": text}, step=f"verify {tool} health in Settings")


def dashboard_health(desktop, remote, control, ws, other):
    settings_health(desktop, "Gaori", "호환")
    for tool, action, state in (("sorage", "sorage", "stopped"), ("gaori", "gaori", "removed")):
        control.call(action, state=state)
        require(row(desktop, tool, ws)["health"] in {"unavailable", "absent", "stopped"}, "tool absence was hidden")
    require(row(desktop, "dolgorae")["health"] == "compatible", "K1 was affected by other tools' absence")
    area(desktop, "checks", "unavailable")
    area(remote, "handoffs-memos", "unavailable")
    session = create(desktop, ws, name="도구 중지 중 K1")
    turn(desktop, session, "basic_stream")
    history(desktop, session)
    close_session(desktop, session)
    for tool in ("sorage", "gaori"):
        control.call(tool, state="incompatible")
        require(row(desktop, tool, ws)["health"] == "incompatible", "whole-tool incompatibility was hidden")
    area(desktop, "checks", "incompatible")
    area(remote, "handoffs-memos", "incompatible")
    control.call("gaori", state="healthy")
    control.call("gaori", state="target")
    desktop.invoke("gaori", "runs list", 502, workspace=ws)
    require(row(desktop, "gaori", ws)["health"] == "target_incompatible"
            and row(desktop, "gaori", other)["health"] == "compatible", "I4 target failure contaminated another target")
    control.call("gaori", state="healthy")
    control.call("sorage", state="healthy")
    control.call("sorage", state="unknown-schema")
    reply = remote.invoke("sorage", "handoff.get", 409)
    require("unknown-schema-partial" not in reply["raw"], "unknown schema returned partial remote data")
    area(remote, "handoffs-memos", "incompatible")
    control.call("sorage", state="healthy")


def dashboard_anchors(root, desktop, control):
    refs = []
    registrations = []
    for name in ("First-Worktree", "Second-Worktree"):
        before = {w["workspaceId"] for w in desktop.rpc(WORKSPACES, "List").get("workspaces", [])}
        desktop.pace()
        desktop.js("""
            await page.goto(fixtureOrigin + '/settings');
            await page.getByRole('button',{name:'Workspace 추가',exact:true}).click();
            await page.getByRole('button',{name:input + ' 열기',exact:true}).click();
            await page.getByRole('button',{name:'이 폴더를 Workspace로 추가',exact:true}).click();
            await page.getByText('Workspace를 추가했습니다.',{exact:true}).waitFor();
            return true;
        """, name, step=f"register {name} in Settings")
        workspaces = desktop.rpc(WORKSPACES, "List").get("workspaces", [])
        new = [w["workspaceId"] for w in workspaces if w["workspaceId"] not in before]
        require(len(new) == 1, "Settings did not register exactly one linked worktree")
        registered = new[0]
        registrations.append(registered)
        observed = control.call("anchors", workspace=registered)["refs"]

        def git_ref(kind, location):
            import hashlib
            return f"aq:git:{kind}:" + hashlib.sha256(os.fsencode(location)).hexdigest()

        require(observed["Repo"] == git_ref("repo", root / "Workspace/Repository/.git")
                and observed["Worktree"] == git_ref("worktree", root / "Workspace" / name),
                "DiscoverAnchors differed from the exact canonical §7.3 refs")
        refs.append(observed)
    require(refs[0]["Repo"] == refs[1]["Repo"] and refs[0]["Worktree"] != refs[1]["Worktree"],
            "linked worktrees lost their common repository or distinct attachments")
    return registrations


def dashboard_fanin(browser, control, workspace, details):
    tools = browser.rpc(SETTINGS, "ListTools", {"toolId": "gaori"})
    registration = tools["tools"][0]["registration"]
    # Keep the gated read alive while separate Playwright commands open a
    # second Watch, query the registry, and refresh the Checks view.
    registration["cli"]["deadlineMillis"] = 30_000
    browser.rpc(SETTINGS, "SaveTool", {"expectedRevision": tools["revision"], "registration": registration})
    browser.js("""
        await page.bringToFront();
        await page.goto(fixtureOrigin + '/cockpit/checks?workspace='+encodeURIComponent(input));
        await page.locator('[data-cockpit-state]').waitFor();
        return true;
    """, workspace, step="open target Checks view")
    before = control.counters()["gaoriReads"]
    with contextlib.ExitStack() as primary:
        with contextlib.ExitStack() as secondary:
            control.call("gaori", state="busy")
            try:
                browser.watch("fan-in", workspace, visibility=True)
                primary.callback(browser.close_watch, "fan-in")
                eventually(lambda: control.counters()["gaoriReads"] > before, "busy Gaori never started")
                health = row(browser, "gaori", workspace)["health"]
                require(health == "busy", f"Gaori registry reported {health}, expected busy while the read was held")
                browser.watch("busy-two", workspace)
                secondary.callback(browser.close_watch, "busy-two")
                browser.js("""
                    await page.getByRole('button',{name:'도구 상태 다시 확인',exact:true}).click();
                    await page.locator('[data-cockpit-state=busy]').waitFor({timeout:4000});
                    return true;
                """, step="verify busy Checks view")
                require(control.counters()["gaoriReads"] == before + 1, "busy tool received duplicate in-flight reads")
            finally:
                control.call("gaori", state="release")
            for key in ("fan-in", "busy-two"):
                frame(browser, key, tool="gaori", type="snapshot", title="gaori-initial")
            require(row(browser, "gaori", workspace)["health"] == "compatible",
                    "Gaori registry did not recover after the held read finished")
            require(control.counters()["gaoriReads"] == before + 1, "Gaori recovery duplicated the read")

        frame(browser, "fan-in", tool="sorage", type="snapshot", title="sorage-initial")
        reads = len(control.traffic("snapshot"))
        control.call("resync")
        frame(browser, "fan-in", tool="sorage", type="resync")
        frame(browser, "fan-in", tool="sorage", type="snapshot", title="sorage-after-resync")
        require(len(control.traffic("snapshot")) == reads + 1, "I1 resync did not evict and reread its snapshot")
        initial = control.counters()["gaoriReads"]
        control.call("marker", title="gaori-after-marker")
        frame(browser, "fan-in", tool="gaori", title="gaori-after-marker")
        require(control.counters()["gaoriReads"] == initial + 1, "Gaori page change did not arrive on the next poll")
        browser.js("""
            const devtools = await page.context().newCDPSession(page);
            try {
                await devtools.send('Emulation.setFocusEmulationEnabled', {enabled:false});
            } finally {
                await devtools.detach();
            }
            if (page.context().pages().length !== 1) throw Error('Checks tab must be the only tab before switching');
            return true;
        """, step="prepare the Checks tab for native focus")
        browser.cli("tab-new", "about:blank", step="open the second Chrome tab")
        browser.cli("tab-select", "1", step="activate the second Chrome tab")
        # Give native visibilitychange a chance before sending the Focus probe.
        time.sleep(1)
        details["hidden_trigger"] = browser.wait_watch_focus("fan-in", "hidden")
        before = control.counters()
        control.call("marker", title="gaori-hidden-change")
        time.sleep(11)
        after = control.counters()
        require(before["gaoriReads"] == after["gaoriReads"],
                "hidden Chrome tab continued Gaori polling")
        browser.cli("tab-select", "0", step="reactivate the Checks tab")
        browser.cli("tab-close", "1", step="close the second Chrome tab")
        browser.wait_watch_focus("fan-in", "focused")
        frame(browser, "fan-in", tool="gaori", title="gaori-hidden-change")
        require(control.counters()["gaoriReads"] == after["gaoriReads"] + 1, "visible Chrome tab did not resume polling once")


def dashboard_context(root, desktop, remote, workspace, other):
    refs = ["aq:gaori:run:" + "dashboard-" + "a" * 175, "aq:podway:task:dashboard-ordered"]
    desktop.pace()
    session = desktop.js(r"""
        await page.goto(fixtureOrigin + '/new');
        await page.getByLabel('작업 폴더',{exact:true}).selectOption(input.workspace);
        await page.getByLabel('프로바이더 (드라이버)',{exact:true}).selectOption('codex-app');
        await page.getByLabel('세션 이름',{exact:true}).fill('INIT-01 대시보드 참조');
        await page.getByLabel('연관 참조 (줄당 하나)',{exact:true}).fill(input.refs.join('\n'));
        await page.getByLabel('첫 지시사항',{exact:true}).fill('basic_stream');
        const created = page.waitForResponse(r => r.url() === fixtureOrigin + '/gul.v2.SessionService/CreateSession');
        await page.getByRole('button',{name:'세션 시작',exact:true}).click();
        const response = await created;
        if (!response.ok()) throw Error('dashboard CreateSession HTTP ' + response.status());
        await page.waitForURL(/\/s\/[^/]+$/);
        return await page.evaluate(() => decodeURIComponent(location.pathname.split('/').at(-1)));
    """, {"workspace": workspace, "refs": refs}, step="create dashboard session with ordered refs")
    history(desktop, session)
    detail = desktop.rpc(SESSIONS, "GetSession", {"sessionId": session})["session"]
    require(detail["contextRefs"] == refs, "dashboard creation lost ordered explicit refs")
    assert_context(root, session, refs)

    second = create(desktop, other, refs[:1], "INIT-01 다른 폴더")
    third = create(desktop, workspace, ["aq:gaori:run:dashboard-other"], "INIT-01 다른 참조")
    for view in (desktop, remote):
        for label, ws, ref, allowed, excluded in (
                ("workspace", workspace, "", ["INIT-01 대시보드 참조", "INIT-01 다른 참조"], ["INIT-01 다른 폴더"]),
                ("context ref", "", refs[0], ["INIT-01 대시보드 참조", "INIT-01 다른 폴더"], ["INIT-01 다른 참조"]),
                ("intersection", workspace, refs[0], ["INIT-01 대시보드 참조"], ["INIT-01 다른 폴더", "INIT-01 다른 참조"]),
                ("empty intersection", other, "aq:gaori:run:init01-absent", [], [])):
            view.js("""
                await page.goto(fixtureOrigin + '/sessions');
                const apply = page.getByRole('button',{name:'필터 적용',exact:true});
                const form = page.locator('form').filter({has:apply});
                const workspace = form.locator('select');
                const value = await page.evaluate(value => CSS.escape(value), input.workspace);
                await workspace.locator('option[value="' + value + '"]').waitFor({state:'attached'});
                await workspace.selectOption({value:input.workspace});
                await form.getByLabel('연관 참조 필터',{exact:true}).fill(input.ref);
                await apply.click();
                const link = name => page.locator('a.read-session-row').filter({has:page.getByText(name,{exact:true})});
                for (const name of input.allowed) await link(name).waitFor();
                for (const name of input.excluded) await link(name).waitFor({state:'hidden'});
                if (!input.allowed.length) await page.getByText('이 필터에 해당하는 세션이 없습니다.',{exact:true}).waitFor();
                return true;
            """, {"workspace": ws, "ref": ref, "allowed": allowed, "excluded": excluded},
                step=f"verify dashboard {label} filter")
    remote.js("""
        await page.goto(fixtureOrigin + '/s/'+encodeURIComponent(input.session));
        const ref=page.locator('.read-detail-content > ul[aria-label="연관 참조"]').getByText(input.ref,{exact:true});
        await ref.waitFor();
        const layout=await ref.evaluate(node=>{
            const range=document.createRange();range.selectNodeContents(node);
            return {lines:new Set(Array.from(range.getClientRects(), rect=>rect.top)).size, viewport:innerWidth,
                overflow:document.documentElement.scrollWidth>innerWidth ||
                    [...document.querySelectorAll('.read-main,.read-detail-content')].some(n=>n.scrollWidth>n.clientWidth)};
        });
        if(layout.viewport !== input.width || layout.lines < 2 || layout.overflow)
            throw Error('unexpected mobile context-ref layout ' + JSON.stringify(layout));
        return true;
    """, {"session": session, "ref": refs[0], "width": remote.width}, step="verify mobile context-ref wrapping")
    for sid in (session, second, third):
        close_session(desktop, sid)


def working_tree_identity(env):
    # Match package-app.sh's byte-level diff and untracked file hashes.
    diff = subprocess.check_output(
        ["git", "diff", "--binary", "--no-ext-diff", "--no-textconv", "HEAD", "--"],
        cwd=ROOT, env=env, stderr=subprocess.PIPE, timeout=20)
    names = subprocess.check_output(["git", "ls-files", "--others", "--exclude-standard", "-z"],
                                    cwd=ROOT, env=env, stderr=subprocess.PIPE, timeout=20)
    untracked = []
    for name in names.split(b"\0"):
        if not name:
            continue
        relative = os.fsdecode(name)
        path = ROOT / relative
        sha = hashlib.sha256(os.fsencode(os.readlink(path))).hexdigest() if path.is_symlink() else digest(path)
        untracked.append({"path": relative, "sha256": sha})
    return {"working_diff_sha256": hashlib.sha256(diff).hexdigest(), "untracked_files": untracked}


def native_app(root, env, commit, source_dirty, working_tree, pins):
    output = root / "app-out"
    execute(["make", "app", "APP_CHANNEL=candidate", f"APP_OUTPUT={output}"], env, timeout=600)
    manifest = json.loads((output / "package-manifest.json").read_text())
    source = manifest["source"]
    require(manifest["schema"] == "gul.app-package/v1" and manifest["channel"] == "candidate"
            and manifest["build_tags"] == ["release"] and source["commit"] == commit
            and source["dirty"] is source_dirty, "app manifest did not describe the candidate source")
    require(source["commit"] == execute(["git", "rev-parse", "HEAD"], env).strip()
            and working_tree == working_tree_identity(env)
            and all(source[key] == value for key, value in working_tree.items()),
            "app manifest HEAD, working diff or untracked file hashes differ from the candidate")
    app = output / "Gul Candidate.app/Contents/MacOS/gul"
    files = {file["path"]: file for file in manifest["files"]}
    expected = {"Gul Candidate.app/Contents/Info.plist", "Gul Candidate.app/Contents/MacOS/gul"}
    require(set(files) == expected, "candidate app manifest file set differed")
    for relative, file in files.items():
        require(digest(output / relative) == file["sha256"]
                and format((output / relative).stat().st_mode & 0o777, "04o") == file["mode"],
                "app file digest or mode disagrees with the package manifest")
    pins["app"] = {"content_sha256": digest(app), "package_manifest_sha256": digest(output / "package-manifest.json")}
    compiled = execute(go_args("version", "-m", str(app)), env)
    require(re.search(r"^\s*build\s+-tags=release\s*$", compiled, re.M), "candidate app is missing the release build tag")
    result = execute(go_args("test", "-v", "-race", "-count=1", "./internal/desktop"),
                     {**env, "GUL_RUN_NATIVE_WAILS_TEST": "1"}, timeout=300)
    require("--- PASS: TestNativeWailsHTTPS" in result
            and "pinned loopback HTTPS bootstrap rendered and native window closed" in result,
            "the native Wails render/close case did not run to completion")
    return app


def scripted_campaign(k1, codex, codex_sha, gul, demo, pins):
    isolated = Path(tempfile.mkdtemp(prefix="gul-init01-demo-scripted-", dir="/tmp")).resolve()
    process = Processes(isolated)
    try:
        prepare(isolated, k1)
        restore_dolgorae_stdio(isolated, codex, codex_sha)
        env = daemon_env(isolated)
        home = isolated / "home/.codex"
        # Codex can initialize its home even when invoked with --version.
        home.mkdir(mode=0o700)
        with responses_fixture() as (port, calls, marker, model):
            (home / "config.toml").write_text(f"""model = "{model}"
model_reasoning_effort = "low"
model_provider = "gul_init01_fixture"
cli_auth_credentials_store = "file"
[model_providers.gul_init01_fixture]
name = "Gul INIT-01 scripted Responses"
base_url = "http://127.0.0.1:{port}/v1"
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false
request_max_retries = 0
stream_max_retries = 0
[features]
plugins = false
shell_snapshot = false
""")
            version = execute([str(isolated / "bin/codex"), "--version"], env, cwd=isolated).strip()
            require(re.fullmatch(r"codex-cli [0-9]+\.[0-9]+\.[0-9]+(?:[-+][\w.-]+)?", version),
                    "unexpected pinned Codex version")
            pins["codex_scripted"] = {"version": version, "content_sha256": codex_sha}
            shipped_campaign(isolated, process, gul, demo, prompt=marker, response=marker, restart=False)
            require(len(calls) == 1 and not (home / "auth.json").exists(), "scripted Responses fixture did not observe exactly one accountless request")
    finally:
        try:
            process.close()
        finally:
            cleanup(isolated)
            shutil.rmtree(isolated)


def phase4(args, report):
    root = Path(tempfile.mkdtemp(prefix="gul-init01-demo-", dir="/tmp")).resolve()
    children = Processes(root)
    checks = report["checks"]

    def check(name, run):
        checks[name] = "fail"
        result = run()
        checks[name] = "pass"
        print(f"INIT-01 {name} pass", flush=True)
        return result

    try:
        env = private_go_env(root)
        commit = execute(["git", "rev-parse", "HEAD"], env).strip()
        report["git_head"] = commit
        source_dirty = bool(execute(["git", "status", "--porcelain"], env).strip())
        report["source_dirty"] = source_dirty
        if not args.allow_dirty:
            require(not source_dirty, "Phase 4 requires the clean candidate commit")
        working_tree = working_tree_identity(env)
        k1 = Path(args.dolgorae_bin).resolve(strict=True)
        prepare(root, k1)
        gul, demo = root / "gul-cli", root / "demo-host"
        execute(go_args("build", "-o", str(gul), "./cmd/gul"), env)
        execute(go_args("build", "-o", str(demo), "./test/acceptance/init01/cmd/demo-host"), env)
        pins = report["pins"]
        pins["server"] = {"gul_sha256": digest(gul), "demo_host_sha256": digest(demo)}

        def verify_restarted_dashboard(origin, session):
            with Browser(root, origin, 1440, 900, env, role="shipped restart") as view:
                view.js("""
                    await page.goto(fixtureOrigin + '/s/'+encodeURIComponent(input));
                    await page.locator('#read-timeline .read-answer').getByText('{"ok":true}',{exact:true}).first().waitFor();
                    return true;
                """, session, step="read preserved K1 session in dashboard")

        check("server.shipped-S1-S10-S11", lambda: shipped_campaign(
            root, children, gul, demo, verify_dashboard=lambda origin, session:
            check("dashboard.S10", lambda: verify_restarted_dashboard(origin, session))))
        check("server.scripted-responses", lambda: scripted_campaign(
            k1, Path(args.codex_bin), args.codex_sha256, gul, demo, pins))
        app = check("app.package-native", lambda: native_app(root, env, commit, source_dirty, working_tree, pins))

        approved_workspace(root, env)
        home = root / "d"
        home.mkdir(mode=0o700)
        socket = home / "k1.sock"
        daemon = children.start([root / "bin/dolgorae", "serve", "--home", home, "--socket", socket], daemon_env(root))
        verified_k1(root, home, socket, daemon.pid)
        port = browser_helpers.free_port()
        demo_proc = children.start([demo, "--root", root, "--port", str(port), "--k1-pid", str(daemon.pid)],
                                   daemon_env(root), pipe=True)
        control = Control(demo_proc)
        check("app.diagnose", lambda: require("Gul local HTTPS owner verified" in execute(
            [str(app), "diagnose", "--data-directory", str(root / "gul"), "--port", str(port)],
            daemon_env(root), cwd=root), "candidate diagnose did not verify the scratch owner"))
        with Browser(root, control.info["origin"], 1440, 900, env, control.info["desktop"], role="desktop") as desktop:
            revision = check("app.desktop-S1-S6", lambda: desktop_operations(desktop, control))
            ws, other = register(desktop, "Plain"), register(desktop, "Other")
            with Browser(root, control.info["origin"], 1440, 900, env, role="Mac-local web") as local:
                require(not local.rpc(SETTINGS, "Get").get("desktop"), "web browser acquired desktop authority")
                with Browser(root, control.info["remote"], 390, 844, env, role="remote web") as remote:
                    check("dashboard.navigation", lambda: (nav(local), nav(remote)))
                    check("web.remote-S1-S4-S5-S6-5.3", lambda: web_boundary(root, local, remote, desktop, control, ws, revision))
                    check("web.event-privacy", lambda: browser_event_privacy(remote, desktop, control))
                    check("dashboard.S1-S3-5.4", lambda: dashboard_health(desktop, remote, control, ws, other))
                    check("dashboard.S9", lambda: dashboard_anchors(root, desktop, control))
                    s8_details = report["details"].setdefault("dashboard.S8", {})
                    check("dashboard.S8", lambda: dashboard_fanin(desktop, control, ws, s8_details))
                    check("dashboard.S11-mobile-wrap", lambda: dashboard_context(root, desktop, remote, ws, other))
    finally:
        checks["cleanup"] = "fail"
        try:
            children.close()
        finally:
            cleanup(root)
            shutil.rmtree(root)
        checks["cleanup"] = "pass"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dolgorae-bin", default=os.getenv("GUL_INIT01_DOLGORAE_BIN"), help="pinned K1 release binary")
    parser.add_argument("--codex-bin", default=os.getenv("GUL_INIT01_CODEX_BIN"), help="pinned real Codex CLI for §5.1")
    parser.add_argument("--codex-sha256", default=os.getenv("GUL_INIT01_CODEX_SHA256"), help="approved Codex binary digest")
    parser.add_argument("--report-out", type=Path, required=True)
    parser.add_argument("--allow-dirty", action="store_true", help="allow an uncommitted candidate for pre-commit verification")
    args = parser.parse_args()
    if sys.platform != "darwin" or not args.dolgorae_bin or not args.codex_bin or not re.fullmatch(
            r"[0-9a-f]{64}", args.codex_sha256 or ""):
        parser.error("Phase 4 needs macOS and the approved Dolgorae and Codex inputs")
    args.report_out = args.report_out.resolve()
    for private in (Path.home() / ".dolgorae", Path.home() / "Library/Application Support/Gul"):
        private = private.resolve()
        if args.report_out == private or private in args.report_out.parents:
            parser.error("report destination must be outside real application state")
    report = {
        "schema": "gul.init01.phase4/v1",
        "details": {},
        "pins": {"k1": {"version": "0.2.0", "commit": K1_COMMIT, "content_sha256": K1_SHA},
                 "fake_codex_sha256": FAKE_SHA},
        "checks": dict.fromkeys((
            "server.shipped-S1-S10-S11", "server.scripted-responses", "app.package-native", "app.diagnose",
            "app.desktop-S1-S6", "web.remote-S1-S4-S5-S6-5.3", "web.event-privacy", "dashboard.navigation",
            "dashboard.S1-S3-5.4", "dashboard.S8", "dashboard.S9", "dashboard.S10", "dashboard.S11-mobile-wrap", "cleanup",
        ), "blocked"),
    }
    try:
        phase4(args, report)
    except Exception as error:
        report["outcome"] = "fail"
        report["failure_type"] = type(error).__name__
        report["failure_location"], report["failure"] = log_failure(error)
    else:
        report["outcome"] = "pass"
    finally:
        try:
            args.report_out.parent.mkdir(parents=True, exist_ok=True)
            atomic_json(args.report_out, report)
        except OSError as error:
            log_failure(error)
            report["outcome"] = "fail"
        print("INIT-01 phase 4", json.dumps({"outcome": report.get("outcome", "fail"),
                                           "checks": report["checks"]}, sort_keys=True), flush=True)
    return int(report["outcome"] != "pass")


if __name__ == "__main__":
    def interrupted(_signum, _frame):
        raise InterruptedError("Phase 4 interrupted")

    signal.signal(signal.SIGTERM, interrupted)
    signal.signal(signal.SIGINT, interrupted)
    sys.exit(main())
