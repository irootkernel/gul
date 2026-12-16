import {expect, test} from "bun:test";
import {ContentText, inspectionB, rowA, rowB, rowC, runsPage, statusA, statusB} from "../browser/reviews-fixture";
import {reviewsCopy as copy} from "./i18n/ko";
import {
  composeReviewsArea, headLabel, headStateLabel, hideTokens, hideValue, namesMulgaeLocator, parseContent, parseFindingsPage, parseInspection, parseNext,
  parseRunsPage, parseStatus, reviewsAttr, reviewsHealth, ShapeError, type AreaState, type WatchSummary,
} from "./reviews-model";

const live: WatchSummary = {connection: "live", incompatible: false, sawFrame: true, empty: false};

test("closed DTO parsers keep the projection fields and reject shape violations", () => {
  const page = parseRunsPage({...runsPage([rowA, rowB, rowC], 2, [{code: "unreadable_run_omitted", category: "artifact", retryable: false}]),
    unknown_member: {x: 1}});
  expect(page.omitted_count).toBe(2);
  expect(page.runs.map(row => row.run_id)).toEqual([rowA.run_id, rowB.run_id, rowC.run_id]);
  expect(page.runs[0]).toMatchObject({scope: "workspace", head_oid: null, head_state: "not_applicable"});
  expect(page.runs[1]).toMatchObject({scope: "stage", ci_decision: "pass", head_oid: rowB.head_oid, head_state: "resolved", parent_run_id: rowA.run_id});
  expect(page.reasons).toEqual([{code: "unreadable_run_omitted", category: "artifact", retryable: false, message: null}]);
  expect(page.runs[0]!.ci_decision).toBeNull();
  // Nullable run_state is accepted on runs list rows, status and inspect.
  expect(parseRunsPage(runsPage([{run_id: rowA.run_id, run_state: null}])).runs[0]!.run_state).toBeNull();
  expect(parseStatus({run_id: rowA.run_id, run_state: null, publication_status: "not_published"}).run_state).toBeNull();
  expect(parseStatus(statusA("completed")).publication_receipt).toBe(statusA("completed").publication_receipt as string);
  expect(parseStatus(statusB).composite_attempts[0]).toMatchObject({attempt_id: "1", reused: false});
  const inspection = parseInspection(inspectionB);
  expect(inspection.has_findings).toBe(true);
  expect(inspection.head_state).toBe("resolved");
  expect(inspection.requirements).toMatchObject({partial: false, items: [{requirement_id: "REQ-1"}]});
  expect(parseInspection({...inspectionB, requirements: {...inspectionB.requirements, next_cursor: "opaque"}}).requirements!.partial).toBe(true);
  expect(inspection.findings.map(finding => finding.id)).toEqual(["F001", "F002", "F003"]);
  // Status-shaped inspect branch carries no findings[] array.
  const statusInspect = parseInspection({kind: "status_read", run_id: rowA.run_id, run_state: null, publication_status: "staged",
    scope: "workspace", head_oid: null, head_state: "not_applicable", reasons: [{code: "publication_staged", category: "artifact", retryable: false}]});
  expect(statusInspect).toMatchObject({kind: "status_read", has_findings: false, run_state: null, publication_status: "staged",
    head_state: "not_applicable", findings: [], reasons: [{code: "publication_staged", category: "artifact", retryable: false, message: null}]});
  expect(parseFindingsPage({findings: []})).toEqual({returned_count: null, finding_count: null, minimum_severity: null, findings: [], reasons: []});
  expect(parseContent({content: "x", total_bytes: 10, returned_bytes: 1, next_offset: 1, requirement_id: "REQ-1", media_type: "application/json",
    encoding: "utf8"})).toMatchObject({total_bytes: 10, returned_bytes: 1, next_offset: 1, requirement_id: "REQ-1", media_type: "application/json",
    encoding: "utf8", reasons: []});
  const violations: [string, () => unknown][] = [
    ["unsafe integer", () => parseRunsPage({...runsPage(), omitted_count: 2 ** 53})],
    ["negative integer", () => parseRunsPage({...runsPage([{...rowA, role_path_total: -1}])})],
    ["fraction", () => parseStatus({...statusB, role_path_total: 1.5})],
    ["missing omitted_count", () => parseRunsPage({runs: []})],
    ["missing run_id", () => parseRunsPage(runsPage([{...rowA, run_id: undefined}]))],
    ["number string", () => parseRunsPage(runsPage([{...rowA, run_state: 3}]))],
    ["string list", () => parseRunsPage(runsPage([{...rowA, context_refs: [1]}]))],
    ["boolean", () => parseRunsPage(runsPage([{...rowA, diagnostic_only: "false"}]))],
    ["rows", () => parseRunsPage({omitted_count: 0, runs: {}})],
    ["finding id", () => parseFindingsPage({findings: [{severity: "high"}]})],
    ["content", () => parseContent({content: 7})],
    ["zero next_offset", () => parseContent({content: "x", next_offset: 0})],
    ["document", () => parseStatus(null)],
  ];
  for (const [name, parse] of violations) expect(parse, name).toThrow(ShapeError);
});

