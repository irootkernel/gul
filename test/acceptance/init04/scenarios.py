"""INIT-04 live acceptance scenario drivers against pinned Gate K4 binaries."""

import contextlib
import copy
import errno
import fcntl
import http.client
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import signal
import stat
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

from evidence import K4, digest, encode, redacted, require, tree_digest
from init04_runner import (
    AMBIENT_CANARY, AMBIENT_KEYS, AX, SETTINGS, WKProbe, init01, read_json, until,
)

AREAS = {
    "Settings": ("설정", "설정"),
    "DocsSync": ("문서 동기화", "문서 동기화"),
    "Usage": ("사용량", "사용량"),
}
ACTOR_EMAIL = "sanho-fixture@gul.invalid"
DISPLAY_CANARY = "<script>"
BRANCH_BLOCKED = "blocked/<script>"
CONFLICT_FILE = "conflict-<script>.md"

CODEX_QUOTA_OK = (
    '{"id":3,"result":{"rateLimitsByLimitId":{"codex":{"limitId":"codex",'
    '"primary":{"usedPercent":37,"windowDurationMins":10080,"resetsAt":1790411774},"secondary":null}}}}'
)
CODEX_QUOTA_NORESET = (
    '{"id":3,"result":{"rateLimitsByLimitId":{"codex":{"limitId":"codex",'
    '"primary":{"usedPercent":22,"windowDurationMins":10080},"secondary":null}}}}'
)
CODEX_QUOTA_ERR = '{"id":3,"error":{"code":-32603,"message":"fixture quota failure"}}'
GROK_BILLING_OK = (
    '{"jsonrpc":"2.0","id":3,"result":{"config":{"creditUsagePercent":33.0,'
    '"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-09-19T15:52:30Z","end":"2026-09-26T15:52:30Z"}}}}'
)
GROK_BILLING_ZERO = (
    '{"jsonrpc":"2.0","id":3,"result":{"config":{'
    '"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-09-19T15:52:30Z","end":"2026-09-26T15:52:30Z"}}}}'
)

GIT_SHIM = """#!/bin/sh
line="${GIT_OPTIONAL_LOCKS-unset}\t$PWD"
for arg do line="$line\t$arg"; done
printf '%s\\n' "$line" >> "$GUL_SANHO_GIT_CALLS"
exec "$GUL_SANHO_REAL_GIT" "$@"
"""

CODEX_SCRIPT = f"""#!/bin/sh
/usr/bin/env > "$HOME/provider-env/codex.$$"
printf '%s\\n' codex >> "$HOME/provider-calls"
while IFS= read -r request; do
  case "$request" in
    *'"method":"initialize"'*) printf '%s\\n' '{{"id":1,"result":{{"platformOs":"macos"}}}}' ;;
    *'"method":"account/read"'*) printf '%s\\n' '{{"id":2,"result":{{"account":{{"type":"chatgpt","email":"fixture@example.com","planType":"pro"}}}}}}' ;;
    *'"method":"account/rateLimits/read"'*)
      case "$CODEX_HOME" in
        */codex-noreset)
          printf '%s\\n' '{CODEX_QUOTA_NORESET}' ;;
        *)
          IFS= read -r action < "$HOME/action"
          case "$action" in
            slow) exec /bin/sleep 60 ;;
            gate|gate_exit)
              printf '%s\\n' "$$" > "$HOME/quota-ready"
              IFS= read -r release < "$HOME/quota-release" || exit 91
              [ "$release" = release ] || exit 92
              if [ "$action" = gate_exit ]; then exit 0; fi ;;
          esac
          IFS= read -r quota < "$HOME/quota"
          printf '%s\\n' "$quota" ;;
      esac ;;
  esac
done
"""

GROK_SCRIPT = """#!/bin/sh
/usr/bin/env > "$HOME/provider-env/grok.$$"
printf '%s\\n' grok >> "$HOME/provider-calls"
while IFS= read -r request; do
  case "$request" in
    *'"method":"initialize"'*) printf '%s\\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"authMethods":[{"id":"cached_token","name":"cached_token"},{"id":"grok.com","name":"Grok"}],"defaultAuthMethodId":"cached_token"}}' ;;
    *'"method":"authenticate"'*) printf '%s\\n' '{"jsonrpc":"2.0","id":2,"result":{"_meta":{"auth_mode":"Oidc","subscription_tier":"SuperGrok Heavy"}}}' ;;
    *'"method":"_x.ai/billing"'*)
      IFS= read -r billing < "$HOME/billing"
      printf '%s\\n' "$billing" ;;
  esac
done
"""


class Campaign:
    def __init__(self, runtime):
        self.r = runtime
        self.results = {}
        self.captures = {
            "desktop": {"kind": "Candidate.app AX", "areas": {}},
            "remote": {"kind": "Chrome 158 remote", "areas": {}, "viewport": [390, 844], "desktop_authority": False},
            "desktop_browser": {"kind": "Chrome 158 desktop", "areas": {}, "viewport": [1440, 900]},
        }
        self.ws = {}
        self.ws_root = runtime.root / "ws"
        self.step = "fixture preparation"
        self.trace_serial = 0
        self.sanho_traces = []
        self.gb_traces = []
        self.privacy_samples = 0
        self.native_canaries_verified = set()
        self.indexes = {}
        self.real_git = shutil.which("git")
        require(self.real_git and os.path.isabs(self.real_git), "git binary on absolute PATH required")

    def mark(self, step):
        self.step = step
        print(f"INIT-04: {step}", flush=True)

    def passed(self, case, **details):
        self.results[case] = {"status": "passed", **details}

    # --- Fixture Seeding ---

    def seed_sanho(self):
        self.sanho_root = self.r.root / "sanho-fx"
        self.sanho_home = self.sanho_root / "sanho-home"
        self.sanho_standalone_home = self.sanho_root / "standalone-home"
        self.sanho_bin = self.sanho_root / "bin"
        self.sanho_user_home = self.sanho_root / "home"
        self.sanho_tmp = self.sanho_root / "tmp"
        for d in (self.sanho_root, self.sanho_bin, self.sanho_user_home, self.sanho_tmp):
            d.mkdir(mode=0o700)
        self.git_calls = self.sanho_root / "git.calls"
        git_shim_path = self.sanho_bin / "git"
        git_shim_path.write_text(GIT_SHIM)
        git_shim_path.chmod(0o700)
        self.sanho_env = {
            "HOME": str(self.sanho_user_home),
            "SANHO_HOME": str(self.sanho_home),
            "TMPDIR": str(self.sanho_tmp),
            "PATH": f"{self.sanho_bin}:/usr/bin:/bin",
            "GIT_OPTIONAL_LOCKS": "0",
            "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_CONFIG_GLOBAL": "/dev/null",
            "GIT_ALLOW_PROTOCOL": "file",
            "GIT_TERMINAL_PROMPT": "0",
            "GIT_AUTHOR_NAME": "Gul fixture",
            "GIT_AUTHOR_EMAIL": ACTOR_EMAIL,
            "GIT_COMMITTER_NAME": "Gul fixture",
            "GIT_COMMITTER_EMAIL": ACTOR_EMAIL,
            "GUL_SANHO_REAL_GIT": self.real_git,
            "GUL_SANHO_GIT_CALLS": str(self.git_calls),
        }
        self.r.private.update({ACTOR_EMAIL, str(self.sanho_root)})
        self.canonical_git = self.sanho_root / "canonical.git"
        self.empty_git = self.sanho_root / "empty.git"
        self.canonical_url = "file://" + str(self.canonical_git)
        self.empty_url = "file://" + str(self.empty_git)
        self.r.private.update({self.canonical_url, self.empty_url})

        def sgit(cwd, *args, stdin=None):
            return self.r.command(
                [self.real_git, "-c", "core.hooksPath=/dev/null", *args],
                cwd=cwd, env=self.sanho_env, stdin=stdin,
            ).strip()

        def sanho_cli(cwd, *args, env=None):
            return self.r.command(
                [self.r.registration_bins["sanho-epic004"], *args],
                cwd=cwd, env=env or self.sanho_env,
            )

        for bare in (self.canonical_git, self.empty_git):
            sgit(self.sanho_root, "init", "-q", "--bare", "-b", "main", str(bare))

        self.app_dir = self.ws_root / "app"
        self.sub_dir = self.app_dir / "sub"
        self.unmanaged_dir = self.ws_root / "unmanaged"
        self.never_fetched_dir = self.ws_root / "never-fetched"
        for repo in (self.app_dir, self.unmanaged_dir, self.never_fetched_dir):
            sgit(self.ws_root, "init", "-q", "-b", "main", str(repo))
            sgit(repo, "commit", "-q", "--allow-empty", "-m", "Application seed")
        self.sub_dir.mkdir(mode=0o700)

        self.worktrees = {"main": self.app_dir}
        for key, branch in (("behind", "behind"), ("ahead", "ahead"), ("unknown", "unknown"), ("blocked", BRANCH_BLOCKED)):
            wt = self.ws_root / key
            sgit(self.app_dir, "worktree", "add", "-q", "-b", branch, str(wt))
            self.worktrees[key] = wt

        def install(target_dir, url, env=None):
            sanho_cli(target_dir, "init", "--project", "gul-qualification", "--docs-repo-url", url,
                      "--actor-email", ACTOR_EMAIL, "--force", "-y", env=env)
            sgit(target_dir, "add", ".gitignore")
            sgit(target_dir, "commit", "-q", "-m", "Adopt fixture docs")

        standalone_env = {**self.sanho_env, "SANHO_HOME": str(self.sanho_standalone_home)}
        self.standalone_env = standalone_env
        install(self.never_fetched_dir, self.empty_url, env=standalone_env)
        marker = self.never_fetched_dir / ".git/sanho/canonical/sanho-last-fetch"
        require(marker.is_file(), "sanho-last-fetch marker missing on standalone fixture")
        marker.unlink()

        install(self.worktrees["unknown"], self.canonical_url)

        def canonical_commit(parent, content, subject):
            blob = sgit(self.canonical_git, "hash-object", "-w", "--stdin", stdin=content.encode())
            tree_spec = f"100644 blob {blob}\t{CONFLICT_FILE}\n".encode()
            tree = sgit(self.canonical_git, "mktree", stdin=tree_spec)
            args = ["commit-tree", tree, "-m", subject]
            if parent:
                args += ["-p", parent]
            commit = sgit(self.canonical_git, *args)
            sgit(self.canonical_git, "update-ref", "refs/heads/main", commit)
            return commit

        c0 = canonical_commit("", "original\n", "Canonical C0")
        for key in ("behind", "blocked"):
            install(self.worktrees[key], self.canonical_url)
        blocked_doc = self.worktrees["blocked"] / "docs" / CONFLICT_FILE
        blocked_doc.write_text("application edit\n")
        sgit(self.worktrees["blocked"], "add", f"docs/{CONFLICT_FILE}")
        sgit(self.worktrees["blocked"], "commit", "-q", "-m", "Conflicting application edit")

        self.private_log_canary = str(self.sanho_root / "private-log-path")
        self.r.private.add(self.private_log_canary)
        self.canonical_head = canonical_commit(
            c0, "canonical edit\n", f"Canonical C1 {DISPLAY_CANARY} {self.private_log_canary}",
        )
        install(self.app_dir, self.canonical_url)
        canonical_commit(self.canonical_head, "later edit\n", "Canonical C2")
        install(self.worktrees["ahead"], self.canonical_url)
        sgit(self.canonical_git, "update-ref", "refs/heads/main", self.canonical_head)
        sanho_cli(self.app_dir, "status", "--refresh", "--json")

        # Snapshot Git index files and clear setup git calls before observation begins.
        for name, wt in [*self.worktrees.items(), ("standalone", self.never_fetched_dir)]:
            idx_path = Path(sgit(wt, "rev-parse", "--path-format=absolute", "--git-path", "index"))
            st = idx_path.stat()
            self.indexes[name] = (idx_path, st.st_ino, st.st_mtime_ns, idx_path.read_bytes())
        self.git_calls.write_text("")

    def seed_gaebokchi(self):
        self.gb_root = self.r.root / "gb-fx"
        self.gb_home = self.gb_root / "home"
        self.gb_tmp = self.gb_root / "tmp"
        self.gb_pbin = self.gb_root / "providers"
        for d in (self.gb_root, self.gb_home, self.gb_home / ".config/gaebokchi",
                  self.gb_home / "provider-env", self.gb_home / "codex",
                  self.gb_home / "codex-noreset", self.gb_home / "grok",
                  self.gb_tmp, self.gb_pbin):
            d.mkdir(mode=0o700, parents=True, exist_ok=True)
        for name, content in (("codex", CODEX_SCRIPT), ("grok", GROK_SCRIPT)):
            p = self.gb_pbin / name
            p.write_text(content)
            p.chmod(0o700)
        self.gb_env = {
            "HOME": str(self.gb_home),
            "TMPDIR": str(self.gb_tmp),
            "PATH": f"{self.gb_pbin}:/usr/bin:/bin",
        }
        self.gb_account_canary = str(self.gb_home / "private-account-path")
        self.r.private.update({str(self.gb_root), self.gb_account_canary, "private-account-path"})
        self.set_gaebokchi_scenario("complete_with_null_reset")

    def set_gaebokchi_scenario(self, mode):
        for name in ("quota-ready", "quota-release"):
            p = self.gb_home / name
            if p.exists() or p.is_symlink():
                p.unlink()
        acct = json.dumps(f"work {DISPLAY_CANARY} {self.gb_account_canary}")
        if mode == "complete_with_null_reset":
            config = (
                f"codex:\n  - name: {acct}\n    path: ~/codex\n"
                f"  - name: noreset\n    path: ~/codex-noreset\n"
                f"grok:\n  - name: weekly\n    path: ~/grok\n"
            )
            quota, billing, action = CODEX_QUOTA_OK, GROK_BILLING_OK, "reply"
        elif mode == "grok_zero":
            config = f"codex:\n  - name: {acct}\n    path: ~/codex\ngrok:\n  - name: weekly\n    path: ~/grok\n"
            quota, billing, action = CODEX_QUOTA_ERR, GROK_BILLING_ZERO, "reply"
        elif mode in ("blocked_for_busy", "hang_no_output"):
            config = f"codex:\n  - name: {acct}\n    path: ~/codex\ngrok:\n  - name: weekly\n    path: ~/grok\n"
            quota, billing = CODEX_QUOTA_OK, GROK_BILLING_OK
            action = "gate" if mode == "blocked_for_busy" else "gate_exit"
            os.mkfifo(self.gb_home / "quota-release", 0o600)
        elif mode == "slow_codex":
            config = f"codex:\n  - name: {acct}\n    path: ~/codex\ngrok:\n  - name: weekly\n    path: ~/grok\n"
            quota, billing, action = CODEX_QUOTA_OK, GROK_BILLING_OK, "slow"
        elif mode == "complete":
            config = f"codex:\n  - name: {acct}\n    path: ~/codex\ngrok:\n  - name: weekly\n    path: ~/grok\n"
            quota, billing, action = CODEX_QUOTA_OK, GROK_BILLING_OK, "reply"
        else:
            raise ValueError(f"unknown gaebokchi fixture mode {mode}")
        (self.gb_home / ".config/gaebokchi/config.yaml").write_text(config)
        (self.gb_home / "quota").write_text(quota + "\n")
        (self.gb_home / "billing").write_text(billing + "\n")
        (self.gb_home / "action").write_text(action + "\n")

    def gb_provider_calls(self):
        p = self.gb_home / "provider-calls"
        return p.read_text().split() if p.exists() else []

    def gb_wait_quota_ready(self, timeout=8):
        ready = self.gb_home / "quota-ready"
        def check():
            if ready.exists():
                raw = ready.read_text().strip()
                if raw.isdigit() and int(raw) > 1:
                    return int(raw)
            return None
        return until(check, "fake Codex never reached the quota gate", timeout=timeout)

    def gb_release_quota(self, timeout=4):
        gate = self.gb_home / "quota-release"
        if not gate.exists():
            return
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            try:
                fd = os.open(gate, os.O_WRONLY | os.O_NONBLOCK)
            except OSError as exc:
                if exc.errno == errno.ENXIO:
                    time.sleep(0.02)
                    continue
                raise
            try:
                os.write(fd, b"release\n")
            finally:
                os.close(fd)
            return

    def gb_wait_grok_finished(self, since_files, timeout=8):
        env_dir = self.gb_home / "provider-env"
        def done():
            for p in env_dir.iterdir():
                if p.name in since_files or not p.name.startswith("grok."):
                    continue
                pid = int(p.name.split(".", 1)[1])
                try:
                    os.kill(pid, 0)
                except ProcessLookupError:
                    return True
            return False
        until(done, "fake Grok did not finish before interruption", timeout=timeout)

    # --- CLI Tracing & Registration ---

    def trace_cli(self, name, binary=None, *, synthetic_file=None, synthetic_exit_file=None):
        """Wrap a pinned K4 binary with SHA-256 verification and clean /bin/sh env/argv/stdout/exit trace."""
        real = Path(binary) if binary else self.r.registration_bins[name]
        expected_sha = K4[name][0] if binary is None else digest(real.read_bytes())[7:]
        self.trace_serial += 1
        rec_dir = self.r.root / f"trace-{name}-{self.trace_serial}"
        rec_dir.mkdir(mode=0o700)
        shim = self.r.root / "bin" / f"{name}-shim-{self.trace_serial}"
        synth_str = str(synthetic_file) if synthetic_file else ""
        synth_exit_str = str(synthetic_exit_file) if synthetic_exit_file else ""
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
trap ':' TERM INT
if [ "$*" = "--json" ] && [ -n {q(synth_exit_str)} ] && [ -f {q(synth_exit_str)} ]; then
  : > "$record/stdout"
  IFS= read -r code < {q(synth_exit_str)}
