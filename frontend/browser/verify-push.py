#!/usr/bin/env python3
"""Local headed Chrome PWA checks; notification/Push/badge APIs are fixtures.

The actual Go host encrypts to the in-memory vendor substitute, which independently
decrypts the minimal payload. Actual SW handlers navigate actual local windows; focus is an activation fixture.
No vendor subscription, OS notification, device, Serve or performance campaign.
"""
import importlib.util
import json
import os
import pathlib
import subprocess
import sys
import time

ROOT = pathlib.Path(__file__).resolve().parents[2]
if str(ROOT / "frontend/browser") not in sys.path:
    sys.path.insert(0, str(ROOT / "frontend/browser"))
from harness_artifacts import failure_artifacts
spec = importlib.util.spec_from_file_location("v2_ui", pathlib.Path(__file__).with_name("verify-v2-acceptance.py"))
v2 = importlib.util.module_from_spec(spec)
spec.loader.exec_module(v2)

MOCK = r"""
const fixture = {permission:"default",subscribed:false,permissionCalls:0,subscribeCalls:0,unsubscribeCalls:0,badges:0,clears:0,permissionGesture:false,subscribeGesture:false,...initial};
window.__pushFixture=fixture;
const bytes=s=>Uint8Array.from(atob(s.replaceAll('-','+').replaceAll('_','/')),c=>c.charCodeAt(0));
const publicKey=bytes('BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4');
const auth=bytes('BTBZMqHH6r4Tts7J_aSIgg');
const subscription={get endpoint(){return fixture.endpoint||'https://fcm.googleapis.com/wp/local-browser-fixture';},options:{},
getKey:name=>(name==='p256dh'?publicKey:auth).slice().buffer,
unsubscribe:async()=>{fixture.unsubscribeCalls++;fixture.subscribed=false;return true;}};
const manager={
getSubscription:async()=>fixture.subscribed?subscription:null,
subscribe:options=>{fixture.subscribeCalls++;fixture.subscribeGesture=navigator.userActivation.isActive;fixture.subscribed=true;fixture.applicationKey=Array.from(new Uint8Array(options.applicationServerKey));subscription.options=options;return Promise.resolve(subscription);}};
Object.defineProperty(ServiceWorkerRegistration.prototype,'pushManager',{get:()=>manager,configurable:true});
class FixtureNotification {static get permission(){return fixture.permission;}static requestPermission(){fixture.permissionCalls++;fixture.permissionGesture=navigator.userActivation.isActive;fixture.permission='granted';return Promise.resolve('granted');}}
Object.defineProperty(window,'Notification',{value:FixtureNotification,configurable:true});
Object.defineProperty(navigator,'setAppBadge',{value:async()=>{fixture.badges++;},configurable:true});
Object.defineProperty(navigator,'clearAppBadge',{value:async()=>{fixture.clears++;},configurable:true});
window.__v2Violations=[];
document.addEventListener('securitypolicyviolation',e=>window.__v2Violations.push(e.violatedDirective));
"""
INJECT = r"""
const worker=page.context().serviceWorkers().find(w=>w.url().endsWith('/service-worker.js'));
if(!worker)throw Error('actual service worker missing');
return await worker.evaluate(async payload=>{
 self.__pushShown=[];
 Object.defineProperty(self.registration,'showNotification',{configurable:true,value:async(title,options)=>{self.__pushShown.push({title,options});}});
 Object.defineProperty(navigator,'setAppBadge',{configurable:true,value:async()=>{self.__pushBadge=(self.__pushBadge||0)+1;}});
 const event=new Event('push');let pending;
 Object.defineProperty(event,'data',{value:{text:()=>JSON.stringify(payload)}});
 Object.defineProperty(event,'waitUntil',{value:value=>{pending=value;}});
 self.dispatchEvent(event);await pending;
 return {shown:self.__pushShown,badge:self.__pushBadge};
},PAYLOAD);
"""
CLICK = r"""
const worker=page.context().serviceWorkers().find(w=>w.url().endsWith('/service-worker.js'));
await worker.evaluate(async payload=>{
 // Synthetic notification events lack the browser's trusted click activation.
 // Fixture trusted window creation/focus with this dedicated read-only test
 // window; keep WindowClient.navigate and the host's fresh reads real.
 Object.defineProperty(WindowClient.prototype,'focus',{configurable:true,value:async function(){self.__pushFocusFixture=true;return this;}});
 const target=(await self.clients.matchAll({type:'window',includeUncontrolled:true})).find(c=>new URL(c.url).origin===self.location.origin);
 Object.defineProperty(self.clients,'openWindow',{configurable:true,value:async route=>{self.__pushOpened=route;return await target.navigate(route);}});
 let pending;const event=new Event('notificationclick');
 Object.defineProperty(event,'notification',{value:{data:payload,close:()=>{self.__pushClosed=true;}}});
 Object.defineProperty(event,'waitUntil',{value:value=>{pending=value;}});
 self.dispatchEvent(event);await pending;
},PAYLOAD);
await page.getByLabel('지시사항 초안',{exact:true}).waitFor();
"""

