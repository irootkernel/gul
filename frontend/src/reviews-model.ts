import {reviewsCopy as copy} from "./i18n/ko";
import {cockpitObservedAt, object} from "./platform/library-transport";
import {stopHealthStates, transientHealthStates, type ToolHealthState} from "./tool-health";

// Closed Reviews DTOs: the T2 Mulgae projection field sets (architecture
// §15.2.4). Strings are strings or null, numbers are safe integers or null,
// and unknown keys are ignored. A violation makes the area incompatible.
export class ShapeError extends Error {
  constructor(what: string) { super("Mulgae read shape: " + what); }
}

export type Reason = {code: string | null; category: string | null; retryable: boolean | null; message: string | null};
export type Attempt = {
  review_id: string | null; attempt_id: string | null; availability: string | null; role: string | null;
  session_id: string | null; run_id: string | null; publication_receipt: string | null; reused: boolean | null;
};
export type RunRow = {
  run_id: string; session_id: string | null; kind: string | null; run_state: string | null; run_type: string | null;
  publication_status: string | null; coverage_status: string | null; content_verdict: string | null; ci_decision: string | null;
  started_at: string | null; updated_at: string | null; completed_at: string | null; scope: string | null;
  head_oid: string | null; head_state: string | null; base_oid: string | null; parent_run_ref: string | null; parent_run_id: string | null;
  context_refs: string[]; role_path_total: number | null; role_path_completed: number | null; role_path_failed: number | null;
  run_ref: string | null; diagnostic_only: boolean | null; selected_roles: string[];
};
export type RunsPage = {project_ref: string | null; omitted_count: number; runs: RunRow[]; reasons: Reason[]};
export type RunStatus = RunRow & {
  terminal_cause: string | null; terminal_phase: string | null; composite_attempts: Attempt[]; publication_receipt: string | null;
  reasons: Reason[];
};
export type Finding = {
  id: string; severity: string | null; confidence: string | null; lifecycle: string | null; provider: string | null;
  title: string | null; role: string | null;
};
export type FindingsPage = {
  returned_count: number | null; finding_count: number | null; minimum_severity: string | null; findings: Finding[]; reasons: Reason[];
};
export type RequirementItem = {
  requirement_id: string | null; owner_role: string | null; verdict: string | null; origin: string | null; reason: string | null;
  content_sha256: string | null; content_byte_length: number | null;
};
export type Requirements = {
  availability: string | null; evaluated_count: number | null; selected_count: number | null; partial: boolean; items: RequirementItem[];
};
export type RoleReport = {role: string | null; byte_length: number | null; sha256: string | null};
export type Inspection = FindingsPage & {
  kind: string | null; has_findings: boolean; run_id: string | null; run_ref: string | null; session_id: string | null; review_id: string | null;
  run_state: string | null; run_type: string | null; scope: string | null; publication_state: string | null; publication_status: string | null;
  ci_decision: string | null; content_verdict: string | null; coverage_status: string | null; structured_extraction_status: string | null;
  terminal_cause: string | null; terminal_phase: string | null; started_at: string | null; updated_at: string | null; completed_at: string | null;
  publication_receipt: string | null; diagnostic_only: boolean | null; head_oid: string | null; head_state: string | null; base_oid: string | null;
  parent_run_ref: string | null; parent_run_id: string | null; context_refs: string[]; selected_roles: string[];
  role_path_total: number | null; role_path_completed: number | null; role_path_failed: number | null;
  composite_attempts: Attempt[]; role_reports: RoleReport[]; requirements: Requirements | null;
};
export type Content = {
  finding_id: string | null; role: string | null; requirement_id: string | null; media_type: string | null; encoding: string | null;
  offset: number | null; next_offset: number | null; total_bytes: number | null; returned_bytes: number | null;
  content_sha256: string | null; content: string; reasons: Reason[];
};

