import {expect, test} from "bun:test";
import {Code, ConnectError} from "@connectrpc/connect";
import {ActionClass, DomainErrorSchema, ErrorCode} from "../../api/generated/ts/gul/v2/gul_pb";
import {create, toBinary} from "@bufbuild/protobuf";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {runInProcessScenario} from "./test-support/dom-harness";
import {AttemptStatus, InteractionAttemptSchema, InteractionDecision, InteractionKind, InteractionState, OperatorCardSchema, OperatorAction, RunActionStatus, RunActionResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {OperatorCardView, OperatorPanel, validateOperatorCard, isInteractionInputRejected, RunActionRejection, runActionRequiresRepair, safeWriterOwnerDisplay} from "./read-operator";
import {SessionManagement} from "./session-management";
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
  return runInProcessScenario(script);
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

test("OperatorCardView polls GetInteraction at 5s interval, preserves answer draft on revision conflict, and separates pre-dispatch errors from unknown outcomes", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {create, toBinary} from "@bufbuild/protobuf";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {ActionClass, AttemptStatus, DomainErrorSchema, ErrorCode, InteractionDecision, InteractionKind, InteractionState, OperatorCardSchema} from "./api/generated/ts/gul/v2/gul_pb";
    import {ko} from "./frontend/src/i18n/ko";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    const id = "a".repeat(64);
    let currentCard = create(OperatorCardSchema, {
      interactionId: id,
      kind: InteractionKind.INPUT,
      state: InteractionState.PENDING,
      supported: true,
      interactionRevision: 1n,
      runRevision: 1n,
      threadGeneration: 1n,
      turnRef: "b".repeat(64),
      maximumResponseBytes: 65536,
      decisions: [InteractionDecision.ANSWER],
      detail: {case: "input", value: {questions: [{questionId: "q1", header: "Question", question: "Answer me", allowsOther: true, choices: []}]}},
    });
    const capturedQueries = [];
    mock.module("@tanstack/react-query", () => ({...queries,
      useQueryClient: () => ({setQueryData() {}}),
      useQuery: (opts) => {
        capturedQueries.push(opts);
        return {
          data: currentCard,
          isError: false,
          refetch: async () => ({data: currentCard}),
        };
      },
    }));
    const {OperatorCardView} = await import("./frontend/src/read-operator");
    let resolveMode = "validation";
    const resolveCalls = [];
    const clients = {
      operator: {
        async getInteraction() { return {card: currentCard}; },
        async resolveInteraction(req) {
          resolveCalls.push(req);
          if (resolveMode === "validation") {
            const err = new ConnectError("invalid", Code.InvalidArgument);
            err.details.push({type: DomainErrorSchema.typeName, value: toBinary(DomainErrorSchema, create(DomainErrorSchema, {code: ErrorCode.INVALID_REQUEST, action: ActionClass.FIX_REQUEST}))});
            throw err;
          }
          if (resolveMode === "transport") {
            throw new Error("connection reset");
          }
          return {attempt: {attemptId: "att-1", interactionId: id, status: AttemptStatus.ACCEPTED, resolution: InteractionState.ANSWERED}};
        },
      },
    };
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(OperatorCardView, {clients, sessionId: "s1", interactionId: id, attempt: undefined, allowed: true, changed() {}}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };

    // Deterministic 5s refetchInterval contract + draft survives revision conflict poll with 0ms sleep.
    let tree = draw();
    const cardQuery = capturedQueries.find(q => q.queryKey[0] === "operator-card");
    assert.ok(cardQuery, "missing operator-card query");
    assert.equal(cardQuery.refetchInterval, 5000);
    const inputEl = tree.find(n => n.type === "input" && n.props.type === "text");
    inputEl.props.onChange({target: {value: "ordinary answer draft"}});
    // Simulate a 5s poll firing that delivers a bumped interactionRevision.
    currentCard = create(OperatorCardSchema, {...currentCard, interactionRevision: 2n});
    const polled = await cardQuery.queryFn({signal: new AbortController().signal});
    assert.equal(polled.interactionRevision, 2n);
    tree = draw();
    assert.equal(tree.find(n => n.type === "input" && n.props.type === "text").props.value, "ordinary answer draft");

    // Pre-dispatch validation error keeps submit enabled and does not mark uncertain.
    const submitBtn = () => tree.find(n => n.type === "button" && textOf(n).trim() === "답변 보내기");
    submitBtn().props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(submitBtn().props.disabled, false);
    assert.equal(tree.some(n => textOf(n).includes(ko.writeUnknown)), false);
    assert.ok(tree.some(n => textOf(n).includes(ko.writeInvalid)));

    // Untyped transport failure marks outcome unknown and locks submit.
    resolveMode = "transport";
    submitBtn().props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(submitBtn().props.disabled, true);
    assert.ok(tree.some(n => textOf(n).includes(ko.outcomeUnknown)));
    assert.equal(resolveCalls.length, 2);
  `;
  return runInProcessScenario(script);
});

test("OperatorPanel manages stop turn isolation, close consent reset, release lock, and foreign writer state", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {OperatorAction, RunActionStatus} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    globalThis.document = {activeElement: null};
    let opState = {
      action: OperatorAction.INTERRUPT,
      turnRef: "turn-1",
      canInterrupt: true,
      canClose: true,
      requiresInterruptConsent: true,
      canReleaseWriter: true,
      writerState: "WRITER_AUTHORITY_STATE_ACTIVE",
      writerOwned: true,
      writerOwnerRef: "",
      closing: false,
      attention: false,
      outcomeUnknown: false,
      releaseOutcomeUnknown: false,
    };
    let stateUpdatedAt = 1;
    const interruptCalls = [];
    const closeCalls = [];
    const releaseCalls = [];
    let closeShouldReject = false;
    let stopDelay = null;
    let resolveStopDelay = null;
    mock.module("@tanstack/react-query", () => ({...queries,
      useQueryClient: () => ({getQueryData: () => undefined}),
      useQuery: (opts) => {
        if (opts.queryKey[0] === "operator-state") {
          assert.equal(opts.refetchInterval, 5000);
          return {data: opState, isError: false, isFetching: false, dataUpdatedAt: stateUpdatedAt, refetch: async () => ({data: opState})};
        }
        return {data: {cards: [], attempts: []}, isError: false, isFetching: false, refetch: async () => ({})};
      },
    }));
    const {OperatorPanel} = await import("./frontend/src/read-operator");
    const clients = {
      operator: {
        async getOperatorState() { return opState; },
        async listInteractions() { return {cards: [], attempts: []}; },
        interrupt(req) {
          interruptCalls.push(req);
          if (stopDelay) return stopDelay;
          return Promise.resolve({status: RunActionStatus.REQUESTED, action: OperatorAction.INTERRUPT});
        },
        close(req) {
          closeCalls.push(req);
          if (closeShouldReject) {
            closeShouldReject = false;
            return Promise.resolve({status: RunActionStatus.REJECTED, action: OperatorAction.NONE});
          }
          return Promise.resolve({status: RunActionStatus.CONFIRMED, action: OperatorAction.NONE});
        },
        releaseWriter(req) {
          releaseCalls.push(req);
          return Promise.resolve({status: RunActionStatus.UNKNOWN, action: OperatorAction.NONE});
        },
      },
    };
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(OperatorPanel, {clients, sessionId: "s1", version: 1, closed: false, changed() {}}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);

    // Same-turn acknowledged Stop disables duplicate Stop; new turn re-enables with a fresh request ID.
    let tree = draw();
    button(tree, "작업 중단").props.onClick();
    tree = draw();
    assert.equal(interruptCalls.length, 0);
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(interruptCalls.length, 1);
    assert.equal(button(tree, "작업 중단").props.disabled, true);

    opState = {...opState, turnRef: "turn-2"};
    stateUpdatedAt = 2;
    tree = draw();
    assert.equal(button(tree, "작업 중단").props.disabled, false);
    button(tree, "작업 중단").props.onClick();
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    assert.equal(interruptCalls.length, 2);
    assert.notEqual(interruptCalls[0].clientRequestId, interruptCalls[1].clientRequestId);

    // Close consent resets automatically when turnRef changes.
    tree = draw();
    const closeSwitch = button(tree, "작업을 중단하고 세션 닫기");
    assert.equal(closeSwitch.props.role, "switch");
    closeSwitch.props.onClick();
    tree = draw();
    const consentBox = tree.find(n => n.type === "input" && n.props.type === "checkbox");
    assert.equal(consentBox.props.checked, false);
    consentBox.props.onChange({target: {checked: true}});
    tree = draw();
    assert.equal(button(tree, "확인 후 요청").props.disabled, false);
    opState = {...opState, turnRef: "turn-3"};
    stateUpdatedAt = 3;
    tree = draw();
    assert.equal(tree.find(n => n.type === "input" && n.props.type === "checkbox").props.checked, false);
    assert.equal(button(tree, "확인 후 요청").props.disabled, true);
    button(tree, "돌아가기").props.onClick();

    // Foreign writer disables release button and shows owner notice.
    opState = {...opState, writerOwned: false, canReleaseWriter: false, writerOwnerRef: "session:other-s"};
    stateUpdatedAt = 4;
    tree = draw();
    assert.ok(tree.some(n => textOf(n).includes("현재 다른 세션이 쓰기를 점유하고 있습니다.")));
    assert.equal(button(tree, "쓰기 점유 해제").props.disabled, true);

    // Release writer sent once; unknown outcome locks retry and "결과 확인" never resends.
    opState = {...opState, writerOwned: true, canReleaseWriter: true, writerOwnerRef: "", outcomeUnknown: false, releaseOutcomeUnknown: false};
    stateUpdatedAt = 5;
    tree = draw();
    button(tree, "쓰기 점유 해제").props.onClick();
    tree = draw();
    assert.equal(releaseCalls.length, 0);
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(releaseCalls.length, 1);
    assert.equal(button(tree, "쓰기 점유 해제").props.disabled, true);
    const checkBtn = button(tree, "결과 확인");
    assert.ok(checkBtn, "expected read-only outcome check button after unknown release");
    checkBtn.props.onClick();
    await Promise.resolve();
    assert.equal(releaseCalls.length, 1);

    // originalScopeUnavailable hides check button when no current unknown, offers read-only check when current unknown.
    opState = {...opState, originalScopeUnavailable: true, outcomeUnknown: false, releaseOutcomeUnknown: true};
    stateUpdatedAt = 6;
    tree = draw();
    assert.equal(button(tree, "결과 확인"), undefined);
    opState = {...opState, originalScopeUnavailable: true, outcomeUnknown: true, releaseOutcomeUnknown: true};
    stateUpdatedAt = 7;
    tree = draw();
    assert.ok(button(tree, "결과 확인"));
    button(tree, "결과 확인").props.onClick();
    await Promise.resolve();
    assert.equal(releaseCalls.length, 1);

    // Close rejection retires intent so retry sends a fresh clientRequestId; idle Close gaining work requires consent.
    opState = {...opState, originalScopeUnavailable: false, outcomeUnknown: false, releaseOutcomeUnknown: false, requiresInterruptConsent: true, canClose: true, turnRef: "turn-4"};
    stateUpdatedAt = 8;
    closeShouldReject = true;
    tree = draw();
    button(tree, "작업을 중단하고 세션 닫기").props.onClick();
    tree = draw();
    tree.find(n => n.type === "input" && n.props.type === "checkbox").props.onChange({target: {checked: true}});
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(closeCalls.length, 1);
    button(tree, "작업을 중단하고 세션 닫기").props.onClick();
    tree = draw();
    assert.equal(tree.find(n => n.type === "input" && n.props.type === "checkbox").props.checked, false);
    tree.find(n => n.type === "input" && n.props.type === "checkbox").props.onChange({target: {checked: true}});
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    assert.equal(closeCalls.length, 2);
    assert.notEqual(closeCalls[0].clientRequestId, closeCalls[1].clientRequestId);

    // Idle Close transitions to running work -> consent checkbox appears unchecked & confirm disabled without sending Close.
    opState = {...opState, closing: false, requiresInterruptConsent: false, turnRef: "turn-5"};
    stateUpdatedAt = 9;
    tree = draw();
    button(tree, "세션 닫기").props.onClick();
    tree = draw();
    assert.equal(tree.find(n => n.type === "input" && n.props.type === "checkbox"), undefined);
    opState = {...opState, requiresInterruptConsent: true};
    stateUpdatedAt = 10;
    tree = draw();
    const transitionBox = tree.find(n => n.type === "input" && n.props.type === "checkbox");
    assert.ok(transitionBox, "expected interrupt consent after idle->running transition");
    assert.equal(transitionBox.props.checked, false);
    assert.equal(button(tree, "확인 후 요청").props.disabled, true);
    assert.equal(closeCalls.length, 2);
    transitionBox.props.onChange({target: {checked: true}});
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    assert.equal(closeCalls.length, 3);

    // Late Stop response from turn-5 does not repaint turn-6 and turn-6 uses a fresh clientRequestId.
    opState = {...opState, turnRef: "turn-5", canInterrupt: true, requiresInterruptConsent: true};
    stateUpdatedAt = 11;
    stopDelay = new Promise(resolve => { resolveStopDelay = resolve; });
    tree = draw();
    button(tree, "작업 중단").props.onClick();
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    const delayedCountBefore = interruptCalls.length;
    assert.equal(delayedCountBefore, 3);
    opState = {...opState, turnRef: "turn-6"};
    stateUpdatedAt = 12;
    tree = draw();
    resolveStopDelay({status: RunActionStatus.REQUESTED, action: OperatorAction.INTERRUPT});
    stopDelay = null;
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(tree.some(n => textOf(n).includes("중단을 요청했습니다.")), false);
    button(tree, "작업 중단").props.onClick();
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    assert.equal(interruptCalls.length, 4);
    assert.notEqual(interruptCalls[2].clientRequestId, interruptCalls[3].clientRequestId);
  `;
  return runInProcessScenario(script);
});

