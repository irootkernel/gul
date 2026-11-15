"""C1-only original consultation/delivery custody before infrastructure Stop."""
import hashlib
import os
from pathlib import Path

import collaboration_results as c
import live
from publication_cleanup import validate_terminal
from publication_results import identifier


def primary_runs(request, packet, runs):
    if packet.get("functional_case") != c.CASE or not isinstance(runs, list):
        raise ValueError("closed collaboration cleanup scope required")
    home = Path(request["home"])
    expected = hashlib.sha256(live.canonical(request)).hexdigest()
    approval = packet.get("approval_sha256")
    if not runs or (len(runs) == 1 and runs[0].get("profile") == live.PROFILE):
        markers = ("collaboration-allocation-intents.jsonl", "collaboration-native-receipt.json",
                   "collaboration-identity.json", "collaboration-target-prompt.json")
        if any(os.path.lexists(home / name) for name in markers):
            raise ValueError("allocation dispatched/unknown or peers missing; preserve C1 custody")
        before = live.checked_json(live.private(str(home / "collaboration-preallocation.json"), False))
        if (not approval or before.get("schema") != "gul.native-collaboration-preallocation/v1"
                or before.get("approval_sha256") != approval or before.get("request_sha256") != expected
                or before.get("state") != "no_allocation_dispatched"):
            raise ValueError("explicit current C1 preallocation proof required")
        if runs and (runs[0].get("state") != "closed" or runs[0].get("writer_authority", {}).get("state") != "none"):
            raise ValueError("preallocation Root is not Closed/WriterNone")
        return runs

    def private(name):
        return live.checked_json(live.private(str(home / name), False))
    proof = private("collaboration-native-receipt.json")
    identity = private("collaboration-identity.json")
    terminal = private("collaboration-terminal.json")
    target_prompt = private("collaboration-target-prompt.json")
    if (proof.get("schema") != "gul.native-collaboration/v1" or proof.get("case") != c.CASE
            or proof.get("outcome") != "complete" or proof.get("full_task_pass") is not False
            or proof.get("request_sha256") != expected or proof.get("approval_sha256") != approval or not approval
            or proof.get("specialist_turns") != 2 or not 14 <= proof.get("native_tool_calls", 0) <= 32
            or not 17 <= proof.get("responses_requests", 0) <= 60
            or any(proof.get(name) is not True for name in ("cycle_rejected", "full_result_verified", "acknowledged_redelivery"))
            or proof.get("collaboration_byte_length") != len(c.RESULT.encode())
            or proof.get("collaboration_sha256") != hashlib.sha256(c.RESULT.encode()).hexdigest()
            or proof.get("source_final_byte_length") != len(c.SOURCE_FINAL.encode())
            or proof.get("source_final_sha256") != hashlib.sha256(c.SOURCE_FINAL.encode()).hexdigest()):
        raise ValueError("original completed C1 request/native/delivery proof differs")
    members, operations = proof.get("member_run_ids", []), proof.get("operation_ids", [])
    if len(members) != 2 or len(set(members)) != 2 or len(operations) != 2 or len(set(operations)) != 2:
        raise ValueError("two distinct original operations and peers required")
    for value in (*members, *operations, proof.get("task_id"), proof.get("exchange_id")):
        identifier(value)
    artifact = proof.get("collaboration_artifact_ref")
    if not isinstance(artifact, str) or not artifact:
        raise ValueError("actual consultation artifact missing")
    outputs = proof.get("original_outputs", [])
    if not isinstance(outputs, list) or len(outputs) != proof["native_tool_calls"]:
        raise ValueError("all original native C1 replies required")
    actors = {name: [] for name in ("root", "source", "target")}
    calls = set()
    for row in outputs:
        name, call = row.get("actor"), row.get("call_id")
        if name not in actors or not isinstance(call, str) or not call or call in calls:
            raise ValueError("native actor/call correlation differs")
        calls.add(call)
        actors[name].append((row.get("operation"), c.decode(row.get("result"))))
    root, source, target = (actors[name] for name in ("root", "source", "target"))
    expected_root = ["metadata", "request_specialist", "await_specialist_operations",
                     "request_specialist", "await_specialist_operations", "assign_specialist_task"]
    if ([x[0] for x in root[:6]] != expected_root or not 7 <= len(root) <= 9
            or any(x[0] != "await_specialist_tasks" for x in root[6:])
            or [x[0] for x in source] != ["metadata", "submit_consultation", "collect_collaboration_results",
                                         "read_collaboration_result", "collect_collaboration_results"]
            or [x[0] for x in target] != ["metadata", "submit_consultation"]):
        raise ValueError("original finite C1 call sequence differs")
    for rows, tool in ((root, c.ROOT_TOOL), (source, c.PEER_TOOL), (target, c.PEER_TOOL)):
        if rows[0][1] not in ([tool], ["mcp__dolgorae__" + tool]):
            raise ValueError("original native actor tool advertisement missing")
    for index in range(2):
        requested = root[1 + 2*index][1]
        ready = root[2 + 2*index][1]
        row = requested.get("specialist_operation", {})
        rows = ready.get("operations", [])
        if (requested.get("operation") != "request_specialist_result"
                or row.get("operation_id") != operations[index] or row.get("role_ref") != "observer"
                or row.get("reused") is not False or row.get("safe_error_code") is not None
                or row.get("state") not in ("requested", "provisioning", "ready")
                or ready.get("operation") != "await_specialist_operations_result" or ready.get("pending") != []
                or len(rows) != 1 or rows[0].get("operation_id") != operations[index]
                or rows[0].get("specialist_run_id") != members[index] or rows[0].get("role_ref") != "observer"
                or rows[0].get("state") != "ready" or rows[0].get("reused") is not False
                or rows[0].get("safe_error_code") is not None):
            raise ValueError("original operation to distinct ready peer differs")
    assigned = root[5][1]
    if (assigned.get("operation") != "assign_specialist_task_result" or assigned.get("state") != "accepted"
            or assigned.get("task_id") != proof["task_id"] or assigned.get("target_run_id") != members[0]):
        raise ValueError("original source Task acceptance differs")
    for index, (_, value) in enumerate(root[6:]):
        tasks = value.get("tasks", [])
        if (value.get("operation") != "await_specialist_tasks_result" or len(tasks) != 1
                or tasks[0].get("task_id") != proof["task_id"] or tasks[0].get("target_run_id") != members[0]
                or tasks[0].get("safe_error_code") is not None):
            raise ValueError("original source Task wait changed")
        if index == len(root[6:])-1:
            if tasks[0].get("state") != "completed" or value.get("pending") != [] or not tasks[0].get("result_artifact_ref"):
                raise ValueError("actual source Task not complete")
        elif (tasks[0].get("state") not in ("accepted", "dispatching", "running", "result_publication_pending")
              or value.get("pending") != [proof["task_id"]]):
            raise ValueError("unexpected earlier source Task wait")
    submitted = source[1][1]
    if (submitted.get("operation") != "submit_consultation_result" or submitted.get("state") != "queued"
            or submitted.get("exchange_id") != proof["exchange_id"] or submitted.get("target_run_id") != members[1]):
        raise ValueError("original A to B consultation differs")
    cycle = target[1][1]
    if (cycle.get("operation") != "collaboration_error" or cycle.get("code") != "COLLABORATION_WAIT_CYCLE"
            or cycle.get("retryable") is not False):
        raise ValueError("actual B to A cycle refusal missing")
    for _, value in (source[2], source[4]):
        results = value.get("results", [])
        if (value.get("operation") != "collect_collaboration_results_result" or len(results) != 1
                or results[0].get("exchange_id") != proof["exchange_id"]
                or results[0].get("result_artifact_ref") != artifact
                or results[0].get("execution_state") != "succeeded"
                or results[0].get("delivery_state") != "acknowledged" or results[0].get("safe_error_code") is not None):
            raise ValueError("terminal acknowledged original/redelivery differs")
    read = source[3][1]
    if (read.get("operation") != "read_collaboration_result_result" or read.get("exchange_id") != proof["exchange_id"]
            or read.get("result_artifact_ref") != artifact or read.get("offset") != 0
            or read.get("length") != len(c.RESULT.encode()) or read.get("sha256") != hashlib.sha256(c.RESULT.encode()).hexdigest()
            or read.get("content") != c.RESULT or read.get("truncated") is not False):
        raise ValueError("complete original collaboration bytes differ")
    actual = target_prompt.get("actual_native_consultation", {})
    if (target_prompt.get("request_sha256") != expected or target_prompt.get("approval_sha256") != approval
            or actual.get("exchange_id") != proof["exchange_id"] or actual.get("objective") != c.TARGET
            or actual.get("contexts") != [] or actual.get("expected_output") != ["literal UTF-8 text"]):
        raise ValueError("actual target native consultation prompt differs")
    if (identity.get("schema") != "gul.native-collaboration-inventory/v1"
            or terminal.get("schema") != "gul.native-collaboration-terminal/v1"
            or any(value.get("request_sha256") != expected or value.get("approval_sha256") != approval
                   for value in (identity, terminal))
            or any(value.get("member_run_ids") != members or value.get("operation_ids") != operations
                   or value.get("task_id") != proof["task_id"] or value.get("exchange_id") != proof["exchange_id"]
                   or value.get("child_lifecycle_observed") is not False for value in (identity, terminal))
            or terminal.get("collaboration_artifact_ref") != artifact
            or terminal.get("retirement_authority") != "terminal aggregate"
            or not identity.get("gul_session_id") or terminal.get("gul_session_id") != identity["gul_session_id"]
            or terminal.get("root_run_id") != identity.get("root_run_id")):
        raise ValueError("current C1 identity/terminal proof binding differs")
    root_id = identity.get("root_run_id")
    identifier(root_id)
    if root_id in members or len(runs) != 3 or {x.get("run_id") for x in runs} != {root_id, *members}:
        raise ValueError("complete original three-Run inventory differs")
    initial = identity.get("actual_public_inventory", {})
    if initial.get("ok") is not True or {x.get("run_id") for x in initial.get("data", {}).get("items", [])} != {root_id, *members}:
        raise ValueError("original public peer inventory differs")
    consent = terminal.get("interrupt_consent")
    if type(consent) is not bool or terminal["aggregate"].get("close_intent") != ("SESSION_CLOSE_INTENT_ABORT" if consent else "SESSION_CLOSE_INTENT_COMPLETE"):
        raise ValueError("actual terminal intent differs from selected Close consent")
    validate_terminal(request, terminal, root_id)
    threads = set()
    for row in runs:
        if row["run_id"] == root_id:
            if (row.get("profile") != live.PROFILE or row.get("state") != "closed"
                    or row.get("writer_authority", {}).get("state") != "none"):
                raise ValueError("C1 Root is not Closed/WriterNone")
        else:
            if (row.get("requested_access") != "read-only" or row.get("writer_state") != "none"
                    or not row.get("thread_id") or row["thread_id"] in threads
                    or row.get("instruction_identity", {}).get("schema") != "dolgorae.instructions/v2"):
                raise ValueError("current distinct caller-safe peer identity differs")
            threads.add(row["thread_id"])
    return [row for row in runs if row["run_id"] == root_id]
