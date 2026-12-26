#!/usr/bin/env python3
"""Headless Chromium live-server verifier for Gul E33-T1 INIT-08 acceptance.

Exercises real headless Chrome against the assembled Gul HTTPS server backed by
upgraded isolated Sorage v0.2.0 (EPIC-027) and Haeryong EPIC-015 (headless, no
Web UI / Companion / pairing) daemons:
  - Local desktop ingress (1440x900, local_ingress=true):
      * Sorage Handoffs, Memos, and read-only Channels
      * Haeryong Unified Library & Published Reader
      * Haeryong EPIC-012 Wiki Manager Mac-local view
  - Simulated Tailnet remote phone ingress (390x844, desktop=false, local_ingress=false):
      * Sorage Handoffs, Memos, and read-only Channels
      * Haeryong Remote Full-Page Draft Reader (/rd/ opaque sandbox + loader.js)
      * Haeryong EPIC-012 Wiki Manager remote-blocked notice (0 LibraryManager calls)
      * <ErrorCard> 1:1 request_id correlation with host http.rejected log

Scans DOM, unary HTTP JSON responses, and Watch/SSE stream chunks on BOTH
ingresses for zero leaks of secrets, tokens, cookies, host paths, or private
handle canaries. Fails closed if GUL_TEST_HEADED=1 is set.
"""

import argparse
import base64
import glob
import hashlib
import json
import os
import pathlib
import shutil
import ssl
import struct
import subprocess
import sys
import tempfile
import urllib.parse
import uuid

sys.dont_write_bytecode = True


def find_playwright_cli():
    found = shutil.which("playwright-cli")
    if found:
        return found
    home = pathlib.Path.home()
    candidates = sorted(
        glob.glob(str(home / ".nvm/versions/node/*/bin/playwright-cli")),
        reverse=True,
    )
    for extra in (
        str(home / ".local/share/mise/shims/playwright-cli"),
        "/opt/homebrew/bin/playwright-cli",
        "/usr/local/bin/playwright-cli",
    ):
        candidates.append(extra)
    for cand in candidates:
        if os.path.isfile(cand) and os.access(cand, os.X_OK):
            return cand
    raise AssertionError("playwright-cli not found on PATH or standard Node locations")


PLAYWRIGHT_CLI = find_playwright_cli()


def certificate_spki_pin(host, port):
    certificate = ssl.get_server_certificate((host, port)).encode()
    public = subprocess.run(
        ["openssl", "x509", "-pubkey", "-noout"],
        input=certificate,
        capture_output=True,
        check=True,
    ).stdout
    spki = subprocess.run(
        ["openssl", "pkey", "-pubin", "-outform", "DER"],
        input=public,
        capture_output=True,
        check=True,
    ).stdout
    return base64.b64encode(hashlib.sha256(spki).digest()).decode()


def run_cli(session, config_path, work_dir, *args, timeout=90):
    env = {k: v for k, v in os.environ.items() if k != "GUL_TEST_HEADED"}
    env["TMPDIR"] = str(work_dir)
    cli_bin_dir = str(pathlib.Path(PLAYWRIGHT_CLI).parent)
    env["PATH"] = f"{cli_bin_dir}:{env.get('PATH', '/usr/bin:/bin')}"
    result = subprocess.run(
        [PLAYWRIGHT_CLI, "--config", str(config_path), f"-s={session}", *args],
        cwd=work_dir,
        env=env,
        capture_output=True,
        text=True,
        timeout=timeout,
    )
    if (
        result.returncode != 0
        or "### Error" in result.stdout
        or (args[0] != "close" and result.stdout.strip() == "Session closed")
    ):
        raise AssertionError(
            f"playwright-cli {args[0]} failed (rc={result.returncode}):\n"
            f"STDOUT:\n{result.stdout[:3000]}\nSTDERR:\n{result.stderr[:2000]}"
        )
    return result.stdout


