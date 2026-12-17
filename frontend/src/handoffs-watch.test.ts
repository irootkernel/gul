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

function changesData(handoffs: string, opts: {epoch?: string; marker?: string; memos?: string; channels?: string} = {}) {
  return {
    epoch: opts.epoch ?? "ep-1",
    marker: opts.marker ?? `mk-${handoffs}-${opts.memos ?? "m1"}-${opts.channels ?? "c1"}`,
    domains: {
      handoffs,
      memos: opts.memos ?? "m1",
      channels: opts.channels ?? "c1",
    },
  };
}

test("opens one Sorage Watch per tab, forwards Focus transitions, refreshes default list on domains.handoffs change, ignores non-handoff domain changes, and never polls content/diagnostics", async () => {
  let listRows = [handoffDoc("h-1"), handoffDoc("h-2")];
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({data: {handoffs: listRows, nextCursor: null}, page: {next_cursor: null}});
    }
    return undefined;
  });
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

  const listCountBeforeChanges = h.invokes.filter(i => i.operation === "handoff.list").length;
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "snap-1",
    data: changesData("h-mk-1"),
  });
  expect(h.state.connection).toBe("live");
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1", "h-2"]);
  expect(h.state.list.nextCursor).toBeNull();
  // First Watch baseline reconciles once when initial list started before a baseline marker existed.
  const listCountAfterBaseline = h.invokes.filter(i => i.operation === "handoff.list").length;
  expect(listCountAfterBaseline).toBe(listCountBeforeChanges + 1);

  // Non-handoffs domain change (memos/channels) must NOT trigger a handoff.list Invoke or loop!
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "snap-1b",
    data: changesData("h-mk-1", {memos: "m2", channels: "c2"}),
  });
  expect(h.invokes.filter(i => i.operation === "handoff.list").length).toBe(listCountAfterBaseline);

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

  // A domains.handoffs change refreshes default list and marks selected detail stale when rowVersion bumped.
  listRows = [handoffDoc("h-1", {rowVersion: 2}), handoffDoc("h-2")];
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "snap-2",
    data: changesData("h-mk-2", {memos: "m2", channels: "c2"}),
  });
  expect(h.invokes.filter(i => i.operation === "handoff.list").length).toBe(listCountAfterBaseline + 1);
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.detail?.stale).toBe(true);
  expect(h.downloads).toHaveLength(0);

  // Epoch rotation / resync frame refreshes list and records resyncedAt.
  listRows = [handoffDoc("h-1", {rowVersion: 3}), handoffDoc("h-2")];
  await h.push(
    {type: "resync", tool: "sorage", source: "sorage.changes"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "snap-3",
      observed_at: "2026-12-17T01:00:00Z",
      data: changesData("h-mk-3", {epoch: "ep-2"}),
    },
  );
  expect(h.state.resyncing).toBe(false);
  expect(h.state.resyncedAt).toBe("2026-12-17T01:00:00Z");
  expect(h.state.list.rows[0]?.rowVersion).toBe(3);

  h.watch.dispose();
  expect(h.released).toBe(1);
});

test("Watch changes do not clobber filtered or paginated lists and do not loop refetches", async () => {
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.sender === "alpha") {
        return Response.json({data: {handoffs: [handoffDoc("h-alpha-1")], nextCursor: null}, page: {next_cursor: null}});
      }
      if (q?.cursor === "cur-2") {
        return Response.json({data: {handoffs: [handoffDoc("h-page-2")], nextCursor: null}, page: {next_cursor: null}});
      }
      return Response.json({data: {handoffs: [handoffDoc("h-1")], nextCursor: "cur-2"}, page: {next_cursor: "cur-2"}});
    }
    return undefined;
  });

  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-2"}, {
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-1",
    data: changesData("h-mk-1"),
  });

  // Paginate to page 2
  await h.watch.more();
  await settle();
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-1", "h-page-2"]);
  const invokesBefore = h.invokes.length;

  // Non-handoff domain update must NOT trigger newUpdates or refetch.
  await h.push({
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-1b",
    data: changesData("h-mk-1", {memos: "m2"}),
  });
  expect(h.state.notice).toBeUndefined();
  expect(h.invokes.length).toBe(invokesBefore);

  // Live domains.handoffs change must NOT clobber paginated rows or trigger hidden refetch!
  await h.push({
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-2",
    data: changesData("h-mk-2", {memos: "m2"}),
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
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-3",
    data: changesData("h-mk-3", {memos: "m2"}),
  });
  expect(h.state.list.rows.map(r => r.id)).toEqual(["h-alpha-1"]);
  expect(h.state.notice).toBe("newUpdates");
  expect(h.invokes.length).toBe(invokesAfterFilter);

  h.watch.dispose();
});