type Doc = Record<string, unknown>;
function record(value: unknown, what: string): Doc {
  const doc = object(value);
  if (!doc) throw new ShapeError(what);
  return doc;
}
function str(doc: Doc, key: string): string | null {
  const value = doc[key];
  if (value === undefined || value === null) return null;
  if (typeof value !== "string") throw new ShapeError(key);
  return value;
}
function required(doc: Doc, key: string): string {
  const value = str(doc, key);
  if (!value) throw new ShapeError(key);
  return value;
}
function int(doc: Doc, key: string): number | null {
  const value = doc[key];
  if (value === undefined || value === null) return null;
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) throw new ShapeError(key);
  return value;
}
function bool(doc: Doc, key: string): boolean | null {
  const value = doc[key];
  if (value === undefined || value === null) return null;
  if (typeof value !== "boolean") throw new ShapeError(key);
  return value;
}
function texts(doc: Doc, key: string): string[] {
  const value = doc[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || !value.every(item => typeof item === "string")) throw new ShapeError(key);
  return value;
}
function rows<T>(doc: Doc, key: string, parse: (row: Doc) => T): T[] {
  const value = doc[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) throw new ShapeError(key);
  return value.map(row => parse(record(row, key)));
}

const parseReason = (doc: Doc): Reason =>
  ({code: str(doc, "code"), category: str(doc, "category"), retryable: bool(doc, "retryable"), message: str(doc, "message")});
const parseAttempt = (doc: Doc): Attempt => ({
  review_id: str(doc, "review_id"), attempt_id: str(doc, "attempt_id"), availability: str(doc, "availability"), role: str(doc, "role"),
  session_id: str(doc, "session_id"), run_id: str(doc, "run_id"), publication_receipt: str(doc, "publication_receipt"),
  reused: bool(doc, "reused"),
});

function parseRunFields(doc: Doc, run: string | null): RunRow {
  return {
    run_id: run ?? required(doc, "run_id"), session_id: str(doc, "session_id"), kind: str(doc, "kind"),
    run_state: str(doc, "run_state"), run_type: str(doc, "run_type"), publication_status: str(doc, "publication_status"),
    coverage_status: str(doc, "coverage_status"), content_verdict: str(doc, "content_verdict"), ci_decision: str(doc, "ci_decision"),
    started_at: str(doc, "started_at"), updated_at: str(doc, "updated_at"), completed_at: str(doc, "completed_at"),
    scope: str(doc, "scope"), head_oid: str(doc, "head_oid"), head_state: str(doc, "head_state"), base_oid: str(doc, "base_oid"),
    parent_run_ref: str(doc, "parent_run_ref"), parent_run_id: str(doc, "parent_run_id"), context_refs: texts(doc, "context_refs"),
    role_path_total: int(doc, "role_path_total"), role_path_completed: int(doc, "role_path_completed"),
    role_path_failed: int(doc, "role_path_failed"), run_ref: str(doc, "run_ref"), diagnostic_only: bool(doc, "diagnostic_only"),
    selected_roles: texts(doc, "selected_roles"),
  };
}

export const parseRunRow = (value: unknown): RunRow => parseRunFields(record(value, "run"), null);

export function parseRunsPage(value: unknown): RunsPage {
  const doc = record(value, "runs page");
  const omitted = int(doc, "omitted_count");
  if (omitted === null) throw new ShapeError("omitted_count");
  return {
    project_ref: str(doc, "project_ref"), omitted_count: omitted, runs: rows(doc, "runs", row => parseRunFields(row, null)),
    reasons: rows(doc, "reasons", parseReason),
  };
}

export function parseStatus(value: unknown): RunStatus {
  const doc = record(value, "status");
  return {
    ...parseRunFields(doc, null), terminal_cause: str(doc, "terminal_cause"), terminal_phase: str(doc, "terminal_phase"),
    composite_attempts: rows(doc, "composite_attempts", parseAttempt), publication_receipt: str(doc, "publication_receipt"),
    reasons: rows(doc, "reasons", parseReason),
  };
}

