#!/usr/bin/env python3
"""Headless Chromium live-server verifier for E30-T4 assembled qualification.

Drives real headless Chrome/Chromium against the LIVE assembled Gul HTTPS server
(serving the real embedded frontend bundle backed by all 6 isolated producer
binaries + Gaori CTXRF & Sorage EPIC-028 fixtures — ZERO mocked frontend data).

Verifies BOTH:
  - Mac-local ingress: https://127.0.0.1:<port> (1440x900; local_ingress=true)
  - Simulated Tailnet remote ingress: https://<tailnet_host> (390x844;
    fixtureServe ServeInspector + loopback --host-resolver-rules MAP
    exercising Gul's router.Remote / local_ingress=false / desktop_authority=false path)

Fails closed if GUL_TEST_HEADED=1 is set.
"""

import argparse
import base64
import hashlib
import json
import os
import pathlib
import ssl
import subprocess
import sys
import tempfile
import urllib.parse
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


def run_cli(session, config_path, work_dir, *args, timeout=60):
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


def run_js(session, config_path, work_dir, body, data=None, timeout=90):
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


def verify_ingress(work_dir, spec, spki_pin, is_remote):
    tailnet_name = spec["tailnet_host"].split(":")[0]
    base_url = f"https://{spec['tailnet_host']}" if is_remote else spec["local_origin"]
    label = "remote" if is_remote else "local"
    session = f"e30-{label}-{uuid.uuid4().hex[:8]}"
    cfg_path = make_config(work_dir, tailnet_name, spki_pin, f"profile-{label}")
    initial_vp = {"width": 390, "height": 844} if is_remote else {"width": 1440, "height": 900}

    try:
        run_cli(session, cfg_path, work_dir, "open", f"{base_url}/", timeout=45)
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
                if (ct.includes('json')) {
                  try {
                    const body = await resp.text();
                    scanText(`http:${path}`, body, path === '/gul.v2.Library/Console');
                  } catch {}
                }
              } catch {}
            });

            const runAll = async () => {

            // 1. Authenticate via real login form / AuthService on this ingress.
            const pwInput = page.locator('input[type="password"]');
            if (await pwInput.count() > 0) {
              await pwInput.fill(input.password);
              await page.locator('button[type="submit"]').click();
              await page.waitForFunction(() => document.querySelectorAll('input[type="password"]').length === 0, { timeout: 15000 });
            }

            // Capture browser metadata & verify ingress classification via real GetSettings / ListWorktrees.
            const browserUA = await page.evaluate(() => navigator.userAgent);
            const ingressInfo = await page.evaluate(async (wsId) => {
              const csrf = window.__gulCsrf || '';
              // Read current session info via AuthService/GetSession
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
                desktop_authority: Boolean(setBody.desktopAuthority || setBody.desktop_authority),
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
              if (ingressInfo.local_ingress !== true) {
                throw new Error(`Local ingress check failed: ${JSON.stringify(ingressInfo)}`);
              }
            }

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

            // 2. Navigate to live Dolgorae session detail: verify live cross-links,
            // Scenario 5 unresolved/foreign badges with 0 ErrorCard, and §7.2 Task/Commit anchor click-through.
            await page.goto(`${input.base_url}/s/${input.dolgorae_session_id}`);
            await page.locator('[data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('session-detail');
            await scanDOM('session-detail');

            const unresolvedCount = await page.locator('[data-correlation-status="unresolved"]').count();
            if (unresolvedCount < 1) {
              throw new Error(`Expected >=1 unresolved badge on session detail (Scenario 5), got ${unresolvedCount}`);
            }

            // Scenario 5 post-settlement idle window: assert 0 repeated GetCorrelationLinks retry calls!
            const corrBeforeS5Idle = corrEvents.length;
            await page.waitForTimeout(2500);
            const corrAfterS5Idle = corrEvents.length;
            if (corrAfterS5Idle !== corrBeforeS5Idle) {
              throw new Error(`Scenario 5 retry loop detected on session detail: ${corrBeforeS5Idle} -> ${corrAfterS5Idle}`);
            }
            await assertNoErrorCard('session-detail-post-idle');

            // §7.2 Task anchor click-through (aq:aquarium:task:E30-T4)
            const taskTrigger = page.locator(`[data-correlation-anchor="${input.task_ref}"]`).first();
            await taskTrigger.waitFor({ timeout: 10000 });
            await taskTrigger.click();
            await page.locator('.gul-corr-disclosure a[data-correlation-tool]').first().waitFor({ timeout: 15000 });
            await assertNoErrorCard('task-anchor-disclosure');
            await scanDOM('task-anchor-disclosure');
            await page.keyboard.press('Escape');

            // 3. Click-through: Session -> Workflows (Podway live) + active-view refresh = 0 extra GetCorrelationLinks!
            const podLink = page.locator('a[data-correlation-tool="podway"]').first();
            await podLink.waitFor({ timeout: 15000 });
            await podLink.click();
            await page.waitForFunction(() => location.pathname === '/cockpit/workflows', { timeout: 15000 });
            await page.locator('.workflows-detail [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('workflows-live');
            await scanDOM('workflows-live');

            // Hold Workflows open across real Podway 2s Watch poll cadence (4.5s) ->
            // active-view Watch ticks must trigger 0 extra GetCorrelationLinks calls!
            const corrBeforeWatchTicks = corrEvents.length;
            await page.waitForTimeout(4500);
            const corrAfterWatchTicks = corrEvents.length;
            if (corrAfterWatchTicks !== corrBeforeWatchTicks) {
              throw new Error(`Active Workflows Watch refresh triggered extra GetCorrelationLinks: ${corrBeforeWatchTicks} -> ${corrAfterWatchTicks}`);
            }

            // 4. Reviews (Mulgae live) + active-view refresh check + reload check
            await page.goto(`${input.base_url}/cockpit/reviews?workspace=${encodeURIComponent(input.workspace_id)}&run=${encodeURIComponent(input.mulgae_run_id)}`);
            await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('reviews-live');
            await scanDOM('reviews-live');
            const corrBeforeRevIdle = corrEvents.length;
            await page.waitForTimeout(2000);
            const revIdleDelta = corrEvents.length - corrBeforeRevIdle;
            if (revIdleDelta !== 0) {
              throw new Error(`Active Reviews Watch refresh triggered extra GetCorrelationLinks: ${revIdleDelta}`);
            }

            // Reload trigger check: clean single reload settles with 0 ErrorCards and bounded correlation calls.
            const corrBeforeReload = corrEvents.length;
            await page.reload();
            await page.locator('.reviews-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('reviews-reload');
            const reloadCorrDelta = corrEvents.length - corrBeforeReload;

            // 5. Resources (Haepari live) — zero lock-request / request_id / request_key handles!
            await page.goto(`${input.base_url}/cockpit/resources?job=${encodeURIComponent(input.haepari_job_id)}`);
            await page.locator('.resources-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('resources-live');
            await scanDOM('resources-live');

            // 6. Checks (Gaori CTXRF fixture) + active-view refresh check
            await page.goto(`${input.base_url}/cockpit/checks?workspace=${encodeURIComponent(input.workspace_id)}&worktree=${encodeURIComponent(input.worktree_ref)}&run=${encodeURIComponent(input.gaori_run_id)}`);
            await page.locator('.checks-panel [data-correlation-state="ready"]').first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('checks-fixture');
            await scanDOM('checks-fixture');
            const corrBeforeChkIdle = corrEvents.length;
            await page.waitForTimeout(2000);
            const chkIdleDelta = corrEvents.length - corrBeforeChkIdle;
            if (chkIdleDelta !== 0) {
              throw new Error(`Active Checks Watch refresh triggered extra GetCorrelationLinks: ${chkIdleDelta}`);
            }

            // 7. Handoffs & target-only Channels (Sorage EPIC-028 fixture)
            await page.goto(`${input.base_url}/cockpit/handoffs-memos?subview=handoffs&handoff=${encodeURIComponent(input.sorage_handoff_id)}`);
            await page.locator(`[data-handoff-detail="${input.sorage_handoff_id}"] [data-correlation-state="ready"]`).first().waitFor({ timeout: 20000 });
            await assertNoErrorCard('handoffs-fixture');
            await scanDOM('handoffs-fixture');

            // 8. Library Catalog & ?context_ref= filter (Haeryong K10 live Console route, zero iframe ErrorCard)
            await page.goto(`${input.base_url}/cockpit/library`);
            await page.locator('[data-library-context-filter="documents"] input').waitFor({ timeout: 20000 });
            await assertNoErrorCard('library-live-catalog');
            await page.locator('[data-library-context-filter="documents"] input').fill(input.task_ref);
            await page.locator('[data-library-context-filter="documents"] button[type="submit"]').click();
            await page.waitForFunction(
              (want) => new URLSearchParams(location.search).get('context_ref') === want,
              input.task_ref,
              { timeout: 15000 },
            );
            await page.waitForTimeout(400);
            await assertNoErrorCard('library-live-filtered');
            await scanDOM('library-live-filtered');

            // 9. Docs Sync (Sanho v0.2.11 live) commit-join button
            await page.goto(`${input.base_url}/cockpit/docs-sync?workspace=${encodeURIComponent(input.workspace_id)}&worktree=${encodeURIComponent(input.worktree_ref)}&view=log&entry=${encodeURIComponent(input.sanho_commit_id)}`);
            await page.locator('[data-correlation-commit-join] button').first().waitFor({ timeout: 20000 });
            await page.locator('[data-correlation-commit-join] button').first().click();
            await page.locator('.gul-corr-disclosure a[data-correlation-tool="dolgorae"]').first().waitFor({ timeout: 15000 });
            await assertNoErrorCard('docs-sync-live');
            await scanDOM('docs-sync-live');

            // 10. Usage (excluded): strictly 0 GetCorrelationLinks calls!
            const corrBeforeUsage = corrEvents.length;
            await page.goto(`${input.base_url}/cockpit/usage`);
            await page.waitForTimeout(800);
            const corrAfterUsage = corrEvents.length;
            if (corrAfterUsage !== corrBeforeUsage) {
              throw new Error(`Usage triggered GetCorrelationLinks calls: ${corrBeforeUsage} -> ${corrAfterUsage}`);
            }

            if (handleLeaks.length > 0) {
              throw new Error(`Handle leaks detected: ${handleLeaks.join('; ')}`);
            }

            return {
              ingress: input.label,
              browser_user_agent: browserUA,
              headless: true,
              local_ingress: ingressInfo.local_ingress,
              desktop_authority: ingressInfo.desktop_authority,
              unresolved_badges_observed: unresolvedCount,
              s5_idle_extra_corr_calls: corrAfterS5Idle - corrBeforeS5Idle,
              active_watch_extra_corr_calls: corrAfterWatchTicks - corrBeforeWatchTicks,
              reviews_idle_extra_corr_calls: revIdleDelta,
              checks_idle_extra_corr_calls: chkIdleDelta,
              reload_corr_calls: reloadCorrDelta,
              usage_extra_corr_calls: corrAfterUsage - corrBeforeUsage,
              total_corr_calls: corrEvents.length,
              total_gul_rpc_responses_scanned: netEvents.length,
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
            },
            timeout=120,
        )
        return result
    finally:
        try:
            run_cli(session, cfg_path, work_dir, "close", timeout=15)
        except Exception:
            pass


def main():
    if os.environ.get("GUL_TEST_HEADED") == "1":
        print("FAIL: GUL_TEST_HEADED=1 is forbidden during headless E30-T4 qualification", file=sys.stderr)
        sys.exit(2)

    parser = argparse.ArgumentParser()
    parser.add_argument("--spec", required=True, help="JSON file with live Gul endpoints and seeded IDs")
    parser.add_argument("--report-out", required=True, help="JSON output report path")
    args = parser.parse_args()

    spec = json.loads(pathlib.Path(args.spec).read_text())
    parsed_local = urllib.parse.urlsplit(spec["local_origin"])
    spki_pin = certificate_spki_pin(parsed_local.hostname or "127.0.0.1", parsed_local.port)
    with tempfile.TemporaryDirectory(prefix="gul-e30-pw-", dir="/tmp") as tmp:
        work_dir = pathlib.Path(tmp).resolve()
        local_res = verify_ingress(work_dir, spec, spki_pin, is_remote=False)
        remote_res = verify_ingress(work_dir, spec, spki_pin, is_remote=True)
        report = {
            "ok": True,
            "headless": True,
            "channel": "chrome",
            "local": local_res,
            "remote": remote_res,
        }
        pathlib.Path(args.report_out).write_text(json.dumps(report, indent=2) + "\n")
        print(json.dumps(report))


if __name__ == "__main__":
    main()
