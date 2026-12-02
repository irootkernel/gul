import {create} from "@bufbuild/protobuf";
import {ListToolsResponseSchema, ToolRowSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {newToolRegistration, parseToolEnvironment, ToolRegistry, ToolSummary} from "./tool-registry";
import {toolsKey} from "./tool-health";
import type {ReadClients} from "./read-clients";
import {test, expect} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {Code, ConnectError} from "@connectrpc/connect";
import {canSaveDefaultSettings, ConnectionGuide, normalizeTheme, safeConnectionURL, settingsError, type DefaultDraft} from "./settings";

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
  expect(newToolRegistration("mulgae").cli?.targetFlag).toBe("--project-root");
  expect(newToolRegistration("sanho").cli?.environment.GIT_OPTIONAL_LOCKS).toBe("0");
  expect(newToolRegistration("gaebokchi").cli?.targetMode).toBe("none");
  expect(newToolRegistration("haepari").pin?.kind).toBe("protocol-range");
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
      <ToolRegistry clients={{} as ReadClients} workspaces={[]} disabled={false} settingsKey={["settings"]} />
    </QueryClientProvider>);
    expect(html).toContain("Sorage</strong> · 호환");
    expect(html).toContain("Gaori</strong> · 호환");
    for (const detail of ["Sorage 편집", "Gaori 편집", "/fixture/sorage", "/fixture/gaori", sorage.pin!.value, "[1, ∞)", "version --contract --json"]) {
      if (desktop) expect(html).toContain(detail);
      else expect(html).not.toContain(detail);
    }
  }
});
