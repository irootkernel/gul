#!/usr/bin/env python3
"""Headless Chromium live-server verifier for E31-T2 assembled INIT-07 acceptance.

Drives real headless Chrome/Chromium against the LIVE assembled Gul HTTPS server
backed by ALL 8 pinned isolated producer binaries (ZERO Phase 1 fixtures):
  Dolgorae 2e5235a3, Podway v0.2.20, Gaori CTXRF, Sorage EPIC-028,
  Sanho v0.2.11, Mulgae EPIC-022, Haepari v0.1.2, Haeryong K10.

Verifies:
  - 4 unified-shell viewports with scrollWidth <= innerWidth & bounded PNG captures:
      * Mac-local ingress (local_ingress=true): 1440x900 & 1280x900
      * Simulated Tailnet remote ingress (local_ingress=false, desktop=false):
        834x1194 & 390x844
  - E30-FB-001: scans DOM + unary HTTP JSON + ALL streaming Watch/SSE chunks via
    an addInitScript fetch tee + page.exposeFunction collector on BOTH ingresses
    for zero handle leaks.
  - E30-FB-002: checks proto3 JSON `desktop` (not `desktopAuthority`), places
    Playwright temp dirs strictly under harness TMPDIR, holds a >=35s browser-open
    idle window, and emits producer-level marker callbacks for browser_idle_35s,
    browser_tab_switch, and browser_reload.

Fails closed if GUL_TEST_HEADED=1 is set.
"""

import argparse
import base64
import hashlib
import json
import os
import pathlib
import ssl
import struct
import subprocess
import sys
import tempfile
import urllib.parse
import urllib.request
import uuid

