import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";
import {renderToStaticMarkup} from "react-dom/server";
import {handoffsCopy as copy} from "./i18n/ko";
import {parseHandoff, parseHandoffEvents, parseReviewNote, type HandoffsAreaState} from "./handoffs-model";
import {HandoffsObservation, type HandoffsObservationProps} from "./handoffs-view";
import {initialHandoffsState, type HandoffDetailState, type HandoffsState} from "./handoffs-watch";

function runInteractiveHandoffs(scenario: string) {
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
        if (!(index in frame)) frame[index] = "hid-" + (++idCounter);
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
        if (!(index in store)) store[index] = value;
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
    globalThis.window = Object.assign(new EventTarget(), {
      matchMedia: () => ({matches: false, addEventListener() {}, removeEventListener() {}}),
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
    const checkboxes = new Map();
    const forms = new Map();
    const passwordRefs = [];
    const tablists = [];
    const focused = [];
    const refNodes = new Map();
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
      if (node.type === "input" && node.props.type === "password" && node.props.ref) {
        passwordRefs.push(node.props.ref);
      }
      const label = walk(node.props.children, path + "/" + String(node.type));
      if (node.type === "button") {
        buttons.set(label, node.props);
        if (typeof node.props.ref === "function") {
          let stub = refNodes.get(path);
          if (!stub) {
            stub = {focus() { focused.push(label); }};
            refNodes.set(path, stub);
          }
          node.props.ref(stub);
        } else if (node.props.ref && typeof node.props.ref === "object") {
          node.props.ref.current = {focus() { focused.push(label); }};
        }
      }
      if (node.type === "div" && node.props.role === "tablist") {
        tablists.push(node.props);
      }
      if (node.type === "form" && node.props["aria-label"]) forms.set(node.props["aria-label"], node.props);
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
        checkboxes.clear();
        forms.clear();
        passwordRefs.length = 0;
        tablists.length = 0;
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
    timeout: 10000,
    stdout: "pipe",
    stderr: "pipe",
  });
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
}

const mdHandoff = parseHandoff({
  id: "h-001",
  title: "API Contract <script>alert(1)</script>",
  senderKind: "registered_project",
  senderProjectId: "p-alpha",
  senderProjectSlug: "alpha",
  recipientProjectId: "p-beta",
  recipientProjectSlug: "beta",
  revision: 2,
  rowVersion: 5,
  reviewState: "awaiting_recipient",
  firstFetchedAt: null,
  pinned: false,
  archivedAt: null,
  deletedAt: null,
  createdAt: "2026-12-16T10:00:00Z",
  updatedAt: "2026-12-16T10:05:00Z",
  pendingDeletionRequest: false,
  hasReviewNote: true,
  currentArtifact: {
    id: "art-1",
    mimeType: "text/markdown",
    sizeBytes: 120,
    sha256: "a".repeat(64),
    originalName: "contract.md",
    materialized: true,
  },
});

const htmlHandoff = parseHandoff({
  id: "h-html",
  title: "HTML Report",
  senderKind: "unregistered_workspace",
  recipientProjectId: "p-beta",
  recipientProjectSlug: "beta",
  revision: 1,
  rowVersion: 3,
  reviewState: "accepted",
  firstFetchedAt: null,
  pinned: true,
  archivedAt: null,
  deletedAt: null,
  createdAt: "2026-12-16T10:00:00Z",
  updatedAt: "2026-12-16T10:05:00Z",
  pendingDeletionRequest: true,
  hasReviewNote: false,
  currentArtifact: {
    id: "art-html",
    mimeType: "text/html",
    sizeBytes: 512,
    sha256: "c".repeat(64),
    originalName: "preview.html",
    materialized: true,
  },
});

const liveDetail = (overrides: Partial<HandoffDetailState> = {}): HandoffDetailState => ({
  id: mdHandoff.id,
  status: "ready",
  handoff: mdHandoff,
  artifact: mdHandoff.currentArtifact,
  reviewNote: parseReviewNote({
    id: "rn-1",
    handoffId: "h-001",
    targetRevision: 2,
    body: "Review note with <img src=x onerror=alert(1)> and [link](https://evil.test)",
    updatedAt: "2026-12-16T10:06:00Z",
  }),
  reviewNoteStatus: "ready",
  events: parseHandoffEvents([
    {id: "ev-1", eventType: "HANDOFF_CREATED", actorKind: "project", actorId: "alpha", rowVersion: 1, createdAt: "2026-12-16T10:00:00Z"},
  ]),
  eventsLoaded: true,
  stale: false,
  refreshing: false,
  ...overrides,
});

const liveState = (overrides: Partial<HandoffsState> = {}): HandoffsState => ({
  ...initialHandoffsState,
  connection: "live",
  sawFrame: true,
  projects: [
    {project: {id: "p-alpha", slug: "alpha", displayName: "Alpha", description: null, status: "active", archived: false, createdAt: null, updatedAt: null}, bindingCount: 1, unbound: false},
    {project: {id: "p-beta", slug: "beta", displayName: "Beta", description: null, status: "active", archived: false, createdAt: null, updatedAt: null}, bindingCount: 1, unbound: false},
  ],
  list: {
    status: "ready",
    rows: [mdHandoff, htmlHandoff],
    nextCursor: "hcur-2",
    pages: 0,
    loadingMore: false,
    stale: false,
    observedAt: "2026-12-16T10:07:00Z",
  },
  detail: liveDetail(),
  ...overrides,
});

const renderObservation = (overrides: Partial<HandoffsObservationProps> = {}) =>
  renderToStaticMarkup(<HandoffsObservation
    area="ready"
    state={liveState()}
    wide={true}
    onRefresh={() => {}}
    onFilterChange={() => {}}
    onMore={() => {}}
    onSelect={() => {}}
    onRefreshDetail={() => {}}
    bodyBusy={false}
    onLoadBody={() => {}}
    onDownloadAttachment={() => {}}
    actionBusy={false}
    actionFeedback={{}}
    onOpenForm={() => {}}
    onConfirmAction={() => {}}
    canStepUp={true}
    onAccept={() => {}}
    onDecline={() => {}}
    onPin={() => {}}
    onArchive={() => {}}
    onDeletionRequest={() => {}}
    onDeletionApprove={() => {}}
    onDeletionReject={() => {}}
    onRemoveReviewNote={() => {}}
    onStepUp={async () => {}}
    {...overrides}
  />);

test("renders every honest area state without daemon start/restart or compose/upload controls", () => {
  const states: HandoffsAreaState[] = ["loading", "disabled", "unregistered", "absent", "remoteHidden", "unavailable", "denied", "incompatible", "busy"];
  const seen = new Set<string>();
  for (const area of states) {
    const html = renderObservation({area, state: initialHandoffsState});
    expect(html).toContain(`data-handoffs-state="${area}"`);
    expect(html).toContain(copy.state[area]!);
    seen.add(copy.state[area]!);
    for (const forbidden of ["데몬 시작", "재시작", "새 핸드오프", "업로드", "경로 가져오기", "리비전 수정"]) {
      expect(html).not.toContain(forbidden);
    }
  }
  expect(seen.size).toBe(states.length);
  for (const forbidden of ["데몬 시작", "재시작", "새 핸드오프", "업로드", "경로 가져오기", "리비전 수정"]) {
    expect(JSON.stringify(copy)).not.toContain(forbidden);
  }
});

