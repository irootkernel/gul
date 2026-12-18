import {readDocsSyncFrames, type DocsSyncClient, type DocsSyncSnapshot} from "./docs-sync-client";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import type {CockpitFocus} from "./platform/library-transport";

// The visible refs and focused ref must fit the Watch route's 4096-byte request limit.
export const docsSyncWorktreePageSize = 32;

let docsSyncArrivalSeq = 0;

export function nextDocsSyncSeq(): number {
  return ++docsSyncArrivalSeq;
}

export type DocsSyncPollEntry = (DocsSyncSnapshot | {state: "resync"}) & {receivedSeq?: number | undefined};

export type DocsSyncWatchState = {
  observations: ReadonlyMap<string, DocsSyncPollEntry>;
  status: "idle" | "ready" | "resync" | "unavailable" | "incompatible";
  error?: ObservedErrorMetadata | undefined;
};

export const initialDocsSyncWatch: DocsSyncWatchState = {observations: new Map(), status: "idle"};

export class DocsSyncWatch {
  private state: DocsSyncWatchState;
  private run: AbortController | undefined;
  private cursor = "";
  private sendFocus: (() => void) | undefined;

  constructor(
    private readonly client: DocsSyncClient,
    private readonly workspace: string,
    private readonly selected: string,
    private readonly refs: string[],
    private focusValue: CockpitFocus,
    private readonly update: (state: DocsSyncWatchState) => void,
    private readonly onRevalidate?: () => void,
    initialObservations?: ReadonlyMap<string, DocsSyncPollEntry>,
  ) {
    const seeded = new Map<string, DocsSyncPollEntry>();
    if (initialObservations) {
      for (const ref of refs) {
        const prior = initialObservations.get(ref);
        if (prior) seeded.set(ref, prior);
      }
    }
    this.state = {status: "idle", observations: seeded};
  }

  start() {
    this.stop();
    if (!this.selected || this.refs.length === 0) return;
    this.run = new AbortController();
    const signal = this.run.signal;
    void this.follow(signal).catch(() => {
      if (!signal.aborted) this.publish({status: "unavailable"});
    });
  }

  stop() {
    this.run?.abort();
    this.run = undefined;
  }

  focus(value: CockpitFocus) {
    if (this.focusValue === value) return;
    this.focusValue = value;
    this.sendFocus?.();
  }

  private publish(change: Partial<DocsSyncWatchState>) {
    this.state = {...this.state, ...change};
    this.update(this.state);
  }

  private async follow(signal: AbortSignal) {
    let delay = 500;
    let reopenedForResync = false;
    while (!signal.aborted) {
      const stream = new AbortController();
      const lifetime = AbortSignal.any([signal, stream.signal]);
      let subscription = "";
      let sent: CockpitFocus | undefined;
      let sending = false;
      const focus = () => {
        if (!subscription || sending || lifetime.aborted || sent === this.focusValue) return;
        sending = true;
        sent = this.focusValue;
        void this.client.focus(subscription, sent, lifetime).catch(() => {}).finally(() => {
          sending = false;
          focus();
        });
      };
      this.sendFocus = focus;
      let reopen = false;
      let lastError: ObservedErrorMetadata | undefined;
      try {
        const response = await this.client.watch(this.workspace, this.selected, this.refs, this.cursor, this.focusValue, lifetime);
        lifetime.throwIfAborted();
        if (response.status === 400 || response.status === 409) {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          lastError = extractResponseErrorMetadata(response, "cockpit.Watch", body);
          this.cursor = "";
          this.onRevalidate?.();
          if (response.status === 409) {
            this.publish({status: "incompatible", observations: new Map(), error: lastError});
          } else {
            this.publish({status: "unavailable", observations: this.staleObservations(), error: lastError});
          }
          return;
        }
        if (!response.ok || !response.body || response.headers.get("Content-Type")?.split(";")[0] !== "application/x-ndjson") {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          lastError = !response.ok ? extractResponseErrorMetadata(response, "cockpit.Watch", body) : undefined;
          if (response.status === 503 && this.state.status !== "unavailable") {
            this.onRevalidate?.();
          }
        } else {
          lastError = undefined;
          for await (const frame of readDocsSyncFrames(response.body, lifetime)) {
            if (frame.type === "ready") {
              subscription = frame.subscription;
              focus();
              if (this.state.status !== "resync") this.publish({status: "ready", error: undefined});
            } else if (frame.type === "incompatible") {
              this.onRevalidate?.();
              this.publish({status: "incompatible", observations: new Map(), error: undefined});
              return;
            } else if (frame.type === "resync") {
              this.cursor = "";
              this.onRevalidate?.();
              const seq = nextDocsSyncSeq();
              this.publish({status: "resync", observations: new Map(this.refs.map(ref => [ref, {state: "resync", receivedSeq: seq}]))});
              reopen = !reopenedForResync;
              if (reopen) break;
              this.publish({status: "ready", error: undefined});
            } else if (frame.type === "snapshot" && this.refs.includes(frame.ref)) {
              reopenedForResync = false;
              delay = 500;
              if (frame.cursor) this.cursor = frame.cursor;
              const entry: DocsSyncPollEntry = {...frame, receivedSeq: nextDocsSyncSeq()};
              this.publish({status: "ready", observations: new Map(this.state.observations).set(frame.ref, entry), error: undefined});
            }
          }
        }
      } catch {
        if (signal.aborted) return;
      } finally {
        stream.abort();
        if (this.sendFocus === focus) this.sendFocus = undefined;
      }
      if (signal.aborted) return;
      reopenedForResync = reopen;
      if (reopen) continue;
      // Plain transport disconnect/retry keeps the 500ms..5s reconnect loop alive
      // without firing health refetch (which would fail during a Gul restart).
      this.publish({status: "unavailable", observations: this.staleObservations(), error: lastError});
      await pause(delay, signal);
      delay = Math.min(delay * 2, 5000);
    }
  }

  private staleObservations() {
    const observations = new Map(this.state.observations);
    for (const [ref, row] of observations) {
      if (!("type" in row) || row.state !== "current") continue;
      observations.set(ref, {...row, state: "stale", receivedSeq: nextDocsSyncSeq()});
    }
    return observations;
  }
}

function pause(ms: number, signal: AbortSignal) {
  return new Promise<void>(resolve => {
    const timer = setTimeout(done, ms);
    signal.addEventListener("abort", done, {once: true});
    if (signal.aborted) done();
    function done() {
      clearTimeout(timer);
      signal.removeEventListener("abort", done);
      resolve();
    }
  });
}
