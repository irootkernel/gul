import type {HostIdentity, HostRequest, HostTransport} from "../library/types";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "../components/error-card";

export type CockpitFocus = "focused" | "visible" | "hidden";
type PodwayWorkspace = {tool: "podway"; workspace: string};
type GaoriWorkspace = {tool: "gaori"; workspace: string};
type SanhoWorkspace = {tool: "sanho"; workspace: string};
type SessionSelector = {SessionID: string; Archived?: true};
type DefinitionSelector = SessionSelector & {DefinitionDigest: string; ExecutionID?: string};
type GroupSelector = SessionSelector & {ExecutionID: string};
type AttemptSelector = SessionSelector & {Attempt: {BaseDigest: string; Node: string; AttemptID: string; GroupExecutionID?: string; GroupDigest?: string}};
export type PodwayReads = {
  "history dag": DefinitionSelector;
  "history attempts": DefinitionSelector;
  "history blockers": AttemptSelector;
  "history goal-revisions": SessionSelector;
  "history item": AttemptSelector & {ItemID: string};
  "group list": SessionSelector;
  "group show": GroupSelector;
  "group prior-work": GroupSelector & {DefinitionDigest: string};
  "archive list": {Cursor: string} | undefined;
  "archive show": {SessionID: string};
};
export type CockpitRead = {
  [K in keyof PodwayReads]: {operation: K; cli: PodwayReads[K]};
}[keyof PodwayReads];
export type GaoriReads = {
  "runs list": {Scope?: "standalone" | "scoped" | "all"; RunID?: string; ContextRef?: string; IncludeRunning?: boolean; Limit?: number; Cursor?: string};
  "runs show": {RunID: string; AttemptID?: string};
  "excerpt": {RunID: string; FindingID: string; AttemptID: string};
  "runs stats": {CommandID: string; Limit?: number};
  "runs estimate": {CommandID: string; ElapsedMillis: number; Limit?: number};
};
export type ChecksReads = {
  [K in keyof GaoriReads]: {operation: K; cli: GaoriReads[K]};
}[keyof GaoriReads];
type ChecksInvoke = GaoriWorkspace & (
  (Extract<ChecksReads, Record<"operation", "runs list" | "runs show" | "excerpt">> & {worktree_ref: string}) |
  (Extract<ChecksReads, Record<"operation", "runs stats" | "runs estimate">> & {worktree_ref?: never})
);
export type SanhoReads = {
  "status": never;
  "preview": never;
  "sync --inspect": never;
  "log": {Limit: number};
};
export type SanhoRead = {
  [K in keyof SanhoReads]: [SanhoReads[K]] extends [never] ? {operation: K; cli?: never} : {operation: K; cli: SanhoReads[K]};
}[keyof SanhoReads];
type SanhoInvoke = SanhoWorkspace & {worktree_ref: string} & SanhoRead;
type MulgaeReceipt = {RunID: string; PublicationReceipt: string; ProjectBinding?: string};
type MulgaePages = {Limit?: number; Cursor?: string; RequirementsLimit?: number; RequirementsCursor?: string};
type MulgaeContent = MulgaeReceipt & ({Offset?: never; ContentSHA256?: string} | {Offset: number; ContentSHA256: string});
// The closed Mulgae read inputs (architecture §15.2.4): the names of
// contracts.MulgaeReadIDs() with the clirunner.ReadParams fields each accepts.
export type MulgaeReads = {
  "runs list": {Limit?: number; Cursor?: string; ContextRef?: string};
  "status": {RunID: string};
  "inspect": MulgaeReceipt & MulgaePages & {Severity?: string};
  "findings": MulgaeReceipt & MulgaePages & {Severity: string};
  "read-finding": MulgaeContent & {FindingID: string};
  "read-report": MulgaeContent & ({Role?: string; Requirement?: never} | {Role?: never; Requirement?: string});
};
type UsageInvoke = {tool: "gaebokchi"; operation: "snapshot" | ""; workspace?: never; worktree_ref?: never; cli?: never};
// Haepari observer reads (architecture §15.2.3): one literal read per object,
// so each object names exactly one admitted operation.
export type HaepariArguments = {params?: Record<string, string>; query?: Record<string, string>};
export type HaepariInvoke =
  | {tool: "haepari"; operation: "resources.list"; arguments: HaepariArguments; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "haepari"; operation: "jobs.list"; arguments: HaepariArguments; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "haepari"; operation: "locks.list"; arguments: HaepariArguments; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "haepari"; operation: "inspect"; arguments: HaepariArguments; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "haepari"; operation: "events"; arguments: HaepariArguments; workspace?: never; worktree_ref?: never; cli?: never};
