import {useEffect, useRef, useState, type FormEvent, type MouseEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {ConnectError} from "@connectrpc/connect";
import {DomainErrorSchema, ErrorCode} from "../../api/generated/ts/gul/v2/gul_pb";
import {maximumContextRefBytes, maximumContextRefs} from "../../api/generated/ts/gul/v2/bounds";
import {AttemptStatus, AttemptSubstate, CreationRecoveryAction, SessionMode, SubmitRecoveryAction, type CreationAttemptSummary, type CreateSessionRequest, type SubmitAttemptSummary} from "../../api/generated/ts/gul/v2/gul_pb";
import {ErrorCard} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {ko, modeCopy, formatDriverName, approvalPolicyCopy} from "./i18n/ko";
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
        case ErrorCode.PROTOCOL_INCOMPATIBLE: return ko.protocolIncompatible;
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

type CreateIntent = Pick<CreateSessionRequest, "workspaceId" | "name" | "mode" | "initialPrompt" | "clientAttemptId" | "model" | "effort" | "expectedProfile" | "driver" | "role" | "approvalPolicy" | "allowDelegation" | "contextRefs" | "anchorTaskId" | "anchorEpicId">;

export function NewSessionView({clients, onCreated, navigate, initialWorkspaceId, initialRoleName, onLockChange, onWorkspaceChange}: {clients: ReadClients; onCreated: (id: string) => void; navigate?: (event: MouseEvent<HTMLAnchorElement>) => void; initialWorkspaceId?: string | undefined; initialRoleName?: string | undefined; onLockChange?: ((locked: boolean) => void) | undefined; onWorkspaceChange?: ((workspaceId: string) => void) | undefined}) {
  const defaults = useSettings(clients);
  const profiles = useQuery({queryKey: ["settings-profiles"], queryFn: ({signal}) => clients.settings.listProfiles({}, {signal}), retry: 0});
  const resolvedDefaults = defaults.data?.resolvedDefaults;
  const [name, setName] = useState("");
  const [mode, setMode] = useState<SessionMode>(SessionMode.CAN_EDIT);
  const [prompt, setPrompt] = useState("");
  const [selectedWorkspace, setWorkspace] = useState(initialWorkspaceId ?? "");
  const [selectedDriver, setSelectedDriver] = useState("");
  const [selectedRole, setSelectedRole] = useState(initialRoleName ?? "");
  const prefilledRoleRef = useRef(false);
  const [approvalPolicy, setApprovalPolicy] = useState("interactive");
  const [allowDelegation, setAllowDelegation] = useState(false);
  const [contextText, setContextText] = useState("");
  const [anchorTaskId, setAnchorTaskId] = useState("");
  const [anchorEpicId, setAnchorEpicId] = useState("");
  const [override, setOverride] = useState<{driver: string; model: string; effort: string}>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [creation, setCreation] = useState<CreationAttemptSummary>();
  const [recoveryError, setRecoveryError] = useState<{attemptId: string; message: string}>();
  const intent = useRef<CreateIntent | undefined>(undefined);
  const active = useRef(false);
  const prevInitialWorkspaceRef = useRef(initialWorkspaceId);
  const prevInitialRoleRef = useRef(initialRoleName);
  const ime = useImeSubmitGuard();
  const options = useQuery({queryKey: ["creation-workspaces"], queryFn: ({signal}) => clients.sessions.listSessions({limit: 1}, {signal}), retry: 0, staleTime: 0});
  const workspaces = options.data?.workspaces ?? [];
  const recencyUnavailable = Boolean(options.data?.lastUsedWorkspaceUnavailable);
  const suggestedWorkspace = recencyUnavailable ? "" : workspaces.find(w => w.workspaceId === options.data?.lastUsedWorkspaceId)?.workspaceId
    || workspaces.find(w => w.favorite)?.workspaceId || workspaces[0]?.workspaceId || "";
  useEffect(() => {
    if (!options.isFetching && options.isSuccess && !selectedWorkspace && suggestedWorkspace) {
      setWorkspace(suggestedWorkspace);
    }
  }, [options.isFetching, options.isSuccess, selectedWorkspace, suggestedWorkspace]);
  const selectionMissing = Boolean(selectedWorkspace && options.isSuccess && !workspaces.some(w => w.workspaceId === selectedWorkspace));
  const workspaceId = intent.current?.workspaceId ?? (selectedWorkspace ? (selectionMissing ? "" : selectedWorkspace) : suggestedWorkspace);
  const admitted = useQuery({
    queryKey: ["creation-options", workspaceId, mode, defaults.data?.revision.toString()],
    queryFn: ({signal}) => clients.sessions.getCreationOptions({workspaceId, mode}, {signal}),
    enabled: Boolean(workspaceId),
    retry: 0,
  });

  // Merge Dolgorae v2 drivers (primary) with legacy profile list fallback for tests.
  const drivers = admitted.data?.drivers ?? [];
  const roles = admitted.data?.roles ?? [];
  const availableDrivers = drivers.filter(d => d.available);
  const defaultDriverId = (resolvedDefaults?.profile && availableDrivers.some(d => d.driverId === resolvedDefaults.profile))
    ? resolvedDefaults.profile
    : availableDrivers[0]?.driverId ?? drivers[0]?.driverId ?? resolvedDefaults?.profile ?? "";
  const activeDriverId = intent.current?.driver ?? (selectedDriver || defaultDriverId);
  const activeDriver = drivers.find(d => d.driverId === activeDriverId);
  const legacyProfile = profiles.data?.profiles.find(p => p.name === activeDriverId);

  const attempts = options.data?.openCreations ?? [];
  const visibleAttempts = creation && !attempts.some(a => a.clientAttemptId === creation.clientAttemptId) ? [creation, ...attempts] : attempts;
  const frozen = Boolean(intent.current);
  const currentCreation = frozen && visibleAttempts.some(attempt => attempt.clientAttemptId === intent.current?.clientAttemptId);
  const locked = busy || frozen;

  useEffect(() => {
    onLockChange?.(locked);
    return () => onLockChange?.(false);
  }, [locked, onLockChange]);

  useEffect(() => {
    if (prevInitialWorkspaceRef.current === initialWorkspaceId) return;
    prevInitialWorkspaceRef.current = initialWorkspaceId;
    if (busy || frozen) return;
    if (initialWorkspaceId !== undefined && initialWorkspaceId !== selectedWorkspace) {
      setWorkspace(initialWorkspaceId);
      setSelectedRole("");
    }
  }, [initialWorkspaceId, selectedWorkspace, busy, frozen]);

  useEffect(() => {
    if (prevInitialRoleRef.current === initialRoleName) return;
    prevInitialRoleRef.current = initialRoleName;
    if (busy || frozen) return;
    prefilledRoleRef.current = false;
    if (!initialRoleName) setSelectedRole("");
  }, [initialRoleName, busy, frozen]);

  const driverModels = (activeDriver?.models ?? legacyProfile?.models ?? []).map(m => ({
    modelId: m.modelId,
    isDefault: m.isDefault,
    efforts: m.efforts,
  }));
  const choice = override?.driver === activeDriverId ? override : undefined;
  const defaultModel = driverModels.find(m => m.isDefault)?.modelId ?? driverModels[0]?.modelId ?? "";
  const modelId = intent.current?.model ?? choice?.model ?? (activeDriverId === resolvedDefaults?.profile && resolvedDefaults?.model ? resolvedDefaults.model : defaultModel);
  const model = driverModels.find(item => item.modelId === modelId);
  const availableEfforts = model?.efforts ?? [];
  const defaultEffort = availableEfforts.includes("medium") ? "medium" : availableEfforts[0] ?? "";
  const rawEffort = intent.current?.effort ?? choice?.effort ?? (activeDriverId === resolvedDefaults?.profile && resolvedDefaults?.effort && availableEfforts.includes(resolvedDefaults.effort) ? resolvedDefaults.effort : defaultEffort);
  const effort = availableEfforts.length > 0 ? rawEffort : "";
  const effectiveRole = roles.some(r => r.name === selectedRole) ? selectedRole : "";

  const runtimeReady = Boolean(activeDriver ? activeDriver.available : (!profiles.isPending && !profiles.isError && !profiles.data?.stale && Boolean(legacyProfile?.runtimeVersion)));
  const validChoice = Boolean(activeDriverId && runtimeReady && (!driverModels.length || !modelId || driverModels.some(m => m.modelId === modelId)) && (!availableEfforts.length || !effort || availableEfforts.includes(effort)));
  const ready = Boolean(workspaceId && !options.isFetching && !options.isError && !admitted.isFetching && !admitted.isError && runtimeReady && validChoice);
  const canAutoApprove = Boolean(defaults.data?.desktop);
  const effectiveApprovalPolicy = approvalPolicy === "auto_approve_scoped" && !canAutoApprove ? "interactive" : approvalPolicy;

  useEffect(() => {
    if (prefilledRoleRef.current || !initialRoleName || !admitted.isSuccess || admitted.isFetching || !defaults.isSuccess) return;
    if (roles.some(item => item.name === initialRoleName)) {
      prefilledRoleRef.current = true;
      selectRole(initialRoleName);
    }
  }, [initialRoleName, admitted.isSuccess, admitted.isFetching, defaults.isSuccess, roles]);

  function selectRole(roleName: string) {
    setSelectedRole(roleName);
    const r = roles.find(item => item.name === roleName);
    if (!r) return;
    if (r.driver && drivers.some(d => d.driverId === r.driver && d.available)) {
      setSelectedDriver(r.driver);
    }
    const targetDriver = (r.driver && drivers.some(d => d.driverId === r.driver && d.available)) ? r.driver : activeDriverId;
    if (r.model || r.effort) {
      setOverride({driver: targetDriver, model: r.model || "", effort: r.effort || ""});
    }
    if (r.access === "read_only") setMode(SessionMode.READ_ONLY);
    else if (r.access === "workspace_write") setMode(SessionMode.CAN_EDIT);
    if (r.approvalPolicy === "interactive" || r.approvalPolicy === "auto_deny" || (r.approvalPolicy === "auto_approve_scoped" && canAutoApprove)) {
      setApprovalPolicy(r.approvalPolicy);
    }
  }

  async function create(event?: FormEvent) {
    event?.preventDefault();
    if (active.current || ime.blocksSubmit()) return;
    const newIntent = !intent.current;
    if (!intent.current) {
      if (!ready || !activeDriverId || (mode !== SessionMode.CAN_EDIT && mode !== SessionMode.READ_ONLY)) return;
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
      const contextRefs = contextText.split(/\r?\n/).filter(Boolean);
      const encoder = new TextEncoder();
      if (contextRefs.length > maximumContextRefs || contextRefs.some(ref => encoder.encode(ref).length > maximumContextRefBytes)) {
        setError(ko.writeInvalid);
        return;
      }
      intent.current = {
        workspaceId,
        name: sessionName,
        mode,
        initialPrompt: prompt,
        clientAttemptId: crypto.randomUUID(),
        driver: activeDriverId,
        role: effectiveRole,
        model: modelId,
        effort,
        approvalPolicy: effectiveApprovalPolicy,
        allowDelegation,
        expectedProfile: activeDriverId,
        contextRefs,
        anchorTaskId,
        anchorEpicId,
      };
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
        setName(attempt.name); setMode(attempt.mode); setWorkspace(attempt.workspaceId); setPrompt(attempt.initialPrompt);
        if (activeDriverId) {
          const previousModel = driverModels.find(item => item.modelId === attempt.model);
          setOverride(previousModel ? {driver: activeDriverId, model: attempt.model, effort: previousModel.efforts.includes(attempt.effort) ? attempt.effort : ""} : undefined);
        }
      }
      await options.refetch();
    } catch (error) {
      setRecoveryError({attemptId: attempt.clientAttemptId, message: writeErrorMessage(error)});
    }
    finally {active.current = false; setBusy(false);}
  }
  return <section className="read-list gul-area">
    <PageHeader kicker="Gul v0.2" title={ko.newSession} subtitle={ko.newSessionDesc} />
    {options.isError && <ErrorCard message={ko.readError}><button type="button" onClick={() => void options.refetch()}>{ko.retry}</button></ErrorCard>}
    {!frozen && selectionMissing && <ErrorCard message="선택한 작업 폴더를 더 이상 사용할 수 없습니다. 지시사항을 보낼 작업 폴더를 직접 선택해 주세요." />}
    {!frozen && !options.isError && recencyUnavailable && <div className="read-error" role="alert" aria-label="최근 작업 폴더"><p>{workspaces.length ? "최근 작업 폴더를 확인하지 못했습니다. 직접 선택하거나 다시 시도해 주세요." : "작업 폴더를 확인하지 못했습니다. 다시 확인해 주세요."}</p><button type="button" onClick={() => void options.refetch()}>{ko.retry}</button></div>}
    <a href="/settings?addWorkspace=1" onClick={navigate}>Workspace 추가·설정</a>
    {activeDriver && <p className="read-muted-text">{formatDriverName(activeDriver.driverId)}{activeDriver.cliVersion ? ` · v${activeDriver.cliVersion}` : ""}{!activeDriver.available ? ` · 사용 불가 (${activeDriver.unavailableReason || "CLI 미설치"})` : ""}</p>}
    <form className="gul-card read-form-card" onSubmit={event => void create(event)}>
      <label className="read-field">{ko.workspaceLabel}
        <select aria-label={ko.workspaceLabel} value={workspaceId} disabled={busy || frozen || options.isPending} onChange={event => {
          const nextWs = event.target.value;
          setWorkspace(nextWs);
          setSelectedRole("");
          onWorkspaceChange?.(nextWs);
        }}>
          {!workspaces.length && <option value="">{options.isPending ? ko.loading : options.isError || recencyUnavailable ? ko.readError : ko.noWorkspace}</option>}
          {(recencyUnavailable || selectionMissing) && Boolean(workspaces.length) && <option value="" disabled={selectionMissing}>작업 폴더를 선택해 주세요</option>}
          {frozen && !workspaces.some(w => w.workspaceId === workspaceId) && <option value={workspaceId}>{ko.workspaceLabel}</option>}
          {workspaces.map(w => <option key={w.workspaceId} value={w.workspaceId}>{w.displayName || ko.workspaceLabel}</option>)}
        </select>
      </label>
      <label className="read-field">{ko.driverLabel}
        <select aria-label={ko.driverLabel} value={activeDriverId} disabled={busy || frozen || admitted.isPending} onChange={event => {
          setSelectedDriver(event.target.value);
          setOverride(undefined);
        }}>
          {!drivers.length && <option value={activeDriverId}>{activeDriverId ? formatDriverName(activeDriverId) : (admitted.isPending ? ko.loading : "사용 가능한 프로바이더 없음")}</option>}
          {drivers.map(d => <option key={d.driverId} value={d.driverId} disabled={!d.available}>{formatDriverName(d.driverId)}{d.cliVersion ? ` (${d.cliVersion})` : ""}{!d.available ? " — 사용 불가" : ""}</option>)}
        </select>
      </label>
      {roles.length > 0 && <label className="read-field">{ko.roleLabel}
        <select aria-label={ko.roleLabel} value={effectiveRole} disabled={busy || frozen} onChange={event => selectRole(event.target.value)}>
          <option value="">{ko.roleNone}</option>
          {roles.map(r => <option key={`${r.source}:${r.name}`} value={r.name}>{r.name} ({r.source === "workspace" ? "워크스페이스" : "사용자"}{r.driver ? ` · ${r.driver}` : ""})</option>)}
        </select>
      </label>}
      <label className="read-field">{ko.sessionNameLabel}<input maxLength={256} value={name} disabled={busy || frozen} onChange={event => {setName(event.target.value); setError("");}} /></label>
      <fieldset className="read-fieldset" disabled={busy || frozen}>
        <legend>{ko.modeSelectLabel}</legend>
        {[SessionMode.CAN_EDIT, SessionMode.READ_ONLY].map(value => <label key={value} className={`read-mode-card ${mode === value ? "read-mode-selected" : ""}`}>
          <input type="radio" name="mode" checked={mode === value} onChange={() => {setMode(value); setSelectedRole("");}} />
          <div><strong>{value === SessionMode.CAN_EDIT ? `${ko.fullPermission} — ` : ""}{modeCopy[value]}</strong><p>{value === SessionMode.CAN_EDIT ? ko.modeCanEditDesc : ko.modeReadOnlyDesc}</p></div>
        </label>)}
      </fieldset>
      <label className="read-field">{ko.approvalPolicyLabel}
        <select aria-label={ko.approvalPolicyLabel} value={effectiveApprovalPolicy} disabled={busy || frozen} onChange={event => setApprovalPolicy(event.target.value)}>
          <option value="interactive">{approvalPolicyCopy.interactive}</option>
          <option value="auto_deny">{approvalPolicyCopy.auto_deny}</option>
          {canAutoApprove && <option value="auto_approve_scoped">{approvalPolicyCopy.auto_approve_scoped}</option>}
        </select>
      </label>
      <label className="read-checkbox">
        <input type="checkbox" checked={allowDelegation} disabled={busy || frozen} onChange={event => setAllowDelegation(event.target.checked)} />
        <span>{ko.allowDelegationLabel}</span>
      </label>
      {allowDelegation && <p className="read-muted-text">{ko.delegationHint}</p>}
      {(admitted.data?.contextRefsSupported || contextText || anchorTaskId || anchorEpicId) && <fieldset className="read-fieldset" disabled={busy || frozen}>
        <legend>{ko.contextRefs}</legend>
        <label className="read-field">{ko.contextRefsPerLine}
          <textarea rows={3} value={contextText} onChange={event => setContextText(event.target.value)} />
        </label>
        <label className="read-field">{ko.contextAnchorTask}<input maxLength={maximumContextRefBytes} value={anchorTaskId} onChange={event => setAnchorTaskId(event.target.value)} /></label>
        <label className="read-field">{ko.contextAnchorEpic}<input maxLength={maximumContextRefBytes} value={anchorEpicId} onChange={event => setAnchorEpicId(event.target.value)} /></label>
      </fieldset>}
      <label className="read-field">{ko.initialPromptLabel}
        <textarea rows={3} value={prompt} disabled={busy || frozen} onChange={event => {setPrompt(event.target.value); setError("");}} onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp} placeholder={ko.initialPromptPlaceholder} />
      </label>
      {!frozen && workspaceId && admitted.isError && <p className="read-error" role="status">Dolgorae v2 드라이버·Role 정보를 불러오지 못했습니다. <button type="button" onClick={() => void admitted.refetch()}>{ko.retry}</button></p>}
      <details className="read-creation-advanced">
        <summary>고급 설정 (모델 · 추론 수준)</summary>
        <fieldset className="read-fieldset" aria-label="세션별 모델 및 추론 수준" disabled={busy || frozen || !runtimeReady}>
          <label className="read-field">모델
            <select aria-label="모델" value={modelId} onChange={event => {
              const nextModel = driverModels.find(item => item.modelId === event.target.value);
              if (activeDriverId) setOverride({driver: activeDriverId, model: event.target.value, effort: nextModel?.efforts.includes(effort) ? effort : (nextModel?.efforts[0] ?? "")});
            }}>
              {!model && <option value={modelId}>{modelId || "기본 모델"}</option>}
              {driverModels.map(item => <option key={item.modelId} value={item.modelId}>{item.modelId}{item.isDefault ? " (기본)" : ""}</option>)}
            </select>
          </label>
          {availableEfforts.length > 0 && <label className="read-field">추론 수준
            <select aria-label="추론 수준" value={effort} onChange={event => activeDriverId && setOverride({driver: activeDriverId, model: modelId, effort: event.target.value})}>
              {!availableEfforts.includes(effort) && <option value={effort}>{effort || "기본"}</option>}
              {availableEfforts.map(item => <option key={item} value={item}>{item}</option>)}
            </select>
          </label>}
        </fieldset>
      </details>
      {error && <p className="read-error" role="alert">{error}</p>}
      <button type="submit" className="read-primary-btn" disabled={busy || currentCreation || !frozen && !ready} onKeyDown={ime.onSubmitButtonKeyDown} onClick={() => ime.explicitSubmit()}>{busy ? ko.sending : frozen ? ko.retryOriginal : ko.startSession}</button>
    </form>
    {visibleAttempts.map(attempt => <CreationRecovery key={attempt.clientAttemptId} attempt={attempt} busy={busy} error={recoveryError?.attemptId === attempt.clientAttemptId ? recoveryError.message : ""} recover={action => void recover(attempt, action)} />)}
  </section>;
}
