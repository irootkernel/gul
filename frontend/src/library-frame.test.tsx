import {expect, test} from "bun:test";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {renderToStaticMarkup} from "react-dom/server";
import {LibraryFrame, LibraryNote, libraryHandoff} from "./library-frame";
import type {ReadClients} from "./read-clients";
import type {VersionView} from "./library/types";

function render(health?: string, documents?: object) {
  const client = new QueryClient();
  client.setQueryData(["settings-tools", "haeryong", undefined], {tools: health ? [{toolId:"haeryong", health}] : []});
  client.setQueryData(["library", undefined, "bootstrap"], {
    data:{features:{search:true}},
    library:{viewer:false, events:false, operations:{"library-documents":{cost:false}, "library-search":{cost:true}}},
  });
  if (documents !== undefined) client.setQueryData(["library", undefined, "documents", undefined], {pages:[documents], pageParams:[undefined]});
  const noRequest = async (): Promise<never> => {throw new Error("unexpected request");};
  return renderToStaticMarkup(<QueryClientProvider client={client}><LibraryFrame
    clients={{settings:{listTools:noRequest}} as unknown as ReadClients} request={noRequest} navigate={() => {}} libraryUnavailable={false} /></QueryClientProvider>);
}

test("distinguishes visibility, busy, incompatible and successful empty", () => {
  expect(render("unregistered")).toContain('data-library-state="unregistered"');
  expect(render()).toContain('data-library-state="unavailable"');
  expect(render("busy")).toContain('data-library-state="busy"');
  expect(render("incompatible")).toContain('data-library-state="incompatible"');
  expect(render("compatible")).toContain('data-library-state="loading"');
  expect(render("compatible", {items:[], next_cursor:null})).toContain('data-library-state="empty"');
  expect(render("compatible", {items:[], next_cursor:"opaque"})).not.toContain('data-library-state="empty"');
});

test("keeps untrusted titles as text and hides unsupported or priced controls", () => {
  const html = render("compatible", {items:[{document_id:"d", title:"<img src=x onerror=alert(1)>"}], next_cursor:null});
  expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
  expect(html).not.toContain("<img");
  expect(html).not.toContain('role="search"');
  expect(html).not.toContain("Ask");
  expect(html).not.toContain("/cockpit/library/view");
});

test("builds only a validated, session-free viewer selection", () => {
  const meta = {document_id:"doc", version_id:"v", default_page:"index.html"} as VersionView;
  expect(libraryHandoff(meta, {document:"doc", title:"Title"}, "ws")).toBe("/cockpit/library/view?document_id=doc&version_id=v&page=index.html&workspace=ws");
  expect(libraryHandoff(meta, {document:"different", title:"Title"})).toBeUndefined();
  expect(libraryHandoff(meta, {document:"doc", title:"Title", page:"../private"})).toBeUndefined();
});

test("a referenced annotation displays a notice in place of the selected excerpt", () => {
  const html = renderToStaticMarkup(<LibraryNote note={{body:null, has_body_ref:true, selected_text:"선택된 발췌"}} />);
  expect(html).toBe("<li>본문 참조가 연결되어 있어 현재 읽기 범위에서 표시할 수 없습니다.</li>");
  expect(renderToStaticMarkup(<LibraryNote note={{body:"메모 본문", selected_text:"선택된 발췌"}} />)).toBe("<li>메모 본문</li>");
});
