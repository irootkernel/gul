// Copied into the checked bundle for the classic service worker. Browser
// badging stays in the platform boundary and carries no message count or text.
self.gulAttentionBadge = async function () {
  if (typeof navigator.setAppBadge === "function") {
    try { await navigator.setAppBadge(); } catch {}
  }
};
