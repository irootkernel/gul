import {consoleFragment, consolePage, consolePageQuery, type LibraryLocation, type LibrarySelection} from "../read-router";
import type {LibraryRequest} from "../platform/library-transport";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "../components/error-card";
import type {
  ConsoleCAS, ConsoleJob, ConsolePage, ConsolePosition, HostIdentity, LibraryDocument, LibraryDraft, LibraryDraftHistoryItem,
  LibraryFeatures, LibraryFile, LibraryProject, LibraryReferenceItem, LibraryReviewValue, LibraryRevisitValue, LibraryVersion,
  ManagerAttemptAudit, ManagerNoteDeleteResult, ManagerNoteDetail, ManagerNoteSummaryPage, ManagerOperationOutcome,
  ManagerPersonasView, ManagerProposalApprovalResult, ManagerProposalPage, ManagerProposalView, ManagerProvidersView,
  ManagerRunAdmitResult, ManagerRunListPage,
} from "./types";
import {scrollPosition, type LibraryViewerChannel, type ScrollPosition} from "../library-viewer";

export type ReaderBootstrap = {
  page: string; policy_key: string; next_cursor?: string;
  other_host?: boolean;
  state: "ready" | "files" | "preparing" | "published" | "rejected" | "failed";
  files: {path: string; size_bytes?: number}[];
  revision?: number;
  etag?: string;
  document_id?: string;
};

export async function readLibraryBootstrap(
  request: LibraryRequest,
  pick: Pick<LibrarySelection, "workspace" | "page"> & ({document: string; version: string} | {draftId: string; revision?: number}),
  signal: AbortSignal,
  cursor?: string,
) {
  const target = "draftId" in pick
    ? {draft_id: pick.draftId, ...(pick.revision ? {revision: pick.revision} : {})}
    : {document_id: pick.document, version_id: pick.version};
  const response = await request("ReadBootstrap", {
    workspace: pick.workspace, ...target,
    ...(pick.page ? {page: pick.page} : {}), ...(cursor ? {cursor} : {}),
  }, {signal});
  if (!response.ok) {
    const body = await response.json().catch(() => undefined);
    const code = body?.code ?? "";
    throw new LibraryReadError(response.status === 429 ? "busy" :
      code === "renderer_policy_invalid" || code === "incompatible" ? "incompatible" : "unavailable", code, response.status,
      extractResponseErrorMetadata(response, "/gul.v2.Library/ReadBootstrap", body));
  }
  return await response.json() as ReaderBootstrap;
}

export class LibraryReadError extends Error {
  constructor(readonly state: "unavailable" | "incompatible" | "busy",
    readonly code: string = "", readonly status: number = 0, readonly metadata?: ObservedErrorMetadata) { super(state); }
}

async function payload<T>(response: Response, operation = "/gul.v2.Library/Console") {
  const body = await response.json().catch(() => undefined);
  if (!response.ok) {
    const code = body?.error?.code ?? "";
    const state = response.status === 429 ? "busy" : body?.error?.class === "incompatible" ? "incompatible" : "unavailable";
    throw new LibraryReadError(state, code, response.status, extractResponseErrorMetadata(response, operation, body));
  }
  if (!body?.data || typeof body.data !== "object") {
    throw new LibraryReadError("incompatible", body?.error?.code ?? "", response.status, extractResponseErrorMetadata(response, operation, body));
  }
  return {data: body.data as T, status: response.status};
}

