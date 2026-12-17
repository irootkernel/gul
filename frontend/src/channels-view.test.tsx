import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {fileURLToPath} from "node:url";
import {renderToStaticMarkup} from "react-dom/server";
import {channelsCopy as copy} from "./i18n/ko";
import {
  defaultChannelListFilters,
  defaultChannelMessageFilters,
  parseChannelDetail,
  parseChannelMessages,
  type ChannelsAreaState,
} from "./channels-model";
import {ChannelsObservation, type ChannelsObservationProps} from "./channels-view";

function runInteractiveChannels(scenario: string, options: {wide?: boolean} = {}) {
  const wideMatch = options.wide === false ? "false" : "true";
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    const frames = new Map();
    let frame, cursor, seen, effects, idCounter = 0;
    const changed = (previous, deps) => !previous || previous.deps.length !== deps.length || deps.some((value, i) => !Object.is(value, previous.deps[i]));
    const exports = {...react};
    const hooks = {...exports,
      useId() {
        const index = cursor++;
        if (!(index in frame)) frame[index] = "cid-" + (++idCounter);
        return frame[index];
      },
      useMemo(factory, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value: factory(), deps};
        return frame[index].value;
      },
      useCallback(value, deps) {
        const index = cursor++;
        if (changed(frame[index], deps)) frame[index] = {value, deps};
        return frame[index].value;
      },
      useRef(value) {return frame[cursor++] ??= {current: value};},
      useState(value) {
        const store = frame, index = cursor++;
        if (!(index in store)) store[index] = typeof value === "function" ? value() : value;
        return [store[index], next => {store[index] = typeof next === "function" ? next(store[index]) : next;}];
      },
      useEffect(effect, deps) {
        const store = frame, index = cursor++, prior = store[index];
        if (!changed(prior, deps)) return;
        effects.push(() => {
          prior?.cleanup?.();
          const cleanup = effect();
          store[index] = {cleanup, deps};
        });
      },
      useSyncExternalStore(_subscribe, getSnapshot) {return getSnapshot();},
    };
    mock.module("react", () => hooks);
    globalThis.window = Object.assign(new EventTarget(), {
      matchMedia: () => ({matches: ${wideMatch}, addEventListener() {}, removeEventListener() {}}),
    });
    globalThis.document = Object.assign(new EventTarget(), {
      visibilityState: "visible",
      hasFocus: () => true,
    });
    const query = {...await import("@tanstack/react-query")};
    const healthQueries = new Map();
    mock.module("@tanstack/react-query", () => ({...query, useQuery(options) {
      const key = JSON.stringify(options.queryKey);
      let state = healthQueries.get(key);
      if (!state) {
        state = {isPending: true, isFetching: false, isError: false, dataUpdatedAt: 0, errorUpdatedAt: 0, async refetch() {
          state.isFetching = true;
          try {
            state.data = await options.queryFn({signal: new AbortController().signal});
            state.isError = false;
            state.dataUpdatedAt = Date.now() + Math.random();
          } catch {
            state.isError = true;
            state.errorUpdatedAt = Date.now() + Math.random();
          } finally {
            state.isFetching = false;
            state.isPending = false;
          }
        }};
        healthQueries.set(key, state);
      }
      hooks.useEffect(() => {
        let retired = false;
        queueMicrotask(() => {if (!retired) void state.refetch();});
        return () => {retired = true;};
      }, [state]);
      return {...state};
    }}));

    const buttons = new Map();
    const selects = [];
    const tablists = [];
    const focused = [];
    const refNodes = new Map();
    const forms = [];
    const textareas = [];
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((child, i) => walk(child, path + "/" + i)).join("");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const key = path + "/" + node.type.name + ":" + node.key;
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key);
        frame = frames.get(key);
        cursor = 0;
        return walk(node.type(node.props), key);
      }
      const label = walk(node.props.children, path + "/" + String(node.type));
      if (node.type === "button") {
        buttons.set(label, node.props);
        if (typeof node.props.ref === "function") {
          let stub = refNodes.get(path);
          if (!stub) {
            stub = {focus() { focused.push(label); }};
            refNodes.set(path, stub);
          }
          node.props.ref(stub);
        } else if (node.props.ref && typeof node.props.ref === "object") {
          node.props.ref.current = {focus() { focused.push(label); }};
        }
      }
      if (node.type === "select") selects.push(node.props);
      if (node.type === "div" && node.props.role === "tablist") tablists.push(node.props);
      if (node.type === "form") forms.push(node.props);
      if (node.type === "textarea") textareas.push(node.props);
      return label;
    }
    async function draw(app) {
      let page;
      for (let i = 0; i < 6; i++) {
        buttons.clear();
        selects.length = 0;
        tablists.length = 0;
        forms.length = 0;
        textareas.length = 0;
        seen = new Set();
        effects = [];
        page = walk(app, "root");
        for (const [key, store] of frames) if (!seen.has(key)) {
          for (const record of store) record?.cleanup?.();
          frames.delete(key);
        }
        for (const effect of effects) effect();
        await new Promise(resolve => setTimeout(resolve, 5));
      }
      return page;
    }
    function click(label) {
      const button = buttons.get(label);
      assert.ok(button && !button.disabled, "click failed for: " + label);
      button.onClick();
    }
    ${scenario}`;
  const child = Bun.spawnSync({
    cmd: [process.execPath, "--eval", script],
    cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 15000,
    stdout: "pipe",
    stderr: "pipe",
  });
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
}

const sampleDetail = parseChannelDetail({
  channel: {
    id: "ch-001",
    name: "ops <script>alert(1)</script>",
    title: "Release <img src=x onerror=alert(1)>",
    state: "open",
    main: "lead-main",
    participantCount: 2,
    messageCount: 3,
    unhandledCount: 1,
    participants: [
      {handle: "lead-main", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null},
      {handle: "worker-a", role: "worker", addedAt: "2026-12-16T10:01:00Z", removedAt: "2026-12-16T11:00:00Z"},
    ],
    createdAt: "2026-12-16T10:00:00Z",
    closedAt: null,
  },
});

const sampleMessages = parseChannelMessages({
  items: [
    {
      seq: 1,
      kind: "report",
      from: "worker-a",
      to: "lead-main",
      ref: "E29-T2",
      body: "# Done\n\n<b>raw html</b> [link](https://evil.test)",
      bodyPath: "/Users/canary/.sorage/vault/channels/1.md",
      bodyPending: false,
      handled: true,
      handledAt: "2026-12-16T10:05:00Z",
      handleNote: "Verified <script>x</script>",
      createdAt: "2026-12-16T10:02:00Z",
    },
    {
      seq: 2,
      kind: "question",
      from: "worker-a",
      to: null,
      ref: null,
      body: null,
      bodyPath: "/Users/canary/.sorage/vault/channels/2.md",
      bodyPending: true,
      handled: false,
      handledAt: null,
      handleNote: null,
      createdAt: "2026-12-16T10:06:00Z",
    },
    {
      seq: 3,
      kind: "relay_request",
      from: "worker-a",
      to: "lead-main",
      ref: null,
      body: null,
      bodyPending: false,
      handled: false,
      handledAt: null,
      handleNote: null,
      createdAt: "2026-12-16T10:07:00Z",
    },
  ],
});

function baseProps(overrides: Partial<ChannelsObservationProps> = {}): ChannelsObservationProps {
  return {
    area: "ready",
    watch: {connection: "live", sawFrame: true, resyncing: false},
    filters: defaultChannelListFilters,
    list: {
      status: "ready",
      items: [{
        id: sampleDetail.id,
        name: sampleDetail.name,
        title: sampleDetail.title,
        state: sampleDetail.state,
        main: sampleDetail.main,
        createdAt: sampleDetail.createdAt,
        closedAt: sampleDetail.closedAt,
      }],
      nextCursor: "ccur-2",
      pages: 0,
      loadingMore: false,
      stale: false,
      observedAt: "2026-12-16T10:10:00Z",
    },
    detail: {
      channelKey: sampleDetail.id,
      status: "ready",
      channel: sampleDetail,
      stale: false,
      refreshing: false,
    },
    messageFilters: {...defaultChannelMessageFilters, all: true},
    messages: {
      status: "ready",
      items: sampleMessages.items,
      loadingMore: false,
      hasMore: true,
      ended: false,
    },
    wide: true,
    onRefresh: () => {},
    onFilterChange: () => {},
    onMore: () => {},
    onSelect: () => {},
    onRefreshDetail: () => {},
    onMessageFilterChange: () => {},
    onMoreMessages: () => {},
    ...overrides,
  };
}

test("ChannelsObservation escapes untrusted HTML, renders bodyPending & null body honestly, strips bodyPath, and renders zero write controls", () => {
  const html = renderToStaticMarkup(<ChannelsObservation {...baseProps()} />);
  expect(html).toContain('data-channels-readonly="true"');
  expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
  expect(html).not.toContain("<script>");
  expect(html).not.toContain("<img ");
  expect(html).not.toContain("<a ");
  expect(html).not.toContain("bodyPath");
  expect(html).not.toContain("canary");
  expect(html).toContain(copy.detail.bodyPending);
  expect(html).toContain('data-channel-body-pending="true"');
  expect(html).toContain('data-channel-body-null="true"');
  expect(html).toContain(copy.detail.emptyBody);
  expect(html).toContain(copy.detail.removedBadge);
  expect(html).toContain(copy.detail.handledBadge);
  expect(html).toContain(copy.detail.unhandledBadge);
  expect(html).toContain(copy.more);
  expect(html).toContain(copy.moreMessages);
  // Strictly read-only: zero forms or textareas.
  expect(html).not.toContain("<form");
  expect(html).not.toContain("<textarea");
});

test("ChannelsObservation renders every REQ-COCKPIT-010 and capability-absent state cleanly", () => {
  const states: ChannelsAreaState[] = [
    "loading", "disabled", "unregistered", "absent", "remoteHidden",
    "unavailable", "denied", "incompatible", "busy",
  ];
  for (const area of states) {
    const html = renderToStaticMarkup(<ChannelsObservation {...baseProps({
      area,
      list: {status: "loading", items: [], nextCursor: null, pages: 0, loadingMore: false, stale: false},
      detail: undefined,
    })} />);
    expect(html).toContain(`data-channels-area="${area}"`);
    expect(html).toContain(copy.state[area]!);
  }
});

test("interactive: HandoffsMemosArea shares ONE single sorage.changes Watch stream across Handoffs<->Channels, listens to domains.channels + resync, supports nextCursor, after continuation, filters, bodyPending, and zero write controls", () => {
  runInteractiveChannels(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createChannelsClient} = await import("./frontend/src/channels-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, channelsCopy, observationCopy} = await import("./frontend/src/i18n/ko.ts");

    const encoder = new TextEncoder();
    let watchController;
    let watchOpens = 0;
    const pushWatch = frame => watchController.enqueue(encoder.encode(JSON.stringify(frame) + "\\n"));
    const calls = [];

    const ch1 = {id: "ch-1", name: "ops", title: "Ops Room", state: "open", main: "lead", createdAt: "2026-12-16T10:00:00Z", closedAt: null};
    const ch2 = {id: "ch-2", name: "archive", title: "Closed Room", state: "closed", main: "lead", createdAt: "2026-12-15T10:00:00Z", closedAt: "2026-12-15T12:00:00Z"};
    let ch1Title = "Ops Room";

    const cockpit = async (method, input) => {
      calls.push({method, input});
      if (method === "Watch") {
        watchOpens++;
        const stream = new ReadableStream({start(c) { watchController = c; }});
        return new Response(stream, {headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({data: {handoffs: [], nextCursor: null}, page: {next_cursor: null}});
        case "channel.list": {
          const q = input.arguments?.query ?? {};
          assert.equal("wait" in q, false);
          assert.equal("timeout" in q, false);
          assert.equal("interval" in q, false);
          if (q.state === "open") {
            return Response.json({data: {items: [{...ch1, title: ch1Title}], nextCursor: null}, page: {next_cursor: null}});
          }
          if (q.cursor === "ccur-2") {
            return Response.json({data: {items: [ch2], nextCursor: null}, page: {next_cursor: null}});
          }
          return Response.json({data: {items: [{...ch1, title: ch1Title}], nextCursor: "ccur-2"}, page: {next_cursor: "ccur-2"}});
        }
        case "channel.get":
          return Response.json({
            data: {
              channel: {
                ...ch1, title: ch1Title,
                participantCount: 2, messageCount: 3, unhandledCount: 2,
                participants: [
                  {handle: "lead", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null},
                  {handle: "worker-1", role: "worker", addedAt: "2026-12-16T10:01:00Z", removedAt: null},
                ],
              },
            },
          });
        case "channel.messages": {
          const q = input.arguments?.query ?? {};
          assert.equal("wait" in q, false);
          assert.equal("timeout" in q, false);
          assert.equal("interval" in q, false);
          assert.equal("cursor" in q, false);
          if (q.all === "true") {
            return Response.json({
              data: {
                items: [
                  {seq: 1, kind: "report", from: "worker-1", to: "lead", ref: "T-1", body: "Handled report", bodyPending: false, handled: true, handledAt: "2026-12-16T10:05:00Z", handleNote: "Done note", createdAt: "2026-12-16T10:02:00Z"},
                  {seq: 2, kind: "question", from: "worker-1", to: null, ref: null, body: null, bodyPending: true, handled: false, handledAt: null, handleNote: null, createdAt: "2026-12-16T10:06:00Z"},
                ],
              },
            });
          }
          // Default all=false: return unhandled message with pending body.
          return Response.json({
            data: {
              items: [
                {seq: 2, kind: "question", from: "worker-1", to: null, ref: null, body: null, bodyPending: true, handled: false, handledAt: null, handleNote: null, createdAt: "2026-12-16T10:06:00Z"},
              ],
            },
          });
        }
        default:
          throw new Error("unexpected op: " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      channels: createChannelsClient(queue),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients});
    let page = await draw(app);
    assert.equal(watchOpens, 1, "expected 1 Watch stream on Handoffs");
    pushWatch({type: "ready", subscription: "sub-shared"});
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-1",
      data: {epoch: "ep-1", marker: "mk-1", domains: {handoffs: "h-1", memos: "m-1", channels: "ch-mk-1"}},
    });
    page = await draw(app);

    // Switch to Channels tab -> MUST reuse the SAME single Watch stream (watchOpens still 1)!
    click(handoffsCopy.tabs.channels);
    page = await draw(app);
    assert.equal(watchOpens, 1, "switching Handoffs->Channels MUST NOT open a second Watch stream");
    assert.ok(page.includes("ops"));
    assert.ok(page.includes("Ops Room"));
    assert.equal(forms.length, 0, "Channels view must have ZERO forms");
    assert.equal(textareas.length, 0, "Channels view must have ZERO textareas");

    // Non-channels domain change (handoffs/memos) must NOT trigger channel.list!
    const chCallsBefore = calls.filter(c => c.input?.operation === "channel.list").length;
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-2",
      data: {epoch: "ep-1", marker: "mk-2", domains: {handoffs: "h-2", memos: "m-2", channels: "ch-mk-1"}},
    });
    page = await draw(app);
    assert.equal(calls.filter(c => c.input?.operation === "channel.list").length, chCallsBefore);

    // domains.channels change refreshes default list automatically!
    ch1Title = "Ops Room Updated";
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-3",
      data: {epoch: "ep-1", marker: "mk-3", domains: {handoffs: "h-2", memos: "m-2", channels: "ch-mk-2"}},
    });
    page = await draw(app);
    assert.ok(page.includes("Ops Room Updated"));

    // Select channel while on default view (pages=0) -> detail + default all=false messages + bodyPending!
    const opsBtn = [...buttons.entries()].find(([label]) => label.includes("ops"));
    assert.ok(opsBtn);
    opsBtn[1].onClick();
    page = await draw(app);
    assert.ok(page.includes("lead"));
    assert.ok(page.includes("worker-1"));
    assert.ok(page.includes(channelsCopy.detail.bodyPending));
    assert.equal(page.includes(channelsCopy.detail.staleNotice), false, "fresh detail must not be stale before resync");
    const defaultMsgCall = calls.filter(c => c.input?.operation === "channel.messages").at(-1);
    assert.equal("all" in defaultMsgCall.input.arguments.query, false, "default channel.messages must preserve all=false");

    // Resync Watch frame + epoch rotation (ep-1 -> ep-2, keeping domains.channels unchanged):
    // MUST automatically re-fetch channel.list on default view AND mark the open detail stale!
    const chListBeforeResync = calls.filter(c => c.input?.operation === "channel.list").length;
    pushWatch({type: "resync", tool: "sorage"});
    page = await draw(app);
    assert.ok(page.includes(observationCopy.resyncing), "resync frame must surface resyncing banner");

    ch1Title = "Ops Room Resynced";
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-resync",
      data: {epoch: "ep-2", marker: "mk-resync", domains: {handoffs: "h-2", memos: "m-2", channels: "ch-mk-2"}},
    });
    page = await draw(app);
    assert.ok(
      calls.filter(c => c.input?.operation === "channel.list").length > chListBeforeResync,
      "resync + epoch rotation must automatically re-fetch channel.list",
    );
    assert.ok(page.includes("Ops Room Resynced"), "re-fetched channel.list title must render");
    assert.ok(page.includes(channelsCopy.detail.staleNotice), "open channel detail must be marked stale on resync + epoch rotation");

    // Load page 2 via nextCursor ("더 보기"), then deliver domains.channels bump -> non-clobbering newUpdates notice!
    click(channelsCopy.more);
    page = await draw(app);
    assert.ok(page.includes("archive"));
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-4",
      data: {epoch: "ep-2", marker: "mk-4", domains: {handoffs: "h-2", memos: "m-2", channels: "ch-mk-3"}},
    });
    page = await draw(app);
    assert.ok(page.includes("archive"), "paginated rows must not be clobbered");
    assert.ok(page.includes(channelsCopy.notices.newUpdates));

    // Toggle message scope select to "all" -> sends all="true" and renders handled message + handleNote!
    const scopeSelect = selects.find(s => s.value === "unhandled");
    assert.ok(scopeSelect);
    scopeSelect.onChange({target: {value: "all"}});
    page = await draw(app);
    assert.ok(page.includes("Handled report"));
    assert.ok(page.includes("Done note"));

    // Switch back to Handoffs tab -> STILL strictly 1 Watch stream total!
    click(handoffsCopy.tabs.handoffs);
    page = await draw(app);
    assert.equal(watchOpens, 1, "switching Channels->Handoffs MUST NOT open a second Watch stream");

    watchController.close();
    await draw(null);
  `);
});

