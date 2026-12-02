import {useEffect, useRef, useState, type MouseEvent, type ReactNode} from "react";
import {useInfiniteQuery, useQuery, useQueryClient} from "@tanstack/react-query";
import {libraryCopy as copy} from "./i18n/ko";
import {createHaeryongClient, LibraryReadError, libraryAllows} from "./library/client";
import type {AnnotationView, DocumentView, LibraryAvailability, ListPage, SearchHit, VersionView} from "./library/types";
import type {LibraryCockpitRequest} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {libraryId, libraryPage, libraryViewURL} from "./read-router";
import {useToolHealth} from "./tool-health";

type State = "loading" | "unregistered" | "unavailable" | "incompatible" | "busy" | "empty";
type Navigate = (event: MouseEvent<HTMLAnchorElement>) => void;
type Client = ReturnType<typeof createHaeryongClient>;
type ReadClient = (signal?: AbortSignal, after?: string) => Client;
type Selection = {document: string; version?: string; page?: string; title: string};

function status(error: unknown): State {
  return error instanceof LibraryReadError ? error.state : "unavailable";
}

export function libraryHandoff(version: VersionView | undefined, selected: Selection, workspace = "") {
  if (!version || version.document_id !== selected.document || !libraryId(version.document_id) || !libraryId(version.version_id)) return undefined;
  const page = selected.page ?? version.default_page;
  if (!libraryPage(page)) return undefined;
  return libraryViewURL({document: version.document_id, version: version.version_id, page, workspace, query: "", fragment: ""});
}

function LibraryStatus({state}: {state: State}) {
  return <p role="status" data-library-state={state}>{copy[state]}</p>;
}

export function LibraryNote({note}: {note: Pick<AnnotationView, "body" | "has_body_ref" | "selected_text">}) {
  return <li>{note.has_body_ref ? copy.referencedNote : note.body ?? note.selected_text}</li>;
}

function useLibraryPages<T, TPage extends ListPage<T>>(key: readonly unknown[], enabled: boolean,
  load: (signal: AbortSignal, cursor?: string) => Promise<TPage>) {
  return useInfiniteQuery({
    queryKey: key, enabled, retry: false, refetchOnWindowFocus: false, initialPageParam: undefined as string | undefined,
    queryFn: ({signal, pageParam}) => load(signal, pageParam),
    getNextPageParam: last => last.next_cursor ?? undefined,
  });
}

function More({next, pending, load}: {next: boolean; pending: boolean; load: () => void}) {
  return next ? <button type="button" disabled={pending} onClick={load}>{copy.more}</button> : null;
}

function useLibraryEvents(request: LibraryCockpitRequest, workspace: string | undefined, enabled: boolean) {
  const query = useQueryClient();
  useEffect(() => {
    if (!enabled) return;
    let cursor: string | undefined, retry: ReturnType<typeof setTimeout> | undefined;
    const lifetime = new AbortController();
    const invalidate = () => void query.invalidateQueries({queryKey: ["library", workspace]});
    function watch() {
      const stream = createHaeryongClient(request, workspace, lifetime.signal, cursor).subscribeEvents();
      stream.onCursor?.(next => {cursor = next;});
      stream.onInvalidation?.(invalidate);
      stream.onResync?.(invalidate);
      void stream.closed.catch(() => {}).then(() => {
        if (!lifetime.signal.aborted) retry = setTimeout(watch, 3000);
      });
    }
    watch();
    return () => {lifetime.abort(); clearTimeout(retry);};
  }, [enabled, query, request, workspace]);
}

