import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {InvokeQueueFull} from "./cockpit-invoke-queue";
import {
  ContentF001, failure, inspectionB, ReceiptA, ReceiptB, recordingQueue, result, RunA, RunB, RunsCursor, runsPage, statusA,
  type ViewRequests,
} from "../browser/reviews-fixture";
import {classifyInvoke, createReviewsClient, failureFromClass, reviewsRequests, runPanelState, type ReviewFailure} from "./reviews-client";

const views = JSON.parse(readFileSync(join(import.meta.dir, "../../test/acceptance/reviews/testdata/view-requests.json"), "utf8")) as ViewRequests;
const W = views.workspace_placeholder;
const InspectCursor = (views.requests.find(entry => entry.name === "inspect-b-page-2")!.body.cli as {Cursor: string}).Cursor;
const FindingsCursor = (views.requests.find(entry => entry.name === "findings-b-page-2")!.body.cli as {Cursor: string}).Cursor;
const noRequest = (async () => { throw Error("unexpected request"); }) as never;
const signal = () => new AbortController().signal;

const built: Record<string, unknown> = {
  "runs-page-1": reviewsRequests.runs(W),
  "runs-page-2": reviewsRequests.runs(W, RunsCursor),
  "status-a": reviewsRequests.status(W, RunA),
  "status-b": reviewsRequests.status(W, RunB),
  "inspect-a": reviewsRequests.inspect(W, RunA, ReceiptA),
  "inspect-b": reviewsRequests.inspect(W, RunB, ReceiptB),
  "inspect-b-page-2": reviewsRequests.inspect(W, RunB, ReceiptB, InspectCursor),
  "findings-b-page-2": reviewsRequests.findings(W, RunB, ReceiptB, FindingsCursor),
  "read-finding-f001": reviewsRequests.content(W, RunB, ReceiptB, {kind: "finding", finding: "F001"}),
  "read-finding-f001-continuation": reviewsRequests.content(W, RunB, ReceiptB, {kind: "finding", finding: "F001"}, {offset: 64, sha256: ContentF001}),
  "read-finding-f002": reviewsRequests.content(W, RunB, ReceiptB, {kind: "finding", finding: "F002"}),
  "read-report-role": reviewsRequests.content(W, RunB, ReceiptB, {kind: "role", role: "security"}),
  "read-report-requirement": reviewsRequests.content(W, RunB, ReceiptB, {kind: "requirement", requirement: "REQ-1"}),
};

test("builders are byte-equal to view-requests.json and send no other cli keys (§1.4.2)", () => {
  expect(views.requests.map(entry => entry.name).sort()).toEqual(Object.keys(built).sort());
  for (const entry of views.requests) expect(JSON.stringify(built[entry.name]), entry.name).toBe(JSON.stringify(entry.body));
  const allowed = new Set(["Limit", "Cursor", "RunID", "PublicationReceipt", "Severity", "FindingID", "Role", "Requirement", "Offset", "ContentSHA256"]);
  for (const body of Object.values(built) as {cli: Record<string, unknown>; [key: string]: unknown}[]) {
    expect(Object.keys(body).sort()).toEqual(["cli", "operation", "tool", "workspace"]);
    for (const key of Object.keys(body.cli)) expect(allowed.has(key), key).toBe(true);
    if ("Limit" in body.cli) expect(body.cli.Limit).toBe(20);
    if ("Severity" in body.cli) expect(body.cli.Severity).toBe("low");
  }
  expect(JSON.stringify(built)).not.toMatch(/ProjectBinding|ContextRef|RequirementsCursor|RequirementsLimit|worktree_ref|arguments/);
});

