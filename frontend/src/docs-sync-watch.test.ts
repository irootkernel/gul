import {expect, test} from "bun:test";
import {createDocsSyncClient} from "./docs-sync-client";
import {DocsSyncWatch, type DocsSyncWatchState} from "./docs-sync-watch";

const refA = "aq:git:worktree:" + "a".repeat(64);
const refB = "aq:git:worktree:" + "b".repeat(64);

async function settle(ms = 80) {
  const steps = Math.max(4, Math.ceil(ms / 15));
  for (let i = 0; i < steps; i++) await new Promise(resolve => setTimeout(resolve, 15));
}

test("DocsSyncWatch handles 400/409/503/incompatible/resync by marking stale or clearing and triggering revalidation", async () => {
  const encoder = new TextEncoder();

  // Case 1: active snapshot -> resync -> 400 marks observations stale/resync, reports unavailable, and triggers revalidation.
  let revalidations = 0;
  let watchCount = 0;
  const states1: DocsSyncWatchState[] = [];
  const client1 = createDocsSyncClient(async method => {
    if (method === "Focus") return new Response(null, {status: 204});
    watchCount++;
    if (watchCount === 1) {
      return new Response(new ReadableStream({
        start(c) {
          c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "s1"}) + "\n"));
          c.enqueue(encoder.encode(JSON.stringify({
            type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: refA,
            state: "current", observed_at: "2026-12-08T00:00:10Z", cursor: "b.1", data: {base: {commit: "c1"}},
          }) + "\n"));
          c.enqueue(encoder.encode(JSON.stringify({type: "resync", tool: "sanho", source: "sanho.status"}) + "\n"));
          c.close();
        },
      }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
    }
    return new Response("polling disabled", {status: 400});
  });
  const watch1 = new DocsSyncWatch(client1, "work", refA, [refA], "focused", state => states1.push(state), () => {
    revalidations++;
  });
  watch1.start();
  await settle();
  watch1.stop();
  expect(watchCount).toBe(2);
  expect(revalidations).toBeGreaterThanOrEqual(2);
  expect(states1.some(s => s.observations.get(refA)?.state === "current")).toBe(true);
  expect(states1.some(s => s.status === "resync" && s.observations.get(refA)?.state === "resync")).toBe(true);
  expect(states1.at(-1)?.status).toBe("unavailable");

  // Case 2: 409 sets incompatible, clears observations, and triggers revalidation.
  let revalidations409 = 0;
  const states2: DocsSyncWatchState[] = [];
  const client2 = createDocsSyncClient(async () => new Response("incompatible", {status: 409}));
  const watch2 = new DocsSyncWatch(client2, "work", refA, [refA], "focused", state => states2.push(state), () => {
    revalidations409++;
  });
  watch2.start();
  await settle();
  watch2.stop();
  expect(revalidations409).toBe(1);
  expect(states2.at(-1)?.status).toBe("incompatible");
  expect(states2.at(-1)?.observations.size).toBe(0);

  // Case 3: incompatible frame clears observations, sets incompatible, and triggers revalidation.
  let revalidationsFrame = 0;
  const states3: DocsSyncWatchState[] = [];
  const client3 = createDocsSyncClient(async method => {
    if (method === "Focus") return new Response(null, {status: 204});
    return new Response(new ReadableStream({
      start(c) {
        c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "s3"}) + "\n"));
        c.enqueue(encoder.encode(JSON.stringify({
          type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: refA,
          state: "current", observed_at: "2026-12-08T00:00:10Z", cursor: "b.1", data: {base: {commit: "c1"}},
        }) + "\n"));
        c.enqueue(encoder.encode(JSON.stringify({type: "incompatible", tool: "sanho", source: "sanho.status"}) + "\n"));
        c.close();
      },
    }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
  });
  const watch3 = new DocsSyncWatch(client3, "work", refA, [refA], "focused", state => states3.push(state), () => {
    revalidationsFrame++;
  });
  watch3.start();
  await settle();
  watch3.stop();
  expect(revalidationsFrame).toBe(1);
  expect(states3.at(-1)?.status).toBe("incompatible");
  expect(states3.at(-1)?.observations.size).toBe(0);
});

