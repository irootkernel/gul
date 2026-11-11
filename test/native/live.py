#!/usr/bin/env python3
"""Bounded, opt-in actual-Gul/native gate. Preflight never starts a process."""
import hashlib
import json
import os
import pathlib
import pwd
import stat
import subprocess
import sys

SCHEMA="gul.native-gate-b-request/v4"
H3_COMMIT="d40303b4df3a95acf3ba2758e54a46d6d2838e40"
H3_SHA="e676dabc8b6ea2703cdf21003bddf572a5d18be48d53a923525df0bd3b1ead1d"
CODEX_SHA="d8990e3ee7acfbc26f91265b12a1a83f0fee40d0e0f8f1f40a37d4ec21f499cf"
COMPANION_SHA="416721e33af8822041dc650793512b3e58d43e0be4f3a5c6187eb4dfaad3148a"
CASES=["create-first-write","typed-decision","protected-input","final-next","refusal-lookup-retry","consented-close","gateway-restart","event-reconnect"]
FIELDS={"schema","run_root","account_environment","operator_file","home","tmpdir","workspace","data","codex_home","observer_codex_home","provisioning_file","policy_file","qualified_profile_server_key","images","ports","gul_revision","h3_commit","cases"}
IMAGE_FIELDS={"gul","h3","codex","companion","driver"}
PROFILE="gul-native-gate-b"
OBSERVER_PROFILE="gul-native-observer"

def native_policy():
    return {"schema_version":3,"policy_name":PROFILE,"revision":1,
        "approval_policy":"user_approval_required","max_active_specialists":1,
        "roles":[{"role_ref":"observer","role_source":{"name":"general"},
            "display_name":"Native observer","description":"Disabled read-only observer for the isolated native gate.",
            "agent_configuration":{"schema_version":3,"selected_profile":OBSERVER_PROFILE,
                "model":"gpt-5.6-luna","default_effort":"low","purpose":"review",
                "purpose_label":None,"required_capabilities":[],"execution_lane":"dedicated",
                "required_assurance":"best_effort_personal_alpha","native_subagent_policy":"enabled"},
            "max_active_instances":1,"reuse_policy":"never","allowed_access":["read_only"],
            "activation_policy":"never","primary_may_request":False,
            "collaboration_source":False,"collaboration_target":False,
            "auto_approve_when_fully_delegated":False}]}

def canonical(value):
    return json.dumps(value,sort_keys=True,separators=(",",":"),ensure_ascii=False).encode()

def digest(path):
    h=hashlib.sha256()
    with open(path,"rb") as source:
        for block in iter(lambda:source.read(1<<20),b""):
            h.update(block)
    return h.hexdigest()

def checked_json(path):
    def unique(pairs):
        out={}
        for key,value in pairs:
            if key in out:
                raise ValueError("duplicate JSON field")
            out[key]=value
        return out
    raw=pathlib.Path(path).read_bytes()
    if len(raw)>1<<20:
        raise ValueError("request exceeds byte bound")
    return json.loads(raw,object_pairs_hook=unique)

def private(path,directory=True):
    original=path
    path=pathlib.Path(path)
    if str(path)!=original or not path.is_absolute() or str(path)!=str(path.resolve(strict=True)):
        raise ValueError("physical absolute path required")
    mode=path.lstat()
    if stat.S_ISLNK(mode.st_mode) or mode.st_uid!=os.getuid():
        raise ValueError("root owner or alias refused")
    if directory and (not stat.S_ISDIR(mode.st_mode) or stat.S_IMODE(mode.st_mode)!=0o700):
        raise ValueError("private 0700 directory required")
    if not directory and (not stat.S_ISREG(mode.st_mode) or stat.S_IMODE(mode.st_mode)!=0o600):
        raise ValueError("private 0600 input required")
    return path

def forbidden_environment(environment):
    return sorted(key for key in environment if key.upper().endswith("_PROXY") or key.upper().startswith("DYLD_") or key.upper() in {"OPENAI_API_KEY","ANTHROPIC_API_KEY","CODEX_API_KEY","OPENAI_BASE_URL","ANTHROPIC_BASE_URL","BASH_ENV","ENV","ZDOTDIR"})

