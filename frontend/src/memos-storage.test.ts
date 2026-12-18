import {expect, test} from "bun:test";
import {createCockpitInvokeQueue} from "./cockpit-invoke-queue";
import {createMemosClient} from "./memos-client";
import {MemoRecoveryController} from "./memos-recovery";
import {
  FALLBACK_TITLE_PREVIEW,
  isValidDraftRecord,
  MAX_ABANDONED_NOTICES,
  MEMO_DRAFT_STORAGE_KEY,
  MEMO_RECOVERY_STORAGE_KEY,
  sanitizeTitlePreview,
  type AbandonedMemoNotice,
  type StorageLike,
} from "./memos-storage";
import type {CockpitInputs, CockpitRequest} from "./platform/library-transport";

const projId = "11111111-1111-4111-8111-111111111111";
const memoId = "22222222-2222-4222-8222-222222222222";
const instA = "inst-sorage-alpha";
const instB = "inst-sorage-beta";

function createMemoryStorage(options: {failSet?: boolean; silentDrop?: boolean} = {}): StorageLike & {data: Map<string, string>} {
  const data = new Map<string, string>();
  return {
    data,
    getItem(key: string) {
      return data.has(key) ? data.get(key)! : null;
    },
    setItem(key: string, value: string) {
      if (options.failSet) throw new Error("QuotaExceededError");
      if (options.silentDrop) return;
      data.set(key, value);
    },
    removeItem(key: string) {
      data.delete(key);
    },
  };
}

function makeClient(responder: (operation: keyof CockpitInputs, input: Record<string, unknown>) => Response | Promise<Response>) {
  const calls: {operation: keyof CockpitInputs; input: Record<string, unknown>}[] = [];
  const request: CockpitRequest = async (operation, input, signal) => {
    signal.throwIfAborted();
    const record = input as Record<string, unknown>;
    calls.push({operation, input: record});
    return responder(operation, record);
  };
  const queue = createCockpitInvokeQueue(request);
  return {client: createMemosClient(queue, request), calls};
}

function seqKeyGenerator(prefix = "44444444-4444-4444-8444-"): () => string {
  let n = 0;
  return () => `${prefix}${String(++n).padStart(12, "0")}`;
}

test("R2-20 fail-closed BEFORE first dispatch when sessionStorage throws or silently drops writes", async () => {
  for (const mode of [{failSet: true}, {silentDrop: true}]) {
    const storage = createMemoryStorage(mode);
    const {client, calls} = makeClient((_op, input) => {
      if (input.operation === "runtime.identity") {
        return Response.json({data: {installationId: instA, version: "0.1.6"}});
      }
      throw new Error("MUST NOT DISPATCH MUTATION WHEN STORAGE FAILS!");
    });
    const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
    const result = await controller.startMutation(client, {
      operation: "add",
      projectId: projId,
      memoId: null,
      titlePreview: "Important Note",
      payload: {projectId: projId, title: "Important Note", body: "Never lose this"},
    }, new AbortController().signal);

    expect(result).toEqual({kind: "storage_persist_failed", unsent: true});
    expect(controller.getSnapshot().writeBlocked).toBe(true);
    expect(controller.getSnapshot().storageError).toBe("persist_failed");
    expect(controller.getSnapshot().unsentMaterial?.dispatched).toBe(false);
    // Only runtime.identity ran; ZERO memo.add mutation was dispatched!
    expect(calls.map(c => c.input.operation)).toEqual(["runtime.identity"]);
  }
});

test("R2-20 fail-closed when sessionStorage is unavailable (null) or corrupt JSON", async () => {
  const {client, calls} = makeClient(() => {
    throw new Error("should not call network when storageError is set");
  });

  const unavailable = new MemoRecoveryController({storage: null});
  expect(unavailable.getSnapshot().storageError).toBe("unavailable");
  expect(unavailable.getSnapshot().writeBlocked).toBe(true);
  expect(await unavailable.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "X",
    payload: {projectId: projId, title: "X", body: ""},
  }, new AbortController().signal)).toEqual({kind: "blocked"});
  expect(calls).toHaveLength(0);

  const corruptStorage = createMemoryStorage();
  corruptStorage.data.set(MEMO_RECOVERY_STORAGE_KEY, "{not valid json");
  const corrupt = new MemoRecoveryController({storage: corruptStorage});
  expect(corrupt.getSnapshot().storageError).toBe("corrupt");
  expect(corrupt.getSnapshot().writeBlocked).toBe(true);
});

