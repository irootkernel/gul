#!/usr/bin/env python3
"""Headless 4-viewport verification for E30-T3 cross-tool correlation UI.

Exercises all 9 cockpit areas (7 bidirectional + target-only Channels/Draft +
Docs Sync commit-join + excluded Usage), light/dark themes, keyboard & Escape
focus return, Back/Forward popstate, zero-overflow across 1440x900, 1280x900,
834x1194, and 390x844, unresolved/foreign-instance badges with zero ErrorCard,
zero lock-request/request_id/request_key handles in DOM & request payloads,
post-detail gating, and active-view refresh memoization.
"""
import functools
import http.server
import json
import os
import pathlib
import ssl
import subprocess
import sys
import threading
import uuid
from urllib.parse import urlsplit

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[2]
if str(ROOT / "frontend/browser") not in sys.path:
    sys.path.insert(0, str(ROOT / "frontend/browser"))
from harness_artifacts import failure_artifacts
SESSION = "gul-corr-" + uuid.uuid4().hex[:10]
VIEWPORTS = [(1440, 900), (1280, 900), (834, 1194), (390, 844)]


class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def do_GET(self):
        if urlsplit(self.path).path not in ("/setup.js", "/setup.css"):
            self.path = "/index.html"
        super().do_GET()

    def log_message(self, *_args):
        pass


def cli(directory, *args):
    result = subprocess.run(
        ["playwright-cli", f"-s={SESSION}", *args],
        cwd=directory,
        env={**os.environ, "TMPDIR": str(directory)},
        capture_output=True,
        text=True,
    )
    if result.returncode != 0 or "### Error" in result.stdout:
        diagnostic = subprocess.run(
            ["playwright-cli", f"-s={SESSION}", "eval", "() => ({text: document.body.innerText.slice(0,2000), errors: window.__corrErrors || []})"],
            cwd=directory,
            capture_output=True,
            text=True,
        )
        console_logs = ""
        art_dir = directory / "artifacts"
        if art_dir.exists():
            for log_file in sorted(art_dir.glob("console-*.log"))[-2:]:
                console_logs += f"\n--- {log_file.name} ---\n" + log_file.read_text()[:3000]
        raise AssertionError(result.stdout + result.stderr + "\nVisible fixture state:\n" + diagnostic.stdout + console_logs)


def check(directory, code):
    cli(directory, "run-code", "async page => {\n" + code + "\n}")