const parseFinding = (doc: Doc): Finding => ({
  id: required(doc, "id"), severity: str(doc, "severity"), confidence: str(doc, "confidence"), lifecycle: str(doc, "lifecycle"),
  provider: str(doc, "provider"), title: str(doc, "title"), role: str(doc, "role"),
});

export function parseFindingsPage(value: unknown): FindingsPage {
  const doc = record(value, "findings");
  return {
    returned_count: int(doc, "returned_count"), finding_count: int(doc, "finding_count"),
    minimum_severity: str(doc, "minimum_severity"), findings: rows(doc, "findings", parseFinding),
    reasons: rows(doc, "reasons", parseReason),
  };
}

function parseRequirements(value: unknown): Requirements | null {
  if (value === undefined || value === null) return null;
  const doc = record(value, "requirements");
  return {
    availability: str(doc, "availability"), evaluated_count: int(doc, "evaluated_count"), selected_count: int(doc, "selected_count"),
    partial: str(doc, "next_cursor") !== null,
    items: rows(doc, "items", item => ({
      requirement_id: str(item, "requirement_id"), owner_role: str(item, "owner_role"), verdict: str(item, "verdict"),
      origin: str(item, "origin"), reason: str(item, "reason"), content_sha256: str(item, "content_sha256"),
      content_byte_length: int(item, "content_byte_length"),
    })),
  };
}

export function parseInspection(value: unknown): Inspection {
  const doc = record(value, "inspection");
  const kind = str(doc, "kind");
  const statusShaped = kind === "status_read" || kind === "diagnostic_status_read";
  const hasFindings = !statusShaped && Array.isArray(doc.findings);
  return {
    ...parseFindingsPage(doc), kind, has_findings: hasFindings, run_id: str(doc, "run_id"), run_ref: str(doc, "run_ref"),
    session_id: str(doc, "session_id"), review_id: str(doc, "review_id"),
    run_state: str(doc, "run_state"), run_type: str(doc, "run_type"), scope: str(doc, "scope"),
    publication_state: str(doc, "publication_state"), publication_status: str(doc, "publication_status"),
    ci_decision: str(doc, "ci_decision"), content_verdict: str(doc, "content_verdict"),
    coverage_status: str(doc, "coverage_status"), structured_extraction_status: str(doc, "structured_extraction_status"),
    terminal_cause: str(doc, "terminal_cause"), terminal_phase: str(doc, "terminal_phase"),
    started_at: str(doc, "started_at"), updated_at: str(doc, "updated_at"), completed_at: str(doc, "completed_at"),
    publication_receipt: str(doc, "publication_receipt"), diagnostic_only: bool(doc, "diagnostic_only"),
    head_oid: str(doc, "head_oid"), head_state: str(doc, "head_state"), base_oid: str(doc, "base_oid"),
    parent_run_ref: str(doc, "parent_run_ref"), parent_run_id: str(doc, "parent_run_id"), context_refs: texts(doc, "context_refs"),
    selected_roles: texts(doc, "selected_roles"), role_path_total: int(doc, "role_path_total"),
    role_path_completed: int(doc, "role_path_completed"), role_path_failed: int(doc, "role_path_failed"),
    composite_attempts: rows(doc, "composite_attempts", parseAttempt),
    role_reports: rows(doc, "role_reports", report => ({role: str(report, "role"), byte_length: int(report, "byte_length"),
      sha256: str(report, "sha256")})),
    requirements: parseRequirements(doc.requirements),
  };
}

