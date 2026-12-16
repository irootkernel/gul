import {object} from "./platform/library-transport";
import {
  isMemoOperation,
  isMemoRowVersion,
  isMemoUuid,
  isSafeNonEmptyId,
  MEMO_TITLE_MAX_SCALARS,
  MEMO_TITLE_MAX_UTF8_BYTES,
  utf8ByteLength,
  validateMemoBody,
  validateMemoPayload,
  validateMemoTitle,
  type MemoMutationPayload,
  type MemoOperation,
} from "./memos-model";

// R2-20 per-tab browser sessionStorage keys ONLY.
// Domain Memo lists, Memo bodies, and Project lists are NEVER stored here or in any other web storage.
export const MEMO_RECOVERY_STORAGE_KEY = "gul.sorage.memo.recovery.v1";
export const MEMO_DRAFT_STORAGE_KEY = "gul.sorage.memo.draft.v1";
export const MAX_ABANDONED_NOTICES = 32;

export type PendingMemoStatus = "pending" | "uncertain" | "not_executed" | "abandoned_confirm";

export type PendingMemoAttempt = {
  installationId: string;
  key: string;
  operation: MemoOperation;
  projectId: string;
  memoId: string | null;
  titlePreview: string;
  payload: MemoMutationPayload;
  createdAt: string;
  dispatched: boolean;
  attemptCount: number;
  status: PendingMemoStatus;
};

/**
 * Passive abandoned notice retained in per-tab sessionStorage (<= 32, NO silent eviction).
 * Strictly omits full Memo body and retry payload to keep abandoned records bounded and non-executable.
 */
export type AbandonedMemoNotice = {
  installationId: string;
  key: string;
  operation: MemoOperation;
  projectId: string;
  memoId: string | null;
  titlePreview: string;
  expectedRowVersion: number | null;
  createdAt: string;
  abandonedAt: string;
  outcome: "unknown";
  retryDisposition: "abandoned";
};

export type MemoRecoveryRecord = {
  version: 1;
  active: PendingMemoAttempt | null;
  notices: AbandonedMemoNotice[];
};

export type MemoCreateDraftRecord = {
  version: 1;
  mode: "create";
  projectId: string;
  memoId: null;
  baseRowVersion: null;
  title: string;
  body: string;
  updatedAt: string;
};

/**
 * Sparse edit draft: stores ONLY fields the user actually modified alongside
 * `baseRowVersion` so untouched server Memo bodies are NEVER persisted in browser storage.
 */
export type MemoEditDraftRecord = {
  version: 1;
  mode: "edit";
  projectId: string;
  memoId: string;
  baseRowVersion: number;
  title?: string;
  body?: string;
  updatedAt: string;
};

export type MemoDraftRecord = MemoCreateDraftRecord | MemoEditDraftRecord;

export type StorageLike = Pick<Storage, "getItem" | "setItem" | "removeItem">;

export function defaultSessionStorage(): StorageLike | null {
  try {
    if (typeof window !== "undefined" && window.sessionStorage) return window.sessionStorage;
    if (typeof globalThis !== "undefined" && "sessionStorage" in globalThis && globalThis.sessionStorage) {
      return globalThis.sessionStorage;
    }
  } catch {
    return null;
  }
  return null;
}

const VALID_PENDING_STATUSES = new Set<PendingMemoStatus>(["pending", "uncertain", "not_executed", "abandoned_confirm"]);

function isIsoTimestamp(value: unknown): value is string {
  return typeof value === "string" &&
    /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(value) &&
    Number.isFinite(Date.parse(value));
}

function hasExactKeys(doc: Record<string, unknown>, allowed: readonly string[]): boolean {
  const keys = Object.keys(doc);
  return keys.length === allowed.length && keys.every(key => allowed.includes(key));
}

export const FALLBACK_TITLE_PREVIEW = "(제목 없음)";
// eslint-disable-next-line no-control-regex
const PREVIEW_CONTROL_RE = /[\x00-\x1f\x7f-\x9f\u2028\u2029]/g;

function stripLoneSurrogates(value: string): string {
  let out = "";
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff) {
      if (i + 1 < value.length) {
        const next = value.charCodeAt(i + 1);
        if (next >= 0xdc00 && next <= 0xdfff) {
          out += value[i]! + value[i + 1]!;
          i++;
        }
      }
    } else if (code < 0xdc00 || code > 0xdfff) {
      out += value[i]!;
    }
  }
  return out;
}

