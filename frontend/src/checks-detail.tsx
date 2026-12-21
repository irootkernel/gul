import {useCallback, useEffect, useRef, useState, type MouseEvent} from "react";
import {CorrelationLinks} from "./components/correlation-links";
import {ErrorCard} from "./components/error-card";
import {Timestamp} from "./components/timestamp";
import type {CorrelationClient} from "./correlation-client";
import {ChecksError, type ChecksClient, type ChecksData, type ChecksReads, type ChecksResult, type ChecksTarget} from "./checks-client";
import {checksCopy as copy} from "./i18n/ko";
import {rows, text} from "./platform/library-transport";
import {UntrustedText} from "./untrusted-text";

type ReadState = {pending?: true; result?: ChecksResult; error?: ChecksError};

export function useChecksRead(client: ChecksClient, {workspace, ref}: ChecksTarget) {
  const [state, setState] = useState<ReadState>({});
  const active = useRef<AbortController>(undefined);
  const reset = useCallback(() => {
    active.current?.abort();
    setState({});
  }, []);
  useEffect(() => () => active.current?.abort(), [client, workspace, ref]);
  const load = useCallback(async (read: ChecksReads) => {
    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    const {signal} = controller;
    setState({pending: true});
    try {
      const result = await client.invoke({workspace, ref}, read, signal);
      if (!signal.aborted) setState({result});
    } catch (error) {
      if (!signal.aborted) setState({error: error instanceof ChecksError ? error : new ChecksError(0)});
    }
  }, [client, workspace, ref]);
  return {...state, load, reset};
}

export function ChecksState({state}: {state: string}) {
  const label = Object.hasOwn(copy.state, state) ? copy.state[state] : copy.state.unavailable;
  return <p className="read-banner" role="status" data-checks-state={state}>{label}</p>;
}

export function ChecksReadNotice({read}: {read: ReadState}) {
  if (read.pending) return <ChecksState state="loading" />;
  if (read.result?.state === "empty") return <ChecksState state="empty" />;
  if (read.error) {
    const state = [read.error.code, read.error.action].find(value => Object.hasOwn(copy.state, value));
    const key = state ?? "unavailable";
    const label = Object.hasOwn(copy.state, key) ? copy.state[key]! : copy.state.unavailable;
    return <div data-checks-state={key}><ErrorCard message={label} error={read.error.metadata} /></div>;
  }
  return null;
}

export function ChecksObservedAt({value}: {value: string}) {
  return value ? <p className="checks-observed">{copy.observedAt} <Timestamp value={value} mode="utc" fallback={value} /></p> : null;
}

export function CheckRunStatus({run}: {run: ChecksData}) {
  if (text(run.status)) return <span className="checks-run-status"><UntrustedText text={text(run.status)} /></span>;
  const liveness = run.liveness === "running" ? "active" : run.liveness === "abandoned" ? "abandoned" : "unknown";
  return <span className="checks-run-status">
    {run.status === null && <span>{copy.liveness} <span lang="en">{liveness}</span></span>}
  </span>;
}

function RedactionWarning({data}: {data: ChecksData}) {
  return data.redaction_configured === false && <p className="read-banner" role="status">{copy.redaction}</p>;
}

export function CheckExcerpt({data}: {data: ChecksData}) {
  return <>
    <RedactionWarning data={data} />
    {data.digest_status === "verified" && typeof data.content === "string"
      ? <pre className="checks-excerpt"><UntrustedText text={data.content} /></pre>
      : <p role="status">{copy.unverified}</p>}
  </>;
}

export type RunSelection = {nativeId: string; attemptId: string};

export function ChecksDetail({client, target, selection, close, correlationClient, navigate}: {
  client: ChecksClient; target: ChecksTarget; selection: RunSelection; close: () => void;
  correlationClient?: CorrelationClient | undefined; navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const detail = useChecksRead(client, target);
  const excerpt = useChecksRead(client, target);
  const [finding, setFinding] = useState("");
  const {load: loadDetail} = detail;
  const {nativeId, attemptId} = selection;
  useEffect(() => {
    // The authenticated shell can replay mount effects in development.
    let retired = false;
    queueMicrotask(() => {
      if (!retired) void loadDetail({operation: "runs show", cli: {RunID: nativeId, ...(attemptId ? {AttemptID: attemptId} : {})}});
    });
    return () => {retired = true;};
  }, [loadDetail, nativeId, attemptId]);

  const data = detail.result?.data;
  const attempt = text(data?.attempt_id);
  const changed = [detail.error, excerpt.error].some(error =>
    error?.status === 409 && (error.code === "attempt_mismatch" || error.code === "excerpt_evidence_changed"));
  const excerptData = excerpt.result?.data;
  const refresh = () => {
    excerpt.reset();
    setFinding("");
    void loadDetail({operation: "runs show", cli: {RunID: nativeId, ...(!changed && attemptId ? {AttemptID: attemptId} : {})}});
  };

  return <section className="gul-card checks-panel">
    <div className="gul-card-head">
      <h3>{copy.detail} <span className="gul-mono-id"><UntrustedText text={nativeId} /></span></h3>
      <button type="button" onClick={close}>{copy.closeDetail}</button>
    </div>
    {changed ? <p className="read-banner" role="status">{copy.evidenceChanged}</p> : <ChecksReadNotice read={detail} />}
    {(changed || detail.error) && <button type="button" onClick={refresh}>{copy.refreshDetail}</button>}
    {data && <>
      <CheckRunStatus run={data} />
      <ChecksObservedAt value={detail.result?.observed_at ?? ""} />
      <CorrelationLinks
        client={correlationClient}
        request={{
          tool: "gaori",
          kind: "run",
          record_id: nativeId,
          workspace_id: target.workspace,
          worktree_ref: target.ref,
          active_tool: "gaori",
        }}
        enabled={Boolean(correlationClient && data)}
        navigate={navigate}
      />
      {(data.duration_ms === null || typeof data.duration_ms === "number") && <dl className="checks-fields">
        <dt>{copy.duration}</dt><dd>{data.duration_ms ?? copy.durationUnknown}</dd>
      </dl>}
      <RedactionWarning data={data} />
      <ul className="gul-list-stack checks-records">{rows(data.failures).map(failure => {
        const id = text(failure.id);
        return <li key={id} className="gul-card">
          <UntrustedText text={text(failure.signature) || text(failure.test_name) || id} />
          <button type="button" disabled={!id || !attempt || changed || excerpt.pending} onClick={() => {
            if (!id || !attempt || changed || excerpt.pending) return;
            setFinding(id);
            void excerpt.load({operation: "excerpt", cli: {RunID: nativeId, FindingID: id, AttemptID: attempt}});
          }}>{copy.excerpt}</button>
          {finding === id && !changed && <>
            <ChecksReadNotice read={excerpt} />
            {excerptData && excerptData.attempt_id === attempt && excerptData.failure_id === id && <CheckExcerpt data={excerptData} />}
          </>}
        </li>;
      })}</ul>
    </>}
  </section>;
}
