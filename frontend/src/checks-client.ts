import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {object, readCockpitLines, rows, text, type ChecksReads, type CockpitFocus, type CockpitRequest} from "./platform/library-transport";

export type {GaoriReads, ChecksReads} from "./platform/library-transport";

export type ChecksData = Record<string, unknown>;
export type ChecksResult = {state: "current" | "empty"; data?: ChecksData; observed_at: string; page?: {next_cursor: string | null}};
export type ChecksWorktree = {ref: string; branch: string; head: string; detached: boolean; primary: boolean};
export type ChecksInventory = {workspace: string; repoRef: string; current: string; rows: ChecksWorktree[]};
export type ChecksTarget = {workspace: string; ref: string};
export type ChecksSnapshot = {type: "snapshot"; ref: string; state: string; observed_at: string; data: ChecksData | undefined; cursor: string};
export type ChecksFrame = ChecksSnapshot | {type: "ready"; subscription: string} | {type: "resync" | "incompatible"};

const worktreeRef = /^aq:git:worktree:[a-f0-9]{64}$/;

export class ChecksError extends Error {
  constructor(readonly status: number, readonly code = "", readonly action = "", readonly metadata?: ObservedErrorMetadata) { super("Gaori read unavailable"); }
}

async function requireOK(response: Response, opName: string) {
  if (!response.ok) {
    const error = object(await response.json().catch(() => null));
    throw new ChecksError(response.status, text(error?.code), text(error?.class), extractResponseErrorMetadata(response, opName, error));
  }
  return response;
}

export async function* readChecksFrames(body: ReadableStream<Uint8Array>, signal: AbortSignal): AsyncGenerator<ChecksFrame> {
  for await (const line of readCockpitLines(body, signal)) {
    const value = object(JSON.parse(line));
    if (value?.type === "ready" && /^[A-Za-z0-9_.-]{1,128}$/.test(text(value.subscription))) {
      yield {type: "ready", subscription: text(value.subscription)};
      continue;
    }
    if (value?.tool !== "gaori") continue;
    if (value.type === "resync" || value.type === "incompatible") {
      yield {type: value.type};
      continue;
    }
    if (value.type !== "snapshot" || value.source !== "gaori.runs" || !worktreeRef.test(text(value.worktree_ref))) continue;
    const error = object(value.error);
    yield {type: "snapshot", ref: text(value.worktree_ref), state: text(value.state) || text(error?.class),
      observed_at: text(value.observed_at), data: object(value.data), cursor: text(value.cursor)};
  }
}

export function createChecksClient(request: CockpitRequest) {
  return {
    async list(workspace: string, signal: AbortSignal): Promise<ChecksInventory> {
      const response = await requireOK(await request("ListWorktrees", {tool: "gaori", workspace}, signal), "gaori.listWorktrees");
      const data = object(await response.json());
      signal.throwIfAborted();
      if (data?.workspace !== workspace || typeof data.current_worktree_ref !== "string" || !Array.isArray(data.worktrees)) {
        throw new ChecksError(0);
      }
      const seen = new Set<string>();
      const worktrees = rows(data.worktrees).map(row => {
        const ref = text(row.worktree_ref);
        if (!worktreeRef.test(ref) || seen.has(ref)) throw new ChecksError(0);
        seen.add(ref);
        return {ref, branch: text(row.branch), head: text(row.head_oid), detached: row.detached === true, primary: row.primary === true};
      });
      return {workspace, repoRef: text(data.repo_ref), current: data.current_worktree_ref, rows: worktrees};
    },

    async invoke({workspace, ref}: ChecksTarget, read: ChecksReads, signal: AbortSignal): Promise<ChecksResult> {
      signal.throwIfAborted();
      const response = await requireOK(await request("Invoke", read.operation === "runs stats" || read.operation === "runs estimate"
        ? {tool: "gaori", workspace, ...read} : {tool: "gaori", workspace, worktree_ref: ref, ...read}, signal), `gaori.${read.operation}`);
      const value = object(await response.json());
      signal.throwIfAborted();
      const observed_at = text(value?.observed_at);
      if (value?.state === "empty") return {state: "empty", observed_at};
      const data = object(value?.data);
      if (!data) throw new ChecksError(0);
      if (read.operation === "runs list") {
        const cursor = object(value?.page)?.next_cursor;
        const skipped = data.skipped_runs;
        if (!Array.isArray(data.runs) || typeof skipped !== "number" || !Number.isInteger(skipped) || skipped < 0 ||
          !(cursor === null || typeof cursor === "string" && cursor.length > 0)) throw new ChecksError(0);
        return {state: "current", data, observed_at, page: {next_cursor: cursor}};
      }
      return {state: "current", data, observed_at};
    },

    watch(workspace: string, selected: string, refs: string[], after: string, focus: CockpitFocus, signal: AbortSignal) {
      return request("Watch", {tool: "gaori", workspace, review: "", worktree_ref: selected, worktree_refs: refs, focus,
        ...(after ? {after} : {})}, signal);
    },

    async focus(subscription: string, focus: CockpitFocus, signal: AbortSignal) {
      await requireOK(await request("Focus", {subscription, focus}, signal), "gaori.focus");
    },
  };
}

export type ChecksClient = ReturnType<typeof createChecksClient>;