export function sanitizeTitlePreview(title: string): string {
  const cleaned = stripLoneSurrogates(title).replace(PREVIEW_CONTROL_RE, " ").trim();
  if (!cleaned) return FALLBACK_TITLE_PREVIEW;
  let out = "";
  let scalars = 0;
  for (const ch of cleaned) {
    if (scalars >= MEMO_TITLE_MAX_SCALARS) break;
    const candidate = out + ch;
    if (utf8ByteLength(candidate) > MEMO_TITLE_MAX_UTF8_BYTES) break;
    out = candidate;
    scalars++;
  }
  const finalTitle = out.trim();
  return finalTitle && validateMemoTitle(finalTitle).valid ? finalTitle : FALLBACK_TITLE_PREVIEW;
}

export function isValidPendingAttempt(value: unknown): value is PendingMemoAttempt {
  const doc = object(value);
  if (!doc) return false;
  if (!hasExactKeys(doc, [
    "installationId",
    "key",
    "operation",
    "projectId",
    "memoId",
    "titlePreview",
    "payload",
    "createdAt",
    "dispatched",
    "attemptCount",
    "status",
  ])) return false;

  if (!isSafeNonEmptyId(doc.installationId)) return false;
  if (!isMemoUuid(doc.key)) return false;
  if (!isMemoOperation(doc.operation)) return false;
  if (!isSafeNonEmptyId(doc.projectId)) return false;
  if (doc.memoId !== null && !isSafeNonEmptyId(doc.memoId)) return false;
  if (typeof doc.titlePreview !== "string" || !validateMemoTitle(doc.titlePreview).valid) return false;
  if (!isIsoTimestamp(doc.createdAt)) return false;
  if (typeof doc.dispatched !== "boolean") return false;
  if (typeof doc.attemptCount !== "number" || !Number.isSafeInteger(doc.attemptCount) || doc.attemptCount < 0) return false;
  if (typeof doc.status !== "string" || !VALID_PENDING_STATUSES.has(doc.status as PendingMemoStatus)) return false;
  return validateMemoPayload(doc.operation, doc.payload, doc.projectId, doc.memoId);
}

export function isValidAbandonedNotice(value: unknown): value is AbandonedMemoNotice {
  const doc = object(value);
  if (!doc) return false;
  // Strictly enforce exact metadata-only keyset (forbids body, payload, input).
  if (!hasExactKeys(doc, [
    "installationId",
    "key",
    "operation",
    "projectId",
    "memoId",
    "titlePreview",
    "expectedRowVersion",
    "createdAt",
    "abandonedAt",
    "outcome",
    "retryDisposition",
  ])) return false;

  if (!isSafeNonEmptyId(doc.installationId)) return false;
  if (!isMemoUuid(doc.key)) return false;
  if (!isMemoOperation(doc.operation)) return false;
  if (!isSafeNonEmptyId(doc.projectId)) return false;
  if (doc.memoId !== null && !isSafeNonEmptyId(doc.memoId)) return false;
  if (typeof doc.titlePreview !== "string" || !validateMemoTitle(doc.titlePreview).valid) return false;
  if (doc.expectedRowVersion !== null && !isMemoRowVersion(doc.expectedRowVersion)) return false;
  if (!isIsoTimestamp(doc.createdAt) || !isIsoTimestamp(doc.abandonedAt)) return false;
  if (doc.outcome !== "unknown" || doc.retryDisposition !== "abandoned") return false;
  return true;
}

export function isValidRecoveryRecord(value: unknown): value is MemoRecoveryRecord {
  const doc = object(value);
  if (!doc || !hasExactKeys(doc, ["version", "active", "notices"])) return false;
  if (doc.version !== 1) return false;
  if (doc.active !== null && !isValidPendingAttempt(doc.active)) return false;
  if (!Array.isArray(doc.notices) || doc.notices.length > MAX_ABANDONED_NOTICES) return false;

  const seen = new Set<string>();
  if (doc.active !== null) {
    seen.add(`${doc.active.installationId}:${doc.active.key}`);
  }
  for (const notice of doc.notices) {
    if (!isValidAbandonedNotice(notice)) return false;
    const compound = `${notice.installationId}:${notice.key}`;
    if (seen.has(compound)) return false;
    seen.add(compound);
  }
  return true;
}

export function emptyRecoveryRecord(): MemoRecoveryRecord {
  return {version: 1, active: null, notices: []};
}

export function loadRecoveryRecord(storage: StorageLike | null):
  | {ok: true; record: MemoRecoveryRecord; raw: string | null}
  | {ok: false; error: "unavailable" | "corrupt"} {
  if (!storage) return {ok: false, error: "unavailable"};
  let raw: string | null;
  try {
    raw = storage.getItem(MEMO_RECOVERY_STORAGE_KEY);
  } catch {
    return {ok: false, error: "unavailable"};
  }
  if (raw === null) {
    return {ok: true, record: emptyRecoveryRecord(), raw: null};
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!isValidRecoveryRecord(parsed)) {
      return {ok: false, error: "corrupt"};
    }
    return {ok: true, record: parsed, raw};
  } catch {
    return {ok: false, error: "corrupt"};
  }
}

