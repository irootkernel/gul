import {useEffect, useRef, useState, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {SplitPane} from "./components/split-pane";
import {Timestamp} from "./components/timestamp";
import {WorkspacePicker} from "./components/workspace-picker";
import {WorktreePicker} from "./components/worktree-picker";
import type {CorrelationClient} from "./correlation-client";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import {cockpitCopy, workflowsCopy as copy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import type {CockpitDeepLink} from "./read-router";
import {workspacesKey} from "./settings";
import {useToolHealth} from "./tool-health";
import type {Worktree, WorkflowsClient} from "./workflows-client";
import {WorkflowDetail, workflowError} from "./workflows-detail";
import {initialWatchState, WorkflowWatch, worktreePageSize, type WorkflowObservation} from "./workflows-watch";

export function WorktreeBadge({observation}: {observation?: WorkflowObservation | undefined}) {
  const state = observation?.state ?? "unknown";
  const label = observation && "code" in observation ? workflowError(observation.code) : undefined;
  return <span className="gul-status-pill workflows-badge" data-worktree-state={state}>{label ?? (Object.hasOwn(copy.state, state) ? copy.state[state] : copy.state.unknown)}
    {state === "stale" && observation && "observedAt" in observation && observation.observedAt &&
      <>{label && <> · {copy.state.stale}</>} · <Timestamp value={observation.observedAt} mode="utc" /></>}
  </span>;
}

export function WorktreeRows({visible, selected, observations, enabled, select, hasPrevious = false, hasNext = false, onPrevious, onNext}: {
  visible: Worktree[]; selected: string; observations: ReadonlyMap<string, WorkflowObservation>; enabled: boolean; select: (ref: string) => void;
  hasPrevious?: boolean; hasNext?: boolean; onPrevious?: () => void; onNext?: () => void;
}) {
  return <WorktreePicker
    worktrees={visible}
    selected={selected}
    onSelect={select}
    label={copy.worktrees}
    disabled={!enabled}
    renderStatus={row => <WorktreeBadge observation={observations.get(row.ref)} />}
    hasPrevious={hasPrevious}
    hasNext={hasNext}
    onPrevious={onPrevious}
    onNext={onNext}
  />;
}

function WorkspaceWorkflows({client, workspace, target: deepLink, correlationClient, navigate}: {
  client: WorkflowsClient; workspace: string; target?: CockpitDeepLink | undefined;
  correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [view, setView] = useState(initialWatchState);
  const watch = useRef<WorkflowWatch>(undefined);
  const documentFocus = useDocumentFocus();
  const focusRef = useRef(documentFocus);
  focusRef.current = documentFocus;
  const preferredWorktreeRef = useRef(deepLink?.worktree ?? "");
  preferredWorktreeRef.current = deepLink?.worktree ?? "";
  useEffect(() => {
    const controller = new WorkflowWatch(client, workspace, focusRef.current, setView, preferredWorktreeRef.current);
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
  const entry = view.observations.get(view.selected);
  const snapshot = entry && "type" in entry ? entry : undefined;
  const ready = view.status === "ready";
  const target = ready && view.selected && view.inventory ? {inventory: view.inventory, ref: view.selected} : undefined;
  const inventory = view.inventory?.rows ?? [];
  const offset = view.visible[0] ? inventory.findIndex(row => row.ref === view.visible[0]?.ref) : 0;
  const previous = inventory[offset - worktreePageSize];
  const next = inventory[offset + worktreePageSize];
  const state = view.status === "ready" ? undefined : view.status === "resync" ? copy.state.resync : copy[view.status];
  const retry = view.status === "unavailable" || view.status === "reattach" || view.status === "incompatible";
  const effectiveSessionTarget = !deepLink?.worktree || view.selected === deepLink.worktree ? deepLink?.session : undefined;
  return <>
    {state && (retry
      ? <ErrorCard message={state} error={view.error}><button type="button" onClick={() => watch.current?.start()}>{copy.retry}</button></ErrorCard>
      : <p className="read-banner" role="status">{state}</p>)}
    {view.visible.length > 0 && <SplitPane
      ratio="wide"
      sidebarLabel={copy.worktrees}
      sidebar={<section>
        <h2>{copy.worktrees}</h2>
        <WorktreeRows
          visible={view.visible}
          selected={view.selected}
          observations={view.observations}
          enabled={ready}
          select={ref => watch.current?.select(ref)}
          hasPrevious={ready && Boolean(previous)}
          hasNext={ready && Boolean(next)}
          onPrevious={() => previous && watch.current?.select(previous.ref)}
          onNext={() => next && watch.current?.select(next.ref)}
        />
      </section>}
    >
      <WorkflowDetail key={view.selected} client={client} target={target} snapshot={snapshot}
        targetSessionId={effectiveSessionTarget} correlationClient={correlationClient} navigate={navigate} />
    </SplitPane>}
  </>;
}

export function WorkflowsView({clients, client, workspace, target, navigate, onWorkspaceChange}: {
  clients: ReadClients; client: WorkflowsClient; workspace: string | undefined;
  target?: CockpitDeepLink | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  onWorkspaceChange: (value: string) => void;
}) {
  const wide = useWideLayout();
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: false});
  const tools = useToolHealth(clients, "podway");
  const health = tools.data?.tools.find(tool => tool.toolId === "podway")?.health;
  const toolState = health === "absent" || health === "unregistered" || health === "incompatible" || health === "unavailable" ? copy[health] :
    tools.isError || !tools.isPending && !health ? copy.unavailable : undefined;
  const choices = workspaces.data?.workspaces.filter(row => !row.hidden) ?? [];
  const known = choices.some(row => row.workspaceId === workspace);
  const selected = known ? workspace ?? "" : workspace ? "" : choices[0]?.workspaceId ?? "";
  return <section className="gul-area gul-card" data-workflows-layout={wide ? "wide" : "narrow"}>
    <PageHeader kicker="Gul v0.2" title={cockpitCopy.areas.workflows.label} />
    <WorkspacePicker
      workspaces={choices}
      value={selected}
      onChange={onWorkspaceChange}
      label={copy.workspace}
      placeholder={copy.chooseWorkspace}
      disabled={workspaces.isPending}
    />
    {(workspaces.isPending || tools.isPending) && <p role="status">{copy.loading}</p>}
    {workspaces.isError && <ErrorCard message={copy.unavailable} error={extractConnectErrorMetadata(workspaces.error, "gul.v2.WorkspaceService/List")} />}
    {workspace && workspaces.isSuccess && !known && <p className="read-banner" role="status">{copy.reattach}</p>}
    {!workspace && workspaces.isSuccess && choices.length === 0 && <EmptyCard message={copy.none} />}
    {toolState && (tools.isError
      ? <ErrorCard message={toolState} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />
      : <p className="read-banner" role="status">{toolState}</p>)}
    {(toolState || workspaces.isError) && <div className="gul-toolbar"><button type="button" onClick={() => {void tools.refetch(); void workspaces.refetch();}}>{copy.retry}</button></div>}
    {selected && !toolState && !tools.isPending && <WorkspaceWorkflows key={selected} client={client} workspace={selected}
      target={target} correlationClient={clients.correlation} navigate={navigate} />}
  </section>;
}
