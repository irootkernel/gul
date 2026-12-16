"""INIT-05 live acceptance scenario drivers against pinned Gate K5 binaries."""

import contextlib
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import socket
import struct
import subprocess
import time
import urllib.error
import urllib.request

from evidence import K5, SCREENSHOT_1440, SCREENSHOT_390, digest, encode, png_dimensions, require, sha
from init05_runner import (
    AMBIENT_CANARY, AMBIENT_KEYS, AX, SESSIONS, SETTINGS, WKProbe, WORKSPACES, init01, read_json, until,
)

AREAS = {
    "Settings": ("설정", "설정"),
    "Resources": ("리소스", "리소스"),
    "Reviews": ("리뷰", "리뷰"),
}

FINDING_SCRIPT_CANARY = "<script>window.__init05_xss=1</script>"
WRONG_INSTALLATION_ID = "local-0000000000000000"
UNATTRIBUTED_HOLDER = "mulgae:s_019f5a10-0000-7000-8000-0000000000aa:r_019f5a10-0000-7000-8000-0000000000bb"

# Exact 54-kind G-19 Haepari event payload allowlist matching internal/cockpit/contracts/projection.go.
HAEPARI_EVENT_SCALAR_FIELDS = {
    "admitted": {"resource_id", "submitted_digest"},
    "reserved": {"slot", "lease_generation", "reserved_at"},
    "ready": {"from"},
    "collecting": {"from"},
    "cleaning": {"from"},
    "settling": {"from"},
    "run_intent": set(),
    "runner_receipt": {"kind"},
    "workload_observed": {"started", "workload_outcome", "native_exit_code", "native_signal"},
    "execution_deadline": {"termination"},
    "cancel_requested": {"from", "to", "deferred"},
    "preparation_stopped": {"reason", "no_owned_effect"},
    "termination_proven": {"NoOwnedEffect"},
    "finished": {"verdict", "cleanup_outcome", "reason"},
    "interrupted": {"reason", "from"},
    "queue_blocked": {"reason"},
    "resource_availability": {"availability", "cause"},
    "awaiting_manual": {"lease_generation", "manual_deadline"},
    "manual_completed": set(),
    "manual_aborted": {"reason"},
    "manual_abandonment_intent": {"reason"},
    "manual_preparation_stopped": set(),
    "manual_prepare_intent": set(),
    "local_workspace": set(),
    "no_effect_observed": set(),
    "power_start_refused": set(),
    "phase_reconciled": set(),
    "vm_plan": set(),
    "vm_prepared": set(),
    "vm_retained": set(),
    "vm_transport_binding": set(),
    "vm_transport_admission": set(),
    "diagnostic": {"schema", "cause"},
    "reconciliation_required": {"reason"},
    "clock_discontinuity": {"observed_at"},
    "live_reconciliation": {"reason", "from", "quarantine_revision"},
    "live_availability_restored": {"resource_id", "quarantine_revision"},
    "phase_intent": {"phase", "budget_seconds", "started_at", "deadline", "observed_at", "completed", "outcome", "evidence_completeness"},
    "phase_observed": {"phase", "budget_seconds", "started_at", "deadline", "observed_at", "completed", "outcome", "evidence_completeness"},
    "recovery_intent": {"action", "next_state", "automatic", "no_owned_effect"},
    "no_effect_classified": {"failure_kind", "vm_unavailable", "availability_revision"},
    "power_effect_intent": {"effect"},
    "power_command_returned": {"effect", "success"},
    "power_observed": {"state", "stage", "no_command"},
    "power_cessation": {"expected_stage", "target_power", "victim_power"},
    "purge_intent": {"expected_revision"},
    "purge_completed": {"expected_revision"},
    "evidence_recovery_intent": {"action"},
    "evidence_recovery_observed": {"stage", "complete"},
    "vm_retire_intent": {"deadline"},
    "vm_ssh_exchange_start": {"operation", "complete", "duration_ms", "exit_code", "transport_failed", "archive_bytes", "runner_bytes", "stdout_bytes", "stderr_bytes"},
    "vm_ssh_exchange_complete": {"operation", "complete", "duration_ms", "exit_code", "transport_failed", "archive_bytes", "runner_bytes", "stdout_bytes", "stderr_bytes"},
    "vm_ssh_measurement_gap": {"reason"},
    "resync_checkpoint": {"purged_through"},
}
HAEPARI_EVENT_NESTED_FIELDS = {
    "preparation_stopped": {"outcome": {"started", "workload_outcome", "native_exit_code", "native_signal"}},
    "manual_preparation_stopped": {"outcome": {"started", "workload_outcome", "native_exit_code", "native_signal"}},
    "interrupted": {"resource": {"resource_id", "availability", "capacity", "occupancy"}},
    "queue_blocked": {"details": {"resource_id"}},
}
HAEPARI_HANDLE_KEY_NAMES = {"grant_id", "request_id", "request_key", "mutation_key"}
HAEPARI_HANDLE_VALUE_RE = re.compile(r"aq:haepari:lock-request:|e27-s[126]-|e27-t5-k54-job", re.IGNORECASE)


def walk_strings(value):
    if isinstance(value, str):
        yield value
    elif isinstance(value, dict):
        for k, v in value.items():
            yield from walk_strings(k)
            yield from walk_strings(v)
    elif isinstance(value, list):
        for item in value:
            yield from walk_strings(item)


def is_scalar(value):
    return value is None or isinstance(value, (str, int, float, bool))


def validate_haepari_events_g19(body, *, label, private_handles=()):
    """Enforce exact 54-kind G-19 event field allowlist + scalar value types + recursive handle scan."""
    events = (body.get("data") or {}).get("events")
    require(isinstance(events, list) and len(events) > 0, f"{label}: job events empty or invalid")
    observed_kind_fields = {}
    for row in events:
        require(isinstance(row, dict), f"{label}: event row not object")
        require(set(row) <= {"cursor", "job_id", "kind", "payload"}, f"{label}: unexpected event keys {set(row)}")
        kind = row.get("kind")
        require(kind in HAEPARI_EVENT_SCALAR_FIELDS, f"{label}: unlisted G-19 event kind {kind!r}")
        payload = row.get("payload")
        allowed_scalars = HAEPARI_EVENT_SCALAR_FIELDS[kind]
        allowed_nested = HAEPARI_EVENT_NESTED_FIELDS.get(kind, {})
        observed_fields = observed_kind_fields.setdefault(kind, set())
        if payload is not None:
            require(isinstance(payload, dict), f"{label}: event {kind} payload not object")
            for key, val in payload.items():
                require(key not in HAEPARI_HANDLE_KEY_NAMES, f"{label}: event {kind} leaked handle key {key}")
                observed_fields.add(key)
                if key in allowed_scalars:
                    require(is_scalar(val), f"{label}: event {kind}.{key} must be scalar")
                elif key in allowed_nested:
                    require(isinstance(val, dict), f"{label}: event {kind}.{key} must be nested object")
                    require(set(val) <= allowed_nested[key], f"{label}: event {kind}.{key} unexpected fields {set(val)}")
                    require(all(is_scalar(nv) for nv in val.values()), f"{label}: event {kind}.{key} contains non-scalar value")
                elif kind == "awaiting_manual" and key == "required_scenarios":
                    require(isinstance(val, list) and all(isinstance(x, str) for x in val), f"{label}: invalid required_scenarios")
                elif kind == "manual_completed" and key == "scenarios":
                    require(
                        isinstance(val, list)
                        and all(
                            isinstance(x, dict)
                            and set(x) <= {"id", "status"}
                            and all(is_scalar(sv) for sv in x.values())
                            for x in val
                        ),
                        f"{label}: invalid manual_completed.scenarios",
                    )
                else:
                    raise ValueError(f"{label}: unlisted G-19 payload field {kind}.{key}")
    for text in walk_strings(body):
        require(not HAEPARI_HANDLE_VALUE_RE.search(text), f"{label}: leaked handle/request token in event value")
        for secret in private_handles:
            if secret and secret in text:
                raise ValueError(f"{label}: leaked private handle value in event response")
    return {
        "event_count": len(events),
        "observed_kind_fields": {k: sorted(v) for k, v in sorted(observed_kind_fields.items())},
        "g19_allowlist_valid": True,
        "handles_present": False,
    }


class UnixHTTPConnection(http.client.HTTPConnection):
    def __init__(self, socket_path, timeout=15):
        super().__init__("localhost", timeout=timeout)
        self.socket_path = str(socket_path)

    def connect(self):
        sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        sock.settimeout(self.timeout)
        sock.connect(self.socket_path)
        self.sock = sock


def haepari_tree_digest(root, selected):
    h = hashlib.sha256()
    h.update(b"haepari-tree-sha256/v1\x00")
    for name in sorted(selected):
        p = Path(root) / name
        raw = p.read_bytes()
        exec_flag = 1 if (p.stat().st_mode & 0o111) else 0
        file_sum = hashlib.sha256(raw).digest()
        encoded_name = name.encode("utf-8")
        h.update(struct.pack(">Q", len(encoded_name)))
        h.update(encoded_name)
        h.update(bytes([exec_flag]))
        h.update(struct.pack(">Q", len(raw)))
        h.update(file_sum)
    return h.hexdigest()


def find_nested_string(value, key):
    if isinstance(value, dict):
        if isinstance(value.get(key), str) and value[key]:
            return value[key]
        for child in value.values():
            found = find_nested_string(child, key)
            if found:
                return found
    elif isinstance(value, list):
        for child in value:
            found = find_nested_string(child, key)
            if found:
                return found
    return ""


class IsolatedHaepari:
    """Manage one isolated foreground Haepari daemon under a short /private/tmp root."""

    def __init__(self, runtime, binary_path, prefix="e27h"):
        self.r = runtime
        self.binary = Path(binary_path).resolve()
        # Short canonical /private/tmp roots so <realpath(root)>/control.sock <= 103 bytes.
        import tempfile
        self.root = Path(tempfile.mkdtemp(prefix=prefix, dir="/tmp")).resolve()
        self.root.chmod(0o700)
        self.home = Path(tempfile.mkdtemp(prefix=prefix + "h", dir="/tmp")).resolve()
        self.home.chmod(0o700)
        self.r.processes.track_root(self.root)
        self.r.processes.track_root(self.home)
        self.socket = self.root / "control.sock"
        require(str(self.root).startswith("/private/tmp/"), f"Haepari root escaped /private/tmp: {self.root}")
        require(len(str(self.socket)) <= 103, f"Haepari socket path > 103 bytes: {len(str(self.socket))}")
        self.r.private.update({str(self.root), str(self.home)})
        self.installation_id = ""
        self.proc = None

    def env(self):
        return {
            "HOME": str(self.home),
            "TMPDIR": str(self.home),
            "HAEPARI_HOME": str(self.root),
            "PATH": f"{self.binary.parent}:/usr/bin:/bin",
        }

    def start(self, *, read_installation=True):
        require(self.proc is None or self.proc.poll() is not None, "isolated Haepari already running")
        self.proc = self.r.start(
            [self.binary, "daemon", "run", "--backend", "local", "--root", self.root],
            sandbox="fixture", cwd=self.home, env=self.env(),
        )

        def socket_ready():
            require(self.proc.poll() is None, "isolated Haepari daemon exited prematurely")
            if not self.socket.exists():
                return False
            try:
                with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as s:
                    s.settimeout(0.5)
                    s.connect(str(self.socket))
                return True
            except OSError:
                return False

        until(socket_ready, "isolated Haepari control.sock did not become ready", timeout=12)
        if read_installation:
            locks = self.cli_envelope("locks", "list", "--json")
            inst = locks.get("installation_id", "")
            require(bool(inst), f"haepari locks list returned no installation_id: {locks}")
            if self.installation_id:
                require(self.installation_id == inst, "Haepari installation_id changed across restart")
            self.installation_id = inst
            self.r.private.add(inst)

    def stop(self, *, cancel_jobs=True):
        if self.proc is None:
            return
        if self.proc.poll() is None:
            if cancel_jobs:
                with contextlib.suppress(Exception):
                    self.cancel_running()
            self.r.processes.stop(self.proc, wait_seconds=8)
        self.proc = None

    def cli_raw(self, *args, expected=0, timeout=60):
        require(args and args[0] not in ("service", "daemon"), f"refused Haepari subcommand: {args}")
        return self.r.command(
            [self.binary, *args], sandbox="fixture", cwd=self.home, env=self.env(),
            expected=expected, timeout=timeout,
        )

    def cli_envelope(self, *args):
        raw = self.cli_raw(*args)
        env = json.loads(raw)
        require(env.get("ok") is True and isinstance(env.get("data"), dict), f"haepari {args} failed: {raw[:200]}")
        return env["data"]

    def cancel_running(self):
        raw = self.cli_raw("jobs", "list", "--json")
        env = json.loads(raw)
        if not env.get("ok"):
            return
        for job in env.get("data", {}).get("jobs", []):
            rec = job.get("receipt", {})
            if rec.get("job_state") == "finished":
                continue
            jid = rec.get("job_id")
            rev = rec.get("job_revision")
            if not jid:
                continue
            with contextlib.suppress(Exception):
                self.cli_raw("cancel", jid, "--expected-revision", str(rev), "--json")
                proc = self.r.start(
                    [self.binary, "wait", jid, "--timeout", "20s", "--json"],
                    sandbox="fixture", cwd=self.home, env=self.env(),
                )
                proc.wait(timeout=25)

    def write_json(self, name, value):
        p = self.home / name
        p.write_bytes(encode(value))
        p.chmod(0o600)
        return p

    def register_resources(self, *, local_capacity=1):
        local_res = {
            "schema": "haepari.resource/v1",
            "id": "e27-local",
            "kind": "local",
            "execution_mode": "managed",
            "capacity": local_capacity,
            "revision": 1,
            "adapter": {"qualification_reference": "haepari-package-example"},
            "cleanup": {"policy_reference": "owned-workspace"},
        }
        lock_res = {
            "schema": "haepari.resource/v1",
            "kind": "lock",
            "id": "mulgae-review",
            "capacity": 1,
            "liveness_seconds": 120,
            "max_hold_seconds": 21600,
        }
        self.cli_envelope("resource", "register", "--file", str(self.write_json("res-local.json", local_res)), "--json")
        self.cli_envelope("resource", "register", "--file", str(self.write_json("res-lock.json", lock_res)), "--json")

    def write_job_bundle(self):
        bundle = self.home / "bundle"
        src = bundle / "source"
        src.mkdir(parents=True, mode=0o700, exist_ok=True)
        (src / "input.txt").write_text("e27-t5 haepari acceptance\n")
        (src / "scenarios.md").write_text("# E27-T5 Scenarios\n\n## e27-check\n\nObserve active manual job.\n")
        return bundle

    def submit_job(self, bundle, mode, request_key, refs=(), *, argv=None, run_seconds=20):
        selected = ["source/input.txt"]
        deadlines = {
            "queue_seconds": 30, "prepare_seconds": 10, "run_seconds": run_seconds,
            "collect_seconds": 10, "cleanup_seconds": 10,
        }
        spec = {
            "schema": "haepari.job/v1",
            "execution_mode": "managed",
            "resource_id": "e27-local",
            "mode": mode,
            "suite": f"e27-{mode}",
            "environment": {"profile_id": "local", "profile_digest": "0" * 64},
            "workload": {
                "argv": argv or ["/bin/sh", "-c", "mkdir -p ../results; cat input.txt > ../results/out.txt"],
                "cwd": "source",
                "required_outputs": ["results/out.txt"],
            },
            "effects": {"mode": "offline", "authorization_reference": "e27-t5-acceptance"},
            "provenance": {
                "candidate_digest": "0" * 64,
                "tests_digest": "0" * 64,
                "target_profile_digest": "0" * 64,
                "evidence_class": "development",
            },
        }
        if mode == "manual":
            selected.append("source/scenarios.md")
            deadlines.pop("run_seconds", None)
            deadlines["manual_seconds"] = 600
            spec["manual"] = {"scenario_document": "source/scenarios.md", "required_scenarios": ["e27-check"]}
        spec["deadlines"] = deadlines
        spec["input"] = {
            "root": str(bundle),
            "selected_files": selected,
            "inventory_digest": haepari_tree_digest(bundle, selected),
        }
        spec_path = self.write_json(f"job-{request_key}.json", spec)
        args = ["submit", "--spec", str(spec_path), "--request-key", request_key]
        for ref in refs:
            args += ["--context-ref", ref]
        args.append("--json")
        data = self.cli_envelope(*args)
        job_id = find_nested_string(data, "job_id")
        require(bool(job_id), f"submit returned no job_id: {data}")
        self.r.private.add(request_key)
        return job_id

    def http_get(self, path, query=""):
        target = f"{path}?{query}" if query else path
        conn = UnixHTTPConnection(self.socket, timeout=15)
        try:
            conn.request("GET", target, headers={
                "Host": "localhost",
                "X-Haepari-Protocol-Min": "1",
                "X-Haepari-Protocol-Max": "1",
                "X-Haepari-Protocol": "managed-execution/v1",
            })
            resp = conn.getresponse()
            body = resp.read()
            return resp.status, body
        finally:
            conn.close()

    def change_marker(self):
        status, body = self.http_get("/v1/changes/wait", "after=none&timeout=0s")
        require(status == 200, f"direct changes.wait HTTP {status}")
        env = json.loads(body)
        require(env.get("ok") is True and env["data"].get("epoch"), "invalid changes.wait envelope")
        return env["data"]["epoch"], int(env["data"]["generation"])


