import {expect, test} from "bun:test";
import type {CockpitRead, CockpitRequest} from "./platform/library-transport";
import {archivePageSchema, createWorkflowsClient, parsePodwayJSON, readWorkflowFrames} from "./workflows-client";

const ref = "aq:git:worktree:" + "a".repeat(64);
const target = {ref, inventory: {workspace: "workspace", current: ref, rows: [], localIngress: true}};
const signal = new AbortController().signal;
const Attempt = {BaseDigest: "sha256:base", Node: "step", AttemptID: "attempt", GroupExecutionID: "group", GroupDigest: "sha256:group"};

test("archive traversal sends no initial selectors and only the Gul cursor on the next page", async () => {
  const calls: unknown[] = [];
  const next = "a".repeat(43);
  const client = createWorkflowsClient(async (operation, input) => {
    expect(String(operation)).toBe("Invoke");
    calls.push(JSON.parse(JSON.stringify(input)));
    return calls.length === 1
      ? Response.json({data: {schema: archivePageSchema, total: 300, truncated: true}, page: {next_cursor: next}})
      : Response.json({data: {schema: archivePageSchema, total: 300, truncated: false}});
  });
  const first = await client.archives(target, "", signal);
  expect(first.nextCursor).toBe(next);
  const last = await client.archives(target, first.nextCursor, signal);
  expect(last).toEqual({data: {schema: archivePageSchema, total: 300, truncated: false}, nextCursor: ""});
  expect(calls).toEqual([
    {tool: "podway", workspace: "workspace", worktree_ref: ref, operation: "archive list"},
    {tool: "podway", workspace: "workspace", worktree_ref: ref, operation: "archive list", cli: {Cursor: next}},
  ]);
});

test("Podway JSON preserves exact unsafe integer tokens in Bun without rewriting quoted values", () => {
  const raw = String.raw`{"revision":18446744073709551615,"next":9007199254740993,"negative":-9007199254740995,"safe":9007199254740991,"zero":0,"rows":[9007199254740995],"fraction":12.25,"sample":"quoted \"9007199254740993\" text","escaped":"\\9007199254740993"}`;
  expect(parsePodwayJSON(raw)).toEqual({revision: "18446744073709551615", next: "9007199254740993", negative: "-9007199254740995",
    safe: 9007199254740991, zero: 0, rows: ["9007199254740995"], fraction: 12.25, sample: 'quoted "9007199254740993" text', escaped: "\\9007199254740993"});
});

test("Invoke serializes only the requested read and its exact current or archived selectors", async () => {
  const inputs: unknown[] = [];
  const request: CockpitRequest = async (operation, input, supplied) => {
    if (operation === "ListWorktrees") return Response.json({workspace: "workspace", worktrees: [{worktree_ref: ref}], current_worktree_ref: ref, local_ingress: true});
    expect(String(operation)).toBe("Invoke");
    expect(supplied).toBe(signal);
    inputs.push(JSON.parse(JSON.stringify(input)));
    return new Response('{"data":{"total":9007199254740993,"truncated":false}}');
  };
  const client = createWorkflowsClient(request);
  const inventory = await client.list("workspace", signal);
  const SessionID = "session";
  const DefinitionDigest = "sha256:group";
  const ExecutionID = "group";
  const reads: CockpitRead[] = [
    {operation: "history attempts", cli: {SessionID, DefinitionDigest, ExecutionID}},
    {operation: "history dag", cli: {SessionID, DefinitionDigest, ExecutionID, Archived: true}},
    {operation: "history blockers", cli: {SessionID, Attempt}},
    {operation: "history goal-revisions", cli: {SessionID}},
    {operation: "history item", cli: {SessionID, Attempt, ItemID: "result", Archived: true}},
    {operation: "group list", cli: {SessionID}},
    {operation: "group show", cli: {SessionID, ExecutionID}},
    {operation: "group prior-work", cli: {SessionID, ExecutionID, DefinitionDigest}},
    {operation: "archive list", cli: undefined},
    {operation: "archive show", cli: {SessionID}},
  ];
  for (const read of reads) expect(await client.invoke({inventory, ref}, read, signal)).toEqual({total: "9007199254740993", truncated: false});
  expect(inputs).toEqual(reads.map(({operation, cli}) => ({tool: "podway", workspace: "workspace", worktree_ref: ref, operation, ...(cli ? {cli} : {})})));
});

test("only boolean local_ingress from inventory enables an item request", async () => {
  for (const ingress of [undefined, null, false, "true", true]) {
    let invokes = 0;
    const client = createWorkflowsClient(async (operation, input) => {
      if (operation === "Invoke") {
        invokes++;
        return Response.json({data: {}});
      }
      expect(String(operation)).toBe("ListWorktrees");
      expect(input as unknown).toEqual({tool: "podway", workspace: "workspace"});
      return Response.json({workspace: "workspace", current_worktree_ref: ref, local_ingress: ingress,
        worktrees: [{worktree_ref: ref, branch: null, head_oid: "abcd", detached: true, primary: true, path: "/private/path"}]});
    });
    const listed = await client.list("workspace", signal);
    expect(listed.rows).toEqual([{ref, branch: "", head: "abcd", detached: true, primary: true}]);
    const item = {operation: "history item", cli: {SessionID: "s", Attempt, ItemID: "result"}} as const;
    const read = client.invoke({inventory: listed, ref}, item, signal);
    if (ingress === true) await read;
    else await expect(read).rejects.toMatchObject({status: 403});
    expect(invokes).toBe(ingress === true ? 1 : 0);
    await expect(client.invoke({inventory: {...listed, localIngress: true}, ref}, item, signal)).rejects.toMatchObject({status: 403});
    expect(invokes).toBe(ingress === true ? 1 : 0);
  }
});

test("split UTF-8 and NDJSON frames preserve cursorless baselines and exact revisions", async () => {
  const source = new TextEncoder().encode(`{"type":"ready","subscription":"sub"}\r\n{"type":"snapshot","tool":"podway","worktree_ref":"${ref}","state":"current","observed_at":"now","data":{"workspace_sequence":9007199254740993},"observe":{"title":"관측","cursor":{"session_revision":18446744073709551615}},"dag":{"graph":{"entry":"step"}}}\n{"type":"resync","tool":"gaori"}\n{"type":"resync","tool":"podway"}`);
  const body = new ReadableStream<Uint8Array>({start(controller) {
    for (const byte of source) controller.enqueue(Uint8Array.of(byte));
    controller.close();
  }});
  const frames = await Array.fromAsync(readWorkflowFrames(body, signal));
  expect(frames).toEqual([{type: "ready", subscription: "sub"},
    {type: "snapshot", ref, state: "current", observedAt: "now", cursor: "", code: "",
      data: {workspace_sequence: "9007199254740993"}, observe: {title: "관측", cursor: {session_revision: "18446744073709551615"}}, dag: {graph: {entry: "step"}}},
    {type: "resync"}]);
});

test("an Invoke response retired by selection abort is discarded", async () => {
  const abort = new AbortController();
  const reply = Promise.withResolvers<Response>();
  const client = createWorkflowsClient(() => reply.promise);
  const read = client.invoke(target, {operation: "archive list", cli: undefined}, abort.signal);
  abort.abort();
  reply.resolve(Response.json({data: {count: 2}}));
  await expect(read).rejects.toMatchObject({name: "AbortError"});
});
