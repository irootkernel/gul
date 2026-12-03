#!/usr/bin/env python3
"""Exercise the checked Library shell against Gul and two real fixture origins."""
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
import tempfile
import time
from urllib.parse import urlencode

ROOT = pathlib.Path(__file__).resolve().parents[2]
sys.dont_write_bytecode = True
helpers = runpy.run_path(str(ROOT / "frontend/browser/verify-v2-acceptance.py"))
DOCUMENT = "10000000-0000-0000-0000-000000000001"
VERSION = "10000000-0000-0000-0000-000000000002"
UNMAPPED = "10000000-0000-0000-0000-000000000008"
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


def campaign(root, process, info, port):
    pins = ",".join(helpers["certificate_spki_pin"](p) for p in [port] + info["render_ports"])
    config = root / "playwright.json"
    session = f"gl{port}"
    private_values = set()
    config.write_text(json.dumps({"browser": {
        "browserName": "chromium", "isolated": False, "userDataDir": str(root / "browser"),
        "contextOptions": {"serviceWorkers": "block"},
        "launchOptions": {"channel": "chrome", "headless": False, "args": [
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
                  "const open = () => page.getByRole('button', {name:'문서 열기', exact:true});\n"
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

    def open_ready():
        return run("""
            const opened = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Open') && r.status() === 201);
            const watch = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Watch') && r.status() === 200);
            await open().click(); await watch; await ready();
            return (await (await opened).json()).session_id;
        """)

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
              const stored = store => Object.fromEntries(Array.from({length:store.length}, (_, i) => {
                const key = store.key(i); return [key, store.getItem(key)];
              }));
              return {parentDenied, url:location.href, html:document.documentElement.outerHTML,
                cookies:document.cookie, storage:[stored(localStorage),stored(sessionStorage)],
                messages:window.fixture.messages, bootstrap:window.__GUL_LIBRARY_BOOTSTRAP__ ?? null,
                bridge:Boolean(window.webkit?.messageHandlers)};
            });
            const values = JSON.stringify(observed).toLowerCase();
            const exposed = [...credentials, '__Host-gul-session', 'X-Gul-CSRF', 'X-Gul-Library-Grant']
              .some(value => values.includes(value.toLowerCase()));
            if (!observed.parentDenied || observed.bootstrap !== null || observed.bridge || exposed ||
                await page.locator('form input[name=secret]').count()) throw Error('isolated renderer probe failed');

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
            if ((await denial.request().allHeaders()).origin !== originOf(observed.url) ||
                ![400, 403].includes(denial.status())) throw Error('Gul API did not reject the renderer POST: ' + denial.status());
            await frame().locator('#gul-api-denial').evaluate(probe => probe.remove());
            return true;
        """, {"grant": grant, "tailnet": tailnet,
              "sandbox": "allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-same-origin allow-top-navigation-by-user-activation"})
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
        run("""
            await page.goto(input.origin + input.base);
            await page.locator('[data-haeryong-mount]').waitFor();
            await page.goto(input.origin + input.base + '/projects');
            await page.getByText('Fixture project',{exact:true}).first().waitFor();
            await page.goto(input.origin + input.base + '/library?q=fixture-legacy-private');
            const row = page.getByTestId('library-document').first();
            await row.getByText('Fixture <b>Library</b>', {exact:true}).waitFor();
            if (await row.locator('b').count() || page.url().includes('fixture-legacy-private')) throw Error('unsafe Library entry');
            await row.getByRole('button',{name:'버전 보기',exact:true}).click();
            await page.waitForURL(u=>u.pathname.endsWith('/versions'));
            await page.goto(input.origin + input.base + input.reader);
            await page.getByText('<strong>fixture note</strong>', {exact:true}).waitFor();
            const link = page.getByRole('link', {name:'Gul 뷰어에서 열기', exact:true});
            await link.waitFor();
            if (await page.evaluate(() => window.fixtureLibraryOpen)) throw Error('native grant before explicit handoff');
            await link.click();
            await page.waitForFunction(() => Boolean(window.fixtureLibraryOpen));
            const handed = await page.evaluate(({path, library}) => {
              const opened = window.fixtureLibraryOpen;
              return opened.path === path && opened.origin === library && /^[A-Za-z0-9_-]{43}$/.test(opened.grant);
            }, input);
            if (!handed) throw Error('wrong scoped native Library handoff');
            return true;
        """, {"origin": info["origin"], "base": base, "reader": READER, "path": scoped_view, "library": info["library"]})
        assert control()["Opens"] == 0, "desktop console pre-opened the renderer"
        grant = desktop_grant(root, port, info, workspace)
        private_values.add(grant)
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
            const r = await page.goto(input.origin + input.view);
            const csp = r.headers()['content-security-policy'];
            if (r.headers()['cache-control'] !== 'no-store' || !csp.includes('frame-src ' + input.renderer) || csp.includes(input.remote)) throw Error('wrong desktop CSP');
            if(await page.evaluate(async()=>{
              await window.inspectLibraryStorage(); return window.consoleAudit.failures;
            })) throw Error('unexpected initial loopback storage');
            return true;
        """, {"origin": info["library"], "grant": grant, "view": scoped_view,
              "renderer": info["render_origins"][0][0], "remote": info["render_origins"][0][1]})
        assert control()["Opens"] == 0, "desktop entry sent Open"
        original_session = open_ready()
        verify_frame_boundary(grant)
        run("""
            await frame().locator('#context').click();
            await page.getByRole('button',{name:'선택 영역으로 이동'}).waitFor();
            await page.getByRole('button',{name:'선택 영역으로 이동'}).click();
            await frame().locator('#region:focus').waitFor();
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
            // Inspect the native navigation intent, then exercise both viewer
            // returns in the original window with a live session.
            const logicalReturn = await frame().locator('#blank').evaluate(link => {
              const open = window.open;
              let target;
              window.open = url => {target = String(url); return null;};
              try {link.click();} finally {window.open = open;}
              return target;
            });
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
              await link.click();
              if ((await close).status() !== 204) throw Error('scoped Library return did not complete Close');
              await page.waitForURL(destination);
              if (page.context().pages().length !== pages) throw Error('Library return opened a window');
            }
            await returnToLibrary(input.session);
            const response = await page.goto(logicalReturn, {timeout:15000});
            if (response.status() !== 200) throw Error('scoped viewer return was denied');
            await page.waitForURL(url=>url.pathname === '/cockpit/library/view' &&
              url.searchParams.get('workspace') === input.workspace &&
              url.searchParams.get('page_query') === 'from=blank' && url.searchParams.get('page_fragment') === 'popup');
            const reopen = page.getByRole('button',{name:'문서 열기',exact:true});
            await reopen.waitFor();
            if(await page.locator('iframe.library-viewer-frame').count()) throw Error('renderer return opened automatically');
            if(await page.evaluate(async()=>{
              await window.inspectLibraryStorage(); return window.consoleAudit.failures;
            })) throw Error('loopback viewer retained private data');
            const opened = page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Open') && r.status() === 201);
            await reopen.click();
            const {session_id:session} = await (await opened).json();
            await page.locator('[data-library-ready]').waitFor();
            await returnToLibrary(session);
            return true;
        """, {"workspace": workspace, "grant": grant, "origin": info["origin"], "library": info["library"], "base": base,
              "session": original_session})
        closed(previous, count=2)

        previous_opens = control()["Opens"]
        run("""
            await page.goto(input.origin + '/settings');
            await page.locator('#login-password').fill(input.password);
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).click();
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).waitFor({state:'hidden'});
            return true;
        """, {"origin": info["tailnet"], "password": info["password"]})
        console_campaign(run, control, info)
        assert control()["Opens"] == previous_opens, "Tailnet console pre-opened the renderer"
        run("""
            const response = await page.goto(input.origin + input.view);
            const csp = response.headers()['content-security-policy'];
            if (!csp.includes('frame-src ' + input.remote) || csp.includes('http://127.0.0.1')) throw Error('wrong Tailnet CSP');
            return true;
        """, {"origin": info["tailnet"], "view": VIEW, "remote": info["render_origins"][0][1]})
        old = control()["Opens"]
        open_ready()
        verify_frame_boundary(grant, tailnet=True)
        proofs = control()["Proofs"]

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
            await frame().locator('#page').click();
            await frame().getByRole('heading', {name:'Artifact second.html'}).waitFor();
            await page.waitForURL(u => u.searchParams.get('page_query') === 'chapter=2' && u.searchParams.get('page_fragment') === 'section');
            await page.evaluate(() => history.back());
            await frame().getByRole('heading', {name:'Artifact index.html'}).waitFor();
            await page.waitForURL(u => u.searchParams.get('page') === 'index.html');
            await frame().getByRole('button', {name:'Submit author form'}).click();
            await frame().getByRole('heading',{name:'Artifact submitted.html'}).waitFor();
            await page.waitForURL(u => u.searchParams.get('page_query') === 'answer=fixture');
            const popup = page.context().waitForEvent('page');
            await frame().locator('#blank').click();
            const tab = await popup;
            await tab.waitForURL(u => u.pathname === '/cockpit/library/view' && u.searchParams.get('document_id') === '10000000-0000-0000-0000-000000000001' &&
              u.searchParams.get('version_id') === '10000000-0000-0000-0000-000000000002' && u.searchParams.get('page_query') === 'from=blank' && u.searchParams.get('page_fragment') === 'popup');
            await tab.getByRole('button',{name:'문서 열기'}).waitFor();
            if (await tab.locator('iframe').count()) throw Error('popup opened automatically');
            await tab.close();
            await frame().locator('#top').click();
            await page.waitForURL(u => u.pathname === '/cockpit/library/view' && u.searchParams.get('page_query') === 'from=top' &&
              u.searchParams.get('version_id') === '10000000-0000-0000-0000-000000000002' && (u.hash === '#top-section' || u.searchParams.get('page_fragment') === 'top-section'));
            await open().waitFor();
            if (await page.locator('iframe').count()) throw Error('top redirect opened automatically');
            return true;
        """)
        counts = control()
        assert counts["Opens"] == old + 1 and counts["Proofs"] == proofs, "page/channel replaced session or remote context reached producer"
        print(f"R1-01 shared Tailnet cookie header observed={counts['SharedCookie']}", flush=True)

        for event in ("document.lifecycle_changed", "restore", "library.invalidated", "restore", "resource.invalidated", "restore", "resync.required", "drop"):
            if event == "restore":
                control(event)
                continue
            open_ready()
            before = control()["Closes"]
            control(event)
            run("""
                await page.getByRole('alert').filter({hasText:'뷰어 연결이 종료되었습니다'}).waitFor();
                await page.locator('iframe.library-viewer-frame').waitFor({state:'detached'});
                await open().waitFor({state:'visible'});
                return true;
            """)
            closed(before)

        # INIT-02 Scenario 4: an unmapped Tailnet version remains downloadable.
        before_unmapped = control()["Opens"]
        run("""
            const mappedView = page.url();
            await page.goto(input.origin + input.view);
            const denied = page.waitForResponse(r => r.url() === input.origin + '/gul.v2.Library/Open' &&
              r.request().method() === 'POST');
            await open().click();
            const refusal = await denied;
            if (refusal.status() !== 403) {
              throw Error('unmapped version did not return its render refusal');
            }
            await page.getByRole('alert').filter({hasText:'Library 문서를 열 수 없습니다.'}).waitFor();
            if (await page.locator('iframe.library-viewer-frame').count()) throw Error('unmapped version rendered inline');

            const attachment = await page.evaluate(async input => {
              const headers = {'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
              const session = await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'});
              headers['X-Gul-CSRF'] = (await session.json()).session.csrfToken;
              const response = await fetch('/gul.v2.Cockpit/Download',{method:'POST',headers,body:JSON.stringify({
                tool:'haeryong',operation:'library-file',arguments:{params:{id:input.version},query:{path:input.file}}
              })});
              return {status:response.status,disposition:response.headers.get('content-disposition'),
                sniff:response.headers.get('x-content-type-options'),text:await response.text()};
            },input);
            if (attachment.status !== 200 || !/^attachment;[ ]*filename=/i.test(attachment.disposition ?? '') ||
                attachment.sniff !== 'nosniff' || attachment.text !== 'fixture unmapped version\\n') throw Error('unmapped attachment regression');
            await page.goto(mappedView);
            return true;
        """, {"origin": info["tailnet"], "version": UNMAPPED, "file": "notes/unmapped.txt",
              "view": VIEW.replace(VERSION, UNMAPPED).replace("index.html","notes%2Funmapped.txt")})
        assert control()["Opens"] == before_unmapped, "unmapped Tailnet version created a render session"

        open_ready()
        previous = control()["Closes"]
        run("""
            await page.getByRole('button',{name:'로그아웃',exact:true}).click();
            await page.locator('#login-password').waitFor();
            const violations=await page.evaluate(async()=>{
              await window.inspectLibraryStorage();
              return window.consoleAudit.failures;
            });
            if(violations) throw Error('logout retained forbidden Library storage');
            return true;
        """)
        closed(previous)
    finally:
        failed = sys.exc_info()[0] is not None
        try:
            cli("close")
        except (AssertionError, subprocess.TimeoutExpired) as error:
            if not failed:
                raise
            print(f"Playwright cleanup: {redact(str(error))}", file=sys.stderr)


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
            if(path==='/gul.v2.Library/Watch'||path==='/gul.v2.Cockpit/Watch') audit.otherWatch++;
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


def console_campaign(run, control, info):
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
        await page.getByTestId('library-read').first().click();
        await page.waitForURL(u=>u.pathname.endsWith('/reader'));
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
        const reviewed=page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Console') &&
          r.request().postDataJSON()?.method==='PUT' && r.request().postDataJSON()?.path?.endsWith('/review'));
        await page.getByRole('button',{name:'검토 시작',exact:true}).click();
        if ((await reviewed).status()!==200) throw Error('Review write was rejected');
        await page.locator('#review-state').filter({hasText:'검토 중'}).waitFor();
        const links=page.getByRole('tab',{name:'Links',exact:true});
        if (!(await links.isVisible())) await page.locator('#reader-context-toggle').click();
        await links.click();
        await page.getByRole('button',{name:'Fixture reference',exact:true}).waitFor();
        await page.getByRole('button',{name:'Fixture backlink',exact:true}).waitFor();
        const close=page.getByRole('button',{name:'문맥 닫기',exact:true});
        if (await close.isVisible()) await close.click();
        await page.waitForTimeout(550);
        await page.getByRole('button',{name:'다시 볼 문서로 표시',exact:true}).click();
        await page.getByRole('button',{name:'다시 볼 문서에서 해제',exact:true}).waitFor();
        await page.waitForTimeout(550);
        await page.getByRole('button',{name:'읽는 위치 저장',exact:true}).click();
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
        await second.locator('[data-haeryong-mount]').waitFor();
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
    previous = run("return page.evaluate(()=>({count:window.consoleAudit.after.length, cursor:window.consoleAudit.after.at(-1)}));")
    invalidations = control("console-terminal-fail")["ConsoleInvalidations"]
    run("""
        await page.waitForFunction(count=>window.consoleAudit.after.length>count,input.count);
        const replayed=await page.evaluate(index=>window.consoleAudit.after[index],input.count);
        if (replayed!==input.cursor) throw Error('replay did not resume from the last acknowledged cursor');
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


def main():
    with tempfile.TemporaryDirectory(prefix="gul-e21-shell-", dir="/tmp") as directory:
        root = pathlib.Path(directory).resolve()
        binary = root / "fixture-host"
        subprocess.run(["bash", "scripts/with-test-go.sh", "go", "build", "-o", str(binary),
                        "./test/acceptance/library/cmd/fixture-host"], cwd=ROOT, check=True)
        port = helpers["free_port"]()
        with subprocess.Popen([str(binary), "--root", str(root), "--port", str(port)], cwd=root,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                              env={**os.environ, "TMPDIR": str(root)}, start_new_session=True) as process:
            try:
                campaign(root, process, helpers["receive"](process), port)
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
        print("Gul Library shell fixture passed", flush=True)


if __name__ == "__main__":
    main()
