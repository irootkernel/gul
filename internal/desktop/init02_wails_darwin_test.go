//go:build darwin && !ios && !server && !release && gul_test_probe

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/host"
)

type init02Probe struct {
	Mode, Password, Document, Version, ReferenceDocument, ReferenceVersion string
	Page, Term, Reference, ReferencePage, Project, Marker                  string
}

func TestInit02NativeWailsK2(t *testing.T) {
	probePath := os.Getenv("GUL_INIT02_NATIVE_PROBE")
	if os.Getenv("GUL_RUN_NATIVE_WAILS_TEST") != "1" || probePath == "" {
		t.Skip("the INIT-02 runner supplies a private live K2 owner")
	}
	root := filepath.Dir(probePath)
	real, err := filepath.EvalSymlinks(root)
	temp, tempErr := filepath.EvalSymlinks("/tmp")
	info, infoErr := os.Lstat(root)
	probeInfo, probeErr := os.Lstat(probePath)
	if err != nil || tempErr != nil || infoErr != nil || probeErr != nil || real != root ||
		filepath.Dir(root) != temp || !strings.HasPrefix(filepath.Base(root), "gul-e21-") ||
		!info.IsDir() || info.Mode().Perm() != 0o700 || !probeInfo.Mode().IsRegular() || probeInfo.Mode().Perm() != 0o600 {
		t.Fatal("native INIT-02 requires an owner-only physical campaign and probe file")
	}
	if os.Getenv("GUL_INIT02_NATIVE_CHILD") != "1" {
		profile, err := os.MkdirTemp(root, "wk-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(profile); err != nil {
				t.Error(err)
			}
		})
		binary, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		isolated := filepath.Join(profile, "init02-wails.test")
		data, err := os.ReadFile(binary)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(isolated, data, 0o700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(isolated, "-test.run=^TestInit02NativeWailsK2$", "-test.v", "-test.timeout=85s")
		cmd.Dir = profile
		cmd.Env = []string{"HOME=" + profile, "CFFIXED_USER_HOME=" + profile, "TMPDIR=" + profile,
			"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8", "GUL_RUN_NATIVE_WAILS_TEST=1",
			"GUL_INIT02_NATIVE_CHILD=1", "GUL_INIT02_NATIVE_PROBE=" + probePath}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := syscall.Kill(-cmd.Process.Pid, 0); err == nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				t.Error("native INIT-02 process group survived the test")
			} else if !errors.Is(err, syscall.ESRCH) {
				t.Error(err)
			}
		})
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(90 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-done
			t.Fatal("native INIT-02 child did not finish")
		}
		return
	}

	childDir, err := os.Getwd()
	if err != nil || filepath.Dir(childDir) != root || !strings.HasPrefix(filepath.Base(childDir), "wk-") ||
		os.Getenv("HOME") != childDir || os.Getenv("CFFIXED_USER_HOME") != childDir || os.Getenv("TMPDIR") != childDir {
		t.Fatal("native INIT-02 child home is not isolated")
	}
	var probe init02Probe
	raw, err := os.ReadFile(probePath)
	if err != nil || json.Unmarshal(raw, &probe) != nil || probe.Password == "" ||
		!contracts.ConsoleUUID(probe.Document) || !contracts.ConsoleUUID(probe.Version) || !contracts.ConsolePage(probe.Page) {
		t.Fatal("invalid native INIT-02 probe")
	}
	if probe.Mode == "read" && (!contracts.ConsoleUUID(probe.ReferenceDocument) ||
		!contracts.ConsoleUUID(probe.ReferenceVersion) || !contracts.ConsolePage(probe.ReferencePage)) {
		t.Fatal("invalid native INIT-02 reference target")
	}
	owner := filepath.Join(root, "gul")
	record, err := config.Load(owner)
	reg := record.Tools[domain.ToolHaeryong]
	if err != nil || reg.Locator.Path != filepath.Join(root, "proxy") || reg.Pin.Value != contracts.HaeryongSchemaPin {
		t.Fatal("WKWebView may attach only to the campaign owner routed through its K2 relay")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	attachment, err := host.Attach(ctx, owner)
	if err != nil {
		t.Fatal("Gul owner did not verify:", err)
	}
	desktop := WailsHost{URL: attachment.Origin, CertificateDER: attachment.CertificateDER,
		DesktopCredential: attachment.DesktopCredential, LibraryOrigin: attachment.LibraryOrigin}
	shown := make(chan struct{})
	call := nativeInvocation{done: make(chan error, 1), run: func() error {
		if probe.Mode == "render" {
			probeLibraryMarker(probe.Marker)
		}
		return desktop.run(ctx, nil, 15*time.Second, func() { close(shown) })
	}}
	nativeMain <- call
	defer func() {
		cancel()
		select {
		case err := <-call.done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("native INIT-02 window did not close")
		}
	}()
	select {
	case <-shown:
	case <-ctx.Done():
		t.Fatal("verified pinned WKWebView did not show")
	}
	eval := func(title, step, source string) string {
		t.Helper()
		var summary string
		diagnose := time.Now().Add(3 * time.Second)
		for ctx.Err() == nil {
			if got := probeLibraryEvaluate(title, source); got != "" {
				return got
			}
			if summary == "" && title != "child frame" && time.Now().After(diagnose) {
				summary = probeLibraryEvaluate(title, `JSON.stringify({
					path:location.pathname,login:!!document.querySelector('#login-password'),
					library:!!document.querySelector('[data-haeryong-mount]'),alert:!!document.querySelector('[role=alert]'),
					search:!!document.querySelector('[role=search]')})`)
				if step == "position acknowledged" {
					t.Log("WKWebView position HTTP:", probeLibraryEvaluate(title, `JSON.stringify(window.__init02PositionHTTP)`))
				}
				if strings.HasPrefix(step, "desktop Settings") {
					t.Log("WKWebView Settings state:", probeLibraryEvaluate(title, `(()=> {
						const host=document.querySelector('#settings-host');
						const field=host?.querySelector('[role=switch]');
						return JSON.stringify({host:!!host,checked:field?.checked,disabled:field?.disabled,
							loading:document.body?.innerText.includes('설정을 불러오는 중입니다.'),
							http:window.__init02SettingsHTTP??[]});
					})()`))
				}
			}
			time.Sleep(70 * time.Millisecond)
		}
		if summary != "" {
			t.Log("WKWebView state:", summary)
		}
		t.Fatalf("WKWebView did not complete %s", step)
		return ""
	}
	quote := func(value string) string {
		data, _ := json.Marshal(value)
		return string(data)
	}
	eval("Gul", "login submit", `(()=>{const input=document.querySelector('#login-password');
		const button=input?.form?.querySelector('button[type=submit]');
		if(!button||button.disabled)return null;input.value=`+quote(probe.Password)+`;button.click();return 'submitted'})()`)
	eval("Gul", "login authenticated", `document.querySelector('a[href="/workspaces"]')?'authenticated':null`)
	navigate := func(target string) string {
		return `(()=>{history.pushState(null,'',` + quote(target) + `);dispatchEvent(new PopStateEvent('popstate'));
			return 'navigating'})()`
	}
	if probe.Mode == "disable" {
		eval("Gul", "desktop Settings navigation", `(()=>{
			const link=document.querySelector('a[href="/settings"]');
			if(!link)return null;
			window.__init02SettingsHTTP=[];
			const fetchPage=window.fetch.bind(window);
			window.fetch=async (input,init)=>{
				const response=await fetchPage(input,init);
				const match=new URL(response.url,location.href).pathname.match(/\/gul\.v2\.SettingsService\/(Get|Update)$/);
				if(match)window.__init02SettingsHTTP.push([match[1],response.status]);
				return response;
			};
			link.click();return 'navigating'
		})()`)
		eval("Gul", "desktop Settings disable", `(()=>{
			const host=document.querySelector('#settings-host');
			const label=[...(host?.querySelectorAll('label')??[])].find(e=>e.textContent.trim()==='Dolgorae 사용');
			const field=label?.querySelector('[role=switch]');
			if(!field||field.disabled||!field.checked)return null;
			field.click();return 'clicked'})()`)
		eval("Gul", "desktop Settings disabled observation", `window.__init02SettingsHTTP.some(([method,status])=>method==='Update'&&status===200)&&
			document.querySelector('#settings-status')?.innerText.includes('Dolgorae가 비활성화되어 있습니다.')?'disabled':null`)
		return
	}
	if probe.Mode == "read" {
		eval("Gul", "Library navigation", navigate("/cockpit/library/library"))
	}
	reader := "/cockpit/library/reader?document_id=" + probe.Document + "&version_id=" + probe.Version + "&page=" + probe.Page
	selectButton := `const button=text=>[...document.querySelectorAll('button')].find(e=>e.textContent.trim()===text&&!e.disabled);`
	switch probe.Mode {
	case "read":
		eval("Gul", "observe position HTTP", `(()=>{
			const traffic=window.__init02PositionHTTP=[];
			const fetchPage=window.fetch.bind(window);
			window.fetch=async (url,init)=>{
				let input;
				try{input=JSON.parse(init?.body)}catch{}
				const save=url==='/gul.v2.Library/SaveReadingPosition';
				if(!save&&!(url==='/gul.v2.Library/Console'&&input?.path?.endsWith('/reading-position')))return fetchPage(url,init);
				const call={method:save?'SaveReadingPosition':'ReadReadingPosition',version:input?.version_id??input?.path?.split('/').at(-2),
					page:input?.page_path,if_match:input?.if_match,if_none_match:input?.if_none_match};
				traffic.push(call);
				try{
					const response=await fetchPage(url,init);
					call.status=response.status;
					void response.clone().json().then(body=>{
						const {exists,etag,revision,value}=body.data??{};
						call.body=body.error?{code:body.error.code,class:body.error.class}:body.code?{code:body.code}:
							{exists,etag,revision,value:value&&{opened:value.opened,page_path:value.page_path}};
					},()=>{call.body='non-JSON'});
					return response;
				}catch(error){call.fetchError=error.name;throw error}
			};
			return 'observing'
		})()`)
		eval("Gul", "catalog search", `(()=>{const e=document.querySelector('[role=search] input');
		if (!e) return null; Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(e,`+quote(probe.Term)+`);
		e.dispatchEvent(new Event('input',{bubbles:true})); return 'filled'})()`)
		eval("Gul", "submit catalog search", `(()=>{const e=document.querySelector('form[role=search] button:enabled');
			if(!e)return null;e.click();return 'searched'})()`)
		eval("Gul", "search hit", `(()=>{
			const panel=document.querySelector('form[role=search]')?.closest('section');
			const e=[...(panel?.querySelectorAll('ul a')??[])].find(e=>e.href?.includes(`+quote(probe.Version)+`));
			if(!e)return null;e.click();return 'selected'})()`)
		eval("Gul", "reference panel", `(()=>{
			const tab=[...document.querySelectorAll('[role=tab]')].find(e=>e.textContent.trim()==='Links'&&e.getClientRects().length);
			if(tab){tab.click();return 'selected'}
			const toggle=document.querySelector('#reader-context-toggle');
			if(toggle?.getAttribute('aria-expanded')==='false'&&!toggle.dataset.init02){toggle.dataset.init02='1';toggle.click()}
			return null})()`)
		eval("Gul", "reference follow", `(()=>{
			const panel=document.querySelector('section[aria-label="Authored references"]');
			if(!panel?.getClientRects().length)return null;
			const buttons=[...panel.querySelectorAll('button:enabled')];
			const edge=buttons.find(e=>e.textContent.trim()===`+quote(probe.Reference)+`);
			if(edge){edge.click();return 'selected'}
			const refresh=buttons.find(e=>e.textContent.trim()==='참조 새로고침');
			if(panel.querySelector('[role=alert]')&&refresh&&!refresh.dataset.init02){
				refresh.dataset.init02='1';refresh.click();
			}
			return null})()`)
		// Navigation updates the URL before React replaces the previous Reader.
		// Bind the click to the rendered Reader's own document, version and page.
		readerPanel := `const panel=document.querySelector('.library-reader-controls');
			const href=panel?.querySelector('a[href^="/cockpit/library/view?"]')?.href;
			if(!href)return null;
			const route=new URL(href).searchParams;
			if(route.get('document_id')!==` + quote(probe.ReferenceDocument) + `||route.get('version_id')!==` + quote(probe.ReferenceVersion) + `)return null;
			const button=text=>[...panel.querySelectorAll('button:enabled')].find(e=>e.textContent.trim()===text);`
		var observation struct {
			OK, Retry bool
			ETag      string
		}
		for attempt := 0; attempt < 4; attempt++ {
			eval("Gul", "logical reading position", `(()=>{`+readerPanel+`
				if(route.get('page')!==`+quote(probe.ReferencePage)+`)return null;
				const e=button('읽는 위치 저장');if(!e)return null;
				window.__init02PositionStart=window.__init02PositionHTTP.length;
				e.click();return 'selected'})()`)
			diagnostic := eval("Gul", "position acknowledged", `(()=>{`+readerPanel+`
				const traffic=window.__init02PositionHTTP.slice(window.__init02PositionStart)
					.filter(e=>e.version===route.get('version_id'));
				const call=window.__init02PositionHTTP.find(e=>e.method==='SaveReadingPosition'&&e.version===route.get('version_id'));
				const notice=panel.querySelector('[role=status]')?.textContent;
				if(!call){
					const read=traffic.at(-1);
					if(!read?.body||notice!=='읽는 위치의 저장 결과를 확인할 수 없습니다.')return null;
					return JSON.stringify({retry:read.status===429&&read.body.code==='BUSY',traffic,notice});
				}
				if(!call.body&&!call.fetchError)return null;
				const saved=call.status===200&&call.if_none_match==='*'&&call.body.exists===true&&call.body.revision===1&&
					call.body.value?.opened===true&&call.body.value.page_path===route.get('page');
				if(saved&&notice!=='읽는 위치를 저장했습니다.')return null;
				return JSON.stringify({ok:saved,etag:call.body?.etag,traffic,notice})})()`)
			t.Log("WKWebView position HTTP:", diagnostic)
			if err := json.Unmarshal([]byte(diagnostic), &observation); err != nil {
				t.Fatal("WKWebView position observation was invalid")
			}
			if !observation.Retry || attempt == 3 {
				break
			}
			// A burst can exhaust the read budget before the CAS lookup.
			// Allow it to refill before clicking again. No save was sent.
			time.Sleep(time.Second)
			observation.Retry = false
		}
		if !observation.OK || observation.ETag == "" {
			t.Fatal("WKWebView position save was not acknowledged")
		}
		// Reload the authenticated shell in WebKit, then read the saved position
		// with the same browser session. No in-memory Reader state survives.
		originalDocument := eval("Gul", "position before reload", `String(performance.timeOrigin)`)
		eval("Gul", "reload the authenticated shell", `(()=>{
			if(String(performance.timeOrigin)!==`+quote(originalDocument)+`)return 'reloaded';
			setTimeout(()=>location.reload(),0);return 'requested'
		})()`)
		eval("Gul", "fresh authenticated document", `String(performance.timeOrigin)!==`+quote(originalDocument)+`&&
			performance.getEntriesByType('navigation')[0]?.type==='reload'&&document.querySelector('a[href="/workspaces"]')?'reloaded':null`)
		readback := eval("Gul", "position readback after reload", `(()=>{
			if(window.__init02Readback)return JSON.stringify(window.__init02Readback);
			if(window.__init02Reading)return null;
			window.__init02Reading=true;
			void (async()=>{
				const headers={'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1',
					'X-Gul-Desktop':`+quote(attachment.DesktopCredential)+`};
				const session=await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers,body:'{}'});
				if(!session.ok)return {sessionStatus:session.status};
				headers['X-Gul-CSRF']=(await session.json()).session.csrfToken;
				const body=JSON.stringify({method:'GET',path:`+quote("/api/v1/versions/"+probe.ReferenceVersion+"/reading-position")+`,
					workspace:'',passive:true});
				for(let attempt=0;;attempt++){
					const response=await fetch('/gul.v2.Library/Console',{method:'POST',cache:'no-store',headers,body});
					const {data,error}=await response.json();
					if(attempt===3||response.status!==429||error?.code!=='BUSY'){
						return {status:response.status,code:error?.code,etag:data?.etag,revision:data?.revision,
							opened:data?.value?.opened,page:data?.value?.page_path};
					}
					await new Promise(resolve=>setTimeout(resolve,1000));
				}
			})().then(result=>{window.__init02Readback=result},error=>{window.__init02Readback={fetchError:error.name}});
			return null
		})()`)
		t.Log("WKWebView position reload HTTP:", readback)
		var reloaded struct {
			Status, Revision int
			ETag, Page       string
			Opened           bool
		}
		if err := json.Unmarshal([]byte(readback), &reloaded); err != nil || reloaded.Status != 200 || reloaded.Revision != 1 ||
			reloaded.ETag != observation.ETag || !reloaded.Opened || reloaded.Page != probe.ReferencePage {
			t.Fatal("WKWebView reading position changed after reload")
		}
		t.Logf("INIT02 WKWebView S1 reload position revision %d", reloaded.Revision)
	case "render":
		eval("Gul", "renderer entry", navigate(reader))
		eval("Gul", "native Library bridge", `(()=>{`+selectButton+`const e=[...document.querySelectorAll('.library-reader-controls a')][0];
			if(!e)return null;e.click();return 'opened'})()`)
		eval("Gul Library", "local renderer click", `(()=>{`+selectButton+`const e=button('문서 열기');if(!e)return null;e.click();return 'opened'})()`)
		origin := eval("child frame", "live K2 child frame marker", "")
		if !strings.HasPrefix(origin, "null@http://127.0.0.1:") ||
			(!strings.Contains(origin, "/r/") && !strings.Contains(origin, "/rd/")) {
			t.Fatalf("unexpected Branch B child frame origin %q", origin)
		}
		t.Logf("INIT02 WKWebView S2 renderer origin %s", origin)
	case "intake":
		// The panel transport is exercised in the authenticated HTTPS
		// WKWebView. The real host owns both injected picker outcomes.
		input, _ := json.Marshal(map[string]string{"desktop": attachment.DesktopCredential, "document": probe.Document,
			"version": probe.Version, "page": probe.Page, "project": probe.Project})
		eval("Gul", "native intake launch", `(()=>{
		  void (async(input)=>{
		    const h={'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1','X-Gul-Desktop':input.desktop};
		    const s=await fetch('/gul.v2.AuthService/GetSession',{method:'POST',headers:h,body:'{}'});
		    h['X-Gul-CSRF']=(await s.json()).session.csrfToken;
		    const call=async (method,body)=>{
		      const r=await fetch('/gul.v2.LibraryPanel/'+method,{method:'POST',headers:h,body:JSON.stringify(body)});
		      return r.ok && JSON.parse((await r.text()).trim().split('\n').at(-1)).phase;
		    };
		    if(await call('NativeImport',{project_id:input.project,title:'INIT02 native intake'})!=='imported')return;
		    if(await call('NativeSave',{document_id:input.document,version_id:input.version,path:input.page})!=='saved')return;
		    window.__init02Intake=true;
		  })(`+string(input)+`);return 'started'})()`)
		eval("Gul", "native intake result", `window.__init02Intake?'complete':null`)
		t.Log("INIT02 WKWebView S8 injected picker import and save were acknowledged")
	case "configuration":
		// Enter through the desktop navigation and wait for the mounted Library
		// and its panel bootstrap before attempting step-up or any settings change.
		for attempt := 1; ; attempt++ {
			eval("Gul", "configuration Library navigation", `(()=>{
				const link=document.querySelector('.read-cockpit-rail a[href="/cockpit/library"]');
				if(!link)return null;
				window.__init02ConfigEnteredAt=performance.now();
				link.click();return 'navigating'
			})()`)
			ready := eval("Gul", "configuration Library readiness", `(()=>{`+selectButton+`
				const section=document.querySelector('main .library-console');
				const mounted=!!section?.querySelector('[data-haeryong-mount]');
				const settings=!!button('Haeryong 설정');
				if(mounted&&settings)return 'ready';
				if(performance.now()-window.__init02ConfigEnteredAt<8000)return null;
				return JSON.stringify({mounted,settings,phase:section?.querySelector('[data-library-state]')?.dataset.libraryState})
			})()`)
			if ready == "ready" {
				break
			}
			t.Logf("Library readiness attempt %d: %s", attempt, ready)
			if attempt == 3 {
				t.Fatal("Haeryong settings did not become ready")
			}
			eval("Gul", "leave Library before retry", `(()=>{
				const link=document.querySelector('.read-rail a[href="/settings"]');
				if(!link)return null;
				link.click();return 'navigating'
			})()`)
			eval("Gul", "Library unmounted before retry", `location.pathname==='/settings'&&!document.querySelector('.library-console')?'left':null`)
		}
		input, _ := json.Marshal(map[string]string{"desktop": attachment.DesktopCredential, "password": probe.Password})
		eval("Gul", "configuration step-up request", `(()=>{
			void (async input=>{
				const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1','X-Gul-Desktop':input.desktop};
				const auth=(method,body)=>fetch('/gul.v2.AuthService/'+method,{method:'POST',headers,body:JSON.stringify(body)});
				const session=await auth('GetSession',{});
				headers['X-Gul-CSRF']=(await session.json()).session.csrfToken;
				window.__init02ConfigStep=(await auth('StepUp',{password:btoa(input.password)})).status;
			})(`+string(input)+`);
			return 'started'})()`)
		if got := eval("Gul", "configuration step-up acknowledgement", `window.__init02ConfigStep?String(window.__init02ConfigStep):null`); got != "200" {
			t.Fatalf("configuration step-up failed with HTTP %s", got)
		}
		eval("Gul", "configuration response observer", `(()=>{
			const fetchGul=window.fetch;
			window.fetch=async(...args)=>{
				const response=await fetchGul(...args);
				if(response.url.endsWith('/gul.v2.LibraryPanel/ConfigurationPlan')){
					const data=await response.clone().json().catch(()=>({}));
					const impact=data.impact_json?JSON.parse(data.impact_json):null;
					const observed=impact?.retention?.duration_reduced===true&&
						['before','after'].every(side=>impact?.exposure?.[side]?.management_origin==='https://gul-e21.fixture.ts.net:24444');
					window.__init02ConfigPlan=String(response.status)+(typeof data.code==='string'?' '+data.code:
						response.ok&&!observed?' no_reduction':'');
				}
				return response;
			};
			return 'observing'})()`)
		eval("Gul", "Haeryong settings", `(()=>{`+selectButton+`const e=button('Haeryong 설정');
			if(!e)return null;e.click();return 'open'})()`)
		eval("Gul", "retention field", `(()=>{const e=[...document.querySelectorAll('label')].find(e=>e.textContent.trim()==='휴지통 보관 기간')?.querySelector('input');
			if(!e)return null;Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(e,'7d');
			e.dispatchEvent(new Event('input',{bubbles:true}));return 'changed'})()`)
		eval("Gul", "configuration plan", `(()=>{`+selectButton+`const e=button('변경 영향 보기');if(!e)return null;e.click();return 'planned'})()`)
		if got := eval("Gul", "configuration plan acknowledgement", `window.__init02ConfigPlan??null`); got != "200" {
			t.Fatalf("configuration plan failed with HTTP %s", got)
		}
		time.Sleep(550 * time.Millisecond)
		eval("Gul", "configuration impact and confirmation", `(()=>{`+selectButton+`const e=button('이 계획으로 변경 적용');
			if(!e||!document.querySelector('section[aria-label="변경 영향 보기"] h2'))return null;
			e.click();return 'confirmed'})()`)
		eval("Gul", "configuration commit", `document.body.innerText.includes('변경 사항을 적용했습니다.')?'applied':null`)
		t.Log("INIT02 WKWebView S7 configuration plan and step-up observed")
	default:
		t.Fatal("invalid native INIT-02 probe mode")
	}
}
