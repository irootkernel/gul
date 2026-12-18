import {defaultQueueTimers, type CockpitInvokeQueue, type QueueTimers} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {cockpitObservedAt, object, readCockpitLines, text, type CockpitFocus} from "./platform/library-transport";
import type {HandoffFailureKind, HandoffOutcome, HandoffsClient} from "./handoffs-client";
import {
  artifactsDisagree,
  defaultHandoffFilters,
  HandoffShapeError,
  isDefaultHandoffFilters,
  type Handoff,
  type HandoffArtifact,
  type HandoffEvent,
  type HandoffFilters,
  type HandoffReviewNote,
  type HandoffsConnection,
  type SorageProjectRow,
} from "./handoffs-model";
import {stopHealthStates, type ToolHealthState} from "./tool-health";

export const sorageBindingLost = "binding_lost";
export const handoffsWaitingDelays = [1000, 2000, 5000, 15000] as const;
export const handoffsBusyDelays = [5000, 15000] as const;

export type SorageChanges = {
  epoch: string;
  marker: string;
  domains: {
    handoffs: string;
    memos: string;
    channels: string;
  };
};

export type HandoffsFrame =
  | {type: "ready"; subscription: string}
  | {type: "resync"}
  | {type: "incompatible"}
  | {type: "changes"; changes: SorageChanges; cursor: string; observedAt?: string | undefined}
  | {type: "state"; state: string; code: string; action: string}
  | {type: "invalid"};

function parseSorageChanges(raw: unknown): SorageChanges {
  const doc = object(raw);
  const domains = object(doc?.domains);
  const epoch = text(doc?.epoch);
  const marker = text(doc?.marker);
  const handoffs = text(domains?.handoffs);
  const memos = text(domains?.memos);
  const channels = text(domains?.channels);
  if (!epoch || !marker || !handoffs || !memos || !channels) {
    throw new HandoffShapeError("invalid sorage.changes payload");
  }
  return {epoch, marker, domains: {handoffs, memos, channels}};
}

export async function* readHandoffsFrames(body: ReadableStream<Uint8Array>, signal: AbortSignal): AsyncGenerator<HandoffsFrame> {
  for await (const line of readCockpitLines(body, signal)) {
    let parsed: unknown;
    try {
      parsed = JSON.parse(line);
    } catch {
      continue;
    }
    const value = object(parsed);
    if (!value) continue;
    if (value.type === "ready" && /^[A-Za-z0-9_.-]{1,128}$/.test(text(value.subscription))) {
      yield {type: "ready", subscription: text(value.subscription)};
      continue;
    }
    if (value.tool !== "sorage") continue;
    if (value.type === "resync" || value.type === "incompatible") {
      yield {type: value.type};
      continue;
    }
    if (value.source === "sorage.changes" && (value.type === "snapshot" || value.type === "event")) {
      const err = object(value.error);
      const state = text(value.state);
      if (err || (state !== "" && state !== "current")) {
        yield {type: "state", state, code: text(err?.code), action: text(err?.class)};
        continue;
      }
      if (value.data !== undefined) {
        try {
          const changes = parseSorageChanges(value.data);
          const observedAt = cockpitObservedAt(value.observed_at) ? value.observed_at : undefined;
          yield {type: "changes", changes, cursor: text(value.cursor), ...(observedAt ? {observedAt} : {})};
        } catch (error) {
          if (error instanceof HandoffShapeError) {
            yield {type: "invalid"};
          } else {
            throw error;
          }
        }
      }
    }
  }
}

export type HandoffListStatus = "loading" | "ready" | "empty" | "unavailable" | "denied" | "incompatible" | "busy";
export type HandoffDetailStatus = "loading" | "ready" | "targetMissing" | "unavailable" | "denied" | "incompatible" | "busy";
export type HandoffReviewNoteStatus = "idle" | "loading" | "ready" | "error";

export type HandoffListState = {
  status: HandoffListStatus;
  rows: Handoff[];
  nextCursor: string | null;
  pages: number;
  loadingMore: boolean;
  stale: boolean;
  observedAt?: string | undefined;
  error?: ObservedErrorMetadata | undefined;
};

export type HandoffDetailState = {
  id: string;
  status: HandoffDetailStatus;
  handoff?: Handoff | undefined;
  artifact?: HandoffArtifact | null | undefined;
  artifactMismatch?: boolean | undefined;
  reviewNote?: HandoffReviewNote | null | undefined;
  reviewNoteStatus: HandoffReviewNoteStatus;
  reviewNoteError?: HandoffFailureKind | undefined;
  reviewNoteErrorMeta?: ObservedErrorMetadata | undefined;
  events: HandoffEvent[];
  eventsLoaded: boolean;
  stale: boolean;
  refreshing: boolean;
  error?: ObservedErrorMetadata | undefined;
};

