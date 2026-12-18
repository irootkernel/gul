import {expect, test} from "bun:test";
import {createCockpitInvokeQueue, InvokeQueueFull, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import {
  buildMemoListQuery,
  classifyMemoFailure,
  createMemosClient,
  isDefinitiveFirstExecuteRefusal,
} from "./memos-client";
import {
  composeMemosArea,
  defaultMemoFilters,
  matchesProjectedText,
  measureMemoPayloadBytes,
  MEMO_REQUEST_MAX_BYTES,
  parseMemoReceipt,
  validateMemoBody,
  validateMemoPayload,
  validateMemoQuery,
  validateMemoTitle,
  verifyMemoReceipt,
} from "./memos-model";
import type {CockpitInputs, CockpitRequest} from "./platform/library-transport";

const projId = "11111111-1111-4111-8111-111111111111";
const memoId = "22222222-2222-4222-8222-222222222222";
const sampleKey = "33333333-3333-4333-8333-333333333333";

const sampleMemoDetail = (overrides: Record<string, unknown> = {}) => ({
  id: memoId,
  projectId: projId,
  title: "Release checklist",
  body: "## Items\n- Check sockets",
  state: "open",
  rowVersion: 1,
  createdAt: "2026-12-16T10:00:00.000Z",
  updatedAt: "2026-12-16T10:00:00.000Z",
  closedAt: null,
  createdBy: {kind: "user", id: null},
  updatedBy: {kind: "user", id: null},
  closedBy: null,
  ...overrides,
});

const sampleMemoSummary = (overrides: Record<string, unknown> = {}) => ({
  id: memoId,
  projectId: projId,
  title: "Release checklist",
  state: "open",
  rowVersion: 1,
  createdAt: "2026-12-16T10:00:00.000Z",
  updatedAt: "2026-12-16T10:00:00.000Z",
  closedAt: null,
  projectSlug: "alpha",
  projectDisplayName: "Alpha Project",
  projectStatus: "active",
  bodyPreview: "## Items",
  bodyPreviewTruncated: true,
  ...overrides,
});

function recordingHarness(responder: (operation: keyof CockpitInputs, input: unknown) => Response | Promise<Response>) {
  const directCalls: {operation: keyof CockpitInputs; input: unknown}[] = [];
  const queuedCalls: {cls: InvokeClass; input: CockpitInputs["Invoke"]}[] = [];
  const request: CockpitRequest = async (operation, input, signal) => {
    signal.throwIfAborted();
    directCalls.push({operation, input});
    return responder(operation, input);
  };
  const baseQueue = createCockpitInvokeQueue(request);
  const queue: CockpitInvokeQueue = {
    invoke(cls, input, signal) {
      queuedCalls.push({cls, input});
      return baseQueue.invoke(cls, input, signal);
    },
    watchOpened: () => baseQueue.watchOpened(),
    stats: () => baseQueue.stats(),
  };
  return {client: createMemosClient(queue, request), directCalls, queuedCalls};
}

test("all 4 Memo/Identity reads route through CockpitInvokeQueue with closed queries and no asUser", async () => {
  const signal = new AbortController().signal;
  const {client, queuedCalls} = recordingHarness((_op, raw) => {
    const input = raw as {operation: string};
    switch (input.operation) {
      case "runtime.identity":
        return Response.json({data: {installationId: "inst-alpha", version: "0.1.6"}});
      case "project.list":
        return Response.json({
          data: [{project: {id: projId, slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}],
        });
      case "memo.list":
        return Response.json({
          data: {items: [sampleMemoSummary()], nextCursor: "data-cur"},
          page: {next_cursor: "page-cur"},
        });
      case "memo.get":
        return Response.json({data: sampleMemoDetail()});
      default:
        throw Error(`unexpected operation ${input.operation}`);
    }
  });

  const identity = await client.getIdentity(signal);
  expect(identity.ok && identity.value.installationId === "inst-alpha" && identity.value.version === "0.1.6").toBe(true);

  const projects = await client.listProjects(signal);
  expect(projects.ok && projects.value[0]?.project.id === projId).toBe(true);

  const list = await client.listMemos({projectId: projId, allProjects: false, state: "open", query: "CaseSensitive"}, signal, "c1");
  expect(list.ok).toBe(true);
  if (list.ok) {
    expect(list.value.items).toHaveLength(1);
    expect(list.value.nextCursor).toBe("page-cur");
  }

  const detail = await client.getMemo(memoId, signal, projId);
  expect(detail.ok && detail.value.id === memoId && detail.value.body.includes("Check sockets")).toBe(true);

  expect(queuedCalls.map(c => ({cls: c.cls, op: c.input.operation}))).toEqual([
    {cls: "inspect", op: "runtime.identity"},
    {cls: "list", op: "project.list"},
    {cls: "backfill", op: "memo.list"},
    {cls: "inspect", op: "memo.get"},
  ]);

  const listQuery = (queuedCalls[2]!.input as {arguments: {query: Record<string, string>}}).arguments.query;
  expect(listQuery).toEqual({
    state: "open",
    limit: "50",
    projectId: projId,
    query: "CaseSensitive",
    cursor: "c1",
  });
  expect("asUser" in listQuery).toBe(false);
  expect("allProjects" in listQuery).toBe(false);

  // Explicit allProjects clears projectId (projectId XOR allProjects="true").
  expect(buildMemoListQuery({...defaultMemoFilters, projectId: projId, allProjects: true, state: "all"})).toEqual({
    state: "all",
    limit: "50",
    allProjects: "true",
  });
});

test("all 5 Memo mutations bypass CockpitInvokeQueue, send exact sorage v0.1.6 keys, and use recover: true without Idempotency-Mode header", async () => {
  const signal = new AbortController().signal;
  const {client, directCalls, queuedCalls} = recordingHarness((_op, raw) => {
    const input = raw as {operation: string; recover?: boolean; arguments: {body: Record<string, unknown>}};
    const replayed = Boolean(input.recover);
    switch (input.operation) {
      case "memo.add":
        return Response.json({data: {memo: sampleMemoDetail({rowVersion: 1}), changed: true, replayed}});
      case "memo.update":
        return Response.json({data: {memo: sampleMemoDetail({title: "Edited", rowVersion: 2}), changed: true, replayed}});
      case "memo.done":
        return Response.json({data: {memo: sampleMemoDetail({state: "done", rowVersion: 3, closedAt: "2026-12-16T10:05:00.000Z"}), changed: true, replayed}});
      case "memo.dismiss":
        return Response.json({data: {memo: sampleMemoDetail({state: "dismissed", rowVersion: 4, closedAt: "2026-12-16T10:06:00.000Z"}), changed: true, replayed}});
      case "memo.reopen":
        return Response.json({data: {memo: sampleMemoDetail({state: "open", rowVersion: 5}), changed: true, replayed}});
      default:
        throw Error(`unexpected mutation ${input.operation}`);
    }
  });

  const rAdd = await client.addMemo({projectId: projId, title: "Release checklist", body: "## Items\n- Check sockets"}, sampleKey, signal);
  expect(rAdd.ok && rAdd.value.changed && !rAdd.value.replayed).toBe(true);

  const rAddReplay = await client.addMemo({projectId: projId, title: "Release checklist", body: "## Items\n- Check sockets"}, sampleKey, signal, true);
  expect(rAddReplay.ok && rAddReplay.value.replayed).toBe(true);

  const rUpd = await client.updateMemo(memoId, {expectedRowVersion: 1, title: "Edited"}, sampleKey, signal);
  expect(rUpd.ok && rUpd.value.memo.rowVersion === 2).toBe(true);

  const rDone = await client.doneMemo(memoId, 2, sampleKey, signal);
  expect(rDone.ok && rDone.value.memo.state === "done").toBe(true);

  const rDismiss = await client.dismissMemo(memoId, 3, sampleKey, signal);
  expect(rDismiss.ok && rDismiss.value.memo.state === "dismissed").toBe(true);

  const rReopen = await client.reopenMemo(memoId, 4, sampleKey, signal, true);
  expect(rReopen.ok && rReopen.value.memo.state === "open" && rReopen.value.replayed).toBe(true);

  // Zero queued calls for mutations!
  expect(queuedCalls).toHaveLength(0);
  expect(directCalls).toHaveLength(6);

  // Verify exact wire shapes and strict absence of asUser and browser-supplied headers.
  const serialized = JSON.stringify(directCalls);
  expect(serialized).not.toContain("asUser");
  expect(serialized).not.toContain("Idempotency-Mode");
  expect(serialized).not.toContain("idempotency-mode");

  const [addCall, addReplayCall, updCall, doneCall, dismissCall, reopenCall] = directCalls.map(c => c.input as Record<string, unknown>);
  expect(addCall).toEqual({
    tool: "sorage",
    operation: "memo.add",
    key: sampleKey,
    arguments: {body: {projectId: projId, title: "Release checklist", body: "## Items\n- Check sockets"}},
  });
  expect(addReplayCall!.recover).toBe(true);
  expect(updCall).toEqual({
    tool: "sorage",
    operation: "memo.update",
    key: sampleKey,
    arguments: {params: {id: memoId}, body: {expectedRowVersion: 1, title: "Edited"}},
  });
  expect(doneCall).toEqual({
    tool: "sorage",
    operation: "memo.done",
    key: sampleKey,
    arguments: {params: {id: memoId}, body: {expectedRowVersion: 2}},
  });
  expect(dismissCall).toEqual({
    tool: "sorage",
    operation: "memo.dismiss",
    key: sampleKey,
    arguments: {params: {id: memoId}, body: {expectedRowVersion: 3}},
  });
  expect(reopenCall).toEqual({
    tool: "sorage",
    operation: "memo.reopen",
    key: sampleKey,
    recover: true,
    arguments: {params: {id: memoId}, body: {expectedRowVersion: 4}},
  });
});

test("classifies Memo conflicts, replay errors, and definitive first-execute refusals accurately", () => {
  expect(classifyMemoFailure(409, {code: "ROW_VERSION_CONFLICT", class: "refresh"}).failure).toBe("conflict");
  expect(classifyMemoFailure(409, {code: "MEMO_CONFLICT", class: "refresh"}).failure).toBe("conflict");
  expect(classifyMemoFailure(409, {code: "MEMO_NOT_OPEN", class: "refresh"}).failure).toBe("memoNotOpen");
  expect(classifyMemoFailure(409, {code: "PROJECT_ARCHIVED", class: "refresh"}).failure).toBe("projectArchived");
  expect(classifyMemoFailure(409, {code: "MEMO_REPLAY_UNAVAILABLE", class: "reconcile"}).failure).toBe("replayUnavailable");
  expect(classifyMemoFailure(404, {code: "IDEMPOTENCY_NOT_FOUND", class: "target_missing"}).failure).toBe("idempotencyNotFound");
  expect(classifyMemoFailure(409, {code: "IDEMPOTENCY_CONFLICT", class: "fix_request"}).failure).toBe("idempotencyConflict");
  expect(classifyMemoFailure(413, {code: "MEMO_TOO_LARGE", class: "fix_request"}).failure).toBe("tooLarge");
  expect(classifyMemoFailure(422, {code: "MEMO_INVALID_INPUT", class: "fix_request"}).failure).toBe("invalidInput");
  expect(classifyMemoFailure(423, {code: "SERVICE_PAUSED", class: "retry"}).failure).toBe("busy");

  // Definitive first-execute refusals clear pending records; unknown/5xx/materializing do NOT.
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "conflict", code: "ROW_VERSION_CONFLICT", status: 409})).toBe(true);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "invalidInput", code: "MEMO_INVALID_INPUT", status: 422})).toBe(true);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "targetMissing", code: "MEMO_NOT_FOUND", status: 404})).toBe(true);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "denied", code: "FORBIDDEN_ACTOR", status: 403})).toBe(true);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "busy", code: "CONTENT_MATERIALIZING", status: 409})).toBe(false);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "unavailable", code: "STORAGE_INSPECTION_UNAVAILABLE", status: 503})).toBe(false);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "operatorRepair", code: "INTERNAL_ERROR", status: 500})).toBe(false);
  expect(isDefinitiveFirstExecuteRefusal({ok: false, failure: "unavailable", code: "", status: 0})).toBe(false);
});

