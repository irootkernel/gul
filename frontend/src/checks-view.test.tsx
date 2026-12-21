import {expect, test} from "bun:test";
import {fileURLToPath} from "node:url";
import {renderToStaticMarkup} from "react-dom/server";
import {ChecksError} from "./checks-client";
import {CheckExcerpt, ChecksReadNotice} from "./checks-detail";
import {ChecksRunList, ChecksWorktrees} from "./checks-view";
import {checksCopy as copy} from "./i18n/ko";

test("Gaori rows show Gul observation time and non-authoritative liveness regardless of start time", () => {
  const observedAt = "2026-12-05T05:00:00Z";
  const runs = ["running", "abandoned", "unknown"].map((liveness, index) => ({
    status: null, native_id: "run-" + index, command_id: "<b>unit</b>", liveness, started_at: "2001-01-01T00:00:00Z",
  }));
  const html = renderToStaticMarkup(<ChecksRunList data={{runs: [...runs, {native_id: "terminal", status: "passed", liveness: null}], skipped_runs: 1}} observedAt={observedAt} />);
  expect(html).toContain('dateTime="' + new Date(observedAt).toISOString() + '"');
  expect(html).toContain("2026-12-05 05:00:00 UTC");
  expect(html.split(copy.liveness).length - 1).toBe(3);
  expect(html).toContain("passed");
  expect(html).toContain(copy.skippedRuns + " 1");
  for (const liveness of ["active", "abandoned", "unknown"]) expect(html).toContain(">" + liveness + "</span>");
  expect(html).not.toContain("2001-01-01");
  expect(html).not.toContain(copy.state.stale!);
  expect(html).toContain("&lt;b&gt;unit&lt;/b&gt;");
});

test("worktree states remain scoped, and config_not_found is an empty result", () => {
  const visible = ["unavailable", "incompatible", "missing", "disabled", "stale", "target_missing", "resync", "empty", "current"]
    .map(state => ({ref: state, branch: state, head: "", primary: false, detached: false}));
  const observations = new Map(visible.map(({ref}) => [ref, {
    type: "snapshot" as const, ref, state: ref, data: undefined, cursor: "", observed_at: "",
  }]));
  const html = renderToStaticMarkup(<ChecksWorktrees select={() => {}} view={{
    visible, selected: "current", observations, status: "ready",
  }} />);
  for (const {ref} of visible) {
    expect(html).toContain(`data-checks-state="${ref}">${copy.state[ref]}</p>`);
  }
  expect(html).toContain('aria-pressed="true"><strong class="gul-worktree-picker__name"><span>current</span>');
  expect(renderToStaticMarkup(<ChecksReadNotice read={{result: {state: "empty", observed_at: ""}}} />))
    .toContain("설정된 명령이 없습니다");
});

test("explicit Gaori Invoke errors show producer codes and retry copy", () => {
  const publishHtml = renderToStaticMarkup(<ChecksReadNotice read={{error: new ChecksError(503, "publish_in_progress", "retry")}} />);
  expect(publishHtml).toContain('data-checks-state="publish_in_progress"');
  expect(publishHtml).toContain("Gaori가 실행 결과를 저장 중입니다");
  const retryHtml = renderToStaticMarkup(<ChecksReadNotice read={{error: new ChecksError(503, "UNKNOWN", "retry")}} />);
  expect(retryHtml).toContain('data-checks-state="retry"');
  expect(retryHtml).toContain("잠시 후 다시 시도해 주세요");
});

test("a verified excerpt is inert text and a legacy excerpt never exposes its body", () => {
  const content = "<img src=x onerror=evil()>\u202E";
  for (const digest_status of ["verified", "legacy_unverified"]) {
    const html = renderToStaticMarkup(<CheckExcerpt data={{digest_status, content, redaction_configured: false}} />);
    expect(html).toContain(copy.redaction);
    expect(html).not.toContain("<img");
    if (digest_status === "verified") {
      expect(html).toContain("&lt;img");
      expect(html).toContain("\\u{202E}");
    } else {
      expect(html).toContain(copy.unverified);
      expect(html).not.toContain("onerror");
    }
  }
});