test("each read uses its queue class and passes results through (§1.3)", async () => {
  const {queue, calls} = recordingQueue(input => {
    switch ((input as {operation: string}).operation) {
      case "runs list": return result(runsPage(), {next: RunsCursor});
      case "status": return result(statusA("running"));
      case "inspect": return result(inspectionB, {next: InspectCursor});
      case "findings": return result({findings: []}, {next: null});
      default: return result({content: "x", content_sha256: ContentF001});
    }
  });
  const client = createReviewsClient(queue, noRequest);
  expect(await client.runs(W, signal())).toMatchObject({ok: true, next: RunsCursor, localIngress: true});
  await client.runs(W, signal(), RunsCursor);
  expect(await client.status(W, RunA, signal())).toMatchObject({ok: true, next: null});
  expect(await client.inspect(W, RunB, ReceiptB, signal())).toMatchObject({ok: true, next: InspectCursor});
  expect(await client.inspect(W, RunB, ReceiptB, signal(), InspectCursor)).toMatchObject({ok: true, next: InspectCursor});
  expect(await client.findings(W, RunB, ReceiptB, FindingsCursor, signal())).toMatchObject({ok: true, next: null});
  await client.content(W, RunB, ReceiptB, {kind: "role", role: "security"}, signal());
  expect(calls.map(call => [call.cls, (call.input as {operation: string}).operation])).toEqual([
    ["list", "runs list"], ["backfill", "runs list"], ["inspect", "status"], ["inspect", "inspect"], ["backfill", "inspect"], ["backfill", "findings"], ["inspect", "read-report"],
  ]);
});

test("local_ingress is strict: only true enables content", async () => {
  for (const [value, expected] of [[true, true], [false, false], [undefined, false], ["true", false], [1, false]] as const) {
    const {queue} = recordingQueue(() => Response.json({data: statusA("running"), observed_at: "2026-12-10T00:00:05Z",
      ...(value !== undefined ? {local_ingress: value} : {})}));
    const outcome = await createReviewsClient(queue, noRequest).status(W, RunA, signal());
    expect(outcome.ok && outcome.localIngress, String(value)).toBe(expected);
  }
});

test("Watch and Focus bypass the queue with the exact bodies", async () => {
  const sent: [string, unknown][] = [];
  const {queue, calls} = recordingQueue(() => Response.json({}));
  const client = createReviewsClient(queue, (async (operation: string, input: unknown) => {
    sent.push([operation, input]);
    return new Response(null, {status: 204});
  }) as never);
  await client.watch("w1", undefined, "visible", signal());
  await client.watch("w1", RunA, "focused", signal());
  await client.focus("sub-1", "hidden", signal());
  expect(sent).toEqual([["Watch", {tool: "mulgae", workspace: "w1", focus: "visible"}],
    ["Watch", {tool: "mulgae", workspace: "w1", review: RunA, focus: "focused"}], ["Focus", {subscription: "sub-1", focus: "hidden"}]]);
  expect(calls).toEqual([]);
});

test("classes map to one failure on both paths, and to one run panel state (§1.7)", () => {
  const table: [string, ReviewFailure, string][] = [
    ["target_missing", "targetMissing", "runMissing"],
    ["target_incompatible", "targetIncompatible", "unavailable"],
    ["refresh", "refresh", "refresh"],
    ["fix_request", "fixRequest", "unavailable"],
    ["denied", "denied", "denied"],
    ["empty", "resultGone", "resultGone"],
    ["operator_repair", "operatorRepair", "unavailable"],
    ["unavailable", "unavailable", "unavailable"],
    ["retry", "unavailable", "unavailable"],
    ["incompatible", "incompatible", "incompatible"],
  ];
  for (const [action, failure, panel] of table) {
    // The Watch frame path classifies error.class; the Invoke path a 502 body with the same class.
    expect(failureFromClass(action), action).toBe(failure);
    expect(classifyInvoke(502, {code: "x", class: action}), action).toBe(failure);
    expect(runPanelState(failure), action).toBe(panel as never);
  }
});

test("Invoke statuses classify (§1.7)", async () => {
  const cases: [string, Response | Error, ReviewFailure, number | undefined][] = [
    ["cadence", failure(429, "mulgae_cadence", "unavailable"), "cadence", undefined],
    ["resource_exhausted", failure(429, "resource_exhausted"), "busy", undefined],
    ["queue full", new InvokeQueueFull(), "busy", undefined],
    ["409", failure(409, "tool_incompatible", "incompatible"), "incompatible", undefined],
    ["400", failure(400, "invalid_request", "fix_request"), "invalid", undefined],
    ["401", failure(401, "unauthenticated"), "denied", undefined],
    ["403", failure(403, "denied", "denied"), "denied", undefined],
    ["502 runner", failure(502, "unavailable", "unavailable"), "unavailable", undefined],
    ["502 run_not_found", failure(502, "run_not_found", "target_missing"), "targetMissing", undefined],
    ["502 security_rejected", failure(502, "security_rejected", "fix_request"), "fixRequest", undefined],
    ["502 cursor_invalid", failure(502, "cursor_invalid", "refresh"), "refresh", undefined],
    ["503", failure(503, "unavailable", "unavailable"), "unavailable", undefined],
    ["transport", new TypeError("network"), "unavailable", undefined],
  ];
  for (const [name, answer, expected] of cases) {
    const {queue} = recordingQueue(() => { if (answer instanceof Error) throw answer; return answer; });
    const outcome = await createReviewsClient(queue, noRequest).status(W, RunA, signal());
    expect(outcome.ok ? "ok" : outcome.failure, name).toBe(expected);
  }
  const retry = (header: string) => Response.json({code: "mulgae_cadence", class: "unavailable"}, {status: 429, headers: {"Retry-After": header}});
  for (const [header, seconds] of [["7", 7], ["120", 30], ["x", undefined], ["0", undefined]] as const) {
    const {queue} = recordingQueue(() => retry(header));
    const outcome = await createReviewsClient(queue, noRequest).runs(W, signal(), RunsCursor);
    expect(!outcome.ok && outcome.retryAfter, header).toBe(seconds ?? (undefined as never));
  }
});

