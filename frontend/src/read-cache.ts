import type {InfiniteData, QueryClient} from "@tanstack/react-query";
import {ConversationKind, type ListConversationResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import {validateConversation, type ReadClients} from "./read-clients";

type ConversationData = InfiniteData<ListConversationResponse, string>;

export type RefreshConversationOptions = {
  historyStatus?: string;
  filterKind?: ConversationKind;
  reconcileReady?: boolean;
};

function pageHasPendingOrdinal(page: ListConversationResponse): boolean {
  return page.items.some(item => item.kind === ConversationKind.USER && item.promptOrdinal === 0n);
}

// Fetch entries after the displayed head without discarding older pages the user
// is reading, and reconcile cached pages when prompt ordinals populate, outage
// retention clears, or ready history reveals older pages.
export async function refreshConversation(
  query: QueryClient,
  clients: ReadClients,
  id: string,
  options: RefreshConversationOptions = {},
) {
  const filterKind = options.filterKind ?? ConversationKind.UNSPECIFIED;
  const key = filterKind === ConversationKind.USER ? ["conversation", id, "prompts"] : ["conversation", id, ""];
  const current = query.getQueryData<ConversationData>(key);
  if (!current?.pages.length) return;
  const filterParam = filterKind !== ConversationKind.UNSPECIFIED ? {filterKind} : {};
  const head = current.pages.flatMap(page => page.items).reduce((latest, item) => BigInt(item.cursor) > latest ? BigInt(item.cursor) : latest, 0n);
  const signal = AbortSignal.timeout(5000);
  const added: ListConversationResponse[] = [];
  let livePageSucceeded = false;
  let liveRevealedOrdinal = false;
  let before = "", bytes = 0;

  if (head > 0n) {
    for (;;) {
      const page = validateConversation(await clients.conversation.listConversation({
        sessionId: id,
        limit: 100,
        ...filterParam,
        ...(before ? {before} : {after: head.toString()}),
      }, {signal}));
      if (!page.retainedWhileUnavailable) livePageSucceeded = true;
      if (page.items.some(item => item.kind === ConversationKind.USER && item.promptOrdinal > 0n)) liveRevealedOrdinal = true;
      const items = page.items.filter(item => BigInt(item.cursor) > head);
      for (const item of items) bytes += new TextEncoder().encode(item.text).byteLength;
      if (bytes > 32 * 1024 * 1024) throw new Error("conversation update exceeds display budget");
      if (items.length) added.push({...page, items});
      if (!page.before || BigInt(page.before) <= head || !items.length) break;
      if (before && BigInt(page.before) >= BigInt(before)) throw new Error("conversation cursor did not advance");
      before = page.before;
    }
  } else {
    const page = validateConversation(await clients.conversation.listConversation({
      sessionId: id,
      limit: 50,
      ...filterParam,
    }, {signal}));
    if (!page.retainedWhileUnavailable) livePageSucceeded = true;
    if (page.items.length || current.pages.some(p => p.retainedWhileUnavailable && !page.retainedWhileUnavailable)) {
      query.setQueryData<ConversationData>(key, {pages: [page], pageParams: [""]});
    }
    return;
  }

  const historyReady = options.historyStatus === "ready";
  const reconcileOrdinals = historyReady || liveRevealedOrdinal || Boolean(options.reconcileReady);
  const replacements = new Map<number, ListConversationResponse>();
  const lastIndex = current.pages.length - 1;

  for (let index = 0; index < current.pages.length; index++) {
    const cached = current.pages[index]!;
    const needsRetainedClear = cached.retainedWhileUnavailable && (livePageSucceeded || historyReady);
    const needsOrdinalRefresh = reconcileOrdinals && pageHasPendingOrdinal(cached);
    const needsOldestBeforeRefresh = index === lastIndex && cached.before === "" && historyReady && Boolean(options.reconcileReady);
    if (!needsRetainedClear && !needsOrdinalRefresh && !needsOldestBeforeRefresh) continue;

    const newestCursor = cached.items[0]?.cursor;
    const reqLimit = Math.min(100, Math.max(cached.items.length, 50));
    const refreshed = validateConversation(await clients.conversation.listConversation({
      sessionId: id,
      limit: reqLimit,
      ...filterParam,
      ...(newestCursor ? {before: (BigInt(newestCursor) + 1n).toString()} : {}),
    }, {signal}));
    if (refreshed.retainedWhileUnavailable && cached.retainedWhileUnavailable && !needsOrdinalRefresh) continue;
    // Keep the exact cursor boundary of non-tail pages so we don't duplicate
    // items already owned by older cached pages.
    if (index < lastIndex && cached.items.length > 0) {
      const oldestCachedCursor = BigInt(cached.items[cached.items.length - 1]!.cursor);
      const bounded = refreshed.items.filter(item => BigInt(item.cursor) >= oldestCachedCursor);
      replacements.set(index, {...refreshed, items: bounded, before: cached.before || refreshed.before});
    } else {
      replacements.set(index, refreshed);
    }
  }

  if (!added.length && !replacements.size) return;

  const originalFirstCursors = current.pages.map(p => p.items[0]?.cursor ?? "");
  query.setQueryData<ConversationData>(key, data => {
    if (!data) return data;
    const updatedPages = data.pages.map((page, index) => {
      const replacement = replacements.get(index);
      if (!replacement) return page;
      // Preserve concurrently mutated slots if this page no longer matches.
      if ((page.items[0]?.cursor ?? "") !== originalFirstCursors[index]) return page;
      return replacement;
    });
    const existing = new Set(updatedPages.flatMap(page => page.items.map(item => item.cursor)));
    const fresh = added
      .map(page => ({...page, items: page.items.filter(item => !existing.has(item.cursor))}))
      .filter(page => page.items.length);
    return {
      pages: [...fresh, ...updatedPages],
      pageParams: [...fresh.map((_, index) => index ? fresh[index - 1]!.before : ""), ...data.pageParams],
    };
  });
}