def unpack_result(output):
    marker = "### Result\n"
    idx = output.find(marker)
    if idx < 0:
        raise AssertionError(f"playwright-cli output missing ### Result:\n{output[:1500]}")
    tail = output[idx + len(marker):]
    end = tail.find("\n### ")
    if end >= 0:
        tail = tail[:end]
    return json.loads(tail.strip())


def run_js(session, config_path, work_dir, body, data=None, timeout=180):
    code = (
        "async page => {\n"
        "  page.setDefaultTimeout(20000);\n"
        f"  const input = {json.dumps(data)};\n"
        + body
        + "\n}"
    )
    return unpack_result(run_cli(session, config_path, work_dir, "run-code", code, timeout=timeout))


def make_config(work_dir, tailnet_name, spki_pin, profile_name, viewport):
    user_dir = work_dir / profile_name
    user_dir.mkdir(mode=0o700, exist_ok=True)
    cfg_path = work_dir / f"{profile_name}.playwright.json"
    cfg_path.write_text(json.dumps({
        "browser": {
            "browserName": "chromium",
            "isolated": False,
            "userDataDir": str(user_dir),
            "launchOptions": {
                "channel": "chrome",
                "headless": True,
                "args": [
                    f"--ignore-certificate-errors-spki-list={spki_pin}",
                    "--no-proxy-server",
                    f"--host-resolver-rules=MAP {tailnet_name} 127.0.0.1, EXCLUDE 127.0.0.1, MAP * ~NOTFOUND",
                    "--disable-background-networking",
                    "--disable-sync",
                ],
            },
            "contextOptions": {
                "ignoreHTTPSErrors": True,
                "viewport": viewport,
            },
        },
        "outputDir": str(work_dir / f"{profile_name}-artifacts"),
    }))
    return cfg_path


def verify_png_file(path_obj, expected_w, expected_h):
    raw = path_obj.read_bytes()
    if len(raw) < 24 or raw[:8] != b"\x89PNG\r\n\x1a\n" or raw[12:16] != b"IHDR":
        raise AssertionError(f"invalid PNG header in {path_obj}")
    width, height = struct.unpack(">II", raw[16:24])
    if width < expected_w or height < expected_h:
        raise AssertionError(
            f"PNG {path_obj.name} dimensions {width}x{height} smaller than expected {expected_w}x{expected_h}"
        )
    return {
        "filename": path_obj.name,
        "bytes": len(raw),
        "width": width,
        "height": height,
        "viewport": f"{expected_w}x{expected_h}",
        "sha256": "sha256:" + hashlib.sha256(raw).hexdigest(),
    }


