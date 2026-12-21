import {useEffect, useRef, useState, type FormEvent} from "react";
import {ErrorCard, type ObservedErrorMetadata} from "../components/error-card";
import {isStrictPublicContextRef} from "../correlation-client";
import {correlationCopy, libraryConsoleCopy as copy} from "../i18n/ko";
import {LibraryReadError, type ConsoleClient} from "./client";
import type {LibraryDocument, LibraryDraft, LibraryFeatures, LibraryProject} from "./types";
import type {LibraryCatalogStatus} from "../read-router";
import type {LibraryRefresh} from "./notes";

export type UnifiedCatalogEntry =
  | {kind: "published"; key: string; updatedAt: string; title: string; projectId: string; projectName?: string; revisit: boolean; reviewState: string | null; doc: LibraryDocument}
  | {kind: "unpublished"; key: string; updatedAt: string; title: string; projectId: string; projectName?: string; revisit: boolean; reviewState: null; draft: LibraryDraft};

export type CatalogFilters = {
  status: LibraryCatalogStatus;
  project_id: string;
  lifecycle: string;
  review: string;
  revisit: string;
  document_purpose: string;
  context_ref?: string;
};

export function mergeCatalogEntries(
  status: LibraryCatalogStatus,
  docs: readonly LibraryDocument[],
  drafts: readonly LibraryDraft[],
): UnifiedCatalogEntry[] {
  const publishedRows: UnifiedCatalogEntry[] = docs.map(doc => ({
    kind: "published",
    key: "doc:" + doc.document_id,
    updatedAt: doc.updated_at,
    title: doc.title || copy.untitled,
    projectId: doc.project_id,
    ...(doc.project_name_snapshot ? {projectName: doc.project_name_snapshot} : {}),
    revisit: doc.revisit === true,
    reviewState: doc.review_state ?? null,
    doc,
  }));
  const seenDrafts = new Set<string>();
  const unpublishedRows: UnifiedCatalogEntry[] = [];
  for (const draft of drafts) {
    if (draft.state !== "ready" && draft.state !== "preparing" && draft.state !== "failed") continue;
    const dedupKey = draft.draft_id;
    if (seenDrafts.has(dedupKey)) continue;
    seenDrafts.add(dedupKey);
    unpublishedRows.push({
      kind: "unpublished",
      key: "draft:" + draft.draft_id + ":r" + draft.revision,
      updatedAt: draft.updated_at,
      title: draft.title?.trim() || (draft.default_page ? draft.default_page : copy.untitled),
      projectId: draft.project_id,
      ...(draft.project_name_snapshot ? {projectName: draft.project_name_snapshot} : {}),
      revisit: false,
      reviewState: null,
      draft,
    });
  }
  if (status === "published") return publishedRows;
  if (status === "unpublished") return unpublishedRows;
  return [...unpublishedRows, ...publishedRows].sort((a, b) => Date.parse(b.updatedAt) - Date.parse(a.updatedAt));
}

const draftStateLabel: Record<string, string> = {
  preparing: "준비 중",
  ready: "검토 가능",
  failed: "실패",
  rejected: "거부됨",
  published: "발행됨",
};

const reviewLabel: Record<string, string> = {
  unreviewed: "미검토",
  reviewing: "검토 중",
  reviewed: "검토 완료",
};

