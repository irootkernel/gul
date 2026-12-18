import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";

function runInteractiveMemos(scenario: string) {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    const frames = new Map();
    let frame, cursor, seen, effects, idCounter = 0;
    const changed = (previous, deps) => !previous || previous.deps.length !== deps.length || deps.some((value, i) => !Object.is(value, previous.deps[i]));
    const exports = {...react};
    const hooks = {...exports,
      useId() {
        const index = cursor++;
        if (!(index in frame)) frame[index] = "mid-" + (++idCounter);
        return frame[index];
      },
      useMemo(factory, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value: factory(), deps};
        return frame[index].value;
      },
      useCallback(value, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value, deps};
        return frame[index].value;
      },
      useRef(value) {return frame[cursor++] ??= {current: value};},
      useState(value) {
        const store = frame, index = cursor++;
        if (!(index in store)) store[index] = typeof value === "function" ? value() : value;
        return [store[index], next => {store[index] = typeof next === "function" ? next(store[index]) : next;}];
      },
      useEffect(effect, deps) {
        const store = frame, index = cursor++, prior = store[index];
        if (!changed(prior, deps)) return;
        effects.push(() => {
          prior?.cleanup?.();
          const cleanup = effect();
          store[index] = {cleanup, deps};
        });
      },
      useSyncExternalStore(_subscribe, getSnapshot) {return getSnapshot();},
    };
    mock.module("react", () => hooks);
    const sessionMap = new Map();
    const sessionStorageMock = {
      getItem(k) { return sessionMap.has(k) ? sessionMap.get(k) : null; },
      setItem(k, v) { sessionMap.set(k, String(v)); },
      removeItem(k) { sessionMap.delete(k); },
      clear() { sessionMap.clear(); },
    };
    globalThis.sessionStorage = sessionStorageMock;
    globalThis.window = Object.assign(new EventTarget(), {
      sessionStorage: sessionStorageMock,
      matchMedia: () => ({matches: true, addEventListener() {}, removeEventListener() {}}),
    });
    globalThis.document = Object.assign(new EventTarget(), {
      visibilityState: "visible",
      hasFocus: () => true,
    });
    const query = {...await import("@tanstack/react-query")};
    const healthQueries = new Map();
    mock.module("@tanstack/react-query", () => ({...query, useQuery(options) {
      const key = JSON.stringify(options.queryKey);
      let state = healthQueries.get(key);
      if (!state) {
        state = {isPending: true, isFetching: false, isError: false, dataUpdatedAt: 0, errorUpdatedAt: 0, async refetch() {
          state.isFetching = true;
          try {
            state.data = await options.queryFn({signal: new AbortController().signal});
            state.isError = false;
            state.dataUpdatedAt = Date.now() + Math.random();
          } catch {
            state.isError = true;
            state.errorUpdatedAt = Date.now() + Math.random();
          } finally {
            state.isFetching = false;
            state.isPending = false;
          }
        }};
        healthQueries.set(key, state);
      }
      hooks.useEffect(() => {
        let retired = false;
        queueMicrotask(() => {if (!retired) void state.refetch();});
        return () => {retired = true;};
      }, [state]);
      return {...state};
    }}));

    const buttons = new Map();
    const allButtons = [];
    const inputs = new Map();
    const textareas = [];
    const selects = [];
    const checkboxes = new Map();
    const forms = [];
    const elements = [];
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((child, i) => walk(child, path + "/" + i)).join("");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const key = path + "/" + node.type.name + ":" + node.key;
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key);
        frame = frames.get(key);
        cursor = 0;
        return walk(node.type(node.props), key);
      }
      elements.push({type: node.type, props: node.props});
      const label = walk(node.props.children, path + "/" + String(node.type));
      if (node.type === "button") {
        buttons.set(label, node.props);
        allButtons.push({label, props: node.props});
      }
      if (node.type === "input") {
        inputs.set(node.props.type + ":" + (node.props.placeholder || node.props.id || path), node.props);
      }
      if (node.type === "textarea") textareas.push(node.props);
      if (node.type === "select") selects.push(node.props);
      if (node.type === "form") forms.push(node.props);
      if (node.type === "label") {
        const children = react.Children.toArray(node.props.children);
        const cb = children.find(child => child?.type === "input" && child.props.type === "checkbox");
        if (cb) checkboxes.set(label.trim(), cb.props);
      }
      return label;
    }
    async function draw(app) {
      let page;
      for (let i = 0; i < 6; i++) {
        buttons.clear();
        allButtons.length = 0;
        inputs.clear();
        textareas.length = 0;
        selects.length = 0;
        checkboxes.clear();
        forms.length = 0;
        elements.length = 0;
        seen = new Set();
        effects = [];
        page = walk(app, "root");
        for (const [key, store] of frames) if (!seen.has(key)) {
          for (const record of store) record?.cleanup?.();
          frames.delete(key);
        }
        for (const effect of effects) effect();
        await new Promise(resolve => setTimeout(resolve, 5));
      }
      return page;
    }
    function click(label) {
      const button = buttons.get(label);
      assert.ok(button && !button.disabled, "click failed for: " + label);
      button.onClick();
    }
    ${scenario}`;
  const child = Bun.spawnSync({
    cmd: [process.execPath, "--eval", script],
    cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 15000,
    stdout: "pipe",
    stderr: "pipe",
  });
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
}

test("interactive Memos lifecycle: project-scoped default open, allProjects, literal query, nextCursor, text-only Markdown, closed read-only until reopen, and all 5 mutations with expectedRowVersion", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const projBeta = "22222222-2222-4222-8222-222222222222";
    const mOpenId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
    const mClosedId = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
    const mPage2Id = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
    const mNewId = "dddddddd-dddd-4ddd-8ddd-dddddddddddd";

    const memos = new Map([
      [mOpenId, {
        id: mOpenId, projectId: projAlpha, title: "Open Memo",
        body: "# Heading\\n\\n<script>alert(1)</script> [evil](https://evil.test) ![x](https://evil.test/x.png)",
        state: "open", rowVersion: 1,
        createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
        createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
      }],
      [mClosedId, {
        id: mClosedId, projectId: projBeta, title: "Done Memo",
        body: "Archived decision", state: "done", rowVersion: 2,
        createdAt: "2026-12-16T09:00:00.000Z", updatedAt: "2026-12-16T09:30:00.000Z", closedAt: "2026-12-16T09:30:00.000Z",
        createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: {kind: "user", id: null},
      }],
      [mPage2Id, {
        id: mPage2Id, projectId: projAlpha, title: "Page 2 Memo",
        body: "Second page item", state: "open", rowVersion: 1,
        createdAt: "2026-12-16T08:00:00.000Z", updatedAt: "2026-12-16T08:00:00.000Z", closedAt: null,
        createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
      }],
    ]);

    const calls = [];
    const toSummary = (m) => ({
      id: m.id, projectId: m.projectId, title: m.title, state: m.state, rowVersion: m.rowVersion,
      createdAt: m.createdAt, updatedAt: m.updatedAt, closedAt: m.closedAt,
      projectSlug: m.projectId === projAlpha ? "alpha" : "beta",
      projectDisplayName: m.projectId === projAlpha ? "Alpha" : "Beta",
      projectStatus: "active",
      bodyPreview: m.body.slice(0, 40), bodyPreviewTruncated: m.body.length > 40,
    });

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") throw new Error("Memos MUST NOT open any Watch stream!");
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [
            {project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false},
            {project: {id: projBeta, slug: "beta", displayName: "Beta", status: "active"}, bindingCount: 1, unbound: false},
          ]});
        case "memo.list": {
          const q = input.arguments.query;
          assert.equal(Boolean(q.projectId) !== (q.allProjects === "true"), true, "projectId XOR allProjects");
          assert.equal("asUser" in q, false);
          let rows = [...memos.values()].filter(m => {
            if (q.projectId && m.projectId !== q.projectId) return false;
            if (q.state && q.state !== "all" && m.state !== q.state) return false;
            if (q.query && !m.title.includes(q.query) && !m.body.includes(q.query)) return false;
            return true;
          });
          if (!q.cursor && rows.length > 1 && q.projectId === projAlpha && !q.query) {
            return Response.json({data: {items: [toSummary(rows[0])], nextCursor: "cur-2"}, page: {next_cursor: "cur-2"}});
          }
          if (q.cursor === "cur-2") {
            return Response.json({data: {items: [toSummary(rows[1])], nextCursor: null}, page: {next_cursor: null}});
          }
          return Response.json({data: {items: rows.map(toSummary), nextCursor: null}, page: {next_cursor: null}});
        }
        case "memo.get":
          return Response.json({data: memos.get(input.arguments.params.id)});
        case "memo.add": {
          const b = input.arguments.body;
          assert.deepEqual(Object.keys(b).sort(), ["body", "projectId", "title"]);
          const created = {
            id: mNewId, projectId: b.projectId, title: b.title.trim(), body: b.body,
            state: "open", rowVersion: 1,
            createdAt: "2026-12-16T11:00:00.000Z", updatedAt: "2026-12-16T11:00:00.000Z", closedAt: null,
            createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
          };
          memos.set(mNewId, created);
          return Response.json({data: {memo: created, changed: true, replayed: false}});
        }
        case "memo.update": {
          const id = input.arguments.params.id;
          const b = input.arguments.body;
          const cur = memos.get(id);
          assert.equal(b.expectedRowVersion, cur.rowVersion);
          const next = {...cur, title: b.title ?? cur.title, body: b.body ?? cur.body, rowVersion: cur.rowVersion + 1};
          memos.set(id, next);
          return Response.json({data: {memo: next, changed: true, replayed: false}});
        }
        case "memo.done":
        case "memo.dismiss":
        case "memo.reopen": {
          const id = input.arguments.params.id;
          const b = input.arguments.body;
          assert.deepEqual(Object.keys(b), ["expectedRowVersion"]);
          const cur = memos.get(id);
          assert.equal(b.expectedRowVersion, cur.rowVersion);
          const state = input.operation === "memo.done" ? "done" : input.operation === "memo.dismiss" ? "dismissed" : "open";
          const next = {...cur, state, rowVersion: cur.rowVersion + 1, closedAt: state === "open" ? null : "2026-12-16T12:00:00.000Z"};
          memos.set(id, next);
          return Response.json({data: {memo: next, changed: true, replayed: false}});
        }
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos"});
    let page = await draw(app);

    // 1. Default project-scoped open list + nextCursor continuation.
    assert.ok(page.includes("Open Memo"));
    assert.ok(!page.includes("Done Memo"));
    assert.ok(buttons.has(memosCopy.more));
    click(memosCopy.more);
    page = await draw(app);
    assert.ok(page.includes("Page 2 Memo"));
    assert.equal(calls.filter(c => c.method === "Watch").length, 0);

    // 2. Open detail -> text-only SafeMarkdown (zero script, link, img tags).
    const openRow = allButtons.find(b => b.label.includes("Open Memo"));
    assert.ok(openRow);
    openRow.props.onClick();
    page = await draw(app);
    assert.ok(page.includes("<script>alert(1)</script>"));
    assert.equal(elements.some(e => e.type === "script" || e.type === "a" || e.type === "img" || e.type === "iframe"), false);

    // 3. Edit open Memo (memo.update with expectedRowVersion=1 -> 2).
    click(memosCopy.actions.edit);
    page = await draw(app);
    const titleInput = [...inputs.values()].find(p => p.type === "text");
    titleInput.onChange({target: {value: "Open Memo Edited"}});
    page = await draw(app);
    const editForm = forms.find(f => f["aria-label"] === memosCopy.editor.editTitle);
    editForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes("Open Memo Edited"));
    assert.equal(memos.get(mOpenId).rowVersion, 2);

    // 4. Mark done (memo.done expectedRowVersion=2 -> 3) -> becomes read-only closed Memo!
    click(memosCopy.actions.done);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.detail.closedReadOnly));
    assert.equal(buttons.has(memosCopy.actions.edit), false);
    assert.equal(buttons.has(memosCopy.actions.done), false);
    assert.equal(buttons.has(memosCopy.actions.dismiss), false);
    assert.equal(buttons.has(memosCopy.actions.reopen), true);

    // 5. Reopen (memo.reopen expectedRowVersion=3 -> 4), then Dismiss (memo.dismiss expectedRowVersion=4 -> 5).
    click(memosCopy.actions.reopen);
    page = await draw(app);
    assert.equal(buttons.has(memosCopy.actions.dismiss), true);
    click(memosCopy.actions.dismiss);
    page = await draw(app);
    assert.equal(memos.get(mOpenId).state, "dismissed");
    assert.equal(memos.get(mOpenId).rowVersion, 5);

    // 6. Toggle allProjects + state=all + literal query search.
    checkboxes.get(memosCopy.filters.allProjects).onChange({target: {checked: true}});
    page = await draw(app);
    selects[1].onChange({target: {value: "all"}});
    page = await draw(app);
    assert.ok(page.includes("Done Memo"));
    const searchInput = [...inputs.values()].find(p => p.type === "search");
    searchInput.onChange({target: {value: "Done Memo"}});
    page = await draw(app);
    const searchForm = forms.find(f => f.className === "memos-filters-search");
    searchForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes("Done Memo"));
    assert.ok(!page.includes("Page 2 Memo"));

    // 7. Create Memo (memo.add) even while in allProjects mode via project selector!
    click(memosCopy.newMemo);
    page = await draw(app);
    const createTitle = [...inputs.values()].find(p => p.type === "text");
    createTitle.onChange({target: {value: "Fresh Note"}});
    textareas[0].onChange({target: {value: "Fresh Body"}});
    page = await draw(app);
    const createForm = forms.find(f => f["aria-label"] === memosCopy.editor.createTitle);
    createForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes("Fresh Note"));
    assert.equal(memos.has(mNewId), true);
    // Domain data must NOT be persisted in sessionStorage!
    for (const [k, v] of sessionMap.entries()) {
      assert.ok(!v.includes("Page 2 Memo"), "Memo list leaked to sessionStorage " + k);
      assert.ok(!v.includes("Archived decision"), "Memo body leaked to sessionStorage " + k);
    }
  `);
});

