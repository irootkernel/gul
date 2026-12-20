"""Mounted T10 session controls in local Mac Chrome; constructed provider inputs."""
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
SESSION = "gul-session-" + uuid.uuid4().hex[:10]


class Handler(http.server.SimpleHTTPRequestHandler):
    def do_GET(self):
        if self.path.split("?", 1)[0] not in ("/read.js", "/read.css"):
            self.path = "/index.html"
        super().do_GET()

    def log_message(self, *_args):
        pass


def cli(directory, *args):
    result = subprocess.run(
        ["playwright-cli", f"-s={SESSION}", *args], cwd=directory,
        env={**os.environ, "TMPDIR": str(directory)}, capture_output=True, text=True,
    )
    if result.returncode or "### Error" in result.stdout:
        diagnostic = subprocess.run(
            ["playwright-cli", f"-s={SESSION}", "eval", "() => document.body.innerText.slice(0,5000)"],
            cwd=directory, capture_output=True, text=True,
        )
        raise AssertionError(result.stdout + result.stderr + "\n" + diagnostic.stdout)


def check(directory, code):
    cli(directory, "run-code", "async page => {" + code + "}")


with tempfile.TemporaryDirectory(prefix="gul-session-controls-", dir="/tmp") as temporary:
    directory = pathlib.Path(temporary).resolve()
    subprocess.run(
        ["bun", "build", "frontend/browser/read.tsx", "--target", "browser", "--outdir", str(directory)],
        cwd=ROOT, check=True, capture_output=True,
    )
    (directory / "index.html").write_text(
        '<!doctype html><html lang="ko"><head><meta charset="UTF-8">'
        '<meta name="viewport" content="width=device-width,initial-scale=1">'
        '<link rel="stylesheet" href="/read.css"></head><body style="margin:0">'
        '<div id="root"></div><script type="module" src="/read.js"></script></body></html>'
    )
    config = directory / "playwright.json"
    config.write_text(json.dumps({
        "browser": {"browserName": "chromium", "launchOptions": {"channel": "chrome", "headless": os.environ.get("GUL_TEST_HEADED") != "1"}},
        "outputDir": str(directory / "artifacts"),
    }))
    server = http.server.ThreadingHTTPServer(
        ("127.0.0.1", 0), functools.partial(Handler, directory=str(directory)),
    )
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"http://127.0.0.1:{server.server_port}/s/session-one"
    try:
        cli(directory, "open", url + "?t10&writer&t10-desktop", "--config=" + str(config))
        cli(directory, "snapshot")
        for width, height in ((390, 844), (1440, 900)):
            cli(directory, "goto", url + "?t10&writer&t10-desktop")
            cli(directory, "snapshot")
            check(directory, f"await page.setViewportSize({{width:{width},height:{height}}});")
            check(directory, """
              await page.getByRole('heading',{name:'한글 읽기 세션',exact:true}).waitFor();
              await page.getByText('파일 수정 가능',{exact:true}).first().waitFor();
              await page.getByText('현재 이 세션이 쓰기 담당입니다.',{exact:true}).waitFor();
              await page.locator('summary').filter({hasText:'세션 관리'}).click();
              await page.getByRole('button',{name:'이름 변경',exact:true}).click();
              const name=page.getByRole('textbox',{name:'세션 이름',exact:true});
              await name.waitFor();
              if (!await name.evaluate(e=>e===document.activeElement)) throw Error('Rename did not focus input');
              await name.fill('취소할 이름');
              await name.press('Escape');
              if (!await page.getByRole('button',{name:'이름 변경',exact:true}).evaluate(e=>e===document.activeElement)) throw Error('Rename cancellation lost focus');
              await page.getByRole('button',{name:'이름 변경',exact:true}).click();
              await page.getByRole('textbox',{name:'세션 이름',exact:true}).fill('새 한글 세션 이름');
              await page.getByRole('button',{name:'이름 저장',exact:true}).click();
              await page.getByRole('heading',{name:'새 한글 세션 이름',exact:true}).waitFor();
              await page.evaluate(()=>window.fixtureSettings.adoption='cancel');
              await page.getByRole('button',{name:'준비된 Controller 적용',exact:true}).click();
              await page.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.getByText('파일 선택을 취소했습니다. 변경된 내용은 없습니다.',{exact:true}).waitFor();
              if (await page.getByRole('alert').count()) throw Error('Picker cancellation shown as an error');
              await page.evaluate(()=>window.fixtureSettings.adoption='success');
              await page.getByRole('button',{name:'준비된 Controller 적용',exact:true}).click();
              await page.getByRole('dialog',{name:'Controller 파일을 선택할까요?'}).waitFor();
              await page.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.waitForFunction(()=>window.fixtureSettings.calls.adopt===2);
              await page.getByRole('button',{name:'쓰기 점유 해제',exact:true}).click();
              await page.getByRole('dialog',{name:'쓰기 점유를 해제할까요?'}).waitFor();
              await page.getByRole('button',{name:'확인 후 요청',exact:true}).click();
              await page.waitForFunction(()=>window.fixtureOperator.release===1);
              const release=page.getByRole('button',{name:'쓰기 점유 해제',exact:true});
              await page.waitForFunction(()=>document.querySelector('section[aria-label="작업 제어"]').innerText.includes('결과'));
              if (!await release.isDisabled()) throw Error('Unknown release allowed mutation retry');
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              if (await page.evaluate(()=>window.fixtureOperator.release)!==1) throw Error('Check outcome resent tokenless mutation');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-original-scope-unavailable')));
              await page.getByText('이전 Controller에 묶인 미확정 요청입니다. 현재 Controller로 확인하거나 재전송할 수 없습니다. 이 Mac의 외부 관리 절차에서 원래 권한과 요청 상태를 확인해 주세요. 기록은 그대로 보존합니다.',{exact:true}).waitFor();
              if (await page.getByRole('button',{name:'결과 확인',exact:true}).count()) throw Error('New Controller offered old-scope lookup');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-current-unknown')));
              await page.getByText('별도로 진행한 요청의 현재 상태를 확인해 주세요.',{exact:true}).waitFor({timeout:10000});
              await page.getByRole('button',{name:'결과 확인',exact:true}).click();
              if (await page.evaluate(()=>window.fixtureOperator.release)!==1) throw Error('Current read-only check replayed old release');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-current-known')));
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-writer-foreign')));
              await page.getByText('현재 다른 세션이 쓰기를 점유하고 있습니다.',{exact:true}).waitFor({timeout:10000});
              if (!await release.isDisabled()) throw Error('Foreign writer release was offered');
              await page.getByText('파일 수정 가능',{exact:true}).first().waitFor();
              if (await page.evaluate(()=>window.fixtureOperator.release)!==1) throw Error('Observed foreign writer replayed release');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-t10-fresh')));
              await page.locator('.read-pill-auto').first().waitFor();
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-t10-stale')));
              await page.getByText('실효 권한: 현재 상태 미확인',{exact:true}).first().waitFor();
              if (await page.locator('.read-pill-auto').count()) throw Error('Stale authority claimed autonomy');
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-t10-fresh')));
              await page.locator('.read-pill-auto').first().waitFor();
              await page.evaluate(()=>window.dispatchEvent(new Event('fixture-t10-unverified')));
              await page.getByText('실효 권한: 쓰기 권한 활성 (정책 미확인)',{exact:true}).first().waitFor();
              if (await page.locator('.read-pill-auto').count()) throw Error('Unverified policy claimed autonomy');
              if (await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1)) throw Error('Session controls overflowed viewport');
            """)
            evidence = os.environ.get("GUL_UI_EVIDENCE_DIR")
            if evidence:
                destination = pathlib.Path(evidence).resolve()
                destination.mkdir(mode=0o700, parents=True, exist_ok=True)
                check(directory, "await page.screenshot({path:" + json.dumps(str(destination / f"session-controls-{width}.png")) + "});")
        cli(directory, "goto", url + "?t10&writer")
        cli(directory, "snapshot")
        check(directory, """
          await page.getByRole('heading',{name:'한글 읽기 세션',exact:true}).waitFor();
          await page.locator('summary').filter({hasText:'세션 관리'}).click();
          if (await page.getByRole('button',{name:'준비된 Controller 적용',exact:true}).count())
            throw Error('Remote browser exposed native Controller selection');
          if ((await page.locator('body').innerText()).includes('/fixture/bin/'))
            throw Error('Remote browser exposed local configuration path');
        """)
        print("PASS: local Chrome narrow/wide rename, native-selection fixture, single tokenless release, read-only outcome check, foreign holder, stable mode, stale/unverified access and remote boundary")
    finally:
        try:
            cli(directory, "close")
        finally:
            server.shutdown()
            server.server_close()
            thread.join()
