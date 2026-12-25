import {useCallback, useEffect, useRef, useState, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {CorrelationLinks} from "./components/correlation-links";
import {PageHeader} from "./components/page-header";
import {isStrictPublicContextRef} from "./correlation-client";
import {correlationCopy, libraryCopy, libraryConsoleCopy as copy} from "./i18n/ko";
import {UnifiedLibraryCatalog, type CatalogFilters} from "./library/catalog";
import {createHaeryongClient, createPositionSaver, readLibraryBootstrap, resumeLibrarySelection, LibraryReadError, type ConsoleClient} from "./library/client";
import {DraftReaderView, ensurePendingHistorySync, syncPendingHistoryState} from "./library/draft-reader";
import {LibraryJobs} from "./library/jobs";
import {LibraryPanels, useLibraryPanel} from "./library/panels";
import {PublishedReaderView} from "./library/published-reader";
import {LibrarySearch} from "./library/search";
import {WikiManagerView} from "./library/wiki-manager";
import type {LibraryDocument, LibraryFeatures, LibraryProject, LibraryVersion} from "./library/types";
import {createLibraryTransport, type LibraryRequest} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {
  consolePage, libraryConsoleBase, libraryConsoleRoute, libraryConsoleSection,
  librarySelectionHash, libraryViewURL, preservedHistoryState, type LibraryCatalogStatus,
} from "./read-router";
import {useToolHealth} from "./tool-health";

type Navigate = (event: MouseEvent<HTMLAnchorElement>) => void;
type Reader = NonNullable<NonNullable<ReturnType<typeof libraryConsoleRoute>>["reader"]>;

function catalogFiltersFromLocation(routeUrl: string): CatalogFilters {
  const qs = new URLSearchParams(routeUrl.split("?")[1] ?? "");
  const rawStatus = qs.get("status");
  const status: LibraryCatalogStatus = rawStatus === "unpublished" || rawStatus === "all" ? rawStatus : "published";
  const rawContextRef = qs.get("context_ref") ?? "";
  return {
    status,
    project_id: qs.get("project_id") ?? "",
    lifecycle: qs.get("lifecycle") ?? "",
    review: qs.get("review") ?? "",
    revisit: qs.get("revisit") ?? "",
    document_purpose: qs.get("document_purpose") ?? "",
    context_ref: rawContextRef && isStrictPublicContextRef(rawContextRef) ? rawContextRef : "",
  };
}

function maintenanceContextRefFromLocation(routeUrl: string): string {
  const qs = new URLSearchParams(routeUrl.split("?")[1] ?? "");
  const raw = qs.get("context_ref") ?? "";
  return raw && isStrictPublicContextRef(raw) ? raw : "";
}

function catalogSubpathFromFilters(filters: CatalogFilters) {
  const qs = new URLSearchParams();
  if (filters.status !== "published") qs.set("status", filters.status);
  if (filters.project_id) qs.set("project_id", filters.project_id);
  if (filters.lifecycle) qs.set("lifecycle", filters.lifecycle);
  if (filters.review) qs.set("review", filters.review);
  if (filters.revisit) qs.set("revisit", filters.revisit);
  if (filters.document_purpose) qs.set("document_purpose", filters.document_purpose);
  if (filters.context_ref && isStrictPublicContextRef(filters.context_ref)) qs.set("context_ref", filters.context_ref);
  return qs.size ? "?" + qs.toString() : "";
}

export function LibraryFrame({clients, request, workspace, locationKey, navigate, libraryUnavailable, desktop}: {
  clients: ReadClients; request: LibraryRequest; workspace?: string | undefined; locationKey?: string | undefined; navigate: Navigate; libraryUnavailable: boolean; desktop?: boolean;
}) {
  const tools = useToolHealth(clients, "haeryong", workspace);
  const health = tools.data?.tools.find(tool => tool.toolId === "haeryong")?.health;
  const connect = !tools.isError && (health === "compatible" || health === "busy");
  const bootstrap = useQuery({
    queryKey: ["library", workspace, "bootstrap"], enabled: connect, retry: false, refetchOnWindowFocus: false,
    queryFn: async ({signal}) => {
      const client = createHaeryongClient(request,workspace,signal);
      const caps = await client.capabilities();
      try {
        const info = await client.read<{state?: string; control_ready?: boolean; storage?: {ready?: boolean; state?: string}}>("/status");
        if (info.state === "busy" || info.storage?.state === "busy") return {...caps,busy:true};
        if (info.control_ready === false || info.storage?.ready === false) throw new LibraryReadError("unavailable");
        return {...caps,busy:false};
      } catch (error) {
        if (error instanceof LibraryReadError && error.state === "busy") return {...caps,busy:true};
        throw error;
      }
    },
  });
  const state = tools.isPending ? "loading" : health === "unregistered" ? "unregistered" :
    health === "incompatible" || health === "target_incompatible" ? "incompatible" : health === "busy" ? "busy" :
      !connect ? "unavailable" : bootstrap.isError ?
        bootstrap.error instanceof LibraryReadError ? bootstrap.error.state : "unavailable" : "loading";
  const statusError = tools.isError
    ? extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")
    : bootstrap.isError
      ? (bootstrap.error instanceof LibraryReadError
          ? bootstrap.error.metadata
          : extractConnectErrorMetadata(bootstrap.error, "/gul.v2.Library/Console"))
      : undefined;

  return <section className="read-form-card library-console">
    {libraryUnavailable && <p role="alert">{libraryCopy.desktopUnavailable}</p>}
    {connect && bootstrap.data && !bootstrap.isError ?
      <>{(health === "busy" || bootstrap.data.busy) && <p role="status" data-library-state="busy">{libraryCopy.busy}</p>}
        <GulNativeLibrary
          key={bootstrap.data.library_id + ":" + bootstrap.data.runtime_generation + ":" + (workspace ?? "")}
          request={request}
          workspace={workspace ?? ""}
          locationKey={locationKey}
          clients={clients}
          features={bootstrap.data.features}
          navigate={navigate}
          desktop={desktop === true}
          reset={() => void bootstrap.refetch()}
        /></> :
      <><h1>{libraryCopy.title}</h1>
        {statusError
          ? <div data-library-state={state}><ErrorCard message={libraryCopy[state]} error={statusError} className="read-banner" /></div>
          : <p role="status" data-library-state={state}>{libraryCopy[state]}</p>}
        <button type="button" onClick={() => {void tools.refetch();if(connect) void bootstrap.refetch();}}
          disabled={tools.isFetching || bootstrap.isFetching}>{libraryCopy.retry}</button></>}
  </section>;
}

function GulNativeLibrary({request, workspace, locationKey, features, navigate, desktop, reset, clients}: {
  request: LibraryRequest; workspace: string; locationKey?: string | undefined; features: LibraryFeatures; navigate: Navigate; desktop: boolean; reset(): void; clients: ReadClients;
}) {
  const [client, setClient] = useState<ConsoleClient>();
  const [route, setRoute] = useState<ReturnType<typeof libraryConsoleRoute>>();
  const [projects, setProjects] = useState<LibraryProject[]>();
  const [docVersions, setDocVersions] = useState<{documentId: string; items: LibraryVersion[]}>();
  const [docDetail, setDocDetail] = useState<LibraryDocument>();
  const [versionResolveError, setVersionResolveError] = useState<{versionId: string; message: string; meta?: ObservedErrorMetadata}>();
  const refresh = useRef(new Set<(type: string) => Promise<void>>());
  const resetRef = useRef(reset);
  resetRef.current = reset;
  const base = libraryConsoleBase(workspace);
  const reader = route?.reader;
  const readerKey = reader ? `${reader.document}:${reader.version}` : "";
  const panels = useLibraryPanel(request, workspace, readerKey);
  const register = useCallback((work: (type: string) => Promise<void>) => {
    refresh.current.add(work);
    return () => {refresh.current.delete(work);};
  }, []);

  const openPath = useCallback((subpath: string) => {
    const targetUrl = new URL(base + subpath, location.origin);
    const next = libraryConsoleRoute(targetUrl);
    if (!next || next.scope !== workspace) return;
    if (next.url !== location.pathname + location.search + location.hash) {
      history.pushState(preservedHistoryState(), "", next.url);
    }
    setRoute(next);
  }, [base, workspace]);

  const replacePath = useCallback((subpath: string) => {
    const targetUrl = new URL(base + subpath, location.origin);
    const next = libraryConsoleRoute(targetUrl);
    if (!next || next.scope !== workspace) return;
    if (next.url !== location.pathname + location.search + location.hash) {
      history.replaceState(history.state, "", next.url);
    }
    setRoute(previous => previous?.url === next.url ? previous : next);
  }, [base, workspace]);

  useEffect(() => {
    const controller = new AbortController();
    ensurePendingHistorySync();
    const bound = createHaeryongClient(request, workspace, controller.signal);
    const initial = libraryConsoleRoute(location);
    if (!initial || initial.scope !== workspace) return;
    if (initial.url !== location.pathname + location.search + location.hash) {
      history.replaceState(history.state, "", initial.url);
    }
    setClient(() => bound);
    setRoute(initial);

    let synced = false;
    let backoffMs = 300;
    const transport = createLibraryTransport(request, workspace, controller.signal, async event => {
      const callbacks = [...refresh.current];
      await Promise.all(callbacks.map(work => work(event)));
      if (event === "resync.required" && synced) resetRef.current();
    });

    // Pump Console SSE invalidation frames so active catalogs/readers stay synced.
    let activeCursor: string | null = null;
    void (async () => {
      while (!controller.signal.aborted) {
        try {
          const streamResp = await transport.events({cursor: activeCursor, signal: controller.signal});
          if (!streamResp.ok || !streamResp.body) {
            if (streamResp.status === 401 || streamResp.status === 403) break;
            await streamResp.body?.cancel().catch(() => {});
          } else {
            const sseReader = streamResp.body.getReader();
            const decoder = new TextDecoder();
            let buf = "";
            while (!controller.signal.aborted) {
              const {done, value} = await sseReader.read();
              if (done) break;
              buf += decoder.decode(value, {stream: true});
              let nl: number;
              while ((nl = buf.indexOf("\n\n")) >= 0) {
                const frame = buf.slice(0, nl);
                buf = buf.slice(nl + 2);
                const idMatch = /(?:^|\n)id: ([^\n]+)(?:\n|$)/.exec(frame);
                const isResync = /(?:^|\n)event: resync\.required(?:\n|$)/.test(frame);
                const isInvalidated = /(?:^|\n)event: library\.invalidated(?:\n|$)/.test(frame);
                if (idMatch?.[1]) {
                  activeCursor = idMatch[1];
                } else if (isResync) {
                  const dataLine = /(?:^|\n)data: ([^\n]+)(?:\n|$)/.exec(frame)?.[1];
                  if (dataLine) {
                    try {
                      const parsed = JSON.parse(dataLine) as {resume_cursor?: unknown};
                      if (typeof parsed.resume_cursor === "string" && parsed.resume_cursor) {
                        activeCursor = parsed.resume_cursor;
                      }
                    } catch {}
                  }
                }
                if (idMatch?.[1] || isResync || isInvalidated) {
                  synced = true;
                  backoffMs = 300;
                }
              }
            }
            await sseReader.cancel().catch(() => {});
          }
        } catch {
          // Reconnect with backoff when stream closes.
        }
        if (!controller.signal.aborted) {
          await new Promise(resolve => setTimeout(resolve, backoffMs));
          backoffMs = Math.min(backoffMs * 2, 3000);
        }
      }
    })();

    function syncFromLocation() {
      syncPendingHistoryState();
      const next = libraryConsoleRoute(location);
      if (next?.scope === workspace) {
        setRoute(previous => previous?.url === next.url ? previous : next);
      }
    }
    window.addEventListener("popstate", syncFromLocation);
    window.addEventListener("hashchange", syncFromLocation);
    return () => {
      controller.abort();
      window.removeEventListener("popstate", syncFromLocation);
      window.removeEventListener("hashchange", syncFromLocation);
    };
  }, [request, workspace, base]);

  const section = route ? libraryConsoleSection(route, base) : "catalog";
  const pathParts = (route?.url.split("?")[0] ?? "").slice(base.length).split("/");
  const versionsDocId = section === "versions" ? pathParts[2] : undefined;
  const resolveVersionId = section === "version-resolve" ? route?.versionResolve?.versionId : undefined;

  // Amendment 2: sync internal Library route when same-workspace SPA navigate() updates location.
  useEffect(() => {
    if (locationKey === undefined) return;
    const next = libraryConsoleRoute(location);
    if (next && next.scope === workspace) {
      setRoute(previous => previous?.url === next.url ? previous : next);
    }
  }, [locationKey, workspace]);

  useEffect(() => {
    if (!client || section !== "projects") return;
    let active = true;
    void client.projects().then(res => { if (active) setProjects(res.items); }).catch(() => {});
    return () => { active = false; };
  }, [client, section]);

  // Amendment 3: also fetch documentDetail on cold /documents/<id>/versions deep-links
  // so host passive indexing completes before CorrelationLinks queries.
  useEffect(() => {
    if (!client || section !== "versions" || !versionsDocId) return;
    let active = true;
    setDocDetail(prev => prev?.document_id === versionsDocId ? prev : undefined);
    void Promise.allSettled([
      client.documentVersions(versionsDocId),
      client.documentDetail(versionsDocId),
    ]).then(([versRes, detailRes]) => {
      if (!active) return;
      if (versRes.status === "fulfilled") setDocVersions({documentId: versionsDocId, items: versRes.value.items});
      if (detailRes.status === "fulfilled") setDocDetail(detailRes.value);
    });
    return () => { active = false; };
  }, [client, section, versionsDocId]);

  // Amendment 3: resolve /versions/<uuid> deep-links to /reader?document_id=...&version_id=...
  // without mounting Catalog/Panels/Jobs.
  useEffect(() => {
    if (!client || section !== "version-resolve" || !resolveVersionId) return;
    let active = true;
    setVersionResolveError(undefined);
    void client.versionDetail(resolveVersionId).then(version => {
      if (!active) return;
      if (version.document_id && version.version_id) {
        const qs = new URLSearchParams({document_id: version.document_id, version_id: version.version_id});
        replacePath(`/reader?${qs}`);
      } else {
        setVersionResolveError({versionId: resolveVersionId, message: correlationCopy.libraryFilter.versionResolveFailed});
      }
    }).catch(err => {
      if (!active) return;
      setVersionResolveError({
        versionId: resolveVersionId,
        message: correlationCopy.libraryFilter.versionResolveFailed,
        ...(err instanceof LibraryReadError && err.metadata ? {meta: err.metadata} : {}),
      });
    });
    return () => { active = false; };
  }, [client, section, resolveVersionId, replacePath]);

  const filters = section === "catalog" ? catalogFiltersFromLocation(route?.url ?? base) : catalogFiltersFromLocation(base);
  const maintenanceContextRef = section === "maintenance" ? maintenanceContextRefFromLocation(route?.url ?? base) : "";
  const maintenanceJobId = section === "maintenance" ? route?.job?.jobId : undefined;
  const triggerRefresh = useCallback(() => {
    void Promise.all([...refresh.current].map(work => work("library.invalidated")));
  }, []);

  return <>
    <PageHeader kicker="Gul v0.2" title={libraryCopy.title} />
    <nav className="library-nav" aria-label="라이브러리 영역">
      {([
        ["catalog", "", "문서"],
        ["projects", "/projects", "프로젝트"],
        ["maintenance", "/maintenance", "작업"],
        ["trash", "/trash", "휴지통"],
        ["wiki", "/wiki", "Wiki Manager"],
      ] as const).map(([key, sub, label]) => (
        <a
          key={key}
          href={base + sub}
          aria-current={section === key ? "page" : undefined}
          onClick={e => {
            if (e.button || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
            e.preventDefault();
            openPath(sub);
          }}
        >
          {label}
        </a>
      ))}
    </nav>

    <p className="library-console-scope">{copy.scope}</p>

    {client && section === "catalog" && <>
      {features.search && <LibrarySearch client={client} base={base} open={openPath} />}
      <UnifiedLibraryCatalog
        client={client}
        base={base}
        features={features}
        filters={filters}
        onFiltersChange={next => openPath(catalogSubpathFromFilters(next))}
        onOpenPath={openPath}
        register={register}
      />
    </>}

    {client && section === "projects" && <section aria-label="라이브러리 프로젝트">
      <h2>프로젝트</h2>
      {!projects ? <p role="status">프로젝트 목록을 불러오는 중입니다.</p> :
        projects.length === 0 ? <p>등록된 프로젝트가 없습니다.</p> :
        <ul>{projects.map(project => (
          <li key={project.project_id}>
            <button type="button" onClick={() => openPath("?" + new URLSearchParams({project_id: project.project_id}))}>
              {project.name}
            </button>
          </li>
        ))}</ul>}
    </section>}

    {client && section === "version-resolve" && resolveVersionId && <section aria-label={correlationCopy.libraryFilter.versionResolving} data-library-version-resolve={resolveVersionId}>
      <button type="button" onClick={() => openPath("")}>목록으로</button>
      {versionResolveError?.versionId === resolveVersionId
        ? <ErrorCard message={versionResolveError.message} error={versionResolveError.meta} />
        : <p role="status">{correlationCopy.libraryFilter.versionResolving}</p>}
    </section>}

    {client && section === "versions" && versionsDocId && <section aria-label="문서 버전 목록">
      <button type="button" onClick={() => openPath("")}>목록으로</button>
      <h2>{docDetail?.document_id === versionsDocId && docDetail.title ? `${docDetail.title} · 버전 목록` : "버전 목록"}</h2>
      <CorrelationLinks
        client={clients.correlation}
        request={{
          tool: "haeryong",
          kind: "document",
          record_id: versionsDocId,
          ...(workspace ? {workspace_id: workspace} : {}),
          active_tool: "haeryong",
        }}
        enabled={Boolean(docDetail && docDetail.document_id === versionsDocId)}
        navigate={navigate}
        currentLibraryWorkspace={workspace}
      />
      {docVersions?.documentId !== versionsDocId ? <p role="status">버전 목록을 불러오는 중입니다.</p> :
        <ul className="gul-list-stack library-versions-list">{docVersions.items.map(ver => (
          <li key={ver.version_id}>
            <button type="button" onClick={() => openPath(`/reader?${new URLSearchParams({document_id: versionsDocId, version_id: ver.version_id})}`)}>
              v{ver.sequence} · {ver.title_snapshot ?? ver.version_id}
            </button>
          </li>
        ))}</ul>}
    </section>}

    {client && section === "reader" && reader && (
      <PublishedReaderView
        key={`${workspace}:${reader.document}:${reader.version}`}
        request={request}
        client={client}
        workspace={workspace}
        base={base}
        documentId={reader.document}
        versionId={reader.version}
        page={reader.page ?? undefined}
        query={reader.query}
        fragment={reader.fragment}
        region={reader.region ?? undefined}
        resume={reader.resume ?? undefined}
        features={features}
        desktop={desktop}
        panel={panels.panel}
        note={panels.note}
        deleteNote={panels.panel?.caps.note_delete ? panels.deleteNote : undefined}
        clearNote={panels.clearNote}
        stepUp={clients.stepUp}
        correlationClient={clients.correlation}
        navigate={navigate}
        onOpenPath={openPath}
        onReplacePath={replacePath}
        register={register}
        onChanged={intent => {
          if (intent?.kind === "trash") openPath("");
          triggerRefresh();
        }}
        readerControls={<ReaderControls key={"position:" + reader.version} request={request} client={client} reader={reader} navigate={navigate}
          desktop={desktop} open={openPath} />}
      />
    )}

    {client && section === "draft" && route?.draft && (
      <DraftReaderView
        key={`${workspace}:${route.draft.draftId}`}
        request={request}
        client={client}
        workspace={workspace}
        base={base}
        draftId={route.draft.draftId}
        page={route.draft.page ?? undefined}
        desktop={desktop}
        correlationClient={clients.correlation}
        navigate={navigate}
        onOpenPath={openPath}
        onReplacePath={replacePath}
        register={register}
        onChanged={triggerRefresh}
      />
    )}

    {client && section === "wiki" && (
      <WikiManagerView
        request={request}
        client={client}
        workspace={workspace}
        desktop={desktop}
        stepUp={clients.stepUp}
        onOpenPath={openPath}
      />
    )}

    {client && (section === "catalog" || section === "trash" || section === "maintenance") && panels.panel && (
      <LibraryPanels panel={panels.panel} client={client} reader={reader} note={panels.note}
        desktop={desktop} register={register} stepUp={clients.stepUp} changed={intent => {
          if (intent?.kind === "trash") openPath("");
          triggerRefresh();
        }} />
    )}

    {client && (section === "maintenance" || section === "catalog") && <LibraryJobs
      client={client}
      register={register}
      features={features}
      workspace={workspace}
      correlationClient={clients.correlation}
      navigate={navigate}
      contextRef={section === "maintenance" ? maintenanceContextRef : ""}
      onContextRefChange={section === "maintenance" ? (nextRef => {
        const qs = nextRef ? "?" + new URLSearchParams({context_ref: nextRef}) : "";
        openPath("/maintenance" + qs);
      }) : undefined}
      selectedJobId={maintenanceJobId}
      onSelectJob={jobId => {
        const qs = section === "maintenance" && maintenanceContextRef ? "?" + new URLSearchParams({context_ref: maintenanceContextRef}) : "";
        openPath(jobId ? `/maintenance/jobs/${jobId}${qs}` : `/maintenance${qs}`);
      }}
    />}
  </>;
}

export function ReaderControls({request, client, reader, navigate, desktop, open}: {
  request: LibraryRequest; client: ConsoleClient; reader: Reader; navigate: Navigate; desktop: boolean; open(path: string): void;
}) {
  const [notice,setNotice] = useState<"saved" | "conflict" | "uncertain">();
  const [noticeError,setNoticeError] = useState<ObservedErrorMetadata>();
  const [version,setVersion] = useState<{version_id:string; document_id:string; default_page:string | null}>();
  const saver = useRef<ReturnType<typeof createPositionSaver>>(undefined);
  const [selectedPage,setSelectedPage] = useState<{urlPage: string | undefined; page: string | null}>();
  useEffect(() => {
    let mounted = true;
    saver.current = createPositionSaver(client,reader.version,(state, meta) => {
      if(!mounted) return;
      setNotice(state);
      setNoticeError(state === "saved" ? undefined : meta);
    });
    void client.read<NonNullable<typeof version>>("/versions/"+reader.version).then(value => {
      if(mounted) setVersion(value);
    }).catch(() => {});
    return () => {mounted=false;};
  },[client,reader.version]);

  useEffect(() => {
    const controller = new AbortController();
    void readLibraryBootstrap(request, {...reader, page:reader.page ?? ""}, controller.signal).then(result => {
      if (!controller.signal.aborted) setSelectedPage({urlPage:reader.page,page:result.page});
    }).catch(() => {});
    return () => controller.abort();
  },[request,reader.document,reader.version,reader.workspace,reader.page]);

  function selection(pick: Reader | undefined) {
    if (!pick || version?.document_id !== pick.document || version.version_id !== pick.version) return undefined;
    const page = selectedPage?.urlPage === pick.page
      ? selectedPage?.page
      : consolePage(pick.page) ? pick.page
      : consolePage(selectedPage?.page) ? selectedPage?.page : undefined;
    if (!consolePage(page)) return undefined;
    return {...pick, page};
  }
  const pick = selection(reader);
  const current = () => {
    const next = selection(libraryConsoleRoute(location)?.reader);
    return next?.version === reader.version && next.workspace === reader.workspace ? next : undefined;
  };

  async function resume() {
    const live = libraryConsoleRoute(location)?.reader;
    if (!live || live.version !== reader.version || live.workspace !== reader.workspace || version?.document_id !== live.document) return;
    try {
      const {value} = await client.position(reader.version);
      setNotice(undefined);
      setNoticeError(undefined);
      const route = libraryConsoleRoute(location)?.reader;
      const target = resumeLibrarySelection(live, value);
      if (!target || route?.version !== live.version || route.document !== live.document || route.workspace !== live.workspace) return;
      const search = new URLSearchParams({page:target.page});
      if (target.query) search.set("page_query",target.query);
      if (target.fragment) search.set("page_fragment",target.fragment);
      open("/documents/"+target.document+"/versions/"+target.version+"?"+search+librarySelectionHash(target));
    } catch (error) {
      setNotice("uncertain");
      setNoticeError(error instanceof LibraryReadError ? error.metadata : undefined);
    }
  }

  return <section className="library-panel library-reader-controls">
    {pick && <button type="button" onClick={() => {const next=current();if(next) void saver.current?.(next,true);}}>{copy.savePosition}</button>}
    <button type="button" onClick={() => void resume()}>{copy.resume}</button>
    {notice && (noticeError
      ? <ErrorCard message={copy[notice]} error={noticeError} />
      : <p role="status">{copy[notice]}</p>)}
  </section>;
}
