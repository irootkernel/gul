import {expect, spyOn, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {DeltaKind, WatchResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";
import {StreamController} from "./read-stream";

test("stream retry uses bounded backoff, resets on data and wakes on visibility without replay", async () => {
  const timers = new Map<number, {delay: number; run: () => void}>();
  let next = 0, opens = 0, release: (() => void) | undefined;
  const delays: number[] = [];
  const timeout = spyOn(globalThis, "setTimeout").mockImplementation(((run: () => void, delay = 0) => {
    const id = ++next;
    timers.set(id, {delay, run});
    return id;
  }) as typeof setTimeout);
  const clear = spyOn(globalThis, "clearTimeout").mockImplementation(((id: number) => {timers.delete(Number(id));}) as typeof clearTimeout);
  const originalFrame = Object.getOwnPropertyDescriptor(globalThis, "requestAnimationFrame");
  const originalCancelFrame = Object.getOwnPropertyDescriptor(globalThis, "cancelAnimationFrame");
  let frame: FrameRequestCallback | undefined;
  Object.defineProperty(globalThis, "requestAnimationFrame", {configurable: true, value: (callback: FrameRequestCallback) => {frame = callback; return 1;}});
  Object.defineProperty(globalThis, "cancelAnimationFrame", {configurable: true, value: () => {frame = undefined;}});
  let secondFrame: (() => void) | undefined;
  const clients = {events: {async *watch(_request: unknown, options: {signal: AbortSignal}) {
    opens++;
    if (opens <= 6) throw Error("disconnected");
    yield create(WatchResponseSchema, {kind: DeltaKind.HEARTBEAT});
    if (opens === 8) {
      await new Promise<void>(resolve => {secondFrame = resolve; options.signal.addEventListener("abort", () => resolve(), {once: true});});
      if (options.signal.aborted) return;
      yield create(WatchResponseSchema, {kind: DeltaKind.HEARTBEAT});
    }
    await new Promise<void>(resolve => {release = resolve; options.signal.addEventListener("abort", () => resolve(), {once: true});});
  }}} as unknown as ReadClients;
  const connected: boolean[] = [];
  const updates: Array<{size: number; resync: boolean; reconnect: boolean}> = [];
  const controller = new StreamController(clients, (changes, resync, reconnect) => {
    updates.push({size: changes.size, resync, reconnect});
  }, value => connected.push(value));
  const flush = async () => {for (let i = 0; i < 16; i++) await Promise.resolve();};
  const flushFrame = () => {
    const pending = frame;
    frame = undefined;
    pending?.(0);
  };
  const retry = () => [...timers.entries()].find(([, t]) => t.delay !== 45000);
  try {
    controller.start();
    for (const expected of [1000, 2000, 5000, 10000, 30000, 30000]) {
      await flush();
      const pending = retry();
      expect(pending?.[1].delay).toBe(expected);
      delays.push(pending![1].delay);
      timers.delete(pending![0]); pending![1].run();
    }
    await flush();
    expect(opens).toBe(7);
    expect(connected.at(-1)).toBe(true);
    flushFrame();
    expect(updates).toEqual([{size: 0, resync: false, reconnect: true}]);
    release!();
    await flush();
    expect(retry()?.[1].delay).toBe(1000);
    controller.visible();
    await flush();
    expect(opens).toBe(8);
    expect(connected.at(-1)).toBe(true);
    flushFrame();
    expect(updates).toEqual([
      {size: 0, resync: false, reconnect: true},
      {size: 0, resync: false, reconnect: true},
    ]);
    secondFrame?.();
    await flush();
    expect(frame).toBeUndefined();
    controller.stop();
    await flush();
    expect(opens).toBe(8);
    expect(timers.size).toBe(0);
    expect(delays).toEqual([1000, 2000, 5000, 10000, 30000, 30000]);
  } finally {
    controller.stop();
    await flush();
    timeout.mockRestore(); clear.mockRestore();
    if (originalFrame) Object.defineProperty(globalThis, "requestAnimationFrame", originalFrame);
    else Reflect.deleteProperty(globalThis, "requestAnimationFrame");
    if (originalCancelFrame) Object.defineProperty(globalThis, "cancelAnimationFrame", originalCancelFrame);
    else Reflect.deleteProperty(globalThis, "cancelAnimationFrame");
  }
});
