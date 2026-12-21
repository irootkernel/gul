import {useEffect, useRef, useState, type MouseEvent, type ReactNode} from "react";
import {CorrelationLinks} from "./components/correlation-links";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, type ObservedErrorMetadata} from "./components/error-card";
import {SubTabs} from "./components/sub-tabs";
import type {CorrelationClient} from "./correlation-client";
import {workflowsCopy as copy} from "./i18n/ko";
import type {CockpitRead, PodwayReads} from "./platform/library-transport";
import {UntrustedText} from "./untrusted-text";
import {archivePageSchema, integer, object, rows, text, WorkflowError, type PodwayData, type Snapshot, type WorkflowsClient, type WorkflowTarget} from "./workflows-client";

type Field = keyof typeof copy.labels;
type SessionScope = {
  session: string; revision: string; workspace: string; base: string; digest: string; execution: string; archived: boolean;
};
type Reader = {client: WorkflowsClient; target: WorkflowTarget};
type Tab = "graph" | "trace" | "goals" | "blockers" | "groups";

export function workflowError(code: string) {
  return Object.hasOwn(copy.errors, code) ? copy.errors[code] : undefined;
}

function Fields({data, fields}: {data: PodwayData | undefined; fields: Field[]}) {
  const entries = fields.flatMap(field => {
    const value = data?.[field];
    switch (typeof value) {
      case "boolean": return [[field, value ? "예" : "아니요"]] as const;
      case "number":
      case "string": return [[field, String(value)]] as const;
      default: return [];
    }
  });
  return entries.length > 0 && <dl className="workflows-fields">{entries.map(([field, value]) =>
    <div key={field}><dt>{copy.labels[field]}</dt><dd><UntrustedText text={value} /></dd></div>)}</dl>;
}

function PageInfo({data}: {data: PodwayData}) {
  return <Fields data={data} fields={["total", "truncated"]} />;
}

function useSelection() {
  const [selected, setSelected] = useState("");
  return {selected, toggle: (key: string) => setSelected(previous => previous === key ? "" : key)};
}

function sessionScope(observe: PodwayData, archived = false): SessionScope | undefined {
  const cursor = object(observe.cursor);
  const session = text(cursor?.session);
  const revision = integer(cursor?.session_revision);
  const workspace = text(observe.workspace);
  const base = text(object(observe.base)?.digest);
  if (!session || revision === undefined || !workspace) return;
  const execution = text(cursor?.selected_group);
  const selection = object(observe.selection);
  const digest = execution ? text(selection?.definition_digest) : base;
  if (execution && selection?.execution !== execution) return;
  return {session, revision, workspace, base, digest, execution, archived};
}

function sessionKey(scope: SessionScope) {
  return JSON.stringify([scope.workspace, scope.session, scope.revision, scope.base, scope.digest, scope.execution, scope.archived]);
}

function sessionCLI(scope: SessionScope): PodwayReads["group list"] {
  return {SessionID: scope.session, ...(scope.archived ? {Archived: true} : {})};
}

function definitionCLI(scope: SessionScope): PodwayReads["history dag"] {
  return {...sessionCLI(scope), DefinitionDigest: scope.digest, ...(scope.execution ? {ExecutionID: scope.execution} : {})};
}

function sameSession(data: PodwayData, scope: SessionScope) {
  return data.workspace === scope.workspace && data.session === scope.session && integer(data.session_revision) === scope.revision &&
    data.session_location === (scope.archived ? "archived" : "current");
}

function sameScope(value: unknown, scope: SessionScope) {
  const declared = object(value);
  return scope.execution ? declared?.kind === "group" && declared.group_execution_id === scope.execution &&
    declared.definition_digest === scope.digest : declared?.kind === "base" && !declared.group_execution_id && !declared.definition_digest;
}

function sameAttempt(value: unknown, scope: SessionScope) {
  const attempt = object(value);
  return attempt?.session === scope.session && attempt.base_digest === scope.base && sameScope(attempt.scope, scope) &&
    Boolean(text(attempt.node) && text(attempt.attempt));
}

