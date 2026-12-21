import {useEffect, useState} from "react";
import {object, requestCorrelation, rows, text, type CockpitRequest, type CorrelationRequestInput} from "./platform/library-transport";

export type CorrelationTool = "dolgorae" | "haeryong" | "podway" | "gaori" | "mulgae" | "haepari" | "sorage" | "sanho";
export type CorrelationLinkDirection = "outgoing" | "incoming" | "anchor";
export type CorrelationLinkStatus = "resolved" | "unresolved";
export type CorrelationUnresolvedReason =
  | "not_indexed"
  | "tool_unavailable"
  | "foreign_scope"
  | "ambiguous_worktree"
  | "unsupported_surface";

export interface CorrelationLink {
  ref?: string;
  direction: CorrelationLinkDirection;
  status: CorrelationLinkStatus;
  reason?: CorrelationUnresolvedReason;
  tool?: string;
  kind?: string;
  record_id?: string;
  workspace_id?: string;
  worktree_ref?: string;
  title?: string;
  target_only?: boolean;
}

export interface CorrelationLinksResponse {
  subject_ref?: string;
  links: CorrelationLink[];
  truncated: boolean;
  observed_at: string;
}

export interface CorrelationRequest {
  workspace_id?: string | undefined;
  worktree_ref?: string | undefined;
  active_tool?: string | undefined;
  target_ref?: string | undefined;
  tool?: string | undefined;
  kind?: string | undefined;
  record_id?: string | undefined;
  is_anchor?: boolean | undefined;
}

export type CorrelationFetchResult =
  | {kind: "ok"; data: CorrelationLinksResponse}
  | {kind: "denied"}
  | {kind: "error"; status: number}
  | {kind: "aborted"};

export interface CorrelationClient {
  peek(input: CorrelationRequest | undefined): Extract<CorrelationFetchResult, {kind: "ok" | "denied"}> | undefined;
  retain(input: CorrelationRequest | undefined): () => void;
  load(input: CorrelationRequest, signal: AbortSignal, options?: {force?: boolean}): Promise<CorrelationFetchResult>;
  invalidate(input?: CorrelationRequest): void;
}

const wireContextRefPattern = /^aq:[a-z][a-z0-9]{0,31}:[a-z][a-z0-9-]{0,31}:[A-Za-z0-9][A-Za-z0-9._-]{0,186}$/;
const gitCommitStrictPattern = /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/;
const gitHash64Pattern = /^[0-9a-f]{64}$/;
const privateRefPattern = /aq:[a-z0-9-]+:(?:lock-request|lock_request|request-key|request_key|grant(?:-id)?|mutation-key|plan-token|page-token|credential|token|local-path):/i;
const credentialLeakPattern = /(?:\bbearer\s+\S|\b(?:sk-(?:proj-)?[a-z0-9_-]{12,}|gh[pousr]_[a-z0-9]+)|:\/\/[^/\s]+:[^/\s]+@)/i;
const hostPathPattern = /^(?:file:\/\/|~\/|\/|[A-Za-z]:\\|\\\\)/i;
const controlCharPattern = /[\x00-\x1f\x7f]/;
const utf8Encoder = new TextEncoder();

const validDirections = new Set<CorrelationLinkDirection>(["outgoing", "incoming", "anchor"]);
const validStatuses = new Set<CorrelationLinkStatus>(["resolved", "unresolved"]);
const validReasons = new Set<CorrelationUnresolvedReason>([
  "not_indexed",
  "tool_unavailable",
  "foreign_scope",
  "ambiguous_worktree",
  "unsupported_surface",
]);
const allowedTools = new Set<string>(["dolgorae", "haeryong", "podway", "gaori", "mulgae", "haepari", "sorage", "sanho"]);

function safeDecodePercent(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}

export function isPrivateHandleRef(raw: unknown): boolean {
  if (typeof raw !== "string") return true;
  const trimmed = raw.trim();
  if (!trimmed || controlCharPattern.test(trimmed)) return true;
  const once = safeDecodePercent(trimmed);
  const twice = safeDecodePercent(once);
  for (const candidate of [trimmed, once, twice]) {
    if (controlCharPattern.test(candidate)) return true;
    if (privateRefPattern.test(candidate)) return true;
    if (credentialLeakPattern.test(candidate)) return true;
    if (hostPathPattern.test(candidate)) return true;
  }
  return false;
}

// Wire-grammar public ref validation (matches Go contracts.ValidPublicWireContextRef):
// allows non-strict Git commit lengths (e.g. short SHAs) for GetCorrelationLinks
// so the backend can return an HTTP 200 unresolved badge instead of 400.
export function isWirePublicContextRef(raw: unknown): raw is string {
  if (typeof raw !== "string") return false;
  if (!raw || raw !== raw.trim()) return false;
  if (utf8Encoder.encode(raw).length > 256) return false;
  if (isPrivateHandleRef(raw)) return false;
  return wireContextRefPattern.test(raw);
}