def verify_ingress(work_dir, spec, spki_pin, is_remote, screenshots_dir):
    tailnet_name = spec["tailnet_host"].split(":")[0]
    base_url = f"https://{spec['tailnet_host']}" if is_remote else spec["local_origin"]
    label = "remote" if is_remote else "local"
    viewport = {"width": 390, "height": 844} if is_remote else {"width": 1440, "height": 900}
    session = f"{'r' if is_remote else 'l'}{uuid.uuid4().hex[:4]}"
    cfg_path = make_config(work_dir, tailnet_name, spki_pin, f"p-{label}", viewport)

    try:
        run_cli(session, cfg_path, work_dir, "open", f"{base_url}/", timeout=60)
        result = run_js(
            session,
            cfg_path,
            work_dir,
            r"""
            const forbiddenExact = input.forbidden_secrets || [];
            const forbiddenTokens = [
              'lock-request', 'lock_request', 'request_key', 'grant_id',
              'mutation_key', '"installation_id"', 'Authorization: Bearer'
            ];
            const leaks = [];
            const viewportChecks = [];
            const capturedShots = [];
            const managerRequests = [];
            const recentPaths = [];
            const pageErrors = [];
            const consoleErrors = [];
            const unexpectedHTTPFailures = [];
            let allowIntentional404ErrorCard = false;
            page.on('pageerror', err => pageErrors.push(String(err)));
            page.on('console', msg => {
              if (msg.type() === 'error') {
                const txt = msg.text();
                // Chromium automatically logs network 403/404 fetches to console; HTTP statuses are audited explicitly in page.on('response') below.
                if (txt.startsWith('Failed to load resource:') || txt.includes('/manifest.webmanifest failed, code 404')) return;
                consoleErrors.push(txt);
              }
            });
            let loaderJSObserved = false;
            let loaderJSText = '';
            let publishedReaderVerified = false;
            let draftReaderVerified = false;
            let httpResponsesScanned = 0;
            let streamChunksScanned = 0;
            let streamBytesScanned = 0;
            let settingsDesktop = null;
            let consoleLocalIngress = null;
            let errorCardObserved = null;

            const scanText = (source, text) => {
              if (!text) return;
              for (const secret of forbiddenExact) {
                if (secret && text.includes(secret)) {
                  leaks.push({source, match: 'forbidden_secret'});
                }
              }
              for (const tok of forbiddenTokens) {
                if (text.includes(tok)) {
                  leaks.push({source, match: tok});
                }
              }
            };

            await page.exposeFunction('__e33RecordStreamChunk', (urlPath, chunkText) => {
              streamChunksScanned++;
              streamBytesScanned += chunkText.length;
              scanText('stream:' + urlPath, chunkText);
            });
            await page.addInitScript(() => {
              const origFetch = window.fetch.bind(window);
              window.fetch = async (...args) => {
                const res = await origFetch(...args);
                try {
                  const u = new URL(res.url, location.href);
                  const ct = (res.headers.get('content-type') || '').toLowerCase();
                  if (u.pathname.includes('Watch') || ct.includes('ndjson') || ct.includes('event-stream')) {
                    const clone = res.clone();
                    if (clone.body) {
                      const reader = clone.body.getReader();
                      const dec = new TextDecoder();
                      (async () => {
                        try {
                          for (;;) {
                            const {done, value} = await reader.read();
                            if (done) break;
                            await window.__e33RecordStreamChunk(u.pathname, dec.decode(value, {stream: true}));
                          }
                        } catch {}
                      })();
                    }
                  }
                } catch {}
                return res;
              };
            });

            const pathnameOf = (raw) => {
              const s = String(raw || '').replace(/^[a-z]+:\/\/[^/]*/i, '');
              return s.split('?')[0].split('#')[0];
            };

            if (!input.is_remote && input.library_origin && input.library_grant) {
              await page.addInitScript(({libOrigin, libGrant}) => {
                if (location.origin === libOrigin && location.pathname === '/cockpit/library/view') {
                  Object.defineProperty(window, '__GUL_LIBRARY_BOOTSTRAP__', {value: libGrant, configurable: true});
                }
              }, {libOrigin: input.library_origin, libGrant: input.library_grant});
              await page.route(input.library_origin + '/**', async route => {
                const req = route.request();
                const pathname = pathnameOf(req.url());
                if (req.method() === 'GET' && pathname === '/cockpit/library/view') {
                  const headers = Object.assign({}, req.headers(), {'X-Gul-Library-Grant': input.library_grant});
                  await route.continue({headers});
                  return;
                }
                await route.continue();
              });
            }

            page.on('response', async res => {
              try {
                const pathname = pathnameOf(res.url());
                recentPaths.push(pathname + ':' + res.status());
                if (res.status() >= 400) {
                  const isLoopbackAsset404 = res.status() === 404 && input.library_origin && res.url().startsWith(input.library_origin + '/') &&
                    (pathname === '/manifest.webmanifest' || pathname === '/favicon.ico' || pathname.startsWith('/icons/'));
                  const isExpectedNonDesktopBootstrap403 = !input.is_remote && res.status() === 403 && pathname === '/gul.v2.LibraryPanel/GetBootstrap';
                  const isExpectedMissingDraft404 = allowIntentional404ErrorCard && res.status() === 404 && pathname.startsWith('/gul.v2.Library');
                  if (!isLoopbackAsset404 && !isExpectedNonDesktopBootstrap403 && !isExpectedMissingDraft404) {
                    unexpectedHTTPFailures.push({status: res.status(), path: pathname});
                  }
                }
                if (pathname.startsWith('/gul.v2.LibraryManager/')) {
                  managerRequests.push({path: pathname, status: res.status()});
                }
                if (pathname === '/__haeryong/loader.js' && res.status() === 200) {
                  loaderJSObserved = true;
                  const bodyText = await res.text().catch(() => '');
                  if (bodyText) {
                    loaderJSText = bodyText;
                  }
                }
                if (pathname.startsWith('/gul.v2.')) {
                  const ct = (res.headers()['content-type'] || '').toLowerCase();
                  if (ct.includes('json') && !pathname.includes('Watch')) {
                    const txt = await res.text().catch(() => '');
                    httpResponsesScanned++;
                    scanText('http:' + pathname, txt);
                    if (pathname === '/gul.v2.SettingsService/Get' && res.status() === 200) {
                      try {
                        const doc = JSON.parse(txt);
                        settingsDesktop = Boolean(doc.desktop);
                      } catch {}
                    }
                    if (pathname === '/gul.v2.Library/ConsoleIdentity' && res.status() === 200) {
                      try {
                        const doc = JSON.parse(txt);
                        consoleLocalIngress = Boolean(doc?.data?.local_ingress ?? doc?.local_ingress);
                      } catch {}
                    }
                  }
                }
              } catch {}
            });

            const checkOverflow = async (label) => {
              const m = await page.evaluate(() => ({
                innerWidth: window.innerWidth,
                scrollWidth: document.documentElement.scrollWidth,
                bodyText: document.body ? document.body.innerText : '',
              }));
              scanText('dom:' + label, m.bodyText);
              const overflow = m.scrollWidth - m.innerWidth;
              viewportChecks.push({label, width: m.innerWidth, scrollWidth: m.scrollWidth, overflow});
              if (overflow > 1) {
                throw new Error(`horizontal overflow on ${label}: scrollWidth=${m.scrollWidth} > innerWidth=${m.innerWidth}`);
              }
            };

            const snap = async (filename) => {
              if (!input.screenshots_dir) return;
              const dest = input.screenshots_dir + '/' + filename;
              await page.screenshot({path: dest, fullPage: false});
              capturedShots.push(filename);
            };

            // Reload once so addInitScript fetch tee is active before login.
            await page.goto(input.base_url + '/', {waitUntil: 'domcontentloaded'});
            await page.waitForSelector('#login-password', {timeout: 15000});
            await page.fill('#login-password', input.password);
            await page.click('#login-password ~ button[type="submit"], form button[type="submit"]');
            await page.waitForFunction(() => !document.querySelector('#login-password'), {timeout: 15000});

            // Query SettingsService/Get & Library/ConsoleIdentity deterministically via authenticated fetch.
            const ingressInfo = await page.evaluate(async () => {
              const authRes = await fetch('/gul.v2.AuthService/GetSession', {
                method: 'POST',
                headers: {'Content-Type': 'application/json', 'Connect-Protocol-Version': '1', 'X-Gul-Request': '1'},
                body: '{}',
              });
              const authDoc = await authRes.json();
              const csrf = authDoc?.session?.csrfToken || '';
              const setRes = await fetch('/gul.v2.SettingsService/Get', {
                method: 'POST',
                headers: {'Content-Type': 'application/json', 'Connect-Protocol-Version': '1', 'X-Gul-Request': '1', 'X-Gul-CSRF': csrf},
                body: '{}',
              });
              const setDoc = await setRes.json();
              const cidRes = await fetch('/gul.v2.Library/ConsoleIdentity', {
                method: 'POST',
                headers: {'Content-Type': 'application/json', 'X-Gul-Request': '1', 'X-Gul-CSRF': csrf},
                body: '{}',
              });
              const cidDoc = await cidRes.json();
              return {
                setStatus: setRes.status,
                desktop: Boolean(setDoc.desktop),
                cidStatus: cidRes.status,
                localIngress: Boolean(cidDoc?.data?.local_ingress ?? cidDoc?.local_ingress),
              };
            });
            if (ingressInfo.setStatus !== 200 || ingressInfo.cidStatus !== 200) {
              throw new Error('Unexpected ingress check statuses: ' + JSON.stringify(ingressInfo));
            }
            settingsDesktop = ingressInfo.desktop;
            consoleLocalIngress = ingressInfo.localIngress;
            if (input.is_remote && (settingsDesktop !== false || consoleLocalIngress !== false)) {
              throw new Error('Remote ingress unexpectedly reported desktop or local_ingress=true: ' + JSON.stringify(ingressInfo));
            }
            if (!input.is_remote && consoleLocalIngress !== true) {
              throw new Error('Local ingress expected local_ingress=true: ' + JSON.stringify(ingressInfo));
            }

            const assertZeroAlerts = async (ctxLabel) => {
              const alerts = await page.evaluate(() =>
                Array.from(document.querySelectorAll('.gul-error-card, [role="alert"]'))
                  .map(el => (el.textContent || '').trim())
                  .filter(Boolean)
              );
              if (alerts.length > 0) {
                throw new Error(`Unexpected alert/ErrorCard on ${ctxLabel}: ` + JSON.stringify(alerts));
              }
            };

            // 1. Sorage journeys: Handoffs -> Memos -> Channels
            await page.goto(input.base_url + '/cockpit/handoffs-memos?subview=handoffs', {waitUntil: 'domcontentloaded'});
            await page.waitForFunction(
              title => document.body.innerText.includes(title),
              input.sorage_handoff_title,
              {timeout: 15000},
            );
            await assertZeroAlerts(input.label + '-sorage-handoffs');
            await checkOverflow(input.label + '-sorage-handoffs');
            await snap(input.is_remote ? 'sorage-390x844-remote.png' : 'sorage-1440x900-local.png');

            await page.goto(input.base_url + '/cockpit/handoffs-memos?subview=memos', {waitUntil: 'domcontentloaded'});
            await page.waitForFunction(
              title => document.body.innerText.includes(title),
              input.sorage_memo_title,
              {timeout: 15000},
            );
            await assertZeroAlerts(input.label + '-sorage-memos');
            await checkOverflow(input.label + '-sorage-memos');

            await page.goto(input.base_url + '/cockpit/handoffs-memos?subview=channels', {waitUntil: 'domcontentloaded'});
            await page.waitForFunction(
              title => document.body.innerText.includes(title),
              input.sorage_channel_title,
              {timeout: 15000},
            );
            await assertZeroAlerts(input.label + '-sorage-channels');
            await checkOverflow(input.label + '-sorage-channels');

            const waitForRenderedIframe = async (ctxLabel, urlPrefix, expectedText) => {
              const selector = 'iframe[sandbox="allow-scripts allow-forms allow-popups"]';
              await page.waitForSelector(selector, {timeout: 15000});
              await page.waitForFunction(
                ({sel, pref}) => {
                  const iframe = document.querySelector(sel);
                  return iframe && (iframe.getAttribute('src') || '').includes(pref);
                },
                {sel: selector, pref: urlPrefix},
                {timeout: 15000},
              );
              let rendered = false;
              for (let i = 0; i < 60; i++) {
                for (const fr of page.frames()) {
                  if ((fr.url() || '').includes(urlPrefix)) {
                    const txt = await fr.evaluate(() => document.body ? document.body.innerText : '').catch(() => '');
                    if (txt && txt.includes(expectedText)) {
                      rendered = true;
                      break;
                    }
                  }
                }
                if (rendered) break;
                await page.waitForTimeout(250);
              }
              if (!rendered) {
                const bodyDiag = await page.evaluate(() => (document.body ? document.body.innerText : '').slice(0, 400)).catch(() => '');
                throw new Error(`Sandboxed iframe did not render expected text ${JSON.stringify(expectedText)} on ${ctxLabel}; body=${JSON.stringify(bodyDiag)}`);
              }
              await assertZeroAlerts(ctxLabel);
            };

            // 2. Haeryong Library / Published Reader (local desktop Library origin) + Remote Published & Draft Reader (remote)
            if (!input.is_remote) {
              await page.goto(input.base_url + '/cockpit/library', {waitUntil: 'domcontentloaded'});
              await page.waitForFunction(
                title => document.body.innerText.includes(title),
                input.haeryong_doc_title,
                {timeout: 15000},
              );
              await assertZeroAlerts('local-library-catalog');
              await checkOverflow('local-library-catalog');

              // Open real Gul React Published Reader on Desktop Library origin (http://127.0.0.1:<libPort>/cockpit/library/view?...)
              // Wait directly for first-open sandboxed iframe with zero retry-button masking.
              const localReaderURL = input.library_origin + '/cockpit/library/view?document_id=' +
                encodeURIComponent(input.haeryong_doc_id) + '&version_id=' +
                encodeURIComponent(input.haeryong_ver_id) + '&page=index.html';
              await page.goto(localReaderURL, {waitUntil: 'domcontentloaded'});
              await waitForRenderedIframe('local-published-reader', '/r/', input.expected_doc_text);
              publishedReaderVerified = true;
              await checkOverflow('local-published-reader');
              await snap('library-reader-1440x900-local.png');
            } else {
              // Remote Published Reader (/r/)
              const remoteReaderURL = input.base_url + '/cockpit/library/reader?document_id=' +
                encodeURIComponent(input.haeryong_doc_id) + '&version_id=' +
                encodeURIComponent(input.haeryong_ver_id) + '&page=index.html';
              await page.goto(remoteReaderURL, {waitUntil: 'domcontentloaded'});
              await waitForRenderedIframe('remote-published-reader', '/r/', input.expected_doc_text);
              publishedReaderVerified = true;
              await checkOverflow('remote-published-reader');

              // Allow BrowserBoundary's read/mutation token buckets to refill cleanly between Readers.
              await page.waitForTimeout(5500);

              // Remote Draft Reader (/rd/)
              const draftURL = input.base_url + '/cockpit/library/drafts/' + encodeURIComponent(input.haeryong_draft_id);
              await page.goto(draftURL, {waitUntil: 'domcontentloaded'});
              await waitForRenderedIframe('remote-draft-reader', '/rd/', input.expected_doc_text);
              draftReaderVerified = true;
              await checkOverflow('remote-draft-reader');
              await snap('draft-reader-390x844-remote.png');
            }

            // 3. Haeryong EPIC-012 Wiki Manager (/cockpit/library/wiki)
            const beforeWikiMgrCount = managerRequests.length;
            await page.goto(input.base_url + '/cockpit/library/wiki', {waitUntil: 'domcontentloaded'});
            const wantState = input.is_remote ? 'remote-blocked' : 'local';
            await page.waitForSelector(`[data-wiki-manager-state="${wantState}"]`, {timeout: 15000});
            if (!input.is_remote) {
              for (let i = 0; i < 60 && managerRequests.length === beforeWikiMgrCount; i++) {
                await page.waitForTimeout(250);
              }
            } else {
              await page.waitForTimeout(1000);
            }
            const wikiMgrCalls = managerRequests.slice(beforeWikiMgrCount);
            if (input.is_remote && wikiMgrCalls.length !== 0) {
              throw new Error('Remote Wiki Manager unexpectedly called LibraryManager endpoints: ' + JSON.stringify(wikiMgrCalls));
            }
            if (!input.is_remote && wikiMgrCalls.length === 0) {
              const wikiText = await page.locator('[data-wiki-manager-state="local"]').innerText().catch(() => '');
              throw new Error('Local Wiki Manager did not query LibraryManager endpoints; paths=' + JSON.stringify(recentPaths.slice(-25)) + ' errs=' + JSON.stringify(consoleErrors.slice(-10)) + ' dom=' + JSON.stringify(wikiText.slice(0, 300)));
            }
            await assertZeroAlerts(input.label + '-wiki-manager');
            await checkOverflow(input.label + '-wiki-manager');
            await snap(input.is_remote ? 'wiki-manager-390x844-remote.png' : 'wiki-manager-1440x900-local.png');

            // 4. On remote, trigger a real <ErrorCard> 404 rejection and capture observed request_id for 1:1 gul.log correlation!
            if (input.is_remote) {
              allowIntentional404ErrorCard = true;
              const missingDraftURL = input.base_url + '/cockpit/library/drafts/00000000-0000-4000-8000-000000000000';
              const observedErrors = [];
              const respListener = async res => {
                try {
                  const pathname = pathnameOf(res.url());
                  if (pathname.startsWith('/gul.v2.Library') && res.status() >= 400) {
                    let reqID = res.headers()['x-request-id'] || '';
                    if (!reqID) {
                      const txt = await res.text().catch(() => '');
                      const j = JSON.parse(txt);
                      reqID = j.request_id || j.error?.request_id || '';
                    }
                    if (reqID) {
                      observedErrors.push({status: res.status(), request_id: reqID, path: pathname});
                    }
                  }
                } catch {}
              };
              page.on('response', respListener);
              await page.goto(missingDraftURL, {waitUntil: 'domcontentloaded'});
              await page.waitForSelector('.gul-error-card', {timeout: 15000});
              const alertText = await page.locator('.gul-error-card').first().textContent() || '';
              page.off('response', respListener);
              const matched = observedErrors.find(e => alertText.includes(e.request_id)) || observedErrors[0] || {status: 0, request_id: ''};
              errorCardObserved = {
                status: matched.status,
                request_id: matched.request_id,
                alert_has_request_id: Boolean(matched.request_id && alertText.includes(matched.request_id)),
                alert_has_status: alertText.includes(String(matched.status)),
                alert_length: alertText.length,
              };
              if (!errorCardObserved.status || !errorCardObserved.request_id || !errorCardObserved.alert_has_request_id) {
                throw new Error('Failed to observe 404 request_id inside .gul-error-card on missing draft: ' + JSON.stringify({errorCardObserved, observedErrors, alertText: alertText.slice(0, 200)}));
              }
            }

            if (pageErrors.length > 0 || consoleErrors.length > 0 || unexpectedHTTPFailures.length > 0) {
              throw new Error(`Unexpected browser errors on ${input.label}: pageErrors=${JSON.stringify(pageErrors)} consoleErrors=${JSON.stringify(consoleErrors)} unexpectedHTTPFailures=${JSON.stringify(unexpectedHTTPFailures)}`);
            }
            if (leaks.length > 0) {
              throw new Error('Detected sensitive leaks in browser traffic/DOM: ' + JSON.stringify(leaks));
            }
            const userAgent = await page.evaluate(() => navigator.userAgent);
            return {
              label: input.label,
              is_remote: input.is_remote,
              viewport: input.viewport,
              user_agent: userAgent,
              desktop_authority: settingsDesktop,
              console_local_ingress: consoleLocalIngress,
              wiki_manager_state: wantState,
              wiki_manager_calls: wikiMgrCalls.length,
              published_reader_verified: publishedReaderVerified,
              draft_reader_verified: draftReaderVerified,
              loader_js_observed: loaderJSObserved,
              loader_js_text: loaderJSText,
              http_responses_scanned: httpResponsesScanned,
              stream_chunks_scanned: streamChunksScanned,
              stream_bytes_scanned: streamBytesScanned,
              viewport_checks: viewportChecks,
              captured_shots: capturedShots,
              error_card: errorCardObserved,
              leaks: leaks.length,
            };
            """,
            data={
                "base_url": base_url,
                "label": label,
                "is_remote": is_remote,
                "viewport": viewport,
                "password": spec["password"],
                "sorage_handoff_title": spec["sorage_handoff_title"],
                "sorage_memo_title": spec["sorage_memo_title"],
                "sorage_channel_title": spec["sorage_channel_title"],
                "haeryong_doc_title": spec["haeryong_doc_title"],
                "haeryong_doc_id": spec["haeryong_doc_id"],
                "haeryong_ver_id": spec["haeryong_ver_id"],
                "haeryong_draft_id": spec["haeryong_draft_id"],
                "library_origin": spec.get("library_origin", ""),
                "library_grant": spec.get("library_grant", ""),
                "expected_doc_text": spec.get("expected_doc_text", "E33 INIT08 Live Document"),
                "forbidden_secrets": spec.get("forbidden_secrets", []),
                "screenshots_dir": str(screenshots_dir) if screenshots_dir else "",
            },
            timeout=180,
        )
        # Verify exact cryptographic SHA-256 of /__haeryong/loader.js in Python on BOTH local and remote!
        expected_loader_sha = "d310fd58b634eb69cff6bde91f21d364b18e3c0cd6932a8f304c9e0b2bc7f955"
        loader_body = result.pop("loader_js_text", "")
        if not result.get("loader_js_observed") or not loader_body:
            raise AssertionError(f"{label}: /__haeryong/loader.js was not observed with body")
        actual_loader_sha = hashlib.sha256(loader_body.encode("utf-8")).hexdigest()
        if actual_loader_sha != expected_loader_sha:
            raise AssertionError(f"{label}: /__haeryong/loader.js sha256={actual_loader_sha}, want {expected_loader_sha}")
        result["loader_js_sha256"] = "sha256:" + actual_loader_sha
        result["loader_js_sha_ok"] = True
        if screenshots_dir:
            verified_shots = []
            for name in result["captured_shots"]:
                verified_shots.append(
                    verify_png_file(pathlib.Path(screenshots_dir) / name, viewport["width"], viewport["height"])
                )
            result["verified_screenshots"] = verified_shots
        return result
    finally:
        try:
            run_cli(session, cfg_path, work_dir, "close", timeout=20)
        except Exception:
            pass


