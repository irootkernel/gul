import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {QueryClient} from "@tanstack/react-query";
import type {Transport} from "@connectrpc/connect";
import {ConversationItemSchema, ConversationKind, ListConversationResponseSchema, ReadOriginalResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {createReadClients, validateConversation, verifiedOriginal, type ReadClients} from "./read-clients";
import {refreshConversation} from "./read-cache";

test("verified original preserves leading U+FEFF and mixed line endings", async () => {
  const original = "\uFEFF첫 줄\r\n둘째 줄\n";
  const data = new TextEncoder().encode(original);
  const sha256 = Buffer.from(await crypto.subtle.digest("SHA-256", data)).toString("hex");
  const byteLength = BigInt(data.length);
  const response = create(ReadOriginalResponseSchema, {data, sha256, byteLength});
  const clients = {conversation: {readOriginal: async () => response}} as unknown as ReadClients;
  expect(await verifiedOriginal(clients, "session", "1", {originalLength: byteLength, originalSha256: sha256})).toBe(original);
});

test("validateConversation enforces promptOrdinal invariants", () => {
  const user = (cursor: string, promptOrdinal: bigint) => create(ConversationItemSchema, {cursor, kind: ConversationKind.USER, text: "u", occurredAt: {seconds: 1n}, promptOrdinal});
  const assistant = (cursor: string, promptOrdinal = 0n) => create(ConversationItemSchema, {cursor, kind: ConversationKind.ASSISTANT, text: "a", occurredAt: {seconds: 1n}, promptOrdinal});

  expect(validateConversation(create(ListConversationResponseSchema, {items: [assistant("4"), user("3", 2n), assistant("2"), user("1", 1n)]}))).toBeDefined();
  expect(validateConversation(create(ListConversationResponseSchema, {items: [user("3", 0n), user("1", 0n)]}))).toBeDefined();
  expect(() => validateConversation(create(ListConversationResponseSchema, {items: [assistant("2", 1n)]}))).toThrow();
  expect(() => validateConversation(create(ListConversationResponseSchema, {items: [user("4", 1n), user("2", 1n)]}))).toThrow();
  expect(() => validateConversation(create(ListConversationResponseSchema, {items: [user("4", 1n), user("2", 2n)]}))).toThrow();
});

test("createReadClients wires FileService.ListChangedFiles", async () => {
  const methods: string[] = [];
  const transport: Transport = {
    async unary(method) {
      methods.push(method.name);
      return {stream: false, service: method.parent, method, header: new Headers(), trailer: new Headers(), message: create(method.output)};
    },
    async stream() {throw new Error("unexpected stream");},
  };
  const clients = createReadClients(transport);
  await clients.files.listChangedFiles?.({workspaceId: "ws-1"});
  expect(methods).toEqual(["ListChangedFiles"]);
});

test("read clients construct independent Sanho and Gaebokchi clients without sending requests", async () => {
  const transport: Transport = {
    async unary() {throw Error("unexpected RPC");},
    async stream() {throw Error("unexpected stream");},
  };
  const calls: unknown[] = [];
  const clients = createReadClients(transport, undefined, async (method, input) => {
    calls.push({method, input});
    if (method === "ListWorktrees") return Response.json({workspace: "work", current_worktree_ref: "", worktrees: []});
    return Response.json({state: "empty"});
  });
  expect(calls).toHaveLength(0);
  expect(createReadClients(transport).docsSync).toBeUndefined();
  expect(createReadClients(transport).usage).toBeUndefined();
  const signal = new AbortController().signal;
  await clients.docsSync!.list("work", signal);
  await clients.usage!.snapshot(signal);
  expect(calls).toEqual([
    {method: "ListWorktrees", input: {tool: "sanho", workspace: "work"}},
    {method: "Invoke", input: {tool: "gaebokchi", operation: "snapshot"}},
  ]);
});

test("refreshConversation reconciles pending prompt ordinals and clears retained outage banners on recovery", async () => {
  const query = new QueryClient();
  const stalePage = create(ListConversationResponseSchema, {
    items: [create(ConversationItemSchema, {cursor: "10", kind: ConversationKind.USER, text: "첫 질문", occurredAt: {seconds: 10n}, promptOrdinal: 0n})],
    before: "",
    after: "10",
    retainedWhileUnavailable: true,
  });
  query.setQueryData(["conversation", "s1", ""], {pages: [stalePage], pageParams: [""]});

  const calls: Record<string, unknown>[] = [];
  const clients = {
    conversation: {
      async listConversation(req: {after?: string; before?: string}) {
        calls.push(req);
        if (req.after === "10") {
          return create(ListConversationResponseSchema, {items: [], retainedWhileUnavailable: false});
        }
        return create(ListConversationResponseSchema, {
          items: [create(ConversationItemSchema, {cursor: "10", kind: ConversationKind.USER, text: "첫 질문", occurredAt: {seconds: 10n}, promptOrdinal: 5n})],
          before: "9",
          after: "10",
          retainedWhileUnavailable: false,
        });
      },
    },
  } as unknown as ReadClients;

  await refreshConversation(query, clients, "s1", {historyStatus: "ready", reconcileReady: true});
  const updated = query.getQueryData<{pages: ReturnType<typeof create<typeof ListConversationResponseSchema>>[]}>(["conversation", "s1", ""]);
  expect(updated?.pages[0]?.retainedWhileUnavailable).toBe(false);
  expect(updated?.pages[0]?.items[0]?.promptOrdinal).toBe(5n);
  expect(updated?.pages[0]?.before).toBe("9");
  expect(calls.length).toBe(2);
  query.clear();
});
