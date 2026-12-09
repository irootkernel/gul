import {useEffect, useRef} from "react";
import {useQuery, useQueryClient} from "@tanstack/react-query";
import {object, rows, text, cockpitObservedAt, type CockpitRequest} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";

// The caller's own Workspace → repository mapping (architecture §15.2.3, D12).
export type WorkspaceRefRow = {workspace: string; displayName: string; repoRef: string};
export type WorkspaceRefs = {rows: WorkspaceRefRow[]; unresolved: number; observedAt: string};
export type WorkspaceRefsClient = (signal: AbortSignal) => Promise<WorkspaceRefs>;

export const workspaceRefsKey = ["cockpit-workspace-refs"];
const repoPrefix = "aq:git:repo:";
const repoRef = /^aq:git:repo:[0-9a-f]{64}$/;
export const isRepoRef = (ref: string) => repoRef.test(ref);

export class WorkspaceRefsError extends Error {
  constructor(readonly status: number) { super("Workspace refs unavailable"); }
}

export function createWorkspaceRefsClient(request: CockpitRequest): WorkspaceRefsClient {
  return async signal => {
    const response = await request("ListWorkspaceRefs", {}, signal);
    if (!response.ok) {
      await response.body?.cancel().catch(() => {});
      throw new WorkspaceRefsError(response.status);
    }
    const value = object(await response.json());
    const unresolved = value?.unresolved_count;
    if (!value || !Array.isArray(value.workspaces) || typeof unresolved !== "number" || !Number.isSafeInteger(unresolved) ||
      unresolved < 0 || !cockpitObservedAt(value.observed_at)) throw new WorkspaceRefsError(0);
    const list = rows(value.workspaces).map(row => {
      const workspace = text(row.workspace), ref = text(row.repo_ref);
      if (!workspace || typeof row.display_name !== "string" || !repoRef.test(ref)) throw new WorkspaceRefsError(0);
      return {workspace, displayName: row.display_name, repoRef: ref};
    });
    if (list.length !== value.workspaces.length) throw new WorkspaceRefsError(0);
    return {rows: list, unresolved, observedAt: value.observed_at};
  };
}

export type RepoRefLabel = {kind: "mapped"; names: string[]} | {kind: "unregistered" | "unresolved"; short: string};

/**
 * Names a repository ref. "Unregistered" needs a successful response with
 * nothing unresolved; a pending, failed or missing response, or one with
 * unresolved Workspaces, leaves the ref "unresolved".
 */
export function mapRepoRef(refs: WorkspaceRefs | undefined, ref: string): RepoRefLabel {
  const names = refs?.rows.filter(row => row.repoRef === ref).map(row => row.displayName) ?? [];
  if (names.length > 0) return {kind: "mapped", names};
  const short = ref.startsWith(repoPrefix) ? ref.slice(0, repoPrefix.length + 12) + "…" : ref;
  return {kind: refs && refs.unresolved === 0 ? "unregistered" : "unresolved", short};
}

/**
 * Decides when the refs query refetches beyond mount and refresh: when the
 * observed Workspace list changes, or when the refs on screen gain a ref that
 * is neither mapped nor seen by the last completed read, at most once per
 * interval. It holds no timer, so nothing refetches on its own.
 */
export class WorkspaceRefsTrigger {
  private seen = new Set<string>();
  private last = Number.NEGATIVE_INFINITY;
  private settledKey = 0;
  private observed: unknown;
  constructor(private readonly interval = 60_000) {}

  /** A refetch started now (mount, refresh or a trigger). */
  fetched(now: number) { this.last = now; }

  /** An update of the Workspace list query; true when the list changed. */
  workspaces(data: unknown, now: number) {
    if (data === undefined || data === this.observed) return false;
    const first = this.observed === undefined;
    this.observed = data;
    if (first) return false;
    this.fetched(now);
    return true;
  }

  /**
   * One render's unknown refs. A newly completed read marks them seen; else
   * an unseen unknown ref refetches once the interval has passed.
   */
  render(settledKey: number, unknown: readonly string[], now: number) {
    if (settledKey !== this.settledKey) {
      this.settledKey = settledKey;
      for (const ref of unknown) this.seen.add(ref);
      return false;
    }
    if (now - this.last < this.interval || unknown.every(ref => this.seen.has(ref))) return false;
    // The refetch is for these refs, whether or not it completes.
    for (const ref of unknown) this.seen.add(ref);
    this.fetched(now);
    return true;
  }
}

/**
 * The shared Workspace refs query (architecture §15.2.3): staleTime Infinity
 * and no automatic refetch. It refetches on mount, on refresh and as
 * WorkspaceRefsTrigger decides. `repoRefs` is every repository ref on screen;
 * each new array re-evaluates the trigger.
 */
export function useWorkspaceRefs(clients: ReadClients, repoRefs: readonly string[], now: () => number = Date.now) {
  const client = clients.workspaceRefs;
  const query = useQuery({
    queryKey: workspaceRefsKey,
    queryFn: ({signal}) => client!(signal),
    enabled: client !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnMount: "always",
    refetchInterval: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  });
  const {refetch, data, dataUpdatedAt, errorUpdatedAt} = query;
  const trigger = useRef<WorkspaceRefsTrigger>(undefined);
  trigger.current ??= new WorkspaceRefsTrigger();
  const queryClient = useQueryClient();
  useEffect(() => {
    trigger.current!.fetched(now());
  }, [now]);
  useEffect(() => {
    trigger.current!.workspaces(queryClient.getQueryData(["workspaces"]), now());
    return queryClient.getQueryCache().subscribe(event => {
      if (event.type !== "updated" || event.query.queryKey[0] !== "workspaces" || event.query.queryKey.length !== 1) return;
      // Structural sharing keeps the reference for an unchanged list.
      if (trigger.current!.workspaces(event.query.state.data, now())) void refetch();
    });
  }, [queryClient, refetch, now]);
  useEffect(() => {
    if (client === undefined) return;
    const unknown = repoRefs.filter(ref => !data?.rows.some(row => row.repoRef === ref));
    if (trigger.current!.render(dataUpdatedAt + errorUpdatedAt, unknown, now())) void refetch();
  }, [client, data, dataUpdatedAt, errorUpdatedAt, repoRefs, refetch, now]);
  return query;
}
