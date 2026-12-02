import {useEffect, useId, useRef, useState, type FormEvent, type MouseEvent, type ReactNode} from "react";
import {Code, ConnectError} from "@connectrpc/connect";
import {ActionClass, DomainErrorSchema, ErrorCode} from "../../api/generated/ts/gul/v2/gul_pb";
import {useQuery, useQueryClient, type InfiniteData} from "@tanstack/react-query";
import {AttemptStatus, InteractionDecision, InteractionKind, InteractionRecoveryAction, InteractionState, OperatorAction, RunActionStatus, SessionState, type InteractionAttempt, type ListSessionsResponse, type OperatorCard, type RunActionResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import type {InteractionQuestionCard} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";
import {useImeSubmitGuard} from "./ime-submit";
import {ko} from "./i18n/ko";
import {AuthFailure} from "./auth-client";

export const interactionStateCopy: Record<InteractionState, string> = {
  [InteractionState.UNSPECIFIED]: "상태를 확인해 주세요",
  [InteractionState.PENDING]: "응답 대기",
  [InteractionState.APPROVED]: "승인했습니다",
  [InteractionState.DENIED]: "거절했습니다",
  [InteractionState.ANSWERED]: "답변했습니다",
  [InteractionState.EXPIRED]: "응답 기한이 지났습니다",
  [InteractionState.CANCELLED]: "취소했습니다",
  [InteractionState.PROVIDER_FAILED]: "제공자가 응답을 처리하지 못했습니다",
  [InteractionState.RESOLVED_ELSEWHERE]: "다른 화면에서 처리됐습니다",
  [InteractionState.ACKNOWLEDGED]: "응답이 접수됐습니다",
  [InteractionState.STALE]: "변경된 요청입니다. 현재 상태를 확인해 주세요",
  [InteractionState.UNSUPPORTED]: "이 요청은 여기서 처리할 수 없습니다. 로컬 런타임에서 확인해 주세요",
};
const decisionCopy: Record<number, string> = {
  [InteractionDecision.ACCEPT_ONCE]: "이번만 승인",
  [InteractionDecision.DECLINE]: "거절",
  [InteractionDecision.CANCEL]: "취소",
  [InteractionDecision.ANSWER]: "답변 보내기",
};
const kindCopy: Record<number, string> = {
  [InteractionKind.COMMAND]: "명령 실행 승인", [InteractionKind.FILE]: "파일 변경 승인", [InteractionKind.INPUT]: "입력 요청",
  [InteractionKind.PERMISSION]: "권한 요청", [InteractionKind.MCP]: "외부 도구 요청", [InteractionKind.UNSUPPORTED]: "지원되지 않는 요청",
};

export function safeWriterOwnerDisplay(ownerRef: string, currentSessionId: string, knownSessions?: readonly {sessionId: string; name: string}[]): {sessionId?: string; label: string} | undefined {
  if (!ownerRef || ownerRef.length > 256 || /[/\\\x00-\x1f]/.test(ownerRef)) return undefined;
  const prefixed = ownerRef.startsWith("session:") ? ownerRef.slice("session:".length) : ownerRef;
  const match = knownSessions?.find(s => s.sessionId === prefixed && s.sessionId !== currentSessionId);
  if (match) return {sessionId: match.sessionId, label: match.name || match.sessionId};
  if (ownerRef.startsWith("session:") && prefixed && prefixed !== currentSessionId && /^[a-zA-Z0-9._-]{1,128}$/.test(prefixed)) {
    return {sessionId: prefixed, label: prefixed};
  }
  const shortRef = ownerRef.length > 12 ? `${ownerRef.slice(0, 12)}…` : ownerRef;
  return {label: shortRef};
}

export function ConfirmSheet({title, children, busy, disabled, confirm, cancel}: {title: string; children: ReactNode; busy: boolean; disabled?: boolean; confirm: () => void; cancel: () => void}) {
  const root = useRef<HTMLDivElement>(null);
  const titleID = useId();
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    root.current?.querySelector<HTMLElement>("button")?.focus();
    return () => previous?.focus();
  }, []);
  return <div className="read-confirm-backdrop"><div ref={root} role="dialog" aria-modal="true" aria-labelledby={titleID} className="read-confirm-sheet" onKeyDown={event => {
    if (event.key === "Escape" && !busy) {event.preventDefault(); cancel();}
    if (event.key === "Tab") {
      const nodes = [...root.current!.querySelectorAll<HTMLElement>("button:not(:disabled),input:not(:disabled)")];
      const first = nodes[0], last = nodes[nodes.length - 1];
      if (event.shiftKey && document.activeElement === first) {event.preventDefault(); last?.focus();}
      if (!event.shiftKey && document.activeElement === last) {event.preventDefault(); first?.focus();}
    }
  }}>
    <h2 id={titleID}>{title}</h2>{children}
    <div className="read-approval-actions"><button type="button" disabled={busy} onClick={cancel}>돌아가기</button><button type="button" disabled={busy || disabled} onClick={confirm}>{ko.operatorConfirm}</button></div>
  </div></div>;
}

