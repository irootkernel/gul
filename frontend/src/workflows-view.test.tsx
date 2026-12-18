import {expect, test} from "bun:test";
import {fileURLToPath} from "node:url";
import {renderToStaticMarkup} from "react-dom/server";
import {workflowsCopy as copy} from "./i18n/ko";
import {createWorkflowsClient, type Snapshot} from "./workflows-client";
import {ArchiveNotice, ItemRecord, ItemValue, Observation, WorkflowDetail, WorkflowGraph, scopedAttempt} from "./workflows-detail";
import {WorktreeBadge, WorktreeRows} from "./workflows-view";
import type {WorkflowObservation} from "./workflows-watch";

const ref = "aq:git:worktree:" + "a".repeat(64);
const base = "sha256:base";
const digest = "sha256:group";
const scope = {session: "session", revision: "9007199254740993", workspace: "workspace", base, digest, execution: "group", archived: false};
const group = {kind: "group", group_execution_id: "group", definition_digest: digest};
const attempt = {session: scope.session, base_digest: base, node: "build", attempt: "a1", scope: group};
const observe = {
  workspace: scope.workspace, title: "<img src=x onerror=evil()>", base: {digest: base},
  cursor: {session: scope.session, session_revision: scope.revision, goal_revision: 0, selected_group: "group", attempt},
  selection: {definition_digest: digest, execution: "group"}, trace_length: 0, remaining_attempts: "18446744073709551615",
  counters: [{scope: "base", node: "build", attempt_count: 0}, {scope: "group", node: "other"}],
  guidance: {ready: true, action: "GUIDANCE_CANARY"}, mutation_templates: ["MUTATION_CANARY"],
  allowed_actions: ["ACTION_CANARY"], recovery: {action: "RECOVERY_CANARY"},
};
const session = {workspace: scope.workspace, session: scope.session, session_location: "current", session_revision: scope.revision};
const dag = {...session, detail: {definition_digest: digest, scope: group}, graph: {definition_digest: digest, entry: "build",
  nodes: [{id: "build", entry: true}, {id: "next", terminal: true, manual_rework_target: true}],
  edges: [{from: "build", to: "next", effect: "advance", option: "ok"}, {from: "build", effect: "replan", option: "<try-again>"}]}};
const client = createWorkflowsClient(async () => {throw Error("unexpected request");});

test("joined DAG renders textual edges and only overlays matching revision, scope and definition", () => {
  const history = {...session, rows: [
    {attempt, trace_sequence: "9007199254740992", lifecycle: "superseded", validity: "invalid"},
    {attempt, trace_sequence: "9007199254740993", lifecycle: "active", validity: "valid"},
  ]};
  const html = renderToStaticMarkup(<WorkflowGraph dag={dag} observe={observe} attempts={history} />);
  expect(html).toContain('aria-current="step"');
  expect(html).toContain("active");
  expect(html).not.toContain("superseded");
  expect(html).toContain("→");
  expect(html).toContain("replan");
  expect(html).toContain("&lt;try-again&gt;");
  expect(html).toContain(copy.labels.manual_rework_target);
  expect(html).toContain(copy.unobserved);

  for (const changed of [{...dag, session: "different"}, {...dag, session_revision: "9007199254740992"},
    {...dag, detail: {...dag.detail, scope: {...group, group_execution_id: "other"}}},
    {...dag, detail: {...dag.detail, definition_digest: base}}]) {
    const mismatch = renderToStaticMarkup(<WorkflowGraph dag={changed} observe={observe} />);
    expect(mismatch).not.toContain('aria-current="step"');
  }
  const differentAttempt = {...observe, cursor: {...observe.cursor, attempt: {...attempt, base_digest: digest}}};
  expect(renderToStaticMarkup(<WorkflowGraph dag={dag} observe={differentAttempt} />)).not.toContain('aria-current="step"');
  const oldHistory = renderToStaticMarkup(<WorkflowGraph dag={dag} observe={observe} attempts={{...history, session_revision: 1}} />);
  expect(oldHistory).not.toContain("active");
  expect(renderToStaticMarkup(<WorkflowGraph dag={{...dag, session_location: "archived"}} observe={observe} archived />))
    .not.toContain('aria-current="step"');
});

test("observation renders 0 and exact large counters, omits missing counters and ignores guidance", () => {
  const html = renderToStaticMarkup(<Observation observe={observe} />);
  expect(html).toContain("18446744073709551615");
  expect(html).toContain("9007199254740993");
  expect(html).toContain("<span>0</span>");
  expect(html.split(copy.labels.attempt_count)).toHaveLength(2);
  expect(html).toContain("&lt;img");
  expect(html).not.toContain("<img");
  for (const marker of ["GUIDANCE", "MUTATION", "ACTION", "RECOVERY"]) expect(html).not.toContain(marker + "_CANARY");
  expect(html).not.toContain("<button");
});

