"""Candidate binding, protected-state checks, SANHO_HOME tree digests, and portable E25-T2 evidence."""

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
BASE_HEAD = "ecb1abfaddf6f2d397ec07040909b8d704721800"
INIT = ROOT / "docs/initiatives/README.md"
ARCHIVE_HEADING = "### 10.4 INIT-04: Docs sync and Usage" + "\n"
PROMOTION = ROOT / "evidence/aquarium/E25-T2"
WORK_UNIT = {"kind": "task", "id": "E25-T2"}
SOURCE = {"tool": "gul-init04-acceptance"}
APP = "Gul Candidate.app/Contents/MacOS/gul"
APP_FILES = {APP, "Gul Candidate.app/Contents/Info.plist"}
MEDIA = {name + ".json": "application/json" for name in ("pins", "scenarios", "captures", "checks")}
MEDIA["redacted-logs.txt"] = "text/plain"
GATES = {
    "make app", "make check", "TestToolReadOnly", "scripts/check-sot.sh",
    "scripts/test-sot.mjs", "git diff --check",
}
CASES = {
    "S1", "S2", "S3", "S4", "S5", "S6", "S7",
    "security-privacy", "absence-busy-d50",
}
TREE_NAMES = (".dolgorae", "Gul", ".sanho", ".config/gaebokchi", ".sorage")
K4 = {
    "sanho-epic004": (
        "06cdcb3fce090ed645e5ccd6441f99b24f058357514e76bed4ad43634a348b2c",
        "v0.2.11",
        "sanho",
    ),
    "sanho-v0.2.10": (
        "98d8a987b82a93e81b34fdc9eb25187d1fe1bf7857ef9e4fd664352280c58a27",
        "v0.2.10",
        "sanho",
    ),
    "sanho-dev": (
        "200616675c19e659b9da0e6dea7f285c99d868faab9ff4d2f83f0ddb28052405",
        "v0.2.11-dev.d3dca29",
        "sanho",
    ),
    "gaebokchi-epic016": (
        "017ae27b30cfc5b9aaa2b2e9ddd8b84665408706b9001f4c66a75c79a2eb80e1",
        "v0.1.2",
        "gaebokchi",
    ),
    "gaebokchi-v0.1.1": (
        "9fb792b52a1de7a5de87546811911546a805f05c900a870d9ca640bac62433ff",
        "v0.1.1",
        "gaebokchi",
    ),
}
SANHO_READS = {
    "status": ("sanho.status/v1", "worktree", True),
    "log": ("sanho.log/v1", "worktree", True),
    "preview": ("sanho.preview/v1", "worktree", True),
    "sync --inspect": ("sanho.sync-inspect/v1", "worktree", True),
    "version": ("sanho.version/v1", "none", True),
    "state --all": ("sanho.state/v1", "none", False),
    "show": ("sanho.show/v1", "worktree", False),
}
GAEBOKCHI_ERROR_EXITS = {1, 2, 130, 143}

HEX = re.compile(r"[0-9a-f]{64}")
SHA = re.compile(r"sha256:[0-9a-f]{64}")
HEAD = re.compile(r"[0-9a-f]{40}")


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


def tree_digest(path):
    """Return deterministic byte-for-byte + mode-for-mode digest of a directory tree (including ENOENT)."""
    root = Path(path)
    if not root.exists() and not root.is_symlink():
        rows = [["ENOENT"]]
        return {"exists": False, "entries": 0, "sha256": digest(encode(rows))}
    rows = []

    def visit(node):
        st = node.lstat()
        rel = "." if node == root else str(node.relative_to(root))
        row = [rel, f"{st.st_mode:07o}"]
        if stat.S_ISLNK(st.st_mode):
            row.append("symlink:" + os.readlink(node))
        elif stat.S_ISREG(st.st_mode):
            row.append("file:" + sha(node))
        elif stat.S_ISDIR(st.st_mode):
            row.append("dir")
        else:
            row.append("other")
        rows.append(row)
        if stat.S_ISDIR(st.st_mode):
            for child in sorted(node.iterdir(), key=lambda p: p.name):
                visit(child)

    visit(root)
    return {"exists": True, "entries": len(rows), "sha256": digest(encode(rows))}


