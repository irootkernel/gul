"""Finite public Primary specialist flow for individual Gul result qualification."""
import hashlib
import json
import os
import pathlib
import re
import tempfile
import threading
import time

import live
import specialist_bootstrap as bootstrap

PREPARATION = "dolgorae.managed-preparation/v1"
SEMANTIC = "dolgorae.external-specialist-request/v5"
NATIVE = "dolgorae_specialists_native"
CONTROL = "dolgorae_specialist_consumer"
LIMIT = 256 << 10
UUID = re.compile(r"[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")


def identifier(value):
    if not isinstance(value, str) or UUID.fullmatch(value) is None:
        raise ValueError("native identity is not a UUIDv7")
    return value


def opaque(value):
    if (not isinstance(value,str) or not value or len(value.encode())>512
            or any(ord(c)<32 or ord(c)==127 for c in value)):
        raise ValueError("native opaque identity is malformed")
    return value


def digest(value):
    if not isinstance(value, str) or DIGEST.fullmatch(value) is None:
        raise ValueError("native digest is malformed")
    return value


def native_response(raw, operation, *, preparation=False):
    if not isinstance(raw, str):
        raise ValueError("native response must be one JSON string")
    value = bootstrap.decode(raw, LIMIT)
    schema = ("dolgorae.managed-preparation-response/v1" if preparation
              else "dolgorae.native-specialist-response/v1")
    if (not isinstance(value, dict) or value.get("schema") != schema
            or value.get("operation") != operation or type(value.get("ok")) is not bool):
        raise ValueError("native response schema or operation differs")
    if preparation:
        allowed = {"schema", "operation", "ok", "scope", "sources", "accepted_task_identity", "lookup", "error"}
        if set(value) - allowed:
            raise ValueError("unknown preparation response fields")
    if not preparation:
        if set(value)!={"schema","operation","ok","semantic","facts","evidence","presentation_error"}:
            raise ValueError("native presentation envelope differs")
        semantic=value["semantic"]
        effects={"install_provisioning":"accepted","spawn_specialist":"accepted",
                 "assign_specialist_task":"accepted","release_specialist":"observed",
                 "await_specialist_task":"none","collect_specialist_task":"none"}
        if (not isinstance(semantic,dict) or set(semantic)!={"schema","classification","effect","operation_ref","error"}
                or semantic.get("schema")!="dolgorae.external-specialist-response/v5"
                or semantic.get("classification")!="Success" or semantic.get("effect")!=effects.get(operation)
                or semantic.get("error") is not None or value["presentation_error"] is not None):
            raise ValueError("native semantic classification or presentation failed")
    if value["ok"]:
        if "error" in value or (isinstance(value.get("semantic"), dict)
                               and value["semantic"].get("error") is not None):
            raise ValueError("successful native response also contains an error")
        if not preparation and not isinstance(value.get("facts"), dict):
            raise ValueError("native facts missing")
    elif any(key in value for key in ("sources", "accepted_task_identity", "lookup", "facts", "evidence")):
        raise ValueError("native refusal also contains success data")
    return value


def checked_scope(value):
    if (not isinstance(value, dict) or set(value) != {"scope_kind", "scope_ref"}
            or value["scope_kind"] != "orchestrated_session"):
        raise ValueError("native scope differs")
    identifier(value["scope_ref"])
    return value


def status_response(raw, disabled):
    if not isinstance(raw, str):
        raise ValueError("native status must be one JSON string")
    value = bootstrap.decode(raw, LIMIT)
    if (not isinstance(value, dict) or set(value) != {"schema", "action", "ok", "request_id", "data"}
            or value.get("schema") != "dolgorae.consumer-control-response/v1"
            or value.get("action") != "status" or value.get("ok") is not True
            or value.get("request_id") is not None):
        raise ValueError("native status envelope differs")
    data = value["data"]
    if (not isinstance(data, dict) or set(data) != {"kind", "mode", "context_ref", "allowed_role_refs", "scope"}
            or data["kind"] != "context" or data["mode"] != "native_only" or data["context_ref"] is not None
            or data["allowed_role_refs"] != ([] if disabled else ["observer"])):
        raise ValueError("native status authority differs")
    return checked_scope(data["scope"])


