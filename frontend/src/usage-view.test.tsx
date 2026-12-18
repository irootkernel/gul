import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {runCockpitView} from "../browser/cockpit-view-fixture";
import {usageCopy as copy} from "./i18n/ko";
import {UsageRows} from "./usage-view";

test("Usage renders only finite ok percentages, reports cleanup separately and respects the reported period", () => {
  const observed_at = "2026-12-08T01:02:00Z";
  const render = (values: Record<string, unknown>) => renderToStaticMarkup(<UsageRows snapshot={{observed_at,
    rows: [{provider: "codex", account: "<b>work</b>\u001b\u202e", ...values}],
  }} />);
  const measured = render({status: "ok", used_percent: 0, period: "five-hour", reset_at: "reset-marker\u001b\u202e", cleanup_failed: true});
  for (const value of ["0%", "five-hour", "reset-marker\\u{001B}\\u{202E}", copy.status.cleanup_failed, "2026-12-08 01:02:00 UTC", 'dateTime="2026-12-08T01:02:00.000Z"', "&lt;b&gt;work&lt;/b&gt;", "\\u{001B}\\u{202E}"]) {
    expect(measured).toContain(value);
  }
  expect(measured).not.toContain("<b>work");
  expect(render({status: "ok", used_percent: 17.5, period: "daily", reset_at: null})).toContain("17.5%");
  expect(render({status: "ok", used_percent: 17.5, period: "daily", reset_at: null})).not.toContain(copy.resetAt);
  // Non-null reset_at renders even when period is absent; null/absent reset_at stays hidden.
  const resetOnly = render({status: "ok", used_percent: 12, reset_at: "2026-09-26T08:36:14Z"});
  expect(resetOnly).toContain(copy.periodUnreported);
  expect(resetOnly).toContain(copy.resetAt);
  expect(resetOnly).toContain("2026-09-26 08:36:14 UTC");
  expect(resetOnly).toContain('dateTime="2026-09-26T08:36:14.000Z"');
  for (const used_percent of [undefined, "0", Infinity]) {
    const html = render({status: "ok", used_percent, reset_at: null, cleanup_failed: false});
    expect(html).toContain(copy.periodUnreported);
    expect(html).toContain(copy.measurementMissing);
    expect(html).not.toContain(copy.status.cleanup_failed);
    expect(html).not.toContain(copy.resetAt);
    expect(html).not.toContain("%");
  }
  for (const [status, label] of Object.entries(copy.status).filter(([status]) => status !== "ok")) {
    const html = render({status, used_percent: 99});
    expect(html).toContain(label);
    expect(html).not.toContain("%");
  }
  expect(render({status: "__proto__", used_percent: 0})).toContain(copy.status.unknown_status);
});

test("Usage waits for its health, accepts busy cache reads, and explicit refresh supersedes a late snapshot", () => {
  runCockpitView(`
    const {UsageView} = await import("./frontend/src/usage-view.tsx");
    const {createUsageClient} = await import("./frontend/src/usage-client.ts");
    const calls = [], healthCalls = [];
    let registration = "unavailable", late, refresh;
    const clients = {settings: {async listTools(input) {
      healthCalls.push(input);
      return {tools: [{toolId: "gaebokchi", health: registration}]};
    }}};
    const client = createUsageClient(async (method, input, signal) => {
      calls.push({method, input});
      if (input.operation === "snapshot") return new Promise(resolve => {late = {resolve, signal};});
      return new Promise(resolve => {refresh = resolve;});
    });
    const app = react.createElement(UsageView, {client, clients});
    assert.ok((await draw(app)).includes(manualToolCopy.unavailable));
    assert.equal(controls.get(usage.refresh).disabled, true);
    assert.equal(calls.length, 0);
    registration = "busy";
    click(toolRegistryCopy.retry);
    await draw(app);
    assert.deepEqual(calls, [{method: "Invoke", input: {tool: "gaebokchi", operation: "snapshot"}}]);
    assert.deepEqual(healthCalls, [{toolId: "gaebokchi", workspaceId: undefined}, {toolId: "gaebokchi", workspaceId: undefined}]);
    pulse();
    await draw(app);
    assert.equal(calls.length, 1);
    assert.equal(healthCalls.length, 2);
    const button = controls.get(usage.refresh);
    click(usage.refresh);
    button.onClick();
    await draw(app);
    assert.equal(controls.get(usage.refresh).disabled, true);
    assert.equal(late.signal.aborted, true);
    assert.deepEqual(calls.slice(1), [{method: "Invoke", input: {tool: "gaebokchi", operation: ""}}]);
    refresh(usageReply("ready", "fresh-account", "02"));
    assert.ok((await draw(app)).includes("fresh-account"));
    late.resolve(usageReply("ready", "stale-account", "01"));
    const page = await draw(app);
    assert.ok(page.includes("fresh-account") && page.includes(observedUtc("02")) && !page.includes("stale-account") && !page.includes(observedUtc("01")), page);
  `);
});

