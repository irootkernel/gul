#!/usr/bin/env python3
"""Verify a committed E15 foundation and export its bounded H2 identity.

The native target digest covers Git's exact archive bytes of HEAD. It is
independent of reviewer fingerprints and contains no review-provider claims.
The archive is streamed into a digest and is never exported as a payload.
"""
import argparse
import hashlib
import json
import pathlib
import subprocess


def git(*args):
    return subprocess.check_output(["git", *args])


def sha(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def capture():
    head = git("rev-parse", "HEAD").decode().strip()
    def blob(path):
        return git("show", head + ":" + path)
    pin = json.loads(blob("contract/h1/pin.json"))
    if pin["source_commit"] != "55ba623fce231192226d29ba718153e18b6644a3" or pin["lock_sha256"] != "4af0ff5ee310d25564541004a4a45ffd600e4a1ca1c0bacfa986ba8cac80f049":
        raise ValueError("H1 source identity changed")
    lock_bytes = blob("contract/h1/source/" + pin["lock_path"])
    if sha(lock_bytes) != "sha256:" + pin["lock_sha256"]:
        raise ValueError("H1 lock mismatch")
    lock = json.loads(lock_bytes)
    for entry in lock["artifacts"] + lock["frozen_v1_artifacts"]:
        if sha(blob("contract/h1/source/" + entry["path"])) != "sha256:" + entry["sha256"]:
            raise ValueError("H1 artifact mismatch: " + entry["path"])
    digest = hashlib.sha256()
    process = subprocess.Popen(["git", "archive", "--format=tar", head], stdout=subprocess.PIPE)
    for chunk in iter(lambda: process.stdout.read(1024 * 1024), b""):
        digest.update(chunk)
    if process.wait() != 0:
        raise ValueError("Git target capture failed")
    return {
        "schema": "gul.h2-foundation-export/v1",
        "target": {"git_head": head, "capture_kind": "head", "content_sha256": "sha256:" + digest.hexdigest()},
        "target_encoding": "git archive --format=tar HEAD",
        "h1": pin,
        "verified_artifacts": len(lock["artifacts"]),
        "verified_frozen_v1_artifacts": len(lock["frozen_v1_artifacts"]),
        "generation_lock_sha256": sha(blob("contract/generated/generated-lock.json")),
        "contract_handoff": "docs/handoffs/E15-H2.md",
        "contract_handoff_sha256": sha(blob("docs/handoffs/E15-H2.md")),
        "scenario_authority": "contract/h1/source/docs/specs/dolgorae-consumer-acceptance-v014.md",
        "scenario_authority_sha256": sha(blob("contract/h1/source/docs/specs/dolgorae-consumer-acceptance-v014.md")),
        "qualification": "contract-and-foundation-fixtures",
        "production_runtime_available": False,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=pathlib.Path)
    parser.add_argument("--verify", type=pathlib.Path)
    args = parser.parse_args()
    result = capture()
    if args.verify and json.loads(args.verify.read_bytes()) != result:
        raise ValueError("native H2 target or payload changed")
    if args.output:
        with args.output.open("x") as stream:
            stream.write(json.dumps(result, indent=2) + "\n")
    print(json.dumps(result))


if __name__ == "__main__":
    main()
