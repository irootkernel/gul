import {expect, test} from "bun:test";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {CockpitAreaState, CockpitAreaView, CockpitNav, cockpitAreaState} from "./cockpit-area";
import {checksCopy, cockpitCopy, workflowsCopy} from "./i18n/ko";
import {createReadClients, type ReadClients} from "./read-clients";
import {cockpitAreas, formatRoute, readRoute} from "./read-router";
import {createWorkflowsClient} from "./workflows-client";
import {runCockpitView} from "../browser/cockpit-view-fixture";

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

test("the authenticated cockpit client mounts Checks for the selected Workspace and scopes Gaori health", async () => {
  const query = new QueryClient();
  query.setQueryData(["workspaces"], {workspaces: [{workspaceId: "work", displayName: "Checks <test>"}]});
  const calls: unknown[] = [];
  const clients = createReadClients({
    unary: async () => {throw Error("unexpected RPC");},
    stream: async () => {throw Error("unexpected stream");},
  }, undefined, async (operation, input) => {
    calls.push({operation, input});
    return Response.json({workspace: "work", worktrees: [], current_worktree_ref: ""});
  });
  const route = {kind: "cockpit", area: "checks", workspaceId: "work"} as const;
  const view = () => renderToStaticMarkup(<QueryClientProvider client={query}>
    <CockpitAreaView clients={clients} route={route} navigate={() => {}} libraryUnavailable={false} onWorkspaceChange={() => {}} />
  </QueryClientProvider>);
  for (const [health, state, enabled] of [
    ["compatible", "loading", true], ["absent", "missing", true], ["incompatible", "incompatible", true],
    ["unavailable", "unavailable", true], ["unavailable", "disabled", false],
  ] as const) {
    query.setQueryData(["settings-tools", "gaori", "work"], {tools: [{toolId: "gaori", health, registration: {enabled}}]});
    query.setQueryData(["settings-tools", "podway", "work"], {tools: [{toolId: "podway", health: "incompatible"}]});
    const html = view();
    expect(html).toContain('value="work" selected=""');
    expect(html).toContain("Checks &lt;test&gt;");
    expect(html).toContain(`data-checks-state="${state}">${checksCopy.state[state]}</p>`);
    expect(html).not.toContain(cockpitCopy.unbuilt);
    expect(html).not.toContain(workflowsCopy.incompatible);
  }
  expect(calls).toHaveLength(0);
  await clients.checks!.list("work", new AbortController().signal);
  expect(calls).toEqual([{operation: "ListWorktrees", input: {tool: "gaori", workspace: "work"}}]);
});

test("Docs sync and Usage ignore the other client's absence, health and request failures", () => {
  runCockpitView(`
    const {CockpitAreaView} = await import("./frontend/src/cockpit-area.tsx");
    const {createDocsSyncClient} = await import("./frontend/src/docs-sync-client.ts");
    const {createUsageClient} = await import("./frontend/src/usage-client.ts");
    const {cockpitCopy} = await import("./frontend/src/i18n/ko.ts");
    const cases = ["missing client", "absent", "unregistered", "disabled", "incompatible", "unavailable", "request failure"];
    for (const area of ["docs-sync", "usage"]) for (const scenario of cases) {
      healthQueries.clear();
      const goodTool = area === "docs-sync" ? "sanho" : "gaebokchi";
      const other = area === "docs-sync" ? "gaebokchi" : "sanho";
      const calls = [], health = [];
      const client = async (method, input) => {
        calls.push(input);
        if (input.tool === other) return Response.json({code: "unavailable"}, {status: 503});
        if (method === "ListWorktrees") return Response.json({workspace: "work", current_worktree_ref: ref("a"), worktrees: [{worktree_ref: ref("a")}]});
        if (input.tool === "gaebokchi") return usageReply("ready", "available-usage");
        return Response.json({observed_at: observed("00"), data: {base: {commit: "available-docs"}}});
      };
      const clients = {settings: {async listTools(input) {
        health.push(input);
        if (input.toolId === other && scenario === "request failure") throw Error("other failed");
        return {tools: [{toolId: goodTool, health: "compatible"}, {toolId: other, health: scenario, registration: {enabled: scenario !== "disabled"}}]};
      }}};
      if (goodTool === "sanho" || scenario !== "missing client") clients.docsSync = createDocsSyncClient(client);
      if (goodTool === "gaebokchi" || scenario !== "missing client") clients.usage = createUsageClient(client);
      const app = react.createElement(CockpitAreaView, {clients, route: {kind: "cockpit", area, workspaceId: "work"},
        navigate() {}, libraryUnavailable: false, onWorkspaceChange() {}});
      let page = await draw(app);
      assert.ok(page.includes(cockpitCopy.areas[area].label));
      assert.equal(health.length, 1);
      assert.deepEqual(health[0], {toolId: goodTool, workspaceId: area === "docs-sync" ? "work" : undefined});
      if (area === "docs-sync") {
        click(docs.reads.status);
        page = await draw(app);
        assert.ok(page.includes("available-docs"));
        assert.deepEqual(calls, [{tool: "sanho", workspace: "work"}, {tool: "sanho", workspace: "work", worktree_ref: ref("a"), operation: "status"}]);
      } else {
        assert.ok(page.includes("available-usage"));
        assert.deepEqual(calls, [{tool: "gaebokchi", operation: "snapshot"}]);
      }
      await draw(null);
    }
  `);
});

test("the Resources route mounts its view; Reviews stays unbuilt until T4", () => {
  const query = new QueryClient();
  const transport = {unary: async () => {throw Error("unexpected RPC");}, stream: async () => {throw Error("unexpected stream");}};
  const cockpit = createReadClients(transport, undefined, async () => {throw Error("unexpected cockpit request");});
  const view = (clients: ReadClients, area: "resources" | "reviews") => renderToStaticMarkup(<QueryClientProvider client={query}>
    <CockpitAreaView clients={clients} route={{kind: "cockpit", area}} navigate={() => {}} libraryUnavailable={false} onWorkspaceChange={() => {}} />
  </QueryClientProvider>);
  const resources = view(cockpit, "resources");
  expect(resources).toContain('data-resources-state="loading"');
  expect(resources).not.toContain(cockpitCopy.unbuilt);
  const bare = view(createReadClients(transport), "resources");
  expect(bare).toContain('data-cockpit-state="unavailable"');
  expect(bare).not.toContain("data-resources-state");
  query.setQueryData(["settings-tools", "mulgae", undefined], {tools: [{toolId: "mulgae", health: "compatible"}]});
  const reviews = view(cockpit, "reviews");
  expect(reviews).toContain(cockpitCopy.unbuilt);
  expect(reviews).not.toContain("data-resources-state");
});