test("renders inert metadata, real 5-state filter, sender labels, per-op action gating, review-note error state, and download-only for HTML artifacts", () => {
  const mdHtml = renderObservation();
  expect(mdHtml).toContain("API Contract &lt;script&gt;alert(1)&lt;/script&gt;");
  expect(mdHtml).not.toContain("<script>");
  expect(mdHtml).not.toContain("<img ");
  expect(mdHtml).not.toContain("<a ");
  expect(mdHtml).not.toContain("<iframe");
  expect(mdHtml).toContain(copy.detail.readEffectNotice);
  expect(mdHtml).toContain(copy.detail.loadBody);
  expect(mdHtml).toContain(copy.detail.downloadAttachment);
  expect(mdHtml).toContain(copy.more);
  expect(mdHtml).toContain("HANDOFF_CREATED");
  // Real 5-state reviewState options only; no box filter or invented review states.
  for (const state of ["awaiting_recipient", "changes_requested", "accepted", "declined", "withdrawn"]) {
    expect(mdHtml).toContain(`value="${state}"`);
  }
  for (const invalid of ['value="pending"', 'value="in_review"', 'value="deletion_requested"', 'value="deleted"', 'value="inbox"', 'value="outbox"']) {
    expect(mdHtml).not.toContain(invalid);
  }
  // Unregistered workspace sender label resolves cleanly.
  expect(mdHtml).toContain(copy.badges.unregisteredSender);
  // Active review note blocks accept with explicit Korean hint.
  expect(mdHtml).toContain('data-handoff-hint="review-note-blocks-accept"');
  expect(mdHtml).toContain(copy.actions.hints.reviewNoteBlocksAccept);

  // User sender & tombstone retention controls (pin/unpin + archive/unarchive remain available on tombstones!).
  const tombstone = parseHandoff({
    id: "h-tomb",
    title: "Deleted Accepted Handoff",
    senderKind: "user",
    recipientProjectId: "p-beta",
    recipientProjectSlug: "beta",
    revision: 1,
    rowVersion: 9,
    reviewState: "accepted",
    pinned: true,
    archivedAt: null,
    deletedAt: "2026-12-16T11:00:00Z",
    pendingDeletionRequest: false,
    hasReviewNote: false,
  });
  const tombView = renderObservation({
    state: liveState({
      detail: liveDetail({id: tombstone.id, handoff: tombstone, artifact: null, reviewNote: null, reviewNoteStatus: "ready"}),
    }),
  });
  expect(tombView).toContain(copy.badges.userSender);
  expect(tombView).toContain(`>${copy.actions.unpin}</button>`);
  expect(tombView).toContain(`>${copy.actions.archive}</button>`);
  expect(tombView).not.toContain(`>${copy.actions.accept}</button>`);
  expect(tombView).not.toContain(`>${copy.actions.decline}</button>`);
  expect(tombView).toContain(copy.detail.noReviewNote);

  // Non-terminal handoff with pending deletion disables deletionApprove & archive and shows terminal hint.
  const nonTerminalPendingDel = parseHandoff({
    id: "h-nonterm",
    title: "Pending Deletion Nonterminal",
    senderKind: "registered_project",
    senderProjectId: "p-alpha",
    senderProjectSlug: "alpha",
    recipientProjectId: "p-beta",
    recipientProjectSlug: "beta",
    revision: 1,
    rowVersion: 2,
    reviewState: "awaiting_recipient",
    pinned: false,
    archivedAt: null,
    deletedAt: null,
    pendingDeletionRequest: true,
    hasReviewNote: false,
  });
  const nonTermView = renderObservation({
    state: liveState({
      detail: liveDetail({id: nonTerminalPendingDel.id, handoff: nonTerminalPendingDel, artifact: null, reviewNote: null, reviewNoteStatus: "ready"}),
    }),
  });
  expect(nonTermView).toContain('data-handoff-hint="deletion-approve-terminal"');
  expect(nonTermView).toContain(copy.actions.hints.deletionApproveRequiresTerminal);
  expect(nonTermView).toContain(`disabled="" aria-expanded="false">${copy.actions.deletionApprove}</button>`);
  expect(nonTermView).toContain(`disabled="">${copy.actions.archive}</button>`);

  // Review-note error state must NOT render "등록된 검토 메모가 없습니다.".
  const noteErrView = renderObservation({
    state: liveState({
      detail: liveDetail({reviewNote: undefined, reviewNoteStatus: "error", reviewNoteError: "busy"}),
    }),
  });
  expect(noteErrView).toContain('data-handoff-review-note-error="true"');
  expect(noteErrView).toContain(copy.detail.reviewNoteBusy);
  expect(noteErrView).not.toContain(copy.detail.noReviewNote);

  const htmlArtifactView = renderObservation({
    state: liveState({
      detail: liveDetail({id: htmlHandoff.id, handoff: htmlHandoff, artifact: htmlHandoff.currentArtifact, reviewNote: null, reviewNoteStatus: "ready"}),
    }),
  });
  expect(htmlArtifactView).toContain('data-handoff-download-only="true"');
  expect(htmlArtifactView).not.toContain(copy.detail.loadBody);
  expect(htmlArtifactView).toContain(copy.detail.downloadAttachment);
  expect(htmlArtifactView).not.toContain("<iframe");
  expect(htmlArtifactView).toContain(copy.actions.deletionApprove);
  expect(htmlArtifactView).toContain(copy.actions.deletionReject);

  // Mobile layout (narrow) with selected detail hides list and shows back button.
  const narrowDetail = renderObservation({wide: false});
  expect(narrowDetail).toContain('data-handoffs-layout="narrow"');
  expect(narrowDetail).toContain(copy.closeDetail);
  expect(narrowDetail).not.toContain("handoffs-list-pane");

  // Comment & removal gating matrix (T2-R2-02):
  // 1) Active review note -> accept disabled, removal offered on nonterminal.
  expect(mdHtml).toContain(`disabled="">${copy.actions.accept}</button>`);
  expect(mdHtml).toContain(`>${copy.actions.removeReviewNote}</button>`);

  // 2) General comment with review_note.get === null on nonterminal -> accept ENABLED, removal OFFERED, comment metadata shown (NOT "noReviewNote").
  const generalCommentHandoff = parseHandoff({
    id: "h-gen-comment",
    title: "General Comment Handoff",
    senderKind: "registered_project",
    senderProjectId: "p-alpha",
    senderProjectSlug: "alpha",
    recipientProjectId: "p-beta",
    recipientProjectSlug: "beta",
    revision: 1,
    rowVersion: 4,
    reviewState: "awaiting_recipient",
    pinned: false,
    archivedAt: null,
    deletedAt: null,
    pendingDeletionRequest: false,
    hasReviewNote: false,
    comment: {
      handoffId: "h-gen-comment",
      authorKind: "project",
      authorProjectId: "p-beta",
      targetRevision: 1,
      purpose: "general",
      active: true,
      createdAt: "2026-12-16T10:08:00Z",
      updatedAt: "2026-12-16T10:09:00Z",
    },
  });
  const generalView = renderObservation({
    state: liveState({
      detail: liveDetail({id: generalCommentHandoff.id, handoff: generalCommentHandoff, artifact: null, reviewNote: null, reviewNoteStatus: "ready"}),
    }),
  });
  expect(generalView).toContain(`class="read-primary-btn">${copy.actions.accept}</button>`);
  expect(generalView).not.toContain('data-handoff-hint="review-note-blocks-accept"');
  expect(generalView).toContain(`>${copy.actions.removeReviewNote}</button>`);
  expect(generalView).toContain('data-handoff-comment-meta="true"');
  expect(generalView).toContain('data-handoff-comment-purpose="general"');
  expect(generalView).toContain('data-handoff-comment-active="true"');
  expect(generalView).not.toContain(copy.detail.noReviewNote);

  // 3) Inactive retained comment on nonterminal -> accept ENABLED, removal OFFERED, active=false shown.
  const inactiveCommentHandoff = parseHandoff({
    ...generalCommentHandoff,
    id: "h-inactive-comment",
    comment: {
      handoffId: "h-inactive-comment",
      authorKind: "project",
      authorProjectId: "p-beta",
      targetRevision: 1,
      purpose: "change_request",
      active: false,
      createdAt: "2026-12-16T10:08:00Z",
      updatedAt: "2026-12-16T10:10:00Z",
    },
  });
  const inactiveView = renderObservation({
    state: liveState({
      detail: liveDetail({id: inactiveCommentHandoff.id, handoff: inactiveCommentHandoff, artifact: null, reviewNote: null, reviewNoteStatus: "ready"}),
    }),
  });
  expect(inactiveView).toContain(`class="read-primary-btn">${copy.actions.accept}</button>`);
  expect(inactiveView).toContain(`>${copy.actions.removeReviewNote}</button>`);
  expect(inactiveView).toContain('data-handoff-comment-active="false"');
  expect(inactiveView).not.toContain(copy.detail.noReviewNote);

  // 4) Terminal Handoff with comment -> removal ABSENT.
  const terminalCommentHandoff = parseHandoff({
    ...generalCommentHandoff,
    id: "h-term-comment",
    reviewState: "accepted",
  });
  const terminalCommentView = renderObservation({
    state: liveState({
      detail: liveDetail({id: terminalCommentHandoff.id, handoff: terminalCommentHandoff, artifact: null, reviewNote: null, reviewNoteStatus: "ready"}),
    }),
  });
  expect(terminalCommentView).not.toContain(`>${copy.actions.removeReviewNote}</button>`);
  expect(terminalCommentView).toContain('data-handoff-comment-meta="true"');
  expect(terminalCommentView).not.toContain(copy.detail.noReviewNote);

  // 5) Missing comment on nonterminal -> removal ABSENT and "noReviewNote" shown.
  const noCommentView = renderObservation({
    state: liveState({
      detail: liveDetail({
        id: nonTerminalPendingDel.id,
        handoff: nonTerminalPendingDel,
        artifact: null,
        reviewNote: null,
        reviewNoteStatus: "ready",
      }),
    }),
  });
  expect(noCommentView).not.toContain(`>${copy.actions.removeReviewNote}</button>`);
  expect(noCommentView).toContain(copy.detail.noReviewNote);
});

