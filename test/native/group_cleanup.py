"""Closed public identity checks before this group's ordinary Profile teardown."""
import hashlib
from pathlib import Path

import cleanup

import live


def primary_runs(request, runs, approval):
    if not isinstance(runs, list):
        raise ValueError("complete Group Run inventory required")
    if (not isinstance(approval, str) or len(approval) != 64
            or any(char not in "0123456789abcdef" for char in approval)):
        raise ValueError("current approved Group packet required")
    home = Path(request["home"])
    assigned_path = home / "group-assigned.json"
    if not assigned_path.exists():
        if any(row.get("profile") != live.PROFILE or row.get("state") != "closed"
               or row.get("writer_authority", {}).get("state") != "none" for row in runs):
            raise ValueError("untracked Group or live Root prevents fixture cleanup")
        return runs
    assigned = live.checked_json(live.private(str(assigned_path), False))
    capture = live.checked_json(live.private(str(home / "group-capture.json"), False))
    releases = live.checked_json(live.private(str(home / "group-native-releases.json"), False))
    bindings = live.checked_json(live.private(str(home / "group-member-bindings.json"), False))
    group = assigned.get("group", {})
    assignment = group.get("assignment", {})
    root = capture.get("root_run_id")
    scope = assignment.get("scope_ref")
    coverage = group.get("coverage", [])
    workers = {row.get("worker_ref") for row in coverage}
    if (capture.get("schema") != "gul.native-group-capture/v1" or not root
            or assignment.get("scope_kind") != "orchestrated_session" or not scope
            or len(coverage) != 2 or not 1 <= len(workers) <= 2 or None in workers
            or releases.get("schema") != "gul.native-group-releases/v1"
            or releases.get("scope_ref") != scope
            or capture.get("approval_sha256") != approval or releases.get("approval_sha256") != approval
            or capture.get("request_sha256") != hashlib.sha256(live.canonical(request)).hexdigest()
            or bindings.get("schema") != "gul.native-group-member-bindings/v1"
            or bindings.get("approval_sha256") != approval or bindings.get("root_run_id") != root
            or bindings.get("scope_ref") != scope or set(bindings.get("members", {})) != workers):
        raise ValueError("same actual Root/Group/native-release scope required")
    members = releases.get("members", [])
    if (len(members) != len(workers) or {row.get("member_ref") for row in members} != workers
            or len({row.get("run_ref") for row in members}) != len(members)
            or any(row.get("state") != "released" or not row.get("run_ref") or row["run_ref"] == root
                   or bindings["members"].get(row["member_ref"]) != row["run_ref"] for row in members)):
        raise ValueError("every actual Group member needs terminal native release")
    entries = {row["entry_key"]: row for row in assignment.get("entries", [])}
    for source in coverage:
        entry = entries.get(source.get("entry_key"), {})
        for name in ("role_snapshot_digest", "agent_configuration_digest", "accepted_task_digest"):
            if source.get(name) != entry.get(name) or not source.get(name):
                raise ValueError("Group entry identity differs")
    # Validate the original native replies, not only the filtered release summary.
    for index, member in enumerate(members):
        raw = live.checked_json(live.private(str(home / ("group-native-release-" + str(index) + ".json")), False))
        facts = raw.get("facts", {}).get("member", {})
        if (raw.get("schema") != "dolgorae.native-specialist-response/v1"
                or raw.get("operation") != "release_specialist" or raw.get("ok") is not True
                or raw.get("semantic", {}).get("classification") != "Success"
                or raw.get("semantic", {}).get("effect") != "observed"
                or facts.get("scope_kind") != "orchestrated_session" or facts.get("scope_ref") != scope
                or facts.get("role_ref") != "observer"
                or any(facts.get(name) != member.get(name) for name in ("member_ref", "run_ref", "state", "revision"))):
            raise ValueError("actual native release receipt differs")
        sources = [source for source in coverage if source.get("worker_ref") == member["member_ref"]]
        if not sources or any(facts.get(name) != source.get(name) for source in sources
                              for name in ("role_snapshot_digest", "agent_configuration_digest")):
            raise ValueError("released member configuration differs")
    expected = {root} | {row["run_ref"] for row in members}
    if len(runs) != len(expected) or {row.get("run_id") for row in runs} != expected:
        raise ValueError("complete actual Root/member Run inventory differs")
    snapshots = live.checked_json(live.private(str(Path(request["run_root"]) / "public-snapshots.json"), False))
    retained = snapshots["profiles"][live.OBSERVER_PROFILE]
    if retained.get("server_key") != request["qualified_profile_server_key"] or retained.get("canonical_codex_home") != request["observer_codex_home"]:
        raise ValueError("native-installed observer retained binding differs")
    for row in runs:
        if row.get("state") != "closed" or row.get("writer_authority", {}).get("state") != "none":
            raise ValueError("all actual Group Runs must be Closed/WriterNone")
        if row["run_id"] == root:
            if row.get("profile") != live.PROFILE:
                raise ValueError("Root Profile differs")
        elif (row.get("profile") != live.OBSERVER_PROFILE
              or row.get("recovery", {}).get("recorded_server_key") != retained["server_key"]):
            raise ValueError("Group member does not use the native-installed qualified observer binding")
    return [row for row in runs if row["run_id"] == root]