test("interactive Memos tab-wide pending gate persists across Handoffs<->Memos switch, 409 conflict preserves draft, 512 KiB validation + IME blocks submit, and unavailable shows zero start/restart button", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const mId = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee";
    let toolHealth = "unavailable";
    let failAddMode = "network";
    let updateConflictOnce = true;

    const cockpit = async (method, input) => {
      if (method === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "handoff.list":
          return Response.json({data: {handoffs: [], nextCursor: null}, page: {next_cursor: null}});
        case "memo.list":
          return Response.json({data: {items: [{
            id: mId, projectId: projAlpha, title: "Conflict Note", state: "open", rowVersion: 2,
            createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
            projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: "v2", bodyPreviewTruncated: false,
          }], nextCursor: null}, page: {next_cursor: null}});
        case "memo.get":
          if (input.arguments.params.id === "ffffffff-ffff-4fff-8fff-ffffffffffff") {
            return Response.json({data: {
              id: "ffffffff-ffff-4fff-8fff-ffffffffffff", projectId: projAlpha, title: "Uncertain Note", body: "Text",
              state: "open", rowVersion: 1,
              createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
              createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
            }});
          }
          return Response.json({data: {
            id: mId, projectId: projAlpha, title: "Conflict Note", body: "v2", state: "open", rowVersion: updateConflictOnce ? 2 : 3,
            createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
            createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
          }});
        case "memo.add":
          if (failAddMode === "network") return Promise.reject(new Error("connection dropped"));
          return Response.json({data: {
            memo: {
              id: "ffffffff-ffff-4fff-8fff-ffffffffffff", projectId: projAlpha, title: "Uncertain Note", body: "Text",
              state: "open", rowVersion: 1,
              createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
              createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
            },
            changed: true, replayed: true,
          }});
        case "memo.update":
          if (updateConflictOnce) {
            updateConflictOnce = false;
            return Response.json({code: "ROW_VERSION_CONFLICT", class: "refresh"}, {status: 409});
          }
          return Response.json({data: {
            memo: {
              id: mId, projectId: projAlpha, title: "Edited After Conflict", body: "v2", state: "open", rowVersion: 4,
              createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:05:00.000Z", closedAt: null,
              createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
            },
            changed: true, replayed: false,
          }});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: toolHealth}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos"});
    // 1. Stopped daemon (unavailable): honest copy, ZERO start/restart button!
    let page = await draw(app);
    assert.ok(page.includes(memosCopy.state.unavailable));
    for (const b of allButtons) {
      assert.ok(!/시작|재시작|start|restart/i.test(b.label), "must not offer daemon start/restart button: " + b.label);
    }

    // 2. Daemon becomes compatible -> refresh brings up Memos.
    toolHealth = "compatible";
    click(memosCopy.refresh);
    page = await draw(app);
    assert.ok(page.includes("Conflict Note"));

    // 3. 512 KiB validation & Korean IME composition guard on create form.
    click(memosCopy.newMemo);
    page = await draw(app);
    const titleInput = [...inputs.values()].find(p => p.type === "text");
    titleInput.onChange({target: {value: "Uncertain Note"}});
    textareas[0].onChange({target: {value: "x".repeat(530000)}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.editor.errors.payloadTooLarge));
    assert.equal(buttons.get(memosCopy.editor.submitCreate).disabled, true);

    // Fix body size, test IME composition blocks submit!
    textareas[0].onChange({target: {value: "Text"}});
    page = await draw(app);
    const createTitleInput = [...inputs.values()].find(p => p.type === "text");
    createTitleInput.onCompositionStart();
    const createForm = forms.find(f => f["aria-label"] === memosCopy.editor.createTitle);
    createForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    // Blocked by IME composition -> no pending record yet!
    assert.equal(sessionMap.has("gul.sorage.memo.recovery.v1"), false);
    createTitleInput.onCompositionEnd();
    createTitleInput.onBlur();

    // Now submit -> network drop triggers uncertain pending record & tab-wide write gate!
    createForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.replayGate.bannerHeading));
    assert.equal(buttons.get(memosCopy.newMemo).disabled, true);

    // Switch to Handoffs tab -> recovery banner MUST remain visible tab-wide!
    click(handoffsCopy.tabs.handoffs);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.replayGate.bannerHeading));

    // Switch back to Memos tab -> recover via replay-only!
    click(handoffsCopy.tabs.memos);
    page = await draw(app);
    failAddMode = "replay";
    click(memosCopy.replayGate.inspectButton);
    page = await draw(app);
    assert.ok(!page.includes(memosCopy.replayGate.bannerHeading));
    assert.equal(buttons.get(memosCopy.newMemo).disabled, false);

    // 4. 409 ROW_VERSION_CONFLICT preserves draft in editor and shows conflict banner!
    const conflictRow = allButtons.find(b => b.label.includes("Conflict Note"));
    conflictRow.props.onClick();
    page = await draw(app);
    click(memosCopy.actions.edit);
    page = await draw(app);
    const editTitle = [...inputs.values()].find(p => p.type === "text");
    editTitle.onChange({target: {value: "Edited After Conflict"}});
    page = await draw(app);
    const editForm = forms.find(f => f["aria-label"] === memosCopy.editor.editTitle);
    editForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.actions.conflictBanner));
    // Draft stays preserved in editor and in sessionStorage!
    assert.equal([...inputs.values()].find(p => p.type === "text").value, "Edited After Conflict");
    assert.ok(sessionMap.get("gul.sorage.memo.draft.v1").includes("Edited After Conflict"));
  `);
});

test("T3-R1-01 & T3-R1-02: sparse edit drafts never persist untouched body, delete when reverted clean, reconcile 409 conflicts without overwriting peer body, and omit untouched masked title on body-only edits", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const mId = "12121212-1212-4121-8121-121212121212";
    const mMaskedId = "13131313-1313-4131-8131-131313131313";
    let serverMemo = {
      id: mId, projectId: projAlpha, title: "Original Title", body: "old body",
      state: "open", rowVersion: 2,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
    };
    let maskedMemo = {
      id: mMaskedId, projectId: projAlpha, title: "Leak [path redacted]", body: "initial body",
      state: "open", rowVersion: 1,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
    };
    const updatePayloads = [];

    const cockpit = async (_method, input) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [
            {id: serverMemo.id, projectId: projAlpha, title: serverMemo.title, state: serverMemo.state, rowVersion: serverMemo.rowVersion, createdAt: serverMemo.createdAt, updatedAt: serverMemo.updatedAt, closedAt: null, projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: serverMemo.body, bodyPreviewTruncated: false},
            {id: maskedMemo.id, projectId: projAlpha, title: maskedMemo.title, state: maskedMemo.state, rowVersion: maskedMemo.rowVersion, createdAt: maskedMemo.createdAt, updatedAt: maskedMemo.updatedAt, closedAt: null, projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: maskedMemo.body, bodyPreviewTruncated: false},
          ], nextCursor: null}, page: {next_cursor: null}});
        case "memo.get":
          return Response.json({data: input.arguments.params.id === mMaskedId ? maskedMemo : serverMemo});
        case "memo.update": {
          const b = input.arguments.body;
          updatePayloads.push({id: input.arguments.params.id, body: b});
          if (input.arguments.params.id === mMaskedId) {
            maskedMemo = {...maskedMemo, ...(b.title !== undefined ? {title: b.title} : {}), ...(b.body !== undefined ? {body: b.body} : {}), rowVersion: maskedMemo.rowVersion + 1};
            return Response.json({data: {memo: maskedMemo, changed: true, replayed: false}});
          }
          if (b.expectedRowVersion !== serverMemo.rowVersion) {
            return Response.json({code: "ROW_VERSION_CONFLICT", class: "refresh"}, {status: 409});
          }
          serverMemo = {...serverMemo, ...(b.title !== undefined ? {title: b.title} : {}), ...(b.body !== undefined ? {body: b.body} : {}), rowVersion: serverMemo.rowVersion + 1};
          return Response.json({data: {memo: serverMemo, changed: true, replayed: false}});
        }
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos"});
    let page = await draw(app);
    allButtons.find(b => b.label.includes("Original Title")).props.onClick();
    page = await draw(app);

    // 1. Edit ONLY title at v2 -> storage MUST NOT contain untouched "old body"!
    click(memosCopy.actions.edit);
    page = await draw(app);
    let titleInput = [...inputs.values()].find(p => p.type === "text");
    titleInput.onChange({target: {value: "edited"}});
    page = await draw(app);
    const savedDraft = sessionMap.get("gul.sorage.memo.draft.v1");
    assert.ok(savedDraft && savedDraft.includes("edited"));
    assert.ok(!savedDraft.includes("old body"), "untouched server body must NEVER be stored in sessionStorage");
    assert.equal(JSON.parse(savedDraft).baseRowVersion, 2);
    assert.equal(JSON.parse(savedDraft).body, undefined);

    // 2. Revert title back to "Original Title" -> clean draft MUST be immediately deleted!
    titleInput = [...inputs.values()].find(p => p.type === "text");
    titleInput.onChange({target: {value: "Original Title"}});
    page = await draw(app);
    assert.equal(sessionMap.has("gul.sorage.memo.draft.v1"), false, "clean edit draft must be deleted");

    // 3. Re-edit ONLY title to "edited", peer updates body to "new peer body" at v3 -> 409 -> refresh -> explicit reconcile!
    titleInput = [...inputs.values()].find(p => p.type === "text");
    titleInput.onChange({target: {value: "edited"}});
    page = await draw(app);
    serverMemo = {...serverMemo, body: "new peer body", rowVersion: 3};
    forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.actions.conflictBanner));

    // Refresh latest -> shows latest peer body alongside unsaved title edit, Save MUST be disabled until explicit choice!
    click(memosCopy.refreshLatest);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.editor.divergedHeading));
    assert.ok(page.includes("new peer body"));
    assert.equal(buttons.get(memosCopy.editor.submitEdit).disabled, true, "Save must stay disabled while draft diverges");

    // Choose "최신 버전에 내 변경 적용" -> advances baseRowVersion to 3 while preserving ONLY edited title!
    click(memosCopy.editor.applyToLatest);
    page = await draw(app);
    assert.equal(buttons.get(memosCopy.editor.submitEdit).disabled, false);
    forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    const secondUpdate = updatePayloads[1];
    assert.deepEqual(secondUpdate.body, {expectedRowVersion: 3, title: "edited"}, "outgoing update must omit untouched body");
    assert.equal(serverMemo.body, "new peer body", "peer body must NOT be overwritten");
    assert.equal(serverMemo.rowVersion, 4);

    // 4. Body-only edit on masked title Memo must NOT send title!
    allButtons.find(b => b.label.includes("Leak [path redacted]")).props.onClick();
    page = await draw(app);
    click(memosCopy.actions.edit);
    page = await draw(app);
    textareas[0].onChange({target: {value: "updated body only"}});
    page = await draw(app);
    forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    const maskedUpdate = updatePayloads.at(-1);
    assert.deepEqual(maskedUpdate.body, {expectedRowVersion: 1, body: "updated body only"});
  `);
});

