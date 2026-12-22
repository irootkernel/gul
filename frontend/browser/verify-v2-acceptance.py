#!/usr/bin/env python3
"""Run the checked React bundle through the isolated Dolgorae v2 HTTPS host fixture."""
import base64
import hashlib
import json
import os
import pathlib
import select
import socket
import ssl
import subprocess
import sys

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[2]
if str(ROOT / "frontend/browser") not in sys.path:
    sys.path.insert(0, str(ROOT / "frontend/browser"))
from harness_artifacts import failure_artifacts


def resolve_binary(name: str, go_package: str, fallback_dir: pathlib.Path) -> pathlib.Path:
    """Reuse pre-built fixture binary from GUL_E2E_BIN_DIR when available."""
    bin_dir = os.environ.get("GUL_E2E_BIN_DIR", "").strip()
    if bin_dir:
        candidate = pathlib.Path(bin_dir) / name
        if candidate.is_file() and os.access(candidate, os.X_OK):
            return candidate
    target = fallback_dir / name
    subprocess.run(["go", "build", "-o", str(target), go_package],
                   cwd=ROOT, check=True, timeout=180, capture_output=True)
    return target


def free_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def certificate_spki_pin(port):
    certificate = ssl.get_server_certificate(("127.0.0.1", port)).encode()
    public = subprocess.run(["openssl", "x509", "-pubkey", "-noout"], input=certificate,
                            capture_output=True, check=True).stdout
    spki = subprocess.run(["openssl", "pkey", "-pubin", "-outform", "DER"], input=public,
                          capture_output=True, check=True).stdout
    return base64.b64encode(hashlib.sha256(spki).digest()).decode()


def receive(process):
    if not select.select([process.stdout], [], [], 25)[0]:
        raise RuntimeError("v2 fixture control timed out")
    line = process.stdout.readline()
    if not line:
        raise RuntimeError("v2 fixture exited: " + process.stderr.read())
    return json.loads(line)


def control(process, action, **fields):
    process.stdin.write(json.dumps({"Action": action, **fields}) + "\n")
    process.stdin.flush()
    result = receive(process)
    if not result.get("ok"):
        raise AssertionError(result)
    return result


def cli(config, session, *args):
    result = subprocess.run(
        ["playwright-cli", "--config", str(config), f"-s={session}", *args],
        cwd=config.parent,
        env={**os.environ, "TMPDIR": str(config.parent)},
        text=True,
        capture_output=True,
        timeout=45,
    )
    if result.returncode or "### Error" in result.stdout or result.stdout.strip() == "Session closed":
        raise AssertionError(result.stdout + result.stderr)
    return result.stdout


def unpack(reply):
    return json.loads(reply.split("### Result\n", 1)[1].split("\n###", 1)[0])


def decode_registered_workspace_id(payload_b64: str, content_type: str) -> str:
    if not payload_b64:
        raise ValueError("Empty WorkspaceService/List payload")
    if "json" in content_type.lower():
        data = json.loads(base64.b64decode(payload_b64).decode("utf-8"))
        for ws in data.get("workspaces") or []:
            if ws.get("hidden"):
                continue
            ws_id = ws.get("workspaceId") or ws.get("workspace_id") or ""
            if ws_id:
                return ws_id
        raise ValueError("Expected non-hidden registered workspace in JSON response")
    proc = subprocess.run(
        [
            "bun",
            "-e",
            (
                'import {fromBinary} from "@bufbuild/protobuf"; '
                'import {ListWorkspacesResponseSchema} from "../api/generated/ts/gul/v2/gul_pb.ts"; '
                'const msg = fromBinary(ListWorkspacesResponseSchema, new Uint8Array(Buffer.from(process.argv[1], "base64"))); '
                'const ws = msg.workspaces.find((w) => !w.hidden)?.workspaceId ?? ""; '
                'process.stdout.write(ws);'
            ),
            payload_b64,
        ],
        cwd=ROOT / "frontend",
        capture_output=True,
        text=True,
        check=True,
    )
    ws_id = proc.stdout.strip()
    if not ws_id:
        raise ValueError("Expected non-hidden registered workspace in protobuf response")
    return ws_id


