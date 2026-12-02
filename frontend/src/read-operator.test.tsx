import {expect, test} from "bun:test";
import {Code, ConnectError} from "@connectrpc/connect";
import {ActionClass, DomainErrorSchema, ErrorCode} from "../../api/generated/ts/gul/v2/gul_pb";
import {create, toBinary} from "@bufbuild/protobuf";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {fileURLToPath} from "node:url";
import {AttemptStatus, InteractionAttemptSchema, InteractionDecision, InteractionKind, InteractionState, OperatorCardSchema, OperatorAction, RunActionStatus, RunActionResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {OperatorCardView, validateOperatorCard, isInteractionInputRejected, RunActionRejection, runActionRequiresRepair, safeWriterOwnerDisplay} from "./read-operator";
import type {ReadClients} from "./read-clients";

test("lifecycle rejection distinguishes repair from a stale snapshot", () => {
  const permanent = create(RunActionResponseSchema, {status: RunActionStatus.REJECTED, action: OperatorAction.EXTERNAL_REPAIR, rejection: {code: ErrorCode.PROVIDER_BLOCKED, action: ActionClass.OPERATOR_REPAIR}});
  const stale = create(RunActionResponseSchema, {status: RunActionStatus.REJECTED, action: OperatorAction.REFRESH, rejection: {code: ErrorCode.RUN_STATE_CONFLICT, action: ActionClass.REFRESH_SNAPSHOT}});
  expect(runActionRequiresRepair(permanent)).toBe(true);
  expect(runActionRequiresRepair(stale)).toBe(false);
  expect(renderToStaticMarkup(<RunActionRejection response={permanent} />)).toBe('<p role="status">요청이 거절됐습니다.</p>');
  for (const code of [ErrorCode.RUN_STATE_CONFLICT, ErrorCode.INVALID_REQUEST, ErrorCode.WRITER_CONFLICT]) {
    permanent.rejection!.code = code;
    expect(renderToStaticMarkup(<RunActionRejection response={permanent} />)).toBe('<p role="status">요청이 거절됐습니다.</p>');
  }
  expect(renderToStaticMarkup(<RunActionRejection response={stale} />)).toContain("최신 상태");
  permanent.status = RunActionStatus.UNKNOWN;
  expect(runActionRequiresRepair(permanent)).toBe(false);
  expect(renderToStaticMarkup(<RunActionRejection response={permanent} />)).toBe("");
});

const states: [InteractionState, string][] = [
  [InteractionState.UNSPECIFIED, "상태를 확인해 주세요"],
  [InteractionState.PENDING, "응답 대기"], [InteractionState.APPROVED, "승인했습니다"],
  [InteractionState.DENIED, "거절했습니다"], [InteractionState.ANSWERED, "답변했습니다"],
  [InteractionState.EXPIRED, "응답 기한이 지났습니다"], [InteractionState.CANCELLED, "취소했습니다"],
  [InteractionState.PROVIDER_FAILED, "제공자가 응답을 처리하지 못했습니다"],
  [InteractionState.RESOLVED_ELSEWHERE, "다른 화면에서 처리됐습니다"],
  [InteractionState.ACKNOWLEDGED, "응답이 접수됐습니다"],
  [InteractionState.STALE, "변경된 요청입니다. 현재 상태를 확인해 주세요"],
  [InteractionState.UNSUPPORTED, "이 요청은 여기서 처리할 수 없습니다. 로컬 런타임에서 확인해 주세요"],
];
for (const [state, copy] of states) test("v2 operator card renders and fences state " + state, () => {
  const card = create(OperatorCardSchema, {
    interactionId: "a".repeat(64), kind: InteractionKind.COMMAND, state, supported: state === InteractionState.PENDING,
    interactionRevision: 1n, runRevision: 1n, threadGeneration: 1n, turnRef: "b".repeat(64),
    maximumResponseBytes: 65536, decisions: [InteractionDecision.ACCEPT_ONCE],
    detail: {case: "command", value: {title: "Command", message: "Review", reason: "", relativeWorkingDirectory: ".", command: ["git", "status"]}},
  });
  const query = new QueryClient({defaultOptions: {queries: {retry: false, staleTime: Infinity}}});
  query.setQueryData(["operator-card", "session", card.interactionId], validateOperatorCard(card));
  let calls = 0;
  const clients = {operator: {getInteraction: () => {calls++; throw Error("unexpected SSR request");}}} as unknown as ReadClients;
  const html = renderToStaticMarkup(<QueryClientProvider client={query}><OperatorCardView clients={clients} sessionId="session" interactionId={card.interactionId} attempt={undefined} allowed changed={() => {}} /></QueryClientProvider>);
  expect(html).toContain(copy);
  expect(html).toContain("git status");
  expect(/<button[^>]*disabled/.test(html)).toBe(state !== InteractionState.PENDING);
  expect(calls).toBe(0);
  query.clear();
});
test("v2 actionable card rejects unknown state, kind and decision before rendering controls", () => {
  for (const fields of [{state: 999}, {kind: 999}, {decisions: [999]}]) {
    const card = create(OperatorCardSchema, {interactionId: "a".repeat(64), kind: InteractionKind.UNSUPPORTED, state: InteractionState.UNSUPPORTED, ...fields});
    expect(() => validateOperatorCard(card)).toThrow();
  }
});

test("interaction correction requires the typed pre-dispatch validation class", () => {
  const invalid = new ConnectError("invalid", Code.InvalidArgument);
  invalid.details.push({type: DomainErrorSchema.typeName, value: toBinary(DomainErrorSchema, create(DomainErrorSchema, {code: ErrorCode.INVALID_REQUEST, action: ActionClass.FIX_REQUEST}))});
  expect(isInteractionInputRejected(invalid)).toBe(true);
  expect(isInteractionInputRejected(new ConnectError("invalid", Code.InvalidArgument))).toBe(false);
  expect(isInteractionInputRejected(new Error("HTTP 400"))).toBe(false);
  const unavailable = new ConnectError("unavailable", Code.Unavailable);
  unavailable.details = invalid.details;
  expect(isInteractionInputRejected(unavailable)).toBe(false);
  const conflict = new ConnectError("conflict", Code.FailedPrecondition);
  conflict.details.push({type: DomainErrorSchema.typeName, value: toBinary(DomainErrorSchema, create(DomainErrorSchema, {code: ErrorCode.RUN_STATE_CONFLICT, action: ActionClass.REFRESH_SNAPSHOT}))});
  expect(isInteractionInputRejected(conflict)).toBe(false);
});

test("a remote protected refusal prompts for step-up and permits an explicit retry", () => {
  // Run the card's handlers in a child so the hook stubs cannot affect the SSR tests.
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {AttemptStatus, InteractionDecision, InteractionKind, InteractionState} from "./api/generated/ts/gul/v2/gul_pb";
    import {ko} from "./frontend/src/i18n/ko";
    let cursor = 0;
    let slots = [];
    const slot = value => {
      const index = cursor++;
      if (!(index in slots)) slots[index] = value;
      return index;
    };
    const reactExports = {...react};
    mock.module("react", () => ({...reactExports,
      useState(value) {
        const index = slot(value);
        return [slots[index], next => {slots[index] = typeof next === "function" ? next(slots[index]) : next;}];
      },
      useRef(value) {return slots[slot({current: value})];},
      useEffect() {},
    }));
    const card = {supported: true, kind: InteractionKind.INPUT, state: InteractionState.PENDING,
      containsProtectedInput: true, detail: {case: "input", value: {questions: []}}, decisions: [InteractionDecision.ANSWER]};
    const queryExports = {...queries};
    mock.module("@tanstack/react-query", () => ({...queryExports,
      useQuery: () => ({data: card, refetch: async () => {}}),
      useQueryClient: () => ({}),
    }));
    const {OperatorCardView} = await import("./frontend/src/read-operator.tsx");
    const message = "protected interaction requires step-up";
    const nodes = value => Array.isArray(value) ? value.flatMap(nodes) : value?.props ? [value, ...nodes(value.props.children)] : [];
    for (const [error, protectedInput, prompt] of [
      [new ConnectError(message, Code.PermissionDenied), true, true],
      [new ConnectError(message, Code.Unavailable), true, false],
      [new ConnectError("permission denied", Code.PermissionDenied), true, false],
      [new ConnectError(message, Code.PermissionDenied), false, false],
    ]) {
      slots = [];
      card.containsProtectedInput = protectedInput;
      const calls = [];
      let verified = false;
      const passwordInput = {value: "fixture password"};
      const clients = {
        operator: {async resolveInteraction(request) {
          calls.push(request);
          if (!verified) throw error;
          return {attempt: {status: AttemptStatus.ACCEPTED, resolution: InteractionState.ANSWERED}};
        }},
        async stepUp(password) {
          assert.equal(password, "fixture password");
          assert.equal(passwordInput.value, "");
          verified = true;
        },
      };
      const render = () => {
        cursor = 0;
        return nodes(OperatorCardView({clients, sessionId: "session", interactionId: "input", allowed: true, changed() {}}));
      };
      const answer = tree => tree.find(node => node.type === "button" && node.props.children === "답변 보내기");
      answer(render()).props.onClick();
      await Promise.resolve();
      const tree = render();
      const form = tree.find(node => node.type === "form");
      assert.equal(Boolean(form), prompt);
      assert.equal(tree.some(node => node.props.children === ko.outcomeUnknown), !prompt);
      assert.equal(answer(tree).props.disabled, true);
      if (!prompt) continue;
      const inputs = nodes(form).filter(node => node.type === "input");
      assert.equal(inputs.length, 1);
      assert.equal(inputs[0].props.type, "password");
      assert.equal(inputs[0].props.value, undefined);
      inputs[0].props.ref.current = passwordInput;
      await form.props.onSubmit({preventDefault() {}});
      assert.equal(calls.length, 1);
      const retry = render();
      assert.equal(retry.some(node => node.type === "form"), false);
      assert.equal(answer(retry).props.disabled, false);
      answer(retry).props.onClick();
      await Promise.resolve();
      assert.equal(calls.length, 2);
      assert.notEqual(calls[0].clientAttemptId, calls[1].clientAttemptId);
      assert.equal(render().some(node => node.props.children === "답변했습니다"), true);
    }
  `;
  const child = Bun.spawnSync({cmd: [process.execPath, "--eval", script],
    cwd: fileURLToPath(new URL("../../", import.meta.url)), timeout: 10_000,
    stdout: "pipe", stderr: "pipe"});
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
});

for (const status of [AttemptStatus.ACCEPTED, AttemptStatus.REJECTED]) test("cached pending card respects known attempt " + status, () => {
  const card = create(OperatorCardSchema, {
    interactionId: "a".repeat(64), kind: InteractionKind.COMMAND, state: InteractionState.PENDING, supported: true,
    interactionRevision: 1n, runRevision: 1n, threadGeneration: 1n, turnRef: "b".repeat(64),
    maximumResponseBytes: 65536, decisions: [InteractionDecision.ACCEPT_ONCE],
    detail: {case: "command", value: {title: "Command", command: ["git", "status"]}},
  });
  const attempt = create(InteractionAttemptSchema, {attemptId: "known", interactionId: card.interactionId, status, resolution: status === AttemptStatus.ACCEPTED ? InteractionState.ACKNOWLEDGED : InteractionState.UNSPECIFIED});
  const query = new QueryClient({defaultOptions: {queries: {retry: false, staleTime: Infinity}}});
  query.setQueryData(["operator-card", "session", card.interactionId], card);
  const clients = {operator: {getInteraction: () => {throw Error("unexpected SSR request");}}} as unknown as ReadClients;
  const html = renderToStaticMarkup(<QueryClientProvider client={query}><OperatorCardView clients={clients} sessionId="session" interactionId={card.interactionId} attempt={attempt} allowed changed={() => {}} /></QueryClientProvider>);
  expect(html).toContain(status === AttemptStatus.ACCEPTED ? "응답이 접수됐습니다" : "응답 대기");
  expect(/<button[^>]*disabled/.test(html)).toBe(status === AttemptStatus.ACCEPTED);
  expect(/<fieldset[^>]*disabled/.test(html)).toBe(status === AttemptStatus.ACCEPTED);
  query.clear();
});

test("M6: writerOwnerRef links local sessions, truncates opaque refs, and rejects private paths", () => {
  expect(safeWriterOwnerDisplay("session-other", "session-self", [{sessionId: "session-other", name: "다른 세션"}])).toEqual({sessionId: "session-other", label: "다른 세션"});
  expect(safeWriterOwnerDisplay("session:sess-2", "sess-1")).toEqual({sessionId: "sess-2", label: "sess-2"});
  expect(safeWriterOwnerDisplay("b".repeat(64), "sess-1")).toEqual({label: "bbbbbbbbbbbb…"});
  expect(safeWriterOwnerDisplay("/private/path/run", "sess-1")).toBeUndefined();
});

test("Dolgorae v2 UUIDv7 interactionId, opaque turnRef, and 256 KiB response cap are accepted while path chars are rejected", () => {
  const v2Card = create(OperatorCardSchema, {
    interactionId: "0196e7a1-9b34-7c21-a8d0-112233445566",
    kind: InteractionKind.COMMAND,
    state: InteractionState.PENDING,
    supported: true,
    interactionRevision: 1n,
    runRevision: 2n,
    threadGeneration: 1n,
    turnRef: "turn_0196e7a1:abc",
    maximumResponseBytes: 262144,
    decisions: [InteractionDecision.ACCEPT_ONCE, InteractionDecision.DECLINE],
    detail: {case: "command", value: {title: "Run shell", command: ["echo", "hi"], relativeWorkingDirectory: "."}},
  });
  expect(validateOperatorCard(v2Card)).toBe(v2Card);
  expect(() => validateOperatorCard({...v2Card, interactionId: "../escape"})).toThrow();
  expect(() => validateOperatorCard({...v2Card, turnRef: "turn/slash"})).toThrow();
  expect(() => validateOperatorCard({...v2Card, maximumResponseBytes: 262145})).toThrow();
});
