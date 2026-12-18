import {useEffect, useId, useMemo, useRef, useState, type MouseEvent, type ReactNode, type RefObject} from "react";
import {cockpitCopy, ko, shellCopy} from "../i18n/ko";
import {formatRoute, type ReadRoute} from "../read-router";
import type {ToolHealthQuery} from "../tool-health";
import {CommandPalette, type CommandPaletteItem} from "./command-palette";
import {resolveVisibleFocusFallback, useModalDialog} from "./modal-focus";
import {WorkspacePicker, type WorkspacePickerItem} from "./workspace-picker";

export type NavIconName =
  | "inbox"
  | "tree"
  | "roles"
  | "files"
  | "plus"
  | "podway"
  | "gaori"
  | "sanho"
  | "mulgae"
  | "haepari"
  | "gaebokchi"
  | "sorage"
  | "haeryong"
  | "settings"
  | "menu"
  | "search"
  | "more";

function NavIcon({name}: {name: NavIconName}) {
  const common = {
    width: 18,
    height: 18,
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 1.75,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true as const,
    className: "gul-nav-icon",
  };
  switch (name) {
    case "inbox":
      return <svg {...common}><polyline points="22 12 16 12 14 15 10 15 8 12 2 12" /><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z" /></svg>;
    case "tree":
      return <svg {...common}><circle cx="6" cy="6" r="3" /><circle cx="18" cy="6" r="3" /><circle cx="18" cy="18" r="3" /><path d="M6 9v6a3 3 0 0 0 3 3h6" /><path d="M9 6h6" /></svg>;
    case "roles":
      return <svg {...common}><path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" /><circle cx="9" cy="7" r="4" /><path d="M22 21v-2a4 4 0 0 0-3-3.87" /><path d="M16 3.13a4 4 0 0 1 0 7.75" /></svg>;
    case "files":
      return <svg {...common}><path d="M14.5 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7.5L14.5 2z" /><polyline points="14 2 14 8 20 8" /></svg>;
    case "plus":
      return <svg {...common}><circle cx="12" cy="12" r="9" /><path d="M12 8v8" /><path d="M8 12h8" /></svg>;
    case "podway":
      return <svg {...common}><rect x="3" y="4" width="6" height="6" rx="1" /><rect x="15" y="4" width="6" height="6" rx="1" /><rect x="9" y="14" width="6" height="6" rx="1" /><path d="M9 7h6" /><path d="M12 10v4" /></svg>;
    case "gaori":
      return <svg {...common}><polyline points="22 12 18 12 15 20 9 4 6 12 2 12" /></svg>;
    case "sanho":
      return <svg {...common}><path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20" /><path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z" /></svg>;
    case "mulgae":
      return <svg {...common}><circle cx="11" cy="11" r="7" /><path d="m21 21-4.3-4.3" /><path d="m8.5 11 1.7 1.7 3.3-3.4" /></svg>;
    case "haepari":
      return <svg {...common}><rect x="4" y="4" width="16" height="6" rx="1.5" /><rect x="4" y="14" width="16" height="6" rx="1.5" /><path d="M8 7h.01" /><path d="M8 17h.01" /></svg>;
    case "gaebokchi":
      return <svg {...common}><path d="M3 3v18h18" /><path d="M7 15v-4" /><path d="M12 15V7" /><path d="M17 15v-2" /></svg>;
    case "sorage":
      return <svg {...common}><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" /></svg>;
    case "haeryong":
      return <svg {...common}><path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z" /><path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z" /></svg>;
    case "settings":
      return <svg {...common}><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" /></svg>;
    case "menu":
      return <svg {...common}><line x1="4" y1="6" x2="20" y2="6" /><line x1="4" y1="12" x2="20" y2="12" /><line x1="4" y1="18" x2="20" y2="18" /></svg>;
    case "search":
      return <svg {...common}><circle cx="11" cy="11" r="7" /><path d="m21 21-4.3-4.3" /></svg>;
    case "more":
      return <svg {...common}><circle cx="5" cy="12" r="1.5" /><circle cx="12" cy="12" r="1.5" /><circle cx="19" cy="12" r="1.5" /></svg>;
  }
}

