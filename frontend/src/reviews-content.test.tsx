import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {ContentF001, ContentText} from "../browser/reviews-fixture";
import {reviewsCopy as copy} from "./i18n/ko";
import {ReviewsContent} from "./reviews-content";
import {contentLines, type ContentPanel, type ContentState} from "./reviews-watch";

// The read, continuation, digest, cap and clearing logic is exercised
// through ReviewsWatch in reviews-watch.test.ts ("content reads run only on
// Mac-local ingress…" and "content lines are filtered first…"). This file
// covers what the content panel renders.

const observed_at = "2026-12-10T00:00:05Z";
const live = (extra: Partial<ContentPanel> = {}): ContentPanel => {
  const {lines, limited} = contentLines(ContentText);
  return {selector: {kind: "finding", finding: "F001"}, state: "live", raw: ContentText, lines, limited, sha256: ContentF001,
    totalBytes: ContentText.length, returnedBytes: ContentText.length, mediaType: "application/json", encoding: "utf8",
    next: 64, observedAt: observed_at, ...extra};
};
const render = (content: ContentPanel) => renderToStaticMarkup(<ReviewsContent content={content} onContinue={() => {}} onClose={() => {}} />);

test("T2's content text renders filtered, as one text span per line", () => {
  const html = render(live());
  expect(html).toContain(`data-reviews-content-state="live"`);
  expect(html).toContain(`data-reviews-local="true"`);
  expect(html).not.toMatch(/\.mulgae\/|mulgae:\/\//iu);
  expect(html).toContain("[숨김]");
  expect(html).toContain("([숨김])");
  // T2's server filter owns the other canaries; the client renders what remains, inertly.
  const body = /<div class="reviews-content-body">(.*?)<\/div>/su.exec(html)![1]!;
  expect(body.replace(/<span class="reviews-line">[^<]*<\/span>/gu, "")).toBe("");
  expect(html).toContain(`${copy.labels.bytes} ${ContentText.length} · `);
  expect(html).toContain(ContentF001);
  expect(html).toContain(`<button type="button">${copy.content.continue}</button>`);
  expect(html).toContain(`<time dateTime=`);
});

test("multi-line text keeps its order; limited text shows the notice and no continuation", () => {
  const {lines, limited} = contentLines("one\r\ntwo\n\nfour");
  expect(lines).toEqual(["one", "two", "", "four"]);
  const html = render(live({lines, limited}));
  expect([...html.matchAll(/<span class="reviews-line">([^<]*)<\/span>/gu)].map(match => match[1])).toEqual(lines);
  const capped = render(live({limited: true}));
  expect(capped).toContain(copy.content.displayLimit!);
  expect(capped).not.toContain(copy.content.continue);
  expect(render(live({next: null}))).not.toContain(copy.content.continue);
});

test("both read-report variants and a finding name their selection", () => {
  expect(render(live())).toContain(`${copy.labels.findingId}: <span>F001</span>`);
  expect(render(live({selector: {kind: "role", role: "security"}}))).toContain(`${copy.labels.role}: <span>security</span>`);
  expect(render(live({selector: {kind: "requirement", requirement: "REQ-1"}}))).toContain(`${copy.labels.requirements}: <span>REQ-1</span>`);
  expect(render(live({selector: {kind: "role", role: ".mulgae/x"}}))).toContain(`${copy.labels.role}: <span>(숨김)</span>`);
});

test("every non-live content state renders its own copy and no lines", () => {
  const states: ContentState[] = ["loading", "refresh", "unavailable", "denied", "resultGone", "missing"];
  const copies = new Set<string>();
  for (const state of states) {
    const html = render(live({state}));
    expect(html).toContain(`data-reviews-content-state="${state}"`);
    expect(html).toContain(copy.content[state]!);
    expect(html).not.toContain("reviews-content-body");
    expect(html).not.toContain(copy.content.continue);
    copies.add(copy.content[state]!);
  }
  expect(copies.size).toBe(states.length);
});
