import {useEffect, useRef, useState, type FormEvent, type MouseEvent} from "react";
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

function CreationRecovery({attempt, busy, error, recover}: {attempt: CreationAttemptSummary; busy: boolean; error: string; recover: (action: CreationRecoveryAction) => void}) {
  const known = knownSubstate(attempt.substate) && (attempt.mode === SessionMode.CAN_EDIT || attempt.mode === SessionMode.READ_ONLY) && [AttemptStatus.PENDING, AttemptStatus.UNKNOWN, AttemptStatus.REJECTED].includes(attempt.status);
  const canReconcile = known && attempt.status === AttemptStatus.UNKNOWN && attempt.reconcileAllowed && !attempt.closedWithoutAcceptance;
  return <article className="read-banner" role="status">
    <h2>{attempt.name || ko.newSession}</h2>
    <p>{attempt.closedWithoutAcceptance ? ko.creationClosedWithoutAcceptance : attemptMessage(attempt.status, attempt.substate, attempt.refusalCode, attempt.refusalAction)}</p>
    <WriterHolder attempt={attempt} />
    {canReconcile && <p>{ko.reconcileCreationDetail}</p>}
    {attempt.initialInputUnavailable && <p>{ko.initialInputUnavailable}</p>}
    {error && <p className="read-error" role="alert">{error}</p>}
    {attempt.initialPrompt && <details><summary>{ko.retainedPrompt}</summary><p className="read-text">{attempt.initialPrompt}</p></details>}
    <div className="read-approval-actions">
      {known && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.CHECK_STATUS)}>{ko.checkOutcome}</button>}
      {canReconcile && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.RECONCILE_START)}>{ko.reconcileCreation}</button>}
      {known && !attempt.closedWithoutAcceptance && (attempt.status === AttemptStatus.UNKNOWN || attempt.status === AttemptStatus.REJECTED) && attempt.substate !== AttemptSubstate.RECOVERY_NEEDED && attempt.retryAllowed && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.RETRY_SAME_KEY)}>{ko.retryOriginal}</button>}
      {known && attempt.status === AttemptStatus.REJECTED && attempt.substate !== AttemptSubstate.RECOVERY_NEEDED && attempt.discardAllowed && <button type="button" disabled={busy} onClick={() => recover(CreationRecoveryAction.DISCARD_REFUSED)}>{ko.discardCreation}</button>}
    </div>
  </article>;
}

type CreateIntent = Pick<CreateSessionRequest, "workspaceId" | "name" | "mode" | "initialPrompt" | "clientAttemptId" | "model" | "effort" | "expectedProfile">;