test("R2-20 persists pending record BEFORE dispatch, survives tab reload, blocks concurrent writes, and recovers strictly via replay-only", async () => {
  const storage = createMemoryStorage();
  let observedStorageDuringAdd: string | null = null;
  let failFirstExecute = true;
  let currentInst = instA;

  const {client, calls} = makeClient((_op, input) => {
    if (input.operation === "runtime.identity") {
      return Response.json({data: {installationId: currentInst, version: "0.1.6"}});
    }
    if (input.operation === "memo.add") {
      if (!input.recover) {
        observedStorageDuringAdd = storage.getItem(MEMO_RECOVERY_STORAGE_KEY);
        if (failFirstExecute) {
          failFirstExecute = false;
          return Promise.reject(new Error("network timeout"));
        }
      }
      expect(input.recover).toBe(true);
      return Response.json({
        data: {
          memo: {
            id: memoId,
            projectId: projId,
            title: "Durable Note",
            body: "Full text",
            state: "open",
            rowVersion: 1,
            createdAt: "2026-12-16T10:00:00.000Z",
            updatedAt: "2026-12-16T10:00:00.000Z",
            closedAt: null,
            createdBy: {kind: "user", id: null},
            updatedBy: {kind: "user", id: null},
            closedBy: null,
          },
          changed: true,
          replayed: true,
        },
      });
    }
    throw new Error(`unexpected op ${String(input.operation)}`);
  });

  const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  controller.saveDraft({
    mode: "create",
    projectId: projId,
    memoId: null,
    baseRowVersion: null,
    title: "Durable Note",
    body: "Full text",
  });

  const first = await controller.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "Durable Note",
    payload: {projectId: projId, title: "Durable Note", body: "Full text"},
  }, new AbortController().signal);

  expect(first).toEqual({
    kind: "uncertain",
    code: "",
    reason: "network",
    errorMeta: {operation: "sorage.memo.add", code: "unavailable", source: "client"},
  });
  expect(observedStorageDuringAdd).not.toBeNull();
  const persistedDuringCall = JSON.parse(observedStorageDuringAdd!);
  expect(persistedDuringCall.active.installationId).toBe(instA);
  expect(persistedDuringCall.active.dispatched).toBe(true);
  expect(persistedDuringCall.active.attemptCount).toBe(1);

  // Simulate full browser tab reload: instantiate a fresh controller against the same sessionStorage!
  const reloaded = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  expect(reloaded.getSnapshot().writeBlocked).toBe(true);
  expect(reloaded.getSnapshot().record.active?.status).toBe("uncertain");
  expect(reloaded.getSnapshot().draft?.title).toBe("Durable Note");

  // Another Memo mutation MUST be blocked tab-wide!
  const blocked = await reloaded.startMutation(client, {
    operation: "done",
    projectId: projId,
    memoId,
    titlePreview: "Other",
    payload: {expectedRowVersion: 1},
  }, new AbortController().signal);
  expect(blocked).toEqual({kind: "blocked"});

  // Installation mismatch guard: switching to instB MUST block replay-only BEFORE dispatching!
  currentInst = instB;
  const callsBeforeMismatch = calls.length;
  const mismatch = await reloaded.recoverPending(client, new AbortController().signal);
  expect(mismatch).toEqual({kind: "installation_mismatch", expected: instA, actual: instB});
  expect(reloaded.getSnapshot().installationMismatch).toEqual({expected: instA, actual: instB});
  // Only runtime.identity was called; NO memo.add replay sent to wrong installation!
  expect(calls.slice(callsBeforeMismatch).map(c => c.input.operation)).toEqual(["runtime.identity"]);

  // Restore matching installation -> replay-only recovers and settles pending record + matching draft!
  currentInst = instA;
  const recovered = await reloaded.recoverPending(client, new AbortController().signal);
  expect(recovered).toEqual({kind: "committed", operation: "add", replayed: true, memoId});
  expect(reloaded.getSnapshot().writeBlocked).toBe(false);
  expect(reloaded.getSnapshot().record.active).toBeNull();
  expect(reloaded.getSnapshot().draft).toBeNull();
  expect(storage.getItem(MEMO_DRAFT_STORAGE_KEY)).toBeNull();
});