type ImeGuard = ReturnType<typeof useImeSubmitGuard>;

function Question({question, values, set, single, ime}: {question: InteractionQuestionCard; values: string[]; set: (values: string[]) => void; single: boolean; ime: ImeGuard}) {
  const offered = question.choices.map(choice => choice.label);
  const free = values.find(value => !offered.includes(value)) ?? "";
  return <fieldset className="read-operator-question"><legend>{question.header || question.question}</legend>
    {question.header && <p>{question.question}</p>}
    {question.choices.map(choice => <label className="read-checkbox" key={choice.label}><input type={single ? "radio" : "checkbox"} name={question.questionId} checked={values.includes(choice.label)} onChange={event => set(single ? [choice.label] : event.target.checked ? [...values, choice.label] : values.filter(value => value !== choice.label))} /><span>{choice.label}{choice.description && <small> — {choice.description}</small>}</span></label>)}
    {(question.allowsOther || question.choices.length === 0) && <label className="read-field">{question.isSecret ? "보호 입력" : "답변"}<input autoComplete="off" spellCheck={!question.isSecret} type={question.isSecret ? "password" : "text"} maxLength={65536} value={free} onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp} onChange={event => set([...values.filter(value => offered.includes(value)), ...(event.target.value ? [event.target.value] : [])])} /></label>}
  </fieldset>;
}

const OPAQUE_REF = /^[A-Za-z0-9._:-]{1,256}$/;

export function validateOperatorCard(c: OperatorCard): OperatorCard {
  if (!OPAQUE_REF.test(c.interactionId) || !(c.state in interactionStateCopy) || !(c.kind in kindCopy) || c.decisions.some(d => !(d in decisionCopy))) throw new Error("invalid operator card");
  if (c.supported && (c.state !== InteractionState.PENDING || c.interactionRevision < 1n || c.runRevision < 1n || c.threadGeneration < 1n || !OPAQUE_REF.test(c.turnRef) || !c.maximumResponseBytes || c.maximumResponseBytes > 262144 || !c.decisions.length)) throw new Error("invalid actionable card");
  const detailKind = c.detail.case === "command" ? InteractionKind.COMMAND : c.detail.case === "file" ? InteractionKind.FILE : c.detail.case === "input" ? InteractionKind.INPUT : c.detail.case === "permission" ? InteractionKind.PERMISSION : c.detail.case === "mcp" ? InteractionKind.MCP : InteractionKind.UNSUPPORTED;
  if (c.supported && c.kind !== detailKind) throw new Error("mismatched card detail");
  if (c.kind === InteractionKind.INPUT && c.decisions.some(d => d !== InteractionDecision.ANSWER) || c.kind !== InteractionKind.INPUT && c.decisions.includes(InteractionDecision.ANSWER)) throw new Error("invalid card decision");
  return c;
}

export function isInteractionInputRejected(error: unknown): boolean {
  if (!(error instanceof ConnectError) || error.code !== Code.InvalidArgument) return false;
  const details = error.findDetails(DomainErrorSchema);
  return details.length === 1 && details[0]!.code === ErrorCode.INVALID_REQUEST && details[0]!.action === ActionClass.FIX_REQUEST;
}

