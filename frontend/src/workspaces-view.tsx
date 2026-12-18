import {useEffect, useRef, useState, type KeyboardEvent, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {SessionMode, SessionState} from "../../api/generated/ts/gul/v2/gul_pb";
import {ChangesPane, isGitListingAuthoritative, workspaceChangedFilesKey} from "./changes-pane";
import {FilePane, rootFileLocation, type FileLocation} from "./file-pane";
import {ko} from "./i18n/ko";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import {workspacesKey} from "./settings";
import type {ReadClients} from "./read-clients";

function locationFromPath(filePath?: string): FileLocation {
  if (!filePath) return rootFileLocation;
  const slash = filePath.lastIndexOf("/");
  return {directory: slash >= 0 ? filePath.slice(0, slash) : "", selected: filePath, view: "preview"};
}

const SUBTABS = ["changes", "files"] as const;
type WorkspaceSubtab = (typeof SUBTABS)[number];

export function WorkspacesCockpitView({
  clients,
  dolgoraeEnabled = false,
  navigate,
  workspaceId,
  tab = "changes",
  filePath,
  onNavigateWorkspace,
}: {
  clients: ReadClients;
  dolgoraeEnabled?: boolean;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  workspaceId?: string | undefined;
  tab?: WorkspaceSubtab | undefined;
  filePath?: string | undefined;
  onNavigateWorkspace: (workspaceId: string, tab: WorkspaceSubtab, filePath?: string) => void;
}) {
  const workspacesQuery = useQuery({
    queryKey: workspacesKey,
    queryFn: ({signal}) => clients.workspaces.list({}, {signal}),
    retry: 0,
  });
  const activeSessionsQuery = useQuery({
    queryKey: ["sessions", "workspace-writers"],
    queryFn: ({signal}) => clients.sessions.listSessions({limit: 100}, {signal}),
    enabled: dolgoraeEnabled,
    retry: 0,
    staleTime: 30000,
  });

  const workspaces = workspacesQuery.data?.workspaces.filter(w => !w.hidden) ?? [];
  const selectedId = (workspaceId && workspaces.some(w => w.workspaceId === workspaceId))
    ? workspaceId
    : (workspaces[0]?.workspaceId ?? workspaceId ?? "");
  const activeWorkspace = workspaces.find(w => w.workspaceId === selectedId);

  const [fileLocation, setFileLocation] = useState<FileLocation>(() => locationFromPath(filePath));
  const lastEmittedRef = useRef<{wsId: string; path: string} | undefined>(undefined);
  const tabRefs = useRef<Record<WorkspaceSubtab, HTMLButtonElement | null>>({changes: null, files: null});

  useEffect(() => {
    const incoming = filePath ?? "";
    if (lastEmittedRef.current && lastEmittedRef.current.wsId === selectedId && lastEmittedRef.current.path === incoming) {
      return;
    }
    lastEmittedRef.current = undefined;
    setFileLocation(locationFromPath(filePath));
  }, [selectedId, filePath]);

  const changedFiles = useQuery({
    queryKey: workspaceChangedFilesKey(selectedId),
    queryFn: () => clients.files.listChangedFiles!({workspaceId: selectedId}),
    enabled: Boolean(selectedId && clients.files?.listChangedFiles),
    retry: 0,
    staleTime: 10000,
  });

  const changedCount = changedFiles.data && isGitListingAuthoritative(changedFiles.data.gitState)
    ? changedFiles.data.entries.length
    : undefined;

  const writerActive = dolgoraeEnabled && Boolean(
    activeSessionsQuery.data?.sessions.some(
      s => s.workspaceId === selectedId && s.state === SessionState.ACTIVE && s.mode === SessionMode.CAN_EDIT,
    ),
  );

  function handleTabKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const idx = SUBTABS.indexOf(tab);
    let nextIdx = idx;
    if (event.key === "ArrowRight") nextIdx = (idx + 1) % SUBTABS.length;
    else if (event.key === "ArrowLeft") nextIdx = (idx - 1 + SUBTABS.length) % SUBTABS.length;
    else if (event.key === "Home") nextIdx = 0;
    else if (event.key === "End") nextIdx = SUBTABS.length - 1;
    else return;
    event.preventDefault();
    const nextTab = SUBTABS[nextIdx]!;
    onNavigateWorkspace(selectedId, nextTab, nextTab === "files" ? filePath : undefined);
    tabRefs.current[nextTab]?.focus();
  }

  function handleFileLocation(next: FileLocation) {
    setFileLocation(next);
    const nextPath = next.view === "preview" && next.selected ? next.selected : next.directory;
    lastEmittedRef.current = {wsId: selectedId, path: nextPath};
    onNavigateWorkspace(selectedId, "files", nextPath || undefined);
  }

  return (
    <section className="cockpit-wide">
      <div className="read-list-head">
        <div>
          <h1>{ko.workspacesCockpitTitle}</h1>
          <p className="read-subtitle">{ko.workspacesCockpitSubtitle}</p>
        </div>
        {dolgoraeEnabled && selectedId && (
          <a className="read-new-btn" href={`/new?workspace=${encodeURIComponent(selectedId)}`} onClick={navigate}>
            + {ko.newSession}
          </a>
        )}
      </div>

      {workspacesQuery.isPending && <p role="status">{ko.loading}</p>}
      {workspacesQuery.isError && (
        <ErrorCard
          message={ko.readError}
          error={extractConnectErrorMetadata(workspacesQuery.error, "gul.v2.WorkspaceService/List")}
        >
          <button type="button" onClick={() => void workspacesQuery.refetch()}>{ko.retry}</button>
        </ErrorCard>
      )}

      {!workspacesQuery.isPending && !workspacesQuery.isError && workspaces.length === 0 && !selectedId && (
        <div className="cockpit-empty-card">
          <p>{ko.noWorkspace}</p>
          <a href="/settings?addWorkspace=1" onClick={navigate}>Workspace 추가·설정</a>
        </div>
      )}

      {selectedId && (
        <div className="cockpit-split">
          {workspaces.length > 0 && (
            <aside className="cockpit-split-nav" aria-label={ko.workspaceLabel}>
              <div className="cockpit-list-stack">
                {workspaces.map(w => {
                  const active = w.workspaceId === selectedId;
                  return (
                    <button
                      key={w.workspaceId}
                      type="button"
                      className={`cockpit-list-item ${active ? "cockpit-list-item-active" : ""}`}
                      aria-pressed={active}
                      onClick={() => onNavigateWorkspace(w.workspaceId, tab)}
                    >
                      <span className="cockpit-list-title">
                        <strong>{w.displayName || ko.workspaceLabel}</strong>
                        {active && <span className="cockpit-selected-mark" aria-hidden="true">✓</span>}
                      </span>
                      {w.favorite && <span className="read-pill">{ko.favorites}</span>}
                    </button>
                  );
                })}
              </div>
            </aside>
          )}

          <div className="cockpit-split-main">
            <header className="cockpit-ws-pane-head">
              <h2>{activeWorkspace?.displayName || ko.workspaceLabel}</h2>
              {writerActive && <span className="read-pill read-pill-auto">{ko.writerActiveBadge}</span>}
            </header>

            <div className="cockpit-subtabs" role="tablist" aria-label={ko.workspacesCockpitTitle} onKeyDown={handleTabKeyDown}>
              <button
                ref={el => {tabRefs.current.changes = el;}}
                type="button"
                role="tab"
                id="ws-tab-changes"
                aria-selected={tab === "changes"}
                aria-controls="ws-panel-changes"
                tabIndex={tab === "changes" ? 0 : -1}
                onClick={() => onNavigateWorkspace(selectedId, "changes")}
              >
                {ko.tabWorkspaceDiff}{changedCount !== undefined ? ` (${changedCount})` : ""}
              </button>
              <button
                ref={el => {tabRefs.current.files = el;}}
                type="button"
                role="tab"
                id="ws-tab-files"
                aria-selected={tab === "files"}
                aria-controls="ws-panel-files"
                tabIndex={tab === "files" ? 0 : -1}
                onClick={() => onNavigateWorkspace(selectedId, "files", filePath)}
              >
                {ko.tabWorkspaceFiles}
              </button>
            </div>

            <div id="ws-panel-changes" role="tabpanel" aria-labelledby="ws-tab-changes" className="cockpit-subpanel" hidden={tab !== "changes"}>
              {tab === "changes" && (
                <ChangesPane
                  key={selectedId}
                  workspaceId={selectedId}
                  paths={[]}
                  client={clients.files}
                  listing={changedFiles.data}
                  onRefreshListing={() => void changedFiles.refetch()}
                />
              )}
            </div>
            <div id="ws-panel-files" role="tabpanel" aria-labelledby="ws-tab-files" className="cockpit-subpanel" hidden={tab !== "files"}>
              {tab === "files" && (
                <FilePane
                  key={selectedId}
                  workspaceId={selectedId}
                  client={clients.files}
                  location={fileLocation}
                  onLocation={handleFileLocation}
                  writerActive={writerActive}
                  locale="ko"
                />
              )}
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