test("enforces exact sorage v0.1.6 title, body, query, 512 KiB JSON cap, and receipt verification rules", () => {
  expect(validateMemoTitle("   ").valid).toBe(false);
  expect(validateMemoTitle("Line1\nLine2").reason).toBe("control");
  expect(validateMemoTitle("a".repeat(201)).reason).toBe("tooLongChars");
  expect(validateMemoTitle("가".repeat(200)).valid).toBe(true); // 200 scalars, 600 UTF-8 bytes <= 800
  expect(validateMemoTitle("😀".repeat(200)).valid).toBe(true); // 200 scalars, 800 UTF-8 bytes == 800
  expect(validateMemoTitle("😀".repeat(200) + " ").reason).toBe("tooLongBytes"); // 801 UTF-8 bytes > 800

  expect(validateMemoBody("ok\nmultiline").valid).toBe(true);
  expect(validateMemoBody("has\0nul").reason).toBe("nul");
  expect(validateMemoQuery("q".repeat(201)).valid).toBe(false);

  // Exact 512 KiB JSON serialization cap (including JSON wrapper overhead).
  const basePayload = {projectId: projId, title: "Big", body: ""};
  const overhead = measureMemoPayloadBytes(basePayload);
  const exactFit = {projectId: projId, title: "Big", body: "a".repeat(MEMO_REQUEST_MAX_BYTES - overhead)};
  const oneOver = {projectId: projId, title: "Big", body: "a".repeat(MEMO_REQUEST_MAX_BYTES - overhead + 1)};
  expect(measureMemoPayloadBytes(exactFit)).toBe(MEMO_REQUEST_MAX_BYTES);
  expect(validateMemoPayload("add", exactFit, projId, null)).toBe(true);
  expect(validateMemoPayload("add", oneOver, projId, null)).toBe(false);

  // Update requires at least title or body and rejects extra keys like asUser.
  expect(validateMemoPayload("update", {expectedRowVersion: 1}, projId, memoId)).toBe(false);
  expect(validateMemoPayload("update", {expectedRowVersion: 1, title: "Ok", asUser: true}, projId, memoId)).toBe(false);
  expect(validateMemoPayload("update", {expectedRowVersion: 1, title: "Ok"}, projId, memoId)).toBe(true);

  // Receipt correlation requires replayed: true on recovery and exact version progression.
  const receipt = parseMemoReceipt({memo: sampleMemoDetail({rowVersion: 2, title: "Ok"}), changed: true, replayed: false});
  expect(verifyMemoReceipt(receipt, "update", projId, memoId, {expectedRowVersion: 1, title: "Ok"}, false)).toBe(true);
  expect(verifyMemoReceipt(receipt, "update", projId, memoId, {expectedRowVersion: 1, title: "Ok"}, true)).toBe(false);
  expect(verifyMemoReceipt({...receipt, replayed: true}, "update", projId, memoId, {expectedRowVersion: 1, title: "Ok"}, true)).toBe(true);
});