COMMON = """
if(!Array.isArray(page.__v2ExternalRequests))throw Error("external request recorder missing");
const externalRequests=page.__v2ExternalRequests.length;
const common = await page.evaluate(async () => {
 const visible=e=>{const r=e.getBoundingClientRect();return r.width>0&&r.height>0&&getComputedStyle(e).visibility!=='hidden'};
 const controls=[...document.querySelectorAll('button,a[href],input,select,textarea,summary')].filter(visible);
 const targets=controls.map(e=>{const target=(e.matches('input[type=checkbox],input[type=radio]')?e.closest('label'):e)||e;const r=target.getBoundingClientRect();return {name:e.getAttribute('aria-label')||e.textContent?.slice(0,50)||e.tagName,w:r.width,h:r.height}});
 const inputs=controls.filter(e=>e.matches('input,textarea,select')).map(e=>parseFloat(getComputedStyle(e).fontSize));
 const timeline=document.querySelector("#read-timeline");
 const expectsComposer=/^\\/s\\/[^/]+$/.test(location.pathname)&&(!timeline||!timeline.hidden);
 const timelineAccessible=!timeline||timeline.hidden||timeline.clientHeight>0;
 const paneOverflow=[...document.querySelectorAll('.read-main,.read-detail-center,.read-detail-content,[role=tabpanel]')].some(e=>e.scrollWidth>e.clientWidth+1);
 const composer=document.querySelector('textarea[aria-label="지시사항 초안"]')||[...document.querySelectorAll('textarea')].find(e=>e.closest('.read-composer'));
 const rect=composer?.getBoundingClientRect();
 const send=document.querySelector('.read-composer button[type=submit]');const sr=send?.getBoundingClientRect();
 const composerBlocked=expectsComposer&&!!sr&&!send.contains(document.elementFromPoint(sr.left+sr.width/2,sr.top+sr.height/2));
 return {storage:localStorage.length+sessionStorage.length,caches:(await caches.keys()).length,
 overflow:document.documentElement.scrollWidth>innerWidth+1||paneOverflow,timelineAccessible,
 absolute:/\\/(?:private|Volumes|Users|tmp)\\//.test(document.body.innerText),
 enums:/\\b(?:(?:RUN_LIFECYCLE|SESSION_STATE|INTERACTION_STATE|OPERATION_KIND|ATTEMPT_STATUS|ATTEMPT_SUBSTATE|OPERATOR_ACTION|SUBMIT_RECOVERY_ACTION|CREATION_RECOVERY_ACTION|INTERACTION_RECOVERY_ACTION|RUN_ACTION_STATUS|INTERACTION_KIND|INTERACTION_DECISION|SESSION_MODE|HEALTH|DELTA_KIND|CONVERSATION_KIND|ERROR_CODE|ACTION_CLASS)_[A-Z_]+|UNKNOWN|RUNNING|PENDING|ACCEPTED|REJECTED|RECOVERY_REQUIRED|WAITING_INPUT|PROVIDER_FAILED|ACCEPT_ONCE|RESOLVED_ELSEWHERE|ACKNOWLEDGED)\\b/.test(document.body.innerText),
 targets:targets.filter(r=>r.w<43.5||r.h<43.5),smallInputs:inputs.filter(n=>n<16),
 composer:expectsComposer?!!rect&&rect.top>=0&&rect.bottom<=innerHeight:true,composerBlocked,csp:window.__v2Violations||[]};
});
common.externalRequests=externalRequests;
common.accessibility=await page.evaluate(async()=>{
 if(!window.axe)throw Error("local axe preload missing");
 const result=await window.axe.run(document,{runOnly:{type:"tag",values:["wcag2a","wcag2aa","wcag21a","wcag21aa"]}});
 return result.violations.map(v=>({id:v.id,impact:v.impact,targets:v.nodes.map(n=>n.target)}));
});
if(common.accessibility.length)throw Error("accessibility "+JSON.stringify(common.accessibility));
if(!common.timelineAccessible||common.externalRequests||common.storage||common.caches||common.overflow||common.absolute||common.enums||common.targets.length||common.smallInputs.length||!common.composer||common.composerBlocked||common.csp.length)throw Error('common assertions '+JSON.stringify(common));
return common;
"""