export type HandoffsNotice = "cursorReset" | "newUpdates";

export type HandoffsState = {
  connection: HandoffsConnection;
  failure?: "denied" | "unavailable" | "incompatible" | "busy" | undefined;
  streamFailure?: "denied" | "unavailable" | "incompatible" | "busy" | undefined;
  error?: ObservedErrorMetadata | undefined;
  sawFrame: boolean;
  resyncing: boolean;
  resyncedAt?: string | undefined;
  projects: SorageProjectRow[];
  filters: HandoffFilters;
  list: HandoffListState;
  notice?: HandoffsNotice | undefined;
  detail?: HandoffDetailState | undefined;
};

export const initialHandoffsState: HandoffsState = {
  connection: "idle",
  sawFrame: false,
  resyncing: false,
  projects: [],
  filters: defaultHandoffFilters,
  list: {
    status: "loading",
    rows: [],
    nextCursor: null,
    pages: 0,
    loadingMore: false,
    stale: false,
  },
};

export type SorageWatchSnapshot = {
  connection: HandoffsConnection;
  streamFailure?: "denied" | "unavailable" | "incompatible" | "busy" | undefined;
  error?: ObservedErrorMetadata | undefined;
  sawFrame: boolean;
  resyncing: boolean;
  resyncedAt?: string | undefined;
  lastChanges?: SorageChanges | undefined;
  lastObservedAt?: string | undefined;
};

export type SorageWatchEvent =
  | {type: "changes"; changes: SorageChanges; observedAt: string; wasResync: boolean}
  | {type: "resync"}
  | {type: "state"; snapshot: SorageWatchSnapshot};

export type HandoffsWatchDeps = {
  client: HandoffsClient;
  queue: CockpitInvokeQueue;
  timers?: QueueTimers;
  handoffsActive?: boolean;
  focus(): CockpitFocus;
  checkHealth(): void;
  update(state: HandoffsState): void;
};

function listFailureStatus(failure: HandoffFailureKind): Exclude<HandoffListStatus, "loading" | "ready" | "empty"> {
  switch (failure) {
    case "denied":
    case "stepUpRequired":
      return "denied";
    case "incompatible":
      return "incompatible";
    case "busy":
      return "busy";
    default:
      return "unavailable";
  }
}

function detailFailureStatus(failure: HandoffFailureKind): Exclude<HandoffDetailStatus, "loading" | "ready"> {
  switch (failure) {
    case "targetMissing":
      return "targetMissing";
    case "denied":
    case "stepUpRequired":
      return "denied";
    case "incompatible":
      return "incompatible";
    case "busy":
      return "busy";
    default:
      return "unavailable";
  }
}

export function handoffRowIsNewer(existing: Handoff, incoming: Handoff): boolean {
  if (existing.rowVersion > incoming.rowVersion || existing.revision > incoming.revision) {
    return true;
  }
  if (existing.rowVersion !== incoming.rowVersion || existing.revision !== incoming.revision) {
    return false;
  }
  if (existing.firstFetchedAt != null && incoming.firstFetchedAt == null) {
    return true;
  }
  if (existing.read?.revision !== incoming.revision) {
    return false;
  }
  const incomingReadMatchesRev = incoming.read?.revision === incoming.revision;
  if (existing.read?.status === "read" && !(incomingReadMatchesRev && incoming.read?.status === "read")) {
    return true;
  }
  if (existing.read?.readAt != null && !(incomingReadMatchesRev && incoming.read?.readAt != null)) {
    return true;
  }
  return false;
}

export class HandoffsWatch {
  private state: HandoffsState = initialHandoffsState;
  private readonly timers: QueueTimers;
  private stream: AbortController | undefined;
  private release: (() => void) | undefined;
  private subscription = "";
  private sentFocus: CockpitFocus | undefined;
  private reopen: (() => void) | undefined;
  private attempts = 0;
  private sawLive = false;
  private resyncPending = false;
  private lastHandoffsMarker = "";
  private lastChangesEpoch = "";
  private handoffsChangeEpoch = 0;
  private needsBaselineReconcile = false;
  private health: ToolHealthState = "loading";
  private healthGeneration: number | undefined;
  private healthChecked = false;
  private disposed = false;
  private projectsReads = new AbortController();
  private listReads = new AbortController();
  private listGeneration = 0;
  private detailReads: AbortController | undefined;
  private detailGeneration = 0;
  private projectsLoaded = false;
  private handoffsActive: boolean;
  private handoffsDirtyWhileInactive = false;
  private listNeedsRecovery = false;
  private listInFlight = false;
  private detailNeedsRecovery = false;
  private lastChanges: SorageChanges | undefined;
  private lastObservedAt: string | undefined;
  private readonly unresolvedArtifactMismatch = new Set<string>();
  private readonly stateListeners = new Set<(state: HandoffsState) => void>();
  private readonly sorageListeners = new Set<(event: SorageWatchEvent) => void>();