def pinned_bins(directory):
    directory = Path(directory)
    require(directory.is_absolute(), "bins directory must be absolute")
    paths = {}
    for name, (expected, _, _) in K4.items():
        path = directory / name
        require(path.is_file() and not path.is_symlink() and os.access(path, os.X_OK), f"missing executable {name}")
        require(sha(path) == expected, f"K4 digest mismatch for {name}")
        paths[name] = path.resolve()
    return paths


def check_cli_pins(pins):
    require(set(pins) == set(K4), "incomplete K4 pins")
    for name, (hexdigest, version, tool) in K4.items():
        row = pins[name]
        require(row["sha256"] == "sha256:" + hexdigest and row["version"] == version and row["name"] == tool,
                f"K4 pin mismatch for {name}")
    sanho = pins["sanho-epic004"]
    require(sanho["observation_reads_hardened"] is True, "sanho-epic004 must declare observation_reads_hardened=true")
    reads = {row["command"]: row for row in sanho["read_schemas"]}
    require(len(reads) == len(sanho["read_schemas"]) and set(reads) == set(SANHO_READS),
            "sanho-epic004 read_schemas differ from Gate K4")
    for command, (schema, target, remote) in SANHO_READS.items():
        entry = reads[command]
        require(entry["schema"] == schema and entry["target"] == target and entry["remote"] is remote,
                f"sanho-epic004 read schema differs for {command}")
    require(len(sanho["errors"]) == 18
            and [row["code"] for row in sanho["errors"] if row["retryable"]] == ["registry_lock_timeout"],
            "sanho-epic004 error table differs from Gate K4")
    sanho_legacy = pins["sanho-v0.2.10"]
    require(sanho_legacy.get("observation_reads_hardened") is False
            and sanho_legacy.get("read_schemas") == [] and sanho_legacy.get("errors") == [],
            "sanho-v0.2.10 fallback pin differs")
    sanho_dev = pins["sanho-dev"]
    require("-dev" in sanho_dev["version"] and sanho_dev.get("observation_reads_hardened") is True,
            "sanho-dev pin differs")
    gb = pins["gaebokchi-epic016"]
    require(len(gb["read_schemas"]) == 1, "gaebokchi-epic016 read_schemas count differs")
    gb_read = gb["read_schemas"][0]
    require(gb_read["command"] == "" and gb_read["schema"] == "gaebokchi.usage-snapshot/v1"
            and gb_read["remote"] is True and gb_read["target"] == "none"
            and gb_read["class"] == "read_with_effect" and gb_read["effects"] == ["provider-network"],
            "gaebokchi-epic016 read schema differs from Gate K4")
    require(len(gb["errors"]) == 4 and {row["exit_code"] for row in gb["errors"]} == GAEBOKCHI_ERROR_EXITS,
            "gaebokchi-epic016 error table differs from Gate K4")
    gb_legacy = pins["gaebokchi-v0.1.1"]
    require(gb_legacy.get("read_schemas") == [] and gb_legacy.get("errors") == [],
            "gaebokchi-v0.1.1 legacy pin differs")


def protected_paths():
    home = Path(pwd.getpwuid(os.getuid()).pw_dir)
    return {
        ".dolgorae": home / ".dolgorae",
        "Gul": home / "Library/Application Support/Gul",
        ".sanho": home / ".sanho",
        ".config/gaebokchi": home / ".config/gaebokchi",
        ".sorage": home / ".sorage",
    }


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
    profiles = {"fixture": root / "fixture.sb", "gul": root / "gul.sb"}
    for file in profiles.values():
        file.write_text(profile)
    return profiles


def git(*args):
    return subprocess.check_output(["/usr/bin/git", *args], cwd=ROOT, timeout=30)


def names(raw):
    return sorted(os.fsdecode(item) for item in raw.split(b"\0") if item)


def production(path):
    return path.startswith(("cmd/", "internal/", "api/", "frontend/"))


