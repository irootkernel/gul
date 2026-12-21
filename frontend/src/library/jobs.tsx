import {useEffect, useRef, useState, type FormEvent, type MouseEvent} from "react";
import {CorrelationLinks} from "../components/correlation-links";
import {isStrictPublicContextRef, type CorrelationClient} from "../correlation-client";
import {correlationCopy, libraryConsoleCopy as copy} from "../i18n/ko";
import {k2Id} from "../read-router";
import {LibraryReadError, type ConsoleClient} from "./client";
import type {LibraryRefresh} from "./notes";
import type {ConsoleJob, LibraryFeatures} from "./types";

const terminal = (state: string) => state === "completed" || state === "failed" || state === "cancelled";

export function LibraryJobs({
  client,
  register,
  features,
  workspace = "",
  contextRef = "",
  onContextRefChange,
  selectedJobId,
  onSelectJob,
  correlationClient,
  navigate,
}: {
  client: ConsoleClient;
  register: LibraryRefresh;
  features?: LibraryFeatures | undefined;
  workspace?: string | undefined;
  contextRef?: string | undefined;
  onContextRefChange?: ((next: string) => void) | undefined;
  selectedJobId?: string | undefined;
  onSelectJob?: ((jobId: string | undefined) => void) | undefined;
  correlationClient?: CorrelationClient | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [rows,setRows] = useState<ConsoleJob[]>([]);
  const [offListJob, setOffListJob] = useState<ConsoleJob>();
  const [localSelectedId, setLocalSelectedId] = useState("");
  const [localContextRef, setLocalContextRef] = useState("");
  const controlledFilter = onContextRefChange !== undefined;
  const activeContextRef = features?.context_refs === true
    ? (controlledFilter
      ? (contextRef && isStrictPublicContextRef(contextRef) ? contextRef : "")
      : localContextRef)
    : "";
  const [filterInput, setFilterInput] = useState(activeContextRef);
  const [filterInvalid, setFilterInvalid] = useState(false);
  const [busy,setBusy] = useState(new Set<string>());
  const [error,setError] = useState("");
  const [cancelFailed,setCancelFailed] = useState(new Set<string>());
  const pending = useRef(new Map<string,{key: string; initial: Promise<void>}>());
  const refresh = useRef<Promise<void>>(undefined);
  const trailing = useRef(false);
  const lastLoadedAt = useRef(0);
  const debounceTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const activeContextRefLatest = useRef(activeContextRef);
  activeContextRefLatest.current = activeContextRef;

  const activeJobId = selectedJobId ?? localSelectedId;
  const activeJob = activeJobId
    ? (rows.find(row => row.job_id === activeJobId) ?? (offListJob?.job_id === activeJobId ? offListJob : undefined))
    : undefined;

  const prevContextRef = useRef(activeContextRef);
  if (prevContextRef.current !== activeContextRef) {
    prevContextRef.current = activeContextRef;
    setFilterInput(activeContextRef);
    setFilterInvalid(false);
  }

  function replace(job: ConsoleJob) {
    setRows(previous => previous.some(row => row.job_id===job.job_id) ?
      previous.map(row => row.job_id===job.job_id ? job : row) : [...previous,job]);
  }
  function finish(id: string) {
    pending.current.delete(id);
    setBusy(new Set(pending.current.keys()));
  }

  async function reconcile(id: string, key: string) {
    const [receipt,current] = await Promise.allSettled([
      client.read<{operation_id: string; state: string}>("/operations/"+key),
      client.read<ConsoleJob>("/jobs/"+id),
    ]);
    if (current.status === "rejected") throw current.reason;
    const job = current.value;
    replace(job);
    if (receipt.status === "fulfilled") {
      if (receipt.value.operation_id !== key) throw Error("Job acknowledgement mismatch");
      if (receipt.value.state === "failed") {
        setCancelFailed(previous => new Set(previous).add(id));
        finish(id);
        return;
      }
    }
    if (terminal(job.state)) finish(id);
    else if (receipt.status === "rejected" &&
      (!(receipt.reason instanceof LibraryReadError) || receipt.reason.code !== "OUTCOME_UNKNOWN")) throw receipt.reason;
  }

  function load() {
    if (debounceTimer.current !== undefined) {
      clearTimeout(debounceTimer.current);
      debounceTimer.current = undefined;
    }
    if (refresh.current) {
      trailing.current = true;
      return refresh.current;
    }
    refresh.current = (async () => {
      do {
        trailing.current = false;
        lastLoadedAt.current = Date.now();
        const ref = activeContextRefLatest.current;
        const path = ref ? "/jobs?" + new URLSearchParams({context_ref: ref}) : "/jobs";
        const {items} = await client.read<{items:ConsoleJob[]}>(path);
        lastLoadedAt.current = Date.now();
        setRows(previous => [...items,...previous.filter(row => pending.current.has(row.job_id) && !items.some(item=>item.job_id===row.job_id))]);
        for (const [id, cancel] of pending.current) {
          await cancel.initial;
          if (pending.current.has(id)) await reconcile(id,cancel.key);
        }
        setError("");
      } while (trailing.current);
    })().finally(() => {refresh.current=undefined;});
    return refresh.current;
  }

  useEffect(() => {
    void load().catch(() => setError(copy.jobsFailed));
    const unregister = register(async event => {
      if (event === "resync.required" || pending.current.size > 0) {
        try { await load(); }
        catch { setError(copy.jobsFailed); throw Error("Library jobs resync failed"); }
      } else {
        const elapsed = Date.now() - lastLoadedAt.current;
        if (elapsed < 150) {
          if (debounceTimer.current === undefined) {
            debounceTimer.current = setTimeout(() => {
              debounceTimer.current = undefined;
              void load().catch(() => setError(copy.jobsFailed));
            }, 150 - elapsed);
          }
          return;
        }
        void load().catch(() => setError(copy.jobsFailed));
      }
    });
    return () => {
      if (debounceTimer.current !== undefined) {
        clearTimeout(debounceTimer.current);
        debounceTimer.current = undefined;
      }
      unregister();
    };
  }, [client, register, activeContextRef]);

  // Amendment 3: off-list GET /api/v1/jobs/<id> fallback for deep-linked /maintenance/jobs/<id>.
  useEffect(() => {
    if (!selectedJobId || !k2Id(selectedJobId)) {
      setOffListJob(undefined);
      return;
    }
    if (rows.some(row => row.job_id === selectedJobId)) {
      setOffListJob(undefined);
      return;
    }
    let active = true;
    void client.read<ConsoleJob>("/jobs/" + encodeURIComponent(selectedJobId)).then(job => {
      if (active) setOffListJob(job);
    }).catch(() => {});
    return () => { active = false; };
  }, [client, selectedJobId, rows]);

  function selectJob(jobId: string | undefined) {
    if (onSelectJob) onSelectJob(jobId);
    else setLocalSelectedId(jobId ?? "");
  }

  function applyFilter(event: FormEvent) {
    event.preventDefault();
    const trimmed = filterInput.trim();
    if (!trimmed) {
      setFilterInvalid(false);
      if (controlledFilter) onContextRefChange?.("");
      else setLocalContextRef("");
      return;
    }
    if (!isStrictPublicContextRef(trimmed)) {
      setFilterInvalid(true);
      return;
    }
    setFilterInvalid(false);
    if (controlledFilter) onContextRefChange?.(trimmed);
    else setLocalContextRef(trimmed);
  }

  function cancel(job: ConsoleJob) {
    if (!k2Id(job.job_id) || terminal(job.state) || pending.current.has(job.job_id)) return;
    const key = crypto.randomUUID();
    const path = "/jobs/"+job.job_id;
    setCancelFailed(previous => {
      const next = new Set(previous);
      next.delete(job.job_id);
      return next;
    });
    const initial = (async () => {
      try {
        const reply = await client.mutate<ConsoleJob | {operation_id:string}>("POST",path+"/cancel",{},key);
        if (reply.status === 200 && "job_id" in reply.data && reply.data.job_id === job.job_id) {
          replace(reply.data);
          if (terminal(reply.data.state)) finish(job.job_id);
          return;
        }
        if (reply.status !== 202 || !("operation_id" in reply.data) || reply.data.operation_id !== key) throw Error("Job acknowledgement mismatch");
      } catch { setError(copy.writeUncertain); }
      try { await reconcile(job.job_id,key); }
      catch { setError(copy.writeUncertain); }
    })();
    pending.current.set(job.job_id,{key,initial});
    setBusy(new Set(pending.current.keys()));
    setError("");
  }

  const showFilter = Boolean(onContextRefChange) && features?.context_refs === true;

  return <section className="library-panel"><h2>{copy.jobs}</h2>
    <button type="button" onClick={() => void load().catch(() => setError(copy.jobsFailed))}>{copy.refreshJobs}</button>
    {showFilter && <form className="gul-corr-filter" onSubmit={applyFilter} data-library-context-filter="jobs">
      <label className="read-field">
        <span>{correlationCopy.libraryFilter.label}</span>
        <input
          type="text"
          value={filterInput}
          placeholder={correlationCopy.libraryFilter.placeholder}
          aria-invalid={filterInvalid || undefined}
          onChange={e => { setFilterInput(e.target.value); setFilterInvalid(false); }}
        />
      </label>
      <button type="submit">{correlationCopy.libraryFilter.apply}</button>
      {(filterInput !== "" || Boolean(activeContextRef)) && (
        <button type="button" onClick={() => {
          setFilterInput("");
          setFilterInvalid(false);
          if (controlledFilter) onContextRefChange?.("");
          else setLocalContextRef("");
        }}>
          {correlationCopy.libraryFilter.clear}
        </button>
      )}
      {filterInvalid && <p className="gul-corr-filter-error" role="status" data-context-filter-error="true">
        {correlationCopy.libraryFilter.invalid}
      </p>}
    </form>}
    {error && <p role="alert">{error}</p>}
    <ul>{rows.map(job => {
      const selected = activeJobId === job.job_id;
      if (!correlationClient) {
        return <li key={job.job_id}>{job.kind} · {copy.jobState[job.state] ?? copy.jobsFailed}{" "}
          {cancelFailed.has(job.job_id) && <span role="alert">{copy.cancelFailed} </span>}
          {busy.has(job.job_id) ? <span role="status">{copy.awaitingCancel}</span> :
            !terminal(job.state) && !job.cancel_requested && <button type="button" onClick={() => void cancel(job)}>{copy.cancelJob}</button>}
        </li>;
      }
      return <li key={job.job_id} data-library-job-id={job.job_id} className={selected ? "gul-corr-highlight" : undefined}>
        <button type="button" aria-expanded={selected} onClick={() => selectJob(selected ? undefined : job.job_id)}>
          {job.kind} · {copy.jobState[job.state] ?? copy.jobsFailed}
        </button>{" "}
        {cancelFailed.has(job.job_id) && <span role="alert">{copy.cancelFailed} </span>}
        {busy.has(job.job_id) ? <span role="status">{copy.awaitingCancel}</span> :
          !terminal(job.state) && !job.cancel_requested && <button type="button" onClick={() => void cancel(job)}>{copy.cancelJob}</button>}
      </li>;
    })}</ul>
    {activeJob && correlationClient && <div data-library-job-detail={activeJob.job_id}>
      <p className="gul-corr-note">{activeJob.kind} · {copy.jobState[activeJob.state] ?? activeJob.state} · <span className="gul-corr-mono">{activeJob.job_id}</span></p>
      <CorrelationLinks
        client={correlationClient}
        request={{
          tool: "haeryong",
          kind: "job",
          record_id: activeJob.job_id,
          ...(workspace ? {workspace_id: workspace} : {}),
          active_tool: "haeryong",
        }}
        enabled={true}
        navigate={navigate}
        currentLibraryWorkspace={workspace}
      />
    </div>}
  </section>;
}