  constructor(private readonly deps: HandoffsWatchDeps) {
    this.timers = deps.timers ?? defaultQueueTimers;
    this.handoffsActive = deps.handoffsActive ?? true;
  }

  get snapshot(): HandoffsState {
    return this.state;
  }

  watchSnapshot(): SorageWatchSnapshot {
    return {
      connection: this.state.connection,
      streamFailure: this.state.streamFailure,
      error: this.state.error,
      sawFrame: this.state.sawFrame,
      resyncing: this.state.resyncing,
      resyncedAt: this.state.resyncedAt,
      lastChanges: this.lastChanges,
      lastObservedAt: this.lastObservedAt,
    };
  }

  subscribeState(listener: (state: HandoffsState) => void): () => void {
    this.stateListeners.add(listener);
    return () => {
      this.stateListeners.delete(listener);
    };
  }

  subscribeSorage(listener: (event: SorageWatchEvent) => void): () => void {
    this.sorageListeners.add(listener);
    return () => {
      this.sorageListeners.delete(listener);
    };
  }

  setHandoffsActive(active: boolean) {
    if (this.disposed || this.handoffsActive === active) return;
    this.handoffsActive = active;
    if (!active || !this.usable()) return;
    if (!this.projectsLoaded) {
      void this.loadProjects();
    }
    const dirty = this.handoffsDirtyWhileInactive;
    this.handoffsDirtyWhileInactive = false;
    const recoverList = this.listNeedsRecovery ||
      this.state.list.status === "unavailable" ||
      this.state.list.status === "incompatible" ||
      this.state.list.status === "busy";
    this.listNeedsRecovery = false;
    const recoverDetail = this.detailNeedsRecovery || this.state.detail?.status === "unavailable";
    this.detailNeedsRecovery = false;
    const needsInitial = this.state.list.status === "loading" && this.state.list.rows.length === 0 && this.state.list.pages === 0;
    const defaultView = isDefaultHandoffFilters(this.state.filters) && this.state.list.pages === 0 && !this.state.list.loadingMore;
    if (needsInitial || recoverList || (dirty && defaultView)) {
      void this.loadList(this.state.filters);
    } else if (dirty) {
      this.publish({
        notice: "newUpdates",
        list: {...this.state.list, stale: true},
        ...(this.state.detail && !recoverDetail ? {detail: {...this.state.detail, stale: true}} : {}),
      });
    }
    if (recoverDetail && this.state.detail) {
      void this.refreshDetail();
    }
  }

  ensureStream() {
    if (this.disposed || !this.usable()) return;
    if (this.state.connection !== "live" && this.state.connection !== "connecting") {
      this.open();
    }
  }

  setHealth(health: ToolHealthState, generation: number) {
    const fresh = generation !== this.healthGeneration;
    this.healthGeneration = generation;
    this.health = health;
    if (stopHealthStates.includes(health) || health === "unavailable") {
      this.stopAll();
      return;
    }
    if (health === "loading" || !fresh) return;
    if (this.state.connection === "idle" || this.state.connection === "incompatibleClosed") {
      this.open();
      if (this.handoffsActive) {
        this.handoffsDirtyWhileInactive = false;
        this.listNeedsRecovery = false;
        this.detailNeedsRecovery = false;
        void this.loadProjects();
        void this.loadList(this.state.filters);
        if (this.state.detail) {
          void this.refreshDetail();
        }
      } else {
        this.handoffsDirtyWhileInactive = true;
        this.needsBaselineReconcile = true;
        this.listNeedsRecovery = true;
        this.detailNeedsRecovery = Boolean(this.state.detail);
        if (this.state.list.rows.length > 0 || this.state.detail) {
          this.publish({
            ...(this.state.list.rows.length > 0 ? {list: {...this.state.list, stale: true}} : {}),
            ...(this.state.detail ? {detail: {...this.state.detail, stale: true}} : {}),
          });
        }
      }
    }
  }

