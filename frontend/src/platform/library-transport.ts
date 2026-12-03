import type {HostIdentity, HostRequest, HostTransport} from "../../vendor/haeryong-k2/index.mjs";

type LibraryOperation = "Console" | "ConsoleIdentity" | "ConsoleEvents" | "SaveReadingPosition" | "Grant" | "Open" | "Renew" | "Close" | "Watch" | "Context" | "ContextStage";
type LibraryInit = Pick<RequestInit, "signal" | "keepalive"> & {body?: Blob};
export type LibraryRequest = (operation: LibraryOperation, input: object, init?: LibraryInit) => Promise<Response>;

export function requestLibrary(operation: LibraryOperation, input: object, headers: Record<string, string>, credentials: RequestCredentials, init?: LibraryInit) {
  const {body, ...options} = init ?? {};
  const stage = operation === "ContextStage";
  return fetch("/gul.v2.Library/" + operation, {
    method: "POST", mode: "same-origin", credentials, cache: "no-store", redirect: "error",
    headers: {"Content-Type": "application/json", ...headers,
      ...(stage ? {"X-Gul-Library-Context": encodeURIComponent(JSON.stringify(input))} : {})},
    ...(stage ? {body: body ?? null} : {body: JSON.stringify(input)}), ...options,
  });
}

type ScriptHandler = { postMessage(value: unknown): void };
declare global {
  interface Window { webkit?: {messageHandlers?: Record<string, ScriptHandler>}; }
}

export function libraryNativeOpener() {
  const handler = window.webkit?.messageHandlers?.gulLibraryOpen;
  if (!handler) return undefined;
  return (value: {origin: string; grant: string; path?: string} | {unavailable: true}) => handler.postMessage(value);
}

export function libraryNativeAction(action: "refresh" | "logout") {
  window.webkit?.messageHandlers?.gulLibraryShell?.postMessage(action);
}

export function connectLibraryFrame(frame: Window, origin: string, announcement_id: string, binding: object, port: MessagePort) {
  frame.postMessage({type: "host.connect", announcement_id, binding}, origin, [port]);
}

export function sendLibraryFrameEvent(port: MessagePort, event: object) {
  port.postMessage(event);
}

// K2 never owns cookies, the Gul session generation, or a loopback grant.
export function createLibraryTransport(request: LibraryRequest, workspace: string, lifecycle: AbortSignal,
  refresh: (event: string) => Promise<void>): HostTransport {
  async function send(input: HostRequest) {
    const signal = AbortSignal.any([lifecycle, input.signal]);
    return request("Console", {
      workspace, method: input.method, path: input.path, passive: input.passive,
      headers: Object.fromEntries(input.headers),
      ...(input.body === undefined ? {} : {body: JSON.parse(input.body as string)}),
    }, {signal});
  }

  function localError(status: number, code = "INVALID_REQUEST") {
    return Response.json({error: {code}}, {status});
  }

  return {
    async request(input) {
      if (input.body !== undefined && (typeof input.body !== "string" || input.method === "GET") ||
          input.passive && input.method !== "GET") return localError(400);
      const path = input.path.split("?")[0] ?? "";
      if (!/^\/api\/v1\/[a-z0-9/-]+$/.test(path) || path.includes("//") ||
          /(?:^|\/)annotations(?:\/|$)/.test(path) || path === "/api/v1/search") return localError(403, "DENIED");
      const headers = [...input.headers.keys()];
      const cas = /\/(?:review|revisit|reader-preference|reading-position)$/.test(path) && input.method === "PUT";
      if (headers.some(header => input.method === "GET" ||
        header !== "content-type" && header !== "idempotency-key" &&
        !(cas && (header === "if-match" || header === "if-none-match")))) return localError(400);

      if (input.method === "PUT" && path.endsWith("/reading-position")) {
        const value = parseObject(input.body);
        if (input.path === path && value && Object.keys(value).length === 4 &&
            value.page_path === null && value.page_query === "" && value.page_fragment === "" && value.opened === true) {
          return send({path: input.path, signal: input.signal, method: "GET", headers: new Headers(), passive: true});
        }
        return localError(403, "DENIED");
      }

      if (input.body !== undefined && !parseObject(input.body)) return localError(400);
      const response = await send(input);
      if (response.ok && path === "/api/v1/capabilities") {
        const envelope = await response.json();
        return Response.json({...envelope, data: {...envelope.data, features: {
          ...envelope.data.features, search: false, annotations: false,
        }}}, {status: response.status, headers: response.headers});
      }
      if (response.status === 400 || response.status === 404) {
        const code = (await response.clone().json().catch(() => null))?.error?.code;
        if (response.status === 400 && code === "CURSOR_MISMATCH") {
          return Response.json({error: {code: "INVALID_REQUEST", details: {reason: "cursor_mismatch"}}}, {status: 400});
        }
        if (response.status === 404 && code === "METADATA_NOT_SUPPLIED") {
          return Response.json({error: {code: "NOT_FOUND", details: {reason: "metadata_not_supplied"}}}, {status: 404});
        }
      }
      return response;
    },
    async identity() {
      const response = await request("ConsoleIdentity", {workspace}, {signal: lifecycle});
      if (response.status === 401) return null;
      if (!response.ok) throw Error("Library identity unavailable");
      return (await response.json()).data as HostIdentity;
    },
    async events({cursor, signal}) {
      const controller = new AbortController();
      const combined = AbortSignal.any([lifecycle, signal, controller.signal]);
      const response = await request("ConsoleEvents", {workspace, after: cursor ?? ""}, {signal: combined});
      if (!response.ok || !response.body || !response.headers.get("Content-Type")?.startsWith("text/event-stream")) return response;
      return new Response(acknowledgeLibraryEvents(response.body, refresh, controller, combined), {
        status: response.status, headers: response.headers,
      });
    },
  };
}

function parseObject(raw: unknown) {
  if (typeof raw !== "string") return undefined;
  try {
    const value: unknown = JSON.parse(raw);
    if (value && typeof value === "object" && !Array.isArray(value)) return value as Record<string, unknown>;
  } catch {}
  return undefined;
}

// Consume one complete frame per pull. A rejected refresh ends the stream
// while K2 still holds its last acknowledged broker position.
export function acknowledgeLibraryEvents(body: ReadableStream<Uint8Array>, refresh: (type: string) => Promise<void>,
  abort: AbortController, lifetime = abort.signal): ReadableStream<Uint8Array> {
  const reader = body.getReader();
  const decoder = new TextDecoder("utf-8", {fatal:true});
  const bytes = new TextEncoder();
  let pending = "";
  const stop = () => {abort.abort(); void reader.cancel().catch(() => {});};
  return new ReadableStream({
    async pull(controller) {
      try {
        let end = pending.indexOf("\n\n");
        while (end < 0) {
          if (pending.length > 16384) throw Error("Library event exceeds limit");
          const chunk = await reader.read();
          if (chunk.done) {controller.close(); return;}
          pending += decoder.decode(chunk.value,{stream:true});
          end = pending.indexOf("\n\n");
        }
        if (end > 16384) throw Error("Library event exceeds limit");
        const frame = pending.slice(0, end + 2);
        pending = pending.slice(end + 2);
        const event = /(?:^|\n)event: (library\.invalidated|resync\.required)\n/.exec(frame)?.[1];
        if (event) await refresh(event);
        if (lifetime.aborted) throw Error("Library stream retired");
        controller.enqueue(bytes.encode(frame));
      } catch {
        stop();
        controller.close();
      }
    },
    cancel: stop,
  }, {highWaterMark: 0});
}
