import {useEffect, useRef, useState, type FormEvent, type MouseEvent} from "react";
import {ErrorCard, extractResponseErrorMetadata, type ObservedErrorMetadata} from "../components/error-card";
import {libraryCopy, libraryConsoleCopy as copy} from "../i18n/ko";
import {LibraryReadError, createLibraryPanelClient, readLibraryBootstrap, type ConsoleClient, type NativeProgress} from "./client";
import type {ConsoleJob, LibraryDraft, LibraryDraftHistoryItem, LibraryFile} from "./types";
import {LibraryViewerShell} from "../library-viewer-shell";
import {LibraryAttachmentError, libraryNativeOpener, navigateLibrarySave, prepareLibraryBlob, type LibraryRequest} from "../platform/library-transport";
import {consolePage, k2Id, libraryViewURL, type LibraryLocation} from "../read-router";
import type {LibraryRefresh} from "./notes";

export type PublishResolution =
  | {kind: "reader"; documentId: string; versionId: string}
  | {kind: "retry-lookup"; publishedVersionId: string}
  | {kind: "retry-bootstrap"}
  | {kind: "updated-draft"; draft: LibraryDraft};

export type DraftConfirmTarget = {
  action: "publish" | "reject";
  revision: number;
  etag: string;
};

export type PendingDraftAction = {
  key: string;
  action: "publish" | "reject";
};

export function draftPendingStorageKey(workspace: string, draftId: string): string {
  return `gul.library.draft.pending:${workspace}:${draftId}`;
}

const pendingDraftActions = new Map<string, PendingDraftAction>();
const clearedDraftKeys = new Set<string>();
let popstateSyncWindow: Window | undefined;

function readHistoryPendingMap(): Record<string, PendingDraftAction> {
  if (typeof history === "undefined") return {};
  try {
    const raw = (history.state as {gulLibraryDraftPending?: unknown} | null)?.gulLibraryDraftPending;
    if (!raw || typeof raw !== "object") return {};
    return {...(raw as Record<string, PendingDraftAction>)};
  } catch {
    return {};
  }
}

function writeHistoryPendingMap(nextMap: Record<string, PendingDraftAction>): void {
  if (typeof history === "undefined" || typeof history.replaceState !== "function") return;
  try {
    const prevState = history.state && typeof history.state === "object" ? {...(history.state as Record<string, unknown>)} : {};
    if (Object.keys(nextMap).length === 0) {
      delete prevState.gulLibraryDraftPending;
    } else {
      prevState.gulLibraryDraftPending = nextMap;
    }
    history.replaceState(prevState, "");
  } catch {
    // Ignore history API denials in constrained environments.
  }
}

function validPendingDraftAction(value: unknown): PendingDraftAction | undefined {
  const parsed = value as Partial<PendingDraftAction> | undefined;
  if (typeof parsed?.key === "string" && parsed.key && (parsed.action === "publish" || parsed.action === "reject")) {
    return {key: parsed.key, action: parsed.action};
  }
  return undefined;
}

function hydratePendingFromHistory(): void {
  for (const [k, raw] of Object.entries(readHistoryPendingMap())) {
    if (clearedDraftKeys.has(k) || pendingDraftActions.has(k)) continue;
    const valid = validPendingDraftAction(raw);
    if (valid) pendingDraftActions.set(k, valid);
  }
}

export function syncPendingHistoryState(): void {
  hydratePendingFromHistory();
  const current = readHistoryPendingMap();
  const merged: Record<string, PendingDraftAction> = {};
  for (const [k, v] of pendingDraftActions.entries()) {
    if (!clearedDraftKeys.has(k)) merged[k] = v;
  }
  if (JSON.stringify(merged) !== JSON.stringify(current)) {
    writeHistoryPendingMap(merged);
  }
}

export function ensurePendingHistorySync(): void {
  hydratePendingFromHistory();
  if (typeof window !== "undefined" && typeof window.addEventListener === "function" && popstateSyncWindow !== window) {
    window.addEventListener("popstate", syncPendingHistoryState);
    popstateSyncWindow = window;
  }
}

if (typeof window !== "undefined") {
  ensurePendingHistorySync();
}

export function loadPendingDraftAction(workspace: string, draftId: string): PendingDraftAction | undefined {
  ensurePendingHistorySync();
  const key = draftPendingStorageKey(workspace, draftId);
  const inMemory = pendingDraftActions.get(key);
  if (inMemory) return inMemory;
  const fromHistory = validPendingDraftAction(readHistoryPendingMap()[key]);
  if (fromHistory && !clearedDraftKeys.has(key)) {
    pendingDraftActions.set(key, fromHistory);
    return fromHistory;
  }
  return undefined;
}

export function savePendingDraftAction(workspace: string, draftId: string, pending: PendingDraftAction): void {
  ensurePendingHistorySync();
  const key = draftPendingStorageKey(workspace, draftId);
  clearedDraftKeys.delete(key);
  pendingDraftActions.set(key, pending);
  syncPendingHistoryState();
}

export function clearPendingDraftAction(workspace: string, draftId: string): void {
  ensurePendingHistorySync();
  const key = draftPendingStorageKey(workspace, draftId);
  pendingDraftActions.delete(key);
  clearedDraftKeys.add(key);
  syncPendingHistoryState();
}

export function isAcceptedOperationReply(status: number, data: unknown): data is {operation_id?: string; state?: string; status_url?: string} {
  return status === 202 || (typeof data === "object" && data !== null && "operation_id" in data && !("draft_id" in data));
}

export async function resolveDraftPublish(
  client: ConsoleClient,
  draft: LibraryDraft,
): Promise<PublishResolution> {
  const verId = draft.published_version_id;
  if (!verId) return {kind: "updated-draft", draft};
  if (draft.document_id) {
    return {kind: "reader", documentId: draft.document_id, versionId: verId};
  }
  try {
    const version = await client.versionDetail(verId);
    if (version.document_id && version.version_id) {
      return {kind: "reader", documentId: version.document_id, versionId: version.version_id};
    }
  } catch (err) {
    if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 410)) {
      throw err;
    }
    // Separated post-publish lookup failure from publish itself.
  }
  return {kind: "retry-lookup", publishedVersionId: verId};
}

