"""INIT-03 scenario drivers and comparisons against the producer contracts."""

import copy
import http.client
import json
from pathlib import Path
import re
import shlex
import shutil
import signal
import sys
import threading
import time
import urllib.error
import urllib.request
import uuid

from evidence import K3, digest, encode, redacted, require
from init03_runner import AX, WKProbe, HERE, SETTINGS, WORKSPACES, init01, read_json, until

AREAS = {"Settings": ("설정", "설정"), "Workspaces": ("파일 · Diff", "워크스페이스 파일 & Diff"),
         "Workflows": ("워크플로", "워크플로"), "Checks": ("점검", "점검")}
OBSERVE = "--contract-generation 2 observe"
PANEL = K3["podway-panel"][2]
LEGACY = K3["podway-v0.2.19"][2]
ITEM = "INIT-03 local-only recorded item"
MARKUP = "<b>INIT-03 excerpt</b>"
CANARY = "/Users/init03-canary/private.go"


def procedure(large):
    def action(title):
        return {"type": "action", "title": title, "intent": "Record the acceptance observation.",
                "items": [{"id": "note", "type": "text", "prompt": "Record the observation.", "required": True}]}

    def decision(options):
        return {"type": "decision", "title": "Confirm observation", "objective": "Verify the expected observation.",
                "prompt": "Select the recorded observation.", "options": options, "reason": {"required": True}}

    ids = ["decision-" + f"{i:03d}-" + "qualification-" * 3 + "retained" for i in range(130)] if large else []
    options = ["choice-" + "qualification-" * 3 + f"{n}-retained" for n in range(8)]
    defs = {"record": action("Record evidence"),
            "review": decision([{"id": "accept", "label": "Accept"}, {"id": "revise", "label": "Revise"}]),
            "assess": {**decision([{"id": "achieved", "label": "Achieved"},
                                   {"id": "not-achieved", "label": "Not achieved"},
                                   {"id": "superseded", "label": "Superseded"}]),
                       "assessment": {"target": "session_goal", "outcomes": {
                           "achieved": "achieved", "not-achieved": "not_achieved", "superseded": "superseded"}}}}
    nodes = [{"id": "first", "use": "record", "next": "second"},
             {"id": "second", "use": "record", "next": "review"},
             {"id": "review", "use": "review", "routes": {
                 "accept": {"effect": "advance", "to": ids[0] if ids else "plan"},
                 "revise": {"effect": "rework", "to": "first"}}}]
    if ids:
        defs["advanced-qualification-decision-with-eight-retained-outcomes"] = decision(
            [{"id": option, "label": f"Choice {n}"} for n, option in enumerate(options)])
        for current, following in zip(ids, ids[1:] + ["plan"]):
            nodes.append({"id": current, "use": "advanced-qualification-decision-with-eight-retained-outcomes",
                          "routes": {option: {"effect": "advance", "to": following} for option in options}})
    nodes.extend([{"id": "plan", "use": "record", "next": "assess"},
                  {"id": "assess", "use": "assess", "routes": {
                      choice: {"effect": "advance", "to": "finish"}
                      for choice in ("achieved", "not-achieved", "superseded")}},
                  {"id": "finish", "use": "record", "terminal": True}])
    return {"schema": "podway.procedure/v3", "id": "init03-fixture", "version": "1",
            "name": "INIT-03 fixture", "purpose": "Verify the retained Workflows read contract.",
            "goal_tracking": True, "node_definitions": defs, "manual_rework": {"allowed_targets": ["first"]},
            "graph": {"entry": "first", "nodes": nodes},
            "execution_group": {"anchor": "plan", "success_return": "assess", "plan_inputs": ["note"],
                                "result_items": [{"id": "result", "type": "text", "prompt": "Record the result.",
                                                  "required": True}], "replan_decisions": []}}


def projected_values_match(projected, native):
    if isinstance(projected, dict):
        return isinstance(native, dict) and all(
            key in native and projected_values_match(value, native[key]) for key, value in projected.items())
    if isinstance(projected, list):
        return isinstance(native, list) and len(projected) == len(native) and all(
            projected_values_match(a, b) for a, b in zip(projected, native))
    return projected == native