def wait_control(process, action, predicate):
    # A bounded condition wait, not a delivery-latency assertion or measurement.
    end = time.monotonic() + 25
    while time.monotonic() < end:
        result = v2.control(process, action)
        if predicate(result):
            return result
        time.sleep(0.1)
    raise AssertionError("fixture condition did not settle: "+action+" "+json.dumps(result,ensure_ascii=False))

def campaign(binary, work, width, height, artifacts=None):
    private = work / str(width)
    private.mkdir(mode=0o700)
    port = v2.free_port()
    process = subprocess.Popen([str(binary), str(private/"data"), str(private/"workspace"), str(private/"provider-home"), str(port)],
        cwd=ROOT, env={**os.environ,"GUL_RUN_V2_ACCEPTANCE":"1"},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    session = "gpush" + str(port)
    config = private/"playwright.json"
    opened = False
    checks = []
    try:
        origin = v2.receive(process)["origin"]
        pin = v2.certificate_spki_pin(port)
        config.write_text(json.dumps({"browser":{"browserName":"chromium","isolated":False,"userDataDir":str(private/"browser"),
            "launchOptions":{"channel":"chrome","headless":os.environ.get("GUL_TEST_HEADED") != "1","args":[f"--ignore-certificate-errors-spki-list={pin}"]}}}))
        v2.control(process,"initialize")
        v2.control(process,"push-receiver",PrivateKey="q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94=".replace("-","+").replace("_","/"),
                   Auth="BTBZMqHH6r4Tts7J/aSIgg==")
        v2.cli(config,session,"open",origin)
        opened = True
        v2.cli(config,session,"resize",str(width),str(height))
        v2.cli(config,session,"snapshot")
        def run(code):
            try:
                return v2.unpack(v2.cli(config,session,"run-code","async page => {page.setDefaultTimeout(15000);"+code+"}"))
            except Exception:
                try:
                    diag = v2.cli(config,session,"run-code","async page => {return {url:page.url(),body:await page.locator('body').innerText()};}")
                    if artifacts is not None:
                        artifacts.record_dom(diag)
                    print(diag,flush=True)
                except Exception:
                    pass
                raise
        nav_js = (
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
        run(nav_js + "page.__v2ExternalRequests=[];page.on('request',r=>{if(!r.url().startsWith("+json.dumps(origin+"/")+"))page.__v2ExternalRequests.push(r.url())});"
            "page.on('response',r=>{if(r.url().endsWith('/gul.v2.PushService/GetVapidKey'))page.__pushVapid=r.body().catch(()=>null)});"
            "await page.context().addInitScript({path:"+json.dumps(str(ROOT/"node_modules/axe-core/axe.min.js"))+"});"
            "await page.addInitScript(({initial})=>{"+MOCK+"},{initial:{}});await page.reload();"
            "await page.getByLabel('비밀번호',{exact:true}).fill('isolated v2 acceptance password 2026');"
            "await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();"
            "await openNav('새 세션');"
            "await page.getByLabel('세션 이름',{exact:true}).fill('알림 기능 검증');"
            "await page.getByLabel('첫 지시사항',{exact:true}).fill('prompt-command-path-canary-not-in-push');"
            "await page.getByRole('button',{name:'세션 시작',exact:true}).click();"
            "await page.getByLabel('지시사항 초안',{exact:true}).waitFor();return true;")
        session_id = run("return await page.evaluate(()=>location.pathname.split('/')[2]);")
        run_id = v2.control(process,"stats")["runs"][0]
        def settings():
            return run(nav_js + "const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.EventsService/Focus')&&r.status()===200);"
                "await openNav('설정');await response;"
                "await page.getByRole('tab',{name:'알림',exact:true}).click();"
                "await page.getByRole('heading',{name:'알림',exact:true}).waitFor();return true;")
        settings()
        run("await page.getByRole('button',{name:'알림 허용',exact:true}).click();"
            "await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).click();"
            "await page.getByLabel('테스트할 세션',{exact:true}).waitFor();"
            "await page.getByLabel('테스트할 세션',{exact:true}).selectOption("+json.dumps(session_id)+");return true;")
        fixture = run("return await page.evaluate(()=>window.__pushFixture);")
        wire_key = run("const body=await page.__pushVapid;return Array.from(body||[]);")
        assert wire_key[:2] == [10,65] and fixture["applicationKey"] == wire_key[2:67], "browser subscribed with a different VAPID key"
        assert fixture["permissionCalls"] == 1 and fixture["subscribeCalls"] == 1 and fixture["permissionGesture"] and fixture["subscribeGesture"], fixture
        run("await page.getByRole('button',{name:'테스트 알림',exact:true}).click();"
            "await page.getByText('테스트 알림을 요청했습니다. 실제 표시 여부를 확인해 주세요. 테스트는 작업 완료나 승인을 뜻하지 않습니다.',{exact:true}).waitFor();return true;")
        pushed = wait_control(process,"stats",lambda r: len(r["push"]["receipts"]) >= 1)["push"]
        assert pushed["invalid"] == 0 and pushed["receipts"][0]["k"] == "done" and pushed["receipts"][0]["s"] == session_id, pushed
        testsend = {k:pushed["receipts"][0][k] for k in ("v","k","s")}
        display = run(INJECT.replace("PAYLOAD",json.dumps(testsend)))
        assert len(display["shown"]) == 1 and display["shown"][0]["options"]["data"] == testsend and display["badge"] >= 1, display
        checks.append({"scenario":"gesture-subscribe-encrypted-test-and-SW","fixture":fixture,"display":display})
        # Stable product layout and no browser content stores or external traffic.
        checks.append({"scenario":"notification-settings-layout","common":run(v2.COMMON)})
        evidence = os.environ.get("GUL_UI_EVIDENCE_DIR")
        if evidence:
            destination = pathlib.Path(evidence).resolve(strict=True)
            if destination.stat().st_uid != os.getuid() or destination.stat().st_mode & 0o777 != 0o700:
                raise AssertionError("private UI evidence directory required")
            run("await page.locator('.read-notifications').scrollIntoViewIfNeeded();await page.screenshot({path:"+json.dumps(str(destination/f"{width}-notifications.png"))+",fullPage:false});return true;")
        # A checked InteractionOpened becomes an encrypted approval, then the
        # actual SW click navigates and the current typed card is read afresh.
        v2.control(process,"card",Run=run_id,Kind="command")
        pushed = wait_control(process,"stats",lambda r: len(r["push"]["receipts"]) >= 2)["push"]
        approval = {k:pushed["receipts"][-1][k] for k in ("v","k","s")}
        assert approval == {"v":1,"k":"approval","s":session_id}, approval
        run(INJECT.replace("PAYLOAD",json.dumps(approval)))
        # Keep the typed browser fixture subscription across the SW navigation.
        run("await page.addInitScript(({initial})=>{"+MOCK+"},{initial:{permission:'granted',subscribed:true}});return true;")
        run(nav_js + "await openNav('세션 트리');return true;")
        run("await page.waitForFunction(()=>window.__pushFixture.badges>0);return true;")
        run(CLICK.replace("PAYLOAD",json.dumps(approval))+"return true;")
        run("await page.getByRole('heading',{name:'명령 실행 확인',exact:true}).waitFor();"
            "const card=page.locator('.read-approval').filter({has:page.getByRole('heading',{name:'명령 실행 확인',exact:true})});"
            "const response=page.waitForResponse(r=>r.url().endsWith('/gul.v2.OperatorService/ResolveInteraction'));"
            "await card.getByRole('button',{name:'이번만 승인',exact:true}).click();"
            "if((await response).status()!==200)throw Error('typed approval refused');return true;")
        assert v2.control(process,"stats")["stats"]["resolves"] == 1
        checks.append({"scenario":"S4-encrypted-approval-SW-click-current-card-explicit-answer"})
        # Current visible Focus suppresses a newly completed Turn. Observe the
        # durable suppressed outcome rather than declaring absence after a sleep.
        v2.control(process,"complete",Run=run_id,Text="answer-command-path-canary-not-in-push")
        wait_control(process,"push-outcomes",lambda r:r["outcomes"].get("suppressed",0) >= 1)
        assert v2.control(process,"stats")["push"]["requests"] == 2
        run("await page.getByText('answer-command-path-canary-not-in-push',{exact:true}).waitFor();return true;")
        checks.append({"scenario":"viewed-session-suppressed","outcomes":v2.control(process,"push-outcomes")["outcomes"]})
        settings()
        assert v2.control(process,"stats")["push"]["requests"] == 2
        run("await page.waitForFunction(()=>window.__pushFixture.clears>0);return true;")
        # Expired vendor subscription is version-pruned; UI reads the current
        # registration and explicitly removes its remaining browser subscription.
        v2.control(process,"push-status",PushStatus=410)
        run("await page.getByLabel('테스트할 세션',{exact:true}).selectOption("+json.dumps(session_id)+");"
            "await page.getByRole('button',{name:'테스트 알림',exact:true}).click();return true;")
        wait_control(process,"stats",lambda r:len(r["push"]["receipts"]) >= 3)
        wait_control(process,"push-outcomes",lambda r:not r["outcomes"])
        run("await page.getByRole('button',{name:'알림 상태 다시 확인',exact:true}).click();"
            "await page.getByText('브라우저 구독이 Gul에 등록되지 않았습니다. 알림을 끈 뒤 다시 켜 주세요.',{exact:true}).waitFor();"
            "await page.getByRole('button',{name:'알림 끄기',exact:true}).click();"
            "await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).waitFor();return true;")
        assert v2.control(process,"stats")["push"]["invalid"] == 0
        checks.append({"scenario":"410-prune-readback-explicit-browser-unsubscribe","common":run(v2.COMMON)})
        # The old document's Focus lease intentionally expires after reload;
        # exercise 410 before cold navigation so it is not suppressed by that lease.
        run("await page.goto("+json.dumps(origin+"/s/"+session_id)+");await page.getByLabel('지시사항 초안',{exact:true}).waitFor();return true;")
        # Offline keeps the mounted input. Cold offline launch is synthesized,
        # script-free HTML; online navigation reauthenticates and never resubmits.
        before = v2.control(process,"stats")["stats"]["submits"]
        run("const saved=page.waitForResponse(r=>r.url().endsWith('/gul.v2.SessionService/SaveDraft')&&r.status()===200);"
            "await page.getByLabel('지시사항 초안',{exact:true}).fill('오프라인에서도 보존할 초안');"
            "await page.getByRole('button',{name:'초안 저장',exact:true}).click();await saved;"
            "await page.context().setOffline(true);"
            "await page.getByText('연결이 끊겼습니다. 마지막으로 확인한 정보를 표시합니다.',{exact:true}).and(page.locator(':visible')).waitFor();"
            "if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='오프라인에서도 보존할 초안')throw Error('offline draft lost');return true;")
        offline = run("const response=await page.reload();await page.getByRole('heading',{name:'연결이 끊겼습니다',exact:true}).waitFor();"
            "return {status:response.status(),headers:response.headers(),body:await page.locator('body').innerText(),storage:await page.evaluate(async()=>({local:localStorage.length,session:sessionStorage.length,caches:await caches.keys(),databases:await indexedDB.databases()}))};")
        assert offline["status"] == 503 and offline["headers"]["cache-control"] == "no-store" and "default-src 'none'" in offline["headers"]["content-security-policy"], offline
        assert offline["storage"] == {"local":0,"session":0,"caches":[],"databases":[]}, offline["storage"]
        run("await page.context().setOffline(false);await page.reload();"
            "await page.getByLabel('지시사항 초안',{exact:true}).waitFor();"
            "await page.getByText('연결됨',{exact:true}).and(page.locator(':visible')).waitFor();"
            "if(await page.getByLabel('지시사항 초안',{exact:true}).inputValue()!=='오프라인에서도 보존할 초안')throw Error('recovered draft lost');return true;")
        assert v2.control(process,"stats")["stats"]["submits"] == before
        checks.append({"scenario":"S8-mounted-and-cold-offline-reconnect-no-submit","offline":offline})
        settings()
        # The API substitute is recreated on reload. Recover its stale browser
        # subscription through the actual UI before the new-service case.
        run("await page.getByRole('button',{name:'알림 끄기',exact:true}).click();await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).waitFor();return true;")
        run("await page.evaluate(()=>{window.__pushFixture.endpoint='https://unsupported-push.example/channel'});await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).click();"
            "await page.getByText('이 브라우저의 알림 서비스는 지원하지 않습니다. 알림을 끄고 지원되는 브라우저에서 Gul을 열어 주세요.',{exact:true}).waitFor();"
            "await page.getByRole('button',{name:'알림 끄기',exact:true}).click();await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).waitFor();return true;")
        run("await page.evaluate(()=>{window.__pushFixture.endpoint='https://fcm.googleapis.com/wp/local-browser-fixture'});await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).click();"
            "await page.getByLabel('테스트할 세션',{exact:true}).waitFor();"
            "await page.evaluate(()=>{window.__pushFixture.subscribed=false});await page.getByRole('button',{name:'알림 상태 다시 확인',exact:true}).click();"
            "await page.getByText('브라우저의 알림 구독이 없습니다. 알림을 끈 뒤 다시 켜 주세요.',{exact:true}).waitFor();"
            "await page.getByRole('button',{name:'알림 끄기',exact:true}).click();await page.getByRole('button',{name:'이 브라우저에서 알림 켜기',exact:true}).waitFor();return true;")
        run("await page.evaluate(()=>{window.__pushFixture.permission='denied'});await page.getByRole('button',{name:'알림 상태 다시 확인',exact:true}).click();await page.getByText('알림 권한이 거부되어 있습니다. 브라우저 설정에서 허용한 뒤 Gul을 다시 열어 주세요.',{exact:true}).waitFor();return true;")
        assert v2.control(process,"stats")["push"]["requests"] == 3
        checks.append({"scenario":"unsupported-vendor-missing-browser-subscription-live-permission-readback"})
        run(nav_js + "await page.evaluate(()=>{Object.defineProperty(navigator,'userAgent',{configurable:true,value:'iPhone'});});await openNav('세션 트리');await openNav('설정');await page.getByRole('tab',{name:'알림',exact:true}).click();await page.getByRole('heading',{name:'홈 화면에 Gul 추가',exact:true}).waitFor();return true;")
        run(nav_js + "await page.evaluate(()=>{Object.defineProperty(navigator,'userAgent',{configurable:true,value:'Chrome fixture'});Reflect.deleteProperty(window,'PushManager');});await openNav('세션 트리');await openNav('설정');await page.getByRole('tab',{name:'알림',exact:true}).click();await page.getByText('이 브라우저에서는 알림을 지원하지 않습니다. HTTPS로 연결한 최신 지원 브라우저에서 열어 주세요.',{exact:true}).waitFor();return true;")
        checks.append({"scenario":"denied-HomeScreen-unsupported-guidance","common":run(v2.COMMON)})
        return {"viewport":[width,height],"checks":checks,"limits":"Actual local Chrome/Go host/SW; Notification, PushManager, badge and vendor transport are explicit fixtures; no OS/vendor/device/latency qualification."}
    finally:
        if opened:
            try:
                v2.cli(config,session,"run-code","async page => {await page.context().setOffline(false);return true;}")
            finally:
                v2.cli(config,session,"close")
        if process.poll() is None:
            process.stdin.write(json.dumps({"Action":"stop"})+"\n");process.stdin.flush()
        process.wait(timeout=20)
        if process.returncode:
            raise AssertionError("fixture cleanup failed: "+process.stderr.read())

def main():
    with failure_artifacts("verify-push", prefix="gul-push-ui-") as artifacts:
        work = artifacts.dir
        binary = v2.resolve_binary("v2-acceptance", "./test/acceptance/v2", work)
        for size in [(390,844),(1440,900)]:
            print(json.dumps(campaign(binary,work,*size,artifacts=artifacts),ensure_ascii=False),flush=True)

if __name__ == "__main__":
    main()
