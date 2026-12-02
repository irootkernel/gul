import {expect, test} from "bun:test";
import {fileURLToPath} from "node:url";

test("current browser delivery reuses one root and mounts authenticated ReadApp", () => {
  // Keep the React DOM mock inside one child so other tests use real imports.
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    let created = 0;
    const rendered = [];
    mock.module("react-dom/client", () => ({createRoot: () => {
      created++;
      return {render: element => rendered.push(element)};
    }}));
    const auth = {transport: {}};
    const library = () => {};
    globalThis.window = {location: {pathname: "/", protocol: "https:"}, addEventListener() {}};
    let browserAuthCalls = 0;
    mock.module("./frontend/src/auth-client.ts", () => ({
      createBrowserAuth: () => {browserAuthCalls++; return auth;},
      createLibraryAuth: () => library, AuthFailure: class extends Error {},
    }));
    mock.module("./frontend/src/native-bootstrap.ts", () => ({
      consumeNativeBootstrap: () => undefined, consumeNativeDesktopCredential: () => undefined,
      consumeLibraryGrant: () => "native-grant",
    }));
    const {mountFoundation, startBrowser} = await import("./frontend/src/gul.tsx");
    const {ReadApp} = await import("./frontend/src/read-app.tsx");
    const root = {};
    mountFoundation(root);
    startBrowser(root);
    const authenticated = rendered.at(-1).props.children;
    assert.equal(authenticated.props.client, auth);
    assert.equal(authenticated.props.locale, "ko");
    const read = authenticated.props.children(() => {});
    assert.equal(read.type, ReadApp);
    assert.equal(typeof read.props.clients.sessions.listSessions, "function");
    assert.equal(typeof read.props.clients.diagnostics.getSummary, "function");
    mountFoundation(root);
    assert.equal(created, 1);
    assert.equal(rendered.length, 3);
    assert.throws(() => startBrowser({}), /root changed/);
    assert.throws(() => mountFoundation(null), /root is missing/);
    assert.equal(created, 1);
    const browserCount = browserAuthCalls;
    window.location = {pathname: "/cockpit/library/view", protocol: "http:"};
    startBrowser(root);
    assert.equal(rendered.at(-1).props.request, library);
    assert.equal(browserAuthCalls, browserCount);
  `;
  const child = Bun.spawnSync({cmd: [process.execPath, "--eval", script],
    cwd: fileURLToPath(new URL("../../", import.meta.url)), timeout: 10_000,
    stdout: "pipe", stderr: "pipe"});
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
});
