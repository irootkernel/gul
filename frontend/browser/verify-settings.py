"""Mounted Settings functional checks in local Chrome; no provider, account or host trust changes."""
import functools
import http.server
import json
import os
import pathlib
import ssl
import subprocess
import tempfile
import threading
import uuid
from urllib.parse import urlsplit

ROOT = pathlib.Path(__file__).resolve().parents[2]
SESSION = "gul-settings-" + uuid.uuid4().hex[:10]


class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def do_GET(self):
        if urlsplit(self.path).path not in ("/setup.js", "/setup.css"):
            self.path = "/index.html"
        super().do_GET()

    def log_message(self, *_args):
        pass


def cli(directory, *args):
    result = subprocess.run(
        ["playwright-cli", f"-s={SESSION}", *args], cwd=directory,
        env={**os.environ, "TMPDIR": str(directory)}, capture_output=True, text=True,
    )
    if result.returncode != 0 or "### Error" in result.stdout:
        diagnostic = subprocess.run(["playwright-cli", f"-s={SESSION}", "eval", "() => document.body.innerText.slice(0,5000)"], cwd=directory, capture_output=True, text=True)
        raise AssertionError(result.stdout + result.stderr + "\\nVisible fixture state:\\n" + diagnostic.stdout)


def check(directory, code):
    cli(directory, "run-code", "async page => {" + code + "}")