export function DraftReaderView({
  request, client, workspace, base, draftId, page, desktop, navigate, onOpenPath, onReplacePath, register, onChanged,
}: {
  request: LibraryRequest;
  client: ConsoleClient;
  workspace: string;
  base: string;
  draftId: string;
  page?: string | undefined;
  desktop: boolean;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  onOpenPath: (subpath: string) => void;
  onReplacePath?: (subpath: string) => void;
  register: LibraryRefresh;
  onChanged: () => void;
}) {
  const [draft, setDraft] = useState<LibraryDraft>();
  const [files, setFiles] = useState<LibraryFile[]>([]);
  const [filesCursor, setFilesCursor] = useState<string | null>(null);
  const [filesLoaded, setFilesLoaded] = useState(false);
  const [historyItems, setHistoryItems] = useState<LibraryDraftHistoryItem[]>([]);
  const [jobs, setJobs] = useState<ConsoleJob[]>([]);
  const [loading, setLoading] = useState(true);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [confirmAction, setConfirmAction] = useState<DraftConfirmTarget>();
  const [actionBusy, setActionBusy] = useState(false);
  const [publishedTarget, setPublishedTarget] = useState<{documentId: string; versionId: string}>();
  const [pendingLookupVersion, setPendingLookupVersion] = useState<string>();
  const [pendingBootstrapRetry, setPendingBootstrapRetry] = useState(false);
  const [uncertainAction, setUncertainAction] = useState<PendingDraftAction>();
  const [outcomeUnverifiable, setOutcomeUnverifiable] = useState(false);
  const [staleNotice, setStaleNotice] = useState(false);
  const [blob, setBlob] = useState<{url: string; name: string}>();
  const [patchTitle, setPatchTitle] = useState("");
  const [patchDefaultPage, setPatchDefaultPage] = useState("");
  const [patchUploadId, setPatchUploadId] = useState("");
  const [clearedStalePage, setClearedStalePage] = useState<{page: string; revision: number}>();
  const [replaceProgress, setReplaceProgress] = useState<NativeProgress>();
  const [replacingDraft, setReplacingDraft] = useState(false);
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata} | undefined>();
  const seq = useRef(0);
  const accessEpochRef = useRef(0);
  const snapshotSeqRef = useRef(0);
  const lastAppliedSeqRef = useRef(0);
  const draftRef = useRef<LibraryDraft>(undefined);
  const pageRef = useRef(page);
  pageRef.current = page;
  const scopeRef = useRef("");
  const pollTimerRef = useRef<ReturnType<typeof setTimeout>>(undefined);
  const replaceAbortRef = useRef<AbortController>(undefined);
  const downloadAbortRef = useRef<AbortController>(undefined);
  const drawerButtonRef = useRef<HTMLButtonElement | null>(null);
  const nativeOpenedKey = useRef("");
  const desktopOpenSeqRef = useRef(0);
  const grantAbortRef = useRef<AbortController>(undefined);
  const publishButtonRef = useRef<HTMLButtonElement | null>(null);
  const rejectButtonRef = useRef<HTMLButtonElement | null>(null);
  const confirmButtonRef = useRef<HTMLButtonElement | null>(null);
  const confirmTriggerRef = useRef<HTMLButtonElement | null>(null);

  function stopPollTimer() {
    if (pollTimerRef.current !== undefined) {
      clearTimeout(pollTimerRef.current);
      pollTimerRef.current = undefined;
    }
  }

  function clearDownloadBlob() {
    downloadAbortRef.current?.abort();
    downloadAbortRef.current = undefined;
    setBlob(prev => {
      if (prev && typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
        URL.revokeObjectURL(prev.url);
      }
      return undefined;
    });
  }

  function persistPending(next: PendingDraftAction) {
    savePendingDraftAction(workspace, draftId, next);
    setUncertainAction(next);
  }

  function clearPending() {
    stopPollTimer();
    clearPendingDraftAction(workspace, draftId);
    setUncertainAction(undefined);
    setOutcomeUnverifiable(false);
  }

  function applyPublishResolution(res: PublishResolution) {
    if (res.kind === "reader") {
      setPublishedTarget({documentId: res.documentId, versionId: res.versionId});
      setPendingLookupVersion(undefined);
      setPendingBootstrapRetry(false);
    } else if (res.kind === "retry-lookup") {
      setPendingLookupVersion(res.publishedVersionId);
      setPendingBootstrapRetry(false);
    } else if (res.kind === "retry-bootstrap") {
      setPendingLookupVersion(undefined);
      setPendingBootstrapRetry(true);
    }
  }

  async function resolvePublishedDraft(latest: LibraryDraft): Promise<PublishResolution> {
    if (latest.published_version_id) {
      return resolveDraftPublish(client, latest);
    }
    try {
      const ac = new AbortController();
      const boot = await readLibraryBootstrap(request, {workspace, page: "", draftId: latest.draft_id}, ac.signal);
      if (boot.published_version_id && (boot.document_id || latest.document_id)) {
        return resolveDraftPublish(client, {
          ...latest,
          ...(boot.document_id && !latest.document_id ? {document_id: boot.document_id} : {}),
          published_version_id: boot.published_version_id,
        });
      }
      if (boot.published_version_id) {
        return {kind: "retry-lookup", publishedVersionId: boot.published_version_id};
      }
    } catch (err) {
      if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 410)) {
        throw err;
      }
      // Preserve explicit retry-bootstrap state instead of guessing latest_version_id.
    }
    return {kind: "retry-bootstrap"};
  }

  async function retryPublishedBootstrap() {
    const current = draftRef.current;
    if (!current || actionBusy) return;
    const reqEpoch = accessEpochRef.current;
    const expectedScope = scopeRef.current;
    setActionBusy(true);
    setError(undefined);
    try {
      const res = await resolvePublishedDraft(current);
      if (reqEpoch !== accessEpochRef.current || (expectedScope && scopeRef.current !== expectedScope)) return;
      applyPublishResolution(res);
      if (res.kind === "retry-bootstrap") {
        setError({message: "발행된 버전 정보를 조회하지 못했습니다. 다시 시도해 주세요."});
      }
    } catch (err) {
      if (reqEpoch !== accessEpochRef.current || (expectedScope && scopeRef.current !== expectedScope)) return;
      if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 404 || err.status === 410)) {
        clearDraftState();
      }
      setError({
        message: "초안을 불러오지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      setActionBusy(false);
    }
  }

  function applyDraftSnapshot(nextDraft: LibraryDraft, opts?: {markStale?: boolean; syncForm?: boolean}): boolean {
    const prev = draftRef.current;
    const sameDraft = Boolean(prev && prev.draft_id === nextDraft.draft_id);
    const revisionChanged = Boolean(sameDraft && prev && prev.revision !== nextDraft.revision);
    const metadataChanged = Boolean(
      sameDraft && prev && (revisionChanged || prev.etag !== nextDraft.etag || prev.state !== nextDraft.state),
    );
    const syncPatchForm = Boolean(opts?.syncForm || !sameDraft || revisionChanged);
    if (revisionChanged || (sameDraft && prev?.state === "ready" && nextDraft.state !== "ready")) {
      clearDownloadBlob();
      setFiles([]);
      setFilesCursor(null);
      setFilesLoaded(false);
    }
    if (revisionChanged && pageRef.current) {
      setClearedStalePage({page: pageRef.current, revision: nextDraft.revision});
      handleLocation({page: "", query: "", fragment: ""});
    }
    if (nextDraft.state !== "ready") {
      nativeOpenedKey.current = "";
    }
    if (metadataChanged && opts?.markStale) {
      setStaleNotice(true);
      setConfirmAction(undefined);
    } else if (revisionChanged) {
      setConfirmAction(undefined);
    }
    draftRef.current = nextDraft;
    setDraft(nextDraft);
    if (syncPatchForm) {
      setPatchTitle(nextDraft.title ?? "");
      setPatchDefaultPage(nextDraft.default_page ?? "");
      setPatchUploadId("");
    }
    return revisionChanged;
  }

  function clearDraftState() {
    accessEpochRef.current++;
    desktopOpenSeqRef.current++;
    grantAbortRef.current?.abort();
    grantAbortRef.current = undefined;
    seq.current++;
    lastAppliedSeqRef.current = ++snapshotSeqRef.current;
    draftRef.current = undefined;
    nativeOpenedKey.current = "";
    setLoading(false);
    setDraft(undefined);
    setFiles([]);
    setFilesCursor(null);
    setFilesLoaded(false);
    setHistoryItems([]);
    setJobs([]);
    setConfirmAction(undefined);
    setStaleNotice(false);
    setClearedStalePage(undefined);
    setPatchTitle("");
    setPatchDefaultPage("");
    setPatchUploadId("");
    setPublishedTarget(undefined);
    setPendingLookupVersion(undefined);
    setPendingBootstrapRetry(false);
    clearDownloadBlob();
  }

  async function loadDraft(ticketCheck = true, preserveError = false) {
    const ticket = ++seq.current;
    const reqEpoch = accessEpochRef.current;
    const reqSeq = ++snapshotSeqRef.current;
    setLoading(true);
    if (!preserveError) setError(undefined);
    try {
      const nextDraft = await client.draftDetail(draftId);
      if ((ticketCheck && ticket !== seq.current) || reqEpoch !== accessEpochRef.current) return;
      if (reqSeq >= lastAppliedSeqRef.current) {
        lastAppliedSeqRef.current = reqSeq;
        applyDraftSnapshot(nextDraft, {markStale: true});
      }
      if (nextDraft.state === "published") {
        const res = await resolvePublishedDraft(nextDraft);
        if (ticket !== seq.current || reqEpoch !== accessEpochRef.current) return;
        applyPublishResolution(res);
      }
      const jobsQuery = new URLSearchParams({context_ref: "aq:haeryong:draft:" + draftId});
      const [filesRes, histRes, jobsRes] = await Promise.allSettled([
        nextDraft.state === "ready" ? client.draftFiles(draftId, nextDraft.revision) : Promise.resolve({items: [], next_cursor: null}),
        client.draftHistory(draftId),
        client.read<{items: ConsoleJob[]}>("/jobs?" + jobsQuery),
      ]);
      if (ticket !== seq.current || reqEpoch !== accessEpochRef.current ||
          draftRef.current?.draft_id !== nextDraft.draft_id || draftRef.current?.revision !== nextDraft.revision) return;
      const accessLoss = [filesRes, histRes].find(
        (res): res is PromiseRejectedResult =>
          res.status === "rejected" &&
          res.reason instanceof LibraryReadError &&
          (res.reason.status === 401 || res.reason.status === 403 || res.reason.status === 404 || res.reason.status === 410),
      ) ?? (
        jobsRes.status === "rejected" &&
        jobsRes.reason instanceof LibraryReadError &&
        (jobsRes.reason.status === 401 || jobsRes.reason.status === 403)
          ? jobsRes
          : undefined
      );
      if (accessLoss) {
        const err = accessLoss.reason as LibraryReadError;
        clearDraftState();
        setError({
          message: "초안을 불러오지 못했습니다.",
          ...(err.metadata ? {meta: err.metadata} : {}),
        });
        return;
      }
      if (filesRes.status === "fulfilled") {
        setFiles(filesRes.value.items);
        setFilesCursor(filesRes.value.next_cursor);
        setFilesLoaded(nextDraft.state === "ready");
      } else {
        setFilesLoaded(false);
      }
      if (histRes.status === "fulfilled") setHistoryItems(histRes.value.items);
      if (jobsRes.status === "fulfilled") setJobs(jobsRes.value.items);
    } catch (err) {
      if (ticket !== seq.current || reqEpoch !== accessEpochRef.current) return;
      if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 404 || err.status === 410)) {
        clearDraftState();
      }
      setError({
        message: "초안을 불러오지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (ticket === seq.current) setLoading(false);
    }
  }

  useEffect(() => {
    const scope = `${workspace}:${draftId}:${++seq.current}`;
    scopeRef.current = scope;
    accessEpochRef.current++;
    desktopOpenSeqRef.current++;
    lastAppliedSeqRef.current = ++snapshotSeqRef.current;
    stopPollTimer();
    draftRef.current = undefined;
    setDraft(undefined);
    setFiles([]);
    setFilesCursor(null);
    setFilesLoaded(false);
    setConfirmAction(undefined);
    setPublishedTarget(undefined);
    setPendingLookupVersion(undefined);
    setPendingBootstrapRetry(false);
    setStaleNotice(false);
    setClearedStalePage(undefined);
    setPatchTitle("");
    setPatchDefaultPage("");
    setPatchUploadId("");
    const saved = loadPendingDraftAction(workspace, draftId);
    setUncertainAction(saved);
    setOutcomeUnverifiable(false);
    void loadDraft();
    if (saved) {
      void reconcileOutcome(saved.key, saved.action);
    }
    const unregister = register(() => loadDraft());
    return () => {
      if (scopeRef.current === scope) scopeRef.current = "";
      accessEpochRef.current++;
      seq.current++;
      desktopOpenSeqRef.current++;
      stopPollTimer();
      grantAbortRef.current?.abort();
      grantAbortRef.current = undefined;
      replaceAbortRef.current?.abort();
      clearDownloadBlob();
      unregister();
    };
  }, [client, workspace, draftId, register]);

  async function openDesktopViewer(targetPage?: string) {
    const current = draftRef.current;
    if (!desktop || !current || current.state !== "ready") return;
    const opener = libraryNativeOpener();
    if (!opener) return;
    const reqEpoch = accessEpochRef.current;
    const expectedScope = scopeRef.current;
    const expectedDraftId = current.draft_id;
    const expectedRevision = current.revision;
    const openSeq = ++desktopOpenSeqRef.current;
    grantAbortRef.current?.abort();
    const grantAc = new AbortController();
    grantAbortRef.current = grantAc;
    const resolvedPage = targetPage ?? effectivePage ?? current.default_page ?? "";
    const viewPath = libraryViewURL({draftId: expectedDraftId, workspace, page: resolvedPage, query: "", fragment: ""});
    const isCurrent = () => {
      const latest = draftRef.current;
      return !grantAc.signal.aborted &&
        openSeq === desktopOpenSeqRef.current &&
        reqEpoch === accessEpochRef.current &&
        Boolean(expectedScope) && scopeRef.current === expectedScope &&
        desktop && Boolean(latest) && latest?.state === "ready" &&
        latest?.draft_id === expectedDraftId && latest?.revision === expectedRevision;
    };
    try {
      const res = await request("Grant", {workspace}, {signal: grantAc.signal});
      if (!isCurrent()) return;
      if (!res.ok) {
        const body = await res.json().catch(() => null);
        if (!isCurrent()) return;
        const meta = extractResponseErrorMetadata(res, "/gul.v2.Library/Grant", body);
        throw new LibraryReadError("unavailable", typeof body?.code === "string" ? body.code : "", res.status, meta);
      }
      const granted = await res.json() as {origin: string; grant: string};
      const latest = draftRef.current;
      if (!isCurrent() || !latest) return;
      opener({origin: granted.origin, grant: granted.grant, path: viewPath, revision: latest.revision});
    } catch (err) {
      if (grantAc.signal.aborted || openSeq !== desktopOpenSeqRef.current || reqEpoch !== accessEpochRef.current || !expectedScope || scopeRef.current !== expectedScope) return;
      if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403)) {
        clearDraftState();
      }
      setError({
        message: "데스크톱 뷰어를 열지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (grantAbortRef.current === grantAc) grantAbortRef.current = undefined;
    }
  }

  useEffect(() => {
    if (!drawerOpen || confirmAction) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setDrawerOpen(false);
        queueMicrotask(() => drawerButtonRef.current?.focus());
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawerOpen, confirmAction]);

  useEffect(() => {
    if (!confirmAction) return;
    queueMicrotask(() => confirmButtonRef.current?.focus());
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault?.();
        setConfirmAction(undefined);
        queueMicrotask(() => confirmTriggerRef.current?.focus());
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [confirmAction]);

  async function retryPublishedVersionLookup() {
    if (!pendingLookupVersion || actionBusy) return;
    const reqEpoch = accessEpochRef.current;
    const expectedScope = scopeRef.current;
    setActionBusy(true);
    setError(undefined);
    try {
      const version = await client.versionDetail(pendingLookupVersion);
      if (reqEpoch !== accessEpochRef.current || (expectedScope && scopeRef.current !== expectedScope)) return;
      if (version.document_id && version.version_id) {
        setPublishedTarget({documentId: version.document_id, versionId: version.version_id});
        setPendingLookupVersion(undefined);
      }
    } catch (err) {
      if (reqEpoch !== accessEpochRef.current || (expectedScope && scopeRef.current !== expectedScope)) return;
      if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 404 || err.status === 410)) {
        clearDraftState();
      }
      setError({
        message: "발행된 버전 정보를 조회하지 못했습니다. 다시 시도해 주세요.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      setActionBusy(false);
    }
  }

  async function reconcileOutcome(key: string, action?: "publish" | "reject"): Promise<"done" | "pending"> {
    const scope = scopeRef.current;
    const reqEpoch = accessEpochRef.current;
    const reqSeq = ++snapshotSeqRef.current;
    let opMissing = false;
    let opUnknown = false;
    try {
      const [opRes, latest] = await Promise.all([
        client.read<{operation_id: string; state: string; original_status?: number}>("/operations/" + encodeURIComponent(key)).then(
          op => ({kind: "ok" as const, op}),
          err => {
            if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403)) throw err;
            if (err instanceof LibraryReadError && err.status === 404) opMissing = true;
            if (err instanceof LibraryReadError && err.status === 409) opUnknown = true;
            return {kind: "err" as const};
          },
        ),
        client.draftDetail(draftId),
      ]);
      const op = opRes.kind === "ok" ? opRes.op : undefined;
      if ((scope && scopeRef.current !== scope) || reqEpoch !== accessEpochRef.current) return "done";
      if (reqSeq < lastAppliedSeqRef.current) return "pending";
      lastAppliedSeqRef.current = reqSeq;
      const revChanged = applyDraftSnapshot(latest, {markStale: latest.state === "ready"});
      if (latest.state === "published") {
        clearPending();
        setError(undefined);
        const res = await resolvePublishedDraft(latest);
        if ((scope && scopeRef.current !== scope) || reqEpoch !== accessEpochRef.current) return "done";
        applyPublishResolution(res);
        onChanged();
        return "done";
      }
      if (latest.state === "rejected") {
        clearPending();
        setError(undefined);
        onChanged();
        return "done";
      }
      if (latest.state === "ready" && revChanged) {
        void loadDraft(true, true);
      }
      if (op?.state === "failed") {
        clearPending();
        setError({message: action === "reject" ? "이전 거부 요청이 실패했습니다. 현재 리비전을 확인해 주세요." : "이전 발행 요청이 실패했습니다. 현재 리비전을 확인해 주세요."});
        return "done";
      }
      if (opMissing && latest.state === "ready") {
        clearPending();
        setError({message: "서버에 요청 기록이 없습니다. 현재 초안을 확인한 뒤 다시 시도해 주세요."});
        return "done";
      }
      if (opUnknown && latest.state === "ready") {
        setOutcomeUnverifiable(true);
        return "pending";
      }
      return "pending";
    } catch (err) {
      if ((!scope || scopeRef.current === scope) && reqEpoch === accessEpochRef.current) {
        if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 404 || err.status === 410)) {
          clearDraftState();
        }
        setError({
          message: "요청 결과를 확인할 수 없습니다. 현재 초안 상태를 새로 고쳐 확인해 주세요.",
          ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
        });
      }
      return "pending";
    }
  }

  async function pollAcceptedOperation(opId: string, action: "publish" | "reject", expectedScope: string, expectedEpoch: number) {
    for (const delayMs of [400, 800, 1500]) {
      if (scopeRef.current !== expectedScope || accessEpochRef.current !== expectedEpoch) return;
      await new Promise<void>(resolve => {
        pollTimerRef.current = setTimeout(() => {
          pollTimerRef.current = undefined;
          resolve();
        }, delayMs);
      });
      if (scopeRef.current !== expectedScope || accessEpochRef.current !== expectedEpoch) return;
      const result = await reconcileOutcome(opId, action);
      if (result === "done" || accessEpochRef.current !== expectedEpoch) return;
    }
  }

  async function commitDraftDecision(pinned: DraftConfirmTarget) {
    const current = draftRef.current;
    if (!current || actionBusy) return;
    if (current.revision !== pinned.revision || current.etag !== pinned.etag || current.state !== "ready") {
      setConfirmAction(undefined);
      setStaleNotice(true);
      setError({message: "초안 상태 또는 리비전이 변경되었습니다. 최신 초안을 다시 확인해 주세요."});
      return;
    }
    const scope = scopeRef.current;
    const reqEpoch = accessEpochRef.current;
    const reqSeq = ++snapshotSeqRef.current;
    setActionBusy(true);
    setConfirmAction(undefined);
    setError(undefined);
    const key = (uncertainAction?.action === pinned.action ? uncertainAction.key : undefined) ?? crypto.randomUUID();
    persistPending({key, action: pinned.action});
    try {
      const reply = pinned.action === "publish"
        ? await client.publishDraft(current.draft_id, pinned.etag, key)
        : await client.rejectDraft(current.draft_id, pinned.etag, key);
      if (reqEpoch !== accessEpochRef.current) return;
      const replyData: unknown = reply.data;
      if (isAcceptedOperationReply(reply.status, replyData)) {
        const opId = (typeof replyData.operation_id === "string" && replyData.operation_id) ? replyData.operation_id : key;
        if (opId !== key) persistPending({key: opId, action: pinned.action});
        const settled = await reconcileOutcome(opId, pinned.action);
        if (settled === "pending" && scope && reqEpoch === accessEpochRef.current) {
          void pollAcceptedOperation(opId, pinned.action, scope, reqEpoch);
        }
        return;
      }
      clearPending();
      if (reqSeq >= lastAppliedSeqRef.current) {
        lastAppliedSeqRef.current = reqSeq;
        applyDraftSnapshot(reply.data, {markStale: false});
      }
      if (pinned.action === "publish") {
        try {
          const res = await resolvePublishedDraft(reply.data);
          if (reqEpoch !== accessEpochRef.current) return;
          applyPublishResolution(res);
        } catch (lookupErr) {
          if (reqEpoch !== accessEpochRef.current) return;
          if (lookupErr instanceof LibraryReadError && (lookupErr.status === 401 || lookupErr.status === 403 || lookupErr.status === 404 || lookupErr.status === 410)) {
            clearDraftState();
          }
          setError({
            message: "초안이 발행되었으나 발행된 버전 정보에 접근할 수 없습니다.",
            ...(lookupErr instanceof LibraryReadError && lookupErr.metadata ? {meta: lookupErr.metadata} : {}),
          });
          onChanged();
          return;
        }
      }
      onChanged();
    } catch (err) {
      if (reqEpoch !== accessEpochRef.current) return;
      if (err instanceof LibraryReadError && (err.status === 409 || err.status === 412)) {
        clearPending();
        setStaleNotice(true);
        setError({message: "초안 상태 또는 리비전이 변경되었습니다. 최신 초안을 다시 확인해 주세요.", ...(err.metadata ? {meta: err.metadata} : {})});
        await loadDraft(true, true);
        if (reqEpoch !== accessEpochRef.current) return;
      } else if (err instanceof LibraryReadError && [400, 401, 403, 404, 410, 422, 429].includes(err.status)) {
        clearPending();
        if (err.status === 401 || err.status === 403 || err.status === 404 || err.status === 410) {
          clearDraftState();
        }
        const message = err.status === 429
          ? "요청이 너무 많습니다. 잠시 후 다시 시도해 주세요."
          : (pinned.action === "reject" ? "초안을 거부할 수 없습니다." : "초안을 발행할 수 없습니다.");
        setError({message, ...(err.metadata ? {meta: err.metadata} : {})});
      } else {
        persistPending({key, action: pinned.action});
        setError({
          message: copy.writeUncertain,
          ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
        });
        await reconcileOutcome(key, pinned.action);
      }
    } finally {
      setActionBusy(false);
    }
  }

  async function saveLocalPatch(event: FormEvent) {
    event.preventDefault();
    if (!desktop || !draft || actionBusy) return;
    const rawUploadId = patchUploadId.trim();
    if (rawUploadId && !k2Id(rawUploadId)) {
      setError({message: "유효한 업로드 ID(UUID) 형식이 아닙니다."});
      return;
    }
    const reqEpoch = accessEpochRef.current;
    const reqSeq = ++snapshotSeqRef.current;
    setActionBusy(true);
    setError(undefined);
    try {
      const body: Record<string, unknown> = {};
      if (patchTitle.trim()) body.title = patchTitle.trim();
      body.default_page = patchDefaultPage.trim() ? patchDefaultPage.trim() : null;
      if (rawUploadId) body.upload_id = rawUploadId;
      const reply = await client.patchDraft(draft.draft_id, body, draft.etag, crypto.randomUUID());
      if (reqEpoch !== accessEpochRef.current) return;
      if (isAcceptedOperationReply(reply.status, reply.data as unknown)) {
        await loadDraft();
      } else {
        if (reqSeq >= lastAppliedSeqRef.current) {
          lastAppliedSeqRef.current = reqSeq;
          const revChanged = applyDraftSnapshot(reply.data, {markStale: false, syncForm: true});
          if (revChanged || reply.data.state !== "ready") {
            await loadDraft(true, false);
          }
        }
      }
      if (reqEpoch !== accessEpochRef.current) return;
      setPatchUploadId("");
      setStaleNotice(false);
      onChanged();
    } catch (err) {
      if (reqEpoch !== accessEpochRef.current) return;
      if (err instanceof LibraryReadError && [401, 403, 404, 410].includes(err.status)) {
        clearDraftState();
      }
      setError({
        message: "초안 후보 메타데이터를 수정하지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      setActionBusy(false);
    }
  }

  async function replaceDraftFromFolder() {
    if (!desktop || !draft || actionBusy || replacingDraft) return;
    const reqEpoch = accessEpochRef.current;
    replaceAbortRef.current?.abort();
    const ac = new AbortController();
    replaceAbortRef.current = ac;
    setReplacingDraft(true);
    setError(undefined);
    setReplaceProgress(undefined);
    try {
      const panelClient = createLibraryPanelClient(request, workspace, ac.signal);
      const result = await panelClient.transfer("NativeReplaceDraft", {
        project_id: draft.project_id,
        draft_id: draft.draft_id,
        if_match: draft.etag,
        ...(patchTitle.trim() ? {title: patchTitle.trim()} : {}),
        ...(patchDefaultPage.trim() ? {default_page: patchDefaultPage.trim()} : {}),
      }, setReplaceProgress);
      if (reqEpoch !== accessEpochRef.current) return;
      if (result.phase === "error") {
        setError({message: `후보 폴더 교체에 실패했습니다 (${result.code ?? "ERROR"}).`});
      } else if (result.phase === "replaced") {
        setStaleNotice(false);
        await loadDraft();
        if (reqEpoch !== accessEpochRef.current) return;
        onChanged();
      }
    } catch (err) {
      if (reqEpoch !== accessEpochRef.current) return;
      if (err instanceof LibraryReadError && [401, 403, 404, 410].includes(err.status)) {
        clearDraftState();
      }
      setError({
        message: "후보 폴더 교체를 완료하지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (replaceAbortRef.current === ac) replaceAbortRef.current = undefined;
      setReplacingDraft(false);
    }
  }

  function cancelReplaceTransfer() {
    const ref = replaceProgress?.reference;
    if (!ref) return;
    const ac = new AbortController();
    void createLibraryPanelClient(request, workspace, ac.signal).call("CancelNativeTransfer", {reference: ref}).catch(() => {});
  }

  async function downloadDraftFile(path: string, size?: number) {
    if (!draft) return;
    setError(undefined);
    clearDownloadBlob();
    const ac = new AbortController();
    downloadAbortRef.current = ac;
    const reqEpoch = accessEpochRef.current;
    const expectedScope = scopeRef.current;
    const expectedDraftId = draft.draft_id;
    const expectedRevision = draft.revision;
    try {
      const target = {workspace, draft_id: expectedDraftId, revision: expectedRevision};
      const file = {path, ...(size !== undefined ? {size_bytes: size} : {})};
      if (!await navigateLibrarySave(request, target, file, ac.signal)) {
        const prepared = await prepareLibraryBlob(request, target, file, ac.signal);
        if (ac.signal.aborted || reqEpoch !== accessEpochRef.current || !expectedScope || scopeRef.current !== expectedScope ||
            draftRef.current?.draft_id !== expectedDraftId || draftRef.current?.revision !== expectedRevision) {
          if (typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
            URL.revokeObjectURL(prepared.url);
          }
          return;
        }
        setBlob(prepared);
      }
    } catch (err) {
      if (ac.signal.aborted || reqEpoch !== accessEpochRef.current || !expectedScope || scopeRef.current !== expectedScope ||
          draftRef.current?.draft_id !== expectedDraftId || draftRef.current?.revision !== expectedRevision) return;
      const status = err instanceof LibraryAttachmentError
        ? err.metadata?.status
        : (err instanceof LibraryReadError ? err.status : undefined);
      if (status === 401 || status === 403 || status === 404 || status === 410) {
        clearDraftState();
      }
      setError({
        message: libraryCopy.downloadFailed,
        ...(err instanceof LibraryAttachmentError && err.metadata
          ? {meta: err.metadata}
          : (err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {})),
      });
    } finally {
      if (downloadAbortRef.current === ac) downloadAbortRef.current = undefined;
    }
  }

  function handleLocation(loc: LibraryLocation) {
    const qs = new URLSearchParams();
    if (loc.page) qs.set("page", loc.page);
    const subpath = `/drafts/${draftId}${qs.size ? "?" + qs : ""}`;
    if (onReplacePath) {
      onReplacePath(subpath);
      return;
    }
    const nextURL = `${base}${subpath}`;
    if (nextURL !== location.pathname + location.search) {
      history.replaceState(history.state, "", nextURL);
    }
  }

  const pageSuppressed = Boolean(
    page && clearedStalePage && clearedStalePage.page === page && clearedStalePage.revision === draft?.revision,
  );
  const effectivePage = (page && !pageSuppressed) ? page : undefined;

  const hasExplicitHTMLPage = Boolean(effectivePage && consolePage(effectivePage) && /\.html?$/i.test(effectivePage));
  const hasKnownHTML = files.some(f => f.kind === "file" && /\.html?$/i.test(f.path)) ||
    Boolean(draft?.default_page && /\.html?$/i.test(draft.default_page)) ||
    hasExplicitHTMLPage;

  useEffect(() => {
    if (!desktop || !draft || draft.state !== "ready") return;
    if (!(hasKnownHTML || Boolean(filesCursor) || (!loading && !filesLoaded))) return;
    const resolvedPage = effectivePage ?? draft.default_page ?? "";
    const key = `${workspace}:${draft.draft_id}:${draft.revision}:${resolvedPage}`;
    if (nativeOpenedKey.current === key) return;
    if (!libraryNativeOpener()) return;
    nativeOpenedKey.current = key;
    void openDesktopViewer(resolvedPage);
  }, [desktop, workspace, draft?.draft_id, draft?.revision, draft?.state, draft?.default_page, effectivePage, hasKnownHTML, filesCursor, loading, filesLoaded]);
  const title = draft?.title?.trim() || draft?.default_page || copy.untitled;
  const viewHref = libraryViewURL({draftId, workspace, page: effectivePage ?? draft?.default_page ?? "", query: "", fragment: ""});

  return <section aria-label="초안 리더">
    <div className="library-reader-bar">
      <div>
        <button type="button" onClick={() => onOpenPath("?status=unpublished")}>목록으로</button>{" "}
        <strong>{title}</strong>{" "}
        {draft && <span className="library-badge">미발행 · {draft.state}</span>}
      </div>
      <div className="library-panel-actions">
        {draft?.state === "ready" && <>
          <button
            ref={publishButtonRef}
            type="button"
            disabled={actionBusy || Boolean(uncertainAction)}
            onClick={() => {
              confirmTriggerRef.current = publishButtonRef.current;
              setConfirmAction({action: "publish", revision: draft.revision, etag: draft.etag});
            }}
          >발행</button>
          <button
            ref={rejectButtonRef}
            type="button"
            disabled={actionBusy || Boolean(uncertainAction)}
            onClick={() => {
              confirmTriggerRef.current = rejectButtonRef.current;
              setConfirmAction({action: "reject", revision: draft.revision, etag: draft.etag});
            }}
          >거부</button>
        </>}
        <button
          ref={drawerButtonRef}
          type="button"
          aria-expanded={drawerOpen}
          onClick={() => setDrawerOpen(v => !v)}
        >
          초안 정보·작업
        </button>
        {draft?.state === "ready" && (
          <a
            href={viewHref}
            onClick={desktop ? event => {
              if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
              if (libraryNativeOpener()) {
                event.preventDefault();
                void openDesktopViewer();
              } else {
                navigate(event);
              }
            } : undefined}
          >
            {desktop ? copy.openViewer : libraryCopy.viewerEntry}
          </a>
        )}
      </div>
    </div>

    {staleNotice && (
      <div className="library-revision-banner" role="status">
        <span>초안 리비전 또는 상태가 변경되었습니다. 최신 후보를 확인하세요.</span>
        <button type="button" onClick={() => { setStaleNotice(false); void loadDraft(); }}>새로 고침</button>
      </div>
    )}

    {confirmAction && <section className="library-reader-drawer" role="alertdialog" aria-label={confirmAction.action === "publish" ? "초안 발행 확인" : "초안 거부 확인"}>
      <p>{confirmAction.action === "publish" ? "이 초안을 발행 버전으로 승격하시겠습니까?" : "이 초안을 거부하시겠습니까?"}</p>
      <div className="library-panel-actions">
        <button ref={confirmButtonRef} type="button" disabled={actionBusy} onClick={() => void commitDraftDecision(confirmAction)}>확인</button>
        <button type="button" disabled={actionBusy} onClick={() => { setConfirmAction(undefined); queueMicrotask(() => confirmTriggerRef.current?.focus()); }}>{copy.cancel}</button>
      </div>
    </section>}

    {uncertainAction && <div className="library-reader-bar" role="status">
      <span>{uncertainAction.action === "publish" ? "초안 발행 요청 결과를 확인하는 중입니다." : "초안 거부 요청 결과를 확인하는 중입니다."}</span>
      <button type="button" disabled={actionBusy} onClick={() => void reconcileOutcome(uncertainAction.key, uncertainAction.action)}>
        {uncertainAction.action === "publish" ? "발행 결과 다시 확인" : "거부 결과 다시 확인"}
      </button>
      {outcomeUnverifiable && draft?.state === "ready" && (
        <button type="button" disabled={actionBusy} onClick={() => { clearPending(); setError(undefined); }}>
          현재 초안 기준으로 잠금 해제
        </button>
      )}
    </div>}

    {error && <ErrorCard message={error.message} error={error.meta} />}
    {loading && !draft && <p role="status">초안 정보를 불러오는 중입니다.</p>}

    {drawerOpen && draft && <section className="library-reader-drawer" aria-label="초안 정보·작업">
      <div className="library-reader-bar">
        <strong>초안 정보·작업</strong>
        <button type="button" onClick={() => { setDrawerOpen(false); queueMicrotask(() => drawerButtonRef.current?.focus()); }}>닫기</button>
      </div>
      <p>초안 ID: {draft.draft_id} · 리비전: {draft.revision} · 상태: {draft.state}</p>
      {draft.candidate_origin && <p>생성 경로: {draft.candidate_origin}</p>}
      {draft.default_page && <p>기본 페이지: {draft.default_page}</p>}

      <div>
        <strong>후보 파일</strong>
        {files.length === 0 ? <p>표시할 파일이 없습니다.</p> : (
          <ul>{files.filter(f => f.kind === "file" && consolePage(f.path)).map(f => (
            <li key={f.path}>
              <button type="button" onClick={() => { setClearedStalePage(undefined); onOpenPath(`/drafts/${draftId}?${new URLSearchParams({page: f.path})}`); }}>{f.path}</button>{" "}
              <button type="button" onClick={() => void downloadDraftFile(f.path, typeof f.byte_size === "number" ? f.byte_size : undefined)}>{libraryCopy.download}</button>
            </li>
          ))}</ul>
        )}
        {filesCursor && <button type="button" onClick={() => {
          const expectedDraftId = draft.draft_id;
          const expectedRevision = draft.revision;
          const reqEpoch = accessEpochRef.current;
          void client.draftFiles(expectedDraftId, expectedRevision, filesCursor).then(next => {
            if (reqEpoch !== accessEpochRef.current || draftRef.current?.draft_id !== expectedDraftId || draftRef.current?.revision !== expectedRevision) return;
            setFiles(prev => [...prev, ...next.items]);
            setFilesCursor(next.next_cursor);
          }).catch(err => {
            if (reqEpoch !== accessEpochRef.current || draftRef.current?.draft_id !== expectedDraftId || draftRef.current?.revision !== expectedRevision) return;
            if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403 || err.status === 404 || err.status === 410)) {
              clearDraftState();
              setError({
                message: "초안을 불러오지 못했습니다.",
                ...(err.metadata ? {meta: err.metadata} : {}),
              });
            }
          });
        }}>{copy.more}</button>}
        {blob && <p><a href={blob.url} download={blob.name}>파일 저장 ({blob.name})</a></p>}
      </div>

      {historyItems.length > 0 && <div>
        <strong>리비전 이력</strong>
        <ul>{historyItems.map(h => <li key={h.revision}>r{h.revision} · {h.state} · {h.created_at}</li>)}</ul>
      </div>}

      {jobs.length > 0 && <div>
        <strong>연결 작업</strong>
        <ul>{jobs.map(j => <li key={j.job_id}>{j.kind} · {copy.jobState[j.state] ?? j.state}</li>)}</ul>
      </div>}

      {desktop ? (
        <div>
          <div className="library-panel-actions">
            <button type="button" disabled={actionBusy || replacingDraft} onClick={() => void replaceDraftFromFolder()}>
              폴더로 후보 교체…
            </button>
            {replacingDraft && replaceProgress?.reference && (
              <button type="button" onClick={cancelReplaceTransfer}>{copy.cancel}</button>
            )}
          </div>
          {replaceProgress && (
            <p role="status">
              후보 교체 상태: {replaceProgress.phase}
              {replaceProgress.files !== undefined ? ` (${replaceProgress.files}개 파일)` : ""}
              {replaceProgress.accepted_bytes ? ` · ${replaceProgress.accepted_bytes}B` : ""}
            </p>
          )}
          <form onSubmit={saveLocalPatch}>
            <strong>Mac 로컬 후보 수정·교체</strong>
            <label>제목 <input value={patchTitle} onChange={e => setPatchTitle(e.target.value)} maxLength={256} /></label>
            <label>기본 페이지 <input value={patchDefaultPage} onChange={e => setPatchDefaultPage(e.target.value)} maxLength={512} /></label>
            <label>업로드 ID <input value={patchUploadId} onChange={e => setPatchUploadId(e.target.value)} maxLength={64} placeholder="선택 (봉인된 업로드 UUID)" /></label>
            <button type="submit" disabled={actionBusy || replacingDraft}>초안 수정 적용</button>
          </form>
        </div>
      ) : (
        <p role="note">후보 교체, 업로드 및 가져오기는 Mac 로컬 Gul에서만 실행할 수 있습니다. 원격에서는 읽기·검토·발행·거부와 파일 첨부 다운로드만 지원합니다.</p>
      )}
    </section>}

    {draft?.state === "preparing" && (
      <div className="library-reader-drawer" data-draft-state="preparing">
        <p role="status">초안 렌더링을 준비하는 중입니다.</p>
        <button type="button" onClick={() => void loadDraft()}>상태 새로 고침</button>
      </div>
    )}

    {draft?.state === "rejected" && (
      <div className="library-reader-drawer" data-draft-state="rejected">
        <p role="status">이 초안은 거부되었습니다.</p>
      </div>
    )}

    {draft?.state === "failed" && (
      <div className="library-reader-drawer" data-draft-state="failed">
        <p role="alert">초안 생성에 실패했습니다. 새 후보를 생성하거나 작업 상태를 확인해 주세요.</p>
      </div>
    )}

    {draft?.state === "published" && (
      <div className="library-reader-drawer" data-draft-state="published">
        <p role="status">이 초안은 이미 발행되었습니다.</p>
        {publishedTarget ? (
          <a
            href={`${base}/reader?${new URLSearchParams({document_id: publishedTarget.documentId, version_id: publishedTarget.versionId})}`}
            onClick={e => {
              if (e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
              e.preventDefault();
              onOpenPath(`/reader?${new URLSearchParams({document_id: publishedTarget.documentId, version_id: publishedTarget.versionId})}`);
            }}
          >
            발행 버전 읽기
          </a>
        ) : pendingLookupVersion ? (
          <button type="button" disabled={actionBusy} onClick={() => void retryPublishedVersionLookup()}>
            발행 버전 링크 다시 조회
          </button>
        ) : pendingBootstrapRetry ? (
          <button type="button" disabled={actionBusy} onClick={() => void retryPublishedBootstrap()}>
            발행 버전 정보 다시 확인
          </button>
        ) : null}
      </div>
    )}

    {draft?.state === "ready" && filesLoaded && !hasKnownHTML && !filesCursor && (
      <div className="library-reader-drawer" data-draft-state="files-only">
        <p role="status">이 초안에는 HTML 미리보기 페이지가 없습니다. 파일 목록에서 첨부 파일을 다운로드할 수 있습니다.</p>
      </div>
    )}

    {!desktop && draft?.state === "ready" && (hasKnownHTML || Boolean(filesCursor) || (!loading && !filesLoaded)) && (
      <LibraryViewerShell
        request={request}
        embedded={{
          kind: "draft",
          workspace,
          draftId: draft.draft_id,
          ...(draft.document_id ? {documentId: draft.document_id} : {}),
          ifMatch: draft.etag,
          revision: draft.revision,
          ...((effectivePage || draft.default_page) ? {page: (effectivePage ?? draft.default_page) as string} : {}),
        }}
        onLocationChange={handleLocation}
        onAccessLoss={(_status, meta) => {
          clearDraftState();
          setError({message: "초안을 불러오지 못했습니다.", ...(meta ? {meta} : {})});
        }}
        onRevisionMismatch={() => {
          setStaleNotice(true);
          void loadDraft();
        }}
      />
    )}
  </section>;
}
