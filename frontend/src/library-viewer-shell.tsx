import {createHaeryongClient, createPositionSaver, readLibraryBootstrap, resumeLibrarySelection, trackLibraryScroll, LibraryReadError, type ReaderBootstrap} from "./library/client";
import {ErrorCard, extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {libraryCopy, libraryConsoleCopy as copy} from "./i18n/ko";
import {useEffect, useRef, useState, type MouseEvent} from "react";
import {LibraryAttachmentError, libraryNativeAction, navigateLibrarySave, prepareLibraryBlob, type LibraryRequest} from "./platform/library-transport";
import {libraryContexts, LibraryViewerChannel, librarySandbox, openRejectedWithoutSession, selectViewerLocation, waitForLibraryClose} from "./library-viewer";
import {consoleFragment, consolePage, k2Id, libraryConsoleBase, libraryId, libraryLogicalRoute, librarySelection, libraryViewURL, type LibrarySelection} from "./read-router";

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
type Opened = {version_id: string; session_id: string; page: string; render_origin: string; lease_expires_at: string; handoff: Handoff};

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
  let secret = opened.handoff.secret;
  opened.handoff.secret = "";
  form.addEventListener("formdata", event => event.formData.append("secret", secret), {once: true});
  document.body.append(form);
  try { form.submit(); }
  finally { secret = ""; form.remove(); }
}

