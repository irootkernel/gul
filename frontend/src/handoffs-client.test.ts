import {expect, test} from "bun:test";
import {createCockpitInvokeQueue, InvokeQueueFull, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import {artifactIdentityMatches, classifySorageFailure, createHandoffsClient, normalizeEtag, sha256Hex} from "./handoffs-client";
import {classifyArtifactPreview, defaultHandoffFilters, MAX_INLINE_ARTIFACT_BYTES, parseHandoff, safeDownloadFilename} from "./handoffs-model";
import type {CockpitInputs, CockpitRequest} from "./platform/library-transport";

const sampleHandoff = (overrides: Record<string, unknown> = {}) => ({
  id: "h-001",
  title: "API Contract Handoff",
  senderKind: "registered_project",
  senderProjectId: "p-alpha",
  senderProjectSlug: "alpha",
  recipientProjectId: "p-beta",
  recipientProjectSlug: "beta",
  revision: 2,
  rowVersion: 5,
  reviewState: "awaiting_recipient",
  firstFetchedAt: null,
  pinned: false,
  archivedAt: null,
  deletedAt: null,
  createdAt: "2026-12-16T10:00:00Z",
  updatedAt: "2026-12-16T10:05:00Z",
  pendingDeletionRequest: false,
  hasReviewNote: true,
  currentArtifact: {
    id: "art-1",
    mimeType: "text/markdown",
    sizeBytes: 42,
    sha256: "a".repeat(64),
    originalName: "contract.md",
    materialized: true,
  },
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
  return {client: createHandoffsClient(queue, request), directCalls, queuedCalls};
}

test("all 6 Sorage read-only operations route through CockpitInvokeQueue and parse projected shapes", async () => {
  const signal = new AbortController().signal;
  const {client, queuedCalls} = recordingHarness((_op, raw) => {
    const input = raw as {operation: string};
    switch (input.operation) {
      case "project.list":
        return Response.json({
          data: [{project: {id: "p-alpha", slug: "alpha", displayName: "Alpha", status: "active"}, bindingCount: 1, unbound: false}],
        });
      case "handoff.list":
        return Response.json({
          data: {handoffs: [sampleHandoff()], nextCursor: "data-cur"},
          page: {next_cursor: "page-cur"},
        });
      case "handoff.get":
        return Response.json({data: sampleHandoff()});
      case "handoff.artifact":
        return Response.json({data: {artifact: sampleHandoff().currentArtifact}});
      case "handoff.review_note.get":
        return Response.json({data: null});
      case "handoff.events":
        return Response.json({data: [{id: "ev-1", eventType: "HANDOFF_CREATED", actorKind: "project", actorId: "p-alpha", rowVersion: 1, createdAt: "2026-12-16T10:00:00Z"}]});
      default:
        throw Error(`unexpected operation ${input.operation}`);
    }
  });

  const projects = await client.listProjects(signal);
  expect(projects.ok).toBe(true);
  if (projects.ok) expect(projects.value[0]?.project.slug).toBe("alpha");

  const list = await client.listHandoffs({...defaultHandoffFilters, state: "awaiting_recipient", sender: "alpha", recipient: "beta", includeArchived: true, includeDeleted: true}, signal, "c1");
  expect(list.ok).toBe(true);
  if (list.ok) {
    expect(list.value.handoffs).toHaveLength(1);
    expect(list.value.nextCursor).toBe("page-cur");
  }

  const got = await client.getHandoff("h-001", signal);
  expect(got.ok && got.value.revision === 2 && got.value.rowVersion === 5).toBe(true);

  const art = await client.getArtifact("h-001", signal);
  expect(art.ok && art.value?.originalName === "contract.md").toBe(true);

  const note = await client.getReviewNote("h-001", signal);
  expect(note.ok && note.value === null).toBe(true);

  const events = await client.getEvents("h-001", signal);
  expect(events.ok && events.value[0]?.eventType === "HANDOFF_CREATED").toBe(true);

  expect(queuedCalls.map(c => ({cls: c.cls, op: c.input.operation}))).toEqual([
    {cls: "list", op: "project.list"},
    {cls: "backfill", op: "handoff.list"},
    {cls: "inspect", op: "handoff.get"},
    {cls: "inspect", op: "handoff.artifact"},
    {cls: "inspect", op: "handoff.review_note.get"},
    {cls: "inspect", op: "handoff.events"},
  ]);
  expect((queuedCalls[1]!.input as {arguments?: {query?: Record<string, string>}}).arguments?.query).toEqual({
    limit: "50",
    state: "awaiting_recipient",
    sender: "alpha",
    recipient: "beta",
    includeArchived: "true",
    includeDeleted: "true",
    cursor: "c1",
  });
  expect(parseHandoff({id: "h-default", revision: 1, rowVersion: 1}).reviewState).toBe("awaiting_recipient");
});

test("handoff.content routes directly via Cockpit/Download, computes SHA-256 & ETag, and catches stream consumption errors", async () => {
  const signal = new AbortController().signal;
  const payload = new TextEncoder().encode("# Hello\nSafe body\n");
  const expectedSha = await sha256Hex(payload);
  const {client, directCalls, queuedCalls} = recordingHarness((op, _input) => {
    expect(op).toBe("Download");
    return new Response(payload, {
      status: 200,
      headers: {
        "Content-Type": "application/octet-stream",
        "Content-Disposition": 'attachment; filename="artifact"',
        "ETag": `W/"${expectedSha}"`,
      },
    });
  });

  const result = await client.downloadContent("h-001", signal);
  expect(queuedCalls).toHaveLength(0);
  expect(directCalls).toEqual([{
    operation: "Download",
    input: {tool: "sorage", operation: "handoff.content", arguments: {params: {id: "h-001"}}},
  }]);
  expect(result.ok).toBe(true);
  if (result.ok) {
    expect(new TextDecoder().decode(result.value.bytes)).toBe("# Hello\nSafe body\n");
    expect(result.value.sha256).toBe(expectedSha);
    expect(result.value.normalizedEtag).toBe(expectedSha);
    expect(artifactIdentityMatches(expectedSha, result.value)).toBe(true);
    expect(artifactIdentityMatches(null, result.value)).toBe(false);
    expect(artifactIdentityMatches("0".repeat(64), result.value)).toBe(false);
    expect(artifactIdentityMatches(expectedSha, {...result.value, normalizedEtag: "f".repeat(64)})).toBe(false);
  }
  expect(normalizeEtag(`W/"${expectedSha}"`)).toBe(expectedSha);
  expect(normalizeEtag(`"${expectedSha}"`)).toBe(expectedSha);

  // Stream failure after HTTP 200 headers returns transferFailed with readMayHaveOccurred: true.
  const brokenStream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.error(new TypeError("network disconnected"));
    },
  });
  const broken = recordingHarness(() => new Response(brokenStream, {status: 200}));
  const failed = await broken.client.downloadContent("h-001", signal);
  expect(failed.ok).toBe(false);
  if (!failed.ok) {
    expect(failed.failure).toBe("transferFailed");
    expect(failed.readMayHaveOccurred).toBe(true);
  }
});

