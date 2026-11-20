"""Accountless Responses/MCP transport for the actual pinned native app-server."""
import gzip
import hashlib
import http.server
import io
import json
import os
import pathlib
import subprocess
import threading

import live

LIMIT=1<<20
# This shared directory can contain many preexisting files; the bound limits
# metadata memory, not ownership or permission to remove any entry.
MAX_PLATFORM_TEMP_ENTRIES=65536

def read_json(handler):
    length=int(handler.headers.get("Content-Length","0"))
    if length<1 or length>LIMIT or handler.headers.get("Authorization"):
        raise ValueError("bounded accountless request required")
    body=handler.rfile.read(length)
    encoding=handler.headers.get("Content-Encoding","identity")
    if encoding=="gzip":
        with gzip.GzipFile(fileobj=io.BytesIO(body)) as compressed:
            body=compressed.read(LIMIT+1)
    elif encoding!="identity":
        raise ValueError("unsupported request encoding")
    if len(body)>LIMIT:
        raise ValueError("decoded request exceeds byte bound")
    return json.loads(body)

def event(kind,value):
    return ("event: "+kind+"\ndata: "+json.dumps(value,separators=(",",":"))+"\n\n").encode()

class Transport:
    def __init__(self,request):
        self.request=request
        self.lock=threading.Lock()
        self.calls=0
        self.pending={}
        self.decisions=0
        self.failures=[]
        self.servers=[]

    def respond(self,handler,status,body,content_type="application/json"):
        handler.send_response(status)
        handler.send_header("Content-Type",content_type)
        handler.send_header("Content-Length",str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        handler.wfile.flush()

    def frames(self,handler,identifier,item):
        frames=[
            {"type":"response.created","response":{"id":identifier}},
            {"type":"response.output_item.done","item":item},
            {"type":"response.completed","response":{"id":identifier,"usage":{"input_tokens":0,"input_tokens_details":None,"output_tokens":0,"output_tokens_details":None,"total_tokens":0}}},
        ]
        self.respond(handler,200,b"".join(event(frame["type"],frame) for frame in frames),"text/event-stream")

    def _reserve_response(self,body):
        with self.lock:
            self.calls+=1
            return self.calls

    def responses(self,handler,body):
        inputs=body.get("input",[])
        user=[item for item in inputs if isinstance(item,dict) and item.get("role")=="user"]
        text=json.dumps(user[-1] if user else inputs,ensure_ascii=False)
        token=hashlib.sha256(text.encode()).hexdigest()[:16]
        call_id="gate-b-"+token
        answered=any(isinstance(item,dict) and item.get("call_id")==call_id and item.get("type") in {"custom_tool_call_output","function_call_output"} for item in inputs)
        if "GUL_GATE_B_PERMISSION" in text:
            arguments={"permissions":{"file_system":{"read":[self.request["workspace"]]}},"reason":"Bounded isolated native gate permission"}
            code="text(await tools.request_permissions("+json.dumps(arguments,separators=(",",":"))+"));"
        elif "GUL_GATE_B_SECRET" in text:
            code="text(await tools.mcp__fixture__ask({}));"
        elif "GUL_GATE_B_WRITE" in text:
            # The only generated shell fragment uses a closed hex token.
            command="printf '%s' 'write-once' >> gate-b-once-"+token+".txt"
            code="text(await tools.exec_command("+json.dumps({"cmd":command,"shell":"/bin/sh","login":False,"yield_time_ms":1000},separators=(",",":"))+"));"
        else:
            code=None
        ordinal=self._reserve_response(body)
        if code and not answered:
            item={"type":"custom_tool_call","call_id":call_id,"name":"exec","namespace":"functions","input":code}
        else:
            item={"type":"message","role":"assistant","id":"gate-b-final-"+str(ordinal),"content":[{"type":"output_text","text":"GUL_GATE_B_FINAL "+token}]}
        self.frames(handler,"gate-b-response-"+str(ordinal),item)

    def mcp(self,handler,body):
        if "method" not in body:
            identifier=body.get("id")
            with self.lock:
                pending=self.pending.get(identifier)
                if pending:
                    self.decisions+=1
                    pending.set()
            self.respond(handler,202,b"")
            return
        method=body["method"]
        identifier=body.get("id")
        if method.startswith("notifications/"):
            self.respond(handler,202,b"")
            return
        if method=="initialize":
            result={"protocolVersion":body["params"]["protocolVersion"],"capabilities":{"tools":{}},"serverInfo":{"name":"Gul native fixture","version":"1"}}
        elif method=="tools/list":
            result={"tools":[{"name":"ask","description":"Request bounded fixture input","inputSchema":{"type":"object","properties":{}}}]}
        elif method=="tools/call":
            if body.get("params",{}).get("name")!="ask":
                raise ValueError("unadvertised MCP tool")
            signal=threading.Event()
            with self.lock:
                elicitation=7901+self.decisions
                self.pending[elicitation]=signal
            handler.send_response(200)
            handler.send_header("Content-Type","text/event-stream")
            handler.send_header("Connection","close")
            handler.end_headers()
            handler.wfile.write(event("message",{"jsonrpc":"2.0","id":elicitation,"method":"elicitation/create","params":{"message":"Enter bounded protected fixture input","requestedSchema":{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}}}))
            handler.wfile.flush()
            if not signal.wait(120):
                raise ValueError("native MCP decision exceeded its 120s operation bound")
            # Do not retain or reflect a protected response value.
            handler.wfile.write(event("message",{"jsonrpc":"2.0","id":identifier,"result":{"content":[{"type":"text","text":"Input decision received."}]}}))
            handler.wfile.flush()
            with self.lock:
                self.pending.pop(elicitation,None)
            return
        else:
            raise ValueError("unadvertised MCP method")
        self.respond(handler,200,json.dumps({"jsonrpc":"2.0","id":identifier,"result":result}).encode())

    def start(self):
        owner=self
        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self,*_args):
                pass
            def do_GET(self):
                if self.path=="/v1/models":
                    owner.respond(self,200,json.dumps({"data":[{"id":"gpt-5.6-luna","object":"model","owned_by":"bounded-loopback"}]}).encode())
                else:
                    owner.respond(self,404,b"{}")
            def do_POST(self):
                try:
                    value=read_json(self)
                    if self.server.kind=="responses" and self.path=="/v1/responses":
                        owner.responses(self,value)
                    elif self.server.kind=="mcp" and self.path=="/mcp":
                        owner.mcp(self,value)
                    else:
                        raise ValueError("unadvertised loopback route")
                except Exception as error:
                    with owner.lock:
                        owner.failures.append(type(error).__name__)
                    try:
                        owner.respond(self,400,b'{"error":"bounded fixture protocol failure"}')
                    except OSError:
                        pass
        for kind in ("responses","mcp"):
            server=http.server.ThreadingHTTPServer(("127.0.0.1",self.request["ports"][kind]),Handler)
            server.kind=kind
            server.daemon_threads=True
            thread=threading.Thread(target=server.serve_forever,daemon=True)
            thread.start()
            self.servers.append((server,thread))
    def stop(self):
        with self.lock:
            for signal in self.pending.values():
                signal.set()
        for server,thread in self.servers:
            server.shutdown()
            server.server_close()
            thread.join()

