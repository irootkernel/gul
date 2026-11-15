"""Finite native preparation, two findings, synthesis and exact member release."""
import hashlib
import json
import os
from pathlib import Path
import tempfile
import threading
import time

import live
import loopback
import m2_provisioning as canonical
import specialist_bootstrap as bootstrap
import specialist_results as specialists

PRIMARY = "GUL_F7_GROUP_PRIMARY"
RELEASE = "GUL_F7_GROUP_RELEASE"
MARKERS = {"a": "GUL_F7_GROUP_A", "b": "GUL_F7_GROUP_B", "synthesis": "GUL_F7_GROUP_SYNTHESIS"}
CONTEXT = "Immutable literal context for the bounded Gul group fixture."
ROLE = "observer"


def atomic(path, value):
    raw = live.canonical(value)
    if len(raw) > 64 << 10:
        raise ValueError("group rendezvous exceeds bound")
    path = Path(path)
    if os.path.lexists(path):
        raise ValueError("group evidence is immutable")
    fd, temporary = tempfile.mkstemp(prefix=".group-", dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as out:
            out.write(raw)
            out.flush()
            os.fsync(out.fileno())
        if os.path.lexists(path):
            raise ValueError("group rendezvous already exists")
        # One declared publisher per path, in a private directory; readers see nlink1 complete bytes.
        os.rename(temporary, path)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def read(path):
    path = live.private(str(path), False)
    if path.stat().st_size > 64 << 10:
        raise ValueError("group metadata exceeds bound")
    return live.checked_json(path)


def accepted(candidate, body, *, structured=False):
    role = specialists.digest(candidate["role_snapshot_digest"])
    configuration = specialists.digest(candidate["agent_configuration_digest"])
    contexts = body["context"] if structured else [
        {"kind": "accepted_context", "identity": item["id"],
         "content": canonical.content_reference(item["content"].encode()), "media_type": "text/plain"}
        for item in body["contexts"]]
    return {"schema": "dolgorae.accepted-task/v1", "purpose": "research",
            "task_body_schema": body["schema"] if structured else
                "https://dolgorae.local/schema/external-specialist-facade/v5#/$defs/task_body",
            "task_body": canonical.content_reference(canonical.canonical_json_bytes(body)),
            "contexts": contexts, "images": [],
            "expected_output_schema": "complete_result" if structured else body["expected_output"],
            "execution_intent": "read_only", "admitted_model": "gpt-5.6-luna", "admitted_effort": "low",
            "role_snapshot_digest": role, "agent_configuration_digest": configuration}


def prepare_group(request, approval, scope, candidate):
    home = Path(request["home"])
    entries = []
    sources = []
    identities = {}
    for key in ("a", "b"):
        body = {"purpose": "research", "brief": MARKERS[key],
                "contexts": [{"id": "C1", "content": CONTEXT, "provenance": "Owned immutable group fixture context"}],
                "criteria": [], "expected_output": "structured_findings_v1"}
        identity = accepted(candidate, body)
        digest = canonical.domain_digest(identity)
        material = {"schema": "dolgorae.group-task-input/v1",
                    "provisioning_ref": candidate["provisioning_ref"],
                    "assignment": {"task_body": body, "accepted_task_identity": identity, "deadline_seconds": 120}}
        path = Path(request["workspace"]) / ("group-input-" + key + ".json")
        atomic(path, material)
        sources.append({"entry_key": key, "absolute_file_path": str(path),
                        "content": canonical.content_reference(path.read_bytes())})
        entries.append({"entry_key": key, "role_snapshot_digest": identity["role_snapshot_digest"],
                        "agent_configuration_digest": identity["agent_configuration_digest"],
                        "accepted_task_digest": digest})
        identities[key] = identity
    body = {"schema": "dolgorae.structured-task/v1", "brief": MARKERS["synthesis"],
            "context": [], "criteria": [], "constraints": ["Preserve both source variants and the original gap snapshot."]}
    identity = accepted(candidate, body, structured=True)
    task_digest = canonical.domain_digest(identity)
    public_identity = {**identity, "execution_intent": "CREATION_MODE_READ_ONLY"}
    plan = {"schema": "gul.native-group-plan/v1", "approval_sha256": approval,
            "provider_session_id": scope["scope_ref"],
            "assignment": {"schema": "dolgorae.group-assignment/v1", **scope, "entries": entries},
            "inputs": sources, "synthesis": {"structured": body, "identity": public_identity,
                                           "accepted_task_digest": task_digest, "deadline_seconds": 120}}
    atomic(home / "group-plan-prepared.json", plan)
    atomic(home / "group-preparation.json", {"schema": "gul.native-group-preparation/v1",
           "approval_sha256": approval, "scope": scope, "candidate": candidate,
           "accepted_task_identity": identities, "synthesis_identity": identity,
           "task_input_sha256": {source["entry_key"]: source["content"]["sha256"] for source in sources}})


def findings(key):
    return {"schema": "structured_findings_v1", "findings": [{
        "finding_key": "gul-group-claim", "claim": "Fixture claim " + key.upper(),
        "kind": "requirement", "stance": "supports", "confidence": "high",
        "evidence": [{"kind": "accepted_context", "identity": "C1",
                      "content": canonical.content_reference(CONTEXT.encode())}],
        "covered_questions": ["C1"], "limitations": ["Scripted native fixture; not a product finding."]}],
        "covered_questions": ["C1"], "limitations": []}


def checked_release_plan(request, approval, scope):
    home = Path(request["home"])
    plan = read(home / "group-release-plan.json")
    assigned = read(home / "group-assigned.json").get("group", {})
    capture = read(home / "group-capture.json")
    bindings = read(home / "group-member-bindings.json")
    assignment = assigned.get("assignment", {})
    workers = {row.get("worker_ref") for row in assigned.get("coverage", [])}
    if (plan.get("schema") != "gul.native-group-release-plan/v1" or plan.get("approval_sha256") != approval
            or plan.get("scope_kind") != "orchestrated_session" or plan.get("scope_ref") != scope["scope_ref"]
            or assignment.get("scope_kind") != plan["scope_kind"] or assignment.get("scope_ref") != plan["scope_ref"]
            or not assigned.get("group_id") or plan.get("group_id") != assigned["group_id"]
            or type(plan.get("source_revision")) is not int or plan["source_revision"] < 0
            or len(assigned.get("coverage", [])) != 2 or not 1 <= len(workers) <= 2 or None in workers
            or len(plan.get("members", [])) != len(workers) or set(plan["members"]) != workers
            or bindings.get("schema") != "gul.native-group-member-bindings/v1"
            or bindings.get("scope_ref") != scope["scope_ref"] or bindings.get("approval_sha256") != approval
            or capture.get("schema") != "gul.native-group-capture/v1" or capture.get("approval_sha256") != approval
            or capture.get("request_sha256") != hashlib.sha256(live.canonical(request)).hexdigest()
            or not capture.get("root_run_id") or bindings.get("root_run_id") != capture["root_run_id"]
            or set(bindings.get("members", {})) != workers):
        raise ValueError("actual accepted Group/member release cue differs")
    for member in plan["members"]:
        specialists.identifier(member)
        specialists.identifier(bindings["members"][member])
    if (len(set(bindings["members"].values())) != len(workers)
            or capture["root_run_id"] in bindings["members"].values()):
        raise ValueError("actual Group member Run binding differs")
    return plan, bindings["members"]


class GroupProbe(specialists.Probe):
    def __init__(self, request, approval):
        super().__init__(request)
        self.approval = approval
        self.lock = threading.Lock()
        self.abort = threading.Event()
        self.issued = set()
        self.prep_step = 0
        self.release_step = 0
        self.released = []
        self.finished = set()
        self.release_plan = None
        self.release_revision = None
        self.protocol_failures = []

    def stop(self):
        self.abort.set()

    def root_response(self, body, case):
        _, operation, call_id = self.pending
        if operation != "release_specialist":
            previous = self.scope
            super().response(body, case)
            if previous is not None and self.scope != previous:
                raise ValueError("native Root scope changed")
            return
        raw = bootstrap.returned(body, call_id,
            lambda raw: self.retain(call_id + "-raw.json", {"call_id": call_id, "raw": raw}),
            limit=specialists.LIMIT << 1)
        self.pending = None
        value = specialists.native_response(raw, operation)
        member = value["facts"]["member"]
        expected = self.release_plan["members"][len(self.released)]
        if (member.get("member_ref") != expected or member.get("state") != "released"
                or member.get("scope_kind") != "orchestrated_session"
                or member.get("scope_ref") != self.scope["scope_ref"] or member.get("role_ref") != ROLE
                or member.get("agent_configuration_digest") != self.candidate["agent_configuration_digest"]
                or member.get("role_snapshot_digest") != self.candidate["role_snapshot_digest"]
                or type(member.get("revision")) is not int or member["revision"] <= self.release_revision):
            raise ValueError("actual group member release identity/fence differs")
        specialists.identifier(member["run_ref"])
        if self.member_runs.get(expected) != member["run_ref"]:
            raise ValueError("native released member Run differs from actual Broker identity")
        capture = read(Path(self.request["home"]) / "group-capture.json")
        if member["run_ref"] == capture["root_run_id"] or any(row["run_ref"] == member["run_ref"] for row in self.released):
            raise ValueError("group release Run identity reused")
        self.retain("group-native-release-" + str(len(self.released)) + ".json", value)
        self.released.append({key: member[key] for key in ("member_ref", "run_ref", "state", "revision")})
        self.release_revision = member["revision"]

    def root(self, body, case):
        with self.lock:
            if case in self.finished:
                raise ValueError("native Root Turn repeated")
            if self.pending:
                self.root_response(body, "group-" + case)
            if case == "prep":
                operations = ("metadata", "status", "prepare_provisioning", "install_provisioning")
                if self.prep_step < len(operations):
                    operation = operations[self.prep_step]
                    self.prep_step += 1
                    request = None if operation == "metadata" else self.operation_request("group-prep", operation)
                    return self.call(body, "group-prep", operation, request)
                prepare_group(self.request, self.approval, self.scope, self.candidate)
            else:
                if self.release_plan is None:
                    self.release_plan, self.member_runs = checked_release_plan(self.request, self.approval, self.scope)
                    self.release_revision = self.release_plan["source_revision"]
                if self.release_step == 0:
                    self.release_step += 1
                    return self.call(body, "group-release", "status", self.operation_request("group-release", "status"))
                if len(self.released) < len(self.release_plan["members"]):
                    member = self.release_plan["members"][len(self.released)]
                    request = {"schema": specialists.SEMANTIC, "operation": "release_specialist",
                               **self.scope, "member_ref": member, "expected_revision": self.release_revision}
                    return self.call(body, "group-release", "release_specialist", request)
                atomic(Path(self.request["home"]) / "group-native-releases.json",
                       {"schema": "gul.native-group-releases/v1", "approval_sha256": self.approval,
                        "scope_ref": self.scope["scope_ref"], "members": self.released})
            self.finished.add(case)
            return {"type": "message", "role": "assistant", "id": "group-root-final-" + case,
                    "content": [{"type": "output_text", "text": "GUL_GATE_B_FINAL group-" + case}]}

    def next(self, body):
        users = [item for item in body.get("input", []) if isinstance(item, dict) and item.get("role") == "user"]
        text = json.dumps(users[-1] if users else {}, ensure_ascii=False)
        matches = [(key, marker) for key, marker in {"prep": PRIMARY, "release": RELEASE, **MARKERS}.items()
                   if marker in text]
        if len(matches) != 1:
            raise ValueError("native Group Turn marker missing or ambiguous")
        case, marker = matches[0]
        if case in ("prep", "release"):
            return self.root(body, case)
        with self.lock:
            if case in self.issued:
                raise ValueError("native Group Task executed twice")
            self.issued.add(case)
            self.specialist_turns += 1
        if case == "b":
            atomic(Path(self.request["home"]) / "group-b-held.json",
                   {"schema": "gul.native-group-notice/v1", "approval_sha256": self.approval, "marker": marker})
            deadline = time.monotonic() + 120
            while True:
                notice = Path(self.request["home"]) / "group-release-b.json"
                if notice.exists():
                    value = read(notice)
                    if value.get("approval_sha256") != self.approval or value.get("schema") != "gul.native-group-notice/v1":
                        raise ValueError("group gate identity differs")
                    if value.get("marker") != "normal":
                        self.protocol_failures.append("group gate aborted")
                    break
                if self.abort.is_set() or time.monotonic() >= deadline:
                    self.protocol_failures.append("group gate cancelled or expired")
                    break
                self.abort.wait(.1)
        output = live.canonical(findings(case)).decode() if case in ("a", "b") else "GUL_F7_GROUP_SYNTHESIS_COMPLETE"
        return {"type": "message", "role": "assistant", "id": "group-task-final-" + case,
                "content": [{"type": "output_text", "text": output}]}


class GroupTransport(loopback.Transport):
    def __init__(self, request, approval):
        super().__init__(request)
        self.probe = GroupProbe(request, approval)

    def responses(self, handler, body):
        with self.lock:
            self.calls += 1
            ordinal = self.calls
            if self.calls > 16:
                raise ValueError("Group Responses request budget exceeded")
        item = self.probe.next(body)
        self.frames(handler, "group-response-" + str(ordinal), item)

    def stop(self):
        self.probe.stop()
        super().stop()
