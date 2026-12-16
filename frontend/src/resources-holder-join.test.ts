import {expect, test} from "bun:test";
import {fakeTimers, lockDoc} from "../browser/resources-fixture";
import {createCockpitInvokeQueue, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import {HolderJoin, joinable, owningLockRepoRefs, parseMulgaeHolder, type JoinWorkspace, type ToolsList} from "./resources-holder-join";
import {parseLock, type LockRequest} from "./resources-model";
import type {WorkspaceRefs} from "./workspace-refs";

const session = (n: number) => `s_0190f000-0000-7000-8000-${String(n).padStart(12, "0")}`;
const run = (n: number) => `r_0190f000-0000-7000-8000-${String(n).padStart(12, "0")}`;
const holder = (n: number) => `mulgae:${session(n)}:${run(n)}`;
const repo = (c: string) => "aq:git:repo:" + c.repeat(64);
const at = (seconds: number) => new Date(Date.UTC(2026, 11, 10, 0, 0, seconds)).toISOString().replace(".000", "");
const lock = (sequence: number, state: string, text: string, refs: string[] = []): LockRequest =>
  parseLock(lockDoc(sequence, state, {holder: text, context_refs: refs}));
const workspaces = (count: number): JoinWorkspace[] => Array.from({length: count}, (_, i) => ({workspaceId: `w${i}`, displayName: `Work ${i}`}));
const usable: ToolsList = {tools: [{toolId: "mulgae", health: "compatible"}]};

type Reply = (workspace: string) => Response | Promise<Response>;
function harness({tools = usable, reply}: {tools?: ToolsList; reply?: Reply} = {}) {
  const timers = fakeTimers();
  const reads: {cls: InvokeClass; workspace: string; input: unknown}[] = [];
  let healthCalls = 0, updates = 0;
  const runs = new Map<string, number[]>();
  const queue: CockpitInvokeQueue = {
    async invoke(cls, input, signal) {
      signal.throwIfAborted();
      const workspace = (input as {workspace: string}).workspace;
      reads.push({cls, workspace, input});
      if (reply) return reply(workspace);
      return Response.json({state: "current", observed_at: at(0),
        data: {runs: (runs.get(workspace) ?? []).map(n => ({session_id: session(n), run_id: run(n), run_state: "pending"}))}});
    },
    watchOpened: () => () => {},
    stats: () => ({inFlight: 0, maxInFlight: 0, queued: 0, budgetRetries: 0}),
  };
  const join = new HolderJoin({queue, timers, update: () => { updates++; },
    settings: {async listTools(request) {
      expect(request).toEqual({toolId: "mulgae"});
      healthCalls++;
      return tools;
    }}});
  return {join, timers, reads, runs, get healthCalls() { return healthCalls; }, get updates() { return updates; }};
}

test("the holder grammar mirrors domain.MulgaeHolder", () => {
  expect(parseMulgaeHolder(holder(1))).toEqual({session: session(1), run: run(1)});
  for (const bad of [null, "", "mulgae:", `${holder(1)} `, ` ${holder(1)}`, `mulgae:${session(1)}`, `mulgae:${run(1)}:${session(1)}`,
    `mulgae:s_00000000-0000-7000-8000-000000000000:${run(1)}`, `mulgae:${session(1)}:r_0190f000-0000-4000-8000-000000000001`,
    `MULGAE:${session(1)}:${run(1)}`, `mulgae:${session(1)}:${run(1)}:x`, `x${holder(1)}`]) {
    expect(parseMulgaeHolder(bad), String(bad)).toBeUndefined();
  }
  expect(joinable(lock(1, "granted", holder(1)))).toBe(true);
  expect(joinable(lock(1, "queued", holder(1)))).toBe(true);
  expect(joinable(lock(1, "ended", holder(1)))).toBe(false);
  expect(joinable(lock(1, "granted", holder(1), [repo("a")]))).toBe(false);
  expect(joinable(lock(1, "granted", holder(1), ["aq:podway:workspace:x"]))).toBe(true);
  // EPIC-022 Mulgae lock attribution: leading [project_ref, aq:mulgae:run:...] owns the lock,
  // while a repo ref appearing after aq:mulgae:run:... (non-Git root stored context) is related only.
  const mulgaeRunRef = `aq:mulgae:run:${run(1)}`;
  expect(owningLockRepoRefs([repo("a"), mulgaeRunRef, repo("c")])).toEqual([repo("a")]);
  expect(owningLockRepoRefs([mulgaeRunRef, repo("c")])).toEqual([]);
  expect(joinable(lock(1, "granted", holder(1), [repo("a"), mulgaeRunRef, repo("c")]))).toBe(false);
  expect(joinable(lock(1, "granted", holder(1), [mulgaeRunRef, repo("c")]))).toBe(true);
  expect(joinable(lock(1, "granted", "gaori:run"))).toBe(false);
});

test("nothing is read without a joinable row (TE-F4)", async () => {
  const h = harness();
  await h.join.cycle([lock(1, "granted", "other"), lock(2, "granted", holder(2), [repo("a")])], at(0), true, workspaces(3), undefined);
  await h.join.cycle([], at(0), true, undefined, undefined);
  expect(h.healthCalls).toBe(0);
  expect(h.reads).toEqual([]);
});

test("health is read imperatively once per 60 s; an unusable or missing row reads nothing", async () => {
  const h = harness();
  const rows = [lock(1, "queued", holder(1))];
  await h.join.cycle(rows, at(0), false, workspaces(1), undefined);
  await h.join.cycle(rows, at(40), true, workspaces(1), undefined);
  expect(h.healthCalls).toBe(1);
  await h.timers.advance(60_000);
  await h.join.cycle(rows, at(80), true, workspaces(1), undefined);
  expect(h.healthCalls).toBe(2);
  for (const tools of [{tools: []}, {tools: [{toolId: "mulgae", health: "unavailable"}]},
    {tools: [{toolId: "mulgae", health: "compatible", registration: {enabled: false, workspaceIds: []}}]}] as ToolsList[]) {
    const none = harness({tools});
    await none.join.cycle(rows, at(0), false, workspaces(2), undefined);
    expect(none.healthCalls).toBe(1);
    expect(none.reads).toEqual([]);
    expect(none.join.attribution(rows[0]!)).toEqual({kind: "unattributed"});
  }
});

test("candidates follow list order, the registration scope and the per-cycle bounds", async () => {
  const scoped = harness({tools: {tools: [{toolId: "mulgae", health: "compatible", registration: {enabled: true, workspaceIds: ["w3", "w1"]}}]}});
  await scoped.join.cycle([lock(1, "queued", holder(1))], at(0), false, workspaces(5), undefined);
  expect(scoped.reads.map(read => read.workspace)).toEqual(["w1", "w3"]);
  expect(scoped.reads.every(read => read.cls === "join")).toBe(true);
  expect(scoped.reads[0]!.input).toEqual({tool: "mulgae", workspace: "w1", operation: "runs list", cli: {Limit: 20}});

  const wide = harness();
  await wide.join.cycle([lock(1, "queued", holder(1))], at(0), false, workspaces(40), undefined);
  expect(wide.reads).toHaveLength(16);

  // Denials do not count toward 16; a cycle stops at 64 attempts.
  const denied = harness({reply: workspace => Number(workspace.slice(1)) % 2 === 0
    ? Response.json({code: "permission_denied"}, {status: 403})
    : Response.json({state: "current", observed_at: at(0), data: {runs: []}})});
  await denied.join.cycle([lock(1, "queued", holder(1))], at(0), false, workspaces(40), undefined);
  expect(denied.reads).toHaveLength(32);
  const failing = harness({reply: () => Response.json({code: "x", class: "unavailable"}, {status: 503})});
  await failing.join.cycle([lock(1, "queued", holder(1))], at(0), false, workspaces(100), undefined);
  expect(failing.reads).toHaveLength(64);
  // The denial cache skips denied Workspaces until the list changes or a refresh.
  denied.reads.length = 0;
  await denied.join.cycle([lock(1, "queued", holder(1))], at(60), true, workspaces(40), undefined);
  expect(denied.reads.every(read => Number(read.workspace.slice(1)) % 2 === 1)).toBe(true);
  denied.join.reset();
  denied.reads.length = 0;
  await denied.join.cycle([lock(1, "queued", holder(1))], at(120), true, workspaces(40), undefined);
  expect(denied.reads.some(read => Number(read.workspace.slice(1)) % 2 === 0)).toBe(true);
});

test("one read per Workspace per 30 s by observed_at, and the retry rule", async () => {
  const h = harness();
  const row = lock(1, "queued", holder(1));
  await h.join.cycle([row], at(0), false, workspaces(2), undefined);
  expect(h.reads).toHaveLength(2);
  // Not invalidation-driven: no re-check.
  await h.join.cycle([row], at(40), false, workspaces(2), undefined);
  expect(h.reads).toHaveLength(2);
  // Invalidation inside 30 s server time: a cached result, no read.
  await h.join.cycle([row], at(20), true, workspaces(2), undefined);
  expect(h.reads).toHaveLength(2);
  await h.join.cycle([row], at(31), true, workspaces(2), undefined);
  expect(h.reads).toHaveLength(4);
  // Three attempts in all, then the pair waits for a change.
  await h.join.cycle([row], at(62), true, workspaces(2), undefined);
  await h.join.cycle([row], at(93), true, workspaces(2), undefined);
  expect(h.reads).toHaveLength(4);
  const moved = lock(1, "granted", holder(1));
  await h.join.cycle([moved], at(93), false, workspaces(2), undefined);
  expect(h.reads).toHaveLength(6);
  h.runs.set("w1", [1]);
  await h.join.cycle([moved], at(124), true, workspaces(2), undefined);
  expect(h.join.attribution(moved)).toEqual({kind: "joined", names: ["Work 1"]});
  const reads = h.reads.length;
  await h.join.cycle([moved], at(200), true, workspaces(2), undefined);
  expect(h.reads).toHaveLength(reads);
});

test("Retry-After from mulgae_cadence is honored", async () => {
  let cadence = true;
  const h = harness({reply: () => cadence
    ? Response.json({code: "mulgae_cadence", class: "unavailable", retryable: true}, {status: 429, headers: {"Retry-After": "45"}})
    : Response.json({state: "current", observed_at: at(0), data: {runs: []}})});
  const row = lock(1, "queued", holder(1));
  await h.join.cycle([row], at(0), false, workspaces(1), undefined);
  cadence = false;
  await h.timers.advance(44_000);
  await h.join.cycle([row], at(44), true, workspaces(1), undefined);
  expect(h.reads).toHaveLength(1);
  await h.timers.advance(1_000);
  await h.join.cycle([row], at(45), true, workspaces(1), undefined);
  expect(h.reads).toHaveLength(2);
});

test("matching attributes one Workspace, or several sharing one repository; anything else stays unattributed", async () => {
  const refs: WorkspaceRefs = {rows: [{workspace: "w2", displayName: "Alpha linked", repoRef: repo("a")},
    {workspace: "w0", displayName: "Alpha", repoRef: repo("a")}, {workspace: "w1", displayName: "Beta", repoRef: repo("b")}], unresolved: 0, observedAt: at(0)};
  const h = harness();
  h.runs.set("w0", [1, 2, 3]);
  h.runs.set("w1", [3]);
  h.runs.set("w2", [2]);
  const rows = [lock(1, "granted", holder(1)), lock(2, "queued", holder(2)), lock(3, "queued", holder(3)), lock(4, "queued", holder(4))];
  await h.join.cycle(rows, at(0), false, workspaces(3), refs);
  expect(h.join.attribution(rows[0]!)).toEqual({kind: "joined", names: ["Work 0"]});
  expect(h.join.attribution(rows[1]!)).toEqual({kind: "joined", names: ["Alpha linked", "Alpha"]});
  expect(h.join.attribution(rows[2]!)).toEqual({kind: "unattributed"});
  expect(h.join.attribution(rows[3]!)).toEqual({kind: "unattributed"});
  expect(h.updates).toBe(1);
  const noRefs = harness();
  noRefs.runs.set("w0", [2]);
  noRefs.runs.set("w2", [2]);
  await noRefs.join.cycle([rows[1]!], at(0), false, workspaces(3), undefined);
  expect(noRefs.join.attribution(rows[1]!)).toEqual({kind: "unattributed"});
});

test("403, 409 and 503 leave rows unattributed", async () => {
  for (const [status, body] of [[403, {code: "permission_denied"}], [409, {code: "x", class: "incompatible"}], [503, {code: "x", class: "unavailable"}]] as const) {
    const h = harness({reply: () => Response.json(body, {status})});
    const row = lock(1, "queued", holder(1));
    await h.join.cycle([row], at(0), false, workspaces(2), undefined);
    expect(h.join.attribution(row)).toEqual({kind: "unattributed"});
  }
});

test("a runs list that never answers is aborted at 5 s and a list read behind it starts right after (rv2 F6)", async () => {
  const timers = fakeTimers();
  const started: string[] = [];
  const request = ((_operation: string, input: {operation: string}, signal: AbortSignal) => new Promise<Response>((resolve, reject) => {
    started.push(input.operation);
    if (input.operation === "runs list") signal.addEventListener("abort", () => reject(signal.reason), {once: true});
    else resolve(Response.json({state: "current", observed_at: at(0), data: {resources: []}}));
  })) as never;
  const queue = createCockpitInvokeQueue(request, timers);
  queue.watchOpened();
  const join = new HolderJoin({queue, timers, update: () => {}, settings: {listTools: async () => usable}});
  const row = lock(1, "queued", holder(1));
  const cycle = join.cycle([row], at(0), false, workspaces(1), undefined);
  await timers.flush();
  expect(started).toEqual(["runs list"]);
  const list = queue.invoke("list", {tool: "haepari", operation: "resources.list", arguments: {}}, new AbortController().signal);
  await timers.advance(4_999);
  expect(started).toEqual(["runs list"]);
  await timers.advance(1);
  expect(started).toEqual(["runs list", "resources.list"]);
  expect((await list).status).toBe(200);
  await cycle;
  expect(join.attribution(row)).toEqual({kind: "unattributed"});
  // That timed-out read was the pair's first attempt: two more, then none.
  const timedOut = async (seconds: number) => {
    const next = join.cycle([row], at(seconds), true, workspaces(1), undefined);
    await timers.advance(5_000);
    await next;
  };
  await timedOut(31);
  await timedOut(62);
  expect(started.filter(operation => operation === "runs list")).toHaveLength(3);
  await timedOut(93);
  expect(started.filter(operation => operation === "runs list")).toHaveLength(3);
});
