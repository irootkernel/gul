"""Public legacy identity/Closed-WriterNone proof before owned infrastructure stop."""
import hashlib
import os
from pathlib import Path

import live
import specialist_bootstrap as bootstrap


def primary_runs(request, packet, runs):
    if packet.get("browser_case") != live.PUBLICATION_CASE or not isinstance(runs, list):
        raise ValueError("closed publication cleanup scope required")
    home = Path(request["home"])
    expected = hashlib.sha256(live.canonical(request)).hexdigest()
    approval = packet.get("browser_approval_sha256")
    if not runs or (len(runs) == 1 and runs[0].get("profile") == live.PROFILE):
        # Shape alone is never evidence that allocation was not dispatched.
        markers = ("publication-allocation-intent.json", "publication-native-receipt.json", "publication-identity.json")
        if any(os.path.lexists(home / name) for name in markers):
            raise ValueError("allocation dispatched/unknown or known member missing; preserve custody")
        before = live.checked_json(live.private(str(home / "publication-preallocation.json"), False))
        if (not approval or before.get("schema") != "gul.native-publication-preallocation/v1"
                or before.get("approval_sha256") != approval or before.get("request_sha256") != expected
                or before.get("state") != "no_allocation_dispatched"):
            raise ValueError("current explicit pre-allocation proof required")
        if runs and (runs[0].get("state") != "closed" or runs[0].get("writer_authority", {}).get("state") != "none"):
            raise ValueError("prepublication Root is not Closed/WriterNone")
        return runs
    proof = live.checked_json(live.private(str(home / "publication-native-receipt.json"), False))
    identity = live.checked_json(live.private(str(home / "publication-identity.json"), False))
    if (proof.get("schema") != "gul.native-publication/v1" or proof.get("outcome") != "complete"
            or proof.get("case") != live.PUBLICATION_CASE or proof.get("request_sha256") != expected
            or proof.get("approval_sha256") != approval or not approval
            or proof.get("specialist_turns") != 1 or proof.get("full_task_pass") is not False
            or identity.get("schema") != "gul.native-publication-inventory/v1"
            or identity.get("request_sha256") != expected or identity.get("approval_sha256") != approval):
        raise ValueError("original publication request/approval/native proof differs")
    outputs = proof.get("original_outputs", [])
    if not isinstance(outputs, list) or not 5 <= len(outputs) <= 12 or len(outputs) != proof.get("native_tool_calls"):
        raise ValueError("original publication native observations missing")
    by_operation = {}
    for row in outputs:
        if not isinstance(row, dict) or row.get("operation") not in ("metadata", "request_specialist", "await_specialist_operations", "assign_specialist_task", "await_specialist_tasks"):
            raise ValueError("unexpected publication native operation")
        result = row.get("result")
        by_operation.setdefault(row["operation"], []).append(bootstrap.decode(result) if isinstance(result, str) else result)
    if any(len(by_operation.get(name, [])) != 1 for name in ("metadata", "request_specialist", "await_specialist_operations", "assign_specialist_task")):
        raise ValueError("publication native allocation/assignment was repeated")
    operation = by_operation["request_specialist"][0].get("specialist_operation", {})
    ready = by_operation["await_specialist_operations"][0]
    assigned = by_operation["assign_specialist_task"][0]
    completed = by_operation.get("await_specialist_tasks", [])[-1]
    members, tasks = ready.get("operations", []), completed.get("tasks", [])
    if (operation.get("operation_id") != proof.get("operation_id") or operation.get("role_ref") != "observer"
            or len(members) != 1 or ready.get("pending") != [] or members[0].get("state") != "ready"
            or members[0].get("operation_id") != proof.get("operation_id")
            or members[0].get("specialist_run_id") != proof.get("member_run_id")
            or assigned.get("state") != "accepted" or assigned.get("task_id") != proof.get("task_id")
            or assigned.get("target_run_id") != proof.get("member_run_id")
            or len(tasks) != 1 or completed.get("pending") != [] or tasks[0].get("state") != "completed"
            or tasks[0].get("task_id") != proof.get("task_id") or tasks[0].get("target_run_id") != proof.get("member_run_id")
            or not tasks[0].get("result_artifact_ref")):
        raise ValueError("actual native publication operation/member/Task correlation differs")
    root, member = identity.get("root_run_id"), proof.get("member_run_id")
    if (not root or not member or root == member or identity.get("member_run_id") != member
            or identity.get("task_id") != proof.get("task_id") or not proof.get("task_id")
            or not identity.get("gul_session_id") or len(runs) != 2
            or {row.get("run_id") for row in runs} != {root, member}):
        raise ValueError("complete publication Root/member inventory differs")
    initial = identity.get("actual_public_inventory", {})
    if (initial.get("ok") is not True
            or {row.get("run_id") for row in initial.get("data", {}).get("items", [])} != {root, member}):
        raise ValueError("original native/public member correlation differs")
    terminal = live.checked_json(live.private(str(home / "publication-terminal.json"), False))
    if (terminal.get("schema") != "gul.native-publication-terminal/v1"
            or terminal.get("request_sha256") != expected or terminal.get("approval_sha256") != approval
            or any(terminal.get(name) != identity.get(name) for name in
                   ("gul_session_id", "root_run_id", "member_run_id", "task_id"))
            or terminal.get("child_lifecycle_observed") is not False
            or terminal.get("retirement_authority") != "terminal aggregate"):
        raise ValueError("original typed terminal proof binding differs")
    validate_terminal(request, terminal, root)
    for row in runs:
        if row["run_id"] == root:
            if (row.get("profile") != live.PROFILE or row.get("state") != "closed"
                    or row.get("writer_authority", {}).get("state") != "none"):
                raise ValueError("publication Root Profile/Closed/WriterNone differs")
        elif (row.get("requested_access") != "read-only" or row.get("writer_state") != "none"
              or not row.get("thread_id") or row.get("instruction_identity", {}).get("schema") != "dolgorae.instructions/v2"):
            raise ValueError("publication caller-safe member identity differs")
    return [row for row in runs if row["run_id"] == root]