export function OperatorCardView({clients, sessionId, interactionId, attempt, allowed, changed}: {clients: ReadClients; sessionId: string; interactionId: string; attempt: InteractionAttempt | undefined; allowed: boolean; changed: () => void}) {
  const query = useQueryClient();
  const ime = useImeSubmitGuard();
  const card = useQuery({queryKey: ["operator-card", sessionId, interactionId], queryFn: async ({signal}) => {
    const result = await clients.operator.getInteraction({sessionId, interactionId}, {signal});
    if (!result.card || result.card.interactionId !== interactionId || !(result.card.state in interactionStateCopy)) throw new Error("invalid operator card");
    return validateOperatorCard(result.card);
  }, enabled: !attempt?.originalScopeUnavailable, retry: 0, refetchInterval: 5000});
  const [answers, setAnswers] = useState<Record<string, string[]>>({});
  const [permissions, setPermissions] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<string>();
  const [uncertain, setUncertain] = useState(false);
  const [stepUp, setStepUp] = useState<"required" | "verified">();
  const passwordInput = useRef<HTMLInputElement>(null);
  const passwordPending = useRef(false);
  const answerMemory = useRef(answers);
  answerMemory.current = answers;
  useEffect(() => () => {for (const values of Object.values(answerMemory.current)) values.fill("");}, []);
  const [ownAttempt, setOwnAttempt] = useState<InteractionAttempt>();
  const currentAttempt = attempt?.originalScopeUnavailable ? attempt : ownAttempt ?? attempt;
  const accepted = currentAttempt?.status === AttemptStatus.ACCEPTED;
  const c = card.data;
  const secret = c?.containsProtectedInput ?? false;
  const secretIDs = useRef(new Set<string>());
  useEffect(() => {
    const questions = c?.detail.case === "input" ? c.detail.value.questions : c?.detail.case === "mcp" ? c.detail.value.questions : [];
    secretIDs.current = new Set(questions.filter(q => q.isSecret).map(q => q.questionId));
  }, [c]);
  const clearSecrets = () => setAnswers(previous => Object.fromEntries(Object.entries(previous).filter(([id]) => !secretIDs.current.has(id))));
  useEffect(() => {if (secret || card.isError) clearSecrets();}, [c?.interactionRevision, card.isError]);
  const expired = c?.expiresAt ? Number(c.expiresAt.seconds) * 1000 <= Date.now() : false;
  const mutable = Boolean(c?.supported && c.state === InteractionState.PENDING && !expired && allowed && !card.isError && !busy && !uncertain && !accepted && !currentAttempt?.originalScopeUnavailable && !currentAttempt?.reentryRequired && currentAttempt?.status !== AttemptStatus.UNKNOWN && currentAttempt?.status !== AttemptStatus.PENDING);
  async function resolve(decision: InteractionDecision, recovery?: InteractionRecoveryAction) {
    if (!c || busy || ime.blocksSubmit()) return;
    const questions = c.detail.case === "input" ? c.detail.value.questions : c.detail.case === "mcp" ? c.detail.value.questions : [];
    const accepts = decision === InteractionDecision.ACCEPT_ONCE || decision === InteractionDecision.ANSWER;
    const values = accepts ? questions.map(q => ({questionId: q.questionId, values: [...(answers[q.questionId] ?? [])]})) : [];
    const grants = accepts ? [...permissions] : [];
    setBusy(true); setFailure(undefined); setUncertain(true); setStepUp(undefined);
    if (secret) clearSecrets();
    try {
      const result = recovery && currentAttempt ? await clients.operator.recoverInteraction({sessionId, attemptId: currentAttempt.attemptId, action: recovery, ...(recovery === InteractionRecoveryAction.REENTER ? {decision, answers: values, grantedPermissions: grants} : {})}) :
        await clients.operator.resolveInteraction({sessionId, interactionId, clientAttemptId: crypto.randomUUID(), interactionRevision: c.interactionRevision, runRevision: c.runRevision, threadGeneration: c.threadGeneration, turnRef: c.turnRef, decision, answers: values, grantedPermissions: grants});
      if (result.attempt) {setOwnAttempt(result.attempt); setUncertain(false);}
      if (result.card) query.setQueryData(["operator-card", sessionId, interactionId], result.card);
      changed();
      void card.refetch();
    } catch (error) {
      // Only this remote pre-dispatch refusal permits a fresh answer after step-up.
      if (!recovery && secret && clients.stepUp && error instanceof ConnectError &&
          error.code === Code.PermissionDenied && error.rawMessage === "protected interaction requires step-up") {
        setUncertain(false);
        setStepUp("required");
      } else if (isInteractionInputRejected(error)) {
        setUncertain(false);
        setFailure(ko.writeInvalid);
      } else setFailure(ko.writeUnknown);
      clearSecrets(); changed();
    }
    finally {for (const value of values) value.values.fill(""); grants.fill(""); setBusy(false);}
  }
  async function verifyPassword(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!clients.stepUp || !mutable || passwordPending.current || !passwordInput.current || ime.blocksSubmit()) return;
    const password = passwordInput.current.value;
    passwordInput.current.value = "";
    passwordPending.current = true;
    setBusy(true); setFailure(undefined);
    try {
      await clients.stepUp(password);
      setStepUp("verified");
    } catch (error) {
      setFailure(error instanceof AuthFailure && error.kind === "credentials" ? ko.badPassword :
        error instanceof AuthFailure && error.kind === "rate-limit" ? ko.rateLimit : ko.stepUpError);
    } finally {
      passwordPending.current = false;
      setBusy(false);
    }
  }
  if (currentAttempt?.originalScopeUnavailable) return <article className="read-banner" role="status"><p>{ko.originalScopeUnavailable}</p></article>;
  if (!c) return <article className="read-approval">{card.isError ? <p role="alert">{ko.readError}</p> : <p>{ko.loading}</p>}</article>;
  const questions = c.detail.case === "input" ? c.detail.value.questions : c.detail.case === "mcp" ? c.detail.value.questions : [];
  const unknown = uncertain || currentAttempt?.status === AttemptStatus.UNKNOWN || currentAttempt?.status === AttemptStatus.PENDING;
  const needsStepUp = stepUp === "required";
  const acceptedState = currentAttempt?.resolution && currentAttempt.resolution in interactionStateCopy ? currentAttempt.resolution : InteractionState.ACKNOWLEDGED;
  let displayedState = expired && c.state === InteractionState.PENDING ? InteractionState.EXPIRED : c.state;
  if (accepted && c.state === InteractionState.PENDING) displayedState = acceptedState;
  return <article className="read-approval" data-interaction-id={interactionId} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}>
    <h2>{c.title || kindCopy[c.kind] || "확인 요청"}</h2><p role="status">{interactionStateCopy[displayedState]}</p>
    {c.detail.case === "command" && <><p>{c.detail.value.message}</p><p>{c.detail.value.reason}</p><p>작업 경로: {c.detail.value.relativeWorkingDirectory}</p><pre className="read-diff-drawer">{c.detail.value.command.length === 1 ? c.detail.value.command[0] : c.detail.value.command.map(argument => /^[A-Za-z0-9_./-]+$/.test(argument) ? argument : JSON.stringify(argument)).join(" ")}</pre></>}
    {c.detail.case === "file" && <><p>{c.detail.value.message}</p><p>{c.detail.value.reason}</p>{c.detail.value.changes.map(change => <details key={change.relativePath}><summary>{change.relativePath}{change.relativeMovePath ? ` → ${change.relativeMovePath}` : ""}</summary><pre className="read-diff-drawer">{change.unifiedDiff}</pre></details>)}{c.detail.value.verifiedDiff && <pre className="read-diff-drawer">{c.detail.value.verifiedDiff}</pre>}</>}
    {c.detail.case === "mcp" && <p>외부 도구: {c.detail.value.serverName}</p>}
    <fieldset disabled={accepted || busy || needsStepUp || (!allowed && !currentAttempt?.reentryRequired) || card.isError || !c.supported || expired || c.state !== InteractionState.PENDING}>
      {questions.map(question => <Question key={question.questionId} question={question} values={answers[question.questionId] ?? []} single={c.detail.case === "mcp"} ime={ime} set={values => setAnswers(previous => ({...previous, [question.questionId]: values}))} />)}
      {c.detail.case === "permission" && <><p>{c.detail.value.reason}</p>{c.detail.value.requestedPermissions.map(permission => <label className="read-checkbox" key={permission}><input type="checkbox" checked={permissions.includes(permission)} onChange={event => setPermissions(previous => event.target.checked ? [...previous, permission] : previous.filter(value => value !== permission))} /><span>{permission}</span></label>)}</>}
    </fieldset>
    {unknown && <div className="read-banner" role="status"><p>{ko.outcomeUnknown}</p>{currentAttempt?.reentryRequired && <p>결과를 먼저 확인했습니다. 계속 대기 중인 요청에만 보호 입력을 다시 입력해 주세요.</p>}
      <div className="read-approval-actions"><button type="button" disabled={busy} onClick={() => {if (currentAttempt) void resolve(InteractionDecision.UNSPECIFIED, InteractionRecoveryAction.CHECK_STATUS); else changed();}}>{ko.checkOutcome}</button>
      {currentAttempt?.retryAllowed && <button type="button" disabled={busy} onClick={() => void resolve(InteractionDecision.UNSPECIFIED, InteractionRecoveryAction.RETRY_SAME_KEY)}>{ko.retryOriginal}</button>}
      {currentAttempt?.reentryRequired && <button type="button" disabled={busy || card.isError || expired || !c.supported} onKeyDown={ime.onSubmitButtonKeyDown} onClick={() => {ime.explicitSubmit(); void resolve(c.kind === InteractionKind.INPUT ? InteractionDecision.ANSWER : InteractionDecision.ACCEPT_ONCE, InteractionRecoveryAction.REENTER);}}>보호 입력 다시 보내기</button>}</div>
    </div>}
    {needsStepUp && (mutable || busy) && <form aria-label={ko.stepUpConfirm} onSubmit={verifyPassword}>
      <p>{ko.stepUpPrompt}</p>
      <label className="read-field">{ko.password}<input ref={passwordInput} type="password" autoComplete="current-password" required disabled={busy}
        onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} /></label>
      <button type="submit" disabled={busy} onClick={ime.explicitSubmit} onKeyDown={ime.onSubmitButtonKeyDown}>{busy ? ko.stepUpPending : ko.stepUpConfirm}</button>
    </form>}
    {stepUp === "verified" && mutable && <p role="status">{ko.stepUpRetry}</p>}
    {failure && <p className="read-error" role="alert">{failure}</p>}
    {card.isError && <p role="alert">{ko.readError}</p>}
    <div className="read-approval-actions">{c.decisions.filter(d => d in decisionCopy).map(decision => <button key={decision} type="button" disabled={!mutable || needsStepUp} onKeyDown={ime.onSubmitButtonKeyDown} onClick={() => {ime.explicitSubmit(); void resolve(decision);}}>{decisionCopy[decision]}</button>)}</div>
  </article>;
}

