import {expect, test} from "bun:test";
import {InvokeQueueFull, type CockpitInvokeQueue, type InvokeClass} from "./cockpit-invoke-queue";
import {buildChannelListQuery, buildChannelMessagesQuery, createChannelsClient} from "./channels-client";
import {
  composeChannelsArea,
  defaultChannelListFilters,
  defaultChannelMessageFilters,
  parseChannelDetail,
  parseChannelList,
  parseChannelMessages,
} from "./channels-model";

type Recorded = {cls: InvokeClass; input: Record<string, unknown>};

function stubQueue(handler: (cls: InvokeClass, input: Record<string, unknown>, signal: AbortSignal) => Promise<Response> | Response) {
  const calls: Recorded[] = [];
  const queue: CockpitInvokeQueue = {
    async invoke(cls, input, signal) {
      signal.throwIfAborted();
      calls.push({cls, input: input as Record<string, unknown>});
      return handler(cls, input as Record<string, unknown>, signal);
    },
    watchOpened: () => () => {},
    stats: () => ({inFlight: 0, maxInFlight: 0, queued: 0, budgetRetries: 0}),
  };
  return {calls, queue};
}

test("buildChannelListQuery and buildChannelMessagesQuery stay strictly within OpenAPI allowlists (no wait/timeout/interval/asUser)", () => {
  expect(buildChannelListQuery(defaultChannelListFilters)).toEqual({limit: "50"});
  expect(buildChannelListQuery({state: "open"}, "cur-2", 25)).toEqual({
    limit: "25",
    state: "open",
    cursor: "cur-2",
  });
  expect(buildChannelListQuery({state: "closed"})).toEqual({
    limit: "50",
    state: "closed",
  });

  // Default all=false omits all so Sorage's all=false default applies; explicit all=true sets all="true".
  const defaultMsgQ = buildChannelMessagesQuery(defaultChannelMessageFilters);
  expect(defaultMsgQ).toEqual({limit: "50"});
  expect("all" in defaultMsgQ).toBe(false);
  expect("wait" in defaultMsgQ).toBe(false);
  expect("timeout" in defaultMsgQ).toBe(false);
  expect("interval" in defaultMsgQ).toBe(false);
  expect("cursor" in defaultMsgQ).toBe(false);
  expect("asUser" in defaultMsgQ).toBe(false);

  const fullMsgQ = buildChannelMessagesQuery(
    {all: true, kind: "question", from: "worker-1"},
    {after: 12, limit: 20},
  );
  expect(fullMsgQ).toEqual({
    limit: "20",
    all: "true",
    after: "12",
    from: "worker-1",
    kind: "question",
  });
});

