#!/usr/bin/env python3
"""Run the checked React bundle through the isolated generated-v2 HTTPS fixture."""
import base64
import hashlib
import socket
import ssl
import json
import os
import pathlib
import select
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
    result=subprocess.run(["playwright-cli","--config",str(config),f"-s={session}",*args],cwd=config.parent,env={**os.environ,"TMPDIR":str(config.parent)},text=True,capture_output=True,timeout=45)
    if result.returncode or "### Error" in result.stdout or result.stdout.strip()=="Session closed":
        raise AssertionError(result.stdout+result.stderr)
    return result.stdout

def unpack(reply):
    return json.loads(reply.split("### Result\n", 1)[1].split("\n###", 1)[0])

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
 const layout={authHeight:getComputedStyle(document.querySelector(".read-app")).getPropertyValue("--read-auth-height"),center:[...document.querySelectorAll(".read-detail-center > *")].map(e=>({tag:e.tagName,cls:e.className,top:e.getBoundingClientRect().top,bottom:e.getBoundingClientRect().bottom,height:getComputedStyle(e).height,shrink:getComputedStyle(e).flexShrink})),centerHeight:getComputedStyle(document.querySelector(".read-detail-center")||document.body).height};
 const composerBlocked=expectsComposer&&!!sr&&!send.contains(document.elementFromPoint(sr.left+sr.width/2,sr.top+sr.height/2));
 return {storage:localStorage.length+sessionStorage.length,caches:(await caches.keys()).length,
 overflow:document.documentElement.scrollWidth>innerWidth+1||paneOverflow,timelineAccessible,
 absolute:/\\/(?:private|Volumes|Users|tmp)\\//.test(document.body.innerText),
 enums:/\\b(?:(?:RUN_LIFECYCLE|SESSION_STATE|INTERACTION_STATE|OPERATION_KIND|ATTEMPT_STATUS|ATTEMPT_SUBSTATE|OPERATOR_ACTION|SUBMIT_RECOVERY_ACTION|CREATION_RECOVERY_ACTION|INTERACTION_RECOVERY_ACTION|RUN_ACTION_STATUS|INTERACTION_KIND|INTERACTION_DECISION|SESSION_MODE|HEALTH|DELTA_KIND|CONVERSATION_KIND|ERROR_CODE|ACTION_CLASS)_[A-Z_]+|UNKNOWN|RUNNING|PENDING|ACCEPTED|REJECTED|RECOVERY_REQUIRED|WAITING_INPUT|PROVIDER_FAILED|ACCEPT_ONCE|RESOLVED_ELSEWHERE|ACKNOWLEDGED)\\b/.test(document.body.innerText),
 targets:targets.filter(r=>r.w<43.5||r.h<43.5),smallInputs:inputs.filter(n=>n<16),
 composer:expectsComposer?!!rect&&rect.top>=0&&rect.bottom<=innerHeight:true,composerBlocked,layout:composerBlocked?layout:null,composerButton:sr?{top:sr.top,bottom:sr.bottom,hit:document.elementFromPoint(sr.left+sr.width/2,sr.top+sr.height/2)?.outerHTML.slice(0,250)}:null,csp:window.__v2Violations||[]};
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
    template = root.parent/"git-template"
    template.mkdir(mode=0o700)
    env = {key:value for key,value in os.environ.items() if not key.startswith("GIT_")}
    env.update(GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull, GIT_TEMPLATE_DIR=str(template))
    def git(*args):
        subprocess.run(["git", "-C", str(root), "-c", "core.hooksPath="+os.devnull,
                        "-c", "user.name=Gul fixture", "-c", "user.email=fixture@gul.invalid", *args],
                       env=env, check=True, capture_output=True)
    git("init", "--quiet")
    (root/"review.txt").write_text("unchanged line\noriginal review line\n")
    git("add", "review.txt")
    git("commit", "--quiet", "-m", "Fixture original")
    (root/"review.txt").write_text("unchanged line\nworking review line\n")