test("matchesProjectedText and verifyMemoReceipt accept Gul R3-09 redacted receipts while rejecting unrelated text", () => {
  // Host-path redaction (`RedactHostPaths` -> `[path redacted]`).
  expect(matchesProjectedText("Leak /Users/canary/secret/doc.md", "Leak [path redacted]")).toBe(true);
  expect(matchesProjectedText("Check /Users/a and /tmp/b done", "Check [path redacted] and [path redacted] done")).toBe(true);
  expect(matchesProjectedText("Open file:///Users/a/b.txt", "Open [path redacted]")).toBe(true);
  expect(matchesProjectedText("Open C:\\Users\\alice\\doc.txt", "Open [path redacted]")).toBe(true);
  expect(matchesProjectedText("Open ~/secrets/key", "Open [path redacted]")).toBe(true);
  expect(matchesProjectedText("Encoded %2FUsers%2Falice%2Fdoc", "Encoded [path redacted]")).toBe(true);
  expect(matchesProjectedText("Plain title", "[path redacted]")).toBe(false);
  expect(matchesProjectedText("Check plain and /tmp/b done", "Check [path redacted] and [path redacted] done")).toBe(false);
  expect(matchesProjectedText("Leak /Users/canary/secret/doc.md", "Other [path redacted]")).toBe(false);
  expect(matchesProjectedText("Leak ", "Leak [path redacted]")).toBe(false);
  expect(matchesProjectedText("Plain title", "Different title")).toBe(false);

  // Mixed literal "[path redacted]" markers + host-path redactions (T3-R3-02) and distinct adjacent spans (T3-R3-03).
  expect(matchesProjectedText("Old [path redacted] new /tmp/new.log", "Old [path redacted] new [path redacted]")).toBe(true);
  expect(matchesProjectedText("Old [path redacted] and plain", "Old [path redacted] and [path redacted]")).toBe(false);
  expect(matchesProjectedText("/tmp/a", "[path redacted][path redacted]")).toBe(false);
  expect(matchesProjectedText("/tmp/a/b/c", "[path redacted][path redacted]")).toBe(false);
  expect(matchesProjectedText("[path redacted]", "[path redacted][path redacted]")).toBe(false);
  expect(matchesProjectedText("/tmp/a /tmp/b", "[path redacted] [path redacted]")).toBe(true);
  expect(matchesProjectedText("[path redacted]/tmp/a", "[path redacted][path redacted]")).toBe(true);
  expect(matchesProjectedText("/tmp/a[path redacted]", "[path redacted][path redacted]")).toBe(true);
  expect(matchesProjectedText("Prefix [path redacted] /Users/a/My Folder/file.txt suffix", "Prefix [path redacted] [path redacted] suffix")).toBe(true);

  // Private-ref omission (`IsPrivateRef` -> omitted / `""`).
  expect(matchesProjectedText("aq:sorage:token:abc123", "")).toBe(true);
  expect(matchesProjectedText("Bearer super-secret-token", "")).toBe(true);
  expect(matchesProjectedText("Ordinary title", "")).toBe(false);

  // Add receipt with redacted title & body succeeds on both execute and replay.
  const addPayload = {projectId: projId, title: "Leak /Users/canary/secret/doc.md", body: "Inspect /tmp/trace.log now"};
  const addReceipt = parseMemoReceipt({
    memo: sampleMemoDetail({rowVersion: 1, title: "Leak [path redacted]", body: "Inspect [path redacted] now"}),
    changed: true,
    replayed: false,
  });
  expect(verifyMemoReceipt(addReceipt, "add", projId, null, addPayload, false)).toBe(true);
  expect(verifyMemoReceipt({...addReceipt, replayed: true}, "add", projId, null, addPayload, true)).toBe(true);
  // Structural mismatch still fails even when text matches.
  expect(verifyMemoReceipt(addReceipt, "add", projId, null, addPayload, true)).toBe(false);
  // Unrelated redacted text still fails.
  const badAddReceipt = parseMemoReceipt({
    memo: sampleMemoDetail({rowVersion: 1, title: "Unrelated [path redacted]", body: "Inspect [path redacted] now"}),
    changed: true,
    replayed: false,
  });
  expect(verifyMemoReceipt(badAddReceipt, "add", projId, null, addPayload, false)).toBe(false);

  // Update receipt with redacted body-only payload succeeds without needing title in payload.
  const updReceipt = parseMemoReceipt({
    memo: sampleMemoDetail({rowVersion: 3, title: "Leak [path redacted]", body: "Updated /tmp -> [path redacted]"}),
    changed: true,
    replayed: true,
  });
  expect(verifyMemoReceipt(updReceipt, "update", projId, memoId, {expectedRowVersion: 2, body: "Updated /tmp -> /var/log/a"}, true)).toBe(true);

  // Mixed literal "[path redacted]" + redacted host path passes verifyMemoReceipt on both execute and replay.
  const mixedReceipt = parseMemoReceipt({
    memo: sampleMemoDetail({rowVersion: 4, title: "Old [path redacted] new [path redacted]", body: "Body"}),
    changed: true,
    replayed: false,
  });
  expect(verifyMemoReceipt(mixedReceipt, "update", projId, memoId, {expectedRowVersion: 3, title: "Old [path redacted] new /tmp/new.log"}, false)).toBe(true);
  expect(verifyMemoReceipt({...mixedReceipt, replayed: true}, "update", projId, memoId, {expectedRowVersion: 3, title: "Old [path redacted] new /tmp/new.log"}, true)).toBe(true);
});

