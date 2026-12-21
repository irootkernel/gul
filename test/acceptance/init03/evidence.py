"""Candidate binding, protected-state checks and the portable evidence format."""

import base64
import hashlib
import html
import json
import os
from pathlib import Path, PurePosixPath
import pwd
import re
import stat
import subprocess
from urllib.parse import unquote

ROOT = Path(__file__).resolve().parents[3]
BASE_HEAD = "4be26955e03853aeb933de1ab77d7103d02dfda5"
INIT = ROOT / "docs/initiatives/README.md"
ARCHIVE_HEADING = "### 10.3 INIT-03: Workflows and Checks" + "\n"
PROMOTION = ROOT / "evidence/aquarium/E23-T4"
WORK_UNIT = {"kind": "task", "id": "E23-T4"}
SOURCE = {"tool": "gul-init03-acceptance"}
APP = "Gul Candidate.app/Contents/MacOS/gul"
APP_FILES = {APP, "Gul Candidate.app/Contents/Info.plist"}
MEDIA = {name + ".json": "application/json" for name in ("pins", "scenarios", "captures", "checks")}
MEDIA["redacted-logs.txt"] = "text/plain"
GATES = {
    "make app", "make check", "TestToolReadOnly", "scripts/check-sot.sh",
    "scripts/test-sot.mjs", "git diff --check",
}
CASES = {
    "S1", "S2", "S3", "S4", "S5", "S6", "S7", "S8", "remote-read-only", "remote-privacy",
    "gaori-v0.1.20", "gaori-obsrv005", "gaori-unknown-major", "podway-removed",
    "gaori-removed", "both-removed", "busy", "haeryong-stopped", "dolgorae-disabled", "dolgorae-absent",
}
TREE_NAMES = ("Gul", "Haeryong", ".dolgorae", ".sorage", ".haepari")
K3 = {
    "podway-panel": (
        "0526c49568071d3b82412b8e7a28937fdc6b485e765cd3cbbeb6e4d5b63bc727", "v0.2.19",
        "sha256:59ac63a58840bf78726d8c4b5e33318344a06b2ed09bdea00e275e797a8a90af",
    ),
    "podway-v0.2.19": (
        "03d8817bec6969c53c739acfefe36978d2334478b268d67897357c08c428eab4", "v0.2.19",
        "sha256:5adf1b330eadafaf6f5e72f3741d0289c76a6d1753fb39a88ee0fd3ccae0c5ea",
    ),
    "gaori-obsrv006": ("1212df7a28bcbf949410691d062966044e6c3192514945c6b1233f1380a85de1", "v0.2.0", None),
    "gaori-obsrv005": ("4583d287b8892aa68ed2482cace76d13d036f711933d7d90dd2767c45b5e6392", "v0.1.21", None),
    "gaori-v0.1.20": ("6f9b60e12d8903b971e9e75ea9ab6a8aea695dae955c35bd2801080e82023360", "v0.1.20", None),
}
GAORI_READS = {
    "config check", "excerpt", "parsers catalog", "parsers detect", "parsers list",
    "runs estimate", "runs list", "runs show", "runs stats",
}
# PANEL may advertise extra producer reads. These are Gul's required bindings.
PODWAY_READS = {
    ("session.status", "status --compact"): "scoped-compact-status-result/v1",
    ("session.observe", "observe"): "observation-result/v8",
    ("history.dag", "history dag"): "successor-history-dag-result/v1",
    ("history.attempts", "history attempts"): "successor-history-attempts-result/v1",
    ("history.blockers", "history blockers"): "successor-history-blockers-result/v1",
    ("history.goal_revisions", "history goal-revisions"): "successor-goal-revision-history-result/v1",
    ("history.item", "history item"): "successor-history-item-result/v1",
    ("group.list", "group list"): "successor-group-list-result/v1",
    ("group.show", "group show"): "successor-group-show-result/v1",
    ("group.prior_work", "group prior-work"): "successor-history-prior-work-result/v1",
    ("session.archive_list", "archive list --limit"): "session-archive-list-result/v3",
    ("session.archive_show", "archive show"): "successor-session-archive-show-result/v1",
}



