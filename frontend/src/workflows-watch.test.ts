import {expect, test} from "bun:test";
import type {CockpitRequest} from "./platform/library-transport";
import {createWorkflowsClient} from "./workflows-client";
import {initialWatchState, WorkflowWatch, type WorkflowWatchState} from "./workflows-watch";

const a = "aq:git:worktree:" + "a".repeat(64);
const b = "aq:git:worktree:" + "b".repeat(64);
const c = "aq:git:worktree:" + "c".repeat(64);
const resync = {type: "resync", tool: "podway"};

function inventory(current: string, refs: string[]) {
  return Response.json({workspace: "work", current_worktree_ref: current, local_ingress: true,
    worktrees: refs.map(worktree_ref => ({worktree_ref, branch: "branch"}))});
}

function stream() {
  const encoder = new TextEncoder();
  const {readable, writable} = new TransformStream<Uint8Array>();
  const writer = writable.getWriter();
  return {
    response: new Response(readable, {headers: {"Content-Type": "application/x-ndjson"}}),
    async frame(...frames: object[]) { await writer.write(encoder.encode(frames.map(frame => JSON.stringify(frame) + "\n").join(""))); },
    close: () => writer.close(),
  };
}

function snapshot(ref: string, state: string, cursor?: string) {
  return {type: "snapshot", tool: "podway", worktree_ref: ref, state, cursor, data: {title: state}};
}

async function until(check: () => boolean) {
  for (let i = 0; i < 1000; i++) if (check()) return; else await Bun.sleep(2);
  throw Error("expected Watch update did not arrive");
}

function start(request: CockpitRequest) {
  const states: WorkflowWatchState[] = [];
  const watch = new WorkflowWatch(createWorkflowsClient(request), "work", "focused", state => states.push(state));
  watch.start();
  return {watch, states, state: () => states.at(-1) ?? initialWatchState};
}

test("Watch applies baselines per worktree, forwards Focus, and resumes after row changes and network loss", async () => {
  const first = stream();
  const second = stream();
  const third = stream();
  const watches: {input: unknown; signal: AbortSignal}[] = [];
  const focus: unknown[] = [];
  const {watch, state} = start(async (operation, input, signal) => {
    if (operation === "ListWorktrees") return inventory(b, [a, b]);
    if (operation === "Focus") {
      focus.push(input);
      return new Response(null, {status: 204});
    }
    const i = watches.length;
    watches.push({input, signal});
    return [first, second, third][i]!.response;
  });
  try {
    await until(() => watches.length === 1);
    expect(watches[0]?.input).toEqual({tool: "podway", workspace: "work", review: "", worktree_ref: b, worktree_refs: [a, b], after: "", focus: "focused"});
    await first.frame({type: "ready", subscription: "one"}, snapshot(a, "current", "broker.91"), snapshot(b, "empty"));
    await until(() => state().observations.get(b)?.state === "empty");
    expect(state().observations.get(a)?.state).toBe("current");
    watch.focus("hidden");
    await until(() => focus.length === 2);
    watch.focus("visible");
    await until(() => focus.length === 3);
    expect(focus).toEqual([{subscription: "one", focus: "focused"}, {subscription: "one", focus: "hidden"}, {subscription: "one", focus: "visible"}]);
    watch.select(a);
    await until(() => watches.length === 2);
    expect(watches[0]?.signal.aborted).toBe(true);
    expect(watches[1]?.input).toMatchObject({worktree_ref: a, after: "broker.91", focus: "visible"});
    await second.frame({type: "ready", subscription: "two"}, snapshot(a, "current", "broker.100"));
    await second.close();
    await until(() => watches.length === 3);
    expect(watches[2]?.input).toMatchObject({after: "broker.100"});
  } finally { watch.stop(); }
});