export function scopedAttempt(scope: SessionScope, value: unknown): PodwayReads["history blockers"] | undefined {
  const attempt = object(value);
  if (!scope.base || !attempt || !sameAttempt(attempt, scope)) return;
  return {...sessionCLI(scope), Attempt: {
    BaseDigest: scope.base, Node: text(attempt.node), AttemptID: text(attempt.attempt),
    ...(scope.execution ? {GroupExecutionID: scope.execution, GroupDigest: scope.digest} : {}),
  }};
}

function matchingGraph(dag: PodwayData | undefined, scope: SessionScope) {
  const detail = object(dag?.detail);
  const graph = object(dag?.graph);
  return dag && graph && sameSession(dag, scope) && detail?.definition_digest === scope.digest &&
    graph.definition_digest === scope.digest && sameScope(detail.scope, scope) ? graph : undefined;
}

export function WorkflowGraph({dag, observe, attempts, archived = false, highlight = true}: {dag: PodwayData | undefined; observe: PodwayData;
  attempts?: PodwayData | undefined; archived?: boolean; highlight?: boolean}) {
  const scope = sessionScope(observe, archived);
  const graph = scope?.digest && matchingGraph(dag, scope);
  if (!scope || !graph) return <p>{copy.unobserved}</p>;
  const attempt = object(object(observe.cursor)?.attempt);
  const active = highlight && !archived && sameAttempt(attempt, scope) ? text(attempt?.node) : "";
  const latest = new Map<string, PodwayData>();
  if (attempts && sameSession(attempts, scope)) {
    for (const row of rows(attempts.rows)) {
      const value = object(row.attempt);
      if (!sameAttempt(value, scope)) continue;
      const node = text(value?.node);
      const sequence = integer(row.trace_sequence);
      const previous = integer(latest.get(node)?.trace_sequence);
      if (!latest.has(node) || sequence !== undefined && (previous === undefined || BigInt(sequence) > BigInt(previous))) latest.set(node, row);
    }
  }
  return <section aria-label={copy.graph}>
    <Fields data={graph} fields={["entry", "definition_digest"]} />
    <Fields data={object(graph.execution_group)} fields={["anchor", "success_return"]} />
    <ol className="workflows-records">{rows(graph.nodes).map((node, index) => {
      const id = text(node.id);
      const current = id !== "" && id === active;
      const seen = latest.get(id);
      return <li key={index} aria-current={current ? "step" : undefined}>
        <strong><UntrustedText text={id} /></strong>
        {current && <> · <UntrustedText text={text(attempt?.attempt)} /></>}
        <Fields data={node} fields={["use", "type", "entry", "terminal", "manual_rework_target", "manual_rework_before_first_activation"]} />
        {seen ? <Fields data={seen} fields={["lifecycle", "validity"]} /> : <span>{copy.unobserved}</span>}
      </li>;
    })}</ol>
    <ul className="gul-list-stack workflows-edges">{rows(graph.edges).map((edge, index) => <li key={index}>
      <UntrustedText text={text(edge.from)} /> {edge.to ? <>→ <UntrustedText text={text(edge.to)} /></> : null}
      {" · "}<UntrustedText text={text(edge.effect)} /> {edge.option && typeof edge.option === "string" ? <UntrustedText text={edge.option} /> : null}
    </li>)}</ul>
  </section>;
}

