import {InvokeQueueFull, type CockpitInvokeQueue} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {object, text, type CockpitFocus, type CockpitRequest, type HaepariArguments, type HaepariInvoke} from "./platform/library-transport";

export type HaepariOperation = "resources.list" | "jobs.list" | "locks.list" | "inspect" | "events";
type _AssertHaepariUnion = [HaepariOperation] extends [HaepariInvoke["operation"]]
  ? ([HaepariInvoke["operation"]] extends [HaepariOperation] ? true : never)
  : never;
const _haepariUnionCheck: _AssertHaepariUnion = true;
void _haepariUnionCheck;
import {
  parseEventsPage, parseJob, parseJobs, parseLocks, parseMore, parseObservedAt, parsePage, parseResources, ShapeError,
  type EventsPage, type Job, type LockRequest, type Resource,
} from "./resources-model";

// Haepari observer reads for the Resources area (architecture §15.2.3). Each
// request names one admitted read; failures are classified by their class,
// with the HTTP status as the fallback.
export type ReadFailure = "unavailable" | "denied" | "incompatible" | "busy" | "cursorUnavailable" | "cursorInvalid" | "resultGone" | "targetMissing";
export type ReadOutcome<T> =
  | {ok: true; value: T; observedAt: string; next?: string}
  | {ok: false; failure: ReadFailure; errorMeta?: ObservedErrorMetadata | undefined};
export type ListPage<T> = {rows: T[]; more: boolean; now?: string | null};

const jobID = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;
export const validJobID = (id: string) => jobID.test(id);

export function classifyFailure(status: number, body: Record<string, unknown> | undefined): ReadFailure {
  const code = text(body?.code), action = text(body?.class);
  if (code === "cursor_unavailable") return "cursorUnavailable";
  if (action === "refresh" && code === "cursor_invalid") return "cursorInvalid";
  switch (action) {
    case "unavailable": return "unavailable";
    case "incompatible": case "target_incompatible": return "incompatible";
    case "empty": return "resultGone";
    case "target_missing": return "targetMissing";
    case "denied": return "denied";
    case "busy": return "busy";
    case "fix_request": return "incompatible";
  }
  if (code === "busy" || code === "resource_exhausted") return "busy";
  if (status === 409) return "incompatible";
  if (status === 401 || status === 403) return "denied";
  if (status === 400) return "incompatible";
  return "unavailable";
}

async function settle<T>(
  response: Promise<Response>,
  parse: (data: Record<string, unknown>) => T,
  signal: AbortSignal,
  operation: `haepari.${HaepariOperation}`,
): Promise<ReadOutcome<T>> {
  let reply: Response;
  try {
    reply = await response;
  } catch (error) {
    if (signal.aborted) throw error;
    return {
      ok: false,
      failure: error instanceof InvokeQueueFull ? "busy" : "unavailable",
      errorMeta: {operation, code: error instanceof InvokeQueueFull ? "busy" : "unavailable", source: "client"},
    };
  }
  const body = object(await reply.json().catch(() => null));
  signal.throwIfAborted();
  if (!reply.ok) {
    return {ok: false, failure: classifyFailure(reply.status, body), errorMeta: extractResponseErrorMetadata(reply, operation, body)};
  }
  try {
    const observedAt = parseObservedAt(body?.observed_at);
    if (body?.state === "empty") return {ok: true, value: parse({}), observedAt};
    const data = object(body?.data);
    if (!data) throw new ShapeError("data");
    const next = parsePage(body?.page);
    return {ok: true, value: parse(data), observedAt, ...(next ? {next} : {})};
  } catch (error) {
    if (error instanceof ShapeError) {
      const base = extractResponseErrorMetadata(reply, operation, body);
      return {ok: false, failure: "incompatible", errorMeta: {...base, code: "incompatible"}};
    }
    throw error;
  }
}

const listQuery = (cursor?: string, extra: Record<string, string> = {}) => ({limit: "100", ...extra, ...(cursor ? {cursor} : {})});

export function createResourcesClient(queue: CockpitInvokeQueue, request: CockpitRequest) {
  const invoke = (cls: "list" | "backfill" | "inspect", operation: HaepariOperation, args: HaepariArguments, signal: AbortSignal) =>
    queue.invoke(cls, {tool: "haepari", operation, arguments: args}, signal);
  return {
    resources(signal: AbortSignal, cursor?: string): Promise<ReadOutcome<ListPage<Resource>>> {
      return settle(invoke(cursor ? "backfill" : "list", "resources.list", {query: listQuery(cursor)}, signal),
        data => ({rows: parseResources(data), more: parseMore(data)}), signal, "haepari.resources.list");
    },
    jobs(all: boolean, signal: AbortSignal, cursor?: string): Promise<ReadOutcome<ListPage<Job>>> {
      return settle(invoke(cursor ? "backfill" : "list", "jobs.list", {query: listQuery(cursor, all ? {} : {active: "1"})}, signal),
        data => ({rows: parseJobs(data), more: parseMore(data)}), signal, "haepari.jobs.list");
    },
    locks(signal: AbortSignal, cursor?: string): Promise<ReadOutcome<ListPage<LockRequest>>> {
      return settle(invoke(cursor ? "backfill" : "list", "locks.list", {query: listQuery(cursor, {active: "1"})}, signal),
        data => {
          const now = data.now;
          if (now !== undefined && now !== null && typeof now !== "string") throw new ShapeError("now");
          return {rows: parseLocks(data), more: parseMore(data), now: now ?? null};
        }, signal, "haepari.locks.list");
    },
    inspect(job: string, signal: AbortSignal): Promise<ReadOutcome<Job>> {
      return settle(invoke("inspect", "inspect", {params: {id: job}}, signal), parseJob, signal, "haepari.inspect");
    },
    events(job: string, after: number, signal: AbortSignal): Promise<ReadOutcome<EventsPage>> {
      return settle(invoke("backfill", "events", {params: {id: job}, query: {after: String(after), limit: "1000"}}, signal), parseEventsPage, signal, "haepari.events");
    },
    watch(job: string | undefined, focus: CockpitFocus, signal: AbortSignal) {
      return request("Watch", job ? {tool: "haepari", job, focus} : {tool: "haepari", focus}, signal);
    },
    async focus(subscription: string, focus: CockpitFocus, signal: AbortSignal) {
      const response = await request("Focus", {subscription, focus}, signal);
      await response.body?.cancel().catch(() => {});
    },
  };
}

export type ResourcesClient = ReturnType<typeof createResourcesClient>;
