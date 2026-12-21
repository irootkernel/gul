"""Artifact pins, protected-state checks and evidence verification for INIT-02."""

import hashlib
import html
import json
import os
from pathlib import Path
import pwd
import re
import stat
from urllib.parse import unquote, urlsplit

ROOT = Path(__file__).resolve().parents[3]
INITIATIVE = ROOT / "docs/initiatives/README.md"
ARCHIVE_HEADING = "### 10.2 INIT-02: Library\n"
EVIDENCE = Path("evidence/aquarium/E21-T5/external-handoff")
TASK = {"kind": "task", "id": "E21-T5"}
SOURCE = {"tool": "gul-init02-acceptance"}
SCHEMA = "aquarium.promoted-evidence/v1"
BASE = "7e9119ea9eac08f37ed1d3b622fdc3cbee46541c"
K2 = {
    "commit": "93391dff79d65f6f696c8c6758d0d7abbe864d09",
    "docs_closeout": "1f612e7da5cbdeea94d9fe9283815ca9e07501f1",
    "release": "9e9e92272a10fef2dfcb1c363b7c1a4f3c83687ab5fc18202dc9b51c5804f98d",
    "test_state": "ccc83147a080cfe17c67a330585e4406d43a2b95b81238a046eb5c22a4d061f8",
    "schema": "d1123e440f7d380ed75114e5de1ed77ecc53314c0887bd4706f9498f900af03f",
    "manifest": "cc9dfc8a3bbbeb0c784b2165828277b5689ad09e49fe97183bebbb92c9ba996c",
    "build": "c299906fed2f448ed40a9fbd5bdfc72de2d1f58e35a22b815caf55327fca5a03",
    "interface": "3290fd084e869ff19dfd7843b3ddbd830de1a249957c45783c6bab9ad676a736",
    "inputs": "b6ee80c0d489325b7eec8df63028f6754bda903023d4117202d8403dc35b9998",
}
DOLGORAE = {"version": "v0.2.0", "api_version": "v2",
            "sha256": "b11095c2dc5e629448dff16e4d6a6696ed51f492320a8abd216f1215b0dd4912"}
PAYLOADS = {
    "checks.json": "application/json",
    "frame-policies.json": "application/json",
    "pins.json": "application/json",
    "redacted-logs.txt": "text/plain",
    "scenarios.json": "application/json",
}
HOST = "gul-e21.fixture.ts.net"
PORTS = {17425, 17426, 24443, 24444, 23480, 23481, *range(23488, 23496)}
HOME = Path(pwd.getpwuid(os.getuid()).pw_dir)
PROTECTED = {
    "haeryong": HOME / "Library/Application Support/Haeryong",
    "gul": HOME / "Library/Application Support/Gul",
    "dolgorae": HOME / ".dolgorae",
    "sorage": HOME / ".sorage",
    "haepari": HOME / ".haepari",
}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def exact_keys(value, keys, subject):
    require(isinstance(value, dict) and set(value) == set(keys.split()), f"{subject}: unexpected fields")


def json_object(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, "JSON object contains a duplicate field")
        result[key] = value
    return result


def read_json(path):
    return json.loads(path.read_text(), object_pairs_hook=json_object)


def physical(path, *, directory=False):
    """Reject symlinks in every component before opening an artifact."""
    require(path.is_absolute() and ".." not in path.parts, "artifact path must be absolute and canonical")
    for parent in reversed(path.parents):
        require(stat.S_ISDIR(parent.lstat().st_mode), "artifact ancestry is not a physical directory")
    mode = path.lstat().st_mode
    check = stat.S_ISDIR if directory else stat.S_ISREG
    require(check(mode), "artifact has the wrong file type")
    return path


