import {expect, test} from "bun:test";
import {
  addGap, composeArea, emptyEventLog, eventLimit, eventRows, groupBy, mergeEvents, parseEventsPage, parseJob, parseJobs,
  parseLock, parseLocks, parseMore, parsePage, parseResource, parseResources, ShapeError, type JobEvent,
} from "./resources-model";
import type {ToolHealthState} from "./tool-health";
import {jobDoc, lockDoc, resourceDoc} from "../browser/resources-fixture";

test("lists keep their returned order, even against queue_position and sequence", () => {
  const jobs = parseJobs({jobs: [jobDoc("b", "queued", {queue_position: 2}), jobDoc("a", "queued", {queue_position: 1}),
    jobDoc("c", "running", {receipt: {...jobDoc("c", "running").receipt, resource_id: null}})]});
  expect(jobs.map(job => job.receipt.job_id)).toEqual(["b", "a", "c"]);
  const locks = parseLocks({requests: [lockDoc(5, "queued"), lockDoc(2, "queued"), lockDoc(9, "granted", {lock_id: "lock-b"})]});
  expect(locks.map(lock => lock.sequence)).toEqual([5, 2, 9]);
  expect(groupBy(locks, lock => lock.lock_id ?? "").map(([id, rows]) => [id, rows.map(row => row.sequence)]))
    .toEqual([["lock-a", [5, 2]], ["lock-b", [9]]]);
  expect(groupBy(jobs, job => job.receipt.resource_id ?? "").map(([id]) => id)).toEqual(["e26-local", ""]);
  expect(parseResources({}).length).toBe(0);
});

test("multi-ref rows keep every ref in order", () => {
  const refs = ["aq:git:repo:" + "a".repeat(64), "aq:podway:workspace:x", "aq:git:repo:" + "b".repeat(64)];
  expect(parseJob(jobDoc("j", "running", {context_refs: refs})).context_refs).toEqual(refs);
  expect(parseLock(lockDoc(1, "granted", {context_refs: refs})).context_refs).toEqual(refs);
});

test("the closed DTOs parse the full field sets and reject wrong shapes", () => {
  expect(parseResource(resourceDoc)).toEqual(resourceDoc);
  expect(parseResource({...resourceDoc, unknown_key: {nested: true}})).toEqual(resourceDoc);
  const job = jobDoc("j", "running", {queue_position: 4});
  expect(parseJob(job)).toEqual(job as never);
  const lock = lockDoc(3, "granted", {forced: false});
  expect(parseLock(lock)).toEqual(lock as never);
  const bad: [string, () => unknown][] = [
    ["unsafe integer", () => parseResource({...resourceDoc, capacity: 2 ** 53})],
    ["fractional", () => parseResource({...resourceDoc, occupancy: 1.5})],
    ["string number", () => parseResource({...resourceDoc, capacity: "2"})],
    ["number string", () => parseResource({...resourceDoc, availability: 1})],
    ["missing id", () => parseResource({...resourceDoc, resource_id: null})],
    ["receipt type", () => parseJob({...job, receipt: []})],
    ["receipt job_revision", () => parseJob({...job, receipt: {...job.receipt, job_revision: -0.5}})],
    ["admission type", () => parseJob({...job, receipt: {...job.receipt, admission: "x"}})],
    ["refs type", () => parseJob({...job, context_refs: "aq:git:repo:x"})],
    ["ref member", () => parseLock({...lock, context_refs: [1]})],
    ["forced type", () => parseLock({...lock, forced: "yes"})],
    ["sequence", () => parseLock({...lock, sequence: Number.MAX_VALUE})],
    ["rows type", () => parseJobs({jobs: {}})],
    ["page without cursor", () => parsePage({})],
    ["page empty cursor", () => parsePage({next_cursor: ""})],
    ["page number cursor", () => parsePage({next_cursor: 4})],
    ["event cursor", () => parseEventsPage({events: [{cursor: -1, kind: "started"}]})],
    ["event unsafe cursor", () => parseEventsPage({events: [{cursor: 2 ** 53, kind: "started"}]})],
    ["next cursor", () => parseEventsPage({events: [], next_cursor: "7"})],
    ["more type", () => parseMore({more: "true"})],
  ];
  for (const [name, parse] of bad) expect(parse, name).toThrow(ShapeError);
  expect(parseMore({})).toBe(false);
  expect(parseMore({more: false})).toBe(false);
  expect(parseMore({more: true})).toBe(true);
  expect(parsePage(undefined)).toBeUndefined();
  expect(parsePage({next_cursor: "opaque"})).toBe("opaque");
});

