import type {CockpitFocus} from "./platform/library-transport";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {readWorkflowFrames, WorkflowError, type Snapshot, type Worktree, type WorktreeInventory, type WorkflowsClient} from "./workflows-client";

// 32 refs and the focused ref fit in the Watch route's 4096-byte JSON budget.
export const worktreePageSize = 32;
export type WorkflowObservation = Snapshot | {state: "resync"};
export type WorkflowWatchState = {
  inventory?: WorktreeInventory;
  selected: string;
  visible: Worktree[];
  observations: ReadonlyMap<string, WorkflowObservation>;
  status: "loading" | "ready" | "resync" | "reattach" | "unavailable" | "incompatible";
  error?: ObservedErrorMetadata | undefined;
};
export const initialWatchState: WorkflowWatchState = {selected: "", visible: [], observations: new Map(), status: "loading"};

export class WorkflowWatch {
  private state = initialWatchState;
  private run: AbortController | undefined;
  private cursor = "";
  private focusValue: CockpitFocus;
  private preferredWorktree: string;
  private sendFocus: (() => void) | undefined;

  constructor(private readonly client: WorkflowsClient, private readonly workspace: string,
    focus: CockpitFocus, private readonly update: (state: WorkflowWatchState) => void, preferredWorktree = "") {
    this.focusValue = focus;
    this.preferredWorktree = preferredWorktree;
  }

  setPreferredWorktree(ref: string) {
    this.preferredWorktree = ref;
    if (ref && this.state.status === "ready") this.select(ref);
  }

  start() { this.restart(true); }
  stop() { this.run?.abort(); }

  select(ref: string) {
    if (this.state.status !== "ready" || ref === this.state.selected ||
      !this.state.inventory?.rows.some(row => row.ref === ref)) return;
    this.applyInventory(this.state.inventory, ref, "ready");
    this.restart(false);
  }

  focus(value: CockpitFocus) {
    if (this.focusValue === value) return;
    this.focusValue = value;
    this.sendFocus?.();
  }

  private publish(change: Partial<WorkflowWatchState>) {
    this.state = {...this.state, ...change};
    this.update(this.state);
  }

  private restart(refresh: boolean) {
    this.stop();
    this.run = new AbortController();
    const signal = this.run.signal;
    void this.follow(refresh, signal).catch(error => {
      if (signal.aborted || error instanceof Error && error.name === "AbortError") return;
      this.publish({status: "unavailable"});
    });
  }

  private applyInventory(inventory: WorktreeInventory, preferred: string, status: WorkflowWatchState["status"]) {
    const {rows, current} = inventory;
    // A missing attachment checkout cannot authorize a sibling Watch or read.
    const attached = rows.some(row => row.ref === current);
    const selected = attached ? (rows.some(row => row.ref === preferred) ? preferred : current) : "";
    const offset = worktreePageSize * Math.floor(rows.findIndex(row => row.ref === selected) / worktreePageSize);
    const visible = selected ? rows.slice(offset, offset + worktreePageSize) : [];
    const observations = new Map(this.state.observations);
    for (const ref of observations.keys()) if (!visible.some(row => row.ref === ref)) observations.delete(ref);
    this.publish({inventory, selected, visible, observations, status: attached ? status : "reattach"});
  }

  private async revalidate(signal: AbortSignal, recovering: boolean) {
    try {
      const inventory = await this.client.list(this.workspace, signal);
      signal.throwIfAborted();
      this.applyInventory(inventory, this.state.selected || this.preferredWorktree, this.state.status);
    } catch (error) {
      if (signal.aborted || error instanceof Error && error.name === "AbortError") throw error;
      // The ListWorktrees boundary masks attachment loss as denied. During
      // recovery a denied inventory has withdrawn the previous attachment.
      const reattach = this.state.status === "reattach" || error instanceof WorkflowError &&
        (error.status === 409 || recovering && error.status === 403);
      const metadata = error instanceof WorkflowError ? error.metadata : undefined;
      this.publish({status: reattach ? "reattach" : "unavailable", observations: new Map(), error: metadata});
      return false;
    }
    return this.state.selected !== "";
  }