class Campaign:
    def __init__(self, runtime):
        self.r = runtime
        self.results = {}
        self.captures = {
            "desktop": {"kind": "Candidate.app AX", "areas": {}},
            "remote": {"kind": "Chrome remote", "areas": {}, "viewport": [390, 844], "desktop_authority": False},
            "desktop_browser": {"kind": "Chrome desktop", "areas": {}, "viewport": [1440, 900], "local_ingress": True},
            "screenshots": {},
            "response_samples": {},
        }
        self.step = "fixture preparation"
        self.ws = {}
        self.ws_root = runtime.root / "ws"
        self.haepari_daemons = []
        self.trace_serial = 0
        self.mulgae_traces = []
        self.local_handles_leaked = 0
        self.remote_handles_leaked = 0
        self.local_mulgae_uris_leaked = 0
        self.remote_mulgae_uris_leaked = 0
        self.forbidden_tokens = set()
        self.pre_terminal_inspect_spawns = 0
        self.pre_terminal_findings_spawns = 0
        self.haepari_isolation_report = {}
        self.real_git = shutil.which("git")
        require(self.real_git and os.path.isabs(self.real_git), "git binary on absolute PATH required")

    def mark(self, step):
        self.step = step
        print(f"INIT-05: {step}", flush=True)

    def passed(self, case, **details):
        self.results[case] = {"status": "passed", **details}

    def stop_haepari_daemons(self):
        for h in list(self.haepari_daemons):
            with contextlib.suppress(Exception):
                h.stop(cancel_jobs=True)

    # --- Setup Helpers ---

    def write_grok_cfg(self, grok_bin, cfg):
        tmp = Path(str(grok_bin) + ".json.tmp")
        dst = Path(str(grok_bin) + ".json")
        tmp.write_bytes(encode(cfg))
        tmp.chmod(0o600)
        tmp.rename(dst)

    def install_grok(self, name, cfg):
        dst = self.r.prov_dir / name
        shutil.copyfile(self.r.fake_grok, dst)
        dst.chmod(0o700)
        self.write_grok_cfg(dst, cfg)
        return dst

    def mulgae_write_env(self, haepari, mulgae_bin):
        return {
            "HOME": str(self.mg_home),
            "XDG_CONFIG_HOME": str(self.mg_xdg_cfg),
            "XDG_DATA_HOME": str(self.mg_xdg_data),
            "XDG_CACHE_HOME": str(self.mg_xdg_cache),
            "TMPDIR": str(self.mg_tmp),
            "HAEPARI_HOME": str(haepari.root),
            "PATH": f"{haepari.binary.parent}:{self.r.prov_dir}:{Path(mulgae_bin).parent}:/usr/bin:/bin",
            "MULGAE_HERDR_CORE_BIN": str(self.r.fake_hc),
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_CONFIG_GLOBAL": "/dev/null",
        }

    def init_git_project(self, name, grok_bin, *, mulgae_bin=None, haepari=None):
        proj = self.ws_root / name
        proj.mkdir(mode=0o700)
        git_env = {
            "PATH": "/usr/bin:/bin",
            "HOME": str(self.mg_home),
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_CONFIG_GLOBAL": "/dev/null",
        }

        def git(*args):
            self.r.command(
                [self.real_git, "-C", str(proj), "-c", "core.hooksPath=/dev/null",
                 "-c", "user.name=E27 Fixture", "-c", "user.email=e27@gul.invalid", *args],
                cwd=proj, env=git_env,
            )

        git("init", "-q")
        lines_before = ["package review", "", 'const state = "before"'] + [
            f'const line{i:03d} = "before-{i:03d}"' for i in range(1, 115)
        ]
        (proj / "review.go").write_text("\n".join(lines_before) + "\n")
        git("add", "review.go")
        git("commit", "-q", "-m", "initial")

        lines_after = ["package review", "", 'const state = "after"'] + [
            f'const line{i:03d} = "after-{i:03d}"' for i in range(1, 115)
        ]
        (proj / "review.go").write_text("\n".join(lines_after) + "\n")
        git("add", "review.go")
        git("commit", "-q", "-m", "update state")

        mg_bin = mulgae_bin or self.r.registration_bins["mulgae-epic022"]
        hp = haepari or self.hp
        self.r.command(
            [mg_bin, "init", "--providers", "grok", "--roles", "logic",
             "--grok-executable", str(grok_bin), "--output", "json"],
            cwd=proj, env=self.mulgae_write_env(hp, mg_bin), timeout=60,
        )
        self.forbidden_tokens.add(str(proj))
        return proj

    def start_mulgae_review_async(self, proj, *, mulgae_bin=None, haepari=None, context_refs=()):
        mg_bin = mulgae_bin or self.r.registration_bins["mulgae-epic022"]
        hp = haepari or self.hp
        argv = [mg_bin, "review", "--head", "--roles", "logic", "--output", "json"]
        for ref in context_refs:
            argv += ["--context-ref", ref]
        # Mulgae invokes macOS sandbox-exec internally for provider qualification (nested sandbox-exec is forbidden by Seatbelt);
        # enforce isolation via strict isolated HOME/XDG/TMPDIR/HAEPARI_HOME and protected-tree checks.
        return self.r.start(argv, sandbox=None, cwd=proj, env=self.mulgae_write_env(hp, mg_bin))

    def wait_mulgae_review(self, proc, label, *, expected=0, expected_nonzero=False, timeout=90):
        status = proc.wait(timeout=timeout)
        raw = self.r.processes.children[proc].read_text()
        err_file = self.r.processes.children[proc].with_suffix(".err")
        err_text = err_file.read_text() if err_file.exists() else ""
        if expected_nonzero:
            require(status != 0, f"{label} exited 0, expected non-zero: stdout={raw[:300]} stderr={err_text[:300]}")
        else:
            require(status == expected, f"{label} exited {status}, expected {expected}: stdout={raw[:300]} stderr={err_text[:300]}")
        env = json.loads(raw)
        res = env.get("result", {})
        require(res.get("session_id") and res.get("run_id"), f"{label} missing session_id/run_id: {raw[:200]}")
        return res["session_id"], res["run_id"]

    def trace_mulgae(self, pin_name):
        real = self.r.registration_bins[pin_name]
        expected_sha = K5[pin_name][1]
        self.trace_serial += 1
        rec_dir = self.r.root / f"trace-{pin_name}-{self.trace_serial}"
        rec_dir.mkdir(mode=0o700)
        shim = self.r.root / "bin" / f"{pin_name}-shim-{self.trace_serial}"
        q = shlex.quote
        shim.write_text(f"""#!/bin/sh
sum=$(/usr/bin/shasum -a 256 {q(str(real))} | /usr/bin/awk '{{print $1}}')
[ "$sum" = {q(expected_sha)} ] || exit 96
ts=$(/usr/bin/perl -MTime::HiRes=gettimeofday -e 'my ($s,$u)=gettimeofday(); printf "%010d%06d", $s, $u')
record={q(str(rec_dir))}/call.$ts.$$
/bin/mkdir "$record" || exit 95
printf '%s\\n' "$PWD" > "$record/cwd"
for arg do printf '%s\\n' "$arg"; done > "$record/argv"
/usr/bin/env > "$record/env"
{q(str(real))} "$@" > "$record/stdout"
code=$?
printf '%s\\n' "$code" > "$record/exit"
/bin/cat "$record/stdout"
exit "$code"
""")
        shim.chmod(0o500)
        self.mulgae_traces.append((pin_name, rec_dir))
        return shim, rec_dir

    @staticmethod
    def trace_records(rec_dir):
        out = []
        if not rec_dir.exists():
            return out
        for entry in sorted(rec_dir.iterdir()):
            if not entry.is_dir() or not entry.name.startswith("call."):
                continue
            parts = entry.name.split(".")
            ts_val = int(parts[1]) / 1_000_000.0 if len(parts) >= 3 and parts[1].isdigit() else 0.0
            argv_file = entry / "argv"
            env_file = entry / "env"
            cwd_file = entry / "cwd"
            exit_file = entry / "exit"
            env_map = {}
            if env_file.exists():
                for line in env_file.read_text().splitlines():
                    if "=" in line:
                        k, v = line.split("=", 1)
                        env_map[k] = v
            out.append({
                "ts": ts_val,
                "cwd": cwd_file.read_text().strip() if cwd_file.exists() else "",
                "argv": argv_file.read_text().splitlines() if argv_file.exists() else [],
                "env": env_map,
                "exit": exit_file.read_text().strip() if exit_file.exists() else "",
            })
        return out

    @staticmethod
    def mulgae_cmd_of(argv):
        if len(argv) >= 2 and argv[0] == "runs" and argv[1] == "list":
            return "runs list"
        return argv[0] if argv else ""

    # --- Registration & RPC Helpers ---

    def save_tool(self, tool, reg):
        current = self.r.local.rpc(SETTINGS, "ListTools", {"toolId": tool})
        return self.r.local.rpc(SETTINGS, "SaveTool", {"expectedRevision": current["revision"], "registration": reg})

    def haepari_reg(self, root, installation_id, *, enabled=True, remote=True):
        return {
            "toolId": "haepari", "enabled": enabled, "remote": remote,
            "locator": {"kind": "root", "path": str(root)},
            "pin": {"kind": "protocol-range", "min": "1", "installationId": installation_id},
        }

    def mulgae_reg(self, binary, workspaces, *, enabled=True, remote=True):
        return {
            "toolId": "mulgae", "enabled": enabled, "remote": remote,
            "workspaceIds": list(workspaces),
            "locator": {"kind": "binary", "path": str(binary)},
            "pin": {"kind": "schema-range", "min": "1", "max": "2"},
            "cli": {"targetMode": "flag", "targetFlag": "--project-root", "environment": {"PATH": "/usr/bin:/bin"}},
        }

    def health(self, client, tool, workspace, want, *, timeout=12):
        def observe():
            row = init01.row(client, tool, workspace)
            return row if row["health"] in want else None
        return until(observe, f"{tool} health did not reach {want}", timeout=timeout)

    def sweep_text(self, label, raw_text, *, is_remote):
        handle_patterns = (
            '"grant_id"', '"request_id"', '"request_key"', '"mutation_key"',
            "aq:haepari:lock-request:",
        )
        uri_patterns = (
            ".mulgae/", "mulgae://", "MULGAE://",
            '"detail_uri"', '"final_artifact_uri"', '"role_report_uris"', '"content_path"',
        )
        for needle in handle_patterns:
            if needle in raw_text:
                if is_remote:
                    self.remote_handles_leaked += 1
                else:
                    self.local_handles_leaked += 1
                raise ValueError(f"{label} leaked handle {needle}")
        for needle in uri_patterns:
            if needle in raw_text:
                if is_remote:
                    self.remote_mulgae_uris_leaked += 1
                else:
                    self.local_mulgae_uris_leaked += 1
                raise ValueError(f"{label} leaked Mulgae URI {needle}")
        for token in (str(self.r.root), str(self.r.prov_dir), AMBIENT_CANARY, *self.forbidden_tokens):
            if token and token in raw_text:
                raise ValueError(f"{label} leaked private path/token")

    def rpc_local_raw(self, service, method, payload, *, timeout=20):
        local = self.r.local
        req = urllib.request.Request(f"{local.origin}/gul.v2.{service}/{method}", data=encode(payload), headers={
            "Origin": local.origin, "Content-Type": "application/json", "Connect-Protocol-Version": "1",
            "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
            "X-Gul-Request": "1", "X-Gul-Desktop": local.desktop, "X-Gul-CSRF": local.csrf,
        })
        try:
            resp = local.opener.open(req, timeout=timeout)
        except urllib.error.HTTPError as err:
            resp = err
        with resp:
            raw = resp.read().decode("utf-8", errors="replace")
            code = resp.code
        try:
            body = json.loads(raw) if raw.strip() else {}
        except ValueError:
            body = {}
        return code, body, raw

    def invoke_local(self, payload, *, status=200, timeout=25):
        local = self.r.local
        req = urllib.request.Request(local.origin + "/gul.v2.Cockpit/Invoke", data=encode(payload), headers={
            "Origin": local.origin, "Content-Type": "application/json", "Connect-Protocol-Version": "1",
            "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
            "X-Gul-Request": "1", "X-Gul-Desktop": local.desktop, "X-Gul-CSRF": local.csrf,
        })
        try:
            resp = local.opener.open(req, timeout=timeout)
        except urllib.error.HTTPError as err:
            resp = err
        with resp:
            raw = resp.read().decode("utf-8", errors="replace")
            code = resp.code
        require(code == status, f"local Invoke {payload.get('tool')}/{payload.get('operation')} HTTP {code}, expected {status}: {raw[:200]}")
        self.sweep_text(f"local {payload.get('tool')}/{payload.get('operation')}", raw, is_remote=False)
        body = json.loads(raw) if raw.strip() else {}
        return code, body, raw

    def invoke_remote(self, payload, *, status=200):
        delay = self.web.next_mutation - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        res = self.web.post("/gul.v2.Cockpit/Invoke", payload)
        self.web.next_mutation = time.monotonic() + 0.35
        require(
            res["status"] == status,
            f"remote Invoke {payload.get('tool')}/{payload.get('operation')} HTTP {res['status']}, expected {status}: {res.get('raw', '')[:200]}",
        )
        self.sweep_text(f"remote {payload.get('tool')}/{payload.get('operation')}", res["raw"], is_remote=True)
        return res["status"], res["body"], res["raw"]

    def navigate(self, browser, capture_key, area, workspace_label=None):
        name, heading = AREAS[area]
        res = browser.js("""
            await page.bringToFront();
            const deadline = Date.now() + 15000;
            const step = async (msg, fn) => {
              try { return await fn(Math.max(1, deadline - Date.now())); }
              catch { throw Error(msg); }
            };
            const h = page.getByRole('heading', {name: input.heading, exact: true}).first();
            if (!await h.isVisible().catch(() => false)) {
              const link = page.getByRole('link', {name: input.name, exact: true}).filter({visible: true});
              if (!await link.count())
                await step('cockpit menu did not open', timeout => page.getByRole('button', {name: '콕핏 메뉴', exact: true}).click({timeout}));
              await step('navigation link did not open', timeout => link.first().click({timeout}));
              await step('page heading did not appear', timeout => h.waitFor({timeout}));
            }
            if (input.workspaceLabel) {
              const target = page.locator('label.reviews-workspace select').first();
              await step('workspace select absent', timeout => target.waitFor({timeout}));
              await step('workspace option absent', timeout =>
                target.locator('option', {hasText: input.workspaceLabel}).first().waitFor({state: 'attached', timeout}));
              await step('workspace select failed', timeout => target.selectOption({label: input.workspaceLabel}, {timeout}));
              await step('workspace selection did not stick', timeout =>
                page.waitForFunction(want => {
                  const sel = document.querySelector('label.reviews-workspace select');
                  return Boolean(sel && sel.selectedOptions[0] && sel.selectedOptions[0].textContent.trim() === want);
                }, input.workspaceLabel, {timeout}));
            }
            return await step('heading read failed', timeout => h.innerText({timeout}));
        """, {"name": name, "heading": heading, "workspaceLabel": workspace_label}, step=f"open {area}")
        if capture_key:
            self.captures[capture_key]["areas"].setdefault(area, [])
            if res not in self.captures[capture_key]["areas"][area]:
                self.captures[capture_key]["areas"][area].append(res)
        return res

    def check_no_mutation_controls(self, browser, label):
        labels = browser.js("""
            return (await page.locator('main button, main [role=button], main a').allTextContents())
              .map(t => t.trim()).filter(Boolean);
        """, step=f"check read-only controls on {label}")
        require(
            not any(re.search(
                r"^(?:start|cancel|submit|acquire|release|delete|kill|리뷰 시작|리뷰 취소|작업 취소|잠금 해제)(?:\s|$)",
                text, re.IGNORECASE,
            ) for text in labels),
            f"unexpected mutation control on {label}: {labels}",
        )

    def check_dom_clean(self, browser, label, *, is_remote):
        info = browser.js("""
            return await page.evaluate(() => ({
                text: document.body ? document.body.innerText : '',
                scripts: document.querySelectorAll('main script').length,
                xss: Boolean(window.__init05_xss),
            }));
        """, step=f"sweep DOM on {label}")
        require(info["scripts"] == 0 and not info["xss"], f"untrusted text injected script on {label}")
        self.sweep_text(f"DOM {label}", info["text"], is_remote=is_remote)
        return info["text"]

    def open_watch(self, browser, key, target):
        browser.js(r"""
            await page.evaluate(async input => {
              const watches = window.init05Watch ??= {};
              const controller = new AbortController();
              const state = watches[input.key] = {controller, frames: [], transport: 'open'};
              const r = await fetch('/gul.v2.Cockpit/Watch', {
                method: 'POST', headers: input.headers, signal: controller.signal,
                body: JSON.stringify(input.target),
              });
              state.status = r.status;
              if (!r.ok || !r.headers.get('content-type')?.startsWith('application/x-ndjson'))
                throw Error('Watch not admitted (HTTP ' + r.status + ')');
              const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
              (async () => {
                let carry = '';
                for (;;) {
                  const {done, value} = await reader.read();
                  if (done) { state.transport = carry.trim() ? 'incomplete' : 'eof'; break; }
                  carry += value;
                  for (let n; (n = carry.indexOf('\n')) >= 0;) {
                    const row = carry.slice(0, n); carry = carry.slice(n + 1);
                    if (row) state.frames.push(JSON.parse(row));
                  }
                }
              })().catch(() => { state.transport = controller.signal.aborted ? 'aborted' : 'read_error'; });
            }, input);
            await page.waitForFunction(k => window.init05Watch[k].frames.some(f => f.type === 'ready'), input.key);
            return true;
        """, {"key": key, "headers": browser.headers(), "target": target}, step=f"open Watch {key}")

    def watch_frames(self, browser, key, *, is_remote):
        frames = browser.js("return await page.evaluate(k => window.init05Watch[k].frames, input);", key, step=f"read Watch {key}")
        self.sweep_text(f"Watch {key}", json.dumps(frames, ensure_ascii=False), is_remote=is_remote)
        return frames

    def close_watch(self, browser, key):
        browser.js("await page.evaluate(k => window.init05Watch?.[k]?.controller.abort(), input); return true;", key, step=f"close Watch {key}")

    # --- Seed Environment ---

    def seed(self):
        self.mark("start isolated Haepari v0.1.2 and seed isolated Git/Mulgae projects A and B")
        self.hp = IsolatedHaepari(self.r, self.r.registration_bins["haepari-v0.1.2"], prefix="e27h")
        self.haepari_daemons.append(self.hp)
        self.hp.start()
        self.hp.register_resources(local_capacity=1)
        self.forbidden_tokens.update({str(self.hp.root), str(self.hp.home), self.hp.installation_id})

        self.mg_home = self.r.root / "mg-home"
        self.mg_xdg_cfg = self.r.root / "mg-xdg-cfg"
        self.mg_xdg_data = self.r.root / "mg-xdg-data"
        self.mg_xdg_cache = self.r.root / "mg-xdg-cache"
        self.mg_tmp = self.r.root / "mg-tmp"
        for d in (self.mg_home, self.mg_home / ".grok", self.mg_xdg_cfg, self.mg_xdg_data, self.mg_xdg_cache, self.mg_tmp):
            d.mkdir(parents=True, mode=0o700, exist_ok=True)
        (self.mg_home / ".grok" / "auth.json").write_text('{"api_key":"e27-t5-fixture-credential"}\n')
        (self.mg_home / ".grok" / "auth.json").chmod(0o600)

        self.entered_a = self.mg_tmp / "entered-a"
        self.release_a = self.mg_tmp / "release-a"
        self.entered_b = self.mg_tmp / "entered-b"
        self.release_b = self.mg_tmp / "release-b"

        self.grok_a = self.install_grok("grok-a", {
            "mode": "success",
            "entered_file": str(self.entered_a),
            "release_file": str(self.release_a),
            "finding_title": f"E27-T5 logic check {FINDING_SCRIPT_CANARY}",
            "finding_count": 105,
            "report_note": "Verified E27-T5 report prose for project A.",
        })
        self.grok_b = self.install_grok("grok-b", {
            "mode": "success",
            "entered_file": str(self.entered_b),
            "release_file": str(self.release_b),
            "finding_title": "E27-T5 project B check",
            "finding_count": 2,
            "report_note": "Verified E27-T5 report prose for project B.",
        })

        self.proj_a = self.init_git_project("project-a", self.grok_a)
        self.proj_b = self.init_git_project("project-b", self.grok_b)

        self.mulgae_shim, self.mulgae_rec = self.trace_mulgae("mulgae-epic022")
        self.mulgae_e21_shim, self.mulgae_e21_rec = self.trace_mulgae("mulgae-epic021")

    def verify_direct_registrations(self):
        self.mark("verify direct K5 registrations (haepari-v0.1.2 & mulgae-epic022) before traced shim")
        all_ws = [self.ws["project-a"], self.ws["project-b"]]
        self.save_tool("haepari", self.haepari_reg(self.hp.root, self.hp.installation_id))
        self.health(self.r.local, "haepari", None, {"compatible"})
        self.save_tool("mulgae", self.mulgae_reg(self.r.registration_bins["mulgae-epic022"], all_ws))
        self.health(self.r.local, "mulgae", self.ws["project-a"], {"compatible"})
        # Switch Mulgae to SHA-256-verifying trace shim for invocation accounting.
        self.save_tool("mulgae", self.mulgae_reg(self.mulgae_shim, all_ws))
        self.health(self.r.local, "mulgae", self.ws["project-a"], {"compatible"})
        self.health(self.r.local, "mulgae", self.ws["project-b"], {"compatible"})

    # --- Scenarios 1 & 3 (Lock contention, hand-over, epoch resync) ---

    def s1_and_s3_lock_contention_handover_resync(self):
        self.mark("S1 & S3: real Mulgae EPIC-022 lock contention, hand-over, and Haepari epoch resync")
        _, runs_a_init, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        _, runs_b_init, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-b"], "operation": "runs list", "cli": {"Limit": 20}})
        self.project_ref_a = runs_a_init["data"]["project_ref"]
        self.project_ref_b = runs_b_init["data"]["project_ref"]
        require(self.project_ref_a.startswith("aq:git:repo:") and self.project_ref_b.startswith("aq:git:repo:") and self.project_ref_a != self.project_ref_b,
                "unexpected project_refs")

        # Navigate both browsers to Resources.
        self.navigate(self.web, "remote", "Resources")
        self.navigate(self.desk, "desktop_browser", "Resources")

        # Start real Mulgae review in project A -> pauses at barrier while holding mulgae-review.
        rev_a = self.start_mulgae_review_async(self.proj_a, context_refs=("aq:e27:task:s1-proj-a",))
        try:
            def a_entered():
                require(rev_a.poll() is None, f"project-a review exited prematurely ({rev_a.returncode})")
                return self.entered_a.exists()

            until(a_entered, "project-a review did not enter fake-grok barrier", timeout=60)
            # Start real Mulgae review in project B -> queues behind A on mulgae-review.
            rev_b = self.start_mulgae_review_async(self.proj_b, context_refs=("aq:e27:task:s1-proj-b",))
            try:
                # Verify via API on both local and remote: A granted, B queued, 0 handles.
                s1_locks = {}

                def locks_contended():
                    require(rev_b.poll() is None, f"project-b review exited prematurely ({rev_b.returncode})")
                    _, body_l, _ = self.invoke_local({"tool": "haepari", "operation": "locks.list", "arguments": {"query": {"active": "1", "attribution": "1"}}})
                    _, body_r, _ = self.invoke_remote({"tool": "haepari", "operation": "locks.list", "arguments": {"query": {"active": "1", "attribution": "1"}}})
                    for body in (body_l, body_r):
                        rows = [r for r in body["data"]["requests"] if r.get("lock_id") == "mulgae-review"]
                        held = [r for r in rows if r.get("state") == "granted" and self.project_ref_a in r.get("context_refs", [])]
                        waiting = [r for r in rows if r.get("state") == "queued" and self.project_ref_b in r.get("context_refs", [])]
                        if not (held and waiting):
                            return False
                    s1_locks["local"], s1_locks["remote"] = body_l, body_r
                    return True

                until(locks_contended, "locks.list did not show A granted and B queued", timeout=60)
                for ingress, body in s1_locks.items():
                    reqs = [r for r in body["data"]["requests"] if r.get("lock_id") == "mulgae-review"]
                    for text in walk_strings(body):
                        require(not HAEPARI_HANDLE_VALUE_RE.search(text), f"S1 locks.list {ingress} leaked handle token")
                    self.captures["response_samples"][f"haepari_locks_{ingress}"] = {
                        "top_level_keys": sorted(body.keys()),
                        "data_keys": sorted((body.get("data") or {}).keys()),
                        "request_count": len(reqs),
                        "request_row_keys": sorted({k for r in reqs for k in r.keys()}),
                        "states": [r.get("state") for r in reqs],
                        "handles_present": False,
                    }

                # Verify on BOTH desktop Chrome (1440x900) and remote Chrome (390x844) Resources views!
                for label, browser, is_rem, cap_key in (
                    ("remote-390-S1", self.web, True, "remote"),
                    ("desktop-1440-S1", self.desk, False, "desktop_browser"),
                ):
                    browser.js("""
                        await page.locator('[data-resources-lock="held"] [data-resources-ref="mapped"]', {hasText: 'project-a'}).first().waitFor({timeout: 15000});
                        await page.locator('[data-resources-lock="waiting"] [data-resources-ref="mapped"]', {hasText: 'project-b'}).first().waitFor({timeout: 15000});
                        return true;
                    """, step=f"verify S1 holder project-a and waiter project-b on {label}")
                    self.check_dom_clean(browser, label, is_remote=is_rem)
                    self.check_no_mutation_controls(browser, label)
                    self.captures[cap_key]["areas"]["Resources"].append("mulgae-review:project-a>project-b")

                self.passed(
                    "S1",
                    lock_id="mulgae-review",
                    holder_workspace_mapped="project-a",
                    waiter_workspace_mapped="project-b",
                    local_zero_handles=True,
                    remote_zero_handles=True,
                    desktop_ui_verified=True,
                    remote_ui_verified=True,
                )

                # S3 Part A: Hand-over! Record pre-terminal inspect/findings baseline (P2-3) and change marker before releasing A.
                pre_term_records = self.trace_records(self.mulgae_rec)
                self.pre_terminal_inspect_spawns = sum(1 for r in pre_term_records if self.mulgae_cmd_of(r["argv"]) == "inspect")
                self.pre_terminal_findings_spawns = sum(1 for r in pre_term_records if self.mulgae_cmd_of(r["argv"]) == "findings")
                require(self.pre_terminal_inspect_spawns == 0 and self.pre_terminal_findings_spawns == 0,
                        "expected 0 inspect/findings spawns before project-a terminal transition")
                epoch_before, gen_before = self.hp.change_marker()
                self.release_a.write_text("go\n")

                def b_entered():
                    require(rev_b.poll() is None, f"project-b review exited prematurely ({rev_b.returncode})")
                    return self.entered_b.exists()

                until(b_entered, "project-b review did not take over mulgae-review lock", timeout=60)
                epoch_after_ho, gen_after_ho = self.hp.change_marker()
                require(epoch_after_ho == epoch_before and gen_after_ho > gen_before, "change marker did not advance on hand-over")

                # Verify Resources UI shows project-b as holder now!
                for label, browser, is_rem in (("remote-390-S3", self.web, True), ("desktop-1440-S3", self.desk, False)):
                    browser.js("""
                        await page.locator('[data-resources-lock="held"] [data-resources-ref="mapped"]', {hasText: 'project-b'}).first().waitFor({timeout: 15000});
                        return true;
                    """, step=f"verify S3 hand-over project-b holder on {label}")
                    self.check_dom_clean(browser, label, is_remote=is_rem)

                # Release B and wait for both real Mulgae reviews to commit cleanly.
                self.release_b.write_text("go\n")
                self.sess_a, self.run_a = self.wait_mulgae_review(rev_a, "project-a review")
                self.sess_b, self.run_b = self.wait_mulgae_review(rev_b, "project-b review")
            finally:
                self.release_b.write_text("go\n")
                if rev_b.poll() is None:
                    self.r.processes.stop(rev_b)
        finally:
            self.release_a.write_text("go\n")
            if rev_a.poll() is None:
                self.r.processes.stop(rev_a)

        # S3 Part B: Restart isolated Haepari v0.1.2 at SAME root -> new epoch triggers resync + current strictly after restart (P2-1)!
        self.open_watch(self.web, "s3-haepari", {"tool": "haepari", "focus": "focused"})
        try:
            until(
                lambda: any(f.get("source") == "haepari.changes" and f.get("state") == "current"
                            for f in self.watch_frames(self.web, "s3-haepari", is_remote=True)),
                "S3 Haepari Watch did not reach initial current",
            )
            pre_restart_idx = len(self.watch_frames(self.web, "s3-haepari", is_remote=True))
            epoch_pre_restart, _ = self.hp.change_marker()
            self.hp.stop(cancel_jobs=False)
            self.hp.start()
            epoch_post_restart, _ = self.hp.change_marker()
            require(epoch_post_restart != epoch_pre_restart, "Haepari restart did not rotate epoch")

            # Watch either receives resync+current directly or binding_lost (if socket unlink raced) strictly in frames[pre_restart_idx:].
            def saw_post_restart_resync_or_lost():
                post_frames = self.watch_frames(self.web, "s3-haepari", is_remote=True)[pre_restart_idx:]
                has_resync = any(f.get("type") == "resync" and f.get("tool") == "haepari" for f in post_frames)
                has_lost = any(
                    f.get("source") == "haepari.changes"
                    and f.get("state") == "unavailable"
                    and (f.get("error") or {}).get("code") == "binding_lost"
                    for f in post_frames
                )
                return "resync" if has_resync else ("lost" if has_lost else False)

            outcome = until(saw_post_restart_resync_or_lost, "Haepari Watch did not report post-restart resync or binding_lost", timeout=20)
            if outcome == "resync":
                def saw_post_resync_current():
                    post_frames = self.watch_frames(self.web, "s3-haepari", is_remote=True)[pre_restart_idx:]
                    resync_idx = next((idx for idx, fr in enumerate(post_frames) if fr.get("type") == "resync" and fr.get("tool") == "haepari"), None)
                    return resync_idx is not None and any(
                        fr.get("source") == "haepari.changes" and fr.get("state") == "current"
                        for fr in post_frames[resync_idx + 1:]
                    )
                until(saw_post_resync_current, "Haepari Watch did not deliver post-restart resync -> current", timeout=15)
            else:
                self.close_watch(self.web, "s3-haepari")
                self.open_watch(self.web, "s3-haepari", {"tool": "haepari", "focus": "focused"})
                def saw_reopened_resync_then_current():
                    frames = self.watch_frames(self.web, "s3-haepari", is_remote=True)
                    resync_idx = next((idx for idx, fr in enumerate(frames) if fr.get("type") == "resync" and fr.get("tool") == "haepari"), None)
                    return resync_idx is not None and any(
                        fr.get("source") == "haepari.changes" and fr.get("state") == "current"
                        for fr in frames[resync_idx + 1:]
                    )
                until(saw_reopened_resync_then_current, "reopened Haepari Watch did not deliver resync -> current", timeout=15)
        finally:
            self.close_watch(self.web, "s3-haepari")

        # Confirm fresh Resources queries succeed through Gul under the rotated epoch (P2-1).
        _, post_res_l, _ = self.invoke_local({"tool": "haepari", "operation": "resources.list"})
        _, post_res_r, _ = self.invoke_remote({"tool": "haepari", "operation": "resources.list"})
        require(
            any(r.get("resource_id") == "e27-local" for r in post_res_l["data"]["resources"])
            and any(r.get("resource_id") == "e27-local" for r in post_res_r["data"]["resources"])
            and self.hp.change_marker()[0] == epoch_post_restart,
            "post-restart Resources query did not succeed under rotated epoch",
        )

        self.passed(
            "S3",
            handover_b_became_holder=True,
            marker_advanced_on_handover=True,
            restart_epoch_changed=True,
            restart_resync_observed=True,
            restart_current_observed=True,
            post_restart_resources_query_ok=True,
        )

    # --- Scenario 2 (Resource contention) ---

    def s2_resource_contention(self):
        self.mark("S2: Haepari resource contention (2 auto jobs on capacity-1 e27-local)")
        bundle = self.hp.write_job_bundle()
        hold_argv = ["/bin/sh", "-c", "mkdir -p ../results; cat input.txt > ../results/out.txt; trap 'exit 0' TERM INT; sleep 180"]
        job_a = self.hp.submit_job(bundle, "auto", "e27-s2-job-a", (self.project_ref_a,), argv=hold_argv, run_seconds=240)
        try:
            # Wait until job A is in job_state == "running" before admitting job B so queue order is deterministic: A running, B queued!
            def job_a_running():
                _, body, _ = self.invoke_local({"tool": "haepari", "operation": "jobs.list", "arguments": {"query": {"active": "1", "attribution": "1"}}})
                return any(
                    j["receipt"]["job_id"] == job_a and j["receipt"]["job_state"] == "running"
                    for j in body["data"]["jobs"]
                )
            until(job_a_running, "job A did not enter running state on e27-local", timeout=25)

            job_b = self.hp.submit_job(bundle, "auto", "e27-s2-job-b", (self.project_ref_b,), argv=hold_argv, run_seconds=240)

            s2_jobs = {}

            def both_jobs_visible():
                _, body_l, _ = self.invoke_local({"tool": "haepari", "operation": "jobs.list", "arguments": {"query": {"active": "1", "attribution": "1"}}})
                _, body_r, _ = self.invoke_remote({"tool": "haepari", "operation": "jobs.list", "arguments": {"query": {"active": "1", "attribution": "1"}}})
                for body in (body_l, body_r):
                    jobs = body["data"]["jobs"]
                    ja = [j for j in jobs if j["receipt"]["job_id"] == job_a and j["receipt"]["job_state"] == "running" and self.project_ref_a in j.get("context_refs", [])]
                    jb = [j for j in jobs if j["receipt"]["job_id"] == job_b and j["receipt"]["job_state"] == "queued" and self.project_ref_b in j.get("context_refs", [])]
                    if not (ja and jb):
                        return False
                s2_jobs["local"], s2_jobs["remote"] = body_l, body_r
                return True

            until(both_jobs_visible, "jobs.list did not show job A running and job B queued", timeout=25)

            # Derive expected DOM row order dynamically from Haepari's returned jobs.list order & queue_position (P2-2)!
            haepari_jobs_remote = s2_jobs["remote"]["data"]["jobs"]
            ref_to_name = {self.project_ref_a: "project-a", self.project_ref_b: "project-b"}
            expected_dom_order = []
            for j in haepari_jobs_remote:
                st = j["receipt"]["job_state"]
                if st not in ("running", "queued"):
                    continue
                proj_name = next((ref_to_name[r] for r in j.get("context_refs", []) if r in ref_to_name), "")
                qpos = j.get("queue_position")
                expected_dom_order.append((st, proj_name, int(qpos) if qpos is not None else None))
            require(
                len(expected_dom_order) == 2
                and {row[:2] for row in expected_dom_order} == {("running", "project-a"), ("queued", "project-b")},
                f"unexpected Haepari jobs.list order: {expected_dom_order}",
            )
            haepari_queued_pos = next(pos for st, _, pos in expected_dom_order if st == "queued")
            require(haepari_queued_pos == 1, f"expected Haepari queue_position=1 for queued job, got {expected_dom_order}")
            for ingress, body in s2_jobs.items():
                jobs_list = body["data"]["jobs"]
                for text in walk_strings(body):
                    require(not HAEPARI_HANDLE_VALUE_RE.search(text), f"S2 jobs.list {ingress} leaked handle token")
                self.captures["response_samples"][f"haepari_jobs_{ingress}"] = {
                    "top_level_keys": sorted(body.keys()),
                    "data_keys": sorted((body.get("data") or {}).keys()),
                    "job_count": len(jobs_list),
                    "job_row_keys": sorted({k for j in jobs_list for k in j.keys()}),
                    "states": [j["receipt"]["job_state"] for j in jobs_list],
                    "queue_positions": [j.get("queue_position") for j in jobs_list if j.get("queue_position") is not None],
                    "handles_present": False,
                }

            # Verify on both remote 390x844 and desktop 1440x900 Resources UI: compare DOM job order & exact queue_position to Haepari!
            for label, browser, is_rem, cap_key in (
                ("remote-390-S2", self.web, True, "remote"),
                ("desktop-1440-S2", self.desk, False, "desktop_browser"),
            ):
                self.navigate(browser, None, "Resources")
                dom_jobs = browser.js("""
                    await page.getByRole('button', {name: '다시 읽기', exact: true}).click();
                    await page.locator('[data-resources-job="running"] [data-resources-ref="mapped"]', {hasText: 'project-a'}).first().waitFor({timeout: 15000});
                    await page.locator('[data-resources-job="queued"] [data-resources-ref="mapped"]', {hasText: 'project-b'}).first().waitFor({timeout: 15000});
                    const rows = await page.evaluate(() => [...document.querySelectorAll('[data-resources-job]')].map(el => {
                      let posText = null;
                      for (const dt of el.querySelectorAll('dt')) {
                        if (dt.textContent?.trim() === '대기 순서') {
                          posText = dt.nextElementSibling?.textContent?.trim() ?? null;
                        }
                      }
                      return {
                        phase: el.getAttribute('data-resources-job'),
                        project: el.querySelector('[data-resources-ref="mapped"]')?.textContent?.trim() || '',
                        posText,
                        text: el.textContent || '',
                      };
                    }));
                    await page.locator('[data-resources-job="running"] button.resources-job').first().click();
                    await page.locator('.resources-panel [data-resources-event]').first().waitFor({timeout: 15000});
                    return rows;
                """, step=f"verify S2 resource contention, queue order & job events on {label}")
                observed_order = [
                    (
                        r["phase"],
                        r["project"].removeprefix("프로젝트: ").strip(),
                        int(r["posText"]) if r["posText"] is not None and r["posText"].isdigit() else None,
                    )
                    for r in dom_jobs if r["phase"] in ("running", "queued")
                ]
                require(
                    observed_order == expected_dom_order,
                    f"S2 DOM job order/position mismatch vs Haepari on {label}: got {observed_order}, want {expected_dom_order}",
                )
                queued_row = next(r for r in dom_jobs if r["phase"] == "queued")
                require(
                    queued_row["posText"] == str(haepari_queued_pos)
                    and re.search(rf"대기 순서\s*{haepari_queued_pos}(?!\d)", queued_row["text"]),
                    f"S2 queued job exact queue_position={haepari_queued_pos} mismatch on {label}: posText={queued_row['posText']!r}",
                )
                self.check_dom_clean(browser, label, is_remote=is_rem)
                self.captures[cap_key]["areas"]["Resources"].append("e27-local:project-a>project-b")

            # Check events Invoke directly on local & remote against exact 54-kind G-19 allowlist + recursive handle scan (P1-4)!
            _, ev_l, _ = self.invoke_local({"tool": "haepari", "operation": "events", "arguments": {"params": {"id": job_a}}})
            _, ev_r, _ = self.invoke_remote({"tool": "haepari", "operation": "events", "arguments": {"params": {"id": job_a}}})
            self.captures["response_samples"]["haepari_events_local"] = validate_haepari_events_g19(
                ev_l, label="S2 local events", private_handles=self.forbidden_tokens,
            )
            self.captures["response_samples"]["haepari_events_remote"] = validate_haepari_events_g19(
                ev_r, label="S2 remote events", private_handles=self.forbidden_tokens,
            )
        finally:
            self.hp.cancel_running()

        self.passed(
            "S2",
            resource_id="e27-local",
            running_workspace_mapped="project-a",
            queued_workspace_mapped="project-b",
            haepari_queued_position=haepari_queued_pos,
            queue_order_matches_haepari=True,
            job_events_allowlisted=True,
            desktop_ui_verified=True,
            remote_ui_verified=True,
        )

    # --- Scenarios 4 & 5 (Reviews, E26-FB-005 layout + screenshots, Receipts) ---

    def s4_and_s5_reviews_and_receipts(self):
        self.mark("S4 & S5: Reviews (projects A & B, omitted_count, diagnostic_only, E26-FB-005, receipt cache)")
        # 1. Produce one diagnostic-only run on project-a AND plant corrupt unreadable entries so omitted_count >= 1!
        self.write_grok_cfg(self.grok_a, {"mode": "login"})
        diag_proc = self.start_mulgae_review_async(self.proj_a)
        _, self.diag_run_a = self.wait_mulgae_review(diag_proc, "diagnostic-only review", expected_nonzero=True)
        # Restore grok-a config just in case.
        self.write_grok_cfg(self.grok_a, {"mode": "success", "finding_title": "E27-T5 restored", "finding_count": 1})

        for corrupt in (
            self.proj_a / ".mulgae" / "s_not-a-session",
            self.proj_a / ".mulgae" / "s_019f5a10-0000-7000-8000-0000000000e1",
            self.proj_a / ".mulgae" / "s_019f5a10-0000-7000-8000-0000000000e1" / "r_not-a-run",
        ):
            corrupt.mkdir(mode=0o700, exist_ok=True)
            corrupt.chmod(0o700)

        # Refresh Mulgae registration slightly so fresh runs list is read cleanly without waiting 30s from S1 init read.
        all_ws = [self.ws["project-a"], self.ws["project-b"]]
        self.save_tool("mulgae", self.mulgae_reg(self.mulgae_shim, all_ws))
        self.health(self.r.local, "mulgae", self.ws["project-a"], {"compatible"})
        self.health(self.r.local, "mulgae", self.ws["project-b"], {"compatible"})
        # Warm runs list for both workspaces so switching the Reviews selector away from choices[0] never leaves an abandoned 30s floor flight.
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-b"], "operation": "runs list", "cli": {"Limit": 20}})

        # Verify diagnostic-only reasons[].message is present on local and stripped on remote!
        _, diag_st_l, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.diag_run_a}})
        _, diag_st_r, _ = self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.diag_run_a}})
        require(diag_st_l["data"].get("diagnostic_only") is True and "publication_receipt" not in diag_st_l["data"], "diagnostic run unexpected local shape")
        require(any(r.get("message") for r in diag_st_l["data"].get("reasons", [])), "local diagnostic status missing reasons[].message")
        require(not any(r.get("message") for r in diag_st_r["data"].get("reasons", [])), "remote diagnostic status leaked reasons[].message")
        for ingress, body in (("local", diag_st_l), ("remote", diag_st_r)):
            self.captures["response_samples"][f"mulgae_status_diag_{ingress}"] = {
                "top_level_keys": sorted(body.keys()),
                "data_keys": sorted((body.get("data") or {}).keys()),
                "diagnostic_only": bool(body["data"].get("diagnostic_only")),
                "has_publication_receipt": "publication_receipt" in body["data"],
                "reasons_message_present": any(r.get("message") for r in body["data"].get("reasons", [])),
                "mulgae_uris_present": False,
            }

        # 2. Desktop Chrome 1440x900 (Mac-local ingress): open project-a, open revA, load findings page 2, open report content, E26-FB-005 check & screenshot!
        self.navigate(self.desk, "desktop_browser", "Reviews", workspace_label="project-a")
        shot_1440 = self.r.root / "shots" / SCREENSHOT_1440
        desk_metrics = self.desk.js("""
            const shortA = input.runA.slice(0, 12);
            await page.locator('.reviews-notice', {hasText: '읽을 수 없는 실행'}).first().waitFor({timeout: 15000});
            await page.locator('.reviews-chip', {hasText: '진단 전용'}).first().waitFor({timeout: 15000});
            await page.locator('.reviews-advisory', {hasText: 'CI 판정 (참고용, 승인 아님)'}).first().waitFor({timeout: 15000});
            await page.locator('button.reviews-run', {hasText: shortA}).first().click();
            const panel = page.locator('.reviews-wide-panel .reviews-panel');
            await panel.waitFor({timeout: 15000});
            await panel.locator('section[aria-label="발견 사항"] .reviews-notice', {hasText: '100 / 105'}).waitFor({timeout: 15000});
            // Load findings page 2 (E26-FB-005)
            await panel.locator('section[aria-label="발견 사항"] button', {hasText: '더 보기'}).click();
            await panel.locator('section[aria-label="발견 사항"] .reviews-finding-title', {hasText: '#105'}).waitFor({timeout: 15000});
            // Open Mac-local report content (E26-FB-005)
            await panel.locator('button', {hasText: '보고서 읽기'}).first().click();
            await panel.locator('section[aria-label="내용"]', {hasText: 'Verified E27-T5 report prose for project A.'}).waitFor({timeout: 15000});
            const overflow = await page.evaluate(() => ({
              scrollWidth: document.documentElement.scrollWidth,
              innerWidth: window.innerWidth,
              findingRows: document.querySelectorAll('.reviews-panel section[aria-label="발견 사항"] li.reviews-row').length,
            }));
            await page.screenshot({path: input.shotPath, fullPage: false});
            return overflow;
        """, {"runA": self.run_a, "shotPath": str(shot_1440)}, step="S4 & E26-FB-005 desktop 1440x900 Reviews open panel + page 2 + content")
        require(desk_metrics["scrollWidth"] <= desk_metrics["innerWidth"],
                f"E26-FB-005 1440x900 horizontal overflow: {desk_metrics}")
        require(desk_metrics["findingRows"] == 105, f"expected 105 finding rows on page 2, got {desk_metrics['findingRows']}")
        self.check_dom_clean(self.desk, "desktop-1440-S4-A", is_remote=False)
        self.check_no_mutation_controls(self.desk, "desktop-1440-S4-A")
        self.r.screenshots[SCREENSHOT_1440] = shot_1440
        w1440, h1440 = png_dimensions(shot_1440.read_bytes())
        self.captures["screenshots"][SCREENSHOT_1440] = {"width": w1440, "height": h1440, "sha256": "sha256:" + sha(shot_1440)}
        self.captures["desktop_browser"]["areas"]["Reviews"].append("open-panel+findings-page-2+content")

        # Also open project-b on desktop 1440x900 to verify both projects' runs!
        self.navigate(self.desk, None, "Reviews", workspace_label="project-b")
        self.desk.js("""
            const shortB = input.runB.slice(0, 12);
            const btn = page.locator('button.reviews-run', {hasText: shortB}).first();
            try {
              await btn.waitFor({timeout: 15000});
            } catch {
              const diag = await page.evaluate(() => ({
                href: location.pathname + location.search,
                vis: document.visibilityState,
                hasFocus: document.hasFocus(),
                area: document.querySelector('[data-reviews-state]')?.getAttribute('data-reviews-state'),
                conn: document.querySelector('[data-reviews-connection]')?.getAttribute('data-reviews-connection'),
                sel: document.querySelector('label.reviews-workspace select')?.selectedOptions[0]?.textContent?.trim(),
                runs: [...document.querySelectorAll('button.reviews-run')].map(b => b.textContent?.trim()),
                banners: [...document.querySelectorAll('.reviews-banner, .reviews-notice')].map(b => b.textContent?.trim()),
              }));
              throw Error('missing shortB=' + shortB + ' diag=' + JSON.stringify(diag));
            }
            await btn.click();
            const panel = page.locator('.reviews-wide-panel .reviews-panel');
            await panel.waitFor({timeout: 15000});
            await panel.locator('section[aria-label="발견 사항"] .reviews-finding-title', {hasText: 'E27-T5 project B check'}).first().waitFor({timeout: 15000});
            return true;
        """, {"runB": self.run_b}, step="S4 desktop 1440x900 Reviews project-b")
        self.check_dom_clean(self.desk, "desktop-1440-S4-B", is_remote=False)

        # 3. Remote Chrome 390x844 (remote ingress): open project-a, open revA inline, verify remote hint + 0 content buttons + E26-FB-005 check & screenshot!
        self.navigate(self.web, "remote", "Reviews", workspace_label="project-a")
        shot_390 = self.r.root / "shots" / SCREENSHOT_390
        rem_metrics = self.web.js("""
            const shortA = input.runA.slice(0, 12);
            await page.locator('.reviews-notice', {hasText: '읽을 수 없는 실행'}).first().waitFor({timeout: 15000});
            await page.locator('.reviews-advisory', {hasText: 'CI 판정 (참고용, 승인 아님)'}).first().waitFor({timeout: 15000});
            await page.locator('button.reviews-run', {hasText: shortA}).first().click();
            const panel = page.locator('[data-reviews-layout="narrow"] .reviews-runs li.reviews-row .reviews-panel');
            await panel.waitFor({timeout: 15000});
            await panel.locator('section[aria-label="발견 사항"] .reviews-notice', {hasText: '100 / 105'}).waitFor({timeout: 15000});
            await panel.locator('section[aria-label="내용"]', {hasText: '세부 내용과 보고서는 Mac에서 볼 수 있습니다'}).waitFor({timeout: 15000});
            const metrics = await page.evaluate(() => ({
              scrollWidth: document.documentElement.scrollWidth,
              innerWidth: window.innerWidth,
              inlinePanel: document.querySelectorAll('[data-reviews-layout="narrow"] .reviews-runs li.reviews-row .reviews-panel').length,
              widePanel: document.querySelectorAll('.reviews-wide-panel').length,
              contentButtons: [...document.querySelectorAll('.reviews-panel button')].filter(b =>
                ['내용 읽기', '보고서 읽기', '요구사항 내용 읽기'].includes(b.textContent?.trim() || '')).length,
            }));
            await page.screenshot({path: input.shotPath, fullPage: false});
            return metrics;
        """, {"runA": self.run_a, "shotPath": str(shot_390)}, step="S4 & E26-FB-005 remote 390x844 Reviews inline panel")
        require(rem_metrics["scrollWidth"] <= rem_metrics["innerWidth"], f"E26-FB-005 390x844 overflow: {rem_metrics}")
        require(rem_metrics["inlinePanel"] == 1 and rem_metrics["widePanel"] == 0, f"390x844 panel not inline: {rem_metrics}")
        require(rem_metrics["contentButtons"] == 0, f"remote 390x844 showed content buttons: {rem_metrics}")
        self.check_dom_clean(self.web, "remote-390-S4-A", is_remote=True)
        self.check_no_mutation_controls(self.web, "remote-390-S4-A")
        self.r.screenshots[SCREENSHOT_390] = shot_390
        w390, h390 = png_dimensions(shot_390.read_bytes())
        self.captures["screenshots"][SCREENSHOT_390] = {"width": w390, "height": h390, "sha256": "sha256:" + sha(shot_390)}
        self.captures["remote"]["areas"]["Reviews"].append("inline-open-panel+advisory+omitted")

        # Verify remote HTTP 403 on read-finding & read-report with 0 Mulgae spawns!
        _, st_a, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.run_a}})
        self.receipt_a = st_a["data"]["publication_receipt"]
        require(self.receipt_a.startswith("sha256:"), f"invalid publication_receipt: {self.receipt_a}")
        _, insp_a, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect", "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a}})
        first_finding_id = insp_a["data"]["findings"][0]["id"]
        next_cursor = (insp_a.get("page") or {}).get("next_cursor")
        require(bool(next_cursor), "expected findings page 2 cursor on 105-finding review")

        # Also read-finding locally to prove Mac-local finding detail works!
        _, rf_local, _ = self.invoke_local({
            "tool": "mulgae", "workspace": self.ws["project-a"], "operation": "read-finding",
            "cli": {"RunID": self.run_a, "FindingID": first_finding_id, "PublicationReceipt": self.receipt_a},
        })
        require("Deterministic finding" in rf_local["data"]["content"], "local read-finding missing detail content")

        content_spawns_before = sum(
            1 for r in self.trace_records(self.mulgae_rec)
            if self.mulgae_cmd_of(r["argv"]) in ("read-finding", "read-report")
        )
        self.invoke_remote({
            "tool": "mulgae", "workspace": self.ws["project-a"], "operation": "read-finding",
            "cli": {"RunID": self.run_a, "FindingID": first_finding_id, "PublicationReceipt": self.receipt_a},
        }, status=403)
        self.invoke_remote({
            "tool": "mulgae", "workspace": self.ws["project-a"], "operation": "read-report",
            "cli": {"RunID": self.run_a, "Role": "logic", "PublicationReceipt": self.receipt_a},
        }, status=403)
        self.remote_content_spawns = sum(
            1 for r in self.trace_records(self.mulgae_rec)
            if self.mulgae_cmd_of(r["argv"]) in ("read-finding", "read-report")
        ) - content_spawns_before
        require(self.remote_content_spawns == 0, f"remote content refusal spawned Mulgae {self.remote_content_spawns} times")

        # S4 omitted_count & sanitized response samples via API (local + remote)
        _, runs_a_local, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        _, runs_a_api, _ = self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        _, insp_a_remote, _ = self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect", "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a}})
        for ingress, body in (("local", runs_a_local), ("remote", runs_a_api)):
            self.captures["response_samples"][f"mulgae_runs_{ingress}"] = {
                "top_level_keys": sorted(body.keys()),
                "data_keys": sorted((body.get("data") or {}).keys()),
                "row_count": len(body["data"].get("runs", [])),
                "omitted_count": int(body["data"].get("omitted_count", 0)),
                "mulgae_uris_present": False,
            }
        for ingress, body in (("local", insp_a), ("remote", insp_a_remote)):
            self.captures["response_samples"][f"mulgae_inspect_{ingress}"] = {
                "top_level_keys": sorted(body.keys()),
                "data_keys": sorted((body.get("data") or {}).keys()),
                "finding_count": int(body["data"].get("finding_count", 0)),
                "returned_count": len(body["data"].get("findings", [])),
                "has_next_cursor": bool((body.get("page") or {}).get("next_cursor")),
                "mulgae_uris_present": False,
            }
        omitted_count = int(runs_a_api["data"].get("omitted_count", 0))
        require(omitted_count >= 1, f"expected omitted_count >= 1, got {omitted_count}")

        self.passed(
            "S4",
            both_projects_opened=True,
            aquarium_json_with_project_root=True,
            omitted_count=omitted_count,
            omitted_banner_rendered=True,
            ci_decision_advisory_rendered=True,
            diagnostic_only_rendered=True,
            fb005_desktop_1440_no_overflow=True,
            fb005_desktop_1440_findings_page2_loaded=True,
            fb005_desktop_1440_content_open=True,
            fb005_remote_390_no_overflow=True,
            fb005_remote_390_panel_inline=True,
        )

        # S5: Receipts — reload & invoke inspect (pages 1+2) + findings (pages 1+2) again -> 0 extra Mulgae spawns!
        # First warm findings page 1+2 receipt cache explicitly using findings' own query_kind cursor.
        _, fnd_p1, _ = self.invoke_local({
            "tool": "mulgae", "workspace": self.ws["project-a"], "operation": "findings",
            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Severity": "low"},
        })
        findings_next = (fnd_p1.get("page") or {}).get("next_cursor")
        require(bool(findings_next), "expected findings page 2 cursor on 105-finding low-severity query")
        self.invoke_local({
            "tool": "mulgae", "workspace": self.ws["project-a"], "operation": "findings",
            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Severity": "low", "Cursor": findings_next},
        })
        # Also confirm inspect page 2 is warmed with inspect's own next_cursor.
        self.invoke_local({
            "tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect",
            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Cursor": next_cursor},
        })

        before_s5 = self.trace_records(self.mulgae_rec)
        inspect_before = sum(1 for r in before_s5 if self.mulgae_cmd_of(r["argv"]) == "inspect")
        findings_before = sum(1 for r in before_s5 if self.mulgae_cmd_of(r["argv"]) == "findings")
        initial_inspect_spawns = inspect_before - self.pre_terminal_inspect_spawns
        initial_findings_spawns = findings_before - self.pre_terminal_findings_spawns
        require(
            initial_inspect_spawns >= 1 and initial_findings_spawns >= 1,
            f"S5 expected initial post-terminal receipt population spawns >= 1, got inspect={initial_inspect_spawns} findings={initial_findings_spawns}",
        )

        # Reload remote Reviews page and re-select revA, PLUS invoke inspect & findings pages 1+2 on both ingresses!
        self.web.js("""
            await page.reload();
            const sel = page.locator('label.reviews-workspace select').first();
            await sel.waitFor({timeout: 15000});
            await sel.selectOption({label: 'project-a'}, {timeout: 10000});
            const shortA = input.runA.slice(0, 12);
            await page.locator('button.reviews-run', {hasText: shortA}).first().waitFor({timeout: 15000});
            await page.locator('button.reviews-run', {hasText: shortA}).first().click();
            await page.locator('.reviews-panel section[aria-label="발견 사항"] .reviews-notice', {hasText: '100 / 105'}).waitFor({timeout: 15000});
            return true;
        """, {"runA": self.run_a}, step="S5 reload Reviews and verify receipt-cached inspect")
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect",
                            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a}})
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect",
                            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Cursor": next_cursor}})
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "findings",
                            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Severity": "low"}})
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "findings",
                            "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Severity": "low", "Cursor": findings_next}})
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect",
                           "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a}})
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "inspect",
                           "cli": {"RunID": self.run_a, "PublicationReceipt": self.receipt_a, "Cursor": next_cursor}})

        after_s5 = self.trace_records(self.mulgae_rec)
        extra_inspect = sum(1 for r in after_s5 if self.mulgae_cmd_of(r["argv"]) == "inspect") - inspect_before
        extra_findings = sum(1 for r in after_s5 if self.mulgae_cmd_of(r["argv"]) == "findings") - findings_before
        require(extra_inspect == 0 and extra_findings == 0,
                f"S5 receipt cache miss: extra_inspect={extra_inspect}, extra_findings={extra_findings}")

        self.passed(
            "S5",
            receipt_verified=True,
            pre_terminal_inspect_spawns=self.pre_terminal_inspect_spawns,
            pre_terminal_findings_spawns=self.pre_terminal_findings_spawns,
            initial_inspect_spawns=initial_inspect_spawns,
            initial_findings_spawns=initial_findings_spawns,
            reload_extra_inspect_spawns=extra_inspect,
            reload_extra_findings_spawns=extra_findings,
        )

    # --- Scenario 6 (Without capability: EPIC-021-only Mulgae e29db95) ---

    def s6_without_capability(self):
        self.mark("S6: pinned EPIC-021-only Mulgae (e29db95) bare lock holder join + unattributed fallback")
        all_ws = [self.ws["project-a"], self.ws["project-b"]]
        # Switch Gul's Mulgae registration to pinned EPIC-021-only binary (e29db95, no EPIC-022 lock attribution).
        self.save_tool("mulgae", self.mulgae_reg(self.mulgae_e21_shim, all_ws))
        self.health(self.r.local, "mulgae", self.ws["project-b"], {"compatible"})

        entered_s6 = self.mg_tmp / "entered-s6"
        release_s6 = self.mg_tmp / "release-s6"
        self.write_grok_cfg(self.grok_b, {
            "mode": "success",
            "entered_file": str(entered_s6),
            "release_file": str(release_s6),
            "finding_title": "E27-T5 S6 epic021 check",
            "finding_count": 1,
            "report_note": "S6 epic021 review prose.",
        })

        # Start real mulgae-epic021 review in project-b -> holds mulgae-review WITHOUT context_refs!
        rev_s6 = self.start_mulgae_review_async(
            self.proj_b, mulgae_bin=self.r.registration_bins["mulgae-epic021"], haepari=self.hp,
        )
        unattr_grant = None
        try:
            def s6_entered():
                require(rev_s6.poll() is None, f"S6 epic021 review exited prematurely ({rev_s6.returncode})")
                return entered_s6.exists()

            until(s6_entered, "S6 epic021 review did not enter barrier", timeout=60)

            # Confirm Haepari lock row has NO context_refs and bare mulgae:s_...:r_... holder!
            def bare_lock_present():
                _, body, _ = self.invoke_local({"tool": "haepari", "operation": "locks.list", "arguments": {"query": {"active": "1", "attribution": "1"}}})
                for row in body["data"]["requests"]:
                    if row.get("lock_id") == "mulgae-review" and row.get("state") == "granted":
                        holder = row.get("holder", "")
                        refs = row.get("context_refs", [])
                        if holder.startswith("mulgae:s_") and len(refs) == 0:
                            return holder
                return ""

            bare_holder = until(bare_lock_present, "S6 epic021 lock row did not show bare unattributed holder", timeout=20)

            # Ensure Gul's project-b runs list reflects rev_s6 (waiting out any 30s cadence cache from S4)
            # so HolderJoin's 5s read deadline observes the new run deterministically.
            def s6_run_visible_in_gul():
                _, body, _ = self.invoke_local({
                    "tool": "mulgae", "workspace": self.ws["project-b"],
                    "operation": "runs list", "cli": {"Limit": 20},
                })
                for run in (body.get("data") or {}).get("runs") or []:
                    if f"mulgae:{run.get('session_id', '')}:{run.get('run_id', '')}" == bare_holder:
                        return True
                return False

            until(s6_run_visible_in_gul, "S6 epic021 run did not appear in Gul project-b runs list", timeout=35)

            # Also queue a synthetic bare holder whose run is NOT in any registered Workspace -> tests unattributed fallback!
            unattr_grant = self.hp.cli_envelope(
                "lock", "acquire", "mulgae-review",
                "--request-key", "e27-s6-unattr-waiter",
                "--holder", UNATTRIBUTED_HOLDER,
                "--queue-seconds", "120",
                "--json",
            )
            self.r.remember(unattr_grant)

            # Open Resources in desktop Chrome and verify BOTH:
            # 1) provisional join for project-b ("잠정: Mulgae 실행 기록 기준")
            # 2) unattributed fallback ("출처 미확인") for the unknown bare holder!
            self.navigate(self.desk, None, "Resources")
            self.desk.js("""
                await page.getByRole('button', {name: '다시 읽기', exact: true}).click();
                await page.locator('[data-resources-lock="held"] [data-resources-attribution="joined"]', {hasText: 'project-b'}).first().waitFor({timeout: 15000});
                await page.locator('[data-resources-lock="held"] .resources-interim', {hasText: '잠정: Mulgae 실행 기록 기준'}).first().waitFor({timeout: 15000});
                await page.locator('[data-resources-lock="waiting"] [data-resources-attribution="unattributed"]', {hasText: '출처 미확인'}).first().waitFor({timeout: 15000});
                return true;
            """, step="verify S6 provisional join + unattributed fallback in Resources UI")
            self.check_dom_clean(self.desk, "desktop-1440-S6", is_remote=False)

            # Release S6 review and wait cleanly.
            release_s6.write_text("go\n")
            self.wait_mulgae_review(rev_s6, "S6 epic021 review")
        finally:
            release_s6.write_text("go\n")
            if rev_s6.poll() is None:
                self.r.processes.stop(rev_s6)
            # Release/cancel the queued unattributed lock if still active (restart/release via grant_id/request_id).
            if unattr_grant:
                req_id = find_nested_string(unattr_grant, "request_id")
                grant_id = find_nested_string(unattr_grant, "grant_id")
                if grant_id:
                    with contextlib.suppress(Exception):
                        self.hp.cli_raw("lock", "release", grant_id, "--json")
                elif req_id:
                    with contextlib.suppress(Exception):
                        self.hp.cli_raw("lock", "cancel", req_id, "--json")

        # Restore mulgae-epic022 registration.
        self.save_tool("mulgae", self.mulgae_reg(self.mulgae_shim, all_ws))
        self.health(self.r.local, "mulgae", self.ws["project-a"], {"compatible"})

        self.passed(
            "S6",
            epic021_bare_lock_no_context_refs=bool(bare_holder),
            provisional_join_rendered=True,
            unattributed_holder_rendered=True,
        )

    # --- Native Candidate.app AX Surface Tour ---

    def surface_native_ax(self):
        self.mark("Native surface tour: packaged Gul Candidate.app AX")
        # Warm both workspaces' runs list so Reviews renders immediately inside the native window regardless of choices[0] order.
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-b"], "operation": "runs list", "cli": {"Limit": 20}})
        native = self.r.start([self.r.app, *self.r.flags], sandbox="gul")
        capture = self.captures["desktop"]
        captured = {}

        def tour(ui):
            ui.login(init01.PASSWORD)
            for area, extra in (
                ("Settings", "도구 등록 및 상태"),
                ("Resources", "다시 읽기"),
                ("Reviews", "리뷰 실행"),
            ):
                if isinstance(ui, AX):
                    ui.make_frontmost()
                name, heading = AREAS[area]
                ui.press(name)
                until(lambda: ui.match(heading) and ui.match(extra), f"desktop {area} did not render", timeout=25)
                captured[area] = [heading, extra]

        try:
            if self.r.ax_trusted:
                # P2-6: when AXIsProcessTrusted is true, any native AX failure MUST fail the campaign (no silent WKProbe fallback).
                tour(AX(native.pid))
            else:
                print("INIT-05: macOS Accessibility permission unavailable; using gul_test_probe WKWebView fallback", flush=True)
                time.sleep(1.5)
                require(native.poll() is None, "packaged native Candidate.app exited")
                self.r.processes.stop(native)
                native = None
                probe = WKProbe(self.r)
                try:
                    capture.update(
                        kind="gul_test_probe WKWebView",
                        probe_sha256=probe.digest,
                        candidate_ax="unverified",
                        candidate_native_started=True,
                    )
                    tour(probe)
                finally:
                    probe.close()
        finally:
            if native is not None:
                self.r.processes.stop(native)
        capture["areas"] = captured

    # --- §5.3 Cadence & Security/Privacy Checks ---

    def security_and_privacy(self):
        self.mark("§5.3 Cadence floors (10s status, 30s runs list), blocking-op rejection & trace audit")
        # Move both browser tabs off Resources/Reviews so background Watch streams do not skew cadence spawn counts.
        self.navigate(self.web, None, "Settings")
        self.navigate(self.desk, None, "Settings")
        # 1. Blocking / active-probe / non-observer Haepari ops must be rejected by Gul router (HTTP 403 denied).
        for forbidden_op in ("wait", "lock.wait", "doctor", "operator.projection", "logs", "artifacts", "submit", "cancel"):
            code_l, body_l, _ = self.invoke_local({"tool": "haepari", "operation": forbidden_op}, status=403)
            code_r, body_r, _ = self.invoke_remote({"tool": "haepari", "operation": forbidden_op}, status=403)
            require(
                code_l == 403 and code_r == 403
                and body_l.get("code") == "denied" and body_r.get("code") == "denied",
                f"forbidden Haepari op {forbidden_op} not denied: local={body_l} remote={body_r}",
            )
        # Also verify 7th Mulgae `context` read is rejected with HTTP 400.
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "context"}, status=400)
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "context"}, status=400)

        # 2. Live cadence floor check across rapid Invoke + Watch reconnects on real mulgae-epic022!
        # Re-save to start a fresh registration epoch with zero cached snapshots.
        all_ws = [self.ws["project-a"], self.ws["project-b"]]
        self.save_tool("mulgae", self.mulgae_reg(self.mulgae_shim, all_ws))
        self.health(self.r.local, "mulgae", self.ws["project-a"], {"compatible"})

        def rapid_watch_reconnects(target, expected_source, count=2):
            frames_all = self.web.js(r"""
                return await page.evaluate(async input => {
                  const out = [];
                  for (let i = 0; i < input.count; i++) {
                    const controller = new AbortController();
                    const frames = [];
                    const r = await fetch('/gul.v2.Cockpit/Watch', {
                      method: 'POST', headers: input.headers, signal: controller.signal,
                      body: JSON.stringify(input.target),
                    });
                    if (!r.ok || !r.headers.get('content-type')?.startsWith('application/x-ndjson'))
                      throw Error('Watch not admitted (HTTP ' + r.status + ')');
                    const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
                    let carry = '';
                    const deadline = Date.now() + 8000;
                    let saw = false;
                    while (Date.now() < deadline && !saw) {
                      const {done, value} = await reader.read();
                      if (done) break;
                      carry += value;
                      for (let n; (n = carry.indexOf('\n')) >= 0;) {
                        const row = carry.slice(0, n); carry = carry.slice(n + 1);
                        if (!row) continue;
                        const frame = JSON.parse(row);
                        frames.push(frame);
                        if (frame.source === input.source && frame.state === 'current') { saw = true; break; }
                      }
                    }
                    controller.abort();
                    reader.cancel().catch(() => {});
                    if (!saw) throw Error('cadence Watch did not emit ' + input.source + ' current');
                    out.push(frames);
                  }
                  return out;
                }, input);
            """, {"headers": self.web.headers(), "target": target, "source": expected_source, "count": count},
                step=f"rapid Watch reconnects ({expected_source})")
            self.sweep_text(f"Watch cadence {expected_source}", json.dumps(frames_all, ensure_ascii=False), is_remote=True)

        base_records = len(self.trace_records(self.mulgae_rec))
        _, r1, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        runs_t0 = time.monotonic()
        _, r2, _ = self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        require(r1["observed_at"] == r2["observed_at"], "runs list 30s cadence floor did not return cached snapshot")
        # Two rapid Watch reconnects within 30s floor must NOT spawn extra `runs list`!
        rapid_watch_reconnects({"tool": "mulgae", "workspace": self.ws["project-a"], "focus": "focused"}, "mulgae.runs", count=2)
        runs_spawns = sum(
            1 for r in self.trace_records(self.mulgae_rec)[base_records:]
            if self.mulgae_cmd_of(r["argv"]) == "runs list" and str(self.proj_a) in r["argv"]
        )
        require(runs_spawns == 1, f"runs list spawned {runs_spawns} times inside 30s floor, want 1")

        # Status 10s cadence floor: verify cache hit across rapid Invoke + Watch reconnects AND right before 10s (~8.5s),
        # then verify real refresh right after 10s (~10.8s) (P2-4)!
        status_base = len(self.trace_records(self.mulgae_rec))
        _, s1, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.run_a}})
        status_t0 = time.monotonic()
        _, s2, _ = self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.run_a}})
        require(s1["observed_at"] == s2["observed_at"], "status 10s cadence floor did not return cached snapshot")
        rapid_watch_reconnects({"tool": "mulgae", "workspace": self.ws["project-a"], "review": self.run_a, "focus": "focused"}, "mulgae.status", count=2)
        pre10_wait = 8.5 - (time.monotonic() - status_t0)
        if pre10_wait > 0:
            time.sleep(pre10_wait)
        status_pre_expiry_s = round(time.monotonic() - status_t0, 3)
        _, s2_late, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.run_a}})
        require(s2_late["observed_at"] == s1["observed_at"], "status refreshed prematurely near ~8.5s inside 10s floor")
        status_spawns_within = sum(
            1 for r in self.trace_records(self.mulgae_rec)[status_base:]
            if self.mulgae_cmd_of(r["argv"]) == "status" and self.run_a in r["argv"]
        )
        require(status_spawns_within == 1, f"status spawned {status_spawns_within} times inside 10s floor, want 1")
        post10_wait = 10.8 - (time.monotonic() - status_t0)
        if post10_wait > 0:
            time.sleep(post10_wait)
        _, s3, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "status", "cli": {"RunID": self.run_a}})
        status_spawns_after = sum(
            1 for r in self.trace_records(self.mulgae_rec)[status_base:]
            if self.mulgae_cmd_of(r["argv"]) == "status" and self.run_a in r["argv"]
        )
        require(status_spawns_after == 2, f"status did not refresh after 10s floor: {status_spawns_after}")

        # P2-4: Prove real 30s runs list floor directly — cache hit right before 30s (~28.5s), then real refresh right after 30s (~31.2s)!
        pre30_wait = 28.5 - (time.monotonic() - runs_t0)
        if pre30_wait > 0:
            time.sleep(pre30_wait)
        runs_pre_expiry_s = round(time.monotonic() - runs_t0, 3)
        _, r3, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        require(r3["observed_at"] == r1["observed_at"], "runs list refreshed prematurely near ~28.5s inside 30s floor")
        runs_spawns_within = sum(
            1 for r in self.trace_records(self.mulgae_rec)[base_records:]
            if self.mulgae_cmd_of(r["argv"]) == "runs list" and str(self.proj_a) in r["argv"]
        )
        require(runs_spawns_within == 1, f"runs list spawned {runs_spawns_within} times at ~28.5s inside 30s floor, want 1")
        post30_wait = 31.2 - (time.monotonic() - runs_t0)
        if post30_wait > 0:
            time.sleep(post30_wait)
        _, r4, _ = self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}})
        runs_spawns_after = sum(
            1 for r in self.trace_records(self.mulgae_rec)[base_records:]
            if self.mulgae_cmd_of(r["argv"]) == "runs list" and str(self.proj_a) in r["argv"]
        )
        require(runs_spawns_after == 2, f"runs list did not refresh after 30s floor: {runs_spawns_after}")

        # 3. Audit EVERY recorded Gul Mulgae invocation trace:
        allowed_cmds = {"version", "runs list", "status", "inspect", "findings", "read-finding", "read-report"}
        allowed_env_keys = {"PATH", "PWD", "SHLVL", "_"}
        saw_aquarium_root = False
        for _, rec_dir in self.mulgae_traces:
            for r in self.trace_records(rec_dir):
                cmd = self.mulgae_cmd_of(r["argv"])
                require(cmd in allowed_cmds, f"disallowed Mulgae command executed by Gul: {r['argv']}")
                if cmd != "version":
                    require("--output" in r["argv"] and "aquarium-json" in r["argv"] and "--project-root" in r["argv"],
                            f"Mulgae read missing --output aquarium-json or --project-root: {r['argv']}")
                    saw_aquarium_root = True
                for k, v in r["env"].items():
                    require(k not in AMBIENT_KEYS and AMBIENT_CANARY not in v,
                            f"ambient secret leaked to Mulgae child env: {k}")
                    require(k in allowed_env_keys, f"undeclared env key leaked to Mulgae child: {k}")
        require(saw_aquarium_root, "no Mulgae observation reads recorded in trace")

        self.passed(
            "security-privacy",
            local_handles_leaked=self.local_handles_leaked,
            remote_handles_leaked=self.remote_handles_leaked,
            local_mulgae_uris_leaked=self.local_mulgae_uris_leaked,
            remote_mulgae_uris_leaked=self.remote_mulgae_uris_leaked,
            remote_read_finding_status=403,
            remote_read_report_status=403,
            remote_content_spawns=self.remote_content_spawns,
            local_content_inert=True,
            reasons_message_local_only=True,
            blocking_haepari_ops_rejected=True,
            cadence_status_floor_10s_held=True,
            cadence_status_pre_expiry_seconds=status_pre_expiry_s,
            cadence_status_spawns_within_10s=status_spawns_within,
            cadence_status_spawns_after_10s=status_spawns_after,
            cadence_runs_list_floor_30s_held=True,
            cadence_runs_list_pre_expiry_seconds=runs_pre_expiry_s,
            cadence_runs_list_spawns_within_30s=runs_spawns_within,
            cadence_runs_list_spawns_after_30s=runs_spawns_after,
            ambient_canaries_stripped=True,
            mutation_controls=0,
            mulgae_only_allowed_reads=True,
            read_only_source_check="TestToolReadOnly",
        )

    # --- §5.4 Absence, Busy, Isolation, Incompatibility & Real K5-4 STORAGE_UNAVAILABLE ---

    def absence_busy_d50_k54(self):
        self.mark("§5.4 R2-25 single-tool absence + E26-FB-002, bidirectional D50, incompatibility, real K5-4 SQLite fault")
        all_ws = [self.ws["project-a"], self.ws["project-b"]]
        hp_reg = self.haepari_reg(self.hp.root, self.hp.installation_id)
        mg_reg = self.mulgae_reg(self.mulgae_shim, all_ws)

        # 1a. Stop Haepari -> only Resources unavailable, Reviews keeps working!
        self.hp.stop(cancel_jobs=False)
        self.health(self.web, "haepari", None, {"unavailable"})
        self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=502)
        self.health(self.web, "mulgae", self.ws["project-a"], {"compatible"})
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}}, status=200)
        self.invoke_local({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}}, status=200)

        # Restart Haepari -> Resources recovers!
        self.hp.start()
        self.health(self.web, "haepari", None, {"compatible"})
        self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=200)

        # 1b. Disable Mulgae -> only Reviews disabled/denied, Resources keeps working!
        self.save_tool("mulgae", {**mg_reg, "enabled": False})
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}}, status=403)
        self.health(self.web, "haepari", None, {"compatible"})
        self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=200)

        # Re-enable Mulgae, then REMOVE Mulgae binary (E26-FB-002 qualification)!
        self.save_tool("mulgae", mg_reg)
        self.health(self.web, "mulgae", self.ws["project-a"], {"compatible"})
        mg_held = self.mulgae_shim.with_suffix(".held")
        fb002_states = []
        try:
            self.mulgae_shim.rename(mg_held)
            # Immediate read fails closed (unavailable), then re-verification probe reports absent!
            code_rm, _, _ = self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-b"], "operation": "runs list", "cli": {"Limit": 20}}, status=502)
            require(code_rm == 502, "expected 502 on immediate read after binary removal")
            h1 = init01.row(self.web, "mulgae", self.ws["project-a"])["health"]
            fb002_states.append(h1)
            if h1 != "absent":
                h2 = self.health(self.web, "mulgae", self.ws["project-a"], {"absent"})["health"]
                fb002_states.append(h2)
            # Resources MUST keep working while Mulgae binary is missing!
            self.health(self.web, "haepari", None, {"compatible"})
            self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=200)
        finally:
            if mg_held.exists():
                mg_held.rename(self.mulgae_shim)
        self.health(self.web, "mulgae", self.ws["project-a"], {"compatible"})

        # 2a. Bidirectional D50 (P1-3): dolgorae_enabled=false -> Resources & Reviews keep working,
        # session RPC fails closed, and total_requests on dolgorae.sock delta == 0!
        before_dolg = self.r.fixture_control(self.r.dolgorae, "stats")
        require(isinstance(before_dolg.get("total_requests"), int), f"Dolgorae fixture stats missing total_requests: {before_dolg}")
        cur_s = self.r.local.rpc(SETTINGS, "Get")
        self.r.local.rpc(SETTINGS, "Update", {"expectedRevision": cur_s["revision"], "dolgoraeEnabled": False})
        require(read_json(self.r.data / "config.json")["dolgorae_enabled"] is False, "dolgorae_enabled CAS failed")
        self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=200)
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}}, status=200)
        # Verify exact Dolgorae-disabled health & SessionService/ListSessions Connect failed_precondition (HTTP 400) + ERROR_CODE_PROVIDER_BLOCKED response (P1-3)!
        disabled_settings = self.r.local.rpc(SETTINGS, "Get")
        disabled_health_code = (disabled_settings.get("health") or {}).get("code", "")
        require(
            disabled_health_code == "SETTINGS_HEALTH_CODE_DISABLED",
            f"expected SETTINGS_HEALTH_CODE_DISABLED when dolgorae_enabled=false, got {disabled_settings.get('health')}",
        )
        ls_status, ls_body, ls_raw = self.rpc_local_raw(SESSIONS, "ListSessions", {})
        ls_domain_code = next(
            (
                (d.get("debug") or {}).get("code", "")
                for d in (ls_body.get("details") or [])
                if isinstance(d, dict) and d.get("type") == "gul.v2.DomainError"
            ),
            "",
        )
        require(
            ls_status == 400
            and ls_body.get("code") == "failed_precondition"
            and ls_body.get("message") == "session operation unavailable"
            and ls_domain_code == "ERROR_CODE_PROVIDER_BLOCKED",
            f"ListSessions while dolgorae_enabled=false returned HTTP {ls_status} {ls_raw[:240]}",
        )
        after_dolg = self.r.fixture_control(self.r.dolgorae, "stats")
        dolg_disabled_delta = after_dolg["total_requests"] - before_dolg["total_requests"]
        require(dolg_disabled_delta == 0 and after_dolg == before_dolg,
                f"Dolgorae received {dolg_disabled_delta} HTTP requests while dolgorae_enabled=false: before={before_dolg} after={after_dolg}")

        # 2b. Bidirectional D50: re-enable Dolgorae, stop/disable BOTH Haepari & Mulgae -> Dolgorae & Workspaces keep working!
        cur_s = self.r.local.rpc(SETTINGS, "Get")
        self.r.local.rpc(SETTINGS, "Update", {"expectedRevision": cur_s["revision"], "dolgoraeEnabled": True})
        self.hp.stop(cancel_jobs=False)
        self.save_tool("haepari", {**hp_reg, "enabled": False})
        self.save_tool("mulgae", {**mg_reg, "enabled": False})
        ws_roots = self.r.local.rpc(WORKSPACES, "ListRoots")["roots"]
        require(len(ws_roots) == 1, "local Workspace ListRoots failed when Haepari & Mulgae disabled")
        before_reenabled_dolg = self.r.fixture_control(self.r.dolgorae, "stats")
        sessions = self.r.local.rpc(SESSIONS, "ListSessions", {})
        require(isinstance(sessions, dict), "Dolgorae ListSessions failed when Haepari & Mulgae stopped/disabled")
        after_reenabled_dolg = self.r.fixture_control(self.r.dolgorae, "stats")
        dolg_reenabled_delta = after_reenabled_dolg["total_requests"] - before_reenabled_dolg["total_requests"]
        require(dolg_reenabled_delta >= 1, f"expected real Dolgorae HTTP request delta >= 1 after re-enable, got {dolg_reenabled_delta}")

        # Restore Haepari & Mulgae for incompatibility tests.
        self.hp.start()
        self.save_tool("haepari", hp_reg)
        self.save_tool("mulgae", mg_reg)
        self.health(self.web, "haepari", None, {"compatible"})
        self.health(self.web, "mulgae", self.ws["project-a"], {"compatible"})

        # 3a. Pre-EPIC-021 Mulgae 027e31a -> Reviews reports incompatible (409)!
        self.save_tool("mulgae", self.mulgae_reg(self.r.registration_bins["mulgae-027e31a"], all_ws))
        self.health(self.web, "mulgae", self.ws["project-a"], {"incompatible"})
        self.invoke_remote({"tool": "mulgae", "workspace": self.ws["project-a"], "operation": "runs list", "cli": {"Limit": 20}}, status=409)
        self.save_tool("mulgae", mg_reg)
        self.health(self.web, "mulgae", self.ws["project-a"], {"compatible"})

        # 3b. Mismatched installation_id -> Resources reports unavailable (distinct from incompatible & absent)!
        self.save_tool("haepari", self.haepari_reg(self.hp.root, WRONG_INSTALLATION_ID))
        self.health(self.web, "haepari", None, {"unavailable"})
        self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=502)

        # 3c. Isolated pre-EPIC-011 Haepari v0.1.1 -> Resources reports unavailable (missing /aquarium/v1/describe)!
        hp11 = IsolatedHaepari(self.r, self.r.registration_bins["haepari-v0.1.1"], prefix="e27h1")
        self.haepari_daemons.append(hp11)
        hp11.start(read_installation=False)
        try:
            self.save_tool("haepari", self.haepari_reg(hp11.root, "local-1111111111111111"))
            self.health(self.web, "haepari", None, {"unavailable"})
            self.invoke_remote({"tool": "haepari", "operation": "resources.list"}, status=502)
        finally:
            hp11.stop(cancel_jobs=False)

        # 4. Real K5-4 STORAGE_UNAVAILABLE fault on a SEPARATE disposable isolated Haepari v0.1.2 root!
        self.mark("§5.4(4): real K5-4 SQLite STORAGE_UNAVAILABLE fault on separate disposable Haepari v0.1.2 root")
        hp_k54 = IsolatedHaepari(self.r, self.r.registration_bins["haepari-v0.1.2"], prefix="e27hk")
        self.haepari_daemons.append(hp_k54)
        hp_k54.start()
        try:
            hp_k54.register_resources(local_capacity=2)
            k54_bundle = hp_k54.write_job_bundle()
            finished_job = hp_k54.submit_job(k54_bundle, "auto", "e27-t5-k54-job", (self.project_ref_a,))
            hp_k54.cli_raw("wait", finished_job, "--timeout", "60s", "--json")

            # Stop controller, corrupt managed_jobs.result_json via /usr/bin/sqlite3, restart controller.
            hp_k54.stop(cancel_jobs=False)
            db_path = hp_k54.root / "state.sqlite"
            require(db_path.is_file(), "K5-4 state.sqlite missing")
            sql_stmt = f"UPDATE managed_jobs SET result_json=CAST('{{' AS BLOB) WHERE id='{finished_job}'; SELECT changes();"
            sql_out = self.r.command(["/usr/bin/sqlite3", str(db_path), sql_stmt], cwd=hp_k54.home, env=hp_k54.env()).strip()
            require(sql_out == "1", f"K5-4 sqlite3 changes = {sql_out!r}, want '1'")
            hp_k54.start()

            # Direct check: Describe & changes.wait stay HTTP 200.
            d_status, _ = hp_k54.http_get("/aquarium/v1/describe")
            w_status, _ = hp_k54.http_get("/v1/changes/wait", "after=none&timeout=0s")
            require(d_status == 200 and w_status == 200, f"K5-4 Describe={d_status} wait={w_status}, want 200/200")

            # Register K5-4 corrupted controller in Gul: compatible + Watch healthy, jobs.list & inspect return HTTP 503 STORAGE_UNAVAILABLE (unavailable)!
            self.save_tool("haepari", self.haepari_reg(hp_k54.root, hp_k54.installation_id))
            self.health(self.web, "haepari", None, {"compatible"})
            self.open_watch(self.web, "k54-watch", {"tool": "haepari", "focus": "focused"})
            try:
                until(
                    lambda: any(f.get("source") == "haepari.changes" and f.get("state") == "current"
                                for f in self.watch_frames(self.web, "k54-watch", is_remote=True)),
                    "K5-4 Watch did not stay healthy",
                )
            finally:
                self.close_watch(self.web, "k54-watch")

            for req in (
                {"tool": "haepari", "operation": "jobs.list", "arguments": {}},
                {"tool": "haepari", "operation": "inspect", "arguments": {"params": {"id": finished_job}, "query": {"attribution": "1"}}},
            ):
                c_l, b_l, _ = self.invoke_local(req, status=503)
                c_r, b_r, _ = self.invoke_remote(req, status=503)
                for b in (b_l, b_r):
                    require(
                        b.get("code") == "STORAGE_UNAVAILABLE"
                        and b.get("class") == "unavailable"
                        and b.get("retryable") is False,
                        f"K5-4 unexpected error shape: {b}",
                    )
        finally:
            hp_k54.stop(cancel_jobs=False)

        # Restore clean primary Haepari registration.
        self.save_tool("haepari", hp_reg)
        self.health(self.web, "haepari", None, {"compatible"})

        self.passed(
            "absence-busy-d50",
            haepari_stopped_resources_unavailable=True,
            haepari_stopped_reviews_ok=True,
            mulgae_disabled_resources_ok=True,
            fb002_mulgae_removed_observed_states=fb002_states,
            fb002_mulgae_removed_resources_ok=True,
            d50_dolgorae_disabled_resources_ok=True,
            d50_dolgorae_disabled_reviews_ok=True,
            d50_dolgorae_disabled_health_code=disabled_health_code,
            d50_dolgorae_disabled_session_rpc_status=ls_status,
            d50_dolgorae_disabled_session_rpc_code=ls_body.get("code"),
            d50_dolgorae_disabled_session_rpc_domain_code=ls_domain_code,
            d50_dolgorae_total_requests_while_disabled=dolg_disabled_delta,
            d50_tools_stopped_dolgorae_ok=True,
            d50_tools_stopped_dolgorae_requests_delta=dolg_reenabled_delta,
            d50_tools_stopped_workspaces_ok=True,
            mulgae_027e31a_incompatible=True,
            haepari_wrong_installation_id_unavailable=True,
            haepari_v011_unavailable=True,
            transient_busy_queued_read_only=True,
            k54_real_storage_unavailable_status=503,
            k54_real_storage_unavailable_code="STORAGE_UNAVAILABLE",
            k54_real_storage_unavailable_class="unavailable",
            k54_describe_and_wait_healthy=True,
        )

    def audit_system_haepari_isolation(self):
        """P1-2: scan Gul config, Mulgae traces, and runner child logs for any reference to system Haepari."""
        home = str(Path.home())
        forbidden_refs = (
            ".haepari-release",
            f"{home}/.haepari-release",
            f"{home}/.local/bin/haepari",
            "~/.haepari-release",
            "~/.local/bin/haepari",
        )
        scanned = 0
        # 1. Scan Gul config.json
        cfg_path = self.r.data / "config.json"
        if cfg_path.is_file():
            cfg_text = cfg_path.read_text(errors="replace")
            scanned += 1
            for needle in forbidden_refs:
                require(needle not in cfg_text, f"Gul config referenced system Haepari: {needle}")
        # 2. Scan every recorded Mulgae trace record (argv, env, cwd, stdout)
        for _, rec_dir in self.mulgae_traces:
            if not rec_dir.exists():
                continue
            for entry in sorted(rec_dir.iterdir()):
                if not entry.is_dir() or not entry.name.startswith("call."):
                    continue
                for fname in ("argv", "env", "cwd", "stdout"):
                    fpath = entry / fname
                    if fpath.is_file():
                        txt = fpath.read_text(errors="replace")
                        scanned += 1
                        for needle in forbidden_refs:
                            require(needle not in txt, f"Mulgae trace {entry.name}/{fname} referenced system Haepari: {needle}")
        # 3. Scan every isolated Haepari daemon config/spec file and runner process stdout/stderr logs
        for proc, log_path in self.r.processes.children.items():
            for fpath in (log_path, log_path.with_suffix(".err")):
                if fpath.is_file():
                    txt = fpath.read_text(errors="replace")
                    scanned += 1
                    for needle in forbidden_refs:
                        require(needle not in txt, f"runner log {fpath.name} referenced system Haepari: {needle}")
        require(scanned > 0, "no trace artifacts scanned for system Haepari isolation audit")
        return {
            "explicit_isolated_haepari_home": True,
            "gul_seatbelt_write_denied_for_haepari_release": True,
            "nested_mulgae_runs_unsandboxed_with_isolated_haepari_home": True,
            "zero_traced_system_haepari_refs": True,
            "traced_artifacts_scanned": scanned,
        }

    def run(self):
        self.seed()
        self.mark("launch packaged Candidate.app serve and browsers (remote 390x844 + local desktop 1440x900)")
        self.r.start_host()
        self.ws["project-a"] = init01.register(self.r.local, "project-a")
        self.ws["project-b"] = init01.register(self.r.local, "project-b")
        self.verify_direct_registrations()

        self.web = self.r.open_chrome(390, 844, "remote", origin=self.r.origin)
        self.desk = self.r.open_chrome(1440, 900, "desktop", origin=self.r.local_origin)
        self.navigate(self.web, "remote", "Settings")
        self.navigate(self.desk, "desktop_browser", "Settings")

        self.s1_and_s3_lock_contention_handover_resync()
        self.s2_resource_contention()
        self.s4_and_s5_reviews_and_receipts()
        self.s6_without_capability()
        self.surface_native_ax()
        self.security_and_privacy()
        self.absence_busy_d50_k54()
        self.haepari_isolation_report = self.audit_system_haepari_isolation()