const event = (cursor: number, kind = "progress"): JobEvent =>
  ({cursor, kind, verdict: null, cleanup_outcome: null, reason: null, from: null});

test("events merge by cursor, keep the newest 2000 and order gap rows", () => {
  let log = mergeEvents(emptyEventLog, [event(5), event(6)]);
  log = mergeEvents(log, [event(6, "started"), event(7)]);
  expect([...log.events.keys()].sort((a, b) => a - b)).toEqual([5, 6, 7]);
  expect(log.events.get(6)?.kind).toBe("started");
  log = addGap(log, {after: 7, before: 12});
  log = mergeEvents(log, [event(13)]);
  expect(eventRows(log).map(row => row.kind === "gap" ? `gap${row.gap.after}` : row.event.cursor)).toEqual([5, 6, 7, "gap7", 13]);

  const many = Array.from({length: eventLimit + 5}, (_, i) => event(i));
  const capped = mergeEvents(addGap(emptyEventLog, {after: 2, before: 4}), many);
  expect(capped.events.size).toBe(eventLimit);
  expect(capped.omitted).toBe(5);
  expect(Math.min(...capped.events.keys())).toBe(5);
  expect(capped.gaps).toEqual([]);
  expect(parseEventsPage({events: [{cursor: 8, kind: "finished", payload: {verdict: "passed", cleanup_outcome: "clean", reason: "done"}}],
    more: true, next_cursor: 8, current_cursor: 20})).toEqual({
    events: [{cursor: 8, kind: "finished", verdict: "passed", cleanup_outcome: "clean", reason: "done", from: null}],
    more: true, next_cursor: 8, current_cursor: 20,
  });
});

test("area composition follows rules 1–6 in order", () => {
  const watch = (connection: Parameters<typeof composeArea>[1]["connection"], sawFrame = true, failure?: "denied" | "unavailable") =>
    ({connection, sawFrame, failure});
  for (const stop of ["unregistered", "disabled", "absent", "incompatible", "remoteHidden"] as ToolHealthState[]) {
    expect(composeArea(stop, watch("live"))).toBe(stop as never);
  }
  expect(composeArea("usable", watch("incompatibleOpen"))).toBe("incompatible");
  expect(composeArea("usable", watch("incompatibleClosed"))).toBe("incompatible");
  // Data loaded, then an in-place outage or a live loss: unavailable (rv1 F3).
  expect(composeArea("usable", watch("outage"))).toBe("unavailable");
  expect(composeArea("usable", watch("waiting"))).toBe("unavailable");
  expect(composeArea("usable", watch("busy"))).toBe("busy");
  expect(composeArea("unavailable", watch("connecting", false))).toBe("unavailable");
  expect(composeArea("busy", watch("connecting", false))).toBe("busy");
  expect(composeArea("unavailable", watch("live", true))).toBe("ready");
  expect(composeArea("usable", watch("idle", false, "denied"))).toBe("denied");
  expect(composeArea("usable", watch("idle", false, "unavailable"))).toBe("unavailable");
  expect(composeArea("loading", watch("idle", false))).toBe("loading");
  expect(composeArea("usable", watch("live"))).toBe("ready");
});