def observer_identity(request, observed, baseline):
    """Verify the retained qualified pair before its ordinary public Stop; never signal it."""
    snapshots = live.checked_json(live.private(str(Path(request["run_root"]) / "public-snapshots.json"), False))
    retained = snapshots["profiles"][live.OBSERVER_PROFILE]
    owner = str(Path(request["home"]) / ".dolgorae" / "profiles" / request["qualified_profile_server_key"])
    if (retained.get("server_key") != request["qualified_profile_server_key"]
            or retained.get("canonical_codex_home") != request["observer_codex_home"]
            or retained.get("derived_launch_cwd") != owner):
        raise ValueError("retained observer launch binding differs")
    scoped = [row for row in observed["data"]["candidates"]
              if row.get("owner_root") == owner or
              (row.get("profile") == live.OBSERVER_PROFILE
               and Path(row.get("owner_root", "/")).is_relative_to(Path(request["home"]) / ".dolgorae"))]
    if any(row.get("verdict") not in ("owned", "absent") for row in scoped):
        raise ValueError("observer census identity is unresolved")
    pair = [row for row in scoped if row["verdict"] == "owned"]
    if not pair:
        return {"physical_absence": True, "processes": [], "signals": []}
    servers = [row for row in pair if row.get("kind") == "profile_server"]
    drainers = [row for row in pair if row.get("kind") == "profile_log_drainer"]
    if (len(pair) != 2 or len(servers) != 1 or len(drainers) != 1
            or any(row.get("profile") != live.OBSERVER_PROFILE or row.get("owner_root") != owner
                   or row.get("run_id") is not None for row in pair)):
        raise ValueError("observer is not exactly the retained idle qualified pair")
    server, drainer = servers[0], drainers[0]
    if not server.get("socket") or server["pid"] == drainer["pid"]:
        raise ValueError("retained observer pair endpoints differ")
    argv = {server["pid"]: retained["normalized_argv"] + ["app-server", "--listen", "unix://" + server["socket"]],
            drainer["pid"]: [request["images"]["h3"]["path"], "__profile-log-drainer", "--root", owner]}
    identities = []
    for row in pair:
        pid, pgid = row.get("pid"), row.get("process_group_id")
        if type(pid) is not int or pid <= 1 or pgid != pid or pid in baseline:
            raise ValueError("observer pair process ownership differs")
        actual = cleanup.identity(pid, pgid, argv[pid])
        if actual is None:
            raise ValueError("observer pair changed during Stop preparation")
        identities.append(actual)
    return {"physical_absence": False, "processes": identities, "signals": []}
