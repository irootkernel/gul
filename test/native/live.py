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
CURRENT_CANDIDATE="dolgorae-de8a7fe"
CURRENT_COMMIT="de8a7fe0aa17967d5c7e3d0c94c02e60a856efea"
CURRENT_H3_SHA="b1df47bd6332586e9c78ed6e29abaec2b13a0e9bc0d2c5c572abc21b9dde8e6d"
CURRENT_CODEX_SHA="97bc82fd46f117cf10efb95e6ff0c81dc4784f5797bcdc2cb75093ba09e4def0"
CURRENT_COMPANION_SHA="45acdb759c3ac0a6b30a5107329b364b7ac1579f2cdf270997f03bc8d6365ef6"
SPECIALIST_CANDIDATE="dolgorae-d1de667"
SPECIALIST_COMMIT="d1de667599c7e81832b28ad0e5e8d8edc9a1d724"
SPECIALIST_H3_SHA="e901cf6b5bc0b6cb59dd92fd68adfb0223a982db10b16ce6329684e9edb9ea29"
CODEX169_CANDIDATE="dolgorae-codex169-28b7f743"
CODEX169_COMMIT="28b7f74377c31b0655468e08d238eeffb9d6dfee"
CODEX169_H3_SHA="416e579b5ecbcaf51573a45a87b8a52d854ee1de47990f097356c1a3c3a20f6b"
FINAL_CODEX169_CANDIDATE="dolgorae-gul-e16-close-be172e77f689"
FINAL_CODEX169_H3_SHA="ce76fa928e29ed801305b9e8bd2ffc4396d57949f95362199daf5610d152f706"
FINAL_CODEX169_PATCH_SHA="be172e77f6893f3df2c0cd0e20ca191af3dbbb712905a31ab5c2c35802d16469"
FINAL_CODEX169_DESCRIPTOR_SHA="c34b1da680ef7f8edfd8eb744047b0981311a4076b3c05c3d4adb4986565f8f5"
STARTUP_QUIESCENCE_CANDIDATE="dolgorae-gul-e16-startup-cb10d05f4e1b"
STARTUP_QUIESCENCE_H3_SHA="cb10d05f4e1b1e075c13dd5e7d0ea123eba6e982e1ff4480162b281c33bea1d0"
STARTUP_QUIESCENCE_PATCH_SHA="6b632c83108c588585a67167c7abf482f48ae26f1254ab9f5d7b5e6ace22e165"
H3_RELEASE_CANDIDATE="dolgorae-gul-e16-h3-819dd50c9e78"
H3_RELEASE_COMMIT="2cbe59500b88fc298ae2911e0e6fa275c4377c7c"
H3_RELEASE_H3_SHA="819dd50c9e7837a367c6803b944c0855e7a64c74c646c3da5189970b30d7c819"
H3_RELEASE_ARCHIVE_SHA="5b7a076b78ba66fe22b890f983ddeedeadb6645d7a5159af43adc6cd1e0f0fea"
RELEASE_CANDIDATES={CODEX169_CANDIDATE: CODEX169_H3_SHA, FINAL_CODEX169_CANDIDATE: FINAL_CODEX169_H3_SHA,
                    STARTUP_QUIESCENCE_CANDIDATE: STARTUP_QUIESCENCE_H3_SHA,
                    H3_RELEASE_CANDIDATE: H3_RELEASE_H3_SHA}
RELEASE_CANDIDATE_PATCHES={FINAL_CODEX169_CANDIDATE: FINAL_CODEX169_PATCH_SHA,
                           STARTUP_QUIESCENCE_CANDIDATE: STARTUP_QUIESCENCE_PATCH_SHA}
