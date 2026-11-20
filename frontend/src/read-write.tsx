import {useRef, useState, type FormEvent, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {ConnectError} from "@connectrpc/connect";
import {DomainErrorSchema, ErrorCode} from "../../api/generated/ts/gul/v2/gul_pb";
import {AttemptStatus, AttemptSubstate, CreationRecoveryAction, SessionMode, SubmitRecoveryAction, type CreationAttemptSummary, type CreateSessionRequest, type SubmitAttemptSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {ko, modeCopy} from "./i18n/ko";
import {useImeSubmitGuard} from "./ime-submit";
import {useSettings} from "./settings";
import type {ReadClients} from "./read-clients";

export function writeErrorMessage(error: unknown): string {
  if (error instanceof ConnectError) {
    const details = error.findDetails(DomainErrorSchema);
    if (details.length === 1) {
      switch (details[0]!.code) {
        case ErrorCode.WORKSPACE_NOT_PROVISIONED: return ko.setupRequired;
        case ErrorCode.RUN_STATE_CONFLICT: return ko.writeConflict;
        case ErrorCode.INVALID_REQUEST: return ko.writeInvalid;
        case ErrorCode.PROVIDER_BLOCKED: return ko.providerBlocked;
      }
    }
  }
  return ko.writeUnknown;
}

const recoveryCopy: Record<string, string> = {
  REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION: ko.reconcileOperation,
  REQUIRED_CLIENT_ACTION_RECONCILE_RUN: ko.reconcileRun,
  REQUIRED_CLIENT_ACTION_RECOVER_RUN: ko.recoverRun,
  REQUIRED_CLIENT_ACTION_RESTORE_STATE: ko.restoreState,
  REQUIRED_CLIENT_ACTION_RESUME_MAINTENANCE: ko.resumeMaintenance,
};

export function attemptMessage(status: AttemptStatus, substate: AttemptSubstate, code: string, action = ""): string {
  if (substate === AttemptSubstate.RECOVERY_NEEDED) return recoveryCopy[action] ?? ko.recoveryNeeded;
  if (status === AttemptStatus.UNKNOWN) return ko.outcomeUnknown;
  if (status === AttemptStatus.PENDING) return ko.sending;
  if (status === AttemptStatus.MANUAL) return ko.manual;
  if (status === AttemptStatus.ACCEPTED) return ko.requestAccepted;
  if (status === AttemptStatus.RETIRED) return ko.requestDismissed;
  if (status === AttemptStatus.REJECTED) {
    if (code === "WRITER_BUSY") return ko.writerBusy;
    if (code === "WORKSPACE_NOT_PROVISIONED") return ko.setupRequired;
    return ko.requestRejected;
  }
  return ko.writeUnknown;
}

function WriterHolder({attempt}: {attempt: Pick<SubmitAttemptSummary, "status" | "refusalCode" | "holderRunId" | "holderProfile">}) {
  if (attempt.status !== AttemptStatus.REJECTED || attempt.refusalCode !== "WRITER_BUSY") return null;
  const runID = /^[a-zA-Z0-9._-]{1,256}$/.test(attempt.holderRunId) ? attempt.holderRunId : "";
  const profile = /^[^/\\\\\x00-\x1f]{1,128}$/u.test(attempt.holderProfile) ? attempt.holderProfile : "";
  if (!runID && !profile) return null;
  return <p className="read-muted-text">{ko.writerHolder}: {runID}{profile ? ` (${profile})` : ""}</p>;
}

const knownSubstate = (value: AttemptSubstate) => [AttemptSubstate.NONE, AttemptSubstate.RETRY_SAME_KEY, AttemptSubstate.RECOVERY_NEEDED, AttemptSubstate.NOT_ACCEPTED_RETRYABLE].includes(value);

export function SubmitRecovery({attempt, busy, recover}: {attempt: SubmitAttemptSummary; busy: boolean; recover: (action: SubmitRecoveryAction) => void}) {
  const known = !attempt.originalScopeUnavailable && knownSubstate(attempt.substate) && [AttemptStatus.PENDING, AttemptStatus.UNKNOWN, AttemptStatus.REJECTED, AttemptStatus.MANUAL].includes(attempt.status);
  return <article className="read-banner" role="status" aria-live="polite">
    <p>{attempt.originalScopeUnavailable ? "이전 요청의 결과는 미확인입니다." : attemptMessage(attempt.status, attempt.substate, attempt.refusalCode, attempt.refusalAction)}</p>
    <WriterHolder attempt={attempt} />
    {attempt.originalScopeUnavailable && <p>{ko.originalScopeUnavailable}</p>}
    <div className="read-approval-actions">
      {known && attempt.status !== AttemptStatus.MANUAL && <button type="button" disabled={busy} onClick={() => recover(SubmitRecoveryAction.CHECK_STATUS)}>{ko.checkOutcome}</button>}
      {known && (attempt.status === AttemptStatus.UNKNOWN || attempt.status === AttemptStatus.REJECTED) && attempt.substate !== AttemptSubstate.RECOVERY_NEEDED && attempt.replayAllowed && <button type="button" disabled={busy} onClick={() => recover(SubmitRecoveryAction.REPLAY_EXACT)}>{ko.retryOriginal}</button>}
      {known && (attempt.status === AttemptStatus.REJECTED || attempt.status === AttemptStatus.MANUAL) && attempt.substate !== AttemptSubstate.RECOVERY_NEEDED && attempt.dismissAllowed && <button type="button" disabled={busy} onClick={() => recover(SubmitRecoveryAction.DISMISS_REFUSED)}>{attempt.status === AttemptStatus.MANUAL ? ko.recordManual : ko.dismissRefused}</button>}
    </div>
  </article>;
}

function CreationRecovery({attempt, busy, recover}: {attempt: CreationAttemptSummary; busy: boolean; recover: (action: CreationRecoveryAction) => void}) {
  const known = knownSubstate(attempt.substate) && (attempt.mode === SessionMode.CAN_EDIT || attempt.mode === SessionMode.READ_ONLY) && [AttemptStatus.PENDING, AttemptStatus.UNKNOWN, AttemptStatus.REJECTED].includes(attempt.status);
  const canReconcile = known && attempt.status === AttemptStatus.UNKNOWN && attempt.reconcileAllowed && !attempt.closedWithoutAcceptance;
  return <article className="read-banner" role="status">
    <h2>{attempt.name || ko.newSession}</h2>
    <p>{attempt.closedWithoutAcceptance ? ko.creationClosedWithoutAcceptance : attemptMessage(attempt.status, attempt.substate, attempt.refusalCode, attempt.refusalAction)}</p>
    <WriterHolder attempt={attempt} />
    {canReconcile && <p>{ko.reconcileCreationDetail}</p>}
    {attempt.initialInputUnavailable && <p>{ko.initialInputUnavailable}</p>}
    {attempt.initialPrompt && <details><summary>{ko.retainedPrompt}</summary><p className="read-text">{attempt.initialPrompt}</p></details>}
    <div className="read-approval-actions">
      {known && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.CHECK_STATUS)}>{ko.checkOutcome}</button>}
      {canReconcile && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.RECONCILE_START)}>{ko.reconcileCreation}</button>}
      {known && !attempt.closedWithoutAcceptance && (attempt.status === AttemptStatus.UNKNOWN || attempt.status === AttemptStatus.REJECTED) && attempt.substate !== AttemptSubstate.RECOVERY_NEEDED && attempt.retryAllowed && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.RETRY_SAME_KEY)}>{ko.retryOriginal}</button>}
      {known && attempt.status === AttemptStatus.REJECTED && attempt.substate !== AttemptSubstate.RECOVERY_NEEDED && attempt.discardAllowed && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.DISCARD_REFUSED)}>{ko.discardCreation}</button>}
    </div>
  </article>;
}