def common_js(allow_path_pattern=None):
    if not allow_path_pattern:
        return COMMON
    return COMMON.replace(
        "absolute:/\\/(?:private|Volumes|Users|tmp)\\//.test(document.body.innerText),",
        f"absolute:/\\/(?:private|Volumes|Users|tmp)\\//.test(document.body.innerText.replace({allow_path_pattern},'')),",
    )


def prepare_review_workspace(root):
    root.mkdir(mode=0o700)
    template = root.parent / "git-template"
    template.mkdir(mode=0o700)
    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    env.update(
        GIT_CONFIG_NOSYSTEM="1",
        GIT_CONFIG_GLOBAL=os.devnull,
        GIT_CONFIG_SYSTEM=os.devnull,
        GIT_TEMPLATE_DIR=str(template),
    )

    def git(*args):
        subprocess.run(
            ["git", "-C", str(root), "-c", "core.hooksPath=" + os.devnull,
             "-c", "user.name=Gul fixture", "-c", "user.email=fixture@gul.invalid", *args],
            env=env, check=True, capture_output=True,
        )

    git("init", "--quiet")
    (root / "review.txt").write_text("unchanged line\noriginal review line\n")
    git("add", "review.txt")
    git("commit", "--quiet", "-m", "Fixture original")
    (root / "review.txt").write_text("unchanged line\nworking review line\n")