RELEASE_CANDIDATE_ARCHIVES={H3_RELEASE_CANDIDATE: H3_RELEASE_ARCHIVE_SHA}
CODEX169_SHA="739cda86e15d30a6e2b40cf8dcbbfb988aaf48b305b27065573bb8e9fd41d002"
CODEX169_COMPANION_SHA="10feae2abe764bcf2273e241ace67aecc360eb8c28a82a2988bf1d8498a9bacf"
CODEX172_SHA="f30a99714dc984876864239ef60563949b1e21421a7c9180422f51fd39186bc6"
CODEX172_COMPANION_SHA="0694f0e5c606a0015786cb94fb527b9526b4d892574cf5ba0e6bc7618cbc0d9d"
COLLABORATION_CASE="specialist-collaboration"
SPECIALIST_CASES=("specialist-results","specialist-disabled","specialist-queue",COLLABORATION_CASE)
CASES=["create-first-write","typed-decision","protected-input","final-next","refusal-lookup-retry","consented-close","gateway-restart","event-reconnect"]
FIELDS={"schema","run_root","account_environment","operator_file","home","tmpdir","workspace","data","codex_home","observer_codex_home","provisioning_file","policy_file","qualified_profile_server_key","images","ports","gul_revision","h3_commit","cases"}
IMAGE_FIELDS={"gul","h3","codex","companion","driver"}
PROFILE="gul-native-gate-b"
OBSERVER_PROFILE="gul-native-observer"
GROUP_SCHEMA="gul.native-group-request/v1"
GROUP_CASE="group-results"
BROWSER_SCHEMA="gul.native-browser-request/v1"
BROWSER_CASE="existing-session"
PUBLICATION_CASE="published-result"
FRESH_BROWSER_CASE="fresh-session"
BROWSER_CASES=(BROWSER_CASE,PUBLICATION_CASE,FRESH_BROWSER_CASE)
FUNCTIONAL_SCHEMA="gul.native-functional-request/v1"
DIAGNOSTICS_CASE="diagnostics"
RELEASE_LIFECYCLE_CASE="release-lifecycle"
RELEASE_HISTORY_CASE="release-history"
OBSERVATION_CASE="watch-handoff"
HISTORY_FAULT_CASE="history-read-fault"
OBSERVATION_CASES=(RELEASE_HISTORY_CASE,OBSERVATION_CASE,HISTORY_FAULT_CASE)
FUNCTIONAL_CASES=(DIAGNOSTICS_CASE, RELEASE_LIFECYCLE_CASE, *OBSERVATION_CASES, "core", "accepted-loss-draft", "accepted-deadline-draft", "worker-recovery", "gul-build-replacement", "specialist-bootstrap")+SPECIALIST_CASES
PREVIOUS_GUL_COMMIT="c1cd750f368ee04ffc0c55593fe3eae6543e0094"

def functional_case(request):
    cases=request.get("cases")
    if not isinstance(cases,list) or len(cases)!=1 or cases[0] not in FUNCTIONAL_CASES:
        raise ValueError("exactly one supported functional case in a fresh run root is required")
    return cases[0]

def observation_limits(case):
    if case==RELEASE_HISTORY_CASE:
        return {"responses_requests":250,"accepted_sessions":1,"submitted_turns":250,"write_effects":0}
    if case==OBSERVATION_CASE:
        return {"responses_requests":1,"accepted_sessions":7,"submitted_turns":1,"write_effects":0,"peak_native_watches":6}
    return {"responses_requests":3,"accepted_sessions":1,"submitted_turns":2,"write_intent_turns":2,
            "write_effects":0,"timeline_fault_runs":1,"protected_fixture_decisions":1}

