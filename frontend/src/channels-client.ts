import {InvokeQueueFull, type CockpitInvokeQueue} from "./cockpit-invoke-queue";
import {extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {classifySorageFailure, type HandoffFailureKind} from "./handoffs-client";
import {object} from "./platform/library-transport";
import {
  ChannelShapeError,
  DEFAULT_CHANNEL_MESSAGE_LIMIT,
  DEFAULT_CHANNEL_PAGE_LIMIT,
  parseChannelDetail,
  parseChannelList,
  parseChannelMessages,
  type ChannelDetail,
  type ChannelListFilters,
  type ChannelListPage,
  type ChannelMessageFilters,
  type ChannelMessagesPage,
} from "./channels-model";

export type ChannelFailureKind = HandoffFailureKind;

export type ChannelOutcome<T> =
  | {ok: true; value: T}
  | {ok: false; failure: ChannelFailureKind; code: string; status: number; errorMeta?: ObservedErrorMetadata | undefined};

function pageNextCursor(body: Record<string, unknown> | undefined): string | null | undefined {
  const page = object(body?.page);
  if (!page || !("next_cursor" in page)) return undefined;
  const cursor = page.next_cursor;
  if (cursor === null) return null;
  if (typeof cursor === "string") return cursor;
  throw new ChannelShapeError("page.next_cursor");
}

async function settleJSON<T>(
  pending: Promise<Response>,
  parse: (data: unknown, body: Record<string, unknown> | undefined) => T,
  signal: AbortSignal,
  operation: string,
): Promise<ChannelOutcome<T>> {
  let reply: Response;
  try {
    reply = await pending;
  } catch (error) {
    if (signal.aborted) throw error;
    return {
      ok: false,
      failure: error instanceof InvokeQueueFull ? "busy" : "unavailable",
      code: "",
      status: 0,
      errorMeta: {operation, code: error instanceof InvokeQueueFull ? "busy" : "unavailable", source: "client"},
    };
  }
  const body = object(await reply.json().catch(() => null));
  signal.throwIfAborted();
  if (!reply.ok) {
    return {
      ok: false,
      ...classifySorageFailure(reply.status, body),
      errorMeta: extractResponseErrorMetadata(reply, operation, body),
    };
  }
  if (!body || !("data" in body)) {
    return {
      ok: false,
      failure: "incompatible",
      code: "invalid_tool_response",
      status: reply.status,
      errorMeta: {...extractResponseErrorMetadata(reply, operation, body), code: "invalid_tool_response"},
    };
  }
  try {
    return {ok: true, value: parse(body.data, body)};
  } catch (error) {
    if (error instanceof ChannelShapeError) {
      return {
        ok: false,
        failure: "incompatible",
        code: "invalid_tool_response",
        status: reply.status,
        errorMeta: {...extractResponseErrorMetadata(reply, operation, body), code: "invalid_tool_response"},
      };
    }
    throw error;
  }
}

export function buildChannelListQuery(
  filters: ChannelListFilters,
  cursor?: string,
  limit = DEFAULT_CHANNEL_PAGE_LIMIT,
): Record<string, string> {
  const query: Record<string, string> = {limit: String(limit)};
  if (filters.state && filters.state !== "all") {
    query.state = filters.state;
  }
  if (cursor) {
    query.cursor = cursor;
  }
  return query;
}

export function buildChannelMessagesQuery(
  filters: ChannelMessageFilters,
  options: {after?: number; limit?: number} = {},
): Record<string, string> {
  const limit = options.limit ?? DEFAULT_CHANNEL_MESSAGE_LIMIT;
  const query: Record<string, string> = {limit: String(limit)};
  // Preserve Sorage's all=false default (unhandled oldest first) vs explicit all=true.
  if (filters.all) {
    query.all = "true";
  }
  if (options.after !== undefined && Number.isSafeInteger(options.after) && options.after >= 0) {
    query.after = String(options.after);
  }
  if (filters.from) {
    query.from = filters.from;
  }
  if (filters.kind) {
    query.kind = filters.kind;
  }
  return query;
}

export function createChannelsClient(queue: CockpitInvokeQueue) {
  return {
    listChannels(
      filters: ChannelListFilters,
      signal: AbortSignal,
      cursor?: string,
      limit = DEFAULT_CHANNEL_PAGE_LIMIT,
    ): Promise<ChannelOutcome<ChannelListPage>> {
      const query = buildChannelListQuery(filters, cursor, limit);
      return settleJSON(
        queue.invoke(cursor ? "backfill" : "list", {tool: "sorage", operation: "channel.list", arguments: {query}}, signal),
        (data, body) => parseChannelList(data, pageNextCursor(body)),
        signal,
        "sorage.channel.list",
      );
    },

    getChannel(channel: string, signal: AbortSignal): Promise<ChannelOutcome<ChannelDetail>> {
      return settleJSON(
        queue.invoke("inspect", {tool: "sorage", operation: "channel.get", arguments: {params: {channel}}}, signal),
        data => parseChannelDetail(data),
        signal,
        "sorage.channel.get",
      );
    },

    listMessages(
      channel: string,
      filters: ChannelMessageFilters,
      signal: AbortSignal,
      options: {after?: number; limit?: number} = {},
    ): Promise<ChannelOutcome<ChannelMessagesPage>> {
      const query = buildChannelMessagesQuery(filters, options);
      return settleJSON(
        queue.invoke(
          options.after !== undefined ? "backfill" : "inspect",
          {tool: "sorage", operation: "channel.messages", arguments: {params: {channel}, query}},
          signal,
        ),
        data => parseChannelMessages(data),
        signal,
        "sorage.channel.messages",
      );
    },
  };
}

export type ChannelsClient = ReturnType<typeof createChannelsClient>;