export function createHaeryongClient(request: LibraryRequest, workspace = "", signal?: AbortSignal) {
  const init = signal ? {signal} : undefined;
  const console = <T,>(method: string, path: string, fields: object = {}) => request("Console",
    {workspace, method, path: "/api/v1" + path, passive: method === "GET", ...fields}, init).then(res => payload<T>(res, `/gul.v2.Library/Console:${method}`));
  const read = async <T,>(path: string) => (await console<T>("GET", path)).data;
  const mutate = <T,>(method: "POST" | "PATCH", path: string, body: object, key: string, etag?: string) =>
    console<T>(method, path, {body, headers: {"Content-Type": "application/json", "Idempotency-Key": key,
      ...(etag ? {"If-Match":etag} : {})}});
  return {
    read, mutate,
    identity: () => request("ConsoleIdentity", {workspace}, init).then(res => payload<HostIdentity>(res, "/gul.v2.Library/ConsoleIdentity")).then(r => r.data),
    capabilities: () => read<{library_id: string; runtime_generation?: string; features: LibraryFeatures}>("/capabilities"),
    projects: (cursor?: string | null) => read<ConsolePage<LibraryProject>>("/projects" + (cursor ? "?" + new URLSearchParams({cursor}) : "")),
    documents: (query: Record<string, string>) => {
      const qs = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== ""));
      return read<ConsolePage<LibraryDocument>>("/documents" + (qs.size ? "?" + qs : ""));
    },
    jobs: (query: Record<string, string> = {}) => {
      const qs = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== ""));
      return read<ConsolePage<ConsoleJob>>("/jobs" + (qs.size ? "?" + qs : ""));
    },
    jobDetail: (jobId: string) => read<ConsoleJob>("/jobs/" + encodeURIComponent(jobId)),
    documentDetail: (documentId: string) => read<LibraryDocument>("/documents/" + encodeURIComponent(documentId)),
    documentVersions: (documentId: string, cursor?: string | null) =>
      read<ConsolePage<LibraryVersion>>("/documents/" + encodeURIComponent(documentId) + "/versions" + (cursor ? "?" + new URLSearchParams({cursor}) : "")),
    versionDetail: (versionId: string) => read<LibraryVersion>("/versions/" + encodeURIComponent(versionId)),
    versionFiles: (versionId: string, cursor?: string | null) =>
      read<ConsolePage<LibraryFile>>("/versions/" + encodeURIComponent(versionId) + "/files" + (cursor ? "?" + new URLSearchParams({cursor}) : "")),
    versionReferences: (versionId: string, cursor?: string | null) =>
      read<ConsolePage<LibraryReferenceItem> & {counts?: Record<string, string>; materialization?: {state?: string}}>("/versions/" + encodeURIComponent(versionId) + "/references" + (cursor ? "?" + new URLSearchParams({cursor}) : "")),
    versionBacklinks: (versionId: string, cursor?: string | null) =>
      read<ConsolePage<LibraryReferenceItem> & {counts?: Record<string, string>}>("/versions/" + encodeURIComponent(versionId) + "/backlinks" + (cursor ? "?" + new URLSearchParams({cursor}) : "")),
    resolveReference: (versionId: string, referenceId: string) =>
      read<LibraryReferenceItem>("/versions/" + encodeURIComponent(versionId) + "/references/resolve?" + new URLSearchParams({reference_id: referenceId})),
    review: (versionId: string) => read<ConsoleCAS<LibraryReviewValue>>("/versions/" + encodeURIComponent(versionId) + "/review"),
    saveReview: (versionId: string, action: "start" | "complete" | "reopen" | "clear", state: "unreviewed" | "reviewing" | "reviewed", before: ConsoleCAS<LibraryReviewValue>, key: string) =>
      console<ConsoleCAS<LibraryReviewValue>>("PUT", "/versions/" + encodeURIComponent(versionId) + "/review", {
        body: {action, state},
        headers: {"Content-Type": "application/json", "Idempotency-Key": key, ...(before.exists ? {"If-Match": before.etag} : {"If-None-Match": "*"})},
      }),
    revisit: (documentId: string) => read<ConsoleCAS<LibraryRevisitValue>>("/documents/" + encodeURIComponent(documentId) + "/revisit"),
    saveRevisit: (documentId: string, flag: boolean, before: ConsoleCAS<LibraryRevisitValue>, key: string) =>
      console<ConsoleCAS<LibraryRevisitValue>>("PUT", "/documents/" + encodeURIComponent(documentId) + "/revisit", {
        body: {flag},
        headers: {"Content-Type": "application/json", "Idempotency-Key": key, ...(before.exists ? {"If-Match": before.etag} : {"If-None-Match": "*"})},
      }),
    drafts: (query: Record<string, string>) => {
      const qs = new URLSearchParams(Object.entries(query).filter(([, v]) => v !== ""));
      return read<ConsolePage<LibraryDraft>>("/drafts" + (qs.size ? "?" + qs : ""));
    },
    draftDetail: (draftId: string) => read<LibraryDraft>("/drafts/" + encodeURIComponent(draftId)),
    draftFiles: (draftId: string, revision: number, cursor?: string | null) => {
      const qs = new URLSearchParams({revision: String(revision)});
      if (cursor) qs.set("cursor", cursor);
      return read<ConsolePage<LibraryFile>>("/drafts/" + encodeURIComponent(draftId) + "/files?" + qs);
    },
    draftHistory: (draftId: string, cursor?: string | null) =>
      read<ConsolePage<LibraryDraftHistoryItem>>("/drafts/" + encodeURIComponent(draftId) + "/history" + (cursor ? "?" + new URLSearchParams({cursor}) : "")),
    publishDraft: (draftId: string, etag: string, key: string) =>
      mutate<LibraryDraft>("POST", "/drafts/" + encodeURIComponent(draftId) + "/publish", {}, key, etag),
    rejectDraft: (draftId: string, etag: string, key: string) =>
      mutate<LibraryDraft>("POST", "/drafts/" + encodeURIComponent(draftId) + "/reject", {}, key, etag),
    patchDraft: (draftId: string, body: Record<string, unknown>, etag: string, key: string) =>
      mutate<LibraryDraft>("PATCH", "/drafts/" + encodeURIComponent(draftId), body, key, etag),
    async search<T>(q: string, filters: Record<string,string>, cursor: string | null) {
      return (await console<T>("GET","/search",{search:{q,filters,cursor}})).data;
    },
    position: (version: string) => read<ConsoleCAS<ConsolePosition>>("/versions/" + version + "/reading-position"),
    savePosition(version: string, loc: LibraryLocation, before: ConsoleCAS<ConsolePosition>) {
      return request("SaveReadingPosition", {workspace, version_id: version,
        page_path: loc.page, page_query: loc.query, page_fragment: loc.fragment,
        key: crypto.randomUUID(), ...(before.exists ? {if_match: before.etag} : {if_none_match: "*"}),
      }, init).then(res => payload<ConsoleCAS<ConsolePosition>>(res, "/gul.v2.Library/SaveReadingPosition"));
    },
  };
}

