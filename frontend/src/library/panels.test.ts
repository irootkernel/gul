import {expect, test} from "bun:test";
import {fileURLToPath} from "node:url";
import {createLibraryPanelClient, LibraryReadError} from "./client";
import {impactTokens} from "./impact";
import type {LibraryRequest} from "../platform/library-transport";

function exercisePanel(scenario: string) {
  // Keep the hook stubs in a child, as in the operator handler tests.
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {libraryConsoleCopy as copy} from "./frontend/src/i18n/ko";
    import {createHaeryongClient} from "./frontend/src/library/client";
    let cursor = 0, mounted = false, refresh, dispose;
    const slots = [];
    const slot = value => {
      const index = cursor++;
      if (!(index in slots)) slots[index] = value;
      return index;
    };
    const reactExports = {...react};
    mock.module("react", () => ({
      ...reactExports,
      useState(value) {
        const index = slot(value);
        return [slots[index], next => {slots[index] = typeof next === "function" ? next(slots[index]) : next;}];
      },
      useRef(value) {return slots[slot({current:value})];},
      useLayoutEffect(effect) {if (!mounted) dispose = effect();},
      useEffect(effect) {if (!mounted) {mounted = true; effect();}},
    }));
    const nodes = value => Array.isArray(value) ? value.flatMap(nodes) : value?.props ? [value, ...nodes(value.props.children)] : [];
    const register = work => {refresh = work; return () => {};};
    const ticks = () => new Promise(resolve => setImmediate(resolve));
    const data = (body,status = 200) => Response.json({data:body},{status});
    const error = (code,status) => Response.json({error:{code}},{status});
    const version = "10000000-0000-0000-0000-000000000002";
    const document = "10000000-0000-0000-0000-000000000001";
    ${scenario}
  `;
  const child = Bun.spawnSync({
    cmd:[process.execPath,"--eval",script],
    cwd:fileURLToPath(new URL("../../../",import.meta.url)),
    timeout:10_000,
    stdout:"pipe",stderr:"pipe",
  });
  expect({exit:child.exitCode,error:child.stderr.toString()}).toEqual({exit:0,error:""});
}

test("HTTP 200 cancelling is an acknowledged job and remains pending until an SSE refresh", () => {
  exercisePanel(`
    const {LibraryJobs} = await import("./frontend/src/library/jobs.tsx");
    const job = {job_id:version,kind:"import",state:"running",cancel_requested:false};
    let key, writes = 0, reads = 0;
    const client = createHaeryongClient(async (_rpc,request) => {
      if (request.method === "POST") {
        assert.equal(request.path,"/api/v1/jobs/"+version+"/cancel");
        writes++;
        key = request.headers["Idempotency-Key"];
        return data({...job,state:"cancelling",cancel_requested:true});
      }
      if (request.path === "/api/v1/jobs") return data({items:[job]});
      reads++;
      if (request.path === "/api/v1/operations/"+key) return error("OUTCOME_UNKNOWN",409);
      assert.equal(request.path,"/api/v1/jobs/"+version);
      return data(job);
    });
    const render = () => {cursor = 0; return nodes(LibraryJobs({client,register}));};
    render();
    await ticks();
    render().find(node => node.type === "button" && node.props.children === copy.cancelJob).props.onClick();
    await ticks();
    const cancelling = render();
    assert.equal(cancelling.some(node => node.props.children === copy.awaitingCancel),true);
    assert.equal(cancelling.some(node => node.props.role === "alert"),false);
    assert.equal(cancelling.find(node => node.type === "li").props.children[2],copy.jobState.cancelling);
    assert.equal(reads,0);
    job.state = "cancelled";
    await refresh("library.invalidated");
    const cancelled = render();
    assert.equal(cancelled.some(node => node.props.children === copy.awaitingCancel),false);
    assert.equal(cancelled.find(node => node.type === "li").props.children[2],copy.jobState.cancelled);
    assert.equal(writes,1);
    assert.equal(reads,2);
  `);
});

test("replacing the Reader panel aborts previews and disables prior confirmations", () => {
  exercisePanel(`
    const {LibraryPanels} = await import("./frontend/src/library/panels.tsx");
    const calls = [];
    let resolvePlan, planSignal;
    const api = {call(method, body, signal) {
      calls.push([method,body]);
      if (method === "NoteDeletePreview") return Promise.resolve({reference:"old-note",body:"note"});
      if (method === "LifecyclePlan") {planSignal = signal; return new Promise(resolve=>{resolvePlan=resolve;});}
      throw Error(method);
    }};
    const props = {panel:{client:api,caps:{lifecycle:true,note_delete:true}},client:{},desktop:false,register,changed(){}};
    const render = (reader, note) => {cursor=0; return nodes(LibraryPanels({...props,reader,note}));};
    const reader = {document,version};
    render(reader,{id:"old-note"}); await ticks();
    const confirm = render(reader,{id:"old-note"}).find(node=>node.type==="button" && node.props.children==="노트 삭제 확인");
    assert.ok(confirm);
    const plan = render(reader).find(node=>node.type==="button" && node.props.children==="휴지통으로 이동");
    plan.props.onClick();
    dispose(); assert.equal(planSignal.aborted,true);
    confirm.props.onClick();
    slots.length=0; mounted=false;
    const next = {document:version,version:document};
    render(next);
    resolvePlan({reference:"obsolete",impact_json:"{}"}); await ticks();
    assert.equal(render(next).some(node=>node.type==="button" && ["이 계획으로 휴지통 이동","노트 삭제 확인"].includes(node.props.children)),false);
    assert.deepEqual(calls.map(([method])=>method),["NoteDeletePreview","LifecyclePlan"]);
  `);
});

test("protected purge shows removal and reloads Trash immediately", () => {
  exercisePanel(`
    const {LibraryPanels} = await import("./frontend/src/library/panels.tsx");
    let trashReads = 0;
    const api = {async call(method) {
      switch(method) {
        case "GetTrash": return {items:++trashReads===1 ? [{document_id:document,title:"Purge target"}] : [],next_cursor:null};
        case "LifecyclePlan": return {reference:"purge",impact_json:"{}"};
        case "LifecycleCommit": return {job_id:"purge-job",lifecycle:"purged"};
        case "GetMutationOutcome": return {state:"completed",job:{state:"paused",job_id:"purge-job",
          result:{stage:"gc",reason:"protected",metadata_removed:true}}};
        default: throw Error(method);
      }
    }};
    const props={panel:{client:api,caps:{lifecycle:true,purge:true}},client:{},desktop:false,register,changed(){}};
    const render=()=>{cursor=0;return nodes(LibraryPanels(props));};
    const click=async label=>{const button=render().find(node=>node.type==="button" && node.props.children===label);
      assert.ok(button,label); button.props.onClick(); await ticks();};
    await click("휴지통"); await click("영구 삭제"); await click("이 계획으로 영구 삭제"); await click("작업 보기");
    const markup=render();
    assert.equal(trashReads,2);
    assert.ok(markup.some(node=>node.props.role==="status" && node.props.children===copy.purgeProtected));
    assert.equal(markup.some(node=>node.props.role==="alert" || node.props.children==="영구 삭제 진행 중"),false);
    assert.equal(markup.some(node=>node.type==="li"),false);
  `);
});

test("explicit Note retry after confirmed non-delivery sends the original key and draft", () => {
  exercisePanel(`
    const {LibraryNotes} = await import("./frontend/src/library/notes.tsx");
    const list = "/api/v1/versions/"+version+"/annotations";
    const writes = [], outcomes = [];
    let notFound = false, listReads = 0;
    const client = createHaeryongClient(async (_rpc,request) => {
      if (request.method === "POST") {
        assert.equal(request.path,list);
        writes.push({key:request.headers["Idempotency-Key"],body:request.body});
        if (writes.length === 1) throw new TypeError("network request failed");
        return data({},201);
      }
      if (request.path === list) {
        listReads++;
        return data({items:[],next_cursor:null});
      }
      outcomes.push(request.path);
      return notFound ? error("NOT_FOUND",404) : error("OUTCOME_UNKNOWN",409);
    });
    const render = () => {cursor = 0; return nodes(LibraryNotes({client,register,version,document}));};
    const submit = () => render().find(node => node.type === "form").props.onSubmit({preventDefault() {}});
    const textarea = () => render().find(node => node.type === "textarea").props;
    textarea().onChange({target:{value:"retry this exact note"}});
    await submit();
    assert.equal(writes.length,1);
    assert.equal(textarea().value,"retry this exact note");
    assert.equal(textarea().readOnly,true);
    await submit();
    assert.equal(writes.length,1);
    notFound = true;
    await submit();
    assert.equal(writes.length,2);
    assert.deepEqual(writes[0],writes[1]);
    assert.match(writes[0].key,/^[a-f0-9-]{36}$/);
    assert.equal(writes[1].body.body,"retry this exact note");
    assert.deepEqual(outcomes,Array(3).fill("/api/v1/operations/"+writes[0].key));
    assert.equal(listReads,5);
    assert.equal(textarea().value,"");
  `);
});

test("impact text preserves producer key order, integer tokens, and escapes", () => {
  const wire = '{"10":9007199254740993, "2":0,"label":"<tag>\\u002f"}';
  expect(impactTokens(wire).join("")).toBe(wire);
  expect(impactTokens(wire).filter(token => token.startsWith('"'))).toEqual(['"10"','"2"','"label"','"<tag>\\u002f"']);
});

test("bootstrap and step-up use the Gul panel surface", async () => {
  const calls: unknown[] = [];
  const request: LibraryRequest = async (op, body) => {
    calls.push([op,body]);
    if (op === "PanelGetBootstrap") return Response.json({lifecycle:true,native_import:false});
    return Response.json({code:"STEP_UP_REQUIRED",class:"denied",retryable:false},{status:403});
  };
  const client = createLibraryPanelClient(request,"workspace",new AbortController().signal);
  expect((await client.call("GetBootstrap",{})).lifecycle).toBe(true);
  try {
    await client.call("LifecycleCommit",{reference:"ref",confirmed:true});
    throw Error("confirmation without step-up passed");
  } catch (error) {
    expect(error).toBeInstanceOf(LibraryReadError);
    expect((error as LibraryReadError).code).toBe("STEP_UP_REQUIRED");
  }
  expect(calls).toEqual([["PanelGetBootstrap",{workspace:"workspace"}],
    ["PanelLifecycleCommit",{workspace:"workspace",reference:"ref",confirmed:true}]]);
});
