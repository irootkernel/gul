import {defaultQueueTimers, type CockpitInvokeQueue, type QueueTimers} from "./cockpit-invoke-queue";
import {object, rows, text, cockpitObservedAt} from "./platform/library-transport";
import type {LockRequest} from "./resources-model";
import {toolHealthState} from "./tool-health";
import {isRepoRef, type WorkspaceRefs} from "./workspace-refs";

// The Scenario 6 interim holder join (PLAN §1.12): a lock row with no
// repository ref, held by a Mulgae run, is attributed to the Workspace whose
// newest Mulgae runs include that session and run. Failures never raise a
// Resources banner; the row then stays unattributed.
const uuidv7 = "[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
const holderPattern = new RegExp(`^mulgae:(s_${uuidv7}):(r_${uuidv7})$`);
const zeroUUID = "00000000-0000-7000-8000-000000000000";

/** The exact mirror of domain.MulgaeHolder. */
export function parseMulgaeHolder(holder: string | null): {session: string; run: string} | undefined {
  const match = holder === null ? null : holderPattern.exec(holder);
  if (!match || match[1]!.slice(2) === zeroUUID || match[2]!.slice(2) === zeroUUID) return undefined;
  return {session: match[1]!, run: match[2]!};
}

const isMulgaeRunRef = (ref: string) => ref.startsWith("aq:mulgae:run:");

/**
 * Owning project repo refs on a lock row. For Mulgae EPIC-022 locks carrying
 * `aq:mulgae:run:<id>`, only a leading `aq:git:repo:*` immediately before that
 * run ref (index 0) is the owning project ref; any `aq:git:repo:*` after the
 * run ref is related context only (e.g., on non-Git roots).
 */
export function owningLockRepoRefs(refs: readonly string[]): string[] {
  const runIndex = refs.findIndex(isMulgaeRunRef);
  if (runIndex >= 0) return runIndex === 1 && isRepoRef(refs[0]!) ? [refs[0]!] : [];
  return refs.filter(isRepoRef);
}

export const joinable = (lock: LockRequest) => (lock.state === "granted" || lock.state === "queued") &&
  owningLockRepoRefs(lock.context_refs).length === 0 && parseMulgaeHolder(lock.holder) !== undefined;

export const healthTTL = 60_000;
export const runsTTL = 30_000;
export const readDeadline = 5_000;
export const workspacesPerCycle = 16;
export const attemptsPerCycle = 64;
export const attemptsPerPair = 3;

export type JoinWorkspace = {workspaceId: string; displayName: string};
export type ToolsList = {tools: readonly {toolId: string; health: string; registration?: {enabled: boolean; workspaceIds: readonly string[]} | undefined}[]};
export type Attribution = {kind: "joined"; names: string[]} | {kind: "unattributed"};
export type HolderJoinDeps = {
  queue: CockpitInvokeQueue;
  settings: {listTools(request: {toolId: string}, options: {signal: AbortSignal}): Promise<ToolsList>};
  timers?: QueueTimers;
  update(): void;
};

type Pair = {state: string; holder: string; attempts: number; attribution?: Attribution};
type Runs = {holders: ReadonlySet<string>; observedAt: number};

const pairKey = (lock: LockRequest) => `${lock.lock_id ?? ""}\u0000${lock.sequence ?? ""}\u0000${lock.holder ?? ""}`;

async function readBody(response: Response) {
  return object(await response.json().catch(() => null));
}

export class HolderJoin {
  private readonly timers: QueueTimers;
  private pairs = new Map<string, Pair>();
  private runs = new Map<string, Runs>();
  private retryAt = new Map<string, number>();
  private denied = new Set<string>();
  private health: {at: number; usable: boolean; scope: readonly string[]} | undefined;
  private running = false;
  private controller = new AbortController();
  private workspacesKey = "";

  constructor(private readonly deps: HolderJoinDeps) {
    this.timers = deps.timers ?? defaultQueueTimers;
  }

  attribution(lock: LockRequest): Attribution {
    return this.pairs.get(pairKey(lock))?.attribution ?? {kind: "unattributed"};
  }

  /** Explicit refresh: forget denials and cached health. */
  reset() {
    this.denied.clear();
    this.health = undefined;
  }

  dispose() {
    this.controller.abort();
  }

  /**
   * Runs one join cycle after a batch. Only a newly seen pair, or an
   * unresolved pair on an invalidation-driven batch, is (re)checked.
   */
  async cycle(locks: readonly LockRequest[], observedAt: string | undefined, invalidation: boolean,
    workspaces: readonly JoinWorkspace[] | undefined, refs: WorkspaceRefs | undefined) {
    const live = new Map<string, LockRequest>();
    for (const lock of locks) if (joinable(lock)) live.set(pairKey(lock), lock);
    for (const [key, pair] of this.pairs) {
      const lock = live.get(key);
      if (!lock || lock.state !== pair.state) this.pairs.delete(key);
    }
    const due: Pair[] = [];
    for (const [key, lock] of live) {
      let pair = this.pairs.get(key);
      const fresh = !pair;
      if (!pair) this.pairs.set(key, pair = {state: lock.state!, holder: lock.holder!, attempts: 0});
      if (pair.attribution?.kind === "joined" || pair.attempts >= attemptsPerPair) continue;
      if (fresh || invalidation) due.push(pair);
    }
    if (due.length === 0 || this.running || workspaces === undefined) return;
    const listKey = workspaces.map(workspace => workspace.workspaceId).join(" ");
    if (listKey !== this.workspacesKey) {
      this.workspacesKey = listKey;
      this.denied.clear();
    }
    this.running = true;
    const signal = this.controller.signal;
    try {
      const scope = await this.mulgae(signal);
      if (signal.aborted) return;
      if (scope) await this.read(workspaces, scope, Date.parse(observedAt ?? "") || Number.NaN, signal);
      if (signal.aborted) return;
      for (const pair of due) {
        pair.attempts++;
        pair.attribution = scope ? this.match(pair.holder, workspaces, refs) : {kind: "unattributed"};
      }
      this.deps.update();
    } finally {
      this.running = false;
    }
  }