elif [ "$*" = "--json" ] && [ -n {q(synth_str)} ] && [ -f {q(synth_str)} ]; then
  /bin/cat {q(synth_str)} > "$record/stdout"
  code=$?
else
  /bin/sh -c 'printf "%s\\n" "$$" > "$1/pid"; shift; exec "$@"' trace-exec "$record" {q(str(real))} "$@" > "$record/stdout"
  code=$?
fi
printf '%s\\n' "$code" > "$record/exit"
/bin/cat "$record/stdout"
exit "$code"
""")
        shim.chmod(0o500)
        if name.startswith("sanho"):
            self.sanho_traces.append((name, rec_dir))
        elif name.startswith("gaebokchi"):
            self.gb_traces.append((name, rec_dir))
        return shim, rec_dir

    @staticmethod
    def trace_records(rec_dir):
        out = []
        if not rec_dir.exists():
            return out
        for entry in sorted(rec_dir.iterdir()):
            if not entry.is_dir() or not entry.name.startswith("call."):
                continue
            cwd_file = entry / "cwd"
            argv_file = entry / "argv"
            env_file = entry / "env"
            pid_file = entry / "pid"
            exit_file = entry / "exit"
            stdout_file = entry / "stdout"
            env_map = {}
            if env_file.exists():
                for line in env_file.read_text().splitlines():
                    if "=" in line:
                        k, v = line.split("=", 1)
                        env_map[k] = v
            argv_list = argv_file.read_text().splitlines() if argv_file.exists() else []
            parts = entry.name.split(".")
            ts_val = int(parts[1]) / 1_000_000.0 if len(parts) >= 3 and parts[1].isdigit() else 0.0
            out.append({
                "dir": entry,
                "ts": ts_val,
                "cwd": cwd_file.read_text().strip() if cwd_file.exists() else "",
                "argv": argv_list,
                "env": env_map,
                "pid": int(pid_file.read_text().strip()) if pid_file.exists() and pid_file.read_text().strip().isdigit() else 0,
                "exit": exit_file.read_text().strip() if exit_file.exists() else "",
                "stdout": stdout_file.read_bytes() if stdout_file.exists() else b"",
            })
        return out

    def running_child_pid(self, rec_dir, timeout=6):
        def find():
            for rec in self.trace_records(rec_dir):
                if rec["pid"] > 1 and rec["exit"] == "":
                    try:
                        os.kill(rec["pid"], 0)
                        return rec["pid"]
                    except ProcessLookupError:
                        pass
            return None
        return until(find, "no running traced child PID found", timeout=timeout)

    def save_tool(self, tool, reg):
        current = self.r.local.rpc(SETTINGS, "ListTools", {"toolId": tool})
        return self.r.local.rpc(SETTINGS, "SaveTool", {"expectedRevision": current["revision"], "registration": reg})

    def sanho_reg(self, binary, *, env=None, target_mode="flag", target_flag="-C", probe=("version", "--contract", "--json"),
                  workspaces=None, enabled=True):
        cli = {"targetMode": target_mode, "environment": env or self.sanho_env}
        if target_flag:
            cli["targetFlag"] = target_flag
        if probe:
            cli["handshakeArgv"] = list(probe)
        reg = {
            "toolId": "sanho", "enabled": enabled, "remote": True,
            "locator": {"kind": "binary", "path": str(binary)},
            "pin": {"kind": "version-range", "min": "v0.2.10"},
            "cli": cli,
        }
        if workspaces is not None:
            reg["workspaceIds"] = list(workspaces)
        return reg

    def gb_reg(self, binary, *, pin_kind="schema-range", pin_min="1", pin_value="", deadline=60000, enabled=True):
        pin = {"kind": pin_kind}
        if pin_min:
            pin["min"] = pin_min
        if pin_value:
            pin["value"] = pin_value
        return {
            "toolId": "gaebokchi", "enabled": enabled, "remote": True,
            "locator": {"kind": "binary", "path": str(binary)},
            "pin": pin,
            "cli": {"targetMode": "none", "deadlineMillis": deadline, "environment": self.gb_env},
        }

    def health(self, client, tool, workspace, want):
        def observe():
            row = init01.row(client, tool, workspace)
            return row if row["health"] in want else None
        return until(observe, f"{tool} health did not reach {want}", timeout=10)

    # --- Remote HTTP / Browser Helpers ---

    def remote_clean(self, value):
        raw = json.dumps(value, ensure_ascii=False)
        for canary in (str(self.r.root), str(self.sanho_root), str(self.gb_root),
                       ACTOR_EMAIL, self.canonical_url, self.empty_url,
                       self.private_log_canary, self.gb_account_canary,
                       "private-account-path", "private-log-path", AMBIENT_CANARY):
            require(canary not in raw, f"remote response leaked private canary")
        require(not re.search(r'"(?:actor_email|workspace_id)"\s*:', raw), "remote response contained host-only field")
        self.privacy_samples += 1

    def inventory(self, workspace, *, client=None, status=200):
        c = client or self.web
        res = c.post("/gul.v2.Cockpit/ListWorktrees", {"tool": "sanho", "workspace": workspace})
        require(res["status"] == status, f"ListWorktrees HTTP {res['status']}, expected {status}")
        if status == 200:
            self.remote_clean(res["body"])
            self.r.remember(res["body"])
        return res["body"]

    def invoke_remote(self, payload, *, status=200):
        delay = self.web.next_mutation - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        res = self.web.post("/gul.v2.Cockpit/Invoke", payload)
        self.web.next_mutation = time.monotonic() + 0.55
        require(res["status"] == status,
                f"remote Invoke {payload.get('tool')}/{payload.get('operation')} HTTP {res['status']}, expected {status}")
        self.remote_clean(res["body"])
        self.r.remember(res["body"])
        return res

    def invoke_local_raw(self, payload, *, timeout=25):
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
            headers = {k.lower(): v for k, v in resp.headers.items()}
            raw = resp.read()
            return resp.code, headers, json.loads(raw or b"{}"), raw

    def invoke_remote_raw(self, payload):
        """Perform authenticated remote POST via browser fetch so we also inspect exact response headers."""
        delay = self.web.next_mutation - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        result = self.web.js("""
            const res = await page.evaluate(async input => {
              const r = await fetch('/gul.v2.Cockpit/Invoke', {
                method: 'POST', headers: input.headers, body: JSON.stringify(input.payload),
              });
              const text = await r.text();
              return {
                status: r.status,
                fetchedAt: r.headers.get('x-gul-usage-fetched-at') || '',
                raw: text,
                body: text ? JSON.parse(text) : {},
              };
            }, input);
            return res;
        """, {"headers": self.web.headers(), "payload": payload}, step="remote Invoke with headers")
        self.web.next_mutation = time.monotonic() + 0.55
        self.remote_clean(result["body"])
        return result

    def navigate(self, browser, capture_key, area, workspace=None):
        name, heading = AREAS[area]
        res = browser.js("""
            const deadline = Date.now() + 15000;
            const step = async (msg, fn) => {
              try { return await fn(Math.max(1, deadline - Date.now())); }
              catch { throw Error(msg); }
            };
            const link = page.getByRole('link', {name: input.name, exact: true}).filter({visible: true});
            if (!await link.count())
              await step('cockpit menu did not open', timeout => page.getByRole('button', {name: '콕핏 메뉴', exact: true}).click({timeout}));
            await step('navigation link did not open', timeout => link.first().click({timeout}));
            const h = page.getByRole('heading', {name: input.heading, exact: true}).first();
            await step('page heading did not appear', timeout => h.waitFor({timeout}));
            if (input.workspace) {
              const target = page.locator('main label:has-text("워크스페이스") select, section label:has-text("워크스페이스") select').first();
              const opt = target.locator('option[value="' + input.workspace + '"]');
              await step('workspace select absent', timeout => target.waitFor({timeout}));
              await step('workspace option absent', timeout => opt.waitFor({state: 'attached', timeout}));
              if (await target.inputValue({timeout: 3000}) !== input.workspace)
                await step('workspace select failed', timeout => target.selectOption(input.workspace, {timeout}));
            }
            return await step('heading read failed', timeout => h.innerText({timeout}));
        """, {"name": name, "heading": heading, "workspace": workspace}, step=f"open {area}")
        if capture_key:
            self.captures[capture_key]["areas"][area] = [res]
        return res

    def check_no_mutation_controls(self, browser, label):
        labels = browser.js("""
            return (await page.locator('main button, main [role=button], main a').allTextContents())
              .map(t => t.trim()).filter(Boolean);
        """, step=f"check read-only controls on {label}")
        require(not any(re.search(
            r"^(?:sync|push|pull|publish|init|refresh\s+--refresh|동기화 실행|게시|푸시|강제)(?:\s|$)",
            text, re.IGNORECASE) for text in labels), f"unexpected mutation control on {label}")

    def check_no_injected_scripts(self, browser):
        count = browser.js("""
            return await page.evaluate(() => document.querySelectorAll('main script').length);
        """, step="verify zero injected script tags")
        require(count == 0, "untrusted text injected a <script> element into DOM")

    def open_watch(self, key, workspace, ref, refs):
        self.web.js(r"""
            await page.evaluate(async input => {
              const watches = window.init04Watch ??= {};
              const controller = new AbortController();
              const state = watches[input.key] = {controller, frames: [], transport: 'open'};
              const r = await fetch('/gul.v2.Cockpit/Watch', {
                method: 'POST', headers: input.headers, signal: controller.signal,
                body: JSON.stringify(input.target),
              });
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
            await page.waitForFunction(k => window.init04Watch[k].frames.some(f => f.type === 'ready'), input.key);
            return true;
        """, {"key": key, "headers": self.web.headers(), "target": {
            "tool": "sanho", "workspace": workspace, "worktree_ref": ref, "worktree_refs": refs, "focus": "focused",
        }}, step=f"open sanho Watch {key}")

    def watch_frames(self, key):
        frames = self.web.js("return await page.evaluate(k => window.init04Watch[k].frames, input);", key,
                             step=f"read Watch frames {key}")
        self.remote_clean(frames)
        self.r.remember(frames)
        return frames

    def watch_focus(self, subscription, focus):
        res = self.web.post("/gul.v2.Cockpit/Focus", {"subscription": subscription, "focus": focus})
        require(res["status"] in (200, 204), f"Focus {focus} returned HTTP {res['status']}")

    def close_watch(self, key):
        self.web.js("await page.evaluate(k => window.init04Watch?.[k]?.controller.abort(), input); return true;",
                    key, step=f"close Watch {key}")

    def stub_binary(self, name, body):
        p = self.r.root / "bin" / name
        p.write_text("#!/bin/sh\nprintf '%s\\n' " + shlex.quote(body) + "\n")
        p.chmod(0o500)
        return p

    # --- Scenarios ---

    def verify_direct_registrations(self):
        self.mark("verify direct unshimmed K4 binary registrations")
        self.save_tool("sanho", self.sanho_reg(
            self.r.registration_bins["sanho-epic004"],
            workspaces=[self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]],
        ))
        s_row = self.health(self.r.local, "sanho", self.ws[self.app_dir], {"compatible"})
        require(s_row.get("pollingEnabled") is True, "direct sanho-epic004 did not report pollingEnabled=true")
        self.save_tool("gaebokchi", self.gb_reg(self.r.registration_bins["gaebokchi-epic016"]))
        self.health(self.r.local, "gaebokchi", None, {"compatible"})
        require(len(self.gb_provider_calls()) == 0, "direct gaebokchi-epic016 health probe ran a provider")

    def s1_sanho_handshake(self):
        self.mark("S1 Sanho handshake (EPIC-004, v0.2.10 fallback, -dev, malformed)")
        all_ws = [self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]]

        # 1. sanho-epic004
        shim4, rec4 = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(shim4, workspaces=all_ws))
        row4 = self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        require(row4.get("pollingEnabled") is True, "sanho-epic004 must report pollingEnabled=true")
        inv = self.inventory(self.ws[self.app_dir])
        cur_ref = inv["current_worktree_ref"]
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": cur_ref, "operation": "status"})
        # show must be rejected from runnable allowlist
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": cur_ref, "operation": "show"},
                           status=400)
        recs4 = self.trace_records(rec4)
        probes4 = [r["argv"] for r in recs4 if r["argv"] and r["argv"][0] == "version"]
        reads4 = [r for r in recs4 if r["argv"] and r["argv"][0] == "-C"]
        require(probes4 == [["version", "--contract", "--json"]], f"unexpected sanho-epic004 probes: {probes4}")
        require(reads4 and all(r["cwd"] == "/" and r["argv"][0] == "-C" for r in reads4),
                "sanho-epic004 did not use -C from neutral /")

        # 2. sanho-v0.2.10 fallback
        shim10, rec10 = self.trace_cli("sanho-v0.2.10")
        self.save_tool("sanho", self.sanho_reg(shim10, target_mode="cwd", target_flag="", probe=(), workspaces=all_ws))
        row10 = self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        require(not row10.get("pollingEnabled"), "sanho-v0.2.10 must report pollingEnabled=false")
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": cur_ref, "operation": "status"})
        recs10 = self.trace_records(rec10)
        probes10 = [r["argv"] for r in recs10 if r["argv"] and r["argv"][0] == "version"]
        reads10 = [r for r in recs10 if r["argv"] == ["status", "--json"]]
        require(probes10 == [["version", "--contract", "--json"], ["version", "--json"]],
                f"unexpected sanho-v0.2.10 probes: {probes10}")
        require(len(reads10) == 1 and Path(reads10[0]["cwd"]).resolve() == self.app_dir.resolve(),
                "sanho-v0.2.10 did not execute status in worktree cwd")

        # 3. sanho-dev incompatible
        shim_dev, rec_dev = self.trace_cli("sanho-dev")
        self.save_tool("sanho", self.sanho_reg(shim_dev, workspaces=all_ws))
        row_dev = self.health(self.web, "sanho", self.ws[self.app_dir], {"incompatible"})
        require(not row_dev.get("pollingEnabled"), "sanho-dev must report pollingEnabled=false")
        dev_res = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": cur_ref, "operation": "status"},
                                     status=409)
        dev_reads = [r for r in self.trace_records(rec_dev) if not (r["argv"] and r["argv"][0] == "version")]
        require(dev_res["body"].get("code") == "incompatible" and len(dev_reads) == 0,
                "sanho-dev was not rejected cleanly with zero observation reads")

        # 4. malformed handshake incompatible
        bad_bin = self.stub_binary("sanho-malformed", '{"name":"sanho","version":"v0.2.11","observation_reads_hardened":"yes"}')
        shim_bad, rec_bad = self.trace_cli("sanho-malformed", binary=bad_bin)
        self.save_tool("sanho", self.sanho_reg(shim_bad, workspaces=all_ws))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"incompatible"})
        bad_res = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": cur_ref, "operation": "status"},
                                     status=409)
        bad_reads = [r for r in self.trace_records(rec_bad) if not (r["argv"] and r["argv"][0] == "version")]
        require(bad_res["body"].get("code") == "incompatible" and len(bad_reads) == 0,
                "malformed Sanho handshake dispatched observation reads")

        # Restore traced sanho-epic004 for S2 and S3
        self.sanho_shim, self.sanho_rec = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(self.sanho_shim, workspaces=all_ws))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

        # Populate worktree refs via ListWorktrees (no Watch opened yet, so S3 starts with zero Broker cooldowns)
        inv_refs = self.inventory(self.ws[self.app_dir])
        self.refs = {row["branch"]: row["worktree_ref"] for row in inv_refs["worktrees"]}
        require(set(self.refs) == {"main", "behind", "ahead", "unknown", BRANCH_BLOCKED},
                f"unexpected fixture branches: {set(self.refs)}")

        self.passed("S1",
                    epic004_probe=["version", "--contract", "--json"],
                    epic004_target_flag="-C",
                    epic004_neutral_cwd=True,
                    epic004_polling_enabled=True,
                    epic004_show_rejected=True,
                    legacy_probes=[["version", "--contract", "--json"], ["version", "--json"]],
                    legacy_polling_enabled=False,
                    legacy_cwd_target=True,
                    dev_status=409, dev_code="incompatible", dev_reads=0,
                    malformed_status=409, malformed_code="incompatible", malformed_reads=0)

    def s2_docs_sync_view(self):
        self.mark("S2 Docs-sync view across all worktrees and validity flags")
        by_branch = self.refs

        # Navigate remote Chrome 390x844 to DocsSync and check controls + escaping
        self.navigate(self.web, "remote", "DocsSync", self.ws[self.app_dir])
        self.check_no_mutation_controls(self.web, "DocsSync")

        expected_rel = {"main": (0, 0), "behind": (1, 0), "ahead": (0, 1), "unknown": None, BRANCH_BLOCKED: (1, 0)}
        observed_worktrees = []
        blocked_verdict = None
        # Batch all 20 remote Invoke calls (4 read ops x 5 worktrees) inside one browser session eval.
        batch_reqs = []
        for branch, ref in by_branch.items():
            for op in ("status", "log", "preview", "sync --inspect"):
                batch_reqs.append({"branch": branch, "op": op, "payload": {
                    "tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": ref, "operation": op,
                }})
        batch_results = self.web.js("""
            const out = [];
            for (const item of input.reqs) {
              const r = await page.evaluate(async arg => {
                const resp = await fetch('/gul.v2.Cockpit/Invoke', {
                  method: 'POST', headers: arg.headers, body: JSON.stringify(arg.payload),
                });
                const text = await resp.text();
                return {status: resp.status, raw: text, body: text ? JSON.parse(text) : {}};
              }, {headers: input.headers, payload: item.payload});
              out.push({branch: item.branch, op: item.op, ...r});
            }
            return out;
        """, {"headers": self.web.headers(), "reqs": batch_reqs}, step="batch S2 remote Sanho Invoke matrix")
        by_key = {}
        for res in batch_results:
            self.remote_clean(res["body"])
            by_key[(res["branch"], res["op"])] = res

        for branch, ref in by_branch.items():
            st_raw = by_key[(branch, "status")]
            require(st_raw["status"] == 200, f"status failed on {branch}")
            doc = st_raw["body"]["data"]
            canon, rel = doc["canonical"], doc["relation"]
            require(canon["head"] == self.canonical_head and canon["empty"] is False
                    and canon["fetched_ever"] is True and isinstance(canon.get("data_age_seconds"), int),
                    f"canonical validity mismatch on {branch}")
            require(doc.get("siblings_status") == {"known": True, "reason": None},
                    f"healthy siblings_status mismatch on {branch}")
            if expected_rel[branch] is None:
                require(rel["known"] is False, "unknown worktree must have relation.known=false")
            else:
                b_want, a_want = expected_rel[branch]
                require(rel["known"] is True and rel["behind"] == b_want and rel["ahead"] == a_want,
                        f"relation mismatch on {branch}")
            log_raw = by_key[(branch, "log")]
            require(log_raw["status"] == 200 and "\\u003cscript\\u003e" in log_raw["raw"]
                    and "<script>" not in log_raw["raw"], "Sanho log display canary not JSON-escaped on wire")
            prev_raw = by_key[(branch, "preview")]
            require(prev_raw["status"] == 200, f"preview failed on {branch}")
            if branch == BRANCH_BLOCKED:
                pdoc = prev_raw["body"]["data"]
                blocked_verdict = pdoc.get("verdict")
                require(pdoc.get("blocked") is True and blocked_verdict == "sync_required"
                        and f"docs/{CONFLICT_FILE}" in (pdoc.get("conflicts") or []),
                        "blocked preview verdict/conflict mismatch")
                require("\\u003cscript\\u003e" in prev_raw["raw"] and "<script>" not in prev_raw["raw"],
                        "blocked conflict path canary not escaped on wire")
            insp_raw = by_key[(branch, "sync --inspect")]
            require(insp_raw["status"] == 200 and insp_raw["body"]["data"].get("state") == "none",
                    f"sync --inspect mismatch on {branch}")
            observed_worktrees.append("blocked" if branch == BRANCH_BLOCKED else branch)

        # Verify UI rendering on remote Chrome 390x844 across every fixture worktree:
        # positive behind/ahead/head/age on main/behind/ahead, omitted behind/ahead on unknown, and blocked verdict + inert canary.
        self.web.js(r"""
            const select = page.locator('main label:has-text("워크트리") select').first();
            const fieldValue = async (label) => {
              const dt = page.locator('main dl.read-observation-fields dt').filter({hasText: new RegExp('^' + label.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '$')}).first();
              await dt.waitFor({timeout: 10000});
              return (await dt.locator('+ dd').innerText()).trim();
            };
            for (const row of input.positive) {
              await select.selectOption(row.ref);
              await page.getByRole('button', {name: '상태 조회', exact: true}).click();
              await page.getByText('Gul 관측 시각 (UTC)').waitFor({timeout: 10000});
              const headVal = await fieldValue('표준 문서 HEAD');
              if (!headVal.includes(input.headPrefix)) throw Error(row.name + ' missing canonical HEAD');
              const ageVal = await fieldValue('마지막 가져오기 후 경과(초)');
              if (!/^\d+$/.test(ageVal)) throw Error(row.name + ' missing numeric age: ' + ageVal);
              const bVal = await fieldValue('뒤처진 커밋');
              const aVal = await fieldValue('앞선 커밋');
              if (bVal !== String(row.behind) || aVal !== String(row.ahead))
                throw Error(row.name + ' behind/ahead mismatch: ' + bVal + '/' + aVal);
            }
            await select.selectOption(input.unknownRef);
            await page.getByRole('button', {name: '상태 조회', exact: true}).click();
            await page.getByText('Gul 관측 시각 (UTC)').waitFor({timeout: 10000});
            const headUnknown = await fieldValue('표준 문서 HEAD');
            if (!headUnknown.includes(input.headPrefix)) throw Error('unknown missing canonical HEAD');
            const ageUnknown = await fieldValue('마지막 가져오기 후 경과(초)');
            if (!/^\d+$/.test(ageUnknown)) throw Error('unknown missing numeric age');
            const txtUnknown = await page.locator('main').innerText();
            if (txtUnknown.includes('뒤처진 커밋') || txtUnknown.includes('앞선 커밋'))
              throw Error('unknown worktree rendered behind/ahead counters');

            await select.selectOption(input.blockedRef);
            await page.getByRole('button', {name: '미리보기', exact: true}).click();
            await page.getByText('차단됨', {exact: true}).waitFor({timeout: 10000});
            await page.getByText('sync_required', {exact: true}).waitFor({timeout: 10000});
            await page.getByText(input.conflictText, {exact: true}).waitFor({timeout: 10000});

            await page.getByRole('button', {name: '로그 조회', exact: true}).click();
            await page.getByText('Canonical C1 <script>').first().waitFor({timeout: 10000});
            return true;
        """, {
            "positive": [
                {"name": "main", "ref": by_branch["main"], "behind": 0, "ahead": 0},
                {"name": "behind", "ref": by_branch["behind"], "behind": 1, "ahead": 0},
                {"name": "ahead", "ref": by_branch["ahead"], "behind": 0, "ahead": 1},
            ],
            "headPrefix": self.canonical_head[:12],
            "unknownRef": by_branch["unknown"],
            "blockedRef": by_branch[BRANCH_BLOCKED],
            "conflictText": f"docs/{CONFLICT_FILE}",
        }, step="verify DocsSync UI positive & negative fields across worktrees")
        self.check_no_injected_scripts(self.web)
        self.captures["remote"]["areas"]["DocsSync"].extend(["차단됨", "sync_required"])

        # Verify never-fetched standalone worktree (fetched_ever=false, empty=true, head="")
        solo_shim, solo_rec = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(solo_shim, env=self.standalone_env, workspaces=[self.ws[self.never_fetched_dir]]))
        self.health(self.web, "sanho", self.ws[self.never_fetched_dir], {"compatible"})
        solo_inv = self.inventory(self.ws[self.never_fetched_dir])
        solo_st = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.never_fetched_dir],
                                      "worktree_ref": solo_inv["current_worktree_ref"], "operation": "status"})
        sdoc = solo_st["body"]["data"]
        require(sdoc["canonical"]["fetched_ever"] is False and sdoc["canonical"]["empty"] is True
                and sdoc["canonical"]["head"] == "" and sdoc["relation"]["known"] is False,
                "never-fetched standalone validity signals mismatch")
        self.navigate(self.web, None, "DocsSync", self.ws[self.never_fetched_dir])
        self.web.js("""
            await page.getByRole('button', {name: '상태 조회', exact: true}).click();
            await page.getByText('기준 커밋 없음', {exact: true}).waitFor({timeout: 10000});
            const txt = await page.locator('main').innerText();
            if (txt.includes('표준 문서 HEAD') || txt.includes('마지막 가져오기 후 경과(초)') || txt.includes('뒤처진 커밋'))
              throw Error('never-fetched UI rendered head, age, or behind counters');
            return true;
        """, step="verify never-fetched UI omits head/age/behind")
        observed_worktrees.append("never-fetched")

        # Verify native stdout actually contained privacy canaries before remote redaction
        recs = self.trace_records(self.sanho_rec)
        native_status = [r["stdout"] for r in recs if len(r["argv"]) >= 3 and r["argv"][2] == "status" and r["exit"] == "0"]
        native_logs = [r["stdout"] for r in recs if len(r["argv"]) >= 3 and r["argv"][2] == "log" and r["exit"] == "0"]
        require(any(ACTOR_EMAIL.encode() in b and self.canonical_url.encode() in b for b in native_status),
                "native Sanho status lacked actor_email/canonical_url privacy canaries")
        require(any(self.private_log_canary.encode() in b for b in native_logs),
                "native Sanho log lacked private-log-path canary")
        self.native_canaries_verified.add("sanho")

        # Restore main app registration on fresh trace for S3
        self.sanho_shim, self.sanho_rec = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(
            self.sanho_shim, workspaces=[self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]],
        ))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

        self.passed("S2",
                    worktrees=sorted(observed_worktrees),
                    positive_ui_worktrees=["ahead", "behind", "main"],
                    behind_ahead_only_when_known=True,
                    age_only_when_fetched_ever=True,
                    head_only_when_not_empty=True,
                    blocked_verdict=blocked_verdict,
                    blocked_conflict_visible=True,
                    siblings_healthy=True)

    def s3_sanho_polling(self):
        self.mark("S3 Sanho live DocsSync UI visibility-gated Watch polling vs v0.2.10 explicit-only")
        main_ref = self.refs["main"]

        def status_reads_for(wt_path):
            target = str(wt_path.resolve())
            return [r for r in self.trace_records(self.sanho_rec)
                    if len(r["argv"]) >= 3 and r["argv"][0] == "-C"
                    and Path(r["argv"][1]).resolve() == Path(target) and r["argv"][2] == "status"]

        # Open DocsSync view directly in remote Chrome 390x844 WITHOUT clicking 상태 조회:
        # docs-sync-view.tsx's own DocsSyncWatch must seed, poll at focused ~15s cadence,
        # suppress age-only UI updates, render real mutations live, pause while hidden
        # (confirming Focus=hidden HTTP 204 and holding >= 63s past initial behind read),
        # and resume polling when tab focus and visibility are restored.
        self.navigate(self.web, "remote", "Settings")
        self.web.js("""
            const cdp = await page.context().newCDPSession(page);
            try {
              await cdp.send('Emulation.setFocusEmulationEnabled', {enabled: true});
            } finally {
              await cdp.detach();
            }
            if (page.context().pages().length !== 1) throw Error('DocsSync tab must be the only tab before switching');
            return true;
        """, step="enable CDP focus emulation for live DocsSync Watch")
        tab_opened = False
        try:
            self.navigate(self.web, "remote", "DocsSync", self.ws[self.app_dir])
            obs_0 = self.web.js("""
                const select = page.locator('main label:has-text("워크트리") select').first();
                if (await select.inputValue({timeout: 5000}) !== input.mainRef)
                  await select.selectOption(input.mainRef, {timeout: 5000});
                await page.getByText('Gul 관측 시각 (UTC)').waitFor({timeout: 15000});
                await page.getByText('표준 문서 HEAD', {exact: true}).first().waitFor({timeout: 10000});
                await page.getByText('변경 없음', {exact: true}).first().waitFor({timeout: 10000});
                const t = await page.locator('main time').first().getAttribute('datetime');
                if (!t || !t.endsWith('Z')) throw Error('live Watch missing UTC observed_at');
                return t;
            """, {"mainRef": main_ref}, step="observe initial DocsSync UI Watch render without clicks")

            until(lambda: len(status_reads_for(self.app_dir)) >= 1 and len(status_reads_for(self.worktrees["behind"])) >= 1,
                  "initial DocsSync UI Watch status traces missing", timeout=10)
            main_reads_0 = status_reads_for(self.app_dir)
            behind_reads_0 = status_reads_for(self.worktrees["behind"])
            t0 = main_reads_0[-1]["ts"]
            t_behind_0 = behind_reads_0[-1]["ts"]
            age_0 = json.loads(main_reads_0[-1]["stdout"])["canonical"]["data_age_seconds"]

            # Leave DocsSync open and focused for 17.5s with unchanged repo:
            # 1) focused main polls again with interval >= 13.5s and higher data_age_seconds
            # 2) age-excluded marker keeps UI observed_at unchanged (no duplicate update)
            # 3) unfocused behind does NOT poll during the 17.5s focused window
            self.mark("S3 wait 17.5s on open DocsSync UI for focused ~15s tick and unfocused skip")
            time.sleep(17.5)
            main_reads_1 = status_reads_for(self.app_dir)
            behind_reads_1 = status_reads_for(self.worktrees["behind"])
            require(len(main_reads_1) > len(main_reads_0),
                    f"focused DocsSync UI did not poll on ~15s cadence ({len(main_reads_0)}->{len(main_reads_1)})")
            interval = main_reads_1[len(main_reads_0)]["ts"] - t0
            age_1 = json.loads(main_reads_1[-1]["stdout"])["canonical"]["data_age_seconds"]
            require(13.5 <= interval <= 22.0 and age_1 > age_0,
                    f"focused poll interval/age out of bounds (dt={interval:.2f}s, age {age_0}->{age_1})")
            obs_1 = self.web.js("""
                return await page.locator('main time').first().getAttribute('datetime');
            """, step="verify age-only tick did not change DocsSync UI observed_at")
            require(obs_1 == obs_0, f"age-only tick updated UI observed_at ({obs_0} -> {obs_1})")
            require(len(behind_reads_1) == len(behind_reads_0),
                    f"unfocused behind polled during 17.5s focused window ({len(behind_reads_0)} -> {len(behind_reads_1)})")

            # Mutate main working copy docs while DocsSync view stays open (NO clicks!) -> live UI updates automatically
            self.mark("S3 mutate docs working copy and verify live DocsSync UI updates without clicks")
            dirty_file = self.app_dir / "docs/poll-tick.md"
            try:
                dirty_file.write_text("poll change\n")
                obs_2 = self.web.js("""
                    await page.getByText('변경 있음', {exact: true}).waitFor({timeout: 22000});
                    const t = await page.locator('main time').first().getAttribute('datetime');
                    return t;
                """, step="wait for live DocsSync UI Watch update after mutation")
                require(obs_2 and obs_2 > obs_0, f"live DocsSync UI observed_at did not advance ({obs_0} -> {obs_2})")
            finally:
                if dirty_file.exists():
                    dirty_file.unlink()

            # Switch to a second Chrome tab, confirm DocsSync sends POST /gul.v2.Cockpit/Focus
            # (focus="hidden", HTTP 204), hold hidden past >= 63s from initial behind read (exceeding
            # both 15s focused and 60s visible-unfocused cadences) with 0 Sanho reads, then switch back,
            # restore visibilityState (dispatching visibilitychange if overridden), and confirm resume.
            self.mark("S3 switch to second Chrome tab -> Focus=hidden 204 & >=63s 0 polls -> resume")
            self.web.js("""
                await page.evaluate(() => {
                  window.__init04FocusLog = [];
                  if (!window.__init04OrigFetch) {
                    window.__init04OrigFetch = window.fetch.bind(window);
                    window.fetch = async (...args) => {
                      const resp = await window.__init04OrigFetch(...args);
                      try {
                        const url = typeof args[0] === 'string' ? args[0] : (args[0]?.url || '');
                        if (url.endsWith('/gul.v2.Cockpit/Focus') && args[1]?.body) {
                          const parsed = JSON.parse(String(args[1].body));
                          window.__init04FocusLog.push({focus: parsed.focus, status: resp.status});
                        }
                      } catch {}
                      return resp;
                    };
                  }
                });
                const cdp = await page.context().newCDPSession(page);
                try {
                  await cdp.send('Emulation.setFocusEmulationEnabled', {enabled: false});
                } finally {
                  await cdp.detach();
                }
                return true;
            """, step="observe Focus RPCs and disable CDP focus emulation before Chrome tab switch")
            self.web.cli("tab-new", "about:blank", step="open second Chrome tab")
            tab_opened = True
            self.web.cli("tab-select", "1", step="activate second Chrome tab")
            time.sleep(0.8)
            hidden_trigger = self.web.js("""
                const pages = page.context().pages();
                if (pages.length !== 2 || pages[0] === page) throw Error('DocsSync tab is not unselected');
                const docsTab = pages[0];
                const trigger = await docsTab.evaluate(() => {
                  if (document.hidden && document.visibilityState === 'hidden') return 'native_visibilitychange';
                  window.__init04OrigVisDesc = Object.getOwnPropertyDescriptor(Document.prototype, 'visibilityState');
                  Object.defineProperty(document, 'visibilityState', {configurable: true, get: () => 'hidden'});
                  document.dispatchEvent(new Event('visibilitychange'));
                  return 'tab_switch_visibility_dispatch';
                });
                const deadline = Date.now() + 8000;
                while (Date.now() < deadline) {
                  const log = await docsTab.evaluate(() => window.__init04FocusLog || []);
                  if (log.some(e => e.focus === 'hidden' && e.status === 204)) return trigger;
                  await page.waitForTimeout(100);
                }
                const last = await docsTab.evaluate(() => window.__init04FocusLog || []);
                throw Error('DocsSync did not confirm Focus=hidden HTTP 204: ' + JSON.stringify(last));
            """, step="confirm Focus=hidden HTTP 204 on unselected DocsSync tab")
            time.sleep(1.0)
            h_main_0, h_behind_0 = len(status_reads_for(self.app_dir)), len(status_reads_for(self.worktrees["behind"]))
            hold_sec = max(16.5, (t_behind_0 + 63.0) - time.time())
            time.sleep(hold_sec)
            require(time.time() >= t_behind_0 + 63.0, "hidden window did not exceed 60s unfocused cadence")
            require(len(status_reads_for(self.app_dir)) == h_main_0
                    and len(status_reads_for(self.worktrees["behind"])) == h_behind_0,
                    "hidden DocsSync Chrome tab still polled Sanho")

            # Switch back to DocsSync tab, close the blank tab, enable CDP focus FIRST so
            # restoring visibilityState sends Focus=focused (HTTP 204), and prove polling resumes!
            self.web.cli("tab-select", "0", step="reactivate DocsSync Chrome tab")
            self.web.cli("tab-close", "1", step="close second Chrome tab")
            tab_opened = False
            self.web.js("""
                const cdp = await page.context().newCDPSession(page);
                try {
                  await cdp.send('Emulation.setFocusEmulationEnabled', {enabled: true});
                } finally {
                  await cdp.detach();
                }
                const logBefore = await page.evaluate(() => (window.__init04FocusLog || []).length);
                await page.evaluate(() => {
                  if ('__init04OrigVisDesc' in window) {
                    if (window.__init04OrigVisDesc) Object.defineProperty(document, 'visibilityState', window.__init04OrigVisDesc);
                    else delete document.visibilityState;
                    delete window.__init04OrigVisDesc;
                    document.dispatchEvent(new Event('visibilitychange'));
                  }
                  window.dispatchEvent(new Event('focus'));
                });
                const deadline = Date.now() + 8000;
                while (Date.now() < deadline) {
                  const log = await page.evaluate(() => (window.__init04FocusLog || []).slice(0));
                  if (log.slice(logBefore).some(e => e.focus === 'focused' && e.status === 204)) return true;
                  await page.waitForTimeout(100);
                }
                const last = await page.evaluate(() => window.__init04FocusLog || []);
                throw Error('DocsSync did not confirm Focus=focused HTTP 204: ' + JSON.stringify(last));
            """, step="restore CDP focus and visibility and confirm Focus=focused HTTP 204")
            until(lambda: len(status_reads_for(self.app_dir)) > h_main_0,
                  "DocsSync Chrome tab did not resume polling after becoming visible again", timeout=20)
        finally:
            if tab_opened:
                with contextlib.suppress(Exception):
                    self.web.cli("tab-select", "0", step="recover DocsSync tab")
                    self.web.cli("tab-close", "1", step="recover close second tab")
            with contextlib.suppress(Exception):
                self.web.js("""
                    await page.evaluate(() => {
                      if ('__init04OrigVisDesc' in window) {
                        if (window.__init04OrigVisDesc) Object.defineProperty(document, 'visibilityState', window.__init04OrigVisDesc);
                        else delete document.visibilityState;
                        delete window.__init04OrigVisDesc;
                        document.dispatchEvent(new Event('visibilitychange'));
                      }
                      if (window.__init04OrigFetch) {
                        window.fetch = window.__init04OrigFetch;
                        delete window.__init04OrigFetch;
                      }
                      delete window.__init04FocusLog;
                    });
                    const cdp = await page.context().newCDPSession(page);
                    try {
                      await cdp.send('Emulation.setFocusEmulationEnabled', {enabled: false});
                    } finally {
                      await cdp.detach();
                    }
                    return true;
                """, step="clear visibility/fetch hooks and CDP focus emulation")
            self.navigate(self.web, None, "Settings")

        # v0.2.10: Watch rejected with HTTP 400, 0 background polls over >16s, explicit click shows UTC timestamp
        self.mark("S3 verify sanho-v0.2.10 explicit-only and zero background reads")
        legacy_shim, legacy_rec = self.trace_cli("sanho-v0.2.10")
        self.save_tool("sanho", self.sanho_reg(
            legacy_shim, target_mode="cwd", target_flag="", probe=(),
            workspaces=[self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]],
        ))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        watch_status = self.web.js("""
            return await page.evaluate(async input => {
              const r = await fetch('/gul.v2.Cockpit/Watch', {
                method: 'POST', headers: input.headers, body: JSON.stringify(input.target),
              });
              return r.status;
            }, input);
        """, {"headers": self.web.headers(), "target": {"tool": "sanho", "workspace": self.ws[self.app_dir]}},
            step="check v0.2.10 Watch rejection")
        require(watch_status == 400, f"sanho-v0.2.10 Watch returned HTTP {watch_status}, expected 400")
        self.navigate(self.web, None, "DocsSync", self.ws[self.app_dir])
        time.sleep(16.5)
        legacy_bg = [r for r in self.trace_records(legacy_rec) if not (r["argv"] and r["argv"][0] == "version")]
        require(len(legacy_bg) == 0, f"sanho-v0.2.10 ran {len(legacy_bg)} background reads")
        self.web.js("""
            await page.getByRole('button', {name: '상태 조회', exact: true}).click();
            await page.getByText('Gul 관측 시각 (UTC)').waitFor({timeout: 10000});
            const t = await page.locator('main time').first().getAttribute('datetime');
            if (!t || !t.endsWith('Z')) throw Error('missing UTC timestamp on explicit v0.2.10 read');
            return true;
        """, step="verify v0.2.10 explicit read UTC timestamp")

        # Restore traced sanho-epic004 for S2
        self.sanho_shim, self.sanho_rec = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(
            self.sanho_shim, workspaces=[self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]],
        ))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

        # Save partial S3 facts; degraded backoff flags will be set in S4 after corrupt_registry_unreadable check.
        self.s3_facts = {
            "epic004_ui_watch_observed": True,
            "epic004_age_tick_polled": True,
            "epic004_focused_interval_ge_13_5s": True,
            "epic004_age_only_suppressed": True,
            "epic004_unfocused_skipped_15s": True,
            "epic004_change_emitted_update": True,
            "epic004_hidden_zero_polls": True,
            "epic004_hidden_focus_204": True,
            "epic004_hidden_past_60s_unfocused": True,
            "epic004_hidden_resumed": True,
            "epic004_hidden_trigger": hidden_trigger,
            "epic004_degraded_backoff_verified": False,
            "epic004_degraded_backoff_resumed": False,
            "legacy_watch_status": 400,
            "legacy_background_reads": 0,
            "legacy_explicit_utc_rendered": True,
        }

    def s4_poll_safe_reads(self):
        self.mark("S4 Poll-safe SANHO_HOME byte-for-byte digests & all 4 siblings_status shapes")
        all_ws = [self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]]
        main_ref = self.refs["main"]
        cases = {}

        # Case 1: missing SANHO_HOME stays ENOENT
        missing_home = self.sanho_root / "missing-sanho-home"
        require(not missing_home.exists(), "missing-sanho-home already exists")
        shim_m, _ = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(shim_m, env={**self.sanho_env, "SANHO_HOME": str(missing_home)}, workspaces=all_ws))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        b1 = tree_digest(missing_home)
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": main_ref, "operation": "status"})
        a1 = tree_digest(missing_home)
        require(b1 == a1 and not a1["exists"], "missing SANHO_HOME was created or modified")
        cases["missing_dir"] = {"exists": False, "before_sha256": b1["sha256"], "after_sha256": a1["sha256"], "unchanged": True}

        # Case 2: wrong mode (0755 dir + 0644 file) kept intact
        wide_home = self.sanho_root / "wide-sanho-home"
        wide_home.mkdir(mode=0o755)
        os.chmod(wide_home, 0o755)
        sentinel = wide_home / "sentinel.txt"
        sentinel.write_text("do-not-chmod\n")
        os.chmod(sentinel, 0o644)
        shim_w, _ = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(shim_w, env={**self.sanho_env, "SANHO_HOME": str(wide_home)}, workspaces=all_ws))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        b2 = tree_digest(wide_home)
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": main_ref, "operation": "status"})
        a2 = tree_digest(wide_home)
        require(b2 == a2 and f"{stat.S_IMODE(wide_home.stat().st_mode):04o}" == "0755",
                "wrong-mode SANHO_HOME changed permissions or bytes")
        cases["wrong_mode"] = {"dir_mode": "0755", "before_sha256": b2["sha256"], "after_sha256": a2["sha256"], "unchanged": True}

        # Switch back to main sanho_home for cases 3, 4, 5
        self.sanho_shim, self.sanho_rec = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(self.sanho_shim, workspaces=all_ws))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

        state_path = self.sanho_home / "state.json"
        bak_path = self.sanho_home / "state.json.bak"
        orig_state = state_path.read_bytes()
        orig_bak = bak_path.read_bytes() if bak_path.exists() else None
        try:
            # Case 3: corrupt state.json + intact .bak -> registry_backup
            bak_path.write_bytes(orig_state)
            state_path.write_bytes(b"{corrupt")
            b3 = tree_digest(self.sanho_home)
            res3 = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": main_ref, "operation": "status"})
            a3 = tree_digest(self.sanho_home)
            require(b3 == a3 and res3["body"]["data"]["siblings_status"] == {"known": True, "reason": "registry_backup"},
                    "corrupt registry backup case failed or mutated SANHO_HOME")
            self.navigate(self.web, None, "DocsSync", self.ws[self.app_dir])
            self.web.js("""
                await page.getByRole('button', {name: '상태 조회', exact: true}).click();
                await page.getByText('백업 레지스트리에서 읽었습니다.').first().waitFor({timeout: 10000});
                return true;
            """, step="verify registry_backup UI notice")
            require(tree_digest(self.sanho_home) == b3, "UI status mutated SANHO_HOME during registry_backup")
            cases["corrupt_registry_backup"] = {
                "siblings_status": {"known": True, "reason": "registry_backup"},
                "before_sha256": b3["sha256"], "after_sha256": a3["sha256"], "unchanged": True,
            }

            # Case 4: corrupt state.json + no .bak -> registry_unreadable + Watch backoff check
            bak_path.unlink()
            b4 = tree_digest(self.sanho_home)
            res4 = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": main_ref, "operation": "status"})
            a4 = tree_digest(self.sanho_home)
            require(b4 == a4 and res4["body"]["data"]["siblings_status"] == {"known": False, "reason": "registry_unreadable"},
                    "corrupt registry unreadable case failed or mutated SANHO_HOME")
            self.web.js("""
                await page.getByRole('button', {name: '상태 조회', exact: true}).click();
                await page.getByText('레지스트리를 읽을 수 없습니다.').first().waitFor({timeout: 10000});
                return true;
            """, step="verify registry_unreadable UI notice")
            require(tree_digest(self.sanho_home) == b4, "UI status mutated SANHO_HOME during registry_unreadable")
            cases["corrupt_registry_unreadable"] = {
                "siblings_status": {"known": False, "reason": "registry_unreadable"},
                "before_sha256": b4["sha256"], "after_sha256": a4["sha256"], "unchanged": True,
            }

            # Verify degraded Watch backoff (30s >= 2*15s): zero extra poll at 18s!
            self.mark("S3/S4 verify degraded registry_unreadable Watch backoff (>15s)")
            self.navigate(self.web, None, "Settings")
            bo_shim, bo_rec = self.trace_cli("sanho-epic004")
            self.save_tool("sanho", self.sanho_reg(bo_shim, workspaces=all_ws))
            self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
            self.open_watch("s4-backoff", self.ws[self.app_dir], main_ref, [main_ref])
            try:
                until(lambda: any(f.get("type") == "snapshot" and f.get("worktree_ref") == main_ref
                                  for f in self.watch_frames("s4-backoff")),
                      "degraded Watch did not emit initial snapshot", timeout=22)
                reads_after_init = sum(1 for r in self.trace_records(bo_rec) if len(r["argv"]) >= 3 and r["argv"][2] == "status")
                time.sleep(18.0)
                reads_after_18s = sum(1 for r in self.trace_records(bo_rec) if len(r["argv"]) >= 3 and r["argv"][2] == "status")
                require(reads_after_18s == reads_after_init,
                        f"degraded Watch polled at 15s instead of backing off ({reads_after_init} -> {reads_after_18s})")
                until(lambda: sum(1 for r in self.trace_records(bo_rec) if len(r["argv"]) >= 3 and r["argv"][2] == "status") > reads_after_init,
                      "degraded Watch never resumed after 30s backoff", timeout=20)
                require(tree_digest(self.sanho_home) == b4, "degraded Watch mutated SANHO_HOME")
            finally:
                self.close_watch("s4-backoff")
            self.s3_facts["epic004_degraded_backoff_verified"] = True
            self.s3_facts["epic004_degraded_backoff_resumed"] = True
            self.passed("S3", **self.s3_facts)

            # Case 5: restore valid state.json, hold flock on state.lock -> registry_lock_timeout
            state_path.write_bytes(orig_state)
            if orig_bak is not None:
                bak_path.write_bytes(orig_bak)
            lock_path = self.sanho_home / "state.lock"
            require(lock_path.exists(), "state.lock missing in SANHO_HOME")
            lock_fd = os.open(lock_path, os.O_RDWR)
            try:
                fcntl.flock(lock_fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
                b5 = tree_digest(self.sanho_home)
                res5 = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "worktree_ref": main_ref, "operation": "status"})
                a5 = tree_digest(self.sanho_home)
                require(b5 == a5 and res5["body"]["data"]["siblings_status"] == {"known": False, "reason": "registry_lock_timeout"},
                        "registry_lock_timeout case failed or mutated SANHO_HOME")
                self.navigate(self.web, None, "DocsSync", self.ws[self.app_dir])
                self.web.js("""
                    await page.getByRole('button', {name: '상태 조회', exact: true}).click();
                    await page.getByText('레지스트리 잠금 대기 시간이 초과되었습니다.').first().waitFor({timeout: 18000});
                    return true;
                """, step="verify registry_lock_timeout UI notice")
                require(tree_digest(self.sanho_home) == b5, "UI status mutated SANHO_HOME during lock timeout")
                cases["registry_lock_timeout"] = {
                    "siblings_status": {"known": False, "reason": "registry_lock_timeout"},
                    "before_sha256": b5["sha256"], "after_sha256": a5["sha256"], "unchanged": True,
                }
            finally:
                fcntl.flock(lock_fd, fcntl.LOCK_UN)
                os.close(lock_fd)
        finally:
            state_path.write_bytes(orig_state)
            if orig_bak is not None:
                bak_path.write_bytes(orig_bak)
            elif bak_path.exists():
                bak_path.unlink()

        # Restore healthy traced sanho-epic004
        self.sanho_shim, self.sanho_rec = self.trace_cli("sanho-epic004")
        self.save_tool("sanho", self.sanho_reg(self.sanho_shim, workspaces=all_ws))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        self.passed("S4", cases=cases)

    def s5_usage_view(self):
        self.mark("S5 Usage view (v0.1.1 fail-closed, EPIC-016 period/reset_at/null/cooldown)")
        # 1. gaebokchi-v0.1.1 fails closed as incompatible with zero provider calls
        before_calls = len(self.gb_provider_calls())
        shim_v11, rec_v11 = self.trace_cli("gaebokchi-v0.1.1")
        self.save_tool("gaebokchi", self.gb_reg(shim_v11, pin_kind="exact-version", pin_min="", pin_value="v0.1.1"))
        self.health(self.web, "gaebokchi", None, {"incompatible"})
        v11_ref = self.invoke_remote({"tool": "gaebokchi", "operation": ""}, status=409)
        v11_snap = self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=409)
        require(v11_ref["body"].get("code") == "incompatible" and v11_snap["body"].get("code") == "incompatible"
                and len(self.gb_provider_calls()) == before_calls,
                "gaebokchi-v0.1.1 did not fail closed with 0 provider calls")

        # 2. Register traced gaebokchi-epic016; cold snapshot must be empty with 0 provider calls
        self.set_gaebokchi_scenario("complete_with_null_reset")
        self.gb_synth_file = self.gb_root / "synthetic.json"
        self.gb_synth_exit_file = self.gb_root / "synthetic.exit"
        self.gb_shim, self.gb_rec = self.trace_cli(
            "gaebokchi-epic016", synthetic_file=self.gb_synth_file, synthetic_exit_file=self.gb_synth_exit_file,
        )
        self.save_tool("gaebokchi", self.gb_reg(self.gb_shim))
        self.health(self.web, "gaebokchi", None, {"compatible"})
        cold = self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=200)
        require(cold["body"] == {"state": "empty"} and len(self.gb_provider_calls()) == before_calls,
                "cold Usage snapshot was not empty or ran a provider")
        probe_recs = self.trace_records(self.gb_rec)
        require(len(probe_recs) == 1 and probe_recs[0]["argv"] == ["version", "--json"] and probe_recs[0]["cwd"] == "/",
                "Gaebokchi health probe was not solely version --json from /")

        # 3. Navigate remote Chrome 390x844 to Usage, verify empty prompt & click refresh
        self.navigate(self.web, "remote", "Usage")
        self.check_no_mutation_controls(self.web, "Usage")
        self.web.js("""
            await page.getByText('저장된 사용량이 없습니다. 사용량 새로고침을 눌러 주세요.', {exact: true}).waitFor({timeout: 10000});
            await page.getByRole('button', {name: '사용량 새로고침', exact: true}).click();
            await page.getByText('37%', {exact: true}).waitFor({timeout: 12000});
            await page.getByText('33%', {exact: true}).waitFor({timeout: 10000});
            await page.getByText('22%', {exact: true}).waitFor({timeout: 10000});
            await page.getByText('2026-09-26T08:36:14Z', {exact: true}).waitFor({timeout: 10000});
            await page.getByText('2026-09-26T15:52:30Z', {exact: true}).waitFor({timeout: 10000});
            // Verify noreset row omits 초기화 시각 while codex/grok rows display it
            const items = await page.locator('main ul.checks-records > li').evaluateAll(nodes =>
              nodes.map(n => ({text: n.innerText}))
            );
            const noreset = items.find(i => i.text.includes('noreset'));
            if (!noreset || !noreset.text.includes('weekly') || noreset.text.includes('초기화 시각'))
              throw Error('noreset row did not omit reset_at or lacked period');
            const work = items.find(i => i.text.includes('work <script>'));
            if (!work || !work.text.includes('초기화 시각'))
              throw Error('work codex row missing escaped account or reset_at');
            return true;
        """, step="refresh Usage from remote phone 390x844 and verify period/reset_at/null")
        self.check_no_injected_scripts(self.web)
        self.captures["remote"]["areas"]["Usage"].extend(["37%", "weekly"])

        # Verify wire DTO omitted reset_at key (not null) and escaped <script>
        snap = self.invoke_remote_raw({"tool": "gaebokchi", "operation": "snapshot"})
        require(snap["status"] == 200 and "\\u003cscript\\u003e" in snap["raw"] and "<script>" not in snap["raw"],
                "Usage account display canary not escaped on wire")
        results = snap["body"]["data"]["results"]
        noreset_row = next(r for r in results if r.get("account") == "noreset")
        require("reset_at" not in noreset_row and noreset_row.get("period") == "weekly",
                f"null reset_at was not omitted from wire DTO: {noreset_row}")
        first_observed = snap["body"]["observed_at"]

        # Verify native stdout actually contained private-account-path canary before redaction
        gb_runs = [r for r in self.trace_records(self.gb_rec) if r["argv"] == ["--json"]]
        require(any(self.gb_account_canary.encode() in r["stdout"] for r in gb_runs),
                "native Gaebokchi stdout lacked account path canary")
        self.native_canaries_verified.add("gaebokchi")

        # 4. Second refresh from remote within 5 minutes -> 429 usage_cooldown + X-Gul-Usage-Fetched-At (RFC3339)
        calls_before_cd = len(self.gb_provider_calls())
        cd_raw = self.invoke_remote_raw({"tool": "gaebokchi", "operation": ""})
        first_rfc3339 = re.sub(r"\.\d+Z$", "Z", first_observed)
        require(cd_raw["status"] == 429 and cd_raw["body"].get("code") == "usage_cooldown"
                and cd_raw["fetchedAt"] == first_rfc3339
                and len(self.gb_provider_calls()) == calls_before_cd,
                f"remote 5m cooldown mismatch: status={cd_raw['status']} code={cd_raw['body'].get('code')} hdr={cd_raw['fetchedAt']} want={first_rfc3339}")
        self.web.js("""
            await page.getByRole('button', {name: '사용량 새로고침', exact: true}).click();
            await page.getByText('원격 사용량은 5분에 한 번 조회할 수 있습니다.').first().waitFor({timeout: 10000});
            await page.getByText('마지막 사용량 조회 시각 (UTC)').first().waitFor({timeout: 10000});
            return true;
        """, step="verify cooldown banner in remote Chrome 390x844")
        require(len(self.gb_provider_calls()) == calls_before_cd, "cooldown click ran a provider")

        # 5. Absent period wire-boundary check -> 집계 기간 미보고 & omitted reset_at
        try:
            self.gb_synth_file.write_text(json.dumps({
                "results": [{"target_id": "codex:0", "provider": "codex", "account": "unreported-period",
                             "status": "ok", "used_percent": 12, "cleanup_failed": False}]
            }))
            code, _, _, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
            require(code == 200, f"absent-period local refresh returned {code}")
            self.navigate(self.web, None, "Settings")
            self.navigate(self.web, None, "Usage")
            self.web.js("""
                await page.getByText('집계 기간 미보고', {exact: true}).waitFor({timeout: 10000});
                const txt = await page.locator('main ul.checks-records').innerText();
                if (txt.includes('초기화 시각')) throw Error('absent reset_at still rendered');
                return true;
            """, step="verify absent period renders 집계 기간 미보고")
        finally:
            if self.gb_synth_file.exists():
                self.gb_synth_file.unlink()

        self.passed("S5",
                    legacy_v011_status=409, legacy_v011_code="incompatible", legacy_v011_provider_calls=0,
                    cold_snapshot_empty=True, cold_provider_calls=0,
                    remote_refresh_status=200,
                    period_rendered=True, reset_at_rendered=True,
                    null_reset_at_omitted_wire=True, null_reset_at_omitted_dom=True,
                    absent_period_rendered=True, absent_period_synthetic=True,
                    cooldown_status=429, cooldown_code="usage_cooldown",
                    fetched_at_matches_snapshot=True, cooldown_provider_calls=0)

    def s6_grok_zero(self):
        self.mark("S6 Grok zero D36 (ok + 0% -> not_measured / 측정값 아님)")
        self.set_gaebokchi_scenario("grok_zero")
        code, _, body, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        require(code == 200 and body.get("state") == "ready", f"S6 local refresh failed: {code}")
        rows = {r["provider"]: r for r in body["data"]["results"]}
        grok = rows["grok"]
        require(grok["status"] == "not_measured" and "used_percent" not in grok,
                f"S6 Grok DTO mismatch: {grok}")
        # Confirm native stdout actually had Grok ok + 0%
        exit1 = [r for r in self.trace_records(self.gb_rec) if r["argv"] == ["--json"] and r["exit"] == "1"]
        require(exit1, "S6 missing native exit 1 record")
        native = json.loads(exit1[-1]["stdout"])
        ngrok = next(r for r in native["results"] if r["provider"] == "grok")
        require(ngrok["status"] == "ok" and ngrok["used_percent"] == 0, f"native Grok was not ok/0%: {ngrok}")

        # Verify remote Chrome 390x844 renders 측정값 아님 via snapshot
        self.navigate(self.web, None, "Settings")
        self.navigate(self.web, None, "Usage")
        self.web.js("""
            await page.getByText('측정값 아님', {exact: true}).waitFor({timeout: 10000});
            return true;
        """, step="verify Grok zero renders 측정값 아님")

        self.passed("S6",
                    native_grok_ok_zero=True,
                    wire_status="not_measured",
                    wire_percent_omitted=True,
                    rendered_not_measured=True)

    def s7_interruption_and_deadline(self):
        self.mark("S7 Interruption (130/143) and R2-23 deadline grace vs no-doc retention")
        # 1. SIGINT (130) with parsable partial doc -> grok ok, codex cancelled
        self.set_gaebokchi_scenario("blocked_for_busy")
        env_before = {p.name for p in (self.gb_home / "provider-env").iterdir()}
        out_sig = {}
        def run_sig():
            out_sig["res"] = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""}, timeout=20)
        t_sig = threading.Thread(target=run_sig, daemon=True)
        try:
            t_sig.start()
            self.gb_wait_quota_ready()
            self.gb_wait_grok_finished(env_before)
            pid = self.running_child_pid(self.gb_rec)
            os.kill(pid, signal.SIGINT)
            t_sig.join(timeout=15)
        finally:
            self.gb_release_quota(timeout=1)
            t_sig.join(timeout=5)
        require("res" in out_sig, "SIGINT refresh did not finish")
        code, _, body, _ = out_sig["res"]
        require(code == 200 and body.get("state") == "ready", f"SIGINT response mismatch: {code}")
        rows = {r["provider"]: r for r in body["data"]["results"]}
        require(rows["grok"]["status"] == "ok" and rows["grok"]["used_percent"] == 33
                and rows["codex"]["status"] == "cancelled" and "used_percent" not in rows["codex"],
                f"SIGINT rows mismatch: {rows}")
        gb_json_recs = [r for r in self.trace_records(self.gb_rec) if r["argv"] == ["--json"]]
        require(gb_json_recs and gb_json_recs[-1]["exit"] == "130",
                f"last Gaebokchi call did not exit 130 (got {gb_json_recs[-1]['exit'] if gb_json_recs else None})")

        # 1b. External SIGTERM (143) with parsable partial doc -> grok ok, codex cancelled, rendered in remote Chrome
        self.set_gaebokchi_scenario("blocked_for_busy")
        env_before_term = {p.name for p in (self.gb_home / "provider-env").iterdir()}
        out_term = {}
        def run_term():
            out_term["res"] = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""}, timeout=20)
        t_term = threading.Thread(target=run_term, daemon=True)
        try:
            t_term.start()
            self.gb_wait_quota_ready()
            self.gb_wait_grok_finished(env_before_term)
            pid_term = self.running_child_pid(self.gb_rec)
            os.kill(pid_term, signal.SIGTERM)
            t_term.join(timeout=15)
        finally:
            self.gb_release_quota(timeout=1)
            t_term.join(timeout=5)
        require("res" in out_term, "external SIGTERM refresh did not finish")
        code_t, _, body_t, _ = out_term["res"]
        require(code_t == 200 and body_t.get("state") == "ready", f"external SIGTERM response mismatch: {code_t}")
        rows_t = {r["provider"]: r for r in body_t["data"]["results"]}
        require(rows_t["grok"]["status"] == "ok" and rows_t["grok"]["used_percent"] == 33
                and rows_t["codex"]["status"] == "cancelled" and "used_percent" not in rows_t["codex"],
                f"external SIGTERM rows mismatch: {rows_t}")
        gb_json_recs = [r for r in self.trace_records(self.gb_rec) if r["argv"] == ["--json"]]
        require(gb_json_recs and gb_json_recs[-1]["exit"] == "143",
                f"last external SIGTERM call did not exit 143 (got {gb_json_recs[-1]['exit'] if gb_json_recs else None})")
        self.navigate(self.web, None, "Settings")
        self.navigate(self.web, None, "Usage")
        self.web.js("""
            await page.getByText('취소됨', {exact: true}).waitFor({timeout: 10000});
            await page.getByText('33%', {exact: true}).waitFor({timeout: 10000});
            return true;
        """, step="verify external SIGTERM partial doc renders 취소됨 and 33%")

        # 2. Deadline expiry with SIGTERM grace-drained partial doc (143) -> replaces prior snapshot (R2-23)
        self.save_tool("gaebokchi", self.gb_reg(self.gb_shim, deadline=1500))
        self.health(self.r.local, "gaebokchi", None, {"compatible"})
        self.set_gaebokchi_scenario("complete")
        code_p, _, prev_body, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        require(code_p == 200 and prev_body.get("state") == "ready", "prior snapshot setup failed")
        time.sleep(1.1)  # Ensure RFC3339 second advances cleanly for observed_at comparison
        self.set_gaebokchi_scenario("slow_codex")
        code_g, _, grace_body, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""}, timeout=20)
        require(code_g == 200 and grace_body.get("state") == "timeout", f"grace deadline mismatch: {code_g} {grace_body.get('state')}")
        grows = {r["provider"]: r for r in grace_body["data"]["results"]}
        require(grows["grok"]["status"] == "ok" and grows["codex"]["status"] == "cancelled"
                and grace_body["observed_at"] > prev_body["observed_at"],
                "SIGTERM grace-drained doc did not replace snapshot or advance observed_at")
        gb_json_recs = [r for r in self.trace_records(self.gb_rec) if r["argv"] == ["--json"]]
        require(gb_json_recs and gb_json_recs[-1]["exit"] == "143",
                f"last grace-deadline call did not exit 143 (got {gb_json_recs[-1]['exit'] if gb_json_recs else None})")
        snap_g = self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"})
        require(snap_g["body"]["data"] == grace_body["data"] and snap_g["body"]["observed_at"] == grace_body["observed_at"],
                "remote snapshot did not reflect SIGTERM grace-drained doc")

        # 3. Deadline expiry WITHOUT parsable doc (SIGSTOP -> SIGKILL) -> retains prior snapshot & observed_at (R2-23)
        self.set_gaebokchi_scenario("hang_no_output")
        out_nd = {}
        def run_nd():
            out_nd["res"] = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""}, timeout=25)
        t_nd = threading.Thread(target=run_nd, daemon=True)
        stopped_pid = 0
        try:
            t_nd.start()
            self.gb_wait_quota_ready()
            stopped_pid = self.running_child_pid(self.gb_rec)
            os.kill(stopped_pid, signal.SIGSTOP)
            # Release fake Codex FIFO so provider exits cleanly before Gul SIGKILLs stopped CLI
            self.gb_release_quota(timeout=4)
            t_nd.join(timeout=20)
            stopped_pid = 0
        finally:
            if stopped_pid > 1:
                try:
                    os.kill(stopped_pid, signal.SIGCONT)
                except ProcessLookupError:
                    pass
            self.gb_release_quota(timeout=1)
            t_nd.join(timeout=5)
        require("res" in out_nd, "no-doc deadline refresh did not finish")
        code_n, _, nodoc_body, _ = out_nd["res"]
        require(code_n == 200 and nodoc_body.get("state") == "timeout"
                and nodoc_body["data"] == grace_body["data"]
                and nodoc_body["observed_at"] == grace_body["observed_at"],
                "no-doc deadline did not retain exact prior snapshot and observed_at")
        snap_n = self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"})
        require(snap_n["body"]["data"] == grace_body["data"] and snap_n["body"]["observed_at"] == grace_body["observed_at"],
                "remote snapshot changed after no-doc deadline")

        # 4. Synthetic exit 143 WITHOUT parsable doc -> state=cancelled and retains exact prior snapshot & observed_at
        try:
            self.gb_synth_exit_file.write_text("143\n")
            code_c, _, body_c, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        finally:
            if self.gb_synth_exit_file.exists():
                self.gb_synth_exit_file.unlink()
        require(code_c == 200 and body_c.get("state") == "cancelled"
                and body_c["data"] == grace_body["data"]
                and body_c["observed_at"] == grace_body["observed_at"],
                f"no-doc exit 143 did not retain prior snapshot: {code_c} {body_c.get('state')}")
        snap_c = self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"})
        require(snap_c["body"]["data"] == grace_body["data"] and snap_c["body"]["observed_at"] == grace_body["observed_at"],
                "remote snapshot changed after no-doc exit 143")

        # Restore normal 60s deadline and clean complete fixture
        self.save_tool("gaebokchi", self.gb_reg(self.gb_shim, deadline=60000))
        self.health(self.r.local, "gaebokchi", None, {"compatible"})
        self.set_gaebokchi_scenario("complete_with_null_reset")
        code_ok, _, _, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        require(code_ok == 200, "post-S7 restore refresh failed")

        self.passed("S7",
                    sigint_exit=130, sigint_grok_ok=True, sigint_codex_cancelled=True,
                    sigterm_exit=143, sigterm_grok_ok=True, sigterm_codex_cancelled=True, sigterm_ui_rendered=True,
                    sigterm_grace_exit=143, sigterm_grace_state="timeout",
                    sigterm_grace_observed_at_advanced=True,
                    sigterm_grace_grok_ok=True, sigterm_grace_codex_cancelled=True,
                    nodoc_deadline_state="timeout",
                    nodoc_prior_snapshot_retained=True,
                    nodoc_prior_observed_at_retained=True,
                    nodoc_sigterm_exit=143, nodoc_sigterm_state="cancelled",
                    nodoc_sigterm_synthetic=True,
                    nodoc_sigterm_prior_retained=True,
                    nodoc_sigterm_prior_observed_at_retained=True)

    def surfaces_desktop_and_1440(self):
        self.mark("Surface tour: Candidate.app AX / WKWebView fallback & Chrome 158 1440x900")
        # Authorize all attached workspaces during the fresh desktop tour so DocsSync's
        # default first workspace (ordered by random workspace_id) always permits ListWorktrees.
        all_ws = [self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]]
        self.save_tool("sanho", self.sanho_reg(self.sanho_shim, workspaces=list(self.ws.values())))
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        try:
            # 1. Packaged Gul Candidate.app desktop surface
            native = self.r.start([self.r.app, *self.r.flags], sandbox="gul")
            capture = self.captures["desktop"]
            captured = {}

            def tour(ui):
                ui.login(init01.PASSWORD)
                for area, extra in (("Settings", "도구 등록 및 상태"), ("DocsSync", "상태 조회"), ("Usage", "사용량 새로고침")):
                    name, heading = AREAS[area]
                    ui.press(name)
                    until(lambda: ui.match(heading) and ui.match(extra), f"desktop {area} did not render", timeout=12)
                    captured[area] = [heading, extra]

            try:
                tour(AX(native.pid))
            except ValueError as exc:
                print(f"INIT-04: native AX failed: {exc}", flush=True)
                time.sleep(1.5)
                require(native.poll() is None, "packaged native Candidate.app exited")
                self.r.processes.stop(native)
                native = None
                probe = WKProbe(self.r)
                try:
                    capture.update(kind="gul_test_probe WKWebView", probe_sha256=probe.digest,
                                   candidate_ax="unverified", candidate_native_started=True)
                    tour(probe)
                finally:
                    probe.close()
            finally:
                if native is not None:
                    self.r.processes.stop(native)
            capture["areas"] = captured

            # 2. Headed Chrome 158 desktop browser (1440x900)
            desk_chrome = self.r.open_chrome(1440, 900, "desktop")
            try:
                self.navigate(desk_chrome, "desktop_browser", "Settings")
                self.navigate(desk_chrome, "desktop_browser", "DocsSync", self.ws[self.app_dir])
                desk_chrome.js("""
                    await page.getByRole('button', {name: '상태 조회', exact: true}).click();
                    await page.getByText('Gul 관측 시각 (UTC)').waitFor({timeout: 10000});
                    return true;
                """, step="desktop 1440x900 DocsSync status")
                self.captures["desktop_browser"]["areas"]["DocsSync"].append("상태 조회")
                self.navigate(desk_chrome, "desktop_browser", "Usage")
                desk_chrome.js("""
                    await page.getByText('37%', {exact: true}).waitFor({timeout: 10000});
                    return true;
                """, step="desktop 1440x900 Usage snapshot")
                self.captures["desktop_browser"]["areas"]["Usage"].append("37%")
            finally:
                self.r.browsers.remove(desk_chrome)
                desk_chrome.close()
        finally:
            self.save_tool("sanho", self.sanho_reg(self.sanho_shim, workspaces=all_ws))
            self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

    def absence_busy_d50(self):
        self.mark("§5.4 Subdirectory/unmanaged empty, Usage busy, R2-25 mutual isolation, D50")
        all_ws = [self.ws[self.app_dir], self.ws[self.sub_dir], self.ws[self.unmanaged_dir]]

        # 1. Subdirectory & unmanaged -> not_in_workspace empty state
        sub_res = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.sub_dir], "operation": "status"})
        require(sub_res["body"] == {"state": "empty"}, f"app/sub expected empty, got {sub_res['body']}")
        unm_inv = self.inventory(self.ws[self.unmanaged_dir])
        unm_res = self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.unmanaged_dir],
                                      "worktree_ref": unm_inv["current_worktree_ref"], "operation": "status"})
        require(unm_res["body"] == {"state": "empty"}, f"unmanaged expected empty, got {unm_res['body']}")
        self.navigate(self.web, None, "DocsSync", self.ws[self.unmanaged_dir])
        self.web.js("""
            await page.getByRole('button', {name: '상태 조회', exact: true}).click();
            await page.getByText('Sanho가 관리하는 워크트리가 아니거나 Git 루트의 하위 디렉터리입니다.', {exact: true}).waitFor({timeout: 10000});
            return true;
        """, step="verify not_in_workspace UI empty banner")

        # 2. Running usage query -> busy (429 busy, max in-flight 1)
        self.set_gaebokchi_scenario("blocked_for_busy")
        calls_before_busy = len(self.gb_provider_calls())
        out_busy = {}
        def run_busy():
            out_busy["res"] = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""}, timeout=20)
        t_busy = threading.Thread(target=run_busy, daemon=True)
        try:
            t_busy.start()
            self.gb_wait_quota_ready()
            until(lambda: len(self.gb_provider_calls()) >= calls_before_busy + 2, "busy providers did not start", timeout=8)
            busy_reply = self.invoke_remote({"tool": "gaebokchi", "operation": ""}, status=429)
            require(busy_reply["body"].get("code") == "busy", f"expected busy code, got {busy_reply['body']}")
            require(len(self.gb_provider_calls()) == calls_before_busy + 2, "concurrent busy call started a second provider")
            self.navigate(self.web, None, "Usage")
            self.web.js("""
                await page.getByRole('button', {name: '사용량 새로고침', exact: true}).click();
                await page.getByText('다른 사용량 조회가 진행 중입니다.', {exact: true}).waitFor({timeout: 10000});
                return true;
            """, step="verify busy banner in remote Chrome 390x844")
        finally:
            self.gb_release_quota(timeout=4)
            t_busy.join(timeout=15)
        require("res" in out_busy and out_busy["res"][0] == 200, "blocked Usage refresh did not complete after release")
        self.set_gaebokchi_scenario("complete_with_null_reset")

        # 3. R2-25: disable & remove binary for Sanho -> Usage keeps working; disable & remove binary for Gaebokchi -> Docs sync keeps working
        s_reg = self.sanho_reg(self.sanho_shim, workspaces=all_ws)
        g_reg = self.gb_reg(self.gb_shim)

        # Sanho disabled
        self.save_tool("sanho", {**s_reg, "enabled": False})
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir], "operation": "status"}, status=403)
        self.health(self.web, "gaebokchi", None, {"compatible"})
        self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=200)
        c, _, _, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        require(c == 200, "Usage failed when Sanho disabled")
        self.save_tool("sanho", s_reg)
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

        # Sanho binary removed
        s_hold = self.sanho_shim.with_suffix(".held")
        try:
            self.sanho_shim.rename(s_hold)
            self.health(self.web, "sanho", self.ws[self.app_dir], {"absent", "unavailable"})
            self.health(self.web, "gaebokchi", None, {"compatible"})
            self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=200)
            c, _, _, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
            require(c == 200, "Usage failed when Sanho binary removed")
        finally:
            if s_hold.exists():
                s_hold.rename(self.sanho_shim)
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})

        # Gaebokchi disabled
        self.save_tool("gaebokchi", {**g_reg, "enabled": False})
        self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=403)
        self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
        inv_ok = self.inventory(self.ws[self.app_dir])
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir],
                            "worktree_ref": inv_ok["current_worktree_ref"], "operation": "status"}, status=200)
        self.save_tool("gaebokchi", g_reg)
        self.health(self.web, "gaebokchi", None, {"compatible"})

        # Gaebokchi binary removed
        g_hold = self.gb_shim.with_suffix(".held")
        try:
            self.gb_shim.rename(g_hold)
            self.health(self.web, "gaebokchi", None, {"absent", "unavailable"})
            self.health(self.web, "sanho", self.ws[self.app_dir], {"compatible"})
            inv_ok = self.inventory(self.ws[self.app_dir])
            self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir],
                                "worktree_ref": inv_ok["current_worktree_ref"], "operation": "status"}, status=200)
        finally:
            if g_hold.exists():
                g_hold.rename(self.gb_shim)
        self.health(self.web, "gaebokchi", None, {"compatible"})

        # 4. D50: dolgorae_enabled=false and Dolgorae absent -> Docs sync + Usage continue normally
        before_stats = self.r.fixture_control(self.r.dolgorae, "stats")
        cur_s = self.r.local.rpc(SETTINGS, "Get")
        self.r.local.rpc(SETTINGS, "Update", {"expectedRevision": cur_s["revision"], "dolgoraeEnabled": False})
        require(read_json(self.r.data / "config.json")["dolgorae_enabled"] is False, "dolgorae_enabled CAS failed")
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir],
                            "worktree_ref": self.refs["main"], "operation": "status"}, status=200)
        self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=200)
        c_d, _, _, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        require(c_d == 200 and self.r.fixture_control(self.r.dolgorae, "stats") == before_stats,
                "D50 disabled Dolgorae failed or received calls")

        cur_s = self.r.local.rpc(SETTINGS, "Get")
        self.r.local.rpc(SETTINGS, "Update", {"expectedRevision": cur_s["revision"], "dolgoraeEnabled": True})
        self.r.processes.stop(self.r.dolgorae)
        require(not (self.r.root / "dolgorae.sock").exists(), "Dolgorae socket remained after stop")
        self.invoke_remote({"tool": "sanho", "workspace": self.ws[self.app_dir],
                            "worktree_ref": self.refs["main"], "operation": "status"}, status=200)
        self.invoke_remote({"tool": "gaebokchi", "operation": "snapshot"}, status=200)
        c_a, _, _, _ = self.invoke_local_raw({"tool": "gaebokchi", "operation": ""})
        require(c_a == 200 and not (self.r.root / "dolgorae.sock").exists()
                and not any(re.search(r"/dolgorae\s+serve(?:\s|$)", row[-1]) for row in self.r.processes.owned()),
                "D50 absent Dolgorae failed or auto-started")

        self.passed("absence-busy-d50",
                    sanho_removed_usage_ok=True, sanho_disabled_usage_ok=True,
                    gaebokchi_removed_docs_ok=True, gaebokchi_disabled_docs_ok=True,
                    subdirectory_not_in_workspace=True, unmanaged_not_in_workspace=True,
                    usage_busy_status=429, usage_busy_code="busy", usage_max_in_flight=1,
                    dolgorae_disabled_docs_ok=True, dolgorae_disabled_usage_ok=True,
                    dolgorae_absent_docs_ok=True, dolgorae_absent_usage_ok=True,
                    dolgorae_auto_starts=0)

    def audit_security_privacy(self):
        self.mark("§5.3 Audit all Sanho/Gaebokchi/Git traces for security & privacy")
        # 1. Audit all Sanho traces
        allowed_sub = {"version", "status", "log", "preview", "sync"}
        sanho_refresh = 0
        sanho_mutating = 0
        for name, rec_dir in self.sanho_traces:
            for r in self.trace_records(rec_dir):
                argv = r["argv"]
                if "--refresh" in argv:
                    sanho_refresh += 1
                cmd_tokens = argv[2:] if len(argv) >= 2 and argv[0] == "-C" else argv
                if not cmd_tokens or cmd_tokens[0] not in allowed_sub:
                    sanho_mutating += 1
                if cmd_tokens and cmd_tokens[0] == "sync" and "--inspect" not in cmd_tokens:
                    sanho_mutating += 1
        require(sanho_refresh == 0 and sanho_mutating == 0,
                f"Sanho audit found refresh={sanho_refresh}, mutating={sanho_mutating}")

        # 2. Audit Git child shim calls & index immutability
        lines = [line for line in self.git_calls.read_text().splitlines() if line.strip()]
        require(len(lines) > 0, "no Sanho Git child invocations recorded")
        for line in lines:
            fields = line.split("\t")
            require(len(fields) >= 3 and fields[0] == "0" and os.path.isabs(fields[1]),
                    "Sanho Git child lacked GIT_OPTIONAL_LOCKS=0 or absolute cwd")
        for name, (idx_path, ino, mtime_ns, raw) in self.indexes.items():
            st = idx_path.stat()
            require(st.st_ino == ino and st.st_mtime_ns == mtime_ns and idx_path.read_bytes() == raw,
                    f"Git index {name} changed during observation")

        # 3. Audit Gaebokchi & fake provider environments (strict declared env, zero ambient canaries)
        allowed_gb_keys = set(self.gb_env) | {"PWD", "SHLVL", "_"}
        for _, rec_dir in self.gb_traces:
            for r in self.trace_records(rec_dir):
                require(r["cwd"] == "/" and r["argv"] in (["version", "--json"], ["--json"]),
                        f"Gaebokchi left neutral / or argv allowlist: {r['cwd']} {r['argv']}")
                for k, v in r["env"].items():
                    require(k not in AMBIENT_KEYS and AMBIENT_CANARY not in v,
                            f"ambient secret reached Gaebokchi env: {k}")
                    require(k in allowed_gb_keys, f"undeclared env key reached Gaebokchi: {k}")
        env_files = list((self.gb_home / "provider-env").iterdir())
        require(len(env_files) > 0, "no fake provider env records captured")
        for p in env_files:
            provider = p.name.split(".", 1)[0]
            allowed_p = set(self.gb_env) | {"PWD", "SHLVL", "_"} | ({"CODEX_HOME"} if provider == "codex" else {"GROK_HOME"})
            for line in p.read_text().splitlines():
                if "=" not in line:
                    continue
                k, v = line.split("=", 1)
                require(k not in AMBIENT_KEYS and AMBIENT_CANARY not in v,
                        f"ambient secret reached fake provider {provider}: {k}")
                require(k in allowed_p, f"undeclared env key reached fake provider {provider}: {k}")

        require(self.native_canaries_verified == {"sanho", "gaebokchi"} and self.privacy_samples > 0,
                "native privacy canaries or remote privacy samples incomplete")

        self.passed("security-privacy",
                    sanho_refresh_flags=0, sanho_mutating_calls=0, mutation_controls=0,
                    git_optional_locks_zero=True, git_indexes_unchanged=True,
                    gaebokchi_env_strict=True, ambient_canaries_stripped=True,
                    native_privacy_canaries_present=True, remote_privacy_samples=self.privacy_samples,
                    untrusted_escaped_wire=True, untrusted_inert_dom=True,
                    health_probe_only_version_json=True, read_only_source_check="TestToolReadOnly")

    def run(self):
        self.mark("seed isolated Sanho repositories and fake Gaebokchi providers")
        self.seed_sanho()
        self.seed_gaebokchi()
        self.mark("launch packaged Candidate.app serve and remote Chrome 390x844")
        self.r.start_host()
        for path, rel in ((self.app_dir, "app"), (self.sub_dir, "app/sub"),
                          (self.unmanaged_dir, "unmanaged"), (self.never_fetched_dir, "never-fetched")):
            self.ws[path] = init01.register(self.r.local, rel)
        self.verify_direct_registrations()
        self.web = self.r.open_chrome(390, 844, "remote")
        self.navigate(self.web, "remote", "Settings")
        self.s1_sanho_handshake()
        self.s3_sanho_polling()
        self.s2_docs_sync_view()
        self.s4_poll_safe_reads()
        self.s5_usage_view()
        self.s6_grok_zero()
        self.s7_interruption_and_deadline()
        self.surfaces_desktop_and_1440()
        self.absence_busy_d50()
        self.audit_security_privacy()
