import {expect, test} from "bun:test";
import {execFileSync} from "node:child_process";
import {fileURLToPath} from "node:url";
import {create} from "@bufbuild/protobuf";
import type {Transport} from "@connectrpc/connect";
import {renderToStaticMarkup} from "react-dom/server";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {ConversationItemSchema, ConversationKind, DeltaKind, Health, ListConversationResponseSchema, SafeActivitySchema, SessionMode, SessionState, SessionSummarySchema, SettingsHealthCode, SettingsSnapshotSchema, WatchResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {ChronoStepCard, composerTextareaRows, createDraftSaveMachine, groupActivitiesByTurn, isWorkspaceWriterActive, NewSessionView, resolveActiveShellWorkspaceId, resolveDetachedState, SessionLink, sessionReadsAllowed, shouldShowSessionLinks, shouldSubmitComposerKey, sortActivitiesChronologically} from "./read-app";
import {ReadMarkdown} from "./read-markdown";
import {formatRoute, readRoute} from "./read-router";
import {reduceDelta, type StreamState} from "./read-stream";
import {createReadClients, validateConversation, validateSummary} from "./read-clients";
import {formatObservedAccess, formatOfflineFreshness, formatRelativeTime, hasVerifiedAutonomousAccess, ko, modeCopy} from "./i18n/ko";

test("Files adapter normalizes the root on the actual generated transport", async () => {
  const seen: {method: string; path?: string}[] = [];
  const transport: Transport = {
    async unary(method, _signal, _timeout, _headers, input) {
      seen.push({method: method.name, ...(typeof (input as {relativePath?: string}).relativePath === "string" ? {path: (input as {relativePath: string}).relativePath} : {})});
      return {stream: false, service: method.parent, method, header: new Headers(), trailer: new Headers(), message: create(method.output)};
    },
    async stream() {throw new Error("unexpected stream");},
  };
  const {files} = createReadClients(transport);
  await files.listDirectory({workspaceId: "workspace", relativePath: "", pageSize: 50, pageToken: ""});
  await files.getGitStatus({workspaceId: "workspace", relativePath: ""});
  await files.compareFixedRevisions({workspaceId: "workspace", relativePath: "code.ts"});
  expect(seen.map(item => item.path)).toEqual([".", ".", "code.ts"]);
});

test("unknown creation choice stays readable without accepting invalid modes", () => {
  const session = create(SessionSummarySchema, {sessionId: "legacy", workspaceId: "workspace", name: "기존 세션", mode: SessionMode.UNKNOWN, state: SessionState.IDLE, health: Health.READY});
  expect(validateSummary(session)).toBe(session);
  expect(modeCopy[session.mode]).toBe("모드 확인 필요");
  expect(modeCopy[SessionMode.CAN_EDIT]).toBe("파일 수정 가능");
  expect(ko.fullPermission).toBe("자율 실행 (Full Permission)");
  expect(ko.chronoStream).toBe("시간순 실행 파이프라인");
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
  expect(readRoute({pathname: "/new", search: ""})).toEqual({kind: "new"});
  expect(readRoute({pathname: "/settings", search: ""})).toEqual({kind: "settings"});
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

test("F1: delayed save acknowledgement for A never marks subsequently edited AB as saved", async () => {
  let resolveFirst!: (res: {content: string; revision: bigint; conflict: boolean}) => void;
  const calls: Array<{expectedRevision: bigint; content: string}> = [];
  const machine = createDraftSaveMachine(req => {
    calls.push(req);
    return new Promise(resolve => { resolveFirst = resolve; });
  });
  machine.edit("A");
  expect(machine.getSnapshot().status).toBe("dirty");
  const savePromise = machine.save();
  expect(machine.getSnapshot().status).toBe("saving");
  // User edits A -> AB while save for A is still in flight
  machine.edit("AB");
  resolveFirst({content: "A", revision: 1n, conflict: false});
  const markedSaved = await savePromise;
  expect(markedSaved).toBe(false);
  expect(machine.getSnapshot().text).toBe("AB");
  expect(machine.getSnapshot().revision).toBe(1n);
  expect(machine.getSnapshot().dirty).toBe(true);
  expect(machine.getSnapshot().status).toBe("dirty");
  expect(calls).toEqual([{expectedRevision: 0n, content: "A"}]);
});

test("F1: failed save retains input, exposes error status, and succeeds on retry; conflict preserves local text", async () => {
  let shouldFail = true;
  let shouldConflict = false;
  const machine = createDraftSaveMachine(async req => {
    if (shouldFail) throw new Error("network error");
    if (shouldConflict) return {content: "서버 초안", revision: 5n, conflict: true};
    return {content: req.content, revision: req.expectedRevision + 1n, conflict: false};
  });
  machine.edit("내 초안");
  expect(await machine.save()).toBe(false);
  expect(machine.getSnapshot().status).toBe("error");
  expect(machine.getSnapshot().text).toBe("내 초안");
  expect(machine.getSnapshot().dirty).toBe(true);

  shouldFail = false;
  expect(await machine.save()).toBe(true);
  expect(machine.getSnapshot().status).toBe("saved");
  expect(machine.getSnapshot().revision).toBe(1n);
  expect(machine.getSnapshot().dirty).toBe(false);

  // Concurrent conflict preserves local text until resolved
  machine.edit("충돌 로컬 수정본");
  shouldConflict = true;
  expect(await machine.save()).toBe(false);
  expect(machine.getSnapshot().status).toBe("conflict");
  expect(machine.getSnapshot().text).toBe("충돌 로컬 수정본");
  expect(machine.getSnapshot().conflict).toEqual({content: "서버 초안", revision: 5n, attachments: []});

  shouldConflict = false;
  expect(await machine.keepLocalOverConflict()).toBe(true);
  expect(machine.getSnapshot().status).toBe("saved");
  expect(machine.getSnapshot().revision).toBe(6n);
  expect(machine.getSnapshot().text).toBe("충돌 로컬 수정본");
});

test("F2 & C1: CAN_EDIT creation mode is separated from observed read_only or unknown access and distinguishes requested autonomy from writer_verified", () => {
  const readOnlyObserved = create(SessionSummarySchema, {
    sessionId: "s-ro", workspaceId: "w", name: "읽기 관측 세션",
    mode: SessionMode.CAN_EDIT, effectiveAccess: "read_only", state: SessionState.ACTIVE, health: Health.READY, freshness: "polling",
  });
  expect(hasVerifiedAutonomousAccess(readOnlyObserved)).toBe(false);
  const roHtml = renderToStaticMarkup(<SessionLink s={readOnlyObserved} navigate={() => {}} />);
  expect(roHtml).toContain("파일 수정 가능");
  expect(roHtml).toContain("실효 권한: 읽기 전용");
  expect(roHtml).not.toContain(ko.requestedAutonomy);

  const verifiedWrite = create(SessionSummarySchema, {
    sessionId: "s-rw", workspaceId: "w", name: "쓰기 검증 세션",
    mode: SessionMode.CAN_EDIT, effectiveAccess: "write", state: SessionState.ACTIVE, health: Health.READY, freshness: "streaming",
  });
  expect(hasVerifiedAutonomousAccess(verifiedWrite)).toBe(true);
  const rwHtml = renderToStaticMarkup(<SessionLink s={verifiedWrite} navigate={() => {}} />);
  expect(rwHtml).toContain(ko.requestedAutonomy);
  expect(rwHtml).toContain("실효 권한: 쓰기 확인됨");
  expect(hasVerifiedAutonomousAccess({...verifiedWrite, effectiveAccess: "writer_verified"})).toBe(false);
  expect(hasVerifiedAutonomousAccess({...verifiedWrite, freshness: "stale"})).toBe(false);
  expect(hasVerifiedAutonomousAccess({...verifiedWrite, health: Health.OFFLINE})).toBe(false);
  expect(formatObservedAccess("write", "stale")).toBe("실효 권한: 현재 상태 미확인");
  expect(formatObservedAccess("write")).toBe("실효 권한: 쓰기 확인됨");
  expect(formatObservedAccess("can_edit")).toBe("실효 권한: 쓰기 요청됨 (미확인)");
  expect(formatObservedAccess("")).toBe("실효 권한: 미확인");
});

test("turn-associated activity grouping, bounded labels, and the two-mode session form", () => {
  const items = [
    create(ConversationItemSchema, {cursor: "1", turnId: "turn-1", kind: ConversationKind.USER, text: "테스트 실행해줘", occurredAt: {seconds: 1n}}),
    create(ConversationItemSchema, {cursor: "2", turnId: "turn-1", kind: ConversationKind.ASSISTANT, text: "실행 결과입니다", occurredAt: {seconds: 2n}}),
  ];
  const newerMatched = create(SafeActivitySchema, {cursor: "12", turnId: "turn-1", kind: "WorkspaceChanges", changedPaths: ["internal/engine/engine.go"], pathCount: 1n});
  const olderMatched = create(SafeActivitySchema, {cursor: "8", turnId: "turn-1", kind: "CommandCompleted", safeCommand: ["go", "test", "./..."], exitStatus: 0});
  const unmatchedAct = create(SafeActivitySchema, {cursor: "15", turnId: "turn-older", kind: "CommandStarted", safeCommand: ["git", "status"]});

  const grouped = groupActivitiesByTurn(items, [newerMatched, unmatchedAct, olderMatched]);
  expect(grouped.byTurn.get("turn-1")?.map(a => a.cursor)).toEqual(["8", "12"]);
  expect(grouped.unmatched.map(a => a.cursor)).toEqual(["15"]);

  const sorted = sortActivitiesChronologically([newerMatched, olderMatched]);
  const step1 = renderToStaticMarkup(<ChronoStepCard activity={sorted[0]!} index={0} />);
  const step2 = renderToStaticMarkup(<ChronoStepCard activity={sorted[1]!} index={1} viewChanges={() => {}} />);
  expect(step1).toContain("STEP 1");
  expect(step1).toContain("go test ./...");
  expect(step2).toContain("STEP 2");
  expect(step2).toContain("internal/engine/engine.go");
  expect(step2).toContain(ko.viewDiff);

  const clients = createReadClients({unary: async () => {throw new Error("unexpected RPC");}, stream: async () => {throw new Error("unexpected stream");}});
  const newHtml = renderToStaticMarkup(<QueryClientProvider client={new QueryClient()}><NewSessionView clients={clients} onCreated={() => {}} /></QueryClientProvider>);
  expect(newHtml).toContain("read-mode-selected");
  expect(newHtml).toContain(ko.fullPermission);
  expect(newHtml).toContain(ko.workspaceLabel);
  expect(newHtml).toContain(ko.driverLabel);
  expect(newHtml).toContain(ko.approvalPolicyLabel);
  expect(newHtml).toContain(ko.allowDelegationLabel);
  expect(newHtml).not.toContain(modeCopy[SessionMode.ASK_ON_FIRST_SEND]);
  expect(newHtml).toContain(ko.startSession);
  expect(newHtml).toContain(ko.initialPromptPlaceholder);
  expect(newHtml).not.toContain(ko.composerPlaceholder);
  expect(ko.noChangedFiles).toContain("최대 100건");
  expect(ko.policyDesc).not.toContain("파운데이션");
  expect(ko.policyDesc).not.toContain("E16");

  const v2Session = create(SessionSummarySchema, {
    sessionId: "s-v2", workspaceId: "w", name: "리뷰어 세션", driver: "claude-wire", role: "reviewer", depth: 1,
    mode: SessionMode.CAN_EDIT, effectiveAccess: "workspace_write", approvalPolicy: "interactive",
    state: SessionState.ACTIVE, health: Health.READY, freshness: "streaming",
  });
  const v2Html = renderToStaticMarkup(<SessionLink s={v2Session} navigate={() => {}} />);
  expect(v2Html).toContain("claude-wire");
  expect(v2Html).toContain("@reviewer");
  expect(v2Html).toContain("L1");
  expect(v2Html).toContain("실효 권한: 작업 공간 쓰기");
  expect(hasVerifiedAutonomousAccess(v2Session)).toBe(false);
  expect(hasVerifiedAutonomousAccess({...v2Session, approvalPolicy: "auto_approve_scoped"})).toBe(true);
});

test("M4: full SPA sub-routes parse, format, and reject traversal", () => {
  const cases = [
    ["/settings/defaults", {kind: "settings", section: "defaults"}],
    ["/s/sess-1/changes", {kind: "session", id: "sess-1", entry: "", tab: "changes"}],
    ["/s/sess-1/history", {kind: "session", id: "sess-1", entry: "", tab: "history"}],
    ["/s/sess-1/files", {kind: "session", id: "sess-1", entry: "", tab: "files"}],
    ["/s/sess-1/files/src/app.ts", {kind: "session", id: "sess-1", entry: "", tab: "files", filePath: "src/app.ts"}],
    ["/s/sess-1/results", {kind: "session", id: "sess-1", entry: "", tab: "results"}],
    ["/s/sess-1/results/res-1", {kind: "session", id: "sess-1", entry: "", tab: "results", resultId: "res-1"}],
    ["/w/ws-1/files", {kind: "workspace-files", workspaceId: "ws-1"}],
    ["/w/ws-1/files/docs/readme.md", {kind: "workspace-files", workspaceId: "ws-1", filePath: "docs/readme.md"}],
  ] as const;
  for (const [pathname, expected] of cases) {
    const parsed = readRoute({pathname, search: ""});
    expect(parsed).toEqual(expected);
    expect(formatRoute(parsed)).toBe(pathname);
  }
  expect(readRoute({pathname: "/s/sess-1/files/../etc/passwd", search: ""})).toEqual({kind: "inbox"});
  expect(readRoute({pathname: "/w/ws-1/files/..%2Fsecret", search: ""})).toEqual({kind: "inbox"});
  expect(readRoute({pathname: "/settings/bad!section", search: ""})).toEqual({kind: "inbox"});
});

test("H6: composer keyboard send rules respect Cmd/Ctrl+Enter, touch coarse pointer, and IME", () => {
  const enter = {key: "Enter", metaKey: false, ctrlKey: false, shiftKey: false, altKey: false};
  expect(shouldSubmitComposerKey({...enter, metaKey: true}, {enterToSend: false, coarsePointer: true, imeBlocks: false})).toBe(true);
  expect(shouldSubmitComposerKey({...enter, ctrlKey: true}, {enterToSend: false, coarsePointer: false, imeBlocks: false})).toBe(true);
  expect(shouldSubmitComposerKey({...enter, metaKey: true}, {enterToSend: true, coarsePointer: false, imeBlocks: true})).toBe(false);
  expect(shouldSubmitComposerKey(enter, {enterToSend: true, coarsePointer: true, imeBlocks: false})).toBe(false);
  expect(shouldSubmitComposerKey(enter, {enterToSend: true, coarsePointer: false, imeBlocks: false})).toBe(true);
  expect(shouldSubmitComposerKey({...enter, shiftKey: true}, {enterToSend: true, coarsePointer: false, imeBlocks: false})).toBe(false);
  expect(shouldSubmitComposerKey(enter, {enterToSend: false, coarsePointer: false, imeBlocks: false})).toBe(false);
});

test("M9, M10, M11, M13, L1: writer active, relative time, markdown tables, and composer rows", () => {
  const roActive = {mode: SessionMode.READ_ONLY, state: SessionState.ACTIVE, effectiveAccess: "read_only"};
  const rwActive = {mode: SessionMode.CAN_EDIT, state: SessionState.ACTIVE, effectiveAccess: "write"};
  expect(isWorkspaceWriterActive(roActive, {writerState: "WRITER_AUTHORITY_STATE_NONE"})).toBe(false);
  expect(isWorkspaceWriterActive(roActive, undefined)).toBe(false);
  expect(isWorkspaceWriterActive(roActive, {writerState: "WRITER_AUTHORITY_STATE_ACTIVE"})).toBe(true);
  expect(isWorkspaceWriterActive(rwActive, {writerState: "WRITER_AUTHORITY_STATE_ACTIVE"})).toBe(true);
  expect(isWorkspaceWriterActive(rwActive, {writerState: "WRITER_AUTHORITY_STATE_NONE"})).toBe(false);

  const now = Date.UTC(2026, 10, 23, 12, 0, 0);
  expect(formatRelativeTime(new Date(now - 10_000), now)).toBe("방금 전");
  expect(formatRelativeTime(new Date(now - 3 * 60_000), now)).toBe("3분 전");
  expect(formatRelativeTime(new Date(now - 2 * 3600_000), now)).toBe("2시간 전");
  expect(formatRelativeTime(new Date(now - 2 * 86400_000), now)).toBe("2일 전");
  expect(formatOfflineFreshness(new Date(now - 3 * 60_000), now)).toBe("연결 끊김 · 3분 전 정보");

  const tableHtml = renderToStaticMarkup(<ReadMarkdown text={"| 항목 | 상태 |\n| --- | --- |\n| 테스트 | 통과 |"} />);
  expect(tableHtml).toContain("<table");
  expect(tableHtml).toContain('<th scope="col">항목</th>');
  expect(tableHtml).toContain("<td>통과</td>");

  expect(composerTextareaRows("")).toBe(2);
  expect(composerTextareaRows("1\n2\n3\n4")).toBe(4);
  expect(composerTextareaRows("1\n2\n3\n4\n5\n6\n7\n8")).toBe(6);

  // Browser Back from /s/<id>?entry=<cursor> to /s/<id> resets detached state to live tail.
  expect(resolveDetachedState({detached: false, entry: ""}, {entry: "42", tab: undefined})).toEqual({detached: true, entry: "42"});
  expect(resolveDetachedState({detached: true, entry: "42"}, {entry: "", tab: undefined})).toEqual({detached: false, entry: ""});
  // Switching to a sub-tab preserves the detached cursor until returning or resetting.
  expect(resolveDetachedState({detached: true, entry: "42"}, {entry: "", tab: "changes"})).toEqual({detached: true, entry: "42"});
});

test("D50 session reads require successful Settings health and recover after a failed refetch", () => {
  expect(sessionReadsAllowed(undefined)).toBe(false);
  for (const [code, allowed] of [
    [SettingsHealthCode.UNSPECIFIED, false],
    [SettingsHealthCode.DISABLED, false],
    [SettingsHealthCode.OFFLINE, true],
    [SettingsHealthCode.READY, true],
  ] as const) {
    const data = create(SettingsSnapshotSchema, {desktop: false, health: {code}});
    expect(sessionReadsAllowed({status: "error", data})).toBe(false);
    expect(sessionReadsAllowed({status: "success", data})).toBe(allowed);
  }

  // M7: Desktop (Mac) with Dolgorae DISABLED hides session links consistently across nav & palette
  const macDisabled = create(SettingsSnapshotSchema, {desktop: true, health: {code: SettingsHealthCode.DISABLED}});
  const macDisabledAllowed = sessionReadsAllowed({status: "success", data: macDisabled});
  expect(macDisabledAllowed).toBe(false);
  expect(shouldShowSessionLinks(macDisabledAllowed)).toBe(false);
  const macReady = create(SettingsSnapshotSchema, {desktop: true, health: {code: SettingsHealthCode.READY}});
  expect(shouldShowSessionLinks(sessionReadsAllowed({status: "success", data: macReady}))).toBe(true);
});

test("M2 resolveActiveShellWorkspaceId clears hidden or removed workspace selection once workspaces load", () => {
  const workspaces = [
    {workspaceId: "ws-a", hidden: false},
    {workspaceId: "ws-b", hidden: true},
    {workspaceId: "ws-c", hidden: false},
  ];
  expect(resolveActiveShellWorkspaceId({kind: "inbox"}, "ws-b", workspaces, false)).toBe("ws-b");
  expect(resolveActiveShellWorkspaceId({kind: "inbox"}, "ws-b", workspaces, true)).toBe("ws-a");
  expect(resolveActiveShellWorkspaceId({kind: "inbox"}, "ws-removed", workspaces, true)).toBe("ws-a");
  expect(resolveActiveShellWorkspaceId({kind: "inbox"}, "ws-c", workspaces, true)).toBe("ws-c");
  expect(resolveActiveShellWorkspaceId({kind: "cockpit", area: "workflows", workspaceId: "ws-b"}, "ws-c", workspaces, true)).toBe("ws-c");
  expect(resolveActiveShellWorkspaceId({kind: "inbox"}, "ws-removed", [{workspaceId: "ws-b", hidden: true}], true)).toBe("");
});

test("M1 NewSessionView preserves draft text across global workspace change and locks workspace switching while busy", () => {
  const repoRoot = fileURLToPath(new URL("../..", import.meta.url));
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";

    const store = [];
    let cursor = 0;
    let stateChanged = false;
    const pendingEffects = [];
    const changed = (prev, deps) => !prev || prev.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, prev.deps[i]));
    const hooks = {
      ...react,
      useId() { const i = cursor++; return store[i] ??= "id-" + i; },
      useRef(val) { return store[cursor++] ??= {current: val}; },
      useCallback(fn) { return fn; },
      useState(init) {
        const i = cursor++;
        if (!(i in store)) store[i] = typeof init === "function" ? init() : init;
        return [store[i], next => {
          const updated = typeof next === "function" ? next(store[i]) : next;
          if (!Object.is(updated, store[i])) stateChanged = true;
          store[i] = updated;
        }];
      },
      useMemo(fn, deps) {
        const i = cursor++;
        if (changed(store[i], deps)) store[i] = {val: fn(), deps};
        return store[i].val;
      },
      useEffect(fn, deps) {
        const i = cursor++;
        if (changed(store[i], deps)) pendingEffects.push(() => { store[i]?.cleanup?.(); store[i] = {cleanup: fn(), deps}; });
      },
    };
    mock.module("react", () => hooks);
    mock.module("@tanstack/react-query", () => ({
      useQueryClient: () => ({invalidateQueries: async () => {}}),
      useQuery: opts => {
        const key = JSON.stringify(opts.queryKey);
        if (key.includes("creation-workspaces")) {
          const payload = {workspaces: [{workspaceId: "ws-a", displayName: "Alpha"}, {workspaceId: "ws-b", displayName: "Beta"}], openCreations: []};
          return {
            isSuccess: true, isFetching: false, isPending: false, isError: false,
            refetch: async () => ({isError: false, data: payload}),
            data: payload,
          };
        }
        if (key.includes("creation-options")) {
          return {
            isSuccess: true, isFetching: false, isPending: false, isError: false,
            data: {drivers: [{driverId: "codex", available: true, models: [{modelId: "gpt-5", isDefault: true, efforts: ["medium"]}]}], roles: []},
          };
        }
        if (key.includes("settings-profiles")) {
          return {isSuccess: true, isPending: false, isError: false, data: {profiles: []}};
        }
        return {isSuccess: true, isPending: false, isError: false, data: {desktop: false, revision: 1n, resolvedDefaults: {profile: "codex"}}};
      },
    }));

    let resolveCreate;
    const createdPayloads = [];
    const shellWorkspaceSyncs = [];
    const clients = {
      settings: {get: async () => ({desktop: false}), listProfiles: async () => ({profiles: []})},
      sessions: {
        listSessions: async () => ({workspaces: []}),
        getCreationOptions: async () => ({}),
        createSession: payload => {
          createdPayloads.push(payload);
          return new Promise(res => { resolveCreate = res; });
        },
      },
    };

    const {NewSessionView} = await import("./frontend/src/read-write.tsx");
    const lockStates = [];

    const findNode = (node, pred) => {
      if (!node || typeof node !== "object") return undefined;
      if (Array.isArray(node)) { for (const c of node) { const r = findNode(c, pred); if (r) return r; } return undefined; }
      if (pred(node)) return node;
      return findNode(node.props?.children, pred);
    };

    function render(wsId) {
      let tree;
      for (let pass = 0; pass < 4; pass++) {
        cursor = 0;
        stateChanged = false;
        tree = NewSessionView({
          clients,
          onCreated() {},
          initialWorkspaceId: wsId,
          onLockChange: v => lockStates.push(v),
          onWorkspaceChange: v => shellWorkspaceSyncs.push(v),
        });
        while (pendingEffects.length) pendingEffects.shift()();
        if (!stateChanged) break;
      }
      return tree;
    }

    let tree = render("ws-a");
    const wsSelect = () => findNode(tree, n => n.type === "select" && n.props?.["aria-label"] === "작업 폴더");
    const nameInput = () => findNode(tree, n => n.type === "input" && n.props?.maxLength === 256);
    const promptTextarea = () => findNode(tree, n => n.type === "textarea");

    nameInput().props.onChange({target: {value: "Keep Draft Name"}});
    promptTextarea().props.onChange({target: {value: "Keep Draft Instructions"}});
    tree = render("ws-a");

    // Inner select change to ws-b syncs back to shell via onWorkspaceChange, then palette/global switch back to ws-a wins
    wsSelect().props.onChange({target: {value: "ws-b"}});
    tree = render("ws-b");
    assert.equal(shellWorkspaceSyncs.at(-1), "ws-b");
    assert.equal(wsSelect().props.value, "ws-b");

    tree = render("ws-a");
    assert.equal(wsSelect().props.value, "ws-a");
    assert.equal(nameInput().props.value, "Keep Draft Name");
    assert.equal(promptTextarea().props.value, "Keep Draft Instructions");
    assert.equal(lockStates.at(-1), false);

    // Global workspace switch ws-a -> ws-b updates selected workspace WITHOUT wiping draft text
    tree = render("ws-b");
    assert.equal(wsSelect().props.value, "ws-b");

    // Submitting freezes/locks workspace selection and notifies onLockChange(true)
    const form = findNode(tree, n => n.type === "form");
    const createPromise = form.props.onSubmit({preventDefault() {}});
    await Promise.resolve();
    tree = render("ws-b");
    assert.equal(wsSelect().props.disabled, true);
    assert.equal(lockStates.at(-1), true);

    // External initialWorkspaceId change during busy/frozen submit must NOT alter locked workspace
    tree = render("ws-a");
    assert.equal(wsSelect().props.value, "ws-b");
    assert.equal(createdPayloads.at(-1)?.workspaceId, "ws-b");
    assert.equal(typeof resolveCreate, "function");
    resolveCreate({session: {sessionId: "s-1"}});
    await createPromise;
  `;
  const result = execFileSync(process.execPath, ["-e", script], {cwd: repoRoot, encoding: "utf8"});
  expect(result).toBe("");
});
