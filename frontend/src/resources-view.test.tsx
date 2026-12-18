import {expect, test} from "bun:test";
import {readdirSync, readFileSync} from "node:fs";
import {join} from "node:path";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {jobDoc, lockDoc, resourceDoc} from "../browser/resources-fixture";
import {observationCopy, resourcesCopy as copy} from "./i18n/ko";
import type {ObservedErrorMetadata} from "./components/error-card";
import type {ReadClients} from "./read-clients";
import type {Attribution} from "./resources-holder-join";
import {addGap, emptyEventLog, mergeEvents, parseJob, parseLock, parseResource, type AreaState} from "./resources-model";
import {ResourcesObservation, ResourcesView, type ResourcesObservationProps} from "./resources-view";
import {initialResources, type ResourcesState, type Section} from "./resources-watch";
import type {WorkspaceRefs} from "./workspace-refs";

const observed_at = "2026-12-10T00:00:05Z";
const repoA = "aq:git:repo:" + "a".repeat(64), repoC = "aq:git:repo:" + "c".repeat(64);
const holder = "mulgae:s_0190f000-0000-7000-8000-000000000001:r_0190f000-0000-7000-8000-000000000001";
const section = <T,>(rows: T[], extra: Partial<Section<T>> = {}): Section<T> =>
  ({status: rows.length ? "ready" : "empty", rows, observedAt: observed_at, stale: false, pages: 0, limit: false, ...extra});
const live = (extra: Partial<ResourcesState> = {}): ResourcesState => ({...initialResources, connection: "live", sawFrame: true,
  sections: {
    resources: section([parseResource(resourceDoc)]),
    jobs: section([parseJob(jobDoc("job-run", "running", {context_refs: [repoA]})), parseJob(jobDoc("job-wait", "queued", {queue_position: 2}))]),
    locks: section([parseLock(lockDoc(1, "granted", {holder, context_refs: []})), parseLock(lockDoc(2, "queued", {context_refs: [repoC]})),
      parseLock(lockDoc(3, "released", {ended_at: observed_at, reason: "done", forced: true}))]),
  }, ...extra});
const mapping: WorkspaceRefs = {rows: [{workspace: "w1", displayName: "Alpha <b>bold</b>", repoRef: repoA}], unresolved: 0, observedAt: observed_at};
const render = (props: Partial<ResourcesObservationProps> = {}) => renderToStaticMarkup(<ResourcesObservation area="ready" state={live()}
  mapping={mapping} attribution={() => ({kind: "unattributed"})} wide={false} onRefresh={() => {}} onSelect={() => {}} onMore={() => {}}
  onToggleAll={() => {}} {...props} />);

test("every area state renders a distinct attribute and copy", () => {
  const areas: AreaState[] = ["loading", "disabled", "unregistered", "absent", "remoteHidden", "unavailable", "denied", "incompatible", "busy"];
  const seen = new Set<string>();
  for (const area of areas) {
    const html = render({area});
    expect(html).toContain(`data-resources-state="${area}"`);
    expect(html).toContain(copy.state[area]!);
    seen.add(copy.state[area]!);
    const stopped = !["unavailable", "busy"].includes(area);
    expect(html.includes("data-resources-section-state"), area).toBe(!stopped);
  }
  expect(seen.size).toBe(areas.length);
  expect(copy.state.unavailable).toContain("installation_id");
  expect(copy.state.remoteHidden).toBe("이 연결에서는 Haepari를 볼 수 없습니다. Mac에서 등록과 원격 노출을 확인하세요");
  const ready = render();
  expect(ready).toContain('data-resources-state="ready"');
  expect(ready).not.toContain('data-resources-area=');
  for (const forbidden of [".haepari", "/v1/"]) expect(JSON.stringify(copy)).not.toContain(forbidden);
});