test("a tool-level resync marks every subscribed row and revalidates before reopening with a valid selection", async () => {
  const first = stream();
  const second = stream();
  const listing = Promise.withResolvers<Response>();
  const operations: string[] = [];
  let watches = 0;
  let lists = 0;
  const {watch, state, states} = start(async (op, input) => {
    operations.push(op);
    if (op === "ListWorktrees") {
      if (++lists === 1) return inventory(b, [a, b]);
      return lists === 2 ? listing.promise : inventory(a, [a, c]);
    }
    if (op === "Focus") return new Response(null, {status: 204});
    expect(String(op)).toBe("Watch");
    if (++watches === 1) return first.response;
    expect(input).toMatchObject({after: "", worktree_ref: a, worktree_refs: [a, c]});
    return second.response;
  });
  try {
    await until(() => watches === 1);
    await first.frame({type: "ready", subscription: "one"}, snapshot(a, "current", "broker.10"), snapshot(b, "target_incompatible"));
    await until(() => state().observations.get(b)?.state === "target_incompatible");
    await first.frame(resync);
    await until(() => lists === 2);
    expect(state().observations.get(a)?.state).toBe("resync");
    expect(state().observations.get(b)?.state).toBe("resync");
    expect(watches).toBe(1);
    listing.resolve(inventory(a, [a, c]));
    await until(() => watches === 2);
    expect(operations.filter(op => op !== "Focus")).toEqual(["ListWorktrees", "Watch", "ListWorktrees", "Watch"]);
    await second.frame({type: "ready", subscription: "two"}, resync, snapshot(a, "current"), snapshot(c, "empty"));
    await until(() => state().observations.get(c)?.state === "empty");
    expect(lists).toBe(3);
    expect(watches).toBe(2);
    expect(state().selected).toBe(a);
    expect(state().observations.has(b)).toBe(false);
    expect(states.some(value => value.status === "resync")).toBe(true);
  } finally { watch.stop(); }
});

test("409 and lost attachments require workspace reconnection", async () => {
  for (const status of [409, 403]) {
    let lists = 0;
    let watches = 0;
    const first = stream();
    const {watch, state} = start(async op => {
      if (op === "ListWorktrees") return ++lists === 1 ? inventory(a, [a, b]) : new Response(null, {status});
      if (op === "Focus") return new Response(null, {status: 204});
      watches++;
      return status === 409 ? new Response(null, {status}) : first.response;
    });
    try {
      await until(() => watches === 1);
      if (status !== 409) await first.frame({type: "ready", subscription: "one"}, resync);
      await until(() => state().status === "reattach" && lists === 2);
      expect(watches).toBe(1);
    } finally { watch.stop(); }
  }
});

test("a missing current checkout cannot authorize a surviving sibling", async () => {
  let attempts = 0;
  const {watch, state} = start(async op => {
    if (op === "ListWorktrees") return inventory("", [b]);
    attempts++;
    return new Response(null, {status: 500});
  });
  try {
    await until(() => state().status === "reattach");
    expect(state().selected).toBe("");
    expect(attempts).toBe(0);
  } finally { watch.stop(); }
});

test("a replacement inventory discards a late response from an earlier selection", async () => {
  const late = Promise.withResolvers<Response>();
  const opened = stream();
  let lists = 0;
  let watches = 0;
  const {watch, state} = start(async op => {
    if (op === "ListWorktrees") return ++lists === 1 ? late.promise : inventory(c, [c]);
    if (op === "Focus") return new Response(null, {status: 204});
    watches++;
    return opened.response;
  });
  try {
    await until(() => lists === 1);
    watch.start();
    await until(() => watches === 1);
    await opened.frame({type: "ready", subscription: "two"}, snapshot(c, "current"));
    late.resolve(inventory(a, [a, b]));
    await until(() => state().observations.has(c));
    expect(state().selected).toBe(c);
    expect(state().observations.has(a)).toBe(false);
    expect(watches).toBe(1);
  } finally { watch.stop(); }
});

test("R18: WorkflowWatch handles JSON 409 reattach recovery cleanly and preserves request_id", async () => {
  const reqId = "33333333-4090-4090-4090-333333333333";
  const {watch, state} = start(async op => {
    if (op === "ListWorktrees") return inventory(a, [a]);
    return Response.json(
      {code: "reattach_required", class: "target_missing"},
      {status: 409, headers: {"X-Gul-Request-Id": reqId}},
    );
  });
  try {
    await until(() => state().status === "reattach" && state().error?.request_id === reqId);
    expect(state().error).toEqual({
      operation: "cockpit.Watch",
      status: 409,
      code: "reattach_required",
      reason: "target_missing",
      request_id: reqId,
      source: "api",
    });
  } finally { watch.stop(); }
});
