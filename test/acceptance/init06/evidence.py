"""Candidate binding, protected-state checks, K6 pins, Parity Record, and portable E29-T3 evidence."""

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
BASE_HEAD = "bdddc71cc99ce936cb0f79aa33656a5f62333bbb"
INIT = ROOT / "docs/initiatives/README.md"
ARCHIVE_HEADING = "### 10.6 INIT-06: Handoffs and Memos" + "\n"
PROMOTION = ROOT / "evidence/aquarium/E29-T3"
WORK_UNIT = {"kind": "task", "id": "E29-T3"}
SOURCE = {"tool": "gul-init06-acceptance"}
APP = "Gul Candidate.app/Contents/MacOS/gul"
APP_FILES = {APP, "Gul Candidate.app/Contents/Info.plist"}

MEDIA = {
    "pins.json": "application/json",
    "scenarios.json": "application/json",
    "captures.json": "application/json",
    "checks.json": "application/json",
    "parity-record.json": "application/json",
    "parity-record.md": "text/markdown",
    "redacted-logs.txt": "text/plain",
}

GATES = {
    "make app",
    "make check",
    "TestSoragePoliciesAndEvents",
    "scripts/check-sot.sh",
    "scripts/test-sot.mjs",
    "git diff --check",
}

CASES = {
    "S1",
    "S2",
    "S3",
    "S4",
    "S5",
    "S6",
    "S7",
    "security-privacy",
    "absence-d50",
}

IMMUTABLE_TREES = (
    "dolgorae-home",
    "gul-app-support",
    "sorage-home-config",
    "haepari-default",
    "project-gul-mulgae",
)
SYSTEM_HAEPARI_TREES = ("haepari-release",)
SYSTEM_SORAGE_TREES = ("sorage-home",)

# Pinned Gate K6 artifacts under .producer-packets/init06-bins/
# Entry: (rel_path, sha256, executable_bool, description)
K6 = {
    "sorage-epic026": (
        "sorage-epic026/sorage",
        "1ee60019e3ecc781985eec30134c861ffb74d916eeed920fba0f1888dc86c2e1",
        True,
        "Sorage EPIC-026 Gate K6 binary (runtime v0.1.6, candidate 0b618df8, closeout e6e8c312)",
    ),
    "sorage-epic026-openapi": (
        "sorage-epic026/openapi-v1.json",
        "3e2aa9ae68f786d6859cb24ce8ea0a64914e5029e5bb82b0696ce6f8f7ff5c3e",
        False,
        "Sorage EPIC-026 OpenAPI 3.1 contract",
    ),
    "sorage-epic026-operations": (
        "sorage-epic026/aquarium-operations.json",
        "81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922",
        False,
        "Sorage EPIC-026 operation manifest (74 ops, 39 remote, 76 static errors)",
    ),
    "sorage-epic026-describe": (
        "sorage-epic026/aquarium-describe.json",
        "6bdbf818ab2cbab7e89a4da9ff87e4b90d65522a7ee90aed686185cf343cafc6",
        False,
        "Sorage EPIC-026 describe golden",
    ),
    "sorage-v0.1.6": (
        "sorage-v0.1.6/sorage",
        "31e2a3ec197b03ce4c3f99779cd271c7482d78e1e0da3169d3ffc074b595b228",
        True,
        "Pre-EPIC-026 Sorage v0.1.6 negative fail-closed check binary",
    ),
}

K6_CANDIDATE_COMMIT = "0b618df81d582d7a250f0e0065b1252dd816d101"
K6_CLOSEOUT_COMMIT = "e6e8c312eab0a6a1e2418de982a38deeb0e0cb0e"
K6_CONTRACT_DIGEST = "sha256:3e2aa9ae68f786d6859cb24ce8ea0a64914e5029e5bb82b0696ce6f8f7ff5c3e"
K6_MANIFEST_DIGEST = "sha256:81cd77c5fb7f7ee951e402bdc811617f009991447720c54148b55df979e84922"

