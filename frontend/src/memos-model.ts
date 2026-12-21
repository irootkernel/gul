import {isPrivateHandleRef} from "./correlation-client";
import {object} from "./platform/library-transport";
import type {ToolHealthState} from "./tool-health";

export class MemoShapeError extends Error {
  constructor(field: string) {
    super(`invalid memo payload: ${field}`);
  }
}

export const MEMO_STATES = ["open", "done", "dismissed"] as const;
export type MemoState = (typeof MEMO_STATES)[number];
export type MemoFilterState = MemoState | "all";
export const MEMO_FILTER_STATES: readonly MemoFilterState[] = ["open", "done", "dismissed", "all"];

export const MEMO_OPERATIONS = ["add", "update", "done", "dismiss", "reopen"] as const;
export type MemoOperation = (typeof MEMO_OPERATIONS)[number];

// Exact Sorage v0.1.6 validation bounds (packages/core/src/memo/memos.ts & memo-protocol.ts).
export const MEMO_TITLE_MAX_SCALARS = 200;
export const MEMO_TITLE_MAX_UTF8_BYTES = 800;
export const MEMO_QUERY_MAX_SCALARS = 200;
export const MEMO_QUERY_MAX_UTF8_BYTES = 800;
export const MEMO_REQUEST_MAX_BYTES = 512 * 1024; // 524,288 bytes JSON payload cap

export type SorageIdentity = {
  installationId: string;
  version: string;
};

export type MemoActor = {
  kind: string;
  id: string | null;
};

export type MemoSummary = {
  id: string;
  projectId: string;
  title: string;
  state: MemoState;
  rowVersion: number;
  createdAt: string | null;
  updatedAt: string | null;
  closedAt: string | null;
  projectSlug: string | null;
  projectDisplayName: string | null;
  projectStatus: string | null;
  bodyPreview: string;
  bodyPreviewTruncated: boolean;
  contextRefs: string[];
};

export type MemoDetail = {
  id: string;
  projectId: string;
  title: string;
  body: string;
  state: MemoState;
  rowVersion: number;
  createdAt: string | null;
  updatedAt: string | null;
  closedAt: string | null;
  createdBy: MemoActor | null;
  updatedBy: MemoActor | null;
  closedBy: MemoActor | null;
  contextRefs: string[];
};

export type MemoListPage = {
  items: MemoSummary[];
  nextCursor: string | null;
};

export type MemoReceipt = {
  memo: MemoDetail;
  changed: boolean;
  replayed: boolean;
};

export type MemoAddPayload = {
  projectId: string;
  title: string;
  body: string;
};

export type MemoUpdatePayload = {
  expectedRowVersion: number;
  title?: string;
  body?: string;
};

export type MemoStatePayload = {
  expectedRowVersion: number;
};

export type MemoMutationPayload = MemoAddPayload | MemoUpdatePayload | MemoStatePayload;

export type MemoFilters = {
  projectId: string;
  allProjects: boolean;
  state: MemoFilterState;
  query: string;
};

export const defaultMemoFilters: MemoFilters = {
  projectId: "",
  allProjects: false,
  state: "open",
  query: "",
};

export type MemosAreaState =
  | "loading"
  | "disabled"
  | "unregistered"
  | "absent"
  | "remoteHidden"
  | "unavailable"
  | "denied"
  | "incompatible"
  | "busy"
  | "ready";

const textEncoder = new TextEncoder();
const LOWERCASE_UUID_RE = /^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/;
// eslint-disable-next-line no-control-regex
const TITLE_FORBIDDEN_RE = /[\x00-\x1f\x7f-\x9f\u2028\u2029]/;

export function utf8ByteLength(value: string): number {
  return textEncoder.encode(value).byteLength;
}

export function hasLoneSurrogate(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff) {
      if (i + 1 >= value.length) return true;
      const next = value.charCodeAt(i + 1);
      if (next < 0xdc00 || next > 0xdfff) return true;
      i++;
    } else if (code >= 0xdc00 && code <= 0xdfff) {
      return true;
    }
  }
  return false;
}

