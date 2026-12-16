import {expect, test} from "bun:test";
import {readFileSync} from "node:fs";
import {join} from "node:path";
import {createCockpitInvokeQueue, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import type {CockpitFocus} from "./platform/library-transport";
import {createResourcesClient} from "./resources-client";
import {composeArea, eventRows} from "./resources-model";
import {fakeTimers, jobDoc, lockDoc, reads, resourceDoc} from "../browser/resources-fixture";
import {ResourcesWatch, type ResourcesState} from "./resources-watch";
import type {ToolHealthState} from "./tool-health";

const observed_at = "2026-12-10T00:00:05Z";
const encoder = new TextEncoder();
const settle = async () => {
  for (let i = 0; i < 6; i++) await new Promise(resolve => setTimeout(resolve, 0));
};

type Stream = {input: Record<string, unknown>; signal: AbortSignal; controller?: ReadableStreamDefaultController<Uint8Array>; closed: boolean};
type Invoke = {cls: InvokeClass; operation: string; args: {params?: Record<string, string>; query?: Record<string, string>}; at: number};
type Answer = (invoke: Invoke) => Response | Promise<Response> | undefined;

/** A ResourcesWatch over the real client, a recording queue, fake timers and fake streams. */
function harness({health = "usable" as ToolHealthState, answer}: {health?: ToolHealthState; answer?: Answer} = {}) {
  const timers = fakeTimers();
  const streams: Stream[] = [];
  const statuses: number[] = [];
  const focusSent: [string, CockpitFocus][] = [];
  const invokes: Invoke[] = [];
  let watches = 0, released = 0, healthChecks = 0, focus: CockpitFocus = "visible", generation = 0;
  const events = (after: number) => Response.json({state: "current", data: {events: [], more: false, next_cursor: after, current_cursor: after}, observed_at});
  const fallback = (invoke: Invoke) => {
    switch (invoke.operation) {
      case "resources.list": return Response.json({state: "current", data: {resources: [resourceDoc]}, observed_at});
      case "jobs.list": return Response.json({state: "current", data: {jobs: [jobDoc("job-manual", "running")]}, observed_at});
      case "locks.list": return Response.json({state: "current", data: {requests: [lockDoc(1, "granted")], now: observed_at}, observed_at});
      case "inspect": return Response.json({state: "current", data: jobDoc(invoke.args.params!.id!, "running"), observed_at});
      default: return events(Number(invoke.args.query?.after ?? 0));
    }
  };
  const queue: CockpitInvokeQueue = {
    async invoke(cls, input, signal) {
      signal.throwIfAborted();
      const {operation, arguments: args} = input as unknown as {operation: string; arguments: Invoke["args"]};
      const invoke = {cls, operation, args, at: timers.now()};
      invokes.push(invoke);
      const response = await (answer?.(invoke) ?? fallback(invoke));
      signal.throwIfAborted();
      return response;
    },
    watchOpened() {
      watches++;
      return () => { released++; };
    },
    stats: () => ({inFlight: 0, maxInFlight: 0, queued: 0, budgetRetries: 0}),
  };
  const request = (async (operation: string, input: Record<string, unknown>, signal: AbortSignal) => {
    if (operation === "Focus") {
      focusSent.push([input.subscription as string, input.focus as CockpitFocus]);
      return new Response(null, {status: 204});
    }
    const stream: Stream = {input, signal, closed: false};
    streams.push(stream);
    const status = statuses.shift() ?? 200;
    if (status !== 200) return Response.json({code: "x"}, {status});
    const body = new ReadableStream<Uint8Array>({start(controller) { stream.controller = controller; }});
    signal.addEventListener("abort", () => { stream.closed = true; });
    return new Response(body, {headers: {"Content-Type": "application/x-ndjson"}});
  }) as unknown as Parameters<typeof createResourcesClient>[1];
  const states: ResourcesState[] = [];
  const watch = new ResourcesWatch({
    client: createResourcesClient(queue, request), queue, timers, focus: () => focus,
    checkHealth: () => { healthChecks++; }, update: state => states.push(state),
  });
  const h = {
    timers, streams, statuses, focusSent, invokes, states, watch,
    get state() { return watch.snapshot; },
    get watches() { return watches; },
    get released() { return released; },
    get healthChecks() { return healthChecks; },
    get stream() { return streams.at(-1)!; },
    open: () => streams.filter(stream => !stream.closed).length,
    batches: () => invokes.filter(invoke => invoke.operation === "resources.list").length,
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
    area: () => composeArea("usable", watch.snapshot),
  };
  return Object.assign(h, {start: () => h.health(health)});
}

const ready = {type: "ready", subscription: "sub-1"};
const resync = {type: "resync", tool: "haepari"};
const current = {type: "snapshot", tool: "haepari", source: "haepari.changes", state: "current", cursor: "c1"};
const outage = {type: "snapshot", tool: "haepari", source: "haepari.changes", state: "unavailable", error: {code: "STORAGE_UNAVAILABLE", class: "unavailable", retryable: false}};
const quarantine = {type: "incompatible", tool: "haepari", source: "haepari.changes"};
const lost = (state: "unavailable" | "incompatible") =>
  ({type: "snapshot", tool: "haepari", source: "haepari.changes", state, error: {code: "binding_lost", class: state, retryable: false}});
const jobSnapshot = (job: string, cursor: number, more = false, events: number[] = []) => ({
  type: "snapshot", tool: "haepari", source: "haepari.job-events",
  data: {current_cursor: cursor + 10, events: events.map(c => ({cursor: c, job_id: job, kind: "progress"})), more, next_cursor: cursor,
    snapshot: {event_cursor: cursor, job_id: job, job_revision: 2, job_state: "running"}},
});
const jobPage = (job: string, cursors: number[]) => ({type: "event", tool: "haepari", source: "haepari.job-events",
  data: {type: "page", job_id: job, schema: "haepari.observer/v1", cursor: cursors.at(-1),
    events: {events: cursors.map(cursor => ({cursor, job_id: job, kind: "progress"})), more: false, next_cursor: cursors.at(-1), current_cursor: cursors.at(-1)}}});
const jobReplacement = (job: string, next: number | null, cursor: number, more = false) => ({type: "snapshot", tool: "haepari", source: "haepari.job-events",
  data: {type: "resync", job_id: job, schema: "haepari.observer/v1", cursor,
    events: {events: [], more, next_cursor: next, current_cursor: cursor + 5}}});
const jobEnd = (job: string) => ({type: "event", tool: "haepari", source: "haepari.job-events", data: {type: "end", job_id: job, reason: "finished"}});
const jobState = (state: string) => ({type: "snapshot", tool: "haepari", source: "haepari.job-events", state});

type Golden = {cases: {name: string; streams: {name: string; changes: Record<string, unknown>[]; job?: Record<string, unknown>[]}[]}[]};
const golden = JSON.parse(readFileSync(join(import.meta.dir, "../../test/acceptance/resources/testdata/watch-frames.json"), "utf8")) as Golden;
const expectations: Record<string, Record<string, {connection: string; banner: boolean; resynced: boolean; batches: number; open: number}>> = {
  "fresh-subscribe": {fresh: {connection: "live", banner: false, resynced: false, batches: 1, open: 1}},
  "fresh-after-restart": {fresh: {connection: "live", banner: false, resynced: false, batches: 1, open: 1}},
  "established-rotate-epoch": {established: {connection: "live", banner: false, resynced: true, batches: 2, open: 1}},
  "in-place-outage": {outage: {connection: "live", banner: false, resynced: false, batches: 2, open: 1}},
  "hidden-then-visible": {rebuild: {connection: "live", banner: false, resynced: false, batches: 2, open: 1}},
  "visible-during-wait-outage": {
    open: {connection: "live", banner: false, resynced: false, batches: 3, open: 1},
    "fresh-during-outage": {connection: "outage", banner: false, resynced: false, batches: 0, open: 1},
    "fresh-after-recovery": {connection: "live", banner: false, resynced: false, batches: 1, open: 1},
  },
  "job-subscription": {job: {connection: "live", banner: false, resynced: false, batches: 1, open: 1}},
  "job-purge-replacement": {job: {connection: "live", banner: false, resynced: false, batches: 1, open: 1}},
  "quarantine-after-current": {quarantine: {connection: "incompatibleOpen", banner: false, resynced: false, batches: 1, open: 1}},
  "live-loss-unavailable": {loss: {connection: "waiting", banner: false, resynced: false, batches: 1, open: 0}},
  "live-loss-incompatible": {loss: {connection: "incompatibleClosed", banner: false, resynced: false, batches: 1, open: 0}},
};

test("every golden Watch sequence replays to its expected transitions and banner", async () => {
  expect(golden.cases.map(c => c.name).sort()).toEqual(Object.keys(expectations).sort());
  for (const replay of golden.cases) {
    for (const stream of replay.streams) {
      const expected = expectations[replay.name]![stream.name]!;
      const label = `${replay.name}/${stream.name}`;
      const h = harness();
      const job = stream.job?.length ? "job-manual" : undefined;
      if (job) h.watch.select(job);
      await h.start();
      expect(h.stream.input.job, label).toBe(job);
      let banners = 0;
      for (const frame of stream.changes) {
        const real = JSON.parse(JSON.stringify(frame).replace('"<s>"', '"sub-1"')) as Record<string, unknown>;
        // Space currents past the 2 s storm guard so each runs its batch at once.
        if (real.state === "current") await h.advance(2_000);
        if (replay.name === "hidden-then-visible" && frame.cursor_present === false) {
          h.watch.visibility(false);
          h.watch.visibility(true);
        }
        await h.push(real);
        if (h.state.resyncing) banners++;
      }
      for (const frame of stream.job ?? []) await h.push(frame);
      const state = h.state;
      expect({connection: state.connection as string, banner: state.resyncing, resynced: state.resyncedAt !== undefined, batches: h.batches(), open: h.open()}, label)
        .toEqual(expected);
      // The quarantine's own leading resync shows the banner until incompatible clears it (rv1 N2).
      expect(banners, label).toBe(replay.name === "established-rotate-epoch" || replay.name === "quarantine-after-current" ? 1 : 0);
      if (replay.name === "hidden-then-visible") expect(h.focusSent, label).toEqual([["sub-1", "hidden"], ["sub-1", "visible"]]);
      else expect(h.focusSent, label).toEqual([]);
      if (replay.name === "job-subscription") {
        expect(state.job, label).toMatchObject({id: "job-manual", ended: true, resynced: false});
        expect([...state.job!.log.events.keys()].sort((a, b) => a - b), label).toEqual([5, 6, 8]);
      }
      if (replay.name === "job-purge-replacement") {
        expect(state.job, label).toMatchObject({id: "job-manual", ended: false, resynced: true});
        expect(state.job!.log.events.size, label).toBe(0);
      }
      if (replay.name === "quarantine-after-current") expect(state.sections.resources.rows, label).toEqual([]);
      if (replay.name.startsWith("live-loss")) expect(h.released, label).toBe(1);
      if (replay.name === "live-loss-unavailable") expect(h.timers.pending(), label).toEqual([1_000]);
      if (replay.name === "live-loss-incompatible") expect(h.timers.pending(), label).toEqual([]);
      if (stream.name === "fresh-during-outage") expect(composeArea("usable", state), label).toBe("unavailable");
      h.watch.dispose();
    }
  }
});

test("fresh ready→resync→current: no banner, one batch, no reopen", async () => {
  const h = harness();
  await h.start();
  expect(h.watches).toBe(1);
  expect(h.stream.input).toEqual({tool: "haepari", focus: "visible"});
  await h.push(ready, resync);
  expect(h.state.resyncing).toBe(false);
  await h.push(current);
  expect(h.state).toMatchObject({connection: "live", resyncing: false});
  expect(h.invokes.map(invoke => invoke.operation)).toEqual(["resources.list", "jobs.list", "locks.list"]);
  expect(h.invokes.every(invoke => invoke.cls === "list")).toBe(true);
  expect(h.streams).toHaveLength(1);
  expect(h.focusSent).toEqual([]);
  expect(h.state.sections.resources).toMatchObject({status: "ready", observedAt: observed_at, stale: false});
});

test("established current→resync→current: banner, then one full batch on the same stream", async () => {
  const h = harness();
  h.watch.select("job-manual");
  await h.start();
  await h.push(ready, resync, current);
  const first = h.invokes.length;
  await h.advance(5_000);
  await h.push(resync);
  expect(h.state.resyncing).toBe(true);
  expect(h.invokes.length).toBe(first);
  await h.push(current);
  expect(h.invokes.slice(first).map(invoke => invoke.operation)).toEqual(["resources.list", "jobs.list", "locks.list", "inspect"]);
  expect(h.state.resyncing).toBe(false);
  expect(h.state.resyncedAt).toBeDefined();
  expect(h.streams).toHaveLength(1);
  // The badge stays until the next re-read.
  await h.advance(5_000);
  await h.push(current);
  expect(h.state.resyncedAt).toBeUndefined();
});

test("selecting a job reopens fresh and its baseline resync shows no banner", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.advance(3_000);
  h.watch.select("job-manual");
  await settle();
  expect(h.streams).toHaveLength(2);
  expect(h.streams[0]!.closed).toBe(true);
  expect(h.stream.input).toEqual({tool: "haepari", job: "job-manual", focus: "visible"});
  await h.push(ready, resync, current);
  expect(h.state.resyncing).toBe(false);
  expect(h.states.some(state => state.resyncing)).toBe(false);
  h.watch.select("bad id with spaces");
  await settle();
  expect(h.streams).toHaveLength(2);
});