  focusChanged() {
    this.sendFocus();
  }

  visibility(visible: boolean) {
    if (this.disposed) return;
    if (!visible) {
      this.sendFocus("hidden");
      return;
    }
    switch (this.state.connection) {
      case "live":
      case "connecting":
      case "busy":
        this.sendFocus();
        return;
      case "outage":
      case "incompatibleOpen":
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

  refresh() {
    if (this.disposed || !this.usable()) return;
    void this.loadProjects();
    void this.loadList(this.state.filters);
    if (this.state.detail) void this.refreshDetail();
    if (this.state.connection !== "live" && this.state.connection !== "connecting") {
      this.open();
    }
  }

  refreshList() {
    if (this.disposed || !this.usable()) return;
    void this.loadList(this.state.filters);
  }

  setFilters(next: HandoffFilters) {
    if (this.disposed) return;
    this.listGeneration++;
    this.listNeedsRecovery = false;
    this.listInFlight = false;
    this.listReads.abort();
    this.listReads = new AbortController();
    this.publish({
      filters: next,
      notice: undefined,
      list: {
        status: "loading",
        rows: [],
        nextCursor: null,
        pages: 0,
        loadingMore: false,
        stale: false,
        observedAt: undefined,
      },
    });
    if (this.usable()) {
      void this.loadList(next);
    }
  }

  async more() {
    if (this.disposed || !this.usable()) return;
    const cursor = this.state.list.nextCursor;
    if (!cursor || this.state.list.loadingMore) return;
    const generation = this.listGeneration;
    const startEpoch = this.handoffsChangeEpoch;
    const signal = this.listReads.signal;
    this.publish({list: {...this.state.list, loadingMore: true}});
    const outcome = await this.deps.client.listHandoffs(this.state.filters, signal, cursor).catch(() => undefined);
    if (!outcome || signal.aborted || this.disposed || generation !== this.listGeneration) return;
    if (outcome.ok) {
      const existing = new Set(this.state.list.rows.map(row => row.id));
      const appended = outcome.value.handoffs.filter(row => !existing.has(row.id));
      const rows = [...this.state.list.rows, ...appended];
      const stale = this.state.notice === "newUpdates" || this.handoffsChangeEpoch !== startEpoch;
      this.publish({
        ...(stale ? {notice: "newUpdates" as const} : {}),
        list: {
          ...this.state.list,
          status: rows.length ? "ready" : "empty",
          rows,
          nextCursor: outcome.value.nextCursor,
          pages: this.state.list.pages + 1,
          loadingMore: false,
          stale,
          observedAt: new Date(this.timers.now()).toISOString(),
        },
      });
      return;
    }
    if (outcome.failure === "cursorInvalid") {
      this.publish({
        notice: "cursorReset",
        list: {...this.state.list, loadingMore: false},
      });
      await this.loadList(this.state.filters);
      return;
    }
    this.publish({
      list: {
        ...this.state.list,
        loadingMore: false,
        status: listFailureStatus(outcome.failure),
        stale: true,
        error: outcome.errorMeta,
      },
    });
  }

  select(id: string | undefined) {
    if (this.disposed) return;
    if (id === undefined) {
      this.detailGeneration++;
      this.detailNeedsRecovery = false;
      this.detailReads?.abort();
      this.detailReads = undefined;
      this.publish({detail: undefined});
      return;
    }
    if (id === this.state.detail?.id && this.state.detail.status !== "unavailable") {
      return;
    }
    const fromList = this.state.list.rows.find(row => row.id === id);
    const unresolvedMismatch = this.unresolvedArtifactMismatch.has(id);
    const usable = this.usable();
    this.detailGeneration++;
    this.detailReads?.abort();
    this.publish({
      detail: {
        id,
        status: usable ? "loading" : "unavailable",
        ...(fromList ? {handoff: fromList, artifact: fromList.currentArtifact} : {}),
        artifactMismatch: unresolvedMismatch,
        reviewNote: undefined,
        reviewNoteStatus: usable ? "loading" : "idle",
        reviewNoteError: undefined,
        events: [],
        eventsLoaded: false,
        stale: !usable || unresolvedMismatch,
        refreshing: usable,
      },
    });
    if (usable) {
      this.detailNeedsRecovery = false;
      void this.loadDetail(id, this.detailGeneration);
    }
  }

  async refreshDetail(): Promise<Handoff | undefined> {
    if (this.disposed || !this.usable() || !this.state.detail) return undefined;
    const id = this.state.detail.id;
    this.detailGeneration++;
    this.detailNeedsRecovery = false;
    this.detailReads?.abort();
    const noteStatus = this.state.detail.reviewNoteStatus === "ready" ? "ready" : "loading";
    this.publish({
      detail: {
        ...this.state.detail,
        reviewNoteStatus: noteStatus,
        reviewNoteError: undefined,
        refreshing: true,
      },
    });
    return this.loadDetail(id, this.detailGeneration);
  }

  dispose() {
    this.disposed = true;
    this.stopAll();
  }

  private usable() {
    return this.health !== "loading" && this.health !== "unavailable" && !stopHealthStates.includes(this.health);
  }

  private emitSorage(event: SorageWatchEvent) {
    if (this.disposed) return;
    for (const listener of this.sorageListeners) {
      listener(event);
    }
  }

  private publish(change: Partial<HandoffsState>) {
    if (this.disposed) return;
    const prev = this.state;
    this.state = {...this.state, ...change};
    this.deps.update(this.state);
    for (const listener of this.stateListeners) {
      listener(this.state);
    }
    if (
      prev.connection !== this.state.connection ||
      prev.streamFailure !== this.state.streamFailure ||
      prev.error !== this.state.error ||
      prev.sawFrame !== this.state.sawFrame ||
      prev.resyncing !== this.state.resyncing ||
      prev.resyncedAt !== this.state.resyncedAt
    ) {
      this.emitSorage({type: "state", snapshot: this.watchSnapshot()});
    }
  }

  private stopAll() {
    this.reopen?.();
    this.reopen = undefined;
    this.projectsReads.abort();
    this.projectsReads = new AbortController();
    this.listReads.abort();
    this.listReads = new AbortController();
    this.detailReads?.abort();
    this.detailReads = undefined;
    this.lastHandoffsMarker = "";
    this.lastChangesEpoch = "";
    this.lastChanges = undefined;
    this.lastObservedAt = undefined;
    this.handoffsDirtyWhileInactive = false;
    this.needsBaselineReconcile = false;
    this.listNeedsRecovery = false;
    this.listInFlight = false;
    this.detailNeedsRecovery = false;
    this.projectsLoaded = false;
    this.closeStream();
    const detail = this.state.detail
      ? {
          ...this.state.detail,
          status: "unavailable" as const,
          stale: true,
          refreshing: false,
          reviewNoteStatus: this.state.detail.reviewNoteStatus === "loading" ? "idle" as const : this.state.detail.reviewNoteStatus,
        }
      : undefined;
    const list = this.state.list.loadingMore || this.state.list.rows.length > 0
      ? {...this.state.list, loadingMore: false, stale: this.state.list.rows.length > 0}
      : this.state.list;
    this.publish({
      connection: "idle",
      failure: undefined,
      streamFailure: undefined,
      error: undefined,
      resyncing: false,
      list,
      ...(detail ? {detail} : {}),
    });
  }

  private closeStream() {
    this.stream?.abort();
    this.stream = undefined;
    this.release?.();
    this.release = undefined;
    this.subscription = "";
    this.sentFocus = undefined;
    this.sawLive = false;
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
    this.publish({connection: "connecting", failure: undefined, streamFailure: undefined, error: undefined, resyncing: false});
    this.sentFocus = this.deps.focus();
    void this.follow(stream.signal, this.sentFocus);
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
    this.publish({
      connection,
      ...(this.state.streamFailure === "incompatible" ? {streamFailure: undefined} : {}),
      error,
      resyncing: false,
      list: this.state.list.rows.length ? {...this.state.list, stale: true} : this.state.list,
    });
    if (connection === "waiting") this.healthOnce();
    this.schedule(connection === "busy" ? handoffsBusyDelays : handoffsWaitingDelays);
  }

  private incompatible(open: boolean, error?: ObservedErrorMetadata) {
    if (!open) this.closeStream();
    this.resyncPending = false;
    if (this.state.detail) {
      this.detailNeedsRecovery = true;
    }
    this.publish({
      connection: open ? "incompatibleOpen" : "incompatibleClosed",
      failure: "incompatible",
      streamFailure: "incompatible",
      error,
      resyncing: false,
      sawFrame: true,
      list: {status: "incompatible", rows: [], nextCursor: null, pages: 0, loadingMore: false, stale: false, error},
    });
    this.healthOnce();
  }

  private stopWith(failure: "denied" | "unavailable", error?: ObservedErrorMetadata) {
    this.closeStream();
    this.publish({connection: "idle", failure, streamFailure: failure, error, resyncing: false});
  }

  private async follow(signal: AbortSignal, focus: CockpitFocus) {
    let response: Response;
    try {
      response = await this.deps.client.watch(focus, signal);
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
      this.refused(response, body);
      return;
    }
    try {
      for await (const frame of readHandoffsFrames(response.body, signal)) {
        if (signal.aborted) return;
        this.onFrame(frame);
        if (signal.aborted) return;
      }
    } catch {
      // Transport errors end the stream like a close.
    }
    if (!signal.aborted && this.stream?.signal === signal) this.lost("waiting");
  }

  private refused(response: Response, body: unknown) {
    const error = extractResponseErrorMetadata(response, "sorage.watch", body);
    switch (response.status) {
      case 409:
        this.incompatible(false, error);
        return;
      case 429:
        this.lost("busy", error);
        return;
      case 401:
      case 400:
        this.stopWith("unavailable", error);
        return;
      case 403:
        this.stopWith("denied", error);
        return;
      default:
        this.lost("waiting", error);
    }
  }

  private onFrame(frame: HandoffsFrame) {
    switch (frame.type) {
      case "ready":
        this.subscription = frame.subscription;
        this.sendFocus();
        return;
      case "resync":
        if (!this.sawLive) return;
        this.resyncPending = true;
        this.handoffsChangeEpoch++;
        if (!this.handoffsActive) {
          this.handoffsDirtyWhileInactive = true;
        }
        this.publish({resyncing: true});
        this.emitSorage({type: "resync"});
        return;
      case "incompatible":
      case "invalid":
        this.incompatible(true);
        return;
      case "state":
        this.onStateFrame(frame);
        return;
      case "changes":
        this.onChangesFrame(frame);
    }
  }

  private onStateFrame(frame: Extract<HandoffsFrame, {type: "state"}>) {
    if (frame.code === sorageBindingLost) {
      if (frame.state === "incompatible" || frame.action === "incompatible") this.incompatible(false);
      else this.lost("waiting");
      return;
    }
    if (frame.state === "incompatible" || frame.action === "incompatible") {
      this.incompatible(true);
      return;
    }
    if (frame.state === "busy" || frame.action === "busy" || frame.action === "retry") {
      this.publish({
        connection: "busy",
        ...(this.state.streamFailure === "incompatible" ? {streamFailure: undefined} : {}),
        sawFrame: true,
        list: this.state.list.rows.length ? {...this.state.list, stale: true} : this.state.list,
      });
      return;
    }
    this.publish({
      connection: "outage",
      ...(this.state.streamFailure === "incompatible" ? {streamFailure: undefined} : {}),
      sawFrame: true,
      list: this.state.list.rows.length ? {...this.state.list, stale: true} : this.state.list,
    });
    this.healthOnce();
  }

  private onChangesFrame(frame: Extract<HandoffsFrame, {type: "changes"}>) {
    const wasResync = this.resyncPending;
    const prevHandoffs = this.lastHandoffsMarker;
    const prevEpoch = this.lastChangesEpoch;
    const baselineReconcile = prevHandoffs === "" && this.needsBaselineReconcile;
    const handoffsChanged = prevHandoffs !== "" && frame.changes.domains.handoffs !== prevHandoffs;
    const epochChanged = prevEpoch !== "" && frame.changes.epoch !== prevEpoch;
    this.lastHandoffsMarker = frame.changes.domains.handoffs;
    this.lastChangesEpoch = frame.changes.epoch;
    this.needsBaselineReconcile = false;
    this.sawLive = true;
    this.resyncPending = false;
    this.attempts = 0;
    this.healthChecked = false;

    const observedAt = frame.observedAt ?? new Date(this.timers.now()).toISOString();
    this.lastChanges = frame.changes;
    this.lastObservedAt = observedAt;
    const resyncedPatch = wasResync ? {resyncing: false, resyncedAt: observedAt} : {resyncing: false};
    const domainChanged = handoffsChanged || epochChanged || wasResync || baselineReconcile;
    if (domainChanged) {
      this.handoffsChangeEpoch++;
    }
    if (!this.handoffsActive) {
      if (domainChanged) {
        this.handoffsDirtyWhileInactive = true;
      }
      const defaultView = isDefaultHandoffFilters(this.state.filters) && this.state.list.pages === 0 && !this.state.list.loadingMore;
      const clearStale = defaultView && !domainChanged && !this.listNeedsRecovery && !this.handoffsDirtyWhileInactive && !this.listInFlight && this.state.list.stale && (this.state.list.status === "ready" || this.state.list.status === "empty");
      this.publish({
        connection: "live",
        failure: undefined,
        streamFailure: undefined,
        error: undefined,
        sawFrame: true,
        ...resyncedPatch,
        ...(clearStale ? {list: {...this.state.list, stale: false, observedAt}} : {}),
      });
      this.emitSorage({type: "changes", changes: frame.changes, observedAt, wasResync});
      return;
    }
    const defaultView = isDefaultHandoffFilters(this.state.filters) && this.state.list.pages === 0 && !this.state.list.loadingMore;

    if (defaultView) {
      const needsListRefresh = domainChanged ||
        this.listNeedsRecovery ||
        this.state.list.status === "unavailable" ||
        this.state.list.status === "incompatible" ||
        this.state.list.status === "busy";
      const clearStale = !needsListRefresh && !this.listInFlight && this.state.list.stale && (this.state.list.status === "ready" || this.state.list.status === "empty");
      this.publish({
        connection: "live",
        failure: undefined,
        streamFailure: undefined,
        error: undefined,
        sawFrame: true,
        ...resyncedPatch,
        ...(clearStale ? {list: {...this.state.list, stale: false, observedAt}} : {}),
      });
      if (needsListRefresh) {
        void this.loadList(this.state.filters, observedAt);
      }
      if (!this.projectsLoaded) void this.loadProjects();
      this.emitSorage({type: "changes", changes: frame.changes, observedAt, wasResync});
      return;
    }

    // Non-default filters, paginated list, or pending loadMore: never clobber or auto-refetch loop.
    this.publish({
      connection: "live",
      failure: undefined,
      streamFailure: undefined,
      sawFrame: true,
      ...resyncedPatch,
      ...(domainChanged ? {
        notice: "newUpdates" as const,
        list: {...this.state.list, stale: true},
      } : {}),
    });
    if (!this.projectsLoaded) void this.loadProjects();
    this.emitSorage({type: "changes", changes: frame.changes, observedAt, wasResync});
  }

  private async loadProjects() {
    const signal = this.projectsReads.signal;
    const outcome = await this.deps.client.listProjects(signal).catch(() => undefined);
    if (!outcome || signal.aborted || this.disposed) return;
    if (outcome.ok) {
      this.projectsLoaded = true;
      this.publish({projects: outcome.value});
    }
  }

  private async loadList(filters: HandoffFilters, observedAt?: string) {
    this.listGeneration++;
    const generation = this.listGeneration;
    this.listNeedsRecovery = false;
    this.listInFlight = true;
    if (this.lastHandoffsMarker === "") {
      this.needsBaselineReconcile = true;
    }
    const startEpoch = this.handoffsChangeEpoch;
    this.listReads.abort();
    this.listReads = new AbortController();
    const signal = this.listReads.signal;
    const outcome = await this.deps.client.listHandoffs(filters, signal).catch(() => undefined);
    if (generation === this.listGeneration) {
      this.listInFlight = false;
    }
    if (!outcome || signal.aborted || this.disposed || generation !== this.listGeneration) return;
    if (outcome.ok) {
      const rows = outcome.value.handoffs;
      const superseded = this.handoffsChangeEpoch !== startEpoch;
      let detail = this.state.detail;
      if (detail?.handoff) {
        const updated = rows.find(row => row.id === detail!.id);
        if (
          updated &&
          (updated.rowVersion !== detail.handoff.rowVersion ||
            updated.revision !== detail.handoff.revision ||
            updated.updatedAt !== detail.handoff.updatedAt ||
            handoffRowIsNewer(updated, detail.handoff))
        ) {
          detail = {...detail, stale: true};
        }
      }
      this.publish({
        failure: undefined,
        error: undefined,
        notice: superseded
          ? "newUpdates"
          : (this.state.notice === "newUpdates" ? undefined : this.state.notice),
        list: {
          status: rows.length ? "ready" : "empty",
          rows,
          nextCursor: outcome.value.nextCursor,
          pages: 0,
          loadingMore: false,
          stale: superseded,
          observedAt: observedAt ?? new Date(this.timers.now()).toISOString(),
          error: undefined,
        },
        ...(detail ? {detail} : {}),
      });
      return;
    }
    const status = listFailureStatus(outcome.failure);
    this.publish({
      ...(status === "denied" || status === "incompatible" ? {failure: status, error: outcome.errorMeta} : {}),
      list: {
        ...this.state.list,
        status,
        loadingMore: false,
        stale: this.state.list.rows.length > 0,
        error: outcome.errorMeta,
      },
    });
  }

  private async loadDetail(id: string, generation: number): Promise<Handoff | undefined> {
    const controller = new AbortController();
    this.detailReads = controller;
    const signal = controller.signal;
    // Strictly metadata reads only: NEVER call handoff.content automatically.
    const [handoffOut, artifactOut, noteOut, eventsOut] = await Promise.all([
      this.deps.client.getHandoff(id, signal).catch((): HandoffOutcome<Handoff> => ({ok: false, failure: "unavailable", code: "", status: 0})),
      this.deps.client.getArtifact(id, signal).catch((): HandoffOutcome<HandoffArtifact | null> => ({ok: false, failure: "unavailable", code: "", status: 0})),
      this.deps.client.getReviewNote(id, signal).catch((): HandoffOutcome<HandoffReviewNote | null> => ({ok: false, failure: "unavailable", code: "", status: 0})),
      this.deps.client.getEvents(id, signal).catch((): HandoffOutcome<HandoffEvent[]> => ({ok: false, failure: "unavailable", code: "", status: 0})),
    ]);
    if (signal.aborted || this.disposed || generation !== this.detailGeneration || this.state.detail?.id !== id) {
      return undefined;
    }
    if (!handoffOut.ok) {
      this.publish({
        detail: {
          ...this.state.detail,
          status: detailFailureStatus(handoffOut.failure),
          artifactMismatch: Boolean(this.state.detail.artifactMismatch) || this.unresolvedArtifactMismatch.has(id),
          reviewNoteStatus: this.state.detail.reviewNoteStatus === "loading" ? "idle" : this.state.detail.reviewNoteStatus,
          stale: true,
          refreshing: false,
          error: handoffOut.errorMeta,
        },
      });
      return undefined;
    }
    const handoff = handoffOut.value;
    const currentArtifact = handoff.currentArtifact;
    const separateArtifact = artifactOut.ok ? artifactOut.value : null;
    const rawArtifactMismatch = artifactOut.ok && artifactsDisagree(currentArtifact, separateArtifact);
    if (rawArtifactMismatch) {
      this.unresolvedArtifactMismatch.add(id);
    }
    // Never roll back a newer live Watch list row (or same-revision read receipt) on late detail completion,
    // and never overwrite list state with an artifact-mismatched detail row.
    const existingRow = this.state.list.rows.find(row => row.id === handoff.id);
    const listRowIsNewer = Boolean(existingRow && handoffRowIsNewer(existingRow, handoff));
    const reconciledArtifact = artifactOut.ok && !rawArtifactMismatch && !listRowIsNewer;
    if (reconciledArtifact) {
      this.unresolvedArtifactMismatch.delete(id);
    }
    const artifactMismatch = rawArtifactMismatch || this.unresolvedArtifactMismatch.has(id);
    const artifact: HandoffArtifact | null = artifactMismatch
      ? currentArtifact
      : currentArtifact && separateArtifact
        ? {
            id: currentArtifact.id ?? separateArtifact.id,
            sha256: currentArtifact.sha256 ?? separateArtifact.sha256,
            mimeType: separateArtifact.mimeType ?? currentArtifact.mimeType,
            sizeBytes: separateArtifact.sizeBytes ?? currentArtifact.sizeBytes,
            originalName: separateArtifact.originalName ?? currentArtifact.originalName,
            materialized: separateArtifact.materialized ?? currentArtifact.materialized,
          }
        : (currentArtifact ?? separateArtifact);
    const reviewNote = noteOut.ok ? noteOut.value : undefined;
    const reviewNoteStatus: HandoffReviewNoteStatus = noteOut.ok ? "ready" : "error";
    const reviewNoteError = noteOut.ok ? undefined : noteOut.failure;
    const reviewNoteErrorMeta = noteOut.ok ? undefined : noteOut.errorMeta;
    const events = eventsOut.ok ? eventsOut.value : this.state.detail.events;
    const listRows = listRowIsNewer || artifactMismatch
      ? this.state.list.rows
      : this.state.list.rows.map(row => row.id === handoff.id ? handoff : row);
    this.publish({
      list: {...this.state.list, rows: listRows},
      detail: {
        id,
        status: "ready",
        handoff,
        artifact,
        artifactMismatch,
        reviewNote,
        reviewNoteStatus,
        reviewNoteError,
        reviewNoteErrorMeta,
        events,
        eventsLoaded: eventsOut.ok,
        stale: listRowIsNewer || artifactMismatch,
        refreshing: false,
        error: undefined,
      },
    });
    return handoff;
  }
}
