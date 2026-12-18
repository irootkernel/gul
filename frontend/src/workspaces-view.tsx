import {useEffect, useRef, useState, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {SessionMode, SessionState} from "../../api/generated/ts/gul/v2/gul_pb";
import {ChangesPane, isGitListingAuthoritative, workspaceChangedFilesKey} from "./changes-pane";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {SplitPane} from "./components/split-pane";
import {SubTabs} from "./components/sub-tabs";
import {FilePane, rootFileLocation, type FileLocation} from "./file-pane";
import {ko} from "./i18n/ko";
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

  function handleFileLocation(next: FileLocation) {
    setFileLocation(next);
    const nextPath = next.view === "preview" && next.selected ? next.selected : next.directory;
    lastEmittedRef.current = {wsId: selectedId, path: nextPath};
    onNavigateWorkspace(selectedId, "files", nextPath || undefined);
  }

  return (
    <section className="cockpit-wide gul-area">
      <PageHeader
        kicker="Gul v0.2"
        title={ko.workspacesCockpitTitle}
        subtitle={ko.workspacesCockpitSubtitle}
        actions={dolgoraeEnabled && selectedId ? (
          <a className="read-new-btn" href={`/new?workspace=${encodeURIComponent(selectedId)}`} onClick={navigate}>
            + {ko.newSession}
          </a>
        ) : undefined}
      />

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
        <EmptyCard
          message={ko.noWorkspace}
          action={<a href="/settings?addWorkspace=1" onClick={navigate}>Workspace 추가·설정</a>}
        />
      )}

      {selectedId && (
        <SplitPane
          ratio="narrow"
          sidebarLabel={ko.workspaceLabel}
          sidebar={workspaces.length > 0 ? (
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
          ) : undefined}
        >
          <header className="cockpit-ws-pane-head">
            <h2>{activeWorkspace?.displayName || ko.workspaceLabel}</h2>
            {writerActive && <span className="read-pill read-pill-auto">{ko.writerActiveBadge}</span>}
          </header>

          <SubTabs
            label={ko.workspacesCockpitTitle}
            activeId={tab}
            onChange={nextTab => onNavigateWorkspace(selectedId, nextTab, nextTab === "files" ? filePath : undefined)}
            items={[
              {
                id: "changes",
                label: `${ko.tabWorkspaceDiff}${changedCount !== undefined ? ` (${changedCount})` : ""}`,
                controls: "ws-panel-changes",
                tabId: "ws-tab-changes",
              },
              {
                id: "files",
                label: ko.tabWorkspaceFiles,
                controls: "ws-panel-files",
                tabId: "ws-tab-files",
              },
            ]}
          />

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
        </SplitPane>
      )}
    </section>
  );
}
