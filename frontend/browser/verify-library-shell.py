#!/usr/bin/env python3
"""Exercise the checked Library shell against Gul and two real fixture origins."""
import base64
import http.client
import json
import os
import pathlib
import re
import runpy
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlencode

ROOT = pathlib.Path(__file__).resolve().parents[2]
sys.dont_write_bytecode = True
helpers = runpy.run_path(str(ROOT / "frontend/browser/verify-v2-acceptance.py"))
VIEW = "/cockpit/library/view?" + urlencode({"document_id": "fixture-doc", "version_id": "fixture-v1", "page": "index.html"})


def desktop_grant(root, port, info):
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
        conn.request("POST", "/gul.v2.Library/Grant", "{}", headers)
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

    def closed(previous):
        deadline = time.monotonic() + 6
        while time.monotonic() < deadline:
            if control()["Closes"] > previous:
                return
            time.sleep(0.1)
        raise AssertionError("producer did not acknowledge Close")

    def open_ready():
        run("""
            const watch = page.waitForResponse(r => r.url().endsWith('/gul.v2.Library/Watch') && r.status() === 200);
            await open().click(); await watch; await ready();
            return true;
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
        cli("snapshot")
        private_values.add(info["desktop"])
        run("""
            await page.addInitScript(({origin, desktop}) => {
              if (location.origin !== origin) return;
              Object.defineProperty(window, '__GUL_NATIVE_BOOTSTRAP__', {value:{desktopCredential:desktop}, configurable:true});
              window.webkit = {messageHandlers:{gulLibraryOpen:{postMessage: value => { window.fixtureLibraryOpen = value; }}}};
            }, input);
            await page.goto(input.origin + '/cockpit/library');
            await page.locator('#login-password').fill(input.password);
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).click();
            const documentRow = page.getByRole('button', {name:'Fixture <b>Library</b>', exact:true});
            await documentRow.waitFor();
            if (await documentRow.locator('b').count()) throw Error('document title became markup');
            await documentRow.click();
            await page.getByText('메모', {exact:true}).click();
            await page.getByText('<strong>fixture note</strong>', {exact:true}).waitFor();
            await page.getByRole('link', {name:'뷰어로 이동', exact:true}).waitFor();
            if (await page.evaluate(() => window.fixtureLibraryOpen)) throw Error('native grant before explicit handoff');
            return true;
        """, {"origin": info["origin"], "desktop": info["desktop"], "password": info["password"]})
        assert control()["Opens"] == 0, "desktop Library frame pre-opened the renderer"
        run("""
            await page.getByRole('link', {name:'뷰어로 이동', exact:true}).click();
            await page.waitForFunction(() => Boolean(window.fixtureLibraryOpen));
            const handed = await page.evaluate(({path, origin}) => {
              const opened = window.fixtureLibraryOpen;
              return opened.path === path && opened.origin === origin && /^[A-Za-z0-9_-]{43}$/.test(opened.grant);
            }, input);
            if (!handed) throw Error('wrong native Library handoff');
            return true;
        """, {"path": VIEW, "origin": info["library"]})
        assert control()["Opens"] == 0, "desktop handoff pre-opened the renderer"
        grant = desktop_grant(root, port, info)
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
            return true;
        """, {"origin": info["library"], "grant": grant, "view": VIEW,
              "renderer": info["render_origins"][0][0], "remote": info["render_origins"][0][1]})
        assert control()["Opens"] == 0, "desktop entry sent Open"
        open_ready()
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
            const response = page.waitForResponse(r => r.url() === input + '/settings' && r.request().isNavigationRequest());
            await page.getByRole('link', {name:'설정'}).click();
            const csp = (await response).headers()['content-security-policy'];
            if (!csp.includes("form-action 'none'") || csp.includes('frame-src')) throw Error('Settings retained viewer CSP');
            return true;
        """, info["origin"])
        closed(previous)

        previous_opens = control()["Opens"]
        run("""
            await page.goto(input.origin + '/cockpit/library');
            await page.locator('#login-password').fill(input.password);
            await page.getByRole('button', {name:'Gul에 로그인', exact:true}).click();
            await page.getByRole('button', {name:'Fixture <b>Library</b>', exact:true}).click();
            await page.getByRole('link', {name:'뷰어로 이동', exact:true}).waitFor();
            await page.getByLabel('문서 검색').fill('fixture');
            await page.getByRole('button', {name:'검색', exact:true}).click();
            const snippet = page.getByText('<em>fixture search</em>', {exact:true});
            await snippet.waitFor();
            if (await snippet.locator('em').count()) throw Error('search excerpt became markup');
            return true;
        """, {"origin": info["tailnet"], "password": info["password"]})
        assert control()["Opens"] == previous_opens, "Tailnet Library frame pre-opened the renderer"
        run("""
            const navigation = page.waitForResponse(r => r.request().isNavigationRequest() && r.url() === input.origin + input.view);
            await page.getByRole('link', {name:'뷰어로 이동', exact:true}).click();
            const csp = (await navigation).headers()['content-security-policy'];
            if (!csp.includes('frame-src ' + input.remote) || csp.includes('http://127.0.0.1')) throw Error('wrong Tailnet CSP');
            await open().waitFor();
            await page.evaluate(() => history.replaceState(null, '', '#stale-csp-fragment'));
            return true;
        """, {"origin": info["tailnet"], "view": VIEW, "remote": info["render_origins"][0][1]})
        assert control()["Opens"] == previous_opens, "Tailnet handoff pre-opened the renderer"
        old = control("rotate")["Opens"]
        run("""
            const hasStaleFragment = () => {
              const url = page.url();
              return url.slice(url.indexOf('#')) === '#stale-csp-fragment';
            };
            if (!hasStaleFragment()) throw Error('stale CSP regression needs a fragment');
            const navigation = page.waitForResponse(r => r.request().isNavigationRequest() && r.url().includes('/cockpit/library/view'));
            await open().click();
            const csp = (await navigation).headers()['content-security-policy'];
            if (!csp.includes('frame-src ' + input.newer) || csp.includes(input.older)) throw Error('stale CSP survived reload');
            await open().waitFor();
            if (!hasStaleFragment() || await page.locator('iframe').count()) throw Error('reload lost fragment or opened automatically');
            return true;
        """, {"newer": info["render_origins"][1][1], "older": info["render_origins"][0][1]})
        assert control()["Opens"] == old, "stale document called upstream Open"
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
            await tab.waitForURL(u => u.pathname === '/cockpit/library/view' && u.searchParams.get('document_id') === 'fixture-doc' &&
              u.searchParams.get('version_id') === 'fixture-v1' && u.searchParams.get('page_query') === 'from=blank' && u.searchParams.get('page_fragment') === 'popup');
            await tab.getByRole('button',{name:'문서 열기'}).waitFor();
            if (await tab.locator('iframe').count()) throw Error('popup opened automatically');
            await tab.close();
            await frame().locator('#top').click();
            await page.waitForURL(u => u.pathname === '/cockpit/library/view' && u.searchParams.get('page_query') === 'from=top' &&
              u.searchParams.get('version_id') === 'fixture-v1' && (u.hash === '#top-section' || u.searchParams.get('page_fragment') === 'top-section'));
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
            const selectUnmapped = async () => {
              await page.goto(input.origin + '/cockpit/library');
              await page.getByRole('button', {name:'Fixture <b>Library</b>', exact:true}).click();
              const versionPicker = page.getByRole('combobox')
                .filter({has:page.locator('option[value="' + input.version + '"]')});
              await versionPicker.selectOption({value:input.version});
            };
            await selectUnmapped();
            const unmappedLink = page.getByRole('link', {name:'뷰어로 이동', exact:true})
              .and(page.locator('a[href*="version_id=' + input.version + '"]'));
            await unmappedLink.click();
            const denied = page.waitForResponse(r => r.url() === input.origin + '/gul.v2.Library/Open' &&
              r.request().method() === 'POST');
            await open().click();
            const refusal = await denied;
            if (refusal.status() !== 403) {
              throw Error('unmapped version did not return its render refusal');
            }
            await page.getByRole('alert').filter({hasText:'Library 문서를 열 수 없습니다.'}).waitFor();
            if (await page.locator('iframe.library-viewer-frame').count()) throw Error('unmapped version rendered inline');

            await selectUnmapped();
            await page.getByText('판본 파일', {exact:true}).click();
            const downloadButton = page.getByRole('listitem').filter({hasText:input.file})
              .getByRole('button', {name:'다운로드', exact:true});
            const attachment = page.waitForResponse(r => r.url() === input.origin + '/gul.v2.Cockpit/Download' &&
              r.request().method() === 'POST');
            const saved = page.waitForEvent('download');
            await downloadButton.click();
            const response = await attachment;
            const headers = response.headers();
            if (response.status() !== 200 || !/^attachment;[ ]*filename=/i.test(headers['content-disposition'] ?? '') ||
                headers['x-content-type-options'] !== 'nosniff') throw Error('unmapped file lacked attachment protection');
            if ((await saved).suggestedFilename() !== input.file.split('/').pop() ||
                await page.locator('iframe.library-viewer-frame').count()) throw Error('unmapped file did not download as an attachment');
            await page.goto(mappedView);
            return true;
        """, {"origin": info["tailnet"], "version": "fixture-unmapped", "file": "notes/unmapped.txt"})
        assert control()["Opens"] == before_unmapped, "unmapped Tailnet version created a render session"

        open_ready()
        previous = control()["Closes"]
        run("""
            await page.getByRole('button',{name:'로그아웃',exact:true}).click();
            await page.locator('#login-password').waitFor();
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


def main():
    with tempfile.TemporaryDirectory(prefix="gul-library-", dir="/tmp") as directory:
        root = pathlib.Path(directory).resolve()
        binary = root / "fixture-host"
        subprocess.run(["bash", "scripts/with-test-go.sh", "go", "build", "-o", str(binary),
                        "./test/acceptance/library/cmd/fixture-host"], cwd=ROOT, check=True)
        port = helpers["free_port"]()
        with subprocess.Popen([str(binary), "--root", str(root), "--port", str(port)], cwd=root,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                              env={**os.environ, "TMPDIR": str(root)}) as process:
            try:
                campaign(root, process, helpers["receive"](process), port)
            finally:
                if process.poll() is None:
                    process.stdin.write("stop\n")
                    process.stdin.flush()
                    process.wait(timeout=15)
            assert process.returncode == 0, "fixture host exited unsuccessfully"
        print("Gul Library shell fixture passed", flush=True)


if __name__ == "__main__":
    main()