test("an in-place outage keeps the stream; the next current resumes live with one batch", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.advance(3_000);
  await h.push(outage);
  expect(h.state.connection).toBe("outage");
  expect(h.area()).toBe("unavailable");
  expect(h.state.sections.resources).toMatchObject({stale: true, rows: [expect.anything()]});
  expect(h.healthChecks).toBe(1);
  await h.advance(60_000);
  expect(h.streams).toHaveLength(1);
  expect(h.open()).toBe(1);
  const before = h.batches();
  await h.push(current);
  expect(h.state.connection).toBe("live");
  expect(h.batches()).toBe(before + 1);
});

test("quarantine keeps the stream without a timed reopen; a later resync/current resumes live", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.advance(3_000);
  await h.push(resync, quarantine);
  // rv1 N2: the quarantine's leading resync leaves no banner and no pending resync.
  expect(h.state).toMatchObject({connection: "incompatibleOpen", resyncing: false});
  expect(h.state.sections.jobs.rows).toEqual([]);
  expect(h.area()).toBe("incompatible");
  expect(h.healthChecks).toBe(1);
  await h.advance(120_000);
  expect(h.streams).toHaveLength(1);
  expect(h.timers.pending()).toEqual([]);
  await h.push(current);
  expect(h.state.connection).toBe("live");
  expect(h.state.resyncedAt).toBeUndefined();
  await h.advance(3_000);
  await h.push(resync, current);
  expect(h.state.connection).toBe("live");
  expect(h.state.resyncedAt).toBeDefined();
});

