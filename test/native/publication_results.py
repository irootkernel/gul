"""Finite legacy publication probe; no successor assignment or release operation."""
import hashlib
import json
from pathlib import Path
import re

import live
import loopback
import specialist_bootstrap as bootstrap

CASE = "published-result"
PRIMARY = "GUL_PUBLICATION_PRIMARY"
TASK = "GUL_PUBLICATION_TASK"
FINAL = "GUL_PUBLICATION_FINAL 한글"
TOOL = "dolgorae_orchestration"


def source_hashes():
    root = Path(__file__).resolve().parent
    names = ("publication_results.py", "publication_cleanup.py", "browser_live.py",
             "cleanup.py", "live.py", "group_cleanup.py", "m2_browser.py",
             "loopback.py", "specialist_bootstrap.py")
    return {name: live.digest(root / name) for name in names}


def identifier(value):
    if not isinstance(value, str) or re.fullmatch(r"[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}", value) is None:
        raise ValueError("actual UUIDv7 reference required")
    return value


class PublicationTransport(loopback.Transport):
    def __init__(self, request, approval):
        super().__init__(request)
        self.approval = approval
        self.native_pending = None
        self.tool = None
        self.step = 0
        self.native_calls = 0
        self.specialist_turns = 0
        self.completed = False
        self.operation = None
        self.member = None
        self.task = None
        self.outputs = []
        self.waits = 0
        self.retain("publication-preallocation.json", {
            "schema": "gul.native-publication-preallocation/v1", "approval_sha256": approval,
            "request_sha256": hashlib.sha256(live.canonical(request)).hexdigest(),
            "state": "no_allocation_dispatched"})

    def retain(self, name, value):
        from browser_live import publish
        publish(Path(self.request["home"]) / name, value)

    def invoke(self, body, operation, request=None):
        call_id = "gul-publication-" + str(self.native_calls)
        self.native_calls += 1
        if self.native_calls > 12:
            raise ValueError("publication native call budget exceeded")
        if operation == "metadata":
            code = "text({label:" + json.dumps(call_id) + ",result:ALL_TOOLS.filter(t=>t.name===" + json.dumps(TOOL) + "||t.name===" + json.dumps("mcp__dolgorae__" + TOOL) + ").map(t=>t.name)});"
        else:
            code = "text({label:" + json.dumps(call_id) + ",result:await tools." + self.tool + "(" + json.dumps(request, separators=(",", ":")) + ")});"
        response = bootstrap.Probe.call(self, body, call_id, code)
        if operation == "request_specialist":
            # Persist uncertainty before exposing a possibly dispatched allocation.
            self.retain("publication-allocation-intent.json", {
                "schema": "gul.native-publication-allocation-intent/v1", "approval_sha256": self.approval,
                "request_sha256": hashlib.sha256(live.canonical(self.request)).hexdigest(),
                "native_call_id": call_id, "state": "dispatched_or_unknown"})
        self.native_pending = (operation, call_id)
        return response

    def returned(self, body):
        operation, call_id = self.native_pending
        result = bootstrap.returned(body, call_id,
            lambda raw: self.retain(call_id + "-raw.json", {"label": call_id, "raw": raw}))
        self.native_pending = None
        self.outputs.append({"operation": operation, "result": result})
        if operation == "metadata":
            if not isinstance(result, list) or len(result) != 1 or result[0] not in (TOOL, "mcp__dolgorae__" + TOOL):
                raise ValueError("legacy orchestration tool is missing or ambiguous")
            self.tool = result[0]
            return
        value = bootstrap.decode(result) if isinstance(result, str) else result
        expected = {"request_specialist": "request_specialist_result",
                    "await_specialist_operations": "await_specialist_operations_result",
                    "assign_specialist_task": "assign_specialist_task_result",
                    "await_specialist_tasks": "await_specialist_tasks_result"}
        if not isinstance(value, dict) or value.get("operation") != expected[operation]:
            raise ValueError("correlated legacy orchestration result differs")
        if operation == "request_specialist":
            record = value.get("specialist_operation", {})
            self.operation = identifier(record.get("operation_id"))
            if record.get("role_ref") != "observer" or record.get("state") not in ("requested", "provisioning", "ready") or record.get("safe_error_code") is not None:
                raise ValueError("legacy Specialist request was not admitted")
        elif operation == "await_specialist_operations":
            rows = value.get("operations", [])
            if len(rows) != 1 or value.get("pending") != [] or rows[0].get("operation_id") != self.operation or rows[0].get("state") != "ready" or rows[0].get("role_ref") != "observer" or rows[0].get("safe_error_code") is not None:
                raise ValueError("original Specialist operation did not become ready")
            self.member = identifier(rows[0].get("specialist_run_id"))
        elif operation == "assign_specialist_task":
            if value.get("state") != "accepted" or value.get("target_run_id") != self.member:
                raise ValueError("legacy Task acceptance differs")
            self.task = identifier(value.get("task_id"))
        else:
            rows = value.get("tasks", [])
            if len(rows) != 1 or rows[0].get("task_id") != self.task or rows[0].get("target_run_id") != self.member or rows[0].get("safe_error_code") is not None:
                raise ValueError("legacy Task observation identity differs")
            if rows[0].get("state") == "completed" and value.get("pending") == [] and rows[0].get("result_artifact_ref"):
                self.step = 5
            elif rows[0].get("state") not in ("accepted", "dispatching", "running", "result_publication_pending") or value.get("pending") != [self.task]:
                raise ValueError("legacy Task failed or observation changed")

    def next(self, body):
        users = [item for item in body.get("input", []) if isinstance(item, dict) and item.get("role") == "user"]
        text = json.dumps(users[-1] if users else {}, ensure_ascii=False)
        if TASK in text and PRIMARY not in text:
            self.specialist_turns += 1
            if self.specialist_turns != 1:
                raise ValueError("legacy Specialist executed more than once")
            return {"type": "message", "role": "assistant", "id": "publication-specialist-final",
                    "content": [{"type": "output_text", "text": FINAL}]}
        if PRIMARY not in text or self.completed:
            raise ValueError("unexpected publication Primary prompt")
        if self.native_pending:
            self.returned(body)
        if self.step == 0:
            self.step = 1
            return self.invoke(body, "metadata")
        if self.step == 1:
            self.step = 2
            return self.invoke(body, "request_specialist", {"operation": "request_specialist", "role_ref": "observer",
                "objective": "One bounded read-only publication", "expected_output": ["literal UTF-8 text"],
                "requested_access": "read_only", "deadline_seconds": 120})
        if self.step == 2:
            self.step = 3
            return self.invoke(body, "await_specialist_operations", {"operation": "await_specialist_operations",
                "operation_ids": [self.operation], "return_when": "all", "transport_wait_seconds": 60})
        if self.step == 3:
            self.step = 4
            return self.invoke(body, "assign_specialist_task", {"operation": "assign_specialist_task",
                "target": {"run_id": self.member}, "objective": TASK, "context_refs": [],
                "expected_output": ["literal UTF-8 text"], "execution_intent": "read_only",
                "blocking": False, "deadline_seconds": 120})
        if self.step == 4:
            self.waits += 1
            if self.waits > 3:
                raise ValueError("original Task publication wait budget exhausted")
            return self.invoke(body, "await_specialist_tasks", {"operation": "await_specialist_tasks",
                "task_ids": [self.task], "return_when": "all", "transport_wait_seconds": 60})
        if self.specialist_turns != 1:
            raise ValueError("published Task lacks the one actual Specialist Turn")
        self.completed = True
        self.retain("publication-native-receipt.json", {"schema": "gul.native-publication/v1", "case": CASE,
            "approval_sha256": self.approval, "request_sha256": hashlib.sha256(live.canonical(self.request)).hexdigest(),
            "outcome": "complete", "operation_id": self.operation, "member_run_id": self.member, "task_id": self.task,
            "specialist_turns": self.specialist_turns, "native_tool_calls": self.native_calls,
            "responses_requests": self.calls, "original_outputs": self.outputs,
            "final_byte_length": len(FINAL.encode()), "final_sha256": hashlib.sha256(FINAL.encode()).hexdigest(),
            "full_task_pass": False})
        return {"type": "message", "role": "assistant", "id": "publication-primary-final",
                "content": [{"type": "output_text", "text": "GUL_GATE_B_FINAL GUL_PUBLICATION_PRIMARY_FINAL"}]}

    def responses(self, handler, body):
        with self.lock:
            self.calls += 1
            ordinal = self.calls
        if ordinal > 40:
            raise ValueError("publication Responses budget exhausted")
        self.frames(handler, "publication-response-" + str(ordinal), self.next(body))
