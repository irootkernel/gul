import {test, expect} from "bun:test";
import fs from "node:fs";
import vm from "node:vm";

function worker() {
  const handlers = new Map(), notifications = [], opened = [], navigated = [];
  let badges = 0, fetches = 0, windows = [], response = new Response("online", {status: 200}), rejected = false;
  const self = {
    location: {origin: "https://gul.example"},
    skipWaiting() {},
    registration: {showNotification: async (title, options) => {notifications.push({title, options});}},
    clients: {claim: async () => {}, matchAll: async () => windows, openWindow: async route => {opened.push(route);}},
    addEventListener: (kind, handler) => handlers.set(kind, handler),
  };
  const context = vm.createContext({self, navigator: {setAppBadge: async () => {badges++;}},
    URL, Response, TextEncoder,
    fetch: async () => {fetches++;if (rejected) throw new Error("offline");return response;},
    importScripts: name => {
      expect(name).toBe("/assets/push-worker.js");
      vm.runInContext(fs.readFileSync(new URL("./src/platform/push-worker.js", import.meta.url), "utf8"), context);
    },
  });
  vm.runInContext(fs.readFileSync(new URL("./service-worker.js", import.meta.url), "utf8"), context);
  return {
    notifications, opened, navigated, badges: () => badges, fetches: () => fetches,
    windows: value => {windows = value.map(client => ({...client,navigate: async route => {navigated.push({from: client.url, to: route});return client;}}));},
    network: (value, fail = false) => {response = value;rejected = fail;},
    async push(value) {
      let pending;
      handlers.get("push")({data: {text: () => value}, waitUntil: value => {pending = value;}});
      await pending;
    },
    async click(data) {
      let pending, closed = false;
      handlers.get("notificationclick")({notification: {data, close: () => {closed = true;}},waitUntil: value => {pending = value;}});
      await pending;return closed;
    },
    async request(request) {
      let pending;
      handlers.get("fetch")({request, respondWith: value => {pending = value;}});
      return pending ? await pending : undefined;
    },
  };
}
test("worker accepts only the bounded minimal schema and sets a content-free attention badge", async () => {
  const w = worker();
  for (const kind of ["approval", "done", "failed"]) await w.push(JSON.stringify({v: 1, k: kind, s: "session-1"}));
  expect(w.notifications).toHaveLength(3);
  expect(w.badges()).toBe(3);
  for (const {options} of w.notifications) {
    expect(Object.keys(options.data).sort()).toEqual(["k", "s", "v"]);
    expect(options.body).toBe("세션의 최신 상태를 확인해 주세요.");
    expect(options.actions).toBeUndefined();
  }
  for (const value of [
    "{bad", "null", "[]", JSON.stringify({v: 2, k: "done", s: "session-1"}),
    JSON.stringify({v: 1, k: "unknown", s: "session-1"}),
    JSON.stringify({v: 1, k: "done", s: "../secret"}),
    JSON.stringify({v: 1, k: "done", s: "s".repeat(257)}),
    JSON.stringify({v: 1, k: "done", s: "session-1", prompt: "protected-command-path-canary"}),
    " ".repeat(513),
  ]) await w.push(value);
  expect(w.notifications).toHaveLength(3);
});
test("notification clicks open only a checked same-origin session and preserve existing windows", async () => {
  const w = worker();
  const editing = {url: "https://gul.example/new"};
  const sameSession = {url: "https://gul.example/s/session-1"};
  w.windows([editing, sameSession, {url: "https://other.example/"}]);
  expect(await w.click({v: 1, k: "approval", s: "session-1"})).toBe(true);
  expect(w.opened).toEqual(["https://gul.example/s/session-1"]);
  expect(w.navigated).toHaveLength(0);
  await w.click({v: 1, k: "done", s: "https://evil.example"});
  await w.click({v: 1, k: "done", s: "session-1", url: "https://evil.example"});
  expect(w.opened).toHaveLength(1);expect(w.fetches()).toBe(0);
});
test("offline is a fixed secured navigation response; API and authentication errors survive", async () => {
  const w = worker();const navigation = {method: "GET",mode: "navigate",url: "https://gul.example/s/session-1"};
  w.network(undefined, true);
  const offline = await w.request(navigation);
  expect(offline.status).toBe(503);
  expect(offline.headers.get("content-type")).toBe("text/html; charset=utf-8");
  expect(offline.headers.get("cache-control")).toBe("no-store");
  expect(offline.headers.get("content-security-policy")).toBe("default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'");
  expect(offline.headers.get("x-content-type-options")).toBe("nosniff");
  expect(offline.headers.get("referrer-policy")).toBe("no-referrer");
  const body = await offline.text();
  expect(body).toContain("연결이 끊겼습니다");
  expect(body).not.toMatch(/<script|protected-command-path-canary/);
  expect(await w.request({...navigation,url: "https://gul.example/gul.v2.PushService/GetVapidKey"})).toBeUndefined();
  expect(await w.request({...navigation,method: "POST",mode: "cors"})).toBeUndefined();
  expect(await w.request({...navigation,url: "https://other.example/"})).toBeUndefined();
  w.network(new Response("authentication required", {status: 401}));
  const auth = await w.request(navigation);
  expect(auth.status).toBe(401);expect(await auth.text()).toBe("authentication required");
});
