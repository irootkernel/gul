#!/usr/bin/env python3
"""Exercise the checked Library shell against Gul and two real fixture origins."""
import argparse
import base64
import http.client
import json
import os
import pathlib
import re
import runpy
import signal
import ssl
import subprocess
import sys
import time
from urllib.parse import urlencode, urlsplit

ROOT = pathlib.Path(__file__).resolve().parents[2]
sys.dont_write_bytecode = True
if str(ROOT / "frontend/browser") not in sys.path:
    sys.path.insert(0, str(ROOT / "frontend/browser"))
from harness_artifacts import failure_artifacts
helpers = runpy.run_path(str(ROOT / "frontend/browser/verify-v2-acceptance.py"))
DOCUMENT = "10000000-0000-0000-0000-000000000001"
VERSION = "10000000-0000-0000-0000-000000000002"
UNMAPPED = "10000000-0000-0000-0000-000000000008"
MAPPED = "10000000-0000-0000-0000-000000000012"
DRAFT = "10000000-0000-0000-0000-000000000021"
DRAFT_REJECT = "10000000-0000-0000-0000-000000000014"
VIEW = "/cockpit/library/view?" + urlencode({"document_id": DOCUMENT, "version_id": VERSION, "page": "index.html"})
READER = "/reader?" + urlencode({"document_id": DOCUMENT, "version_id": VERSION})


def desktop_grant(root, port, info, workspace="", register=False):
    tls = ssl.create_default_context(cafile=str(root / "gul/localhost.pem"))
    conn = http.client.HTTPSConnection("127.0.0.1", port, context=tls, timeout=5)
    headers = {"Origin": info["origin"], "Content-Type": "application/json", "X-Gul-Request": "1",
               "Connect-Protocol-Version": "1", "Sec-Fetch-Site": "same-origin",
               "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty", "X-Gul-Desktop": info["desktop"]}
    try:
        payload = {"password": base64.b64encode(info["password"].encode()).decode()}
        conn.request("POST", "/gul.v2.AuthService/Login", json.dumps(payload), headers)
        response = conn.getresponse()
        login = json.loads(response.read())
        assert response.status == 200, "fixture desktop login failed"
        headers["Cookie"] = response.getheader("Set-Cookie").split(";", 1)[0]
        headers["X-Gul-CSRF"] = login["session"]["csrfToken"]
        if register:
            def workspace_call(method, body):
                conn.request("POST", "/gul.v2.WorkspaceService/" + method, json.dumps(body), headers)
                response = conn.getresponse()
                data = json.loads(response.read())
                assert response.status == 200, f"fixture workspace {method}: {response.status} {data.get('code')} {data.get('message')}"
                return data
            roots = workspace_call("ListRoots", {})["roots"]
            return workspace_call("Register", {"rootId": roots[0]["rootId"], "relativePath": "library"})["workspace"]["workspaceId"]
        conn.request("POST", "/gul.v2.Library/Grant", json.dumps({"workspace": workspace}), headers)
        response = conn.getresponse()
        issued = json.loads(response.read())
        assert response.status == 200 and issued["origin"] == info["library"], "fixture grant denied"
        return issued["grant"]
    finally:
        conn.close()


def resolve_fixture_host(root: pathlib.Path) -> pathlib.Path:
    """Reuse pre-built fixture-host binary from GUL_E2E_BIN_DIR when available."""
    bin_dir = os.environ.get("GUL_E2E_BIN_DIR", "").strip()
    if bin_dir:
        candidate = pathlib.Path(bin_dir) / "fixture-host"
        if candidate.is_file() and os.access(candidate, os.X_OK):
            return candidate
    binary = root / "fixture-host"
    subprocess.run(["bash", "scripts/with-test-go.sh", "go", "build", "-o", str(binary),
                    "./test/acceptance/library/cmd/fixture-host"], cwd=ROOT, check=True)
    return binary