def native_runtime(request, *, functional=False, browser=False, group=False, selected=None):
    if sum(bool(value) for value in (functional,browser,group))>1:
        raise ValueError("native execution modes are disjoint")
    if selected==RELEASE_LIFECYCLE_CASE and (not functional or request.get("development_candidate") not in RELEASE_CANDIDATES):
        raise ValueError("release lifecycle requires the explicit Codex169 functional tuple")
    if selected in OBSERVATION_CASES and (not functional or request.get("development_candidate") not in (STARTUP_QUIESCENCE_CANDIDATE, H3_RELEASE_CANDIDATE)):
        raise ValueError("functional history and observation require the exact startup-quiescence or H3 release tuple")
    candidate="dolgorae-epic021-h3"
    commit=H3_COMMIT
    pins={"h3":H3_SHA,"codex":CODEX_SHA,"companion":COMPANION_SHA}
    if "development_candidate" in request:
        if browser or group:
            if (selected!=GROUP_CASE if group else selected not in BROWSER_CASES) or request["development_candidate"]!=(CODEX169_CANDIDATE if browser and selected==FRESH_BROWSER_CASE else SPECIALIST_CANDIDATE):
                raise ValueError("selected native case requires its exact qualified candidate")
        elif not functional:
            raise ValueError("development candidate requires an explicit supported functional selection")
        candidate=request["development_candidate"]
        if ((candidate in RELEASE_CANDIDATES and functional and selected in (RELEASE_LIFECYCLE_CASE,*OBSERVATION_CASES))
                or (candidate==CODEX169_CANDIDATE and (functional and selected=="core" or browser and selected==FRESH_BROWSER_CASE))):
            commit=H3_RELEASE_COMMIT if candidate==H3_RELEASE_CANDIDATE else CODEX169_COMMIT
            provider_sha=RELEASE_CANDIDATES[candidate]
        elif (selected in SPECIALIST_CASES or browser or group) and candidate==SPECIALIST_CANDIDATE:
            commit=SPECIALIST_COMMIT
            provider_sha=SPECIALIST_H3_SHA
        elif selected in ("core","specialist-bootstrap") and candidate==CURRENT_CANDIDATE:
            commit=CURRENT_COMMIT
            provider_sha=CURRENT_H3_SHA
        else:
            raise ValueError("development candidate requires an explicit supported functional selection")
        if candidate==H3_RELEASE_CANDIDATE:
            pins={"h3":provider_sha,"codex":CODEX172_SHA,"companion":CODEX172_COMPANION_SHA}
        else:
            pins={"h3":provider_sha,"codex":CODEX169_SHA if candidate in RELEASE_CANDIDATES else CURRENT_CODEX_SHA,"companion":CODEX169_COMPANION_SHA if candidate in RELEASE_CANDIDATES else CURRENT_COMPANION_SHA}
    if (browser or group or selected in ("specialist-bootstrap",*SPECIALIST_CASES)) and "development_candidate" not in request:
        raise ValueError("specialist bootstrap requires the explicit current candidate")
    if request.get("h3_commit")!=commit:
        raise ValueError("fixed native source commit differs")
    images=request.get("images")
    if not isinstance(images,dict):
        raise ValueError("fixed native runtime identity differs")
    for name,expected in pins.items():
        if not isinstance(images.get(name),dict) or images[name].get("sha256")!=expected:
            raise ValueError("fixed native runtime identity differs")
    return candidate,commit,pins

def functional_image_names(request, selected):
    names=set(IMAGE_FIELDS)
    images=request.get("images")
    if selected=="gul-build-replacement":
        names.add("previous_gul")
        if request.get("previous_gul_source_commit")!=PREVIOUS_GUL_COMMIT:
            raise ValueError("fixed historical Gul source required")
    elif "previous_gul_source_commit" in request:
        raise ValueError("historical Gul fields are case-only")
    if not isinstance(images,dict) or set(images)!=names:
        raise ValueError("exact functional image inventory required")
    if selected=="gul-build-replacement":
        current,previous=images["gul"],images["previous_gul"]
        if any(not isinstance(v,dict) or set(v)!={"path","sha256"}
               or any(not isinstance(v[k],str) or not v[k] for k in ("path","sha256"))
               for v in (current,previous)):
            raise ValueError("closed historical Gul image required")
        if current["path"]==previous["path"] or current["sha256"]==previous["sha256"]:
            raise ValueError("different Gul images required")
    return names

def functional_fixture_unstarted(home):
    names=("functional-events.jsonl", "gul-build-replacement.json", "m2-mid-submit-fault.json", "m2-mid-submit-pending.json",
           "m2-accepted-boundary.json", "m2-accepted-loss-injected.json", "m2-accepted-deadline.json",
           "m2-mid-submit-gateway-loss-receipt.json", "m2-mid-submit-lookups.jsonl",
           "m2-worker-loss-receipt.json", "m2-timeline-fault.json", "m2-timeline-fault-receipt.json",
           "m2-d4-telemetry-spec.json", "m2-d4-telemetry-summary.json", "m2-d4-telemetry-events.jsonl",
           "specialist-queue-held.json",
           "specialist-queue-observed.json", "specialist-queue-abort.json", "specialist-queue-order.json",
           "browser-events.jsonl", "browser-ready.json", "publication-native-receipt.json",
           "publication-identity.json", "publication-preallocation.json", "publication-allocation-intent.json",
           "collaboration-preallocation.json", "collaboration-allocation-intents.jsonl",
           "collaboration-native-receipt.json", "collaboration-identity.json", "collaboration-terminal.json",
           "group-spec.json", "group-capture.json", "group-result.json")
    if any(os.path.lexists(home/name) for name in names):
        raise ValueError("prior functional evidence must remain untouched; prepare a fresh run root")