// Mulgae reads (architecture §15.2.4): one literal read per object, each
// with the MulgaeReads input of that read.
export type MulgaeInvoke =
  | {tool: "mulgae"; workspace: string; operation: "runs list"; cli: MulgaeReads["runs list"]; worktree_ref?: never; arguments?: never}
  | {tool: "mulgae"; workspace: string; operation: "status"; cli: MulgaeReads["status"]; worktree_ref?: never; arguments?: never}
  | {tool: "mulgae"; workspace: string; operation: "inspect"; cli: MulgaeReads["inspect"]; worktree_ref?: never; arguments?: never}
  | {tool: "mulgae"; workspace: string; operation: "findings"; cli: MulgaeReads["findings"]; worktree_ref?: never; arguments?: never}
  | {tool: "mulgae"; workspace: string; operation: "read-finding"; cli: MulgaeReads["read-finding"]; worktree_ref?: never; arguments?: never}
  | {tool: "mulgae"; workspace: string; operation: "read-report"; cli: MulgaeReads["read-report"]; worktree_ref?: never; arguments?: never};
// Closed union of admitted Sorage Handoff/Memo/Channel/Project/Identity Invoke operations (E28-T2/T3, E29-T2).
// Excludes compose, upload, import-path, revise, reveal, diagnostics, Channel writes/wait/ack, and admin_config.
// Browsers never send Idempotency-Mode directly; recover: true instructs Gul's router to inject replay-only.
export type SorageInvoke =
  | {tool: "sorage"; operation: "runtime.identity"; arguments?: {params?: never; query?: never; headers?: never; body?: never}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "project.list"; arguments?: {params?: never; query?: never; headers?: never; body?: never}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.list"; arguments?: {query?: Record<string, string>}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.get"; arguments: {params: {id: string}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.artifact"; arguments: {params: {id: string}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.review_note.get"; arguments: {params: {id: string}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.events"; arguments: {params: {id: string}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.accept"; arguments: {params: {id: string}; body: {expectedRevision: number; expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.decline"; arguments: {params: {id: string}; body: {reason: string; expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.pin"; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.unpin"; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.archive"; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.unarchive"; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.deletion_request"; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.deletion_approve"; confirmed: true; key: string; arguments: {params: {id: string}; body: {expectedRowVersion: number; confirm: true; confirmPinned?: string}}; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.deletion_reject"; confirmed: true; arguments: {params: {id: string}; body: {expectedRowVersion: number; reason?: string}}; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "handoff.review_note.remove"; confirmed: true; arguments: {params: {id: string}; body: {expectedRowVersion: number; confirm: true}}; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.list"; arguments: {query: Record<string, string>}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.get"; arguments: {params: {id: string}; query?: {projectId?: string}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.add"; key: string; recover?: true; arguments: {body: {projectId: string; title: string; body: string}}; confirmed?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.update"; key: string; recover?: true; arguments: {params: {id: string}; body: {expectedRowVersion: number; title?: string; body?: string}}; confirmed?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.done"; key: string; recover?: true; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.dismiss"; key: string; recover?: true; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "memo.reopen"; key: string; recover?: true; arguments: {params: {id: string}; body: {expectedRowVersion: number}}; confirmed?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "channel.list"; arguments?: {query?: Record<string, string>}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "channel.get"; arguments: {params: {channel: string}}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never}
  | {tool: "sorage"; operation: "channel.messages"; arguments: {params: {channel: string}; query?: Record<string, string>}; confirmed?: never; key?: never; recover?: never; workspace?: never; worktree_ref?: never; cli?: never};
export type SorageWatch = {tool: "sorage"; focus: CockpitFocus};
export type SorageDownload = {tool: "sorage"; operation: "handoff.content"; arguments: {params: {id: string}; headers?: {Range?: string; "If-Range"?: string}}};
type HaepariWatch = {tool: "haepari"; job?: string; focus: CockpitFocus};
type MulgaeWatch = {tool: "mulgae"; workspace: string; review?: string; focus: CockpitFocus; worktree_ref?: never; after?: never};
export type CorrelationRequestInput = {
  workspace_id?: string;
  worktree_ref?: string;
  active_tool?: string;
  target_ref?: string;
  tool?: string;
  kind?: string;
  record_id?: string;
  is_anchor?: boolean;
};
export type CockpitInputs = {
  ListWorktrees: PodwayWorkspace | GaoriWorkspace | SanhoWorkspace;
  ListWorkspaceRefs: Record<string, never>;
  GetCorrelationLinks: CorrelationRequestInput;
  Invoke: (PodwayWorkspace & {worktree_ref: string} & CockpitRead) | ChecksInvoke | SanhoInvoke | UsageInvoke | HaepariInvoke | MulgaeInvoke | SorageInvoke;
  Watch: ((PodwayWorkspace | GaoriWorkspace | SanhoWorkspace) & {review: ""; worktree_ref: string; worktree_refs: string[]; after?: string; focus: CockpitFocus}) | HaepariWatch | MulgaeWatch | SorageWatch;
  Focus: {subscription: string; focus: CockpitFocus};
  Download: SorageDownload;
};
export type CockpitRequest = <K extends keyof CockpitInputs>(operation: K, input: CockpitInputs[K], signal: AbortSignal) => Promise<Response>;

export function requestCockpit<K extends keyof CockpitInputs>(operation: K, input: CockpitInputs[K], headers: Record<string, string>, signal: AbortSignal) {
  // Full-page /cockpit/library* loads carry Referrer-Policy: no-referrer, under which
  // WebKit omits/nulls Origin for mode:"same-origin" POSTs. Using mode:"cors" on relative
  // same-origin paths keeps WebKit sending Origin + Sec-Fetch-Mode: cors (admitted by api/auth.go).
  return fetch("/gul.v2.Cockpit/" + operation, {
    method: "POST", mode: "cors", credentials: "same-origin", cache: "no-store", redirect: "error",
    headers: {"Content-Type": "application/json", ...headers}, body: JSON.stringify(input), signal,
  });
}

export function requestCorrelation(request: CockpitRequest, input: CorrelationRequestInput, signal: AbortSignal) {
  return request("GetCorrelationLinks", input, signal);
}

export const object = (value: unknown): Record<string, unknown> | undefined =>
  value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
export const rows = (value: unknown): Record<string, unknown>[] =>
  Array.isArray(value) ? value.filter((row): row is Record<string, unknown> => object(row) !== undefined) : [];
export const text = (value: unknown): string => typeof value === "string" ? value : "";
export function cockpitObservedAt(value: unknown): value is string {
  return typeof value === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(value) &&
    Number.isFinite(Date.parse(value));
}

export async function* readCockpitLines(body: ReadableStream<Uint8Array>, signal: AbortSignal) {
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
        if (end - start > limit) throw Error("Cockpit frame exceeds limit");
        const line = pending.slice(start, end);
        start = end + 1;
        if (line.trim()) yield line;
        signal.throwIfAborted();
      }
      pending = pending.slice(start);
      if (pending.length > limit) throw Error("Cockpit frame exceeds limit");
      if (done) {
        if (pending.trim()) yield pending;
        return;
      }
    }
  } finally {
    signal.removeEventListener("abort", cancel);
    cancel();
    reader.releaseLock();
  }
}

export type LibraryPanelMethod = "GetBootstrap" | "GetTrash" | "LifecyclePlan" | "GetLifecycleImpactPage" | "LifecycleCommit" |
  "NoteDeletePreview" | "DeleteNote" | "GetMutationOutcome" | "GetConfiguration" | "ConfigurationPlan" | "ConfigurationCommit" |
  "GetConfigurationOutcome" | "NativeImport" | "NativeReplaceDraft" | "NativeSave" | "CancelNativeTransfer";
export type LibraryManagerMethod = "GetProviders" | "GetPersonas" | "ListRuns" | "GetAttemptAudit" |
  "ListProposals" | "GetProposal" | "ListNotes" | "GetNote" | "AdmitRun" | "ApproveProposal" |
  "DeleteNote" | "GetOperationOutcome";
type LibraryOperation = "Console" | "ConsoleIdentity" | "ConsoleEvents" | "SaveReadingPosition" | "ReadBootstrap" | "ReadPagePosition" | "SavePagePosition" | "Download" | "Grant" | "Open" | "Renew" | "Close" | "Watch" | "Context" | "ContextStage" | `Panel${LibraryPanelMethod}` | `Manager${LibraryManagerMethod}`;
type LibraryInit = Pick<RequestInit, "signal" | "keepalive"> & {body?: Blob};
export type LibraryRequest = (operation: LibraryOperation, input: object, init?: LibraryInit) => Promise<Response>;

export function requestLibrary(operation: LibraryOperation, input: object, headers: Record<string, string>, credentials: RequestCredentials, init?: LibraryInit) {
  const {body, ...options} = init ?? {};
  const stage = operation === "ContextStage";
  const path = operation.startsWith("Panel") ? "/gul.v2.LibraryPanel/" + operation.slice(5) :
    operation.startsWith("Manager") ? "/gul.v2.LibraryManager/" + operation.slice(7) :
    operation === "Download" ? "/gul.v2.Cockpit/Download" : "/gul.v2.Library/" + operation;
  // Full-page /cockpit/library* loads (and the loopback http:// Library origin) set
  // Referrer-Policy: no-referrer, under which WebKit drops/nulls Origin on mode:"same-origin"
  // POSTs and triggers 403 in api/auth.go. Using mode:"cors" on relative same-origin paths
  // keeps WebKit sending Origin + Sec-Fetch-Mode: cors for both session and grant requests.
  return fetch(path, {
    method: "POST", mode: "cors", credentials, cache: "no-store", redirect: "error",
    headers: {"Content-Type": "application/json", ...headers,
      ...(stage ? {"X-Gul-Library-Context": encodeURIComponent(JSON.stringify(input))} : {})},
    ...(stage ? {body: body ?? null} : {body: JSON.stringify(input)}), ...options,
  });
}

const blobLimit = 16 * 1024 * 1024;

type DownloadFile = {path: string; size_bytes?: number};
type DownloadTarget =
  | {workspace: string; version_id: string}
  | {workspace: string; draft_id: string; revision: number};

export class LibraryAttachmentError extends Error {
  constructor(message: string, readonly metadata?: ObservedErrorMetadata) {
    super(message);
  }
}

async function libraryAttachment(request: LibraryRequest, target: DownloadTarget, file: DownloadFile, signal: AbortSignal) {
  const payload = "draft_id" in target
    ? {workspace: target.workspace, tool: "haeryong", operation: "get-drafts-id-file",
        arguments: {params: {id: target.draft_id}, query: {revision: String(target.revision), path: file.path}}}
    : {workspace: target.workspace, tool: "haeryong", operation: "library-file",
        arguments: {params: {id: target.version_id}, query: {path: file.path}}};
  const response = await request("Download", payload, {signal});
  const disposition = response.headers.get("Content-Disposition");
  const length = response.headers.get("Content-Length");
  const encoded = disposition && /^attachment; filename=.+; filename\*=UTF-8''([^\r\n]+)$/i.exec(disposition)?.[1];
  if (response.status !== 200 || response.headers.get("Content-Type") !== "application/octet-stream" ||
      response.headers.get("X-Content-Type-Options") !== "nosniff" || !response.body || !encoded ||
      length !== null && !/^\d+$/.test(length)) {
    const body = response.headers.get("Content-Type")?.includes("json")
      ? await response.json().catch(() => null)
      : null;
    if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
    const metadata = response.ok ? undefined : extractResponseErrorMetadata(response, "cockpit.Download", body);
    throw new LibraryAttachmentError("Library attachment unavailable", metadata);
  }
  return {body: response.body, disposition, length, name: decodeURIComponent(encoded)};
}

export async function navigateLibrarySave(request: LibraryRequest, target: DownloadTarget, file: DownloadFile, signal: AbortSignal) {
  const worker = navigator.serviceWorker?.controller;
  if (!worker || signal.aborted) return false;
  const id = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, "0")).join("");
  const {port1, port2} = new MessageChannel();
  let started = false;
  let navigated = false;
  const controller = new AbortController();
  const lifetime = AbortSignal.any([signal, controller.signal]);
  const delivered = Promise.withResolvers<boolean>();
  const acknowledged = await new Promise<boolean>(resolve => {
    const timer = setTimeout(() => finish(false), 3000);
    function finish(value: boolean) {
      clearTimeout(timer);
      signal.removeEventListener("abort", cancel);
      resolve(value);
    }
    function cancel() { finish(false); }
    signal.addEventListener("abort", cancel, {once: true});
    port1.onmessage = ({data}) => {
      if (signal.aborted) return;
      if (data === "registered" && !navigated) {
        navigated = true;
        location.assign("/_gul/library-save/" + id);
      } else if (data === "start" && navigated && !started) {
        started = true;
        finish(true);
      } else if (data === "failed" && started) {
        controller.abort();
      } else if (data === "accepted" && started) {
        delivered.resolve(true);
      }
    };
    try { worker.postMessage({type: "gul.library-save", id}, [port2]); }
    catch { finish(false); }
  });
  const failDelivery = () => delivered.resolve(false);
  let timeout: ReturnType<typeof setTimeout> | undefined;
  try {
    if (!acknowledged) {
      port1.postMessage("cancel");
      return false;
    }
    lifetime.throwIfAborted();
    lifetime.addEventListener("abort", failDelivery, {once: true});
    timeout = setTimeout(() => controller.abort(), 16000);
    const {body, disposition, length} = await libraryAttachment(request, target, file, lifetime);
    port1.postMessage({type: "attachment", body, disposition, length}, [body]);
    if (!await delivered.promise) throw Error("Library attachment unavailable");
    return true;
  } catch (error) {
    controller.abort();
    port1.postMessage("cancel");
    throw error;
  } finally {
    clearTimeout(timeout);
    lifetime.removeEventListener("abort", failDelivery);
    port1.close();
  }
}