test("Usage re-entry waits for a fresh health result before requesting the snapshot", () => {
  runCockpitView(`
    const {UsageView} = await import("./frontend/src/usage-view.tsx");
    const {createUsageClient} = await import("./frontend/src/usage-client.ts");
    let completeHealth, healthCalls = 0;
    const tools = health => ({tools: [{toolId: "gaebokchi", health}]});
    const clients = {settings: {async listTools() {
      healthCalls++;
      if (healthCalls === 2) return new Promise(resolve => {completeHealth = resolve;});
      return tools("compatible");
    }}};
    const calls = [];
    const client = createUsageClient(async (_, input) => {calls.push(input.operation); return usageReply("empty");});
    const app = react.createElement(UsageView, {client, clients});
    assert.ok((await draw(app)).includes(usage.empty));
    assert.deepEqual(calls, ["snapshot"]);
    await draw(null);
    await draw(app);
    assert.equal(healthCalls, 2);
    assert.deepEqual(calls, ["snapshot"]);
    completeHealth(tools("unavailable"));
    assert.ok((await draw(app)).includes(manualToolCopy.unavailable));
    assert.deepEqual(calls, ["snapshot"]);
    click(toolRegistryCopy.retry);
    assert.ok((await draw(app)).includes(usage.empty));
    assert.deepEqual(calls, ["snapshot", "snapshot"]);
  `);
});

test("Usage applies returned interruption snapshots and preserves rows and time on missing data or errors", () => {
  runCockpitView(`
    const {UsageView} = await import("./frontend/src/usage-view.tsx");
    const {createUsageClient} = await import("./frontend/src/usage-client.ts");
    let next = usageReply("empty");
    const calls = [];
    const clients = {settings: {async listTools() {return {tools: [{toolId: "gaebokchi", health: "compatible"}]};}}};
    const client = createUsageClient(async (method, input) => {calls.push({method, input}); return next;});
    const app = react.createElement(UsageView, {client, clients});
    assert.ok((await draw(app)).includes(usage.empty));
    const update = async response => {
      const before = calls.length;
      next = response;
      click(usage.refresh);
      const page = await draw(app);
      assert.equal(calls.length, before + 1);
      assert.equal(calls.at(-1).input.operation, "");
      return page;
    };
    let page = await update(usageReply("timeout"));
    assert.ok(page.includes(usage.timeout) && !page.includes(usage.fetchedAt));
    page = await update(usageReply("cancelled"));
    assert.ok(page.includes(usage.cancelled) && !page.includes(usage.fetchedAt));
    assert.ok((await update(usageReply("ready", "first", "01"))).includes("first"));
    let account = "first", second = "01";
    for (const state of ["timeout", "cancelled"]) {
      for (const response of [usageReply(state), usageReply(state, account, second)]) {
        page = await update(response);
        assert.ok(page.includes(usage[state]) && page.includes(account) && page.includes(observedUtc(second)), page);
      }
      const prior = account, priorSecond = second;
      account = state + "-result";
      second = state === "timeout" ? "02" : "03";
      page = await update(usageReply(state, account, second));
      assert.ok(page.includes(usage[state]) && page.includes(account) && page.includes(observedUtc(second)) &&
        !page.includes(prior) && !page.includes(observedUtc(priorSecond)), page);
    }
    for (const [status, code, label, header, headerUtc] of [
      [429, "busy", usage.busy], [429, "usage_cooldown", usage.cooldown, observed("04"), observedUtc("04")],
      [429, "usage_cooldown", usage.cooldown], [502, "USAGE_QUERY_FAILED", usage.errors.queryFailed],
      [502, "output_overflow", usage.errors.overflow], [503, "unavailable", usage.errors.unavailable],
      [409, "incompatible", usage.errors.incompatible], [403, "denied", usage.errors.denied],
    ]) {
      page = await update(Response.json({code}, {status, headers: header ? {"X-Gul-Usage-Fetched-At": header} : {}}));
      assert.ok(page.includes(label) && page.includes(account) && page.includes(observedUtc(second)), page);
      assert.equal(page.includes(usage.lastFetchedAt), Boolean(header));
      if (headerUtc) assert.ok(page.includes(headerUtc));
    }
  `);
});

test("R13: UsageView surfaces ListTools error metadata through ErrorCard", () => {
  runCockpitView(`
    const {ConnectError, Code} = await import("@connectrpc/connect");
    const {UsageView} = await import("./frontend/src/usage-view.tsx");
    const {createUsageClient} = await import("./frontend/src/usage-client.ts");
    const clients = {settings: {async listTools() {
      throw new ConnectError("tools unavailable", Code.Unavailable, new Headers({
        "x-gul-request-id": "66666666-7777-8888-9999-aaaaaaaaaaaa",
        "x-gul-error-code": "unavailable",
        "x-gul-error-reason": "provider_offline",
      }));
    }}};
    const client = createUsageClient(async () => usageReply("empty"));
    const page = await draw(react.createElement(UsageView, {client, clients}));
    assert.ok(page.includes("66666666-7777-8888-9999-aaaaaaaaaaaa"), page);
    assert.ok(page.includes("503") && page.includes("provider_offline") && page.includes("gul.v2.SettingsService/ListTools"), page);
  `);
});
