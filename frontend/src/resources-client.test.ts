import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {InvokeQueueFull} from "./cockpit-invoke-queue";
import {classifyFailure, createResourcesClient} from "./resources-client";
import {jobDoc, lockDoc, recordingQueue, reads, resourceDoc} from "../browser/resources-fixture";

const observed_at = "2026-12-10T00:00:05Z";

const noRequest = (async () => { throw Error("unexpected request"); }) as never;
const signal = () => new AbortController().signal;

test("each read sends its exact body at its queue class and passes the page token back with the same query", async () => {
  const {queue, calls} = recordingQueue(input => {
    const operation = (input as {operation: string}).operation;
    const data = operation === "inspect" ? jobDoc("job-1", "running") : operation === "events" ? {events: [], more: false}
      : {resources: [resourceDoc], jobs: [jobDoc("job-1", "running")], requests: [lockDoc(1, "granted")], now: observed_at};
    return Response.json({state: "current", data, observed_at, ...(operation === "jobs.list" ? {page: {next_cursor: "opaque-2"}} : {})});
  });
  const client = createResourcesClient(queue, noRequest);
  const page = await client.jobs(false, signal());
  expect(page).toMatchObject({ok: true, next: "opaque-2", observedAt: observed_at});
  await client.jobs(false, signal(), "opaque-2");
  await client.jobs(true, signal(), "opaque-3");
  await client.resources(signal());
  await client.locks(signal());
  await client.inspect("job-1", signal());
  await client.events("job-1", 6, signal());
  expect(calls).toEqual([
    {cls: "list", input: {tool: "haepari", operation: "jobs.list", arguments: {query: {limit: "100", active: "1"}}}},
    {cls: "backfill", input: {tool: "haepari", operation: "jobs.list", arguments: {query: {limit: "100", active: "1", cursor: "opaque-2"}}}},
    {cls: "backfill", input: {tool: "haepari", operation: "jobs.list", arguments: {query: {limit: "100", cursor: "opaque-3"}}}},
    {cls: "list", input: {tool: "haepari", operation: "resources.list", arguments: {query: {limit: "100"}}}},
    {cls: "list", input: {tool: "haepari", operation: "locks.list", arguments: {query: {limit: "100", active: "1"}}}},
    {cls: "inspect", input: {tool: "haepari", operation: "inspect", arguments: {params: {id: "job-1"}}}},
    {cls: "backfill", input: {tool: "haepari", operation: "events", arguments: {params: {id: "job-1"}, query: {after: "6", limit: "1000"}}}},
  ] as never);
});

test("Watch and Focus bypass the queue with the T3-D12 body", async () => {
  const sent: [string, unknown][] = [];
  const {queue, calls} = recordingQueue(() => Response.json({}));
  const client = createResourcesClient(queue, (async (operation: string, input: unknown) => {
    sent.push([operation, input]);
    return new Response(null, {status: 204});
  }) as never);
  await client.watch(undefined, "visible", signal());
  await client.watch("job-1", "focused", signal());
  await client.focus("sub-1", "hidden", signal());
  expect(sent).toEqual([["Watch", {tool: "haepari", focus: "visible"}], ["Watch", {tool: "haepari", job: "job-1", focus: "focused"}],
    ["Focus", {subscription: "sub-1", focus: "hidden"}]]);
  expect(calls).toEqual([]);
});

const failure = (status: number, body: Record<string, unknown>) => Response.json(body, {status});