test("sections render empty, failure, stale and observed states", () => {
  const empty = render({state: live({sections: {resources: section([]), jobs: section([]), locks: section([])}})});
  for (const name of ["resources", "jobs", "locks"] as const) {
    expect(empty).toContain(`data-resources-section-state="empty"`);
    expect(empty).toContain(copy.empty[name]);
  }
  for (const status of ["unavailable", "denied", "incompatible", "busy", "loading"] as const) {
    const html = render({state: live({sections: {...live().sections, locks: {...section([]), status}}})});
    expect(html).toContain(`data-resources-section-state="${status}"`);
    if (status !== "loading") expect(html).toContain(`data-resources-section-failure="${status}"`);
  }
  const fresh = render();
  expect(fresh).toContain(`${observationCopy.observedAt} <time dateTime="2026-12-10T00:00:05.000Z">2026-12-10 00:00:05</time> UTC`);
  expect(fresh).not.toContain(observationCopy.stale);
  const stale = render({state: live({connection: "outage"})});
  expect(stale).toContain(`data-stale="true"`);
  expect(stale).toContain(observationCopy.stale);
});

test("resync banner, badge and every notice render", () => {
  expect(render({state: live({resyncing: true})})).toContain(`data-resync="resyncing"`);
  const badge = render({state: live({resyncedAt: "2026-12-10T01:02:03.000Z"})});
  expect(badge).toContain(`data-resync="resynced"`);
  expect(badge).toContain("01:02:03");
  for (const notice of ["cursorReset", "cursorUnavailable", "pagesClosed", "pageLimit"] as const) {
    expect(render({state: live({notice})})).toContain(copy.notices[notice]);
  }
  expect(render({state: live({jobUnavailable: true})})).toContain(copy.notices.jobUnavailable);
  const limited = render({state: live({sections: {...live().sections, jobs: {...live().sections.jobs, limit: true}}})});
  expect(limited).toContain(copy.notices.pageLimit);
  expect(render({state: live({sections: {...live().sections, jobs: {...live().sections.jobs, next: "opaque-token"}}})}))
    .not.toContain("opaque-token");
});

test("projects map by ref; unmapped refs name the query state; holders stay in their own element", () => {
  const html = render();
  expect(html).toContain(`data-resources-ref="mapped"`);
  expect(html).toContain("Alpha &lt;b&gt;bold&lt;/b&gt;");
  expect(html).toContain(`data-resources-ref="unregistered"`);
  expect(html).toContain(copy.attribution.unregisteredProject);
  expect(html).toContain("aq:git:repo:cccccccccccc…");
  const pending = render({mapping: undefined});
  expect(pending).not.toContain(copy.attribution.unregisteredProject);
  expect(pending).toContain(copy.attribution.unresolvedProject);
  const unresolved = render({mapping: {...mapping, unresolved: 1}});
  expect(unresolved).not.toContain(copy.attribution.unregisteredProject);
  expect(unresolved).toContain(copy.attribution.unresolvedProject);
  expect(html).toContain(`data-resources-attribution="unattributed"`);
  expect(html).toContain(copy.attribution.unattributed);
  const joined: Attribution = {kind: "joined", names: ["Alpha", "Alpha linked"]};
  const interim = render({attribution: lock => lock.holder === holder ? joined : {kind: "unattributed"}});
  expect(interim).toContain(`data-resources-attribution="joined"`);
  expect(interim).toContain(copy.attribution.interimJoin);
  expect(interim).toContain("<span><span>Alpha</span></span><span>, <span>Alpha linked</span></span>");
  // Mulgae EPIC-022 lock attribution carries [project_ref, aq:mulgae:run:<run-id>, ...],
  // mapping directly to the leading project_ref without the Scenario 6 interim join fallback,
  // while keeping any trailing repo ref as related context only.
  const mulgaeRunRef = "aq:mulgae:run:r_0190f000-0000-7000-8000-000000000001";
  const attributed = render({
    state: live({sections: {...live().sections, locks: section([parseLock(lockDoc(1, "granted", {holder, context_refs: [repoA, mulgaeRunRef, repoC]}))])}}),
    attribution: () => joined,
  });
  expect(attributed).toContain(`data-resources-ref="mapped"`);
  expect(attributed).toContain("Alpha &lt;b&gt;bold&lt;/b&gt;");
  expect(attributed).not.toContain(`data-resources-ref="unregistered"`);
  expect(attributed).toContain(mulgaeRunRef);
  expect(attributed).toContain(repoC);
  expect(attributed).not.toContain(copy.attribution.interimJoin);
  // Non-Git root Mulgae lock: [aq:mulgae:run:<id>, repoC] has no leading owning project_ref,
  // so it falls back to Scenario 6 interim join and keeps repoC only in related references.
  const nonGitMulgae = render({
    state: live({sections: {...live().sections, locks: section([parseLock(lockDoc(1, "granted", {holder, context_refs: [mulgaeRunRef, repoC]}))])}}),
    attribution: () => joined,
  });
  expect(nonGitMulgae).toContain(`data-resources-attribution="joined"`);
  expect(nonGitMulgae).toContain(copy.attribution.interimJoin);
  expect(nonGitMulgae).not.toContain(`data-resources-ref="unregistered"`);
  expect(nonGitMulgae).toContain(repoC);
  // A holder that mimics Gul's label stays inside the holder element (rv1 F10).
  const mimic = `${copy.attribution.project}: Alpha ${copy.attribution.interimJoin}`;
  const spoof = render({state: live({sections: {...live().sections, locks: section([parseLock(lockDoc(1, "granted", {holder: mimic}))])}})});
  const holderElements = [...spoof.matchAll(/<code data-resources-holder=""><span>([^<]*)<\/span><\/code>/g)].map(match => match[1]);
  expect(holderElements).toEqual([mimic]);
  expect(spoof.split(mimic)).toHaveLength(2);
});

