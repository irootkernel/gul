import {describe, expect, test} from "bun:test";
import {execFileSync} from "node:child_process";
import {fileURLToPath} from "node:url";
import type {ReactNode} from "react";
import {create} from "@bufbuild/protobuf";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {Health, ListWorkspacesResponseSchema, SessionMode, SessionState, SessionSummarySchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {ApprovalQueue} from "./approval-queue";
import {formatRoute, readRoute, type ReadRoute} from "./read-router";
import {RolesView, hasOutputSchema, validateRoleDraft} from "./roles-view";
import {buildSessionForest, SessionTreeView} from "./session-tree";
import {workspacesKey} from "./settings";
import {WorkspacesCockpitView} from "./workspaces-view";
import type {ReadClients} from "./read-clients";

function mkSession(overrides: Partial<{
  sessionId: string;
  workspaceId: string;
  name: string;
  parentSessionId: string;
  depth: number;
  driver: string;
  role: string;
  state: SessionState;
  pendingApprovals: number;
}> = {}) {
  return create(SessionSummarySchema, {
    sessionId: overrides.sessionId ?? "s-1",
    workspaceId: overrides.workspaceId ?? "ws-1",
    name: overrides.name ?? "테스트 세션",
    parentSessionId: overrides.parentSessionId ?? "",
    depth: overrides.depth ?? 0,
    driver: overrides.driver ?? "codex-app",
    role: overrides.role ?? "",
    mode: SessionMode.CAN_EDIT,
    state: overrides.state ?? SessionState.ACTIVE,
    health: Health.READY,
    pendingApprovals: overrides.pendingApprovals ?? 0,
  });
}

describe("Stage 2B Cockpit router", () => {
  test("parses and formats /roles, /workspaces, /w/:id/changes, and /new prefill routes", () => {
    const cases: Array<[string, string, ReadRoute, string]> = [
      ["/roles", "", {kind: "roles"}, "/roles"],
      ["/roles", "?workspace=ws-1&role=reviewer", {kind: "roles", workspaceId: "ws-1", roleName: "reviewer"}, "/roles?workspace=ws-1&role=reviewer"],
      ["/roles", "?workspace=ws-1&role=../escape", {kind: "roles", workspaceId: "ws-1"}, "/roles?workspace=ws-1"],
      ["/workspaces", "", {kind: "workspaces"}, "/workspaces"],
      ["/w/ws-1/changes", "", {kind: "workspaces", workspaceId: "ws-1", tab: "changes"}, "/w/ws-1/changes"],
      ["/new", "", {kind: "new"}, "/new"],
      ["/new", "?workspace=ws-1&role=auditor", {kind: "new", workspaceId: "ws-1", roleName: "auditor"}, "/new?workspace=ws-1&role=auditor"],
    ];
    for (const [pathname, search, expected, formatted] of cases) {
      const parsed = readRoute({pathname, search});
      expect(parsed).toEqual(expected);
      expect(formatRoute(parsed)).toBe(formatted);
    }
  });

  test("rejects malformed workspace ids in /w/:id/changes", () => {
    expect(readRoute({pathname: "/w/%2e%2e%2fbad/changes", search: ""})).toEqual({kind: "inbox"});
  });
});

describe("buildSessionForest", () => {
  test("nests parent -> child -> grandchild and aggregates pending approvals", () => {
    const root = mkSession({sessionId: "root", name: "Coord", pendingApprovals: 1});
    const child = mkSession({sessionId: "child", name: "Impl", parentSessionId: "root", depth: 1, driver: "claude-wire", pendingApprovals: 2});
    const grand = mkSession({sessionId: "grand", name: "Verify", parentSessionId: "child", depth: 2, driver: "agy-acp", pendingApprovals: 1});
    const forest = buildSessionForest([root, child, grand]);
    expect(forest).toHaveLength(1);
    expect(forest[0]!.session.sessionId).toBe("root");
    expect(forest[0]!.subtreeCount).toBe(3);
    expect(forest[0]!.subtreePending).toBe(4);
    expect(forest[0]!.children).toHaveLength(1);
    expect(forest[0]!.children[0]!.children[0]!.session.sessionId).toBe("grand");
  });

  test("surfaces orphaned children at root with orphanedParentId", () => {
    const orphan = mkSession({sessionId: "orphan", parentSessionId: "missing-parent", depth: 1});
    const forest = buildSessionForest([orphan]);
    expect(forest).toHaveLength(1);
    expect(forest[0]!.orphanedParentId).toBe("missing-parent");
  });

  test("handles parent cycles safely without infinite recursion or dropping sessions", () => {
    const a = mkSession({sessionId: "a", parentSessionId: "b", depth: 1});
    const b = mkSession({sessionId: "b", parentSessionId: "a", depth: 1});
    const forest = buildSessionForest([a, b]);
    const total = forest.reduce((sum, node) => sum + node.subtreeCount, 0);
    expect(total).toBe(2);
  });
});

describe("validateRoleDraft", () => {
  test("accepts valid workspace Role draft and rejects invalid names, duplicates on create, or oversized body", () => {
    expect(validateRoleDraft({name: "code-reviewer_1", instructions: "# Review\nCheck diff."})).toBeUndefined();
    expect(validateRoleDraft({name: "../escape", instructions: "# Bad"})).toBeDefined();
    expect(validateRoleDraft({name: "Upper", instructions: "# Bad"})).toBeDefined();
    expect(validateRoleDraft({name: "valid", instructions: "   \n  "})).toBeDefined();
    expect(validateRoleDraft({name: "valid", instructions: "a".repeat(65 * 1024)})).toBeDefined();
    // M3: reject duplicate workspace role name on create/clone, allow on edit
    const existing = new Set(["reviewer"]);
    expect(validateRoleDraft({name: "reviewer", instructions: "# Hi", mode: "create", existingWorkspaceNames: existing})).toBeDefined();
    expect(validateRoleDraft({name: "reviewer", instructions: "# Hi", mode: "clone", existingWorkspaceNames: existing})).toBeDefined();
    expect(validateRoleDraft({name: "reviewer", instructions: "# Hi", mode: "edit", existingWorkspaceNames: existing})).toBeUndefined();
    // M2: detect output_schema contracts
    expect(hasOutputSchema('{"type":"object"}')).toBe(true);
    expect(hasOutputSchema("null")).toBe(false);
    expect(hasOutputSchema("")).toBe(false);
  });
});

describe("H1 regression: shared QueryClient between Infinite sessions and WorkspacesCockpitView", () => {
  test("WorkspacesCockpitView does not crash when ['sessions'] holds InfiniteData", () => {
    const qc = new QueryClient({defaultOptions: {queries: {retry: false}}});
    qc.setQueryData(["sessions"], {pages: [{sessions: [mkSession()], workspaces: []}], pageParams: [""]});
    const noopClients = {files: {}} as unknown as ReadClients;
    const html = renderToStaticMarkup(
      <QueryClientProvider client={qc}>
        <WorkspacesCockpitView clients={noopClients} navigate={() => {}} workspaceId="ws-1" tab="changes" onNavigateWorkspace={() => {}} />
      </QueryClientProvider>,
    );
    expect(html).toContain("워크스페이스 파일 &amp; Diff");
  });
});

describe("Cockpit SSR smoke tests", () => {
  const noopClients = {files: {}} as unknown as ReadClients;
  const wrap = (node: ReactNode) => {
    const qc = new QueryClient({defaultOptions: {queries: {retry: false}}});
    return renderToStaticMarkup(<QueryClientProvider client={qc}>{node}</QueryClientProvider>);
  };

  test("ApprovalQueue renders empty state and pending session group headers", () => {
    const emptyHtml = wrap(<ApprovalQueue sessions={[]} workspaceNames={new Map()} clients={noopClients} navigate={() => {}} />);
    expect(emptyHtml).toContain("현재 대기 중인 승인 요청이 없습니다.");

    const pending = mkSession({sessionId: "s-appr", name: "배포 에이전트", driver: "codex-app", role: "deployer", pendingApprovals: 2});
    const html = wrap(<ApprovalQueue sessions={[pending]} workspaceNames={new Map([["ws-1", "Dolgorae"]])} clients={noopClients} navigate={() => {}} />);
    expect(html).toContain("배포 에이전트");
    expect(html).toContain("@deployer");
    expect(html).toContain("승인 대기 2");
  });

  test("SessionTreeView renders hierarchical branches and workspace quick actions", () => {
    const root = mkSession({sessionId: "r1", name: "루트 에이전트"});
    const sub = mkSession({sessionId: "c1", name: "리뷰 에이전트", parentSessionId: "r1", depth: 1, driver: "claude-wire", pendingApprovals: 1});
    const html = wrap(
      <SessionTreeView
        allLoaded={[root, sub]}
        workspaceNames={new Map([["ws-1", "Gul"]])}
        hasNextPage={false}
        isPending={false}
        isError={false}
        isFetchingNextPage={false}
        fetchNextPage={() => {}}
        refetch={() => {}}
        renderCard={s => <div>{s.name}</div>}
        navigate={() => {}}
      />,
    );
    expect(html).toContain("세션 트리");
    expect(html).toContain("루트 에이전트");
    expect(html).toContain("리뷰 에이전트");
    expect(html).toContain("하위 1");
    expect(html).toContain("/w/ws-1/changes");
  });

  test("RolesView and WorkspacesCockpitView render initial structure cleanly", () => {
    const rolesHtml = wrap(<RolesView clients={noopClients} navigate={() => {}} />);
    expect(rolesHtml).toContain("Role 탐색기");
    expect(rolesHtml).toContain("워크스페이스 Role");

    const wsHtml = wrap(<WorkspacesCockpitView clients={noopClients} navigate={() => {}} workspaceId="ws-1" tab="changes" onNavigateWorkspace={() => {}} />);
    expect(wsHtml).toContain("워크스페이스 파일 &amp; Diff");
    expect(wsHtml).toContain("role=\"tablist\"");
  });
});

test("D50 local Workspace list hides cached Dolgorae writers and creation links when disabled", () => {
  const qc = new QueryClient();
  qc.setQueryData(workspacesKey, create(ListWorkspacesResponseSchema, {
    workspaces: [
      {workspaceId: "ws-1", displayName: "로컬 Workspace"},
      {workspaceId: "hidden", displayName: "숨긴 Workspace", hidden: true},
    ],
  }));
  qc.setQueryData(["sessions", "workspace-writers"], {sessions: [mkSession()]});
  const render = (enabled: boolean) => renderToStaticMarkup(<QueryClientProvider client={qc}>
    <WorkspacesCockpitView clients={{files: {}} as unknown as ReadClients} dolgoraeEnabled={enabled}
      navigate={() => {}} onNavigateWorkspace={() => {}} />
  </QueryClientProvider>);
  const disabled = render(false);
  expect(disabled).toContain("로컬 Workspace");
  expect(disabled).not.toContain("숨긴 Workspace");
  expect(disabled).not.toContain("에이전트 쓰기 활성");
  expect(disabled).not.toContain("/new?workspace=");
  expect(render(true)).toContain("에이전트 쓰기 활성");
});

test("H1 RolesView syncs external initialWorkspaceId switches so saves target the updated workspace", () => {
  const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";

    const store = [];
    let cursor = 0;
    let stateChanged = false;
    const pendingEffects = [];
    const changed = (prev, deps) => !prev || prev.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, prev.deps[i]));
    const hooks = {
      ...react,
      useId() { const i = cursor++; return store[i] ??= "id-" + i; },
      useRef(val) { return store[cursor++] ??= {current: val}; },
      useCallback(fn) { return fn; },
      useState(init) {
        const i = cursor++;
        if (!(i in store)) store[i] = typeof init === "function" ? init() : init;
        return [store[i], next => {
          const updated = typeof next === "function" ? next(store[i]) : next;
          if (!Object.is(updated, store[i])) stateChanged = true;
          store[i] = updated;
        }];
      },
      useMemo(fn, deps) {
        const i = cursor++;
        if (changed(store[i], deps)) store[i] = {val: fn(), deps};
        return store[i].val;
      },
      useEffect(fn, deps) {
        const i = cursor++;
        if (changed(store[i], deps)) pendingEffects.push(() => { store[i]?.cleanup?.(); store[i] = {cleanup: fn(), deps}; });
      },
    };
    mock.module("react", () => hooks);
    mock.module("@tanstack/react-query", () => ({
      useQueryClient: () => ({invalidateQueries: async () => {}}),
      useQuery: opts => {
        const key = JSON.stringify(opts.queryKey);
        if (key.includes("creation-workspaces")) {
          return {isSuccess: true, isPending: false, isError: false, data: {workspaces: [
            {workspaceId: "ws-a", displayName: "Alpha"},
            {workspaceId: "ws-b", displayName: "Beta"},
          ]}};
        }
        if (key.includes("roles")) {
          return {isSuccess: true, isPending: false, isError: false, data: {roles: [
            {name: "builder", source: "workspace", access: "read_only", driver: "codex", model: "", effort: "", approvalPolicy: "interactive"},
          ]}};
        }
        return {isSuccess: true, isPending: false, isError: false, data: {desktop: false}};
      },
    }));

    const savedPayloads = [];
    const clients = {
      settings: {get: async () => ({desktop: false})},
      sessions: {
        listSessions: async () => ({workspaces: []}),
        listRoles: async () => ({roles: []}),
        getRole: async () => ({}),
        saveWorkspaceRole: async payload => {
          savedPayloads.push(payload);
          return {meta: {name: payload.name, source: "workspace"}};
        },
      },
    };

    const {RolesView} = await import("./frontend/src/roles-view.tsx");

    const findNode = (node, pred) => {
      if (!node || typeof node !== "object") return undefined;
      if (Array.isArray(node)) { for (const c of node) { const r = findNode(c, pred); if (r) return r; } return undefined; }
      if (pred(node)) return node;
      return findNode(node.props?.children, pred);
    };

    function render(wsId) {
      let tree;
      for (let pass = 0; pass < 4; pass++) {
        cursor = 0;
        stateChanged = false;
        tree = RolesView({clients, navigate() {}, initialWorkspaceId: wsId});
        while (pendingEffects.length) pendingEffects.shift()();
        if (!stateChanged) break;
      }
      return tree;
    }

    let tree = render("ws-a");
    assert.equal(findNode(tree, n => n.type === "select" && n.props?.value)?.props?.value, "ws-a");

    // Global shell switches workspace prop from ws-a to ws-b without remounting RolesView
    tree = render("ws-b");
    assert.equal(findNode(tree, n => n.type === "select" && n.props?.value)?.props?.value, "ws-b");

    // Open new role form, enter values, submit -> must target ws-b (not stale ws-a)
    const newBtn = findNode(tree, n => n.type === "button" && n.props?.className === "read-primary-btn");
    newBtn.props.onClick();
    tree = render("ws-b");
    const nameInput = findNode(tree, n => n.type === "input" && n.props?.placeholder === "reviewer");
    const instrTextarea = findNode(tree, n => n.type === "textarea");
    nameInput.props.onChange({target: {value: "ops-agent"}});
    instrTextarea.props.onChange({target: {value: "Follow B rules"}});
    tree = render("ws-b");
    const form = findNode(tree, n => n.type === "form");
    await form.props.onSubmit({preventDefault() {}});
    assert.equal(savedPayloads.length, 1);
    assert.equal(savedPayloads[0].workspaceId, "ws-b");
  `;
  const result = execFileSync(process.execPath, ["-e", script], {cwd: repoRoot, encoding: "utf8"});
  expect(result).toBe("");
});
