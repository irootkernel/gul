import {create} from "@bufbuild/protobuf";
import {DiagnosticHealth, ListToolsResponseSchema, ListWorkspacesResponseSchema, SettingsHealthCode, SettingsSnapshotSchema, SettingsValidationErrorSchema, ToolRowSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {newToolRegistration, parseToolEnvironment, ToolRegistry, toolSaveErrorMessage, ToolSummary} from "./tool-registry";
import {toolsKey, useToolHealth} from "./tool-health";
import type {ReadClients} from "./read-clients";
import {test, expect} from "bun:test";
import {runInProcessScenario} from "./test-support/dom-harness";
import {renderToStaticMarkup} from "react-dom/server";
import {Code, ConnectError} from "@connectrpc/connect";
import {buildDefaultSettingsPatch, canSaveDefaultSettings, ConnectionGuide, normalizeTheme, reconcileHostInputs, resolveSettingsTab, safeConnectionURL, sessionQueriesEnabled, SettingsPanel, settingsError, settingsKey, settingsTabs, workspacesKey, type DefaultDraft} from "./settings";

test("connection guidance contains only the canonical credential-free HTTPS root", () => {
  for (const url of ["https://user:password@example.ts.net/", "http://example.ts.net/", "https://example.ts.net/?token=secret", "https://example.ts.net/#secret", "https://example.ts.net/private", "not a url"]) {
    expect(safeConnectionURL(url)).toBeUndefined();
    expect(renderToStaticMarkup(<ConnectionGuide url={url} />)).not.toContain("<svg");
  }
  const url="https://gul-mac.example.ts.net/";
  const html=renderToStaticMarkup(<ConnectionGuide url={url} />);
  expect(html).toContain('href="'+url+'"');
  expect(html).toContain('aria-label="Gul 연결 주소 QR 코드"');
  expect(html).not.toContain("<img");
  expect(html).not.toContain("api.qr");
});

test("settings errors preserve bounded recovery language without transport content", () => {
  const canary="PRIVATE-PATH-CREDENTIAL-CANARY";
  expect(settingsError(new ConnectError(canary,Code.Aborted))).toContain("입력은 유지");
  expect(settingsError(new ConnectError(canary,Code.PermissionDenied))).toContain("Mac");
  expect(settingsError(new ConnectError(canary,Code.Unavailable))).not.toContain(canary);
});

test("M3 & M8: theme and enterToSend save independently of profile readiness or staleness", () => {
  expect(normalizeTheme("")).toBe("system");
  expect(normalizeTheme("light")).toBe("light");
  expect(normalizeTheme("dark")).toBe("dark");
  expect(normalizeTheme("invalid")).toBe("system");

  const emptyInitial: DefaultDraft = {profile: "", model: "", effort: "", role: "", policy: "", enterToSend: false, theme: "system"};
  expect(canSaveDefaultSettings(emptyInitial, emptyInitial, {desktop: false, profilesStale: true})).toBe(false);
  expect(canSaveDefaultSettings({...emptyInitial, enterToSend: true}, emptyInitial, {desktop: false, profilesStale: true})).toBe(true);
  expect(canSaveDefaultSettings({...emptyInitial, theme: "dark"}, emptyInitial, {desktop: false, profilesStale: true})).toBe(true);
  expect(canSaveDefaultSettings({...emptyInitial, profile: "default"}, emptyInitial, {desktop: false, profilesStale: false})).toBe(false);
  expect(canSaveDefaultSettings({...emptyInitial, profile: "default", model: "gpt-5", effort: "low"}, emptyInitial, {desktop: false, profilesStale: true})).toBe(false);
  expect(canSaveDefaultSettings({...emptyInitial, profile: "default", model: "gpt-5", effort: "low"}, emptyInitial, {desktop: false, profilesStale: false})).toBe(true);
  expect(canSaveDefaultSettings({...emptyInitial, profile: "agy-acp", model: "default", effort: ""}, emptyInitial, {desktop: false, profilesStale: false, effortRequired: false})).toBe(true);
});

test("tool registration defaults reflect I4 declarations and preserve environment values", () => {
  const podway = newToolRegistration("podway");
  expect(podway.cli?.targetFlag).toBe("--worktree");
  expect(podway.cli?.handshakeArgv).toEqual(["version", "--json", "--identity"]);
  expect(podway.pin?.kind).toBe("digest");
  expect(newToolRegistration("gaori").cli?.targetFlag).toBe("--repo");
  const mulgae = newToolRegistration("mulgae");
  expect(mulgae.cli?.targetFlag).toBe("--project-root");
  expect(mulgae.cli?.handshakeArgv).toEqual([]);
  expect(mulgae.cli?.environment).toEqual({PATH: ""});
  const sanho = newToolRegistration("sanho");
  expect(sanho.cli?.targetMode).toBe("flag");
  expect(sanho.cli?.targetFlag).toBe("-C");
  expect(sanho.cli?.handshakeArgv).toEqual(["version", "--contract", "--json"]);
  expect(sanho.pin?.kind).toBe("version-range");
  expect(sanho.pin?.min).toBe("v0.2.10");
  expect(sanho.cli?.environment.GIT_OPTIONAL_LOCKS).toBe("0");
  const usage = newToolRegistration("gaebokchi");
  expect(usage.cli?.targetMode).toBe("none");
  expect(usage.cli?.deadlineMillis).toBe(60_000);
  expect(usage.cli?.environment).toEqual({
    HOME: "", PATH: "", TMPDIR: "",
    HTTP_PROXY: "", HTTPS_PROXY: "", NO_PROXY: "", ALL_PROXY: "",
    http_proxy: "", https_proxy: "", no_proxy: "", all_proxy: "",
  });
  expect(usage.pin?.kind).toBe("schema-range");
  expect(usage.pin?.min).toBe("1");
  expect(usage.pin?.value).toBe("");
  expect(newToolRegistration("haepari").pin?.kind).toBe("protocol-range");
  const sorageDefault = newToolRegistration("sorage");
  expect(sorageDefault.pin?.kind).toBe("digest");
  expect(sorageDefault.pin?.value).toBe("sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c");
  expect(parseToolEnvironment("PATH\nSANHO_HOME=/tmp/sanho=fixture\nGIT_OPTIONAL_LOCKS=0")).toEqual({
    PATH: "", SANHO_HOME: "/tmp/sanho=fixture", GIT_OPTIONAL_LOCKS: "0",
  });
  expect(parseToolEnvironment("PATH\nPATH=/tmp")).toBeUndefined();
});

test("each tool has independent status and pending observation gets its own label", () => {
  const dolgorae = create(ToolRowSchema, {toolId: "dolgorae", health: "stopped", builtIn: true});
  const podway = create(ToolRowSchema, {toolId: "podway", health: "registered", registration: {locator: {path: "/private/fixture/bin"}}});
  const html = renderToStaticMarkup(<><ToolSummary row={dolgorae} /><ToolSummary row={podway} /></>);
  expect(html).toContain("Dolgorae</strong> · 중지됨");
  expect(html).toContain("Podway</strong> · 등록됨 · 호환성 확인 전");
  expect(html).not.toContain("/private/fixture");
});

test("desktop tools display the saved Sorage root and Gaori binary with their pins and verified health", () => {
  const sorage = newToolRegistration("sorage");
  sorage.locator!.path = "/fixture/sorage";
  sorage.pin!.value = "a".repeat(64);
  const gaori = newToolRegistration("gaori");
  gaori.locator!.path = "/fixture/gaori";
  gaori.pin!.min = "1";
  gaori.cli!.handshakeArgv = ["version", "--contract", "--json"];
  const client = new QueryClient();
  for (const desktop of [true, false]) {
    client.setQueryData(toolsKey, create(ListToolsResponseSchema, {desktop, revision: desktop ? 2n : 0n,
      tools: [sorage, gaori].map(registration => ({toolId: registration.toolId, health: "compatible", registration})),
    }));
    const html = renderToStaticMarkup(<QueryClientProvider client={client}>
      <RegistryFixture />
    </QueryClientProvider>);
    expect(html).toContain("Sorage</strong> · 호환");
    expect(html).toContain("Gaori</strong> · 호환");
    for (const detail of ["Sorage 편집", "Gaori 편집", "/fixture/sorage", "/fixture/gaori", sorage.pin!.value, "[1, ∞)", "version --contract --json"]) {
      if (desktop) expect(html).toContain(detail);
      else expect(html).not.toContain(detail);
    }
  }
});

test("only the desktop registry offers adoption of an observed Podway digest", () => {
  const registration = newToolRegistration("podway");
  registration.pin!.value = "sha256:" + "a".repeat(64);
  const observed = "sha256:" + "b".repeat(64);
  const query = new QueryClient();
  for (const desktop of [true, false]) {
    query.setQueryData(toolsKey, create(ListToolsResponseSchema, {desktop, revision: 2n,
      tools: [{toolId: "podway", health: "incompatible", registration, observedContractManifestDigest: observed}],
    }));
    const html = renderToStaticMarkup(<QueryClientProvider client={query}><RegistryFixture /></QueryClientProvider>);
    expect(html.includes(registration.pin!.value)).toBe(desktop);
    expect(html.includes(observed)).toBe(desktop);
    expect(html.includes("관측된 다이제스트 채택")).toBe(desktop);
    expect(html).not.toContain("다이제스트 채택 확인");
  }
});

function RegistryFixture() {
  const clients = {} as ReadClients;
  const tools = useToolHealth(clients);
  return <ToolRegistry clients={clients} tools={tools} workspaces={[]} disabled={false} settingsKey={settingsKey} />;
}

test("D50 desktop setup can finish with an enabled tool or visible Workspace while Dolgorae is disabled", () => {
  const location = Object.getOwnPropertyDescriptor(globalThis, "location");
  Object.defineProperty(globalThis, "location", {configurable: true, value: {search: ""}});
  try {
    for (const {workspace, enabled, restart, allowed} of [
      {workspace: "visible", allowed: true},
      {enabled: true, allowed: true},
      {workspace: "hidden", allowed: false},
      {enabled: false, allowed: false},
      {enabled: true, restart: true, allowed: false},
    ]) {
      const query = new QueryClient();
      query.setQueryData(settingsKey, create(SettingsSnapshotSchema, {
        desktop: true, restartRequired: Boolean(restart), health: {code: SettingsHealthCode.DISABLED},
        effectiveHost: {dolgoraeEnabled: false, dolgoraeAutoStart: true},
      }));
      query.setQueryData(workspacesKey, create(ListWorkspacesResponseSchema, {
        workspaces: workspace ? [{workspaceId: "fixture", hidden: workspace === "hidden"}] : [],
      }));
      query.setQueryData(toolsKey, create(ListToolsResponseSchema, {
        desktop: true, tools: [
          {toolId: "dolgorae", builtIn: true, registration: {enabled: true}},
          {toolId: "haeryong", health: "stopped", registration: {enabled: Boolean(enabled)}},
        ],
      }));
      const html = renderToStaticMarkup(<QueryClientProvider client={query}>
        <SettingsPanel clients={{} as ReadClients} wizard />
      </QueryClientProvider>);
      expect(html).toContain("Dolgorae가 비활성화되어 있습니다.");
      expect(html.match(/role="switch"/g)).toHaveLength(3);
      const complete = html.match(/<button[^>]*>초기 설정 마치기<\/button>/)?.[0];
      expect(complete).toBeDefined();
      expect(complete?.includes("disabled")).toBe(!allowed);
    }
  } finally {
    if (location) Object.defineProperty(globalThis, "location", location);
    else Reflect.deleteProperty(globalThis, "location");
  }
});

test("Mac-only Haeryong AI toggle uses the optional host field", () => {
  const location = Object.getOwnPropertyDescriptor(globalThis, "location");
  Object.defineProperty(globalThis, "location", {configurable: true, value: {search: ""}});
  try {
    for (const desktop of [false, true]) {
      const query = new QueryClient();
      query.setQueryData(settingsKey, create(SettingsSnapshotSchema, {
        desktop, revision: 1n, savedHost: desktop ? {haeryongRemoteAiEnabled: false} : undefined,
      }));
      const html = renderToStaticMarkup(<QueryClientProvider client={query}>
        <SettingsPanel clients={{} as ReadClients} />
      </QueryClientProvider>);
      expect(html.includes("원격 Haeryong AI 사용 허용")).toBe(desktop);
      if (desktop) {
        expect(html.match(/<label class="read-checkbox"><input type="checkbox" role="switch"/g)).toHaveLength(4);
      }
    }
  } finally {
    if (location) Object.defineProperty(globalThis, "location", location);
    else Reflect.deleteProperty(globalThis, "location");
  }
});

test("E34-T1: Settings panel renders Port editing, Tailscale ON/OFF, flag overrides, saved vs effective vs live serveHealth, and structured validation errors", () => {
  const location = Object.getOwnPropertyDescriptor(globalThis, "location");
  Object.defineProperty(globalThis, "location", {configurable: true, value: {search: ""}});
  try {
    const query = new QueryClient();
    query.setQueryData(settingsKey, create(SettingsSnapshotSchema, {
      desktop: true,
      revision: 3n,
      savedHost: {port: 18443, tailnetHost: "", haeryongRemoteAiEnabled: false},
      effectiveHost: {port: 17423, tailnetHost: "live.tail.ts.net:443", haeryongRemoteAiEnabled: false},
      flagOverrides: ["port", "tailnet-host"],
      health: {
        code: SettingsHealthCode.RESTART_REQUIRED,
        serveHealth: DiagnosticHealth.BLOCKED,
        serveReason: "foreground_serve_unsupported",
      },
    }));
    const html = renderToStaticMarkup(<QueryClientProvider client={query}>
      <SettingsPanel clients={{} as ReadClients} />
    </QueryClientProvider>);
    expect(html).toContain('type="number"');
    expect(html).toContain('value="18443"');
    expect(html).toContain("Tailscale 원격 접속");
    expect(html).toContain("실행 중: 17423");
    expect(html).toContain("live.tail.ts.net:443");
    expect(html).toContain("LaunchAgent/실행 플래그가 저장된 설정보다 우선 적용 중입니다");
    expect(html).toContain("재시작만으로는 꺼지지 않습니다");
    expect(html).not.toContain("Gul을 다시 열면 저장한 연결 주소의 QR을 확인할 수 있습니다");
    expect(html).toContain("tailscale serve --bg");
    expect(html).toContain("연결 주소 저장</button>");
    // Save button is enabled even when tailnetHost is empty so Tailscale OFF can be saved cleanly.
    const saveBtn = html.match(/<button[^>]*>연결 주소 저장<\/button>/)?.[0];
    expect(saveBtn).toBeDefined();
    expect(saveBtn?.includes("disabled")).toBe(false);

    // Changing only port while remote access is disabled must not promise a QR after restart.
    const portOnlyQuery = new QueryClient();
    portOnlyQuery.setQueryData(settingsKey, create(SettingsSnapshotSchema, {
      desktop: true,
      revision: 4n,
      savedHost: {port: 18443, tailnetHost: "", haeryongRemoteAiEnabled: false},
      effectiveHost: {port: 17424, tailnetHost: "", haeryongRemoteAiEnabled: false},
      flagOverrides: [],
      health: {
        code: SettingsHealthCode.RESTART_REQUIRED,
        serveHealth: DiagnosticHealth.NOT_PRESENT,
        serveReason: "disabled_clean",
      },
    }));
    const portOnlyHtml = renderToStaticMarkup(<QueryClientProvider client={portOnlyQuery}>
      <SettingsPanel clients={{} as ReadClients} />
    </QueryClientProvider>);
    expect(portOnlyHtml).not.toContain("Gul을 다시 열면 저장한 연결 주소의 QR을 확인할 수 있습니다");

    // R08: custom external port derives --https=8443 off + advises checking tailscale serve status, never hardcoding 443.
    const customPortQuery = new QueryClient();
    customPortQuery.setQueryData(settingsKey, create(SettingsSnapshotSchema, {
      desktop: true,
      revision: 5n,
      savedHost: {port: 17424, tailnetHost: "", haeryongRemoteAiEnabled: false},
      effectiveHost: {port: 17424, tailnetHost: "live.tail.ts.net:8443", haeryongRemoteAiEnabled: false},
      flagOverrides: [],
      health: {
        code: SettingsHealthCode.RESTART_REQUIRED,
        serveHealth: DiagnosticHealth.NOT_PRESENT,
        serveReason: "not_tested",
      },
    }));
    const customPortHtml = renderToStaticMarkup(<QueryClientProvider client={customPortQuery}>
      <SettingsPanel clients={{} as ReadClients} />
    </QueryClientProvider>);
    expect(customPortHtml).toContain("tailscale serve status");
    expect(customPortHtml).toContain("tailscale serve --https=8443 off");
    expect(customPortHtml).not.toContain("--https=443 off");
    // R05: not_tested reason renders clean Korean copy instead of dropping.
    expect(customPortHtml).toContain("원격 접속 상태가 아직 검사되지 않았습니다.");

    // R09: saving one host field (or conflict refetch) preserves unsubmitted edits in the other field.
    const afterPortSave = reconcileHostInputs(
      {port: 18443, tailnetHost: "old.tail.ts.net:443"},
      {portInput: "17424", tailnet: "edited-unsaved.tail.ts.net"},
      {port: false, tailnet: true},
    );
    expect(afterPortSave).toEqual({portInput: "18443", tailnet: "edited-unsaved.tail.ts.net"});
    const afterConflict = reconcileHostInputs(
      {port: 18443, tailnetHost: "server.tail.ts.net:443"},
      {portInput: "19000", tailnet: "edited-unsaved.tail.ts.net"},
      {port: true, tailnet: true},
    );
    expect(afterConflict).toEqual({portInput: "19000", tailnet: "edited-unsaved.tail.ts.net"});
  } finally {
    if (location) Object.defineProperty(globalThis, "location", location);
    else Reflect.deleteProperty(globalThis, "location");
  }

  // Structured SettingsValidationError mapping in settingsError and toolSaveErrorMessage
  const portErr = new ConnectError("invalid settings", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "port", code: "invalid_port"})},
  ]);
  expect(settingsError(portErr)).toContain("1에서 65535");
  const reservedPortErr = new ConnectError("invalid settings", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "port", code: "reserved_port"})},
  ]);
  expect(settingsError(reservedPortErr)).toContain("17423, 17425");
  const libConflictErr = new ConnectError("invalid settings", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "port", code: "library_port_conflict"})},
  ]);
  expect(settingsError(libConflictErr)).toContain("Library 뷰어 리스너 포트와 충돌");
  const tailnetErr = new ConnectError("invalid settings", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "tailnet_host", code: "invalid_tailnet_host"})},
  ]);
  expect(settingsError(tailnetErr)).toContain("Tailnet 주소");

  const haeryongSockErr = new ConnectError("invalid tool", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "locator.path", code: "haeryong_socket_path_too_long"})},
  ]);
  expect(toolSaveErrorMessage(haeryongSockErr)).toContain("cockpit/api.sock 경로가 103바이트");
  const haepariSockErr = new ConnectError("invalid tool", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "locator.path", code: "haepari_socket_path_too_long"})},
  ]);
  expect(toolSaveErrorMessage(haepariSockErr)).toContain("Haepari 루트의 실제 control.sock");
  const sorageSockErr = new ConnectError("invalid tool", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "locator.path", code: "sorage_socket_path_too_long"})},
  ]);
  expect(toolSaveErrorMessage(sorageSockErr)).toContain("Sorage 루트의 실제 run/daemon.sock");
  const genericSockErr = new ConnectError("invalid tool", Code.InvalidArgument, undefined, [
    {desc: SettingsValidationErrorSchema, value: create(SettingsValidationErrorSchema, {field: "locator.path", code: "unix_socket_path_too_long"})},
  ]);
  expect(toolSaveErrorMessage(genericSockErr)).toContain("도구 Unix 소켓 경로가 103바이트");
});