def campaign(root, process, info, port, mode="all"):
    run_routine = mode in ("routine", "all")
    run_deploy = mode in ("deploy", "all")
    pins = ",".join(helpers["certificate_spki_pin"](p) for p in [port] + info["render_ports"])
    config = root / "playwright.json"
    session = f"gl{port}"
    private_values = set()
    config.write_text(json.dumps({"browser": {
        "browserName": "chromium", "isolated": False, "userDataDir": str(root / "browser"),
        "contextOptions": {"serviceWorkers": "allow", "acceptDownloads": True},
        "launchOptions": {"channel": "chrome", "headless": os.environ.get("GUL_TEST_HEADED") != "1", "args": [
            f"--ignore-certificate-errors-spki-list={pins}", "--no-proxy-server",
            f"--host-resolver-rules=MAP {info['tailnet_name']} 127.0.0.1, EXCLUDE 127.0.0.1, MAP * ~NOTFOUND",
            "--disable-background-networking", "--disable-sync",
        ]},
    }}))

    def redact(message):
        for value in private_values:
            message = message.replace(value, "[redacted]")
        return re.sub(r'(?i)(\b(?:secret|(?:x-gul-library-)?grant)["\']?\s*[:=]\s*["\']?)[A-Za-z0-9_.~%+-]{16,}',
                      r'\1[redacted]', message)

    def cli(*args):
        result = subprocess.run(
            ["playwright-cli", "--config", str(config), f"-s={session}", *args],
            cwd=config.parent, env={**os.environ, "TMPDIR": str(config.parent)},
            capture_output=True, text=True, timeout=45,
        )
        if result.returncode or "### Error" in result.stdout or (args[0] != "close" and result.stdout.strip() == "Session closed"):
            raise AssertionError(redact(result.stdout + result.stderr))
        return result.stdout

    def run(code, data=None):
        source = ("async page => { page.setDefaultTimeout(15000);\n"
                  f"const input = {json.dumps(data)};\n"
                  "const reopen = () => page.getByRole('button', {name:'뷰어 다시 열기', exact:true});\n"
                  "const frame = () => page.frameLocator('iframe.library-viewer-frame');\n"
                  "const ready = () => page.locator('[data-library-ready]').waitFor();\n"
                  "const originOf = url => url.match(/^https?:[/][/][^/?#]+/)?.[0] ?? '';\n"
                  + code + "\n}")
        step = code.strip().splitlines()[0]
        try:
            output = cli("run-code", source)
        except (AssertionError, subprocess.TimeoutExpired) as error:
            detail = str(error) if isinstance(error, AssertionError) else "playwright-cli timed out after 45 seconds"
            raise AssertionError(f"Library browser assertion failed: {step}\n{redact(detail)}") from None
        try:
            return helpers["unpack"](output)
        except (IndexError, ValueError) as error:
            raise AssertionError(f"Invalid Playwright output: {step}\n{redact(output)}") from error

    def control(action="counts"):
        process.stdin.write(action + "\n")
        process.stdin.flush()
        return helpers["receive"](process)

    def closed(previous, count=1):
        deadline = time.monotonic() + 6
        while time.monotonic() < deadline:
            if control()["Closes"] >= previous + count:
                return
            time.sleep(0.1)
        raise AssertionError("producer did not acknowledge Close")

    def open_ready(url=None):
        if url is not None:
            return run("""
                const opened = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Open') && r.status() === 201);
                const watch = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Watch') && r.status() === 200);
                await page.goto(input);
                await watch; await ready();
                return (await (await opened).json()).session_id;
            """, url)
        return run("""
            const opened = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Open') && r.status() === 201);
            const watch = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Watch') && r.status() === 200);
            await reopen().click(); await watch; await ready();
            return (await (await opened).json()).session_id;
        """)

    def verify_tailnet_admission():
        credentials = run("""
            await page.goto(input + '/settings');
            const cookies = await page.context().cookies(input);
            const response = await page.evaluate(() => fetch('/gul.v2.AuthService/GetSession',{method:'POST',
              headers:{'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'},body:'{}'}).then(r=>r.json()));
            const token = cookies.find(c=>c.name==='__Host-gul-session')?.value;
            if (!token || !response.session?.csrfToken) throw Error('fixture session missing');
            return [token,response.session.csrfToken];
        """, info["tailnet"])
        private_values.update(credentials)
        origin = info["tailnet"]
        headers = {"Host": origin.removeprefix("https://"), "Origin": origin, "Content-Type": "application/json",
                   "X-Gul-Request": "1", "X-Gul-CSRF": credentials[1], "Cookie": "__Host-gul-session="+credentials[0],
                   "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"}
        render = {"version_id": VERSION, "workspace": "", "session_id": VERSION}
        reader = {"version_id": VERSION, "workspace": "", "document_id": DOCUMENT, "page": "index.html"}
        calls = {"/gul.v2.Library/"+op: render for op in ["Renew", "Close", "Watch"]}
        calls.update({
            "/gul.v2.Library/ReadBootstrap": reader,
            "/gul.v2.Library/Open": {**reader, "content_origins_key": "0"*64},
            "/gul.v2.Library/ReadPagePosition": {**render, **reader},
            "/gul.v2.Library/SavePagePosition": {**render, **reader, "key": VERSION, "if_none_match": "*",
                                                  "position": {"scroll_x": 0, "scroll_y": 25}},
            "/gul.v2.Cockpit/Download": {"tool": "haeryong", "operation": "library-file",
                                         "arguments": {"params": {"id": UNMAPPED}, "query": {"path": "notes/unmapped.txt"}}},
        })
        start = control()["Business"]
        tls = ssl._create_unverified_context()
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=tls, timeout=5)
        try:
            for endpoint, body in calls.items():
                for field, value in [
                    ("Origin", None), ("Origin", info["render_origins"][0][1]),
                    ("Sec-Fetch-Site", None), ("Sec-Fetch-Site", "same-site"),
                    ("Sec-Fetch-Mode", None), ("Sec-Fetch-Mode", "navigate"),
                    ("Sec-Fetch-Dest", None), ("Sec-Fetch-Dest", "iframe"),
                    ("Sec-Fetch-User", "?1"), ("X-Gul-Request", None),
                    ("X-Gul-CSRF", "wrong"), ("X-Gul-CSRF", None), ("Cookie", None),
                ]:
                    modified = dict(headers)
                    if value is None:
                        modified.pop(field, None)
                    else:
                        modified[field] = value
                    conn.request("POST", endpoint, json.dumps(body), modified)
                    denial = conn.getresponse()
                    denial.read()
                    if denial.status not in (401, 403):
                        raise AssertionError(f"{endpoint} accepted changed {field}: HTTP {denial.status}")
                payload = json.dumps(body).encode()
                for field in ("Origin", "X-Gul-Request", "X-Gul-CSRF", "Cookie",
                              "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest"):
                    conn.putrequest("POST", endpoint, skip_host=True, skip_accept_encoding=True)
                    for name, value in headers.items():
                        conn.putheader(name, value)
                    conn.putheader(field, headers[field])
                    conn.putheader("Content-Length", str(len(payload)))
                    conn.endheaders(payload)
                    denial = conn.getresponse()
                    denial.read()
                    assert denial.status in (401, 403), f"{endpoint} accepted duplicate {field}: HTTP {denial.status}"
            for operation, arguments in {
                "lifecycle-plan-create": {"params": {"id": DOCUMENT}, "body": {"action": "trash"}},
                "delete-annotations-id": {"params": {"id": DOCUMENT}, "body": {}},
                "configuration-plan-create": {"body": {"expected_config_revision": 1}},
                "post-uploads": {"body": {}},
            }.items():
                # Invoke shares the two-per-second mutation budget.
                time.sleep(0.55)
                body = {"tool": "haeryong", "operation": operation, "key": VERSION, "arguments": arguments}
                conn.request("POST", "/gul.v2.Cockpit/Invoke", json.dumps(body), headers)
                denial = conn.getresponse()
                denial.read()
                assert denial.status in (403, 404), f"Tailnet {operation} returned HTTP {denial.status}"
        finally:
            conn.close()
        assert control()["Business"] == start, "rejected Tailnet requests dispatched to K2"
        return headers

    def verify_local_save_denial():
        start = control()["Business"]
        local = urlsplit(info["library"])
        conn = http.client.HTTPConnection(local.hostname, local.port, timeout=5)
        try:
            conn.request("GET", "/_gul/library-save/" + "0"*32, headers={
                "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document",
            })
            denial = conn.getresponse()
            denial.read()
            assert denial.status == 404, f"local synthetic save returned HTTP {denial.status}"
        finally:
            conn.close()
        assert control()["Business"] == start, "local synthetic save reached K2"

    def verify_frame_boundary(grant, tailnet=False):
        opens = control()["Opens"]
        run("""
            const actual = await page.locator('iframe.library-viewer-frame').getAttribute('sandbox');
            if (actual !== input.sandbox) throw Error('sandbox differs');
            const credentials = [input.grant];
            if (input.tailnet) {
              const cookies = await page.context().cookies(page.url());
              const session = cookies.find(cookie => cookie.name === '__Host-gul-session' && cookie.httpOnly);
              const csrf = await page.evaluate(async () => {
                const response = await fetch('/gul.v2.AuthService/GetSession', {method:'POST',
                  headers:{'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'},body:'{}'});
                return (await response.json()).session?.csrfToken;
              });
              if (!session?.value || !csrf) throw Error('Tailnet boundary probe needs an authenticated browser');
              credentials.push(session.value, csrf);
            }
            const observed = await frame().locator('body').evaluate(() => {
              let parentDenied = false;
              try { void parent.document.body; } catch { parentDenied = true; }
              let cookiesDenied = false, localDenied = false, sessionDenied = false;
              let cookieVal = '';
              try { cookieVal = document.cookie; } catch { cookiesDenied = true; }
              try { void localStorage.length; } catch { localDenied = true; }
              try { void sessionStorage.length; } catch { sessionDenied = true; }
              return {parentDenied, opaque: window.origin === 'null', cookiesDenied, localDenied, sessionDenied,
                url:location.href, html:document.documentElement.outerHTML, cookieVal,
                messages:window.fixture.messages, bootstrap:window.__GUL_LIBRARY_BOOTSTRAP__ ?? null,
                bridge:Boolean(window.webkit?.messageHandlers)};
            });
            const values = JSON.stringify(observed).toLowerCase();
            const exposed = [...credentials, '__Host-gul-session', 'X-Gul-CSRF', 'X-Gul-Library-Grant']
              .some(value => values.includes(value.toLowerCase()));
            if (!observed.parentDenied || !observed.opaque || !observed.cookiesDenied || !observed.localDenied || !observed.sessionDenied ||
                observed.bootstrap !== null || observed.bridge || exposed ||
                await page.locator('form input[name=secret]').count()) throw Error('isolated renderer probe failed: ' + JSON.stringify(observed));

            // A nested form navigation exposes the HTTP status to Playwright
            // without relying on a fetch rejection or an opaque response.
            const endpoint = originOf(page.url()) + '/gul.v2.Library/Open';
            const [denial] = await Promise.all([
              page.waitForResponse(r => r.url() === endpoint && r.request().method() === 'POST'),
              frame().locator('body').evaluate((body, url) => {
                const probe = document.createElement('div');
                probe.id = 'gul-api-denial';
                probe.hidden = true;
                const target = document.createElement('iframe');
                target.name = probe.id;
                const form = document.createElement('form');
                form.method = 'POST';
                form.action = url;
                form.target = target.name;
                probe.append(target, form);
                body.append(probe);
                form.submit();
              }, endpoint),
            ]);
            const reqOrigin = (await denial.request().allHeaders()).origin;
            if ((reqOrigin !== 'null' && reqOrigin !== originOf(observed.url)) ||
                ![400, 403].includes(denial.status())) throw Error('Gul API did not reject the renderer POST: ' + denial.status() + ' origin=' + reqOrigin);
            await frame().locator('#gul-api-denial').evaluate(probe => probe.remove());
            return true;
        """, {"grant": grant, "tailnet": tailnet, "sandbox": "allow-scripts allow-forms allow-popups"})
        assert control()["Opens"] == opens, "renderer API probe reached producer Open"

    try:
        cli("open", info["origin"])
        cli("resize", "1100", "760")
        install_library_audit(run, info, private_values)
        private_values.add(info["desktop"])
        workspace = desktop_grant(root, port, info, register=True)
        run("""
            await page.addInitScript(({origin, desktop}) => {
              if (location.origin !== origin) return;
              Object.defineProperty(window, '__GUL_NATIVE_BOOTSTRAP__', {value:{desktopCredential:desktop}, configurable:true});
              window.webkit = {messageHandlers:{gulLibraryOpen:{postMessage: value => { window.fixtureLibraryOpen = value; }}}};
            }, input);
            await page.goto(input.origin + '/settings');
            await page.locator('#login-password').fill(input.password);
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).click();
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).waitFor({state:'hidden'});
            return true;
        """, {"origin": info["origin"], "desktop": info["desktop"], "password": info["password"]})
        scoped_view = VIEW + "&workspace=" + workspace
        base = "/cockpit/library/w/" + workspace
        grant = desktop_grant(root, port, info, workspace)
        private_values.add(grant)
        if run_routine:
            run("""
            await page.goto(input.origin + input.base);
            await page.getByRole('heading', {name:'라이브러리', exact:true}).waitFor();
            await page.goto(input.origin + input.base + '/projects');
            await page.getByText('Fixture project',{exact:true}).first().waitFor();
            await page.goto(input.origin + input.base + '/library?q=fixture-legacy-private');
            const row = page.getByTestId('library-document').first();
            await row.getByText('Fixture <b>Library</b>', {exact:true}).waitFor();
            if (await row.locator('b').count() || page.url().includes('fixture-legacy-private')) throw Error('unsafe Library entry');
            await row.getByRole('link',{name:'버전 보기',exact:true}).click();
            await page.waitForURL(u=>u.pathname.endsWith('/versions'));
            await page.goto(input.origin + input.base + input.reader);
            await page.getByRole('button',{name:'메모',exact:true}).click();
            await page.getByText('<strong>fixture note</strong>', {exact:true}).waitFor();
            const link = page.getByRole('link', {name:'Gul 뷰어에서 열기', exact:true});
            await link.waitFor();
            await link.click();
            await page.waitForFunction(() => Boolean(window.fixtureLibraryOpen));
            const handed = await page.evaluate(({path, library}) => {
              const opened = window.fixtureLibraryOpen;
              return opened.path === path && opened.origin === library && /^[A-Za-z0-9_-]{43}$/.test(opened.grant);
            }, input);
            if (!handed) throw Error('wrong scoped native Library handoff');
            return true;
        """, {"origin": info["origin"], "base": base, "reader": READER,
              "path": scoped_view.replace("&page=index.html", ""), "library": info["library"]})
            assert control()["Opens"] == 0, "desktop console pre-opened the renderer"
            run("""
            const context = page.context();
            await context.route(input.origin + '/cockpit/library/**', async route => {
              let headers;
              try {
                const request = route.request();
                const url = request.url().split(/[?#]/, 1)[0];
                if (request.resourceType() === 'document' && request.frame().parentFrame() === null &&
                    (url === input.origin + '/cockpit/library/view' || url.startsWith(input.origin + '/cockpit/library/route/'))) {
                  headers = {...request.headers(), 'x-gul-library-grant':input.grant};
                }
              } catch {
                await route.continue();
                return;
              }
              await route.continue(headers && {headers});
            });
            await context.addInitScript(({origin, grant}) => {
              if (window === window.top && location.origin === origin && location.pathname === '/cockpit/library/view') {
                Object.defineProperty(window, '__GUL_LIBRARY_BOOTSTRAP__', {value: grant, configurable:true});
              }
            }, input);
            const r = await page.goto(input.origin + input.cold);
            const csp = r.headers()['content-security-policy'];
            if (r.headers()['cache-control'] !== 'no-store' || !csp.includes("frame-src 'self'")) throw Error('wrong desktop CSP: ' + csp);
            await page.getByRole('alert').waitFor();
            if (await page.locator('iframe.library-viewer-frame').count()) throw Error('cold local Open offered');
            if(await page.evaluate(async()=>{
              await window.inspectLibraryStorage(); return window.consoleAudit.failures;
            })) throw Error('unexpected initial loopback storage');
            return true;
        """, {"origin": info["library"], "grant": grant, "cold": scoped_view.replace(VERSION, MAPPED)})
            assert control()["Opens"] == 0, "cold local version changed a producer reservation"
            original_session = open_ready(info["library"] + scoped_view)
            scroll_before = control()["ScrollWrites"]
            run("""
            const body = frame().locator('body');
            await body.evaluate(() => new Promise(resolve => {
              const done = () => window.fixture.messages.some(m=>m.type==='reader.position.request');
              const tick = () => done() ? resolve() : requestAnimationFrame(tick); tick();
            }));
            // The leading capture only establishes the baseline.
            await page.waitForTimeout(200);
            await page.route('**/gul.v2.Library/SavePagePosition', async route => {
              const response = await route.fetch();
              if (response.ok()) await route.abort('failed');
              else await route.fulfill({response});
            },{times:1});
            await body.evaluate(() => scrollTo(0,320));
            const saved = await page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/SavePagePosition') && r.ok());
            if ((await saved.json()).value.position.scroll_y !== 320) throw Error('scroll correlation or retry mismatch');
            return true;
        """)
            assert control()["ScrollWrites"] == scroll_before + 1, "initial scroll or lost receipt repeated the CAS"
            verify_frame_boundary(grant)
            run("""
            await page.bringToFront();
            await frame().locator('#context').click();
            await page.getByRole('button',{name:'선택 영역으로 이동'}).waitFor();
            await page.getByRole('button',{name:'선택 영역으로 이동'}).click();
            await frame().locator('#region').evaluate(el => new Promise((resolve, reject) => {
              const deadline = performance.now() + 5000;
              const check = () => {
                if (el.ownerDocument.activeElement === el) resolve(true);
                else if (performance.now() > deadline) reject(Error('region did not receive activeElement focus'));
                else setTimeout(check, 25);
              };
              check();
            }));
            return true;
        """)
            assert control()["Proofs"] >= 2, "desktop viewer skipped context freshness checks"
            previous = control()["Closes"]
            run("""
            const template = await frame().locator('body').evaluate(() =>
              window.fixture.messages.find(row => row.type==='reader.logical_route')?.payload.template);
            const logicalPrefix = input.library + '/cockpit/library/route/w/' + input.workspace + '/';
            if (!template?.startsWith(logicalPrefix)) throw Error('renderer logical template lost workspace');
            const forged = template.replace('/w/'+input.workspace+'/', '/w/wrong-workspace/') + '?page=index.html';
            const refusal = await page.context().request.get(forged,{
              headers:{'X-Gul-Library-Grant':input.grant},maxRedirects:0});
            if (refusal.status() !== 404 || refusal.headers().location) throw Error('forged workspace redirected');
            // Construct a valid logical return URL for the 303 route redirect checks
            // (#blank uses Channel v3 reader.open_tab, exercised in the popup check below).
            const logicalReturn = template + '?page=second.html&page_query=' + encodeURIComponent('from=blank') + '&page_fragment=popup';
            if (!logicalReturn?.startsWith(template+'?')) throw Error('wrong renderer logical return');
            const invalid = await page.context().request.get(template+'?page=index.html&page_query=from%3Dblank%26extra%3Dprivate',{
              headers:{'X-Gul-Library-Grant':input.grant},maxRedirects:0});
            if (invalid.status() !== 404 || invalid.headers().location) throw Error('unapproved page parameter redirected');
            const redirect = await page.context().request.get(logicalReturn,{
              headers:{'X-Gul-Library-Grant':input.grant},maxRedirects:0});
            const ids = template.split('/').slice(-2);
            const expected = '/cockpit/library/view?document_id='+ids[0]+'&page=second.html&page_fragment=popup&page_query=from%3Dblank&version_id='+ids[1]+'&workspace='+input.workspace;
            if (redirect.status() !== 303 || redirect.headers().location !== expected) throw Error('unexpected raw logical redirect');

            const destination = input.origin + input.base;
            const pages = page.context().pages().length;
            async function returnToLibrary(sessionId) {
              const link = page.getByRole('link',{name:'Library',exact:true});
              if (!sessionId || await link.getAttribute('href') !== destination) throw Error('wrong Library return link or session');
              const close = page.waitForResponse(response => {
                const request = response.request();
                if (!response.url().endsWith('/gul.v2.Library/Close') || request.method() !== 'POST') return false;
                const key = request.postDataJSON();
                return key?.workspace === input.workspace && key.session_id === sessionId;
              });
              if (sessionId === input.session) {
                await page.route('**/gul.v2.Library/Close', async route => {
                  const reply = await route.fetch();
                  if (reply.status() !== 204) throw Error('producer Close was unconfirmed');
                  await route.abort('failed');
                },{times:1});
                await link.click();
                await page.getByRole('alert').filter({hasText:'뷰어 연결을 닫지 못했습니다'}).waitFor();
                if (!page.url().startsWith(input.library)) throw Error('navigation proceeded without Close response');
              }
              await link.click();
              if ((await close).status() !== 204) throw Error('scoped Library return did not complete Close');
              await page.waitForURL(destination);
              if (page.context().pages().length !== pages) throw Error('Library return opened a window');
            }
            await returnToLibrary(input.session);
            const opened = page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Open') && r.status() === 201);
            const response = await page.goto(logicalReturn, {timeout:15000});
            if (response.status() !== 200) throw Error('scoped viewer return was denied');
            await page.waitForURL(url=>url.pathname === '/cockpit/library/view' &&
              url.searchParams.get('workspace') === input.workspace &&
              url.searchParams.get('page_query') === 'from=blank' && url.searchParams.get('page_fragment') === 'popup');
            if(await page.evaluate(async()=>{
              await window.inspectLibraryStorage(); return window.consoleAudit.failures;
            })) throw Error('loopback viewer retained private data');
            const {session_id:session} = await (await opened).json();
            await page.locator('[data-library-ready]').waitFor();
            await returnToLibrary(session);
            return true;
        """, {"workspace": workspace, "grant": grant, "origin": info["origin"], "library": info["library"], "base": base,
              "session": original_session})
            closed(previous, count=2)
            verify_local_save_denial()

        previous_opens = control()["Opens"]
        run("""
            await page.goto(input.origin + '/settings');
            await page.locator('#login-password').fill(input.password);
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).click();
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).waitFor({state:'hidden'});
            return true;
        """, {"origin": info["tailnet"], "password": info["password"]})
        if run_deploy:
            extended_console_campaign(run, control, info)
            tailnet_headers = verify_tailnet_admission()
            assert control()["Opens"] > previous_opens, "Tailnet native readers did not auto-open render sessions"
        if run_routine:
            previous_opens = control()["Opens"]
            run("""
            const opened = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Open') && r.status() === 201);
            const response = await page.goto(input.tailnet + input.mapped + '&workspace=');
            const csp = response.headers()['content-security-policy'];
            if (!csp.includes("frame-src 'self'")) {
              throw Error('version-specific Tailnet policy drifted from single gateway: '+response.status()+' '+csp);
            }
            if ((await opened).status() !== 201) throw Error('mapped auto Open failed');
            await ready();
            await page.getByRole('link',{name:'Library',exact:true}).click();
            await page.waitForURL(input.tailnet + '/cockpit/library');
            return true;
        """, {"tailnet": info["tailnet"], "mapped": VIEW.replace(VERSION, MAPPED)})
            assert control()["Opens"] == previous_opens + 1, "mapped remote first Open did not dispatch exactly once"
            run("""
            const warmed = await page.goto(input.library + input.mapped);
            if (!warmed.headers()['content-security-policy'].includes("frame-src 'self'")) throw Error('wrong local Branch B CSP');
            await ready();
            const proxyURL = await frame().locator('body').evaluate(() => location.href);
            if (!proxyURL.startsWith(input.library + '/r/')) throw Error('local Open missed Branch B /r/ proxy: ' + proxyURL);
            await page.getByRole('link',{name:'Library',exact:true}).click();
            await page.waitForURL(input.destination);
            return true;
        """, {"library": info["library"], "mapped": scoped_view.replace(VERSION,MAPPED),
              "destination": info["origin"]+base})
            run("""
            const opened = page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Open') && r.status()===201);
            await page.goto(input.view);
            const openedJson = await (await opened).json();
            if (!openedJson.content_base_url?.startsWith('/r/')) throw Error('explicit non-HTML Open missed Branch B proxy');
            await frame().locator('svg').waitFor();
            await page.getByRole('link',{name:'Library',exact:true}).click();
            return true;
        """, {"view": info["tailnet"]+VIEW.replace("index.html", "card.svg")+"&workspace="})
            run("""
            const response = await page.goto(input.origin + input.view + '&workspace=');
            const csp = response.headers()['content-security-policy'];
            if (!csp.includes("frame-src 'self'") || csp.includes('http://127.0.0.1')) throw Error('wrong Tailnet Branch B CSP: ' + csp);
            await ready();
            return true;
        """, {"origin": info["tailnet"], "view": VIEW})
            verify_frame_boundary(grant, tailnet=True)
            proofs_r = control()["Proofs"]
            run("""
            await frame().locator('#context').click();
            await frame().locator("body").evaluate(() => new Promise((resolve, reject) => {
              const deadline = performance.now() + 3000;
              const check = () => {
                if (window.fixture.messages.some(m => m.type === 'context.transfer.error')) resolve(true);
                else if (performance.now() > deadline) reject(Error('remote context denial missing'));
                else setTimeout(check, 25);
              };
              check();
            }));
            return true;
        """)
            assert control()["Proofs"] == proofs_r, "remote context reached producer"
            draft_campaign(run, control, info)
        if not run_deploy:
            return
        open_ready(info["tailnet"] + VIEW + "&workspace=")
        old = control()["Opens"]
        proofs = control()["Proofs"]
        run("""
            await frame().locator('#page').click();
            await frame().getByRole('heading', {name:'Artifact second.html'}).waitFor();
            await page.waitForURL(u => u.searchParams.get('page_query') === 'chapter=2' && u.searchParams.get('page_fragment') === 'section');
            await page.evaluate(() => history.back());
            await frame().getByRole('heading', {name:'Artifact index.html'}).waitFor();
            await page.waitForURL(u => u.searchParams.get('page') === 'index.html');
            await frame().getByRole('button', {name:'Submit author form'}).click();
            await frame().getByRole('heading',{name:'Artifact submitted.html'}).waitFor();
            await page.waitForURL(u => u.searchParams.get('page_query') === 'answer=fixture');
            await page.waitForTimeout(600);
            const popup = page.context().waitForEvent('page');
            await frame().locator('#blank').click();
            const tab = await popup;
            tab.setDefaultTimeout(15000);
            await tab.waitForURL(u => u.pathname === '/cockpit/library/view' && u.searchParams.get('document_id') === '10000000-0000-0000-0000-000000000001' &&
              u.searchParams.get('version_id') === '10000000-0000-0000-0000-000000000002' && u.searchParams.get('page_query') === 'from=blank' && u.searchParams.get('page_fragment') === 'popup');
            await tab.locator('[data-library-ready]').waitFor();
            await tab.close();
            await frame().locator('#top').click();
            await page.waitForTimeout(300);
            if (!page.url().includes('submitted.html')) throw Error('sandboxed iframe escaped to top-level navigation');
            await ready();
            return true;
        """)
        counts = control()
        assert counts["Opens"] >= old + 1 and counts["Proofs"] == proofs, "page/channel skipped Open or remote context reached producer"
        print(f"R1-01 shared Tailnet cookie header observed={counts['SharedCookie']}", flush=True)

        for event in ("document.lifecycle_changed", "restore", "library.invalidated", "restore", "resource.invalidated", "restore", "resync.required", "drop"):
            if event == "restore":
                control(event)
                open_ready()
                continue
            before = control()["Closes"]
            control(event)
            print(f"Library viewer revalidation on {event}", flush=True)
            run("""
                await page.getByRole('alert').filter({hasText:'뷰어 연결이 종료되었습니다'}).waitFor();
                await page.locator('iframe.library-viewer-frame').waitFor({state:'detached'});
                await reopen().waitFor({state:'visible'});
                return true;
            """)
            closed(before)
            if event == "resync.required":
                open_ready()

        # INIT-02 Scenario 4: an unmapped Tailnet version remains downloadable.
        before_unmapped = control()["Opens"]
        before_files = control()["FileReads"]
        download_engine = run("""
            const mappedView = page.url();
            const view = input.origin + input.view + '&workspace=';
            const response = await page.goto(view);
            if (!response.headers()['content-security-policy'].includes("form-action 'none'; frame-src 'self'")) throw Error('unmapped CSP');
            const action = path => page.getByRole('listitem').filter({hasText:path})
              .getByRole('button',{name:'파일 다운로드',exact:true});
            await action('notes/unmapped.txt').waitFor();
            const markup = page.getByRole('listitem').filter({hasText:'notes/<em>자료.txt'});
            if (await markup.count() !== 1 || await markup.locator('em').count()) throw Error('filename rendered as markup');
            if (await reopen().count() || await page.locator('iframe.library-viewer-frame').count()) throw Error('unmapped version rendered inline');
            await page.waitForFunction(() => !!navigator.serviceWorker.controller);
            const worker = page.context().serviceWorkers().find(w=>w.url().endsWith('/service-worker.js'));
            if (!worker) throw Error('active Library worker is missing from the browser context');
            const support = await worker.evaluate(() => ({
              replacingClient: 'replacesClientId' in FetchEvent.prototype,
              engine: navigator.userAgent.split(' ').find(word => word.startsWith('Chrome/')) ?? 'unknown',
            }));
            const other = await page.context().newPage();
            try {
              const savePrefix = input.origin + '/_gul/library-save/';
              async function denyInSecondTab(url) {
                await other.goto(view);
                await other.waitForFunction(() => !!navigator.serviceWorker.controller);
                const response = other.waitForNavigation();
                await other.evaluate(target => location.assign(target), url);
                if ((await response)?.status() !== 404) throw Error('second tab unexpectedly admitted a transfer');
              }
              async function save(path, filename, verify) {
                const saved = page.waitForEvent('download');
                await action(path).click();
                const file = await saved;
                if (!file.url().startsWith(savePrefix) || file.suggestedFilename() !== filename || page.url() !== view) {
                  throw Error('download did not use the current viewer and synthetic navigation');
                }
                await verify(await file.createReadStream());
                await denyInSecondTab(file.url());
              }
              const id = await page.evaluate(async () => {
                const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2,'0')).join('');
                const channel = new MessageChannel();
                const registered = Promise.race([new Promise(resolve => channel.port1.onmessage = e => resolve(e.data)),
                  new Promise(resolve => setTimeout(() => resolve('timeout'), 3500))]);
                navigator.serviceWorker.controller.postMessage({type:'gul.library-save',id},[channel.port2]);
                if (await registered !== 'registered') throw Error('worker did not register test navigation');
                return id;
              });
              // Chrome omits the replacing client ID. Exercise a guess while
              // A's private ID is live, then replay A's actual URLs after use.
              await denyInSecondTab(savePrefix + (support.replacingClient ? id : '0'.repeat(32)));
              await page.waitForTimeout(5100);
              await denyInSecondTab(savePrefix + id);
              await save('notes/unmapped.txt', 'unmapped.txt', async stream => {
                let bytes = '';
                for await (const chunk of stream) bytes += chunk.toString();
                if (bytes !== 'fixture unmapped version\\n') throw Error('streamed attachment bytes changed');
              });
              await save('notes/large.txt', 'large.txt', async stream => {
                let size = 0;
                for await (const chunk of stream) {
                  size += chunk.length;
                  if (!chunk.every(byte => byte === 65)) throw Error('large attachment bytes changed');
                }
                if (size !== 17 * 1024 * 1024) throw Error('large streamed attachment was truncated');
              });
              await page.evaluate(() => {
                window.librarySavePagehides = 0;
                window.addEventListener('pagehide', () => {window.librarySavePagehides++;});
              });
              const unavailable = page.waitForResponse(r => r.url().endsWith('/gul.v2.Cockpit/Download') && !r.ok());
              await action('notes/unavailable.txt').click();
              await unavailable;
              await page.getByRole('alert').filter({hasText:'파일을 다운로드할 수 없습니다.'}).waitFor();
              if (page.url() !== view || await page.evaluate(() => window.librarySavePagehides) !== 0 ||
                  await page.locator('iframe.library-viewer-frame').count()) {
                throw Error('failed K2 file read replaced the current viewer');
              }
            } finally { await other.close(); }
            return support;
        """, {"origin": info["tailnet"], "version": UNMAPPED, "file": "notes/unmapped.txt",
              "view": VIEW.replace(VERSION, UNMAPPED).replace("index.html","notes%2Funmapped.txt")})
        assert control()["Opens"] == before_unmapped, "unmapped Tailnet version created a render session"
        assert control()["FileReads"] == before_files + 3, "expected two K2 streaming reads, one failed read and none for denials"
        print(f"Library save {download_engine['engine']} replacing-client API={download_engine['replacingClient']} "
              "path=navigation stream, including 17 MiB", flush=True)

        open_ready(info["tailnet"] + VIEW + "&workspace=")
        before_revoke = control()
        run("""
            const owner = await page.context().newPage();
            try {
              await owner.goto(input.local + '/settings');
              const revoke = await owner.evaluate(async origin => {
                const headers = {'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
                const call = (op, value={}) => fetch('/gul.v2.AuthService/'+op,{method:'POST',headers,body:JSON.stringify(value)});
                headers['X-Gul-CSRF'] = (await (await call('GetSession')).json()).session.csrfToken;
                const rows = (await (await call('ListDeviceSessions')).json()).sessions;
                const target = rows.find(row=>row.active && row.origin===origin);
                if (!target || !(await call('RevokeDeviceSession',{sessionId:target.sessionId})).ok) return false;
                const after = (await (await call('ListDeviceSessions')).json()).sessions;
                return after.some(row=>row.current && row.active) && after.some(row=>row.sessionId===target.sessionId && !row.active);
              }, input.remote);
              if (!revoke) throw Error('independent owner session did not revoke Tailnet device');
            } finally { await owner.close(); }
            await page.locator('iframe.library-viewer-frame').waitFor({state:'detached'});
            await page.locator('#login-password').waitFor();
            const violations=await page.evaluate(async()=>{
              await window.inspectLibraryStorage();
              return window.consoleAudit.failures;
            });
            if(violations) throw Error('revocation retained forbidden Library storage');
            return true;
        """, {"local": info["origin"], "remote": info["tailnet"]})
        deadline = time.monotonic() + 6
        while control()["Ends"] <= before_revoke["Ends"] and time.monotonic() < deadline:
            time.sleep(0.1)
        after_revoke = control()
        assert after_revoke["Ends"] > before_revoke["Ends"] and after_revoke["Closes"] == before_revoke["Closes"], "external revoke did not use principal-end"
        conn = http.client.HTTPSConnection("127.0.0.1", port, context=ssl._create_unverified_context(), timeout=5)
        try:
            body = {"version_id": VERSION, "document_id": DOCUMENT, "workspace": "", "page": "index.html"}
            conn.request("POST", "/gul.v2.Library/ReadBootstrap", json.dumps(body), tailnet_headers)
            denial = conn.getresponse()
            denial.read()
            assert denial.status == 401, f"revoked Tailnet POST returned HTTP {denial.status}"
        finally:
            conn.close()
        assert control()["Business"] == after_revoke["Business"], "revoked Tailnet POST reached K2"
        cli("close")
        blocked = json.loads(config.read_text())
        blocked["browser"]["contextOptions"]["serviceWorkers"] = "block"
        blocked["browser"]["userDataDir"] = str(root / "browser-blocked")
        config.write_text(json.dumps(blocked))
        cli("open", info["tailnet"])
        before_blob_files = control()["FileReads"]
        run("""
            await page.goto(input.view);
            await page.locator('#login-password').fill(input.password);
            await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();
            const files = page.getByRole('listitem');
            const download = name => files.filter({hasText:name}).getByRole('button',{name:'파일 다운로드',exact:true});
            await download('notes/unmapped.txt').waitFor();
            if (await page.evaluate(()=>!!navigator.serviceWorker.controller)) throw Error('worker-controlled Blob fixture');
            const second = await page.context().newPage();
            const direct = await second.goto(originOf(input.view) + '/_gul/library-save/' + '0'.repeat(32));
            if (direct.status() !== 404) throw Error('server served a synthetic transfer URL');
            await second.close();
            await download('notes/large.txt').click();
            const prepare = page.getByRole('button',{name:'메모리로 파일 준비',exact:true});
            await prepare.click();
            await page.getByRole('alert').filter({hasText:'16 MiB'}).waitFor();
            await download('notes/unmapped.txt').click();
            await prepare.click();
            const saved = page.waitForEvent('download');
            await page.getByRole('link',{name:'파일 저장',exact:true}).click();
            const artifact = await saved;
            const chunks = [];
            for await (const chunk of await artifact.createReadStream()) chunks.push(chunk);
            if (artifact.suggestedFilename() !== 'unmapped.txt' ||
                chunks.map(chunk=>chunk.toString()).join('') !== 'fixture unmapped version\\n') throw Error('Blob bytes or filename mismatch');
            return true;
        """, {"view": info["tailnet"]+VIEW.replace(VERSION,UNMAPPED)+"&workspace=", "password": info["password"]})
        assert control()["FileReads"] == before_blob_files + 1, "Blob size or synthetic URL denial reached K2"
        panel_campaign(run, control, info, root)
    finally:
        failed = sys.exc_info()[0] is not None
        try:
            cli("close")
        except (AssertionError, subprocess.TimeoutExpired) as error:
            if not failed:
                raise
            print(f"Playwright cleanup: {redact(str(error))}", file=sys.stderr)