export function isMemoUuid(value: unknown): value is string {
  return typeof value === "string" && LOWERCASE_UUID_RE.test(value);
}

export function isSafeNonEmptyId(value: unknown): value is string {
  return typeof value === "string" && value.length > 0 && value.length <= 200 &&
    !TITLE_FORBIDDEN_RE.test(value) && !hasLoneSurrogate(value);
}

export function isMemoRowVersion(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

export function isMemoState(value: unknown): value is MemoState {
  return value === "open" || value === "done" || value === "dismissed";
}

export function isMemoOperation(value: unknown): value is MemoOperation {
  return value === "add" || value === "update" || value === "done" || value === "dismiss" || value === "reopen";
}

export type TitleValidationResult = {
  valid: boolean;
  trimmed: string;
  scalarCount: number;
  byteCount: number;
  reason?: "empty" | "control" | "surrogate" | "tooLongChars" | "tooLongBytes";
};

export function validateMemoTitle(value: string): TitleValidationResult {
  const trimmed = value.trim();
  const scalarCount = Array.from(trimmed).length;
  const byteCount = utf8ByteLength(value);
  const trimmedBytes = utf8ByteLength(trimmed);
  if (hasLoneSurrogate(value)) return {valid: false, trimmed, scalarCount, byteCount, reason: "surrogate"};
  if (TITLE_FORBIDDEN_RE.test(value)) return {valid: false, trimmed, scalarCount, byteCount, reason: "control"};
  if (scalarCount === 0) return {valid: false, trimmed, scalarCount, byteCount, reason: "empty"};
  if (scalarCount > MEMO_TITLE_MAX_SCALARS) return {valid: false, trimmed, scalarCount, byteCount, reason: "tooLongChars"};
  if (byteCount > MEMO_TITLE_MAX_UTF8_BYTES || trimmedBytes > MEMO_TITLE_MAX_UTF8_BYTES) {
    return {valid: false, trimmed, scalarCount, byteCount, reason: "tooLongBytes"};
  }
  return {valid: true, trimmed, scalarCount, byteCount};
}

export type BodyValidationResult = {
  valid: boolean;
  byteCount: number;
  reason?: "nul" | "surrogate";
};

export function validateMemoBody(value: string): BodyValidationResult {
  const byteCount = utf8ByteLength(value);
  if (value.includes("\0")) return {valid: false, byteCount, reason: "nul"};
  if (hasLoneSurrogate(value)) return {valid: false, byteCount, reason: "surrogate"};
  return {valid: true, byteCount};
}

export function validateMemoQuery(value: string): {valid: boolean; scalarCount: number; byteCount: number} {
  const scalarCount = Array.from(value).length;
  const byteCount = utf8ByteLength(value);
  const valid = !hasLoneSurrogate(value) && scalarCount <= MEMO_QUERY_MAX_SCALARS && byteCount <= MEMO_QUERY_MAX_UTF8_BYTES;
  return {valid, scalarCount, byteCount};
}

export function measureMemoPayloadBytes(payload: MemoMutationPayload): number {
  return utf8ByteLength(JSON.stringify(payload));
}

function hasOnlyKeys(value: Record<string, unknown>, allowed: readonly string[]): boolean {
  return Object.keys(value).every(key => allowed.includes(key));
}

export function validateMemoPayload(
  operation: MemoOperation,
  payload: unknown,
  projectId: string,
  memoId: string | null,
): payload is MemoMutationPayload {
  const doc = object(payload);
  if (!doc || !isSafeNonEmptyId(projectId)) return false;

  if (operation === "add") {
    if (memoId !== null) return false;
    if (!hasOnlyKeys(doc, ["projectId", "title", "body"])) return false;
    if (doc.projectId !== projectId) return false;
    if (typeof doc.title !== "string" || !validateMemoTitle(doc.title).valid) return false;
    if (typeof doc.body !== "string" || !validateMemoBody(doc.body).valid) return false;
    return measureMemoPayloadBytes(doc as MemoAddPayload) <= MEMO_REQUEST_MAX_BYTES;
  }

  if (!isSafeNonEmptyId(memoId) || !isMemoRowVersion(doc.expectedRowVersion)) return false;

  if (operation === "update") {
    if (!hasOnlyKeys(doc, ["expectedRowVersion", "title", "body"])) return false;
    if (doc.title === undefined && doc.body === undefined) return false;
    if (doc.title !== undefined && (typeof doc.title !== "string" || !validateMemoTitle(doc.title).valid)) return false;
    if (doc.body !== undefined && (typeof doc.body !== "string" || !validateMemoBody(doc.body).valid)) return false;
    return measureMemoPayloadBytes(doc as MemoUpdatePayload) <= MEMO_REQUEST_MAX_BYTES;
  }

  if (!hasOnlyKeys(doc, ["expectedRowVersion"])) return false;
  return measureMemoPayloadBytes(doc as MemoStatePayload) <= MEMO_REQUEST_MAX_BYTES;
}

export const PATH_REDACTED_SENTINEL = "[path redacted]";
const PRIVATE_REF_RE = /aq:[a-z0-9-]+:(?:lock-request|request-key|grant(?:-id)?|mutation-key|plan-token|page-token|credential|token|local-path):/i;
const PRIVATE_CREDENTIAL_RE = /(?:\bbearer\s+\S|\b(?:sk-(?:proj-)?[a-z0-9_-]{12,}|gh[pousr]_[a-z0-9]+)|:\/\/[^/\s]+:[^/\s]+@)/i;
const HOST_PATH_SPAN_RE = /(?:file:\/\/|~\/|[a-zA-Z]:[\\/]|\\\\|\/|\\)/i;

function looksLikeHostPathSpan(span: string): boolean {
  if (span.length === 0) return false;
  let current = span;
  for (let i = 0; i < 2; i++) {
    if (HOST_PATH_SPAN_RE.test(current)) return true;
    if (!current.includes("%")) break;
    try {
      const decoded = decodeURIComponent(current);
      if (decoded === current) break;
      current = decoded;
    } catch {
      if (/%2f|%5c/i.test(current)) return true;
      break;
    }
  }
  return HOST_PATH_SPAN_RE.test(current);
}

function looksLikePrivateRef(value: string): boolean {
  let current = value;
  for (let i = 0; i < 2; i++) {
    if (PRIVATE_REF_RE.test(current) || PRIVATE_CREDENTIAL_RE.test(current)) return true;
    try {
      const decoded = decodeURIComponent(current);
      if (decoded === current) break;
      current = decoded;
    } catch {
      break;
    }
  }
  return PRIVATE_REF_RE.test(current) || PRIVATE_CREDENTIAL_RE.test(current);
}

const ADJACENT_HOST_PATH_START_SOURCE = "(?:file:\\/\\/|~\\/|[a-zA-Z]:[\\\\/]|\\\\\\\\)";
const MAX_AMBIGUOUS_BACKTRACKS = 20_000;

function matchesRedactedGap(span: string): boolean {
  return span.length > 0 && (span === PATH_REDACTED_SENTINEL || looksLikeHostPathSpan(span));
}

function findPathSignal(value: string, from: number, end: number): number {
  for (let i = from; i < end; i++) {
    const ch = value.charCodeAt(i);
    if (ch === 47 /* / */ || ch === 92 /* \ */ || ch === 37 /* % */) {
      return i;
    }
  }
  return -1;
}

type ProjectedMatchFrame =
  | {
      readonly kind: "seg";
      readonly gapIndex: number;
      readonly pos: number;
      readonly stateKey: number;
      readonly seg: string;
      readonly maxFound: number;
      checkedLiteral: boolean;
      nextSearch: number;
    }
  | {
      readonly kind: "adjacent";
      readonly gapIndex: number;
      readonly pos: number;
      readonly stateKey: number;
      readonly maxMid: number;
      phase: 0 | 1 | 2 | 3;
      signal: number;
      nextSearch: number;
      adjacentRe: RegExp | null;
    };

/**
 * Matches submitted text against Gul's R3-09 projected receipt text
 * (`sorageText`: `RedactHostPaths` -> `"[path redacted]"`, or `IsPrivateRef` omission -> `""`).
 * Exact equality always passes; redacted receipts must match every literal surrounding segment
 * in order with a distinct non-empty span at each sentinel that is either an identical submitted
 * `"[path redacted]"` marker or a host-path-like omitted span.
 */
export function matchesProjectedText(submitted: string, returned: string): boolean {
  if (returned === submitted) return true;
  if (returned === "" && submitted !== "") {
    return looksLikePrivateRef(submitted);
  }
  if (!returned.includes(PATH_REDACTED_SENTINEL)) return false;

  const parts = returned.split(PATH_REDACTED_SENTINEL);
  const prefix = parts[0]!;
  const suffix = parts[parts.length - 1]!;
  if (!submitted.startsWith(prefix) || !submitted.endsWith(suffix)) return false;

  const startPos = prefix.length;
  const limit = submitted.length - suffix.length;
  const numGaps = parts.length - 1;
  if (startPos >= limit) return false;

  const minRemaining = new Int32Array(numGaps);
  minRemaining[numGaps - 1] = 1;
  for (let i = numGaps - 2; i >= 0; i--) {
    minRemaining[i] = 1 + parts[i + 1]!.length + minRemaining[i + 1]!;
  }
  if (limit - startPos < minRemaining[0]!) return false;

  // Iterative O(1)-space fast path for unambiguous / first-match receipts
  // (e.g. thousands of `/tmp/N\n` lines -> `[path redacted]\n`) with zero recursion
  // and zero backtracking budget consumption.
  {
    let pos = startPos;
    let greedyOk = true;
    for (let gapIndex = 0; gapIndex < numGaps - 1; gapIndex++) {
      if (limit - pos < minRemaining[gapIndex]!) {
        greedyOk = false;
        break;
      }
      const seg = parts[gapIndex + 1]!;
      if (seg === "") {
        const maxMid = limit - minRemaining[gapIndex + 1]!;
        if (submitted.startsWith(PATH_REDACTED_SENTINEL, pos)) {
          const mid = pos + PATH_REDACTED_SENTINEL.length;
          if (mid <= maxMid) {
            pos = mid;
            continue;
          }
        }
        greedyOk = false;
        break;
      }
      const maxFound = limit - seg.length - minRemaining[gapIndex + 1]!;
      let matchedNextPos = -1;
      if (submitted.startsWith(PATH_REDACTED_SENTINEL, pos)) {
        const literalEnd = pos + PATH_REDACTED_SENTINEL.length;
        if (literalEnd <= maxFound && submitted.startsWith(seg, literalEnd)) {
          matchedNextPos = literalEnd + seg.length;
        }
      }
      if (matchedNextPos === -1) {
        const signal = findPathSignal(submitted, pos, maxFound);
        if (signal !== -1) {
          let searchFrom = signal + 1;
          while (searchFrom <= maxFound) {
            const found = submitted.indexOf(seg, searchFrom);
            if (found === -1 || found > maxFound) break;
            if (looksLikeHostPathSpan(submitted.slice(pos, found))) {
              matchedNextPos = found + seg.length;
              break;
            }
            searchFrom = found + 1;
          }
        }
      }
      if (matchedNextPos === -1) {
        if (gapIndex === 0) return false;
        greedyOk = false;
        break;
      }
      pos = matchedNextPos;
    }
    if (greedyOk && matchesRedactedGap(submitted.slice(pos, limit))) {
      return true;
    }
  }

  if (numGaps === 1) return false;

  // Iterative explicit-stack fallback for ambiguous splits and adjacent markers.
  // Forward advances never recurse and never consume backtracking budget;
  // only failed branch retries and unwinding count against MAX_AMBIGUOUS_BACKTRACKS.
  const failed = new Set<number>();
  const stride = limit + 1;
  let backtracks = 0;

  const createFrame = (gapIndex: number, pos: number, stateKey: number): ProjectedMatchFrame => {
    const seg = parts[gapIndex + 1]!;
    if (seg === "") {
      return {
        kind: "adjacent",
        gapIndex,
        pos,
        stateKey,
        maxMid: limit - minRemaining[gapIndex + 1]!,
        phase: 0,
        signal: -2,
        nextSearch: pos + 1,
        adjacentRe: null,
      };
    }
    return {
      kind: "seg",
      gapIndex,
      pos,
      stateKey,
      seg,
      maxFound: limit - seg.length - minRemaining[gapIndex + 1]!,
      checkedLiteral: false,
      nextSearch: -1,
    };
  };

  const nextCandidate = (frame: ProjectedMatchFrame): number => {
    if (frame.kind === "seg") {
      if (!frame.checkedLiteral) {
        frame.checkedLiteral = true;
        if (submitted.startsWith(PATH_REDACTED_SENTINEL, frame.pos)) {
          const literalEnd = frame.pos + PATH_REDACTED_SENTINEL.length;
          if (literalEnd <= frame.maxFound && submitted.startsWith(frame.seg, literalEnd)) {
            return literalEnd + frame.seg.length;
          }
        }
      }
      if (frame.nextSearch === -1) {
        const signal = findPathSignal(submitted, frame.pos, frame.maxFound);
        if (signal === -1) {
          frame.nextSearch = frame.maxFound + 1;
          return -1;
        }
        frame.nextSearch = signal + 1;
      }
      while (frame.nextSearch <= frame.maxFound) {
        const found = submitted.indexOf(frame.seg, frame.nextSearch);
        if (found === -1 || found > frame.maxFound) {
          frame.nextSearch = frame.maxFound + 1;
          return -1;
        }
        frame.nextSearch = found + 1;
        if (looksLikeHostPathSpan(submitted.slice(frame.pos, found))) {
          return found + frame.seg.length;
        }
      }
      return -1;
    }

    if (frame.phase === 0) {
      frame.phase = 1;
      // 1. Literal "[path redacted]" immediately at cursor.
      if (submitted.startsWith(PATH_REDACTED_SENTINEL, frame.pos)) {
        const mid = frame.pos + PATH_REDACTED_SENTINEL.length;
        if (mid <= frame.maxMid) {
          return mid;
        }
      }
    }
    if (frame.phase === 1) {
      if (frame.signal === -2) {
        frame.signal = findPathSignal(submitted, frame.pos, frame.maxMid);
        if (frame.signal === -1) {
          frame.phase = 3;
          return -1;
        }
        frame.nextSearch = frame.signal + 1;
      }
      // 2. Host-path span ending right before a literal "[path redacted]".
      while (frame.nextSearch <= frame.maxMid) {
        const mid = submitted.indexOf(PATH_REDACTED_SENTINEL, frame.nextSearch);
        if (mid === -1 || mid > frame.maxMid) break;
        frame.nextSearch = mid + 1;
        if (looksLikeHostPathSpan(submitted.slice(frame.pos, mid))) {
          return mid;
        }
      }
      frame.phase = 2;
    }
    if (frame.phase === 2) {
      // 3. Adjacent distinct host-path start token (file://, ~/, C:\, \\) without splitting a single path on bare '/' or '\'.
      if (frame.adjacentRe === null) {
        const re = new RegExp(ADJACENT_HOST_PATH_START_SOURCE, "gi");
        re.lastIndex = frame.signal + 1;
        frame.adjacentRe = re;
      }
      let match: RegExpExecArray | null;
      while ((match = frame.adjacentRe.exec(submitted)) !== null) {
        const mid = match.index;
        if (mid > frame.maxMid) break;
        if (looksLikeHostPathSpan(submitted.slice(frame.pos, mid))) {
          return mid;
        }
      }
      frame.phase = 3;
    }
    return -1;
  };

  const stack: ProjectedMatchFrame[] = [createFrame(0, startPos, startPos)];

  while (stack.length > 0) {
    const frame = stack[stack.length - 1]!;
    const nextPos = nextCandidate(frame);
    if (nextPos === -1) {
      failed.add(frame.stateKey);
      stack.pop();
      if (stack.length > 0 && ++backtracks > MAX_AMBIGUOUS_BACKTRACKS) {
        return false;
      }
      continue;
    }

    const nextGap = frame.gapIndex + 1;
    if (nextGap === numGaps - 1) {
      if (matchesRedactedGap(submitted.slice(nextPos, limit))) {
        return true;
      }
      if (++backtracks > MAX_AMBIGUOUS_BACKTRACKS) {
        return false;
      }
      continue;
    }

    if (limit - nextPos < minRemaining[nextGap]!) {
      if (++backtracks > MAX_AMBIGUOUS_BACKTRACKS) {
        return false;
      }
      continue;
    }

    const nextKey = nextGap * stride + nextPos;
    if (failed.has(nextKey)) {
      if (++backtracks > MAX_AMBIGUOUS_BACKTRACKS) {
        return false;
      }
      continue;
    }

    stack.push(createFrame(nextGap, nextPos, nextKey));
  }

  return false;
}

export function verifyMemoReceipt(
  receipt: MemoReceipt,
  operation: MemoOperation,
  projectId: string,
  memoId: string | null,
  payload: MemoMutationPayload,
  recover: boolean,
): boolean {
  if (recover && !receipt.replayed) return false;
  const memo = receipt.memo;
  if (memo.projectId !== projectId) return false;
  if (!isMemoRowVersion(memo.rowVersion)) return false;
  if (memo.state !== "open" && memo.rowVersion < 2) return false;

  if (operation === "add") {
    const addPayload = payload as MemoAddPayload;
    return receipt.changed &&
      memo.rowVersion === 1 &&
      memo.state === "open" &&
      matchesProjectedText(addPayload.title.trim(), memo.title) &&
      matchesProjectedText(addPayload.body, memo.body);
  }

  const versioned = payload as MemoUpdatePayload | MemoStatePayload;
  if (memo.id !== memoId) return false;
  if (memo.rowVersion !== versioned.expectedRowVersion + (receipt.changed ? 1 : 0)) return false;

  if (operation === "update") {
    const upd = payload as MemoUpdatePayload;
    if (memo.state !== "open") return false;
    if (upd.title !== undefined && !matchesProjectedText(upd.title.trim(), memo.title)) return false;
    if (upd.body !== undefined && !matchesProjectedText(upd.body, memo.body)) return false;
    return true;
  }

  const wantState: MemoState = operation === "done" ? "done" : operation === "dismiss" ? "dismissed" : "open";
  return memo.state === wantState;
}

function reqString(value: unknown, field: string): string {
  if (typeof value !== "string" || value.length === 0) throw new MemoShapeError(field);
  return value;
}

function optString(value: unknown, field: string): string | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== "string") throw new MemoShapeError(field);
  return value;
}

