import {expect, test} from "bun:test";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {CockpitAreaState, CockpitAreaView, CockpitNav, cockpitAreaState} from "./cockpit-area";
import {cockpitCopy, workflowsCopy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {cockpitAreas, formatRoute, readRoute} from "./read-router";
import {createWorkflowsClient} from "./workflows-client";

test("the eight cockpit links round-trip and retain the selected Workspace", () => {
  const active = {kind: "cockpit", area: "checks", workspaceId: "workspace-7a"} as const;
  const nav = renderToStaticMarkup(<CockpitNav route={active} navigate={() => {}} />);
  expect(nav.match(/<a /g)).toHaveLength(8);
  for (const area of cockpitAreas) {
    const route = {...active, area};
    const href = formatRoute(route);
    const url = new URL(href, "https://gul.test");
    expect(readRoute(url)).toEqual(route);
    expect(nav).toContain(`href="${href}"`);
    expect(nav).toContain(`>${cockpitCopy.areas[area].label}</a>`);
  }
  expect(nav).toContain(`href="${formatRoute(active)}" aria-current="page"`);
  expect(readRoute({pathname: "/cockpit/checks", search: "?workspace="})).toEqual({kind: "inbox"});
});

test("each area state has distinct copy and compatible unbuilt tools remain unavailable", () => {
  for (const state of ["unavailable", "incompatible", "busy", "empty"] as const) {
    const html = renderToStaticMarkup(<CockpitAreaState state={state} />);
    expect(html).toContain(`data-cockpit-state="${state}"`);
    expect(html).toContain(cockpitCopy.state[state]);
  }
  for (const health of [undefined, "absent", "stopped", "unregistered", "registered", "compatible"]) {
    expect(cockpitAreaState(health)).toBe("unavailable");
  }
  expect(cockpitAreaState("incompatible")).toBe("incompatible");
  expect(cockpitAreaState("target_incompatible")).toBe("incompatible");
  expect(cockpitAreaState("busy")).toBe("busy");
  const unbuilt = renderToStaticMarkup(<CockpitAreaState state={cockpitAreaState("compatible")} unbuilt />);
  expect(unbuilt).toContain(cockpitCopy.unbuilt);
  expect(unbuilt).not.toContain(cockpitCopy.state.empty);
});

test("the Workflows route mounts the Workspace selector and keeps tool failures at tool scope", () => {
  const query = new QueryClient();
  query.setQueryData(["workspaces"], {workspaces: [{workspaceId: "work", displayName: "Repository <test>"}]});
  const clients = {workflows: createWorkflowsClient(async () => {throw Error("unexpected request");})} as ReadClients;
  const route = {kind: "cockpit", area: "workflows", workspaceId: "work"} as const;
  const view = () => renderToStaticMarkup(<QueryClientProvider client={query}>
    <CockpitAreaView clients={clients} route={route} navigate={() => {}} libraryUnavailable={false} onWorkspaceChange={() => {}} />
  </QueryClientProvider>);
  for (const health of ["compatible", "unregistered", "absent", "incompatible", "unavailable"] as const) {
    query.setQueryData(["settings-tools", "podway", undefined], {tools: [{toolId: "podway", health}]});
    const markup = view();
    expect(markup).toContain('value="work" selected=""');
    expect(markup).toContain("Repository &lt;test&gt;");
    expect(markup).toContain(health === "compatible" ? workflowsCopy.loading : workflowsCopy[health]);
    if (health === "unavailable") expect(markup).not.toContain(workflowsCopy.loading);
    expect(markup).not.toContain(cockpitCopy.unbuilt);
  }
});
