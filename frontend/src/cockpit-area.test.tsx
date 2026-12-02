import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {CockpitAreaState, CockpitNav, cockpitAreaState} from "./cockpit-area";
import {cockpitCopy} from "./i18n/ko";
import {cockpitAreas, formatRoute, readRoute} from "./read-router";

test("the eight cockpit links round-trip and retain the selected Workspace", () => {
  const active = {kind: "cockpit", area: "checks", workspaceId: "workspace %7A"} as const;
  const nav = renderToStaticMarkup(<CockpitNav route={active} navigate={() => {}} />);
  expect(nav.match(/<a /g)).toHaveLength(8);
  for (const area of cockpitAreas) {
    const route = {...active, area};
    const href = formatRoute(route);
    const url = new URL(href, "https://gul.test");
    expect(readRoute(url)).toEqual(route);
    expect(nav).toContain(`href="${href}"`);
    expect(nav).toContain(`>${cockpitCopy.areas[area].label}</a>`);
  }
  expect(nav).toContain(`href="${formatRoute(active)}" aria-current="page"`);
  expect(readRoute({pathname: "/cockpit/checks", search: "?workspace="})).toEqual({kind: "inbox"});
});

test("each area state has distinct copy and compatible unbuilt tools remain unavailable", () => {
  for (const state of ["unavailable", "incompatible", "busy", "empty"] as const) {
    const html = renderToStaticMarkup(<CockpitAreaState state={state} />);
    expect(html).toContain(`data-cockpit-state="${state}"`);
    expect(html).toContain(cockpitCopy.state[state]);
  }
  for (const health of [undefined, "absent", "stopped", "unregistered", "registered", "compatible"]) {
    expect(cockpitAreaState(health)).toBe("unavailable");
  }
  expect(cockpitAreaState("incompatible")).toBe("incompatible");
  expect(cockpitAreaState("target_incompatible")).toBe("incompatible");
  expect(cockpitAreaState("busy")).toBe("busy");
  const unbuilt = renderToStaticMarkup(<CockpitAreaState state={cockpitAreaState("compatible")} unbuilt />);
  expect(unbuilt).toContain(cockpitCopy.unbuilt);
  expect(unbuilt).not.toContain(cockpitCopy.state.empty);
});