function optBool(value: unknown, field: string): boolean | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== "boolean") throw new MemoShapeError(field);
  return value;
}

function reqBool(value: unknown, field: string): boolean {
  if (typeof value !== "boolean") throw new MemoShapeError(field);
  return value;
}

function reqPosInt(value: unknown, field: string): number {
  if (!isMemoRowVersion(value)) throw new MemoShapeError(field);
  return value;
}

function parseActor(raw: unknown, field: string): MemoActor | null {
  if (raw === undefined || raw === null) return null;
  const doc = object(raw);
  if (!doc) throw new MemoShapeError(field);
  return {
    kind: reqString(doc.kind, `${field}.kind`),
    id: optString(doc.id, `${field}.id`),
  };
}

export function parseSorageIdentity(raw: unknown): SorageIdentity {
  const doc = object(raw);
  if (!doc) throw new MemoShapeError("identity");
  const installationId = reqString(doc.installationId, "identity.installationId");
  if (!isSafeNonEmptyId(installationId)) throw new MemoShapeError("identity.installationId");
  return {
    installationId,
    version: optString(doc.version, "identity.version") ?? "",
  };
}

export function parseMemoSummary(raw: unknown, field = "memoSummary"): MemoSummary {
  const doc = object(raw);
  if (!doc) throw new MemoShapeError(field);
  const state = doc.state;
  if (!isMemoState(state)) throw new MemoShapeError(`${field}.state`);
  return {
    id: reqString(doc.id, `${field}.id`),
    projectId: reqString(doc.projectId, `${field}.projectId`),
    title: optString(doc.title, `${field}.title`) ?? "",
    state,
    rowVersion: reqPosInt(doc.rowVersion, `${field}.rowVersion`),
    createdAt: optString(doc.createdAt, `${field}.createdAt`),
    updatedAt: optString(doc.updatedAt, `${field}.updatedAt`),
    closedAt: optString(doc.closedAt, `${field}.closedAt`),
    projectSlug: optString(doc.projectSlug, `${field}.projectSlug`),
    projectDisplayName: optString(doc.projectDisplayName, `${field}.projectDisplayName`),
    projectStatus: optString(doc.projectStatus, `${field}.projectStatus`),
    bodyPreview: optString(doc.bodyPreview, `${field}.bodyPreview`) ?? "",
    bodyPreviewTruncated: optBool(doc.bodyPreviewTruncated, `${field}.bodyPreviewTruncated`) ?? false,
    contextRefs: Array.isArray(doc.context_refs)
      ? doc.context_refs.filter((ref): ref is string => typeof ref === "string" && !isPrivateHandleRef(ref))
      : [],
  };
}

