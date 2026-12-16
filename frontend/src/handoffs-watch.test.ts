import {expect, test} from "bun:test";
import type {CockpitInvokeQueue, InvokeClass} from "./cockpit-invoke-queue";
import {createHandoffsClient} from "./handoffs-client";
import {defaultHandoffFilters, parseHandoff} from "./handoffs-model";
import {handoffRowIsNewer, handoffsBusyDelays, handoffsWaitingDelays, HandoffsWatch, sorageBindingLost, type HandoffsState} from "./handoffs-watch";
import type {CockpitFocus, CockpitRequest} from "./platform/library-transport";
import type {ToolHealthState} from "./tool-health";
import {fakeTimers} from "../browser/resources-fixture";

const encoder = new TextEncoder();
const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise(resolve => setTimeout(resolve, 0));
};

const handoffDoc = (id: string, overrides: Record<string, unknown> = {}) => ({
  id,
  title: `Title ${id}`,
  senderKind: "registered_project",
  senderProjectId: "p-alpha",
  senderProjectSlug: "alpha",
  recipientProjectId: "p-beta",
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
  currentArtifact: {
    id: `art-${id}`,
    mimeType: "text/markdown",
    sizeBytes: 32,
    sha256: "b".repeat(64),
    originalName: `${id}.md`,
    materialized: true,
  },
  ...overrides,
});

type Stream = {input: Record<string, unknown>; signal: AbortSignal; controller?: ReadableStreamDefaultController<Uint8Array>; closed: boolean};
type RecordedInvoke = {cls: InvokeClass; operation: string; args?: Record<string, unknown>};

function watchHarness(answer?: (invoke: RecordedInvoke) => Response | Promise<Response> | undefined) {
  const timers = fakeTimers();
  const streams: Stream[] = [];
  const statuses: number[] = [];
  const focusSent: [string, CockpitFocus][] = [];
  const invokes: RecordedInvoke[] = [];
  const downloads: unknown[] = [];
  let watches = 0, released = 0, healthChecks = 0, focus: CockpitFocus = "focused", generation = 0;

  const fallback = (invoke: RecordedInvoke): Response => {
    switch (invoke.operation) {
      case "project.list":
        return Response.json({data: [{project: {id: "p-alpha", slug: "alpha", displayName: "Alpha"}, bindingCount: 1, unbound: false}]});
      case "handoff.list":
        return Response.json({data: {handoffs: [handoffDoc("h-1")], nextCursor: "cur-2"}, page: {next_cursor: "cur-2"}});
      case "handoff.get":
        return Response.json({data: handoffDoc((invoke.args?.params as {id: string}).id)});
      case "handoff.artifact":
        return Response.json({data: {artifact: handoffDoc("h-1").currentArtifact}});
      case "handoff.review_note.get":
        return Response.json({data: null});
      case "handoff.events":
        return Response.json({data: [{id: "ev-1", eventType: "HANDOFF_CREATED", actorKind: "project", actorId: "p-alpha", rowVersion: 1, createdAt: "2026-12-16T10:00:00Z"}]});
      default:
        throw Error(`unexpected invoke ${invoke.operation}`);
    }
  };

  const queue: CockpitInvokeQueue = {
    async invoke(cls, input, signal) {
      signal.throwIfAborted();
      const raw = input as {operation: string; arguments?: Record<string, unknown>};
      const record: RecordedInvoke = {cls, operation: raw.operation, ...(raw.arguments ? {args: raw.arguments} : {})};
      invokes.push(record);
      const reply = await (answer?.(record) ?? fallback(record));
      signal.throwIfAborted();
      return reply;
    },
    watchOpened() {
      watches++;
      return () => { released++; };
    },
    stats: () => ({inFlight: 0, maxInFlight: 0, queued: 0, budgetRetries: 0}),
  };

  const request: CockpitRequest = (async (operation: string, input: Record<string, unknown>, signal: AbortSignal) => {
    if (operation === "Download") {
      downloads.push(input);
      return new Response("unexpected", {status: 500});
    }
    if (operation === "Focus") {
      focusSent.push([input.subscription as string, input.focus as CockpitFocus]);
      return new Response(null, {status: 204});
    }
    const stream: Stream = {input, signal, closed: false};
    streams.push(stream);
    const status = statuses.shift() ?? 200;
    if (status !== 200) return Response.json({code: "err"}, {status});
    const body = new ReadableStream<Uint8Array>({start(controller) { stream.controller = controller; }});
    signal.addEventListener("abort", () => { stream.closed = true; });
    return new Response(body, {headers: {"Content-Type": "application/x-ndjson"}});
  }) as unknown as CockpitRequest;

  const states: HandoffsState[] = [];
  const watch = new HandoffsWatch({
    client: createHandoffsClient(queue, request),
    queue,
    timers,
    focus: () => focus,
    checkHealth: () => { healthChecks++; },
    update: state => states.push(state),
  });

  const h = {
    timers, streams, statuses, focusSent, invokes, downloads, states, watch,
    get state() { return watch.snapshot; },
    get watches() { return watches; },
    get released() { return released; },
    get healthChecks() { return healthChecks; },
    get stream() { return streams.at(-1)!; },
    setFocus(value: CockpitFocus) { focus = value; },
    async health(value: ToolHealthState) {
      watch.setHealth(value, ++generation);
      await settle();
    },
    async push(...frames: Record<string, unknown>[]) {
      for (const frame of frames) {
        h.stream.controller!.enqueue(encoder.encode(JSON.stringify(frame) + "\n"));
        await settle();
      }
    },
    async end() {
      h.stream.closed = true;
      h.stream.controller!.close();
      await settle();
    },
    async advance(ms: number) {
      await timers.advance(ms);
      await settle();
    },
  };
  return h;
}