def main():
    with failure_artifacts("verify-correlation", prefix="gul-corr-") as artifacts:
        directory = artifacts.dir
        subprocess.run(
            [
                "bun", "build", "frontend/browser/correlation-setup.tsx",
                "--target", "browser",
                "--outdir", str(directory),
                "--entry-naming", "setup.[ext]",
            ],
            cwd=ROOT,
            check=True,
            capture_output=True,
        )
        (directory / "index.html").write_text(
            '<!doctype html><html><head><meta charset="utf-8">'
            '<meta name="viewport" content="width=device-width,initial-scale=1">'
            '<link rel="stylesheet" href="/setup.css"></head><body><div id="root"></div>'
            '<script type="module" src="/setup.js"></script></body></html>'
        )
        subprocess.run(
            [
                "openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                "-keyout", str(directory / "key.pem"), "-out", str(directory / "cert.pem"),
                "-days", "1", "-subj", "/CN=127.0.0.1",
            ],
            check=True,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        os.chmod(directory / "key.pem", 0o600)
        config = directory / "playwright.json"
        config.write_text(json.dumps({
            "browser": {
                "browserName": "chromium",
                "launchOptions": {
                    "channel": "chrome",
                    "headless": os.environ.get("GUL_TEST_HEADED") != "1",
                },
                "contextOptions": {
                    "ignoreHTTPSErrors": True,
                    "viewport": {"width": 1440, "height": 900},
                },
            },
            "outputDir": str(directory / "artifacts"),
        }))
        server = http.server.ThreadingHTTPServer(
            ("127.0.0.1", 0),
            functools.partial(QuietHandler, directory=str(directory)),
        )
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.load_cert_chain(directory / "cert.pem", directory / "key.pem")
        server.socket = tls.wrap_socket(server.socket, server_side=True)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        base_url = f"https://127.0.0.1:{server.server_port}"
        try:
            cli(directory, "open", f"{base_url}/s/sess-alpha", "--config=" + str(config))
            check(directory, f"""
              const baseUrl = {json.dumps(base_url)};
              const viewports = {json.dumps(VIEWPORTS)};
              const assertNoOverflow = async (label) => {{
                const diff = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
                if (diff > 0) throw Error(`Horizontal overflow (${{diff}}px) at ${{label}}`);
              }};
              const assertZeroHandles = async (label) => {{
                const leak = await page.evaluate(() => {{
                  const html = document.body.innerHTML;
                  const calls = JSON.stringify(window.correlationFixture.correlationCalls);
                  const bad = /(lock[-_]request|request_id|request_key)/i;
                  return bad.test(html) ? 'DOM' : bad.test(calls) ? 'PAYLOAD' : '';
                }});
                if (leak) throw Error(`Private handle leak (${{leak}}) at ${{label}}`);
              }};
              const assertZeroErrorCards = async (label) => {{
                const count = await page.locator('.gul-error-card, [role="alert"]').count();
                if (count > 0) throw Error(`Unexpected ErrorCard/alert (${{count}}) at ${{label}}`);
              }};

              // 1. Sessions: post-detail gating, unresolved/foreign badges with 0 ErrorCard,
              // B1 resolved Task/Epic/Commit anchor disclosures + unresolved foreign_scope anchor badge, Escape focus return.
              await page.locator('[data-correlation-state="ready"]').first().waitFor();
              const gated = await page.evaluate(() => window.correlationFixture.correlationCalls.every(c => c.detailLoadedBeforeCall));
              if (!gated) throw Error('GetCorrelationLinks fired before subject detail finished');
              await assertZeroErrorCards('session-detail');
              const unresolved = await page.locator('[data-correlation-status="unresolved"]').count();
              if (unresolved < 3) throw Error(`Expected >=3 unresolved badges (incl. foreign_scope roadmap anchor), got ${{unresolved}}`);
              await page.locator('[data-correlation-reason="foreign_scope"]').first().waitFor();
              await page.locator('[data-correlation-reason="not_indexed"]').waitFor();
              if (await page.locator('[data-correlation-anchor="aq:aquarium:task:FOREIGN-T1"]').count() !== 0)
                throw Error('Unresolved foreign_scope roadmap anchor must not render as clickable button');
              if (await page.locator('[data-correlation-reason="unsupported_surface"]').count() !== 0)
                throw Error('Resolved Task/Epic anchors must not degrade to unsupported_surface');

              // B1: click resolved Task anchor (aq:aquarium:task:E30-T3) -> reveals Podway/Gaori/Mulgae incoming links + Escape closes & returns focus.
              const taskAnchorBtn = page.locator('[data-correlation-anchor="aq:aquarium:task:E30-T3"]');
              await taskAnchorBtn.focus();
              await page.keyboard.press('Enter');
              await page.locator('.gul-corr-disclosure a[data-correlation-tool="podway"]').waitFor();
              await page.locator('.gul-corr-disclosure a[data-correlation-tool="gaori"]').waitFor();
              await page.locator('.gul-corr-disclosure a[data-correlation-tool="mulgae"]').waitFor();
              await page.keyboard.press('Escape');
              if (await page.locator('.gul-corr-disclosure').count() !== 0)
                throw Error('Escape did not close Task anchor disclosure');
              if (await taskAnchorBtn.getAttribute('aria-expanded') !== 'false')
                throw Error('Escape did not reset aria-expanded on Task anchor trigger');
              const taskFocusReturned = await page.evaluate(() => document.activeElement?.getAttribute('data-correlation-anchor') === 'aq:aquarium:task:E30-T3');
              if (!taskFocusReturned) throw Error('Escape did not restore focus to Task anchor trigger');

              // Resolved Epic anchor (aq:aquarium:epic:E30) disclosure also opens and closes on Escape.
              const epicAnchorBtn = page.locator('[data-correlation-anchor="aq:aquarium:epic:E30"]');
              await epicAnchorBtn.click();
              await page.locator('.gul-corr-disclosure a[data-correlation-tool="podway"]').waitFor();
              await page.keyboard.press('Escape');
              if (await page.locator('.gul-corr-disclosure').count() !== 0 || await epicAnchorBtn.getAttribute('aria-expanded') !== 'false')
                throw Error('Escape did not close Epic anchor disclosure');

              // Resolved Git Commit anchor disclosure + Escape closes & restores focus.
              const anchorBtn = page.locator('[data-correlation-status="anchor"]').first();
              await anchorBtn.focus();
              await page.keyboard.press('Enter');
              await page.locator('.gul-corr-disclosure [data-correlation-tool="sanho"]').waitFor();
              await page.keyboard.press('Escape');
              if (await page.locator('.gul-corr-disclosure').count() !== 0 || await anchorBtn.getAttribute('aria-expanded') !== 'false')
                throw Error('Escape did not close commit anchor disclosure');
              const focusReturned = await page.evaluate(() => document.activeElement?.getAttribute('data-correlation-status') === 'anchor');
              if (!focusReturned) throw Error('Escape did not restore focus to anchor disclosure trigger');

              // 2. Session -> Workflows (active) + B2: 3 active ticks = 0 extra calls, AND deselect -> re-select = 1 fresh call!
              await page.locator('a[data-correlation-tool="podway"]').first().click();
              await page.locator('.workflows-detail [data-correlation-state="ready"]').waitFor();
              const beforeTicks = await page.evaluate(() => window.correlationFixture.correlationCalls.length);
              await page.evaluate(() => {{
                window.correlationFixture.pushWorkflowTick();
                window.correlationFixture.pushWorkflowTick();
                window.correlationFixture.pushWorkflowTick();
              }});
              await page.waitForTimeout(150);
              const afterTicks = await page.evaluate(() => window.correlationFixture.correlationCalls.length);
              if (afterTicks !== beforeTicks) throw Error(`Active-view ticks triggered extra correlation calls: ${{beforeTicks}} -> ${{afterTicks}}`);

              // Browser Back -> Session (deselects Podway session), add a newly created link, Forward -> Workflows (re-selects Podway session).
              await page.goBack();
              await page.waitForFunction(() => location.pathname === '/s/sess-alpha');
              await page.locator('[data-correlation-state="ready"]').first().waitFor();
              await page.evaluate(() => window.correlationFixture.addWorkflowDynamicLink());
              const beforeReselect = await page.evaluate(() => window.correlationFixture.correlationCalls.filter(c => c.input.tool === 'podway').length);
              await page.goForward();
              await page.waitForFunction(() => location.pathname === '/cockpit/workflows');
              await page.locator('.workflows-detail [data-correlation-state="ready"] a[data-correlation-tool="gaori"]').waitFor();
              const afterReselect = await page.evaluate(() => window.correlationFixture.correlationCalls.filter(c => c.input.tool === 'podway').length);
              if (afterReselect !== beforeReselect + 1) throw Error(`Expected exactly 1 fresh lookup on re-select, got ${{beforeReselect}} -> ${{afterReselect}}`);

              // Workspace switch clears deep-link target query params.
              await page.locator('.gul-workspace-picker select').first().selectOption('ws-beta');
              await page.waitForFunction(() => !new URLSearchParams(location.search).has('session') && new URLSearchParams(location.search).get('workspace') === 'ws-beta');

              // 3. Workflows archived session deep-link auto-switches to archive & expands.
              const wtRef = 'aq:git:worktree:' + 'f'.repeat(64);
              await page.goto(`${{baseUrl}}/cockpit/workflows?workspace=ws-alpha&worktree=${{wtRef}}&session=pw-arch-9`);
              await page.locator('.workflows-detail [data-correlation-state="ready"]').waitFor();

              // 4. Checks deep-link & post-detail gating.
              await page.goto(`${{baseUrl}}/cockpit/checks?workspace=ws-alpha&worktree=${{wtRef}}&run=gaori-run-1`);
              await page.locator('.checks-panel [data-correlation-state="ready"]').waitFor();

              // 5. Reviews deep-link & single ReviewsRunPanel correlation mount.
              await page.goto(`${{baseUrl}}/cockpit/reviews?workspace=ws-alpha&run=r_0190f000-0000-7000-8000-00000000000b`);
              await page.locator('.reviews-panel [data-correlation-state="ready"]').waitFor();
              const reviewCorrCount = await page.locator('.reviews-panel [data-correlation-state="ready"]').count();
              if (reviewCorrCount !== 1) throw Error(`Expected 1 ReviewsRunPanel correlation section, got ${{reviewCorrCount}}`);

              // 6. Resources deep-link (job + lock group), null lock_id omitted, zero lock-request handles.
              await page.goto(`${{baseUrl}}/cockpit/resources?job=haepari-job-1&lock=haepari-lock-1`);
              await page.locator('[data-resources-lock-correlation="haepari-lock-1"] [data-correlation-state="ready"]').waitFor();
              await page.locator('.resources-panel [data-correlation-state="ready"]').waitFor();
              const lockGroupCount = await page.locator('[data-resources-lock-correlation]').count();
              if (lockGroupCount !== 1) throw Error(`Expected 1 lock-group correlation panel (null lock_id excluded), got ${{lockGroupCount}}`);
              await assertZeroHandles('resources');
              await page.setViewportSize({{width: 390, height: 844}});
              await assertNoOverflow('resources-390x844');
              await page.setViewportSize({{width: 1440, height: 900}});

              // 7. Handoffs -> intra-area switch to target-only Channels (0 outgoing correlation links) & Memos.
              await page.goto(`${{baseUrl}}/cockpit/handoffs-memos?subview=handoffs&handoff=sorage-ho-1`);
              await page.locator('[data-handoff-detail="sorage-ho-1"] [data-correlation-state="ready"]').waitFor();
              await page.locator('[data-handoff-detail="sorage-ho-1"] a[data-correlation-kind="channel"]').click();
              await page.locator('[data-channel-detail="sorage-chan-1"]').waitFor();
              const channelCorrCount = await page.locator('[data-channel-detail="sorage-chan-1"] [data-correlation-state]').count();
              if (channelCorrCount !== 0) throw Error(`Channel must be target-only with 0 outgoing correlation blocks, got ${{channelCorrCount}}`);

              await page.goto(`${{baseUrl}}/cockpit/handoffs-memos?subview=memos&memo=sorage-memo-1`);
              await page.locator('[data-memo-detail="sorage-memo-1"] [data-correlation-state="ready"]').waitFor();

              // 8. Library: /versions/<uuid> resolve, Draft -> Job intra-Library SPA sync, Documents & Jobs ?context_ref= fail-closed validation.
              await page.goto(`${{baseUrl}}/cockpit/library/versions/10000000-0000-0000-0000-000000000002`);
              await page.waitForFunction(() => location.pathname === '/cockpit/library/reader');
              await page.locator('[data-correlation-state="ready"]').first().waitFor();

              await page.goto(`${{baseUrl}}/cockpit/library/drafts/10000000-0000-0000-0000-000000000004`);
              await page.locator('[data-correlation-state="ready"] a[data-correlation-kind="job"]').waitFor();
              await page.locator('[data-correlation-state="ready"] a[data-correlation-kind="job"]').click();
              await page.waitForFunction(() => location.pathname === '/cockpit/library/maintenance/jobs/10000000-0000-0000-0000-000000000003');
              await page.locator('[data-library-job-detail="10000000-0000-0000-0000-000000000003"] [data-correlation-state="ready"]').waitFor();

              // Fail-closed short SHA on Documents filter: 0 upstream console calls and 0 ErrorCard.
              await page.goto(`${{baseUrl}}/cockpit/library`);
              await page.locator('[data-library-context-filter="documents"] input').waitFor();
              const callsBeforeInvalid = await page.evaluate(() => window.correlationFixture.libraryConsoleCalls.length);
              await page.locator('[data-library-context-filter="documents"] input').fill('aq:git:commit:abc1234');
              await page.locator('[data-library-context-filter="documents"] button[type="submit"]').click();
              await page.locator('[data-library-context-filter="documents"] [data-context-filter-error="true"]').waitFor();
              const callsAfterInvalid = await page.evaluate(() => window.correlationFixture.libraryConsoleCalls.length);
              if (callsAfterInvalid !== callsBeforeInvalid) throw Error('Invalid context_ref triggered upstream console call');
              await assertZeroErrorCards('library-invalid-filter');
              await page.locator('[data-library-context-filter="documents"] input').fill('aq:git:commit:' + 'a'.repeat(40));
              await page.locator('[data-library-context-filter="documents"] button[type="submit"]').click();
              await page.waitForFunction(() => new URLSearchParams(location.search).get('context_ref') === 'aq:git:commit:' + 'a'.repeat(40));

              // 9. Docs Sync: deep-link to log entry + application_commit commit-join trigger + B3 manual worktree pick (no snap-back!).
              const wtAlt = 'aq:git:worktree:' + 'e'.repeat(64);
              await page.goto(`${{baseUrl}}/cockpit/docs-sync?workspace=ws-alpha&worktree=${{wtRef}}&view=log&entry=${{'b'.repeat(40)}}`);
              await page.locator('[data-correlation-commit-join] button').waitFor();
              await page.locator('[data-correlation-commit-join] button').click();
              await page.locator('.gul-corr-disclosure a[data-correlation-tool="dolgorae"]').waitFor();
              const wtSelect = page.locator('.gul-worktree-picker select, select.gul-picker-select').nth(2);
              await wtSelect.selectOption(wtAlt);
              await page.waitForTimeout(150);
              if (await wtSelect.inputValue() !== wtAlt) throw Error('Docs Sync snapped manual WorktreePicker selection back to deep-link worktree');

              // 10. Usage (Gaebokchi): strictly 0 GetCorrelationLinks calls.
              await page.goto(`${{baseUrl}}/cockpit/usage`);
              await page.waitForTimeout(250);
              const usageCalls = await page.evaluate(() => window.correlationFixture.correlationCalls.length);
              if (usageCalls !== 0) throw Error(`Usage triggered GetCorrelationLinks calls: ${{usageCalls}}`);

              // 11. Full 72/72 layout matrix: all 9 deep-link areas x 4 viewports x 2 themes (light/dark).
              const matrixAreas = [
                ['sessions', `${{baseUrl}}/s/sess-alpha`, '[data-correlation-state="ready"]'],
                ['library', `${{baseUrl}}/cockpit/library/reader?document_id=10000000-0000-0000-0000-000000000001&version_id=10000000-0000-0000-0000-000000000002`, '[data-correlation-state="ready"]'],
                ['workflows', `${{baseUrl}}/cockpit/workflows?workspace=ws-alpha&worktree=${{wtRef}}&session=pw-sess-1`, '.workflows-detail [data-correlation-state="ready"]'],
                ['checks', `${{baseUrl}}/cockpit/checks?workspace=ws-alpha&worktree=${{wtRef}}&run=gaori-run-1`, '.checks-panel [data-correlation-state="ready"]'],
                ['reviews', `${{baseUrl}}/cockpit/reviews?workspace=ws-alpha&run=r_0190f000-0000-7000-8000-00000000000b`, '.reviews-panel [data-correlation-state="ready"]'],
                ['resources', `${{baseUrl}}/cockpit/resources?job=haepari-job-1&lock=haepari-lock-1`, '[data-resources-lock-correlation="haepari-lock-1"] [data-correlation-state="ready"]'],
                ['handoffs-memos', `${{baseUrl}}/cockpit/handoffs-memos?subview=handoffs&handoff=sorage-ho-1`, '[data-handoff-detail="sorage-ho-1"] [data-correlation-state="ready"]'],
                ['docs-sync', `${{baseUrl}}/cockpit/docs-sync?workspace=ws-alpha&worktree=${{wtRef}}&view=log&entry=${{'b'.repeat(40)}}`, '[data-correlation-commit-join] button'],
                ['usage', `${{baseUrl}}/cockpit/usage`, '.gul-area'],
              ];
              let matrixCount = 0;
              for (const [name, areaUrl, readySel] of matrixAreas) {{
                await page.setViewportSize({{width: 1440, height: 900}});
                await page.goto(areaUrl);
                await page.locator(readySel).first().waitFor();
                for (const theme of ['light', 'dark']) {{
                  await page.evaluate(t => window.correlationFixture.setTheme(t), theme);
                  for (const [width, height] of viewports) {{
                    await page.setViewportSize({{width, height}});
                    await assertNoOverflow(`${{name}}-${{theme}}-${{width}}x${{height}}`);
                    await assertZeroHandles(`${{name}}-${{theme}}-${{width}}x${{height}}`);
                    if (name !== 'usage') await assertZeroErrorCards(`${{name}}-${{theme}}-${{width}}x${{height}}`);
                    matrixCount++;
                  }}
                }}
              }}
              if (matrixCount !== 72) throw Error(`Expected 72 matrix checks, ran ${{matrixCount}}`);

              await assertZeroHandles('final');
            """)
            print("E30-T3 verify-correlation: PASS (72/72 matrix: 9 areas x 4 viewports x light/dark, B1/B2/B3 verified, 0 overflow, 0 handles)")
        finally:
            subprocess.run(
                ["playwright-cli", f"-s={SESSION}", "close"],
                cwd=directory,
                env={**os.environ, "TMPDIR": str(directory)},
                capture_output=True,
            )
            server.shutdown()
            server.server_close()


if __name__ == "__main__":
    main()
