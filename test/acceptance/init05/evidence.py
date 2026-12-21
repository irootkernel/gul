"""Candidate binding, protected-state checks, K5 pins, and portable E27-T5 evidence."""

import base64
import hashlib
import html
import json
import os
from pathlib import Path, PurePosixPath
import pwd
import re
import stat
import struct
import subprocess
from urllib.parse import unquote

ROOT = Path(__file__).resolve().parents[3]
BASE_HEAD = "163ae103c35420143d8c892b9ad39a3de71cd669"
INIT = ROOT / "docs/initiatives/README.md"
ARCHIVE_HEADING = "### 10.5 INIT-05: Resources and Reviews" + "\n"
PROMOTION = ROOT / "evidence/aquarium/E27-T5"
WORK_UNIT = {"kind": "task", "id": "E27-T5"}
SOURCE = {"tool": "gul-init05-acceptance"}
APP = "Gul Candidate.app/Contents/MacOS/gul"
APP_FILES = {APP, "Gul Candidate.app/Contents/Info.plist"}
SCREENSHOT_1440 = "reviews-1440x900-open-panel.png"
SCREENSHOT_390 = "reviews-390x844-open-panel.png"
SCREENSHOTS = {
    SCREENSHOT_1440: (1440, 900),
    SCREENSHOT_390: (390, 844),
}
MEDIA = {name + ".json": "application/json" for name in ("pins", "scenarios", "captures", "checks")}
MEDIA["redacted-logs.txt"] = "text/plain"
for _shot in SCREENSHOTS:
    MEDIA[_shot] = "image/png"

GATES = {
    "make app", "make check", "TestToolReadOnly", "scripts/check-sot.sh",
    "scripts/test-sot.mjs", "git diff --check",
}
CASES = {
    "S1", "S2", "S3", "S4", "S5", "S6",
    "security-privacy", "absence-busy-d50",
}
IMMUTABLE_TREES = (
    "dolgorae-home",
    "gul-app-support",
    "sorage-home-static",
    "haepari-default",
    "project-gul-mulgae",
    "project-mulgae-mulgae",
)
SYSTEM_HAEPARI_TREES = ("haepari-release",)
SYSTEM_SORAGE_TREES = ("sorage-home",)
SORAGE_LIVE_DB_RELS = {
    "state/sorage.sqlite3",
    "state/sorage.sqlite3-wal",
    "state/sorage.sqlite3-shm",
}

# Pinned Gate K5 binaries under .producer-packets/init05-bins/
# Entry: (rel_path, sha256, version, commit, tool)
K5 = {
    "haepari-v0.1.2": (
        "haepari-v0.1.2/haepari",
        "cfd557f6182adcc11bba7e1f132b934aa22363c0c3b37f81937d323a68db4cc5",
        "0.1.2",
        "ddea3fcc4b15371af27aa311af45973462beb067",
        "haepari",
    ),
    "haepari-v0.1.1": (
        "haepari-v0.1.1/haepari",
        "c63794dff088d05e6236d45a42a69ba70cd1b461b315b56a1ad36d7a9bd727d1",
        "0.1.1",
        "cc50d76a3fd1632f985f1c5fc375bc92d99c679a",
        "haepari",
    ),
    "mulgae-epic022": (
        "mulgae-epic022/mulgae",
        "b753b681a2b0cb384d55f96877836285ebc919efef08d629211eee9702d956d0",
        "v0.1.29-0.20261216012435-f7032f490c7c",
        "f7032f490c7ca34f9421efde1ad66be18ef5f466",
        "mulgae",
    ),
    "mulgae-epic021": (
        "mulgae-epic021/mulgae",
        "56f63b4a2ff38741e0ce87f1e43ffa525172d5476465c4f05a884b17ed21adec",
        "v0.1.29",
        "e29db95029840852dcfd7504a7f387709369b451",
        "mulgae",
    ),
    "mulgae-027e31a": (
        "mulgae-027e31a/mulgae",
        "fe52c9af7ce1bceddc2b49ec78d8909032c5d6a1e7f3d8eea4a497fc102f0e10",
        "v0.1.29",
        "027e31ac1ee256d3ebfedda0ca6de9a030236e3e",
        "mulgae",
    ),
}

