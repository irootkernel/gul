"""Live Gul host, Chrome, and provider controls for the INIT-02 campaign."""

import base64
from contextlib import contextmanager
import http.client
import json
import os
import runpy
import secrets
import select
import shutil
import ssl
import subprocess
from urllib.parse import urlencode

from init02_evidence import HOST, ROOT, redacted, require
from init02_k2 import LOCAL, REMOTE, UnixHTTP, eventually

ATTACH = "https://127.0.0.1:24443"
VIEW = "/cockpit/library/view"
LIBRARY = "/cockpit/library/library"


def receive(process):
    require(select.select([process.stdout], [], [], 20)[0], "campaign control receipt timed out")
    line = process.stdout.readline()
    require(line, f"campaign control process exited ({process.poll()})")
    return json.loads(line)


def control(process, command):
    process.stdin.write(command + "\n")
    process.stdin.flush()
    return receive(process)


def view_path(row):
    return VIEW + "?" + urlencode({"document_id": row["document"], "version_id": row["version"], "page": row["file"]})


class TrailerResponse(http.client.HTTPResponse):
    trailers = None

    def _read_and_discard_trailer(self):
        self.trailers = http.client.parse_headers(self.fp)


class Gul:
    def __init__(self, runtime, attachment):
        self.runtime = runtime
        self.attachment = attachment
        self.password = secrets.token_urlsafe(27)
        certificate = ssl.DER_cert_to_PEM_cert(base64.b64decode(attachment["CertificateDER"]))
        self.context = ssl.create_default_context(cadata=certificate)
        self.desktop = attachment["DesktopCredential"]
        self.csrf = ""
        self.cookie = ""
        self.workspace = ""

    def request(self, path, body, *, headers=None, status=200, binary=False, remote=None):
        conn = http.client.HTTPSConnection("127.0.0.1", 24443, context=self.context, timeout=12)
        conn.response_class = TrailerResponse
        fields = {"Origin": ATTACH, "Content-Type": "application/json", "Connect-Protocol-Version": "1",
                  "X-Gul-Request": "1", "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
                  "X-Gul-Desktop": self.desktop}
        if self.cookie:
            fields.update({"X-Gul-CSRF": self.csrf, "Cookie": self.cookie})
        if remote is not None:
            fields.pop("X-Gul-Desktop")
            fields.update({"Host": f"{HOST}:24443", "Origin": REMOTE, "Cookie": remote["cookie"], "X-Gul-CSRF": remote["csrf"]})
        fields.update(headers or {})
        try:
            conn.request("POST", path, json.dumps(body), fields)
            reply = conn.getresponse()
            raw = reply.read(16 * 1024 * 1024 + 1)
            require(len(raw) <= 16 * 1024 * 1024, "Gul response exceeded the campaign byte bound")
            wanted = (status,) if isinstance(status, int) else status
            error = ""
            if reply.status not in wanted and reply.getheader("Content-Type", "").startswith("application/json"):
                try:
                    value = json.loads(raw)
                    error = value.get("code", value.get("error", {}).get("code", ""))
                except (ValueError, AttributeError):
                    pass
            require(reply.status in wanted, f"Gul {path}: HTTP {reply.status} {error}")
            reply.headers.trailers = reply.trailers
            return (raw if binary else json.loads(raw or b"{}")), reply.headers
        finally:
            conn.close()

    def rpc(self, service, method, body=None, **kwargs):
        return self.request(f"/gul.v2.{service}/{method}", body or {}, **kwargs)[0]

    def setup(self):
        password = {"password": base64.b64encode(self.password.encode()).decode()}
        self.rpc("AuthService", "FirstRunSetup", password, headers={"X-Gul-Setup": self.attachment["SetupCredential"]})
        login, headers = self.request("/gul.v2.AuthService/Login", password)
        self.cookie = headers["Set-Cookie"].split(";", 1)[0]
        self.csrf = login["session"]["csrfToken"]
        roots = self.rpc("WorkspaceService", "ListRoots")["roots"]
        require(len(roots) == 1, "scratch Workspace root did not register")
        self.workspace = self.rpc("WorkspaceService", "Register",
                                  {"rootId": roots[0]["rootId"], "relativePath": "library"})["workspace"]["workspaceId"]
        current = self.rpc("SettingsService", "Get")
        result = self.rpc("SettingsService", "CompleteSetup", {"expectedRevision": current["revision"]})
        require(result["setupComplete"], "isolated Gul setup did not complete")
        return result

    def library(self, path):
        result = self.rpc("Library", "Console", {"method": "GET", "path": "/api/v1" + path, "workspace": ""})
        return result["data"]

    def settings(self):
        return self.rpc("SettingsService", "Get")

    def update(self, **changes):
        return self.rpc("SettingsService", "Update", {"expectedRevision": self.settings()["revision"], **changes})

    def desktop_grant(self):
        response = self.rpc("Library", "Grant", {"workspace": ""})
        require(response["origin"] == LOCAL, "Gul issued a grant for the wrong Library origin")
        return response["grant"]


