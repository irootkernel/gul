import {expect, test} from "bun:test";
import {runInProcessScenario} from "../test-support/dom-harness";
import {mergeCatalogEntries} from "./catalog";
import {createHaeryongClient} from "./client";
import {
  clearPendingDraftAction,
  draftPendingStorageKey,
  isAcceptedOperationReply,
  loadPendingDraftAction,
  resolveDraftPublish,
  savePendingDraftAction,
} from "./draft-reader";
import {findActiveDraftForDocument} from "./published-reader";
import type {LibraryDocument, LibraryDraft} from "./types";
import {LibraryViewerChannel} from "../library-viewer";
import {prepareLibraryBlob, type LibraryRequest} from "../platform/library-transport";
import {libraryConsoleRoute, libraryConsoleSection, libraryDraftSelection, libraryViewURL} from "../read-router";

const projId = "10000000-0000-0000-0000-000000000000";
const docId = "10000000-0000-0000-0000-000000000001";
const verId = "10000000-0000-0000-0000-000000000002";
const draftId = "10000000-0000-0000-0000-000000000003";

test("libraryConsoleRoute and libraryConsoleSection handle ?status=unpublished|all, /drafts/{id}, and /wiki", () => {
  const pubDefault = libraryConsoleRoute({pathname: "/cockpit/library", search: "?status=published"});
  expect(pubDefault).toEqual({scope: "", url: "/cockpit/library"});

  const unpub = libraryConsoleRoute({pathname: "/cockpit/library/w/ws1", search: "?status=unpublished"});
  expect(unpub).toEqual({scope: "ws1", url: "/cockpit/library/w/ws1?status=unpublished"});
  expect(libraryConsoleSection(unpub!, "/cockpit/library/w/ws1")).toBe("catalog");

  const draftRoute = libraryConsoleRoute({pathname: "/cockpit/library/w/ws1/drafts/" + draftId, search: "?page=guide%2Fintro.html"});
  expect(draftRoute).toEqual({
    scope: "ws1",
    url: "/cockpit/library/w/ws1/drafts/" + draftId + "?page=guide%2Fintro.html",
    draft: {workspace: "ws1", draftId, page: "guide/intro.html"},
  });
  expect(libraryConsoleSection(draftRoute!, "/cockpit/library/w/ws1")).toBe("draft");

  const wiki = libraryConsoleRoute({pathname: "/cockpit/library/wiki", search: ""});
  expect(wiki).toEqual({scope: "", url: "/cockpit/library/wiki"});
  expect(libraryConsoleSection(wiki!, "/cockpit/library")).toBe("wiki");

  const viewUrl = libraryViewURL({draftId, workspace: "ws1", page: "index.html", query: "", fragment: ""});
  expect(viewUrl).toContain("draft_id=" + draftId);
  expect(libraryDraftSelection("?draft_id=" + draftId + "&workspace=ws1&page=index.html")).toEqual({
    draftId, workspace: "ws1", page: "index.html", query: "", fragment: "",
  });
});

test("mergeCatalogEntries preserves 발행됨/미발행 filters, DraftView title/default_page, revisit flag, and deduplication", () => {
  const doc: LibraryDocument = {
    document_id: docId,
    project_id: projId,
    title: "Published Spec",
    lifecycle: "active",
    latest_version_id: verId,
    revision: 1,
    updated_at: "2026-12-20T01:00:00Z",
    revisit: true,
    review_state: "reviewed",
    etag: '"d1"',
  };
  const draftReady: LibraryDraft = {
    draft_id: draftId,
    project_id: projId,
    document_id: null,
    base_version_id: null,
    state: "ready",
    revision: 2,
    etag: '"dr2"',
    created_at: "2026-12-20T02:00:00Z",
    updated_at: "2026-12-20T02:10:00Z",
    title: "Candidate Draft Title",
    default_page: "draft/start.html",
  };
  const draftRejected: LibraryDraft = {...draftReady, draft_id: "10000000-0000-0000-0000-000000000099", state: "rejected"};

  expect(mergeCatalogEntries("published", [doc], [draftReady]).map(e => e.kind)).toEqual(["published"]);
  const unpub = mergeCatalogEntries("unpublished", [doc], [draftReady, draftReady, draftRejected]);
  expect(unpub).toHaveLength(1);
  expect(unpub[0]).toMatchObject({kind: "unpublished", title: "Candidate Draft Title"});

  const merged = mergeCatalogEntries("all", [doc], [draftReady]);
  expect(merged.map(e => e.kind)).toEqual(["unpublished", "published"]);
  expect(merged[1]).toMatchObject({kind: "published", revisit: true});
});

test("resolveDraftPublish separates versionDetail lookup retry from publish completion when document_id is null", async () => {
  let failLookup = true;
  const client = createHaeryongClient(async (_op, input) => {
    const path = (input as {path: string}).path;
    if (path === "/api/v1/versions/" + verId) {
      if (failLookup) return Response.json({error: {code: "unavailable"}}, {status: 503});
      return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: '"v1"'}});
    }
    return Response.json({data: {}});
  }, "ws1");

  const publishedNewDoc: LibraryDraft = {
    draft_id: draftId,
    project_id: projId,
    document_id: null,
    base_version_id: null,
    published_version_id: verId,
    state: "published",
    revision: 1,
    etag: '"dpub"',
    created_at: "2026-12-20T01:00:00Z",
    updated_at: "2026-12-20T01:05:00Z",
  };
  expect(await resolveDraftPublish(client, publishedNewDoc)).toEqual({kind: "retry-lookup", publishedVersionId: verId});
  failLookup = false;
  expect(await resolveDraftPublish(client, publishedNewDoc)).toEqual({kind: "reader", documentId: docId, versionId: verId});
});

test("prepareLibraryBlob downloads draft files via get-drafts-id-file with revision query", async () => {
  const request: LibraryRequest = async (op, input) => {
    expect(op).toBe("Download");
    expect(input).toEqual({
      workspace: "ws1",
      tool: "haeryong",
      operation: "get-drafts-id-file",
      arguments: {params: {id: draftId}, query: {revision: "4", path: "guide/spec.md"}},
    });
    return new Response("hello draft", {
      headers: {
        "Content-Type": "application/octet-stream",
        "X-Content-Type-Options": "nosniff",
        "Content-Length": "11",
        "Content-Disposition": "attachment; filename=spec.md; filename*=UTF-8''spec.md",
      },
    });
  };
  const blob = await prepareLibraryBlob(request, {workspace: "ws1", draft_id: draftId, revision: 4}, {path: "guide/spec.md", size_bytes: 11}, new AbortController().signal);
  try {
    expect(blob.name).toBe("spec.md");
    expect(await (await fetch(blob.url)).text()).toBe("hello draft");
  } finally {
    URL.revokeObjectURL(blob.url);
  }
});

test("LibraryViewerChannel in draft mode accepts draft_id/opaque binding with origin null and session_proof", () => {
  const frame = {postMessage() {}} as unknown as Window;
  const proof = "b".repeat(64);
  const channel = new LibraryViewerChannel({
    frame,
    parentOrigin: "https://gul.test",
    sessionId: "s-draft",
    sessionProof: proof,
    sessionToken: "tok123",
    generation: 1,
    document: draftId,
    version: draftId,
    draft: true,
    firstPage: "index.html",
    logicalRoute: "https://gul.test/cockpit/library/drafts/" + draftId,
    location: () => {},
    ready: () => {},
    display: () => {},
  });
  expect(channel.accept({
    source: frame,
    origin: "null",
    data: {
      type: "viewer.loaded",
      announcement_id: crypto.randomUUID(),
      render_instance_id: crypto.randomUUID(),
      document_id: draftId,
      version_id: draftId,
      session_id: "s-draft",
      session_proof: proof,
      page_path: "index.html",
      location: {page_path: "index.html", page_query: "", page_fragment: ""},
    },
  })).toBe(true);
});

test("LibraryViewerChannel in draft mode accepts opaque DraftChannel version_id distinct from draft_id and existing document_id", async () => {
  let connectMsg: Record<string, unknown> | undefined;
  let transferredPort: MessagePort | undefined;
  const frame = {
    postMessage(data: Record<string, unknown>, _origin: string, transfer?: Transferable[]) {
      connectMsg = data;
      transferredPort = transfer?.[0] as MessagePort | undefined;
    },
  } as unknown as Window;
  const proof = "c".repeat(64);
  const opaqueDraftChannel = "f1f6681a-0000-4000-8000-000000000099";
  let isReady = false;
  const channel = new LibraryViewerChannel({
    frame,
    parentOrigin: "https://gul.test",
    sessionId: "s-draft-opaque",
    sessionProof: proof,
    sessionToken: "tok456",
    generation: 2,
    document: docId,
    version: opaqueDraftChannel,
    draft: true,
    draftId,
    firstPage: "index.html",
    logicalRoute: "https://gul.test/cockpit/library/drafts/" + draftId,
    location: () => {},
    ready: r => {isReady = r;},
    display: () => {},
  });
  const renderInstanceId = crypto.randomUUID();
  expect(channel.accept({
    source: frame,
    origin: "null",
    data: {
      type: "viewer.loaded",
      announcement_id: crypto.randomUUID(),
      render_instance_id: renderInstanceId,
      document_id: draftId,
      version_id: opaqueDraftChannel,
      session_id: "s-draft-opaque",
      session_proof: proof,
      page_path: "index.html",
      location: {page_path: "index.html", page_query: "", page_fragment: ""},
    },
  })).toBe(true);
  const binding = connectMsg?.binding as Record<string, unknown> | undefined;
  expect(binding?.document_id).toBe(draftId);
  expect(binding?.version_id).toBe(opaqueDraftChannel);
  expect(transferredPort).toBeDefined();
  transferredPort!.postMessage({
    protocol_version: "1.0",
    document_id: draftId,
    version_id: opaqueDraftChannel,
    page_path: "index.html",
    render_instance_id: renderInstanceId,
    session_id: "s-draft-opaque",
    sequence: 1,
    type: "viewer.ready",
    payload: {profile: "html_js_v1"},
  });
  await new Promise(resolve => setTimeout(resolve, 25));
  expect(isReady).toBe(true);
  channel.dispose();
  transferredPort!.close();
});

test("findActiveDraftForDocument follows next_cursor past page 1", async () => {
  const otherDraft: LibraryDraft = {
    draft_id: "10000000-0000-0000-0000-000000000088",
    project_id: projId,
    document_id: "10000000-0000-0000-0000-000000000077",
    base_version_id: null,
    state: "ready",
    revision: 1,
    etag: '"d0"',
    created_at: "2026-12-20T01:00:00Z",
    updated_at: "2026-12-20T01:00:00Z",
  };
  const targetDraft: LibraryDraft = {
    ...otherDraft,
    draft_id: draftId,
    document_id: docId,
    state: "preparing",
    etag: '"d2"',
  };
  const queries: string[] = [];
  const client = createHaeryongClient(async (_op, input) => {
    const path = (input as {path: string}).path;
    queries.push(path);
    if (!path.includes("cursor=p2")) {
      return Response.json({data: {items: [otherDraft], next_cursor: "p2"}});
    }
    return Response.json({data: {items: [targetDraft], next_cursor: null}});
  }, "ws1");
  const found = await findActiveDraftForDocument(client, docId);
  expect(found?.draft_id).toBe(draftId);
  expect(queries).toEqual(["/api/v1/drafts", "/api/v1/drafts?cursor=p2"]);
});

test("pending draft state helpers and isAcceptedOperationReply persist in-memory + history.state for 202 payloads", () => {
  const origHistoryDesc = Object.getOwnPropertyDescriptor(globalThis, "history");
  let state: unknown = {preserved: true};
  Object.defineProperty(globalThis, "history", {
    configurable: true,
    writable: true,
    value: {
      get state() { return state; },
      replaceState(next: unknown) { state = next; },
    },
  });
  try {
    expect(draftPendingStorageKey("ws1", draftId)).toBe(`gul.library.draft.pending:ws1:${draftId}`);
    savePendingDraftAction("ws1", draftId, {key: "op-1", action: "reject"});
    expect(loadPendingDraftAction("ws1", draftId)).toEqual({key: "op-1", action: "reject"});
    expect((state as {preserved?: boolean; gulLibraryDraftPending?: Record<string, unknown>}).preserved).toBe(true);
    expect((state as {gulLibraryDraftPending?: Record<string, unknown>}).gulLibraryDraftPending?.[draftPendingStorageKey("ws1", draftId)]).toEqual({key: "op-1", action: "reject"});
    clearPendingDraftAction("ws1", draftId);
    expect(loadPendingDraftAction("ws1", draftId)).toBeUndefined();
    expect((state as {gulLibraryDraftPending?: Record<string, unknown>}).gulLibraryDraftPending?.[draftPendingStorageKey("ws1", draftId)]).toBeUndefined();
    expect(isAcceptedOperationReply(202, {operation_id: "op-1", state: "accepted"})).toBe(true);
    expect(isAcceptedOperationReply(200, {draft_id: draftId, state: "ready"})).toBe(false);
  } finally {
    clearPendingDraftAction("ws1", draftId);
    if (origHistoryDesc) Object.defineProperty(globalThis, "history", origHistoryDesc);
    else Reflect.deleteProperty(globalThis, "history");
  }
});

