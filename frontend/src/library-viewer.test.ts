import {expect, test} from "bun:test";
import {containsCapabilityToken, LibraryViewerChannel, libraryContexts, librarySandbox, lostOpenLeaseMs, openRejectedWithoutSession, originalOpenConfirmedFailed, resolveRenderLeaseRecovery, selectViewerLocation, waitForLibraryClose, type RenderBinding} from "./library-viewer";
import {librarySelection, libraryViewURL, type LibraryLocation} from "./read-router";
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

test("pre-dispatch denials and stale_content_origins clear Open uncertainty without synthetic Close", async () => {
  const headers = {"X-Gul-Open-Dispatched": "false"};
  for (const [response, canLeave] of [
    [new Response(null, {status: 403, headers}), true],
    [new Response(null, {status: 429, headers}), true],
    [new Response(null, {status: 401}), true],
    [Response.json({code: "stale_content_origins"}, {status: 409}), true],
    [Response.json({code: "denied"}, {status: 403}), true],
    [Response.json({code: "not_found"}, {status: 404}), true],
    [Response.json({code: "precondition_failed"}, {status: 412}), true],
    [new Response(null, {status: 429}), false],
    [new Response(null, {status: 503}), false],
    [Response.json({code: "OPERATION_RECONCILIATION_REQUIRED"}, {status: 409}), false],
    [Response.json({code: "renderer_remote_unmapped"}, {status: 409}), false],
    [Response.json({code: "stale_content_origins"}, {status: 502, headers}), false],
    [undefined, false],
  ] as const) {
    let openUncertain = true;
    const opening = Promise.resolve().then(async () => {
      const failure = response ? await response.json().catch(() => undefined) : undefined;
      if (openRejectedWithoutSession(response, failure?.code)) openUncertain = false;
    });
    expect(await waitForLibraryClose(Promise.resolve(true), opening, () => openUncertain)).toBe(canLeave);
  }
});

test("all 5 RenderSessionLease recovery cases behave safely", () => {
  expect(resolveRenderLeaseRecovery({kind: "pre_dispatch_rejected"})).toEqual({
    case: "rejected_pre_dispatch", clearUncertain: true,
  });
  expect(resolveRenderLeaseRecovery({kind: "open_uncertain", recoveredSessionId: "sess-1"})).toEqual({
    case: "recoverable_session", sessionId: "sess-1", allowReopenAfterClose: true,
  });
  expect(resolveRenderLeaseRecovery({kind: "open_uncertain", reconciling: true})).toEqual({
    case: "reconciling_retain_key", retainKey: true, allowSessionlessClose: false,
  });
  // Recovery rejection itself (Gul pre-dispatch 429/403 or 401) must retain original Open key;
  // only confirmed failure of the original Open releases the key.
  expect(originalOpenConfirmedFailed(Response.json({code: "rate_limited"}, {status: 429, headers: {"X-Gul-Open-Dispatched": "false"}}), "rate_limited")).toBe(false);
  expect(originalOpenConfirmedFailed(Response.json({code: "denied"}, {status: 403, headers: {"X-Gul-Open-Dispatched": "false"}}), "denied")).toBe(false);
  expect(originalOpenConfirmedFailed(new Response(null, {status: 401}), "session_unauthenticated")).toBe(false);
  expect(originalOpenConfirmedFailed(Response.json({code: "unavailable"}, {status: 503}), "unavailable")).toBe(false);
  expect(openRejectedWithoutSession(Response.json({code: "unavailable"}, {status: 503}), "unavailable")).toBe(false);
  expect(originalOpenConfirmedFailed(Response.json({code: "failed"}, {status: 409, headers: {"X-Gul-Original-Open-Failed": "true"}}), "failed")).toBe(true);
  expect(originalOpenConfirmedFailed(Response.json({code: "not_found"}, {status: 404}), "not_found")).toBe(true);
  const unrec = resolveRenderLeaseRecovery({kind: "open_uncertain", nowMs: 1000});
  expect(unrec).toEqual({
    case: "unrecoverable_session", allowSessionlessClose: false, reconcileUntilMs: 1000 + lostOpenLeaseMs, expired: false,
  });
  expect(resolveRenderLeaseRecovery({kind: "open_uncertain", leaseExpiresAtMs: 500, nowMs: 600})).toEqual({
    case: "unrecoverable_session", allowSessionlessClose: false, reconcileUntilMs: 500, expired: true,
  });
  expect(resolveRenderLeaseRecovery({kind: "lease_expired", sessionId: "sess-2"})).toEqual({
    case: "active_lease_expired", sessionId: "sess-2",
  });
  expect(resolveRenderLeaseRecovery({kind: "close_in_flight", sessionId: "sess-3"})).toEqual({
    case: "closing_in_flight", sessionId: "sess-3",
  });
  expect(librarySandbox).toBe("allow-scripts allow-forms allow-popups");
});