export function LibraryFrame({clients, request, workspace, navigate, libraryUnavailable}: {
  clients: ReadClients; request: LibraryCockpitRequest; workspace?: string | undefined; navigate: Navigate; libraryUnavailable: boolean;
}) {
  const tools = useToolHealth(clients, "haeryong", workspace);
  const health = tools.data?.tools.find(tool => tool.toolId === "haeryong")?.health;
  const connect = !tools.isError && health === "compatible";
  const scoped: ReadClient = (signal, after) => createHaeryongClient(request, workspace, signal, after);
  const bootstrap = useQuery({
    queryKey: ["library", workspace, "bootstrap"], enabled: connect, retry: false, refetchOnWindowFocus: false,
    queryFn: async ({signal}) => {
      const capability = await scoped(signal).libraryCapabilities();
      if (libraryAllows(capability.library, "library-status")) {
        const info = await scoped(signal).serviceStatus() as {state?: string; control_ready?: boolean; storage?: {ready?: boolean; state?: string}};
        if (info?.state === "busy" || info?.storage?.state === "busy") throw new LibraryReadError("busy");
        if (info?.control_ready === false || info?.storage?.ready === false) throw new LibraryReadError("unavailable");
      }
      return capability;
    },
  });
  const availability = connect && !bootstrap.isError ? bootstrap.data?.library : undefined;
  useLibraryEvents(request, workspace, availability?.events === true);
  const state = tools.isPending ? "loading" : health === "unregistered" ? "unregistered" :
    health === "incompatible" || health === "target_incompatible" ? "incompatible" : health === "busy" ? "busy" :
      !connect ? "unavailable" : bootstrap.isError ? status(bootstrap.error) : "loading";
  const query = useQueryClient();
  function retry() {
    void tools.refetch();
    void query.invalidateQueries({queryKey: ["library", workspace]});
  }
  return <section className="read-form-card">
    <h1>{copy.title}</h1>
    <button type="button" onClick={retry} disabled={tools.isFetching || (connect && bootstrap.isFetching)}>{copy.retry}</button>
    {libraryUnavailable && <p role="alert">{copy.desktopUnavailable}</p>}
    {availability && bootstrap.data ? <LibraryCatalog read={scoped} workspace={workspace} navigate={navigate}
      available={availability} features={bootstrap.data.data.features} /> : <LibraryStatus state={state} />}
  </section>;
}

function LibraryCatalog({read, workspace, navigate, available, features}: {
  read: ReadClient; workspace: string | undefined; navigate: Navigate;
  available: LibraryAvailability; features: Record<string, boolean | undefined>;
}) {
  const [project, selectProject] = useState("");
  const [term, setTerm] = useState("");
  const [submitted, searchFor] = useState("");
  const [selected, select] = useState<Selection>();
  const allowed = (id: string, feature?: string) => libraryAllows(available, id) && (!feature || features[feature] === true);
  const key = ["library", workspace];
  const showProjects = allowed("library-projects"), showDocuments = allowed("library-documents"), showSearch = allowed("library-search", "search");
  const projectId = showProjects && libraryId(project) ? project : undefined;
  const projects = useLibraryPages([...key, "projects"], showProjects, (signal, cursor) => read(signal).listProjects(cursor));
  const documents = useLibraryPages([...key, "documents", projectId], showDocuments,
    (signal, cursor) => read(signal).listDocuments({...projectId && {projectId}, ...cursor !== undefined && {cursor}}));
  const search = useLibraryPages([...key, "search", projectId, submitted], showSearch && submitted !== "",
    (signal, cursor) => read(signal).search({q: submitted, ...projectId && {project_id: projectId}, ...cursor !== undefined && {cursor}}));
  const docRows = documents.data?.pages.flatMap(page => page.items) ?? [];
  const hits = search.data?.pages.flatMap(page => page.items) ?? [];
  function choose(row: DocumentView | SearchHit) {
    if (!libraryId(row.document_id)) return;
    if ("version_id" in row) {
      if (!libraryId(row.version_id)) return;
      select({document: row.document_id, version: row.version_id, ...(libraryPage(row.page_path) ? {page: row.page_path} : {}), title: row.title});
    } else {
      select({document: row.document_id, ...(libraryId(row.latest_version_id) ? {version: row.latest_version_id} : {}), title: row.title});
    }
  }
  return <>
    {!showDocuments && <LibraryStatus state="unavailable" />}
    {showProjects && <section aria-label={copy.projects}>
      <label>{copy.projects} <select value={projectId ?? ""} onChange={event => {selectProject(event.target.value); select(undefined);}}>
        <option value="">{copy.allProjects}</option>
        {projects.data?.pages.flatMap(page => page.items).map(row => <option key={row.project_id} value={row.project_id}>{row.name}</option>)}
      </select></label>
      {projects.isError && <LibraryStatus state={status(projects.error)} />}
      <More next={projects.hasNextPage} pending={projects.isFetching} load={() => void projects.fetchNextPage()} />
    </section>}
    {showSearch && <section aria-label={copy.search}>
      <form role="search" onSubmit={event => {event.preventDefault(); searchFor(term.trim());}}>
        <label>{copy.searchLabel} <input value={term} onChange={event => setTerm(event.target.value)} /></label>
        <button type="submit">{copy.search}</button>
      </form>
      {submitted && (search.isError ? <LibraryStatus state={status(search.error)} /> : search.isPending ?
        <LibraryStatus state="loading" /> : <>
          {search.data?.pages[0]?.index.state === "failed" ? <p role="status">{copy.indexFailed}</p> :
            ["pending", "partial"].includes(search.data?.pages[0]?.index.state ?? "") ? <p role="status">{copy.pendingIndex}</p> :
              hits.length === 0 && !search.hasNextPage ? <p role="status">{copy.noMatches}</p> : null}
          <ul>{hits.map((hit, index) => <li key={index}><button type="button" onClick={() => choose(hit)}>{hit.title}</button>
            {hit.page_path && <span> {hit.page_path}</span>}{hit.snippet && <p>{hit.snippet}</p>}</li>)}</ul>
          <More next={search.hasNextPage} pending={search.isFetching} load={() => void search.fetchNextPage()} />
        </>)}
    </section>}
    {showDocuments && <section aria-label={copy.documents}>
      <h2>{copy.documents}</h2>
      {documents.isError ? <LibraryStatus state={status(documents.error)} /> : documents.isPending ? <LibraryStatus state="loading" /> :
        docRows.length === 0 && !documents.hasNextPage ? <LibraryStatus state="empty" /> : <>
          <ul>{docRows.map(row => <li key={row.document_id}><button type="button" data-library-document={row.document_id} onClick={() => choose(row)}>{row.title}</button></li>)}</ul>
          <More next={documents.hasNextPage} pending={documents.isFetching} load={() => void documents.fetchNextPage()} />
        </>}
    </section>}
    {selected && (showDocuments || showSearch) && <LibraryReading key={JSON.stringify(selected)}
      selected={selected} workspace={workspace} navigate={navigate} read={read} allowed={allowed}
      viewer={available.viewer && features.renderer === true} />}
  </>;
}