test("opens one Sorage Watch per tab, forwards Focus transitions, updates default list from snapshots, and never polls content/diagnostics", async () => {
  const h = watchHarness();
  await h.health("usable");
  expect(h.watches).toBe(1);
  expect(h.streams).toHaveLength(1);
  expect(h.streams[0]!.input).toEqual({tool: "sorage", focus: "focused"});

  await h.push({type: "ready", subscription: "sub-1"});
  // Initial focus already sent on Watch open; no duplicate Focus call.
  expect(h.focusSent).toEqual([]);

  h.watch.visibility(false);
  await settle();
  expect(h.focusSent).toEqual([["sub-1", "hidden"]]);

  h.setFocus("visible");
  h.watch.visibility(true);
  await settle();
  expect(h.focusSent).toEqual([["sub-1", "hidden"], ["sub-1", "visible"]]);

  h.setFocus("focused");
  h.watch.focusChanged();
  await settle();
  expect(h.focusSent).toEqual([["sub-1", "hidden"], ["sub-1", "visible"], ["sub-1", "focused"]]);

  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.handoffs",
    cursor: "snap-1",
    data: {handoffs: [handoffDoc("h-1"), handoffDoc("h-2")], nextCursor: null},
  });
  expect(h.state.connection).toBe("live");
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1", "h-2"]);
  expect(h.state.list.nextCursor).toBeNull();

  // Selecting a Handoff fetches ONLY metadata reads, never handoff.content or diagnostics.get.
  h.watch.select("h-1");
  await settle();
  expect(h.downloads).toHaveLength(0);
  const ops = h.invokes.map(i => i.operation);
  expect(ops).toContain("handoff.get");
  expect(ops).toContain("handoff.artifact");
  expect(ops).toContain("handoff.review_note.get");
  expect(ops).toContain("handoff.events");
  expect(ops).not.toContain("handoff.content");
  expect(ops).not.toContain("diagnostics.get");

  // A newer Watch snapshot with bumped rowVersion marks selected detail stale without auto-fetching content.
  await h.push({
    type: "event",
    tool: "sorage",
    source: "sorage.handoffs",
    cursor: "snap-2",
    data: {handoffs: [handoffDoc("h-1", {rowVersion: 2}), handoffDoc("h-2")], nextCursor: null},
  });
  expect(h.state.detail?.stale).toBe(true);
  expect(h.downloads).toHaveLength(0);

  h.watch.dispose();
  expect(h.released).toBe(1);
});