class Chrome:
    def __init__(self, runtime, suffix, *, mobile=True):
        self.runtime = runtime
        self.mobile = mobile
        self.root = runtime.track.root / f"chrome-{suffix}"
        self.root.mkdir(mode=0o700)
        helper = runpy.run_path(str(ROOT / "frontend/browser/verify-v2-acceptance.py"))
        self.unpack = helper["unpack"]
        ports = [24443] + ([24444] if runtime.track.name == "B" else [])
        pins = ",".join(helper["certificate_spki_pin"](port) for port in ports)
        self.session = "e21"
        self.config = self.root / "chrome.json"
        self.config.write_text(json.dumps({"browser": {
            "browserName": "chromium", "isolated": False, "userDataDir": str(self.root / "profile"),
            "contextOptions": {"serviceWorkers": "allow", "acceptDownloads": True},
            "launchOptions": {"channel": "chrome", "headless": os.environ.get("GUL_TEST_HEADED") != "1", "args": [
                f"--ignore-certificate-errors-spki-list={pins}", "--no-proxy-server",
                f"--host-resolver-rules=MAP {HOST} 127.0.0.1, EXCLUDE 127.0.0.1, MAP * ~NOTFOUND",
                "--disable-background-networking", "--disable-sync",
            ]},
        }}))
        self.cli = shutil.which("playwright-cli")
        require(self.cli, "playwright-cli is required")
        self.env = {**runtime.track.env, "PATH": os.environ["PATH"], "TMPDIR": str(self.root),
                    "PLAYWRIGHT_DAEMON_SOCKETS_DIR": str(self.root / "s"),
                    "PLAYWRIGHT_DAEMON_SESSION_DIR": str(self.root / "d")}
        self.opened = False

    def command(self, *args):
        result = subprocess.run([self.cli, "--config", self.config, f"-s={self.session}", *args],
                                cwd=self.root, env=self.env, capture_output=True, text=True, timeout=50)
        if result.returncode != 0 or "### Error" in result.stdout:
            text = result.stdout.partition("### Error\n")[2] or result.stderr
            detail = text.strip().splitlines()[0][:140] if text.strip() else ""
            try:
                redacted(detail)
            except ValueError:
                detail = "private browser diagnostic"
            raise ValueError(f"Chrome {args[0]} failed (exit {result.returncode})" + (f": {detail}" if detail else ""))
        return result.stdout

    def run(self, step, code, input=None):
        try:
            result = self.command("run-code", f"""async page=>{{
              page.setDefaultTimeout(12000); const input={json.dumps(input)};
              const ready=()=>page.locator('[data-library-ready]').waitFor();
              const button=name=>page.getByRole('button',{{name,exact:true}});
              const open=()=>button('문서 열기');
              const frame=()=>page.frameLocator('iframe.library-viewer-frame');
              {code}
            }}""")
            return self.unpack(result)
        except ValueError as error:
            raise ValueError(f"Chrome failed at {step}: {error}") from error
        except (IndexError, subprocess.SubprocessError) as error:
            raise ValueError(f"Chrome failed at {step}") from error

    def __enter__(self):
        try:
            self.opened = True
            self.command("open", "about:blank")
            self.run("Chrome version and viewport", """
                if (input) await page.setViewportSize({width:390,height:844});
                if (!page.context().browser()?.version().startsWith('158.')) {
                  if (!await page.evaluate(()=>navigator.userAgent.includes('Chrome/158.'))) throw Error('Chrome pin');
                }
                return true;
            """, self.mobile)
        except BaseException:
            self.__exit__(*__import__("sys").exc_info())
            raise
        return self

    def __exit__(self, *_):
        if self.opened:
            self.command("close")

    def login(self, gul):
        self.gul_password = gul.password
        self.run("Tailnet login", """
            await page.goto(input.origin+'/settings');
            await page.locator('#login-password').fill(input.password);
            await button('Gul에 로그인').click();
            await button('Gul에 로그인').waitFor({state:'hidden'});
            if (!await page.evaluate(()=>isSecureContext && innerWidth===390 && innerHeight===844)) throw Error('not mobile HTTPS');
            await page.evaluate(async()=>{await navigator.serviceWorker.ready; return true});
            if (!await page.evaluate(()=>!!navigator.serviceWorker.controller)) await page.reload();
            await page.waitForFunction(()=>!!navigator.serviceWorker.controller);
            return true;
        """, {"origin": REMOTE, "password": gul.password})

    def workspaces(self):
        self.run("Workspace overview", """
            await page.goto(input+'/workspaces');
            if (page.url()!==input+'/workspaces') throw Error('workspace navigation');
            await page.getByRole('heading',{name:'워크스페이스 파일 & Diff',exact:true}).waitFor();
            return true;
        """, REMOTE)

    def remote_catalog(self):
        return self.run("remote catalog", """
            await page.goto(input);
            await page.getByTestId('library-document').first().waitFor();
            return true;
        """, REMOTE + LIBRARY)

    def configure_local_grant(self, gul):
        self.run("native grant pattern", """
            await page.route(input.origin+'/**',async route=>{
              const request=route.request();
              if (request.isNavigationRequest() && request.frame()===page.mainFrame()) {
                await route.continue({headers:{...request.headers(),'x-gul-library-grant':input.grant}});
              } else await route.continue();
            });
            await page.addInitScript(({origin,grant})=>{
              if (location.origin===origin && top===self && location.pathname==='/cockpit/library/view')
                Object.defineProperty(window,'__GUL_LIBRARY_BOOTSTRAP__',{value:grant,configurable:true});
            },input);
            return true;
        """, {"origin": LOCAL, "grant": gul.desktop_grant()})

    def session_values(self):
        return self.run("authenticated Tailnet material", """
            const session = (await page.context().cookies(input)).find(c=>c.name==='__Host-gul-session');
            const csrf=await page.evaluate(()=>fetch('/gul.v2.AuthService/GetSession',{method:'POST',
              headers:{'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1'},body:'{}'})
              .then(r=>r.json()).then(r=>r.session.csrfToken));
            if(!session?.value||!csrf)throw Error('Tailnet session unavailable');
            return {cookie:session.name+'='+session.value,csrf};
        """, REMOTE)


