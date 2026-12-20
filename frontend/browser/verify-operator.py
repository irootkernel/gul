"""Offline E16-T2 operator campaign against the shared ReadApp and typed v2 fixture."""
import functools
import http.server
import json
import os
import pathlib
import subprocess
import tempfile
import threading
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[2]
SESSION = "gul-t2-" + uuid.uuid4().hex[:8]
CSP = ("default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
       "connect-src 'self'; worker-src 'self'; manifest-src 'self'; base-uri 'none'; "
       "form-action 'none'; frame-ancestors 'none'")


def cli(directory, *args):
    result = subprocess.run(["playwright-cli", "--config", str(pathlib.Path(directory, "playwright.json")), f"-s={SESSION}", *args], cwd=directory,
                            env={**os.environ, "TMPDIR": directory}, text=True, capture_output=True)
    if result.returncode or "### Error" in result.stdout:
        raise AssertionError(result.stdout + result.stderr)
    return result.stdout


class Handler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        if self.path.split("?", 1)[0] == "/s/session-one":
            self.path = "/index.html"
        super().do_GET()

    def end_headers(self):
        self.send_header("Content-Security-Policy", CSP)
        super().end_headers()


with tempfile.TemporaryDirectory(prefix="gul-t2-ui-", dir="/tmp") as scratch:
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
    pathlib.Path(directory, "playwright.json").write_text(json.dumps({
        "browser": {"browserName": "chromium", "launchOptions": {"channel": "chrome", "headless": os.environ.get("GUL_TEST_HEADED") != "1"}},
    }))
    opened = False
    try:
        cli(directory, "open", url + "/s/session-one?operator=1")
        opened = True
        cli(directory, "snapshot")
        for width, height in ((390, 844), (1440, 900)):
            code = r"""async page => {
              const external = [];
              const origin = BASE;
              const listener = request => {if (!request.url().startsWith(origin + "/")) external.push(request.url());};
              page.on('request', listener);
              await page.addInitScript(() => {
                window.fixtureCsp = [];
                document.addEventListener('securitypolicyviolation', e => window.fixtureCsp.push(e.violatedDirective));
              });
              await page.setViewportSize({width:WIDTH,height:HEIGHT});
              page.setDefaultTimeout(10000);
              async function common() {
                const issue = await page.evaluate(async () => {
                  if (window.fixtureCsp.length) return 'CSP violation';
                  if (localStorage.length || sessionStorage.length || (await caches.keys()).length) return 'browser persistence populated';
                  if (document.documentElement.scrollWidth > innerWidth + 1) return 'horizontal overflow';
                  if (/INTERACTION_STATE_|RUN_ACTION_STATUS_|OPERATOR_ACTION_|REQUIRED_CLIENT_ACTION_|\/private\//.test(document.body.innerText)) return 'private path or raw enum';
                  for (const node of document.querySelectorAll('input,textarea,select')) {
                    if (node.getBoundingClientRect().height && parseFloat(getComputedStyle(node).fontSize) < 16) return 'input font below16';
                  }
                  for (const node of document.querySelectorAll('button')) {
                    if (node.getBoundingClientRect().height && node.getBoundingClientRect().height < 44) return 'target below44';
                  }
                  return '';
                });
                if (issue || external.length) throw Error(issue || 'external request');
              }
              await page.goto(BASE + '/s/session-one?operator=1');
              const input = page.locator('[data-interaction-id="' + 'a'.repeat(64) + '"]');
              await input.getByRole('textbox',{name:'답변',exact:true}).fill('ordinary answer draft');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-operator-update')));
              await page.waitForTimeout(5500);
              if (await input.getByRole('textbox',{name:'답변',exact:true}).inputValue() !== 'ordinary answer draft') throw Error('ordinary answer lost on revision update');
              await common();
              await page.getByRole('button',{name:'작업 중단',exact:true}).click();
              const dialog = page.getByRole('dialog');
              await dialog.waitFor();
              if (await page.evaluate(() => window.fixtureOperator.interrupt) !== 0) throw Error('Stop dispatched before confirmation');
              await common();
              await dialog.getByRole('button',{name:'돌아가기',exact:true}).click();
              if (await page.evaluate(() => window.fixtureOperator.interrupt) !== 0) throw Error('cancel sent Stop');
              await page.getByRole('button',{name:'작업 중단',exact:true}).click();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.getByText('요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.',{exact:true}).first().waitFor();
              if (await page.evaluate(() => window.fixtureOperator.interrupt) !== 1) throw Error('Stop duplicated');
              if (await page.getByText('해당 작업의 종료 상태를 확인했습니다.',{exact:true}).count()) throw Error('unknown Stop shown as terminal');
              await page.goto(BASE + '/s/session-one?operator=1');
              const closeSwitch=page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true});
              await closeSwitch.waitFor();
              if (await closeSwitch.getAttribute('aria-checked') !== 'false') throw Error('close switch preselected');
              const hint=await closeSwitch.getAttribute('aria-describedby');
              if (!hint || !(await page.locator('[id="'+hint+'"]').innerText()).includes('켜면 종료 확인창')) throw Error('switch does not announce confirmation');
              await closeSwitch.focus();
              await page.keyboard.press('Space');
              await dialog.waitFor();
              if (await dialog.getByRole('checkbox').isChecked() || !await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled() || await page.evaluate(() => window.fixtureOperator.close) !== 0) throw Error('close consent was prechecked or dispatched early');
              if (!await dialog.evaluate(node=>node.contains(document.activeElement))) throw Error('sheet focus missing');
              await page.keyboard.press('Escape');
              await dialog.waitFor({state:'hidden'});
              if (!await closeSwitch.evaluate(node=>node===document.activeElement) || await closeSwitch.getAttribute('aria-checked') !== 'false') throw Error('cancel did not reset/focus switch');
              await closeSwitch.click();
              const consent=dialog.getByRole('checkbox');
              if (await consent.isChecked() || !await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled()) throw Error('close without live consent');
              await consent.check();
              if (await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled()) throw Error('checked consent did not enable confirm');
              await consent.uncheck();
              if (!await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled() || await page.evaluate(() => window.fixtureOperator.close) !== 0) throw Error('close without live consent');
              await dialog.getByRole('button',{name:'돌아가기',exact:true}).click();
              await page.evaluate(()=>{window.fixtureCloseGestures=0;document.addEventListener('click',()=>window.fixtureCloseGestures++);});
              await closeSwitch.click();
              await dialog.getByRole('checkbox').check();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              if (await page.evaluate(()=>window.fixtureCloseGestures) !== 3) throw Error('steady running Close exceeded expected gestures');
              await page.getByText('전체 세션의 종료 진행을 확인하고 있습니다.',{exact:true}).waitFor();
              if (await page.evaluate(() => window.fixtureOperator.close) !== 1) throw Error('Close duplicated');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-operator-stalled')));
              await page.getByText('종료 진행이 오래 바뀌지 않았습니다. 현재 상태와 필요한 조치를 확인해 주세요.',{exact:true}).waitFor({timeout:10000});
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-operator-progress')));
              await page.getByText('전체 세션의 종료 진행을 확인하고 있습니다.',{exact:true}).waitFor();
              await common();

              await page.goto(BASE + '/s/session-one?operator=1');
              const command=page.locator('[data-interaction-id="'+'b'.repeat(64)+'"]');
              await command.getByRole('button',{name:'거절',exact:true}).click();
              await command.getByText('거절했습니다',{exact:true}).waitFor();
              const file=page.locator('[data-interaction-id="'+'c'.repeat(64)+'"]');
              await file.getByRole('button',{name:'취소',exact:true}).click();
              await file.getByText('취소했습니다',{exact:true}).waitFor();
              await input.getByRole('textbox',{name:'답변',exact:true}).fill('normal answer');
              await input.getByRole('button',{name:'답변 보내기',exact:true}).click();
              await input.getByText('답변했습니다',{exact:true}).waitFor();
              await common();

              await page.goto(BASE + '/s/session-one?operator=1');
              await input.getByRole('button',{name:'답변 보내기',exact:true}).click();
              await input.getByRole('alert').filter({hasText:'요청을 처리하지 못했습니다. 입력과 최신 상태를 확인해 주세요.'}).waitFor();
              if (await input.getByRole('button',{name:'답변 보내기',exact:true}).isDisabled() || await input.getByText('요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.',{exact:true}).count() || await page.evaluate(()=>window.fixtureOperator.resolve)!==0) throw Error('pre-dispatch validation became uncertain or dispatched');
              await input.getByRole('textbox',{name:'답변',exact:true}).fill('corrected answer');
              await input.getByRole('button',{name:'답변 보내기',exact:true}).click();
              await input.getByText('답변했습니다',{exact:true}).waitFor();
              if(await page.evaluate(()=>window.fixtureOperator.resolve)!==1 || await page.evaluate(()=>window.fixtureOperator.resolveCalls)!==2) throw Error('corrected answer did not dispatch exactly once');
              await common();
              await page.goto(BASE + '/s/session-one?operator=1&operator-transport-error=1');
              await input.getByRole('textbox',{name:'답변',exact:true}).fill('uncertain answer');
              await input.getByRole('button',{name:'답변 보내기',exact:true}).click();
              await input.getByText('요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.',{exact:true}).waitFor();
              if(!await input.getByRole('button',{name:'답변 보내기',exact:true}).isDisabled()) throw Error('untyped failure enabled a new answer');
              await common();

              await page.goto(BASE + '/s/session-one?operator=1&receipt-delay=1');
              await input.getByRole('textbox',{name:'답변',exact:true}).fill('accepted answer');
              await input.getByRole('button',{name:'답변 보내기',exact:true}).click();
              await input.getByText('응답이 접수됐습니다',{exact:true}).waitFor();
              if(!await input.getByRole('button',{name:'답변 보내기',exact:true}).isDisabled() || !await input.getByRole('textbox',{name:'답변',exact:true}).isDisabled() || await command.getByRole('button',{name:'이번만 승인',exact:true}).isDisabled() || await page.evaluate(()=>window.fixtureOperator.resolve)!==1) throw Error('accepted answer awaits refetch before local lock or blocks other interaction');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-release-card')));
              await common();

              await page.goto(BASE + '/s/session-one?operator=1&secret=1&operator-unknown=1');
              const protectedInput=input.locator('input[type=password]');
              await protectedInput.fill('protected-input-canary');
              await input.getByRole('button',{name:'답변 보내기',exact:true}).click();
              await input.getByRole('button',{name:'보호 입력 다시 보내기',exact:true}).waitFor();
              if (await protectedInput.inputValue()) throw Error('protected input retained');
              if (await page.getByRole('button',{name:'원래 요청 다시 보내기',exact:true}).count()) throw Error('protected reply offers replay');
              await protectedInput.fill('new-protected-value');
              await input.getByRole('button',{name:'보호 입력 다시 보내기',exact:true}).click();
              await input.getByText('답변했습니다',{exact:true}).waitFor();
              if (await protectedInput.inputValue() || await page.evaluate(()=>window.fixtureOperator.reenter)!==1) throw Error('reentry did not clear');
              await common();

              await page.goto(BASE + '/s/session-one?operator=1');
              await input.getByRole('textbox',{name:'답변',exact:true}).waitFor();
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-operator-elsewhere')));
              await input.getByText('다른 화면에서 처리됐습니다',{exact:true}).waitFor({timeout:10000});
              if (!await input.getByRole('button',{name:'답변 보내기',exact:true}).isDisabled()) throw Error('resolved elsewhere remains actionable');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-operator-external')));
              await page.getByText('이 기기에서는 복구할 수 없습니다. 로컬 런타임에서 제공자 연결과 Controller 설정을 확인·복구해 주세요.',{exact:true}).waitFor({timeout:10000});
              if (await page.getByRole('button',{name:'런타임 복구',exact:true}).count() || !await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).isDisabled()) throw Error('operator action offers in-product mutation');
              await common();

              await page.goto(BASE + '/s/session-one?operator=1');
              await command.getByRole('button',{name:'이번만 승인',exact:true}).click();
              await command.getByText('승인했습니다',{exact:true}).waitFor();
              const unsupported=page.locator('[data-interaction-id="'+'d'.repeat(64)+'"]');
              await unsupported.getByText('이 요청은 여기서 처리할 수 없습니다. 로컬 런타임에서 확인해 주세요',{exact:true}).waitFor();
              if (await unsupported.locator('button:not(:disabled)').count()) throw Error('unsupported request acquired controls');
              for (const [event, copy] of [
                ['fixture-operator-expired','응답 기한이 지났습니다'],
                ['fixture-operator-acknowledged','응답이 접수됐습니다'],
                ['fixture-operator-provider-failed','제공자가 응답을 처리하지 못했습니다'],
                ['fixture-operator-stale','변경된 요청입니다. 현재 상태를 확인해 주세요'],
              ]) {
                await page.goto(BASE + '/s/session-one?operator=1');
                await input.getByRole('textbox',{name:'답변',exact:true}).waitFor();
                await page.evaluate(event => window.dispatchEvent(new Event(event)),event);
                await input.getByText(copy,{exact:true}).waitFor();
                if (await input.locator('button:not(:disabled)').count() || !await input.getByRole('textbox',{name:'답변',exact:true}).isDisabled()) throw Error('terminal/stale input remains actionable');
                await common();
              }

              await page.goto(BASE + '/s/session-one?operator=1');
              await input.getByRole('textbox',{name:'답변',exact:true}).waitFor();
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-unresolved')));
              await input.getByText('상태를 확인해 주세요',{exact:true}).waitFor();
              await input.getByText('요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.',{exact:true}).waitFor();
              if (await input.getByText('다른 화면에서 처리됐습니다',{exact:true}).count() || await input.getByText('응답이 접수됐습니다',{exact:true}).count() || await input.getByRole('button',{name:'원래 요청 다시 보내기',exact:true}).count() || !await input.getByRole('button',{name:'답변 보내기',exact:true}).isDisabled()) throw Error('unresolved attempt became accepted or replayable');
              await common();
              await page.goto(BASE + '/s/session-one?operator=1&stop-ack=1');
              const stop=page.getByRole('button',{name:'작업 중단',exact:true});
              await stop.click();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.getByText('중단을 요청했습니다. 실제 작업 상태를 확인하고 있습니다.',{exact:true}).waitFor();
              if (!await stop.isDisabled()) throw Error('acknowledged same-turn Stop offers a duplicate');
              await page.evaluate(() => window.dispatchEvent(new Event('fixture-operator-new-turn')));
              await stop.click();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.waitForFunction(() => window.fixtureOperator.interrupt === 2);
              const stopKeys=await page.evaluate(()=>window.fixtureOperator.runKeys);
              if (stopKeys.length!==2 || stopKeys[0]===stopKeys[1]) throw Error('new Turn reused old Stop intent');
              await page.goto(BASE + '/s/session-one?operator=1');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-reject-close')));
              for (let i=0;i<2;i++) {
                await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).click();
                if (await dialog.getByRole('checkbox').isChecked()) throw Error('close consent was prechecked');
                await dialog.getByRole('checkbox').check();
                await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
                await page.getByText(i===0?'요청이 거절됐습니다. 현재 상태를 확인해 주세요.':'전체 세션의 종료 진행을 확인하고 있습니다.',{exact:true}).waitFor();
              }
              const closeKeys=await page.evaluate(()=>window.fixtureOperator.runKeys);
              await page.goto(BASE + '/s/session-one?operator=1&idle-operator=1');
              await page.getByRole('button',{name:'세션 닫기',exact:true}).click();
              await dialog.waitFor();
              if (await dialog.getByRole('checkbox').count()) throw Error('idle Close unexpectedly requires interrupt consent');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-running')));
              await dialog.getByRole('checkbox').waitFor();
              if (await dialog.getByRole('checkbox').isChecked() || !await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled()) throw Error('new work inherited idle consent');
              if (await page.evaluate(()=>window.fixtureOperator.close) !== 0) throw Error('state transition dispatched Close');
              await dialog.getByRole('checkbox').check();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.waitForFunction(()=>window.fixtureOperator.close===1);
              await page.goto(BASE + '/s/session-one?operator=1');
              await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).click();
              await dialog.getByRole('checkbox').check();
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-new-turn')));
              await page.waitForFunction(()=>{const c=document.querySelector('[role=dialog] input[type=checkbox]');return c&&!c.checked;});
              if (!await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled()) throw Error('new Turn retained old consent');
              await dialog.getByRole('button',{name:'돌아가기',exact:true}).click();
              if (await page.evaluate(()=>window.fixtureOperator.close) !== 0) throw Error('new Turn sent Close');
              await page.goto(BASE + '/s/session-one?operator=1&stop-delay=1');
              await stop.click();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.waitForFunction(()=>window.fixtureOperator.interrupt===1);
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-new-turn')));
              await page.waitForTimeout(5500);
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-operator-finish-stop')));
              await dialog.waitFor({state:'hidden'});
              if (await page.getByText('중단을 요청했습니다. 실제 작업 상태를 확인하고 있습니다.',{exact:true}).count()) throw Error('late old-Turn response repainted new work');
              await stop.click();
              await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.waitForFunction(()=>window.fixtureOperator.interrupt===2);
              const delayedKeys=await page.evaluate(()=>window.fixtureOperator.runKeys);
              if(delayedKeys[0]===delayedKeys[1])throw Error('late response restored retired intent');

              if (closeKeys.length!==2 || closeKeys[0]===closeKeys[1]) throw Error('fresh Close reused rejected intent');
              await common();
              page.removeListener('request',listener);
            }"""
            code = code.replace("BASE", repr(url)).replace("WIDTH", str(width)).replace("HEIGHT", str(height))
            cli(directory, "run-code", code)
            print(f"PASS E16-T2 operator viewport {width}x{height}", flush=True)
    finally:
        if opened:
            try:
                cli(directory, "close")
            except AssertionError:
                pass
        server.shutdown()
        server.server_close()
        thread.join()