def panel_campaign(run, control, info, root):
    before = control()
    version = run(r"""
        const cdp = await page.context().newCDPSession(page);
        return (await cdp.send('Browser.getVersion')).product;
    """)
    chrome_major = int(version.removeprefix("Chrome/").split(".", 1)[0]) if version.startswith("Chrome/") else 0
    assert chrome_major >= 158, f"Library scenario 6–8 requires Chrome >= 158, got {version}"
    print(f"Library scenarios 6–8 browser {version}", flush=True)
    run(r"""
        await page.goto(input.origin+'/cockpit/library/library');
        await page.getByRole('button',{name:'휴지통',exact:true}).waitFor();
        if (await page.getByRole('button',{name:'Haeryong 설정',exact:true}).count() ||
            await page.getByRole('button',{name:'폴더 가져오기',exact:true}).count()) throw Error('Desktop panel entered Tailnet UI');
        await page.evaluate(async ({password,doc,note,project}) => {
          const auth = async (method, body, csrf) => fetch('/gul.v2.AuthService/'+method,{method:'POST',
            headers:{'X-Gul-Request':'1','Content-Type':'application/json','Connect-Protocol-Version':'1',
              ...(csrf ? {'X-Gul-CSRF':csrf} : {})},body:JSON.stringify(body)});
          const csrf = (await (await auth('GetSession',{})).json()).session.csrfToken;
          const call = async (method, body={}, wanted=200) => {
            const res=await fetch('/gul.v2.LibraryPanel/'+method,{method:'POST',
              headers:{'X-Gul-Request':'1','Content-Type':'application/json','X-Gul-CSRF':csrf},body:JSON.stringify(body)});
            const data=await res.json();
            if(res.status!==wanted || JSON.stringify(data).includes('PRIVATE_K2')) throw Error(method+' '+res.status+' '+JSON.stringify(data));
            return data;
          };
          const forged=await call('LifecycleCommit',{confirmed:true,reference:doc},403);
          if(forged.code!=='STEP_UP_REQUIRED') throw Error('missing grant incorrectly rejected');
          const step=await auth('StepUp',{password:btoa(password)},csrf);
          if(!step.ok) throw Error('Gul step-up failed');
          for(const [method,body] of [['GetConfiguration',{}],['ConfigurationPlan',{}],['ConfigurationCommit',{}],
            ['GetConfigurationOutcome',{}],['NativeImport',{project_id:project,title:'Fixture'}],['NativeSave',{}],['CancelNativeTransfer',{}]]) {
            await call(method,body,403);
          }
          const waitBudget=()=>new Promise(resolve=>setTimeout(resolve,550));
          await waitBudget();
          const trash=await call('LifecyclePlan',{document_id:doc,operation:'trash'});
          if(trash.impact_json!=='{"10":9007199254740993,"2":0}') throw Error('impact tokens changed');
          const page=await call('GetLifecycleImpactPage',{reference:trash.reference,cursor:trash.next_cursor});
          if(page.items.length!==1 || page.impact_json!==trash.impact_json) throw Error('lifecycle impact page binding changed');
          await waitBudget();
          await call('LifecycleCommit',{reference:trash.reference,workspace:project,confirmed:true},403);
          await waitBudget();
          await call('LifecycleCommit',{reference:trash.reference,confirmed:true});
          const trashed=await call('GetTrash');
          if(!trashed.items.some(row=>row.document_id===doc)) throw Error('document absent from trash');
          await waitBudget();
          await call('NoteDeletePreview',{annotation_id:'10000000-0000-0000-0000-000000000005'},403);
          await waitBudget();
          const deletion=await call('NoteDeletePreview',{annotation_id:note});
          await waitBudget();
          await call('DeleteNote',{reference:deletion.reference,confirmed:true});
          await waitBudget();
          const purge=await call('LifecyclePlan',{document_id:doc,operation:'purge'});
          await waitBudget();
          await call('LifecycleCommit',{reference:purge.reference,confirmed:true});
          const result=await call('GetMutationOutcome',{reference:purge.reference});
          if(result.job?.state!=='completed') throw Error('purge job did not terminate');
        },input);
        return true;
    """, {"origin": info["tailnet"], "password": info["password"], "doc": DOCUMENT,
          "note": "10000000-0000-0000-0000-000000000004", "project": "10000000-0000-0000-0000-000000000003"})
    after = control()
    assert after["PanelWrites"] == before["PanelWrites"] + 3, "unexpected mutation dispatch"
    assert after["ConfigurationCalls"] == before["ConfigurationCalls"], "Tailnet configuration reached K2"
    assert after["NativeUploadCalls"] == before["NativeUploadCalls"], "Tailnet intake reached K2"

    def desktop(panel, cancelled=False):
        return run(r"""
          await page.goto(input.origin+'/settings');
          return await page.evaluate(async input=>{
            const base={'X-Gul-Request':'1','Content-Type':'application/json','X-Gul-Desktop':input.desktop,
              'Connect-Protocol-Version':'1'};
            const current=await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers:base,body:'{}'});
            let session=(await current.json()).session;
            if(!session?.authenticated) {
              const login=await fetch('/gul.v2.AuthService/Login',{method:'POST',headers:base,
                body:JSON.stringify({password:btoa(input.password)})});
              session=(await login.json()).session;
              if(!login.ok || !session?.csrfToken) throw Error('Desktop fixture login failed');
            }
            const headers={...base,'X-Gul-CSRF':session.csrfToken};
            const call=async(method,body={})=>{
              const response=await fetch('/gul.v2.LibraryPanel/'+method,{method:'POST',headers,body:JSON.stringify(body)});
              const raw=await response.text();
              if(!response.ok || raw.includes('PRIVATE_K2')) throw Error(method+' '+response.status+' '+raw);
              return response.headers.get('Content-Type')==='application/x-ndjson' ?
                raw.trim().split('\n').map(row=>JSON.parse(row)).at(-1) : JSON.parse(raw);
            };
            if(input.panel==='config') {
              const grant=await fetch('/gul.v2.AuthService/StepUp',{method:'POST',headers,body:JSON.stringify({password:btoa(input.password)})});
              if(!grant.ok) throw Error('Desktop step-up failed');
              const initial=await call('GetConfiguration');
              const plan=await call('ConfigurationPlan',{config_revision:initial.config_revision,
                retention:{...initial.retention,trash:'7d'},confirmed:false});
              if(JSON.parse(plan.impact_json).retention.duration_reduced!==true) throw Error('Desktop impact missing');
              const commit=await call('ConfigurationCommit',{reference:plan.reference,confirmed:true});
              const current=await call('GetConfiguration');
              if(commit.config_revision!==initial.config_revision+1 || current.retention.trash!=='7d') throw Error('Desktop config changed incorrectly');
              return 'configured';
            }
            const importer=input.panel==='import';
            const result=await call(importer?'NativeImport':'NativeSave',importer?{project_id:input.project,title:'Fixture import'}:
              {document_id:input.doc,version_id:input.version,path:'index.html'});
            return result.phase==='error' ? result.code : result.phase;
          },input);
        """, {"origin": info["origin"], "desktop": info["desktop"], "password": info["password"],
              "doc": DOCUMENT, "version": VERSION, "project": "10000000-0000-0000-0000-000000000003",
              "panel": panel, "cancelled": cancelled})

    assert desktop("config") == "configured"
    assert desktop("import") == "imported"
    assert desktop("save") == "saved"
    output = root / "PRIVATE_K2_NATIVE_OUTPUT"
    assert output.read_bytes() == b"<p>fixture file</p>"
    assert desktop("save") == "FILE_EXISTS"
    assert output.read_bytes() == b"<p>fixture file</p>", "conflicting save overwrote bytes"
    counts = control("native-cancel")
    assert desktop("import", cancelled=True) == "cancelled"
    assert desktop("save", cancelled=True) == "cancelled"
    assert control()["NativeUploadCalls"] == counts["NativeUploadCalls"], "cancelled selection reached the upload endpoint"
    control("native-select")