def source_inventory(expected_head, allow_dirty):
    head = git("rev-parse", "HEAD").decode().strip()
    require(head == expected_head, "unexpected candidate HEAD")
    diff = git("diff", "--binary", "--no-ext-diff", "--no-textconv", "HEAD", "--")
    require(not git("diff", "--name-only", "--diff-filter=U", "-z"), "unmerged candidate paths")
    for scope in ((), ("--cached",)):
        require(not git("diff", *scope, "--name-only", "-z", "--", "cmd/", "internal/", "api/", "frontend/"),
                "index or worktree changes production files")
    tracked = names(git("diff", "--no-renames", "--name-only", "-z", "HEAD", "--"))
    untracked = names(git("ls-files", "--others", "--exclude-standard", "-z"))
    dirty = bool(diff or untracked)
    require(allow_dirty or not dirty, "dirty candidate requires --allow-dirty")
    require(not git("diff", "--name-only", BASE_HEAD, "HEAD", "--", "cmd/", "internal/", "api/", "frontend/"),
            "candidate HEAD changes production files from the E25-T2 base")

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
                    and ".playwright-cli" not in parsed.parts and not production(path), "invalid inventory path")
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
    """Reject private values, host paths, usernames, timestamps, and runtime IDs after nested decoding."""
    os_user = pwd.getpwuid(os.getuid()).pw_name
    raw_values = {value for value in private_values if isinstance(value, str) and value}
    if os_user and len(os_user) >= 3:
        raw_values.add(os_user)
    values = raw_values | {base64.b64encode(value.encode()).decode() for value in raw_values if len(value) >= 8}
    forbidden_patterns = (
        ("scratch_prefix", re.compile(r"gul-e25-|gul-init04\.(?:fixture|ts\.net)|gul-init04-(?:receipt|promotion|verify|smoke)", re.IGNORECASE)),
        ("host_path", re.compile(r"/(?:Users|Volumes|home|private|tmp|opt|etc|Applications|Library|System)/|/var/folders/", re.IGNORECASE)),
        ("file_uri_or_canary", re.compile(r"\bfile://|@gul\.invalid|\bDOLGORAE_ACTOR_TOKEN\b|\bAQUARIUM_CONTEXT\b", re.IGNORECASE)),
        ("runtime_id", re.compile(r"\baq:git:worktree:[0-9a-f]{16,}\b|\bws-[A-Za-z0-9_-]{6,}\b", re.IGNORECASE)),
        ("iso_timestamp", re.compile(r"20\d{2}-\d{2}-\d{2}T\d{2}[:_-]\d{2}[:_-]\d{2}")),
        ("token_or_bearer", re.compile(r"\bv1\.[A-Za-z0-9_-]{8,}|sha256:[0-9a-f]{64}:[0-9a-f]{16}\b|(?<![A-Za-z0-9_-])A[Q-Za-f][A-Za-z0-9_-]{64}(?![A-Za-z0-9_-])|\bBearer\s+[A-Za-z0-9._-]{8,}", re.IGNORECASE)),
        ("private_json_key", re.compile(r'"(?:desktopCredential|csrfToken|SetupCredential|DesktopCredential|Cookie|Authorization|actor_email|workspace_id)"\s*:', re.IGNORECASE)),
    )
    unicode_escape = re.compile(r"\\u([a-fA-F0-9]{4})")
    while True:
        for name, pattern in forbidden_patterns:
            require(not pattern.search(text), f"private evidence pattern matched: {name}")
        for value in values:
            require(value not in text, "private evidence value present")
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
    require(not placed or directory == canonical, "package is outside the E25-T2 evidence root")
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
    require(pins["argv_trace"]["verified_binary_sha256"] == {name: "sha256:" + row[0] for name, row in K4.items()}
            and pins["direct_registrations"] == ["sanho-epic004", "gaebokchi-epic016"],
            "missing CLI delivery provenance")
    scenarios = payloads["scenarios.json"]
    require(scenarios["physical_handset"] == "unverified"
            and scenarios["producers"] == {"dolgorae": "fixture", "providers": "fixture", "serve": "fixture"}
            and set(scenarios["results"]) == CASES
            and all(row["status"] == "passed" and len(row) > 1 for row in scenarios["results"].values()),
            "scenario results are incomplete")
    verify_scenario_facts(scenarios["results"])
    expected_logs = "".join(f"{case} passed\n" for case in scenarios["results"])
    require(payloads["redacted-logs.txt"] == expected_logs, "redacted-logs.txt must contain only '<case> passed' lines")
    captures = payloads["captures.json"]
    areas = {"Settings", "DocsSync", "Usage"}
    for surface, kind in (("desktop", "Candidate.app AX"), ("remote", "Chrome 158 remote"),
                          ("desktop_browser", "Chrome 158 desktop")):
        row = captures[surface]
        valid_kind = row["kind"] == kind or (surface == "desktop" and row["kind"] == "gul_test_probe WKWebView"
                    and SHA.fullmatch(row["probe_sha256"]) and row["candidate_ax"] == "unverified"
                    and row["candidate_native_started"] is True)
        require(valid_kind and set(row["areas"]) == areas and all(row["areas"].values()),
                f"missing {surface} observations")
    require(captures["remote"]["viewport"] == [390, 844] and captures["remote"]["desktop_authority"] is False,
            "remote ingress or viewport evidence differs")
    require(captures["desktop_browser"]["viewport"] == [1440, 900], "desktop browser viewport evidence differs")
    checks = payloads["checks.json"]
    require(set(checks["commands"]) == GATES and all(type(code) is int and code == 0 for code in checks["commands"].values()),
            "required checks did not all pass")
    require(checks["cleanup"] == {"remaining_processes": 0, "remaining_sockets": 0, "remaining_scratch": 0}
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
        require(ARCHIVE_HEADING in archive_text, "Initiatives §10.4 archive heading missing")
        section = archive_text.split(ARCHIVE_HEADING, 1)[1].split("\n### ", 1)[0].split("\n## ", 1)[0]
        require(re.search(r"\]\(" + re.escape(link) + r"\)", section), "Initiatives §10.4 manifest link missing")
    return manifest


def verify_scenario_facts(rows):
    s1 = rows["S1"]
    require(s1["epic004_probe"] == ["version", "--contract", "--json"]
            and s1["epic004_target_flag"] == "-C"
            and s1["epic004_neutral_cwd"] is True
            and s1["epic004_polling_enabled"] is True
            and s1["epic004_show_rejected"] is True
            and s1["legacy_probes"] == [["version", "--contract", "--json"], ["version", "--json"]]
            and s1["legacy_polling_enabled"] is False
            and s1["legacy_cwd_target"] is True
            and s1["dev_status"] == 409 and s1["dev_code"] == "incompatible" and s1["dev_reads"] == 0
            and s1["malformed_status"] == 409 and s1["malformed_code"] == "incompatible" and s1["malformed_reads"] == 0,
            "invalid S1 Sanho handshake evidence")
    s2 = rows["S2"]
    require(set(s2["worktrees"]) == {"main", "behind", "ahead", "unknown", "blocked", "never-fetched"}
            and set(s2["positive_ui_worktrees"]) == {"main", "behind", "ahead"}
            and s2["behind_ahead_only_when_known"] is True
            and s2["age_only_when_fetched_ever"] is True
            and s2["head_only_when_not_empty"] is True
            and s2["blocked_verdict"] == "sync_required"
            and s2["blocked_conflict_visible"] is True
            and s2["siblings_healthy"] is True,
            "invalid S2 Docs sync view evidence")
    s3 = rows["S3"]
    require(s3["epic004_ui_watch_observed"] is True
            and s3["epic004_age_tick_polled"] is True
            and s3["epic004_focused_interval_ge_13_5s"] is True
            and s3["epic004_age_only_suppressed"] is True
            and s3["epic004_unfocused_skipped_15s"] is True
            and s3["epic004_change_emitted_update"] is True
            and s3["epic004_hidden_zero_polls"] is True
            and s3["epic004_hidden_focus_204"] is True
            and s3["epic004_hidden_past_60s_unfocused"] is True
            and s3["epic004_hidden_resumed"] is True
            and s3["epic004_hidden_trigger"] in {"native_visibilitychange", "tab_switch_visibility_dispatch"}
            and s3["epic004_degraded_backoff_verified"] is True
            and s3["epic004_degraded_backoff_resumed"] is True
            and s3["legacy_watch_status"] == 400
            and s3["legacy_background_reads"] == 0
            and s3["legacy_explicit_utc_rendered"] is True,
            "invalid S3 Sanho polling evidence")
    s4 = rows["S4"]
    cases = s4["cases"]
    require(set(cases) == {"missing_dir", "wrong_mode", "corrupt_registry_backup",
                           "corrupt_registry_unreadable", "registry_lock_timeout"},
            "incomplete S4 SANHO_HOME cases")
    for name, entry in cases.items():
        require(SHA.fullmatch(entry["before_sha256"]) and entry["before_sha256"] == entry["after_sha256"]
                and entry["unchanged"] is True, f"S4 SANHO_HOME digest mismatch in {name}")
    require(cases["missing_dir"]["exists"] is False
            and cases["wrong_mode"]["dir_mode"] == "0755"
            and cases["corrupt_registry_backup"]["siblings_status"] == {"known": True, "reason": "registry_backup"}
            and cases["corrupt_registry_unreadable"]["siblings_status"] == {"known": False, "reason": "registry_unreadable"}
            and cases["registry_lock_timeout"]["siblings_status"] == {"known": False, "reason": "registry_lock_timeout"},
            "invalid S4 SANHO_HOME case facts")
    s5 = rows["S5"]
    require(s5["legacy_v011_status"] == 409 and s5["legacy_v011_code"] == "incompatible"
            and s5["legacy_v011_provider_calls"] == 0
            and s5["cold_snapshot_empty"] is True and s5["cold_provider_calls"] == 0
            and s5["remote_refresh_status"] == 200
            and s5["period_rendered"] is True and s5["reset_at_rendered"] is True
            and s5["null_reset_at_omitted_wire"] is True and s5["null_reset_at_omitted_dom"] is True
            and s5["absent_period_rendered"] is True
            and s5["absent_period_synthetic"] is True
            and s5["cooldown_status"] == 429 and s5["cooldown_code"] == "usage_cooldown"
            and s5["fetched_at_matches_snapshot"] is True and s5["cooldown_provider_calls"] == 0,
            "invalid S5 Usage view evidence")
    s6 = rows["S6"]
    require(s6["native_grok_ok_zero"] is True
            and s6["wire_status"] == "not_measured"
            and s6["wire_percent_omitted"] is True
            and s6["rendered_not_measured"] is True,
            "invalid S6 Grok zero D36 evidence")
    s7 = rows["S7"]
    require(s7["sigint_exit"] == 130 and s7["sigint_grok_ok"] is True and s7["sigint_codex_cancelled"] is True
            and s7["sigterm_exit"] == 143 and s7["sigterm_grok_ok"] is True
            and s7["sigterm_codex_cancelled"] is True and s7["sigterm_ui_rendered"] is True
            and s7["sigterm_grace_exit"] == 143 and s7["sigterm_grace_state"] == "timeout"
            and s7["sigterm_grace_observed_at_advanced"] is True
            and s7["sigterm_grace_grok_ok"] is True and s7["sigterm_grace_codex_cancelled"] is True
            and s7["nodoc_deadline_state"] == "timeout"
            and s7["nodoc_prior_snapshot_retained"] is True
            and s7["nodoc_prior_observed_at_retained"] is True
            and s7["nodoc_sigterm_exit"] == 143 and s7["nodoc_sigterm_state"] == "cancelled"
            and s7["nodoc_sigterm_synthetic"] is True
            and s7["nodoc_sigterm_prior_retained"] is True
            and s7["nodoc_sigterm_prior_observed_at_retained"] is True,
            "invalid S7 interruption/deadline R2-23 evidence")
    sec = rows["security-privacy"]
    require(sec["sanho_refresh_flags"] == 0 and sec["sanho_mutating_calls"] == 0
            and sec["mutation_controls"] == 0 and sec["git_optional_locks_zero"] is True
            and sec["git_indexes_unchanged"] is True and sec["gaebokchi_env_strict"] is True
            and sec["ambient_canaries_stripped"] is True and sec["native_privacy_canaries_present"] is True
            and sec["remote_privacy_samples"] > 0 and sec["untrusted_escaped_wire"] is True
            and sec["untrusted_inert_dom"] is True and sec["health_probe_only_version_json"] is True
            and sec["read_only_source_check"] == "TestToolReadOnly",
            "invalid §5.3 security/privacy evidence")
    ab = rows["absence-busy-d50"]
    require(ab["sanho_removed_usage_ok"] is True and ab["sanho_disabled_usage_ok"] is True
            and ab["gaebokchi_removed_docs_ok"] is True and ab["gaebokchi_disabled_docs_ok"] is True
            and ab["subdirectory_not_in_workspace"] is True and ab["unmanaged_not_in_workspace"] is True
            and ab["usage_busy_status"] == 429 and ab["usage_busy_code"] == "busy" and ab["usage_max_in_flight"] == 1
            and ab["dolgorae_disabled_docs_ok"] is True and ab["dolgorae_disabled_usage_ok"] is True
            and ab["dolgorae_absent_docs_ok"] is True and ab["dolgorae_absent_usage_ok"] is True
            and ab["dolgorae_auto_starts"] == 0,
            "invalid §5.4 absence/busy/R2-25/D50 evidence")


def unique_object(pairs):
    obj = {}
    for key, value in pairs:
        require(key not in obj, "duplicate JSON member")
        obj[key] = value
    return obj
