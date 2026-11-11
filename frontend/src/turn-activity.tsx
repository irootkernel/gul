import {useEffect, useRef, useState} from "react";
import type {SafeActivity} from "../../api/generated/ts/gul/v2/gul_pb";
import {ko} from "./i18n/ko";

const terminal = new Set(["TURN_STATUS_COMPLETED", "TURN_STATUS_FAILED", "TURN_STATUS_INTERRUPTED"]);
export function turnStatus(activities: readonly SafeActivity[]): string {
  let latest: SafeActivity | undefined;
  for (const activity of activities) if (activity.kind === "TurnStateChanged" && (!latest || BigInt(activity.cursor) > BigInt(latest.cursor))) latest = activity;
  return latest?.turnStatus ?? "";
}
export function turnHasEnded(activities: readonly SafeActivity[]): boolean {
  return terminal.has(turnStatus(activities));
}
function statusCopy(status: string): string {
  const active: Record<string, string> = {TURN_STATUS_RUNNING: ko.turnRunning, TURN_STATUS_WAITING_INTERACTION: ko.turnWaiting, TURN_STATUS_INTERRUPTING: ko.turnInterrupting, TURN_STATUS_ACCEPTED: ko.turnAccepted, TURN_STATUS_RESERVED: ko.turnReserved, TURN_STATUS_OUTCOME_UNKNOWN: ko.turnOutcomeUnknown};
  if (active[status]) return active[status];
  return status === "TURN_STATUS_COMPLETED" ? ko.turnCompleted : status === "TURN_STATUS_FAILED" ? ko.turnFailed : status === "TURN_STATUS_INTERRUPTED" ? ko.turnInterrupted : ko.turnUnknown;
}

export function ChronoStepCard({activity, index, viewChanges}: {activity: SafeActivity; index: number; viewChanges?: () => void}) {
  const paths = activity.changedPaths ?? [];
  const count = activity.pathCount || BigInt(paths.length);
  const title = activity.kind === "CommandCompleted" ? ko.commandCompleted :
    activity.kind === "CommandStarted" ? ko.commandStarted :
    activity.kind === "WorkspaceChanges" ? `${ko.workspaceChanged} (${String(count)})` :
    activity.kind === "RuntimeErrorOccurred" ? ko.runtimeError :
    activity.kind === "UsageReported" ? ko.usage : activity.kind === "TurnStateChanged" ? ko.turnState : ko.activity;
  const status = statusCopy(activity.turnStatus);
  return <article className="read-activity read-chrono-step" data-activity-cursor={activity.cursor}>
    <div className="read-chrono-head"><span className="read-step-badge">{ko.chronoStep} {index + 1}</span><h2>{title}</h2>
      {activity.exitStatus !== undefined && <span className="read-exit-badge">{ko.exitStatus} {activity.exitStatus}</span>}
      {activity.errorCode && <span className="read-exit-badge">{activity.errorCode}</span>}
      <time>{activity.occurredAt ? new Date(Number(activity.occurredAt.seconds) * 1000).toLocaleTimeString("ko-KR") : ""}</time>
    </div>
    {activity.safeCommand.length > 0 && <code>{activity.safeCommand.join(" ")}</code>}
    {activity.kind === "UsageReported" && <p>{ko.inputTokens} {String(activity.inputTokens)} · {ko.outputTokens} {String(activity.outputTokens)} {ko.tokens}</p>}
    {activity.kind === "TurnStateChanged" && <p>{status}</p>}
    {paths.length > 0 && <div className="read-changed-files"><div className="read-pill-group">{paths.map(path => <span className="read-access-tag" key={path}>{path}</span>)}</div>
      {viewChanges && <button type="button" className="read-diff-btn" onClick={viewChanges}>{ko.viewDiff}</button>}
    </div>}
    {count > BigInt(paths.length) && <p>{ko.partialPaths} ({paths.length}/{String(count)}).</p>}
  </article>;
}

export function TurnActivity({activities, viewChanges}: {activities: SafeActivity[]; viewChanges: () => void}) {
  const ended = turnHasEnded(activities);
  const [expanded, setExpanded] = useState(!ended);
  const wasEnded = useRef(ended);
  useEffect(() => {
    if (ended !== wasEnded.current) setExpanded(!ended);
    wasEnded.current = ended;
  }, [ended]);
  return <section className="read-turn-activities" aria-label={ko.turnActivity}>
    <button type="button" aria-expanded={expanded} onClick={() => setExpanded(value => !value)}>{ko.turnActivity} ({activities.length}) · {statusCopy(turnStatus(activities))}</button>
    {expanded && activities.map((activity, index) => <ChronoStepCard key={activity.cursor} activity={activity} index={index} viewChanges={viewChanges} />)}
  </section>;
}