EXPECTED_JOURNEY_IDS = [f"J-{idx:02d}" for idx in range(1, 15)]
VALID_JOURNEY_VERDICTS = {
    "PASS",
    "DISPOSITION_CLI_MCP_AGENT",
    "DISPOSITION_CLI_LOCAL",
    "DISPOSITION_ADMIN_CONFIG_AND_CLI",
    "SUPERSEDED_BY_GUL_UDS_SERVICE_PROFILE",
}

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


def pinned_bins(directory):
    directory = Path(directory)
    require(directory.is_absolute(), "bins directory must be absolute")
    paths = {}
    for name, (rel_path, expected, is_exec, _) in K6.items():
        path = directory / rel_path
        require(path.is_file() and not path.is_symlink(), f"missing K6 artifact {name}")
        if is_exec:
            require(os.access(path, os.X_OK), f"K6 binary not executable: {name}")
        require(sha(path) == expected, f"K6 digest mismatch for {name}")
        paths[name] = path.resolve()
    return paths


def check_k6_pins(pins):
    require(set(pins) == set(K6), "incomplete K6 pins")
    for name, (_, hexdigest, _, _) in K6.items():
        row = pins[name]
        require(row["sha256"] == "sha256:" + hexdigest, f"K6 pin digest mismatch for {name}")
    epic = pins["sorage-epic026"]
    require(
        epic["name"] == "sorage"
        and epic["version"] in ("0.1.6", "v0.1.6")
        and epic["candidate_commit"] == K6_CANDIDATE_COMMIT
        and epic["closeout_commit"] == K6_CLOSEOUT_COMMIT,
        "sorage-epic026 binary pin metadata differs",
    )
    ops = pins["sorage-epic026-operations"]
    require(
        ops["operation_count"] == 74
        and ops["remote_count"] == 39
        and ops["error_count"] == 76,
        "sorage-epic026 operation manifest counts differ from Gate K6",
    )
    desc = pins["sorage-epic026-describe"]
    require(
        desc["schema"] == "aquarium.describe/v1"
        and desc["peer_check"] == "path-permissions"
        and desc["contract_digest"] == K6_CONTRACT_DIGEST
        and set(desc["capabilities"]) >= {"handoffs", "memos", "channels.read"},
        "sorage-epic026 describe golden differs from Gate K6",
    )
    v16 = pins["sorage-v0.1.6"]
    require(v16["name"] == "sorage" and v16["version"] in ("0.1.6", "v0.1.6"), "sorage-v0.1.6 pin differs")


