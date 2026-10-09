import {create} from "@bufbuild/protobuf";
import {createRoot} from "react-dom/client";
import {ConversationKind, FocusResponseSchema, GetSessionResponseSchema, Health, ListConversationResponseSchema, ListSessionsResponseSchema, ReadOriginalResponseSchema, SessionMode, SessionState, SessionSummarySchema, WatchResponseSchema, DeltaKind} from "../../api/generated/ts/gul/v2/gul_pb";
import "../src/styles.css";
import {ReadApp} from "../src/read-app";
import type {ReadClients} from "../src/read-clients";

const session = create(SessionSummarySchema, {sessionId: "session-one", workspaceId: "workspace", name: "한글 읽기 세션", mode: SessionMode.READ_ONLY, state: SessionState.NEEDS_ATTENTION, health: Health.READY, preview: "대화와 이전 메시지를 확인해 주세요", pendingApprovals: 1});
const messages = Array.from({length: 150}, (_, index) => ({cursor: String(index + 1), turnId: `turn-${index}`, kind: index % 2 ? ConversationKind.ASSISTANT : ConversationKind.USER, text: index === 149 ? '# 검증된 답변\n\n<script>window.readPwned=1</script>\n\n[unsafe](javascript:alert(1))\n\n```js\nconst answer = 42;\n```' : `메시지 ${index + 1}\n한글 대화입니다.\n스크롤 위치를 보존합니다.`, occurredAt: {seconds: BigInt(index + 1)}}));
let sequence = 0n;
let emit: (() => void) | undefined;
window.addEventListener("fixture-add-message", () => {
  messages.push({...messages[messages.length - 1]!, cursor: String(messages.length + 1), text: `새 이벤트 답변 ${messages.length + 1}`});
  sequence++; emit?.();
});
const clients: ReadClients = {
  sessions: {
    async listSessions() {return create(ListSessionsResponseSchema, {sessions: [session]});},
    async getSession() {return create(GetSessionResponseSchema, {session, cards: [{interactionId: "approval", kind: "command", protectedInput: false}]});},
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
        yield create(WatchResponseSchema, {kind: DeltaKind.CONVERSATION, sequence, entityVersion: sequence, sessionId: "session-one"});
      }
    },
  },
};
createRoot(document.getElementById("root")!).render(<ReadApp clients={clients} />);
