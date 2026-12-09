import {object, text, type CockpitInputs, type CockpitRequest} from "./platform/library-transport";

// One queue per tab for Cockpit Invoke reads (architecture §15.2.3). Watch,
// Focus, ListWorktrees, ListWorkspaceRefs and Settings calls bypass it.
export type InvokeClass = "list" | "inspect" | "backfill" | "join";
export type QueueTimers = {schedule(run: () => void, ms: number): () => void; now(): number};
export type CockpitInvokeQueue = {
  invoke(cls: InvokeClass, input: CockpitInputs["Invoke"], signal: AbortSignal): Promise<Response>;
  /** Counts an open Watch; returns its release. */
  watchOpened(): () => void;
  stats(): {inFlight: number; maxInFlight: number; queued: number; budgetRetries: number};
};

export const invokeQueueLimit = 64;
export const budgetRetryDelays = [250, 500, 1000] as const;
const priority: readonly InvokeClass[] = ["list", "inspect", "backfill", "join"];

/** The queue refused an entry beyond its bound; callers classify it busy. */
export class InvokeQueueFull extends Error {
  constructor() { super("Cockpit Invoke queue is full"); }
}

export const defaultQueueTimers: QueueTimers = {
  schedule(run, ms) {
    const timer = setTimeout(run, ms);
    return () => clearTimeout(timer);
  },
  now: () => Date.now(),
};

type Entry = {
  cls: InvokeClass;
  input: CockpitInputs["Invoke"];
  signal: AbortSignal;
  resolve(response: Response): void;
  reject(error: unknown): void;
  retries: number;
  cancelRetry?: (() => void) | undefined;
  onAbort?: (() => void) | undefined;
};

function aborted(signal: AbortSignal) {
  return signal.reason instanceof Error ? signal.reason : new DOMException("The operation was aborted", "AbortError");
}

/** Gul's own budget refusal: 429 with a Connect body and no tool class. */
async function budgetRefusal(response: Response) {
  if (response.status !== 429) return false;
  const body = object(await response.clone().json().catch(() => null));
  return text(body?.code) === "resource_exhausted" && body?.class === undefined;
}

export function createCockpitInvokeQueue(request: CockpitRequest, timers: QueueTimers = defaultQueueTimers): CockpitInvokeQueue {
  const queues: Record<InvokeClass, Entry[]> = {list: [], inspect: [], backfill: [], join: []};
  const retrying = new Set<Entry>();
  let inFlight = 0, maxInFlight = 0, watches = 0, budgetRetries = 0;

  const queued = () => priority.reduce((sum, cls) => sum + queues[cls].length, retrying.size);
  const limit = () => watches > 0 ? 1 : 2;

  function wait(entry: Entry) {
    entry.onAbort = () => {
      const list = queues[entry.cls];
      const index = list.indexOf(entry);
      if (index >= 0) list.splice(index, 1);
      entry.cancelRetry?.();
      retrying.delete(entry);
      entry.reject(aborted(entry.signal));
    };
    entry.signal.addEventListener("abort", entry.onAbort, {once: true});
  }

  function pump() {
    while (inFlight < limit()) {
      const cls = priority.find(name => queues[name].length > 0);
      if (!cls) return;
      const entry = queues[cls].shift()!;
      if (entry.onAbort) entry.signal.removeEventListener("abort", entry.onAbort);
      void run(entry);
    }
  }

  async function run(entry: Entry) {
    inFlight++;
    maxInFlight = Math.max(maxInFlight, inFlight);
    let response: Response;
    try {
      response = await request("Invoke", entry.input, entry.signal);
      if (await budgetRefusal(response) && entry.retries < budgetRetryDelays.length && !entry.signal.aborted) {
        const delay = budgetRetryDelays[entry.retries]!;
        entry.retries++;
        budgetRetries++;
        void response.body?.cancel().catch(() => {});
        retrying.add(entry);
        wait(entry);
        entry.cancelRetry = timers.schedule(() => {
          retrying.delete(entry);
          entry.cancelRetry = undefined;
          // The retry goes to the head of its class.
          queues[entry.cls].unshift(entry);
          pump();
        }, delay);
        return;
      }
      entry.resolve(response);
    } catch (error) {
      entry.reject(error);
    } finally {
      inFlight--;
      pump();
    }
  }

  return {
    invoke(cls, input, signal) {
      return new Promise<Response>((resolve, reject) => {
        if (signal.aborted) {
          reject(aborted(signal));
          return;
        }
        if (queued() >= invokeQueueLimit) {
          reject(new InvokeQueueFull());
          return;
        }
        const entry: Entry = {cls, input, signal, resolve, reject, retries: 0};
        wait(entry);
        queues[cls].push(entry);
        pump();
      });
    },
    watchOpened() {
      watches++;
      let open = true;
      return () => {
        if (!open) return;
        open = false;
        watches--;
        pump();
      };
    },
    stats: () => ({inFlight, maxInFlight, queued: queued(), budgetRetries}),
  };
}
