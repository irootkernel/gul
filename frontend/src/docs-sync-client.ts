import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {cockpitObservedAt, object, readCockpitLines, text, type CockpitFocus, type CockpitRequest, type SanhoRead} from "./platform/library-transport";

export type DocsSyncResult = {state: "empty"} | {state: "current"; data: Record<string, unknown>; observed_at: string};
export type DocsWorktree = {ref: string; branch: string; head: string; detached: boolean; primary: boolean};
export type DocsInventory = {current: string; rows: DocsWorktree[]};
export type DocsSyncSnapshot = {
  type: "snapshot";
  ref: string;
  state: string;
  observed_at: string;
  data: Record<string, unknown> | undefined;
  errorCode: string;
  cursor: string;
};
export type DocsSyncFrame = DocsSyncSnapshot | {type: "ready"; subscription: string} | {type: "resync" | "incompatible"};

const worktreeRef = /^aq:git:worktree:[a-f0-9]{64}$/;
export const docsLogLimit = 50;

export class DocsSyncError extends Error {
  constructor(readonly status: number, readonly code = "", readonly action = "", readonly metadata?: ObservedErrorMetadata) { super("Sanho read unavailable"); }
}

async function readResponse(response: Response, opName: string, signal: AbortSignal) {
  const value = object(await response.json().catch(() => null));
  signal.throwIfAborted();
  if (!response.ok) throw new DocsSyncError(response.status, text(value?.code), text(value?.class), extractResponseErrorMetadata(response, opName, value));
  return value;
}

export async function* readDocsSyncFrames(body: ReadableStream<Uint8Array>, signal: AbortSignal): AsyncGenerator<DocsSyncFrame> {
  for await (const line of readCockpitLines(body, signal)) {
    const value = object(JSON.parse(line));
    if (value?.type === "ready" && /^[A-Za-z0-9_.-]{1,128}$/.test(text(value.subscription))) {
      yield {type: "ready", subscription: text(value.subscription)};
      continue;
    }
    if (value?.tool !== "sanho") continue;
    if (value.type === "resync" || value.type === "incompatible") {
      yield {type: value.type};
      continue;
    }
    if (value.type !== "snapshot" || value.source !== "sanho.status" || !worktreeRef.test(text(value.worktree_ref))) continue;
    const error = object(value.error);
    const observedAt = text(value.observed_at);
    yield {
      type: "snapshot",
      ref: text(value.worktree_ref),
      state: text(value.state) || text(error?.class),
      observed_at: cockpitObservedAt(observedAt) ? observedAt : "",
      data: object(value.data),
      errorCode: text(error?.code),
      cursor: text(value.cursor),
    };
  }
}

export function createDocsSyncClient(request: CockpitRequest) {
  return {
    async list(workspace: string, signal: AbortSignal): Promise<DocsInventory> {
      signal.throwIfAborted();
      const data = await readResponse(await request("ListWorktrees", {tool: "sanho", workspace}, signal), "sanho.listWorktrees", signal);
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
      const value = await readResponse(await request("Invoke", {...target, ...read}, signal), `sanho.${read.operation}`, signal);
      if (value?.state === "empty") return {state: "empty"};
      const data = object(value?.data);
      if (!data || !cockpitObservedAt(value?.observed_at)) throw new DocsSyncError(0);
      return {state: "current", data, observed_at: value.observed_at};
    },

    watch(workspace: string, selected: string, refs: string[], after: string, focus: CockpitFocus, signal: AbortSignal) {
      return request("Watch", {
        tool: "sanho", workspace, review: "", worktree_ref: selected, worktree_refs: refs, focus,
        ...(after ? {after} : {}),
      }, signal);
    },

    async focus(subscription: string, focus: CockpitFocus, signal: AbortSignal) {
      const response = await request("Focus", {subscription, focus}, signal);
      signal.throwIfAborted();
      if (!response.ok) {
        const value = object(await response.json().catch(() => null));
        throw new DocsSyncError(response.status, text(value?.code), text(value?.class), extractResponseErrorMetadata(response, "sanho.focus", value));
      }
    },
  };
}

export type DocsSyncClient = ReturnType<typeof createDocsSyncClient>;
