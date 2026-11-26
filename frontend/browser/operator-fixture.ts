import {Code, ConnectError} from "@connectrpc/connect";
import {ActionClass, DomainErrorSchema, ErrorCode} from "../../api/generated/ts/gul/v2/gul_pb";
import {create, clone, toBinary} from "@bufbuild/protobuf";
import {CommandApprovalCardSchema, FileApprovalCardSchema, UserInputCardSchema, InteractionQuestionCardSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {AttemptStatus, Health, InteractionDecision, InteractionKind, InteractionState, InteractionRecoveryAction, OperatorAction, RunActionStatus, SessionMode, SessionState, SessionSummarySchema, GetOperatorStateResponseSchema, ListInteractionsResponseSchema, OperatorCardSchema, InteractionAttemptSchema, GetInteractionResponseSchema, ResolveInteractionResponseSchema, RunActionResponseSchema, type OperatorCard, type InteractionAttempt} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "../src/read-clients";

const enabled = new URLSearchParams(location.search).has("operator");
const secret = new URLSearchParams(location.search).has("secret");
const unknown = new URLSearchParams(location.search).has("operator-unknown");
const counters = {release: 0, releaseKeys: [] as string[], resolveCalls: 0, resolve: 0, interrupt: 0, close: 0, recover: 0, reenter: 0, keys: [] as string[], runKeys: [] as string[]};
Object.assign(window, {fixtureOperator: counters});
const writerEnabled = new URLSearchParams(location.search).has("writer");
let writerOwned = true;
let writerUnknown = false;
let originalScopeUnavailable = false;
window.addEventListener("fixture-original-scope-unavailable", () => {originalScopeUnavailable=true;writerUnknown=true;for(const attempt of attempts){attempt.originalScopeUnavailable=true;attempt.retryAllowed=false;attempt.reentryRequired=false;}});
let writerState = "WRITER_AUTHORITY_STATE_ACTIVE";
window.addEventListener("fixture-writer-observed", () => {writerOwned=false;writerUnknown=false;originalScopeUnavailable=false;writerState="WRITER_AUTHORITY_STATE_NONE";});
window.addEventListener("fixture-writer-foreign", () => {writerOwned=false;writerUnknown=false;originalScopeUnavailable=false;writerState="WRITER_AUTHORITY_STATE_ACTIVE";});
let closing = false;
let requiresConsent = !new URLSearchParams(location.search).has("idle-operator");
window.addEventListener("fixture-operator-running",()=>{requiresConsent=true;turnRef="9".repeat(64);});
let runUnknown = false;
window.addEventListener("fixture-current-unknown",()=>{runUnknown=true;});
window.addEventListener("fixture-current-known",()=>{runUnknown=false;});
let external = false;
let attention = false;
let revision = 1n;
let turnRef = "f".repeat(64);
let rejectClose = false;
let finishStop: (()=>void) | undefined;
const stopDelay = new URLSearchParams(location.search).has("stop-delay");
window.addEventListener("fixture-operator-finish-stop",()=>{finishStop?.();});
const stopAck = new URLSearchParams(location.search).has("stop-ack");
const receiptDelay = new URLSearchParams(location.search).has("receipt-delay");
let holdCard = false;
let releaseCards: (() => void)[] = [];
window.addEventListener("fixture-operator-release-card", () => {holdCard = false; for (const release of releaseCards.splice(0)) release();});
let attempts: InteractionAttempt[] = [];
const inputID = "a".repeat(64);
const cards: OperatorCard[] = enabled ? [
  create(OperatorCardSchema, {interactionId:inputID, kind:InteractionKind.INPUT, title:"실행에 필요한 답변", state:InteractionState.PENDING, containsProtectedInput:secret, supported:true, interactionRevision:revision, runRevision:1n, threadGeneration:1n, turnRef:"f".repeat(64), maximumResponseBytes:65536, decisions:[InteractionDecision.ANSWER], detail:{case:"input",value:create(UserInputCardSchema,{isBlocking:true,questions:[create(InteractionQuestionCardSchema,{questionId:"q",question:"값을 입력해 주세요",isSecret:secret})]})}}),
  create(OperatorCardSchema, {interactionId:"b".repeat(64),kind:InteractionKind.COMMAND,title:"명령 실행 승인",state:InteractionState.PENDING,supported:true,interactionRevision:1n,runRevision:1n,threadGeneration:1n,turnRef:"f".repeat(64),maximumResponseBytes:65536,decisions:[InteractionDecision.ACCEPT_ONCE,InteractionDecision.DECLINE,InteractionDecision.CANCEL],detail:{case:"command",value:create(CommandApprovalCardSchema,{title:"명령",message:"변경 확인",relativeWorkingDirectory:".",command:["git","status"]})}}),
  create(OperatorCardSchema, {interactionId:"c".repeat(64),kind:InteractionKind.FILE,title:"파일 변경 승인",state:InteractionState.PENDING,supported:true,interactionRevision:1n,runRevision:1n,threadGeneration:1n,turnRef:"f".repeat(64),maximumResponseBytes:65536,decisions:[InteractionDecision.ACCEPT_ONCE,InteractionDecision.DECLINE,InteractionDecision.CANCEL],detail:{case:"file",value:create(FileApprovalCardSchema,{title:"파일",message:"변경 검토",verifiedDiff:"+ checked change",changes:[{relativePath:"src/main.go",kind:"update",unifiedDiff:"- old\n+ new"}]})}}),
  create(OperatorCardSchema,{interactionId:"d".repeat(64),kind:InteractionKind.UNSUPPORTED,title:"지원되지 않는 연결 요청",state:InteractionState.UNSUPPORTED,supported:false}),
] : [];
window.addEventListener("fixture-operator-update",()=>{revision++;if(cards[0])cards[0].interactionRevision=revision;});
window.addEventListener("fixture-operator-external",()=>{external=true;});
window.addEventListener("fixture-operator-stalled",()=>{closing=true;attention=true;});
window.addEventListener("fixture-operator-progress",()=>{attention=false;});
window.addEventListener("fixture-operator-elsewhere",()=>{if(cards[0]){cards[0].state=InteractionState.RESOLVED_ELSEWHERE;cards[0].supported=false;}});
window.addEventListener("fixture-operator-expired",()=>{if(cards[0]){cards[0].state=InteractionState.EXPIRED;cards[0].supported=false;}});
window.addEventListener("fixture-operator-new-turn",()=>{turnRef="e".repeat(64);runUnknown=false;});
window.addEventListener("fixture-operator-reject-close",()=>{rejectClose=true;});
window.addEventListener("fixture-operator-unresolved",()=>{if(cards[0]){cards[0].state=InteractionState.UNSPECIFIED;cards[0].supported=false;attempts=[create(InteractionAttemptSchema,{attemptId:"unresolved-attempt",interactionId:cards[0].interactionId,status:AttemptStatus.UNKNOWN,action:OperatorAction.REFRESH})];}});
window.addEventListener("fixture-operator-acknowledged",()=>{if(cards[0]){cards[0].state=InteractionState.ACKNOWLEDGED;cards[0].supported=false;}});
window.addEventListener("fixture-operator-provider-failed",()=>{if(cards[0]){cards[0].state=InteractionState.PROVIDER_FAILED;cards[0].supported=false;}});
window.addEventListener("fixture-operator-stale",()=>{if(cards[0]){cards[0].state=InteractionState.STALE;cards[0].supported=false;}});
function actionResponse(status:RunActionStatus){return create(RunActionResponseSchema,{attemptId:"local-run-attempt",status,action:OperatorAction.REFRESH});}
export const operatorFixture: ReadClients["operator"] = {
 async listInteractions(){return create(ListInteractionsResponseSchema,{cards:cards.filter(c=>c.state===InteractionState.PENDING||c.state===InteractionState.UNSUPPORTED).map(c=>clone(OperatorCardSchema,c)),attempts:attempts.map(a=>clone(InteractionAttemptSchema,a))});},
 async getInteraction(q){if(holdCard&&q.interactionId===inputID)await new Promise<void>(resolve=>releaseCards.push(resolve));const card=cards.find(c=>c.interactionId===q.interactionId);if(!card)throw Error("fixture card unavailable");return create(GetInteractionResponseSchema,{card:clone(OperatorCardSchema,card)});},
 async resolveInteraction(q){
  counters.resolveCalls++;
  const card=cards.find(c=>c.interactionId===q.interactionId);if(!card)throw Error("fixture card unavailable");
  if(q.interactionRevision!==card.interactionRevision)throw Error("stale");
  if(card.kind===InteractionKind.INPUT && (!q.answers?.length || q.answers.some(a=>!a.values?.length))){
   const invalid = new ConnectError("invalid input",Code.InvalidArgument);
   invalid.details.push({type:DomainErrorSchema.typeName,value:toBinary(DomainErrorSchema,create(DomainErrorSchema,{code:ErrorCode.INVALID_REQUEST,action:ActionClass.FIX_REQUEST}))});
   throw invalid;
  }
  if(new URLSearchParams(location.search).has("operator-transport-error"))throw Error("response lost");
  counters.resolve++;counters.keys.push(q.clientAttemptId??"");
  const lost=unknown&&card.kind===InteractionKind.INPUT;
  const resolution=q.decision===InteractionDecision.DECLINE?InteractionState.DENIED:q.decision===InteractionDecision.CANCEL?InteractionState.CANCELLED:q.decision===InteractionDecision.ANSWER?InteractionState.ANSWERED:InteractionState.APPROVED;
  const attempt=create(InteractionAttemptSchema,{attemptId:"local-"+counters.resolve,interactionId:card.interactionId,status:lost?AttemptStatus.UNKNOWN:AttemptStatus.ACCEPTED,resolution:lost?InteractionState.UNSPECIFIED:resolution,reentryRequired:lost&&secret,retryAllowed:lost&&!secret,action:OperatorAction.REFRESH});
  attempts=[...attempts.filter(a=>a.interactionId!==card.interactionId),attempt];
  if(!lost){card.state=resolution;card.supported=false;}
  if(receiptDelay&&card.kind===InteractionKind.INPUT){attempt.resolution=InteractionState.ACKNOWLEDGED;card.state=InteractionState.ACKNOWLEDGED;holdCard=true;return create(ResolveInteractionResponseSchema,{attempt:clone(InteractionAttemptSchema,attempt)});}
  return create(ResolveInteractionResponseSchema,{card:clone(OperatorCardSchema,card),attempt:clone(InteractionAttemptSchema,attempt)});
 },
 async recoverInteraction(q){
  const attempt=attempts.find(a=>a.attemptId===q.attemptId);if(!attempt)throw Error("fixture attempt unavailable");
  const card=cards.find(c=>c.interactionId===attempt.interactionId)!;
  if(q.action===InteractionRecoveryAction.REENTER){counters.reenter++;attempt.status=AttemptStatus.ACCEPTED;attempt.resolution=InteractionState.ANSWERED;attempt.reentryRequired=false;card.state=InteractionState.ANSWERED;card.supported=false;}
  return create(ResolveInteractionResponseSchema,{card:clone(OperatorCardSchema,card),attempt:clone(InteractionAttemptSchema,attempt)});
 },
 async getOperatorState(){return create(GetOperatorStateResponseSchema,{canReleaseWriter:writerEnabled&&writerOwned&&!writerUnknown&&!closing&&!external,writerState:writerEnabled?writerState:"",writerOwned:writerEnabled&&writerOwned,writerOwnerRef:writerEnabled&&writerState!=="WRITER_AUTHORITY_STATE_NONE"?(writerOwned?"a":"b").repeat(64):"",turnRef,outcomeUnknown:runUnknown,releaseOutcomeUnknown:writerUnknown,originalScopeUnavailable,canInterrupt:enabled&&!closing&&!external&&!runUnknown,canClose:enabled&&!closing&&!external&&!runUnknown,canResolve:enabled&&!closing&&!external&&!runUnknown,requiresInterruptConsent:requiresConsent,closing,attention,action:external?OperatorAction.EXTERNAL_REPAIR:OperatorAction.NONE});},
 async releaseWriter(q){if(!writerEnabled||!writerOwned||writerUnknown||!q.confirmed)throw new ConnectError("release unavailable",Code.FailedPrecondition);counters.release++;counters.releaseKeys.push(q.clientRequestId??"");writerUnknown=true;throw new ConnectError("fixture lost tokenless release response",Code.Unavailable);},
 async interrupt(q){counters.interrupt++;counters.runKeys.push(q.clientRequestId??"");runUnknown=!(stopAck||stopDelay);if(stopDelay&&counters.interrupt===1)await new Promise<void>(resolve=>{finishStop=resolve;});return actionResponse(stopAck||stopDelay?RunActionStatus.REQUESTED:RunActionStatus.UNKNOWN);},
 async close(q){if(!q.confirmed||requiresConsent&&!q.interruptConsent)throw Error("missing consent");counters.close++;counters.runKeys.push(q.clientRequestId??"");if(rejectClose){rejectClose=false;return actionResponse(RunActionStatus.REJECTED);}closing=true;return actionResponse(RunActionStatus.PENDING);},
 async recoverRun(){counters.recover++;return actionResponse(RunActionStatus.UNKNOWN);},
 async reconcileRun(){counters.recover++;return actionResponse(RunActionStatus.UNKNOWN);},
 async resumeSession(q){counters.recover++;return create(SessionSummarySchema,{sessionId:q.sessionId??"session",workspaceId:"workspace",name:"재개된 세션",mode:SessionMode.CAN_EDIT,state:SessionState.ACTIVE,health:Health.READY});},
};
