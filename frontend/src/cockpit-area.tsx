import {useId, useState, type MouseEvent} from "react";
import {cockpitCopy as copy, toolRegistryCopy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {cockpitAreas, formatRoute, libraryViewPath, type ReadRoute} from "./read-router";
import {useToolHealth} from "./tool-health";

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

export function CockpitAreaView({clients, route, navigate, libraryUnavailable}: {clients: ReadClients; route: AreaRoute; navigate: (event: MouseEvent<HTMLAnchorElement>) => void; libraryUnavailable: boolean}) {
  const {label, toolId} = copy.areas[route.area];
  const tools = useToolHealth(clients, toolId, route.workspaceId);
  const health = tools.isError ? undefined : tools.data?.tools.find(row => row.toolId === toolId)?.health;
  return <section className="read-form-card">
    <h1>{label}</h1>
    {route.area === "library" && <p><a href={libraryViewPath} onClick={navigate}>Library 뷰어</a></p>}
    {route.area === "library" && libraryUnavailable && <p role="alert">Gul 앱에서 Library를 열 수 없습니다.</p>}
    <button type="button" disabled={tools.isFetching} onClick={() => void tools.refetch()}>{toolRegistryCopy.retry}</button>
    {tools.isPending ? <p role="status">{toolRegistryCopy.loading}</p> :
      <CockpitAreaState state={cockpitAreaState(health)} unbuilt={health === "compatible"} />}
  </section>;
}