test("a live loss between a tool resync and its current clears the banner on close", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.advance(3_000);
  await h.push(resync);
  expect(h.state.resyncing).toBe(true);
  await h.push(lost("unavailable"));
  expect(h.state).toMatchObject({connection: "waiting", resyncing: false});
  expect(h.stream.closed).toBe(true);
});

test("visibility return in outage or quarantine reopens fresh instead of sending Focus visible (rv1 N3)", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.advance(3_000);
  await h.push(outage);
  h.watch.visibility(false);
  await settle();
  expect(h.focusSent).toEqual([["sub-1", "hidden"]]);
  const batches = h.batches();
  h.watch.visibility(true);
  await settle();
  expect(h.focusSent).toEqual([["sub-1", "hidden"]]);
  expect(h.streams).toHaveLength(2);
  expect(h.streams[0]!.closed).toBe(true);
  await h.push(ready, resync, {...outage});
  expect(h.state.connection).toBe("outage");
  expect(h.batches()).toBe(batches);
  h.watch.visibility(true);
  await settle();
  await h.push(ready, resync, current);
  expect(h.state.connection).toBe("live");
  expect(h.batches()).toBe(batches + 1);

  await h.advance(3_000);
  await h.push(resync, quarantine);
  h.watch.visibility(true);
  await settle();
  expect(h.streams).toHaveLength(4);
  await h.push(ready, resync, quarantine);
  expect(h.state.connection).toBe("incompatibleOpen");
});