sys.dont_write_bytecode = True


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
    result = subprocess.run(
        ["playwright-cli", "--config", str(config_path), f"-s={session}", *args],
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


def make_config(work_dir, tailnet_name, spki_pin, profile_name):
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
                "viewport": {"width": 1440, "height": 900},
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


def notify_marker(marker_url, action, name):
    if not marker_url:
        return
    url = f"{marker_url.rstrip('/')}/window/{action}?name={urllib.parse.quote(name)}"
    req = urllib.request.Request(url, method="POST", data=b"")
    with urllib.request.urlopen(req, timeout=10) as resp:
        if resp.status != 200:
            raise AssertionError(f"marker {action} {name} returned HTTP {resp.status}")


def verify_ingress(work_dir, spec, spki_pin, is_remote, screenshots_dir, marker_url):
    tailnet_name = spec["tailnet_host"].split(":")[0]
    base_url = f"https://{spec['tailnet_host']}" if is_remote else spec["local_origin"]
    label = "remote" if is_remote else "local"
    # Keep session name short so playwright-cli daemon socket stays strictly <= 103B on macOS.
    session = f"{'r' if is_remote else 'l'}{uuid.uuid4().hex[:4]}"
    cfg_path = make_config(work_dir, tailnet_name, spki_pin, f"p-{label}")
    initial_vp = {"width": 834, "height": 1194} if is_remote else {"width": 1440, "height": 900}

    try:
        run_cli(session, cfg_path, work_dir, "open", f"{base_url}/", timeout=60)
        result = run_js(
            session,
            cfg_path,
            work_dir,
            r"""
            const forbiddenExact = input.concrete_handles || [];
            const forbiddenTokens = [
              'lock-request', 'lock_request', 'request_key', 'grant_id',
              'mutation_key', '"scope_id"', '"installation_id"'
            ];
            const netEvents = [];
            const corrEvents = [];
            const handleLeaks = [];
            const viewportChecks = [];
            const capturedShots = [];
            let streamOpens = 0;
            let streamChunksScanned = 0;
            let streamBytesScanned = 0;
            let httpResponsesScanned = 0;
            const streamTails = new Map();

            const scanText = (source, text, isLibraryConsole) => {
              if (!text) return;
              for (const secret of forbiddenExact) {
                if (secret && text.includes(secret)) {
                  handleLeaks.push(`${source}: concrete secret leaked`);
                }
              }
              const lower = text.toLowerCase();
              for (const tok of forbiddenTokens) {
                if (lower.includes(tok)) {
                  handleLeaks.push(`${source}: forbidden token ${tok}`);
                }
              }
              if (isLibraryConsole) {
                try {
                  const parsed = JSON.parse(text);
                  if (parsed && parsed.data && JSON.stringify(parsed.data).toLowerCase().includes('"request_id"')) {
                    handleLeaks.push(`${source}: request_id inside Library.Console .data`);
                  }
                } catch {}
              } else if (lower.includes('"request_id"')) {
                handleLeaks.push(`${source}: forbidden request_id`);
              }
            };

            // E30-FB-001: Expose Node-side stream chunk collector that survives goto/reload,
            // and install fetch tee via addInitScript + immediate page.evaluate.
            await page.exposeFunction('__gulE31StreamOpen', (path) => {
              streamOpens += 1;
              streamTails.set(path, '');
            });
            await page.exposeFunction('__gulE31StreamChunk', (path, chunkText) => {
              const raw = chunkText || '';
              streamChunksScanned += 1;
              streamBytesScanned += raw.length;
              // L2: prepend rolling 256-char tail so handle tokens straddling chunk boundaries are caught.
              const prevTail = streamTails.get(path) || '';
              const combined = prevTail + raw;
              scanText(`stream:${path}`, combined, false);
              streamTails.set(path, combined.slice(-256));
            });

            const installStreamTee = () => {
              if (window.__gulE31FetchPatched) return;
              window.__gulE31FetchPatched = true;
              const origFetch = window.fetch.bind(window);
              window.fetch = async (...args) => {
                const resp = await origFetch(...args);
                try {
                  const reqUrl = typeof args[0] === 'string'
                    ? args[0]
                    : (args[0] && typeof args[0].url === 'string' ? args[0].url : (resp.url || ''));
                  const parsed = new URL(reqUrl, location.origin);
                  const path = parsed.pathname || '';
                  const ct = (resp.headers.get('content-type') || '').toLowerCase();
                  const isWatchOrStream = path === '/gul.v2.Cockpit/Watch' ||
                    ct.includes('text/event-stream') ||
                    ct.includes('ndjson') ||
                    ct.includes('jsonl') ||
                    ct.includes('stream');
                  if (path.startsWith('/gul.v2.') && isWatchOrStream && resp.body) {
                    const cloned = resp.clone();
                    if (typeof window.__gulE31StreamOpen === 'function') {
                      window.__gulE31StreamOpen(path).catch(() => {});
                    }
                    const reader = cloned.body.getReader();
                    const decoder = new TextDecoder();
                    (async () => {
                      try {
                        while (true) {
                          const { done, value } = await reader.read();
                          if (done) break;
                          const chunk = decoder.decode(value, { stream: true });
                          if (chunk && typeof window.__gulE31StreamChunk === 'function') {
                            await window.__gulE31StreamChunk(path, chunk);
                          }
                        }
                        const tail = decoder.decode();
                        if (tail && typeof window.__gulE31StreamChunk === 'function') {
                          await window.__gulE31StreamChunk(path, tail);
                        }
                      } catch {}
                    })();
                  }
                } catch {}
                return resp;
              };
            };

            await page.addInitScript(installStreamTee);
            await page.evaluate(installStreamTee);

            page.on('response', async (resp) => {
              try {
                const url = resp.url();
                if (!url.startsWith(input.base_url)) return;
                const path = url.slice(input.base_url.length).split('?')[0].split('#')[0];
                if (!path.startsWith('/gul.v2.')) return;
                const entry = { path, status: resp.status(), ts: Date.now() };
                netEvents.push(entry);
                if (path === '/gul.v2.Cockpit/GetCorrelationLinks') {
                  corrEvents.push(entry);
                }
                const ct = (resp.headers()['content-type'] || '').toLowerCase();
                const isStream = path === '/gul.v2.Cockpit/Watch' ||
                  ct.includes('event-stream') || ct.includes('ndjson') || ct.includes('stream');
                if (!isStream && ct.includes('json')) {
                  try {
                    const body = await resp.text();
                    httpResponsesScanned += 1;
                    scanText(`http:${path}`, body, path === '/gul.v2.Library/Console');
                  } catch {}
                }
              } catch {}
            });

            const checkViewportAndShot = async (stage, width, height, shotName) => {
              const metrics = await page.evaluate(() => ({
                innerWidth: window.innerWidth,
                innerHeight: window.innerHeight,
                scrollWidth: document.documentElement.scrollWidth,
              }));
              const overflow = metrics.scrollWidth > metrics.innerWidth;
              viewportChecks.push({ stage, width, height, ...metrics, overflow });
              if (overflow) {
                throw new Error(`Horizontal overflow at ${stage} (${width}x${height}): scrollWidth=${metrics.scrollWidth} > innerWidth=${metrics.innerWidth}`);
              }
              if (input.screenshots_dir && shotName) {
                const outPath = `${input.screenshots_dir}/${shotName}`;
                await page.screenshot({ path: outPath, fullPage: false });
                capturedShots.push({ stage, shotName, outPath, expectedW: width, expectedH: height });
              }
            };

            const assertNoErrorCard = async (stage) => {
              const count = await page.locator('.gul-error-card, [role="alert"]').count();
              if (count > 0) {
                const txt = await page.locator('.gul-error-card, [role="alert"]').first().innerText();
                throw new Error(`Unexpected ErrorCard/alert at ${stage}: ${txt}`);
              }
            };

            const scanDOM = async (stage) => {
              const html = await page.evaluate(() => document.body.innerHTML);
              scanText(`dom:${stage}`, html, false);
            };

            const callMarker = async (action, name) => {
              if (!input.marker_url) return;
              const resp = await page.request.post(
                `${input.marker_url.replace(/\/$/, '')}/window/${action}?name=${encodeURIComponent(name)}`
              );
              if (!resp.ok()) {
                throw new Error(`marker ${action} ${name} HTTP ${resp.status()}`);
              }
            };

            const runAll = async () => {
              // 1. Authenticate via real login form / AuthService on this ingress.
              const pwInput = page.locator('input[type="password"]');
              if (await pwInput.count() > 0) {
                await pwInput.fill(input.password);
                await page.locator('button[type="submit"]').click();
                await page.waitForFunction(() => document.querySelectorAll('input[type="password"]').length === 0, { timeout: 15000 });
              }

              // Capture browser metadata & verify ingress classification via real SettingsService/Get + ListWorktrees.
              // E30-FB-002: Strictly read proto3 JSON `desktop` (not `desktopAuthority`)!
              const browserUA = await page.evaluate(() => navigator.userAgent);
              const ingressInfo = await page.evaluate(async (wsId) => {
                const res = await fetch('/gul.v2.AuthService/GetSession', {
                  method: 'POST',
                  headers: {
                    'Content-Type': 'application/json',
                    'Connect-Protocol-Version': '1',
                    'X-Gul-Request': '1',
                  },
                  body: '{}',
                });
                const authBody = await res.json();
                const token = authBody?.session?.csrfToken || '';
                const wtRes = await fetch('/gul.v2.Cockpit/ListWorktrees', {
                  method: 'POST',
                  headers: {
                    'Content-Type': 'application/json',
                    'X-Gul-Request': '1',
                    'X-Gul-CSRF': token,
                  },
                  body: JSON.stringify({ tool: 'podway', workspace: wsId }),
                });
                const wtBody = await wtRes.json();
                const setRes = await fetch('/gul.v2.SettingsService/Get', {
                  method: 'POST',
                  headers: {
                    'Content-Type': 'application/json',
                    'Connect-Protocol-Version': '1',
                    'X-Gul-Request': '1',
                    'X-Gul-CSRF': token,
                  },
                  body: '{}',
                });
                const setBody = await setRes.json();
                return {
                  wt_status: wtRes.status,
                  set_status: setRes.status,
                  local_ingress: Boolean(wtBody.local_ingress),
                  desktop_authority: Boolean(setBody.desktop),
                  settings_has_desktop_key: Object.prototype.hasOwnProperty.call(setBody, 'desktop'),
                  csrf_present: Boolean(token),
                };
              }, input.workspace_id);

              if (ingressInfo.wt_status !== 200 || ingressInfo.set_status !== 200) {
                throw new Error(`Ingress probe HTTP failure: ${JSON.stringify(ingressInfo)}`);
              }
              if (input.is_remote) {
                if (ingressInfo.local_ingress !== false || ingressInfo.desktop_authority !== false) {
                  throw new Error(`Remote ingress check failed: ${JSON.stringify(ingressInfo)}`);
                }
              } else {
                if (ingressInfo.local_ingress !== true || ingressInfo.desktop_authority !== false) {
                  throw new Error(`Local Chrome ingress check failed: ${JSON.stringify(ingressInfo)}`);
                }
              }

              let browserIdleExtraCorr = 0;
              let reloadCorrDelta = 0;
              let s5IdleExtraCorr = 0;
              let activeWatchExtraCorr = 0;
              let revIdleDelta = 0;
              let chkIdleDelta = 0;
              let usageExtraCorr = 0;
              let unresolvedCount = 0;
              let channelTargetNavOk = false;
              let checksFilterOk = false;

              if (!input.is_remote) {
                // =============================================================
                // LOCAL INGRESS: 1440x900 & 1280x900 + >=35s browser-open idle
                // + producer-level tab-switch & reload telemetry windows
                // =============================================================
                await page.setViewportSize({ width: 1440, height: 900 });

                // 2. Sessions detail (1440x900)
                await page.goto(`${input.base_url}/s/${input.dolgorae_session_id}`);
                await page.locator('[data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-session-detail');
                await scanDOM('local-session-detail');
                await checkViewportAndShot('local-1440-sessions', 1440, 900, 'local-1440x900-sessions-links.png');

                unresolvedCount = await page.locator('[data-correlation-status="unresolved"]').count();
                if (unresolvedCount < 1) {
                  throw new Error(`Expected >=1 unresolved badge on session detail (Scenario 5), got ${unresolvedCount}`);
                }

                // Scenario 5 post-settlement idle check (0 retry loops)
                const corrBeforeS5 = corrEvents.length;
                await page.waitForTimeout(2500);
                s5IdleExtraCorr = corrEvents.length - corrBeforeS5;
                if (s5IdleExtraCorr !== 0) {
                  throw new Error(`Scenario 5 retry loop on session detail: +${s5IdleExtraCorr}`);
                }

                // §7.2 Task anchor click-through
                const taskTrigger = page.locator(`[data-correlation-anchor="${input.task_ref}"]`).first();
                await taskTrigger.waitFor({ timeout: 10000 });
                await taskTrigger.click();
                await page.locator('.gul-corr-disclosure a[data-correlation-tool]').first().waitFor({ timeout: 15000 });
                await assertNoErrorCard('local-task-anchor');
                await scanDOM('local-task-anchor');
                await page.keyboard.press('Escape');

                // E30-FB-002: Browser-open >=35s idle window on settled Sessions detail
                // (verifies 0 browser correlation calls AND 0 inactive producer polls over 36s!).
                const corrBeforeIdle35 = corrEvents.length;
                await callMarker('start', 'browser_idle_35s');
                await page.waitForTimeout(36000);
                await callMarker('end', 'browser_idle_35s');
                browserIdleExtraCorr = corrEvents.length - corrBeforeIdle35;
                if (browserIdleExtraCorr !== 0) {
                  throw new Error(`36s browser-open idle window triggered ${browserIdleExtraCorr} GetCorrelationLinks calls`);
                }

                // 3. Click-through: Session -> Workflows (Podway live, 1440x900)
                const podLink = page.locator('a[data-correlation-tool="podway"]').first();
                await podLink.waitFor({ timeout: 15000 });
                await podLink.click();
                await page.waitForFunction(() => location.pathname === '/cockpit/workflows', { timeout: 15000 });
                await page.locator('.workflows-detail [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-workflows-live');
                await scanDOM('local-workflows-live');
                await checkViewportAndShot('local-1440-workflows', 1440, 900, 'local-1440x900-workflows.png');

                // Hold Workflows open across real Podway 2s Watch ticks -> 0 extra correlation calls
                const corrBeforeWatch = corrEvents.length;
                await page.waitForTimeout(4500);
                activeWatchExtraCorr = corrEvents.length - corrBeforeWatch;
                if (activeWatchExtraCorr !== 0) {
                  throw new Error(`Active Workflows Watch refresh triggered extra GetCorrelationLinks: +${activeWatchExtraCorr}`);
                }

                // 4. Switch to 1280x900: Live Checks (Gaori CTXRF) + live ContextRef filter!
                await page.setViewportSize({ width: 1280, height: 900 });
                await page.goto(`${input.base_url}/cockpit/checks?workspace=${encodeURIComponent(input.workspace_id)}&worktree=${encodeURIComponent(input.worktree_ref)}&run=${encodeURIComponent(input.gaori_run_id)}`);
                await page.locator('.checks-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-checks-live');
                await scanDOM('local-checks-live');
                const corrBeforeChk = corrEvents.length;
                await page.waitForTimeout(2000);
                chkIdleDelta = corrEvents.length - corrBeforeChk;
                if (chkIdleDelta !== 0) {
                  throw new Error(`Active Checks Watch refresh triggered extra GetCorrelationLinks: +${chkIdleDelta}`);
                }
                // Exercise live Checks ContextRef filter input with pw_active_ref!
                const checksRefInput = page.locator('.checks-controls input[maxlength="256"]').first();
                await checksRefInput.waitFor({ timeout: 10000 });
                await checksRefInput.fill(input.pw_active_ref);
                await page.locator('.checks-controls button[type="submit"]').click();
                await page.waitForTimeout(1000);
                await assertNoErrorCard('local-checks-filtered');
                const checksBody = await page.evaluate(() => document.body.innerText || '');
                if (!checksBody.includes('ok-check')) {
                  throw new Error(`Live Checks ContextRef filter did not render correlated ok-check run`);
                }
                checksFilterOk = true;
                await checkViewportAndShot('local-1280-checks', 1280, 900, 'local-1280x900-checks-filter.png');

                // 5. Producer-level browser_tab_switch window (Reviews -> Resources -> Handoffs/Channels -> Library -> Docs Sync -> Usage)
                await callMarker('start', 'browser_tab_switch');

                // Reviews (Mulgae live)
                await page.goto(`${input.base_url}/cockpit/reviews?workspace=${encodeURIComponent(input.workspace_id)}&run=${encodeURIComponent(input.mulgae_run_id)}`);
                await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-reviews-live');
                await scanDOM('local-reviews-live');
                const corrBeforeRev = corrEvents.length;
                await page.waitForTimeout(2000);
                revIdleDelta = corrEvents.length - corrBeforeRev;
                if (revIdleDelta !== 0) {
                  throw new Error(`Active Reviews Watch refresh triggered extra GetCorrelationLinks: +${revIdleDelta}`);
                }

                // Resources (Haepari live)
                await page.goto(`${input.base_url}/cockpit/resources?job=${encodeURIComponent(input.haepari_job_id)}`);
                await page.locator('.resources-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-resources-live');
                await scanDOM('local-resources-live');

                // Handoffs -> target-only Channel navigation (Sorage EPIC-028 live)
                await page.goto(`${input.base_url}/cockpit/handoffs-memos?subview=handoffs&handoff=${encodeURIComponent(input.sorage_handoff_id)}`);
                await page.locator(`[data-handoff-detail="${input.sorage_handoff_id}"] [data-correlation-state="ready"]`).first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-handoffs-live');
                await scanDOM('local-handoffs-live');
                const chanLink = page.locator(`[data-handoff-detail="${input.sorage_handoff_id}"] a[data-correlation-tool="sorage"][href*="subview=channels"]`).first();
                await chanLink.waitFor({ timeout: 10000 });
                await chanLink.click();
                await page.waitForFunction(() => new URLSearchParams(location.search).get('subview') === 'channels', { timeout: 15000 });
                await assertNoErrorCard('local-channels-target-only');
                await scanDOM('local-channels-target-only');
                channelTargetNavOk = true;

                // Library Catalog & ?context_ref= filter (Haeryong K10 live)
                await page.goto(`${input.base_url}/cockpit/library`);
                await page.locator('[data-library-context-filter="documents"] input').waitFor({ timeout: 20000 });
                await assertNoErrorCard('local-library-catalog');
                await page.locator('[data-library-context-filter="documents"] input').fill(input.task_ref);
                await page.locator('[data-library-context-filter="documents"] button[type="submit"]').click();
                await page.waitForFunction(
                  (want) => new URLSearchParams(location.search).get('context_ref') === want,
                  input.task_ref,
                  { timeout: 15000 },
                );
                await page.waitForTimeout(400);
                await assertNoErrorCard('local-library-filtered');
                await scanDOM('local-library-filtered');

                // Docs Sync (Sanho v0.2.11 live) commit-join
                await page.goto(`${input.base_url}/cockpit/docs-sync?workspace=${encodeURIComponent(input.workspace_id)}&worktree=${encodeURIComponent(input.worktree_ref)}&view=log&entry=${encodeURIComponent(input.sanho_commit_id)}`);
                await page.locator('[data-correlation-commit-join] button').first().waitFor({ timeout: 20000 });
                await page.locator('[data-correlation-commit-join] button').first().click();
                await page.locator('.gul-corr-disclosure a[data-correlation-tool="dolgorae"]').first().waitFor({ timeout: 15000 });
                await assertNoErrorCard('local-docs-sync-live');
                await scanDOM('local-docs-sync-live');

                // Usage (excluded): strictly 0 GetCorrelationLinks calls!
                const corrBeforeUsage = corrEvents.length;
                await page.goto(`${input.base_url}/cockpit/usage`);
                await page.waitForTimeout(800);
                usageExtraCorr = corrEvents.length - corrBeforeUsage;
                if (usageExtraCorr !== 0) {
                  throw new Error(`Usage triggered GetCorrelationLinks calls: +${usageExtraCorr}`);
                }

                await callMarker('end', 'browser_tab_switch');

                // 6. Producer-level browser_reload window on Reviews detail
                await page.goto(`${input.base_url}/cockpit/reviews?workspace=${encodeURIComponent(input.workspace_id)}&run=${encodeURIComponent(input.mulgae_run_id)}`);
                await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await page.waitForTimeout(300);
                const corrBeforeReload = corrEvents.length;
                await callMarker('start', 'browser_reload');
                await page.reload();
                await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await page.waitForTimeout(300);
                await callMarker('end', 'browser_reload');
                await assertNoErrorCard('local-reviews-reload');
                await scanDOM('local-reviews-reload');
                reloadCorrDelta = corrEvents.length - corrBeforeReload;
              } else {
                // =============================================================
                // SIMULATED TAILNET REMOTE INGRESS: 834x1194 (tablet) & 390x844 (mobile)
                // =============================================================
                await page.setViewportSize({ width: 834, height: 1194 });

                // Reviews (834x1194 tablet): backward chain from live Mulgae review
                await page.goto(`${input.base_url}/cockpit/reviews?workspace=${encodeURIComponent(input.workspace_id)}&run=${encodeURIComponent(input.mulgae_run_id)}`);
                await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-834-reviews');
                await scanDOM('remote-834-reviews');
                await checkViewportAndShot('remote-834-reviews', 834, 1194, 'remote-834x1194-reviews-links.png');

                const corrBeforeRev = corrEvents.length;
                await page.waitForTimeout(2000);
                revIdleDelta = corrEvents.length - corrBeforeRev;
                if (revIdleDelta !== 0) {
                  throw new Error(`Remote Reviews Watch refresh triggered extra GetCorrelationLinks: +${revIdleDelta}`);
                }

                // Sessions -> Workflows click-through (834x1194) + Watch stream chunks on remote
                await page.goto(`${input.base_url}/s/${input.dolgorae_session_id}`);
                await page.locator('[data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-session-detail');
                await scanDOM('remote-session-detail');
                unresolvedCount = await page.locator('[data-correlation-status="unresolved"]').count();
                if (unresolvedCount < 1) {
                  throw new Error(`Remote session detail expected >=1 unresolved badge, got ${unresolvedCount}`);
                }
                const corrBeforeS5 = corrEvents.length;
                await page.waitForTimeout(2000);
                s5IdleExtraCorr = corrEvents.length - corrBeforeS5;
                if (s5IdleExtraCorr !== 0) {
                  throw new Error(`Remote Scenario 5 retry loop: +${s5IdleExtraCorr}`);
                }
                const podLink = page.locator('a[data-correlation-tool="podway"]').first();
                await podLink.waitFor({ timeout: 15000 });
                await podLink.click();
                await page.waitForFunction(() => location.pathname === '/cockpit/workflows', { timeout: 15000 });
                await page.locator('.workflows-detail [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-workflows');
                await scanDOM('remote-workflows');
                const corrBeforeWatch = corrEvents.length;
                await page.waitForTimeout(4500);
                activeWatchExtraCorr = corrEvents.length - corrBeforeWatch;
                if (activeWatchExtraCorr !== 0) {
                  throw new Error(`Remote Workflows Watch refresh triggered extra GetCorrelationLinks: +${activeWatchExtraCorr}`);
                }

                // Switch to 390x844 (mobile phone)
                await page.setViewportSize({ width: 390, height: 844 });

                // Handoffs & target-only Channels (390x844)
                await page.goto(`${input.base_url}/cockpit/handoffs-memos?subview=handoffs&handoff=${encodeURIComponent(input.sorage_handoff_id)}`);
                await page.locator(`[data-handoff-detail="${input.sorage_handoff_id}"] [data-correlation-state="ready"]`).first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-390-handoffs');
                await scanDOM('remote-390-handoffs');
                await checkViewportAndShot('remote-390-handoffs', 390, 844, 'remote-390x844-handoffs-links.png');

                const chanLink = page.locator(`[data-handoff-detail="${input.sorage_handoff_id}"] a[data-correlation-tool="sorage"][href*="subview=channels"]`).first();
                await chanLink.waitFor({ timeout: 10000 });
                await chanLink.click();
                await page.waitForFunction(() => new URLSearchParams(location.search).get('subview') === 'channels', { timeout: 15000 });
                await assertNoErrorCard('remote-390-channels');
                await scanDOM('remote-390-channels');
                channelTargetNavOk = true;

                // Resources (390x844)
                await page.goto(`${input.base_url}/cockpit/resources?job=${encodeURIComponent(input.haepari_job_id)}`);
                await page.locator('.resources-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-390-resources');
                await scanDOM('remote-390-resources');
                await checkViewportAndShot('remote-390-resources', 390, 844, 'remote-390x844-resources-links.png');

                // Checks (390x844)
                await page.goto(`${input.base_url}/cockpit/checks?workspace=${encodeURIComponent(input.workspace_id)}&worktree=${encodeURIComponent(input.worktree_ref)}&run=${encodeURIComponent(input.gaori_run_id)}`);
                await page.locator('.checks-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-390-checks');
                await scanDOM('remote-390-checks');
                const corrBeforeChk = corrEvents.length;
                await page.waitForTimeout(2000);
                chkIdleDelta = corrEvents.length - corrBeforeChk;
                if (chkIdleDelta !== 0) {
                  throw new Error(`Remote Checks Watch refresh triggered extra GetCorrelationLinks: +${chkIdleDelta}`);
                }

                // Library filter (390x844)
                await page.goto(`${input.base_url}/cockpit/library`);
                await page.locator('[data-library-context-filter="documents"] input').waitFor({ timeout: 20000 });
                await page.locator('[data-library-context-filter="documents"] input').fill(input.task_ref);
                await page.locator('[data-library-context-filter="documents"] button[type="submit"]').click();
                await page.waitForFunction(
                  (want) => new URLSearchParams(location.search).get('context_ref') === want,
                  input.task_ref,
                  { timeout: 15000 },
                );
                await page.waitForTimeout(400);
                await assertNoErrorCard('remote-390-library');
                await scanDOM('remote-390-library');

                // Docs Sync commit-join (390x844)
                await page.goto(`${input.base_url}/cockpit/docs-sync?workspace=${encodeURIComponent(input.workspace_id)}&worktree=${encodeURIComponent(input.worktree_ref)}&view=log&entry=${encodeURIComponent(input.sanho_commit_id)}`);
                await page.locator('[data-correlation-commit-join] button').first().waitFor({ timeout: 20000 });
                await page.locator('[data-correlation-commit-join] button').first().click();
                await page.locator('.gul-corr-disclosure a[data-correlation-tool="dolgorae"]').first().waitFor({ timeout: 15000 });
                await assertNoErrorCard('remote-390-docs-sync');
                await scanDOM('remote-390-docs-sync');

                // Usage (excluded): 0 correlation calls
                const corrBeforeUsage = corrEvents.length;
                await page.goto(`${input.base_url}/cockpit/usage`);
                await page.waitForTimeout(800);
                usageExtraCorr = corrEvents.length - corrBeforeUsage;
                if (usageExtraCorr !== 0) {
                  throw new Error(`Remote Usage triggered GetCorrelationLinks calls: +${usageExtraCorr}`);
                }

                // Reload check on remote
                await page.goto(`${input.base_url}/cockpit/reviews?workspace=${encodeURIComponent(input.workspace_id)}&run=${encodeURIComponent(input.mulgae_run_id)}`);
                await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                const corrBeforeReload = corrEvents.length;
                await page.reload();
                await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
                await assertNoErrorCard('remote-reviews-reload');
                reloadCorrDelta = corrEvents.length - corrBeforeReload;
              }

              if (streamOpens < 1 || streamChunksScanned < 1) {
                throw new Error(`E30-FB-001 Watch/SSE stream scanner observed insufficient traffic on ${input.label}: opens=${streamOpens} chunks=${streamChunksScanned}`);
              }
              if (handleLeaks.length > 0) {
                throw new Error(`Handle leaks detected on ${input.label}: ${handleLeaks.join('; ')}`);
              }

              return {
                ingress: input.label,
                browser_user_agent: browserUA,
                headless: true,
                local_ingress: ingressInfo.local_ingress,
                desktop_authority: ingressInfo.desktop_authority,
                unresolved_badges_observed: unresolvedCount,
                s5_idle_extra_corr_calls: s5IdleExtraCorr,
                browser_idle_35s_extra_corr_calls: input.is_remote ? 'not_exercised' : browserIdleExtraCorr,
                active_watch_extra_corr_calls: activeWatchExtraCorr,
                reviews_idle_extra_corr_calls: revIdleDelta,
                checks_idle_extra_corr_calls: chkIdleDelta,
                reload_corr_calls: reloadCorrDelta,
                usage_extra_corr_calls: usageExtraCorr,
                channel_target_only_nav_ok: channelTargetNavOk,
                checks_live_context_ref_filter_ok: input.is_remote ? 'not_exercised' : checksFilterOk,
                total_corr_calls: corrEvents.length,
                total_gul_rpc_responses_observed: netEvents.length,
                total_gul_rpc_responses_scanned: httpResponsesScanned,
                watch_streams_opened: streamOpens,
                watch_stream_chunks_scanned: streamChunksScanned,
                watch_stream_bytes_scanned: streamBytesScanned,
                viewport_checks: viewportChecks,
                captured_shots: capturedShots,
                handle_leaks: handleLeaks.length,
                error_cards: 0,
              };
            };

            await page.setViewportSize(input.initial_vp);
            try {
              return await runAll();
            } catch (err) {
              const diag = await page.evaluate(() => ({
                url: location.href,
                text: (document.body?.innerText || '').slice(0, 1200),
              })).catch(() => ({}));
              throw new Error(`${err?.message || err} | diag=${JSON.stringify({ url: diag.url, text: diag.text, lastNet: netEvents.slice(-12) })}`);
            }
            """,
            data={
                **spec,
                "base_url": base_url,
                "is_remote": is_remote,
                "label": label,
                "initial_vp": initial_vp,
                "screenshots_dir": str(screenshots_dir) if screenshots_dir else "",
                "marker_url": marker_url or "",
            },
            timeout=240,
        )

        # Programmatically verify every captured PNG (header, dimensions, SHA-256)
        verified_shots = []
        for shot in result.pop("captured_shots", []):
            p = pathlib.Path(shot["outPath"])
            meta = verify_png_file(p, shot["expectedW"], shot["expectedH"])
            meta["stage"] = shot["stage"]
            verified_shots.append(meta)
        result["screenshots"] = verified_shots
        return result
    finally:
        try:
            run_cli(session, cfg_path, work_dir, "close", timeout=15)
        except Exception:
            pass
        # Fail-safe reap of any Chrome process still referencing this isolated profile dir.
        try:
            subprocess.run(["pkill", "-f", f"user-data-dir={work_dir}"], check=False, capture_output=True, timeout=5)
        except Exception:
            pass


def main():
    if os.environ.get("GUL_TEST_HEADED") == "1":
        print("FAIL: GUL_TEST_HEADED=1 is forbidden during headless E31-T2 acceptance", file=sys.stderr)
        sys.exit(2)

    parser = argparse.ArgumentParser()
    parser.add_argument("--spec", required=True, help="JSON file with live Gul endpoints and seeded IDs")
    parser.add_argument("--report-out", required=True, help="JSON output report path")
    parser.add_argument("--screenshots-dir", default="", help="Optional directory to save 4-viewport PNG captures")
    parser.add_argument("--marker-url", default="", help="Optional loopback telemetry marker base URL")
    args = parser.parse_args()

    spec = json.loads(pathlib.Path(args.spec).read_text())
    parsed_local = urllib.parse.urlsplit(spec["local_origin"])
    spki_pin = certificate_spki_pin(parsed_local.hostname or "127.0.0.1", parsed_local.port)
    screenshots_dir = pathlib.Path(args.screenshots_dir).resolve() if args.screenshots_dir else None
    if screenshots_dir:
        screenshots_dir.mkdir(parents=True, exist_ok=True)

    # E30-FB-002: Strictly honor harness TMPDIR (never hardcoded /tmp), using a short
    # prefix so playwright-cli's nested UDS daemon socket fits macOS's 103-byte sun_path limit.
    tmp_parent = os.environ.get("TMPDIR") or None
    with tempfile.TemporaryDirectory(prefix="pw-", dir=tmp_parent) as tmp:
        work_dir = pathlib.Path(tmp).resolve()
        local_res = verify_ingress(work_dir, spec, spki_pin, is_remote=False, screenshots_dir=screenshots_dir, marker_url=args.marker_url)
        remote_res = verify_ingress(work_dir, spec, spki_pin, is_remote=True, screenshots_dir=screenshots_dir, marker_url=args.marker_url)
        all_shots = list(local_res.get("screenshots", [])) + list(remote_res.get("screenshots", []))
        report = {
            "ok": True,
            "headless": True,
            "channel": "chrome",
            "viewports_verified": ["1440x900", "1280x900", "834x1194", "390x844"],
            "all_zero_overflow": all(
                not vc["overflow"]
                for vc in (local_res.get("viewport_checks", []) + remote_res.get("viewport_checks", []))
            ),
            "total_watch_streams_opened": local_res["watch_streams_opened"] + remote_res["watch_streams_opened"],
            "total_watch_stream_chunks_scanned": local_res["watch_stream_chunks_scanned"] + remote_res["watch_stream_chunks_scanned"],
            "screenshots": all_shots,
            "local": local_res,
            "remote": remote_res,
        }
        pathlib.Path(args.report_out).write_text(json.dumps(report, indent=2) + "\n")
        print(json.dumps(report))


if __name__ == "__main__":
    main()