type CreateIntent = Pick<CreateSessionRequest, "workspaceId" | "name" | "mode" | "initialPrompt" | "clientAttemptId" | "model" | "effort">;

export function NewSessionView({clients, onCreated, navigate}: {clients: ReadClients; onCreated: (id: string) => void; navigate?: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const defaults = useSettings(clients);
  const profiles = useQuery({queryKey: ["settings-profiles"], queryFn: ({signal}) => clients.settings.listProfiles({}, {signal}), retry: 0});
  const profile = profiles.data?.profiles.find(p => p.name === defaults.data?.resolvedDefaults?.profile);
  const runtimeReady = !profiles.isPending && !profiles.isError && Boolean(profile?.runtimeVersion);
  const [name, setName] = useState("");
  const [mode, setMode] = useState<SessionMode>(SessionMode.CAN_EDIT);
  const [prompt, setPrompt] = useState("");
  const [selectedWorkspace, setWorkspace] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [creation, setCreation] = useState<CreationAttemptSummary>();
  const intent = useRef<CreateIntent | undefined>(undefined);
  const active = useRef(false);
  const ime = useImeSubmitGuard();
  const options = useQuery({queryKey: ["creation-workspaces"], queryFn: ({signal}) => clients.sessions.listSessions({limit: 1}, {signal}), retry: 0});
  const workspaces = options.data?.workspaces ?? [];
  const workspaceId = selectedWorkspace || workspaces.find(w => w.favorite)?.workspaceId || workspaces[0]?.workspaceId || "";
  const attempts = options.data?.openCreations ?? [];
  const visibleAttempts = creation && !attempts.some(a => a.clientAttemptId === creation.clientAttemptId) ? [creation, ...attempts] : attempts;
  const frozen = Boolean(intent.current);
  async function create(event?: FormEvent) {
    event?.preventDefault();
    if (active.current || ime.blocksSubmit()) return;
    if (!intent.current) {
      if (!workspaceId || defaults.isPending || defaults.isError || !defaults.data?.resolvedDefaults?.profile || !runtimeReady || (mode !== SessionMode.CAN_EDIT && mode !== SessionMode.READ_ONLY)) return;
      intent.current = {workspaceId, name: name.trim() || ko.newSession, mode, initialPrompt: prompt, clientAttemptId: crypto.randomUUID(), model: defaults.data?.resolvedDefaults?.model ?? "", effort: defaults.data?.resolvedDefaults?.effort ?? ""};
    }
    active.current = true; setBusy(true); setError("");
    try {
      const result = await clients.sessions.createSession(intent.current);
      if (result.creation) setCreation(result.creation);
      if (result.session?.sessionId) {
        intent.current = undefined;
        onCreated(result.session.sessionId);
      } else if (!result.creation) {
        setError(ko.writeUnknown);
      }
      void options.refetch();
    } catch (error) {setError(writeErrorMessage(error));}
    finally {active.current = false; setBusy(false);}
  }
  async function recover(attempt: CreationAttemptSummary, action: CreationRecoveryAction) {
    if (active.current) return;
    active.current = true; setBusy(true); setError("");
    try {
      const result = await clients.sessions.recoverCreation({clientAttemptId: attempt.clientAttemptId, action});
      if (result.creation) setCreation(result.creation);
      if (result.session?.sessionId) onCreated(result.session.sessionId);
      if (action === CreationRecoveryAction.DISCARD_REFUSED && result.creation?.status === AttemptStatus.RETIRED) {
        intent.current = undefined;
        setCreation(undefined);
        // Restoring a refused prompt is an explicit edit, never an automatic send.
        setName(attempt.name); setMode(attempt.mode); setWorkspace(attempt.workspaceId); setPrompt(attempt.initialPrompt);
      }
      await options.refetch();
    } catch (error) {setError(writeErrorMessage(error));}
    finally {active.current = false; setBusy(false);}
  }
  return <section className="read-list">
    <h1>{ko.newSession}</h1><p className="read-subtitle">{ko.newSessionDesc}</p>
    {options.isError && <div className="read-error" role="alert"><p>{ko.readError}</p><button type="button" onClick={() => void options.refetch()}>{ko.retry}</button></div>}
    <a href="/settings?addWorkspace=1" onClick={navigate}>Workspace 추가·설정</a>
    <p>새 세션 기본값: {defaults.data?.resolvedDefaults?.profile || "설정에서 선택해 주세요"} · {defaults.data?.resolvedDefaults?.model} · {defaults.data?.resolvedDefaults?.effort}</p>
    {profile && <p>Codex {profile.runtimeVersion}{profile.runtimeUnverified ? " · 미검증 버전" : ""}{profiles.data?.stale ? " · 이전 조회" : ""}</p>}
    {!frozen && defaults.data?.resolvedDefaults?.profile && !runtimeReady && (profiles.isPending ? <p role="status">새 세션의 Codex 버전을 확인하는 중입니다.</p> : <div className="read-error" role="alert"><p>새 세션의 Codex 버전을 확인하지 못했습니다.</p><button type="button" onClick={() => void profiles.refetch()}>{ko.retry}</button></div>)}
    <form className="read-form-card" onSubmit={event => void create(event)}>
      <label className="read-field">{ko.workspaceLabel}
        <select value={workspaceId} disabled={busy || frozen || options.isPending} onChange={event => setWorkspace(event.target.value)}>
          {!workspaces.length && <option value="">{options.isPending ? ko.loading : ko.noWorkspace}</option>}
          {workspaces.map(w => <option key={w.workspaceId} value={w.workspaceId}>{w.displayName || ko.workspaceLabel}</option>)}
        </select>
      </label>
      <label className="read-field">{ko.sessionNameLabel}<input maxLength={256} value={name} disabled={busy || frozen} onChange={event => setName(event.target.value)} /></label>
      <fieldset className="read-fieldset" disabled={busy || frozen}>
        <legend>{ko.modeSelectLabel}</legend>
        {[SessionMode.CAN_EDIT, SessionMode.READ_ONLY].map(value => <label key={value} className={`read-mode-card ${mode === value ? "read-mode-selected" : ""}`}>
          <input type="radio" name="mode" checked={mode === value} onChange={() => setMode(value)} />
          <div><strong>{value === SessionMode.CAN_EDIT ? `${ko.fullPermission} — ` : ""}{modeCopy[value]}</strong><p>{value === SessionMode.CAN_EDIT ? ko.modeCanEditDesc : ko.modeReadOnlyDesc}</p></div>
        </label>)}
      </fieldset>
      <label className="read-field">{ko.initialPromptLabel}
        <textarea rows={3} value={prompt} disabled={busy || frozen} onChange={event => setPrompt(event.target.value)} onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp} placeholder={ko.initialPromptPlaceholder} />
      </label>
      {error && <p className="read-error" role="alert">{error}</p>}
      <button type="submit" className="read-primary-btn" disabled={busy || Boolean(creation && frozen) || !workspaceId || options.isPending || !frozen && (options.isError || defaults.isPending || defaults.isError || !defaults.data?.resolvedDefaults?.profile || !runtimeReady)} onKeyDown={ime.onSubmitButtonKeyDown} onClick={() => ime.explicitSubmit()}>{busy ? ko.sending : frozen ? ko.retryOriginal : ko.startSession}</button>
    </form>
    {visibleAttempts.map(attempt => <CreationRecovery key={attempt.clientAttemptId} attempt={attempt} busy={busy} recover={action => void recover(attempt, action)} />)}
  </section>;
}
