import {useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode} from "react";
import {useQuery} from "@tanstack/react-query";
import {ObservedAt, ResyncNotice} from "./cockpit-observation";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {reviewsCopy as copy, workflowsCopy} from "./i18n/ko";
import type {CockpitFocus} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import type {ContentSelector, ReviewsClient} from "./reviews-client";
import {composeReviewsArea, reviewsAttr, reviewsHealth, type AreaState, type ReviewsHealth, type WorkspaceChoice} from "./reviews-model";
import {ReviewsRunPanel, RunRowView} from "./reviews-run-panel";
import {initialReviews, ReviewsWatch, type ReviewsState} from "./reviews-watch";
import {workspacesKey} from "./settings";
import {toolHealthState, useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";
import {isRepoRef, useWorkspaceRefs, type WorkspaceRefs} from "./workspace-refs";

const healthInterval = 10_000;
const wideQuery = "(min-width: 900px)";

function focus(): CockpitFocus {
  return document.visibilityState !== "visible" ? "hidden" : document.hasFocus() ? "focused" : "visible";
}

function subscribeWide(update: () => void) {
  const media = window.matchMedia(wideQuery);
  media.addEventListener("change", update);
  return () => media.removeEventListener("change", update);
}
const hasMedia = () => typeof window !== "undefined" && typeof window.matchMedia === "function";
const wideSnapshot = () => hasMedia() && window.matchMedia(wideQuery).matches;
const noSubscription = () => () => {};

export type WorkspaceOption = {workspaceId: string; displayName: string};

/** The Workspace selector. Its value is set through the ref, so no attribute carries an ID. */
export function WorkspaceSelect({choices, selected, onChange}: {
  choices: readonly WorkspaceOption[]; selected: string | undefined; onChange: (workspace: string) => void;
}) {
  const index = choices.findIndex(choice => choice.workspaceId === selected) + 1;
  return <label className="reviews-workspace">{workflowsCopy.workspace}{" "}
    <select ref={element => { if (element) element.selectedIndex = index; }}
      onChange={event => {
        const choice = choices[event.currentTarget.selectedIndex - 1];
        if (choice) onChange(choice.workspaceId);
      }}>
      <option disabled>{workflowsCopy.chooseWorkspace}</option>
      {choices.map((choice, i) => <option key={`${i}:${choice.workspaceId}`}>
        <UntrustedText plain text={choice.displayName || workflowsCopy.workspace} />
      </option>)}
    </select>
  </label>;
}

export type ReviewsObservationProps = {
  area: AreaState; state: ReviewsState; mapping: WorkspaceRefs | undefined; wide: boolean; selector: ReactNode;
  workspacesError?: ObservedErrorMetadata | undefined;
  toolsError?: ObservedErrorMetadata | undefined;
  onRefresh?: (() => void) | undefined; onRetryWorkspaces?: (() => void) | undefined;
  /** The clicked row, so a duplicate run_id keeps the panel under that row. */
  selectedIndex?: number | undefined; onSelect: (run: string | undefined, index?: number) => void;
  onMoreRuns: () => void; onMoreFindings: () => void; onRead: (selector: ContentSelector) => void;
  onContinue: () => void; onCloseContent: () => void;
};

const runsStopped = (area: AreaState) => area !== "live" && area !== "empty" && area !== "unavailable" && area !== "busy" &&
  area !== "targetMissing" && area !== "targetIncompatible";
const errorArea = (area: AreaState) =>
  area === "workspacesError" || area === "outOfScope" || area === "unavailable" || area === "denied" ||
  area === "incompatible" || area === "busy" || area === "targetMissing" || area === "targetIncompatible";
const listNotice = (state: ReviewsState) => state.notice !== undefined && state.notice !== "busy" ? state.notice : undefined;

/** The Reviews area for one state; every tool string is plain text. */
export function ReviewsObservation(props: ReviewsObservationProps) {
  const {area, state, mapping, wide, selector, onRefresh, onRetryWorkspaces, onSelect} = props;
  const local = state.localIngress === true;
  const cadence = state.cadenceUntil !== undefined;
  const runs = state.runs;
  const rows = [...runs.rows, ...runs.extra];
  const omitted = runs.omitted + runs.extraOmitted;
  const stale = runs.stale || state.connection === "outage" || state.connection === "waiting";
  const panel = state.panel && <ReviewsRunPanel panel={state.panel} content={state.content} local={local} mapping={mapping} cadence={cadence}
    onClose={() => onSelect(undefined)} onMoreFindings={props.onMoreFindings} onRead={props.onRead} onContinue={props.onContinue}
    onCloseContent={props.onCloseContent} />;
  const selected = state.panel?.run;
  const clicked = props.selectedIndex;
  const at = selected === undefined ? -1
    : clicked !== undefined && rows[clicked]?.run_id === selected ? clicked : rows.findIndex(row => row.run_id === selected);
  const listed = at >= 0;
  const notice = listNotice(state);
  return <section className="read-form-card reviews-area" data-reviews-state={reviewsAttr("area", area)}
    data-reviews-layout={reviewsAttr("layout", wide ? "wide" : "narrow")} data-reviews-local={reviewsAttr("local", local ? "true" : "false")}>
    <header className="reviews-head">
      <h1>{copy.title}</h1>
      {selector}
      {onRefresh && <button type="button" onClick={onRefresh}>{copy.refresh}</button>}
      <span className="reviews-connection" data-reviews-connection={reviewsAttr("connection", state.connection)}>{copy.connection[state.connection]}</span>
    </header>
    <div aria-live="polite" className="reviews-banner">
      {area !== "live" && (errorArea(area)
        ? <div data-reviews-area={reviewsAttr("area", area)}>
            <ErrorCard
              message={copy.state[area]}
              error={area === "workspacesError" ? props.workspacesError : area === "unavailable" && props.toolsError ? props.toolsError : state.error}
              className="read-banner"
            >
              {area === "workspacesError" && onRetryWorkspaces &&
                <button type="button" onClick={onRetryWorkspaces}>{copy.retry}</button>}
            </ErrorCard>
          </div>
        : <p className="read-banner" role="status" data-reviews-area={reviewsAttr("area", area)}>{copy.state[area]}</p>)}
      <ResyncNotice resyncing={state.resyncing} resyncedAt={state.resyncedAt} />
      {state.notice === "busy" && <p className="reviews-notice" data-reviews-notice={reviewsAttr("notice", "busy")}>{copy.notices.busy}</p>}
      {area === "live" && state.notice === "pageUnavailable" && state.error &&
        <ErrorCard message={copy.notices.pageUnavailable} error={state.error} className="read-banner" />}
    </div>
    {!runsStopped(area) && <div className="reviews-split">
      <section className="reviews-section reviews-runs" aria-label={copy.runs}
        data-reviews-section-state={reviewsAttr("section", stale ? "stale" : rows.length > 0 ? "live" : runs.loaded ? "empty" : "unavailable")}>
        <h2>{copy.runs}</h2>
        {selected !== undefined && !listed && !wide && panel}
        <ol className="reviews-list">{rows.map((row, index) => <RunRowView key={`${index}:${row.run_id}`} row={row} mapping={mapping}
          selected={index === at} onSelect={run => onSelect(run, index)}>{!wide && index === at && panel}</RunRowView>)}</ol>
        {omitted > 0 && <p className="reviews-notice">{copy.notices.omittedBefore}{String(omitted)}{copy.notices.omittedAfter}</p>}
        {runs.loaded && !runs.noMore && !runs.limit && rows.length > 0 &&
          <button type="button" disabled={cadence} onClick={props.onMoreRuns}>{copy.more}</button>}
        {notice && <p className="reviews-notice" data-reviews-notice={reviewsAttr("notice", notice)}>{copy.notices[notice]}</p>}
        <ObservedAt value={runs.observedAt} stale={stale} />
      </section>
      {wide && panel && <div className="reviews-wide-panel">{panel}</div>}
    </div>}
  </section>;
}

const choicesOf = (data: {workspaces: readonly {workspaceId: string; displayName: string; hidden: boolean}[]} | undefined) =>
  data?.workspaces.filter(row => !row.hidden).map(row => ({workspaceId: row.workspaceId, displayName: row.displayName})) ?? [];

/** The Reviews area: one Workspace at a time (T4-D1). */
export function ReviewsView({clients, workspace, onWorkspaceChange}: {
  clients: ReadClients; workspace: string | undefined; onWorkspaceChange: (value: string) => void;
}) {
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: false,
    refetchOnWindowFocus: false, refetchOnReconnect: false});
  const choices = useMemo(() => choicesOf(workspaces.data), [workspaces.data]);
  const selected = workspace ? choices.find(row => row.workspaceId === workspace)?.workspaceId : choices[0]?.workspaceId;
  const wide = useSyncExternalStore(hasMedia() ? subscribeWide : noSubscription, wideSnapshot, () => false);
  const selector = <WorkspaceSelect choices={choices} selected={selected} onChange={onWorkspaceChange} />;
  let choice: WorkspaceChoice = "selected";
  if (workspaces.isError) choice = "error";
  else if (workspaces.isPending) choice = "pending";
  else if (!selected) choice = workspace ? "unknown" : "none";
  if (choice === "selected" && selected) {
    return <WorkspaceReviews key={selected} clients={clients} client={clients.reviews!} workspace={selected} selector={selector} wide={wide} />;
  }
  const area = composeReviewsArea(choice, "loading", {connection: "idle", incompatible: false, sawFrame: false, empty: false});
  const workspacesError = workspaces.isError
    ? extractConnectErrorMetadata(workspaces.error, "workspaces.list")
    : undefined;
  return <ReviewsObservation area={area} state={initialReviews} mapping={undefined} wide={wide} selector={selector}
    workspacesError={workspacesError}
    onRetryWorkspaces={() => void workspaces.refetch()} onSelect={() => {}} onMoreRuns={() => {}} onMoreFindings={() => {}}
    onRead={() => {}} onContinue={() => {}} onCloseContent={() => {}} />;
}