export type ConsoleClient = ReturnType<typeof createHaeryongClient>;

export function samePosition(position: ConsolePosition, loc: LibraryLocation) {
  return position.opened && position.page_path === loc.page && position.page_query === loc.query && position.page_fragment === loc.fragment;
}

export function createPositionSaver(client: ConsoleClient, version: string, notice: (state: "saved" | "conflict" | "uncertain", meta?: ObservedErrorMetadata) => void) {
  let before: ConsoleCAS<ConsolePosition> | undefined;
  let pending: LibraryLocation | undefined;
  let active: Promise<void> | undefined;
  let conflict = false;
  return (loc: LibraryLocation, explicit = false) => {
    if (conflict && !explicit) return;
    if (explicit) conflict = false;
    pending = loc;
    active ??= (async () => {
      while (pending) {
        const next = pending;
        pending = undefined;
        try {
          before ??= await client.position(version);
          if (samePosition(before.value, next)) { if (explicit) notice("saved"); continue; }
          const updated = await client.savePosition(version, next, before);
          if (updated.status !== 202) { before = updated.data; notice("saved"); continue; }
          before = await client.position(version);
          if (samePosition(before.value,next)) { notice("saved"); continue; }
          conflict = true;
          pending = undefined;
          notice("uncertain");
        } catch (error) {
          const stale = error instanceof LibraryReadError && error.status === 412;
          const errorMeta = error instanceof LibraryReadError ? error.metadata : undefined;
          let readMeta: ObservedErrorMetadata | undefined;
          before = await client.position(version).catch(err => {
            readMeta = err instanceof LibraryReadError ? err.metadata : undefined;
            return undefined;
          });
          if (!stale && before && samePosition(before.value, next)) { notice("saved"); continue; }
          conflict = true;
          pending = undefined;
          notice(stale ? "conflict" : "uncertain", readMeta ?? errorMeta);
        }
      }
    })().finally(() => {active = undefined;});
    return active;
  };
}

