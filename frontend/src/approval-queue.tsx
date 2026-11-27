import {useQuery, useQueryClient} from "@tanstack/react-query";
import {AttemptStatus, InteractionState, SessionMode, SessionState, type SessionSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {formatDriverName, ko} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {OperatorCardView, useOperatorStateQuery} from "./read-operator";
import type {MouseEvent} from "react";

const MAX_INLINE_APPROVAL_SESSIONS = 16;

function SessionApprovalGroup({
  session,
  workspaceName,
  clients,
  navigate,
}: {
  session: SessionSummary;
  workspaceName: string;
  clients: ReadClients;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
}) {
  const query = useQueryClient();
  const state = useOperatorStateQuery(clients, session.sessionId, false);
  const pending = useQuery({
    queryKey: ["operator-list", session.sessionId],
    queryFn: ({signal}) => clients.operator.listInteractions({sessionId: session.sessionId}, {signal}),
    enabled: Boolean(clients.operator),
    retry: 0,
    refetchInterval: 5000,
  });

  function changed() {
    void query.invalidateQueries({queryKey: ["sessions"]});
    void query.invalidateQueries({queryKey: ["session", session.sessionId]});
    void query.invalidateQueries({queryKey: ["operator-list", session.sessionId]});
    void query.invalidateQueries({queryKey: ["operator-state", session.sessionId]});
  }

  const cards = (pending.data?.cards ?? []).filter(card => card.state === InteractionState.PENDING);
  const attempts = pending.data?.attempts ?? [];
  const allowed = !state.isError && !pending.isError && Boolean(state.data?.canResolve);

  return (
    <article className="cockpit-approval-group" data-session-id={session.sessionId}>
      <header className="cockpit-approval-head">
        <div className="cockpit-approval-title">
          <a href={`/s/${encodeURIComponent(session.sessionId)}`} onClick={navigate}>
            <strong>{session.name}</strong>
          </a>
          <div className="read-pill-group">
            {workspaceName && <span className="read-pill">{workspaceName}</span>}
            {session.driver && <span className="read-pill read-pill-driver">{session.driver}</span>}
            {session.role && <span className="read-pill">@{session.role}</span>}
            {session.depth > 0 && <span className="read-pill">L{session.depth}</span>}
          </div>
        </div>
        <span className="read-pill read-pill-attention">
          {ko.approval} {session.pendingApprovals}
        </span>
      </header>

      {pending.isPending && <p role="status" className="read-muted-text">{ko.loading}</p>}
      {pending.isError && (
        <div className="read-error" role="alert">
          <p>{ko.readError}</p>
          <button type="button" onClick={() => void pending.refetch()}>{ko.retry}</button>
        </div>
      )}
      {!pending.isPending && !pending.isError && cards.length === 0 && (
        <p className="read-muted-text">
          {ko.approvalQueueSynced}{" "}
          <a href={`/s/${encodeURIComponent(session.sessionId)}`} onClick={navigate}>{ko.openSession}</a>
        </p>
      )}
      {cards.map(card => {
        const attempt = attempts.find(item => item.interactionId === card.interactionId && (item.status === AttemptStatus.UNKNOWN || item.status === AttemptStatus.PENDING));
        return (
          <OperatorCardView
            key={card.interactionId}
            clients={clients}
            sessionId={session.sessionId}
            interactionId={card.interactionId}
            attempt={attempt}
            allowed={allowed}
            changed={changed}
          />
        );
      })}
    </article>
  );
}

export function DriverHealthStrip({
  workspaceId,
  sessions,
  clients,
}: {
  workspaceId: string;
  sessions: readonly SessionSummary[];
  clients: ReadClients;
}) {
  const options = useQuery({
    queryKey: ["cockpit-drivers", workspaceId],
    queryFn: ({signal}) => clients.sessions.getCreationOptions({workspaceId, mode: SessionMode.READ_ONLY}, {signal}),
    enabled: Boolean(workspaceId),
    retry: 0,
    staleTime: 30000,
  });

  const activeByDriver = new Map<string, number>();
  for (const s of sessions) {
    if (s.driver && s.state === SessionState.ACTIVE) {
      activeByDriver.set(s.driver, (activeByDriver.get(s.driver) ?? 0) + 1);
    }
  }

  const drivers = options.data?.drivers ?? [];
  if (!workspaceId || (options.isPending && !drivers.length)) return null;
  if (options.isError) {
    return (
      <section className="cockpit-driver-strip" aria-label={ko.driverHealthTitle}>
        <p className="read-muted-text">{ko.driverHealthUnavailable}</p>
      </section>
    );
  }
  if (!drivers.length) return null;

  return (
    <section className="cockpit-driver-strip" aria-label={ko.driverHealthTitle}>
      <h2 className="cockpit-section-label">{ko.driverHealthTitle}</h2>
      <div className="cockpit-driver-grid">
        {drivers.map(d => {
          const active = activeByDriver.get(d.driverId) ?? 0;
          return (
            <div key={d.driverId} className={`cockpit-driver-chip ${d.available ? "cockpit-driver-ready" : "cockpit-driver-off"}`}>
              <div className="cockpit-driver-top">
                <strong>{formatDriverName(d.driverId)}</strong>
                <span className="read-pill">{d.available ? ko.driverReady : ko.driverUnavailable}</span>
              </div>
              <small className="read-muted-text">
                {d.cliVersion ? `v${d.cliVersion}` : (d.unavailableReason || "CLI 미확인")}
                {active > 0 ? ` · ${ko.activeActorsShort} ${active}` : ""}
              </small>
            </div>
          );
        })}
      </div>
    </section>
  );
}

export function ApprovalQueue({
  sessions,
  workspaceNames,
  clients,
  navigate,
}: {
  sessions: readonly SessionSummary[];
  workspaceNames: ReadonlyMap<string, string>;
  clients: ReadClients;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
}) {
  const pendingSessions = sessions.filter(s => s.pendingApprovals > 0 && s.state !== SessionState.CLOSED);
  const visible = pendingSessions.slice(0, MAX_INLINE_APPROVAL_SESSIONS);
  const hiddenCount = Math.max(0, pendingSessions.length - visible.length);

  return (
    <section className="cockpit-approval-section" aria-label={ko.approvalQueueTitle}>
      <div className="read-list-head">
        <h2>{ko.approvalQueueTitle}</h2>
        <span className="read-pill">{pendingSessions.length > 0 ? `${pendingSessions.length}${ko.sessionsPendingUnit}` : ko.approvalQueueClearBadge}</span>
      </div>
      {visible.length === 0 ? (
        <div className="cockpit-empty-card" role="status">
          <p>{ko.approvalQueueEmpty}</p>
        </div>
      ) : (
        <div className="cockpit-approval-list">
          {visible.map(session => (
            <SessionApprovalGroup
              key={session.sessionId}
              session={session}
              workspaceName={workspaceNames.get(session.workspaceId) ?? ""}
              clients={clients}
              navigate={navigate}
            />
          ))}
          {hiddenCount > 0 && (
            <p className="read-muted-text" role="status">
              {ko.approvalQueueOverflowPrefix} {hiddenCount}{ko.approvalQueueOverflowSuffix}
            </p>
          )}
        </div>
      )}
    </section>
  );
}