test("Watch snapshots do not clobber filtered or paginated lists and do not loop refetches", async () => {
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.sender === "alpha") {
        return Response.json({data: {handoffs: [handoffDoc("h-alpha-1")], nextCursor: null}, page: {next_cursor: null}});
      }
      if (q?.cursor === "cur-2") {
        return Response.json({data: {handoffs: [handoffDoc("h-page-2")], nextCursor: null}, page: {next_cursor: null}});
      }
    }
    return undefined;
  });

  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-2"}, {
    type: "snapshot", tool: "sorage", source: "sorage.handoffs", cursor: "c-1",
    data: {handoffs: [handoffDoc("h-1")], nextCursor: "cur-2"},
  });

  // Paginate to page 2
  await h.watch.more();
  await settle();
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1", "h-page-2"]);
  const invokesBefore = h.invokes.length;

  // Live Watch update must NOT clobber paginated rows or trigger hidden refetch!
  await h.push({
    type: "event", tool: "sorage", source: "sorage.handoffs", cursor: "c-2",
    data: {handoffs: [handoffDoc("h-99")], nextCursor: null},
  });
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1", "h-page-2"]);
  expect(h.state.notice).toBe("newUpdates");
  expect(h.state.list.stale).toBe(true);
  expect(h.invokes.length).toBe(invokesBefore);

  // Switch to filtered view (sender: alpha) -> resets pagination
  h.watch.setFilters({...defaultHandoffFilters, sender: "alpha"});
  await settle();
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-alpha-1"]);
  const invokesAfterFilter = h.invokes.length;

  await h.push({
    type: "event", tool: "sorage", source: "sorage.handoffs", cursor: "c-3",
    data: {handoffs: [handoffDoc("h-other")], nextCursor: null},
  });
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-alpha-1"]);
  expect(h.state.notice).toBe("newUpdates");
  expect(h.invokes.length).toBe(invokesAfterFilter);

  h.watch.dispose();
});

test("preserves pending first continuation when changed Watch snapshot arrives before page 2 resolves", async () => {
  const page2 = Promise.withResolvers<Response>();
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.cursor === "cur-2") return page2.promise;
    }
    return undefined;
  });

  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-more"}, {
    type: "snapshot", tool: "sorage", source: "sorage.handoffs", cursor: "c-1",
    data: {handoffs: [handoffDoc("h-1")], nextCursor: "cur-2"},
  });

  const pendingMore = h.watch.more();
  await settle();
  expect(h.state.list.loadingMore).toBe(true);

  // Changed Watch snapshot arrives BEFORE page 2 resolves!
  await h.push({
    type: "snapshot", tool: "sorage", source: "sorage.handoffs", cursor: "c-2",
    data: {handoffs: [handoffDoc("h-changed")], nextCursor: "cur-9"},
  });
  expect(h.state.notice).toBe("newUpdates");
  expect(h.state.list.loadingMore).toBe(true);

  // Page 2 resolves and is NOT silently cancelled.
  page2.resolve(Response.json({data: {handoffs: [handoffDoc("h-2")], nextCursor: null}, page: {next_cursor: null}}));
  await pendingMore;
  await settle();
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1", "h-2"]);
  expect(h.state.list.pages).toBe(1);
  expect(h.state.list.loadingMore).toBe(false);
  expect(h.state.notice).toBe("newUpdates");
  h.watch.dispose();
});

