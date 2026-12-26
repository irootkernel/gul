import {afterEach, describe, expect, test} from "bun:test";
import {create, fromBinary, toBinary} from "@bufbuild/protobuf";
import {createClient, Code, ConnectError} from "@connectrpc/connect";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {createElement} from "react";
import {renderToStaticMarkup} from "react-dom/server";
import {FirstRunSetupResponseSchema, AuthServiceGetSessionResponseSchema, LoginRequestSchema, LoginResponseSchema, LogoutResponseSchema, StepUpRequestSchema, StepUpResponseSchema, SessionService, ListSessionsResponseSchema, EventsService, WatchResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {createBrowserAuth, createLibraryAuth, AuthFailure} from "./auth-client";
import {LocalSetupFailure} from "./first-run-setup";
import {LibraryFrame} from "./library-frame";
import {createHaeryongClient} from "./library/client";
import {createReadClients} from "./read-clients";
import {createWorkflowsClient} from "./workflows-client";

const originalFetch = globalThis.fetch;
const originalEncode = TextEncoder.prototype.encode;
const originalLocation = Object.getOwnPropertyDescriptor(globalThis, "location");
afterEach(() => {
  globalThis.fetch = originalFetch;
  TextEncoder.prototype.encode = originalEncode;
  if (originalLocation) Object.defineProperty(globalThis, "location", originalLocation);
  else Reflect.deleteProperty(globalThis, "location");
});
function origin(protocol = "https:") { Object.defineProperty(globalThis, "location", {configurable: true, value: {protocol, origin: `${protocol}//gul.invalid`}}); }
const csrf = "c".repeat(43);
const session = () => ({accountConfigured: true, authenticated: true, csrfToken: csrf, expiresAt: {seconds: BigInt(Math.floor(Date.now() / 1000) + 604800), nanos: 0}});
function reply(schema: Parameters<typeof create>[0], value: Record<string, unknown>) {
  const bytes = toBinary(schema, create(schema, value));
  return new Response(bytes, {headers: {"Content-Type": "application/proto"}});
}
function denied(code: string) { return new Response(JSON.stringify({code, message: "private transport detail"}), {status: code === "unavailable" ? 503 : 401, headers: {"Content-Type": "application/json"}}); }

describe("same-origin browser authentication transport", () => {
  test("Cockpit POSTs share browser and desktop authority and stop with logout", async () => {
    Object.defineProperty(globalThis, "location", {configurable: true, value: {protocol: "https:", origin: "https://127.0.0.1:17423", hostname: "127.0.0.1"}});
    const ref = "aq:git:worktree:" + "a".repeat(64);
    const desktop = "d".repeat(43);
    const calls: unknown[] = [];
    const pendingWatch = Promise.withResolvers<Response>();
    let watchSignal: AbortSignal | null | undefined;
    globalThis.fetch = (async (url, options) => {
      const path = String(url);
      if (path.endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (path.endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      const headers = new Headers(options?.headers);
      expect(headers.get("X-Gul-Request")).toBe("1");
      expect(headers.get("X-Gul-CSRF")).toBe(csrf);
      expect(headers.get("X-Gul-Desktop")).toBe(desktop);
      expect(options).toMatchObject({method: "POST", mode: "cors", credentials: "same-origin", cache: "no-store", redirect: "error"});
      calls.push([path, JSON.parse(String(options?.body))]);
      if (path.endsWith("/ListWorktrees")) return Response.json({workspace: "work", current_worktree_ref: ref, local_ingress: true,
        worktrees: [{worktree_ref: ref}]});
      if (path.endsWith("/Watch")) {
        watchSignal = options?.signal;
        watchSignal?.addEventListener("abort", () => pendingWatch.reject(watchSignal?.reason), {once: true});
        return pendingWatch.promise;
      }
      return path.endsWith("/Focus") ? new Response(null, {status: 204}) : Response.json({data: {count: 0}});
    }) as typeof globalThis.fetch;
    const auth = createBrowserAuth(undefined, desktop);
    const client = createWorkflowsClient(auth.cockpit);
    const signal = new AbortController().signal;
    await auth.login("cockpit browser password");
    const inventory = await client.list("work", signal);
    await client.invoke({inventory, ref}, {operation: "archive list", cli: undefined}, signal);
    const watched = client.watch("work", ref, [ref], "broker.17", "visible", signal).catch(error => error);
    await client.focus("sub", "hidden", signal);
    await auth.logout();
    expect(await watched).toMatchObject({name: "AbortError"});
    expect(watchSignal?.aborted).toBe(true);
    await expect(client.list("work", signal)).rejects.toMatchObject({name: "AbortError"});
    expect(calls).toEqual([
      ["/gul.v2.Cockpit/ListWorktrees", {tool: "podway", workspace: "work"}],
      ["/gul.v2.Cockpit/Invoke", {tool: "podway", workspace: "work", worktree_ref: ref, operation: "archive list"}],
      ["/gul.v2.Cockpit/Watch", {tool: "podway", workspace: "work", review: "", worktree_ref: ref, worktree_refs: [ref], after: "broker.17", focus: "visible"}],
      ["/gul.v2.Cockpit/Focus", {subscription: "sub", focus: "hidden"}],
    ]);
  });
  test("rejects malformed native setup authority before any request", () => {
    origin(); let calls = 0;
    globalThis.fetch = (async _url => { calls++; return denied("unavailable"); }) as typeof globalThis.fetch;
    for (const secret of ["s".repeat(42), "s".repeat(44), "!".repeat(43)]) {
      expect(() => createBrowserAuth(secret)).toThrow(LocalSetupFailure);
    }
    expect(calls).toBe(0);
  });
  test("failed setup with unconfigured readback retains native authority and a closed retry category", async () => {
    origin();
    for (const [code, kind] of [["permission_denied", "denied"], ["resource_exhausted", "rate-limit"], ["unavailable", "unavailable"]]) {
      let checks = 0;
      globalThis.fetch = (async url => {
        if (String(url).endsWith("/FirstRunSetup")) return denied(code!);
        checks++;
        return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: false}});
      }) as typeof globalThis.fetch;
      const client = createBrowserAuth("s".repeat(43)); const states: boolean[] = [];
      const unsubscribe = client.subscribe(value => states.push(value));
      const error = await client.setup(" exact 한글 😀 password ").catch(error => error);
      expect(error).toBeInstanceOf(LocalSetupFailure); expect(error.kind).toBe(kind);
      expect(checks).toBe(1); expect(states).toEqual([false]);
      expect(client.localSetupAllowed).toBe(true); unsubscribe();
    }
  });
  test("requires HTTPS and keeps CSRF on every typed feature request", async () => {
    origin("http:"); expect(() => createBrowserAuth()).toThrow(AuthFailure);
    origin();
    let passwordMatches = false;
    let protectedCalls = 0;
    globalThis.fetch = (async (url, options) => {
      expect(String(url).startsWith("https://gul.invalid/")).toBe(true);
      const headers = new Headers(options?.headers);
      expect(headers.get("X-Gul-Request")).toBe("1");
      expect(options?.method).toBe("POST");
      if (String(url).endsWith("/Login")) {
        const request = fromBinary(LoginRequestSchema, options?.body as Uint8Array);
        passwordMatches = new TextDecoder().decode(request.password) === " exact 한글 😀 password ";
        return reply(LoginResponseSchema, {session: session()});
      }
      if (String(url).endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      expect(headers.get("X-Gul-CSRF")).toBe(csrf); protectedCalls++;
      return reply(ListSessionsResponseSchema, {});
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    await client.login(" exact 한글 😀 password ");
    await createClient(SessionService, client.transport).listSessions({});
    expect(passwordMatches).toBe(true); expect(protectedCalls).toBe(1);
    await client.logout();
  });
  test("Haeryong unavailable is displayed without clearing the authenticated Gul session", async () => {
    origin();
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      expect(new Headers(options?.headers).get("X-Gul-CSRF")).toBe(csrf);
      if (url === "/gul.v2.Library/Console") return Response.json({error: {code: "unavailable", class: "unavailable"}}, {status: 503});
      expect(String(url).endsWith("/ListSessions")).toBe(true);
      return reply(ListSessionsResponseSchema, {});
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => states.push(value));
    // Render the settled response without simulating a fresh mount retry.
    const queries = new QueryClient({defaultOptions: {queries: {retry: false, retryOnMount: false}}});
    await client.login(" exact 한글 😀 password ");
    try {
      queries.setQueryData(["settings-tools", "haeryong", undefined], {tools: [{toolId: "haeryong", health: "compatible"}]});
      const library = createHaeryongClient(client.library);
      await expect(queries.fetchQuery({queryKey: ["library", undefined, "bootstrap"], queryFn: library.capabilities})).rejects.toMatchObject({state: "unavailable"});
      const frame = createElement(LibraryFrame, {
        clients: createReadClients(client.transport), request: client.library, navigate: () => {}, libraryUnavailable: false,
      });
      const html = renderToStaticMarkup(createElement(QueryClientProvider, {client: queries, children: frame}));
      expect(html).toContain('data-library-state="unavailable"');
      expect(html).toContain("라이브러리를 사용할 수 없습니다.");
      await createClient(SessionService, client.transport).listSessions({});
      expect(states).toEqual([true]);
    } finally {
      queries.clear();
      unsubscribe();
      await client.logout();
    }
  });
  test("checks saved setup after an uncertain response and forgets native authority", async () => {
    origin(); let setupCalls = 0;
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/FirstRunSetup")) {
        expect(new Headers(options?.headers).get("X-Gul-Setup")).toBe("s".repeat(43)); setupCalls++;
        return denied("unavailable");
      }
      return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: true}});
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth("s".repeat(43));
    await client.setup(" exact 한글 😀 password ");
    expect(setupCalls).toBe(1); expect(client.localSetupAllowed).toBe(false);
    await expect(client.setup(" exact 한글 😀 password ")).rejects.toThrow("Local Gul setup failed");
  });
  test("sanitizes errors and retains only the CSRF needed to retry uncertain logout", async () => {
    origin(); let failLogout = true; let logoutCalls = 0;
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/Logout")) {
        expect(new Headers(options?.headers).get("X-Gul-CSRF")).toBe(csrf); logoutCalls++;
        if (failLogout) return denied("unavailable");
        return reply(LogoutResponseSchema, {});
      }
      return denied("unauthenticated");
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth(); const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => states.push(value));
    await client.login(" exact 한글 😀 password ");
    await expect(client.logout()).rejects.toThrow("Gul authentication failed");
    expect(states.at(-1)).toBe(false);
    failLogout = false; await client.logout(); expect(logoutCalls).toBe(2);
    await expect(client.login(" exact 한글 😀 password ")).resolves.toBeUndefined();
    await expect(createClient(SessionService, client.transport).listSessions({})).rejects.toThrow(ConnectError);
    expect(states.at(-1)).toBe(false);
    unsubscribe();
  });
  test("logout aborts outstanding feature requests and rejects invalid password encoding", async () => {
    origin(); let sent = 0; let productSignal: AbortSignal | undefined;
    globalThis.fetch = (async (url, options) => {
      sent++;
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      productSignal = options?.signal ?? undefined;
      return await new Promise<Response>((_resolve, reject) => {
        productSignal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), {once: true});
      });
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    await expect(client.login("a".repeat(15) + "\ud800")).rejects.toThrow(AuthFailure);
    await expect(client.login("a".repeat(1025))).rejects.toThrow(AuthFailure);
    expect(sent).toBe(0);
    await client.login(" exact 한글 😀 password ");
    const pending = createClient(SessionService, client.transport).listSessions({});
    const settled = pending.catch(error => error);
    await new Promise(resolve => setTimeout(resolve, 0));
    await client.logout();
    expect(productSignal?.aborted).toBe(true);
    expect((await settled).code).toBe(Code.Canceled);
  });
  test("server cancellation rechecks the saved session before retaining product access", async () => {
    origin(); let checked = 0;
    globalThis.fetch = (async url => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/GetSession")) { checked++; return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: true}}); }
      throw new DOMException("Aborted", "AbortError");
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth(); const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => states.push(value));
    await client.login(" exact 한글 😀 password ");
    await createClient(SessionService, client.transport).listSessions({}).catch(() => {});
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(checked).toBe(1); expect(states.at(-1)).toBe(false);
    expect(client.getLastRejection!()?.status).toBeUndefined();
    unsubscribe();
  });

  test("offline cancellation retains the last view until confirmed revocation", async () => {
    origin(); let checks = 0; let revoked = false;
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/GetSession")) { checks++; throw new TypeError("Failed to fetch"); }
      expect(new Headers(options?.headers).get("X-Gul-CSRF")).toBe(csrf);
      if (revoked) return denied("unauthenticated");
      throw new DOMException("Aborted", "AbortError");
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth(); const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => states.push(value));
    await client.login(" exact 한글 😀 password ");
    const feature = createClient(SessionService, client.transport);
    await expect(feature.listSessions({})).rejects.toThrow(ConnectError);
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(checks).toBe(1); expect(states).toEqual([true]);
    revoked = true;
    await expect(feature.listSessions({})).rejects.toThrow(ConnectError);
    expect(states).toEqual([true, false]); unsubscribe();
  });

  test("a definitive readback refusal clears the retained presentation", async () => {
    origin();
    globalThis.fetch = (async url => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/GetSession")) return denied("permission_denied");
      throw new DOMException("Aborted", "AbortError");
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth(); const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => states.push(value));
    await client.login(" exact 한글 😀 password ");
    await createClient(SessionService, client.transport).listSessions({}).catch(() => {});
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(states).toEqual([true, false]); unsubscribe();
  });

  test("streamed messages pass through and a terminal auth error rechecks before retaining access", async () => {
    origin();
    function envelope(flags: number, bytes: Uint8Array) {
      const frame = new Uint8Array(5 + bytes.length);
      frame[0] = flags; new DataView(frame.buffer).setUint32(1, bytes.length);
      frame.set(bytes, 5); return frame;
    }
    for (const code of ["canceled", "permission_denied"]) {
      let checked = 0;
      globalThis.fetch = (async (url, options) => {
        if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
        if (String(url).endsWith("/GetSession")) { checked++; return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: true}}); }
        expect(new Headers(options?.headers).get("X-Gul-CSRF")).toBe(csrf);
        const message = envelope(0, toBinary(WatchResponseSchema, create(WatchResponseSchema, {sequence: 7n, sessionId: "saved-session"})));
        const end = envelope(2, new TextEncoder().encode(JSON.stringify({error: {code, message: "private stream detail"}})));
        const body = new Uint8Array(message.length + end.length); body.set(message); body.set(end, message.length);
        return new Response(body, {headers: {"Content-Type": "application/connect+proto"}});
      }) as typeof globalThis.fetch;
      const client = createBrowserAuth(); const states: boolean[] = [];
      const unsubscribe = client.subscribe(value => states.push(value));
      await client.login(" exact 한글 😀 password ");
      const messages: bigint[] = [];
      let failure: unknown;
      try { for await (const event of createClient(EventsService, client.transport).watch({})) messages.push(event.sequence); }
      catch (error) { failure = error; }
      await new Promise(resolve => setTimeout(resolve, 0));
      expect(messages).toEqual([7n]); expect(failure).toBeInstanceOf(ConnectError);
      expect(ConnectError.from(failure).code).toBe(code === "canceled" ? Code.Canceled : Code.PermissionDenied);
      expect(checked).toBe(1); expect(states).toEqual([true, false]);
      expect(client.getLastRejection!()?.status).toBeUndefined();
      unsubscribe();
    }
  });

  test("a stale CSRF after another tab logs in refreshes authority without replaying the failed feature", async () => {
    origin(); let checked = 0; let calls = 0;
    const rotated = "r".repeat(43);
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      if (String(url).endsWith("/GetSession")) { checked++; return reply(AuthServiceGetSessionResponseSchema, {session: {...session(), csrfToken: rotated}}); }
      calls++;
      if (calls === 1) return denied("permission_denied");
      expect(new Headers(options?.headers).get("X-Gul-CSRF")).toBe(rotated);
      return reply(ListSessionsResponseSchema, {});
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    await client.login(" exact 한글 😀 password ");
    const feature = createClient(SessionService, client.transport);
    await expect(feature.listSessions({})).rejects.toThrow(ConnectError);
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(calls).toBe(1); expect(checked).toBe(1);
    await feature.listSessions({}); expect(calls).toBe(2);
    await client.logout();
  });

  test("the projected expiry removes idle access and clears the CSRF", async () => {
    origin(); let lastHeader: string | null = null;
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) {
        const end = Date.now() + 100;
        return reply(LoginResponseSchema, {session: {...session(), expiresAt: {seconds: BigInt(Math.floor(end / 1000)), nanos: (end % 1000) * 1e6}}});
      }
      lastHeader = new Headers(options?.headers).get("X-Gul-CSRF");
      return denied("unauthenticated");
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    let ended!: () => void;
    const expired = new Promise<void>(resolve => { ended = resolve; });
    const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => { states.push(value); if (!value) ended(); });
    await client.login(" exact 한글 😀 password ");
    await expired;
    expect(states).toEqual([true, false]);
    await createClient(SessionService, client.transport).listSessions({}).catch(() => {});
    expect(lastHeader).toBeNull(); unsubscribe();
  });

  test("step-up sends the exact password with session CSRF and clears its buffer", async () => {
    origin();
    const password = " exact 한글 😀 password ";
    let passwordBuffer: Uint8Array | undefined;
    TextEncoder.prototype.encode = function(value) {
      const bytes = originalEncode.call(this, value);
      if (value === password) passwordBuffer = bytes;
      return bytes;
    };
    let calls = 0;
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      expect(String(url)).toBe("https://gul.invalid/gul.v2.AuthService/StepUp");
      const headers = new Headers(options?.headers);
      expect(headers.get("X-Gul-Request")).toBe("1");
      expect(headers.get("X-Gul-CSRF")).toBe(csrf);
      const request = fromBinary(StepUpRequestSchema, new Uint8Array(await new Response(options?.body).arrayBuffer()));
      expect(new TextDecoder().decode(request.password)).toBe(password);
      return ++calls === 1 ? reply(StepUpResponseSchema, {}) : denied("unauthenticated");
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    await expect(client.stepUp(password)).rejects.toMatchObject({kind: "credentials"});
    expect(calls).toBe(0);
    await client.login(password);
    try {
      await client.stepUp(password);
      expect(passwordBuffer!.every(byte => byte === 0)).toBe(true);
      await expect(client.stepUp(password)).rejects.toMatchObject({kind: "credentials", message: "Gul authentication failed"});
      expect(passwordBuffer!.every(byte => byte === 0)).toBe(true);
      expect(calls).toBe(2);
    } finally { await client.logout(); }
  });

  test("converted password buffers are cleared after both successful and failed auth calls", async () => {
    origin(); let lastPassword: Uint8Array | undefined;
    const password = " exact 한글 😀 password ";
    TextEncoder.prototype.encode = function(value) {
      const bytes = originalEncode.call(this, value);
      if (value === password) lastPassword = bytes;
      return bytes;
    };
    let fail = false;
    globalThis.fetch = (async url => {
      if (String(url).endsWith("/GetSession")) return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: false}});
      if (fail) return denied("unavailable");
      if (String(url).endsWith("/FirstRunSetup")) return reply(FirstRunSetupResponseSchema, {});
      if (String(url).endsWith("/Logout")) return reply(LogoutResponseSchema, {});
      return reply(LoginResponseSchema, {session: session()});
    }) as typeof globalThis.fetch;
    for (const failed of [false, true]) {
      fail = failed;
      const client = createBrowserAuth("s".repeat(43));
      await client.setup(password).catch(() => {});
      expect(lastPassword!.every(byte => byte === 0)).toBe(true);
      await client.login(password).catch(() => {});
      expect(lastPassword!.every(byte => byte === 0)).toBe(true);
      if (!failed) await client.logout();
    }
  });

  test("stalled logout removes product access immediately and has a bounded deadline", async () => {
    origin(); let signal: AbortSignal | undefined;
    globalThis.fetch = (async (url, options) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      signal = options?.signal ?? undefined;
      return await new Promise<Response>((_resolve, reject) => {
        signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), {once: true});
      });
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth(); const states: boolean[] = [];
    const unsubscribe = client.subscribe(value => states.push(value));
    await client.login(" exact 한글 😀 password ");
    const pending = client.logout().catch(error => error);
    expect(states.at(-1)).toBe(false);
    expect(await pending).toBeInstanceOf(AuthFailure);
    expect(signal?.aborted).toBe(true);
    unsubscribe();
  }, 15_000);

  test("401 on cockpit read captures correlation metadata before clearing auth state", async () => {
    origin();
    const reqId = "99999999-aaaa-bbbb-cccc-dddddddddddd";
    globalThis.fetch = (async (url) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/GetSession")) return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: true, authenticated: false}});
      return Response.json(
        {code: "session_required", class: "denied", retryable: false},
        {
          status: 401,
          headers: {
            "X-Gul-Request-Id": reqId,
            "X-Gul-Error-Code": "session_required",
            "X-Gul-Error-Reason": "session_missing",
          },
        },
      );
    }) as typeof globalThis.fetch;
    const client = createBrowserAuth();
    const rejections: Array<ReturnType<NonNullable<typeof client.getLastRejection>>> = [];
    const unsub = client.subscribeRejection!(value => rejections.push(value));
    await client.login(" exact 한글 😀 password ");
    await expect(client.cockpit("Invoke", {tool: "haepari", operation: "resources.list", arguments: {}}, new AbortController().signal)).rejects.toMatchObject({name: "AbortError"});
    expect(client.getLastRejection!()).toEqual({
      operation: "cockpit.Invoke:resources.list",
      status: 401,
      code: "session_required",
      reason: "session_missing",
      request_id: reqId,
      source: "api",
    });
    expect(rejections.at(-1)?.request_id).toBe(reqId);
    unsub();
  });

  test("R12 & R17: delayed 401 body cannot clobber a fresh session and GetSession fallback reports AuthService/GetSession", async () => {
    origin();
    let resolveDelayedBody!: (chunk: string) => void;
    let getSessionShouldFail = false;
    let loginCount = 0;
    const reqId = "aaaaaaaa-1111-2222-3333-444444444444";
    globalThis.fetch = (async (url) => {
      if (String(url).endsWith("/Login")) {
        loginCount++;
        return reply(LoginResponseSchema, {
          session: {...session(), csrfToken: loginCount === 1 ? csrf : "n".repeat(43)},
        });
      }
      if (String(url).endsWith("/GetSession")) {
        if (getSessionShouldFail) return denied("permission_denied");
        return reply(AuthServiceGetSessionResponseSchema, {session: {accountConfigured: true, authenticated: false}});
      }
      if (String(url).includes("/Invoke")) {
        const stream = new ReadableStream<Uint8Array>({
          start(controller) {
            resolveDelayedBody = (text: string) => {
              controller.enqueue(new TextEncoder().encode(text));
              controller.close();
            };
          },
        });
        return new Response(stream, {
          status: 401,
          headers: {
            "Content-Type": "application/json",
            "X-Gul-Request-Id": reqId,
            "X-Gul-Error-Code": "unauthenticated",
            "X-Gul-Error-Reason": "session_missing",
          },
        });
      }
      throw new DOMException("Aborted", "AbortError");
    }) as typeof globalThis.fetch;

    const client = createBrowserAuth();
    await client.login(" exact 한글 😀 password ");
    await expect(client.cockpit("Invoke", {tool: "haepari", operation: "resources.list", arguments: {}}, new AbortController().signal))
      .rejects.toMatchObject({name: "AbortError"});
    expect(client.getLastRejection!()?.request_id).toBe(reqId);

    // Log in again before the delayed 401 body finishes streaming.
    await client.login(" exact 한글 😀 password ");
    expect(client.getLastRejection!()).toBeUndefined();
    resolveDelayedBody(JSON.stringify({code: "late_body_overwrite"}));
    await new Promise(resolve => setTimeout(resolve, 10));
    // Old 401 body must NOT overwrite the newly signed-in session state!
    expect(client.getLastRejection!()).toBeUndefined();

    // R17: definitive GetSession failure on background revocation check records gul.v2.AuthService/GetSession.
    getSessionShouldFail = true;
    await createClient(SessionService, client.transport).listSessions({}).catch(() => {});
    await new Promise(resolve => setTimeout(resolve, 10));
    expect(client.getLastRejection!()?.operation).toBe("gul.v2.AuthService/GetSession");
  });

  test("R8-04: direct Grant call updates viewerWorkspace so subsequent refresh keeps workspace scope", async () => {
    Object.defineProperty(globalThis, "location", {configurable: true, value: {protocol: "https:", origin: "https://127.0.0.1:4443", hostname: "127.0.0.1"}});
    const grantPayloads: unknown[] = [];
    const openedPayloads: unknown[] = [];
    const origWindow = globalThis.window;
    (globalThis as unknown as {window: unknown}).window = {
      ...(origWindow ?? {}),
      webkit: {messageHandlers: {gulLibraryOpen: {postMessage: (v: unknown) => openedPayloads.push(v)}}},
      dispatchEvent: () => true,
    };
    globalThis.fetch = (async (url, init) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/gul.v2.Library/Grant")) {
        grantPayloads.push(JSON.parse(String(init?.body ?? "{}")));
        return Response.json({origin: "http://127.0.0.1:17425", grant: "g".repeat(43)});
      }
      return Response.json({});
    }) as typeof globalThis.fetch;
    try {
      const client = createBrowserAuth(undefined, "d".repeat(43));
      await client.login(" exact 한글 😀 password ");
      const res = await client.library("Grant", {workspace: "ws-scoped"});
      expect(res.ok).toBe(true);
      expect(client.openNativeLibrary()).toBe(true);
      await new Promise(resolve => setTimeout(resolve, 10));
      expect(grantPayloads).toEqual([{workspace: "ws-scoped"}, {workspace: "ws-scoped"}]);
      expect(openedPayloads).toEqual([{origin: "http://127.0.0.1:17425", grant: "g".repeat(43)}]);
    } finally {
      (globalThis as unknown as {window: unknown}).window = origWindow;
    }
  });

  test("R14-04: concurrent library Grant calls serialize so the newer target always runs last", async () => {
    Object.defineProperty(globalThis, "location", {configurable: true, value: {protocol: "https:", origin: "https://127.0.0.1:4443", hostname: "127.0.0.1"}});
    const events: string[] = [];
    let releaseFirst!: (r: Response) => void;
    const firstGate = new Promise<Response>(r => { releaseFirst = r; });
    globalThis.fetch = (async (url, init) => {
      if (String(url).endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      if (String(url).endsWith("/gul.v2.Library/Grant")) {
        const ws = (JSON.parse(String(init?.body ?? "{}")) as {workspace: string}).workspace;
        events.push("fetch:" + ws);
        if (ws === "ws-a") return await firstGate;
        return Response.json({origin: "http://127.0.0.1:17425", grant: "b".repeat(43)});
      }
      return Response.json({});
    }) as typeof globalThis.fetch;

    const client = createBrowserAuth(undefined, "d".repeat(43));
    await client.login(" exact 한글 😀 password ");
    const pA = client.library("Grant", {workspace: "ws-a"});
    const pB = client.library("Grant", {workspace: "ws-b"});
    await new Promise(resolve => setTimeout(resolve, 10));
    // Grant B must wait until Grant A finishes before dispatching to fetch!
    expect(events).toEqual(["fetch:ws-a"]);
    releaseFirst(Response.json({origin: "http://127.0.0.1:17425", grant: "a".repeat(43)}));
    const [resA, resB] = await Promise.all([pA, pB]);
    expect(resA.ok).toBe(true);
    expect(resB.ok).toBe(true);
    expect(events).toEqual(["fetch:ws-a", "fetch:ws-b"]);
  });

  test("both session library/cockpit POSTs and createLibraryAuth grant POSTs use mode:cors so WebKit sends Origin under Referrer-Policy:no-referrer", async () => {
    Object.defineProperty(globalThis, "location", {configurable: true, value: {protocol: "https:", origin: "https://127.0.0.1:17423", hostname: "127.0.0.1"}});
    const seen: Array<{url: string; init?: RequestInit | undefined}> = [];
    globalThis.fetch = (async (url, init) => {
      const path = String(url);
      if (path.endsWith("/Login")) return reply(LoginResponseSchema, {session: session()});
      seen.push({url: path, init});
      return Response.json({ok: true});
    }) as typeof globalThis.fetch;

    const auth = createBrowserAuth(undefined, "d".repeat(43));
    await auth.login("webkit referrer-policy password");
    const sessionRes = await auth.library("PanelGetBootstrap", {workspace: ""});
    expect(sessionRes.ok).toBe(true);

    const grant = "g".repeat(43);
    const grantReq = createLibraryAuth(grant);
    const grantRes = await grantReq("ReadBootstrap", {workspace: "", document_id: "d", version_id: "v"});
    expect(grantRes.ok).toBe(true);

    expect(seen).toHaveLength(2);
    expect(seen[0]?.url).toBe("/gul.v2.LibraryPanel/GetBootstrap");
    expect(seen[0]?.init).toMatchObject({
      method: "POST",
      mode: "cors",
      credentials: "same-origin",
      cache: "no-store",
      redirect: "error",
    });
    expect(seen[1]?.url).toBe("/gul.v2.Library/ReadBootstrap");
    expect(seen[1]?.init).toMatchObject({
      method: "POST",
      mode: "cors",
      credentials: "omit",
      cache: "no-store",
      redirect: "error",
    });
  });
});