test("DocsSyncWatch reconnects after transient transport error without firing onRevalidate and preserves seeded observations", async () => {
  const encoder = new TextEncoder();
  let revalidations = 0;
  let attempts = 0;
  const states: DocsSyncWatchState[] = [];
  const client = createDocsSyncClient(async method => {
    if (method === "Focus") return new Response(null, {status: 204});
    attempts++;
    if (attempts === 1) {
      return new Response(new ReadableStream({
        start(c) {
          c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "s1"}) + "\n"));
          c.enqueue(encoder.encode(JSON.stringify({
            type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: refA,
            state: "current", observed_at: "2026-12-08T00:00:10Z", cursor: "b.1", data: {base: {commit: "c1"}},
          }) + "\n"));
          c.close(); // Plain transport drop (e.g. temporary Gul restart).
        },
      }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
    }
    if (attempts === 2) {
      throw new TypeError("network down");
    }
    return new Response(new ReadableStream({
      start(c) {
        c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "s2"}) + "\n"));
        c.enqueue(encoder.encode(JSON.stringify({
          type: "snapshot", tool: "sanho", source: "sanho.status", worktree_ref: refA,
          state: "current", observed_at: "2026-12-08T00:00:20Z", cursor: "b.2", data: {base: {commit: "c2"}},
        }) + "\n"));
      },
    }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
  });

  const seeded = new Map([[refB, {
    type: "snapshot" as const, ref: refB, state: "current",
    observed_at: "2026-12-08T00:00:05Z", data: {base: {commit: "prior-b"}}, errorCode: "", cursor: "b.0",
  }]]);
  const watch = new DocsSyncWatch(client, "work", refA, [refA, refB], "focused", state => states.push(state), () => {
    revalidations++;
  }, seeded);
  watch.start();
  await settle(1800);
  watch.stop();

  expect(revalidations).toBe(0);
  expect(attempts).toBe(3);
  expect(states.some(s => s.status === "unavailable" && s.observations.get(refA)?.state === "stale")).toBe(true);
  expect(states.at(-1)?.status).toBe("ready");
  expect(states.at(-1)?.observations.get(refA)?.state).toBe("current");
  expect(states.at(-1)?.observations.get(refB)).toBeDefined();
});

test("DocsSyncWatch never hides a resync frame even before the first live snapshot arrives", async () => {
  const encoder = new TextEncoder();
  let revalidations = 0;
  let watchOpens = 0;
  let firstStreamController: ReadableStreamDefaultController<Uint8Array> | undefined;
  const states: DocsSyncWatchState[] = [];
  const client = createDocsSyncClient(async method => {
    if (method === "Focus") return new Response(null, {status: 204});
    watchOpens++;
    const openNo = watchOpens;
    return new Response(new ReadableStream({
      start(c) {
        if (openNo === 1) firstStreamController = c;
        c.enqueue(encoder.encode(JSON.stringify({type: "ready", subscription: "s-" + openNo}) + "\n"));
      },
    }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}});
  });

  const seeded = new Map([[refA, {
    type: "snapshot" as const, ref: refA, state: "current",
    observed_at: "2026-12-08T00:00:05Z", data: {base: {commit: "seeded-a"}}, errorCode: "", cursor: "b.0",
  }]]);
  const watch = new DocsSyncWatch(client, "work", refA, [refA], "focused", state => states.push(state), () => {
    revalidations++;
  }, seeded);
  watch.start();
  await settle();

  // Cursorless stream with no spurious broker resync preserves seeded observations with 0 revalidations.
  expect(watchOpens).toBe(1);
  expect(revalidations).toBe(0);
  expect(states.at(-1)?.status).toBe("ready");
  expect(states.at(-1)?.observations.get(refA)?.state).toBe("current");

  // A real resync arriving BEFORE any live snapshot MUST invalidate, trigger onRevalidate, and reopen once.
  firstStreamController!.enqueue(encoder.encode(JSON.stringify({type: "resync", tool: "sanho", source: "sanho.status"}) + "\n"));
  await settle();
  watch.stop();

  expect(watchOpens).toBe(2);
  expect(revalidations).toBe(1);
  expect(states.some(s => s.status === "resync" && s.observations.get(refA)?.state === "resync")).toBe(true);
});

test("R18: DocsSyncWatch preserves JSON 409 metadata without locked-stream TypeError", async () => {
  const reqId = "22222222-4090-4090-4090-222222222222";
  const states: DocsSyncWatchState[] = [];
  const client = createDocsSyncClient(async () => Response.json(
    {code: "incompatible", class: "incompatible"},
    {status: 409, headers: {"X-Gul-Request-Id": reqId}},
  ));
  const watch = new DocsSyncWatch(client, "work", refA, [refA], "focused", state => states.push(state));
  watch.start();
  await settle();
  watch.stop();
  expect(states.at(-1)?.status).toBe("incompatible");
  expect(states.at(-1)?.error).toEqual({
    operation: "cockpit.Watch",
    status: 409,
    code: "incompatible",
    reason: "incompatible",
    request_id: reqId,
    source: "api",
  });
});
