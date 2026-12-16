import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {inspectionB, RunA, RunB, statusA, statusB} from "../browser/reviews-fixture";
import {reviewsCopy as copy} from "./i18n/ko";
import {parseInspection, parseStatus, type RunPanelState} from "./reviews-model";
import {ReviewsRunPanel, type RunPanelProps} from "./reviews-run-panel";
import type {RunPanel} from "./reviews-watch";

const observed_at = "2026-12-10T00:00:05Z";
const panel = (extra: Partial<RunPanel> = {}): RunPanel => ({run: RunB, state: "live", status: parseStatus(statusB), statusAt: observed_at,
  stale: false, inspection: parseInspection(inspectionB), inspectionAt: observed_at, inspecting: false,
  findings: parseInspection(inspectionB).findings, findingsNext: null, findingsPages: 1, findingsLimit: false, ...extra});
const render = (props: Partial<RunPanelProps> = {}) => renderToStaticMarkup(<ReviewsRunPanel panel={panel()} content={undefined} local
  mapping={undefined} cadence={false} onClose={() => {}} onMoreFindings={() => {}} onRead={() => {}} onContinue={() => {}}
  onCloseContent={() => {}} {...props} />);

test("every panel state renders a distinct attribute and banner", () => {
  const states: RunPanelState[] = ["loading", "busy", "runMissing", "unavailable", "denied", "refresh", "resultGone"];
  const banners = new Set<string>();
  for (const state of states) {
    const html = render({panel: panel({state})});
    expect(html).toContain(`data-reviews-run-state="${state}"`);
    expect(html).toContain(`data-reviews-run-banner="${state}"`);
    expect(html).toContain(copy.run[state]!);
    banners.add(copy.run[state]!);
  }
  expect(banners.size).toBe(states.length);
  const live = render();
  expect(live).toContain(`data-reviews-run-state="live"`);
  expect(live).not.toContain("data-reviews-run-banner");
  const coded = render({panel: panel({state: "unavailable", code: "security_rejected", hint: "mac"})});
  expect(coded).toContain(`(${copy.run.code}: <span>security_rejected</span>)`);
  expect(coded).toContain(copy.run.macHint!);
  expect(render({panel: panel({state: "runMissing", hint: "reattach"})})).toContain(copy.run.reattachHint!);
  // The gate keeps the last status: busy is not an empty panel.
  expect(render({panel: panel({state: "busy"})})).toContain(copy.runStates.completed!);
});

test("status fields render when present and are omitted when absent", () => {
  const complete = render();
  for (const label of [copy.labels.runType, copy.labels.scope, copy.labels.publication, copy.labels.selectedRoles, copy.labels.runRef,
    copy.labels.completed, copy.labels.admissionHead, copy.labels.parent]) {
    expect(complete, label).toContain(label);
  }
  expect(complete).toContain("<span><span>logic</span></span><span>, <span>security</span></span>");
  expect(complete).toContain(`${copy.labels.contentVerdict}: <span>pass</span>`);
  const running = render({panel: panel({run: RunA, status: parseStatus(statusA("running")), inspection: undefined, findings: []})});
  for (const label of [copy.labels.publication, copy.labels.completed, copy.labels.parent, copy.labels.admissionHead, copy.labels.headOid,
    copy.sections.inspection, copy.sections.findings, copy.sections.content, copy.labels.compositeAttempts]) {
    expect(running, label).not.toContain(label);
  }
  expect(running).toContain(copy.labels.headState);
  expect(running).toContain(copy.headStates.not_applicable!);
  expect(running).toContain(`${copy.labels.rolePath}</dt><dd>1${copy.labels.of}2`);
  // A head_oid for head/commit/diff uses the target HEAD label; stage uses admission HEAD.
  const other = render({panel: panel({status: parseStatus({...statusB, scope: "commit"}), inspection: undefined, findings: []})});
  expect(other).toContain(copy.labels.headOid);
  expect(other).not.toContain(copy.labels.admissionHead);
  // A status-shaped inspect branch renders status fields and omits findings/content sections.
  const statusInspect = parseInspection({kind: "status_read", run_id: RunA, run_state: null, publication_status: "staged",
    scope: "workspace", head_oid: null, head_state: "not_applicable", reasons: [{code: "publication_staged", category: "artifact", retryable: false, message: "local note"}]});
  const siHtml = render({panel: panel({inspection: statusInspect, findings: []})});
  expect(siHtml).toContain(copy.sections.inspection);
  expect(siHtml).toContain("staged");
  expect(siHtml).toContain("publication_staged");
  expect(siHtml).toContain("local note");
  expect(siHtml).not.toContain(`<h3>${copy.sections.findings}</h3>`);
  expect(siHtml).not.toContain(`<h3>${copy.sections.content}</h3>`);
  // A value naming a Mulgae locator is hidden whole.
  const hidden = render({panel: panel({status: parseStatus({...statusB, run_ref: "mulgae://runs/b", terminal_cause: ".mulgae/runs/b"})})});
  expect(hidden).not.toMatch(/mulgae:\/\/|\.mulgae\//u);
  expect(hidden.match(/\(숨김\)/gu)!.length).toBeGreaterThanOrEqual(2);
});

test("composite attempts, role reports and the reused flag", () => {
  const html = render();
  expect(html).toContain(copy.labels.compositeAttempts);
  expect(html).toContain("<span>available</span>");
  expect(html).not.toContain(copy.labels.reused);
  const attempts = [{...statusB.composite_attempts[0], reused: true}];
  const reused = render({panel: panel({status: parseStatus({...statusB, composite_attempts: attempts}), inspection: undefined, findings: []})});
  expect(reused).toContain(copy.labels.reused);
  expect(html).toContain(copy.labels.roleReports);
  expect(html).toContain(`${copy.labels.bytes}</dt><dd>128`);
});

test("requirements: availability, counts and the partial notice", () => {
  const html = render();
  expect(html).toContain(copy.labels.requirements);
  expect(html).toContain(`${copy.labels.evaluated}</dt><dd>1${copy.labels.of}1`);
  expect(html).not.toContain(copy.notices.requirementsPartial!);
  const partial = parseInspection({...inspectionB, requirements: {...inspectionB.requirements, next_cursor: "req-2"}});
  expect(partial.requirements!.partial).toBe(true);
  expect(render({panel: panel({inspection: partial})})).toContain(copy.notices.requirementsPartial!);
  const none = parseInspection({...inspectionB, requirements: undefined});
  expect(render({panel: panel({inspection: none})})).not.toContain(copy.labels.requirements);
});

test("findings: counts, rows, the next page and its cadence lock", () => {
  const html = render({panel: panel({findingsNext: "f-2"})});
  expect(html).toContain(`${copy.labels.findingsCount} 3${copy.labels.of}4`);
  expect(html.match(/class="reviews-finding-title"/gu)).toHaveLength(3);
  expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
  expect(html).toContain("([숨김])");
  expect(html).toContain(`<button type="button">${copy.more}</button>`);
  expect(render({panel: panel({findingsNext: "f-2"}), cadence: true})).toContain(`<button type="button" disabled="">${copy.more}</button>`);
  expect(render()).not.toContain(`>${copy.more}<`);
  const loading = render({panel: panel({inspection: undefined, inspecting: true, findings: []})});
  expect(loading).toContain(copy.run.loading!);
  expect(loading).not.toContain(copy.sections.findings);
});