test("preserves pending first continuation when changed Watch frame arrives before page 2 resolves", async () => {
  const page2 = Promise.withResolvers<Response>();
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.cursor === "cur-2") return page2.promise;
      return Response.json({data: {handoffs: [handoffDoc("h-1")], nextCursor: "cur-2"}, page: {next_cursor: "cur-2"}});
    }
    return undefined;
  });

  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-more"}, {
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-1",
    data: changesData("h-mk-1"),
  });

  const pendingMore = h.watch.more();
  await settle();
  expect(h.state.list.loadingMore).toBe(true);

  // Changed domains.handoffs Watch frame arrives BEFORE page 2 resolves!
  await h.push({
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-2",
    data: changesData("h-mk-2"),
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
    type: "snapshot", tool: "sorage", source: "sorage.changes", cursor: "c-live",
    data: changesData("h-live"),
  });
  expect(h.state.connection).toBe("live");

  // binding_lost -> drops stream & enters waiting backoff.
  await h.push({
    type: "snapshot", tool: "sorage", source: "sorage.changes", state: "unavailable",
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
      return Response.json({
        data: {handoffs: [handoffDoc("h-1", {rowVersion: serverVersion, pinned: serverVersion >= 2, updatedAt: serverVersion >= 2 ? "2026-12-16T10:02:00Z" : "2026-12-16T10:01:00Z"})], nextCursor: null},
        page: {next_cursor: null},
      });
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
    source: "sorage.changes",
    cursor: "c-v1",
    observed_at: "2026-12-16T10:01:00Z",
    data: changesData("h-v1"),
  });

  // Select unpinned v1: handoff.get returns v1 while handoff.events stays pending.
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.refreshing).toBe(true);

  // Live Watch delivers domains.handoffs change while v1 detail batch is still in flight -> refreshes list to v2!
  serverVersion = 2;
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "c-v2",
    observed_at: "2026-12-16T10:02:00Z",
    data: changesData("h-v2"),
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

  let listMode: "r1-unread" | "r1-read" | "r2-unread" = "r1-unread";
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({data: {handoffs: [makeRow(listMode)], nextCursor: null}, page: {next_cursor: null}});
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
    source: "sorage.changes",
    cursor: "c-1",
    observed_at: "2026-12-16T10:05:00Z",
    data: changesData("h-r1-unread"),
  });

  // Select h-1: handoff.get returns r1/v1 unconfirmed while handoff.events is held.
  h.watch.select("h-1");
  await settle();
  expect(h.state.detail?.refreshing).toBe(true);

  // Watch delivers domains.handoffs change -> refreshes list to settled read receipt + firstFetchedAt.
  listMode = "r1-read";
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "c-2",
    observed_at: "2026-12-16T10:06:00Z",
    data: changesData("h-r1-read"),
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

