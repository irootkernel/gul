import {useEffect, useRef, useState, type MouseEvent} from "react";
import {ErrorCard, type ObservedErrorMetadata} from "../components/error-card";
import {CorrelationLinks} from "../components/correlation-links";
import type {CorrelationClient} from "../correlation-client";
import {correlationCopy, libraryCopy, libraryConsoleCopy as copy} from "../i18n/ko";
import {LibraryReadError, type ConsoleClient} from "./client";
import type {ConsoleCAS, LibraryDocument, LibraryDraft, LibraryFeatures, LibraryFile, LibraryReferenceItem, LibraryReviewValue, LibraryRevisitValue, LibraryVersion} from "./types";
import {LibraryNotes, type LibraryRefresh} from "./notes";
import {LibraryPanels} from "./panels";
import {LibraryViewerShell} from "../library-viewer-shell";
import {LibraryAttachmentError, libraryNativeOpener, navigateLibrarySave, prepareLibraryBlob, type LibraryRequest} from "../platform/library-transport";
import {consolePage, libraryViewURL, type LibraryLocation} from "../read-router";
import type {ReadClients} from "../read-clients";

type DrawerKind = "files" | "context" | "review" | "revisit" | "notes" | "lifecycle";

function isCASReply<T>(status: number, data: unknown): data is ConsoleCAS<T> {
  return status !== 202 && typeof data === "object" && data !== null &&
    "value" in data && typeof (data as {value?: unknown}).value === "object" && (data as {value?: unknown}).value !== null;
}

export async function findActiveDraftForDocument(
  client: Pick<ConsoleClient, "drafts">,
  documentId: string,
  maxPages = 20,
): Promise<LibraryDraft | undefined> {
  let cursor: string | undefined;
  for (let page = 0; page < maxPages; page++) {
    const res = await client.drafts(cursor ? {cursor} : {});
    const match = res.items.find(
      d => d.document_id === documentId && (d.state === "ready" || d.state === "preparing"),
    );
    if (match) return match;
    if (!res.next_cursor) return undefined;
    cursor = res.next_cursor;
  }
  return undefined;
}

