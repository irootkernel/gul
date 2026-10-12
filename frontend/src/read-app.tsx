import {useEffect, useLayoutEffect, useRef, useState, type MouseEvent} from "react";
import {QueryClient, QueryClientProvider, useInfiniteQuery, useQuery, useQueryClient, type InfiniteData} from "@tanstack/react-query";
import {ConversationKind, DeltaKind, Health, SessionState, type ConversationItem, type ListConversationResponse, type SessionSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {conversationCopy, healthCopy, ko, modeCopy, stateCopy} from "./i18n/ko";
import {validateConversation, validateSummary, verifiedOriginal, type ReadClients} from "./read-clients";
import {readRoute, type ReadRoute} from "./read-router";
import {ReadMarkdown} from "./read-markdown";
import {refreshConversation} from "./read-cache";
import {StreamController} from "./read-stream";
import "./read-styles.css";

export function ReadApp({clients}: {clients: ReadClients}) {
  const [queries] = useState(() => new QueryClient({defaultOptions: {queries: {retry: 0, staleTime: 30000, refetchOnWindowFocus: false}, mutations: {retry: 0}}}));
  useEffect(() => () => queries.clear(), [queries]);
  return <QueryClientProvider client={queries}><ReadShell clients={clients} /></QueryClientProvider>;
}
function ReadShell({clients}: {clients: ReadClients}) {
  const query = useQueryClient();
  const [route, setRoute] = useState<ReadRoute>(() => readRoute(window.location));
  const [connected, setConnected] = useState(false);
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
        if ([DeltaKind.STATE, DeltaKind.INTERACTION, DeltaKind.ATTEMPT, DeltaKind.HEALTH, DeltaKind.ACTIVITY, DeltaKind.CONVERSATION].some(kind => kinds.has(kind))) void query.invalidateQueries({queryKey: ["session", id]});
        if (kinds.has(DeltaKind.CONVERSATION)) void refresh(id);
      }
    }, setConnected);
    controller.current = stream; stream.start();
    const visibility = () => {if (document.visibilityState === "visible") stream.visible();};
    document.addEventListener("visibilitychange", visibility);
    return () => {stream.stop(); controller.current = undefined; document.removeEventListener("visibilitychange", visibility);};
  }, [clients, query]);
  useEffect(() => {
    const focus = () => {const stream = controller.current; if (stream) void clients.events.focus({streamId: stream.id, sessionIds: sessionId ? [sessionId] : [], visible: document.visibilityState === "visible"}).catch(() => {});};
    focus(); const timer = setInterval(focus, 30000); document.addEventListener("visibilitychange", focus);
    return () => {clearInterval(timer); document.removeEventListener("visibilitychange", focus);};
  }, [clients, sessionId]);
  function navigate(event: MouseEvent<HTMLAnchorElement>) {
    if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const url = new URL(event.currentTarget.href); if (url.origin !== window.location.origin) return;
    event.preventDefault(); window.history.pushState(null, "", url.pathname + url.search); setRoute(readRoute(window.location));
  }
  const links = <><a href="/" aria-current={route.kind === "inbox" ? "page" : undefined} onClick={navigate}>{ko.inbox}</a><a href="/sessions" aria-current={route.kind === "sessions" ? "page" : undefined} onClick={navigate}>{ko.sessions}</a></>;
  return <div className="read-app" lang="ko">
    <aside className="read-rail"><a className="read-brand" href="/" onClick={navigate}>Gul</a><nav aria-label="메뉴">{links}</nav></aside>
    <main className="read-main">
      <div className="read-connection" role="status" aria-live="polite">{connected ? ko.connected : ko.connecting}</div>
      {route.kind === "session" ? <SessionView key={route.id} id={route.id} entry={route.entry} clients={clients} navigate={navigate} updateError={updateErrors.has(route.id)} refresh={() => void refresh(route.id)} /> : <SessionList inbox={route.kind === "inbox"} clients={clients} navigate={navigate} />}
    </main>
    <nav className="read-bottom" aria-label="메뉴">{links}</nav>
  </div>;
}
function InlineError({retry}: {retry: () => void}) {return <div className="read-error" role="alert"><p>{ko.readError}</p><button onClick={retry}>{ko.retry}</button></div>;}
function SessionLink({s, navigate}: {s: SessionSummary; navigate: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  return <a className="read-session-row" href={`/s/${encodeURIComponent(s.sessionId)}`} onClick={navigate}>
    <div><strong>{s.name}</strong><span className="read-pill">{stateCopy[s.state]}</span></div>
    <p>{s.preview || modeCopy[s.mode]}</p>
    <small>{s.pendingApprovals ? `${ko.approval} ${s.pendingApprovals}` : healthCopy[s.health]}</small>
  </a>;
}
function SessionList({inbox, clients, navigate}: {inbox: boolean; clients: ReadClients; navigate: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const [search, setSearch] = useState(""); const [filter, setFilter] = useState<"all" | "favorites" | "archived">("all");
  const result = useInfiniteQuery({queryKey: ["sessions"], initialPageParam: "", queryFn: async ({pageParam, signal}) => {
    const page = await clients.sessions.listSessions({beforeSessionId: pageParam, limit: 100}, {signal});
    if (page.sessions.length > 100) throw new Error("invalid session page"); page.sessions.forEach(validateSummary); return page;
  }, getNextPageParam: page => page.nextBeforeSessionId || undefined});
  const sessions = result.data?.pages.flatMap(page => page.sessions).filter(s => s.name.toLocaleLowerCase().includes(search.toLocaleLowerCase()) && (filter === "favorites" ? s.favorite && !s.archived : filter === "archived" ? s.archived : !s.archived)) ?? [];
  const attention = sessions.filter(s => s.state === SessionState.NEEDS_ATTENTION || s.unread);
  return <section className="read-list"><h1>{inbox ? ko.inbox : ko.sessions}</h1>
    {!inbox && <><label className="read-search">{ko.search}<input type="search" value={search} onChange={event => setSearch(event.target.value)} /></label><div className="read-filters">{(["all", "favorites", "archived"] as const).map(f => <button key={f} aria-pressed={filter === f} onClick={() => setFilter(f)}>{ko[f]}</button>)}</div></>}
    {result.isPending && <p role="status">{ko.loading}</p>}
    {result.isError && <InlineError retry={() => void result.refetch()} />}
    {inbox && attention.length > 0 && <section><h2>{ko.needsYou}</h2>{attention.map(s => <SessionLink key={s.sessionId} s={s} navigate={navigate} />)}</section>}
    {inbox && <h2>{ko.recent}</h2>}
    {!result.isPending && !sessions.length && <p>{ko.empty}</p>}
    {sessions.map(s => <SessionLink key={s.sessionId} s={s} navigate={navigate} />)}
    {result.hasNextPage && <button disabled={result.isFetchingNextPage} onClick={() => void result.fetchNextPage()}>{ko.older}</button>}
  </section>;
}
function Original({item, id, clients}: {item: ConversationItem; id: string; clients: ReadClients}) {
  const [text, setText] = useState<string | undefined>(); const [busy, setBusy] = useState(false); const [error, setError] = useState(false);
  async function read() {if (busy) return; setBusy(true); setError(false); try {setText(await verifiedOriginal(clients, id, item.cursor));} catch {setError(true);} finally {setBusy(false);}}
  return <>{text === undefined ? <button disabled={busy} onClick={() => void read()}>{busy ? ko.loading : ko.original}</button> : <pre className="read-original">{text}</pre>}{error && <InlineError retry={() => void read()} />}</>;
}
function SessionView({id, entry, clients, navigate, updateError, refresh}: {id: string; entry: string; clients: ReadClients; navigate: (event: MouseEvent<HTMLAnchorElement>) => void; updateError: boolean; refresh: () => void}) {
  const query = useQueryClient();
  const scroll = useRef<HTMLDivElement>(null); const anchor = useRef<{cursor: string; offset: number} | undefined>(undefined); const nearBottom = useRef(true);
  const [olderBusy, setOlderBusy] = useState(false); const [olderError, setOlderError] = useState(false);
  const [jump, setJump] = useState(false); const [detached, setDetached] = useState(Boolean(entry));
  const session = useQuery({queryKey: ["session", id], queryFn: async ({signal}) => {const result = await clients.sessions.getSession({sessionId: id}, {signal}); if (!result.session) throw new Error("session missing"); validateSummary(result.session); return result;}});
  const conversation = useInfiniteQuery({queryKey: ["conversation", id, detached ? entry : ""], refetchOnMount: false, staleTime: Infinity, initialPageParam: detached && entry ? (BigInt(entry) + 1n).toString() : "", queryFn: async ({pageParam, signal}) => validateConversation(await clients.conversation.listConversation({sessionId: id, before: pageParam, limit: 50}, {signal})), getNextPageParam: page => page.before || undefined});
  const seen = new Set<string>(); const items = (conversation.data?.pages.flatMap(page => page.items) ?? []).filter(item => {if (seen.has(item.cursor)) return false; seen.add(item.cursor); return true;}).sort((a, b) => BigInt(a.cursor) < BigInt(b.cursor) ? -1 : 1);
  useLayoutEffect(() => {
    const node = scroll.current; if (!node) return;
    if (anchor.current) {
      const entry = node.querySelector<HTMLElement>(`[data-cursor="${anchor.current.cursor}"]`);
      if (entry) node.scrollTop += entry.getBoundingClientRect().top - node.getBoundingClientRect().top - anchor.current.offset;
      anchor.current = undefined;
    }
    else if (!detached && nearBottom.current) node.scrollTop = node.scrollHeight;
    else if (items.length) setJump(true);
  }, [conversation.data, detached]);
  function latest() {refresh(); setDetached(false); nearBottom.current = true; setJump(false); const node = scroll.current; if (node) node.scrollTop = node.scrollHeight;}
  async function older() {
    const before = conversation.data?.pages[conversation.data.pages.length - 1]?.before;
    if (olderBusy || !before) return;
    setOlderBusy(true); setOlderError(false);
    const key = ["older-conversation", id, before];
    try {
      const page = await query.fetchQuery({queryKey: key, queryFn: async ({signal}) => validateConversation(await clients.conversation.listConversation({sessionId: id, before, limit: 50}, {signal})), retry: 0});
      const node = scroll.current;
      if (node) {
        const top = node.getBoundingClientRect().top;
        const entry = [...node.querySelectorAll<HTMLElement>("[data-cursor]")].find(item => item.getBoundingClientRect().bottom >= top);
        if (entry?.dataset.cursor) anchor.current = {cursor: entry.dataset.cursor, offset: entry.getBoundingClientRect().top - top};
      }
      query.setQueryData<InfiniteData<ListConversationResponse, string>>(["conversation", id, detached ? entry : ""], data => {
        if (!data || data.pages[data.pages.length - 1]?.before !== before) return data;
        return {pages: [...data.pages, page], pageParams: [...data.pageParams, before]};
      });
    } catch {anchor.current = undefined; setOlderError(true);}
    finally {setOlderBusy(false); query.removeQueries({queryKey: key, exact: true});}
  }
  const s = session.data?.session;
  return <section className="read-detail">
    <header><a href="/sessions" onClick={navigate}>{ko.back}</a><h1>{s?.name ?? ko.loading}</h1>{s && <div><span className="read-pill">{modeCopy[s.mode]}</span><span className="read-pill">{stateCopy[s.state]}</span></div>}</header>
    {s?.health !== undefined && s.health !== Health.READY && <p className="read-banner">{ko.offline}</p>}
    {s?.historyStatus === "degraded" && <p className="read-banner" role="status">{ko.historyDegraded}</p>}
    {s?.freshness === "capacity_degraded" && <p className="read-banner" role="status">{ko.capacityDegraded}</p>}
    {s?.attention && <p className="read-banner" role="status">{ko.settling}</p>}
    {session.data?.activity.map(activity => <article className="read-activity" key={activity.cursor}><h2>{activity.kind === "CommandCompleted" ? ko.commandCompleted : ko.commandStarted}</h2><code>{activity.safeCommand.join(" ")}</code>{activity.exitStatus !== undefined && <span> {ko.exitStatus} {activity.exitStatus}</span>}<time>{activity.occurredAt ? new Date(Number(activity.occurredAt.seconds) * 1000).toLocaleTimeString("ko-KR") : ""}</time></article>)}
    {s?.manualResolution && <p className="read-banner">{ko.manual}</p>}
    {session.isError && <InlineError retry={() => void session.refetch()} />}
    <div role="tablist" aria-label="세션 내용"><button role="tab" aria-selected="true" aria-controls="read-timeline">{ko.conversation}</button></div>
    <div id="read-timeline" role="tabpanel" className="read-timeline" ref={scroll} onScroll={() => {const node = scroll.current; if (node) nearBottom.current = node.scrollHeight - node.scrollTop - node.clientHeight < 80;}}>
      {conversation.hasNextPage && <button disabled={olderBusy} onClick={() => void older()}>{ko.older}</button>}
      {conversation.isPending && <p role="status">{ko.loading}</p>}
      {(conversation.isError || updateError || olderError) && <InlineError retry={olderError ? () => void older() : conversation.data ? refresh : () => void conversation.refetch()} />}
      {!conversation.isPending && !items.length && <p>{ko.noConversation}</p>}
      {items.map(item => <article className={`read-message ${item.kind === ConversationKind.USER ? "read-user" : "read-answer"}`} key={item.cursor} data-cursor={item.cursor}><h2>{conversationCopy[item.kind]}</h2>{item.kind === ConversationKind.ASSISTANT ? <ReadMarkdown text={item.text} /> : <p className="read-text">{item.text}</p>}{item.hasOriginal && <Original item={item} id={id} clients={clients} />}</article>)}
      {session.data?.cards.map(card => <article className="read-approval" key={card.interactionId}><h2>{ko.approval}</h2><p>{card.protectedInput ? ko.protected : ko.needsYou}</p></article>)}
    </div>
    {(jump || detached) && <button className="read-jump" onClick={latest}>{detached ? ko.latest : ko.newMessages}</button>}
  </section>;
}
