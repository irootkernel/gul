import {defaultQueueTimers, type CockpitInvokeQueue, type QueueTimers} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {object, readCockpitLines, text, type CockpitFocus} from "./platform/library-transport";
import {validJobID, type ListPage, type ReadOutcome, type ResourcesClient} from "./resources-client";
import {
  addGap, emptyEventLog, mergeEvents, parseEventsPage, ShapeError,
  type Connection, type EventLog, type EventsPage, type Job, type LockRequest, type Resource,
} from "./resources-model";
import {stopHealthStates, type ToolHealthState} from "./tool-health";

// The Resources Watch (architecture §15.2.3; PLAN §1.5–§1.10). Frames only
// trigger re-reads: the browser never polls and never calls changes.wait.
export const bindingLost = "binding_lost";
export const waitingDelays = [1000, 2000, 5000, 15000] as const;
export const busyDelays = [5000, 15000] as const;
export const batchSpacing = 2000;
export const pageLimit = 5;
export const backfillPages = 4;

export type ResourcesFrame =
  | {type: "ready"; subscription: string}
  | {type: "resync"}
  | {type: "incompatible"}
  | {type: "changes"; state: string; code: string; action: string}
  | {type: "job"; kind: "snapshot" | "page"; jobId: string; page: EventsPage}
  | {type: "job"; kind: "replacement"; jobId: string; page: EventsPage; cursor: number | null}
  | {type: "job"; kind: "end"; jobId: string}
  | {type: "job"; kind: "state"; state: string}
  | {type: "job"; kind: "invalid"};

function jobFrame(value: Record<string, unknown>): ResourcesFrame | undefined {
  const data = object(value.data);
  if (!data) return value.type === "snapshot" && text(value.state) ? {type: "job", kind: "state", state: text(value.state)} : undefined;
  try {
    switch (data.type) {
      case undefined:
        return {type: "job", kind: "snapshot", jobId: text(object(data.snapshot)?.job_id), page: parseEventsPage(data)};
      case "resync": {
        const cursor = data.cursor;
        if (cursor !== undefined && cursor !== null && (typeof cursor !== "number" || !Number.isSafeInteger(cursor) || cursor < 0)) {
          throw new ShapeError("cursor");
        }
        return {type: "job", kind: "replacement", jobId: text(data.job_id), page: parseEventsPage(data.events), cursor: cursor ?? null};
      }
      case "page":
        return {type: "job", kind: "page", jobId: text(data.job_id), page: parseEventsPage(data.events)};
      case "end":
        return {type: "job", kind: "end", jobId: text(data.job_id)};
    }
  } catch (error) {
    if (error instanceof ShapeError) return {type: "job", kind: "invalid"};
    throw error;
  }
  return undefined;
}

export async function* readResourcesFrames(body: ReadableStream<Uint8Array>, signal: AbortSignal): AsyncGenerator<ResourcesFrame> {
  for await (const line of readCockpitLines(body, signal)) {
    const value = object(JSON.parse(line));
    if (!value) continue;
    if (value.type === "ready" && /^[A-Za-z0-9_.-]{1,128}$/.test(text(value.subscription))) {
      yield {type: "ready", subscription: text(value.subscription)};
      continue;
    }
    if (value.tool !== "haepari") continue;
    if (value.type === "resync" || value.type === "incompatible" && value.source !== "haepari.job-events") {
      yield {type: value.type};
      continue;
    }
    if (value.source === "haepari.changes" && value.type === "snapshot") {
      const error = object(value.error);
      yield {type: "changes", state: text(value.state), code: text(error?.code), action: text(error?.class)};
      continue;
    }
    if (value.source === "haepari.job-events") {
      const frame = jobFrame(value);
      if (frame) yield frame;
    }
  }
}