test("clears prior rows and observedAt immediately on slow filter change", async () => {
  const filteredReply = Promise.withResolvers<Response>();
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.sender === "beta") return filteredReply.promise;
    }
    return undefined;
  });

  await h.health("usable");
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1"]);
  expect(h.state.list.observedAt).toBeDefined();

  h.watch.setFilters({...defaultHandoffFilters, sender: "beta"});
  expect(h.state.list.status).toBe("loading");
  expect(h.state.list.rows).toEqual([]);
  expect(h.state.list.nextCursor).toBeNull();
  expect(h.state.list.observedAt).toBeUndefined();

  filteredReply.resolve(Response.json({data: {handoffs: [handoffDoc("h-beta")], nextCursor: null}, page: {next_cursor: null}}));
  await settle();
  expect(h.state.list.status).toBe("ready");
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-beta"]);
  expect(h.state.list.observedAt).toBeDefined();
  h.watch.dispose();
});

test("distinguishes failed review-note read (429) from confirmed null", async () => {
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.get") {
      return Response.json({data: handoffDoc("h-1", {hasReviewNote: true})});
    }
    if (invoke.operation === "handoff.review_note.get") {
      return Response.json({code: "resource_exhausted", class: "busy"}, {status: 429});
    }
    return undefined;
  });

  await h.health("usable");
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.status).toBe("ready");
  expect(h.state.detail?.handoff?.hasReviewNote).toBe(true);
  expect(h.state.detail?.reviewNoteStatus).toBe("error");
  expect(h.state.detail?.reviewNoteError).toBe("busy");
  expect(h.state.detail?.reviewNote).toBeUndefined();
  h.watch.dispose();
});

test("recovers selected detail after unavailable -> compatible health transition without fetching content and clears stale failure on loadList", async () => {
  let denyOnce = true;
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list" && denyOnce) {
      denyOnce = false;
      return Response.json({code: "denied", class: "denied"}, {status: 403});
    }
    return undefined;
  });

  await h.health("usable");
  // First list failed with denied -> failure set.
  expect(h.state.failure).toBe("denied");
  // Next list succeeds -> clears stale failure.
  h.watch.refreshList();
  await settle();
  expect(h.state.failure).toBeUndefined();
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1"]);

  // Health becomes unavailable; select cached row while unavailable -> NOT stuck refreshing!
  await h.health("unavailable");
  h.watch.select("h-1");
  expect(h.state.detail?.id).toBe("h-1");
  expect(h.state.detail?.status).toBe("unavailable");
  expect(h.state.detail?.refreshing).toBe(false);
  expect(h.state.detail?.stale).toBe(true);
  expect(h.state.detail?.reviewNoteStatus).toBe("idle");

  const invokesBeforeRecovery = h.invokes.length;
  // Health recovers to usable -> reloads selected metadata once without handoff.content!
  await h.health("usable");
  const recoveryOps = h.invokes.slice(invokesBeforeRecovery).map(i => i.operation);
  expect(recoveryOps).toContain("handoff.get");
  expect(recoveryOps).toContain("handoff.artifact");
  expect(recoveryOps).toContain("handoff.review_note.get");
  expect(recoveryOps).toContain("handoff.events");
  expect(h.downloads).toHaveLength(0);
  expect(h.state.detail?.status).toBe("ready");
  expect(h.state.detail?.refreshing).toBe(false);
  expect(h.state.detail?.stale).toBe(false);
  expect(h.state.detail?.reviewNoteStatus).toBe("ready");
  expect(h.state.detail?.reviewNote).toBeNull();
  h.watch.dispose();
});

test("cursorInvalid on pagination resets cleanly to page 1 with cursorReset notice", async () => {
  let cursorRejected = false;
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.cursor === "cur-2") {
        cursorRejected = true;
        return Response.json({code: "CURSOR_INVALID", class: "refresh"}, {status: 422});
      }
      return Response.json({data: {handoffs: [handoffDoc(cursorRejected ? "h-fresh" : "h-1")], nextCursor: cursorRejected ? null : "cur-2"}, page: {next_cursor: cursorRejected ? null : "cur-2"}});
    }
    return undefined;
  });

  await h.health("usable");
  expect(h.state.list.nextCursor).toBe("cur-2");
  await h.watch.more();
  await settle();
  expect(h.state.notice).toBe("cursorReset");
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-fresh"]);
  h.watch.dispose();
});