def remaining_processes(request,process_table,uid,pid,baseline_identity=None):
    home=pathlib.Path(request["home"])
    roots=[image["path"] for image in request["images"].values()]+[str(home/".dolgorae"),str(home/"Library/Caches/Gul/runtime"),request["data"],request["codex_home"],request["observer_codex_home"],request["workspace"]]
    owned=[]
    for line in process_table.splitlines():
        fields=line.strip().split(None,7)
        if len(fields)==8 and fields[0]==str(uid) and fields[1]!=str(pid) and (baseline_identity or {}).get(int(fields[1]))!=" ".join(fields[2:7]) and any(root in fields[7] for root in roots):
            owned.append(int(fields[1]))
    return owned

def platform_temporary_inventory(request):
    root=pathlib.Path(request["account_environment"]["TMPDIR"])
    rows={}
    for path in root.iterdir():
        if len(rows)>=MAX_PLATFORM_TEMP_ENTRIES:
            raise ValueError("platform temporary inventory exceeds its metadata bound")
        try:
            mode=path.lstat()
        except FileNotFoundError:
            continue
        rows[path.name]=[mode.st_ino,mode.st_uid]
    return rows

def start_creation_profile(request, packet):
    if request.get("development_candidate") not in live.RELEASE_CANDIDATES:
        return None
    key = request.get("primary_profile_server_key")
    if not key or packet.get("primary_profile_server_key") != key:
        raise ValueError("prepared Primary successor key differs from sealed packet")
    args = ["profile", "server", "start", live.PROFILE, "--confirm-server-key", key]
    step = subprocess.run([request["images"]["h3"]["path"], *args],
                          env=packet["environment"], cwd=request["workspace"],
                          capture_output=True, timeout=120)
    envelope = json.loads(step.stdout)
    receipt = {"argv": args, "exit_code": step.returncode, "public_envelope": envelope}
    capture = pathlib.Path(request["home"]) / "gate-b-primary-preparation.json"
    with os.fdopen(os.open(capture, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600), "wb") as out:
        out.write(live.canonical(receipt))
    if step.returncode or not envelope.get("ok") or envelope.get("data", {}).get("state", {}).get("snapshot", {}).get("server_key") != key:
        raise ValueError("exact prepared Primary successor start refused")
    return receipt