test("visibility return in a stop state or a closed incompatible fetches health first", async () => {
  for (const stop of ["absent", "incompatible"] as const) {
    const h = harness({health: stop});
    await h.start();
    expect(h.streams).toHaveLength(0);
    h.watch.visibility(true);
    await settle();
    expect(h.healthChecks).toBe(1);
    expect(h.streams).toHaveLength(0);
    await h.health(stop);
    expect(h.streams).toHaveLength(0);
    await h.health("usable");
    expect(h.streams).toHaveLength(1);
  }
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.push(lost("incompatible"));
  expect(h.state.connection).toBe("incompatibleClosed");
  expect(h.state.sections.resources.rows).toEqual([]);
  await h.advance(120_000);
  expect(h.streams).toHaveLength(1);
  const checks = h.healthChecks;
  h.watch.visibility(true);
  await settle();
  expect(h.healthChecks).toBe(checks + 1);
  expect(h.streams).toHaveLength(1);
  await h.health("unavailable");
  expect(h.streams).toHaveLength(2);
  await h.push(ready, resync, current);
  expect(h.state.connection).toBe("live");
});

test("a binding_lost/unavailable loss reopens at 1, 2, 5, 15 and 15 s", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.push(lost("unavailable"));
  expect(h.state.connection).toBe("waiting");
  expect(h.area()).toBe("unavailable");
  expect(h.state.sections.resources.stale).toBe(true);
  const gaps: number[] = [];
  let last = h.timers.now();
  for (let i = 0; i < 5; i++) {
    const count = h.streams.length;
    while (h.streams.length === count) await h.advance(500);
    gaps.push(h.timers.now() - last);
    last = h.timers.now();
    await h.push(ready, resync, lost("unavailable"));
  }
  expect(gaps).toEqual([1_000, 2_000, 5_000, 15_000, 15_000]);
  expect(h.healthChecks).toBe(1);
  // A current resets the backoff.
  const count = h.streams.length;
  while (h.streams.length === count) await h.advance(500);
  await h.push(ready, resync, current, lost("unavailable"));
  const reopened = h.timers.now();
  while (h.streams.length === count + 1) await h.advance(500);
  expect(h.timers.now() - reopened).toBe(1_000);
});

