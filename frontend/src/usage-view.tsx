import {useCallback, useEffect, useRef, useState} from "react";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {Timestamp} from "./components/timestamp";
import {useWideLayout} from "./hooks/use-wide-layout";
import {cockpitCopy, manualToolCopy, toolRegistryCopy, usageCopy as copy} from "./i18n/ko";
import {text} from "./platform/library-transport";
import type {ReadClients} from "./read-clients";
import {readToolState, useToolHealth} from "./tool-health";
import {UntrustedText} from "./untrusted-text";
import {UsageError, type UsageClient, type UsageResult, type UsageSnapshot} from "./usage-client";

function errorMessage(error: UsageError) {
  switch (error.status) {
    case 403: return copy.errors.denied;
    case 409: return copy.errors.incompatible;
    case 429:
      if (error.code === "busy") return copy.busy;
      if (error.code === "usage_cooldown") return copy.cooldown;
      return copy.errors.failed;
    case 502:
      if (error.code === "output_overflow") return copy.errors.overflow;
      if (error.code === "USAGE_QUERY_FAILED") return copy.errors.queryFailed;
      return copy.errors.failed;
    case 503: return copy.errors.unavailable;
    default: return copy.errors.failed;
  }
}

export function UsageRows({snapshot}: {snapshot: UsageSnapshot}) {
  return <>
    <p className="checks-observed">{copy.fetchedAt} <Timestamp value={snapshot.observed_at} mode="utc" /></p>
    {snapshot.rows.length === 0 ? <EmptyCard message={copy.noResults} /> : <ul className="gul-list-stack checks-records">{snapshot.rows.map((row, i) => {
      const status = text(row.status) as keyof typeof copy.status;
      const percent = row.used_percent;
      const period = text(row.period);
      const reset = text(row.reset_at);
      const account = text(row.account);
      return <li key={i} className="gul-card">
        <strong><UntrustedText text={text(row.provider)} /></strong>{account && <> <UntrustedText text={account} /></>}
        <dl className="read-observation-fields">
          <dt>{copy.measurement}</dt><dd>{status === "ok" ?
            (typeof percent === "number" && Number.isFinite(percent) ? `${percent}%` : copy.measurementMissing) :
            Object.hasOwn(copy.status, status) ? copy.status[status] : copy.status.unknown_status}</dd>
          <dt>{copy.period}</dt><dd>{period ? <UntrustedText text={period} /> : copy.periodUnreported}</dd>
          {reset && <><dt>{copy.resetAt}</dt><dd><Timestamp value={reset} mode="utc" fallback={reset} /></dd></>}
        </dl>
        {row.cleanup_failed === true && <p>{copy.status.cleanup_failed}</p>}
      </li>;
    })}</ul>}
  </>;
}

export function UsageView({clients, client}: {clients: ReadClients; client: UsageClient}) {
  const wide = useWideLayout();
  const tools = useToolHealth(clients, "gaebokchi", undefined, {manual: true});
  const health = readToolState(tools, "gaebokchi");
  const readable = health === undefined || health === "busy";
  const canLoadSnapshot = readable && !tools.isFetching && (tools.isFetchedAfterMount ?? !tools.isFetching);
  const [snapshot, setSnapshot] = useState<UsageSnapshot>();
  const [notice, setNotice] = useState<UsageResult["state"] | UsageError>();
  const [pending, setPending] = useState<"snapshot" | "refresh">();
  const started = useRef(false);
  const sequence = useRef(0);
  const active = useRef<{controller: AbortController; kind: "snapshot" | "refresh"}>(undefined);

  const load = useCallback(async (kind: "snapshot" | "refresh") => {
    if (active.current?.kind === "refresh") return;
    started.current = true;
    const token = ++sequence.current;
    active.current?.controller.abort();
    const controller = new AbortController();
    active.current = {controller, kind};
    const {signal} = controller;
    const current = () => token === sequence.current && !signal.aborted;
    setNotice(undefined);
    setPending(kind);
    try {
      const result = await client[kind](signal);
      if (!current()) return;
      if ("snapshot" in result && result.snapshot) setSnapshot(result.snapshot);
      setNotice(result.state);
    } catch (error) {
      if (current()) setNotice(error instanceof UsageError ? error : new UsageError(0));
    } finally {
      if (current()) {
        active.current = undefined;
        setPending(undefined);
      }
    }
  }, [client]);

  useEffect(() => () => {
    started.current = false;
    active.current?.controller.abort();
    active.current = undefined;
  }, [client]);

  useEffect(() => {
    if (!canLoadSnapshot) return;
    let retired = false;
    queueMicrotask(() => {
      if (!retired && !started.current) void load("snapshot");
    });
    return () => {retired = true;};
  }, [canLoadSnapshot, load]);

  return <section className="gul-area gul-card read-observation" data-usage-layout={wide ? "wide" : "narrow"}>
    <PageHeader
      kicker="Gul v0.2"
      title={cockpitCopy.areas.usage.label}
      actions={<div className="gul-toolbar">
        <button type="button" disabled={tools.isFetching} onClick={() => void tools.refetch()}>{toolRegistryCopy.retry}</button>
        <button type="button" disabled={!readable || pending === "refresh"} onClick={() => void load("refresh")}>{copy.refresh}</button>
      </div>}
    />
    {health && (tools.isError
      ? <ErrorCard message={manualToolCopy[health]} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />
      : <p className="read-banner" role="status">{manualToolCopy[health]}</p>)}
    {pending && <p role="status">{pending === "refresh" ? copy.refreshing : copy.loading}</p>}
    {!snapshot && notice === "empty" && <EmptyCard message={copy.empty} />}
    {(notice === "timeout" || notice === "cancelled") && <p className="read-banner" role="status">{copy[notice]}</p>}
    {notice instanceof UsageError && <ErrorCard message={errorMessage(notice)} error={notice.metadata}>
      {notice.status === 429 && notice.code === "usage_cooldown" && notice.fetchedAt && <p>{copy.lastFetchedAt}{" "}
        <Timestamp value={notice.fetchedAt} mode="utc" fallback={notice.fetchedAt} />
      </p>}
    </ErrorCard>}
    {snapshot && <UsageRows snapshot={snapshot} />}
  </section>;
}