MULGAE_READS = {
    "runs list": ("mulgae.runs-list/v1", "project", True),
    "status": ("mulgae.run-status/v1", "project", True),
    "inspect": ("mulgae.review-inspection/v1", "project", True),
    "findings": ("mulgae.review-findings/v1", "project", True),
    "read-finding": ("mulgae.finding-content/v1", "project", False),
    "read-report": ("mulgae.report-content/v1", "project", False),
    "context": ("mulgae.project-context/v1", "project", True),
}

HEX = re.compile(r"[0-9a-f]{64}")
SHA = re.compile(r"sha256:[0-9a-f]{64}")
HEAD = re.compile(r"[0-9a-f]{40}")
PNG_SIG = b"\x89PNG\r\n\x1a\n"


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


def png_dimensions(raw):
    require(len(raw) >= 24 and raw[:8] == PNG_SIG and raw[12:16] == b"IHDR", "invalid PNG header")
    width, height = struct.unpack(">II", raw[16:24])
    return width, height


def pinned_bins(directory):
    directory = Path(directory)
    require(directory.is_absolute(), "bins directory must be absolute")
    paths = {}
    for name, (rel_path, expected, _, _, _) in K5.items():
        path = directory / rel_path
        require(path.is_file() and not path.is_symlink() and os.access(path, os.X_OK), f"missing executable {name}")
        require(sha(path) == expected, f"K5 digest mismatch for {name}")
        paths[name] = path.resolve()
    return paths


def check_cli_pins(pins):
    require(set(pins) == set(K5), "incomplete K5 pins")
    for name, (_, hexdigest, version, commit, tool) in K5.items():
        row = pins[name]
        require(
            row["sha256"] == "sha256:" + hexdigest
            and row["version"] == version
            and row["commit"] == commit
            and row["name"] == tool,
            f"K5 pin mismatch for {name}",
        )
    for name in ("mulgae-epic022", "mulgae-epic021"):
        mg = pins[name]
        reads = {row["command"]: row for row in mg["read_schemas"]}
        require(len(reads) == len(mg["read_schemas"]) and set(reads) == set(MULGAE_READS),
                f"{name} read_schemas differ from Gate K5")
        for command, (schema, target, remote) in MULGAE_READS.items():
            entry = reads[command]
            require(entry["schema"] == schema and entry["target"] == target and entry["remote"] is remote,
                    f"{name} read schema differs for {command}")
        require(len(mg["errors"]) == 14, f"{name} error table count differs from Gate K5")
    legacy = pins["mulgae-027e31a"]
    require(legacy.get("read_schemas") == [] and legacy.get("errors") == [],
            "mulgae-027e31a legacy pin differs")


def protected_paths():
    home = Path(pwd.getpwuid(os.getuid()).pw_dir)
    immutable = {
        "dolgorae-home": home / ".dolgorae",
        "gul-app-support": home / "Library/Application Support/Gul",
        "sorage-home-static": home / ".sorage",
        "haepari-default": home / ".haepari",
        "project-gul-mulgae": ROOT / ".mulgae",
        "project-mulgae-mulgae": ROOT.parent / "mulgae" / ".mulgae",
    }
    system_haepari = {
        "haepari-release": home / ".haepari-release",
    }
    system_sorage = {
        "sorage-home": home / ".sorage",
    }
    return immutable, system_haepari, system_sorage


STAT_FIELD_NAMES = (
    "mode", "uid", "gid", "dev", "ino", "nlink", "size", "mtime_ns", "ctime_ns", "flags", "link_target",
)


def _snapshot_map(mapping, *, skip_by_name=None, include_rows=False):
    result = {}
    raw_by_name = {}
    skip_by_name = skip_by_name or {}
    for name, root in mapping.items():
        rows = []
        skip_rels = skip_by_name.get(name, set())

        def visit(path, basis, prefix=""):
            rel = str(path.relative_to(basis))
            if rel in skip_rels:
                return
            try:
                metadata = path.lstat()
            except FileNotFoundError:
                return
            rows.append([
                prefix + rel, metadata.st_mode, metadata.st_uid, metadata.st_gid,
                metadata.st_dev, metadata.st_ino, metadata.st_nlink, metadata.st_size,
                metadata.st_mtime_ns, metadata.st_ctime_ns, getattr(metadata, "st_flags", 0),
            ])
            if stat.S_ISLNK(metadata.st_mode):
                rows[-1].append(os.readlink(path))
            if stat.S_ISDIR(metadata.st_mode):
                try:
                    children = sorted(path.iterdir())
                except FileNotFoundError:
                    return
                for child in children:
                    visit(child, basis, prefix)

        if root.exists() or root.is_symlink():
            visit(root, root)
            resolved = root.resolve()
            if root.is_symlink() and resolved.exists():
                visit(resolved, resolved, "resolved/")
        result[name] = {"exists": bool(rows), "entries": len(rows), "metadata_sha256": digest(encode(rows))}
        if include_rows:
            raw_by_name[name] = {row[0]: tuple(row[1:]) for row in rows}
    return (result, raw_by_name) if include_rows else result


