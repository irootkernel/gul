import {useCallback, useEffect, useId, useMemo, useRef, useState} from "react";
import {ObservedAt, ResyncNotice, Timestamp} from "./cockpit-observation";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import {channelsCopy as copy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {SafeMarkdown} from "./safe-markdown";
import {stopHealthStates, toolHealthState, useToolHealth, useUnavailableToolRecovery, type ToolHealthState} from "./tool-health";
import {UntrustedText} from "./untrusted-text";
import {HandoffsWatch, type SorageWatchEvent, type SorageWatchSnapshot} from "./handoffs-watch";
import type {ChannelFailureKind, ChannelOutcome} from "./channels-client";
import {
  CHANNEL_FILTER_STATES,
  CHANNEL_MESSAGE_KINDS,
  composeChannelsArea,
  DEFAULT_CHANNEL_MESSAGE_LIMIT,
  DEFAULT_CHANNEL_PAGE_LIMIT,
  defaultChannelListFilters,
  defaultChannelMessageFilters,
  isDefaultChannelListFilters,
  type ChannelDetail,
  type ChannelFilterState,
  type ChannelListFilters,
  type ChannelListPage,
  type ChannelMessage,
  type ChannelMessageFilters,
  type ChannelMessageKindFilter,
  type ChannelMessagesPage,
  type ChannelsAreaState,
  type ChannelSummary,
} from "./channels-model";

const healthInterval = 10_000;

export type ChannelListStatus = "loading" | "ready" | "empty" | "unavailable" | "denied" | "incompatible" | "busy";
export type ChannelDetailStatus = "loading" | "ready" | "targetMissing" | "unavailable" | "denied" | "incompatible" | "busy";
export type ChannelMessagesStatus = "idle" | "loading" | "ready" | "empty" | "unavailable" | "denied" | "incompatible" | "busy" | "error";

export type ChannelListState = {
  status: ChannelListStatus;
  items: ChannelSummary[];
  nextCursor: string | null;
  pages: number;
  loadingMore: boolean;
  stale: boolean;
  observedAt?: string | undefined;
  error?: ObservedErrorMetadata | undefined;
};

export type ChannelDetailState = {
  channelKey: string;
  status: ChannelDetailStatus;
  channel?: ChannelDetail | undefined;
  stale: boolean;
  refreshing: boolean;
  error?: ObservedErrorMetadata | undefined;
};

export type ChannelMessagesState = {
  status: ChannelMessagesStatus;
  items: ChannelMessage[];
  loadingMore: boolean;
  hasMore: boolean;
  ended: boolean;
  error?: ObservedErrorMetadata | undefined;
};

export type ChannelsNotice = "cursorReset" | "newUpdates";

function listFailureStatus(failure: ChannelFailureKind): Exclude<ChannelListStatus, "loading" | "ready" | "empty"> {
  switch (failure) {
    case "denied":
    case "stepUpRequired":
      return "denied";
    case "incompatible":
      return "incompatible";
    case "busy":
      return "busy";
    default:
      return "unavailable";
  }
}

function detailFailureStatus(failure: ChannelFailureKind): Exclude<ChannelDetailStatus, "loading" | "ready"> {
  switch (failure) {
    case "targetMissing":
      return "targetMissing";
    case "denied":
    case "stepUpRequired":
      return "denied";
    case "incompatible":
      return "incompatible";
    case "busy":
      return "busy";
    default:
      return "unavailable";
  }
}

function messagesFailureStatus(failure: ChannelFailureKind): Exclude<ChannelMessagesStatus, "idle" | "loading" | "ready" | "empty"> {
  switch (failure) {
    case "denied":
    case "stepUpRequired":
      return "denied";
    case "incompatible":
      return "incompatible";
    case "busy":
      return "busy";
    case "unavailable":
      return "unavailable";
    default:
      return "error";
  }
}

function channelStateTone(state: string): string {
  return state === "open" ? "handoffs-badge handoffs-badge--accent" : "handoffs-badge";
}

function channelStateLabel(state: string): string {
  return copy.channelStates[state] ?? state;
}

function roleLabel(role: string): string {
  return copy.participantRoles[role] ?? role;
}

function messageKindLabel(kind: string): string {
  return copy.messageKinds[kind] ?? kind;
}

function messageKindTone(kind: string): string {
  if (kind === "question") return "handoffs-badge handoffs-badge--attention";
  if (kind === "relay_request") return "handoffs-badge handoffs-badge--accent";
  return "handoffs-badge";
}

export type ChannelsObservationProps = {
  area: ChannelsAreaState;
  watch: SorageWatchSnapshot;
  filters: ChannelListFilters;
  list: ChannelListState;
  notice?: ChannelsNotice | undefined;
  detail?: ChannelDetailState | undefined;
  messageFilters: ChannelMessageFilters;
  messages: ChannelMessagesState;
  wide: boolean;
  onRefresh: () => void;
  onFilterChange: (next: ChannelListFilters) => void;
  onMore: () => void;
  onSelect: (channelKey: string | undefined) => void;
  onRefreshDetail: () => void;
  onMessageFilterChange: (next: ChannelMessageFilters) => void;
  onMoreMessages: () => void;
  toolsError?: ObservedErrorMetadata | undefined;
};

export function ChannelsObservation({
  area,
  watch,
  filters,
  list,
  notice,
  detail,
  messageFilters,
  messages,
  wide,
  onRefresh,
  onFilterChange,
  onMore,
  onSelect,
  onRefreshDetail,
  onMessageFilterChange,
  onMoreMessages,
  toolsError,
}: ChannelsObservationProps) {
  const stateFilterId = useId();
  const msgScopeId = useId();
  const msgKindId = useId();
  const msgFromId = useId();
  const rowRefs = useRef(new Map<string, HTMLButtonElement>());
  const restoreFocusKey = useRef<string | undefined>(undefined);

  const stopped = area === "loading" || area === "disabled" || area === "unregistered" || area === "absent" ||
    area === "remoteHidden" || area === "denied" || area === "incompatible" ||
    (area === "unavailable" && list.items.length === 0 && !detail);

  const showDetailPane = wide || Boolean(detail);
  const showListPane = wide || !detail;

  useEffect(() => {
    if (!showListPane || !restoreFocusKey.current) return;
    const target = rowRefs.current.get(restoreFocusKey.current);
    restoreFocusKey.current = undefined;
    target?.focus();
  }, [showListPane, list.items]);

  const activeChannel = detail?.channel;
  const activeSenders = useMemo(
    () => (activeChannel?.participants ?? []).filter(p => p.removedAt === null),
    [activeChannel],
  );
  const showReset = !isDefaultChannelListFilters(filters);

  return <div className="handoffs-area" data-channels-state={area} data-channels-layout={wide ? "wide" : "narrow"}>
    <header className="handoffs-head">
      <h2>{copy.title}</h2>
      <span className="handoffs-connection" data-channels-connection={watch.connection}>
        {copy.connection[watch.connection] ?? watch.connection}
      </span>
      <ObservedAt value={list.observedAt} stale={list.stale} />
      <button type="button" onClick={onRefresh}>{copy.refresh}</button>
    </header>

    <div aria-live="polite" className="handoffs-banner">
      {area !== "ready" && ((area === "unavailable" || area === "denied" || area === "incompatible" || area === "busy")
        ? <div data-channels-area={area}><ErrorCard message={copy.state[area]} error={area === "unavailable" && toolsError ? toolsError : watch.error} className="read-banner" /></div>
        : <p className="read-banner" role="status" data-channels-area={area}>{copy.state[area]}</p>)}
      <p className="handoffs-notice" data-channels-readonly="true">{copy.readOnlyNotice}</p>
      <ResyncNotice resyncing={watch.resyncing} resyncedAt={watch.resyncedAt} />
      {notice && <p className="read-banner" role="status" data-channels-notice={notice}>{copy.notices[notice]}</p>}
    </div>

    {!stopped && <>
      <section className="handoffs-filters" aria-label={copy.filters.label}>
        <label className="read-field" htmlFor={stateFilterId}>
          <span>{copy.filters.state}</span>
          <select id={stateFilterId} value={filters.state}
            onChange={event => onFilterChange({state: event.target.value as ChannelFilterState})}>
            {CHANNEL_FILTER_STATES.map(value => (
              <option key={value} value={value}>
                {value === "all" ? copy.filters.stateAll : channelStateLabel(value)}
              </option>
            ))}
          </select>
        </label>
        {showReset && <div className="handoffs-actions-bar">
          <button type="button" onClick={() => onFilterChange(defaultChannelListFilters)}>{copy.filters.reset}</button>
        </div>}
      </section>

      <div className="handoffs-split">
        {showListPane && <section className="handoffs-list-pane" aria-label={copy.title} data-channels-list-status={list.status}>
          {list.status === "loading" && list.items.length === 0 && <p role="status">{copy.state.loading}</p>}
          {list.status === "empty" && <p className="handoffs-notice" data-channels-empty="true">{copy.empty}</p>}
          {(list.status === "unavailable" || list.status === "denied" || list.status === "incompatible" || list.status === "busy") &&
            <ErrorCard message={copy.state[list.status]} error={list.error} className="read-banner" />}

          {list.items.length > 0 && <ul className="handoffs-list">
            {list.items.map(item => {
              const selected = detail?.channelKey === item.id || detail?.channelKey === item.name;
              return <li key={item.id}>
                <button
                  type="button"
                  className="handoffs-row-btn"
                  aria-current={selected ? "true" : undefined}
                  ref={el => {
                    if (el) rowRefs.current.set(item.id, el);
                    else rowRefs.current.delete(item.id);
                  }}
                  onClick={() => onSelect(item.id)}
                >
                  <div className="handoffs-row-head">
                    <span className="handoffs-row-title"><UntrustedText text={item.name} /></span>
                    <span className={channelStateTone(item.state)}>{channelStateLabel(item.state)}</span>
                  </div>
                  {item.title && <div className="handoffs-row-meta">
                    <UntrustedText text={item.title} />
                  </div>}
                  <div className="handoffs-row-meta">
                    <span>{copy.detail.main}: <UntrustedText text={item.main} /></span>
                    <Timestamp value={item.createdAt} />
                    {item.closedAt && <span>{copy.detail.closedAt}: <Timestamp value={item.closedAt} /></span>}
                  </div>
                </button>
              </li>;
            })}
          </ul>}

          {list.nextCursor && <button type="button" disabled={list.loadingMore} onClick={onMore}>
            {list.loadingMore ? copy.loadingMore : copy.more}
          </button>}
        </section>}

        {showDetailPane && <section className="handoffs-detail-pane" aria-label={copy.detail.metadata}>
          {detail ? <article className="handoffs-detail-card" data-channel-detail={detail.channelKey} data-channel-detail-status={detail.status}>
            <header className="handoffs-detail-head">
              <h3>{activeChannel ? <UntrustedText text={activeChannel.name} /> : <UntrustedText text={detail.channelKey} />}</h3>
              <div className="handoffs-actions-bar">
                <button type="button" disabled={detail.refreshing} onClick={onRefreshDetail}>{copy.refreshLatest}</button>
                {!wide && <button type="button" onClick={() => {
                  restoreFocusKey.current = activeChannel?.id ?? detail.channelKey;
                  onSelect(undefined);
                }}>{copy.closeDetail}</button>}
              </div>
            </header>

            {detail.status === "loading" && !activeChannel && <p role="status">{copy.detail.loading}</p>}
            {(detail.status === "targetMissing" || detail.status === "unavailable" || detail.status === "denied" || detail.status === "incompatible" || detail.status === "busy") &&
              <ErrorCard message={copy.detail[detail.status]} error={detail.error} className="read-banner" />}
            {detail.stale && <p className="read-banner" role="status" data-channel-stale="true">{copy.detail.staleNotice}</p>}

            {activeChannel && <>
              <section className="handoffs-section" aria-label={copy.detail.metadata}>
                <h4>{copy.detail.metadata}</h4>
                <div className="handoffs-badges">
                  <span className={channelStateTone(activeChannel.state)} data-channel-state-badge={activeChannel.state}>
                    {channelStateLabel(activeChannel.state)}
                  </span>
                  <span className="handoffs-badge">{copy.detail.participantsCount}: {activeChannel.participantCount}</span>
                  <span className="handoffs-badge">{copy.detail.messagesCount}: {activeChannel.messageCount}</span>
                  <span className={activeChannel.unhandledCount > 0 ? "handoffs-badge handoffs-badge--attention" : "handoffs-badge"}>
                    {copy.detail.unhandledCount}: {activeChannel.unhandledCount}
                  </span>
                </div>
                <dl className="handoffs-fields">
                  <dt>{copy.detail.id}</dt><dd className="handoffs-mono"><UntrustedText text={activeChannel.id} /></dd>
                  <dt>{copy.detail.name}</dt><dd><UntrustedText text={activeChannel.name} /></dd>
                  {activeChannel.title && <><dt>{copy.detail.title}</dt><dd><UntrustedText text={activeChannel.title} /></dd></>}
                  <dt>{copy.detail.main}</dt><dd><UntrustedText text={activeChannel.main} /></dd>
                  <dt>{copy.detail.createdAt}</dt><dd><Timestamp value={activeChannel.createdAt} /></dd>
                  <dt>{copy.detail.closedAt}</dt><dd>{activeChannel.closedAt ? <Timestamp value={activeChannel.closedAt} /> : copy.detail.notClosed}</dd>
                </dl>
              </section>

              <section className="handoffs-section" aria-label={copy.detail.participantsHeading}>
                <h4>{copy.detail.participantsHeading}</h4>
                {activeChannel.participants.length === 0 ? <p className="handoffs-notice">{copy.detail.noParticipants}</p> : (
                  <ul className="handoffs-events" data-channel-participants="">
                    {activeChannel.participants.map(p => (
                      <li key={`${p.handle}:${p.addedAt ?? ""}`}>
                        <div className="handoffs-row-head">
                          <strong><UntrustedText text={p.handle} /></strong>
                          <div className="handoffs-badges">
                            <span className="handoffs-badge">{roleLabel(p.role)}</span>
                            {p.removedAt && <span className="handoffs-badge handoffs-badge--attention">{copy.detail.removedBadge}</span>}
                          </div>
                        </div>
                        <div className="handoffs-row-meta">
                          <span>{copy.detail.addedAt}: <Timestamp value={p.addedAt} /></span>
                          {p.removedAt && <span>{copy.detail.removedAt}: <Timestamp value={p.removedAt} /></span>}
                        </div>
                      </li>
                    ))}
                  </ul>
                )}
              </section>

              <section className="handoffs-section" aria-label={copy.detail.messagesHeading}>
                <h4>{copy.detail.messagesHeading}</h4>
                <div className="handoffs-filters" role="group" aria-label={copy.detail.messagesFilterLabel}>
                  <label className="read-field" htmlFor={msgScopeId}>
                    <span>{copy.detail.scopeFilter}</span>
                    <select id={msgScopeId} value={messageFilters.all ? "all" : "unhandled"}
                      onChange={event => onMessageFilterChange({...messageFilters, all: event.target.value === "all"})}>
                      <option value="unhandled">{copy.detail.scopeUnhandled}</option>
                      <option value="all">{copy.detail.scopeAll}</option>
                    </select>
                  </label>
                  <label className="read-field" htmlFor={msgKindId}>
                    <span>{copy.detail.kindFilter}</span>
                    <select id={msgKindId} value={messageFilters.kind}
                      onChange={event => onMessageFilterChange({...messageFilters, kind: event.target.value as ChannelMessageKindFilter})}>
                      <option value="">{copy.detail.kindAll}</option>
                      {CHANNEL_MESSAGE_KINDS.map(kind => (
                        <option key={kind} value={kind}>{messageKindLabel(kind)}</option>
                      ))}
                    </select>
                  </label>
                  <label className="read-field" htmlFor={msgFromId}>
                    <span>{copy.detail.fromFilter}</span>
                    <select id={msgFromId} value={messageFilters.from}
                      onChange={event => onMessageFilterChange({...messageFilters, from: event.target.value})}>
                      <option value="">{copy.detail.fromAll}</option>
                      {activeSenders.map(p => (
                        <option key={p.handle} value={p.handle}>{p.handle}</option>
                      ))}
                    </select>
                  </label>
                </div>

                {messages.status === "loading" && messages.items.length === 0 && <p role="status">{copy.detail.messagesLoading}</p>}
                {messages.status === "empty" && <p className="handoffs-notice" data-channel-messages-empty="true">{copy.detail.messagesEmpty}</p>}
                {messages.status === "denied" && <ErrorCard message={copy.detail.messagesDenied} error={messages.error} className="read-banner" />}
                {messages.status === "busy" && <ErrorCard message={copy.detail.messagesBusy} error={messages.error} className="read-banner" />}
                {(messages.status === "unavailable" || messages.status === "incompatible" || messages.status === "error") &&
                  <ErrorCard message={copy.detail.messagesError} error={messages.error} className="read-banner" />}

                {messages.items.length > 0 && <ol className="handoffs-events" data-channel-messages="">
                  {messages.items.map(msg => (
                    <li key={msg.seq} data-channel-message-seq={String(msg.seq)} data-channel-message-handled={String(msg.handled)}>
                      <div className="handoffs-row-head">
                        <div className="handoffs-badges">
                          <span className="handoffs-mono">#{msg.seq}</span>
                          <span className={messageKindTone(msg.kind)}>{messageKindLabel(msg.kind)}</span>
                          <span className={msg.handled ? "handoffs-badge" : "handoffs-badge handoffs-badge--attention"}>
                            {msg.handled ? copy.detail.handledBadge : copy.detail.unhandledBadge}
                          </span>
                        </div>
                        <Timestamp value={msg.createdAt} />
                      </div>
                      <div className="handoffs-row-meta">
                        <span><strong><UntrustedText text={msg.from} /></strong></span>
                        {msg.to && <span>→ {copy.detail.toLabel}: <UntrustedText text={msg.to} /></span>}
                        {msg.ref && <span>{copy.detail.refLabel}: <span className="handoffs-mono"><UntrustedText text={msg.ref} /></span></span>}
                      </div>
                      <div className="handoffs-body-box">
                        {msg.bodyPending ? (
                          <p className="handoffs-notice" data-channel-body-pending="true">{copy.detail.bodyPending}</p>
                        ) : msg.body === null ? (
                          <p className="handoffs-notice" data-channel-body-null="true">{copy.detail.emptyBody}</p>
                        ) : (
                          <SafeMarkdown text={msg.body} />
                        )}
                      </div>
                      {msg.handled && (msg.handledAt || msg.handleNote) && <div className="handoffs-row-meta">
                        {msg.handledAt && <span>{copy.detail.handledAt}: <Timestamp value={msg.handledAt} /></span>}
                        {msg.handleNote && <span>{copy.detail.handleNote}: <UntrustedText text={msg.handleNote} /></span>}
                      </div>}
                    </li>
                  ))}
                </ol>}

                {messages.hasMore && messages.items.length > 0 && (
                  <button type="button" disabled={messages.loadingMore} onClick={onMoreMessages}>
                    {messages.loadingMore ? copy.loadingMore : copy.moreMessages}
                  </button>
                )}
                {messages.ended && messages.items.length > 0 && !messages.hasMore && (
                  <p className="handoffs-notice" data-channel-messages-end="true">{copy.detail.messagesEnd}</p>
                )}
              </section>
            </>}
          </article> : <p className="handoffs-notice">{copy.selectHint}</p>}
        </section>}
      </div>
    </>}
  </div>;
}

const idleWatchSnapshot: SorageWatchSnapshot = {
  connection: "idle",
  sawFrame: false,
  resyncing: false,
};

function isUsableHealth(health: ToolHealthState): boolean {
  return health !== "loading" && health !== "unavailable" && !stopHealthStates.includes(health);
}

export function ChannelsView({
  clients,
  sharedWatch,
  sharedHealth,
  sharedToolsError,
  sharedCheckHealth,
  targetChannelId,
  listPageLimit = DEFAULT_CHANNEL_PAGE_LIMIT,
  messagePageLimit = DEFAULT_CHANNEL_MESSAGE_LIMIT,
}: {
  clients: ReadClients;
  sharedWatch?: HandoffsWatch | undefined;
  sharedHealth?: ToolHealthState | undefined;
  sharedToolsError?: ObservedErrorMetadata | undefined;
  sharedCheckHealth?: ((force?: boolean) => void) | undefined;
  targetChannelId?: string | undefined;
  listPageLimit?: number;
  messagePageLimit?: number;
}) {
  const client = clients.channels!;
  const ownTools = useToolHealth(clients, "sorage", undefined, {manual: true});
  const ownHealth = toolHealthState(ownTools, "sorage");
  const health = sharedHealth ?? ownHealth;
  const toolsError = sharedToolsError ?? (ownTools.isError
    ? extractConnectErrorMetadata(ownTools.error, "gul.v2.SettingsService/ListTools")
    : undefined);

  const lastHealthCheck = useRef(Number.NEGATIVE_INFINITY);
  const {refetch} = ownTools;
  const ownCheckHealth = useCallback((force = false) => {
    const now = Date.now();
    if (!force && now - lastHealthCheck.current < healthInterval) return;
    lastHealthCheck.current = now;
    void refetch();
  }, [refetch]);
  const checkHealth = sharedCheckHealth ?? ownCheckHealth;

  // Fallback standalone Watch ONLY if ChannelsView is rendered outside HandoffsMemosArea.
  // Inside HandoffsMemosArea, sharedWatch is provided so the tab keeps strictly ONE sorage.changes Watch stream.
  const ownWatchRef = useRef<HandoffsWatch | undefined>(undefined);
  const docFocus = useDocumentFocus();
  const docFocusRef = useRef(docFocus);
  docFocusRef.current = docFocus;
  if (!sharedWatch && !ownWatchRef.current && clients.handoffs && clients.cockpitQueue) {
    ownWatchRef.current = new HandoffsWatch({
      client: clients.handoffs,
      queue: clients.cockpitQueue,
      handoffsActive: false,
      focus: () => docFocusRef.current,
      checkHealth: () => checkHealth(),
      update: () => {},
    });
  }
  const activeWatch = sharedWatch ?? ownWatchRef.current;

  const [watchSnap, setWatchSnap] = useState<SorageWatchSnapshot>(activeWatch?.watchSnapshot() ?? idleWatchSnapshot);
  const [filters, setFilters] = useState<ChannelListFilters>(defaultChannelListFilters);
  const [list, setList] = useState<ChannelListState>({
    status: "loading",
    items: [],
    nextCursor: null,
    pages: 0,
    loadingMore: false,
    stale: false,
  });
  const [notice, setNotice] = useState<ChannelsNotice | undefined>(undefined);
  const [detail, setDetail] = useState<ChannelDetailState | undefined>(undefined);
  const [messageFilters, setMessageFilters] = useState<ChannelMessageFilters>(defaultChannelMessageFilters);
  const [messages, setMessages] = useState<ChannelMessagesState>({
    status: "idle",
    items: [],
    loadingMore: false,
    hasMore: false,
    ended: false,
  });

  const filtersRef = useRef(filters);
  filtersRef.current = filters;
  const listRef = useRef(list);
  listRef.current = list;
  const noticeRef = useRef(notice);
  noticeRef.current = notice;
  const detailRef = useRef(detail);
  detailRef.current = detail;
  const msgFiltersRef = useRef(messageFilters);
  msgFiltersRef.current = messageFilters;
  const messagesRef = useRef(messages);
  messagesRef.current = messages;
  const healthRef = useRef(health);
  healthRef.current = health;

  const disposedRef = useRef(false);
  const listReadsRef = useRef(new AbortController());
  const listGenRef = useRef(0);
  const detailReadsRef = useRef<AbortController | undefined>(undefined);
  const detailGenRef = useRef(0);
  const detailInFlightRef = useRef(false);
  const msgReadsRef = useRef<AbortController | undefined>(undefined);
  const msgGenRef = useRef(0);

  const initialChanges = activeWatch?.watchSnapshot().lastChanges;
  const lastChannelsMarkerRef = useRef(initialChanges?.domains.channels ?? "");
  const lastEpochRef = useRef(initialChanges?.epoch ?? "");
  const channelsChangeEpochRef = useRef(0);
  const needsBaselineReconcileRef = useRef(false);
  const bootstrappedRef = useRef(false);

  // Own standalone watch lifecycle if ChannelsView was mounted directly without HandoffsMemosArea.
  useEffect(() => {
    const owned = ownWatchRef.current;
    if (!owned || sharedWatch) return;
    return () => {
      owned.dispose();
    };
  }, [sharedWatch]);

  const prevFocus = useRef(docFocus);
  useEffect(() => {
    const owned = ownWatchRef.current;
    if (!owned || sharedWatch || prevFocus.current === docFocus) return;
    const wasVisible = prevFocus.current !== "hidden";
    const isVisible = docFocus !== "hidden";
    prevFocus.current = docFocus;
    if (wasVisible !== isVisible) owned.visibility(isVisible);
    else owned.focusChanged();
  }, [docFocus, sharedWatch]);

  useUnavailableToolRecovery({
    unavailable: !sharedWatch && health === "unavailable",
    visible: docFocus !== "hidden",
    recover: () => checkHealth(true),
  });

  const ownGeneration = ownTools.dataUpdatedAt + ownTools.errorUpdatedAt;
  useEffect(() => {
    const owned = ownWatchRef.current;
    if (!owned || sharedWatch) return;
    owned.setHealth(health, ownGeneration);
  }, [health, ownGeneration, sharedWatch]);

  useEffect(() => {
    disposedRef.current = false;
    return () => {
      disposedRef.current = true;
      listReadsRef.current.abort();
      detailReadsRef.current?.abort();
      msgReadsRef.current?.abort();
    };
  }, []);

  const loadList = useCallback(async (targetFilters: ChannelListFilters, observedAt?: string) => {
    if (disposedRef.current || !isUsableHealth(healthRef.current)) return;
    listGenRef.current++;
    const gen = listGenRef.current;
    if (lastChannelsMarkerRef.current === "") {
      needsBaselineReconcileRef.current = true;
    }
    const startEpoch = channelsChangeEpochRef.current;
    listReadsRef.current.abort();
    listReadsRef.current = new AbortController();
    const signal = listReadsRef.current.signal;
    const outcome: ChannelOutcome<ChannelListPage> | undefined = await client
      .listChannels(targetFilters, signal, undefined, listPageLimit)
      .catch(() => undefined);
    if (!outcome || signal.aborted || disposedRef.current || gen !== listGenRef.current) return;
    if (outcome.ok) {
      const items = outcome.value.items;
      const superseded = channelsChangeEpochRef.current !== startEpoch;
      setNotice(superseded ? "newUpdates" : (noticeRef.current === "newUpdates" ? undefined : noticeRef.current));
      setList({
        status: items.length ? "ready" : "empty",
        items,
        nextCursor: outcome.value.nextCursor,
        pages: 0,
        loadingMore: false,
        stale: superseded,
        observedAt: observedAt ?? new Date().toISOString(),
        error: undefined,
      });
      return;
    }
    const status = listFailureStatus(outcome.failure);
    setList(prev => ({
      ...prev,
      status,
      loadingMore: false,
      stale: prev.items.length > 0,
      error: outcome.errorMeta,
    }));
  }, [client, listPageLimit]);

  const loadMessagesPage = useCallback(async (
    channelKey: string,
    targetFilters: ChannelMessageFilters,
    after?: number,
  ) => {
    if (disposedRef.current || !isUsableHealth(healthRef.current)) return;
    msgGenRef.current++;
    const gen = msgGenRef.current;
    msgReadsRef.current?.abort();
    const controller = new AbortController();
    msgReadsRef.current = controller;
    const signal = controller.signal;
    if (after === undefined) {
      setMessages({status: "loading", items: [], loadingMore: false, hasMore: false, ended: false});
    } else {
      setMessages(prev => ({...prev, loadingMore: true}));
    }
    const outcome: ChannelOutcome<ChannelMessagesPage> | undefined = await client
      .listMessages(channelKey, targetFilters, signal, {
        ...(after !== undefined ? {after} : {}),
        limit: messagePageLimit,
      })
      .catch(() => undefined);
    if (!outcome || signal.aborted || disposedRef.current || gen !== msgGenRef.current) return;
    if (outcome.ok) {
      const batch = outcome.value.items;
      if (after === undefined) {
        setMessages({
          status: batch.length ? "ready" : "empty",
          items: batch,
          loadingMore: false,
          hasMore: batch.length >= messagePageLimit,
          ended: batch.length > 0 && batch.length < messagePageLimit,
          error: undefined,
        });
      } else {
        setMessages(prev => {
          const seen = new Set(prev.items.map(m => m.seq));
          const appended = batch.filter(m => !seen.has(m.seq));
          const items = [...prev.items, ...appended];
          const hasMore = batch.length >= messagePageLimit;
          return {
            status: items.length ? "ready" : "empty",
            items,
            loadingMore: false,
            hasMore,
            ended: !hasMore,
            error: undefined,
          };
        });
      }
      return;
    }
    const status = messagesFailureStatus(outcome.failure);
    setMessages(prev => ({
      ...prev,
      status,
      loadingMore: false,
      hasMore: false,
      error: outcome.errorMeta,
    }));
  }, [client, messagePageLimit]);

  const loadDetail = useCallback(async (channelKey: string, targetMsgFilters: ChannelMessageFilters) => {
    if (disposedRef.current || !isUsableHealth(healthRef.current)) return;
    detailGenRef.current++;
    const gen = detailGenRef.current;
    const startEpoch = channelsChangeEpochRef.current;
    detailReadsRef.current?.abort();
    const controller = new AbortController();
    detailReadsRef.current = controller;
    detailInFlightRef.current = true;
    const signal = controller.signal;

    const existingSummary = listRef.current.items.find(c => c.id === channelKey || c.name === channelKey);
    setDetail(prev => ({
      channelKey,
      status: prev?.channelKey === channelKey && prev.channel ? prev.status : "loading",
      ...(prev?.channelKey === channelKey && prev.channel ? {channel: prev.channel} : {}),
      stale: false,
      refreshing: true,
    }));

    try {
      const [detailOut] = await Promise.all([
        client.getChannel(channelKey, signal).catch((): ChannelOutcome<ChannelDetail> => ({ok: false, failure: "unavailable", code: "", status: 0})),
        loadMessagesPage(channelKey, targetMsgFilters),
      ]);
      if (signal.aborted || disposedRef.current || gen !== detailGenRef.current) return;
      if (!detailOut.ok) {
        setDetail(prev => ({
          channelKey,
          status: detailFailureStatus(detailOut.failure),
          ...(prev?.channelKey === channelKey && prev.channel ? {channel: prev.channel} : {}),
          stale: true,
          refreshing: false,
          error: detailOut.errorMeta,
        }));
        return;
      }
      const ch = detailOut.value;
      const superseded = channelsChangeEpochRef.current !== startEpoch;
      setDetail({
        channelKey: existingSummary?.id ?? ch.id,
        status: "ready",
        channel: ch,
        stale: superseded,
        refreshing: false,
        error: undefined,
      });
    } finally {
      if (gen === detailGenRef.current) {
        detailInFlightRef.current = false;
      }
    }
  }, [client, loadMessagesPage]);

  // Bootstrap initial channel list when Sorage becomes usable.
  useEffect(() => {
    if (isUsableHealth(health)) {
      if (!bootstrappedRef.current) {
        bootstrappedRef.current = true;
        void loadList(filtersRef.current);
        if (detailRef.current?.status === "unavailable" && !detailInFlightRef.current) {
          void loadDetail(detailRef.current.channelKey, msgFiltersRef.current);
        }
      }
    } else if (health !== "loading") {
      bootstrappedRef.current = false;
      detailGenRef.current++;
      detailInFlightRef.current = false;
      listReadsRef.current.abort();
      detailReadsRef.current?.abort();
      msgReadsRef.current?.abort();
      lastChannelsMarkerRef.current = "";
      lastEpochRef.current = "";
      needsBaselineReconcileRef.current = false;
      setList(prev => prev.items.length > 0 || prev.loadingMore ? {...prev, loadingMore: false, stale: prev.items.length > 0} : prev);
      setDetail(prev => prev ? {...prev, status: "unavailable", stale: true, refreshing: false} : undefined);
      setMessages(prev => (prev.status === "loading" || prev.loadingMore)
        ? {...prev, status: prev.status === "loading" ? "unavailable" : prev.status, loadingMore: false}
        : prev);
    }
  }, [health, loadDetail, loadList]);

  // Target-only correlation arrival: gate channel detail load strictly on usable health
  // (zero outgoing correlation links on Channel view).
  const appliedChannelRef = useRef("");
  useEffect(() => {
    if (!targetChannelId || !isUsableHealth(health)) return;
    if (appliedChannelRef.current === targetChannelId) return;
    appliedChannelRef.current = targetChannelId;
    const resetMsgFilters = defaultChannelMessageFilters;
    msgFiltersRef.current = resetMsgFilters;
    setMessageFilters(resetMsgFilters);
    void loadDetail(targetChannelId, resetMsgFilters);
  }, [targetChannelId, health, loadDetail]);

  // Subscribe to the shared single sorage.changes Watch stream (domains.channels + resync).
  useEffect(() => {
    if (!activeWatch) return;
    const initialSnap = activeWatch.watchSnapshot();
    setWatchSnap(initialSnap);
    let lastConnection = initialSnap.connection;
    return activeWatch.subscribeSorage((event: SorageWatchEvent) => {
      if (disposedRef.current) return;
      if (event.type === "state") {
        const recoveredToLive = lastConnection !== "live" && event.snapshot.connection === "live";
        lastConnection = event.snapshot.connection;
        setWatchSnap(event.snapshot);
        if (event.snapshot.connection === "outage" || event.snapshot.connection === "waiting" || event.snapshot.connection === "busy") {
          setList(prev => prev.items.length ? {...prev, stale: true} : prev);
        }
        if (recoveredToLive && isUsableHealth(healthRef.current) && detailRef.current?.status === "unavailable" && !detailInFlightRef.current) {
          void loadDetail(detailRef.current.channelKey, msgFiltersRef.current);
        }
        return;
      }
      if (event.type === "resync") {
        channelsChangeEpochRef.current++;
        setWatchSnap(activeWatch.watchSnapshot());
        return;
      }
      if (event.type === "changes") {
        setWatchSnap(activeWatch.watchSnapshot());
        const prevMarker = lastChannelsMarkerRef.current;
        const prevEpoch = lastEpochRef.current;
        const baselineReconcile = prevMarker === "" && needsBaselineReconcileRef.current;
        const channelsChanged = prevMarker !== "" && event.changes.domains.channels !== prevMarker;
        const epochChanged = prevEpoch !== "" && event.changes.epoch !== prevEpoch;
        lastChannelsMarkerRef.current = event.changes.domains.channels;
        lastEpochRef.current = event.changes.epoch;
        needsBaselineReconcileRef.current = false;

        const domainChanged = channelsChanged || epochChanged || event.wasResync || baselineReconcile;
        if (domainChanged) {
          channelsChangeEpochRef.current++;
          if (detailRef.current) {
            setDetail(prev => prev ? {...prev, stale: true} : prev);
          }
        }
        const curList = listRef.current;
        const defaultView = isDefaultChannelListFilters(filtersRef.current) && curList.pages === 0 && !curList.loadingMore;
        if (defaultView) {
          const needsRefresh = domainChanged || curList.status === "unavailable" || curList.status === "busy";
          if (needsRefresh) {
            void loadList(filtersRef.current, event.observedAt);
          } else if (curList.stale && (curList.status === "ready" || curList.status === "empty")) {
            setList(prev => ({...prev, stale: false, observedAt: event.observedAt}));
          }
          return;
        }
        if (domainChanged) {
          setNotice("newUpdates");
          setList(prev => ({...prev, stale: true}));
        }
      }
    });
  }, [activeWatch, loadDetail, loadList]);

  const handleRefresh = useCallback(() => {
    checkHealth(true);
    activeWatch?.ensureStream();
    if (isUsableHealth(healthRef.current)) {
      void loadList(filtersRef.current);
      if (detailRef.current) {
        void loadDetail(detailRef.current.channelKey, msgFiltersRef.current);
      }
    }
  }, [activeWatch, checkHealth, loadDetail, loadList]);

  const handleFilterChange = useCallback((next: ChannelListFilters) => {
    filtersRef.current = next;
    setFilters(next);
    setNotice(undefined);
    setList({
      status: "loading",
      items: [],
      nextCursor: null,
      pages: 0,
      loadingMore: false,
      stale: false,
    });
    if (isUsableHealth(healthRef.current)) {
      void loadList(next);
    }
  }, [loadList]);

  const handleMore = useCallback(async () => {
    if (disposedRef.current || !isUsableHealth(healthRef.current)) return;
    const cur = listRef.current;
    if (!cur.nextCursor || cur.loadingMore) return;
    const gen = listGenRef.current;
    const startEpoch = channelsChangeEpochRef.current;
    const signal = listReadsRef.current.signal;
    setList(prev => ({...prev, loadingMore: true}));
    const outcome = await client.listChannels(filtersRef.current, signal, cur.nextCursor, listPageLimit).catch(() => undefined);
    if (!outcome || signal.aborted || disposedRef.current || gen !== listGenRef.current) return;
    if (outcome.ok) {
      const existing = new Set(listRef.current.items.map(c => c.id));
      const appended = outcome.value.items.filter(c => !existing.has(c.id));
      const items = [...listRef.current.items, ...appended];
      const stale = noticeRef.current === "newUpdates" || channelsChangeEpochRef.current !== startEpoch;
      if (stale) setNotice("newUpdates");
      setList({
        status: items.length ? "ready" : "empty",
        items,
        nextCursor: outcome.value.nextCursor,
        pages: listRef.current.pages + 1,
        loadingMore: false,
        stale,
        observedAt: new Date().toISOString(),
      });
      return;
    }
    if (outcome.failure === "cursorInvalid") {
      setNotice("cursorReset");
      setList(prev => ({...prev, loadingMore: false}));
      await loadList(filtersRef.current);
      return;
    }
    setList(prev => ({
      ...prev,
      loadingMore: false,
      status: listFailureStatus(outcome.failure),
      stale: true,
    }));
  }, [client, listPageLimit, loadList]);

  const handleSelect = useCallback((channelKey: string | undefined) => {
    if (channelKey === undefined) {
      detailGenRef.current++;
      detailInFlightRef.current = false;
      msgGenRef.current++;
      detailReadsRef.current?.abort();
      msgReadsRef.current?.abort();
      setDetail(undefined);
      setMessages({status: "idle", items: [], loadingMore: false, hasMore: false, ended: false});
      return;
    }
    const resetMsgFilters = defaultChannelMessageFilters;
    msgFiltersRef.current = resetMsgFilters;
    setMessageFilters(resetMsgFilters);
    void loadDetail(channelKey, resetMsgFilters);
  }, [loadDetail]);

  const handleRefreshDetail = useCallback(() => {
    const cur = detailRef.current;
    if (!cur) return;
    void loadDetail(cur.channelKey, msgFiltersRef.current);
  }, [loadDetail]);

  const handleMessageFilterChange = useCallback((next: ChannelMessageFilters) => {
    msgFiltersRef.current = next;
    setMessageFilters(next);
    const cur = detailRef.current;
    if (!cur) return;
    void loadMessagesPage(cur.channelKey, next);
  }, [loadMessagesPage]);

  const handleMoreMessages = useCallback(() => {
    const curDetail = detailRef.current;
    const curMsgs = messagesRef.current;
    if (!curDetail || curMsgs.loadingMore || curMsgs.items.length === 0) return;
    const lastSeq = curMsgs.items[curMsgs.items.length - 1]!.seq;
    void loadMessagesPage(curDetail.channelKey, msgFiltersRef.current, lastSeq);
  }, [loadMessagesPage]);

  const wide = useWideLayout();
  const area = useMemo(
    () => composeChannelsArea(health, watchSnap.connection, watchSnap.streamFailure, list.status),
    [health, watchSnap.connection, watchSnap.streamFailure, list.status],
  );

  return <ChannelsObservation
    area={area}
    watch={watchSnap}
    filters={filters}
    list={list}
    notice={notice}
    detail={detail}
    messageFilters={messageFilters}
    messages={messages}
    wide={wide}
    onRefresh={handleRefresh}
    onFilterChange={handleFilterChange}
    onMore={() => void handleMore()}
    onSelect={handleSelect}
    onRefreshDetail={handleRefreshDetail}
    onMessageFilterChange={handleMessageFilterChange}
    onMoreMessages={handleMoreMessages}
    toolsError={toolsError}
  />;
}