test("all 10 first-release remote actions send exact preconditions directly without CockpitInvokeQueue", async () => {
  const signal = new AbortController().signal;
  const {client, directCalls, queuedCalls} = recordingHarness((_op, raw) => {
    const req = raw as {operation: string};
    if (req.operation === "handoff.review_note.remove") {
      return Response.json({data: {handoff: {id: "h-001", reviewState: "awaiting_recipient", revision: 2, rowVersion: 6}}});
    }
    return Response.json({data: {handoffId: "h-001", reviewState: "accepted", revision: 2, rowVersion: 6, pinned: true}});
  });

  expect((await client.accept("h-001", 2, 5, signal)).ok).toBe(true);
  expect((await client.decline("h-001", "needs changes", 5, signal)).ok).toBe(true);
  expect((await client.pin("h-001", 5, signal)).ok).toBe(true);
  expect((await client.unpin("h-001", 6, signal)).ok).toBe(true);
  expect((await client.archive("h-001", 7, signal)).ok).toBe(true);
  expect((await client.unarchive("h-001", 8, signal)).ok).toBe(true);
  expect((await client.deletionRequest("h-001", 9, signal)).ok).toBe(true);
  expect((await client.deletionApprove("h-001", 10, true, signal, "11111111-1111-4111-8111-111111111111")).ok).toBe(true);
  expect((await client.deletionApprove("h-002", 10, false, signal, "22222222-2222-4222-8222-222222222222")).ok).toBe(true);
  expect((await client.deletionReject("h-001", 10, "keep", signal)).ok).toBe(true);
  expect((await client.removeReviewNote("h-001", 11, signal)).ok).toBe(true);

  expect(queuedCalls).toHaveLength(0);
  expect(directCalls).toEqual([
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.accept", arguments: {params: {id: "h-001"}, body: {expectedRevision: 2, expectedRowVersion: 5}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.decline", arguments: {params: {id: "h-001"}, body: {reason: "needs changes", expectedRowVersion: 5}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.pin", arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 5}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.unpin", arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 6}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.archive", arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 7}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.unarchive", arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 8}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.deletion_request", arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 9}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.deletion_approve", confirmed: true, key: "11111111-1111-4111-8111-111111111111", arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 10, confirm: true, confirmPinned: "h-001"}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.deletion_approve", confirmed: true, key: "22222222-2222-4222-8222-222222222222", arguments: {params: {id: "h-002"}, body: {expectedRowVersion: 10, confirm: true}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.deletion_reject", confirmed: true, arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 10, reason: "keep"}}}},
    {operation: "Invoke", input: {tool: "sorage", operation: "handoff.review_note.remove", confirmed: true, arguments: {params: {id: "h-001"}, body: {expectedRowVersion: 11, confirm: true}}}},
  ]);
  for (const call of directCalls) {
    expect("confirmation" in (call.input as Record<string, unknown>)).toBe(false);
  }
});