def validate_terminal(request, terminal, root):
    """Structural typed terminal proof only; callers retain their case bindings."""
    a, r, w = (terminal.get(name, {}) for name in ("aggregate", "Root", "workspace_writer"))
    primary = a.get("primary_run", {})
    workspace = primary.get("workspace", {})
    complete = (a.get("lifecycle"), a.get("close_intent"), a.get("close_progress")) == (
        "ORCHESTRATED_SESSION_LIFECYCLE_COMPLETED", "SESSION_CLOSE_INTENT_COMPLETE", "SESSION_CLOSE_PROGRESS_COMPLETED")
    aborted = (a.get("lifecycle"), a.get("close_intent"), a.get("close_progress")) == (
        "ORCHESTRATED_SESSION_LIFECYCLE_ABORTED", "SESSION_CLOSE_INTENT_ABORT", "SESSION_CLOSE_PROGRESS_ABORTED")
    if (not (complete or aborted) or not a.get("close_operation_id")
            or a.get("session_id") != root or primary.get("run_id") != root
            or workspace.get("absolute_path") != request["workspace"] or not workspace.get("expected_workspace_id")
            or int(a.get("aggregate_revision", 0)) <= 0 or a.get("source_revision") != a.get("aggregate_revision")
            or not a.get("captured_at") or a.get("availability") != "ORCHESTRATED_SESSION_AVAILABILITY_AVAILABLE"
            or a.get("composition") != "ORCHESTRATED_SESSION_COMPOSITION_STANDALONE_PRIMARY"
            or int(a.get("nonretired_member_count", -1)) != 1
            or any(int(a.get(name, -1)) != 0 for name in ("nonterminal_spawn_count", "pending_approval_count",
                                                        "accepted_unfinished_task_count", "unknown_outcome_task_count"))
            or a.get("recovery_classification") != "RECOVERY_CLASSIFICATION_NONE"
            or a.get("required_action") != "REQUIRED_CLIENT_ACTION_NONE"
            or r.get("run_id") != root or r.get("workspace_id") != workspace["expected_workspace_id"]
            or r.get("lifecycle") != "RUN_LIFECYCLE_CLOSED" or r.get("active_turn") is not None
            or int(r.get("pending_interaction_count", -1)) != 0
            or r.get("writer_authority", {}).get("state") != "WRITER_AUTHORITY_STATE_NONE"
            or r.get("recovery", {}).get("state") != "RECOVERY_STATE_NOT_REQUIRED"
            or w.get("workspace_id") != r.get("workspace_id") or w.get("authority_state") != "WRITER_AUTHORITY_STATE_NONE"
            or w.get("owner_run_id")):
        raise ValueError("typed terminal aggregate/Root/workspace Writer proof differs")