/**
 * Persists the recovery record with strict readback verification and CAS against the
 * last observed raw string so concurrent tab corruption or storage quota failures fail closed.
 */
export function saveRecoveryRecord(
  storage: StorageLike | null,
  next: MemoRecoveryRecord,
  expectedRaw: string | null,
): {ok: true; raw: string} | {ok: false; error: "unavailable" | "invalid" | "conflict" | "persist_failed"} {
  if (!storage) return {ok: false, error: "unavailable"};
  if (!isValidRecoveryRecord(next)) return {ok: false, error: "invalid"};
  try {
    const current = storage.getItem(MEMO_RECOVERY_STORAGE_KEY);
    if (current !== expectedRaw) {
      return {ok: false, error: "conflict"};
    }
    const raw = JSON.stringify(next);
    storage.setItem(MEMO_RECOVERY_STORAGE_KEY, raw);
    if (storage.getItem(MEMO_RECOVERY_STORAGE_KEY) !== raw) {
      return {ok: false, error: "persist_failed"};
    }
    return {ok: true, raw};
  } catch {
    return {ok: false, error: "persist_failed"};
  }
}

export function createAbandonedNotice(pending: PendingMemoAttempt, abandonedAt = new Date().toISOString()): AbandonedMemoNotice {
  const expectedRowVersion = "expectedRowVersion" in pending.payload && isMemoRowVersion(pending.payload.expectedRowVersion)
    ? pending.payload.expectedRowVersion
    : null;
  return {
    installationId: pending.installationId,
    key: pending.key,
    operation: pending.operation,
    projectId: pending.projectId,
    memoId: pending.memoId,
    titlePreview: sanitizeTitlePreview(pending.titlePreview),
    expectedRowVersion,
    createdAt: pending.createdAt,
    abandonedAt,
    outcome: "unknown",
    retryDisposition: "abandoned",
  };
}

export function isValidDraftRecord(value: unknown): value is MemoDraftRecord {
  const doc = object(value);
  if (!doc) return false;
  if (doc.version !== 1) return false;
  if (doc.mode !== "create" && doc.mode !== "edit") return false;
  if (typeof doc.projectId !== "string" || doc.projectId.length > 200) return false;
  if (!isIsoTimestamp(doc.updatedAt)) return false;

  if (doc.mode === "create") {
    if (!hasExactKeys(doc, [
      "version",
      "mode",
      "projectId",
      "memoId",
      "baseRowVersion",
      "title",
      "body",
      "updatedAt",
    ])) return false;
    if (doc.memoId !== null || doc.baseRowVersion !== null) return false;
    if (typeof doc.title !== "string" || typeof doc.body !== "string") return false;
    return validateMemoBody(doc.body).valid;
  }

  // Sparse edit draft: allow only known keys, require at least one modified field (title or body),
  // and require a valid positive baseRowVersion.
  const allowedEditKeys = ["version", "mode", "projectId", "memoId", "baseRowVersion", "title", "body", "updatedAt"];
  const keys = Object.keys(doc);
  if (!keys.every(key => allowedEditKeys.includes(key))) return false;
  if (!isSafeNonEmptyId(doc.memoId)) return false;
  if (!isMemoRowVersion(doc.baseRowVersion)) return false;
  if (doc.title === undefined && doc.body === undefined) return false;
  if (doc.title !== undefined && typeof doc.title !== "string") return false;
  if (doc.body !== undefined && (typeof doc.body !== "string" || !validateMemoBody(doc.body).valid)) return false;
  return true;
}

export function loadDraftRecord(storage: StorageLike | null): MemoDraftRecord | null {
  if (!storage) return null;
  try {
    const raw = storage.getItem(MEMO_DRAFT_STORAGE_KEY);
    if (raw === null) return null;
    const parsed: unknown = JSON.parse(raw);
    return isValidDraftRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

export function saveDraftRecord(storage: StorageLike | null, draft: MemoDraftRecord): boolean {
  if (!storage || !isValidDraftRecord(draft)) return false;
  try {
    const raw = JSON.stringify(draft);
    storage.setItem(MEMO_DRAFT_STORAGE_KEY, raw);
    return storage.getItem(MEMO_DRAFT_STORAGE_KEY) === raw;
  } catch {
    return false;
  }
}

export function clearDraftRecord(storage: StorageLike | null): void {
  if (!storage) return;
  try {
    storage.removeItem(MEMO_DRAFT_STORAGE_KEY);
  } catch {
    // Clearing an optional draft never throws into UI flow.
  }
}
