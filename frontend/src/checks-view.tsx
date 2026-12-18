import {useEffect, useRef, useState, type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import type {ChecksClient, ChecksData, ChecksTarget, GaoriReads} from "./checks-client";
import {CheckRunStatus, ChecksDetail, ChecksObservedAt, ChecksReadNotice, ChecksState, useChecksRead, type RunSelection} from "./checks-detail";
import {ChecksWatch, checksWorktreePageSize, initialChecksWatch, type ChecksWatchState} from "./checks-watch";
import {checksCopy as copy, cockpitCopy, workflowsCopy as worktreeCopy} from "./i18n/ko";
import {object, rows, text, type CockpitFocus} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {workspacesKey} from "./settings";
import {useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";

function documentFocus(): CockpitFocus {
  return document.visibilityState !== "visible" ? "hidden" : document.hasFocus() ? "focused" : "visible";
}

export function ChecksWorktrees({view, select}: {view: ChecksWatchState; select: (ref: string) => void}) {
  const {visible, selected, inventory, observations, status} = view;
  const worktrees = inventory?.rows ?? [];
  const offset = worktrees.findIndex(row => row.ref === visible[0]?.ref);
  const previous = worktrees[offset - checksWorktreePageSize];
  const next = worktrees[offset + checksWorktreePageSize];
  return <section className="checks-worktrees" data-repo-ref={inventory?.repoRef}>
    <h2>{worktreeCopy.worktrees}</h2>
    <ul aria-label={worktreeCopy.worktrees} className="workflows-worktrees">{visible.map(row => {
      const observation = observations.get(row.ref);
      return <li key={row.ref}>
        <button type="button" aria-pressed={row.ref === selected} disabled={status !== "ready"} onClick={() => select(row.ref)}>
          <strong><UntrustedText text={row.branch || row.head.slice(0, 12) || worktreeCopy.unnamed} /></strong>
          {row.primary && <span>{worktreeCopy.primary}</span>}{row.detached && <span>{worktreeCopy.detached}</span>}
        </button>
        <ChecksState state={observation?.state ?? "unknown"} />
      </li>;
    })}</ul>
    {worktrees.length > checksWorktreePageSize && <div className="checks-controls">
      <button type="button" disabled={!previous || status !== "ready"} onClick={() => previous && select(previous.ref)}>{worktreeCopy.previousPage}</button>
      <button type="button" disabled={!next || status !== "ready"} onClick={() => next && select(next.ref)}>{worktreeCopy.nextPage}</button>
    </div>}
  </section>;
}

function WorkspaceChecks({client, workspace}: {client: ChecksClient; workspace: string}) {
  const [view, setView] = useState(initialChecksWatch);
  const watch = useRef<ChecksWatch>(undefined);
  useEffect(() => {
    const controller = new ChecksWatch(client, workspace, documentFocus(), setView);
    watch.current = controller;
    const onFocus = () => controller.focus(documentFocus());
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onFocus);
    document.addEventListener("visibilitychange", onFocus);
    controller.start();
    return () => {
      controller.stop();
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onFocus);
      document.removeEventListener("visibilitychange", onFocus);
    };
  }, [client, workspace]);

  const [tab, setTab] = useState<"runs" | "stats">("runs");
  const entry = view.observations.get(view.selected);
  const snapshot = entry && "type" in entry ? entry : undefined;
  const target = {workspace, ref: view.selected};
  const retry = view.status === "unavailable" || view.status === "reattach" || view.status === "incompatible";
  const runReads = view.status === "ready" && !["empty", "missing", "disabled", "target_missing", "target_incompatible", "incompatible", "unavailable", "resync"].includes(entry?.state ?? "");
  return <>
    {view.status !== "ready" && (retry
      ? <ErrorCard message={Object.hasOwn(copy.state, view.status) ? copy.state[view.status]! : copy.state.unavailable} error={view.error}>
        <button type="button" onClick={() => watch.current?.start()}>{worktreeCopy.retry}</button>
      </ErrorCard>
      : <ChecksState state={view.status} />)}
    {view.visible.length > 0 && <div className="checks-layout">
      <ChecksWorktrees view={view} select={ref => watch.current?.select(ref)} />
      <section className="checks-panel">
        <div className="checks-controls">
          <button type="button" aria-pressed={tab === "runs"} onClick={() => setTab("runs")}>{copy.runs}</button>
          <button type="button" aria-pressed={tab === "stats"} onClick={() => setTab("stats")}>{copy.stats}</button>
        </div>
        {tab === "stats"
          ? view.status === "ready" && <ChecksStats key={view.selected} client={client} target={target} sibling={view.selected !== view.inventory?.current} />
          : runReads ? <ChecksRuns key={view.selected} client={client} target={target} snapshot={snapshot} />
          : entry?.state === "empty" ? <ChecksState state="empty" />
          : snapshot && <ChecksRunList data={snapshot.state === "stale" ? snapshot.data : undefined} observedAt={snapshot.observed_at} />}
      </section>
    </div>}
  </>;
}

export function ChecksRunList({data, observedAt, select}: {data: ChecksData | undefined; observedAt: string; select?: (run: RunSelection) => void}) {
  const runs = rows(data?.runs);
  return <>
    <ChecksObservedAt value={observedAt} />
    {data && runs.length === 0 && <p role="status">{copy.noRuns}</p>}
    {typeof data?.skipped_runs === "number" && data.skipped_runs > 0 && <p role="status">{copy.skippedRuns} {data.skipped_runs}</p>}
    {runs.length > 0 && <ul className="checks-records">{runs.map((run, index) => {
      const nativeId = text(run.native_id);
      const attemptId = text(run.attempt_id);
      const title = nativeId || copy.unnamedRun;
      return <li key={nativeId ? JSON.stringify([nativeId, attemptId]) : index}>
        {nativeId && select
          ? <button type="button" onClick={() => select({nativeId, attemptId})}><UntrustedText text={title} /></button>
          : <UntrustedText text={title} />}
        {text(run.command_id) && <UntrustedText text={text(run.command_id)} />}
        <CheckRunStatus run={run} />
      </li>;
    })}</ul>}
  </>;
}