def protected_paths():
    home = Path(pwd.getpwuid(os.getuid()).pw_dir)
    immutable = {
        "dolgorae-home": home / ".dolgorae",
        "gul-app-support": home / "Library/Application Support/Gul",
        "sorage-home-config": home / ".sorage" / "config.yaml",
        "haepari-default": home / ".haepari",
        "project-gul-mulgae": ROOT / ".mulgae",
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


def _snapshot_map(mapping, *, include_rows=False):
    result = {}
    raw_by_name = {}
    for name, root in mapping.items():
        rows = []

        def visit(path, basis, prefix=""):
            rel = "." if path == basis else str(path.relative_to(basis))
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
    """Return bounded, path-free metadata diff counts and changed stat-field categories."""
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
    imm = _snapshot_map(immutable)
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
    canary = root / "seatbelt-deny-canary"
    canary.mkdir(mode=0o700, exist_ok=True)
    all_roots = [*immutable.values(), *system_haepari.values(), *system_sorage.values(), canary]
    paths = {str(path) for logical in all_roots for path in (logical, logical.resolve())}
    profile = "(version 1)\n(allow default)\n(deny file-write* " + " ".join(
        f"(subpath {json.dumps(path, ensure_ascii=False)})" for path in sorted(paths)
    ) + ")\n"
    profiles = {"fixture": root / "fixture.sb", "gul": root / "gul.sb"}
    for file in profiles.values():
        file.write_text(profile)
    profiles["canary"] = canary
    return profiles


def verify_seatbelt_denial(profile_path, canary_dir):
    immutable, system_haepari, system_sorage = protected_paths()
    text = Path(profile_path).read_text()
    require("(deny file-write*" in text, "seatbelt profile missing deny file-write* clause")

    def covers(roots):
        for logical in roots:
            for form in (logical, logical.resolve()):
                clause = f"(subpath {json.dumps(str(form), ensure_ascii=False)})"
                if clause not in text:
                    return False
        return True

    covers_immutable = covers(immutable.values())
    covers_haepari = covers(system_haepari.values())
    covers_sorage = covers(system_sorage.values())
    covers_canary = covers([canary_dir])
    require(
        covers_immutable and covers_haepari and covers_sorage and covers_canary,
        "seatbelt profile missing logical or resolved protected subpath",
    )
    probe = canary_dir / "seatbelt-write-probe.txt"
    if probe.exists():
        probe.unlink()
    proc = subprocess.run(
        ["/usr/bin/sandbox-exec", "-f", str(profile_path), "/bin/sh", "-c", 'printf x > "$1"', "_", str(probe)],
        capture_output=True,
        timeout=15,
    )
    canary_denied = proc.returncode != 0 and not probe.exists()
    require(canary_denied, "seatbelt canary write probe was not denied")
    return {
        "canary_write_denied": canary_denied,
        "profile_covers_haepari_release": covers_haepari,
        "profile_covers_sorage_home": covers_sorage,
        "profile_covers_all_protected_roots": covers_immutable and covers_haepari and covers_sorage and covers_canary,
    }


def git(*args):
    return subprocess.check_output(["/usr/bin/git", *args], cwd=ROOT, timeout=30)


def names(raw):
    return sorted(os.fsdecode(item) for item in raw.split(b"\0") if item)


def production(path):
    if not path.startswith(("cmd/", "internal/", "api/", "frontend/")):
        return False
    if path.endswith(("_test.go", ".test.ts", ".test.tsx", ".test.mjs")):
        return False
    return True


def source_inventory(expected_head, allow_dirty):
    head = git("rev-parse", "HEAD").decode().strip()
    require(head == expected_head, "unexpected candidate HEAD")
    diff = git("diff", "--binary", "--no-ext-diff", "--no-textconv", "HEAD", "--")
    require(not git("diff", "--name-only", "--diff-filter=U", "-z"), "unmerged candidate paths")
    for scope in ((), ("--cached",)):
        changed = names(git("diff", *scope, "--name-only", "-z", "--", "cmd/", "internal/", "api/", "frontend/"))
        require(not [p for p in changed if production(p)],
                "index or worktree changes production files")
    tracked = names(git("diff", "--no-renames", "--name-only", "-z", "HEAD", "--"))
    untracked = names(git("ls-files", "--others", "--exclude-standard", "-z"))
    dirty = bool(diff or untracked)
    require(allow_dirty or not dirty, "dirty candidate requires --allow-dirty")
    base_changed = names(git("diff", "--name-only", "-z", BASE_HEAD, "HEAD", "--", "cmd/", "internal/", "api/", "frontend/"))
    require(not [p for p in base_changed if production(p)],
            "candidate HEAD changes production files from the E29-T3 base")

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
    """Reject private values, host paths, usernames, tokens, timestamps, and runtime IDs."""
    os_user = pwd.getpwuid(os.getuid()).pw_name
    raw_values = {value for value in private_values if isinstance(value, str) and value}
    if os_user and len(os_user) >= 3:
        raw_values.add(os_user)
    values = raw_values | {base64.b64encode(value.encode()).decode() for value in raw_values if len(value) >= 8}
    forbidden_patterns = (
        ("scratch_prefix", re.compile(r"gul-e29-|e29s[0-9a-z]|gul-init06\.(?:fixture|ts\.net)|gul-init06-(?:receipt|promotion|verify|smoke)", re.IGNORECASE)),
        ("host_path", re.compile(r"/(?:Users|Volumes|home|private|tmp|opt|etc|Applications|Library|System)/|/var/folders/", re.IGNORECASE)),
        ("file_uri_or_canary", re.compile(r"\bfile://|@gul\.invalid|\bDOLGORAE_ACTOR_TOKEN\b|\bAQUARIUM_CONTEXT\b", re.IGNORECASE)),
        ("runtime_id", re.compile(r"\baq:git:(?:repo|worktree):[0-9a-f]{16,}\b|\bws-[A-Za-z0-9_-]{6,}\b", re.IGNORECASE)),
        ("iso_timestamp", re.compile(r"20\d{2}-\d{2}-\d{2}T\d{2}[:_-]\d{2}[:_-]\d{2}")),
        ("token_or_bearer", re.compile(r"\bv1\.[A-Za-z0-9_-]{8,}|sha256:[0-9a-f]{64}:[0-9a-f]{16}\b|\bBearer\s+[A-Za-z0-9._-]{8,}", re.IGNORECASE)),
        ("private_json_key", re.compile(r'"(?:desktopCredential|csrfToken|SetupCredential|DesktopCredential|Cookie|Authorization|storageKey|vaultPath|senderPathSnapshot|senderWorkspaceKey)"\s*:', re.IGNORECASE)),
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


def render_parity_markdown(record):
    """Render deterministic, path-free Markdown from the verified Parity Record JSON."""
    lines = [
        "# INIT-06 Sorage Parity Record (Gul E29-T3)",
        "",
        "## 1. Pinned Identities",
        "",
        "| Field | Value |",
        "| --- | --- |",
        f"| Schema | `{record['schema']}` |",
        f"| Work Unit | `{record['work_unit']}` (`INIT-06`) |",
        f"| Gul Candidate Commit | `{record['gul_candidate']['git_head']}` |",
        f"| Gul Candidate Executable | `{record['gul_candidate']['candidate_sha256']}` |",
        f"| Sorage Binary (`sorage-epic026`) | `{record['sorage_gate_k6']['binary_sha256']}` (runtime `{record['sorage_gate_k6']['runtime_version']}`, candidate `{record['sorage_gate_k6']['candidate_commit']}`, closeout `{record['sorage_gate_k6']['closeout_commit']}`) |",
        f"| Sorage OpenAPI 3.1 | `{record['sorage_gate_k6']['openapi_sha256']}` |",
        f"| Sorage Operation Manifest | `{record['sorage_gate_k6']['operations_sha256']}` (`{record['sorage_gate_k6']['operation_count']}` ops, `{record['sorage_gate_k6']['remote_count']}` remote, `{record['sorage_gate_k6']['error_count']}` static errors) |",
        f"| Sorage Describe Golden | `{record['sorage_gate_k6']['describe_sha256']}` |",
        f"| Pre-EPIC-026 Negative Pin (`sorage-v0.1.6`) | `{record['sorage_gate_k6']['v016_binary_sha256']}` |",
        f"| Master Item 14 Disposition | {record['item_14_disposition']} |",
        "",
        "## 2. Retiring Web UI & Additive Channel Journey Parity Matrix",
        "",
        "| Journey | Retiring Web UI Route | Sorage Requirements | Verdict | Gul Target / Disposition |",
        "| --- | --- | --- | --- | --- |",
    ]
    for row in record["journeys"]:
        reqs = ", ".join(f"`{r}`" for r in row["sorage_requirements"])
        lines.append(
            f"| `{row['id']}` {row['title']} | `{row['retiring_web_route']}` | {reqs} | `{row['verdict']}` | {row['gul_mapping']} |"
        )
    lines.extend([
        "",
        "## 3. Client Obligations & Security Boundary Verification",
        "",
        "| Obligation | Verified | Summary |",
        "| --- | --- | --- |",
    ])
    for key, info in sorted(record["client_obligations"].items()):
        lines.append(f"| `{key}` | `{str(info['verified']).lower()}` | {info['summary']} |")
    lines.extend([
        "",
        "## 4. Client Surfaces & Honest Unverified Disclosures",
        "",
        f"- **Desktop Chrome (`1440x900`, `local_ingress: true`)**: `{record['surfaces']['desktop_browser']}`",
        f"- **Remote Phone-Viewport Chrome (`390x844`, `desktop_authority: false`)**: `{record['surfaces']['remote_phone_viewport']}`",
        f"- **Packaged `Gul Candidate.app`**: `{record['surfaces']['candidate_app']}`",
        f"- **Retiring Sorage Web UI Live Probe (`sorage-epic026`)**: `{record['surfaces']['retiring_web_ui_probe']}`",
        f"- **Physical Handset**: `{record['unverified_disclosures']['physical_handset']}`",
        f"- **Native AX Disclosure**: `{record['unverified_disclosures']['candidate_ax']}`",
        "",
        "## 5. Sorage EPIC-027 Readiness Statement",
        "",
        record["epic_027_readiness_note"],
        "",
    ])
    return "\n".join(lines)


def verify_parity_record(record, md_text, expected_head, executable):
    require(record.get("schema") == "gul.sorage-parity-record/v1", "invalid parity-record schema")
    require(record.get("work_unit") == "E29-T3", "invalid parity-record work_unit")
    require(
        record["gul_candidate"]["git_head"] == expected_head
        and record["gul_candidate"]["candidate_sha256"] == executable,
        "parity-record candidate binding mismatch",
    )
    k6 = record["sorage_gate_k6"]
    require(
        k6["binary_sha256"] == "sha256:" + K6["sorage-epic026"][1]
        and k6["openapi_sha256"] == "sha256:" + K6["sorage-epic026-openapi"][1]
        and k6["operations_sha256"] == "sha256:" + K6["sorage-epic026-operations"][1]
        and k6["describe_sha256"] == "sha256:" + K6["sorage-epic026-describe"][1]
        and k6["v016_binary_sha256"] == "sha256:" + K6["sorage-v0.1.6"][1]
        and k6["candidate_commit"] == K6_CANDIDATE_COMMIT
        and k6["closeout_commit"] == K6_CLOSEOUT_COMMIT
        and k6["operation_count"] == 74
        and k6["remote_count"] == 39
        and k6["error_count"] == 76,
        "parity-record Gate K6 identity mismatch",
    )
    journeys = record.get("journeys")
    require(isinstance(journeys, list) and [j["id"] for j in journeys] == EXPECTED_JOURNEY_IDS,
            "parity-record journey inventory incomplete")
    covered_reqs = set()
    for row in journeys:
        require(
            row["verdict"] in VALID_JOURNEY_VERDICTS
            and isinstance(row["sorage_requirements"], list) and len(row["sorage_requirements"]) > 0
            and isinstance(row["retiring_web_route"], str) and row["retiring_web_route"]
            and isinstance(row["gul_mapping"], str) and row["gul_mapping"]
            and isinstance(row["retiring_web_observed"], bool),
            f"invalid parity-record journey row {row.get('id')}",
        )
        covered_reqs.update(row["sorage_requirements"])
    # Must cover every requirement cited by Sorage ADR-0043 plus MEM-014 and HPR-014.
    required_adr0043 = {f"WEB-{i:03d}" for i in range(1, 20)} | {
        "MEM-014", "HPR-014", "GEN-006", "RUN-012", "VLT-010", "BKP-018", "SEC-003", "SEC-019",
    }
    missing_reqs = required_adr0043 - covered_reqs
    require(not missing_reqs, f"parity-record missing ADR-0043 requirements: {sorted(missing_reqs)}")
    j06 = next(j for j in journeys if j["id"] == "J-06")
    require(
        j06["verdict"] == "DISPOSITION_CLI_MCP_AGENT"
        and {"WEB-007", "WEB-008", "WEB-019"} <= set(j06["sorage_requirements"]),
        "J-06 Item 14 Option A disposition mismatch",
    )
    obligations = record.get("client_obligations", {})
    expected_obligations = {
        "D16_policy_ceiling", "D33_admin_config_local_only", "D50_bidirectional_isolation",
        "HPR-014_safe_text_and_status", "MEM-014_replay_only_and_gate",
        "R1-14_replay_only_header", "R1-41_nextCursor_pagination",
        "R2-12_uds_actor_zero_token", "R2-20_sessionStorage_boundary",
        "R3-09_zero_host_paths", "R3-11_zero_diagnostics_poll",
    }
    require(
        set(obligations) == expected_obligations
        and all(v.get("verified") is True and bool(v.get("summary")) for v in obligations.values()),
        "parity-record client obligations incomplete",
    )
    require(record["unverified_disclosures"]["physical_handset"] == "unverified",
            "parity-record must honestly disclose physical_handset=unverified")
    require(md_text == render_parity_markdown(record),
            "parity-record.md does not match deterministic render of parity-record.json")


def verify_package(directory, expected_head, *, private_values=(), linked=True, placed=True):
    require(directory.is_dir() and not directory.is_symlink(), "invalid package directory")
    require(HEX.fullmatch(directory.name), "invalid evidence directory slug")
    directory = directory.resolve()
    canonical = PROMOTION / "external-handoff" / directory.name
    require(not placed or directory == canonical, "package is outside the E29-T3 evidence root")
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
    check_k6_pins(pins["k6"])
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
        pins["verified_k6_sha256"] == {name: "sha256:" + row[1] for name, row in K6.items()}
        and pins["direct_registrations"] == ["sorage-epic026"],
        "missing K6 delivery provenance",
    )

    scenarios = payloads["scenarios.json"]
    require(
        scenarios["physical_handset"] == "unverified"
        and scenarios["producers"] == {
            "dolgorae": "fixture", "providers": "fixture", "serve": "fixture", "sorage": "pinned-gate-k6",
        }
        and set(scenarios["results"]) == CASES
        and all(row["status"] == "passed" and len(row) > 1 for row in scenarios["results"].values()),
        "scenario results are incomplete",
    )
    verify_scenario_facts(scenarios["results"])
    expected_logs = "".join(f"{case} passed\n" for case in sorted(scenarios["results"]))
    require(payloads["redacted-logs.txt"] == expected_logs, "redacted-logs.txt must contain only '<case> passed' lines")

    captures = payloads["captures.json"]
    checks = payloads["checks.json"]
    areas = {"Settings", "Handoffs", "Memos", "Channels"}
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
    retiring = captures.get("retiring_web_ui", {})
    require(
        retiring.get("session_exchanged") is True
        and isinstance(retiring.get("routes_probed"), list)
        and set(retiring["routes_probed"]) >= {
            "#/dashboard", "#/projects", "#/memos", "#/compose", "#/inbox",
            "#/outbox", "#/deletion-requests", "#/backup", "#/settings", "#/diagnostics",
        },
        "missing retiring Sorage Web UI live probe capture",
    )
    samples = captures.get("response_samples", {})
    expected_samples = {
        "projects_remote", "handoff_list_remote", "handoff_detail_remote",
        "memo_list_remote", "channel_list_remote", "channel_messages_local", "channel_messages_remote",
    }
    require(set(samples) == expected_samples, "missing sanitized response_samples in captures.json")
    for key, sample in samples.items():
        require(sample.get("host_paths_present") is False, f"{key} must prove host_paths_present=false")
    for key in ("channel_messages_local", "channel_messages_remote"):
        require(samples[key].get("body_path_present") is False, f"{key} must prove body_path_present=false")

    verify_parity_record(payloads["parity-record.json"], payloads["parity-record.md"], expected_head, executable)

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
            and all(isinstance(diff.get(k), int) and diff[k] >= 0 for k in (
                "added_entries", "removed_entries", "changed_entries", "mtime_only_changes", "non_mtime_changes",
            ))
            and isinstance(diff.get("changed_field_categories"), list)
            and all(f in STAT_FIELD_NAMES for f in diff["changed_field_categories"])
            and isinstance(diff.get("metadata_changed_during_run"), bool)
            and diff["metadata_changed_during_run"] == (before_entry != after_entry)
        )

    hp_before, hp_after = checks["system_haepari_before"], checks["system_haepari_after"]
    hp_iso = checks["system_haepari_isolation"]
    require(
        set(hp_before) == set(SYSTEM_HAEPARI_TREES) and set(hp_after) == set(SYSTEM_HAEPARI_TREES)
        and hp_iso["gul_seatbelt_write_denied_for_haepari_release"] is True
        and hp_iso["seatbelt_canary_write_denied"] is True
        and hp_iso["seatbelt_profile_covers_protected_roots"] is True
        and hp_iso["zero_haepari_integration"] is True
        and _valid_tree_diff(hp_iso.get("metadata_diff"), hp_before["haepari-release"], hp_after["haepari-release"])
        and hp_iso["metadata_changed_during_run"] == hp_iso["metadata_diff"]["metadata_changed_during_run"],
        "system Haepari isolation evidence incomplete",
    )
    sor_before, sor_after = checks["system_sorage_before"], checks["system_sorage_after"]
    sor_iso = checks["system_sorage_isolation"]
    require(
        set(sor_before) == set(SYSTEM_SORAGE_TREES) and set(sor_after) == set(SYSTEM_SORAGE_TREES)
        and sor_iso["explicit_isolated_sorage_home"] is True
        and sor_iso["gul_seatbelt_write_denied_for_sorage"] is True
        and sor_iso["seatbelt_canary_write_denied"] is True
        and sor_iso["seatbelt_profile_covers_protected_roots"] is True
        and sor_iso["zero_traced_system_sorage_refs"] is True
        and isinstance(sor_iso.get("traced_artifacts_scanned"), int)
        and sor_iso["traced_artifacts_scanned"] > 0
        and _valid_tree_diff(sor_iso.get("metadata_diff"), sor_before["sorage-home"], sor_after["sorage-home"])
        and sor_iso["metadata_changed_during_run"] == sor_iso["metadata_diff"]["metadata_changed_during_run"],
        "system Sorage isolation evidence incomplete",
    )
    if linked:
        link = os.path.relpath(canonical / "manifest.json", INIT.parent)
        archive_text = INIT.read_text()
        require(ARCHIVE_HEADING in archive_text, "Initiatives §10.6 archive heading missing")
        section = archive_text.split(ARCHIVE_HEADING, 1)[1].split("\n### ", 1)[0].split("\n## ", 1)[0]
        require(re.search(r"\]\(" + re.escape(link) + r"\)", section), "Initiatives §10.6 manifest link missing")
    return manifest


