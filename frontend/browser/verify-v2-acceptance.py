#!/usr/bin/env python3
"""Run the checked React bundle through the isolated generated-v2 HTTPS fixture."""
import importlib.util
import json
import os
import pathlib
import select
import statistics
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("delivery", pathlib.Path(__file__).with_name("verify-delivery.py"))
delivery = importlib.util.module_from_spec(spec)
spec.loader.exec_module(delivery)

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
 const expectsComposer=/^\\/s\\/[^/]+$/.test(location.pathname);
 const timeline=document.querySelector("#read-timeline");
 const timelineAccessible=!timeline||timeline.clientHeight>0;
 const paneOverflow=[...document.querySelectorAll('.read-main,.read-detail-center,.read-detail-content,[role=tabpanel]')].some(e=>e.scrollWidth>e.clientWidth+1);
 const composer=document.querySelector('textarea[aria-label="지시사항 초안"]')||[...document.querySelectorAll('textarea')].find(e=>e.closest('.read-composer'));
 const rect=composer?.getBoundingClientRect();
 const send=document.querySelector('.read-composer button[type=submit]');const sr=send?.getBoundingClientRect();
 const layout={authHeight:getComputedStyle(document.querySelector(".read-app")).getPropertyValue("--read-auth-height"),center:[...document.querySelectorAll(".read-detail-center > *")].map(e=>({tag:e.tagName,cls:e.className,top:e.getBoundingClientRect().top,bottom:e.getBoundingClientRect().bottom,height:getComputedStyle(e).height,shrink:getComputedStyle(e).flexShrink})),centerHeight:getComputedStyle(document.querySelector(".read-detail-center")||document.body).height};
 const composerBlocked=!!sr&&!send.contains(document.elementFromPoint(sr.left+sr.width/2,sr.top+sr.height/2));
 return {storage:localStorage.length+sessionStorage.length,caches:(await caches.keys()).length,
 overflow:document.documentElement.scrollWidth>innerWidth+1||paneOverflow,timelineAccessible,
 absolute:/\\/(?:private|Volumes|Users|tmp)\\//.test(document.body.innerText),
 enums:/\\b(?:(?:RUN_LIFECYCLE|SESSION_STATE|INTERACTION_STATE|OPERATION_KIND|ATTEMPT_STATUS|ATTEMPT_SUBSTATE|OPERATOR_ACTION|SUBMIT_RECOVERY_ACTION|CREATION_RECOVERY_ACTION|INTERACTION_RECOVERY_ACTION|RUN_ACTION_STATUS|INTERACTION_KIND|INTERACTION_DECISION|SESSION_MODE|HEALTH|DELTA_KIND|CONVERSATION_KIND|ERROR_CODE|ACTION_CLASS)_[A-Z_]+|UNKNOWN|RUNNING|PENDING|ACCEPTED|REJECTED|RECOVERY_REQUIRED|WAITING_INPUT|PROVIDER_FAILED|ACCEPT_ONCE|RESOLVED_ELSEWHERE|ACKNOWLEDGED)\\b/.test(document.body.innerText),
 targets:targets.filter(r=>r.w<43.5||r.h<43.5),smallInputs:inputs.filter(n=>n<16),
 composer:expectsComposer?!!rect&&rect.top>=0&&rect.bottom<=innerHeight:true,composerBlocked,layout:composerBlocked?layout:null,composerButton:sr?{top:sr.top,bottom:sr.bottom,hit:document.elementFromPoint(sr.left+sr.width/2,sr.top+sr.height/2)?.outerHTML.slice(0,250)}:null,csp:window.__v2Violations||[]};
});
common.externalRequests=externalRequests;
if(!common.timelineAccessible||common.externalRequests||common.storage||common.caches||common.overflow||common.absolute||common.enums||common.targets.length||common.smallInputs.length||!common.composer||common.composerBlocked||common.csp.length)throw Error('common assertions '+JSON.stringify(common));

