import {expect, test} from "bun:test";
import {Code, ConnectError} from "@connectrpc/connect";
import {create} from "@bufbuild/protobuf";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {fileURLToPath} from "node:url";
import {ListToolsResponseSchema, ListWorkspacesResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {
  ContentF001, digest, findingRows, HeadOID, inspectionB, LocalOnlyCanary, ReceiptA, ReceiptB, repo, RunA, RunB, RunC, rowA, rowB, rowC,
  runsPage, statusA, statusB,
} from "../browser/reviews-fixture";
import {reviewsCopy as copy, workflowsCopy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {parseInspection, parseRunsPage, parseStatus, reviewsHealth, type AreaState} from "./reviews-model";
import {ReviewsObservation, ReviewsView, WorkspaceSelect, type ReviewsObservationProps} from "./reviews-view";
import {initialReviews, type ContentPanel, type Notice, type RunPanel, type ReviewsState} from "./reviews-watch";
import {workspacesKey} from "./settings";
import type {WorkspaceRefs} from "./workspace-refs";

const observed_at = "2026-12-10T00:00:05Z";
const hostile = ["<img src=x onerror=alert(1)>", "<b>x</b>", "[x](https://e.test)", "https://e.test"];
const page = parseRunsPage(runsPage([rowA, {...rowB, title: hostile[0]}, rowC]));
const runs = (extra: Partial<ReviewsState["runs"]> = {}): ReviewsState["runs"] => ({rows: page.runs, extra: [], omitted: page.omitted_count,
  extraOmitted: 0, observedAt: observed_at, stale: false, loaded: true, pages: 0, next: "c", noMore: false, limit: false, ...extra});
const panelB = (extra: Partial<RunPanel> = {}): RunPanel => ({run: RunB, state: "live", status: parseStatus(statusB), statusAt: observed_at,
  stale: false, receipt: ReceiptB, inspection: parseInspection({...inspectionB, findings: [
    ...findingRows, ...hostile.map((title, i) => ({id: `H${i}`, severity: "low", role: "logic", title, lifecycle: "open"}))]}),
  inspectionAt: observed_at, inspecting: false, findings: [], findingsNext: "f-2", findingsPages: 1, findingsLimit: false, ...extra});
const withFindings = (panel: RunPanel): RunPanel => ({...panel, findings: panel.inspection!.findings});
const live = (extra: Partial<ReviewsState> = {}): ReviewsState => ({...initialReviews, workspace: "w1", connection: "live", sawFrame: true,
  runs: runs(), localIngress: true, ...extra});
const mapping: WorkspaceRefs = {rows: [{workspace: "w1", displayName: "Alpha <b>bold</b>", repoRef: repo}], unresolved: 0, observedAt: observed_at};
const render = (props: Partial<ReviewsObservationProps> = {}) => renderToStaticMarkup(<ReviewsObservation area="live" state={live()}
  mapping={mapping} wide={false} selector={null} onRefresh={() => {}} onSelect={() => {}} onMoreRuns={() => {}} onMoreFindings={() => {}}
  onRead={() => {}} onContinue={() => {}} onCloseContent={() => {}} {...props} />);

/** The markup of the element carrying data-reviews-state: the area root every inertness check scopes to. */
function areaRoot(html: string) {
  const start = html.indexOf("<section class=\"gul-area gul-card reviews-area\"");
  expect(start).toBeGreaterThanOrEqual(0);
  return html.slice(start);
}
const tagNames = (html: string) => [...html.matchAll(/<([a-zA-Z][\w-]*)/gu)].map(match => match[1]!.toLowerCase());
const attributeValues = (html: string) => [...html.matchAll(/\s([\w:-]+)="([^"]*)"/gu)].map(match => ({name: match[1]!, value: match[2]!}));
const toolStrings = [RunA, RunB, RunC, "F001", "H0", ReceiptA, ReceiptB, ContentF001, HeadOID, repo, digest("c"), "review-b", "e.test",
  "onerror", LocalOnlyCanary, "Alpha", "provider_login", "aq:mulgae", "aq:sorage", "s_0190f000"];
const banned = ["a", "img", "b", "script", "iframe", "svg", "object", "embed", "form", "input", "link", "style", "video", "audio"];

/** No banned element, and no attribute carries a tool string; datetime is a Gul-normalized instant. */
function inert(html: string) {
  const root = areaRoot(html);
  expect(tagNames(root).filter(name => banned.includes(name))).toEqual([]);
  for (const {name, value} of attributeValues(root)) {
    if (name.toLowerCase() === "datetime") {
      expect(value).toMatch(/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?Z$/u);
      continue;
    }
    for (const tool of toolStrings) expect(value.includes(tool), `${name}="${value}"`).toBe(false);
  }
}

test("every area state renders a distinct attribute and copy; stop states render no run list", () => {
  const areas: AreaState[] = ["workspacesError", "noWorkspace", "unknownWorkspace", "loading", "unregistered", "disabled", "absent",
    "remoteHidden", "outOfScope", "unavailable", "denied", "incompatible", "busy", "empty", "targetMissing", "targetIncompatible"];
  const copies = new Set<string>();
  for (const area of areas) {
    const html = render({area});
    expect(html).toContain(`data-reviews-state="${area}"`);
    expect(html).toContain(`data-reviews-area="${area}"`);
    expect(html).toContain(copy.state[area]!);
    copies.add(copy.state[area]!);
    const listed = ["unavailable", "busy", "empty", "targetMissing", "targetIncompatible"].includes(area);
    expect(html.includes("reviews-runs"), area).toBe(listed);
  }
  expect(copies.size).toBe(areas.length);
  expect(copy.state.remoteHidden).toBe("이 연결에서는 Mulgae를 볼 수 없습니다. Mac에서 등록과 원격 노출을 확인하세요");
  const ready = render();
  expect(ready).toContain(`data-reviews-state="live"`);
  expect(ready).toContain(`<h1 class="gul-page-header__title">${copy.title}</h1>`);
  expect(copy.title).toBe("Mulgae");
  expect(ready).not.toContain("data-reviews-area=");
  expect(ready).toContain(`data-reviews-section-state="live"`);
  for (const forbidden of [".mulgae", "mulgae://", "/v1/"]) expect(JSON.stringify(copy)).not.toContain(forbidden);
});

test("Scenario 4: three runs in the returned order, advisory labels, the diagnostic chip and project names", () => {
  const html = render();
  const kinds = [...html.matchAll(/data-reviews-run-kind="(\w+)"/gu)].map(match => match[1]);
  expect(kinds).toEqual(["running", "completed", "pending"]);
  expect(html).toContain(copy.runStates.running!);
  expect(html).toContain(`${copy.labels.ciDecision}: <span>pass</span>`);
  expect(html.match(/class="reviews-chip"/gu)).toHaveLength(2);
  expect(html).toContain(copy.labels.diagnosticOnly);
  expect(html).toContain("Alpha &lt;b&gt;bold&lt;/b&gt;");
  expect(html).toContain(`${copy.notices.omittedBefore}2${copy.notices.omittedAfter}`);
  expect(html).toContain(`aria-expanded="false"`);
  expect(html).not.toContain(`aria-expanded="true"`);
  // Run (b) is a workspace-scope run: its head_oid is the admission HEAD.
  const selected = render({state: live({panel: withFindings(panelB())})});
  expect(selected).toContain(copy.labels.admissionHead);
  expect(selected).not.toContain(copy.labels.headOid);
  expect(selected).toContain(`${copy.labels.contentVerdict}: <span>pass</span>`);
  // No start, cancel or rerun control.
  for (const word of ["시작", "취소하기", "다시 실행"]) expect(html).not.toContain(word);
  inert(html);
});

test("inertness inside the area root: hostile titles render literally and no attribute carries tool data", () => {
  const content: ContentPanel = {selector: {kind: "finding", finding: "F001"}, state: "live", raw: hostile.join("\n"), lines: hostile,
    limited: false, sha256: ContentF001, totalBytes: 90, returnedBytes: 90, mediaType: "application/json", encoding: "utf8",
    next: null, observedAt: observed_at};
  for (const wide of [false, true]) {
    const html = render({wide, state: live({panel: withFindings(panelB()), content})});
    for (const text of ["&lt;img src=x onerror=alert(1)&gt;", "&lt;b&gt;x&lt;/b&gt;", "[x](https://e.test)", "https://e.test"]) {
      expect(html).toContain(text);
    }
    inert(html);
    // Every content line is one text-only span.
    const body = /<div class="reviews-content-body">(.*?)<\/div>/su.exec(html)![1]!;
    const lines = [...body.matchAll(/<span class="reviews-line">([^<]*)<\/span>/gu)];
    expect(lines).toHaveLength(hostile.length);
    expect(body.replace(/<span class="reviews-line">[^<]*<\/span>/gu, "")).toBe("");
  }
});

test("a selected run attaches its panel under the row on a phone and in the right column on a desktop", () => {
  const state = live({panel: withFindings(panelB())});
  const narrow = render({state});
  const row = narrow.indexOf(`data-reviews-run-kind="completed"`), panel = narrow.indexOf(`data-reviews-run-state="live"`);
  expect(panel).toBeGreaterThan(row);
  expect(panel).toBeLessThan(narrow.indexOf(`data-reviews-run-kind="pending"`));
  expect(narrow).toContain(`data-reviews-layout="narrow"`);
  expect(narrow.match(/aria-expanded="true"/gu)).toHaveLength(1);
  const wide = render({state, wide: true});
  expect(wide).toContain(`data-reviews-layout="wide"`);
  expect(wide.indexOf(`data-reviews-run-state="live"`)).toBeGreaterThan(wide.indexOf("reviews-wide-panel"));
  expect(wide.indexOf("reviews-wide-panel")).toBeGreaterThan(wide.lastIndexOf(`data-reviews-run-kind=`));
  // A selected run outside the list renders above it on a phone.
  const outside = render({state: live({panel: {...panelB(), run: "r_0190f000-0000-7000-8000-0000000000ff"}})});
  expect(outside.indexOf(`data-reviews-run-state="live"`)).toBeLessThan(outside.indexOf(`data-reviews-run-kind=`));
});

test("a duplicate run_id or finding id keeps the panel on the clicked row", () => {
  const duplicate = parseRunsPage(runsPage([rowB, rowA, rowB])).runs;
  const state = live({runs: runs({rows: duplicate}), panel: withFindings(panelB({inspection: parseInspection({...inspectionB,
    findings: [findingRows[0], findingRows[0]]})}))});
  for (const [clicked, before] of [[0, 1], [2, 3]] as const) {
    const html = render({state, selectedIndex: clicked});
    expect(html.match(/data-reviews-run-state="live"/gu)).toHaveLength(1);
    expect(html.match(/aria-expanded="true"/gu)).toHaveLength(1);
    const rows = [...html.matchAll(/data-reviews-run-kind=/gu)].map(match => match.index!);
    const panel = html.indexOf(`data-reviews-run-state="live"`);
    expect(panel).toBeGreaterThan(rows[clicked]!);
    if (before < rows.length) expect(panel).toBeLessThan(rows[before]!);
    // Both findings with the same id render.
    expect(html.match(/&lt;img src=x onerror=alert\(1\)&gt;/gu)).toHaveLength(2);
  }
  // Without a clicked index the first matching row holds the panel.
  const first = render({state});
  expect(first.indexOf(`data-reviews-run-state="live"`)).toBeLessThan([...first.matchAll(/data-reviews-run-kind=/gu)][1]!.index!);
});

test("reason messages render only under Mac-local ingress", () => {
  const panel = (local: boolean): RunPanel => ({run: RunA, state: "live", status: parseStatus(statusA("running", local)), statusAt: observed_at,
    stale: false, inspecting: false, findings: [], findingsNext: null, findingsPages: 0, findingsLimit: false});
  for (const localIngress of [true, false, undefined]) {
    const html = render({state: live({localIngress, panel: panel(localIngress !== false)})});
    expect(html.includes(LocalOnlyCanary), String(localIngress)).toBe(localIngress === true);
    expect(html).toContain("provider_login");
    expect(html).toContain(`data-reviews-local="${localIngress === true ? "true" : "false"}"`);
  }
});

test("content controls and lines render only under Mac-local ingress; remote shows the hint", () => {
  const content: ContentPanel = {selector: {kind: "role", role: "security"}, state: "live", raw: "x", lines: ["x"], limited: false,
    next: null};
  const local = render({state: live({panel: withFindings(panelB()), content})});
  expect(local).toContain(copy.content.readFinding!);
  expect(local).toContain(copy.content.readReport!);
  expect(local).toContain(copy.content.readRequirement!);
  expect(local).toContain("reviews-content-body");
  expect(local).not.toContain(copy.content.remoteHint!);
  for (const localIngress of [false, undefined]) {
    const remote = render({state: live({localIngress, panel: withFindings(panelB()), content})});
    for (const control of [copy.content.readFinding, copy.content.readReport, copy.content.readRequirement]) expect(remote).not.toContain(control);
    expect(remote).not.toContain("reviews-content-body");
    expect(remote).toContain(copy.content.remoteHint!);
  }
});

test("runs and findings pagination notices, the cadence lock and the omitted count", () => {
  const notices: Notice[] = ["cadence", "listChanged", "noMore", "pageLimit", "pagesClosed", "pageUnavailable"];
  for (const notice of notices) {
    const html = render({state: live({notice})});
    expect(html).toContain(`data-reviews-notice="${notice}"`);
    expect(html).toContain(copy.notices[notice]!);
  }
  const busy = render({state: live({notice: "busy"})});
  expect(busy).toContain(`data-reviews-notice="busy"`);
  expect(render({state: live({runs: runs({noMore: true})})})).not.toContain(`>${copy.more}<`);
  expect(render({state: live({runs: runs({limit: true})})})).not.toContain(`>${copy.more}<`);
  const locked = render({state: live({cadenceUntil: 1, panel: withFindings(panelB())})});
  expect(locked.match(new RegExp(`<button type="button" disabled="">${copy.more}</button>`, "gu"))).toHaveLength(2);
  expect(render({state: live({runs: runs({extra: parseRunsPage(runsPage([rowA])).runs, extraOmitted: 3})})}))
    .toContain(`${copy.notices.omittedBefore}5${copy.notices.omittedAfter}`);
  for (const notice of ["pageLimit", "listChanged", "pageUnavailable"] as const) {
    const html = render({state: live({panel: withFindings(panelB({findingsNotice: notice, findingsNext: null}))})});
    expect(html).toContain(`data-reviews-notice="${notice}"`);
  }
  expect(render({state: live({panel: withFindings(panelB({findingsNext: null}))})}).match(new RegExp(`>${copy.more}<`, "gu"))).toHaveLength(1);
});

test("stale runs, the resync banner and the badge", () => {
  for (const connection of ["outage", "waiting"] as const) {
    const html = render({area: "unavailable", state: live({connection})});
    expect(html).toContain(`data-reviews-section-state="stale"`);
    expect(html).toContain(copy.connection[connection]!);
  }
  expect(render({state: live({resyncing: true})})).toContain(`data-resync="resyncing"`);
  expect(render({state: live({resyncedAt: observed_at})})).toContain(`data-resync="resynced"`);
  expect(render({area: "empty", state: live({runs: runs({rows: []})})})).toContain(`data-reviews-section-state="empty"`);
});

test("the Workspace selector lists names without IDs; the view resolves the three Workspace states", () => {
  const select = renderToStaticMarkup(<WorkspaceSelect choices={[{workspaceId: "ws-secret-1", displayName: "<b>One</b>"},
    {workspaceId: "ws-secret-2", displayName: ""}]} selected="ws-secret-2" onChange={() => {}} />);
  expect(select).not.toContain("ws-secret");
  expect(select).not.toContain("value=");
  expect(select).toContain("&lt;b&gt;One&lt;/b&gt;");
  expect(select).toContain(`<option>${workflowsCopy.workspace}</option>`);

  const clients = {
    reviews: {}, cockpitQueue: {invoke: () => { throw Error("unexpected read"); }, watchOpened: () => () => {}, stats: () => ({})},
    settings: {listTools: () => new Promise(() => {})}, workspaces: {list: () => new Promise(() => {})},
    workspaceRefs: () => { throw Error("unexpected refs"); },
  } as unknown as ReadClients;
  const view = (query: QueryClient, workspace?: string) => renderToStaticMarkup(<QueryClientProvider client={query}>
    <ReviewsView clients={clients} workspace={workspace} onWorkspaceChange={() => {}} /></QueryClientProvider>);
  expect(view(new QueryClient())).toContain(`data-reviews-state="loading"`);
  const listed = new QueryClient();
  listed.setQueryData(workspacesKey, create(ListWorkspacesResponseSchema, {workspaces: [
    {workspaceId: "w1", displayName: "Alpha"}, {workspaceId: "w-hidden", displayName: "Hidden", hidden: true}]}));
  const chosen = view(listed, "w1");
  expect(chosen).toContain(`data-reviews-state="loading"`);
  expect(chosen).toContain("Alpha");
  expect(chosen).not.toContain("Hidden");
  expect(view(listed, "w-hidden")).toContain(`data-reviews-state="unknownWorkspace"`);
  expect(view(listed, "w-gone")).toContain(`data-reviews-state="unknownWorkspace"`);
  const none = new QueryClient();
  none.setQueryData(workspacesKey, create(ListWorkspacesResponseSchema, {workspaces: [{workspaceId: "w-hidden", displayName: "x", hidden: true}]}));
  expect(view(none)).toContain(`data-reviews-state="noWorkspace"`);
  // A failed list (composeReviewsArea "error") offers a retry.
  const error = render({area: "workspacesError", state: initialReviews, onRetryWorkspaces: () => {}});
  expect(error).toContain(`data-reviews-state="workspacesError"`);
  expect(error).toContain(`>${copy.retry}<`);
});

test("R22: workspace-empty ListTools plus unscoped 503 renders ErrorCard with request_id and keeps Watch stopped", async () => {
  expect(reviewsHealth("remoteHidden", false, true)).toBe("unavailable");
  expect(reviewsHealth("remoteHidden", false, false)).toBe("remoteHidden");
  expect(reviewsHealth("remoteHidden", true, false)).toBe("outOfScope");

  const reqId = "99999999-5030-5030-5030-999999999999";
  const query = new QueryClient();
  query.setQueryData(workspacesKey, create(ListWorkspacesResponseSchema, {workspaces: [{workspaceId: "w1", displayName: "Alpha"}]}));
  query.setQueryData(["manual-settings-tools", "mulgae", "w1"], create(ListToolsResponseSchema, {tools: []}));
  await query.prefetchQuery({
    queryKey: ["manual-settings-tools", "mulgae", undefined],
    retry: false,
    queryFn: async () => {
      throw new ConnectError("tools unavailable", Code.Unavailable, new Headers({
        "x-gul-request-id": reqId,
        "x-gul-error-code": "unavailable",
        "x-gul-error-reason": "provider_offline",
      }));
    },
  });
  const clients = {
    reviews: {watch: () => { throw new Error("unexpected watch on unscoped failure"); }},
    cockpitQueue: {invoke: () => { throw new Error("unexpected read"); }, watchOpened: () => () => {}, stats: () => ({})},
    settings: {listTools: () => new Promise(() => {})},
    workspaces: {list: () => new Promise(() => {})},
    workspaceRefs: () => ({rows: [], unresolved: 0, observedAt: ""}),
  } as unknown as ReadClients;
  const html = renderToStaticMarkup(<QueryClientProvider client={query}>
    <ReviewsView clients={clients} workspace="w1" onWorkspaceChange={() => {}} />
  </QueryClientProvider>);
  expect(html).toContain(`data-reviews-state="unavailable"`);
  expect(html).toContain(`data-reviews-area="unavailable"`);
  expect(html).not.toContain(`data-reviews-state="remoteHidden"`);
  expect(html).toContain('role="alert"');
  expect(html).toContain(reqId);
  expect(html).toContain("503");
  expect(html).toContain("provider_offline");
  expect(html).toContain("gul.v2.SettingsService/ListTools");

  // Mounted lifecycle test: scoped empty + unscoped 503 runs useEffect without ever calling watch/invoke.
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {Code, ConnectError} from "@connectrpc/connect";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    const hooks = {...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useState(v) { const s = frame, i = cursor++; if (!(i in s)) s[i] = typeof v === "function" ? v() : v; return [s[i], n => { s[i] = typeof n === "function" ? n(s[i]) : n; }]; },
      useContext(ctx) { return ctx?._currentValue; },
      useEffect(fn, d) { const s = frame, i = cursor++, p = s[i]; if (!changed(p, d)) return; effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; }); },
      useSyncExternalStore(_sub, snap) { return snap(); },
    };
    mock.module("react", () => hooks);
    globalThis.window = new EventTarget();
    globalThis.document = Object.assign(new EventTarget(), {visibilityState: "visible", hasFocus: () => true});
    const queryMod = await import("@tanstack/react-query");
    const sharedQueryClient = new queryMod.QueryClient();
    const qState = new Map();
    let tick = 10;
    mock.module("@tanstack/react-query", () => ({...queryMod, useQueryClient: () => sharedQueryClient, useQuery(opts) {
      const key = JSON.stringify(opts.queryKey);
      let s = qState.get(key);
      if (!s) {
        s = {
          isPending: opts.enabled !== false, isSuccess: false, isError: false, isFetching: false,
          data: undefined, error: undefined, dataUpdatedAt: 0, errorUpdatedAt: 0,
          async refetch() {
            s.isFetching = true;
            try {
              s.data = await opts.queryFn({signal: new AbortController().signal});
              s.isSuccess = true; s.isError = false; s.error = undefined; s.dataUpdatedAt = ++tick;
            } catch (err) {
              s.isError = true; s.isSuccess = false; s.error = err; s.errorUpdatedAt = ++tick;
            } finally {
              s.isPending = false; s.isFetching = false;
            }
          },
        };
        qState.set(key, s);
      }
      hooks.useEffect(() => { if (opts.enabled !== false) queueMicrotask(() => void s.refetch()); }, [key]);
      return s;
    }}));
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((c, i) => walk(c, path + "/" + i)).join(" ");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const k = path + "/" + (node.type.name || "fn") + ":" + String(node.key ?? "");
        if (!frames.has(k)) frames.set(k, []);
        seen.add(k); frame = frames.get(k); cursor = 0;
        return walk(node.type(node.props), k);
      }
      const attrs = Object.entries(node.props)
        .filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number"))
        .map(([k, v]) => k + "=" + v).join(" ");
      return (attrs ? "[" + attrs + "] " : "") + walk(node.props.children, path + "/" + String(node.type));
    }
    const {ReviewsView} = await import("./frontend/src/reviews-view.tsx");
    let watchCalls = 0;
    const clients = {
      workspaces: {list: async () => ({workspaces: [{workspaceId: "w1", displayName: "Alpha", hidden: false}]})},
      settings: {listTools: async ({workspaceId}) => {
        if (workspaceId) return {tools: []};
        throw new ConnectError("tools unavailable", Code.Unavailable, new Headers({
          "x-gul-request-id": "${reqId}",
          "x-gul-error-code": "unavailable",
          "x-gul-error-reason": "provider_offline",
        }));
      }},
      cockpitQueue: {invoke: () => { watchCalls++; throw new Error("watch must stay stopped"); }, watchOpened: () => () => {}, stats: () => ({})},
      reviews: {watch: () => { watchCalls++; throw new Error("watch must stay stopped"); }},
      workspaceRefs: () => { throw new Error("unexpected refs"); },
    };
    let rendered = "";
    for (let i = 0; i < 6; i++) {
      seen = new Set(); effects = [];
      rendered = walk(react.createElement(ReviewsView, {clients, workspace: "w1", onWorkspaceChange: () => {}}), "root");
      for (const e of effects) e();
      await new Promise(r => setTimeout(r, 10));
    }
    assert.equal(watchCalls, 0);
    assert.ok(rendered.includes("data-reviews-state=unavailable"), rendered);
    assert.ok(rendered.includes("data-reviews-area=unavailable"), rendered);
    assert.ok(!rendered.includes("remoteHidden"), rendered);
    assert.ok(rendered.includes("${reqId}"), rendered);
    assert.ok(rendered.includes("503"), rendered);
    assert.ok(rendered.includes("provider_offline"), rendered);
  `;
  const child = Bun.spawnSync({
    cmd: [process.execPath, "--eval", script],
    cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 10000,
    stdout: "pipe",
    stderr: "pipe",
  });
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});

  // R22b: prior Watch sawFrame=true + prior unscoped error/data timestamps (e.g. scoped succeeds -> later empties while unscoped fails 503)
  // MUST NOT let stale sum or sawFrame=true hide ErrorCard/request_id, and MUST keep Watch stopped.
  const sawFrameReqId = "abab1212-5030-5030-5030-abababab1212";
  const transitionScript = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {reviewsCopy as copy} from "./frontend/src/i18n/ko";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    const hooks = {...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useState(v) { const s = frame, i = cursor++; if (!(i in s)) s[i] = typeof v === "function" ? v() : v; return [s[i], n => { s[i] = typeof n === "function" ? n(s[i]) : n; }]; },
      useContext(ctx) { return ctx?._currentValue; },
      useEffect(fn, d) { const s = frame, i = cursor++, p = s[i]; if (!changed(p, d)) return; effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; }); },
      useSyncExternalStore(_sub, snap) { return snap(); },
    };
    mock.module("react", () => hooks);
    globalThis.window = new EventTarget();
    globalThis.document = Object.assign(new EventTarget(), {visibilityState: "visible", hasFocus: () => true});
    const queryMod = await import("@tanstack/react-query");
    const sharedQueryClient = new queryMod.QueryClient();
    const qState = new Map();
    let tick = 500;
    mock.module("@tanstack/react-query", () => ({...queryMod, useQueryClient: () => sharedQueryClient, useQuery(opts) {
      const key = JSON.stringify(opts.queryKey);
      let s = qState.get(key);
      if (!s) {
        // Seed unscoped with older timestamps (dataUpdatedAt=300, errorUpdatedAt=350) whose sum (650) exceeds scoped.dataUpdatedAt!
        const isUnscoped = key === JSON.stringify(["manual-settings-tools", "mulgae", undefined]);
        s = {
          isPending: opts.enabled !== false, isSuccess: false, isError: false, isFetching: false,
          data: undefined, error: undefined, dataUpdatedAt: isUnscoped ? 300 : 0, errorUpdatedAt: isUnscoped ? 350 : 0,
          async refetch() {
            s.isFetching = true;
            try {
              s.data = await opts.queryFn({signal: new AbortController().signal});
              s.isSuccess = true; s.isError = false; s.error = undefined; s.dataUpdatedAt = ++tick;
            } catch (err) {
              s.isError = true; s.isSuccess = false; s.error = err; s.errorUpdatedAt = ++tick;
            } finally {
              s.isPending = false; s.isFetching = false;
            }
          },
        };
        qState.set(key, s);
      }
      hooks.useEffect(() => { if (opts.enabled !== false) queueMicrotask(() => void s.refetch()); }, [key]);
      return s;
    }}));
    const buttons = new Map();
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((c, i) => walk(c, path + "/" + i)).join(" ");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const k = path + "/" + (node.type.name || "fn") + ":" + String(node.key ?? "");
        if (!frames.has(k)) frames.set(k, []);
        seen.add(k); frame = frames.get(k); cursor = 0;
        return walk(node.type(node.props), k);
      }
      const attrs = Object.entries(node.props)
        .filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number"))
        .map(([k, v]) => k + "=" + v).join(" ");
      const inner = walk(node.props.children, path + "/" + String(node.type));
      if (node.type === "button") buttons.set(inner.trim(), node.props);
      return (attrs ? "[" + attrs + "] " : "") + inner;
    }
    const {ReviewsView} = await import("./frontend/src/reviews-view.tsx");
    let phase = "live";
    let watchCalls = 0;
    const encode = new TextEncoder();
    const clients = {
      workspaces: {list: async () => ({workspaces: [{workspaceId: "w1", displayName: "Alpha", hidden: false}]})},
      settings: {listTools: async ({workspaceId}) => {
        if (workspaceId) {
          return phase === "live" ? {tools: [{toolId: "mulgae", health: "compatible"}]} : {tools: []};
        }
        throw new ConnectError("tools unavailable", Code.Unavailable, new Headers({
          "x-gul-request-id": "${sawFrameReqId}",
          "x-gul-error-code": "unavailable",
          "x-gul-error-reason": "provider_offline",
        }));
      }},
      cockpitQueue: {invoke: () => ({}), watchOpened: () => () => {}, stats: () => ({})},
      reviews: {watch: () => {
        watchCalls++;
        if (phase !== "live") throw new Error("watch reopened after unscoped failure");
        const line = JSON.stringify({type: "ready", subscription: "s1"}) + "\\n" +
          JSON.stringify({tool: "mulgae", type: "snapshot", source: "mulgae.runs", state: "empty", observed_at: "2026-12-10T00:00:05Z", data: {}}) + "\\n";
        return Promise.resolve(new Response(new ReadableStream({
          start(c) { c.enqueue(encode.encode(line)); },
        }), {status: 200, headers: {"Content-Type": "application/x-ndjson"}}));
      }},
      workspaceRefs: () => { throw new Error("unexpected refs"); },
    };
    const draw = async () => {
      let out = "";
      for (let i = 0; i < 6; i++) {
        buttons.clear(); seen = new Set(); effects = [];
        out = walk(react.createElement(ReviewsView, {clients, workspace: "w1", onWorkspaceChange: () => {}}), "root");
        for (const e of effects) e();
        await new Promise(r => setTimeout(r, 10));
      }
      return out;
    };
    let rendered = await draw();
    assert.ok(rendered.includes("data-reviews-state=empty") || rendered.includes("data-reviews-state=live"), rendered);
    assert.equal(watchCalls, 1);

    phase = "empty_and_503";
    await qState.get(JSON.stringify(["manual-settings-tools", "mulgae", "w1"])).refetch();
    rendered = await draw();
    assert.equal(watchCalls, 1);
    document.dispatchEvent(new Event("visibilitychange"));
    window.dispatchEvent(new Event("focus"));
    rendered = await draw();
    assert.equal(watchCalls, 1);
    assert.ok(rendered.includes("data-reviews-state=unavailable"), rendered);
    assert.ok(rendered.includes("data-reviews-area=unavailable"), rendered);
    assert.ok(rendered.includes("${sawFrameReqId}"), rendered);
    assert.ok(rendered.includes("503"), rendered);
    assert.ok(rendered.includes("provider_offline"), rendered);
  `;
  const child2 = Bun.spawnSync({
    cmd: [process.execPath, "--eval", transitionScript],
    cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 10000,
    stdout: "pipe",
    stderr: "pipe",
  });
  expect({exit: child2.exitCode, error: child2.stderr.toString()}).toEqual({exit: 0, error: ""});
});