test("E34-T3: SettingsPanel organizes into 6 SubTabs and resolves section routes", () => {
  expect(settingsTabs.map(t => t.label)).toEqual([
    "일반",
    "외부 접속·포트·Tailscale",
    "워크스페이스",
    "도구 레지스트리",
    "알림",
    "진단",
  ]);
  expect(resolveSettingsTab(undefined)).toBe("general");
  expect(resolveSettingsTab("host")).toBe("general");
  expect(resolveSettingsTab("tools")).toBe("tools");
  expect(resolveSettingsTab("access")).toBe("access");
  expect(resolveSettingsTab("connection")).toBe("access");
  expect(resolveSettingsTab("workspaces")).toBe("workspaces");
  expect(resolveSettingsTab("notifications")).toBe("notifications");
  expect(resolveSettingsTab("diagnostics")).toBe("diagnostics");
  expect(resolveSettingsTab("general", true)).toBe("workspaces");

  const location = Object.getOwnPropertyDescriptor(globalThis, "location");
  Object.defineProperty(globalThis, "location", {configurable: true, value: {search: ""}});
  try {
    const query = new QueryClient();
    query.setQueryData(settingsKey, create(SettingsSnapshotSchema, {desktop: true, revision: 1n}));
    const html = renderToStaticMarkup(<QueryClientProvider client={query}>
      <SettingsPanel clients={{} as ReadClients} section="tools" />
    </QueryClientProvider>);
    expect(html).toContain('role="tablist"');
    expect(html).toContain('id="settings-tab-tools" type="button" role="tab" tabindex="0" aria-selected="true"');
    expect(html).toContain('class="gul-card"');
    expect(html).not.toContain("read-form-card");

    const hostHtml = renderToStaticMarkup(<QueryClientProvider client={query}>
      <SettingsPanel clients={{} as ReadClients} section="host" />
    </QueryClientProvider>);
    expect(hostHtml).toContain('id="settings-tab-general" type="button" role="tab" tabindex="0" aria-selected="true"');
    expect(hostHtml).toContain('id="settings-panel-general" role="tabpanel" aria-labelledby="settings-tab-general" class="gul-tabpanel"');
    expect(hostHtml).toContain('id="settings-panel-access" role="tabpanel" aria-labelledby="settings-tab-access" hidden=""');
  } finally {
    if (location) Object.defineProperty(globalThis, "location", location);
    else Reflect.deleteProperty(globalThis, "location");
  }
});