test("target loss and empty sessions clear the graph and archive remains available", () => {
  for (const state of ["target_missing", "empty"]) {
    const snapshot: Snapshot = {type: "snapshot", ref, state, code: "", cursor: "", observedAt: "now", data: observe, observe, dag};
    const target = {ref, inventory: {workspace: "work", current: ref, rows: [], localIngress: false}};
    const html = renderToStaticMarkup(<WorkflowDetail client={client} target={target} snapshot={snapshot} />);
    expect(html).toContain(copy.state[state]!);
    expect(html).toContain(copy.archive);
    expect(html).not.toContain(copy.graph);
    expect(html).not.toContain("onerror");
  }
});

test("all worktree states and mapped Podway failures stay distinct across siblings", () => {
  for (const [state, label] of Object.entries(copy.state)) {
    const observation = {state} as WorkflowObservation;
    expect(renderToStaticMarkup(<WorktreeBadge observation={observation} />)).toContain(label);
  }
  const observedAt = "2026-12-05T05:00:00Z";
  const fresh: Snapshot = {type: "snapshot", state: "current", ref, observedAt, code: "", cursor: "", data: observe, observe, dag};
  const other = ref.replace(/a+$/, "b".repeat(64));
  const visible = [{ref, branch: "main", head: "", primary: true, detached: false},
    {ref: other, branch: "", head: "abcdef123456abcdef", primary: false, detached: true}];
  const labels = ["워크트리 상태를 읽을 수 없음", "워크트리 비호환", "다른 Podway 릴리스에서 기록된 워크트리", "레거시", "사용 중", "유지보수 중"];
  expect(Object.values(copy.errors)).toEqual(labels);
  Object.keys(copy.errors).forEach((code, i) => {
    const observations = new Map<string, WorkflowObservation>([[ref, fresh], [other, {...fresh, ref: other, state: "stale", code}]]);
    const markup = renderToStaticMarkup(<WorktreeRows visible={visible} selected={ref} observations={observations} enabled select={() => {}} />);
    expect(markup).toContain(labels[i]!);
    expect(markup).toContain(copy.state.current!);
    expect(markup).toContain("2026-12-05 05:00:00 UTC");
    expect(markup).toContain('dateTime="2026-12-05T05:00:00.000Z"');
    expect(markup).toContain("abcdef123456");
    expect(markup).not.toContain("abcdef123456abcdef");
    expect(markup).toContain(copy.detached);
    expect(markup).toContain(copy.primary);
  });
});

test("archive notices honor pre-PANEL 255/256/257 and explicit truncation", () => {
  for (const [count, truncated, notice] of [
    [255, false, ""], [256, false, copy.archiveCap], [257, false, copy.archiveTruncated],
    [255, true, copy.archiveTruncated], [256, true, copy.archiveTruncated], ["18446744073709551615", false, copy.archiveTruncated],
  ] as const) {
    const html = renderToStaticMarkup(<ArchiveNotice data={{count, truncated}} />);
    expect(html).toContain(String(count));
    if (notice) expect(html).toContain(notice);
    else expect(html).not.toContain('role="status"');
  }
});

