"""Explicit teardown of the isolated test's idle Primary Profile process."""
import hashlib
import json
import os
import pathlib
import shlex
import signal
import subprocess
import time

PROFILE="gul-native-gate-b"

def public(request,environment,arguments,timeout=30):
    completed=subprocess.run([request["images"]["h3"]["path"]]+arguments,
        env=environment,cwd=request["workspace"],capture_output=True,text=True,timeout=timeout)
    envelope=json.loads(completed.stdout)
    if completed.returncode or not envelope.get("ok"):
        raise ValueError("public fixture teardown observation failed")
    return envelope

def identity(pid,pgid,argv):
    completed=subprocess.run(["/bin/ps","-ww","-p",str(pid),"-o","uid=,pid=,pgid=,lstart=,command="],
        capture_output=True,text=True,timeout=10)
    if not completed.stdout.strip():
        return None
    fields=completed.stdout.strip().split(None,8)
    if len(fields)!=9 or fields[:3]!=[str(os.getuid()),str(pid),str(pgid)] or shlex.split(fields[8])!=argv:
        raise ValueError("fixture process identity differs")
    return {"uid":int(fields[0]),"pid":pid,"pgid":pgid,"birth":" ".join(fields[3:8]),"argv":argv}

def pid_absent(pid):
    completed=subprocess.run(["/bin/ps","-p",str(pid),"-o","pid="],capture_output=True,text=True,timeout=10)
    return not completed.stdout.strip()

def group_absent(pgid):
    completed=subprocess.run(["/bin/ps","-ww","-axo","pgid="],capture_output=True,text=True,check=True,timeout=10)
    return str(pgid) not in completed.stdout.split()

