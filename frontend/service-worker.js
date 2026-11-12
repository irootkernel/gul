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
self.addEventListener("fetch", event => {
  const url = new URL(event.request.url);
  if (event.request.method !== "GET" || url.origin !== self.location.origin) return;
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
