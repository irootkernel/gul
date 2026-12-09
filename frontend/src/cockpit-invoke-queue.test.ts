import {expect, test} from "bun:test";
import {fakeTimers} from "../browser/resources-fixture";
import {budgetRetryDelays, createCockpitInvokeQueue, InvokeQueueFull, invokeQueueLimit} from "./cockpit-invoke-queue";
import type {CockpitInputs} from "./platform/library-transport";

type Call = {input: CockpitInputs["Invoke"]; signal: AbortSignal; resolve(r: Response): void; reject(e: unknown): void};
function fakeRequest() {
  const calls: Call[] = [];
  let active = 0, peak = 0;
  const request = ((_operation: string, input: CockpitInputs["Invoke"], signal: AbortSignal) => new Promise<Response>((resolve, reject) => {
    active++;
    peak = Math.max(peak, active);
    const done = () => { active--; };
    signal.addEventListener("abort", () => { done(); reject(signal.reason); }, {once: true});
    calls.push({input, signal, resolve: r => { done(); resolve(r); }, reject: e => { done(); reject(e); }});
  })) as never;
  return {request, calls, active: () => active, peak: () => peak};
}

const read = (operation: string) => ({tool: "haepari", operation, arguments: {}}) as unknown as CockpitInputs["Invoke"];
const op = (call: Call) => (call.input as {operation: string}).operation;
const gulBudget = () => Response.json({code: "resource_exhausted", message: "budget"}, {status: 429});

test("one request in flight while a Watch is open, two otherwise", async () => {
  const timers = fakeTimers(), fake = fakeRequest();
  const queue = createCockpitInvokeQueue(fake.request, timers);
  const signal = new AbortController().signal;
  const results = ["a", "b", "c", "d"].map(name => queue.invoke("list", read(name), signal));
  await timers.flush();
  expect(fake.calls.length).toBe(2);
  const release = queue.watchOpened();
  fake.calls[0]!.resolve(Response.json({}));
  fake.calls[1]!.resolve(Response.json({}));
  await timers.flush();
  expect(fake.calls.length).toBe(3);
  expect(fake.active()).toBe(1);
  fake.calls[2]!.resolve(Response.json({}));
  await timers.flush();
  expect(fake.active()).toBe(1);
  release();
  release();
  fake.calls[3]!.resolve(Response.json({}));
  await Promise.all(results);
  expect(queue.stats()).toMatchObject({inFlight: 0, queued: 0, maxInFlight: 2});

  const watched = createCockpitInvokeQueue(fakeRequest().request, timers);
  const second = fakeRequest();
  const one = createCockpitInvokeQueue(second.request, timers);
  one.watchOpened();
  for (let i = 0; i < 10; i++) void one.invoke(i % 2 ? "join" : "list", read(String(i)), signal);
  for (let i = 0; i < 10; i++) {
    await timers.flush();
    second.calls[i]!.resolve(Response.json({}));
  }
  await timers.flush();
  expect(second.peak()).toBe(1);
  expect(one.stats().maxInFlight).toBe(1);
  expect(watched.stats().maxInFlight).toBe(0);
});

test("classes run in priority order and FIFO within a class", async () => {
  const timers = fakeTimers(), fake = fakeRequest();
  const queue = createCockpitInvokeQueue(fake.request, timers);
  queue.watchOpened();
  const signal = new AbortController().signal;
  const blocker = queue.invoke("join", read("blocker"), signal);
  for (const [cls, name] of [["join", "j1"], ["backfill", "b1"], ["inspect", "i1"], ["list", "l1"], ["join", "j2"], ["list", "l2"], ["backfill", "b2"], ["inspect", "i2"]] as const) {
    void queue.invoke(cls, read(name), signal);
  }
  await timers.flush();
  const order: string[] = [];
  for (let i = 0; i < 9; i++) {
    const call = fake.calls[i]!;
    order.push(op(call));
    call.resolve(Response.json({}));
    await timers.flush();
  }
  await blocker;
  expect(order).toEqual(["blocker", "l1", "l2", "i1", "i2", "b1", "b2", "j1", "j2"]);
});