class Probe:
    def __init__(self, request):
        self.request = request
        self.scope = None
        self.member = None
        self.candidate = None
        self.sources = None
        self.accepted = {}
        self.tasks = {}
        self.completed = set()
        self.pending = None
        self.steps = {}
        self.names = None
        self.calls = 0
        self.specialist_turns = 0
        self.posts = 0
        self.disabled = request["cases"] == ["specialist-disabled"]

    def retain(self, name, value):
        raw = live.canonical(value)
        if len(raw) > (LIMIT << 1):
            raise ValueError("retained specialist output exceeds bound")
        path = pathlib.Path(self.request["home"]) / name
        with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600), "wb") as output:
            output.write(raw)

    def call(self, body, case, operation, request=None):
        call_id = "gul-f7-" + case + "-" + str(self.calls)
        self.calls += 1
        if self.calls > 30:
            raise ValueError("native tool budget exceeded")
        if operation == "metadata":
            code = ("text({label:" + json.dumps(call_id)
                    + ",result:ALL_TOOLS.filter(t=>" + json.dumps([NATIVE, CONTROL])
                    + ".some(n=>t.name===n||t.name==='mcp__dolgorae__'+n)).map(t=>t.name)});")
        else:
            name = self.names[CONTROL if operation == "status" else NATIVE]
            code = ("text({label:" + json.dumps(call_id) + ",result:await tools." + name
                    + "(" + json.dumps(request, separators=(",", ":")) + ")});")
        self.pending = (case, operation, call_id)
        return bootstrap.Probe.call(self, body, call_id, code)

    def response(self, body, case):
        previous, operation, call_id = self.pending
        if previous != case:
            raise ValueError("native response crossed Primary cases")
        raw = bootstrap.returned(body, call_id,
            lambda raw: self.retain(call_id + "-raw.json", {"call_id": call_id, "raw": raw}),
            limit=(LIMIT << 1))
        self.pending = None
        if operation == "metadata":
            if (not isinstance(raw, list) or len(raw) != 2 or len(set(raw)) != 2
                    or any(not isinstance(v, str) for v in raw)):
                raise ValueError("native tool metadata missing or ambiguous")
            self.names = {}
            for target in (NATIVE, CONTROL):
                matches = [name for name in raw if name in (target, "mcp__dolgorae__" + target)]
                if len(matches) != 1:
                    raise ValueError("required native tool not advertised")
                self.names[target] = matches[0]
            return
        if operation == "status":
            self.scope = status_response(raw, self.disabled)
            return
        preparation = operation.startswith("prepare_")
        value = native_response(raw, operation, preparation=preparation)
        self.last_response = value
        if self.disabled:
            error = value.get("error", {})
            if (value["ok"] is not False or operation != "prepare_provisioning"
                    or error.get("code") != "SPECIALIST_POLICY_DENIED"
                    or error.get("effect") != "none" or error.get("required_action") != "fix_request"
                    or error.get("classification") != "Rejected"
                    or error.get("schema") != "dolgorae.successor-error/v1"
                    or error.get("retry_new_key") is not False):
                raise ValueError("disabled preparation lacks typed no-effect refusal")
            self.denied = value
            return
        if value["ok"] is not True:
            raise ValueError("native operation refused")
        if preparation:
            if checked_scope(value.get("scope")) != self.scope or "lookup" in value:
                raise ValueError("fresh native preparation authority differs")
            if operation == "prepare_provisioning":
                self.sources = value["sources"]
                if not isinstance(self.sources, dict) or "accepted_task_identity" in value:
                    raise ValueError("native provisioning sources missing")
            else:
                accepted = value["accepted_task_identity"]
                if (not isinstance(accepted, dict) or accepted.get("schema") != "dolgorae.accepted-task/v1"
                        or accepted.get("execution_intent") != "read_only"
                        or accepted.get("admitted_model") != "gpt-5.6-luna"
                        or accepted.get("admitted_effort") != "low" or "sources" in value):
                    raise ValueError("native accepted task authority differs")
                for key in ("role_snapshot_digest", "agent_configuration_digest"):
                    if digest(accepted.get(key)) != self.member[key]:
                        raise ValueError("accepted task member binding differs")
                self.accepted[case] = accepted
            return
        facts = value["facts"]
        if operation == "install_provisioning":
            self.candidate = facts["candidate"]
            opaque(self.candidate["provisioning_ref"])
            if self.candidate.get("installed") is not True:
                raise ValueError("native provisioning was not installed")
            digest(self.candidate["agent_configuration_digest"])
        elif operation in ("spawn_specialist", "release_specialist"):
            member = facts["member"]
            if (checked_scope({key: member.get(key) for key in ("scope_kind", "scope_ref")}) != self.scope
                    or member.get("role_ref") != "observer"):
                raise ValueError("native member scope or role differs")
            identifier(member["member_ref"])
            identifier(member["run_ref"])
            for key in ("role_snapshot_digest", "agent_configuration_digest"):
                digest(member[key])
            if operation == "spawn_specialist":
                if (member["run_ref"] == self.scope["scope_ref"] or member["state"] != "idle"
                        or type(member["revision"]) is not int or member["revision"] < 0
                        or member["agent_configuration_digest"] != self.candidate["agent_configuration_digest"]):
                    raise ValueError("native member launch differs")
                self.member = member
            elif (member["member_ref"] != self.member["member_ref"]
                  or member["run_ref"] != self.member["run_ref"] or member["state"] != "released"):
                raise ValueError("native release identity differs")
            else:
                self.release = value
        else:
            task = facts["task"]
            opaque(task["task_ref"])
            digest(task["accepted_task_digest"])
            if task.get("member_ref") != self.member["member_ref"]:
                raise ValueError("native task member differs")
            if operation == "assign_specialist_task":
                if case == "artifact" and task["task_ref"] == self.tasks["inline"]["task_ref"]:
                    raise ValueError("native Tasks are not distinct")
                self.tasks[case] = task
            elif (task["task_ref"] != self.tasks[case]["task_ref"]
                  or task["accepted_task_digest"] != self.tasks[case]["accepted_task_digest"]):
                raise ValueError("native task result identity differs")
            if operation == "collect_specialist_task":
                if task.get("content_availability") != "available" or not isinstance(value.get("evidence"), dict):
                    raise ValueError("native complete result unavailable")
                digest(task.get("result_digest"))
                self.tasks[case] = task
                self.collected = value

    def finish(self, case, error=None):
        public_case = getattr(self, "case_prefix", "") + case
        receipt = {"schema": "gul.native-specialist-results/v1", "case": public_case,
                   "outcome": "protocol_failure" if error else "complete",
                   "scope": self.scope, "member": self.member,
                   "task": self.tasks.get(case), "accepted_task_identity": self.accepted.get(case),
                   "collect": getattr(self, "collected", None) if case != "disabled" else None,
                   "release": getattr(self, "release", None) if case == "artifact" else None,
                   "denied": getattr(self, "denied", None) if case == "disabled" else None,
                   "protocol_error": error, "specialist_turns": self.specialist_turns,
                   "tool_calls": self.calls, "response_posts": self.posts, "full_f7_pass": False}
        self.retain("specialist-" + public_case + ".json", receipt)
        self.completed.add(case)
        return {"type": "message", "role": "assistant", "id": "gul-f7-final-" + case,
                "content": [{"type": "output_text", "text": "GUL_GATE_B_FINAL specialist-" + public_case}]}

    def next(self, body):
        self.posts += 1
        if self.posts > 40:
            raise ValueError("native Responses budget exceeded")
        users = [item for item in body.get("input", []) if isinstance(item, dict) and item.get("role") == "user"]
        text = json.dumps(users[-1] if users else {}, ensure_ascii=False)
        if "GUL_F7_TASK_" in text and "GUL_F7_PRIMARY_" not in text:
            self.specialist_turns += 1
            case = "inline" if "GUL_F7_TASK_INLINE" in text else "artifact"
            if self.disabled or self.specialist_turns > 2 or case in getattr(self, "issued", set()):
                raise ValueError("unexpected specialist Turn")
            self.issued = getattr(self, "issued", set()) | {case}
            output = ("GUL_F7_SPECIALIST_INLINE" if case == "inline"
                      else "GUL_F7_SPECIALIST_ARTIFACT:" + "λ" * 600000)
            return {"type": "message", "role": "assistant", "id": "gul-f7-specialist-" + case,
                    "content": [{"type": "output_text", "text": output}]}
        matches = re.findall(r"GUL_F7_PRIMARY_(INLINE|ARTIFACT|DISABLED)", text)
        if len(set(matches)) != 1:
            raise ValueError("Primary case identity missing or ambiguous")
        case = matches[-1].lower()
        if (case == "disabled") != self.disabled or case in self.completed:
            raise ValueError("Primary case differs or was already completed")
        self.active_case = case
        if self.pending:
            self.response(body, case)
        step = self.steps.get(case, 0)
        operations = (["metadata", "status", "prepare_provisioning"] if self.disabled else
                      ["metadata", "status", "prepare_provisioning", "install_provisioning", "spawn_specialist",
                       "prepare_assignment", "assign_specialist_task", "await_specialist_task", "collect_specialist_task"]
                      if case == "inline" else
                      ["prepare_assignment", "assign_specialist_task", "await_specialist_task",
                       "collect_specialist_task", "release_specialist"])
        if step == len(operations):
            return self.finish(case)
        operation = operations[step]
        self.steps[case] = step + 1
        if operation == "metadata":
            return self.call(body, case, operation)
        return self.call(body, case, operation, self.operation_request(case, operation))

    def operation_request(self, case, operation, timeout=120):
        request = {"schema": SEMANTIC, "operation": operation}
        if operation == "status":
            request = bootstrap.STATUS
        elif operation == "prepare_provisioning":
            request = {"schema": PREPARATION, "operation": operation,
                       "role_ref": "observer", "idempotency_key": "gul-f7-install"}
        elif operation == "install_provisioning":
            request.update(sources=self.sources, idempotency_key="gul-f7-install", expected_revision=None)
        else:
            request.update(self.scope)
            if operation == "spawn_specialist":
                request.update(provisioning_ref=self.candidate["provisioning_ref"], role_ref="observer",
                    agent_configuration_digest=self.candidate["agent_configuration_digest"],
                    idempotency_key="gul-f7-spawn", expected_revision=None)
            else:
                request["member_ref"] = self.member["member_ref"]
                task = {"purpose": "research", "brief": "GUL_F7_TASK_" + case.upper(),
                        "contexts": [], "criteria": [], "expected_output": "text"}
                if operation == "prepare_assignment":
                    request = {"schema": PREPARATION, "operation": operation,
                               "member_ref": self.member["member_ref"], "task_body": task,
                               "deadline_seconds": 120, "idempotency_key": "gul-f7-" + case}
                elif operation == "assign_specialist_task":
                    request.update(assignment={"task_body": task, "accepted_task_identity": self.accepted[case],
                                               "deadline_seconds": 120},
                                   idempotency_key="gul-f7-" + case, expected_revision=None)
                elif operation == "release_specialist":
                    request["expected_revision"] = self.member["revision"]
                else:
                    request["task_ref"] = self.tasks[case]["task_ref"]
                    if operation == "await_specialist_task":
                        request["timeout_seconds"] = 120 if timeout is None else timeout
        return request