test("R2-20 replay-only MEMO_REPLAY_UNAVAILABLE (real sorage v0.1.6) stays uncertain; conditional forward-compat synthetic 404 IDEMPOTENCY_NOT_FOUND unlocks explicit retry guarded by installationId", async () => {
  const storage = createMemoryStorage();
  let mode: "fail" | "replay_unavailable" | "not_found" | "commit" | "conflict" = "fail";
  let currentInst = instA;
  let failIdentity = false;

  const {client, calls} = makeClient((_op, input) => {
    if (input.operation === "runtime.identity") {
      if (failIdentity) return Response.json({code: "UNAVAILABLE"}, {status: 503});
      return Response.json({data: {installationId: currentInst, version: "0.1.6"}});
    }
    if (input.operation === "memo.add") {
      if (mode === "fail") return Response.json({code: "INTERNAL_ERROR", class: "operator_repair"}, {status: 500});
      if (mode === "replay_unavailable") {
        expect(input.recover).toBe(true);
        return Response.json(
          {code: "MEMO_REPLAY_UNAVAILABLE", class: "reconcile"},
          {status: 409, headers: {"X-Gul-Request-Id": "77777777-8888-9999-aaaa-bbbbbbbbbbbb"}},
        );
      }
      if (mode === "not_found") {
        expect(input.recover).toBe(true);
        return Response.json({code: "IDEMPOTENCY_NOT_FOUND", class: "target_missing"}, {status: 404});
      }
      if (mode === "conflict") {
        expect(input.recover).toBeUndefined();
        return Response.json({code: "PROJECT_ARCHIVED", class: "refresh"}, {status: 409});
      }
      expect(input.recover).toBeUndefined();
      return Response.json({
        data: {
          memo: {
            id: memoId,
            projectId: projId,
            title: "Retryable",
            body: "Body",
            state: "open",
            rowVersion: 1,
            createdAt: "2026-12-16T10:00:00.000Z",
            updatedAt: "2026-12-16T10:00:00.000Z",
            closedAt: null,
            createdBy: {kind: "user", id: null},
            updatedBy: {kind: "user", id: null},
            closedBy: null,
          },
          changed: true,
          replayed: false,
        },
      });
    }
    throw new Error(`unexpected op ${String(input.operation)}`);
  });

  const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  const signal = new AbortController().signal;
  await controller.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "Retryable",
    payload: {projectId: projId, title: "Retryable", body: "Body"},
  }, signal);
  expect(controller.getSnapshot().record.active?.status).toBe("uncertain");

  // Real sorage v0.1.6 missing/expired replay response: 409 MEMO_REPLAY_UNAVAILABLE -> MUST stay uncertain!
  mode = "replay_unavailable";
  const r1 = await controller.recoverPending(client, signal);
  expect(r1).toEqual({
    kind: "uncertain",
    code: "MEMO_REPLAY_UNAVAILABLE",
    reason: "replay_unavailable",
    errorMeta: {
      operation: "sorage.memo.add",
      status: 409,
      code: "MEMO_REPLAY_UNAVAILABLE",
      reason: "reconcile_required",
      request_id: "77777777-8888-9999-aaaa-bbbbbbbbbbbb",
      source: "api",
    },
  });
  expect(controller.getSnapshot().record.active?.status).toBe("uncertain");
  expect(controller.getSnapshot().writeBlocked).toBe(true);

  // Conditional forward-compat branch (NOT emitted by sorage v0.1.6): synthetic 404 IDEMPOTENCY_NOT_FOUND
  // marks not_executed without auto-executing.
  mode = "not_found";
  const callsBefore = calls.length;
  const r2 = await controller.recoverPending(client, signal);
  expect(r2).toEqual({kind: "not_executed"});
  expect(controller.getSnapshot().record.active?.status).toBe("not_executed");
  expect(calls.slice(callsBefore).filter(c => c.input.operation === "memo.add")).toHaveLength(1);
  const firstKey = controller.getSnapshot().record.active!.key;

  // T3-R1-08: identity failure during retry MUST preserve the stored pending record untouched!
  failIdentity = true;
  const callsBeforeIdFail = calls.length;
  const rIdFail = await controller.retryAfterConfirmedNonExecution(client, signal);
  expect(rIdFail.kind).toBe("identity_unavailable");
  expect(controller.getSnapshot().record.active?.key).toBe(firstKey);
  expect(controller.getSnapshot().record.active?.status).toBe("not_executed");
  expect(calls.slice(callsBeforeIdFail).filter(c => c.input.operation === "memo.add")).toHaveLength(0);
  failIdentity = false;

  // T3-R1-08: installation mismatch (instA -> instB) during retry MUST refuse BEFORE replacing record!
  currentInst = instB;
  const callsBeforeMismatch = calls.length;
  const rMismatch = await controller.retryAfterConfirmedNonExecution(client, signal);
  expect(rMismatch).toEqual({kind: "installation_mismatch", expected: instA, actual: instB});
  expect(controller.getSnapshot().record.active?.key).toBe(firstKey);
  expect(controller.getSnapshot().record.active?.installationId).toBe(instA);
  expect(calls.slice(callsBeforeMismatch).filter(c => c.input.operation === "memo.add")).toHaveLength(0);

  // Restore matching installation -> explicit retry executes cleanly with a fresh key!
  currentInst = instA;
  mode = "commit";
  const r3 = await controller.retryAfterConfirmedNonExecution(client, signal);
  expect(r3).toEqual({kind: "committed", operation: "add", replayed: false, memoId});
  const lastAdd = calls.filter(c => c.input.operation === "memo.add").at(-1)!;
  expect(lastAdd.input.key).not.toBe(firstKey);
  expect(controller.getSnapshot().writeBlocked).toBe(false);
});

