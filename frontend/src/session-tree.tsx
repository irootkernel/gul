import {useState, type MouseEvent, type ReactNode} from "react";
import {SessionState, type SessionSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {formatDriverName, ko} from "./i18n/ko";

export interface SessionTreeNode {
  session: SessionSummary;
  children: SessionTreeNode[];
  subtreePending: number;
  subtreeCount: number;
  orphanedParentId?: string;
}

const MAX_TREE_DEPTH = 12;

export function buildSessionForest(sessions: readonly SessionSummary[]): SessionTreeNode[] {
  const byId = new Map<string, SessionSummary>();
  for (const s of sessions) {
    byId.set(s.sessionId, s);
  }

  const childrenByParent = new Map<string, SessionSummary[]>();
  const roots: SessionSummary[] = [];

  for (const s of sessions) {
    const parentId = s.parentSessionId;
    if (parentId && parentId !== s.sessionId && byId.has(parentId)) {
      const list = childrenByParent.get(parentId) ?? [];
      list.push(s);
      childrenByParent.set(parentId, list);
    } else {
      roots.push(s);
    }
  }

  const visited = new Set<string>();

  function buildNode(s: SessionSummary, ancestors: Set<string>, depth: number): SessionTreeNode {
    visited.add(s.sessionId);
    const nextAncestors = new Set(ancestors);
    nextAncestors.add(s.sessionId);

    const rawChildren = depth < MAX_TREE_DEPTH ? (childrenByParent.get(s.sessionId) ?? []) : [];
    const childNodes: SessionTreeNode[] = [];
    let subtreePending = s.pendingApprovals;
    let subtreeCount = 1;

    for (const child of rawChildren) {
      if (nextAncestors.has(child.sessionId) || visited.has(child.sessionId)) continue;
      const node = buildNode(child, nextAncestors, depth + 1);
      childNodes.push(node);
      subtreePending += node.subtreePending;
      subtreeCount += node.subtreeCount;
    }

    const orphanedParentId = s.parentSessionId && !byId.has(s.parentSessionId) ? s.parentSessionId : undefined;
    return {
      session: s,
      children: childNodes,
      subtreePending,
      subtreeCount,
      ...(orphanedParentId ? {orphanedParentId} : {}),
    };
  }

  const forest: SessionTreeNode[] = [];
  for (const root of roots) {
    if (visited.has(root.sessionId)) continue;
    forest.push(buildNode(root, new Set(), 0));
  }
  // Surface any cycle-only disconnected components safely as top-level nodes so no session vanishes.
  for (const s of sessions) {
    if (!visited.has(s.sessionId)) {
      forest.push(buildNode(s, new Set(), 0));
    }
  }
  return forest;
}

function TreeBranch({
  node,
  depth,
  collapsed,
  onToggle,
  renderCard,
  navigate,
}: {
  node: SessionTreeNode;
  depth: number;
  collapsed: ReadonlySet<string>;
  onToggle: (id: string) => void;
  renderCard: (s: SessionSummary) => ReactNode;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
}) {
  const hasChildren = node.children.length > 0;
  const isCollapsed = collapsed.has(node.session.sessionId);
  const childCount = node.subtreeCount - 1;
  const childPending = Math.max(0, node.subtreePending - node.session.pendingApprovals);

  return (
    <li className={`cockpit-tree-item ${depth > 0 ? "cockpit-tree-child" : ""}`}>
      <div className="cockpit-tree-row">
        {hasChildren && (
          <button
            type="button"
            className="cockpit-tree-toggle"
            aria-expanded={!isCollapsed}
            aria-label={`${node.session.name} ${isCollapsed ? ko.treeExpand : ko.treeCollapse}`}
            onClick={() => onToggle(node.session.sessionId)}
          >
            {isCollapsed ? "▸" : "▾"}
          </button>
        )}
        <div className="cockpit-tree-card-wrap">
          {node.orphanedParentId && (
            <div className="cockpit-orphan-note">
              <a href={`/s/${encodeURIComponent(node.orphanedParentId)}`} onClick={navigate}>
                ↖ {ko.parentSessionLabel} ({node.orphanedParentId.slice(0, 12)})
              </a>
            </div>
          )}
          {renderCard(node.session)}
          {hasChildren && (
            <div className="cockpit-tree-rollup">
              <span className="read-pill">{ko.subActorsLabel} {childCount}</span>
              {childPending > 0 && <span className="read-pill read-pill-attention">{ko.approval} +{childPending}</span>}
              {isCollapsed && <small className="read-muted-text">{ko.treeCollapsedHint}</small>}
            </div>
          )}
        </div>
      </div>
      {hasChildren && !isCollapsed && (
        <ul className="cockpit-tree-children">
          {node.children.map(child => (
            <TreeBranch
              key={child.session.sessionId}
              node={child}
              depth={depth + 1}
              collapsed={collapsed}
              onToggle={onToggle}
              renderCard={renderCard}
              navigate={navigate}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

const KNOWN_DRIVERS = ["codex-app", "claude-wire", "agy-acp"] as const;

export type ContextFilters = {workspaceId?: string; contextRef?: string};

export function SessionTreeView({
  allLoaded,
  workspaceNames,
  hasNextPage,
  isPending,
  isError,
  errorMessage = ko.readError,
  isFetchingNextPage,
  fetchNextPage,
  refetch,
  renderCard,
  navigate,
  contextFilter,
}: {
  allLoaded: readonly SessionSummary[];
  workspaceNames: ReadonlyMap<string, string>;
  hasNextPage: boolean;
  isPending: boolean;
  isError: boolean;
  errorMessage?: string;
  isFetchingNextPage: boolean;
  fetchNextPage: () => void;
  refetch: () => void;
  renderCard: (s: SessionSummary) => ReactNode;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  contextFilter?: {supported: boolean | undefined; applied: ContextFilters; apply: (filters: ContextFilters) => void};
}) {
  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<"all" | "favorites" | "archived">("all");
  const [driverFilter, setDriverFilter] = useState<string>("all");
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(() => new Set());
  const [workspaceId, setWorkspaceId] = useState("");
  const [contextRef, setContextRef] = useState("");
  const hasContextFilters = Boolean(contextFilter?.applied.workspaceId || contextFilter?.applied.contextRef);

  function toggleBranch(id: string) {
    setCollapsed(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  const normalizedQuery = search.trim().toLocaleLowerCase();
  const filtered = allLoaded.filter(s => {
    if (filter === "favorites" && (!s.favorite || s.archived)) return false;
    if (filter === "archived" && !s.archived) return false;
    if (filter === "all" && s.archived) return false;
    if (driverFilter !== "all" && s.driver !== driverFilter) return false;
    if (normalizedQuery) {
      const hay = `${s.name} ${s.role} ${s.driver} ${s.preview}`.toLocaleLowerCase();
      if (!hay.includes(normalizedQuery)) return false;
    }
    return true;
  });

  const extraDrivers = Array.from(new Set(allLoaded.map(s => s.driver).filter(d => d && !(KNOWN_DRIVERS as readonly string[]).includes(d))));
  const driverChoices = [...KNOWN_DRIVERS, ...extraDrivers];

  const workspaceGroups = Array.from(
    filtered.reduce((groups, session) => {
      const list = groups.get(session.workspaceId) ?? [];
      list.push(session);
      groups.set(session.workspaceId, list);
      return groups;
    }, new Map<string, SessionSummary[]>()),
  );

  const emptyMessage = normalizedQuery
    ? ko.emptySearch
    : driverFilter !== "all"
      ? ko.emptyDriverFilter
      : filter === "favorites"
        ? ko.emptyFavorites
        : filter === "archived"
          ? ko.emptyArchived
          : ko.empty;

  return (
    <section className="read-list gul-area">
      <PageHeader
        kicker="Gul v0.2"
        title={ko.sessionsTreeTitle}
        subtitle={ko.sessionsTreeSubtitle}
        actions={<a className="read-new-btn" href="/new" onClick={navigate}>+ {ko.newSession}</a>}
      />

      <label className="read-search">
        {ko.search}
        <input type="search" value={search} placeholder={ko.treeSearchPlaceholder} onChange={event => setSearch(event.target.value)} />
      </label>

      {contextFilter?.supported === false && !isError && <p className="read-muted-text">{ko.protocolIncompatible}</p>}
      {contextFilter && (contextFilter.supported || hasContextFilters) &&
        <form className="gul-card" onSubmit={event => {
          event.preventDefault();
          contextFilter.apply({...(workspaceId && {workspaceId}), ...(contextRef && {contextRef})});
        }}>
          <label className="read-field">{ko.contextFilterWorkspace}
            <select value={workspaceId} onChange={event => setWorkspaceId(event.target.value)}>
              <option value="">{ko.contextFilterAllWorkspaces}</option>
              {Array.from(workspaceNames, ([id, name]) => <option key={id} value={id}>{name}</option>)}
            </select>
          </label>
          <label className="read-field">{ko.contextFilterRef}<input value={contextRef} onChange={event => setContextRef(event.target.value)} /></label>
          <div className="read-filters">
            <button type="submit">{ko.contextFilterApply}</button>
            <button type="button" onClick={() => {setWorkspaceId(""); setContextRef(""); contextFilter.apply({});}}>{ko.contextFilterReset}</button>
          </div>
        </form>}

      <div className="read-filters" role="group" aria-label={ko.statusFilterLabel}>
        {(["all", "favorites", "archived"] as const).map(f => (
          <button type="button" key={f} aria-pressed={filter === f} onClick={() => setFilter(f)}>{ko[f]}</button>
        ))}
      </div>

      <div className="read-filters" role="group" aria-label={ko.driverFilterLabel}>
        <button type="button" aria-pressed={driverFilter === "all"} onClick={() => setDriverFilter("all")}>{ko.allDrivers}</button>
        {driverChoices.map(d => (
          <button type="button" key={d} aria-pressed={driverFilter === d} onClick={() => setDriverFilter(d)}>{formatDriverName(d)}</button>
        ))}
      </div>

      {isPending && <p role="status">{ko.loading}</p>}
      {isError && (
        <ErrorCard message={errorMessage}>
          <button type="button" onClick={refetch}>{ko.retry}</button>
        </ErrorCard>
      )}
      {!isPending && !isError && !filtered.length && <EmptyCard message={!allLoaded.length && hasContextFilters ? ko.contextFilterEmpty : emptyMessage} />}

      {workspaceGroups.map(([workspaceId, groupSessions]) => {
        const forest = buildSessionForest(groupSessions);
        const activeInGroup = groupSessions.filter(s => s.state === SessionState.ACTIVE).length;
        return (
          <section key={workspaceId} className="read-workspace-group">
            <header className="cockpit-ws-group-head">
              <h2 className="read-workspace-heading">
                {workspaceNames.get(workspaceId) || ko.workspaceLabel}
                <small className="cockpit-ws-count"> ({groupSessions.length}{activeInGroup > 0 ? ` · ${ko.activeActorsShort} ${activeInGroup}` : ""})</small>
              </h2>
              <div className="cockpit-ws-group-actions">
                <a href={`/w/${encodeURIComponent(workspaceId)}/changes`} onClick={navigate}>{ko.tabWorkspaceDiff}</a>
                <a href={`/new?workspace=${encodeURIComponent(workspaceId)}`} onClick={navigate}>+ {ko.newSession}</a>
              </div>
            </header>
            <ul className="cockpit-tree">
              {forest.map(node => (
                <TreeBranch
                  key={node.session.sessionId}
                  node={node}
                  depth={0}
                  collapsed={collapsed}
                  onToggle={toggleBranch}
                  renderCard={renderCard}
                  navigate={navigate}
                />
              ))}
            </ul>
          </section>
        );
      })}

      {hasNextPage && (
        <button type="button" disabled={isFetchingNextPage} onClick={fetchNextPage}>{ko.older}</button>
      )}
    </section>
  );
}
