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
  expect(result(true)).toContain("2026-12-08 01:02:00 UTC");
  expect(result(true)).toContain('dateTime="2026-12-08T01:02:00.000Z"');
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

test("Sanho status surfaces all four siblings_status wire shapes and escapes unknown reasons", () => {
  const healthy = observation({operation: "status"}, {
    siblings: [], siblings_status: {known: true, reason: null},
  });
  expect(healthy).toContain(copy.noneReported);
  expect(healthy).not.toContain(copy.siblingsUnavailable);
  expect(healthy).not.toContain(copy.siblingsNotice);

  const backup = observation({operation: "status"}, {
    siblings: [], siblings_status: {known: true, reason: "registry_backup"},
  });
  expect(backup).toContain(copy.siblingsNotice);
  expect(backup).toContain(copy.siblingsReasons.registry_backup!);
  expect(backup).toContain(copy.noneReported);

  const unreadable = observation({operation: "status"}, {
    siblings: [], siblings_status: {known: false, reason: "registry_unreadable"},
  });
  expect(unreadable).toContain(copy.siblingsUnavailable);
  expect(unreadable).toContain(copy.siblingsReasons.registry_unreadable!);
  expect(unreadable).not.toContain(copy.noneReported);

  const lockTimeout = observation({operation: "status"}, {
    siblings: [], siblings_status: {known: false, reason: "registry_lock_timeout"},
  });
  expect(lockTimeout).toContain(copy.siblingsUnavailable);
  expect(lockTimeout).toContain(copy.siblingsReasons.registry_lock_timeout!);
  expect(lockTimeout).not.toContain(copy.noneReported);

  const hostile = observation({operation: "status"}, {
    siblings: [], siblings_status: {known: false, reason: "<script>alert(1)</script>"},
  });
  expect(hostile).toContain(copy.siblingsUnavailable);
  expect(hostile).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
  expect(hostile).not.toContain("<script>");
  expect(hostile).not.toContain(copy.noneReported);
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
      assert.ok(page.includes(message) && page.includes("base-at-work") && page.includes(observedUtc("01")), page);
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
    assert.ok(!page.includes("stale log") && !page.includes(observedUtc("09")), page);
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
    assert.ok((await draw(app)).includes(observedUtc("01")));
    click(docs.reads.preview);
    const failed = await draw(app);
    assert.ok(failed.includes(docs.errors.unavailable) && failed.includes(observedUtc("01")));
    click(docs.refresh);
    assert.ok((await draw(app)).includes(observedUtc("03")));
    assert.deepEqual(calls, ["status", "preview", "status"]);
  `);
});

test("Docs sync opens Watch only when pollingEnabled is true and keeps explicit log view intact", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const calls = [], focusCalls = [];
    const encoder = new TextEncoder();
    let controller;
    const clients = {settings: {async listTools() {
      return {tools: [{toolId: "sanho", health: "compatible", pollingEnabled: true}]};
    }}};
    const client = createDocsSyncClient(async (method, input) => {
      calls.push({method, input});
      if (method === "ListWorktrees") {
        return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [
          {worktree_ref: ref("a"), primary: true, branch: "main"},
          {worktree_ref: ref("b"), branch: "feat"},
        ]});
      }
      if (method === "Watch") {
        const stream = new ReadableStream({
          start(c) {
            controller = c;
            c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "sub-1"}) + "\\n"));
            c.enqueue(encoder.encode(JSON.stringify({
              type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
              state: "current", observed_at: observed("10"), cursor: "b.1",
              data: {base: {commit: "polled-base-1"}, siblings: [], siblings_status: {known: true, reason: "registry_backup"}},
            }) + "\\n"));
          },
        });
        return new Response(stream, {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") {
        focusCalls.push(input);
        return new Response(null, {status: 204});
      }
      if (method === "Invoke" && input.operation === "log") {
        return Response.json({observed_at: observed("11"), data: {entries: [{commit: "log-1", subject: "explicit-log-entry"}]}});
      }
      return Response.json({observed_at: observed("12"), data: {base: {commit: "explicit-status"}}});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    let page = await draw(app);
    assert.ok(calls.some(c => c.method === "Watch" && c.input.tool === "sanho" && c.input.worktree_ref === ref("a")), JSON.stringify(calls));
    assert.ok(page.includes("polled-base-1"), page);
    assert.ok(page.includes(docs.siblingsReasons.registry_backup), page);

    // Clicking log switches to explicit log view; a subsequent background status frame must NOT clobber it!
    click(docs.reads.log);
    page = await draw(app);
    assert.ok(page.includes("explicit-log-entry"), page);
    controller.enqueue(encoder.encode(JSON.stringify({
      type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
      state: "current", observed_at: observed("15"), cursor: "b.2",
      data: {base: {commit: "polled-base-2"}, siblings: [], siblings_status: {known: false, reason: "registry_unreadable"}},
    }) + "\\n"));
    page = await draw(app);
    assert.ok(page.includes("explicit-log-entry"), page);
    assert.ok(!page.includes("polled-base-2"), page);

    // Switching back to explicit status (observed 12) keeps the newer polled-base-2 (observed 15),
    // and a newer polled empty snapshot (observed 20) supersedes both.
    click(docs.reads.status);
    page = await draw(app);
    assert.ok(page.includes("polled-base-2") && !page.includes("explicit-status"), page);
    controller.enqueue(encoder.encode(JSON.stringify({
      type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
      state: "empty", observed_at: observed("20"), cursor: "b.3",
    }) + "\\n"));
    page = await draw(app);
    assert.ok(page.includes(docs.empty), page);
    assert.ok(!page.includes("explicit-status"), page);
    assert.ok(!page.includes("polled-base-2"), page);
    controller.close();
  `);
});