def policy_bootstrap_commands(request,packet):
    commands=[
        ["profile","server","start",live.OBSERVER_PROFILE,"--confirm-server-key",request["qualified_profile_server_key"]],
        ["specialist","policy","validate","--workspace",request["workspace"],"--file",request["policy_file"]],
    ]
    if not packet.get("functional_case"):
        commands.append(["specialist","policy","add",live.PROFILE,"--workspace",request["workspace"],"--file",request["policy_file"]])
    commands.append(["specialist","policy","show",live.PROFILE,"--workspace",request["workspace"]])
    return commands

def verify_functional_policy_capture(packet,bootstrap):
    if not packet.get("functional_case"):
        return
    expected=packet["functional_policy_snapshot_digest"]
    for step in bootstrap[1:]:
        capture=step["public_envelope"]["data"]
        if (capture.get("policy",{}).get("policy_name")!=live.PROFILE
                or "sha256:"+str(capture.get("snapshot_sha256"))!=expected):
            raise ValueError("prepared functional Policy capture changed before execution")

def run_native(request,packet, *, transport_factory=None, driver_args=()):
    home=pathlib.Path(request["home"])
    baseline=subprocess.run(["/bin/ps","-ww","-axo","uid=,pid=,lstart=,command="],capture_output=True,check=True,text=True).stdout
    baseline_identity={int(fields[1]):" ".join(fields[2:7]) for line in baseline.splitlines() if len(fields:=line.strip().split(None,7))==8 and fields[0]==str(os.getuid())}
    approved_request=home/"gate-b-approved-request.json"
    temporary_before=platform_temporary_inventory(request)
    if driver_args:
        recovery = (tuple(driver_args)==("-release-recovery",)
                    and packet.get("schema")=="gul.native-release-recovery-effect-packet/v1"
                    and packet.get("functional_case")=="release-recovery"
                    and request.get("schema")=="gul.native-release-recovery-request/v1"
                    and request.get("cases")==["release-recovery"])
        if not recovery and (tuple(driver_args)!=("-functional",) or packet.get("functional_case")!=live.functional_case(request)):
            raise ValueError("functional driver arguments must match the approved case")
    transport=Transport(request) if transport_factory is None else transport_factory(request,packet,baseline_identity)
    result=None
    cleanup_errors=[]
    primary_cleanup=None
    execution_error=None
    cleanup_authorized=True
    collaboration_observer_binding=None
    try:
        descriptor=os.open(approved_request,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
        with os.fdopen(descriptor,"wb") as output:
            output.write(live.canonical(request))
        for name,home_key in ((live.PROFILE,"codex_home"),(live.OBSERVER_PROFILE,"observer_codex_home")):
            shown=subprocess.run([request["images"]["h3"]["path"],"profile","show",name],env=packet["environment"],cwd=request["workspace"],capture_output=True,timeout=30)
            profile=json.loads(shown.stdout).get("data",{}) if shown.returncode==0 else {}
            if profile.get("argv")!=[request["images"]["codex"]["path"]] or profile.get("codex_home")!=request[home_key] or profile.get("environment")!={"PATH":"/usr/bin:/bin:/usr/sbin:/sbin","LANG":"C","LC_ALL":"C"} or profile.get("native_subagents")!="enabled":
                raise ValueError("ordinary read-only Profile capture differs from the approved pinned runtime")
        transport.start()
        # Markdown Policy compilation observes a running Profile; start it only
        # inside this approved execution, never during no-process preflight.
        bootstrap=[]
        for args in policy_bootstrap_commands(request,packet):
            step=subprocess.run([request["images"]["h3"]["path"]]+args,env=packet["environment"],cwd=request["workspace"],capture_output=True,timeout=60)
            envelope=json.loads(step.stdout)
            bootstrap.append({"argv":args,"exit_code":step.returncode,"public_envelope":envelope})
            capture=home/"gate-b-policy-bootstrap.json"
            descriptor=os.open(capture,os.O_WRONLY|os.O_CREAT|os.O_TRUNC|os.O_NOFOLLOW,0o600)
            with os.fdopen(descriptor,"wb") as output:
                output.write(live.canonical(bootstrap))
            if step.returncode or not envelope.get("ok"):
                raise ValueError("approved native Profile/Policy bootstrap failed: "+str(envelope.get("error",{}).get("code","invalid_output")))
        verify_functional_policy_capture(packet,bootstrap)
        policy=bootstrap[-1]["public_envelope"]["data"]
        capture=home/"gate-b-policy-capture.json"
        descriptor=os.open(capture,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
        with os.fdopen(descriptor,"wb") as output:
            output.write(live.canonical(policy))
        start_creation_profile(request,packet)
        environment={**packet["environment"],"GUL_NATIVE_APPROVED_REQUEST":str(approved_request),"GUL_NATIVE_APPROVED_PACKET":packet["approval_sha256"],"GUL_NATIVE_APPROVED_REQUEST_SHA256":packet["request_sha256"]}
        # Driver operations use generated public Gul clients; no Machine CLI
        # operation substitutes for create, send, answer, result or close.
        result=subprocess.run([request["images"]["driver"]["path"],*driver_args],env=environment,cwd=request["workspace"],capture_output=True)
    except Exception as error:
        execution_error=type(error).__name__+": "+str(error)
    finally:
        try:
            transport.stop()
        except Exception as error:
            cleanup_errors.append("loopback settlement: "+type(error).__name__)
        # This is infrastructure cleanup for this explicitly named private
        # observer Profile, after consented public session close. This does not
        # retire the Primary successor server; any survivor fails the census.
        try:
            if packet.get("functional_case")==live.COLLABORATION_CASE:
                cleanup_authorized=False
                import cleanup
                from group_cleanup import observer_identity
                inventory=cleanup.public(request,packet["environment"],["run","list","--workspace",request["workspace"]])
                cleanup.primary_runs(request,packet,inventory["data"]["items"])
                census=cleanup.public(request,packet["environment"],["runtime","orphan","inspect"])
                collaboration_observer_binding=observer_identity(request,census,baseline_identity)
                cleanup_authorized=True
            status=subprocess.run([request["images"]["h3"]["path"],"profile","server","status",live.OBSERVER_PROFILE],env=packet["environment"],cwd=request["workspace"],capture_output=True,timeout=30)
            if status.returncode:
                raise RuntimeError("private Profile status failed")
            server_key=request["qualified_profile_server_key"]
            if server_key:
                stopped=subprocess.run([request["images"]["h3"]["path"],"profile","server","stop",live.OBSERVER_PROFILE,"--operator-file",request["operator_file"],"--confirm-server-key",server_key],env=packet["environment"],cwd=request["workspace"],capture_output=True,timeout=120)
                if stopped.returncode:
                    cleanup_errors.append("private native Profile server stop failed")
                if packet.get("functional_case")==live.COLLABORATION_CASE:
                    envelope=json.loads(stopped.stdout)
                    if (stopped.returncode or envelope.get("ok") is not True
                            or envelope.get("data",{}).get("server_key")!=server_key
                            or envelope.get("data",{}).get("stopped") is not True):
                        raise ValueError("exact ordinary C1 observer Stop was not confirmed")
                    from browser_live import publish
                    publish(home/"collaboration-observer-stop.json",{"binding":collaboration_observer_binding,"public_stop":envelope})
        except Exception as error:
            cleanup_errors.append("private Profile stop: "+type(error).__name__)
        # Gul Session Close remains a product assertion. The separate idle
        # test Profile is deliberately terminated as owned fixture infrastructure.
        try:
            if not cleanup_authorized:
                raise ValueError("unresolved C1 outcomes/ownership; preserve fixture custody")
            from cleanup import stop_primary_fixture
            primary_cleanup=stop_primary_fixture(request,packet,baseline_identity,direct_drainer=request.get("development_candidate") in live.RELEASE_CANDIDATES)
        except Exception as error:
            cleanup_errors.append("Primary fixture termination: "+type(error).__name__+": "+str(error))
    # Keep public driver evidence outside Gul's scanned data root.
    evidence=home/"gate-b-evidence"
    evidence.mkdir(mode=0o700,exist_ok=False)
    for name,body in (("driver.stdout",result.stdout if result else b""),("driver.stderr",result.stderr if result else b"")):
        descriptor=os.open(evidence/name,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
        with os.fdopen(descriptor,"wb") as output:
            output.write(body)
    temporary_after=platform_temporary_inventory(request)
    additions={name:identity for name,identity in temporary_after.items() if temporary_before.get(name)!=identity}
    descriptor=os.open(evidence/"platform-temporary-additions.json",os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
    with os.fdopen(descriptor,"wb") as output:
        output.write(live.canonical({"entries":additions,"ownership":"unattributed; never deleted by filename","scope":"direct-child metadata only; not a whole-filesystem write trace"}))
    # Shared platform-temp additions are observations, not ownership proof.
    # Preserve them for inspection without deleting another job\'s files or
    # misclassifying unrelated activity as failed cleanup of this run.
    process_table=subprocess.run(["/bin/ps","-ww","-axo","uid=,pid=,lstart=,command="],capture_output=True,check=True,text=True).stdout
    owned=remaining_processes(request,process_table,os.getuid(),os.getpid(),baseline_identity)
    report={"schema":"gul.native-gate-b-result/v1","approval_sha256":packet["approval_sha256"],"driver_exit":result.returncode if result else None,"responses_requests":transport.calls,"mcp_decisions":transport.decisions,"protocol_failures":transport.failures,"physical_owned_processes_remaining":owned,"preexisting_pid_start_baseline_count":len(baseline_identity),"unattributed_platform_temporary_additions":len(additions),"cleanup_errors":cleanup_errors,"primary_fixture_cleanup":{key:primary_cleanup[key] for key in ("kind","normal_Profile_stop","signals","physical_absence","profile_server_key","public_runs_closed","absence_samples") if key in primary_cleanup} if primary_cleanup else None,"primary_fixture_cleanup_receipt":{"path":str(home/"gate-b-primary-fixture-stop.json"),"sha256":live.digest(home/"gate-b-primary-fixture-stop.json")} if (home/"gate-b-primary-fixture-stop.json").is_file() else None,"execution_error":execution_error,"evidence":str(evidence),"evidence_class":"actual Gul executable identified by sealed packet and build receipt / exact selected provider and Codex / scripted loopback","native_pass":bool(result and result.returncode==0 and not transport.failures and not owned and not cleanup_errors and not execution_error)}
    if packet.get("functional_case")==live.COLLABORATION_CASE:
        report["collaboration_observer_binding"]=collaboration_observer_binding
    if packet.get("functional_case")==live.DIAGNOSTICS_CASE:
        if transport.calls or transport.decisions:
            transport.failures.append("read-only diagnostics unexpectedly requested model or MCP work")
            report["native_pass"]=False
        report["evidence_class"]="actual Gul executable identified by sealed packet / fixed H3 authenticated diagnostics; private Codex Profile bootstrap only, no Turn qualification"
    if packet.get("functional_case"):
        report.update(schema="gul.native-functional-result/v1",functional_case=packet["functional_case"],full_m2_pass=False,full_task_pass=False)
    if packet.get("functional_case")=="release-recovery":
        proof=home/"release-recovery-proof.json"
        report["source_schema_version"]=request["recovery"]["source_version"]
        report["recovery_proof"]={"path":str(proof),"sha256":live.digest(proof)} if proof.is_file() else None
        if transport.calls!=2 or transport.decisions or not proof.is_file():
            report["native_pass"]=False
    print(json.dumps(report),flush=True)
    if not report["native_pass"]:
        raise RuntimeError("actual native gate or owned cleanup did not pass; retain original evidence")