type ScrollRecord = {exists: boolean; etag?: string; value: {
  page_query: string; page_fragment: string; position?: ScrollPosition;
}};
type ScrollTarget = {workspace: string; document_id: string; version_id: string; session_id: string; page: string};

export function resumeLibrarySelection(selection: Pick<LibrarySelection, "document" | "version" | "workspace">,
  saved: ConsolePosition): LibrarySelection | undefined {
  if (!saved.opened || !consolePage(saved.page_path) || !consolePageQuery(saved.page_query) || !consoleFragment(saved.page_fragment)) return undefined;
  const {document, version, workspace} = selection;
  return {document, version, workspace, page: saved.page_path, query: saved.page_query, fragment: saved.page_fragment, resume: true};
}

export async function trackLibraryScroll(request: LibraryRequest, channel: Pick<LibraryViewerChannel, "apply" | "snapshot">, target: ScrollTarget,
  location: () => LibraryLocation, signal: AbortSignal,
  notice: (state: "saved" | "conflict" | "uncertain", retry?: () => void, meta?: ObservedErrorMetadata) => void, resume = false) {
  const read = async () => {
    const response = await request("ReadPagePosition", target, {signal});
    if (!response.ok) {
      const body = response.headers.get("Content-Type")?.includes("json")
        ? await response.json().catch(() => null)
        : null;
      if (!response.bodyUsed) await response.body?.cancel().catch(() => {});
      throw new LibraryReadError(
        response.status === 429 ? "busy" : "unavailable",
        body?.code ?? body?.error?.code ?? "",
        response.status,
        extractResponseErrorMetadata(response, "/gul.v2.Library/ReadPagePosition", body),
      );
    }
    return await response.json() as ScrollRecord;
  };
  const same = (left: ScrollPosition, right: ScrollPosition) => left.scroll_x === right.scroll_x && left.scroll_y === right.scroll_y;
  const wait = () => new Promise<void>(resolve => {
    const timer = setTimeout(finish, 1500);
    function finish() {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      resolve();
    }
    signal.addEventListener("abort", finish, {once: true});
  });
    const explicitRetry = (state: "conflict" | "uncertain", meta?: ObservedErrorMetadata) => new Promise<boolean>(resolve => {
    if (signal.aborted) {resolve(false); return;}
    const abort = () => resolve(false);
    signal.addEventListener("abort", abort, {once: true});
    notice(state, () => {
      signal.removeEventListener("abort", abort);
      resolve(!signal.aborted);
    }, meta);
  });
  try {
    let before = await read();
    if (signal.aborted) return;
    const selected = location();
    if (before.exists && selected.page === target.page && (resume || !selected.fragment && !selected.region) &&
        before.value.page_query === selected.query && scrollPosition(before.value.position)) {
      await channel.apply(before.value.position);
    }
    if (signal.aborted) return;
    // The first snapshot reflects load, fragment focus and any restore.
    let baseline = await channel.snapshot();
    let intentionalSave = false;
    while (!signal.aborted) {
      await wait();
      if (signal.aborted || location().page !== target.page) return;
      const next = await channel.snapshot();
      if (!next || signal.aborted) continue;
      if (!intentionalSave && (!baseline || same(baseline, next))) {baseline = next; continue;}
      intentionalSave = false;
      const current = location();
      const input = {...target, page_query: current.query, page_fragment: current.fragment,
        position: {scroll_x: next.scroll_x, scroll_y: next.scroll_y}, key: crypto.randomUUID(),
        ...(before.exists ? {if_match: before.etag} : {if_none_match: "*"})};
      const put = () => request("SavePagePosition", input, {signal: AbortSignal.any([signal, AbortSignal.timeout(6000)])});
      let response = await put().catch(() => undefined);
      if (signal.aborted) return;
      if (response?.status === 429) await wait();
      if (signal.aborted) return;
      if (!response || response.status === 429 || response.status >= 500) response = await put().catch(() => undefined);
      if (signal.aborted) return;
      while (!response?.ok) {
        const responseMeta = response
          ? extractResponseErrorMetadata(response, "/gul.v2.Library/SavePagePosition")
          : undefined;
        let readMeta: ObservedErrorMetadata | undefined;
        const confirmed = await read().catch(err => {
          readMeta = err instanceof LibraryReadError ? err.metadata : undefined;
          return undefined;
        });
        if (signal.aborted) return;
        const errorMeta = readMeta ?? responseMeta;
        if (response?.status === 412) {
          if (!confirmed) {notice("uncertain", undefined, errorMeta); return;}
          before = confirmed;
          if (!await explicitRetry("conflict", responseMeta)) return;
          intentionalSave = true;
          break;
        }
        if (confirmed && scrollPosition(confirmed.value.position) &&
            same(confirmed.value.position, next) && confirmed.value.page_query === input.page_query &&
            confirmed.value.page_fragment === input.page_fragment) {
          before = confirmed;
          baseline = next;
          notice("saved");
          break;
        }
        if (!await explicitRetry("uncertain", errorMeta)) return;
        response = await put().catch(() => undefined);
        if (signal.aborted) return;
      }
      if (response?.ok) {
        before = await response.json() as ScrollRecord;
        baseline = next;
        notice("saved");
      }
    }
  } catch (error) {
    if (!signal.aborted) notice("uncertain", undefined, error instanceof LibraryReadError ? error.metadata : undefined);
  }
}

