#!/usr/bin/env python3
"""Five real minutes, ten active v2 sessions and three isolated browser clients."""
import importlib.util
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import time

sys.dont_write_bytecode = True
spec=importlib.util.spec_from_file_location("v2acceptance",pathlib.Path(__file__).with_name("verify-v2-acceptance.py"))
fixture=importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)
ROOT=fixture.ROOT

def main():
    with tempfile.TemporaryDirectory(prefix="gul-v2-load-",dir="/tmp") as temporary:
        work=pathlib.Path(temporary).resolve()
        binary=work/"v2-acceptance"
        subprocess.run(["go","build","-o",str(binary),"./test/acceptance/v2"],cwd=ROOT,check=True,timeout=180,capture_output=True)
        port=fixture.free_port()
        process=subprocess.Popen([str(binary),str(work/"data"),str(work/"workspace"),str(work/"home"),str(port)],
            cwd=ROOT,env={**os.environ,"GUL_RUN_V2_ACCEPTANCE":"1"},stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
        config=work/"playwright.json"
        session=f"gv2load{port}"
        opened=False
        try:
            origin=fixture.receive(process)["origin"]
            pin=fixture.certificate_spki_pin(port)
            config.write_text(json.dumps({"browser":{"browserName":"chromium","isolated":False,"userDataDir":str(work/"bootstrap-browser"),
                "launchOptions":{"channel":"chrome","args":[f"--ignore-certificate-errors-spki-list={pin}"]}}}))
            fixture.control(process,"initialize")
            fixture.cli(config,session,"open",origin)
            opened=True
            def run(code):
                return fixture.unpack(fixture.cli(config,session,"run-code","async page => {page.setDefaultTimeout(15000);"+code+"}"))
            # Bootstrap creates sessions through the same protected public HTTP
            # contract. No fixture control creates a product session or auth cookie.
            ids=run("""
              await page.getByLabel('비밀번호',{exact:true}).fill('isolated v2 acceptance password 2026');
              await page.getByRole('button',{name:'Gul에 로그인',exact:true}).click();
              await page.getByRole('link',{name:'새 세션',exact:true}).waitFor();
              return await page.evaluate(async()=>{
                const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
                const auth=await (await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'})).json();
                headers['X-Gul-CSRF']=auth.session.csrfToken;
                const available=await (await fetch('/gul.v2.SessionService/ListSessions',{method:'POST',headers,body:'{}'})).json();
                const ids=[];
                for(let i=0;i<10;i++){
                  const response=await fetch('/gul.v2.SessionService/CreateSession',{method:'POST',headers,body:JSON.stringify({workspaceId:available.workspaces[0].workspaceId,name:'Browser load '+i,mode:'SESSION_MODE_READ_ONLY',initialPrompt:'bounded browser workload '+i,clientAttemptId:crypto.randomUUID()})});
                  if(response.status!==200)throw Error('create status '+response.status);
                  const result=await response.json();if(result.initialSubmit?.status!=='ATTEMPT_STATUS_ACCEPTED')throw Error('initial turn not accepted');
                  ids.push(result.session.sessionId);await new Promise(r=>setTimeout(r,610));
                }
                return ids;
              });
            """)
            run("""
              await page.getByRole(\'button\',{name:\'로그아웃\',exact:true}).click();
              await page.getByLabel(\'비밀번호\',{exact:true}).waitFor();
              return {bootstrapSignedOut:true};
            """)
            # Three new contexts have no cookies or storage from bootstrap.
            run("""
              const browser=page.context().browser();
              for(let i=0;i<3;i++){
                const context=await browser.newContext({viewport:{width:i===1?1440:390,height:i===1?900:844}});
                await context.addInitScript({path:AXE_PATH});
                const client=await context.newPage();
                await client.addInitScript(()=>{window.__v2Violations=[];document.addEventListener('securitypolicyviolation',e=>window.__v2Violations.push(e.violatedDirective))});
                client.__v2ExternalRequests=[];
                client.on('request',r=>{if(!r.url().startsWith(ORIGIN+'/'))client.__v2ExternalRequests.push(r.url())});
                await client.goto(ORIGIN+'/s/'+IDS[i]+'?load-client='+i);
                await client.getByLabel('비밀번호',{exact:true}).fill('isolated v2 acceptance password 2026');
                await client.getByRole('button',{name:'Gul에 로그인',exact:true}).click();
                await client.getByLabel('지시사항 초안',{exact:true}).waitFor();
                await client.evaluate(async()=>{
                  const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
                  const auth=await (await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'})).json();
                  headers['X-Gul-CSRF']=auth.session.csrfToken;
                  window.__load={start:performance.now(),duration:0,samples:[],statuses:{},errors:0,done:false};
                  const sample=async()=>{
                    const state=window.__load;const began=performance.now();
                    try{
                      const response=await fetch('/gul.v2.SessionService/ListSessions',{method:'POST',headers,body:'{}',signal:AbortSignal.timeout(30000)});
                      state.samples.push(performance.now()-began);state.statuses[response.status]=(state.statuses[response.status]||0)+1;
                      if(response.status===200){const result=await response.json();if(result.sessions?.length!==10)state.errors++}else state.errors++;
                    }catch{state.errors++}
                    state.duration=performance.now()-state.start;
                    if(state.duration<300000)setTimeout(sample,Math.max(0,1000-(performance.now()-began)));else state.done=true;
                  };
                  void sample();
                });
              }
              return {clients:3};
            """.replace("ORIGIN",json.dumps(origin)).replace("IDS",json.dumps(ids)).replace("AXE_PATH",json.dumps(str(ROOT/"node_modules/axe-core/axe.min.js"))))
            start=time.monotonic()
            # All three pages continue real HTTP and Watch traffic between reads.
            # Sample progress with short tool calls; never substitute virtual time.
            restored=False
            failure_observed=False
            recovery_observed=False
            def probe():
                return run("""
                  const client=page.context().browser().contexts().flatMap(c=>c.pages()).find(p=>p.url().includes(\'load-client=0\'));
                  return await client.evaluate(async id=>{
                    const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
                    const auth=await (await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'})).json();
                    headers['X-Gul-CSRF']=auth.session.csrfToken;
                    const response=await fetch('/gul.v2.SessionService/GetSession',{method:'POST',headers,body:JSON.stringify({sessionId:id})});
                    return {status:response.status,health:(await response.json()).session?.health};
                  },TARGET);
                """.replace("TARGET",json.dumps(ids[9])))
            baseline=probe()
            ready_deadline=time.monotonic()+15
            while baseline["status"]!=200 or baseline.get("health")!="HEALTH_READY":
                if time.monotonic()>=ready_deadline:
                    raise AssertionError("fault target was not healthy before injection: "+json.dumps(baseline))
                run("await page.waitForTimeout(250);return {waited:true};")
                baseline=probe()
            fixture.control(process,"fault",Run="fixture-run-10",Kind="session",Enabled=True)
            while True:
                observed=probe()
                if not restored and observed["status"]==200 and observed.get("health")!="HEALTH_READY":
                    failure_observed=True
                if restored and observed["status"]==200 and observed.get("health")=="HEALTH_READY":
                    recovery_observed=True
                progress=run("""
                  await page.waitForTimeout(20000);
                  const pages=page.context().browser().contexts().flatMap(c=>c.pages()).filter(p=>p.url().includes('load-client='));
                  return await Promise.all(pages.map(p=>p.evaluate(()=>({duration:window.__load.duration,count:window.__load.samples.length,done:window.__load.done,errors:window.__load.errors}))));
                """)
                print(json.dumps({"elapsed_seconds":round(time.monotonic()-start),"clients":progress}),flush=True)
                if not restored and time.monotonic()-start>=120:
                    fixture.control(process,"fault",Run="fixture-run-10",Kind="session",Enabled=False)
                    restored=True
                if len(progress)==3 and all(p["done"] for p in progress):
                    break
            report=run("""
              const pages=page.context().browser().contexts().flatMap(c=>c.pages()).filter(p=>p.url().includes('load-client='));
              const clients=[];
              for(const client of pages){
                const result=await client.evaluate(()=>{const s=window.__load;const ordered=[...s.samples].sort((a,b)=>a-b);return {duration_ms:s.duration,samples:s.samples.length,p95_ms:ordered[Math.floor((ordered.length-1)*.95)],statuses:s.statuses,errors:s.errors,viewport:[innerWidth,innerHeight]}});
                const common=await (async page=>{COMMON})(client);
                clients.push({...result,common});
              }
              return {engine:page.context().browser().version(),clients};
            """.replace("COMMON",fixture.COMMON))
            stats=fixture.control(process,"stats")["stats"]
            assert len(report["clients"])==3 and all(c["duration_ms"]>=300000 and c["samples"]>=290 and c["p95_ms"]<=1500 and c["errors"]==0 and c["statuses"].get("429",0)==0 for c in report["clients"]),report
            assert stats["peak_streams"]<=6 and failure_observed and recovery_observed,{"stats":stats,"failure_observed":failure_observed,"recovery_observed":recovery_observed}
            report.update({"sessions":10,"peak_provider_streams":stats["peak_streams"],"one_session_fault_restored":restored,"isolated_failure_observed":failure_observed,"isolated_recovery_observed":recovery_observed,"bootstrap_signed_out":True,"healthy_before_fault":baseline,"evidence_class":"actual browser / generated-v2 fixture"})
            print(json.dumps(report),flush=True)
            run("""
              for(const context of page.context().browser().contexts()){
                if(context!==page.context())await context.close();
              }
              return {closed:true};
            """)
        finally:
            if opened:
                fixture.cli(config,session,"close")
            if process.poll() is None:
                process.stdin.write(json.dumps({"Action":"stop"})+"\n")
                process.stdin.flush()
            process.wait(timeout=20)
            if process.returncode:
                raise AssertionError("load fixture cleanup failed: "+process.stderr.read())

if __name__=="__main__":
    main()
