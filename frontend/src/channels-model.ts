import {object} from "./platform/library-transport";
import type {HandoffsAreaState, HandoffsConnection} from "./handoffs-model";
import type {ToolHealthState} from "./tool-health";

export class ChannelShapeError extends Error {
  constructor(field: string) {
    super(`invalid channel payload: ${field}`);
  }
}

export const CHANNEL_FILTER_STATES = ["all", "open", "closed"] as const;
export type ChannelFilterState = (typeof CHANNEL_FILTER_STATES)[number];
export type ChannelState = "open" | "closed";

export const CHANNEL_MESSAGE_KINDS = ["report", "question", "relay_request"] as const;
export type ChannelMessageKind = (typeof CHANNEL_MESSAGE_KINDS)[number];
export type ChannelMessageKindFilter = "" | ChannelMessageKind;

export const DEFAULT_CHANNEL_PAGE_LIMIT = 50;
export const DEFAULT_CHANNEL_MESSAGE_LIMIT = 50;

export type ChannelSummary = {
  id: string;
  name: string;
  title: string | null;
  state: ChannelState;
  main: string;
  createdAt: string | null;
  closedAt: string | null;
};

export type ChannelListPage = {
  items: ChannelSummary[];
  nextCursor: string | null;
};

export type ChannelParticipant = {
  handle: string;
  role: string;
  addedAt: string | null;
  removedAt: string | null;
};

export type ChannelDetail = {
  id: string;
  name: string;
  title: string | null;
  state: ChannelState;
  main: string;
  participantCount: number;
  messageCount: number;
  unhandledCount: number;
  participants: ChannelParticipant[];
  createdAt: string | null;
  closedAt: string | null;
};

export type ChannelMessage = {
  seq: number;
  kind: string;
  from: string;
  to: string | null;
  ref: string | null;
  body: string | null;
  bodyPending: boolean;
  handled: boolean;
  handledAt: string | null;
  handleNote: string | null;
  createdAt: string | null;
};

export type ChannelMessagesPage = {
  items: ChannelMessage[];
};

export type ChannelListFilters = {
  state: ChannelFilterState;
};

export const defaultChannelListFilters: ChannelListFilters = {
  state: "all",
};

export function isDefaultChannelListFilters(filters: ChannelListFilters): boolean {
  return filters.state === "all";
}

export type ChannelMessageFilters = {
  all: boolean;
  kind: ChannelMessageKindFilter;
  from: string;
};

export const defaultChannelMessageFilters: ChannelMessageFilters = {
  all: false,
  kind: "",
  from: "",
};

export type ChannelsAreaState = HandoffsAreaState;

function reqString(value: unknown, field: string): string {
  if (typeof value !== "string" || value.length === 0) throw new ChannelShapeError(field);
  return value;
}

function optString(value: unknown, field: string): string | null {
  if (value === undefined || value === null) return null;
  if (typeof value !== "string") throw new ChannelShapeError(field);
  return value;
}

function reqBool(value: unknown, field: string): boolean {
  if (typeof value !== "boolean") throw new ChannelShapeError(field);
  return value;
}

function reqNonNegativeInt(value: unknown, field: string): number {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) {
    throw new ChannelShapeError(field);
  }
  return value;
}

function reqPositiveInt(value: unknown, field: string): number {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 1) {
    throw new ChannelShapeError(field);
  }
  return value;
}

function parseChannelState(value: unknown, field: string): ChannelState {
  if (value === "open" || value === "closed") return value;
  throw new ChannelShapeError(field);
}

export function parseChannelSummary(raw: unknown, field = "channel"): ChannelSummary {
  const doc = object(raw);
  if (!doc) throw new ChannelShapeError(field);
  return {
    id: reqString(doc.id, `${field}.id`),
    name: reqString(doc.name, `${field}.name`),
    title: optString(doc.title, `${field}.title`),
    state: parseChannelState(doc.state, `${field}.state`),
    main: reqString(doc.main, `${field}.main`),
    createdAt: optString(doc.createdAt, `${field}.createdAt`),
    closedAt: optString(doc.closedAt, `${field}.closedAt`),
  };
}

export function parseChannelList(raw: unknown, pageNext?: string | null): ChannelListPage {
  const doc = object(raw);
  if (!doc) throw new ChannelShapeError("channelList");
  if (!Array.isArray(doc.items)) throw new ChannelShapeError("channelList.items");
  const items = doc.items.map((item, idx) => parseChannelSummary(item, `channelList.items[${idx}]`));
  const dataCursor = optString(doc.nextCursor, "channelList.nextCursor");
  const resolved = pageNext !== undefined ? pageNext : dataCursor;
  return {items, nextCursor: resolved && resolved.length > 0 ? resolved : null};
}