export function Observation({snapshot, observe}: {snapshot?: Snapshot; observe: PodwayData}) {
  const cursor = object(observe.cursor);
  const attempt = object(cursor?.attempt);
  return <section>
    <h3><UntrustedText text={text(observe.title) || copy.untitled} /></h3>
    <Fields data={{...snapshot?.data, ...observe}} fields={["lifecycle", "workspace_sequence", "trace_length", "retained_group_count",
      "decision_entry", "next_decision_entry", "remaining_activations", "remaining_attempts"]} />
    <Fields data={cursor} fields={["session_revision", "goal_revision", "selected_group"]} />
    <Fields data={attempt} fields={["node", "attempt"]} />
    <Fields data={object(observe.selection)} fields={["execution", "definition_digest", "outcome", "terminal_attempt"]} />
    {rows(observe.counters).length > 0 && <ul className="gul-list-stack workflows-records">{rows(observe.counters).map((counter, index) =>
      <li key={index}><Fields data={counter} fields={["scope", "node", "attempt_count", "decision_entry"]} /></li>)}</ul>}
  </section>;
}

type LoadState = {key: string; data?: PodwayData; error?: string; errorMeta?: ObservedErrorMetadata | undefined};
function Load({client, target, read, scope, fallback, children}: Reader & {read: CockpitRead; scope?: SessionScope; fallback?: ReactNode; children: (data: PodwayData) => ReactNode}) {
  const key = JSON.stringify([target.inventory.workspace, target.ref, client.canReadItem(target), read, scope && sessionKey(scope)]);
  const [result, setResult] = useState<LoadState>();
  useEffect(() => {
    const controller = new AbortController();
    // The key includes the complete selector and the displayed observation.
    void client.invoke(target, read, controller.signal).then(data => {
      if (controller.signal.aborted) return;
      setResult(scope && !sameSession(data, scope) ? {key, error: copy.changed} : {key, data});
    }).catch(error => {
      if (controller.signal.aborted || error instanceof Error && error.name === "AbortError") return;
      setResult({
        key,
        error: error instanceof WorkflowError ? workflowError(error.code) ?? copy.unavailable : copy.unavailable,
        ...(error instanceof WorkflowError && error.metadata ? {errorMeta: error.metadata} : {}),
      });
    });
    return () => controller.abort();
  }, [client, key]);
  if (result?.key !== key) return <>{fallback}<p role="status">{copy.loading}</p></>;
  return result.data ? children(result.data) : <>{fallback}<ErrorCard message={result.error ?? copy.unavailable} error={result.errorMeta} /></>;
}

function Records({data, children}: {data: PodwayData; children: (row: PodwayData) => ReactNode}) {
  const records = rows(data.rows);
  return <><PageInfo data={data} />{records.length > 0 ? <ol className="workflows-records">
    {records.map((row, index) => <li key={index}>{children(row)}</li>)}</ol> : <p>{copy.none}</p>}</>;
}

function BlockerRecords({data}: {data: PodwayData}) {
  return <Records data={data}>{row => <Fields data={row} fields={["blocker_id", "attempt_id", "state", "reason", "created_at", "resolved_at"]} />}</Records>;
}

export function ItemRecord({reader, scope, cli, item}: {reader: Reader; scope: SessionScope; cli: PodwayReads["history blockers"] | undefined; item: PodwayData}) {
  const {selected, toggle} = useSelection();
  const id = text(item.item);
  const local = reader.client.canReadItem(reader.target) && Boolean(cli && id && item.recorded === true);
  return <>
    <Fields data={item} fields={["item", "item_type", "revision", "recorded"]} />
    {local && cli && <><button type="button" aria-expanded={selected === id} onClick={() => toggle(id)}>{copy.showRecord}</button>
      {selected === id && <Load {...reader} scope={scope} read={{operation: "history item", cli: {...cli, ItemID: id}}}>
        {data => {
          const detail = object(data.detail);
          const source = object(object(detail?.source_attempt)?.attempt);
          return detail?.item === id && sameAttempt(source, scope) && source?.attempt === cli.Attempt.AttemptID && source.node === cli.Attempt.Node ?
            <ItemValue data={data} /> : <p>{copy.changed}</p>;
        }}
      </Load>}</>}
  </>;
}

export function ItemValue({data}: {data: PodwayData}) {
  const record = object(data.detail);
  const value = data.data;
  const display = typeof value === "string" ? value : value == null ? undefined : JSON.stringify(value);
  return <>
    <Fields data={record} fields={["item", "item_type", "item_revision", "recorded", "location", "value_digest"]} />
    <PageInfo data={data} />
    {display !== undefined && <pre className="workflows-item"><UntrustedText text={display} /></pre>}
  </>;
}

