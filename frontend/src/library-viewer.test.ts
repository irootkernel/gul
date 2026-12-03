import {expect, test} from "bun:test";
import {LibraryViewerChannel, libraryContexts, openRejectedWithoutSession, selectViewerLocation, waitForLibraryClose, type RenderBinding} from "./library-viewer";
import {librarySelection, libraryViewURL} from "./read-router";
import type {LibraryRequest} from "./platform/library-transport";

test("a previous region stays on its page and drops from a different page URL", () => {
  const current = {document: "doc", version: "ver", workspace: "", page: "first.html", query: "", fragment: "", region: "old"};
  const next = {page: "second.html", query: "", fragment: "target"};
  expect(libraryViewURL(selectViewerLocation(current, {...next, page: current.page}))).toEndWith("#region=old");
  expect(libraryViewURL(selectViewerLocation(current, next))).toEndWith("page_fragment=target");
});

test("same-window navigation waits for Open and stays blocked after a lost response or failed Close", async () => {
  const outcomes = [
    {known: false, closed: false, leaves: false},
    {known: true, closed: false, leaves: false},
    {known: true, closed: true, leaves: true},
  ];
  for (const {known, closed, leaves} of outcomes) {
    const dispatched = Promise.withResolvers<void>();
    let uncertain = true, closePending = false, settled = false;
    const opening = dispatched.promise.then(() => {
      uncertain = !known;
      closePending = known && !closed;
    });
    const canLeave = waitForLibraryClose(Promise.resolve(true), opening, () => uncertain || closePending)
      .then(allowed => {settled = true; return allowed;});
    await Promise.resolve();
    expect(settled).toBeFalse();
    dispatched.resolve();
    expect(await canLeave).toBe(leaves);
  }
  expect(await waitForLibraryClose(Promise.resolve(true), Promise.resolve(), () => false)).toBeTrue();
});

test("pre-dispatch denials and explicit renderer rejections clear Open uncertainty", async () => {
  const headers = {"X-Gul-Open-Dispatched": "false"};
  const rendererRejections = [
    "renderer_bind_conflict", "renderer_remote_unmapped", "stale_content_origins", "renderer_tailnet_first_required",
  ];
  for (const [response, canLeave] of [
    [new Response(null, {status: 403, headers}), true],
    [new Response(null, {status: 429, headers}), true],
    [new Response(null, {status: 401}), true],
    ...rendererRejections.map(code => [Response.json({code}, {status: 409}), true] as const),
    [new Response(null, {status: 429}), false],
    [Response.json({code: "unknown_conflict"}, {status: 409}), false],
    [Response.json({code: "renderer_bind_conflict"}, {status: 502, headers}), false],
    [undefined, false],
  ] as const) {
    let openUncertain = true;
    const opening = Promise.resolve().then(async () => {
      const failure = response?.status === 409 ? await response.json() : undefined;
      if (openRejectedWithoutSession(response, failure?.code)) openUncertain = false;
    });
    expect(await waitForLibraryClose(Promise.resolve(true), opening, () => openUncertain)).toBe(canLeave);
  }
});

test("logical Library routes retain the exact document, version and page location", () => {
  const selection = librarySelection("?document_id=d-1&version_id=v-1&page=dir%2Ftest.html&page_query=chapter%3D1", "#section");
  expect(selection).toEqual({document: "d-1", version: "v-1", page: "dir/test.html", query: "chapter=1", fragment: "section", workspace: ""});
  expect(libraryViewURL(selection!)).toContain("page_fragment=section");
  expect(librarySelection("?document_id=d&version_id=v&page=foo%2F..")).toBeUndefined();
  expect(librarySelection("?document_id=d&version_id=v&page=a&page=b")).toBeUndefined();
});

