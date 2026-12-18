import {readFileSync} from "node:fs";
import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
import {fileURLToPath} from "node:url";
import {NoteText} from "./library/notes";
import {openLibraryViewerEntry} from "./read-app";
import {consoleFragment, consolePage, consolePageQuery, libraryConsoleRoute, libraryViewURL} from "./read-router";

const doc = "10000000-0000-0000-0000-000000000001";
const ver = "10000000-0000-0000-0000-000000000002";

test("a Note body and selection are plain text across reopened records", () => {
  const html = renderToStaticMarkup(<NoteText note={{
    body:'<a href="https://example.test">HTML</a> [web](https://example.test) [mail](mailto:a@example.test)',
    selected_text:"<strong>selection</strong>",
  }} />);
  expect(html).toContain("&lt;a href=");
  expect(html).toContain("[mail](mailto:a@example.test)");
  expect(html).toContain("&lt;strong&gt;selection");
  expect(html).not.toContain("<a ");
  expect(html).not.toContain("<strong>");
});

test("keeps the scoped Reader route and strips private search from initial history", () => {
  expect(libraryConsoleRoute({pathname:"/cockpit/library",search:"?workspace=ws&q=private"}))
    .toEqual({scope:"ws",url:"/cockpit/library/w/ws"});
  const pathname = "/cockpit/library/w/ws/documents/"+doc+"/versions/"+ver;
  const reader = libraryConsoleRoute({pathname,search:"?page=dir%2Findex.html&page_query=mode%3Dpreview&page_fragment=heading",hash:"#region=section"});
  expect(reader?.reader).toEqual({workspace:"ws",document:doc,version:ver,page:"dir/index.html",query:"mode=preview",fragment:"heading",region:"section"});
  expect(reader?.url).toEndWith("&page_query=mode%3Dpreview&page_fragment=heading#region=section");
  expect(libraryConsoleRoute({pathname,search:"?page=%252e%252e%252fprivate"})?.reader).toBeUndefined();
  expect(libraryConsoleRoute({pathname,search:"?page=index.html&page_query=token%3Dabc"})?.reader).toBeUndefined();
});

test("the desktop viewer receives the Reader's verified region and separate anchor", () => {
  const route = libraryConsoleRoute({
    pathname:"/cockpit/library/w/ws/documents/"+doc+"/versions/"+ver,
    search:"?page=index.html&page_fragment=heading",
    hash:"#region=section",
  });
  const reader = route?.reader;
  if (!reader?.page) throw Error("Expected a document page");
  const url = new URL(libraryViewURL({...reader,page:reader.page}),"https://gul.test");
  const received: string[] = [];
  const open = (path: string) => {received.push(path); return true;};
  openLibraryViewerEntry(url,open);
  url.hash = "region=forbidden&extra=field";
  openLibraryViewerEntry(url,open);
  const resumed = libraryConsoleRoute({
    pathname:"/cockpit/library/w/ws/documents/"+doc+"/versions/"+ver,
    search:"?page=index.html&page_fragment=heading",
    hash:"#gul-resume=1",
  })?.reader;
  if (!resumed?.page || !resumed.resume) throw Error("Expected the Reader's explicit resume intent");
  openLibraryViewerEntry(new URL(libraryViewURL({...resumed, page: resumed.page}), "https://gul.test"), open);
  expect(received).toEqual([
    url.pathname+url.search+"#region=section",
    url.pathname+url.search,
    url.pathname+url.search+"#gul-resume=1",
  ]);
});

test("matches the server navigation fixtures", () => {
  const fixtures = JSON.parse(readFileSync(new URL("../../test/acceptance/library/navigation.json",import.meta.url),"utf8")) as
    {page:string; query:string; fragment:string; valid:boolean}[];
  for (const {page, query, fragment, valid} of fixtures) {
    expect(consolePage(page) && consolePageQuery(query) && consoleFragment(fragment)).toBe(valid);
  }
});

