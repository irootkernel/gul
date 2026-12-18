import {expect, test} from "bun:test";
import {ChecksWatch, checksWorktreePageSize, initialChecksWatch} from "./checks-watch";
import {createChecksClient} from "./checks-client";
import type {CockpitFocus} from "./platform/library-transport";

const refs = Array.from({length: checksWorktreePageSize + 1}, (_, i) => "aq:git:worktree:" + i.toString(16).padStart(64, "0"));
const [main, sibling] = [refs[0]!, refs[1]!];
const far = refs.at(-1)!;
const ready = {type: "ready", subscription: "s-1"};
const resync = {type: "resync", tool: "gaori"};
const snapshot = (worktree_ref: string, cursor: string, state = "current") => ({
  type: "snapshot", tool: "gaori", source: "gaori.runs", worktree_ref, state, cursor, observed_at: "2026-12-05T07:00:00Z",
  data: {runs: [{native_id: "same-slot", attempt_id: worktree_ref}]},
});
type WatchInput = {tool: string; workspace: string; worktree_ref: string; worktree_refs: string[]; after?: string};
function harness(initial: string[]) {
  let inventory = initial;
  let state = initialChecksWatch;
  let status = 200;
  const listed: unknown[] = [];
  const watched: {input: WatchInput; send: (frame: object) => void; signal: AbortSignal; close: () => void}[] = [];
  const focused: {subscription: string; focus: CockpitFocus}[] = [];
  const client = createChecksClient(async (method, input, signal) => {
    if (method === "ListWorktrees") {
      listed.push(input);
      return Response.json({workspace: "work", repo_ref: "aq:git:repo:same", current_worktree_ref: main,
        worktrees: inventory.map(worktree_ref => ({worktree_ref}))});
    }
    if (method === "Focus") {
      focused.push(input as typeof focused[number]);
      return new Response(null, {status: 204});
    }
    expect(String(method)).toBe("Watch");
    let stream!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({start(controller) {stream = controller;}});
    watched.push({input: input as WatchInput, signal, close: () => stream.close(),
      send: frame => {if (!signal.aborted) stream.enqueue(new TextEncoder().encode(JSON.stringify(frame) + "\n"));}});
    const code = status;
    status = 200;
    return code === 200 ? new Response(body, {headers: {"Content-Type": "application/x-ndjson"}}) : new Response(null, {status: code});
  });
  const watch = new ChecksWatch(client, "work", "visible", update => {state = update;});
  return {watch, listed, watched, focused, state: () => state,
    setInventory: (next: string[]) => {inventory = next;}, failNext: (code: number) => {status = code;}};
}

async function until(check: () => boolean) {
  for (let i = 0; i < 450; i++) {
    if (check()) return;
    await Bun.sleep(2);
  }
  throw Error("Watch state did not arrive");
}

test("Gaori Watch focuses the ready subscription and resumes only an identical visible ref set", async () => {
  const h = harness(refs);
  try {
    h.watch.start();
    await until(() => h.watched.length === 1);
    const first = h.watched[0]!;
    expect(h.listed).toEqual([{tool: "gaori", workspace: "work"}]);
    expect(first.input).toMatchObject({tool: "gaori", workspace: "work", worktree_refs: refs.slice(0, checksWorktreePageSize)});
    expect(first.input).not.toHaveProperty("after");
    first.send(ready);
    first.send(snapshot(main, "b.1"));
    first.send(snapshot(sibling, "b.2", "target_missing"));
    first.send(snapshot(far, "b.3"));
    await until(() => h.state().observations.has(sibling));
    expect(h.focused).toEqual([{subscription: "s-1", focus: "visible"}]);
    h.watch.focus("focused");
    await until(() => h.focused.length === 2);
    expect(h.focused[1]).toEqual({subscription: "s-1", focus: "focused"});
    expect(h.state().observations.get(main)?.state).toBe("current");
    expect(h.state().observations.has(far)).toBe(false);

    h.watch.select(sibling);
    await until(() => h.watched.length === 2);
    expect(first.signal.aborted).toBe(true);
    expect(h.watched[1]!.input).toMatchObject({worktree_ref: sibling, after: "b.2"});
    h.watch.select(far);
    await until(() => h.watched.length === 3);
    expect(h.watched[2]!.input.worktree_refs).toEqual([far]);
    expect(h.watched[2]!.input).not.toHaveProperty("after");
    expect(h.state().observations.size).toBe(0);
    h.watched[2]!.send(snapshot(far, "b.4", "empty"));
    await until(() => h.state().observations.get(far)?.state === "empty");
    h.watched[2]!.close();
    await until(() => h.watched.length === 4);
    expect(h.watched[3]!.input.after).toBe("b.4");
  } finally {h.watch.stop();}
});