// Strict public context_ref validation (mirrors Go anchors.ParseRef):
// enforces exact 40/64 lowercase hex for aq:git:commit and 64 lowercase hex for
// aq:git:repo / aq:git:worktree. Used fail-closed on Documents/Jobs filter inputs
// and router ?context_ref= parsing.
export function isStrictPublicContextRef(raw: unknown): raw is string {
  if (!isWirePublicContextRef(raw)) return false;
  if (raw.startsWith("aq:git:commit:")) {
    return gitCommitStrictPattern.test(raw.slice("aq:git:commit:".length));
  }
  if (raw.startsWith("aq:git:repo:")) {
    return gitHash64Pattern.test(raw.slice("aq:git:repo:".length));
  }
  if (raw.startsWith("aq:git:worktree:")) {
    return gitHash64Pattern.test(raw.slice("aq:git:worktree:".length));
  }
  return true;
}

// Matches Go correlation.IsAnchorRef (internal/cockpit/correlation/scope.go):
// strictly the five §7.2 anchor forms.
export function isAnchorContextRef(raw: unknown): raw is string {
  if (!isWirePublicContextRef(raw)) return false;
  return raw.startsWith("aq:git:commit:") ||
    raw.startsWith("aq:git:repo:") ||
    raw.startsWith("aq:git:worktree:") ||
    raw.startsWith("aq:aquarium:epic:") ||
    raw.startsWith("aq:aquarium:task:");
}

export function isStrictGitCommitSha(raw: unknown): raw is string {
  return typeof raw === "string" && gitCommitStrictPattern.test(raw);
}

function isSafeScalar(raw: unknown, maxBytes = 256): raw is string {
  if (typeof raw !== "string") return false;
  const trimmed = raw.trim();
  if (!trimmed || trimmed !== raw) return false;
  if (utf8Encoder.encode(trimmed).length > maxBytes) return false;
  return !isPrivateHandleRef(trimmed);
}

export function normalizeCorrelationRequest(input: CorrelationRequest | undefined): CorrelationRequestInput | undefined {
  if (!input) return undefined;
  const tool = text(input.tool).trim().toLowerCase();
  const kind = text(input.kind).trim().toLowerCase();
  const activeTool = text(input.active_tool).trim().toLowerCase();
  if (tool === "gaebokchi" || activeTool === "gaebokchi") return undefined;
  if (kind === "lock_request" || kind === "lock-request") return undefined;
  if (tool && !allowedTools.has(tool)) return undefined;

  const targetRef = text(input.target_ref).trim();
  const recordId = text(input.record_id).trim();
  if (!targetRef && !recordId) return undefined;
  if (targetRef && !isWirePublicContextRef(targetRef)) return undefined;
  // Matches Go validateCorrelationInput: record_id allows up to 4096 bytes for >187B Gaori R1-27 scoped runs.
  if (recordId && !isSafeScalar(recordId, 4096)) return undefined;
  if (kind && !/^[a-z][a-z0-9_-]{0,63}$/.test(kind)) return undefined;

  const workspaceId = text(input.workspace_id).trim();
  const rawWorktreeRef = text(input.worktree_ref).trim();
  if (workspaceId && !isSafeScalar(workspaceId, 256)) return undefined;
  // Backend validateCorrelationInput rejects worktree_ref != "" when workspace_id == "".
  const worktreeRef = workspaceId && rawWorktreeRef && isSafeScalar(rawWorktreeRef, 256) ? rawWorktreeRef : "";

  const out: CorrelationRequestInput = {};
  if (workspaceId) out.workspace_id = workspaceId;
  if (worktreeRef) out.worktree_ref = worktreeRef;
  if (activeTool && allowedTools.has(activeTool)) out.active_tool = activeTool;
  if (targetRef) out.target_ref = targetRef;
  if (tool) out.tool = tool;
  if (kind) out.kind = kind;
  if (recordId) out.record_id = recordId;
  if (input.is_anchor === true) out.is_anchor = true;
  return out;
}

export function canonicalCorrelationKey(input: CorrelationRequest | undefined): string {
  const normalized = normalizeCorrelationRequest(input);
  if (!normalized) return "";
  return JSON.stringify([
    normalized.workspace_id ?? "",
    normalized.worktree_ref ?? "",
    normalized.active_tool ?? "",
    normalized.target_ref ?? "",
    normalized.tool ?? "",
    normalized.kind ?? "",
    normalized.record_id ?? "",
    normalized.is_anchor === true,
  ]);
}

