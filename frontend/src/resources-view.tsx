import {useCallback, useEffect, useMemo, useRef, useState, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {ObservedAt, ResyncNotice, Timestamp} from "./cockpit-observation";
import {CorrelationLinks} from "./components/correlation-links";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {ContextRefList} from "./context-refs";
import type {CorrelationClient} from "./correlation-client";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import {correlationCopy, resourcesCopy as copy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import type {CockpitDeepLink} from "./read-router";
import {HolderJoin, joinable, owningLockRepoRefs, type Attribution, type JoinWorkspace} from "./resources-holder-join";
import {
  composeArea, eventRows, groupBy, jobPhase, lockPhase,
  type AreaState, type EventLog, type Job, type LockRequest, type Resource,
} from "./resources-model";
import {initialResources, ResourcesWatch, type JobPanel, type ResourcesState, type Section, type SectionName} from "./resources-watch";
import {workspacesKey} from "./settings";
import {toolHealthState, useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";
import {isRepoRef, mapRepoRef, useWorkspaceRefs, type WorkspaceRefs} from "./workspace-refs";

const healthInterval = 10_000;

/** A number from tool data renders only when it is a safe integer. */
function Count({value}: {value: number | null}) {
  return <>{value !== null && Number.isSafeInteger(value) ? String(value) : "—"}</>;
}

function Plain({value}: {value: string | null}) {
  return value === null || value === "" ? <>—</> : <UntrustedText text={value} />;
}

function Field({label, children}: {label: string; children: React.ReactNode}) {
  return <><dt>{label}</dt><dd>{children}</dd></>;
}

/** Project names for a row's repository refs (D12), or an unmapped short ref. */
function Projects({refs, mapping}: {refs: readonly string[]; mapping: WorkspaceRefs | undefined}) {
  const repos = refs.filter(isRepoRef);
  if (repos.length === 0) return null;
  return <div className="resources-project">
    {repos.map((ref, index) => {
      const label = mapRepoRef(mapping, ref);
      return <p key={index} data-resources-ref={label.kind}>
        {copy.attribution.project}: {label.kind === "mapped"
          ? label.names.map((name, i) => <span key={i}>{i > 0 && ", "}<UntrustedText text={name} /></span>)
          : <>{label.kind === "unregistered" ? copy.attribution.unregisteredProject : copy.attribution.unresolvedProject}{" "}
            <code className="resources-ref"><UntrustedText text={label.short} /></code></>}
      </p>;
    })}
  </div>;
}

function References({refs}: {refs: readonly string[]}) {
  if (refs.length === 0) return null;
  return <details className="resources-refs"><summary>{copy.attribution.refs}</summary><ContextRefList refs={refs} /></details>;
}

/** Attribution and holder in separate labelled elements (rv1 F10). */
function Holder({lock, mapping, attribution}: {lock: LockRequest; mapping: WorkspaceRefs | undefined; attribution: Attribution}) {
  const owningRepos = owningLockRepoRefs(lock.context_refs);
  const mapped = owningRepos.length > 0;
  return <div className="resources-holder">
    {mapped ? <Projects refs={owningRepos} mapping={mapping} /> : attribution.kind === "joined"
      ? <p className="resources-project" data-resources-attribution="joined">
        {copy.attribution.project}: {attribution.names.map((name, i) => <span key={i}>{i > 0 && ", "}<UntrustedText text={name} /></span>)}
        {" "}<span className="resources-interim">{copy.attribution.interimJoin}</span>
      </p>
      : <p className="resources-project" data-resources-attribution="unattributed">{copy.attribution.unattributed}</p>}
    <p className="resources-holder-id">{copy.attribution.holderId}: <code data-resources-holder=""><Plain value={lock.holder} /></code></p>
  </div>;
}

function SectionShell<T>({name, section, stale, children, onMore}: {
  name: SectionName; section: Section<T>; stale: boolean; children: React.ReactNode; onMore: (name: SectionName) => void;
}) {
  const status = section.status;
  return <section className={`resources-section resources-${name}`} data-resources-section-state={status} aria-label={copy.sections[name]}>
    <h2>{copy.sections[name]}</h2>
    {status === "loading" && <p role="status">{copy.state.loading}</p>}
    {status === "empty" && <p>{copy.empty[name]}</p>}
    {(status === "unavailable" || status === "denied" || status === "incompatible" || status === "busy") &&
      <div data-resources-section-failure={status}>
        <ErrorCard message={copy.state[status]} error={section.error} className="read-banner" />
      </div>}
    {children}
    {section.next && <button type="button" onClick={() => onMore(name)}>{copy.more}</button>}
    {section.limit && <p className="resources-notice">{copy.notices.pageLimit}</p>}
    <ObservedAt value={section.observedAt} stale={stale || section.stale} />
  </section>;
}

function ResourceRows({rows}: {rows: Resource[]}) {
  return <ul className="resources-list">{rows.map((resource, index) => <li key={index} className="resources-row">
    <strong><UntrustedText text={resource.resource_id} /></strong>{resource.kind && <> <span className="read-muted-text"><UntrustedText text={resource.kind} /></span></>}
    <dl className="resources-fields">
      <Field label={copy.resource.availability}><Plain value={resource.availability} /></Field>
      {resource.reason && <Field label={copy.resource.reason}><Plain value={resource.reason} /></Field>}
      <Field label={copy.resource.occupancy}><Count value={resource.occupancy} />/<Count value={resource.capacity} /></Field>
      <Field label={copy.resource.grants}><Count value={resource.advisory_grants} /></Field>
      <Field label={copy.resource.queued}><Count value={resource.advisory_queued} /></Field>
      {resource.idle_since && <Field label={copy.resource.idleSince}><Timestamp value={resource.idle_since} /></Field>}
    </dl>
  </li>)}</ul>;
}

// Amendment 8 (Option b): one on-demand lock-group correlation panel per non-empty lock_id.
// Never sends or displays lock-request handles; rows with lock_id == null omit this panel.
function LockGroupCorrelation({lockId, initiallyOpen, correlationClient, navigate}: {
  lockId: string; initiallyOpen: boolean; correlationClient: CorrelationClient;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [open, setOpen] = useState(initiallyOpen);
  useEffect(() => {
    if (initiallyOpen) setOpen(true);
  }, [initiallyOpen]);
  return <details className="gul-corr-details" open={open} data-resources-lock-correlation={lockId}
    onToggle={event => setOpen(event.currentTarget.open)}>
    <summary>{correlationCopy.lockGroupHeading}</summary>
    <p className="gul-corr-note">{correlationCopy.lockGroupHint}</p>
    <CorrelationLinks
      client={correlationClient}
      request={{tool: "haepari", kind: "lock", record_id: lockId, active_tool: "haepari"}}
      enabled={open}
      navigate={navigate}
      compact
      emptyBehavior="show"
    />
  </details>;
}

function LockRows({rows, mapping, attribution, correlationClient, navigate, targetLockId}: {
  rows: LockRequest[]; mapping: WorkspaceRefs | undefined; attribution: (lock: LockRequest) => Attribution;
  correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  targetLockId?: string | undefined;
}) {
  return <>{groupBy(rows, lock => lock.lock_id ?? "").map(([id, locks], index) => {
    const held = locks.filter(lock => lockPhase(lock) === "held");
    const waiting = locks.filter(lock => lockPhase(lock) === "waiting");
    const ended = locks.filter(lock => lockPhase(lock) === "ended");
    const highlighted = Boolean(id && targetLockId === id);
    return <article key={index} className={`resources-group${highlighted ? " gul-corr-highlight" : ""}`}>
      <h3><Plain value={id} /></h3>
      {id !== "" && correlationClient && (
        <LockGroupCorrelation lockId={id} initiallyOpen={highlighted} correlationClient={correlationClient} navigate={navigate} />
      )}
      {held.length > 0 && <><h4>{copy.lock.held}</h4><ul className="resources-list">{held.map((lock, i) => <li key={i} className="resources-row" data-resources-lock="held">
        <Holder lock={lock} mapping={mapping} attribution={attribution(lock)} />
        <dl className="resources-fields">
          <Field label={copy.lock.grantedAt}><Timestamp value={lock.granted_at} /></Field>
          <Field label={copy.lock.liveness}><Timestamp value={lock.liveness_deadline} /> (<Count value={lock.liveness_seconds} />{copy.lock.seconds})</Field>
          <Field label={copy.lock.maxHold}><Timestamp value={lock.max_hold_deadline} /> (<Count value={lock.max_hold_seconds} />{copy.lock.seconds})</Field>
        </dl>
        <References refs={lock.context_refs} />
      </li>)}</ul></>}
      {waiting.length > 0 && <><h4>{copy.lock.waiting}</h4><ol className="resources-list">{waiting.map((lock, i) => <li key={i} className="resources-row" data-resources-lock="waiting">
        <Holder lock={lock} mapping={mapping} attribution={attribution(lock)} />
        <dl className="resources-fields">
          <Field label={copy.lock.sequence}><Count value={lock.sequence} /></Field>
          <Field label={copy.lock.queuedAt}><Timestamp value={lock.queued_at} /></Field>
          <Field label={copy.lock.queueDeadline}><Timestamp value={lock.queue_deadline} /></Field>
        </dl>
        <References refs={lock.context_refs} />
      </li>)}</ol></>}
      {ended.length > 0 && <details className="resources-ended"><summary>{copy.lock.ended} ({ended.length})</summary>
        <ul className="resources-list">{ended.map((lock, i) => <li key={i} className="resources-row" data-resources-lock="ended">
          <p className="resources-holder-id">{copy.attribution.holderId}: <code data-resources-holder=""><Plain value={lock.holder} /></code></p>
          <dl className="resources-fields">
            <Field label={copy.lock.endedAt}><Timestamp value={lock.ended_at} /></Field>
            <Field label={copy.lock.reason}><Plain value={lock.reason} /></Field>
            {lock.forced === true && <Field label={copy.lock.forced}>✓</Field>}
          </dl>
        </li>)}</ul>
      </details>}
    </article>;
  })}</>;
}

function EventList({log}: {log: EventLog}) {
  const rows = eventRows(log);
  return <>
    {log.omitted > 0 && <p className="resources-notice">{copy.notices.eventsOmitted} {log.omitted}</p>}
    {rows.length === 0 ? <p>{copy.job.noEvents}</p> : <ol className="resources-events">{rows.map((row, index) => row.kind === "gap"
      ? <li key={index} data-resources-event="gap" className="resources-notice">
        {copy.notices.eventGap} (#{row.gap.after}–{row.gap.before === null ? "" : `#${row.gap.before}`})
      </li>
      : <li key={index} data-resources-event="">
        <code>#{row.event.cursor}</code> <UntrustedText text={row.event.kind} />
        {row.event.kind === "finished" && <dl className="resources-fields">
          <Field label={copy.job.verdict}><Plain value={row.event.verdict} /></Field>
          <Field label={copy.job.cleanup}><Plain value={row.event.cleanup_outcome} /></Field>
          <Field label={copy.job.reason}><Plain value={row.event.reason} /></Field>
        </dl>}
        {row.event.kind === "interrupted" && <dl className="resources-fields">
          <Field label={copy.job.from}><Plain value={row.event.from} /></Field>
          <Field label={copy.job.reason}><Plain value={row.event.reason} /></Field>
        </dl>}
      </li>)}</ol>}
  </>;
}

function JobDetail({panel, onClose, correlationClient, navigate}: {
  panel: JobPanel; onClose: () => void;
  correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const detail = panel.detail;
  return <section className="resources-panel" data-resources-job-state={panel.status} aria-label={copy.sections.jobs}>
    <header className="resources-panel-head">
      <h3><UntrustedText text={panel.id} /></h3>
      <button type="button" onClick={onClose}>{copy.close}</button>
    </header>
    {panel.status === "loading" && <p role="status">{copy.job.loading}</p>}
    {(panel.status === "resultGone" || panel.status === "targetMissing" || panel.status === "incompatible") &&
      <ErrorCard message={copy.job[panel.status]} error={panel.error} className="read-banner" />}
    {panel.status === "ready" && panel.stale && panel.error &&
      <ErrorCard message={copy.state.unavailable} error={panel.error} className="read-banner" />}
    {panel.queued && <p className="resources-notice" data-resources-stream="queued">{copy.job.streamQueued}</p>}
    {panel.resynced && <p className="resources-notice">{copy.notices.eventsResynced}</p>}
    {detail && <dl className="resources-fields">
      <Field label={copy.jobs.state}><Plain value={detail.receipt.job_state} /></Field>
      <Field label={copy.job.result}><Plain value={detail.receipt.result_status} /></Field>
      <Field label={copy.job.verdict}><Plain value={detail.receipt.verdict} /></Field>
      <Field label={copy.job.revision}><Count value={detail.receipt.job_revision} /></Field>
      <Field label={copy.job.slot}><Count value={detail.receipt.slot} /></Field>
      <Field label={copy.job.admission}><Count value={detail.receipt.admission?.sequence ?? null} /></Field>
      <Field label={copy.job.admittedAt}><Timestamp value={detail.receipt.admission?.admitted_at} /></Field>
    </dl>}
    <CorrelationLinks
      client={correlationClient}
      request={{tool: "haepari", kind: "job", record_id: panel.id, active_tool: "haepari"}}
      enabled={Boolean(correlationClient && panel.status === "ready" && detail)}
      navigate={navigate}
    />
    {(panel.status === "ready" || panel.status === "loading") && <>
      <h4>{copy.job.events}</h4>
      <EventList log={panel.log} />
    </>}
    {panel.ended && <p className="resources-notice" data-resources-stream="ended">{copy.job.streamEnded}</p>}
    <ObservedAt value={panel.observedAt} stale={panel.stale} />
  </section>;
}

function JobRow({job, selected, mapping, onSelect, panel}: {
  job: Job; selected: boolean; mapping: WorkspaceRefs | undefined; onSelect: (job: string | undefined) => void; panel: React.ReactNode;
}) {
  return <li className="resources-row" data-resources-job={jobPhase(job)}>
    <button type="button" className="resources-job" aria-expanded={selected} aria-label={copy.jobs.select}
      onClick={() => onSelect(selected ? undefined : job.receipt.job_id)}>
      <UntrustedText text={job.receipt.job_id} />
    </button>
    <dl className="resources-fields">
      <Field label={copy.jobs.state}><Plain value={job.receipt.job_state} /></Field>
      {job.queue_position !== null && <Field label={copy.jobs.position}><Count value={job.queue_position} /></Field>}
      {job.suite && <Field label={copy.jobs.suite}><Plain value={job.suite} /></Field>}
    </dl>
    <Projects refs={job.context_refs} mapping={mapping} />
    <References refs={job.context_refs} />
    {selected && panel}
  </li>;
}

function JobRows({section, all, selected, mapping, onSelect, panel, wide}: {
  section: Section<Job>; all: boolean; selected: string | undefined; mapping: WorkspaceRefs | undefined;
  onSelect: (job: string | undefined) => void; panel: React.ReactNode; wide: boolean;
}) {
  const visible = section.rows.filter(job => all || jobPhase(job) !== "other");
  const listed = selected !== undefined && visible.some(job => job.receipt.job_id === selected);
  return <>
    {selected !== undefined && !listed && <div className="resources-pinned" data-resources-pinned="">
      <p className="resources-notice">{copy.notices.offList}</p>
      {!wide && panel}
    </div>}
    {groupBy(visible, job => job.receipt.resource_id ?? "").map(([resource, jobs], index) => <article key={index} className="resources-group">
      <h3>{resource === "" ? copy.jobs.noResource : <UntrustedText text={resource} />}</h3>
      {(["running", "queued", "other"] as const).map(phase => {
        const rows = jobs.filter(job => jobPhase(job) === phase);
        return rows.length > 0 && <div key={phase}>
          <h4>{copy.jobs[phase]}</h4>
          <ol className="resources-list">{rows.map((job, i) => <JobRow key={i} job={job} selected={job.receipt.job_id === selected}
            mapping={mapping} onSelect={onSelect} panel={wide ? null : panel} />)}</ol>
        </div>;
      })}
    </article>)}
  </>;
}

export type ResourcesObservationProps = {
  area: AreaState; state: ResourcesState; mapping: WorkspaceRefs | undefined; attribution: (lock: LockRequest) => Attribution;
  correlationClient?: CorrelationClient | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  targetLockId?: string | undefined;
  toolsError?: ObservedErrorMetadata | undefined;
  wide: boolean; onRefresh: () => void; onSelect: (job: string | undefined) => void; onMore: (name: SectionName) => void;
  onToggleAll: () => void;
};

/** The Resources area for one state; every tool string is plain text. */
export function ResourcesObservation({area, state, mapping, attribution, correlationClient, navigate, targetLockId, toolsError, wide, onRefresh, onSelect, onMore, onToggleAll}: ResourcesObservationProps) {
  const stopped = area === "loading" || area === "disabled" || area === "unregistered" || area === "absent" || area === "remoteHidden" ||
    area === "denied" || area === "incompatible";
  const stale = state.connection !== "live";
  const {resources, locks, jobs} = state.sections;
  const panel = state.job && <JobDetail panel={state.job} onClose={() => onSelect(undefined)} correlationClient={correlationClient} navigate={navigate} />;
  return <section className="gul-area gul-card resources-area" data-resources-state={area} data-resources-layout={wide ? "wide" : "narrow"}>
    <PageHeader
      kicker="Gul v0.2"
      title={copy.title}
      meta={<span className="gul-status-pill resources-connection" data-resources-connection={state.connection}>{copy.connection[state.connection]}</span>}
      actions={<button type="button" onClick={onRefresh}>{copy.refresh}</button>}
    />
    <div aria-live="polite" className="resources-banner">
      {area !== "ready" && ((area === "unavailable" || area === "denied" || area === "incompatible" || area === "busy")
        ? <div data-resources-area={area}><ErrorCard message={copy.state[area]} error={area === "unavailable" && toolsError ? toolsError : state.error} className="read-banner" /></div>
        : <p className="read-banner" role="status" data-resources-area={area}>{copy.state[area]}</p>)}
      <ResyncNotice resyncing={state.resyncing} resyncedAt={state.resyncedAt} />
      {state.notice && <p className="resources-notice" data-resources-notice={state.notice}>{copy.notices[state.notice]}</p>}
      {state.jobUnavailable && <p className="resources-notice" data-resources-notice="jobUnavailable">{copy.notices.jobUnavailable}</p>}
    </div>
    {!stopped && <div className="resources-split">
      <div className="resources-column">
        <SectionShell name="resources" section={resources} stale={stale} onMore={onMore}><ResourceRows rows={resources.rows} /></SectionShell>
      </div>
      <div className="resources-column">
        <SectionShell name="locks" section={locks} stale={stale} onMore={onMore}>
          <LockRows rows={locks.rows} mapping={mapping} attribution={attribution}
            correlationClient={correlationClient} navigate={navigate} targetLockId={targetLockId} />
        </SectionShell>
        <SectionShell name="jobs" section={jobs} stale={stale} onMore={onMore}>
          <button type="button" aria-pressed={state.all} onClick={onToggleAll}>{state.all ? copy.activeJobs : copy.allJobs}</button>
          <JobRows section={jobs} all={state.all} selected={state.job?.id} mapping={mapping} onSelect={onSelect} panel={panel} wide={wide} />
        </SectionShell>
      </div>
      {wide && panel && <div className="resources-wide-panel">{panel}</div>}
    </div>}
  </section>;
}

export function ResourcesView({clients, target, navigate}: {
  clients: ReadClients; target?: CockpitDeepLink | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const resources = clients.resources!, queue = clients.cockpitQueue!;
  const tools = useToolHealth(clients, "haepari", undefined, {manual: true});
  const health = toolHealthState(tools, "haepari");
  const [state, setState] = useState<ResourcesState>(initialResources);
  const appliedJobRef = useRef("");
  const lastHealth = useRef(Number.NEGATIVE_INFINITY);
  const {refetch} = tools;
  const checkHealth = useCallback((force = false) => {
    const now = Date.now();
    if (!force && now - lastHealth.current < healthInterval) return;
    lastHealth.current = now;
    void refetch();
  }, [refetch]);
  const docFocus = useDocumentFocus();
  const focusRef = useRef(docFocus);
  focusRef.current = docFocus;
  const watch = useRef<ResourcesWatch>(undefined);
  watch.current ??= new ResourcesWatch({client: resources, queue, focus: () => focusRef.current, checkHealth: () => checkHealth(), update: setState});
  const [, joined] = useState(0);
  const join = useRef<HolderJoin>(undefined);
  join.current ??= new HolderJoin({queue, settings: clients.settings, update: () => joined(count => count + 1)});
  useEffect(() => {
    const current = watch.current!, holder = join.current!;
    return () => {
      current.dispose();
      holder.dispose();
    };
  }, []);
  const prevFocus = useRef(docFocus);
  useEffect(() => {
    if (prevFocus.current === docFocus) return;
    const wasVisible = prevFocus.current !== "hidden";
    const isVisible = docFocus !== "hidden";
    prevFocus.current = docFocus;
    if (wasVisible !== isVisible) watch.current!.visibility(isVisible);
    else watch.current!.focusChanged();
  }, [docFocus]);
  const generation = tools.dataUpdatedAt + tools.errorUpdatedAt;
  useEffect(() => { watch.current!.setHealth(health, generation); }, [health, generation]);
  // Amendment 4: gate deep-link job selection on usable health to preserve stop-state zero-Invoke invariant.
  useEffect(() => {
    if (!target?.job || health !== "usable") return;
    if (appliedJobRef.current === target.job) return;
    appliedJobRef.current = target.job;
    watch.current!.select(target.job);
  }, [target?.job, health]);

  const repoRefs = useMemo(() => {
    const refs = new Set<string>();
    for (const job of state.sections.jobs.rows) for (const ref of job.context_refs) if (isRepoRef(ref)) refs.add(ref);
    for (const lock of state.sections.locks.rows) for (const ref of lock.context_refs) if (isRepoRef(ref)) refs.add(ref);
    return [...refs].sort();
  }, [state.sections.jobs.rows, state.sections.locks.rows]);
  const mappingQuery = useWorkspaceRefs(clients, repoRefs);
  const mapping = mappingQuery.isSuccess ? mappingQuery.data : undefined;

  const anyJoinable = state.sections.locks.rows.some(joinable);
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}),
    enabled: anyJoinable, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false});
  const joinWorkspaces = useMemo<JoinWorkspace[] | undefined>(() => workspaces.data?.workspaces.map(row =>
    ({workspaceId: row.workspaceId, displayName: row.displayName})), [workspaces.data]);
  const batches = useRef(-1);
  useEffect(() => {
    if (!anyJoinable || !joinWorkspaces) return;
    const invalidation = state.invalidations !== batches.current && batches.current >= 0;
    batches.current = state.invalidations;
    void join.current!.cycle(state.sections.locks.rows, state.sections.locks.observedAt, invalidation, joinWorkspaces, mapping);
  }, [anyJoinable, joinWorkspaces, state.invalidations, state.sections.locks.rows, state.sections.locks.observedAt, mapping]);

  const wide = useWideLayout();
  const area = composeArea(health, state);
  const toolsError = tools.isError
    ? extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")
    : undefined;
  const {refetch: refetchRefs} = mappingQuery;
  const refresh = useCallback(() => {
    join.current!.reset();
    checkHealth(true);
    void refetchRefs();
    watch.current!.refresh();
  }, [checkHealth, refetchRefs]);
  return <ResourcesObservation area={area} state={state} mapping={mapping} attribution={lock => join.current!.attribution(lock)}
    correlationClient={clients.correlation} navigate={navigate} targetLockId={target?.lock} toolsError={toolsError} wide={wide}
    onRefresh={refresh} onSelect={job => watch.current!.select(job)} onMore={name => void watch.current!.more(name)}
    onToggleAll={() => watch.current!.toggleAll()} />;
}
