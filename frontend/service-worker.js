// No response or user content is stored. Every successful navigation and RPC
// reaches the current host; only failed navigations get a fixed offline page.
importScripts("/assets/push-worker.js");
self.addEventListener("install", () => { self.skipWaiting(); });
self.addEventListener("activate", event => { event.waitUntil(self.clients.claim()); });

const offlineHTML = "<!doctype html><html lang=\"ko\"><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Gul · 오프라인</title><main><h1>연결이 끊겼습니다</h1><p>Mac과 네트워크 연결을 확인한 뒤 다시 열어 주세요. 작업을 자동으로 다시 보내지 않습니다.</p><a href=\"/\">Gul 다시 열기</a></main></html>";
function offlineResponse() {
  return new Response(offlineHTML, {status: 503, headers: {
    "Content-Type": "text/html; charset=utf-8",
    "Cache-Control": "no-store",
    "Content-Security-Policy": "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
    "X-Content-Type-Options": "nosniff",
    "Referrer-Policy": "no-referrer",
  }});
}

const librarySavePrefix = "/_gul/library-save/";
const transferID = /^[0-9a-f]{32}$/;
const libraryTransfers = new Map();
const usedLibraryTransfers = new Map();

function isLibrarySavePath(pathname) {
  return pathname === "/cockpit/library" || pathname.startsWith("/cockpit/library/");
}

function librarySaveError() {
  return new Response("Library save unavailable\n", {status: 404, headers: {
    "Content-Type": "text/plain; charset=utf-8", "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff",
  }});
}

self.addEventListener("message", event => {
  const {data, source, ports} = event;
  if (data?.type !== "gul.library-save" || !transferID.test(data.id ?? "") || ports.length !== 1 ||
      source?.type !== "window" || source.frameType !== "top-level") return;
  const url = new URL(source.url);
  const now = Date.now();
  for (const [id, expires] of usedLibraryTransfers) {
    if (expires <= now) usedLibraryTransfers.delete(id);
  }
  if (url.origin !== self.location.origin || !url.hostname.endsWith(".ts.net") || !isLibrarySavePath(url.pathname) ||
      libraryTransfers.size + usedLibraryTransfers.size >= 32 ||
      libraryTransfers.has(data.id) || usedLibraryTransfers.has(data.id)) return;
  const port = ports[0];
  const transfer = {client: source.id, port, expires: Date.now() + 5000};
  libraryTransfers.set(data.id, transfer);
  const discard = () => {
    if (libraryTransfers.get(data.id) !== transfer) return;
    libraryTransfers.delete(data.id);
    clearTimeout(transfer.timer);
    port.close();
  };
  port.onmessage = ({data}) => { if (data === "cancel") discard(); };
  transfer.timer = setTimeout(discard, 5000);
  port.postMessage("registered");
});

async function saveLibraryNavigation(event, url) {
  const id = url.pathname.slice(librarySavePrefix.length);
  const site = event.request.headers.get("Sec-Fetch-Site");
  if (!transferID.test(id) || url.search || event.request.mode !== "navigate" ||
      event.request.destination && event.request.destination !== "document" || site && site !== "same-origin") return librarySaveError();
  const transfer = libraryTransfers.get(id);
  // Some engines omit the replacing client ID on navigation. Keep the
  // short-lived ID private and validate the registering client in either case.
  if (!transfer || transfer.expires <= Date.now() ||
      event.replacesClientId && event.replacesClientId !== transfer.client) return librarySaveError();
  const source = await self.clients.get(transfer.client);
  if (!source || !isLibrarySavePath(new URL(source.url).pathname) ||
      transfer.expires <= Date.now() || libraryTransfers.get(id) !== transfer) return librarySaveError();
  libraryTransfers.delete(id);
  usedLibraryTransfers.set(id, transfer.expires);
  clearTimeout(transfer.timer);
  const port = transfer.port;
  return new Promise(resolve => {
    function finish(response) {
      clearTimeout(timeout);
      port.close();
      resolve(response);
    }
    function fail() {
      port.postMessage("failed");
      finish(new Response(null, {status: 204, headers: {"Cache-Control": "no-store"}}));
    }
    const timeout = setTimeout(fail, 15000);
    port.onmessage = ({data}) => {
      if (data?.type !== "attachment" || !(data.body instanceof ReadableStream) ||
          !/^attachment; filename=.+; filename\*=UTF-8''[^\r\n]+$/i.test(data.disposition ?? "") ||
          data.length !== null && !/^\d+$/.test(data.length)) {
        if (data?.body instanceof ReadableStream) void data.body.cancel().catch(() => {});
        fail();
        return;
      }
      const headers = {
        "Content-Type": "application/octet-stream", "Content-Disposition": data.disposition,
        "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
      };
      if (data.length !== null) headers["Content-Length"] = data.length;
      let response;
      try {
        response = new Response(data.body, {headers});
      } catch {
        void data.body.cancel().catch(() => {});
        fail();
        return;
      }
      port.postMessage("accepted");
      finish(response);
    };
    port.postMessage("start");
  });
}

self.addEventListener("fetch", event => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin) return;
  if (url.pathname.startsWith(librarySavePrefix)) {
    event.respondWith(saveLibraryNavigation(event, url));
    return;
  }
  if (url.pathname === "/cockpit/library/view" || url.pathname.startsWith("/cockpit/library/route/")) return;
  if (event.request.mode === "navigate" && !url.pathname.startsWith("/gul.")) {
    event.respondWith(fetch(event.request).catch(() => offlineResponse()));
  } else if (url.pathname.startsWith("/assets/") || url.pathname.startsWith("/icons/")) {
    event.respondWith(fetch(event.request));
  }
});

function checkedPayload(value) {
  if (!value || typeof value !== "object" || Array.isArray(value) ||
      Object.keys(value).sort().join(",") !== "k,s,v" || value.v !== 1 ||
      !["approval", "done", "failed"].includes(value.k) ||
      typeof value.s !== "string" || !/^[A-Za-z0-9_-]{1,256}$/.test(value.s)) return undefined;
  return {v: 1, k: value.k, s: value.s};
}
self.addEventListener("push", event => {
  let payload;
  try {
    const text = event.data?.text();
    if (!text || new TextEncoder().encode(text).length > 512) return;
    payload = checkedPayload(JSON.parse(text));
  } catch { return; }
  if (!payload) return;
  const title = payload.k === "approval" ? "Gul · 확인 요청" : payload.k === "failed" ? "Gul · 상태 확인" : "Gul · 세션 알림";
  event.waitUntil(Promise.all([
    self.registration.showNotification(title, {
      body: "세션의 최신 상태를 확인해 주세요.",
      icon: "/icons/gul-192.png",
      tag: "gul:" + payload.s,
      renotify: true,
      data: payload,
    }),
    self.gulAttentionBadge(),
  ]));
});
self.addEventListener("notificationclick", event => {
  event.notification.close();
  const payload = checkedPayload(event.notification.data);
  if (!payload) return;
  const route = new URL("/s/" + encodeURIComponent(payload.s), self.location.origin).href;
  event.waitUntil((async () => {
    // Existing app windows may contain unsaved work. Let the browser open the
    // notification target without navigating any existing WindowClient.
    await self.clients.openWindow(route);
  })());
});
