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
        "browser": {"browserName": "chromium", "launchOptions": {"channel": "chrome", "headless": os.environ.get("GUL_TEST_HEADED") != "1"},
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
          const openNav = async name => {
            await page.locator('.gul-app').waitFor({state:'visible'});
            const direct = page.getByRole('link',{name,exact:true}).first();
            const more = page.getByRole('button',{name:'더보기',exact:true});
            await Promise.any([direct.waitFor({state:'visible'}), more.waitFor({state:'visible'})]);
            if (await direct.isVisible().catch(()=>false)) { await direct.click(); return 1; }
            await more.click();
            const sheet = page.getByRole('dialog',{name:'전체 도구 및 메뉴',exact:true});
            await sheet.waitFor();
            await sheet.getByRole('link',{name,exact:true}).click();
            return 2;
          };
          const password = 'settings fixture password 한글 😀';
          await page.getByLabel('비밀번호', {exact:true}).fill(password);
          await page.getByRole('button', {name:'비밀번호 설정',exact:true}).click();
          await page.getByRole('heading', {name:'Gul에 로그인',exact:true}).waitFor();
          await page.getByLabel('비밀번호', {exact:true}).fill(password);
          await page.getByRole('button', {name:'Gul에 로그인',exact:true}).click();
          await page.getByRole('heading', {name:'Gul 초기 설정',exact:true}).waitFor();
          if (!await page.getByRole('button',{name:'초기 설정 마치기'}).isDisabled())
            throw Error('Incomplete setup was enabled');
          await page.getByRole('tab', {name:/^워크스페이스/}).click();
          await page.getByRole('button', {name:'Mac에서 폴더 선택',exact:true}).click();
          await page.getByRole('heading', {name:'Mac에서 고른 폴더'}).waitFor();
          if (await page.evaluate(() => window.fixtureSetup.settings.tailnetEffective)) throw Error('Local setup required remote access');
          await page.getByRole('button', {name:'초기 설정 마치기',exact:true}).click();
          await page.getByRole('heading', {name:'받은함',exact:true}).waitFor();
          const result = await page.evaluate(() => window.fixtureSetup);
          if (result.passwordSet!==1 || result.login!==1 || result.settings.calls.native!==1 ||
              result.settings.calls.complete!==1 ||
              !result.settings.setupComplete || (await page.locator('body').innerText()).includes(password))
            throw Error('S1 setup effects/password retention');
          await openNav('설정');
          await page.getByRole('tab', {name:'외부 접속·포트·Tailscale',exact:true}).click();
          await page.getByRole('textbox', {name:'Tailnet 주소 (예: my-mac.example.ts.net, 비우면 원격 접속 끄기)',exact:true}).fill('gul-mac.example.ts.net');
          await page.getByRole('button', {name:'연결 주소 저장',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.settings.tailnetSaved==='gul-mac.example.ts.net:443');
          await page.evaluate(() => {window.fixtureSetup.settings.setupComplete=false;});
          await page.getByRole('tab', {name:'일반',exact:true}).click();
          await page.getByRole('button',{name:'연결 상태 다시 확인',exact:true}).click();
          await page.getByRole('heading', {name:'Gul 초기 설정',exact:true}).waitFor();
          if (!await page.getByRole('button',{name:'초기 설정 마치기'}).isDisabled()) throw Error('Pending host config completed');
          await page.evaluate(() => {window.fixtureSetup.settings.tailnetEffective=window.fixtureSetup.settings.tailnetSaved;window.fixtureSetup.settings.setupComplete=true;});
          await page.getByRole('button',{name:'연결 상태 다시 확인',exact:true}).click();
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
          await openNav('세션 트리');
          await page.getByRole('heading',{name:'세션 트리',exact:true}).waitFor();
          await openNav('새 세션');
          await page.getByRole('heading',{name:'복구할 기존 요청',exact:true}).waitFor();
          await page.getByRole('button',{name:'결과 확인',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.recover===1);
          const recovery=await page.evaluate(() => window.fixtureSetup);
          if (recovery.recoveredKey!=='retained-original-key' || recovery.create!==0)
            throw Error('Existing unknown recovery changed key or created a Run');
          await openNav('설정');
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
          const openNav = async name => {
            await page.locator('.gul-app').waitFor({state:'visible'});
            const direct = page.getByRole('link',{name,exact:true}).first();
            const more = page.getByRole('button',{name:'더보기',exact:true});
            await Promise.any([direct.waitFor({state:'visible'}), more.waitFor({state:'visible'})]);
            if (await direct.isVisible().catch(()=>false)) { await direct.click(); return 1; }
            await more.click();
            const sheet = page.getByRole('dialog',{name:'전체 도구 및 메뉴',exact:true});
            await sheet.waitFor();
            await sheet.getByRole('link',{name,exact:true}).click();
            return 2;
          };
          let taps=0;
          taps+=await openNav('설정');
          await page.getByRole('tab',{name:/^도구 레지스트리/}).click();
          const registry = page.locator('#settings-tools');
          await registry.getByText('도구 등록은 Mac의 Gul 앱에서 할 수 있습니다.', {exact:true}).waitFor();
          if (await registry.getByRole('button',{name:/편집/}).count())
            throw Error('Browser registry exposed editing');
          await page.getByRole('tab',{name:/^워크스페이스/}).click();taps++;
          await page.getByRole('button',{name:'Workspace 추가',exact:true}).click();taps++;
          await page.getByRole('button',{name:'project 열기',exact:true}).click();taps++;
          await page.getByRole('button',{name:'이 폴더를 Workspace로 추가',exact:true}).click();taps++;
          await page.waitForFunction(() => window.fixtureSetup.settings.calls.register===1);
          if (taps!==6 || await page.getByRole('button',{name:'Mac에서 폴더 선택',exact:true}).count() ||
              (await page.locator('body').innerText()).includes('/fixture/bin/'))
            throw Error('Mobile remote tap count/authority/path regression');
          await page.getByRole('tab',{name:'일반',exact:true}).click();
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
          await page.getByRole('tab',{name:'외부 접속·포트·Tailscale',exact:true}).click();
          if (await page.locator('svg[aria-label="Gul 연결 주소 QR 코드"]').count()!==1)
            throw Error('Local QR missing');
          await openNav('받은함');
          let desktopTaps=0;
          desktopTaps+=await openNav('설정');
          await page.getByRole('tab',{name:/^워크스페이스/}).click();desktopTaps++;
          await page.getByRole('button',{name:'Workspace 추가',exact:true}).click();desktopTaps++;
          await page.getByRole('button',{name:'project 열기',exact:true}).click();desktopTaps++;
          await page.getByRole('button',{name:'이 폴더를 Workspace로 추가',exact:true}).click();desktopTaps++;
          await page.waitForFunction(() => window.fixtureSetup.settings.calls.register===2);
          if (desktopTaps!==5) throw Error('Desktop five-tap path regression');
        """)
        cli(directory, "goto", url + "?configured")
        cli(directory, "snapshot")
        check(directory, """
          await page.getByRole('link',{name:'설정',exact:true}).click();
          await page.getByRole('tab',{name:/^도구 레지스트리/}).click();
          const registry = page.locator('#settings-tools');
          await registry.getByRole('button',{name:'Podway 편집',exact:true}).waitFor();
          await page.evaluate(() => {window.fixtureSetup.settings.toolsOffline=true;});
          await page.getByRole('tab',{name:'일반',exact:true}).click();
          await page.getByRole('button',{name:'연결 상태 다시 확인',exact:true}).click();
          await page.getByText('Dolgorae에 연결되지 않았습니다.', {exact:false}).waitFor();
          await page.getByRole('tab',{name:/^도구 레지스트리/}).click();
          await registry.locator('p').filter({hasText:/Dolgorae.*중지됨/}).waitFor();
          await registry.locator('p').filter({hasText:/Haeryong.*설치 경로 없음/}).waitFor();
          await registry.getByRole('button',{name:'Podway 편집',exact:true}).click();
          const path = registry.getByRole('textbox',{name:'절대 경로',exact:true});
          await path.fill('/fixture/bin/podway');
          await registry.getByRole('textbox',{name:'고정 값',exact:true}).fill('a'.repeat(64));
          await page.evaluate(() => {window.fixtureSetup.settings.conflictNext=true;});
          await registry.getByRole('button',{name:'도구 등록 저장',exact:true}).click();
          await registry.getByRole('button',{name:'최신 도구 설정 확인',exact:true}).waitFor();
          if (await path.inputValue()!=='/fixture/bin/podway') throw Error('Registry conflict discarded input');
          await registry.getByRole('button',{name:'최신 도구 설정 확인',exact:true}).click();
          await registry.getByRole('button',{name:'도구 등록 저장',exact:true}).click();
          await registry.getByText('도구 등록을 저장했습니다.',{exact:true}).waitFor();
          await registry.locator('p').filter({hasText:/Podway.*등록됨 · 호환성 확인 전/}).waitFor();
          if (!await page.evaluate(() => window.fixtureSetup.settings.toolWrites===1 &&
              window.fixtureSetup.settings.registeredTools.podway.locator.path==='/fixture/bin/podway'))
            throw Error('Registry CAS committed an unexpected registration');
          await page.evaluate(() => {window.fixtureSetup.settings.toolsFail=true;});
          await page.getByRole('tab',{name:'일반',exact:true}).click();
          await page.getByRole('button',{name:'연결 상태 다시 확인',exact:true}).click();
          await page.getByRole('tab',{name:/^도구 레지스트리/}).click();
          await registry.getByRole('alert').getByText('도구 상태를 불러오지 못했습니다.',{exact:false}).waitFor();
          await page.getByRole('tab',{name:'일반',exact:true}).click();
          await page.getByRole('combobox',{name:'테마',exact:true}).selectOption('dark');
          await page.getByRole('button',{name:'기본 설정 저장',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.settings.defaults.theme==='dark');
          await page.evaluate(() => {window.fixtureSetup.settings.toolsFail=false;});
          await page.getByRole('tab',{name:/^도구 레지스트리/}).click();
          await registry.getByRole('button',{name:'도구 상태 다시 확인',exact:true}).click();
          await registry.locator('p').filter({hasText:/Podway.*등록됨 · 호환성 확인 전/}).waitFor();
          const before = await page.evaluate(() => {
            const settings=window.fixtureSetup.settings;
            settings.digest.podway='sha256:'+'b'.repeat(64);
            return JSON.stringify(settings.registeredTools.podway);
          });
          await registry.getByRole('button',{name:'도구 상태 다시 확인',exact:true}).click();
          const adopt = registry.getByRole('button',{name:'관측된 다이제스트 채택',exact:true});
          const confirmDigest = registry.getByRole('button',{name:'다이제스트 채택 확인',exact:true});
          await adopt.click();
          await registry.getByRole('button',{name:'채택 취소',exact:true}).click();
          if (!await page.evaluate(() => window.fixtureSetup.settings.toolWrites===1))
            throw Error('Cancelling observed digest adoption wrote to the registry');
          await adopt.click();
          await page.evaluate(() => {window.fixtureSetup.settings.conflictNext=true;});
          await confirmDigest.click();
          await registry.getByText('도구 설정이 변경되었습니다. 최신 다이제스트를 확인해 주세요.',{exact:true}).waitFor();
          if (!await page.evaluate(() => window.fixtureSetup.settings.toolWrites===1))
            throw Error('Stale digest adoption wrote to the registry');
          await page.evaluate(() => {window.fixtureSetup.settings.digest.podway='sha256:'+'c'.repeat(64);});
          await registry.getByRole('button',{name:'최신 도구 설정 확인',exact:true}).click();
          await adopt.click();
          await confirmDigest.click();
          await registry.locator('p').filter({hasText:/Podway · 호환$/}).waitFor();
          const after = await page.evaluate(() => JSON.stringify(window.fixtureSetup.settings.registeredTools.podway));
          const expected = JSON.parse(before);
          expected.pin.value='sha256:'+'c'.repeat(64);
          if (after!==JSON.stringify(expected))
            throw Error('Digest adoption changed registration fields other than the pin');
          for (const [name, id, pinLabel, pin, kind] of [
            ['Sorage','sorage','고정 값','b'.repeat(64),'root'],
            ['Gaori','gaori','최솟값 (포함)','1','binary'],
          ]) {
            await registry.getByRole('button',{name:name+' 편집',exact:true}).click();
            const editor=registry.locator('form');
            await editor.getByRole('textbox',{name:'절대 경로',exact:true}).fill('/fixture/tools/'+id);
            await editor.getByRole('textbox',{name:pinLabel,exact:true}).fill(pin);
            if(id==='gaori') await editor.getByRole('textbox',{name:'Handshake 인자 (한 줄에 하나)',exact:true}).fill('version\\n--contract\\n--json');
            await editor.getByRole('button',{name:'도구 등록 저장',exact:true}).click();
            const tool=registry.locator(':scope > section').filter({hasText:name});
            await tool.locator('p').filter({hasText:new RegExp(name+' · 호환$')}).waitFor();
            await tool.locator('summary').click();
            await tool.getByText(id==='gaori'?'[1, ∞)':pin,{exact:false}).waitFor();
            const registration=await page.evaluate(id=>window.fixtureSetup.settings.registeredTools[id],id);
            if(registration.locator.kind!==kind || registration.locator.path!=='/fixture/tools/'+id ||
              (id==='gaori' && registration.cli.handshakeArgv.join(' ')!=='version --contract --json'))
              throw Error('Desktop tool editor saved an unexpected registration');
          }
          const more=page.getByRole('button',{name:'더보기',exact:true});
          if(await more.isVisible()) await more.click();
          await page.getByRole('link',{name:'Gaori',exact:true}).click();
          await page.getByText('도구는 연결되었지만 이 영역 화면은 아직 제공되지 않습니다',{exact:true}).waitFor();
          await page.evaluate(()=>{window.fixtureSetup.settings.observedTools.gaori='unavailable';});
          await page.getByRole('button',{name:'도구 상태 다시 확인',exact:true}).click();
          await page.getByText('도구를 사용할 수 없습니다',{exact:true}).waitFor();
          await page.evaluate(()=>{
            window.fixtureSetup.settings.observedTools.gaori='compatible';
            window.dispatchEvent(new Event('focus'));
          });
          await page.getByText('도구는 연결되었지만 이 영역 화면은 아직 제공되지 않습니다',{exact:true}).waitFor();
          await page.evaluate(()=>{
            const settings=window.fixtureSetup.settings;
            settings.observedTools['gaori:workspace']='target_incompatible';
            history.pushState(null,'','/cockpit/checks?workspace=workspace');
            window.dispatchEvent(new PopStateEvent('popstate'));
          });
          await page.getByText('도구가 호환되지 않습니다',{exact:true}).waitFor({timeout:10000});
          const selection=await page.evaluate(()=>window.fixtureSetup.settings.toolSelections.at(-1));
          if(selection.toolId!=='gaori' || selection.workspaceId!=='workspace')
            throw Error('Area status refreshed outside its selected scope');
        """)
        cli(directory, "goto", url + "new?configured&profiles=pending")
        cli(directory, "snapshot")
        check(directory, """
          await page.getByRole('heading',{name:'복구할 기존 요청',exact:true}).waitFor();
          await page.waitForFunction(() => window.fixtureSetup.profilesCalls===1);
          const start = page.getByRole('button',{name:'세션 시작',exact:true});
          if (!await start.isDisabled()) throw Error('New creation enabled before runtime label was ready');
          await page.getByRole('button',{name:'결과 확인',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.recover===1);
          if (!await page.evaluate(() => window.fixtureSetup.recoveredKey==='retained-original-key' && window.fixtureSetup.create===0))
            throw Error('Pending runtime read blocked original-key recovery or created a Session');
          await page.evaluate(() => window.fixtureSetup.releaseProfiles());
          await page.getByText('Codex (codex-app) · v0.172.0',{exact:true}).waitFor();
          await page.waitForFunction(() => !document.querySelector('button[type=submit]').disabled);
          await start.click();
          await page.waitForFunction(() => window.fixtureSetup.create===1);
        """)
        cli(directory, "goto", url + "new?configured&profiles=error")
        cli(directory, "snapshot")
        check(directory, """
          await page.getByRole('heading',{name:'복구할 기존 요청',exact:true}).waitFor();
          await page.getByText('Dolgorae v2 드라이버·Role 정보를 불러오지 못했습니다.').waitFor();
          if (!await page.getByRole('button',{name:'세션 시작',exact:true}).isDisabled())
            throw Error('Profile read failure enabled unlabelled new creation');
          await page.getByRole('button',{name:'결과 확인',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.recover===1);
          if (!await page.evaluate(() => window.fixtureSetup.recoveredKey==='retained-original-key' && window.fixtureSetup.create===0))
            throw Error('Profile failure blocked retained recovery or created a Session');
          await page.evaluate(() => {window.fixtureSetup.profilesFail=false;});
          await page.getByRole('button',{name:'다시 확인',exact:true}).click();
          await page.getByText('Codex (codex-app) · v0.172.0',{exact:true}).waitFor();
          await page.waitForFunction(() => !document.querySelector('button[type=submit]').disabled);
          if (!await page.evaluate(() => window.fixtureSetup.create===0))
            throw Error('Profile retry changed creation');
          await page.getByRole('button',{name:'세션 시작',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.create===1);
        """)
        for case in ("hidden", "disabled-tool", "tool", "workspace"):
            cli(directory, "goto", url + "?optional-setup=" + case)
            check(directory, """
              const scenario = """ + json.dumps(case) + """;
              const finish = page.getByRole('button', {name:'초기 설정 마치기', exact:true});
              await page.getByRole('heading', {name:'Gul 초기 설정', exact:true}).waitFor();
              await page.getByText('Dolgorae가 비활성화되어 있습니다.', {exact:true}).waitFor();
              await page.getByRole('tab', {name:/^도구 레지스트리/}).click();
              await page.locator('#settings-tools').getByText('Haeryong', {exact:true}).waitFor();
              if (scenario==='hidden') {
                await page.getByRole('tab', {name:/^워크스페이스/}).click();
                await page.getByRole('heading',{name:'숨긴 검증 폴더 (숨김)',exact:true}).waitFor();
              }
              if (scenario==='hidden' || scenario==='disabled-tool') {
                if (!await finish.isDisabled() || await page.evaluate(() => window.fixtureSetup.settings.calls.complete!==0))
                  throw Error('An excluded setup entry qualified for completion');
                return;
              }
              if (scenario==='workspace') {
                await page.getByRole('tab', {name:/^워크스페이스/}).click();
                await page.getByRole('button',{name:'Mac에서 폴더 선택',exact:true}).click();
                await page.getByRole('heading',{name:'Mac에서 고른 폴더',exact:true}).waitFor();
              }
              await finish.click();
              await page.waitForFunction(() => window.fixtureSetup.settings.setupComplete && window.fixtureSetup.settings.calls.complete===1);
              if (await page.evaluate(() => window.fixtureSetup.settings.workspaces.length)!==(scenario==='tool'?0:1))
                throw Error('Setup completed with unexpected Workspace prerequisites');
              if (scenario==='tool') {
                await page.getByRole('link',{name:'설정',exact:true}).click();
                await page.getByRole('tab',{name:'일반',exact:true}).click();
                const useProvider = page.getByRole('switch',{name:'Dolgorae 사용',exact:true});
                const autoStart = page.getByRole('switch',{name:'Dolgorae 자동 시작',exact:true});
                if (await useProvider.isChecked() || !await autoStart.isChecked()) throw Error('Host switches ignored effective mode');
                await autoStart.click();
                await useProvider.click();
                await page.waitForFunction(() => window.fixtureSetup.settings.dolgoraeEnabled && !window.fixtureSetup.settings.dolgoraeAutoStart);
                await useProvider.click();
                await page.getByText('Dolgorae가 비활성화되어 있습니다.',{exact:true}).waitFor();
                if (await page.locator('#settings-host').getByText(/재시작 후 적용/).count()) throw Error('Live mode required a restart');
              }
            """)
        cli(directory, "goto", url + "workspaces?remote&optional-setup=workspace")
        check(directory, """
          await page.getByRole('heading',{name:'검증 작업 폴더',exact:true}).waitFor();
          await page.getByRole('tab',{name:'변경 사항 (Diff) (2)',exact:true}).waitFor();
          await page.getByRole('button',{name:'code.ts',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.fileCalls.comparison>0);
          await page.getByRole('tab',{name:'파일 탐색',exact:true}).click();
          await page.waitForFunction(() => window.fixtureSetup.fileCalls.directory>0);
          if (await page.evaluate(() => window.fixtureSetup.sessionLists+window.fixtureSetup.sessionReads+window.fixtureSetup.focuses))
            throw Error('Disabled Workspace view queried Dolgorae sessions');
          if (await page.getByText('에이전트 쓰기 활성',{exact:true}).count()) throw Error('Disabled Workspace showed a writer');
        """)
        cli(directory, "goto", url + "s/d50-session?remote&live-opt-out")
        check(directory, """
          const disabled = page.getByText('Dolgorae가 비활성화되어 있습니다.',{exact:true});
          const active = page.getByRole('heading',{name:'D50 session',exact:true});
          await active.waitFor();
          await page.waitForFunction(() => window.fixtureSetup.conversationReads>0);
          const beforeHealth = await page.evaluate(() => {
            const f=window.fixtureSetup;
            f.setDolgoraeMode(true,'health');
            return {get: f.settings.calls.get, conversation: f.conversationReads};
          });
          await page.waitForFunction(get => window.fixtureSetup.settings.calls.get>get, beforeHealth.get);
          if (await page.evaluate(() => window.fixtureSetup.conversationReads)!==beforeHealth.conversation)
            throw Error('Global health refreshed a cached conversation');
          const beforeFailure = await page.evaluate(() => {
            const f=window.fixtureSetup;
            f.settings.failNextGet=true;
            f.setDolgoraeMode(true,'health');
            return [f.sessionLists, f.sessionReads, f.conversationReads];
          });
          await page.getByText('Dolgorae 상태를 확인할 수 없습니다.',{exact:true}).waitFor();
          const afterFailure = await page.evaluate(() => {
            const f=window.fixtureSetup;
            return [f.sessionLists,f.sessionReads,f.conversationReads];
          });
          if (beforeFailure.some((count, i) => count!==afterFailure[i]) || await active.count())
            throw Error('Failed Settings refresh used stale session eligibility');
          await page.getByRole('button',{name:'다시 확인',exact:true}).click();
          await active.waitFor();
          for (const [index, event] of ['health', 'resync', 'reconnect'].entries()) {
            if (index) {
              await page.evaluate(() => window.fixtureSetup.setDolgoraeMode(true,'health'));
              await active.waitFor();
            }
            const before = await page.evaluate(event => {
              const f=window.fixtureSetup;
              const reads=[f.sessionLists, f.sessionReads, f.conversationReads];
              f.setDolgoraeMode(false,event);
              return reads;
            },event);
            await disabled.waitFor();
            const after = await page.evaluate(() => {
              const f=window.fixtureSetup;
              return [f.sessionLists,f.sessionReads,f.conversationReads];
            });
            if (before.some((count, i) => count!==after[i])) throw Error('Disabled '+event+' refreshed sessions or conversation');
            if (await page.getByRole('link',{name:'세션 트리',exact:true}).count()) throw Error('Disabled remote session entry point remained visible');
          }
          await page.getByRole('link',{name:'설정',exact:true}).click();
          await page.getByRole('tab',{name:/^도구 레지스트리/}).click();
          const tools = page.locator('#settings-tools');
          await tools.getByText('Haeryong',{exact:true}).waitFor();
          if (await tools.getByText('Dolgorae',{exact:true}).count() || await page.getByRole('switch',{name:/Dolgorae/}).count())
            throw Error('Remote Settings exposed disabled Dolgorae or its desktop switches');
        """)
        print("PASS Settings: S1, 5-tap desktop and 6-tap mobile remote add, retained unknown-key recovery while setup is incomplete, delayed/failed Profile reads, no duplicate create, completed-edit history, logout failure/retry, CAS draft preservation, narrow/wide layout, tool status and registry CAS, D50 setup eligibility, desktop switches, local Workspace reads and open remote health/resync/reconnect")
        print("Evidence class: mounted Mac Chrome typed auth/provider/native-bootstrap/picker fixture; real Go route guards and provisioning are separate. No actual Wails/dialog/provider/device qualification.")
    finally:
        try:
            cli(directory, "close")
        finally:
            server.shutdown()
            server.server_close()
            thread.join()