test("logical Library routes retain the exact document, version and page location", () => {
  const selection = librarySelection("?document_id=d-1&version_id=v-1&page=dir%2Ftest.html&page_query=chapter%3D1", "#section");
  expect(selection).toEqual({document: "d-1", version: "v-1", page: "dir/test.html", query: "chapter=1", fragment: "section", workspace: ""});
  expect(libraryViewURL(selection!)).toContain("page_fragment=section");
  expect(librarySelection("?document_id=d&version_id=v&page=foo%2F..")).toBeUndefined();
  expect(librarySelection("?document_id=d&version_id=v&page=a&page=b")).toBeUndefined();
});

test("one active opaque sandbox frame speaks K10 viewer protocol and strips capability tokens on open_tab", async () => {
  const parentOrigin = "https://shell.example";
  const sessionId = "sess-123";
  const sessionProof = new Bun.CryptoHasher("sha256").update("haeryong.viewer.session.v1:tok").digest("hex");
  const callbacks: string[] = [];
  const tabs: LibraryLocation[] = [];
  const connections: {port: MessagePort; binding: RenderBinding; reply: Promise<MessageEvent>}[] = [];
  const frame = {
    postMessage(message: {type: string; binding: RenderBinding; parent_origin?: string; session_id?: string; generation?: number}, target: string, [port]: [MessagePort]) {
      expect(target).toBe("*");
      expect(message.type).toBe("host.connect");
      expect(message.parent_origin).toBe(parentOrigin);
      expect(message.session_id).toBe(sessionId);
      expect(message.generation).toBe(1);
      const reply = new Promise<MessageEvent>(resolve => { port.onmessage = resolve; });
      connections.push({port, binding: message.binding, reply});
    },
  } as unknown as Window;
  const host = new LibraryViewerChannel({
    frame, parentOrigin, sessionId, sessionProof, generation: 1,
    document: "doc", version: "v", firstPage: "first.html", logicalRoute: "https://shell.example/cockpit/library/route/doc/v",
    contexts: () => ({transfer: async () => {throw new Error("unexpected transfer");}, verifies: async () => false}),
    location: loc => callbacks.push(loc.page),
    ready: ready => callbacks.push(ready ? "ready" : "closed"),
    openTab: loc => tabs.push(loc),
    display: type => callbacks.push(type),
  });
  const loaded = (page: string, proof = sessionProof, sess = sessionId) => ({
    source: frame, origin: "null",
    data: {type: "viewer.loaded", announcement_id: crypto.randomUUID(), render_instance_id: crypto.randomUUID(), document_id: "doc", version_id: "v",
      session_id: sess, session_proof: proof, page_path: page, location: {page_path: page, page_query: "", page_fragment: ""}},
  });
  const one = loaded("first.html");
  expect(host.accept({...one, origin: "https://other.example"})).toBe(false);
  expect(host.accept({...one, source: {} as Window})).toBe(false);
  expect(host.accept(loaded("first.html", "0".repeat(64)))).toBe(false);
  expect(host.accept(loaded("first.html", sessionProof, "other-session"))).toBe(false);
  expect(host.accept(loaded("unexpected.html"))).toBe(false);
  expect(host.accept(one)).toBe(true);
  expect(host.accept(one)).toBe(false);

  function send(index: number, sequence: number, type: string, payload: object, change = {}) {
    const {port, binding} = connections[index]!;
    port.postMessage({protocol_version: "1.0", session_id: sessionId, ...binding, sequence, type, payload, ...change});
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
    send(1, 5, "reader.open_tab", {page_path: "/r/deadbeef/evil.html"});
    send(1, 6, "reader.open_tab", {page_path: "../secret.html"});
    send(1, 7, "reader.open_tab", {page_path: "chapters/two.html", page_query: "chapter=2", page_fragment: "top"});
    await new Promise(resolve => setTimeout(resolve, 10));
    expect(callbacks).toEqual(["closed", "first.html", "ready", "closed", "second.html", "ready", "second.html", "region.selected"]);
    expect(tabs).toEqual([{page: "chapters/two.html", query: "chapter=2", fragment: "top"}]);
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
  expect(lostOpenLeaseMs).toBe(30 * 60 * 1000);
  expect(containsCapabilityToken("docs/r/0123456789abcdef0123456789abcdef/page.html")).toBe(true);
  expect(containsCapabilityToken("next=%2Frd%2F0123456789abcdef0123456789abcdef%2Fdraft.html")).toBe(true);
  expect(containsCapabilityToken("section/mysecret_active_token_123", "mysecret_active_token_123")).toBe(true);
  expect(containsCapabilityToken("file=report.html&tab=summary")).toBe(false);
});

test("reader.open_tab and viewer.location strip capability tokens across subpath, query, and fragment", async () => {
  const token = "0123456789abcdef0123456789abcdef";
  const sessionProof = new Bun.CryptoHasher("sha256").update("haeryong.viewer.session.v1:" + token).digest("hex");
  const tabs: unknown[] = [];
  const locations: unknown[] = [];
  let replyPort: MessagePort | undefined;
  const posted: MessagePort[] = [];
  const frame = {
    postMessage(_: unknown, _origin: string, transfer?: [MessagePort]) {
      replyPort = transfer?.[0];
      if (replyPort) posted.push(replyPort);
    },
  } as unknown as Window;
  const channel = new LibraryViewerChannel({
    frame,
    parentOrigin: "https://example.ts.net",
    sessionId: "20000000-0000-0000-0000-000000000001",
    sessionProof,
    sessionToken: token,
    document: "10000000-0000-0000-0000-000000000001",
    version: "10000000-0000-0000-0000-000000000002",
    firstPage: "index.html",
    logicalRoute: "https://example.ts.net/cockpit/library/route/10000000-0000-0000-0000-000000000001/10000000-0000-0000-0000-000000000002",
    location: loc => { locations.push(loc); },
    ready: () => {},
    openTab: loc => { tabs.push(loc); },
    display: () => {},
  });
  try {
    expect(channel.accept({
      source: frame,
      origin: "null",
      data: {
        type: "viewer.loaded",
        announcement_id: "30000000-0000-0000-0000-000000000001",
        render_instance_id: "40000000-0000-0000-0000-000000000001",
        document_id: "10000000-0000-0000-0000-000000000001",
        version_id: "10000000-0000-0000-0000-000000000002",
        session_id: "20000000-0000-0000-0000-000000000001",
        session_proof: sessionProof,
        page_path: "index.html",
        location: {page_path: "index.html", page_query: "", page_fragment: ""},
      },
    })).toBe(true);
    const port = replyPort!;
    const send = (seq: number, type: string, payload: Record<string, unknown>) =>
      port.postMessage({
        protocol_version: "1.0",
        document_id: "10000000-0000-0000-0000-000000000001",
        version_id: "10000000-0000-0000-0000-000000000002",
        page_path: "index.html",
        render_instance_id: "40000000-0000-0000-0000-000000000001",
        session_id: "20000000-0000-0000-0000-000000000001",
        sequence: seq,
        type,
        payload,
      });
    send(1, "viewer.ready", {profile: "html_js_v1"});
    send(2, "reader.open_tab", {page_path: "sub/r/" + token + "/evil.html"});
    send(3, "reader.open_tab", {page_path: "safe.html", page_query: "from=/rd/" + token + "/draft.html"});
    send(4, "reader.open_tab", {page_path: "safe.html", page_fragment: "r/" + token});
    send(5, "viewer.location", {page_path: "index.html", page_query: "chapter=" + token, page_fragment: ""});
    send(6, "reader.open_tab", {page_path: "clean.html", page_query: "chapter=2", page_fragment: "summary"});
    await new Promise(resolve => setTimeout(resolve, 15));
    expect(locations).toEqual([{page: "index.html", query: "", fragment: ""}]);
    expect(tabs).toEqual([{page: "clean.html", query: "chapter=2", fragment: "summary"}]);
  } finally {
    channel.dispose();
    for (const p of posted) p.close();
  }
});