def diff_tree_rows(before_rows, after_rows):
    """Return bounded, path-free metadata diff counts and changed stat-field categories (P1-2)."""
    before_keys = set(before_rows)
    after_keys = set(after_rows)
    added = len(after_keys - before_keys)
    removed = len(before_keys - after_keys)
    changed = 0
    mtime_only = 0
    non_mtime = 0
    categories = set()
    for key in before_keys & after_keys:
        b, a = before_rows[key], after_rows[key]
        if b == a:
            continue
        changed += 1
        entry_fields = set()
        max_len = max(len(b), len(a))
        for idx in range(max_len):
            bv = b[idx] if idx < len(b) else None
            av = a[idx] if idx < len(a) else None
            if bv != av:
                fname = STAT_FIELD_NAMES[idx] if idx < len(STAT_FIELD_NAMES) else f"field_{idx}"
                entry_fields.add(fname)
        categories |= entry_fields
        if entry_fields <= {"mtime_ns", "ctime_ns"}:
            mtime_only += 1
        else:
            non_mtime += 1
    return {
        "before_entry_count": len(before_keys),
        "after_entry_count": len(after_keys),
        "added_entries": added,
        "removed_entries": removed,
        "changed_entries": changed,
        "mtime_only_changes": mtime_only,
        "non_mtime_changes": non_mtime,
        "changed_field_categories": sorted(categories),
        "metadata_changed_during_run": bool(added or removed or changed),
    }


def protected_snapshot(*, with_rows=False):
    immutable, system_haepari, system_sorage = protected_paths()
    imm = _snapshot_map(immutable, skip_by_name={"sorage-home-static": SORAGE_LIVE_DB_RELS})
    if not with_rows:
        return (
            imm,
            _snapshot_map(system_haepari),
            _snapshot_map(system_sorage),
        )
    hp_sum, hp_rows = _snapshot_map(system_haepari, include_rows=True)
    sor_sum, sor_rows = _snapshot_map(system_sorage, include_rows=True)
    return imm, hp_sum, sor_sum, hp_rows, sor_rows


def sandbox_profiles(root):
    immutable, system_haepari, system_sorage = protected_paths()
    all_roots = [*immutable.values(), *system_haepari.values(), *system_sorage.values()]
    paths = {str(path) for logical in all_roots for path in (logical, logical.resolve())}
    profile = "(version 1)\n(allow default)\n(deny file-write* " + " ".join(
        f"(subpath {json.dumps(path, ensure_ascii=False)})" for path in sorted(paths)
    ) + ")\n"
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
            "candidate HEAD changes production files from the E27-T5 base")

    def rows(paths):
        result = []
        for path in paths:
            full = ROOT / path
            require(not full.is_symlink(), "candidate inventory contains a symlink")
            result.append({"path": path, "sha256": sha(full) if full.is_file() else None})
        return result

    inventory = {
        "git_head": head,
        "dirty": dirty,
        "working_diff_sha256": digest(diff)[7:],
        "tracked_changes": rows(tracked),
        "untracked_files": rows(untracked),
        "production_files_changed": sum(production(path) for path in set(tracked + untracked)),
    }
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
            require(
                set(row) == {"path", "sha256"} and path and not parsed.is_absolute()
                and str(parsed) == path and ".." not in parsed.parts and path not in seen
                and ".playwright-cli" not in parsed.parts and not production(path),
                "invalid inventory path",
            )
            require(
                (kind == "tracked_changes" and row["sha256"] is None)
                or HEX.fullmatch(row["sha256"] or ""),
                "invalid inventory digest",
            )
            seen.add(path)
    require(record["dirty"] is bool(seen), "inventory dirty state disagrees with changed paths")
    if not record["tracked_changes"]:
        require(record["working_diff_sha256"] == digest(b"")[7:], "nonempty diff with no tracked changes")


