import {expect, test} from "bun:test";
import {createDocsSyncClient} from "./docs-sync-client";
import type {SanhoRead} from "./platform/library-transport";

const ref = `aq:git:worktree:${"a".repeat(64)}`;
const observed_at = "2026-12-08T02:00:00.123456789Z";
const signal = new AbortController().signal;

test("Sanho uses the four worktree Invoke bodies and the JSON Limit field", async () => {
  const target = {tool: "sanho", workspace: "work", worktree_ref: ref};
  const calls: unknown[] = [];
  const client = createDocsSyncClient(async (method, input, actualSignal) => {
    expect(actualSignal).toBe(signal);
    calls.push({method, input});
    return Response.json({data: {entries: []}, observed_at});
  });
  for (const operation of ["status", "preview", "sync --inspect"] as const) {
    expect(await client.invoke("work", ref, {operation}, signal)).toEqual({state: "current", data: {entries: []}, observed_at});
    expect(calls.at(-1)).toEqual({method: "Invoke", input: {...target, operation}});
  }
  for (const Limit of [1, 50]) {
    await client.invoke("work", ref, {operation: "log", cli: {Limit}}, signal);
    expect(calls.at(-1)).toEqual({method: "Invoke", input: {...target, operation: "log", cli: {Limit}}});
  }
  for (const Limit of [0, 51, 1.5, Infinity]) {
    await expect(client.invoke("work", ref, {operation: "log", cli: {Limit}}, signal)).rejects.toMatchObject({status: 0});
  }
  await expect(client.invoke("work", "bad-ref", {operation: "status"}, signal)).rejects.toMatchObject({status: 0});
  expect(calls).toHaveLength(5);
});

test("Sanho validates worktree ownership, opaque refs and uniqueness", async () => {
  const row = {worktree_ref: ref, branch: "main", head_oid: null, detached: false, primary: true};
  const inventory = {workspace: "work", current_worktree_ref: "", worktrees: [row]};
  let body: unknown = inventory;
  const client = createDocsSyncClient(async (method, input) => {
    expect(String(method)).toBe("ListWorktrees");
    expect(input as unknown).toEqual({tool: "sanho", workspace: "work"});
    return Response.json(body);
  });
  expect(await client.list("work", signal)).toEqual({current: "", rows: [{ref, branch: "main", head: "", detached: false, primary: true}]});
  for (body of [
    {...inventory, workspace: "other"}, {...inventory, current_worktree_ref: "bad-ref"},
    {...inventory, worktrees: [{...row, worktree_ref: "bad-ref"}]}, {...inventory, worktrees: [row, row]},
    {...inventory, worktrees: [null]},
  ]) {
    await expect(client.list("work", signal)).rejects.toMatchObject({status: 0});
  }
});

test("Sanho keeps its cause-free empty result, requires a UTC observation time and preserves HTTP errors", async () => {
  let response = Response.json({state: "empty"});
  const client = createDocsSyncClient(async () => response);
  const read: SanhoRead = {operation: "status"};
  const invoke = () => client.invoke("work", ref, read, signal);
  expect(await invoke()).toEqual({state: "empty"});
  for (const timestamp of [undefined, "yesterday", "2026-12-08T02:00:00+09:00"]) {
    response = Response.json({data: {}, observed_at: timestamp});
    await expect(invoke()).rejects.toMatchObject({status: 0});
  }
  for (const [status, code, action] of [
    [400, "invalid_request", "fix_request"], [403, "denied", "denied"], [409, "incompatible", "incompatible"],
    [502, "v1_workspace", "target_incompatible"], [502, "registry_lock_timeout", "retry"], [502, "output_overflow", "operator_repair"],
    [503, "unavailable", "unavailable"],
  ] as const) {
    response = Response.json({code, class: action}, {status});
    await expect(invoke()).rejects.toMatchObject({status, code, action});
  }
});
