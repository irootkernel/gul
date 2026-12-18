import {useEffect, useRef, useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import {cockpitCopy, workflowsCopy as copy} from "./i18n/ko";
import type {CockpitFocus} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {workspacesKey} from "./settings";
import {useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";
import type {Worktree, WorkflowsClient} from "./workflows-client";
import {WorkflowDetail, workflowError} from "./workflows-detail";
import {initialWatchState, WorkflowWatch, worktreePageSize, type WorkflowObservation} from "./workflows-watch";

export function WorktreeBadge({observation}: {observation?: WorkflowObservation | undefined}) {
  const state = observation?.state ?? "unknown";
  const label = observation && "code" in observation ? workflowError(observation.code) : undefined;
  return <span className="workflows-badge" data-worktree-state={state}>{label ?? (Object.hasOwn(copy.state, state) ? copy.state[state] : copy.state.unknown)}
    {state === "stale" && observation && "observedAt" in observation && observation.observedAt &&
      <>{label && <> · {copy.state.stale}</>} · <time><UntrustedText text={observation.observedAt} /></time></>}
  </span>;
}

export function WorktreeRows({visible, selected, observations, enabled, select}: {
  visible: Worktree[]; selected: string; observations: ReadonlyMap<string, WorkflowObservation>; enabled: boolean; select: (ref: string) => void;
}) {
  return <ul className="workflows-worktrees" aria-label={copy.worktrees}>{visible.map(row => <li key={row.ref}>
    <button type="button" aria-pressed={row.ref === selected} disabled={!enabled} onClick={() => select(row.ref)}>
      <strong><UntrustedText text={row.branch || row.head.slice(0, 12) || copy.unnamed} /></strong>
      {row.primary && <span>{copy.primary}</span>}{row.detached && <span>{copy.detached}</span>}
    </button>
    <WorktreeBadge observation={observations.get(row.ref)} />
  </li>)}</ul>;
}

function documentFocus(): CockpitFocus {
  return document.visibilityState !== "visible" ? "hidden" : document.hasFocus() ? "focused" : "visible";
}

function WorkspaceWorkflows({client, workspace}: {client: WorkflowsClient; workspace: string}) {
  const [view, setView] = useState(initialWatchState);
  const watch = useRef<WorkflowWatch>(undefined);
  useEffect(() => {
    const controller = new WorkflowWatch(client, workspace, documentFocus(), setView);
    watch.current = controller;
    const onFocus = () => controller.focus(documentFocus());
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onFocus);
    document.addEventListener("visibilitychange", onFocus);
    controller.start();
    return () => {
      window.removeEventListener("focus", onFocus);
      window.removeEventListener("blur", onFocus);
      document.removeEventListener("visibilitychange", onFocus);
      controller.stop();
      watch.current = undefined;
    };
  }, [client, workspace]);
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
  return <>
    {state && (retry
      ? <ErrorCard message={state} error={view.error}><button type="button" onClick={() => watch.current?.start()}>{copy.retry}</button></ErrorCard>
      : <p className="read-banner" role="status">{state}</p>)}
    {view.visible.length > 0 && <div className="workflows-layout">
      <section>
        <h2>{copy.worktrees}</h2>
        <WorktreeRows visible={view.visible} selected={view.selected} observations={view.observations} enabled={ready}
          select={ref => watch.current?.select(ref)} />
        {inventory.length > worktreePageSize && <div className="workflows-controls">
          <button type="button" disabled={!ready || !previous} onClick={() => previous && watch.current?.select(previous.ref)}>{copy.previousPage}</button>
          <button type="button" disabled={!ready || !next} onClick={() => next && watch.current?.select(next.ref)}>{copy.nextPage}</button>
        </div>}
      </section>
      <WorkflowDetail key={view.selected} client={client} target={target} snapshot={snapshot} />
    </div>}
  </>;
}

export function WorkflowsView({clients, client, workspace, onWorkspaceChange}: {
  clients: ReadClients; client: WorkflowsClient; workspace: string | undefined; onWorkspaceChange: (value: string) => void;
}) {
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: false});
  const tools = useToolHealth(clients, "podway");
  const health = tools.data?.tools.find(tool => tool.toolId === "podway")?.health;
  const toolState = health === "absent" || health === "unregistered" || health === "incompatible" || health === "unavailable" ? copy[health] :
    tools.isError || !tools.isPending && !health ? copy.unavailable : undefined;
  const choices = workspaces.data?.workspaces.filter(row => !row.hidden) ?? [];
  const known = choices.some(row => row.workspaceId === workspace);
  const selected = known ? workspace ?? "" : workspace ? "" : choices[0]?.workspaceId ?? "";
  return <section className="read-form-card">
    <h1>{cockpitCopy.areas.workflows.label}</h1>
    <label>{copy.workspace} <select value={selected} onChange={event => onWorkspaceChange(event.target.value)}>
      <option value="" disabled>{copy.chooseWorkspace}</option>
      {choices.map(row => <option key={row.workspaceId} value={row.workspaceId}>{row.displayName || copy.workspace}</option>)}
    </select></label>
    {(workspaces.isPending || tools.isPending) && <p role="status">{copy.loading}</p>}
    {workspaces.isError && <ErrorCard message={copy.unavailable} error={extractConnectErrorMetadata(workspaces.error, "gul.v2.WorkspaceService/List")} />}
    {workspace && workspaces.isSuccess && !known && <p className="read-banner" role="status">{copy.reattach}</p>}
    {!workspace && workspaces.isSuccess && choices.length === 0 && <p role="status">{copy.none}</p>}
    {toolState && (tools.isError
      ? <ErrorCard message={toolState} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />
      : <p className="read-banner" role="status">{toolState}</p>)}
    {(toolState || workspaces.isError) && <button type="button" onClick={() => {void tools.refetch(); void workspaces.refetch();}}>{copy.retry}</button>}
    {selected && !toolState && !tools.isPending && <WorkspaceWorkflows key={selected} client={client} workspace={selected} />}
  </section>;
}
