import {expect, test} from "bun:test";
import {readFileSync} from "node:fs";
import {join} from "node:path";
import {createCockpitInvokeQueue, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import type {CockpitFocus} from "./platform/library-transport";
import {
  contentDoc, ContentF001, ContentText, failure, fakeTimers, findingsPage2, inspectionB, ReceiptA, ReceiptB, result, RunA, RunB, RunC,
  RunsCursor, runsPage, statusA, statusB,
} from "../browser/reviews-fixture";
import {createReviewsClient} from "./reviews-client";
import {composeReviewsArea, type ReviewsHealth} from "./reviews-model";
import {contentLines, contentByteLimit, contentLineLimit, ReviewsWatch, type ReviewsState} from "./reviews-watch";

const RunConfig = "r_0190f000-0000-7000-8000-0000000000e4";
const RunSecurity = "r_0190f000-0000-7000-8000-0000000000e8";
const RunUnavailable = "r_0190f000-0000-7000-8000-0000000000e7";
const encoder = new TextEncoder();
const settle = async () => {
  for (let i = 0; i < 8; i++) await new Promise(resolve => setTimeout(resolve, 0));
};

type Stream = {input: Record<string, unknown>; signal: AbortSignal; controller?: ReadableStreamDefaultController<Uint8Array>; closed: boolean};
type Invoke = {cls: InvokeClass; operation: string; cli: Record<string, unknown>; at: number};
type Answer = (invoke: Invoke) => Response | Promise<Response> | undefined;

function inspection(run: string, receipt: string) {
  return {...inspectionB, run_id: run, publication_receipt: receipt};
}

function fallback(invoke: Invoke): Response {
  const cli = invoke.cli;
  switch (invoke.operation) {
    case "runs list": return cli.Cursor ? result(runsPage([{run_id: "r_0190f000-0000-7000-8000-0000000000d1", run_state: "cancelled"}], 0), {next: null})
      : result(runsPage(), {next: RunsCursor});
    case "status":
      switch (cli.RunID) {
        case RunA: return result(statusA("running"));
        case RunB: return result(statusB);
        case RunConfig: return failure(502, "configuration_rejected", "fix_request");
        case RunSecurity: return failure(502, "security_rejected", "operator_repair");
        case RunUnavailable: return failure(502, "artifact_unavailable", "unavailable");
        default: return result({...statusA("running"), run_id: cli.RunID});
      }
    case "inspect": return cli.Cursor
      ? result({...inspection(cli.RunID as string, cli.PublicationReceipt as string), findings: findingsPage2.findings}, {next: null})
      : result(inspection(cli.RunID as string, cli.PublicationReceipt as string), {next: "findings-2"});
    case "findings": return result(findingsPage2, {next: null});
    default: return result(contentDoc(ContentText.slice(0, 64), 0, 64));
  }
}

/** A ReviewsWatch over the real client, a recording queue, fake timers and fake streams. */
function harness({health = "usable" as ReviewsHealth, answer, local = true}: {health?: ReviewsHealth; answer?: Answer; local?: boolean} = {}) {
  const timers = fakeTimers();
  const streams: Stream[] = [];
  const statuses: (number | {status: number; body?: unknown})[] = [];
  const focusSent: [string, CockpitFocus][] = [];
  const invokes: Invoke[] = [];
  const opened: number[] = [];
  let watches = 0, released = 0, healthChecks = 0, focus: CockpitFocus = "visible", generation = 0, inFlight = 0, maxInFlight = 0;
  const queue: CockpitInvokeQueue = {
    async invoke(cls, input, signal) {
      signal.throwIfAborted();
      const {operation, cli} = input as unknown as {operation: string; cli: Record<string, unknown>};
      const invoke = {cls, operation, cli, at: timers.now()};
      invokes.push(invoke);
      inFlight++;
      maxInFlight = Math.max(maxInFlight, inFlight);
      try {
        let response = await (answer?.(invoke) ?? fallback(invoke));
        if (!local) response = Response.json({...(await response.json()), local_ingress: false}, {status: response.status});
        signal.throwIfAborted();
        return response;
      } finally {
        inFlight--;
      }
    },
    watchOpened() {
      watches++;
      return () => { released++; };
    },
    stats: () => ({inFlight, maxInFlight, queued: 0, budgetRetries: 0}),
  };
  const request = (async (operation: string, input: Record<string, unknown>, signal: AbortSignal) => {
    if (operation === "Focus") {
      focusSent.push([input.subscription as string, input.focus as CockpitFocus]);
      return new Response(null, {status: 204});
    }
    const stream: Stream = {input, signal, closed: false};
    streams.push(stream);
    opened.push(timers.now());
    const next = statuses.shift() ?? 200;
    const status = typeof next === "number" ? next : next.status;
    const bodyJson = typeof next === "number" ? {code: "x"} : (next.body ?? {code: "x"});
    if (status !== 200) return Response.json(bodyJson, {status});
    const body = new ReadableStream<Uint8Array>({start(controller) { stream.controller = controller; }});
    signal.addEventListener("abort", () => { stream.closed = true; });
    return new Response(body, {headers: {"Content-Type": "application/x-ndjson"}});
  }) as unknown as Parameters<typeof createReviewsClient>[1];
  const states: ReviewsState[] = [];
  const watch = new ReviewsWatch({client: createReviewsClient(queue, request), queue, timers, focus: () => focus,
    checkHealth: () => { healthChecks++; }, update: state => states.push(state)});
  const h = {
    timers, streams, statuses, focusSent, invokes, states, watch, opened,
    get state() { return watch.snapshot; },
    get watches() { return watches; },
    get released() { return released; },
    get healthChecks() { return healthChecks; },
    get maxInFlight() { return maxInFlight; },
    get stream() { return streams.at(-1)!; },
    open: () => streams.filter(stream => !stream.closed).length,
    ops: (from = 0) => invokes.slice(from).map(invoke => invoke.operation),
    setFocus(value: CockpitFocus) { focus = value; },
    async health(value: ReviewsHealth) {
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
    area: () => composeReviewsArea("selected", "usable", {connection: watch.snapshot.connection, failure: watch.snapshot.failure,
      target: watch.snapshot.target, incompatible: watch.snapshot.incompatible, sawFrame: watch.snapshot.sawFrame,
      empty: watch.snapshot.runs.rows.length === 0}),
  };
  return Object.assign(h, {
    async start(run?: string) {
      watch.setWorkspace("w1");
      if (run) watch.select(run);
      await h.health(health);
      await settle();
    },
  });
}

const ready = {type: "ready", subscription: "sub-1"};
const resync = {type: "resync", tool: "mulgae"};
const runs = (data: unknown = runsPage(), state = "current") =>
  ({type: "snapshot", tool: "mulgae", source: "mulgae.runs", state, cursor: "c1", data, observed_at: "2026-12-10T00:00:06Z"});
const lost = (state: "unavailable" | "incompatible") =>
  ({type: "snapshot", tool: "mulgae", source: "mulgae.runs", state, error: {code: "binding_lost", class: state, retryable: false}});
const pollUnavailable = {type: "snapshot", tool: "mulgae", source: "mulgae.runs", state: "unavailable",
  error: {code: "artifact_unavailable", class: "unavailable", retryable: true}};
const status = (data: unknown, state = "current", observed_at = "2026-12-10T00:00:07Z") =>
  ({type: "snapshot", tool: "mulgae", source: "mulgae.status", state, data, observed_at});
const statusError = (state: string, code: string, action: string) =>
  ({type: "snapshot", tool: "mulgae", source: "mulgae.status", state, error: {code, class: action, retryable: false}});
const terminal = (source: "mulgae.inspect" | "mulgae.findings") => ({type: "event", tool: "mulgae", source, state: "current", data: {}});

type GoldenStream = {name: string; runs: Record<string, unknown>[]; status?: Record<string, unknown>[]; terminal?: Record<string, unknown>[]};
type Golden = {cases: {name: string; streams: GoldenStream[]}[]};
const golden = JSON.parse(readFileSync(join(import.meta.dir, "../../test/acceptance/reviews/testdata/watch-frames.json"), "utf8")) as Golden;
type Expected = {connection: string; rows: number; banners: number; resynced: boolean; open: number; run?: string; panel?: string;
  code?: string; inspects?: number; timers?: number[]};
const expectations: Record<string, Record<string, Expected>> = {
  "fresh-subscribe": {fresh: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1}},
  "runs-outage-recovery": {outage: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1}},
  "runs-empty": {empty: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1}},
  "runs-quarantine": {quarantine: {connection: "incompatibleOpen", rows: 0, banners: 1, resynced: false, open: 1}},
  "status-gate-terminal": {
    local: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunA, panel: "live", inspects: 1},
    remote: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunA, panel: "live", inspects: 1},
    gated: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunB, panel: "live", inspects: 1},
  },
  "late-terminal": {late: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunA, panel: "live", inspects: 1}},
  "visibility-terminal": {rebuild: {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunA, panel: "live", inspects: 1}},
  "per-run-outcomes": {
    "run-config": {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunConfig, panel: "unavailable", code: "configuration_rejected", inspects: 0},
    "run-security": {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunSecurity, panel: "unavailable", code: "security_rejected", inspects: 0},
    "run-unavailable": {connection: "live", rows: 3, banners: 0, resynced: false, open: 1, run: RunUnavailable, panel: "unavailable", code: "artifact_unavailable", inspects: 0},
  },
  "registration-resync": {epoch: {connection: "live", rows: 3, banners: 1, resynced: true, open: 1}},
  "live-loss-unavailable": {loss: {connection: "waiting", rows: 3, banners: 0, resynced: false, open: 0, timers: [1000]}},
  "live-loss-incompatible": {loss: {connection: "incompatibleClosed", rows: 0, banners: 0, resynced: false, open: 0, timers: []}},
};