function sanitizeLink(raw: Record<string, unknown>): CorrelationLink | undefined {
  const direction = text(raw.direction) as CorrelationLinkDirection;
  const status = text(raw.status) as CorrelationLinkStatus;
  if (!validDirections.has(direction) || !validStatuses.has(status)) return undefined;

  const tool = text(raw.tool).trim().toLowerCase();
  const kind = text(raw.kind).trim().toLowerCase();
  if (tool === "gaebokchi" || kind === "lock_request" || kind === "lock-request") return undefined;
  if (tool && !allowedTools.has(tool)) return undefined;

  const ref = text(raw.ref).trim();
  if (ref && !isWirePublicContextRef(ref)) return undefined;

  const recordId = text(raw.record_id).trim();
  if (recordId && !isSafeScalar(recordId, 4096)) return undefined;
  const workspaceId = text(raw.workspace_id).trim();
  if (workspaceId && !isSafeScalar(workspaceId, 256)) return undefined;
  const worktreeRef = text(raw.worktree_ref).trim();
  if (worktreeRef && !isSafeScalar(worktreeRef, 256)) return undefined;

  const reasonRaw = text(raw.reason).trim() as CorrelationUnresolvedReason;
  const reason = reasonRaw && validReasons.has(reasonRaw) ? reasonRaw : undefined;
  const titleRaw = text(raw.title);
  const title = titleRaw && !isPrivateHandleRef(titleRaw) ? titleRaw : undefined;

  if (status === "unresolved" && !ref && !recordId) return undefined;

  const out: CorrelationLink = {direction, status};
  if (ref) out.ref = ref;
  if (reason) out.reason = reason;
  if (tool) out.tool = tool;
  if (kind) out.kind = kind;
  if (recordId) out.record_id = recordId;
  if (workspaceId) out.workspace_id = workspaceId;
  if (worktreeRef) out.worktree_ref = worktreeRef;
  if (title) out.title = title;
  if (raw.target_only === true) out.target_only = true;
  return out;
}

function parseResponse(body: unknown): CorrelationLinksResponse | undefined {
  const root = object(body);
  if (!root) return undefined;
  const subjectRef = text(root.subject_ref).trim();
  if (subjectRef && !isWirePublicContextRef(subjectRef)) return undefined;
  const links: CorrelationLink[] = [];
  for (const row of rows(root.links)) {
    const clean = sanitizeLink(row);
    if (clean) links.push(clean);
  }
  return {
    ...(subjectRef ? {subject_ref: subjectRef} : {}),
    links,
    truncated: root.truncated === true,
    observed_at: text(root.observed_at),
  };
}

type MemoEntry = Extract<CorrelationFetchResult, {kind: "ok" | "denied"}>;
type InFlightEntry = {
  controller: AbortController;
  refs: number;
  settled: boolean;
  promise: Promise<Exclude<CorrelationFetchResult, {kind: "aborted"}>>;
};

const maxMemoEntries = 256;

