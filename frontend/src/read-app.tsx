import {SettingsPanel, normalizeTheme, sessionQueriesEnabled, settingsKey, useSettings, workspacesKey} from "./settings";
import {Fragment, useEffect, useLayoutEffect, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent} from "react";
import {QueryClient, QueryClientProvider, useInfiniteQuery, useQuery, useQueryClient, type InfiniteData, type QueryStatus} from "@tanstack/react-query";
import {ConnectError} from "@connectrpc/connect";
import {DomainErrorSchema, ErrorCode, SettingsHealthCode, type SettingsSnapshot} from "../../api/generated/ts/gul/v2/gul_pb";
import {ConversationKind, DeltaKind, Health, SessionMode, SessionState, AttemptStatus, SubmitRecoveryAction, type ConversationItem, type DraftAttachment, type GetSessionResponse, type ListConversationResponse, type SafeActivity, type SessionSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {conversationCopy, formatApprovalPolicy, formatDriverName, formatObservedAccess, formatOfflineFreshness, formatRelativeTime, hasVerifiedAutonomousAccess, healthCopy, ko, modeCopy, stateCopy} from "./i18n/ko";
import {useImeSubmitGuard} from "./ime-submit";
import {validateConversation, validateSummary, verifiedOriginal, type ReadClients} from "./read-clients";
import {formatRoute, librarySelection, librarySelectionHash, libraryViewPath, preservedHistoryState, readRoute, type ReadRoute, type SessionRouteTab} from "./read-router";
import {CockpitAreaView} from "./cockpit-area";
import {AppShell} from "./components/app-shell";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {Timestamp} from "./components/timestamp";
import {toolsKey, useToolHealth} from "./tool-health";
import type {LibraryRequest} from "./platform/library-transport";
import {ReadMarkdown} from "./read-markdown";
import {refreshConversation, type RefreshConversationOptions} from "./read-cache";
import {StreamController} from "./read-stream";
import {attentionBadge} from "./platform/pwa";
import {NewSessionView, SubmitRecovery, writeErrorMessage} from "./read-write";
import {OperatorPanel, useOperatorStateQuery} from "./read-operator";
import {SessionManagement} from "./session-management";
import {ChronoStepCard, TurnActivity} from "./turn-activity";
export {ChronoStepCard} from "./turn-activity";
import {ChangesPane, isGitListingAuthoritative, workspaceChangedFilesKey} from "./changes-pane";
import {AttachmentControls} from "./attachments";
import {ResultReader} from "./result-reader";
import {FilePane, rootFileLocation, type FileLocation} from "./file-pane";
import {ApprovalQueue, DriverHealthStrip} from "./approval-queue";
import {SessionTreeView, type ContextFilters} from "./session-tree";
import {ContextRefList} from "./context-refs";
import {CorrelationLinks} from "./components/correlation-links";
import {RolesView} from "./roles-view";
import {WorkspacesCockpitView} from "./workspaces-view";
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

export function shouldSubmitComposerKey(
  event: {key: string; metaKey: boolean; ctrlKey: boolean; shiftKey: boolean; altKey: boolean},
  options: {enterToSend: boolean; coarsePointer: boolean; imeBlocks: boolean},
): boolean {
  if (options.imeBlocks || event.key !== "Enter") return false;
  if (event.metaKey || event.ctrlKey) return true;
  if (options.coarsePointer) return false;
  return options.enterToSend && !event.shiftKey && !event.altKey;
}

export function isWorkspaceWriterActive(
  session: Pick<SessionSummary, "mode" | "state" | "effectiveAccess"> | undefined,
  operatorState: {writerState?: string} | undefined,
): boolean {
  if (operatorState?.writerState === "WRITER_AUTHORITY_STATE_ACTIVE") return true;
  if (operatorState?.writerState === "WRITER_AUTHORITY_STATE_NONE") return false;
  if (!session) return false;
  if (session.mode === SessionMode.READ_ONLY) return false;
  if (session.effectiveAccess === "read_only" || session.effectiveAccess === "read" || session.effectiveAccess === "read_only_unverified") return false;
  return session.state === SessionState.ACTIVE;
}

export function composerTextareaRows(text: string): number {
  if (!text) return 2;
  let rows = 0;
  for (const line of text.split("\n")) {
    rows += Math.max(1, Math.ceil(line.length / 48));
    if (rows >= 6) return 6;
  }
  return Math.max(2, Math.min(6, rows));
}

export function resolveDetachedState(
  current: {detached: boolean; entry: string},
  route: {entry: string; tab?: SessionRouteTab | undefined},
): {detached: boolean; entry: string} {
  if (route.entry) return {detached: true, entry: route.entry};
  if (route.tab === undefined) return {detached: false, entry: ""};
  return current;
}

function isCoarsePointerDevice(): boolean {
  return typeof window !== "undefined" && Boolean(window.matchMedia?.("(pointer: coarse)").matches);
}

function locationFromFilePath(filePath?: string): FileLocation {
  if (!filePath) return rootFileLocation;
  const slash = filePath.lastIndexOf("/");
  return {directory: slash >= 0 ? filePath.slice(0, slash) : "", selected: filePath, view: "preview"};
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

export function openLibraryViewerEntry(url: URL, openNativeLibrary?: (path: string) => boolean) {
  const path = url.pathname + url.search + librarySelectionHash(librarySelection(url.search,url.hash));
  if (!openNativeLibrary?.(path)) window.location.assign(path);
}

export function ReadApp({clients, onSignOut, openNativeLibrary, libraryRequest}: {clients: ReadClients; onSignOut?: () => Promise<void>; openNativeLibrary?: (path: string) => boolean; libraryRequest?: LibraryRequest}) {
  const [queries] = useState(() => new QueryClient({defaultOptions: {queries: {retry: 0, staleTime: 30000, refetchOnWindowFocus: false}, mutations: {retry: 0}}}));
  useEffect(() => () => queries.clear(), [queries]);
  return <QueryClientProvider client={queries}><ReadShell clients={clients} {...(libraryRequest ? {libraryRequest} : {})} {...(openNativeLibrary ? {openNativeLibrary} : {})} {...(onSignOut ? {onSignOut} : {})} /></QueryClientProvider>;
}

export function sessionReadsAllowed(settings?: {status: QueryStatus; data: SettingsSnapshot | undefined}): boolean {
  return settings?.status === "success" && sessionQueriesEnabled(settings.data);
}

export function shouldShowSessionLinks(dolgoraeEnabled: boolean): boolean {
  return dolgoraeEnabled;
}

export function resolveActiveShellWorkspaceId(
  route: ReadRoute,
  selectedWorkspaceId: string,
  workspaces: readonly {workspaceId: string; hidden?: boolean | undefined}[],
  workspacesLoaded: boolean,
): string {
  const visible = workspaces.filter(w => !w.hidden);
  const isVisible = (id: string | undefined): id is string =>
    Boolean(id) && (!workspacesLoaded || visible.some(w => w.workspaceId === id));
  if ("workspaceId" in route && isVisible(route.workspaceId)) return route.workspaceId;
  if (isVisible(selectedWorkspaceId)) return selectedWorkspaceId;
  return visible[0]?.workspaceId ?? "";
}

function ReadShell({clients, onSignOut, openNativeLibrary, libraryRequest}: Parameters<typeof ReadApp>[0]) {
  const query = useQueryClient();
  const [route, setRoute] = useState<ReadRoute>(() => readRoute(window.location));
  const [locationKey, setLocationKey] = useState(() => window.location.pathname + window.location.search + window.location.hash);
  const [connected, setConnected] = useState(false);
  const [lastConnectedAt, setLastConnectedAt] = useState<Date | undefined>();
  const [browserOnline, setBrowserOnline] = useState(() => navigator.onLine);
  const [now, setNow] = useState(() => Date.now());
  const [setupDismissed, setSetupDismissed] = useState(false);
  const [libraryUnavailable, setLibraryUnavailable] = useState(false);
  const [selectedWorkspaceId, setSelectedWorkspaceId] = useState("");
  const [workspaceLocked, setWorkspaceLocked] = useState(false);
  const settings = useSettings(clients);
  const tools = useToolHealth(clients);
  const workspacesQuery = useQuery({
    queryKey: workspacesKey,
    queryFn: ({signal}) => clients.workspaces.list({}, {signal}),
    enabled: Boolean(clients.workspaces?.list),
    retry: 0,
  });
  const dolgoraeEnabled = sessionReadsAllowed(settings);
  const providerDisabled = settings.isSuccess && settings.data.health?.code === SettingsHealthCode.DISABLED;
  const enterToSend = settings.data?.defaults?.enterToSend ?? false;
  const theme = normalizeTheme(settings.data?.defaults?.theme);
  const controller = useRef<StreamController | undefined>(undefined);
  const healthRefresh = useRef<Promise<SettingsSnapshot | undefined> | undefined>(undefined);
  const pendingResyncRef = useRef(false);
  const updates = useRef(new Map<string, RefreshConversationOptions | true>());
  const [updateErrors, setUpdateErrors] = useState<ReadonlySet<string>>(new Set());

  useEffect(() => {
    const unavailable = () => setLibraryUnavailable(true);
    window.addEventListener("gul-library-unavailable", unavailable);
    return () => window.removeEventListener("gul-library-unavailable", unavailable);
  }, []);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    return () => {delete document.documentElement.dataset.theme;};
  }, [theme]);

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 30000);
    return () => clearInterval(timer);
  }, []);

  function canRefreshSessions() {
    return !healthRefresh.current && sessionReadsAllowed(query.getQueryState<SettingsSnapshot>(settingsKey));
  }

  function flushResync() {
    if (!pendingResyncRef.current || !canRefreshSessions()) return false;
    pendingResyncRef.current = false;
    void query.invalidateQueries({queryKey: ["sessions"]});
    void query.invalidateQueries({queryKey: ["session"]});
    void query.invalidateQueries({queryKey: ["operator-list"]});
    void query.invalidateQueries({queryKey: ["operator-state"]});
    const open = readRoute(window.location);
    if (open.kind === "session") void refresh(open.id);
    return true;
  }

  function invalidateWorkspaceWriters() {
    void query.invalidateQueries({queryKey: ["sessions", "workspace-writers"], exact: true}, {cancelRefetch: false});
  }

  async function refresh(id: string, opts?: RefreshConversationOptions) {
    if (!canRefreshSessions()) return;
    const existing = updates.current.get(id);
    const mergeOpts = (prev: RefreshConversationOptions | true | undefined, next: RefreshConversationOptions | undefined): RefreshConversationOptions => {
      const a = typeof prev === "object" && prev ? prev : {};
      const b = next ?? {};
      return {
        ...(a.historyStatus || b.historyStatus ? {historyStatus: b.historyStatus ?? a.historyStatus} : {}),
        ...(a.reconcileReady || b.reconcileReady ? {reconcileReady: true} : {}),
      };
    };
    if (existing !== undefined) {
      updates.current.set(id, mergeOpts(existing, opts));
      return;
    }
    updates.current.set(id, mergeOpts(undefined, opts));
    try {
      while (updates.current.has(id) && canRefreshSessions()) {
        const nextOpts = updates.current.get(id);
        updates.current.delete(id);
        const resolvedOpts = typeof nextOpts === "object" && nextOpts ? nextOpts : {};
        const cachedSession = query.getQueryData<GetSessionResponse>(["session", id]);
        const historyStatus = resolvedOpts.historyStatus ?? cachedSession?.session?.historyStatus;
        await refreshConversation(query, clients, id, {...resolvedOpts, ...(historyStatus ? {historyStatus} : {}), filterKind: ConversationKind.UNSPECIFIED});
        if (canRefreshSessions() && query.getQueryData(["conversation", id, "prompts"])) {
          await refreshConversation(query, clients, id, {...resolvedOpts, ...(historyStatus ? {historyStatus} : {}), filterKind: ConversationKind.USER});
        }
      }
      setUpdateErrors(errors => {const next = new Set(errors); next.delete(id); return next;});
    } catch {
      setUpdateErrors(errors => new Set(errors).add(id));
    } finally {
      updates.current.delete(id);
    }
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
    const update = () => {
      setRoute(readRoute(window.location));
      setLocationKey(window.location.pathname + window.location.search + window.location.hash);
    };
    window.addEventListener("popstate", update);
    return () => window.removeEventListener("popstate", update);
  }, []);
  useEffect(() => {
    let closed = false;
    let healthCheck = 0;
    const refreshProvider = () => {
      const check = ++healthCheck;
      const pending = (async () => {
        await Promise.all([
          query.cancelQueries({queryKey: settingsKey}),
          query.cancelQueries({queryKey: toolsKey, exact: true}),
        ]);
        if (closed || check !== healthCheck) return;
        void query.fetchQuery({queryKey: toolsKey, queryFn: ({signal}) => clients.settings.listTools({}, {signal}), staleTime: 0}).catch(() => {});
        return query.fetchQuery({queryKey: settingsKey, queryFn: ({signal}) => clients.settings.get({}, {signal}), staleTime: 0});
      })();
      healthRefresh.current = pending;
      void pending.finally(() => {if (healthRefresh.current === pending) healthRefresh.current = undefined;}).catch(() => {});
      return pending;
    };
    const updateSessions = async (changes: ReadonlyMap<string, ReadonlySet<DeltaKind>>, resync: boolean, globalHealth: boolean) => {
      if (resync) pendingResyncRef.current = true;
      const pending = resync || globalHealth ? refreshProvider() : healthRefresh.current;
      const check = healthCheck;
      if (pending) await pending.catch(() => {});
      if (closed || check !== healthCheck) return;
      if (!canRefreshSessions()) {
        const state = query.getQueryState<SettingsSnapshot>(settingsKey);
        if (state?.status === "success" && state.data?.health?.code === SettingsHealthCode.DISABLED) pendingResyncRef.current = false;
        return;
      }
      const refreshed = flushResync();
      if (globalHealth && !refreshed) invalidateWorkspaceWriters();
      if (!refreshed && Array.from(changes.keys()).some(Boolean)) void query.invalidateQueries({queryKey: ["sessions"]});
      for (const [id, kinds] of changes) {
        if (!id) continue;
        if ([DeltaKind.SUMMARY, DeltaKind.STATE, DeltaKind.INTERACTION, DeltaKind.ATTEMPT, DeltaKind.HEALTH, DeltaKind.ACTIVITY, DeltaKind.CONVERSATION].some(kind => kinds.has(kind))) void query.invalidateQueries({queryKey: ["session", id]});
        if (kinds.has(DeltaKind.INTERACTION) || kinds.has(DeltaKind.STATE)) {
          void query.invalidateQueries({queryKey: ["operator-list", id]});
          void query.invalidateQueries({queryKey: ["operator-state", id]});
        }
        if (!resync && !refreshed && kinds.has(DeltaKind.CONVERSATION)) void refresh(id);
      }
    };
    const stream = new StreamController(clients, (changes, resync, reconnect) => {
      setLastConnectedAt(new Date());
      const globalHealth = changes.get("")?.has(DeltaKind.HEALTH) ?? false;
      void updateSessions(new Map(changes), resync || reconnect, globalHealth);
    }, nextConnected => {
      setConnected(nextConnected);
      if (nextConnected) setLastConnectedAt(new Date());
    });
    controller.current = stream; stream.start();
    const visibility = () => {if (document.visibilityState === "visible") stream.visible();};
    const network = () => {setBrowserOnline(navigator.onLine);setConnected(false);stream.visible();};
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("online", network);window.addEventListener("offline", network);
    return () => {closed = true; stream.stop(); controller.current = undefined; document.removeEventListener("visibilitychange", visibility);window.removeEventListener("online", network);window.removeEventListener("offline", network);};
  }, [clients, query]);
  useEffect(() => {flushResync();}, [dolgoraeEnabled, settings.dataUpdatedAt]);
  useEffect(() => {if (dolgoraeEnabled) invalidateWorkspaceWriters();}, [dolgoraeEnabled, query]);
  useEffect(() => {
    if (!dolgoraeEnabled) return;
    const focus = () => {const stream = controller.current; if (stream && canRefreshSessions()) void clients.events.focus({streamId: stream.id, sessionIds: sessionId ? [sessionId] : [], visible: document.visibilityState === "visible"}).catch(() => {});};
    focus(); const timer = setInterval(focus, 30000); document.addEventListener("visibilitychange", focus);window.addEventListener("online", focus);
    return () => {clearInterval(timer); document.removeEventListener("visibilitychange", focus);window.removeEventListener("online", focus);};
  }, [clients, sessionId, dolgoraeEnabled]);

  function updateRoute(next: ReadRoute, mode: "push" | "replace" = "push", clearEntry = false) {
    const formatted = formatRoute(next);
    const targetUrl = new URL(formatted, window.location.origin);
    const currentParams = new URLSearchParams(window.location.search);
    const strippedKeys = new Set([
      "entry", "workspace", "role", "tab",
      "worktree", "session", "run", "job", "lock",
      "subview", "handoff", "memo", "channel", "view", "commit", "context_ref",
      "document_id", "version_id", "page", "page_query", "page_fragment",
      "status", "project_id", "lifecycle", "review", "revisit", "document_purpose",
      "from_version", "to_version",
    ]);
    for (const [key, value] of currentParams.entries()) {
      if (strippedKeys.has(key)) continue;
      if (!targetUrl.searchParams.has(key)) targetUrl.searchParams.set(key, value);
    }
    if (clearEntry) targetUrl.searchParams.delete("entry");
    const nextHref = targetUrl.pathname + targetUrl.search;
    const currentHref = window.location.pathname + window.location.search;
    if (nextHref !== currentHref) {
      if (mode === "replace") window.history.replaceState(window.history.state, "", nextHref);
      else window.history.pushState(preservedHistoryState(), "", nextHref);
    }
    setRoute(next);
    setLocationKey(window.location.pathname + window.location.search + window.location.hash);
  }

  function navigate(event: MouseEvent<HTMLAnchorElement>) {
    if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const url = new URL(event.currentTarget.href); if (url.origin !== window.location.origin) return;
    event.preventDefault();
    if (url.pathname === libraryViewPath) {
      setLibraryUnavailable(false);
      openLibraryViewerEntry(url,openNativeLibrary);
      return;
    }
    setSetupDismissed(true); window.history.pushState(preservedHistoryState(), "", url.pathname + url.search + url.hash); setRoute(readRoute(window.location)); setLocationKey(window.location.pathname + window.location.search + window.location.hash); window.scrollTo?.(0, 0);
  }
  useEffect(() => {
    if (!workspacesQuery.isSuccess || !selectedWorkspaceId) return;
    const visible = workspacesQuery.data?.workspaces.filter(w => !w.hidden) ?? [];
    if (!visible.some(w => w.workspaceId === selectedWorkspaceId)) {
      setSelectedWorkspaceId(visible[0]?.workspaceId ?? "");
    }
  }, [workspacesQuery.isSuccess, workspacesQuery.data, selectedWorkspaceId]);

  function handleShellWorkspaceChange(workspaceId: string) {
    if (effectiveWorkspaceDisabled) return;
    setSelectedWorkspaceId(workspaceId);
    setSetupDismissed(true);
    if (route.kind === "cockpit") {
      // Amendment 4: explicitly clear deep-link target on workspace switch.
      updateRoute({kind: "cockpit", area: route.area, workspaceId}, "push");
    } else if (route.kind === "workspaces" || route.kind === "workspace-files") {
      updateRoute({kind: "workspaces", workspaceId, tab: route.kind === "workspace-files" ? "files" : (route.tab ?? "changes")}, "push");
    } else if (route.kind === "roles") {
      updateRoute({kind: "roles", workspaceId}, "push");
    } else if (route.kind === "new") {
      updateRoute({kind: "new", workspaceId, ...(route.roleName ? {roleName: route.roleName} : {})}, "push");
    }
  }

  function handleShellSelectRoute(next: ReadRoute) {
    setSetupDismissed(true);
    updateRoute(next, "push", true);
    window.scrollTo?.(0, 0);
  }

  const effectiveWorkspaceDisabled = (route.kind === "roles" || route.kind === "new") && workspaceLocked;
  const sessionRoute = route.kind === "inbox" || route.kind === "sessions" || route.kind === "session" || route.kind === "new" || route.kind === "roles";
  const showSessionLinks = shouldShowSessionLinks(dolgoraeEnabled);
  const offlineAge = !browserOnline ? formatOfflineFreshness(lastConnectedAt, now) : "";
  const shellWorkspaces = workspacesQuery.data?.workspaces ?? [];
  const activeShellWorkspaceId = resolveActiveShellWorkspaceId(
    route,
    selectedWorkspaceId,
    shellWorkspaces,
    workspacesQuery.isSuccess,
  );

  return <AppShell
    route={route}
    showSessionLinks={showSessionLinks}
    browserOnline={browserOnline}
    connected={connected}
    offlineAge={offlineAge || undefined}
    dolgoraeDisabled={providerDisabled}
    workspaces={shellWorkspaces}
    selectedWorkspaceId={activeShellWorkspaceId}
    onWorkspaceChange={handleShellWorkspaceChange}
    workspaceDisabled={effectiveWorkspaceDisabled}
    tools={tools}
    navigate={navigate}
    onSelectRoute={handleShellSelectRoute}
  >
    {settings.data?.desktop && !settings.data.setupComplete && route.kind === "inbox" && !setupDismissed ? <SettingsPanel clients={clients} wizard {...(onSignOut ? {onSignOut} : {})} /> : sessionRoute && !dolgoraeEnabled ?
     <section className="read-list gul-area">
       <PageHeader kicker="Gul v0.2" title={route.kind === "inbox" ? ko.inbox : route.kind === "sessions" ? ko.navSessionTree : route.kind === "roles" ? ko.navRoles : route.kind === "new" ? ko.newSession : ko.sessions} />
       {providerDisabled ? <EmptyCard message={ko.dolgoraeDisabled} /> :
        settings.isError ? <InlineError message={ko.dolgoraeStatusFailed} retry={() => void settings.refetch()} /> : <p role="status">{ko.loading}</p>}
     </section> : route.kind === "session" ? <SessionView key={route.id} id={route.id} entry={route.entry} routeTab={route.tab} routeFilePath={route.filePath} routeResultId={route.resultId} browserOnline={browserOnline} lastConnectedAt={lastConnectedAt} now={now} clients={clients} navigate={navigate} onRouteChange={updateRoute} enterToSend={enterToSend} updateError={updateErrors.has(route.id)} refresh={opts => void refresh(route.id, opts)} /> :
     route.kind === "cockpit" ? <CockpitAreaView key={route.area} clients={clients} route={route} navigate={navigate}
       locationKey={locationKey}
       libraryUnavailable={libraryUnavailable} libraryRequest={libraryRequest} desktop={settings.data?.desktop === true}
       onWorkspaceChange={workspaceId => updateRoute({kind: "cockpit", area: route.area, workspaceId}, "push")} /> :
     route.kind === "roles" ? <RolesView clients={clients} navigate={navigate} initialWorkspaceId={route.workspaceId} initialRoleName={route.roleName} onLockChange={setWorkspaceLocked} onSelect={(workspaceId, roleName) => {if (workspaceId) setSelectedWorkspaceId(workspaceId); updateRoute({kind: "roles", ...(workspaceId ? {workspaceId} : {}), ...(roleName ? {roleName} : {})}, "replace");}} /> :
     route.kind === "workspaces" ? <WorkspacesCockpitView clients={clients} dolgoraeEnabled={dolgoraeEnabled} navigate={navigate} workspaceId={route.workspaceId} tab={route.tab ?? "changes"} filePath={route.filePath} onNavigateWorkspace={(workspaceId, tab, filePath) => updateRoute({kind: "workspaces", workspaceId, tab, ...(filePath ? {filePath} : {})}, "push")} /> :
     route.kind === "workspace-files" ? <WorkspacesCockpitView clients={clients} dolgoraeEnabled={dolgoraeEnabled} navigate={navigate} workspaceId={route.workspaceId} tab="files" filePath={route.filePath} onNavigateWorkspace={(workspaceId, tab, filePath) => updateRoute(tab === "files" ? {kind: "workspace-files", workspaceId, ...(filePath ? {filePath} : {})} : {kind: "workspaces", workspaceId, tab}, "push")} /> :
     route.kind === "new" ? <NewSessionView key="new-session" clients={clients} navigate={navigate} initialWorkspaceId={route.workspaceId} initialRoleName={route.roleName} onLockChange={setWorkspaceLocked} onWorkspaceChange={workspaceId => {if (effectiveWorkspaceDisabled) return; setSelectedWorkspaceId(workspaceId); updateRoute({kind: "new", ...(workspaceId ? {workspaceId} : {}), ...(route.roleName ? {roleName: route.roleName} : {})}, "replace");}} onCreated={id => {void query.invalidateQueries({queryKey: ["sessions"]}); window.history.pushState(preservedHistoryState(), "", `/s/${encodeURIComponent(id)}`); setRoute(readRoute(window.location));}} /> :
     route.kind === "settings" ? <SettingsPanel clients={clients} section={route.section} wizard={Boolean(settings.data?.desktop && !settings.data.setupComplete)} {...(onSignOut ? {onSignOut} : {})} /> :
     <SessionList key={route.kind} inbox={route.kind === "inbox"} now={now} clients={clients} navigate={navigate} />}
  </AppShell>;
}

