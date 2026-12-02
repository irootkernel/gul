import {expect, test} from "bun:test";
import {createHaeryongClient, LibraryReadError, libraryAllows} from "./client";
import type {LibraryCockpitRequest} from "../platform/library-transport";

test("maps fixed operations and opaque cursors through authenticated Gul transport", async () => {
  const calls: unknown[][] = [];
  const request: LibraryCockpitRequest = async (...args) => {
    calls.push(args);
    return Response.json({data: {items: [], next_cursor: "next/+"}});
  };
  const controller = new AbortController();
  const client = createHaeryongClient(request, "selected-workspace", controller.signal);
  const docs = await client.listDocuments({projectId: "p", cursor: "opaque/+?=", documentPurpose: "plan"});
  expect(docs.next_cursor).toBe("next/+");
  await client.versionDetail("v");
  expect(calls).toEqual([
    ["Invoke", {tool:"haeryong", operation:"library-documents", workspace:"selected-workspace",
      arguments:{params:undefined, query:{project_id:"p", cursor:"opaque/+?=", document_purpose:"plan"}}}, {signal:controller.signal}],
    ["Invoke", {tool:"haeryong", operation:"library-version", workspace:"selected-workspace",
      arguments:{params:{id:"v"}, query:{}}}, {signal:controller.signal}],
  ]);
  await expect(client.versionDetail("../private")).rejects.toBeInstanceOf(LibraryReadError);
  await expect(client.fileStream("v", "../private")).rejects.toBeInstanceOf(LibraryReadError);
  expect(calls).toHaveLength(2);
});

test("keeps Gul capability metadata separate and fails closed on provider cost", async () => {
  const availability = {viewer:false, events:true, operations:{"library-search":{cost:true}, "library-projects":{cost:false}}};
  const data = {library_id:"library", api_version:"1.0", features:{search:true}};
  const client = createHaeryongClient(async () => Response.json({data, library:availability}));
  expect(await client.capabilities()).toEqual(data);
  expect((await client.libraryCapabilities()).library).toEqual(availability);
  expect(libraryAllows(availability, "library-search")).toBe(false);
  expect(libraryAllows(availability, "library-projects")).toBe(true);
  expect(libraryAllows(availability, "library-ask")).toBe(false);
});

test("decodes only Library hints and broker cursors from split Watch frames", async () => {
  const calls: unknown[] = [];
  const wires = ['{"type":"ready"}\n{"type":"event","tool":"gaori","source":"library","cursor":"other.1"}\n',
    '{"type":"event","tool":"haeryong","source":"library","cursor":"gul.2"}\n{"type":"res',
    'ync","tool":"haeryong","source":"library","cursor":"upstream:4"}\n'];
  const request: LibraryCockpitRequest = async (action, input, init) => {
    calls.push([action, input, init?.signal instanceof AbortSignal]);
    return new Response(new ReadableStream({
      start(controller) {
        for (const wire of wires) controller.enqueue(new TextEncoder().encode(wire));
        controller.close();
      },
    }), {headers:{"Content-Type":"application/x-ndjson"}});
  };
  const stream = createHaeryongClient(request, undefined, undefined, "gul.1").subscribeEvents();
  stream.onInvalidation?.(() => calls.push("event"));
  stream.onResync?.(event => calls.push(event.reason));
  stream.onCursor?.(cursor => calls.push(cursor));
  await stream.closed;
  expect(calls).toEqual([["Watch", {tool:"haeryong", workspace:undefined, after:"gul.1"}, true], "event", "gul.2", "gul_resync"]);
});

test("passes cancellation to the attachment body", async () => {
  let signal: AbortSignal | undefined;
  const client = createHaeryongClient(async (action, input, init) => {
    signal = init?.signal ?? undefined;
    expect(action).toBe("Download");
    expect(input).toMatchObject({tool:"haeryong", operation:"library-file", arguments:{params:{id:"v"}, query:{path:"nested/file.html"}}});
    return new Response(new ReadableStream(), {headers:{"Content-Type":"application/octet-stream"}});
  });
  const stream = await client.fileStream("v", "nested/file.html");
  stream.cancel();
  expect(signal?.aborted).toBe(true);
});
