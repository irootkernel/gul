import type {CockpitInvokeQueue, InvokeClass, QueueTimers} from "../src/cockpit-invoke-queue";
import type {CockpitInputs} from "../src/platform/library-transport";

// Shared fixtures for the Cockpit Invoke queue and Resources tests.
export const reads = ["resources.list", "jobs.list", "locks.list", "inspect", "events"];

export function fakeTimers() {
  let now = 0, seq = 0;
  const timers = new Map<number, {at: number; run: () => void}>();
  const api: QueueTimers & {advance(ms: number): Promise<void>; pending(): number[]; flush(): Promise<void>} = {
    now: () => now,
    schedule(run, ms) {
      const id = ++seq;
      timers.set(id, {at: now + ms, run});
      return () => timers.delete(id);
    },
    async advance(ms) {
      const end = now + ms;
      for (;;) {
        await api.flush();
        const next = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at || a[0] - b[0])[0];
        if (!next) break;
        timers.delete(next[0]);
        now = next[1].at;
        next[1].run();
      }
      now = end;
      await api.flush();
    },
    pending: () => [...timers.values()].map(t => t.at - now),
    async flush() { for (let i = 0; i < 20; i++) await Promise.resolve(); },
  };
  return api;
}

export const resourceDoc = {
  resource_id: "e26-local", kind: "local", availability: "available", reason: null, capacity: 2, occupancy: 1,
  config_revision: 1, availability_revision: 1, lease_generation: 2, advisory_grants: 1, advisory_queued: 1,
  idle_since: "2026-12-10T00:00:00Z",
};
export const jobDoc = (id: string, state: string, extra: Record<string, unknown> = {}) => ({
  receipt: {
    job_id: id, job_revision: 2, job_state: state, result_status: null, resource_id: "e26-local", slot: 0, verdict: null,
    resource_availability: "available", event_cursor: 6, admission: {sequence: 3, admitted_at: "2026-12-10T00:00:00Z"},
  },
  queue_position: null, suite: "unit", context_refs: [], ...extra,
});
export const lockDoc = (sequence: number, state: string, extra: Record<string, unknown> = {}) => ({
  lock_id: "lock-a", holder: `holder-${sequence}`, state, sequence, generation: 1, slot: 0, queued_at: "2026-12-10T00:00:00Z",
  queue_deadline: "2026-12-10T00:10:00Z", granted_at: state === "granted" ? "2026-12-10T00:00:01Z" : null,
  liveness_deadline: null, max_hold_deadline: null, liveness_seconds: 60, max_hold_seconds: 600, ended_at: null, reason: null,
  forced: null, context_refs: [], ...extra,
});

export function recordingQueue(respond: (input: CockpitInputs["Invoke"]) => Response | Promise<Response>) {
  const calls: {cls: InvokeClass; input: CockpitInputs["Invoke"]}[] = [];
  const queue: CockpitInvokeQueue = {
    async invoke(cls, input, signal) {
      signal.throwIfAborted();
      calls.push({cls, input});
      return respond(input);
    },
    watchOpened: () => () => {},
    stats: () => ({inFlight: 0, maxInFlight: 0, queued: 0, budgetRetries: 0}),
  };
  return {queue, calls};
}