def verify_delivery(delivery):
    for rel, pin, checked in (
        ("bin/haeryong", K2["release"], None),
        ("bin/haeryong-test-state", K2["test_state"], None),
        ("deliverables/tests/contracts/schema.json", K2["schema"], "schema.json"),
        ("deliverables/tests/contracts/operation-manifest.json", K2["manifest"], "operation-manifest.json"),
    ):
        require(digest(physical(delivery / rel)) == pin, f"K2 pin mismatch: {Path(rel).name}")
        if checked:
            embedded = ROOT / "internal/cockpit/contracts/haeryongk2" / checked
            require(digest(physical(embedded)) == pin, f"embedded K2 pin mismatch: {checked}")

    consumable = delivery / "deliverables/frontend/consumable"
    vendored = ROOT / "frontend/vendor/haeryong-k2/consumable"
    expected = {"index.d.ts", "index.mjs", "screens.css", "screens.json", "manifest.json"}
    for directory in (consumable, vendored):
        physical(directory, directory=True)
        require({p.name for p in directory.iterdir()} == expected, "K2 consumable inventory mismatch")
    manifest = read_json(physical(consumable / "manifest.json"))
    require(digest(consumable / "manifest.json") == digest(physical(vendored / "manifest.json")),
            "delivered and checked consumable manifests differ")
    exact_keys(manifest, "build_sha256 files inputs_digest interface_sha256 kind version", "K2 consumable")
    require(manifest["kind"] == "haeryong-consumable/v1" and manifest["version"] == "1.0.0"
            and manifest["inputs_digest"] == K2["inputs"]
            and manifest["interface_sha256"] == "sha256:" + K2["interface"],
            "K2 consumable metadata mismatch")
    files = manifest["files"]
    require(isinstance(files, dict) and set(files) == expected - {"manifest.json"}, "K2 manifest inventory mismatch")
    aggregate = hashlib.sha256()
    for name, pin in sorted(files.items()):
        for directory in (consumable, vendored):
            require(digest(physical(directory / name)) == pin, f"K2 consumable pin mismatch: {name}")
        aggregate.update(f"{name}\0{pin}\n".encode())
    require(aggregate.hexdigest() == K2["build"] and manifest["build_sha256"] == "sha256:" + K2["build"]
            and files["index.d.ts"] == K2["interface"], "K2 consumable build or interface mismatch")


def tree_metadata(path):
    records = {}
    try:
        path.lstat()
    except FileNotFoundError:
        return None

    def walk(entry):
        info = entry.lstat()
        records[entry.relative_to(path).as_posix()] = (
            info.st_dev, info.st_ino, info.st_uid, info.st_gid, info.st_mode,
            info.st_size, info.st_mtime_ns, info.st_ctime_ns,
        )
        if stat.S_ISDIR(info.st_mode):
            for child in entry.iterdir():
                walk(child)

    walk(path)
    return records


def protected_metadata():
    return {name: tree_metadata(path) for name, path in PROTECTED.items()}


def assert_unchanged(before):
    after = protected_metadata()
    changed = [name for name in before if before[name] != after[name]]
    require(not changed, "protected-tree metadata changed: " + ", ".join(changed))
    return {name: "unchanged" for name in before}


def verify_reservations():
    ledger = physical(PROTECTED["haeryong"] / "origin-state/ledger.json")
    data = read_json(ledger)
    require(isinstance(data, dict) and isinstance(data.get("records"), list), "real renderer ledger is unreadable")
    for record in data["records"]:
        require(isinstance(record, dict) and "port" in record and type(record["port"]) is int,
                "real renderer ledger has an unreadable reservation")
        require(record["port"] not in PORTS, "real renderer ledger port collides with campaign")

    # Alias and mapping fields can be added independently of the local pool.
    # Inspect the complete ledger without retaining its values.
    rendered = json.dumps(data)
    require(HOST.lower() not in rendered.lower(), "real renderer ledger alias collides with campaign")
    require(not any(re.search(rf":{port}(?![0-9])", rendered) for port in PORTS),
            "real renderer ledger endpoint collides with campaign")