test("tool text stays plain", () => {
  const hostile = ["<b>x</b>", "[x](https://e.test)", "https://e.test", "<img src=x onerror=alert(1)>", "rtl‮evil", "nul\u0000x", "line\nbreak"];
  for (const value of hostile) {
    const state = live({
      sections: {
        resources: section([parseResource({...resourceDoc, resource_id: value, reason: value, kind: value})]),
        jobs: section([parseJob(jobDoc(value, "running", {suite: value, context_refs: [value]}))]),
        locks: section([parseLock(lockDoc(1, "granted", {holder: value, lock_id: value, context_refs: [value]}))]),
      },
      job: {id: value, status: "ready", stale: false, ended: false, queued: false, resynced: false,
        detail: parseJob(jobDoc(value, value, {receipt: {...jobDoc(value, value).receipt, verdict: value}})),
        log: mergeEvents(emptyEventLog, [{cursor: 1, kind: "finished", verdict: value, cleanup_outcome: value, reason: value, from: null}])},
    });
    for (const wide of [false, true]) {
      const html = render({state, wide, mapping: {rows: [{workspace: "w", displayName: value, repoRef: repoA}], unresolved: 0, observedAt: observed_at}});
      expect(html, value).not.toMatch(/<a[\s>]|<b>|<img/);
      expect(html).not.toContain("‮");
      expect(html).not.toContain("\u0000");
      expect(html).not.toMatch(/<[^>]*\s(href|src)=/);
    }
  }
});

test("controls are read-only and enumerable", () => {
  const html = render({state: live({job: {id: "job-run", status: "ready", stale: false, ended: true, queued: true, resynced: true,
    log: addGap(mergeEvents(emptyEventLog, [{cursor: 4, kind: "interrupted", verdict: null, cleanup_outcome: null, reason: "lost", from: "running"}]),
      {after: 4, before: 9}), observedAt: observed_at}, sections: {...live().sections, jobs: {...live().sections.jobs, next: "t"}}})});
  const buttons = [...html.matchAll(/<button[^>]*>(.*?)<\/button>/g)].map(match => match[1]!.replace(/<[^>]+>/g, ""));
  expect(buttons).toEqual([copy.refresh, copy.allJobs, "job-run", copy.close, "job-wait", copy.more]);
  expect(html).not.toMatch(/<(input|form|select|textarea)\b/);
  expect(html).toContain(`aria-expanded="true"`);
  expect(html).toContain(`aria-expanded="false"`);
  expect(html).toContain(`<summary>${copy.attribution.refs}</summary>`);
  expect(html).toContain(`<summary>${copy.lock.ended} (1)</summary>`);
  expect(html).toContain(`data-resources-stream="queued"`);
  expect(html).toContain(`data-resources-stream="ended"`);
  expect(html).toContain(copy.notices.eventsResynced);
  expect(html).toContain(`${copy.notices.eventGap} (#4–#9)`);
  expect(html).toContain("<dt>이전 상태</dt><dd><span>running</span></dd>");
});

test("job panel states render distinctly", () => {
  for (const status of ["loading", "resultGone", "targetMissing", "incompatible"] as const) {
    const html = render({state: live({job: {id: "job-run", status, stale: false, ended: false, queued: false, resynced: false, log: emptyEventLog}})});
    expect(html).toContain(`data-resources-job-state="${status}"`);
    expect(html).toContain(copy.job[status]);
  }
});