  private resync(refs: string[], status: "resync" | "reattach" = "resync") {
    const observations = new Map(this.state.observations);
    for (const ref of refs) observations.set(ref, {state: "resync"});
    this.publish({observations, status});
  }

  private async follow(refresh: boolean, signal: AbortSignal) {
    if (refresh) {
      const recovering = this.state.inventory !== undefined;
      if (recovering) this.resync(this.state.visible.map(row => row.ref));
      if (!await this.revalidate(signal, recovering)) return;
    }
    let openedAfterResync = false;
    let conflicts = 0;
    let delay = 500;
    while (!signal.aborted && this.state.selected) {
      const {selected, visible} = this.state;
      const refs = visible.map(row => row.ref);
      const stream = new AbortController();
      const lifetime = AbortSignal.any([signal, stream.signal]);
      let reopen = false;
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
      let lastError: ObservedErrorMetadata | undefined;
      try {
        const response = await this.client.watch(this.workspace, selected, refs, this.cursor, this.focusValue, lifetime);
        lifetime.throwIfAborted();
        if (response.status === 409 || response.status === 400) {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          lastError = extractResponseErrorMetadata(response, "cockpit.Watch", body);
          this.resync(refs, response.status === 409 ? "reattach" : "resync");
          if (!await this.revalidate(signal, true)) return;
          if (++conflicts > 1) {
            this.publish({status: response.status === 409 ? "reattach" : "unavailable", error: lastError});
            return;
          }
          reopen = true;
        } else if (response.ok && response.body && response.headers.get("Content-Type")?.split(";")[0] === "application/x-ndjson") {
          conflicts = 0;
          lastError = undefined;
          for await (const frame of readWorkflowFrames(response.body, lifetime)) {
            switch (frame.type) {
              case "ready":
                subscription = frame.subscription;
                focus();
                this.publish({status: "ready", error: undefined});
                break;
              case "resync": {
                this.resync(refs);
                this.cursor = "";
                if (!await this.revalidate(signal, true)) return;
                // A fresh cursorless stream can repeat the broker's resync
                // before its baseline. Revalidate it and consume that baseline
                // in place if the subscription still matches the inventory.
                const unchanged = selected === this.state.selected &&
                  this.state.visible.length === refs.length && this.state.visible.every((row, i) => row.ref === refs[i]);
                reopen = !openedAfterResync || !unchanged;
                openedAfterResync = false;
                break;
              }
              case "incompatible":
                this.publish({status: "incompatible", observations: new Map(), error: undefined});
                break;
              case "snapshot":
                if (!refs.includes(frame.ref)) break;
                openedAfterResync = false;
                delay = 500;
                if (frame.cursor) this.cursor = frame.cursor;
                this.publish({status: "ready", observations: new Map(this.state.observations).set(frame.ref, frame), error: undefined});
                break;
            }
            if (reopen) {
              openedAfterResync = true;
              break;
            }
          }
        } else {
          const body = response.headers.get("Content-Type")?.includes("json")
            ? await response.json().catch(() => null)
            : null;
          if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
          lastError = !response.ok ? extractResponseErrorMetadata(response, "cockpit.Watch", body) : undefined;
          if (response.status === 403) {
            this.resync(refs);
            if (await this.revalidate(signal, true)) this.publish({status: "unavailable", error: lastError});
            return;
          }
        }
      } catch (error) {
        if (signal.aborted || error instanceof Error && error.name === "AbortError") return;
      } finally {
        stream.abort();
        if (this.sendFocus === focus) this.sendFocus = undefined;
      }
      if (reopen) continue;
      this.publish({status: "unavailable", error: lastError, observations: new Map(
        [...this.state.observations].map(([ref, row]) => [ref, "type" in row && row.data ? {...row, state: "stale"} : row]),
      )});
      await pause(delay, signal);
      delay = Math.min(delay * 2, 5000);
    }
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