type Allows = (id: string, feature?: string) => boolean;
function LibraryReadArea({name, onOpen, children}: {name: string; onOpen: (open: boolean) => void; children: ReactNode}) {
  return <details onToggle={event => onOpen(event.currentTarget.open)}>
    <summary>{name}</summary>
    {children}
  </details>;
}

function LibraryReading({selected, workspace, navigate, read, allowed, viewer}: {
  selected: Selection; workspace: string | undefined; navigate: Navigate; read: ReadClient; allowed: Allows; viewer: boolean;
}) {
  const [chosenVersion, chooseVersion] = useState("");
  const [openAreas, setOpenAreas] = useState<Record<string, boolean>>({});
  const toggle = (area: string) => (open: boolean) => setOpenAreas(current => ({...current, [area]: open}));
  const key = ["library", workspace];
  const common = {retry: false, refetchOnWindowFocus: false};
  const detail = useQuery({...common, queryKey: [...key, "document", selected.document], enabled: allowed("library-document"),
    queryFn: ({signal}) => read(signal).documentDetail(selected.document)});
  const versions = useLibraryPages([...key, "versions", selected.document], allowed("library-versions"),
    (signal, cursor) => read(signal).documentVersions(selected.document, cursor));
  const versionRows = versions.data?.pages.flatMap(page => page.items) ?? [];
  const candidate = chosenVersion || selected.version || detail.data?.latest_version_id || versionRows[0]?.version_id;
  const version = libraryId(candidate) ? candidate : "";
  const loadVersion = allowed("library-version") && version !== "";
  const metadata = useQuery({...common, queryKey: [...key, "version", version], enabled: loadVersion,
    queryFn: ({signal}) => read(signal).versionDetail(version)});
  const showNotes = version !== "" && allowed("library-annotations", "annotations");
  const notes = useLibraryPages([...key, "notes", version], showNotes && !!openAreas.notes, (signal, cursor) => read(signal).annotationList(version, cursor));
  const showReview = version !== "" && allowed("library-review", "review"), showRevisit = allowed("library-revisit", "revisit");
  const review = useQuery({...common, queryKey: [...key, "review", version], enabled: showReview && !!openAreas.review, queryFn: ({signal}) => read(signal).reviewGet(version)});
  const revisit = useQuery({...common, queryKey: [...key, "revisit", selected.document], enabled: showRevisit && !!openAreas.revisit,
    queryFn: ({signal}) => read(signal).revisitGet(selected.document)});
  const showFiles = version !== "" && allowed("library-files", "cursor_files") && allowed("library-file", "streamed_files");
  const files = useLibraryPages([...key, "files", version], showFiles && !!openAreas.files, (signal, cursor) => read(signal).versionFiles(version, cursor));
  const pathSelection = chosenVersion ? {document: selected.document, title: selected.title} : selected;
  const href = viewer && loadVersion && !metadata.isError && metadata.data?.version_id === version ?
    libraryHandoff(metadata.data, pathSelection, workspace) : undefined;
  const noteRows = notes.data?.pages.flatMap(page => page.items) ?? [];
  const detailTitle = allowed("library-document") && !detail.isError ? detail.data?.title : undefined;
  return <section aria-label={copy.reading}>
    <h2>{detailTitle ?? selected.title}</h2>
    {(allowed("library-document") && detail.isError || allowed("library-versions") && versions.isError ||
      loadVersion && metadata.isError) && <LibraryStatus state={status(detail.error ?? versions.error ?? metadata.error)} />}
    {allowed("library-versions") && versionRows.length > 0 && <div>
      <label>{copy.versions} <select value={version} onChange={event => chooseVersion(event.target.value)}>
        {!versionRows.some(row => row.version_id === version) && <option value={version}>{version}</option>}
        {versionRows.map(row => <option key={row.version_id} value={row.version_id}>{row.sequence} · {row.title_snapshot}</option>)}
      </select></label>
      <More next={versions.hasNextPage} pending={versions.isFetching} load={() => void versions.fetchNextPage()} />
    </div>}
    {href ? <p><a href={href} onClick={navigate}>{copy.open}</a></p> : <p>{copy.viewerUnavailable}</p>}
    {showFiles && <LibraryReadArea name={copy.files} onOpen={toggle("files")}>
      {files.isError ? <LibraryStatus state={status(files.error)} /> : <ul>{files.data?.pages.flatMap(page => page.items)
        .filter(row => row.kind === "file" && libraryPage(row.path)).map(row =>
          <li key={row.path}><LibraryDownload key={version + ":" + row.path} read={read} version={version} path={row.path} /></li>)}</ul>}
      <More next={files.hasNextPage} pending={files.isFetching} load={() => void files.fetchNextPage()} />
    </LibraryReadArea>}
    {showNotes && <LibraryReadArea name={copy.notes} onOpen={toggle("notes")}>
      {notes.isError ? <LibraryStatus state={status(notes.error)} /> : notes.isPending ? <LibraryStatus state="loading" /> :
        noteRows.length ? <ul>{noteRows.map(note => <LibraryNote key={note.annotation_id} note={note} />)}</ul> : <p>{copy.noNotes}</p>}
      <More next={notes.hasNextPage} pending={notes.isFetching} load={() => void notes.fetchNextPage()} />
    </LibraryReadArea>}
    {showReview && <LibraryReadArea name={copy.review} onOpen={toggle("review")}>
      {review.isError ? <LibraryStatus state={status(review.error)} /> : review.data ? <p>{copy.reviewState[review.data.value.state]}</p> : <LibraryStatus state="loading" />}
    </LibraryReadArea>}
    {showRevisit && <LibraryReadArea name={copy.revisit} onOpen={toggle("revisit")}>
      {revisit.isError ? <LibraryStatus state={status(revisit.error)} /> : revisit.data ? <p>{revisit.data.value.flag ? copy.flagged : copy.unflagged}</p> : <LibraryStatus state="loading" />}
    </LibraryReadArea>}
  </section>;
}

function LibraryDownload({read, version, path}: {read: ReadClient; version: string; path: string}) {
  const controller = useRef<AbortController>(undefined);
  const [state, setState] = useState<"downloading" | "downloadFailed">();
  useEffect(() => () => controller.current?.abort(), [controller]);
  async function download() {
    const active = new AbortController();
    controller.current = active;
    setState("downloading");
    try {
      const stream = await read(active.signal).fileStream(version, path);
      try {
        const file = await new Response(stream.body).blob();
        if (active.signal.aborted) return;
        const url = URL.createObjectURL(file);
        const link = document.createElement("a");
        link.href = url;
        link.download = path.split("/").at(-1) ?? "library-file";
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        setState(undefined);
      } finally {
        stream.cancel();
      }
    } catch {
      if (!active.signal.aborted) setState("downloadFailed");
    }
  }
  return <><span>{path}</span> <button type="button" disabled={state === "downloading"} onClick={() => void download()}>{copy.download}</button>
    {state && <span role="status"> {copy[state]}</span>}</>;
}