test("one active frame and page may speak the closed viewer protocol", async () => {
  const origin = "https://renderer.example";
  const callbacks: string[] = [];
  const connections: {port: MessagePort; binding: RenderBinding; reply: Promise<MessageEvent>}[] = [];
  const frame = {
    postMessage(message: {type: string; binding: RenderBinding}, target: string, [port]: [MessagePort]) {
      expect(target).toBe(origin);
      expect(message.type).toBe("host.connect");
      const reply = new Promise<MessageEvent>(resolve => { port.onmessage = resolve; });
      connections.push({port, binding: message.binding, reply});
    },
  } as unknown as Window;
  const host = new LibraryViewerChannel({
    frame, origin, document: "doc", version: "v", firstPage: "first.html", logicalRoute: "https://shell.example/cockpit/library/route/doc/v",
    contexts: () => ({transfer: async () => {throw new Error("unexpected transfer");}, verifies: async () => false}),
    location: loc => callbacks.push(loc.page),
    ready: ready => callbacks.push(ready ? "ready" : "closed"),
    display: type => callbacks.push(type),
  });
  const loaded = (page: string) => ({
    source: frame, origin,
    data: {type: "viewer.loaded", announcement_id: crypto.randomUUID(), render_instance_id: crypto.randomUUID(), document_id: "doc", version_id: "v",
      page_path: page, location: {page_path: page, page_query: "", page_fragment: ""}},
  });
  const one = loaded("first.html");
  expect(host.accept({...one, origin: "https://other.example"})).toBe(false);
  expect(host.accept({...one, source: {} as Window})).toBe(false);
  expect(host.accept(loaded("unexpected.html"))).toBe(false);
  expect(host.accept(one)).toBe(true);
  expect(host.accept(one)).toBe(false);

  function send(index: number, sequence: number, type: string, payload: object, change = {}) {
    const {port, binding} = connections[index]!;
    port.postMessage({protocol_version: "1.0", ...binding, sequence, type, payload, ...change});
  }
  try {
    send(0, 1, "region.selected", {region_id: "before-ready"});
    send(0, 2, "viewer.ready", {profile: "html_js_v1"});
    expect((await connections[0]!.reply).data.type).toBe("reader.logical_route");
    send(0, 3, "native.call", {method: "authenticate"});
    send(0, 4, "region.selected", {region_id: "forged"}, {version_id: "other"});
    expect(host.accept(loaded("second.html"))).toBe(true);
    send(0, 5, "region.selected", {region_id: "stale"});
    send(1, 1, "viewer.ready", {profile: "html_js_v1"});
    expect((await connections[1]!.reply).data.type).toBe("reader.logical_route");
    send(1, 2, "state.changed", {context_ref: "foreign"});
    send(1, 3, "viewer.location", {page_path: "second.html", page_query: "chapter=1", page_fragment: "heading"});
    send(1, 3, "region.selected", {region_id: "replayed"});
    send(1, 4, "region.selected", {region_id: "current", state: {step: 2}});
    await new Promise(resolve => setTimeout(resolve, 10));
    expect(callbacks).toEqual(["closed", "first.html", "ready", "closed", "second.html", "ready", "second.html", "region.selected"]);
  } finally {
    host.dispose();
    for (const {port} of connections) port.close();
  }
});

test("fixture context is sealed for the current page and verified again on echo", async () => {
  const calls: object[] = [];
  const request: LibraryRequest = async (operation, body, init) => {
    calls.push(body);
    if (operation === "ContextStage") {
      expect(init?.body).toBeInstanceOf(Blob);
      expect(await init?.body?.text()).toBe('"café"');
      expect(body).not.toHaveProperty("bytes");
    } else {
      expect(operation).toBe("Context");
      expect(init?.body).toBeUndefined();
    }
    if ("context_ref" in (body as object)) return new Response(null, {status: 304});
    return Response.json({context_ref: "fixture-ref", bytes_sha256: (body as {bytes_sha256: string}).bytes_sha256});
  };
  const abort = new AbortController();
  const channel = libraryContexts(request, {session_id: "s", workspace: ""}, {
    document_id: "d", version_id: "v", page_path: "one.html", render_instance_id: "r",
  }, abort.signal);
  const bytes = new TextEncoder().encode('"café"').buffer;
  const bytes_sha256 = new Bun.CryptoHasher("sha256").update(bytes).digest("hex");
  const transfer_id = crypto.randomUUID();
  await channel.transfer("context.transfer.begin", {transfer_id, media_type: "application/json"});
  await expect(channel.transfer("context.transfer.chunk", {transfer_id, bytes, bytes_sha256, offset: 1})).rejects.toThrow();
  await channel.transfer("context.transfer.chunk", {transfer_id, bytes, bytes_sha256, offset: 0});
  expect((await channel.transfer("context.transfer.end", {transfer_id, bytes_sha256})).payload.context_ref).toBe("fixture-ref");
  expect(await channel.verifies("fixture-ref")).toBe(true);
  expect(await channel.verifies("different-ref")).toBe(false);
  expect(calls[1]).toMatchObject({session_id: "s", version_id: "v", page_path: "one.html", render_instance_id: "r", bytes_sha256});
  abort.abort();
  expect(await channel.verifies("fixture-ref")).toBe(false);
});