export function parseMemoList(raw: unknown, pageNext?: string | null): MemoListPage {
  const doc = object(raw);
  if (!doc) throw new MemoShapeError("memoList");
  if (!Array.isArray(doc.items)) throw new MemoShapeError("memoList.items");
  const items = doc.items.map((item, idx) => parseMemoSummary(item, `memoList.items[${idx}]`));
  const dataCursor = optString(doc.nextCursor, "memoList.nextCursor");
  const resolved = pageNext !== undefined ? pageNext : dataCursor;
  return {items, nextCursor: resolved && resolved.length > 0 ? resolved : null};
}

export function parseMemoDetail(raw: unknown, field = "memoDetail"): MemoDetail {
  const doc = object(raw);
  if (!doc) throw new MemoShapeError(field);
  const state = doc.state;
  if (!isMemoState(state)) throw new MemoShapeError(`${field}.state`);
  return {
    id: reqString(doc.id, `${field}.id`),
    projectId: reqString(doc.projectId, `${field}.projectId`),
    title: optString(doc.title, `${field}.title`) ?? "",
    body: optString(doc.body, `${field}.body`) ?? "",
    state,
    rowVersion: reqPosInt(doc.rowVersion, `${field}.rowVersion`),
    createdAt: optString(doc.createdAt, `${field}.createdAt`),
    updatedAt: optString(doc.updatedAt, `${field}.updatedAt`),
    closedAt: optString(doc.closedAt, `${field}.closedAt`),
    createdBy: parseActor(doc.createdBy, `${field}.createdBy`),
    updatedBy: parseActor(doc.updatedBy, `${field}.updatedBy`),
    closedBy: parseActor(doc.closedBy, `${field}.closedBy`),
    contextRefs: Array.isArray(doc.context_refs)
      ? doc.context_refs.filter((ref): ref is string => typeof ref === "string" && !isPrivateHandleRef(ref))
      : [],
  };
}

export function parseMemoReceipt(raw: unknown): MemoReceipt {
  const doc = object(raw);
  if (!doc) throw new MemoShapeError("memoReceipt");
  return {
    memo: parseMemoDetail(doc.memo, "memoReceipt.memo"),
    changed: reqBool(doc.changed, "memoReceipt.changed"),
    replayed: reqBool(doc.replayed, "memoReceipt.replayed"),
  };
}

export function composeMemosArea(
  health: ToolHealthState,
  failure: "denied" | "unavailable" | "incompatible" | "busy" | undefined,
  bootstrapped: boolean,
): MemosAreaState {
  if (health === "loading") return "loading";
  if (health === "disabled" || health === "unregistered" || health === "absent" || health === "remoteHidden" || health === "incompatible") {
    return health;
  }
  if (health === "unavailable") return "unavailable";
  if (failure === "denied") return "denied";
  if (failure === "incompatible") return "incompatible";
  if (failure === "busy") return "busy";
  if (failure === "unavailable") return "unavailable";
  if (health === "busy" && !bootstrapped) return "busy";
  return "ready";
}