def campaign(binary, work, width, height, engine="chromium"):
    private = work / f"{engine}-{width}"
    private.mkdir(mode=0o700)
    prepare_review_workspace(private/"workspace")
    port = free_port()
    process = subprocess.Popen([str(binary), str(private/"data"), str(private/"workspace"), str(private/"provider-home"), str(port)],
        cwd=ROOT, env={**os.environ,"GUL_RUN_V2_ACCEPTANCE":"1"}, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    config = private/"playwright.json"
    session = f"gv2{port}"
    opened = False
    checks = []
    try:
        origin = receive(process)["origin"]
        pin = certificate_spki_pin(port)
        browser = {"browserName":engine,"isolated":False,"userDataDir":str(private/"browser")}
        if engine == "webkit":
            # WebKit lacks Chromium's SPKI switch. Trust only within this
            # disposable context; the campaign also checks the loopback origin.
            browser = {"browserName":engine,"isolated":True,"launchOptions":{"headless":True},"contextOptions":{"ignoreHTTPSErrors":True}}
        else:
            browser["launchOptions"] = {"channel":"chrome","headless":False,"args":[f"--ignore-certificate-errors-spki-list={pin}"]}
        config.write_text(json.dumps({"browser":browser}))
        control(process,"initialize")
        cli(config,session,"open",origin)
        opened = True
        cli(config,session,"resize",str(width),str(height))
        evidence=os.environ.get("GUL_UI_EVIDENCE_DIR")
        if evidence:
            evidence=pathlib.Path(evidence).resolve(strict=True)
            if not evidence.is_dir() or evidence.stat().st_uid!=os.getuid() or evidence.stat().st_mode&0o777!=0o700:
                raise ValueError("UI evidence requires an owned private directory")
        def run(code):
            try:
                return cli(config,session,"run-code","async page => {page.setDefaultTimeout(15000);"+code+"}")
            except Exception:
                print(cli(config,session,"run-code","async page => {return {url:page.url(),body:await page.locator(\'body\').innerText()};}"),flush=True)
                raise
        def capture(name):
            if evidence:
                destination=str(evidence/f"{width}-{name}.png")
                run("await page.screenshot({path:"+json.dumps(destination)+",fullPage:false}); return {captured:true};")
        run("""
          const origin=page.url().replace(/\\/$/,'');
          page.__v2ExternalRequests=[];
          page.on('request',r=>{if(!r.url().startsWith(origin+'/'))page.__v2ExternalRequests.push(r.url())});
          await page.addInitScript(()=>{window.__v2Violations=[];window.__v2Clicks=0;document.addEventListener('click',e=>{if(e.target.closest('button,a[href]'))window.__v2Clicks++},true);document.addEventListener('securitypolicyviolation',e=>window.__v2Violations.push(e.violatedDirective));});
          await page.context().addInitScript({path:AXE_PATH});
          await page.reload();
          await page.getByLabel('비밀번호',{exact:true}).fill('isolated v2 acceptance password 2026');
          await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();
          await page.getByRole('link',{name:'새 세션',exact:true}).waitFor();
        """.replace("AXE_PATH",json.dumps(str(ROOT/"node_modules/axe-core/axe.min.js"))))
        checks.append({"scenario":"S10-list","common":unpack(run(COMMON))})
        # Clipboard is substituted in this private browser fixture. The product
        # still renders and copies its actual authenticated diagnostic projection.
        run("""
          await page.getByRole('link',{name:'설정',exact:true}).click();
          await page.getByRole('region',{name:'진단 요약',exact:true}).waitFor();
          await page.evaluate(()=>Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async text=>{window.__diagnosticCopy=text}}}));
          await page.getByRole('button',{name:'진단 요약 복사',exact:true}).click();
          await page.getByText('진단 요약을 복사했습니다.',{exact:true}).waitFor();
        """)
        copied=unpack(run("return await page.evaluate(()=>JSON.parse(window.__diagnosticCopy));"))
        assert copied["databaseVersion"] == 21, copied
        expected={"gulVersion","toolchainVersion","databaseVersion","tailscaleVersion","providerVersion","providerProtocol","providerHealth","providerReady","persistenceReady","providerChannelReady","providerRestartsRemaining","providerSocketCleanupUnsafe","compatibility","reachability","checkpointState","controllerBindingHealth","certificateHealth","serveHealth","capabilities","safeErrors"}
        assert set(copied) == expected, copied
        assert not any(marker in json.dumps(copied) for marker in ("/Users/","/private/","/Volumes/","capability-canary","ordinary prompt canary")),copied
        run("""
          await page.evaluate(()=>Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async()=>{throw Error('fixture refusal')}}}));
          await page.getByRole('button',{name:'진단 요약 복사',exact:true}).click();
          const fallback=page.getByRole('textbox',{name:'복사할 진단 요약',exact:true});
          await fallback.waitFor();
          if(await fallback.inputValue()!==await page.evaluate(()=>window.__diagnosticCopy))throw Error('copy fallback differs');
        """)
        checks.append({"scenario":"M7-diagnostic-view-copy","clipboard":"fixture substitute; no OS clipboard","common":unpack(run(COMMON))})
        capture("diagnostics")
        run("await page.getByRole('link',{name:'세션',exact:true}).click(); await page.evaluate(()=>{window.__v2Clicks=1});")
        # Session creation is driven entirely through the checked public UI.
        control(process,"workspace-recency-unavailable",Enabled=True)
        run("""
          await page.getByRole('link',{name:'새 세션',exact:true}).click();
          if(await page.locator('details.read-creation-advanced').evaluate(e=>e.open))throw Error('advanced options were expanded by default');
          const workspace=page.getByLabel('작업 폴더',{exact:true});
          const recencyError=page.getByRole('alert',{name:'최근 작업 폴더'});
          await recencyError.waitFor();
          const start=page.getByRole('button',{name:'세션 시작',exact:true});
          if(await workspace.inputValue()!==''||!await start.isDisabled())throw Error('unavailable recency silently selected a workspace');
        """)
        control(process,"workspace-recency-unavailable",Enabled=False)
        recency_retry_clicks=unpack(run("""
          const recencyError=page.getByRole('alert',{name:'최근 작업 폴더'});
          const before=await page.evaluate(()=>window.__v2Clicks);
          await recencyError.getByRole('button',{name:'다시 확인',exact:true}).click();
          await recencyError.waitFor({state:'detached'});
          return (await page.evaluate(()=>window.__v2Clicks))-before;
        """))
        assert recency_retry_clicks==1, recency_retry_clicks
        run("""
          const workspace=page.getByLabel('작업 폴더',{exact:true});
          await workspace.locator('option').first().waitFor({state:'attached'});
          await page.waitForFunction(()=>!!document.querySelector('.read-form-card select')?.value);
          page.__initialWorkspace=await workspace.inputValue();
          await page.getByLabel('세션 이름',{exact:true}).fill('조립 검증');
          await page.getByLabel('첫 지시사항',{exact:true}).fill('ordinary prompt canary');
          await page.getByRole('button',{name:'세션 시작',exact:true}).click();
          await page.getByLabel('지시사항 초안',{exact:true}).waitFor();
        """)
        state=control(process,"stats")
        assert state["stats"]["starts"]==1 and state["stats"]["write_submits"]==1, state
        assert (state["stats"]["start_model"],state["stats"]["start_effort"])==("fixture-model","low"), state
        run_id=state["runs"][0]
        creation_clicks=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))-recency_retry_clicks
        assert creation_clicks<=3,creation_clicks
        checks.append({"scenario":"S2-first-write","primary_action_clicks":creation_clicks,"recency_retry_clicks":recency_retry_clicks,"common":unpack(run(COMMON))})
        capture("first-write")
        first_url=unpack(run("return page.url();"))
        control(process,"workspace-change",Run=run_id)
        run("""
          await page.getByRole("tab",{name:/^변경/}).click();
          await page.getByRole("button",{name:"review.txt",exact:true}).click();
          await page.locator(".file-diff__line--add:visible").filter({hasText:"working review line"}).first().waitFor();
          await page.locator(".file-diff__line--remove:visible").filter({hasText:"original review line"}).first().waitFor();
          const colors=await page.evaluate(()=>["add","remove"].map(kind=>getComputedStyle([...document.querySelectorAll(".file-diff__line--"+kind)].find(e=>e.getBoundingClientRect().height>0)).backgroundColor));
          if(colors[0]===colors[1])throw Error("diff colors do not distinguish additions and removals");
        """)
        checks.append({"scenario":"S6-changes-diff","common":unpack(run(COMMON))})
        capture("changes")
        run("""
          await page.getByRole("tab",{name:"파일",exact:true}).click();
          await page.getByRole("button",{name:"review.txt",exact:true}).click();
          await page.locator("pre").filter({hasText:"working review line"}).first().waitFor();
          await page.getByRole("button",{name:"HEAD와 작업 파일 비교",exact:true}).click();
          await page.locator(".file-diff__line--add:visible").filter({hasText:"working review line"}).first().waitFor();
        """)
        checks.append({"scenario":"S6-files-preview-diff","common":unpack(run(COMMON))})
        capture("files")
        run('await page.getByRole("tab",{name:"대화",exact:true}).click();')
        for kind, title in [("command","명령 실행 확인"),("file","파일 변경 확인"),("permission","권한 확인"),("mcp","외부 도구 입력"),("input","실행에 필요한 답변")]:
            if kind=="command":
                run("await page.getByRole('link',{name:'세션 목록',exact:true}).click();")
            control(process,"card",Run=run_id,Kind=kind,Secret=kind=="input")
            # Keep entry, decision and receipt in one functional browser action.
            result=unpack(run("""
              if(KIND==='command'){
                await page.evaluate(()=>{window.__v2Approval={clicks:window.__v2Clicks}});
                await page.locator('a.read-session-row').filter({hasText:'조립 검증'}).click();
              }
              await page.getByRole('heading',{name:TITLE,exact:true}).waitFor();
              const common=await (async page=>{COMMON})(page);
              const card=page.locator('.read-approval').filter({has:page.getByRole('heading',{name:TITLE,exact:true})});
              if(KIND==='command' && await card.locator('pre').innerText()!=='git status "reports folder"')throw Error('command argument boundaries were lost');
              if(KIND==='input'||KIND==='mcp')await card.getByLabel(KIND==='input'?'보호 입력':'답변',{exact:true}).fill(KIND==='input'?'browser-secret-canary-6719':'ordinary answer');
              if(KIND==='permission')await card.getByRole('checkbox',{name:'filesystem_read:[workspace]',exact:true}).check();
              const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/ResolveInteraction'));
              await card.getByRole('button',{name:KIND==='input'?'답변 보내기':'이번만 승인',exact:true}).click();
              if((await response).status()!==200)throw Error('typed answer refused');
              const approval=KIND==='command'?await page.evaluate(()=>({clicks:window.__v2Clicks-window.__v2Approval.clicks})):null;
              return {common,approval};
            """.replace("TITLE",json.dumps(title)).replace("KIND",json.dumps(kind)).replace("COMMON",COMMON)))
            checks.append({"scenario":"S5-"+kind,"common":result["common"]})
            if kind=="command":
                approval=result["approval"]
                assert approval["clicks"]<=2,approval
                checks.append({"scenario":"S4-no-push-approval-entry","measured_action_clicks":approval["clicks"],"common":result["common"]})
            assert control(process,"stats")["stats"]["resolves"]==len([c for c in checks if c["scenario"].startswith("S5-")])
        busy_submits=control(process,"stats")["stats"]["submits"]
        run("""
          await page.getByLabel('지시사항 초안',{exact:true}).fill('busy draft explicit next');
          if(await page.getByRole('button',{name:'전송',exact:true}).isEnabled())throw Error('busy Turn allowed Send');
          await page.waitForTimeout(250);
        """)
        assert control(process,"stats")["stats"]["submits"]==busy_submits
        control(process,"complete",Run=run_id,Text="최종 응답 검증")
        run("await page.getByText('최종 응답 검증',{exact:true}).waitFor();")
        checks.append({"scenario":"S3-final-before-next","common":unpack(run(COMMON))})
        run("""
          if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='busy draft explicit next')throw Error('busy draft changed on final');
          await page.waitForFunction(()=>[...document.querySelectorAll('button')].some(b=>b.textContent==='전송'&&!b.disabled));
          await page.waitForTimeout(300);
        """)
        assert control(process,"stats")["stats"]["submits"]==busy_submits
        run("""
          const draft=page.getByLabel("지시사항 초안",{exact:true});
          const before=await draft.inputValue();
          await draft.dispatchEvent("compositionstart",{data:"한"});
          await draft.dispatchEvent("keydown",{key:"Enter",code:"Enter",keyCode:229,isComposing:true});
          await draft.dispatchEvent("compositionend",{data:"한"});
          await draft.dispatchEvent("keyup",{key:"Enter",code:"Enter",keyCode:13});
          await draft.dispatchEvent("compositionstart",{data:"한"});
          await draft.dispatchEvent("compositionend",{data:"한"});
          await draft.dispatchEvent("keydown",{key:"Enter",code:"Enter",keyCode:13,isComposing:false});
          await draft.dispatchEvent("keyup",{key:"Enter",code:"Enter",keyCode:13});
          if(await draft.inputValue()!==before)throw Error("IME commit changed the saved draft");
        """)
        assert control(process,"stats")["stats"]["submits"]==busy_submits
        checks.append({"scenario":"S5-IME-no-automatic-submit","common":unpack(run(COMMON))})
        next_clicks=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))
        run("""
          const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/Submit'));
          await page.getByRole('button',{name:'전송',exact:true}).click();
          if((await response).status()!==200)throw Error('explicit next refused');
        """)
        assert control(process,"stats")["stats"]["submits"]==busy_submits+1
        next_actions=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))-next_clicks
        assert next_actions==1,next_actions
        control(process,"complete",Run=run_id,Text="명시적으로 전송한 다음 턴의 응답")
        run("await page.getByText('명시적으로 전송한 다음 턴의 응답',{exact:true}).waitFor();")
        checks.append({"scenario":"S5-busy-draft-explicit-next","send_clicks":next_actions,"automatic_submits":0,"common":unpack(run(COMMON))})
        before_continuation=control(process,"stats")["stats"]
        control(process,"fault",Run=run_id,Kind="continuation-required",Enabled=True)
        run("""
          const controls=page.getByRole('region',{name:'작업 제어',exact:true});
          await controls.getByText('새 쓰기 세션으로의 이어하기는 아직 지원하지 않습니다. 로컬 런타임에서 작업을 확인해 주세요.',{exact:true}).waitFor();
          if(await controls.locator('.read-approval-actions button:not(:disabled)').count())throw Error('unsupported continuation still offered an operator action');
        """)
        after_continuation=control(process,"stats")["stats"]
        for method in ("StartRun","SubmitTurn","CloseRun","InterruptTurn","CreateWriteContinuation"):
            assert before_continuation["calls"].get(method,0)==after_continuation["calls"].get(method,0),method
        checks.append({"scenario":"S5-unsupported-continuation-refused"})
        control(process,"fault",Run=run_id,Kind="continuation-required",Enabled=False)
        # Two bounded sessions demonstrate isolation and focus, without a load campaign.
        secondary_workspace=control(process,"register-secondary-workspace")["workspace_id"]
        run("""
          await page.getByRole('link',{name:'새 세션',exact:true}).click();
          const workspace=page.getByLabel('작업 폴더',{exact:true});
          await workspace.selectOption(SECONDARY);
          await page.getByLabel('첫 지시사항',{exact:true}).fill('기존 작업 폴더에만 보낼 지시');
          await page.waitForFunction(()=>!document.querySelector('.read-form-card button[type="submit"]')?.disabled);
        """.replace("SECONDARY",json.dumps(secondary_workspace)))
        starts_before_hide=control(process,"stats")["stats"]["starts"]
        control(process,"workspace-hidden",Workspace=secondary_workspace,Enabled=True)
        run("""
          const workspace=page.getByLabel('작업 폴더',{exact:true});
          const start=page.getByRole('button',{name:'세션 시작',exact:true});
          await start.click();
          await page.getByText(/선택한 작업 폴더를 더 이상 사용할 수 없습니다/).waitFor();
          if(await workspace.inputValue()!=='' || !await start.isDisabled())throw Error('removed Workspace fell back silently');
          if(await page.locator('.read-form-card textarea').inputValue()!=='기존 작업 폴더에만 보낼 지시')throw Error('draft changed after Workspace removal');
        """)
        assert control(process,"stats")["stats"]["starts"]==starts_before_hide
        checks.append({"scenario":"S2-explicit-workspace-disappeared","provider_starts_after_refusal":0})
        control(process,"workspace-hidden",Workspace=secondary_workspace,Enabled=False)
        run("await page.goto("+json.dumps(first_url)+"); await page.getByLabel('지시사항 초안',{exact:true}).waitFor();")
        run("""
          await page.getByLabel("지시사항 초안",{exact:true}).fill("S9 retained draft");
          const saved=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/SaveDraft'));
          await page.getByRole("button",{name:"초안 저장",exact:true}).click();
          if((await saved).status()!==200)throw Error('first Session draft was not saved');
          await page.getByText(/^초안 저장됨/).waitFor();
          await page.getByRole("link",{name:"새 세션",exact:true}).click();
          const workspace=page.getByLabel('작업 폴더',{exact:true});
          await workspace.locator('option').nth(1).waitFor({state:'attached'});
          if(await workspace.inputValue()!==page.__initialWorkspace)throw Error('last-used primary Workspace was not selected');
          await workspace.selectOption(SECONDARY);
          await page.getByLabel("세션 이름",{exact:true}).fill("격리 검증");
          await page.getByRole("radio",{name:/^읽기 전용/}).check();
          await page.getByLabel("첫 지시사항",{exact:true}).fill("isolated second session");
          const advanced=page.locator('details.read-creation-advanced');
          if(await advanced.evaluate(e=>e.open))throw Error('advanced options were expanded on re-entry');
          await advanced.locator('summary').click();
          const model=advanced.getByLabel('모델',{exact:true});
          const effort=advanced.getByLabel('추론 수준',{exact:true});
          await effort.locator('option[value="high"]').waitFor({state:'attached'});
          if(await effort.locator('option[value="medium"]').count())throw Error('catalog effort without an admitted capture was offered');
          if(await model.inputValue()!=='fixture-model'||await effort.inputValue()!=='low')throw Error('saved defaults were not prefilled');
          await model.selectOption('fixture-alternate');
          if(await effort.inputValue()!==''||await page.getByRole('button',{name:'세션 시작',exact:true}).isEnabled())throw Error('incompatible effort did not block creation');
          await effort.selectOption('high');
          await page.getByRole("button",{name:"세션 시작",exact:true}).click();
          await page.getByLabel("지시사항 초안",{exact:true}).waitFor();
          const secondURL=page.url();
          await page.getByRole('link',{name:'새 세션',exact:true}).click();
          await page.waitForFunction(expected=>document.querySelector('.read-form-card select')?.value===expected,SECONDARY);
          await page.locator('details.read-creation-advanced summary').click();
          if(await page.getByLabel('모델',{exact:true}).inputValue()!=='fixture-model'||await page.getByLabel('추론 수준',{exact:true}).inputValue()!=='low')throw Error('override changed the next form defaults');
          await page.goto(secondURL);
          await page.getByLabel('지시사항 초안',{exact:true}).waitFor();
        """.replace("SECONDARY",json.dumps(secondary_workspace)))
        second_state=control(process,"stats")
        assert (second_state["stats"]["start_model"],second_state["stats"]["start_effort"])==("fixture-alternate","high"), second_state
        checks.append({"scenario":"S2-last-workspace-and-scoped-overrides","common":unpack(run(COMMON))})
        second_run=next(value for value in second_state["runs"] if value!=run_id)
        control(process,"fault",Run=run_id,Kind="session",Enabled=True)
        control(process,"complete",Run=second_run,Text="격리된 세션의 최종 응답")
        run('await page.getByText("격리된 세션의 최종 응답",{exact:true}).waitFor();')
        assert control(process,"stats")["stats"]["stream_runs"].get(second_run)==1
        checks.append({"scenario":"S9-independent-session-progress","common":unpack(run(COMMON))})
        run("""
          await page.getByLabel('지시사항 초안',{exact:true}).fill('command privacy canary turn');
          const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/Submit'));
          await page.getByRole('button',{name:'전송',exact:true}).click();
          if((await response).status()!==200)throw Error('privacy fixture Turn was refused');
          page.__pathGuard=[];
          page.on('response',r=>{
            if(r.url().endsWith('/gul.v2.OperatorService/GetInteraction'))page.__pathGuard.push(r);
          });
        """)
        control(process,"card",Run=second_run,Kind="command-private-path")
        run("""
          await page.locator('.read-approval').getByRole('alert').waitFor();
          if(!page.__pathGuard.length)throw Error('approval detail was not requested');
          for(const response of page.__pathGuard){
            if(response.status()<400||(await response.text()).includes('/private/gul-approval-card-canary'))throw Error('approval detail did not fail closed');
          }
          if((await page.locator('body').innerText()).includes('/private/gul-approval-card-canary')||await page.getByRole('button',{name:'이번만 승인',exact:true}).count())throw Error('private approval rendered');
        """)
        checks.append({"scenario":"S4-private-command-path-refused","common":unpack(run(COMMON))})
        run("await page.goto("+json.dumps(first_url)+"); await page.waitForFunction(()=>document.querySelector('textarea[aria-label=\"지시사항 초안\"]')?.value==='S9 retained draft'); if((await page.locator('body').innerText()).includes('격리된 세션의 최종 응답'))throw Error('response crossed sessions');")
        control(process,"fault",Run=run_id,Kind="session",Enabled=False)
        run("await page.waitForFunction(()=>[...document.querySelectorAll('button')].some(b=>b.textContent==='전송'&&!b.disabled));")
        checks.append({"scenario":"S9-focus-preserves-own-draft","common":unpack(run(COMMON))})
        # Draft survives navigation through the server, with no browser storage.
        run("""
          await page.getByLabel('지시사항 초안',{exact:true}).fill('saved draft canary');
          const saved=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/SaveDraft'));
          await page.getByRole('button',{name:'초안 저장',exact:true}).click();
          if((await saved).status()!==200)throw Error('draft was not saved');
          await page.getByText(/^초안 저장됨/).waitFor();
          await page.reload();
          await page.waitForFunction(()=>document.querySelector('textarea[aria-label="지시사항 초안"]')?.value==='saved draft canary');
        """)
        checks.append({"scenario":"S8-reload-draft","common":unpack(run(COMMON))})
        # A lost provider reply plus unavailable original-key lookup retains an
        # unknown operation while a newer server draft is saved and restarted.
        control(process,"fault",Run=run_id,Kind="lookup",Enabled=True)
        control(process,"lose",Kind="SubmitTurn")
        before_submit=control(process,"stats")["stats"]["submits"]
        run("""
          const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/Submit'));
          await page.getByRole('button',{name:'전송',exact:true}).click();
          if((await response).status()!==200)throw Error('unknown submit HTTP failure');
          await page.getByText('요청 결과를 아직 확인하지 못했습니다. 기존 요청의 결과를 확인해 주세요.',{exact:true}).waitFor();
          await page.getByLabel('지시사항 초안',{exact:true}).fill('newer draft B survives late A');
          const saved=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/SaveDraft'));
          await page.getByRole('button',{name:'초안 저장',exact:true}).click();
          if((await saved).status()!==200)throw Error('newer draft was not saved before restart');
          await page.getByText(/^초안 저장됨/).waitFor();
        """)
        assert control(process,"stats")["stats"]["submits"]==before_submit+1
        checks.append({"scenario":"S8-unknown-newer-draft","common":unpack(run(COMMON))})
        control(process,"restart")
        run("""
          await page.reload();
          await page.waitForFunction(()=>document.querySelector('textarea[aria-label="지시사항 초안"]')?.value==='newer draft B survives late A');
        """)
        control(process,"fault",Run=run_id,Kind="lookup",Enabled=False)
        run("""
          await page.getByRole('button',{name:'결과 확인',exact:true}).click();
          await page.waitForFunction(()=>![...document.querySelectorAll('button')].some(b=>b.textContent==='결과 확인'));
          if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='newer draft B survives late A')throw Error('accepted A erased newer B');
        """)
        assert control(process,"stats")["stats"]["submits"]==before_submit+1
        control(process,"complete",Run=run_id,Text="원래 요청 A의 최종 답변")
        run("await page.getByText('원래 요청 A의 최종 답변',{exact:true}).waitFor();")
        checks.append({"scenario":"S8-original-key-acceptance-after-restart","common":unpack(run(COMMON))})
        control(process,"history",Run=run_id,Turns=260,Text="최신 기록 메시지")
        run("""
          await page.reload();
          await page.getByText('최신 기록 메시지',{exact:true}).waitFor();
          await page.waitForFunction(()=>document.querySelector('textarea[aria-label="지시사항 초안"]')?.value==='newer draft B survives late A');
        """)
        checks.append({"scenario":"S10-521-history-items","common":unpack(run(COMMON))})
        run("""
          const filter=page.getByRole('button',{name:'프롬프트 이력',exact:true});
          const timeline=page.locator('#read-timeline');
          await filter.click();
          const matches=timeline.locator('article.read-user').filter({hasText:'같은 내용의 별도 지시'});
          await matches.nth(1).waitFor();
          if(await matches.count()!==2 || await timeline.locator('article.read-answer').count())throw Error('prompt filter lost distinct accepted items or showed assistant output');
          const ordinal = async item => BigInt((await item.locator('h2').innerText()).replace(/^프롬프트 /,''));
          await matches.last().getByRole('heading',{name:/^프롬프트 [0-9]+$/,exact:true}).waitFor();
          page.__firstRepeatedPromptOrdinal = await ordinal(matches.first());
          if(page.__firstRepeatedPromptOrdinal < 259n || await ordinal(matches.last())!==page.__firstRepeatedPromptOrdinal+1n)throw Error('accepted prompt ordinals are not consecutive across the timeline');
          const cursor=await matches.first().getAttribute('data-cursor');
          if(!cursor || cursor===await matches.last().getAttribute('data-cursor') || !await matches.first().locator('time[datetime]').count())throw Error('missing prompt sequence or provider time');
          await matches.first().getByText('원문 보기',{exact:true}).click();
          await matches.first().locator('pre').getByText('같은 내용의 별도 지시',{exact:true}).waitFor();
          const count=await timeline.locator('article.read-user').count();
          await timeline.getByRole('button',{name:'이전 메시지',exact:true}).click();
          await page.waitForFunction(before=>document.querySelectorAll('#read-timeline article.read-user').length>before,count);
          if(await ordinal(matches.first())!==page.__firstRepeatedPromptOrdinal)throw Error('loading an older page renumbered a prompt');
          await matches.first().getByRole('button',{name:'대화에서 보기',exact:true}).click();
          await page.waitForFunction(expected=>document.activeElement?.getAttribute('data-cursor')===expected,cursor);
          if(await filter.getAttribute('aria-pressed')!=='false')throw Error('matching conversation entry not opened');
        """)
        checks.append({"scenario":"S10-prompt-filter-identity-and-older-pages","common":unpack(run(COMMON))})
        original = "아티팩트 원문 " + "𐐷" * 190 + " 끝"
        selected = control(process, "prompt-artifact", Run=run_id, Text=original)["cursor"]
        other = control(process, "prompt-artifact", Run=run_id, Text="선택하지 않은 아티팩트 원문")["cursor"]
        artifact_reads_before = control(process, "stats")["stats"]["calls"].get("GetArtifact", 0)
        run("""
          const path = '**/gul.v2.ConversationService/ReadOriginal';
          let reads = 0;
          await page.route(path, route => ++reads === 1 ? route.abort() : route.continue());
          try {
            const filter = page.getByRole('button', {name:'프롬프트 이력', exact:true});
            await filter.click();
            const selected = page.locator('article.read-user[data-cursor="SELECTED_CURSOR"]');
            const other = page.locator('article.read-user[data-cursor="OTHER_CURSOR"]');
            const summary = selected.locator('summary');
            await other.scrollIntoViewIfNeeded();
            await summary.scrollIntoViewIfNeeded();
            if (reads || await selected.locator('p.read-text').count() || await other.locator('p.read-text').count()) throw Error('prompt artifacts loaded before selection');
            await selected.getByText('미리보기 및 원문 보기', {exact:true}).click();
            const failure = selected.getByRole('alert');
            await failure.waitFor();
            if (reads !== 1 || await selected.locator('p.read-text, pre').count()) throw Error('failed read exposed an original');
            await failure.getByRole('button', {name:'다시 확인', exact:true}).click();
            const body = ORIGINAL_TEXT;
            const preview = Array.from(body).slice(0, 180).join('') + '…';
            await selected.locator('pre').waitFor();
            if (await selected.locator('pre').textContent() !== body || await selected.locator('p.read-text').textContent() !== preview) throw Error('verified original or preview differs');
            await summary.click();
            await selected.locator('pre').waitFor({state:'hidden'});
            if (!await selected.locator('p.read-text').isVisible()) throw Error('preview disappeared when the original was collapsed');
            await summary.click();
            await selected.locator('pre').waitFor();
            if (reads !== 2 || await other.locator('p.read-text, pre').count()) throw Error('reopen fetched again or exposed the unselected prompt');
            await filter.click();
          } finally {
            await page.unroute(path);
          }
        """.replace("SELECTED_CURSOR", selected).replace("OTHER_CURSOR", other).replace("ORIGINAL_TEXT", json.dumps(original)))
        assert control(process, "stats")["stats"]["calls"].get("GetArtifact", 0) == artifact_reads_before + 1
        checks.append({"scenario":"S10-artifact-prompt-explicit-preview", "automatic_reads":0, "verified_reads":1})
        # A subsequent real submission activates the two-gesture consent entry.
        run("""
          const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/Submit'));
          await page.getByRole('button',{name:'전송',exact:true}).click();
          if((await response).status()!==200)throw Error('next submit refused');
          await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).waitFor();
        """)
        control(process,"fault",Run=run_id,Kind="history",Enabled=True)
        run("await page.getByText(\'대화 기록을 갱신하지 못했습니다. 최신 세션 상태와 승인 요청은 계속 표시됩니다.\',{exact:true}).waitFor();")
        checks.append({"scenario":"S8-history-only-degradation","common":unpack(run(COMMON))})
        # A terminal no-effect rejection must survive a client remount.
        control(process,"fault",Run=run_id,Kind="close-rejected",Enabled=True)
        rejected_before=control(process,"stats")["stats"]["calls"].get("CloseRun",0)
        run("""
          await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).click();
          const dialog=page.getByRole('dialog');
          if(await dialog.getByRole('checkbox').isChecked())throw Error('interrupt consent prechecked');
          await dialog.getByRole('checkbox').check();
          await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
          await page.getByText('요청이 거절됐습니다.',{exact:true}).waitFor();
          if(await page.getByText('이 기기에서는 복구할 수 없습니다. 로컬 런타임에서 제공자 연결과 Controller 설정을 확인·복구해 주세요.',{exact:true}).count()!==1)throw Error('duplicate repair announcement');
          if(!await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).isDisabled())throw Error('mounted panel enabled rejected close');
        """)
        assert control(process,"stats")["stats"]["calls"].get("CloseRun",0)==rejected_before+1
        control(process,"fault",Run=run_id,Kind="close-rejected",Enabled=False)
        run("""
          await page.waitForFunction(()=>[...document.querySelectorAll('button')].some(b=>b.textContent==='작업을 중단하고 세션 닫기'&&!b.disabled));
          if(await page.getByText('이 기기에서는 복구할 수 없습니다. 로컬 런타임에서 제공자 연결과 Controller 설정을 확인·복구해 주세요.',{exact:true}).count())throw Error('mounted panel retained obsolete repair block');
        """)
        assert control(process,"stats")["stats"]["calls"].get("CloseRun",0)==rejected_before+1
        checks.append({"scenario":"S7-mounted-close-refusal-follows-authority-progress","common":unpack(run(COMMON))})
        control(process,"fault",Run=run_id,Kind="close-rejected",Enabled=True)
        run("""
          await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).click();
          const dialog=page.getByRole('dialog');
          await dialog.getByRole('checkbox').check();
          await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
          await page.getByText('요청이 거절됐습니다.',{exact:true}).waitFor();
          await page.reload();
          await page.getByText('이 기기에서는 복구할 수 없습니다. 로컬 런타임에서 제공자 연결과 Controller 설정을 확인·복구해 주세요.',{exact:true}).waitFor();
          if(!await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).isDisabled())throw Error('remount enabled rejected close');
        """)
        assert control(process,"stats")["stats"]["calls"].get("CloseRun",0)==rejected_before+2
        checks.append({"scenario":"S7-permanent-close-refusal-survives-remount","common":unpack(run(COMMON))})
        control(process,"fault",Run=run_id,Kind="close-rejected",Enabled=False)
        run("await page.waitForFunction(()=>[...document.querySelectorAll('button')].some(b=>b.textContent==='작업을 중단하고 세션 닫기'&&!b.disabled));")
        before_state=control(process,"stats")["stats"]
        before=before_state["closes"]
        clicks_before_close=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))
        run("await page.getByRole('switch',{name:'작업을 중단하고 세션 닫기',exact:true}).click();await page.getByRole('dialog').waitFor();")
        no_dispatch=control(process,"stats")["stats"]
        assert no_dispatch["closes"]==before and all(no_dispatch["calls"].get(method,0)==before_state["calls"].get(method,0) for method in ("CloseRun","InterruptTurn")),no_dispatch
        capture("consented-close-confirmation")
        run("""
          const dialog=page.getByRole('dialog');
          if(await dialog.getByRole('checkbox').isChecked()||!await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).isDisabled())throw Error('interrupt consent prechecked');
          await dialog.getByRole('checkbox').check();
          const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/Close'));
          await dialog.getByRole('button',{name:'확인 후 요청',exact:true}).click();
          if((await response).status()!==200)throw Error('close refused');
          await dialog.waitFor({state:'hidden'});
        """)
        assert control(process,"stats")["stats"]["closes"]==before+1
        close_gestures=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))-clicks_before_close
        assert close_gestures==2,close_gestures
        checks.append({"scenario":"S7-two-gesture-close","gestures":close_gestures,"common":unpack(run(COMMON))})
        run("""
          await page.reload();
          const filter=page.getByRole('button',{name:'프롬프트 이력',exact:true});
          await filter.click();
          await page.getByText('보존된 대화 기록을 표시합니다. 최신 기록을 불러오지 못했습니다.',{exact:true}).waitFor();
          const matches=page.locator('#read-timeline article.read-user').filter({hasText:'같은 내용의 별도 지시'});
          await matches.nth(1).waitFor();
          if(await matches.count()!==2)throw Error('accepted prompts lost after Close and reload');
          await matches.first().getByRole('heading',{name:'프롬프트 '+page.__firstRepeatedPromptOrdinal,exact:true}).waitFor();
        """)
        control(process,"fault",Run=run_id,Kind="history",Enabled=False)
        run("""
          const retained=page.locator('#read-timeline [role=status]').filter({hasText:'보존된 대화 기록을 표시합니다.'});
          await retained.getByRole('button',{name:'다시 확인',exact:true}).click();
          await retained.waitFor({state:'detached'});
          await page.getByRole('button',{name:'프롬프트 이력',exact:true}).click();
        """)
        checks.append({"scenario":"S10-closed-prompt-filter-after-reload","retained_during_outage":True,"refreshed_after_recovery":True})
        capture("closed-history")
        return {"viewport":[width,height],"engine":unpack(run("return {name:page.context().browser().browserType().name(),version:page.context().browser().version(),userAgent:await page.evaluate(()=>navigator.userAgent)};")),"checks":checks,"stats":control(process,"stats")["stats"]}
    finally:
        if opened:
            cli(config,session,"close")
        if process.poll() is None:
            process.stdin.write(json.dumps({"Action":"stop"}) + "\n")
            process.stdin.flush()
        process.wait(timeout=20)
        if process.returncode:
            raise AssertionError("fixture cleanup failed: "+process.stderr.read())