export function parseContent(value: unknown): Content {
  const doc = record(value, "content");
  const content = doc.content;
  if (typeof content !== "string") throw new ShapeError("content");
  const nextOffset = int(doc, "next_offset");
  if (nextOffset === 0) throw new ShapeError("next_offset");
  return {
    finding_id: str(doc, "finding_id"), role: str(doc, "role"), requirement_id: str(doc, "requirement_id"),
    media_type: str(doc, "media_type"), encoding: str(doc, "encoding"),
    offset: int(doc, "offset"), next_offset: nextOffset, total_bytes: int(doc, "total_bytes"), returned_bytes: int(doc, "returned_bytes"),
    content_sha256: str(doc, "content_sha256"), content, reasons: rows(doc, "reasons", parseReason),
  };
}

/** The Gul page token: absent or null, or a non-empty string. */
export function parseNext(value: unknown): string | null {
  if (value === undefined || value === null) return null;
  const cursor = object(value)?.next_cursor;
  if (cursor === null || cursor === undefined) return null;
  if (typeof cursor !== "string" || cursor === "") throw new ShapeError("page");
  return cursor;
}

export function parseObservedAt(value: unknown): string {
  if (!cockpitObservedAt(value)) throw new ShapeError("observed_at");
  return value;
}

// Labels. Values the tool reports that Gul does not know render as text.
export const terminalRunStates = ["completed", "degraded", "failed", "cancelled"] as const;
export type RunKind = "pending" | "running" | "completed" | "degraded" | "failed" | "cancelled" | "other";
export function runKind(state: string | null): RunKind {
  switch (state) {
    case "pending": case "running": case "completed": case "degraded": case "failed": case "cancelled": return state;
    default: return "other";
  }
}
export const runStateLabel = (state: string | null) => state === null ? null : copy.runStates[state] ?? null;
export const headStateLabel = (state: string | null) => state === null ? null : copy.headStates[state] ?? null;

/**
 * The head_oid label (GUL-COCKPIT R1-39, Mulgae EPIC-021): stage (and
 * workspace if ever populated) carries an admission HEAD as context rather
 * than a target identity; head/commit/diff identify the reviewed target HEAD.
 */
export const headLabel = (scope: string | null) =>
  scope === "stage" || scope === "workspace" ? copy.labels.admissionHead : copy.labels.headOid;

// Attribute values. Every attribute in reviews-* files is a literal, a copy
// member or one of these closed values; tool data never reaches an attribute.
export type AreaState =
  | "workspacesError" | "noWorkspace" | "unknownWorkspace" | "loading" | "unregistered" | "disabled" | "absent" | "remoteHidden"
  | "outOfScope" | "unavailable" | "denied" | "incompatible" | "busy" | "empty" | "targetMissing" | "targetIncompatible" | "live";
export type RunPanelState = "loading" | "live" | "busy" | "runMissing" | "unavailable" | "denied" | "refresh" | "resultGone";
export type SectionState = "live" | "stale" | "empty" | "unavailable";
const attributeValues = {
  area: ["workspacesError", "noWorkspace", "unknownWorkspace", "loading", "unregistered", "disabled", "absent", "remoteHidden",
    "outOfScope", "unavailable", "denied", "incompatible", "busy", "empty", "targetMissing", "targetIncompatible", "live"],
  run: ["loading", "live", "busy", "runMissing", "unavailable", "denied", "refresh", "resultGone"],
  section: ["live", "stale", "empty", "unavailable"],
  local: ["true", "false"],
  runKind: ["pending", "running", "completed", "degraded", "failed", "cancelled", "other"],
  connection: ["idle", "connecting", "live", "outage", "waiting", "busy", "incompatibleOpen", "incompatibleClosed"],
  notice: ["cadence", "listChanged", "noMore", "pageLimit", "pagesClosed", "pageUnavailable", "busy"],
  content: ["loading", "live", "refresh", "unavailable", "denied", "resultGone", "missing"],
  layout: ["wide", "narrow"],
} as const satisfies Record<string, readonly string[]>;
export type AttributeKind = keyof typeof attributeValues;
export type AttributeValue<K extends AttributeKind> = (typeof attributeValues)[K][number];

