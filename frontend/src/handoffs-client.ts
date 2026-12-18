import {InvokeQueueFull, type CockpitInvokeQueue} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {object, text, type CockpitFocus, type CockpitRequest} from "./platform/library-transport";
import {
  HandoffShapeError,
  parseArtifactEnvelope,
  parseHandoff,
  parseHandoffEvents,
  parseHandoffList,
  parseMutationOutcome,
  parseProjectList,
  parseReviewNote,
  type Handoff,
  type HandoffArtifact,
  type HandoffEvent,
  type HandoffFilters,
  type HandoffListPage,
  type HandoffMutationOutcome,
  type HandoffReviewNote,
  type SorageProjectRow,
} from "./handoffs-model";

export type HandoffFailureKind =
  | "unavailable"
  | "transferFailed"
  | "denied"
  | "stepUpRequired"
  | "incompatible"
  | "busy"
  | "conflict"
  | "stateConflict"
  | "cursorInvalid"
  | "pinnedConfirmRequired"
  | "targetMissing"
  | "fixRequest"
  | "operatorRepair";

export type HandoffOutcome<T> =
  | {ok: true; value: T}
  | {ok: false; failure: HandoffFailureKind; code: string; status: number; readMayHaveOccurred?: boolean; errorMeta?: ObservedErrorMetadata | undefined};

export type HandoffDownloadResult = {
  bytes: Uint8Array;
  sha256: string;
  contentDisposition: string | null;
  etag: string | null;
  normalizedEtag: string | null;
};