test("OperatorCardView protected input requires re-entry instead of replay and clears secret draft", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {create} from "@bufbuild/protobuf";
    import {AttemptStatus, InteractionDecision, InteractionKind, InteractionRecoveryAction, InteractionState, OperatorCardSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    const id = "d".repeat(64);
    const secretCard = create(OperatorCardSchema, {
      interactionId: id,
      kind: InteractionKind.INPUT,
      state: InteractionState.PENDING,
      supported: true,
      interactionRevision: 1n,
      runRevision: 1n,
      threadGeneration: 1n,
      turnRef: "e".repeat(64),
      maximumResponseBytes: 65536,
      containsProtectedInput: true,
      decisions: [InteractionDecision.ANSWER],
      detail: {case: "input", value: {questions: [{questionId: "q-secret", header: "Secret", question: "Token", isSecret: true, allowsOther: true, choices: []}]}},
    });
    const attempt = {
      attemptId: "attempt-secret-1",
      interactionId: id,
      status: AttemptStatus.UNKNOWN,
      retryAllowed: false,
      reentryRequired: true,
      originalScopeUnavailable: false,
    };
    mock.module("@tanstack/react-query", () => ({...queries,
      useQueryClient: () => ({invalidateQueries: async () => {}, setQueryData: () => {}}),
      useQuery: () => ({data: secretCard, isError: false, isFetching: false, refetch: async () => ({data: secretCard})}),
    }));
    const {OperatorCardView} = await import("./frontend/src/read-operator");
    const resolveCalls = [];
    const clients = {
      operator: {
        async getInteraction() { return secretCard; },
        async recoverInteraction(req) {
          resolveCalls.push(req);
          return {card: {...secretCard, state: InteractionState.ANSWERED}, attempt: {...attempt, status: AttemptStatus.CONFIRMED, reentryRequired: false}};
        },
      },
    };
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(OperatorCardView, {clients, sessionId: "s1", interactionId: id, attempt, allowed: false, changed() {}}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);
    let tree = draw();
    const pwd = () => tree.find(n => n.type === "input" && n.props.type === "password");
    assert.ok(pwd(), "expected password input for secret question");
    assert.equal(pwd().props.value, "");
    assert.equal(button(tree, "원래 요청 다시 보내기"), undefined);
    assert.equal(button(tree, "동일 요청 다시 확인"), undefined);
    const reenter = button(tree, "보호 입력 다시 보내기");
    assert.ok(reenter, "expected protected re-entry button");
    pwd().props.onChange({target: {value: "new-protected-value"}});
    tree = draw();
    assert.equal(pwd().props.value, "new-protected-value");
    button(tree, "보호 입력 다시 보내기").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(resolveCalls.length, 1);
    assert.equal(resolveCalls[0].action, InteractionRecoveryAction.REENTER);
    assert.equal(resolveCalls[0].attemptId, "attempt-secret-1");
    assert.equal(pwd().props.value, "");
  `;
  return runInProcessScenario(script);
});

test("SessionManagement handles rename Escape cancel, save, desktop-only adopt cancel, and remote boundary", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {create} from "@bufbuild/protobuf";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {SettingsSnapshotSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    globalThis.document = {activeElement: null};
    let settingsSnapshot = create(SettingsSnapshotSchema, {desktop: true, controllerAdoptionAvailable: true});
    mock.module("@tanstack/react-query", () => ({...queries,
      useQueryClient: () => ({invalidateQueries: async () => {}}),
      useQuery: () => ({data: settingsSnapshot, isSuccess: true, isPending: false, isError: false}),
    }));
    const {SessionManagement} = await import("./frontend/src/session-management");
    const renamed = [];
    let adoptCalls = 0;
    const clients = {
      sessions: {async updateSession(req) { renamed.push(req); return {}; }},
      settings: {async adoptController() { adoptCalls++; throw new ConnectError("canceled", Code.Canceled); }},
    };
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(SessionManagement, {clients, sessionId: "s1", name: "원래 이름", changed() {}}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);

    // Rename Escape cancels without updating; save trims and submits.
    let tree = draw();
    button(tree, "이름 변경").props.onClick();
    tree = draw();
    tree.find(n => n.type === "input").props.onChange({target: {value: "취소할 이름"}});
    tree = draw();
    tree.find(n => n.type === "form").props.onKeyDown({key: "Escape", preventDefault() {}});
    tree = draw();
    assert.equal(renamed.length, 0);
    assert.ok(button(tree, "이름 변경"));
    button(tree, "이름 변경").props.onClick();
    tree = draw();
    tree.find(n => n.type === "input").props.onChange({target: {value: "  새 한글 이름  "}});
    tree = draw();
    await tree.find(n => n.type === "form").props.onSubmit({preventDefault() {}});
    await Promise.resolve();
    assert.deepEqual(renamed, [{sessionId: "s1", name: "새 한글 이름"}]);

    // Native controller adoption cancel renders neutral status, never alert.
    tree = draw();
    button(tree, "준비된 Controller 적용").props.onClick();
    tree = draw();
    button(tree, "확인 후 요청").props.onClick();
    await Promise.resolve();
    await Promise.resolve();
    tree = draw();
    assert.equal(adoptCalls, 1);
    assert.ok(tree.some(n => textOf(n).includes("파일 선택을 취소했습니다. 변경된 내용은 없습니다.")));
    assert.equal(tree.some(n => n.props?.role === "alert"), false);

    // Remote browser omits native Controller selection.
    settingsSnapshot = create(SettingsSnapshotSchema, {desktop: false, controllerAdoptionAvailable: false});
    tree = draw();
    assert.equal(button(tree, "준비된 Controller 적용"), undefined);
  `;
  return runInProcessScenario(script);
});