test("every golden Watch sequence replays to its expected transitions, including terminal events", async () => {
  expect(golden.cases.map(c => c.name).sort()).toEqual(Object.keys(expectations).sort());
  for (const replay of golden.cases) {
    expect(replay.streams.map(s => s.name).sort(), replay.name).toEqual(Object.keys(expectations[replay.name]!).sort());
    for (const stream of replay.streams) {
      const expected = expectations[replay.name]![stream.name]!;
      const label = `${replay.name}/${stream.name}`;
      const h = harness({local: stream.name !== "remote" && stream.name !== "late" && stream.name !== "rebuild"});
      await h.start(expected.run);
      expect(h.stream.input, label).toEqual({tool: "mulgae", workspace: "w1", ...(expected.run ? {review: expected.run} : {}), focus: "visible"});
      let banners = 0;
      const real = (frame: Record<string, unknown>) => JSON.parse(JSON.stringify(frame).replace('"<s>"', '"sub-1"')) as Record<string, unknown>;
      for (const frame of [...stream.runs, ...stream.status ?? [], ...stream.terminal ?? []]) {
        await h.push(real(frame));
        if (h.state.resyncing) banners++;
      }
      const state = h.state;
      expect({connection: state.connection as string, rows: state.runs.rows.length, banners, resynced: state.resyncedAt !== undefined, open: h.open()},
        label).toEqual({connection: expected.connection, rows: expected.rows, banners: expected.banners, resynced: expected.resynced, open: expected.open});
      if (expected.run) {
        expect(state.panel?.state, label).toBe(expected.panel as never);
        expect(state.panel?.code, label).toBe(expected.code);
        expect(h.ops().filter(op => op === "inspect").length, label).toBe(expected.inspects!);
        expect(h.ops().filter(op => op === "status").length, label).toBe(1);
      } else {
        expect(h.invokes, label).toEqual([]);
      }
      if (stream.status?.some(frame => frame.state === "busy")) expect(h.states.some(s => s.panel?.state === "busy"), label).toBe(true);
      if (expected.run === RunA) expect(state.panel?.status?.publication_receipt, label).toBe(ReceiptA);
      if (expected.timers) {
        expect(h.timers.pending(), label).toEqual(expected.timers);
        expect(h.released, label).toBe(1);
      }
      // No golden sequence sends Focus: the Watch body carried it.
      expect(h.focusSent, label).toEqual([]);
      h.watch.dispose();
    }
  }
});