test("Docs sync clears older poll warning on newer explicit status and shows newer poll warning after explicit status", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const encoder = new TextEncoder();
    let controller;
    const clients = {settings: {async listTools() {
      return {tools: [{toolId: "sanho", health: "compatible", pollingEnabled: true}]};
    }}};
    const client = createDocsSyncClient(async (method) => {
      if (method === "ListWorktrees") {
        return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [
          {worktree_ref: ref("a"), primary: true, branch: "main"},
          {worktree_ref: ref("b"), branch: "feat"},
        ]});
      }
      if (method === "Watch") {
        const stream = new ReadableStream({
          start(c) {
            controller = c;
            c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "sub-2"}) + "\\n"));
            c.enqueue(encoder.encode(JSON.stringify({
              type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
              state: "stale", observed_at: observed("10"), cursor: "b.1",
              data: {base: {commit: "stale-base"}},
              error: {code: "registry_lock_timeout", class: "retry", retryable: true},
            }) + "\\n"));
            c.enqueue(encoder.encode(JSON.stringify({
              type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("b"),
              state: "current", observed_at: observed("11"), cursor: "b.2",
              data: {base: {commit: "cached-b-base"}},
            }) + "\\n"));
          },
        });
        return new Response(stream, {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      return Response.json({observed_at: observed("15"), data: {base: {commit: "fresh-explicit-base"}}});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    let page = await draw(app);
    assert.ok(page.includes(docs.errors.registryLock), page);
    assert.ok(page.includes("stale-base"), page);

    // Order 1 (poll-fail -> explicit-ok): explicit status clears the older poll warning banner!
    click(docs.reads.status);
    page = await draw(app);
    assert.ok(page.includes("fresh-explicit-base"), page);
    assert.ok(!page.includes(docs.errors.registryLock), page);

    // Order 2 (explicit-ok -> poll-fail): a subsequent stale poll failure carrying OLD observed("10")
    // MUST still surface its warning banner (monotonic arrival sequence)!
    controller.enqueue(encoder.encode(JSON.stringify({
      type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
      state: "stale", observed_at: observed("10"), cursor: "b.3",
      data: {base: {commit: "stale-base"}},
      error: {code: "registry_lock_timeout", class: "retry", retryable: true},
    }) + "\\n"));
    page = await draw(app);
    assert.ok(page.includes(docs.errors.registryLock), page);
    assert.ok(page.includes("fresh-explicit-base"), page);
    controller.close();
  `);
});

test("Docs sync preserves already-polled worktree observations across worktree switches", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const encoder = new TextEncoder();
    let watchOpens = 0;
    const controllers = [];
    const clients = {settings: {async listTools() {
      return {tools: [{toolId: "sanho", health: "compatible", pollingEnabled: true}]};
    }}};
    const client = createDocsSyncClient(async (method) => {
      if (method === "ListWorktrees") {
        return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [
          {worktree_ref: ref("a"), primary: true, branch: "main"},
          {worktree_ref: ref("b"), branch: "feat"},
        ]});
      }
      if (method === "Watch") {
        watchOpens++;
        const openNo = watchOpens;
        return new Response(new ReadableStream({
          start(c) {
            controllers.push(c);
            c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "sub-" + openNo}) + "\\n"));
            if (openNo === 1) {
              c.enqueue(encoder.encode(JSON.stringify({
                type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
                state: "current", observed_at: observed("10"), cursor: "b.1",
                data: {base: {commit: "main-base"}},
              }) + "\\n"));
              c.enqueue(encoder.encode(JSON.stringify({
                type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("b"),
                state: "current", observed_at: observed("10"), cursor: "b.2",
                data: {base: {commit: "feat-base"}},
              }) + "\\n"));
            }
          },
        }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      return Response.json({state: "empty"});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    let page = await draw(app);
    assert.ok(page.includes("main-base"), page);

    // Switch worktree to feat: the already-polled feat-base observation stays visible immediately!
    select(worktrees.worktrees, ref("b"));
    page = await draw(app);
    assert.equal(watchOpens, 2);
    assert.ok(page.includes("feat-base"), page);
    assert.ok(!page.includes(docs.pollStates.resync), page);

    // Clicking explicit status returning empty (not_in_workspace) MUST supersede the older polled feat-base!
    click(docs.reads.status);
    page = await draw(app);
    assert.ok(page.includes(docs.empty), page);
    assert.ok(!page.includes("feat-base"), page);

    // A genuinely newer live polled current snapshot supersedes the explicit empty!
    controllers[1].enqueue(encoder.encode(JSON.stringify({
      type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("b"),
      state: "current", observed_at: observed("20"), cursor: "b.3",
      data: {base: {commit: "feat-restored"}},
    }) + "\\n"));
    page = await draw(app);
    assert.ok(page.includes("feat-restored"), page);
    for (const c of controllers) { try { c.close(); } catch {} }
  `);
});

