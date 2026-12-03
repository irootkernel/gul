import {createHaeryongClient, createPositionSaver} from "./library/client";
import {libraryConsoleCopy as copy} from "./i18n/ko";
import {useEffect, useRef, useState, type MouseEvent} from "react";
import {libraryNativeAction, type LibraryRequest} from "./platform/library-transport";
import {libraryContexts, LibraryViewerChannel, librarySandbox} from "./library-viewer";
import {consoleFragment, k2Id, libraryConsoleBase, libraryId, libraryLogicalRoute, librarySelection, libraryViewURL, type LibrarySelection} from "./read-router";

type SessionKey = {version_id: string; session_id: string; workspace: string};
type Active = {
  key: SessionKey;
  frame: HTMLIFrameElement;
  channel: LibraryViewerChannel;
  abort: AbortController;
  removeListener(): void;
  renewDelay: number;
  renewal?: ReturnType<typeof setTimeout>;
  revalidating?: Promise<void>;
  savePosition: ReturnType<typeof createPositionSaver> | undefined;
};
type Handoff = {url: string; secret: string; expires_at: string};
type Opened = {version_id: string; session_id: string; render_origin: string; lease_expires_at: string; handoff: Handoff};

const contentKey = () => document.querySelector<HTMLMetaElement>('meta[name="gul-library-origins"]')?.content;
const returnOrigin = () => document.querySelector<HTMLMetaElement>('meta[name="gul-library-return"]')?.content || location.origin;

function submitHandoff(frame: HTMLIFrameElement, opened: Opened, selection: LibrarySelection) {
  const url = new URL(opened.handoff.url);
  if (url.origin !== opened.render_origin || url.origin === location.origin || url.pathname !== "/__haeryong/handoff" ||
      url.username || url.password || url.search || url.hash || Date.parse(opened.handoff.expires_at) <= Date.now()) throw new Error("invalid handoff");
  const path = "/" + selection.page.split("/").map(encodeURIComponent).join("/");
  url.searchParams.set("page", path + (selection.query ? "?" + selection.query : "") + (selection.fragment ? "#" + selection.fragment : ""));
  const form = document.createElement("form");
  form.method = "POST";
  form.target = frame.name;
  form.action = url.href;
  form.hidden = true;
  const input = document.createElement("input");
  input.type = "hidden";
  input.name = "secret";
  input.value = opened.handoff.secret;
  opened.handoff.secret = "";
  form.append(input);
  document.body.append(form);
  try { form.submit(); }
  finally { input.value = ""; form.remove(); }
}