test("E34-T3: SettingsPanel resets activeTab back to general when transitioning /settings/tools -> /settings", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {create} from "@bufbuild/protobuf";
    import {SettingsSnapshotSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    const hooks = {...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useSyncExternalStore(_sub, getSnapshot) { return getSnapshot(); },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useLayoutEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useSyncExternalStore(_sub, getSnap) { return getSnap(); },
    };
    mock.module("react", () => hooks);
    globalThis.window = Object.assign(new EventTarget(), {matchMedia: () => ({matches: false})});
    globalThis.navigator = {userAgent: "fixture-desktop", platform: "MacIntel", maxTouchPoints: 0};
    globalThis.document = Object.assign(new EventTarget(), {visibilityState: "visible", getElementById: () => null, hasFocus: () => true});
    globalThis.location = {search: "", pathname: "/settings/tools"};
    const snapshot = create(SettingsSnapshotSchema, {desktop: true, revision: 1n});
    const queryMod = await import("@tanstack/react-query");
    mock.module("@tanstack/react-query", () => ({...queryMod,
      useQueryClient: () => ({invalidateQueries: async () => {}}),
      useQuery: (opts) => {
        if (opts.queryKey[0] === "settings") return {isSuccess: true, isPending: false, data: snapshot, dataUpdatedAt: 1, refetch: async () => ({})};
        if (opts.queryKey[0] === "settings-tools") return {isSuccess: true, isPending: false, data: {desktop: true, revision: 1n, tools: []}};
        if (opts.queryKey[0] === "workspaces") return {isSuccess: true, isPending: false, data: {workspaces: []}};
        return {isSuccess: false, isPending: true, isFetched: false, data: undefined, refetch: async () => ({})};
      },
    }));
    const {SettingsPanel} = await import("./frontend/src/settings");
    const tabs = new Map();
    function walk(node, path) {
      if (Array.isArray(node)) return node.forEach((c, i) => walk(c, path + "/" + i));
      if (!react.isValidElement(node)) return;
      if (typeof node.type === "function") {
        const key = path + "/" + node.type.name + ":" + node.key;
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        walk(node.type(node.props), key);
        return;
      }
      if (node.type === "button" && node.props.role === "tab" && node.props.id) {
        tabs.set(node.props.id, node.props["aria-selected"]);
      }
      walk(node.props.children, path + "/" + String(node.type));
    }
    const draw = section => {
      for (let pass = 0; pass < 3; pass++) {
        tabs.clear(); seen = new Set(); effects = [];
        walk(react.createElement(SettingsPanel, {clients: {}, section}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
    };
    draw("tools");
    assert.equal(tabs.get("settings-tab-tools"), true);
    assert.equal(tabs.get("settings-tab-general"), false);
    globalThis.location.pathname = "/settings";
    draw(undefined);
    assert.equal(tabs.get("settings-tab-general"), true);
    assert.equal(tabs.get("settings-tab-tools"), false);
  `;
  return runInProcessScenario(script);
});

test("sessionQueriesEnabled gates Dolgorae reads and buildDefaultSettingsPatch strips desktop-only fields on remote", () => {
  expect(sessionQueriesEnabled(undefined)).toBe(false);
  expect(sessionQueriesEnabled(create(SettingsSnapshotSchema, {health: {code: SettingsHealthCode.UNSPECIFIED}}))).toBe(false);
  expect(sessionQueriesEnabled(create(SettingsSnapshotSchema, {health: {code: SettingsHealthCode.DISABLED}}))).toBe(false);
  expect(sessionQueriesEnabled(create(SettingsSnapshotSchema, {health: {code: SettingsHealthCode.READY}}))).toBe(true);
  expect(sessionQueriesEnabled(create(SettingsSnapshotSchema, {health: {code: SettingsHealthCode.OFFLINE}}))).toBe(true);

  const initial: DefaultDraft = {profile: "codex", model: "gpt-5", effort: "medium", role: "old", policy: "p1", enterToSend: true, theme: "system"};
  const updated: DefaultDraft = {...initial, role: "new", policy: "p2", theme: "dark"};
  expect(buildDefaultSettingsPatch(updated, initial, true)).toEqual({role: "new", policy: "p2", theme: "dark"});
  expect(buildDefaultSettingsPatch(updated, initial, false)).toEqual({theme: "dark"});
});

test("SettingsPanel handles D50 live mode switches, CAS draft preservation, logout retry, and remote Dolgorae suppression", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {create} from "@bufbuild/protobuf";
    import {Code, ConnectError} from "@connectrpc/connect";
    import {ListToolsResponseSchema, SettingsHealthCode, SettingsSnapshotSchema, ToolRowSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useSyncExternalStore(_sub, getSnapshot) { return getSnapshot(); },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useLayoutEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useSyncExternalStore(_sub, getSnap) { return getSnap(); },
    }));
    globalThis.window = Object.assign(new EventTarget(), {matchMedia: () => ({matches: false})});
    globalThis.navigator = {userAgent: "fixture-desktop", platform: "MacIntel", maxTouchPoints: 0};
    globalThis.document = Object.assign(new EventTarget(), {visibilityState: "visible", getElementById: () => null, hasFocus: () => true});
    globalThis.location = {search: "", pathname: "/settings"};
    let snapshot = create(SettingsSnapshotSchema, {
      desktop: true,
      revision: 1n,
      restartRequired: false,
      health: {code: SettingsHealthCode.DISABLED},
      effectiveHost: {dolgoraeEnabled: false, dolgoraeAutoStart: true},
      defaults: {theme: "light", enterToSend: true},
    });
    const toolsData = create(ListToolsResponseSchema, {
      desktop: true,
      revision: 1n,
      tools: [
        create(ToolRowSchema, {toolId: "dolgorae", builtIn: true, health: "stopped"}),
        create(ToolRowSchema, {toolId: "haeryong", health: "compatible", registration: {enabled: true}}),
      ],
    });
    const updates = [];
    let logoutCalls = 0;
    let failNextLogout = true;
    const queryMod = await import("@tanstack/react-query");
    mock.module("@tanstack/react-query", () => ({...queryMod,
      useQueryClient: () => ({
        invalidateQueries: async () => {},
        setQueryData: (_k, v) => { snapshot = v; },
      }),
      useQuery: (opts) => {
        if (opts.queryKey[0] === "settings") return {isSuccess: true, isPending: false, isError: false, data: snapshot, dataUpdatedAt: Number(snapshot.revision), refetch: async () => ({isSuccess: true, data: snapshot})};
        if (opts.queryKey[0] === "settings-tools") return {isSuccess: true, isPending: false, isError: false, data: toolsData, refetch: async () => ({isSuccess: true, data: toolsData})};
        if (opts.queryKey[0] === "workspaces") return {isSuccess: true, isPending: false, isError: false, data: {workspaces: []}, refetch: async () => ({})};
        if (opts.queryKey[0] === "settings-profiles") return {isSuccess: false, isPending: false, isError: false, data: undefined, refetch: async () => ({})};
        return {isSuccess: false, isPending: false, isError: false, data: undefined, refetch: async () => ({})};
      },
    }));
    const {SettingsPanel} = await import("./frontend/src/settings");
    const clients = {
      settings: {
        async update(patch) {
          updates.push(patch);
          snapshot = create(SettingsSnapshotSchema, {
            ...snapshot,
            revision: snapshot.revision + 1n,
            effectiveHost: {
              ...snapshot.effectiveHost,
              dolgoraeEnabled: patch.dolgoraeEnabled ?? snapshot.effectiveHost.dolgoraeEnabled,
              dolgoraeAutoStart: patch.dolgoraeAutoStart ?? snapshot.effectiveHost.dolgoraeAutoStart,
            },
            defaults: {
              ...snapshot.defaults,
              theme: patch.theme ?? snapshot.defaults.theme,
            },
            health: {
              code: (patch.dolgoraeEnabled ?? snapshot.effectiveHost.dolgoraeEnabled) ? SettingsHealthCode.READY : SettingsHealthCode.DISABLED,
            },
          });
          return snapshot;
        },
        async retryProvider() { return {}; },
      },
    };
    const onSignOut = async () => {
      logoutCalls++;
      if (failNextLogout) {
        failNextLogout = false;
        throw new ConnectError("transient", Code.Unavailable);
      }
    };
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(SettingsPanel, {clients, onSignOut}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const switchByLabel = (tree, labelText) => {
      const lbl = tree.find(n => n.type === "label" && textOf(n).includes(labelText));
      assert.ok(lbl, "missing switch label: " + labelText);
      return nodes(lbl).find(n => n.type === "input" && n.props.role === "switch");
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);
    const flush = async () => { for (let i = 0; i < 8; i++) await Promise.resolve(); };

    // D50 live mode switches take effect without restart warning.
    let tree = draw();
    assert.equal(switchByLabel(tree, "Dolgorae 사용").props.checked, false);
    assert.equal(switchByLabel(tree, "Dolgorae 자동 시작").props.checked, true);
    switchByLabel(tree, "Dolgorae 자동 시작").props.onChange({target: {checked: false}});
    await flush();
    tree = draw();
    switchByLabel(tree, "Dolgorae 사용").props.onChange({target: {checked: true}});
    await flush();
    tree = draw();
    assert.equal(snapshot.effectiveHost.dolgoraeEnabled, true);
    assert.equal(snapshot.effectiveHost.dolgoraeAutoStart, false);
    assert.equal(tree.some(n => textOf(n).includes("재시작 후 적용")), false);

    // Dirty draft survives concurrent revision bump until explicit discard.
    const themeSelect = tree.find(n => n.type === "select" && n.props["aria-label"] === "테마");
    themeSelect.props.onChange({target: {value: "dark"}});
    snapshot = create(SettingsSnapshotSchema, {...snapshot, revision: snapshot.revision + 1n, defaults: {...snapshot.defaults, theme: "system"}});
    tree = draw();
    assert.equal(tree.find(n => n.type === "select" && n.props["aria-label"] === "테마").props.value, "dark");
    const discard = button(tree, "입력 버리고 최신 설정 불러오기");
    assert.ok(discard, "expected conflict discard button");
    discard.props.onClick();
    tree = draw();
    assert.equal(tree.find(n => n.type === "select" && n.props["aria-label"] === "테마").props.value, "system");

    // Logout failure keeps panel and allows retry.
    button(tree, "로그아웃").props.onClick();
    await flush();
    tree = draw();
    assert.equal(logoutCalls, 1);
    assert.ok(tree.some(n => n.props?.role === "alert"));
    button(tree, "로그아웃").props.onClick();
    await flush();
    assert.equal(logoutCalls, 2);

    // Remote disabled Settings hides Dolgorae desktop switches.
    snapshot = create(SettingsSnapshotSchema, {
      desktop: false,
      revision: snapshot.revision + 1n,
      health: {code: SettingsHealthCode.DISABLED},
      effectiveHost: {dolgoraeEnabled: false, dolgoraeAutoStart: false},
    });
    tree = draw();
    assert.equal(tree.some(n => n.type === "input" && n.props.role === "switch"), false);
  `;
  return runInProcessScenario(script);
});

test("NewSessionView keeps new creation disabled while runtime profiles are pending or errored, recovers retained attempt with original key, then creates once ready", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {create} from "@bufbuild/protobuf";
    import {AttemptStatus, AttemptSubstate, CreationRecoveryAction, SessionMode, SettingsSnapshotSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useSyncExternalStore(_sub, getSnapshot) { return getSnapshot(); },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useLayoutEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    const retainedAttempt = {
      clientAttemptId: "retained-original-key",
      name: "복구할 기존 요청",
      workspaceId: "ws-1",
      mode: SessionMode.CAN_EDIT,
      status: AttemptStatus.UNKNOWN,
      substate: AttemptSubstate.NONE,
      refusalCode: "",
      refusalAction: "",
      initialPrompt: "keep prompt",
      retryAllowed: false,
      reconcileAllowed: false,
      discardAllowed: false,
      closedWithoutAcceptance: false,
    };
    let mode = "pending";
    const recoverCalls = [];
    const createCalls = [];
    const settingsSnap = create(SettingsSnapshotSchema, {desktop: true, revision: 1n, resolvedDefaults: {profile: "codex-app"}});
    mock.module("@tanstack/react-query", () => ({...queries,
      useQueryClient: () => ({invalidateQueries: async () => {}}),
      useQuery: (opts) => {
        const key = opts.queryKey[0];
        if (key === "settings") return {isSuccess: true, isPending: false, isError: false, isFetching: false, data: settingsSnap, refetch: async () => ({data: settingsSnap})};
        if (key === "creation-workspaces") {
          const wsData = {workspaces: [{workspaceId: "ws-1", displayName: "Alpha"}], lastUsedWorkspaceId: "ws-1", openCreations: [retainedAttempt]};
          return {
            isSuccess: true, isPending: false, isError: false, isFetching: false,
            data: wsData,
            refetch: async () => ({isSuccess: true, isError: false, data: wsData}),
          };
        }
        if (key === "creation-options") {
          if (mode === "pending") return {isSuccess: false, isPending: true, isError: false, isFetching: true, data: undefined, refetch: async () => ({})};
          if (mode === "error") return {isSuccess: false, isPending: false, isError: true, isFetching: false, data: undefined, refetch: async () => ({})};
          return {
            isSuccess: true, isPending: false, isError: false, isFetching: false,
            data: {drivers: [{driverId: "codex-app", available: true, cliVersion: "0.172.0", models: []}], roles: []},
            refetch: async () => ({}),
          };
        }
        if (key === "settings-profiles") {
          if (mode === "pending") return {isSuccess: false, isPending: true, isError: false, isFetching: true, data: undefined, refetch: async () => ({})};
          if (mode === "error") return {isSuccess: false, isPending: false, isError: true, isFetching: false, data: undefined, refetch: async () => ({})};
          return {isSuccess: true, isPending: false, isError: false, isFetching: false, data: {profiles: [{name: "codex-app", runtimeVersion: "0.172.0", models: []}]}, refetch: async () => ({})};
        }
        return {isSuccess: false, isPending: false, isError: false, isFetching: false, data: undefined, refetch: async () => ({})};
      },
    }));
    const {NewSessionView} = await import("./frontend/src/read-write");
    const clients = {
      sessions: {
        async listSessions() { return {workspaces: [{workspaceId: "ws-1", displayName: "Alpha"}], openCreations: [retainedAttempt]}; },
        async getCreationOptions() { return {drivers: [], roles: []}; },
        async recoverCreation(req) { recoverCalls.push(req); return {creation: retainedAttempt}; },
        async createSession(req) { createCalls.push(req); return {session: {sessionId: "new-s1"}}; },
      },
      settings: {
        async listProfiles() { return {profiles: []}; },
      },
    };
    const nodes = value => Array.isArray(value)
      ? value.flatMap(nodes)
      : react.isValidElement(value)
        ? [value, ...nodes(value.props?.children)]
        : [];
    const textOf = value => {
      if (value == null || typeof value === "boolean") return "";
      if (typeof value === "string" || typeof value === "number") return String(value);
      if (Array.isArray(value)) return value.map(textOf).join("");
      if (react.isValidElement(value)) return textOf(value.props?.children);
      return "";
    };
    function renderTree(node, keyPath) {
      if (Array.isArray(node)) return node.map((c, i) => renderTree(c, keyPath + "/" + i));
      if (!react.isValidElement(node)) return node;
      if (typeof node.type === "function") {
        const key = keyPath + "/" + node.type.name + ":" + String(node.key ?? "");
        if (!frames.has(key)) frames.set(key, []);
        seen.add(key); frame = frames.get(key); cursor = 0;
        return renderTree(node.type(node.props), key);
      }
      return react.cloneElement(node, {}, renderTree(node.props.children, keyPath + "/" + String(node.type)));
    }
    const draw = () => {
      let tree;
      for (let pass = 0; pass < 3; pass++) {
        seen = new Set(); effects = [];
        tree = renderTree(react.createElement(NewSessionView, {clients, onCreated() {}}), "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
      return nodes(tree);
    };
    const button = (tree, label) => tree.find(n => n.type === "button" && textOf(n).trim() === label);
    const flush = async () => { for (let i = 0; i < 6; i++) await Promise.resolve(); };

    // Pending runtime profiles disable new creation but allow original-key recovery.
    let tree = draw();
    assert.ok(tree.some(n => textOf(n).includes("복구할 기존 요청")));
    assert.equal(button(tree, "세션 시작").props.disabled, true);
    button(tree, "결과 확인").props.onClick();
    await flush();
    assert.equal(recoverCalls.length, 1);
    assert.equal(recoverCalls[0].clientAttemptId, "retained-original-key");
    assert.equal(recoverCalls[0].action, CreationRecoveryAction.CHECK_STATUS);
    assert.equal(createCalls.length, 0);

    // Errored runtime profiles still disable new creation and keep recovery working.
    mode = "error";
    tree = draw();
    assert.equal(button(tree, "세션 시작").props.disabled, true);
    assert.ok(tree.some(n => textOf(n).includes("Dolgorae v2 드라이버·Role 정보를 불러오지 못했습니다.")));
    button(tree, "결과 확인").props.onClick();
    await flush();
    assert.equal(recoverCalls.length, 2);
    assert.equal(recoverCalls[1].clientAttemptId, "retained-original-key");
    assert.equal(createCalls.length, 0);

    // Once runtime profiles load, new creation enables and sends once.
    mode = "ready";
    tree = draw();
    assert.equal(button(tree, "세션 시작").props.disabled, false);
    const form = tree.find(n => n.type === "form");
    form.props.onSubmit({preventDefault() {}});
    await flush();
    assert.equal(createCalls.length, 1);
  `;
  return runInProcessScenario(script);
});

test("D50 live opt-out suppresses session reads in WorkspacesView and across health/resync/reconnect/settings-error in ReadApp", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import * as queries from "@tanstack/react-query";
    import {create} from "@bufbuild/protobuf";
    import {DeltaKind, SettingsHealthCode, SettingsSnapshotSchema} from "./api/generated/ts/gul/v2/gul_pb";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    mock.module("react", () => ({...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useId() { const i = cursor++; return frame[i] ??= "hook-" + frames.size + "-" + i; },
      useMemo(fn, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: fn(), deps: d}; return frame[i].value; },
      useState(init) {
        const s = frame, i = cursor++;
        if (!(i in s)) s[i] = typeof init === "function" ? init() : init;
        return [s[i], next => { s[i] = typeof next === "function" ? next(s[i]) : next; }];
      },
      useSyncExternalStore(_sub, getSnapshot) { return getSnapshot(); },
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useLayoutEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
    }));
    const noop = () => {};
    const windowListeners = new Map();
    globalThis.window = {
      location: {pathname: "/workspaces", search: "", hash: "", origin: "https://127.0.0.1"},
      history: {pushState: noop, replaceState: noop},
      visualViewport: null,
      addEventListener(name, fn) { windowListeners.set(name, fn); },
      removeEventListener(name) { windowListeners.delete(name); },
    };
    globalThis.document = {
      visibilityState: "visible",
      activeElement: null,
      documentElement: {dataset: {}, style: {setProperty: noop, removeProperty: noop}},
      addEventListener: noop,
      removeEventListener: noop,
    };
    globalThis.navigator = {onLine: true};
    const origRAF = globalThis.requestAnimationFrame;
    const origCAF = globalThis.cancelAnimationFrame;
    globalThis.requestAnimationFrame = (fn) => { fn(0); return 1; };
    globalThis.cancelAnimationFrame = noop;

    let pushWatch = null;
    let endWatch = null;
    let watchStarts = 0;
    let settingsState = {
      status: "success",
      data: create(SettingsSnapshotSchema, {
        desktop: false,
        revision: 1n,
        health: {code: SettingsHealthCode.DISABLED},
        effectiveHost: {dolgoraeEnabled: false, dolgoraeAutoStart: false},
      }),
    };
    const invalidated = [];
    const sessionCalls = [];
    const capturedWriterQueries = [];
    const queryClientStub = {
      cancelQueries: async () => {},
      fetchQuery: async (opts) => opts.queryFn({signal: new AbortController().signal}),
      getQueryState: (key) => (key?.[0] === "settings" ? settingsState : undefined),
      getQueryData: () => undefined,
      invalidateQueries: async (opts) => { invalidated.push(opts?.queryKey ?? []); },
    };
    mock.module("@tanstack/react-query", () => ({...queries,
      useQueryClient: () => queryClientStub,
      useQuery: (opts) => {
        if (opts.queryKey?.[0] === "sessions" && opts.queryKey?.[1] === "workspace-writers") {
          capturedWriterQueries.push(opts);
          return {data: undefined, isPending: false, isError: false, isSuccess: false, refetch: async () => ({})};
        }
        if (opts.queryKey?.[0] === "settings") {
          return {
            data: settingsState.data,
            dataUpdatedAt: 1,
            isPending: false,
            isError: settingsState.status === "error",
            isSuccess: settingsState.status === "success",
            refetch: async () => ({data: settingsState.data}),
          };
        }
        if (opts.queryKey?.[0] === "workspaces") {
          return {data: {workspaces: [{workspaceId: "ws-1", displayName: "Alpha", hidden: false}]}, isPending: false, isError: false, isSuccess: true, refetch: async () => ({})};
        }
        return {data: undefined, isPending: false, isError: false, isSuccess: false, refetch: async () => ({})};
      },
    }));

    const clients = {
      events: {
        async *watch(_req, {signal}) {
          watchStarts++;
          const queue = [];
          let wake = null;
          let ended = false;
          pushWatch = (delta) => { queue.push(delta); wake?.(); wake = null; };
          endWatch = () => { ended = true; wake?.(); wake = null; };
          signal.addEventListener("abort", () => { ended = true; wake?.(); wake = null; });
          while (!ended) {
            if (!queue.length) await new Promise(resolve => { wake = resolve; });
            while (queue.length && !ended) yield queue.shift();
          }
        },
      },
      settings: {
        async get() {
          if (settingsState.status === "error") throw new Error("settings unavailable");
          return settingsState.data;
        },
        async listTools() { return {desktop: false, tools: []}; },
      },
      workspaces: {async list() { return {workspaces: []}; }},
      files: {async listChangedFiles() { return {paths: []}; }},
      sessions: {
        async listSessions() { sessionCalls.push("listSessions"); return {sessions: []}; },
        async getSession() { sessionCalls.push("getSession"); return {}; },
      },
    };

    const {WorkspacesCockpitView} = await import("./frontend/src/workspaces-view");
    const {ReadApp, sessionReadsAllowed} = await import("./frontend/src/read-app");

    const draw = (el) => {
      for (let pass = 0; pass < 2; pass++) {
        seen = new Set(); effects = [];
        const render = (node, keyPath) => {
          if (Array.isArray(node)) return node.map((c, i) => render(c, keyPath + "/" + i));
          if (!react.isValidElement(node)) return node;
          if (node.type && typeof node.type === "object" && node.props?.children) {
            return render(node.props.children, keyPath + "/ctx");
          }
          if (typeof node.type === "function") {
            const name = node.type.name || "anon";
            const allowed = ["WorkspacesCockpitView", "ReadApp", "QueryClientProvider", "ReadShell"];
            if (!allowed.includes(name)) return node;
            const key = keyPath + "/" + name + ":" + String(node.key ?? "");
            if (!frames.has(key)) frames.set(key, []);
            seen.add(key); frame = frames.get(key); cursor = 0;
            return render(node.type(node.props), key);
          }
          return node;
        };
        render(el, "root");
        for (const [k, store] of frames) if (!seen.has(k)) { for (const r of store) r?.cleanup?.(); frames.delete(k); }
        for (const e of effects) e();
      }
    };
    const flush = async () => { for (let i = 0; i < 16; i++) await Promise.resolve(); };
    const isSessionInvalidation = (k) => ["sessions", "session", "operator-list", "operator-state"].includes(k[0]);

    try {
      // 1. WorkspacesCockpitView gates workspace-writers session query strictly on dolgoraeEnabled.
      draw(react.createElement(WorkspacesCockpitView, {clients, dolgoraeEnabled: false, navigate: noop, onNavigateWorkspace: noop}));
      assert.equal(capturedWriterQueries.at(-1)?.enabled, false);
      assert.equal(sessionCalls.length, 0);
      draw(react.createElement(WorkspacesCockpitView, {clients, dolgoraeEnabled: true, navigate: noop, onNavigateWorkspace: noop}));
      assert.equal(capturedWriterQueries.at(-1)?.enabled, true);

      // 2. ReadApp with Dolgorae DISABLED ignores real StreamController health, resync, and reconnect events without reading sessions.
      frames.clear();
      draw(react.createElement(ReadApp, {clients, onSignOut: async () => {}}));
      await flush();
      assert.equal(watchStarts, 1);
      assert.ok(pushWatch, "expected real StreamController watch loop to start");
      pushWatch({kind: DeltaKind.HEALTH, sequence: 1n, entityVersion: 1n, sessionId: ""});
      await flush();
      pushWatch({kind: DeltaKind.RESYNC, sequence: 2n, entityVersion: 1n, sessionId: "s1"});
      await flush();
      // Trigger real disconnect -> immediate wake via window "online" listener -> reconnect on stream 2.
      endWatch();
      await flush();
      windowListeners.get("online")?.();
      await flush();
      assert.equal(watchStarts, 2);
      pushWatch({kind: DeltaKind.CONVERSATION, sequence: 3n, entityVersion: 1n, sessionId: "s1"});
      await flush();
      assert.equal(sessionCalls.length, 0);
      assert.equal(invalidated.filter(isSessionInvalidation).length, 0);

      // 3. Settings query error keeps sessionReadsAllowed fail-closed and blocks stream session refreshes.
      settingsState = {status: "error", data: undefined};
      assert.equal(sessionReadsAllowed(settingsState), false);
      pushWatch({kind: DeltaKind.CONVERSATION, sequence: 4n, entityVersion: 1n, sessionId: "s1"});
      await flush();
      assert.equal(sessionCalls.length, 0);
      assert.equal(invalidated.filter(isSessionInvalidation).length, 0);
    } finally {
      for (const store of frames.values()) for (const r of store) r?.cleanup?.();
      frames.clear();
      globalThis.requestAnimationFrame = origRAF;
      globalThis.cancelAnimationFrame = origCAF;
    }
  `;
  return runInProcessScenario(script);
});