test("handles unavailable, busy, incompatible, binding_lost, bounded backoff, and stopped daemon cleanly", async () => {
  const h = watchHarness();
  // Stopped daemon (health === "unavailable") opens zero Watches and stays idle.
  await h.health("unavailable");
  expect(h.streams).toHaveLength(0);
  expect(h.state.connection).toBe("idle");

  // Returning to visible checks health without opening Watch blindly.
  h.watch.visibility(true);
  expect(h.healthChecks).toBe(1);
  expect(h.streams).toHaveLength(0);

  // Daemon starts -> Watch opens; simulate 503 then 429 then live then binding_lost then 409 incompatible.
  h.statuses.push(503, 429, 200, 409);
  await h.health("usable");
  expect(h.state.connection).toBe("waiting");
  expect(h.streams).toHaveLength(1);

  await h.advance(handoffsWaitingDelays[0]);
  expect(h.state.connection).toBe("busy");
  expect(h.streams).toHaveLength(2);

  await h.advance(handoffsBusyDelays[1]);
  expect(h.streams).toHaveLength(3);
  await h.push({type: "ready", subscription: "sub-3"}, {
    type: "snapshot", tool: "sorage", source: "sorage.handoffs", cursor: "c-live",
    data: {handoffs: [handoffDoc("h-1")], nextCursor: null},
  });
  expect(h.state.connection).toBe("live");

  // binding_lost -> drops stream & enters waiting backoff.
  await h.push({
    type: "snapshot", tool: "sorage", source: "sorage.handoffs", state: "unavailable",
    error: {code: sorageBindingLost, class: "unavailable"},
  });
  expect(h.state.connection).toBe("waiting");

  // Next scheduled reconnect hits 409 -> incompatibleClosed (no further retries).
  await h.advance(handoffsWaitingDelays[0]);
  expect(h.state.connection).toBe("incompatibleClosed");
  expect(h.state.failure).toBe("incompatible");
  const totalStreams = h.streams.length;
  await h.advance(30_000);
  expect(h.streams).toHaveLength(totalStreams);

  h.watch.dispose();
});

test("marks detail stale and sets artifactMismatch when handoff.get and handoff.artifact disagree across a revision, then clears on coherent refresh", async () => {
  const artR1 = {
    id: "art-r1",
    mimeType: "text/markdown",
    sizeBytes: 32,
    sha256: "a".repeat(64),
    originalName: "r1.md",
    materialized: true,
  };
  const artR2 = {
    id: "art-r2",
    mimeType: "text/markdown",
    sizeBytes: 48,
    sha256: "c".repeat(64),
    originalName: "r2.md",
    materialized: true,
  };
  let phase: "straddle" | "coherent" = "straddle";
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({data: {handoffs: [handoffDoc("h-1", {revision: 1, rowVersion: 1, currentArtifact: artR1})], nextCursor: null}, page: {next_cursor: null}});
    }
    if (invoke.operation === "handoff.get") {
      return phase === "straddle"
        ? Response.json({data: handoffDoc("h-1", {revision: 1, rowVersion: 1, currentArtifact: artR1})})
        : Response.json({data: handoffDoc("h-1", {revision: 2, rowVersion: 2, currentArtifact: artR2})});
    }
    if (invoke.operation === "handoff.artifact") {
      return Response.json({data: {artifact: artR2}});
    }
    return undefined;
  });

  await h.health("usable");
  h.watch.select("h-1");
  await settle();

  expect(h.state.detail?.status).toBe("ready");
  expect(h.state.detail?.stale).toBe(true);
  expect(h.state.detail?.artifactMismatch).toBe(true);
  // Must keep r1's currentArtifact bound to revision 1 rather than pairing r2 metadata with r1.
  expect(h.state.detail?.handoff?.revision).toBe(1);
  expect(h.state.detail?.artifact?.id).toBe("art-r1");
  expect(h.state.detail?.artifact?.sha256).toBe("a".repeat(64));
  expect(h.downloads).toHaveLength(0);

  // Coherent r2 refresh resolves mismatch without calling handoff.content.
  phase = "coherent";
  await h.watch.refreshDetail();
  await settle();
  expect(h.state.detail?.stale).toBe(false);
  expect(h.state.detail?.artifactMismatch).toBe(false);
  expect(h.state.detail?.handoff?.revision).toBe(2);
  expect(h.state.detail?.artifact?.id).toBe("art-r2");
  expect(h.state.detail?.artifact?.sha256).toBe("c".repeat(64));
  expect(h.downloads).toHaveLength(0);
  h.watch.dispose();
});