function runIsolatedReactScenario(scenario: string) {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    let cursor = 0, hooksInitialized = false, prevDeps = [], cleanups = [], refresh;
    const slots = [];
    const slot = value => {
      const index = cursor++;
      if (!(index in slots)) slots[index] = value;
      return index;
    };
    const depsChanged = (a, b) => !a || !b || a.length !== b.length || a.some((v, i) => !Object.is(v, b[i]));
    const pendingEffects = [];
    const reactExports = {...react};
    mock.module("react", () => ({
      ...reactExports,
      useState(value) {
        const index = slot(typeof value === "function" ? value() : value);
        return [slots[index], next => {slots[index] = typeof next === "function" ? next(slots[index]) : next;}];
      },
      useRef(value) {return slots[slot({current: value})];},
      useLayoutEffect(effect, deps) {
        const index = slot(undefined);
        if (depsChanged(prevDeps[index], deps)) {
          prevDeps[index] = deps;
          cleanups[index]?.();
          cleanups[index] = effect();
        }
      },
      useEffect(effect, deps) {
        const index = slot(undefined);
        if (!hooksInitialized || depsChanged(prevDeps[index], deps)) {
          prevDeps[index] = deps;
          pendingEffects.push(() => {
            cleanups[index]?.();
            cleanups[index] = effect();
          });
        }
      },
    }));
    const flushEffects = () => {
      hooksInitialized = true;
      while (pendingEffects.length > 0) {
        const fn = pendingEffects.shift();
        fn();
      }
    };
    globalThis.location = {origin: "https://gul.test", protocol: "https:", pathname: "/cockpit/library", search: "", hash: "", reload() {}, assign() {}};
    let historyState = null;
    globalThis.history = {
      get state() {return historyState;},
      replaceState(next) {historyState = next;},
      pushState(next) {historyState = next;},
    };
    const docListeners = new Map();
    const winListeners = new Map();
    globalThis.window = {
      location: globalThis.location,
      addEventListener: (t, fn) => {winListeners.set(t, [...(winListeners.get(t) ?? []), fn]);},
      removeEventListener: (t, fn) => {winListeners.set(t, (winListeners.get(t) ?? []).filter(f => f !== fn));},
      dispatchEvent: ev => {
        (winListeners.get(ev.type) ?? []).forEach(fn => fn(ev));
        return true;
      },
    };
    const meta = (name, content) => ({content});
    globalThis.document = {
      hidden: false,
      querySelector: sel => sel.includes("gul-library-content-origins") ? meta("origins", "policy-key-1") : meta("ws", "ws1"),
      addEventListener: (t, fn) => {docListeners.set(t, [...(docListeners.get(t) ?? []), fn]);},
      removeEventListener: (t, fn) => {docListeners.set(t, (docListeners.get(t) ?? []).filter(f => f !== fn));},
      createElement: tag => {
        const attrs = {};
        return {
          tagName: tag.toUpperCase(),
          setAttribute: (k, v) => {attrs[k] = v;},
          getAttribute: k => attrs[k],
          remove() {},
          contentWindow: {postMessage() {}},
        };
      },
    };
    const nodes = value => Array.isArray(value) ? value.flatMap(nodes) : value?.props ? [value, ...nodes(value.props.children)] : [];
    const register = work => {refresh = work; return () => {};};
    const ticks = async () => {for (let i = 0; i < 6; i++) await new Promise(r => setImmediate(r));};
    const draftId = "10000000-0000-0000-0000-000000000003";
    const docId = "10000000-0000-0000-0000-000000000001";
    const verId = "10000000-0000-0000-0000-000000000002";
    const projId = "10000000-0000-0000-0000-000000000000";
    const {clearPendingDraftAction: __resetPending} = await import("./frontend/src/library/draft-reader.tsx");
    __resetPending("ws1", "d1");
    __resetPending("ws1", draftId);
    try {
    ${scenario}
    } finally {
      __resetPending("ws1", "d1");
      __resetPending("ws1", draftId);
      cleanups.forEach(fn => fn?.());
    }
  `;
  return runInProcessScenario(script);
}

test("DraftReaderView clears confirmation on SSE revision change, scopes /jobs, and handles 202 + persisted uncertain actions", () => {
  return runIsolatedReactScenario(`
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    let revision = 1, etag = "\\"draft-1\\"", state = "ready", publishedVersionId = null;
    let publishCalls = 0, rejectCalls = 0, opState = "accepted", rejectFail = false;
    const jobQueries = [];
    const requests = [];
    const client = createHaeryongClient(async (_op, input) => {
      const req = input;
      requests.push([req.method, req.path, req.headers?.["If-Match"]]);
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: docId, base_version_id: verId,
          published_version_id: publishedVersionId, state, revision, etag,
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Fixture Draft", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/jobs")) {
        jobQueries.push(req.path);
        return Response.json({data: {items: [], next_cursor: null}});
      }
      if (req.method === "GET" && req.path.includes("/files")) {
        return Response.json({data: {items: [], next_cursor: null}});
      }
      if (req.method === "GET" && req.path.includes("/history")) {
        return Response.json({data: {items: [], next_cursor: null}});
      }
      if (req.method === "POST" && req.path.endsWith("/publish")) {
        publishCalls++;
        return Response.json({data: {operation_id: "op-pub-1", key: "op-pub-1", state: "accepted"}}, {status: 202});
      }
      if (req.method === "POST" && req.path.endsWith("/reject")) {
        rejectCalls++;
        if (rejectFail) return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
        return Response.json({data: {operation_id: "op-rej-1", key: "op-rej-1", state: "accepted"}}, {status: 202});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/operations/")) {
        return Response.json({data: {operation_id: req.path.split("/").pop(), state: opState}});
      }
      return Response.json({data: {}});
    }, "ws1");
    const baseProps = {
      request: async () => Response.json({}), client, workspace: "ws1", base: "/cockpit/library/w/ws1",
      draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
    };
    const render = () => {
      cursor = 0;
      const out = nodes(DraftReaderView(baseProps));
      flushEffects();
      return out;
    };
    render();
    await ticks();
    assert.equal(jobQueries.length >= 1, true);
    assert.equal(jobQueries[0], "/api/v1/jobs?context_ref=aq%3Ahaeryong%3Adraft%3A" + draftId);
    // Open publish confirm dialog pinned to r1 / draft-1.
    render().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    assert.equal(render().some(n => n.props?.role === "alertdialog"), true);
    // SSE bumps revision to r2 -> confirmation must close cleanly and not send r1/r2 publish.
    revision = 2; etag = "\\"draft-2\\"";
    await refresh();
    await ticks();
    const afterSSE = render();
    assert.equal(afterSSE.some(n => n.props?.role === "alertdialog"), false);
    assert.equal(afterSSE.some(n => n.props?.className === "library-revision-banner"), true);
    assert.equal(publishCalls, 0);
    // Re-open confirm on r2 and receive 202 Accepted: state must remain "ready" and persist op-pub-1.
    afterSSE.find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    render().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await ticks();
    assert.equal(publishCalls, 1);
    const pendingTree = render();
    assert.equal(pendingTree.some(n => n.props?.["data-draft-state"] === "failed"), false);
    assert.equal(pendingTree.some(n => n.type === "button" && n.props.children === "발행 결과 다시 확인"), true);
    assert.equal(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId]?.key, "op-pub-1");
    // Reconcile once draft becomes published -> clears pending state.
    state = "published"; publishedVersionId = verId; opState = "completed";
    await render().find(n => n.type === "button" && n.props.children === "발행 결과 다시 확인").props.onClick();
    await ticks();
    assert.equal(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId], undefined);
    assert.equal(render().some(n => n.props?.["data-draft-state"] === "published"), true);
    // Reset to ready, test failed reject -> persisted uncertain reject -> reconcile clears on rejected.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    state = "ready"; revision = 3; etag = "\\"draft-3\\""; publishedVersionId = null; rejectFail = true;
    render();
    await ticks();
    render().find(n => n.type === "button" && n.props.children === "거부").props.onClick();
    render().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await ticks();
    assert.equal(rejectCalls, 1);
    const persisted = historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId];
    assert.equal(persisted.action, "reject");
    assert.equal(render().some(n => n.type === "button" && n.props.children === "거부 결과 다시 확인"), true);
    // Remount picks up persisted uncertain reject from pending Map / history.state.
    slots.length = 0; prevDeps.length = 0; hooksInitialized = false;
    state = "rejected"; opState = "completed";
    render();
    await ticks();
    assert.equal(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId], undefined);
    assert.equal(render().some(n => n.props?.["data-draft-state"] === "rejected"), true);
  `);
});

test("LibraryViewerShell candidate switch invalidates in-flight Open, closes stale session, and opens new candidate", () => {
  return runIsolatedReactScenario(`
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const draftA = "10000000-0000-0000-0000-00000000000a";
    const draftB = "10000000-0000-0000-0000-00000000000b";
    const sessA = "10000000-0000-0000-0000-00000000010a";
    const sessB = "10000000-0000-0000-0000-00000000010b";
    let resolveOpenA;
    const closedSessions = [];
    const openedTargets = [];
    const mountedFrames = [];
    const fakeContainer = {append(el) {mountedFrames.push(el);}};
    const request = async (op, body, opts) => {
      if (op === "ReadBootstrap") {
        return Response.json({page: "index.html", policy_key: "policy-key-1", state: "ready", files: []});
      }
      if (op === "Open") {
        openedTargets.push(body.draft_id);
        if (body.draft_id === draftA) {
          return await new Promise(resolve => {
            resolveOpenA = () => resolve(Response.json({
              session_id: sessA, delivery: "single_port_opaque_sandbox",
              session_proof: "a".repeat(64),
              content_base_url: "/rd/" + "a".repeat(36) + "/",
              entry_url: "/rd/" + "a".repeat(36) + "/index.html",
              draft_id: draftA, page: "index.html",
              lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
            }, {status: 201}));
          });
        }
        return Response.json({
          session_id: sessB, delivery: "single_port_opaque_sandbox",
          session_proof: "b".repeat(64),
          content_base_url: "/rd/" + "b".repeat(36) + "/",
          entry_url: "/rd/" + "b".repeat(36) + "/index.html",
          draft_id: draftB, page: "index.html",
          lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Renew") {
        return Response.json({
          state: "active",
          session_id: body.session_id,
          lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        });
      }
      if (op === "Close") {
        closedSessions.push(body.session_id);
        return new Response(null, {status: 204});
      }
      if (op === "Watch") {
        const stream = new ReadableStream({
          start(controller) {
            opts?.signal?.addEventListener("abort", () => {
              try { controller.close(); } catch {}
            }, {once: true});
          },
        });
        return new Response(stream, {status: 200});
      }
      return Response.json({});
    };
    let currentDraft = draftA;
    let resolveBootB;
    const openedPayloads = [];
    const reqWithBootstrap = async (op, body, opts) => {
      if (op === "ReadBootstrap") {
        if (body.draft_id === draftA) {
          return Response.json({page: "a.html", policy_key: "key-A", state: "ready", files: []});
        }
        return await new Promise(resolve => {
          resolveBootB = () => resolve(Response.json({page: "b.html", policy_key: "key-B", state: "ready", files: []}));
        });
      }
      if (op === "Open") {
        openedPayloads.push(body);
      }
      return await request(op, body, opts);
    };
    const render = () => {
      cursor = 0;
      const out = LibraryViewerShell({
        request: reqWithBootstrap,
        embedded: {kind: "draft", workspace: "ws1", draftId: currentDraft, ifMatch: '"d1"', revision: 1},
      });
      // Wire container ref slot (second ref in LibraryViewerShell: selection=0, container=1).
      if (slots[1]?.current === null) slots[1].current = fakeContainer;
      flushEffects();
      return out;
    };
    // 1. Initial mount fetches ReadBootstrap; 2nd render triggers auto-open for draftA.
    render();
    await ticks();
    render();
    await ticks();
    assert.deepEqual(openedTargets, [draftA]);
    assert.equal(openedPayloads[0].page, "a.html");
    assert.equal(openedPayloads[0].content_origins_key, "key-A");
    // 2. Switch candidate to draftB while both Open(draftA) and ReadBootstrap(draftB) are pending.
    currentDraft = draftB;
    render();
    await ticks();
    render();
    await ticks();
    assert.equal(mountedFrames.length, 0);
    assert.deepEqual(openedTargets, [draftA]);
    // 3. Resolve stale Open A BEFORE ReadBootstrap(draftB): must Close sessA and NOT call Open(draftB) with A's bootstrap!
    resolveOpenA();
    await ticks();
    render();
    await ticks();
    assert.deepEqual(closedSessions, [sessA]);
    assert.deepEqual(openedTargets, [draftA]);
    // 4. Now resolve ReadBootstrap(draftB): auto-opens draftB once with b.html / key-B.
    resolveBootB();
    await ticks();
    render();
    await ticks();
    assert.deepEqual(openedTargets, [draftA, draftB]);
    assert.equal(openedPayloads[1].page, "b.html");
    assert.equal(openedPayloads[1].content_origins_key, "key-B");
    assert.equal(mountedFrames.length, 1);
    cleanups.forEach(fn => fn?.());
  `);
});

test("DraftReaderView does not lock on 429, clears lock when /operations 404 + ready, and triggers NativeReplaceDraft", () => {
  return runIsolatedReactScenario(`
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    let revision = 1, etag = "\\"draft-1\\"", state = "ready", failMode = "429";
    const panelCalls = [];
    const transport = async (op, input) => {
      const req = input;
      if (op === "PanelNativeReplaceDraft") {
        panelCalls.push([op, input]);
        const stream = new ReadableStream({
          start(ctrl) {
            ctrl.enqueue(new TextEncoder().encode(JSON.stringify({reference: "ref-1", phase: "replaced", files: 2}) + "\\n"));
            ctrl.close();
          },
        });
        revision = 2; etag = "\\"draft-2\\"";
        return new Response(stream, {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: docId, base_version_id: verId,
          published_version_id: null, state, revision, etag,
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Fixture Draft", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && (req.path.startsWith("/api/v1/jobs") || req.path.includes("/files") || req.path.includes("/history"))) {
        return Response.json({data: {items: [], next_cursor: null}});
      }
      if (req.method === "POST" && req.path.endsWith("/publish")) {
        if (failMode === "429") {
          return Response.json({error: {code: "BUSY", class: "retry"}}, {status: 429, headers: {"X-Request-Id": "req-429"}});
        }
        if (failMode === "503") {
          return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
        }
        state = "published";
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: docId, base_version_id: verId,
          published_version_id: verId, state: "published", revision: 2, etag: "\\"draft-2\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:01Z",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/operations/")) {
        return Response.json({error: {code: "NOT_FOUND"}}, {status: 404});
      }
      return Response.json({data: {}});
    };
    const client = createHaeryongClient(transport, "ws1");
    const render = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: transport, client, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render();
    await ticks();
    // 1. Trigger 429 rejection -> Publish button must stay enabled (not locked).
    render().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    await render().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await ticks();
    assert.equal(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId], undefined);
    const pubAfter429 = render().find(n => n.type === "button" && n.props.children === "발행");
    assert.equal(Boolean(pubAfter429.props.disabled), false);
    // 2. Trigger 503 uncertain -> /operations 404 + ready clears uncertain lock automatically.
    failMode = "503";
    pubAfter429.props.onClick();
    await render().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await ticks();
    assert.equal(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId], undefined);
    assert.equal(Boolean(render().find(n => n.type === "button" && n.props.children === "발행").props.disabled), false);
    // 3. Mac-local folder replacement calls NativeReplaceDraft and bumps revision.
    render().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    await render().find(n => n.type === "button" && n.props.children === "폴더로 후보 교체…").props.onClick();
    await ticks();
    assert.equal(panelCalls.length, 1);
    assert.equal(panelCalls[0][1].draft_id, draftId);
    assert.equal(panelCalls[0][1].if_match, "\\"draft-1\\"");
    assert.equal(revision, 2);
    cleanups.forEach(fn => fn?.());
  `);
});

test("PublishedReaderView reconciles 202 Review/Revisit and resolves Context references/backlinks including 410 TARGET_GONE", () => {
  return runIsolatedReactScenario(`
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    let revState = "unreviewed", revFlag = false;
    const openedPaths = [];
    const transport = async (_op, input) => {
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/documents/" + docId) {
        return Response.json({data: {document_id: docId, project_id: projId, title: "Doc", lifecycle: "active", latest_version_id: verId, revision: 1, updated_at: "2026-12-20T00:00:00Z", etag: "\\"d1\\""}});
      }
      if (req.method === "GET" && req.path === "/api/v1/versions/" + verId) {
        return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"v1\\""}});
      }
      if (req.method === "GET" && req.path === "/api/v1/documents/" + docId + "/versions") {
        return Response.json({data: {items: [{version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"v1\\""}], next_cursor: null}});
      }
      if (req.method === "GET" && req.path === "/api/v1/versions/" + verId + "/files") {
        return Response.json({data: {items: [], next_cursor: null}});
      }
      if (req.method === "GET" && req.path === "/api/v1/versions/" + verId + "/references") {
        return Response.json({data: {items: [
          {reference_id: "ref-ok", label: "Fixture reference", resolution: "resolved", reader_url: "/documents/" + docId + "/versions/" + verId},
          {reference_id: "ref-gone", label: "Gone reference", resolution: "tombstoned", reader_url: null},
        ], next_cursor: null}});
      }
      if (req.method === "GET" && req.path === "/api/v1/versions/" + verId + "/backlinks") {
        return Response.json({data: {items: [
          {edge_id: "edge-1", reference_id: "ref-back", label: "Fixture backlink", reader_url: "/documents/" + docId + "/versions/" + verId},
        ], next_cursor: null}});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/versions/" + verId + "/references/resolve")) {
        return Response.json({error: {code: "TARGET_GONE"}}, {status: 410, headers: {"X-Request-Id": "req-410"}});
      }
      if (req.method === "GET" && req.path === "/api/v1/versions/" + verId + "/review") {
        return Response.json({data: {exists: true, etag: "\\"r1\\"", revision: 1, value: {state: revState, reviewed_at: null}}});
      }
      if (req.method === "PUT" && req.path === "/api/v1/versions/" + verId + "/review") {
        revState = "reviewing";
        return Response.json({data: {operation_id: "op-rev", state: "accepted"}}, {status: 202});
      }
      if (req.method === "GET" && req.path === "/api/v1/documents/" + docId + "/revisit") {
        return Response.json({data: {exists: true, etag: "\\"rv1\\"", revision: 1, value: {flag: revFlag}}});
      }
      if (req.method === "PUT" && req.path === "/api/v1/documents/" + docId + "/revisit") {
        revFlag = true;
        return Response.json({data: {operation_id: "op-revisit", state: "accepted"}}, {status: 202});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts")) {
        return Response.json({data: {items: [], next_cursor: null}});
      }
      return Response.json({data: {}});
    };
    const client = createHaeryongClient(transport, "ws1");
    const render = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: transport, client, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: docId, versionId: verId, query: "", fragment: "", features: {}, desktop: true,
        panel: undefined, note: undefined, deleteNote: undefined, stepUp: undefined,
        navigate: () => {}, onOpenPath: p => openedPaths.push(p), register, onChanged: () => {}, readerControls: null,
      }));
      flushEffects();
      return out;
    };
    render();
    await ticks();
    // 1. 202 Review update reconciles via GET and renders reviewing cleanly.
    render().find(n => n.type === "button" && n.props.children === "검토").props.onClick();
    await render().find(n => n.type === "button" && n.props.children === "검토 시작").props.onClick();
    await ticks();
    assert.equal(render().some(n => n.type === "p" && JSON.stringify(n.props.children).includes("reviewing")), true);
    // 2. 202 Revisit toggle reconciles via GET and renders flag cleanly.
    render().find(n => n.type === "button" && n.props.children === "다시 보기").props.onClick();
    await render().find(n => n.type === "button" && n.props.children === "다시 볼 문서로 표시").props.onClick();
    await ticks();
    assert.equal(render().some(n => n.type === "button" && n.props.children === "다시 보기 해제"), true);
    // 3. Context drawer renders References + Backlinks and surfaces 410 TARGET_GONE on tombstoned reference.
    render().find(n => n.type === "button" && n.props.children === "정보").props.onClick();
    const ctxTree = render();
    assert.equal(ctxTree.some(n => n.type === "button" && n.props.children === "Fixture reference"), true);
    assert.equal(ctxTree.some(n => n.type === "button" && n.props.children === "Fixture backlink"), true);
    await ctxTree.find(n => n.type === "button" && n.props.children === "Gone reference").props.onClick();
    await ticks();
    const errTree = render();
    const errNode = errTree.find(n => typeof n.type === "function" && n.type.name === "ErrorCard");
    assert.equal(Boolean(errNode), true);
    assert.equal(errNode.props.error?.status, 410);
    assert.equal(errNode.props.error?.code, "TARGET_GONE");
    assert.equal(openedPaths.length, 0);
    cleanups.forEach(fn => fn?.());
  `);
});

test("R3 remediations: ReadBootstrap resolves omitted published_version_id, 409 OUTCOME_UNKNOWN manual unlock, confirm focus return, openNativeLibrary draft_id, gul-library-navigate preserves lease, and PublishedReaderView clears stale state", () => {
  return runIsolatedReactScenario(`
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createBrowserAuth} = await import("./frontend/src/auth-client.ts");

    // 1. DraftReaderView: published draft omitting published_version_id never calls ReadBootstrap
    //    and offers the honest document versions link; 409 OUTCOME_UNKNOWN shows manual unlock button;
    //    confirm dialog restores focus on Escape.
    let draftState = "published", opStatus = 200, readBootstrapCalls = 0;
    const transportDraft = async (op, input) => {
      if (op === "ReadBootstrap") {
        readBootstrapCalls++;
        return Response.json({page: "index.html", policy_key: "key-pub", state: "published", document_id: docId, files: []});
      }
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: docId, base_version_id: null,
          state: draftState, revision: 2, etag: "\\"d2\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Published Draft", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && (req.path.startsWith("/api/v1/jobs") || req.path.includes("/files") || req.path.includes("/history"))) {
        return Response.json({data: {items: [], next_cursor: null}});
      }
      if (req.method === "POST" && req.path.endsWith("/publish")) {
        return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/operations/")) {
        if (opStatus === 409) {
          return Response.json({error: {code: "OUTCOME_UNKNOWN", class: "reconcile"}}, {status: 409});
        }
        return Response.json({data: {operation_id: "op", state: "accepted"}});
      }
      return Response.json({data: {}});
    };
    const draftClient = createHaeryongClient(transportDraft, "ws1");
    let focused = "";
    const renderDraft = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: transportDraft, client: draftClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      // Wire button refs with focus() spies.
      for (const n of out) {
        if (n.type === "button" && n.props?.ref) {
          n.props.ref.current = {focus() { focused = String(n.props.children); }};
        }
      }
      flushEffects();
      return out;
    };
    renderDraft();
    await ticks();
    const pubLinkTree = renderDraft();
    assert.equal(readBootstrapCalls, 0);
    const versionsLink = pubLinkTree.find(n => n.type === "a" && n.props.children === "문서 버전 목록 보기");
    assert.ok(versionsLink);
    assert.equal(versionsLink.props.href, "/cockpit/library/w/ws1/documents/" + docId + "/versions");

    // Switch to ready + 503 -> 409 OUTCOME_UNKNOWN manual unlock button.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    draftState = "ready"; opStatus = 409;
    renderDraft();
    await ticks();
    // Confirm dialog focus entry + Escape restore:
    renderDraft().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    renderDraft();
    await ticks();
    assert.equal(focused, "확인");
    winListeners.get("keydown")?.forEach(fn => fn({key: "Escape"}));
    await ticks();
    assert.equal(focused, "발행");
    // Re-open confirm & submit 503 -> 409 OUTCOME_UNKNOWN -> click manual unlock:
    renderDraft().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    await renderDraft().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await ticks();
    const unlockBtn = renderDraft().find(n => n.type === "button" && n.props.children === "현재 초안 기준으로 잠금 해제");
    assert.equal(Boolean(unlockBtn), true);
    unlockBtn.props.onClick();
    assert.equal(Boolean(renderDraft().find(n => n.type === "button" && n.props.children === "발행").props.disabled), false);

    // 2. openNativeLibrary handles draft_id URL cleanly.
    const origLocation = globalThis.location;
    const origFetch = globalThis.fetch;
    const nativePayloads = [];
    globalThis.location = {...origLocation, protocol: "https:", hostname: "127.0.0.1", origin: "https://127.0.0.1"};
    globalThis.window.webkit = {messageHandlers: {gulLibraryOpen: {postMessage: p => nativePayloads.push(p)}}};
    globalThis.fetch = async (url) => {
      if (String(url).includes("/gul.v2.Library/Grant")) {
        return Response.json({origin: "http://127.0.0.1:17425", grant: "a".repeat(43)});
      }
      return Response.json({});
    };
    const auth = createBrowserAuth(undefined, "b".repeat(43));
    assert.equal(auth.openNativeLibrary("/cockpit/library/view?draft_id=" + draftId + "&page=guide%2Ftwo.html"), true);
    await ticks();
    assert.equal(nativePayloads.length, 1);
    assert.equal(nativePayloads[0].path, "/cockpit/library/view?draft_id=" + draftId + "&page=guide%2Ftwo.html&workspace=");
    globalThis.location = origLocation;
    globalThis.fetch = origFetch;
    delete globalThis.window.webkit;

    // 3. LibraryViewerShell gul-library-navigate preserves Open session and swaps frame.src.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let openCalls = 0, closeCalls = 0;
    const frames = [];
    const shellReq = async (op, _body, opts) => {
      if (op === "ReadBootstrap") return Response.json({page: "index.html", policy_key: "key-1", state: "ready", files: []});
      if (op === "Open") {
        openCalls++;
        return Response.json({
          session_id: "sess-keep", delivery: "single_port_opaque_sandbox", session_proof: "c".repeat(64),
          content_base_url: "/rd/" + "c".repeat(36) + "/", entry_url: "/rd/" + "c".repeat(36) + "/index.html",
          draft_id: draftId, page: "index.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Close") { closeCalls++; return new Response(null, {status: 204}); }
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return Response.json({});
    };
    const renderShell = () => {
      cursor = 0;
      const out = LibraryViewerShell({request: shellReq, embedded: {kind: "draft", workspace: "ws1", draftId, ifMatch: '"d1"', revision: 1}});
      if (slots[1]?.current === null) slots[1].current = {append(el) { frames.push(el); }};
      flushEffects();
      return out;
    };
    renderShell();
    await ticks();
    renderShell();
    await ticks();
    assert.equal(openCalls, 1);
    assert.equal(frames.length, 1);
    winListeners.get("gul-library-navigate")?.forEach(fn => fn({detail: {page: "second.html", query: "", fragment: ""}}));
    assert.equal(frames[0].src, "/rd/" + "c".repeat(36) + "/second.html");
    assert.equal(openCalls, 1);
    assert.equal(closeCalls, 0);

    // 4. PublishedReaderView clears stale document/CAS/references state when switching to a failing target.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const docB = "10000000-0000-0000-0000-000000000091", verB = "10000000-0000-0000-0000-000000000092";
    const pubTransport = async (_op, input) => {
      const req = input;
      if (req.path.includes(docB) || req.path.includes(verB)) {
        return Response.json({error: {code: "NOT_FOUND"}}, {status: 404, headers: {"X-Request-Id": "req-b-404"}});
      }
      if (req.path === "/api/v1/documents/" + docId) return Response.json({data: {document_id: docId, project_id: projId, title: "Doc Alpha Title", lifecycle: "active", latest_version_id: verId, revision: 1, updated_at: "2026-12-20T00:00:00Z", etag: "\\"da\\""}});
      if (req.path === "/api/v1/versions/" + verId) return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"va\\""}});
      if (req.path.endsWith("/review")) return Response.json({data: {exists: true, etag: "\\"ra\\"", revision: 1, value: {state: "reviewed", reviewed_at: null}}});
      if (req.path.endsWith("/revisit")) return Response.json({data: {exists: true, etag: "\\"rva\\"", revision: 1, value: {flag: true}}});
      if (req.path.endsWith("/references")) return Response.json({data: {items: [{id: "alpha-ref", resolution: "resolved"}], next_cursor: null}});
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const pubClient = createHaeryongClient(pubTransport, "ws1");
    let curDoc = docId, curVer = verId;
    const renderPub = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: pubTransport, client: pubClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: curDoc, versionId: curVer, query: "", fragment: "", features: {}, desktop: true,
        panel: undefined, note: undefined, deleteNote: undefined, stepUp: undefined,
        navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {}, readerControls: null,
      }));
      flushEffects();
      return out;
    };
    renderPub();
    await ticks();
    assert.equal(renderPub().some(n => n.type === "strong" && n.props.children === "Doc Alpha Title"), true);
    curDoc = docB; curVer = verB;
    renderPub();
    const switchedTree = renderPub();
    await ticks();
    const afterFailTree = renderPub();
    assert.equal(switchedTree.some(n => n.type === "strong" && n.props.children === "Doc Alpha Title"), false);
    assert.equal(afterFailTree.some(n => n.type === "strong" && n.props.children === "Doc Alpha Title"), false);
    assert.equal(afterFailTree.some(n => typeof n.type === "function" && n.type.name === "ErrorCard"), true);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R4 remediations: createLibraryAuth grant rotation, draft revision passed to native opener, no latest_version_id guess, pre-dispatch pending persist, and catalog trailing latest filters", async () => {
  await runIsolatedReactScenario(`
    const {createLibraryAuth} = await import("./frontend/src/auth-client.ts");
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {UnifiedLibraryCatalog} = await import("./frontend/src/library/catalog.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // 1. R4-01: createLibraryAuth rotates X-Gul-Library-Grant when gul-library-grant fires.
    const prevFetch = globalThis.fetch;
    const seenGrants = [];
    globalThis.fetch = async (_url, init) => {
      seenGrants.push(init.headers["X-Gul-Library-Grant"]);
      return Response.json({ok: true});
    };
    const grant1 = "A".repeat(43), grant2 = "B".repeat(43);
    const libAuth = createLibraryAuth(grant1);
    await libAuth("Renew", {});
    winListeners.get("gul-library-grant")?.forEach(fn => fn({detail: {grant: grant2}}));
    await libAuth("Renew", {});
    assert.deepEqual(seenGrants, [grant1, grant2]);
    globalThis.fetch = prevFetch;

    // 2. R4-02, R4-03, R4-04 checks on DraftReaderView:
    const wrongLatestVer = "10000000-0000-0000-0000-0000000000ff";
    const openerCalls = [];
    globalThis.window.webkit = {messageHandlers: {gulLibraryOpen: {postMessage: v => openerCalls.push(v)}}};

    let draftState = "ready";
    let publishGate;
    let docDetailCalls = 0;
    const draftTransport = async (op, input) => {
      if (op === "Grant") return Response.json({origin: "http://127.0.0.1:43123", grant: grant1});
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: docId,
          base_version_id: null, state: draftState, revision: 7, etag: "\\"r7\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          candidate_origin: "local_authoring", title: "Draft Rev 7", default_page: "index.html",
        }});
      }
      if (req.path === "/api/v1/documents/" + docId) {
        docDetailCalls++;
        return Response.json({data: {document_id: docId, latest_version_id: wrongLatestVer, title: "Wrong Fallback"}});
      }
      if (req.path.endsWith("/files")) {
        return Response.json({data: {items: [{kind: "file", path: "index.html", byte_size: 12}], next_cursor: null}});
      }
      if (req.path.endsWith("/publish")) {
        return await new Promise(resolve => { publishGate = resolve; });
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const draftClient = createHaeryongClient(draftTransport, "ws1");
    const renderDraft = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: draftTransport, client: draftClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, page: "index.html", desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    renderDraft();
    await ticks();
    const afterLoad = renderDraft();
    await ticks();
    // R7-02: DraftReaderView auto-opens companion native viewer on mount without hiding main window, and explicit open-viewer click also passes revision: 7.
    assert.equal(openerCalls.length, 1);
    assert.equal(openerCalls[0].revision, 7);
    const openViewerLink = afterLoad.find(n => n.type === "a" && String(n.props.href || "").includes("/cockpit/library/view"));
    assert.ok(openViewerLink);
    openViewerLink.props.onClick({button: 0, preventDefault() {}});
    await ticks();
    assert.equal(openerCalls.length, 2);
    assert.equal(openerCalls[1].revision, 7);

    // R4-04: history.state holds pending key BEFORE publishDraft resolves, and clears on 429
    const pubBtn = afterLoad.find(n => n.type === "button" && n.props.children === "발행");
    pubBtn.props.onClick();
    const confirmTree = renderDraft();
    const confirmBtn = confirmTree.find(n => n.type === "button" && n.props.children === "확인");
    const decisionPromise = confirmBtn.props.onClick();
    await ticks();
    const inFlightPending = historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId];
    assert.equal(inFlightPending?.action, "publish");
    assert.equal(typeof inFlightPending?.key, "string");
    publishGate(Response.json({error: {code: "BUSY"}}, {status: 429}));
    await decisionPromise;
    await ticks();
    assert.equal(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId], undefined);

    // R4-03: published draft without published_version_id does NOT call documentDetail / link to latest_version_id
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    draftState = "published";
    renderDraft();
    await ticks();
    const pubFailTree = renderDraft();
    assert.equal(docDetailCalls, 0);
    assert.equal(pubFailTree.some(n => n.type === "a" && String(n.props.href || "").includes(wrongLatestVer)), false);
    assert.equal(pubFailTree.some(n => n.type === "button" && n.props.children === "발행 버전 정보 다시 확인"), false);
    assert.equal(pubFailTree.some(n => n.type === "a" && n.props.children === "문서 버전 목록 보기" && n.props.href === "/cockpit/library/w/ws1/documents/" + docId + "/versions"), true);

    // 3. R4-05 + R5-05: UnifiedLibraryCatalog trailing pass uses latest filters and schedules coalesced reload within 150ms.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    let docGate, catCalls = [];
    const catClient = createHaeryongClient(async (_op, input) => {
      const req = input;
      catCalls.push(req.path);
      if (req.path.startsWith("/api/v1/documents") && catCalls.filter(p => p.startsWith("/api/v1/documents")).length === 1) {
        return await new Promise(resolve => { docGate = resolve; });
      }
      return Response.json({data: {items: [], next_cursor: null}});
    }, "ws1");
    let currentFilter = {status: "published", project_id: "", lifecycle: "", review: "", revisit: "", document_purpose: ""};
    const renderCat = () => {
      cursor = 0;
      const out = nodes(UnifiedLibraryCatalog({
        client: catClient, base: "/cockpit/library/w/ws1", features: {drafts: true}, filters: currentFilter,
        onFiltersChange: () => {}, onOpenPath: () => {}, register,
      }));
      flushEffects();
      return out;
    };
    renderCat();
    await ticks();
    currentFilter = {...currentFilter, status: "unpublished"};
    renderCat();
    await ticks();
    docGate(Response.json({data: {items: [], next_cursor: null}}));
    await ticks();
    assert.equal(catCalls.includes("/api/v1/drafts"), true);
    const beforeCoalesced = catCalls.filter(p => p === "/api/v1/drafts").length;
    await refresh("library.invalidated");
    await new Promise(r => setTimeout(r, 200));
    const afterCoalesced = catCalls.filter(p => p === "/api/v1/drafts").length;
    assert.equal(afterCoalesced > beforeCoalesced, true);

    // 4. R5-03: Standalone LibraryViewerShell (state === "ready") file button switches active frame keeping render lease alive.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    globalThis.location.pathname = "/cockpit/library/view";
    globalThis.location.search = "?workspace=ws1&draft_id=" + draftId + "&page=index.html";
    let shellOpen = 0, shellClose = 0;
    const shellFrames = [];
    const shellTransport = async (op, _body, opts) => {
      if (op === "ReadBootstrap") return Response.json({page: "index.html", policy_key: "policy-key-1", state: "ready", files: [{path: "index.html"}, {path: "second.html"}]});
      if (op === "Open") {
        shellOpen++;
        return Response.json({
          session_id: "s-r5", delivery: "single_port_opaque_sandbox", session_proof: "d".repeat(64),
          content_base_url: "/rd/" + "d".repeat(36) + "/", entry_url: "/rd/" + "d".repeat(36) + "/index.html",
          draft_id: draftId, page: "index.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Close") { shellClose++; return new Response(null, {status: 204}); }
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return Response.json({data: {exists: false}});
    };
    const renderShell = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({request: shellTransport}));
      if (slots[1]?.current === null) slots[1].current = {append(el) { shellFrames.push(el); }};
      flushEffects();
      return out;
    };
    renderShell();
    await ticks();
    renderShell();
    await ticks();
    const readyShell = renderShell();
    const secondBtn = readyShell.find(n => n.type === "button" && n.props.children === "second.html");
    assert.ok(secondBtn);
    secondBtn.props.onClick();
    assert.equal(shellFrames[0].src, "/rd/" + "d".repeat(36) + "/second.html");
    assert.equal(shellOpen, 1);
    assert.equal(shellClose, 0);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R6 remediations: preserve gulLibraryDraftPending, clear draft download on sync rev change, reset shell saving across rev switch, clear note on drawer exit, and allow paginated/direct HTML drafts", () => {
  return runIsolatedReactScenario(`
    const {preservedHistoryState} = await import("./frontend/src/read-router.ts");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R6-01: preservedHistoryState + PublishedReaderView handleLocation preserve gulLibraryDraftPending.
    assert.equal(preservedHistoryState(), null);
    const savedPending = {"gul.library.draft.pending:ws1:d1": {key: "k1", action: "publish"}};
    history.replaceState({gulLibraryDraftPending: savedPending, extra: "keep"}, "");
    assert.deepEqual(preservedHistoryState(), {gulLibraryDraftPending: savedPending});

    // R6-01 + R6-04: PublishedReaderView handleLocation keeps history.state; leaving lifecycle drawer via Escape / Close / another tab calls clearNote.
    let clearedCount = 0;
    const pubReq = async (_op, input) => {
      const req = input;
      if (req.path === "/api/v1/documents/" + docId) return Response.json({data: {document_id: docId, project_id: projId, title: "Doc R6", lifecycle: "active", latest_version_id: verId, revision: 1, updated_at: "2026-12-20T00:00:00Z", etag: "\\"dr6\\""}});
      if (req.path === "/api/v1/versions/" + verId) return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"vr6\\""}});
      if (req.path.endsWith("/review")) return Response.json({data: {exists: true, etag: "\\"rr6\\"", revision: 1, value: {state: "unreviewed", reviewed_at: null}}});
      if (req.path.endsWith("/revisit")) return Response.json({data: {exists: true, etag: "\\"rvr6\\"", revision: 1, value: {flag: false}}});
      if (req.path.endsWith("/notes")) return Response.json({data: {items: [{note_id: "note-1", body: "Memo", created_at: "2026-12-20T00:00:00Z", etag: "\\"n1\\"", anchor_valid: true}], next_cursor: null}});
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const pubClient = createHaeryongClient(pubReq, "ws1");
    let pubPropsRef = {};
    const renderPub = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: pubReq, client: pubClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: docId, versionId: verId, query: "", fragment: "", features: {annotations: true}, desktop: false,
        panel: {deleteVersion() {}, trashVersion() {}, purgeVersion() {}, deleteNote() {}, trashDocument() {}, purgeDocument() {}, config() {}, cancel() {}, error: undefined, setError() {}},
        note: {id: "note-1"}, deleteNote: () => {}, clearNote: () => { clearedCount++; },
        stepUp: undefined, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {}, readerControls: null,
      }));
      pubPropsRef = out.find(n => n.type === LibraryViewerShell)?.props ?? {};
      flushEffects();
      return out;
    };
    renderPub();
    await ticks();
    renderPub();
    pubPropsRef.onLocationChange?.({page: "chapter2.html", query: "", fragment: ""});
    assert.deepEqual(historyState.gulLibraryDraftPending, savedPending);

    // Open lifecycle drawer -> Escape calls clearNote
    renderPub().find(n => n.type === "button" && n.props.children === "관리").props.onClick();
    renderPub();
    await ticks();
    winListeners.get("keydown")?.forEach(fn => fn({key: "Escape"}));
    await ticks();
    assert.equal(clearedCount, 1);

    // Re-open lifecycle drawer -> Close button calls clearNote
    renderPub().find(n => n.type === "button" && n.props.children === "관리").props.onClick();
    renderPub().find(n => n.type === "button" && n.props.children === "닫기").props.onClick();
    await ticks();
    assert.equal(clearedCount, 2);

    // Re-open lifecycle drawer -> switch to context drawer calls clearNote
    renderPub().find(n => n.type === "button" && n.props.children === "관리").props.onClick();
    renderPub().find(n => n.type === "button" && n.props.children === "정보").props.onClick();
    await ticks();
    assert.equal(clearedCount, 3);

    // R6-02 + R6-05: DraftReaderView sync PATCH rev bump clears blob & reloads rev 2 files;
    // paginated non-HTML page 1 + next_cursor or direct ?page=sub/report.html mounts LibraryViewerShell.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const prevURL = globalThis.URL;
    globalThis.URL = class extends prevURL {
      static createObjectURL() { return "blob:r6-test"; }
      static revokeObjectURL() {}
    };
    let curRev = 1, curDefaultPage = "", curCursor = "page-2-cursor";
    let page1Files = [{kind: "file", path: "asset.txt", byte_size: 8}];
    const draftReq = async (op, input) => {
      if (op === "Download") return new Response(new Blob(["rev1byte"]), {
        status: 200,
        headers: {
          "Content-Type": "application/octet-stream",
          "X-Content-Type-Options": "nosniff",
          "Content-Disposition": "attachment; filename=asset.txt; filename*=UTF-8''asset.txt",
          "Content-Length": "8",
        },
      });
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: curRev, etag: "\\"r" + curRev + "\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          candidate_origin: "local_authoring", title: "Draft R6", default_page: curDefaultPage || null,
        }});
      }
      if (req.method === "PATCH" && req.path === "/api/v1/drafts/" + draftId) {
        curRev = 2;
        curDefaultPage = "rev2.html";
        page1Files = [{kind: "file", path: "rev2.html", byte_size: 10}];
        curCursor = null;
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 2, etag: "\\"r2\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          candidate_origin: "local_authoring", title: "Patched Rev 2", default_page: "rev2.html",
        }});
      }
      if (req.method === "GET" && req.path.includes("/files")) {
        return Response.json({data: {items: page1Files, next_cursor: curCursor}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const draftClient = createHaeryongClient(draftReq, "ws1");
    let draftPageProp;
    const renderDraft = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: draftReq, client: draftClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, page: draftPageProp, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    renderDraft();
    await ticks();
    // With asset.txt + next_cursor present, must NOT show files-only banner!
    const paginatedTree = renderDraft();
    assert.equal(paginatedTree.some(n => n.props?.["data-draft-state"] === "files-only"), false);

    // Open info drawer, download rev1 file, then submit synchronous PATCH rev 1 -> rev 2.
    paginatedTree.find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    const drawerTree = renderDraft();
    await drawerTree.find(n => n.type === "button" && n.props.children === "파일 다운로드").props.onClick();
    await ticks();
    assert.equal(renderDraft().some(n => n.type === "a" && String(n.props.children).includes("파일 저장")), true);
    const patchForm = renderDraft().find(n => n.type === "form");
    await patchForm.props.onSubmit({preventDefault() {}});
    await ticks();
    const afterPatchTree = renderDraft();
    assert.equal(afterPatchTree.some(n => n.type === "a" && String(n.props.children).includes("파일 저장")), false);
    assert.equal(afterPatchTree.some(n => n.type === "button" && n.props.children === "rev2.html"), true);

    // Direct ?page=sub/report.html mounts viewer even when page 1 only lists asset.txt with cursor: null (desktop: false check)
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    curDefaultPage = "";
    curCursor = null;
    page1Files = [{kind: "file", path: "asset.txt", byte_size: 8}];
    draftPageProp = "sub/report.html";
    const renderWebDraft = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: draftReq, client: draftClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, page: draftPageProp, desktop: false, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    renderWebDraft();
    await ticks();
    const directHtmlTree = renderWebDraft();
    assert.equal(directHtmlTree.some(n => n.props?.["data-draft-state"] === "files-only"), false);
    assert.equal(directHtmlTree.some(n => n.type === LibraryViewerShell), true);

    // Without direct ?page and without cursor/html, files-only banner IS shown
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    draftPageProp = undefined;
    renderWebDraft();
    await ticks();
    assert.equal(renderWebDraft().some(n => n.props?.["data-draft-state"] === "files-only"), true);

    // R6-03: Embedded LibraryViewerShell clears saving/blob/blobFile on revision change so Open proceeds on rev 2 even after aborted rev 1 download.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let revParam = 1, openReqs = 0;
    const shellFrames = [];
    const r6ShellReq = async (op, _body, opts) => {
      if (op === "Download") {
        return await new Promise((_resolve, reject) => {
          opts?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")), {once: true});
        });
      }
      if (op === "ReadBootstrap") {
        const files = revParam === 1 ? [{path: "asset.bin", byte_size: 8}] : [{path: "rev2.html", byte_size: 8}];
        return Response.json({
          page: revParam === 1 ? "" : "rev2.html",
          policy_key: "policy-key-1",
          state: revParam === 1 ? "files" : "ready",
          files,
        });
      }
      if (op === "Open") {
        openReqs++;
        return Response.json({
          session_id: "s-r6", delivery: "single_port_opaque_sandbox", session_proof: "e".repeat(64),
          content_base_url: "/rd/" + "e".repeat(36) + "/", entry_url: "/rd/" + "e".repeat(36) + "/rev2.html",
          draft_id: draftId, page: "rev2.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return new Response(null, {status: 204});
    };
    const renderEmbeddedShell = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: r6ShellReq,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: revParam, ifMatch: "\\"r" + revParam + "\\""},
      }));
      const divNode = out.find(n => n.type === "div" && n.props?.ref && !n.props.className);
      if (divNode?.props?.ref?.current === null) divNode.props.ref.current = {append(el) { shellFrames.push(el); }};
      flushEffects();
      return out;
    };
    renderEmbeddedShell();
    await ticks();
    const rev1Shell = renderEmbeddedShell();
    const dlBtn = rev1Shell.find(n => n.type === "button" && n.props.children === "파일 다운로드");
    assert.ok(dlBtn);
    await dlBtn.props.onClick();
    await ticks();
    const prepBtn = renderEmbeddedShell().find(n => n.type === "button" && n.props.children === "메모리로 파일 준비");
    assert.ok(prepBtn);
    const pendingDl = prepBtn.props.onClick();
    // Switch draft revision mid-download!
    revParam = 2;
    renderEmbeddedShell();
    await pendingDl;
    await ticks();
    renderEmbeddedShell();
    await ticks();
    assert.equal(openReqs, 1);
    assert.equal(shellFrames.length, 1);

    globalThis.URL = prevURL;
    cleanups.forEach(fn => fn?.());
  `);
});

test("R7 remediations: discard draft state on 403 loss, auto-open desktop preview without hiding main window, re-bootstrap HTML page after files state, and stamp pending key on popstate", () => {
  return runIsolatedReactScenario(`
    const {
      DraftReaderView,
      savePendingDraftAction,
      clearPendingDraftAction,
    } = await import("./frontend/src/library/draft-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R7-01: 403 access loss on reload clears loaded draft, blob download link, and confirm dialog while showing ErrorCard.
    const prevURL = globalThis.URL;
    globalThis.URL = class extends prevURL {
      static createObjectURL() { return "blob:r7-test"; }
      static revokeObjectURL() {}
    };
    let denyRead = false;
    const req403 = async (op, input) => {
      if (op === "Download") {
        return new Response(new Blob(["rev1byte"]), {
          status: 200,
          headers: {
            "Content-Type": "application/octet-stream",
            "X-Content-Type-Options": "nosniff",
            "Content-Disposition": "attachment; filename=doc.txt; filename*=UTF-8''doc.txt",
            "Content-Length": "8",
          },
        });
      }
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        if (denyRead) {
          return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r7-403"}});
        }
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"d403\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Secret Draft", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && req.path.includes("/files")) {
        return Response.json({data: {items: [{kind: "file", path: "doc.txt", byte_size: 8}], next_cursor: null}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client403 = createHaeryongClient(req403, "ws1");
    const renderDraft403 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req403, client: client403, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: false, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    renderDraft403();
    await ticks();
    renderDraft403().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    await renderDraft403().find(n => n.type === "button" && n.props.children === "파일 다운로드").props.onClick();
    await ticks();
    renderDraft403().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    const before403 = renderDraft403();
    assert.equal(before403.some(n => n.type === "a" && String(n.props.children).includes("파일 저장")), true);
    assert.equal(before403.some(n => n.props?.role === "alertdialog"), true);

    denyRead = true;
    await refresh("library.invalidated");
    await ticks();
    const after403 = renderDraft403();
    assert.equal(after403.some(n => n.type === "a" && String(n.props.children).includes("파일 저장")), false);
    assert.equal(after403.some(n => n.props?.role === "alertdialog"), false);
    assert.equal(after403.some(n => n.type === "strong" && n.props.children === "Secret Draft"), false);
    assert.equal(after403.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);

    // R7-04: popstate to an earlier history entry stamps live pending key onto history.state before any reload.
    savePendingDraftAction("ws1", draftId, {key: "op-back-safe", action: "publish"});
    historyState = null;
    window.dispatchEvent({type: "popstate"});
    assert.deepEqual(historyState?.gulLibraryDraftPending?.["gul.library.draft.pending:ws1:" + draftId], {
      key: "op-back-safe",
      action: "publish",
    });
    clearPendingDraftAction("ws1", draftId);
    assert.equal(historyState?.gulLibraryDraftPending, undefined);

    // R7-03: Embedded LibraryViewerShell re-bootstraps when page changes to HTML after initial "files" bootstrap.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let embPage = "", bootPages = [], r7OpenCount = 0;
    const r7Frames = [];
    const r7ShellReq = async (op, body, opts) => {
      if (op === "ReadBootstrap") {
        const reqPage = body?.page ?? "";
        bootPages.push(reqPage);
        if (reqPage === "second.html") {
          return Response.json({
            page: "second.html", policy_key: "policy-key-1", state: "ready",
            files: [{path: "a.txt", byte_size: 4}, {path: "second.html", byte_size: 10}],
          });
        }
        return Response.json({page: "", policy_key: "policy-key-1", state: "files", files: [{path: "a.txt", byte_size: 4}]});
      }
      if (op === "Open") {
        r7OpenCount++;
        return Response.json({
          session_id: "s-r7", delivery: "single_port_opaque_sandbox", session_proof: "f".repeat(64),
          content_base_url: "/rd/" + "f".repeat(36) + "/", entry_url: "/rd/" + "f".repeat(36) + "/second.html",
          draft_id: draftId, page: "second.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return new Response(null, {status: 204});
    };
    const renderR7Shell = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: r7ShellReq,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: 1, ifMatch: "\\"r1\\"", ...(embPage ? {page: embPage} : {})},
      }));
      const divNode = out.find(n => n.type === "div" && n.props?.ref && !n.props.className);
      if (divNode?.props?.ref?.current === null) divNode.props.ref.current = {append(el) { r7Frames.push(el); }};
      flushEffects();
      return out;
    };
    renderR7Shell();
    await ticks();
    assert.deepEqual(bootPages, [""]);
    assert.equal(r7OpenCount, 0);
    embPage = "second.html";
    renderR7Shell();
    await ticks();
    renderR7Shell();
    await ticks();
    renderR7Shell();
    await ticks();
    assert.deepEqual(bootPages, ["", "second.html"]);
    assert.equal(r7OpenCount, 1);
    assert.equal(r7Frames.length, 1);

    globalThis.URL = prevURL;
    cleanups.forEach(fn => fn?.());
  `);
});

test("R8 remediations: concurrent 403 invalidates delayed reconcile/load snapshot, native navigate re-bootstraps from files state, and embedded location sync calls onReplacePath", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView, savePendingDraftAction} = await import("./frontend/src/library/draft-reader.tsx");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R8-01: Concurrent reconcileOutcome resolving after a 403 loadDraft access loss MUST NOT resurrect draft/buttons.
    let draftCalls = 0, releaseStaleDetail, staleDetailGate = new Promise(r => { releaseStaleDetail = r; });
    const reqR8 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        draftCalls++;
        if (draftCalls === 1) {
          // reconcileOutcome's slow in-flight draftDetail (started before 403)
          return await staleDetailGate;
        }
        // loadDraft fails with 403!
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r8-403"}});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/operations/")) {
        return Response.json({data: {operation_id: "op-r8", state: "accepted"}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const clientR8 = createHaeryongClient(reqR8, "ws1");
    savePendingDraftAction("ws1", draftId, {key: "op-r8", action: "publish"});
    const renderDraftR8 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: reqR8, client: clientR8, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: false, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    renderDraftR8();
    await ticks();
    // Release stale ready response AFTER 403 clearDraftState already ran!
    releaseStaleDetail(Response.json({data: {
      draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
      state: "ready", revision: 1, etag: "\\"r8stale\\"",
      created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
      title: "Resurrected Secret", default_page: "index.html",
    }}));
    await ticks();
    const afterRace = renderDraftR8();
    assert.equal(afterRace.some(n => n.type === "button" && n.props.children === "발행"), false);
    assert.equal(afterRace.some(n => n.type === "strong" && n.props.children === "Resurrected Secret"), false);

    // R8-03: DraftReaderView & PublishedReaderView handleLocation notify parent via onReplacePath
    const replacedPaths = [];
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const r8LocationReq = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"r8loc\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Location Draft", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && req.path === "/api/v1/documents/" + docId) return Response.json({data: {document_id: docId, project_id: projId, title: "Loc Doc", lifecycle: "active", latest_version_id: verId, revision: 1, updated_at: "2026-12-20T00:00:00Z", etag: "\\"dloc\\""}});
      if (req.method === "GET" && req.path === "/api/v1/versions/" + verId) return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"vloc\\""}});
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const r8LocClient = createHaeryongClient(r8LocationReq, "ws1");
    let draftShellProps = {};
    const renderDraftLoc = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: r8LocationReq, client: r8LocClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: false, navigate: () => {}, onOpenPath: () => {}, onReplacePath: p => replacedPaths.push(p), register, onChanged: () => {},
      }));
      draftShellProps = out.find(n => n.type === LibraryViewerShell)?.props ?? {};
      flushEffects();
      return out;
    };
    renderDraftLoc();
    await ticks();
    renderDraftLoc();
    draftShellProps.onLocationChange?.({page: "second.html", query: "", fragment: ""});
    assert.deepEqual(replacedPaths, ["/drafts/" + draftId + "?page=second.html"]);

    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    let pubShellProps = {};
    const renderPubLoc = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: r8LocationReq, client: r8LocClient, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: docId, versionId: verId, query: "", fragment: "", features: {}, desktop: false,
        panel: undefined, note: undefined, deleteNote: undefined, stepUp: undefined,
        navigate: () => {}, onOpenPath: () => {}, onReplacePath: p => replacedPaths.push(p), register, onChanged: () => {}, readerControls: null,
      }));
      pubShellProps = out.find(n => n.type === LibraryViewerShell)?.props ?? {};
      flushEffects();
      return out;
    };
    renderPubLoc();
    await ticks();
    pubShellProps.onLocationChange?.({page: "p2.html", query: "", fragment: "s1"});
    assert.equal(replacedPaths[1], "/reader?document_id=" + docId + "&version_id=" + verId + "&page=p2.html&page_fragment=s1");

    // R8-02: Standalone LibraryViewerShell re-bootstraps on gul-library-navigate when !active.current (files -> HTML page)
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    globalThis.location.pathname = "/cockpit/library/view";
    globalThis.location.search = "?workspace=ws1&draft_id=" + draftId;
    const r8BootPages = [];
    let r8OpenCount = 0;
    const r8NativeFrames = [];
    const r8NativeShellReq = async (op, body, opts) => {
      if (op === "ReadBootstrap") {
        const reqPage = body?.page ?? "";
        r8BootPages.push(reqPage);
        if (reqPage === "second.html") {
          return Response.json({page: "second.html", policy_key: "policy-key-1", state: "ready", files: [{path: "a.txt"}, {path: "second.html"}]});
        }
        return Response.json({page: "", policy_key: "policy-key-1", state: "files", files: [{path: "a.txt"}]});
      }
      if (op === "Open") {
        r8OpenCount++;
        return Response.json({
          session_id: "s-r8-nav", delivery: "single_port_opaque_sandbox", session_proof: "a".repeat(64),
          content_base_url: "/rd/" + "a".repeat(36) + "/", entry_url: "/rd/" + "a".repeat(36) + "/second.html",
          draft_id: draftId, page: "second.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return new Response(null, {status: 204});
    };
    const renderStandaloneR8 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({request: r8NativeShellReq}));
      const divNode = out.find(n => n.type === "div" && n.props?.ref && !n.props.className);
      if (divNode?.props?.ref?.current === null) divNode.props.ref.current = {append(el) { r8NativeFrames.push(el); }};
      flushEffects();
      return out;
    };
    renderStandaloneR8();
    await ticks();
    assert.deepEqual(r8BootPages, [""]);
    assert.equal(r8OpenCount, 0);
    winListeners.get("gul-library-navigate")?.forEach(fn => fn({detail: {page: "second.html", query: "", fragment: ""}}));
    renderStandaloneR8();
    await ticks();
    renderStandaloneR8();
    await ticks();
    assert.deepEqual(r8BootPages, ["", "second.html"]);
    assert.equal(r8OpenCount, 1);
    assert.equal(r8NativeFrames.length, 1);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R9 remediations: fence 202/409 commitDraftDecision after 403 loss, clear loading on clearDraftState, guard catalog pagination on filter reload, and refresh active revision banner on SSE", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    const {UnifiedLibraryCatalog} = await import("./frontend/src/library/catalog.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R9-01 + R9-02: In-flight publish returning 202 or 409 AFTER a 403 access loss must NOT run reconcileOutcome/loadDraft, and loading must be false.
    let detailCallCount = 0, releasePublish, publishPromiseGate = new Promise(r => { releasePublish = r; });
    const postAccessLossPaths = [];
    const reqR9 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (detailCallCount >= 2) postAccessLossPaths.push(req.method + " " + req.path);
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        detailCallCount++;
        if (detailCallCount === 1) {
          return Response.json({data: {
            draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
            state: "ready", revision: 1, etag: "\\"r9-1\\"",
            created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
            title: "R9 Draft", default_page: "index.html",
          }});
        }
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r9-403"}});
      }
      if (req.method === "POST" && req.path.endsWith("/publish")) {
        return await publishPromiseGate;
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const clientR9 = createHaeryongClient(reqR9, "ws1");
    const renderDraftR9 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: reqR9, client: clientR9, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: false, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    renderDraftR9();
    await ticks();
    renderDraftR9().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    const confirmPromise = renderDraftR9().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await refresh("library.invalidated");
    await ticks();
    const lostTree = renderDraftR9();
    assert.equal(lostTree.some(n => String(n.props?.children || "").includes("초안 정보를 불러오는 중입니다")), false);
    assert.equal(lostTree.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);
    // Late 409 arrives after 403 clearDraftState -> must NOT trigger loadDraft or staleNotice!
    const preLateCount = postAccessLossPaths.length;
    releasePublish(Response.json({error: {code: "CONFLICT"}}, {status: 409}));
    await confirmPromise;
    await ticks();
    assert.equal(postAccessLossPaths.length, preLateCount);
    const afterLate = renderDraftR9();
    assert.equal(afterLate.some(n => String(n.props?.children || "").includes("초안 리비전 또는 상태가 변경되었습니다")), false);
    assert.equal(afterLate.some(n => n.type === "button" && n.props.children === "발행"), false);

    // R9-03: UnifiedLibraryCatalog clears cursors & disables "더 보기" on filter change while page 1 is loading.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let docCalls = 0, releaseFilteredPage1, filteredPage1Gate = new Promise(r => { releaseFilteredPage1 = r; });
    const seenCursors = [];
    const catClientR9 = createHaeryongClient(async (_op, input) => {
      const req = input;
      if (req.path.startsWith("/api/v1/documents")) {
        docCalls++;
        const qs = new URLSearchParams(req.path.split("?")[1] || "");
        seenCursors.push(qs.get("cursor"));
        if (docCalls === 1) {
          return Response.json({data: {items: [{
            document_id: docId, project_id: projId, title: "Doc 1", lifecycle: "active",
            latest_version_id: verId, revision: 1, updated_at: "2026-12-20T01:00:00Z", revisit: false, review_state: "reviewed", etag: "\\"d1\\"",
          }], next_cursor: "stale-cursor-1"}});
        }
        return await filteredPage1Gate;
      }
      return Response.json({data: {items: [], next_cursor: null}});
    }, "ws1");
    let catFilter = {status: "published", project_id: "", lifecycle: "", review: "", revisit: "", document_purpose: ""};
    const renderCatR9 = () => {
      cursor = 0;
      const out = nodes(UnifiedLibraryCatalog({
        client: catClientR9, base: "/cockpit/library/w/ws1", features: {drafts: true}, filters: catFilter,
        onFiltersChange: () => {}, onOpenPath: () => {}, register,
      }));
      flushEffects();
      return out;
    };
    renderCatR9();
    await ticks();
    const firstMore = renderCatR9().find(n => n.type === "button" && n.props.children === "더 보기");
    assert.ok(firstMore);
    // Switch filter -> page 1 in-flight; "더 보기" must disappear immediately with cleared cursors.
    catFilter = {...catFilter, review: "unreviewed"};
    renderCatR9();
    const reloadingTree = renderCatR9();
    assert.equal(reloadingTree.some(n => n.type === "button" && n.props.children === "더 보기"), false);
    releaseFilteredPage1(Response.json({data: {items: [], next_cursor: null}}));
    await ticks();
    assert.deepEqual(seenCursors, [null, null]);

    // R9-04: PublishedReaderView refreshes active revision draft banner on SSE library.invalidated.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let activeRevisionDraft = [];
    const pubReqR9 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.path === "/api/v1/documents/" + docId) return Response.json({data: {document_id: docId, project_id: projId, title: "Pub R9", lifecycle: "active", latest_version_id: verId, revision: 1, updated_at: "2026-12-20T00:00:00Z", etag: "\\"dr9\\""}});
      if (req.path === "/api/v1/versions/" + verId) return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"vr9\\""}});
      if (req.path === "/api/v1/drafts") return Response.json({data: {items: activeRevisionDraft, next_cursor: null}});
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const pubClientR9 = createHaeryongClient(pubReqR9, "ws1");
    const renderPubR9 = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: pubReqR9, client: pubClientR9, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: docId, versionId: verId, query: "", fragment: "", features: {drafts: true}, desktop: false,
        panel: undefined, note: undefined, deleteNote: undefined, stepUp: undefined,
        navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {}, readerControls: null,
      }));
      flushEffects();
      return out;
    };
    renderPubR9();
    await ticks();
    assert.equal(renderPubR9().some(n => n.type === "a" && n.props.children === "개정 초안 보기"), false);
    activeRevisionDraft = [{
      draft_id: draftId, project_id: projId, document_id: docId, base_version_id: verId,
      state: "ready", revision: 3, etag: "\\"rev3\\"", created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
    }];
    await refresh("library.invalidated");
    await ticks();
    assert.equal(renderPubR9().some(n => n.type === "a" && n.props.children === "개정 초안 보기"), true);
    activeRevisionDraft = [];
    await refresh("resync.required");
    await ticks();
    assert.equal(renderPubR9().some(n => n.type === "a" && n.props.children === "개정 초안 보기"), false);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R10 remediations: skip onChanged after post-patch 403 loss, invalidate stale in-flight catalog load on filter change, and unify PublishedReaderView revisionDraft sequence", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    const {UnifiedLibraryCatalog} = await import("./frontend/src/library/catalog.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R10-01: saveLocalPatch post-patch loadDraft 403 calls clearDraftState() and MUST NOT invoke onChanged().
    let detailCalls = 0, changedCalls = 0;
    const reqR10 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        detailCalls++;
        if (detailCalls === 1) {
          return Response.json({data: {
            draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
            state: "ready", revision: 1, etag: "\\"r10-1\\"",
            created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
            title: "R10 Draft", default_page: "index.html",
          }});
        }
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r10-403"}});
      }
      if (req.method === "PATCH" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {operation_id: "op-patch", state: "accepted"}}, {status: 202});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const clientR10 = createHaeryongClient(reqR10, "ws1");
    const renderDraftR10 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: reqR10, client: clientR10, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => { changedCalls++; },
      }));
      flushEffects();
      return out;
    };
    renderDraftR10();
    await ticks();
    renderDraftR10().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    const formNode = renderDraftR10().find(n => n.type === "form");
    await formNode.props.onSubmit({preventDefault() {}});
    await ticks();
    assert.equal(changedCalls, 0);
    const after403Patch = renderDraftR10();
    assert.equal(after403Patch.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);

    // R10-02: Switching catalog filter while slow filter-A load is in-flight invalidates filter-A so its late resolution cannot restore items/cursor if filter-B fails.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let releaseA, filterAGate = new Promise(r => { releaseA = r; }), catReqNum = 0;
    const catClientR10 = createHaeryongClient(async (_op, input) => {
      const req = input;
      if (req.path.startsWith("/api/v1/documents")) {
        catReqNum++;
        if (catReqNum === 1) return await filterAGate;
        return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503, headers: {"X-Request-Id": "req-cat-503"}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    }, "ws1");
    let catFilterR10 = {status: "published", project_id: "", lifecycle: "", review: "", revisit: "", document_purpose: ""};
    const renderCatR10 = () => {
      cursor = 0;
      const out = nodes(UnifiedLibraryCatalog({
        client: catClientR10, base: "/cockpit/library/w/ws1", features: {drafts: true}, filters: catFilterR10,
        onFiltersChange: () => {}, onOpenPath: () => {}, register,
      }));
      flushEffects();
      return out;
    };
    renderCatR10();
    catFilterR10 = {...catFilterR10, review: "reviewed"};
    renderCatR10();
    renderCatR10();
    releaseA(Response.json({data: {items: [{
      document_id: docId, project_id: projId, title: "Stale Filter A", lifecycle: "active",
      latest_version_id: verId, revision: 1, updated_at: "2026-12-20T01:00:00Z", revisit: false, review_state: "unreviewed", etag: "\\"da\\"",
    }], next_cursor: "old-cursor"}}));
    await ticks();
    const afterCatFail = renderCatR10();
    assert.equal(afterCatFail.some(n => String(n.props?.children || "").includes("Stale Filter A")), false);
    assert.equal(afterCatFail.some(n => n.type === "button" && n.props.children === "더 보기"), false);

    // R10-03: Slow initial findActiveDraftForDocument resolving after faster SSE update cannot resurrect removed banner.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let draftQueryCount = 0, releaseSlowInitDraft, slowInitDraftGate = new Promise(r => { releaseSlowInitDraft = r; });
    const pubReqR10 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.path === "/api/v1/documents/" + docId) return Response.json({data: {document_id: docId, project_id: projId, title: "Pub R10", lifecycle: "active", latest_version_id: verId, revision: 1, updated_at: "2026-12-20T00:00:00Z", etag: "\\"dr10\\""}});
      if (req.path === "/api/v1/versions/" + verId) return Response.json({data: {version_id: verId, document_id: docId, sequence: 1, default_page: "index.html", etag: "\\"vr10\\""}});
      if (req.path === "/api/v1/drafts") {
        draftQueryCount++;
        if (draftQueryCount === 1) return await slowInitDraftGate;
        return Response.json({data: {items: [], next_cursor: null}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const pubClientR10 = createHaeryongClient(pubReqR10, "ws1");
    const renderPubR10 = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: pubReqR10, client: pubClientR10, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: docId, versionId: verId, query: "", fragment: "", features: {drafts: true}, desktop: false,
        panel: undefined, note: undefined, deleteNote: undefined, stepUp: undefined,
        navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {}, readerControls: null,
      }));
      flushEffects();
      return out;
    };
    renderPubR10();
    await refresh("library.invalidated");
    await ticks();
    releaseSlowInitDraft(Response.json({data: {items: [{
      draft_id: draftId, project_id: projId, document_id: docId, base_version_id: verId,
      state: "ready", revision: 1, etag: "\\"stale-r1\\"", created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
    }], next_cursor: null}}));
    await ticks();
    assert.equal(renderPubR10().some(n => n.type === "a" && n.props.children === "개정 초안 보기"), false);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R11 remediations: settled sub-request 403 clears draft and skips onChanged, revision bump clears stale ?page= for files-only/default_page fallback, and patch form preserves edits on same-revision refresh while resetting upload_id across revisions", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R11-01: saveLocalPatch post-patch loadDraft where detail returns 200 but draftFiles returns 403 clears draft state and skips onChanged().
    let phase = 1, changedCalls = 0;
    const req1 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"r11-1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "R11 Draft", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts/" + draftId + "/files")) {
        if (phase === 2) {
          return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r11-files-403"}});
        }
        return Response.json({data: {items: [{kind: "file", path: "index.html", byte_size: 10}], next_cursor: null}});
      }
      if (req.method === "PATCH" && req.path === "/api/v1/drafts/" + draftId) {
        phase = 2;
        return Response.json({data: {operation_id: "op-r11-patch", state: "accepted"}}, {status: 202});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client1 = createHaeryongClient(req1, "ws1");
    const render1 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req1, client: client1, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => { changedCalls++; },
      }));
      flushEffects();
      return out;
    };
    render1();
    await ticks();
    assert.equal(render1().some(n => n.type === "button" && n.props.children === "발행"), true);
    render1().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    await render1().find(n => n.type === "form").props.onSubmit({preventDefault() {}});
    await ticks();
    const afterSub403 = render1();
    assert.equal(changedCalls, 0);
    assert.equal(afterSub403.some(n => n.type === "button" && n.props.children === "발행"), false);
    assert.equal(afterSub403.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);

    // R11-02: Revision bump drops stale ?page=old.html so rev 2 files-only draft does not keep stale HTML expectation or mount LibraryViewerShell.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let rev2Mode = false;
    const replacedPaths = [];
    const req2 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      if (op === "Open") throw new Error("unexpected Open for files-only rev 2");
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: rev2Mode ? 2 : 1, etag: rev2Mode ? "\\"r11-v2\\"" : "\\"r11-v1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: rev2Mode ? "Rev 2 Files Only" : "Rev 1 HTML", default_page: rev2Mode ? null : "old.html",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts/" + draftId + "/files")) {
        const isR2 = req.path.includes("revision=2") || rev2Mode;
        return Response.json({data: {
          items: [{kind: "file", path: isR2 ? "asset.txt" : "old.html", byte_size: 16}],
          next_cursor: null,
        }});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client2 = createHaeryongClient(req2, "ws1");
    const render2 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req2, client: client2, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, page: "old.html", desktop: false, navigate: () => {}, onOpenPath: () => {},
        onReplacePath: p => replacedPaths.push(p), register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render2();
    await ticks();
    rev2Mode = true;
    await refresh("library.invalidated");
    await ticks();
    const afterRev2 = render2();
    assert.equal(replacedPaths.includes("/drafts/" + draftId), true);
    assert.equal(afterRev2.some(n => n.props?.["data-draft-state"] === "files-only"), true);
    assert.equal(afterRev2.some(n => typeof n.type === "function" && n.type.name === "LibraryViewerShell"), false);

    // R11-03: Same-revision SSE refresh preserves dirty patchTitle/patchDefaultPage/patchUploadId,
    // while revision bump clears patchUploadId and syncs patchTitle/patchDefaultPage to the new revision.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let rev3 = 1, etag3 = "\\"r11-s1\\"", title3 = "Server R1", defaultPage3 = "r1.html";
    const req3 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: rev3, etag: etag3,
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: title3, default_page: defaultPage3,
        }});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client3 = createHaeryongClient(req3, "ws1");
    const render3 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req3, client: client3, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render3();
    await ticks();
    render3().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    const inputs1 = render3().filter(n => n.type === "input");
    assert.equal(inputs1.length, 3);
    inputs1[0].props.onChange({target: {value: "Unsaved Edit"}});
    inputs1[1].props.onChange({target: {value: "custom.html"}});
    inputs1[2].props.onChange({target: {value: "10000000-0000-0000-0000-000000000088"}});
    const afterDirty = render3().filter(n => n.type === "input");
    assert.equal(afterDirty[0].props.value, "Unsaved Edit");

    // Same-revision SSE refresh must keep dirty inputs intact.
    await refresh("library.invalidated");
    await ticks();
    const afterSameRev = render3().filter(n => n.type === "input");
    assert.equal(afterSameRev[0].props.value, "Unsaved Edit");
    assert.equal(afterSameRev[1].props.value, "custom.html");
    assert.equal(afterSameRev[2].props.value, "10000000-0000-0000-0000-000000000088");

    // Revision bump clears patchUploadId and updates title/default_page to the new revision.
    rev3 = 2; etag3 = "\\"r11-s2\\""; title3 = "Rev 2 Title"; defaultPage3 = "new.html";
    await refresh("library.invalidated");
    await ticks();
    const afterNewRev = render3().filter(n => n.type === "input");
    assert.equal(afterNewRev[0].props.value, "Rev 2 Title");
    assert.equal(afterNewRev[1].props.value, "new.html");
    assert.equal(afterNewRev[2].props.value, "");

    cleanups.forEach(fn => fn?.());
  `);
});