export type LibraryPanelCapabilities = {
  lifecycle: boolean; purge: boolean; note_delete: boolean; admin_config: boolean;
  native_import: boolean; native_save: boolean; native_picker_available: boolean;
};
export type Retention = {
  trash: string; backups: string; completed_job_detail: string; diagnostic_data: string; auto_purge_enabled: boolean;
};
export type PanelImpact = {
  reference: string; impact_json: string; from_lifecycle?: string; to_lifecycle?: string;
  items?: {kind: string; id: string; revision: number}[]; next_cursor?: string | null;
};
export type NativeProgress = {
  reference: string; phase: string; accepted_bytes?: string; files?: number; job_id?: string; code?: string;
};

type PanelRequests = {
  GetBootstrap: [object, LibraryPanelCapabilities];
  GetTrash: [{cursor?: string}, {items: {document_id: string; title: string; revision: number; purge_eligible_at: string | null}[]; next_cursor: string | null}];
  LifecyclePlan: [{document_id: string; operation: "trash" | "purge"}, PanelImpact];
  GetLifecycleImpactPage: [{reference: string; cursor: string}, Omit<PanelImpact,"reference">];
  LifecycleCommit: [{reference: string; confirmed: true}, {job_id?: string; lifecycle: string}];
  NoteDeletePreview: [{annotation_id: string}, {reference: string; body: string; revision: number}];
  DeleteNote: [{reference: string; confirmed: true}, {annotation_id: string}];
  GetMutationOutcome: [{reference: string}, PanelMutationOutcome];
  GetConfiguration: [object, {config_revision: number; retention: Retention}];
  ConfigurationPlan: [{config_revision: number; retention: Retention; confirmed: false}, PanelImpact & {normalized_changes: {retention: Retention}}];
  ConfigurationCommit: [{reference: string; confirmed: true}, {config_revision: number}];
  GetConfigurationOutcome: [{reference: string}, PanelMutationOutcome];
  CancelNativeTransfer: [{reference: string}, NativeProgress];
};
type PanelMutationOutcome = {state: string; job?: {job_id: string; state: string;
  result?: {stage: string; reason?: string; metadata_removed: boolean}}};
type NativeRequests = {
  NativeImport: {project_id: string; title: string};
  NativeReplaceDraft: {project_id: string; draft_id: string; if_match: string; title?: string; default_page?: string};
  NativeSave: {document_id: string; version_id: string; path: string};
};