export function UnifiedLibraryCatalog({
  client, base, features, filters, onFiltersChange, onOpenPath, register,
}: {
  client: ConsoleClient;
  base: string;
  features: LibraryFeatures;
  filters: CatalogFilters;
  onFiltersChange: (next: CatalogFilters) => void;
  onOpenPath: (subpath: string) => void;
  register: LibraryRefresh;
}) {
  const [projects, setProjects] = useState<LibraryProject[]>([]);
  const [docs, setDocs] = useState<LibraryDocument[]>([]);
  const [drafts, setDrafts] = useState<LibraryDraft[]>([]);
  const [docCursor, setDocCursor] = useState<string | null>(null);
  const [draftCursor, setDraftCursor] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata} | undefined>();
  const [contextRefInput, setContextRefInput] = useState(filters.context_ref ?? "");
  const [contextRefInvalid, setContextRefInvalid] = useState(false);
  const seq = useRef(0);
  const inFlight = useRef<Promise<void>>(undefined);
  const trailing = useRef(false);
  const lastLoadedAt = useRef(0);
  const debounceTimer = useRef<ReturnType<typeof setTimeout>>(undefined);

  useEffect(() => {
    setContextRefInput(filters.context_ref ?? "");
    setContextRefInvalid(false);
  }, [filters.context_ref]);

  async function runLoad(append = false, curDoc?: string | null, curDraft?: string | null) {
    const ticket = ++seq.current;
    if (append) setLoadingMore(true);
    else setLoading(true);
    setError(undefined);
    try {
      const activeContextRef = features.context_refs === true && filters.context_ref && isStrictPublicContextRef(filters.context_ref)
        ? filters.context_ref
        : "";
      const wantDocs = filters.status !== "unpublished";
      const wantDrafts = (features.drafts !== false) && filters.status !== "published" &&
        !filters.revisit && !filters.review && !filters.lifecycle && !activeContextRef;
      const docQuery: Record<string, string> = {};
      if (filters.project_id) docQuery.project_id = filters.project_id;
      if (filters.lifecycle) docQuery.lifecycle = filters.lifecycle;
      if (filters.review) docQuery.review = filters.review;
      if (filters.revisit) docQuery.revisit = filters.revisit;
      if (filters.document_purpose) docQuery.document_purpose = filters.document_purpose;
      if (activeContextRef) docQuery.context_ref = activeContextRef;
      if (append && curDoc) docQuery.cursor = curDoc;

      const draftQuery: Record<string, string> = {};
      if (filters.project_id) draftQuery.project_id = filters.project_id;
      if (append && curDraft) draftQuery.cursor = curDraft;

      const [projRes, docRes, draftRes] = await Promise.all([
        append ? Promise.resolve(undefined) : client.projects().catch(() => ({items: [], next_cursor: null})),
        wantDocs && (!append || curDoc) ? client.documents(docQuery) : Promise.resolve(undefined),
        wantDrafts && (!append || curDraft) ? client.drafts(draftQuery) : Promise.resolve(undefined),
      ]);
      if (ticket !== seq.current) return;
      if (projRes) setProjects(projRes.items);
      if (wantDocs && docRes) {
        setDocs(prev => (append ? [...prev, ...docRes.items] : docRes.items));
        setDocCursor(docRes.next_cursor);
      } else if (!wantDocs) {
        setDocs([]);
        setDocCursor(null);
      }
      if (wantDrafts && draftRes) {
        setDrafts(prev => (append ? [...prev, ...draftRes.items] : draftRes.items));
        setDraftCursor(draftRes.next_cursor);
      } else if (!wantDrafts) {
        setDrafts([]);
        setDraftCursor(null);
      }
    } catch (err) {
      if (ticket !== seq.current) return;
      if (err instanceof LibraryReadError && (err.status === 401 || err.status === 403)) {
        setDocs([]);
        setDrafts([]);
        setDocCursor(null);
        setDraftCursor(null);
      }
      setError({
        message: "라이브러리 목록을 불러오지 못했습니다.",
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    } finally {
      if (ticket === seq.current) {
        lastLoadedAt.current = Date.now();
        setLoading(false);
        setLoadingMore(false);
      }
    }
  }

  const runLoadRef = useRef(runLoad);
  runLoadRef.current = runLoad;

  function load(append = false, curDoc?: string | null, curDraft?: string | null) {
    if (append) {
      if (inFlight.current) return Promise.resolve();
      return runLoadRef.current(true, curDoc, curDraft);
    }
    if (debounceTimer.current !== undefined) {
      clearTimeout(debounceTimer.current);
      debounceTimer.current = undefined;
    }
    if (inFlight.current) {
      trailing.current = true;
      return inFlight.current;
    }
    inFlight.current = (async () => {
      do {
        trailing.current = false;
        lastLoadedAt.current = Date.now();
        await runLoadRef.current(false);
      } while (trailing.current);
    })().finally(() => { inFlight.current = undefined; });
    return inFlight.current;
  }

  useEffect(() => {
    seq.current++;
    lastLoadedAt.current = 0;
    setDocs([]);
    setDrafts([]);
    setDocCursor(null);
    setDraftCursor(null);
    void load(false);
    const unregister = register(async event => {
      const elapsed = Date.now() - lastLoadedAt.current;
      if (event !== "resync.required" && elapsed < 150) {
        if (debounceTimer.current === undefined) {
          debounceTimer.current = setTimeout(() => {
            debounceTimer.current = undefined;
            void load(false);
          }, 150 - elapsed);
        }
        return;
      }
      await load(false);
    });
    return () => {
      seq.current++;
      if (debounceTimer.current !== undefined) {
        clearTimeout(debounceTimer.current);
        debounceTimer.current = undefined;
      }
      unregister();
    };
  }, [
    client,
    filters.status, filters.project_id, filters.lifecycle, filters.review, filters.revisit, filters.document_purpose, filters.context_ref,
    features.drafts, features.context_refs, register,
  ]);

  const showContextRefFilter = features.context_refs === true;
  function applyContextRefFilter(event: FormEvent) {
    event.preventDefault();
    const trimmed = contextRefInput.trim();
    if (!trimmed) {
      setContextRefInvalid(false);
      if (filters.context_ref) onFiltersChange({...filters, context_ref: ""});
      return;
    }
    if (!isStrictPublicContextRef(trimmed)) {
      setContextRefInvalid(true);
      return;
    }
    setContextRefInvalid(false);
    onFiltersChange({...filters, context_ref: trimmed});
  }

  const entries = mergeCatalogEntries(filters.status, docs, drafts);
  const projectMap = new Map(projects.map(p => [p.project_id, p.name]));
  const hasMore = Boolean(docCursor || draftCursor);

  function openLink(subpath: string) {
    return (event: React.MouseEvent<HTMLAnchorElement>) => {
      if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      onOpenPath(subpath);
    };
  }

  return <section aria-label="통합 라이브러리">
    <div className="library-toolbar">
      <div className="library-segment" role="group" aria-label="문서 상태">
        {([
          ["published", "발행됨"],
          ["unpublished", "미발행"],
          ["all", "전체"],
        ] as const).map(([value, label]) => (
          <button
            key={value}
            type="button"
            aria-pressed={filters.status === value}
            onClick={() => onFiltersChange({...filters, status: value})}
          >
            {label}
          </button>
        ))}
      </div>
      <label>
        프로젝트
        <select value={filters.project_id} onChange={e => onFiltersChange({...filters, project_id: e.target.value})}>
          <option value="">전체 프로젝트</option>
          {projects.map(project => <option key={project.project_id} value={project.project_id}>{project.name}</option>)}
        </select>
      </label>
      <label>
        검토
        <select value={filters.review} onChange={e => onFiltersChange({...filters, review: e.target.value})}>
          <option value="">전체</option>
          <option value="unreviewed">미검토</option>
          <option value="reviewing">검토 중</option>
          <option value="reviewed">검토 완료</option>
        </select>
      </label>
      <label>
        목적
        <select value={filters.document_purpose} onChange={e => onFiltersChange({...filters, document_purpose: e.target.value})}>
          <option value="">전체</option>
          <option value="plan">계획</option>
          <option value="result_report">결과 보고</option>
          <option value="decision_request">결정 요청</option>
          <option value="investigation">조사</option>
          <option value="explanation">설명</option>
          <option value="unclassified">미분류</option>
        </select>
      </label>
      {features.revisit !== false && (
        <label className="read-checkbox">
          <input
            type="checkbox"
            checked={filters.revisit === "true"}
            onChange={e => onFiltersChange({...filters, revisit: e.target.checked ? "true" : ""})}
          />
          다시 볼 문서만
        </label>
      )}
    </div>

    {showContextRefFilter && <form className="gul-corr-filter" onSubmit={applyContextRefFilter} data-library-context-filter="documents">
      <label className="read-field">
        <span>{correlationCopy.libraryFilter.label}</span>
        <input
          type="text"
          value={contextRefInput}
          placeholder={correlationCopy.libraryFilter.placeholder}
          aria-invalid={contextRefInvalid || undefined}
          onChange={e => { setContextRefInput(e.target.value); setContextRefInvalid(false); }}
        />
      </label>
      <button type="submit">{correlationCopy.libraryFilter.apply}</button>
      {(contextRefInput !== "" || Boolean(filters.context_ref)) && (
        <button type="button" onClick={() => {
          setContextRefInput("");
          setContextRefInvalid(false);
          if (filters.context_ref) onFiltersChange({...filters, context_ref: ""});
        }}>
          {correlationCopy.libraryFilter.clear}
        </button>
      )}
      {contextRefInvalid && <p className="gul-corr-filter-error" role="status" data-context-filter-error="true">
        {correlationCopy.libraryFilter.invalid}
      </p>}
    </form>}

    {features.context_refs === true && Boolean(filters.context_ref) && filters.status !== "published" && (
      <p className="gul-corr-note" role="status" data-library-drafts-hidden="true">
        {correlationCopy.libraryFilter.draftsHidden}
      </p>
    )}

    {error && <ErrorCard message={error.message} error={error.meta} />}
    {loading && <p role="status">라이브러리 목록을 불러오는 중입니다.</p>}
    {!loading && !error && entries.length === 0 && <p role="status">표시할 문서가 없습니다.</p>}

    {!loading && entries.length > 0 && <>
      <table className="library-catalog-table">
        <thead>
          <tr>
            <th>제목</th>
            <th>상태</th>
            <th>프로젝트</th>
            <th>검토·표시</th>
            <th>동작</th>
          </tr>
        </thead>
        <tbody>
          {entries.map(entry => {
            if (entry.kind === "published") {
              const ver = entry.doc.latest_version_id;
              const readerSub = ver ? `/reader?${new URLSearchParams({document_id: entry.doc.document_id, version_id: ver})}` : "";
              const versionsSub = `/documents/${entry.doc.document_id}/versions`;
              return <tr key={entry.key} data-testid="library-document">
                <td>
                  {readerSub
                    ? <a href={base + readerSub} onClick={openLink(readerSub)}>{entry.title}</a>
                    : <span>{entry.title}</span>}
                </td>
                <td><span className="library-badge">발행됨</span></td>
                <td>{entry.projectName ?? projectMap.get(entry.projectId) ?? entry.projectId}</td>
                <td>
                  {entry.reviewState ? (reviewLabel[entry.reviewState] ?? entry.reviewState) : "-"}
                  {entry.revisit && <> · <span className="library-badge">다시 보기</span></>}
                </td>
                <td>
                  <a href={base + versionsSub} onClick={openLink(versionsSub)}>버전 보기</a>
                </td>
              </tr>;
            }
            const draftSub = `/drafts/${entry.draft.draft_id}`;
            return <tr key={entry.key} data-testid="library-draft">
              <td>
                <a href={base + draftSub} onClick={openLink(draftSub)}>{entry.title}</a>
                {entry.draft.default_page && <div className="read-muted">{entry.draft.default_page}</div>}
              </td>
              <td>
                <span className="library-badge">미발행</span>{" "}
                <span>{draftStateLabel[entry.draft.state] ?? entry.draft.state}</span>
              </td>
              <td>{entry.projectName ?? projectMap.get(entry.projectId) ?? entry.projectId}</td>
              <td>리비전 {entry.draft.revision}</td>
              <td>
                <a href={base + draftSub} onClick={openLink(draftSub)}>초안 열기</a>
              </td>
            </tr>;
          })}
        </tbody>
      </table>

      <ul className="library-catalog-cards">
        {entries.map(entry => {
          if (entry.kind === "published") {
            const ver = entry.doc.latest_version_id;
            const readerSub = ver ? `/reader?${new URLSearchParams({document_id: entry.doc.document_id, version_id: ver})}` : "";
            const versionsSub = `/documents/${entry.doc.document_id}/versions`;
            return <li key={entry.key} className="library-catalog-card" data-testid="library-document-card">
              <div><span className="library-badge">발행됨</span> {entry.revisit && <span className="library-badge">다시 보기</span>}</div>
              <strong>
                {readerSub
                  ? <a href={base + readerSub} onClick={openLink(readerSub)}>{entry.title}</a>
                  : entry.title}
              </strong>
              <span>{entry.projectName ?? projectMap.get(entry.projectId) ?? entry.projectId} · {entry.reviewState ? (reviewLabel[entry.reviewState] ?? entry.reviewState) : "-"}</span>
              <a href={base + versionsSub} onClick={openLink(versionsSub)}>버전 보기</a>
            </li>;
          }
          const draftSub = `/drafts/${entry.draft.draft_id}`;
          return <li key={entry.key} className="library-catalog-card" data-testid="library-draft-card">
            <div><span className="library-badge">미발행</span> {draftStateLabel[entry.draft.state] ?? entry.draft.state}</div>
            <strong><a href={base + draftSub} onClick={openLink(draftSub)}>{entry.title}</a></strong>
            <span>{entry.projectName ?? projectMap.get(entry.projectId) ?? entry.projectId} · 리비전 {entry.draft.revision}</span>
            {entry.draft.default_page && <span>{entry.draft.default_page}</span>}
          </li>;
        })}
      </ul>
    </>}

    {hasMore && <button type="button" disabled={loading || loadingMore} onClick={() => void load(true, docCursor, draftCursor)}>{copy.more}</button>}
  </section>;
}