export function LibraryViewerShell({request, signOut}: {request: LibraryRequest; signOut?: () => Promise<void>}) {
  const selection = useRef(librarySelection(window.location.search, window.location.hash));
  const container = useRef<HTMLDivElement>(null);
  const active = useRef<Active>(undefined);
  const opening = useRef<Promise<void>>(undefined);
  const openUncertain = useRef(false);
  const pendingClose = useRef<SessionKey>(undefined);
  const closing = useRef<Promise<boolean>>(undefined);
  const lastCloseError = useRef<ObservedErrorMetadata>(undefined);
  const navigating = useRef(false);
  const generation = useRef(0);
  const [busy, setBusy] = useState(false);
  const [ready, setReady] = useState(false);
  const [errorCard, setErrorCard] = useState<{message: string; meta?: ObservedErrorMetadata | undefined} | undefined>();
  const setMessage = (msg: string, meta?: ObservedErrorMetadata) => setErrorCard(msg ? {message: msg, ...(meta ? {meta} : {})} : undefined);
  const [region, setRegion] = useState("");
  const [positionState, setPositionState] = useState<"saved" | "conflict" | "uncertain">();
  const [positionError, setPositionError] = useState<ObservedErrorMetadata | undefined>();
  const [scrollState, setScrollState] = useState<"saved" | "conflict" | "uncertain">();
  const [scrollError, setScrollError] = useState<ObservedErrorMetadata | undefined>();
  const [retryScroll, setRetryScroll] = useState<() => void>();
  const [bootstrap, setBootstrap] = useState<ReaderBootstrap>();
  const [blob, setBlob] = useState<{url: string; name: string}>();
  const [saving, setSaving] = useState(false);
  const [blobFile, setBlobFile] = useState<ReaderBootstrap["files"][number]>();
  const lifetime = useRef<AbortController>(undefined);
  const scopes = (document.querySelector<HTMLMetaElement>('meta[name="gul-library-workspaces"]')?.content ?? "")
    .split(" ").filter(libraryId);
  const needsScope = scopes.length > 1 && !selection.current?.workspace;
  const tailnet = location.protocol === "https:";

  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    const pick = selection.current;
    if (pick && !needsScope) {
      void readLibraryBootstrap(request, pick, controller.signal).then(result => {
        if (controller.signal.aborted) return;
        if (result.state === "ready" && !contentKey()) {
          if (!history.state?.gulLibraryPolicyRefreshed) {
            history.replaceState({...history.state, gulLibraryPolicyRefreshed: true}, "");
            location.reload();
            return;
          }
          setMessage("보안 정책을 갱신한 뒤 문서를 열어 주세요.");
        }
        setBootstrap(result);
      }).catch(error => {
        if (!controller.signal.aborted) setMessage(error instanceof LibraryReadError ? libraryCopy[error.state] : libraryCopy.unavailable, error instanceof LibraryReadError ? error.metadata : undefined);
      });
    }
    return () => controller.abort();
  }, [request, needsScope]);

  useEffect(() => {
    if (!blob) return;
    const discard = () => URL.revokeObjectURL(blob.url);
    window.addEventListener("pagehide", discard, {once: true});
    return () => {
      window.removeEventListener("pagehide", discard);
      discard();
    };
  }, [blob]);

  async function download(file: ReaderBootstrap["files"][number], useBlob: boolean) {
    const pick = selection.current, signal = lifetime.current?.signal;
    if (!pick || !signal || signal.aborted || saving || !tailnet || opening.current || openUncertain.current) return;
    const target = {workspace: pick.workspace, version_id: pick.version};
    setSaving(true);
    setBlob(undefined);
    setMessage("");
    try {
      if (useBlob) {
        const result = await prepareLibraryBlob(request, target, file, signal);
        if (signal.aborted) URL.revokeObjectURL(result.url);
        else setBlob(result);
      } else if (!await navigateLibrarySave(request, target, file, signal) && !signal.aborted) {
        setBlobFile(file);
      }
    } catch (error) {
      if (!signal.aborted) {
        const msg = error instanceof Error && error.message === "library download too large"
          ? libraryCopy.downloadLimit
          : libraryCopy.downloadFailed;
        setMessage(msg, error instanceof LibraryAttachmentError ? error.metadata : undefined);
      }
    } finally {
      if (!signal.aborted) setSaving(false);
    }
  }

  async function moreFiles() {
    const pick = selection.current, signal = lifetime.current?.signal, cursor = bootstrap?.next_cursor;
    if (!pick || !signal || !cursor || saving) return;
    setSaving(true);
    try {
      const next = await readLibraryBootstrap(request, pick, signal, cursor);
      if (!signal.aborted) setBootstrap(before => before && {...next, files: [...before.files, ...next.files]});
    } catch (error) {
      if (!signal.aborted) setMessage(error instanceof LibraryReadError ? libraryCopy[error.state] : libraryCopy.unavailable, error instanceof LibraryReadError ? error.metadata : undefined);
    } finally {
      if (!signal.aborted) setSaving(false);
    }
  }

  async function resume() {
    const pick = selection.current, signal = lifetime.current?.signal;
    if (!pick || !signal || signal.aborted || active.current || opening.current || navigating.current) return;
    try {
      const {value} = await createHaeryongClient(request, pick.workspace, signal).position(pick.version);
      if (signal.aborted || active.current) return;
      const resumed = resumeLibrarySelection(pick, value);
      if (resumed) leaveFor(() => {
        const url = libraryViewURL(resumed);
        if (url.split("#", 1)[0] === location.pathname + location.search) {
          history.pushState(null, "", url);
          location.reload();
        } else location.assign(url);
      });
    } catch (error) {
      if (!signal.aborted) setMessage(copy.uncertain, error instanceof LibraryReadError ? error.metadata : undefined);
    }
  }

  function closePending() {
    const key = pendingClose.current;
    if (!key) return Promise.resolve(true);
    if (!closing.current) {
      lastCloseError.current = undefined;
      closing.current = request("Close", key, {keepalive: true, signal: AbortSignal.timeout(5000)})
        .then(async response => {
          if (response.status !== 204) {
            const body = await response.json().catch(() => null);
            lastCloseError.current = extractResponseErrorMetadata(response, "library.Close", body);
            return false;
          }
          lastCloseError.current = undefined;
          pendingClose.current = undefined;
          return true;
        }).catch(() => false).finally(() => {closing.current = undefined;});
    }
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
    setPositionError(undefined);
    setScrollState(undefined);
    setScrollError(undefined);
    setRetryScroll(undefined);
    return closeKey(captured.key);
  }

  async function stop() {
    generation.current++;
    const completion = active.current ? retire(active.current) : closePending();
    return waitForLibraryClose(completion, opening.current, () => openUncertain.current || pendingClose.current !== undefined);
  }

  function expired(captured: Active, reason?: string, meta?: ObservedErrorMetadata) {
    if (active.current !== captured) return;
    void retire(captured);
    setMessage("뷰어 연결이 종료되었습니다. 다시 열어 주세요.", meta ?? (reason ? {source: "iframe", reason} : undefined));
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
      let failureMeta: ObservedErrorMetadata | undefined;
      try {
        const response = await request("Renew", captured.key, {signal: AbortSignal.any([captured.abort.signal, AbortSignal.timeout(5000)])});
        if (!response.ok) {
          const body = await response.json().catch(() => null);
          failureMeta = extractResponseErrorMetadata(response, "library.Renew", body);
          throw new Error("lease denied");
        }
        const renewed = await response.json();
        if (renewed.state !== "active" || renewed.session_id !== captured.key.session_id) throw new Error("lease binding changed");
        if (active.current === captured) schedule(captured, renewed.lease_expires_at === undefined ? undefined : Date.parse(renewed.lease_expires_at));
      } catch { expired(captured, undefined, failureMeta); }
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
    const selected = selection.current;
    const initial = selected && bootstrap?.state === "ready" && consolePage(bootstrap.page) ? {...selected, page: bootstrap.page} : undefined;
    const key = contentKey();
    if (!initial || !key || saving || active.current || opening.current || openUncertain.current || navigating.current || !container.current) return;
    if (pendingClose.current && !await closePending()) {
      setMessage("뷰어 연결을 닫지 못했습니다. 다시 시도해 주세요.", lastCloseError.current);
      return;
    }
    if (active.current || opening.current || openUncertain.current || navigating.current || !container.current) return;
    const run = ++generation.current;
    setBusy(true);
    setMessage("");
    openUncertain.current = true;
    opening.current = (async () => {
      let capturedKey: SessionKey | undefined;
      try {
        const response = await request("Open", {workspace: initial.workspace, version_id: initial.version, document_id: initial.document, page: initial.page,
          content_origins_key: key}, {signal: AbortSignal.timeout(10000)});
        if (response.status !== 201) {
          const failure = response.status === 409 ? await response.json().catch(() => undefined) : undefined;
          const meta = extractResponseErrorMetadata(response, "/gul.v2.Library/Open", failure);
          if (!openRejectedWithoutSession(response, failure?.code)) throw new LibraryReadError("unavailable", failure?.code ?? "", response.status, meta);
          openUncertain.current = false;
          if (run !== generation.current) return;
          if (response.status === 401) {
            if (location.protocol === "http:") libraryNativeAction("refresh");
            return;
          }
          if (failure?.code === "renderer_bind_conflict") {
            setMessage(libraryCopy.rendererConflict, meta);
            return;
          }
          if (["stale_content_origins", "renderer_remote_unmapped"].includes(failure?.code)) {
            window.location.reload();
          } else {
            setMessage(failure?.code === "renderer_tailnet_first_required" ? libraryCopy.remoteFirst :
              response.status === 429 ? libraryCopy.busy : "Library 문서를 열 수 없습니다.", meta);
          }
          return;
        }
        const opened: Opened = await response.json();
        if (!libraryId(opened.session_id) || opened.version_id !== initial.version) throw new Error("invalid render session");
        capturedKey = {version_id: opened.version_id, session_id: opened.session_id, workspace: initial.workspace};
        openUncertain.current = false;
        if (generation.current !== run || !container.current || !opened.handoff?.secret || !consolePage(opened.page)) {
          opened.handoff && (opened.handoff.secret = "");
          await closeKey(capturedKey);
          return;
        }
        const {resume, ...pick} = {...initial, page: opened.page};
        let resumePending = resume === true;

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
        let liveLocation = pick;
        let handshakeTimer: ReturnType<typeof setTimeout> | undefined;
        const html = /\.html?$/i.test(pick.page);
        const savePosition = k2Id(pick.version) ?
          createPositionSaver(createHaeryongClient(request,pick.workspace,abort.signal),pick.version,
            (state, meta) => {
              if (!abort.signal.aborted) {
                setPositionState(state);
                setPositionError(state === "saved" ? undefined : meta);
              }
            }) : undefined;
        const channel = new LibraryViewerChannel({
          frame: frameWindow, origin: opened.render_origin, document: pick.document, version: pick.version, firstPage: pick.page,
          logicalRoute: location.origin + libraryLogicalRoute(pick),
          contexts: location.protocol === "http:" ? (binding, signal) => libraryContexts(request, {session_id: opened.session_id, workspace: pick.workspace}, binding, signal) : undefined,
          location: loc => {
            const selected = selectViewerLocation(liveLocation, loc);
            liveLocation = selected;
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
              clearTimeout(handshakeTimer);
              openedByUser = true;
              if (pending) void savePosition?.(pending);
              pending = undefined;
            } else setRegion("");
          },
          positioned: (binding, signal) => {
            setScrollState(undefined);
            setScrollError(undefined);
            setRetryScroll(undefined);
            const restoreResume = resumePending && binding.page_path === pick.page && liveLocation.query === pick.query;
            resumePending = false;
            void trackLibraryScroll(request, channel, {
              workspace: pick.workspace, document_id: binding.document_id, version_id: binding.version_id,
              session_id: opened.session_id, page: binding.page_path,
            }, () => liveLocation, signal, (state, retry, meta) => {
              if (!signal.aborted) {
                setScrollState(state);
                setScrollError(state === "saved" ? undefined : meta);
                setRetryScroll(() => retry);
              }
            }, restoreResume);
            if (liveLocation.region) channel.focus(liveLocation.region);
          },
          display: (type, payload) => {
            if (type === "viewer.error") setMessage("뷰어에서 문제가 발생했습니다.", {source: "iframe", reason: "iframe_viewer_error"});
            if (type === "region.selected" || type === "state.changed") setRegion(consoleFragment(payload.region_id) ? payload.region_id : "");
            if (type === "region.focused" && !payload.focused) setMessage("선택한 영역으로 이동할 수 없습니다.", {source: "iframe", reason: "iframe_region_focus_failed"});
          },
        });
        const receive = (event: MessageEvent) => {channel.accept(event);};
        window.addEventListener("message", receive);
        const captured: Active = {key: capturedKey, frame, channel, abort, savePosition, renewDelay: 0, removeListener: () => {
          clearTimeout(handshakeTimer);
          window.removeEventListener("message", receive);
        }};
        active.current = captured;
        if (html) handshakeTimer = setTimeout(() => expired(captured, "iframe_handshake_timeout"), 10000);
        submitHandoff(frame, opened, pick);
        if (resume) {
          selection.current = pick;
          history.replaceState(history.state, "", libraryViewURL(pick));
        }
        schedule(captured, Date.parse(opened.lease_expires_at));
        if (active.current === captured) void watch(captured);
      } catch (error) {
        if (active.current) await retire(active.current);
        else if (capturedKey) await closeKey(capturedKey);
        if (run === generation.current) {
          const meta = error instanceof LibraryReadError ? error.metadata :
            error instanceof Error && error.message === "missing frame window" ? {source: "iframe" as const, reason: "iframe_window_unavailable"} : undefined;
          setMessage(openUncertain.current ?
            "뷰어 연결 상태를 확인할 수 없습니다. 로그아웃한 뒤 다시 열어 주세요." : "Library 문서를 열 수 없습니다.", meta);
        }
      }
    })().finally(() => {opening.current = undefined; setBusy(false);});
  }

  useEffect(() => {
    const leave = () => {lifetime.current?.abort(); void stop();};
    const restore = () => {if (active.current && !document.hidden) void renew(active.current);};
    const restoreDocument = (event: PageTransitionEvent) => {if (event.persisted) location.reload();};
    window.addEventListener("pagehide", leave);
    window.addEventListener("pageshow", restoreDocument);
    window.addEventListener("gul-library-close", leave);
    window.addEventListener("online", restore);
    document.addEventListener("visibilitychange", restore);
    return () => {
      window.removeEventListener("pagehide", leave);
      window.removeEventListener("pageshow", restoreDocument);
      window.removeEventListener("gul-library-close", leave);
      window.removeEventListener("online", restore);
      document.removeEventListener("visibilitychange", restore);
      leave();
    };
  }, [request]);

  function navigate(event: MouseEvent<HTMLAnchorElement>) {
    if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    const url = event.currentTarget.href;
    leaveFor(() => location.assign(url));
  }

  function leaveFor(visit: () => void) {
    if (navigating.current) return;
    navigating.current = true;
    void stop().then(closed => {
      if (closed) {
        visit();
      } else {
        navigating.current = false;
        setMessage(openUncertain.current ? "뷰어 연결 상태를 확인할 수 없습니다. 로그아웃한 뒤 다시 열어 주세요."
          : "뷰어 연결을 닫지 못했습니다. 다시 시도해 주세요.", openUncertain.current ? undefined : lastCloseError.current);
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
    {!selection.current && <p>문서와 버전이 지정된 Library 링크를 열어 주세요.</p>}
    {needsScope && <ul aria-label="작업공간 선택">{scopes.map(workspace =>
      <li key={workspace}><a href={libraryViewURL({...selection.current!, workspace})} onClick={navigate}>{workspace}</a></li>)}</ul>}
    {bootstrap?.state === "ready" && (contentKey()
      ? <button type="button" onClick={open} disabled={busy || saving || openUncertain.current || active.current !== undefined}>문서 열기</button>
      : <button type="button" onClick={() => location.reload()}>뷰어 새로 고침</button>)}
    {bootstrap?.state === "ready" && !active.current &&
      <button type="button" onClick={() => void resume()} disabled={busy || openUncertain.current}>이어서 읽기</button>}
    {bootstrap?.state === "renderer_tailnet_first_required" &&
      <p role="status">{libraryCopy.remoteFirst}</p>}
    {bootstrap?.state === "renderer_remote_unmapped" &&
      <p role="status">{bootstrap.other_host
        ? libraryCopy.rendererOtherHost : libraryCopy.remoteUnmapped}</p>}
    {bootstrap && bootstrap.files.length > 0 && <ul aria-label="파일">{bootstrap.files.map(file => <li key={file.path}>
      {bootstrap.state === "files" && selection.current
        ? <a href={libraryViewURL(selectViewerLocation(selection.current, {page: file.path, query: "", fragment: ""}))} onClick={navigate}>{file.path}</a>
        : <span>{file.path}</span>}
      {tailnet && <button type="button" disabled={saving || busy || openUncertain.current} onClick={() => {setBlobFile(undefined); void download(file, false);}}>{libraryCopy.download}</button>}
    </li>)}</ul>}
    {bootstrap?.next_cursor && <button type="button" disabled={saving} onClick={() => void moreFiles()}>파일 더 보기</button>}
    {blobFile && <button type="button" disabled={saving} onClick={() => {setBlobFile(undefined); void download(blobFile, true);}}>메모리로 파일 준비</button>}
    {blob && <><a href={blob.url} download={blob.name} onClick={() => setTimeout(() => setBlob(undefined), 0)}>파일 저장</a>
      <button type="button" onClick={() => setBlob(undefined)}>취소</button></>}
    {ready && region && <button type="button" onClick={() => {
      active.current?.frame.focus();
      active.current?.channel.focus(region);
    }}>선택 영역으로 이동</button>}
    {ready && <p role="status" data-library-ready>뷰어 연결됨</p>}
    {positionState && (positionError
      ? <ErrorCard message={copy[positionState]} error={positionError} />
      : <p role="status">{copy[positionState]}</p>)}
    {scrollState && (scrollError
      ? <ErrorCard message={copy[scrollState]} error={scrollError} />
      : <p role="status">{copy[scrollState]}</p>)}
    {ready && retryScroll && <button type="button" onClick={() => {setRetryScroll(undefined); retryScroll();}}>스크롤 위치 저장</button>}
    {ready && (positionState === "conflict" || positionState === "uncertain") && active.current?.savePosition &&
      <button type="button" onClick={() => {
        const pick = selection.current;
        if (pick) void active.current?.savePosition?.(pick,true);
      }}>{copy.savePosition}</button>}
    {errorCard && <ErrorCard message={errorCard.message} error={errorCard.meta} />}
    <div ref={container} />
  </main>;
}