export type SectionStatus = "loading" | "ready" | "empty" | "unavailable" | "denied" | "incompatible" | "busy";
export type Section<T> = {
  status: SectionStatus; rows: T[]; observedAt?: string | undefined; stale: boolean; next?: string | undefined; pages: number; limit: boolean;
  error?: ObservedErrorMetadata | undefined;
};
export type SectionName = "resources" | "jobs" | "locks";
export type Notice = "cursorReset" | "cursorUnavailable" | "pagesClosed" | "pageLimit";
export type JobStatus = "loading" | "ready" | "resultGone" | "targetMissing" | "incompatible";
export type JobPanel = {
  id: string; status: JobStatus; detail?: Job | undefined; observedAt?: string | undefined; stale: boolean; log: EventLog;
  ended: boolean; queued: boolean; resynced: boolean; error?: ObservedErrorMetadata | undefined;
};
export type BatchKind = "invalidation" | "resync" | "manual";
export type ResourcesState = {
  connection: Connection;
  failure?: "denied" | "unavailable" | undefined;
  error?: ObservedErrorMetadata | undefined;
  sawFrame: boolean;
  resyncing: boolean;
  resyncedAt?: string | undefined;
  sections: {resources: Section<Resource>; jobs: Section<Job>; locks: Section<LockRequest> & {now?: string | null | undefined}};
  all: boolean;
  notice?: Notice | undefined;
  job?: JobPanel | undefined;
  jobUnavailable: boolean;
  /** Completed invalidation-driven batches; the holder join re-checks on each. */
  invalidations: number;
};

const emptySection = <T>(): Section<T> => ({status: "loading", rows: [], stale: false, pages: 0, limit: false});
export const initialResources: ResourcesState = {
  connection: "idle", sawFrame: false, resyncing: false, all: false, jobUnavailable: false, invalidations: 0,
  sections: {resources: emptySection(), jobs: emptySection(), locks: emptySection()},
};

export type ResourcesWatchDeps = {
  client: ResourcesClient;
  queue: CockpitInvokeQueue;
  timers?: QueueTimers;
  focus(): CockpitFocus;
  /** One bounded health check; the caller rate-limits it. */
  checkHealth(): void;
  update(state: ResourcesState): void;
};

const failedSection = <T>(section: Section<T>, failure: ReturnType<typeof sectionFailure>, error?: ObservedErrorMetadata): Section<T> =>
  failure === "denied" || failure === "incompatible" ? {...emptySection<T>(), status: failure, error}
    : {...section, status: failure, stale: true, error};

function sectionFailure(outcome: Extract<ReadOutcome<unknown>, {ok: false}>): "unavailable" | "denied" | "incompatible" | "busy" {
  switch (outcome.failure) {
    case "denied": case "incompatible": case "busy": return outcome.failure;
    default: return "unavailable";
  }
}

export class ResourcesWatch {
  private state = initialResources;
  private readonly timers: QueueTimers;
  private stream: AbortController | undefined;
  private release: (() => void) | undefined;
  private subscription = "";
  private sentFocus: CockpitFocus | undefined;
  private reopen: (() => void) | undefined;
  private attempts = 0;
  private sawCurrent = false;
  private resyncPending = false;
  private health: ToolHealthState = "loading";
  private healthGeneration: number | undefined;
  private saturatedSections = new Set<SectionName>();
  private healthChecked = false;
  private disposed = false;
  private batchRunning = false;
  private batchPending: BatchKind | undefined;
  private lastBatch = Number.NEGATIVE_INFINITY;
  private trailing: (() => void) | undefined;
  private reads = new AbortController();
  private generation = 0;
  private jobReads: AbortController | undefined;
  private backfill: AbortController | undefined;

  constructor(private readonly deps: ResourcesWatchDeps) {
    this.timers = deps.timers ?? defaultQueueTimers;
  }

  get snapshot() { return this.state; }

  /** Health from Settings; a new generation is a newly fetched result. */
  setHealth(health: ToolHealthState, generation: number) {
    const fresh = generation !== this.healthGeneration;
    this.healthGeneration = generation;
    this.health = health;
    if (stopHealthStates.includes(health)) {
      this.stopAll();
      return;
    }
    if (health === "loading" || !fresh) return;
    if (this.state.connection === "idle" || this.state.connection === "incompatibleClosed") this.open();
  }

  focusChanged() { this.sendFocus(); }

  visibility(visible: boolean) {
    if (this.disposed) return;
    if (!visible) {
      this.sendFocus("hidden");
      return;
    }
    switch (this.state.connection) {
      case "live": case "connecting": case "busy":
        this.sendFocus();
        return;
      case "outage": case "incompatibleOpen":
        // A rebuild would re-read locks.list and report a false current.
        this.open();
        return;
      case "waiting":
        this.open();
        this.deps.checkHealth();
        return;
      default:
        this.deps.checkHealth();
    }
  }

  /** Explicit "다시 읽기": a batch while live, otherwise a fresh open. */
  refresh() {
    if (this.disposed || !this.usable()) return;
    if (this.state.connection === "live") this.requestBatch("manual");
    else if (this.state.connection !== "connecting") this.open();
  }