function AttemptRow({reader, scope, row}: {reader: Reader; scope: SessionScope; row: PodwayData}) {
  const {selected, toggle} = useSelection();
  const selector = scopedAttempt(scope, row.attempt);
  const decision = object(row.decision);
  return <>
    <Fields data={object(row.attempt)} fields={["node", "attempt"]} />
    <Fields data={row} fields={["trace_sequence", "lifecycle", "validity", "reason", "decision_entry", "selected_group", "blocker_count", "opened_at", "closed_at"]} />
    <Fields data={decision} fields={["option", "reason"]} />
    <Fields data={object(decision?.goal_assessment)} fields={["revision", "outcome"]} />
    {rows(row.items).map((item, index) => <ItemRecord key={index} reader={reader} scope={scope} cli={selector} item={item} />)}
    {selector && <><button type="button" aria-expanded={Boolean(selected)} onClick={() => toggle("blockers")}>{copy.blockers}</button>
      {selected && <Load {...reader} scope={scope} read={{operation: "history blockers", cli: selector}}>{data => <BlockerRecords data={data} />}</Load>}</>}
  </>;
}

function Closure({value}: {value: unknown}) {
  const closure = object(value);
  return <><Fields data={closure} fields={["cause", "closed_at"]} />
    <Fields data={object(closure?.source)} fields={["node", "attempt"]} />
    <Fields data={object(closure?.feedback)} fields={["reason", "text"]} /></>;
}

function GoalHistory({reader, scope, observe}: {reader: Reader; scope: SessionScope; observe: PodwayData}) {
  const goal = object(observe.goal);
  return <>
    <Fields data={goal} fields={["statement", "revision", "outcome"]} />
    {rows(goal?.criteria).map((criterion, index) => <Fields key={index} data={criterion} fields={["id", "statement", "status"]} />)}
    <Load {...reader} scope={scope} read={{operation: "history goal-revisions", cli: sessionCLI(scope)}}>
      {data => <Records data={data}>{row => <><Fields data={row} fields={["goal_revision", "predecessor"]} />
        <Fields data={object(row.successor)} fields={["node", "attempt"]} /><Closure value={row.closure} /></>}</Records>}
    </Load>
  </>;
}

function OpenBlockers({reader, scope, observe}: {reader: Reader; scope: SessionScope; observe: PodwayData}) {
  const open = Array.isArray(observe.open_blockers) ? observe.open_blockers.filter((id): id is string => typeof id === "string") : [];
  const cli = scopedAttempt(scope, object(observe.cursor)?.attempt);
  return <>
    {open.length > 0 && <ul className="gul-list-stack">{open.map((id, index) => <li key={index}><UntrustedText text={id} /></li>)}</ul>}
    {cli ? <Load {...reader} scope={scope} read={{operation: "history blockers", cli}}>{data => <BlockerRecords data={data} />}</Load> :
      open.length === 0 && <EmptyCard message={copy.none} />}
  </>;
}