def installed_campaign(binary, work):
    if os.environ.get("GUL_RUN_INSTALLED_PWA_TEST") != "1":
        raise RuntimeError("Installed PWA requires explicit opt-in")
    private = work / "installed"
    private.mkdir(mode=0o700)
    port = free_port()
    process = subprocess.Popen([str(binary), str(private/"data"), str(private/"workspace"), str(private/"provider-home"), str(port)],
        cwd=ROOT, env={**os.environ, "GUL_RUN_V2_ACCEPTANCE":"1"},
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    try:
        origin = receive(process)["origin"]
        control(process, "initialize")
        pin = certificate_spki_pin(port)
        node_root = subprocess.run(["npm", "root", "-g"], capture_output=True, text=True, check=True, timeout=15).stdout.strip()
        installed_env = {**os.environ, "NODE_PATH": node_root}
        subprocess.run(["node", str(ROOT/"frontend/browser/verify-installed-pwa.mjs"), origin, pin,
                        str(work/"gul-v2-installed-profile")], cwd=work, env=installed_env, check=True)
    finally:
        if process.poll() is None:
            process.stdin.write(json.dumps({"Action":"stop"}) + "\n")
            process.stdin.flush()
        process.wait(timeout=20)
        if process.returncode:
            raise AssertionError("installed fixture cleanup failed: " + process.stderr.read())

def main():
    with tempfile.TemporaryDirectory(prefix="gul-v2-ui-",dir="/tmp") as temporary:
        work=pathlib.Path(temporary).resolve()
        binary=work/"v2-acceptance"
        subprocess.run(["go","build","-o",str(binary),"./test/acceptance/v2"],cwd=ROOT,check=True,timeout=180,capture_output=True)
        if os.environ.get("GUL_RUN_INSTALLED_PWA_TEST") == "1":
            installed_campaign(binary, work)
            return
        viewports = [(390,844,"chromium"),(1440,900,"chromium")]
        if os.environ.get("GUL_UI_BROWSER_MATRIX") == "1":
            viewports = [(390,844,"webkit"),(820,1180,"webkit"),(1440,900,"chromium")]
        for viewport in viewports:
            print(f"START {viewport[2]} {viewport[0]}x{viewport[1]}",file=sys.stderr,flush=True)
            result=campaign(binary,work,*viewport)
            print(json.dumps(result,ensure_ascii=False),flush=True)

if __name__=="__main__":
    main()