test("R2-20 late-callback fencing: response arriving after explicit abandon cannot corrupt state or clear a newer pending record", async () => {
  const storage = createMemoryStorage();
  let resolveFirstMutation!: (resp: Response) => void;
  let addCount = 0;

  const {client} = makeClient((_op, input) => {
    if (input.operation === "runtime.identity") {
      return Response.json({data: {installationId: instA, version: "0.1.6"}});
    }
    if (input.operation === "memo.add") {
      addCount++;
      if (addCount === 1) {
        return new Promise<Response>(resolve => { resolveFirstMutation = resolve; });
      }
      return new Promise<Response>(() => {}); // Second mutation stays pending!
    }
    throw new Error(`unexpected ${String(input.operation)}`);
  });

  const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  const signal = new AbortController().signal;

  // Start first mutation (stays in flight).
  const firstPromise = controller.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "First Attempt",
    payload: {projectId: projId, title: "First Attempt", body: "Secret body must not appear in abandoned notice"},
  }, signal);

  // Let identity resolve & mutation dispatch.
  await new Promise(resolve => setTimeout(resolve, 10));
  expect(controller.getSnapshot().inFlight).toBe(true);
  const firstKey = controller.getSnapshot().record.active!.key;

  // Explicitly abandon while first mutation is still in flight!
  expect(controller.requestAbandonConfirm()).toBe(true);
  expect(controller.getSnapshot().record.active?.status).toBe("abandoned_confirm");
  const abandoned = controller.confirmAbandon();
  expect(abandoned.ok).toBe(true);
  expect(controller.getSnapshot().record.active).toBeNull();
  expect(controller.getSnapshot().record.notices).toHaveLength(1);
  // Abandoned notice MUST omit body/payload!
  const storedRaw = storage.getItem(MEMO_RECOVERY_STORAGE_KEY)!;
  expect(storedRaw).not.toContain("Secret body must not appear");

  // Start a second mutation so active holds a NEW key.
  void controller.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "Second Attempt",
    payload: {projectId: projId, title: "Second Attempt", body: "Second body"},
  }, signal);
  await new Promise(resolve => setTimeout(resolve, 10));
  const secondKey = controller.getSnapshot().record.active!.key;
  expect(secondKey).not.toBe(firstKey);

  // Now resolve the LATE response from the first mutation!
  resolveFirstMutation(Response.json({
    data: {
      memo: {
        id: memoId,
        projectId: projId,
        title: "First Attempt",
        body: "Secret body must not appear in abandoned notice",
        state: "open",
        rowVersion: 1,
        createdAt: "2026-12-16T10:00:00.000Z",
        updatedAt: "2026-12-16T10:00:00.000Z",
        closedAt: null,
        createdBy: {kind: "user", id: null},
        updatedBy: {kind: "user", id: null},
        closedBy: null,
      },
      changed: true,
      replayed: false,
    },
  }));
  await firstPromise;

  // Late response MUST be fenced: second pending record stays intact and settlementSeq did not advance!
  expect(controller.getSnapshot().record.active?.key).toBe(secondKey);
  expect(controller.getSnapshot().settlementSeq).toBe(0);
});

