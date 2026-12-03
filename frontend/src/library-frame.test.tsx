import {readFileSync} from "node:fs";
import {expect, test} from "bun:test";
import {renderToStaticMarkup} from "react-dom/server";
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