export function normalizeEtag(etag: string | null): string | null {
  if (!etag) return null;
  const trimmed = etag.trim().replace(/^W\//, "").trim();
  const unquoted = trimmed.length >= 2 && trimmed.startsWith('"') && trimmed.endsWith('"')
    ? trimmed.slice(1, -1)
    : trimmed;
  return unquoted.length > 0 ? unquoted : null;
}

export async function sha256Hex(bytes: Uint8Array): Promise<string> {
  const copy = new Uint8Array(bytes.byteLength);
  copy.set(bytes);
  const digest = await crypto.subtle.digest("SHA-256", copy);
  return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0")).join("");
}

export function artifactIdentityMatches(
  observedSha256: string | null | undefined,
  result: Pick<HandoffDownloadResult, "sha256" | "normalizedEtag">,
): boolean {
  const expected = observedSha256?.trim().toLowerCase() ?? "";
  if (!expected) return false;
  if (result.sha256.toLowerCase() !== expected) return false;
  const etag = result.normalizedEtag?.trim().toLowerCase() ?? "";
  const etagDigest = etag.startsWith("sha256:") ? etag.slice(7) : etag;
  if (etagDigest && /^[0-9a-f]{64}$/.test(etagDigest) && etagDigest !== expected) return false;
  return true;
}

const versionConflictCodes = new Set([
  "ROW_VERSION_CONFLICT",
  "REVISION_CONFLICT",
]);

const stateConflictCodes = new Set([
  "PROCESSING_STATE_CONFLICT",
  "HANDOFF_TERMINAL",
  "HANDOFF_NOT_TERMINAL",
  "HANDOFF_ARCHIVE_INVALID",
  "HANDOFF_NOT_ARCHIVED",
  "DELETION_ALREADY_REQUESTED",
  "REVIEW_NOTE_PRESENT",
  "REVIEW_NOTE_BLOCKS_ACCEPT",
  "NO_REVIEW_NOTE",
  "HANDOFF_ALREADY_FETCHED",
]);

const stepUpCodes = new Set([
  "denied",
  "step_up_required",
  "STEP_UP_REQUIRED",
  "permission_denied",
]);

export function classifySorageFailure(
  status: number,
  body: Record<string, unknown> | undefined,
  options: {destructive?: boolean} = {},
): {failure: HandoffFailureKind; code: string; status: number} {
  const code = text(body?.code);
  const action = text(body?.class);

  if (code === "PINNED_DELETE_CONFIRMATION") return {failure: "pinnedConfirmRequired", code, status};
  if (code === "CURSOR_INVALID") return {failure: "cursorInvalid", code, status};
  if (versionConflictCodes.has(code)) return {failure: "conflict", code, status};
  if (stateConflictCodes.has(code)) return {failure: "stateConflict", code, status};
  if (options.destructive && status === 403 && (code === "" || stepUpCodes.has(code))) {
    return {failure: "stepUpRequired", code: code || "denied", status};
  }

  switch (action) {
    case "refresh":
      return {failure: "stateConflict", code, status};
    case "target_missing":
      return {failure: "targetMissing", code, status};
    case "fix_request":
      return {failure: "fixRequest", code, status};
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
  }

  if (code === "busy" || code === "resource_exhausted" || status === 429 || status === 423) {
    return {failure: "busy", code, status};
  }
  if (status === 409) return {failure: "stateConflict", code, status};
  if (status === 404) return {failure: "targetMissing", code, status};
  if (status === 401 || status === 403) return {failure: "denied", code, status};
  if (status === 400 || status === 422) return {failure: "fixRequest", code, status};
  if (status >= 500) return {failure: "unavailable", code, status};
  return {failure: "unavailable", code, status};
}

function pageNextCursor(body: Record<string, unknown> | undefined): string | null | undefined {
  const page = object(body?.page);
  if (!page || !("next_cursor" in page)) return undefined;
  const cursor = page.next_cursor;
  if (cursor === null) return null;
  if (typeof cursor === "string") return cursor;
  throw new HandoffShapeError("page.next_cursor");
}

async function settleJSON<T>(
  pending: Promise<Response>,
  parse: (data: unknown, body: Record<string, unknown> | undefined) => T,
  signal: AbortSignal,
  options: {destructive?: boolean; allowNullData?: boolean; operation?: string} = {},
): Promise<HandoffOutcome<T>> {
  const operation = options.operation ?? "sorage";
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
      ...classifySorageFailure(reply.status, body, options),
      errorMeta: extractResponseErrorMetadata(reply, operation, body),
    };
  }
  if (!body) {
    return {
      ok: false,
      failure: "incompatible",
      code: "invalid_tool_response",
      status: reply.status,
      errorMeta: {...extractResponseErrorMetadata(reply, operation, body), code: "invalid_tool_response"},
    };
  }
  if (!options.allowNullData && !("data" in body)) {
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
    if (error instanceof HandoffShapeError) {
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

export function buildHandoffListQuery(filters: HandoffFilters, cursor?: string, limit = 50): Record<string, string> {
  const query: Record<string, string> = {limit: String(limit)};
  if (filters.state) query.state = filters.state;
  if (filters.sender) query.sender = filters.sender;
  if (filters.recipient) query.recipient = filters.recipient;
  if (filters.includeArchived) query.includeArchived = "true";
  if (filters.includeDeleted) query.includeDeleted = "true";
  if (cursor) query.cursor = cursor;
  return query;
}

function newAttemptKey(): string {
  return crypto.randomUUID().toLowerCase();
}

export function createHandoffsClient(queue: CockpitInvokeQueue, request: CockpitRequest) {
  return {
    // Read-only Sorage operations use the shared per-tab CockpitInvokeQueue.
    listProjects(signal: AbortSignal): Promise<HandoffOutcome<SorageProjectRow[]>> {
      return settleJSON(
        queue.invoke("list", {tool: "sorage", operation: "project.list"}, signal),
        data => parseProjectList(data),
        signal,
        {operation: "sorage.project.list"},
      );
    },
    listHandoffs(filters: HandoffFilters, signal: AbortSignal, cursor?: string): Promise<HandoffOutcome<HandoffListPage>> {
      const query = buildHandoffListQuery(filters, cursor);
      return settleJSON(
        queue.invoke(cursor ? "backfill" : "list", {tool: "sorage", operation: "handoff.list", arguments: {query}}, signal),
        (data, body) => parseHandoffList(data, pageNextCursor(body)),
        signal,
        {operation: "sorage.handoff.list"},
      );
    },
    getHandoff(id: string, signal: AbortSignal): Promise<HandoffOutcome<Handoff>> {
      return settleJSON(
        queue.invoke("inspect", {tool: "sorage", operation: "handoff.get", arguments: {params: {id}}}, signal),
        data => parseHandoff(data),
        signal,
        {operation: "sorage.handoff.get"},
      );
    },
    getArtifact(id: string, signal: AbortSignal): Promise<HandoffOutcome<HandoffArtifact | null>> {
      return settleJSON(
        queue.invoke("inspect", {tool: "sorage", operation: "handoff.artifact", arguments: {params: {id}}}, signal),
        data => parseArtifactEnvelope(data),
        signal,
        {operation: "sorage.handoff.artifact"},
      );
    },
    getReviewNote(id: string, signal: AbortSignal): Promise<HandoffOutcome<HandoffReviewNote | null>> {
      return settleJSON(
        queue.invoke("inspect", {tool: "sorage", operation: "handoff.review_note.get", arguments: {params: {id}}}, signal),
        data => parseReviewNote(data),
        signal,
        {allowNullData: true, operation: "sorage.handoff.review_note.get"},
      );
    },
    getEvents(id: string, signal: AbortSignal): Promise<HandoffOutcome<HandoffEvent[]>> {
      return settleJSON(
        queue.invoke("inspect", {tool: "sorage", operation: "handoff.events", arguments: {params: {id}}}, signal),
        data => parseHandoffEvents(data),
        signal,
        {operation: "sorage.handoff.events"},
      );
    },

    // Explicit read_with_effect download via POST /gul.v2.Cockpit/Download (never queued, never auto-retried).
    async downloadContent(id: string, signal: AbortSignal): Promise<HandoffOutcome<HandoffDownloadResult>> {
      const operation = "sorage.handoff.content";
      let reply: Response;
      try {
        reply = await request("Download", {
          tool: "sorage",
          operation: "handoff.content",
          arguments: {params: {id}},
        }, signal);
      } catch (error) {
        if (signal.aborted) throw error;
        return {
          ok: false,
          failure: "unavailable",
          code: "",
          status: 0,
          readMayHaveOccurred: false,
          errorMeta: {operation, code: "unavailable", source: "client"},
        };
      }
      if (!reply.ok) {
        const body = object(await reply.json().catch(() => null));
        signal.throwIfAborted();
        return {
          ok: false,
          ...classifySorageFailure(reply.status, body),
          readMayHaveOccurred: false,
          errorMeta: extractResponseErrorMetadata(reply, operation, body),
        };
      }
      let buffer: ArrayBuffer;
      try {
        buffer = await reply.arrayBuffer();
      } catch (error) {
        if (signal.aborted) throw error;
        return {
          ok: false,
          failure: "transferFailed",
          code: "transfer_failed",
          status: reply.status,
          readMayHaveOccurred: true,
          errorMeta: {...extractResponseErrorMetadata(reply, operation), code: "transfer_failed"},
        };
      }
      signal.throwIfAborted();
      const bytes = new Uint8Array(buffer);
      let sha256: string;
      try {
        sha256 = await sha256Hex(bytes);
      } catch (error) {
        if (signal.aborted) throw error;
        return {
          ok: false,
          failure: "transferFailed",
          code: "digest_failed",
          status: reply.status,
          readMayHaveOccurred: true,
          errorMeta: {...extractResponseErrorMetadata(reply, operation), code: "digest_failed"},
        };
      }
      signal.throwIfAborted();
      const etag = reply.headers.get("ETag");
      return {
        ok: true,
        value: {
          bytes,
          sha256,
          contentDisposition: reply.headers.get("Content-Disposition"),
          etag,
          normalizedEtag: normalizeEtag(etag),
        },
      };
    },

    // First-release remote Handoff mutations (direct Invoke, never queued, never auto-retried).
    accept(id: string, expectedRevision: number, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.accept",
          arguments: {params: {id}, body: {expectedRevision, expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.accept"},
      );
    },
    decline(id: string, reason: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.decline",
          arguments: {params: {id}, body: {reason, expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.decline"},
      );
    },
    pin(id: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.pin",
          arguments: {params: {id}, body: {expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.pin"},
      );
    },
    unpin(id: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.unpin",
          arguments: {params: {id}, body: {expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.unpin"},
      );
    },
    archive(id: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.archive",
          arguments: {params: {id}, body: {expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.archive"},
      );
    },
    unarchive(id: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.unarchive",
          arguments: {params: {id}, body: {expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.unarchive"},
      );
    },
    deletionRequest(id: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.deletion_request",
          arguments: {params: {id}, body: {expectedRowVersion}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {operation: "sorage.handoff.deletion_request"},
      );
    },

    // Destructive mutations: require confirmed: true + active step-up.
    deletionApprove(id: string, expectedRowVersion: number, confirmPinned: boolean, signal: AbortSignal, key = newAttemptKey()): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      const body: {expectedRowVersion: number; confirm: true; confirmPinned?: string} = {
        expectedRowVersion,
        confirm: true,
        ...(confirmPinned ? {confirmPinned: id} : {}),
      };
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.deletion_approve",
          confirmed: true,
          key,
          arguments: {params: {id}, body},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {destructive: true, operation: "sorage.handoff.deletion_approve"},
      );
    },
    deletionReject(id: string, expectedRowVersion: number, reason: string | undefined, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      const body: {expectedRowVersion: number; reason?: string} = {expectedRowVersion};
      if (reason && reason.trim() !== "") body.reason = reason.trim();
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.deletion_reject",
          confirmed: true,
          arguments: {params: {id}, body},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {destructive: true, operation: "sorage.handoff.deletion_reject"},
      );
    },
    removeReviewNote(id: string, expectedRowVersion: number, signal: AbortSignal): Promise<HandoffOutcome<HandoffMutationOutcome>> {
      return settleJSON(
        request("Invoke", {
          tool: "sorage",
          operation: "handoff.review_note.remove",
          confirmed: true,
          arguments: {params: {id}, body: {expectedRowVersion, confirm: true}},
        }, signal),
        data => parseMutationOutcome(data),
        signal,
        {destructive: true, operation: "sorage.handoff.review_note.remove"},
      );
    },

    // Watch & Focus
    watch(focus: CockpitFocus, signal: AbortSignal) {
      return request("Watch", {tool: "sorage", focus}, signal);
    },
    async focus(subscription: string, focus: CockpitFocus, signal: AbortSignal) {
      const response = await request("Focus", {subscription, focus}, signal);
      await response.body?.cancel().catch(() => {});
    },
  };
}

export type HandoffsClient = ReturnType<typeof createHandoffsClient>;