// Run hook stubs in isolation so static markup uses React's real dispatcher.
function runChecksHooks(scenario: string) {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {checksCopy as copy} from "./frontend/src/i18n/ko";
    import {createChecksClient} from "./frontend/src/checks-client";
    let frame, cursor, currentFrames;
    const frames = new Map();
    const exports = {...react};
    const changed = (previous, deps) => !previous || previous.deps.length !== deps.length || deps.some((value, i) => !Object.is(value, previous.deps[i]));
    mock.module("react", () => ({...exports,
      useCallback: fn => fn,
      useId() {
        const index = cursor++;
        return frame[index] ??= "checks-id-" + frames.size + "-" + index;
      },
      useMemo(fn, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value: fn(), deps};
        return frame[index].value;
      },
      useSyncExternalStore(_subscribe, getSnapshot) {return getSnapshot();},
      useRef(value) {
        const index = cursor++;
        return frame[index] ??= {current: value};
      },
      useState(value) {
        const state = frame, index = cursor++;
        if (!(index in state)) state[index] = value;
        return [state[index], next => {state[index] = typeof next === "function" ? next(state[index]) : next;}];
      },
      useEffect(effect, deps) {
        const index = cursor++, prior = frame[index];
        // Hook callbacks are recreated by this stub, but retain their mounted target.
        if (!prior || deps.some((value, i) => typeof value !== "function" && value !== prior.deps[i])) {
          prior?.cleanup?.();
          frame[index] = {deps, cleanup: effect()};
        }
      },
    }));
    const controls = new Map();
    const labelTargets = new Map();
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((value, i) => walk(value, path + "/" + i)).join("");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const key = path + "/" + node.type.name + ":" + node.key;
        if (!frames.has(key)) frames.set(key, []);
        currentFrames.add(key);
        frame = frames.get(key);
        cursor = 0;
        return walk(node.type(node.props), key);
      }
      const label = walk(node.props.children, path);
      if (node.type === "button") controls.set(label, node.props);
      if (node.type === "label") {
        const children = react.Children.toArray(node.props.children);
        const control = children.find(child => child?.type === "select" || child?.type === "input");
        if (control) controls.set(label, control.props);
        if (node.props.htmlFor) labelTargets.set(node.props.htmlFor, label.trim());
      }
      if (node.type === "select" && node.props.id && labelTargets.has(node.props.id)) {
        controls.set(labelTargets.get(node.props.id), node.props);
      }
      if (node.type === "form") controls.set("form", node.props);
      return label;
    }
    async function draw(app) {
      let page;
      for (let i = 0; i < 3; i++) {
        controls.clear();
        labelTargets.clear();
        currentFrames = new Set();
        page = walk(app, "root");
        for (const [key, state] of frames) if (!currentFrames.has(key)) {
          for (const record of state) record?.cleanup?.();
          frames.delete(key);
        }
        await new Promise(resolve => setImmediate(resolve));
      }
      return page;
    }
    const click = label => {
      const button = controls.get(label);
      assert.ok(button && !button.disabled, label);
      button.onClick();
    };
    const fill = (label, value) => controls.get(label).onChange({target: {value}});
    const submit = () => controls.get("form").onSubmit({preventDefault() {}});
    ${scenario}
  `;
  const child = Bun.spawnSync({cmd: [process.execPath, "--eval", script], cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 5000, stdout: "pipe", stderr: "pipe"});
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
}

test("list and detail stay bound to the selection, while excerpt and estimate require a click", () => {
  runChecksHooks(`
    const {ChecksRuns, ChecksStats} = await import("./frontend/src/checks-view.tsx");
    const calls = [];
    let excerpt = 0;
    let refreshed = false;
    let missingAttempt = false;
    let latePage;
    let holdPage = false;
    let staleCursor = true;
    const client = createChecksClient(async (method, input, signal) => {
      assert.equal(method, "Invoke");
      calls.push(input);
      switch (input.operation) {
        case "runs show":
          if (!input.cli.AttemptID && !missingAttempt) refreshed = true;
          return Response.json({observed_at: "detail-time", data: {
            native_id: "same-slot", ...(missingAttempt ? {} : {attempt_id: refreshed ? "a2" : "a1"}),
            redaction_configured: false, duration_ms: refreshed ? 0 : null, failures: [{id: "f1", signature: "Failure <b>x</b>", file: "/do-not-show"}],
          }});
        case "excerpt":
          if (++excerpt === 2) return Response.json({code: "attempt_mismatch"}, {status: 409});
          return Response.json({data: {digest_status: "verified", attempt_id: input.cli.AttemptID, failure_id: "f1", content: "<b>evidence</b>"}});
        case "runs list":
          if (holdPage) return new Promise(resolve => {latePage = {resolve, signal};});
          if (input.cli.Cursor && staleCursor) {
            staleCursor = false;
            return Response.json({code: "cursor_invalid", class: "refresh"}, {status: 400});
          }
          return Response.json({data: {runs: [{native_id: "page-run"}], skipped_runs: 0}, page: {next_cursor: input.cli.Cursor ? null : "next-page"}});
        case "runs stats":
          return Response.json({data: {observed_terminal_count: 2}});
        case "runs estimate":
          return Response.json({data: {targets: {median: {target_reached: true}}}});
      }
    });
    const target = {workspace: "work", ref: "sibling"};
    const run = {native_id: "same-slot", attempt_id: "a1", liveness: "running"};
    const runs = (selected = target, row = run) => react.createElement(ChecksRuns, {key: selected.ref, client, target: selected,
      snapshot: {state: "current", data: {runs: [row]}, observed_at: "watch-time"}});
    const stats = react.createElement(ChecksStats, {client, target, sibling: true});
    let page = await draw(runs());
    assert.match(page, /watch-time/);
    click("same-slot");
    page = await draw(runs());
    assert.ok(page.includes(copy.redaction) && page.includes(copy.durationUnknown) && page.includes("detail-time") && !page.includes("/do-not-show"));
    assert.deepEqual(calls.map(({operation, worktree_ref, cli}) => [operation, worktree_ref, cli]), [
      ["runs show", "sibling", {RunID: "same-slot", AttemptID: "a1"}],
    ]);
    click(copy.excerpt);
    page = await draw(runs());
    assert.match(page, /evidence/);
    assert.deepEqual(calls.at(-1).cli, {RunID: "same-slot", FindingID: "f1", AttemptID: "a1"});
    click(copy.excerpt);
    page = await draw(runs());
    assert.ok(page.includes(copy.evidenceChanged) && !page.includes("<b>evidence</b>"));
    assert.equal(controls.get(copy.excerpt).disabled, true);
    click(copy.refreshDetail);
    assert.ok((await draw(runs())).includes(copy.duration + "0"));
    assert.deepEqual(calls.at(-1).cli, {RunID: "same-slot"});
    assert.equal(calls.filter(row => row.operation === "excerpt").length, 2);
    click(copy.excerpt);
    await draw(runs());
    assert.equal(calls.at(-1).cli.AttemptID, "a2");
    click(copy.closeDetail);
    missingAttempt = true;
    const legacy = {...run, attempt_id: undefined};
    await draw(runs(target, legacy));
    click("same-slot");
    await draw(runs(target, legacy));
    assert.equal(controls.get(copy.excerpt).disabled, true);
    assert.deepEqual(calls.at(-1).cli, {RunID: "same-slot"});

    fill(copy.scope + " " + copy.all + copy.standalone + copy.scoped, "scoped");
    fill(copy.runId + " ", "query-id");
    await draw(runs());
    submit();
    await draw(runs());
    click(copy.nextRuns);
    await draw(runs());
    assert.deepEqual(calls.at(-1).cli, {Scope: "scoped", IncludeRunning: true, RunID: "query-id", Cursor: "next-page"});
    assert.equal(controls.has(copy.nextRuns), false);
    click(copy.firstRuns);
    await draw(runs());
    assert.deepEqual(calls.at(-1).cli, {Scope: "scoped", IncludeRunning: true, RunID: "query-id"});
    fill(copy.scope + " " + copy.all + copy.standalone + copy.scoped, "standalone");
    await draw(runs());
    assert.equal(controls.get(copy.runId + " ").disabled, true);
    assert.equal(controls.get(copy.runId + " ").value, "");
    assert.equal(controls.has(copy.nextRuns), false);
    holdPage = true;
    submit();
    const other = {...target, ref: "main"};
    await draw(runs(other));
    assert.equal(latePage.signal.aborted, true);
    latePage.resolve(Response.json({data: {runs: [{native_id: "wrong-checkout"}], skipped_runs: 0}, page: {next_cursor: "wrong"}}));
    page = await draw(runs(other));
    assert.ok(!page.includes("wrong-checkout") && !controls.has(copy.nextRuns));

    page = await draw(stats);
    assert.ok(page.includes(copy.workspaceStats) && page.includes(copy.attachedStats));
    assert.equal(controls.get(copy.estimate).disabled, true);
    fill(copy.command + " ", "unit");
    for (const invalid of ["0", "1.2", "86400001"]) {
      fill(copy.elapsed + " ", invalid);
      await draw(stats);
      assert.equal(controls.get(copy.estimate).disabled, true);
    }
    fill(copy.elapsed + " ", "500");
    await draw(stats);
    submit();
    await draw(stats);
    assert.deepEqual(calls.at(-1).cli, {CommandID: "unit"});
    assert.equal(calls.filter(row => row.operation === "runs estimate").length, 0);
    click(copy.estimate);
    assert.ok((await draw(stats)).includes(copy.targetReached));
    assert.deepEqual(calls.at(-1).cli, {CommandID: "unit", ElapsedMillis: 500});
    assert.equal(calls.filter(row => row.operation === "runs estimate").length, 1);
    assert.ok(calls.slice(-2).every(row => !Object.hasOwn(row, "worktree_ref")));
  `);
});

const workspaceHarness = `
    let health = "compatible";
    const query = {...await import("@tanstack/react-query")};
    mock.module("@tanstack/react-query", () => ({...query, useQuery: () => ({
      isSuccess: true, data: {workspaces: [{workspaceId: "work"}]},
    })}));
    const toolHealth = {...await import("./frontend/src/tool-health.ts")};
    mock.module("./frontend/src/tool-health.ts", () => ({...toolHealth, useToolHealth: () => ({
      data: {tools: [{toolId: "gaori", health}]},
    })}));
    globalThis.window = new EventTarget();
    globalThis.document = Object.assign(new EventTarget(), {visibilityState: "visible", hasFocus: () => true});
    const {ChecksView} = await import("./frontend/src/checks-view.tsx");
    const main = "aq:git:worktree:" + "a".repeat(64);
    const sibling = "aq:git:worktree:" + "b".repeat(64);
    const run = native_id => ({native_id, attempt_id: "a1"});
    const streams = [];
    let pendingExcerpt;
    let holdExcerpt = false;
    const excerpt = {data: {attempt_id: "a1", failure_id: "f1", digest_status: "verified", content: "shown excerpt"}};
    const client = createChecksClient(async (method, input, signal) => {
      if (method === "ListWorktrees") return Response.json({workspace: "work", current_worktree_ref: main,
        worktrees: [{worktree_ref: main, branch: "main"}, {worktree_ref: sibling, branch: "sibling"}]});
      if (method === "Focus") return new Response(null, {status: 204});
      if (method === "Watch") {
        let stream;
        const body = new ReadableStream({start(controller) {stream = controller;}});
        const send = frame => stream.enqueue(new TextEncoder().encode(JSON.stringify(frame) + "\\n"));
        const publish = (state, id) => send({
          type: "snapshot", tool: "gaori", source: "gaori.runs", worktree_ref: input.worktree_ref, state,
          ...(id ? {data: {runs: [run(id)]}} : {}),
        });
        streams.push({signal, publish, ref: input.worktree_ref});
        send({type: "ready", subscription: "sub-" + streams.length});
        publish("current", "watch-run");
        return new Response(body, {headers: {"Content-Type": "application/x-ndjson"}});
      }
      switch (input.operation) {
        case "runs list":
          return Response.json({data: {runs: [run("invoke-run")], skipped_runs: 0}, page: {next_cursor: "next-page"}});
        case "runs show":
          return Response.json({data: {...run(input.cli.RunID), failures: [{id: "f1", signature: "test failed"}]}});
        case "excerpt":
          if (holdExcerpt) return new Promise(resolve => {pendingExcerpt = {resolve, signal};});
          return Response.json(excerpt);
      }
    });
    const app = react.createElement(ChecksView, {client, clients: {}, workspace: "work", onWorkspaceChange() {}});
