import {useEffect, useRef, useState, type FormEvent} from "react";
import {libraryConsoleCopy as copy} from "../i18n/ko";
import {k2Id} from "../read-router";
import {LibraryReadError, type ConsoleClient} from "./client";
import type {ConsoleNote, ConsolePage} from "./types";

export type LibraryRefresh = (work: (type: string) => Promise<void>) => () => void;
type NoteVersion = {etag: string; revision: number};
type PendingNote = {key: string; text: string};
type NoteEditor = {id: string; version: NoteVersion; text: string; selectedText: string | null};

export function NoteText({note}: {note: Pick<ConsoleNote,"body" | "selected_text">}) {
  return <div className="library-note-text">{note.body === null ? <p>{copy.noteProtected}</p> : <p>{note.body}</p>}
    {note.selected_text !== null && <blockquote>{note.selected_text}</blockquote>}
  </div>;
}

export function LibraryNotes({client, version, document, register, onDelete}: {
  client: ConsoleClient; version: string; document: string; register: LibraryRefresh; onDelete?: ((id:string) => void) | undefined;
}) {
  const [page,setPage] = useState<ConsolePage<ConsoleNote>>();
  const [history,setHistory] = useState<{id: string; page: ConsolePage<ConsoleNote>}>();
  const [editor,setEditor] = useState<NoteEditor>();
  const [draft,setDraft] = useState("");
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState("");
  const [pendingCreate,setPendingCreate] = useState<PendingNote>();
  const writing = useRef(false);
  const generation = useRef(0);
  const annotationList = "/versions/"+version+"/annotations";
  function notePath(id: string) {
    if (!k2Id(id)) throw Error("Invalid Note ID");
    return "/annotations/"+id;
  }
  async function load(cursor: string | null = null) {
    const ticket = ++generation.current;
    const next = await client.read<ConsolePage<ConsoleNote>>(annotationList+(cursor ? "?"+new URLSearchParams({cursor}) : ""));
    if (ticket === generation.current) setPage(previous => ({
      ...next,items:(cursor ? [...previous?.items ?? [],...next.items] : next.items).filter(note => note.document_id===document),
    }));
    return next;
  }

  useEffect(() => {
    const refresh = async () => {
      try { await load(); }
      catch { setError(copy.notesFailed); }
    };
    void refresh();
    return register(refresh);
  }, [client, version, document, register]);

  async function edit(id: string) {
    setError("");
    try {
      const note = await client.read<ConsoleNote>(notePath(id));
      if (note.editability !== "editable" || note.body === null || note.document_id !== document) {
        await load();
        setError(copy.noteProtected);
        return;
      }
      setEditor({id,version:{etag:note.etag,revision:note.revision},text:note.body,selectedText:note.selected_text});
      setDraft(note.body);
    } catch { setError(copy.notesFailed); }
  }

  async function showHistory(id: string, cursor?: string) {
    setError("");
    try {
      const result = await client.read<ConsolePage<ConsoleNote>>(notePath(id)+"/history"+(cursor ? "?"+new URLSearchParams({cursor}) : ""));
      setHistory(previous => ({id,page:{...result,items:(cursor && previous?.id===id ? [...previous.page.items,...result.items] : result.items)
        .filter(note=>note.document_id===document)}}));
    } catch { setError(copy.notesFailed); }
  }

  async function reconcileCreate({key}: PendingNote) {
    const [receipt,current] = await Promise.allSettled([
      client.read<{operation_id: string; state: string; result_metadata?: ConsoleNote}>("/operations/"+key),
      load(),
    ]);
    const notDelivered = current.status === "fulfilled" && receipt.status === "rejected" &&
      receipt.reason instanceof LibraryReadError && receipt.reason.status === 404 && receipt.reason.code === "NOT_FOUND";
    if (receipt.status === "fulfilled" && receipt.value.operation_id === key) {
      if (receipt.value.state === "failed") {
        setPendingCreate(undefined);
        setError(copy.notesFailed);
        return;
      }
      const id = receipt.value.result_metadata?.annotation_id;
      if (receipt.value.state === "completed" && k2Id(id) && current.status === "fulfilled") {
        const note = current.value.items.find(row => row.annotation_id === id) ??
          await client.read<ConsoleNote>(notePath(id)).catch(() => undefined);
        if (note?.annotation_id === id && note.document_id === document && note.anchor?.version_id === version) {
          setPendingCreate(undefined);
          setDraft("");
          return;
        }
      }
    }
    setError(copy.writeUncertain);
    return notDelivered;
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    if (writing.current) return;
    writing.current = true;
    setBusy(true);
    setError("");
    try {
      if (editor) {
        const reply = await client.mutate<ConsoleNote>("PATCH",notePath(editor.id),{
          action:"edit",body:draft,selected_text:editor.selectedText,context:null,context_ref:null,body_ref:null,
        },crypto.randomUUID(),editor.version.etag);
        if (reply.status === 202) setError(copy.writeUncertain);
        setEditor(undefined);
        setDraft("");
        await load();
      } else {
        // Only a fresh not-found outcome permits another submission of this draft.
        if (pendingCreate && !await reconcileCreate(pendingCreate)) return;
        const attempt = pendingCreate ?? {key:crypto.randomUUID(),text:draft};
        try {
          const reply = await client.mutate<ConsoleNote>("POST",annotationList,{
            body:attempt.text,selected_text:null,context:null,context_ref:null,body_ref:null,
            page_path:null,region_id:null,page_query:"",page_fragment:"",
          },attempt.key);
          if (reply.status === 201) {
            setPendingCreate(undefined);
            setError("");
            setDraft("");
            await load().catch(() => setError(copy.notesFailed));
            return;
          }
        } catch (error) {
          if (error instanceof LibraryReadError && error.status > 0 && error.status < 500 &&
              error.code !== "OUTCOME_UNKNOWN") {
            setPendingCreate(undefined);
            throw error;
          }
        }
        setPendingCreate(attempt);
        await reconcileCreate(attempt);
      }
    } catch {
      await load().catch(() => {});
      setEditor(undefined);
      setError(copy.notesFailed);
    } finally {
      writing.current = false;
      setBusy(false);
    }
  }

  return <section className="library-panel"><h2>{copy.notes}</h2>
    <ul>{page?.items.map(note => <li key={note.annotation_id}><NoteText note={note}/>
      <button type="button" disabled={busy || !!pendingCreate || note.editability !== "editable"} onClick={() => void edit(note.annotation_id)}>{copy.editNote}</button>
      {onDelete && note.editability === "editable" && <button type="button" disabled={busy || !!pendingCreate} onClick={() => onDelete(note.annotation_id)}>노트 삭제</button>}
      <button type="button" onClick={() => void showHistory(note.annotation_id)}>{copy.noteHistory}</button>
      {history?.id === note.annotation_id && <ul>{history.page.items.map(item => <li key={item.revision}><NoteText note={item}/></li>)}
        {history.page.next_cursor && <li><button type="button" onClick={() => void showHistory(note.annotation_id,history.page.next_cursor ?? undefined)}>{copy.more}</button></li>}
      </ul>}
    </li>)}</ul>
    {page?.next_cursor && <button type="button" onClick={() => void load(page.next_cursor).catch(() => setError(copy.notesFailed))}>{copy.more}</button>}
    <form onSubmit={save}>
      <label>{editor ? copy.editNote : copy.newNote} <textarea value={pendingCreate?.text ?? draft} readOnly={!!pendingCreate} onChange={event => setDraft(event.target.value)} maxLength={16000} /></label>
      <button disabled={busy || (editor ? draft === editor.text : draft === "")}>{copy.saveNote}</button>
      {editor && <button type="button" disabled={busy} onClick={() => {setEditor(undefined);setDraft("");}}>{copy.cancel}</button>}
    </form>
    {error && <p role="alert">{error}</p>}
  </section>;
}