test("an off-list selection pins its panel on narrow screens; wide screens span the panel below", () => {
  const panel = {id: "job-gone", status: "ready" as const, stale: false, ended: false, queued: false, resynced: false, log: emptyEventLog};
  const narrow = render({state: live({job: panel}), wide: false});
  expect(narrow).toContain(`data-resources-layout="narrow"`);
  const pinned = narrow.indexOf("data-resources-pinned");
  expect(pinned).toBeGreaterThan(0);
  expect(narrow.indexOf(copy.notices.offList)).toBeGreaterThan(pinned);
  expect(narrow.indexOf(`data-resources-job-state="ready"`)).toBeGreaterThan(pinned);
  expect(narrow.indexOf(`data-resources-job-state="ready"`)).toBeLessThan(narrow.indexOf("job-run"));
  expect(narrow).not.toContain("resources-wide-panel");
  const wide = render({state: live({job: panel}), wide: true});
  expect(wide).toContain(`data-resources-layout="wide"`);
  expect(wide).toContain(copy.notices.offList);
  expect(wide.indexOf(`data-resources-job-state="ready"`)).toBeGreaterThan(wide.indexOf("resources-wide-panel"));
  const listed = render({state: live({job: {...panel, id: "job-run"}}), wide: false});
  expect(listed).not.toContain("data-resources-pinned");
  expect(listed.indexOf(`data-resources-job-state="ready"`)).toBeGreaterThan(listed.indexOf("job-run"));
  expect(listed.indexOf(`data-resources-job-state="ready"`)).toBeLessThan(listed.indexOf("job-wait"));
  const all = render({state: live({all: true, sections: {...live().sections, jobs: section([parseJob(jobDoc("job-done", "finished"))])}})});
  expect(all).toContain("job-done");
  expect(render({state: live({sections: {...live().sections, jobs: section([parseJob(jobDoc("job-done", "finished"))])}})})).not.toContain("job-done");
});

test("the view mounts without reads and gates the Workspace list on a joinable row", () => {
  const query = new QueryClient();
  const clients = {
    resources: {}, cockpitQueue: {invoke: () => { throw Error("unexpected read"); }, watchOpened: () => () => {}, stats: () => ({})},
    settings: {listTools: () => { throw Error("unexpected health"); }}, workspaces: {list: () => { throw Error("unexpected list"); }},
    workspaceRefs: () => { throw Error("unexpected refs"); },
  } as unknown as ReadClients;
  const html = renderToStaticMarkup(<QueryClientProvider client={query}><ResourcesView clients={clients} /></QueryClientProvider>);
  expect(html).toContain(`data-resources-state="loading"`);
  expect(query.getQueryCache().find({queryKey: ["workspaces"]})?.observers.every(observer => observer.options.enabled === false) ?? true).toBe(true);
});

test("Resources sources never render markdown or raw HTML", () => {
  const dir = import.meta.dir;
  const files = readdirSync(dir).filter(name => /^(resources-|workspace-refs|cockpit-observation)/.test(name) && !name.includes(".test."));
  expect(files.length).toBeGreaterThanOrEqual(7);
  for (const file of files) {
    const source = readFileSync(join(dir, file), "utf8");
    expect(source, file).not.toMatch(/safe-markdown|read-markdown|dangerouslySetInnerHTML/);
  }
});

test("R22: ListTools 503 toolsError takes precedence over stale watch error in ResourcesObservation", () => {
  const staleMeta: ObservedErrorMetadata = {operation: "cockpit.Watch", status: 409, request_id: "stale-watch-id", source: "api"};
  const toolsMeta: ObservedErrorMetadata = {operation: "gul.v2.SettingsService/ListTools", status: 503, request_id: "tools-503-id", source: "api"};
  const html = render({
    area: "unavailable",
    state: live({connection: "waiting", sawFrame: false, error: staleMeta}),
    mapping: undefined,
    toolsError: toolsMeta,
    wide: true,
  });
  expect(html).toContain("tools-503-id");
  expect(html).toContain("gul.v2.SettingsService/ListTools");
  expect(html).not.toContain("stale-watch-id");
});
