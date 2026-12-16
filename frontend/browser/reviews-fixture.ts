// Projected Mulgae documents for the Reviews Bun tests. They follow T2's
// projection of test/acceptance/reviews fixture scenarios: what Gul sends a
// browser, not what Mulgae prints.
import type {CockpitInputs} from "../src/platform/library-transport";

export {fakeTimers, recordingQueue} from "./resources-fixture";

export const observed_at = "2026-12-10T00:00:05Z";
export const RunA = "r_0190f000-0000-7000-8000-00000000000a";
export const RunB = "r_0190f000-0000-7000-8000-00000000000b";
export const RunC = "r_0190f000-0000-7000-8000-00000000000c";
export const digest = (char: string) => "sha256:" + char.repeat(64);
export const ReceiptA = digest("a"), ReceiptB = digest("b"), ContentF001 = digest("f");
export const HeadOID = "1".repeat(40);
export const repo = "aq:git:repo:" + "9".repeat(64);
export const LocalOnlyCanary = "login canary";
export const RunsCursor = "eyJvZmZzZXQiOjMsInNjaGVtYV92ZXJzaW9uIjoxLCJzY29wZSI6eyJsaW1pdCI6MjAsInF1ZXJ5X2tpbmQiOiJydW5zIn19." +
  "6fd4e9f369df0b19560b25e2cf7d78cce1645a5a8599be39ab24425374d2b1b8";
export const ContentText = "Check /Users/canary/src/x.go and .mulgae/runs/a then mulgae://x or (mulgae://runs/x) and <Mulgae://y> " +
  "with aq:haepari:grant:canary before release. Header token: Bearer canary-bearer-secret was logged.";

const runRef = (run: string) => "aq:mulgae:run:" + run;

export const rowA = {run_id: RunA, session_id: "s_0190f000-0000-7000-8000-0000000000a1", kind: "diagnostic_status_read", run_state: "running",
  run_type: "review", scope: "workspace", head_oid: null, head_state: "not_applicable", last_seq: 7, diagnostic_only: true, run_ref: runRef(RunA)};
export const rowB = {run_id: RunB, session_id: "s_0190f000-0000-7000-8000-0000000000b1", kind: "status_read", run_state: "completed",
  run_type: "composite", publication_status: "committed", diagnostic_only: false, head_oid: HeadOID, head_state: "resolved", scope: "stage",
  parent_run_ref: runRef(RunA), parent_run_id: RunA, context_refs: [repo, runRef(RunA), "aq:sorage:handoff:h01"], run_ref: runRef(RunB),
  ci_decision: "pass", content_verdict: "pass"};
export const rowC = {run_id: RunC, session_id: "s_0190f000-0000-7000-8000-0000000000c1", kind: "diagnostic_status_read", run_state: "pending",
  diagnostic_only: true, scope: "workspace", head_oid: null, head_state: "not_applicable", run_ref: runRef(RunC)};
export const runsPage = (runs: unknown[] = [rowA, rowB, rowC], omitted = 2, reasons: unknown[] = []) =>
  ({project_ref: repo, project_binding: digest("c"), omitted_count: omitted, runs, reasons});

/** Status of run (a), as local (with a message) or remote (without) ingress sees it. */
export function statusA(state: "running" | "completed", local = true) {
  const reasons = [{code: "provider_login", category: "readiness", retryable: false, ...(local ? {message: LocalOnlyCanary} : {})},
    {code: "provider_path", category: "readiness", retryable: false}];
  return {run_id: RunA, session_id: rowA.session_id, kind: state === "completed" ? "status_read" : "diagnostic_status_read",
    run_state: state, run_type: "review", scope: "workspace", head_oid: null, head_state: "not_applicable", selected_roles: ["logic", "security"],
    role_path_total: 2, role_path_completed: state === "completed" ? 2 : 1, last_seq: 7,
    ...(state === "completed" ? {} : {diagnostic_only: true}), run_ref: runRef(RunA), reasons,
    ...(state === "completed" ? {publication_status: "committed", completed_at: "2026-12-10T00:10:00Z", publication_receipt: ReceiptA} : {})};
}

export const statusB = {...rowB, kind: "status_read", selected_roles: ["logic", "security"], role_path_total: 2, role_path_completed: 2,
  completed_at: "2026-12-10T00:10:00Z", publication_receipt: ReceiptB, reasons: [],
  composite_attempts: [{review_id: "review-b1", attempt_id: "1", availability: "available", role: "security",
    session_id: "s_0190f000-0000-7000-8000-0000000000b1", run_id: RunB, publication_receipt: ReceiptB, reused: false}]};

export const findingRows = [
  {id: "F001", severity: "high", role: "security", title: "<img src=x onerror=alert(1)>", lifecycle: "open", confidence: "high"},
  {id: "F002", severity: "medium", role: "logic", lifecycle: "open"},
  {id: "F003", severity: "low", role: "logic", title: "(MULGAE://runs/x)", lifecycle: "open"},
];

export const inspectionB = {
  kind: "review_inspected", findings: findingRows, returned_count: 3, finding_count: 4, minimum_severity: "low", reasons: [],
  run_id: RunB, session_id: rowB.session_id, review_id: "review-b", run_state: "completed", run_type: "composite", scope: "stage",
  publication_state: "committed", ci_decision: "pass", content_verdict: "pass", coverage_status: "complete", diagnostic_only: false,
  head_oid: HeadOID, head_state: "resolved", parent_run_ref: runRef(RunA), parent_run_id: RunA, context_refs: rowB.context_refs,
  publication_receipt: ReceiptB, composite_attempts: statusB.composite_attempts,
  role_reports: [{role: "security", byte_length: 128, sha256: ContentF001}],
  requirements: {availability: "available", evaluated_count: 1, selected_count: 1, next_cursor: null,
    items: [{requirement_id: "REQ-1", owner_role: "security", verdict: "met", origin: "objective", reason: "covered",
      content_sha256: ContentF001, content_byte_length: 64}]},
};

export const findingsPage2 = {findings: [{id: "F004", severity: "low", role: "testing", title: "Second page", lifecycle: "open"}],
  returned_count: 1, finding_count: 4, minimum_severity: "low", reasons: []};

export function contentDoc(text: string, offset: number, next: number | null, extra: Record<string, unknown> = {}) {
  return {run_id: RunB, publication_receipt: ReceiptB, media_type: "application/json", encoding: "utf8", offset,
    total_bytes: Math.max(ContentText.length, offset + text.length), returned_bytes: text.length, next_offset: next,
    content_sha256: ContentF001, content: text, reasons: [], ...extra};
}

/** A 200 Invoke Result as the router writes it for Mulgae. */
export function result(data: unknown, {next, local = true}: {next?: string | null; local?: boolean} = {}) {
  return Response.json({data, ...(next !== undefined ? {page: {next_cursor: next}} : {}), observed_at, local_ingress: local});
}

export const failure = (status: number, code: string, action?: string) =>
  Response.json({code, ...(action ? {class: action} : {}), retryable: false}, {status});

export type ViewRequests = {workspace_placeholder: string; requests: {name: string; body: CockpitInputs["Invoke"]}[]};