def require(condition, message):
    if not condition:
        raise ValueError(message)


def encode(value):
    return (json.dumps(value, ensure_ascii=True, sort_keys=True, indent=2) + "\n").encode()


def sha(path):
    with Path(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def pinned_bins(directory):
    directory = Path(directory)
    require(directory.is_absolute(), "bins directory must be absolute")
    paths = {}
    for name, (expected, _, _) in K3.items():
        path = directory / name
        require(path.is_file() and not path.is_symlink() and os.access(path, os.X_OK), f"missing executable {name}")
        require(sha(path) == expected, f"K3 digest mismatch for {name}")
        paths[name] = path.resolve()
    return paths


def check_cli_pins(pins):
    require(set(pins) == set(K3), "incomplete K3 pins")
    for name, (hexdigest, version, contract) in K3.items():
        row = pins[name]
        require(row["sha256"] == "sha256:" + hexdigest and row["version"] == version, f"K3 pin mismatch for {name}")
        if contract:
            require(row["contract_manifest_digest"] == contract, f"Podway contract pin mismatch for {name}")
    panel = pins["podway-panel"]["read_schemas"]
    bindings = {(row["route"], row["command"]): row for row in panel}
    require(len(bindings) == len(panel) and all(row["target"] in {"none", "worktree"} for row in panel)
            and PODWAY_READS.keys() <= bindings.keys(), "PANEL read routes or targets differ")
    for binding, schema in PODWAY_READS.items():
        entry = bindings[binding]
        selected = {variant["schema"] for variant in entry["variants"] if variant["selector_value"] in (None, 2)}
        require("podway." + schema in selected and entry["target"] == "worktree"
                and entry["remote"] is (binding[1] != "history item"), "PANEL selected read schema differs")
    gaori = pins["gaori-obsrv006"]
    require(len(gaori["read_schemas"]) == 9 and {row["command"] for row in gaori["read_schemas"]} == GAORI_READS
            and all(row["schema"] == "gaori." + row["command"].replace(" ", "-") + "/v1"
                    for row in gaori["read_schemas"])
            and next(row for row in gaori["read_schemas"] if row["command"] == "parsers detect")["remote"] is False,
            "Gaori OBSRV-006 declarations differ from Gate K3")
    require(len(gaori["errors"]) == 14 and [row["code"] for row in gaori["errors"] if row["retryable"]]
            == ["publish_in_progress"], "Gaori OBSRV-006 error table differs from Gate K3")


def protected_paths():
    home = Path(pwd.getpwuid(os.getuid()).pw_dir)
    return {name: home / ("Library/Application Support" if not name.startswith(".") else "") / name
            for name in TREE_NAMES}


def protected_snapshot():
    result = {}
    for name, root in protected_paths().items():
        rows = []

        def visit(path, basis, prefix=""):
            metadata = path.lstat()
            rows.append([prefix + str(path.relative_to(basis)), metadata.st_mode, metadata.st_uid, metadata.st_gid,
                         metadata.st_dev, metadata.st_ino, metadata.st_nlink, metadata.st_size,
                         metadata.st_mtime_ns, metadata.st_ctime_ns, getattr(metadata, "st_flags", 0)])
            if stat.S_ISLNK(metadata.st_mode):
                rows[-1].append(os.readlink(path))
            if stat.S_ISDIR(metadata.st_mode):
                for child in sorted(path.iterdir()):
                    visit(child, basis, prefix)

        if root.exists() or root.is_symlink():
            visit(root, root)
            resolved = root.resolve()
            if root.is_symlink() and resolved.exists():
                visit(resolved, resolved, "resolved/")
        result[name] = {"exists": bool(rows), "entries": len(rows), "metadata_sha256": digest(encode(rows))}
    return result


def sandbox_profiles(root):
    paths = {str(path) for logical in protected_paths().values() for path in (logical, logical.resolve())}
    profile = "(version 1)\n(allow default)\n(deny file-write* " + " ".join(
        f"(subpath {json.dumps(path, ensure_ascii=False)})" for path in sorted(paths)) + ")\n"
    deny_raw = '(deny file-read-data (regex #"\\.raw\\.log$"))\n'
    profiles = {"fixture": root / "fixture.sb", "gul": root / "gul.sb"}
    for name, file in profiles.items():
        file.write_text(profile + (deny_raw if name == "gul" else ""))
    return profiles


def git(*args):
    return subprocess.check_output(["/usr/bin/git", *args], cwd=ROOT, timeout=30)


def names(raw):
    return sorted(os.fsdecode(item) for item in raw.split(b"\0") if item)


def production(path):
    return path.startswith(("internal/", "cmd/", "frontend/src/"))


def source_inventory(expected_head, allow_dirty):
    head = git("rev-parse", "HEAD").decode().strip()
    require(head == expected_head, "unexpected candidate HEAD")
    diff = git("diff", "--binary", "--no-ext-diff", "--no-textconv", "HEAD", "--")
    require(not git("diff", "--name-only", "--diff-filter=U", "-z"), "unmerged candidate paths")
    for scope in ((), ("--cached",)):
        require(not git("diff", *scope, "--name-only", "-z", "--", "internal/", "cmd/", "frontend/src/"),
                "index or worktree changes production files")
    tracked = names(git("diff", "--no-renames", "--name-only", "-z", "HEAD", "--"))
    untracked = names(git("ls-files", "--others", "--exclude-standard", "-z"))
    dirty = bool(diff or untracked)
    require(allow_dirty or not dirty, "dirty candidate requires --allow-dirty")
    require(not git("diff", "--name-only", BASE_HEAD, "HEAD", "--", "internal/", "cmd/", "frontend/src/"),
            "candidate HEAD changes production files from the E23-T4 base")

    def rows(paths):
        result = []
        for path in paths:
            full = ROOT / path
            require(not full.is_symlink(), "candidate inventory contains a symlink")
            result.append({"path": path, "sha256": sha(full) if full.is_file() else None})
        return result

    inventory = {"git_head": head, "dirty": dirty, "working_diff_sha256": digest(diff)[7:],
                 "tracked_changes": rows(tracked), "untracked_files": rows(untracked),
                 "production_files_changed": sum(production(path) for path in set(tracked + untracked))}
    verify_inventory(inventory, expected_head)
    return inventory


HEX = re.compile(r"[0-9a-f]{64}")
SHA = re.compile(r"sha256:[0-9a-f]{64}")
HEAD = re.compile(r"[0-9a-f]{40}")


def verify_inventory(record, expected_head):
    require(HEAD.fullmatch(expected_head) and record["git_head"] == expected_head, "inventory HEAD mismatch")
    require(HEX.fullmatch(record["working_diff_sha256"]), "invalid working diff digest")
    require(record["production_files_changed"] == 0, "production inventory differs")
    seen = set()
    for kind in ("tracked_changes", "untracked_files"):
        for row in record[kind]:
            path = row["path"]
            parsed = PurePosixPath(path)
            require(set(row) == {"path", "sha256"} and path and not parsed.is_absolute()
                    and str(parsed) == path and ".." not in parsed.parts and path not in seen
                    and not production(path), "invalid inventory path")
            require((kind == "tracked_changes" and row["sha256"] is None)
                    or HEX.fullmatch(row["sha256"] or ""), "invalid inventory digest")
            seen.add(path)
    require(record["dirty"] is bool(seen), "inventory dirty state disagrees with changed paths")
    if not record["tracked_changes"]:
        require(record["working_diff_sha256"] == digest(b"")[7:], "nonempty diff with no tracked changes")


def verify_app(output, inventory):
    manifest_file = output / "package-manifest.json"
    app = json.loads(manifest_file.read_bytes())
    files = {entry["path"]: entry for entry in app["files"]}
    source = app["source"]
    require(app["schema"] == "gul.app-package/v1" and app["channel"] == "candidate"
            and app["build_tags"] == ["release"] and source["commit"] == inventory["git_head"]
            and set(files) == APP_FILES and len(app["files"]) == len(APP_FILES)
            and all(source[key] == inventory[key] for key in ("dirty", "working_diff_sha256", "untracked_files")),
            "app package manifest disagrees with the source inventory")
    for relative, row in files.items():
        path = output / relative
        require(not path.is_symlink() and sha(path) == row["sha256"]
                and f"{stat.S_IMODE(path.stat().st_mode):04o}" == row["mode"], "app package bytes or modes differ")
    return {"manifest_sha256": "sha256:" + sha(manifest_file), "channel": app["channel"],
            "build_tags": app["build_tags"], "files": files}


def redacted(text, private_values=()):
    """Reject private values after decoding nested URL, HTML and JSON escapes."""
    raw_values = {value for value in private_values if isinstance(value, str) and value}
    values = raw_values | {base64.b64encode(value.encode()).decode() for value in raw_values if len(value) >= 8}
    forbidden = re.compile(
        r"gul-e23-|/(?:Users|Volumes|home|private|tmp|opt|etc|Applications|Library|System)/|/var/folders/|"
        r"\bv1\.[A-Za-z0-9_-]{8,}|sha256:[0-9a-f]{64}:[0-9a-f]{16}\b|"
        r"(?<![A-Za-z0-9_-])A[Q-Za-f][A-Za-z0-9_-]{64}(?![A-Za-z0-9_-])|"
        r"\b(?:pwpt|pwp|pwpage)[._:-][A-Za-z0-9_-]{8,}|(?:aq:podway:)?page-token:[A-Za-z0-9_.:-]{8,}|"
        r'"(?:next_page_token|page_token|desktopCredential|csrfToken|SetupCredential|DesktopCredential|Cookie|Authorization)"\s*:',
        re.IGNORECASE,
    )
    unicode_escape = re.compile(r"\\u([a-fA-F0-9]{4})")
    while True:
        require(not forbidden.search(text) and not any(value in text for value in values), "private evidence value")
        decoded = html.unescape(unquote(unicode_escape.sub(lambda m: chr(int(m[1], 16)), text.replace(r"\/", "/"))))
        if decoded == text:
            return
        text = decoded


def manifest_for(relative, directory, head, executable):
    return {"schema": "aquarium.promoted-evidence/v1", "purpose": "external-handoff", "work_unit": WORK_UNIT,
            "source": SOURCE, "target": {"capture_kind": "release-app-executable", "git_head": head,
                                         "content_sha256": executable},
            "payloads": [{"path": (relative / name).as_posix(), "media_type": media,
                          "sha256": "sha256:" + sha(directory / name)} for name, media in sorted(MEDIA.items())]}


def verify_package(directory, expected_head, *, private_values=(), linked=True, placed=True):
    require(directory.is_dir() and not directory.is_symlink(), "invalid package directory")
    require(HEX.fullmatch(directory.name), "invalid evidence directory slug")
    directory = directory.resolve()
    canonical = PROMOTION / "external-handoff" / directory.name
    require(not placed or directory == canonical, "package is outside the E23-T4 evidence root")
    require({p.name for p in directory.iterdir()} == {*MEDIA, "manifest.json"}, "unexpected evidence files")
    payloads = {}
    for path in directory.iterdir():
        require(path.is_file() and not path.is_symlink() and path.stat().st_size <= 4 * 1024 * 1024,
                "invalid evidence file")
        raw = path.read_text(encoding="utf-8")
        redacted(raw, private_values)
        payloads[path.name] = json.loads(raw, object_pairs_hook=unique_object) if path.suffix == ".json" else raw
    pins = payloads["pins.json"]
    executable = "sha256:" + directory.name
    relative = canonical.relative_to(ROOT)
    manifest = payloads["manifest.json"]
    expected = manifest_for(relative, directory, expected_head, executable)
    require(manifest == expected, "manifest target, schema, work unit, or payload hashes differ")
    require(pins["candidate_sha256"] == executable and pins["git_head"] == expected_head, "candidate pins differ")
    verify_inventory(pins["source"], expected_head)
    check_cli_pins(pins["cli"])
    app = pins["app"]
    require(app["channel"] == "candidate" and app["build_tags"] == ["release"] and set(app["files"]) == APP_FILES
            and SHA.fullmatch(app["manifest_sha256"]) and "sha256:" + app["files"][APP]["sha256"] == executable
            and all(row["path"] == name and HEX.fullmatch(row["sha256"]) and re.fullmatch(r"0[0-7]{3}", row["mode"])
                    for name, row in app["files"].items()), "app package binding differs")
    require(pins["argv_trace"]["verified_binary_sha256"] == {name: "sha256:" + row[0] for name, row in K3.items()}
            and pins["direct_registrations"] == ["podway-panel", "gaori-obsrv006"], "missing CLI delivery provenance")
    scenarios = payloads["scenarios.json"]
    require(scenarios["physical_handset"] == "unverified"
            and scenarios["producers"] == {"dolgorae": "fixture", "haeryong": "fixture"}
            and set(scenarios["results"]) == CASES
            and all(row["status"] == "passed" and len(row) > 1 for row in scenarios["results"].values()),
            "scenario results are incomplete")
    verify_scenario_facts(scenarios["results"])
    captures = payloads["captures.json"]
    areas = {"Settings", "Workspaces", "Workflows", "Checks"}
    for surface, kind in (("desktop", "Candidate.app AX"), ("remote", "Chrome 158 remote")):
        row = captures[surface]
        valid_kind = row["kind"] == kind or (surface == "desktop" and row["kind"] == "gul_test_probe WKWebView"
                    and SHA.fullmatch(row["probe_sha256"]) and row["candidate_ax"] == "unverified"
                    and row["candidate_native_started"] is True)
        require(valid_kind and set(row["areas"]) == areas and all(row["areas"].values()),
                f"missing {surface} observations")
    require(captures["remote"]["viewport"] == [390, 844] and captures["remote"]["desktop_authority"] is False,
            "remote ingress or viewport evidence differs")
    checks = payloads["checks.json"]
    require(set(checks["commands"]) == GATES and all(type(code) is int and code == 0 for code in checks["commands"].values()),
            "required checks did not all pass")
    require(checks["cleanup"] == {"remaining_processes": 0, "remaining_scratch": 0, "open_files": 0}
            and 0 < checks["live_seconds"] <= 600, "campaign cleanup or time budget differs")
    before, after = checks["protected_before"], checks["protected_after"]
    require(before == after and set(before) == set(TREE_NAMES)
            and all(type(row["exists"]) is bool and type(row["entries"]) is int
                    and row["entries"] >= 0 and row["exists"] == bool(row["entries"])
                    and SHA.fullmatch(row["metadata_sha256"]) for row in before.values()),
            "protected-tree snapshots differ or are incomplete")
    if linked:
        link = os.path.relpath(canonical / "manifest.json", INIT.parent)
        archive_text = INIT.read_text()
        require(ARCHIVE_HEADING in archive_text, "Initiatives §10.3 archive heading missing")
        section = archive_text.split(ARCHIVE_HEADING, 1)[1].split("\n### ", 1)[0].split("\n## ", 1)[0]
        require(re.search(r"\]\(" + re.escape(link) + r"\)", section), "Initiatives §10.3 manifest link missing")
    return manifest


def verify_scenario_facts(rows):
    s1 = rows["S1"]
    require(s1["panel_probes"] == ["--identity", "--read-schemas"] and s1["legacy_probes"] == ["--identity"]
            and s1["invalid_handshakes"] == 2 and s1["invalid_read_dispatches"] == 0
            and s1["panel_archive_schema"] == "podway.session-archive-list-result/v3"
            and s1["legacy_generation"] == 2 and s1["adopted_revision_delta"] == 1
            and s1["config_changes"] == ["revision", "tools.podway.pin.value"]
            and s1["panel_digest"] == K3["podway-panel"][2] and s1["legacy_digest"] == K3["podway-v0.2.19"][2],
            "invalid S1 handshake and adoption evidence")
    require(rows["S2"]["states"] == {"active": "current", "idle": "empty", "foreign": "target_incompatible"}
            and rows["S2"]["mismatch"] == "WORKSPACE_CONTRACT_MISMATCH", "invalid S2 worktree states")
    s3 = rows["S3"]
    require(s3["producer_pages"] >= 2 and SHA.fullmatch(s3["projection_sha256"])
            and SHA.fullmatch(s3["definition_digest"]) and s3["nodes"] >= 130 and s3["edges"] > s3["nodes"]
            and [(move["from"], move["to"]) for move in s3["cursor_moves"]] == [("first", "second"), ("second", "review")]
            and all(0 <= move["seconds"] <= 12 for move in s3["cursor_moves"]), "invalid S3 cursor or graph evidence")
    archive = rows["S4"]["archive"]
    require(archive["pages"] == [32, 1] and archive["total"] == 33 and archive["duplicates"] == 0
            and archive["truncation_notice"] is False and rows["S4"]["item_metadata"] is True
            and all(count > 0 for count in rows["S4"]["history_totals"].values()), "invalid S4 retained history evidence")
    for case, state in (("S5", "passed"), ("S6", "abandoned")):
        row = rows[case]
        require(row["producer_state"] == state and row["same_attempt"] is True
                and row["non_authoritative_running"] is True and row["after_observed_at"] > row["before_observed_at"]
                and row["check_held_when_abandoned"] is (case == "S6"), "invalid Gaori liveness evidence")
    s7 = rows["S7"]
    require(s7["pre_action_reads"] == 0 and s7["explicit_reads"] == 1 and s7["escaped"] is True
            and s7["verification"] == "verified" and s7["redaction_configured"] is False
            and s7["tamper_status"] == 502 and s7["stale_attempt_status"] == 409 and s7["raw_logs_mode_000"] > 0
            and SHA.fullmatch(s7["excerpt_sha256"]) and SHA.fullmatch(s7["rerun_excerpt_sha256"])
            and s7["excerpt_sha256"] != s7["rerun_excerpt_sha256"] and s7["read_only_source_check"] == "TestToolReadOnly",
            "invalid S7 excerpt evidence")
    require(rows["S8"]["code"] == "config_not_found" and rows["S8"]["configured_run_count"] == 0,
            "invalid S8 configuration evidence")
    for case in ("gaori-v0.1.20", "gaori-obsrv005", "gaori-unknown-major"):
        row = rows[case]
        require(row["http_status"] == 409 and row["code"] == "incompatible"
                and row["cli_reads"] == row["empty_state_displays"] == 0 and row["pin_accepts_major_2"] is True,
                "invalid incompatible Gaori evidence")
    policy = rows["remote-read-only"]
    require(policy["forbidden_dispatches"] == policy["forbidden_argv"] == policy["mutation_controls"] == 0
            and policy["denied_operations"] == 5 and policy["traced_calls"] > 0
            and policy["http_rejections"] == {"history item": 403, "complete": 400, "parsers detect": 400,
                                                "run": 400, "cancel": 400}
            and policy["external_output_visible"] is False and rows["remote-privacy"]["observed_remote_samples"] > 0,
            "invalid remote policy evidence")
    for case, removed in (("podway-removed", ["podway"]), ("gaori-removed", ["gaori"]),
                          ("both-removed", ["podway", "gaori"])):
        row = rows[case]
        require(row["removed"] == removed and row["workspaces"] is True and row["library_renderer"] is True
                and row["dolgorae"] == {"created": 1, "submitted": 1, "approved": 1, "closed": 1, "history_read": True},
                "invalid CLI removal evidence")
    for case in ("haeryong-stopped", "dolgorae-disabled", "dolgorae-absent"):
        row = rows[case]
        require(row["workflows"] is True and row["checks"] is True and row["auto_starts"] == 0,
                "invalid D50 reverse isolation evidence")
    busy = rows["busy"]
    require(busy["health"] == "busy" and busy["max_in_flight"] == 1 and 0 < busy["held_seconds"] < 26
            and busy["concurrent_invoke"] == 200 and busy["watch_recovered"] is True, "invalid busy evidence")


def unique_object(pairs):
    obj = {}
    for key, value in pairs:
        require(key not in obj, "duplicate JSON member")
        obj[key] = value
    return obj