CONSOLE_TERM = "fixture-private-query-6ad7"


def install_library_audit(run, info, private_values):
    term = CONSOLE_TERM
    private_values.add(term)
    private_values.add("PRIVATE_K2_CONSOLE")
    run(r"""
        await page.context().addInitScript(({origins,term}) => {
          if (!origins.includes(location.origin)) return;
          const audit={failures:0, searchBodies:0, after:[], frames:[], otherWatch:0};
          window.consoleAudit=audit;
          function inspect(value, permitTerm=false){
            let text=typeof value==='string' ? value : JSON.stringify(value ?? null);
            for(let i=0;i<5;i++){
              if(/PRIVATE_K2_(CONSOLE|EVENT|SNAPSHOT|PATH)/i.test(text) || !permitTerm && text.includes(term)) audit.failures++;
              try { const next=decodeURIComponent(text); if(next===text) break; text=next; } catch { break; }
            }
          }
          const stored=store=>Array.from({length:store.length},(_,i)=>{
            const key=store.key(i); return [key,store.getItem(key)];
          });
          window.inspectLibraryStorage=async()=>{
            for(const store of [localStorage,sessionStorage]) for(const [key,value] of stored(store)){
              if(key?.startsWith('haeryong.')) audit.failures++;
              inspect([key,value]);
            }
            for(const db of await indexedDB.databases()){
              inspect(db.name);
              if(db.name?.startsWith('haeryong.')) audit.failures++;
              if(!db.name) continue;
              const connection=await new Promise((resolve,reject)=>{
                const open=indexedDB.open(db.name);
                open.onsuccess=()=>resolve(open.result);
                open.onerror=reject;
                open.onupgradeneeded=()=>{open.transaction.abort(); reject(Error('storage changed during snapshot'));};
              });
              try{
                for(const name of connection.objectStoreNames){
                  inspect(name);
                  await new Promise((resolve,reject)=>{
                    const req=connection.transaction(name,'readonly').objectStore(name).openCursor();
                    req.onerror=reject;
                    req.onsuccess=()=>{
                      const cursor=req.result;
                      if(!cursor) return resolve();
                      inspect([cursor.key,cursor.value]); cursor.continue();
                    };
                  });
                }
              } finally{connection.close();}
            }
          };
          for(const action of ['pushState','replaceState']){
            const original=history[action];
            history[action]=function(...args){inspect(args);return original.apply(this,args);};
          }
          const set=Storage.prototype.setItem;
          Storage.prototype.setItem=function(key,value){
            if(String(key).startsWith('haeryong.')) audit.failures++;
            inspect([key,value]); return set.apply(this,arguments);
          };
          const openDB=IDBFactory.prototype.open;
          IDBFactory.prototype.open=function(name){
            if(String(name).startsWith('haeryong.')) audit.failures++;
            inspect(name); return openDB.apply(this,arguments);
          };
          for(const action of ['put','add']){
            const original=IDBObjectStore.prototype[action];
            IDBObjectStore.prototype[action]=function(...args){inspect(args);return original.apply(this,args);};
          }
          const send=window.fetch;
          window.fetch=async function(value,options){
            const path=new URL(typeof value==='string'?value:value.url,location.origin).pathname;
            inspect(typeof value==='string'?value:value.url);
            const consoleCall=path.startsWith('/gul.v2.Library/Console');
            if(path==='/gul.v2.Cockpit/Watch') audit.otherWatch++;
            if(consoleCall && typeof options?.body==='string'){
              const wire=JSON.parse(options.body);
              const search=path.endsWith('/Console')&&wire.path==='/api/v1/search'&&wire.search?.q===term;
              if(search){
                audit.searchBodies++;
                inspect({...wire,search:{...wire.search,q:''}});
              } else inspect(wire);
              if(path.endsWith('/ConsoleEvents')){
                audit.after.push(wire.after);
                const stream=new AbortController();
                audit.stream=stream;
                options={...options,signal:options.signal ? AbortSignal.any([options.signal,stream.signal]) : stream.signal};
              }
            }
            const response=await send.call(this,value,options);
            if(consoleCall){
              inspect([...response.headers]);
              if(path.endsWith('/ConsoleEvents')){
                const branch=response.clone().body;
                if(branch) void (async()=>{
                  const reader=branch.getReader(),decode=new TextDecoder();
                  try {
                    let tail='';
                    for(;;){
                      const chunk=await reader.read();
                      if(chunk.done) break;
                      tail+=decode.decode(chunk.value,{stream:true});
                      let end;
                      while((end=tail.indexOf('\n\n'))>=0){
                        const frame=tail.slice(0,end);
                        inspect(frame);
                        const id=/^id: (.+)$/m.exec(frame)?.[1];
                        if(id) audit.frames.push(id);
                        tail=tail.slice(end+2);
                      }
                      if(tail.length>16384){audit.failures++;break;}
                    }
                  } catch {} finally {void reader.cancel().catch(()=>{});}
                })();
              } else void response.clone().text().then(text=>{
                inspect(text); if(!response.ok && /"details"\s*:/.test(text)) audit.failures++;
              }).catch(()=>{});
            }
            return response;
          };
        },input);
        return true;
    """, {"origins": [info["origin"], info["tailnet"], info["library"]], "term": term})