test("parseChannelList, parseChannelDetail, and parseChannelMessages strip bodyPath and preserve bodyPending/null body", () => {
  const list = parseChannelList({
    items: [
      {
        id: "ch-1",
        name: "ops",
        title: null,
        state: "open",
        main: "lead",
        createdAt: "2026-12-16T10:00:00Z",
        closedAt: null,
      },
    ],
    nextCursor: "cur-data",
  }, "cur-page");
  expect(list.items).toHaveLength(1);
  expect(list.nextCursor).toBe("cur-page");

  const detail = parseChannelDetail({
    channel: {
      id: "ch-1",
      name: "ops",
      title: "Ops Coordination",
      state: "open",
      main: "lead",
      participantCount: 2,
      messageCount: 3,
      unhandledCount: 1,
      participants: [
        {handle: "lead", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null},
        {handle: "worker-1", role: "worker", addedAt: "2026-12-16T10:01:00Z", removedAt: "2026-12-16T11:00:00Z"},
      ],
      createdAt: "2026-12-16T10:00:00Z",
      closedAt: null,
    },
  });
  expect(detail.participants).toHaveLength(2);
  expect(detail.participants[1]?.removedAt).toBe("2026-12-16T11:00:00Z");

  const msgs = parseChannelMessages({
    items: [
      {
        seq: 1,
        kind: "report",
        from: "worker-1",
        to: "lead",
        ref: "E29-T2",
        body: "All checks green",
        bodyPath: "/Users/canary/.sorage/vault/channels/1.md",
        bodyPending: false,
        handled: true,
        handledAt: "2026-12-16T10:05:00Z",
        handleNote: "Acked",
        createdAt: "2026-12-16T10:02:00Z",
      },
      {
        seq: 2,
        kind: "question",
        from: "worker-1",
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
    ],
  });
  expect(msgs.items).toHaveLength(2);
  expect("bodyPath" in (msgs.items[0] as Record<string, unknown>)).toBe(false);
  expect("bodyPath" in (msgs.items[1] as Record<string, unknown>)).toBe(false);
  expect(msgs.items[1]?.body).toBeNull();
  expect(msgs.items[1]?.bodyPending).toBe(true);
});

test("createChannelsClient invokes read-only channel ops, classifies capabilities/errors, and supports after sequence continuation", async () => {
  const {calls, queue} = stubQueue((_cls, input) => {
    const op = input.operation as string;
    if (op === "channel.list") {
      const q = (input.arguments as {query: Record<string, string>}).query;
      if (q.cursor === "bad-cursor") {
        return Response.json({code: "CURSOR_INVALID", class: "refresh"}, {status: 422});
      }
      if (q.state === "closed") {
        return Response.json({code: "denied", class: "denied"}, {status: 403});
      }
      return Response.json({
        data: {
          items: [{id: "ch-1", name: "ops", title: "Ops", state: "open", main: "lead", createdAt: "2026-12-16T10:00:00Z", closedAt: null}],
          nextCursor: "ccur-2",
        },
        page: {next_cursor: "ccur-2"},
      });
    }
    if (op === "channel.get") {
      const ch = (input.arguments as {params: {channel: string}}).params.channel;
      if (ch === "missing") {
        return Response.json({code: "CHN_NOT_FOUND", class: "target_missing"}, {status: 404});
      }
      return Response.json({
        data: {
          channel: {
            id: "ch-1", name: "ops", title: "Ops", state: "open", main: "lead",
            participantCount: 1, messageCount: 2, unhandledCount: 1,
            participants: [{handle: "lead", role: "main", addedAt: "2026-12-16T10:00:00Z", removedAt: null}],
            createdAt: "2026-12-16T10:00:00Z", closedAt: null,
          },
        },
      });
    }
    if (op === "channel.messages") {
      const q = (input.arguments as {query: Record<string, string>}).query;
      if (q.from === "bad") {
        return Response.json({code: "CHN_INVALID_INPUT", class: "fix_request"}, {status: 422});
      }
      return Response.json({
        data: {
          items: [{
            seq: q.after ? Number(q.after) + 1 : 1,
            kind: "report",
            from: "lead",
            to: null,
            ref: null,
            body: "Hello",
            bodyPending: false,
            handled: false,
            handledAt: null,
            handleNote: null,
            createdAt: "2026-12-16T10:02:00Z",
          }],
        },
      });
    }
    throw new Error(`unexpected op ${op}`);
  });

  const client = createChannelsClient(queue);
  const sig = new AbortController().signal;

  const listOk = await client.listChannels(defaultChannelListFilters, sig);
  expect(listOk.ok).toBe(true);
  if (listOk.ok) {
    expect(listOk.value.nextCursor).toBe("ccur-2");
    expect(listOk.value.items[0]?.name).toBe("ops");
  }

  const cursorBad = await client.listChannels(defaultChannelListFilters, sig, "bad-cursor");
  expect(cursorBad).toMatchObject({ok: false, failure: "cursorInvalid", code: "CURSOR_INVALID", status: 422});
  if (!cursorBad.ok) expect(cursorBad.errorMeta).toMatchObject({operation: "sorage.channel.list", status: 422, code: "CURSOR_INVALID", source: "api"});

  const capMissing = await client.listChannels({state: "closed"}, sig);
  expect(capMissing).toMatchObject({ok: false, failure: "denied", code: "denied", status: 403});

  const detailMissing = await client.getChannel("missing", sig);
  expect(detailMissing).toMatchObject({ok: false, failure: "targetMissing", code: "CHN_NOT_FOUND", status: 404});

  const detailOk = await client.getChannel("ch-1", sig);
  expect(detailOk.ok).toBe(true);

  const msgs1 = await client.listMessages("ch-1", defaultChannelMessageFilters, sig, {limit: 1});
  expect(msgs1.ok).toBe(true);
  if (msgs1.ok) expect(msgs1.value.items[0]?.seq).toBe(1);

  const msgs2 = await client.listMessages("ch-1", {all: true, kind: "", from: ""}, sig, {after: 1, limit: 1});
  expect(msgs2.ok).toBe(true);
  if (msgs2.ok) expect(msgs2.value.items[0]?.seq).toBe(2);

  const badFrom = await client.listMessages("ch-1", {all: false, kind: "", from: "bad"}, sig);
  expect(badFrom).toMatchObject({ok: false, failure: "fixRequest", code: "CHN_INVALID_INPUT", status: 422});

  // Verify queue classes: initial list is "list", cursor page is "backfill", initial messages is "inspect", after page is "backfill".
  expect(calls.map(c => [c.cls, c.input.operation])).toEqual([
    ["list", "channel.list"],
    ["backfill", "channel.list"],
    ["list", "channel.list"],
    ["inspect", "channel.get"],
    ["inspect", "channel.get"],
    ["inspect", "channel.messages"],
    ["backfill", "channel.messages"],
    ["inspect", "channel.messages"],
  ]);
});

test("createChannelsClient maps malformed payloads to incompatible and InvokeQueueFull to busy", async () => {
  const badQueue = stubQueue(() => Response.json({data: {items: [{seq: 0}]}}));
  const badClient = createChannelsClient(badQueue.queue);
  const badRes = await badClient.listMessages("ch-1", defaultChannelMessageFilters, new AbortController().signal);
  expect(badRes).toMatchObject({ok: false, failure: "incompatible", code: "invalid_tool_response", status: 200});

  const fullQueue = stubQueue(() => { throw new InvokeQueueFull(); });
  const fullClient = createChannelsClient(fullQueue.queue);
  const fullRes = await fullClient.listChannels(defaultChannelListFilters, new AbortController().signal);
  expect(fullRes).toMatchObject({ok: false, failure: "busy", code: "", status: 0});
});

test("composeChannelsArea maps every REQ-COCKPIT-010 and capability-denied state honestly", () => {
  expect(composeChannelsArea("loading", "idle", undefined, "loading")).toBe("loading");
  expect(composeChannelsArea("disabled", "idle", undefined, "loading")).toBe("disabled");
  expect(composeChannelsArea("unregistered", "idle", undefined, "loading")).toBe("unregistered");
  expect(composeChannelsArea("absent", "idle", undefined, "loading")).toBe("absent");
  expect(composeChannelsArea("remoteHidden", "idle", undefined, "loading")).toBe("remoteHidden");
  expect(composeChannelsArea("unavailable", "idle", undefined, "loading")).toBe("unavailable");
  expect(composeChannelsArea("incompatible", "idle", undefined, "loading")).toBe("incompatible");
  expect(composeChannelsArea("usable", "live", undefined, "denied")).toBe("denied");
  expect(composeChannelsArea("usable", "busy", undefined, "ready")).toBe("busy");
  expect(composeChannelsArea("usable", "live", undefined, "ready")).toBe("ready");
});
