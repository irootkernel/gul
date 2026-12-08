import {cockpitObservedAt, object, text, type CockpitRequest, type SanhoRead} from "./platform/library-transport";

export type DocsSyncResult = {state: "empty"} | {state: "current"; data: Record<string, unknown>; observed_at: string};
type DocsWorktree = {ref: string; branch: string; head: string; detached: boolean; primary: boolean};
type DocsInventory = {current: string; rows: DocsWorktree[]};
const worktreeRef = /^aq:git:worktree:[a-f0-9]{64}$/;
export const docsLogLimit = 50;

export class DocsSyncError extends Error {
  constructor(readonly status: number, readonly code = "", readonly action = "") { super("Sanho read unavailable"); }
}

async function readResponse(response: Response, signal: AbortSignal) {
  const value = object(await response.json().catch(() => null));
  signal.throwIfAborted();
  if (!response.ok) throw new DocsSyncError(response.status, text(value?.code), text(value?.class));
  return value;
}

export function createDocsSyncClient(request: CockpitRequest) {
  return {
    async list(workspace: string, signal: AbortSignal): Promise<DocsInventory> {
      signal.throwIfAborted();
      const data = await readResponse(await request("ListWorktrees", {tool: "sanho", workspace}, signal), signal);
      const current = data?.current_worktree_ref;
      if (data?.workspace !== workspace || !Array.isArray(data.worktrees) ||
          !(current === "" || typeof current === "string" && worktreeRef.test(current))) throw new DocsSyncError(0);
      const seen = new Set<string>();
      const rows = data.worktrees.map((value: unknown) => {
        const row = object(value);
        const ref = text(row?.worktree_ref);
        if (!row || !worktreeRef.test(ref) || seen.has(ref)) throw new DocsSyncError(0);
        seen.add(ref);
        return {ref, branch: text(row.branch), head: text(row.head_oid), detached: row.detached === true, primary: row.primary === true};
      });
      return {current, rows};
    },

    async invoke(workspace: string, ref: string, read: SanhoRead, signal: AbortSignal): Promise<DocsSyncResult> {
      signal.throwIfAborted();
      if (!worktreeRef.test(ref)) throw new DocsSyncError(0);
      const target = {tool: "sanho" as const, workspace, worktree_ref: ref};
      if (read.operation === "log" && (!Number.isInteger(read.cli.Limit) || read.cli.Limit < 1 || read.cli.Limit > docsLogLimit)) {
        throw new DocsSyncError(0);
      }
      const value = await readResponse(await request("Invoke", {...target, ...read}, signal), signal);
      if (value?.state === "empty") return {state: "empty"};
      const data = object(value?.data);
      if (!data || !cockpitObservedAt(value?.observed_at)) throw new DocsSyncError(0);
      return {state: "current", data, observed_at: value.observed_at};
    },
  };
}

export type DocsSyncClient = ReturnType<typeof createDocsSyncClient>;