test("Docs sync Retry button restarts a Watch stopped by incompatible while pollingEnabled stays true", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const encoder = new TextEncoder();
    let watchOpens = 0;
    const controllers = [];
    const clients = {settings: {async listTools() {
      return {tools: [{toolId: "sanho", health: "compatible", pollingEnabled: true}]};
    }}};
    const client = createDocsSyncClient(async (method) => {
      if (method === "ListWorktrees") {
        return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [
          {worktree_ref: ref("a"), primary: true, branch: "main"},
        ]});
      }
      if (method === "Watch") {
        watchOpens++;
        const openNo = watchOpens;
        return new Response(new ReadableStream({
          start(c) {
            controllers.push(c);
            c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "sub-" + openNo}) + "\\n"));
            if (openNo === 1) {
              c.enqueue(encoder.encode(JSON.stringify({type: "incompatible", tool: "sanho", source: "sanho.status"}) + "\\n"));
              c.close();
            } else {
              c.enqueue(encoder.encode(JSON.stringify({
                type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: ref("a"),
                state: "current", observed_at: observed("25"), cursor: "b.2",
                data: {base: {commit: "restarted-after-retry"}},
              }) + "\\n"));
            }
          },
        }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      return Response.json({state: "empty"});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    let page = await draw(app);
    assert.equal(watchOpens, 1);
    assert.ok(page.includes(docs.pollStates.incompatible), page);

    // Clicking Retry while health stays compatible/pollingEnabled=true MUST restart Watch and clear the banner!
    const {toolRegistryCopy} = await import("./frontend/src/i18n/ko.ts");
    click(toolRegistryCopy.retry);
    page = await draw(app);
    assert.equal(watchOpens, 2);
    assert.ok(page.includes("restarted-after-retry"), page);
    assert.ok(!page.includes(docs.pollStates.incompatible), page);
    for (const c of controllers) { try { c.close(); } catch {} }
  `);
});

test("R16: retrying Docs sync inventory clears stale HTTP 503 errorMeta on subsequent plain network failure", () => {
  runCockpitView(`
    const {DocsSyncView} = await import("./frontend/src/docs-sync-view.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const {docsSyncCopy} = await import("./frontend/src/i18n/ko.ts");
    let attempt = 0;
    const clients = {settings: {async listTools() {
      return {tools: [{toolId: "sanho", health: "compatible", pollingEnabled: false}]};
    }}};
    const client = createDocsSyncClient(async (method) => {
      if (method === "ListWorktrees") {
        attempt++;
        if (attempt === 1) {
          return Response.json(
            {code: "unavailable", class: "unavailable", retryable: true},
            {status: 503, headers: {"X-Gul-Request-Id": "55555555-6666-7777-8888-999999999999"}},
          );
        }
        throw new TypeError("offline");
      }
      return Response.json({state: "empty"});
    });
    const app = react.createElement(DocsSyncView, {client, clients, workspace: "work", onWorkspaceChange() {}});
    let page = await draw(app);
    assert.ok(page.includes("55555555-6666-7777-8888-999999999999") && page.includes("503"), page);

    click(docsSyncCopy.refreshWorktrees);
    page = await draw(app);
    assert.equal(attempt, 2);
    assert.ok(!page.includes("55555555-6666-7777-8888-999999999999"), page);
    assert.ok(!page.includes("503"), page);
  `);
});