test("R2-20 abandoned notices cap at 32 with NO silent eviction until user explicitly removes a notice", () => {
  const storage = createMemoryStorage();
  const notices: AbandonedMemoNotice[] = [];
  for (let i = 1; i <= MAX_ABANDONED_NOTICES; i++) {
    notices.push({
      installationId: instA,
      key: `55555555-5555-4555-8555-${String(i).padStart(12, "0")}`,
      operation: "update",
      projectId: projId,
      memoId,
      titlePreview: `Notice ${i}`,
      expectedRowVersion: i,
      createdAt: "2026-12-16T10:00:00.000Z",
      abandonedAt: "2026-12-16T10:01:00.000Z",
      outcome: "unknown",
      retryDisposition: "abandoned",
    });
  }
  const activeKey = "66666666-6666-4666-8666-000000000001";
  storage.setItem(MEMO_RECOVERY_STORAGE_KEY, JSON.stringify({
    version: 1,
    active: {
      installationId: instA,
      key: activeKey,
      operation: "done",
      projectId: projId,
      memoId,
      titlePreview: "Blocked 33rd",
      payload: {expectedRowVersion: 9},
      createdAt: "2026-12-16T10:02:00.000Z",
      dispatched: true,
      attemptCount: 1,
      status: "uncertain",
    },
    notices,
  }));

  const controller = new MemoRecoveryController({storage});
  expect(controller.getSnapshot().record.notices).toHaveLength(32);

  // Abandoning at 32 MUST fail cleanly with NO silent eviction of Notice 1!
  expect(controller.requestAbandonConfirm()).toBe(false);
  expect(controller.getSnapshot().feedback).toEqual({kind: "notice_cap_reached"});
  expect(controller.confirmAbandon()).toEqual({ok: false, reason: "notice_cap_reached"});
  expect(controller.getSnapshot().record.notices).toHaveLength(32);
  expect(controller.getSnapshot().record.notices[0]!.titlePreview).toBe("Notice 1");
  expect(controller.getSnapshot().record.active?.key).toBe(activeKey);

  // Removing 1 notice drops count to 31 and allows explicit abandonment!
  expect(controller.removeNotice(instA, notices[0]!.key)).toBe(true);
  expect(controller.getSnapshot().record.notices).toHaveLength(31);
  expect(controller.requestAbandonConfirm()).toBe(true);
  const done = controller.confirmAbandon();
  expect(done.ok).toBe(true);
  expect(controller.getSnapshot().record.active).toBeNull();
  expect(controller.getSnapshot().record.notices).toHaveLength(32);
  expect(controller.getSnapshot().record.notices[31]!.key).toBe(activeKey);
});

