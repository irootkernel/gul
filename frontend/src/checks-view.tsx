import {useEffect, useRef, useState, type FormEvent, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {SplitPane} from "./components/split-pane";
import {SubTabs} from "./components/sub-tabs";
import {WorkspacePicker} from "./components/workspace-picker";
import {WorktreePicker} from "./components/worktree-picker";
import {isStrictPublicContextRef, type CorrelationClient} from "./correlation-client";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import type {ChecksClient, ChecksData, ChecksTarget, GaoriReads} from "./checks-client";
import {CheckRunStatus, ChecksDetail, ChecksObservedAt, ChecksReadNotice, ChecksState, useChecksRead, type RunSelection} from "./checks-detail";
import {ChecksWatch, checksWorktreePageSize, initialChecksWatch, type ChecksWatchState} from "./checks-watch";
import {checksCopy as copy, cockpitCopy, workflowsCopy as worktreeCopy} from "./i18n/ko";
import {object, rows, text} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import type {CockpitDeepLink} from "./read-router";
import {workspacesKey} from "./settings";
import {useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";

export function ChecksWorktrees({view, select}: {view: ChecksWatchState; select: (ref: string) => void}) {
  const {visible, selected, inventory, observations, status} = view;
  const worktrees = inventory?.rows ?? [];
  const offset = worktrees.findIndex(row => row.ref === visible[0]?.ref);
  const previous = worktrees[offset - checksWorktreePageSize];
  const next = worktrees[offset + checksWorktreePageSize];
  return <section className="checks-worktrees" data-repo-ref={inventory?.repoRef}>
    <h2>{worktreeCopy.worktrees}</h2>
    <WorktreePicker
      worktrees={visible}
      selected={selected}
      onSelect={select}
      label={worktreeCopy.worktrees}
      disabled={status !== "ready"}
      renderStatus={row => <ChecksState state={observations.get(row.ref)?.state ?? "unknown"} />}
      hasPrevious={status === "ready" && Boolean(previous)}
      hasNext={status === "ready" && Boolean(next)}
      onPrevious={() => previous && select(previous.ref)}
      onNext={() => next && select(next.ref)}
    />
  </section>;
}

function WorkspaceChecks({client, workspace, target: deepLink, correlationClient, navigate}: {
  client: ChecksClient; workspace: string; target?: CockpitDeepLink | undefined;
  correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [view, setView] = useState(initialChecksWatch);
  const watch = useRef<ChecksWatch>(undefined);
  const documentFocus = useDocumentFocus();
  const focusRef = useRef(documentFocus);
  focusRef.current = documentFocus;
  const preferredWorktreeRef = useRef(deepLink?.worktree ?? "");
  preferredWorktreeRef.current = deepLink?.worktree ?? "";
  useEffect(() => {
    const controller = new ChecksWatch(client, workspace, focusRef.current, setView, preferredWorktreeRef.current);
    watch.current = controller;
    controller.start();
    return () => {
      controller.stop();
      watch.current = undefined;
    };
  }, [client, workspace]);
  useEffect(() => {
    watch.current?.focus(documentFocus);
  }, [documentFocus]);
  useEffect(() => {
    if (deepLink?.worktree) watch.current?.setPreferredWorktree(deepLink.worktree);
  }, [deepLink?.worktree]);

  const [tab, setTab] = useState<"runs" | "stats">("runs");
  const entry = view.observations.get(view.selected);
  const snapshot = entry && "type" in entry ? entry : undefined;
  const target = {workspace, ref: view.selected};
  const retry = view.status === "unavailable" || view.status === "reattach" || view.status === "incompatible";
  const runReads = view.status === "ready" && !["empty", "missing", "disabled", "target_missing", "target_incompatible", "incompatible", "unavailable", "resync"].includes(entry?.state ?? "");
  const effectiveRunTarget = !deepLink?.worktree || view.selected === deepLink.worktree ? deepLink?.run : undefined;
  return <>
    {view.status !== "ready" && (retry
      ? <ErrorCard message={Object.hasOwn(copy.state, view.status) ? copy.state[view.status]! : copy.state.unavailable} error={view.error}>
        <button type="button" onClick={() => watch.current?.start()}>{worktreeCopy.retry}</button>
      </ErrorCard>
      : <ChecksState state={view.status} />)}
    {view.visible.length > 0 && <SplitPane
      ratio="wide"
      sidebarLabel={worktreeCopy.worktrees}
      sidebar={<ChecksWorktrees view={view} select={ref => watch.current?.select(ref)} />}
    >
      <section className="checks-panel gul-area">
        <SubTabs
          label={cockpitCopy.areas.checks.label}
          activeId={tab}
          onChange={setTab}
          items={[
            {id: "runs", label: copy.runs},
            {id: "stats", label: copy.stats},
          ]}
        />
        {tab === "stats"
          ? view.status === "ready" && <ChecksStats key={view.selected} client={client} target={target} sibling={view.selected !== view.inventory?.current} />
          : runReads ? <ChecksRuns key={view.selected} client={client} target={target} snapshot={snapshot}
              targetRunId={effectiveRunTarget} correlationClient={correlationClient} navigate={navigate} />
          : entry?.state === "empty" ? <ChecksState state="empty" />
          : snapshot && <ChecksRunList data={snapshot.state === "stale" ? snapshot.data : undefined} observedAt={snapshot.observed_at} />}
      </section>
    </SplitPane>}
  </>;
}

export function ChecksRunList({data, observedAt, select}: {data: ChecksData | undefined; observedAt: string; select?: (run: RunSelection) => void}) {
  const runs = rows(data?.runs);
  return <>
    <ChecksObservedAt value={observedAt} />
    {data && runs.length === 0 && <EmptyCard message={copy.noRuns} />}
    {typeof data?.skipped_runs === "number" && data.skipped_runs > 0 && <p role="status">{copy.skippedRuns} {data.skipped_runs}</p>}
    {runs.length > 0 && <ul className="gul-list-stack checks-records">{runs.map((run, index) => {
      const nativeId = text(run.native_id);
      const attemptId = text(run.attempt_id);
      const title = nativeId || copy.unnamedRun;
      return <li key={nativeId ? JSON.stringify([nativeId, attemptId]) : index} className="gul-card">
        <div className="gul-card-head">
          {nativeId && select
            ? <button type="button" className="gul-record-btn" onClick={() => select({nativeId, attemptId})}><UntrustedText text={title} /></button>
            : <strong className="gul-mono-id"><UntrustedText text={title} /></strong>}
          {text(run.command_id) && <span className="gul-status-pill"><UntrustedText text={text(run.command_id)} /></span>}
        </div>
        <CheckRunStatus run={run} />
      </li>;
    })}</ul>}
  </>;
}

export function ChecksRuns({client, target, snapshot, targetRunId, correlationClient, navigate}: {
  client: ChecksClient; target: ChecksTarget; snapshot?: {state: string; data: ChecksData | undefined; observed_at: string} | undefined;
  targetRunId?: string | undefined; correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [scope, setScope] = useState<NonNullable<GaoriReads["runs list"]["Scope"]>>("all");
  const [runId, setRunId] = useState("");
  const [contextRef, setContextRef] = useState("");
  const [contextRefInvalid, setContextRefInvalid] = useState(false);
  const [selected, select] = useState<RunSelection>();
  const appliedRunRef = useRef("");
  const list = useChecksRead(client, target);
  useEffect(() => {
    if (!targetRunId || appliedRunRef.current === targetRunId) return;
    appliedRunRef.current = targetRunId;
    select({nativeId: targetRunId, attemptId: ""});
  }, [targetRunId]);
  const explicit = !!(list.pending || list.error || list.result);
  const reset = () => {list.reset(); select(undefined); setContextRefInvalid(false);};
  const load = (cursor?: string) => {
    select(undefined);
    const id = scope === "standalone" ? "" : runId.trim();
    const ref = contextRef.trim();
    if (ref !== "" && !isStrictPublicContextRef(ref)) {
      setContextRefInvalid(true);
      return;
    }
    setContextRefInvalid(false);
    void list.load({
      operation: "runs list",
      cli: {
        Scope: scope,
        IncludeRunning: true,
        ...(id ? {RunID: id} : {}),
        ...(ref ? {ContextRef: ref} : {}),
        ...(cursor ? {Cursor: cursor} : {}),
      },
    });
  };
  const cursor = list.result?.page?.next_cursor;
  return <>
    <form className="checks-controls" onSubmit={event => {event.preventDefault(); load();}}>
      <label className="read-field">{copy.scope} <select className="gul-picker-select" value={scope} onChange={event => {
        const value = event.target.value;
        if (value === "all" || value === "standalone" || value === "scoped") {
          setScope(value);
          if (value === "standalone") setRunId("");
          reset();
        }
      }}>
        <option value="all">{copy.all}</option><option value="standalone">{copy.standalone}</option><option value="scoped">{copy.scoped}</option>
      </select></label>
      <label className="read-field">{copy.runId} <input value={runId} maxLength={4096} disabled={scope === "standalone"}
        onChange={event => {setRunId(event.target.value); reset();}} /></label>
      <label className="read-field checks-control-ref">{copy.contextRef} <input value={contextRef} maxLength={256}
        placeholder={copy.contextRefPlaceholder} aria-invalid={contextRefInvalid || undefined}
        onChange={event => {setContextRef(event.target.value); reset();}} /></label>
      <button type="submit" disabled={list.pending}>{copy.list}</button>
      {explicit && <button type="button" onClick={reset}>{copy.liveList}</button>}
    </form>
    {contextRefInvalid && <p className="gul-corr-filter-error" role="status" data-checks-context-filter-error="true">
      {copy.contextRefInvalid}
    </p>}
    {explicit && <ChecksReadNotice read={list} />}
    {list.error?.code === "cursor_invalid" && <button type="button" onClick={() => load()}>{copy.firstRuns}</button>}
    <ChecksRunList data={explicit ? list.result?.data : snapshot?.state === "current" || snapshot?.state === "stale" ? snapshot.data : undefined}
      observedAt={(explicit ? list.result?.observed_at : snapshot?.observed_at) ?? ""} select={select} />
    {cursor && <button type="button" onClick={() => load(cursor)}>{copy.nextRuns}</button>}
    {selected && <ChecksDetail key={JSON.stringify([selected.nativeId, selected.attemptId])}
      client={client} target={target} selection={selected} close={() => select(undefined)}
      correlationClient={correlationClient} navigate={navigate} />}
  </>;
}

function StatValue({label, value}: {label: string; value: unknown}) {
  return (typeof value === "number" || typeof value === "string") && <div><dt>{label}</dt><dd><UntrustedText text={String(value)} /></dd></div>;
}

export function ChecksStats({client, target, sibling}: {client: ChecksClient; target: ChecksTarget; sibling: boolean}) {
  const [command, setCommand] = useState("");
  const [elapsed, setElapsed] = useState("");
  const stats = useChecksRead(client, target);
  const estimate = useChecksRead(client, target);
  const id = command.trim();
  const millis = Number(elapsed);
  const validElapsed = Number.isInteger(millis) && millis >= 1 && millis <= 86400000;
  const showStats = (event: FormEvent) => {
    event.preventDefault();
    if (id && !stats.pending) void stats.load({operation: "runs stats", cli: {CommandID: id}});
  };
  const summary = stats.result?.data;
  const forecast = estimate.result?.data;
  const median = object(object(forecast?.targets)?.median);
  return <>
    <h3>{copy.workspaceStats}</h3>
    {sibling && <p>{copy.attachedStats}</p>}
    <form className="checks-controls" onSubmit={showStats}>
      <label className="read-field">{copy.command} <input value={command} onChange={event => {
        setCommand(event.target.value); stats.reset(); estimate.reset();
      }} /></label>
      <button type="submit" disabled={!id || stats.pending}>{copy.readStats}</button>
    </form>
    <ChecksReadNotice read={stats} />
    {summary && <>
      <dl className="checks-fields gul-kv-dl">
        <StatValue label={copy.availability} value={summary.availability} />
        <StatValue label={copy.samples} value={summary.observed_terminal_count} />
      </dl>
      <ul className="gul-list-stack checks-records">{rows(summary.recurring_failures).map((failure, index) => <li key={index} className="gul-card">
        <UntrustedText text={text(failure.signature)} />
        <dl className="checks-fields gul-kv-dl"><StatValue label={copy.failureRuns} value={failure.run_count} /></dl>
      </li>)}</ul>
    </>}
    <div className="checks-controls">
      <label className="read-field">{copy.elapsed} <input type="number" min="1" max="86400000" step="1" value={elapsed}
        onChange={event => {setElapsed(event.target.value); estimate.reset();}} /></label>
      <button type="button" disabled={!id || !validElapsed || estimate.pending} onClick={() => {
        if (id && validElapsed && !estimate.pending) void estimate.load({operation: "runs estimate", cli: {CommandID: id, ElapsedMillis: millis}});
      }}>{copy.estimate}</button>
    </div>
    <ChecksReadNotice read={estimate} />
    {forecast && <dl className="checks-fields">
      <StatValue label={copy.availability} value={forecast.availability} />
      <StatValue label={copy.successSamples} value={forecast.successful_sample_count} />
      <StatValue label={copy.medianRemaining} value={median?.target_reached === true ? copy.targetReached : median?.remaining_ms} />
    </dl>}
  </>;
}

export function ChecksView({clients, client, workspace, target, navigate, onWorkspaceChange}: {
  clients: ReadClients; client: ChecksClient; workspace: string | undefined;
  target?: CockpitDeepLink | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  onWorkspaceChange: (value: string) => void;
}) {
  const wide = useWideLayout();
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: false});
  const choices = workspaces.data?.workspaces.filter(row => !row.hidden) ?? [];
  const known = choices.some(row => row.workspaceId === workspace);
  const selected = known ? workspace : workspace ? undefined : choices[0]?.workspaceId;
  const tools = useToolHealth(clients, "gaori", selected);
  const row = tools.data?.tools.find(tool => tool.toolId === "gaori");
  let state: string | undefined;
  if (tools.isError || !tools.isPending && !row) state = "unavailable";
  else if (row?.registration?.enabled === false) state = "disabled";
  else if (row?.health === "absent" || row?.health === "unregistered") state = "missing";
  else if (row && row.health !== "compatible" && row.health !== "registered") state = row.health;
  const blocked = state !== undefined && state !== "busy" && state !== "target_incompatible";

  return <section className="gul-area gul-card" data-checks-layout={wide ? "wide" : "narrow"}>
    <PageHeader kicker="Gul v0.2" title={cockpitCopy.areas.checks.label} />
    <WorkspacePicker
      workspaces={choices}
      value={selected ?? ""}
      onChange={onWorkspaceChange}
      label={worktreeCopy.workspace}
      placeholder={worktreeCopy.chooseWorkspace}
      disabled={workspaces.isPending}
    />
    {(workspaces.isPending || tools.isPending) && <ChecksState state="loading" />}
    {workspace && workspaces.isSuccess && !known && <ChecksState state="reattach" />}
    {!workspace && workspaces.isSuccess && choices.length === 0 && <EmptyCard message={copy.noWorkspaces} />}
    {state && (tools.isError
      ? <ErrorCard message={Object.hasOwn(copy.state, state) ? copy.state[state]! : copy.state.unavailable} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />
      : <ChecksState state={state} />)}
    {workspaces.isError && <ErrorCard message={copy.state.unavailable} error={extractConnectErrorMetadata(workspaces.error, "gul.v2.WorkspaceService/List")} />}
    {(blocked || workspaces.isError) && <div className="gul-toolbar"><button type="button" onClick={() => {void tools.refetch(); void workspaces.refetch();}}>{worktreeCopy.retry}</button></div>}
    {selected && !blocked && !tools.isPending && <WorkspaceChecks key={selected} workspace={selected} client={client}
      target={target} correlationClient={clients.correlation} navigate={navigate} />}
  </section>;
}
