import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {runCockpitView} from "../browser/cockpit-view-fixture";
import {DocsSyncObservation} from "./docs-sync-view";
import {docsSyncCopy as copy} from "./i18n/ko";
import type {SanhoRead} from "./platform/library-transport";

const observed_at = "2026-12-08T01:02:00Z";
const observation = (read: SanhoRead, data: Record<string, unknown>) =>
  renderToStaticMarkup(<DocsSyncObservation read={read} result={{state: "current", data, observed_at}} />);

test("Sanho status only renders reported canonical, relation and local values", () => {
  const result = (known: boolean) => observation({operation: "status"}, {
    base: known ? {commit: "base-commit"} : null,
    canonical: {empty: !known, fetched_ever: known, head: "canonical-head", data_age_seconds: 42},
    relation: {known, behind: 0, ahead: 2}, publication: {known, pending: false},
    sync_preview: {known, clean: false, conflicts: ["sync-conflict"]}, working_copy: {known, docs_clean: true}, siblings: [],
  });
  expect(result(false)).toContain(copy.noBase);
  expect(result(false)).toContain(copy.noneReported);
  expect(result(true)).toContain("base-commit");
  expect(result(true)).toContain(observed_at);
  for (const value of ["canonical-head", copy.age, copy.behind, copy.ahead, copy.noPending, copy.syncPreview, "sync-conflict", copy.workingCopy]) {
    expect(result(true)).toContain(value);
    expect(result(false)).not.toContain(value);
  }
  expect(result(true)).toContain(`<dt>${copy.behind}</dt><dd>0</dd>`);
  expect(result(true)).toContain(`<dt>${copy.syncPreview}</dt><dd><span>충돌 있음</span></dd>`);
  expect(result(true)).toContain(`<dt>${copy.workingCopy}</dt><dd><span>변경 없음</span></dd>`);
  const cleanPreview = observation({operation: "status"}, {
    sync_preview: {known: true, clean: true}, working_copy: {known: true, docs_clean: false},
  });
  expect(cleanPreview).toContain(`<dt>${copy.syncPreview}</dt><dd><span>충돌 없음</span></dd>`);
  expect(cleanPreview).toContain(`<dt>${copy.workingCopy}</dt><dd><span>변경 있음</span></dd>`);
});

test("Sanho status checks each local validity flag independently", () => {
  const fields = [
    ["publication", {pending: true}, copy.publication], ["sync_preview", {clean: true}, copy.syncPreview],
    ["working_copy", {docs_clean: false}, copy.workingCopy],
  ] as const;
  for (const [visible] of fields) {
    const html = observation({operation: "status"}, Object.fromEntries(fields.map(([key, value]) =>
      [key, {...value, known: key === visible}])));
    for (const [key, , label] of fields) expect(html.includes(label)).toBe(key === visible);
  }
});

test("Sanho shows blocked previews, nullable log sources and structured inspection as inert text", () => {
  const hostile = "<img src=x onerror=evil()>\u001b\u202e";
  const preview = observation({operation: "preview"}, {blocked: true, verdict: "blocked_by_conflicts", conflicts: [hostile],
    canonical: {empty: true, head: "hide-head", fetched_ever: false, data_age_seconds: 91}});
  expect(preview).toContain(copy.blocked);
  expect(preview).toContain("blocked_by_conflicts");
  expect(preview).not.toContain("hide-head");
  expect(preview).not.toContain(copy.age);
  const entries = Array.from({length: 51}, (_, i) => ({commit: `docs-${i}`, subject: hostile,
    source: i === 0 ? null : {application_commit: "application-commit"}}));
  const log = observation({operation: "log", cli: {Limit: 50}}, {fetched_ever: false, data_age_seconds: 123, entries});
  expect(log).toContain(copy.logCap(50));
  expect(log).toContain("docs-0");
  expect(log).toContain("docs-49");
  expect(log).not.toContain("docs-50");
  expect(log).toContain("application-commit");
  expect(log).not.toContain(copy.age);
  expect(observation({operation: "log", cli: {Limit: 50}}, {fetched_ever: true, data_age_seconds: 0, entries: []})).toContain(copy.age);
  const inspect = observation({operation: "sync --inspect"}, {
    state: "in_progress", note: {entry_head: "entry", target: {commit: "target-commit"}}, checks: [{reason: hostile}],
    comparison: {expected_tree: "expected-tree", actual_tree: "actual-tree", allowed_changes: ["docs.md"]},
    continuation: {ready: false, recovery_id: "recovery", reason: hostile},
  });
  for (const value of ["in_progress", "target-commit", "expected-tree", "actual-tree", "docs.md", copy.inspect.notReady, "recovery"]) {
    expect(inspect).toContain(value);
  }
  for (const html of [preview, log, inspect]) {
    expect(html).toContain("&lt;img");
    expect(html).toContain("\\u{001B}\\u{202E}");
    expect(html).not.toContain("<img");
  }
});