test("preserves newer live Watch list row and detail.stale when delayed detail events resolve after a v2 snapshot", async () => {
  const delayedEvents = Promise.withResolvers<Response>();
  let firstDetail = true;
  let serverVersion = 1;
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({data: {handoffs: [handoffDoc("h-1", {rowVersion: 1, pinned: false})], nextCursor: null}, page: {next_cursor: null}});
    }
    if (invoke.operation === "handoff.get") {
      return Response.json({data: handoffDoc("h-1", {rowVersion: serverVersion, pinned: serverVersion >= 2})});
    }
    if (invoke.operation === "handoff.events") {
      if (firstDetail) {
        firstDetail = false;
        return delayedEvents.promise;
      }
      return Response.json({data: [{id: "ev-2", eventType: "HANDOFF_PINNED", actorKind: "project", actorId: "p-beta", rowVersion: 2, createdAt: "2026-12-16T10:02:00Z"}]});
    }
    return undefined;
  });

  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-late"}, {
    type: "snapshot",
    tool: "sorage",
    source: "sorage.handoffs",
    cursor: "c-v1",
    observed_at: "2026-12-16T10:01:00Z",
    data: {handoffs: [handoffDoc("h-1", {rowVersion: 1, pinned: false})], nextCursor: null},
  });

  // Select unpinned v1: handoff.get returns v1 while handoff.events stays pending.
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.refreshing).toBe(true);

  // Live Watch delivers pinned v2 snapshot while v1 detail batch is still in flight.
  serverVersion = 2;
  await h.push({
    type: "event",
    tool: "sorage",
    source: "sorage.handoffs",
    cursor: "c-v2",
    observed_at: "2026-12-16T10:02:00Z",
    data: {handoffs: [handoffDoc("h-1", {rowVersion: 2, pinned: true, updatedAt: "2026-12-16T10:02:00Z"})], nextCursor: null},
  });
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.list.rows[0]?.pinned).toBe(true);
  expect(h.state.detail?.stale).toBe(true);

  // Release delayed v1 events: list MUST NOT roll back to unpinned v1 and detail MUST remain stale!
  delayedEvents.resolve(Response.json({data: [{id: "ev-1", eventType: "HANDOFF_CREATED", actorKind: "project", actorId: "p-alpha", rowVersion: 1, createdAt: "2026-12-16T10:00:00Z"}]}));
  await settle();
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.list.rows[0]?.pinned).toBe(true);
  expect(h.state.detail?.stale).toBe(true);
  expect(h.state.detail?.refreshing).toBe(false);
  expect(h.downloads).toHaveLength(0);

  // Explicit refreshDetail fetches current v2 and clears staleness without touching content.
  await h.watch.refreshDetail();
  await settle();
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.detail?.handoff?.rowVersion).toBe(2);
  expect(h.state.detail?.handoff?.pinned).toBe(true);
  expect(h.state.detail?.stale).toBe(false);
  expect(h.downloads).toHaveLength(0);
  h.watch.dispose();
});

