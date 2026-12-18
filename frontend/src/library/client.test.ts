import {expect, test} from "bun:test";
import {createHaeryongClient, createPositionSaver, resumeLibrarySelection, trackLibraryScroll} from "./client";
import type {ObservedErrorMetadata} from "../components/error-card";
import {acknowledgeLibraryEvents, createLibraryTransport, type LibraryRequest} from "../platform/library-transport";
import {librarySelection, libraryViewURL} from "../read-router";

test("explicit resume prefers matching coordinates and keeps the saved anchor as fallback", async () => {
  const selection = {document: "doc", version: "ver", workspace: "", page: "first.html", query: "", fragment: "old", region: "old-region"};
  const saved = {page_path: "second.html", page_query: "chapter=reader", page_fragment: "saved-anchor", opened: true};
  const resumed = resumeLibrarySelection(selection, saved)!;
  expect(resumed).toEqual({document: "doc", version: "ver", workspace: "", page: "second.html", query: "chapter=reader",
    fragment: "saved-anchor", resume: true});
  const url = new URL(libraryViewURL(resumed), "https://gul.test");
  expect(url.searchParams.get("page_fragment")).toBe("saved-anchor");
  expect(librarySelection(url.search, url.hash)).toEqual(resumed);
  const position = {scroll_x: 12, scroll_y: 731};
  for (const [loc, resume, stored, restore] of [
    [resumed, true, position, true],
    [resumed, true, undefined, false],
    [resumed, false, position, false],
    [{...resumed, query: "chapter=other"}, true, position, false],
    [{...resumed, page: "other.html"}, true, position, false],
  ] as const) {
    const abort = new AbortController();
    const applied: unknown[][] = [];
    await trackLibraryScroll(async op => {
      expect(op).toBe("ReadPagePosition");
      return Response.json({exists: true, value: {...saved, position: stored}});
    }, {
      async apply(...args) {applied.push(args);},
      async snapshot() {abort.abort(); return position;},
    }, {workspace: "", document_id: "doc", version_id: "ver", session_id: "session", page: "second.html"},
    () => loc, abort.signal, state => {throw new Error(state);}, resume);
    expect(applied).toEqual(restore ? [[position]] : []);
    expect(loc.fragment).toBe("saved-anchor");
  }
});

test("private Search sends term, filters and cursor only in the POST body", async () => {
  const client = createHaeryongClient(async (operation, input) => {
    expect(operation).toBe("Console");
    expect(input).toEqual({workspace:"ws", method:"GET", path:"/api/v1/search", passive:true,
      search:{q:"private phrase",filters:{versions:"all"},cursor:"cursor"}});
    return Response.json({data:{items:[]}});
  },"ws");
  await expect(client.search("private phrase",{versions:"all"},"cursor")).resolves.toEqual({items:[]});
});

test("K2's automatic null-page PUT reads and returns the authoritative saved position", async () => {
  const calls: object[] = [];
  const data = {exists:true,value:{page_path:"existing.html",page_query:"",page_fragment:"",opened:true},revision:2,etag:'"saved"'};
  const rpc: LibraryRequest = async (op,input) => {
    expect(op).toBe("Console"); calls.push(input); return Response.json({data});
  };
  const lifecycle = new AbortController();
  const transport = createLibraryTransport(rpc,"ws",lifecycle.signal,async () => {});
  const path = "/api/v1/versions/10000000-0000-0000-0000-000000000002/reading-position";
  const input = {method:"PUT",path,headers:new Headers({"Content-Type":"application/json"}),
    body:JSON.stringify({page_path:null,page_query:"",page_fragment:"",opened:true}),passive:false,signal:lifecycle.signal};
  expect(await (await transport.request(input)).json()).toEqual({data});
  expect(calls).toEqual([{workspace:"ws",method:"GET",path,headers:{},passive:true}]);
  expect((await transport.request({...input,body:input.body.replace("null",'"new.html"')})).status).toBe(403);
});