test("T3-R1-03: recovery keeps historical confirmation separate and fetches fresh memo.get before enabling detail actions (including closed v4 and 503 failure)", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const mId = "21212121-2121-4212-8212-212121212121";
    let failGet = true;

    // Pre-seed an uncertain pending update at v2 -> v3/open in sessionStorage.
    sessionMap.set("gul.sorage.memo.recovery.v1", JSON.stringify({
      version: 1,
      active: {
        installationId: "inst-e28",
        key: "31313131-3131-4313-8313-313131313131",
        operation: "update",
        projectId: projAlpha,
        memoId: mId,
        titlePreview: "Updated v3",
        payload: {expectedRowVersion: 2, title: "Updated v3"},
        createdAt: "2026-12-16T10:00:00.000Z",
        dispatched: true,
        attemptCount: 1,
        status: "uncertain",
      },
      notices: [],
    }));

    const cockpit = async (_method, input) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [], nextCursor: null}, page: {next_cursor: null}});
        case "memo.update":
          // Historical replay-only receipt from v3/open!
          assert.equal(input.recover, true);
          return Response.json({data: {
            memo: {
              id: mId, projectId: projAlpha, title: "Updated v3", body: "v3 body",
              state: "open", rowVersion: 3,
              createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:01:00.000Z", closedAt: null,
              createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
            },
            changed: true, replayed: true,
          }});
        case "memo.get":
          if (failGet) return Response.json({code: "UNAVAILABLE"}, {status: 503});
          // Peer closed Memo at v4/done after the v3 update!
          return Response.json({data: {
            id: mId, projectId: projAlpha, title: "Updated v3", body: "v3 body",
            state: "done", rowVersion: 4,
            createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:02:00.000Z", closedAt: "2026-12-16T10:02:00.000Z",
            createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: {kind: "user", id: null},
          }});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };
    const recovery = new MemoRecoveryController({storage: sessionStorageMock});

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos", recovery});
    let page = await draw(app);
    // Recover -> replay succeeds with historical v3/open, fresh memo.get fails 503!
    click(memosCopy.replayGate.inspectButton);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.actions.success.replayed), "historical confirmation banner must stay visible");
    assert.ok(page.includes(memosCopy.detail.unavailable), "failed fresh memo.get must show error");
    assert.equal(buttons.has(memosCopy.actions.edit), false, "must NOT promote historical v3/open as editable");
    assert.equal(buttons.has(memosCopy.actions.done), false);
    assert.equal(buttons.has(memosCopy.detail.retryRefresh), true);

    // Retry fresh memo.get -> succeeds with v4/done read-only!
    failGet = false;
    click(memosCopy.detail.retryRefresh);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.detail.closedReadOnly));
    assert.equal(buttons.has(memosCopy.actions.edit), false);
    assert.equal(buttons.has(memosCopy.actions.reopen), true);
  `);
});

test("T3-R1-04: out-of-order deferred memo.get is invalidated on mutation settlement and mobile close detail", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    // Simulate narrow mobile viewport so "목록으로 돌아가기" is rendered!
    globalThis.window.matchMedia = () => ({matches: false, addEventListener() {}, removeEventListener() {}});

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const mId = "41414141-4141-4414-8414-414141414141";
    let getCall = 0;
    let resolveSlowGet1;
    let resolveSlowGet2;
    let abortedSignals = 0;

    const openDoc = {
      id: mId, projectId: projAlpha, title: "Race Note", body: "Body",
      state: "open", rowVersion: 1,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
    };

    const cockpit = async (_method, input, signal) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [{
            id: mId, projectId: projAlpha, title: "Race Note", state: "open", rowVersion: 1,
            createdAt: openDoc.createdAt, updatedAt: openDoc.updatedAt, closedAt: null,
            projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: "Body", bodyPreviewTruncated: false,
          }], nextCursor: null}, page: {next_cursor: null}});
        case "memo.get": {
          getCall++;
          if (getCall === 1) return Response.json({data: openDoc});
          if (getCall === 2) {
            signal.addEventListener("abort", () => { abortedSignals++; });
            return new Promise(resolve => { resolveSlowGet1 = resolve; });
          }
          signal.addEventListener("abort", () => { abortedSignals++; });
          return new Promise(resolve => { resolveSlowGet2 = resolve; });
        }
        case "memo.done":
          return Response.json({data: {memo: {...openDoc, state: "done", rowVersion: 2, closedAt: "2026-12-16T10:05:00.000Z"}, changed: true, replayed: false}});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos"});
    let page = await draw(app);

    // Select Memo -> loads v1/open.
    allButtons.find(b => b.label.includes("Race Note")).props.onClick();
    page = await draw(app);
    assert.equal(buttons.has(memosCopy.actions.done), true);

    // Close mobile detail while slow get #2 is still in flight -> aborts slow get #2 and MUST NOT reopen!
    click(memosCopy.refreshLatest);
    page = await draw(app);
    click(memosCopy.closeDetail);
    page = await draw(app);
    resolveSlowGet1(Response.json({data: openDoc}));
    page = await draw(app);
    assert.equal(abortedSignals >= 1, true, "close detail must abort prior detail request");
    assert.equal(elements.some(e => e.props?.["data-memo-detail"]), false, "late memo.get must NOT reopen closed mobile detail");

    // Re-select Memo (slow get #3 in flight) -> open Create -> resolve slow get #3 -> must NOT overwrite create editor!
    allButtons.find(b => b.label.includes("Race Note")).props.onClick();
    page = await draw(app);
    click(memosCopy.newMemo);
    page = await draw(app);
    resolveSlowGet2(Response.json({data: openDoc}));
    page = await draw(app);
    assert.equal(elements.some(e => e.props?.["data-memo-editor"] === "create"), true, "late memo.get must NOT clobber create mode");
  `);
});

