import {InvokeQueueFull, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import {clientErrorMetadata, extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {object, text, type CockpitFocus, type CockpitRequest, type MulgaeInvoke} from "./platform/library-transport";

export type MulgaeOperation = "runs list" | "status" | "inspect" | "findings" | "read-finding" | "read-report";
type _AssertMulgaeUnion = [MulgaeOperation] extends [MulgaeInvoke["operation"]]
  ? ([MulgaeInvoke["operation"]] extends [MulgaeOperation] ? true : never)
  : never;
const _mulgaeUnionCheck: _AssertMulgaeUnion = true;
void _mulgaeUnionCheck;
import {
  parseContent, parseFindingsPage, parseInspection, parseNext, parseObservedAt, parseRunsPage, parseStatus, ShapeError,
  type Content, type FindingsPage, type Inspection, type RunPanelState, type RunsPage, type RunStatus,
} from "./reviews-model";

// Mulgae reads for the Reviews area (architecture §15.2.4). Each request is
// one literal read with exactly the MulgaeReads fields Gul sends; failures
// are classified by their declared class on Invoke and Watch alike.
export type ReviewFailure =
  | "targetMissing" | "targetIncompatible" | "refresh" | "fixRequest" | "denied" | "resultGone" | "operatorRepair"
  | "unavailable" | "incompatible" | "cadence" | "busy" | "invalid";
export type ReadOutcome<T> =
  | {ok: true; value: T; observedAt: string; next: string | null; localIngress: boolean}
  | {ok: false; failure: ReviewFailure; code: string; retryAfter?: number | undefined; errorMeta?: ObservedErrorMetadata | undefined};

/** A declared action class (frame error or Invoke body) to one failure. */
export function failureFromClass(action: string): ReviewFailure {
  switch (action) {
    case "target_missing": return "targetMissing";
    case "target_incompatible": return "targetIncompatible";
    case "refresh": return "refresh";
    case "fix_request": return "fixRequest";
    case "denied": return "denied";
    case "empty": return "resultGone";
    case "operator_repair": return "operatorRepair";
    case "incompatible": return "incompatible";
    default: return "unavailable";
  }
}

/** The run panel (status and inspection) state for one failure (PLAN §1.7). */
export function runPanelState(failure: ReviewFailure): RunPanelState | "incompatible" {
  switch (failure) {
    case "targetMissing": return "runMissing";
    case "refresh": return "refresh";
    case "denied": return "denied";
    case "resultGone": return "resultGone";
    case "incompatible": return "incompatible";
    case "busy": return "busy";
    default: return "unavailable";
  }
}

export function classifyInvoke(status: number, body: Record<string, unknown> | undefined): ReviewFailure {
  const code = text(body?.code), action = text(body?.class);
  if (status === 429) return code === "mulgae_cadence" ? "cadence" : action ? failureFromClass(action) : "busy";
  if (status === 409) return "incompatible";
  if (status === 401 || status === 403) return "denied";
  if (status === 400) return "invalid";
  if (status === 502 && action) return failureFromClass(action);
  return "unavailable";
}

const retryCap = 30;
function retryAfter(response: Response) {
  const seconds = Number(response.headers.get("Retry-After"));
  return Number.isSafeInteger(seconds) && seconds > 0 ? Math.min(seconds, retryCap) : undefined;
}

async function settle<T>(
  response: Promise<Response>,
  parse: (data: unknown) => T,
  signal: AbortSignal,
  opName: `mulgae.${MulgaeOperation}`,
): Promise<ReadOutcome<T>> {
  let reply: Response;
  try {
    reply = await response;
  } catch (error) {
    if (signal.aborted) throw error;
    return {
      ok: false,
      failure: error instanceof InvokeQueueFull ? "busy" : "unavailable",
      code: "",
      errorMeta: clientErrorMetadata(opName, error instanceof InvokeQueueFull ? "busy" : "unavailable"),
    };
  }
  const body = object(await reply.json().catch(() => null));
  signal.throwIfAborted();
  if (!reply.ok) {
    const failure = classifyInvoke(reply.status, body);
    return {
      ok: false,
      failure,
      code: text(body?.code),
      ...(failure === "cadence" ? {retryAfter: retryAfter(reply)} : {}),
      errorMeta: extractResponseErrorMetadata(reply, opName, body),
    };
  }
  try {
    const observedAt = parseObservedAt(body?.observed_at);
    return {ok: true, value: parse(body?.data), observedAt, next: parseNext(body?.page), localIngress: body?.local_ingress === true};
  } catch (error) {
    if (error instanceof ShapeError) {
      const base = extractResponseErrorMetadata(reply, opName, body);
      return {ok: false, failure: "incompatible", code: "", errorMeta: {...base, code: "incompatible"}};
    }
    throw error;
  }
}

export type ContentSelector = {kind: "finding"; finding: string} | {kind: "role"; role: string} | {kind: "requirement"; requirement: string};
export type Continuation = {offset: number; sha256: string};

/** The Invoke body of one Reviews read. Only these shapes are ever sent. */
export const reviewsRequests = {
  runs: (workspace: string, cursor?: string): MulgaeInvoke => cursor
    ? {tool: "mulgae", workspace, operation: "runs list", cli: {Limit: 20, Cursor: cursor}}
    : {tool: "mulgae", workspace, operation: "runs list", cli: {Limit: 20}},
  status: (workspace: string, run: string): MulgaeInvoke => ({tool: "mulgae", workspace, operation: "status", cli: {RunID: run}}),
  inspect: (workspace: string, run: string, receipt: string, cursor?: string): MulgaeInvoke =>
    ({tool: "mulgae", workspace, operation: "inspect",
      cli: cursor ? {RunID: run, Cursor: cursor, PublicationReceipt: receipt} : {RunID: run, PublicationReceipt: receipt}}),
  findings: (workspace: string, run: string, receipt: string, cursor: string): MulgaeInvoke =>
    ({tool: "mulgae", workspace, operation: "findings", cli: {RunID: run, Severity: "low", Cursor: cursor, PublicationReceipt: receipt}}),
  content(workspace: string, run: string, receipt: string, selector: ContentSelector, next?: Continuation): MulgaeInvoke {
    const part = next ? {Offset: next.offset, ContentSHA256: next.sha256} : {};
    switch (selector.kind) {
      case "finding":
        return {tool: "mulgae", workspace, operation: "read-finding", cli: {RunID: run, FindingID: selector.finding, PublicationReceipt: receipt, ...part}};
      case "role":
        return {tool: "mulgae", workspace, operation: "read-report", cli: {RunID: run, PublicationReceipt: receipt, Role: selector.role, ...part}};
      case "requirement":
        return {tool: "mulgae", workspace, operation: "read-report", cli: {RunID: run, PublicationReceipt: receipt, Requirement: selector.requirement, ...part}};
    }
  },
};

export function createReviewsClient(queue: CockpitInvokeQueue, request: CockpitRequest) {
  const read = <T>(cls: InvokeClass, input: MulgaeInvoke, parse: (data: unknown) => T, signal: AbortSignal) =>
    settle(queue.invoke(cls, input, signal), parse, signal, `mulgae.${input.operation}`);
  return {
    runs(workspace: string, signal: AbortSignal, cursor?: string): Promise<ReadOutcome<RunsPage>> {
      return read(cursor ? "backfill" : "list", reviewsRequests.runs(workspace, cursor), parseRunsPage, signal);
    },
    status(workspace: string, run: string, signal: AbortSignal): Promise<ReadOutcome<RunStatus>> {
      return read("inspect", reviewsRequests.status(workspace, run), parseStatus, signal);
    },
    inspect(workspace: string, run: string, receipt: string, signal: AbortSignal, cursor?: string): Promise<ReadOutcome<Inspection>> {
      return read(cursor ? "backfill" : "inspect", reviewsRequests.inspect(workspace, run, receipt, cursor), parseInspection, signal);
    },
    findings(workspace: string, run: string, receipt: string, cursor: string, signal: AbortSignal): Promise<ReadOutcome<FindingsPage>> {
      return read("backfill", reviewsRequests.findings(workspace, run, receipt, cursor), parseFindingsPage, signal);
    },
    content(workspace: string, run: string, receipt: string, selector: ContentSelector, signal: AbortSignal, next?: Continuation): Promise<ReadOutcome<Content>> {
      return read("inspect", reviewsRequests.content(workspace, run, receipt, selector, next), parseContent, signal);
    },
    watch(workspace: string, review: string | undefined, focus: CockpitFocus, signal: AbortSignal) {
      return request("Watch", review ? {tool: "mulgae", workspace, review, focus} : {tool: "mulgae", workspace, focus}, signal);
    },
    async focus(subscription: string, focus: CockpitFocus, signal: AbortSignal) {
      const response = await request("Focus", {subscription, focus}, signal);
      await response.body?.cancel().catch(() => {});
    },
  };
}

export type ReviewsClient = ReturnType<typeof createReviewsClient>;