  toggleAll() {
    this.publish({all: !this.state.all});
    void this.readJobs();
  }

  select(job: string | undefined) {
    if (this.disposed || job !== undefined && (!validJobID(job) || job === this.state.job?.id)) return;
    this.generation++;
    this.jobReads?.abort();
    this.backfill?.abort();
    this.publish({jobUnavailable: false, job: job === undefined ? undefined
      : {id: job, status: "loading", stale: false, log: emptyEventLog, ended: false, queued: false, resynced: false}});
    if (job !== undefined) void this.inspect(job, this.generation);
    if (this.usable()) this.open();
  }

  async more(name: SectionName) {
    const section = this.state.sections[name];
    if (!section.next || section.pages >= pageLimit || this.disposed) return;
    const signal = this.reads.signal;
    const outcome = await this.list(name, signal, section.next).catch(() => undefined);
    if (!outcome || signal.aborted) return;
    const current = this.state.sections[name];
    if (current.next !== section.next) return;
    if (outcome.ok) {
      const pages = current.pages + 1;
      const more = outcome.value.more;
      const saturated = more && !outcome.next;
      if (saturated) this.saturatedSections.add(name);
      else this.saturatedSections.delete(name);
      const limit = !saturated && pages >= pageLimit && outcome.next !== undefined;
      const notice = saturated ? "cursorUnavailable" : limit ? "pageLimit"
        : this.state.notice === "cursorUnavailable" && this.saturatedSections.size === 0 ? null : undefined;
      this.setSection(name, {...current, rows: [...current.rows, ...outcome.value.rows] as never, pages, limit,
        ...(limit || !outcome.next ? {next: undefined} : {next: outcome.next})}, notice);
    } else if (outcome.failure === "cursorUnavailable") {
      this.saturatedSections.add(name);
      this.publish({notice: "cursorUnavailable"});
    } else if (outcome.failure === "cursorInvalid") {
      this.publish({notice: "cursorReset"});
      const page = await this.list(name, signal).catch(() => undefined);
      if (page && !signal.aborted) this.applyList(name, page);
    } else {
      this.setSection(name, failedSection(current as Section<unknown>, sectionFailure(outcome), outcome.errorMeta));
    }
  }

  dispose() {
    this.disposed = true;
    this.stopAll();
  }

  private usable() {
    return this.health !== "loading" && !stopHealthStates.includes(this.health);
  }

  private publish(change: Partial<ResourcesState>) {
    if (this.disposed) return;
    this.state = {...this.state, ...change};
    this.deps.update(this.state);
  }

  private setSection<T>(name: SectionName, section: Section<T>, notice?: Notice | null) {
    this.publish({sections: {...this.state.sections, [name]: section},
      ...(notice === null ? {notice: undefined} : notice ? {notice} : {})});
  }

  private stale() {
    const {resources, jobs, locks} = this.state.sections;
    const mark = <T>(section: Section<T>) => section.rows.length ? {...section, stale: true} : section;
    return {resources: mark(resources), jobs: mark(jobs), locks: mark(locks)};
  }

  private cleared(): ResourcesState["sections"] {
    return {resources: {...emptySection(), status: "incompatible"}, jobs: {...emptySection(), status: "incompatible"},
      locks: {...emptySection(), status: "incompatible"}};
  }

  private stopAll() {
    this.reopen?.();
    this.reopen = undefined;
    this.trailing?.();
    this.trailing = undefined;
    this.reads.abort();
    this.reads = new AbortController();
    this.batchRunning = false;
    this.batchPending = undefined;
    this.jobReads?.abort();
    this.backfill?.abort();
    this.closeStream();
    this.publish({connection: "idle", failure: undefined, error: undefined, resyncing: false});
  }

  private closeStream() {
    this.stream?.abort();
    this.stream = undefined;
    this.release?.();
    this.release = undefined;
    this.subscription = "";
    this.sentFocus = undefined;
    this.sawCurrent = false;
    this.resyncPending = false;
  }

  private open() {
    if (this.disposed) return;
    this.closeStream();
    this.reopen?.();
    this.reopen = undefined;
    const stream = new AbortController();
    this.stream = stream;
    this.release = this.deps.queue.watchOpened();
    this.publish({connection: "connecting", failure: undefined, error: undefined, resyncing: false});
    // The Watch body carries the focus, so Focus is sent only on a change.
    this.sentFocus = this.deps.focus();
    void this.follow(stream.signal, this.state.job?.id, this.generation, this.sentFocus);
  }

