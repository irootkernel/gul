import {useId, useState, type MouseEvent} from "react";
import {PageHeader} from "./components/page-header";
import {cockpitCopy as copy, toolRegistryCopy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {cockpitAreas, formatRoute, type ReadRoute} from "./read-router";
import {useToolHealth} from "./tool-health";
import {LibraryFrame} from "./library-frame";
import type {LibraryRequest} from "./platform/library-transport";
import {WorkflowsView} from "./workflows-view";
import {ChecksView} from "./checks-view";
import {DocsSyncView} from "./docs-sync-view";
import {UsageView} from "./usage-view";
import {ResourcesView} from "./resources-view";
import {ReviewsView} from "./reviews-view";
import {HandoffsMemosArea} from "./handoffs-view";

type AreaRoute = Extract<ReadRoute, {kind: "cockpit"}>;
export type CockpitAreaState = keyof typeof copy.state;

export function CockpitAreaState({state, unbuilt = false}: {state: CockpitAreaState; unbuilt?: boolean}) {
  return <p className="read-banner" role="status" data-cockpit-state={state}>
    {state === "unavailable" && unbuilt ? copy.unbuilt : copy.state[state]}
  </p>;
}

export function CockpitNav({route, navigate, mobile = false}: {
  route: ReadRoute;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  mobile?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const active = route.kind === "cockpit" ? route : undefined;
  return <div className={mobile ? "read-cockpit-menu" : "read-cockpit-rail"}>
    {mobile && <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
      {copy.navigation}
    </button>}
    <nav id={id} className="read-cockpit-nav" aria-label={copy.navigation} hidden={mobile && !open}>
      {cockpitAreas.map(area => <a key={area} href={formatRoute({kind: "cockpit", area, ...(active?.workspaceId ? {workspaceId: active.workspaceId} : {})})}
        aria-current={active?.area === area ? "page" : undefined} onClick={event => {navigate(event); setOpen(false);}}>
        {copy.areas[area].label}
      </a>)}
    </nav>
  </div>;
}

export function cockpitAreaState(health: string | undefined): Exclude<CockpitAreaState, "empty"> {
  if (health === "incompatible" || health === "target_incompatible") return "incompatible";
  return health === "busy" ? "busy" : "unavailable";
}

export function CockpitAreaView({clients, route, navigate, locationKey, libraryUnavailable, libraryRequest, desktop, onWorkspaceChange}: {clients: ReadClients; route: AreaRoute; navigate: (event: MouseEvent<HTMLAnchorElement>) => void; locationKey?: string | undefined; libraryUnavailable: boolean; libraryRequest?: LibraryRequest | undefined; desktop?: boolean; onWorkspaceChange: (workspace: string) => void}) {
  if (route.area === "library" && libraryRequest) return <LibraryFrame key={route.workspaceId ?? ""} clients={clients} request={libraryRequest} workspace={route.workspaceId} locationKey={locationKey} navigate={navigate} libraryUnavailable={libraryUnavailable} desktop={desktop === true} />;
  if (route.area === "workflows" && clients.workflows) return <WorkflowsView clients={clients} client={clients.workflows} workspace={route.workspaceId} target={route.target} navigate={navigate} onWorkspaceChange={onWorkspaceChange} />;
  if (route.area === "checks" && clients.checks) return <ChecksView clients={clients} client={clients.checks} workspace={route.workspaceId} target={route.target} navigate={navigate} onWorkspaceChange={onWorkspaceChange} />;
  if (route.area === "docs-sync") return clients.docsSync
    ? <DocsSyncView clients={clients} client={clients.docsSync} workspace={route.workspaceId} target={route.target} navigate={navigate} onWorkspaceChange={onWorkspaceChange} />
    : <section className="gul-area gul-card"><PageHeader kicker="Gul v0.2" title={copy.areas["docs-sync"].label} /><CockpitAreaState state="unavailable" /></section>;
  if (route.area === "usage") return clients.usage
    ? <UsageView clients={clients} client={clients.usage} />
    : <section className="gul-area gul-card"><PageHeader kicker="Gul v0.2" title={copy.areas.usage.label} /><CockpitAreaState state="unavailable" /></section>;
  if (route.area === "resources") return clients.resources && clients.cockpitQueue
    ? <ResourcesView clients={clients} target={route.target} navigate={navigate} />
    : <section className="gul-area gul-card"><PageHeader kicker="Gul v0.2" title={copy.areas.resources.label} /><CockpitAreaState state="unavailable" /></section>;
  if (route.area === "reviews") return clients.reviews && clients.cockpitQueue
    ? <ReviewsView clients={clients} workspace={route.workspaceId} target={route.target} navigate={navigate} onWorkspaceChange={onWorkspaceChange} />
    : <section className="gul-area gul-card"><PageHeader kicker="Gul v0.2" title={copy.areas.reviews.label} /><CockpitAreaState state="unavailable" /></section>;
  if (route.area === "handoffs-memos") return clients.handoffs && clients.cockpitQueue
    ? <HandoffsMemosArea clients={clients} target={route.target} navigate={navigate} />
    : <section className="gul-area gul-card"><PageHeader kicker="Gul v0.2" title={copy.areas["handoffs-memos"].label} /><CockpitAreaState state="unavailable" /></section>;
  return <ToolArea clients={clients} route={route} />;
}

function ToolArea({clients, route}: {clients: ReadClients; route: AreaRoute}) {
  const {label, toolId} = copy.areas[route.area];
  const tools = useToolHealth(clients, toolId, route.workspaceId);
  const health = tools.isError ? undefined : tools.data?.tools.find(row => row.toolId === toolId)?.health;
  return <section className="gul-area gul-card">
    <PageHeader
      kicker="Gul v0.2"
      title={label}
      actions={<button type="button" disabled={tools.isFetching} onClick={() => void tools.refetch()}>{toolRegistryCopy.retry}</button>}
    />
    {tools.isPending ? <p role="status">{toolRegistryCopy.loading}</p> :
      <CockpitAreaState state={cockpitAreaState(health)} unbuilt={health === "compatible"} />}
  </section>;
}