class Campaign:
    def __init__(self, runtime):
        self.r = runtime
        self.results = {}
        self.captures = {
            "desktop": {"kind": "Candidate.app AX", "areas": {}},
            "remote": {"kind": "Chrome 158 remote", "areas": {}, "viewport": [390, 844], "desktop_authority": False},
        }
        self.ws = {}
        self.git_root = runtime.root / "ws"
        self.active = self.git_root / "Active"
        self.idle = self.git_root / "Idle"
        self.foreign = self.git_root / "Foreign"
        self.busy_repo = self.git_root / "Busy"
        self.empty = self.git_root / "Unconfigured"
        self.step = "fixture preparation"
        self.privacy_samples = 0
        self.trace_serial = 0

    def mark(self, step):
        self.step = step
        print(f"INIT-03: {step}", flush=True)

    def passed(self, case, **details):
        self.results[case] = {"status": "passed", **details}

    def git(self, path, *argv, stdin=None):
        return self.r.command(["/usr/bin/git", "-C", path, *argv], stdin=stdin).strip()

    def repository(self, path, *flags):
        path.mkdir(mode=0o700)
        self.git(path, "init", "-q", "--initial-branch=main", *flags)
        tree = self.git(path, "mktree", stdin=b"")
        commit = self.git(path, "-c", "user.name=INIT-03 fixture", "-c", "user.email=fixture@gul.invalid",
                          "commit-tree", tree, "-m", "INIT-03 fixture")
        self.git(path, "update-ref", "HEAD", commit)
        return path

    def pod_doc(self, path, *args, binary="podway-panel", expected=0):
        cli = [self.r.registration_bins[binary], "--contract-generation", "2", *args, "--json"]
        if args[0] != "procedure":
            cli += ["--worktree", path]
        doc = json.loads(self.r.command(cli, cwd=path, expected=expected))
        self.r.remember(doc)
        return doc

    def pod(self, path, *args, binary="podway-panel"):
        return self.pod_doc(path, *args, binary=binary)["result"]

    def mutate(self, path, *args, binary="podway-panel"):
        return self.pod(path, *args, "--idempotency-key", str(uuid.uuid4()), binary=binary)

    def seed_session(self, path, base, title, binary="podway-panel"):
        return self.mutate(path, "start", "--procedure", "procedure.json", "--expect-procedure-digest", base,
                           "--task", title, binary=binary)

    def archive(self, path, binary="podway-panel"):
        self.mutate(path, "begin", "--goal", "Retain fixture", "--criterion", "read=Verify archive", binary=binary)
        for argv in (("cancel", "--reason", "Retain fixture session"),
                     ("disposition", "not-required", "--reason", "Isolated acceptance fixture"), ("archive",)):
            self.mutate(path, *argv, binary=binary)

    def seed(self):
        bare = self.repository(self.git_root / "linked.git", "--bare")
        for path in (self.active, self.idle, self.foreign):
            self.git(bare, "worktree", "add", "-q", "-b", path.name.lower(), path)
        self.repository(self.busy_repo)
        self.repository(self.empty)
        for path in (self.active, self.idle, self.busy_repo):
            self.mutate(path, "init")
        self.mutate(self.foreign, "init", binary="podway-v0.2.19")
        lightweight = encode(procedure(False))
        for path in (self.active, self.foreign, self.busy_repo):
            (path / "procedure.json").write_bytes(lightweight)
        preview = self.pod(self.active, "procedure", "preview", "procedure.json")["digest"]
        for index in range(33):
            self.seed_session(self.active, preview, f"INIT-03 retained {index:02d}")
            self.archive(self.active)
        foreign = self.pod(self.foreign, "procedure", "preview", "procedure.json", binary="podway-v0.2.19")["digest"]
        self.seed_session(self.foreign, foreign, "INIT-03 foreign writer", binary="podway-v0.2.19")
        self.archive(self.foreign, binary="podway-v0.2.19")
        (self.active / "procedure.json").write_bytes(encode(procedure(True)))
        self.base = self.pod(self.active, "procedure", "preview", "procedure.json")["digest"]
        self.seed_session(self.active, self.base, "INIT-03 live cursor")
        self.mutate(self.active, "begin", "--goal", "Verify Workflows", "--criterion", "read=Observe the retained record")
        self.original = self.pod(self.active, "observe")
        self.session = self.original["cursor"]["session"]
        self.configure_gaori(self.active, {"gate": (["/usr/bin/true"], "generic")})

    def register(self, tool, name=None, *, digest_pin=PANEL, binary=None, workspace=None, deadline=None):
        if tool == "haeryong":
            info = self.r.library_info
            registration = {"toolId": tool, "enabled": True, "remote": True,
                            "locator": {"kind": "root", "path": info["root"], "profile": info["profile"]},
                            "pin": {"kind": "digest", "value": info["pin"]}}
        else:
            if not binary:
                binary = self.r.registration_bins[name]
            flag = "--worktree" if tool == "podway" else "--repo"
            cli = {"targetMode": "flag", "targetFlag": flag, "environment": self.r.env}
            if tool == "podway":
                cli["handshakeArgv"] = ["version", "--json", "--identity"]
            if deadline:
                cli["deadlineMillis"] = deadline
            registration = {"toolId": tool, "enabled": True, "remote": True,
                            "locator": {"kind": "binary", "path": str(binary)}, "cli": cli,
                            "pin": {"kind": "digest", "value": digest_pin} if tool == "podway" else
                            {"kind": "schema-range", "min": "1", "max": "3"}}
        if workspace:
            registration["workspaceIds"] = [workspace]
        current = self.r.local.rpc(SETTINGS, "ListTools", {"toolId": tool})
        return self.r.local.rpc(SETTINGS, "SaveTool", {"expectedRevision": current["revision"],
                                                      "registration": registration})

    def health(self, client, tool, workspace, want):
        def observe():
            row = init01.row(client, tool, workspace)
            return row if row["health"] in want else None
        return until(observe, f"{tool} health did not reach {want}", timeout=9)

    def inventory(self, tool, workspace):
        result = self.web.post("/gul.v2.Cockpit/ListWorktrees", {"tool": tool, "workspace": workspace})
        require(result["status"] == 200, "worktree inventory refused")
        self.remote_clean(result["body"])
        return result["body"]

    def invoke(self, tool, operation, *, workspace=None, ref=None, cli=None, status=200):
        workspace = workspace or self.ws[self.active]
        fields = {"workspace": workspace, "tool": tool, "operation": operation}
        if ref:
            fields["worktree_ref"] = ref
        if cli is not None:
            fields["cli"] = cli
        # Invoke shares the browser session's mutation budget with ordinary RPCs.
        delay = self.web.next_mutation - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        deadline = time.monotonic() + 8
        while True:
            reply = self.web.post("/gul.v2.Cockpit/Invoke", fields)
            self.web.next_mutation = time.monotonic() + 0.55
            code = (reply.get("body") or {}).get("code")
            if (status != 200 or reply["status"] != 429
                    or code not in {"busy", "WORKSPACE_BUSY", "resource_exhausted"}
                    or self.web.next_mutation >= deadline):
                break
            time.sleep(0.55)
            if time.monotonic() >= deadline:
                break
        require(reply["status"] == status,
                f"{tool} {operation} returned HTTP {reply['status']} (code {code!r}), expected {status}")
        self.remote_clean(reply["body"])
        self.r.remember(reply["body"])
        return reply["body"]

    def remote_clean(self, value):
        raw = json.dumps(value, ensure_ascii=False)
        redacted(raw, (str(self.r.root), CANARY, "init03-canary", ITEM))
        require(not re.search(r'"(?:root|file|stack_top|mutation_templates|allowed_actions|recovery_recipe)"\s*:', raw),
                "remote projection includes a host-only field")
        self.privacy_samples += 1

    def navigate(self, area, workspace=None, *, expect_worktrees=False):
        name, heading = AREAS.get(area, ("라이브러리", "라이브러리"))
        result = self.web.js("""
            const deadline = Date.now() + 15000;
            const step = async (message, action) => {
              try { return await action(Math.max(1, deadline - Date.now())); }
              catch { throw Error(message); }
            };
            const link = page.getByRole('link',{name:input.name,exact:true}).filter({visible:true});
            if (!await link.count())
              await step('cockpit menu did not open', timeout => page.getByRole('button',{name:'콕핏 메뉴',exact:true}).click({timeout}));
            await step('navigation link did not open', timeout => link.first().click({timeout}));
            const heading = page.getByRole('heading',{name:input.heading,exact:true}).first();
            await step('page heading did not appear', timeout => heading.waitFor({timeout}));
            if (input.workspace) {
              const target = page.locator('main label:has-text("워크스페이스") select, section label:has-text("워크스페이스") select').first();
              const option = target.locator('option[value="' + input.workspace + '"]');
              await step('workspace select did not appear', timeout => target.waitFor({timeout}));
              await step('requested workspace option did not attach', timeout => option.waitFor({state:'attached',timeout}));
              const current = await step('workspace select value could not be read', timeout => target.inputValue({timeout}));
              if (current !== input.workspace)
                await step('workspace option could not be selected', timeout => target.selectOption(input.workspace,{timeout}));
            }
            if (input.expectWorktrees) {
              const worktrees = page.locator('.workflows-worktrees');
              const retry = page.getByRole('button',{name:'다시 읽기',exact:true}).filter({visible:true}).first();
              await step('Workflows worktree list or retry button did not appear',
                         timeout => worktrees.or(retry).first().waitFor({timeout}));
              if (!await worktrees.isVisible() && await retry.isVisible())
                await step('Workflows retry button could not be clicked', timeout => retry.click({timeout}));
              await step('Workflows worktree list did not appear', timeout => worktrees.waitFor({timeout}));
            }
            return await step('page heading could not be read', timeout => heading.innerText({timeout}));
        """, {"name": name, "heading": heading, "workspace": workspace, "expectWorktrees": expect_worktrees}, step=f"open {area}")
        if area in AREAS:
            self.captures["remote"]["areas"][area] = [result]

    def ui(self, code, args=None, *, step):
        return self.web.js(code, args, step=step)

    def observe_text(self, text):
        return self.ui("""
            await page.getByText(input,{exact:true}).first().waitFor();
            return input;
        """, text, step="verify rendered observation")

    def controls(self, tool):
        labels = self.ui("""
            return (await page.locator('main button, main [role=button], main a').allTextContents())
                .map(label=>label.trim()).filter(Boolean);
        """, step=f"{tool} read-only controls")
        require(not any(re.search(r"^(?:complete|advance|decide|retry node|cancel|start|run check|"
                                  r"시작|실행 시작|실행 취소|전이|완료|결정|재작업|강제|재실행)(?:\s|$)",
                                  label, re.IGNORECASE) for label in labels), "remote mutation control was rendered")
        return len(labels)

    def stub(self, name, document):
        path = self.r.root / "bin" / name
        path.write_text("#!/bin/sh\n[ \"$1\" = version ] || exit 97\nprintf '%s\\n' " +
                        shlex.quote(json.dumps(document, separators=(",", ":"))) + "\n")
        path.chmod(0o500)
        return path

    def trace(self, name, binary=None, gate=None):
        """Verify the delegated executable each time and retain argv only in scratch."""
        real = binary or self.r.registration_bins[name]
        hexdigest = K3[name][0] if binary is None else digest(real.read_bytes())[7:]
        self.trace_serial += 1
        shim = self.r.root / "bin" / f"{name}-trace-{self.trace_serial}"
        log = shim.with_suffix(".jsonl")
        python = Path(sys.executable).resolve()
        shim.write_text(f"""#!{python}
import hashlib, json, os, pathlib, sys, time
real = {str(real)!r}
with open(real, "rb") as source:
    if hashlib.file_digest(source, "sha256").hexdigest() != {hexdigest!r}:
        sys.exit(96)
argv = sys.argv[1:]
record = json.dumps({{"pid": os.getpid(), "argv": argv}}, separators=(",", ":")) + "\\n"
with open({str(log)!r}, "ab", buffering=0) as stream:
    stream.write(record.encode())
if {str(gate) if gate else ''!r} and argv[:2] == ["runs", "list"]:
    gate = pathlib.Path({str(gate) if gate else ''!r})
    (gate / str(os.getpid())).touch()
    deadline = time.monotonic() + 24
    while not (gate / "release").exists() and time.monotonic() < deadline:
        time.sleep(0.02)
    if not (gate / "release").exists():
        sys.exit(98)
os.execv(real, [real, *argv])
""")
        shim.chmod(0o500)
        return shim, log

    @staticmethod
    def calls(log):
        return [json.loads(line)["argv"] for line in log.read_text().splitlines()] if log.exists() else []

    def watch(self, key, tool, workspace, ref=None, refs=None):
        self.ui(r"""
            await page.evaluate(async input => {
              const watches = window.init03Watch ??= {};
              const controller = new AbortController();
              const state = watches[input.key] = {controller, frames: [], transport: 'open'};
              const r = await fetch('/gul.v2.Cockpit/Watch', {method:'POST', headers:input.headers,
                signal:controller.signal, body:JSON.stringify(input.target)});
              if (!r.ok || !r.headers.get('content-type')?.startsWith('application/x-ndjson'))
                throw Error('Watch not admitted (HTTP ' + r.status + ')');
              const reader = r.body.pipeThrough(new TextDecoderStream()).getReader();
              (async () => {
                let carry = '';
                for (;;) {
                  const {done,value} = await reader.read();
                  if (done) {
                    state.transport = carry.trim() ? 'incomplete_frame' : 'eof';
                    break;
                  }
                  carry += value;
                  for (let n; (n=carry.indexOf('\n')) >= 0;) {
                    const row=carry.slice(0,n); carry=carry.slice(n+1);
                    if (row) state.frames.push(JSON.parse(row));
                  }
                }
              })().catch(() => { state.transport = controller.signal.aborted ? 'aborted' : 'read_error'; });
            },input);
            await page.waitForFunction(key => window.init03Watch[key].frames.some(f=>f.type==='ready'), input.key);
            return true;
        """, {"key": key, "headers": self.web.headers(), "target": {
            "focus": "focused", "tool": tool, "workspace": workspace,
            **({"worktree_ref": ref} if ref else {}), **({"worktree_refs": refs} if refs else {}),
        }}, step=f"open {tool} Watch")

    def frames(self, key):
        frames = self.ui("return await page.evaluate(key=>window.init03Watch[key].frames,input);", key,
                         step="read Watch frames")
        self.r.remember(frames)
        self.remote_clean(frames)
        return frames

    def close_watch(self, key):
        self.ui("await page.evaluate(key=>window.init03Watch[key].controller.abort(),input); return true;",
                key, step="close Watch")

    def checks_watch_diagnostics(self):
        # Read product-owned status labels only. The page can also contain fixture paths and refs.
        return self.ui("""
            return await page.evaluate(() => {
              const labels = new Set([
                '불러오는 중', '관측됨', '설정된 명령이 없습니다', '관측 대기', '이전 관측',
                '워크트리 없음', '워크트리 비호환', '재동기화 중', '워크스페이스 재연결 필요',
                'Gaori 데이터를 읽을 수 없습니다', 'Gaori 바이너리 비호환', 'Gaori 사용 중',
                'Gaori를 찾을 수 없습니다', 'Gaori가 비활성화되어 있습니다',
                'Gaori가 실행 결과를 저장 중입니다', '잠시 후 다시 시도해 주세요',
                'Mac에서 Gaori 설정을 확인해 주세요',
              ]);
              const worktrees = document.querySelector('.checks-worktrees');
              return {
                transport: window.init03Watch?.checks?.transport ?? 'missing',
                visibility: document.visibilityState,
                worktrees: Boolean(worktrees),
                rows: worktrees?.querySelectorAll('li').length ?? 0,
                selected: Boolean(worktrees?.querySelector('button[aria-pressed="true"]')),
                statuses: [...new Set([...document.querySelectorAll('main [role="status"]')]
                  .filter(node => node.getClientRects().length > 0)
                  .map(node => node.textContent.trim())
                  .map(label => labels.has(label) ? label : '[unrecognized]'))],
              };
            });
        """, step="read safe Checks Watch diagnostics")

    def frame(self, key, predicate, timeout=17):
        received = []
        message = f"{key} Watch did not show the expected observation"

        def observe():
            nonlocal received
            received = self.frames(key)
            return next((frame for frame in received if predicate(frame)), None)

        try:
            return until(observe, message, timeout)
        except ValueError as exc:
            if str(exc) != message:
                raise
            recent = [(f.get("type"), f.get("state"), f.get("code"), len((f.get("data") or {}).get("runs") or []))
                      for f in received[-4:]]
            if key == "checks":
                try:
                    print(f"INIT-03: Checks Watch diagnostics {self.checks_watch_diagnostics()}", flush=True)
                except AssertionError:
                    print("INIT-03: Checks Watch diagnostics unavailable", flush=True)
            raise ValueError(f"{message} (frames={len(received)}, last={recent})") from None

    def s1(self):
        self.mark("S1 Podway handshake and DF-057")
        self.trace_logs = {}
        for name, pin, path in (("podway-panel", PANEL, self.active), ("podway-v0.2.19", LEGACY, self.foreign)):
            shim, log = self.trace(name)
            self.trace_logs[name] = log
            self.register("podway", binary=shim, digest_pin=pin)
            self.health(self.r.local, "podway", self.ws[path], {"compatible"})
            read = self.invoke("podway", "archive list", workspace=self.ws[path], cli={"Limit": 1} if pin == PANEL else {})
            calls = self.calls(log)
            probes = [argv for argv in calls if argv[0] == "version"]
            wanted = [["version", "--json", "--identity"]]
            if pin == PANEL:
                wanted.append(["version", "--json", "--read-schemas"])
            require(probes == wanted and read["data"]["sessions"], "Podway handshake or archive read differs")
            archive = [argv for argv in calls if "list" in argv and "archive" in argv]
            require(archive and archive[-1][:2] == ["--contract-generation", "2"]
                    and ("--limit" in archive[-1]) is (pin == PANEL)
                    and read["data"]["schema"] == "podway.session-archive-list-result/" + ("v3" if pin == PANEL else "v2"),
                    "Podway read generation did not switch")
        bad_profile = copy.deepcopy(self.r.panel_profile)
        profile = bad_profile["result"]
        profile["read_schemas"] = [row for row in profile["read_schemas"] if row["command"] != "history dag"]
        for name, handshake in (("podway-malformed", {"bad": "framing"}), ("podway-missing-read", bad_profile)):
            broken = self.stub(name, handshake)
            if name == "podway-missing-read":
                identity = json.loads(self.r.command([self.r.registration_bins["podway-panel"], "version", "--json", "--identity"]))
                broken.chmod(0o700)
                broken.write_text("#!/bin/sh\ncase \"$*\" in\n" +
                                  f"  'version --json --identity') printf '%s\\n' {shlex.quote(json.dumps(identity))} ;;\n" +
                                  f"  'version --json --read-schemas') printf '%s\\n' {shlex.quote(json.dumps(handshake))} ;;\n"
                                  "  *) exit 97 ;;\nesac\n")
            shim, log = self.trace(name, broken)
            self.register("podway", binary=shim)
            self.health(self.web, "podway", self.ws[self.active], {"incompatible"})
            rejected = self.invoke("podway", "status --compact", status=409)
            require(rejected["code"] == "incompatible" and all(argv[0] == "version" for argv in self.calls(log)),
                    "invalid Podway handshake dispatched a read")
        self.register("podway", "podway-panel", digest_pin=LEGACY)
        row = self.health(self.r.local, "podway", self.ws[self.active], {"incompatible"})
        require(row["registration"]["pin"]["value"] == LEGACY and row["observedContractManifestDigest"] == PANEL,
                "DF-057 candidate pin pair differs")
        self.native_adoption()
        self.passed("S1", panel_probes=["--identity", "--read-schemas"], legacy_probes=["--identity"],
                    panel_archive_schema="podway.session-archive-list-result/v3", legacy_generation=2,
                    invalid_handshakes=2, invalid_read_dispatches=0, adopted_revision_delta=1,
                    config_changes=["revision", "tools.podway.pin.value"], panel_digest=PANEL, legacy_digest=LEGACY)

    def native_adoption(self):
        config = self.r.data / "config.json"
        before = read_json(config)
        expected = copy.deepcopy(before)
        expected["revision"] += 1
        expected["tools"]["podway"]["pin"]["value"] = PANEL
        native = self.r.start([self.r.app, *self.r.flags], sandbox="gul")
        capture = self.captures["desktop"]
        captured = {}

        def exercise(ui):
            ui.login(init01.PASSWORD)
            ui.press("설정")
            if read_json(config) == before:
                until(lambda: ui.match(LEGACY) and ui.match(PANEL), "native Settings did not show both digests")
                ui.press("관측된 다이제스트 채택")
                until(lambda: ui.match("다이제스트 채택 확인"), "native confirmation is absent")
                require(read_json(config) == before, "DF-057 changed config before confirmation")
                ui.press("다이제스트 채택 확인")
                until(lambda: read_json(config)["revision"] != before["revision"], "DF-057 CAS was not stored")
            require(read_json(config) == expected, "DF-057 changed config outside the digest and revision")
            self.health(self.r.local, "podway", self.ws[self.active], {"compatible"})
            captured["Settings"] = ["설정", "관측된 다이제스트 채택", "다이제스트 채택 확인"]
            for area, extra in (("Workspaces", self.active.name), ("Workflows", "워크트리"), ("Checks", "실행 목록")):
                name, heading = AREAS[area]
                ui.press(name)
                until(lambda: ui.match(heading) and ui.match(extra), f"native {area} did not render")
                captured[area] = [heading, extra]

        try:
            exercise(AX(native.pid))
        except ValueError as exc:
            print(f"INIT-03: native AX failed: {exc}", flush=True)
            require(native.poll() is None, "packaged native Candidate.app exited")
            self.r.processes.stop(native)
            require(read_json(config) in (before, expected), "unexpected config mutation during native AX verification")
            captured.clear()
            self.mark("S1 test-only WKWebView fallback after native AX failure")
            fallback = WKProbe(self.r)
            try:
                exercise(fallback)
            finally:
                fallback.close()
            capture.update(kind="gul_test_probe WKWebView", probe_sha256=fallback.digest,
                           candidate_ax="unverified", candidate_native_started=True)
        else:
            require(native.poll() is None, "packaged native Candidate.app exited")
            self.r.processes.stop(native)
        capture["areas"].update(captured)
        self.ui("await page.bringToFront(); return true;", step="return focus to remote Chrome")

    def graph_pages(self, revision):
        args = ("history", "dag", "--session", self.session, "--definition-digest", self.base)
        parts, seen, offset = [], set(), 0
        token = None
        identity = None
        while True:
            page = self.pod(self.active, *args, *(("--page-token", token) if token else ()))
            current = (page["detail"], page["session_revision"], page["total"])
            identity = identity or current
            require(current == identity and page["session_revision"] == revision
                    and page["detail"]["definition_digest"] == self.base and page["offset"] == offset
                    and page["size"] == len(page["data"]) <= 262144, "DAG page identity or bounds differ")
            parts.append(page["data"])
            offset += page["size"]
            token = page["next_page_token"]
            if not token:
                break
            require(token not in seen and page["truncated"], "invalid DAG token chain")
            seen.add(token)
        raw = "".join(parts).encode("ascii")
        require(len(parts) >= 2 and offset == page["total"] and not page["truncated"]
                and digest(raw) == page["detail"]["projection_digest"], "producer DAG page digest differs")
        return json.loads(raw), len(parts), digest(raw)

    @staticmethod
    def node(frame):
        return (frame.get("observe") or {}).get("cursor", {}).get("attempt", {}).get("node")

    def workflows(self):
        self.mark("S2–S3 linked worktrees and live cursor")
        workspace = self.ws[self.active]
        self.navigate("Workflows", workspace, expect_worktrees=True)
        self.controls("Podway")
        listing = self.inventory("podway", workspace)
        refs = {row["branch"]: row["worktree_ref"] for row in listing["worktrees"]}
        require(set(refs) == {"active", "idle", "foreign"} and len(set(refs.values())) == 3
                and listing["current_worktree_ref"] == refs["active"], "linked worktree inventory differs")
        self.pod_ref = refs["active"]
        self.watch("workflow", "podway", workspace, self.pod_ref, list(refs.values()))
        wanted = {"active": "current", "idle": "empty", "foreign": "target_incompatible"}
        for branch, state in wanted.items():
            frame = self.frame("workflow", lambda f: f.get("worktree_ref") == refs[branch] and f.get("state") == state)
            if branch == "foreign":
                require("WORKSPACE_CONTRACT_MISMATCH" in json.dumps(frame), "foreign writer mismatch missing")
        # Poll in short browser calls so the 20s CLI limit cannot cut the 25s wait short.
        until(lambda: self.ui("""
            const row = state => page.locator('.workflows-worktrees [data-worktree-state='+state+']');
            const badges = ['current','empty','target_incompatible'].map(state => row(state).first());
            badges.push(page.getByText('다른 Podway 릴리스에서 기록된 워크트리',{exact:true}));
            if (!(await Promise.all(badges.map(badge => badge.isVisible()))).every(Boolean)) return false;
            await Promise.all(badges.map(badge => badge.waitFor({timeout:25000})));
            if (await row('target_incompatible').count() !== 1) throw Error('writer mismatch escaped its worktree');
            return true;
        """, step="compare worktree badges"), "worktree badges did not render", timeout=25)
        self.passed("S2", states=wanted, mismatch="WORKSPACE_CONTRACT_MISMATCH", worktree_count=3)

        active = self.frame("workflow", lambda frame: self.node(frame) == "first")
        moves = []
        for current, following in (("first", "second"), ("second", "review")):
            before = self.pod(self.active, "status", "--compact")
            self.mutate(self.active, "set", "note", ITEM if current == "first" else "Second observation")
            self.mutate(self.active, "complete")
            marker = self.pod(self.active, "status", "--compact")
            require(marker["workspace_sequence"] > before["workspace_sequence"], "Podway marker did not advance")
            started = time.monotonic()
            active = self.frame("workflow", lambda frame: self.node(frame) == following, timeout=12)
            rendered = self.ui("""
                const node = page.locator('.workflows-records [aria-current=step] strong').filter({hasText:new RegExp('^'+input+'$')});
                await node.waitFor({timeout:6000});
                return await node.innerText();
            """, following, step="confirm the live graph cursor")
            elapsed = round(time.monotonic() - started, 3)
            require(elapsed <= 12 and active["data"]["workspace_sequence"] == marker["workspace_sequence"],
                    "live cursor observation did not match the producer marker within the polling bound")
            moves.append({"from": current, "to": rendered, "workspace_sequence": marker["workspace_sequence"],
                          "seconds": elapsed})
        revision = active["observe"]["cursor"]["session_revision"]
        graph, pages, projection = self.graph_pages(revision)
        require(active["dag"]["graph"] == graph and active["dag"]["session_revision"] == revision,
                "Watch did not join the exact producer graph and revision")
        topology = self.ui("""
            const graph = page.getByRole('region',{name:'실행 그래프',exact:true});
            return {nodes:await graph.locator('ol > li > strong').allTextContents(),
                    edges:await graph.locator('.workflows-edges > li').allTextContents()};
        """, step="compare rendered graph nodes and edges")
        expected_edges = [f'{edge["from"]} → {edge["to"]} · {edge["effect"]} {edge.get("option", "")}'.strip()
                          for edge in graph["edges"]]
        require(topology["nodes"] == [row["id"] for row in graph["nodes"]]
                and [edge.strip() for edge in topology["edges"]] == expected_edges,
                "rendered DAG topology differs")
        self.passed("S3", cursor_moves=moves, producer_pages=pages, projection_sha256=projection,
                    definition_digest=self.base, session_revision=revision, nodes=len(graph["nodes"]),
                    edges=len(graph["edges"]))
        self.captures["remote"]["workflows_graph"] = {"active_node": self.node(active), "nodes": len(topology["nodes"]),
                                                       "edges": len(topology["edges"])}

    def archive_pages(self):
        native = self.pod(self.active, "archive", "list", "--limit", "32")
        token = native["next_page_token"]
        require(token and len(native["sessions"]) == 32, "producer archive has no keyset continuation")
        last = self.pod(self.active, "archive", "list", "--limit", "32", "--page-token", token)
        require(not last["next_page_token"] and len(last["sessions"]) == 1, "producer final archive page differs")
        ids = [[row["session_id"] for row in page["sessions"]] for page in (native, last)]
        require(len(set(ids[0] + ids[1])) == 33 and native["total"] == last["total"] == 33,
                "producer archive total or unique rows differ")
        result = self.ui("""
            const deadline = Date.now() + 15000;
            let nextRead = Date.now();
            const remaining = () => Math.max(1, deadline - Date.now());
            const button = name => page.getByRole('button',{name,exact:true}).first();
            const statusCopy = ['불러오는 중', '사용 중', '유지보수 중', 'Podway 데이터를 읽을 수 없음',
              '관측 리비전이 바뀌었습니다. 새 관측을 확인해 주세요.'];
            const fail = async message => {
              const statuses = await page.locator('main [role=status]:visible').allTextContents();
              const safe = statuses.map(text => text.trim()).filter(Boolean)
                .map(text => statusCopy.includes(text) ? text : '[unrecognized status]');
              throw Error(message + '; status: ' + ([...new Set(safe)].join(', ') || 'none'));
            };
            const step = async (message, action) => {
              try { return await action(); } catch { return await fail(message); }
            };
            const matching = operation => response =>
              response.url() === fixtureOrigin + '/gul.v2.Cockpit/Invoke' &&
              response.request().postDataJSON()?.operation === operation;
            const read = async (phase, operation, control) => {
              const delay = Math.max(0, nextRead - Date.now());
              if (delay >= remaining()) await fail(phase + ' exceeded the read deadline');
              if (delay) await page.waitForTimeout(delay);
              const [response] = await step(phase + ' did not respond', () => Promise.all([
                page.waitForResponse(matching(operation),{timeout:remaining()}), control.click({timeout:remaining()})
              ]));
              nextRead = Date.now() + 550;
              const body = await step(phase + ' returned unreadable JSON', () => response.json());
              if (response.status() === 429 && ['busy','WORKSPACE_BUSY','resource_exhausted'].includes(body?.code))
                return null;
              if (response.status() !== 200) await fail(phase + ' returned HTTP ' + response.status());
              return body;
            };
            const retryRead = async (phase, attemptRead) => {
              for (let attempt = 0; attempt < 4 && Date.now() < deadline; attempt++) {
                if (attempt) {
                  if (remaining() <= 600) break;
                  await page.waitForTimeout(600);
                }
                const body = await attemptRead(attempt);
                if (body) return body;
              }
              await fail(phase + ' stayed busy');
            };
            const firstPage = (start = '보관 세션') => retryRead('first archive page', async attempt => {
              if (attempt)
                await step('archive retry could not reopen the current session',
                           () => button('현재 세션').click({timeout:remaining()}));
              const name = attempt ? '보관 세션' : start;
              if (name === '보관 세션') await page.waitForTimeout(650);
              return read('first archive page', 'archive list', button(name));
            });
            const a = await firstPage();
            const title = a.data.sessions[0].task_title;
            const retained = page.getByRole('button',{name:title,exact:true,expanded:false}).first();
            const show = await retryRead('archived session detail', async attempt => {
              if (attempt)
                await step('busy archive row could not close', () => button(title).click({timeout:remaining()}));
              return read('archived session detail', 'archive show', retained);
            });
            await step('archived session detail did not render',
                       () => button('시도·결정 이력').waitFor({timeout:remaining()}));
            const b = await retryRead('next archive page', async attempt => {
              // A failed continuation removes its Next button. Restore just the list.
              if (attempt) await firstPage('처음부터');
              return read('next archive page', 'archive list', button('다음 보관 세션'));
            });
            await step('next archive page did not render',
                       () => button(b.data.sessions[0].task_title).waitFor({timeout:remaining()}));
            const notices = page.getByText(/최근 256개만|보관 목록 상한/);
            return {first:a,last:b,show,notices:await notices.count(),
                    next:await page.getByRole('button',{name:'다음 보관 세션',exact:true}).count()};
        """, step="open archived session and click next keyset page")
        self.r.remember(result)
        self.remote_clean(result)
        require(result["first"]["page"]["next_cursor"] != token and token not in json.dumps(result)
                and not result["last"].get("page", {}).get("next_cursor") and result["next"] == result["notices"] == 0,
                "archive cursor, native token privacy or truncation display differs")
        for index, key in enumerate(("first", "last")):
            page = result[key]["data"]
            require([row["session_id"] for row in page["sessions"]] == ids[index]
                    and page["total"] == 33, "Gul archive dropped or reordered rows")
        producer_show = self.pod(self.active, "archive", "show", "--session-id", ids[0][0])
        show = result["show"]["data"]
        require(show["archive"]["session_id"] == ids[0][0]
                and show["archive"]["session_revision"] == producer_show["archive"]["session_revision"]
                and show["disposition"]["kind"] == producer_show["disposition"]["kind"], "retained session detail differs")
        return {"pages": [len(row) for row in ids], "total": 33, "duplicates": 0, "truncation_notice": False,
                "retained_disposition": show["disposition"]["kind"]}

    def history(self):
        self.mark("S4 history, blockers, goals and retained archive")
        first = self.original["cursor"]["session"]
        obs = self.pod(self.active, "observe")
        cursor = obs["cursor"]
        fence = ("--if-workspace-uuid", obs["workspace"], "--if-session-id", first,
                 "--if-session-revision", str(cursor["session_revision"]), "--if-attempt", cursor["attempt"]["attempt"])
        self.mutate(self.active, "decide", "--option", "revise", "--reason", "INIT-03 rework decision", *fence)
        obs = self.pod(self.active, "observe")
        self.mutate(self.active, "goal", "revise", "--goal", "Verify retained Workflows",
                    "--criterion", "read=Compare the producer record", "--rework-to", "first",
                    "--reason", "INIT-03 goal revision", "--basis-description", "INIT-03 fixture",
                    "--basis-digest", self.base, "--feedback", "Observe the new goal revision",
                    "--if-workspace-uuid", obs["workspace"], "--if-cursor", json.dumps(obs["cursor"]))
        self.mutate(self.active, "block", "--reason", "INIT-03 open blocker")
        obs = self.pod(self.active, "observe")
        cli = {"SessionID": self.session}
        attempt = obs["cursor"]["attempt"]
        self.frame("workflow", lambda frame: (frame.get("observe") or {}).get("cursor", {}).get("session_revision")
                   == obs["cursor"]["session_revision"])
        self.close_watch("workflow")

        def attempt_request(value):
            return {"BaseDigest": self.base, "Node": value["node"], "AttemptID": value["attempt"]}

        scope = {**cli, "Attempt": attempt_request(attempt)}
        native = {
            "history attempts": self.pod(self.active, "history", "attempts", "--session", self.session,
                                         "--definition-digest", self.base),
            "history blockers": self.pod(self.active, "history", "blockers", "--session", self.session,
                                         "--attempt", json.dumps(attempt)),
            "history goal-revisions": self.pod(self.active, "history", "goal-revisions", "--session", self.session),
        }
        boundaries = {"history attempts": {**cli, "DefinitionDigest": self.base}, "history blockers": scope,
                      "history goal-revisions": cli}
        results = {}
        for op, params in boundaries.items():
            actual = self.invoke("podway", op, ref=self.pod_ref, cli=params)["data"]
            expected = native[op]
            require(actual["session_revision"] == expected["session_revision"] and actual["total"] == expected["total"]
                    and len(actual["rows"]) == len(expected["rows"]) and actual["rows"]
                    and all(projected_values_match(a, b) for a, b in zip(actual["rows"], expected["rows"])),
                    "history omitted or changed producer values or counters")
            results[op] = actual["total"]
        self.ui(r"""
            const deadline = Date.now() + 15000;
            const remaining = () => Math.max(1, deadline - Date.now());
            const detail = page.locator('.workflows-detail');
            const statusCopy = ['불러오는 중', '사용 중', '유지보수 중', 'Podway 데이터를 읽을 수 없음',
              '관측 리비전이 바뀌었습니다. 새 관측을 확인해 주세요.'];
            const fail = async message => {
              const statuses = await page.locator('main [role=status]:visible').allTextContents();
              const safe = statuses.map(text => text.trim()).filter(Boolean)
                .map(text => statusCopy.includes(text) ? text : '[unrecognized status]');
              throw Error(message + '; status: ' + ([...new Set(safe)].join(', ') || 'none'));
            };
            const step = async (message, action) => {
              try { return await action(); } catch { return await fail(message); }
            };
            const observation = detail.locator('section').filter({
              has: page.getByRole('heading',{name:'INIT-03 live cursor',exact:true})
            });
            const revision = observation.locator('.workflows-fields > div').filter({
              has: page.locator('dt').filter({hasText:/^세션 리비전$/})
            }).getByText(input.revision,{exact:true}).first();
            await step('Chrome did not render session revision ' + input.revision,
                       () => revision.waitFor({timeout:remaining()}));

            const button = name => detail.locator('.workflows-controls').getByRole('button',{name,exact:true}).first();
            const readTab = async (name, texts) => {
              const target = detail.getByText(texts[0],{exact:true}).filter({visible:true}).first();
              const error = detail.locator('[role=status]:visible').filter({hasText:/\S/})
                .filter({hasNotText:/^불러오는 중$/}).first();
              for (let attempt = 0; attempt < 4 && Date.now() < deadline; attempt++) {
                const pause = attempt ? 1200 : 650;
                if (remaining() <= pause) break;
                if (attempt) {
                  await step(name + ' retry could not switch to 실행 그래프',
                             () => button('실행 그래프').click({timeout:remaining()}));
                }
                await page.waitForTimeout(pause);
                await step(name + ' tab could not open', () => button(name).click({timeout:remaining()}));
                await step(name + ' did not render ' + texts[0],
                           () => target.or(error).first().waitFor({timeout:remaining()}));
                if (!await target.isVisible()) continue;
                for (const text of texts.slice(1))
                  await step(name + ' did not render ' + text,
                             () => detail.getByText(text,{exact:true}).first().waitFor({timeout:remaining()}));
                return;
              }
              await fail(name + ' did not render ' + texts[0] + ' after retry');
            };
            await readTab('시도·결정 이력', ['INIT-03 rework decision', 'note']);
            await readTab('목표·리비전 이력', ['Observe the new goal revision', 'Verify retained Workflows']);
            await readTab('블로커', ['INIT-03 open blocker']);
            return true;
        """, {"revision": str(obs["cursor"]["session_revision"])}, step="read trace, item metadata, goal revisions and blockers")
        source = next(row["attempt"] for row in native["history attempts"]["rows"]
                      if any(item.get("item") == "note" and item.get("recorded")
                             for item in row.get("items", [])) and row["attempt"]["node"] == "first")
        self.item = {**cli, "Attempt": attempt_request(source), "ItemID": "note"}
        self.passed("S4", history_totals=results, archive=self.archive_pages(), item_metadata=True,
                    decision="revise", blocker="INIT-03 open blocker", goal="Verify retained Workflows")

    def configure_gaori(self, repo, commands):
        path = repo / ".gaori"
        path.mkdir(exist_ok=True)
        tester = ["version: 2", "commands:"]
        for name, (argv, parser) in commands.items():
            tester.extend((f"  {name}:", f"    command: {json.dumps([str(arg) for arg in argv])}", "    tags: [unit]",
                           f"    parser: {parser}", "    timeout_sec: 40"))
        (path / "tester.yaml").write_text("\n".join(tester) + "\n")

    def gaori(self, repo, *argv, expected=0):
        raw = self.r.command([self.r.registration_bins["gaori-obsrv006"], *argv, "--json", "--repo", repo],
                             cwd=repo, expected=expected)
        doc = json.loads(raw)
        self.r.remember(doc)
        return doc

    def gaori_list(self, repo=None):
        return self.gaori(repo or self.active, "runs", "list", "--scope", "all", "--include-running")["data"]["runs"]

    def gate(self, name):
        gate = self.r.root / name
        gate.mkdir(mode=0o700)
        self.r.processes.gates.add(gate)
        script = gate / "ready-release.py"
        shutil.copyfile(HERE.parent / "checks/testdata/ready-release.py", script)
        self.configure_gaori(self.active, {name: ([Path(sys.executable).resolve(), "-I", "-B", script, gate], "generic")})
        command = [self.r.registration_bins["gaori-obsrv006"], "run", name, "--json", "--repo", self.active]
        proc = self.r.start(command, cwd=self.active)
        ready = until(lambda: read_json(gate / "ready") if (gate / "ready").is_file() else None,
                      "Gaori ready-release check did not publish its process identity")
        require(ready["pid"] == ready["pgid"] and ready["pgid"] != proc.pid, "Gaori check PGID differs")
        self.r.processes.check_groups.add(ready["pgid"])
        require(any(row[0] == ready["pid"] for row in self.r.processes.owned()), "Gaori check process not owned")
        return gate, proc, ready["pid"]

    def gaori_markers(self):
        self.mark("S5–S6 Gaori run liveness")
        workspace = self.ws[self.active]
        self.navigate("Settings")
        self.gaori_ref = self.inventory("gaori", workspace)["current_worktree_ref"]
        self.health(self.web, "gaori", workspace, {"compatible"})
        params = {"Scope": "all", "IncludeRunning": True}
        try:
            precheck = self.invoke("gaori", "runs list", ref=self.gaori_ref, cli=params)
        except ValueError as exc:
            print(f"INIT-03: Gaori before Watch: {exc}", flush=True)
            raise
        print("INIT-03: Gaori before Watch: compatible, runs list HTTP 200", flush=True)
        require(precheck.get("observed_at") and isinstance((precheck.get("data") or {}).get("runs"), list),
                "Gaori runs list did not return an observed run list before Watch")

        def current(frame):
            return (frame.get("type") == "snapshot" and frame.get("source") == "gaori.runs"
                    and frame.get("worktree_ref") == self.gaori_ref and frame.get("state") == "current"
                    and frame.get("observed_at"))

        for case, name, kill in (("S5", "passing-check", False), ("S6", "abandoned-check", True)):
            if kill:
                self.navigate("Settings")
            # Establish the focused baseline before React subscribes to all siblings or the gate starts its timer.
            self.watch("checks", "gaori", workspace, ref=self.gaori_ref, refs=[self.gaori_ref])
            self.frame("checks", current, timeout=25)
            gate, proc, check_pid = self.gate(name)
            native = next(row for row in self.gaori_list() if row["command_id"] == name)
            require(native["liveness"] == "running" and native.get("status") is None and native["started_at"],
                    "native Gaori marker was not running")
            identity = (native["native_id"], native["attempt_id"])

            def matches(row, status, live):
                return (row["native_id"], row["attempt_id"]) == identity and row.get("status") == status and row.get("liveness") == live

            def seen(status, live):
                def matches_frame(frame):
                    return current(frame) and any(matches(row, status, live)
                                                  for row in (frame.get("data") or {}).get("runs", []))
                return self.frame("checks", matches_frame, timeout=25)

            self.navigate("Checks", workspace)
            running = seen(None, "running")
            print(f"INIT-03: {case} running", flush=True)
            self.ui(r"""
                const row=page.getByRole('listitem').filter({has:page.getByRole('button',{name:input,exact:true})}).last();
                await row.getByText(/실행 관측\(참고용\)/).waitFor();
                await page.getByText(/Gul 관측 시각/).first().waitFor();
                return true;
            """, identity[0], step="confirm running marker and observation time")
            if kill:
                self.r.processes.signal_group(proc.pid, signal.SIGKILL)
                require(proc.wait(timeout=4) == -signal.SIGKILL, "Gaori owner was not killed")
                terminal, liveness = None, "abandoned"
            else:
                (gate / "release").touch()
                self.r.processes.output(proc, 6, 0)
                terminal, liveness = "passed", None
            require(any(matches(row, terminal, liveness) for row in self.gaori_list()),
                    "Gaori producer classification changed or lost the same attempt")
            final = seen(terminal, liveness)
            self.close_watch("checks")
            print(f"INIT-03: {case} {liveness or terminal}", flush=True)
            ranked = self.invoke("gaori", "runs list", ref=self.gaori_ref, cli=params)
            require(final["observed_at"] > running["observed_at"] and ranked["observed_at"]
                    and any(matches(row, terminal, liveness) for row in ranked["data"]["runs"]),
                    "Gaori Watch or Invoke did not preserve the final observation")
            self.ui(r"""
                const row=page.getByRole('listitem').filter({has:page.getByRole('button',{name:input.id,exact:true})}).last();
                const badge = row.locator('.checks-run-status');
                if (input.kill) await badge.getByText('abandoned',{exact:true}).first().waitFor();
                else {
                  await badge.getByText('passed',{exact:true}).first().waitFor();
                  await badge.getByText(/실행 관측\(참고용\)/).first().waitFor({state:'hidden'});
                }
                return true;
            """, {"id": identity[0], "kill": kill}, step="confirm terminal or abandoned Checks marker")
            if kill:
                require(any(row[0] == check_pid and not row[3].startswith("Z") for row in self.r.processes.owned()),
                        "abandoned classification was not read while its check was held")
                (gate / "release").touch()
            self.passed(case, producer_state=liveness or terminal, same_attempt=True,
                        before_observed_at=running["observed_at"], after_observed_at=final["observed_at"],
                        non_authoritative_running=True, check_held_when_abandoned=kill)

    def failed_run(self, message, *, external=None):
        output = self.r.root / "fail-output"
        output.write_text(f"--- FAIL: TestQualification (0.01s)\n    {CANARY}:12: {message}\nFAIL\n")
        self.configure_gaori(self.active, {"fail-check": (
            ["/bin/sh", "-c", 'cat "$1"; exit 1', "fail-check", output], "go-test")})
        flags = ("--output-dir", external) if external else ("--run-id", "collision")
        run = self.gaori(self.active, "run", "fail-check", *flags, expected=1)
        require(run["status"] == "failed", "Gaori did not retain a failure")
        if external:
            return run
        row = next(row for row in self.gaori_list() if row["native_id"] == "scoped.collision.fail-check")
        native, attempt = row["native_id"], row["attempt_id"]
        detail = self.gaori(self.active, "runs", "show", "--attempt-id", attempt, native)
        failures = detail["data"]["failures"]
        require(detail["schema"] == "gaori.runs-show/v1" and len(failures) == 1 and failures[0]["file"] == CANARY,
                "producer did not retain the failure.file canary")
        finding = failures[0]
        excerpt = self.gaori(self.active, "excerpt", "--attempt-id", attempt, native, finding["id"])
        content = excerpt["data"]["content"]
        require(excerpt["schema"] == "gaori.excerpt/v1" and CANARY in content and message in content
                and digest(content.encode()) == finding["excerpt_sha256"] == excerpt["data"]["excerpt_sha256"],
                "producer excerpt did not bind selected failure and attempt")
        raw_summary = Path(run["summary_json"])
        summary = (self.active / raw_summary).resolve()
        path = summary.parent / "excerpts" / (finding["id"] + ".log")
        require(path.is_relative_to(self.active) and path.read_text() == content, "unexpected isolated excerpt path")
        return {"RunID": native, "AttemptID": attempt, "FindingID": finding["id"]}, path, finding["excerpt_sha256"]

    def excerpt(self):
        self.mark("S7 excerpt integrity, rerun and raw-log denial")
        selector, path, content_sha = self.failed_run(MARKUP)
        logs = list(self.active.rglob("*.raw.log"))
        require(logs, "no raw logs exist for the chmod 000 check")
        try:
            for log in logs:
                log.chmod(0)
            self.r.command(["/bin/test", "!", "-r", logs[0]], sandbox="gul")
            self.navigate("Settings")
            self.navigate("Checks", self.ws[self.active])
            ui = self.ui("""
                const requests = [];
                const endpoint = fixtureOrigin + '/gul.v2.Cockpit/Invoke';
                const capture = request => {
                  if (request.url() === endpoint) requests.push(request.postDataJSON());
                };
                const responseFor = operation => r => r.url() === endpoint &&
                  r.request().postDataJSON()?.operation===operation;
                page.on('request', capture);
                try {
                  const choose = page.getByRole('button',{name:input.id,exact:true}).first();
                  const show = page.waitForResponse(responseFor('runs show'));
                  await choose.click();
                  const shown = await show;
                  if (shown.status() !== 200) throw Error('runs show returned HTTP ' + shown.status());
                  const detail = await shown.json();
                  const excerptButton = {name:'발췌 보기',exact:true};
                  const finding = page.locator('.checks-records > li')
                    .filter({has:page.getByRole('button',excerptButton)}).first();
                  const expand = finding.getByRole('button',excerptButton);
                  await expand.waitFor();
                  const premature = requests.filter(r=>r.operation==='excerpt').length;
                  await page.waitForTimeout(550);
                  const excerpt = page.waitForResponse(responseFor('excerpt'));
                  await expand.click();
                  const response = await excerpt;
                  if (response.status() !== 200) throw Error('excerpt returned HTTP ' + response.status());
                  const raw = await response.text();
                  const pre = finding.locator('.checks-excerpt');
                  await pre.waitFor();
                  await finding.getByText('Gaori 문서에 마스킹이 설정되어 있지 않습니다.',{exact:true}).waitFor();
                  return {premature, detail, excerpt:JSON.parse(raw), raw, markup:await pre.locator('b').count(),
                          rendered:await pre.innerText(), after:requests.filter(r=>r.operation==='excerpt').length};
                } finally {
                  page.off('request',capture);
                }
            """, {"id": selector["RunID"]}, step="verify explicit escaped Checks excerpt")
            self.web.next_mutation = time.monotonic() + 0.55
            self.remote_clean(ui)
            data = ui["excerpt"]["data"]
            require(ui["premature"] == ui["markup"] == 0 and ui["after"] == 1
                    and ui["detail"]["data"]["attempt_id"] == selector["AttemptID"]
                    and MARKUP in ui["rendered"] and MARKUP not in ui["raw"] and data["digest_status"] == "verified"
                    and data["redaction_configured"] is False
                    and data["attempt_id"] == selector["AttemptID"] and data["failure_id"] == selector["FindingID"]
                    and "[path redacted]" in data["content"], "excerpt verification or privacy UI differs")
            controls = self.controls("Gaori")
            path.write_text("INIT-03 tampered bytes")
            failed = self.invoke("gaori", "excerpt", ref=self.gaori_ref, cli=selector, status=502)
            require(failed["code"] == "artifact_integrity_error" and "data" not in failed and "content" not in failed,
                    "tampered content escaped Gaori integrity rejection")
        finally:
            for log in logs:
                log.chmod(0o600)
        second, _, second_sha = self.failed_run("INIT-03 replacement excerpt")
        require(second["RunID"] == selector["RunID"] and second["AttemptID"] != selector["AttemptID"]
                and second_sha != content_sha, "scoped Gaori rerun did not replace its attempt")
        old = {key: value for key, value in selector.items() if key != "FindingID"}
        for operation, cli in (("runs show", old), ("excerpt", selector)):
            stale = self.invoke("gaori", operation, ref=self.gaori_ref, cli=cli, status=409)
            require(stale["code"] == "attempt_mismatch" and "content" not in stale, "old attempt was readable")
        fresh = self.invoke("gaori", "excerpt", ref=self.gaori_ref, cli=second)["data"]
        require(fresh["attempt_id"] == second["AttemptID"] and fresh["digest_status"] == "verified"
                and "INIT-03 replacement excerpt" in fresh["content"],
                "replacement excerpt was not verified")
        self.gaori_selector = second
        self.passed("S7", pre_action_reads=0, explicit_reads=1, escaped=True, verification="verified",
                    excerpt_sha256=content_sha, rerun_excerpt_sha256=second_sha, redaction_configured=False,
                    tamper_status=502, stale_attempt_status=409, raw_logs_mode_000=len(logs),
                    raw_log_read_guard="sandbox-exec file-read-data", read_only_source_check="TestToolReadOnly",
                    observed_controls=controls)
        self.captures["remote"]["excerpt"] = {"text": MARKUP, "verified": True,
                                              "redaction_warning": "Gaori 문서에 마스킹이 설정되어 있지 않습니다."}

    def unconfigured(self):
        self.mark("S8 unconfigured Gaori workspace")
        workspace = self.ws[self.empty]
        native = self.gaori(self.empty, "config", "check", expected=2)
        require(native["error"]["code"] == "config_not_found", "producer did not report config_not_found")
        self.navigate("Checks", workspace)
        self.observe_text("설정된 명령이 없습니다")
        read = self.invoke("gaori", "runs list", workspace=workspace, cli={"Scope": "all", "IncludeRunning": True})
        require(read["state"] == "empty" and not read.get("data"), "unconfigured observation differs")
        self.configure_gaori(self.empty, {"empty-check": (["/usr/bin/true"], "generic")})
        empty = self.invoke("gaori", "runs list", workspace=workspace, cli={"Scope": "all", "IncludeRunning": True})
        require(empty.get("state") != "empty" and empty["data"]["runs"] == [], "configured empty looked unconfigured")
        self.passed("S8", code="config_not_found", text="설정된 명령이 없습니다", configured_run_count=0)

    def security(self):
        self.mark("§5.3 remote policy and incompatible Gaori releases")
        initial_podway, pod_log = self.trace("podway-panel")
        initial_gaori, gaori_log = self.trace("gaori-obsrv006")
        self.register("podway", binary=initial_podway)
        self.register("gaori", binary=initial_gaori)
        local = self.local_cockpit("podway", "history item", self.item)
        require(ITEM in json.dumps(local), "Mac-local history item positive control missing")
        native = self.pod_doc(self.active, "observe")
        require(native["workspace"]["root"] == str(self.active) and native["result"].get("mutation_templates")
                and native["result"].get("guidance"), "Podway producer privacy positive controls missing")
        self.invoke("podway", OBSERVE, ref=self.pod_ref)
        self.navigate("Settings")
        pod_before, gaori_before = len(self.calls(pod_log)), len(self.calls(gaori_log))
        rejected = {}
        for tool, operation, ref, cli, status in (
            ("podway", "history item", self.pod_ref, self.item, 403),
            ("podway", "complete", self.pod_ref, {}, 400),
            ("gaori", "parsers detect", self.gaori_ref, {}, 400),
            ("gaori", "run", self.gaori_ref, {}, 400),
            ("gaori", "cancel", self.gaori_ref, {}, 400),
        ):
            forbidden = self.invoke(tool, operation, ref=ref, cli=cli, status=status)
            require(forbidden["code"] == ("denied" if status == 403 else "invalid_request"),
                    "forbidden operation returned an unexpected error")
            rejected[operation] = status
        require(len(self.calls(pod_log)) == pod_before and len(self.calls(gaori_log)) == gaori_before,
                "remote denial reached a producer")
        external = self.r.root / "external-output"
        external.mkdir()
        seed = self.failed_run("INIT-03 external run", external=external)
        summaries = list(external.rglob(Path(seed["summary_json"]).name))
        statuses = list(external.rglob(Path(seed["status_json"]).name))
        require(len(summaries) == len(statuses) == 1 and summaries[0].parent == statuses[0].parent,
                "Gaori --output-dir run was not written in the external directory")
        external_attempt = read_json(statuses[0])["attempt_id"]
        projected = self.invoke("gaori", "runs list", ref=self.gaori_ref, cli={"Scope": "all", "IncludeRunning": True})
        native = self.gaori_list()
        require({row["attempt_id"] for row in native} == {row["attempt_id"] for row in projected["data"]["runs"]}
                and external_attempt not in {row["attempt_id"] for row in native},
                "external-output attempt appeared in the Checks list")
        all_calls = [argv for log in (pod_log, gaori_log, *self.trace_logs.values()) for argv in self.calls(log)]
        require(all_calls and not any(arg.split("=")[0] in {"--summary", "--output-dir"}
                                      for argv in all_calls for arg in argv), "Gul passed a forbidden CLI flag")
        self.navigate("Workflows", self.ws[self.active])
        controls = {"workflows": self.controls("Podway")}
        self.navigate("Checks", self.ws[self.active])
        controls["checks"] = self.controls("Gaori")
        dom = self.ui("return await page.locator('main').innerText();", step="inspect remote rendered text")
        self.remote_clean(dom)
        self.passed("remote-read-only", denied_operations=5, forbidden_dispatches=0, forbidden_argv=0,
                    mutation_controls=0, inspected_controls=controls, traced_calls=len(all_calls),
                    http_rejections=rejected, external_output_visible=False)
        native_page = self.gaori(self.active, "runs", "list", "--scope", "all", "--include-running", "--limit", "1")
        cursor = native_page["page"]["next_cursor"]
        require(isinstance(cursor, str) and cursor.startswith("v1."), "native Gaori cursor positive control missing")
        self.r.private.add(cursor)
        self.passed("remote-privacy", controls=["workspace.root", "failure.file", "history item", "remote:false"],
                    observed_remote_samples=self.privacy_samples, native_gaori_cursor_observed=True)
        print("INIT-03: §5.3 remote privacy passed", flush=True)

        unknown = copy.deepcopy(self.r.gaori_profile)
        next(row for row in unknown["read_schemas"] if row["command"] == "runs list")["schema"] = "gaori.runs-list/v2"
        stub = self.stub("gaori-unknown-major", unknown)
        for name, binary in (("gaori-v0.1.20", None), ("gaori-obsrv005", None), ("gaori-unknown-major", stub)):
            self.mark(f"§5.3 verify {name} incompatibility")
            self.navigate("Settings")
            shim, trace = self.trace(name, binary)
            self.register("gaori", binary=shim)
            self.health(self.r.local, "gaori", self.ws[self.active], {"incompatible"})
            self.health(self.web, "gaori", self.ws[self.active], {"incompatible"})
            self.navigate("Settings")
            self.observe_text("Gaori · 호환되지 않음")
            self.navigate("Checks", self.ws[self.active])
            self.observe_text("Gaori 바이너리 비호환")
            response = self.invoke("gaori", "runs list", ref=self.gaori_ref,
                                   cli={"Scope": "all", "IncludeRunning": True}, status=409)
            empty = self.ui("""
                return await page.getByText(/설정된 명령이 없습니다|표시할 실행이 없습니다/).count();
            """, step="exclude misleading empty Checks state")
            calls = self.calls(trace)
            require(response["code"] == "incompatible" and empty == 0 and calls
                    and all(argv == ["version", "--json"] for argv in calls),
                    "incompatible Gaori reached a read or empty state")
            self.passed(name, http_status=409, code="incompatible", cli_reads=0, empty_state_displays=0,
                        pin_accepts_major_2=True)
        self.register("gaori", "gaori-obsrv006")
        self.register("podway", "podway-panel")
        self.fresh_reads()

    def local_cockpit(self, tool, operation, cli):
        # DirectRPC shares the authenticated native attachment without a second UI.
        return self.r.local.rpc("Cockpit", "Invoke",
                                {"tool": tool, "operation": operation, "workspace": self.ws[self.active],
                                 "worktree_ref": self.pod_ref, "cli": cli})

    def fixture_session(self, mode):
        browser = self.web
        workspace = self.ws[self.active]
        before = self.r.fixture_control(self.r.dolgorae, "stats")
        session = browser.rpc("SessionService", "CreateSession", {
            "workspaceId": workspace, "name": mode, "driver": "codex-app", "approvalPolicy": "interactive",
            "mode": "SESSION_MODE_CAN_EDIT", "clientAttemptId": str(uuid.uuid4()),
        })["session"]["sessionId"]
        # Use the public Gul operations for the turn and approval. The mock
        # injects the interaction and completion through its control pipe.
        init01.turn(browser, session, "INIT-03 isolated fixture approval")
        self.r.fixture_control(self.r.dolgorae, "approval")
        request = init01.pending(browser, session, "COMMAND", "ACCEPT_ONCE", protected=False)
        browser.rpc("OperatorService", "ResolveInteraction", request)
        self.r.fixture_control(self.r.dolgorae, "complete")
        init01.history(browser, session, "INIT-03 fixture turn completed")
        init01.close_session(browser, session)
        init01.history(browser, session, "INIT-03 fixture turn completed")
        after = self.r.fixture_control(self.r.dolgorae, "stats")
        require(all(after[key] == before[key] + 1 for key in ("starts", "submits", "resolves", "closes")),
                "Dolgorae fixture counts do not show create, submit, approve and close")
        return {"created": 1, "submitted": 1, "approved": 1, "closed": 1, "history_read": True}

    def library_document(self):
        self.ui("""
            const base = '/cockpit/library/view?document_id=10000000-0000-0000-0000-000000000001'
                + '&version_id=10000000-0000-0000-0000-000000000002&page=index.html';
            await page.goto(fixtureOrigin + base + '&workspace=' + encodeURIComponent(input));
            await page.getByRole('button',{name:'문서 열기',exact:true}).click();
            await page.locator('[data-library-ready]').waitFor();
            const frame = page.frameLocator('iframe.library-viewer-frame');
            await frame.getByRole('heading',{name:'Artifact index.html',exact:true}).waitFor();
            await page.getByRole('link',{name:'Library',exact:true}).click();
            await page.waitForURL(url=>url.pathname==='/cockpit/library'||url.pathname.startsWith('/cockpit/library/w/'));
            return true;
        """, self.ws[self.active], step="open and render a Library fixture document")

    def fresh_reads(self):
        podway = self.invoke("podway", OBSERVE, ref=self.pod_ref)["data"]
        require(podway["cursor"]["session"] == self.session, "fresh Workflows cursor missing")
        dag = self.invoke("podway", "history dag", ref=self.pod_ref,
                          cli={"SessionID": self.session, "DefinitionDigest": self.base})["data"]
        require(dag["session_revision"] == podway["cursor"]["session_revision"]
                and len(dag["graph"]["nodes"]) >= 130, "fresh Workflows graph missing")
        runs = self.invoke("gaori", "runs list", ref=self.gaori_ref, cli={"Scope": "all", "IncludeRunning": True})
        selected = {key: value for key, value in self.gaori_selector.items() if key != "FindingID"}
        detail = self.invoke("gaori", "runs show", ref=self.gaori_ref, cli=selected)
        require(any(row["attempt_id"] == selected["AttemptID"] for row in runs["data"]["runs"])
                and detail["data"]["attempt_id"] == selected["AttemptID"], "fresh Checks run/detail missing")
        self.captures["remote"]["fresh_reads"] = {"workflows_revision": dag["session_revision"],
                                                   "checks_status": detail["data"]["status"]}

    def absence(self):
        self.mark("§5.4 CLI removal and core surface isolation")
        for name, removed in (("podway-removed", ["podway"]), ("gaori-removed", ["gaori"]),
                              ("both-removed", ["podway", "gaori"])):
            self.mark(f"§5.4 verify tool availability with {name}")
            moved = []
            try:
                for tool in removed:
                    binary = self.r.registration_bins["podway-panel" if tool == "podway" else "gaori-obsrv006"]
                    hold = binary.with_suffix(".held")
                    binary.rename(hold)
                    moved.append((hold, binary))
                for tool, area, operation in (("podway", "Workflows", "status --compact"),
                                               ("gaori", "Checks", "runs list")):
                    self.navigate("Settings")
                    self.navigate(area, self.ws[self.active])
                    if tool in removed:
                        health = self.health(self.web, tool, self.ws[self.active], {"absent", "unavailable"})["health"]
                        banner = {"podway": {"absent": "Podway 미설치", "unavailable": "Podway 데이터를 읽을 수 없음"},
                                  "gaori": {"absent": "Gaori를 찾을 수 없습니다", "unavailable": "Gaori 데이터를 읽을 수 없습니다"}}
                        self.observe_text(banner[tool][health])
                    else:
                        params = {"Scope": "all", "IncludeRunning": True} if tool == "gaori" else {}
                        read = self.invoke(tool, operation, cli=params)
                        require(read.get("data"), "other tool stopped responding after CLI removal")
                self.mark(f"§5.4 verify Workspaces, Dolgorae and Library with {name}")
                self.navigate("Workspaces")
                require(any(row["workspaceId"] == self.ws[self.active]
                            for row in self.web.rpc(WORKSPACES, "List")["workspaces"]), "Workspace disappeared")
                chat = self.fixture_session(name)
                self.library_document()
                self.passed(name, removed=removed, workspaces=True, dolgorae=chat, library_renderer=True)
            finally:
                for hold, binary in moved:
                    hold.rename(binary)

    def busy(self):
        self.mark("§5.4 busy single-flight and recovery")
        workspace = self.ws[self.busy_repo]
        self.configure_gaori(self.busy_repo, {"busy-check": (["/usr/bin/true"], "generic")})
        gate = self.r.root / "busy-gate"
        gate.mkdir()
        self.r.processes.gates.add(gate)
        shim, log = self.trace("gaori-obsrv006", gate=gate)
        self.register("gaori", binary=shim, deadline=26000)
        self.navigate("Settings")
        ref = self.inventory("gaori", workspace)["current_worktree_ref"]
        payload = {"tool": "gaori", "workspace": workspace, "worktree_ref": ref,
                   "operation": "runs list", "cli": {"Scope": "all", "IncludeRunning": True, "Limit": 50}}
        local = self.r.local
        request = urllib.request.Request(local.origin + "/gul.v2.Cockpit/Invoke", data=encode(payload), headers={
            "Origin": local.origin, "Content-Type": "application/json", "Connect-Protocol-Version": "1",
            "Sec-Fetch-Site": "same-origin", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Dest": "empty",
            "X-Gul-Request": "1", "X-Gul-Desktop": local.desktop, "X-Gul-CSRF": local.csrf,
        })
        user = {"status": None, "code": None, "count": None}
        safe_codes = {"resource_exhausted", "busy", "WORKSPACE_BUSY", "invalid_request", "permission_denied",
                      "unauthenticated", "denied", "incompatible", "unavailable", "config_invalid", "config_not_found",
                      "publish_in_progress", "artifact_integrity_error", "internal", "canceled", "deadline_exceeded",
                      "output_overflow"}

        def invoke_local():
            try:
                try:
                    response = local.opener.open(request, timeout=30)
                except urllib.error.HTTPError as error:
                    response = error
                with response:
                    user["status"] = response.code
                    body = json.load(response)
            except (OSError, http.client.HTTPException):
                user["code"] = "network_error"
                return
            except ValueError:
                user["code"] = "invalid_json"
                return
            if not isinstance(body, dict):
                user["code"] = "invalid_response"
                return
            code = body.get("code")
            if code is not None:
                user["code"] = code if isinstance(code, str) and code in safe_codes else "unrecognized"
            data = body.get("data")
            runs = data.get("runs") if isinstance(data, dict) else None
            user["count"] = len(runs) if isinstance(runs, list) else None

        worker = threading.Thread(target=invoke_local, daemon=True)
        admission_deadline = time.monotonic() + 18
        try:
            # Let streams from the previous Library page drain before starting the CLI hold.
            while True:
                try:
                    self.watch("busy", "gaori", workspace, ref)
                    break
                except ValueError as exc:
                    if "Watch not admitted (HTTP 429)" not in str(exc) or time.monotonic() + 0.5 >= admission_deadline:
                        raise
                    time.sleep(0.5)
            until(lambda: any(file.name.isdigit() for file in gate.iterdir()), "held Gaori Watch read did not start",
                  timeout=8)
            started = time.monotonic()
            self.mark("§5.4 overlap Watch and Invoke")
            worker.start()
            self.health(self.web, "gaori", workspace, {"busy"})
            self.navigate("Checks", workspace)
            self.observe_text("Gaori 사용 중")
            launches = [file for file in gate.iterdir() if file.name.isdigit()]
            require(len(launches) == 1 and any(row[0] == int(launches[0].name) for row in self.r.processes.owned()),
                    "busy case did not hold exactly one CLI process")
            invoke_pending = worker.is_alive()
            elapsed = time.monotonic() - started
        finally:
            (gate / "release").touch()
            if worker.ident is not None:
                worker.join(timeout=31)
        require(not worker.is_alive(), "native Gaori Invoke did not finish after release")
        require(elapsed < 26, "held CLI read exhausted its deadline")
        self.mark("§5.4 verify busy recovery")
        watch = self.frame("busy", lambda frame: frame.get("type") == "snapshot" and frame.get("source") == "gaori.runs"
                           and frame.get("worktree_ref") == ref and frame.get("state") == "current"
                           and frame.get("observed_at"))
        data = watch.get("data")
        runs = data.get("runs") if isinstance(data, dict) else None
        watch_count = len(runs) if isinstance(runs, list) else None
        calls = sum(argv[:2] == ["runs", "list"] for argv in self.calls(log))
        require(invoke_pending and user["status"] == 200 and user["count"] == watch_count == 0 and calls > 0,
                f"busy reads did not recover (HTTP {user['status']}, code={user['code']}, "
                f"user_runs={user['count']}, watch_runs={watch_count}, runs_list_calls={calls}, "
                f"invoke_pending={invoke_pending})")
        self.close_watch("busy")
        self.health(self.web, "gaori", workspace, {"compatible"})
        self.register("gaori", "gaori-obsrv006")
        self.passed("busy", health="busy", max_in_flight=1, held_seconds=round(elapsed, 3),
                    concurrent_invoke=200, watch_recovered=True)

    def reverse_isolation(self):
        self.mark("§5.4 D50 reverse isolation")
        self.navigate("Settings")
        provider = self.r.dolgorae
        socket = self.r.root / "dolgorae.sock"
        before = self.r.fixture_control(provider, "stats")
        self.mark("§5.4 D50 stop Haeryong alone")
        self.r.processes.stop(self.r.library)
        self.health(self.web, "haeryong", self.ws[self.active], {"stopped", "unavailable"})
        require(provider.poll() is None and socket.exists(), "Haeryong stop also lost Dolgorae")
        self.fresh_reads()
        require(self.r.fixture_control(provider, "stats") == before
                and not Path(self.r.library_info["socket"]).exists(), "stopped Haeryong or Dolgorae changed")
        self.passed("haeryong-stopped", workflows=True, checks=True, auto_starts=0, dolgorae="running")
        self.r.start_library()
        self.health(self.r.local, "haeryong", self.ws[self.active], {"compatible"})

        def set_enabled(enabled):
            current = self.r.local.rpc(SETTINGS, "Get")
            self.r.local.rpc(SETTINGS, "Update", {"expectedRevision": current["revision"], "dolgoraeEnabled": enabled})
            require(read_json(self.r.data / "config.json")["dolgorae_enabled"] is enabled,
                    "Dolgorae settings CAS differs")

        self.mark("§5.4 D50 disable Dolgorae in Gul")
        set_enabled(False)
        require(provider.poll() is None and socket.exists(), "disabling Gul stopped the independent fixture")
        self.fresh_reads()
        self.health(self.r.local, "haeryong", self.ws[self.active], {"compatible"})
        require(self.r.fixture_control(provider, "stats") == before, "disabled Dolgorae received run operations")
        self.passed("dolgorae-disabled", workflows=True, checks=True, auto_starts=0, haeryong="running")
        self.mark("§5.4 D50 verify Dolgorae absence")
        set_enabled(True)
        self.r.processes.stop(provider)
        require(not socket.exists() and not shutil.which("dolgorae", path=self.r.env["PATH"])
                and not read_json(self.r.data / "config.json")["dolgorae_executable"], "Dolgorae is still present")
        self.fresh_reads()
        self.health(self.r.local, "haeryong", self.ws[self.active], {"compatible"})
        require(provider.poll() is not None and not socket.exists()
                and not any(re.search(r"/dolgorae\s+serve(?:\s|$)", row[-1]) for row in self.r.processes.owned()),
                "Dolgorae unexpectedly auto-started")
        self.passed("dolgorae-absent", workflows=True, checks=True, auto_starts=0, haeryong="running",
                    executable_and_socket_absent=True)

    def run(self):
        self.mark("prepare real Podway and Gaori repositories")
        self.seed()
        self.mark("launch packaged Candidate.app and remote Chrome")
        self.r.start_host()
        for path in (self.active, self.busy_repo, self.empty, self.foreign):
            self.ws[path] = init01.register(self.r.local, path.name)
        self.register("haeryong")
        self.register("gaori", "gaori-obsrv006")
        self.r.start_chrome()
        self.web = self.r.chrome
        self.navigate("Settings")
        self.s1()
        self.workflows()
        self.history()
        self.gaori_markers()
        self.excerpt()
        self.unconfigured()
        self.security()
        self.absence()
        self.busy()
        self.reverse_isolation()
