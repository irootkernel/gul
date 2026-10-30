import {create} from "@bufbuild/protobuf";
import {createRoot} from "react-dom/client";
import {ConversationKind, FocusResponseSchema, GetDraftResponseSchema, GetSessionResponseSchema, Health, ListConversationResponseSchema, ListSessionsResponseSchema, ReadOriginalResponseSchema, SaveDraftResponseSchema, SessionMode, SessionState, SessionSummarySchema, UpdateSessionResponseSchema, WatchResponseSchema, DeltaKind} from "../../api/generated/ts/gul/v2/gul_pb";
import "../src/styles.css";
import {ReadApp} from "../src/read-app";
import type {ReadClients} from "../src/read-clients";

const session = create(SessionSummarySchema, {sessionId: "session-one", workspaceId: "workspace", name: "한글 읽기 세션", mode: SessionMode.UNKNOWN, state: SessionState.NEEDS_ATTENTION, health: Health.READY, preview: "대화와 이전 메시지를 확인해 주세요", pendingApprovals: 1});
let draftContent = "";
let draftRevision = 0n;
const messages = Array.from({length: 150}, (_, index) => ({cursor: String(index + 1), turnId: `turn-${index}`, kind: index % 2 ? ConversationKind.ASSISTANT : ConversationKind.USER, text: index === 149 ? '# 검증된 답변\n\n<script>window.readPwned=1</script>\n\n[unsafe](javascript:alert(1))\n\n```js\nconst answer = 42;\n```' : `메시지 ${index + 1}\n한글 대화입니다.\n스크롤 위치를 보존합니다.`, occurredAt: {seconds: BigInt(index + 1)}}));
let activities: {cursor: string; turnId: string; kind: string; safeCommand: string[]; exitStatus?: number; occurredAt: {seconds: bigint}}[] = [];
let sequence = 0n;
let nextKind: DeltaKind = DeltaKind.CONVERSATION;
let emit: (() => void) | undefined;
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
const clients: ReadClients = {
  sessions: {
    async listSessions() {return create(ListSessionsResponseSchema, {sessions: [session]});},
    async getSession() {return create(GetSessionResponseSchema, {session, activity: activities, cards: [{interactionId: "approval", kind: "command", protectedInput: false}]});},
    async getDraft() {return create(GetDraftResponseSchema, {content: draftContent, revision: draftRevision});},
    async saveDraft(request) {
      if ((request.expectedRevision ?? 0n) !== draftRevision) return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, conflict: true});
      draftContent = request.content ?? ""; draftRevision += 1n;
      return create(SaveDraftResponseSchema, {content: draftContent, revision: draftRevision, conflict: false});
    },
    async updateSession(request) {
      if (request.favorite !== undefined) session.favorite = request.favorite;
      if (request.archived !== undefined) session.archived = request.archived;
      if (request.name !== undefined) session.name = request.name;
      return create(UpdateSessionResponseSchema, {session});
    },
  },
  conversation: {
    async listConversation(request) {if (request.before) await new Promise(resolve => setTimeout(resolve, 250)); const before = request.before ? BigInt(request.before) : BigInt(messages.length + 1); const after = request.after ? BigInt(request.after) : 0n; const all = messages.filter(item => BigInt(item.cursor) < before && BigInt(item.cursor) > after).reverse(); const items = all.slice(0, request.limit ?? 50); return create(ListConversationResponseSchema, {items, before: all.length > items.length ? items[items.length - 1]!.cursor : "", after: items[0]?.cursor ?? ""});},
    async readOriginal() {return create(ReadOriginalResponseSchema);},
  },
  events: {
    async focus() {return create(FocusResponseSchema);},
    async *watch(_request, options) {
      yield create(WatchResponseSchema, {kind: DeltaKind.HEARTBEAT});
      while (!options?.signal?.aborted) {
        await new Promise<void>(resolve => {emit = resolve; options?.signal?.addEventListener("abort", () => resolve(), {once: true});});
        if (options?.signal?.aborted) break;
        yield create(WatchResponseSchema, {kind: nextKind, sequence, entityVersion: sequence, sessionId: "session-one"});
      }
    },
  },
};
createRoot(document.getElementById("root")!).render(<ReadApp clients={clients} />);