export function createCorrelationClient(cockpit: CockpitRequest): CorrelationClient {
  const memo = new Map<string, MemoEntry>();
  const activeRefs = new Map<string, number>();
  const inFlight = new Map<string, InFlightEntry>();

  function setMemo(key: string, entry: MemoEntry) {
    if ((activeRefs.get(key) ?? 0) <= 0) return;
    memo.delete(key);
    memo.set(key, entry);
    if (memo.size > maxMemoEntries) {
      const oldest = memo.keys().next().value;
      if (oldest !== undefined) memo.delete(oldest);
    }
  }

  return {
    peek(input) {
      const key = canonicalCorrelationKey(input);
      if (!key) return undefined;
      return memo.get(key);
    },
    retain(input) {
      const key = canonicalCorrelationKey(input);
      if (!key) return () => {};
      activeRefs.set(key, (activeRefs.get(key) ?? 0) + 1);
      let released = false;
      return () => {
        if (released) return;
        released = true;
        const next = (activeRefs.get(key) ?? 0) - 1;
        if (next > 0) {
          activeRefs.set(key, next);
          return;
        }
        activeRefs.delete(key);
        // Evict on microtask so same-commit remounts (e.g. Workflows revision ticks)
        // retain the selection-scoped memo while genuine deselect -> re-select evicts it.
        queueMicrotask(() => {
          if ((activeRefs.get(key) ?? 0) <= 0) memo.delete(key);
        });
      };
    },
    invalidate(input) {
      if (!input) {
        memo.clear();
        return;
      }
      const key = canonicalCorrelationKey(input);
      if (key) memo.delete(key);
    },
    async load(input, signal, options) {
      const normalized = normalizeCorrelationRequest(input);
      if (!normalized) return {kind: "ok", data: {links: [], truncated: false, observed_at: ""}};
      if (signal.aborted) return {kind: "aborted"};
      const key = canonicalCorrelationKey(normalized);
      if (options?.force) {
        memo.delete(key);
      } else if ((activeRefs.get(key) ?? 0) > 0) {
        const cached = memo.get(key);
        if (cached) return cached;
      }

      let entry = inFlight.get(key);
      if (!entry) {
        const controller = new AbortController();
        const created: InFlightEntry = {
          controller,
          refs: 0,
          settled: false,
          promise: null as unknown as Promise<Exclude<CorrelationFetchResult, {kind: "aborted"}>>,
        };
        created.promise = (async (): Promise<Exclude<CorrelationFetchResult, {kind: "aborted"}>> => {
          try {
            const response = await requestCorrelation(cockpit, normalized, controller.signal);
            if (response.status === 403) {
              const denied: MemoEntry = {kind: "denied"};
              setMemo(key, denied);
              return denied;
            }
            if (!response.ok) return {kind: "error", status: response.status};
            const body = await response.json().catch(() => null);
            const data = parseResponse(body);
            if (!data) return {kind: "error", status: 502};
            const ok: MemoEntry = {kind: "ok", data};
            setMemo(key, ok);
            return ok;
          } catch (error) {
            if (controller.signal.aborted || (error instanceof Error && error.name === "AbortError")) {
              return {kind: "error", status: 0};
            }
            return {kind: "error", status: 0};
          } finally {
            created.settled = true;
            if (inFlight.get(key) === created) inFlight.delete(key);
          }
        })();
        entry = created;
        inFlight.set(key, entry);
      }

      entry.refs += 1;
      let released = false;
      const release = () => {
        if (released) return;
        released = true;
        entry!.refs -= 1;
        if (!entry!.settled && entry!.refs <= 0) {
          if (inFlight.get(key) === entry) inFlight.delete(key);
          entry!.controller.abort();
        }
      };

      const abortedPromise = new Promise<CorrelationFetchResult>(resolve => {
        const onAbort = () => {
          release();
          resolve({kind: "aborted"});
        };
        if (signal.aborted) {
          onAbort();
          return;
        }
        signal.addEventListener("abort", onAbort, {once: true});
        void entry!.promise.finally(() => {
          signal.removeEventListener("abort", onAbort);
        });
      });

      const outcome = await Promise.race([
        entry.promise.then(result => (signal.aborted ? {kind: "aborted"} as const : result)),
        abortedPromise,
      ]);
      release();
      return outcome;
    },
  };
}

export type CorrelationHookState =
  | {status: "idle"; data?: undefined; retry?: undefined}
  | {status: "loading"; data?: undefined; retry?: undefined}
  | {status: "ready"; data: CorrelationLinksResponse; retry: () => void}
  | {status: "denied"; data?: undefined; retry?: undefined}
  | {status: "error"; data?: undefined; retry: () => void};

export function useCorrelationLinks(
  client: CorrelationClient | undefined,
  request: CorrelationRequest | undefined,
  enabled: boolean,
): CorrelationHookState {
  const normalized = enabled && client ? normalizeCorrelationRequest(request) : undefined;
  const key = normalized ? canonicalCorrelationKey(normalized) : "";
  const cached = key && client ? client.peek(normalized) : undefined;
  const [retryState, setRetryState] = useState<{key: string; count: number}>({key: "", count: 0});
  const retryCount = retryState.key === key ? retryState.count : 0;
  const [state, setState] = useState<{key: string; result?: Exclude<CorrelationFetchResult, {kind: "aborted"}>}>(() =>
    cached && key ? {key, result: cached} : {key: ""},
  );

  useEffect(() => {
    if (!client || !normalized || !key) {
      setState(prev => prev.key === "" ? prev : {key: ""});
      return;
    }
    const release = client.retain(normalized);
    if (retryCount === 0) {
      const hit = client.peek(normalized);
      if (hit) {
        setState(prev => prev.key === key && prev.result === hit ? prev : {key, result: hit});
        return () => { release(); };
      }
    }
    const controller = new AbortController();
    void client.load(normalized, controller.signal, {force: retryCount > 0}).then(result => {
      if (controller.signal.aborted || result.kind === "aborted") return;
      setState({key, result});
    });
    return () => {
      controller.abort();
      release();
    };
  }, [client, key, retryCount]);

  const retry = () => setRetryState(prev => ({key, count: prev.key === key ? prev.count + 1 : 1}));

  if (!client || !normalized || !key) return {status: "idle"};
  const effective = state.key === key ? state.result : cached;
  if (!effective) return {status: "loading"};
  if (effective.kind === "denied") return {status: "denied"};
  if (effective.kind === "error") return {status: "error", retry};
  return {status: "ready", data: effective.data, retry};
}
