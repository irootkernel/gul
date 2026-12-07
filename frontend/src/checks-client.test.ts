import {expect, test} from "bun:test";
import {createChecksClient, readChecksFrames, type ChecksReads} from "./checks-client";

const ref = "aq:git:worktree:" + "a".repeat(64);
const target = {workspace: "workspace", ref};
const observed_at = "2026-12-05T05:00:00Z";

test("Checks sends five fixed reads, preserves pages, time and digest status, and omits the workspace reads' worktree ref", async () => {
  const reads: ChecksReads[] = [
    {operation: "runs list", cli: {Scope: "scoped", RunID: "run", IncludeRunning: true, Cursor: "p-2"}},
    {operation: "runs show", cli: {RunID: "native", AttemptID: "a1"}},
    {operation: "excerpt", cli: {RunID: "native", FindingID: "f1", AttemptID: "a1"}},
    {operation: "runs stats", cli: {CommandID: "unit"}},
    {operation: "runs estimate", cli: {CommandID: "unit", ElapsedMillis: 500}},
  ];
  const calls: unknown[] = [];
  const responses = [
    {data: {runs: [], skipped_runs: 0}, page: {next_cursor: "p-3"}, observed_at},
    {data: {attempt_id: "a1"}, observed_at},
    {data: {attempt_id: "a1", digest_status: "legacy_unverified"}},
    {data: {schema: "gaori-command-stats.v1"}},
    {data: {schema: "gaori-command-estimate.v1"}},
    {data: {runs: [], skipped_runs: 0}, page: {next_cursor: null}, observed_at},
    {state: "empty", code: "config_not_found", observed_at},
  ];
  const client = createChecksClient(async (method, input) => {
    expect(String(method)).toBe("Invoke");
    calls.push(input);
    return Response.json(responses.shift());
  });
  const signal = new AbortController().signal;
  const results = [];
  for (const read of reads) results.push(await client.invoke(target, read, signal));
  expect(calls).toEqual(reads.map((read, index) => ({
    tool: "gaori", workspace: "workspace", ...(index < 3 ? {worktree_ref: ref} : {}), ...read,
  })));
  expect(results[0]).toEqual({state: "current", data: {runs: [], skipped_runs: 0}, page: {next_cursor: "p-3"}, observed_at});
  expect(results[1]).toMatchObject({observed_at, data: {attempt_id: "a1"}});
  expect(results[2]?.data?.digest_status).toBe("legacy_unverified");
  const list = {operation: "runs list", cli: {}} as const;
  expect((await client.invoke(target, list, signal)).page).toEqual({next_cursor: null});
  expect(await client.invoke(target, list, signal)).toEqual({state: "empty", observed_at});
});

test("Checks retains typed evidence conflicts and retires an Invoke response on abort", async () => {
  const read = {operation: "excerpt", cli: {RunID: "run", FindingID: "finding", AttemptID: "attempt"}} as const;
  const client = createChecksClient(async () => Response.json({code: "excerpt_evidence_changed", class: "refresh"}, {status: 409}));
  const controller = new AbortController();
  await expect(client.invoke(target, read, controller.signal)).rejects.toMatchObject({status: 409, code: "excerpt_evidence_changed"});
  const retired = createChecksClient(async () => {
    controller.abort();
    return Response.json({data: {content: "obsolete"}});
  });
  await expect(retired.invoke(target, read, controller.signal)).rejects.toMatchObject({name: "AbortError"});
});

test("Checks NDJSON admits only Gaori snapshots and Gaori resync", async () => {
  const frames = [
    {type: "ready", subscription: "s-1"},
    {type: "resync", tool: "podway"},
    {type: "resync", tool: "gaori"},
    {type: "snapshot", tool: "gaori", source: "unrelated", worktree_ref: ref, state: "current"},
    {type: "snapshot", tool: "gaori", source: "gaori.runs", worktree_ref: ref, state: "empty", observed_at, cursor: "b.1"},
  ];
  const body = new Response(frames.map(value => JSON.stringify(value)).join("\n")).body!;
  const received = [];
  for await (const frame of readChecksFrames(body, new AbortController().signal)) received.push(frame);
  expect(received).toEqual([{type: "ready", subscription: "s-1"}, {type: "resync"},
    {type: "snapshot", ref, data: undefined, state: "empty", observed_at, cursor: "b.1"}]);
});