test("results classify by class, then by status (§1.7)", async () => {
  const table: [string, Response | Error, string][] = [
    ["STORAGE_UNAVAILABLE", failure(503, {code: "STORAGE_UNAVAILABLE", class: "unavailable", retryable: false}), "unavailable"],
    ["installation mismatch", failure(503, {code: "INSTALLATION_MISMATCH", class: "unavailable", retryable: false}), "unavailable"],
    ["bare 502", failure(502, {code: "upstream"}), "unavailable"],
    ["network", new TypeError("network"), "unavailable"],
    ["page-1 cursor_unavailable", failure(503, {code: "cursor_unavailable", class: "unavailable"}), "cursorUnavailable"],
    ["cursor_invalid", failure(400, {code: "cursor_invalid", class: "refresh"}), "cursorInvalid"],
    ["class incompatible", failure(502, {code: "X", class: "incompatible"}), "incompatible"],
    ["target_incompatible", failure(409, {code: "X", class: "target_incompatible"}), "incompatible"],
    ["409", failure(409, {code: "X"}), "incompatible"],
    ["gul budget", failure(429, {code: "resource_exhausted", message: "x"}), "busy"],
    ["busy code", failure(429, {code: "busy"}), "busy"],
    ["queue full", new InvokeQueueFull(), "busy"],
    ["result gone", failure(404, {code: "RESULT_UNAVAILABLE", class: "empty"}), "resultGone"],
    ["target_missing", failure(404, {code: "JOB_NOT_FOUND", class: "target_missing"}), "targetMissing"],
    ["class denied", failure(403, {code: "X", class: "denied"}), "denied"],
    ["401", failure(401, {code: "unauthenticated"}), "denied"],
    ["403", failure(403, {code: "permission_denied"}), "denied"],
    ["fix_request", failure(400, {code: "X", class: "fix_request"}), "incompatible"],
    ["other 400", failure(400, {code: "invalid_argument"}), "incompatible"],
    ["unsafe integer", Response.json({state: "current", data: {resources: [{...resourceDoc, capacity: 2 ** 53}]}, observed_at}), "incompatible"],
    ["page without next_cursor", Response.json({state: "current", data: {resources: []}, page: {}, observed_at}), "incompatible"],
    ["bad observed_at", Response.json({state: "current", data: {resources: []}, observed_at: "yesterday"}), "incompatible"],
    ["no data", Response.json({state: "current", observed_at}), "incompatible"],
  ];
  for (const [name, answer, expected] of table) {
    const {queue} = recordingQueue(() => { if (answer instanceof Error) throw answer; return answer.clone(); });
    const outcome = await createResourcesClient(queue, noRequest).resources(signal());
    expect(outcome, name).toEqual({ok: false, failure: expected} as never);
  }
  expect(classifyFailure(503, undefined)).toBe("unavailable");
  const empty = await createResourcesClient(recordingQueue(() => Response.json({state: "empty", observed_at})).queue, noRequest).jobs(true, signal());
  expect(empty).toEqual({ok: true, value: {rows: [], more: false}, observedAt: observed_at});
  const rows = await createResourcesClient(recordingQueue(() => Response.json({state: "current", data: {requests: [lockDoc(1, "queued")], more: true, now: observed_at}, observed_at})).queue, noRequest).locks(signal());
  expect(rows).toMatchObject({ok: true, value: {now: observed_at, more: true, rows: [{sequence: 1}]}});
});

test("an aborted read rejects instead of classifying", async () => {
  const controller = new AbortController();
  const {queue} = recordingQueue(() => { controller.abort(); throw new DOMException("aborted", "AbortError"); });
  await expect(createResourcesClient(queue, noRequest).resources(controller.signal)).rejects.toBeDefined();
});

/** Every `tool: "haepari"` object in the given sources and its operation values. */
export function haepariObjects(source: string) {
  const objects: {text: string; operations: string[]}[] = [];
  const tool = /\btool:\s*["']haepari["']/g;
  for (const match of source.matchAll(tool)) {
    const start = source.lastIndexOf("{", match.index);
    const end = source.indexOf("}", match.index);
    const text = source.slice(start, end + 1);
    const members = [...text.matchAll(/\boperation:\s*([^,;}]+)/g)].map(member => member[1]!.trim());
    objects.push({text, operations: members});
  }
  return objects;
}

test("every Haepari request object is brace-free with one literal read (rv2 F10)", () => {
  const dir = import.meta.dir;
  const files = readdirSync(dir).filter(name => /^resources-.*\.tsx?$/.test(name) && !name.includes(".test.")).map(name => join(dir, name));
  files.push(join(dir, "platform/library-transport.ts"));
  let checked = 0;
  for (const file of files) {
    const source = readFileSync(file, "utf8");
    for (const object of haepariObjects(source)) {
      const inner = object.text.slice(1, -1);
      expect(inner.includes("{"), `${file}: ${object.text}`).toBe(false);
      if (object.operations.length === 0) continue; // Watch objects carry no operation.
      expect(object.operations, `${file}: ${object.text}`).toHaveLength(1);
      for (const literal of object.operations[0]!.split("|").map(part => part.trim())) {
        expect(/^["'][^"']+["']$/.test(literal), `${file}: ${literal}`).toBe(true);
        expect(reads, `${file}: ${literal}`).toContain(literal.slice(1, -1));
        checked++;
      }
    }
  }
  expect(checked).toBeGreaterThanOrEqual(10);
  // The check itself rejects a hidden non-read and a union.
  const q = '"';
  const hidden = haepariObjects(`x({tool: ${q}haepari${q}, operation: ${q}jobs.list${q} | ${q}changes.wait${q}; arguments: a})`)[0]!;
  expect(hidden.operations[0]!.split("|").map(part => part.trim().slice(1, -1))).toContain("changes.wait");
});