test("T3-R4-01: iterative matchesProjectedText and verifyMemoReceipt handle 6,000-line and 25,000-line redacted receipts without recursion or budget exhaustion", () => {
  for (const lineCount of [6_000, 25_000]) {
    const submittedLines = Array.from({length: lineCount}, (_, i) => `/tmp/${i}`).join("\n") + "\n";
    const redactedLines = "[path redacted]\n".repeat(lineCount);
    const payload = {expectedRowVersion: 1, body: submittedLines};

    expect(measureMemoPayloadBytes(payload)).toBeLessThanOrEqual(MEMO_REQUEST_MAX_BYTES);
    expect(validateMemoPayload("update", payload, projId, memoId)).toBe(true);
    expect(matchesProjectedText(submittedLines, redactedLines)).toBe(true);

    const receipt = parseMemoReceipt({
      memo: sampleMemoDetail({rowVersion: 2, body: redactedLines}),
      changed: true,
      replayed: false,
    });
    expect(verifyMemoReceipt(receipt, "update", projId, memoId, payload, false)).toBe(true);
    expect(verifyMemoReceipt({...receipt, replayed: true}, "update", projId, memoId, payload, true)).toBe(true);

    // Trailing non-path mismatch fails cleanly without throwing or hanging.
    const invalidSubmitted = Array.from({length: lineCount - 1}, (_, i) => `/tmp/${i}`).join("\n") + "\nplain\n";
    expect(matchesProjectedText(invalidSubmitted, redactedLines)).toBe(false);
  }

  // Long valid body that also requires an ambiguous trailing backtrack still succeeds iteratively.
  const prefixSubmitted = Array.from({length: 25_000}, (_, i) => `/tmp/${i}`).join("\n") + "\n/tmp/a x [path redacted] x [path redacted]";
  const prefixReturned = "[path redacted]\n".repeat(25_000) + "[path redacted] x [path redacted]";
  expect(matchesProjectedText(prefixSubmitted, prefixReturned)).toBe(true);
});

test("composeMemosArea maps initial busy health directly to busy before bootstrap", () => {
  expect(composeMemosArea("busy", undefined, false)).toBe("busy");
  expect(composeMemosArea("busy", undefined, true)).toBe("ready");
  expect(composeMemosArea("usable", "unavailable", false)).toBe("unavailable");
  expect(composeMemosArea("usable", undefined, true)).toBe("ready");
});

test("maps InvokeQueueFull on reads to busy without throwing", async () => {
  const fullQueue: CockpitInvokeQueue = {
    invoke() { return Promise.reject(new InvokeQueueFull()); },
    watchOpened: () => () => {},
    stats: () => ({inFlight: 0, maxInFlight: 2, queued: 0, budgetRetries: 0}),
  };
  const client = createMemosClient(fullQueue, async () => { throw Error("unused"); });
  const outcome = await client.listProjects(new AbortController().signal);
  expect(outcome).toMatchObject({ok: false, failure: "busy", code: "", status: 0});
});
