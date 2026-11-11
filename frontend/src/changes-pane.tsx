import {useEffect, useLayoutEffect, useRef, useState} from "react";
import type {CompareFixedRevisionsResponse} from "../../api/generated/ts/gul/v1/gul_pb";
import {FileComparison} from "./file-comparison";
import type {FileClient} from "./file-pane";
import {ko} from "./i18n/ko";

type SelectionResult = {workspaceId: string; path: string; comparison?: CompareFixedRevisionsResponse; error?: boolean};
export function ChangesPane({workspaceId, paths, client}: {workspaceId: string; paths: string[]; client: FileClient}) {
  const result = useRef<HTMLDivElement>(null);
  const [selected, setSelected] = useState("");
  const [response, setResponse] = useState<SelectionResult>();
  const [retry, setRetry] = useState(0);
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
  return <section aria-label={ko.changes}>
    <p>{ko.changeScope}</p>
    {!paths.length ? <p>{ko.noChangePaths}</p> : <ul className="read-change-list">{paths.map(path => <li key={path}><button type="button" aria-pressed={selected === path} onClick={() => setSelected(path)}>{path}</button></li>)}</ul>}
    {selected && <h2>{selected}</h2>}
    {selected && !currentResponse && <p role="status">{ko.changesLoading}</p>}
    {currentResponse?.error && <p role="alert">{ko.changesError} <button type="button" onClick={() => setRetry(value => value + 1)}>{ko.readAgain}</button></p>}
    {comparison && <div ref={result}><FileComparison key={workspaceId + "\0" + selected} comparison={comparison} locale="ko" /></div>}
  </section>;
}
