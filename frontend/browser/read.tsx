import {create} from "@bufbuild/protobuf";
import {createRoot} from "react-dom/client";
import {AttemptStatus, AttemptSubstate, CreationRecoveryAction, CreationAttemptSummarySchema, CreateSessionResponseSchema, RecoverCreationResponseSchema, SubmitRecoveryAction, SubmitAttemptSummarySchema, SubmitResponseSchema, ResolveUnknownSubmitResponseSchema, type CreationAttemptSummary, type SubmitAttemptSummary, ConversationKind, FocusResponseSchema, GetDraftResponseSchema, GetSessionResponseSchema, Health, ListConversationResponseSchema, ListSessionsResponseSchema, ReadOriginalResponseSchema, SaveDraftResponseSchema, SessionMode, SessionState, SessionSummarySchema, UpdateSessionResponseSchema, WatchResponseSchema, DeltaKind} from "../../api/generated/ts/gul/v2/gul_pb";
import "../src/styles.css";
import {ReadApp} from "../src/read-app";
import {createSettingsFixture} from "./settings-fixture";
import {createPushFixture} from "./push-fixture";
import {operatorFixture} from "./operator-fixture";
import {resultFixture} from "./result-fixture";
import {DraftAttachmentSchema, type DraftAttachment} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "../src/read-clients";
import {GetCreationOptionsResponseSchema, GetSummaryResponseSchema, DiagnosticHealth, ListRolesResponseSchema, RoleDetailResponseSchema, RoleOptionSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {comparisonControl, fileCalls, readFilesFixture} from "./read-files-fixture";
Object.assign(window, {fixtureFiles: fileCalls, fixtureComparison: comparisonControl});

const session = create(SessionSummarySchema, {sessionId: "session-one", workspaceId: "workspace", name: "한글 읽기 세션", mode: SessionMode.UNKNOWN, state: SessionState.NEEDS_ATTENTION, health: Health.READY, preview: "대화와 이전 메시지를 확인해 주세요", pendingApprovals: 1});
let draftContent = "";
let draftRevision = 0n;
let draftAttachments: DraftAttachment[] = [];
const attachmentCalls = {stage: 0, discard: 0, failMutation: false, failRead: false};
Object.assign(window, {fixtureAttachments: attachmentCalls});
let createdSession: typeof session | undefined;
let creation: CreationAttemptSummary | undefined;
let openSubmit: SubmitAttemptSummary | undefined;
let creationUnknown = new URLSearchParams(location.search).has("creation-unknown");
const creationClosable = new URLSearchParams(location.search).has("creation-closable");
let creationLossBeforeStore = new URLSearchParams(location.search).has("creation-loss-before-store");
let workspaceInventoryUnavailable = new URLSearchParams(location.search).has("workspace-inventory-unavailable");
let otherCreation = new URLSearchParams(location.search).has("creation-unrelated-refusal") ? create(CreationAttemptSummarySchema, {
  clientAttemptId: "other-creation", attemptId: "other-operation", name: "별개의 생성 요청",
  workspaceId: "workspace", mode: SessionMode.CAN_EDIT, status: AttemptStatus.REJECTED, substate: AttemptSubstate.NONE,
  model: "gpt-5", effort: "low", initialPrompt: "별개의 초안", discardAllowed: true,
}) : undefined;
let acceptOriginal = false;
let transportLoss = new URLSearchParams(location.search).has("submit-transport-loss");
const submits = new Map<string, SubmitAttemptSummary>();
const writes = {createCalls: 0, createKeys: [] as string[], submitCalls: 0, submitFields: [] as string[], recoveredSends: 0};
Object.assign(window, {fixtureWrites: writes});
window.addEventListener("fixture-accept-submit", () => {acceptOriginal = true;});
window.addEventListener("fixture-workspaces-ready", () => {workspaceInventoryUnavailable = false;});
function acceptSubmit(attempt: SubmitAttemptSummary) {
  attempt.status = AttemptStatus.ACCEPTED; attempt.locked = false; attempt.replayAllowed = false;
  if (draftRevision === attempt.consumedDraftRevision) {draftContent = ""; draftAttachments = []; draftRevision++;}
  openSubmit = undefined;
}
function bindCreation() {
  createdSession = create(SessionSummarySchema, {sessionId: "session-created", workspaceId: "workspace", name: creation!.name, mode: creation!.mode, state: SessionState.IDLE, health: Health.READY, effectiveAccess: creation!.mode === SessionMode.CAN_EDIT ? "write" : "read", stateRevision: 1n});
  creation!.status = AttemptStatus.ACCEPTED; creation!.sessionId = createdSession.sessionId;
  if (new URLSearchParams(location.search).has("legacy-manual")) {
    openSubmit = create(SubmitAttemptSummarySchema, {attemptId: "legacy-manual", clientAttemptId: "legacy-manual", status: AttemptStatus.MANUAL, substate: AttemptSubstate.NONE, dismissAllowed: true});
    submits.set(openSubmit.attemptId, openSubmit); createdSession.manualResolution = true;
  }
  if (new URLSearchParams(location.search).has("missing-initial")) {
    creation!.initialInputUnavailable = true; createdSession.initialInputUnavailable = true;
  } else if (creation!.initialPrompt && draftRevision === 0n) {draftContent = creation!.initialPrompt; draftRevision = 1n;}
}
const messages = Array.from({length: 150}, (_, index) => ({cursor: String(index + 1), turnId: `turn-${index}`, kind: index % 2 ? ConversationKind.ASSISTANT : ConversationKind.USER, text: index === 149 ? '# 검증된 답변\n\n<script>window.readPwned=1</script>\n\n[unsafe](javascript:alert(1))\n\n```js\nconst answer = 42;\n```' : `메시지 ${index + 1}\n한글 대화입니다.\n스크롤 위치를 보존합니다.`, occurredAt: {seconds: BigInt(index + 1)}}));
let activities: {cursor: string; turnId: string; kind: string; safeCommand: string[]; exitStatus?: number; changedPaths?: string[]; inputTokens?: bigint; outputTokens?: bigint; turnStatus?: string; occurredAt: {seconds: bigint}}[] = [];
let activitySource = "unknown";
window.addEventListener("fixture-t7-source", event => {activitySource = (event as CustomEvent<string>).detail; nextKind = DeltaKind.ACTIVITY; sequence++; emit?.();});
let sequence = 0n;
let nextKind: DeltaKind = DeltaKind.CONVERSATION;
let emit: (() => void) | undefined;
const streamDiagnostics = {starts: 0, delivered: 0, aborted: 0, sessionReads: 0};
Object.assign(window, {fixtureActivity: {peek: () => ({...streamDiagnostics, sequence: String(sequence), count: activities.length, kind: nextKind, hasWaiter: Boolean(emit)})}});
window.addEventListener("fixture-add-message", () => {
  messages.push({...messages[messages.length - 1]!, cursor: String(messages.length + 1), turnId: `turn-${messages.length}`, text: `새 이벤트 답변 ${messages.length + 1}`});
  nextKind = DeltaKind.CONVERSATION; sequence++; emit?.();
});
window.addEventListener("fixture-seed-activities", () => {
  activities = Array.from({length: 100}, (_, index) => ({
    cursor: String(index + 1),
    turnId: index === 0 ? "turn-0" : "turn-149",
    kind: "CommandCompleted",
    safeCommand: ["echo", `step-${index + 1}`],
    exitStatus: 0,
    occurredAt: {seconds: BigInt(index + 1)},
  }));
  nextKind = DeltaKind.ACTIVITY; sequence++; emit?.();
});
window.addEventListener("fixture-slide-activity", () => {
  const nextCursor = activities.length ? Number(activities[activities.length - 1]!.cursor) + 1 : 101;
  activities = [...activities.slice(1), {
    cursor: String(nextCursor),
    turnId: "turn-149",
    kind: "CommandCompleted",
    safeCommand: ["echo", `step-${nextCursor}`],
    exitStatus: 0,
    occurredAt: {seconds: BigInt(nextCursor)},
  }];
  nextKind = DeltaKind.ACTIVITY; sequence++; emit?.();
});
window.addEventListener("fixture-clear-activities", () => {
  activities = [];
  nextKind = DeltaKind.ACTIVITY; sequence++; emit?.();
});
window.addEventListener("fixture-recovery-needed", () => {
  if (openSubmit) {openSubmit.substate = AttemptSubstate.RECOVERY_NEEDED; openSubmit.refusalAction = "REQUIRED_CLIENT_ACTION_RESTORE_STATE"; openSubmit.replayAllowed = false;}
});
window.addEventListener("fixture-refuse-submit", () => {
  if (openSubmit) {openSubmit.status = AttemptStatus.REJECTED; openSubmit.substate = AttemptSubstate.NONE; openSubmit.locked = false; openSubmit.replayAllowed = false; openSubmit.dismissAllowed = true; openSubmit.refusalCode = "WRITER_BUSY"; openSubmit.holderRunId = "busy-run"; openSubmit.holderProfile = "public-profile";}
});
window.addEventListener("fixture-draft-conflict", () => {draftContent = "다른 화면의 초안"; draftRevision++;});
window.addEventListener("fixture-t7-activities", () => {
  activities = [
    {cursor: "201", turnId: "turn-149", kind: "CommandStarted", safeCommand: ["echo", "[redacted]"], occurredAt: {seconds: 201n}},
    {cursor: "202", turnId: "turn-149", kind: "CommandCompleted", safeCommand: ["echo", "[redacted]"], exitStatus: 0, occurredAt: {seconds: 202n}},
    {cursor: "203", turnId: "turn-149", kind: "WorkspaceChanges", safeCommand: [], changedPaths: ["code.ts", "docs/README.md"], occurredAt: {seconds: 203n}},
    {cursor: "204", turnId: "turn-149", kind: "UsageReported", safeCommand: [], inputTokens: 123n, outputTokens: 45n, occurredAt: {seconds: 204n}},
  ];
  nextKind = DeltaKind.ACTIVITY; sequence++; emit?.();
});
window.addEventListener("fixture-t7-terminal", () => {
  activities.push({cursor: "205", turnId: "turn-149", kind: "TurnStateChanged", safeCommand: [], turnStatus: "TURN_STATUS_COMPLETED", occurredAt: {seconds: 205n}});
  nextKind = DeltaKind.ACTIVITY; sequence++; emit?.();
});

const settingsFixture = createSettingsFixture({desktop: new URLSearchParams(location.search).has("t10-desktop")});
Object.assign(window, {fixtureSettings: settingsFixture.state});
if (new URLSearchParams(location.search).has("t10")) {
  session.mode = SessionMode.CAN_EDIT; session.effectiveAccess = "write";
  session.freshness = "polling"; session.state = SessionState.IDLE; session.pendingApprovals = 0;
}
window.addEventListener("fixture-writer-foreign", () => {if (new URLSearchParams(location.search).has("t10")) {session.effectiveAccess = "write_policy_verified"; nextKind = DeltaKind.STATE; sequence++; emit?.();}});
window.addEventListener("fixture-t10-fresh", () => {session.freshness = "polling"; session.effectiveAccess = "write"; nextKind = DeltaKind.STATE; sequence++; emit?.();});
window.addEventListener("fixture-t10-stale", () => {session.freshness = "stale"; nextKind = DeltaKind.STATE; sequence++; emit?.();});
window.addEventListener("fixture-t10-unverified", () => {session.freshness = "polling"; session.effectiveAccess = "writer_verified"; nextKind = DeltaKind.STATE; sequence++; emit?.();});
const pushFixture = createPushFixture();
Object.assign(window, {fixturePush: pushFixture.state});
const clients: ReadClients = {
  diagnostics: {async getSummary() {return create(GetSummaryResponseSchema, {gulVersion: "unknown", toolchainVersion: "go1.27.1", databaseVersion: 20, tailscaleVersion: "unknown", providerVersion: "0.1.4", providerProtocol: 2, providerHealth: "ready", providerReady: true, persistenceReady: true, providerChannelReady: true, compatibility: DiagnosticHealth.READY, reachability: DiagnosticHealth.READY, checkpointState: DiagnosticHealth.STORED, controllerBindingHealth: DiagnosticHealth.STORED, certificateHealth: DiagnosticHealth.READY, serveHealth: DiagnosticHealth.NOT_PRESENT});}},
  push: pushFixture.push,
  settings: settingsFixture.settings,
  workspaces: settingsFixture.workspaces,
  files: readFilesFixture,
  operator: operatorFixture,
  sessions: {
    async listSessions() {
      const openCreations = [creation, otherCreation].filter((item): item is CreationAttemptSummary =>
        item !== undefined && item.status !== AttemptStatus.ACCEPTED && item.status !== AttemptStatus.RETIRED,
      );
      const workspaces = workspaceInventoryUnavailable ? [] : [{workspaceId: "workspace", displayName: "검증 작업 폴더"}];
      return create(ListSessionsResponseSchema, {sessions: createdSession ? [createdSession] : new URLSearchParams(location.search).has("empty") ? [] : [session], workspaces, openCreations, lastUsedWorkspaceUnavailable: workspaceInventoryUnavailable});
    },
    async getCreationOptions(request) {
      const {profile, model, effort} = settingsFixture.state.defaults;
      const options = request.workspaceId === "workspace" && settingsFixture.state.provisioning && settingsFixture.state.captureMatches ? [{profile, model, effort}] : [];
      return create(GetCreationOptionsResponseSchema, {options});
    },
    async getSession(request) {
      streamDiagnostics.sessionReads++;
      if (request.sessionId === "session-created" && createdSession) return create(GetSessionResponseSchema, {session: createdSession, sendEligible: !openSubmit?.locked && !createdSession.manualResolution, ...(openSubmit ? {openSubmit} : {}), submitAttempts: [...submits.values()]});
      return create(GetSessionResponseSchema, {session, sendEligible: new URLSearchParams(location.search).has("t8-sendable"), activity: activities, activitySource, cards: [{interactionId: "approval", kind: "command", protectedInput: false}]});
    },
    async createSession(request) {
      if (!request.clientAttemptId || request.workspaceId !== "workspace" || (request.mode !== SessionMode.CAN_EDIT && request.mode !== SessionMode.READ_ONLY)) throw new Error("invalid creation");
      writes.createKeys.push(request.clientAttemptId);
      if (creationLossBeforeStore) {
        creationLossBeforeStore = false;
        throw new Error("creation transport lost before storage");
      }
      if (!creation || creation.clientAttemptId !== request.clientAttemptId) {
        writes.createCalls++;
        creation = create(CreationAttemptSummarySchema, {clientAttemptId: request.clientAttemptId, attemptId: "creation-one", workspaceId: request.workspaceId, name: request.name ?? "새 세션", mode: request.mode, initialPrompt: request.initialPrompt ?? "", status: AttemptStatus.UNKNOWN, substate: AttemptSubstate.NONE, retryAllowed: !creationClosable, reconcileAllowed: creationClosable});
        if (!creationUnknown) bindCreation();
      }
      return create(CreateSessionResponseSchema, {creation, ...(createdSession ? {session: createdSession} : {}), draft: {content: draftContent, revision: draftRevision}});
    },
    async recoverCreation(request) {
      if (otherCreation && request.clientAttemptId === otherCreation.clientAttemptId && request.action === CreationRecoveryAction.CHECK_STATUS) {
        return create(RecoverCreationResponseSchema, {creation: otherCreation});
      }
      if (otherCreation && request.clientAttemptId === otherCreation.clientAttemptId && request.action === CreationRecoveryAction.DISCARD_REFUSED) {
        const retired = {...otherCreation, status: AttemptStatus.RETIRED};
        otherCreation = undefined;
        return create(RecoverCreationResponseSchema, {creation: retired});
      }
      if (!creation || request.clientAttemptId !== creation.clientAttemptId) throw new Error("unknown creation");
      if (creationClosable) {
        if (request.action === CreationRecoveryAction.RECONCILE_START) {
          creation = {...creation, status: AttemptStatus.REJECTED, discardAllowed: true, reconcileAllowed: false, closedWithoutAcceptance: true};
        } else if (request.action === CreationRecoveryAction.DISCARD_REFUSED && creation.closedWithoutAcceptance) {
          creation = {...creation, status: AttemptStatus.RETIRED};
          creationUnknown = false;
        } else if (request.action !== CreationRecoveryAction.CHECK_STATUS) {
          throw new Error("original key cannot be replayed");
        }
        return create(RecoverCreationResponseSchema, {creation});
      }
      if (request.action === CreationRecoveryAction.DISCARD_REFUSED) throw new Error("not refused");
      creationUnknown = false; bindCreation();
      return create(RecoverCreationResponseSchema, {creation, session: createdSession!, draft: {content: draftContent, revision: draftRevision}});
    },
    async submit(request) {
      const clientId = request.clientAttemptId ?? "";
      let attempt = submits.get(clientId);
      if (!attempt) {
        if (request.consumedDraftRevision !== draftRevision || !draftContent.trim() || openSubmit?.locked) throw new Error("conflicting submit");
        writes.submitCalls++; writes.submitFields = Object.keys(request);
        attempt = create(SubmitAttemptSummarySchema, {attemptId: "submit-" + writes.submitCalls, clientAttemptId: clientId, sessionId: request.sessionId ?? "", consumedDraftRevision: draftRevision, status: AttemptStatus.UNKNOWN, substate: AttemptSubstate.NONE, locked: true, replayAllowed: true});
        submits.set(clientId, attempt); openSubmit = attempt;
        if (transportLoss) {
          transportLoss = false; nextKind = DeltaKind.ATTEMPT; sequence++; emit?.();
          throw new Error("response lost after durable admission");
        }
      }
      return create(SubmitResponseSchema, {attempt, draft: {content: draftContent, revision: draftRevision}, session: createdSession!});
    },
    async resolveUnknownSubmit(request) {
      const attempt = [...submits.values()].find(a => a.attemptId === request.attemptId);
      if (!attempt) throw new Error("unknown submit");
      if (attempt.status === AttemptStatus.MANUAL && request.action === SubmitRecoveryAction.DISMISS_REFUSED) {
        attempt.status = AttemptStatus.RETIRED; attempt.dismissAllowed = false;
        openSubmit = undefined; createdSession!.manualResolution = false;
      } else if (acceptOriginal) acceptSubmit(attempt);
      return create(ResolveUnknownSubmitResponseSchema, {attempt, draft: {content: draftContent, revision: draftRevision}, session: createdSession!});
    },
    async getDraft() {if (attachmentCalls.failRead) throw new Error("injected draft read loss"); return create(GetDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments});},
    async saveDraft(request) {
      if ((request.expectedRevision ?? 0n) !== draftRevision) return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments, conflict: true});
      draftContent = request.content ?? ""; draftRevision += 1n;
      return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments, conflict: false});
    },
    async updateSession(request) {
      if (request.favorite !== undefined) session.favorite = request.favorite;
      if (request.archived !== undefined) session.archived = request.archived;
      if (request.name !== undefined) session.name = request.name;
      return create(UpdateSessionResponseSchema, {session});
    },
    async listRoles() {
      return create(ListRolesResponseSchema, {
        roles: [create(RoleOptionSchema, {name: "reviewer", source: "workspace", driver: "codex-app", access: "read_only", approvalPolicy: "interactive"})],
      });
    },
    async getRole(request) {
      return create(RoleDetailResponseSchema, {
        meta: create(RoleOptionSchema, {name: request.name || "reviewer", source: "workspace", driver: "codex-app", access: "read_only", approvalPolicy: "interactive"}),
        instructions: "# Reviewer\n코드를 검토합니다.",
      });
    },
    async saveWorkspaceRole(request) {
      return create(RoleDetailResponseSchema, {
        meta: create(RoleOptionSchema, {name: request.name || "custom", source: "workspace", driver: request.driver || "", model: request.model || "", effort: request.effort || "", access: request.access || "read_only", approvalPolicy: request.approvalPolicy || "interactive"}),
        instructions: request.instructions || "",
      });
    },
  },
  attachments: {
    async stageAttachment(request) {
      attachmentCalls.stage++;
      if (attachmentCalls.failMutation) throw new Error("injected stage response loss");
      if (request.expectedRevision !== draftRevision) return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments, conflict: true});
      const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256", new Uint8Array(request.jpeg!)));
      const sha256 = Array.from(bytes, byte => byte.toString(16).padStart(2,"0")).join("");
      draftAttachments = [...draftAttachments, create(DraftAttachmentSchema, {attachmentId: crypto.randomUUID(), mediaType: "image/jpeg", byteLength: BigInt(request.jpeg!.length), sha256})];
      draftRevision++;
      return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments});
    },
    async discardAttachment(request) {
      attachmentCalls.discard++;
      if (attachmentCalls.failMutation) throw new Error("injected discard response loss");
      if (request.expectedRevision !== draftRevision) return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments, conflict: true});
      draftAttachments = draftAttachments.filter(attachment => attachment.attachmentId !== request.attachmentId); draftRevision++;
      return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, attachments: draftAttachments});
    },
  },
  conversation: {
    ...resultFixture,
    async listConversation(request) {
      if (request.before) await new Promise(resolve => setTimeout(resolve, 250));
      const limit = request.limit ?? 50;
      const filtered = request.filterKind
        ? messages.filter(item => item.kind === request.filterKind)
        : messages;
      if (request.around) {
        const target = BigInt(request.around);
        const wantNewer = Math.floor((limit - 1) / 2);
        const newer = filtered.filter(item => BigInt(item.cursor) > target).slice(0, wantNewer);
        const olderCount = Math.max(1, limit - newer.length);
        const atOrOlder = filtered.filter(item => BigInt(item.cursor) <= target).reverse();
        const older = atOrOlder.slice(0, olderCount);
        const items = [...newer.reverse(), ...older];
        return create(ListConversationResponseSchema, {
          items,
          before: atOrOlder.length > older.length ? items[items.length - 1]!.cursor : "",
          after: items[0]?.cursor ?? "",
        });
      }
      const before = request.before ? BigInt(request.before) : BigInt(messages.length + 1);
      const after = request.after ? BigInt(request.after) : 0n;
      const all = filtered.filter(item => BigInt(item.cursor) < before && BigInt(item.cursor) > after).reverse();
      const items = all.slice(0, limit);
      return create(ListConversationResponseSchema, {items, before: all.length > items.length ? items[items.length - 1]!.cursor : "", after: items[0]?.cursor ?? ""});
    },
    async readOriginal() {return create(ReadOriginalResponseSchema);},
  },
  events: {
    async focus() {return create(FocusResponseSchema);},
    async *watch(request, options) {
      streamDiagnostics.starts++;
      let delivered = request.afterSeq ?? 0n;
      options?.signal?.addEventListener("abort", () => {streamDiagnostics.aborted++;}, {once: true});
      yield create(WatchResponseSchema, sequence > delivered ? {kind: DeltaKind.RESYNC, sequence, sessionId: createdSession?.sessionId ?? "session-one"} : {kind: DeltaKind.HEARTBEAT});
      delivered = sequence;
      while (!options?.signal?.aborted) {
        await new Promise<void>(resolve => {
          const done = () => {clearTimeout(timer); options?.signal?.removeEventListener("abort", done); if (emit === done) emit = undefined; resolve();};
          const timer = setTimeout(done, 5000);
          emit = done;
          options?.signal?.addEventListener("abort", done, {once: true});
        });
        if (options?.signal?.aborted) break;
        streamDiagnostics.delivered++;
        yield create(WatchResponseSchema, sequence === delivered ? {kind: DeltaKind.HEARTBEAT} : {kind: nextKind, sequence, entityVersion: sequence, sessionId: createdSession?.sessionId ?? "session-one"});
        delivered = sequence;
      }
    },
  },
};
createRoot(document.getElementById("root")!).render(<ReadApp clients={clients} />);
