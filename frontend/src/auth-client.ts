import {Code, ConnectError, createClient, type Interceptor, type Transport} from "@connectrpc/connect";
import {createConnectTransport} from "@connectrpc/connect-web";
import {AuthService, type BrowserSession} from "../../api/generated/ts/gul/v2/gul_pb";
import {libraryDraftSelection, librarySelection, libraryViewURL} from "./read-router";
import {libraryNativeOpener, requestCockpit, requestLibrary, type CockpitRequest, type LibraryRequest} from "./platform/library-transport";
import {LocalSetupFailure, validSetupPassword} from "./first-run-setup";
import {extractConnectErrorMetadata, extractResponseErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";

export class AuthFailure extends Error {
  constructor(
    readonly kind: "credentials" | "rate-limit" | "unavailable",
    readonly metadata?: ObservedErrorMetadata,
  ) { super("Gul authentication failed"); }
}

export type AuthClient = {
  localSetupAllowed: boolean;
  getSession(): Promise<BrowserSession>;
  setup(password: string): Promise<void>;
  login(password: string): Promise<void>;
  stepUp(password: string): Promise<void>;
  logout(): Promise<void>;
  subscribe(listener: (authenticated: boolean) => void): () => void;
  getLastRejection?: () => ObservedErrorMetadata | undefined;
  subscribeRejection?: (listener: (rejection: ObservedErrorMetadata | undefined) => void) => () => void;
  clearRejection?: () => void;
};

// The browser shares this transport with every feature client. Cookies are
// browser-owned and same-origin; CSRF and native setup authority stay in memory.
// T3 mounts this factory on the verified HTTPS origin after native bootstrap.
export function createBrowserAuth(nativeSetupSecret?: string, nativeDesktopSecret?: string): AuthClient & {transport: Transport; library: LibraryRequest; cockpit: CockpitRequest; openNativeLibrary(path?: string): boolean} {
  if (location.protocol !== "https:") throw new AuthFailure("unavailable");
  if (nativeSetupSecret !== undefined && !/^[A-Za-z0-9_-]{43}$/.test(nativeSetupSecret)) throw new LocalSetupFailure("denied");
  if (nativeDesktopSecret !== undefined && (!/^[A-Za-z0-9_-]{43}$/.test(nativeDesktopSecret) || location.hostname !== "127.0.0.1")) throw new AuthFailure("unavailable");
  let setupSecret = nativeSetupSecret;
  let csrf = "";
  let authenticated = false;
  let active = new AbortController();
  let viewerWorkspace = "";
  let generation = 0;
  let expiry: ReturnType<typeof setTimeout> | undefined;
  let lastRejection: ObservedErrorMetadata | undefined;
  const listeners = new Set<(authenticated: boolean) => void>();
  const rejectionListeners = new Set<(rejection: ObservedErrorMetadata | undefined) => void>();
  function publishRejection(rejection: ObservedErrorMetadata | undefined) {
    lastRejection = rejection;
    for (const listener of rejectionListeners) listener(rejection);
  }
  function clear(keepLogoutCSRF = false) {
    authenticated = false;
    active.abort(); active = new AbortController(); if (!keepLogoutCSRF) csrf = ""; generation++;
    viewerWorkspace = "";
    clearTimeout(expiry);
    for (const listener of listeners) listener(false);
  }
  function accept(session: BrowserSession | undefined): BrowserSession {
    if (!session || (session.authenticated && (!session.accountConfigured || !/^[A-Za-z0-9_-]{43}$/.test(session.csrfToken) || !session.expiresAt))) {
      clear(); throw new AuthFailure("unavailable");
    }
    if (!session.authenticated) { clear(); return session; }
    const expires = Number(session.expiresAt!.seconds) * 1000 + session.expiresAt!.nanos / 1e6;
    if (!Number.isFinite(expires) || expires <= Date.now()) { clear(); throw new AuthFailure("credentials"); }
    if (csrf !== session.csrfToken) { active.abort(); active = new AbortController(); generation++; }
    csrf = session.csrfToken;
    authenticated = true;
    publishRejection(undefined);
    clearTimeout(expiry);
    expiry = setTimeout(() => clear(), Math.min(expires - Date.now(), 7 * 24 * 60 * 60 * 1000));
    for (const listener of listeners) listener(true);
    return session;
  }
  function invalidated(error: unknown, captured: number, operation: string) {
    if (captured !== generation) return;
    const code = ConnectError.from(error).code;
    if (code === Code.Unauthenticated) {
      publishRejection(extractConnectErrorMetadata(error, operation));
      clear();
    } else if (code === Code.Canceled || code === Code.DeadlineExceeded || code === Code.PermissionDenied) {
      const fallbackMeta = extractConnectErrorMetadata(error, operation);
      // Session expiry or durable revocation cancels idle streams. Confirm the
      // saved cookie state before leaving protected content on screen.
      void client.getSession({}, authCall).then(response => {
        if (captured === generation) {
          if (response.session && !response.session.authenticated) {
            publishRejection(fallbackMeta);
          }
          accept(response.session);
        }
      }).catch(error => {
        // A failed network read cannot prove cookie revocation. Keep the last
        // presentation until confirmed rejection or its existing expiry; every
        // server operation still requires current cookie/CSRF authorization.
        const code = ConnectError.from(error).code;
        if (captured === generation && ![Code.Unknown, Code.Unavailable, Code.Canceled, Code.DeadlineExceeded].includes(code)) {
          publishRejection(extractConnectErrorMetadata(error, "gul.v2.AuthService/GetSession"));
          clear();
        }
      });
    }
  }
  const protection: Interceptor = next => async request => {
    request.header.set("X-Gul-Request", "1");
    if (nativeDesktopSecret) request.header.set("X-Gul-Desktop", nativeDesktopSecret);
    if (csrf) request.header.set("X-Gul-CSRF", csrf);
    const captured = generation;
    const product = request.service.typeName !== AuthService.typeName;
    const operation = `${request.service.typeName}/${request.method.name}`;
    const call = product ? {...request, signal: AbortSignal.any([request.signal, active.signal])} : request;
    try {
      const response = await next(call);
      if (response.stream) {
        const source = response.message;
        return {...response, message: (async function* () {
          try { yield* source; } catch (error) { invalidated(error, captured, operation); throw error; }
        })()};
      }
      return response;
    } catch (error) { if (product) invalidated(error, captured, operation); throw error; }
  };
  const transport = createConnectTransport({baseUrl: location.origin, useBinaryFormat: true, useHttpGet: false, interceptors: [protection]});
  const authCall = {timeoutMs: 10_000};
  const client = createClient(AuthService, transport);
  function failure(error: unknown, operation: string): AuthFailure {
    const code = ConnectError.from(error).code;
    return new AuthFailure(
      code === Code.Unauthenticated ? "credentials" : code === Code.ResourceExhausted ? "rate-limit" : "unavailable",
      extractConnectErrorMetadata(error, operation),
    );
  }
  async function getSession() {
    try { return accept((await client.getSession({}, authCall)).session); } catch (error) { throw error instanceof AuthFailure ? error : failure(error, "gul.v2.AuthService/GetSession"); }
  }
  let grantTail: Promise<void> = Promise.resolve();
  let openNativeSeq = 0;
  let openNativeAbort: AbortController | undefined;
  const productHeaders = () => ({
    "X-Gul-Request": "1", "X-Gul-CSRF": csrf, ...(nativeDesktopSecret ? {"X-Gul-Desktop": nativeDesktopSecret} : {}),
  });
  const library: LibraryRequest = async (operation, input, init) => {
    const signal = init?.signal ? AbortSignal.any([active.signal, init.signal]) : active.signal;
    const captured = generation;
    const run = async () => {
      signal.throwIfAborted();
      return await requestLibrary(operation, input, productHeaders(), "same-origin", {...init, signal});
    };
    let response: Response;
    if (operation === "Grant") {
      const prev = grantTail;
      let release!: () => void;
      grantTail = new Promise<void>(resolve => { release = resolve; });
      try {
        await prev.catch(() => {});
        response = await run();
      } finally {
        release();
      }
    } else {
      response = await run();
    }
    if (operation === "Grant" && response.ok && captured === generation &&
        input && typeof input === "object" && "workspace" in input && typeof input.workspace === "string") {
      viewerWorkspace = input.workspace;
    }
    if (response.status === 401 && captured === generation) {
      publishRejection(extractResponseErrorMetadata(response, `library.${operation}`));
      clear();
      const postClearGeneration = generation;
      void response.clone().json().then(body => {
        if (postClearGeneration === generation && !authenticated) {
          publishRejection(extractResponseErrorMetadata(response, `library.${operation}`, body));
        }
      }).catch(() => {});
    }
    return response;
  };
  const cockpit: CockpitRequest = async (operation, input, signal) => {
    if (!authenticated) throw new DOMException("Gul session ended", "AbortError");
    const captured = generation;
    const lifetime = AbortSignal.any([active.signal, signal]);
    lifetime.throwIfAborted();
    const response = await requestCockpit(operation, input, productHeaders(), lifetime);
    if (response.status === 401 && captured === generation) {
      const opName = "operation" in input && typeof input.operation === "string"
        ? `cockpit.${operation}:${input.operation}`
        : `cockpit.${operation}`;
      publishRejection(extractResponseErrorMetadata(response, opName));
      clear();
      const postClearGeneration = generation;
      void response.clone().json().then(body => {
        if (postClearGeneration === generation && !authenticated) {
          publishRejection(extractResponseErrorMetadata(response, opName, body));
        }
      }).catch(() => {});
    }
    lifetime.throwIfAborted();
    return response;
  };
  function openNativeLibrary(path?: string) {
    if (!nativeDesktopSecret) return false;
    const native = libraryNativeOpener();
    if (!native) {
      if (path) window.dispatchEvent(new Event("gul-library-unavailable"));
      return true;
    }
    const parsed = path ? new URL(path, location.origin) : undefined;
    const pick = parsed && parsed.origin === location.origin && parsed.pathname === "/cockpit/library/view" ?
      (librarySelection(parsed.search, parsed.hash) ?? libraryDraftSelection(parsed.search, parsed.hash)) : undefined;
    if (path && !pick) {
      window.dispatchEvent(new Event("gul-library-unavailable"));
      return true;
    }
    const seq = ++openNativeSeq;
    openNativeAbort?.abort();
    const grantAc = new AbortController();
    openNativeAbort = grantAc;
    if (pick) viewerWorkspace = pick.workspace;
    void library("Grant", {workspace: viewerWorkspace}, {signal: grantAc.signal}).then(async response => {
      if (grantAc.signal.aborted || seq !== openNativeSeq) return;
      if (!response.ok) throw new AuthFailure("unavailable");
      const data = await response.json();
      if (grantAc.signal.aborted || seq !== openNativeSeq) return;
      if (typeof data.origin !== "string" || !/^[A-Za-z0-9_-]{43}$/.test(data.grant ?? "")) throw new AuthFailure("unavailable");
      native({origin: data.origin, grant: data.grant, ...(pick ? {path:libraryViewURL(pick)} : {})});
    }).catch(() => {
      if (grantAc.signal.aborted || seq !== openNativeSeq) return;
      native({unavailable: true});
      if (path) window.dispatchEvent(new Event("gul-library-unavailable"));
    });
    return true;
  }
  return {
    transport, library, cockpit, openNativeLibrary,
    get localSetupAllowed() { return setupSecret !== undefined; },
    getSession,
    async setup(password) {
      if (!setupSecret || !validSetupPassword(password)) throw new LocalSetupFailure("denied");
      const bytes = new TextEncoder().encode(password);
      const headers = new Headers({"X-Gul-Setup": setupSecret});
      try {
        await client.firstRunSetup({password: bytes}, {...authCall, headers});
        setupSecret = undefined;
      } catch (error) {
        // A failed/cancelled reply may follow a durable setup commit.
        const state = await getSession().catch(() => undefined);
        if (state?.accountConfigured) { setupSecret = undefined; return; }
        const code = ConnectError.from(error).code;
        throw new LocalSetupFailure(code === Code.AlreadyExists ? "already-configured" : code === Code.PermissionDenied ? "denied" : code === Code.ResourceExhausted ? "rate-limit" : "unavailable");
      } finally { bytes.fill(0); headers.delete("X-Gul-Setup"); }
    },
    async login(password) {
      if (!validSetupPassword(password)) throw new AuthFailure("credentials");
      const bytes = new TextEncoder().encode(password);
      try { accept((await client.login({password: bytes}, authCall)).session); }
      catch (error) { throw error instanceof AuthFailure ? error : failure(error, "gul.v2.AuthService/Login"); }
      finally { bytes.fill(0); }
    },
    async stepUp(password) {
      if (!csrf || !validSetupPassword(password)) throw new AuthFailure("credentials");
      const bytes = new TextEncoder().encode(password);
      try { await client.stepUp({password: bytes}, authCall); }
      catch (error) { throw failure(error, "gul.v2.AuthService/StepUp"); }
      finally { bytes.fill(0); }
    },
    async logout() {
      publishRejection(undefined);
      clear(true);
      try { await client.logout({}, authCall); clear(); }
      catch (error) { clear(true); throw failure(error, "gul.v2.AuthService/Logout"); }
    },
    subscribe(listener) { listeners.add(listener); return () => { listeners.delete(listener); }; },
    getLastRejection() { return lastRejection; },
    subscribeRejection(listener) { rejectionListeners.add(listener); return () => { rejectionListeners.delete(listener); }; },
    clearRejection() { publishRejection(undefined); },
  };
}

export function createLibraryAuth(grant: string): LibraryRequest {
  let currentGrant = grant;
  if (typeof window !== "undefined") {
    window.addEventListener("gul-library-grant", (event: Event) => {
      const next = (event as CustomEvent<{grant?: unknown}>).detail?.grant;
      if (typeof next === "string" && /^[A-Za-z0-9_-]{43}$/.test(next)) {
        currentGrant = next;
      }
    });
  }
  return (operation, input, init) => requestLibrary(operation, input, {"X-Gul-Library-Grant": currentGrant}, "omit", init);
}
