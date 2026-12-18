import {InvokeQueueFull, type CockpitInvokeQueue} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {HandoffShapeError, parseProjectList, type SorageProjectRow} from "./handoffs-model";
import {object, text, type CockpitRequest, type SorageInvoke} from "./platform/library-transport";
import {
  MemoShapeError,
  parseMemoDetail,
  parseMemoList,
  parseMemoReceipt,
  parseSorageIdentity,
  type MemoAddPayload,
  type MemoDetail,
  type MemoFilters,
  type MemoListPage,
  type MemoMutationPayload,
  type MemoOperation,
  type MemoReceipt,
  type MemoStatePayload,
  type MemoUpdatePayload,
  type SorageIdentity,
} from "./memos-model";

export type MemoFailureKind =
  | "unavailable"
  | "denied"
  | "incompatible"
  | "busy"
  | "conflict"
  | "memoNotOpen"
  | "projectArchived"
  | "replayUnavailable"
  | "idempotencyNotFound"
  | "idempotencyConflict"
  | "cursorInvalid"
  | "tooLarge"
  | "invalidInput"
  | "targetMissing"
  | "operatorRepair";

export type MemoOutcome<T> =
  | {ok: true; value: T}
  | {ok: false; failure: MemoFailureKind; code: string; status: number; errorMeta?: ObservedErrorMetadata | undefined};

const versionConflictCodes = new Set([
  "ROW_VERSION_CONFLICT",
  "MEMO_CONFLICT",
]);

const deniedCodes = new Set([
  "UNAUTHENTICATED",
  "TOKEN_INVALID",
  "FORBIDDEN_ACTOR",
  "USER_CONTEXT_REQUIRED",
  "HOST_NOT_ALLOWED",
]);

export function classifyMemoFailure(
  status: number,
  body: Record<string, unknown> | undefined,
): {failure: MemoFailureKind; code: string; status: number} {
  const code = text(body?.code);
  const action = text(body?.class);

  if (code === "IDEMPOTENCY_NOT_FOUND") return {failure: "idempotencyNotFound", code, status};
  if (code === "MEMO_REPLAY_UNAVAILABLE") return {failure: "replayUnavailable", code, status};
  if (code === "IDEMPOTENCY_CONFLICT") return {failure: "idempotencyConflict", code, status};
  if (versionConflictCodes.has(code)) return {failure: "conflict", code, status};
  if (code === "MEMO_NOT_OPEN") return {failure: "memoNotOpen", code, status};
  if (code === "PROJECT_ARCHIVED") return {failure: "projectArchived", code, status};
  if (code === "MEMO_TOO_LARGE" || status === 413) return {failure: "tooLarge", code: code || "MEMO_TOO_LARGE", status};
  if (code === "MEMO_INVALID_INPUT") return {failure: "invalidInput", code, status};
  if (code === "CURSOR_INVALID") return {failure: "cursorInvalid", code, status};
  if (code === "MEMO_NOT_FOUND" || code === "PROJECT_NOT_FOUND" || code === "NOT_FOUND") {
    return {failure: "targetMissing", code, status};
  }
  if (code === "SERVICE_PAUSED" || status === 423) return {failure: "busy", code: code || "SERVICE_PAUSED", status};
  if (deniedCodes.has(code)) return {failure: "denied", code, status};
  if (code === "CONTENT_MATERIALIZING" || code === "STORAGE_INSPECTION_UNAVAILABLE") {
    return {failure: "busy", code, status};
  }
  if (code === "MEMO_FILE_READ_FAILED" || code === "INTERNAL_ERROR" || code === "STORAGE_INTEGRITY_ERROR" || code === "VAULT_INTEGRITY_ERROR") {
    return {failure: "operatorRepair", code, status};
  }

  switch (action) {
    case "target_missing":
      return {failure: "targetMissing", code, status};
    case "fix_request":
      return {failure: "invalidInput", code, status};
    case "denied":
      return {failure: "denied", code, status};
    case "incompatible":
    case "target_incompatible":
      return {failure: "incompatible", code, status};
    case "busy":
    case "retry":
      return {failure: "busy", code, status};
    case "unavailable":
      return {failure: "unavailable", code, status};
    case "operator_repair":
      return {failure: "operatorRepair", code, status};
    case "reconcile":
      return {failure: "replayUnavailable", code, status};
    case "refresh":
      return {failure: "conflict", code, status};
  }

  if (code === "busy" || code === "resource_exhausted" || status === 429) {
    return {failure: "busy", code, status};
  }
  if (status === 409) return {failure: "conflict", code, status};
  if (status === 404) return {failure: "targetMissing", code, status};
  if (status === 401 || status === 403) return {failure: "denied", code, status};
  if (status === 400 || status === 422) return {failure: "invalidInput", code, status};
  return {failure: "unavailable", code, status};
}