test("F-03: reconciles v1 initial list -> mutation -> first v2 Watch snapshot race without looping (default and filtered)", async () => {
  let version = 1;
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({
        data: {handoffs: [handoffDoc("h-1", {rowVersion: version, title: `Version ${version}`})], nextCursor: null},
        page: {next_cursor: null},
      });
    }
    return undefined;
  });

  // Initial list completes with v1 before any Watch sorage.changes snapshot arrives.
  await h.health("usable");
  expect(h.state.list.rows[0]?.rowVersion).toBe(1);
  expect(h.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(1);

  // Mutation lands between v1 initial list and the first Watch baseline snapshot (v2).
  version = 2;
  await h.push(
    {type: "ready", subscription: "sub-race"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-v2",
      data: changesData("h-mk-v2"),
    },
  );
  // Must reconcile ONCE and display v2 without looping.
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.list.rows[0]?.title).toBe("Version 2");
  expect(h.state.list.stale).toBe(false);
  expect(h.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(2);

  // Repeating the same handoffs marker must NOT re-trigger another list read.
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "c-v2-memos",
    data: changesData("h-mk-v2", {memos: "m2"}),
  });
  expect(h.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(2);
  h.watch.dispose();

  // Filtered case: user filters before first Watch baseline arrives -> sets newUpdates + stale without clobbering.
  let fVersion = 1;
  const hf = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({
        data: {handoffs: [handoffDoc("h-alpha", {rowVersion: fVersion})], nextCursor: null},
        page: {next_cursor: null},
      });
    }
    return undefined;
  });
  await hf.health("usable");
  hf.watch.setFilters({...defaultHandoffFilters, sender: "alpha"});
  await settle();
  expect(hf.state.list.rows[0]?.rowVersion).toBe(1);
  const filteredCallsBefore = hf.invokes.filter(i => i.operation === "handoff.list").length;

  fVersion = 2;
  await hf.push(
    {type: "ready", subscription: "sub-race-filtered"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-v2-f",
      data: changesData("h-mk-v2"),
    },
  );
  expect(hf.state.notice).toBe("newUpdates");
  expect(hf.state.list.stale).toBe(true);
  expect(hf.state.list.rows[0]?.rowVersion).toBe(1);
  expect(hf.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(filteredCallsBefore);
  hf.watch.dispose();
});

test("F-04: delayed filtered handoff.list started before Watch marker bump preserves newUpdates and stale", async () => {
  const delayedFiltered = Promise.withResolvers<Response>();
  let holdFiltered = true;
  let filteredVersion = 1;
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      const q = invoke.args?.query as Record<string, string> | undefined;
      if (q?.sender === "alpha") {
        if (holdFiltered) {
          holdFiltered = false;
          return delayedFiltered.promise;
        }
        return Response.json({
          data: {handoffs: [handoffDoc("h-alpha", {rowVersion: filteredVersion})], nextCursor: null},
          page: {next_cursor: null},
        });
      }
      return Response.json({data: {handoffs: [handoffDoc("h-1")], nextCursor: null}, page: {next_cursor: null}});
    }
    return undefined;
  });

  await h.health("usable");
  await h.push(
    {type: "ready", subscription: "sub-f04"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-1",
      data: changesData("h-mk-1"),
    },
  );

  // Start filtered list read (stays in flight).
  h.watch.setFilters({...defaultHandoffFilters, sender: "alpha"});
  await settle();
  expect(h.state.list.status).toBe("loading");

  // Watch delivers a domains.handoffs marker bump while the filtered request is in flight!
  filteredVersion = 2;
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    cursor: "c-2",
    data: changesData("h-mk-2"),
  });
  expect(h.state.notice).toBe("newUpdates");
  expect(h.state.list.stale).toBe(true);

  // Delayed pre-bump filtered response (v1) settles -> MUST preserve newUpdates and stale!
  delayedFiltered.resolve(Response.json({
    data: {handoffs: [handoffDoc("h-alpha", {rowVersion: 1})], nextCursor: null},
    page: {next_cursor: null},
  }));
  await settle();
  expect(h.state.list.status).toBe("ready");
  expect(h.state.list.rows[0]?.rowVersion).toBe(1);
  expect(h.state.notice).toBe("newUpdates");
  expect(h.state.list.stale).toBe(true);

  // Explicit refresh started AFTER the marker bump fetches v2 and clears newUpdates + stale.
  h.watch.refreshList();
  await settle();
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.notice).toBeUndefined();
  expect(h.state.list.stale).toBe(false);
  h.watch.dispose();
});

