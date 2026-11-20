"""Opt-in intended-release v12/v13 Gul-only restore rehearsal."""
import copy
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import stat
import sys

import live
import loopback

SCHEMA = "gul.native-release-recovery-request/v1"
PACKET_SCHEMA = "gul.native-release-recovery-effect-packet/v1"
CASE = "release-recovery"
BEFORE = "GUL_GATE_B_NEXT recovery-before"
AFTER = "GUL_GATE_B_NEXT recovery-after"


def validate_materials(value, root):
    if not isinstance(value, dict) or set(value) != {"source_version", "seed", "backup_script", "python"}:
        raise ValueError("closed release recovery materials required")
    if type(value["source_version"]) is not int or value["source_version"] not in (12, 13):
        raise ValueError("only canonical v12/v13 recovery seeds are supported")
    expected = {"seed": root / "legacy-gul.sqlite",
                "backup_script": Path(__file__).resolve().parents[2] / "scripts/backup-gul.py",
                "python": Path(sys.executable).resolve(strict=True)}
    for name, path in expected.items():
        item = value[name]
        if (not isinstance(item, dict) or set(item) != {"path", "sha256"}
                or item["path"] != str(path) or path.resolve(strict=True) != path
                or not path.is_file() or item["sha256"] != live.digest(path)):
            raise ValueError("recovery material identity differs: " + name)
    seed = expected["seed"]
    info = seed.lstat()
    if (not stat.S_ISREG(info.st_mode) or info.st_uid != os.getuid()
            or stat.S_IMODE(info.st_mode) != 0o600 or info.st_nlink != 1
            or info.st_size > 8 << 20):
        raise ValueError("private unlinked recovery seed required")
    with sqlite3.connect(seed.as_uri() + "?mode=ro&immutable=1", uri=True) as db:
        if db.execute("PRAGMA user_version").fetchone()[0] != value["source_version"]:
            raise ValueError("recovery seed schema differs")
        if db.execute("PRAGMA quick_check").fetchall() != [("ok",)]:
            raise ValueError("recovery seed integrity differs")
    for name in ("recovery-backups", "recovery-upgrade", "recovery-restored"):
        if os.path.lexists(root / name):
            raise ValueError("fresh recovery output paths required")
    return copy.deepcopy(value)


def preflight(request):
    fields = live.FIELDS | {"development_candidate", "primary_profile_server_key", "recovery"}
    if (not isinstance(request, dict) or set(request) != fields
            or request["schema"] != SCHEMA or request["cases"] != [CASE]
            or request["development_candidate"] not in live.RELEASE_CANDIDATES):
        raise ValueError("closed intended-release recovery request required")
    # Reuse the existing empty-root/runtime guards, then seal the distinct
    # recovery request, effects and driver route rather than executing the base case.
    base = {k: v for k, v in request.items() if k != "recovery"}
    base.update(schema=live.FUNCTIONAL_SCHEMA, cases=[live.RELEASE_LIFECYCLE_CASE])
    packet = live.preflight(base, functional=True)
    materials = validate_materials(request["recovery"], live.private(request["run_root"]))
    packet.pop("approval_sha256")
    packet.pop("functional_fault")
    packet.pop("write_command")
    packet.update(schema=PACKET_SCHEMA, request_sha256=hashlib.sha256(live.canonical(request)).hexdigest(),
                  cases=[CASE], functional_case=CASE, driver_args=["-release-recovery"],
                  recovery=materials,
                  limits={"responses_requests": 2, "accepted_sessions": 1, "write_effects": 0,
                          "injected_replay": False},
                  qualification_limit="Selected legacy-seed/final-pair restore only; no provider restore/downgrade, full campaign, account or Task acceptance")
    packet["effects"] = [
        "Copy only the exact private legacy seed and captured provisioning input into the empty Gul data root",
        "Documented paired pre-upgrade backup/verify and Gul-only restore to a fresh recovery-upgrade directory",
        "Actual intended release Gul performs migrations; retain original rows/digests and automatic migration backups",
        "One READ_ONLY Session with BEFORE Turn, saved draft, stopped-Gul paired backup and Gul-only restore to a fresh recovery-restored directory",
        "Reopen that restored Gul with the same provider namespace; verify original binding/Run/Controller/creation/draft, AFTER Turn and original Close",
        "Two scripted numeric-loopback Responses and zero tool/WRITE/real-account requests; no provider namespace restoration",
        "Exact prepared Profile starts and original identity-bound logical/physical cleanup; native HOME/platform TMPDIR exception retained"]
    packet["approval_sha256"] = hashlib.sha256(live.canonical(packet)).hexdigest()
    return packet


class RecoveryTransport(loopback.Transport):
    def _reserve_response(self, body):
        users = [x for x in body.get("input", []) if isinstance(x, dict) and x.get("role") == "user"]
        content = users[-1].get("content", []) if users else []
        text = "".join(x.get("text", "") for x in content
                       if isinstance(x, dict) and x.get("type") in ("input_text", "text"))
        with self.lock:
            if self.calls >= 2 or text != (BEFORE, AFTER)[self.calls]:
                raise ValueError("recovery prompt/order/budget differs")
            self.calls += 1
            return self.calls


def main():
    path = os.environ.get("GUL_RECOVERY_LIVE_REQUEST")
    if not path:
        raise ValueError("GUL_RECOVERY_LIVE_REQUEST must name an explicit private request")
    request = live.checked_json(live.private(path, False))
    packet = preflight(request)
    print(json.dumps(packet, sort_keys=True), flush=True)
    if os.environ.get("GUL_LIVE_EXECUTE") != "1":
        return
    if os.environ.get("GUL_LIVE_APPROVAL_SHA256") != packet["approval_sha256"]:
        raise ValueError("operation-time approval must bind this exact recovery packet")
    loopback.run_native(request, packet, driver_args=("-release-recovery",),
                        transport_factory=lambda request, packet, baseline: RecoveryTransport(request))


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print(json.dumps({"schema": "gul.release-recovery-failure/v1", "status": "failed",
                          "reason": str(error), "native_pass": False}), file=sys.stderr)
        sys.exit(1)
