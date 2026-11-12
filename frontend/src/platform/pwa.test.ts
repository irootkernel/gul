import {afterEach, expect, test} from "bun:test";
import {pushRegistration, subscriptionKeys, UnsupportedPushService} from "./pwa";

const originalNavigator = Object.getOwnPropertyDescriptor(globalThis, "navigator");
const originalLocation = Object.getOwnPropertyDescriptor(globalThis, "location");
afterEach(() => {
  for (const [key, descriptor] of [["navigator", originalNavigator], ["location", originalLocation]] as const) {
    if (descriptor) Object.defineProperty(globalThis, key, descriptor);
    else Reflect.deleteProperty(globalThis, key);
  }
});
test("unsupported vendor subscriptions have a distinct recoverable category", () => {
  for (const endpoint of ["https://notify.windows.example/channel", "https://fcm.googleapis.com.evil.example/channel"]) {
    const subscription = {endpoint, getKey: () => new Uint8Array(65).buffer} as unknown as PushSubscription;
    expect(() => subscriptionKeys(subscription)).toThrow(UnsupportedPushService);
  }
});
test("failed worker activation cannot leave notification controls waiting forever", async () => {
  Object.defineProperty(globalThis, "location", {configurable: true, value: {origin: "https://gul.invalid"}});
  Object.defineProperty(globalThis, "navigator", {configurable: true, value: {
    serviceWorker: {getRegistration: async () => undefined, ready: new Promise(() => {})},
  }});
  await expect(pushRegistration()).rejects.toThrow("notification worker unavailable");
}, 15_000);