test("E29-T2-R2: resyncs handoff.list and recovers open detail when Sorage disconnects and recovers while on Channels tab", async () => {
  let version = 1;
  const h = watchHarness(invoke => {
    if (invoke.operation === "handoff.list") {
      return Response.json({
        data: {handoffs: [handoffDoc("h-1", {rowVersion: version, title: `Title v${version}`})], nextCursor: null},
        page: {next_cursor: null},
      });
    }
    if (invoke.operation === "handoff.get") {
      return Response.json({data: handoffDoc("h-1", {rowVersion: version, title: `Title v${version}`})});
    }
    return undefined;
  });

  // 1. Handoffs loaded + detail open on Handoffs tab.
  await h.health("usable");
  await h.push(
    {type: "ready", subscription: "sub-r2-1"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-1",
      observed_at: "2026-12-17T01:00:00Z",
      data: changesData("h-mk-1"),
    },
  );
  h.watch.select("h-1");
  await settle();
  expect(h.state.list.rows[0]?.rowVersion).toBe(1);
  expect(h.state.list.stale).toBe(false);
  expect(h.state.detail?.status).toBe("ready");
  expect(h.state.detail?.handoff?.rowVersion).toBe(1);
  expect(h.state.detail?.stale).toBe(false);

  // 2. Switch to Channels tab -> Handoffs becomes inactive.
  h.watch.setHandoffsActive(false);

  // 3. Sorage drops to unavailable while on Channels tab.
  await h.health("unavailable");
  expect(h.state.connection).toBe("idle");
  expect(h.state.list.stale).toBe(true);
  expect(h.state.detail?.status).toBe("unavailable");
  expect(h.state.detail?.stale).toBe(true);

  // Mutation lands during outage.
  version = 2;
  const listCallsBeforeRecovery = h.invokes.filter(i => i.operation === "handoff.list").length;
  const getCallsBeforeRecovery = h.invokes.filter(i => i.operation === "handoff.get").length;

  // 4. Sorage recovers to compatible/usable while STILL on Channels tab.
  await h.health("usable");
  // Must NOT fetch Handoffs data while inactive on Channels tab.
  expect(h.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(listCallsBeforeRecovery);
  expect(h.invokes.filter(i => i.operation === "handoff.get")).toHaveLength(getCallsBeforeRecovery);
  expect(h.state.list.stale).toBe(true);
  expect(h.state.detail?.status).toBe("unavailable");

  // 5. Watch receives post-recovery snapshot + subsequent non-handoff domain bump while STILL on Channels.
  await h.push(
    {type: "ready", subscription: "sub-r2-2"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-rec-1",
      observed_at: "2026-12-17T01:05:00Z",
      data: changesData("h-mk-1", {channels: "c1"}),
    },
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-rec-2",
      observed_at: "2026-12-17T01:06:00Z",
      data: changesData("h-mk-1", {channels: "c2", memos: "m2"}),
    },
  );
  // Non-handoff changes frame MUST NOT clear stale or fetch Handoffs while still on Channels.
  expect(h.state.connection).toBe("live");
  expect(h.state.list.stale).toBe(true);
  expect(h.state.list.observedAt).not.toBe("2026-12-17T01:06:00Z");
  expect(h.state.detail?.status).toBe("unavailable");
  expect(h.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(listCallsBeforeRecovery);
  expect(h.invokes.filter(i => i.operation === "handoff.get")).toHaveLength(getCallsBeforeRecovery);

  // 6. Switch back to Handoffs tab -> MUST reload handoff.list AND recover open detail cleanly!
  h.watch.setHandoffsActive(true);
  await settle();
  expect(h.invokes.filter(i => i.operation === "handoff.list")).toHaveLength(listCallsBeforeRecovery + 1);
  expect(h.invokes.filter(i => i.operation === "handoff.get")).toHaveLength(getCallsBeforeRecovery + 1);
  expect(h.state.list.rows[0]?.rowVersion).toBe(2);
  expect(h.state.list.rows[0]?.title).toBe("Title v2");
  expect(h.state.list.stale).toBe(false);
  expect(h.state.detail?.status).toBe("ready");
  expect(h.state.detail?.handoff?.rowVersion).toBe(2);
  expect(h.state.detail?.handoff?.title).toBe("Title v2");
  expect(h.state.detail?.stale).toBe(false);
  expect(h.state.detail?.refreshing).toBe(false);
  expect(h.downloads).toHaveLength(0);
  h.watch.dispose();
});

test("E29-T2-R2: clears stale incompatible streamFailure on subsequent non-incompatible busy, outage, and lost stream frames", async () => {
  const h = watchHarness();
  await h.health("usable");
  await h.push({type: "ready", subscription: "sub-incompat"});

  // Open stream emits incompatible -> streamFailure becomes "incompatible".
  await h.push({type: "incompatible", tool: "sorage"});
  expect(h.state.connection).toBe("incompatibleOpen");
  expect(h.state.streamFailure).toBe("incompatible");
  expect(h.watch.watchSnapshot().streamFailure).toBe("incompatible");

  // Subsequent busy state frame on the stream MUST clear stale incompatible streamFailure.
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    state: "busy",
    error: {code: "resource_exhausted", class: "busy"},
  });
  expect(h.state.connection).toBe("busy");
  expect(h.state.streamFailure).toBeUndefined();
  expect(h.watch.watchSnapshot().streamFailure).toBeUndefined();

  // Another incompatible followed by outage -> clears stale incompatible streamFailure.
  await h.push({type: "incompatible", tool: "sorage"});
  expect(h.state.streamFailure).toBe("incompatible");
  await h.push({
    type: "snapshot",
    tool: "sorage",
    source: "sorage.changes",
    state: "unavailable",
    error: {code: "broker_down", class: "unavailable"},
  });
  expect(h.state.connection).toBe("outage");
  expect(h.state.streamFailure).toBeUndefined();

  // Another incompatible followed by stream close (lost -> waiting) -> clears stale incompatible streamFailure.
  await h.push({type: "incompatible", tool: "sorage"});
  expect(h.state.streamFailure).toBe("incompatible");
  await h.end();
  expect(h.state.connection).toBe("waiting");
  expect(h.state.streamFailure).toBeUndefined();

  h.watch.dispose();
});