test("a resync before the first current is a baseline; after it, a banner then a badge", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, resync);
  expect(h.state.resyncing).toBe(false);
  await h.push(runs());
  expect(h.state).toMatchObject({connection: "live", resyncing: false, resyncedAt: undefined});
  await h.push(resync);
  expect(h.state.resyncing).toBe(true);
  await h.push(runs());
  expect(h.state.resyncing).toBe(false);
  expect(h.state.resyncedAt).toBeDefined();
  // The badge stays until the next current.
  await h.push(runs(runsPage([statusB])));
  expect(h.state.resyncedAt).toBeUndefined();
  expect(h.streams).toHaveLength(1);
  expect(h.invokes).toEqual([]);
});

test("binding_lost per class, distinct from a poll unavailable", async () => {
  const outage = harness();
  await outage.start();
  await outage.push(ready, runs(), pollUnavailable);
  expect(outage.state).toMatchObject({connection: "outage", runs: {stale: true}});
  expect(outage.open()).toBe(1);
  expect(outage.healthChecks).toBe(1);
  expect(outage.area()).toBe("unavailable");

  const waiting = harness();
  await waiting.start();
  await waiting.push(ready, runs(), lost("unavailable"));
  expect(waiting.state).toMatchObject({connection: "waiting", runs: {stale: true}});
  expect(waiting.state.runs.rows).toHaveLength(3);
  expect(waiting.open()).toBe(0);
  expect(waiting.released).toBe(1);
  expect(waiting.healthChecks).toBe(1);
  expect(waiting.timers.pending()).toEqual([1000]);

  const closed = harness();
  await closed.start();
  await closed.push(ready, runs(), lost("incompatible"));
  expect(closed.state).toMatchObject({connection: "incompatibleClosed", runs: {rows: []}});
  expect(closed.open()).toBe(0);
  expect(closed.timers.pending()).toEqual([]);
  expect(closed.area()).toBe("incompatible");
});

test("reopens follow the backoff and the sliding 4-per-60 s limiter: 1, 3, 8, 23, 61, 76, 91, 106 s (rv2 D3)", async () => {
  const h = harness();
  await h.start();
  const start = h.timers.now();
  // Every open answers 503 at once, so each reopen is automatic.
  h.statuses.push(...Array(20).fill(503));
  await h.end();
  await h.advance(110_000);
  const reopens = h.opened.slice(1).map(at => (at - start) / 1000);
  expect(reopens.slice(0, 8)).toEqual([1, 3, 8, 23, 61, 76, 91, 106]);
  for (let i = 4; i < reopens.length; i++) expect(reopens[i]! - reopens[i - 4]!).toBeGreaterThanOrEqual(60);
  expect(h.invokes).toEqual([]);
});