test("R2-20 definitive first-execute 409 conflict clears pending record while preserving sparse edited draft in sessionStorage", async () => {
  const storage = createMemoryStorage();
  const {client} = makeClient((_op, input) => {
    if (input.operation === "runtime.identity") {
      return Response.json({data: {installationId: instA, version: "0.1.6"}});
    }
    if (input.operation === "memo.update") {
      return Response.json({code: "ROW_VERSION_CONFLICT", class: "refresh"}, {status: 409});
    }
    throw new Error(`unexpected ${String(input.operation)}`);
  });

  const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  controller.saveDraft({
    mode: "edit",
    projectId: projId,
    memoId,
    baseRowVersion: 2,
    title: "My Edited Title",
  });

  // Untouched body must NOT appear in sparse edit draft storage!
  const draftRaw = storage.getItem(MEMO_DRAFT_STORAGE_KEY)!;
  expect(JSON.parse(draftRaw).body).toBeUndefined();

  const res = await controller.startMutation(client, {
    operation: "update",
    projectId: projId,
    memoId,
    titlePreview: "My Edited Title",
    payload: {expectedRowVersion: 2, title: "My Edited Title"},
  }, new AbortController().signal);

  expect(res).toMatchObject({kind: "refused", failure: "conflict", code: "ROW_VERSION_CONFLICT", conflict: true});
  expect(controller.getSnapshot().writeBlocked).toBe(false);
  expect(controller.getSnapshot().record.active).toBeNull();
  // Sparse draft MUST remain preserved!
  expect(controller.getSnapshot().draft?.title).toBe("My Edited Title");
  expect(controller.getSnapshot().draft?.body).toBeUndefined();

  // Saving an edit draft with zero modified fields deletes it cleanly.
  controller.saveDraft({mode: "edit", projectId: projId, memoId, baseRowVersion: 2});
  expect(controller.getSnapshot().draft).toBeNull();
  expect(storage.getItem(MEMO_DRAFT_STORAGE_KEY)).toBeNull();
  expect(isValidDraftRecord({
    version: 1,
    mode: "edit",
    projectId: projId,
    memoId,
    baseRowVersion: 2,
    updatedAt: "2026-12-16T10:00:00.000Z",
  })).toBe(false);
});

test("R2-20 redaction-aware receipt settles committed host-path Memos on execute & replay, and empty/redacted titles never trip persist_failed", async () => {
  const storage = createMemoryStorage();
  let dropFirst = true;

  const {client} = makeClient((_op, input) => {
    if (input.operation === "runtime.identity") {
      return Response.json({data: {installationId: instA, version: "0.1.6"}});
    }
    if (input.operation === "memo.add") {
      if (dropFirst) {
        dropFirst = false;
        return Promise.reject(new Error("dropped"));
      }
      return Response.json({
        data: {
          memo: {
            id: memoId,
            projectId: projId,
            title: "Leak [path redacted]",
            body: "Trace at [path redacted]",
            state: "open",
            rowVersion: 1,
            createdAt: "2026-12-16T10:00:00.000Z",
            updatedAt: "2026-12-16T10:00:00.000Z",
            closedAt: null,
            createdBy: {kind: "user", id: null},
            updatedBy: {kind: "user", id: null},
            closedBy: null,
          },
          changed: true,
          replayed: Boolean(input.recover),
        },
      });
    }
    if (input.operation === "memo.done") {
      return Response.json({
        data: {
          memo: {
            id: memoId,
            projectId: projId,
            title: "",
            body: "",
            state: "done",
            rowVersion: 2,
            createdAt: "2026-12-16T10:00:00.000Z",
            updatedAt: "2026-12-16T10:01:00.000Z",
            closedAt: "2026-12-16T10:01:00.000Z",
            createdBy: {kind: "user", id: null},
            updatedBy: {kind: "user", id: null},
            closedBy: {kind: "user", id: null},
          },
          changed: true,
          replayed: false,
        },
      });
    }
    throw new Error(`unexpected ${String(input.operation)}`);
  });

  const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  const signal = new AbortController().signal;

  // 1. Add with host path -> network drop -> replay-only returns redacted receipt -> settles cleanly!
  controller.saveDraft({
    mode: "create",
    projectId: projId,
    memoId: null,
    baseRowVersion: null,
    title: "Leak /Users/canary/secret/doc.md",
    body: "Trace at /tmp/trace.log",
  });
  const dropped = await controller.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "Leak /Users/canary/secret/doc.md",
    payload: {projectId: projId, title: "Leak /Users/canary/secret/doc.md", body: "Trace at /tmp/trace.log"},
  }, signal);
  expect(dropped.kind).toBe("uncertain");

  const replayed = await controller.recoverPending(client, signal);
  expect(replayed).toEqual({kind: "committed", operation: "add", replayed: true, memoId});
  expect(controller.getSnapshot().writeBlocked).toBe(false);
  expect(controller.getSnapshot().lastSettledWasRecovery).toBe(true);
  expect(controller.getSnapshot().draft).toBeNull();

  // 2. Direct execute with redacted receipt also settles cleanly!
  const direct = await controller.startMutation(client, {
    operation: "add",
    projectId: projId,
    memoId: null,
    titlePreview: "Leak /Users/canary/secret/doc.md",
    payload: {projectId: projId, title: "Leak /Users/canary/secret/doc.md", body: "Trace at /tmp/trace.log"},
  }, signal);
  expect(direct).toEqual({kind: "committed", operation: "add", replayed: false, memoId});
  expect(controller.getSnapshot().lastSettledWasRecovery).toBe(false);

  // 3. Empty/private-ref-stripped title on state transition falls back to "(제목 없음)" and never trips persist_failed!
  expect(sanitizeTitlePreview("")).toBe(FALLBACK_TITLE_PREVIEW);
  expect(sanitizeTitlePreview("\n\t\r")).toBe(FALLBACK_TITLE_PREVIEW);
  const done = await controller.startMutation(client, {
    operation: "done",
    projectId: projId,
    memoId,
    titlePreview: "",
    payload: {expectedRowVersion: 1},
  }, signal);
  expect(done).toEqual({kind: "committed", operation: "done", replayed: false, memoId});
  expect(controller.getSnapshot().storageError).toBeNull();
});

