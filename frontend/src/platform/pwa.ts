export class UnsupportedPushService extends Error { constructor() { super("unsupported notification service"); } }

export type PushSupport = "ready" | "install" | "unsupported";
type BadgingNavigator = Navigator & {setAppBadge?: (count?: number) => Promise<void>;clearAppBadge?: () => Promise<void>;standalone?: boolean};

export function pushSupport(): PushSupport {
  if (typeof window === "undefined" || typeof navigator === "undefined") return "unsupported";
  const ios = /iPad|iPhone|iPod/.test(navigator.userAgent) || navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1;
  const standalone = window.matchMedia("(display-mode: standalone)").matches || (navigator as BadgingNavigator).standalone === true;
  if (ios && !standalone) return "install";
  return window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window ? "ready" : "unsupported";
}

export function registerWorker(): void {
  if ("serviceWorker" in navigator && location.protocol === "https:") {
    void navigator.serviceWorker.register("/service-worker.js", {scope: "/"}).catch(() => {});
  }
}
export async function pushRegistration(): Promise<ServiceWorkerRegistration> {
  const current = await navigator.serviceWorker.getRegistration("/");
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    const registration = await Promise.race([
      current?.active ? Promise.resolve(current) : navigator.serviceWorker.ready,
      new Promise<never>((_resolve, reject) => {timer = setTimeout(() => reject(new Error("notification worker unavailable")), 10_000);}),
    ]);
    if (!registration.active || registration.scope !== new URL("/", location.origin).href) throw new Error("notification worker unavailable");
    return registration;
  } finally {clearTimeout(timer);}
}
export function notificationPermission(): NotificationPermission {
  return typeof Notification === "undefined" ? "default" : Notification.permission;
}
// The caller invokes this directly from its click handler, before any await/RPC.
export function requestNotificationPermission(): Promise<NotificationPermission> {
  return Notification.requestPermission();
}
export function enablePush(registration: ServiceWorkerRegistration, publicKey: Uint8Array): Promise<PushSubscription> {
  return registration.pushManager.subscribe({userVisibleOnly: true, applicationServerKey: new Uint8Array(publicKey)});
}
export function currentPushSubscription(registration: ServiceWorkerRegistration): Promise<PushSubscription | null> {
  return registration.pushManager.getSubscription();
}
export function disablePush(subscription: PushSubscription): Promise<boolean> {
  return subscription.unsubscribe();
}
export function subscriptionKeys(subscription: PushSubscription): {endpoint: string;publicKey: Uint8Array;authSecret: Uint8Array} {
  let endpoint: URL;
  try {endpoint = new URL(subscription.endpoint);} catch {throw new UnsupportedPushService();}
  if (endpoint.protocol !== "https:" || endpoint.username || endpoint.password ||
      !["web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com"].includes(endpoint.hostname) ||
      endpoint.port && endpoint.port !== "443") throw new UnsupportedPushService();
  const publicKey = subscription.getKey("p256dh"), authSecret = subscription.getKey("auth");
  if (!publicKey || !authSecret || publicKey.byteLength !== 65 || authSecret.byteLength !== 16) throw new Error("notification keys unavailable");
  return {endpoint: subscription.endpoint,publicKey: new Uint8Array(publicKey),authSecret: new Uint8Array(authSecret)};
}
export async function attentionBadge(attention: boolean, complete: boolean): Promise<void> {
  const badge = navigator as BadgingNavigator;
  try {
    if (attention && badge.setAppBadge) await badge.setAppBadge();
    else if (complete && badge.clearAppBadge) await badge.clearAppBadge();
  } catch {}
}