  /** Imperative Mulgae health, cached for 60 s; undefined when not usable. */
  private async mulgae(signal: AbortSignal): Promise<readonly string[] | undefined> {
    const now = this.timers.now();
    if (!this.health || now - this.health.at >= healthTTL) {
      let usable = false, scope: readonly string[] = [];
      try {
        const data = await this.deps.settings.listTools({toolId: "mulgae"}, {signal});
        usable = toolHealthState({isPending: false, isError: false, data}, "mulgae") === "usable";
        scope = data.tools.find(tool => tool.toolId === "mulgae")?.registration?.workspaceIds ?? [];
      } catch {
        if (signal.aborted) return undefined;
      }
      if (this.health && this.health.usable !== usable) this.denied.clear();
      this.health = {at: now, usable, scope};
    }
    return this.health.usable ? this.health.scope : undefined;
  }

  private async read(workspaces: readonly JoinWorkspace[], scope: readonly string[], serverNow: number, signal: AbortSignal) {
    let answered = 0, attempts = 0;
    for (const {workspaceId} of workspaces) {
      if (answered >= workspacesPerCycle || attempts >= attemptsPerCycle || signal.aborted) return;
      if (scope.length > 0 && !scope.includes(workspaceId) || this.denied.has(workspaceId)) continue;
      if ((this.retryAt.get(workspaceId) ?? 0) > this.timers.now()) {
        answered++;
        continue;
      }
      const cached = this.runs.get(workspaceId);
      // Server time against server time: T2 keeps a cache hit's FetchedAt.
      if (cached && !(serverNow - cached.observedAt >= runsTTL)) {
        answered++;
        continue;
      }
      attempts++;
      const outcome = await this.runsList(workspaceId, signal);
      if (outcome === "rows" || outcome === "cadence") answered++;
    }
  }

  private async runsList(workspace: string, signal: AbortSignal): Promise<"rows" | "cadence" | "denied" | "failed"> {
    const deadline = new AbortController();
    const cancel = this.timers.schedule(() => deadline.abort(), readDeadline);
    const both = AbortSignal.any([signal, deadline.signal]);
    try {
      const response = await this.deps.queue.invoke("join", {tool: "mulgae", workspace, operation: "runs list", cli: {Limit: 20}}, both);
      const body = await readBody(response);
      if (response.status === 429 && text(body?.code) === "mulgae_cadence") {
        const seconds = Number(response.headers.get("Retry-After"));
        this.retryAt.set(workspace, this.timers.now() + (Number.isFinite(seconds) && seconds > 0 ? seconds * 1000 : runsTTL));
        return "cadence";
      }
      if (!response.ok) {
        const action = text(body?.class);
        if (response.status === 403 || response.status === 409 || ["denied", "target_missing", "incompatible", "target_incompatible"].includes(action)) {
          this.denied.add(workspace);
          return "denied";
        }
        return "failed";
      }
      const observed = body?.observed_at;
      const data = object(body?.data);
      if (!cockpitObservedAt(observed) || !data || !Array.isArray(data.runs)) return "failed";
      const holders = new Set<string>();
      for (const run of rows(data.runs)) {
        const holder = `mulgae:${text(run.session_id)}:${text(run.run_id)}`;
        if (parseMulgaeHolder(holder)) holders.add(holder);
      }
      this.runs.set(workspace, {holders, observedAt: Date.parse(observed)});
      return "rows";
    } catch {
      return "failed";
    } finally {
      cancel();
    }
  }

  private match(holder: string, workspaces: readonly JoinWorkspace[], refs: WorkspaceRefs | undefined): Attribution {
    const matched = workspaces.filter(workspace => this.runs.get(workspace.workspaceId)?.holders.has(holder));
    if (matched.length === 1) return {kind: "joined", names: [matched[0]!.displayName]};
    if (matched.length === 0 || !refs) return {kind: "unattributed"};
    const repos = new Set(matched.map(workspace => refs.rows.find(row => row.workspace === workspace.workspaceId)?.repoRef));
    if (repos.size !== 1 || repos.has(undefined)) return {kind: "unattributed"};
    const ids = new Set(matched.map(workspace => workspace.workspaceId));
    return {kind: "joined", names: refs.rows.filter(row => ids.has(row.workspace)).map(row => row.displayName)};
  }
}