export function parseChannelParticipant(raw: unknown, field = "participant"): ChannelParticipant {
  const doc = object(raw);
  if (!doc) throw new ChannelShapeError(field);
  return {
    handle: reqString(doc.handle, `${field}.handle`),
    role: reqString(doc.role, `${field}.role`),
    addedAt: optString(doc.addedAt, `${field}.addedAt`),
    removedAt: optString(doc.removedAt, `${field}.removedAt`),
  };
}

export function parseChannelDetail(raw: unknown): ChannelDetail {
  const envelope = object(raw);
  if (!envelope) throw new ChannelShapeError("channelDetail");
  const doc = object(envelope.channel);
  if (!doc) throw new ChannelShapeError("channelDetail.channel");
  if (!Array.isArray(doc.participants)) throw new ChannelShapeError("channelDetail.channel.participants");
  return {
    id: reqString(doc.id, "channelDetail.channel.id"),
    name: reqString(doc.name, "channelDetail.channel.name"),
    title: optString(doc.title, "channelDetail.channel.title"),
    state: parseChannelState(doc.state, "channelDetail.channel.state"),
    main: reqString(doc.main, "channelDetail.channel.main"),
    participantCount: reqNonNegativeInt(doc.participantCount, "channelDetail.channel.participantCount"),
    messageCount: reqNonNegativeInt(doc.messageCount, "channelDetail.channel.messageCount"),
    unhandledCount: reqNonNegativeInt(doc.unhandledCount, "channelDetail.channel.unhandledCount"),
    participants: doc.participants.map((item, idx) => parseChannelParticipant(item, `channelDetail.channel.participants[${idx}]`)),
    createdAt: optString(doc.createdAt, "channelDetail.channel.createdAt"),
    closedAt: optString(doc.closedAt, "channelDetail.channel.closedAt"),
  };
}

export function parseChannelMessage(raw: unknown, field = "channelMessage"): ChannelMessage {
  const doc = object(raw);
  if (!doc) throw new ChannelShapeError(field);
  // Strictly omit bodyPath (mac_only) even if present in malformed payloads.
  return {
    seq: reqPositiveInt(doc.seq, `${field}.seq`),
    kind: reqString(doc.kind, `${field}.kind`),
    from: reqString(doc.from, `${field}.from`),
    to: optString(doc.to, `${field}.to`),
    ref: optString(doc.ref, `${field}.ref`),
    body: optString(doc.body, `${field}.body`),
    bodyPending: reqBool(doc.bodyPending, `${field}.bodyPending`),
    handled: reqBool(doc.handled, `${field}.handled`),
    handledAt: optString(doc.handledAt, `${field}.handledAt`),
    handleNote: optString(doc.handleNote, `${field}.handleNote`),
    createdAt: optString(doc.createdAt, `${field}.createdAt`),
  };
}

export function parseChannelMessages(raw: unknown): ChannelMessagesPage {
  const doc = object(raw);
  if (!doc) throw new ChannelShapeError("channelMessages");
  if (!Array.isArray(doc.items)) throw new ChannelShapeError("channelMessages.items");
  return {
    items: doc.items.map((item, idx) => parseChannelMessage(item, `channelMessages.items[${idx}]`)),
  };
}

export function composeChannelsArea(
  health: ToolHealthState,
  connection: HandoffsConnection,
  streamFailure: "denied" | "unavailable" | "incompatible" | "busy" | undefined,
  listStatus: string,
): ChannelsAreaState {
  if (health === "loading") return "loading";
  if (health === "disabled" || health === "unregistered" || health === "absent" || health === "remoteHidden" || health === "incompatible") {
    return health;
  }
  if (health === "unavailable") return "unavailable";
  if (streamFailure === "denied" || listStatus === "denied") return "denied";
  if (streamFailure === "incompatible" || listStatus === "incompatible" || connection === "incompatibleOpen" || connection === "incompatibleClosed") {
    return "incompatible";
  }
  if (streamFailure === "busy" || connection === "busy") return "busy";
  if (streamFailure === "unavailable" || connection === "outage" || connection === "waiting") return "unavailable";
  if (health === "busy" && connection !== "live" && listStatus !== "ready" && listStatus !== "empty") return "busy";
  if (connection === "idle" && listStatus === "loading") return "loading";
  return "ready";
}