test("opening an archive row reads its summary, then each graph or trace click issues one Invoke", () => {
  // Isolate the hook stubs from the static markup tests in this process.
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {workflowsCopy as copy} from "./frontend/src/i18n/ko";
    import {archivePageSchema, createWorkflowsClient} from "./frontend/src/workflows-client";
    const frames = new Map(), buttons = new Map();
    let frame, cursor;
    const exports = {...react};
    mock.module("react", () => ({...exports,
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
        if (!prior || deps.some((dep, i) => dep !== prior.deps[i])) {
          prior?.cleanup?.();
          frame[index] = {deps, cleanup: effect()};
        }
      },
    }));
    const {WorkflowDetail} = await import("./frontend/src/workflows-detail.tsx");
    const archive = {session_id: "saved", session_revision: 2, task_title: "Saved workflow"};
    const session = {workspace: "work", session: "saved", session_revision: 2, session_location: "archived"};
    const calls = [];
    const pageCalls = [];
    const token = "p".repeat(43);
    let rejectPage = true;
    const client = createWorkflowsClient(async (operation, input) => {
      assert.equal(operation, "Invoke");
      if (input.operation === "archive list" && input.worktree_ref !== "ref") {
        pageCalls.push([input.worktree_ref, input.cli?.Cursor]);
        if (input.cli?.Cursor && rejectPage) return Response.json({code: "REQUEST_INVALID"}, {status: 400});
        const continued = Boolean(input.cli?.Cursor);
        return Response.json({
          data: {schema: archivePageSchema, total: 300, truncated: !continued, sessions: [continued ? {...archive, task_title: "Last archive"} : archive]},
          ...(continued ? {} : {page: {next_cursor: token}}),
        });
      }
      calls.push(input.operation);
      const results = {
        "archive list": {schema: "podway.session-archive-list-result/v2", count: 1, truncated: false, sessions: [archive]},
        "archive show": {archive, disposition: {reason: "Retained evidence"},
          observation: {workspace: "work", title: archive.task_title, cursor: {session: "saved", session_revision: 2}, base: {digest: "sha256:base"}}},
        "history dag": {...session, detail: {scope: {kind: "base"}, definition_digest: "sha256:base"},
          graph: {definition_digest: "sha256:base", nodes: [{id: "archived-node"}], edges: []}},
        "history attempts": {...session, total: 0, truncated: false, rows: []},
      };
      return Response.json({data: results[input.operation]});
    });
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((value, i) => walk(value, path + "/" + i)).join("");
      if (typeof node === "string") return node;
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const key = path + "/" + node.type.name + ":" + node.key;
        if (!frames.has(key)) frames.set(key, []);
        frame = frames.get(key);
        cursor = 0;
        return walk(node.type(node.props), key);
      }
      const label = walk(node.props.children, path);
      if (node.type === "button") buttons.set(label, node.props.onClick);
      return label;
    }
    const app = ref => react.createElement(WorkflowDetail, {client, target: {ref, inventory: {workspace: "work"}}});
    async function draw(ref = "ref") {
      let page;
      for (let i = 0; i < 3; i++) {
        buttons.clear();
        page = walk(app(ref), "root");
        await new Promise(resolve => setImmediate(resolve));
      }
      return page;
    }
    await draw();
    buttons.get(copy.archive)();
    await draw();
    assert.deepEqual(calls, ["archive list"]);
    buttons.get(archive.task_title)();
    assert.match(await draw(), /Retained evidence/);
    assert.deepEqual(calls, ["archive list", "archive show"]);
    buttons.get(copy.graph)();
    assert.match(await draw(), /archived-node/);
    assert.deepEqual(calls, ["archive list", "archive show", "history dag"]);
    buttons.get(copy.trace)();
    await draw();
    assert.deepEqual(calls, ["archive list", "archive show", "history dag", "history attempts"]);
    let page = await draw("panel");
    assert.doesNotMatch(page, /256/);
    buttons.get(copy.archiveNext)();
    await draw("panel");
    assert(!buttons.has(copy.archiveNext));
    buttons.get(copy.archiveRestart)();
    await draw("panel");
    rejectPage = false;
    buttons.get(copy.archiveNext)();
    page = await draw("panel");
    assert.match(page, /Last archive/);
    assert.doesNotMatch(page, /256/);
    assert(!buttons.has(copy.archiveNext));
    await draw("another");
    assert.deepEqual(pageCalls, [["panel", undefined], ["panel", token], ["panel", undefined], ["panel", token], ["another", undefined]]);
  `;
  const child = Bun.spawnSync({cmd: [process.execPath, "--eval", script], cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 5_000, stdout: "pipe", stderr: "pipe"});
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
});

test("item metadata remains visible without a local detail control and opened values are escaped", async () => {
  const cli = scopedAttempt(scope, attempt);
  expect(cli).toEqual({SessionID: scope.session, Attempt: {BaseDigest: base, Node: "build", AttemptID: "a1", GroupExecutionID: "group", GroupDigest: digest}});
  expect(scopedAttempt({...scope, archived: true}, attempt)).toMatchObject({Archived: true, SessionID: scope.session});
  expect(scopedAttempt(scope, {...attempt, scope: {kind: "base"}})).toBeUndefined();
  const item = {item: "result <b>", item_type: "text", revision: "9007199254740993", recorded: true, value: "PRIVATE"};
  for (const localIngress of [undefined, false, true]) {
    const client = createWorkflowsClient(async () => Response.json({workspace: "work", current_worktree_ref: ref,
      worktrees: [{worktree_ref: ref}], local_ingress: localIngress}));
    const inventory = await client.list("work", new AbortController().signal);
    const html = renderToStaticMarkup(<ItemRecord reader={{client, target: {inventory, ref}}}
      scope={scope} cli={cli} item={item} />);
    expect(html.includes(copy.showRecord)).toBe(localIngress === true);
    expect(html).toContain("result &lt;b&gt;");
    expect(html).toContain("9007199254740993");
    expect(html).not.toContain("PRIVATE");
  }
  const rendered = renderToStaticMarkup(<ItemValue data={{detail: {item: "result", item_revision: 1, recorded: true},
    data: "<a href=bad>proof</a>", total: 21, truncated: false, recovery: "HIDDEN"}} />);
  expect(rendered).toContain("&lt;a href=bad&gt;proof&lt;/a&gt;");
  expect(rendered).not.toContain("<a ");
  expect(rendered).not.toContain("HIDDEN");
});

test("Mac-local item detail renders structured values as escaped text", () => {
  for (const [value, expected] of [
    [0, "0"], [false, "false"], ["9007199254740993", "9007199254740993"],
    [["approve", "<reject>"], '[&quot;approve&quot;,&quot;&lt;reject&gt;&quot;]'],
    [{choice: "<script>", count: 2}, '{&quot;choice&quot;:&quot;&lt;script&gt;&quot;,&quot;count&quot;:2}'],
  ] as const) {
    const html = renderToStaticMarkup(<ItemValue data={{data: value}} />);
    expect(html).toContain(`<pre class="workflows-item"><span>${expected}</span></pre>`);
  }
  expect(renderToStaticMarkup(<ItemValue data={{data: null}} />)).not.toContain("<pre");
});