export function PublishedReaderView({
  request, client, workspace, base, documentId, versionId, page, query, fragment, region, resume,
  features, desktop, panel, note, deleteNote, clearNote, stepUp, correlationClient, navigate, onOpenPath, onReplacePath, register, onChanged, readerControls,
}: {
  request: LibraryRequest;
  client: ConsoleClient;
  workspace: string;
  base: string;
  documentId: string;
  versionId: string;
  page?: string | undefined;
  query: string;
  fragment: string;
  region?: string | undefined;
  resume?: boolean | undefined;
  features: LibraryFeatures;
  desktop: boolean;
  panel: Parameters<typeof LibraryPanels>[0]["panel"] | undefined;
  note: {id: string} | undefined;
  deleteNote: ((id: string) => void) | undefined;
  clearNote?: (() => void) | undefined;
  stepUp: ReadClients["stepUp"] | undefined;
  correlationClient?: CorrelationClient | undefined;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  onOpenPath: (subpath: string) => void;
  onReplacePath?: (subpath: string) => void;
  register: LibraryRefresh;
  onChanged: (intent?: {kind: "trash" | "purge" | "note" | "config"; id?: string}) => void;
  readerControls: React.ReactNode;
}) {
  const [doc, setDoc] = useState<LibraryDocument>();
  const [version, setVersion] = useState<LibraryVersion>();
  const [versions, setVersions] = useState<LibraryVersion[]>([]);
  const [revisionDraft, setRevisionDraft] = useState<LibraryDraft>();
  const [files, setFiles] = useState<LibraryFile[]>([]);
  const [filesCursor, setFilesCursor] = useState<string | null>(null);
  const [references, setReferences] = useState<LibraryReferenceItem[]>([]);
  const [referencesCursor, setReferencesCursor] = useState<string | null>(null);
  const [backlinks, setBacklinks] = useState<LibraryReferenceItem[]>([]);
  const [backlinksCursor, setBacklinksCursor] = useState<string | null>(null);
  const [reviewState, setReviewState] = useState<ConsoleCAS<LibraryReviewValue>>();
  const [revisitState, setRevisitState] = useState<ConsoleCAS<LibraryRevisitValue>>();
  const [drawer, setDrawer] = useState<DrawerKind>();
  const [docLinksOpen, setDocLinksOpen] = useState(false);
  const [busyAction, setBusyAction] = useState(false);
  const [blob, setBlob] = useState<{url: string; name: string}>();
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata} | undefined>();
  const openerTrigger = useRef<HTMLButtonElement | null>(null);
  const nativeOpenedKey = useRef("");
  const drawerButtons = useRef<Partial<Record<DrawerKind, HTMLButtonElement | null>>>({});
  const clearNoteRef = useRef(clearNote);
  clearNoteRef.current = clearNote;
  const drawerRef = useRef<DrawerKind | undefined>(drawer);
  drawerRef.current = drawer;
  const revisionDraftSeqRef = useRef(0);
  const scopeEpochRef = useRef(0);
  const downloadAbortRef = useRef<AbortController>(undefined);
  const desktopOpenSeqRef = useRef(0);
  const mountedRef = useRef(true);

  function clearBlob() {
    downloadAbortRef.current?.abort();
    downloadAbortRef.current = undefined;
    setBlob(prev => {
      if (prev && typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
        URL.revokeObjectURL(prev.url);
      }
      return undefined;
    });
  }

  useEffect(() => () => {
    mountedRef.current = false;
    scopeEpochRef.current++;
    desktopOpenSeqRef.current++;
    downloadAbortRef.current?.abort();
  }, []);

  function changeDrawer(next: DrawerKind | undefined) {
    if (drawerRef.current === "lifecycle" && next !== "lifecycle") {
      clearNoteRef.current?.();
    }
    drawerRef.current = next;
    setDrawer(next);
  }

  useEffect(() => {
    let active = true;
    scopeEpochRef.current++;
    const initialDraftSeq = ++revisionDraftSeqRef.current;
    setDoc(undefined);
    setVersion(undefined);
    setVersions([]);
    setFiles([]);
    setFilesCursor(null);
    setReferences([]);
    setReferencesCursor(null);
    setBacklinks([]);
    setBacklinksCursor(null);
    setReviewState(undefined);
    setRevisitState(undefined);
    changeDrawer(undefined);
    clearBlob();
    setError(undefined);
    setRevisionDraft(undefined);
    void Promise.allSettled([
      client.documentDetail(documentId),
      client.versionDetail(versionId),
      client.documentVersions(documentId),
      client.versionFiles(versionId),
      client.versionReferences(versionId),
      client.versionBacklinks(versionId),
      client.review(versionId),
      client.revisit(documentId),
      features.drafts !== false ? findActiveDraftForDocument(client, documentId) : Promise.resolve(undefined),
    ]).then(([docRes, verRes, versRes, filesRes, refsRes, backlinksRes, revRes, revisitRes, draftsRes]) => {
      if (!active) return;
      if (docRes.status === "fulfilled") setDoc(docRes.value);
      if (verRes.status === "fulfilled") setVersion(verRes.value);
      if (versRes.status === "fulfilled") setVersions(versRes.value.items);
      if (filesRes.status === "fulfilled") {
        setFiles(filesRes.value.items);
        setFilesCursor(filesRes.value.next_cursor);
      }
      if (refsRes.status === "fulfilled") {
        setReferences(refsRes.value.items);
        setReferencesCursor(refsRes.value.next_cursor);
      }
      if (backlinksRes.status === "fulfilled") {
        setBacklinks(backlinksRes.value.items);
        setBacklinksCursor(backlinksRes.value.next_cursor);
      }
      if (revRes.status === "fulfilled" && isCASReply<LibraryReviewValue>(200, revRes.value)) setReviewState(revRes.value);
      if (revisitRes.status === "fulfilled" && isCASReply<LibraryRevisitValue>(200, revisitRes.value)) setRevisitState(revisitRes.value);
      if (draftsRes.status === "fulfilled" && initialDraftSeq === revisionDraftSeqRef.current) {
        setRevisionDraft(draftsRes.value);
      }
      const primaryErr = verRes.status === "rejected" ? verRes.reason : docRes.status === "rejected" ? docRes.reason : undefined;
      if (primaryErr !== undefined) {
        setError({
          message: "문서 정보를 불러오지 못했습니다.",
          ...(primaryErr instanceof LibraryReadError && primaryErr.metadata ? {meta: primaryErr.metadata} : {}),
        });
      }
    });
    return () => {
      active = false;
      scopeEpochRef.current++;
      revisionDraftSeqRef.current++;
      clearBlob();
    };
  }, [client, documentId, versionId, features.drafts]);

  useEffect(() => {
    if (features.drafts === false) return;
    let active = true;
    let lastCheckedAt = 0;
    let debounceTimer: ReturnType<typeof setTimeout> | undefined;
    const refreshRevisionDraft = async () => {
      const seq = ++revisionDraftSeqRef.current;
      lastCheckedAt = Date.now();
      try {
        const next = await findActiveDraftForDocument(client, documentId);
        if (active && seq === revisionDraftSeqRef.current) {
          setRevisionDraft(next);
        }
      } catch {}
    };
    const unregister = register(async event => {
      const elapsed = Date.now() - lastCheckedAt;
      if (event !== "resync.required" && elapsed < 150) {
        if (debounceTimer === undefined) {
          debounceTimer = setTimeout(() => {
            debounceTimer = undefined;
            void refreshRevisionDraft();
          }, 150 - elapsed);
        }
        return;
      }
      if (debounceTimer !== undefined) {
        clearTimeout(debounceTimer);
        debounceTimer = undefined;
      }
      await refreshRevisionDraft();
    });
    return () => {
      active = false;
      revisionDraftSeqRef.current++;
      if (debounceTimer !== undefined) {
        clearTimeout(debounceTimer);
        debounceTimer = undefined;
      }
      unregister();
    };
  }, [client, documentId, features.drafts, register]);

  useEffect(() => {
    if (!desktop) return;
    const key = `${workspace}:${documentId}:${versionId}:${page ?? ""}`;
    if (nativeOpenedKey.current === key) return;
    const opener = libraryNativeOpener();
    if (!opener) return;
    let cancelled = false;
    let completed = false;
    const ac = new AbortController();
    const openSeq = ++desktopOpenSeqRef.current;
    nativeOpenedKey.current = key;
    const viewPath = libraryViewURL({
      workspace, document: documentId, version: versionId,
      page: page ?? "", query, fragment, ...(region ? {region} : {}), ...(resume ? {resume: true} : {}),
    });
    void request("Grant", {workspace}, {signal: ac.signal})
      .then(res => {
        if (cancelled || ac.signal.aborted || !mountedRef.current || openSeq !== desktopOpenSeqRef.current) {
          return Promise.reject(new Error("cancelled"));
        }
        return res.ok ? res.json() : Promise.reject(new Error("grant denied"));
      })
      .then((granted: {origin: string; grant: string}) => {
        if (cancelled || ac.signal.aborted || !mountedRef.current || openSeq !== desktopOpenSeqRef.current) return;
        completed = true;
        opener({origin: granted.origin, grant: granted.grant, path: viewPath});
      })
      .catch(() => {
        if (!completed && nativeOpenedKey.current === key) nativeOpenedKey.current = "";
      });
    return () => {
      cancelled = true;
      ac.abort();
      desktopOpenSeqRef.current++;
      if (!completed && nativeOpenedKey.current === key) nativeOpenedKey.current = "";
    };
  }, [desktop, workspace, documentId, versionId, page, query, fragment, region, resume, request]);

  useEffect(() => {
    if (!drawer) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        const current = drawerRef.current;
        changeDrawer(undefined);
        queueMicrotask(() => {
          if (current) drawerButtons.current[current]?.focus();
        });
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawer]);

  async function toggleRevisit() {
    if (!revisitState || busyAction) return;
    const reqEpoch = scopeEpochRef.current;
    const isStale = () => !mountedRef.current || reqEpoch !== scopeEpochRef.current;
    setBusyAction(true);
    setError(undefined);
    try {
      const next = !revisitState.value.flag;
      const reply = await client.saveRevisit(documentId, next, revisitState, crypto.randomUUID());
      if (isStale()) return;
      if (isCASReply<LibraryRevisitValue>(reply.status, reply.data)) {
        setRevisitState(reply.data);
      } else {
        let settled = await client.revisit(documentId).catch(() => undefined);
        if (isStale()) return;
        for (const delayMs of [250, 600]) {
          if (settled && isCASReply<LibraryRevisitValue>(200, settled) && settled.value.flag === next) break;
          await new Promise(resolve => setTimeout(resolve, delayMs));
          if (isStale()) return;
          settled = await client.revisit(documentId).catch(() => settled);
          if (isStale()) return;
        }
        if (settled && isCASReply<LibraryRevisitValue>(200, settled)) {
          setRevisitState(settled);
        }
      }
      window.dispatchEvent(new Event("haeryong-revisit-changed"));
      onChanged();
    } catch (err) {
      if (isStale()) return;
      setError({
        message: "다시 볼 문서 상태를 변경하지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (mountedRef.current) setBusyAction(false);
    }
  }

  async function updateReview(action: "start" | "complete" | "reopen" | "clear", state: "unreviewed" | "reviewing" | "reviewed") {
    if (!reviewState || busyAction) return;
    const reqEpoch = scopeEpochRef.current;
    const isStale = () => !mountedRef.current || reqEpoch !== scopeEpochRef.current;
    setBusyAction(true);
    setError(undefined);
    try {
      const reply = await client.saveReview(versionId, action, state, reviewState, crypto.randomUUID());
      if (isStale()) return;
      if (isCASReply<LibraryReviewValue>(reply.status, reply.data)) {
        setReviewState(reply.data);
      } else {
        let settled = await client.review(versionId).catch(() => undefined);
        if (isStale()) return;
        for (const delayMs of [250, 600]) {
          if (settled && isCASReply<LibraryReviewValue>(200, settled) && settled.value.state === state) break;
          await new Promise(resolve => setTimeout(resolve, delayMs));
          if (isStale()) return;
          settled = await client.review(versionId).catch(() => settled);
          if (isStale()) return;
        }
        if (settled && isCASReply<LibraryReviewValue>(200, settled)) {
          setReviewState(settled);
        }
      }
      window.dispatchEvent(new Event("haeryong-review-changed"));
      onChanged();
    } catch (err) {
      if (isStale()) return;
      setError({
        message: "검토 상태를 변경하지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (mountedRef.current) setBusyAction(false);
    }
  }

  async function openReferenceItem(item: LibraryReferenceItem) {
    if (item.reader_url) {
      onOpenPath(item.reader_url);
      return;
    }
    const refId = item.reference_id || item.id;
    if (!refId || busyAction) return;
    const reqEpoch = scopeEpochRef.current;
    setBusyAction(true);
    setError(undefined);
    try {
      const resolved = await client.resolveReference(versionId, refId);
      if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
      if (resolved.reader_url) {
        onOpenPath(resolved.reader_url);
      } else {
        setError({message: "연결된 대상을 열 수 없습니다."});
      }
    } catch (err) {
      if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
      setError({
        message: "참조 대상을 확인할 수 없습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (mountedRef.current) setBusyAction(false);
    }
  }

  async function downloadFile(path: string, size?: number) {
    setError(undefined);
    clearBlob();
    const ac = new AbortController();
    downloadAbortRef.current = ac;
    const reqEpoch = scopeEpochRef.current;
    try {
      const target = {workspace, version_id: versionId};
      const file = {path, ...(size !== undefined ? {size_bytes: size} : {})};
      if (!await navigateLibrarySave(request, target, file, ac.signal)) {
        const prepared = await prepareLibraryBlob(request, target, file, ac.signal);
        if (ac.signal.aborted || !mountedRef.current || reqEpoch !== scopeEpochRef.current) {
          if (typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
            URL.revokeObjectURL(prepared.url);
          }
          return;
        }
        setBlob(prepared);
      }
    } catch (err) {
      if (ac.signal.aborted || !mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
      setError({
        message: libraryCopy.downloadFailed,
        ...(err instanceof LibraryAttachmentError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (downloadAbortRef.current === ac) downloadAbortRef.current = undefined;
    }
  }

  function handleLocation(loc: LibraryLocation) {
    const qs = new URLSearchParams({document_id: documentId, version_id: versionId});
    if (loc.page) qs.set("page", loc.page);
    if (loc.query) qs.set("page_query", loc.query);
    if (loc.fragment) qs.set("page_fragment", loc.fragment);
    const subpath = `/reader?${qs}${location.hash}`;
    if (onReplacePath) {
      onReplacePath(subpath);
      return;
    }
    const nextURL = `${base}${subpath}`;
    if (nextURL !== location.pathname + location.search + location.hash) {
      history.replaceState(history.state, "", nextURL);
    }
  }

  const title = version?.title_snapshot ?? doc?.title ?? copy.untitled;
  const viewHref = libraryViewURL({
    workspace, document: documentId, version: versionId,
    page: page ?? "", query, fragment, ...(region ? {region} : {}), ...(resume ? {resume: true} : {}),
  });

  return <section aria-label="문서 읽기">
    <div className="library-reader-bar">
      <div>
        <button type="button" onClick={() => onOpenPath("")}>목록으로</button>{" "}
        <strong>{title}</strong>
        {revisitState?.value?.flag && <> <span className="library-badge">다시 보기</span></>}
      </div>
      <div className="library-panel-actions">
        {([
          ["files", "파일"],
          ["context", "정보"],
          ["review", "검토"],
          ["revisit", "다시 보기"],
          ["notes", "메모"],
          ["lifecycle", "관리"],
        ] as const).map(([kind, label]) => (
          <button
            key={kind}
            ref={el => { drawerButtons.current[kind] = el; }}
            type="button"
            aria-expanded={drawer === kind}
            onClick={() => {
              openerTrigger.current = drawerButtons.current[kind] ?? null;
              changeDrawer(drawer === kind ? undefined : kind);
            }}
          >
            {label}
          </button>
        ))}
        <a href={viewHref} onClick={desktop ? navigate : undefined}>
          {desktop ? copy.openViewer : libraryCopy.viewerEntry}
        </a>
      </div>
    </div>

    {revisionDraft && (
      <div className="library-revision-banner" role="status">
        <span>이 문서의 활성 개정 초안(리비전 {revisionDraft.revision})이 있습니다.</span>
        <a
          href={base + "/drafts/" + revisionDraft.draft_id}
          onClick={e => {
            if (e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
            e.preventDefault();
            onOpenPath("/drafts/" + revisionDraft.draft_id);
          }}
        >
          개정 초안 보기
        </a>
      </div>
    )}

    {error && <ErrorCard message={error.message} error={error.meta} />}

    <CorrelationLinks
      client={correlationClient}
      request={{
        tool: "haeryong",
        kind: "version",
        record_id: versionId,
        ...(workspace ? {workspace_id: workspace} : {}),
        active_tool: "haeryong",
      }}
      enabled={Boolean(version)}
      navigate={navigate}
      currentLibraryWorkspace={workspace}
    />

    {drawer && <section className="library-reader-drawer" aria-label="리더 보조 패널">
      <div className="library-reader-bar">
        <strong>{drawer}</strong>
        <button type="button" onClick={() => {
          const prev = drawer;
          changeDrawer(undefined);
          queueMicrotask(() => drawerButtons.current[prev]?.focus());
        }}>닫기</button>
      </div>

      {drawer === "files" && <div>
        <ul>{files.filter(f => f.kind === "file" && consolePage(f.path)).map(f => (
          <li key={f.path}>
            <button type="button" onClick={() => {
              const qs = new URLSearchParams({document_id: documentId, version_id: versionId, page: f.path});
              onOpenPath(`/reader?${qs}`);
            }}>{f.path}</button>{" "}
            {!desktop && <button type="button" onClick={() => void downloadFile(f.path, typeof f.byte_size === "number" ? f.byte_size : undefined)}>{libraryCopy.download}</button>}
          </li>
        ))}</ul>
        {filesCursor && <button type="button" onClick={() => {
          const reqEpoch = scopeEpochRef.current;
          void client.versionFiles(versionId, filesCursor).then(next => {
            if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
            setFiles(prev => [...prev, ...next.items]);
            setFilesCursor(next.next_cursor);
          }).catch(err => {
            if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
            setError({message: "파일 목록을 불러오지 못했습니다.", ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {})});
          });
        }}>{copy.more}</button>}
        {blob && <p><a href={blob.url} download={blob.name}>파일 저장 ({blob.name})</a></p>}
      </div>}

      {drawer === "context" && <div>
        <p>문서 ID: {documentId} · 버전 ID: {versionId}</p>
        {doc?.project_name_snapshot && <p>프로젝트: {doc.project_name_snapshot}</p>}
        {correlationClient && doc && (
          <details className="gul-corr-details" open={docLinksOpen} onToggle={e => setDocLinksOpen(e.currentTarget.open)}>
            <summary>{correlationCopy.libraryFilter.documentLinks}</summary>
            <CorrelationLinks
              client={correlationClient}
              request={{
                tool: "haeryong",
                kind: "document",
                record_id: documentId,
                ...(workspace ? {workspace_id: workspace} : {}),
                active_tool: "haeryong",
              }}
              enabled={docLinksOpen}
              navigate={navigate}
              currentLibraryWorkspace={workspace}
              compact
              emptyBehavior="show"
            />
          </details>
        )}
        {versions.length > 0 && <div>
          <strong>버전 목록</strong>
          <ul>{versions.map(v => <li key={v.version_id}>
            <button type="button" onClick={() => onOpenPath(`/documents/${documentId}/versions/${v.version_id}`)}>
              v{v.sequence}{v.version_id === versionId ? " (현재)" : ""}
            </button>
          </li>)}</ul>
        </div>}
        <div>
          <strong>참조</strong>
          {references.length === 0 ? <p>표시할 참조가 없습니다.</p> : (
            <ul>{references.map((item, idx) => (
              <li key={item.edge_id ?? item.reference_id ?? item.id ?? idx}>
                <button type="button" disabled={busyAction} onClick={() => void openReferenceItem(item)}>
                  {item.label?.trim() || item.reference_id || item.id || "참조"}
                </button>
                {item.resolution && item.resolution !== "resolved" ? ` (${item.resolution})` : ""}
              </li>
            ))}</ul>
          )}
          {referencesCursor && <button type="button" onClick={() => {
            const reqEpoch = scopeEpochRef.current;
            void client.versionReferences(versionId, referencesCursor).then(next => {
              if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
              setReferences(prev => [...prev, ...next.items]);
              setReferencesCursor(next.next_cursor);
            }).catch(err => {
              if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
              setError({message: "참조 목록을 불러오지 못했습니다.", ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {})});
            });
          }}>{copy.more}</button>}
        </div>
        <div>
          <strong>역참조</strong>
          {backlinks.length === 0 ? <p>표시할 역참조가 없습니다.</p> : (
            <ul>{backlinks.map((item, idx) => (
              <li key={item.edge_id ?? item.reference_id ?? item.id ?? idx}>
                <button type="button" disabled={busyAction} onClick={() => void openReferenceItem(item)}>
                  {item.label?.trim() || item.reference_id || item.id || "역참조"}
                </button>
              </li>
            ))}</ul>
          )}
          {backlinksCursor && <button type="button" onClick={() => {
            const reqEpoch = scopeEpochRef.current;
            void client.versionBacklinks(versionId, backlinksCursor).then(next => {
              if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
              setBacklinks(prev => [...prev, ...next.items]);
              setBacklinksCursor(next.next_cursor);
            }).catch(err => {
              if (!mountedRef.current || reqEpoch !== scopeEpochRef.current) return;
              setError({message: "역참조 목록을 불러오지 못했습니다.", ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {})});
            });
          }}>{copy.more}</button>}
        </div>
      </div>}

      {drawer === "review" && <div>
        <p>검토 상태: {reviewState?.value?.state ?? "확인 중"}</p>
        <div className="library-panel-actions">
          <button type="button" disabled={busyAction || !reviewState} onClick={() => void updateReview("start", "reviewing")}>검토 시작</button>
          <button type="button" disabled={busyAction || !reviewState} onClick={() => void updateReview("complete", "reviewed")}>검토 완료</button>
          <button type="button" disabled={busyAction || !reviewState} onClick={() => void updateReview("reopen", "reviewing")}>다시 검토</button>
          <button type="button" disabled={busyAction || !reviewState} onClick={() => void updateReview("clear", "unreviewed")}>검토 초기화</button>
        </div>
      </div>}

      {drawer === "revisit" && <div>
        <p>다시 볼 문서 표시: {revisitState?.value?.flag ? "켜짐" : "꺼짐"}</p>
        <button type="button" disabled={busyAction || !revisitState} onClick={() => void toggleRevisit()}>
          {revisitState?.value?.flag ? "다시 보기 해제" : "다시 볼 문서로 표시"}
        </button>
      </div>}

      {drawer === "notes" && features.annotations && (
        <LibraryNotes
          client={client}
          version={versionId}
          document={documentId}
          register={register}
          onDelete={deleteNote ? (id => { deleteNote(id); if (panel) setDrawer("lifecycle"); }) : undefined}
        />
      )}

      {drawer === "lifecycle" && panel && (
        <LibraryPanels panel={panel} client={client} reader={{document: documentId, version: versionId}} note={note}
          desktop={desktop} register={register} stepUp={stepUp} changed={onChanged} onNoteCleared={clearNote} />
      )}
    </section>}

    {!desktop && <LibraryViewerShell
      request={request}
      embedded={{kind: "version", workspace, document: documentId, version: versionId, ...(page ? {page} : {}), query, fragment, ...(region ? {region} : {}), ...(resume ? {resume} : {})}}
      onLocationChange={handleLocation}
    />}
    {readerControls}
  </section>;
}