def isolated_roots(request):
    root=private(request["run_root"])
    if root.parent!=pathlib.Path("/private/tmp"):
        raise ValueError("fresh per-run root must be directly under physical /private/tmp")
    roots={key:private(request[key]) for key in ("home","tmpdir","workspace","data","codex_home","observer_codex_home")}
    for path in roots.values():
        if path==root or not path.is_relative_to(root):
            raise ValueError("every mutable root must be a private run-root descendant")
        parent=path.parent
        while parent!=root:
            private(str(parent))
            parent=parent.parent
    values=list(roots.values())
    if any(a.is_relative_to(b) or b.is_relative_to(a) for i,a in enumerate(values) for b in values[i+1:]):
        raise ValueError("mutable roots must not overlap")
    return root,roots

def native_configuration_files(roots):
    primary=private(str(roots["codex_home"]/"config.toml"),False)
    observer=private(str(roots["observer_codex_home"]/"config.toml"),False)
    if observer.read_bytes()!=primary.read_bytes():
        raise ValueError("Primary and observer require identical closed accountless configuration")
    if (roots["observer_codex_home"]/"auth.json").exists():
        raise ValueError("observer account credentials are refused")
    return primary,observer

def preflight(request):
    if not isinstance(request,dict) or set(request)!=FIELDS or request["schema"]!=SCHEMA:
        raise ValueError("closed native request schema required")
    if sys.platform!="darwin" or os.getuid()<501:
        raise ValueError("ordinary macOS user account required")
    account=pwd.getpwuid(os.getuid())
    account_environment={"HOME":account.pw_dir,"USER":account.pw_name,"LOGNAME":account.pw_name,"SHELL":account.pw_shell,"TMPDIR":os.confstr(65537)}
    if request["account_environment"]!=account_environment:
        raise ValueError("declared native account environment differs from OS account")
    private(str(pathlib.Path(account_environment["TMPDIR"]).resolve(strict=True)))
    root,roots=isolated_roots(request)
    home=roots["home"]
    if root.is_relative_to(pathlib.Path(account_environment["HOME"]).resolve(strict=True)):
        raise ValueError("per-run root must not overlap the actual account HOME")
    operator=private(request["operator_file"],False)
    if operator.parent!=root:
        raise ValueError("private cleanup Operator carrier must belong to this run")
    if any((home/name).exists() for name in (".gul-disposable-runner.json","gate-b-evidence","gate-b-driver-events.jsonl","gate-b-gul-process.log","gate-b-approved-request.json")):
        raise ValueError("prior native run evidence must remain untouched; use a fresh prepared runner home")
    if any(roots["data"].iterdir()):
        raise ValueError("native Gul data root must be empty before this first run")
    if len(set(roots.values()))!=6:
        raise ValueError("isolated roots must be distinct")
    if not isinstance(request["gul_revision"],str) or len(request["gul_revision"])!=40 or any(c not in "0123456789abcdef" for c in request["gul_revision"]):
        raise ValueError("declared full Gul source revision required")
    if request["h3_commit"]!=H3_COMMIT or request["cases"]!=CASES:
        raise ValueError("fixed H3 and every Gate B subcase are required")
    if not isinstance(request["images"],dict) or set(request["images"])!=IMAGE_FIELDS:
        raise ValueError("exact image inventory required")
    for name,image in request["images"].items():
        if set(image)!={"path","sha256"} or len(image["sha256"])!=64:
            raise ValueError("closed image identity required")
        path=pathlib.Path(image["path"])
        if str(path)!=image["path"] or not path.is_absolute() or str(path)!=str(path.resolve(strict=True)) or not path.is_file():
            raise ValueError("image aliases and non-files refused")
        mode=path.lstat()
        if mode.st_uid!=os.getuid() or mode.st_mode&0o022 or not mode.st_mode&0o100 or not path.is_relative_to(pathlib.Path("/private/tmp")):
            raise ValueError("owned pinned executable under physical /private/tmp required")
        parent=path.parent
        while parent!=pathlib.Path("/private/tmp"):
            mode=parent.lstat()
            if mode.st_uid!=os.getuid() or mode.st_mode&0o022 or not stat.S_ISDIR(mode.st_mode):
                raise ValueError("unsafe borrowed image parent")
            parent=parent.parent
        if digest(path)!=image["sha256"]:
            raise ValueError("image digest differs")
    for name,expected in (("h3",H3_SHA),("codex",CODEX_SHA),("companion",COMPANION_SHA)):
        if request["images"][name]["sha256"]!=expected:
            raise ValueError("fixed native runtime identity differs")
    qualified_key=request["qualified_profile_server_key"]
    if not isinstance(qualified_key,str) or len(qualified_key)!=64 or any(c not in "0123456789abcdef" for c in qualified_key):
        raise ValueError("exact qualified Profile server key required")
    policy=private(request["policy_file"],False)
    if policy.parent!=root or checked_json(policy)!=native_policy():
        raise ValueError("closed bounded native Specialist Policy source required")
    provision=private(request["provisioning_file"],False)
    if provision.parent!=root:
        raise ValueError("bootstrap provisioning source belongs outside Gul persistence")
    if set(request["ports"])!={"gul","responses","mcp"} or any(type(p)is not int or p<1024 or p>65535 for p in request["ports"].values()) or len(set(request["ports"].values()))!=3 or request["ports"]["gul"]==17423:
        raise ValueError("three distinct non-production numeric loopback ports required")
    forbidden=forbidden_environment(os.environ)
    if forbidden:
        raise ValueError("inherited auth/proxy/instrumentation inputs refused: "+",".join(sorted(forbidden)))
    if sys.version_info<(3,11):
        raise ValueError("the opt-in native harness requires an existing Python 3.11 or newer; no installation is performed")
    import tomllib
    configuration_file,observer_configuration_file=native_configuration_files(roots)
    configuration=tomllib.loads(configuration_file.read_text())
    provider=configuration.get("model_providers",{}).get("gul_native_fixture",{})
    if set(configuration)!={"model","model_reasoning_effort","model_provider","cli_auth_credentials_store","model_providers","mcp_servers","features"} or set(configuration["model_providers"])!={"gul_native_fixture"} or set(configuration["mcp_servers"])!={"fixture"} or set(provider)!={"name","base_url","wire_api","requires_openai_auth","supports_websockets","request_max_retries","stream_max_retries"} or set(configuration["mcp_servers"]["fixture"])!={"url","default_tools_approval_mode"} or configuration["features"]!={"plugins":False,"shell_snapshot":False,"request_permissions_tool":True,"tool_search_always_defer_mcp_tools":False}:
        raise ValueError("additional native configuration, MCP servers and provider fields are refused")
    if configuration["model_reasoning_effort"]!="low" or configuration["cli_auth_credentials_store"]!="file" or provider["wire_api"]!="responses" or configuration["mcp_servers"]["fixture"]["default_tools_approval_mode"]!="approve" or any(type(provider[key]) is not int for key in ("request_max_retries","stream_max_retries")):
        raise ValueError("fixed native model, auth storage and transport options required")
    if configuration.get("model_provider")!="gul_native_fixture" or configuration.get("model")!="gpt-5.6-luna" or provider.get("base_url")!="http://127.0.0.1:{}/v1".format(request["ports"]["responses"]) or provider.get("requires_openai_auth") is not False or provider.get("supports_websockets") is not False or provider.get("request_max_retries")!=0 or provider.get("stream_max_retries")!=0:
        raise ValueError("closed accountless numeric-loopback native provider configuration required")
    if configuration.get("mcp_servers",{}).get("fixture",{}).get("url")!="http://127.0.0.1:{}/mcp".format(request["ports"]["mcp"]) or (roots["codex_home"]/"auth.json").exists() or (home/".codex/auth.json").exists():
        raise ValueError("private accountless MCP fixture and absent account credentials required")
    environment={"HOME":str(home),"USER":account.pw_name,"LOGNAME":account.pw_name,"SHELL":account.pw_shell,"TMPDIR":str(roots["tmpdir"]),"CODEX_HOME":str(roots["codex_home"]),"DOLGORAE_HOME":str(home/".dolgorae"),"PATH":"/usr/bin:/bin:/usr/sbin:/sbin","LANG":"C","LC_ALL":"C"}
    argv=[request["images"]["gul"]["path"],"serve","--data-directory",str(roots["data"]),"--port",str(request["ports"]["gul"]),"--workspace-root",str(roots["workspace"]),"--dolgorae-executable",request["images"]["h3"]["path"],"--development-provider-candidate","dolgorae-epic021-h3","--provider-home",str(home),"--policy",PROFILE]
    source_root=pathlib.Path(__file__).resolve().parents[2]
    pin=checked_json(source_root/"contract/h1/pin.json")
    if pin.get("source_commit")!="0927cbf87b0a3ba37c8509016c99f14c3f9f3c29" or pin.get("lock_sha256")!="5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a" or digest(source_root/"contract/h1/source"/pin["lock_path"])!=pin["lock_sha256"]:
        raise ValueError("adopted H1 source/lock differs from fixed H3 handoff")
    sources=sorted(path for path in (source_root/"test/native").rglob("*") if path.is_file() and path.suffix in {".py",".go",".md",".json"} and not any(part.startswith(".") for part in path.relative_to(source_root/"test/native").parts))
    harness={str(path.relative_to(source_root)):digest(path) for path in sources}
    packet={"schema":"gul.native-effect-packet/v1","request_sha256":hashlib.sha256(canonical(request)).hexdigest(),"images":request["images"],"gul_revision":request["gul_revision"],"h3_commit":H3_COMMIT,"provisioning_sha256":digest(provision),"policy_sha256":digest(policy),"policy_name":PROFILE,"primary_profile":PROFILE,"observer_profile":OBSERVER_PROFILE,"observer_codex_home":str(roots["observer_codex_home"]),"observer_configuration_sha256":digest(observer_configuration_file),"qualified_profile_server_key":qualified_key,"configuration_sha256":digest(roots["codex_home"]/"config.toml"),"operator_carrier_sha256":digest(operator),"run_root":str(root),"native_account_environment":account_environment,"write_command":{"template":"printf '%s' 'write-once' >> gate-b-once-<16 lowercase hex>.txt","shell":"/bin/sh","login":False,"sandbox_override":False},"contract_pin":pin,"descriptor_sha256":"89610f4d3434bed95626ee7d495e0c3a8712f7354d3e385598e121a485e0e8f8","harness_sources":harness,"gul_revision_basis":"declared build source; exact image SHA256 is verified","driver_runtime":{"python":sys.version,"system":os.uname().sysname,"release":os.uname().release,"machine":os.uname().machine},"argv":argv,"environment":environment,"ports":request["ports"],"cases":CASES,
        "gul_build_variant":"native_gate_b: induced pre-forward transport loss; normal and release images are inert",
        "replay_fault":{"method":"RunService.SubmitTurn","message_sha256":hashlib.sha256(b"GUL_GATE_B_WRITE replay").hexdigest(),"provider_proof":"actual H3 complete original-key Absent and retained namespace fence","spec":"HOME/gate-b-presend-fault.json","receipt":"HOME/gate-b-presend-receipt.json","lookup_evidence":"HOME/gate-b-presend-lookups.jsonl"},
        "effects":["Retain exact approved request bytes at HOME/gate-b-approved-request.json with mode 0600","Private named bounded Specialist Policy, distinct observer Profile/CODEX_HOME and explicit Orchestrated Session launch intent","Private Gul HTTPS/core/SQLite and owned fixed-H3 gateway","Actual pinned native Codex with accountless numeric-loopback Responses and MCP; native HOME/platform TMPDIR retain disclosed OS account values","Bounded workspace WRITE, typed answers and permitted original-key retry","Owned Gul/gateway restart and public event reconnect"],
        "cleanup":["Consented public close of every created session, with authoritative closed state","Stop and wait for the owned Gul process","Ordinary CLI stop of the private observer Profile server","After public Run closure and writer release, explicitly SIGTERM only the exact registered private Primary fixture server; preserve durable state, wait for its drainer and verify PID/group absence","Verify owned physical process absence separately; retain failures and original evidence"],
        "not_authorized":["account or VM creation","real provider account or paid request","installation, Tailscale Serve, trust-store, release or push"]}
    packet["approval_sha256"]=hashlib.sha256(canonical(packet)).hexdigest()
    return packet

def main():
    path=os.environ.get("GUL_LIVE_REQUEST")
    if not path:
        raise ValueError("GUL_LIVE_REQUEST must name a private closed request; default mode is read-only preflight")
    request=checked_json(private(path,False))
    packet=preflight(request)
    print(json.dumps(packet,sort_keys=True),flush=True)
    if os.environ.get("GUL_LIVE_EXECUTE")!="1":
        return
    if os.environ.get("GUL_LIVE_APPROVAL_SHA256")!=packet["approval_sha256"]:
        raise ValueError("operation-time Master approval must bind this exact effect packet")
    from loopback import run_native
    run_native(request,packet)

if __name__=="__main__":
    try:
        main()
    except Exception as error:
        print(json.dumps({"schema":"gul.native-preflight-failure/v1","status":"failed","reason":str(error),"native_pass":False}),file=sys.stderr)
        sys.exit(1)
