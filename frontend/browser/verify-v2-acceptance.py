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
import tempfile

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[2]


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


def campaign(binary, work, width, height, engine="chromium"):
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
                print(cli(config, session, "run-code", "async page => {return {url:page.url(),body:await page.locator('body').innerText()};}"), flush=True)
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

        # S7/S9: Spawn child specialist -> Tab 2 Session Tree & close flow
        control(process, "spawn-child", Run=run_id)
        run(
            open_nav_js +
            "await openNav('세션 트리');"
            "await page.getByRole('heading',{name:'세션 트리',exact:true}).waitFor();"
            "await page.getByText('하위 1',{exact:true}).waitFor();"
            "return true;"
        )
        checks.append({"scenario": "S7-S9-session-tree", "common": run(COMMON)})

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
    with tempfile.TemporaryDirectory(prefix="gul-v2-ui-", dir="/tmp") as temporary:
        work = pathlib.Path(temporary).resolve()
        binary = work / "v2-acceptance"
        subprocess.run(["go", "build", "-o", str(binary), "./test/acceptance/v2"],
                       cwd=ROOT, check=True, timeout=180, capture_output=True)
        for width, height in [(390, 844), (1440, 900)]:
            print(f"START chromium {width}x{height}", file=sys.stderr, flush=True)
            result = campaign(binary, work, width, height)
            print(json.dumps(result, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
