#!/usr/bin/env python3
"""Verify a committed foundation or correction and export its bounded H2 identity.

The native target digest covers Git's exact archive bytes of the selected commit. It is
independent of reviewer fingerprints and contains no review-provider claims.
The archive is streamed into a digest and is never exported as a payload.
"""
import argparse
import hashlib
import json
import pathlib
import subprocess

ORIGINAL_GUL = "33a0910e85ca547a136fd6158600c45bf0298b92"
ORIGINAL_H1 = "55ba623fce231192226d29ba718153e18b6644a3"
CORRECTED_H1 = "0927cbf87b0a3ba37c8509016c99f14c3f9f3c29"
SELECTIONS = {
    ORIGINAL_H1: ("4af0ff5ee310d25564541004a4a45ffd600e4a1ca1c0bacfa986ba8cac80f049",
                  "61e366357906118acbc2bb9bcd052ce78dc216ef7ae90419a9b97737a20f3e60"),
    CORRECTED_H1: ("5900393481ed200c6ef4eadab96b034d679f3e4cc6b0d42b764c4211c94a862a",
                   "abdff6070f49ed729f191816b727802b76029e26449863297de7f852a4233a5d"),
}


def git(*args):
    return subprocess.check_output(["git", *args])


def sha(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def inventory_delta(before, after):
    old = {item["path"]: item["sha256"] for item in before}
    new = {item["path"]: item["sha256"] for item in after}
    return {
        "added": sorted(new.keys() - old.keys()),
        "removed": sorted(old.keys() - new.keys()),
        "changed": sorted(name for name in old.keys() & new.keys() if old[name] != new[name]),
        "unchanged": len([name for name in old.keys() & new.keys() if old[name] == new[name]]),
    }


def capture(revision="HEAD"):
    head = git("rev-parse", "--verify", "--end-of-options", revision + "^{commit}").decode().strip()
    def blob(path):
        return git("show", head + ":" + path)
    pin = json.loads(blob("contract/h1/pin.json"))
    if (pin["source_commit"] not in SELECTIONS
            or (pin["lock_sha256"], pin["entry_sha256"]) != SELECTIONS[pin["source_commit"]]
            or pin["production_runtime_available"] is not False):
        raise ValueError("H1 source identity changed")
    lock_bytes = blob("contract/h1/source/" + pin["lock_path"])
    if sha(lock_bytes) != "sha256:" + pin["lock_sha256"]:
        raise ValueError("H1 lock mismatch")
    lock = json.loads(lock_bytes)
    if sha(blob("contract/h1/source/" + pin["entry_path"])) != "sha256:" + pin["entry_sha256"]:
        raise ValueError("H1 entry mismatch")
    for entry in lock["artifacts"] + lock["frozen_v1_artifacts"]:
        if sha(blob("contract/h1/source/" + entry["path"])) != "sha256:" + entry["sha256"]:
            raise ValueError("H1 artifact mismatch: " + entry["path"])
    digest = hashlib.sha256()
    process = subprocess.Popen(["git", "archive", "--format=tar", head], stdout=subprocess.PIPE)
    for chunk in iter(lambda: process.stdout.read(1024 * 1024), b""):
        digest.update(chunk)
    if process.wait() != 0:
        raise ValueError("Git target capture failed")
    corrected = pin["source_commit"] == CORRECTED_H1
    handoff = "docs/handoffs/E17-H2.md" if corrected else "docs/handoffs/E15-H2.md"
    result = {
        "schema": "gul.h2-foundation-export/v1",
        "target": {"git_head": head, "capture_kind": "head", "content_sha256": "sha256:" + digest.hexdigest()},
        "target_encoding": "git archive --format=tar HEAD",
        "h1": pin,
        "verified_artifacts": len(lock["artifacts"]),
        "verified_frozen_v1_artifacts": len(lock["frozen_v1_artifacts"]),
        "generation_lock_sha256": sha(blob("contract/generated/generated-lock.json")),
        "contract_handoff": handoff,
        "contract_handoff_sha256": sha(blob(handoff)),
        "scenario_authority": "contract/h1/source/docs/specs/dolgorae-consumer-acceptance-v014.md",
        "scenario_authority_sha256": sha(blob("contract/h1/source/docs/specs/dolgorae-consumer-acceptance-v014.md")),
        "qualification": "contract-and-foundation-fixtures",
        "production_runtime_available": False,
    }
    if corrected:
        baseline = json.loads(git("show", ORIGINAL_GUL + ":contract/h1/source/" + pin["lock_path"]))
        generated = json.loads(blob("contract/generated/generated-lock.json"))
        original_generated = json.loads(git("show", ORIGINAL_GUL + ":contract/generated/generated-lock.json"))
        result.update({
            "schema": "gul.h2-correction-export/v1",
            "target_encoding": "git archive --format=tar " + head,
            "work_unit": "E17-T1",
            "downstream": "Dolgorae TASK-092/EPIC-023",
            "original_gate_a_gul": ORIGINAL_GUL,
            "original_h1": lock["ancestry"],
            "artifact_delta": inventory_delta(baseline["artifacts"], lock["artifacts"]),
            "generated_delta": inventory_delta(original_generated["files"], generated["files"]),
            "validation_requirements_sha256": sha(blob("contract/h1/source/tools/validation/requirements.txt")),
            "release_fixture_inventory_sha256": sha(blob("contract/h1/source/docs/protocol/dolgorae-v014-release-proof-fixtures-v1.json")),
            "gate_a_delta_accepted": False,
        })
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=pathlib.Path)
    parser.add_argument("--verify", type=pathlib.Path)
    parser.add_argument("--revision", default="HEAD", help="committed Gul revision; defaults to HEAD")
    args = parser.parse_args()
    result = capture(args.revision)
    if args.verify and json.loads(args.verify.read_bytes()) != result:
        raise ValueError("native H2 target or payload changed")
    if args.output:
        with args.output.open("x") as stream:
            stream.write(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