/**
 * Matches Sorage v0.1.6 web/memos/recovery.ts `memoFirstRefusal`:
 * ONLY on the first `execute` attempt (`recover === false`) does a recognized
 * deterministic refusal prove zero server mutation occurred. Network drops,
 * 5xx, CONTENT_MATERIALIZING, STORAGE_INSPECTION_UNAVAILABLE, invalid responses,
 * and all replay-only failures leave the outcome unknown.
 */
export function isDefinitiveFirstExecuteRefusal(
  outcome: Extract<MemoOutcome<unknown>, {ok: false}>,
): boolean {
  const {status, code} = outcome;
  const expectedStatusByCode: Record<string, number> = {
    MEMO_INVALID_INPUT: 422,
    MEMO_TOO_LARGE: 413,
    MEMO_NOT_FOUND: 404,
    PROJECT_NOT_FOUND: 404,
    MEMO_NOT_OPEN: 409,
    ROW_VERSION_CONFLICT: 409,
    MEMO_CONFLICT: 409,
    PROJECT_ARCHIVED: 409,
    IDEMPOTENCY_CONFLICT: 409,
    SERVICE_PAUSED: 423,
    UNAUTHENTICATED: 401,
    TOKEN_INVALID: 401,
    FORBIDDEN_ACTOR: 403,
    USER_CONTEXT_REQUIRED: 403,
  };
  if (code && expectedStatusByCode[code] === status) return true;
  if (status === 400 && (code === "invalid_request" || code === "invalid")) return true;
  if (status === 403 && (code === "denied" || code === "permission_denied")) return true;
  if (status === 413 && outcome.failure === "tooLarge") return true;
  return false;
}

function pageNextCursor(body: Record<string, unknown> | undefined): string | null | undefined {
  const page = object(body?.page);
  if (!page || !("next_cursor" in page)) return undefined;
  const cursor = page.next_cursor;
  if (cursor === null) return null;
  if (typeof cursor === "string") return cursor;
  throw new MemoShapeError("page.next_cursor");
}

async function settleMemoJSON<T>(
  pending: Promise<Response>,
  parse: (data: unknown, body: Record<string, unknown> | undefined) => T,
  signal: AbortSignal,
  operation: string,
): Promise<MemoOutcome<T>> {
  let reply: Response;
  try {
    reply = await pending;
  } catch (error) {
    if (signal.aborted) throw error;
    return {
      ok: false,
      failure: error instanceof InvokeQueueFull ? "busy" : "unavailable",
      code: "",
      status: 0,
      errorMeta: {operation, code: error instanceof InvokeQueueFull ? "busy" : "unavailable", source: "client"},
    };
  }
  const body = object(await reply.json().catch(() => null));
  signal.throwIfAborted();
  if (!reply.ok) {
    return {
      ok: false,
      ...classifyMemoFailure(reply.status, body),
      errorMeta: extractResponseErrorMetadata(reply, operation, body),
    };
  }
  if (!body || !("data" in body)) {
    return {
      ok: false,
      failure: "incompatible",
      code: "invalid_tool_response",
      status: reply.status,
      errorMeta: {...extractResponseErrorMetadata(reply, operation, body), code: "invalid_tool_response"},
    };
  }
  try {
    return {ok: true, value: parse(body.data, body)};
  } catch (error) {
    if (error instanceof MemoShapeError || error instanceof HandoffShapeError) {
      return {
        ok: false,
        failure: "incompatible",
        code: "invalid_tool_response",
        status: reply.status,
        errorMeta: {...extractResponseErrorMetadata(reply, operation, body), code: "invalid_tool_response"},
      };
    }
    throw error;
  }
}