test("a 200 shape violation is incompatible, and an aborted read rejects", async () => {
  for (const data of [{omitted_count: 2 ** 53, runs: []}, {runs: []}, null]) {
    const {queue} = recordingQueue(() => result(data));
    expect(await createReviewsClient(queue, noRequest).runs(W, signal())).toMatchObject({ok: false, failure: "incompatible"});
  }
  const {queue: noObserved} = recordingQueue(() => Response.json({data: runsPage()}));
  expect(await createReviewsClient(noObserved, noRequest).runs(W, signal())).toMatchObject({ok: false, failure: "incompatible"});
  const {queue: badPage} = recordingQueue(() => result(runsPage(), {next: 7 as never}));
  expect(await createReviewsClient(badPage, noRequest).runs(W, signal())).toMatchObject({ok: false, failure: "incompatible"});
  const controller = new AbortController();
  const {queue} = recordingQueue(() => { controller.abort(); throw new DOMException("aborted", "AbortError"); });
  await expect(createReviewsClient(queue, noRequest).runs(W, controller.signal)).rejects.toBeDefined();
});

/** Every `tool: "mulgae"` object in a source, with its balanced text and operation values. */
export function mulgaeObjects(source: string) {
  const objects: {text: string; operations: string[]}[] = [];
  for (const match of source.matchAll(/\btool:\s*["']mulgae["']/g)) {
    const start = source.lastIndexOf("{", match.index);
    let depth = 0, end = start;
    for (; end < source.length; end++) {
      if (source[end] === "{") depth++;
      if (source[end] === "}" && --depth === 0) break;
    }
    const text = source.slice(start, end + 1);
    const top = text.slice(1, -1).replace(/\{[^{}]*\}/g, "{}");
    objects.push({text, operations: [...top.matchAll(/\boperation:\s*([^,;}]+)/g)].map(member => member[1]!.trim())});
  }
  return objects;
}

test("every Mulgae request object names one literal admitted read", () => {
  const reads = ["runs list", "status", "inspect", "findings", "read-finding", "read-report"];
  const dir = import.meta.dir;
  const files = readdirSync(dir).filter(name => /^reviews-.*\.tsx?$/.test(name) && !name.includes(".test.")).map(name => join(dir, name));
  files.push(join(dir, "platform/library-transport.ts"));
  let checked = 0;
  for (const file of files) {
    for (const object of mulgaeObjects(readFileSync(file, "utf8"))) {
      if (object.operations.length === 0) continue; // Watch objects carry no operation.
      expect(object.operations, `${file}: ${object.text}`).toHaveLength(1);
      const literal = object.operations[0]!;
      expect(/^["'][^"']+["']$/.test(literal), `${file}: ${literal}`).toBe(true);
      expect(reads, `${file}: ${literal}`).toContain(literal.slice(1, -1));
      checked++;
    }
  }
  expect(checked).toBe(14); // Six transport types and eight builders.
  const q = '"';
  expect(mulgaeObjects(`x({tool: ${q}mulgae${q}, operation: kind, cli: {RunID: r}})`)[0]!.operations).toEqual(["kind"]);
  expect(mulgaeObjects(`x({tool: ${q}mulgae${q}, cli: {operation: ${q}cancel${q}}, operation: ${q}status${q}})`)[0]!.operations).toEqual([`${q}status${q}`]);
});