test("T3-R3-02: mixed literal '[path redacted]' + host-path update settles cleanly on both execute and replay-only recovery", async () => {
  const storage = createMemoryStorage();
  let dropNextUpdate = true;
  let version = 1;

  const {client} = makeClient((_op, input) => {
    if (input.operation === "runtime.identity") {
      return Response.json({data: {installationId: instA, version: "0.1.6"}});
    }
    if (input.operation === "memo.update") {
      if (dropNextUpdate && !input.recover) {
        dropNextUpdate = false;
        version++;
        return Promise.reject(new Error("dropped"));
      }
      if (!input.recover) version++;
      return Response.json({
        data: {
          memo: {
            id: memoId,
            projectId: projId,
            title: "Old [path redacted] new [path redacted]",
            body: "See [path redacted] and [path redacted]",
            state: "open",
            rowVersion: version,
            createdAt: "2026-12-16T10:00:00.000Z",
            updatedAt: "2026-12-16T10:02:00.000Z",
            closedAt: null,
            createdBy: {kind: "user", id: null},
            updatedBy: {kind: "user", id: null},
            closedBy: null,
          },
          changed: true,
          replayed: Boolean(input.recover),
        },
      });
    }
    throw new Error(`unexpected ${String(input.operation)}`);
  });

  const controller = new MemoRecoveryController({storage, newKey: seqKeyGenerator()});
  const signal = new AbortController().signal;

  // 1. Lost response -> replay-only recovery settles cleanly (never stuck in invalid_receipt).
  const dropped = await controller.startMutation(client, {
    operation: "update",
    projectId: projId,
    memoId,
    titlePreview: "Old [path redacted] new /tmp/new.log",
    payload: {
      expectedRowVersion: 1,
      title: "Old [path redacted] new /tmp/new.log",
      body: "See [path redacted] and /tmp/trace.log",
    },
  }, signal);
  expect(dropped.kind).toBe("uncertain");

  const replayed = await controller.recoverPending(client, signal);
  expect(replayed).toEqual({kind: "committed", operation: "update", replayed: true, memoId});
  expect(controller.getSnapshot().writeBlocked).toBe(false);
  expect(controller.getSnapshot().record.active).toBeNull();

  // 2. Direct execute with mixed literal + host-path redaction also settles cleanly.
  const executed = await controller.startMutation(client, {
    operation: "update",
    projectId: projId,
    memoId,
    titlePreview: "Old [path redacted] new /tmp/new.log",
    payload: {
      expectedRowVersion: 2,
      title: "Old [path redacted] new /tmp/new.log",
      body: "See [path redacted] and /tmp/trace.log",
    },
  }, signal);
  expect(executed).toEqual({kind: "committed", operation: "update", replayed: false, memoId});
  expect(controller.getSnapshot().writeBlocked).toBe(false);
  expect(controller.getSnapshot().record.active).toBeNull();
});