return common;
"""

def campaign(binary, work, width, height):
    private = work / str(width)
    private.mkdir(mode=0o700)
    port = delivery.free_port()
    process = subprocess.Popen([str(binary), str(private/"data"), str(private/"workspace"), str(private/"provider-home"), str(port)],
        cwd=ROOT, env={**os.environ,"GUL_RUN_V2_ACCEPTANCE":"1"}, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    config = private/"playwright.json"
    session = f"gv2{port}"
    opened = False
    checks = []
    try:
        origin = receive(process)["origin"]
        pin = delivery.certificate_spki_pin(port)
        config.write_text(json.dumps({"browser":{"browserName":"chromium","isolated":False,"userDataDir":str(private/"browser"),
            "launchOptions":{"channel":"chrome","args":[f"--ignore-certificate-errors-spki-list={pin}"]}}}))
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
          await page.addInitScript(()=>{window.__v2Violations=[];window.__v2Seen={};window.__v2Clicks=0;document.addEventListener('click',e=>{if(e.target.closest('button,a[href]'))window.__v2Clicks++},true);document.addEventListener('securitypolicyviolation',e=>window.__v2Violations.push(e.violatedDirective));new MutationObserver(()=>{const text=document.body?.innerText||'';for(const marker of ['최종 응답 검증','원래 요청 A의 최종 답변','최신 기록 메시지'])if(text.includes(marker)&&window.__v2Seen[marker]===undefined)window.__v2Seen[marker]={unix:Date.now(),navigation:performance.now()}}).observe(document,{childList:true,subtree:true,characterData:true});});
          await page.reload();
          await page.getByLabel('비밀번호',{exact:true}).fill('isolated v2 acceptance password 2026');
          await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();
          await page.getByRole('link',{name:'새 세션',exact:true}).waitFor();
        """)
        checks.append({"scenario":"S10-list","common":unpack(run(COMMON))})
        # Session creation is driven entirely through the checked public UI.
        run("""
          await page.getByRole('link',{name:'새 세션',exact:true}).click();
          await page.getByLabel('세션 이름',{exact:true}).fill('조립 검증');
          await page.getByLabel('첫 지시사항',{exact:true}).fill('ordinary prompt canary');
          await page.getByRole('button',{name:'세션 시작',exact:true}).click();
          await page.getByLabel('지시사항 초안',{exact:true}).waitFor();
        """)
        state=control(process,"stats")
        assert state["stats"]["starts"]==1 and state["stats"]["write_submits"]==1, state
        run_id=state["runs"][0]
        creation_clicks=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))
        assert creation_clicks<=3,creation_clicks
        checks.append({"scenario":"S2-first-write","primary_action_clicks":creation_clicks,"common":unpack(run(COMMON))})
        capture("first-write")
        for kind, title in [("command","명령 실행 확인"),("file","파일 변경 확인"),("permission","권한 확인"),("mcp","외부 도구 입력"),("input","실행에 필요한 답변")]:
            if kind=="command":
                run("await page.getByRole('link',{name:'세션 목록',exact:true}).click();")
            control(process,"card",Run=run_id,Kind=kind,Secret=kind=="input")
            # Keep entry, decision and receipt in one browser invocation so the
            # round trip includes rendering/HTTP but no CLI handoff between taps.
            result=unpack(run("""
              if(KIND==='command'){
                await page.evaluate(()=>{window.__v2Approval={clicks:window.__v2Clicks,start:performance.now()}});
                await page.locator('a.read-session-row').filter({hasText:'조립 검증'}).click();
              }
              await page.getByRole('heading',{name:TITLE,exact:true}).waitFor();
              const common=await (async page=>{COMMON})(page);
              const card=page.locator('.read-approval').filter({has:page.getByRole('heading',{name:TITLE,exact:true})});
              if(KIND==='input'||KIND==='mcp')await card.getByLabel(KIND==='input'?'보호 입력':'답변',{exact:true}).fill(KIND==='input'?'browser-secret-canary-6719':'ordinary answer');
              if(KIND==='permission')await card.getByRole('checkbox',{name:'filesystem_read:[workspace]',exact:true}).check();
              const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/ResolveInteraction'));
              await card.getByRole('button',{name:KIND==='input'?'답변 보내기':'이번만 승인',exact:true}).click();
              if((await response).status()!==200)throw Error('typed answer refused');
              const approval=KIND==='command'?await page.evaluate(()=>({clicks:window.__v2Clicks-window.__v2Approval.clicks,roundTripMs:performance.now()-window.__v2Approval.start})):null;
              return {common,approval};
            """.replace("TITLE",json.dumps(title)).replace("KIND",json.dumps(kind)).replace("COMMON",COMMON)))
            checks.append({"scenario":"S5-"+kind,"common":result["common"]})
            if kind=="command":
                approval=result["approval"]
                assert approval["clicks"]<=2 and approval["roundTripMs"]<=3000,approval
                checks.append({"scenario":"S4-no-push-approval-entry","measured_action_clicks":approval["clicks"],"round_trip_ms":approval["roundTripMs"],"common":result["common"]})
            assert control(process,"stats")["stats"]["resolves"]==len([c for c in checks if c["scenario"].startswith("S5-")])
        busy_submits=control(process,"stats")["stats"]["submits"]
        run("""
          await page.getByLabel('지시사항 초안',{exact:true}).fill('busy draft explicit next');
          if(await page.getByRole('button',{name:'전송',exact:true}).isEnabled())throw Error('busy Turn allowed Send');
          await page.waitForTimeout(250);
        """)
        assert control(process,"stats")["stats"]["submits"]==busy_submits
        completed=control(process,"complete",Run=run_id,Text="최종 응답 검증")
        seen=unpack(run("await page.getByText('최종 응답 검증',{exact:true}).waitFor();return await page.evaluate(()=>window.__v2Seen['최종 응답 검증']);"))
        final_latency=seen["unix"]-completed["sourceFinalUnixMillis"]
        assert 0<=final_latency<=1000,final_latency
        checks.append({"scenario":"S3-final-before-next","fixture_emit_to_dom_ms":final_latency,"common":unpack(run(COMMON))})
        run("""
          if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='busy draft explicit next')throw Error('busy draft changed on final');
          await page.waitForFunction(()=>[...document.querySelectorAll('button')].some(b=>b.textContent==='전송'&&!b.disabled));
          await page.waitForTimeout(300);
        """)
        assert control(process,"stats")["stats"]["submits"]==busy_submits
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
        # Draft survives navigation through the server, with no browser storage.
        run("""
          await page.getByLabel('지시사항 초안',{exact:true}).fill('saved draft canary');
          await page.getByRole('button',{name:'초안 저장',exact:true}).click();
          await page.getByText(/^초안 저장됨/).waitFor();
          await page.reload();
          await page.getByLabel('지시사항 초안',{exact:true}).waitFor();
          if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='saved draft canary')throw Error('draft lost on reload');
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
          await page.getByRole('button',{name:'초안 저장',exact:true}).click();
          await page.getByText(/^초안 저장됨/).waitFor();
        """)
        assert control(process,"stats")["stats"]["submits"]==before_submit+1
        checks.append({"scenario":"S8-unknown-newer-draft","common":unpack(run(COMMON))})
        control(process,"restart")
        run("""
          await page.reload();
          await page.getByLabel('지시사항 초안',{exact:true}).waitFor();
          if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='newer draft B survives late A')throw Error('restart lost newer B');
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
          if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='newer draft B survives late A')throw Error('history refresh changed draft');
        """)
        cold=unpack(run("return await page.evaluate(()=>window.__v2Seen['최신 기록 메시지'].navigation);"))
        assert cold<=2000,cold
        checks.append({"scenario":"S10-521-history-items","cold_navigation_to_latest_dom_ms":cold,"common":unpack(run(COMMON))})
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
          await page.getByRole('button',{name:'확인 후 요청',exact:true}).click();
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
          await page.getByRole('button',{name:'확인 후 요청',exact:true}).click();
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
          const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/Close'));
          await page.getByRole('button',{name:'확인 후 요청',exact:true}).click();
          if((await response).status()!==200)throw Error('close refused');
          await page.getByRole('dialog').waitFor({state:'hidden'});
        """)
        assert control(process,"stats")["stats"]["closes"]==before+1
        close_gestures=unpack(run("return await page.evaluate(()=>window.__v2Clicks);"))-clicks_before_close
        assert close_gestures==2,close_gestures
        checks.append({"scenario":"S7-two-gesture-close","gestures":close_gestures,"common":unpack(run(COMMON))})
        capture("closed-history")
        return {"viewport":[width,height],"engine":unpack(run("return {name:'chromium',version:page.context().browser().version(),userAgent:await page.evaluate(()=>navigator.userAgent)};")),"checks":checks,"stats":control(process,"stats")["stats"]}
    finally:
        if opened:
            cli(config,session,"close")
        if process.poll() is None:
            process.stdin.write(json.dumps({"Action":"stop"}) + "\n")
            process.stdin.flush()
        process.wait(timeout=20)
        if process.returncode:
            raise AssertionError("fixture cleanup failed: "+process.stderr.read())

def main():
    with tempfile.TemporaryDirectory(prefix="gul-v2-ui-",dir="/tmp") as temporary:
        work=pathlib.Path(temporary).resolve()
        binary=work/"v2-acceptance"
        subprocess.run(["go","build","-o",str(binary),"./test/acceptance/v2"],cwd=ROOT,check=True,timeout=180,capture_output=True)
        results=[]
        for size in [(390,844),(1440,900)]:
            result=campaign(binary,work,*size)
            results.append(result)
            print(json.dumps(result,ensure_ascii=False),flush=True)
        samples=[check["round_trip_ms"] for result in results for check in result["checks"] if check["scenario"]=="S4-no-push-approval-entry"]
        median=statistics.median(samples)
        assert median<=3000,median
        print(json.dumps({"scenario":"S4-no-push-approval-round-trip","samples":len(samples),"median_ms":median}),flush=True)

if __name__=="__main__":
    main()