test("T3-R1-04 settlement race & T3-R1-08 retry refusal banner: slow open memo.get cannot revert committed done state, and retry 409 refusal stays visible after active clears", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const mId = "42424242-4242-4424-8424-424242424242";
    let getCount = 0;
    let resolveSlowOpenGet;
    const openDoc = {
      id: mId, projectId: projAlpha, title: "Settle Race", body: "Body",
      state: "open", rowVersion: 1,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
    };

    const cockpit = async (_method, input) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [{
            id: mId, projectId: projAlpha, title: "Settle Race", state: "open", rowVersion: 1,
            createdAt: openDoc.createdAt, updatedAt: openDoc.updatedAt, closedAt: null,
            projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: "Body", bodyPreviewTruncated: false,
          }], nextCursor: null}, page: {next_cursor: null}});
        case "memo.get":
          getCount++;
          if (getCount === 1) return Response.json({data: openDoc});
          return new Promise(resolve => { resolveSlowOpenGet = resolve; });
        case "memo.done":
          return Response.json({data: {memo: {...openDoc, state: "done", rowVersion: 2, closedAt: "2026-12-16T10:05:00.000Z"}, changed: true, replayed: false}});
        case "memo.update":
          return Response.json({code: "ROW_VERSION_CONFLICT", class: "refresh"}, {status: 409});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };
    const recovery = new MemoRecoveryController({storage: sessionStorageMock});

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos", recovery});
    let page = await draw(app);
    allButtons.find(b => b.label.includes("Settle Race")).props.onClick();
    page = await draw(app);

    // Start slow open memo.get (#2), then settle memo.done (v2/done) before slow get resolves!
    click(memosCopy.refreshLatest);
    page = await draw(app);
    await recovery.startMutation(clients.memos, {
      operation: "done",
      projectId: projAlpha,
      memoId: mId,
      titlePreview: "Settle Race",
      payload: {expectedRowVersion: 1},
    }, new AbortController().signal);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.detail.closedReadOnly));

    // Resolve superseded slow open memo.get -> MUST NOT revert done back to open/Edit!
    resolveSlowOpenGet(Response.json({data: openDoc}));
    page = await draw(app);
    assert.ok(page.includes(memosCopy.detail.closedReadOnly));
    assert.equal(buttons.has(memosCopy.actions.edit), false);

    // T3-R1-08: Seed a conditional not_executed update, click retry -> 409 clears active AND keeps refusal visible!
    sessionMap.set("gul.sorage.memo.recovery.v1", JSON.stringify({
      version: 1,
      active: {
        installationId: "inst-e28",
        key: "81818181-8181-4818-8818-818181818181",
        operation: "update",
        projectId: projAlpha,
        memoId: mId,
        titlePreview: "Retry Conflict",
        payload: {expectedRowVersion: 1, title: "Retry Conflict"},
        createdAt: "2026-12-16T10:00:00.000Z",
        dispatched: true,
        attemptCount: 1,
        status: "not_executed",
      },
      notices: [],
    }));
    recovery.reloadFromStorage();
    page = await draw(app);
    click(memosCopy.replayGate.retryButton);
    page = await draw(app);
    assert.equal(recovery.getSnapshot().record.active, null);
    assert.equal(elements.some(e => e.props?.["data-memo-retry-refusal"] === "true"), true, "retry 409 refusal MUST stay visible after active clears");
  `);
});

test("T3-R1-05: initial busy health shows busy (not ready) and failed project.list never shows noProjects before refresh", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    let toolStatus = "busy";
    let failProjects = true;
    const ops = [];

    const cockpit = async (_method, input) => {
      ops.push(input.operation);
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          if (failProjects) return Response.json({code: "UNAVAILABLE"}, {status: 503});
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [{
            id: "51515151-5151-4515-8515-515151515151", projectId: projAlpha, title: "Recovered Memo", state: "open", rowVersion: 1,
            createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
            projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: "ok", bodyPreviewTruncated: false,
          }], nextCursor: null}, page: {next_cursor: null}});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() {
        return {tools: [{toolId: "sorage", health: toolStatus}]};
      }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos"});
    let page = await draw(app);
    // 1. Initial busy health -> MUST report data-memos-state="busy" (NOT ready!) and zero Memo requests!
    const areaEl = elements.find(e => e.props?.["data-memos-state"]);
    assert.equal(areaEl.props["data-memos-state"], "busy");
    assert.ok(!page.includes(memosCopy.selectProjectPrompt));
    assert.equal(ops.length, 0);

    // 2. Health becomes usable, but project.list fails 503 -> MUST show unavailable, NEVER noProjects!
    toolStatus = "compatible";
    click(memosCopy.refresh);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.state.unavailable));
    assert.equal(elements.some(e => e.props?.["data-memos-no-projects"]), false, "failed project.list must NEVER show noProjects");

    // 3. Refresh after project.list recovers -> loads projects and Memos cleanly!
    failProjects = false;
    click(memosCopy.refresh);
    page = await draw(app);
    assert.ok(page.includes("Recovered Memo"));
  `);
});