test("the page token is null or a non-empty string", () => {
  expect(parseNext(undefined)).toBeNull();
  expect(parseNext({next_cursor: null})).toBeNull();
  expect(parseNext({next_cursor: "opaque"})).toBe("opaque");
  for (const bad of [{next_cursor: 7}, {next_cursor: ""}]) expect(() => parseNext(bad)).toThrow(ShapeError);
});

test("advisory labels carry no approval word and head_oid/head_state labels follow scope", () => {
  for (const label of [copy.labels.ciDecision, copy.labels.contentVerdict]) {
    expect(label).toContain("참고용");
    for (const word of ["승인됨", "통과", "approved", "✓", "✔"]) expect(label).not.toContain(word);
  }
  expect(copy.labels.ciDecision).toBe("CI 판정 (참고용, 승인 아님)");
  expect(headLabel("stage")).toBe("접수 시점 HEAD (검토 대상 식별자 아님)");
  expect(headLabel("workspace")).toBe(copy.labels.admissionHead);
  for (const scope of ["head", "commit", "diff", null, "unknown"]) expect(headLabel(scope)).toBe(copy.labels.headOid);
  expect(headStateLabel("resolved")).toBe(copy.headStates.resolved!);
  expect(headStateLabel("unborn")).toBe(copy.headStates.unborn!);
  expect(headStateLabel("not_applicable")).toBe(copy.headStates.not_applicable!);
  expect(headStateLabel("unknown")).toBe(copy.headStates.unknown!);
  expect(headStateLabel(null)).toBeNull();
  expect(copy.labels.parent).toBe("이전 실행");
});

test("the .mulgae/ filter matches every vector on a normalized copy (T4-D5)", () => {
  const vectors = [".mulgae/runs/a", "mulgae://x", "(mulgae://runs/x)", "<Mulgae://y>", ".MULGAE/", ".mulgae\\x",
    ".mul\u200bgae/x", ".mulgae\ufeff/x", "mulgae:\ufeff//x", "\uff4d\uff55\uff4c\uff47\uff41\uff45://x", "MULGAE://runs/x"];
  for (const vector of vectors) {
    expect(namesMulgaeLocator(vector), vector).toBe(true);
    expect(hideValue(vector), vector).toBe("(숨김)");
  }
  for (const benign of ["mulgae", "mulgae:/x", "aq:mulgae:run:r_1", "Mulgae review", ".mulgaex/"]) {
    expect(namesMulgaeLocator(benign), benign).toBe(false);
    expect(hideValue(benign)).toBe(benign);
  }
  expect(hideTokens("see (mulgae://runs/x), <Mulgae://y> and .mul\u200bgae/z.")).toBe("see ([숨김]), <[숨김]> and [숨김].");
  // U+FEFF is both \p{Cf} and JS whitespace: it must not split a token (rv1 N1).
  expect(hideTokens("see .mulgae\ufeff/runs/y now")).toBe("see [숨김] now");
  expect(hideTokens("see (mulgae:\ufeff//x) now")).toBe("see ([숨김]) now");
  const hidden = hideTokens(ContentText);
  for (const canary of [".mulgae/", "mulgae://", "Mulgae://"]) expect(hidden).not.toContain(canary);
  expect(hidden).toContain("([숨김])");
  expect(hidden).toContain("<[숨김]>");
  expect(hidden.startsWith("Check /Users/canary/src/x.go and [숨김] then")).toBe(true);
});

