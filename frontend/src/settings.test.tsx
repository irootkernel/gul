import {create} from "@bufbuild/protobuf";
import {DiagnosticHealth, ListToolsResponseSchema, ListWorkspacesResponseSchema, SettingsHealthCode, SettingsSnapshotSchema, SettingsValidationErrorSchema, ToolRowSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {newToolRegistration, parseToolEnvironment, ToolRegistry, toolSaveErrorMessage, ToolSummary} from "./tool-registry";
import {toolsKey, useToolHealth} from "./tool-health";
import type {ReadClients} from "./read-clients";
import {test, expect} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {Code, ConnectError} from "@connectrpc/connect";
import {canSaveDefaultSettings, ConnectionGuide, normalizeTheme, reconcileHostInputs, resolveSettingsTab, safeConnectionURL, SettingsPanel, settingsError, settingsKey, settingsTabs, workspacesKey, type DefaultDraft} from "./settings";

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
      useEffect(fn, d) {
        const s = frame, i = cursor++, p = s[i];
        if (!changed(p, d)) return;
        effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; });
      },
      useSyncExternalStore(_sub, getSnap) { return getSnap(); },
    };
    mock.module("react", () => hooks);
    globalThis.window = new EventTarget();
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
  const child = Bun.spawnSync({cmd: [process.execPath, "--eval", script], cwd: new URL("../..", import.meta.url).pathname, timeout: 10000, stdout: "pipe", stderr: "pipe"});
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
});
