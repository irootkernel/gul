import {cockpitObservedAt, object} from "./platform/library-transport";
import {stopHealthStates, transientHealthStates, type ToolHealthState} from "./tool-health";

// Closed Resources DTOs: the full T1 field sets (architecture §15.2.3).
// Strings are strings or null, numbers are safe integers or null, and unknown
// keys are ignored. A violation makes the section incompatible.
export class ShapeError extends Error {
  constructor(what: string) { super("Haepari read shape: " + what); }
}

export type Resource = {
  resource_id: string; kind: string | null; availability: string | null; reason: string | null;
  capacity: number | null; occupancy: number | null; config_revision: number | null; availability_revision: number | null;
  lease_generation: number | null; advisory_grants: number | null; advisory_queued: number | null; idle_since: string | null;
};
export type JobReceipt = {
  job_id: string; job_revision: number | null; job_state: string | null; result_status: string | null; resource_id: string | null;
  slot: number | null; verdict: string | null; resource_availability: string | null; event_cursor: number | null;
  admission: {sequence: number | null; admitted_at: string | null} | null;
};
export type Job = {receipt: JobReceipt; queue_position: number | null; suite: string | null; context_refs: string[]};
export type LockRequest = {
  lock_id: string | null; holder: string | null; state: string | null; sequence: number | null; generation: number | null;
  slot: number | null; queued_at: string | null; queue_deadline: string | null; granted_at: string | null;
  liveness_deadline: string | null; max_hold_deadline: string | null; liveness_seconds: number | null;
  max_hold_seconds: number | null; ended_at: string | null; reason: string | null; forced: boolean | null; context_refs: string[];
};
export type JobEvent = {cursor: number; kind: string; verdict: string | null; cleanup_outcome: string | null; reason: string | null; from: string | null};
export type EventsPage = {events: JobEvent[]; more: boolean; next_cursor: number | null; current_cursor: number | null};

function record(value: unknown, what: string) {
  const doc = object(value);
  if (!doc) throw new ShapeError(what);
  return doc;
}
function str(doc: Record<string, unknown>, key: string): string | null {
  const value = doc[key];
  if (value === undefined || value === null) return null;
  if (typeof value !== "string") throw new ShapeError(key);
  return value;
}
function required(doc: Record<string, unknown>, key: string): string {
  const value = str(doc, key);
  if (!value) throw new ShapeError(key);
  return value;
}
function int(doc: Record<string, unknown>, key: string): number | null {
  const value = doc[key];
  if (value === undefined || value === null) return null;
  if (typeof value !== "number" || !Number.isSafeInteger(value)) throw new ShapeError(key);
  return value;
}
function bool(doc: Record<string, unknown>, key: string): boolean | null {
  const value = doc[key];
  if (value === undefined || value === null) return null;
  if (typeof value !== "boolean") throw new ShapeError(key);
  return value;
}
function refs(doc: Record<string, unknown>, key: string): string[] {
  const value = doc[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value) || !value.every(ref => typeof ref === "string")) throw new ShapeError(key);
  return value;
}
function list(data: Record<string, unknown>, key: string) {
  const value = data[key];
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) throw new ShapeError(key);
  return value;
}

export function parseResource(value: unknown): Resource {
  const doc = record(value, "resource");
  return {
    resource_id: required(doc, "resource_id"), kind: str(doc, "kind"), availability: str(doc, "availability"), reason: str(doc, "reason"),
    capacity: int(doc, "capacity"), occupancy: int(doc, "occupancy"), config_revision: int(doc, "config_revision"),
    availability_revision: int(doc, "availability_revision"), lease_generation: int(doc, "lease_generation"),
    advisory_grants: int(doc, "advisory_grants"), advisory_queued: int(doc, "advisory_queued"), idle_since: str(doc, "idle_since"),
  };
}

export function parseJob(value: unknown): Job {
  const doc = record(value, "job");
  const receipt = record(doc.receipt, "receipt");
  const admission = receipt.admission === undefined || receipt.admission === null ? null : record(receipt.admission, "admission");
  return {
    receipt: {
      job_id: required(receipt, "job_id"), job_revision: int(receipt, "job_revision"), job_state: str(receipt, "job_state"),
      result_status: str(receipt, "result_status"), resource_id: str(receipt, "resource_id"), slot: int(receipt, "slot"),
      verdict: str(receipt, "verdict"), resource_availability: str(receipt, "resource_availability"),
      event_cursor: int(receipt, "event_cursor"),
      admission: admission && {sequence: int(admission, "sequence"), admitted_at: str(admission, "admitted_at")},
    },
    queue_position: int(doc, "queue_position"), suite: str(doc, "suite"), context_refs: refs(doc, "context_refs"),
  };
}

export function parseLock(value: unknown): LockRequest {
  const doc = record(value, "lock request");
  return {
    lock_id: str(doc, "lock_id"), holder: str(doc, "holder"), state: str(doc, "state"), sequence: int(doc, "sequence"),
    generation: int(doc, "generation"), slot: int(doc, "slot"), queued_at: str(doc, "queued_at"),
    queue_deadline: str(doc, "queue_deadline"), granted_at: str(doc, "granted_at"), liveness_deadline: str(doc, "liveness_deadline"),
    max_hold_deadline: str(doc, "max_hold_deadline"), liveness_seconds: int(doc, "liveness_seconds"),
    max_hold_seconds: int(doc, "max_hold_seconds"), ended_at: str(doc, "ended_at"), reason: str(doc, "reason"),
    forced: bool(doc, "forced"), context_refs: refs(doc, "context_refs"),
  };
}

