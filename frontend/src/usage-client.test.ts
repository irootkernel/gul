import {expect, test} from "bun:test";
import {createUsageClient} from "./usage-client";

const observed_at = "2026-12-08T02:00:00Z";
const rows = [{target_id: "test", provider: "codex", status: "ok", used_percent: 0, cleanup_failed: true}];
const signal = new AbortController().signal;

test("Usage uses global snapshot and refresh requests and decodes all four states", async () => {
  const calls: unknown[] = [];
  let body: unknown = {state: "empty"};
  const client = createUsageClient(async (method, input, actualSignal) => {
    expect(actualSignal).toBe(signal);
    calls.push({method, input});
    return Response.json(body);
  });
  expect(await client.snapshot(signal)).toEqual({state: "empty"});
  expect(calls).toEqual([{method: "Invoke", input: {tool: "gaebokchi", operation: "snapshot"}}]);
  for (const state of ["ready", "timeout", "cancelled"] as const) {
    body = {state, data: {results: rows}, observed_at};
    expect(await client.refresh(signal)).toEqual({state, snapshot: {rows, observed_at}});
  }
  for (const state of ["timeout", "cancelled"] as const) {
    body = {state};
    expect(await client.refresh(signal)).toEqual({state});
  }
  expect(calls.slice(1)).toEqual(Array.from({length: 5}, () => ({method: "Invoke", input: {tool: "gaebokchi", operation: ""}})));
  for (body of [
    {state: "unknown"}, {state: "ready"}, {state: "timeout", observed_at}, {state: "cancelled", data: {results: rows}},
    {state: "ready", data: {results: [null]}, observed_at}, {state: "ready", data: {results: [{}]}, observed_at},
    {state: "ready", data: {results: []}, observed_at: "unknown"},
  ]) {
    await expect(client.snapshot(signal)).rejects.toMatchObject({status: 0});
  }
});

test("Usage preserves response status, code, class and the optional 429 fetch-time header", async () => {
  let response: Response;
  const client = createUsageClient(async () => response);
  for (const [status, code, action, fetchedAt] of [
    [429, "busy", "retry", null], [429, "usage_cooldown", "unavailable", null],
    [429, "usage_cooldown", "unavailable", observed_at], [502, "USAGE_QUERY_FAILED", "operator_repair", null],
    [502, "output_overflow", "operator_repair", null], [503, "unavailable", "unavailable", null],
    [409, "incompatible", "incompatible", null], [403, "denied", "denied", null],
  ] as const) {
    response = Response.json({code, class: action}, {status, headers: fetchedAt ? {"X-Gul-Usage-Fetched-At": fetchedAt} : {}});
    await expect(client.refresh(signal)).rejects.toMatchObject({status, code, action, fetchedAt});
  }
});