export async function prepareLibraryBlob(request: LibraryRequest, target: DownloadTarget, file: DownloadFile, signal: AbortSignal) {
  if (file.size_bytes !== undefined && file.size_bytes > blobLimit) throw Error("library download too large");
  const {body, length, name} = await libraryAttachment(request, target, file, signal);
  const reader = body.getReader();
  const parts: BlobPart[] = [];
  let received = 0;
  try {
    const expected = length === null ? file.size_bytes : Number(length);
    if (expected === undefined || expected > blobLimit) throw Error("library download too large");
    for (;;) {
      const {done, value} = await reader.read();
      if (done) break;
      received += value.byteLength;
      if (received > blobLimit) throw Error("library download too large");
      parts.push(value.slice());
    }
    if (signal.aborted || received !== expected) throw Error("incomplete library download");
    return {url: URL.createObjectURL(new Blob(parts, {type: "application/octet-stream"})), name};
  } finally {
    await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

type ScriptHandler = { postMessage(value: unknown): void };
declare global {
  interface Window { webkit?: {messageHandlers?: Record<string, ScriptHandler>}; }
}

export function libraryNativeOpener() {
  const handler = window.webkit?.messageHandlers?.gulLibraryOpen;
  if (!handler) return undefined;
  return (value: {origin: string; grant: string; path?: string; revision?: number} | {unavailable: true}) => handler.postMessage(value);
}

export function libraryNativeAction(action: "refresh" | "logout") {
  window.webkit?.messageHandlers?.gulLibraryShell?.postMessage(action);
}

export function connectLibraryFrame(
  frame: Window,
  targetOrigin: string,
  announcement_id: string,
  binding: object,
  port: MessagePort,
  parent_origin?: string,
  session_id?: string,
  generation?: number,
) {
  frame.postMessage(
    {
      type: "host.connect",
      announcement_id,
      binding,
      ...(parent_origin !== undefined ? {parent_origin} : {}),
      ...(session_id !== undefined ? {session_id} : {}),
      ...(generation !== undefined ? {generation} : {}),
    },
    targetOrigin,
    [port],
  );
}

export function sendLibraryFrameEvent(port: MessagePort, event: object) {
  port.postMessage(event);
}

// K2 never owns cookies, the Gul session generation, or a loopback grant.
export function createLibraryTransport(request: LibraryRequest, workspace: string, lifecycle: AbortSignal,
  refresh: (event: string) => Promise<void>): HostTransport {
  async function send(input: HostRequest) {
    const signal = AbortSignal.any([lifecycle, input.signal]);
    return request("Console", {
      workspace, method: input.method, path: input.path, passive: input.passive,
      headers: Object.fromEntries(input.headers),
      ...(input.body === undefined ? {} : {body: JSON.parse(input.body as string)}),
    }, {signal});
  }

  function localError(status: number, code = "INVALID_REQUEST") {
    return Response.json({error: {code}}, {status});
  }

  return {
    async request(input) {
      if (input.body !== undefined && (typeof input.body !== "string" || input.method === "GET") ||
          input.passive && input.method !== "GET") return localError(400);
      const path = input.path.split("?")[0] ?? "";
      if (!/^\/api\/v1\/[a-z0-9/-]+$/.test(path) || path.includes("//") ||
          /(?:^|\/)annotations(?:\/|$)/.test(path) || path === "/api/v1/search") return localError(403, "DENIED");
      const headers = [...input.headers.keys()];
      const cas = (/\/(?:review|revisit|reader-preference|reading-position)$/.test(path) && input.method === "PUT") ||
        (/^\/api\/v1\/drafts\/[A-Za-z0-9_-]+\/(?:publish|reject)$/.test(path) && input.method === "POST") ||
        (/^\/api\/v1\/drafts\/[A-Za-z0-9_-]+$/.test(path) && input.method === "PATCH");
      if (headers.some(header => input.method === "GET" ||
        header !== "content-type" && header !== "idempotency-key" &&
        !(cas && (header === "if-match" || header === "if-none-match")))) return localError(400);

      if (input.method === "PUT" && path.endsWith("/reading-position")) {
        const value = parseObject(input.body);
        if (input.path === path && value && Object.keys(value).length === 4 &&
            value.page_path === null && value.page_query === "" && value.page_fragment === "" && value.opened === true) {
          return send({path: input.path, signal: input.signal, method: "GET", headers: new Headers(), passive: true});
        }
        return localError(403, "DENIED");
      }

      if (input.body !== undefined && !parseObject(input.body)) return localError(400);
      const response = await send(input);
      if (response.ok && path === "/api/v1/capabilities") {
        const envelope = await response.json();
        return Response.json({...envelope, data: {...envelope.data, features: {
          ...envelope.data.features, search: false, annotations: false, lifecycle: false, purge: false,
        }}}, {status: response.status, headers: response.headers});
      }
      if (response.status === 400 || response.status === 404) {
        const code = (await response.clone().json().catch(() => null))?.error?.code;
        if (response.status === 400 && code === "CURSOR_MISMATCH") {
          return Response.json({error: {code: "INVALID_REQUEST", details: {reason: "cursor_mismatch"}}}, {status: 400});
        }
        if (response.status === 404 && code === "METADATA_NOT_SUPPLIED") {
          return Response.json({error: {code: "NOT_FOUND", details: {reason: "metadata_not_supplied"}}}, {status: 404});
        }
      }
      return response;
    },
    async identity() {
      const response = await request("ConsoleIdentity", {workspace}, {signal: lifecycle});
      if (response.status === 401) return null;
      if (!response.ok) throw Error("Library identity unavailable");
      return (await response.json()).data as HostIdentity;
    },
    async events({cursor, signal}) {
      const controller = new AbortController();
      const combined = AbortSignal.any([lifecycle, signal, controller.signal]);
      const response = await request("ConsoleEvents", {workspace, after: cursor ?? ""}, {signal: combined});
      if (!response.ok || !response.body || !response.headers.get("Content-Type")?.startsWith("text/event-stream")) return response;
      return new Response(acknowledgeLibraryEvents(response.body, refresh, controller, combined), {
        status: response.status, headers: response.headers,
      });
    },
  };
}

function parseObject(raw: unknown) {
  if (typeof raw !== "string") return undefined;
  try {
    const value: unknown = JSON.parse(raw);
    if (value && typeof value === "object" && !Array.isArray(value)) return value as Record<string, unknown>;
  } catch {}
  return undefined;
}

// Consume one complete frame per pull. A rejected refresh ends the stream
// while K2 still holds its last acknowledged broker position.
export function acknowledgeLibraryEvents(body: ReadableStream<Uint8Array>, refresh: (type: string) => Promise<void>,
  abort: AbortController, lifetime = abort.signal): ReadableStream<Uint8Array> {
  const reader = body.getReader();
  const decoder = new TextDecoder("utf-8", {fatal:true});
  const bytes = new TextEncoder();
  let pending = "";
  const stop = () => {abort.abort(); void reader.cancel().catch(() => {});};
  return new ReadableStream({
    async pull(controller) {
      try {
        let end = pending.indexOf("\n\n");
        while (end < 0) {
          if (pending.length > 16384) throw Error("Library event exceeds limit");
          const chunk = await reader.read();
          if (chunk.done) {controller.close(); return;}
          pending += decoder.decode(chunk.value,{stream:true});
          end = pending.indexOf("\n\n");
        }
        if (end > 16384) throw Error("Library event exceeds limit");
        const frame = pending.slice(0, end + 2);
        pending = pending.slice(end + 2);
        const event = /(?:^|\n)event: (library\.invalidated|resync\.required)\n/.exec(frame)?.[1];
        if (event) await refresh(event);
        if (lifetime.aborted) throw Error("Library stream retired");
        controller.enqueue(bytes.encode(frame));
      } catch {
        stop();
        controller.close();
      }
    },
    cancel: stop,
  }, {highWaterMark: 0});
}
