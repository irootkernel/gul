import {useCallback, useEffect, useRef, useState, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {mountHaeryongScreens} from "../vendor/haeryong-k2/index.mjs";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {libraryCopy, libraryConsoleCopy as copy} from "./i18n/ko";
import {createHaeryongClient, createPositionSaver, readLibraryBootstrap, resumeLibrarySelection, LibraryReadError, type ConsoleClient} from "./library/client";
import {LibraryJobs} from "./library/jobs";
import {LibraryNotes} from "./library/notes";
import {LibraryPanels, useLibraryPanel} from "./library/panels";
import {LibrarySearch} from "./library/search";
import type {LibraryFeatures} from "./library/types";
import {createLibraryTransport, type LibraryRequest} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {consolePage, libraryConsoleBase, libraryConsoleRoute, librarySelectionHash, libraryViewURL} from "./read-router";
import {useToolHealth} from "./tool-health";

type Navigate = (event: MouseEvent<HTMLAnchorElement>) => void;
type Reader = NonNullable<NonNullable<ReturnType<typeof libraryConsoleRoute>>["reader"]>;

export function LibraryFrame({clients, request, workspace, navigate, libraryUnavailable, desktop}: {
  clients: ReadClients; request: LibraryRequest; workspace?: string | undefined; navigate: Navigate; libraryUnavailable: boolean; desktop?: boolean;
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
        <MountedLibrary key={bootstrap.data.library_id+":"+bootstrap.data.runtime_generation+":"+(workspace ?? "")} request={request} workspace={workspace ?? ""} clients={clients}
          features={bootstrap.data.features} navigate={navigate} desktop={desktop === true} reset={() => void bootstrap.refetch()} /></> :
      <><h1>{libraryCopy.title}</h1>
        {statusError
          ? <div data-library-state={state}><ErrorCard message={libraryCopy[state]} error={statusError} className="read-banner" /></div>
          : <p role="status" data-library-state={state}>{libraryCopy[state]}</p>}
        <button type="button" onClick={() => {void tools.refetch();if(connect) void bootstrap.refetch();}}
          disabled={tools.isFetching || bootstrap.isFetching}>{libraryCopy.retry}</button></>}
  </section>;
}

function MountedLibrary({request,workspace,features,navigate,desktop,reset,clients}: {
  request: LibraryRequest; workspace: string; features: LibraryFeatures; navigate: Navigate; desktop: boolean; reset(): void; clients: ReadClients;
}) {
  const host = useRef<HTMLDivElement>(null);
  const mounted = useRef<ReturnType<typeof mountHaeryongScreens>>(undefined);
  const [client,setClient] = useState<ConsoleClient>();
  const [route,setRoute] = useState<ReturnType<typeof libraryConsoleRoute>>();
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

  useEffect(() => {
    const element = host.current;
    if (!element) return;
    const controller = new AbortController();
    const bound = createHaeryongClient(request,workspace,controller.signal);
    const initial = libraryConsoleRoute(location);
    if (!initial || initial.scope !== workspace) return;
    if (initial.url !== location.pathname+location.search+location.hash) history.replaceState(null,"",initial.url);
    setClient(() => bound);
    setRoute(initial);

    const transport = createLibraryTransport(request,workspace,controller.signal, async event => {
      const callbacks = [...refresh.current];
      await Promise.all(callbacks.map(work => work(event)));
      if (event === "resync.required") resetRef.current();
    });
    const mount = mountHaeryongScreens(element, {
      transport, shellOrigin: location.origin, routeBase: base,
      readerRoute:"/reader?document_id={document_id}&version_id={version_id}",
      readerPathAlias:"/documents/{document_id}/versions/{version_id}",
    });
    mounted.current = mount;
    function update() {
      const next = libraryConsoleRoute(location);
      if (next?.scope === workspace) setRoute(previous => previous?.url === next.url ? previous : next);
    }
    const observer = new MutationObserver(update);
    observer.observe(element,{childList:true,subtree:true});
    window.addEventListener("popstate",update);
    window.addEventListener("hashchange",update);
    return () => {
      controller.abort();
      observer.disconnect();
      window.removeEventListener("popstate",update);
      window.removeEventListener("hashchange",update);
      mounted.current = undefined;
      queueMicrotask(() => mount.unmount());
    };
  }, [request,workspace,base]);

  const isCatalog = route?.url.startsWith(base+"/library");
  return <>
    <div ref={host} />
    <p className="library-console-scope">{copy.scope}</p>
    {client && isCatalog && features.search && <LibrarySearch client={client} base={base} open={path => {
      const url = new URL(base+path,location.origin);
      const next = libraryConsoleRoute(url);
      if (next?.scope === workspace && next.reader) mounted.current?.navigate(path);
    }}/>}
    {client && reader && <ReaderControls key={"position:"+reader.version} request={request} client={client} reader={reader} navigate={navigate}
      desktop={desktop} open={path => mounted.current?.navigate(path)}/>}
    {client && reader && features.annotations && <LibraryNotes key={"notes:"+reader.version} client={client} version={reader.version}
      document={reader.document} register={register} onDelete={panels.panel?.caps.note_delete ? panels.deleteNote : undefined}/>}
    {client && panels.panel && <LibraryPanels key={readerKey} panel={panels.panel} client={client} reader={reader} note={panels.note}
      desktop={desktop} register={register} stepUp={clients.stepUp} changed={intent => {
        if (intent?.kind === "trash") mounted.current?.navigate("/library");
        void Promise.all([...refresh.current].map(work => work("library.invalidated")));
      }}/>}
    {client && <LibraryJobs client={client} register={register}/>}
  </>;
}

export function ReaderControls({request,client,reader,navigate,desktop,open}: {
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
    const page = selectedPage?.urlPage === pick?.page ? selectedPage?.page : undefined;
    if (!pick || version?.document_id !== pick.document || version.version_id !== pick.version || !consolePage(page)) return undefined;
    return {...pick,page};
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
    {version?.document_id === reader.document && version.version_id === reader.version &&
      <a href={libraryViewURL({...reader, page: reader.page ?? ""})} onClick={desktop ? navigate : undefined}>
        {desktop ? copy.openViewer : libraryCopy.viewerEntry}
      </a>}
    {notice && (noticeError
      ? <ErrorCard message={copy[notice]} error={noticeError} />
      : <p role="status">{copy[notice]}</p>)}
  </section>;
}