test("only the two fixed wire codes acquire K2-specific local details", async () => {
  const abort = new AbortController();
  const input = {method:"GET",path:"/api/v1/versions/10000000-0000-0000-0000-000000000002/metadata?kind=supplied",
    headers:new Headers(),passive:true,signal:abort.signal};
  for (const {status,code,expected} of [
    {status:404,code:"METADATA_NOT_SUPPLIED",expected:{code:"NOT_FOUND",details:{reason:"metadata_not_supplied"}}},
    {status:400,code:"CURSOR_MISMATCH",expected:{code:"INVALID_REQUEST",details:{reason:"cursor_mismatch"}}},
  ]) {
    const transport = createLibraryTransport(async () => Response.json(
      {error:{code,class:"fix_request",retryable:false},request_id:"gul-id"}, {status}),
      "",abort.signal,async () => {});
    expect(await (await transport.request(input)).json()).toEqual({error:expected});
  }
});

test("failed job refresh holds the old cursor on both frame types and reconnect can deliver the terminal frame", async () => {
  const encode = new TextEncoder();
  const first = "id: gul.1\nevent: library.invalidated\ndata: {}\n\n";
  for (const event of ["library.invalidated","resync.required"]) {
    const terminal = "id: gul.2\nevent: "+event+"\ndata: {}\n\n";
    let tries = 0;
    const abort = new AbortController();
    const reader = acknowledgeLibraryEvents(new Blob([encode.encode(first+terminal)]).stream(), async () => {
      if (++tries === 2) throw Error("jobs refresh failed");
    },abort).getReader();
    expect(new TextDecoder().decode((await reader.read()).value)).toBe(first);
    expect((await reader.read()).done).toBe(true);
    expect(abort.signal.aborted).toBe(true);
    const reconnect = acknowledgeLibraryEvents(new Blob([encode.encode(terminal)]).stream(),async () => {
      tries++;
    },new AbortController()).getReader();
    expect(new TextDecoder().decode((await reconnect.read()).value)).toBe(terminal);
    expect(tries).toBe(3);
    await reconnect.cancel();
  }
});

test("a position conflict refreshes CAS and waits for a deliberate repeat", async () => {
  const version = "10000000-0000-0000-0000-000000000002";
  const notices: string[] = [];
  let reads = 0, writes = 0;
  const client = createHaeryongClient(async (op,input) => {
    if (op === "Console") return Response.json({data:{exists:true,etag:'"rev'+(++reads)+'"',value:{opened:false}}});
    writes++;
    expect(input).toMatchObject({version_id:version, if_match:'"rev'+writes+'"'});
    if (writes === 1) return Response.json({error:{code:"PRECONDITION_FAILED"}},{status:412});
    return Response.json({data:{exists:true,etag:'"updated"',value:{opened:true,page_path:"a.html",page_query:"",page_fragment:""}}});
  });
  const save = createPositionSaver(client,version,state => notices.push(state));
  const position = {page:"a.html",query:"",fragment:""};
  await save(position);
  await save(position);
  expect(writes).toBe(1);
  await save(position,true);
  expect(writes).toBe(2);
  expect(notices).toEqual(["conflict","saved"]);
});

