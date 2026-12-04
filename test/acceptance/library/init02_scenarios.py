"""Live scenario assertions. Only completed observations can be promoted."""

from contextlib import closing, ExitStack
from concurrent.futures import ThreadPoolExecutor
import http.client
import json
import os
import re
import socket
import sqlite3
import ssl
import subprocess
import time
from urllib.parse import urlencode, urlsplit
import uuid

from init02_evidence import K2 as PINS, ROOT, digest, redacted, require
from init02_k2 import LOCAL, REMOTE, RENDERER, eventually
from init02_runtime import Chrome, control, view_path

OPEN = "post-versions-id-render-sessions"
DRAFT_OPEN = "post-drafts-id-render-sessions"
COST = ("post-drafts-id-retry", "post-generations", "post-jobs-id-resume", "post-scans", "post-versions-id-questions")
MARKUP = "<b>INIT02 literal Note</b>"
DISABLED = "SETTINGS_HEALTH_CODE_DISABLED"
REMOTE_SCENARIOS = {"S3", "S4", "S5", "S6", "S7", "S10"}
PRIVATE_PATH_HEADERS = {"haeryong-requested-path", "haeryong-resolved-path"}


class CampaignChecks:
    def __init__(self, checked, status, native_binary):
        self.checked = checked
        self.status = status
        self.scenarios = status["scenarios"]
        self.frame = {}
        self.logs = []
        self.executables = {}
        self.compatibility = {}
        self.native_binary = native_binary

    def observe(self, identifier, runtime, action, *args):
        label = f"{runtime.track.name}/{identifier}"
        print(f"INIT-02 {label} starting", flush=True)
        binary = digest(runtime.binary)
        try:
            result = action(*args)
        except (ValueError, OSError, subprocess.SubprocessError, KeyError, IndexError) as error:
            reason = str(error)
            try:
                redacted(reason)
            except ValueError:
                reason = type(error).__name__ + " with private diagnostics"
            row = {"status": "fail", "detail": reason}
        else:
            require(isinstance(result, dict) and result, "scenario returned no observations")
            row = {"status": "pass", **result}
        if identifier in REMOTE_SCENARIOS:
            row["physical_handset"] = "unverified"
        self.executables[label] = binary
        self.scenarios[identifier] = row
        print(f"INIT-02 {label} {row['status']}" + (" — " + row.get("detail", "") if row["status"] != "pass" else ""),
              flush=True)
        return row

    def native(self, runtime, gul, row, mode, **options):
        path = runtime.track.root / f"native-{mode}.json"
        with path.open("x") as file:
            json.dump({"Mode": mode, "Password": gul.password, "Document": row["document"],
                       "Version": row["version"], "Page": row["file"], **options}, file)
        path.chmod(0o600)
        result = subprocess.run(
            [self.native_binary, "-test.run=^TestInit02NativeWailsK2$", "-test.timeout=3m", "-test.v"],
            cwd=ROOT, env={**os.environ, "GUL_RUN_NATIVE_WAILS_TEST": "1", "GUL_INIT02_NATIVE_PROBE": str(path)},
            capture_output=True, text=True, timeout=195,
        )
        self.status["commands"]["TestInit02NativeWailsK2 " + mode] = result.returncode
        failure = re.search(r"WKWebView did not complete ([\w -]+)", result.stdout)
        state = re.search(r'WKWebView state: (\{"path":"/[a-z/]*","login":(?:true|false),"library":(?:true|false),'
                          r'"alert":(?:true|false),"search":(?:true|false)\})', result.stdout)
        refusal = re.search(r"configuration plan failed with HTTP (\d{3}(?: [A-Za-z_]+)?)", result.stdout)
        settings = re.search(r"WKWebView Settings state: (\{[^\r\n]{1,1024}\})", result.stdout)
        position = ""
        if mode == "read" and result.returncode:
            lines = re.findall(r"WKWebView position (?:reload )?HTTP: [^\r\n]{1,4096}", result.stdout)
            terminal = re.search(r"(?:WKWebView position save was not acknowledged|"
                                 r"WKWebView reading position changed after reload|"
                                 r"native INIT-02 (?:window did not close|process group survived the test|child did not finish))",
                                 result.stdout)
            if terminal:
                lines.append(terminal[0])
            if lines:
                position = " — " + " | ".join(dict.fromkeys(lines))
        require(result.returncode == 0 and "--- PASS: TestInit02NativeWailsK2" in result.stdout,
                f"native {mode} probe exited {result.returncode}" + (f" at {failure[1]}" if failure else "")
                + (f" {state[1]}" if state else "") + (f" (configuration plan HTTP {refusal[1]})" if refusal else "")
                + (f" {settings[1]}" if settings else "") + position)
        return result.stdout

    def track_a(self, runtime, k2, rows, candidate, provider):
        k2.configure_origins(rows["mapped"]["version"])
        with runtime.gul() as (gul, _):
            gul.setup()
            with Chrome(runtime, "configuration") as remote:
                remote.login(gul)
                self.observe("S7", runtime, self.configuration, runtime, gul, remote, k2, rows["annotated"], rows["mapped"])
        with runtime.gul(candidate=candidate) as (gul, _):
            gul.setup()
            self.observe("S1", runtime, self.local_read, runtime, gul, k2, rows)
        with runtime.gul() as (gul, process):
            gul.setup()
            with Chrome(runtime, "a") as remote:
                remote.login(gul)
                self.observe("fixture_files", runtime, self.gul_fixture_files, gul, remote, rows)
                self.observe("S4", runtime, self.unmapped, runtime, remote, rows["unmapped"])
                self.observe("S5", runtime, self.notes, remote, k2, rows["annotated"], runtime)
                with Chrome(runtime, "lifecycle") as lifecycle:
                    lifecycle.login(gul)
                    self.observe("S6", runtime, self.lifecycle, runtime, lifecycle, k2, rows["lifecycle"], rows["annotated"], process)
                self.observe("S8", runtime, self.intake, runtime, gul, k2, rows["plain"], remote)
                self.observe("5.3", runtime, self.remote_boundary, runtime, gul, remote, k2, rows["annotated"])
                self.observe("S11", runtime, self.cost, runtime, gul, remote, k2, rows["annotated"])
                self.observe("5.4", runtime, self.busy, runtime, remote, k2)
        self.observe("S9", runtime, self.legacy_cutover, runtime, k2)
        self.observe("S12", runtime, self.dolgorae_modes, runtime, k2, rows, provider)
        if self.scenarios["5.4"]["status"] == "pass" and not self.scenarios["5.4"].get("library_recovered"):
            self.scenarios["5.4"].update({"status": "fail", "detail": "availability and incompatibility recovery were not observed"})
        fixture_check = self.scenarios.pop("fixture_files")
        if self.scenarios["S1"]["status"] == "pass":
            self.scenarios["S1"].update({"fixture_file_readbacks": fixture_check})
            self.scenarios["S1"]["status"] = fixture_check["status"]
        proxies = [*runtime.retired_proxies, runtime.counts()]
        for entity, operation in (("version", OPEN), ("draft", DRAFT_OPEN)):
            require(all(counts[key].get(operation, 0) == 0 for counts in proxies for key in ("attempted", "forwarded")),
                    f"Track A observed a {entity} render Open")
        self.status["tracks"]["A_proxy"] = {
            "version": {"attempted": 0, "forwarded": 0}, "draft": {"attempted": 0, "forwarded": 0},
        }

    def track_b(self, runtime, k2, rows):
        with runtime.gul() as (gul, _):
            gul.setup()
            with Chrome(runtime, "remote") as remote, Chrome(runtime, "local", mobile=False) as local:
                remote.login(gul)
                local.configure_local_grant(gul)
                self.observe("S2", runtime, self.local_render, runtime, gul, k2, local, rows["local"])
                mapped = self.observe("S3", runtime, self.remote_render, runtime, remote, rows["mapped"], k2)
                if mapped["status"] != "pass" and self.scenarios.get("5.3", {}).get("status") == "pass":
                    self.scenarios["5.3"].update({"status": "fail", "detail": "Track B renderer boundary observation failed"})
                self.observe("S10", runtime, self.principal_end, runtime, remote, rows["mapped"])
        earlier = self.scenarios.get("S12", {"status": "unverified"})
        live = self.observe("S12", runtime, self.dolgorae_modes, runtime, k2, rows, None)
        self.scenarios["S12"] = {"status": "pass" if earlier["status"] == live["status"] == "pass" else "fail",
                                 "non_render": earlier, "live_render": live}

    def local_read(self, runtime, gul, k2, rows):
        by_id = {row["document_id"]: row for row in gul.library("/documents")["items"]}
        for alias, row in rows.items():
            require(by_id[row["document"]]["latest_version_id"] == row["version"], f"Gul inventory differs for {alias}")
        before = runtime.counts()
        doc, target = rows["annotated"], rows["local"]
        eventually(lambda: doc["version"] in json.dumps(k2.read("/api/v1/search", query={"q": "init02searchmarker"})),
                   "K2 did not index the annotated fixture")
        eventually(lambda: "INIT02 reference" in json.dumps(k2.read("/api/v1/versions/" + doc["version"] + "/references")),
                   "K2 fixture reference was not materialized")
        eventually(lambda: doc["version"] in json.dumps(k2.read("/api/v1/versions/" + target["version"] + "/backlinks")),
                   "K2 fixture backlink was not materialized")
        output = self.native(runtime, gul, doc, "read", Term="init02searchmarker", Reference="INIT02 reference",
                             ReferenceDocument=target["document"], ReferenceVersion=target["version"], ReferencePage=target["file"])
        after = runtime.counts()
        for name in ("library-search", "get-versions-id-references-resolve", "put-versions-id-reading-position"):
            require(after["forwarded"].get(name, 0) > before["forwarded"].get(name, 0), f"native S1 did not dispatch {name}")
        require(all(after[key].get(op, 0) == 0 for op in (OPEN, DRAFT_OPEN) for key in ("forwarded", "attempted")),
                "Track A native probe attempted an Open")
        principal = control(runtime.proxy, "position-principal")["principal"]
        require(principal.startswith("gul-session:"), "native position did not carry Gul's current principal")
        observed = k2.read(f"/api/v1/versions/{target['version']}/reading-position", principal=principal)
        reloaded = re.search(r"INIT02 WKWebView S1 reload position revision (\d+)", output)
        require(reloaded and observed["revision"] == int(reloaded[1]) and observed["exists"]
                and observed["value"]["page_path"] == target["file"], "K2 reading-position readback differs")
        return {"wkwebview": True, "fixture_count": len(rows), "attempted_open": 0, "forwarded_open": 0,
                "position_revision": observed["revision"]}

    def gul_fixture_files(self, gul, remote, rows):
        session = remote.session_values()
        for alias, row in rows.items():
            read, _ = self.download(gul, row, remote=session)
            require(read == row["bytes"], f"Gul file bytes differ for {alias}")
        return {"fixture_count": len(rows)}

    def download(self, gul, row, **kwargs):
        return gul.request("/gul.v2.Cockpit/Download", {"tool": "haeryong", "operation": "library-file",
                           "arguments": {"params": {"id": row["version"]}, "query": {"path": row["file"]}}},
                           binary=True, **kwargs)

    def unmapped(self, runtime, remote, row):
        before = runtime.counts()["attempted"].get(OPEN, 0)
        result = remote.run("unmapped attachment and worker navigation", """
            const view=input.origin+input.path;
            const response=await page.goto(view);
            const csp=response.headers()['content-security-policy'];
            if(!csp.includes("form-action 'none'; frame-src 'none'"))throw Error('unmapped CSP');
            if(await open().count()||await page.locator('iframe').count())throw Error('unmapped frame');
            await page.waitForFunction(()=>!!navigator.serviceWorker.controller);
            const worker=page.context().serviceWorkers().find(w=>w.url().endsWith('/service-worker.js'));
            const support=await worker.evaluate(()=>'replacesClientId' in FetchEvent.prototype);
            const [reply,file]=await Promise.all([page.waitForResponse(r=>r.url().endsWith('/gul.v2.Cockpit/Download')),
              page.waitForEvent('download'),button('파일 다운로드').first().click()]);
            if(!reply.ok()||!reply.headers()['content-disposition']?.startsWith('attachment')||
                reply.headers()['x-content-type-options']!=='nosniff'||file.suggestedFilename()!==input.filename)throw Error('attachment headers');
            const data=[];
            for await (const chunk of await file.createReadStream()) data.push(...chunk);
            if(JSON.stringify(data)!==JSON.stringify(input.bytes))throw Error('attachment bytes');
            const other=await page.context().newPage();
            try {
              for(const url of [input.origin+'/_gul/library-save/'+'0'.repeat(32),file.url()]){
                await other.goto(view);
                await other.waitForFunction(()=>!!navigator.serviceWorker.controller);
                const refusal=other.waitForNavigation();
                await other.evaluate(target=>location.assign(target),url);
                if((await refusal)?.status()!==404)throw Error('unexpected transfer use');
              }
            }finally{await other.close()}
            return {replaces_client_id:support,byte_count:data.length};
        """, {"origin": REMOTE, "path": view_path(row), "filename": row["file"], "bytes": list(row["bytes"])})
        require(runtime.counts()["attempted"].get(OPEN, 0) == before, "unmapped version attempted an Open")
        self.frame["unmapped"] = {"frame_src": [], "form_action": [], "no_iframe": True}
        self.logs.append(f"Chrome 158 replacesClientId observed={result['replaces_client_id']}. "
                         "When absent, an unused disclosed transfer identifier cannot distinguish a second same-origin tab. "
                         "A live registering client and one-use consumption still apply.")
        return {**result, "sha256": row["sha256"], "guessed_and_replayed_refused": True}

    def notes(self, remote, k2, row, runtime):
        path = REMOTE + "/cockpit/library/reader?" + urlencode({"document_id": row["document"], "version_id": row["version"]})
        remote.run("Review, Revisit and literal Note", """
            await page.goto(input.path);
            const change = async (op, method, route, action) => {
              const result=page.waitForResponse(r=>{
                if(!r.url().endsWith('/gul.v2.Library/Console'))return false;
                const value=r.request().postDataJSON();
                return value?.method===method&&value?.path?.endsWith(route);
              });
              await action();
              const response=await result.catch(()=>{throw Error(op+' request missing')});
              if(!response.ok())throw Error(op+' returned '+response.status()+' '+(await response.json()).error?.code);
            };
            await change('Review','PUT','/review',()=>button('검토 시작').click());
            await page.locator('#review-state').filter({hasText:'검토 중'}).waitFor().catch(()=>{throw Error('Review readback did not update')});
            await page.waitForTimeout(550);
            await change('Revisit','PUT','/revisit',()=>button('다시 볼 문서로 표시').click());
            await button('다시 볼 문서에서 해제').waitFor();
            await page.waitForTimeout(550);
            await page.getByLabel('새 메모').fill(input.note);
            await change('Note','POST','/annotations',()=>button('메모 저장').click());
            await page.getByText(input.note,{exact:true}).waitFor().catch(()=>{throw Error('literal Note did not render')});
            await page.reload();
            const note=page.getByText(input.note,{exact:true});
            await note.waitFor();
            if(await note.locator('b').count())throw Error('markup interpreted');
            await page.locator('#review-state').filter({hasText:'검토 중'}).waitFor();
            await button('다시 볼 문서에서 해제').waitFor();
            if(!await page.evaluate(marker=>![...Object.values(localStorage),...Object.values(sessionStorage)].some(v=>v.includes(marker)),input.note))
              throw Error('private Library data persisted in browser storage');
            return true;
        """, {"path": path, "note": MARKUP})
        version = "/api/v1/versions/" + row["version"]
        review = k2.read(version + "/review")
        history = k2.read(version + "/review/history")
        revisit = k2.read("/api/v1/documents/" + row["document"] + "/revisit")
        annotations = k2.read(version + "/annotations")
        annotation_body = [k2.read("/api/v1/annotations/" + item["annotation_id"]) for item in annotations.get("items", [])]
        require("reviewing" in json.dumps(review) and history.get("items") and '"flag": true' in json.dumps(revisit)
                and MARKUP in json.dumps([annotations, annotation_body]), "K2 Review/Revisit/Note readback differs")
        with closing(sqlite3.connect(f"file:{runtime.track.root / 'gul/gul.sqlite'}?mode=ro", uri=True)) as conn:
            conn.execute("BEGIN")
            tables = conn.execute("SELECT name FROM sqlite_schema WHERE type='table'").fetchall()
            for (table,) in tables:
                escaped = '"' + table.replace('"', '""') + '"'
                require(not any(key in table.lower() for key in ("annotation", "review", "revisit")), "unexpected Library table")
                for values in conn.execute(f"SELECT * FROM {escaped}"):
                    require(not any(marker in repr(values) for marker in (MARKUP, row["document"], row["version"])),
                            "unexpected Library fixture state in Gul SQLite")
        return {"review": "reviewing", "revisit": True, "literal_note": True, "sqlite_wal_visible": True}

    def intake(self, runtime, gul, k2, row, remote):
        root = runtime.track.root
        (root / "intake/nested").mkdir(parents=True)
        (root / "intake/index.html").write_text("<!doctype html><p>INIT02 native intake</p>")
        (root / "intake/nested/empty.txt").touch()
        project = k2.read("/api/v1/capabilities")["unfiled_project_id"]
        self.native(runtime, gul, row, "intake", Project=project)
        require((root / "download").read_bytes() == row["bytes"], "native strong-ETag save bytes differ")
        published = eventually(lambda: next((x for x in k2.read("/api/v1/documents")["items"]
                                              if x["title"] == "INIT02 native intake"), None), "native intake did not publish")
        version = f"/api/v1/versions/{published['latest_version_id']}"
        files = {entry["path"]: entry for entry in k2.read(version + "/files")["items"]}
        require("index.html" in files and files.get("nested/empty.txt", {}).get("kind") == "file",
                "K2 lacks the native-intake empty file metadata")
        empty, empty_headers = k2.request("GET", version + "/file", query={"path": "nested/empty.txt"})
        require(empty_headers.get("Content-Length") == "0" and empty == b"",
                "K2 metadata or readback of the native-intake empty file differed")
        session = remote.session_values()
        raw, all_headers = self.download(gul, row, remote=session)
        producer, producer_headers = k2.request("GET", f"/api/v1/versions/{row['version']}/file", query={"path": row["file"]})
        tag = producer_headers["ETag"]
        require(tag and tag.startswith('"') and all_headers["ETag"] == tag and raw == producer == row["bytes"],
                "Gul file or strong validator differs from the direct K2 read")
        cases = {"bare_range": ({"Range": "bytes=0-3"}, 206),
                 "matched_if_range": ({"Range": "bytes=0-3", "If-Range": tag}, 206),
                 "none_match": ({"If-None-Match": tag}, 304),
                 "missed_if_range": ({"Range": "bytes=0-3", "If-Range": '"different"'}, 200)}
        for case, (headers, status) in cases.items():
            content, metadata = self.download(gul, row, headers=headers, status=status, remote=session)
            require(metadata["ETag"] == tag, f"{case} changed ETag")
            if status == 206:
                require(content == producer[:4] and metadata["Content-Range"] == f"bytes 0-3/{len(producer)}",
                        "range response differs from direct K2 bytes")
            elif status == 304:
                require(not content, "304 contained bytes")
            else:
                require(content == raw and metadata["Content-Range"] is None, "nonmatching If-Range response differs")
        return {"native_injected_pickers": True, "human_appkit_dialogs": "unverified",
                "producer_empty_file_bytes": len(empty), "ranges_and_etag_match_direct_k2": True,
                "range_statuses": {key: val[1] for key, val in cases.items()}}

    def lifecycle(self, runtime, remote, k2, row, note_row, process):
        note = "<b>INIT02 deletion preview</b>"
        path = f"/api/v1/versions/{note_row['version']}"
        created = k2.write("POST", path + "/annotations", {
            "body": note, "selected_text": None, "body_ref": None, "context": None, "context_ref": None,
            "page_path": None, "page_query": "", "page_fragment": "", "region_id": None,
        })
        annotation = created["annotation_id"]
        link = REMOTE + "/cockpit/library/reader?" + urlencode({"document_id": row["document"], "version_id": row["version"]})
        guarded = ("lifecycle-plan-create", "lifecycle-plan-commit", "delete-annotations-id")
        before_step_up = runtime.counts()["forwarded"]
        unauthorized = remote.run("commit blocked before step-up", """
            const [bootstrap]=await Promise.all([
              page.waitForResponse(r=>r.url().endsWith('/gul.v2.LibraryPanel/GetBootstrap')),
              page.goto(input.link),
            ]);
            if(!bootstrap.ok())throw Error('lifecycle panel bootstrap HTTP '+bootstrap.status());
            await button('휴지통으로 이동').waitFor();
            return page.evaluate(async documentID=>{
              const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
              const post=(path,body)=>fetch('/gul.v2.'+path,{method:'POST',headers,body:JSON.stringify(body)});
              headers['X-Gul-CSRF']=(await (await post('AuthService/GetSession',{})).json()).session.csrfToken;
              for(const action of ['LifecycleCommit','DeleteNote']){
                const response=await post('LibraryPanel/'+action,{reference:documentID,confirmed:true});
                if(response.status!==403||(await response.json()).code!=='STEP_UP_REQUIRED')return false;
                await new Promise(resolve=>setTimeout(resolve,560));
              }
              return true;
            },input.document);
        """, {"link": link, "document": row["document"]})
        blocked = runtime.counts()["forwarded"]
        require(unauthorized and all(blocked.get(op, 0) == before_step_up.get(op, 0) for op in guarded),
                "pre-step-up lifecycle confirmation was not blocked before K2")
        prior = runtime.counts()["forwarded"].get("lifecycle-plan-commit", 0)
        remote.run("lifecycle impact preview and cancellation", """
            const stepped=await page.evaluate(async password=>{
              const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
              const auth=(method,body)=>fetch('/gul.v2.AuthService/'+method,{method:'POST',headers,body:JSON.stringify(body)});
              headers['X-Gul-CSRF']=(await (await auth('GetSession',{})).json()).session.csrfToken;
              return (await auth('StepUp',{password:btoa(password)})).ok;
            },input);
            if(!stepped)throw Error('remote lifecycle step-up failed');
            const [preview]=await Promise.all([
              page.waitForResponse(r=>r.url().endsWith('/gul.v2.LibraryPanel/LifecyclePlan')),
              button('휴지통으로 이동').click(),
            ]);
            if(!preview.ok())throw Error('lifecycle impact preview HTTP '+preview.status());
            const confirmation=page.locator('section[aria-label="휴지통 이동 영향 확인"]');
            await confirmation.getByRole('button',{name:'이 계획으로 휴지통 이동',exact:true}).waitFor();
            await confirmation.getByRole('button',{name:'취소',exact:true}).click();
            await confirmation.waitFor({state:'hidden'});
            return true;
        """, remote.gul_password)
        require(runtime.counts()["forwarded"].get("lifecycle-plan-commit", 0) == prior, "cancelled confirmation reached producer")
        initial = {"document": row["document"], "annotation": annotation, "note": note}
        actions = """
            return page.evaluate(async input=>{
              const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
              const auth=(method,body)=>fetch('/gul.v2.AuthService/'+method,{method:'POST',headers,body:JSON.stringify(body)});
              headers['X-Gul-CSRF']=(await (await auth('GetSession',{})).json()).session.csrfToken;
              const call=async(method,body={},wanted=200)=>{
                const res=await fetch('/gul.v2.LibraryPanel/'+method,{method:'POST',headers,body:JSON.stringify(body)});
                if(![].concat(wanted).includes(res.status))throw Error(method+' '+res.status);
                return res.json();
              };
              const wait=()=>new Promise(resolve=>setTimeout(resolve,560));
              if(input.step) {
                if(!(await auth('StepUp',{password:btoa(input.password)})).ok)throw Error('step up');
              }
              if(input.phase==='prepare'){
                await wait();
                const p=await call('LifecyclePlan',{document_id:input.document,operation:'trash'});
                if(!p.impact_json||!p.reference)throw Error('no producer impact');
                return {trash:p.reference};
              }
              if(input.phase==='valid'){
                await call('LifecycleCommit',{reference:input.trash,confirmed:true},[200,202]);
                await wait();
                const preview=await call('NoteDeletePreview',{annotation_id:input.annotation});
                if(!preview.reference||!JSON.stringify(preview).includes(input.note))throw Error('missing exact Note preview');
                return {note_ref:preview.reference};
              }
              if(input.phase==='prepare_purge'){
                await wait();
                const purge=await call('LifecyclePlan',{document_id:input.document,operation:'purge'});
                if(!purge.impact_json||!purge.reference)throw Error('no purge impact');
                return {purge:purge.reference};
              }
              if(input.phase==='expired'){
                for(const [method,reference] of [['DeleteNote',input.note_ref],['LifecycleCommit',input.purge]]){
                  await wait();
                  const r=await call(method,{reference,confirmed:true},403);
                  if(r.code!=='STEP_UP_REQUIRED')throw Error('precise expiry refusal missing');
                }
                return true;
              }
              await wait();
              await call('DeleteNote',{reference:input.note_ref,confirmed:true},[200,202]);
              await wait();
              await call('LifecycleCommit',{reference:input.purge,confirmed:true},[200,202]);
              for(let i=0;i<25;i++){
                await wait();
                const receipt=await call('GetMutationOutcome',{reference:input.purge});
                if(receipt.job?.state==='completed')return {purge:'completed',terminal_gc:true};
                const state=receipt.job?.result;
                if(receipt.state==='completed'&&receipt.job?.state==='paused'&&state?.stage==='gc'&&state?.reason==='protected'&&state?.metadata_removed===true)
                  return {purge:'paused',phase:'gc',reason:'protected',metadata_removed:true};
              }
              throw Error('unreconciled purge');
            },input);
        """
        prep = remote.run("authorized producer plan", actions, {**initial, "phase": "prepare"})
        control(process, "clock 4m59.999s")
        valid = remote.run("last valid instant, trash commit and delete preview", actions, {**initial, **prep, "phase": "valid"})
        prior_purge = runtime.counts()["forwarded"].get("lifecycle-plan-commit", 0)
        remote.run("purge impact preview and cancellation", """
            await page.goto(input);
            const panel=button('휴지통');
            await panel.waitFor().catch(()=>{throw Error('trash panel did not mount after committing Trash')});
            const [trash]=await Promise.all([
              page.waitForResponse(r=>r.url().endsWith('/gul.v2.LibraryPanel/GetTrash')),
              panel.click(),
            ]);
            if(!trash.ok())throw Error('Trash read HTTP '+trash.status());
            if(!(await trash.json()).items.some(row=>row.title==='INIT02 lifecycle'))throw Error('trashed fixture not listed');
            const purge=page.getByRole('listitem').filter({hasText:'INIT02 lifecycle'}).getByRole('button',{name:'영구 삭제',exact:true});
            await purge.waitFor().catch(()=>{throw Error('purge action absent for the trashed fixture')});
            const [preview]=await Promise.all([
              page.waitForResponse(r=>r.url().endsWith('/gul.v2.LibraryPanel/LifecyclePlan')),
              purge.click(),
            ]);
            if(!preview.ok())throw Error('purge impact preview HTTP '+preview.status());
            const confirmation=page.locator('section[aria-label="영구 삭제 영향 확인"]');
            await confirmation.getByRole('button',{name:'이 계획으로 영구 삭제',exact:true}).waitFor();
            await confirmation.getByRole('button',{name:'취소',exact:true}).click();
            await confirmation.waitFor({state:'hidden'});
            return true;
        """, REMOTE + "/cockpit/library/library")
        require(runtime.counts()["forwarded"].get("lifecycle-plan-commit", 0) == prior_purge,
                "cancelled purge confirmation reached producer")
        valid.update(remote.run("separate purge confirmation plan", actions, {**initial, "phase": "prepare_purge"}))
        before_expiry = runtime.counts()["forwarded"]
        control(process, "clock 5m")
        remote.run("five-minute edge and denied commits", actions, {**initial, **valid, "phase": "expired"})
        expired = runtime.counts()["forwarded"]
        require(all(expired.get(op, 0) == before_expiry.get(op, 0) for op in ("delete-annotations-id", "lifecycle-plan-commit")),
                "expired confirmations reached producer")
        before_delete = runtime.counts()["bodyless_cas_delete"]
        result = remote.run("fresh step-up, exact delete and purge readback", actions,
                            {**initial, **valid, "phase": "commit", "step": True, "password": remote.gul_password})
        require(runtime.counts()["bodyless_cas_delete"] == before_delete + 1,
                "producer did not receive exactly one bodyless annotation DELETE with a strong validator and operation key")
        history = k2.read(f"/api/v1/annotations/{annotation}/history")["items"]
        deleted = next((item for item in history if item.get("annotation_id") == annotation and item.get("action") == "delete"), {})
        require(deleted.get("deleted_at") and "body" in deleted and deleted["body"] is None,
                "producer Note history did not show the exact deletion")
        require(row["document"] not in json.dumps(k2.read("/api/v1/trash")),
                "purged document remained in the K2 Trash readback")
        self.compatibility["CO-K2-Q1"] = {"bodyless_delete": True, "strong_if_match": True, "operation_key_observed": True}
        self.compatibility["CO-K2-Q2"] = {"adapter_fields": ["annotation_value", "annotation_revision", "next_retry_at"],
                                          "purge": result}
        return {"pre_step_up_commit_dispatches": 0, "step_up_boundary_seconds": 300,
                "valid_immediately_before": True, "cancelled_plan_dispatches": {"trash": 0, "purge": 0},
                "producer_note_tombstone": {"action": "delete", "deleted_at_present": True, "body": None}, "purge": result}

    def configuration(self, runtime, gul, remote, k2, row, mapped):
        config = k2.read("/api/v1/configuration")
        mappings = config["configuration"]["network"]["renderer_mappings"]
        require(any(m["version_id"] == mapped["version"] and m["origin"] == RENDERER for m in mappings),
                "retention scenario requires the active mapped renderer configuration")
        initial = config["config_revision"]
        calls = ("get-configuration", "configuration-plan-create", "configuration-plan-commit", "operation-outcome")
        before = runtime.counts()["forwarded"]
        remote.run("remote configuration refuses at every stage", """
            await page.goto(input.origin+'/settings');
            return page.evaluate(async input=>{
              const headers={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
              const request=(service,method,body={})=>fetch('/gul.v2.'+service+'/'+method,
                {method:'POST',headers,body:JSON.stringify(body)});
              headers['X-Gul-CSRF']=(await (await request('AuthService','GetSession')).json()).session.csrfToken;
              if(!(await request('AuthService','StepUp',{password:btoa(input.password)})).ok)throw Error('step up');
              for(const name of ['GetConfiguration','ConfigurationPlan','ConfigurationCommit','GetConfigurationOutcome']){
                if((await request('LibraryPanel',name)).status!==403)throw Error(name+' admitted');
                await new Promise(resolve=>setTimeout(resolve,560));
              }
              return true;
            },input);
        """, {"origin": REMOTE, "password": gul.password})
        after = runtime.counts()["forwarded"]
        require(all(after.get(name, 0) == before.get(name, 0) for name in calls) and
                k2.command("config", "show")["config_revision"] == initial, "remote configuration reached producer")
        denied = gul.rpc("LibraryPanel", "ConfigurationCommit", {"reference": row["document"], "confirmed": True},
                         status=403)
        blocked = runtime.counts()["forwarded"]
        require(denied.get("code") == "STEP_UP_REQUIRED" and
                all(blocked.get(name, 0) == after.get(name, 0) for name in calls),
                "pre-step-up desktop configuration confirmation was not blocked before K2")
        self.native(runtime, gul, row, "configuration")
        updated = k2.read("/api/v1/configuration")
        require(updated["config_revision"] == initial + 1 and updated["configuration"]["retention"]["trash"] == "7d",
                "desktop retention change not observed")
        require(updated["configuration"]["network"]["renderer_mappings"] == mappings, "retention commit changed renderer mappings")
        require(runtime.counts()["forwarded"].get("configuration-plan-commit", 0) == before.get("configuration-plan-commit", 0) + 1,
                "desktop required exactly one K2 configuration commit")
        return {"remote_configuration_dispatches": 0, "pre_step_up_commit_dispatches": 0,
                "desktop_configuration_commits": 1, "retention": "7d", "renderer_mappings_active": True}

    def remote_boundary(self, runtime, gul, remote, k2, row):
        canary = runtime.track.root / "private-source"
        canary.mkdir()
        project = k2.write("POST", "/api/v1/projects", {"name": "INIT02 private source"})
        k2.patch({"projects": {project["project_id"]: {"sources": [{
            "source_id": str(uuid.uuid4()), "kind": "files", "root_path": str(canary),
            "repo_id": None, "retention_mode": "reference_only", "provider_ids": [],
        }]}}})
        raw = k2.command("config", "show")
        require(str(canary) in json.dumps(raw), "K2 owner view does not contain the private-path positive control")
        notes_path = f"/api/v1/versions/{row['version']}/annotations"
        clean = {"body": "INIT02 메모 and ASCII text", "selected_text": "INIT02 선택 text",
                 "page_query": "chapter=two&mode=read", "page_fragment": "part-2"}
        private = {"body": f"INIT02 memo {canary}/body", "selected_text": f"file://{canary}/selection",
                   "page_query": f"chapter={canary}/query", "page_fragment": f"{canary}/fragment"}
        fixture_fields = {"body_ref": None, "context": None, "context_ref": None,
                          "page_path": row["file"], "region_id": None}
        clean_note = k2.write("POST", notes_path, {**fixture_fields, **clean})["annotation_id"]
        private_note = k2.write("POST", notes_path, {**fixture_fields, **private})["annotation_id"]
        native = next((note for note in k2.read(notes_path)["items"] if note["annotation_id"] == private_note), {})
        require(all(native.get(field) == private[field] for field in ("body", "selected_text"))
                and all(native.get(anchor, {}).get(field) == private[field]
                        for anchor in ("anchor", "original_anchor") for field in ("page_query", "page_fragment")),
                "K2 annotation list does not contain the six private-path positive controls")
        result = remote.run("private path and literal text boundary", """
            const body={method:'GET',path:'/api/v1/documents',workspace:''};
            await page.goto(input.origin+'/cockpit/library/library');
            const literal=page.getByText('INIT02 <b>literal annotated</b>',{exact:true});
            await literal.first().waitFor();
            if(await literal.first().locator('b').count())throw Error('markup escaped incorrectly');
            const checked=await page.evaluate(async ({body,canary,privateHeaders,notes})=>{
              const h={'X-Gul-Request':'1','Content-Type':'application/json','Connect-Protocol-Version':'1'};
              const call=(p,b)=>fetch(p,{method:'POST',headers:h,body:JSON.stringify(b)});
              h['X-Gul-CSRF']=(await (await call('/gul.v2.AuthService/GetSession',{})).json()).session.csrfToken;
              const catalog=await call('/gul.v2.Library/Console',body);
              const refused=await call('/gul.v2.LibraryPanel/GetConfiguration',{});
              const safe=async response=>![...response.headers].some(([name,value])=>
                privateHeaders.includes(name)||value.includes(canary))&&!(await response.clone().text()).includes(canary);
              if(!catalog.ok||refused.status!==403||!await safe(catalog)||!await safe(refused))
                throw Error('remote catalog or configuration boundary failed');

              const entries=[
                ['Library.Console','/gul.v2.Library/Console',{...body,path:notes.path}],
                ['Cockpit.Invoke','/gul.v2.Cockpit/Invoke',{tool:'haeryong',operation:'library-annotations',
                  arguments:{params:{id:notes.version}}}],
              ];
              const occurrences={};
              for(const [surface,path,request] of entries){
                const reply=await call(path,request);
                if(!reply.ok)throw Error(surface+' annotation read HTTP '+reply.status);
                if(!await safe(reply))throw Error(surface+' annotation response leaked a path');
                const {data:{items}}=await reply.json();
                const hidden=items.find(note=>note.annotation_id===notes.privateId);
                const clean=items.find(note=>note.annotation_id===notes.cleanId);
                if(hidden?.body!==null||hidden?.selected_text!==null||clean?.body!==notes.clean.body||
                  clean?.selected_text!==notes.clean.selected_text)
                  throw Error(surface+' annotation text projection differs');
                for(const anchor of ['anchor','original_anchor']){
                  if(hidden[anchor]?.page_query!==''||hidden[anchor]?.page_fragment!==''||
                    clean[anchor]?.page_query!==notes.clean.page_query||clean[anchor]?.page_fragment!==notes.clean.page_fragment)
                    throw Error(surface+' annotation location projection differs');
                }
                occurrences[surface]=0;
              }
              return occurrences;
            },{body,canary:input.canary,privateHeaders:input.privateHeaders,notes:input.notes});
            return checked;
        """, {"origin": REMOTE, "canary": str(canary), "privateHeaders": sorted(PRIVATE_PATH_HEADERS),
              "notes": {"path": notes_path, "version": row["version"], "clean": clean,
                        "cleanId": clean_note, "privateId": private_note}})
        downloaded, headers = self.download(gul, row, remote=remote.session_values())
        _, producer_headers = k2.request("GET", "/api/v1/versions/" + row["version"] + "/file",
                                        query={"path": row["file"]})
        remote_fields = list(headers.items()) + list(headers.trailers.items() if headers.trailers else ())
        private_fields = {name.lower() for name, value in producer_headers.items()
                          if re.search(r"private|internal|(?:file|source)[-_]?path", name, re.I) or str(canary) in value}
        require(downloaded == row["bytes"] and
                all(str(canary) not in value and name.lower() not in private_fields | PRIVATE_PATH_HEADERS for name, value in remote_fields),
                "remote download headers or trailers disclosed a producer path")
        response = remote.run("remote admission credentials prepared", """
           const c=(await page.context().cookies(input)).find(c=>c.name==='__Host-gul-session');
           const r=await page.evaluate(()=>fetch('/gul.v2.AuthService/GetSession',{method:'POST',
             headers:{'Content-Type':'application/json','X-Gul-Request':'1','Connect-Protocol-Version':'1'},body:'{}'}).then(r=>r.json()));
           return {cookie:c.value,csrf:r.session.csrfToken};
        """, REMOTE)
        target = "/gul.v2.Library/Console"
        body = json.dumps({"method": "GET", "path": "/api/v1/documents", "workspace": ""}).encode()
        headers = {"Host": urlsplit(REMOTE).netloc, "Origin": REMOTE, "Content-Type": "application/json",
                   "X-Gul-Request": "1", "X-Gul-CSRF": response["csrf"], "Cookie": "__Host-gul-session=" + response["cookie"],
                   "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty"}
        frames = self.audit_library_events(gul, k2, headers, row, canary)
        rejected = 0
        previous = runtime.counts()["forwarded"].get("library-documents", 0)
        for field in ("Origin", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest"):
            for case in ("wrong", "missing", "duplicate"):
                with closing(http.client.HTTPSConnection("127.0.0.1", 24443, context=gul.context, timeout=10)) as conn:
                    conn.putrequest("POST", target, skip_host=True, skip_accept_encoding=True)
                    for name, value in headers.items():
                        if name != field or case != "missing":
                            conn.putheader(name, "invalid" if name == field and case == "wrong" else value)
                    if case == "duplicate":
                        conn.putheader(field, headers[field])
                    conn.putheader("Content-Length", str(len(body)))
                    conn.endheaders(body)
                    reply = conn.getresponse()
                    require(reply.status in (401, 403) and os.fsencode(canary) not in reply.read(), "remote admission accepted invalid metadata")
                    rejected += 1
        require(runtime.counts()["forwarded"].get("library-documents", 0) == previous, "invalid requests reached K2")
        return {"strict_origin_and_fetch_metadata_denials": rejected, "raw_owner_path_present": True,
                "remote_path_occurrences": 0, "private_path_header_occurrences": 0,
                "remote_sse_frames_inspected": frames, "literal_text": True,
                "annotation_r3_09": {"native_canary_fields": 6, "clean_fields_preserved": True, "path_occurrences": result}}

    def audit_library_events(self, gul, k2, headers, row, canary):
        with closing(http.client.HTTPSConnection("127.0.0.1", 24443, context=gul.context, timeout=8)) as conn:
            conn.request("POST", "/gul.v2.Library/ConsoleEvents", b'{"workspace":""}',
                         {**headers, "Accept": "text/event-stream"})
            reply = conn.getresponse()
            require(reply.status == 200 and reply.getheader("Content-Type", "").startswith("text/event-stream"),
                    "remote Library event stream did not open")
            require(all(name.lower() not in PRIVATE_PATH_HEADERS and str(canary) not in value for name, value in reply.headers.items()),
                    "remote Library event response disclosed a path header")
            frames = 0

            def frame():
                nonlocal frames
                lines = []
                for _ in range(12):
                    line = reply.readline(8193)
                    require(line and len(line) <= 8192 and os.fsencode(canary) not in line, "invalid or leaking remote SSE frame")
                    if not line.strip():
                        frames += 1
                        return lines
                    lines.append(line)
                raise ValueError("remote Library SSE frame exceeded the line bound")

            require(b": ready\n" in frame(), "remote Library stream lacked a ready frame")
            marker = "INIT02 SSE invalidation"
            path = f"/api/v1/versions/{row['version']}/annotations"
            created = k2.write("POST", path, {"body": marker, "selected_text": None, "body_ref": None,
                                              "context": None, "context_ref": None, "page_path": None,
                                              "page_query": "", "page_fragment": "", "region_id": None})
            require(k2.read("/api/v1/annotations/" + created["annotation_id"])["body"] == marker, "K2 event mutation did not persist")
            for _ in range(12):
                lines = frame()
                if b"event: library.invalidated\n" not in lines:
                    continue
                require(b"data: {}\n" in lines, "remote Library invalidation carried an unexpected payload")
                # The broker omits a cursor from its initial snapshot.
                if any(line.startswith(b"id: ") for line in lines):
                    return frames
        raise ValueError("remote Library SSE did not deliver a producer invalidation")

    def register_pin(self, runtime, gul, digest_pin):
        current = gul.settings()
        return gul.rpc("SettingsService", "SaveTool", {
            "expectedRevision": current["revision"],
            "registration": {"toolId": "haeryong", "enabled": True, "remote": True,
                             "locator": {"kind": "root", "path": str(runtime.track.root / "proxy"), "profile": "e21"},
                             "pin": {"kind": "digest", "value": digest_pin}},
        })

    def legacy_cutover(self, runtime, k2):
        root = runtime.track.root
        credential = root / "retired-token"
        credential.write_bytes(os.urandom(32))
        credential.chmod(0o600)
        fingerprint = "sha256:" + digest(credential)
        credential.chmod(0o000)

        def assert_unreadable():
            require(credential.stat().st_mode & 0o777 == 0, "legacy credential permission changed")
            try:
                with credential.open("rb"):
                    pass
            except PermissionError:
                return
            raise ValueError("the campaign UID can open the legacy credential canary")

        assert_unreadable()
        legacy_digest = "sha256:db3db640d7c93868f524601fd5c4e1c90dd8838b9d9422a57c34fae09c0e06a3"
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as canary:
            canary.bind(("127.0.0.1", 0))
            canary.listen()

            def seed(record):
                tool = record["tools"]["haeryong"]
                tool["pin"]["value"] = legacy_digest
                record["haeryong_owner_pairing"] = {
                    "profile": tool["locator"]["profile"], "library_id": "init02-legacy",
                    "origin": f"http://127.0.0.1:{canary.getsockname()[1]}",
                    "credential_file": str(credential), "token_fingerprint": fingerprint,
                }

            with runtime.gul(edit_initial=seed) as (gul, _):
                gul.setup()
                migrated = json.loads((root / "gul/config.json").read_text())
                require("haeryong_owner_pairing" not in migrated and migrated["tools"]["haeryong"]["pin"]["value"] == legacy_digest,
                        "legacy migration did not preserve the registration")
                state = gul.rpc("SettingsService", "ListTools")
                require("INCOMPATIBLE" in json.dumps(state).upper(), "legacy pin was not reported incompatible")
                # Register and CompleteSetup can consume both mutation tokens.
                time.sleep(0.55)
                self.register_pin(runtime, gul, "sha256:" + PINS["schema"])
                require(gul.library("/documents")["items"], "K2 did not read through the UDS after cutover")
                runtime.withdraw()
                k2.stop()
                try:
                    read = gul.rpc("Library", "Console", {"method": "GET", "path": "/api/v1/documents"}, status=(502, 503))
                    require("unavailable" in json.dumps(read).lower(), "missing K2 socket did not report unavailable")
                finally:
                    k2.launch()
                    runtime.start_proxy()
            canary.setblocking(False)
            try:
                incoming, _ = canary.accept()
            except BlockingIOError:
                pass
            else:
                incoming.close()
                raise ValueError("retired TCP fallback connected")
        assert_unreadable()
        self.checked(["bash", "scripts/with-test-go.sh", "env", "GOTOOLCHAIN=local", "go", "test", "-race",
                      "-count=1", "./internal/host", "-run", "^TestHaeryongK2LegacyMigration$"],
                     timeout=180)
        self.status["commands"]["TestHaeryongK2LegacyMigration"] = 0
        return {"legacy_migration_preserved": True, "legacy_tcp_accepts": 0, "legacy_credential_reads": 0,
                "unreadable_same_uid_canary": True,
                "go_retired_credential_read_observer": {"file": "internal/host/haeryong_migration_test.go",
                                                       "test": "TestHaeryongK2LegacyMigration", "exit_code": 0},
                "atime_excluded": "macOS APFS relatime does not provide a reliable positive read control"}

    def cost(self, runtime, gul, remote, k2, row):
        record = gul.settings()
        require(not record.get("haeryongRemoteAiEnabled", False), "remote AI did not default false")
        for ai in (False, True):
            expected = "features.ai"
            if ai:
                k2.patch({"ai": {"enabled": True}})
            eventually(lambda: (expected in k2.read("/aquarium/v1/describe")["capabilities"]) == ai,
                       "K2 Describe capability did not match the scratch AI setting")
            if not ai:
                remote.run("AI-hidden document UI", """
                    await page.goto(input);
                    await button('읽는 위치 저장').waitFor();
                    if(await page.getByRole('tab',{name:/AI|질문/}).count()||
                      await page.getByRole('button',{name:/질문하기|AI 실행|생성 시작/}).count())throw Error('AI UI exposed');
                    return true;
                """, REMOTE + "/cockpit/library/reader?" + urlencode({"document_id": row["document"], "version_id": row["version"]}))
            for toggle in (False, True):
                gul.update(haeryongRemoteAiEnabled=toggle)
                prior = runtime.counts()["attempted"]
                remote.run("provider operations blocked in the checked Tailnet bundle", """
                    await page.goto(input.origin+'/cockpit/library/library');
                    await page.getByTestId('library-document').first().waitFor();
                    return page.evaluate(async input=>{
                      const h={'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'};
                      const call=(p,b)=>fetch(p,{method:'POST',headers:h,body:JSON.stringify(b)});
                      const session=await call('/gul.v2.AuthService/GetSession',{});
                      h['X-Gul-CSRF']=(await session.json()).session.csrfToken;
                      for(const operation of input.ops){
                        const res=await call('/gul.v2.Cockpit/Invoke',{tool:'haeryong',operation,key:crypto.randomUUID(),arguments:{}});
                        if(![403,404].includes(res.status))throw Error('cost route admitted');
                        await new Promise(resolve=>setTimeout(resolve,560));
                      }
                      if((await call('/gul.v2.SettingsService/Update',{expectedRevision:input.revision,haeryongRemoteAiEnabled:true})).status!==403)
                        throw Error('remote settings gate');
                      return true;
                    },input);
                """, {"origin": REMOTE, "ops": COST, "revision": gul.settings()["revision"]})
                for op in COST:
                    gul.rpc("Cockpit", "Invoke", {"tool": "haeryong", "operation": op, "key": str(uuid.uuid4()),
                                                 "arguments": {}}, status=(403, 404))
                    time.sleep(0.55)
                after = runtime.counts()["attempted"]
                require(all(after.get(op, 0) == prior.get(op, 0) == 0 for op in COST), "cost call attempted at UDS boundary")
        k2.patch({"ai": {"enabled": False}})
        gul.update(haeryongRemoteAiEnabled=False)
        self.checked(["bash", "scripts/with-test-go.sh", "go", "test", "./internal/cockpit/router",
                      "-run", "^TestHaeryongK2RemoteAILivePolicy$", "-count=1"])
        self.status["commands"]["TestHaeryongK2RemoteAILivePolicy"] = 0
        return {"describe_without_and_with_ai": True, "ui_hidden_without_ai": True, "pre_filter_attempts": dict.fromkeys(COST, 0),
                "capability_absent_toggle_enabled": {"test": "TestHaeryongK2RemoteAILivePolicy/features_ai_absent_toggle_true",
                                                     "producer_dispatches": dict.fromkeys(COST, 0)}}

    def busy(self, runtime, remote, k2):
        remote.remote_catalog()
        project = k2.read("/api/v1/capabilities")["unfiled_project_id"]
        misses = []
        for pages in (128, 256, 512):
            prior = {row["job_id"] for row in k2.read("/api/v1/jobs")["items"]}
            corpus = {f"p{index:03}.html": (f"<!doctype html><p>{index:03} " + "init02 corpus " * 9350 + "</p>").encode()
                      for index in range(pages)}
            corpus["large-token.html"] = b"<!doctype html><p>" + b"x" * 200000 + b"</p>"
            try:
                with ThreadPoolExecutor(max_workers=1) as queue:
                    importing = queue.submit(k2.import_files, project, corpus, {"document": {"title": f"INIT02 bulk {pages}"}})
                    job = eventually(lambda: next((row for row in k2.read("/api/v1/jobs")["items"]
                                                   if row["job_id"] not in prior and row.get("state") == "running"
                                                   and row.get("kind") == "derived_index"), None),
                                     "derived_index window missed", seconds=45)
                    key = remote.run("running job cancel", """
                        const row=page.locator('li').filter({hasText:/derived_index.*실행 중/});
                        const pending=page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Console') &&
                         r.request().postDataJSON()?.path==='/api/v1/jobs/'+input+'/cancel');
                        await row.getByRole('button',{name:'작업 취소',exact:true}).click();
                        const res=await pending;
                        if(!res.ok())throw Error('cancel refused');
                        return res.request().postDataJSON().headers['Idempotency-Key'];
                    """, job["job_id"])
                    importing.result()
                    outcome = eventually(lambda: k2.read("/api/v1/jobs/" + job["job_id"]).get("state") == "cancelled",
                                         "producer job did not cancel")
                    receipt = k2.read("/api/v1/operations/" + key)
                    require(outcome and receipt.get("operation_id") == key, "cancel receipt did not bind the observed job")
                    return {"running_job_cancelled": True, "attempt_pages": pages, "missed_windows": misses}
            except ValueError:
                misses.append(pages)
        raise ValueError("§5.4 did not observe a cancelled derived_index job in 128, 256 or 512 page attempts")

    def render(self, runtime, browser, origin, row, marker, mode, owner_values=(), *, capture_cookie=False):
        attempted = runtime.counts()["attempted"].get(OPEN, 0)
        result = browser.run("explicit render and frame policy", """
            await page.addInitScript(()=>{
              window.init02Messages=[];
              const keep=v=>{if(window.init02Messages.length<256){
                try{window.init02Messages.push(JSON.stringify(v))}catch{}
              }};
              const original=window.postMessage;
              window.postMessage=function(...args){keep(args[0]);return original.apply(this,args)};
              const send=MessagePort.prototype.postMessage;
              MessagePort.prototype.postMessage=function(...args){keep(args[0]);return send.apply(this,args)};
              const install=MessagePort.prototype.addEventListener;
              const seen=new WeakSet();
              const observe=port=>{
                if(!seen.has(port)){seen.add(port);install.call(port,'message',e=>keep(e.data));}
              };
              MessagePort.prototype.addEventListener=function(...args){observe(this);return install.apply(this,args)};
              const receiver=Object.getOwnPropertyDescriptor(MessagePort.prototype,'onmessage');
              if(receiver?.configurable)Object.defineProperty(MessagePort.prototype,'onmessage',{
                 ...receiver,set(value){observe(this);return receiver.set.call(this,value);}
              });
              addEventListener('message',e=>keep(e.data));
            });
            const view=input.origin+input.path;
            await page.goto(view);
            const response=await page.reload();
            const CSP=response.headers()['content-security-policy'].split(';').map(s=>s.trim().split(/ +/));
            if(await page.locator('iframe').count())throw Error('pre-click frame');
            const requests=[],rendererCookies=[],parentPolicies=[],pending=[],secrets=[];
            let delivery=0,sharedGulCookie=false;
            const rendererURL=value=>{
              const origin=value.match(/^https?:[/][/][^/?#]+/)?.[0]??'';
              const port=Number(origin.split(':').at(-1));
              return input.renderer ? origin===input.renderer :
                origin.startsWith('http://127.0.0.1:')&&port>=23488&&port<=23495;
            };
            const auditRequest=async request=>{
              if(rendererURL(request.url()) && request.isNavigationRequest()){
                requests.push(request.url());
                const headers=await request.allHeaders();
                sharedGulCookie ||= !!headers.cookie?.includes('__Host-gul-session=');
                if(request.method()==='POST'&&request.url().includes('/__haeryong/handoff')){
                  delivery++;
                  const field=request.postData()?.split('&').find(pair=>pair.startsWith('secret='));
                  if(field)secrets.push(decodeURIComponent(field.slice('secret='.length).replace(/[+]/g,' ')));
                }
              }
            };
            const auditResponse=async response=>{
              if(!rendererURL(response.url()))return;
              for(const field of await response.headersArray()){
                if(field.name.toLowerCase()==='set-cookie'){
                  const pair=field.value.split(';',1)[0];
                  rendererCookies.push(pair.slice(pair.indexOf('=')+1));
                }else if(field.name.toLowerCase()==='content-security-policy'){
                  const ancestors=field.value.split(';').map(s=>s.trim()).find(s=>s.startsWith('frame-ancestors '));
                  if(ancestors)parentPolicies.push(ancestors.split(/ +/).slice(1));
                }
              }
            };
            let auditErrors=0;
            const onRequest=request=>pending.push(auditRequest(request).catch(()=>{auditErrors++}));
            const onResponse=response=>pending.push(auditResponse(response).catch(()=>{auditErrors++}));
            page.on('request',onRequest);
            page.on('response',onResponse);
            const openCall=page.waitForResponse(r=>r.url().endsWith('/gul.v2.Library/Open')&&r.status()===201);
            await open().click();
            const opened=await (await openCall).json();
            await ready();
            await frame().getByText(input.marker,{exact:true}).waitFor();
            const actual=await frame().locator('body').evaluate(()=>location.origin);
            const child=page.frames().find(f=>f!==page.mainFrame()&&f.url().startsWith(actual));
            if(!child)throw Error('renderer child missing');
            const policies=Object.fromEntries(CSP.filter(p=>['frame-src','form-action'].includes(p[0])).map(([k,...v])=>[k,v]));
            if(actual===input.origin || !policies['frame-src']?.includes(actual))throw Error('opened renderer outside CSP');
            if(input.renderer && (actual!==input.renderer||['form-action','frame-src'].some(p=>policies[p].join()!==input.renderer)))
              throw Error('remote CSP is not a singleton');
            page.off('request',onRequest);
            page.off('response',onResponse);
            await Promise.all(pending);
            if(auditErrors)throw Error('renderer wire observation failed');
            const audited={};
            if(!parentPolicies.some(p=>p.includes(input.origin))||delivery!==1)throw Error('K2 frame-ancestors or handoff missing');
            if(input.audit){
              const session=(await page.context().cookies(input.origin)).find(c=>c.name==='__Host-gul-session');
              const csrf=await page.evaluate(()=>fetch('/gul.v2.AuthService/GetSession',{method:'POST',
               headers:{'Content-Type':'application/json','Connect-Protocol-Version':'1','X-Gul-Request':'1'},body:'{}'})
               .then(r=>r.json()).then(r=>r.session.csrfToken));
              if(!session?.value||!csrf||delivery!==1||secrets[0]!==opened.handoff?.secret||!rendererCookies.some(v=>v.length>12)||
                  !parentPolicies.some(p=>p.includes(input.origin))) throw Error('incomplete renderer boundary observations');
              const messages=await Promise.all(page.frames().map(f=>f.evaluate(()=>window.init02Messages??[])));
              const fields=await Promise.all(page.frames().filter(f=>f!==page.mainFrame()).map(async f=>[f.url(),await f.content()]));
              const corpus=JSON.stringify([fields,requests,messages]);
              const values=[session.value,csrf,...secrets,...rendererCookies,...input.ownerValues].filter(v=>v&&v.length>=12);
              const leaks=values.filter(v=>[v,encodeURIComponent(v),JSON.stringify(v).slice(1,-1)].some(variant=>corpus.includes(variant))).length;
              const messageCount=messages.flat().length;
              if(leaks||!messageCount)throw Error('renderer credential or message boundary');
              Object.assign(audited,{exposed_values:leaks,viewer_messages:messageCount,
                private_delivery_cookie_observed:true,handoff_posts:delivery,k2_frame_ancestors:parentPolicies});
            }
            if(input.captureCookie){
              const cookies=await page.context().cookies(child.url());
              const renderer=cookies.filter(c=>rendererCookies.includes(c.value));
              const session=cookies.find(c=>c.name==='__Host-gul-session');
              if(renderer.length!==1||!session)throw Error('renderer or Gul cookie positive control missing');
              audited.renderer_cookie=renderer[0].name+'='+renderer[0].value;
              audited.gul_cookie=session.name+'='+session.value;
            }
            return {policy:policies,opened_origin:actual,frame_url:child.url(),shared_gul_cookie:sharedGulCookie,
              requests:requests.length,k2_frame_ancestors:parentPolicies,...audited};
        """, {"origin": origin, "path": view_path(row), "marker": marker, "renderer": RENDERER if mode == "remote" else "",
              "audit": bool(owner_values), "ownerValues": owner_values, "captureCookie": capture_cookie})
        counts = runtime.counts()
        require(counts["attempted"].get(OPEN, 0) == attempted + 1 and
                counts["acknowledged"].get(OPEN, 0) > 0, "explicit render did not produce one K2 Open")
        return result

    def render_close(self, browser):
        browser.run("close frame", """
            await page.getByRole('link',{name:'Library',exact:true}).click();
            await page.locator('iframe.library-viewer-frame').waitFor({state:'detached'});
            return true;
        """)

    def renderer_get(self, runtime, value, cookie):
        url = urlsplit(value)
        require(url.scheme == "https" and url.netloc == urlsplit(RENDERER).netloc and not url.username,
                "renderer observation did not use the exact mapped TLS origin")
        context = ssl.create_default_context(cafile=runtime.track.root / "renderer.pem")
        with closing(http.client.HTTPSConnection("127.0.0.1", 24444, context=context, timeout=5)) as conn:
            conn.request("GET", url.path + ("?" + url.query if url.query else ""), headers={
                "Host": url.netloc, "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "navigate",
                "Sec-Fetch-Dest": "iframe", "Cookie": cookie,
            })
            response = conn.getresponse()
            response.read()
            return response.status

    def remote_render(self, runtime, remote, row, k2):
        owner = json.loads(k2.credential.read_text())
        owner_values = [value for field, value in owner.items() if re.search("token|secret|credential", field, re.I)
                        and isinstance(value, str) and len(value) >= 12]
        require(owner_values, "K2 owner credential audit lacks a positive control")
        result = self.render(runtime, remote, REMOTE, row, "init02mappedmarker", "remote", owner_values)
        del result["frame_url"]
        self.frame["remote"] = result
        if self.scenarios.get("5.3", {}).get("status") == "pass":
            self.scenarios["5.3"].update({"renderer_credential_exposure_count": result["exposed_values"],
                                          "viewer_message_count": result["viewer_messages"],
                                          "shared_host_gul_cookie_observed": result["shared_gul_cookie"]})
        self.render_close(remote)
        return {"first_open_tailnet": True, "chrome_mobile": True, "physical_handset": "unverified", **result}

    def local_render(self, runtime, gul, k2, local, row):
        ledger = runtime.track.root / "origin-state/origin-state/ledger.json"
        # The preceding Tailnet Open can already have created the scratch ledger.
        require(not ledger.exists(), "Track B acquired a ledger before its first Open")
        result = self.render(runtime, local, LOCAL, row, "init02localmarker", "local")
        del result["frame_url"]
        require(ledger.exists(), "local renderer did not allocate in the scratch ledger")
        describe = k2.read("/aquarium/v1/describe")
        bound = describe["content_origin_bindings"]
        require(isinstance(bound, dict), "K2 Describe did not expose typed origin bindings")
        group = set(bound["local"])
        require(all(set(result["policy"][name]) == group for name in ("frame-src", "form-action"))
                and result["opened_origin"] in group, "local CSP differs from the K2 Describe set")
        self.render_close(local)
        sent = runtime.counts()["attempted"].get(OPEN, 0)
        output = self.native(runtime, gul, row, "render", Marker="init02localmarker")
        seen = re.search(r"INIT02 WKWebView S2 renderer origin (http://127\.0\.0\.1:\d+)", output)
        require(seen and seen[1] in group and runtime.counts()["attempted"].get(OPEN, 0) == sent + 1,
                "WKWebView frame did not correlate to the real producer Open")
        self.frame["local"] = {**result, "describe_origins": sorted(group), "wkwebview_origin": seen[1]}
        return {"chrome": True, "wkwebview": True, "describe_origin_count": len(group)}

    def principal_end(self, runtime, remote, row):
        result = self.render(runtime, remote, REMOTE, row, "init02mappedmarker", "remote", capture_cookie=True)
        url, renderer_cookie, gul_cookie = (result[key] for key in ("frame_url", "renderer_cookie", "gul_cookie"))
        positive = self.renderer_get(runtime, url, renderer_cookie)
        gul_only = self.renderer_get(runtime, url, gul_cookie)
        require(positive == 200 and gul_only in (401, 403),
                f"same-origin renderer cookie controls returned HTTP {positive} and {gul_only}")
        before = runtime.counts()["acknowledged"].get("render-principal-end", 0)
        remote.run("live logout with a verified renderer cookie", """
            const settings=await page.context().newPage();
            try {
              await settings.goto(input);
              if(!await page.locator('iframe.library-viewer-frame').count())throw Error('renderer closed before logout');
              await settings.getByRole('button',{name:'로그아웃',exact:true}).click();
              await settings.locator('#login-password').waitFor();
            } finally { await settings.close(); }
            await page.locator('iframe.library-viewer-frame').waitFor({state:'detached'});
            return true;
        """, REMOTE + "/settings")
        eventually(lambda: runtime.counts()["acknowledged"].get("render-principal-end", 0) > before,
                   "renderer did not acknowledge authenticated principal-end")
        revoked = self.renderer_get(runtime, url, renderer_cookie)
        require(revoked in (401, 403), f"retained renderer cookie returned HTTP {revoked} after logout")
        control_statuses = {"retained_before_logout": positive, "retained_after_logout": revoked, "gul_cookie_only": gul_only}
        self.frame["logout"] = {"principal_end_acknowledged": True, "retained_renderer_cookie_refused": True,
                                "same_origin_cookie_controls": control_statuses}
        self.scenarios["5.3"]["same_origin_cookie_controls"] = control_statuses
        return self.frame["logout"]

    def dolgorae_modes(self, runtime, k2, rows, binary):
        observations = {}
        for mode in ("disabled", "manual", "absent"):
            key = "S12-" + mode
            observations[mode] = self.observe(key, runtime, self.dolgorae_mode, runtime, rows, mode)
            del self.scenarios[key]
        if binary is not None:
            observations["external"] = self.observe("S12-external", runtime, self.external_mode,
                                                     runtime, k2, rows["plain"], binary)
            del self.scenarios["S12-external"]
        status = "pass" if all(row["status"] == "pass" for row in observations.values()) else "fail"
        return {"status": status, "cases": observations}

    def dolgorae_mode(self, runtime, rows, mode):
        default_socket = runtime.track.root / "dolgorae-home/run/dolgorae.sock"
        require(not default_socket.exists(), "a scratch Dolgorae socket already exists")
        with ExitStack() as stack:
            listener = None
            if mode == "disabled":
                default_socket.parent.mkdir(mode=0o700, exist_ok=True)
                listener = stack.enter_context(socket.socket(socket.AF_UNIX, socket.SOCK_STREAM))
                listener.bind(os.fspath(default_socket))
                stack.callback(default_socket.unlink)
                listener.listen()
                listener.setblocking(False)
            observed = self.observe_dolgorae_mode(runtime, rows, mode, default_socket)
            if listener is not None:
                try:
                    connection, _ = listener.accept()
                except BlockingIOError:
                    observed["default_socket_connect_attempts"] = 0
                else:
                    connection.close()
                    raise ValueError("disabled Gul connected to the default Dolgorae socket")
        return observed

    def observe_dolgorae_mode(self, runtime, rows, mode, default_socket):
        with runtime.gul(mode) as (gul, process):
            state = gul.setup()
            settings = state["effectiveHost"]
            require(settings["dolgoraeEnabled"] == (mode != "disabled") and settings["dolgoraeAutoStart"] == (mode != "manual"),
                    f"Dolgorae flags differ in {mode}")
            saved = json.loads((runtime.track.root / "gul/config.json").read_text())
            require(all(os.fsdecode(arg).split("=", 1)[0] != "--dolgorae-socket" for arg in process.args)
                    and not saved.get("dolgorae_socket"), "explicit Dolgorae socket override was present")
            require(settings.get("dolgoraeSocket") == str(default_socket) and default_socket.is_socket() == (mode == "disabled"),
                    "Gul did not resolve the expected isolated default socket or canary")
            expected = DISABLED if mode == "disabled" else "SETTINGS_HEALTH_CODE_OFFLINE"
            require(state["health"]["code"] == expected and gul.library("/documents")["items"],
                    f"provider or local Library state differs in {mode}")
            with Chrome(runtime, mode) as remote:
                remote.login(gul)
                remote.workspaces()
                remote.remote_catalog()
                if runtime.track.name == "B":
                    self.render(runtime, remote, REMOTE, rows["mapped"], "init02mappedmarker", "remote")
                    self.render_close(remote)
                    with Chrome(runtime, "local-" + mode, mobile=False) as local:
                        local.configure_local_grant(gul)
                        self.render(runtime, local, LOCAL, rows["local"], "init02localmarker", "local")
                        self.render_close(local)
        return {"health": expected, "workspace": True, "local_and_remote_library": True,
                "socket_override_omitted": True, "resolved_isolated_default_socket": True,
                "spawns": 0, "real_renders": runtime.track.name == "B"}

    def external_mode(self, runtime, k2, row, binary):
        process, pid, health = runtime.provider(binary)
        relay = runtime.start("provider")
        try:
            return self.external_dolgorae(runtime, pid, health, relay, row, k2)
        finally:
            runtime.stop(relay)
            require(runtime.track.stop(process) == 0, "owned Dolgorae did not shut down cleanly")

    def external_dolgorae(self, runtime, pid, health, relay, row, k2):
        baseline_identity = self.checked(["/bin/ps", "-p", str(pid), "-o", "lstart="]).strip()
        with runtime.gul("external") as (gul, proc):
            gul.setup()
            eventually(lambda: gul.settings()["health"].get("providerVersion") == "0.2.0",
                       "Gul did not connect to the real v2 provider")
            gul.rpc("SessionService", "ListSessions", {"workspaceId": gul.workspace})
            with Chrome(runtime, "external") as remote:
                remote.login(gul)
                remote.workspaces()
                self.availability(runtime, gul, remote, k2)
                remote.run("observe the existing remote refresh path", """
                    await page.goto(input+'/settings');
                    page.__sessionCalls=0;
                    page.on('request',r=>{if(r.url().includes('/gul.v2.SessionService/'))page.__sessionCalls++});
                    return true;
                """, REMOTE)
                self.native(runtime, gul, row, "disable")
                require(proc.poll() is None and health() == pid, "Gul or independently launched provider changed PID")
                before = control(relay, "counts")["calls"]
                for _ in range(2):
                    failure = gul.rpc("SessionService", "ListSessions", {"workspaceId": gul.workspace}, status=400)
                    require(failure.get("code") == "failed_precondition", "disabled session request returned a different failure")
                    require(gul.settings()["health"]["code"] == DISABLED, "Settings Get did not reflect disablement")
                    require(gul.rpc("SettingsService", "RetryProvider")["code"] == DISABLED, "RetryProvider did not report disabled")
                    require(not gul.rpc("SettingsService", "ListProfiles").get("profiles"), "disabled profiles were returned")
                require(gul.rpc("SettingsService", "CompleteSetup",
                                {"expectedRevision": gul.settings()["revision"]})["health"]["code"] == DISABLED,
                        "CompleteSetup did not report disabled")
                remote.run("existing mobile observes disabled, Workspace remains usable", """
                    await page.getByText('Dolgorae가 비활성화되어 있습니다.',{exact:true}).waitFor();
                    return true;
                """)
                remote.workspaces()
                remote.remote_catalog()
                require(remote.run("zero passive session calls", "return page.__sessionCalls;") == 0,
                        "disabled remote performed session RPCs")
                require(control(relay, "counts")["calls"] == before, "disabled mode called the provider")
        require(health() == pid and self.checked(["/bin/ps", "-p", str(pid), "-o", "lstart="]).strip() == baseline_identity,
                "owned external provider did not survive Gul exit")
        return {"live_mac_disable": True, "survived_gul_exit": True, "post_disable_provider_calls": 0,
                "passive_mobile_session_calls": 0}

    def availability(self, runtime, gul, remote, k2):
        def remaining(surface):
            gul.settings()
            gul.rpc("SessionService", "ListSessions", {"workspaceId": gul.workspace})
            remote.workspaces()
            expected = 409 if surface == "incompatible" else (502, 503)
            status = gul.rpc("Library", "Console", {"method": "GET", "path": "/api/v1/documents"}, status=expected)
            require(surface in json.dumps(status).lower(), f"Library did not distinguish {surface}")

        runtime.withdraw()
        k2.stop()
        try:
            remaining("unavailable")
        finally:
            k2.launch()
            runtime.start_proxy()
        self.register_pin(runtime, gul, "sha256:" + "b" * 64)
        try:
            remaining("incompatible")
        finally:
            self.register_pin(runtime, gul, "sha256:" + PINS["schema"])
        remote.remote_catalog()
        if self.scenarios["5.4"]["status"] == "pass":
            self.scenarios["5.4"].update({"unavailable": True, "incompatible": True, "library_recovered": True,
                                          "dolgorae_and_settings_usable": True})
