import {test, expect} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {Code, ConnectError} from "@connectrpc/connect";
import {ConnectionGuide, safeConnectionURL, settingsError} from "./settings";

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