export function runActionRequiresRepair(response?: RunActionResponse) {
  return response?.status === RunActionStatus.REJECTED && (response.action === OperatorAction.EXTERNAL_REPAIR || response.action === OperatorAction.UNSUPPORTED_CONTINUATION);
}

export function RunActionRejection({response}: {response: RunActionResponse}) {
  if (response.status !== RunActionStatus.REJECTED) return null;
  if (runActionRequiresRepair(response)) return <p role="status">요청이 거절됐습니다.</p>;
  const code = response.rejection?.code;
  const message = code === ErrorCode.RUN_STATE_CONFLICT ? ko.writeConflict
    : code === ErrorCode.WRITER_CONFLICT ? ko.writerBusy
    : code === ErrorCode.INVALID_REQUEST ? ko.writeInvalid
    : "현재 상태를 확인해 주세요.";
  return <p role="status">요청이 거절됐습니다. {message}</p>;
}

export function useOperatorStateQuery(clients: ReadClients, sessionId: string, closed: boolean) {
  return useQuery({
    queryKey: ["operator-state", sessionId],
    queryFn: async ({signal}) => {
      const value = await clients.operator.getOperatorState({sessionId}, {signal});
      if (!Object.values(OperatorAction).includes(value.action) || value.action === OperatorAction.UNSPECIFIED || value.canInterrupt && !OPAQUE_REF.test(value.turnRef)) {
        throw new Error("unknown operator action");
      }
      return value;
    },
    enabled: !closed && Boolean(clients.operator),
    retry: 0,
    refetchInterval: closed ? false : 5000,
  });
}