test("R12 remediations: 403 draft download clears draft state, stale paginated 410 ignores newer revision, openDesktopViewer fences stale Grant, and in-flight Open honors latest selected page", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R12-01: downloadDraftFile 403 FORBIDDEN clears draft state and surfaces ErrorCard 403.
    const req1 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      if (op === "Download") {
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r12-dl-403"}});
      }
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"r12-1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "R12 Download", default_page: null,
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts/" + draftId + "/files")) {
        return Response.json({data: {items: [{kind: "file", path: "asset.txt", byte_size: 8}], next_cursor: null}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client1 = createHaeryongClient(req1, "ws1");
    const render1 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req1, client: client1, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render1();
    await ticks();
    render1().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    await render1().find(n => n.type === "button" && n.props.children === "파일 다운로드").props.onClick();
    await ticks();
    const afterDl403 = render1();
    assert.equal(afterDl403.some(n => n.type === "button" && n.props.children === "발행"), false);
    assert.equal(afterDl403.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);

    // R12-02: Delayed 410 TARGET_GONE from rev 1 pagination does not clear rev 2 draft state.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let rev2State = 1, rejectPage2Gate, page2Gate = new Promise(r => { rejectPage2Gate = r; });
    const req2 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: rev2State, etag: "\\"r12-v" + rev2State + "\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Rev " + rev2State, default_page: "index.html",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts/" + draftId + "/files")) {
        if (req.path.includes("cursor=c2")) return await page2Gate;
        return Response.json({
          data: {items: [{kind: "file", path: "index.html", byte_size: 10}], next_cursor: rev2State === 1 ? "c2" : null},
        });
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client2 = createHaeryongClient(req2, "ws1");
    const render2 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req2, client: client2, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: false, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render2();
    await ticks();
    render2().find(n => n.type === "button" && n.props.children === "초안 정보·작업").props.onClick();
    render2().find(n => n.type === "button" && n.props.children === "더 보기").props.onClick();
    rev2State = 2;
    await refresh("library.invalidated");
    await ticks();
    rejectPage2Gate(Response.json({error: {code: "TARGET_GONE"}}, {status: 410, headers: {"X-Request-Id": "req-r12-stale-410"}}));
    await ticks();
    const afterStale410 = render2();
    assert.equal(afterStale410.some(n => n.type === "button" && n.props.children === "발행"), true);
    assert.equal(afterStale410.some(n => typeof n.type === "function" && n.type.name === "ErrorCard"), false);

    // R12-03: openDesktopViewer drops stale Grant resolution once draft revision changes while Grant is in flight.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const openedPayloads = [];
    globalThis.window.webkit = {messageHandlers: {gulLibraryOpen: {postMessage: v => openedPayloads.push(v)}}};
    let rev3 = 1, resolveGrant1;
    const grantGate1 = new Promise(r => { resolveGrant1 = r; });
    let grantCalls = 0;
    const req3 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      if (op === "Grant") {
        grantCalls++;
        if (grantCalls === 1) return await grantGate1;
        return Response.json({origin: "http://127.0.0.1:43124", grant: "G".repeat(43)});
      }
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: rev3, etag: "\\"r12-g" + rev3 + "\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Grant Rev " + rev3, default_page: rev3 === 1 ? "one.html" : "two.html",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts/" + draftId + "/files")) {
        return Response.json({data: {items: [{kind: "file", path: rev3 === 1 ? "one.html" : "two.html", byte_size: 10}], next_cursor: null}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client3 = createHaeryongClient(req3, "ws1");
    const render3 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req3, client: client3, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render3();
    await ticks();
    // Rev 1 Grant is now in flight; bump revision to 2 so rev 2 issues Grant #2, then resolve stale Grant #1.
    rev3 = 2;
    await refresh("library.invalidated");
    await ticks();
    render3();
    await ticks();
    resolveGrant1(Response.json({origin: "http://127.0.0.1:43123", grant: "S".repeat(43)}));
    await ticks();
    assert.equal(openedPayloads.length, 1);
    assert.equal(openedPayloads[0].revision, 2);
    assert.equal(openedPayloads[0].path.includes("two.html"), true);
    delete globalThis.window.webkit;

    // R12-04: LibraryViewerShell selecting page B while Open for page A is in flight opens iframe at B and does not revert URL to A.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let resolveOpenA, openAGate = new Promise(r => { resolveOpenA = r; });
    const shellFrames4 = [], locationUpdates = [];
    const req4 = async (op, _body, opts) => {
      if (op === "ReadBootstrap") return Response.json({page: "a.html", policy_key: "policy-key-1", state: "ready", files: []});
      if (op === "Open") return await openAGate;
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return new Response(null, {status: 204});
    };
    let embeddedPage4 = "a.html";
    const renderShell4 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: req4,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: 1, ifMatch: "\\"r12\\"", page: embeddedPage4},
        onLocationChange: loc => locationUpdates.push(loc),
      }));
      const divNode = out.find(n => n.type === "div" && n.props?.ref && !n.props.className);
      if (divNode?.props?.ref?.current === null) divNode.props.ref.current = {append(el) { shellFrames4.push(el); }};
      flushEffects();
      return out;
    };
    renderShell4();
    await ticks();
    renderShell4();
    await ticks();
    // Switch to page b.html while Open(a.html) is still in flight.
    embeddedPage4 = "b.html";
    renderShell4();
    await ticks();
    resolveOpenA(Response.json({
      session_id: "s-r12", delivery: "single_port_opaque_sandbox", session_proof: "f".repeat(64),
      content_base_url: "/rd/" + "f".repeat(36) + "/", entry_url: "/rd/" + "f".repeat(36) + "/a.html",
      draft_id: draftId, page: "a.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
    }, {status: 201}));
    await ticks();
    assert.equal(shellFrames4.length, 1);
    assert.equal(shellFrames4[0].src.endsWith("/b.html"), true);
    assert.equal(locationUpdates.some(l => l.page === "a.html"), false);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R13 remediations: embedded shell 403 clears parent draft, pre-handshake page swap updates expected firstPage, PublishedReaderView fences stale Grant, and ReadBootstrap/moreFiles reject mismatched draft revision", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {PublishedReaderView} = await import("./frontend/src/library/published-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R13-01: Embedded LibraryViewerShell 403 on download clears parent DraftReaderView (removes Publish button & renders ErrorCard).
    const req1 = async (op, input) => {
      if (op === "ReadBootstrap") {
        return Response.json({page: "index.html", policy_key: "policy-key-1", state: "files", revision: 1, files: [{path: "asset.txt", size_bytes: 8}]});
      }
      if (op === "Download") {
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r13-shell-dl-403"}});
      }
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"r13-1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "R13 Shell 403", default_page: "index.html",
        }});
      }
      if (req.method === "GET" && req.path.startsWith("/api/v1/drafts/" + draftId + "/files")) {
        return Response.json({data: {items: [{kind: "file", path: "index.html", byte_size: 10}], next_cursor: null}});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client1 = createHaeryongClient(req1, "ws1");
    const render1 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req1, client: client1, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: false, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render1();
    await ticks();
    const mountedTree1 = render1();
    assert.equal(mountedTree1.some(n => n.type === "button" && n.props.children === "발행"), true);
    const shellProps1 = mountedTree1.find(n => n.type === LibraryViewerShell).props;
    shellProps1.onAccessLoss(403, {source: "cockpit.Download", status: 403, request_id: "req-r13-shell-dl-403"});
    await ticks();
    const afterShellLoss = render1();
    assert.equal(afterShellLoss.some(n => n.type === "button" && n.props.children === "발행"), false);
    assert.equal(afterShellLoss.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);

    // Verify LibraryViewerShell itself calls onAccessLoss when its download() receives 403:
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const accessLossEvents = [];
    const renderShell1 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: req1,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: 1, ifMatch: "\\"r13-1\\""},
        onAccessLoss: (status, meta) => accessLossEvents.push({status, meta}),
      }));
      flushEffects();
      return out;
    };
    renderShell1();
    await ticks();
    await renderShell1().find(n => n.type === "button" && n.props.children === "파일 다운로드").props.onClick();
    await ticks();
    await renderShell1().find(n => n.type === "button" && n.props.children === "메모리로 파일 준비").props.onClick();
    await ticks();
    assert.equal(accessLossEvents.length, 1);
    assert.equal(accessLossEvents[0].status, 403);

    // R13-02: Swapping active.frame.src from a.html to b.html before first viewer.loaded updates expectedFirstPage so b.html handshake succeeds!
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const shellFrames2 = [];
    const postedMsgs2 = [];
    const origCreateEl2 = globalThis.document.createElement;
    globalThis.document.createElement = tag => {
      const el = origCreateEl2(tag);
      el.contentWindow = {postMessage: (m, _o, _t) => postedMsgs2.push(m)};
      return el;
    };
    const req2 = async (op, _body, opts) => {
      if (op === "ReadBootstrap") return Response.json({page: "a.html", policy_key: "policy-key-1", state: "ready", revision: 1, files: []});
      if (op === "Open") {
        return Response.json({
          session_id: "s-r13-2", delivery: "single_port_opaque_sandbox", session_proof: "a".repeat(64),
          content_base_url: "/rd/" + "a".repeat(36) + "/", entry_url: "/rd/" + "a".repeat(36) + "/a.html",
          draft_id: draftId, page: "a.html", lease_expires_at: new Date(Date.now() + 60_000).toISOString(),
        }, {status: 201});
      }
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return new Response(null, {status: 204});
    };
    let embeddedPage2 = "a.html";
    const renderShell2 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: req2,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: 1, ifMatch: "\\"r13-2\\"", page: embeddedPage2},
      }));
      const divNode = out.find(n => n.type === "div" && n.props?.ref && !n.props.className);
      if (divNode?.props?.ref?.current === null) divNode.props.ref.current = {append(el) { shellFrames2.push(el); }};
      flushEffects();
      return out;
    };
    renderShell2();
    await ticks();
    renderShell2();
    await ticks();
    assert.equal(shellFrames2.length, 1);
    // Swap to b.html BEFORE first viewer.loaded handshake completes!
    embeddedPage2 = "b.html";
    renderShell2();
    await ticks();
    assert.equal(shellFrames2[0].src.endsWith("/b.html"), true);
    winListeners.get("message")?.forEach(fn => fn({
      source: shellFrames2[0].contentWindow,
      origin: "null",
      data: {
        type: "viewer.loaded",
        announcement_id: "10000000-0000-4000-8000-000000000101",
        render_instance_id: "10000000-0000-4000-8000-000000000102",
        document_id: draftId,
        version_id: draftId,
        session_id: "s-r13-2",
        session_proof: "a".repeat(64),
        page_path: "b.html",
        location: {page_path: "b.html", page_query: "", page_fragment: ""},
      },
    }));
    await ticks();
    assert.equal(postedMsgs2.some(m => m?.type === "host.connect"), true);
    globalThis.document.createElement = origCreateEl2;

    // R13-03: PublishedReaderView cancels/fences stale desktop Grant when target changes A -> B while Grant A is in flight.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const pubOpened3 = [];
    globalThis.window.webkit = {messageHandlers: {gulLibraryOpen: {postMessage: v => pubOpened3.push(v)}}};
    let pubVer3 = verId, grantCount3 = 0, resolveGrantA3;
    const grantGateA3 = new Promise(r => { resolveGrantA3 = r; });
    const verB3 = "10000000-0000-0000-0000-000000000077";
    const pubReq3 = async (op, _input) => {
      if (op === "Grant") {
        grantCount3++;
        if (grantCount3 === 1) return await grantGateA3;
        return Response.json({origin: "http://127.0.0.1:43125", grant: "B".repeat(43)});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const pubClient3 = createHaeryongClient(pubReq3, "ws1");
    const renderPub3 = () => {
      cursor = 0;
      const out = nodes(PublishedReaderView({
        request: pubReq3, client: pubClient3, workspace: "ws1", base: "/cockpit/library/w/ws1",
        documentId: docId, versionId: pubVer3, query: "", fragment: "", features: {}, desktop: true,
        panel: undefined, note: undefined, deleteNote: undefined, stepUp: undefined,
        navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {}, readerControls: null,
      }));
      flushEffects();
      return out;
    };
    renderPub3();
    await ticks();
    pubVer3 = verB3;
    renderPub3();
    await ticks();
    resolveGrantA3(Response.json({origin: "http://127.0.0.1:43124", grant: "A".repeat(43)}));
    await ticks();
    assert.equal(pubOpened3.length, 1);
    assert.equal(pubOpened3[0].path.includes(verB3), true);
    delete globalThis.window.webkit;

    // R13-04: ReadBootstrap / moreFiles reject mismatched revision from newer candidate and notify onRevisionMismatch without merging.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const revMismatchCalls = [];
    let bootReqCount4 = 0;
    const req4 = async (op) => {
      if (op === "ReadBootstrap") {
        bootReqCount4++;
        if (bootReqCount4 === 1) {
          return Response.json({page: "", policy_key: "policy-key-1", state: "files", revision: 1, files: [{path: "rev1.txt", size_bytes: 4}], next_cursor: "c2"});
        }
        return Response.json({page: "", policy_key: "policy-key-1", state: "files", revision: 2, files: [{path: "rev2.txt", size_bytes: 9}], next_cursor: null});
      }
      return Response.json({data: {}});
    };
    const renderShell4 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: req4,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: 1, ifMatch: "\\"r13-4\\""},
        onRevisionMismatch: actual => revMismatchCalls.push(actual),
      }));
      flushEffects();
      return out;
    };
    renderShell4();
    await ticks();
    await renderShell4().find(n => n.type === "button" && n.props.children === "파일 더 보기").props.onClick();
    await ticks();
    const afterMismatch = renderShell4();
    assert.equal(revMismatchCalls.length, 1);
    assert.equal(revMismatchCalls[0], 2);
    assert.equal(afterMismatch.some(n => String(n.props?.children || "").includes("rev2.txt")), false);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R14 remediations: retired Renew 403 ignores onAccessLoss, desktop __GUL_LIBRARY_DRAFT_REVISION__ pins ReadBootstrap, unmount invalidates loadDraft, and published lookup 403 clears draft state", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {LibraryViewerShell} = await import("./frontend/src/library-viewer-shell.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");

    // R14-01: Retired session's late Renew 403 must NOT invoke onAccessLoss on newer draft revision.
    let releaseRenew1, renewGate1 = new Promise(r => { releaseRenew1 = r; }), openCount1 = 0, accessLossCount1 = 0;
    const shellFrames1 = [];
    const req1 = async (op, _body, opts) => {
      if (op === "ReadBootstrap") return Response.json({page: "index.html", policy_key: "policy-key-1", state: "ready", revision: 1, files: []});
      if (op === "Open") {
        openCount1++;
        return Response.json({
          session_id: "s-r14-" + openCount1, delivery: "single_port_opaque_sandbox", session_proof: "b".repeat(64),
          content_base_url: "/rd/" + "b".repeat(36) + "/", entry_url: "/rd/" + "b".repeat(36) + "/index.html",
          draft_id: draftId, page: "index.html", lease_expires_at: new Date(Date.now() + 90).toISOString(),
        }, {status: 201});
      }
      if (op === "Renew") return await renewGate1;
      if (op === "Watch") {
        return new Response(new ReadableStream({start(c) { opts?.signal?.addEventListener("abort", () => { try { c.close(); } catch {} }, {once: true}); }}), {status: 200});
      }
      return new Response(null, {status: 204});
    };
    let rev1 = 1;
    const renderShell1 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({
        request: req1,
        embedded: {kind: "draft", workspace: "ws1", draftId, revision: rev1, ifMatch: "\\"r14-" + rev1 + "\\""},
        onAccessLoss: () => { accessLossCount1++; },
      }));
      const divNode = out.find(n => n.type === "div" && n.props?.ref && !n.props.className);
      if (divNode?.props?.ref?.current === null) divNode.props.ref.current = {append(el) { shellFrames1.push(el); }};
      flushEffects();
      return out;
    };
    renderShell1();
    await ticks();
    renderShell1();
    await ticks();
    // Wait until rev 1's Renew timer fires (delay >= 25ms) so Renew 1 is in flight, then switch to rev 2.
    await new Promise(r => setTimeout(r, 45));
    rev1 = 2;
    renderShell1();
    await ticks();
    releaseRenew1(Response.json({error: {code: "FORBIDDEN"}}, {status: 403}));
    await ticks();
    assert.equal(accessLossCount1, 0);

    // R14-02: Standalone LibraryViewerShell reads window.__GUL_LIBRARY_DRAFT_REVISION__ and sends pinned revision to ReadBootstrap.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const prevLoc = globalThis.location;
    globalThis.location = {...prevLoc, pathname: "/cockpit/library/view", search: "?draft_id=" + draftId + "&workspace=ws1"};
    globalThis.window.location = globalThis.location;
    globalThis.window.__GUL_LIBRARY_DRAFT_REVISION__ = 9;
    const bootPayloads2 = [];
    const req2 = async (op, body) => {
      if (op === "ReadBootstrap") {
        bootPayloads2.push(body);
        return Response.json({code: "revision_mismatch"}, {status: 409});
      }
      return Response.json({});
    };
    const renderStandalone2 = () => {
      cursor = 0;
      const out = nodes(LibraryViewerShell({request: req2}));
      flushEffects();
      return out;
    };
    renderStandalone2();
    await ticks();
    assert.equal(bootPayloads2.length, 1);
    assert.equal(bootPayloads2[0].revision, 9);
    const mismatchTree2 = renderStandalone2();
    assert.equal(mismatchTree2.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && String(n.props.message).includes("리비전")), true);
    delete globalThis.window.__GUL_LIBRARY_DRAFT_REVISION__;
    globalThis.location = prevLoc;
    globalThis.window.location = prevLoc;

    // R14-03: Unmounting DraftReaderView invalidates in-flight loadDraft() so delayed rev bump cannot call onReplacePath/handleLocation.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    let unmountRev = 1, resolveRefresh3, refreshGate3 = new Promise(r => { resolveRefresh3 = r; });
    const replacedPaths3 = [];
    const req3 = async (op, input) => {
      if (op === "ReadBootstrap") return Response.json({error: {code: "UNAVAILABLE"}}, {status: 503});
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        if (unmountRev === 2) return await refreshGate3;
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"r14-u1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Mount", default_page: "one.html",
        }});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client3 = createHaeryongClient(req3, "ws1");
    const render3 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req3, client: client3, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, page: "one.html", desktop: false, navigate: () => {}, onOpenPath: () => {},
        onReplacePath: p => replacedPaths3.push(p), register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render3();
    await ticks();
    unmountRev = 2;
    void refresh("library.invalidated");
    // Unmount immediately while rev 2 draftDetail is in flight!
    cleanups.forEach(fn => fn?.());
    resolveRefresh3(Response.json({data: {
      draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
      state: "ready", revision: 2, etag: "\\"r14-u2\\"",
      created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
      title: "Unmounted", default_page: "two.html",
    }}));
    await ticks();
    assert.equal(replacedPaths3.length, 0);

    // R14-05: Published draft whose post-load history read returns 403 clears draft state and shows ErrorCard 403.
    cleanups.forEach(fn => fn?.());
    slots.length = 0; prevDeps.length = 0; cleanups.length = 0; hooksInitialized = false;
    winListeners.clear(); docListeners.clear();
    const req5 = async (_op, input) => {
      const req = input;
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId + "/history") {
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r14-pub-403"}});
      }
      if (req.method === "GET" && req.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "published", revision: 3, etag: "\\"r14-p3\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Revoked Published Draft", default_page: "index.html",
        }});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client5 = createHaeryongClient(req5, "ws1");
    const render5 = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req5, client: client5, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => {},
      }));
      flushEffects();
      return out;
    };
    render5();
    await ticks();
    const afterPub403 = render5();
    assert.equal(afterPub403.some(n => n.props?.["data-draft-state"] === "published"), false);
    assert.equal(afterPub403.some(n => typeof n.type === "function" && n.type.name === "ErrorCard" && n.props.error?.status === 403), true);

    cleanups.forEach(fn => fn?.());
  `);
});

test("R15-05: POST /publish 200 followed by 403 post-publish lookup clears draft state and distinguishes post-publish lookup error", () => {
  return runIsolatedReactScenario(`
    const {DraftReaderView} = await import("./frontend/src/library/draft-reader.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    let changedCalls = 0;
    const req = async (_op, input) => {
      const r = input;
      if (r.method === "GET" && r.path === "/api/v1/versions/" + verId) {
        return Response.json({error: {code: "FORBIDDEN"}}, {status: 403, headers: {"X-Request-Id": "req-r15-05-403"}});
      }
      if (r.method === "GET" && r.path === "/api/v1/drafts/" + draftId) {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          state: "ready", revision: 1, etag: "\\"r15-1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Publish Then Lookup 403", default_page: "index.html",
        }});
      }
      if (r.method === "POST" && r.path === "/api/v1/drafts/" + draftId + "/publish") {
        return Response.json({data: {
          draft_id: draftId, project_id: projId, document_id: null, base_version_id: null,
          published_version_id: verId,
          state: "published", revision: 1, etag: "\\"r15-p1\\"",
          created_at: "2026-12-20T00:00:00Z", updated_at: "2026-12-20T00:00:00Z",
          title: "Publish Then Lookup 403", default_page: "index.html",
        }});
      }
      return Response.json({data: {items: [], next_cursor: null}});
    };
    const client = createHaeryongClient(req, "ws1");
    const render = () => {
      cursor = 0;
      const out = nodes(DraftReaderView({
        request: req, client, workspace: "ws1", base: "/cockpit/library/w/ws1",
        draftId, desktop: true, navigate: () => {}, onOpenPath: () => {}, register, onChanged: () => { changedCalls++; },
      }));
      flushEffects();
      return out;
    };
    render();
    await ticks();
    render().find(n => n.type === "button" && n.props.children === "발행").props.onClick();
    await render().find(n => n.type === "button" && n.props.children === "확인").props.onClick();
    await ticks();
    const afterTree = render();
    assert.equal(changedCalls, 1);
    const errCard = afterTree.find(n => typeof n.type === "function" && n.type.name === "ErrorCard");
    assert.equal(Boolean(errCard), true);
    assert.equal(String(errCard.props.message).includes("초안이 발행되었으나"), true);
    assert.equal(errCard.props.error?.status, 403);
    assert.equal(afterTree.some(n => n.type === "button" && n.props.children === "발행"), false);

    cleanups.forEach(fn => fn?.());
  `);
});