test("T3-R1-06, T3-R1-08 & T3-R1-10: IME guard survives implicit Enter click (detail=0) on editor & search, passive notices region avoids write-lock label, and retry refusal renders after active clears", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const queries = [];
    let addCalls = 0;

    // Pre-seed one passive abandoned notice (active == null) to verify T3-R1-10 region aria-label!
    sessionMap.set("gul.sorage.memo.recovery.v1", JSON.stringify({
      version: 1,
      active: null,
      notices: [{
        installationId: "inst-e28",
        key: "61616161-6161-4616-8616-616161616161",
        operation: "add",
        projectId: projAlpha,
        memoId: null,
        titlePreview: "Old Notice",
        expectedRowVersion: null,
        createdAt: "2026-12-16T09:00:00.000Z",
        abandonedAt: "2026-12-16T09:05:00.000Z",
        outcome: "unknown",
        retryDisposition: "abandoned",
      }],
    }));

    const cockpit = async (_method, input) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          queries.push(input.arguments.query.query || "");
          return Response.json({data: {items: [], nextCursor: null}, page: {next_cursor: null}});
        case "memo.add":
          addCalls++;
          return Response.json({data: {
            memo: {
              id: "71717171-7171-4717-8717-717171717171", projectId: projAlpha, title: input.arguments.body.title, body: input.arguments.body.body,
              state: "open", rowVersion: 1,
              createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
              createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
            },
            changed: true, replayed: false,
          }});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };
    const recovery = new MemoRecoveryController({storage: sessionStorageMock});

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos", recovery});
    let page = await draw(app);

    // T3-R1-10: passive notices region MUST be named with noticesHeading, NOT write-lock bannerHeading!
    const bannerEl = elements.find(e => e.props?.["data-memo-recovery-banner"] !== undefined);
    assert.equal(bannerEl.props["aria-label"], memosCopy.replayGate.noticesHeading(1));
    assert.notEqual(bannerEl.props["aria-label"], memosCopy.replayGate.bannerHeading);

    // T3-R1-06 Search form: compositionend -> Enter keydown -> implicit button click({detail: 0}) -> submit MUST be blocked!
    const queriesBefore = queries.length;
    const searchInput = [...inputs.values()].find(p => p.type === "search");
    searchInput.onChange({target: {value: "한글"}});
    page = await draw(app);
    const searchForm = forms.find(f => f.className === "memos-filters-search");
    const searchBtn = buttons.get(memosCopy.filters.apply);
    const searchInput2 = [...inputs.values()].find(p => p.type === "search");
    searchInput2.onCompositionStart();
    searchInput2.onCompositionEnd();
    searchForm.onKeyDown({key: "Enter", code: "Enter", keyCode: 13, nativeEvent: {isComposing: false}});
    searchBtn.onClick({detail: 0});
    searchForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.equal(queries.length, queriesBefore, "search implicit Enter click(detail=0) after compositionend MUST be blocked");

    // Deliberate pointer click(detail=1) -> submit SUCCEEDS!
    searchBtn.onClick({detail: 1});
    searchForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.equal(queries.at(-1), "한글");

    // T3-R1-06 Editor form: compositionend -> Enter keydown -> implicit button click({detail: 0}) -> submit MUST be blocked!
    click(memosCopy.newMemo);
    page = await draw(app);
    const titleIn = [...inputs.values()].find(p => p.type === "text");
    titleIn.onChange({target: {value: "한글 제목"}});
    page = await draw(app);
    const createForm = forms.find(f => f["aria-label"] === memosCopy.editor.createTitle);
    const submitBtn = buttons.get(memosCopy.editor.submitCreate);
    const titleIn2 = [...inputs.values()].find(p => p.type === "text");
    titleIn2.onCompositionStart();
    titleIn2.onCompositionEnd();
    createForm.onKeyDown({key: "Enter", code: "Enter", keyCode: 13, nativeEvent: {isComposing: false}});
    submitBtn.onClick({detail: 0});
    createForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.equal(addCalls, 0, "editor implicit Enter click(detail=0) after compositionend MUST be blocked");

    // Deliberate pointer click(detail=1) -> submit SUCCEEDS!
    submitBtn.onClick({detail: 1});
    createForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.equal(addCalls, 1);
  `);
});

test("T3-R2-01: normalized sparse edit draft clears whitespace-only title diffs on direct execute and replay, preserves genuinely later edits, and avoids false divergence on re-entry", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const mId = "91919191-9191-4919-8919-919191919191";
    let serverMemo = {
      id: mId, projectId: projAlpha, title: "Original Title", body: "old body",
      state: "open", rowVersion: 2,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
    };
    const updatePayloads = [];
    let failNextUpdateMode = "none"; // "none" | "drop" | "replay"

    const cockpit = async (_method, input) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [{
            id: serverMemo.id, projectId: projAlpha, title: serverMemo.title, state: serverMemo.state, rowVersion: serverMemo.rowVersion,
            createdAt: serverMemo.createdAt, updatedAt: serverMemo.updatedAt, closedAt: null,
            projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: serverMemo.body, bodyPreviewTruncated: false,
          }], nextCursor: null}, page: {next_cursor: null}});
        case "memo.get":
          return Response.json({data: serverMemo});
        case "memo.update": {
          const b = input.arguments.body;
          updatePayloads.push({body: b, recover: Boolean(input.recover)});
          if (failNextUpdateMode === "drop" && !input.recover) {
            serverMemo = {...serverMemo, ...(b.title !== undefined ? {title: b.title} : {}), ...(b.body !== undefined ? {body: b.body} : {}), rowVersion: serverMemo.rowVersion + 1};
            throw new TypeError("network lost");
          }
          if (failNextUpdateMode === "replay" && input.recover) {
            return Response.json({data: {memo: serverMemo, changed: true, replayed: true}});
          }
          serverMemo = {...serverMemo, ...(b.title !== undefined ? {title: b.title} : {}), ...(b.body !== undefined ? {body: b.body} : {}), rowVersion: serverMemo.rowVersion + 1};
          return Response.json({data: {memo: serverMemo, changed: true, replayed: false}});
        }
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };
    const recovery = new MemoRecoveryController({storage: sessionStorageMock});

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos", recovery});
    let page = await draw(app);
    allButtons.find(b => b.label.includes("Original Title")).props.onClick();
    page = await draw(app);

    // 1. Whitespace-only edit and whitespace-only reversion delete draft cleanly.
    click(memosCopy.actions.edit);
    page = await draw(app);
    [...inputs.values()].find(p => p.type === "text").onChange({target: {value: "Edited Title"}});
    page = await draw(app);
    assert.equal(JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1")).title, "Edited Title");
    [...inputs.values()].find(p => p.type === "text").onChange({target: {value: "Original Title "}});
    page = await draw(app);
    assert.equal([...inputs.values()].find(p => p.type === "text").value, "Original Title ", "raw typing state must stay smooth");
    assert.equal(sessionMap.has("gul.sorage.memo.draft.v1"), false, "whitespace-only title reversion MUST delete draft");

    // 2. Mixed trailing-space title + body update persists ONLY body, dispatches body-only, clears draft completely on execute, zero false divergence on re-entry!
    textareas[0].onChange({target: {value: "new body"}});
    page = await draw(app);
    const storedBeforeSave = JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1"));
    assert.equal(storedBeforeSave.title, undefined, "whitespace-only title diff must NOT be persisted in sparse draft");
    assert.equal(storedBeforeSave.body, "new body");
    forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.deepEqual(updatePayloads[0], {body: {expectedRowVersion: 2, body: "new body"}, recover: false});
    assert.equal(sessionMap.has("gul.sorage.memo.draft.v1"), false, "matching draft MUST be completely cleared after execute");
    assert.equal(serverMemo.rowVersion, 3);

    // Re-select Memo -> ZERO divergence warning!
    allButtons.find(b => b.label.includes("Original Title")).props.onClick();
    page = await draw(app);
    assert.ok(!page.includes(memosCopy.editor.divergedHeading), "re-entering Memo must NOT show false divergence");

    // 3. Same mixed trailing-space title + body update on lost response -> replay clears draft completely and re-entry shows zero divergence!
    click(memosCopy.actions.edit);
    page = await draw(app);
    [...inputs.values()].find(p => p.type === "text").onChange({target: {value: "  Original Title  "}});
    textareas[0].onChange({target: {value: "replayed body"}});
    page = await draw(app);
    assert.equal(JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1")).title, undefined);
    failNextUpdateMode = "drop";
    forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.replayGate.bannerHeading));
    failNextUpdateMode = "replay";
    click(memosCopy.replayGate.inspectButton);
    page = await draw(app);
    assert.equal(sessionMap.has("gul.sorage.memo.draft.v1"), false, "matching draft MUST be completely cleared after replay");
    allButtons.find(b => b.label.includes("Original Title")).props.onClick();
    page = await draw(app);
    assert.ok(!page.includes(memosCopy.editor.divergedHeading), "re-entry after replay must NOT show false divergence");

    // 4. Genuinely later edit made while attempt is uncertain IS preserved after replay settles!
    click(memosCopy.actions.edit);
    page = await draw(app);
    textareas[0].onChange({target: {value: "committed body v5"}});
    page = await draw(app);
    failNextUpdateMode = "drop";
    forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    // User types a genuinely later edit before clicking Recover.
    textareas[0].onChange({target: {value: "later unsaved body"}});
    page = await draw(app);
    failNextUpdateMode = "replay";
    click(memosCopy.replayGate.inspectButton);
    page = await draw(app);
    const preserved = JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1"));
    assert.equal(preserved.body, "later unsaved body", "genuinely later edit must be preserved");
  `);
});