/**
 * Builds the strictly closed Sorage v0.1.6 `GET /api/v1/memos` query.
 * Enforces `projectId` XOR `allProjects: "true"` with zero extra actor flags.
 */
export function buildMemoListQuery(filters: MemoFilters, cursor?: string, limit = 50): Record<string, string> {
  const query: Record<string, string> = {
    state: filters.state,
    limit: String(limit),
  };
  if (filters.allProjects) {
    query.allProjects = "true";
  } else if (filters.projectId) {
    query.projectId = filters.projectId;
  }
  if (filters.query !== "") {
    query.query = filters.query;
  }
  if (cursor) {
    query.cursor = cursor;
  }
  return query;
}

export function newMemoIdempotencyKey(): string {
  return crypto.randomUUID().toLowerCase();
}

export type MemoMutationDispatchInput =
  | {operation: "add"; key: string; recover?: true; memoId?: null; payload: MemoAddPayload}
  | {operation: "update"; key: string; recover?: true; memoId: string; payload: MemoUpdatePayload}
  | {operation: "done" | "dismiss" | "reopen"; key: string; recover?: true; memoId: string; payload: MemoStatePayload};

function buildMutationInvoke(input: MemoMutationDispatchInput): SorageInvoke {
  const recoverPart = input.recover ? {recover: true as const} : {};
  switch (input.operation) {
    case "add":
      return {
        tool: "sorage",
        operation: "memo.add",
        key: input.key,
        ...recoverPart,
        arguments: {body: {projectId: input.payload.projectId, title: input.payload.title, body: input.payload.body}},
      };
    case "update": {
      const body: MemoUpdatePayload = {
        expectedRowVersion: input.payload.expectedRowVersion,
        ...(input.payload.title !== undefined ? {title: input.payload.title} : {}),
        ...(input.payload.body !== undefined ? {body: input.payload.body} : {}),
      };
      return {
        tool: "sorage",
        operation: "memo.update",
        key: input.key,
        ...recoverPart,
        arguments: {params: {id: input.memoId}, body},
      };
    }
    case "done":
      return {
        tool: "sorage",
        operation: "memo.done",
        key: input.key,
        ...recoverPart,
        arguments: {params: {id: input.memoId}, body: {expectedRowVersion: input.payload.expectedRowVersion}},
      };
    case "dismiss":
      return {
        tool: "sorage",
        operation: "memo.dismiss",
        key: input.key,
        ...recoverPart,
        arguments: {params: {id: input.memoId}, body: {expectedRowVersion: input.payload.expectedRowVersion}},
      };
    case "reopen":
      return {
        tool: "sorage",
        operation: "memo.reopen",
        key: input.key,
        ...recoverPart,
        arguments: {params: {id: input.memoId}, body: {expectedRowVersion: input.payload.expectedRowVersion}},
      };
  }
}

