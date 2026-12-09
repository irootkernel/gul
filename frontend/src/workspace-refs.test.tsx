import {expect, test} from "bun:test";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import type {ReadClients} from "./read-clients";
import {
  createWorkspaceRefsClient, mapRepoRef, useWorkspaceRefs, workspaceRefsKey, WorkspaceRefsError, WorkspaceRefsTrigger,
  type WorkspaceRefs,
} from "./workspace-refs";

const refA = "aq:git:repo:" + "a".repeat(64);
const refB = "aq:git:repo:" + "b".repeat(64);
const refC = "aq:git:repo:" + "c".repeat(64);
const observed_at = "2026-12-10T00:00:05Z";

test("the client sends {} and validates the closed response", async () => {
  const sent: [string, unknown][] = [];
  const reply = (body: unknown, status = 200) => createWorkspaceRefsClient((async (operation: string, input: unknown) => {
    sent.push([operation, input]);
    return Response.json(body, {status});
  }) as never)(new AbortController().signal);
  const ok = await reply({workspaces: [{workspace: "w1", display_name: "Alpha <b>", repo_ref: refA},
    {workspace: "w2", display_name: "Alpha linked", repo_ref: refA}, {workspace: "w3", display_name: "Beta", repo_ref: refB}],
  unresolved_count: 1, observed_at});
  expect(sent[0]).toEqual(["ListWorkspaceRefs", {}]);
  expect(ok).toEqual({rows: [{workspace: "w1", displayName: "Alpha <b>", repoRef: refA}, {workspace: "w2", displayName: "Alpha linked", repoRef: refA},
    {workspace: "w3", displayName: "Beta", repoRef: refB}], unresolved: 1, observedAt: observed_at});
  for (const [body, status] of [
    [{code: "permission_denied"}, 403], [{code: "upstream"}, 502],
    [{workspaces: [{workspace: "w", display_name: "x", repo_ref: "aq:git:repo:short"}], unresolved_count: 0, observed_at}, 200],
    [{workspaces: [], unresolved_count: -1, observed_at}, 200], [{workspaces: [], unresolved_count: 0, observed_at: "x"}, 200],
    [{workspaces: {}, unresolved_count: 0, observed_at}, 200], [{workspaces: [7], unresolved_count: 0, observed_at}, 200],
  ] as const) {
    await expect(reply(body, status)).rejects.toBeInstanceOf(WorkspaceRefsError);
  }
});

test("mapping keeps response order, shares refs, and names unmapped refs by query state (rv2 F8)", () => {
  const refs = (unresolved: number): WorkspaceRefs => ({rows: [{workspace: "w2", displayName: "Second", repoRef: refA},
    {workspace: "w1", displayName: "First", repoRef: refA}, {workspace: "w3", displayName: "Beta", repoRef: refB}], unresolved, observedAt: observed_at});
  expect(mapRepoRef(refs(0), refA)).toEqual({kind: "mapped", names: ["Second", "First"]});
  expect(mapRepoRef(refs(0), refB)).toEqual({kind: "mapped", names: ["Beta"]});
  expect(mapRepoRef(refs(0), refC)).toEqual({kind: "unregistered", short: "aq:git:repo:cccccccccccc…"});
  expect(mapRepoRef(refs(2), refC)).toEqual({kind: "unresolved", short: "aq:git:repo:cccccccccccc…"});
  // Pending, failed (403, 502, network) and not-yet-issued queries all pass undefined.
  expect(mapRepoRef(undefined, refC).kind).toBe("unresolved");
  expect(mapRepoRef(undefined, refA).kind).toBe("unresolved");
});

test("the trigger refetches only for a newly unknown ref, at most once per 60 s, never on its own", () => {
  const trigger = new WorkspaceRefsTrigger();
  let now = 0, fetches = 0, settled = 0;
  const fetch = () => { fetches++; trigger.fetched(now); };
  fetch(); // mount
  trigger.render(++settled, [], now);
  // Ten fake minutes of renders with the same unknown refs: nothing.
  trigger.render(settled, [refC], now + 1);
  for (now = 0; now <= 600_000; now += 5_000) if (trigger.render(settled, [refC], now)) fetch();
  // refC appeared before any completed read saw it, so it triggers exactly once after 60 s.
  expect(fetches).toBe(2);
  trigger.render(++settled, [refC], now);
  for (let i = 0; i < 120; i++, now += 5_000) if (trigger.render(settled, [refC], now)) fetch();
  expect(fetches).toBe(2);
  // A new unknown ref inside the 60 s window waits for the window.
  const before = now;
  trigger.fetched(now);
  fetches++;
  trigger.render(++settled, [refC], now);
  let at = 0;
  for (; now < before + 120_000; now += 1_000) if (trigger.render(settled, [refC, refB], now)) { fetch(); at = now; }
  expect(fetches).toBe(4);
  expect(at - before).toBe(60_000);
  // Workspace list: the first observation does not refetch; a changed list does; the same list does not.
  const list = {workspaces: [1]};
  expect(trigger.workspaces(undefined, now)).toBe(false);
  expect(trigger.workspaces(list, now)).toBe(false);
  expect(trigger.workspaces(list, now)).toBe(false);
  expect(trigger.workspaces({workspaces: [1, 2]}, now)).toBe(true);
});

test("the query has no automatic refetch", () => {
  const client = new QueryClient();
  const clients = {workspaceRefs: async () => ({rows: [], unresolved: 0, observedAt: observed_at})} as unknown as ReadClients;
  function Probe() {
    useWorkspaceRefs(clients, []);
    return null;
  }
  renderToStaticMarkup(<QueryClientProvider client={client}><Probe /></QueryClientProvider>);
  const options = client.getQueryCache().find({queryKey: workspaceRefsKey})!.options as Record<string, unknown>;
  expect(options).toMatchObject({staleTime: Number.POSITIVE_INFINITY, refetchInterval: false, refetchOnWindowFocus: false,
    refetchOnReconnect: false, retry: false, refetchOnMount: "always"});
});