const groupFields: Field[] = ["activation_sequence", "execution", "definition_digest", "design_attempt", "predecessor", "outcome", "closure_cause", "decision_entries_total"];
function GroupReads({reader, scope, group}: {reader: Reader; scope: SessionScope; group: PodwayData}) {
  const {selected, toggle} = useSelection();
  const cli = {...sessionCLI(scope), ExecutionID: text(group.execution)};
  const digest = text(group.definition_digest);
  return <>
    <Load {...reader} scope={scope} read={{operation: "group show", cli}}>{data => {
      const detail = object(data.group);
      return <><Fields data={object(detail?.summary)} fields={groupFields} />
        <Fields data={detail} fields={["anchor", "goal_revision", "terminal_attempt"]} /><Closure value={detail?.closure} />
        <Records data={data}>{row => <><Fields data={row} fields={["entry_ordinal", "choice", "reason"]} />
          <Fields data={object(row.attempt)} fields={["node", "attempt"]} />
          <Fields data={object(row.goal_assessment)} fields={["revision", "outcome"]} />
          {rows(row.assessment).map((entry, i) => <div key={i}>
            <Fields data={object(entry.source)} fields={["node", "attempt"]} />
            {rows(entry.items).map((item, j) => <Fields key={j} data={object(item.binding)} fields={["item", "revision", "value_digest"]} />)}
          </div>)}
          {rows(row.guard_bindings).map((entry, i) => <div key={i}>
            <Fields data={object(entry.source)} fields={["node", "attempt"]} />
            <Fields data={object(entry.binding)} fields={["item", "revision", "value_digest"]} />
          </div>)}
        </>}</Records>
      </>;
    }}</Load>
    {digest && <><button type="button" aria-expanded={Boolean(selected)} onClick={() => toggle("prior")}>{copy.priorWork}</button>
      {selected && <Load {...reader} scope={scope} read={{operation: "group prior-work", cli: {...cli, DefinitionDigest: digest}}}>
        {data => <><Fields data={object(data.group)} fields={["activation_sequence", "execution", "definition_digest", "goal_revision"]} />
          <Records data={data}>{row => {
          const source = object(row.source);
          return <><Fields data={row} fields={["choice", "rationale"]} />
            <Fields data={object(source?.group)} fields={["execution", "definition_digest"]} />
            <Fields data={object(source?.attempt)} fields={["node", "attempt"]} />
            <Fields data={object(source?.item)} fields={["item", "revision", "value_digest"]} /></>;
        }}</Records></>}
      </Load>}</>}
  </>;
}

function Groups({reader, scope}: {reader: Reader; scope: SessionScope}) {
  const {selected, toggle} = useSelection();
  return <Load {...reader} scope={scope} read={{operation: "group list", cli: sessionCLI(scope)}}>
    {data => <Records data={data}>{group => {
      const id = text(group.execution);
      return <><Fields data={group} fields={groupFields} />
        {id && <button type="button" aria-expanded={selected === id} onClick={() => toggle(id)}><UntrustedText text={id} /></button>}
        {id && selected === id && <GroupReads key={id} reader={reader} scope={scope} group={group} />}
      </>;
    }}</Records>}
  </Load>;
}

const archiveFields: Field[] = ["session_id", "lifecycle", "session_revision", "archive_slot", "archived_at_ms", "archived_workspace_revision"];
export function ArchiveNotice({data}: {data: PodwayData}) {
  if (data.schema === archivePageSchema) return <Fields data={data} fields={["total"]} />;
  const count = integer(data.count);
  const reached = count !== undefined && BigInt(count) >= 256n;
  const truncated = data.truncated === true || count !== undefined && BigInt(count) > 256n;
  return <>
    <Fields data={data} fields={["count"]} />
    {(truncated || reached && data.truncated === false) &&
      <p className="read-banner" role="status">{truncated ? copy.archiveTruncated : copy.archiveCap}</p>}
  </>;
}

