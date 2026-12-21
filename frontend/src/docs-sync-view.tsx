import {useQuery} from "@tanstack/react-query";
import {useCallback, useEffect, useRef, useState, type MouseEvent} from "react";
import {AnchorCorrelationTrigger} from "./components/correlation-links";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {SubTabs} from "./components/sub-tabs";
import {Timestamp} from "./components/timestamp";
import {WorkspacePicker} from "./components/workspace-picker";
import {WorktreePicker} from "./components/worktree-picker";
import type {CorrelationClient} from "./correlation-client";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import {DocsSyncError, docsLogLimit, type DocsSyncClient, type DocsSyncResult} from "./docs-sync-client";
import {DocsSyncWatch, docsSyncWorktreePageSize, initialDocsSyncWatch, nextDocsSyncSeq, type DocsSyncPollEntry, type DocsSyncWatchState} from "./docs-sync-watch";
import {cockpitCopy, docsSyncCopy as copy, manualToolCopy, toolRegistryCopy, workflowsCopy as worktreeCopy} from "./i18n/ko";
import {object, rows, text, type SanhoRead} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import type {CockpitDeepLink} from "./read-router";
import {workspacesKey} from "./settings";
import {readToolState, useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";

const statusRead: SanhoRead = {operation: "status"};
const reads = [
  statusRead, {operation: "log", cli: {Limit: docsLogLimit}}, {operation: "preview"}, {operation: "sync --inspect"},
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

function SiblingsReason({reason}: {reason: string}) {
  if (Object.hasOwn(copy.siblingsReasons, reason)) return <>{copy.siblingsReasons[reason]}</>;
  return <UntrustedText text={reason} />;
}

function Field({label, value}: {label: string; value: unknown}) {
  if (typeof value !== "number" && !text(value)) return null;
  return <><dt>{label}</dt><dd>{typeof value === "number" ? value : <UntrustedText text={text(value)} />}</dd></>;
}

function Paths({label, value}: {label: string; value: unknown}) {
  if (!Array.isArray(value)) return null;
  const paths = value.filter((path): path is string => typeof path === "string");
  return <><dt>{label}</dt><dd>{paths.length === 0 ? copy.noneReported :
    <ul className="gul-list-stack">{paths.map((path, i) => <li key={i}><UntrustedText text={path} /></li>)}</ul>}</dd></>;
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
  const siblingsStatus = object(data.siblings_status);
  const siblingsKnown = siblingsStatus?.known;
  const siblingsReason = text(siblingsStatus?.reason);
  const showSiblings = Array.isArray(data.siblings) || siblingsStatus !== undefined;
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
    {showSiblings && <>
      <h3>{copy.siblings}</h3>
      {siblingsKnown === false ? (
        <p className="read-banner" role="status">
          {copy.siblingsUnavailable}{siblingsReason && <> · <SiblingsReason reason={siblingsReason} /></>}
        </p>
      ) : <>
        {siblingsReason && <p className="read-banner" role="status">
          {copy.siblingsNotice}: <SiblingsReason reason={siblingsReason} />
        </p>}
        {siblings.length === 0 ? <p>{copy.noneReported}</p> : <ul className="checks-records">{siblings.map((sibling, i) =>
          <li key={i}><dl className="read-observation-fields">
            <Field label={copy.siblingBase} value={sibling.base_commit} />
            <Field label={copy.siblingMine} value={sibling.vs_mine} />
            <Field label={copy.siblingHead} value={sibling.vs_head} />
            <Field label={copy.siblingUpdated} value={sibling.last_updated_at} />
          </dl></li>)}</ul>}
      </>}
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
    {checks.length > 0 && <><h3>{labels.checks}</h3><ul className="gul-list-stack checks-records">{checks.map((check, i) =>
      <li key={i} className="gul-card"><dl className="read-observation-fields">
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

export function DocsSyncObservation({read, result, workspace, worktreeRef, targetEntry, correlationClient, navigate}: {
  read: SanhoRead; result: DocsSyncResult;
  workspace?: string | undefined; worktreeRef?: string | undefined; targetEntry?: string | undefined;
  correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  if (result.state === "empty") return <EmptyCard message={copy.empty} />;
  const {data, observed_at} = result;
  const entries = read.operation === "log" ? rows(data.entries) : [];
  return <section className="gul-card">
    <h2>{copy.reads[read.operation]}</h2>
    <p className="checks-observed">{copy.observedAt} <Timestamp value={observed_at} mode="utc" /></p>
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
      {entries.length === 0 ? <EmptyCard message={copy.noneReported} /> : <ol className="gul-list-stack checks-records">{entries.slice(0, read.cli.Limit).map((entry, i) => {
        const entryCommit = text(entry.commit);
        const appCommit = object(entry.source)?.application_commit;
        const highlighted = Boolean(targetEntry && entryCommit === targetEntry);
        return <li key={i} className={`gul-card${highlighted ? " gul-corr-highlight" : ""}`} data-docs-sync-entry={entryCommit || undefined}>
          <p><UntrustedText text={text(entry.subject)} /></p>
          <dl className="read-observation-fields">
            <Field label={copy.commit} value={entry.commit} />
            <Field label={copy.applicationCommit} value={appCommit} />
          </dl>
          <AnchorCorrelationTrigger
            client={correlationClient}
            commitSha={appCommit}
            workspaceId={workspace}
            worktreeRef={worktreeRef}
            activeTool="sanho"
            navigate={navigate}
          />
        </li>;
      })}</ol>}
    </>}
    {read.operation === "sync --inspect" && <Inspect data={data} />}
  </section>;
}

function polledStatusResult(entry: DocsSyncPollEntry | undefined): {result: DocsSyncResult; observedAt?: string | undefined} | undefined {
  if (!entry || !("type" in entry)) return undefined;
  if (entry.state === "empty") return {result: {state: "empty"}, observedAt: entry.observed_at};
  if ((entry.state === "current" || entry.state === "stale") && entry.data && entry.observed_at) {
    return {result: {state: "current", data: entry.data, observed_at: entry.observed_at}, observedAt: entry.observed_at};
  }
  return undefined;
}

function pollNotice(entry: DocsSyncPollEntry | undefined): string | undefined {
  if (!entry) return undefined;
  if (!("type" in entry)) return copy.pollStates.resync;
  if (entry.state === "current" || entry.state === "empty") return undefined;
  if (entry.errorCode === "registry_lock_timeout") return copy.errors.registryLock;
  if (entry.errorCode === "v1_workspace") return copy.errors.v1Workspace;
  return copy.pollStates[entry.state];
}

function WorktreeReads({client, workspace, selected, blocked, polled, target, correlationClient, navigate}: {
  client: DocsSyncClient; workspace: string; selected: string; blocked: boolean; polled?: DocsSyncPollEntry | undefined;
  target?: CockpitDeepLink | undefined; correlationClient?: CorrelationClient | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [observation, setObservation] = useState<{read: SanhoRead; result: DocsSyncResult; receivedSeq: number}>();
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata}>();
  const [pending, setPending] = useState(false);
  const active = useRef<AbortController>(undefined);
  const appliedLogTarget = useRef("");
  useEffect(() => () => active.current?.abort(), [client]);

  const load = useCallback(async (read: SanhoRead) => {
    if (blocked || active.current) return;
    const controller = new AbortController();
    active.current = controller;
    const {signal} = controller;
    setPending(true);
    setError(undefined);
    try {
      const result = await client.invoke(workspace, selected, read, signal);
      if (!signal.aborted) setObservation({read, result, receivedSeq: nextDocsSyncSeq()});
    } catch (cause) {
      if (!signal.aborted) setError({message: errorMessage(cause), ...(cause instanceof DocsSyncError && cause.metadata ? {meta: cause.metadata} : {})});
    } finally {
      if (active.current === controller) active.current = undefined;
      if (!signal.aborted) setPending(false);
    }
  }, [blocked, client, workspace, selected]);

  // Amendment 4: auto-load log on deep-link only when !blocked and selected matches target.worktree (if specified).
  useEffect(() => {
    if (blocked || target?.view !== "log") return;
    if (target.worktree && selected !== target.worktree) return;
    const token = `${selected}:${target.entry ?? ""}`;
    if (appliedLogTarget.current === token) return;
    appliedLogTarget.current = token;
    const logRead = reads.find(r => r.operation === "log");
    if (logRead) void load(logRead);
  }, [blocked, selected, target?.view, target?.worktree, target?.entry, load]);

  // Live background status frames never clobber an explicit log/preview/sync --inspect view.
  const polledStatus = polledStatusResult(polled);
  const displayObservation = (() => {
    if (observation && observation.read.operation !== "status") return observation;
    if (!polledStatus) return observation;
    if (!observation) return {read: statusRead, result: polledStatus.result};
    if (polledStatus.result.state === "current") {
      if (observation.result.state === "empty") {
        if (polled && "type" in polled && polled.state === "current" &&
          polled.receivedSeq !== undefined && polled.receivedSeq > observation.receivedSeq) {
          return {read: statusRead, result: polledStatus.result};
        }
        return observation;
      }
      if (Date.parse(polledStatus.result.observed_at) >= Date.parse(observation.result.observed_at)) {
        return {read: statusRead, result: polledStatus.result};
      }
      return observation;
    }
    if (polledStatus.result.state === "empty") {
      if (observation.result.state === "empty") return {read: statusRead, result: polledStatus.result};
      if (polledStatus.observedAt && Date.parse(polledStatus.observedAt) >= Date.parse(observation.result.observed_at)) {
        return {read: statusRead, result: polledStatus.result};
      }
    }
    return observation;
  })();
  const showPollBanner = (() => {
    if (observation && observation.read.operation !== "status") return false;
    if (!polled) return false;
    if (!observation) return true;
    if (polled.receivedSeq !== undefined) {
      return polled.receivedSeq > observation.receivedSeq;
    }
    if (!("type" in polled) || observation.result.state !== "current") return true;
    return !polled.observed_at || Date.parse(polled.observed_at) >= Date.parse(observation.result.observed_at);
  })();
  const banner = showPollBanner ? pollNotice(polled) : undefined;

  return <>
    <SubTabs
      label={cockpitCopy.areas["docs-sync"].label}
      activeId={displayObservation?.read.operation ?? ""}
      onChange={operation => {
        const match = reads.find(read => read.operation === operation);
        if (match && !blocked && !pending) void load(match);
      }}
      items={reads.map(read => ({id: read.operation, label: copy.reads[read.operation], disabled: blocked || pending}))}
    />
    {displayObservation && <div className="gul-toolbar">
      <button type="button" disabled={blocked || pending}
        onClick={() => void load(displayObservation.read)}>{copy.refresh}</button>
    </div>}
    {pending && <p role="status">{worktreeCopy.loading}</p>}
    {error && <ErrorCard message={error.message} error={error.meta} />}
    {banner && <p className="read-banner" role="status">{banner}</p>}
    {displayObservation && <DocsSyncObservation {...displayObservation} workspace={workspace} worktreeRef={selected}
      targetEntry={!target?.worktree || selected === target.worktree ? target?.entry : undefined}
      correlationClient={correlationClient} navigate={navigate} />}
  </>;
}

type InventoryState = {inventory?: Awaited<ReturnType<DocsSyncClient["list"]>>; selected?: string; pending?: boolean; error?: boolean; errorMeta?: ObservedErrorMetadata | undefined};

function WorkspaceDocsSync({clients, client, workspace, target, navigate}: {
  clients: ReadClients; client: DocsSyncClient; workspace: string;
  target?: CockpitDeepLink | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const tools = useToolHealth(clients, "sanho", workspace, {manual: true});
  const state = readToolState(tools, "sanho");
  const sanhoRow = tools.data?.tools.find(row => row.toolId === "sanho");
  const pollingEnabled = sanhoRow?.pollingEnabled === true &&
    (state === undefined || state === "busy" || state === "target_incompatible");
  const [view, setView] = useState<InventoryState>({pending: true});
  const [watchState, setWatchState] = useState<DocsSyncWatchState>(initialDocsSyncWatch);
  const [watchRestart, setWatchRestart] = useState(0);
  const watchObservations = useRef<ReadonlyMap<string, DocsSyncPollEntry>>(new Map());
  watchObservations.current = watchState.observations;
  const active = useRef<AbortController>(undefined);
  const recheckHealth = useRef(tools.refetch);
  recheckHealth.current = tools.refetch;
  const preferredWorktreeRef = useRef(target?.worktree ?? "");
  preferredWorktreeRef.current = target?.worktree ?? "";
  const appliedWorktreeRef = useRef("");
  const list = useCallback(async () => {
    if (active.current && !active.current.signal.aborted) return;
    const controller = new AbortController();
    active.current = controller;
    const {signal} = controller;
    setView(previous => ({...previous, pending: true, error: false, errorMeta: undefined}));
    try {
      const inventory = await client.list(workspace, signal);
      if (signal.aborted) return;
      const preferred = preferredWorktreeRef.current;
      const matchedPreferred = preferred && appliedWorktreeRef.current !== preferred
        ? inventory.rows.find(row => row.ref === preferred)?.ref
        : undefined;
      if (matchedPreferred) appliedWorktreeRef.current = preferred;
      setView(previous => ({
        inventory,
        selected: inventory.rows.find(row => row.ref === previous.selected)?.ref ??
          matchedPreferred ??
          inventory.rows.find(row => row.ref === inventory.current)?.ref ?? inventory.rows[0]?.ref ?? "",
      }));
    } catch (cause) {
      if (!signal.aborted) setView(previous => ({...previous, pending: false, error: true, errorMeta: cause instanceof DocsSyncError ? cause.metadata : undefined}));
    } finally {
      if (active.current === controller) active.current = undefined;
    }
  }, [client, workspace]);
  useEffect(() => {
    let retired = false;
    queueMicrotask(() => {if (!retired) void list();});
    return () => {retired = true; active.current?.abort();};
  }, [list]);
  // B3: apply deep-link target?.worktree at most once per target value so manual WorktreePicker picks never snap back.
  useEffect(() => {
    const want = target?.worktree ?? "";
    if (!want) {
      appliedWorktreeRef.current = "";
      return;
    }
    if (!view.inventory || appliedWorktreeRef.current === want) return;
    if (view.inventory.rows.some(row => row.ref === want)) {
      appliedWorktreeRef.current = want;
      setView(previous => (previous.selected === want ? previous : {...previous, selected: want}));
    }
  }, [target?.worktree, view.inventory]);

  const rowsList = view.inventory?.rows ?? [];
  const selectedRef = view.selected ?? "";
  const selectedIndex = rowsList.findIndex(row => row.ref === selectedRef);
  const pageOffset = selectedIndex >= 0 ? selectedIndex - selectedIndex % docsSyncWorktreePageSize : 0;
  const visibleRefsKey = rowsList.slice(pageOffset, pageOffset + docsSyncWorktreePageSize).map(row => row.ref).join(",");

  const documentFocus = useDocumentFocus();
  const focusRef = useRef(documentFocus);
  focusRef.current = documentFocus;
  const watchRef = useRef<DocsSyncWatch | undefined>(undefined);

  useEffect(() => {
    if (!pollingEnabled || !selectedRef || !visibleRefsKey) {
      watchObservations.current = new Map();
      setWatchState(initialDocsSyncWatch);
      return;
    }
    const visibleRefs = visibleRefsKey.split(",");
    const controller = new DocsSyncWatch(client, workspace, selectedRef, visibleRefs, focusRef.current, setWatchState, () => {
      void recheckHealth.current();
      void list();
    }, watchObservations.current);
    watchRef.current = controller;
    controller.start();
    return () => {
      controller.stop();
      watchRef.current = undefined;
    };
  }, [pollingEnabled, client, workspace, selectedRef, visibleRefsKey, list, watchRestart]);
  useEffect(() => {
    watchRef.current?.focus(documentFocus);
  }, [documentFocus]);

  return <>
    {state && (tools.isError
      ? <ErrorCard message={manualToolCopy[state]} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />
      : <p className="read-banner" role="status">{manualToolCopy[state]}</p>)}
    {!state && watchState.status === "incompatible" && <ErrorCard message={copy.pollStates.incompatible} error={watchState.error} />}
    {!state && watchState.status === "unavailable" && <ErrorCard message={copy.pollStates.unavailable} error={watchState.error} />}
    <div className="gul-toolbar">
      <button type="button" disabled={tools.isFetching} onClick={() => {void tools.refetch(); setWatchRestart(n => n + 1);}}>{toolRegistryCopy.retry}</button>
      <button type="button" disabled={view.pending} onClick={() => void list()}>{copy.refreshWorktrees}</button>
    </div>
    {view.pending && <p role="status">{worktreeCopy.loading}</p>}
    {view.error && <ErrorCard message={copy.worktreesFailed} error={view.errorMeta} />}
    {view.inventory?.rows.length === 0 && <EmptyCard message={copy.noWorktrees} />}
    {view.selected && <>
      <WorktreePicker
        mode="select"
        label={worktreeCopy.worktrees}
        worktrees={view.inventory?.rows ?? []}
        selected={view.selected}
        disabled={view.pending}
        onSelect={selected => setView(previous => ({...previous, selected}))}
      />
      <WorktreeReads key={view.selected} client={client} workspace={workspace} selected={view.selected}
        polled={pollingEnabled ? watchState.observations.get(view.selected) : undefined}
        target={target} correlationClient={clients.correlation} navigate={navigate}
        blocked={view.pending === true || state !== undefined && state !== "busy" && state !== "target_incompatible"} />
    </>}
  </>;
}

export function DocsSyncView({clients, client, workspace, target, navigate, onWorkspaceChange}: {
  clients: ReadClients; client: DocsSyncClient; workspace: string | undefined;
  target?: CockpitDeepLink | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  onWorkspaceChange: (value: string) => void;
}) {
  const wide = useWideLayout();
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: false,
    refetchOnWindowFocus: false, refetchOnReconnect: false});
  const choices = workspaces.data?.workspaces.filter(row => !row.hidden) ?? [];
  const selected = workspace ? choices.find(row => row.workspaceId === workspace)?.workspaceId : choices[0]?.workspaceId;
  return <section className="gul-area gul-card read-observation" data-docs-sync-layout={wide ? "wide" : "narrow"}>
    <PageHeader kicker="Gul v0.2" title={cockpitCopy.areas["docs-sync"].label} />
    <WorkspacePicker
      workspaces={choices}
      value={selected ?? ""}
      onChange={onWorkspaceChange}
      label={worktreeCopy.workspace}
      placeholder={worktreeCopy.chooseWorkspace}
      disabled={workspaces.isPending}
    />
    {workspaces.isPending && <p role="status">{worktreeCopy.loading}</p>}
    {workspaces.isError && <ErrorCard message={copy.workspacesFailed} error={extractConnectErrorMetadata(workspaces.error, "gul.v2.WorkspaceService/List")}>
      <button type="button" onClick={() => void workspaces.refetch()}>{worktreeCopy.retry}</button>
    </ErrorCard>}
    {workspaces.isSuccess && !selected && <EmptyCard message={workspace ? worktreeCopy.reattach : copy.noWorkspaces} />}
    {selected && <WorkspaceDocsSync key={selected} clients={clients} client={client} workspace={selected} target={target} navigate={navigate} />}
  </section>;
}