with tempfile.TemporaryDirectory(prefix="gul-settings-", dir="/tmp") as temporary:
    directory = pathlib.Path(temporary).resolve()
    subprocess.run(
        ["bun", "build", "frontend/browser/settings-setup.tsx", "--target", "browser",
         "--outdir", str(directory), "--entry-naming", "setup.[ext]"],
        cwd=ROOT, check=True, capture_output=True,
    )
    (directory / "index.html").write_text(
        '<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1">'
        '<link rel="stylesheet" href="/setup.css"></head><body><div id="root"></div>'
        '<script type="module" src="/setup.js"></script></body></html>'
    )
    subprocess.run(
        ["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
         "-keyout", str(directory / "key.pem"), "-out", str(directory / "cert.pem"),
         "-days", "1", "-subj", "/CN=127.0.0.1"],
        check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )
    os.chmod(directory / "key.pem", 0o600)
    config = directory / "playwright.json"
    config.write_text(json.dumps({
        "browser": {"browserName": "chromium", "launchOptions": {"channel": "chrome", "headless": False},
                    "contextOptions": {"ignoreHTTPSErrors": True, "viewport": {"width": 390, "height": 844}}},
        "outputDir": str(directory / "artifacts"),
    }))
    server = http.server.ThreadingHTTPServer(
        ("127.0.0.1", 0), functools.partial(QuietHandler, directory=str(directory)),
    )
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(directory / "cert.pem", directory / "key.pem")
    server.socket = tls.wrap_socket(server.socket, server_side=True)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"https://127.0.0.1:{server.server_port}/"
    try:
        cli(directory, "open", url, "--config=" + str(config))
        cli(directory, "snapshot")
        check(directory, """
          const password = 'settings fixture password 한글 😀';
          await page.getByLabel('비밀번호', {exact:true}).fill(password);
          await page.getByRole('button', {name:'비밀번호 설정',exact:true}).click();
          await page.getByRole('heading', {name:'Gul에 로그인',exact:true}).waitFor();
          await page.getByLabel('비밀번호', {exact:true}).fill(password);
          await page.getByRole('button', {name:'Gul에 로그인',exact:true}).click();
          await page.getByRole('heading', {name:'Gul 초기 설정',exact:true}).waitFor();
          if (!await page.getByRole('button',{name:'초기 설정 마치기'}).isDisabled())
            throw Error('Incomplete setup was enabled');
          await page.getByRole('button', {name:'Mac에서 폴더 선택',exact:true}).click();
          await page.getByRole('heading', {name:'Mac에서 고른 폴더'}).waitFor();
          await page.getByRole('button', {name:'준비된 Role·정책 캡처 선택',exact:true}).click();
          await page.getByRole('textbox', {name:'Tailnet 주소 (예: my-mac.example.ts.net)',exact:true}).fill('gul-mac.example.ts.net');
          await page.getByRole('button', {name:'연결 주소 저장',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.settings.tailnetSaved==='gul-mac.example.ts.net:443');
          if (!await page.getByRole('button',{name:'초기 설정 마치기'}).isDisabled()) throw Error('Pending host config completed');
          await page.evaluate(() => {window.fixtureSetup.settings.tailnetEffective=window.fixtureSetup.settings.tailnetSaved;});
          await page.getByRole('button',{name:'연결 상태 다시 확인',exact:true}).click();
          await page.getByRole('button', {name:'초기 설정 마치기',exact:true}).click();
          await page.getByRole('heading', {name:'받은함',exact:true}).waitFor();
          const result = await page.evaluate(() => window.fixtureSetup);
          if (result.passwordSet!==1 || result.login!==1 || result.settings.calls.native!==1 ||
              result.settings.calls.import!==1 || result.settings.calls.complete!==1 ||
              !result.settings.setupComplete || (await page.locator('body').innerText()).includes(password))
            throw Error('S1 setup effects/password retention');
          await page.getByRole('link',{name:'설정',exact:true}).click();
          await page.getByRole('combobox',{name:'추론 수준',exact:true}).selectOption('high');
          await page.getByRole('button',{name:'기본 설정 저장',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.settings.calls.save===2);
          if (!await page.evaluate(() => window.fixtureSetup.settings.setupComplete))
            throw Error('Ordinary save reset first run');
          await page.evaluate(() => {
            window.fixtureSetup.settings.setupComplete=false;
            window.fixtureSetup.settings.captureMatches=false;
            window.fixtureSetup.unknownCreation=true;
          });
          await page.getByRole('button',{name:'연결 상태 다시 확인',exact:true}).click();
          await page.getByRole('link',{name:'세션',exact:true}).click();
          await page.getByRole('heading',{name:'세션',exact:true}).waitFor();
          await page.getByRole('link',{name:'새 세션',exact:true}).click();
          await page.getByRole('heading',{name:'복구할 기존 요청',exact:true}).waitFor();
          await page.getByRole('button',{name:'결과 확인',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.recover===1);
          const recovery=await page.evaluate(() => window.fixtureSetup);
          if (recovery.recoveredKey!=='retained-original-key' || recovery.create!==0)
            throw Error('Existing unknown recovery changed key or created a Run');
          await page.getByRole('link',{name:'설정',exact:true}).click();
          await page.evaluate(() => {window.fixtureSetup.failNextLogout=true;});
          await page.getByRole('button',{name:'로그아웃',exact:true}).click();
          await page.getByRole('button',{name:'로그아웃 다시 시도',exact:true}).waitFor();
          await page.getByRole('button',{name:'로그아웃 다시 시도',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.logout===2);
          if (await page.locator('.read-app').count()) throw Error('Authenticated content survived signout');
        """)
        cli(directory, "goto", url + "?remote")
        cli(directory, "snapshot")
        check(directory, """
          let taps=0;
          await page.getByRole('link',{name:'설정',exact:true}).click();taps++;
          await page.getByRole('button',{name:'Workspace 추가',exact:true}).click();taps++;
          await page.getByRole('button',{name:'project 열기',exact:true}).click();taps++;
          await page.getByRole('button',{name:'이 폴더를 Workspace로 추가',exact:true}).click();taps++;
          await page.waitForFunction(() => window.fixtureSetup.settings.calls.register===1);
          if (taps!==4 || await page.getByRole('button',{name:'Mac에서 폴더 선택',exact:true}).count() ||
              (await page.locator('body').innerText()).includes('/fixture/bin/'))
            throw Error('Remote four-tap authority/path regression');
          await page.evaluate(() => {window.fixtureSetup.settings.conflictNext=true;});
          await page.getByRole('combobox',{name:'추론 수준',exact:true}).selectOption('high');
          await page.getByRole('button',{name:'기본 설정 저장',exact:true}).click();
          await page.getByRole('button',{name:'입력 버리고 최신 설정 불러오기',exact:true}).waitFor();
          if (await page.getByRole('combobox',{name:'추론 수준',exact:true}).inputValue()!=='high')
            throw Error('Conflict discarded draft');
          await page.getByRole('button',{name:'입력 버리고 최신 설정 불러오기',exact:true}).click();
          if (await page.getByRole('combobox',{name:'추론 수준',exact:true}).inputValue()!=='medium')
            throw Error('Explicit discard did not load current settings');
          if (await page.evaluate(() => document.documentElement.scrollWidth>innerWidth))
            throw Error('Narrow overflow');
          await page.setViewportSize({width:1024,height:900});
          if (await page.evaluate(() => document.documentElement.scrollWidth>innerWidth))
            throw Error('Wide overflow');
          if (await page.locator('svg[aria-label="Gul 연결 주소 QR 코드"]').count()!==1)
            throw Error('Local QR missing');
        """)
        print("PASS Settings: S1, four-tap remote add, retained unknown-key recovery while setup is incomplete, no duplicate create, completed-edit history, logout failure/retry, conflict preservation/explicit discard and narrow/wide layout")
        print("Evidence class: mounted Mac Chrome typed auth/provider/native-bootstrap/picker fixture; real Go route guards and provisioning are separate. No actual Wails/dialog/provider/device qualification.")
    finally:
        try:
            cli(directory, "close")
        finally:
            server.shutdown()
            server.server_close()
            thread.join()
