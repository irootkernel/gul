type LibraryOperation = "Grant" | "Open" | "Renew" | "Close" | "Watch" | "Context" | "ContextStage";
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

type CockpitOperation = "Invoke" | "Download" | "Watch";
type CockpitInit = Pick<RequestInit, "signal"> & {range?: string; ifRange?: string};
export type LibraryCockpitRequest = (operation: CockpitOperation, input: object, init?: CockpitInit) => Promise<Response>;

export function requestLibraryCockpit(operation: CockpitOperation, input: object, headers: Record<string, string>, init?: CockpitInit) {
  return fetch("/gul.v2.Cockpit/" + operation, {
    method: "POST", mode: "same-origin", credentials: "same-origin", cache: "no-store", redirect: "error",
    headers: {"Content-Type": "application/json", ...headers,
      ...(init?.range ? {"Range": init.range} : {}), ...(init?.ifRange ? {"If-Range": init.ifRange} : {})},
    body: JSON.stringify(input),
    ...(init?.signal ? {signal: init.signal} : {}),
  });
}
