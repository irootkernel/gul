import {expect, test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {renderToStaticMarkup} from "react-dom/server";
import {SafeActivitySchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {CompareFixedRevisionsResponseSchema, FileGitState, FilePreviewKind} from "../../api/generated/ts/gul/v2/gul_pb";
import {textDiff, pairRows, sequenceDiff} from "./file-diff";
import {ChronoStepCard, TurnActivity, turnHasEnded} from "./turn-activity";
import {FileComparison} from "./file-comparison";

test("diff reconstructs both exact revisions including Unicode, empty sides and missing final newline", () => {
  for (const [before, after] of [["", "new\n"], ["old\n", ""], ["한글\r\nend", "한글\r\n다음\n"], ["same\n", "same"], ["a\nb\nc\n", "a\nB\nc\nd\n"]] as const) {
    const rows = textDiff(before!, after!);
    expect(rows.filter(row => row.kind !== "add").map(row => row.text).join("")).toBe(before);
    expect(rows.filter(row => row.kind !== "remove").map(row => row.text).join("")).toBe(after);
    expect(pairRows(rows).filter(row => row.before).map(row => row.before!.text).join("")).toBe(before);
    expect(pairRows(rows).filter(row => row.after).map(row => row.after!.text).join("")).toBe(after);
  }
  const coarse = sequenceDiff(["old", "shared", "end"], ["new", "shared", "end"], 1);
  expect(coarse.some(row => row.coarse)).toBe(true);
  expect(coarse.filter(row => row.kind !== "add").map(row => row.text)).toEqual(["old", "shared", "end"]);
  expect(coarse.filter(row => row.kind !== "remove").map(row => row.text)).toEqual(["new", "shared", "end"]);
});

test("500-line comparison keeps unchanged rows, counts and changed word highlighting", () => {
  const before = Array.from({length: 500}, (_, index) => `const value${index} = 42;\n`).join("");
  const after = before.replace("value250 = 42", "value250 = 43");
  const rows = textDiff(before, after);
  expect(rows.filter(row => row.kind === "remove")).toHaveLength(1);
  expect(rows.filter(row => row.kind === "add")).toHaveLength(1);
  expect(rows.find(row => row.kind === "add")!.words!.filter(word => word.kind === "add").map(word => word.text).join("")).toBe("43");
  const html = renderToStaticMarkup(<FileComparison comparison={create(CompareFixedRevisionsResponseSchema, {state: FileGitState.AVAILABLE, head: {kind: FilePreviewKind.TEXT, text: before}, working: {kind: FilePreviewKind.TEXT, text: after}})} />);
  expect(html).toContain("<mark>43</mark>"); expect(html).toContain("+1"); expect(html).toContain("−1");
  expect(html).toContain("Unified diff"); expect(html).toContain("Side by side diff");
});

test("truncated and binary comparisons never claim complete line counts", () => {
  for (const head of [{kind: FilePreviewKind.TEXT, text: "partial", truncated: true}, {kind: FilePreviewKind.UNSUPPORTED}]) {
    const html = renderToStaticMarkup(<FileComparison comparison={create(CompareFixedRevisionsResponseSchema, {state: FileGitState.AVAILABLE, head, working: {kind: FilePreviewKind.TEXT, text: "now"}})} />);
    expect(html).not.toContain('aria-label="변경 줄 수"');
    expect(html).toContain("diff and line counts are omitted");
  }
});

test("exact terminal allowlist controls initial collapse; unknown/pruned history remains open", () => {
  for (const status of ["TURN_STATUS_COMPLETED", "TURN_STATUS_FAILED", "TURN_STATUS_INTERRUPTED", "TURN_STATUS_OUTCOME_UNKNOWN", "FUTURE_STATUS", ""]) {
    const activities = [create(SafeActivitySchema, {cursor: "12", turnId: "turn", kind: "TurnStateChanged", turnStatus: status})];
    const ended = ["TURN_STATUS_COMPLETED", "TURN_STATUS_FAILED", "TURN_STATUS_INTERRUPTED"].includes(status);
    expect(turnHasEnded(activities)).toBe(ended);
    expect(renderToStaticMarkup(<TurnActivity activities={activities} viewChanges={() => {}} />)).toContain(`aria-expanded="${!ended}"`);
  }
  expect(turnHasEnded([create(SafeActivitySchema, {cursor: "1", kind: "CommandCompleted", exitStatus: 0})])).toBe(false);
  expect(turnHasEnded([])).toBe(false);
  expect(turnHasEnded([create(SafeActivitySchema, {cursor: "9", kind: "TurnStateChanged", turnStatus: "TURN_STATUS_COMPLETED"}), create(SafeActivitySchema, {cursor: "10", kind: "TurnStateChanged", turnStatus: "TURN_STATUS_OUTCOME_UNKNOWN"})])).toBe(false);
});

test("safe usage preserves zero and uint64 counts", () => {
  const activity = create(SafeActivitySchema, {cursor: "1", kind: "UsageReported", inputTokens: 0n, outputTokens: 18446744073709551615n});
  const html = renderToStaticMarkup(<ChronoStepCard activity={activity} index={0} />);
  expect(html).toContain("입력 0"); expect(html).toContain("18446744073709551615");
  expect(html).toContain("사용량");
});

test("line-ending-only changes remain visible and shared diff copy respects the locale", () => {
  const comparison = create(CompareFixedRevisionsResponseSchema, {state: FileGitState.AVAILABLE, head: {kind: FilePreviewKind.TEXT, text: "same\r\n"}, working: {kind: FilePreviewKind.TEXT, text: "same\n"}});
  const english = renderToStaticMarkup(<FileComparison comparison={comparison} />);
  expect(english).toContain("Line ending: CRLF");
  expect(english).toContain("Line ending: LF");
  expect(english).not.toMatch(/[가-힣]/);
  const korean = renderToStaticMarkup(<FileComparison comparison={comparison} locale="ko" />);
  expect(korean).toContain("줄 끝 형식: CRLF");
  expect(korean).toContain('role="region" tabindex="0"');
  expect(korean).toContain("삭제:");
  expect(korean).toContain("추가:");
});