def extended_console_campaign(run, control, info):
    term = CONSOLE_TERM
    control("console-lose-note")
    run(r"""
        await page.reload();
        await page.evaluate(()=>window.inspectLibraryStorage());
        const snapshot=await page.evaluate(()=>window.consoleAudit.failures);
        if(snapshot!==0) throw Error('initial storage contains forbidden Library data');
        const first=page.waitForRequest(r=>r.url().startsWith(input.origin+'/gul.v2.'));
        const document=await page.goto(input.origin+'/cockpit/library/library?q=fixture-legacy-private');
        const referer=await (await first).headerValue('referer');
        if (referer?.includes('fixture-legacy-private') || document.headers()['referrer-policy'] !== 'no-referrer' ||
            await page.evaluate(()=>new URL(location.href).searchParams.has('q'))) throw Error('legacy query entered a request referrer');
        await page.getByTestId('library-document').first().waitFor();
        const form=page.getByRole('search');
        await form.getByLabel('검색어').fill(input.term);
        await form.getByRole('button',{name:'라이브러리 검색',exact:true}).click();
        const snippet=page.getByText('<em>fixture search</em>',{exact:true});
        await snippet.waitFor();
        if(await snippet.locator('em').count()) throw Error('search snippet became markup');
        await page.getByRole('button',{name:'더 보기',exact:true}).click();
        await page.waitForFunction(()=>window.consoleAudit.searchBodies===3);
        await snippet.waitFor();
        if(await snippet.count()!==1 || page.url().includes(input.term)) throw Error('search restart duplicated or disclosed the term');
        await page.getByTestId('library-document').first().getByRole('link').first().click();
        await page.waitForURL(u=>u.pathname.endsWith('/reader'));
        await page.locator('[data-library-ready]').waitFor();
        await page.getByRole('button',{name:'메모',exact:true}).click();
        const notes=page.locator('.library-panel').filter({has:page.getByRole('heading',{name:'메모',exact:true})});
        const expected='<a href="https://example.test">HTML</a> [web](https://example.test) [mail](mailto:test@example.test)';
        const protectedNote=notes.getByText('보호된 메모입니다.',{exact:true}).locator('xpath=../..');
        await protectedNote.getByRole('button',{name:'메모 수정',exact:true}).waitFor();
        if (!(await protectedNote.getByRole('button',{name:'메모 수정',exact:true}).isDisabled())) throw Error('protected Note was editable');
        await notes.getByLabel('새 메모').fill(expected);
        await notes.getByRole('button',{name:'메모 저장',exact:true}).click();
        await notes.getByRole('alert').waitFor();
        if (await notes.getByLabel('새 메모').inputValue() !== expected ||
            await notes.getByLabel('새 메모').getAttribute('readonly') === null) throw Error('unconfirmed Note draft was lost');
        return true;
    """, {"origin": info["tailnet"], "term": term})
    assert control()["NoteWrites"] == 1, "response-loss create did not reach producer exactly once"
    control("console-show-outcome")
    run("""
        const notes=page.locator('.library-panel').filter({has:page.getByRole('heading',{name:'메모',exact:true})});
        const expected=await notes.getByLabel('새 메모').inputValue();
        await notes.getByRole('button',{name:'메모 저장',exact:true}).click();
        await page.waitForFunction(()=>document.querySelector('.library-panel textarea')?.value==='');
        const text=notes.getByText(expected,{exact:true});
        await text.waitFor();
        if(await text.locator('a').count() || await text.count() !== 1) throw Error('Note was interpreted or duplicated');
        await text.locator('xpath=../..').getByRole('button',{name:'메모 수정',exact:true}).click();
        await notes.getByLabel('메모 수정').fill(expected+' edited');
        await notes.getByRole('button',{name:'메모 저장',exact:true}).click();
        await notes.getByText(expected+' edited',{exact:true}).waitFor();
        // Writes share the production two-per-second budget.
        await page.waitForTimeout(550);
        await page.getByRole('button',{name:'검토',exact:true}).click();
        const reviewed=page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Console') &&
          r.request().postDataJSON()?.method==='PUT' && r.request().postDataJSON()?.path?.endsWith('/review'));
        await page.getByRole('button',{name:'검토 시작',exact:true}).click();
        if ((await reviewed).status()!==200) throw Error('Review write was rejected');
        await page.getByText('검토 상태: reviewing',{exact:true}).waitFor();
        await page.getByRole('button',{name:'정보',exact:true}).click();
        await page.getByRole('button',{name:'Fixture reference',exact:true}).waitFor();
        await page.getByRole('button',{name:'Fixture backlink',exact:true}).waitFor();
        await page.waitForTimeout(550);
        await page.getByRole('button',{name:'다시 보기',exact:true}).click();
        await page.getByRole('button',{name:'다시 볼 문서로 표시',exact:true}).click();
        await page.getByRole('button',{name:'다시 보기 해제',exact:true}).waitFor();
        await page.waitForTimeout(550);
        return true;
    """, term)
    run("""
        await page.locator('[data-library-ready]').waitFor();
        const saveBtn = page.getByRole('button',{name:'읽는 위치 저장',exact:true});
        await saveBtn.scrollIntoViewIfNeeded();
        await saveBtn.click();
        await page.getByText('읽는 위치를 저장했습니다.',{exact:true}).waitFor();
        await page.getByRole('button',{name:'저장한 위치에서 계속 읽기',exact:true}).click();
        await page.waitForURL(u=>u.searchParams.get('page')==='index.html');
        const privacy=await page.evaluate(async()=> {
          await window.inspectLibraryStorage();
          return {failures:window.consoleAudit.failures, markup:document.documentElement.outerHTML};
        });
        if (privacy.failures || privacy.markup.includes(input) || /PRIVATE_K2_/.test(privacy.markup)) throw Error('console response, history, DOM or storage leaked');
        return true;
    """, term)
    assert control()["NoteWrites"] == 2, "protected Note or unexpected Note write reached producer"
    assert control()["PositionWrites"] == 1, "automatic or duplicate position write reached producer"
    run("""
        const verify = async () => {
          await page.getByRole('button',{name:'읽는 위치 저장',exact:true}).waitFor();
          if(!await page.evaluate(()=>new URLSearchParams(location.search).get('page_fragment')==='heading' &&
              location.hash==='#region=sec-1')) throw Error('Reader lost the anchor or region');
        };
        await page.goto(input);
        await verify();
        await page.reload();
        await verify();
        await page.getByRole('button',{name:'메모',exact:true}).click();
        await page.locator('.library-panel').filter({has:page.getByRole('heading',{name:'메모',exact:true})}).waitFor();
        await page.waitForFunction(()=>window.consoleAudit.after.length>0);
        return true;
    """, info["tailnet"]+"/cockpit/library"+READER+"&page=index.html&page_fragment=heading#region=sec-1")
    note_stream = run("return page.evaluate(()=>window.consoleAudit.after.length);")
    control("console-notes-fail")
    run("""
        await page.locator('.library-panel').getByText('메모를 불러오거나 저장할 수 없습니다.',{exact:true}).waitFor();
        if(await page.evaluate(()=>window.consoleAudit.after.length)!==input) throw Error('Note refresh interrupted ConsoleEvents');
        return true;
    """, note_stream)
    run("""
        const response=await page.evaluate(async ()=>{
          const headers={'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1'};
          const session=await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'});
          headers['X-Gul-CSRF']=(await session.json()).session.csrfToken;
          const write={workspace:'',method:'PATCH',path:'/api/v1/annotations/10000000-0000-0000-0000-000000000005',
            headers:{'Content-Type':'application/json','Idempotency-Key':crypto.randomUUID(),'If-Match':'"note-1"'},
            body:{action:'edit',body:'try to replace protected Note',context:null,context_ref:null,body_ref:null,selected_text:null}};
          const response=await fetch('/gul.v2.Library/Console',{method:'POST',headers,body:JSON.stringify(write)});
          return {status:response.status,code:(await response.json()).error?.code};
        });
        if (response.status!==409 || response.code!=='PROTECTED_NOTE') throw Error('direct protected Note edit was admitted');
        return true;
    """)
    assert control()["ProtectedIntact"] and control()["NoteWrites"] == 2, "protected Note body, revision or linkage changed"
    run("""
        await page.waitForTimeout(550);
        const response=await page.evaluate(async version=>{
          const headers={'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1'};
          const session=await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'});
          headers['X-Gul-CSRF']=(await session.json()).session.csrfToken;
          return (await fetch('/gul.v2.Library/SaveReadingPosition',{method:'POST',headers,body:JSON.stringify({
            workspace:'',version_id:version,page_path:'index.html',page_query:'',page_fragment:'',
            key:crypto.randomUUID(),if_none_match:'*'
          })})).status;
        },input);
        if(response!==200) throw Error('fixture position seed rejected');
        return true;
    """, UNMAPPED)
    run("""
        await page.goto(input);
        await page.getByText('페이지를 선택하거나 원본 파일을 내려받으세요.',{exact:true}).waitFor();
        await page.getByRole('button',{name:'저장한 위치에서 계속 읽기',exact:true}).click();
        await page.waitForURL(u=>u.searchParams.get('page')==='index.html');
        return true;
    """, info["tailnet"] + "/cockpit/library" + READER.replace(VERSION, UNMAPPED))
    assert control()["PositionWrites"] == 2, "the null-page K2 mount attempted a producer PUT"

    watches = control()["Watches"]
    run("""
        const second=await page.context().newPage();
        await second.goto(input);
        await second.getByRole('heading',{name:'라이브러리',exact:true}).waitFor();
        await second.waitForFunction(()=>Boolean(window.consoleAudit?.after.length));
        await second.close();
        return true;
    """, info["tailnet"] + "/cockpit/library")
    assert control()["Watches"] == watches, "second console opened another upstream stream"
    control("console-busy")
    run("""
        await page.goto(input);
        await page.locator('[data-library-state=busy]').waitFor();
        const job=kind=>page.locator('.library-panel li').filter({hasText:kind});
        await job('import').getByRole('button',{name:'작업 취소',exact:true}).click();
        await job('import').filter({hasText:'취소됨'}).waitFor();
        await job('derived_index').getByRole('button',{name:'작업 취소',exact:true}).click();
        await job('derived_index').getByText('취소 결과 확인 중',{exact:true}).waitFor();
        return true;
    """, info["tailnet"]+"/cockpit/library")
    control("console-ready")
    before_resync = run("return page.evaluate(()=>window.consoleAudit.after.length);")
    control("console-resync-fail")
    run("""
        await page.waitForFunction(count=>window.consoleAudit.after.length>count,input);
        return true;
    """, before_resync)
    seen = run("return page.evaluate(()=>window.consoleAudit.frames.length);")
    control("console-replay")
    run("""
        await page.waitForFunction(count=>window.consoleAudit.frames.length>count,input);
        return true;
    """, seen)
    before_cut = run("return page.evaluate(()=>window.consoleAudit.after.length);")
    run("""
        await page.evaluate(()=>window.consoleAudit.stream.abort());
        await page.waitForFunction(count=>window.consoleAudit.after.length>count && window.consoleAudit.after.at(-1),input);
        return true;
    """, before_cut)
    previous = run("return page.evaluate(()=>({count:window.consoleAudit.after.length, cursor:window.consoleAudit.after.at(-1), frameCount:window.consoleAudit.frames.length, lastFrame:window.consoleAudit.frames.at(-1)}));")
    invalidations = control("console-terminal-fail")["ConsoleInvalidations"]
    run("""
        await page.waitForFunction(count=>window.consoleAudit.after.length>count,input.count);
        const replayed=await page.evaluate(index=>window.consoleAudit.after[index],input.count);
        const failedFrame=await page.evaluate(index=>window.consoleAudit.frames[index],input.frameCount);
        if (!replayed || (replayed!==input.cursor && replayed!==input.lastFrame) || (failedFrame && replayed===failedFrame)) throw Error('replay did not resume from the last acknowledged cursor');
        await page.locator('.library-panel li').filter({hasText:'derived_index'}).filter({hasText:'취소됨'}).waitFor();
        await page.evaluate(()=>window.inspectLibraryStorage());
        const {failures,otherWatch}=await page.evaluate(()=>window.consoleAudit);
        if(failures||otherWatch) throw Error('console event or storage boundary failed');
        return true;
    """, previous)
    assert control()["ConsoleInvalidations"] == invalidations, "terminal replay required an extra producer invalidation"
    run("""
        const job=page.locator('.library-panel li').filter({hasText:'maintenance'});
        await job.getByRole('button',{name:'작업 취소',exact:true}).click();
        await job.getByText('취소 결과 확인 중',{exact:true}).waitFor();
        return true;
    """)
    control("console-cancel-failure")
    run("""
        const job=page.locator('.library-panel li').filter({hasText:'maintenance'});
        await job.getByRole('alert').getByText('작업을 취소하지 못했습니다.',{exact:true}).waitFor();
        if (!(await job.textContent()).includes('실행 중')) throw Error('failed cancel changed running job state');
        return true;
    """)