test("open refusals: 503 waits, 409 distinguishes reattach_required from incompatible, 429 is busy at 5 then 15 s, 400/401/403 stop", async () => {
  const unavailable = harness();
  unavailable.statuses.push(503);
  await unavailable.start();
  expect(unavailable.state.connection).toBe("waiting");
  expect(unavailable.timers.pending()).toEqual([1000]);

  // E26-FB-008: 409 reattach_required maps to Workspace targetMissing, not Mulgae incompatible.
  const reattach = harness();
  reattach.statuses.push({status: 409, body: {code: "reattach_required", class: "target_missing", retryable: false}});
  await reattach.start();
  expect(reattach.state).toMatchObject({connection: "idle", target: "targetMissing", incompatible: false, sawFrame: true});
  expect(reattach.area()).toBe("targetMissing");
  expect(reattach.timers.pending()).toEqual([]);

  // Delayed runs-list page-2 response after Watch 409 reattach_required must not
  // repopulate the cleared run list or clear targetMissing.
  let resolvePage2!: (res: Response) => void;
  let sawPage2Cursor: string | undefined;
  const page2Promise = new Promise<Response>(resolve => { resolvePage2 = resolve; });
  const latePage = harness({
    answer: invoke => {
      if (invoke.operation !== "runs list") return undefined;
      if (invoke.cli.Cursor === RunsCursor) {
        sawPage2Cursor = invoke.cli.Cursor;
        return page2Promise;
      }
      return result(runsPage(), {next: RunsCursor});
    },
  });
  await latePage.start();
  await latePage.push(ready, runs(runsPage()));
  latePage.watch.moreRuns();
  await settle();
  expect(sawPage2Cursor).toBe(RunsCursor);
  expect(latePage.ops()).toEqual(["runs list", "runs list"]);
  // Stream drops and reopens with 409 reattach_required while page-2 is in flight.
  latePage.statuses.push({status: 409, body: {code: "reattach_required", class: "target_missing", retryable: false}});
  await latePage.end();
  await latePage.advance(1000);
  expect(latePage.state).toMatchObject({connection: "idle", target: "targetMissing", runs: {rows: [], extra: []}});
  resolvePage2(result(runsPage([{kind: "status_read", run_id: "r_0190f000-0000-7000-8000-0000000000d1", run_state: "cancelled"}], 0), {next: null}));
  await settle();
  expect(latePage.state).toMatchObject({connection: "idle", target: "targetMissing", runs: {rows: [], extra: []}});
  expect(latePage.area()).toBe("targetMissing");

  const incompatible = harness();
  incompatible.statuses.push({status: 409, body: {code: "incompatible", class: "incompatible", retryable: false}});
  await incompatible.start();
  expect(incompatible.state.connection).toBe("incompatibleClosed");
  expect(incompatible.area()).toBe("incompatible");
  expect(incompatible.timers.pending()).toEqual([]);

  const plainConflict = harness();
  plainConflict.statuses.push(409);
  await plainConflict.start();
  expect(plainConflict.state.connection).toBe("incompatibleClosed");
  expect(plainConflict.area()).toBe("incompatible");

  const busy = harness();
  busy.statuses.push(429, 429);
  await busy.start();
  expect(busy.state.connection).toBe("busy");
  expect(busy.area()).toBe("busy");
  expect(busy.timers.pending()).toEqual([5000]);
  await busy.advance(5000);
  expect(busy.timers.pending()).toEqual([15000]);

  for (const [code, failure] of [[400, "unavailable"], [401, "denied"], [403, "denied"]] as const) {
    const h = harness();
    h.statuses.push(code);
    await h.start();
    expect(h.state, String(code)).toMatchObject({connection: "idle", failure});
    expect(h.area(), String(code)).toBe(failure);
    expect(h.timers.pending(), String(code)).toEqual([]);
  }
});

test("visibility rows of §1.5.2", async () => {
  // Open states send Focus only.
  const live = harness();
  await live.start();
  await live.push(ready, runs());
  live.setFocus("hidden");
  live.watch.visibility(false);
  live.setFocus("visible");
  live.watch.visibility(true);
  await live.advance(0);
  expect(live.focusSent).toEqual([["sub-1", "hidden"], ["sub-1", "visible"]]);
  expect(live.streams).toHaveLength(1);
  expect(live.healthChecks).toBe(0);

  // waiting: reopen now, and a health check.
  const waiting = harness();
  await waiting.start();
  await waiting.push(ready, runs(), lost("unavailable"));
  const checks = waiting.healthChecks;
  waiting.watch.visibility(true);
  await waiting.advance(0);
  expect(waiting.streams).toHaveLength(2);
  expect(waiting.state.connection).toBe("connecting");
  expect(waiting.healthChecks).toBe(checks + 1);

  // incompatible (closed): health first; no open while health stays incompatible.
  const closed = harness();
  await closed.start();
  await closed.push(ready, runs(), lost("incompatible"));
  closed.watch.visibility(true);
  await closed.advance(0);
  expect(closed.streams).toHaveLength(1);
  expect(closed.healthChecks).toBe(2);
  await closed.health("incompatible");
  expect(closed.streams).toHaveLength(1);
  await closed.health("usable");
  expect(closed.streams).toHaveLength(2);

  // A stop state closes everything; visibility asks health and opens only on usable.
  const stopped = harness();
  await stopped.start();
  await stopped.push(ready, runs());
  await stopped.health("unregistered");
  expect(stopped.state.connection).toBe("idle");
  expect(stopped.open()).toBe(0);
  expect(stopped.released).toBe(1);
  stopped.watch.visibility(true);
  expect(stopped.streams).toHaveLength(1);
  await stopped.health("absent");
  expect(stopped.streams).toHaveLength(1);
  await stopped.health("busy");
  expect(stopped.streams).toHaveLength(2);

  // A failed idle (403) re-fetches health first, too.
  const denied = harness();
  denied.statuses.push(403);
  await denied.start();
  denied.watch.visibility(true);
  expect(denied.streams).toHaveLength(1);
  expect(denied.healthChecks).toBe(1);
});

test("a selection change closes before it reopens, aborts the old generation, and costs one status", async () => {
  let release: (() => void) | undefined;
  const h = harness({answer: invoke => invoke.operation === "status" && invoke.cli.RunID === RunA
    ? new Promise<Response>(resolve => { release = () => resolve(result(statusA("running"))); }) : undefined});
  await h.start();
  await h.push(ready, runs());
  h.watch.select(RunA);
  await h.advance(0);
  expect(h.streams[0]!.closed).toBe(true);
  expect(h.streams).toHaveLength(2);
  expect(h.stream.input).toEqual({tool: "mulgae", workspace: "w1", review: RunA, focus: "visible"});
  h.watch.select(RunB);
  await h.advance(0);
  release!();
  await h.advance(0);
  expect(h.streams.slice(0, 2).every(stream => stream.closed)).toBe(true);
  expect(h.open()).toBe(1);
  expect(h.state.panel).toMatchObject({run: RunB, status: {run_id: RunB}});
  expect(h.watches).toBe(3);
  expect(h.released).toBe(2);
  expect(h.ops()).toEqual(["status", "status", "inspect"]);
  h.watch.select(undefined);
  await h.advance(0);
  expect(h.stream.input).toEqual({tool: "mulgae", workspace: "w1", focus: "visible"});
  expect(h.state.panel).toBeUndefined();
});

