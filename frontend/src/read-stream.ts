import {DeltaKind, type WatchResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";

export interface StreamState {sequence: bigint; versions: ReadonlyMap<string, bigint>}
export interface ReducedDelta {state: StreamState; sessions: string[]; resync: boolean}
export function reduceDelta(state: StreamState, delta: WatchResponse): ReducedDelta {
  const unchanged = {state, sessions: [], resync: false};
  if (delta.kind === DeltaKind.HEARTBEAT) return unchanged;
  if (delta.kind === DeltaKind.UNSPECIFIED || !(delta.kind in DeltaKind) || delta.sequence < 0n || delta.entityVersion < 0n) throw new Error("invalid stream delta");
  if (delta.kind === DeltaKind.RESYNC) return {state: {sequence: delta.sequence, versions: new Map()}, sessions: delta.sessionId ? [delta.sessionId] : [], resync: true};
  if (delta.sequence <= state.sequence) return unchanged;
  if (delta.sequence !== state.sequence + 1n) return {state: {sequence: delta.sequence, versions: new Map()}, sessions: [], resync: true};
  const key = `${delta.sessionId}:${delta.kind}`;
  const versions = new Map(state.versions);
  if ((versions.get(key) ?? 0n) >= delta.entityVersion) return {state: {...state, sequence: delta.sequence}, sessions: [], resync: false};
  versions.set(key, delta.entityVersion);
  if (versions.size > 1000) versions.delete(versions.keys().next().value!);
  return {state: {sequence: delta.sequence, versions}, sessions: [delta.sessionId], resync: false};
}

export class StreamController {
  readonly id = crypto.randomUUID();
  private stopped = false;
  private request: AbortController | undefined;
  private state: StreamState = {sequence: 0n, versions: new Map()};
  private pending = new Map<string, Set<DeltaKind>>();
  private resync = false;
  private reconnect = false;
  private frame = 0;
  private retryWake: (() => void) | undefined;
  constructor(private clients: ReadClients, private invalidate: (updates: ReadonlyMap<string, ReadonlySet<DeltaKind>>, resync: boolean, reconnect: boolean) => void, private status: (connected: boolean) => void) {}
  start() {this.stopped = false; void this.run();}
  stop() {this.stopped = true; this.request?.abort(); this.retryWake?.(); if (this.frame) cancelAnimationFrame(this.frame);}
  visible() {this.request?.abort(); this.retryWake?.();}
  private async pause(ms: number) {
    await new Promise<void>(resolve => {const timer = setTimeout(() => {this.retryWake = undefined; resolve();}, ms); this.retryWake = () => {clearTimeout(timer); this.retryWake = undefined; resolve();};});
  }
  private async run() {
    const backoff = [1000, 2000, 5000, 10000, 30000]; let failures = 0;
    let reconnecting = false;
    while (!this.stopped) {
      const request = new AbortController(); this.request = request;
      let firstFrame = true;
      let watchdog = setTimeout(() => request.abort(), 45000);
      try {
        for await (const delta of this.clients.events.watch({streamId: this.id, afterSeq: this.state.sequence}, {signal: request.signal})) {
          clearTimeout(watchdog); watchdog = setTimeout(() => request.abort(), 45000); failures = 0; this.status(true);
          if (firstFrame) {
            firstFrame = false;
            this.reconnect ||= reconnecting;
            // Settings may have changed before the initial Watch subscribed.
            if (!reconnecting) this.pending.set("", new Set([DeltaKind.HEALTH]));
          }
          const reduced = reduceDelta(this.state, delta); this.state = reduced.state;
          for (const id of reduced.sessions) {const kinds = this.pending.get(id) ?? new Set<DeltaKind>(); kinds.add(delta.kind); this.pending.set(id, kinds);} this.resync ||= reduced.resync;
          if ((this.pending.size || this.resync || this.reconnect) && !this.frame) this.frame = requestAnimationFrame(() => {this.frame = 0; this.invalidate(this.pending, this.resync, this.reconnect); this.pending.clear(); this.resync = this.reconnect = false;});
        }
      } catch { /* Cached content remains on screen while the stream reconnects. */ }
      finally {clearTimeout(watchdog); request.abort();}
      if (this.stopped) break;
      this.status(false); await this.pause(backoff[Math.min(failures++, backoff.length - 1)]!);
      reconnecting = true;
    }
  }
}
