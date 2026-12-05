import {Code, ConnectError, createClient, type Interceptor, type Transport} from "@connectrpc/connect";
import {createConnectTransport} from "@connectrpc/connect-web";
import {AuthService, type BrowserSession} from "../../api/generated/ts/gul/v2/gul_pb";
import {librarySelection, libraryViewURL} from "./read-router";
import {libraryNativeOpener, requestCockpit, requestLibrary, type CockpitRequest, type LibraryRequest} from "./platform/library-transport";
import {LocalSetupFailure, validSetupPassword} from "./first-run-setup";

export class AuthFailure extends Error {
  constructor(readonly kind: "credentials" | "rate-limit" | "unavailable") { super("Gul authentication failed"); }
}

export type AuthClient = {
  localSetupAllowed: boolean;
  getSession(): Promise<BrowserSession>;
  setup(password: string): Promise<void>;
  login(password: string): Promise<void>;
  stepUp(password: string): Promise<void>;
  logout(): Promise<void>;
  subscribe(listener: (authenticated: boolean) => void): () => void;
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
  const listeners = new Set<(authenticated: boolean) => void>();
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
    clearTimeout(expiry);
    expiry = setTimeout(() => clear(), Math.min(expires - Date.now(), 7 * 24 * 60 * 60 * 1000));
    for (const listener of listeners) listener(true);
    return session;
  }
  function invalidated(error: unknown, captured: number) {
    if (captured !== generation) return;
    const code = ConnectError.from(error).code;
    if (code === Code.Unauthenticated) clear();
    else if (code === Code.Canceled || code === Code.DeadlineExceeded || code === Code.PermissionDenied) {
      // Session expiry or durable revocation cancels idle streams. Confirm the
      // saved cookie state before leaving protected content on screen.
      void client.getSession({}, authCall).then(response => {
        if (captured === generation) accept(response.session);
      }).catch(error => {
        // A failed network read cannot prove cookie revocation. Keep the last
        // presentation until confirmed rejection or its existing expiry; every
        // server operation still requires current cookie/CSRF authorization.
        const code = ConnectError.from(error).code;
        if (captured === generation && ![Code.Unknown, Code.Unavailable, Code.Canceled, Code.DeadlineExceeded].includes(code)) clear();
      });
    }
  }
  const protection: Interceptor = next => async request => {
    request.header.set("X-Gul-Request", "1");
    if (nativeDesktopSecret) request.header.set("X-Gul-Desktop", nativeDesktopSecret);
    if (csrf) request.header.set("X-Gul-CSRF", csrf);
    const captured = generation;
    const product = request.service.typeName !== AuthService.typeName;
    const call = product ? {...request, signal: AbortSignal.any([request.signal, active.signal])} : request;
    try {
      const response = await next(call);
      if (response.stream) {
        const source = response.message;
        return {...response, message: (async function* () {
          try { yield* source; } catch (error) { invalidated(error, captured); throw error; }
        })()};
      }
      return response;
    } catch (error) { if (product) invalidated(error, captured); throw error; }
  };
  const transport = createConnectTransport({baseUrl: location.origin, useBinaryFormat: true, useHttpGet: false, interceptors: [protection]});
  const authCall = {timeoutMs: 10_000};
  const client = createClient(AuthService, transport);
  function failure(error: unknown): AuthFailure {
    const code = ConnectError.from(error).code;
    return new AuthFailure(code === Code.Unauthenticated ? "credentials" : code === Code.ResourceExhausted ? "rate-limit" : "unavailable");
  }
  async function getSession() {
    try { return accept((await client.getSession({}, authCall)).session); } catch (error) { throw error instanceof AuthFailure ? error : failure(error); }
  }
  const productHeaders = () => ({
    "X-Gul-Request": "1", "X-Gul-CSRF": csrf, ...(nativeDesktopSecret ? {"X-Gul-Desktop": nativeDesktopSecret} : {}),
  });
  const library: LibraryRequest = async (operation, input, init) => {
    const signal = init?.signal ? AbortSignal.any([active.signal, init.signal]) : active.signal;
    const captured = generation;
    const response = await requestLibrary(operation, input, productHeaders(), "same-origin", {...init, signal});
    if (response.status === 401 && captured === generation) clear();
    return response;
  };
  const cockpit: CockpitRequest = async (operation, input, signal) => {
    if (!authenticated) throw new DOMException("Gul session ended", "AbortError");
    const captured = generation;
    const lifetime = AbortSignal.any([active.signal, signal]);
    lifetime.throwIfAborted();
    const response = await requestCockpit(operation, input, productHeaders(), lifetime);
    if (response.status === 401 && captured === generation) clear();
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
      librarySelection(parsed.search, parsed.hash) : undefined;
    if (path && !pick) {
      window.dispatchEvent(new Event("gul-library-unavailable"));
      return true;
    }
    if (pick) viewerWorkspace = pick.workspace;
    void library("Grant", {workspace: viewerWorkspace}).then(async response => {
      if (!response.ok) throw new AuthFailure("unavailable");
      const data = await response.json();
      if (typeof data.origin !== "string" || !/^[A-Za-z0-9_-]{43}$/.test(data.grant ?? "")) throw new AuthFailure("unavailable");
      native({origin: data.origin, grant: data.grant, ...(pick ? {path:libraryViewURL(pick)} : {})});
    }).catch(() => {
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
      catch (error) { throw error instanceof AuthFailure ? error : failure(error); }
      finally { bytes.fill(0); }
    },
    async stepUp(password) {
      if (!csrf || !validSetupPassword(password)) throw new AuthFailure("credentials");
      const bytes = new TextEncoder().encode(password);
      try { await client.stepUp({password: bytes}, authCall); }
      catch (error) { throw failure(error); }
      finally { bytes.fill(0); }
    },
    async logout() {
      clear(true);
      try { await client.logout({}, authCall); clear(); }
      catch (error) { clear(true); throw failure(error); }
    },
    subscribe(listener) { listeners.add(listener); return () => { listeners.delete(listener); }; },
  };
}

export function createLibraryAuth(grant: string): LibraryRequest {
  return (operation, input, init) => requestLibrary(operation, input, {"X-Gul-Library-Grant": grant}, "omit", init);
}