test("a stream end or transport error backs off, reconnects and goes live (rv1 F2)", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  await h.end();
  expect(h.state.connection).toBe("waiting");
  await h.advance(1_000);
  expect(h.streams).toHaveLength(2);
  await h.push(ready, resync, current);
  expect(h.state.connection).toBe("live");
  h.stream.controller!.error(new Error("reset"));
  await settle();
  expect(h.state.connection).toBe("waiting");
  await h.advance(1_000);
  expect(h.streams).toHaveLength(3);
});

test("503, 409, 429 and 400 opens", async () => {
  const unavailable = harness();
  unavailable.statuses.push(503);
  await unavailable.start();
  expect(unavailable.state.connection).toBe("waiting");
  await unavailable.advance(1_000);
  expect(unavailable.streams).toHaveLength(2);

  const incompatible = harness();
  incompatible.statuses.push(409);
  await incompatible.start();
  expect(incompatible.state.connection).toBe("incompatibleClosed");
  await incompatible.advance(120_000);
  expect(incompatible.streams).toHaveLength(1);

  const busy = harness();
  busy.statuses.push(429, 429, 429);
  await busy.start();
  expect(busy.state.connection).toBe("busy");
  expect(composeArea("usable", busy.state)).toBe("busy");
  await busy.advance(4_999);
  expect(busy.streams).toHaveLength(1);
  await busy.advance(1);
  expect(busy.streams).toHaveLength(2);
  await busy.advance(15_000);
  expect(busy.streams).toHaveLength(3);
  await busy.advance(15_000);
  expect(busy.streams).toHaveLength(4);

  const badJob = harness();
  badJob.watch.select("job-manual");
  badJob.statuses.push(400);
  await badJob.start();
  expect(badJob.state).toMatchObject({jobUnavailable: true, job: undefined, connection: "connecting"});
  expect(badJob.stream.input).toEqual({tool: "haepari", focus: "visible"});

  for (const [status, failure] of [[400, "unavailable"], [401, "unavailable"], [403, "denied"]] as const) {
    const refused = harness();
    refused.statuses.push(status);
    await refused.start();
    expect(refused.state).toMatchObject({connection: "idle", failure});
    expect(composeArea("usable", refused.state)).toBe(failure);
    await refused.advance(120_000);
    expect(refused.streams).toHaveLength(1);
  }
});

test("a stop state aborts the stream and every timer; transient health still opens (rv1 F8)", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current, lost("unavailable"));
  expect(h.timers.pending().length).toBeGreaterThan(0);
  await h.health("disabled");
  expect(h.state.connection).toBe("idle");
  expect(h.timers.pending()).toEqual([]);
  await h.advance(120_000);
  expect(h.streams).toHaveLength(1);

  const live = harness();
  await live.start();
  await live.push(ready, resync, current);
  await live.health("remoteHidden");
  expect(live.stream.closed).toBe(true);
  expect(live.released).toBe(1);

  for (const transient of ["unavailable", "busy"] as const) {
    const t = harness({health: transient});
    await t.start();
    expect(t.streams).toHaveLength(1);
    expect(composeArea(transient, t.state)).toBe(transient);
    await t.push(ready, resync, current);
    expect(composeArea(transient, t.state)).toBe("ready");
  }
});

test("hidden pages get nothing; visible sends Focus and its current gives one batch (rv1 F12)", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current);
  const batches = h.batches();
  h.setFocus("hidden");
  h.watch.visibility(false);
  await h.advance(600_000);
  expect(h.batches()).toBe(batches);
  h.setFocus("visible");
  h.watch.visibility(true);
  await settle();
  expect(h.focusSent).toEqual([["sub-1", "hidden"], ["sub-1", "visible"]]);
  await h.push(current);
  expect(h.batches()).toBe(batches + 1);
  expect(h.streams).toHaveLength(1);
});

test("no polling: ten fake minutes with an open Watch and no frames produce zero Invokes", async () => {
  const h = harness();
  h.watch.select("job-manual");
  await settle();
  const before = h.invokes.length;
  await h.start();
  await h.push(ready);
  await h.advance(600_000);
  expect(h.invokes.length).toBe(before);
  expect(h.streams).toHaveLength(1);
  expect(h.timers.pending()).toEqual([]);
});