test("a Gul budget 429 retries at 250, 500 and 1000 ms at the head of its class, then surfaces readable", async () => {
  const timers = fakeTimers(), fake = fakeRequest();
  const queue = createCockpitInvokeQueue(fake.request, timers);
  queue.watchOpened();
  const signal = new AbortController().signal;
  const first = queue.invoke("list", read("first"), signal);
  const second = queue.invoke("list", read("second"), signal);
  await timers.flush();
  fake.calls[0]!.resolve(gulBudget());
  await timers.flush();
  // "second" runs while "first" waits; then "first" retries ahead of later list entries.
  expect(op(fake.calls[1]!)).toBe("second");
  const third = queue.invoke("list", read("third"), signal);
  expect(timers.pending()).toEqual([budgetRetryDelays[0]]);
  await timers.advance(250);
  fake.calls[1]!.resolve(Response.json({ok: 2}));
  await timers.flush();
  expect(op(fake.calls[2]!)).toBe("first");
  const waits: number[] = [];
  const firstCalls = () => fake.calls.filter(call => op(call) === "first");
  for (const delay of [500, 1000]) {
    firstCalls().at(-1)!.resolve(gulBudget());
    await timers.flush();
    waits.push(...timers.pending());
    // The slot is free while "first" waits, so "third" runs meanwhile.
    fake.calls.find(call => op(call) === "third")?.resolve(Response.json({}));
    await timers.advance(delay);
    expect(op(fake.calls.at(-1)!)).toBe("first");
  }
  expect(waits).toEqual([500, 1000]);
  firstCalls().at(-1)!.resolve(gulBudget());
  const surfaced = await first;
  expect(surfaced.status).toBe(429);
  expect(await surfaced.json()).toMatchObject({code: "resource_exhausted"});
  expect(timers.pending()).toEqual([]);
  expect(queue.stats().budgetRetries).toBe(3);
  expect(firstCalls()).toHaveLength(4);
  expect((await second).status).toBe(200);
  expect((await third).status).toBe(200);
});

test("a tool 429 passes through untouched and stays readable", async () => {
  const timers = fakeTimers(), fake = fakeRequest();
  const queue = createCockpitInvokeQueue(fake.request, timers);
  const result = queue.invoke("join", read("runs"), new AbortController().signal);
  await timers.flush();
  fake.calls[0]!.resolve(Response.json({code: "mulgae_cadence", class: "unavailable", retryable: true},
    {status: 429, headers: {"Retry-After": "17"}}));
  const response = await result;
  expect(response.headers.get("Retry-After")).toBe("17");
  expect(await response.json()).toEqual({code: "mulgae_cadence", class: "unavailable", retryable: true});
  expect(fake.calls).toHaveLength(1);
  expect(timers.pending()).toEqual([]);
  expect(queue.stats().budgetRetries).toBe(0);
});

test("aborting a queued entry removes it with AbortError; a retrying entry also stops", async () => {
  const timers = fakeTimers(), fake = fakeRequest();
  const queue = createCockpitInvokeQueue(fake.request, timers);
  queue.watchOpened();
  const live = new AbortController(), queued = new AbortController();
  const running = queue.invoke("list", read("running"), live.signal);
  const waiting = queue.invoke("list", read("waiting"), queued.signal);
  await timers.flush();
  expect(queue.stats().queued).toBe(1);
  queued.abort();
  await expect(waiting).rejects.toMatchObject({name: "AbortError"});
  expect(queue.stats().queued).toBe(0);
  fake.calls[0]!.resolve(gulBudget());
  await timers.flush();
  expect(timers.pending()).toEqual([250]);
  live.abort();
  await expect(running).rejects.toMatchObject({name: "AbortError"});
  expect(timers.pending()).toEqual([]);
  expect(fake.calls).toHaveLength(1);
  const already = new AbortController();
  already.abort();
  await expect(queue.invoke("list", read("late"), already.signal)).rejects.toMatchObject({name: "AbortError"});
});

test("at most 64 entries wait; the next is refused as busy", async () => {
  const timers = fakeTimers(), fake = fakeRequest();
  const queue = createCockpitInvokeQueue(fake.request, timers);
  queue.watchOpened();
  const signal = new AbortController().signal;
  void queue.invoke("list", read("running"), signal);
  for (let i = 0; i < invokeQueueLimit; i++) void queue.invoke("backfill", read(String(i)), signal);
  await timers.flush();
  expect(queue.stats().queued).toBe(64);
  await expect(queue.invoke("list", read("overflow"), signal)).rejects.toBeInstanceOf(InvokeQueueFull);
  expect(fake.calls).toHaveLength(1);
});