test("Watch 400 drops a removed sibling and restarts on the attached checkout without a cursor", async () => {
  const h = harness([main, sibling]);
  try {
    h.watch.start();
    await until(() => h.watched.length === 1);
    h.watched[0]!.send(snapshot(sibling, "b.1"));
    await until(() => h.state().observations.has(sibling));
    h.setInventory([main]);
    h.failNext(400);
    h.watch.select(sibling);
    await until(() => h.watched.length === 3);
    expect(h.listed).toHaveLength(2);
    expect(h.watched[1]!.input.worktree_ref).toBe(sibling);
    expect(h.watched[2]!.input).toMatchObject({worktree_ref: main, worktree_refs: [main]});
    expect(h.watched[2]!.input).not.toHaveProperty("after");
    expect(h.state().observations.has(sibling)).toBe(false);
    expect(h.state().selected).toBe(main);
  } finally {h.watch.stop();}
});

test("a lost attachment or Watch 409 stops at reconnect-required", async () => {
  for (const status of [400, 409]) {
    const h = harness([main, sibling]);
    try {
      h.watch.start();
      await until(() => h.watched.length === 1);
      h.watched[0]!.send(ready);
      await until(() => h.state().status === "ready");
      h.setInventory(status === 400 ? [sibling] : [main, sibling]);
      h.failNext(status);
      h.watch.select(sibling);
      await until(() => h.state().status === "reattach");
      expect(h.state()).toMatchObject({selected: "", visible: []});
      expect(h.watched).toHaveLength(2);
      expect(h.listed).toHaveLength(status === 400 ? 2 : 1);
      h.watch.select(main);
      expect(h.watched).toHaveLength(2);
    } finally {h.watch.stop();}
  }
});

test("only a Gaori resync revalidates inventory and consumes a cursorless baseline", async () => {
  const h = harness([main, sibling]);
  try {
    h.watch.start();
    await until(() => h.watched.length === 1);
    h.watched[0]!.send({type: "resync", tool: "podway"});
    h.watched[0]!.send(snapshot(main, "b.1"));
    await until(() => h.state().observations.has(main));
    expect(h.listed).toHaveLength(1);
    h.watched[0]!.send(resync);
    await until(() => h.watched.length === 2);
    expect(h.listed).toHaveLength(2);
    expect(h.watched[1]!.input).not.toHaveProperty("after");
    h.watched[1]!.send(resync);
    h.watched[1]!.send(snapshot(main, "b.2"));
    await until(() => h.state().observations.get(main)?.state === "current");
    expect(h.listed).toHaveLength(3);
    expect(h.watched).toHaveLength(2);
  } finally {h.watch.stop();}
});

for (const expired of [false, true]) test(`ready leaves rows stale until ${expired ? "resync" : "an authoritative snapshot"}`, async () => {
  const h = harness([main, sibling]);
  try {
    h.watch.start();
    await until(() => h.watched.length === 1);
    const first = h.watched[0]!;
    first.send(ready);
    first.send(snapshot(main, "b.1"));
    first.send(snapshot(sibling, "b.2", "stale"));
    await until(() => h.state().observations.has(sibling));
    const serverStale = h.state().observations.get(sibling);
    first.close();
    await until(() => h.state().status === "unavailable");
    const transportStale = h.state().observations.get(main);
    expect(transportStale?.state).toBe("stale");
    await until(() => h.watched.length === 2);
    const resumed = h.watched[1]!;
    expect(resumed.input).toMatchObject({worktree_refs: [main, sibling], after: "b.2"});
    resumed.send(ready);
    await until(() => h.state().status === "ready");
    expect(h.state().observations.get(main)).toBe(transportStale);
    expect(h.state().observations.get(sibling)).toBe(serverStale);

    if (expired) {
      resumed.send(resync);
      await until(() => h.watched.length === 3);
      expect(h.state().status).toBe("resync");
      expect(h.state().observations.get(main)).toEqual({state: "resync"});
      expect(h.watched[2]!.input).not.toHaveProperty("after");
    } else {
      resumed.send(snapshot(main, ""));
      await until(() => h.state().observations.get(main)?.state === "current");
      expect(h.state().observations.get(sibling)).toBe(serverStale);
    }
  } finally {h.watch.stop();}
});

test("R18: JSON 409 Watch rejection preserves request_id without locked-stream TypeError", async () => {
  const reqId = "11111111-4090-4090-4090-111111111111";
  let state = initialChecksWatch;
  const client = createChecksClient(async method => {
    if (method === "ListWorktrees") {
      return Response.json({workspace: "work", repo_ref: "aq:git:repo:same", current_worktree_ref: main, worktrees: [{worktree_ref: main}]});
    }
    return Response.json(
      {code: "reattach_required", class: "target_missing"},
      {status: 409, headers: {"X-Gul-Request-Id": reqId}},
    );
  });
  const watch = new ChecksWatch(client, "work", "visible", update => {state = update;});
  try {
    watch.start();
    await until(() => state.status === "reattach");
    expect(state.error).toEqual({
      operation: "cockpit.Watch",
      status: 409,
      code: "reattach_required",
      reason: "target_missing",
      request_id: reqId,
      source: "api",
    });
  } finally {watch.stop();}
});