test("reviewsAttr returns only literals from its closed table", () => {
  expect(reviewsAttr("area", "outOfScope")).toBe("outOfScope");
  expect(reviewsAttr("local", "true")).toBe("true");
  expect(reviewsAttr("runKind", "other")).toBe("other");
  // @ts-expect-error a raw tool string is not an attribute value
  expect(() => reviewsAttr("runKind", "<img src=x>")).toThrow();
  // @ts-expect-error a raw tool string is not an attribute value
  expect(() => reviewsAttr("area", "running")).toThrow();
});

test("composition precedence (§1.6)", () => {
  expect(composeReviewsArea("error", "usable", live)).toBe("workspacesError");
  expect(composeReviewsArea("none", "usable", live)).toBe("noWorkspace");
  expect(composeReviewsArea("unknown", "usable", live)).toBe("unknownWorkspace");
  expect(composeReviewsArea("pending", "usable", live)).toBe("loading");
  expect(composeReviewsArea("selected", "loading", live)).toBe("loading");
  for (const stop of ["unregistered", "disabled", "absent", "remoteHidden", "incompatible", "outOfScope"] as const) {
    expect(composeReviewsArea("selected", stop, live)).toBe(stop);
  }
  expect(reviewsHealth("remoteHidden", true)).toBe("outOfScope");
  expect(reviewsHealth("remoteHidden", false)).toBe("remoteHidden");
  expect(reviewsHealth("usable", true)).toBe("usable");
  // A browser listing has no registration: enabled=false arrives as unavailable; only the desktop shows disabled.
  expect(composeReviewsArea("selected", "unavailable", {...live, sawFrame: false, connection: "connecting"})).toBe("unavailable");
  expect(composeReviewsArea("selected", "busy", {...live, sawFrame: false, connection: "connecting"})).toBe("busy");
  expect(composeReviewsArea("selected", "unavailable", live)).toBe("live");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "incompatibleOpen"})).toBe("incompatible");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "incompatibleClosed"})).toBe("incompatible");
  expect(composeReviewsArea("selected", "usable", {...live, incompatible: true})).toBe("incompatible");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "outage"})).toBe("unavailable");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "waiting"})).toBe("unavailable");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "busy"})).toBe("busy");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "idle", failure: "denied"})).toBe("denied");
  expect(composeReviewsArea("selected", "usable", {...live, connection: "idle", failure: "unavailable"})).toBe("unavailable");
  expect(composeReviewsArea("selected", "usable", {...live, target: "targetMissing"})).toBe("targetMissing");
  expect(composeReviewsArea("selected", "usable", {...live, target: "targetIncompatible"})).toBe("targetIncompatible");
  expect(composeReviewsArea("selected", "usable", {...live, sawFrame: false, connection: "connecting"})).toBe("loading");
  expect(composeReviewsArea("selected", "usable", {...live, empty: true})).toBe("empty");
  expect(composeReviewsArea("selected", "usable", live)).toBe("live");
});

test("every area state has distinct copy", () => {
  const areas: AreaState[] = ["workspacesError", "noWorkspace", "unknownWorkspace", "loading", "unregistered", "disabled", "absent",
    "remoteHidden", "outOfScope", "unavailable", "denied", "incompatible", "busy", "empty", "targetMissing", "targetIncompatible", "live"];
  expect(new Set(areas.map(area => copy.state[area])).size).toBe(areas.length);
  for (const area of areas) expect(copy.state[area], area).toBeTruthy();
  expect(copy.state.remoteHidden).toBe("이 연결에서는 Mulgae를 볼 수 없습니다. Mac에서 등록과 원격 노출을 확인하세요");
  const runStates = ["busy", "runMissing", "resultGone", "refresh", "unavailable", "denied", "loading"];
  expect(new Set(runStates.map(state => copy.run[state])).size).toBe(runStates.length);
  for (const forbidden of [".mulgae", "mulgae://", "/v1/"]) expect(JSON.stringify(copy)).not.toContain(forbidden);
});
