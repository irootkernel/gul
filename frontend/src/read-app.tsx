import {SettingsPanel, useSettings} from "./settings";
import {Fragment, useEffect, useLayoutEffect, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent} from "react";
import {QueryClient, QueryClientProvider, useInfiniteQuery, useQuery, useQueryClient, type InfiniteData} from "@tanstack/react-query";
import {ConversationKind, DeltaKind, Health, SessionMode, SessionState, AttemptStatus, SubmitRecoveryAction, type ConversationItem, type DraftAttachment, type ListConversationResponse, type SafeActivity, type SessionSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {conversationCopy, formatObservedAccess, hasVerifiedAutonomousAccess, healthCopy, ko, modeCopy, stateCopy} from "./i18n/ko";
import {useImeSubmitGuard} from "./ime-submit";
import {validateConversation, validateSummary, verifiedOriginal, type ReadClients} from "./read-clients";
import {readRoute, type ReadRoute} from "./read-router";
import {ReadMarkdown} from "./read-markdown";
import {refreshConversation} from "./read-cache";
import {StreamController} from "./read-stream";
import {attentionBadge} from "./platform/pwa";
import {NewSessionView, SubmitRecovery, writeErrorMessage} from "./read-write";
import {OperatorPanel} from "./read-operator";
import {SessionManagement} from "./session-management";
import {ChronoStepCard, TurnActivity} from "./turn-activity";
export {ChronoStepCard} from "./turn-activity";
import {ChangesPane} from "./changes-pane";
import {AttachmentControls} from "./attachments";
import {ResultReader} from "./result-reader";
import {FilePane, rootFileLocation, type FileLocation} from "./file-pane";
import "./read-styles.css";

export function sortActivitiesChronologically(items: readonly SafeActivity[]): SafeActivity[] {
  return [...items].sort((a, b) => /^\d+$/.test(a.cursor) && /^\d+$/.test(b.cursor) ? (BigInt(a.cursor) < BigInt(b.cursor) ? -1 : BigInt(a.cursor) > BigInt(b.cursor) ? 1 : 0) : a.cursor.localeCompare(b.cursor));
}

export function groupActivitiesByTurn(items: readonly ConversationItem[], activities: readonly SafeActivity[]): {byTurn: Map<string, SafeActivity[]>; unmatched: SafeActivity[]} {
  const sorted = sortActivitiesChronologically(activities);
  const loadedTurns = new Set(items.map(item => item.turnId).filter(Boolean));
  const byTurn = new Map<string, SafeActivity[]>();
  const unmatched: SafeActivity[] = [];
  for (const activity of sorted) {
    if (activity.turnId && loadedTurns.has(activity.turnId)) {
      const group = byTurn.get(activity.turnId) ?? [];
      group.push(activity);
      byTurn.set(activity.turnId, group);
    } else {
      unmatched.push(activity);
    }
  }
  return {byTurn, unmatched};
}

export type DraftSaveStatus = "idle" | "dirty" | "saving" | "saved" | "error" | "conflict";

type ServerDraft = {content: string; revision: bigint; attachments?: DraftAttachment[]};

export function createDraftSaveMachine(saveRpc: (req: {expectedRevision: bigint; content: string}) => Promise<ServerDraft & {conflict: boolean}>) {
  let text = "";
  let revision = 0n;
  let editSeq = 0;
  let savedSeq = 0;
  let status: DraftSaveStatus = "idle";
  let attachments: DraftAttachment[] = [];
  let conflict: ServerDraft | undefined;
  let pendingServer: ServerDraft | undefined;
  let inFlight = false;
  let attachmentUncertain = false;
  let attachmentBusy = false;
  let attachmentBase: {text: string; seq: number} | undefined;
  let attachmentVersion = 0;
  let queued: {expected: bigint | undefined} | undefined;
  const listeners = new Set<() => void>();
  const notify = () => listeners.forEach(fn => fn());

  function reconcile(server: ServerDraft) {
    if (server.revision < revision) return;
    if (inFlight) {
      if (!pendingServer || server.revision >= pendingServer.revision) pendingServer = server;
      return;
    }
    if (server.revision === revision && editSeq > 0) return;
    if (editSeq > savedSeq) {
      conflict = server;
      status = "conflict";
    } else {
      text = server.content;
      revision = server.revision;
      attachments = server.attachments ?? [];
      status = "saved";
    }
    notify();
  }

  function reconcileAttachment(server: ServerDraft) {
    attachmentUncertain = false;
    if (attachmentBase && server.content === attachmentBase.text) {
      revision = server.revision;
      attachments = server.attachments ?? [];
      conflict = undefined;
      savedSeq = attachmentBase.seq;
      status = editSeq === savedSeq ? "saved" : "dirty";
    } else {
      reconcile(server);
    }
    attachmentBase = undefined;
  }

  async function flush(expectedOverride?: bigint): Promise<boolean> {
    if (attachmentUncertain || conflict && expectedOverride === undefined) return false;
    if (inFlight) {
      queued = {expected: expectedOverride};
      return false;
    }
    inFlight = true;
    const targetText = text;
    const targetSeq = editSeq;
    const targetRev = expectedOverride ?? revision;
    status = "saving";
    notify();
    try {
      const res = await saveRpc({expectedRevision: targetRev, content: targetText});
      if (res.conflict) {
        conflict = {content: res.content, revision: res.revision, attachments: res.attachments ?? []};
        status = "conflict";
        queued = undefined;
        notify();
        return false;
      }
      revision = res.revision;
      attachments = res.attachments ?? [];
      conflict = undefined;
      savedSeq = Math.max(savedSeq, targetSeq);
      if (editSeq === targetSeq && text === targetText) {
        status = "saved";
      } else {
        status = "dirty";
      }
      notify();
      return status === "saved";
    } catch {
      status = "error";
      queued = undefined;
      notify();
      return false;
    } finally {
      inFlight = false;
      if (pendingServer) {
        const server = pendingServer;
        pendingServer = undefined;
        reconcile(server);
      }
      if (conflict) queued = undefined;
      if (queued) {
        const next = queued;
        queued = undefined;
        if (next.expected !== undefined || editSeq > savedSeq) {
          void flush(next.expected);
        }
      }
    }
  }

  return {
    getSnapshot() { return {text, revision, attachments, status, conflict, attachmentUncertain, attachmentBusy, dirty: editSeq > savedSeq}; },
    subscribe(fn: () => void) { listeners.add(fn); return () => { listeners.delete(fn); }; },
    attachmentReadToken() { return attachmentVersion; },
    hydrateFromServer(serverText: string, serverRevision: bigint, serverAttachments: DraftAttachment[] = [], reconciliationToken?: number) {
      const clearsUncertainty = attachmentUncertain && !inFlight && reconciliationToken === attachmentVersion && serverRevision >= revision;
      const server = {content: serverText, revision: serverRevision, attachments: serverAttachments};
      if (clearsUncertainty) {reconcileAttachment(server); notify();}
      else reconcile(server);
    },
    edit(nextText: string) {
      text = nextText;
      editSeq += 1;
      if (status !== "conflict") status = "dirty";
      notify();
    },
    acceptServerConflict() {
      if (!conflict) return;
      text = conflict.content;
      revision = conflict.revision;
      attachments = conflict.attachments ?? [];
      conflict = undefined;
      editSeq += 1;
      savedSeq = editSeq;
      status = "saved";
      notify();
    },
    keepLocalOverConflict() {
      if (!conflict || attachmentUncertain) return Promise.resolve(false);
      const serverRev = conflict.revision;
      conflict = undefined;
      return flush(serverRev);
    },
    async mutateAttachment(operation: (expectedRevision: bigint) => Promise<ServerDraft & {conflict: boolean}>, recover: () => Promise<ServerDraft>) {
      if (inFlight || conflict || attachmentUncertain) return false;
      if (editSeq > savedSeq && !await flush()) return false;
      // No await separates the final check and reservation.
      if (inFlight || conflict || attachmentUncertain || editSeq > savedSeq) return false;
      inFlight = true;
      const targetSeq = editSeq;
      attachmentBase = {text, seq: targetSeq};
      attachmentBusy = true;
      attachmentVersion += 1;
      status = "saving";
      notify();
      try {
        const result = await operation(revision);
        if (result.conflict) {
          conflict = result;
          status = "conflict";
          return false;
        }
        revision = result.revision;
        attachments = result.attachments ?? [];
        savedSeq = targetSeq;
        status = editSeq === targetSeq ? "saved" : "dirty";
        return true;
      } catch {
        attachmentUncertain = true;
        status = "error";
        // Never replay an upload/discard automatically. Read the authoritative
        // draft before permitting another mutation, preserving newer edits.
        try {
          const server = await recover();
          if (server.revision < revision || pendingServer && server.revision < pendingServer.revision) throw new Error("stale draft read");
          reconcileAttachment(server);
        } catch { /* The explicit refresh control remains available. */ }
        return false;
      } finally {
        inFlight = false;
        attachmentBusy = false;
        if (!attachmentUncertain) attachmentBase = undefined;
        if (pendingServer) {
          const server = pendingServer;
          pendingServer = undefined;
          reconcile(server);
        }
        const next = queued;
        queued = undefined;
        if (next && !attachmentUncertain && !conflict && editSeq > savedSeq) await flush(next.expected);
        notify();
      }
    },
    async save(expectedOverride?: bigint) {const saved = await flush(expectedOverride); return saved && !conflict && editSeq === savedSeq;},
  };
}

export function ReadApp({clients, onSignOut}: {clients: ReadClients; onSignOut?: () => Promise<void>}) {
  const [queries] = useState(() => new QueryClient({defaultOptions: {queries: {retry: 0, staleTime: 30000, refetchOnWindowFocus: false}, mutations: {retry: 0}}}));
  useEffect(() => () => queries.clear(), [queries]);
  return <QueryClientProvider client={queries}><ReadShell clients={clients} {...(onSignOut ? {onSignOut} : {})} /></QueryClientProvider>;
}

function ReadShell({clients, onSignOut}: {clients: ReadClients; onSignOut?: () => Promise<void>}) {
  const query = useQueryClient();
  const [route, setRoute] = useState<ReadRoute>(() => readRoute(window.location));
  const [connected, setConnected] = useState(false);
  const [browserOnline, setBrowserOnline] = useState(() => navigator.onLine);
  const [setupDismissed, setSetupDismissed] = useState(false);
  const settings = useSettings(clients);
  const enterToSend = settings.data?.defaults?.enterToSend ?? false;
  const controller = useRef<StreamController | undefined>(undefined);
  const updates = useRef(new Map<string, boolean>());
  const [updateErrors, setUpdateErrors] = useState<ReadonlySet<string>>(new Set());
  async function refresh(id: string) {
    if (updates.current.has(id)) {updates.current.set(id, true); return;}
    updates.current.set(id, true);
    try {
      while (updates.current.get(id)) {updates.current.set(id, false); await refreshConversation(query, clients, id);}
      setUpdateErrors(errors => {const next = new Set(errors); next.delete(id); return next;});
    } catch {setUpdateErrors(errors => new Set(errors).add(id));}
    finally {updates.current.delete(id);}
  }
  const sessionId = route.kind === "session" ? route.id : "";
  useEffect(() => {
    const viewport = window.visualViewport;
    if (!viewport) return;
    const update = () => document.documentElement.style.setProperty("--read-keyboard", `${Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop)}px`);
    update(); viewport.addEventListener("resize", update); viewport.addEventListener("scroll", update);
    return () => {viewport.removeEventListener("resize", update); viewport.removeEventListener("scroll", update); document.documentElement.style.removeProperty("--read-keyboard");};
  }, []);
  useEffect(() => {
    const update = () => setRoute(readRoute(window.location));
    window.addEventListener("popstate", update);
    return () => window.removeEventListener("popstate", update);
  }, []);
  useEffect(() => {
    const stream = new StreamController(clients, (changes, resync) => {
      void query.invalidateQueries({queryKey: ["sessions"]});
      if (resync) {
        void query.invalidateQueries({queryKey: ["session"]});
        for (const [key] of query.getQueriesData({queryKey: ["conversation"]})) if (typeof key[1] === "string" && key[2] === "") void refresh(key[1]);
      }
      for (const [id, kinds] of changes) {
        if ([DeltaKind.SUMMARY, DeltaKind.STATE, DeltaKind.INTERACTION, DeltaKind.ATTEMPT, DeltaKind.HEALTH, DeltaKind.ACTIVITY, DeltaKind.CONVERSATION].some(kind => kinds.has(kind))) void query.invalidateQueries({queryKey: ["session", id]});
        if (kinds.has(DeltaKind.CONVERSATION)) void refresh(id);
      }
    }, setConnected);
    controller.current = stream; stream.start();
    const visibility = () => {if (document.visibilityState === "visible") stream.visible();};
    const network = () => {setBrowserOnline(navigator.onLine);setConnected(false);stream.visible();};
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("online", network);window.addEventListener("offline", network);
    return () => {stream.stop(); controller.current = undefined; document.removeEventListener("visibilitychange", visibility);window.removeEventListener("online", network);window.removeEventListener("offline", network);};
  }, [clients, query]);
  useEffect(() => {
    const focus = () => {const stream = controller.current; if (stream) void clients.events.focus({streamId: stream.id, sessionIds: sessionId ? [sessionId] : [], visible: document.visibilityState === "visible"}).catch(() => {});};
    focus(); const timer = setInterval(focus, 30000); document.addEventListener("visibilitychange", focus);window.addEventListener("online", focus);
    return () => {clearInterval(timer); document.removeEventListener("visibilitychange", focus);window.removeEventListener("online", focus);};
  }, [clients, sessionId]);
  function navigate(event: MouseEvent<HTMLAnchorElement>) {
    if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const url = new URL(event.currentTarget.href); if (url.origin !== window.location.origin) return;
    event.preventDefault(); setSetupDismissed(true); window.history.pushState(null, "", url.pathname + url.search); setRoute(readRoute(window.location));
  }
  const links = <>
    <a href="/" aria-current={route.kind === "inbox" ? "page" : undefined} onClick={navigate}>{ko.inbox}</a>
    <a href="/sessions" aria-current={route.kind === "sessions" ? "page" : undefined} onClick={navigate}>{ko.sessions}</a>
    <a href="/new" aria-current={route.kind === "new" ? "page" : undefined} onClick={navigate}>{ko.newSession}</a>
    <a href="/settings" aria-current={route.kind === "settings" ? "page" : undefined} onClick={navigate}>{ko.settings}</a>
  </>;
  return <div className="read-app" lang="ko">
    <aside className="read-rail"><a className="read-brand" href="/" onClick={navigate}>Gul</a><nav aria-label="메뉴">{links}</nav></aside>
    <main className="read-main">
      <div className="read-connection" role="status" aria-live="polite">{!browserOnline ? ko.offline : connected ? ko.connected : ko.connecting}</div>
      {settings.data?.desktop && !settings.data.setupComplete && route.kind === "inbox" && !setupDismissed ? <SettingsPanel clients={clients} wizard {...(onSignOut ? {onSignOut} : {})} /> : route.kind === "session" ? <SessionView key={route.id} id={route.id} entry={route.entry} clients={clients} navigate={navigate} enterToSend={enterToSend} updateError={updateErrors.has(route.id)} refresh={() => void refresh(route.id)} /> :
       route.kind === "new" ? <NewSessionView clients={clients} navigate={navigate} onCreated={id => {void query.invalidateQueries({queryKey: ["sessions"]}); window.history.pushState(null, "", `/s/${encodeURIComponent(id)}`); setRoute(readRoute(window.location));}} /> :
       route.kind === "settings" ? <SettingsPanel clients={clients} wizard={Boolean(settings.data?.desktop && !settings.data.setupComplete)} {...(onSignOut ? {onSignOut} : {})} /> :
       <SessionList inbox={route.kind === "inbox"} clients={clients} navigate={navigate} />}
    </main>
    <nav className="read-bottom" aria-label="메뉴">{links}</nav>
  </div>;
}

function InlineError({message = ko.readError, retry}: {message?: string; retry: () => void}) {
  return <div className="read-error" role="alert"><p>{message}</p><button type="button" onClick={retry}>{ko.retry}</button></div>;
}

export function SessionLink({s, navigate}: {s: SessionSummary; navigate: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const verifiedAuto = hasVerifiedAutonomousAccess(s);
  return <a className="read-session-row" href={`/s/${encodeURIComponent(s.sessionId)}`} onClick={navigate}>
    <div>
      <strong>{s.name}</strong>
      <div className="read-pill-group">
        {verifiedAuto && <span className="read-pill read-pill-auto">{ko.requestedAutonomy}</span>}
        <span className="read-pill">{modeCopy[s.mode]}</span>
        <span className="read-pill">{stateCopy[s.state]}</span>
        {s.unread && <span className="read-pill">{ko.unreadBadge}</span>}
      </div>
    </div>
    <p>{s.preview || modeCopy[s.mode]}</p>
    <div className="read-session-meta">
      <small>{s.pendingApprovals ? `${ko.approval} ${s.pendingApprovals}` : healthCopy[s.health]}</small>
      <div className="read-pill-group">
        <small className="read-access-tag">{formatObservedAccess(s.effectiveAccess, s.health === Health.READY ? s.freshness : "stale")}</small>
        {s.lastActivity && <small>{new Date(Number(s.lastActivity.seconds) * 1000).toLocaleTimeString("ko-KR")}</small>}
      </div>
    </div>
  </a>;
}

function SessionList({inbox, clients, navigate}: {inbox: boolean; clients: ReadClients; navigate: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const [search, setSearch] = useState(""); const [filter, setFilter] = useState<"all" | "favorites" | "archived">("all");
  const result = useInfiniteQuery({queryKey: ["sessions"], initialPageParam: "", queryFn: async ({pageParam, signal}) => {
    const page = await clients.sessions.listSessions({beforeSessionId: pageParam, limit: 100}, {signal});
    if (page.sessions.length > 100) throw new Error("invalid session page"); page.sessions.forEach(validateSummary); return page;
  }, getNextPageParam: page => page.nextBeforeSessionId || undefined});
  const allLoaded = result.data?.pages.flatMap(page => page.sessions) ?? [];
  useEffect(() => {
    if (!result.data || result.isFetching || result.isError) return;
    void attentionBadge(allLoaded.some(s => s.pendingApprovals > 0 || s.unread || s.state === SessionState.NEEDS_ATTENTION), !result.hasNextPage);
  }, [result.dataUpdatedAt, result.isFetching, result.hasNextPage]);
  const sessions = allLoaded.filter(s => s.name.toLocaleLowerCase().includes(search.toLocaleLowerCase()) && (filter === "favorites" ? s.favorite && !s.archived : filter === "archived" ? s.archived : !s.archived));
  const actionRequired = sessions.filter(s => s.state === SessionState.NEEDS_ATTENTION);
  const unreadUpdates = sessions.filter(s => s.unread && s.state !== SessionState.NEEDS_ATTENTION);
  const recent = inbox ? sessions.filter(s => s.state !== SessionState.NEEDS_ATTENTION && !s.unread) : sessions;
  const activeCount = sessions.filter(s => s.state === SessionState.ACTIVE).length;
  const emptyMessage = search.trim() ? ko.emptySearch : filter === "favorites" ? ko.emptyFavorites : filter === "archived" ? ko.emptyArchived : ko.empty;
  return <section className="read-list">
    <div className="read-list-head"><h1>{inbox ? ko.inbox : ko.sessions}</h1><a className="read-new-btn" href="/new" onClick={navigate}>+ {ko.newSession}</a></div>
    {inbox && <p className="read-subtitle">{ko.missionSubtitle}</p>}
    {inbox && <div className="read-kpi-grid">
      <div className="read-kpi-card"><small>{ko.kpiAutonomous}</small><strong>{activeCount}</strong></div>
      <div className="read-kpi-card"><small>{ko.kpiAttention}</small><strong>{actionRequired.length}</strong></div>
      <div className="read-kpi-card"><small>{ko.kpiTotal}</small><strong>{sessions.length}{result.hasNextPage ? "+" : ""}</strong></div>
    </div>}
    {!inbox && <><label className="read-search">{ko.search}<input type="search" value={search} onChange={event => setSearch(event.target.value)} /></label><div className="read-filters">{(["all", "favorites", "archived"] as const).map(f => <button type="button" key={f} aria-pressed={filter === f} onClick={() => setFilter(f)}>{ko[f]}</button>)}</div></>}
    {result.isPending && <p role="status">{ko.loading}</p>}
    {result.isError && <InlineError retry={() => void result.refetch()} />}
    {inbox && actionRequired.length > 0 && <section><h2>{ko.needsYou}</h2>{actionRequired.map(s => <SessionLink key={s.sessionId} s={s} navigate={navigate} />)}</section>}
    {inbox && unreadUpdates.length > 0 && <section><h2>{ko.unreadSection}</h2>{unreadUpdates.map(s => <SessionLink key={s.sessionId} s={s} navigate={navigate} />)}</section>}
    {inbox && recent.length > 0 && <h2>{ko.recent}</h2>}
    {!result.isPending && !sessions.length && <p>{emptyMessage}</p>}
    {recent.map(s => <SessionLink key={s.sessionId} s={s} navigate={navigate} />)}
    {result.hasNextPage && <button type="button" disabled={result.isFetchingNextPage} onClick={() => void result.fetchNextPage()}>{ko.older}</button>}
  </section>;
}

export {NewSessionView} from "./read-write";

function Original({item, id, clients}: {item: ConversationItem; id: string; clients: ReadClients}) {
  const [text, setText] = useState<string | undefined>(); const [busy, setBusy] = useState(false); const [error, setError] = useState(false);
  async function read() {if (busy) return; setBusy(true); setError(false); try {setText(await verifiedOriginal(clients, id, item.cursor));} catch {setError(true);} finally {setBusy(false);}}
  return <>{text === undefined ? <button type="button" disabled={busy} onClick={() => void read()}>{busy ? ko.loading : ko.original}</button> : <pre className="read-original">{text}</pre>}{error && <InlineError retry={() => void read()} />}</>;
}

const TAB_ORDER = ["conversation", "changes", "files", "results", "stream"] as const;
type SessionTab = (typeof TAB_ORDER)[number];

function captureViewportAnchor(node: HTMLElement): {cursor: string; offset: number} | undefined {
  const top = node.getBoundingClientRect().top;
  const entry = [...node.querySelectorAll<HTMLElement>("[data-cursor]")].find(item => item.getBoundingClientRect().bottom > top);
  return entry?.dataset.cursor ? {cursor: entry.dataset.cursor, offset: entry.getBoundingClientRect().top - top} : undefined;
}

function SessionView({id, entry, clients, navigate, enterToSend, updateError, refresh}: {id: string; entry: string; clients: ReadClients; navigate: (event: MouseEvent<HTMLAnchorElement>) => void; enterToSend: boolean; updateError: boolean; refresh: () => void}) {
  const query = useQueryClient();
  const scroll = useRef<HTMLDivElement>(null); const anchor = useRef<{cursor: string; offset: number} | undefined>(undefined);
  const readingAnchor = useRef<{cursor: string; offset: number} | undefined>(undefined);
  const prevTimelineSig = useRef<string | undefined>(undefined);
  const nearBottom = useRef(true);
  const tabRefs = useRef<Record<SessionTab, HTMLButtonElement | null>>({conversation: null, changes: null, files: null, results: null, stream: null});
  const submittingDraft = useRef(false);
  const [olderBusy, setOlderBusy] = useState(false); const [olderError, setOlderError] = useState(false);
  const [jump, setJump] = useState(false); const [detached, setDetached] = useState(Boolean(entry));
  const [activeTab, setActiveTab] = useState<SessionTab>("conversation");
  const [fileLocation, setFileLocation] = useState<FileLocation>(rootFileLocation);
  const [metaBusy, setMetaBusy] = useState(false);
  const [metaRetry, setMetaRetry] = useState<(() => void) | undefined>();
  const [writeBusy, setWriteBusy] = useState(false);
  const [writeError, setWriteError] = useState("");
  const [writeNotice, setWriteNotice] = useState("");
  const [draftLoad, setDraftLoad] = useState<"loading" | "ready" | "error">("loading");
  const [uncertainSubmit, setUncertainSubmit] = useState(false);
  const submitIntent = useRef<{sessionId: string; consumedDraftRevision: bigint; clientAttemptId: string} | undefined>(undefined);
  const activeWrite = useRef(false);
  const attachmentProcessing = useRef(false);
  const [attachmentProcessingBusy, setAttachmentProcessingBusy] = useState(false);
  const ime = useImeSubmitGuard();

  const [draftMachine] = useState(() => createDraftSaveMachine(async ({expectedRevision, content}) => {
    return clients.sessions.saveDraft({sessionId: id, expectedRevision, content});
  }));
  const [draftSnap, setDraftSnap] = useState(() => draftMachine.getSnapshot());
  useEffect(() => draftMachine.subscribe(() => setDraftSnap(draftMachine.getSnapshot())), [draftMachine]);

  const session = useQuery({queryKey: ["session", id], queryFn: async ({signal}) => {
    if (scroll.current && activeTab === "conversation") {
      nearBottom.current = scroll.current.scrollHeight - scroll.current.scrollTop - scroll.current.clientHeight < 80;
      readingAnchor.current = captureViewportAnchor(scroll.current);
    }
    const result = await clients.sessions.getSession({sessionId: id}, {signal});
    if (!result.session) throw new Error("session missing");
    validateSummary(result.session);
    return result;
  }});
  const conversation = useInfiniteQuery({queryKey: ["conversation", id, detached ? entry : ""], refetchOnMount: false, staleTime: Infinity, initialPageParam: detached && entry ? (BigInt(entry) + 1n).toString() : "", queryFn: async ({pageParam, signal}) => validateConversation(await clients.conversation.listConversation({sessionId: id, before: pageParam, limit: 50}, {signal})), getNextPageParam: page => page.before || undefined});
  async function loadDraft(signal?: AbortSignal, reconcileAttachment = false) {
    const reconciliationToken = reconcileAttachment ? draftMachine.attachmentReadToken() : undefined;
    try {
      const draft = await clients.sessions.getDraft({sessionId: id}, signal ? {signal} : {});
      if (signal?.aborted) return;
      draftMachine.hydrateFromServer(draft.content, draft.revision, draft.attachments, reconciliationToken);
      setDraftLoad("ready");
    } catch {if (!signal?.aborted) setDraftLoad("error");}
  }
  useEffect(() => {
    const abort = new AbortController();
    void loadDraft(abort.signal);
    return () => abort.abort();
  }, [clients, id, draftMachine]);
  useEffect(() => {
    if (session.dataUpdatedAt) void loadDraft();
  }, [session.data?.openSubmit?.attemptId, session.data?.openSubmit?.status]);

  const seen = new Set<string>(); const items = (conversation.data?.pages.flatMap(page => page.items) ?? []).filter(item => {if (seen.has(item.cursor)) return false; seen.add(item.cursor); return true;}).sort((a, b) => BigInt(a.cursor) < BigInt(b.cursor) ? -1 : 1);
  const activities = sortActivitiesChronologically(session.data?.activity ?? []);
  const {byTurn, unmatched} = groupActivitiesByTurn(items, activities);
  const activitySignature = activities.map(a => `${a.cursor}:${a.kind}:${a.exitStatus ?? ""}`).join("|");
  const timelineSig = `${conversation.data?.pages.length ?? 0}:${items[0]?.cursor ?? ""}:${items[items.length - 1]?.cursor ?? ""}:${activitySignature}`;

  useLayoutEffect(() => {
    const node = scroll.current; if (!node || activeTab !== "conversation") return;
    const dataChanged = prevTimelineSig.current !== undefined && prevTimelineSig.current !== timelineSig;
    prevTimelineSig.current = timelineSig;
    if (anchor.current) {
      const entry = node.querySelector<HTMLElement>(`[data-cursor="${anchor.current.cursor}"]`);
      if (entry) node.scrollTop += entry.getBoundingClientRect().top - node.getBoundingClientRect().top - anchor.current.offset;
      anchor.current = undefined;
    } else if (!detached && nearBottom.current) {
      node.scrollTop = node.scrollHeight;
    } else {
      if (readingAnchor.current) {
        const entry = node.querySelector<HTMLElement>(`[data-cursor="${readingAnchor.current.cursor}"]`);
        if (entry) node.scrollTop += entry.getBoundingClientRect().top - node.getBoundingClientRect().top - readingAnchor.current.offset;
      }
      if ((items.length || activities.length) && dataChanged) setJump(true);
    }
    readingAnchor.current = captureViewportAnchor(node);
  }, [conversation.data, activitySignature, timelineSig, detached, activeTab]);

  function latest() {refresh(); setDetached(false); nearBottom.current = true; setJump(false); const node = scroll.current; if (node) node.scrollTop = node.scrollHeight;}
  async function older() {
    const before = conversation.data?.pages[conversation.data.pages.length - 1]?.before;
    if (olderBusy || !before) return;
    setOlderBusy(true); setOlderError(false);
    const key = ["older-conversation", id, before];
    try {
      const page = await query.fetchQuery({queryKey: key, queryFn: async ({signal}) => validateConversation(await clients.conversation.listConversation({sessionId: id, before, limit: 50}, {signal})), retry: 0});
      const node = scroll.current;
      if (node) anchor.current = captureViewportAnchor(node);
      query.setQueryData<InfiniteData<ListConversationResponse, string>>(["conversation", id, detached ? entry : ""], data => {
        if (!data || data.pages[data.pages.length - 1]?.before !== before) return data;
        return {pages: [...data.pages, page], pageParams: [...data.pageParams, before]};
      });
    } catch {anchor.current = undefined; setOlderError(true);}
    finally {setOlderBusy(false); query.removeQueries({queryKey: key, exact: true});}
  }
  async function submitDraftForm(event?: FormEvent, reuse = false) {
    event?.preventDefault();
    if (activeWrite.current || ime.blocksSubmit()) return;
    activeWrite.current = true; submittingDraft.current = true; setWriteBusy(true); setWriteError(""); setWriteNotice("");
    try {
      if (!reuse) {
        if (draftLoad !== "ready" || !session.data?.sendEligible || submitIntent.current) return;
        const before = draftMachine.getSnapshot();
        if (before.conflict || attachmentProcessing.current || before.attachmentBusy || before.attachmentUncertain || before.status === "saving" || !before.text.trim()) return;
        if (before.dirty && !await draftMachine.save()) return;
        const saved = draftMachine.getSnapshot();
        if (saved.dirty || saved.conflict || attachmentProcessing.current || saved.attachmentBusy || saved.attachmentUncertain || !saved.text.trim()) return;
        submitIntent.current = {sessionId: id, consumedDraftRevision: saved.revision, clientAttemptId: crypto.randomUUID()};
      }
      if (!submitIntent.current) return;
      const result = await clients.sessions.submit(submitIntent.current);
      if (result.attempt) {submitIntent.current = undefined; setUncertainSubmit(false); setWriteNotice(result.attempt.status === AttemptStatus.ACCEPTED ? ko.requestAccepted : "");}
      else {setWriteError(ko.writeUnknown); setUncertainSubmit(true);}
      if (result.draft) draftMachine.hydrateFromServer(result.draft.content, result.draft.revision, result.draft.attachments);
      await session.refetch();
      void query.invalidateQueries({queryKey: ["sessions"]});
    } catch (error) {setWriteError(writeErrorMessage(error)); setUncertainSubmit(Boolean(submitIntent.current));}
    finally {activeWrite.current = false; submittingDraft.current = false; setWriteBusy(false);}
  }
  async function recoverSubmit(action: SubmitRecoveryAction) {
    const attempt = session.data?.openSubmit;
    if (!attempt || activeWrite.current) return;
    activeWrite.current = true; setWriteBusy(true); setWriteError(""); setWriteNotice("");
    try {
      const result = await clients.sessions.resolveUnknownSubmit({sessionId: id, attemptId: attempt.attemptId, action});
      if (result.attempt?.clientAttemptId === submitIntent.current?.clientAttemptId && result.attempt) {
        submitIntent.current = undefined;
        setUncertainSubmit(false);
      }
      setWriteNotice(result.attempt?.status === AttemptStatus.ACCEPTED ? ko.requestAccepted : result.attempt?.status === AttemptStatus.RETIRED ? ko.requestDismissed : "");
      if (result.draft) draftMachine.hydrateFromServer(result.draft.content, result.draft.revision, result.draft.attachments);
      await session.refetch();
      void query.invalidateQueries({queryKey: ["sessions"]});
    } catch (error) {setWriteError(writeErrorMessage(error));}
    finally {activeWrite.current = false; setWriteBusy(false);}
  }
  async function updateMeta(patch: {favorite?: boolean; archived?: boolean}) {
    if (!clients.sessions.updateSession || metaBusy) return;
    setMetaBusy(true);
    setMetaRetry(undefined);
    try {
      await clients.sessions.updateSession({sessionId: id, ...patch});
      void query.invalidateQueries({queryKey: ["session", id]});
      void query.invalidateQueries({queryKey: ["sessions"]});
    } catch {
      setMetaRetry(() => () => void updateMeta(patch));
    } finally {
      setMetaBusy(false);
    }
  }
  function onTabKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    const idx = TAB_ORDER.indexOf(activeTab);
    let nextIdx = -1;
    if (event.key === "ArrowRight") nextIdx = (idx + 1) % TAB_ORDER.length;
    else if (event.key === "ArrowLeft") nextIdx = (idx - 1 + TAB_ORDER.length) % TAB_ORDER.length;
    else if (event.key === "Home") nextIdx = 0;
    else if (event.key === "End") nextIdx = TAB_ORDER.length - 1;
    if (nextIdx >= 0) {
      event.preventDefault();
      const nextTab = TAB_ORDER[nextIdx]!;
      setActiveTab(nextTab);
      tabRefs.current[nextTab]?.focus();
    }
  }

  const s = session.data?.session;
  const verifiedAuto = s ? hasVerifiedAutonomousAccess(s) : false;
  const changedFiles = Array.from(new Set(activities.flatMap(a => a.changedPaths ?? [])));
  return <section className={`read-detail ${activeTab !== "conversation" ? "read-detail--inspect" : ""}`}><div className="read-detail-grid"><div className="read-detail-center">
    <div className="read-detail-content"><header><a href="/sessions" onClick={navigate}>{ko.back}</a><h1>{s?.name ?? ko.loading}</h1>{s && <div className="read-pill-group"><span className="read-pill">{modeCopy[s.mode]}</span><span className="read-pill">{stateCopy[s.state]}</span>{verifiedAuto && <span className="read-pill read-pill-auto">{ko.requestedAutonomy}</span>}{s.effectiveAccess && <span className="read-access-tag">{formatObservedAccess(s.effectiveAccess, s.health === Health.READY ? s.freshness : "stale")}</span>}</div>}</header>
    {s && <SessionManagement clients={clients} sessionId={id} name={s.name} changed={() => {void session.refetch(); void query.invalidateQueries({queryKey: ["sessions"]});}} />}
    {s?.health !== undefined && s.health !== Health.READY && <p className="read-banner">{ko.offline}</p>}
    {s?.historyStatus === "degraded" && <p className="read-banner" role="status">{ko.historyDegraded}</p>}
    {s?.freshness === "capacity_degraded" && <p className="read-banner" role="status">{ko.capacityDegraded}</p>}
    {s?.attention && !s.closing && <p className="read-banner" role="status">{ko.needsYou}</p>}
    {s?.manualResolution && <p className="read-banner">{ko.manual}</p>}
    {session.isError && <InlineError retry={() => void session.refetch()} />}
    <p className="read-muted-text">{ko.activityBounds} {ko.observation}: {s?.freshness === "streaming" ? ko.streaming : s?.freshness === "polling" ? ko.polling : ko.freshnessUnknown}</p>
    <p className="read-muted-text">{session.data?.activitySource === "operational" ? ko.activityOperational : session.data?.activitySource === "minimal" ? ko.activityMinimal : ko.activityUnknown}</p>
    <div role="tablist" aria-label="세션 내용" className="read-tablist" onKeyDown={onTabKeyDown}>
      <button ref={el => {tabRefs.current.conversation = el;}} type="button" role="tab" tabIndex={activeTab === "conversation" ? 0 : -1} aria-selected={activeTab === "conversation"} aria-controls="read-timeline" onClick={() => setActiveTab("conversation")}>{ko.conversation}</button>
      <button ref={el => {tabRefs.current.changes = el;}} type="button" role="tab" tabIndex={activeTab === "changes" ? 0 : -1} aria-selected={activeTab === "changes"} aria-controls="read-changes-panel" onClick={() => setActiveTab("changes")}>{ko.changes}{changedFiles.length > 0 ? ` (${changedFiles.length})` : ""}</button>
      <button ref={el => {tabRefs.current.files = el;}} type="button" role="tab" tabIndex={activeTab === "files" ? 0 : -1} aria-selected={activeTab === "files"} aria-controls="read-files-panel" onClick={() => setActiveTab("files")}>{ko.tabFiles}</button>
      <button ref={el => {tabRefs.current.results = el;}} type="button" role="tab" tabIndex={activeTab === "results" ? 0 : -1} aria-selected={activeTab === "results"} aria-controls="read-results-panel" onClick={() => setActiveTab("results")}>결과</button>
      <button ref={el => {tabRefs.current.stream = el;}} type="button" role="tab" tabIndex={activeTab === "stream" ? 0 : -1} aria-selected={activeTab === "stream"} aria-controls="read-stream-panel" onClick={() => setActiveTab("stream")}>{ko.tabStream}{activities.length > 0 ? ` (${activities.length})` : ""}</button>
    </div>
    <div id="read-timeline" role="tabpanel" hidden={activeTab !== "conversation"} className="read-timeline" ref={scroll} onScroll={() => {const node = scroll.current; if (node) {nearBottom.current = node.scrollHeight - node.scrollTop - node.clientHeight < 80; readingAnchor.current = captureViewportAnchor(node);}}}>
      {conversation.hasNextPage && <button type="button" disabled={olderBusy} onClick={() => void older()}>{ko.older}</button>}
      {conversation.isPending && <p role="status">{ko.loading}</p>}
      {(conversation.isError || updateError || olderError) && <InlineError retry={olderError ? () => void older() : conversation.data ? refresh : () => void conversation.refetch()} />}
      {!conversation.isPending && !items.length && <p>{ko.noConversation}</p>}
      {items.map((item, idx) => {
        const isLastOfTurn = Boolean(item.turnId) && items[idx + 1]?.turnId !== item.turnId;
        const turnActivities = isLastOfTurn && item.turnId ? byTurn.get(item.turnId) : undefined;
        return <Fragment key={item.cursor}>
          <article className={`read-message ${item.kind === ConversationKind.USER ? "read-user" : "read-answer"}`} data-cursor={item.cursor}>
            <h2>{conversationCopy[item.kind]}</h2>
            {item.kind === ConversationKind.ASSISTANT ? <ReadMarkdown text={item.text} /> : <p className="read-text">{item.text}</p>}
            {item.hasOriginal && <Original item={item} id={id} clients={clients} />}
          </article>
          {turnActivities && <TurnActivity activities={turnActivities} viewChanges={() => {setActiveTab("changes"); tabRefs.current.changes?.focus();}} />}
        </Fragment>;
      })}
      {unmatched.length > 0 && <div className="read-chrono-rail" aria-label={ko.unmatchedActivityTitle}>
        <p className="read-turn-label">{ko.unmatchedActivityTitle}</p>
        {Array.from(unmatched.reduce((groups, activity) => {const key = activity.turnId || "unmatched"; const group = groups.get(key) ?? []; group.push(activity); groups.set(key, group); return groups;}, new Map<string, SafeActivity[]>())).map(([turn, group]) => <TurnActivity key={turn} activities={group} viewChanges={() => {setActiveTab("changes"); tabRefs.current.changes?.focus();}} />)}
      </div>}
      <OperatorPanel clients={clients} sessionId={id} version={session.dataUpdatedAt} closed={s?.state === SessionState.CLOSED} changed={() => {void session.refetch(); void query.invalidateQueries({queryKey: ["sessions"]});}} />
    </div>
    <div id="read-changes-panel" role="tabpanel" hidden={activeTab !== "changes"} className="read-tab-panel">
      {activeTab === "changes" && s && <ChangesPane key={s.workspaceId} workspaceId={s.workspaceId} paths={changedFiles} client={clients.files} />}
    </div>
    <div id="read-files-panel" role="tabpanel" hidden={activeTab !== "files"} className="read-tab-panel">
      {activeTab === "files" && s && <FilePane key={s.workspaceId} workspaceId={s.workspaceId} client={clients.files} location={fileLocation} onLocation={setFileLocation} writerActive={s.state === SessionState.ACTIVE} locale="ko" />}
    </div>
    <div id="read-results-panel" role="tabpanel" hidden={activeTab !== "results"} className="read-tab-panel">
      {activeTab === "results" && <ResultReader key={id} clients={clients} sessionId={id} />}
    </div>
    <div id="read-stream-panel" role="tabpanel" hidden={activeTab !== "stream"} className="read-tab-panel">
      {activities.length === 0 ? <p className="read-muted-text">{ko.activityEmpty}</p> : <div className="read-chrono-rail" aria-label={ko.chronoStream}>{activities.map((activity, idx) => <ChronoStepCard key={activity.cursor} activity={activity} index={idx} viewChanges={() => {setActiveTab("changes"); tabRefs.current.changes?.focus();}} />)}</div>}
    </div>
    {activeTab === "conversation" && (jump || detached) && <button type="button" className="read-jump" onClick={latest}>{detached ? ko.latest : ko.newMessages}</button>}
    {s?.initialInputUnavailable && <p className="read-banner" role="status">{ko.initialInputUnavailable}</p>}
    {session.data?.openSubmit && <SubmitRecovery attempt={session.data.openSubmit} busy={writeBusy} recover={action => void recoverSubmit(action)} />}
    {writeBusy && <p role="status" aria-live="polite">{ko.sending}</p>}
    {writeNotice && <p role="status" aria-live="polite">{writeNotice}</p>}
    {writeError && draftLoad !== "error" && !draftSnap.conflict && <p className="read-error" role="alert">{writeError}</p>}
    {uncertainSubmit && <button type="button" disabled={writeBusy} onClick={() => void submitDraftForm(undefined, true)}>{ko.retryOriginal}</button>}
    {draftLoad === "error" && <InlineError message={ko.draftLoadingError} retry={() => void loadDraft()} />}
    {draftSnap.conflict && <div className="read-banner" role="alert"><p>{ko.draftConflict}</p><div className="read-approval-actions"><button type="button" onMouseDown={() => {submittingDraft.current = true;}} onClick={() => {submittingDraft.current = false; draftMachine.acceptServerConflict();}}>{ko.loadServerDraft}</button><button type="button" onMouseDown={() => {submittingDraft.current = true;}} onClick={() => {submittingDraft.current = false; void draftMachine.keepLocalOverConflict();}}>{ko.keepLocalDraft}</button></div></div>}
    {draftSnap.status === "error" && !draftSnap.attachmentUncertain && !writeError && draftLoad !== "error" && <InlineError message={ko.draftSaveError} retry={() => void draftMachine.save()} />}
    {metaRetry && <InlineError message={ko.metaUpdateError} retry={metaRetry} />}
    </div><form className="read-composer" hidden={activeTab !== "conversation"} onSubmit={event => void submitDraftForm(event)}>
      <AttachmentControls onBusyChange={busy => {attachmentProcessing.current = busy; setAttachmentProcessingBusy(busy);}} clients={clients} sessionId={id} attachments={draftSnap.attachments} disabled={draftLoad !== "ready" || draftSnap.attachmentBusy || draftSnap.status === "saving" || Boolean(draftSnap.conflict)} uncertain={draftSnap.attachmentUncertain} mutate={draftMachine.mutateAttachment} refresh={() => void loadDraft(undefined, true)} />
      <label className="read-field">{ko.composerLabel}
        <textarea aria-label={ko.composerLabel} rows={2} value={draftSnap.text} placeholder={enterToSend ? ko.composerPlaceholder : ko.composerPlaceholderButtonOnly} onChange={event => draftMachine.edit(event.target.value)} onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={() => {ime.onInputBlur(); if (draftSnap.conflict || submittingDraft.current) {submittingDraft.current = false; return;} if (draftSnap.dirty) void draftMachine.save();}} onKeyDown={event => {ime.onKeyDown(event); if (enterToSend && event.key === "Enter" && !event.shiftKey && !ime.blocksSubmit()) {event.preventDefault(); void submitDraftForm(event);}}} onKeyUp={ime.onKeyUp} />
      </label>
      <div className="read-composer-bar">
        <div className="read-pill-group">
          {s && <button type="button" disabled={metaBusy} aria-pressed={s.favorite} onClick={() => void updateMeta({favorite: !s.favorite})}>{ko.favoriteToggle}</button>}
          {s && <button type="button" disabled={metaBusy} aria-pressed={s.archived} onClick={() => void updateMeta({archived: !s.archived})}>{ko.archiveToggle}</button>}
          {draftSnap.status === "saving" && <small className="read-muted-text" role="status">{ko.draftSaving}</small>}
          {draftSnap.status === "dirty" && <small className="read-muted-text" role="status">{ko.draftUnsaved}</small>}
          {draftSnap.status === "saved" && <small className="read-muted-text" role="status">{ko.draftSaved} (r{String(draftSnap.revision)})</small>}
        </div>
        <div className="read-approval-actions">
          <button type="button" disabled={attachmentProcessingBusy || draftLoad !== "ready" || draftSnap.attachmentBusy || draftSnap.attachmentUncertain || draftSnap.status === "saving" || Boolean(draftSnap.conflict)} onMouseDown={() => {submittingDraft.current = true;}} onClick={() => {submittingDraft.current = false; void draftMachine.save();}}>{ko.saveDraftAction}</button>
          <button type="submit" className="read-primary-btn" disabled={writeBusy || uncertainSubmit || attachmentProcessingBusy || draftSnap.attachmentBusy || draftSnap.attachmentUncertain || draftLoad !== "ready" || !session.data?.sendEligible || !draftSnap.text.trim() || draftSnap.status === "saving" || Boolean(draftSnap.conflict)} onMouseDown={() => {submittingDraft.current = true;}} onKeyDown={ime.onSubmitButtonKeyDown} onClick={() => ime.explicitSubmit()}>{ko.sendAction}</button>
        </div>
      </div>
    </form>
  </div>
  <aside className="read-inspector" aria-label={ko.inspectorTitle}>
    <section className="read-inspector-card">
      <h2>{ko.inspectorTitle}</h2>
      <dl className="read-inspector-dl">
        <dt>{ko.effectiveAccessLabel}</dt><dd>{formatObservedAccess(s?.effectiveAccess ?? "", s?.health === Health.READY ? s.freshness : "stale")}</dd>
        <dt>{ko.approval}</dt><dd>{s?.pendingApprovals ? `${s.pendingApprovals}건` : "없음"}</dd>
      </dl>
    </section>
    <section className="read-inspector-card">
      <h2>{ko.tabFiles} ({ko.recentFilesScope})</h2>
      {changedFiles.length === 0 ? <p className="read-muted-text">{ko.noChangedFiles}</p> : <div className="read-pill-group">{changedFiles.map(path => <span className="read-access-tag" key={path}>{path}</span>)}</div>}
    </section>
    <details className="read-inspector-details">
      <summary>{ko.policyTitle}</summary>
      <p>{verifiedAuto ? ko.policyDesc : ko.policyPendingDesc}</p>
      <dl className="read-inspector-dl">
        <dt>{ko.stateRevisionLabel}</dt><dd>r{String(s?.stateRevision ?? 0n)}</dd>
        <dt>{ko.chronoStream}</dt><dd>{activities.length === 0 ? "0" : `${ko.chronoStep} 1..${activities.length}`}</dd>
      </dl>
    </details>
  </aside></div></section>;
}