test("interactive flow: sub-view switch + roving tabs, metadata-only open, explicit verified read_with_effect load/download, conflict refresh, pinned string confirmPinned + step-up, and mobile focus restore", () => {
  runInteractiveHandoffs(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient, sha256Hex} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, memosCopy, ko} = await import("./frontend/src/i18n/ko.ts");

    const mdBody = "# Safe Title\\n\\n<b>literal</b> [x](https://evil.test)";
    const htmlBody = "<html><body><script>alert(1)</script></body></html>";
    const mdSha = await sha256Hex(new TextEncoder().encode(mdBody));
    const htmlSha = await sha256Hex(new TextEncoder().encode(htmlBody));

    let rowVersion = 2;
    let firstFetchedAt = null;
    let stepUpVerified = false;
    let conflictOnce = true;
    const calls = [];
    const saved = [];

    const mkHandoff = (id, pinned, pendingDel, mime, name, sha, reviewState) => ({
      id,
      title: id === "h-1" ? "Markdown Handoff" : "HTML Handoff",
      senderKind: "registered_project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      revision: 1,
      rowVersion,
      reviewState,
      firstFetchedAt,
      pinned,
      archivedAt: null,
      deletedAt: null,
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: "2026-12-16T10:05:00Z",
      pendingDeletionRequest: pendingDel,
      hasReviewNote: false,
      currentArtifact: {id: "art-" + id, mimeType: mime, sizeBytes: 64, sha256: sha, originalName: name, materialized: true},
    });

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") {
        return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      if (method === "Download") {
        firstFetchedAt = "2026-12-16T12:00:00Z";
        const isMd = input.arguments.params.id === "h-1";
        return new Response(isMd ? mdBody : htmlBody, {
          status: 200,
          headers: {
            "Content-Type": "application/octet-stream",
            "Content-Disposition": 'attachment; filename="artifact"',
            "ETag": '"' + (isMd ? mdSha : htmlSha) + '"',
          },
        });
      }
      switch (input.operation) {
        case "runtime.identity":
          return Response.json({data: {installationId: "inst-test-1", version: "0.1.6"}});
        case "project.list":
          return Response.json({data: [{project: {id: "p-a", slug: "alpha", displayName: "Alpha"}, bindingCount: 1, unbound: false}]});
        case "memo.list":
          return Response.json({data: {items: [], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.list":
          return Response.json({data: {handoffs: [
            mkHandoff("h-1", false, false, "text/markdown", "doc.md", mdSha, "awaiting_recipient"),
            mkHandoff("h-2", true, true, "text/html", "report.html", htmlSha, "accepted"),
          ], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get": {
          const id = input.arguments.params.id;
          return Response.json({data: id === "h-1"
            ? mkHandoff("h-1", false, false, "text/markdown", "doc.md", mdSha, "awaiting_recipient")
            : mkHandoff("h-2", true, true, "text/html", "report.html", htmlSha, "accepted")});
        }
        case "handoff.artifact": {
          const id = input.arguments.params.id;
          return Response.json({data: {artifact: (id === "h-1"
            ? mkHandoff("h-1", false, false, "text/markdown", "doc.md", mdSha, "awaiting_recipient")
            : mkHandoff("h-2", true, true, "text/html", "report.html", htmlSha, "accepted")).currentArtifact}});
        }
        case "handoff.review_note.get":
          return Response.json({data: null});
        case "handoff.events":
          return Response.json({data: [{id: "ev-1", eventType: "HANDOFF_CREATED", actorKind: "project", actorId: "alpha", rowVersion: 1, createdAt: "2026-12-16T10:00:00Z"}]});
        case "handoff.accept":
          if (conflictOnce) {
            conflictOnce = false;
            rowVersion = 3;
            return Response.json({code: "ROW_VERSION_CONFLICT", class: "refresh"}, {status: 409});
          }
          rowVersion++;
          return Response.json({data: {handoffId: "h-1", reviewState: "accepted", revision: 1, rowVersion}});
        case "handoff.deletion_approve":
          if (!stepUpVerified) {
            return Response.json({code: "denied", class: "denied"}, {status: 403});
          }
          assert.equal(input.arguments.body.confirmPinned, "h-2");
          rowVersion++;
          return Response.json({data: {handoffId: "h-2", reviewState: "accepted", rowVersion, deleted: true}});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    let stepUpCalls = 0;
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
      async stepUp(password) {
        stepUpCalls++;
        assert.equal(password, "secret-pass");
        stepUpVerified = true;
      },
    };

    const app = react.createElement(HandoffsMemosArea, {
      clients,
      saveBlob: (bytes, filename) => saved.push({filename, text: new TextDecoder().decode(bytes)}),
    });

    let page = await draw(app);
    assert.ok(page.includes("Markdown Handoff"));
    assert.ok(page.includes("HTML Handoff"));

    // 1. ArrowRight roving focus switches to Memos and ArrowLeft returns to Handoffs.
    assert.equal(tablists.length, 1);
    tablists[0].onKeyDown({key: "ArrowRight", preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(memosCopy.boundaryNotice));
    tablists[0].onKeyDown({key: "ArrowLeft", preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes("Markdown Handoff"));

    // 2. Open h-1 -> ONLY metadata reads, ZERO Download calls!
    const h1Button = [...buttons.entries()].find(([label]) => label.includes("Markdown Handoff"));
    assert.ok(h1Button);
    h1Button[1].onClick();
    page = await draw(app);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);
    assert.ok(page.includes(handoffsCopy.detail.readEffectNotice));

    // 3. Explicit click on "본문 불러오기 (읽음 기록)" verifies SHA-256 + ETag, renders Markdown, and refreshes detail metadata.
    click(handoffsCopy.detail.loadBody);
    page = await draw(app);
    assert.equal(calls.filter(c => c.method === "Download").length, 1);
    assert.ok(page.includes("Safe Title"));
    assert.ok(page.includes("2026-12-16 12:00:00"));

    // 4. Stale conflict on accept -> conflict banner + refresh button updates rowVersion -> retry succeeds.
    click(handoffsCopy.actions.accept);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.errors.conflict));
    click(handoffsCopy.refreshLatest);
    page = await draw(app);
    click(handoffsCopy.actions.accept);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.success.accept));
    const acceptCalls = calls.filter(c => c.method === "Invoke" && c.input.operation === "handoff.accept");
    assert.equal(acceptCalls.length, 2);
    assert.equal(acceptCalls[0].input.arguments.body.expectedRowVersion, 2);
    assert.equal(acceptCalls[1].input.arguments.body.expectedRowVersion, 3);

    // 5. Mobile back button restores focus to previously selected row h-1.
    focused.length = 0;
    click(handoffsCopy.closeDetail);
    page = await draw(app);
    assert.ok(focused.some(label => label.includes("Markdown Handoff")));

    const h2Button = [...buttons.entries()].find(([label]) => label.includes("HTML Handoff"));
    assert.ok(h2Button);
    h2Button[1].onClick();
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), false);
    click(handoffsCopy.detail.downloadAttachment);
    page = await draw(app);
    assert.equal(saved.length, 1);
    assert.equal(saved[0].filename, "report.html");
    assert.ok(!page.includes("alert(1)"));

    // 6. Destructive deletion_approve on pinned terminal h-2:
    //    - Confirm disabled until confirmPinned checkbox checked
    //    - First confirm hits 403 -> opens inline step-up password form
    //    - Submitting password calls clients.stepUp, shows verified banner, does NOT auto-fire silently
    //    - Explicit second confirm click succeeds with confirmed: true, confirm: true, confirmPinned: "h-2" (ID string!), and UUID key
    click(handoffsCopy.actions.deletionApprove);
    page = await draw(app);
    assert.equal(buttons.get(handoffsCopy.actions.confirm).disabled, true);
    const pinnedBox = checkboxes.get(handoffsCopy.actions.confirmPinnedCheckbox);
    assert.ok(pinnedBox);
    pinnedBox.onChange({target: {checked: true}});
    page = await draw(app);
    assert.equal(buttons.get(handoffsCopy.actions.confirm).disabled, false);

    click(handoffsCopy.actions.confirm);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.stepUpPrompt));
    assert.equal(buttons.get(handoffsCopy.actions.confirm).disabled, true);
    assert.equal(calls.filter(c => c.input?.operation === "handoff.deletion_approve").length, 1);

    // Submit inline password step-up form
    assert.equal(passwordRefs.length, 1);
    passwordRefs[0].current = {value: "secret-pass"};
    const stepUpForm = forms.get(ko.stepUpConfirm);
    assert.ok(stepUpForm);
    await stepUpForm.onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.equal(stepUpCalls, 1);
    assert.ok(page.includes(handoffsCopy.actions.stepUpVerified));
    // Must NOT have auto-fired silently!
    assert.equal(calls.filter(c => c.input?.operation === "handoff.deletion_approve").length, 1);
    assert.equal(buttons.get(handoffsCopy.actions.confirm).disabled, false);

    // Explicit second confirm click succeeds!
    click(handoffsCopy.actions.confirm);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.success.deletionApprove));
    const approveCalls = calls.filter(c => c.input?.operation === "handoff.deletion_approve");
    assert.equal(approveCalls.length, 2);
    assert.equal(approveCalls[1].input.confirmed, true);
    assert.equal(approveCalls[1].input.arguments.body.confirm, true);
    assert.equal(approveCalls[1].input.arguments.body.confirmPinned, "h-2");
    assert.match(approveCalls[1].input.key, /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/);
    await draw(null);
  `);
});

test("interactive edge guards: artifact digest mismatch withholds preview & refreshes metadata, stream read error reconciles metadata, and selection-generation fence blocks late action banners", () => {
  runInteractiveHandoffs(`
    const {HandoffsView} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient, sha256Hex} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy} = await import("./frontend/src/i18n/ko.ts");

    const r1Sha = await sha256Hex(new TextEncoder().encode("# r1 markdown"));
    const r2Html = "<html><body><h1>r2 replaced</h1></body></html>";
    const r2Sha = await sha256Hex(new TextEncoder().encode(r2Html));
    let downloadMode = "mismatch";
    let pinGate;
    const calls = [];
    const saved = [];

    const mkDoc = (id, title) => ({
      id,
      title,
      senderKind: "registered_project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      revision: 1,
      rowVersion: 1,
      reviewState: "awaiting_recipient",
      firstFetchedAt: null,
      pinned: false,
      archivedAt: null,
      deletedAt: null,
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: "2026-12-16T10:05:00Z",
      pendingDeletionRequest: false,
      hasReviewNote: false,
      currentArtifact: {id: "art-" + id, mimeType: "text/markdown", sizeBytes: 40, sha256: r1Sha, originalName: "spec.md", materialized: true},
    });

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      if (method === "Download") {
        if (downloadMode === "mismatch") {
          return new Response(r2Html, {status: 200, headers: {"Content-Type": "application/octet-stream", "Content-Disposition": 'attachment; filename="artifact"', "ETag": '"' + r2Sha + '"'}});
        }
        const broken = new ReadableStream({start(c) { c.error(new TypeError("stream cut")); }});
        return new Response(broken, {status: 200});
      }
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [mkDoc("h-a", "Handoff A"), mkDoc("h-b", "Handoff B")], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get":
          return Response.json({data: mkDoc(input.arguments.params.id, input.arguments.params.id === "h-a" ? "Handoff A" : "Handoff B")});
        case "handoff.artifact":
          return Response.json({data: {artifact: mkDoc(input.arguments.params.id, "X").currentArtifact}});
        case "handoff.review_note.get":
          return Response.json({data: null});
        case "handoff.events":
          return Response.json({data: []});
        case "handoff.pin":
          await new Promise(resolve => { pinGate = resolve; });
          return Response.json({data: {handoffId: input.arguments.params.id, reviewState: "awaiting_recipient", rowVersion: 2, pinned: true}});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsView, {
      clients,
      saveBlob: (bytes, filename) => saved.push({filename, text: new TextDecoder().decode(bytes)}),
    });

    let page = await draw(app);
    // Open Handoff A
    const btnA = [...buttons.entries()].find(([label]) => label.includes("Handoff A"));
    btnA[1].onClick();
    page = await draw(app);

    // 1. Artifact digest mismatch on loadBody -> withholds HTML preview, shows stale notice, refreshes metadata, NEVER retries Download!
    const getsBeforeMismatch = calls.filter(c => c.input?.operation === "handoff.get").length;
    click(handoffsCopy.detail.loadBody);
    page = await draw(app);
    assert.ok(!page.includes("r2 replaced"));
    assert.ok(page.includes(handoffsCopy.detail.artifactChangedNotice));
    assert.equal(calls.filter(c => c.method === "Download").length, 1);
    assert.ok(calls.filter(c => c.input?.operation === "handoff.get").length > getsBeforeMismatch);

    // 2. Artifact digest mismatch on downloadAttachment -> saves using safe fallback (NOT stale spec.md!) and refreshes metadata.
    click(handoffsCopy.detail.downloadAttachment);
    page = await draw(app);
    assert.equal(saved.length, 1);
    assert.equal(saved[0].filename, "handoff-h-a-artifact");
    assert.ok(page.includes(handoffsCopy.detail.downloadChangedNotice));

    // 3. Stream consumption failure after HTTP 200 headers -> shows transfer failure alert, reconciles metadata, NEVER claims read receipt updated.
    downloadMode = "streamError";
    const getsBeforeStreamErr = calls.filter(c => c.input?.operation === "handoff.get").length;
    click(handoffsCopy.detail.loadBody);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.transferFailedError));
    assert.ok(!page.includes(handoffsCopy.detail.bodyLoadedNotice));
    assert.ok(calls.filter(c => c.input?.operation === "handoff.get").length > getsBeforeStreamErr);

    // 4. Selection-generation fence: start pin on A, switch to B before A resolves -> A's banner does NOT show on B, B is NOT re-fetched for A, list refreshes!
    click(handoffsCopy.actions.pin);
    await draw(app);
    click(handoffsCopy.closeDetail);
    await draw(app);
    const btnB = [...buttons.entries()].find(([label]) => label.includes("Handoff B"));
    btnB[1].onClick();
    page = await draw(app);
    const getsB = calls.filter(c => c.input?.operation === "handoff.get" && c.input?.arguments?.params?.id === "h-b").length;
    const listsBeforeResolve = calls.filter(c => c.input?.operation === "handoff.list").length;
    pinGate();
    page = await draw(app);
    assert.ok(!page.includes(handoffsCopy.actions.success.pin));
    assert.equal(calls.filter(c => c.input?.operation === "handoff.get" && c.input?.arguments?.params?.id === "h-b").length, getsB);
    assert.ok(calls.filter(c => c.input?.operation === "handoff.list").length > listsBeforeResolve);
    await draw(null);
  `);
});

test("interactive T2-R2-01 & T2-R2-02: rowVersion change invalidates open destructive prompt & step-up, and fresh prompt removes general comment", () => {
  runInteractiveHandoffs(`
    const {HandoffsView} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, ko} = await import("./frontend/src/i18n/ko.ts");

    let phase = "row2_active";
    let stepUpVerified = false;
    let pinRowVersion = 5;
    const calls = [];

    const docForPhase = () => {
      if (phase === "row2_active") {
        return {
          id: "h-note",
          title: "Note Target",
          senderKind: "registered_project",
          senderProjectId: "p-a",
          senderProjectSlug: "alpha",
          recipientProjectId: "p-b",
          recipientProjectSlug: "beta",
          revision: 1,
          rowVersion: 2,
          reviewState: "changes_requested",
          firstFetchedAt: null,
          pinned: false,
          archivedAt: null,
          deletedAt: null,
          createdAt: "2026-12-16T10:00:00Z",
          updatedAt: "2026-12-16T10:02:00Z",
          pendingDeletionRequest: false,
          hasReviewNote: true,
          comment: {
            handoffId: "h-note",
            authorKind: "project",
            authorProjectId: "p-b",
            targetRevision: 1,
            purpose: "change_request",
            active: true,
            createdAt: "2026-12-16T10:02:00Z",
            updatedAt: "2026-12-16T10:02:00Z",
          },
          currentArtifact: null,
        };
      }
      if (phase === "row4_general") {
        return {
          id: "h-note",
          title: "Note Target",
          senderKind: "registered_project",
          senderProjectId: "p-a",
          senderProjectSlug: "alpha",
          recipientProjectId: "p-b",
          recipientProjectSlug: "beta",
          revision: 1,
          rowVersion: 4,
          reviewState: "awaiting_recipient",
          firstFetchedAt: null,
          pinned: false,
          archivedAt: null,
          deletedAt: null,
          createdAt: "2026-12-16T10:00:00Z",
          updatedAt: "2026-12-16T10:04:00Z",
          pendingDeletionRequest: false,
          hasReviewNote: false,
          comment: {
            handoffId: "h-note",
            authorKind: "project",
            authorProjectId: "p-b",
            targetRevision: 1,
            purpose: "general",
            active: true,
            createdAt: "2026-12-16T10:04:00Z",
            updatedAt: "2026-12-16T10:04:00Z",
          },
          currentArtifact: null,
        };
      }
      return {
        id: "h-note",
        title: "Note Target",
        senderKind: "registered_project",
        senderProjectId: "p-a",
        senderProjectSlug: "alpha",
        recipientProjectId: "p-b",
        recipientProjectSlug: "beta",
        revision: 1,
        rowVersion: 5,
        reviewState: "awaiting_recipient",
        firstFetchedAt: null,
        pinned: false,
        archivedAt: null,
        deletedAt: null,
        createdAt: "2026-12-16T10:00:00Z",
        updatedAt: "2026-12-16T10:05:00Z",
        pendingDeletionRequest: false,
        hasReviewNote: false,
        comment: null,
        currentArtifact: null,
      };
    };

    const pinnedDoc = () => ({
      id: "h-pin",
      title: "Pinned Terminal",
      senderKind: "registered_project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      revision: 1,
      rowVersion: pinRowVersion,
      reviewState: "accepted",
      firstFetchedAt: null,
      pinned: true,
      archivedAt: null,
      deletedAt: null,
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: "2026-12-16T10:05:00Z",
      pendingDeletionRequest: true,
      hasReviewNote: false,
      comment: null,
      currentArtifact: null,
    });

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [docForPhase(), pinnedDoc()], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get":
          return Response.json({data: input.arguments.params.id === "h-pin" ? pinnedDoc() : docForPhase()});
        case "handoff.artifact":
          return Response.json({data: {artifact: null}});
        case "handoff.review_note.get":
          if (input.arguments.params.id === "h-note" && phase === "row2_active") {
            return Response.json({data: {id: "rn-a", handoffId: "h-note", targetRevision: 1, body: "Active note A", updatedAt: "2026-12-16T10:02:00Z"}});
          }
          return Response.json({data: null});
        case "handoff.events":
          return Response.json({data: []});
        case "handoff.review_note.remove":
          if (!stepUpVerified) return Response.json({code: "denied", class: "denied"}, {status: 403});
          assert.equal(input.arguments.body.expectedRowVersion, 4);
          assert.equal(input.arguments.body.confirm, true);
          phase = "row5_removed";
          return Response.json({data: {handoffId: "h-note", reviewState: "awaiting_recipient", rowVersion: 5}});
        case "handoff.deletion_approve":
          return Response.json({code: "denied", class: "denied"}, {status: 403});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
      async stepUp(password) {
        assert.equal(password, "pw-ok");
        stepUpVerified = true;
      },
    };

    const app = react.createElement(HandoffsView, {clients});
    let page = await draw(app);

    // 1. Open h-note at row 2 with active note A and open removal confirmation prompt.
    const noteBtn = [...buttons.entries()].find(([label]) => label.includes("Note Target"));
    noteBtn[1].onClick();
    page = await draw(app);
    assert.ok(page.includes("Active note A"));
    assert.equal(buttons.get(handoffsCopy.actions.accept).disabled, true);
    click(handoffsCopy.actions.removeReviewNote);
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.actions.confirm), true);
    const staleConfirmOnClick = buttons.get(handoffsCopy.actions.confirm).onClick;

    // 2. Replacement occurs on server: row 2 -> row 4 (active note A withdrawn, general comment B set).
    //    Refresh detail -> old confirmation prompt MUST be invalidated/closed and stale handler MUST NOT dispatch!
    phase = "row4_general";
    click(handoffsCopy.refreshLatest);
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.actions.confirm), false);
    staleConfirmOnClick();
    await draw(app);
    assert.equal(calls.filter(c => c.input?.operation === "handoff.review_note.remove").length, 0);

    // 3. On row 4 general comment B: accept is ENABLED, comment metadata is shown (NOT noReviewNote), removal trigger IS offered.
    assert.equal(buttons.get(handoffsCopy.actions.accept).disabled, false);
    assert.ok(!page.includes(handoffsCopy.detail.noReviewNote));
    assert.ok(page.includes(handoffsCopy.commentPurposes.general));
    assert.equal(buttons.has(handoffsCopy.actions.removeReviewNote), true);

    // 4. Fresh prompt on row 4 -> 403 step-up -> password -> explicit second confirm dispatches row 4 removal.
    click(handoffsCopy.actions.removeReviewNote);
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.actions.confirm), true);
    click(handoffsCopy.actions.confirm);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.stepUpPrompt));
    passwordRefs[0].current = {value: "pw-ok"};
    await forms.get(ko.stepUpConfirm).onSubmit({preventDefault() {}});
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.stepUpVerified));
    click(handoffsCopy.actions.confirm);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.success.removeReviewNote));
    const removeCalls = calls.filter(c => c.input?.operation === "handoff.review_note.remove");
    assert.equal(removeCalls.length, 2);
    assert.equal(removeCalls[0].input.arguments.body.expectedRowVersion, 4);
    assert.equal(removeCalls[1].input.arguments.body.expectedRowVersion, 4);

    // 5. Pinned checkbox consent + step-up state are cleared when rowVersion changes during confirmation.
    click(handoffsCopy.closeDetail);
    await draw(app);
    const pinBtn = [...buttons.entries()].find(([label]) => label.includes("Pinned Terminal"));
    pinBtn[1].onClick();
    page = await draw(app);
    click(handoffsCopy.actions.deletionApprove);
    page = await draw(app);
    checkboxes.get(handoffsCopy.actions.confirmPinnedCheckbox).onChange({target: {checked: true}});
    page = await draw(app);
    click(handoffsCopy.actions.confirm);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.stepUpPrompt));
    pinRowVersion = 6;
    click(handoffsCopy.refreshLatest);
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.actions.confirm), false);
    assert.ok(!page.includes(handoffsCopy.actions.stepUpPrompt));
    // Re-opening fresh prompt on row 6 starts with confirmPinned unchecked (confirm disabled).
    click(handoffsCopy.actions.deletionApprove);
    page = await draw(app);
    assert.equal(buttons.get(handoffsCopy.actions.confirm).disabled, true);
    await draw(null);
  `);
});

test("interactive T2-R2-03: revision between handoff.get (r1) and handoff.artifact (r2) withholds preview until coherent refresh and explicit click", () => {
  runInteractiveHandoffs(`
    const {HandoffsView} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient, sha256Hex} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy} = await import("./frontend/src/i18n/ko.ts");

    const r1Body = "# Revision One";
    const r2Body = "# Revision Two Body";
    const r1Sha = await sha256Hex(new TextEncoder().encode(r1Body));
    const r2Sha = await sha256Hex(new TextEncoder().encode(r2Body));
    const artR1 = {id: "art-r1", mimeType: "text/markdown", sizeBytes: r1Body.length, sha256: r1Sha, originalName: "r1.md", materialized: true};
    const artR2 = {id: "art-r2", mimeType: "text/markdown", sizeBytes: r2Body.length, sha256: r2Sha, originalName: "r2.md", materialized: true};

    let coherent = false;
    const calls = [];
    const doc = (rev, rv, art) => ({
      id: "h-rev",
      title: "Revised Handoff",
      senderKind: "registered_project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      revision: rev,
      rowVersion: rv,
      reviewState: "awaiting_recipient",
      firstFetchedAt: null,
      pinned: false,
      archivedAt: null,
      deletedAt: null,
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: "2026-12-16T10:05:00Z",
      pendingDeletionRequest: false,
      hasReviewNote: false,
      comment: null,
      currentArtifact: art,
    });

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      if (method === "Download") {
        return new Response(r2Body, {
          status: 200,
          headers: {
            "Content-Type": "application/octet-stream",
            "Content-Disposition": 'attachment; filename="r2.md"',
            "ETag": '"' + r2Sha + '"',
          },
        });
      }
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [doc(1, 1, artR1)], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get":
          return Response.json({data: coherent ? doc(2, 2, artR2) : doc(1, 1, artR1)});
        case "handoff.artifact":
          return Response.json({data: {artifact: artR2}});
        case "handoff.review_note.get":
          return Response.json({data: null});
        case "handoff.events":
          return Response.json({data: []});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsView, {clients});
    let page = await draw(app);

    // 1. Open h-rev while handoff.get returns r1 (artR1) and handoff.artifact returns r2 (artR2).
    const btn = [...buttons.entries()].find(([label]) => label.includes("Revised Handoff"));
    btn[1].onClick();
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.staleNotice));
    assert.ok(page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.ok(page.includes("r1.md"));
    assert.ok(!page.includes("r2.md"));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), false);
    assert.equal(buttons.get(handoffsCopy.detail.downloadAttachment).disabled, true);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 2. Refresh returns coherent r2 metadata -> mismatch clears, still zero Downloads until explicit click!
    coherent = true;
    click(handoffsCopy.refreshLatest);
    page = await draw(app);
    assert.ok(!page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.ok(page.includes("r2.md"));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), true);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 3. Explicit click loads coherent r2 body under revision 2.
    click(handoffsCopy.detail.loadBody);
    page = await draw(app);
    assert.equal(calls.filter(c => c.method === "Download").length, 1);
    assert.ok(page.includes("Revision Two Body"));
    await draw(null);
  `);
});

test("interactive T2-R3-01: reopening a mismatched Handoff keeps mismatch warning active and Load/Download blocked across pending and 503 handoff.get until coherent refresh", () => {
  runInteractiveHandoffs(`
    const {HandoffsView} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient, sha256Hex} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy} = await import("./frontend/src/i18n/ko.ts");

    const r1Body = "# Revision One";
    const r2Body = "# Revision Two Coherent";
    const r1Sha = await sha256Hex(new TextEncoder().encode(r1Body));
    const r2Sha = await sha256Hex(new TextEncoder().encode(r2Body));
    const artA = {id: "art-a", mimeType: "text/markdown", sizeBytes: r1Body.length, sha256: r1Sha, originalName: "a.md", materialized: true};
    const artB = {id: "art-b", mimeType: "text/markdown", sizeBytes: r2Body.length, sha256: r2Sha, originalName: "b.md", materialized: true};

    let getPhase = "mismatch";
    const heldGet = Promise.withResolvers();
    const calls = [];
    const doc = (rev, rv, art) => ({
      id: "h-reopen",
      title: "Reopen Mismatch",
      senderKind: "registered_project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      revision: rev,
      rowVersion: rv,
      reviewState: "awaiting_recipient",
      firstFetchedAt: null,
      pinned: false,
      archivedAt: null,
      deletedAt: null,
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: "2026-12-16T10:05:00Z",
      pendingDeletionRequest: false,
      hasReviewNote: false,
      comment: null,
      currentArtifact: art,
    });

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      if (method === "Download") {
        return new Response(r2Body, {
          status: 200,
          headers: {
            "Content-Type": "application/octet-stream",
            "Content-Disposition": 'attachment; filename="b.md"',
            "ETag": '"' + r2Sha + '"',
          },
        });
      }
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [doc(1, 1, artA)], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get":
          if (getPhase === "mismatch") return Response.json({data: doc(1, 1, artA)});
          if (getPhase === "pending") return heldGet.promise;
          if (getPhase === "fail503") return Response.json({code: "unavailable", class: "unavailable"}, {status: 503});
          return Response.json({data: doc(2, 2, artB)});
        case "handoff.artifact":
          return Response.json({data: {artifact: artB}});
        case "handoff.review_note.get":
          return Response.json({data: null});
        case "handoff.events":
          return Response.json({data: []});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsView, {clients});
    let page = await draw(app);

    // 1. Open row -> r1/A vs B mismatch disables content controls.
    const openRow = () => {
      const btn = [...buttons.entries()].find(([label]) => label.includes("Reopen Mismatch"));
      assert.ok(btn);
      btn[1].onClick();
    };
    openRow();
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), false);
    assert.equal(buttons.get(handoffsCopy.detail.downloadAttachment).disabled, true);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 2. Close detail and reopen while next handoff.get is pending -> mismatch warning MUST stay active, Load absent, Download disabled & blocked.
    click(handoffsCopy.closeDetail);
    await draw(app);
    getPhase = "pending";
    openRow();
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), false);
    const pendingDownload = buttons.get(handoffsCopy.detail.downloadAttachment);
    assert.equal(pendingDownload.disabled, true);
    pendingDownload.onClick();
    await draw(app);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 3. Pending handoff.get fails with 503 -> mismatch warning MUST remain active, Load absent, Download disabled & blocked, 0 Downloads.
    heldGet.resolve(Response.json({code: "unavailable", class: "unavailable"}, {status: 503}));
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), false);
    const failedDownload = buttons.get(handoffsCopy.detail.downloadAttachment);
    assert.equal(failedDownload.disabled, true);
    failedDownload.onClick();
    await draw(app);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 4. Close and reopen separately into immediate 503 -> still mismatch active, 0 Downloads.
    click(handoffsCopy.closeDetail);
    await draw(app);
    getPhase = "fail503";
    openRow();
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), false);
    assert.equal(buttons.get(handoffsCopy.detail.downloadAttachment).disabled, true);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 5. Coherent refresh resolves mismatch -> controls enabled, still 0 Downloads until explicit click.
    getPhase = "coherent";
    click(handoffsCopy.refreshLatest);
    page = await draw(app);
    assert.ok(!page.includes(handoffsCopy.detail.artifactMismatchNotice));
    assert.equal(buttons.has(handoffsCopy.detail.loadBody), true);
    assert.equal(buttons.get(handoffsCopy.detail.loadBody).disabled, false);
    assert.equal(buttons.get(handoffsCopy.detail.downloadAttachment).disabled, false);
    assert.equal(calls.filter(c => c.method === "Download").length, 0);

    // 6. Explicit click fetches coherent r2 body once.
    click(handoffsCopy.detail.loadBody);
    page = await draw(app);
    assert.equal(calls.filter(c => c.method === "Download").length, 1);
    assert.ok(page.includes("Revision Two Coherent"));
    await draw(null);
  `);
});

test("interactive T2-R3-03: Watch-only rowVersion bump v2 -> v4 invalidates open destructive prompt and step-up state without manual refresh", () => {
  runInteractiveHandoffs(`
    const {HandoffsView} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy} = await import("./frontend/src/i18n/ko.ts");

    const encoder = new TextEncoder();
    let watchController;
    const watchStream = new ReadableStream({
      start(controller) {
        watchController = controller;
      },
    });
    const pushWatch = frame => watchController.enqueue(encoder.encode(JSON.stringify(frame) + "\\n"));

    const calls = [];
    const makeDoc = (rv, activeNote) => ({
      id: "h-watch-ver",
      title: "Watch Version Target",
      senderKind: "registered_project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      revision: 1,
      rowVersion: rv,
      reviewState: activeNote ? "changes_requested" : "awaiting_recipient",
      firstFetchedAt: null,
      pinned: false,
      archivedAt: null,
      deletedAt: null,
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: rv >= 4 ? "2026-12-16T10:12:00Z" : "2026-12-16T10:05:00Z",
      pendingDeletionRequest: false,
      hasReviewNote: activeNote,
      comment: {
        handoffId: "h-watch-ver",
        authorKind: "project",
        authorProjectId: "p-b",
        targetRevision: 1,
        purpose: activeNote ? "request_changes" : "general",
        active: activeNote,
        createdAt: "2026-12-16T10:05:00Z",
        updatedAt: rv >= 4 ? "2026-12-16T10:12:00Z" : "2026-12-16T10:05:00Z",
      },
      currentArtifact: {id: "art-1", mimeType: "text/markdown", sizeBytes: 12, sha256: "a".repeat(64), originalName: "a.md", materialized: true},
    });

    let listVersion = 2;
    let listHasNote = true;
    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") return new Response(watchStream, {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [makeDoc(listVersion, listHasNote)], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get":
          return Response.json({data: makeDoc(2, true)});
        case "handoff.artifact":
          return Response.json({data: {artifact: makeDoc(2, true).currentArtifact}});
        case "handoff.review_note.get":
          return Response.json({data: {id: "rn-2", handoffId: "h-watch-ver", authorKind: "project", authorProjectId: "p-b", targetRevision: 1, body: "Active v2 note", createdAt: "2026-12-16T10:05:00Z", updatedAt: "2026-12-16T10:05:00Z"}});
        case "handoff.events":
          return Response.json({data: []});
        case "handoff.review_note.remove":
          return Response.json({code: "denied", class: "denied"}, {status: 403});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
      async stepUp() {},
    };

    const app = react.createElement(HandoffsView, {clients});
    let page = await draw(app);
    pushWatch({type: "ready", subscription: "sub-ver"});
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-v2",
      observed_at: "2026-12-16T10:05:00Z",
      data: {epoch: "ep-1", marker: "mk-v2", domains: {handoffs: "h-v2", memos: "m-1", channels: "c-1"}},
    });
    page = await draw(app);

    // 1. Open v2 handoff, open removal confirmation prompt, and capture the stale Confirm handler.
    const rowBtn = [...buttons.entries()].find(([label]) => label.includes("Watch Version Target"));
    assert.ok(rowBtn);
    rowBtn[1].onClick();
    page = await draw(app);
    click(handoffsCopy.actions.removeReviewNote);
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.actions.confirm), true);
    const staleConfirmOnClick = buttons.get(handoffsCopy.actions.confirm).onClick;

    // 2. Deliver Watch-only domains.handoffs bump to v4 (no Refresh clicked!) -> stale notice shown, open prompt MUST close immediately, stale handler MUST NOT dispatch!
    listVersion = 4;
    listHasNote = false;
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-v4",
      observed_at: "2026-12-16T10:12:00Z",
      data: {epoch: "ep-1", marker: "mk-v4", domains: {handoffs: "h-v4", memos: "m-1", channels: "c-1"}},
    });
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.detail.staleNotice));
    assert.equal(buttons.has(handoffsCopy.actions.confirm), false);
    staleConfirmOnClick();
    await draw(app);
    assert.equal(calls.filter(c => c.input?.operation === "handoff.review_note.remove").length, 0);
    watchController.close();
    await draw(null);
  `);
});

test("E28-FB-002: rejected step-up after mid-flight Watch rowVersion invalidation does not publish stale password-retry feedback", () => {
  runInteractiveHandoffs(`
    const {HandoffsView} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, ko} = await import("./frontend/src/i18n/ko.ts");
    const {AuthFailure} = await import("./frontend/src/auth-client.ts");
    const makeDoc = (rowVersion) => ({
      id: "h-fb002",
      title: "Step-Up Invalidation Target",
      reviewState: "accepted",
      rowVersion,
      revision: 1,
      pinned: false,
      senderKind: "project",
      senderProjectId: "p-a",
      senderProjectSlug: "alpha",
      recipientProjectId: "p-b",
      recipientProjectSlug: "beta",
      pendingDeletionRequest: true,
      hasReviewNote: false,
      currentArtifact: {id: "art-1", mimeType: "text/markdown", sizeBytes: 12, sha256: "a".repeat(64), originalName: "a.md", materialized: true},
      createdAt: "2026-12-16T10:00:00Z",
      updatedAt: "2026-12-16T10:05:00Z",
    });

    let watchController;
    const watchStream = new ReadableStream({
      start(controller) { watchController = controller; },
    });
    const encoder = new TextEncoder();
    const pushWatch = (frame) => watchController.enqueue(encoder.encode(JSON.stringify(frame) + "\\n"));

    let listVersion = 2;
    let rejectStepUp;
    const cockpit = async (method, input) => {
      if (method === "Watch") return new Response(watchStream, {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [makeDoc(listVersion)], nextCursor: null}, page: {next_cursor: null}});
        case "handoff.get":
          return Response.json({data: makeDoc(2)});
        case "handoff.artifact":
          return Response.json({data: {artifact: makeDoc(2).currentArtifact}});
        case "handoff.review_note.get":
          return Response.json({data: null});
        case "handoff.events":
          return Response.json({data: []});
        case "handoff.deletion_approve":
          return Response.json({code: "denied", class: "denied"}, {status: 403});
        default:
          throw Error("unexpected op " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
      stepUp() {
        return new Promise((_resolve, reject) => { rejectStepUp = reject; });
      },
    };

    const app = react.createElement(HandoffsView, {clients});
    let page = await draw(app);
    pushWatch({type: "ready", subscription: "sub-fb002"});
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-v2",
      data: {epoch: "ep-1", marker: "mk-v2", domains: {handoffs: "h-v2", memos: "m-1", channels: "c-1"}},
    });
    page = await draw(app);

    // 1. Select handoff, open deletion_approve prompt, submit once to trigger 403 step-up prompt.
    const rowBtn = [...buttons.entries()].find(([label]) => label.includes("Step-Up Invalidation Target"));
    assert.ok(rowBtn);
    rowBtn[1].onClick();
    page = await draw(app);
    click(handoffsCopy.actions.deletionApprove);
    page = await draw(app);
    click(handoffsCopy.actions.confirm);
    page = await draw(app);
    assert.ok(page.includes(handoffsCopy.actions.stepUpPrompt));

    // 2. Submit password into the step-up form while in-flight.
    assert.equal(passwordRefs.length, 1);
    passwordRefs[0].current = {value: "wrong-password"};
    const stepUpForm = forms.get(ko.stepUpConfirm);
    assert.ok(stepUpForm);
    const pendingSubmit = stepUpForm.onSubmit({preventDefault() {}});
    await draw(app);
    assert.ok(typeof rejectStepUp === "function");

    // 3. Mid-flight Watch invalidates rowVersion 2 -> 5 before step-up rejects.
    listVersion = 5;
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-v5",
      data: {epoch: "ep-1", marker: "mk-v5", domains: {handoffs: "h-v5", memos: "m-1", channels: "c-1"}},
    });
    page = await draw(app);
    assert.equal(buttons.has(handoffsCopy.actions.confirm), false);

    // 4. Reject step-up with bad password -> MUST NOT publish stale password-retry feedback!
    rejectStepUp(new AuthFailure("credentials"));
    await pendingSubmit;
    page = await draw(app);
    assert.equal(page.includes(ko.badPassword), false);
    assert.equal(page.includes(handoffsCopy.actions.stepUpPrompt), false);
    watchController.close();
    await draw(null);
  `);
});

test("E29-FB-002a: Handoff detail localizes known English status and actor tokens into Korean while escaping unknown tokens", () => {
  const handoff = parseHandoff({
    id: "01950000-0000-7000-8000-000000000099",
    title: "Localized Metadata Handoff",
    senderKind: "user",
    recipientProjectId: "p-beta",
    recipientProjectSlug: "beta",
    reviewState: "awaiting_recipient",
    revision: 1,
    rowVersion: 1,
    nextActors: {reviewNextActor: "user", administrativeNextActor: "custom_actor"},
    read: {status: "read", readAt: "2026-12-16T10:01:00Z"},
    processing: {status: "not_started"},
    createdAt: "2026-12-16T10:00:00Z",
    updatedAt: "2026-12-16T10:00:00Z",
  });
  const html = renderObservation({
    state: liveState({
      detail: liveDetail({
        id: handoff.id,
        handoff,
        artifact: null,
        reviewNote: null,
        reviewNoteStatus: "ready",
        events: [
          {id: "ev-user", eventType: "HANDOFF_READ", actorKind: "user", actorId: "master", rowVersion: 1, createdAt: "2026-12-16T10:01:00Z"},
        ],
        eventsLoaded: true,
      }),
    }),
  });
  expect(html).toContain(copy.readStates.read!);
  expect(html).toContain(copy.processingStates.not_started!);
  expect(html).toContain(copy.actorKinds.user!);
  expect(html).toContain("custom_actor");
  expect(html).not.toContain(">read<");
  expect(html).not.toContain(">not_started<");
  expect(html).not.toContain(">user<");
});

test("E29-FB-002e: HandoffsMemosArea automatically recovers Sorage health from unavailable to live after daemon restart without manual refresh", () => {
  runInteractiveHandoffs(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy} = await import("./frontend/src/i18n/ko.ts");

    let sorageHealth = "unavailable";
    let watchStarts = 0;
    let listCalls = 0;
    let watchCtrl;

    const cockpit = async (method, input) => {
      if (method === "Watch") {
        watchStarts++;
        const stream = new ReadableStream({
          start(controller) {
            watchCtrl = controller;
            controller.enqueue(new TextEncoder().encode(JSON.stringify({
              type: "ready",
              tool: "sorage",
              source: "sorage.changes",
              cursor: "c1",
              data: {epoch: "ep-rec", marker: "mk-rec", domains: {handoffs: "h-rec", memos: "m-rec", channels: "c-rec"}},
            }) + "\\n"));
          },
        });
        return new Response(stream, {headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (input?.operation === "project.list") return Response.json({data: []});
      if (input?.operation === "handoff.list") {
        listCalls++;
        return Response.json({
          data: {
            handoffs: [{
              id: "01950000-0000-7000-8000-000000000777",
              title: "Recovered After Restart",
              senderKind: "project",
              senderProjectId: "p-a",
              senderProjectSlug: "alpha",
              recipientProjectId: "p-b",
              recipientProjectSlug: "beta",
              reviewState: "awaiting_recipient",
              revision: 1,
              rowVersion: 1,
              pinned: false,
              pendingDeletionRequest: false,
              hasReviewNote: false,
              createdAt: "2026-12-16T10:00:00Z",
              updatedAt: "2026-12-16T10:00:00Z",
            }],
            nextCursor: null,
          },
          page: {next_cursor: null},
        });
      }
      return Response.json({data: []});
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: sorageHealth}]}; }},
      handoffs: createHandoffsClient(queue, cockpit),
      cockpitQueue: queue,
    };

    const app = react.createElement(HandoffsMemosArea, {clients});
    let page = await draw(app);
    assert.ok(page.includes(handoffsCopy.state.unavailable));
    assert.equal(watchStarts, 0);

    // Simulate Sorage daemon restart without clicking any manual refresh button.
    sorageHealth = "compatible";
    await new Promise(resolve => setTimeout(resolve, 2200));
    await draw(app);
    await draw(app);
    page = await draw(app);

    assert.ok(watchStarts >= 1, "Watch should auto-start after Sorage recovers");
    assert.ok(listCalls >= 1, "handoff.list should auto-load after recovery");
    assert.ok(page.includes("Recovered After Restart"), "Recovered handoff should render without manual refresh");

    watchCtrl?.close();
    await draw(null);
  `);
});

test("source guard: zero unsafe HTML sinks, zero browser storage, zero direct fetch, and zero excluded Sorage routes in handoffs-*.ts(x)", () => {
  const dir = import.meta.dir;
  const files = readdirSync(dir).filter(name => /^handoffs-.*\.(?:ts|tsx)$/.test(name) && !name.includes(".test."));
  expect(files.sort()).toEqual(["handoffs-client.ts", "handoffs-model.ts", "handoffs-view.tsx", "handoffs-watch.ts"]);

  const banned = [
    /\bdangerouslySetInnerHTML\b/,
    /\binnerHTML\b/,
    /<\s*iframe\b/i,
    /\bsrcdoc\b/i,
    /\blocalStorage\b/,
    /\bsessionStorage\b/,
    /\bindexedDB\b/,
    /\bfetch\s*\(/,
    /handoff\.upload/,
    /handoff\.import_path/,
    /handoff\.revise/,
    /handoff\.artifact\.reveal/,
    /diagnostics\.get/,
  ];

  for (const file of files) {
    const src = readFileSync(join(dir, file), "utf8");
    for (const pattern of banned) {
      expect(pattern.test(src), `${file} matched banned pattern ${pattern}`).toBe(false);
    }
  }
});
