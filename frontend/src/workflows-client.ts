import type {CockpitFocus, CockpitRead, CockpitRequest} from "./platform/library-transport";

export type PodwayData = Record<string, unknown>;
export const object = (value: unknown): PodwayData | undefined =>
  value && typeof value === "object" && !Array.isArray(value) ? value as PodwayData : undefined;
export const rows = (value: unknown): PodwayData[] =>
  Array.isArray(value) ? value.filter((row): row is PodwayData => object(row) !== undefined) : [];
export const text = (value: unknown): string => typeof value === "string" ? value : "";
export const integer = (value: unknown): string | undefined =>
  typeof value === "number" && Number.isSafeInteger(value) || typeof value === "string" && /^-?\d+$/.test(value) ? String(value) : undefined;

// Match complete JSON strings before numbers so digits in labels and values
// pass through unchanged. Preserve unsafe integer tokens before JSON.parse.
export function parsePodwayJSON(raw: string): unknown {
  return JSON.parse(raw.replace(/"(?:[^"\\]|\\[\s\S])*"|-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/g, token =>
    /^-?\d{16,}$/.test(token) && !Number.isSafeInteger(Number(token)) ? JSON.stringify(token) : token));
}

export type Worktree = {ref: string; branch: string; head: string; detached: boolean; primary: boolean};
export type WorktreeInventory = {workspace: string; current: string; rows: Worktree[]; localIngress: boolean};
const worktreeRef = /^aq:git:worktree:[a-f0-9]{64}$/;

export type Snapshot = {type: "snapshot"; ref: string; state: string; code: string; observedAt: string;
  data: PodwayData | undefined; observe: PodwayData | undefined; dag: PodwayData | undefined; cursor: string};
export type WatchFrame = Snapshot | {type: "ready"; subscription: string} | {type: "resync" | "incompatible"};

function watchFrame(raw: string): WatchFrame | undefined {
  const value = object(parsePodwayJSON(raw));
  if (value?.type === "ready" && typeof value.subscription === "string" && /^[a-zA-Z0-9_.-]{1,128}$/.test(value.subscription)) {
    return {type: "ready", subscription: value.subscription};
  }
  if (value?.tool !== "podway") return;
  if (value.type === "resync" || value.type === "incompatible") return {type: value.type};
  if (value.type !== "snapshot" || !worktreeRef.test(text(value.worktree_ref))) return;
  return {type: "snapshot", ref: text(value.worktree_ref), state: text(value.state), code: text(object(value.error)?.code),
    data: object(value.data), observe: object(value.observe), dag: object(value.dag),
    observedAt: text(value.observed_at), cursor: text(value.cursor)};
}

export class WorkflowError extends Error {
  constructor(readonly status: number, readonly code = "") { super("Podway read unavailable"); }
}

async function requireOK(response: Response) {
  if (!response.ok) {
    const error = object(await response.json().catch(() => null));
    throw new WorkflowError(response.status, text(error?.code));
  }
  return response;
}

export async function* readWorkflowFrames(body: ReadableStream<Uint8Array>, signal: AbortSignal) {
  const reader = body.getReader();
  const decoder = new TextDecoder("utf-8", {fatal: true});
  const cancel = () => {void reader.cancel().catch(() => {});};
  signal.addEventListener("abort", cancel, {once: true});
  let pending = "";
  // Fan-in caps the joined snapshot at 32 MiB. Allow its frame metadata.
  const limit = 33 * 1024 * 1024;
  try {
    signal.throwIfAborted();
    for (;;) {
      const {done, value} = await reader.read();
      signal.throwIfAborted();
      pending += decoder.decode(value, {stream: !done});
      let start = 0;
      let end: number;
      while ((end = pending.indexOf("\n", start)) !== -1) {
        if (end - start > limit) throw new WorkflowError(0);
        const line = pending.slice(start, end);
        start = end + 1;
        const frame = line.trim() ? watchFrame(line) : undefined;
        if (frame) yield frame;
        signal.throwIfAborted();
      }
      pending = pending.slice(start);
      if (pending.length > limit) throw new WorkflowError(0);
      if (done) {
        const frame = pending.trim() ? watchFrame(pending) : undefined;
        if (frame) yield frame;
        return;
      }
    }
  } finally {
    signal.removeEventListener("abort", cancel);
    void reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

export type WorkflowTarget = {inventory: WorktreeInventory; ref: string};

export function createWorkflowsClient(request: CockpitRequest) {
  const localInventories = new WeakSet<WorktreeInventory>();
  function canReadItem({inventory, ref}: WorkflowTarget) {
    return localInventories.has(inventory) && inventory.rows.some(row => row.ref === ref);
  }
  return {
    async list(workspace: string, signal: AbortSignal): Promise<WorktreeInventory> {
      const response = await requireOK(await request("ListWorktrees", {tool: "podway", workspace}, signal));
      const value = object(await response.json());
      signal.throwIfAborted();
      if (value?.workspace !== workspace || typeof value.current_worktree_ref !== "string" || !Array.isArray(value.worktrees)) {
        throw new WorkflowError(0);
      }
      const seen = new Set<string>();
      const inventory = rows(value.worktrees).map(row => {
        const ref = text(row.worktree_ref);
        if (!worktreeRef.test(ref) || seen.has(ref)) throw new WorkflowError(0);
        seen.add(ref);
        return {ref, branch: text(row.branch), head: text(row.head_oid), detached: row.detached === true, primary: row.primary === true};
      });
      const listed = {workspace, current: value.current_worktree_ref, rows: inventory, localIngress: value.local_ingress === true};
      if (listed.localIngress) localInventories.add(listed);
      return listed;
    },
    canReadItem,
    async invoke(target: WorkflowTarget, read: CockpitRead, signal: AbortSignal): Promise<PodwayData> {
      signal.throwIfAborted();
      if (read.operation === "history item" && !canReadItem(target)) throw new WorkflowError(403);
      const response = await requireOK(await request("Invoke", {tool: "podway", workspace: target.inventory.workspace, worktree_ref: target.ref, ...read}, signal));
      const data = object(object(parsePodwayJSON(await response.text()))?.data);
      signal.throwIfAborted();
      if (!data) throw new WorkflowError(0);
      return data;
    },
    watch(workspace: string, selected: string, refs: string[], after: string, focus: CockpitFocus, signal: AbortSignal) {
      return request("Watch", {tool: "podway", workspace, review: "", worktree_ref: selected, worktree_refs: refs, after, focus}, signal);
    },
    async focus(subscription: string, focus: CockpitFocus, signal: AbortSignal) {
      await requireOK(await request("Focus", {subscription, focus}, signal));
    },
  };
}

export type WorkflowsClient = ReturnType<typeof createWorkflowsClient>;