export function ChecksRuns({client, target, snapshot}: {
  client: ChecksClient; target: ChecksTarget; snapshot?: {state: string; data: ChecksData | undefined; observed_at: string} | undefined;
}) {
  const [scope, setScope] = useState<NonNullable<GaoriReads["runs list"]["Scope"]>>("all");
  const [runId, setRunId] = useState("");
  const [selected, select] = useState<RunSelection>();
  const list = useChecksRead(client, target);
  const explicit = !!(list.pending || list.error || list.result);
  const reset = () => {list.reset(); select(undefined);};
  const load = (cursor?: string) => {
    select(undefined);
    const id = scope === "standalone" ? "" : runId.trim();
    void list.load({operation: "runs list", cli: {Scope: scope, IncludeRunning: true, ...(id ? {RunID: id} : {}), ...(cursor ? {Cursor: cursor} : {})}});
  };
  const cursor = list.result?.page?.next_cursor;
  return <>
    <form className="checks-controls" onSubmit={event => {event.preventDefault(); load();}}>
      <label>{copy.scope} <select value={scope} onChange={event => {
        const value = event.target.value;
        if (value === "all" || value === "standalone" || value === "scoped") {
          setScope(value);
          if (value === "standalone") setRunId("");
          reset();
        }
      }}>
        <option value="all">{copy.all}</option><option value="standalone">{copy.standalone}</option><option value="scoped">{copy.scoped}</option>
      </select></label>
      <label>{copy.runId} <input value={runId} maxLength={4096} disabled={scope === "standalone"}
        onChange={event => {setRunId(event.target.value); reset();}} /></label>
      <button type="submit" disabled={list.pending}>{copy.list}</button>
      {explicit && <button type="button" onClick={reset}>{copy.liveList}</button>}
    </form>
    {explicit && <ChecksReadNotice read={list} />}
    {list.error?.code === "cursor_invalid" && <button type="button" onClick={() => load()}>{copy.firstRuns}</button>}
    <ChecksRunList data={explicit ? list.result?.data : snapshot?.state === "current" || snapshot?.state === "stale" ? snapshot.data : undefined}
      observedAt={(explicit ? list.result?.observed_at : snapshot?.observed_at) ?? ""} select={select} />
    {cursor && <button type="button" onClick={() => load(cursor)}>{copy.nextRuns}</button>}
    {selected && <ChecksDetail key={JSON.stringify([selected.nativeId, selected.attemptId])}
      client={client} target={target} selection={selected} close={() => select(undefined)} />}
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
      <label>{copy.command} <input value={command} onChange={event => {
        setCommand(event.target.value); stats.reset(); estimate.reset();
      }} /></label>
      <button type="submit" disabled={!id || stats.pending}>{copy.readStats}</button>
    </form>
    <ChecksReadNotice read={stats} />
    {summary && <>
      <dl className="checks-fields">
        <StatValue label={copy.availability} value={summary.availability} />
        <StatValue label={copy.samples} value={summary.observed_terminal_count} />
      </dl>
      <ul className="checks-records">{rows(summary.recurring_failures).map((failure, index) => <li key={index}>
        <UntrustedText text={text(failure.signature)} />
        <dl className="checks-fields"><StatValue label={copy.failureRuns} value={failure.run_count} /></dl>
      </li>)}</ul>
    </>}
    <div className="checks-controls">
      <label>{copy.elapsed} <input type="number" min="1" max="86400000" step="1" value={elapsed}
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

export function ChecksView({clients, client, workspace, onWorkspaceChange}: {
  clients: ReadClients; client: ChecksClient; workspace: string | undefined; onWorkspaceChange: (value: string) => void;
}) {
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

  return <section className="read-form-card">
    <h1>{cockpitCopy.areas.checks.label}</h1>
    <label>{worktreeCopy.workspace} <select value={selected ?? ""} onChange={event => onWorkspaceChange(event.target.value)}>
      <option value="" disabled>{worktreeCopy.chooseWorkspace}</option>
      {choices.map(choice => <option key={choice.workspaceId} value={choice.workspaceId}>{choice.displayName || worktreeCopy.workspace}</option>)}
    </select></label>
    {(workspaces.isPending || tools.isPending) && <ChecksState state="loading" />}
    {workspace && workspaces.isSuccess && !known && <ChecksState state="reattach" />}
    {!workspace && workspaces.isSuccess && choices.length === 0 && <p role="status">{copy.noWorkspaces}</p>}
    {state && (tools.isError
      ? <ErrorCard message={Object.hasOwn(copy.state, state) ? copy.state[state]! : copy.state.unavailable} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />
      : <ChecksState state={state} />)}
    {workspaces.isError && <ErrorCard message={copy.state.unavailable} error={extractConnectErrorMetadata(workspaces.error, "gul.v2.WorkspaceService/List")} />}
    {(blocked || workspaces.isError) && <button type="button" onClick={() => {void tools.refetch(); void workspaces.refetch();}}>{worktreeCopy.retry}</button>}
    {selected && !blocked && !tools.isPending && <WorkspaceChecks key={selected} workspace={selected} client={client} />}
  </section>;
}