test("Docs sync lists the selected workspace, preserves results on errors, and only invokes on clicks", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const calls = [], health = [];
    const clients = {settings: {async listTools(input) {
      health.push(input);
      return {tools: [{toolId: "sanho", health: "compatible"}]};
    }}};
    let late, failure, hold = false, empty = false;
    const client = createDocsSyncClient(async (method, input, signal) => {
      calls.push({method, input});
      if (method === "ListWorktrees") return Response.json({workspace: input.workspace, current_worktree_ref: ref("a"), worktrees: [
        {worktree_ref: ref("b"), branch: "<branch>\\u001b\\u202e"}, {worktree_ref: ref("a"), branch: "primary"},
      ]});
      assert.equal(method, "Invoke");
      if (hold) return new Promise(resolve => {late = {resolve, signal};});
      if (failure) return Response.json({code: failure[1]}, {status: failure[0]});
      if (empty) return Response.json({state: "empty"});
      return Response.json({data: {base: {commit: "base-at-" + input.workspace}, entries: []}, observed_at: observed("01")});
    });
    let workspace = "work";
    const app = () => react.createElement(DocsSyncView, {client, clients, workspace, onWorkspaceChange: value => {workspace = value;}});
    let page = await draw(app());
    assert.ok(page.includes("<branch>\\\\u{001B}\\\\u{202E}"), page);
    assert.deepEqual(calls, [{method: "ListWorktrees", input: {tool: "sanho", workspace: "work"}}]);
    assert.deepEqual(health, [{toolId: "sanho", workspaceId: "work"}]);
    assert.equal(controls.get(worktrees.worktrees).value, ref("a"));
    pulse();
    await draw(app());
    assert.equal(calls.length, 1);
    assert.equal(health.length, 1);
    click(toolRegistryCopy.retry);
    await draw(app());
    assert.equal(health.length, 2);
    assert.equal(calls.length, 1);

    for (const [operation, label] of Object.entries(docs.reads)) {
      const previous = calls.length;
      click(label);
      await draw(app());
      assert.deepEqual(calls.slice(previous), [{method: "Invoke", input: {tool: "sanho", workspace: "work", worktree_ref: ref("a"),
        operation, ...(operation === "log" ? {cli: {Limit: 50}} : {})}}]);
    }
    click(docs.refresh);
    await draw(app());
    assert.equal(calls.at(-1).input.operation, "sync --inspect");
    click(docs.reads.status);
    await draw(app());
    for (const [status, code, message] of [
      [400, "invalid_request", docs.errors.invalid], [403, "denied", docs.errors.denied],
      [409, "incompatible", docs.errors.incompatible], [502, "v1_workspace", docs.errors.v1Workspace],
      [502, "registry_lock_timeout", docs.errors.registryLock], [502, "output_overflow", docs.errors.overflow],
      [502, "native_error", docs.errors.upstream], [503, "unavailable", docs.errors.unavailable],
    ]) {
      failure = [status, code];
      const previous = calls.length;
      click(docs.reads.preview);
      page = await draw(app());
      assert.ok(page.includes(message) && page.includes("base-at-work") && page.includes(observed("01")), page);
      assert.equal(calls.length, previous + 1);
    }
    failure = undefined;
    hold = true;
    click(docs.reads.log);
    select(worktrees.worktrees, ref("b"));
    await draw(app());
    assert.equal(late.signal.aborted, true);
    late.resolve(Response.json({observed_at: observed("09"), data: {entries: [{subject: "stale log"}]}}));
    hold = false;
    page = await draw(app());
    assert.ok(!page.includes("stale log") && !page.includes(observed("09")), page);
    click(docs.refreshWorktrees);
    await draw(app());
    assert.equal(controls.get(worktrees.worktrees).value, ref("b"));
    assert.equal(calls.at(-1).method, "ListWorktrees");
    empty = true;
    click(docs.reads.status);
    assert.ok((await draw(app())).includes(docs.empty));
    assert.equal(calls.at(-1).input.worktree_ref, ref("b"));

    const previous = calls.length;
    select(worktrees.workspace, "other");
    page = await draw(app());
    assert.equal(workspace, "other");
    assert.deepEqual(calls.slice(previous), [{method: "ListWorktrees", input: {tool: "sanho", workspace: "other"}}]);
    assert.deepEqual(health.at(-1), {toolId: "sanho", workspaceId: "other"});
    assert.ok(!page.includes(docs.empty));
    workspace = "hidden";
    assert.ok((await draw(app())).includes(worktrees.reattach));
    assert.equal(calls.length, previous + 1);
  `);
});

test("Docs sync can read a healthy sibling when the attached worktree is incompatible", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const calls = [];
    const clients = {settings: {async listTools() {
      return {tools: [{toolId: "sanho", health: "target_incompatible"}]};
    }}};
    const client = createDocsSyncClient(async (method, input) => {
      if (method === "ListWorktrees") return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [
        {worktree_ref: ref("a"), primary: true, branch: "legacy"}, {worktree_ref: ref("b"), branch: "healthy"},
      ]});
      calls.push(input.worktree_ref);
      if (input.worktree_ref === ref("a")) return Response.json({code: "v1_workspace"}, {status: 502});
      return Response.json({data: {base: {commit: "healthy-sibling"}}, observed_at: observed("02")});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    assert.ok((await draw(app)).includes(manualToolCopy.target_incompatible));
    click(docs.reads.status);
    assert.ok((await draw(app)).includes(docs.errors.v1Workspace));
    select(worktrees.worktrees, ref("b"));
    await draw(app);
    click(docs.reads.status);
    assert.ok((await draw(app)).includes("healthy-sibling"));
    assert.deepEqual(calls, [ref("a"), ref("b")]);
  `);
});

test("Docs sync refresh repeats the displayed status after a failed preview", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const calls = [];
    const clients = {settings: {async listTools() {return {tools: [{toolId: "sanho", health: "compatible"}]};}}};
    const client = createDocsSyncClient(async (method, input) => {
      if (method === "ListWorktrees") return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [{worktree_ref: ref("a")}]});
      calls.push(input.operation);
      if (input.operation === "preview") return Response.json({code: "unavailable"}, {status: 503});
      return Response.json({data: {base: {commit: "base"}}, observed_at: observed(calls.length === 1 ? "01" : "03")});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    await draw(app);
    click(docs.reads.status);
    assert.ok((await draw(app)).includes(observed("01")));
    click(docs.reads.preview);
    const failed = await draw(app);
    assert.ok(failed.includes(docs.errors.unavailable) && failed.includes(observed("01")));
    click(docs.refresh);
    assert.ok((await draw(app)).includes(observed("03")));
    assert.deepEqual(calls, ["status", "preview", "status"]);
  `);
});
