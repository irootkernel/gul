import {defaultQueueTimers, type CockpitInvokeQueue, type QueueTimers} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {cockpitObservedAt, object, readCockpitLines, text, type CockpitFocus} from "./platform/library-transport";
import {failureFromClass, runPanelState, type ContentSelector, type ReadOutcome, type ReviewFailure, type ReviewsClient} from "./reviews-client";
import {
  hideTokens, parseRunsPage, parseStatus, reviewsStopStates, ShapeError, terminalRunStates,
  type Connection, type Finding, type Inspection, type ReviewsHealth, type RunPanelState, type RunRow, type RunStatus,
} from "./reviews-model";

// The Reviews Watch and run panel (architecture §15.2.4; PLAN §1.5–§1.11).
// The Watch supplies page 1 of the runs and the selected run's status. Invoke
// runs only on a user action or a terminal receipt; no timer calls Invoke.
export const bindingLost = "binding_lost";
export const waitingDelays = [1000, 2000, 5000, 15000] as const;
export const busyDelays = [5000, 15000] as const;
/** At most this many automatic reopens fall in any window of this length. */
export const reopenLimit = 4, reopenWindow = 60_000;
export const runsPageLimit = 5, findingsPageLimit = 10;
export const contentByteLimit = 256 * 1024, contentLineLimit = 4000;

type SourceFrame = {state: string; code: string; action: string; data: unknown; observedAt: string | undefined};
export type ReviewsFrame =
  | {type: "ready"; subscription: string}
  | {type: "resync"}
  | {type: "incompatible"}
  | ({type: "runs"} & SourceFrame)
  | ({type: "status"} & SourceFrame)
  | {type: "terminal"};

export async function* readReviewsFrames(body: ReadableStream<Uint8Array>, signal: AbortSignal): AsyncGenerator<ReviewsFrame> {
  for await (const line of readCockpitLines(body, signal)) {
    const value = object(JSON.parse(line));
    if (!value) continue;
    if (value.type === "ready" && /^[A-Za-z0-9_.-]{1,128}$/.test(text(value.subscription))) {
      yield {type: "ready", subscription: text(value.subscription)};
      continue;
    }
    if (value.tool !== "mulgae") continue;
    if (value.type === "resync" || value.type === "incompatible") {
      yield {type: value.type};
      continue;
    }
    const source = text(value.source);
    if (value.type === "event" && (source === "mulgae.inspect" || source === "mulgae.findings")) {
      yield {type: "terminal"};
      continue;
    }
    if (value.type === "snapshot" && (source === "mulgae.runs" || source === "mulgae.status")) {
      const error = object(value.error);
      const frame: SourceFrame = {state: text(value.state), code: text(error?.code), action: text(error?.class), data: value.data,
        observedAt: cockpitObservedAt(value.observed_at) ? value.observed_at : undefined};
      yield source === "mulgae.runs" ? {type: "runs", ...frame} : {type: "status", ...frame};
    }
  }
}

export type Notice = "cadence" | "listChanged" | "noMore" | "pageLimit" | "pagesClosed" | "pageUnavailable" | "busy";
export type RunsSection = {
  rows: RunRow[]; extra: RunRow[]; omitted: number; extraOmitted: number; observedAt?: string | undefined; stale: boolean;
  loaded: boolean; pages: number; next?: string | null | undefined; noMore: boolean; limit: boolean;
};
export type RunPanel = {
  run: string; state: RunPanelState; code?: string | undefined; hint?: "mac" | "reattach" | undefined;
  error?: ObservedErrorMetadata | undefined;
  status?: RunStatus | undefined; statusAt?: string | undefined; stale: boolean; receipt?: string | undefined;
  inspection?: Inspection | undefined; inspectionAt?: string | undefined; inspecting: boolean;
  findings: Finding[]; findingsNext: string | null; findingsPages: number; findingsLimit: boolean; findingsNotice?: Notice | undefined;
};
export type ContentState = "loading" | "live" | "refresh" | "unavailable" | "denied" | "resultGone" | "missing";
export type ContentPanel = {
  selector: ContentSelector; state: ContentState; raw: string; lines: string[]; limited: boolean; sha256?: string | undefined;
  totalBytes?: number | null | undefined; returnedBytes?: number | null | undefined; mediaType?: string | null | undefined;
  encoding?: string | null | undefined; next: number | null; observedAt?: string | undefined;
  error?: ObservedErrorMetadata | undefined;
};
export type ReviewsState = {
  workspace?: string | undefined;
  connection: Connection;
  failure?: "denied" | "unavailable" | undefined;
  error?: ObservedErrorMetadata | undefined;
  target?: "targetMissing" | "targetIncompatible" | undefined;
  incompatible: boolean;
  sawFrame: boolean;
  resyncing: boolean;
  resyncedAt?: string | undefined;
  runs: RunsSection;
  notice?: Notice | undefined;
  cadenceUntil?: number | undefined;
  panel?: RunPanel | undefined;
  content?: ContentPanel | undefined;
  /** The last 200 Mulgae Invoke for this Workspace said Mac-local ingress. */
  localIngress?: boolean | undefined;
};