def draft_campaign(run, control, info):
    run("""
        await page.goto(input.origin + '/cockpit/library?status=unpublished');
        await page.getByTestId('library-draft').first().waitFor();
        await page.getByRole('link',{name:'Fixture Draft',exact:true}).first().click();
        await page.waitForURL(u=>u.pathname.includes('/drafts/' + input.draft));
        await page.locator('[data-library-ready]').waitFor();
        const frameSrc = await page.locator('iframe.library-viewer-frame').getAttribute('src');
        if (!frameSrc || !frameSrc.includes('/rd/')) throw Error('Draft viewer did not open /rd/ stream: ' + frameSrc);
        await page.getByRole('button',{name:'초안 정보·작업',exact:true}).click();
        const draftDrawer = page.getByRole('region',{name:'초안 정보·작업'});
        await draftDrawer.waitFor();
        const hasSW = await page.evaluate(() => !!navigator.serviceWorker?.controller);
        if (hasSW) {
          const downloadPromise = page.waitForEvent('download');
          await draftDrawer.getByRole('button',{name:'파일 다운로드',exact:true}).first().click();
          const artifact = await downloadPromise;
          if (!artifact.suggestedFilename()) throw Error('Draft file download did not produce a filename');
        } else {
          await draftDrawer.getByRole('button',{name:'파일 다운로드',exact:true}).first().click();
          const saveLink = draftDrawer.getByRole('link',{name:/^파일 저장/});
          await saveLink.waitFor();
          const downloadPromise = page.waitForEvent('download');
          await saveLink.click();
          const artifact = await downloadPromise;
          if (!artifact.suggestedFilename()) throw Error('Draft blob download did not produce a filename');
        }
        const pubBtn = page.getByRole('button',{name:'발행',exact:true});
        await pubBtn.focus();
        await pubBtn.click();
        const pubDlg = page.getByRole('alertdialog',{name:'초안 발행 확인'});
        await pubDlg.waitFor();
        await page.waitForFunction(() => document.activeElement?.textContent?.trim() === '확인');
        await page.keyboard.press('Escape');
        await pubDlg.waitFor({state:'hidden'});
        await page.waitForFunction(() => document.activeElement?.textContent?.trim() === '발행');
        await pubBtn.click();
        await pubDlg.waitFor();
        await pubDlg.getByRole('button',{name:'취소',exact:true}).click();
        await pubDlg.waitFor({state:'hidden'});
        await page.waitForFunction(() => document.activeElement?.textContent?.trim() === '발행');
        await pubBtn.click();
        await pubDlg.waitFor();
        return true;
    """, {"origin": info["tailnet"], "draft": DRAFT})
    # Bump revision/ETag on server while confirm dialog is open -> must fail with 412 and reload fresh revision.
    control("draft-bump")
    run("""
        await page.getByRole('alertdialog',{name:'초안 발행 확인'}).getByRole('button',{name:'확인',exact:true}).click();
        await page.getByText('초안 상태 또는 리비전이 변경되었습니다.').waitFor();
        await page.getByText('리비전: 2').waitFor();
        // Wait for per-session 2/s mutation refill before retrying publish and testing reject + 409.
        await page.waitForTimeout(1000);
        // Now publish cleanly against the refreshed revision and navigate to Published Reader.
        await page.getByRole('button',{name:'발행',exact:true}).click();
        await page.getByRole('alertdialog',{name:'초안 발행 확인'}).getByRole('button',{name:'확인',exact:true}).click();
        await page.locator('[data-draft-state=published]').waitFor();
        await page.getByRole('link',{name:'발행 버전 읽기',exact:true}).click();
        await page.waitForURL(u=>u.pathname.endsWith('/reader'));
        // Open rejectable draft -> Reject -> confirm rejected state & 409 on invalid non-ready transition.
        await page.goto(input.origin + '/cockpit/library?status=unpublished');
        await page.getByRole('link',{name:'Rejectable Draft',exact:true}).first().click();
        await page.waitForURL(u=>u.pathname.includes('/drafts/' + input.draftReject));
        await page.waitForTimeout(1000);
        await page.getByRole('button',{name:'거부',exact:true}).click();
        await page.getByRole('alertdialog',{name:'초안 거부 확인'}).getByRole('button',{name:'확인',exact:true}).click();
        await page.locator('[data-draft-state=rejected]').waitFor();
        const conflict = await page.evaluate(async id => {
          const headers = {'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1'};
          const session = await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'});
          headers['X-Gul-CSRF'] = (await session.json()).session.csrfToken;
          const res = await fetch('/gul.v2.Library/Console',{method:'POST',headers,body:JSON.stringify({
            workspace:'', method:'POST', path:'/api/v1/drafts/' + id + '/reject',
            headers:{'Content-Type':'application/json','Idempotency-Key':crypto.randomUUID(),'If-Match':'"draft-rej-2"'},
            body:{}
          })});
          return {status: res.status, code: (await res.json()).error?.code};
        }, input.draftReject);
        if (conflict.status !== 409) throw Error('expected 409 on already-rejected draft: ' + JSON.stringify(conflict));
        return true;
    """, {"origin": info["tailnet"], "draftReject": DRAFT_REJECT})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mode", choices=("routine", "deploy", "all"), default="all",
                        help="disjoint Library E2E slice: routine, deploy, or all")
    args = parser.parse_args()
    with failure_artifacts(f"verify-library-shell-{args.mode}", prefix="gul-e21-shell-") as artifacts:
        root = artifacts.dir
        binary = resolve_fixture_host(root)
        port = helpers["free_port"]()
        with subprocess.Popen([str(binary), "--root", str(root), "--port", str(port)], cwd=root,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                              env={**os.environ, "TMPDIR": str(root)}, start_new_session=True) as process:
            try:
                campaign(root, process, helpers["receive"](process), port, mode=args.mode)
            finally:
                if process.poll() is None:
                    process.stdin.write("stop\n")
                    process.stdin.flush()
                    try:
                        process.wait(timeout=15)
                    except subprocess.TimeoutExpired:
                        os.killpg(process.pid, signal.SIGTERM)
                        try:
                            process.wait(timeout=3)
                        except subprocess.TimeoutExpired:
                            os.killpg(process.pid, signal.SIGKILL)
                            process.wait(timeout=3)
            assert process.returncode == 0, "fixture host exited unsuccessfully"
        print(f"Gul Library shell fixture passed (mode={args.mode})", flush=True)


if __name__ == "__main__":
    main()