test("status frames: gate busy, merge by observed_at, terminal receipt inspects once", async () => {
  const h = harness();
  await h.start(RunA);
  await h.push(ready, runs(), status(statusA("running")), status(undefined, "busy"));
  expect(h.state.panel?.state).toBe("busy");
  expect(h.state.panel?.status?.run_state).toBe("running");
  await h.push(status(statusA("running"), "current", "2026-12-10T00:00:08Z"));
  expect(h.state.panel?.state).toBe("live");
  // An older status is ignored.
  await h.push(status(statusA("completed"), "current", "2026-12-10T00:00:01Z"));
  expect(h.state.panel?.status?.run_state).toBe("running");
  expect(h.ops()).toEqual(["status"]);
  await h.push(status(statusA("completed"), "current", "2026-12-10T00:00:09Z"), terminal("mulgae.inspect"), terminal("mulgae.findings"));
  expect(h.ops()).toEqual(["status", "inspect"]);
  expect(h.invokes[1]!.cli).toEqual({RunID: RunA, PublicationReceipt: ReceiptA});
  expect(h.state.panel).toMatchObject({receipt: ReceiptA, findingsPages: 1, findingsNext: "findings-2"});
  expect(h.state.panel!.findings.map(finding => finding.id)).toEqual(["F001", "F002", "F003"]);
  await h.push(status(statusA("completed"), "current", "2026-12-10T00:00:19Z"), terminal("mulgae.inspect"));
  expect(h.ops()).toEqual(["status", "inspect"]);
});

test("per-run outcomes and Invoke failures share one panel classification", async () => {
  const cases: [Record<string, unknown>, string, string | undefined][] = [
    [statusError("target_missing", "run_not_found", "target_missing"), "runMissing", "run_not_found"],
    [statusError("unavailable", "security_rejected", "fix_request"), "unavailable", "security_rejected"],
    [statusError("unavailable", "receipt_mismatch", "refresh"), "refresh", "receipt_mismatch"],
    [statusError("unavailable", "denied", "denied"), "denied", "denied"],
    [statusError("empty", "gone", "empty"), "resultGone", "gone"],
    [statusError("unavailable", "interrupted", "retry"), "unavailable", "interrupted"],
    [statusError("unavailable", "repair", "operator_repair"), "unavailable", "repair"],
    [statusError("target_incompatible", "not_project", "target_incompatible"), "unavailable", "not_project"],
  ];
  for (const [frame, panel, code] of cases) {
    const h = harness();
    await h.start(RunA);
    await h.push(ready, runs(), status(statusA("running")), frame);
    expect(h.state.panel?.state, JSON.stringify(frame)).toBe(panel as never);
    expect(h.state.panel?.code, JSON.stringify(frame)).toBe(code);
    const invoke = harness({answer: invoke => invoke.operation === "status"
      ? failure(502, (frame.error as {code: string}).code, (frame.error as {class: string}).class) : undefined});
    await invoke.start(RunA);
    expect(invoke.state.panel?.state, `invoke ${JSON.stringify(frame)}`).toBe(panel as never);
  }
  const incompatible = harness();
  await incompatible.start(RunA);
  await incompatible.push(ready, runs(), statusError("incompatible", "x", "incompatible"));
  expect(incompatible.area()).toBe("incompatible");
});

test("refresh from the refresh panel issues one status only on 다시 읽기; cadence never retries", async () => {
  const h = harness();
  await h.start(RunA);
  await h.push(ready, runs(), statusError("unavailable", "receipt_mismatch", "refresh"));
  expect(h.state.panel?.state).toBe("refresh");
  await h.advance(120_000);
  expect(h.ops()).toEqual(["status"]);
  h.watch.refresh();
  await h.advance(0);
  expect(h.ops()).toEqual(["status", "status"]);
  expect(h.state.panel?.state).toBe("live");

  let cadence = true;
  const c = harness({answer: invoke => invoke.cli.Cursor && cadence
    ? Response.json({code: "mulgae_cadence", class: "unavailable"}, {status: 429, headers: {"Retry-After": "12"}}) : undefined});
  await c.start();
  await c.push(ready, runs());
  await c.watch.moreRuns();
  expect(c.state).toMatchObject({notice: "cadence"});
  expect(c.state.cadenceUntil).toBe(c.timers.now() + 12_000);
  const count = c.invokes.length;
  await c.watch.moreRuns();
  await c.advance(11_000);
  expect(c.state.cadenceUntil).toBeDefined();
  await c.advance(2_000);
  expect(c.state.cadenceUntil).toBeUndefined();
  expect(c.state.notice).toBeUndefined();
  expect(c.invokes.length).toBe(count);
  cadence = false;
  await c.watch.moreRuns();
  expect(c.invokes.length).toBeGreaterThan(count);
});

