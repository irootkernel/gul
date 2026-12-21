import {ChecksError, readChecksFrames, type ChecksClient, type ChecksInventory, type ChecksSnapshot, type ChecksWorktree} from "./checks-client";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import type {CockpitFocus} from "./platform/library-transport";

// The visible refs and focused ref must fit the Watch route's 4096-byte request limit.
export const checksWorktreePageSize = 32;
type Observation = ChecksSnapshot | {state: "resync"};
export type ChecksWatchState = {
  inventory?: ChecksInventory;
  selected: string;
  visible: ChecksWorktree[];
  observations: ReadonlyMap<string, Observation>;
  status: "loading" | "ready" | "resync" | "reattach" | "unavailable" | "incompatible";
  error?: ObservedErrorMetadata | undefined;
};
export const initialChecksWatch: ChecksWatchState = {selected: "", visible: [], observations: new Map(), status: "loading"};

export class ChecksWatch {
  private state = initialChecksWatch;
  private run: AbortController | undefined;
  private refs: string[] = [];
  private cursor = "";
  private preferredWorktree: string;
  private sendFocus: (() => void) | undefined;

  constructor(private readonly client: ChecksClient, private readonly workspace: string,
    private focusValue: CockpitFocus, private readonly update: (state: ChecksWatchState) => void, preferredWorktree = "") {
    this.preferredWorktree = preferredWorktree;
  }

  setPreferredWorktree(ref: string) {
    this.preferredWorktree = ref;
    if (ref && this.state.status === "ready") this.select(ref);
  }

  start() {
    this.cursor = "";
    this.publish({status: "loading", observations: new Map()});
    this.restart(true);
  }

  stop() { this.run?.abort(); }

  select(ref: string) {
    const {inventory, selected, status} = this.state;
    if (status !== "ready" || !inventory || ref === selected || !inventory.rows.some(row => row.ref === ref)) return;
    this.applyInventory(inventory, ref);
    this.restart(false);
  }

  focus(value: CockpitFocus) {
    this.focusValue = value;
    this.sendFocus?.();
  }

  private publish(change: Partial<ChecksWatchState>) {
    this.state = {...this.state, ...change};
    this.update(this.state);
  }

  private restart(refresh: boolean) {
    this.stop();
    this.run = new AbortController();
    const signal = this.run.signal;
    void this.follow(refresh, signal).catch(() => {
      if (!signal.aborted) this.publish({status: "unavailable"});
    });
  }

  private applyInventory(inventory: ChecksInventory, preferred: string) {
    const {rows, current} = inventory;
    if (!rows.some(row => row.ref === current)) {
      this.requireReattach();
      return;
    }
    const selected = rows.some(row => row.ref === preferred) ? preferred : current;
    const index = rows.findIndex(row => row.ref === selected);
    const offset = index - index % checksWorktreePageSize;
    const visible = rows.slice(offset, offset + checksWorktreePageSize);
    const observations = new Map([...this.state.observations].filter(([ref]) => visible.some(row => row.ref === ref)));
    this.publish({inventory, selected, visible, observations});
  }

  private requireReattach(error?: ObservedErrorMetadata) {
    this.cursor = "";
    this.publish({status: "reattach", selected: "", visible: [], observations: new Map(), error});
  }

  private async revalidate(signal: AbortSignal, recovering: boolean) {
    try {
      const inventory = await this.client.list(this.workspace, signal);
      signal.throwIfAborted();
      this.applyInventory(inventory, this.state.selected || this.preferredWorktree);
    } catch (error) {
      signal.throwIfAborted();
      const metadata = error instanceof ChecksError ? error.metadata : undefined;
      if (error instanceof ChecksError && (error.status === 409 || recovering && error.status === 403)) this.requireReattach(metadata);
      else this.publish({status: "unavailable", observations: new Map(), error: metadata});
      return false;
    }
    return this.state.selected !== "";
  }

  private beginResync(refs: string[]) {
    this.cursor = "";
    this.publish({status: "resync", observations: new Map(refs.map(ref => [ref, {state: "resync"}]))});
  }

  private async follow(refresh: boolean, signal: AbortSignal) {
    if (refresh && !await this.revalidate(signal, this.state.inventory !== undefined)) return;
    let reopenedForResync = false;
    let repairedSelection = false;
    let delay = 500;
    while (!signal.aborted && this.state.selected) {
      const {selected, visible} = this.state;
      const refs = visible.map(row => row.ref);
      if (!sameRefs(this.refs, refs)) this.cursor = "";
      this.refs = refs;
      const after = this.cursor;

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
        const response = await this.client.watch(this.workspace, selected, refs, after, this.focusValue, lifetime);
        lifetime.throwIfAborted();
        if (response.status === 409) {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          this.requireReattach(extractResponseErrorMetadata(response, "cockpit.Watch", body));
          return;
        }
        if (response.status === 400) {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          lastError = extractResponseErrorMetadata(response, "cockpit.Watch", body);
          lifetime.throwIfAborted();
          this.beginResync(refs);
          if (!await this.revalidate(signal, true)) return;
          if (repairedSelection) {
            this.publish({status: "unavailable", error: lastError});
            return;
          }
          repairedSelection = true;
          continue;
        }
        if (!response.ok || !response.body || response.headers.get("Content-Type")?.split(";")[0] !== "application/x-ndjson") {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          lastError = !response.ok ? extractResponseErrorMetadata(response, "cockpit.Watch", body) : undefined;
        } else {
          lastError = undefined;
          for await (const frame of readChecksFrames(response.body, lifetime)) {
            if (frame.type === "ready") {
              subscription = frame.subscription;
              focus();
              repairedSelection = false;
              if (this.state.status !== "resync") this.publish({status: "ready", error: undefined});
            } else if (frame.type === "incompatible") {
              this.publish({status: "incompatible", observations: new Map(), error: undefined});
              return;
            } else if (frame.type === "resync") {
              this.beginResync(refs);
              if (!await this.revalidate(signal, true)) return;
              // A cursorless stream can begin with a second resync before the baseline.
              reopen = !reopenedForResync || selected !== this.state.selected ||
                !sameRefs(refs, this.state.visible.map(row => row.ref));
              if (reopen) break;
              this.publish({status: "ready", error: undefined});
            } else if (frame.type === "snapshot" && refs.includes(frame.ref)) {
              reopenedForResync = false;
              delay = 500;
              if (frame.cursor) this.cursor = frame.cursor;
              this.publish({status: "ready", observations: new Map(this.state.observations).set(frame.ref, frame), error: undefined});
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
      const observations = new Map(this.state.observations);
      for (const [ref, row] of observations) {
        if (!("type" in row) || row.state !== "current") continue;
        observations.set(ref, {...row, state: "stale"});
      }
      this.publish({status: "unavailable", observations, error: lastError});
      await pause(delay, signal);
      delay = Math.min(delay * 2, 5000);
    }
  }
}

function sameRefs(a: string[], b: string[]) {
  return a.length === b.length && a.every(ref => b.includes(ref));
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