def main():
    if os.environ.get("GUL_TEST_HEADED") == "1":
        raise SystemExit("GUL_TEST_HEADED=1 is forbidden in headless E33-T1 browser verification")
    parser = argparse.ArgumentParser()
    parser.add_argument("--spec", required=True)
    parser.add_argument("--out", required=True)
    parser.add_argument("--screenshots-dir", default="")
    args = parser.parse_args()

    spec = json.loads(pathlib.Path(args.spec).read_text())
    parsed = urllib.parse.urlparse(spec["local_origin"])
    spki_pin = certificate_spki_pin(parsed.hostname, parsed.port)
    screenshots_dir = pathlib.Path(args.screenshots_dir) if args.screenshots_dir else None
    if screenshots_dir:
        screenshots_dir.mkdir(parents=True, exist_ok=True)

    # Short /tmp path keeps playwright-cli UDS socket <= 103 bytes on macOS.
    work_dir = pathlib.Path(tempfile.mkdtemp(prefix="e33pw-", dir="/tmp")).resolve()
    os.chmod(work_dir, 0o700)
    try:
        local_res = verify_ingress(work_dir, spec, spki_pin, False, screenshots_dir)
        remote_res = verify_ingress(work_dir, spec, spki_pin, True, screenshots_dir)
        report = {
            "schema": "gul.e33-t1-browser/v1",
            "headless": True,
            "physical_handset": "unverified",
            "remote_mechanism": "simulated_tailnet_loopback_serve_fixture",
            "local": local_res,
            "remote": remote_res,
        }
        pathlib.Path(args.out).write_text(json.dumps(report, indent=2) + "\n")
    finally:
        shutil.rmtree(work_dir, ignore_errors=True)


if __name__ == "__main__":
    main()
