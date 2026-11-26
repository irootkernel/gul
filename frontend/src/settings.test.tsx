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