test("T2-R3-01: unresolved artifactMismatch survives close/reselect across pending, failed 503, and partial artifact failure until coherent reconciliation", async () => {
  const artR1 = {
    id: "art-r1",
    mimeType: "text/markdown",
    sizeBytes: 32,
    sha256: "a".repeat(64),
    originalName: "r1.md",
    materialized: true,
  };
  const artR2 = {
    id: "art-r2",
    mimeType: "text/markdown",
    sizeBytes: 48,
    sha256: "b".repeat(64),
    originalName: "r2.md",
    materialized: true,
  };
  let phase: "mismatch" | "pending-then-503" | "artifact-503" | "coherent" = "mismatch";
  const pendingGet = Promise.withResolvers<Response>();

  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({
        data: {handoffs: [handoffDoc("h-1", {revision: 1, rowVersion: 1, title: "List Title", currentArtifact: artR1})], nextCursor: null},
        page: {next_cursor: null},
      });
    }
    if (invoke.operation === "handoff.get") {
      if (phase === "mismatch") {
        return Response.json({data: handoffDoc("h-1", {revision: 1, rowVersion: 1, title: "Mismatched Detail Title", currentArtifact: artR1})});
      }
      if (phase === "pending-then-503") {
        return pendingGet.promise;
      }
      return Response.json({data: handoffDoc("h-1", {revision: 2, rowVersion: 2, title: "Coherent R2 Title", currentArtifact: artR2})});
    }
    if (invoke.operation === "handoff.artifact") {
      if (phase === "artifact-503") {
        return Response.json({code: "unavailable", class: "unavailable"}, {status: 503});
      }
      return Response.json({data: {artifact: artR2}});
    }
    return undefined;
  });

  await h.health("usable");
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.artifactMismatch).toBe(true);
  expect(h.state.detail?.stale).toBe(true);
  // Mismatched detail row must NOT overwrite list row.
  expect(h.state.list.rows[0]?.title).toBe("List Title");

  // Close detail and reopen while next handoff.get is pending.
  h.watch.select(undefined);
  await settle();
  phase = "pending-then-503";
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.status).toBe("loading");
  expect(h.state.detail?.refreshing).toBe(true);
  expect(h.state.detail?.artifactMismatch).toBe(true);
  expect(h.state.detail?.stale).toBe(true);

  // Pending handoff.get resolves with 503 -> mismatch MUST NOT clear.
  pendingGet.resolve(Response.json({code: "unavailable", class: "unavailable"}, {status: 503}));
  await settle();
  expect(h.state.detail?.status).toBe("unavailable");
  expect(h.state.detail?.refreshing).toBe(false);
  expect(h.state.detail?.artifactMismatch).toBe(true);
  expect(h.state.detail?.stale).toBe(true);

  // handoff.get succeeds (r2/B) but handoff.artifact fails (503) -> mismatch STILL does not clear.
  phase = "artifact-503";
  await h.watch.refreshDetail();
  await settle();
  expect(h.state.detail?.artifactMismatch).toBe(true);
  expect(h.state.detail?.stale).toBe(true);
  expect(h.state.list.rows[0]?.title).toBe("List Title");

  // Both handoff.get and handoff.artifact return coherent r2/B -> mismatch clears and list updates.
  phase = "coherent";
  await h.watch.refreshDetail();
  await settle();
  expect(h.state.detail?.artifactMismatch).toBe(false);
  expect(h.state.detail?.stale).toBe(false);
  expect(h.state.detail?.handoff?.revision).toBe(2);
  expect(h.state.list.rows[0]?.title).toBe("Coherent R2 Title");
  expect(h.downloads).toHaveLength(0);
  h.watch.dispose();
});