def verify_scenario_facts(rows):
    s1 = rows["S1"]
    require(
        s1["journey_count"] == 14
        and s1["retiring_web_ui_live_probed"] is True
        and s1["item_14_option_a_disposed"] is True
        and s1["all_journeys_mapped_or_disposed"] is True,
        "invalid S1 journey inventory evidence",
    )
    s2 = rows["S2"]
    require(
        s2["detail_open_body_fetches"] == 0
        and s2["detail_open_first_fetched_at_null"] is True
        and s2["explicit_click_body_fetches"] == 1
        and s2["post_click_first_fetched_at_recorded"] is True
        and s2["sender_withdraw_blocked_after_read"] is True
        and s2["desktop_ui_verified"] is True
        and s2["remote_ui_verified"] is True,
        "invalid S2 Handoff explicit read evidence",
    )
    s3 = rows["S3"]
    all_s3_actions = {
        "accept", "decline", "pin", "unpin", "archive", "unarchive",
        "deletion_request", "deletion_approve", "deletion_reject", "review_note.remove",
    }
    all_s3_destructive = {"deletion_approve", "deletion_reject", "review_note.remove"}
    require(
        s3["stale_row_version_rejected_409"] is True
        and s3["stale_revision_accept_rejected_409"] is True
        and set(s3.get("stale_version_actions_verified", ())) == all_s3_actions
        and s3["current_version_actions_succeeded"] is True
        and set(s3["actions_verified"]) == all_s3_actions
        and s3["destructive_step_up_required"] is True
        and set(s3.get("destructive_unstepped_rejected_403", ())) == all_s3_destructive
        and s3["destructive_confirmation_required"] is True
        and set(s3.get("destructive_unconfirmed_rejected_403", ())) == all_s3_destructive
        and s3["pinned_delete_confirm_pinned_verified"] is True,
        "invalid S3 Handoff actions evidence",
    )
    s4 = rows["S4"]
    require(
        set(s4["mutations_verified"]) == {"memo.add", "memo.update", "memo.done", "memo.dismiss", "memo.reopen"}
        and s4["lost_response_simulated_on_wire"] is True
        and s4["replay_only_header_observed"] is True
        and s4["replay_same_key_recovered_no_duplicate"] is True
        and s4["unresolved_gate_blocked_other_mutation"] is True
        and s4["draft_survived_reload"] is True
        and s4["concurrent_conflict_handled"] is True
        and s4["session_storage_zero_domain_lists"] is True,
        "invalid S4 Memo mutations & recovery evidence",
    )
    s5 = rows["S5"]
    require(
        s5["channel_list_paginated_next_cursor"] is True
        and s5["channel_get_roster_verified"] is True
        and s5["channel_messages_unhandled_default"] is True
        and s5["channel_messages_all_true_verified"] is True
        and s5["channel_messages_after_continuation"] is True
        and s5["untrusted_text_escaped_zero_xss"] is True
        and s5["zero_body_path_local_and_remote"] is True
        and s5["zero_write_wait_ack_controls"] is True
        and s5["desktop_ui_verified"] is True
        and s5["remote_ui_verified"] is True,
        "invalid S5 Channels read-only evidence",
    )
    s6 = rows["S6"]
    require(
        s6["html_download_disposition_attachment"] is True
        and s6["binary_download_disposition_attachment"] is True
        and s6["nosniff_and_no_store_verified"] is True
        and s6["sandbox_csp_verified"] is True
        and s6["upstream_disposition_attachment_query"] is True
        and s6["zero_inline_html_rendered"] is True
        and s6["range_206_and_416_verified"] is True,
        "invalid S6 attachment proxy evidence",
    )
    s7 = rows["S7"]
    require(
        s7["parity_record_generated"] is True
        and s7["journeys_covered"] == 14
        and s7["adr0043_requirements_covered"] is True,
        "invalid S7 Parity Record evidence",
    )
    sec = rows["security-privacy"]
    require(
        sec["wire_calls_audited"] > 0
        and sec["actor_header_on_every_call"] is True
        and sec["zero_authorization_headers"] is True
        and sec["state_api_token_chmod_0000_proven"] is True
        and sec["zero_host_paths_leaked_remote"] is True
        and sec["diagnostics_calls_count"] == 0
        and sec["d16_unbound_ops_rejected_403"] is True
        and sec["widened_manifest_rejected_incompatible"] is True
        and sec["admin_config_remote_403"] is True
        and sec["admin_config_local_unconfirmed_403"] is True
        and sec["admin_config_local_stepped_up_confirmed_200"] is True
        and sec["policy_source_check"] == "TestSoragePoliciesAndEvents",
        "invalid §5.3 security/privacy evidence",
    )
    ab = rows["absence-d50"]
    require(
        ab["sorage_stopped_unavailable"] is True
        and ab["sorage_stopped_invoke_502"] is True
        and ab["gul_did_not_restart_sorage"] is True
        and ab["sorage_restarted_recovered"] is True
        and ab["sorage_v016_fail_closed_unavailable"] is True
        and ab["sorage_v016_invoke_502"] is True
        and ab["d50_dolgorae_disabled_sorage_ok"] is True
        and ab["d50_dolgorae_disabled_health_code"] == "SETTINGS_HEALTH_CODE_DISABLED"
        and ab["d50_dolgorae_disabled_session_rpc_status"] == 400
        and ab["d50_dolgorae_total_requests_while_disabled"] == 0
        and ab["d50_sorage_stopped_dolgorae_ok"] is True
        and ab["d50_sorage_stopped_dolgorae_requests_delta"] >= 1
        and ab["d50_sorage_stopped_workspaces_ok"] is True,
        "invalid §5.4 absence/incompatibility/D50 evidence",
    )


def unique_object(pairs):
    obj = {}
    for key, value in pairs:
        require(key not in obj, "duplicate JSON member")
        obj[key] = value
    return obj