export type ShellNavItem = {
  id: string;
  label: string;
  mobileLabel?: string | undefined;
  toolBadge?: string | undefined;
  keywords?: string | undefined;
  href: string;
  route: ReadRoute;
  active: boolean;
  icon: NavIconName;
};

export type ShellNavGroup = {
  id: string;
  label: string;
  items: ShellNavItem[];
};

export function buildShellNavGroups({
  showSessionLinks,
  workspaceId,
  route,
}: {
  showSessionLinks: boolean;
  workspaceId?: string | undefined;
  route: ReadRoute;
}): ShellNavGroup[] {
  const wsParam = workspaceId ? {workspaceId} : {};
  const sessionItems: ShellNavItem[] = [];
  if (showSessionLinks) {
    sessionItems.push({
      id: "inbox",
      label: ko.inbox,
      mobileLabel: shellCopy.mobileTabs.inbox,
      keywords: "inbox home 받은함 수신함",
      href: "/",
      route: {kind: "inbox"},
      active: route.kind === "inbox",
      icon: "inbox",
    });
    sessionItems.push({
      id: "sessions",
      label: ko.navSessionTree,
      mobileLabel: shellCopy.mobileTabs.sessions,
      keywords: "sessions tree dolgorae 세션 트리",
      href: "/sessions",
      route: {kind: "sessions"},
      active: route.kind === "sessions" || route.kind === "session",
      icon: "tree",
    });
    sessionItems.push({
      id: "roles",
      label: ko.navRoles,
      keywords: "roles role 역할",
      href: formatRoute({kind: "roles", ...wsParam}),
      route: {kind: "roles", ...wsParam},
      active: route.kind === "roles",
      icon: "roles",
    });
  }
  sessionItems.push({
    id: "workspaces",
    label: ko.navWorkspaces,
    mobileLabel: shellCopy.mobileTabs.workspaces,
    keywords: "workspaces files diff git 워크스페이스 파일",
    href: "/workspaces",
    route: {kind: "workspaces"},
    active: route.kind === "workspaces" || route.kind === "workspace-files",
    icon: "files",
  });
  if (showSessionLinks) {
    sessionItems.push({
      id: "new",
      label: ko.newSession,
      keywords: "new session create 새 세션",
      href: formatRoute({kind: "new", ...wsParam}),
      route: {kind: "new", ...wsParam},
      active: route.kind === "new",
      icon: "plus",
    });
  }

  const qualityItems: ShellNavItem[] = [
    {
      id: "workflows",
      label: cockpitCopy.areas.workflows.label,
      keywords: "podway workflows procedures worktrees 워크플로",
      href: formatRoute({kind: "cockpit", area: "workflows", ...wsParam}),
      route: {kind: "cockpit", area: "workflows", ...wsParam},
      active: route.kind === "cockpit" && route.area === "workflows",
      icon: "podway",
    },
    {
      id: "checks",
      label: cockpitCopy.areas.checks.label,
      keywords: "gaori checks runs stats 점검 검증",
      href: formatRoute({kind: "cockpit", area: "checks", ...wsParam}),
      route: {kind: "cockpit", area: "checks", ...wsParam},
      active: route.kind === "cockpit" && route.area === "checks",
      icon: "gaori",
    },
    {
      id: "docs-sync",
      label: cockpitCopy.areas["docs-sync"].label,
      toolBadge: shellCopy.toolNames["docs-sync"],
      keywords: "sanho docs sync 문서 동기화",
      href: formatRoute({kind: "cockpit", area: "docs-sync", ...wsParam}),
      route: {kind: "cockpit", area: "docs-sync", ...wsParam},
      active: route.kind === "cockpit" && route.area === "docs-sync",
      icon: "sanho",
    },
    {
      id: "reviews",
      label: cockpitCopy.areas.reviews.label,
      keywords: "mulgae reviews findings 리뷰",
      href: formatRoute({kind: "cockpit", area: "reviews", ...wsParam}),
      route: {kind: "cockpit", area: "reviews", ...wsParam},
      active: route.kind === "cockpit" && route.area === "reviews",
      icon: "mulgae",
    },
    {
      id: "resources",
      label: cockpitCopy.areas.resources.label,
      toolBadge: shellCopy.toolNames.resources,
      keywords: "haepari resources locks jobs 리소스",
      href: formatRoute({kind: "cockpit", area: "resources"}),
      route: {kind: "cockpit", area: "resources"},
      active: route.kind === "cockpit" && route.area === "resources",
      icon: "haepari",
    },
    {
      id: "usage",
      label: cockpitCopy.areas.usage.label,
      toolBadge: shellCopy.toolNames.usage,
      keywords: "gaebokchi usage tokens 사용량",
      href: formatRoute({kind: "cockpit", area: "usage"}),
      route: {kind: "cockpit", area: "usage"},
      active: route.kind === "cockpit" && route.area === "usage",
      icon: "gaebokchi",
    },
  ];

  const knowledgeItems: ShellNavItem[] = [
    {
      id: "handoffs-memos",
      label: cockpitCopy.areas["handoffs-memos"].label,
      mobileLabel: shellCopy.mobileTabs.handoffs,
      toolBadge: shellCopy.toolNames["handoffs-memos"],
      keywords: "sorage handoffs memos channels 핸드오프 메모 채널",
      href: formatRoute({kind: "cockpit", area: "handoffs-memos"}),
      route: {kind: "cockpit", area: "handoffs-memos"},
      active: route.kind === "cockpit" && route.area === "handoffs-memos",
      icon: "sorage",
    },
    {
      id: "library",
      label: cockpitCopy.areas.library.label,
      mobileLabel: shellCopy.mobileTabs.library,
      toolBadge: shellCopy.toolNames.library,
      keywords: "haeryong library reader wiki 라이브러리 위키",
      href: formatRoute({kind: "cockpit", area: "library", ...wsParam}),
      route: {kind: "cockpit", area: "library", ...wsParam},
      active: route.kind === "cockpit" && route.area === "library",
      icon: "haeryong",
    },
  ];

  const systemItems: ShellNavItem[] = [
    {
      id: "settings",
      label: ko.settings,
      mobileLabel: shellCopy.mobileTabs.settings,
      keywords: "settings tools diagnostics host tailscale 설정 도구",
      href: "/settings",
      route: {kind: "settings"},
      active: route.kind === "settings",
      icon: "settings",
    },
  ];

  return [
    {id: "sessions", label: shellCopy.groups.sessions, items: sessionItems},
    {id: "quality", label: shellCopy.groups.quality, items: qualityItems},
    {id: "knowledge", label: shellCopy.groups.knowledge, items: knowledgeItems},
    {id: "system", label: shellCopy.groups.system, items: systemItems},
  ];
}