test("storm guard: a current after every batch gives at most one batch per 2 s", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync);
  for (let t = 0; t < 60_000; t += 100) {
    await h.push(current);
    await h.timers.advance(100);
  }
  const starts = h.invokes.filter(invoke => invoke.operation === "resources.list").map(invoke => invoke.at);
  expect(starts.length).toBeGreaterThanOrEqual(25);
  expect(starts.length).toBeLessThanOrEqual(31);
  for (let i = 1; i < starts.length; i++) expect(starts[i]! - starts[i - 1]!).toBeGreaterThanOrEqual(2_000);
  expect(h.timers.pending().length).toBeLessThanOrEqual(1);
  expect(new Set(h.invokes.map(invoke => invoke.operation)).size).toBe(3);
  for (const invoke of h.invokes) expect(reads).toContain(invoke.operation);
});

test("job snapshots backfill from next_cursor while more, at most four pages, with a gap row", async () => {
  const pages: [number, string | undefined][] = [];
  const h = harness({answer: invoke => {
    if (invoke.operation !== "events") return undefined;
    const after = Number(invoke.args.query!.after);
    pages.push([after, invoke.args.query!.limit]);
    return Response.json({state: "current", observed_at,
      data: {events: [{cursor: after + 1, kind: "progress"}, {cursor: after + 2, kind: "progress"}], more: true, next_cursor: after + 2, current_cursor: 100}});
  }});
  h.watch.select("job-manual");
  await h.start();
  await h.push(ready, resync, current, jobSnapshot("job-manual", 6, true, [5, 6]));
  expect(pages).toEqual([[6, "1000"], [8, "1000"], [10, "1000"], [12, "1000"]]);
  expect(h.invokes.filter(invoke => invoke.operation === "events").every(invoke => invoke.cls === "backfill")).toBe(true);
  const rows = eventRows(h.state.job!.log);
  expect(rows.map(row => row.kind === "gap" ? `gap${row.gap.after}-${row.gap.before}` : row.event.cursor))
    .toEqual([5, 6, 7, 8, 9, 10, 11, 12, 13, 14, "gap14-100"]);
  // Live records arriving meanwhile dedupe by cursor.
  await h.push(jobPage("job-manual", [14, 15]));
  expect([...h.state.job!.log.events.keys()].filter(cursor => cursor === 14)).toHaveLength(1);
  expect(h.state.job!.log.events.has(15)).toBe(true);
  // A record for another job is dropped.
  await h.push(jobPage("job-other", [99]));
  expect(h.state.job!.log.events.has(99)).toBe(false);
  // end is terminal and does not reopen.
  await h.push(jobEnd("job-manual"));
  expect(h.state.job!.ended).toBe(true);
  await h.advance(60_000);
  expect(h.streams).toHaveLength(1);
});

test("a snapshot without more still backfills once from next_cursor (architecture §15.2.3)", async () => {
  const h = harness();
  h.watch.select("job-manual");
  await h.start();
  await h.push(ready, resync, current, jobSnapshot("job-manual", 6, false, [5, 6]));
  expect(h.invokes.filter(invoke => invoke.operation === "events").map(invoke => invoke.args)).toEqual([
    {params: {id: "job-manual"}, query: {after: "6", limit: "1000"}},
  ]);
  expect(eventRows(h.state.job!.log).some(row => row.kind === "gap")).toBe(false);
});

test("a replacement clears events and backfills from next_cursor, falling back to cursor", async () => {
  const h = harness();
  h.watch.select("job-manual");
  await h.start();
  await h.push(ready, resync, current, jobSnapshot("job-manual", 6, false, [5, 6]));
  expect(h.state.job!.log.events.size).toBe(2);
  await h.push(jobReplacement("job-manual", 9, 9));
  expect(h.state.job).toMatchObject({resynced: true});
  expect(h.state.job!.log.events.size).toBe(0);
  await h.push(jobReplacement("job-manual", null, 12));
  const afters = h.invokes.filter(invoke => invoke.operation === "events").map(invoke => invoke.args.query!.after);
  expect(afters).toEqual(["6", "9", "12"]);
});

test("a rebuild snapshot after visibility return merges and backfills (TE-F3.4)", async () => {
  const h = harness();
  h.watch.select("job-manual");
  await h.start();
  await h.push(ready, resync, current, jobSnapshot("job-manual", 6, false, [5, 6]));
  h.watch.visibility(false);
  h.watch.visibility(true);
  await settle();
  await h.push(current, jobSnapshot("job-manual", 9, false, [8, 9]));
  expect([...h.state.job!.log.events.keys()].sort((a, b) => a - b)).toEqual([5, 6, 8, 9]);
  expect(h.invokes.filter(invoke => invoke.operation === "events").map(invoke => invoke.args.query!.after)).toEqual(["6", "9"]);
});