def s1_campaign(binary, work, artifacts=None):
    """Real-host S1: first-run setup, Settings save/reload persistence, desktop + 390x844 0px overflow."""
    private = work / "s1-setup"
    private.mkdir(mode=0o700)
    prepare_review_workspace(private / "workspace")
    port = free_port()
    process = subprocess.Popen(
        [str(binary), "--uninitialized", str(private / "data"), str(private / "workspace"), str(private / "provider-home"), str(port)],
        cwd=ROOT,
        env={**os.environ, "GUL_RUN_V2_ACCEPTANCE": "1"},
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    config = private / "playwright.json"
    session = f"gv2s1{port}"
    opened = False
    checks = []
    try:
        origin = receive(process)["origin"]
        pin = certificate_spki_pin(port)
        creds = control(process, "attach")
        config.write_text(json.dumps({
            "browser": {
                "browserName": "chromium",
                "isolated": False,
                "userDataDir": str(private / "browser"),
                "launchOptions": {
                    "channel": "chrome",
                    "headless": os.environ.get("GUL_TEST_HEADED") != "1",
                    "args": [f"--ignore-certificate-errors-spki-list={pin}"],
                },
            }
        }))
        cli(config, session, "open", origin)
        opened = True
        cli(config, session, "resize", "1440", "900")
        cli(config, session, "snapshot")

        def run(code):
            try:
                return unpack(cli(config, session, "run-code", "async page => {page.setDefaultTimeout(15000);" + code + "}"))
            except Exception:
                try:
                    diag = cli(config, session, "run-code", "async page => {return {url:page.url(),body:await page.locator('body').innerText()};}")
                    if artifacts is not None:
                        artifacts.record_dom(diag)
                    print(diag, flush=True)
                except Exception:
                    pass
                raise

        password = "isolated s1 setup password 2026"
        run(
            "page.__v2ExternalRequests=[];"
            "page.on('request',r=>{if(!r.url().startsWith(" + json.dumps(origin + "/") + "))page.__v2ExternalRequests.push(r.url())});"
            "await page.context().addInitScript({path:" + json.dumps(str(ROOT / "node_modules/axe-core/axe.min.js")) + "});"
            "await page.addInitScript(({origin,setupCredential,desktopCredential})=>{"
            "window.__v2Violations=[];document.addEventListener('securitypolicyviolation',e=>window.__v2Violations.push(e.violatedDirective));"
            "if(location.origin===origin){Object.defineProperty(window,'__GUL_NATIVE_BOOTSTRAP__',{value:{setupCredential,desktopCredential},configurable:true});}"
            "},{origin:" + json.dumps(origin) + ",setupCredential:" + json.dumps(creds["setupCredential"]) + ",desktopCredential:" + json.dumps(creds["desktopCredential"]) + "});"
            "await page.reload();"
            "await page.getByLabel('비밀번호',{exact:true}).fill(" + json.dumps(password) + ");"
            "await page.getByRole('button',{name:'비밀번호 설정',exact:true}).click();"
            "await page.getByRole('heading',{name:'Gul에 로그인',exact:true}).waitFor();"
            "await page.getByLabel('비밀번호',{exact:true}).fill(" + json.dumps(password) + ");"
            "await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();"
            "await page.getByRole('heading',{name:'Gul 초기 설정',exact:true}).waitFor();"
            "const finish=page.getByRole('button',{name:'초기 설정 마치기',exact:true});"
            "if(!await finish.isDisabled())throw Error('incomplete S1 setup enabled finish');"
            "await page.getByRole('tab',{name:/^워크스페이스/}).click();"
            "await page.getByRole('button',{name:'Workspace 추가',exact:true}).click();"
            "await page.getByRole('button',{name:'이 폴더를 Workspace로 추가',exact:true}).click();"
            "await page.getByText('Workspace를 추가했습니다.',{exact:true}).waitFor();"
            "if(await finish.isDisabled())throw Error('registered workspace did not enable S1 finish');"
            "await finish.click();"
            "await page.getByRole('heading',{name:'받은함',exact:true}).waitFor();"
            "return true;"
        )
        checks.append({"scenario": "S1-first-run-setup"})

        open_nav_js = (
            "const openNav=async name=>{"
            "await page.locator('.gul-app').waitFor({state:'visible'});"
            "const direct=page.getByRole('link',{name,exact:true}).first();"
            "const more=page.getByRole('button',{name:'더보기',exact:true});"
            "await Promise.any([direct.waitFor({state:'visible'}),more.waitFor({state:'visible'})]);"
            "if(await direct.isVisible().catch(()=>false)){await direct.click();return 1;}"
            "await more.click();"
            "const sheet=page.getByRole('dialog',{name:'전체 도구 및 메뉴',exact:true});"
            "await sheet.waitFor();"
            "await sheet.getByRole('link',{name,exact:true}).click();"
            "return 2;"
            "};"
        )
        run(
            open_nav_js +
            "await openNav('설정');"
            "const theme=page.getByRole('combobox',{name:'테마',exact:true});"
            "await theme.selectOption('dark');"
            "const saved=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SettingsService/Update')&&r.status()===200);"
            "await page.getByRole('button',{name:'기본 설정 저장',exact:true}).click();"
            "await saved;"
            "await page.reload();"
            "await page.getByRole('combobox',{name:'테마',exact:true}).waitFor();"
            "if(await page.getByRole('combobox',{name:'테마',exact:true}).inputValue()!=='dark')throw Error('S1 theme did not persist across reload');"
            "return true;"
        )
        for width, height in [(1440, 900), (390, 844)]:
            cli(config, session, "resize", str(width), str(height))
            diff = run("return await page.evaluate(()=>document.documentElement.scrollWidth-innerWidth);")
            if diff > 0:
                raise AssertionError(f"S1 horizontal overflow ({diff}px) at {width}x{height}")
            # Desktop Settings (local_ingress=true) intentionally shows the local Dolgorae socket path.
            checks.append({"scenario": f"S1-settings-persistence-{width}x{height}", "common": run(common_js("/^Dolgorae v2 소켓: \\/tmp\\/gulacc-\\d+\\/dolgorae\\.sock$/gm"))})
        return {"scenario": "S1", "checks": checks}
    finally:
        close_error = None
        if opened:
            try:
                cli(config, session, "close")
            except Exception as err:
                close_error = err
        if process.poll() is None:
            process.stdin.write(json.dumps({"Action": "stop"}) + "\n")
            process.stdin.flush()
        process.wait(timeout=20)
        if process.returncode:
            raise AssertionError("s1 fixture cleanup failed: " + process.stderr.read())
        if close_error is not None and sys.exc_info()[0] is None:
            raise close_error


def campaign(binary, work, width, height, engine="chromium", artifacts=None):
    private = work / f"{engine}-{width}"
    private.mkdir(mode=0o700)
    prepare_review_workspace(private / "workspace")
    port = free_port()
    process = subprocess.Popen(
        [str(binary), str(private / "data"), str(private / "workspace"), str(private / "provider-home"), str(port)],
        cwd=ROOT,
        env={**os.environ, "GUL_RUN_V2_ACCEPTANCE": "1"},
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    config = private / "playwright.json"
    session = f"gv2{port}"
    opened = False
    checks = []
    try:
        origin = receive(process)["origin"]
        pin = certificate_spki_pin(port)
        config.write_text(json.dumps({
            "browser": {
                "browserName": engine,
                "isolated": False,
                "userDataDir": str(private / "browser"),
                "launchOptions": {
                    "channel": "chrome",
                    "headless": os.environ.get("GUL_TEST_HEADED") != "1",
                    "args": [f"--ignore-certificate-errors-spki-list={pin}"],
                },
            }
        }))
        control(process, "initialize")
        cli(config, session, "open", origin)
        opened = True
        cli(config, session, "resize", str(width), str(height))
        cli(config, session, "snapshot")

        def run(code):
            try:
                return unpack(cli(config, session, "run-code", "async page => {page.setDefaultTimeout(15000);" + code + "}"))
            except Exception:
                try:
                    diag = cli(config, session, "run-code", "async page => {return {url:page.url(),body:await page.locator('body').innerText()};}")
                    if artifacts is not None:
                        artifacts.record_dom(diag)
                    print(diag, flush=True)
                except Exception:
                    pass
                raise

        # Login & verify Tab 1 Cockpit Inbox (drivers + empty approval queue)
        ws_payload = run(
            "page.__v2ExternalRequests=[];"
            "page.on('request',r=>{if(!r.url().startsWith(" + json.dumps(origin + "/") + "))page.__v2ExternalRequests.push(r.url())});"
            "await page.context().addInitScript({path:" + json.dumps(str(ROOT / "node_modules/axe-core/axe.min.js")) + "});"
            "await page.addInitScript(()=>{window.__v2Violations=[];document.addEventListener('securitypolicyviolation',e=>window.__v2Violations.push(e.violatedDirective));});"
            "await page.reload();"
            "await page.getByLabel('비밀번호',{exact:true}).fill('isolated v2 acceptance password 2026');"
            "const wsListResp=page.waitForResponse(r=>r.url().endsWith('/gul.v2.WorkspaceService/List')&&r.status()===200);"
            "await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();"
            "await page.getByRole('heading',{name:'받은함',exact:true}).waitFor();"
            "await page.getByText('현재 대기 중인 승인 요청이 없습니다.',{exact:true}).waitFor();"
            "const wsResp=await wsListResp;"
            "return {bodyB64:(await wsResp.body()).toString('base64'),contentType:wsResp.headers()['content-type']||''};"
        )
        registered_ws = decode_registered_workspace_id(ws_payload["bodyB64"], ws_payload["contentType"])
        if not registered_ws:
            raise RuntimeError("Expected registered workspace from WorkspaceService/List")
        checks.append({"scenario": "S2-cockpit-inbox", "common": run(COMMON)})
        if width < 768:
            run(
                "const wsId=" + json.dumps(registered_ws) + ";"
                """
                const more=page.getByRole('button',{name:'더보기',exact:true});
                const sheet=page.getByRole('dialog',{name:'전체 도구 및 메뉴',exact:true});
                const bottom=page.locator('.gul-bottom-bar a');
                await page.waitForFunction(id=>document.querySelectorAll('.gul-bottom-bar a')[3]?.getAttribute('href')===('/cockpit/library/w/'+id), wsId);
                const expected=['/','/sessions','/cockpit/handoffs-memos','/cockpit/library/w/'+wsId];
                const checkBottom=async()=>{
                  if(JSON.stringify(await bottom.evaluateAll(links=>links.map(link=>link.getAttribute('href'))))!==JSON.stringify(expected))
                    throw Error('Mobile navigation changed');
                  for(const link of await bottom.all()) if(!await link.isVisible()) throw Error('Mobile link hidden');
                };
                await checkBottom();
                await more.click(); await sheet.waitFor();
                await page.keyboard.press('Escape'); await sheet.waitFor({state:'hidden'});
                if(!await more.evaluate(el=>document.activeElement===el)) throw Error('Escape did not restore focus to More button');
                await more.click(); await sheet.waitFor();
                await sheet.getByRole('link',{name:'Gaori',exact:true}).click();
                await page.waitForURL(url=>url.pathname==='/cockpit/checks'&&url.searchParams.get('workspace')===wsId);
                await page.reload();
                await page.getByText('Gaori를 찾을 수 없습니다',{exact:true}).waitFor();
                await page.goBack();
                await page.getByRole('heading',{name:'받은함',exact:true}).waitFor();
                await checkBottom();
                return true;
            """)
            checks.append({"scenario": "cockpit-mobile-navigation"})

        open_nav_js = (
            "const openNav=async name=>{"
            "await page.locator('.gul-app').waitFor({state:'visible'});"
            "const direct=page.getByRole('link',{name,exact:true}).first();"
            "const more=page.getByRole('button',{name:'더보기',exact:true});"
            "await Promise.any([direct.waitFor({state:'visible'}),more.waitFor({state:'visible'})]);"
            "if(await direct.isVisible().catch(()=>false)){await direct.click();return 1;}"
            "await more.click();"
            "const sheet=page.getByRole('dialog',{name:'전체 도구 및 메뉴',exact:true});"
            "await sheet.waitFor();"
            "await sheet.getByRole('link',{name,exact:true}).click();"
            "return 2;"
            "};"
        )

        # S2/S3: Create session via /new, verify first turn and explicit follow-up turn
        run(
            open_nav_js +
            "await openNav('새 세션');"
            "await page.getByLabel('세션 이름',{exact:true}).fill('v2 통합 검증 세션');"
            "await page.getByLabel('첫 지시사항',{exact:true}).fill('첫 번째 지시사항');"
            "await page.getByRole('button',{name:'세션 시작',exact:true}).click();"
            "await page.getByLabel('지시사항 초안',{exact:true}).waitFor();"
            "return true;"
        )
        run_id = control(process, "stats")["runs"][0]
        control(process, "complete", Run=run_id, Text="첫 번째 응답 완료")
        run(
            "await page.getByText('첫 번째 응답 완료',{exact:true}).waitFor();"
            "const box=page.getByLabel('지시사항 초안',{exact:true});"
            "await box.fill('두 번째 지시사항');"
            "const submitted=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/Submit')&&r.status()===200);"
            "await page.getByRole('button',{name:'전송',exact:true}).click();"
            "await submitted;"
            "return true;"
        )
        control(process, "complete", Run=run_id, Text="두 번째 응답 완료")
        run("await page.getByText('두 번째 응답 완료',{exact:true}).waitFor();return true;")
        checks.append({"scenario": "S3-multi-turn", "common": run(COMMON)})

        # S5: Cross-session inline ApprovalQueue on Tab 1 (/)
        control(process, "card", Run=run_id, Kind="command")
        run(
            open_nav_js +
            "await openNav('받은함');"
            "await page.getByRole('heading',{name:'명령 실행 확인',exact:true}).waitFor();"
            "const card=page.locator('.read-approval').filter({has:page.getByRole('heading',{name:'명령 실행 확인',exact:true})});"
            "const resp=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/ResolveInteraction'));"
            "await card.getByRole('button',{name:'이번만 승인',exact:true}).click();"
            "if((await resp).status()!==200)throw Error('inline approval queue failed');"
            "return true;"
        )
        assert control(process, "stats")["stats"]["resolves"] == 1
        checks.append({"scenario": "S5-inline-approval-queue", "common": run(COMMON)})

        # S6: Tab 4 Workspaces Diff & File Explorer (with H1 cache coexistence + M1 explorer check)
        run(
            open_nav_js +
            "await openNav('파일 · Diff');"
            "await page.getByRole('heading',{name:'워크스페이스 파일 & Diff',exact:true}).waitFor();"
            "await page.getByRole('button',{name:/review\\.txt/}).first().click();"
            "await page.locator('code:visible',{hasText:'working review line'}).first().waitFor();"
            "await page.getByRole('tab',{name:'파일 탐색',exact:true}).click();"
            "await page.getByRole('button',{name:/review\\.txt/}).first().waitFor();"
            "return true;"
        )
        checks.append({"scenario": "S6-workspaces-diff-and-files", "common": run(COMMON)})

        # S7/S9: Spawn child specialist -> Tab 2 Session Tree, rename focus, confirm sheet Escape/focus, and close flow
        control(process, "spawn-child", Run=run_id)
        run(
            open_nav_js +
            "await openNav('세션 트리');"
            "await page.getByRole('heading',{name:'세션 트리',exact:true}).waitFor();"
            "await page.getByText('하위 1',{exact:true}).waitFor();"
            "await page.locator('a[href^=\"/s/\"]').first().click();"
            "await page.locator('summary').filter({hasText:'세션 관리'}).waitFor();"
            "await page.locator('summary').filter({hasText:'세션 관리'}).click();"
            "const renameBtn=page.getByRole('button',{name:'이름 변경',exact:true});"
            "await renameBtn.waitFor();"
            "await renameBtn.click();"
            "const renameBox=page.getByRole('textbox',{name:'세션 이름',exact:true});"
            "await renameBox.waitFor();"
            "if(!await renameBox.evaluate(el=>el===document.activeElement))throw Error('Rename did not focus input');"
            "await renameBox.press('Escape');"
            "if(!await renameBtn.evaluate(el=>el===document.activeElement))throw Error('Rename Escape did not restore focus');"
            "const closeSwitch=page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true});"
            "const closeBtn=page.getByRole('button',{name:'세션 닫기',exact:true});"
            "const useSwitch=await closeSwitch.isVisible().catch(()=>false);"
            "const trigger=useSwitch?closeSwitch:closeBtn;"
            "await trigger.waitFor();"
            "await trigger.focus();"
            "if(useSwitch)await page.keyboard.press('Space');else await trigger.click();"
            "const dialog=page.getByRole('dialog');"
            "await dialog.waitFor();"
            "if(!await dialog.evaluate(el=>el.contains(document.activeElement)))throw Error('Close dialog did not receive focus');"
            "await page.keyboard.press('Escape');"
            "await dialog.waitFor({state:'hidden'});"
            "if(!await trigger.evaluate(el=>el===document.activeElement))throw Error('Close dialog Escape did not restore focus');"
            "await trigger.click();"
            "await dialog.waitFor();"
            "const consent=dialog.getByRole('checkbox');"
            "if(await consent.count()>0)await consent.check();"
            "const closeResp=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/Close')&&r.status()===200);"
            "await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();"
            "await closeResp;"
            "return true;"
        )
        checks.append({"scenario": "S7-S9-session-tree-and-close", "common": run(COMMON)})

        # S8/S10: Tab 3 Role Explorer & Workspace Role Authoring -> Prefill launch
        run(
            open_nav_js +
            "await openNav('Role');"
            "await page.getByRole('heading',{name:'Role 탐색기 & 편집기',exact:true}).waitFor();"
            "await page.getByRole('button',{name:/@live-reviewer/}).click();"
            "await page.getByText('Inspect changes carefully.').waitFor();"
            "await page.getByRole('button',{name:'+ 새 Role 만들기',exact:true}).click();"
            "await page.getByLabel('Role 이름 (소문자 영숫자, -, _)',{exact:true}).fill('e2e-auditor');"
            "await page.getByLabel('Role 지침 (Markdown)',{exact:true}).fill('# E2E Auditor\\nVerify workspace role authoring.');"
            "await page.getByRole('button',{name:'Role 저장',exact:true}).click();"
            "await page.getByText('워크스페이스 Role을 저장했습니다.',{exact:true}).waitFor();"
            "await page.getByRole('link',{name:'이 Role로 새 세션 시작',exact:true}).click();"
            "await page.getByRole('heading',{name:'새 세션',exact:true}).waitFor();"
            "return true;"
        )
        checks.append({"scenario": "S8-S10-roles-and-prefill", "common": run(COMMON)})

        return {"viewport": [width, height], "checks": checks, "stats": control(process, "stats")["stats"]}
    finally:
        if opened:
            cli(config, session, "close")
        if process.poll() is None:
            process.stdin.write(json.dumps({"Action": "stop"}) + "\n")
            process.stdin.flush()
        process.wait(timeout=20)
        if process.returncode:
            raise AssertionError("fixture cleanup failed: " + process.stderr.read())


def main():
    with failure_artifacts("verify-v2-acceptance", prefix="gul-v2-ui-") as artifacts:
        work = artifacts.dir
        binary = resolve_binary("v2-acceptance", "./test/acceptance/v2", work)
        print("START chromium S1", file=sys.stderr, flush=True)
        print(json.dumps(s1_campaign(binary, work, artifacts=artifacts), ensure_ascii=False), flush=True)
        for width, height in [(390, 844), (1440, 900)]:
            print(f"START chromium {width}x{height}", file=sys.stderr, flush=True)
            result = campaign(binary, work, width, height, artifacts=artifacts)
            print(json.dumps(result, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
