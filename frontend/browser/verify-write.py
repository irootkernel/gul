"""Focused T1 browser checks against the existing offline read/write fixture."""
import functools
import http.server
import os
import pathlib
import subprocess
import tempfile
import threading
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[2]
SESSION = "gul-t1-" + uuid.uuid4().hex[:8]
CSP = ("default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
       "connect-src 'self'; worker-src 'self'; manifest-src 'self'; base-uri 'none'; "
       "form-action 'none'; frame-ancestors 'none'")


def cli(directory, *args):
    result = subprocess.run(["playwright-cli", f"-s={SESSION}", *args], cwd=directory,
                            env={**os.environ, "TMPDIR": directory}, text=True, capture_output=True)
    if result.returncode or "### Error" in result.stdout:
        raise AssertionError(result.stdout + result.stderr)
    return result.stdout


class Handler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        if self.path.split("?", 1)[0] in ("/new", "/s/session-created"):
            self.path = "/index.html"
        super().do_GET()

    def end_headers(self):
        self.send_header("Content-Security-Policy", CSP)
        super().end_headers()


with tempfile.TemporaryDirectory(prefix="gul-t1-ui-", dir="/tmp") as scratch:
    directory = str(pathlib.Path(scratch).resolve())
    subprocess.run(["bun", "build", "frontend/browser/read.tsx", "--target", "browser", "--outdir", directory],
                   cwd=ROOT, check=True, capture_output=True)
    pathlib.Path(directory, "index.html").write_text(
        '<!doctype html><html lang="ko"><head><meta charset="UTF-8">'
        '<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">'
        '<link rel="stylesheet" href="/read.css"></head><body><div id="root"></div>'
        '<script type="module" src="/read.js"></script></body></html>')
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Handler, directory=directory))
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"http://127.0.0.1:{server.server_port}"
    opened = False
    try:
        open_args = ["open", url + "/new?empty=1"]
        if os.environ.get("GUL_TEST_HEADED") == "1":
            open_args.append("--headed")
        cli(directory, *open_args)
        opened = True
        cli(directory, "snapshot")
        for width, height in ((390, 844), (1440, 900)):
            code = r"""async page => {
              const external = [];
              const origin = BASE;
              const requests = request => {if (!request.url().startsWith(origin + "/")) external.push(request.url());};
              page.on('request', requests);
              await page.addInitScript(() => {
                window.fixtureCsp = [];
                document.addEventListener('securitypolicyviolation', e => window.fixtureCsp.push(e.violatedDirective));
              });
              await page.setViewportSize({width:WIDTH,height:HEIGHT});
              async function common() {
                const issue = await page.evaluate(async () => {
                  if (window.fixtureCsp.length) return 'CSP violation: ' + window.fixtureCsp;
                  if (localStorage.length || sessionStorage.length || (await caches.keys()).length) return 'browser persistence populated';
                  if (document.documentElement.scrollWidth > innerWidth + 1) return 'horizontal overflow';
                  if (/ATTEMPT_STATUS_|ATTEMPT_SUBSTATE_|SESSION_MODE_|REQUIRED_CLIENT_ACTION_|\/private\/.*carrier/.test(document.body.innerText)) return 'private path or raw enum in DOM';
                  for (const input of document.querySelectorAll('input:not([type=radio]),textarea,select')) {
                    if (input.getBoundingClientRect().height && parseFloat(getComputedStyle(input).fontSize) < 16) return 'input font below16';
                  }
                  for (const button of document.querySelectorAll('button')) {
                    if (button.getBoundingClientRect().height && button.getBoundingClientRect().height < 44) return 'button below44';
                  }
                  return '';
                });
                if (issue || external.length) throw Error(issue || 'external request');
              }
              await page.goto(BASE + '/new?empty=1');
              await page.getByRole('combobox', {name:'작업 폴더'}).waitFor();
              await page.waitForFunction(() => document.querySelector('select')?.value === 'workspace');
              if (await page.getByRole('radio').count() !== 2 || !await page.getByRole('radio').first().isChecked()) throw Error('creation modes');
              await common();
              const creationName = page.getByRole('textbox', {name:'세션 이름',exact:true});
              const creationPrompt = page.getByRole('textbox', {name:'첫 지시사항',exact:true});
              const startSession = page.getByRole('button', {name:'세션 시작',exact:true});
              await creationName.fill('한'.repeat(121));
              await startSession.click();
              await page.getByText('세션 이름은 제어 문자 없이 120자 이내로 입력해 주세요.',{exact:true}).waitFor();
              await creationName.fill('초안 회귀');
              await creationPrompt.fill(' ' + String.fromCodePoint(9, 0x85));
              await startSession.click();
              await page.getByText('첫 지시사항을 입력하거나 비워 둬 주세요.',{exact:true}).waitFor();
              await creationPrompt.fill('한'.repeat(87382));
              await startSession.click();
              await page.getByText('첫 지시사항을 256 KiB 이내로 줄여 주세요.',{exact:true}).waitFor();
              if (!await creationName.isEditable() || !await creationPrompt.isEditable() ||
                  await page.evaluate(() => window.fixtureWrites.createCalls) !== 0) throw Error('invalid fresh input became a frozen creation');
              await creationPrompt.fill('');
              await startSession.click();
              await page.waitForURL('**/s/session-created');
              if (await page.evaluate(() => window.fixtureWrites.createCalls) !== 1) throw Error('corrected input did not create exactly one session');
              const editor = page.getByRole('textbox', {name:'지시사항 초안',exact:true});
              const send = page.getByRole('button', {name:'전송',exact:true});
              await editor.fill('A private draft canary');
              await send.click();
              await page.getByText('요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.',{exact:true}).waitFor();
              if (!await editor.isEditable() || !await send.isDisabled()) throw Error('unknown locks editor or permits overlap');
              await editor.fill('B newer draft canary');
              await page.getByRole('button', {name:'초안 저장',exact:true}).click();
              await page.getByText('초안 저장됨 (r2)',{exact:true}).waitFor();
              const before = await page.evaluate(() => window.fixtureWrites);
              if (before.submitCalls !== 1 || before.submitFields.some(k => /content|prompt|attachments|writeIntent/i.test(k))) throw Error('Submit did not consume stored revision only');
              const box = await page.locator('.read-composer').boundingBox();
              if (!box || box.y < 0 || box.y + box.height > HEIGHT) throw Error('composer outside first viewport');
              await common();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-accept-submit')));
              await page.getByRole('button', {name:'결과 확인',exact:true}).click();
              await page.getByText('요청이 수락됐습니다. 실행 결과는 대화에서 확인해 주세요.',{exact:true}).waitFor();
              if (await editor.inputValue() !== 'B newer draft canary') throw Error('late acceptance erased B');
              await send.click();
              await page.getByRole('button', {name:'결과 확인',exact:true}).click();
              await page.waitForFunction(() => document.querySelector('.read-composer textarea')?.value === '');
              if (await page.evaluate(() => window.fixtureWrites.submitCalls) !== 2) throw Error('duplicate or missing dispatch');
              await common();
              await page.goto(BASE + '/new?empty=1&creation-unknown=1');
              await page.waitForFunction(() => document.querySelector('select')?.value === 'workspace');
              await page.getByRole('textbox',{name:'첫 지시사항',exact:true}).fill('보존된 생성 초안');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              if (!await page.locator('.read-form-card button[type=submit]').isDisabled() || await page.evaluate(() => window.fixtureWrites.createCalls) !== 1) throw Error('unknown creation permits a new-key duplicate');
              await common();
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              await page.waitForURL('**/s/session-created');
              await page.waitForFunction(() => document.querySelector('.read-composer textarea')?.value === '보존된 생성 초안');
              if (await page.evaluate(() => window.fixtureWrites.submitCalls) !== 0) throw Error('creation recovery auto-sent prompt');
              await common();
              await page.goto(BASE + '/new?empty=1&creation-unknown=1&creation-closable=1');
              await page.waitForFunction(() => document.querySelector('select')?.value === 'workspace');
              const firstPrompt = page.getByRole('textbox',{name:'첫 지시사항',exact:true});
              await firstPrompt.fill('종료 후에도 보존할 초안');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              const reconcile = page.getByRole('button', {name:'미확인 생성 요청 복구',exact:true});
              await reconcile.waitFor();
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              await reconcile.waitFor();
              await reconcile.click();
              await page.getByText('원래 요청은 수락 없이 종료됐습니다.',{exact:false}).waitFor();
              if (await reconcile.count() || await page.locator('.read-banner').getByRole('button',{name:'동일 요청 다시 확인',exact:true}).count()) throw Error('closed creation still offers recovery or replay');
              await page.getByRole('button',{name:'초안으로 가져오기',exact:true}).click();
              await page.waitForFunction(() => document.querySelector('.read-form-card textarea')?.disabled === false);
              if (await firstPrompt.inputValue() !== '종료 후에도 보존할 초안' ||
                  await page.evaluate(() => window.fixtureWrites.createCalls !== 1 || window.fixtureWrites.submitCalls !== 0)) throw Error('closure lost the draft or dispatched a Start/Turn');
              await common();
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              await page.waitForURL('**/s/session-created');
              if (await page.evaluate(() => window.fixtureWrites.createCalls !== 2)) throw Error('explicit new creation reused the closed key');
              await page.goto(BASE + '/new?empty=1&creation-unknown=1&creation-unrelated-refusal=1');
              const pendingPrompt = page.getByRole('textbox',{name:'첫 지시사항',exact:true});
              await pendingPrompt.fill('미확인 생성의 원래 초안');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              const otherAttempt = page.getByRole('status').filter({has:page.getByRole('heading',{name:'별개의 생성 요청',exact:true})});
              await otherAttempt.getByRole('button',{name:'초안으로 가져오기',exact:true}).click();
              await otherAttempt.waitFor({state:'detached'});
              if (!await pendingPrompt.isDisabled() || await pendingPrompt.inputValue() !== '미확인 생성의 원래 초안' ||
                  await page.evaluate(() => window.fixtureWrites.createCalls) !== 1) throw Error('unrelated recovery replaced or unlocked the pending creation');
              await page.goto(BASE + '/new?empty=1&creation-loss-before-store=1&creation-unrelated-refusal=1');
              const previous = page.getByRole('status').filter({has:page.getByRole('heading',{name:'별개의 생성 요청',exact:true})});
              await previous.getByRole('button',{name:'결과 확인',exact:true}).click();
              await page.getByRole('textbox',{name:'첫 지시사항',exact:true}).fill('기존 요청 확인 뒤 새로 입력한 초안');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              const retryCreation = page.locator('.read-form-card').getByRole('button',{name:'동일 요청 다시 확인',exact:true});
              await retryCreation.click();
              await page.waitForURL('**/s/session-created');
              if (!await page.evaluate(() => {
                const {createKeys, createCalls} = window.fixtureWrites;
                return createCalls === 1 && createKeys.length === 2 && createKeys[0] === createKeys[1];
              })) throw Error('earlier recovery prevented the lost creation from retrying with its original key');
              await page.goto(BASE + '/new?empty=1&workspace-inventory-unavailable=1');
              const inventory = page.getByRole('alert',{name:'최근 작업 폴더',exact:true});
              await inventory.getByText('작업 폴더를 확인하지 못했습니다. 다시 확인해 주세요.',{exact:true}).waitFor();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-workspaces-ready')));
              await inventory.getByRole('button',{name:'다시 확인',exact:true}).click();
              await inventory.waitFor({state:'detached'});
              await page.getByRole('combobox',{name:'작업 폴더',exact:true}).getByRole('option',{name:'검증 작업 폴더',exact:true}).waitFor({state:'attached'});
              await page.goto(BASE + '/new?empty=1&submit-transport-loss=1');
              await page.waitForFunction(() => document.querySelector('select')?.value === 'workspace');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              await page.waitForURL('**/s/session-created');
              await editor.fill('A transport loss');
              await send.click();
              await page.getByRole('button',{name:'결과 확인',exact:true}).waitFor();
              await editor.fill('B after transport loss');
              await page.getByRole('button',{name:'초안 저장',exact:true}).click();
              await page.getByText('초안 저장됨 (r2)',{exact:true}).waitFor();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-recovery-needed')));
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              await page.getByText('호스트에서 저장 상태 복원이 필요합니다.',{exact:true}).waitFor();
              await common();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-refuse-submit')));
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              await page.getByText('요청 당시 쓰기 점유자: busy-run (public-profile)',{exact:true}).waitFor();
              await common();
              await editor.fill('local conflict canary');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-draft-conflict')));
              await page.getByRole('button',{name:'초안 저장',exact:true}).click();
              await page.getByText('저장된 초안과 이 화면의 편집 내용이 다릅니다.',{exact:true}).waitFor();
              await common();
              await page.getByRole('button',{name:'내 내용 유지',exact:true}).click();
              await page.getByText('초안 저장됨 (r4)',{exact:true}).waitFor();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-accept-submit')));
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              await page.getByText('요청이 수락됐습니다. 실행 결과는 대화에서 확인해 주세요.',{exact:true}).waitFor();
              if (!await send.isEnabled() || await page.getByRole('button',{name:'동일 요청 다시 확인',exact:true}).count()) throw Error('recovered acceptance retained transport fence');
              await send.click();
              if (await page.evaluate(() => window.fixtureWrites.submitCalls) !== 2) throw Error('new intent after recovered acceptance missing');
              await common();
              await page.goto(BASE + '/new?empty=1&creation-unknown=1&missing-initial=1');
              await page.waitForFunction(() => document.querySelector('select')?.value === 'workspace');
              await page.getByRole('textbox',{name:'첫 지시사항',exact:true}).fill('lost initial source');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              await page.waitForURL('**/s/session-created');
              await page.getByText('세션 생성은 확인됐지만 보존된 첫 지시사항을 불러올 수 없습니다. 필요한 내용을 새 초안에 직접 입력해 주세요.',{exact:true}).waitFor();
              if (await editor.inputValue() !== '' || await page.evaluate(() => window.fixtureWrites.submitCalls) !== 0) throw Error('unavailable initial input was fabricated or sent');
              await common();
              await page.goto(BASE + '/new?empty=1&legacy-manual=1');
              await page.waitForFunction(() => document.querySelector('select')?.value === 'workspace');
              await page.getByRole('button',{name:'세션 시작',exact:true}).click();
              await page.waitForURL('**/s/session-created');
              await page.getByRole('button',{name:'수동 확인 기록',exact:true}).waitFor();
              if (await send.isEnabled()) throw Error('legacy work bypassed explicit review');
              await common();
              await page.getByRole('button',{name:'수동 확인 기록',exact:true}).click();
              await page.getByText('요청 확인 기록을 정리했습니다. 실제 처리 결과는 바뀌지 않습니다.',{exact:true}).waitFor();
              if (await page.evaluate(() => window.fixtureWrites.submitCalls) !== 0) throw Error('manual acknowledgement resent uncertain work');
              await editor.fill('a distinct new task after manual review');
              await page.getByRole('button',{name:'초안 저장',exact:true}).click();
              await page.getByText('초안 저장됨 (r1)',{exact:true}).waitFor();
              await send.click();
              if (await page.evaluate(() => window.fixtureWrites.submitCalls) !== 1) throw Error('explicit new work remained permanently blocked');
              await common();
              page.off('request', requests);
            }"""
            code = code.replace("BASE", repr(url)).replace("WIDTH", str(width)).replace("HEIGHT", str(height))
            cli(directory, "run-code", code)
        print("T1 offline UI passed: workspace and creation modes, original-key closure and draft restoration, stored-revision submit, recovery without auto-send, and UI boundary checks at 390x844 and 1440x900")
    finally:
        if opened:
            cli(directory, "close")
        server.shutdown()
        server.server_close()
        thread.join()