test("runs pagination: probe, append, listChanged, noMore, page limit, pages dropped", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, runs());
  await h.watch.moreRuns();
  expect(h.invokes.map(invoke => [invoke.cls, invoke.operation, invoke.cli])).toEqual([
    ["list", "runs list", {Limit: 20}], ["backfill", "runs list", {Limit: 20, Cursor: RunsCursor}]]);
  expect(h.state.runs).toMatchObject({pages: 1, noMore: true, extraOmitted: 0});
  expect(h.state.runs.extra.map(row => row.run_id)).toEqual(["r_0190f000-0000-7000-8000-0000000000d1"]);
  expect(h.state.notice).toBe("noMore");
  await h.watch.moreRuns();
  expect(h.invokes).toHaveLength(2);
  // A page-1 change drops appended pages.
  await h.push(runs(runsPage([statusB])));
  expect(h.state.runs).toMatchObject({pages: 0, extra: [], noMore: false});
  expect(h.state.notice).toBe("pagesClosed");

  const changed = harness({answer: invoke => invoke.operation === "runs list" && !invoke.cli.Cursor ? result(runsPage([statusB]), {next: "x"}) : undefined});
  await changed.start();
  await changed.push(ready, runs());
  await changed.watch.moreRuns();
  expect(changed.ops()).toEqual(["runs list"]);
  expect(changed.state.notice).toBe("listChanged");

  let page = 0;
  const limited = harness({answer: invoke => invoke.operation === "runs list" && invoke.cli.Cursor
    ? result(runsPage([{run_id: `r_page_${++page}`}], 1), {next: `cursor-${page}`}) : undefined});
  await limited.start();
  await limited.push(ready, runs());
  for (let i = 0; i < 7; i++) await limited.watch.moreRuns();
  expect(limited.state.runs).toMatchObject({pages: 5, limit: true, extraOmitted: 5});
  expect(limited.state.notice).toBe("pageLimit");
  expect(limited.ops().filter(op => op === "runs list")).toHaveLength(6);

  const resynced = harness();
  await resynced.start();
  await resynced.push(ready, runs());
  await resynced.watch.moreRuns();
  await resynced.push(resync);
  expect(resynced.state.runs.pages).toBe(0);
});

test("findings pagination deduplicates by id and stops at 10 pages", async () => {
  let page = 0;
  const h = harness({answer: invoke => invoke.operation === "inspect" && invoke.cli.Cursor
    ? result({...inspection(RunB, ReceiptB), findings: [{id: "F003"}, {id: `F1${++page}`}], returned_count: 2, finding_count: 40}, {next: `f-${page}`}) : undefined});
  await h.start(RunB);
  await h.push(ready, runs());
  expect(h.state.panel).toMatchObject({receipt: ReceiptB, findingsPages: 1});
  for (let i = 0; i < 12; i++) await h.watch.moreFindings();
  expect(h.state.panel).toMatchObject({findingsPages: 10, findingsLimit: true, findingsNext: null, findingsNotice: "pageLimit"});
  expect(h.state.panel!.findings.map(finding => finding.id).filter(id => id === "F003")).toHaveLength(1);
  const paged = h.invokes.filter(invoke => invoke.operation === "inspect" && invoke.cli.Cursor !== undefined);
  expect(paged).toHaveLength(9);
  expect(paged[0]!.cli).toEqual({RunID: RunB, Cursor: "findings-2", PublicationReceipt: ReceiptB});
});

test("content reads run only on Mac-local ingress and continue with the first part's digest", async () => {
  const remote = harness({local: false});
  await remote.start(RunB);
  await remote.push(ready, runs());
  expect(remote.state.localIngress).toBe(false);
  await remote.watch.readContent({kind: "finding", finding: "F001"});
  expect(remote.ops()).toEqual(["status", "inspect"]);
  expect(remote.state.content).toBeUndefined();

  let second = contentDoc(ContentText.slice(64), 64, null);
  const h = harness({answer: invoke => invoke.cli.Offset === 64 ? result(second) : undefined});
  await h.start(RunB);
  await h.push(ready, runs());
  expect(h.state.localIngress).toBe(true);
  await h.watch.readContent({kind: "finding", finding: "F001"});
  expect(h.state.content).toMatchObject({state: "live", next: 64, sha256: ContentF001});
  await h.watch.continueContent();
  expect(h.invokes.at(-1)!.cli).toEqual({RunID: RunB, FindingID: "F001", PublicationReceipt: ReceiptB, Offset: 64, ContentSHA256: ContentF001});
  expect(h.state.content).toMatchObject({state: "live", next: null});
  expect(h.state.content!.lines.join("\n")).not.toMatch(/\.mulgae\/|mulgae:\/\//iu);
  // A continuation with another digest is never appended.
  second = contentDoc("other", 64, null, {content_sha256: "sha256:" + "0".repeat(64)});
  await h.watch.readContent({kind: "role", role: "security"});
  await h.watch.continueContent();
  expect(h.state.content).toMatchObject({state: "refresh", next: null});
  expect(h.state.content!.raw).not.toContain("other");
  // Content is cleared by a resync and by a selection change.
  await h.watch.readContent({kind: "requirement", requirement: "REQ-1"});
  expect(h.invokes.at(-1)!.cli).toEqual({RunID: RunB, PublicationReceipt: ReceiptB, Requirement: "REQ-1"});
  expect(h.state.content).toBeDefined();
  await h.push(resync);
  expect(h.state.content).toBeUndefined();
  await h.push(runs());
  await h.watch.readContent({kind: "finding", finding: "F002"});
  expect(h.state.content).toBeDefined();
  h.watch.select(RunC);
  expect(h.state.content).toBeUndefined();
});

test("content lines are filtered first, then bounded at 4,000 lines or 256 KiB", () => {
  const many = contentLines(Array.from({length: 4100}, (_, i) => `line ${i}`).join("\n"));
  expect(many).toMatchObject({limited: true});
  expect(many.lines).toHaveLength(contentLineLimit);
  const wide = contentLines("x".repeat(contentByteLimit + 10));
  expect(wide.limited).toBe(true);
  expect(new TextEncoder().encode(wide.lines.join("\n")).length).toBeLessThanOrEqual(contentByteLimit);
  const multi = contentLines("é".repeat(contentByteLimit));
  expect(multi.lines[0]!.includes("�")).toBe(false);
  expect(contentLines("a\r\nb .mulgae/x\nmulgae://y").lines).toEqual(["a", "b [숨김]", "[숨김]"]);
  // U+FEFF is both a format character and JS whitespace (rv1 N1).
  expect(contentLines("a .mulgae\ufeff/x now\nmulgae:\ufeff//y").lines).toEqual(["a [숨김] now", "[숨김]"]);
});

test("no timer calls Invoke and an idle tab costs nothing over 65 s", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, runs());
  await h.advance(65_000);
  expect(h.invokes).toEqual([]);
  expect(h.healthChecks).toBe(0);
  const waiting = harness();
  await waiting.start(RunA);
  const count = waiting.invokes.length;
  await waiting.push(ready, runs(), lost("unavailable"));
  await waiting.advance(120_000);
  expect(waiting.invokes.length).toBe(count);
});