def manifest_for(directory, head):
    slug = directory.name
    return {
        "schema": SCHEMA,
        "work_unit": TASK,
        "purpose": "external-handoff",
        "target": {"git_head": head, "capture_kind": "release-app-executable", "content_sha256": "sha256:" + slug},
        "source": SOURCE,
        "payloads": [
            {"path": (EVIDENCE / slug / name).as_posix(), "media_type": media, "sha256": "sha256:" + digest(directory / name)}
            for name, media in PAYLOADS.items()
        ],
    }


def redacted(text, private_values=()):
    forbidden = re.compile(
        r"(?i)(?:[/\\](?:Users|Volumes|private|home|var|tmp|opt)/|~/|file:/"
        r"|(?:\.podway|\.mulgae|\.gaori)(?:[/\\]|$)"
        r"|/(?:Library/Application Support|gul-e21-)"
        r"|\b(?:set-cookie|cookie|authorization|x-gul-csrf|x-gul-library-grant)\s*:"
        r"|\b(?:secret|grant|token|password|credential|csrfToken)\s*[:=]\s*[\x22']?[A-Za-z0-9_~.%+/-]{12,}"
        r"|\bBearer\s+[A-Za-z0-9_.~+/-]{12,})"
    )
    for _ in range(8):
        normalized = html.unescape(unquote(text)).replace(r"\/", "/")
        normalized = re.sub(r"\\(?:u([0-9a-fA-F]{4})|x([0-9a-fA-F]{2}))",
                            lambda m: chr(int(m[1] or m[2], 16)), normalized)
        require(not forbidden.search(text) and not any(value and value in text for value in private_values),
                "evidence contains confidential or machine-local data")
        if normalized == text:
            return
        text = normalized
    raise ValueError("evidence has excessive encoding layers")


def verify_source_inventory(entries, kind):
    require(isinstance(entries, list), f"{kind} source inventory is missing")
    paths = []
    for entry in entries:
        exact_keys(entry, "path sha256", f"{kind} source entry")
        path, sha = entry["path"], entry["sha256"]
        require(isinstance(path, str) and isinstance(sha, str), f"invalid {kind} source entry")
        name = Path(path)
        require(name.parts and not name.is_absolute() and ".." not in name.parts and name.as_posix() == path
                and "\\" not in path and not re.search(r"[\x00-\x1f\x7f]", path)
                and re.fullmatch(r"[a-f0-9]{64}", sha), f"invalid {kind} source entry")
        paths.append(path)
    require(paths == sorted(set(paths)), f"{kind} source inventory must be sorted and unique")
    return set(paths)