test("R23: ReaderControls displays ErrorCard with observed request_id on 503 save failure and 429 recovery read failure", () => {
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {libraryConsoleCopy as copy} from "./frontend/src/i18n/ko";
    const frames = new Map();
    let frame, cursor, seen, effects;
    const changed = (p, d) => !p || p.deps.length !== d.length || d.some((v, i) => !Object.is(v, p.deps[i]));
    const hooks = {...react,
      useCallback(v, d) { const i = cursor++; if (changed(frame[i], d)) frame[i] = {value: v, deps: d}; return frame[i].value; },
      useRef(v) { return frame[cursor++] ??= {current: v}; },
      useState(v) { const s = frame, i = cursor++; if (!(i in s)) s[i] = v; return [s[i], n => { s[i] = typeof n === "function" ? n(s[i]) : n; }]; },
      useEffect(fn, d) { const s = frame, i = cursor++, p = s[i]; if (!changed(p, d)) return; effects.push(() => { p?.cleanup?.(); s[i] = {cleanup: fn(), deps: d}; }); },
    };
    mock.module("react", () => hooks);
    globalThis.location = new URL("https://gul.test/cockpit/library/w/ws/documents/${doc}/versions/${ver}?page=a.html");
    const buttons = new Map();
    function walk(node, path) {
      if (Array.isArray(node)) return node.map((c, i) => walk(c, path + "/" + i)).join(" ");
      if (typeof node === "string" || typeof node === "number") return String(node);
      if (!react.isValidElement(node)) return "";
      if (typeof node.type === "function") {
        const k = path + "/" + (node.type.name || "fn") + ":" + String(node.key ?? "");
        if (!frames.has(k)) frames.set(k, []);
        seen.add(k); frame = frames.get(k); cursor = 0;
        return walk(node.type(node.props), k);
      }
      const attrs = Object.entries(node.props)
        .filter(([k, v]) => k !== "children" && (typeof v === "string" || typeof v === "number"))
        .map(([k, v]) => k + "=" + v).join(" ");
      const inner = walk(node.props.children, path + "/" + String(node.type));
      if (node.type === "button") buttons.set(inner.trim(), node.props);
      return (attrs ? "[" + attrs + "] " : "") + inner;
    }
    async function draw(app) {
      let html = "";
      for (let i = 0; i < 4; i++) {
        buttons.clear(); seen = new Set(); effects = [];
        html = walk(app, "root");
        for (const e of effects) e();
        await new Promise(r => setTimeout(r, 10));
      }
      return html;
    }
    const {ReaderControls} = await import("./frontend/src/library-frame.tsx");
    const {createHaeryongClient} = await import("./frontend/src/library/client.ts");
    let mode = "save503";
    const saveReqId = "cccc3333-5030-5030-5030-cccccccccccc";
    const read429Id = "dddd4444-4290-4290-4290-dddddddddddd";
    const rec429Id = "eeee5555-4290-4290-4290-eeeeeeeeeeee";
    const request = async op => {
      if (op === "ReadBootstrap") return Response.json({page: "a.html", policy_key: "p", state: "ready", files: []});
      return Response.json({});
    };
    const client = createHaeryongClient(async (op, input) => {
      if (op === "Console" && input.path === "/api/v1/versions/${ver}") {
        return Response.json({data: {document_id: "${doc}", version_id: "${ver}", default_page: "a.html"}});
      }
      if (op === "Console" && input.path === "/api/v1/versions/${ver}/reading-position") {
        if (mode === "read429") {
          return Response.json({error: {code: "busy", class: "retry"}}, {status: 429, headers: {"X-Gul-Request-Id": read429Id}});
        }
        if (mode === "rec429") {
          return Response.json({error: {code: "busy", class: "retry"}}, {status: 429, headers: {"X-Gul-Request-Id": rec429Id}});
        }
        return Response.json({data: {exists: true, etag: '"e1"', value: {opened: false}}});
      }
      if (op === "SaveReadingPosition") {
        if (mode === "rec429") throw new TypeError("network drop");
        return Response.json({error: {code: "unavailable", class: "unavailable"}}, {status: 503, headers: {"X-Gul-Request-Id": saveReqId}});
      }
      return Response.json({data: {}});
    }, "ws");
    const app = react.createElement(ReaderControls, {
      request, client,
      reader: {workspace: "ws", document: "${doc}", version: "${ver}", page: "a.html", query: "", fragment: ""},
      navigate: () => {}, desktop: false, open: () => {},
    });
    await draw(app);
    buttons.get(copy.savePosition).onClick();
    let html = await draw(app);
    assert.ok(html.includes("role=alert"), html);
    assert.ok(html.includes(saveReqId) && html.includes("503") && html.includes("/gul.v2.Library/SaveReadingPosition"), html);

    mode = "rec429";
    buttons.get(copy.savePosition).onClick();
    html = await draw(app);
    assert.ok(html.includes("role=alert"), html);
    assert.ok(html.includes(rec429Id) && html.includes("429") && html.includes("/gul.v2.Library/Console:GET"), html);

    mode = "read429";
    buttons.get(copy.resume).onClick();
    html = await draw(app);
    assert.ok(html.includes("role=alert"), html);
    assert.ok(html.includes(read429Id) && html.includes("429") && html.includes("/gul.v2.Library/Console:GET"), html);

    mode = "ok";
    buttons.get(copy.resume).onClick();
    html = await draw(app);
    assert.ok(!html.includes("role=alert") && !html.includes(read429Id), html);
  `;
  const child = Bun.spawnSync({
    cmd: [process.execPath, "--eval", script],
    cwd: fileURLToPath(new URL("../../", import.meta.url)),
    timeout: 10000,
    stdout: "pipe",
    stderr: "pipe",
  });
  expect({exit: child.exitCode, error: child.stderr.toString()}).toEqual({exit: 0, error: ""});
});