export function LibraryViewerShell({request, signOut}: {request: LibraryRequest; signOut?: () => Promise<void>}) {
  const selection = useRef(librarySelection(window.location.search, window.location.hash));
  const container = useRef<HTMLDivElement>(null);
  const active = useRef<Active>(undefined);
  const opening = useRef<Promise<void>>(undefined);
  const pendingClose = useRef<SessionKey>(undefined);
  const closing = useRef<Promise<boolean>>(undefined);
  const navigating = useRef(false);
  const generation = useRef(0);
  const [busy, setBusy] = useState(false);
  const [ready, setReady] = useState(false);
  const [message, setMessage] = useState("");
  const [region, setRegion] = useState("");
  const [positionState, setPositionState] = useState<"saved" | "conflict" | "uncertain">();

  function closePending() {
    const key = pendingClose.current;
    if (!key) return Promise.resolve(true);
    closing.current ??= request("Close", key, {keepalive: true, signal: AbortSignal.timeout(5000)})
      .then(response => {
        if (response.status !== 204) return false;
        pendingClose.current = undefined;
        return true;
      }).catch(() => false).finally(() => {closing.current = undefined;});
    return closing.current;
  }

  function closeKey(key: SessionKey) {
    pendingClose.current = key;
    return closePending();
  }

  function retire(captured: Active) {
    if (active.current !== captured) return closePending();
    active.current = undefined;
    captured.channel.dispose();
    captured.removeListener();
    captured.abort.abort();
    clearTimeout(captured.renewal);
    captured.frame.remove();
    setReady(false);
    setRegion("");
    setPositionState(undefined);
    return closeKey(captured.key);
  }

  async function stop() {
    generation.current++;
    const completion = active.current ? retire(active.current) : closePending();
    const inFlight = opening.current;
    if (inFlight) {
      await inFlight;
      return !pendingClose.current;
    }
    return completion;
  }

  function expired(captured: Active) {
    if (active.current !== captured) return;
    void retire(captured);
    setMessage("뷰어 연결이 종료되었습니다. 다시 열어 주세요.");
  }

  function schedule(captured: Active, at?: number) {
    if (at !== undefined) {
      const remaining = at - Date.now();
      if (!Number.isFinite(remaining) || remaining <= 0) { expired(captured); return; }
      captured.renewDelay = Math.max(25, Math.min(60000, remaining / 3));
    }
    clearTimeout(captured.renewal);
    captured.renewal = setTimeout(() => void renew(captured), captured.renewDelay);
  }

  function renew(captured: Active): Promise<void> {
    if (active.current !== captured) return Promise.resolve();
    captured.revalidating ??= (async () => {
      try {
        const response = await request("Renew", captured.key, {signal: AbortSignal.any([captured.abort.signal, AbortSignal.timeout(5000)])});
        if (!response.ok) throw new Error("lease denied");
        const renewed = await response.json();
        if (renewed.state !== "active" || renewed.session_id !== captured.key.session_id) throw new Error("lease binding changed");
        if (active.current === captured) schedule(captured, renewed.lease_expires_at === undefined ? undefined : Date.parse(renewed.lease_expires_at));
      } catch { expired(captured); }
    })().finally(() => {delete captured.revalidating;});
    return captured.revalidating;
  }

  async function watch(captured: Active) {
    const signal = captured.abort.signal;
    while (!signal.aborted) {
      try {
        const response = await request("Watch", captured.key, {signal});
        if (!response.ok || !response.body) throw new Error("watch unavailable");
        const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
        try {
          let pending = "";
          while (!signal.aborted) {
            const {done, value} = await reader.read();
            if (done) break;
            pending += value;
            if (pending.length > 16384) throw new Error("invalid event frame");
            const lines = pending.split("\n");
            pending = lines.pop() ?? "";
            for (const line of lines) {
              const event: unknown = JSON.parse(line);
              if (event === "ready" || event === "resync.required" || event === "document.lifecycle_changed" ||
                  event === "library.invalidated" || event === "resource.invalidated" || event === "policy.changed") {
                // An event observed during an earlier renew needs a fresh check
                // after that request settles.
                const inFlight = captured.revalidating;
                if (inFlight) await inFlight;
                await renew(captured);
              }
            }
          }
        } finally {await reader.cancel().catch(() => {});}
      } catch { /* A lost stream forces a current-lease check before reconnect. */ }
      if (signal.aborted) return;
      await renew(captured);
      if (!signal.aborted) await new Promise(resolve => setTimeout(resolve, 500));
    }
  }

  async function open() {
    const pick = selection.current;
    const key = contentKey();
    if (!pick || !key || active.current || opening.current || navigating.current || !container.current) return;
    if (pendingClose.current && !await closePending()) {
      setMessage("뷰어 연결을 닫지 못했습니다. 다시 시도해 주세요.");
      return;
    }
    if (active.current || opening.current || navigating.current || !container.current) return;
    const run = ++generation.current;
    setBusy(true);
    setMessage("");
    opening.current = (async () => {
      let capturedKey: SessionKey | undefined;
      try {
        const response = await request("Open", {workspace: pick.workspace, version_id: pick.version, content_origins_key: key}, {signal: AbortSignal.timeout(10000)});
        if (response.status === 409) {
          const failure = await response.json();
          if (run === generation.current && failure.code === "stale_content_origins") {
            window.location.reload();
            return;
          }
        }
        if (response.status === 401 && location.protocol === "http:") { libraryNativeAction("refresh"); return; }
        if (response.status !== 201) throw new Error("open denied");
        const opened: Opened = await response.json();
        if (!libraryId(opened.session_id) || opened.version_id !== pick.version) throw new Error("invalid render session");
        capturedKey = {version_id: opened.version_id, session_id: opened.session_id, workspace: pick.workspace};
        if (generation.current !== run || !container.current || !opened.handoff?.secret) {
          opened.handoff && (opened.handoff.secret = "");
          await closeKey(capturedKey);
          return;
        }

        const frame = document.createElement("iframe");
        frame.name = "gul-library-" + crypto.randomUUID();
        frame.title = "Library 문서";
        frame.src = "about:blank";
        frame.className = "library-viewer-frame";
        frame.setAttribute("sandbox", librarySandbox);
        container.current.append(frame);
        const frameWindow = frame.contentWindow;
        if (!frameWindow) {frame.remove(); throw new Error("missing frame window");}
        const abort = new AbortController();
        let connected = false;
        let openedByUser = false;
        let pending: LibrarySelection | undefined;
        const savePosition = k2Id(pick.version) && location.protocol === "http:" ?
          createPositionSaver(createHaeryongClient(request,pick.workspace,abort.signal),pick.version,
            state => {if(!abort.signal.aborted) setPositionState(state);}) : undefined;
        const channel = new LibraryViewerChannel({
          frame: frameWindow, origin: opened.render_origin, document: pick.document, version: pick.version, firstPage: pick.page,
          logicalRoute: location.origin + libraryLogicalRoute(pick),
          contexts: location.protocol === "http:" ? (binding, signal) => libraryContexts(request, {session_id: opened.session_id, workspace: pick.workspace}, binding, signal) : undefined,
          location: loc => {
            const selected = {...pick, ...loc};
            const previous = selection.current;
            selection.current = selected;
            if (openedByUser && previous && (previous.page !== loc.page || previous.query !== loc.query || previous.fragment !== loc.fragment)) {
              if (connected) void savePosition?.(loc);
              else pending = selected;
            }
            const href = libraryViewURL(selected);
            if (href !== location.pathname + location.search + location.hash) history.replaceState(null, "", href);
          },
          ready: ready => {
            connected = ready;
            setReady(ready);
            if (ready) {
              openedByUser = true;
              if (pending) void savePosition?.(pending);
              pending = undefined;
            } else setRegion("");
          },
          display: (type, payload) => {
            if (type === "viewer.error") setMessage("뷰어에서 문제가 발생했습니다.");
            if (type === "region.selected" || type === "state.changed") setRegion(consoleFragment(payload.region_id) ? payload.region_id : "");
            if (type === "region.focused" && !payload.focused) setMessage("선택한 영역으로 이동할 수 없습니다.");
          },
        });
        const receive = (event: MessageEvent) => {channel.accept(event);};
        window.addEventListener("message", receive);
        const captured: Active = {key: capturedKey, frame, channel, abort, savePosition, renewDelay: 0, removeListener: () => window.removeEventListener("message", receive)};
        active.current = captured;
        submitHandoff(frame, opened, pick);
        schedule(captured, Date.parse(opened.lease_expires_at));
        if (active.current === captured) void watch(captured);
      } catch {
        if (active.current) await retire(active.current);
        else if (capturedKey) await closeKey(capturedKey);
        if (run === generation.current) setMessage("Library 문서를 열 수 없습니다.");
      }
    })().finally(() => {opening.current = undefined; setBusy(false);});
  }

  useEffect(() => {
    const leave = () => {void stop();};
    const restore = () => {if (active.current && !document.hidden) void renew(active.current);};
    window.addEventListener("pagehide", leave);
    window.addEventListener("gul-library-close", leave);
    window.addEventListener("online", restore);
    document.addEventListener("visibilitychange", restore);
    return () => {
      window.removeEventListener("pagehide", leave);
      window.removeEventListener("gul-library-close", leave);
      window.removeEventListener("online", restore);
      document.removeEventListener("visibilitychange", restore);
      leave();
    };
  }, [request]);

  function navigate(event: MouseEvent<HTMLAnchorElement>) {
    if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    if (navigating.current) return;
    const url = event.currentTarget.href;
    navigating.current = true;
    void stop().then(closed => {
      if (closed) window.location.assign(url);
      else {
        navigating.current = false;
        setMessage("뷰어 연결을 닫지 못했습니다. 다시 시도해 주세요.");
      }
    });
  }

  return <main className="read-form-card library-viewer">
    <header><h1>Library 뷰어</h1>
      <nav aria-label="Library">
        <a href={returnOrigin() + libraryConsoleBase(selection.current?.workspace)} onClick={navigate}>Library</a>{" · "}
        <a href={returnOrigin() + "/settings"} onClick={navigate}>설정</a>
      </nav>
      <button type="button" onClick={() => void stop().then(() => signOut ? signOut() : libraryNativeAction("logout"))}>로그아웃</button>
    </header>
    {!selection.current ? <p>문서와 버전이 지정된 Library 링크를 열어 주세요.</p> :
      !contentKey() ? <p role="status">등록된 Library 렌더러를 사용할 수 없습니다.</p> :
      <button type="button" onClick={open} disabled={busy || active.current !== undefined}>문서 열기</button>}
    {ready && region && <button type="button" onClick={() => {
      active.current?.frame.focus();
      active.current?.channel.focus(region);
    }}>선택 영역으로 이동</button>}
    {ready && <p role="status" data-library-ready>뷰어 연결됨</p>}
    {positionState && <p role="status">{copy[positionState]}</p>}
    {ready && (positionState === "conflict" || positionState === "uncertain") && active.current?.savePosition &&
      <button type="button" onClick={() => {
        const pick = selection.current;
        if (pick) void active.current?.savePosition?.(pick,true);
      }}>{copy.savePosition}</button>}
    {message && <p role="alert">{message}</p>}
    <div ref={container} />
  </main>;
}