def functional_policy_digest(request):
    document=checked_json(private(request["provisioning_file"],False))
    entries=document.get("inputs")
    if document.get("schema")!="gul.v2.provisioning-inputs/v1" or not isinstance(entries,list) or not entries or len(entries)>64:
        raise ValueError("functional provisioning requires captured Policy selections")
    digests=set()
    for entry in entries:
        selection=entry.get("selection",{})
        digest=selection.get("policy_snapshot_digest","")
        if (selection.get("policy_name")!=PROFILE or not isinstance(digest,str)
                or not digest.startswith("sha256:") or len(digest)!=71
                or any(c not in "0123456789abcdef" for c in digest[7:])):
            raise ValueError("functional Policy name and actual snapshot digest are required together")
        digests.add(digest)
    if len(digests)!=1:
        raise ValueError("functional selections must share this fixture's captured Policy")
    return digests.pop()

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

def functional_policy(selected):
    policy=native_policy()
    if selected in ("specialist-results","specialist-queue",GROUP_CASE,PUBLICATION_CASE,COLLABORATION_CASE):
        policy["approval_policy"]="fully_delegated"
        role=policy["roles"][0]
        role.update(activation_policy="keep_resident",reuse_policy="reuse_idle_compatible",
                    primary_may_request=True,auto_approve_when_fully_delegated=True)
        if selected == COLLABORATION_CASE:
            policy["max_active_specialists"]=2
            role.update(max_active_instances=2,reuse_policy="never",
                        collaboration_source=True,collaboration_target=True)
    return policy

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

def native_gateway_path_budget(home):
    # Pinned Go1.27.1 MkdirTemp uses a decimal uint32 suffix; gateway refuses >=104 bytes.
    candidate=pathlib.Path(home)/"Library/Caches/Gul/runtime/g-4294967295/rpc.sock"
    if len(os.fsencode(candidate))>=104:
        raise ValueError("private HOME exceeds the fixed gateway Unix socket path budget")

def native_configuration_files(roots):
    primary=private(str(roots["codex_home"]/"config.toml"),False)
    observer=private(str(roots["observer_codex_home"]/"config.toml"),False)
    if observer.read_bytes()!=primary.read_bytes():
        raise ValueError("Primary and observer require identical closed accountless configuration")
    if (roots["observer_codex_home"]/"auth.json").exists():
        raise ValueError("observer account credentials are refused")
    return primary,observer