def verify_app(output, inventory):
    manifest_file = output / "package-manifest.json"
    app = json.loads(manifest_file.read_bytes())
    files = {entry["path"]: entry for entry in app["files"]}
    source = app["source"]
    require(
        app["schema"] == "gul.app-package/v1" and app["channel"] == "candidate"
        and app["build_tags"] == ["release"] and source["commit"] == inventory["git_head"]
        and set(files) == APP_FILES and len(app["files"]) == len(APP_FILES)
        and all(source[key] == inventory[key] for key in ("dirty", "working_diff_sha256", "untracked_files")),
        "app package manifest disagrees with the source inventory",
    )
    for relative, row in files.items():
        path = output / relative
        require(
            not path.is_symlink() and sha(path) == row["sha256"]
            and f"{stat.S_IMODE(path.stat().st_mode):04o}" == row["mode"],
            "app package bytes or modes differ",
        )
    return {
        "manifest_sha256": "sha256:" + sha(manifest_file),
        "channel": app["channel"],
        "build_tags": app["build_tags"],
        "files": files,
    }


def redacted(text, private_values=()):
    """Reject private values, host paths, usernames, handles, .mulgae/ URIs, and runtime IDs."""
    os_user = pwd.getpwuid(os.getuid()).pw_name
    raw_values = {value for value in private_values if isinstance(value, str) and value}
    if os_user and len(os_user) >= 3:
        raw_values.add(os_user)
    values = raw_values | {base64.b64encode(value.encode()).decode() for value in raw_values if len(value) >= 8}
    forbidden_patterns = (
        ("scratch_prefix", re.compile(r"gul-e27-|e27h[0-9a-z]|gul-init05\.(?:fixture|ts\.net)|gul-init05-(?:receipt|promotion|verify|smoke)", re.IGNORECASE)),
        ("host_path", re.compile(r"/(?:Users|Volumes|home|private|tmp|opt|etc|Applications|Library|System)/|/var/folders/", re.IGNORECASE)),
        ("mulgae_uri_or_path", re.compile(r"\.mulgae/|mulgae://", re.IGNORECASE)),
        ("haepari_handle_ref", re.compile(r"aq:haepari:lock-request:", re.IGNORECASE)),
        ("file_uri_or_canary", re.compile(r"\bfile://|@gul\.invalid|\bDOLGORAE_ACTOR_TOKEN\b|\bAQUARIUM_CONTEXT\b|\bHAEPARI_LOCK_GRANT\b|\bHAEPARI_PARENT_CONTEXT\b", re.IGNORECASE)),
        ("runtime_id", re.compile(r"\baq:git:(?:repo|worktree):[0-9a-f]{16,}\b|\bws-[A-Za-z0-9_-]{6,}\b", re.IGNORECASE)),
        ("iso_timestamp", re.compile(r"20\d{2}-\d{2}-\d{2}T\d{2}[:_-]\d{2}[:_-]\d{2}")),
        ("token_or_bearer", re.compile(r"\bv1\.[A-Za-z0-9_-]{8,}|sha256:[0-9a-f]{64}:[0-9a-f]{16}\b|(?<![A-Za-z0-9_-])A[Q-Za-f][A-Za-z0-9_-]{64}(?![A-Za-z0-9_-])|\bBearer\s+[A-Za-z0-9._-]{8,}", re.IGNORECASE)),
        ("private_json_key", re.compile(r'"(?:desktopCredential|csrfToken|SetupCredential|DesktopCredential|Cookie|Authorization|grant_id|request_id|request_key|mutation_key|detail_uri|final_artifact_uri|role_report_uris)"\s*:', re.IGNORECASE)),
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
    return {
        "schema": "aquarium.promoted-evidence/v1",
        "purpose": "external-handoff",
        "work_unit": WORK_UNIT,
        "source": SOURCE,
        "target": {
            "capture_kind": "release-app-executable",
            "git_head": head,
            "content_sha256": executable,
        },
        "payloads": [
            {
                "path": (relative / name).as_posix(),
                "media_type": media,
                "sha256": "sha256:" + sha(directory / name),
            }
            for name, media in sorted(MEDIA.items())
        ],
    }


def verify_package(directory, expected_head, *, private_values=(), linked=True, placed=True):
    require(directory.is_dir() and not directory.is_symlink(), "invalid package directory")
    require(HEX.fullmatch(directory.name), "invalid evidence directory slug")
    directory = directory.resolve()
    canonical = PROMOTION / "external-handoff" / directory.name
    require(not placed or directory == canonical, "package is outside the E27-T5 evidence root")
    require({p.name for p in directory.iterdir()} == {*MEDIA, "manifest.json"}, "unexpected evidence files")
    payloads = {}
    for path in directory.iterdir():
        require(path.is_file() and not path.is_symlink() and path.stat().st_size <= 4 * 1024 * 1024,
                "invalid evidence file")
        if path.suffix == ".png":
            raw_bytes = path.read_bytes()
            require(len(raw_bytes) <= 2 * 1024 * 1024, f"screenshot too large: {path.name}")
            width, height = png_dimensions(raw_bytes)
            expected_dims = SCREENSHOTS[path.name]
            require(width >= expected_dims[0] and height >= expected_dims[1] and width % expected_dims[0] == 0 and height % expected_dims[1] == 0,
                    f"screenshot {path.name} dimensions {width}x{height} do not match {expected_dims}")
            payloads[path.name] = {"bytes": len(raw_bytes), "width": width, "height": height, "sha256": "sha256:" + sha(path)}
        else:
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
    require(
        app["channel"] == "candidate" and app["build_tags"] == ["release"] and set(app["files"]) == APP_FILES
        and SHA.fullmatch(app["manifest_sha256"]) and "sha256:" + app["files"][APP]["sha256"] == executable
        and all(
            row["path"] == name and HEX.fullmatch(row["sha256"]) and re.fullmatch(r"0[0-7]{3}", row["mode"])
            for name, row in app["files"].items()
        ),
        "app package binding differs",
    )
    require(
        pins["argv_trace"]["verified_binary_sha256"] == {name: "sha256:" + row[1] for name, row in K5.items()}
        and pins["direct_registrations"] == ["haepari-v0.1.2", "mulgae-epic022"],
        "missing K5 delivery provenance",
    )

    scenarios = payloads["scenarios.json"]
    require(
        scenarios["physical_handset"] == "unverified"
        and scenarios["shared_system_haepari_registration"] == "unverified"
        and scenarios["storage_unavailable_real_fault"] == "verified"
        and scenarios["producers"] == {"dolgorae": "fixture", "providers": "fixture", "serve": "fixture"}
        and set(scenarios["results"]) == CASES
        and all(row["status"] == "passed" and len(row) > 1 for row in scenarios["results"].values()),
        "scenario results are incomplete",
    )
    verify_scenario_facts(scenarios["results"])
    expected_logs = "".join(f"{case} passed\n" for case in scenarios["results"])
    require(payloads["redacted-logs.txt"] == expected_logs, "redacted-logs.txt must contain only '<case> passed' lines")

    captures = payloads["captures.json"]
    checks = payloads["checks.json"]
    areas = {"Settings", "Resources", "Reviews"}
    for surface, kind_prefix in (
        ("desktop", "Candidate.app AX"),
        ("remote", "Chrome remote"),
        ("desktop_browser", "Chrome desktop"),
    ):
        row = captures[surface]
        valid_kind = row["kind"] == kind_prefix or (
            surface == "desktop"
            and checks.get("native_ax_trusted") is False
            and row["kind"] == "gul_test_probe WKWebView"
            and SHA.fullmatch(row["probe_sha256"]) and row["candidate_ax"] == "unverified"
            and row["candidate_native_started"] is True
        )
        require(valid_kind and set(row["areas"]) == areas and all(row["areas"].values()),
                f"missing {surface} observations")
    require(captures["remote"]["viewport"] == [390, 844] and captures["remote"]["desktop_authority"] is False,
            "remote ingress or viewport evidence differs")
    require(captures["desktop_browser"]["viewport"] == [1440, 900] and captures["desktop_browser"]["local_ingress"] is True,
            "desktop browser viewport or local ingress evidence differs")
    for shot_name in SCREENSHOTS:
        require(captures["screenshots"][shot_name]["sha256"] == payloads[shot_name]["sha256"],
                f"screenshot digest mismatch for {shot_name}")
    samples = captures.get("response_samples")
    expected_samples = {
        "haepari_locks_local", "haepari_locks_remote",
        "haepari_jobs_local", "haepari_jobs_remote",
        "haepari_events_local", "haepari_events_remote",
        "mulgae_runs_local", "mulgae_runs_remote",
        "mulgae_status_diag_local", "mulgae_status_diag_remote",
        "mulgae_inspect_local", "mulgae_inspect_remote",
    }
    require(isinstance(samples, dict) and set(samples) == expected_samples,
            "missing §5.5 sanitized response_samples in captures.json")
    for key in ("haepari_locks_local", "haepari_locks_remote", "haepari_jobs_local", "haepari_jobs_remote"):
        require(samples[key].get("handles_present") is False, f"{key} must prove handles_present=false")
    for key in ("haepari_events_local", "haepari_events_remote"):
        require(
            samples[key].get("handles_present") is False
            and samples[key].get("g19_allowlist_valid") is True
            and samples[key].get("event_count", 0) > 0
            and isinstance(samples[key].get("observed_kind_fields"), dict)
            and len(samples[key]["observed_kind_fields"]) > 0,
            f"{key} missing G-19 event field evidence",
        )
    for key in ("mulgae_runs_local", "mulgae_runs_remote", "mulgae_status_diag_local", "mulgae_status_diag_remote", "mulgae_inspect_local", "mulgae_inspect_remote"):
        require(samples[key].get("mulgae_uris_present") is False, f"{key} must prove mulgae_uris_present=false")
    require(
        samples["mulgae_status_diag_local"].get("reasons_message_present") is True
        and samples["mulgae_status_diag_remote"].get("reasons_message_present") is False,
        "diagnostic reasons[].message local-only contrast missing in response_samples",
    )

    require(isinstance(checks.get("native_ax_trusted"), bool), "native_ax_trusted missing from checks.json")
    require(set(checks["commands"]) == GATES and all(type(code) is int and code == 0 for code in checks["commands"].values()),
            "required checks did not all pass")
    cleanup = checks["cleanup"]
    require(
        cleanup["remaining_processes"] == 0
        and cleanup["remaining_sockets"] == 0
        and cleanup["remaining_scratch"] == 0
        and isinstance(cleanup.get("suppressed_eperm_count"), int)
        and cleanup["suppressed_eperm_count"] >= 0
        and 0 < checks["live_seconds"] <= 600,
        "campaign cleanup or time budget differs",
    )
    before, after = checks["protected_before"], checks["protected_after"]
    require(
        before == after and set(before) == set(IMMUTABLE_TREES)
        and all(
            type(row["exists"]) is bool and type(row["entries"]) is int
            and row["entries"] >= 0 and row["exists"] == bool(row["entries"])
            and SHA.fullmatch(row["metadata_sha256"])
            for row in before.values()
        ),
        "protected-tree snapshots differ or are incomplete",
    )
    def _valid_tree_diff(diff, before_entry, after_entry):
        return (
            isinstance(diff, dict)
            and diff.get("before_entry_count") == before_entry["entries"]
            and diff.get("after_entry_count") == after_entry["entries"]
            and all(isinstance(diff.get(k), int) and diff[k] >= 0 for k in ("added_entries", "removed_entries", "changed_entries", "mtime_only_changes", "non_mtime_changes"))
            and isinstance(diff.get("changed_field_categories"), list)
            and all(f in STAT_FIELD_NAMES for f in diff["changed_field_categories"])
            and isinstance(diff.get("metadata_changed_during_run"), bool)
            and diff["metadata_changed_during_run"] == (before_entry != after_entry)
        )

    sys_before, sys_after = checks["system_haepari_before"], checks["system_haepari_after"]
    hp_iso = checks["system_haepari_isolation"]
    require(
        set(sys_before) == set(SYSTEM_HAEPARI_TREES) and set(sys_after) == set(SYSTEM_HAEPARI_TREES)
        and hp_iso["explicit_isolated_haepari_home"] is True
        and hp_iso["gul_seatbelt_write_denied_for_haepari_release"] is True
        and hp_iso["nested_mulgae_runs_unsandboxed_with_isolated_haepari_home"] is True
        and hp_iso["zero_traced_system_haepari_refs"] is True
        and isinstance(hp_iso.get("traced_artifacts_scanned"), int)
        and hp_iso["traced_artifacts_scanned"] > 0
        and isinstance(hp_iso.get("metadata_changed_during_run"), bool)
        and _valid_tree_diff(hp_iso.get("metadata_diff"), sys_before["haepari-release"], sys_after["haepari-release"])
        and hp_iso["metadata_changed_during_run"] == hp_iso["metadata_diff"]["metadata_changed_during_run"],
        "system Haepari isolation evidence incomplete",
    )
    sor_before, sor_after = checks["system_sorage_before"], checks["system_sorage_after"]
    sor_iso = checks["system_sorage_isolation"]
    require(
        set(sor_before) == set(SYSTEM_SORAGE_TREES) and set(sor_after) == set(SYSTEM_SORAGE_TREES)
        and sor_iso["gul_seatbelt_write_denied_for_sorage"] is True
        and sor_iso["zero_sorage_integration"] is True
        and isinstance(sor_iso.get("metadata_changed_during_run"), bool)
        and _valid_tree_diff(sor_iso.get("metadata_diff"), sor_before["sorage-home"], sor_after["sorage-home"])
        and sor_iso["metadata_changed_during_run"] == sor_iso["metadata_diff"]["metadata_changed_during_run"],
        "system Sorage isolation evidence incomplete",
    )
    if linked:
        link = os.path.relpath(canonical / "manifest.json", INIT.parent)
        archive_text = INIT.read_text()
        require(ARCHIVE_HEADING in archive_text, "Initiatives §10.5 archive heading missing")
        section = archive_text.split(ARCHIVE_HEADING, 1)[1].split("\n### ", 1)[0].split("\n## ", 1)[0]
        require(re.search(r"\]\(" + re.escape(link) + r"\)", section), "Initiatives §10.5 manifest link missing")
    return manifest


def verify_scenario_facts(rows):
    s1 = rows["S1"]
    require(
        s1["lock_id"] == "mulgae-review"
        and s1["holder_workspace_mapped"] == "project-a"
        and s1["waiter_workspace_mapped"] == "project-b"
        and s1["local_zero_handles"] is True
        and s1["remote_zero_handles"] is True
        and s1["desktop_ui_verified"] is True
        and s1["remote_ui_verified"] is True,
        "invalid S1 lock contention evidence",
    )
    s2 = rows["S2"]
    require(
        s2["resource_id"] == "e27-local"
        and s2["running_workspace_mapped"] == "project-a"
        and s2["queued_workspace_mapped"] == "project-b"
        and s2["haepari_queued_position"] == 1
        and s2["queue_order_matches_haepari"] is True
        and s2["job_events_allowlisted"] is True
        and s2["desktop_ui_verified"] is True
        and s2["remote_ui_verified"] is True,
        "invalid S2 resource contention evidence",
    )
    s3 = rows["S3"]
    require(
        s3["handover_b_became_holder"] is True
        and s3["marker_advanced_on_handover"] is True
        and s3["restart_epoch_changed"] is True
        and s3["restart_resync_observed"] is True
        and s3["restart_current_observed"] is True
        and s3["post_restart_resources_query_ok"] is True,
        "invalid S3 hand-over / epoch resync evidence",
    )
    s4 = rows["S4"]
    require(
        s4["both_projects_opened"] is True
        and s4["aquarium_json_with_project_root"] is True
        and s4["omitted_count"] >= 1
        and s4["omitted_banner_rendered"] is True
        and s4["ci_decision_advisory_rendered"] is True
        and s4["diagnostic_only_rendered"] is True
        and s4["fb005_desktop_1440_no_overflow"] is True
        and s4["fb005_desktop_1440_findings_page2_loaded"] is True
        and s4["fb005_desktop_1440_content_open"] is True
        and s4["fb005_remote_390_no_overflow"] is True
        and s4["fb005_remote_390_panel_inline"] is True,
        "invalid S4 Reviews / E26-FB-005 evidence",
    )
    s5 = rows["S5"]
    require(
        s5["receipt_verified"] is True
        and s5["pre_terminal_inspect_spawns"] == 0
        and s5["pre_terminal_findings_spawns"] == 0
        and s5["initial_inspect_spawns"] >= 1
        and s5["initial_findings_spawns"] >= 1
        and s5["reload_extra_inspect_spawns"] == 0
        and s5["reload_extra_findings_spawns"] == 0,
        "invalid S5 receipt cache evidence",
    )
    s6 = rows["S6"]
    require(
        s6["epic021_bare_lock_no_context_refs"] is True
        and s6["provisional_join_rendered"] is True
        and s6["unattributed_holder_rendered"] is True,
        "invalid S6 interim join / unattributed evidence",
    )
    sec = rows["security-privacy"]
    require(
        sec["local_handles_leaked"] == 0
        and sec["remote_handles_leaked"] == 0
        and sec["local_mulgae_uris_leaked"] == 0
        and sec["remote_mulgae_uris_leaked"] == 0
        and sec["remote_read_finding_status"] == 403
        and sec["remote_read_report_status"] == 403
        and sec["remote_content_spawns"] == 0
        and sec["local_content_inert"] is True
        and sec["reasons_message_local_only"] is True
        and sec["blocking_haepari_ops_rejected"] is True
        and sec["cadence_status_floor_10s_held"] is True
        and sec["cadence_status_spawns_within_10s"] == 1
        and sec["cadence_status_spawns_after_10s"] == 2
        and isinstance(sec.get("cadence_status_pre_expiry_seconds"), (int, float))
        and 8.0 <= sec["cadence_status_pre_expiry_seconds"] < 10.0
        and sec["cadence_runs_list_floor_30s_held"] is True
        and sec["cadence_runs_list_spawns_within_30s"] == 1
        and sec["cadence_runs_list_spawns_after_30s"] == 2
        and isinstance(sec.get("cadence_runs_list_pre_expiry_seconds"), (int, float))
        and 28.0 <= sec["cadence_runs_list_pre_expiry_seconds"] < 30.0
        and sec["ambient_canaries_stripped"] is True
        and sec["mutation_controls"] == 0
        and sec["mulgae_only_allowed_reads"] is True
        and sec["read_only_source_check"] == "TestToolReadOnly",
        "invalid §5.3 security/privacy evidence",
    )
    ab = rows["absence-busy-d50"]
    require(
        ab["haepari_stopped_resources_unavailable"] is True
        and ab["haepari_stopped_reviews_ok"] is True
        and ab["mulgae_disabled_resources_ok"] is True
        and ab["fb002_mulgae_removed_observed_states"] in (["unavailable", "absent"], ["absent"])
        and ab["fb002_mulgae_removed_resources_ok"] is True
        and ab["d50_dolgorae_disabled_resources_ok"] is True
        and ab["d50_dolgorae_disabled_reviews_ok"] is True
        and ab["d50_dolgorae_disabled_health_code"] == "SETTINGS_HEALTH_CODE_DISABLED"
        and ab["d50_dolgorae_disabled_session_rpc_status"] == 400
        and ab["d50_dolgorae_disabled_session_rpc_code"] == "failed_precondition"
        and ab["d50_dolgorae_disabled_session_rpc_domain_code"] == "ERROR_CODE_PROVIDER_BLOCKED"
        and ab["d50_dolgorae_total_requests_while_disabled"] == 0
        and ab["d50_tools_stopped_dolgorae_ok"] is True
        and ab["d50_tools_stopped_dolgorae_requests_delta"] >= 1
        and ab["d50_tools_stopped_workspaces_ok"] is True
        and ab["mulgae_027e31a_incompatible"] is True
        and ab["haepari_wrong_installation_id_unavailable"] is True
        and ab["haepari_v011_unavailable"] is True
        and ab["transient_busy_queued_read_only"] is True
        and ab["k54_real_storage_unavailable_status"] == 503
        and ab["k54_real_storage_unavailable_code"] == "STORAGE_UNAVAILABLE"
        and ab["k54_real_storage_unavailable_class"] == "unavailable"
        and ab["k54_describe_and_wait_healthy"] is True,
        "invalid §5.4 absence/busy/D50/K5-4 evidence",
    )


def unique_object(pairs):
    obj = {}
    for key, value in pairs:
        require(key not in obj, "duplicate JSON member")
        obj[key] = value
    return obj