const emptyRuns: RunsSection = {rows: [], extra: [], omitted: 0, extraOmitted: 0, stale: false, loaded: false, pages: 0, noMore: false, limit: false};
export const initialReviews: ReviewsState = {connection: "idle", incompatible: false, sawFrame: false, resyncing: false, runs: emptyRuns};

export type ReviewsWatchDeps = {
  client: ReviewsClient;
  queue: CockpitInvokeQueue;
  timers?: QueueTimers;
  focus(): CockpitFocus;
  /** One bounded health check; the caller rate-limits it. */
  checkHealth(): void;
  update(state: ReviewsState): void;
};

const sameRuns = (a: readonly RunRow[], b: readonly RunRow[]) => a.length === b.length && a.every((row, i) => row.run_id === b[i]!.run_id);
const isTerminal = (state: string | null) => (terminalRunStates as readonly string[]).includes(state ?? "");
const byteLength = (value: string) => new TextEncoder().encode(value).length;

/** Content as inert lines: split, filtered, then bounded (PLAN §1.11). */
export function contentLines(raw: string): {lines: string[]; limited: boolean} {
  const lines: string[] = [];
  let bytes = 0;
  for (const line of raw.split(/\r?\n/u).map(hideTokens)) {
    if (lines.length === contentLineLimit) return {lines, limited: true};
    const size = byteLength(line) + 1;
    if (bytes + size > contentByteLimit) {
      // A cut inside a character drops the partial character.
      const room = new TextEncoder().encode(line).slice(0, Math.max(0, contentByteLimit - bytes));
      lines.push(new TextDecoder("utf-8").decode(room).replace(/\uFFFD$/u, ""));
      return {lines, limited: true};
    }
    bytes += size;
    lines.push(line);
  }
  return {lines, limited: false};
}

export class ReviewsWatch {
  private state = initialReviews;
  private readonly timers: QueueTimers;
  private stream: AbortController | undefined;
  private release: (() => void) | undefined;
  private subscription = "";
  private sentFocus: CockpitFocus | undefined;
  private reopen: (() => void) | undefined;
  private attempts = 0;
  private reopens: number[] = [];
  private sawCurrent = false;
  private resyncPending = false;
  private health: ReviewsHealth = "loading";
  private healthGeneration: number | undefined;
  private healthChecked = false;
  private disposed = false;
  private generation = 0;
  private reads = new AbortController();
  private inspected = new Set<string>();
  private cadenceTimer: (() => void) | undefined;
  private pagesBusy = false;
  /** Bumped when appended pages are dropped, so a page still loading is stale. */
  private pagesEpoch = 0;

  constructor(private readonly deps: ReviewsWatchDeps) {
    this.timers = deps.timers ?? defaultQueueTimers;
  }

  get snapshot() { return this.state; }

  setWorkspace(workspace: string | undefined) {
    if (this.disposed || workspace === this.state.workspace) return;
    this.newGeneration();
    this.publish({...initialReviews, workspace, connection: this.state.connection});
    this.attempts = 0;
    // The old Workspace's stream never outlives the change.
    if (workspace !== undefined && this.usable()) this.open();
    else this.stopAll();
  }