export function summarizeToolHealth(tools?: ToolHealthQuery): {
  ready: number;
  total: number;
  tone: "checking" | "error" | "ok" | "degraded";
  label: string;
} {
  if (!tools || tools.isPending) {
    return {ready: 0, total: 0, tone: "checking", label: shellCopy.toolHealthChecking};
  }
  if (tools.isError) {
    return {ready: 0, total: 0, tone: "error", label: shellCopy.toolHealthError};
  }
  const rows = tools.data?.tools ?? [];
  const total = rows.length;
  if (total === 0) {
    return {ready: 0, total: 0, tone: "checking", label: shellCopy.toolHealthChecking};
  }
  const ready = rows.filter(
    row => row.registration?.enabled !== false && (row.health === "compatible" || row.health === "registered"),
  ).length;
  return {
    ready,
    total,
    tone: ready === total ? "ok" : "degraded",
    label: shellCopy.toolHealthSummary(ready, total),
  };
}

function readActiveElement(): HTMLElement | null {
  if (typeof document === "undefined") return null;
  const active = document.activeElement;
  if (!active || typeof (active as HTMLElement).focus !== "function") return null;
  return active as HTMLElement;
}

export function AppShell({
  route,
  showSessionLinks,
  browserOnline,
  connected,
  offlineAge,
  dolgoraeDisabled = false,
  workspaces = [],
  selectedWorkspaceId,
  onWorkspaceChange,
  workspaceDisabled = false,
  tools,
  navigate,
  onSelectRoute,
  children,
}: {
  route: ReadRoute;
  showSessionLinks: boolean;
  browserOnline: boolean;
  connected: boolean;
  offlineAge?: string | undefined;
  dolgoraeDisabled?: boolean | undefined;
  workspaces?: readonly WorkspacePickerItem[] | undefined;
  selectedWorkspaceId?: string | undefined;
  onWorkspaceChange?: ((workspaceId: string) => void) | undefined;
  workspaceDisabled?: boolean | undefined;
  tools?: ToolHealthQuery | undefined;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  onSelectRoute: (route: ReadRoute) => void;
  children: ReactNode;
}) {
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [sheetOpen, setSheetOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const drawerOpenRef = useRef(drawerOpen);
  drawerOpenRef.current = drawerOpen;
  const sheetOpenRef = useRef(sheetOpen);
  sheetOpenRef.current = sheetOpen;
  const paletteOpenRef = useRef(paletteOpen);
  paletteOpenRef.current = paletteOpen;

  const drawerToggleRef = useRef<HTMLButtonElement>(null);
  const drawerRef = useRef<HTMLDivElement>(null);
  const drawerCloseBtnRef = useRef<HTMLButtonElement>(null);
  const sheetTriggerRef = useRef<HTMLButtonElement>(null);
  const sheetRef = useRef<HTMLDivElement>(null);
  const sheetCloseBtnRef = useRef<HTMLButtonElement>(null);
  const desktopPaletteBtnRef = useRef<HTMLButtonElement>(null);
  const topbarCmdkBtnRef = useRef<HTMLButtonElement>(null);
  const mainRef = useRef<HTMLElement>(null);
  const paletteOpenerRef = useRef<HTMLElement | null>(null);
  const pendingRestoreFocusRef = useRef<HTMLElement | null>(null);

  const drawerId = useId();
  const drawerTitleId = useId();
  const sheetId = useId();
  const sheetTitleId = useId();

  function closeDrawer(restoreFocus = true) {
    if (restoreFocus) pendingRestoreFocusRef.current = drawerToggleRef.current;
    setDrawerOpen(false);
  }

  function closeSheet(restoreFocus = true) {
    if (restoreFocus) pendingRestoreFocusRef.current = sheetTriggerRef.current;
    setSheetOpen(false);
  }

  function openPalette(opener?: HTMLElement | null) {
    const stableOpener = drawerOpenRef.current
      ? (drawerToggleRef.current ?? desktopPaletteBtnRef.current)
      : sheetOpenRef.current
        ? (sheetTriggerRef.current ?? desktopPaletteBtnRef.current)
        : (opener ?? readActiveElement() ?? desktopPaletteBtnRef.current);
    paletteOpenerRef.current = stableOpener ?? null;
    pendingRestoreFocusRef.current = null;
    setDrawerOpen(false);
    setSheetOpen(false);
    setPaletteOpen(true);
  }

  function closePalette(restore = true) {
    if (restore) pendingRestoreFocusRef.current = paletteOpenerRef.current;
    setPaletteOpen(false);
  }

  const overlayOpen = drawerOpen || sheetOpen || paletteOpen;

  useEffect(() => {
    if (overlayOpen) return;
    const target = pendingRestoreFocusRef.current;
    if (!target) return;
    pendingRestoreFocusRef.current = null;
    const resolved = resolveVisibleFocusFallback(
      target,
      desktopPaletteBtnRef.current,
      drawerToggleRef.current,
      sheetTriggerRef.current,
      topbarCmdkBtnRef.current,
      mainRef.current,
    );
    resolved?.focus?.();
  }, [overlayOpen]);

  useModalDialog({
    open: drawerOpen,
    containerRef: drawerRef,
    initialFocusRef: drawerCloseBtnRef,
    onEscape: () => closeDrawer(true),
  });
  useModalDialog({
    open: sheetOpen,
    containerRef: sheetRef,
    initialFocusRef: sheetCloseBtnRef,
    onEscape: () => closeSheet(true),
  });

  useEffect(() => {
    if (typeof document === "undefined") return;
    const onGlobalKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && !event.altKey && event.key.toLowerCase() === "k") {
        event.preventDefault();
        if (paletteOpenRef.current) {
          closePalette(true);
        } else {
          openPalette(readActiveElement());
        }
      }
    };
    document.addEventListener("keydown", onGlobalKeyDown);
    return () => document.removeEventListener("keydown", onGlobalKeyDown);
  }, []);

  const visibleWorkspaces = workspaces.filter(ws => !ws.hidden);
  const rawWorkspace = selectedWorkspaceId !== undefined
    ? selectedWorkspaceId
    : ("workspaceId" in route && route.workspaceId ? route.workspaceId : "");
  const activeWorkspace = visibleWorkspaces.some(ws => ws.workspaceId === rawWorkspace)
    ? rawWorkspace
    : (workspaces.length === 0 ? rawWorkspace : "");

  const groups = useMemo(
    () => buildShellNavGroups({showSessionLinks, workspaceId: activeWorkspace || undefined, route}),
    [showSessionLinks, activeWorkspace, route],
  );

  const allItems = useMemo(() => groups.flatMap(g => g.items), [groups]);
  const mobileBarItems = useMemo(() => {
    const pick = (id: string) => allItems.find(item => item.id === id);
    const ids = showSessionLinks
      ? ["inbox", "sessions", "handoffs-memos", "library"]
      : ["workspaces", "handoffs-memos", "library", "settings"];
    return ids.map(pick).filter((item): item is ShellNavItem => Boolean(item));
  }, [allItems, showSessionLinks]);

  const tabletRailItems = useMemo(() => {
    const pick = (id: string) => allItems.find(item => item.id === id);
    const ids = showSessionLinks
      ? ["inbox", "sessions", "workspaces", "workflows", "checks", "reviews", "handoffs-memos", "library", "settings"]
      : ["workspaces", "workflows", "checks", "reviews", "handoffs-memos", "library", "settings"];
    return ids.map(pick).filter((item): item is ShellNavItem => Boolean(item));
  }, [allItems, showSessionLinks]);

  const toolSummary = useMemo(() => summarizeToolHealth(tools), [tools]);

  const commandItems = useMemo<CommandPaletteItem[]>(() => {
    const navCmds: CommandPaletteItem[] = groups.flatMap(group =>
      group.items.map(item => ({
        id: `nav:${item.id}`,
        label: item.label,
        group: group.label,
        badge: item.toolBadge,
        keywords: item.keywords,
        active: item.active,
        onSelect: () => onSelectRoute(item.route),
      })),
    );
    const wsCmds: CommandPaletteItem[] = onWorkspaceChange && !workspaceDisabled
      ? visibleWorkspaces.map(ws => ({
        id: `ws:${ws.workspaceId}`,
        label: ws.displayName || ws.workspaceId,
        group: shellCopy.globalWorkspace,
        keywords: `workspace ${ws.workspaceId}`,
        onSelect: () => onWorkspaceChange(ws.workspaceId),
      }))
      : !onWorkspaceChange
        ? visibleWorkspaces.map(ws => ({
          id: `ws:${ws.workspaceId}`,
          label: ws.displayName || ws.workspaceId,
          group: shellCopy.globalWorkspace,
          keywords: `workspace ${ws.workspaceId}`,
          onSelect: () => onSelectRoute({kind: "workspaces", workspaceId: ws.workspaceId, tab: "changes"}),
        }))
        : [];
    return [...navCmds, ...wsCmds];
  }, [groups, visibleWorkspaces, onSelectRoute, onWorkspaceChange, workspaceDisabled]);

  function handleNavClick(event: MouseEvent<HTMLAnchorElement>) {
    closeDrawer(false);
    closeSheet(false);
    navigate(event);
  }

  const connectionStatus = !browserOnline ? (
    <><span>{ko.offline}</span>{offlineAge && <span> ({offlineAge})</span>}</>
  ) : dolgoraeDisabled ? (
    <span>{shellCopy.dolgoraeDisabledShort}</span>
  ) : connected ? (
    <span>{ko.connected}</span>
  ) : (
    <span>{ko.connecting}</span>
  );

  const connectionTone = !browserOnline ? "offline" : dolgoraeDisabled ? "disabled" : connected ? "ready" : "connecting";

  function renderGroupedNav(navLabel: string) {
    return <nav className="gul-nav-groups" aria-label={navLabel}>
      {groups.map(group => <section key={group.id} className="gul-nav-group" aria-label={group.label}>
        <p className="gul-nav-group__label">{group.label}</p>
        <div className="gul-nav-group__items">
          {group.items.map(item => <a
            key={item.id}
            href={item.href}
            className="gul-nav-link"
            aria-current={item.active ? "page" : undefined}
            onClick={handleNavClick}
          >
            <NavIcon name={item.icon} />
            <span className="gul-nav-link__text">{item.label}</span>
            {item.toolBadge && <span className="gul-nav-link__tool" aria-hidden="true">{item.toolBadge}</span>}
          </a>)}
        </div>
      </section>)}
    </nav>;
  }

  function renderUtilityBlocks(idPrefix: string, openerRef?: RefObject<HTMLButtonElement | null>) {
    return <>
      <button
        ref={openerRef}
        type="button"
        className="gul-cmdk-trigger"
        aria-keyshortcuts="Meta+k Control+k"
        onClick={event => openPalette(event.currentTarget)}
      >
        <span className="gul-cmdk-trigger__main">
          <NavIcon name="search" />
          <span>{shellCopy.commandTrigger}</span>
        </span>
        <kbd className="gul-cmdk-trigger__kbd">{shellCopy.commandShortcut}</kbd>
      </button>
      {visibleWorkspaces.length > 0 && onWorkspaceChange && (
        <WorkspacePicker
          id={`${idPrefix}-workspace`}
          workspaces={visibleWorkspaces}
          value={activeWorkspace}
          disabled={workspaceDisabled}
          onChange={id => {
            onWorkspaceChange(id);
            closeDrawer(false);
            closeSheet(false);
          }}
          label={shellCopy.globalWorkspace}
          compact
        />
      )}
    </>;
  }

  function renderStatusFooter() {
    return <div className="gul-shell-status">
      <div className={`gul-connection-pill gul-connection-pill--${connectionTone}`} role="status" aria-live="polite">
        <span className="gul-status-dot" aria-hidden="true" />
        <span className="gul-connection-pill__text">{connectionStatus}</span>
      </div>
      <a
        href="/settings/tools"
        className={`gul-health-pill gul-health-pill--${toolSummary.tone}`}
        aria-label={`${toolSummary.label} — ${shellCopy.toolHealthLinkLabel}`}
        onClick={handleNavClick}
      >
        <span className="gul-status-dot" aria-hidden="true" />
        <span className="tabular-nums">{toolSummary.label}</span>
      </a>
    </div>;
  }

  return <div className="read-app gul-app" lang="ko">
    {/* Desktop >=1024px persistent 248px sidebar */}
    <aside className="gul-sidebar" aria-label="사이드바" aria-hidden={overlayOpen || undefined} inert={overlayOpen || undefined}>
      <div className="gul-brand-row">
        <a className="gul-brand" href="/" onClick={handleNavClick}>
          <span className="gul-brand__name">{shellCopy.brand}</span>
          <span className="gul-version-badge">{shellCopy.version}</span>
        </a>
      </div>
      <div className="gul-sidebar__controls">{renderUtilityBlocks("sidebar", desktopPaletteBtnRef)}</div>
      <div className="gul-sidebar__nav">{renderGroupedNav(shellCopy.primaryNavLabel)}</div>
      <div className="gul-sidebar__footer">{renderStatusFooter()}</div>
    </aside>

    {/* Tablet 768-1023px 68px icon rail */}
    <aside className="gul-tablet-rail" aria-label="태블릿 탐색 바" aria-hidden={overlayOpen || undefined} inert={overlayOpen || undefined}>
      <a className="gul-tablet-brand" href="/" onClick={handleNavClick} aria-label={`${shellCopy.brand} ${shellCopy.version}`}>
        <span>{shellCopy.brand}</span>
        <span className="gul-version-badge">{shellCopy.version}</span>
      </a>
      <button
        ref={drawerToggleRef}
        type="button"
        className="gul-rail-btn"
        aria-expanded={drawerOpen}
        aria-controls={drawerId}
        aria-label={shellCopy.openDrawer}
        title={shellCopy.openDrawer}
        onClick={() => setDrawerOpen(prev => !prev)}
      >
        <NavIcon name="menu" />
      </button>
      <button
        type="button"
        className="gul-rail-btn"
        aria-label={shellCopy.commandTitle}
        title={`${shellCopy.commandTitle} (${shellCopy.commandShortcut})`}
        onClick={event => openPalette(event.currentTarget)}
      >
        <NavIcon name="search" />
      </button>
      <nav className="gul-tablet-rail__nav" aria-label={shellCopy.tabletRailLabel}>
        {tabletRailItems.map(item => <a
          key={item.id}
          href={item.href}
          className="gul-rail-link"
          aria-label={item.label}
          title={item.toolBadge ? `${item.label} (${item.toolBadge})` : item.label}
          aria-current={item.active ? "page" : undefined}
          onClick={handleNavClick}
        >
          <NavIcon name={item.icon} />
        </a>)}
      </nav>
    </aside>

    {/* Tablet expandable slide-over Drawer */}
    {drawerOpen && <div
      className="gul-drawer-backdrop"
      role="presentation"
      onClick={event => {
        if (event.target === event.currentTarget) closeDrawer(true);
      }}
    >
      <div
        ref={drawerRef}
        tabIndex={-1}
        id={drawerId}
        className="gul-drawer"
        role="dialog"
        aria-modal="true"
        aria-labelledby={drawerTitleId}
      >
        <div className="gul-drawer__head">
          <div className="gul-brand">
            <span id={drawerTitleId} className="gul-brand__name">{shellCopy.brand}</span>
            <span className="gul-version-badge">{shellCopy.version}</span>
          </div>
          <button ref={drawerCloseBtnRef} type="button" className="gul-drawer__close" onClick={() => closeDrawer(true)}>
            {shellCopy.closeDrawer}
          </button>
        </div>
        <div className="gul-drawer__controls">{renderUtilityBlocks("drawer")}</div>
        <div className="gul-drawer__nav">{renderGroupedNav(shellCopy.drawerTitle)}</div>
        <div className="gul-drawer__footer">{renderStatusFooter()}</div>
      </div>
    </div>}

    <main ref={mainRef} tabIndex={-1} className="read-main gul-main" aria-hidden={overlayOpen || undefined} inert={overlayOpen || undefined}>
      <header className="gul-topbar">
        <a className="gul-topbar__brand" href="/" onClick={handleNavClick}>
          <span className="gul-brand__name">{shellCopy.brand}</span>
          <span className="gul-version-badge">{shellCopy.version}</span>
        </a>
        <div className="gul-topbar__right">
          <div className="read-connection gul-topbar__connection" role="status" aria-live="polite">
            <span className={`gul-status-dot gul-status-dot--${connectionTone}`} aria-hidden="true" />
            <span>{connectionStatus}</span>
          </div>
          <a
            href="/settings/tools"
            className={`gul-topbar__health gul-health-pill gul-health-pill--${toolSummary.tone}`}
            aria-label={`${toolSummary.label} — ${shellCopy.toolHealthLinkLabel}`}
            onClick={handleNavClick}
          >
            <span className="tabular-nums">{toolSummary.label}</span>
          </a>
          <button
            ref={topbarCmdkBtnRef}
            type="button"
            className="gul-topbar__cmdk"
            aria-label={shellCopy.commandTitle}
            onClick={event => openPalette(event.currentTarget)}
          >
            <NavIcon name="search" />
            <span className="gul-topbar__cmdk-kbd">{shellCopy.commandShortcut}</span>
          </button>
        </div>
      </header>
      <div className="gul-content">{children}</div>
    </main>

    {/* Mobile <768px 1-row 56px bottom bar */}
    <nav className="gul-bottom-bar" aria-label={shellCopy.mobileNavLabel} aria-hidden={overlayOpen || undefined} inert={overlayOpen || undefined}>
      {mobileBarItems.map(item => <a
        key={item.id}
        href={item.href}
        className="gul-bottom-bar__item"
        aria-current={item.active ? "page" : undefined}
        onClick={handleNavClick}
      >
        <NavIcon name={item.icon} />
        <span className="gul-bottom-bar__label">{item.mobileLabel ?? item.label}</span>
      </a>)}
      <button
        ref={sheetTriggerRef}
        type="button"
        className="gul-bottom-bar__item gul-bottom-bar__more"
        aria-expanded={sheetOpen}
        aria-haspopup="dialog"
        aria-controls={sheetId}
        onClick={() => setSheetOpen(prev => !prev)}
      >
        <NavIcon name="more" />
        <span className="gul-bottom-bar__label">{shellCopy.moreTab}</span>
      </button>
    </nav>

    {/* Mobile accessible modal Bottom Sheet */}
    {sheetOpen && <div
      className="gul-sheet-backdrop"
      role="presentation"
      onClick={event => {
        if (event.target === event.currentTarget) closeSheet(true);
      }}
    >
      <div
        ref={sheetRef}
        tabIndex={-1}
        id={sheetId}
        className="gul-sheet"
        role="dialog"
        aria-modal="true"
        aria-labelledby={sheetTitleId}
      >
        <div className="gul-sheet__head">
          <div className="gul-sheet__title-wrap">
            <h2 id={sheetTitleId} className="gul-sheet__title">{shellCopy.allToolsTitle}</h2>
            <span className="gul-version-badge">{shellCopy.version}</span>
          </div>
          <button ref={sheetCloseBtnRef} type="button" className="gul-sheet__close" onClick={() => closeSheet(true)}>
            {shellCopy.closeSheet}
          </button>
        </div>
        <div className="gul-sheet__controls">{renderUtilityBlocks("sheet")}</div>
        <div className="gul-sheet__nav">{renderGroupedNav(shellCopy.allToolsTitle)}</div>
        <div className="gul-sheet__footer">{renderStatusFooter()}</div>
      </div>
    </div>}

    <CommandPalette
      open={paletteOpen}
      items={commandItems}
      onClose={closePalette}
      openerRef={paletteOpenerRef}
    />
  </div>;
}