test("with a Watch open the real queue keeps one Invoke in flight", async () => {
  const timers = fakeTimers();
  let inFlight = 0, max = 0;
  const pending: (() => void)[] = [];
  const request = (async (operation: string, input: {operation?: string; cli?: Record<string, unknown>}) => {
    if (operation === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
    if (operation === "Focus") return new Response(null, {status: 204});
    inFlight++;
    max = Math.max(max, inFlight);
    await new Promise<void>(resolve => pending.push(resolve));
    inFlight--;
    return input.operation === "status" ? result(statusB) : fallback({cls: "inspect", operation: input.operation!, cli: input.cli!, at: 0});
  }) as never;
  const queue = createCockpitInvokeQueue(request, timers);
  const watch = new ReviewsWatch({client: createReviewsClient(queue, request), queue, timers, focus: () => "visible", checkHealth: () => {},
    update: () => {}});
  watch.setWorkspace("w1");
  watch.setHealth("usable", 1);
  watch.select(RunB);
  void watch.moreRuns();
  for (let i = 0; i < 10 && pending.length > 0; i++) {
    await settle();
    pending.shift()?.();
    await settle();
  }
  expect(max).toBe(1);
  expect(queue.stats().maxInFlight).toBe(1);
  watch.dispose();
});

test("a scripted session issues exactly the predicted Invokes", async () => {
  const h = harness();
  await h.start();
  await h.push(ready, runs());
  h.watch.select(RunB);
  await h.advance(0);
  await h.push(ready, runs(), status(statusB));
  await h.watch.moreFindings();
  await h.watch.readContent({kind: "finding", finding: "F001"});
  await h.watch.moreRuns();
  h.watch.select(undefined);
  await h.advance(0);
  await h.advance(65_000);
  expect(h.invokes.map(invoke => [invoke.cls, invoke.operation])).toEqual([
    ["inspect", "status"], ["inspect", "inspect"], ["backfill", "inspect"], ["inspect", "read-finding"], ["list", "runs list"], ["backfill", "runs list"]]);
});

/**
 * The production per-tab queue over a request that, like fetch, rejects on
 * abort. Invoke answers wait for release(); Watch streams take pushed frames.
 */
function realQueue() {
  const timers = fakeTimers();
  type Sent = {workspace: unknown; operation: string; cli: Record<string, unknown>; signal: AbortSignal; release(response?: Response): void};
  const sent: Sent[] = [];
  const streams: {signal: AbortSignal; controller?: ReadableStreamDefaultController<Uint8Array>}[] = [];
  const request = (async (operation: string, input: {workspace?: string; operation?: string; cli?: Record<string, unknown>}, signal: AbortSignal) => {
    if (operation === "Focus") return new Response(null, {status: 204});
    if (operation === "Watch") {
      const stream: (typeof streams)[number] = {signal};
      streams.push(stream);
      return new Response(new ReadableStream<Uint8Array>({start(controller) { stream.controller = controller; }}),
        {headers: {"Content-Type": "application/x-ndjson"}});
    }
    return await new Promise<Response>((resolve, reject) => {
      const invoke = {workspace: input.workspace, operation: input.operation!, cli: input.cli!, signal,
        release: (response?: Response) => resolve(response ?? fallback({cls: "inspect", operation: input.operation!, cli: input.cli!, at: 0}))};
      sent.push(invoke);
      signal.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError")), {once: true});
    });
  }) as never;
  const queue = createCockpitInvokeQueue(request, timers);
  return {
    timers, sent, streams, queue,
    ops: () => sent.map(invoke => invoke.operation),
    /** What one keyed WorkspaceReviews instance does on mount (ReviewsView keys it by Workspace). */
    mount(workspace: string) {
      const watch = new ReviewsWatch({client: createReviewsClient(queue, request), queue, timers, focus: () => "visible",
        checkHealth: () => {}, update: () => {}});
      watch.setWorkspace(workspace);
      watch.setHealth("usable", 1);
      return watch;
    },
    async push(...frames: Record<string, unknown>[]) {
      for (const frame of frames) {
        streams.at(-1)!.controller!.enqueue(encoder.encode(JSON.stringify(frame) + "\n"));
        await settle();
      }
    },
  };
}

test("leaving a Workspace (the keyed remount) aborts its queued and in-flight reads and frees the queue", async () => {
  // A Workspace change or unmount disposes the old instance; the next Workspace mounts a new one.
  const q = realQueue();
  const old = q.mount("w1");
  await settle();
  old.select(RunA);
  await settle();
  let settled = "pending";
  void old.moreRuns().then(() => { settled = "resolved"; }, () => { settled = "rejected"; });
  await settle();
  // One Invoke in flight while a Watch is open; "더 보기" waits behind it.
  expect(q.ops()).toEqual(["status"]);
  expect(q.queue.stats()).toMatchObject({inFlight: 1, queued: 1});
  old.dispose();
  await settle();
  expect(q.sent[0]!.signal.aborted).toBe(true);
  expect(q.streams.every(stream => stream.signal.aborted)).toBe(true);
  expect(q.queue.stats()).toMatchObject({inFlight: 0, queued: 0});
  expect(settled).toBe("resolved");
  const next = q.mount("w2");
  await settle();
  next.select(RunB);
  await settle();
  // The old Workspace sends nothing more, and the new one is not held behind it.
  expect(q.sent.map(invoke => [invoke.workspace, invoke.operation])).toEqual([["w1", "status"], ["w2", "status"]]);
  next.dispose();
});

test("a stop state aborts in-flight reads; usable health reads the receipt again", async () => {
  const q = realQueue();
  const watch = q.mount("w1");
  await settle();
  watch.select(RunB);
  await settle();
  q.sent[0]!.release();
  await settle();
  expect(q.ops()).toEqual(["status", "inspect"]);
  expect(watch.snapshot.panel).toMatchObject({receipt: ReceiptB, inspecting: true});
  void watch.readContent({kind: "finding", finding: "F001"});
  await settle();
  expect(watch.snapshot.content?.state).toBe("loading");
  expect(q.queue.stats()).toMatchObject({inFlight: 1, queued: 1});
  watch.setHealth("disabled", 2);
  await settle();
  expect(q.sent[1]!.signal.aborted).toBe(true);
  // The queued content read is never sent, and nothing stays loading.
  expect(q.ops()).toEqual(["status", "inspect"]);
  expect(watch.snapshot).toMatchObject({connection: "idle", panel: {inspecting: false}});
  expect(watch.snapshot.content).toBeUndefined();
  watch.setHealth("usable", 3);
  await settle();
  await q.push(ready, runs(), status(statusB));
  expect(q.ops()).toEqual(["status", "inspect", "inspect"]);
  q.sent[2]!.release();
  await settle();
  expect(watch.snapshot.panel).toMatchObject({state: "live", receipt: ReceiptB, inspecting: false, findingsPages: 1});
  expect(watch.snapshot.panel?.inspection).toBeDefined();
  watch.dispose();
});

test("an aborted 더 보기 resolves instead of rejecting", async () => {
  const q = realQueue();
  const watch = q.mount("w1");
  await settle();
  let settled = "pending";
  void watch.moreRuns().then(() => { settled = "resolved"; }, () => { settled = "rejected"; });
  await settle();
  expect(q.ops()).toEqual(["runs list"]);
  watch.select(RunA);
  await settle();
  expect(q.sent[0]!.signal.aborted).toBe(true);
  expect(settled).toBe("resolved");
  watch.dispose();
});

test("a cursor page that was loading when page 1 changed is dropped with pagesClosed", async () => {
  let release: (() => void) | undefined;
  const h = harness({answer: invoke => invoke.operation === "runs list" && invoke.cli.Cursor
    ? new Promise<Response>(resolve => { release = () => resolve(result(runsPage([{run_id: "r_0190f000-0000-7000-8000-0000000000d1",
      run_state: "cancelled"}], 0), {next: "c3"})); }) : undefined});
  await h.start();
  await h.push(ready, runs());
  const more = h.watch.moreRuns();
  await settle();
  expect(h.ops()).toEqual(["runs list", "runs list"]);
  await h.push(runs(runsPage([statusB])));
  release!();
  await more;
  expect(h.state.runs).toMatchObject({extra: [], pages: 0, next: undefined, noMore: false, limit: false});
  expect(h.state.runs.rows.map(row => row.run_id)).toEqual([RunB]);
  expect(h.state.notice).toBe("pagesClosed");
  // The next press starts again from page 1.
  await h.watch.moreRuns();
  expect(h.ops()).toEqual(["runs list", "runs list", "runs list"]);
});

test("a failed inspect stays visible and the next trigger reads it once more", async () => {
  let fail = true;
  const h = harness({answer: invoke => invoke.operation === "inspect" && fail ? failure(502, "artifact_unavailable", "unavailable") : undefined});
  await h.start(RunB);
  expect(h.ops()).toEqual(["status", "inspect"]);
  expect(h.state.panel).toMatchObject({state: "unavailable", code: "artifact_unavailable", inspecting: false});
  // "다시 읽기": the fresh Watch replays the status, which reads the receipt once; a second failure shows again.
  h.watch.refresh();
  await h.advance(0);
  await h.push(ready, runs(), status(statusB));
  expect(h.ops()).toEqual(["status", "inspect", "inspect"]);
  expect(h.state.panel).toMatchObject({state: "unavailable", code: "artifact_unavailable", inspecting: false});
  expect(h.state.panel?.inspection).toBeUndefined();
  fail = false;
  await h.push(terminal("mulgae.inspect"));
  expect(h.ops()).toEqual(["status", "inspect", "inspect", "inspect"]);
  expect(h.state.panel?.inspection).toBeDefined();
  // Read once: later frames and events cost nothing.
  await h.push(status(statusB, "current", "2026-12-10T00:00:19Z"), terminal("mulgae.inspect"), terminal("mulgae.findings"));
  expect(h.ops()).toHaveLength(4);
});

test("cold deep-link select before setHealth opens exactly one Watch carrying review without aborting an unselected Watch", async () => {
  const h = harness();
  // Mirrors WorkspaceReviews effect ordering in reviews-view.tsx:
  // setWorkspace, then targetRunId selection before setHealth("usable", generation).
  h.watch.setWorkspace("w1");
  h.watch.select(RunA);
  expect(h.streams).toHaveLength(0);
  await h.health("usable");
  await settle();
  expect(h.streams).toHaveLength(1);
  expect(h.streams[0]!.closed).toBe(false);
  expect(h.streams[0]!.input).toEqual({tool: "mulgae", workspace: "w1", review: RunA, focus: "visible"});
  h.watch.dispose();
});