  /** Health from Settings; a new generation is a newly fetched result. */
  setHealth(health: ReviewsHealth, generation: number) {
    const fresh = generation !== this.healthGeneration;
    this.healthGeneration = generation;
    this.health = health;
    if (reviewsStopStates.includes(health)) {
      this.stopAll();
      return;
    }
    if (health === "loading" || !fresh || this.state.workspace === undefined) return;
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
      case "live": case "connecting": case "busy": case "outage": case "incompatibleOpen":
        // A poll source rebuild replays its cached snapshot: no false current.
        this.sendFocus();
        return;
      case "waiting":
        if (this.reopenAllowed()) {
          this.reopen?.();
          this.reopen = undefined;
          this.reopened();
          this.open();
        }
        this.deps.checkHealth();
        return;
      default:
        // incompatible (closed), stop states and refused opens: health first.
        this.deps.checkHealth();
    }
  }

  /** "다시 읽기": a fresh Watch, plus one status read when the panel asks for it. */
  refresh() {
    if (this.disposed || this.state.workspace === undefined) return;
    this.publish({notice: undefined, incompatible: false});
    const panel = this.state.panel;
    if (panel?.state === "refresh") {
      this.updatePanel({state: "loading", code: undefined, hint: undefined});
      void this.readStatus(panel.run, this.generation);
    }
    if (this.usable() && this.state.connection !== "connecting") this.open();
  }

  select(run: string | undefined) {
    if (this.disposed || run === this.state.panel?.run) return;
    this.newGeneration();
    this.publish({content: undefined, panel: run === undefined ? undefined : {run, state: "loading", stale: false, inspecting: false,
      findings: [], findingsNext: null, findingsPages: 0, findingsLimit: false}});
    if (this.usable() && this.state.workspace !== undefined) this.open();
    if (run !== undefined) void this.readStatus(run, this.generation);
  }

  async moreRuns() {
    const workspace = this.state.workspace;
    if (this.disposed || workspace === undefined || this.pagesBusy || this.state.runs.noMore || this.state.runs.limit || this.cadenced()) return;
    this.pagesBusy = true;
    const signal = this.reads.signal;
    try {
      let runs = this.state.runs;
      let cursor = runs.next;
      if (cursor === undefined) {
        // Page 1 comes from the Watch, which has no cursor: learn it from
        // the same canonical read, served by the 30 s store.
        const probe = await this.deps.client.runs(workspace, signal).catch(() => undefined);
        if (!probe || signal.aborted) return;
        if (!probe.ok) {
          this.pageFailure(probe);
          return;
        }
        runs = this.state.runs;
        if (!sameRuns(probe.value.runs, runs.rows)) {
          this.publish({notice: "listChanged"});
          return;
        }
        this.ingress(probe);
        if (probe.next === null) {
          this.publish({runs: {...runs, next: null, noMore: true}, notice: "noMore"});
          return;
        }
        cursor = probe.next;
      }
      if (cursor === null) return;
      const epoch = this.pagesEpoch;
      const page = await this.deps.client.runs(workspace, signal, cursor).catch(() => undefined);
      if (!page || signal.aborted) return;
      if (epoch !== this.pagesEpoch) {
        // Page 1 changed while this page loaded: it is not appended (PLAN §1.9).
        this.publish({notice: "pagesClosed"});
        return;
      }
      if (!page.ok) {
        this.pageFailure(page);
        return;
      }
      this.ingress(page);
      runs = this.state.runs;
      const seen = new Set([...runs.rows, ...runs.extra].map(row => row.run_id));
      const added = page.value.runs.filter(row => !seen.has(row.run_id));
      const pages = runs.pages + 1;
      const limit = pages >= runsPageLimit && page.next !== null;
      this.publish({runs: {...runs, extra: [...runs.extra, ...added], extraOmitted: runs.extraOmitted + page.value.omitted_count, pages,
        next: limit ? null : page.next, noMore: page.next === null, limit},
      notice: limit ? "pageLimit" : page.next === null ? "noMore" : undefined});
    } finally {
      // An abort already released the flag, maybe for a newer press.
      if (!signal.aborted) this.pagesBusy = false;
    }
  }

  async moreFindings() {
    const panel = this.state.panel, workspace = this.state.workspace;
    if (this.disposed || !panel?.receipt || !panel.findingsNext || panel.findingsPages >= findingsPageLimit || workspace === undefined ||
      this.cadenced()) return;
    const generation = this.generation, signal = this.reads.signal, receipt = panel.receipt, cursor = panel.findingsNext;
    // Mulgae signs inspect's page.next_cursor with query_kind="inspect", so
    // continuing findings pages from an inspection must call inspect --cursor.
    const outcome = await this.deps.client.inspect(workspace, panel.run, receipt, signal, cursor).catch(() => undefined);
    const current = this.state.panel;
    if (!outcome || signal.aborted || generation !== this.generation || current?.receipt !== receipt || current.findingsNext !== cursor) return;
    if (!outcome.ok) {
      if (outcome.failure === "cadence") this.cadence(outcome.retryAfter);
      else if (outcome.failure === "incompatible") this.publish({incompatible: true});
      else if (outcome.failure === "refresh") this.updatePanel({findingsNotice: "listChanged", findingsNext: null});
      else this.updatePanel({findingsNotice: "pageUnavailable"});
      return;
    }
    this.ingress(outcome);
    const seen = new Set(current.findings.map(finding => finding.id));
    const pages = current.findingsPages + 1;
    const limit = pages >= findingsPageLimit && outcome.next !== null;
    this.updatePanel({findings: [...current.findings, ...outcome.value.findings.filter(finding => !seen.has(finding.id))],
      findingsPages: pages, findingsNext: limit ? null : outcome.next, findingsLimit: limit,
      findingsNotice: limit ? "pageLimit" : outcome.next === null ? "noMore" : undefined});
  }

  /** An explicit content read; Mac-local ingress only (PLAN §1.11). */
  async readContent(selector: ContentSelector) {
    const panel = this.state.panel, workspace = this.state.workspace;
    if (this.disposed || this.state.localIngress !== true || !panel?.receipt || workspace === undefined) return;
    const generation = this.generation, signal = this.reads.signal, receipt = panel.receipt;
    this.publish({content: {selector, state: "loading", raw: "", lines: [], limited: false, next: null}});
    const outcome = await this.deps.client.content(workspace, panel.run, receipt, selector, signal).catch(() => undefined);
    if (generation !== this.generation || this.state.content?.selector !== selector) return;
    if (!outcome || signal.aborted) {
      // A stop state aborted the read; nothing stays loading.
      this.publish({content: undefined});
      return;
    }
    if (!outcome.ok) {
      this.contentFailure(outcome);
      return;
    }
    this.ingress(outcome);
    const value = outcome.value;
    this.publish({content: {selector, state: "live", raw: value.content, ...contentLines(value.content), sha256: value.content_sha256 ?? undefined,
      totalBytes: value.total_bytes, returnedBytes: value.returned_bytes, mediaType: value.media_type, encoding: value.encoding,
      next: value.next_offset, observedAt: outcome.observedAt}});
  }

  async continueContent() {
    const panel = this.state.panel, content = this.state.content, workspace = this.state.workspace;
    if (this.disposed || this.state.localIngress !== true || !panel?.receipt || !content || content.state !== "live" ||
      content.next === null || !content.sha256 || workspace === undefined) return;
    const generation = this.generation, signal = this.reads.signal;
    const outcome = await this.deps.client.content(workspace, panel.run, panel.receipt, content.selector, signal,
      {offset: content.next, sha256: content.sha256}).catch(() => undefined);
    if (!outcome || signal.aborted || generation !== this.generation || this.state.content !== content) return;
    if (!outcome.ok) {
      this.contentFailure(outcome);
      return;
    }
    this.ingress(outcome);
    const value = outcome.value;
    if (value.content_sha256 !== content.sha256) {
      // A continuation of other content is never appended.
      this.publish({content: {...content, state: "refresh", next: null}});
      return;
    }
    const raw = content.raw + value.content;
    this.publish({content: {...content, raw, ...contentLines(raw), totalBytes: value.total_bytes ?? content.totalBytes,
      returnedBytes: (content.returnedBytes ?? 0) + (value.returned_bytes ?? 0), next: value.next_offset}});
  }

  closeContent() {
    if (this.state.content) this.publish({content: undefined});
  }

  dispose() {
    this.disposed = true;
    this.cadenceTimer?.();
    this.stopAll();
  }

  private usable() {
    return this.health !== "loading" && !reviewsStopStates.includes(this.health);
  }

  private newGeneration() {
    this.generation++;
    this.abortReads();
    this.inspected = new Set();
  }

  /** Aborts every queued and in-flight Invoke of this area. */
  private abortReads() {
    this.reads.abort();
    this.reads = new AbortController();
    this.pagesBusy = false;
  }

  private publish(change: Partial<ReviewsState>) {
    if (this.disposed) return;
    this.state = {...this.state, ...change};
    this.deps.update(this.state);
  }

  private updatePanel(change: Partial<RunPanel>) {
    const panel = this.state.panel;
    if (panel) this.publish({panel: {...panel, ...change}});
  }

  private ingress(outcome: Extract<ReadOutcome<unknown>, {ok: true}>) {
    if (this.state.localIngress !== outcome.localIngress) this.publish({localIngress: outcome.localIngress});
  }

  private cadenced() {
    return this.state.cadenceUntil !== undefined && this.timers.now() < this.state.cadenceUntil;
  }

  private cadence(seconds = 10) {
    const until = this.timers.now() + seconds * 1000;
    this.cadenceTimer?.();
    // Only re-renders the control; it never calls Invoke.
    this.cadenceTimer = this.timers.schedule(() => {
      this.cadenceTimer = undefined;
      this.publish({cadenceUntil: undefined, notice: this.state.notice === "cadence" ? undefined : this.state.notice});
    }, until - this.timers.now());
    this.publish({cadenceUntil: until, notice: "cadence"});
  }

  private pageFailure(outcome: Extract<ReadOutcome<unknown>, {ok: false}>) {
    switch (outcome.failure) {
      case "cadence": this.cadence(outcome.retryAfter); if (outcome.errorMeta) this.publish({error: outcome.errorMeta}); return;
      case "incompatible": this.publish({incompatible: true, error: outcome.errorMeta}); return;
      case "targetMissing": case "targetIncompatible": this.publish({target: outcome.failure, notice: "pageUnavailable", error: outcome.errorMeta}); return;
      case "refresh": this.dropPages("listChanged"); if (outcome.errorMeta) this.publish({error: outcome.errorMeta}); return;
      case "resultGone": this.publish({runs: {...this.state.runs, next: null, noMore: true}, notice: "noMore"}); return;
      case "busy": this.publish({notice: "busy", error: outcome.errorMeta}); return;
      default: this.publish({notice: "pageUnavailable", error: outcome.errorMeta});
    }
  }

  private dropPages(notice?: Notice) {
    this.pagesEpoch++;
    const runs = this.state.runs;
    const had = runs.pages > 0;
    this.publish({runs: {...runs, extra: [], extraOmitted: 0, pages: 0, next: undefined, noMore: false, limit: false},
      ...(notice ? {notice} : had ? {notice: "pagesClosed" as const} : {})});
  }

  private contentFailure(outcome: Extract<ReadOutcome<unknown>, {ok: false}>) {
    const content = this.state.content;
    if (!content) return;
    switch (outcome.failure) {
      case "cadence": this.cadence(outcome.retryAfter); this.publish({content: {...content, state: "unavailable", error: outcome.errorMeta}}); return;
      case "incompatible": this.publish({incompatible: true, error: outcome.errorMeta, content: undefined}); return;
      case "targetMissing": this.publish({content: {...content, state: "missing", error: outcome.errorMeta}}); return;
      case "refresh": this.publish({content: {...content, state: "refresh", next: null, error: outcome.errorMeta}}); return;
      case "denied": this.publish({content: {...content, state: "denied", error: outcome.errorMeta}}); return;
      case "resultGone": this.publish({content: {...content, state: "resultGone", error: outcome.errorMeta}}); return;
      default: this.publish({content: {...content, state: "unavailable", error: outcome.errorMeta}});
    }
  }

  private panelFailure(failure: ReviewFailure, code: string, error?: ObservedErrorMetadata) {
    const state = runPanelState(failure);
    if (state === "incompatible") {
      this.publish({incompatible: true, error});
      return;
    }
    if (failure === "cadence") {
      if (error) this.publish({error});
      this.cadence();
      return;
    }
    const hint = failure === "operatorRepair" || failure === "unavailable" ? "mac" as const : failure === "invalid" ? "reattach" as const : undefined;
    switch (state) {
      case "runMissing": case "resultGone":
        this.updatePanel({state, code, hint, error, status: undefined, statusAt: undefined, receipt: undefined, inspection: undefined,
          findings: [], findingsNext: null, findingsPages: 0});
        this.publish({content: undefined});
        return;
      case "refresh":
        this.inspected = new Set();
        this.updatePanel({state, code, hint, error, receipt: undefined, inspection: undefined, findings: [], findingsNext: null, findingsPages: 0});
        this.publish({content: undefined});
        return;
      default:
        this.updatePanel({state, code: code || undefined, hint, error, stale: this.state.panel?.status !== undefined});
    }
  }

  private async readStatus(run: string, generation: number) {
    const workspace = this.state.workspace;
    if (workspace === undefined) return;
    const signal = this.reads.signal;
    const outcome = await this.deps.client.status(workspace, run, signal).catch(() => undefined);
    if (!outcome || signal.aborted || generation !== this.generation || this.state.panel?.run !== run) return;
    if (!outcome.ok) {
      this.panelFailure(outcome.failure, outcome.code, outcome.errorMeta);
      return;
    }
    this.ingress(outcome);
    this.mergeStatus(outcome.value, outcome.observedAt, false);
  }

  /** Status from Invoke or the Watch: newer or equal observed_at wins. */
  private mergeStatus(status: RunStatus, observedAt: string | undefined, watch: boolean) {
    const panel = this.state.panel;
    if (!panel || status.run_id !== panel.run) return;
    const older = observedAt !== undefined && panel.statusAt !== undefined && Date.parse(observedAt) < Date.parse(panel.statusAt);
    if (!older) this.updatePanel({status, statusAt: observedAt, stale: false});
    // A Watch frame is live; an Invoke result ends only loading or refresh.
    const state = this.state.panel!.state;
    if (watch || state === "loading" || state === "refresh") this.updatePanel({state: "live", code: undefined, hint: undefined, error: undefined});
    const latest = this.state.panel!.status;
    if (latest && isTerminal(latest.run_state) && latest.publication_receipt) void this.inspect(latest.publication_receipt);
  }

  private async inspect(receipt: string) {
    const panel = this.state.panel, workspace = this.state.workspace;
    if (!panel || workspace === undefined || this.inspected.has(receipt)) return;
    this.inspected.add(receipt);
    const generation = this.generation, signal = this.reads.signal;
    this.updatePanel({receipt, inspecting: true});
    const outcome = await this.deps.client.inspect(workspace, panel.run, receipt, signal).catch(() => undefined);
    if (generation !== this.generation || this.state.panel?.receipt !== receipt) return;
    // A failed or stopped read is not final: "다시 읽기" or the next terminal
    // trigger reads the receipt once more. A failure stays on the panel.
    if (!outcome || signal.aborted || !outcome.ok) this.inspected.delete(receipt);
    if (!outcome || signal.aborted) {
      this.updatePanel({inspecting: false});
      return;
    }
    if (!outcome.ok) {
      this.updatePanel({inspecting: false});
      this.panelFailure(outcome.failure, outcome.code, outcome.errorMeta);
      return;
    }
    this.ingress(outcome);
    const seen = new Set<string>();
    const findings = outcome.value.has_findings
      ? outcome.value.findings.filter(finding => !seen.has(finding.id) && seen.add(finding.id)) : [];
    this.updatePanel({inspection: outcome.value, inspectionAt: outcome.observedAt, inspecting: false, findings,
      findingsPages: outcome.value.has_findings ? 1 : 0, findingsNext: outcome.value.has_findings ? outcome.next : null,
      findingsLimit: false, findingsNotice: undefined});
  }

  /** A stop state or unmount: the stream, timers and reads all end (PLAN §1.5.2). */
  private stopAll() {
    // Reads first: releasing the Watch handle raises the queue limit, which
    // would otherwise start a queued read of this area.
    this.abortReads();
    this.closeStream();
    this.reopen?.();
    this.reopen = undefined;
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
    const workspace = this.state.workspace;
    if (this.disposed || workspace === undefined) return;
    this.closeStream();
    this.reopen?.();
    this.reopen = undefined;
    const stream = new AbortController();
    this.stream = stream;
    this.release = this.deps.queue.watchOpened();
    this.publish({connection: "connecting", failure: undefined, error: undefined, resyncing: false, target: undefined});
    // The Watch body carries the focus, so Focus is sent only on a change.
    this.sentFocus = this.deps.focus();
    void this.follow(stream.signal, workspace, this.state.panel?.run, this.generation, this.sentFocus);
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

  private reopened() {
    this.reopens = [...this.reopens.slice(1 - reopenLimit), this.timers.now()];
  }

  private reopenAllowed(at = this.timers.now()) {
    return this.reopens.length < reopenLimit || this.reopens[this.reopens.length - reopenLimit]! + reopenWindow <= at;
  }

  /** The next backoff delay, then the sliding limit on automatic reopens. */
  private schedule(delays: readonly number[]) {
    const now = this.timers.now();
    let at = now + delays[Math.min(this.attempts, delays.length - 1)]!;
    this.attempts++;
    if (this.reopens.length >= reopenLimit) at = Math.max(at, this.reopens[this.reopens.length - reopenLimit]! + reopenWindow);
    this.reopen = this.timers.schedule(() => {
      this.reopen = undefined;
      this.reopened();
      this.open();
    }, at - now);
  }

  private lost(connection: "waiting" | "busy", error?: ObservedErrorMetadata) {
    this.closeStream();
    this.publish({connection, resyncing: false, error, runs: {...this.state.runs, stale: this.state.runs.loaded}});
    if (connection === "waiting") this.healthOnce();
    this.schedule(connection === "busy" ? busyDelays : waitingDelays);
  }

  private incompatible(open: boolean, error?: ObservedErrorMetadata) {
    if (!open) this.closeStream();
    this.resyncPending = false;
    this.publish({connection: open ? "incompatibleOpen" : "incompatibleClosed", resyncing: false, error, sawFrame: true, runs: emptyRuns,
      panel: this.state.panel && {...this.state.panel, status: undefined, inspection: undefined, findings: [], receipt: undefined},
      content: undefined});
    this.inspected = new Set();
    this.healthOnce();
  }

  /** E26-FB-008: Watch 409 reattach_required maps to Workspace reattach, not Mulgae incompatible. */
  private reattachRequired(error?: ObservedErrorMetadata) {
    this.newGeneration();
    this.pagesEpoch++;
    this.closeStream();
    this.resyncPending = false;
    this.publish({connection: "idle", failure: undefined, target: "targetMissing", error, incompatible: false, resyncing: false, sawFrame: true,
      runs: emptyRuns, panel: undefined, content: undefined});
    this.healthOnce();
  }

  private async follow(signal: AbortSignal, workspace: string, review: string | undefined, generation: number, focus: CockpitFocus) {
    let response: Response;
    try {
      response = await this.deps.client.watch(workspace, review, focus, signal);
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
      const code = text(object(body)?.code);
      if (response.ok) void response.body?.cancel().catch(() => {});
      if (signal.aborted) return;
      this.refused(response, body, code);
      return;
    }
    try {
      for await (const frame of readReviewsFrames(response.body, signal)) {
        if (signal.aborted) return;
        this.frame(frame, generation);
        if (signal.aborted) return;
      }
    } catch {
      // Transport errors end the stream like a close.
    }
    if (!signal.aborted && this.stream?.signal === signal) this.lost("waiting");
  }

  private refused(response: Response, body: unknown, code = "") {
    const error = extractResponseErrorMetadata(response, "mulgae.watch", body);
    switch (response.status) {
      case 409:
        if (code === "reattach_required") this.reattachRequired(error);
        else this.incompatible(false, error);
        return;
      case 429: this.lost("busy", error); return;
      case 400: this.stopWith("unavailable", error); return;
      case 401: case 403: this.stopWith("denied", error); return;
      default: this.lost("waiting", error);
    }
  }

  private stopWith(failure: "denied" | "unavailable", error?: ObservedErrorMetadata) {
    this.closeStream();
    this.publish({connection: "idle", failure, error, resyncing: false});
  }

  private frame(frame: ReviewsFrame, generation: number) {
    switch (frame.type) {
      case "ready":
        this.subscription = frame.subscription;
        this.sendFocus();
        return;
      case "resync":
        if (!this.sawCurrent) return; // The subscription baseline.
        this.resyncPending = true;
        this.dropPages();
        this.publish({resyncing: true, content: undefined});
        return;
      case "incompatible":
        this.incompatible(true);
        return;
      case "runs":
        this.runsFrame(frame);
        return;
      case "status":
        if (generation === this.generation) this.statusFrame(frame);
        return;
      case "terminal": {
        // Terminal reads are ready: a trigger only, the payload is not used.
        const receipt = this.state.panel?.status?.publication_receipt;
        if (generation === this.generation && receipt && isTerminal(this.state.panel!.status!.run_state)) void this.inspect(receipt);
      }
    }
  }

  private runsFrame(frame: Extract<ReviewsFrame, {type: "runs"}>) {
    if (frame.code === bindingLost) {
      // Live loss: the subscription holds no Mulgae source.
      if (frame.state === "incompatible" || frame.action === "incompatible") this.incompatible(false);
      else this.lost("waiting");
      return;
    }
    switch (frame.state) {
      case "current": case "empty": {
        let page;
        try {
          page = frame.state === "empty" ? {project_ref: null, omitted_count: 0, runs: [], reasons: []} : parseRunsPage(frame.data);
        } catch (error) {
          if (!(error instanceof ShapeError)) throw error;
          this.publish({incompatible: true});
          return;
        }
        const resync = this.resyncPending;
        this.sawCurrent = true;
        this.resyncPending = false;
        this.attempts = 0;
        this.healthChecked = false;
        const changed = !sameRuns(page.runs, this.state.runs.rows);
        if (changed) this.dropPages();
        this.publish({
          connection: "live", error: undefined, sawFrame: true, target: undefined,
          runs: {...this.state.runs, rows: page.runs, omitted: page.omitted_count, observedAt: frame.observedAt, stale: false, loaded: true},
          ...(resync ? {resyncing: false, resyncedAt: new Date(this.timers.now()).toISOString(), incompatible: false} : {resyncedAt: undefined}),
        });
        return;
      }
      case "target_missing": this.publish({target: "targetMissing", sawFrame: true}); return;
      case "target_incompatible": this.publish({target: "targetIncompatible", sawFrame: true}); return;
      case "incompatible": this.incompatible(true); return;
    }
    // An in-place outage: the server keeps polling; keep the stream.
    this.publish({connection: "outage", sawFrame: true, runs: {...this.state.runs, stale: this.state.runs.loaded}});
    this.healthOnce();
  }

  private statusFrame(frame: Extract<ReviewsFrame, {type: "status"}>) {
    const panel = this.state.panel;
    if (!panel) return;
    switch (frame.state) {
      case "current": case "stale": {
        let status: RunStatus;
        try {
          status = parseStatus(frame.data);
        } catch (error) {
          if (!(error instanceof ShapeError)) throw error;
          this.updatePanel({state: "unavailable", code: undefined, hint: "mac"});
          return;
        }
        this.mergeStatus(status, frame.observedAt, true);
        if (frame.state === "stale") this.updatePanel({state: "unavailable", code: frame.code || undefined, hint: "mac", stale: true});
        return;
      }
      case "busy":
        this.updatePanel({state: "busy", code: undefined, hint: undefined});
        return;
      case "target_missing": case "target_incompatible": case "empty":
        this.panelFailure(failureFromClass(frame.state === "empty" ? "empty" : frame.state), frame.code);
        return;
      default:
        this.panelFailure(failureFromClass(frame.action), frame.code);
    }
  }
}