function ArchivedSession({reader, entry, correlationClient, navigate}: {
  reader: Reader; entry: PodwayData; correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const id = text(entry.session_id);
  return <Load {...reader} read={{operation: "archive show", cli: {SessionID: id}}}>{data => {
    const archive = object(data.archive);
    const observe = object(data.observation);
    const scope = observe && sessionScope(observe, true);
    if (archive?.session_id !== id || integer(archive.session_revision) !== integer(entry.session_revision) ||
      !scope || scope.session !== id || scope.revision !== integer(archive.session_revision)) return <p role="status">{copy.changed}</p>;
    return <>
      <Fields data={archive} fields={archiveFields} />
      <Fields data={object(data.disposition)} fields={["kind", "reason", "summary", "recorded_at", "successor_session_id"]} />
      <SessionDetails key={sessionKey(scope)} reader={reader} scope={scope} observe={observe!} dag={undefined}
        correlationClient={correlationClient} navigate={navigate} />
    </>;
  }}</Load>;
}

function Archives({reader, targetSessionId, correlationClient, navigate}: {
  reader: Reader; targetSessionId?: string | undefined; correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const {client, target} = reader;
  const [selected, setSelected] = useState("");
  const [cursor, setCursor] = useState("");
  const [page, setPage] = useState<{data: PodwayData; nextCursor: string}>();
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata}>();
  const autoExpandedRef = useRef("");
  useEffect(() => {
    const controller = new AbortController();
    void client.archives(target, cursor, controller.signal).then(result => {
      if (!controller.signal.aborted) setPage(result);
    }).catch(error => {
      if (!controller.signal.aborted) setError({
        message: error instanceof WorkflowError ? workflowError(error.code) ?? copy.unavailable : copy.unavailable,
        ...(error instanceof WorkflowError && error.metadata ? {meta: error.metadata} : {}),
      });
    });
    return () => controller.abort();
  }, [client, cursor]);

  useEffect(() => {
    if (!targetSessionId || !page || autoExpandedRef.current === targetSessionId) return;
    if (rows(page.data.sessions).some(entry => text(entry.session_id) === targetSessionId)) {
      autoExpandedRef.current = targetSessionId;
      setSelected(targetSessionId);
    }
  }, [targetSessionId, page]);

  function load(next: string) {
    setSelected("");
    setPage(undefined);
    setError(undefined);
    setCursor(next);
  }

  if (error) return <ErrorCard message={error.message} error={error.meta}>
    {cursor && <button type="button" onClick={() => load("")}>{copy.archiveRestart}</button>}
  </ErrorCard>;
  if (!page) return <p role="status">{copy.loading}</p>;
  const {data, nextCursor} = page;
  return <>
    <ArchiveNotice data={data} />
    {rows(data.sessions).length ? <ul className="workflows-records">{rows(data.sessions).slice(0, 256).map((entry, index) => {
      const id = text(entry.session_id);
      return <li key={index} className={targetSessionId && id === targetSessionId ? "gul-corr-highlight" : undefined}>
        <Fields data={entry} fields={archiveFields} />
        {id && <button type="button" aria-expanded={selected === id} onClick={() => setSelected(selected === id ? "" : id)}>
          <UntrustedText text={text(entry.task_title) || id} />
        </button>}
        {id && selected === id && <ArchivedSession reader={reader} entry={entry} correlationClient={correlationClient} navigate={navigate} />}
      </li>;
    })}</ul> : <p>{copy.none}</p>}
    {nextCursor && <button type="button" onClick={() => load(nextCursor)}>{copy.archiveNext}</button>}
  </>;
}

function SessionDetails({reader, scope, observe, dag, snapshot, correlationClient, navigate}: {reader: Reader; scope: SessionScope; observe: PodwayData;
  dag: PodwayData | undefined; snapshot?: Snapshot; correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [tab, setTab] = useState<Tab | undefined>(scope.archived ? undefined : "graph");
  const tabs: Tab[] = ["graph", "trace", "goals", "blockers", "groups"];
  function graph(data: PodwayData | undefined) {
    const render = (attempts?: PodwayData) => <WorkflowGraph dag={data} observe={observe} archived={scope.archived} attempts={attempts} />;
    return matchingGraph(data, scope) ?
      <Load {...reader} scope={scope} read={{operation: "history attempts", cli: definitionCLI(scope)}} fallback={render()}>
        {attempts => <>{render(attempts)}<PageInfo data={attempts} /></>}
      </Load> : render();
  }
  return <>
    <Observation {...(snapshot ? {snapshot} : {})} observe={observe} />
    <CorrelationLinks
      client={correlationClient}
      request={{
        tool: "podway",
        kind: "podway_session",
        record_id: scope.session,
        workspace_id: reader.target.inventory.workspace,
        worktree_ref: reader.target.ref,
        active_tool: "podway",
      }}
      enabled={Boolean(correlationClient && scope && observe)}
      navigate={navigate}
    />
    <SubTabs
      label={copy.current}
      activeId={tab ?? ""}
      onChange={value => setTab(value as Tab)}
      items={tabs.map(value => ({id: value, label: copy[value]}))}
    />
    {tab === "graph" && (scope.archived && scope.digest
      ? <Load {...reader} scope={scope} read={{operation: "history dag", cli: definitionCLI(scope)}}>
        {data => <WorkflowGraph dag={data} observe={observe} archived />}
      </Load> : graph(dag))}
    {tab === "trace" && (scope.digest ? <Load {...reader} scope={scope} read={{operation: "history attempts", cli: definitionCLI(scope)}}>
      {data => <Records data={data}>{row => <AttemptRow reader={reader} scope={scope} row={row} />}</Records>}
    </Load> : <EmptyCard message={copy.unobserved} />)}
    {tab === "goals" && <GoalHistory reader={reader} scope={scope} observe={observe} />}
    {tab === "blockers" && <OpenBlockers reader={reader} scope={scope} observe={observe} />}
    {tab === "groups" && <Groups reader={reader} scope={scope} />}
  </>;
}

export function WorkflowDetail({client, target, snapshot, targetSessionId, correlationClient, navigate}: {
  client: WorkflowsClient; target: WorkflowTarget | undefined; snapshot: Snapshot | undefined;
  targetSessionId?: string | undefined; correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const [archived, setArchived] = useState(false);
  const autoArchiveToken = useRef("");
  const state = snapshot?.state ?? "unknown";
  const observe = state !== "target_missing" && state !== "empty" ? snapshot?.observe : undefined;
  const scope = observe && sessionScope(observe);

  // Amendment 4: auto-switch to archive when deep-linked session is not the active session.
  useEffect(() => {
    if (!targetSessionId || !target || !snapshot) return;
    const token = `${target.ref}:${targetSessionId}`;
    if (autoArchiveToken.current === token) return;
    if (scope?.session === targetSessionId) {
      autoArchiveToken.current = token;
      setArchived(false);
    } else if (snapshot.state === "current" || snapshot.state === "empty" || snapshot.state === "stale") {
      autoArchiveToken.current = token;
      setArchived(true);
    }
  }, [targetSessionId, target, snapshot, scope?.session]);

  return <div className="workflows-detail">
    {target && <SubTabs
      label={copy.worktrees}
      activeId={archived ? "archive" : "current"}
      onChange={id => setArchived(id === "archive")}
      items={[
        {id: "current", label: copy.current},
        {id: "archive", label: copy.archive},
      ]}
    />}
    {archived && target ? <Archives key={JSON.stringify([target.inventory.workspace, target.ref, target.inventory.localIngress])} reader={{client, target}}
      targetSessionId={targetSessionId} correlationClient={correlationClient} navigate={navigate} /> :
      observe && scope && target && snapshot?.state === "current" ?
        <SessionDetails key={sessionKey(scope)} reader={{client, target}} scope={scope} observe={observe} dag={snapshot.dag} snapshot={snapshot}
          correlationClient={correlationClient} navigate={navigate} /> :
      snapshot && observe ? <>
        <Observation snapshot={snapshot} observe={observe} />
        {scope && target && <CorrelationLinks
          client={correlationClient}
          request={{
            tool: "podway",
            kind: "podway_session",
            record_id: scope.session,
            workspace_id: target.inventory.workspace,
            worktree_ref: target.ref,
            active_tool: "podway",
          }}
          enabled={Boolean(correlationClient && scope && observe)}
          navigate={navigate}
        />}
        {snapshot.dag && <WorkflowGraph dag={snapshot.dag} observe={observe} highlight={false} />}
      </> :
      <p>{Object.hasOwn(copy.state, state) ? copy.state[state] : copy.unobserved}</p>}
  </div>;
}