test("interactive: channel.messages integer after sequence continuation, mobile focus restore, roving 3-tab keyboard, and missing channels.read capability fail-closed", () => {
  runInteractiveChannels(`
    const {ChannelsView} = await import("./frontend/src/channels-view.tsx");
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createChannelsClient} = await import("./frontend/src/channels-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, channelsCopy, observationCopy} = await import("./frontend/src/i18n/ko.ts");

    const msgQueries = [];
    let denyChannels = false;
    const cockpit = async (method, input) => {
      if (method === "Watch") return new Response(new ReadableStream(), {headers: {"Content-Type": "application/x-ndjson"}});
      if (method === "Focus") return new Response(null, {status: 204});
      if (input.operation === "project.list") return Response.json({data: []});
      if (input.operation === "handoff.list") return Response.json({data: {handoffs: [], nextCursor: null}, page: {next_cursor: null}});
      if (input.operation === "memo.list") return Response.json({data: {items: [], nextCursor: null}, page: {next_cursor: null}});
      if (denyChannels && input.operation.startsWith("channel.")) {
        return Response.json({code: "denied", class: "denied"}, {status: 403});
      }
      if (input.operation === "channel.list") {
        return Response.json({
          data: {items: [{id: "ch-1", name: "mobile-room", title: null, state: "open", main: "lead", createdAt: "2026-12-16T10:00:00Z", closedAt: null}], nextCursor: null},
          page: {next_cursor: null},
        });
      }
      if (input.operation === "channel.get") {
        return Response.json({
          data: {
            channel: {
              id: "ch-1", name: "mobile-room", title: null, state: "open", main: "lead",
              participantCount: 1, messageCount: 3, unhandledCount: 3,
              participants: [{handle: "lead", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null}],
              createdAt: "2026-12-16T10:00:00Z", closedAt: null,
            },
          },
        });
      }
      if (input.operation === "channel.messages") {
        const q = input.arguments?.query ?? {};
        msgQueries.push(q);
        if (!q.after) {
          return Response.json({
            data: {
              items: [
                {seq: 1, kind: "report", from: "lead", to: null, ref: null, body: "Msg 1", bodyPending: false, handled: false, handledAt: null, handleNote: null, createdAt: "2026-12-16T10:01:00Z"},
                {seq: 2, kind: "report", from: "lead", to: null, ref: null, body: "Msg 2", bodyPending: false, handled: false, handledAt: null, handleNote: null, createdAt: "2026-12-16T10:02:00Z"},
              ],
            },
          });
        }
        assert.equal(q.after, "2");
        return Response.json({
          data: {
            items: [
              {seq: 3, kind: "report", from: "lead", to: null, ref: null, body: "Msg 3", bodyPending: false, handled: false, handledAt: null, handleNote: null, createdAt: "2026-12-16T10:03:00Z"},
            ],
          },
        });
      }
      throw new Error("unexpected op: " + input.operation);
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      channels: createChannelsClient(queue),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    // 1. Mobile (narrow) view: select channel -> hides list, loads 2 messages (limit=2), clicks "다음 메시지 더 보기" -> sends after="2", loads Msg 3, then close restores focus!
    const chApp = react.createElement(ChannelsView, {clients, messagePageLimit: 2});
    let page = await draw(chApp);
    assert.ok(page.includes("mobile-room"));
    const rowBtn = [...buttons.entries()].find(([label]) => label.includes("mobile-room"));
    assert.ok(rowBtn);
    rowBtn[1].onClick();
    page = await draw(chApp);
    assert.ok(page.includes("Msg 1"));
    assert.ok(page.includes("Msg 2"));
    assert.ok(buttons.has(channelsCopy.moreMessages));
    click(channelsCopy.moreMessages);
    page = await draw(chApp);
    assert.ok(page.includes("Msg 3"));
    assert.ok(page.includes(channelsCopy.detail.messagesEnd));
    assert.equal(msgQueries.length, 2);
    assert.equal(msgQueries[0].after, undefined);
    assert.equal(msgQueries[1].after, "2");

    // Mobile close restores focus to the selected channel row button.
    focused.length = 0;
    click(channelsCopy.closeDetail);
    page = await draw(chApp);
    assert.ok(focused.some(label => label.includes("mobile-room")), "mobile close must restore focus to channel row");
    await draw(null);

    // 2. Roving 3-tab keyboard navigation + missing channels.read capability (403 denied).
    denyChannels = true;
    const areaApp = react.createElement(HandoffsMemosArea, {clients});
    page = await draw(areaApp);
    assert.equal(tablists.length, 1);
    tablists[0].onKeyDown({key: "End", preventDefault() {}});
    page = await draw(areaApp);
    assert.ok(page.includes(channelsCopy.state.denied), "missing channels.read capability must display denied state");
    tablists[0].onKeyDown({key: "Home", preventDefault() {}});
    page = await draw(areaApp);
    assert.ok(page.includes(handoffsCopy.title));
    await draw(null);
  `, {wide: false});
});