export function parseEvent(value: unknown): JobEvent {
  const doc = record(value, "event");
  const cursor = int(doc, "cursor");
  if (cursor === null || cursor < 0) throw new ShapeError("cursor");
  const payload = doc.payload === undefined || doc.payload === null ? {} : record(doc.payload, "payload");
  return {cursor, kind: str(doc, "kind") ?? "", verdict: str(payload, "verdict"), cleanup_outcome: str(payload, "cleanup_outcome"),
    reason: str(payload, "reason"), from: str(payload, "from")};
}

export function parseEventsPage(value: unknown): EventsPage {
  const doc = record(value, "events");
  const more = bool(doc, "more") === true;
  const next = int(doc, "next_cursor");
  const current = int(doc, "current_cursor");
  if (next !== null && next < 0 || current !== null && current < 0) throw new ShapeError("event cursor");
  return {events: list(doc, "events").map(parseEvent), more, next_cursor: next, current_cursor: current};
}

export const parseResources = (data: Record<string, unknown>) => list(data, "resources").map(parseResource);
export const parseJobs = (data: Record<string, unknown>) => list(data, "jobs").map(parseJob);
export const parseLocks = (data: Record<string, unknown>) => list(data, "requests").map(parseLock);
export const parseMore = (data: Record<string, unknown>) => bool(data, "more") === true;

/** The Gul page token: absent, or an object with a non-empty string next_cursor. */
export function parsePage(value: unknown): string | undefined {
  if (value === undefined || value === null) return undefined;
  const cursor = object(value)?.next_cursor;
  if (typeof cursor !== "string" || cursor === "") throw new ShapeError("page");
  return cursor;
}

export function parseObservedAt(value: unknown): string {
  if (!cockpitObservedAt(value)) throw new ShapeError("observed_at");
  return value;
}

/** Groups rows by key in first-appearance order, keeping returned order. */
export function groupBy<T>(rows: readonly T[], key: (row: T) => string): [string, T[]][] {
  const groups = new Map<string, T[]>();
  for (const row of rows) {
    const name = key(row);
    const group = groups.get(name);
    if (group) group.push(row);
    else groups.set(name, [row]);
  }
  return [...groups];
}

export const lockPhase = (lock: LockRequest) => lock.state === "granted" ? "held" : lock.state === "queued" ? "waiting" : "ended";
export const jobPhase = (job: Job) => job.receipt.job_state === "running" ? "running" : job.receipt.job_state === "queued" ? "queued" : "other";

// Job events: merged by cursor, the newest 2000 kept, with gap rows where a
// backfill stopped while more events remained.
export const eventLimit = 2000;
export type EventGap = {after: number; before: number | null};
export type EventLog = {events: ReadonlyMap<number, JobEvent>; gaps: readonly EventGap[]; omitted: number};
export const emptyEventLog: EventLog = {events: new Map(), gaps: [], omitted: 0};

export function mergeEvents(log: EventLog, events: readonly JobEvent[]): EventLog {
  if (events.length === 0) return log;
  const merged = new Map(log.events);
  for (const event of events) merged.set(event.cursor, event);
  const sorted = [...merged.keys()].sort((a, b) => a - b);
  const drop = Math.max(0, sorted.length - eventLimit);
  for (const cursor of sorted.slice(0, drop)) merged.delete(cursor);
  const floor = sorted[drop] ?? 0;
  return {events: merged, gaps: log.gaps.filter(gap => gap.after >= floor), omitted: log.omitted + drop};
}

export const addGap = (log: EventLog, gap: EventGap): EventLog => ({...log, gaps: [...log.gaps, gap]});

export type EventRow = {kind: "event"; event: JobEvent} | {kind: "gap"; gap: EventGap};
export function eventRows(log: EventLog): EventRow[] {
  const out: EventRow[] = [...log.events.values()].map(event => ({kind: "event" as const, event}));
  for (const gap of log.gaps) out.push({kind: "gap", gap});
  const position = (row: EventRow) => row.kind === "event" ? row.event.cursor : row.gap.after + 0.5;
  return out.sort((a, b) => position(a) - position(b));
}

// Area composition (PLAN §1.6.2). Stop states read nothing.
export type Connection = "idle" | "connecting" | "live" | "outage" | "waiting" | "incompatibleOpen" | "incompatibleClosed" | "busy";
export type AreaState = "loading" | "disabled" | "unregistered" | "absent" | "remoteHidden" | "unavailable" | "denied" | "incompatible" | "busy" | "ready";

export function composeArea(health: ToolHealthState, watch: {connection: Connection; failure?: "denied" | "unavailable" | undefined; sawFrame: boolean}): AreaState {
  if (stopHealthStates.includes(health)) return health as AreaState;
  if (watch.connection === "incompatibleOpen" || watch.connection === "incompatibleClosed") return "incompatible";
  if (watch.connection === "outage" || watch.connection === "waiting") return "unavailable";
  if (watch.connection === "busy") return "busy";
  if (transientHealthStates.includes(health) && !watch.sawFrame) return health === "busy" ? "busy" : "unavailable";
  if (watch.connection === "idle" && watch.failure) return watch.failure;
  if (health === "loading") return "loading";
  return "ready";
}
