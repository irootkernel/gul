"""Export the exact release-app target of an accountless native preflight."""

import argparse
import json
import os
from pathlib import Path
import plistlib
import stat

import live
import recovery_live


SCHEMA = "gul.native-target-manifest/v1"
PACKAGE_FILES = {
    "Gul.app/Contents/Info.plist": "0644",
    "Gul.app/Contents/MacOS/gul": "0755",
}
APP_BINARY = "Gul.app/Contents/MacOS/gul"


def release_package(path):
    path = live.private(path, False)
    manifest = live.checked_json(path)
    if (not isinstance(manifest, dict) or manifest.get("schema") != "gul.app-package/v1" or manifest.get("version") != "0.1.0"
            or manifest.get("channel", "production") != "production" or manifest.get("platform") != "darwin/arm64"
            or manifest.get("bundle_identifier") != "xyz.rootkernel.gul" or manifest.get("build_tags") != ["release"]):
        raise ValueError("intended Gul release package required")
    source = manifest.get("source")
    commit = source.get("commit") if isinstance(source, dict) else None
    if not isinstance(commit, str) or len(commit) != 40 or any(c not in "0123456789abcdef" for c in commit):
        raise ValueError("release package source identity required")
    entries = manifest.get("files")
    if not isinstance(entries, list) or len(entries) != len(PACKAGE_FILES):
        raise ValueError("exact release package files required")
    files = {}
    for entry in entries:
        if not isinstance(entry, dict) or set(entry) != {"path", "sha256", "mode"}:
            raise ValueError("closed release package file identity required")
        relative = entry["path"]
        if (not isinstance(relative, str) or relative in files or relative not in PACKAGE_FILES
                or entry["mode"] != PACKAGE_FILES[relative]):
            raise ValueError("unexpected release package file")
        member = path.parent / relative
        mode = member.lstat()
        if (member.resolve(strict=True) != member or not stat.S_ISREG(mode.st_mode)
                or mode.st_uid != os.getuid() or f"{stat.S_IMODE(mode.st_mode):04o}" != entry["mode"]
                or live.digest(member) != entry["sha256"]):
            raise ValueError("release package file checksum or identity differs")
        files[relative] = entry["sha256"]
    with (path.parent / "Gul.app/Contents/Info.plist").open("rb") as handle:
        info = plistlib.load(handle)
    if (info.get("CFBundleExecutable") != "gul" or info.get("CFBundleIdentifier") != manifest["bundle_identifier"]
            or info.get("CFBundleShortVersionString") != manifest["version"]):
        raise ValueError("release bundle and manifest disagree")
    return manifest, files, live.digest(path)


def export_target(package, packet):
    manifest, files, package_sha = release_package(package)
    if (manifest["source"]["commit"] != packet["gul_revision"]
            or files[APP_BINARY] != packet["images"]["gul"]["sha256"]):
        raise ValueError("release package and preflight Gul identities differ")
    inputs = {name: packet[name + "_sha256"] for name in (
        "provisioning", "policy", "configuration", "observer_configuration",
    )}
    if "recovery" in packet:
        inputs.update({name: packet["recovery"][name]["sha256"] for name in ("seed", "backup_script", "python")})
    result = {
        "schema": SCHEMA,
        "qualification": "preflight",
        "case": packet["functional_case"],
        "effect_packet_sha256": packet["approval_sha256"],
        "native_request_sha256": packet["request_sha256"],
        "gul_source_commit": packet["gul_revision"],
        "gul_package_manifest_sha256": package_sha,
        "gul_package_files": files,
        "dolgorae_source_commit": packet["h3_commit"],
        "images": {name: image["sha256"] for name, image in packet["images"].items()},
        "contract_lock_sha256": packet["contract_pin"]["lock_sha256"],
        "preflight_descriptor_sha256": packet["descriptor_sha256"],
        "harness_files": packet["harness_sources"],
        "inputs": inputs,
    }
    if "recovery" in packet:
        result["legacy_schema_version"] = packet["recovery"]["source_version"]
    if "h3_source_patch_sha256" in packet:
        result["dolgorae_source_patch_sha256"] = packet["h3_source_patch_sha256"]
    if "h3_archive_sha256" in packet:
        result["dolgorae_archive_sha256"] = packet["h3_archive_sha256"]
    return result


def preflight_target(package, request_path):
    request = live.checked_json(live.private(request_path, False))
    if not isinstance(request, dict):
        raise ValueError("native request must be a JSON object")
    if request.get("schema") == recovery_live.SCHEMA:
        packet = recovery_live.preflight(request)
    elif request.get("schema") == live.FUNCTIONAL_SCHEMA and request.get("cases") == [live.RELEASE_LIFECYCLE_CASE]:
        packet = live.preflight(request, functional=True)
    else:
        raise ValueError("release lifecycle or legacy recovery request required")
    return export_target(package, packet)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--package-manifest", required=True)
    parser.add_argument("--request", required=True)
    args = parser.parse_args()
    try:
        target = preflight_target(args.package_manifest, args.request)
    except (OSError, ValueError) as error:
        parser.exit(1, f"Native target preflight refused: {error}\n")
    print(json.dumps(target, sort_keys=True))


if __name__ == "__main__":
    main()
