import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {renderToStaticMarkup} from "react-dom/server";
import {ConversationKind, DeltaKind, Health, ListConversationResponseSchema, SessionMode, SessionState, SessionSummarySchema, WatchResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {ReadMarkdown} from "./read-markdown";
import {readRoute} from "./read-router";
import {reduceDelta, type StreamState} from "./read-stream";
import {validateConversation, validateSummary} from "./read-clients";
import {modeCopy} from "./i18n/ko";

test("unknown creation choice stays readable without accepting invalid modes", () => {
  const session = create(SessionSummarySchema, {sessionId: "legacy", workspaceId: "workspace", name: "기존 세션", mode: SessionMode.UNKNOWN, state: SessionState.IDLE, health: Health.READY});
  expect(validateSummary(session)).toBe(session);
  expect(modeCopy[session.mode]).toBe("모드 확인 필요");
  for (const mode of [SessionMode.READ_ONLY, SessionMode.CAN_EDIT, SessionMode.ASK_ON_FIRST_SEND]) expect(validateSummary({...session, mode}).mode).toBe(mode);
  for (const mode of [SessionMode.UNSPECIFIED, 99 as SessionMode]) expect(() => validateSummary({...session, mode})).toThrow();
});

test("Markdown keeps raw HTML, images and unsafe links inert", () => {
  const html = renderToStaticMarkup(<ReadMarkdown text={'# 한글\n\n<script>window.secret=1</script>\n\n![private](https://invalid/image)\n\n[unsafe](javascript:alert(1))\n\n```js\nconst value = "safe";\n```'} />);
  expect(html).toContain("한글"); expect(html).toContain("&lt;script&gt;"); expect(html).toContain("hljs-keyword");
  expect(html).not.toMatch(/<(script|img|iframe|object|embed)\b/); expect(html).not.toContain('href="javascript:');
});
test("typed read routes retain detached cursor and reject malformed identities", () => {
  expect(readRoute({pathname: "/s/한글", search: "?entry=42"})).toEqual({kind: "session", id: "한글", entry: "42"});
  expect(readRoute({pathname: "/sessions", search: ""})).toEqual({kind: "sessions"});
  expect(readRoute({pathname: "/s/%00", search: ""})).toEqual({kind: "inbox"});
  expect(readRoute({pathname: "/s/%ZZ", search: ""})).toEqual({kind: "inbox"});
});
test("pure delta reducer rejects old versions, gaps resync without removing data", () => {
  let state: StreamState = {sequence: 0n, versions: new Map()};
  const event = create(WatchResponseSchema, {sequence: 1n, entityVersion: 3n, sessionId: "one", kind: DeltaKind.CONVERSATION});
  const first = reduceDelta(state, event); state = first.state; expect(first.sessions).toEqual(["one"]);
  expect(reduceDelta(state, event).state).toBe(state);
  const older = reduceDelta(state, {...event, sequence: 2n, entityVersion: 2n}); expect(older.sessions).toEqual([]); expect(older.state.sequence).toBe(2n);
  const gap = reduceDelta(state, {...event, sequence: 4n}); expect(gap.resync).toBe(true); expect(gap.state.sequence).toBe(4n);
  expect(reduceDelta(gap.state, {...event, kind: DeltaKind.HEARTBEAT}).state).toBe(gap.state);
  expect(() => reduceDelta(state, {...event, kind: 99 as DeltaKind})).toThrow();
});
test("conversation validation enforces newest-first bounded pages and integrity metadata", () => {
  const item = {cursor: "10", kind: ConversationKind.ASSISTANT, text: "답변", occurredAt: {seconds: 1n}};
  const page = create(ListConversationResponseSchema, {items: [item, {...item, cursor: "9"}]});
  expect(validateConversation(page)).toBe(page);
  expect(() => validateConversation({...page, items: [...page.items].reverse()})).toThrow();
  expect(() => validateConversation(create(ListConversationResponseSchema, {items: [{...item, text: "x".repeat(256 * 1024 + 1)}]}))).toThrow();
  expect(() => validateConversation(create(ListConversationResponseSchema, {items: [{...item, hasOriginal: true, originalLength: 1n, originalSha256: "bad"}]}))).toThrow();
});