test("R23: SaveReadingPosition failure and ReadPagePosition 429 preserve ObservedErrorMetadata", async () => {
  const version = "10000000-0000-0000-0000-000000000003";
  const saveReqId = "77777777-5030-5030-5030-777777777777";
  const recorded: Array<{state: string; meta?: ObservedErrorMetadata | undefined}> = [];
  const client = createHaeryongClient(async op => {
    if (op === "Console") return Response.json({data: {exists: true, etag: '"r1"', value: {opened: false}}});
    return Response.json({error: {code: "unavailable", class: "unavailable"}}, {
      status: 503,
      headers: {"X-Gul-Request-Id": saveReqId},
    });
  });
  const save = createPositionSaver(client, version, (state, meta) => recorded.push({state, meta}));
  await save({page: "a.html", query: "", fragment: ""});
  expect(recorded).toHaveLength(1);
  expect(recorded[0]!.state).toBe("uncertain");
  expect(recorded[0]!.meta).toMatchObject({operation: "/gul.v2.Library/SaveReadingPosition", status: 503, request_id: saveReqId});

  const scrollReqId = "88888888-4290-4290-4290-888888888888";
  const scrollEvents: Array<{state: string; meta?: ObservedErrorMetadata | undefined}> = [];
  await trackLibraryScroll(
    async () => Response.json({code: "busy", class: "retry"}, {status: 429, headers: {"X-Gul-Request-Id": scrollReqId}}),
    {apply: async () => {}, snapshot: async () => undefined},
    {workspace: "ws", document_id: "doc", version_id: version, session_id: "sess", page: "a.html"},
    () => ({page: "a.html", query: "", fragment: ""}),
    new AbortController().signal,
    (state, _retry, meta) => scrollEvents.push({state, meta}),
  );
  expect(scrollEvents).toHaveLength(1);
  expect(scrollEvents[0]!.state).toBe("uncertain");
  expect(scrollEvents[0]!.meta).toMatchObject({
    operation: "/gul.v2.Library/ReadPagePosition",
    status: 429,
    code: "busy",
    request_id: scrollReqId,
  });

  // R23b: createPositionSaver lost network save -> client.position 429 preserves 429 recovery metadata.
  const saverRecId = "aaaa1111-4290-4290-4290-aaaaaaaaaaaa";
  let saverReads = 0;
  const saverRecEvents: Array<{state: string; meta?: ObservedErrorMetadata | undefined}> = [];
  const recClient = createHaeryongClient(async op => {
    if (op === "Console") {
      saverReads++;
      if (saverReads === 1) return Response.json({data: {exists: true, etag: '"r1"', value: {opened: false}}});
      return Response.json({error: {code: "busy", class: "retry"}}, {status: 429, headers: {"X-Gul-Request-Id": saverRecId}});
    }
    throw new TypeError("network drop during save");
  });
  const saveLost = createPositionSaver(recClient, version, (state, meta) => saverRecEvents.push({state, meta}));
  await saveLost({page: "a.html", query: "", fragment: ""});
  expect(saverRecEvents).toHaveLength(1);
  expect(saverRecEvents[0]!.state).toBe("uncertain");
  expect(saverRecEvents[0]!.meta).toMatchObject({
    operation: "/gul.v2.Library/Console:GET",
    status: 429,
    request_id: saverRecId,
  });

  // R23c: trackLibraryScroll lost SavePagePosition -> ReadPagePosition 429 recovery read preserves 429 metadata.
  const scrollRecId = "bbbb2222-4290-4290-4290-bbbbbbbbbbbb";
  let scrollReads = 0;
  let scrollSnapshots = 0;
  const scrollCtrl = new AbortController();
  const scrollRecEvents: Array<{state: string; meta?: ObservedErrorMetadata | undefined}> = [];
  await trackLibraryScroll(
    async op => {
      if (op === "ReadPagePosition") {
        scrollReads++;
        if (scrollReads === 1) {
          return Response.json({exists: true, etag: '"s1"', value: {page_query: "", page_fragment: "", position: {scroll_x: 0, scroll_y: 0}}});
        }
        return Response.json({code: "busy", class: "retry"}, {status: 429, headers: {"X-Gul-Request-Id": scrollRecId}});
      }
      throw new TypeError("network drop during SavePagePosition");
    },
    {
      apply: async () => {},
      snapshot: async () => (++scrollSnapshots === 1 ? {scroll_x: 0, scroll_y: 0} : {scroll_x: 0, scroll_y: 88}),
    },
    {workspace: "ws", document_id: "doc", version_id: version, session_id: "sess", page: "a.html"},
    () => ({page: "a.html", query: "", fragment: ""}),
    scrollCtrl.signal,
    (state, _retry, meta) => {
      scrollRecEvents.push({state, meta});
      scrollCtrl.abort();
    },
  );
  expect(scrollRecEvents).toHaveLength(1);
  expect(scrollRecEvents[0]!.state).toBe("uncertain");
  expect(scrollRecEvents[0]!.meta).toMatchObject({
    operation: "/gul.v2.Library/ReadPagePosition",
    status: 429,
    code: "busy",
    request_id: scrollRecId,
  });
});