test("error classification separates version conflicts from state refusals and covers step-up, pinned confirmation, cursors, queue saturation, and outages", async () => {
  expect(classifySorageFailure(409, {code: "ROW_VERSION_CONFLICT", class: "refresh"}).failure).toBe("conflict");
  expect(classifySorageFailure(409, {code: "REVISION_CONFLICT", class: "refresh"}).failure).toBe("conflict");
  expect(classifySorageFailure(409, {code: "HANDOFF_NOT_TERMINAL", class: "refresh"}).failure).toBe("stateConflict");
  expect(classifySorageFailure(409, {code: "HANDOFF_ARCHIVE_INVALID", class: "refresh"}).failure).toBe("stateConflict");
  expect(classifySorageFailure(409, {code: "REVIEW_NOTE_BLOCKS_ACCEPT", class: "refresh"}).failure).toBe("stateConflict");
  expect(classifySorageFailure(422, {code: "CURSOR_INVALID", class: "refresh"}).failure).toBe("cursorInvalid");
  expect(classifySorageFailure(422, {code: "PINNED_DELETE_CONFIRMATION", class: "fix_request"}).failure).toBe("pinnedConfirmRequired");
  expect(classifySorageFailure(403, {code: "denied", class: "denied"}, {destructive: true}).failure).toBe("stepUpRequired");
  expect(classifySorageFailure(403, {code: "step_up_required", class: "denied"}, {destructive: true}).failure).toBe("stepUpRequired");
  expect(classifySorageFailure(403, {code: "FORBIDDEN_ACTOR", class: "denied"}, {destructive: true}).failure).toBe("denied");
  expect(classifySorageFailure(403, {code: "denied", class: "denied"}, {destructive: false}).failure).toBe("denied");
  expect(classifySorageFailure(404, {code: "HANDOFF_NOT_FOUND", class: "target_missing"}).failure).toBe("targetMissing");
  expect(classifySorageFailure(429, {code: "resource_exhausted"}).failure).toBe("busy");
  expect(classifySorageFailure(423, {code: "SERVICE_PAUSED", class: "retry"}).failure).toBe("busy");
  expect(classifySorageFailure(409, {code: "VAULT_SCHEMA_UNSUPPORTED", class: "incompatible"}).failure).toBe("incompatible");
  expect(classifySorageFailure(503, {code: "DAEMON_UNAVAILABLE", class: "unavailable"}).failure).toBe("unavailable");

  const fullQueue: CockpitInvokeQueue = {
    invoke: async () => { throw new InvokeQueueFull(); },
    watchOpened: () => () => {},
    stats: () => ({inFlight: 0, maxInFlight: 0, queued: 64, budgetRetries: 0}),
  };
  const client = createHandoffsClient(fullQueue, async () => { throw Error("unused"); });
  const outcome = await client.listProjects(new AbortController().signal);
  expect(outcome.ok).toBe(false);
  if (!outcome.ok) expect(outcome.failure).toBe("busy");
});

test("artifact preview classification strictly blocks HTML/SVG/scripts/binaries/oversized and sanitizes filenames", () => {
  const base = {id: "a", sha256: "0".repeat(64), materialized: true};
  expect(classifyArtifactPreview({...base, mimeType: "text/markdown", sizeBytes: 100, originalName: "doc.md"})).toBe("markdown");
  expect(classifyArtifactPreview({...base, mimeType: "text/plain; charset=utf-8", sizeBytes: 100, originalName: "notes.txt"})).toBe("plain");
  expect(classifyArtifactPreview({...base, mimeType: "text/html", sizeBytes: 100, originalName: "page.html"})).toBe("download-only");
  expect(classifyArtifactPreview({...base, mimeType: "application/xhtml+xml", sizeBytes: 100, originalName: "page.xhtml"})).toBe("download-only");
  expect(classifyArtifactPreview({...base, mimeType: "image/svg+xml", sizeBytes: 100, originalName: "vector.svg"})).toBe("download-only");
  expect(classifyArtifactPreview({...base, mimeType: "text/plain", sizeBytes: 100, originalName: "disguised.html"})).toBe("download-only");
  expect(classifyArtifactPreview({...base, mimeType: "application/pdf", sizeBytes: 100, originalName: "spec.pdf"})).toBe("download-only");
  expect(classifyArtifactPreview({...base, mimeType: "text/markdown", sizeBytes: MAX_INLINE_ARTIFACT_BYTES + 1, originalName: "huge.md"})).toBe("download-only");

  expect(safeDownloadFilename("../../../etc/passwd", null)).toBe("passwd");
  expect(safeDownloadFilename("report\u202e.html", null)).toBe("report.html");
  expect(safeDownloadFilename(null, 'attachment; filename="artifact.md"')).toBe("artifact.md");
  expect(safeDownloadFilename(null, "attachment; filename*=UTF-8''%ED%95%9C%EA%B8%80.md")).toBe("한글.md");
});