test("E29-T2-R3 local-settle: clears list.stale when Watch stream drops and reconnects with same marker while inactive on Channels", async () => {
  const h = watchHarness();
  await h.health("usable");
  await h.push(
    {type: "ready", subscription: "sub-s1"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c1",
      observed_at: "2026-12-17T02:00:00Z",
      data: changesData("h-mk-same"),
    },
  );
  await settle();
  expect(h.state.list.status).toBe("ready");
  expect(h.state.list.stale).toBe(false);

  // Switch to Channels (Handoffs inactive).
  h.watch.setHandoffsActive(false);

  // Watch stream drops while health stays usable -> marks list stale.
  await h.end();
  expect(h.state.list.stale).toBe(true);

  // Advance retry timer to reopen Watch stream and deliver same-marker snapshot.
  h.timers.advance(2_500);
  await settle();
  await h.push(
    {type: "ready", subscription: "sub-s2"},
    {
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c2",
      observed_at: "2026-12-17T02:01:00Z",
      data: changesData("h-mk-same"),
    },
  );
  expect(h.state.connection).toBe("live");
  expect(h.state.list.stale).toBe(false);
  expect(h.state.list.observedAt).toBe("2026-12-17T02:01:00Z");

  // Switching back to Handoffs shows live, non-stale list cleanly.
  h.watch.setHandoffsActive(true);
  await settle();
  expect(h.state.list.stale).toBe(false);
  h.watch.dispose();
});