/** Health for one Workspace, with the unscoped fallback for outOfScope (T4-D11). */
function useReviewsHealth(clients: ReadClients, workspace: string) {
  const scoped = useToolHealth(clients, "mulgae", workspace, {manual: true});
  const scopedState = toolHealthState(scoped, "mulgae");
  const missing = scopedState === "remoteHidden" && !scoped.isError;
  // Manual like useToolHealth; fetched only while the scoped row is missing.
  const unscoped = useQuery({
    queryKey: ["manual-settings-tools", "mulgae", undefined],
    queryFn: ({signal}) => clients.settings.listTools({toolId: "mulgae"}, {signal}),
    enabled: false, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false, networkMode: "always", staleTime: 0,
  });
  const scopedUpdatedAt = Math.max(scoped.dataUpdatedAt, scoped.errorUpdatedAt);
  const unscopedUpdatedAt = Math.max(unscoped.dataUpdatedAt, unscoped.errorUpdatedAt);
  const {refetch: refetchUnscoped} = unscoped;
  useEffect(() => {
    if (missing) void refetchUnscoped();
  }, [missing, scopedUpdatedAt, refetchUnscoped]);
  let health: ReviewsHealth = scopedState;
  const fetched = missing && !unscoped.isFetching &&
    (unscoped.isSuccess || unscoped.isError) && unscopedUpdatedAt >= scoped.dataUpdatedAt;
  const unscopedFailed = fetched && unscoped.isError;
  if (missing) {
    health = !fetched
      ? "loading"
      : reviewsHealth(scopedState, unscoped.isSuccess && unscoped.data.tools.some(tool => tool.toolId === "mulgae"), unscoped.isError);
  }
  const healthError = scoped.isError ? scoped.error : (unscopedFailed ? unscoped.error : undefined);
  const watchHealth = (unscopedFailed ? "remoteHidden" : health) as ReviewsHealth;
  const generationKey = `${scoped.dataUpdatedAt}:${scoped.errorUpdatedAt}:${unscoped.dataUpdatedAt}:${unscoped.errorUpdatedAt}:${watchHealth}`;
  const generationRef = useRef({key: "", value: 0});
  if (generationRef.current.key !== generationKey) {
    generationRef.current = {key: generationKey, value: generationRef.current.value + 1};
  }
  return {
    health,
    healthError,
    watchHealth,
    unscopedFailed,
    generation: generationRef.current.value,
    refetch: scoped.refetch,
  };
}