export function createLibraryPanelClient(request: LibraryRequest, workspace: string, signal: AbortSignal) {
  async function check(response: Response, operation: string) {
    if (!response.ok) {
      const error = await response.json().catch(() => undefined);
      throw new LibraryReadError(response.status === 429 ? "busy" : "unavailable",
        typeof error?.code === "string" ? error.code : "", response.status,
        extractResponseErrorMetadata(response, operation, error));
    }
    return response;
  }
  return {
    async call<M extends keyof PanelRequests>(method: M, input: PanelRequests[M][0], scope?: AbortSignal): Promise<PanelRequests[M][1]> {
      const result = await check(await request(`Panel${method}`, {workspace, ...input}, {signal: scope ? AbortSignal.any([signal, scope]) : signal}), `/gul.v2.LibraryPanel/${method}`);
      return await result.json() as PanelRequests[M][1];
    },
    async transfer<M extends keyof NativeRequests>(method: M, input: NativeRequests[M], progress: (event: NativeProgress) => void) {
      const response = await check(await request(`Panel${method}`, {workspace, ...input}, {signal}), `/gul.v2.LibraryPanel/${method}`);
      if (!response.body || response.headers.get("Content-Type") !== "application/x-ndjson") throw new LibraryReadError("unavailable");
      const reader = response.body.pipeThrough(new TextDecoderStream("utf-8", {fatal:true})).getReader();
      let buffer = "";
      let final: NativeProgress | undefined;
      try {
        for (;;) {
          const chunk = await reader.read();
          if (chunk.done) break;
          buffer += chunk.value;
          const lines = buffer.split("\n");
          buffer = lines.pop() ?? "";
          for (const line of lines) {
            const event = JSON.parse(line) as NativeProgress;
            if (!event.reference || typeof event.phase !== "string") throw new LibraryReadError("incompatible");
            final = event;
            progress(event);
          }
          if (buffer.length > 8192) throw new LibraryReadError("incompatible");
        }
      } finally {
        await reader.cancel().catch(() => {});
      }
      if (!final || buffer !== "" || !["saved","imported","replaced","cancelled","cancel_requested","error"].includes(final.phase)) {
        throw new LibraryReadError("unavailable", "TRANSFER_INTERRUPTED");
      }
      return final;
    },
  };
}

export type LibraryPanelClient = ReturnType<typeof createLibraryPanelClient>;

type ManagerRequests = {
  GetProviders: [object, ManagerProvidersView];
  GetPersonas: [object, ManagerPersonasView];
  ListRuns: [{cursor?: string; limit?: number}, ManagerRunListPage];
  GetAttemptAudit: [{attempt_id: string}, ManagerAttemptAudit];
  ListProposals: [{project_id?: string; kind?: string; status?: string; attempt_id?: string; cursor?: string; limit?: number}, ManagerProposalPage];
  GetProposal: [{proposal_id: string}, ManagerProposalView];
  ListNotes: [{scope_kind?: string; project_id?: string; topic?: string; include_expired?: boolean; cursor?: string; limit?: number}, ManagerNoteSummaryPage];
  GetNote: [{note_id: string}, ManagerNoteDetail];
  AdmitRun: [{project_ids?: string[]; include_library?: boolean; persona_id?: string; web_search?: boolean; key: string; confirmed: true}, ManagerRunAdmitResult];
  ApproveProposal: [{proposal_id: string; if_match: string; expected_revision?: number; impact_digest?: string; key: string; confirmed: true}, ManagerProposalApprovalResult];
  DeleteNote: [{note_id: string; confirmed: true}, ManagerNoteDeleteResult];
  GetOperationOutcome: [{operation_id: string}, ManagerOperationOutcome];
};

export function createLibraryManagerClient(request: LibraryRequest, workspace: string, signal: AbortSignal) {
  return {
    async call<M extends keyof ManagerRequests>(method: M, input: ManagerRequests[M][0], scope?: AbortSignal): Promise<{data: ManagerRequests[M][1]; status: number}> {
      const response = await request(
        `Manager${method}`,
        {workspace, ...input},
        {signal: scope ? AbortSignal.any([signal, scope]) : signal},
      );
      if (!response.ok) {
        const error = await response.json().catch(() => undefined);
        throw new LibraryReadError(
          response.status === 429 ? "busy" : "unavailable",
          typeof error?.code === "string" ? error.code : "",
          response.status,
          extractResponseErrorMetadata(response, `/gul.v2.LibraryManager/${method}`, error),
        );
      }
      const data = await response.json() as ManagerRequests[M][1];
      return {data, status: response.status};
    },
  };
}

export type LibraryManagerClient = ReturnType<typeof createLibraryManagerClient>;