export function NewSessionView({clients, onCreated, navigate}: {clients: ReadClients; onCreated: (id: string) => void; navigate?: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const defaults = useSettings(clients);
  const profiles = useQuery({queryKey: ["settings-profiles"], queryFn: ({signal}) => clients.settings.listProfiles({}, {signal}), retry: 0});
  const resolvedDefaults = defaults.data?.resolvedDefaults;
  const profile = profiles.data?.profiles.find(p => p.name === resolvedDefaults?.profile);
  const runtimeReady = !profiles.isPending && !profiles.isError && !profiles.data?.stale && Boolean(profile?.runtimeVersion);
  const [name, setName] = useState("");
  const [mode, setMode] = useState<SessionMode>(SessionMode.CAN_EDIT);
  const [prompt, setPrompt] = useState("");
  const [selectedWorkspace, setWorkspace] = useState("");
  const [override, setOverride] = useState<{profile: string; model: string; effort: string}>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [creation, setCreation] = useState<CreationAttemptSummary>();
  const [recoveryError, setRecoveryError] = useState<{attemptId: string; message: string}>();
  const intent = useRef<CreateIntent | undefined>(undefined);
  const active = useRef(false);
  const ime = useImeSubmitGuard();
  const options = useQuery({queryKey: ["creation-workspaces"], queryFn: ({signal}) => clients.sessions.listSessions({limit: 1}, {signal}), retry: 0, staleTime: 0});
  const workspaces = options.data?.workspaces ?? [];
  const recencyUnavailable = Boolean(options.data?.lastUsedWorkspaceUnavailable);
  const suggestedWorkspace = recencyUnavailable ? "" : workspaces.find(w => w.workspaceId === options.data?.lastUsedWorkspaceId)?.workspaceId
    || workspaces.find(w => w.favorite)?.workspaceId || workspaces[0]?.workspaceId || "";
  // Capture the displayed suggested workspace once the fresh inventory read
  // finishes so if it disappears while drafting, we refuse and alert rather
  // than silently falling back to another workspace.
  useEffect(() => {
    if (!options.isFetching && options.isSuccess && !selectedWorkspace && suggestedWorkspace) {
      setWorkspace(suggestedWorkspace);
    }
  }, [options.isFetching, options.isSuccess, selectedWorkspace, suggestedWorkspace]);
  const selectionMissing = Boolean(selectedWorkspace && options.isSuccess && !workspaces.some(w => w.workspaceId === selectedWorkspace));
  const workspaceId = intent.current?.workspaceId ?? (selectedWorkspace ? (selectionMissing ? "" : selectedWorkspace) : suggestedWorkspace);
  const admitted = useQuery({
    queryKey: ["creation-options", workspaceId, mode, profile?.name, defaults.data?.revision.toString()],
    queryFn: ({signal}) => clients.sessions.getCreationOptions({workspaceId, mode}, {signal}),
    enabled: Boolean(workspaceId && runtimeReady),
    retry: 0,
  });
  const attempts = options.data?.openCreations ?? [];
  const visibleAttempts = creation && !attempts.some(a => a.clientAttemptId === creation.clientAttemptId) ? [creation, ...attempts] : attempts;
  const frozen = Boolean(intent.current);
  const currentCreation = frozen && visibleAttempts.some(attempt => attempt.clientAttemptId === intent.current?.clientAttemptId);
  const choice = override?.profile === profile?.name ? override : undefined;
  const modelId = intent.current?.model ?? choice?.model ?? resolvedDefaults?.model ?? "";
  const effort = intent.current?.effort ?? choice?.effort ?? resolvedDefaults?.effort ?? "";
  const captures = admitted.data?.options.filter(option => option.profile === profile?.name) ?? [];
  const models = (profile?.models ?? []).map(model => ({
    modelId: model.modelId,
    efforts: model.efforts.filter(value => captures.some(option => option.model === model.modelId && option.effort === value)),
  })).filter(model => model.efforts.length > 0);
  const model = models.find(item => item.modelId === modelId);
  const validChoice = Boolean(model?.efforts.includes(effort));
  const ready = Boolean(workspaceId && !options.isFetching && !options.isError && !defaults.isFetching && !defaults.isError && runtimeReady && !admitted.isFetching && !admitted.isError && validChoice);
  async function create(event?: FormEvent) {
    event?.preventDefault();
    if (active.current || ime.blocksSubmit()) return;
    const newIntent = !intent.current;
    if (!intent.current) {
      if (!ready || !profile || (mode !== SessionMode.CAN_EDIT && mode !== SessionMode.READ_ONLY)) return;
      const sessionName = name.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, "") || ko.newSession;
      if ([...sessionName].length > 120 || /\p{Cc}/u.test(sessionName)) {
        setError(ko.creationInvalidName);
        return;
      }
      if (prompt !== "" && /^\p{White_Space}+$/u.test(prompt)) {
        setError(ko.creationBlankPrompt);
        return;
      }
      if (new TextEncoder().encode(prompt).length > 256 * 1024) {
        setError(ko.creationLongPrompt);
        return;
      }
      intent.current = {workspaceId, name: sessionName, mode, initialPrompt: prompt, clientAttemptId: crypto.randomUUID(), model: modelId, effort, expectedProfile: profile.name};
    }
    active.current = true; setBusy(true); setError("");
    try {
      const targetWorkspace = intent.current.workspaceId;
      if (newIntent && targetWorkspace) {
        if (!selectedWorkspace) setWorkspace(targetWorkspace);
        const current = await options.refetch();
        if (current.isError || !current.data?.workspaces.some(w => w.workspaceId === targetWorkspace)) {
          intent.current = undefined;
          if (current.isError) setError(ko.readError);
          return;
        }
      }
      const result = await clients.sessions.createSession(intent.current);
      if (result.creation) setCreation(result.creation);
      if (result.session?.sessionId) {
        intent.current = undefined;
        onCreated(result.session.sessionId);
      } else if (!result.creation) {
        setError(ko.writeUnknown);
      }
      void options.refetch();
    } catch (error) {
      setError(writeErrorMessage(error));
      if (error instanceof ConnectError && error.findDetails(DomainErrorSchema).some(detail => detail.creationPreflightRejected)) {
        intent.current = undefined;
        setCreation(undefined);
        void defaults.refetch();
        void profiles.refetch();
        void admitted.refetch();
        void options.refetch();
      }
    }
    finally {active.current = false; setBusy(false);}
  }
  async function recover(attempt: CreationAttemptSummary, action: CreationRecoveryAction) {
    if (active.current) return;
    active.current = true; setBusy(true); setRecoveryError(undefined);
    try {
      const result = await clients.sessions.recoverCreation({clientAttemptId: attempt.clientAttemptId, action});
      if (intent.current && intent.current.clientAttemptId !== attempt.clientAttemptId) {
        await options.refetch();
        return;
      }
      setError("");
      if (result.creation) setCreation(result.creation);
      if (result.session?.sessionId) {
        intent.current = undefined;
        onCreated(result.session.sessionId);
      }
      if (action === CreationRecoveryAction.DISCARD_REFUSED && result.creation?.status === AttemptStatus.RETIRED) {
        intent.current = undefined;
        setCreation(undefined);
        // Restoring a refused prompt is an explicit edit, never an automatic send.
        setName(attempt.name); setMode(attempt.mode); setWorkspace(attempt.workspaceId); setPrompt(attempt.initialPrompt);
        if (profile) {
          const previousModel = profile.models.find(item => item.modelId === attempt.model);
          setOverride(previousModel ? {profile: profile.name, model: attempt.model, effort: previousModel.efforts.includes(attempt.effort) ? attempt.effort : ""} : undefined);
        }
      }
      await options.refetch();
    } catch (error) {
      setRecoveryError({attemptId: attempt.clientAttemptId, message: writeErrorMessage(error)});
    }
    finally {active.current = false; setBusy(false);}
  }
  return <section className="read-list">
    <h1>{ko.newSession}</h1><p className="read-subtitle">{ko.newSessionDesc}</p>
    {options.isError && <div className="read-error" role="alert"><p>{ko.readError}</p><button type="button" onClick={() => void options.refetch()}>{ko.retry}</button></div>}
    {!frozen && selectionMissing && <p role="alert" className="read-error">선택한 작업 폴더를 더 이상 사용할 수 없습니다. 지시사항을 보낼 작업 폴더를 직접 선택해 주세요.</p>}
    {!frozen && !options.isError && recencyUnavailable && <div className="read-error" role="alert" aria-label="최근 작업 폴더"><p>{workspaces.length ? "최근 작업 폴더를 확인하지 못했습니다. 직접 선택하거나 다시 시도해 주세요." : "작업 폴더를 확인하지 못했습니다. 다시 확인해 주세요."}</p><button type="button" onClick={() => void options.refetch()}>{ko.retry}</button></div>}
    <a href="/settings?addWorkspace=1" onClick={navigate}>Workspace 추가·설정</a>
    <p>새 세션 기본값: {defaults.data?.resolvedDefaults?.profile || "설정에서 선택해 주세요"} · {defaults.data?.resolvedDefaults?.model} · {defaults.data?.resolvedDefaults?.effort}</p>
    {profile && <p>Codex {profile.runtimeVersion}{profile.runtimeUnverified ? " · 미검증 버전" : ""}{profiles.data?.stale ? " · 이전 조회" : ""}</p>}
    {!frozen && defaults.data?.resolvedDefaults?.profile && !runtimeReady && (profiles.isPending ? <p role="status">새 세션의 Codex 버전을 확인하는 중입니다.</p> : <div className="read-error" role="alert"><p>새 세션의 Codex 버전을 확인하지 못했습니다.</p><button type="button" onClick={() => void profiles.refetch()}>{ko.retry}</button></div>)}
    <form className="read-form-card" onSubmit={event => void create(event)}>
      <label className="read-field">{ko.workspaceLabel}
        <select aria-label={ko.workspaceLabel} value={workspaceId} disabled={busy || frozen || options.isPending} onChange={event => setWorkspace(event.target.value)}>
          {!workspaces.length && <option value="">{options.isPending ? ko.loading : options.isError || recencyUnavailable ? ko.readError : ko.noWorkspace}</option>}
          {(recencyUnavailable || selectionMissing) && Boolean(workspaces.length) && <option value="" disabled={selectionMissing}>작업 폴더를 선택해 주세요</option>}
          {frozen && !workspaces.some(w => w.workspaceId === workspaceId) && <option value={workspaceId}>{ko.workspaceLabel}</option>}
          {workspaces.map(w => <option key={w.workspaceId} value={w.workspaceId}>{w.displayName || ko.workspaceLabel}</option>)}
        </select>
      </label>
      <label className="read-field">{ko.sessionNameLabel}<input maxLength={256} value={name} disabled={busy || frozen} onChange={event => {setName(event.target.value); setError("");}} /></label>
      <fieldset className="read-fieldset" disabled={busy || frozen}>
        <legend>{ko.modeSelectLabel}</legend>
        {[SessionMode.CAN_EDIT, SessionMode.READ_ONLY].map(value => <label key={value} className={`read-mode-card ${mode === value ? "read-mode-selected" : ""}`}>
          <input type="radio" name="mode" checked={mode === value} onChange={() => setMode(value)} />
          <div><strong>{value === SessionMode.CAN_EDIT ? `${ko.fullPermission} — ` : ""}{modeCopy[value]}</strong><p>{value === SessionMode.CAN_EDIT ? ko.modeCanEditDesc : ko.modeReadOnlyDesc}</p></div>
        </label>)}
      </fieldset>
      <label className="read-field">{ko.initialPromptLabel}
        <textarea rows={3} value={prompt} disabled={busy || frozen} onChange={event => {setPrompt(event.target.value); setError("");}} onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp} placeholder={ko.initialPromptPlaceholder} />
      </label>
      {!frozen && workspaceId && runtimeReady && (admitted.isError || admitted.isSuccess && !validChoice) && <p className="read-error" role="status">이 작업 폴더와 모드에 승인된 모델·추론 수준을 선택해 주세요. 선택지가 없으면 Mac에서 준비된 설정을 확인해 주세요. <button type="button" onClick={() => void admitted.refetch()}>{ko.retry}</button></p>}
      <details className="read-creation-advanced">
        <summary>고급 설정</summary>
        <fieldset className="read-fieldset" aria-label="세션별 모델 및 추론 수준" disabled={busy || frozen || !runtimeReady}>
          <label className="read-field">모델
            <select aria-label="모델" value={modelId} onChange={event => {
              const nextModel = models.find(item => item.modelId === event.target.value);
              if (profile && nextModel) setOverride({profile: profile.name, model: nextModel.modelId, effort: nextModel.efforts.includes(effort) ? effort : ""});
            }}>
              {!model && <option value={modelId}>{modelId || "선택해 주세요"}</option>}
              {models.map(item => <option key={item.modelId} value={item.modelId}>{item.modelId}</option>)}
            </select>
          </label>
          <label className="read-field">추론 수준
            <select aria-label="추론 수준" value={effort} onChange={event => profile && setOverride({profile: profile.name, model: modelId, effort: event.target.value})}>
              {!validChoice && <option value={effort}>{frozen && effort ? effort : "선택해 주세요"}</option>}
              {model?.efforts.map(item => <option key={item} value={item}>{item}</option>)}
            </select>
          </label>
        </fieldset>
      </details>
      {error && <p className="read-error" role="alert">{error}</p>}
      <button type="submit" className="read-primary-btn" disabled={busy || currentCreation || !frozen && !ready} onKeyDown={ime.onSubmitButtonKeyDown} onClick={() => ime.explicitSubmit()}>{busy ? ko.sending : frozen ? ko.retryOriginal : ko.startSession}</button>
    </form>
    {visibleAttempts.map(attempt => <CreationRecovery key={attempt.clientAttemptId} attempt={attempt} busy={busy} error={recoveryError?.attemptId === attempt.clientAttemptId ? recoveryError.message : ""} recover={action => void recover(attempt, action)} />)}
  </section>;
}