test("a newer snapshot cancels a running backfill", async () => {
  const held: ((response: Response) => void)[] = [];
  const h = harness({answer: invoke => invoke.operation === "events"
    ? new Promise<Response>(resolve => held.push(resolve)) : undefined});
  h.watch.select("job-manual");
  await h.start();
  await h.push(ready, resync, current, jobSnapshot("job-manual", 6, true, [6]));
  expect(held).toHaveLength(1);
  await h.push(jobSnapshot("job-manual", 20, true, [20]));
  expect(held).toHaveLength(2);
  held[0]!(Response.json({state: "current", observed_at, data: {events: [{cursor: 7, kind: "stale"}], more: false, next_cursor: 7, current_cursor: 7}}));
  await settle();
  expect(h.state.job!.log.events.has(7)).toBe(false);
  held[1]!(Response.json({state: "current", observed_at, data: {events: [{cursor: 21, kind: "progress"}], more: false, next_cursor: 21, current_cursor: 21}}));
  await settle();
  expect(h.state.job!.log.events.has(21)).toBe(true);
});

test("selection generations drop stale inspect results and frames (rv1 F9a)", async () => {
  const held = new Map<string, (response: Response) => void>();
  const h = harness({answer: invoke => invoke.operation === "inspect"
    ? new Promise<Response>(resolve => held.set(invoke.args.params!.id!, resolve)) : undefined});
  h.watch.select("job-a");
  h.watch.select("job-b");
  await h.start();
  held.get("job-a")!(Response.json({state: "current", observed_at, data: jobDoc("job-a", "running")}));
  await settle();
  expect(h.state.job).toMatchObject({id: "job-b", status: "loading"});
  held.get("job-b")!(Response.json({state: "current", observed_at, data: jobDoc("job-b", "queued")}));
  await settle();
  expect(h.state.job).toMatchObject({id: "job-b", status: "ready", detail: {receipt: {job_id: "job-b"}}});
  await h.push(ready, resync, current, jobSnapshot("job-a", 6, false, [6]));
  expect(h.state.job!.log.events.size).toBe(0);
});

test("job stream states and inspect failures set the job panel", async () => {
  const h = harness({answer: invoke => invoke.operation === "inspect"
    ? Response.json({code: "RESULT_UNAVAILABLE", class: "empty"}, {status: 404}) : undefined});
  h.watch.select("job-manual");
  await h.start();
  expect(h.state.job!.status).toBe("resultGone");
  const s = harness();
  s.watch.select("job-manual");
  await s.start();
  await s.push(ready, resync, current, jobSnapshot("job-manual", 6, false, [6]));
  await s.push(jobState("busy"));
  expect(s.state.job!.queued).toBe(true);
  await s.push(jobState("unavailable"));
  expect(s.state.job).toMatchObject({stale: true});
  expect(s.state.job!.log.events.size).toBe(1);
  await s.push(jobState("target_missing"));
  expect(s.state.job!.status).toBe("targetMissing");
  await s.push(jobSnapshot("job-manual", 2 ** 53, false));
  expect(s.state.job!.status).toBe("incompatible");
  expect(s.streams).toHaveLength(1);
});

test("more pages append, close on re-read, stop at five and report cursor failures", async () => {
  let pageAnswer: (cursor: string) => Response = cursor => Response.json({state: "current", observed_at,
    data: {jobs: [jobDoc(`job-${cursor}`, "running")]}, page: {next_cursor: `${cursor}+`}});
  const h = harness({answer: invoke => {
    if (invoke.operation !== "jobs.list") return undefined;
    const cursor = invoke.args.query!.cursor;
    return cursor ? pageAnswer(cursor) : Response.json({state: "current", observed_at, data: {jobs: [jobDoc("job-1", "running")]}, page: {next_cursor: "p"}});
  }});
  await h.start();
  await h.push(ready, resync, current);
  for (let i = 0; i < 5; i++) await h.watch.more("jobs");
  expect(h.state.sections.jobs).toMatchObject({pages: 5, limit: true, next: undefined});
  expect(h.state.sections.jobs.rows).toHaveLength(6);
  expect(h.state.notice).toBe("pageLimit");
  await h.watch.more("jobs");
  expect(h.state.sections.jobs.pages).toBe(5);
  const last = h.invokes.filter(invoke => invoke.cls === "backfill").map(invoke => invoke.args.query);
  expect(last[1]).toEqual({limit: "100", active: "1", cursor: "p+"});
  await h.advance(3_000);
  await h.push(current);
  expect(h.state.notice).toBe("pagesClosed");
  expect(h.state.sections.jobs.rows).toHaveLength(1);
  pageAnswer = () => Response.json({code: "cursor_unavailable", class: "unavailable"}, {status: 503});
  await h.watch.more("jobs");
  expect(h.state.notice).toBe("cursorUnavailable");
  expect(h.state.sections.jobs.rows).toHaveLength(1);
  pageAnswer = () => Response.json({code: "cursor_invalid", class: "refresh"}, {status: 400});
  await h.watch.more("jobs");
  expect(h.state.notice).toBe("cursorReset");
  expect(h.state.sections.jobs).toMatchObject({pages: 0, next: "p", status: "ready"});
});