def verify_package(directory, *, placed, private_values=()):
    physical(directory, directory=True)
    slug = directory.name
    require(re.fullmatch(r"[a-f0-9]{64}", slug), "invalid evidence directory digest")
    if placed:
        require(directory == ROOT / EVIDENCE / slug, "package must be in its repository evidence directory")
    require({p.name for p in directory.iterdir()} == {*PAYLOADS, "manifest.json"}, "wrong evidence inventory")
    for path in directory.iterdir():
        physical(path)
        require(path.stat().st_size <= 512 * 1024, "evidence payload exceeds its size limit")
        redacted(path.read_text(), private_values)
    manifest = read_json(directory / "manifest.json")
    exact_keys(manifest, "schema work_unit purpose target source payloads", "manifest")
    target = manifest["target"]
    exact_keys(target, "git_head capture_kind content_sha256", "target")
    require(target["git_head"] == BASE, "evidence HEAD does not match the approved baseline")
    expected = manifest_for(directory, target["git_head"])
    require(isinstance(manifest["payloads"], list), "invalid payload list")
    require(all(isinstance(entry, dict) and isinstance(entry.get("path"), str) for entry in manifest["payloads"]),
            "invalid payload entry")
    manifest["payloads"].sort(key=lambda entry: entry["path"])
    require(manifest == expected, "manifest scope, candidate digest, payload type or payload hash mismatch")
    pins = read_json(directory / "pins.json")
    require(isinstance(pins, dict), "invalid pins payload")
    require(pins.get("candidate_sha256") == slug and pins.get("git_head") == target["git_head"],
            "pins do not bind the exercised app and HEAD")
    require(pins.get("k2") == K2 and pins.get("dolgorae") == DOLGORAE, "external binary or contract pin mismatch")
    binaries = pins.get("binary_sha256")
    exact_keys(binaries, "candidate_app init02-host TestInit02NativeWailsK2", "Gul executable pins")
    require(binaries["candidate_app"] == slug and all(isinstance(value, str) and re.fullmatch(r"[a-f0-9]{64}", value)
                                                      for value in binaries.values()), "Gul executable pin mismatch")
    no_opens = {"version": {"attempted": 0, "forwarded": 0}, "draft": {"attempted": 0, "forwarded": 0}}
    require(pins.get("track_a_opens") == no_opens, "Track A zero-Open evidence is incomplete")
    require(type(pins.get("source_dirty")) is bool
            and re.fullmatch(r"[a-f0-9]{64}", pins.get("working_diff_sha256", ""))
            and re.fullmatch(r"[a-f0-9]{64}", pins.get("package_manifest_sha256", "")), "incomplete source or app identity")
    tracked = verify_source_inventory(pins.get("tracked_files"), "tracked")
    untracked = verify_source_inventory(pins.get("untracked_files"), "untracked")
    require(tracked.isdisjoint(untracked) and pins["source_dirty"] == bool(tracked or untracked),
            "tracked and untracked source inventories do not match the source state")
    checks = read_json(directory / "checks.json")
    require(isinstance(checks, dict) and isinstance(read_json(directory / "frame-policies.json"), dict), "invalid checks or frame policy")
    require(checks.get("tracks", {}).get("A_proxy") == no_opens
            and checks.get("release_probe_audit") == {"release_sources": 0, "release_binary_markers": 0, "tagged_test_binary_markers": 4},
            "release probe or Track A audit mismatch")
    scenarios = read_json(directory / "scenarios.json")
    required_rows = {f"S{i}" for i in range(1, 13)} | {"5.3", "5.4"}
    require(isinstance(scenarios, dict) and set(scenarios) == required_rows, "scenario evidence inventory is incomplete")
    require(all(isinstance(row, dict) and row.get("status") == "pass" for row in scenarios.values()),
            "scenario evidence contains an unsuccessful result")
    require(all(scenarios[row].get("physical_handset") == "unverified" for row in ("S3", "S4", "S5", "S6", "S7", "S10")),
            "a remote scenario omitted the physical handset disposition")
    require(scenarios["5.3"].get("annotation_r3_09") == {
        "native_canary_fields": 6, "clean_fields_preserved": True,
        "path_occurrences": {"Cockpit.Invoke": 0, "Library.Console": 0},
    }, "remote annotation projection evidence is incomplete")
    cookies = scenarios["5.3"].get("same_origin_cookie_controls", {})
    require(cookies == scenarios["S10"].get("same_origin_cookie_controls") and cookies.get("retained_before_logout") == 200
            and cookies.get("retained_after_logout") in (401, 403) and cookies.get("gul_cookie_only") in (401, 403),
            "renderer cookie control evidence is incomplete")
    if placed:
        archive_text = INITIATIVE.read_text()
        require(ARCHIVE_HEADING in archive_text, "Initiatives §10.2 archive heading missing")
        section = archive_text.split(ARCHIVE_HEADING, 1)[1].split("\n### ", 1)[0].split("\n## ", 1)[0]
        destinations = re.findall(r"\]\(([^)\s]+)\)", section)
        linked = False
        for destination in destinations:
            url = urlsplit(destination)
            if url.scheme or url.netloc or not url.path:
                continue
            relative = unquote(url.path)
            path = (INITIATIVE.parent / relative).resolve(strict=False)
            if path.is_file() and path == directory / "manifest.json":
                linked = True
        require(linked, "Initiatives §10.2 does not link the candidate evidence manifest")
