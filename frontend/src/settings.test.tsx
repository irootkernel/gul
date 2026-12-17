import {create} from "@bufbuild/protobuf";
import {ListToolsResponseSchema, ListWorkspacesResponseSchema, SettingsHealthCode, SettingsSnapshotSchema, ToolRowSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {newToolRegistration, parseToolEnvironment, ToolRegistry, ToolSummary} from "./tool-registry";
import {toolsKey, useToolHealth} from "./tool-health";
import type {ReadClients} from "./read-clients";
import {test, expect} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {Code, ConnectError} from "@connectrpc/connect";
import {canSaveDefaultSettings, ConnectionGuide, normalizeTheme, safeConnectionURL, SettingsPanel, settingsError, settingsKey, workspacesKey, type DefaultDraft} from "./settings";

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
  expect(sorageDefault.pin?.value).toBe("sha256:3e2aa9ae68f786d6859cb24ce8ea0a64914e5029e5bb82b0696ce6f8f7ff5c3e");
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
      expect(html.match(/role="switch"/g)).toHaveLength(2);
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
        expect(html.match(/<label class="read-checkbox"><input type="checkbox" role="switch"/g)).toHaveLength(3);
      }
    }
  } finally {
    if (location) Object.defineProperty(globalThis, "location", location);
    else Reflect.deleteProperty(globalThis, "location");
  }
});