test("interactive: handoff.list 403 denied does not block Channels when Watch stream is live and channel.list succeeds", () => {
  runInteractiveChannels(`
    const {HandoffsMemosArea} = await import("./frontend/src/handoffs-view.tsx");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {createMemosClient} = await import("./frontend/src/memos-client.ts");
    const {createChannelsClient} = await import("./frontend/src/channels-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {handoffsCopy, channelsCopy} = await import("./frontend/src/i18n/ko.ts");

    const encoder = new TextEncoder();
    let watchController;
    const pushWatch = frame => watchController.enqueue(encoder.encode(JSON.stringify(frame) + "\\n"));

    const cockpit = async (method, input) => {
      if (method === "Watch") {
        const stream = new ReadableStream({start(c) { watchController = c; }});
        return new Response(stream, {headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "project.list":
          return Response.json({data: []});
        case "handoff.list":
          return Response.json({code: "denied", class: "denied"}, {status: 403});
        case "channel.list":
          return Response.json({
            data: {
              items: [{
                id: "ch-open",
                name: "ops-channel",
                title: "Usable Despite Handoff Denial",
                state: "open",
                main: "lead",
                createdAt: "2026-12-16T10:00:00Z",
                closedAt: null,
              }],
              nextCursor: null,
            },
            page: {next_cursor: null},
          });
        default:
          throw new Error("unexpected op: " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      memos: createMemosClient(queue, cockpit),
      channels: createChannelsClient(queue),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const app = react.createElement(HandoffsMemosArea, {clients});
    let page = await draw(app);
    pushWatch({type: "ready", subscription: "sub-b1"});
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-1",
      data: {epoch: "ep-1", marker: "mk-1", domains: {handoffs: "h-1", memos: "m-1", channels: "ch-1"}},
    });
    page = await draw(app);
    // Handoffs tab itself reflects the 403 denied handoff.list response.
    assert.ok(page.includes(handoffsCopy.state.denied), "Handoffs should show denied when handoff.list returns 403");

    // Switching to Channels MUST remain usable and render channels normally (never blocked by handoff.list 403).
    click(handoffsCopy.tabs.channels);
    page = await draw(app);
    assert.equal(page.includes(channelsCopy.state.denied), false, "Channels must NOT inherit handoff.list 403 denied");
    assert.ok(page.includes("ops-channel"), "Channels must render channel list normally");
    assert.ok(page.includes("Usable Despite Handoff Denial"), "Channels must render channel title normally");

    watchController.close();
    await draw(null);
  `);
});