def stop_primary_fixture(request,packet,baseline,*,direct_drainer=False):
    receipt={"kind":"planned_operator_fixture_stop","normal_Profile_stop":False,
        "signals":[],"physical_absence":False,"public_observations":[]}
    path=pathlib.Path(request["home"])/"gate-b-primary-fixture-stop.json"
    def retain():
        descriptor=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_TRUNC|os.O_NOFOLLOW,0o600)
        with os.fdopen(descriptor,"w") as output:
            json.dump(receipt,output,sort_keys=True)
    try:
        listed=public(request,packet["environment"],["run","list","--workspace",request["workspace"]])
        receipt["public_observations"].append(listed)
        runs=listed["data"]["items"]
        if any(run.get("profile")!=PROFILE or run.get("state")!="closed" or
               run.get("writer_authority",{}).get("state")!="none" for run in runs):
            raise ValueError("public Run closure and writer release required before fixture termination")
        keys={run.get("recovery",{}).get("recorded_server_key") for run in runs}
        if any(not isinstance(key,str) or len(key)!=64 or any(c not in "0123456789abcdef" for c in key) for key in keys) or (len(keys)>1 and not direct_drainer):
            raise ValueError("closed Runs do not identify one Primary Profile")
        prefix=pathlib.Path(request["home"])/".dolgorae"
        closed_ids={run.get("run_id") for run in runs if isinstance(run.get("run_id"),str)}
        recorded_keys={run["run_id"]:run["recovery"]["recorded_server_key"] for run in runs}
        settlement_deadline=None
        while True:
            remaining=30 if settlement_deadline is None else settlement_deadline-time.monotonic()
            if remaining<=0:
                raise ValueError("remaining processes are not exactly the private idle Primary Profile pair within settlement bound")
            observed=public(request,packet["environment"],["runtime","orphan","inspect"],timeout=remaining)
            receipt["public_observations"].append(observed)
            candidates=[candidate for candidate in observed["data"]["candidates"]
                if candidate.get("verdict")=="owned" and pathlib.Path(candidate["owner_root"]).is_relative_to(prefix)]
            if not candidates:
                receipt.update(physical_absence=True,disposition="no owned Primary infrastructure")
                retain()
                return receipt
            if not keys:
                raise ValueError("no accepted closed Run identifies the remaining fixture infrastructure")
            servers=[candidate for candidate in candidates if candidate.get("kind")=="profile_server"]
            drainers=[candidate for candidate in candidates if candidate.get("kind")=="profile_log_drainer"]
            pair=servers+drainers
            matched_keys=[key for key in keys if pair and all(candidate.get("owner_root")==str(prefix/"profiles"/key) for candidate in pair)]
            if len(matched_keys)!=1:
                raise ValueError("owned fixture pair does not match exactly one publicly recorded closed Run key")
            key=matched_keys[0]
            owner=str(prefix/"profiles"/key)
            extras=[candidate for candidate in candidates if candidate not in pair]
            if len(servers)!=1 or len(drainers)!=1 or any(
                candidate.get("profile")!=PROFILE or candidate.get("owner_root")!=owner or
                candidate.get("run_id") is not None for candidate in pair) or any(
                candidate.get("kind")!="worker" or candidate.get("profile")!=PROFILE or
                candidate.get("owner_root")!=str(prefix) or candidate.get("run_id") not in closed_ids or
                type(candidate.get("pid")) is not int or candidate["pid"]<=1 or
                candidate.get("process_group_id")!=candidate["pid"] or candidate["pid"] in baseline
                for candidate in extras):
                raise ValueError("remaining processes are not exactly the private idle Primary Profile pair")
            if not extras:
                if settlement_deadline is not None:
                    remaining=settlement_deadline-time.monotonic()
                    if remaining<=0:
                        raise ValueError("remaining processes are not exactly the private idle Primary Profile pair within settlement bound")
                    settled=public(request,packet["environment"],["run","list","--workspace",request["workspace"]],timeout=remaining)
                    receipt["public_observations"].append(settled)
                    current=settled["data"]["items"]
                    if {run.get("run_id") for run in current}!=closed_ids or any(
                        run.get("profile")!=PROFILE or run.get("state")!="closed" or
                        run.get("writer_authority",{}).get("state")!="none" or
                        run.get("recovery",{}).get("recorded_server_key")!=recorded_keys.get(run.get("run_id")) for run in current):
                        raise ValueError("public Run closure and writer release changed during settlement")
                break
            if settlement_deadline is None:
                settlement_deadline=time.monotonic()+15
            receipt["natural_settlement_pending"]=True
            retain()
            time.sleep(.2)
        server=servers[0]
        drainer=drainers[0]
        if any(type(candidate.get("pid")) is not int for candidate in candidates) or server["pid"]==drainer["pid"]:
            raise ValueError("fixture pair does not have distinct process identities")
        h3=(pathlib.Path(request["images"]["h3"]["path"]) if direct_drainer else
            pathlib.Path(request["home"])/"Library/Caches/Gul/runtime"/("i-"+request["images"]["h3"]["sha256"][:10])/"dolgorae")
        if not h3.is_file() or h3.is_symlink() or hashlib.sha256(h3.read_bytes()).hexdigest()!=request["images"]["h3"]["sha256"]:
            raise ValueError("fixture drainer executable differs")
        expected={
            server["pid"]:[request["images"]["codex"]["path"],"--strict-config","--enable","multi_agent",
                "--disable","shell_snapshot","-c","project_doc_max_bytes=0","app-server","--listen","unix://"+server["socket"]],
            drainer["pid"]:[str(h3),"__profile-log-drainer","--root",owner],
        }
        identities={}
        for candidate in candidates:
            pid,pgid=candidate["pid"],candidate["process_group_id"]
            if type(pid) is not int or pid<=1 or pgid!=pid or pid in baseline:
                raise ValueError("fixture process is preexisting or has an unexpected group")
            identities[pid]=identity(pid,pgid,expected[pid])
            if identities[pid] is None:
                raise ValueError("fixture process disappeared before the stop plan")
        receipt.update(profile_server_key=key,processes=list(identities.values()),public_runs_closed=len(runs))
        retain()
        pid=server["pid"]
        if identity(pid,server["process_group_id"],expected[pid])!=identities[pid]:
            raise ValueError("fixture server identity changed before SIGTERM")
        os.kill(pid,signal.SIGTERM)
        receipt["signals"].append({"pid":pid,"signal":"SIGTERM","identity_rechecked":True})
        retain()
        deadline=time.monotonic()+15
        absent_samples=0
        while time.monotonic()<deadline:
            absent=all(pid_absent(candidate["pid"]) and group_absent(candidate["process_group_id"]) for candidate in candidates)
            absent_samples=absent_samples+1 if absent else 0
            if absent_samples==5:
                receipt.update(physical_absence=True,absence_samples=absent_samples,
                    disposition="explicit fixture termination; durable state preserved and never reused")
                retain()
                return receipt
            time.sleep(.2)
        raise ValueError("private fixture pair did not exit within the termination bound")
    except Exception as error:
        receipt["error"]=type(error).__name__+": "+str(error)
        retain()
        raise