class QueueProbe(Probe):
    """One Primary Turn observes active A, queued B, then drains both originals."""

    def __init__(self, request):
        super().__init__(request)
        self.case_prefix = "queue-"
        self.order_lock = threading.Lock()
        self.first_entered = threading.Event()
        self.gate = threading.Event()
        self.events = []
        self.issued = set()
        self.failures = []
        self.cursor = 0
        self.last_step = None
        self.request_sha = hashlib.sha256(live.canonical(request)).hexdigest()
        self.waits = {}
        self.ack = None
        self.sequence = [
            ("metadata", "inline", "metadata", None),
            ("status", "inline", "status", None),
            ("provision", "inline", "prepare_provisioning", None),
            ("install", "inline", "install_provisioning", None),
            ("spawn", "inline", "spawn_specialist", None),
            ("prepare-a", "inline", "prepare_assignment", None),
            ("assign-a", "inline", "assign_specialist_task", None),
            ("observe-a", "inline", "await_specialist_task", 0),
            ("prepare-b", "artifact", "prepare_assignment", None),
            ("assign-b", "artifact", "assign_specialist_task", None),
            ("observe-b", "artifact", "await_specialist_task", 0),
            ("await-a", "inline", "await_specialist_task", 120),
            ("collect-a", "inline", "collect_specialist_task", None),
            ("await-b", "artifact", "await_specialist_task", 120),
            ("collect-b", "artifact", "collect_specialist_task", None),
            ("release", "artifact", "release_specialist", None),
        ]

    def retain(self, name, value):
        if name != "specialist-queue-held.json":
            return super().retain(name, value)
        raw = live.canonical(value)
        if len(raw) > LIMIT:
            raise ValueError("queue held proof exceeds bound")
        fd, temporary = tempfile.mkstemp(prefix=".queue-held-", dir=self.request["home"])
        try:
            with os.fdopen(fd, "wb") as output:
                output.write(raw)
                output.flush()
                os.fsync(output.fileno())
            os.link(temporary, pathlib.Path(self.request["home"]) / name)
        finally:
            os.unlink(temporary)

    def note(self, reason):
        with self.order_lock:
            if reason not in self.failures:
                self.failures.append(reason)

    def event(self, kind):
        with self.order_lock:
            self.events.append({"ordinal": len(self.events) + 1, "kind": kind})

    def release_gate(self, reason):
        with self.order_lock:
            if not self.gate.is_set():
                self.events.append({"ordinal": len(self.events) + 1, "kind": "gate-released",
                                    "reason": reason})
                self.gate.set()

    def stop(self):
        if not self.gate.is_set():
            self.note("shutdown_before_queue_release")
        self.release_gate("shutdown")

    def observe_ack(self, budget=120):
        deadline = time.monotonic() + budget
        home = pathlib.Path(self.request["home"])
        while True:
            for name, outcome in (("abort", "aborted"), ("observed", "observed")):
                path = home / ("specialist-queue-" + name + ".json")
                if not os.path.lexists(path):
                    continue
                try:
                    value = live.checked_json(live.private(str(path), False))
                    if (value.get("schema") != "gul.native-queue-observation/v1"
                            or value.get("request_sha256") != self.request_sha
                            or value.get("outcome") != outcome):
                        raise ValueError("queue observation notice differs")
                    if outcome == "observed" and (value.get("scope") != self.scope
                            or value.get("member_ref") != self.member["member_ref"]
                            or value.get("run_ref") != self.member["run_ref"]):
                        raise ValueError("queue observation identity differs")
                except (ValueError, OSError, TypeError, KeyError):
                    self.note("invalid_environment_notice")
                    return
                self.ack = outcome
                if outcome == "aborted":
                    self.note("environment_observation_aborted")
                return
            if time.monotonic() >= deadline:
                self.note("environment_notice_missing")
                return
            time.sleep(0.05)

    def native_turn(self, case):
        with self.order_lock:
            if case in self.issued or len(self.issued) >= 2:
                raise ValueError("queue specialist Turn duplicated")
            self.issued.add(case)
            self.specialist_turns += 1
            kind = "a-entered" if case == "inline" else "b-entered"
            self.events.append({"ordinal": len(self.events) + 1, "kind": kind})
            if case == "inline":
                self.first_entered.set()
            elif not self.gate.is_set():
                self.failures.append("b_started_before_a_gate_release")
        if case == "inline" and not self.gate.wait(timeout=120):
            self.note("a_gate_bound_exceeded")
            self.release_gate("bound")
        return {"type": "message", "role": "assistant", "id": "gul-f7-queue-" + case,
                "content": [{"type": "output_text",
                             "text": "GUL_F7_QUEUE_A" if case == "inline" else "GUL_F7_QUEUE_B"}]}

    def next(self, body):
        with self.order_lock:
            self.posts += 1
            if self.posts > 40:
                raise ValueError("queue Responses budget exceeded")
        users = [item for item in body.get("input", [])
                 if isinstance(item, dict) and item.get("role") == "user"]
        text = json.dumps(users[-1] if users else {}, ensure_ascii=False)
        if "GUL_F7_TASK_" in text and "GUL_F7_PRIMARY_" not in text:
            matches = re.findall(r"GUL_F7_TASK_(INLINE|ARTIFACT)", text)
            if len(set(matches)) != 1:
                raise ValueError("queue native Task marker differs")
            return self.native_turn(matches[0].lower())
        if "GUL_F7_PRIMARY_QUEUE" not in text or self.completed == {"inline", "artifact"}:
            raise ValueError("queue Primary identity differs")
        if self.pending:
            self.response(body, self.pending[0])
            step = self.last_step
            if step == "assign-a":
                # Either arrival order is valid. Do not hold a shared lock here.
                if not self.first_entered.wait(timeout=120):
                    self.note("a_native_entry_missing")
                self.retain("specialist-queue-held.json", {
                    "schema": "gul.native-queue-held/v1", "request_sha256": self.request_sha,
                    "scope": self.scope, "member": self.member, "task": self.tasks["inline"],
                    "first_native_entered": self.first_entered.is_set()})
            elif step in ("observe-a", "observe-b"):
                facts = self.last_response["facts"]
                self.waits[step] = facts
                expected = ("claimed", "dispatching", "running") if step == "observe-a" else ("queued",)
                if (facts.get("wait_timed_out") is not True
                        or facts["task"].get("state") not in expected):
                    self.note(step + "_not_expected_nonterminal")
                if step == "observe-b":
                    self.event("b-queued-observed")
                    self.observe_ack()
                    self.release_gate("queue-observed")
            elif step == "assign-b":
                self.b_assignment = self.last_response["facts"]["task"]
                if self.b_assignment.get("state") != "queued":
                    self.note("b_assignment_not_queued")
            elif step == "collect-a":
                self.finish("inline")
            elif step == "release":
                with self.order_lock:
                    events, failures = list(self.events), list(self.failures)
                self.retain("specialist-queue-order.json", {
                    "schema": "gul.native-queue-order/v1", "request_sha256": self.request_sha,
                    "scope": self.scope, "member_ref": self.member["member_ref"],
                    "task_a": self.tasks["inline"]["task_ref"],
                    "task_b": self.tasks["artifact"]["task_ref"],
                    "assignment_b": self.b_assignment, "observations": self.waits,
                    "environment_observation": self.ack, "events": events, "failures": failures})
                return self.finish("artifact")
        name, case, operation, timeout = self.sequence[self.cursor]
        self.cursor += 1
        self.last_step = name
        self.active_case = case
        request = None if operation == "metadata" else self.operation_request(case, operation, timeout)
        return self.call(body, case, operation, request)