export function OperatorPanel({clients, sessionId, version, closed, changed, section = "all", navigate}: {clients: ReadClients; sessionId: string; version: number; closed: boolean; changed: () => void; section?: "all" | "cards" | "controls"; navigate?: (event: MouseEvent<HTMLAnchorElement>) => void}) {
  const query = useQueryClient();
  const state = useOperatorStateQuery(clients, sessionId, closed);
  const pending = useQuery({queryKey: ["operator-list", sessionId], queryFn: ({signal}) => clients.operator.listInteractions({sessionId}, {signal}), enabled: !closed && Boolean(clients.operator), retry: 0, refetchInterval: closed ? false : 5000});
  const [recentCards,setRecentCards] = useState<string[]>([]);
  useEffect(()=>{if(pending.data)setRecentCards(previous=>[...new Set([...pending.data.cards.map(c=>c.interactionId).slice(0,8),...previous])].slice(0,8));},[pending.data]);
  const [sheet, setSheet] = useState<"stop" | "close" | "release">();
  const [consent, setConsent] = useState(false);
  const consentContext = useRef<{required: boolean; turnRef: string} | undefined>(undefined);
  const consentHint = useId();
  const releaseHint = useId();
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<{kind: string; response?: RunActionResponse}>();
  const [failed, setFailed] = useState(false);
  const request = useRef<{kind: string; id: string; turnRef: string} | undefined>(undefined);
  const view = state.data;
  function openClose() {
    consentContext.current = {required: Boolean(view?.requiresInterruptConsent), turnRef: view?.turnRef ?? ""};
    setConsent(false);
    setSheet("close");
  }
  function cancelSheet() {setConsent(false); setSheet(undefined);}
  useEffect(() => {
    if (sheet !== "close" || !view) return;
    const previous = consentContext.current;
    if (state.isError || view.requiresInterruptConsent && (!previous?.required || previous.turnRef !== view.turnRef)) setConsent(false);
    consentContext.current = {required: view.requiresInterruptConsent, turnRef: view.turnRef};
  }, [sheet, view?.requiresInterruptConsent, view?.turnRef, state.isError]);
  useEffect(() => {
    if (state.isError || !view || view.outcomeUnknown) return;
    if (request.current?.kind === "stop" && request.current.turnRef !== view.turnRef) {
      request.current = undefined;
      setOutcome(undefined);
      setFailed(false);
    }
  }, [state.dataUpdatedAt, state.isError]);
  useEffect(() => {
    if (busy || state.isFetching || state.isError || !view || view.outcomeUnknown || !runActionRequiresRepair(outcome?.response)) return;
    if (view.action === OperatorAction.EXTERNAL_REPAIR || view.action === OperatorAction.UNSUPPORTED_CONTINUATION || !(view.canClose || view.canInterrupt || view.canRecover || view.canReconcile)) return;
    request.current = undefined;
    setOutcome(undefined);
    setFailed(false);
  }, [busy, state.isFetching, state.isError, state.dataUpdatedAt, outcome]);
  useEffect(() => {if (!closed && clients.operator) {void state.refetch(); void pending.refetch();}}, [version, closed]);
  function refresh() {changed(); if (!closed) {void state.refetch(); void pending.refetch();}}
  const [resumeBusy, setResumeBusy] = useState(false);
  const [resumedNotice, setResumedNotice] = useState(false);
  useEffect(() => {setResumedNotice(false);}, [sessionId]);
  async function resume() {
    if (busy || resumeBusy || !view?.canRecover || typeof clients.operator.resumeSession !== "function") return;
    setResumeBusy(true); setFailed(false); setResumedNotice(false);
    try {
      const summary = await clients.operator.resumeSession({sessionId});
      if (summary.state === SessionState.ACTIVE) setResumedNotice(true);
      refresh();
    } catch {
      setFailed(true);
    } finally {
      setResumeBusy(false);
    }
  }
  async function run(kind: "stop" | "close" | "recover" | "reconcile" | "release") {
    if (busy || !view || state.isError || runActionRequiresRepair(outcome?.response)) return;
    if (kind === "release" && (!view.canReleaseWriter || view.releaseOutcomeUnknown || outcome?.kind === "release" && (!outcome.response || outcome.response.status === RunActionStatus.UNKNOWN))) return;
    if (kind === "close" && (!view.canClose || view.requiresInterruptConsent && !consent) || kind === "stop" && !view.canInterrupt) return;
    const settled = outcome?.response && [RunActionStatus.REJECTED, RunActionStatus.CONFIRMED, RunActionStatus.STATE_OBSERVED].includes(outcome.response.status);
    if (request.current?.kind !== kind || settled) request.current = {kind, id: crypto.randomUUID(), turnRef: view.turnRef};
    const q = {sessionId, clientRequestId: request.current.id, confirmed: true, interruptConsent: consent};
    setBusy(true); setFailed(false);
    let repairRefreshed = false;
    try {
      const response = kind === "release" ? await clients.operator.releaseWriter({sessionId, clientRequestId: q.clientRequestId, confirmed: true}) : kind === "stop" ? await clients.operator.interrupt(q) : kind === "close" ? await clients.operator.close(q) : kind === "recover" ? await clients.operator.recoverRun(q) : await clients.operator.reconcileRun(q);
      if (!Object.values(RunActionStatus).includes(response.status) || response.status === RunActionStatus.UNSPECIFIED || !Object.values(OperatorAction).includes(response.action) || response.action === OperatorAction.UNSPECIFIED) throw new Error("unknown run action outcome");
      if (response.rejection && (!Object.values(ErrorCode).includes(response.rejection.code) || response.rejection.code === ErrorCode.UNSPECIFIED || !Object.values(ActionClass).includes(response.rejection.action) || response.rejection.action === ActionClass.UNSPECIFIED)) throw new Error("unknown run action rejection");
      if (request.current?.id === q.clientRequestId) setOutcome({kind, response});
      if (runActionRequiresRepair(response)) {
        // Wait for a post-response authority read before retiring a local block.
        await state.refetch();
        repairRefreshed = true;
      }
    } catch {if (request.current?.id === q.clientRequestId) {setOutcome({kind}); setFailed(true);}}
    finally {setBusy(false); setSheet(undefined); setConsent(false); if (repairRefreshed) {changed(); void pending.refetch();} else refresh();}
  }
  useEffect(() => {
    if (request.current?.kind !== "release" || busy || state.isFetching || state.isError || !view || view.releaseOutcomeUnknown) return;
    if (view.writerState === "WRITER_AUTHORITY_STATE_NONE" || view.writerState === "WRITER_AUTHORITY_STATE_ACTIVE" && !view.writerOwned) {
      request.current = undefined; setOutcome(undefined); setFailed(false);
    }
  }, [busy, state.isFetching, state.isError, state.dataUpdatedAt]);
  if (closed) return null;
  if (!clients.operator) return section === "cards" ? null : <p className="read-banner">작업 제어 연결을 확인해 주세요.</p>;
  const external = runActionRequiresRepair(outcome?.response) || view?.action === OperatorAction.EXTERNAL_REPAIR || view?.action === OperatorAction.UNSUPPORTED_CONTINUATION;
  const unknown = outcome && (!outcome.response || outcome.response.status === RunActionStatus.UNKNOWN) || view?.outcomeUnknown || view?.releaseOutcomeUnknown;
  const ids = [...new Set([...recentCards,...(pending.data?.cards.map(c => c.interactionId) ?? []), ...(pending.data?.attempts.filter(a => a.status === AttemptStatus.UNKNOWN || a.status === AttemptStatus.PENDING).map(a => a.interactionId) ?? []), ...(pending.data?.attempts.filter(a => a.status === AttemptStatus.ACCEPTED || a.status === AttemptStatus.REJECTED).slice(0,8).map(a => a.interactionId) ?? [])])];

  if (section === "cards") {
    if (!ids.length) return null;
    return <section id="read-pending-approvals" tabIndex={-1} className="read-approval-priority" aria-label="승인 대기 요청">
      {ids.map(id => <OperatorCardView key={id} clients={clients} sessionId={sessionId} interactionId={id} attempt={pending.data?.attempts.find(a => a.interactionId === id && (a.status === AttemptStatus.UNKNOWN || a.status === AttemptStatus.PENDING))} allowed={!state.isError && !pending.isError && Boolean(view?.canResolve)} changed={refresh} />)}
    </section>;
  }

  const cachedSessions = query.getQueryData<InfiniteData<ListSessionsResponse>>(["sessions"])?.pages.flatMap(page => page.sessions);
  const ownerDisplay = view && !state.isError && view.writerState === "WRITER_AUTHORITY_STATE_ACTIVE" && !view.writerOwned
    ? safeWriterOwnerDisplay(view.writerOwnerRef, sessionId, cachedSessions)
    : undefined;

  return <section aria-label="작업 제어">
    {view && !state.isError && view.writerState && <>
      <p role="status">{view.writerState === "WRITER_AUTHORITY_STATE_NONE" ? "현재 쓰기 담당이 없습니다." : view.writerState === "WRITER_AUTHORITY_STATE_ACTIVE" ? view.writerOwned ? "현재 이 세션이 쓰기 담당입니다." : "현재 다른 세션이 쓰기를 점유하고 있습니다." : "쓰기 점유 상태를 확인해 주세요."}</p>
      {ownerDisplay && <p className="read-muted-text">쓰기 점유 대상: {ownerDisplay.sessionId ? <a href={`/s/${encodeURIComponent(ownerDisplay.sessionId)}`} onClick={navigate}>{ownerDisplay.label}</a> : <code>{ownerDisplay.label}</code>}</p>}
    </>}
    {view?.closing && <p className="read-banner" role="status">{view.attention ? ko.operatorStalled : ko.operatorClosing}</p>}
    {external && <p className="read-banner" role="status">{view?.controllerRefreshPending ? "Controller 검증이 아직 완료되지 않았습니다. 이 Mac에서 준비된 Controller를 다시 선택해 확인해 주세요. 검증 전에는 작업을 보낼 수 없습니다." : view?.action === OperatorAction.UNSUPPORTED_CONTINUATION ? ko.operatorContinuation : ko.operatorExternal}</p>}
    {unknown && <div className="read-banner" role="status"><p>{view?.originalScopeUnavailable ? ko.originalScopeUnavailable : view?.releaseOutcomeUnknown ? "쓰기 점유 해제 요청의 결과는 미확인입니다. 현재 상태에 따라 다른 작업은 계속할 수 있으며, 같은 해제 요청은 다시 보내지 않습니다." : ko.outcomeUnknown}</p>{view?.originalScopeUnavailable && view.outcomeUnknown && <p>별도로 진행한 요청의 현재 상태를 확인해 주세요.</p>}{(!view?.originalScopeUnavailable || view.outcomeUnknown) && <button type="button" disabled={busy} onClick={refresh}>{ko.checkOutcome}</button>}</div>}
    {outcome?.response?.status === RunActionStatus.REQUESTED && <p role="status">중단을 요청했습니다. 실제 작업 상태를 확인하고 있습니다.</p>}
    {outcome?.response?.status === RunActionStatus.STATE_OBSERVED && <p role="status">{outcome.kind === "release" ? "현재 쓰기 점유가 해제된 상태를 확인했습니다." : "해당 작업의 종료 상태를 확인했습니다."}</p>}
    {outcome?.response?.status === RunActionStatus.REJECTED && <RunActionRejection response={outcome.response} />}
    {outcome?.response?.status === RunActionStatus.CONFIRMED && <p role="status">{outcome.kind === "close" ? "전체 세션의 종료를 확인했습니다." : "복구 후 상태를 확인했습니다."}</p>}
    {resumedNotice && <p role="status">{ko.resumedNotice}</p>}
    {(state.isError || pending.isError) && <p className="read-error" role="alert">{ko.readError}</p>}
    {failed && !unknown && <p className="read-error" role="alert">{ko.writeUnknown}</p>}
    <div className="read-approval-actions">
      <button type="button" disabled={busy || resumeBusy || state.isError || !view?.canInterrupt || external || request.current?.kind === "stop" && request.current.turnRef === view.turnRef && (!outcome?.response || outcome.response.status === RunActionStatus.REQUESTED || outcome.response.status === RunActionStatus.UNKNOWN)} onClick={() => {setConsent(false); setSheet("stop");}}>{ko.operatorStop}</button>
      <button type="button" role={view?.requiresInterruptConsent ? "switch" : undefined} aria-checked={view?.requiresInterruptConsent ? consent : undefined} aria-describedby={view?.requiresInterruptConsent ? consentHint : undefined} disabled={busy || resumeBusy || state.isError || !view?.canClose || external} onClick={openClose}>{view?.requiresInterruptConsent ? ko.operatorStopAndClose : ko.operatorClose}</button>
      <button type="button" aria-describedby={view && !state.isError && !view.canReleaseWriter ? releaseHint : undefined} disabled={busy || resumeBusy || Boolean(unknown) || state.isError || !view?.canReleaseWriter || view.releaseOutcomeUnknown || external} onClick={() => {setConsent(false); setSheet("release");}}>쓰기 점유 해제</button>
      {!external && view?.canRecover && <button type="button" className="read-primary-btn" disabled={busy || resumeBusy || state.isError} onClick={() => void (typeof clients.operator.resumeSession === "function" ? resume() : run("recover"))}>{ko.resumeSession}</button>}
      {!external && view?.canReconcile && <button type="button" disabled={busy || resumeBusy || state.isError} onClick={() => void run("reconcile")}>상태 조정</button>}
    </div>
    {view && !state.isError && !view.canReleaseWriter && <p id={releaseHint} className="read-hint">쓰기 점유 해제는 이 세션이 점유하고 진행 중인 작업이나 미해결 요청이 없을 때 가능합니다.</p>}
    {view?.requiresInterruptConsent && <p id={consentHint} className="read-hint">{ko.operatorCloseConsentHint}</p>}
    {section === "all" && ids.map(id => <OperatorCardView key={id} clients={clients} sessionId={sessionId} interactionId={id} attempt={pending.data?.attempts.find(a => a.interactionId === id && (a.status === AttemptStatus.UNKNOWN || a.status === AttemptStatus.PENDING))} allowed={!state.isError && !pending.isError && Boolean(view?.canResolve)} changed={refresh} />)}
    {sheet && <ConfirmSheet title={sheet === "release" ? "쓰기 점유를 해제할까요?" : sheet === "stop" ? "작업을 중단할까요?" : "전체 세션을 닫을까요?"} busy={busy} disabled={state.isError || !view || external || sheet === "close" && (!view.canClose || view.requiresInterruptConsent && !consent) || sheet === "stop" && !view.canInterrupt || sheet === "release" && (!view.canReleaseWriter || Boolean(unknown))} cancel={cancelSheet} confirm={() => void run(sheet)}>
      <p>{sheet === "release" ? "이 세션의 쓰기 점유만 해제합니다. 생성할 때 선택한 편집 가능 모드는 유지되며, 현재 권한은 다시 확인합니다." : sheet === "stop" ? "현재 턴의 중단을 요청합니다. 결과는 실제 상태를 확인한 뒤 표시합니다." : "하위 작업을 포함한 전체 세션의 종료를 요청합니다. 초안과 결과는 보존됩니다."}</p>
      {sheet === "close" && view?.requiresInterruptConsent && <label className="read-checkbox"><input type="checkbox" checked={consent} onChange={event => setConsent(event.target.checked)} /><span>진행 중이거나 상태가 확인되지 않은 작업을 중단하는 데 동의합니다.</span></label>}
    </ConfirmSheet>}
  </section>;
}
