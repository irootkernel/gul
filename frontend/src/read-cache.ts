import type {InfiniteData, QueryClient} from "@tanstack/react-query";
import type {ListConversationResponse} from "../../api/generated/ts/gul/v2/gul_pb";
import {validateConversation, type ReadClients} from "./read-clients";

type ConversationData = InfiniteData<ListConversationResponse, string>;

// Fetch only entries after the displayed head. Replacing existing pages would
// discard older entries the user is reading when the newest window advances.
export async function refreshConversation(query: QueryClient, clients: ReadClients, id: string) {
  const key = ["conversation", id, ""];
  const current = query.getQueryData<ConversationData>(key);
  if (!current?.pages.length) return;
  const head = current.pages.flatMap(page => page.items).reduce((latest, item) => BigInt(item.cursor) > latest ? BigInt(item.cursor) : latest, 0n);
  const signal = AbortSignal.timeout(5000);
  const added: ListConversationResponse[] = [];
  let before = "", bytes = 0;
  for (;;) {
    const page = validateConversation(await clients.conversation.listConversation({sessionId: id, limit: 100, ...(before ? {before} : {after: head.toString()})}, {signal}));
    const items = page.items.filter(item => BigInt(item.cursor) > head);
    for (const item of items) bytes += new TextEncoder().encode(item.text).byteLength;
    if (bytes > 32 * 1024 * 1024) throw new Error("conversation update exceeds display budget");
    if (items.length) added.push({...page, items});
    if (!page.before || BigInt(page.before) <= head || !items.length) break;
    if (before && BigInt(page.before) >= BigInt(before)) throw new Error("conversation cursor did not advance");
    before = page.before;
  }
  if (!added.length) return;
  query.setQueryData<ConversationData>(key, data => {
    if (!data) return data;
    const existing = new Set(data.pages.flatMap(page => page.items.map(item => item.cursor)));
    const fresh = added.map(page => ({...page, items: page.items.filter(item => !existing.has(item.cursor))})).filter(page => page.items.length);
    return {pages: [...fresh, ...data.pages], pageParams: [...fresh.map((_, index) => index ? fresh[index - 1]!.before : ""), ...data.pageParams]};
  });
}