test("T2-R3-02: preserves same-revision settled firstFetchedAt/read receipt on late detail completion and never carries r1 receipt forward to r2", async () => {
  const delayedEvents = Promise.withResolvers<Response>();
  let holdEvents = true;
  let detailMode: "r1-unread" | "r1-read" | "r2-unread" = "r1-unread";

  const makeRow = (mode: "r1-unread" | "r1-read" | "r2-unread") => {
    if (mode === "r1-unread") {
      return handoffDoc("h-1", {
        revision: 1,
        rowVersion: 1,
        firstFetchedAt: null,
        read: {revision: 1, status: "unconfirmed", readAt: null},
      });
    }
    if (mode === "r1-read") {
      return handoffDoc("h-1", {
        revision: 1,
        rowVersion: 1,
        firstFetchedAt: "2026-12-16T10:06:00Z",
        read: {revision: 1, status: "read", readAt: "2026-12-16T10:06:00Z"},
      });
    }
    return handoffDoc("h-1", {
      revision: 2,
      rowVersion: 2,
      firstFetchedAt: "2026-12-16T10:06:00Z",
      read: {revision: 2, status: "unconfirmed", readAt: null},
    });
  };

  // Pure helper checks: same-version receipt progression vs new-revision non-carryover.
  const r1Unread = parseHandoff(makeRow("r1-unread"));
  const r1Read = parseHandoff(makeRow("r1-read"));
  const r2Unread = parseHandoff(makeRow("r2-unread"));
  expect(handoffRowIsNewer(r1Read, r1Unread)).toBe(true);
  expect(handoffRowIsNewer(r1Unread, r1Read)).toBe(false);
  expect(handoffRowIsNewer(r1Read, r2Unread)).toBe(false);

  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({data: {handoffs: [makeRow("r1-unread")], nextCursor: null}, page: {next_cursor: null}});
    }
    if (invoke.operation === "handoff.get") {
      return Response.json({data: makeRow(detailMode)});
    }
    if (invoke.operation === "handoff.events") {
      if (holdEvents) {
        holdEvents = false;
        return delayedEvents.promise;
      }
      return Response.json({data: []});
    }
    return undefined;
  });

  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-receipt"}, {
    type: "snapshot",
    tool: "sorage",
    source: "sorage.handoffs",
    cursor: "c-1",
    observed_at: "2026-12-16T10:05:00Z",
    data: {handoffs: [makeRow("r1-unread")], nextCursor: null},
  });

  // Select h-1: handoff.get returns r1/v1 unconfirmed while handoff.events is held.
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.refreshing).toBe(true);

  // Watch delivers same-ID r1/v1 with settled read receipt + firstFetchedAt.
  await h.push({
    type: "event",
    tool: "sorage",
    source: "sorage.handoffs",
    cursor: "c-2",
    observed_at: "2026-12-16T10:06:00Z",
    data: {handoffs: [makeRow("r1-read")], nextCursor: null},
  });
  expect(h.state.list.rows[0]?.read?.status).toBe("read");
  expect(h.state.list.rows[0]?.firstFetchedAt).toBe("2026-12-16T10:06:00Z");
  expect(h.state.detail?.stale).toBe(true);

  // Release delayed events -> list MUST preserve read receipt & timestamps and detail MUST stay stale.
  delayedEvents.resolve(Response.json({data: []}));
  await settle();
  expect(h.state.list.rows[0]?.read?.status).toBe("read");
  expect(h.state.list.rows[0]?.read?.readAt).toBe("2026-12-16T10:06:00Z");
  expect(h.state.list.rows[0]?.firstFetchedAt).toBe("2026-12-16T10:06:00Z");
  expect(h.state.detail?.stale).toBe(true);
  expect(h.state.detail?.refreshing).toBe(false);
  expect(h.downloads).toHaveLength(0);

  // Newer revision r2 MUST NOT carry r1's receipt forward.
  detailMode = "r2-unread";
  await h.watch.refreshDetail();
  await settle();
  expect(h.state.list.rows[0]?.revision).toBe(2);
  expect(h.state.list.rows[0]?.read?.revision).toBe(2);
  expect(h.state.list.rows[0]?.read?.status).toBe("unconfirmed");
  expect(h.state.list.rows[0]?.read?.readAt).toBeNull();
  expect(h.state.detail?.handoff?.revision).toBe(2);
  expect(h.state.detail?.handoff?.read?.status).toBe("unconfirmed");
  expect(h.state.detail?.stale).toBe(false);
  expect(h.downloads).toHaveLength(0);
  h.watch.dispose();
});