def preflight(request, *, functional=False, browser=False, group=False):
    if sum(bool(value) for value in (functional,browser,group))>1:
        raise ValueError("native execution modes are disjoint")
    schema=GROUP_SCHEMA if group else BROWSER_SCHEMA if browser else FUNCTIONAL_SCHEMA if functional else SCHEMA
    fields=FIELDS|{"development_candidate"} if browser or group else FIELDS
    cases_requested=request.get("cases") if isinstance(request,dict) else None
    singleton_case=cases_requested[0] if isinstance(cases_requested,list) and len(cases_requested)==1 else None
    if functional and isinstance(request,dict):
        if request.get("cases")==["gul-build-replacement"]:
            fields=FIELDS|{"previous_gul_source_commit"}
        elif singleton_case in ("core",RELEASE_LIFECYCLE_CASE,*OBSERVATION_CASES,"specialist-bootstrap",*SPECIALIST_CASES) and "development_candidate" in request:
            fields=FIELDS|{"development_candidate"}
    if isinstance(request,dict) and request.get("development_candidate") in RELEASE_CANDIDATES and ((browser and singleton_case==FRESH_BROWSER_CASE) or (functional and singleton_case in ("core",RELEASE_LIFECYCLE_CASE,*OBSERVATION_CASES))):
        fields=fields|{"primary_profile_server_key"}
    if not isinstance(request,dict) or set(request)!=fields or request["schema"]!=schema:
        raise ValueError("closed native request schema required")
    if browser and (not isinstance(request["cases"],list) or len(request["cases"])!=1 or request["cases"][0] not in BROWSER_CASES):
        raise ValueError("one closed browser case required")
    if group and request["cases"]!=[GROUP_CASE]:
        raise ValueError("one group-results case required")
    selected=GROUP_CASE if group else request["cases"][0] if browser else functional_case(request) if functional else None
    candidate,h3_commit,pins=native_runtime(request,functional=functional,browser=browser,group=group,selected=selected)
    cases=request["cases"] if functional or browser or group else CASES
    if sys.platform!="darwin" or os.getuid()<501:
        raise ValueError("ordinary macOS user account required")
    account=pwd.getpwuid(os.getuid())
    account_environment={"HOME":account.pw_dir,"USER":account.pw_name,"LOGNAME":account.pw_name,"SHELL":account.pw_shell,"TMPDIR":os.confstr(65537)}
    if request["account_environment"]!=account_environment:
        raise ValueError("declared native account environment differs from OS account")
    private(str(pathlib.Path(account_environment["TMPDIR"]).resolve(strict=True)))
    root,roots=isolated_roots(request)
    home=roots["home"]
    native_gateway_path_budget(home)
    if functional or browser or group:
        functional_fixture_unstarted(home)
    if group and any(os.path.lexists(home/name) for name in ("group-spec.json","group-capture.json","group-events.jsonl","group-result.json")):
        raise ValueError("fresh group fixture required")
    if browser and any(os.path.lexists(home/name) for name in ("browser-events.jsonl","browser-ready.json")):
        raise ValueError("fresh browser fixture required")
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
    if request["cases"]!=cases:
        raise ValueError("fixed H3 and every Gate B subcase are required")
    image_fields=functional_image_names(request,selected) if functional else IMAGE_FIELDS
    if not isinstance(request["images"],dict) or set(request["images"])!=image_fields:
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
    for name,expected in pins.items():
        if request["images"][name]["sha256"]!=expected:
            raise ValueError("fixed native runtime identity differs")
    qualified_key=request["qualified_profile_server_key"]
    if not isinstance(qualified_key,str) or len(qualified_key)!=64 or any(c not in "0123456789abcdef" for c in qualified_key):
        raise ValueError("exact qualified Profile server key required")
    if candidate in RELEASE_CANDIDATES:
        primary_key=request["primary_profile_server_key"]
        if not isinstance(primary_key,str) or len(primary_key)!=64 or any(c not in "0123456789abcdef" for c in primary_key):
            raise ValueError("exact prepared Primary successor server key required")
    policy=private(request["policy_file"],False)
    if policy.parent!=root or checked_json(policy)!=functional_policy(selected):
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
    argv=[request["images"]["gul"]["path"],"serve","--data-directory",str(roots["data"]),"--port",str(request["ports"]["gul"]),"--workspace-root",str(roots["workspace"]),"--dolgorae-executable",request["images"]["h3"]["path"],"--development-provider-candidate",candidate,"--provider-home",str(home),"--policy",PROFILE]
    source_root=pathlib.Path(__file__).resolve().parents[2]
    pin=checked_json(source_root/"contract/h1/pin.json")
    if pin.get("source_commit")!="0927cbf87b0a3ba37c8509016c99f14c3f9f3c29" or pin.get("lock_sha256")!="5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a" or digest(source_root/"contract/h1/source"/pin["lock_path"])!=pin["lock_sha256"]:
        raise ValueError("adopted H1 source/lock differs from fixed H3 handoff")
    sources=sorted(path for path in (source_root/"test/native").rglob("*") if path.is_file() and path.suffix in {".py",".go",".md",".json"} and not any(part.startswith(".") for part in path.relative_to(source_root/"test/native").parts))
    harness={str(path.relative_to(source_root)):digest(path) for path in sources}
    if selected in (OBSERVATION_CASE,HISTORY_FAULT_CASE):
        seam="native_m2_d4_darwin.go" if selected==OBSERVATION_CASE else "native_replay_darwin.go"
        path=source_root/"internal/gateway"/seam
        harness[str(path.relative_to(source_root))]=digest(path)
    packet={"schema":"gul.native-effect-packet/v1","request_sha256":hashlib.sha256(canonical(request)).hexdigest(),"images":request["images"],"gul_revision":request["gul_revision"],"h3_commit":h3_commit,"provisioning_sha256":digest(provision),"policy_sha256":digest(policy),"policy_name":PROFILE,"primary_profile":PROFILE,"observer_profile":OBSERVER_PROFILE,"observer_codex_home":str(roots["observer_codex_home"]),"observer_configuration_sha256":digest(observer_configuration_file),"qualified_profile_server_key":qualified_key,"configuration_sha256":digest(roots["codex_home"]/"config.toml"),"operator_carrier_sha256":digest(operator),"run_root":str(root),"native_account_environment":account_environment,"write_command":{"template":"printf '%s' 'write-once' >> gate-b-once-<16 lowercase hex>.txt","shell":"/bin/sh","login":False,"sandbox_override":False},"contract_pin":pin,"descriptor_sha256":"89610f4d3434bed95626ee7d495e0c3a8712f7354d3e385598e121a485e0e8f8","harness_sources":harness,"gul_revision_basis":"declared build source; exact image SHA256 is verified","driver_runtime":{"python":sys.version,"system":os.uname().sysname,"release":os.uname().release,"machine":os.uname().machine},"argv":argv,"environment":environment,"ports":request["ports"],"cases":cases,
        "gul_build_variant":"native_gate_b: induced pre-forward transport loss; normal and release images are inert",
        "replay_fault":{"method":"RunService.SubmitTurn","message_sha256":hashlib.sha256(b"GUL_GATE_B_WRITE replay").hexdigest(),"provider_proof":"actual H3 complete original-key Absent and retained namespace fence","spec":"HOME/gate-b-presend-fault.json","receipt":"HOME/gate-b-presend-receipt.json","lookup_evidence":"HOME/gate-b-presend-lookups.jsonl"},
        "effects":["Retain exact approved request bytes at HOME/gate-b-approved-request.json with mode 0600","Private named bounded Specialist Policy, distinct observer Profile/CODEX_HOME and explicit Orchestrated Session launch intent","Private Gul HTTPS/core/SQLite and owned fixed-H3 gateway","Actual pinned native Codex with accountless numeric-loopback Responses and MCP; native HOME/platform TMPDIR retain disclosed OS account values","Bounded workspace WRITE, typed answers and permitted original-key retry","Owned Gul/gateway restart and public event reconnect"],
        "cleanup":["Consented public close of every created session, with authoritative closed state","Stop and wait for the owned Gul process","Ordinary CLI stop of the private observer Profile server","After public Run closure and writer release, explicitly SIGTERM only the exact registered private Primary fixture server; preserve durable state, wait for its drainer and verify PID/group absence","Verify owned physical process absence separately; retain failures and original evidence"],
        "not_authorized":["account or VM creation","real provider account or paid request","installation, Tailscale Serve, trust-store, release or push"]}
    if functional:
        packet["schema"]="gul.native-functional-effect-packet/v1"
        packet["functional_case"]=selected
        if "development_candidate" in request:
            packet["development_candidate"]=candidate
            packet["effects"][2]="Private Gul HTTPS/core/SQLite and owned "+candidate+" qualification-input gateway"
        packet["driver_args"]=["-functional"]
        packet["functional_policy_snapshot_digest"]=functional_policy_digest(request)
        packet["gul_build_variant"]="native_gate_b functional case; normal and release images are inert"
        if selected in (DIAGNOSTICS_CASE,"gul-build-replacement"):
            packet["gul_build_variant"]="Exact supplied Gul binary and retained build receipt; ordinary/release images supported, no compiled fault required"
        packet["functional_fault"]={
            DIAGNOSTICS_CASE:"Authenticated bounded diagnostic projection from actual admitted fixed H3; no Run, Turn, WRITE or induced fault",
            "core":"existing Gate B API lifecycle; headed browser qualification remains separate",
            RELEASE_LIFECYCLE_CASE:"intended release Gul: two isolated WRITE effects, ordinary/protected answers, follow-up, writer refusal/original-key lookup, draft/reconnect across restart and original Close; no injected transport replay",
            RELEASE_HISTORY_CASE:"One READ_ONLY Session, 250 finalized loopback Turns, latest/older/after paging over 500 conversation items, oldest oversized original with byte and digest verification",
            OBSERVATION_CASE:"Seven READ_ONLY Sessions; six native Watch slots, foreground ownership transfer and background Turn convergence while all slots remain occupied",
            HISTORY_FAULT_CASE:"One CAN_EDIT Session and two scripted WRITE-intent Turns in the disposable Workspace; while a timeline-read fault and a protected fixture interaction are active, check the latest, older and forward retained pages and the full oversized original, then recover history and Close with Writer release",
            "specialist-results":"READ_ONLY Gul Primary; one public observer member, two Tasks and full individual result reads; explicit release before large result read",
            "specialist-disabled":"READ_ONLY Gul Primary; disabled status and typed no-effect preparation refusal; zero specialist activation",
            "specialist-queue":"READ_ONLY Gul Primary; one observer member, active Task A and queued Task B, timeout0 observation, exact native environment ack and ordinal gate; complete/release before individual result reads",
            COLLABORATION_CASE:"READ_ONLY Gul Root; two distinct ordinary peers, one source Task, one blocking consultation, actual WAIT_CYCLE refusal, complete original plus acknowledged recollection without target rerun; at most60 Responses/32 native calls/two Specialist Turns",
            "specialist-bootstrap":"one READ_ONLY actual Gul Primary: advertised native tool names and one public consumer status/context; may retain a context selection; no specialist activation or F7 positive claim",
            "gul-build-replacement":"source-built historical Gul to current Gul on the same fixed H3; idle Session identity/history/draft and schema17-to21 backup; new Turn and public Close",
            "accepted-loss-draft":"real accepted Submit response loss after identity-verified owned gateway SIGTERM; newer draft and shared attachment preserved across restart",
            "accepted-deadline-draft":"real accepted Submit held by existing seam until its unchanged 20-second RPC deadline; no gateway kill",
            "worker-recovery":"identity-verified owned Run worker SIGTERM and fresh public recovery or Close",
        }[selected]
        packet["effects"].append(packet["functional_fault"])
        if selected==RELEASE_LIFECYCLE_CASE:
            packet.pop("replay_fault")
            packet["gul_build_variant"]="Intended release image required; native_gate_b fault build refused"
            packet["effects"][4]="Two bounded workspace WRITE effects, typed ordinary/protected answers and lookup of the original writer refusal; no injected replay"
            packet["limits"]={"responses_requests":16,"accepted_sessions":2,"write_effects":2,"injected_replay":False}
        if selected in OBSERVATION_CASES:
            packet.pop("write_command")
            packet.pop("replay_fault")
            packet["gul_build_variant"]={
                RELEASE_HISTORY_CASE:"Release Gul without test seams",
                OBSERVATION_CASE:"Same source with native_gate_b for the native Watch census",
                HISTORY_FAULT_CASE:"Same source with native_gate_b for one timeline-read fault",
            }[selected]
            packet["effects"]=[*packet["effects"][:4],packet["functional_fault"],
                "Only isolated draft, Session, Turn and named fixture artifacts"]
            if selected==HISTORY_FAULT_CASE:
                packet["effects"].append("Acquire or retain the Writer in this disposable Workspace through the two WRITE-intent submits; the Responses script emits no file commands")
                packet["effects"].append("Resolve one loopback MCP elicitation with a fixed synthetic protected answer; never retain or reflect the answer")
            packet["limits"]=observation_limits(selected)
        if selected=="specialist-bootstrap":
            packet.pop("write_command")
            packet.pop("replay_fault")
            packet["effects"]=[packet["effects"][0],packet["effects"][1],packet["effects"][2],
                "One READ_ONLY Gul Primary and one accountless native Turn; filtered native tool metadata and one public context-status call",
                "Retain bounded correlated status output; a delegated context status may retain one placement-local selection"]
        if selected in SPECIALIST_CASES:
            packet.pop("write_command")
            packet.pop("replay_fault")
            packet["effects"]=[packet["effects"][0],packet["effects"][1],packet["effects"][2],packet["functional_fault"],
                "Retain bounded correlated native outputs and actual authenticated Gul result API evidence; no injected transport faults"]
        if selected==DIAGNOSTICS_CASE:
            packet.pop("write_command")
            packet.pop("replay_fault")
            packet["effects"]=[packet["effects"][0],
                "Existing private Profile/Policy fixture bootstrap and exact observer Stop; no model request is permitted",
                packet["effects"][2],
                "Private Gul setup/login, unauthenticated refusal and authenticated bounded diagnostic read after actual H3 admission",
                "Zero Run/Turn/Submit/WRITE/replay/Controller reset/adoption; retained public summary and owned Gul/gateway settlement"]
            packet["qualification_limit"]="Actual-provider diagnostic seam only; Codex Profile bootstrap is not Turn qualification; no full M2, Task or Epic acceptance"
        else:
            packet["qualification_limit"]="Selected functional case only; not full M2, T14 or Epic acceptance"
        if selected=="gul-build-replacement":
            packet["previous_gul_source_commit"]=request["previous_gul_source_commit"]
            packet["previous_gul_argv"]=[request["images"]["previous_gul"]["path"],*argv[1:]]
            packet["historical_interface"]="Explicit source-bound old bootstrap/workspace bridge; current strict attachment unchanged"
            packet["qualification_limit"]+="; same provider Gul replacement, not different-provider-build F8"
    if browser:
        packet["schema"]="gul.native-browser-effect-packet/v1"
        packet["browser_case"]=selected
        packet["development_candidate"]=candidate
        packet["driver_args"]=["-browser-fixture"]
        packet["captured_policy_snapshot_digest"]=functional_policy_digest(request)
        packet.pop("write_command")
        packet.pop("replay_fault")
        packet["gul_build_variant"]="native_gate_b; browser uses no fault seam"
        packet["effects"]=[
            "One API-prepared READ_ONLY Session and FIRST native Turn",
            "Headed Chrome existing-Session draft/save/reload/SECOND Submit/history/consented Close",
            "Two accountless numeric-loopback Responses, zero tools, WRITE or injected faults",
            "Private fixture auth cookie and browser profile; actual native account HOME/platform TMPDIR exception",
            "Public observation only after UI Close starts; otherwise one seeded-Session cleanup Close"]
        packet["qualification_limit"]="Existing Session UI only; not UI Create/default compatibility, full T14 or Epic"
        if selected==FRESH_BROWSER_CASE:
            packet["gul_build_variant"]="intended release artifact; no fault seam"
            packet["effects"]=[
                "Prepared private managed Gul defaults from exact validated capture and registered fixture Workspace; no seeded Session or Turn",
                "Headed Chrome fresh READ_ONLY Create with FIRST input, saved/reloaded SECOND Submit, history and consented Close",
                "Two accountless numeric-loopback Responses; no tools, WRITE or injected faults",
                "Synthetic API login cookie/private browser profile; native account HOME/platform TMPDIR exception",
                "Public identity discovery and observation; no replacement after UI Close; unresolved creation preserves custody"]
            packet["qualification_limit"]="Fresh managed create/two-Turn/Close contribution only; fixture-prepared setup/login, not full S1..S10, Wails, Task or Epic acceptance"
        if selected==PUBLICATION_CASE:
            packet["effects"]=[
                "One API-created READ_ONLY Gul Root with one native legacy read-only Specialist Task",
                "Existing native orchestration request/assign/await; no successor assign or manual release",
                "Actual publication discovery and complete Root-owned artifact bytes before/after one normal Gul restart and after UI Close",
                "Headed Chrome published-result selection, full verified original and one consented Session Close",
                "At most40 numeric-loopback Responses/12 native calls/one Specialist Turn; no WRITE or paid provider",
                "Normal aggregate Close retires the legacy member; complete Closed/WriterNone public inventory before exact observer Stop and strict Root fixture cleanup",
                "Private auth/browser/native state, disclosed actual native HOME/platform TMPDIR exception"]
            packet["qualification_limit"]="Published-result reader only; not UI Create/defaults, lateral collaboration, fullT14 or Epic"
    if group:
        packet["schema"]="gul.native-group-effect-packet/v1"
        packet["group_case"]=GROUP_CASE
        packet["development_candidate"]=candidate
        packet["driver_args"]=["-group-fixture"]
        packet["captured_policy_snapshot_digest"]=functional_policy_digest(request)
        packet.pop("write_command")
        packet.pop("replay_fault")
        packet["gul_build_variant"]="native_gate_b: closed group fixture; default/release inert"
        packet["effects"]=[
            "One API-created READ_ONLY Root; native preparation/install and a later exact native release Turn",
            "Two Group Tasks, partial/full merge and one explicit synthesis through existing public GroupService",
            "Normally allocated Root Controller reference stays only in build-only process memory",
            "Literal accountless loopback outputs and owned immutable task JSON inputs; no native shell WRITE/faults",
            "Actual Gul API and headed UI group/merged reads, one owned Gul restart and one consented UI Close",
            "Exact retained observer binding public Stop and existing strict Root-only fixture retirement"]
        packet["qualification_limit"]="Group/merge/synthesis contribution only; not listing/lateral, UI Create/defaults or whole Task/Epic"
    if candidate in RELEASE_CANDIDATES:
        packet["primary_profile_server_key"]=primary_key
        packet["effects"].append("Start only the exact prepared Primary successor key after baseline capture, before Gul new-creation catalog reads; cleanup remains identity-bound")
    if candidate in RELEASE_CANDIDATE_PATCHES or candidate in RELEASE_CANDIDATE_ARCHIVES:
        packet["descriptor_sha256"]=FINAL_CODEX169_DESCRIPTOR_SHA
    if candidate in RELEASE_CANDIDATE_PATCHES:
        packet["h3_source_patch_sha256"]=RELEASE_CANDIDATE_PATCHES[candidate]
    if candidate in RELEASE_CANDIDATE_ARCHIVES:
        packet["h3_archive_sha256"]=RELEASE_CANDIDATE_ARCHIVES[candidate]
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