`;

test("an empty Watch snapshot clears the explicit runs list, next page, detail and excerpt", () => {
  runChecksHooks(`${workspaceHarness}
    await draw(app);
    submit();
    await draw(app);
    click("invoke-run");
    await draw(app);
    click(copy.excerpt);
    assert.match(await draw(app), /shown excerpt/);
    assert.ok(controls.has(copy.nextRuns) && controls.has(copy.closeDetail));

    streams[0].publish("empty");
    const empty = await draw(app);
    assert.equal(empty.split(copy.state.empty).length - 1, 2);
    assert.doesNotMatch(empty, /invoke-run|test failed|shown excerpt/);
    for (const label of [copy.list, copy.nextRuns, copy.closeDetail, copy.excerpt]) assert.ok(!controls.has(label));

    streams[0].publish("current", "new-watch-run");
    assert.match(await draw(app), /new-watch-run/);
    assert.ok(!controls.has(copy.nextRuns) && !controls.has(copy.closeDetail));
  `);
});

test("busy tool health preserves the sibling selection, Watch and pending excerpt", () => {
  runChecksHooks(`${workspaceHarness}
    await draw(app);
    click("sibling");
    await draw(app);
    click("watch-run");
    await draw(app);
    holdExcerpt = true;
    click(copy.excerpt);
    await draw(app);
    health = "busy";

    assert.ok((await draw(app)).includes(copy.state.busy));
    assert.equal(controls.get("sibling")["aria-pressed"], true);
    assert.ok(controls.has(copy.closeDetail));
    assert.equal(pendingExcerpt.signal.aborted, false);
    assert.equal(streams.length, 2);
    assert.equal(streams[1].ref, sibling);
    assert.equal(streams[1].signal.aborted, false);
    pendingExcerpt.resolve(Response.json(excerpt));
    assert.match(await draw(app), /shown excerpt/);

    health = "incompatible";
    assert.ok((await draw(app)).includes(copy.state.incompatible));
    assert.equal(streams[1].signal.aborted, true);
    assert.ok(!controls.has(copy.closeDetail));
  `);
});

test("ChecksRuns validates ContextRef strictly client-side and forwards valid public refs", () => {
  runChecksHooks(`
    const {ChecksRuns} = await import("./frontend/src/checks-view.tsx");
    const calls = [];
    const client = createChecksClient(async (method, input) => {
      assert.equal(method, "Invoke");
      calls.push(input);
      return Response.json({
        data: {runs: [{native_id: "ctx-run-1"}], skipped_runs: 0},
        page: {next_cursor: input.cli.Cursor ? null : "ctx-page-2"},
      });
    });
    const target = {workspace: "work", ref: "main"};
    const app = react.createElement(ChecksRuns, {client, target});
    await draw(app);

    // Reject private handle refs and malformed refs with 0 upstream calls.
    const refLabel = copy.contextRef + " ";
    for (const bad of [
      "aq:haepari:lock-request:req-secret-1",
      "aq:git:commit:abc1234",
      "not-a-ref",
      "/Users/secret/path",
    ]) {
      fill(refLabel, bad);
      await draw(app);
      submit();
      const html = await draw(app);
      assert.ok(html.includes(copy.contextRefInvalid), "expected invalid notice for " + bad);
      assert.equal(controls.get(refLabel)["aria-invalid"], true);
      assert.equal(calls.length, 0, "expected 0 upstream calls for " + bad);
    }

    // Valid public ContextRef forwards ContextRef to Invoke and preserves it across pagination.
    const validRef = "aq:podway:session:11111111-1111-4111-8111-111111111111";
    fill(refLabel, "  " + validRef + "  ");
    let page = await draw(app);
    assert.ok(!page.includes(copy.contextRefInvalid));
    submit();
    page = await draw(app);
    assert.ok(page.includes("ctx-run-1"));
    assert.deepEqual(calls.at(-1).cli, {Scope: "all", IncludeRunning: true, ContextRef: validRef});

    click(copy.nextRuns);
    await draw(app);
    assert.deepEqual(calls.at(-1).cli, {Scope: "all", IncludeRunning: true, ContextRef: validRef, Cursor: "ctx-page-2"});

    // Clearing the filter omits ContextRef cleanly.
    fill(refLabel, "");
    await draw(app);
    submit();
    await draw(app);
    assert.deepEqual(calls.at(-1).cli, {Scope: "all", IncludeRunning: true});
    assert.equal(Object.hasOwn(calls.at(-1).cli, "ContextRef"), false);
  `);
});

test("an incompatible attached checkout leaves the healthy sibling selectable", () => {
  runChecksHooks(`${workspaceHarness}
    await draw(app);
    health = "target_incompatible";
    assert.ok((await draw(app)).includes(copy.state.target_incompatible));
    assert.equal(streams[0].signal.aborted, false);
    assert.equal(controls.get("main")["aria-pressed"], true);
    click("sibling");
    assert.match(await draw(app), /watch-run/);
    assert.equal(controls.get("sibling")["aria-pressed"], true);
    assert.equal(streams[1].ref, sibling);
  `);
});
