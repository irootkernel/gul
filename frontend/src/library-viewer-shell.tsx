import {createHaeryongClient, createPositionSaver, readLibraryBootstrap, resumeLibrarySelection, trackLibraryScroll, LibraryReadError, type ReaderBootstrap} from "./library/client";
import {ErrorCard, extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {libraryCopy, libraryConsoleCopy as copy} from "./i18n/ko";
import {useEffect, useRef, useState, type MouseEvent} from "react";
import {LibraryAttachmentError, libraryNativeAction, navigateLibrarySave, prepareLibraryBlob, type LibraryRequest} from "./platform/library-transport";
import {containsCapabilityToken, libraryContexts, LibraryViewerChannel, librarySandbox, openRejectedWithoutSession, originalOpenConfirmedFailed, resolveRenderLeaseRecovery, selectViewerLocation, waitForLibraryClose} from "./library-viewer";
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
type Opened = {
  version_id: string;
  session_id: string;
  page: string;
  delivery: string;
  content_base_url: string;
  entry_url: string;
  session_proof: string;
  lease_expires_at: string;
};

const contentKey = () => document.querySelector<HTMLMetaElement>('meta[name="gul-library-origins"]')?.content;
const returnOrigin = () => document.querySelector<HTMLMetaElement>('meta[name="gul-library-return"]')?.content || location.origin;

function validOpenedRenderSession(opened: Opened, expectedVersion: string) {
  return opened.delivery === "single_port_opaque_sandbox" &&
    libraryId(opened.session_id) &&
    opened.version_id === expectedVersion &&
    consolePage(opened.page) &&
    /^\/r\/[A-Za-z0-9_-]{32,128}\/$/.test(opened.content_base_url) &&
    opened.entry_url.startsWith(opened.content_base_url) &&
    /^[0-9a-f]{64}$/.test(opened.session_proof);
}

function buildEntryURL(opened: Opened, selection: LibrarySelection) {
  const base = opened.entry_url.endsWith("/")
    ? opened.content_base_url + selection.page.split("/").map(encodeURIComponent).join("/")
    : opened.entry_url;
  const query = selection.query ? (base.includes("?") ? "&" : "?") + selection.query : "";
  const fragment = selection.fragment ? "#" + selection.fragment : "";
  return base + query + fragment;
}

export function LibraryViewerShell({request, signOut}: {request: LibraryRequest; signOut?: () => Promise<void>}) {
  const selection = useRef(librarySelection(window.location.search, window.location.hash));
  const container = useRef<HTMLDivElement>(null);
  const active = useRef<Active>(undefined);
  const opening = useRef<Promise<void>>(undefined);
  const openUncertain = useRef(false);
  const uncertainUntilMs = useRef<number>(undefined);
  const pendingOpenKey = useRef<string>(undefined);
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
          if (response.status !== 204 && response.status !== 404 && response.status !== 410) {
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

  function leaseStillUncertain() {
    if (!openUncertain.current) return false;
    if (uncertainUntilMs.current !== undefined && Date.now() >= uncertainUntilMs.current) {
      openUncertain.current = false;
      uncertainUntilMs.current = undefined;
      return false;
    }
    return true;
  }

  async function stop() {
    generation.current++;
    const completion = active.current ? retire(active.current) : closePending();
    if (pendingClose.current) {
      resolveRenderLeaseRecovery({kind: "close_in_flight", sessionId: pendingClose.current.session_id});
    }
    return waitForLibraryClose(completion, opening.current, () => leaseStillUncertain() || pendingClose.current !== undefined);
  }

  function expired(captured: Active, reason?: string, meta?: ObservedErrorMetadata) {
    if (active.current !== captured) return;
    resolveRenderLeaseRecovery({kind: "lease_expired", sessionId: captured.key.session_id});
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
    if (!initial || !key || saving || active.current || opening.current || leaseStillUncertain() || navigating.current || !container.current) return;
    if (pendingClose.current && !await closePending()) {
      setMessage("뷰어 연결을 닫지 못했습니다. 다시 시도해 주세요.", lastCloseError.current);
      return;
    }
    if (active.current || opening.current || leaseStillUncertain() || navigating.current || !container.current) return;
    const run = ++generation.current;
    setBusy(true);
    setMessage("");
    openUncertain.current = true;
    uncertainUntilMs.current = undefined;
    opening.current = (async () => {
      let capturedKey: SessionKey | undefined;
      let openKey = pendingOpenKey.current;
      let initialRecover = false;
      if (openKey) {
        initialRecover = true;
      } else {
        openKey = crypto.randomUUID();
        pendingOpenKey.current = openKey;
      }
      const openPayload = {
        workspace: initial.workspace,
        version_id: initial.version,
        document_id: initial.document,
        page: initial.page,
        content_origins_key: key,
        key: openKey,
      };
      const recoverFromOutcome = async () => {
        try {
          const replay = await request("Open", {...openPayload, recover: true}, {signal: AbortSignal.timeout(5000)});
          const body = await replay.json().catch(() => undefined);
          const sid = typeof body?.session_id === "string" && libraryId(body.session_id) ? body.session_id : undefined;
          const expMs = typeof body?.lease_expires_at === "string" ? Date.parse(body.lease_expires_at) || undefined : undefined;
          const reconciling = replay.status === 409 && !sid && body?.code === "OPERATION_RECONCILIATION_REQUIRED";
          const originalFailed = originalOpenConfirmedFailed(replay, body?.code);
          const retryRecoveryLater = !originalFailed &&
            (replay.status === 429 || replay.status === 401 || replay.status === 503 || replay.headers.get("X-Gul-Open-Dispatched") === "false");
          return {sid, expMs, reconciling, originalFailed, retryRecoveryLater, status: replay.status, body};
        } catch {
          return {sid: undefined, expMs: undefined, reconciling: false, originalFailed: false, retryRecoveryLater: false, status: undefined, body: undefined};
        }
      };
      try {
        if (initialRecover) {
          const recovered = await recoverFromOutcome();
          if (recovered.originalFailed) {
            pendingOpenKey.current = crypto.randomUUID();
            openPayload.key = pendingOpenKey.current;
          } else if (recovered.sid) {
            const closed = await closeKey({version_id: initial.version, session_id: recovered.sid, workspace: initial.workspace});
            if (!closed) {
              openUncertain.current = false;
              setMessage("이전 뷰어 연결을 닫지 못했습니다. 다시 시도해 주세요.", lastCloseError.current);
              return;
            }
            pendingOpenKey.current = crypto.randomUUID();
            openPayload.key = pendingOpenKey.current;
          } else if (recovered.reconciling || recovered.retryRecoveryLater) {
            resolveRenderLeaseRecovery({kind: "open_uncertain", reconciling: true});
            openUncertain.current = false;
            uncertainUntilMs.current = undefined;
            setMessage("이전 뷰어 열기 상태를 확인 중입니다. 잠시 후 다시 시도해 주세요.",
              recovered.status ? extractResponseErrorMetadata({status: recovered.status, headers: new Headers()} as Response, "/gul.v2.Library/Open", recovered.body) : undefined);
            return;
          }
        }
        const response = await request("Open", openPayload, {signal: AbortSignal.timeout(10000)});
        if (response.status !== 201) {
          const failure = await response.json().catch(() => undefined);
          const meta = extractResponseErrorMetadata(response, "/gul.v2.Library/Open", failure);
          if (!openRejectedWithoutSession(response, failure?.code)) {
            let recoveredSession = typeof failure?.session_id === "string" && libraryId(failure.session_id) ? failure.session_id : undefined;
            let leaseExpiresAtMs = typeof failure?.lease_expires_at === "string" ? Date.parse(failure.lease_expires_at) || undefined : undefined;
            let reconciling = response.status === 409 && failure?.code === "OPERATION_RECONCILIATION_REQUIRED";
            if (!recoveredSession && !reconciling) {
              const recovered = await recoverFromOutcome();
              if (recovered.originalFailed) {
                resolveRenderLeaseRecovery({kind: "pre_dispatch_rejected"});
                pendingOpenKey.current = undefined;
                openUncertain.current = false;
                uncertainUntilMs.current = undefined;
                throw new LibraryReadError("unavailable", recovered.body?.code ?? "", recovered.status ?? response.status, meta);
              }
              recoveredSession = recovered.sid;
              leaseExpiresAtMs ??= recovered.expMs;
              reconciling = recovered.reconciling || recovered.retryRecoveryLater;
            }
            const action = resolveRenderLeaseRecovery({
              kind: "open_uncertain",
              recoveredSessionId: recoveredSession,
              reconciling,
              leaseExpiresAtMs,
            });
            if (action.case === "recoverable_session") {
              capturedKey = {version_id: initial.version, session_id: action.sessionId, workspace: initial.workspace};
              openUncertain.current = false;
            } else if (action.case === "reconciling_retain_key") {
              openUncertain.current = false;
              uncertainUntilMs.current = undefined;
            } else if (action.case === "unrecoverable_session") {
              uncertainUntilMs.current = action.reconcileUntilMs;
            }
            throw new LibraryReadError("unavailable", failure?.code ?? "", response.status, meta);
          }
          resolveRenderLeaseRecovery({kind: "pre_dispatch_rejected"});
          pendingOpenKey.current = undefined;
          openUncertain.current = false;
          uncertainUntilMs.current = undefined;
          if (run !== generation.current) return;
          if (response.status === 401) {
            if (location.protocol === "http:") libraryNativeAction("refresh");
            return;
          }
          if (failure?.code === "stale_content_origins") {
            window.location.reload();
          } else {
            setMessage(response.status === 429 ? libraryCopy.busy : "Library 문서를 열 수 없습니다.", meta);
          }
          return;
        }
        const opened: Opened = await response.json();
        if (!libraryId(opened.session_id) || opened.version_id !== initial.version) {
          const action = resolveRenderLeaseRecovery({kind: "open_uncertain"});
          if (action.case === "unrecoverable_session") uncertainUntilMs.current = action.reconcileUntilMs;
          throw new Error("invalid render session");
        }
        capturedKey = {version_id: opened.version_id, session_id: opened.session_id, workspace: initial.workspace};
        pendingOpenKey.current = undefined;
        openUncertain.current = false;
        uncertainUntilMs.current = undefined;
        if (generation.current !== run || !container.current || !validOpenedRenderSession(opened, initial.version)) {
          resolveRenderLeaseRecovery({kind: "open_uncertain", recoveredSessionId: opened.session_id});
          await closeKey(capturedKey);
          return;
        }
        const {resume, ...pick} = {...initial, page: opened.page};
        let resumePending = resume === true;

        const frame = document.createElement("iframe");
        frame.name = "gul-library-" + crypto.randomUUID();
        frame.title = "Library 문서";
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
        const sessionToken = opened.content_base_url.replace(/^\/rd?\//, "").replace(/\/$/, "");
        const channel = new LibraryViewerChannel({
          frame: frameWindow,
          parentOrigin: location.origin,
          sessionId: opened.session_id,
          sessionProof: opened.session_proof,
          sessionToken,
          generation: run,
          document: pick.document,
          version: pick.version,
          firstPage: pick.page,
          logicalRoute: location.origin + libraryLogicalRoute(pick),
          contexts: location.protocol === "http:" ? (binding, signal) => libraryContexts(request, {session_id: opened.session_id, workspace: pick.workspace}, binding, signal) : undefined,
          openTab: loc => {
            const url = libraryViewURL(selectViewerLocation(liveLocation, loc));
            if (containsCapabilityToken(url, sessionToken)) return;
            window.open(url, "_blank", "noopener,noreferrer");
          },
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
            if (!containsCapabilityToken(href, sessionToken) && href !== location.pathname + location.search + location.hash) {
              history.replaceState(null, "", href);
            }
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
        frame.src = buildEntryURL(opened, pick);
        if (resume) {
          selection.current = pick;
          history.replaceState(history.state, "", libraryViewURL(pick));
        }
        schedule(captured, Date.parse(opened.lease_expires_at));
        if (active.current === captured) void watch(captured);
      } catch (error) {
        if (active.current) await retire(active.current);
        else if (capturedKey) {
          const closed = await closeKey(capturedKey);
          if (closed) pendingOpenKey.current = undefined;
        } else if (uncertainUntilMs.current === undefined && openUncertain.current) {
          const recovered = await recoverFromOutcome();
          if (recovered.originalFailed) {
            resolveRenderLeaseRecovery({kind: "pre_dispatch_rejected"});
            pendingOpenKey.current = undefined;
            openUncertain.current = false;
          } else {
            const action = resolveRenderLeaseRecovery({
              kind: "open_uncertain",
              recoveredSessionId: recovered.sid,
              reconciling: recovered.reconciling || recovered.retryRecoveryLater,
              leaseExpiresAtMs: recovered.expMs,
            });
            if (action.case === "recoverable_session") {
              openUncertain.current = false;
              const closed = await closeKey({version_id: initial.version, session_id: action.sessionId, workspace: initial.workspace});
              if (closed) pendingOpenKey.current = undefined;
            } else if (action.case === "reconciling_retain_key") {
              openUncertain.current = false;
            } else if (action.case === "unrecoverable_session") {
              uncertainUntilMs.current = action.reconcileUntilMs;
            }
          }
        }
        if (run === generation.current) {
          const meta = error instanceof LibraryReadError ? error.metadata :
            error instanceof Error && error.message === "missing frame window" ? {source: "iframe" as const, reason: "iframe_window_unavailable"} : undefined;
          setMessage(leaseStillUncertain() ?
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
      ? <button type="button" onClick={open} disabled={busy || saving || leaseStillUncertain() || active.current !== undefined}>문서 열기</button>
      : <button type="button" onClick={() => location.reload()}>뷰어 새로 고침</button>)}
    {bootstrap?.state === "ready" && !active.current &&
      <button type="button" onClick={() => void resume()} disabled={busy || leaseStillUncertain()}>이어서 읽기</button>}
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
