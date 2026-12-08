import {useQuery} from "@tanstack/react-query";
import {useCallback, useEffect, useRef, useState} from "react";
import {DocsSyncError, docsLogLimit, type DocsSyncClient, type DocsSyncResult} from "./docs-sync-client";
import {cockpitCopy, docsSyncCopy as copy, manualToolCopy, toolRegistryCopy, workflowsCopy as worktreeCopy} from "./i18n/ko";
import {object, rows, text, type SanhoRead} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {workspacesKey} from "./settings";
import {readToolState, useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";

const reads = [
  {operation: "status"}, {operation: "log", cli: {Limit: docsLogLimit}}, {operation: "preview"}, {operation: "sync --inspect"},
] satisfies SanhoRead[];

function errorMessage(error: unknown) {
  if (!(error instanceof DocsSyncError)) return copy.errors.failed;
  switch (error.status) {
    case 400: return copy.errors.invalid;
    case 403: return copy.errors.denied;
    case 409: return copy.errors.incompatible;
    case 502:
      if (error.code === "v1_workspace") return copy.errors.v1Workspace;
      if (error.code === "registry_lock_timeout") return copy.errors.registryLock;
      if (error.code === "output_overflow") return copy.errors.overflow;
      return copy.errors.upstream;
    case 503: return copy.errors.unavailable;
    default: return copy.errors.failed;
  }
}

function Field({label, value}: {label: string; value: unknown}) {
  if (typeof value !== "number" && !text(value)) return null;
  return <><dt>{label}</dt><dd>{typeof value === "number" ? value : <UntrustedText text={text(value)} />}</dd></>;
}

function Paths({label, value}: {label: string; value: unknown}) {
  if (!Array.isArray(value)) return null;
  const paths = value.filter((path): path is string => typeof path === "string");
  return <><dt>{label}</dt><dd>{paths.length === 0 ? copy.noneReported :
    <ul>{paths.map((path, i) => <li key={i}><UntrustedText text={path} /></li>)}</ul>}</dd></>;
}

function Canonical({value}: {value: unknown}) {
  const canonical = object(value);
  return canonical && <>
    {canonical.empty === false && <Field label={copy.canonicalHead} value={canonical.head} />}
    {canonical.fetched_ever === true && <Field label={copy.age} value={canonical.data_age_seconds} />}
  </>;
}

function Status({data}: {data: Record<string, unknown>}) {
  const relation = object(data.relation);
  const publication = object(data.publication);
  const preview = object(data.sync_preview);
  const workingCopy = object(data.working_copy);
  const siblings = rows(data.siblings);
  return <>
    <dl className="read-observation-fields">
      {data.base === null ? <Field label={copy.base} value={copy.noBase} /> : <Field label={copy.base} value={object(data.base)?.commit} />}
      <Canonical value={data.canonical} />
      {relation?.known === true && <>
        <Field label={copy.behind} value={relation.behind} />
        <Field label={copy.ahead} value={relation.ahead} />
      </>}
      {publication?.known === true && typeof publication.pending === "boolean" &&
        <Field label={copy.publication} value={publication.pending ? copy.pending : copy.noPending} />}
      {preview?.known === true && <>
        {typeof preview.clean === "boolean" && <Field label={copy.syncPreview} value={preview.clean ? copy.noConflicts : copy.hasConflicts} />}
        <Paths label={copy.conflicts} value={preview.conflicts} />
      </>}
      {workingCopy?.known === true && typeof workingCopy.docs_clean === "boolean" &&
        <Field label={copy.workingCopy} value={workingCopy.docs_clean ? copy.clean : copy.changed} />}
    </dl>
    {Array.isArray(data.siblings) && <>
      <h3>{copy.siblings}</h3>
      {siblings.length === 0 ? <p>{copy.noneReported}</p> : <ul className="checks-records">{siblings.map((sibling, i) =>
        <li key={i}><dl className="read-observation-fields">
          <Field label={copy.siblingBase} value={sibling.base_commit} />
          <Field label={copy.siblingMine} value={sibling.vs_mine} />
          <Field label={copy.siblingHead} value={sibling.vs_head} />
          <Field label={copy.siblingUpdated} value={sibling.last_updated_at} />
        </dl></li>)}</ul>}
    </>}
  </>;
}

function Inspect({data}: {data: Record<string, unknown>}) {
  const labels = copy.inspect;
  const note = object(data.note);
  const comparison = object(data.comparison);
  const continuation = object(data.continuation);
  const checks = rows(data.checks);
  return <>
    <dl className="read-observation-fields">
      <Field label={labels.state} value={data.state} />
      <Field label={labels.head} value={data.head} />
    </dl>
    {note && <><h3>{labels.note}</h3><dl className="read-observation-fields">
      <Field label={labels.entryHead} value={note.entry_head} />
      <Field label={labels.entryTree} value={note.entry_docs_tree} />
      <Field label={labels.mergedTree} value={note.merged_tree} />
      <Field label={labels.previousBase} value={object(note.previous_base)?.commit} />
      <Field label={labels.previousBaseTree} value={object(note.previous_base)?.tree} />
      <Field label={labels.target} value={object(note.target)?.commit} />
      <Field label={labels.targetTree} value={object(note.target)?.tree} />
      <Paths label={copy.conflicts} value={note.conflicts} />
    </dl></>}
    {checks.length > 0 && <><h3>{labels.checks}</h3><ul className="checks-records">{checks.map((check, i) =>
      <li key={i}><dl className="read-observation-fields">
        <Field label={labels.checks} value={check.name} />
        <Field label={labels.state} value={check.state} />
        <Field label={labels.reason} value={check.reason} />
        <Paths label={labels.paths} value={check.paths} />
      </dl></li>)}</ul></>}
    {comparison && <><h3>{labels.comparison}</h3><dl className="read-observation-fields">
      <Field label={labels.expectedTree} value={comparison.expected_tree} />
      <Field label={labels.actualTree} value={comparison.actual_tree} />
      <Paths label={labels.allowedChanges} value={comparison.allowed_changes} />
      <Paths label={labels.unexpectedChanges} value={comparison.unexpected_changes} />
    </dl></>}
    {continuation && <><h3>{labels.continuation}</h3><dl className="read-observation-fields">
      {typeof continuation.ready === "boolean" && <Field label={labels.state} value={continuation.ready ? labels.ready : labels.notReady} />}
      <Field label={labels.recoveryId} value={continuation.recovery_id} />
      <Field label={labels.reason} value={continuation.reason} />
      <Paths label={labels.paths} value={continuation.paths} />
    </dl></>}
  </>;
}

export function DocsSyncObservation({read, result}: {read: SanhoRead; result: DocsSyncResult}) {
  if (result.state === "empty") return <p className="read-banner" role="status">{copy.empty}</p>;
  const {data, observed_at} = result;
  const entries = read.operation === "log" ? rows(data.entries) : [];
  return <section>
    <h2>{copy.reads[read.operation]}</h2>
    <p className="checks-observed">{copy.observedAt} <time dateTime={observed_at}><UntrustedText text={observed_at} /></time></p>
    {read.operation === "status" && <Status data={data} />}
    {read.operation === "preview" && <>
      {data.blocked === true && <p className="read-banner" role="status">{copy.blocked}</p>}
      <dl className="read-observation-fields">
        <Field label={copy.tip} value={data.tip} />
        <Field label={copy.verdict} value={data.verdict} />
        <Canonical value={data.canonical} />
        <Paths label={copy.conflicts} value={data.conflicts} />
      </dl>
    </>}
    {read.operation === "log" && <>
      {data.fetched_ever === true && <dl className="read-observation-fields"><Field label={copy.age} value={data.data_age_seconds} /></dl>}
      {entries.length >= read.cli.Limit && <p role="status">{copy.logCap(read.cli.Limit)}</p>}
      {entries.length === 0 ? <p>{copy.noneReported}</p> : <ol className="checks-records">{entries.slice(0, read.cli.Limit).map((entry, i) =>
        <li key={i}>
          <p><UntrustedText text={text(entry.subject)} /></p>
          <dl className="read-observation-fields">
            <Field label={copy.commit} value={entry.commit} />
            <Field label={copy.applicationCommit} value={object(entry.source)?.application_commit} />
          </dl>
        </li>)}</ol>}
    </>}
    {read.operation === "sync --inspect" && <Inspect data={data} />}
  </section>;
}

function WorktreeReads({client, workspace, selected, blocked}: {client: DocsSyncClient; workspace: string; selected: string; blocked: boolean}) {
  const [observation, setObservation] = useState<{read: SanhoRead; result: DocsSyncResult}>();
  const [error, setError] = useState<string>();
  const [pending, setPending] = useState(false);
  const active = useRef<AbortController>(undefined);
  useEffect(() => () => active.current?.abort(), [client]);

  async function load(read: SanhoRead) {
    if (blocked || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    const {signal} = controller;
    setPending(true);
    setError(undefined);
    try {
      const result = await client.invoke(workspace, selected, read, signal);
      if (!signal.aborted) setObservation({read, result});
    } catch (error) {
      if (!signal.aborted) setError(errorMessage(error));
    } finally {
      if (active.current === controller) active.current = undefined;
      if (!signal.aborted) setPending(false);
    }
  }

  return <>
    <div className="checks-controls">
      {reads.map(read => <button key={read.operation} type="button" disabled={blocked || pending}
        onClick={() => void load(read)}>{copy.reads[read.operation]}</button>)}
      {observation && <button type="button" disabled={blocked || pending} onClick={() => void load(observation.read)}>{copy.refresh}</button>}
    </div>
    {pending && <p role="status">{worktreeCopy.loading}</p>}
    {error && <p className="read-error" role="status">{error}</p>}
    {observation && <DocsSyncObservation {...observation} />}
  </>;
}

type InventoryState = {inventory?: Awaited<ReturnType<DocsSyncClient["list"]>>; selected?: string; pending?: boolean; error?: boolean};

function WorkspaceDocsSync({clients, client, workspace}: {clients: ReadClients; client: DocsSyncClient; workspace: string}) {
  const tools = useToolHealth(clients, "sanho", workspace, {manual: true});
  const state = readToolState(tools, "sanho");
  const [view, setView] = useState<InventoryState>({pending: true});
  const active = useRef<AbortController>(undefined);
  const list = useCallback(async () => {
    if (active.current && !active.current.signal.aborted) return;
    const controller = new AbortController();
    active.current = controller;
    const {signal} = controller;
    setView(previous => ({...previous, pending: true, error: false}));
    try {
      const inventory = await client.list(workspace, signal);
      if (signal.aborted) return;
      setView(previous => ({inventory, selected: inventory.rows.find(row => row.ref === previous.selected)?.ref ??
        inventory.rows.find(row => row.ref === inventory.current)?.ref ?? inventory.rows[0]?.ref ?? ""}));
    } catch {
      if (!signal.aborted) setView(previous => ({...previous, pending: false, error: true}));
    } finally {
      if (active.current === controller) active.current = undefined;
    }
  }, [client, workspace]);
  useEffect(() => {
    let retired = false;
    queueMicrotask(() => {if (!retired) void list();});
    return () => {retired = true; active.current?.abort();};
  }, [list]);

  return <>
    {state && <p className="read-banner" role="status">{manualToolCopy[state]}</p>}
    <div className="checks-controls">
      <button type="button" disabled={tools.isFetching} onClick={() => void tools.refetch()}>{toolRegistryCopy.retry}</button>
      <button type="button" disabled={view.pending} onClick={() => void list()}>{copy.refreshWorktrees}</button>
    </div>
    {view.pending && <p role="status">{worktreeCopy.loading}</p>}
    {view.error && <p className="read-error" role="status">{copy.worktreesFailed}</p>}
    {view.inventory?.rows.length === 0 && <p role="status">{copy.noWorktrees}</p>}
    {view.selected && <>
      <label>{worktreeCopy.worktrees} <select value={view.selected} disabled={view.pending}
        onChange={event => {const selected = event.target.value; setView(previous => ({...previous, selected}));}}>
        {view.inventory?.rows.map(row => <option key={row.ref} value={row.ref}><UntrustedText plain
          text={row.branch || (row.detached ? [worktreeCopy.detached, row.head.slice(0, 12)].filter(Boolean).join(" ") :
            row.primary ? worktreeCopy.primary : worktreeCopy.unnamed)} /></option>)}
      </select></label>
      <WorktreeReads key={view.selected} client={client} workspace={workspace} selected={view.selected}
        blocked={view.pending === true || state !== undefined && state !== "busy" && state !== "target_incompatible"} />
    </>}
  </>;
}

export function DocsSyncView({clients, client, workspace, onWorkspaceChange}: {
  clients: ReadClients; client: DocsSyncClient; workspace: string | undefined; onWorkspaceChange: (value: string) => void;
}) {
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: false,
    refetchOnWindowFocus: false, refetchOnReconnect: false});
  const choices = workspaces.data?.workspaces.filter(row => !row.hidden) ?? [];
  const selected = workspace ? choices.find(row => row.workspaceId === workspace)?.workspaceId : choices[0]?.workspaceId;
  return <section className="read-form-card read-observation">
    <h1>{cockpitCopy.areas["docs-sync"].label}</h1>
    <label>{worktreeCopy.workspace} <select value={selected ?? ""} onChange={event => onWorkspaceChange(event.target.value)}>
      <option value="" disabled>{worktreeCopy.chooseWorkspace}</option>
      {choices.map(choice => <option key={choice.workspaceId} value={choice.workspaceId}>
        <UntrustedText plain text={choice.displayName || worktreeCopy.workspace} />
      </option>)}
    </select></label>
    {workspaces.isPending && <p role="status">{worktreeCopy.loading}</p>}
    {workspaces.isError && <>
      <p className="read-error" role="status">{copy.workspacesFailed}</p>
      <button type="button" onClick={() => void workspaces.refetch()}>{worktreeCopy.retry}</button>
    </>}
    {workspaces.isSuccess && !selected && <p className="read-banner" role="status">
      {workspace ? worktreeCopy.reattach : copy.noWorkspaces}
    </p>}
    {selected && <WorkspaceDocsSync key={selected} clients={clients} client={client} workspace={selected} />}
  </section>;
}