test("T3-R4-01: 6,000-line and 25,000-line redacted body-only updates settle cleanly on execute and reload + replay-only recovery", async () => {
  for (const lineCount of [6_000, 25_000]) {
    const submittedBody = Array.from({length: lineCount}, (_, i) => `/tmp/${i}`).join("\n") + "\n";
    const redactedBody = "[path redacted]\n".repeat(lineCount);
    const storage = createMemoryStorage();
    let dropNextUpdate = true;
    let version = 1;

    const {client} = makeClient((_op, input) => {
      if (input.operation === "runtime.identity") {
        return Response.json({data: {installationId: instA, version: "0.1.6"}});
      }
      if (input.operation === "memo.update") {
        if (dropNextUpdate && !input.recover) {
          dropNextUpdate = false;
          version++;
          return Promise.reject(new Error("dropped"));
        }
        if (!input.recover) version++;
        return Response.json({
          data: {
            memo: {
              id: memoId,
              projectId: projId,
              title: "Release checklist",
              body: redactedBody,
              state: "open",
              rowVersion: version,
              createdAt: "2026-12-16T10:00:00.000Z",
              updatedAt: "2026-12-16T10:02:00.000Z",
              closedAt: null,
              createdBy: {kind: "user", id: null},
              updatedBy: {kind: "user", id: null},
              closedBy: null,
            },
            changed: true,
            replayed: Boolean(input.recover),
          },
        });
      }
      throw new Error(`unexpected ${String(input.operation)}`);
    });

    const signal = new AbortController().signal;
    const keyGen = seqKeyGenerator();

    // 1. Direct body-only execute with dropped response -> reload controller -> replay-only recovery settles and clears pending.
    const initialController = new MemoRecoveryController({storage, newKey: keyGen});
    const dropped = await initialController.startMutation(client, {
      operation: "update",
      projectId: projId,
      memoId,
      titlePreview: "Release checklist",
      payload: {
        expectedRowVersion: 1,
        body: submittedBody,
      },
    }, signal);
    expect(dropped.kind).toBe("uncertain");
    expect(initialController.getSnapshot().record.active).not.toBeNull();
    expect(initialController.getSnapshot().writeBlocked).toBe(true);

    // Simulate page reload with a fresh controller reading persisted pending state from storage.
    const reloadedController = new MemoRecoveryController({storage, newKey: keyGen});
    expect(reloadedController.getSnapshot().record.active).not.toBeNull();
    expect(reloadedController.getSnapshot().writeBlocked).toBe(true);

    const replayed = await reloadedController.recoverPending(client, signal);
    expect(replayed).toEqual({kind: "committed", operation: "update", replayed: true, memoId});
    expect(reloadedController.getSnapshot().writeBlocked).toBe(false);
    expect(reloadedController.getSnapshot().record.active).toBeNull();

    // 2. Direct body-only execute also settles cleanly and leaves active === null.
    const executed = await reloadedController.startMutation(client, {
      operation: "update",
      projectId: projId,
      memoId,
      titlePreview: "Release checklist",
      payload: {
        expectedRowVersion: 2,
        body: submittedBody,
      },
    }, signal);
    expect(executed).toEqual({kind: "committed", operation: "update", replayed: false, memoId});
    expect(reloadedController.getSnapshot().writeBlocked).toBe(false);
    expect(reloadedController.getSnapshot().record.active).toBeNull();
  }
});