test("unmount releases the Watch handle and stops timers", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync, current, lost("unavailable"));
  h.watch.dispose();
  expect(h.timers.pending()).toEqual([]);
  expect(h.released).toBe(1);
  await h.advance(60_000);
  expect(h.streams).toHaveLength(1);
});

test("E26-FB-003: stopAll aborts queued reads before releasing the Watch slot", async () => {
  const timers = fakeTimers();
  const started: string[] = [];
  const queue = createCockpitInvokeQueue(async (_op, input) => {
    const operation = (input as {operation: string}).operation;
    started.push(operation);
    return new Promise<Response>(() => {});
  }, {timers});
  let streamController: ReadableStreamDefaultController<Uint8Array> | undefined;
  const request = (async (operation: string) => {
    if (operation === "Focus") return new Response(null, {status: 204});
    const body = new ReadableStream<Uint8Array>({start(controller) { streamController = controller; }});
    return new Response(body, {headers: {"Content-Type": "application/x-ndjson"}});
  }) as unknown as Parameters<typeof createResourcesClient>[1];
  const watch = new ResourcesWatch({
    client: createResourcesClient(queue, request), queue, timers, focus: () => "visible",
    checkHealth: () => {}, update: () => {},
  });
  watch.setHealth("usable", 1);
  await settle();
  streamController!.enqueue(encoder.encode(JSON.stringify(ready) + "\n"));
  streamController!.enqueue(encoder.encode(JSON.stringify(resync) + "\n"));
  streamController!.enqueue(encoder.encode(JSON.stringify(current) + "\n"));
  await settle();
  // With one open Watch, 1 list read is in-flight and 2 are queued.
  expect(started).toHaveLength(1);
  expect(queue.stats().queued).toBe(2);
  // Stopping via health transition must abort queued reads BEFORE releasing the watch slot,
  // so no queued read starts during stopAll.
  watch.setHealth("disabled", 2);
  await settle();
  expect(started).toHaveLength(1);
  expect(queue.stats().queued).toBe(0);
  watch.dispose();
});

test("E26-FB-007: more:true with omitted page surfaces cursorUnavailable, clears on refresh, and beats pageLimit on page 5", async () => {
  // Page 1 saturated: rows still render and cursorUnavailable notice surfaces;
  // a later refresh with a valid cursor or more:false clears cursorUnavailable.
  let saturated = true;
  const page1 = harness({answer: invoke => invoke.operation === "resources.list"
    ? Response.json({state: "current", observed_at, data: {resources: [resourceDoc], more: saturated},
      ...(saturated ? {} : {})}) : undefined});
  await page1.start();
  await page1.push(ready, resync, current);
  expect(page1.state.sections.resources).toMatchObject({status: "ready", rows: [resourceDoc]});
  expect(page1.state.sections.resources.next).toBeUndefined();
  expect(page1.state.notice).toBe("cursorUnavailable");
  // Refreshing a different section (jobs filter toggle) must not clear resources' saturation notice.
  page1.watch.toggleAll();
  await page1.advance(0);
  expect(page1.state.notice).toBe("cursorUnavailable");
  saturated = false;
  await page1.advance(3_000);
  await page1.push(current);
  expect(page1.state.notice).toBeUndefined();
  page1.watch.dispose();

  // Saturation on the 5th appended page reports cursorUnavailable rather than pageLimit.
  let step = 0;
  const page5 = harness({answer: invoke => {
    if (invoke.operation !== "jobs.list") return undefined;
    if (!invoke.args.query?.cursor) {
      return Response.json({state: "current", observed_at, data: {jobs: [jobDoc("job-0", "running")], more: true}, page: {next_cursor: "p1"}});
    }
    step++;
    if (step < 5) {
      return Response.json({state: "current", observed_at, data: {jobs: [jobDoc(`job-${step}`, "running")], more: true}, page: {next_cursor: `p${step + 1}`}});
    }
    return Response.json({state: "current", observed_at, data: {jobs: [jobDoc("job-5", "running")], more: true}});
  }});
  await page5.start();
  await page5.push(ready, resync, current);
  expect(page5.state.notice).toBeUndefined();
  for (let i = 0; i < 5; i++) await page5.watch.more("jobs");
  expect(page5.state.sections.jobs.rows).toHaveLength(6);
  expect(page5.state.sections.jobs.pages).toBe(5);
  expect(page5.state.sections.jobs.limit).toBe(false);
  expect(page5.state.sections.jobs.next).toBeUndefined();
  expect(page5.state.notice).toBe("cursorUnavailable");
  page5.watch.dispose();
});