test("T3-R3-01: replay checks draft baseRowVersion and prunes settled overrides individually so newer v6 edits survive and Apply+Save never resends stale v5 body", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const memoId = "c1c1c1c1-c1c1-4c1c-8c1c-c1c1c1c1c1c1";

    // --- Probe 1: newer v6 title draft (matching historical v5 title) survives v4->v5 replay intact and editor stays open ---
    {
      let serverMemo = {
        id: memoId, projectId: projAlpha, title: "Original Title", body: "v4 body", state: "open", rowVersion: 4,
        createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
        createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
      };
      let v5Receipt = null;
      let updateMode = "drop";
      const sentUpdates = [];

      const cockpit = async (_method, input) => {
        switch (input.operation) {
          case "runtime.identity":
            return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
          case "project.list":
            return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
          case "memo.list":
            return Response.json({data: {items: [{
              id: serverMemo.id, projectId: projAlpha, title: serverMemo.title, state: serverMemo.state, rowVersion: serverMemo.rowVersion,
              createdAt: serverMemo.createdAt, updatedAt: serverMemo.updatedAt, closedAt: null,
              projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: serverMemo.body, bodyPreviewTruncated: false,
            }], nextCursor: null}, page: {next_cursor: null}});
          case "memo.get":
            return Response.json({data: serverMemo});
          case "memo.update": {
            const body = input.arguments.body;
            sentUpdates.push({body, recover: Boolean(input.recover)});
            if (updateMode === "drop" && !input.recover) {
              v5Receipt = {...serverMemo, body: body.body ?? serverMemo.body, rowVersion: 5};
              serverMemo = v5Receipt;
              throw new TypeError("network lost after v5 commit");
            }
            if (input.recover) {
              return Response.json({data: {memo: v5Receipt, changed: true, replayed: true}});
            }
            serverMemo = {
              ...serverMemo,
              ...(body.title !== undefined ? {title: body.title} : {}),
              ...(body.body !== undefined ? {body: body.body} : {}),
              rowVersion: serverMemo.rowVersion + 1,
            };
            return Response.json({data: {memo: serverMemo, changed: true, replayed: false}});
          }
          default:
            throw new Error("unexpected " + input.operation);
        }
      };

      const queue = createCockpitInvokeQueue(cockpit);
      const clients = {
        cockpitQueue: queue,
        handoffs: createHandoffsClient(queue, cockpit),
        memos: createMemosClient(queue, cockpit),
        settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
      };
      const recovery = new MemoRecoveryController({storage: sessionStorageMock});
      const app = react.createElement(HandoffsMemosArea, {key: "probe-1", clients, initialSubview: "memos", recovery});
      let page = await draw(app);

      allButtons.find(b => b.label.includes("Original Title")).props.onClick();
      page = await draw(app);
      click(memosCopy.actions.edit);
      page = await draw(app);

      // Submit body-only v4 update -> commits at v5, response dropped.
      textareas[0].onChange({target: {value: "v5 body"}});
      page = await draw(app);
      forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
      page = await draw(app);
      assert.ok(page.includes(memosCopy.replayGate.bannerHeading));

      // Peer renames Memo at v6.
      serverMemo = {...serverMemo, title: "Peer Title v6", rowVersion: 6};

      // Reselect Memo -> discard old v4 draft -> type "Original Title" against v6.
      allButtons.find(b => b.label.includes("Original Title")).props.onClick();
      page = await draw(app);
      assert.ok(page.includes(memosCopy.editor.divergedHeading));
      click(memosCopy.editor.discardUseLatest);
      page = await draw(app);
      [...inputs.values()].find(p => p.type === "text").onChange({target: {value: "Original Title"}});
      page = await draw(app);

      const draftBeforeReplay = JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1"));
      assert.equal(draftBeforeReplay.baseRowVersion, 6);
      assert.equal(draftBeforeReplay.title, "Original Title");
      assert.equal(draftBeforeReplay.body, undefined);

      // Replay v5 succeeds -> v6 draft MUST stay intact and editor MUST remain open!
      updateMode = "ok";
      click(memosCopy.replayGate.inspectButton);
      page = await draw(app);

      assert.equal(sessionMap.has("gul.sorage.memo.draft.v1"), true, "v6 draft MUST NOT be deleted by v4->v5 replay");
      const draftAfterReplay = JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1"));
      assert.equal(draftAfterReplay.baseRowVersion, 6);
      assert.equal(draftAfterReplay.title, "Original Title");
      assert.equal(draftAfterReplay.body, undefined);
      assert.ok(elements.some(e => e.props?.["data-memo-editor"] === "edit"), "editor MUST stay open for surviving v6 draft");
      assert.equal([...inputs.values()].find(p => p.type === "text").value, "Original Title");
      assert.ok(!page.includes(memosCopy.editor.divergedHeading), "v6 draft on v6 server must NOT show divergence");

      // Saving the surviving v6 draft dispatches ONLY {expectedRowVersion: 6, title: "Original Title"}.
      forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
      page = await draw(app);
      assert.deepEqual(sentUpdates[sentUpdates.length - 1], {
        body: {expectedRowVersion: 6, title: "Original Title"},
        recover: false,
      });
    }

    // --- Probe 2: cross-field title edit on v4 draft after lost body-only update -> replay strips committed v5 body; Apply+Save against peer v6 sends ONLY title ---
    sessionMap.clear();
    {
      let serverMemo = {
        id: memoId, projectId: projAlpha, title: "Original Title", body: "v4 body", state: "open", rowVersion: 4,
        createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
        createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
      };
      let v5Receipt = null;
      let updateMode = "drop";
      const sentUpdates = [];

      const cockpit = async (_method, input) => {
        switch (input.operation) {
          case "runtime.identity":
            return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
          case "project.list":
            return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
          case "memo.list":
            return Response.json({data: {items: [{
              id: serverMemo.id, projectId: projAlpha, title: serverMemo.title, state: serverMemo.state, rowVersion: serverMemo.rowVersion,
              createdAt: serverMemo.createdAt, updatedAt: serverMemo.updatedAt, closedAt: null,
              projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: serverMemo.body, bodyPreviewTruncated: false,
            }], nextCursor: null}, page: {next_cursor: null}});
          case "memo.get":
            return Response.json({data: serverMemo});
          case "memo.update": {
            const body = input.arguments.body;
            sentUpdates.push({body, recover: Boolean(input.recover)});
            if (updateMode === "drop" && !input.recover) {
              v5Receipt = {...serverMemo, body: body.body ?? serverMemo.body, rowVersion: 5};
              serverMemo = v5Receipt;
              throw new TypeError("network lost after v5 commit");
            }
            if (input.recover) {
              return Response.json({data: {memo: v5Receipt, changed: true, replayed: true}});
            }
            serverMemo = {
              ...serverMemo,
              ...(body.title !== undefined ? {title: body.title} : {}),
              ...(body.body !== undefined ? {body: body.body} : {}),
              rowVersion: serverMemo.rowVersion + 1,
            };
            return Response.json({data: {memo: serverMemo, changed: true, replayed: false}});
          }
          default:
            throw new Error("unexpected " + input.operation);
        }
      };

      const queue = createCockpitInvokeQueue(cockpit);
      const clients = {
        cockpitQueue: queue,
        handoffs: createHandoffsClient(queue, cockpit),
        memos: createMemosClient(queue, cockpit),
        settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
      };
      const recovery = new MemoRecoveryController({storage: sessionStorageMock});
      const app = react.createElement(HandoffsMemosArea, {key: "probe-2", clients, initialSubview: "memos", recovery});
      let page = await draw(app);

      allButtons.find(b => b.label.includes("Original Title")).props.onClick();
      page = await draw(app);
      click(memosCopy.actions.edit);
      page = await draw(app);

      // Submit body-only v4 update -> commits at v5, response dropped.
      textareas[0].onChange({target: {value: "v5 body"}});
      page = await draw(app);
      forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
      page = await draw(app);
      assert.ok(page.includes(memosCopy.replayGate.bannerHeading));

      // User adds a title edit on the v4 draft while pending is uncertain.
      [...inputs.values()].find(p => p.type === "text").onChange({target: {value: "Later Title"}});
      page = await draw(app);
      const beforeReplay = JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1"));
      assert.equal(beforeReplay.baseRowVersion, 4);
      assert.equal(beforeReplay.title, "Later Title");
      assert.equal(beforeReplay.body, "v5 body");

      // Peer updates body at v6.
      serverMemo = {...serverMemo, body: "peer v6 body", rowVersion: 6};

      // Replay v5 succeeds -> committed v5 body MUST be stripped while unsaved title survives!
      updateMode = "ok";
      click(memosCopy.replayGate.inspectButton);
      page = await draw(app);

      const afterReplay = JSON.parse(sessionMap.get("gul.sorage.memo.draft.v1"));
      assert.equal(afterReplay.baseRowVersion, 4);
      assert.equal(afterReplay.title, "Later Title");
      assert.equal(afterReplay.body, undefined, "committed v5 body MUST be pruned from surviving draft");
      assert.ok(elements.some(e => e.props?.["data-memo-editor"] === "edit"), "editor MUST stay open for surviving title edit");
      assert.equal(textareas[0].value, "peer v6 body", "textarea MUST reflect peer v6 body instead of pruned v5 body");

      // Apply draft to latest v6 and Save -> MUST send ONLY {expectedRowVersion: 6, title: "Later Title"} (NO v5 body!).
      assert.ok(page.includes(memosCopy.editor.divergedHeading));
      click(memosCopy.editor.applyToLatest);
      page = await draw(app);
      forms.find(f => f["aria-label"] === memosCopy.editor.editTitle).onSubmit({preventDefault() {}});
      page = await draw(app);

      assert.deepEqual(sentUpdates[sentUpdates.length - 1], {
        body: {expectedRowVersion: 6, title: "Later Title"},
        recover: false,
      });
      assert.equal(serverMemo.title, "Later Title");
      assert.equal(serverMemo.body, "peer v6 body", "peer v6 body MUST remain intact");
      assert.equal(sessionMap.has("gul.sorage.memo.draft.v1"), false);
    }
  `);
});

test("T3-R2-02: clearing project scope advances list generation and aborts in-flight initial list and continuation responses", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const row1 = {
      id: "a1a1a1a1-a1a1-4a1a-8a1a-a1a1a1a1a1a1", projectId: projAlpha, title: "Alpha Row One", state: "open", rowVersion: 1,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: "Body 1", bodyPreviewTruncated: false,
    };
    const row2 = {
      id: "a2a2a2a2-a2a2-4a2a-8a2a-a2a2a2a2a2a2", projectId: projAlpha, title: "Alpha Row Two", state: "open", rowVersion: 1,
      createdAt: "2026-12-16T10:01:00.000Z", updatedAt: "2026-12-16T10:01:00.000Z", closedAt: null,
      projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: "Body 2", bodyPreviewTruncated: false,
    };

    let listCall = 0;
    let resolveDelayedInitial;
    let resolveDelayedMore;
    let initialAborted = false;
    let moreAborted = false;

    const cockpit = async (_method, input, signal) => {
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "memo.list": {
          listCall++;
          if (listCall === 1) {
            return Response.json({data: {items: [row1], nextCursor: "cur-1"}, page: {next_cursor: "cur-1"}});
          }
          if (listCall === 2) {
            // Delayed initial list page triggered by changing state to "all".
            signal.addEventListener("abort", () => { initialAborted = true; });
            return new Promise(resolve => { resolveDelayedInitial = resolve; });
          }
          if (listCall === 3) {
            return Response.json({data: {items: [row1], nextCursor: "cur-2"}, page: {next_cursor: "cur-2"}});
          }
          // Call 4: delayed continuation triggered by clicking "다음 페이지 불러오기".
          signal.addEventListener("abort", () => { moreAborted = true; });
          return new Promise(resolve => { resolveDelayedMore = resolve; });
        }
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos"});
    let page = await draw(app);
    assert.ok(page.includes("Alpha Row One"));

    // 1. Trigger delayed initial list (state -> all), then deselect project (""), then resolve delayed list.
    const stateSelect = selects.find(s => s.value === "open");
    stateSelect.onChange({target: {value: "all"}});
    page = await draw(app);
    const projectSelect = selects.find(s => s.value === projAlpha);
    projectSelect.onChange({target: {value: ""}});
    page = await draw(app);
    assert.equal(initialAborted, true, "clearing project scope must abort in-flight list request");
    assert.ok(page.includes(memosCopy.selectProjectPrompt));

    // Resolve the superseded initial page anyway (simulating transport ignoring AbortSignal).
    resolveDelayedInitial(Response.json({data: {items: [row1, row2], nextCursor: null}, page: {next_cursor: null}}));
    page = await draw(app);
    assert.ok(page.includes(memosCopy.selectProjectPrompt), "selection prompt MUST stay visible");
    assert.ok(!page.includes("Alpha Row One"), "delayed initial list must NOT repopulate rows");
    assert.ok(!page.includes("Alpha Row Two"), "delayed initial list must NOT repopulate rows");
    const listPane1 = elements.find(e => e.props?.["data-memos-list-status"]);
    assert.equal(listPane1.props["data-memos-list-status"], "idle");

    // 2. Re-select Alpha (returns row1 + cur-2), click Load More (delayed continuation), clear project scope, resolve continuation!
    selects.find(s => s.value === "").onChange({target: {value: projAlpha}});
    page = await draw(app);
    assert.ok(page.includes("Alpha Row One"));
    click(memosCopy.more);
    page = await draw(app);
    selects.find(s => s.value === projAlpha).onChange({target: {value: ""}});
    page = await draw(app);
    assert.equal(moreAborted, true, "clearing project scope must abort in-flight continuation");
    resolveDelayedMore(Response.json({data: {items: [row2], nextCursor: null}, page: {next_cursor: null}}));
    page = await draw(app);
    assert.ok(page.includes(memosCopy.selectProjectPrompt), "selection prompt MUST stay visible after delayed continuation");
    assert.ok(!page.includes("Alpha Row One"), "delayed continuation must NOT repopulate rows");
    assert.ok(!page.includes("Alpha Row Two"), "delayed continuation must NOT repopulate rows");
    const listPane2 = elements.find(e => e.props?.["data-memos-list-status"]);
    assert.equal(listPane2.props["data-memos-list-status"], "idle");
  `);
});

