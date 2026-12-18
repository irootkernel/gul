import {useRef, useState, type FormEvent} from "react";
import {ErrorCard, type ObservedErrorMetadata} from "../components/error-card";
import {consolePage, k2Id} from "../read-router";
import {libraryConsoleCopy as copy} from "../i18n/ko";
import {LibraryReadError, type ConsoleClient} from "./client";
import type {ConsolePage} from "./types";

type Hit = {document_id: string; version_id: string; title: string | null; snippet?: string; page_path?: string};
type SearchPage = ConsolePage<Hit> & {total_matches: string; index: {state: string}};
type Criteria = {q: string; filters: Record<string,string>};
export function LibrarySearch({client, open, base}: {client: ConsoleClient; open(path: string): void; base: string}) {
  const [term,setTerm] = useState("");
  const [versions,setVersions] = useState("latest");
  const [page,setPage] = useState<SearchPage>();
  const [busy,setBusy] = useState(false);
  const [errorState,setErrorState] = useState<{meta?: ObservedErrorMetadata | undefined}>();
  const criteria = useRef<Criteria>(undefined);
  const active = useRef(false);

  async function search(input: Criteria, cursor: string | null) {
    if (active.current) return;
    active.current = true;
    setBusy(true);
    setErrorState(undefined);
    let append = cursor !== null;
    try {
      let result: SearchPage;
      try {
        result = await client.search<SearchPage>(input.q,input.filters,cursor);
      } catch (error) {
        if (!cursor || !(error instanceof LibraryReadError) || error.code !== "CURSOR_MISMATCH") throw error;
        append = false;
        setPage(undefined);
        result = await client.search<SearchPage>(input.q,input.filters,null);
      }
      setPage(previous => ({...result, items: append && previous ? [...previous.items,...result.items] : result.items}));
    } catch (error) {
      setErrorState({meta: error instanceof LibraryReadError ? error.metadata : undefined});
    } finally {
      active.current = false;
      setBusy(false);
    }
  }

  function submit(event: FormEvent) {
    event.preventDefault();
    if (active.current || !term.trim()) return;
    const input = {q: term.trim(), filters: {versions}};
    criteria.current = input;
    setTerm("");
    setPage(undefined);
    void search(input,null);
  }

  return <section className="library-panel"><h2>{copy.search}</h2>
    <form role="search" onSubmit={submit}>
      <label>{copy.searchTerm} <input value={term} onChange={event => setTerm(event.target.value)} maxLength={256}/></label>
      <label>{copy.versions} <select value={versions} onChange={event => setVersions(event.target.value)}>
        <option value="latest">{copy.latestVersions}</option><option value="all">{copy.allVersions}</option>
      </select></label>
      <button disabled={busy || !term.trim()}>{copy.search}</button>
    </form>
    {errorState && <ErrorCard message={copy.searchFailed} error={errorState.meta} />}
    {page && <><p role="status">{copy.matches} {page.total_matches} · {copy.indexState[page.index.state] ?? copy.indexState.unknown}</p>
      <ul>{page.items.map((hit,index) => {
        const path = k2Id(hit.document_id) && k2Id(hit.version_id) ?
          "/documents/"+hit.document_id+"/versions/"+hit.version_id+
          (consolePage(hit.page_path) ? "?"+new URLSearchParams({page:hit.page_path}) : "") : undefined;
        return <li key={index}>{path ?
          <a href={base+path} onClick={event => {
            if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
            event.preventDefault(); open(path);
          }}>{hit.title ?? copy.untitled}</a> : hit.title ?? copy.untitled}{hit.snippet && <p>{hit.snippet}</p>}</li>;
      })}</ul>
      {page.next_cursor && <button type="button" disabled={busy} onClick={() => {
        if (criteria.current) void search(criteria.current,page.next_cursor);
      }}>{copy.more}</button>}
    </>}
  </section>;
}
