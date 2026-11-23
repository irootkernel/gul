import {useEffect, useLayoutEffect, useRef, useState} from "react";
import {FileGitState, type ChangedFileEntry, type CompareFixedRevisionsResponse, type ListChangedFilesResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import {FileChangeBadge, FileComparison} from "./file-comparison";
import type {FileClient} from "./file-pane";
import {ko} from "./i18n/ko";

type SelectionResult = {workspaceId: string; path: string; comparison?: CompareFixedRevisionsResponse; error?: boolean};
export type ChangedItem = {path: string; entry?: ChangedFileEntry};

export function workspaceChangedFilesKey(workspaceId: string) {
  return ["workspace-changed-files", workspaceId] as const;
}

export function isGitListingAuthoritative(gitState: FileGitState | undefined): boolean {
  return gitState === FileGitState.AVAILABLE || gitState === FileGitState.UNBORN_HEAD;
}

export function resolveChangedFilesView(listing: ListChangedFilesResponse | undefined, paths: readonly string[]): {
  authoritative: boolean;
  unbornHead: boolean;
  items: ChangedItem[];
} {
  if (listing && isGitListingAuthoritative(listing.gitState)) {
    return {
      authoritative: true,
      unbornHead: listing.gitState === FileGitState.UNBORN_HEAD,
      items: listing.entries.map(entry => ({path: entry.relativePath, entry})),
    };
  }
  return {
    authoritative: false,
    unbornHead: false,
    items: paths.map(path => ({path})),
  };
}

export function ChangesPane({
  workspaceId,
  paths,
  client,
  listing,
  onRefreshListing,
}: {
  workspaceId: string;
  paths: string[];
  client: FileClient;
  listing?: ListChangedFilesResponse | undefined;
  onRefreshListing?: (() => void) | undefined;
}) {
  const result = useRef<HTMLDivElement>(null);
  const [selected, setSelected] = useState("");
  const [response, setResponse] = useState<SelectionResult>();
  const [retry, setRetry] = useState(0);
  const [localList, setLocalList] = useState<{workspaceId: string; data?: ListChangedFilesResponse; failed?: boolean}>();
  const [listRetry, setListRetry] = useState(0);
  const pathsKey = paths.join("\0");
  const managedListing = listing !== undefined || onRefreshListing !== undefined;

  useEffect(() => {
    if (managedListing) return;
    let current = true;
    if (!client.listChangedFiles) {
      setLocalList({workspaceId, failed: true});
      return () => {current = false;};
    }
    void client.listChangedFiles({workspaceId})
      .then(data => {if (current) setLocalList({workspaceId, data});})
      .catch(() => {if (current) setLocalList({workspaceId, failed: true});});
    return () => {current = false;};
  }, [client, workspaceId, pathsKey, listRetry, managedListing]);

  const activeListing = managedListing ? listing : (localList?.workspaceId === workspaceId ? localList.data : undefined);
  const {authoritative, unbornHead, items} = resolveChangedFilesView(activeListing, paths);

  const currentResponse = response?.workspaceId === workspaceId && response.path === selected ? response : undefined;
  const comparison = currentResponse?.comparison;
  useEffect(() => {
    let current = true;
    setResponse(undefined);
    if (selected) void client.compareFixedRevisions({workspaceId, relativePath: selected})
      .then(comparison => {if (current) setResponse({workspaceId, path: selected, comparison});})
      .catch(() => {if (current) setResponse({workspaceId, path: selected, error: true});});
    return () => {current = false;};
  }, [client, workspaceId, selected, retry]);
  useLayoutEffect(() => {if (comparison) result.current?.scrollIntoView({block: "nearest"});}, [comparison]);

  function refreshList() {
    if (onRefreshListing) onRefreshListing();
    else setListRetry(v => v + 1);
  }

  const scopeCopy = authoritative
    ? (unbornHead
      ? "아직 첫 커밋이 없는 Git 저장소입니다. 현재 작업 폴더의 변경 파일을 표시합니다."
      : "현재 작업 폴더의 Git 변경 파일입니다. 파일을 선택하면 HEAD와 작업 파일을 비교합니다.")
    : ko.changeScope;
  const emptyCopy = authoritative
    ? (unbornHead
      ? "아직 첫 커밋이 없는 Git 저장소이며, 현재 변경된 파일이 없습니다. 파일 탭에서 작업 폴더를 살펴볼 수 있습니다."
      : "현재 작업 폴더에 변경된 파일이 없습니다. 파일 탭에서 작업 폴더를 살펴볼 수 있습니다.")
    : ko.noChangePaths;

  return <section aria-label={ko.changes}>
    <div className="read-list-head">
      <p>{scopeCopy}</p>
      {client.listChangedFiles && <button type="button" onClick={refreshList}>{ko.readAgain}</button>}
    </div>
    {!items.length ? <p>{emptyCopy}</p> : <ul className="read-change-list">{items.map(item => <li key={item.path} className="read-change-item">
      <button type="button" aria-pressed={selected === item.path} onClick={() => setSelected(item.path)}>{item.path}</button>
      {item.entry && <span className="read-change-badges">
        <FileChangeBadge kind={item.entry.kind} locale="ko" />
        {item.entry.binary ? <span className="read-change-stat read-change-stat--binary">바이너리</span>
          : item.entry.countsAvailable ? <span className="read-change-stat">
            <span className="read-change-stat--add">+{item.entry.additions}</span>{" "}
            <span className="read-change-stat--del">−{item.entry.deletions}</span>
          </span> : null}
      </span>}
    </li>)}</ul>}
    {selected && <h2>{selected}</h2>}
    {selected && !currentResponse && <p role="status">{ko.changesLoading}</p>}
    {currentResponse?.error && <p role="alert">{ko.changesError} <button type="button" onClick={() => setRetry(value => value + 1)}>{ko.readAgain}</button></p>}
    {comparison && <div ref={result}><FileComparison key={workspaceId + "\0" + selected} comparison={comparison} locale="ko" /></div>}
  </section>;
}