test("T3-R2-03: recovering while on Handoffs shows confirmation without refetching Handoffs, then switching to Memos runs memo.get + memo.list once and handles 503 + Retry cleanly", () => {
  runInteractiveMemos(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {handoffsCopy, memosCopy} = await import("./frontend/src/i18n/ko.ts");

    const projAlpha = "11111111-1111-4111-8111-111111111111";
    const createdId = "b1b1b1b1-b1b1-4b1b-8b1b-b1b1b1b1b1b1";
    let addMode = "drop";
    let failGet = true;
    const ops = [];
    const createdDoc = {
      id: createdId, projectId: projAlpha, title: "Cross-Tab Memo", body: "Created body",
      state: "open", rowVersion: 1,
      createdAt: "2026-12-16T10:00:00.000Z", updatedAt: "2026-12-16T10:00:00.000Z", closedAt: null,
      createdBy: {kind: "user", id: null}, updatedBy: {kind: "user", id: null}, closedBy: null,
    };

    const cockpit = async (_method, input) => {
      ops.push(input.operation);
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-e28", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: projAlpha, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}]});
        case "handoff.list":
          return Response.json({data: {items: [], nextCursor: null}, page: {next_cursor: null}});
        case "memo.list":
          return Response.json({data: {items: addMode === "replay" ? [{
            id: createdDoc.id, projectId: projAlpha, title: createdDoc.title, state: createdDoc.state, rowVersion: createdDoc.rowVersion,
            createdAt: createdDoc.createdAt, updatedAt: createdDoc.updatedAt, closedAt: null,
            projectSlug: "alpha", projectDisplayName: "Alpha", projectStatus: "active", bodyPreview: createdDoc.body, bodyPreviewTruncated: false,
          }] : [], nextCursor: null}, page: {next_cursor: null}});
        case "memo.add":
          if (addMode === "drop" && !input.recover) throw new TypeError("network lost");
          assert.equal(input.recover, true);
          return Response.json({data: {memo: createdDoc, changed: true, replayed: true}});
        case "memo.get":
          assert.equal(input.arguments.params.id, createdId);
          if (failGet) return Response.json({code: "UNAVAILABLE"}, {status: 503});
          return Response.json({data: createdDoc});
        default:
          throw new Error("unexpected " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };
    const recovery = new MemoRecoveryController({storage: sessionStorageMock});

    const app = react.createElement(HandoffsMemosArea, {clients, initialSubview: "memos", recovery});
    let page = await draw(app);

    // 1. Create a memo -> lost response -> uncertain write lock.
    click(memosCopy.newMemo);
    page = await draw(app);
    [...inputs.values()].find(p => p.type === "text").onChange({target: {value: "Cross-Tab Memo"}});
    textareas[0].onChange({target: {value: "Created body"}});
    page = await draw(app);
    forms.find(f => f["aria-label"] === memosCopy.editor.createTitle).onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.replayGate.bannerHeading));

    // 2. Switch to Handoffs tab -> click Recover on shared MemoRecoveryBanner!
    click(handoffsCopy.tabs.handoffs);
    page = await draw(app);
    assert.ok(page.includes(memosCopy.replayGate.bannerHeading));
    const handoffListBeforeRecover = ops.filter(op => op === "handoff.list").length;

    addMode = "replay";
    click(memosCopy.replayGate.inspectButton);
    page = await draw(app);
    // Confirmation notice appears on Handoffs, write-lock banner clears, and ZERO Handoffs refetches occur!
    assert.ok(!page.includes(memosCopy.replayGate.bannerHeading));
    assert.equal(elements.some(e => e.props?.["data-memo-recovery-committed"] === "true"), true);
    assert.ok(page.includes(memosCopy.actions.success.replayed));
    assert.equal(ops.filter(op => op === "handoff.list").length, handoffListBeforeRecover, "recovering Memo must NOT refetch Handoffs");

    // 3. Switch back to Memos -> memo.get(createdId) + memo.list run ONCE each; 503 preserves confirmation + Retry with actions disabled!
    const opsIndexBeforeReturn = ops.length;
    click(handoffsCopy.tabs.memos);
    page = await draw(app);
    const opsAfterReturn = ops.slice(opsIndexBeforeReturn);
    assert.equal(opsAfterReturn.filter(op => op === "memo.get").length, 1, "memo.get must run exactly once on return to Memos");
    assert.equal(opsAfterReturn.filter(op => op === "memo.list").length, 1, "memo.list must run exactly once on return to Memos");
    assert.ok(page.includes(memosCopy.actions.success.replayed), "confirmation notice must stay visible on Memos");
    assert.ok(page.includes(memosCopy.detail.unavailable), "503 memo.get must show unavailable error");
    assert.equal(buttons.has(memosCopy.detail.retryRefresh), true, "Retry button must be offered");
    assert.equal(buttons.has(memosCopy.actions.edit), false, "actions must stay absent while detail failed");
    assert.equal(buttons.has(memosCopy.actions.done), false);

    // 4. Click Retry -> memo.get succeeds and shows fresh Memo detail!
    failGet = false;
    click(memosCopy.detail.retryRefresh);
    page = await draw(app);
    assert.ok(page.includes("Cross-Tab Memo"));
    assert.equal(buttons.has(memosCopy.actions.edit), true);

    // 5. Switching Handoffs -> Memos again does NOT re-show consumed confirmation or re-fetch memo.get!
    click(handoffsCopy.tabs.handoffs);
    page = await draw(app);
    assert.equal(elements.some(e => e.props?.["data-memo-recovery-committed"] === "true"), false);
    const opsBeforeSecondReturn = ops.length;
    click(handoffsCopy.tabs.memos);
    page = await draw(app);
    assert.equal(ops.slice(opsBeforeSecondReturn).filter(op => op === "memo.get").length, 0);
  `);
});

test("E29-FB-002e: MemosView automatically recovers from unavailable after Sorage daemon restart without manual refresh", () => {
  runInteractiveMemos(`
    const {MemosView} = await import("./frontend/src/memos-view.tsx");
    const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

    let sorageHealth = "unavailable";
    let listCalls = 0;

    const cockpit = async (_method, input) => {
      if (input.operation === "runtime.identity") return Response.json({data: {installationId: "inst-rec"}});
      if (input.operation === "project.list") {
        return Response.json({data: [{project: {id: "p1", slug: "alpha", displayName: "Alpha", archived: false, status: "active"}, archived: false, role: "owner"}]});
      }
      if (input.operation === "memo.list") {
        listCalls++;
        return Response.json({data: {items: [{id: "m-rec", projectId: "p1", title: "Auto Recovered Memo", state: "open", bodyPreview: "ok", bodyPreviewTruncated: false, rowVersion: 1, createdAt: "2026-12-16T10:00:00Z", updatedAt: "2026-12-16T10:00:00Z"}], nextCursor: null}});
      }
      return Response.json({data: {}});
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: sorageHealth}]}; }},
      memos: createMemosClient(queue, cockpit),
    };

    const recovery = new MemoRecoveryController();
    const app = react.createElement(MemosView, {clients, recovery});
    let page = await draw(app);
    assert.ok(page.includes(memosCopy.state.unavailable));
    assert.equal(listCalls, 0);

    // Daemon restarts in the background while user keeps Memos open.
    sorageHealth = "compatible";
    await new Promise(resolve => setTimeout(resolve, 2200));
    await draw(app);
    await draw(app);
    page = await draw(app);

    assert.ok(listCalls >= 1, "memo.list must auto-load after recovery");
    assert.ok(page.includes("Auto Recovered Memo"), "Memos must recover automatically without manual refresh");
    await draw(null);
  `);
});

for (const [label, row, expectedStateKey] of [
  ["disabled", {toolId: "sorage", health: "registered", registration: {enabled: false}}, "disabled"],
  ["incompatible", {toolId: "sorage", health: "incompatible"}, "incompatible"],
] as const) {
  test(`E34-T3: MemosView stops recovery polling across >4s backoff window on terminal ${label} health`, () => {
    runInteractiveMemos(`
      const {MemosView} = await import("./frontend/src/memos-view.tsx");
      const {MemoRecoveryController} = await import("./frontend/src/memos-recovery.ts");
      const {createMemosClient} = await import("./frontend/src/memos-client.ts");
      const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
      const {memosCopy} = await import("./frontend/src/i18n/ko.ts");

      let sorageRow = {toolId: "sorage", health: "compatible"};
      let healthCalls = 0;

      const cockpit = async (_method, input) => {
        if (input.operation === "runtime.identity") return Response.json({data: {installationId: "inst-term"}});
        if (input.operation === "project.list") {
          return Response.json({error: "daemon down"}, {status: 503});
        }
        return Response.json({data: {}});
      };

      const queue = createCockpitInvokeQueue(cockpit);
      const clients = {
        settings: {async listTools() { healthCalls++; return {tools: [sorageRow]}; }},
        memos: createMemosClient(queue, cockpit),
      };

      const recovery = new MemoRecoveryController();
      const app = react.createElement(MemosView, {clients, recovery});
      let page = await draw(app);
      assert.ok(page.includes(memosCopy.state.unavailable));

      // First 2s probe reads terminal health; draw() transitions to terminal state and cancels the scheduled 4s backoff timer.
      sorageRow = ${JSON.stringify(row)};
      await new Promise(resolve => setTimeout(resolve, 2200));
      page = await draw(app);
      assert.ok(page.includes(memosCopy.state[${JSON.stringify(expectedStateKey)}]));
      const callsAtStop = healthCalls;

      // Wait >4s (past the 2s -> 4s second backoff step at t=6s) to prove polling actually stopped.
      await new Promise(resolve => setTimeout(resolve, 4400));
      await draw(app);
      assert.equal(healthCalls, callsAtStop, "recovery polling MUST stop on terminal " + ${JSON.stringify(label)} + " health across the 4s backoff window");
      await draw(null);
    `);
  }, 15000);
}

test("source guard: zero unsafe HTML sinks, zero localStorage/indexedDB, sessionStorage confined to memos-storage.ts, zero .recovery property access, zero direct fetch/Watch, and zero excluded Sorage routes in memos-*.ts(x)", () => {
  const dir = fileURLToPath(new URL(".", import.meta.url));
  const files = readdirSync(dir)
    .filter(name => /^memos-.*\.(ts|tsx)$/.test(name) && !name.includes(".test."))
    .sort();
  expect(files).toEqual(["memos-client.ts", "memos-model.ts", "memos-recovery.ts", "memos-storage.ts", "memos-view.tsx"]);

  const forbidden: [string, RegExp][] = [
    ["dangerouslySetInnerHTML", /\bdangerouslySetInnerHTML\b/],
    ["innerHTML", /\binnerHTML\b/],
    ["outerHTML", /\bouterHTML\b/],
    ["document.write", /\bdocument\.write\b/],
    ["iframe", /<\s*iframe\b/i],
    ["srcdoc", /\bsrcdoc\b/i],
    ["localStorage", /\blocalStorage\b/],
    ["indexedDB", /\bindexedDB\b/],
    ["direct fetch", /\bfetch\s*\(/],
    ["Watch call", /request\s*\(\s*["']Watch["']/],
    ["asUser in memos", /\basUser\b/],
    ["browser Idempotency-Mode header", /["']Idempotency-Mode["']/i],
    [".recovery property access", /\.recovery\b|\[["']recovery["']\]/],
    ["excluded compose/upload/diagnostics", /\b(?:handoff\.upload|handoff\.import_path|handoff\.revise|handoff\.artifact\.reveal|diagnostics\.get|vault\.move|token\.rotate)\b/],
  ];

  for (const name of files) {
    const src = readFileSync(join(dir, name), "utf8");
    const withoutStrings = src.replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`/g, '""');
    for (const [label, pattern] of forbidden) {
      const target = label === ".recovery property access" ? withoutStrings : src;
      expect({file: name, label, matched: pattern.test(target)}).toEqual({file: name, label, matched: false});
    }
    if (name !== "memos-storage.ts") {
      expect({file: name, label: "sessionStorage outside memos-storage.ts", matched: /\bsessionStorage\b/.test(src)}).toEqual({
        file: name,
        label: "sessionStorage outside memos-storage.ts",
        matched: false,
      });
    }
  }
});