export function createMemosClient(queue: CockpitInvokeQueue, request: CockpitRequest) {
  function mutate(
    operation: MemoOperation,
    params: {key: string; recover?: true; memoId: string | null; payload: MemoMutationPayload},
    signal: AbortSignal,
  ): Promise<MemoOutcome<MemoReceipt>> {
    const dispatchInput = (
      operation === "add"
        ? {operation: "add", key: params.key, ...(params.recover ? {recover: true as const} : {}), payload: params.payload as MemoAddPayload}
        : operation === "update"
          ? {operation: "update", key: params.key, ...(params.recover ? {recover: true as const} : {}), memoId: params.memoId!, payload: params.payload as MemoUpdatePayload}
          : {operation, key: params.key, ...(params.recover ? {recover: true as const} : {}), memoId: params.memoId!, payload: params.payload as MemoStatePayload}
    ) as MemoMutationDispatchInput;
    // Memo mutations invoke Cockpit/Invoke DIRECTLY (never queued for auto-retry).
    // Never pass Idempotency-Mode header from the browser; recover: true lets Gul's router inject replay-only.
    return settleMemoJSON(
      request("Invoke", buildMutationInvoke(dispatchInput), signal),
      data => parseMemoReceipt(data),
      signal,
      `sorage.memo.${operation}`,
    );
  }

  return {
    // Read-only Memo & Identity calls route through the shared per-tab CockpitInvokeQueue.
    getIdentity(signal: AbortSignal): Promise<MemoOutcome<SorageIdentity>> {
      return settleMemoJSON(
        queue.invoke("inspect", {tool: "sorage", operation: "runtime.identity"}, signal),
        data => parseSorageIdentity(data),
        signal,
        "sorage.runtime.identity",
      );
    },
    listProjects(signal: AbortSignal): Promise<MemoOutcome<SorageProjectRow[]>> {
      return settleMemoJSON(
        queue.invoke("list", {tool: "sorage", operation: "project.list"}, signal),
        data => parseProjectList(data),
        signal,
        "sorage.project.list",
      );
    },
    listMemos(filters: MemoFilters, signal: AbortSignal, cursor?: string): Promise<MemoOutcome<MemoListPage>> {
      const query = buildMemoListQuery(filters, cursor);
      return settleMemoJSON(
        queue.invoke(cursor ? "backfill" : "list", {tool: "sorage", operation: "memo.list", arguments: {query}}, signal),
        (data, body) => parseMemoList(data, pageNextCursor(body)),
        signal,
        "sorage.memo.list",
      );
    },
    getMemo(id: string, signal: AbortSignal, projectId?: string): Promise<MemoOutcome<MemoDetail>> {
      return settleMemoJSON(
        queue.invoke(
          "inspect",
          {
            tool: "sorage",
            operation: "memo.get",
            arguments: {params: {id}, ...(projectId ? {query: {projectId}} : {})},
          },
          signal,
        ),
        data => parseMemoDetail(data),
        signal,
        "sorage.memo.get",
      );
    },

    // Direct mutations (key-replay-only, never queued, never auto-retried).
    mutate,
    addMemo(payload: MemoAddPayload, key: string, signal: AbortSignal, recover?: true): Promise<MemoOutcome<MemoReceipt>> {
      return mutate("add", {key, ...(recover ? {recover} : {}), memoId: null, payload}, signal);
    },
    updateMemo(id: string, payload: MemoUpdatePayload, key: string, signal: AbortSignal, recover?: true): Promise<MemoOutcome<MemoReceipt>> {
      return mutate("update", {key, ...(recover ? {recover} : {}), memoId: id, payload}, signal);
    },
    doneMemo(id: string, expectedRowVersion: number, key: string, signal: AbortSignal, recover?: true): Promise<MemoOutcome<MemoReceipt>> {
      return mutate("done", {key, ...(recover ? {recover} : {}), memoId: id, payload: {expectedRowVersion}}, signal);
    },
    dismissMemo(id: string, expectedRowVersion: number, key: string, signal: AbortSignal, recover?: true): Promise<MemoOutcome<MemoReceipt>> {
      return mutate("dismiss", {key, ...(recover ? {recover} : {}), memoId: id, payload: {expectedRowVersion}}, signal);
    },
    reopenMemo(id: string, expectedRowVersion: number, key: string, signal: AbortSignal, recover?: true): Promise<MemoOutcome<MemoReceipt>> {
      return mutate("reopen", {key, ...(recover ? {recover} : {}), memoId: id, payload: {expectedRowVersion}}, signal);
    },
  };
}

export type MemosClient = ReturnType<typeof createMemosClient>;