test("interactive: E29-T2-R2 preserves detail stale on mid-flight Watch bump and auto-refreshes open unavailable Channel detail on recovery", () => {
  runInteractiveChannels(`
    const {ChannelsView} = await import("./frontend/src/channels-view.tsx");
    const {createChannelsClient} = await import("./frontend/src/channels-client.ts");
    const {createCockpitInvokeQueue} = await import("./frontend/src/cockpit-invoke-queue.ts");
    const {HandoffsWatch} = await import("./frontend/src/handoffs-watch.ts");
    const {createHandoffsClient} = await import("./frontend/src/handoffs-client.ts");
    const {channelsCopy} = await import("./frontend/src/i18n/ko.ts");

    const encoder = new TextEncoder();
    let watchController;
    const pushWatch = frame => watchController.enqueue(encoder.encode(JSON.stringify(frame) + "\\n"));

    let holdFirstDetail = true;
    const delayedDetail = Promise.withResolvers();
    let detailTitle = "Ops v1";
    let detailCalls = 0;

    const cockpit = async (method, input) => {
      if (method === "Watch") {
        const stream = new ReadableStream({start(c) { watchController = c; }});
        return new Response(stream, {headers: {"Content-Type": "application/x-ndjson"}});
      }
      if (method === "Focus") return new Response(null, {status: 204});
      switch (input.operation) {
        case "channel.list":
          return Response.json({
            data: {
              items: [{
                id: "ch-1",
                name: "ops",
                title: detailTitle,
                state: "open",
                main: "lead",
                createdAt: "2026-12-16T10:00:00Z",
                closedAt: null,
              }],
              nextCursor: null,
            },
            page: {next_cursor: null},
          });
        case "channel.get":
          detailCalls++;
          if (holdFirstDetail) {
            holdFirstDetail = false;
            return delayedDetail.promise;
          }
          return Response.json({
            data: {
              channel: {
                id: "ch-1",
                name: "ops",
                title: detailTitle,
                state: "open",
                main: "lead",
                participantCount: 1,
                messageCount: 1,
                unhandledCount: 1,
                participants: [{handle: "lead", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null}],
                createdAt: "2026-12-16T10:00:00Z",
                closedAt: null,
              },
            },
          });
        case "channel.messages":
          return Response.json({
            data: {
              items: [{
                seq: 1,
                kind: "report",
                from: "lead",
                to: null,
                ref: null,
                body: "Status " + detailTitle,
                bodyPending: false,
                handled: false,
                handledAt: null,
                handleNote: null,
                createdAt: "2026-12-16T10:01:00Z",
              }],
            },
          });
        default:
          throw new Error("unexpected op: " + input.operation);
      }
    };

    const queue = createCockpitInvokeQueue(cockpit);
    const clients = {
      cockpitQueue: queue,
      handoffs: createHandoffsClient(queue, cockpit),
      channels: createChannelsClient(queue),
      settings: {async listTools() { return {tools: [{toolId: "sorage", health: "compatible"}]}; }},
    };

    const watch = new HandoffsWatch({
      client: clients.handoffs,
      queue,
      handoffsActive: false,
      focus: () => "focused",
      checkHealth: () => {},
      update: () => {},
    });
    watch.setHealth("usable", 1);

    let health = "usable";
    const render = () => draw(react.createElement(ChannelsView, {
      clients,
      sharedWatch: watch,
      sharedHealth: health,
      sharedCheckHealth: () => {},
    }));

    let page = await render();
    pushWatch({type: "ready", subscription: "sub-ch-r2"});
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-1",
      data: {epoch: "ep-1", marker: "mk-1", domains: {handoffs: "h-1", memos: "m-1", channels: "ch-1"}},
    });
    page = await render();

    // 1. Select channel while channel.get stays in flight, then bump domains.channels mid-flight.
    const opsBtn = [...buttons.entries()].find(([label]) => label.includes("ops"));
    assert.ok(opsBtn);
    opsBtn[1].onClick();
    page = await render();

    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-2",
      data: {epoch: "ep-1", marker: "mk-2", domains: {handoffs: "h-1", memos: "m-1", channels: "ch-2"}},
    });
    page = await render();

    // Delayed channel.get resolves with stale v1 -> MUST preserve stale notice!
    delayedDetail.resolve(Response.json({
      data: {
        channel: {
          id: "ch-1",
          name: "ops",
          title: "Ops v1",
          state: "open",
          main: "lead",
          participantCount: 1,
          messageCount: 1,
          unhandledCount: 1,
          participants: [{handle: "lead", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null}],
          createdAt: "2026-12-16T10:00:00Z",
          closedAt: null,
        },
      },
    }));
    page = await render();
    assert.ok(page.includes(channelsCopy.detail.staleNotice), "late loadDetail must preserve stale: true after mid-flight Watch bump");

    // 2. Drop Sorage to unavailable while detail is open, then recover -> detail MUST auto-refresh!
    health = "unavailable";
    watch.setHealth("unavailable", 2);
    page = await render();

    detailTitle = "Ops Recovered v2";
    const detailCallsBeforeRecovery = detailCalls;
    health = "usable";
    watch.setHealth("usable", 3);
    page = await render();
    pushWatch({type: "ready", subscription: "sub-ch-r2-2"});
    pushWatch({
      type: "snapshot",
      tool: "sorage",
      source: "sorage.changes",
      cursor: "c-3",
      data: {epoch: "ep-2", marker: "mk-3", domains: {handoffs: "h-1", memos: "m-1", channels: "ch-3"}},
    });
    page = await render();
    assert.ok(detailCalls > detailCallsBeforeRecovery, "open unavailable Channel detail must auto-refresh on Sorage recovery");
    assert.ok(page.includes("Ops Recovered v2"), "recovered Channel detail title must render");
    assert.ok(page.includes("Status Ops Recovered v2"), "recovered Channel messages must render");

    watch.dispose();
    await draw(null);
  `);
});