function InlineError({message = ko.readError, retry}: {message?: string; retry: () => void}) {
  return <ErrorCard message={message}><button type="button" onClick={retry}>{ko.retry}</button></ErrorCard>;
}

export function SessionLink({s, now = Date.now(), navigate}: {s: SessionSummary; now?: number; navigate: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const verifiedAuto = hasVerifiedAutonomousAccess(s);
  const lastActivityDate = s.lastActivity ? new Date(Number(s.lastActivity.seconds) * 1000) : undefined;
  return <a className="read-session-row" href={`/s/${encodeURIComponent(s.sessionId)}`} onClick={navigate}>
    <div>
      <strong>{s.name}</strong>
      <div className="read-pill-group">
        {s.driver && <span className="read-pill read-pill-driver">{s.driver}</span>}
        {s.role && <span className="read-pill">@{s.role}</span>}
        {s.depth > 0 && <span className="read-pill">L{s.depth}</span>}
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
        {lastActivityDate && Number.isFinite(lastActivityDate.getTime()) && <small><Timestamp value={lastActivityDate} mode="relative" now={now} /></small>}
      </div>
    </div>
  </a>;
}

export function SessionCard(props: Parameters<typeof SessionLink>[0]) {
  return <><SessionLink {...props} /><ContextRefList refs={props.s.contextRefs} /></>;
}

export function sessionTreeQueryKey(filters: ContextFilters) {
  return ["sessions", "tree", filters.workspaceId ?? "", filters.contextRef ?? ""] as const;
}

export function resetSessionTreeQuery(query: QueryClient, filters: ContextFilters) {
  return query.resetQueries({queryKey: sessionTreeQueryKey(filters), exact: true});
}

function SessionList({inbox, now, clients, navigate}: {inbox: boolean; now: number; clients: ReadClients; navigate: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const query = useQueryClient();
  const [filters, setFilters] = useState<ContextFilters>({});
  const hasFilters = Boolean(filters.workspaceId || filters.contextRef);
  const readPage = async (pageParam: string, signal: AbortSignal, selection: ContextFilters) => {
    const page = await clients.sessions.listSessions({beforeSessionId: pageParam, limit: 100, ...selection}, {signal});
    if (page.sessions.length > 100) throw new Error("invalid session page"); page.sessions.forEach(validateSummary); return page;
  };
  const global = useInfiniteQuery({queryKey: ["sessions"], enabled: inbox || hasFilters, initialPageParam: "",
    queryFn: ({pageParam, signal}) => readPage(pageParam, signal, {}), getNextPageParam: page => page.nextBeforeSessionId || undefined});
  const tree = useInfiniteQuery({queryKey: sessionTreeQueryKey(filters), enabled: !inbox, initialPageParam: "",
    queryFn: ({pageParam, signal}) => readPage(pageParam, signal, filters), getNextPageParam: page => page.nextBeforeSessionId || undefined});
  const result = inbox ? global : tree;
  const badgeSource = inbox || hasFilters ? global : tree;
  const allLoaded = result.data?.pages.flatMap(page => page.sessions) ?? [];
  const unfilteredPage = badgeSource.data?.pages[0];
  const workspaces = unfilteredPage?.workspaces ?? result.data?.pages[0]?.workspaces ?? [];
  const workspaceNames = new Map(workspaces.map(w => [w.workspaceId, w.displayName]));
  useEffect(() => {
    if (!badgeSource.data || badgeSource.isFetching || badgeSource.isError) return;
    const needsAttention = badgeSource.data.pages.some(page => page.sessions.some(s => s.pendingApprovals > 0 || s.unread || s.state === SessionState.NEEDS_ATTENTION));
    void attentionBadge(needsAttention, !badgeSource.hasNextPage);
  }, [badgeSource.data, badgeSource.isFetching, badgeSource.isError, badgeSource.hasNextPage]);

  if (!inbox) {
    const details = tree.error instanceof ConnectError ? tree.error.findDetails(DomainErrorSchema) : [];
    const errorCode = details[0]?.code;
    const errorMessage = errorCode === ErrorCode.PROTOCOL_INCOMPATIBLE ? ko.protocolIncompatible
      : errorCode === ErrorCode.INVALID_REQUEST ? ko.contextFilterInvalid : ko.readError;
    return (
      <SessionTreeView
        allLoaded={allLoaded}
        workspaceNames={workspaceNames}
        hasNextPage={Boolean(result.hasNextPage)}
        isPending={result.isPending}
        isError={result.isError}
        errorMessage={errorMessage}
        isFetchingNextPage={result.isFetchingNextPage}
        fetchNextPage={() => void result.fetchNextPage()}
        refetch={() => void result.refetch()}
        renderCard={s => <SessionCard s={s} now={now} navigate={navigate} />}
        navigate={navigate}
        contextFilter={{
          supported: unfilteredPage?.contextRefsSupported ?? result.data?.pages[0]?.contextRefsSupported,
          applied: filters,
          apply: next => {
            void resetSessionTreeQuery(query, next);
            setFilters(next);
          },
        }}
      />
    );
  }

  const sessions = allLoaded.filter(s => !s.archived);
  const actionRequired = sessions.filter(s => s.state === SessionState.NEEDS_ATTENTION);
  const unreadUpdates = sessions.filter(s => s.unread && s.state !== SessionState.NEEDS_ATTENTION);
  const recent = sessions.filter(s => s.state !== SessionState.NEEDS_ATTENTION && !s.unread);
  const activeCount = sessions.filter(s => s.state === SessionState.ACTIVE).length;
  const pendingApprovalCount = sessions.reduce((sum, s) => sum + (s.state === SessionState.CLOSED ? 0 : s.pendingApprovals), 0);
  const subActorCount = sessions.filter(s => s.depth > 0 || Boolean(s.parentSessionId)).length;
  const firstWorkspaceId = workspaces[0]?.workspaceId ?? "";

  return <section className="read-list gul-area">
    <PageHeader
      kicker="Gul v0.2"
      title={ko.inbox}
      subtitle={ko.missionSubtitle}
      actions={<a className="read-new-btn" href="/new" onClick={navigate}>+ {ko.newSession}</a>}
    />
    <div className="read-kpi-grid cockpit-kpi-grid">
      <div className="read-kpi-card"><small>{ko.kpiAutonomous}</small><strong>{activeCount}</strong></div>
      <div className={`read-kpi-card ${pendingApprovalCount > 0 ? "cockpit-kpi-attention" : ""}`}><small>{ko.kpiAttention}</small><strong>{pendingApprovalCount}</strong></div>
      <div className="read-kpi-card"><small>{ko.kpiSubActors}</small><strong>{subActorCount}</strong></div>
      <div className="read-kpi-card"><small>{ko.kpiTotal}</small><strong>{sessions.length}{result.hasNextPage ? "+" : ""}</strong></div>
    </div>
    <DriverHealthStrip workspaceId={firstWorkspaceId} sessions={sessions} clients={clients} />
    <ApprovalQueue sessions={sessions} workspaceNames={workspaceNames} clients={clients} navigate={navigate} />
    {result.isPending && <p role="status">{ko.loading}</p>}
    {result.isError && <InlineError retry={() => void result.refetch()} />}
    {actionRequired.length > 0 && <section><h2>{ko.needsYou}</h2>{actionRequired.map(s => <SessionCard key={s.sessionId} s={s} now={now} navigate={navigate} />)}</section>}
    {unreadUpdates.length > 0 && <section><h2>{ko.unreadSection}</h2>{unreadUpdates.map(s => <SessionCard key={s.sessionId} s={s} now={now} navigate={navigate} />)}</section>}
    {recent.length > 0 && <h2>{ko.recent}</h2>}
    {!result.isPending && !sessions.length && <EmptyCard message={ko.empty} />}
    {recent.map(s => <SessionCard key={s.sessionId} s={s} now={now} navigate={navigate} />)}
    {result.hasNextPage && <button type="button" disabled={result.isFetchingNextPage} onClick={() => void result.fetchNextPage()}>{ko.older}</button>}
  </section>;
}

export {NewSessionView} from "./read-write";

function promptPreview(text: string): string {
  const limit = 180;
  const preview = Array.from(text.slice(0, 2 * (limit + 1)));
  return preview.slice(0, limit).join("") + (preview.length > limit ? "…" : "");
}

function Original({item, id, clients, expandable = false}: {item: ConversationItem; id: string; clients: ReadClients; expandable?: boolean}) {
  const [text, setText] = useState<string | undefined>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(false);
  const pending = useRef(false);
  async function read() {
    if (pending.current || text !== undefined) return;
    pending.current = true;
    setBusy(true);
    setError(false);
    try {
      setText(await verifiedOriginal(clients, id, item.cursor, item));
    } catch {
      setError(true);
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }
  if (expandable) return <>
    {!item.text && text !== undefined && <p className="read-text">{promptPreview(text)}</p>}
    <details onToggle={event => {if (event.currentTarget.open) void read();}}>
      <summary>{!item.text && text === undefined ? "미리보기 및 원문 보기" : ko.original}</summary>
      {busy && <p role="status">{ko.loading}</p>}
      {text !== undefined && <pre className="read-original">{text}</pre>}
      {error && <InlineError retry={() => void read()} />}
    </details>
  </>;
  return <>{text === undefined ? <button type="button" disabled={busy} onClick={() => void read()}>{busy ? ko.loading : ko.original}</button> : <pre className="read-original">{text}</pre>}{error && <InlineError retry={() => void read()} />}</>;
}

const TAB_ORDER = ["conversation", "changes", "files", "results", "stream"] as const;
type SessionTab = (typeof TAB_ORDER)[number];

function tabFromRoute(routeTab?: SessionRouteTab): SessionTab {
  if (routeTab === "changes" || routeTab === "files" || routeTab === "results") return routeTab;
  return "conversation";
}

function captureViewportAnchor(node: HTMLElement): {cursor: string; offset: number} | undefined {
  const top = node.getBoundingClientRect().top;
  const entry = [...node.querySelectorAll<HTMLElement>("[data-cursor]")].find(item => item.getBoundingClientRect().bottom > top);
  return entry?.dataset.cursor ? {cursor: entry.dataset.cursor, offset: entry.getBoundingClientRect().top - top} : undefined;
}

function isSafeSessionLinkId(candidate: string | undefined, currentId: string): candidate is string {
  return Boolean(candidate && candidate !== "." && candidate !== ".." && candidate !== currentId && /^[A-Za-z0-9._-]{1,128}$/.test(candidate));
}

function truncateCodePoints(text: string, limit: number): string {
  const chars = Array.from(text);
  return chars.length > limit ? `${chars.slice(0, limit).join("")}…` : text;
}

function SessionView({
  id, entry, routeTab, routeFilePath, routeResultId, browserOnline, lastConnectedAt, now,
  clients, navigate, onRouteChange, enterToSend, updateError, refresh,
}: {
  id: string; entry: string; routeTab?: SessionRouteTab | undefined; routeFilePath?: string | undefined; routeResultId?: string | undefined;
  browserOnline: boolean; lastConnectedAt?: Date | undefined; now: number;
  clients: ReadClients; navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  onRouteChange: (next: ReadRoute, mode?: "push" | "replace", clearEntry?: boolean) => void;
  enterToSend: boolean; updateError: boolean; refresh: (opts?: RefreshConversationOptions) => void;
}) {
  const query = useQueryClient();
  const scroll = useRef<HTMLDivElement>(null); const anchor = useRef<{cursor: string; offset: number} | undefined>(undefined);
  const readingAnchor = useRef<{cursor: string; offset: number} | undefined>(undefined);
  const prevTimelineSig = useRef<string | undefined>(undefined);
  const nearBottom = useRef(true);
  const tabRefs = useRef<Record<SessionTab, HTMLButtonElement | null>>({conversation: null, changes: null, files: null, results: null, stream: null});
  const submittingDraft = useRef(false);
  const prevHistoryStatus = useRef<string | undefined>(undefined);
  const lastHealthyAt = useRef<Date | undefined>(lastConnectedAt);
  const [olderBusy, setOlderBusy] = useState(false); const [olderError, setOlderError] = useState(false);
  const [jump, setJump] = useState(false);
  const [detachedEntry, setDetachedEntry] = useState(entry);
  const [detached, setDetached] = useState(Boolean(entry));
  const [activeTab, setActiveTab] = useState<SessionTab>(() => tabFromRoute(routeTab));
  const [promptsOnly, setPromptsOnly] = useState(() => routeTab === "history");
  const turnTarget = useRef<string | undefined>(undefined);
  const [fileLocation, setFileLocation] = useState<FileLocation>(() => locationFromFilePath(routeFilePath));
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

  useEffect(() => {
    if (routeTab === "history") {
      setActiveTab("conversation");
      setPromptsOnly(true);
    } else if (routeTab === "changes" || routeTab === "files" || routeTab === "results") {
      setActiveTab(routeTab);
      setPromptsOnly(false);
    } else if (routeTab === undefined) {
      setPromptsOnly(false);
      setActiveTab(current => current === "stream" ? "stream" : "conversation");
    }
    if (routeTab === "files") setFileLocation(locationFromFilePath(routeFilePath));
  }, [routeTab, routeFilePath]);

  useEffect(() => {
    const next = resolveDetachedState({detached, entry: detachedEntry}, {entry, tab: routeTab});
    if (next.detached !== detached) setDetached(next.detached);
    if (next.entry !== detachedEntry) setDetachedEntry(next.entry);
  }, [entry, routeTab]);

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

  const s = session.data?.session;
  const operatorState = useOperatorStateQuery(clients, id, s?.state === SessionState.CLOSED);

  useEffect(() => {
    if (lastConnectedAt && (!lastHealthyAt.current || lastConnectedAt > lastHealthyAt.current)) {
      lastHealthyAt.current = lastConnectedAt;
    }
  }, [lastConnectedAt]);

  useEffect(() => {
    if (s?.health === Health.READY && session.dataUpdatedAt) {
      lastHealthyAt.current = new Date(session.dataUpdatedAt);
    }
  }, [s?.health, session.dataUpdatedAt]);

  const conversation = useInfiniteQuery({
    queryKey: ["conversation", id, detached ? detachedEntry : ""],
    refetchOnMount: false,
    staleTime: Infinity,
    initialPageParam: "",
    queryFn: async ({pageParam, signal}) => validateConversation(await clients.conversation.listConversation({
      sessionId: id,
      ...(pageParam ? {before: pageParam} : detached && detachedEntry ? {around: detachedEntry} : {}),
      limit: 50,
    }, {signal})),
    getNextPageParam: page => page.before || undefined,
  });

  const promptConversation = useInfiniteQuery({
    queryKey: ["conversation", id, "prompts"],
    enabled: promptsOnly,
    refetchOnMount: false,
    staleTime: Infinity,
    initialPageParam: "",
    queryFn: async ({pageParam, signal}) => validateConversation(await clients.conversation.listConversation({
      sessionId: id,
      ...(pageParam ? {before: pageParam} : {}),
      limit: 50,
      filterKind: ConversationKind.USER,
    }, {signal})),
    getNextPageParam: page => page.before || undefined,
  });

  useEffect(() => {
    const currentStatus = s?.historyStatus;
    if (currentStatus === "ready") {
      const transitioned = prevHistoryStatus.current !== undefined && prevHistoryStatus.current !== "ready";
      const allData = query.getQueryData<InfiniteData<ListConversationResponse, string>>(["conversation", id, ""]);
      const promptData = query.getQueryData<InfiniteData<ListConversationResponse, string>>(["conversation", id, "prompts"]);
      const needsRefresh = (data?: InfiniteData<ListConversationResponse, string>) => Boolean(
        data?.pages.some(page => page.retainedWhileUnavailable || page.items.some(item => item.kind === ConversationKind.USER && item.promptOrdinal === 0n)),
      );
      if (transitioned || needsRefresh(allData) || needsRefresh(promptData)) {
        refresh({historyStatus: "ready", reconcileReady: transitioned});
      }
    }
    prevHistoryStatus.current = currentStatus;
  }, [s?.historyStatus, id, query]);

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

  const dedupeAndSort = (pages?: readonly ListConversationResponse[]) => {
    const seen = new Set<string>();
    return (pages?.flatMap(page => page.items) ?? [])
      .filter(item => {if (seen.has(item.cursor)) return false; seen.add(item.cursor); return true;})
      .sort((a, b) => BigInt(a.cursor) < BigInt(b.cursor) ? -1 : 1);
  };
  const items = dedupeAndSort(conversation.data?.pages);
  const promptItems = dedupeAndSort(promptConversation.data?.pages);
  const activeConversation = promptsOnly ? promptConversation : conversation;
  const visibleItems = promptsOnly ? promptItems : items;

  const activities = sortActivitiesChronologically(session.data?.activity ?? []);
  const {byTurn, unmatched} = groupActivitiesByTurn(items, activities);
  const activitySignature = activities.map(a => `${a.cursor}:${a.kind}:${a.exitStatus ?? ""}`).join("|");
  const timelineSig = `${activeConversation.data?.pages.length ?? 0}:${visibleItems[0]?.cursor ?? ""}:${visibleItems[visibleItems.length - 1]?.cursor ?? ""}:${activitySignature}`;

  const workspaceChangesQuery = useQuery({
    queryKey: workspaceChangedFilesKey(s?.workspaceId ?? ""),
    queryFn: () => clients.files.listChangedFiles!({workspaceId: s!.workspaceId}),
    enabled: Boolean(s?.workspaceId && clients.files.listChangedFiles),
    retry: 0,
  });
  const prevActivitySigForChanges = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (prevActivitySigForChanges.current !== undefined && prevActivitySigForChanges.current !== activitySignature && s?.workspaceId && clients.files.listChangedFiles) {
      void query.invalidateQueries({queryKey: workspaceChangedFilesKey(s.workspaceId)});
    }
    prevActivitySigForChanges.current = activitySignature;
  }, [activitySignature, s?.workspaceId, clients.files.listChangedFiles, query]);

  useLayoutEffect(() => {
    const node = scroll.current; if (!node || activeTab !== "conversation") return;
    const dataChanged = prevTimelineSig.current !== undefined && prevTimelineSig.current !== timelineSig;
    prevTimelineSig.current = timelineSig;
    if (turnTarget.current) {
      const target = node.querySelector<HTMLElement>(`[data-cursor="${turnTarget.current}"]`);
      if (target) {
        target.focus({preventScroll: true});
        node.scrollTop += target.getBoundingClientRect().top - node.getBoundingClientRect().top;
        turnTarget.current = undefined;
      } else if (!activeConversation.isFetching) {
        turnTarget.current = undefined;
      }
    } else if (anchor.current) {
      const entryNode = node.querySelector<HTMLElement>(`[data-cursor="${anchor.current.cursor}"]`);
      if (entryNode) node.scrollTop += entryNode.getBoundingClientRect().top - node.getBoundingClientRect().top - anchor.current.offset;
      anchor.current = undefined;
    } else if (!detached && nearBottom.current) {
      node.scrollTop = node.scrollHeight;
    } else {
      if (readingAnchor.current) {
        const entryNode = node.querySelector<HTMLElement>(`[data-cursor="${readingAnchor.current.cursor}"]`);
        if (entryNode) node.scrollTop += entryNode.getBoundingClientRect().top - node.getBoundingClientRect().top - readingAnchor.current.offset;
      }
      if ((visibleItems.length || activities.length) && dataChanged) setJump(true);
    }
    readingAnchor.current = captureViewportAnchor(node);
  }, [activeConversation.data, activeConversation.isFetching, activitySignature, timelineSig, detached, activeTab, promptsOnly]);

  function selectTab(nextTab: SessionTab) {
    setActiveTab(nextTab);
    if (nextTab !== "conversation") setPromptsOnly(false);
    if (nextTab === "conversation") {
      onRouteChange({kind: "session", id, entry: detached ? detachedEntry : ""}, "push");
    } else if (nextTab === "changes") {
      onRouteChange({kind: "session", id, entry: "", tab: "changes"}, "push", true);
    } else if (nextTab === "files") {
      const fp = fileLocation.view === "preview" && fileLocation.selected ? fileLocation.selected : fileLocation.directory;
      onRouteChange({kind: "session", id, entry: "", tab: "files", ...(fp ? {filePath: fp} : {})}, "push", true);
    } else if (nextTab === "results") {
      onRouteChange({kind: "session", id, entry: "", tab: "results", ...(routeResultId ? {resultId: routeResultId} : {})}, "push", true);
    }
  }

  function togglePromptsOnly() {
    const next = !promptsOnly;
    setPromptsOnly(next);
    setActiveTab("conversation");
    onRouteChange(
      next ? {kind: "session", id, entry: "", tab: "history"} : {kind: "session", id, entry: detached ? detachedEntry : ""},
      "push",
      next,
    );
  }

  function openPromptTurn(cursor: string) {
    turnTarget.current = cursor;
    nearBottom.current = false;
    setPromptsOnly(false);
    setActiveTab("conversation");
    if (items.some(item => item.cursor === cursor)) {
      onRouteChange({kind: "session", id, entry: detached ? detachedEntry : ""}, "push");
    } else {
      setDetachedEntry(cursor);
      setDetached(true);
      onRouteChange({kind: "session", id, entry: cursor}, "push");
    }
  }

  function jumpToApprovals() {
    setPromptsOnly(false);
    setActiveTab("conversation");
    onRouteChange({kind: "session", id, entry: detached ? detachedEntry : ""}, "push");
    requestAnimationFrame(() => {
      const target = document.getElementById("read-pending-approvals") ?? document.querySelector<HTMLElement>(".read-approval");
      target?.scrollIntoView({block: "start"});
      target?.focus({preventScroll: true});
    });
  }

  function latest() {
    refresh();
    setDetached(false);
    setDetachedEntry("");
    nearBottom.current = true;
    setJump(false);
    const url = new URL(window.location.href);
    if (url.searchParams.has("entry")) {
      url.searchParams.delete("entry");
      window.history.replaceState(window.history.state, "", url.pathname + url.search + url.hash);
    }
    onRouteChange({kind: "session", id, entry: ""}, "replace", true);
    const node = scroll.current; if (node) node.scrollTop = node.scrollHeight;
  }

  async function older() {
    const convKey = promptsOnly ? ["conversation", id, "prompts"] : ["conversation", id, detached ? detachedEntry : ""];
    const before = activeConversation.data?.pages[activeConversation.data.pages.length - 1]?.before;
    if (olderBusy || !before) return;
    setOlderBusy(true); setOlderError(false);
    const key = ["older-conversation", id, promptsOnly ? "prompts" : "all", before];
    try {
      const page = await query.fetchQuery({
        queryKey: key,
        queryFn: async ({signal}) => validateConversation(await clients.conversation.listConversation({
          sessionId: id,
          before,
          limit: 50,
          ...(promptsOnly ? {filterKind: ConversationKind.USER} : {}),
        }, {signal})),
        retry: 0,
      });
      const node = scroll.current;
      if (node) anchor.current = captureViewportAnchor(node);
      query.setQueryData<InfiniteData<ListConversationResponse, string>>(convKey, data => {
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
      selectTab(nextTab);
      tabRefs.current[nextTab]?.focus();
    }
  }

  function handleFileLocation(next: FileLocation) {
    setFileLocation(next);
    const fp = next.view === "preview" && next.selected ? next.selected : next.directory;
    onRouteChange({kind: "session", id, entry: "", tab: "files", ...(fp ? {filePath: fp} : {})}, "push", true);
  }

  const verifiedAuto = s ? hasVerifiedAutonomousAccess(s) : false;
  const changedFiles = Array.from(new Set(activities.flatMap(a => a.changedPaths ?? [])));
  const gitListingAuthoritative = isGitListingAuthoritative(workspaceChangesQuery.data?.gitState);
  const changedCount = gitListingAuthoritative ? (workspaceChangesQuery.data?.entries.length ?? 0) : changedFiles.length;
  const pendingApprovalCount = s?.pendingApprovals ?? 0;
  const fallbackHealthy = s?.lastActivity ? new Date(Number(s.lastActivity.seconds) * 1000) : undefined;
  const offlineFreshness = formatOfflineFreshness(lastHealthyAt.current ?? fallbackHealthy, now);
  const coarsePointer = isCoarsePointerDevice();
  const writerActive = isWorkspaceWriterActive(s, operatorState.data);
  const sessionChanged = () => {void session.refetch(); void query.invalidateQueries({queryKey: ["sessions"]});};

  return <section className={`read-detail ${activeTab !== "conversation" ? "read-detail--inspect" : ""}`}><div className="read-detail-grid"><div className="read-detail-center">
    <div className="read-detail-content"><header><a href="/sessions" onClick={navigate}>{ko.back}</a>{isSafeSessionLinkId(s?.parentSessionId, id) && <> · <a href={`/s/${encodeURIComponent(s.parentSessionId)}`} onClick={navigate}>{ko.parentSessionLabel}</a></>}<h1>{s?.name ?? ko.loading}</h1>{s && <div className="read-pill-group">{s.driver && <span className="read-pill read-pill-driver">{formatDriverName(s.driver)}</span>}{s.role && <span className="read-pill">@{s.role}</span>}{s.model && <span className="read-pill">{s.model}</span>}<span className="read-pill">{modeCopy[s.mode]}</span><span className="read-pill">{stateCopy[s.state]}</span>{verifiedAuto && <span className="read-pill read-pill-auto">{ko.requestedAutonomy}</span>}{s.effectiveAccess && <span className="read-access-tag">{formatObservedAccess(s.effectiveAccess, s.health === Health.READY ? s.freshness : "stale")}</span>}</div>}</header>
    {s && <ContextRefList refs={s.contextRefs} />}
    <CorrelationLinks
      client={clients.correlation}
      request={s ? {tool: "dolgorae", kind: "session", record_id: id, ...(s.workspaceId ? {workspace_id: s.workspaceId} : {}), active_tool: "dolgorae"} : undefined}
      enabled={Boolean(s && session.isSuccess)}
      navigate={navigate}
    />
    {s && <SessionManagement clients={clients} sessionId={id} name={s.name} changed={sessionChanged} />}
    {s?.health !== undefined && s.health !== Health.READY && <p className="read-banner" role="status"><span>{ko.offline}</span>{offlineFreshness && <span> ({offlineFreshness})</span>}</p>}
    {s?.historyStatus === "degraded" && <p className="read-banner" role="status">{ko.historyDegraded}</p>}
    {s?.freshness === "capacity_degraded" && <p className="read-banner" role="status">{ko.capacityDegraded}</p>}
    {s?.attention && !s.closing && <p className="read-banner" role="status">{ko.needsYou}</p>}
    {s?.manualResolution && <p className="read-banner">{ko.manual}</p>}
    {session.isError && <InlineError retry={() => void session.refetch()} />}
    <p className="read-muted-text">{ko.activityBounds} {ko.observation}: {s?.freshness === "streaming" ? ko.streaming : s?.freshness === "polling" ? ko.polling : ko.freshnessUnknown}</p>
    <p className="read-muted-text">{session.data?.activitySource === "operational" ? ko.activityOperational : session.data?.activitySource === "minimal" ? ko.activityMinimal : ko.activityUnknown}</p>
    <div role="tablist" aria-label="세션 내용" className="read-tablist" onKeyDown={onTabKeyDown}>
      <button ref={el => {tabRefs.current.conversation = el;}} type="button" role="tab" tabIndex={activeTab === "conversation" ? 0 : -1} aria-selected={activeTab === "conversation"} aria-controls="read-timeline" onClick={() => selectTab("conversation")}>{ko.conversation}</button>
      <button ref={el => {tabRefs.current.changes = el;}} type="button" role="tab" tabIndex={activeTab === "changes" ? 0 : -1} aria-selected={activeTab === "changes"} aria-controls="read-changes-panel" onClick={() => selectTab("changes")}>{ko.changes}{changedCount > 0 ? ` (${changedCount})` : ""}</button>
      <button ref={el => {tabRefs.current.files = el;}} type="button" role="tab" tabIndex={activeTab === "files" ? 0 : -1} aria-selected={activeTab === "files"} aria-controls="read-files-panel" onClick={() => selectTab("files")}>{ko.tabFiles}</button>
      <button ref={el => {tabRefs.current.results = el;}} type="button" role="tab" tabIndex={activeTab === "results" ? 0 : -1} aria-selected={activeTab === "results"} aria-controls="read-results-panel" onClick={() => selectTab("results")}>결과</button>
      <button ref={el => {tabRefs.current.stream = el;}} type="button" role="tab" tabIndex={activeTab === "stream" ? 0 : -1} aria-selected={activeTab === "stream"} aria-controls="read-stream-panel" onClick={() => selectTab("stream")}>{ko.tabStream}{activities.length > 0 ? ` (${activities.length})` : ""}</button>
    </div>
    {activeTab === "conversation" && <div className="read-filters"><button type="button" aria-pressed={promptsOnly} onClick={togglePromptsOnly}>프롬프트 이력</button></div>}
    {activeTab === "conversation" && <OperatorPanel section="cards" clients={clients} sessionId={id} version={session.dataUpdatedAt} closed={s?.state === SessionState.CLOSED} navigate={navigate} changed={sessionChanged} />}
    <div id="read-timeline" role="tabpanel" tabIndex={0} hidden={activeTab !== "conversation"} className="read-timeline" ref={scroll} onScroll={() => {const node = scroll.current; if (node) {nearBottom.current = node.scrollHeight - node.scrollTop - node.clientHeight < 80; readingAnchor.current = captureViewportAnchor(node);}}}>
      {activeConversation.hasNextPage && <button type="button" disabled={olderBusy} onClick={() => void older()}>{ko.older}</button>}
      {activeConversation.isPending && <p role="status">{ko.loading}</p>}
      {(activeConversation.isError || updateError || olderError) && <InlineError retry={olderError ? () => void older() : activeConversation.data ? () => refresh() : () => void activeConversation.refetch()} />}
      {activeConversation.data?.pages.some(page => page.retainedWhileUnavailable) && <div className="read-banner" role="status">
        <p>보존된 대화 기록을 표시합니다. 최신 기록을 불러오지 못했습니다.</p>
        <button type="button" onClick={() => void activeConversation.refetch()}>{ko.retry}</button>
      </div>}
      {!activeConversation.isPending && !visibleItems.length && <p>{promptsOnly ? "불러온 페이지에 수락된 프롬프트가 없습니다." : ko.noConversation}</p>}
      {visibleItems.map((item, idx) => {
        if (promptsOnly) {
          const at = item.occurredAt;
          return <article key={item.cursor} className="read-message read-user" data-cursor={item.cursor}>
            <h2>{item.promptOrdinal > 0n ? `프롬프트 ${item.promptOrdinal}` : "프롬프트 · 순번 확인 중"}</h2>
            {at && <Timestamp value={at} mode="local" />}
            {item.text && <p className="read-text">{promptPreview(item.text)}</p>}
            {item.hasOriginal ? <Original key={item.originalSha256} item={item} id={id} clients={clients} expandable /> : <details><summary>{ko.original}</summary><pre className="read-original">{item.text}</pre></details>}
            <button type="button" onClick={() => openPromptTurn(item.cursor)}>대화에서 보기</button>
          </article>;
        }
        const isLastOfTurn = Boolean(item.turnId) && items[idx + 1]?.turnId !== item.turnId;
        const turnActivities = isLastOfTurn && item.turnId ? byTurn.get(item.turnId) : undefined;
        return <Fragment key={item.cursor}>
          <article className={`read-message ${item.kind === ConversationKind.USER ? "read-user" : "read-answer"}`} data-cursor={item.cursor} tabIndex={-1}>
            <h2>{conversationCopy[item.kind]}</h2>
            {item.kind === ConversationKind.ASSISTANT ? <ReadMarkdown text={item.text} /> : <p className="read-text">{item.text}</p>}
            {item.hasOriginal && <Original key={item.originalSha256} item={item} id={id} clients={clients} />}
          </article>
          {turnActivities && <TurnActivity activities={turnActivities} viewChanges={() => {selectTab("changes"); tabRefs.current.changes?.focus();}} />}
        </Fragment>;
      })}
      {!promptsOnly && unmatched.length > 0 && <div className="read-chrono-rail" aria-label={ko.unmatchedActivityTitle}>
        <p className="read-turn-label">{ko.unmatchedActivityTitle}</p>
        {Array.from(unmatched.reduce((groups, activity) => {const key = activity.turnId || "unmatched"; const group = groups.get(key) ?? []; group.push(activity); groups.set(key, group); return groups;}, new Map<string, SafeActivity[]>())).map(([turn, group]) => <TurnActivity key={turn} activities={group} viewChanges={() => {selectTab("changes"); tabRefs.current.changes?.focus();}} />)}
      </div>}
      <OperatorPanel section="controls" clients={clients} sessionId={id} version={session.dataUpdatedAt} closed={s?.state === SessionState.CLOSED} navigate={navigate} changed={sessionChanged} />
    </div>
    <div id="read-changes-panel" role="tabpanel" hidden={activeTab !== "changes"} className="read-tab-panel">
      {activeTab === "changes" && s && <ChangesPane key={s.workspaceId} workspaceId={s.workspaceId} paths={changedFiles} client={clients.files} listing={workspaceChangesQuery.data} onRefreshListing={() => void query.invalidateQueries({queryKey: workspaceChangedFilesKey(s.workspaceId)})} />}
    </div>
    <div id="read-files-panel" role="tabpanel" hidden={activeTab !== "files"} className="read-tab-panel">
      {activeTab === "files" && s && <FilePane key={s.workspaceId} workspaceId={s.workspaceId} client={clients.files} location={fileLocation} onLocation={handleFileLocation} writerActive={writerActive} locale="ko" />}
    </div>
    <div id="read-results-panel" role="tabpanel" hidden={activeTab !== "results"} className="read-tab-panel">
      {activeTab === "results" && <ResultReader key={id} clients={clients} sessionId={id} selectedResultId={routeResultId} onSelectResult={resultId => onRouteChange({kind: "session", id, entry: "", tab: "results", resultId}, "push", true)} />}
    </div>
    <div id="read-stream-panel" role="tabpanel" hidden={activeTab !== "stream"} className="read-tab-panel">
      {activities.length === 0 ? <p className="read-muted-text">{ko.activityEmpty}</p> : <div className="read-chrono-rail" aria-label={ko.chronoStream}>{activities.map((activity, idx) => <ChronoStepCard key={activity.cursor} activity={activity} index={idx} viewChanges={() => {selectTab("changes"); tabRefs.current.changes?.focus();}} />)}</div>}
    </div>
    {(pendingApprovalCount > 0 || activeTab === "conversation" && (jump || detached)) && <div className="read-floating-bar">
      {pendingApprovalCount > 0 && <button type="button" className="read-approval-pill" onClick={jumpToApprovals}>{ko.pendingApprovalJump} ({pendingApprovalCount})</button>}
      {activeTab === "conversation" && (jump || detached) && <button type="button" className="read-jump" onClick={latest}>{detached ? ko.latest : ko.newMessages}</button>}
    </div>}
    {s?.initialInputUnavailable && <p className="read-banner" role="status">{ko.initialInputUnavailable}</p>}
    {session.data?.openSubmit && <SubmitRecovery attempt={session.data.openSubmit} busy={writeBusy} recover={action => void recoverSubmit(action)} />}
    {writeBusy && <p role="status" aria-live="polite">{ko.sending}</p>}
    {writeNotice && <p role="status" aria-live="polite">{writeNotice}</p>}
    {writeError && draftLoad !== "error" && !draftSnap.conflict && <p className="read-error" role="alert">{writeError}</p>}
    {uncertainSubmit && <button type="button" disabled={writeBusy} onClick={() => void submitDraftForm(undefined, true)}>{ko.retryOriginal}</button>}
    {draftLoad === "error" && <InlineError message={ko.draftLoadingError} retry={() => void loadDraft()} />}
    {draftSnap.conflict && <div className="read-banner" role="alert">
      <p>{ko.draftConflict}</p>
      <p className="read-muted-text">저장된 서버 초안 (r{String(draftSnap.conflict.revision)}{draftSnap.conflict.attachments?.length ? ` · 첨부 ${draftSnap.conflict.attachments.length}개` : ""})</p>
      <pre className="read-conflict-preview" aria-label="저장된 서버 초안 미리보기">{draftSnap.conflict.content || "(비어 있는 초안)"}</pre>
      <div className="read-approval-actions"><button type="button" onMouseDown={() => {submittingDraft.current = true;}} onClick={() => {submittingDraft.current = false; draftMachine.acceptServerConflict();}}>{ko.loadServerDraft}</button><button type="button" onMouseDown={() => {submittingDraft.current = true;}} onClick={() => {submittingDraft.current = false; void draftMachine.keepLocalOverConflict();}}>{ko.keepLocalDraft}</button></div>
    </div>}
    {draftSnap.status === "error" && !draftSnap.attachmentUncertain && !writeError && draftLoad !== "error" && <InlineError message={ko.draftSaveError} retry={() => void draftMachine.save()} />}
    {metaRetry && <InlineError message={ko.metaUpdateError} retry={metaRetry} />}
    </div><form className="read-composer" hidden={activeTab !== "conversation"} onSubmit={event => void submitDraftForm(event)}>
      <AttachmentControls onBusyChange={busy => {attachmentProcessing.current = busy; setAttachmentProcessingBusy(busy);}} clients={clients} sessionId={id} attachments={draftSnap.attachments} disabled={draftLoad !== "ready" || draftSnap.attachmentBusy || draftSnap.status === "saving" || Boolean(draftSnap.conflict)} uncertain={draftSnap.attachmentUncertain} mutate={draftMachine.mutateAttachment} refresh={() => void loadDraft(undefined, true)} />
      <label className="read-field">{ko.composerLabel}
        <textarea aria-label={ko.composerLabel} rows={composerTextareaRows(draftSnap.text)} value={draftSnap.text} placeholder={enterToSend && !coarsePointer ? ko.composerPlaceholder : ko.composerPlaceholderButtonOnly} onChange={event => draftMachine.edit(event.target.value)} onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={() => {ime.onInputBlur(); if (draftSnap.conflict || submittingDraft.current) {submittingDraft.current = false; return;} if (draftSnap.dirty) void draftMachine.save();}} onKeyDown={event => {ime.onKeyDown(event); if (shouldSubmitComposerKey(event, {enterToSend, coarsePointer, imeBlocks: ime.blocksSubmit()})) {event.preventDefault(); void submitDraftForm(event);}}} onKeyUp={ime.onKeyUp} />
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
        {s?.driver && <><dt>{ko.driverLabel}</dt><dd>{formatDriverName(s.driver)}</dd></>}
        {s?.role && <><dt>{ko.roleInspectorLabel}</dt><dd>@{s.role}</dd></>}
        {s?.model && <><dt>모델</dt><dd>{s.model}{s.effort ? ` (${s.effort})` : ""}</dd></>}
        {s?.approvalPolicy && <><dt>{ko.approvalPolicyLabel}</dt><dd>{formatApprovalPolicy(s.approvalPolicy)}</dd></>}
        {s && <><dt>{ko.delegationInspectorLabel}</dt><dd>{s.allowDelegation ? "허용" : "비활성"}</dd></>}
        <dt>{ko.effectiveAccessLabel}</dt><dd>{formatObservedAccess(s?.effectiveAccess ?? "", s?.health === Health.READY ? s.freshness : "stale")}</dd>
        <dt>{ko.approval}</dt><dd>{s?.pendingApprovals ? `${s.pendingApprovals}건` : "없음"}</dd>
      </dl>
    </section>
    {(session.data?.children?.length ?? 0) > 0 && <section className="read-inspector-card" aria-label={ko.specialistTreeTitle}>
      <h2>{ko.specialistTreeTitle} ({session.data!.children.length})</h2>
      <ul className="read-specialist-list">
        {session.data!.children.map(ch => <li key={ch.sessionId} className="read-specialist-item">
          {isSafeSessionLinkId(ch.sessionId, id) ? <a href={`/s/${encodeURIComponent(ch.sessionId)}`} onClick={navigate}>
            <strong>{ch.name || ch.sessionId}</strong>
            <span className="read-pill-group">
              {ch.driver && <span className="read-pill read-pill-driver">{formatDriverName(ch.driver)}</span>}
              {ch.role && <span className="read-pill">@{ch.role}</span>}
              <span className="read-pill">{stateCopy[ch.state] ?? stateCopy[SessionState.UNSPECIFIED]}</span>
              {ch.pendingApprovals > 0 && <span className="read-pill read-pill-auto">{ko.approval} {ch.pendingApprovals}</span>}
            </span>
          </a> : <div><strong>{ch.name || "하위 세션"}</strong></div>}
          <ContextRefList refs={ch.contextRefs} />
        </li>)}
      </ul>
    </section>}
    {(session.data?.mailbox?.length ?? 0) > 0 && <section className="read-inspector-card" aria-label={ko.mailboxTitle}>
      <h2>{ko.mailboxTitle} ({session.data!.mailbox.length})</h2>
      <ul className="read-mailbox-list">
        {session.data!.mailbox.map(msg => <li key={msg.messageId || msg.cursor} className="read-mailbox-item">
          <div className="read-mailbox-head">
            {isSafeSessionLinkId(msg.fromSessionId, id) ? <a href={`/s/${encodeURIComponent(msg.fromSessionId)}`} onClick={navigate}>{msg.fromSessionId}</a> : <strong>{ko.internalActorLabel}</strong>}
            {msg.subject && <span> · {msg.subject}</span>}
          </div>
          {msg.body && <p>{truncateCodePoints(msg.body, 240)}</p>}
        </li>)}
      </ul>
    </section>}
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