class Runtime:
    def __init__(self, track, companion, checked):
        self.track = track
        self.companion = companion
        self.checked = checked
        self.name = 0
        self.proxy = None
        self.retired_proxies = []
        self.binary = companion

    def argv(self, role, mode="disabled"):
        return [self.companion, "--root", self.track.root, "--role", role, "--track", self.track.name,
                "--dolgorae-mode", mode]

    def start(self, role, mode="disabled", env=None):
        self.name += 1
        process = self.track.start(self.argv(role, mode), f"{role}-{self.name}", pipe=True, env=env, protected=True)
        receive(process)
        return process

    def start_proxy(self):
        self.proxy = self.start("uds")

    def counts(self):
        return control(self.proxy, "counts")

    def withdraw(self):
        self.retired_proxies.append(self.counts())
        self.stop(self.proxy)
        self.proxy = None

    def stop(self, process):
        process.stdin.write("stop\n")
        process.stdin.flush()
        require(process.wait(timeout=12) == 0, "campaign component did not stop cleanly")
        self.track.stop(process)

    def certificate(self, filename):
        role = {self.track.root / "gul/localhost.pem": "cert", self.track.root / "renderer.pem": "renderer-cert"}[filename]
        self.checked(self.argv(role), cwd=self.track.root, env=self.track.env)

    def attachment(self):
        output = self.checked(self.argv("attach"), cwd=self.track.root, env=self.track.env)
        return json.loads(output)

    @contextmanager
    def gul(self, mode="disabled", candidate=None, edit_initial=None):
        root = self.track.root
        data = root / "gul"
        if data.exists():
            self.name += 1
            data.rename(root / f"gul-prior-{self.name}")
        data.mkdir(mode=0o700)
        self.certificate(data / "localhost.pem")
        if edit_initial is not None:
            self.checked(self.argv("seed", mode), cwd=root, env=self.track.env)
            config = data / "config.json"
            record = json.loads(config.read_text())
            edit_initial(record)
            config.write_text(json.dumps(record))
        env = dict(self.track.env)
        counter = root / f"spawn-{mode}"
        if mode in ("disabled", "manual"):
            canary = root / "canary"
            canary.mkdir(mode=0o700, exist_ok=True)
            shim = canary / "dolgorae"
            shim.write_text(f'#!/bin/sh\nprintf "spawned\\n" >> "{counter}"\nexit 97\n')
            shim.chmod(0o700)
            env["PATH"] = str(canary) + os.pathsep + env["PATH"]
        else:
            require(not shutil.which("dolgorae", path=env["PATH"]), "Dolgorae unexpectedly exists on the restricted PATH")
        if candidate is not None:
            self.checked(self.argv("seed", mode), cwd=root, env=env)
            self.name += 1
            # The manual and absent cases intentionally omit the socket flag.
            process = self.track.start([candidate, "serve", "--data-directory", data,
                                        "--provider-home", root / "dolgorae-home",
                                        "--port", "24443", "--library-port", "17425"],
                                       f"candidate-{self.name}", env=env, protected=True)
            stop = self.track.stop
            self.binary = candidate
        else:
            process = self.start("host", mode, env=env)
            stop = self.stop
            self.binary = self.companion
        try:
            def attach():
                require(process.poll() is None, f"Gul owner stopped during startup ({process.returncode})")
                try:
                    return self.attachment()
                except ValueError:
                    return False
            owner = Gul(self, eventually(attach, "Gul owner did not verify"))
            yield owner, process
        finally:
            stop(process)
            require(not counter.exists(), f"Dolgorae spawn canary invoked in {mode}")

    def provider(self, binary):
        home = self.track.root / "dolgorae-home"
        socket = home / "run/dolgorae.sock"
        process = self.track.start([binary, "serve", "--home", home, "--socket", socket, "--json"],
                                   "dolgorae-serve", protected=True)

        def health():
            require(process.poll() is None, f"owned Dolgorae exited ({process.returncode})")
            if not socket.is_socket():
                return False
            conn = UnixHTTP(socket)
            try:
                conn.request("GET", "/v2/health")
                reply = conn.getresponse()
                data = json.loads(reply.read())
            except OSError:
                return False
            finally:
                conn.close()
            require(reply.status == 200 and data["api_version"] == "v2" and data["pid"] == process.pid,
                    "direct v2 health did not identify the campaign daemon")
            return data["pid"]
        first = eventually(health, "owned Dolgorae did not become healthy")
        return process, first, health