  private sendFocus(value: CockpitFocus = this.deps.focus()) {
    const stream = this.stream;
    if (!this.subscription || !stream || value === this.sentFocus) return;
    this.sentFocus = value;
    void this.deps.client.focus(this.subscription, value, stream.signal).catch(() => {});
  }

  private healthOnce() {
    if (this.healthChecked) return;
    this.healthChecked = true;
    this.deps.checkHealth();
  }

  private schedule(delays: readonly number[]) {
    const delay = delays[Math.min(this.attempts, delays.length - 1)]!;
    this.attempts++;
    this.reopen = this.timers.schedule(() => {
      this.reopen = undefined;
      this.open();
    }, delay);
  }

  private lost(connection: "waiting" | "busy", error?: ObservedErrorMetadata) {
    this.closeStream();
    this.publish({connection, resyncing: false, error, sections: this.stale()});
    if (connection === "waiting") this.healthOnce();
    this.schedule(connection === "busy" ? busyDelays : waitingDelays);
  }

  private incompatible(open: boolean, error?: ObservedErrorMetadata) {
    if (!open) this.closeStream();
    this.resyncPending = false;
    this.publish({connection: open ? "incompatibleOpen" : "incompatibleClosed", resyncing: false, error, sawFrame: true,
      sections: this.cleared()});
    this.healthOnce();
  }

  private async follow(signal: AbortSignal, job: string | undefined, generation: number, focus: CockpitFocus) {
    let response: Response;
    try {
      response = await this.deps.client.watch(job, focus, signal);
    } catch {
      if (!signal.aborted) this.lost("waiting");
      return;
    }
    if (signal.aborted) {
      void response.body?.cancel().catch(() => {});
      return;
    }
    if (!response.ok || !response.body || response.headers.get("Content-Type")?.split(";")[0] !== "application/x-ndjson") {
      const body = response.ok ? undefined : await response.json().catch(() => null);
      if (response.ok) void response.body?.cancel().catch(() => {});
      if (signal.aborted) return;
      this.refused(response, body, job);
      return;
    }
    try {
      for await (const frame of readResourcesFrames(response.body, signal)) {
        if (signal.aborted) return;
        this.frame(frame, generation);
        if (signal.aborted) return;
      }
    } catch {
      // Transport errors end the stream like a close.
    }
    if (!signal.aborted && this.stream?.signal === signal) this.lost("waiting");
  }

  private refused(response: Response, body: unknown, job: string | undefined) {
    const error = extractResponseErrorMetadata(response, "haepari.watch", body);
    switch (response.status) {
      case 409:
        this.incompatible(false, error);
        return;
      case 429:
        this.lost("busy", error);
        return;
      case 400:
        if (job !== undefined) {
          // The server refused the job selector: drop it and reopen.
          this.generation++;
          this.jobReads?.abort();
          this.backfill?.abort();
          this.publish({job: undefined, jobUnavailable: true});
          this.open();
          return;
        }
        this.stopWith("unavailable", error);
        return;
      case 401:
        this.stopWith("unavailable", error);
        return;
      case 403:
        this.stopWith("denied", error);
        return;
      default:
        this.lost("waiting", error);
    }
  }

  private stopWith(failure: "denied" | "unavailable", error?: ObservedErrorMetadata) {
    this.closeStream();
    this.publish({connection: "idle", failure, error, resyncing: false});
  }

  private frame(frame: ResourcesFrame, generation: number) {
    switch (frame.type) {
      case "ready":
        this.subscription = frame.subscription;
        this.sendFocus();
        return;
      case "resync":
        if (!this.sawCurrent) return; // The subscription baseline.
        this.resyncPending = true;
        this.publish({resyncing: true});
        return;
      case "incompatible":
        this.incompatible(true);
        return;
      case "changes":
        this.changes(frame);
        return;
      case "job":
        if (generation === this.generation) this.jobFrame(frame, generation);
    }
  }

