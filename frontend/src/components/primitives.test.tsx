import {describe, expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {EmptyCard} from "./empty-card";
import {PageHeader} from "./page-header";
import {SplitPane} from "./split-pane";
import {SubTabs, nextSubTabIndex, type SubTabItem} from "./sub-tabs";
import {Timestamp, formatLocalTimestamp, formatUtcTimestamp, resolveTimestampDate} from "./timestamp";
import {WorkspacePicker} from "./workspace-picker";
import {WorktreePicker, worktreeDisplayName} from "./worktree-picker";

describe("shared UI primitives", () => {
  test("PageHeader renders kicker, title, subtitle, meta, and actions cleanly", () => {
    const html = renderToStaticMarkup(
      <PageHeader
        kicker="품질·관측"
        title="Podway"
        subtitle="워크트리별 실행 그래프 및 블로커를 확인합니다."
        meta={<span>상태: 정상</span>}
        actions={<button type="button">새로고침</button>}
      />,
    );
    expect(html).toContain("gul-page-header");
    expect(html).toContain("<h1 class=\"gul-page-header__title\">Podway</h1>");
    expect(html).toContain("품질·관측");
    expect(html).toContain("워크트리별 실행 그래프");
    expect(html).toContain("상태: 정상");
    expect(html).toContain("새로고침");
  });

  test("SplitPane renders accessible sidebar region and main pane", () => {
    const html = renderToStaticMarkup(
      <SplitPane sidebar={<p>사이드 목록</p>} sidebarLabel="워크트리 목록" ratio="balanced">
        <p>상세 패널</p>
      </SplitPane>,
    );
    expect(html).toContain("gul-split-pane gul-split-pane--balanced");
    expect(html).toContain('role="region" aria-label="워크트리 목록"');
    expect(html).toContain("사이드 목록");
    expect(html).toContain("상세 패널");
  });

  test("WorkspacePicker excludes hidden workspaces and escapes untrusted names", () => {
    const html = renderToStaticMarkup(
      <WorkspacePicker
        workspaces={[
          {workspaceId: "ws-1", displayName: "Repo <main>"},
          {workspaceId: "ws-hidden", displayName: "Hidden", hidden: true},
        ]}
        value="ws-1"
        onChange={() => {}}
      />,
    );
    expect(html).toContain('value="ws-1" selected=""');
    expect(html).toContain("Repo &lt;main&gt;");
    expect(html).not.toContain("ws-hidden");

    const withAll = renderToStaticMarkup(
      <WorkspacePicker
        workspaces={[{workspaceId: "ws-1", displayName: "Main"}]}
        value=""
        allOptionLabel="모든 워크스페이스"
        onChange={() => {}}
      />,
    );
    expect(withAll).toContain("모든 워크스페이스");
  });

  test("WorktreePicker renders list mode with badges, status slot, and pagination, plus select mode", () => {
    const rows = [
      {ref: "ref-1", branch: "main", head: "abcdef1234567890", primary: true},
      {ref: "ref-2", branch: "", head: "1122334455667788", detached: true},
    ];
    expect(worktreeDisplayName(rows[0]!)).toBe("main");
    expect(worktreeDisplayName(rows[1]!)).toBe("112233445566");

    const listHtml = renderToStaticMarkup(
      <WorktreePicker
        worktrees={rows}
        selected="ref-1"
        onSelect={() => {}}
        renderStatus={row => <span>status:{row.ref}</span>}
        hasPrevious={false}
        hasNext={true}
        onPrevious={() => {}}
        onNext={() => {}}
      />,
    );
    expect(listHtml).toContain('aria-pressed="true"');
    expect(listHtml).toContain("기본 워크트리");
    expect(listHtml).toContain("분리된 HEAD");
    expect(listHtml).toContain("status:ref-1");
    expect(listHtml).toContain("다음 워크트리");

    const selectHtml = renderToStaticMarkup(
      <WorktreePicker mode="select" worktrees={rows} selected="ref-2" onSelect={() => {}} />,
    );
    expect(selectHtml).toContain("<select");
    expect(selectHtml).toContain('value="ref-2" selected=""');
  });

  test("SubTabs implements WAI-ARIA roving tabindex and ArrowLeft/ArrowRight/Home/End navigation", () => {
    const items: SubTabItem<"a" | "b" | "c" | "d">[] = [
      {id: "a", label: "일반", count: 2, controls: "panel-a"},
      {id: "b", label: "원격 접속", disabled: true, controls: "panel-b"},
      {id: "c", label: "도구 등록", controls: "panel-c"},
      {id: "d", label: "진단", controls: "panel-d"},
    ];
    const html = renderToStaticMarkup(
      <SubTabs items={items} activeId="c" onChange={() => {}} label="설정 섹션" />,
    );
    expect(html).toContain('role="tablist" aria-label="설정 섹션"');
    expect(html).toContain('role="tab" tabindex="0" aria-selected="true" aria-controls="panel-c"');
    expect(html).toContain('role="tab" tabindex="-1" aria-selected="false" aria-controls="panel-a"');
    expect(html).toContain("tabular-nums");
    expect(html).toContain("(2)");

    // Roving index skips disabled item "b" (index 1)
    expect(nextSubTabIndex(items, 0, "ArrowRight")).toBe(2);
    expect(nextSubTabIndex(items, 2, "ArrowLeft")).toBe(0);
    expect(nextSubTabIndex(items, 3, "ArrowRight")).toBe(0);
    expect(nextSubTabIndex(items, 0, "ArrowLeft")).toBe(3);
    expect(nextSubTabIndex(items, 2, "Home")).toBe(0);
    expect(nextSubTabIndex(items, 0, "End")).toBe(3);
    expect(nextSubTabIndex(items, 0, "Enter")).toBeUndefined();

    // When activeId is empty (e.g. initial Sanho/archived Podway view), the first non-disabled tab stays keyboard-focusable.
    const noActiveHtml = renderToStaticMarkup(
      <SubTabs items={items} activeId="" onChange={() => {}} label="보기" />,
    );
    expect(noActiveHtml).toContain('role="tab" tabindex="0" aria-selected="false" aria-controls="panel-a"><span>일반</span>');
    expect(noActiveHtml).not.toContain('aria-selected="true"');
    const firstDisabledHtml = renderToStaticMarkup(
      <SubTabs
        items={[{id: "x", label: "잠김", disabled: true}, {id: "y", label: "가능"}]}
        activeId=""
        onChange={() => {}}
        label="보기"
      />,
    );
    expect(firstDisabledHtml).toContain('disabled=""');
    expect(firstDisabledHtml).toContain('tabindex="0" aria-selected="false"><span>가능</span>');
  });

  test("EmptyCard renders standardized status region with optional title and action", () => {
    const html = renderToStaticMarkup(
      <EmptyCard
        title="표시할 항목 없음"
        message="연결된 워크트리 기록이 아직 없습니다."
        action={<button type="button">다시 읽기</button>}
      />,
    );
    expect(html).toContain('role="status"');
    expect(html).toContain("gul-empty-card");
    expect(html).toContain("표시할 항목 없음");
    expect(html).toContain("연결된 워크트리 기록이 아직 없습니다.");
    expect(html).toContain("다시 읽기");
  });

  test("Timestamp formats local, relative, UTC, protobuf seconds, and invalid fallbacks cleanly", () => {
    const now = Date.UTC(2026, 11, 18, 12, 0, 0);
    const twoMinutesAgo = new Date(now - 2 * 60_000);
    const relativeHtml = renderToStaticMarkup(<Timestamp value={twoMinutesAgo.toISOString()} now={now} />);
    expect(relativeHtml).toContain(`dateTime="${twoMinutesAgo.toISOString()}"`);
    expect(relativeHtml).toContain("tabular-nums");
    expect(relativeHtml).toContain(">2분 전</time>");
    expect(relativeHtml).not.toContain(">2026-12-18T11:58");

    const utcHtml = renderToStaticMarkup(<Timestamp value={twoMinutesAgo} mode="utc" />);
    expect(utcHtml).toContain(formatUtcTimestamp(twoMinutesAgo));

    const protoDate = resolveTimestampDate({seconds: BigInt(Math.floor(now / 1000)), nanos: 0});
    expect(protoDate?.getTime()).toBe(now);
    const localHtml = renderToStaticMarkup(<Timestamp value={{seconds: BigInt(Math.floor(now / 1000))}} mode="local" />);
    expect(localHtml).toContain(formatLocalTimestamp(new Date(now)));

    const badHtml = renderToStaticMarkup(<Timestamp value="not-a-timestamp" fallback="미관측" />);
    expect(badHtml).toContain(">미관측</span>");
    expect(renderToStaticMarkup(<Timestamp value={null} />)).toContain(">—</span>");
    const untrustedFallback = renderToStaticMarkup(
      <Timestamp value="reset-raw" fallback={"<b>bad</b>\u001b\u202e"} />,
    );
    expect(untrustedFallback).toContain("&lt;b&gt;bad&lt;/b&gt;\\u{001B}\\u{202E}");
    expect(untrustedFallback).not.toContain("<b>bad");
  });
});