function WorkspaceReviews({clients, client, workspace, selector, wide}: {
  clients: ReadClients; client: ReviewsClient; workspace: string; selector: ReactNode; wide: boolean;
}) {
  const queue = clients.cockpitQueue!;
  const {health, healthError, watchHealth, unscopedFailed, generation, refetch} = useReviewsHealth(clients, workspace);
  const [state, setState] = useState<ReviewsState>(initialReviews);
  const [clicked, setClicked] = useState<number>();
  const lastHealth = useRef(Number.NEGATIVE_INFINITY);
  const checkHealth = useCallback(() => {
    const now = Date.now();
    if (now - lastHealth.current < healthInterval) return;
    lastHealth.current = now;
    void refetch();
  }, [refetch]);
  const watch = useRef<ReviewsWatch>(undefined);
  watch.current ??= new ReviewsWatch({client, queue, focus, checkHealth, update: setState});
  useEffect(() => {
    const current = watch.current!;
    current.setWorkspace(workspace);
    const visibility = () => current.visibility(document.visibilityState === "visible");
    const focused = () => current.focusChanged();
    document.addEventListener("visibilitychange", visibility);
    window.addEventListener("focus", focused);
    window.addEventListener("blur", focused);
    return () => {
      document.removeEventListener("visibilitychange", visibility);
      window.removeEventListener("focus", focused);
      window.removeEventListener("blur", focused);
      current.dispose();
    };
  }, [workspace]);
  useEffect(() => { watch.current!.setHealth(watchHealth, generation); }, [watchHealth, generation]);

  const repoRefs = useMemo(() => {
    const refs = new Set<string>();
    const add = (list: readonly string[]) => { for (const ref of list) if (isRepoRef(ref)) refs.add(ref); };
    for (const row of [...state.runs.rows, ...state.runs.extra]) add(row.context_refs);
    if (state.panel?.status) add(state.panel.status.context_refs);
    if (state.panel?.inspection) add(state.panel.inspection.context_refs);
    return [...refs].sort();
  }, [state.runs.rows, state.runs.extra, state.panel?.status, state.panel?.inspection]);
  const mappingQuery = useWorkspaceRefs(clients, repoRefs);
  const mapping = mappingQuery.isSuccess ? mappingQuery.data : undefined;
  const {refetch: refetchRefs} = mappingQuery;
  const refresh = useCallback(() => {
    lastHealth.current = Date.now();
    void refetch();
    void refetchRefs();
    watch.current!.refresh();
  }, [refetch, refetchRefs]);
  const toolsError = healthError !== undefined
    ? extractConnectErrorMetadata(healthError, "gul.v2.SettingsService/ListTools")
    : undefined;
  const area = composeReviewsArea("selected", health, {
    connection: unscopedFailed ? "idle" : state.connection,
    failure: state.failure,
    target: state.target,
    incompatible: state.incompatible,
    sawFrame: health === "unavailable" && toolsError ? false : state.sawFrame,
    empty: state.runs.rows.length === 0,
  });
  const current = watch.current;
  return <ReviewsObservation area={area} state={state} mapping={mapping} toolsError={toolsError} wide={wide} selector={selector} onRefresh={refresh}
    selectedIndex={clicked} onSelect={(run, index) => { setClicked(run === undefined ? undefined : index); current.select(run); }} onMoreRuns={() => void current.moreRuns()} onMoreFindings={() => void current.moreFindings()}
    onRead={selector => void current.readContent(selector)} onContinue={() => void current.continueContent()}
    onCloseContent={() => current.closeContent()} />;
}