  private changes(frame: Extract<ResourcesFrame, {type: "changes"}>) {
    if (frame.code === bindingLost) {
      // Live loss: the subscription holds no Haepari source.
      if (frame.state === "incompatible" || frame.action === "incompatible") this.incompatible(false);
      else this.lost("waiting");
      return;
    }
    if (frame.state === "current") {
      const resync = this.resyncPending;
      this.sawCurrent = true;
      this.resyncPending = false;
      this.attempts = 0;
      this.healthChecked = false;
      this.publish({connection: "live", error: undefined, sawFrame: true});
      this.requestBatch(resync ? "resync" : "invalidation");
      return;
    }
    if (frame.state === "incompatible") {
      this.incompatible(true);
      return;
    }
    // In-place outage: the server retries the wait; keep the stream.
    this.publish({connection: "outage", sawFrame: true, sections: this.stale()});
    this.healthOnce();
  }

  private requestBatch(kind: BatchKind) {
    if (this.batchRunning || this.trailing) {
      this.batchPending = this.batchPending === "resync" || kind === "resync" ? "resync" : this.batchPending ?? kind;
      return;
    }
    const wait = this.lastBatch + batchSpacing - this.timers.now();
    if (wait > 0 && kind !== "manual") {
      this.batchPending = kind;
      this.trailing = this.timers.schedule(() => {
        this.trailing = undefined;
        const next = this.batchPending;
        this.batchPending = undefined;
        if (next) void this.batch(next);
      }, wait);
      return;
    }
    void this.batch(kind);
  }

  private list(name: SectionName, signal: AbortSignal, cursor?: string): Promise<ReadOutcome<ListPage<unknown>>> {
    const {client} = this.deps;
    switch (name) {
      case "resources": return client.resources(signal, cursor);
      case "jobs": return client.jobs(this.state.all, signal, cursor);
      case "locks": return client.locks(signal, cursor);
    }
  }

  private applyList(name: SectionName, outcome: ReadOutcome<ListPage<unknown>>, clearCursorUnavailable = true) {
    const current = this.state.sections[name];
    if (outcome.ok) {
      const {rows, more, now} = outcome.value;
      const saturated = more && !outcome.next;
      if (saturated) this.saturatedSections.add(name);
      else this.saturatedSections.delete(name);
      const notice = saturated ? "cursorUnavailable"
        : clearCursorUnavailable && this.state.notice === "cursorUnavailable" && this.saturatedSections.size === 0 ? null : undefined;
      this.setSection(name, {status: rows.length ? "ready" : "empty", rows, observedAt: outcome.observedAt, stale: false, pages: 0,
        limit: false, ...(outcome.next ? {next: outcome.next} : {}), ...(name === "locks" ? {now} : {})}, notice);
      return;
    }
    this.setSection(name, failedSection(current as Section<unknown>, sectionFailure(outcome), outcome.errorMeta));
  }

  private async readJobs() {
    const signal = this.reads.signal;
    const outcome = await this.list("jobs", signal).catch(() => undefined);
    if (outcome && !signal.aborted) this.applyList("jobs", outcome);
  }

  private async batch(kind: BatchKind) {
    this.batchRunning = true;
    this.lastBatch = this.timers.now();
    const signal = this.reads.signal;
    const generation = this.generation;
    const selected = this.state.job?.id;
    const appended = Object.values(this.state.sections).some(section => section.pages > 0);
    try {
      const names: SectionName[] = ["resources", "jobs", "locks"];
      const outcomes = await Promise.all(names.map(name => this.list(name, signal)));
      if (signal.aborted) return;
      outcomes.forEach((outcome, index) => this.applyList(names[index]!, outcome, false));
      const anySaturated = outcomes.some(outcome => outcome.ok && outcome.value.more && !outcome.next);
      if (!anySaturated) {
        if (appended) this.publish({notice: "pagesClosed"});
        else if (this.state.notice === "cursorUnavailable") this.publish({notice: undefined});
      }
      if (selected && generation === this.generation) await this.inspect(selected, generation);
      if (signal.aborted) return;
      this.publish({
        ...(kind === "resync" ? {resyncing: false, resyncedAt: new Date(this.timers.now()).toISOString()} : {resyncedAt: undefined}),
        invalidations: this.state.invalidations + (kind === "manual" ? 0 : 1),
      });
    } catch {
      // An aborted batch leaves the sections as they were.
    } finally {
      if (this.reads.signal === signal) {
        this.batchRunning = false;
        const next = this.batchPending;
        this.batchPending = undefined;
        if (next && !this.disposed) this.requestBatch(next);
      }
    }
  }