test("source guard: zero unsafe HTML sinks, zero browser storage, zero direct fetch/Watch, and zero Channel write/wait/ack routes in channels-*.ts(x)", () => {
  const dir = import.meta.dir;
  const files = readdirSync(dir).filter(name => /^channels-.*\.(?:ts|tsx)$/.test(name) && !name.includes(".test."));
  expect(files.sort()).toEqual(["channels-client.ts", "channels-model.ts", "channels-view.tsx"]);

  const banned = [
    /\bdangerouslySetInnerHTML\b/,
    /\binnerHTML\b/,
    /<\s*iframe\b/i,
    /\bsrcdoc\b/i,
    /\blocalStorage\b/,
    /\bsessionStorage\b/,
    /\bindexedDB\b/,
    /\bfetch\s*\(/,
    /request\s*\(\s*["']Watch["']/,
    /\bchannel\.create\b/,
    /\bchannel\.add\b/,
    /\bchannel\.remove\b/,
    /\bchannel\.post\b/,
    /\bchannel\.ack\b/,
    /\bchannel\.close\b/,
    /\bdiagnostics\.get\b/,
    /\bbodyPath\b/,
  ];

  for (const file of files) {
    const src = readFileSync(join(dir, file), "utf8");
    for (const pattern of banned) {
      // Allow comments explaining why bodyPath is omitted in channels-model.ts
      const stripped = src.replace(/\/\/[^\n]*/g, "");
      expect(pattern.test(stripped), `${file} matched banned pattern ${pattern}`).toBe(false);
    }
  }
});