/** A closed attribute value: the literal from its table, never the argument. */
export function reviewsAttr<K extends AttributeKind>(kind: K, value: AttributeValue<K>): string {
  const table: readonly string[] = attributeValues[kind];
  const found = table.find(entry => entry === value);
  if (found === undefined) throw new Error("closed Reviews attribute " + kind);
  return found;
}

// A second layer over T2's server-side locator stripping (D51): a value or
// token naming a Mulgae private locator is hidden. Matching runs on an NFKC
// copy without format characters, so zero-width or full-width spellings match.
const mulgaeLocator = /\.mulgae[\\/]|mulgae:\/\//iu;
const normalized = (text: string) => text.normalize("NFKC").replace(/\p{Cf}/gu, "");
export const namesMulgaeLocator = (text: string) => mulgaeLocator.test(normalized(text));

/** A single-valued field or ref: a locator hides the whole value. */
export const hideValue = (text: string) => namesMulgaeLocator(text) ? copy.hidden : text;

// Quote characters are escaped so no source scanner reads them as strings.
const lead = /^[([{<\u0022\u0027\u0060]+/u, trail = /[)\]}>\u0022\u0027\u0060.,;:!?]+$/u;
/** Free text: each locator token is replaced, keeping its punctuation. */
export function hideTokens(text: string) {
  if (!namesMulgaeLocator(text)) return text;
  // Format characters stay inside a token: U+FEFF is also JS whitespace, and
  // the normalized copy the check runs on has none.
  return text.replace(/(?:\S|\p{Cf})+/gu, token => {
    if (!namesMulgaeLocator(token)) return token;
    const before = lead.exec(token)?.[0] ?? "", after = trail.exec(token.slice(before.length))?.[0] ?? "";
    return before + copy.hiddenToken + after;
  });
}

// Area composition (PLAN §1.6). Stop states read nothing.
export type Connection = "idle" | "connecting" | "live" | "outage" | "waiting" | "busy" | "incompatibleOpen" | "incompatibleClosed";
export type WorkspaceChoice = "error" | "pending" | "none" | "unknown" | "selected";
export type ReviewsHealth = ToolHealthState | "outOfScope";
export const reviewsStopStates: readonly ReviewsHealth[] = [...stopHealthStates, "outOfScope"];

/** The scoped health, or outOfScope when only the unscoped listing has the row. */
export function reviewsHealth(scoped: ToolHealthState, unscopedHasRow: boolean, unscopedError = false): ReviewsHealth {
  if (scoped === "remoteHidden" && unscopedError) return "unavailable";
  return scoped === "remoteHidden" && unscopedHasRow ? "outOfScope" : scoped;
}

export type WatchSummary = {
  connection: Connection; failure?: "denied" | "unavailable" | undefined; target?: "targetMissing" | "targetIncompatible" | undefined;
  /** An Invoke 409, class incompatible or shape violation. */
  incompatible: boolean; sawFrame: boolean; empty: boolean;
};

export function composeReviewsArea(workspace: WorkspaceChoice, health: ReviewsHealth, watch: WatchSummary): AreaState {
  switch (workspace) {
    case "error": return "workspacesError";
    case "none": return "noWorkspace";
    case "unknown": return "unknownWorkspace";
    case "pending": return "loading";
  }
  if (health === "loading") return "loading";
  if (reviewsStopStates.includes(health)) return health as AreaState;
  if (watch.incompatible || watch.connection === "incompatibleOpen" || watch.connection === "incompatibleClosed") return "incompatible";
  if (watch.connection === "outage" || watch.connection === "waiting") return "unavailable";
  if (watch.connection === "busy") return "busy";
  if ((transientHealthStates as readonly ReviewsHealth[]).includes(health) && !watch.sawFrame) return health === "busy" ? "busy" : "unavailable";
  if (watch.connection === "idle" && watch.failure) return watch.failure;
  if (watch.target) return watch.target;
  if (!watch.sawFrame) return "loading";
  return watch.empty ? "empty" : "live";
}