  private async inspect(job: string, generation: number) {
    const reads = this.jobReads = new AbortController();
    const signal = AbortSignal.any([this.reads.signal, reads.signal]);
    const outcome = await this.deps.client.inspect(job, signal).catch(() => undefined);
    if (!outcome || signal.aborted || generation !== this.generation || this.state.job?.id !== job) return;
    const panel = this.state.job;
    if (outcome.ok) {
      this.publish({job: {...panel, status: panel.status === "loading" ? "ready" : panel.status, detail: outcome.value,
        observedAt: outcome.observedAt, stale: false, error: undefined}});
      return;
    }
    switch (outcome.failure) {
      case "resultGone": this.publish({job: {...panel, status: "resultGone", detail: undefined, log: emptyEventLog, error: outcome.errorMeta}}); return;
      case "targetMissing": this.publish({job: {...panel, status: "targetMissing", detail: undefined, log: emptyEventLog, error: outcome.errorMeta}}); return;
      case "incompatible": this.publish({job: {...panel, status: "incompatible", detail: undefined, log: emptyEventLog, error: outcome.errorMeta}}); return;
      default: this.publish({job: {...panel, stale: true, error: outcome.errorMeta}});
    }
  }

  private jobFrame(frame: Extract<ResourcesFrame, {type: "job"}>, generation: number) {
    const panel = this.state.job;
    if (!panel) return;
    switch (frame.kind) {
      case "invalid":
        this.backfill?.abort();
        this.publish({job: {...panel, status: "incompatible", log: emptyEventLog}});
        return;
      case "state":
        switch (frame.state) {
          case "busy": this.publish({job: {...panel, queued: true}}); return;
          case "empty": this.publish({job: {...panel, status: "resultGone", detail: undefined, log: emptyEventLog}}); return;
          case "target_missing": this.publish({job: {...panel, status: "targetMissing", detail: undefined, log: emptyEventLog}}); return;
          case "incompatible": this.publish({job: {...panel, status: "incompatible", detail: undefined, log: emptyEventLog}}); return;
          default: this.publish({job: {...panel, stale: true}});
        }
        return;
      case "end":
        if (frame.jobId === panel.id) this.publish({job: {...panel, ended: true}});
        return;
      case "page":
        if (frame.jobId === panel.id) this.publish({job: {...panel, log: mergeEvents(panel.log, frame.page.events), queued: false, stale: false}});
        return;
      case "snapshot": case "replacement": {
        if (frame.jobId !== panel.id) return;
        const replacement = frame.kind === "replacement";
        const log = mergeEvents(replacement ? emptyEventLog : panel.log, frame.page.events);
        this.publish({job: {...panel, log, resynced: replacement || panel.resynced, queued: false, stale: false,
          status: panel.status === "loading" ? "ready" : panel.status}});
        // Records between the snapshot and this viewer are not replayed, so
        // every snapshot backfills from its next_cursor (architecture §15.2.3).
        const after = frame.page.next_cursor ?? (frame.kind === "replacement" ? frame.cursor : null);
        this.backfill?.abort();
        if (after !== null) void this.backfillFrom(panel.id, after, frame.page.current_cursor, generation);
      }
    }
  }

  private async backfillFrom(job: string, after: number, current: number | null, generation: number) {
    const backfill = this.backfill = new AbortController();
    const signal = AbortSignal.any([this.reads.signal, backfill.signal]);
    let more = true;
    let last = current;
    for (let page = 0; page < backfillPages && more; page++) {
      const outcome = await this.deps.client.events(job, after, signal).catch(() => undefined);
      if (!outcome || signal.aborted || generation !== this.generation || this.state.job?.id !== job) return;
      if (!outcome.ok) {
        if (outcome.failure === "incompatible") {
          this.publish({job: {...this.state.job, status: "incompatible", log: emptyEventLog, error: outcome.errorMeta}});
          return;
        }
        this.publish({job: {...this.state.job, error: outcome.errorMeta}});
        break;
      }
      this.publish({job: {...this.state.job, log: mergeEvents(this.state.job.log, outcome.value.events)}});
      more = outcome.value.more;
      last = outcome.value.current_cursor ?? last;
      if (outcome.value.next_cursor === null) break;
      after = outcome.value.next_cursor;
    }
    if (more && this.state.job?.id === job && generation === this.generation) {
      this.publish({job: {...this.state.job, log: addGap(this.state.job.log, {after, before: last})}});
    }
  }
}
