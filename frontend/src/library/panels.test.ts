import {expect, test} from "bun:test";
import {fileURLToPath} from "node:url";

function exercisePanel(scenario: string) {
  // Keep the hook stubs in a child, as in the operator handler tests.
  const script = `
    import {mock} from "bun:test";
    import {strict as assert} from "node:assert";
    import * as react from "react";
    import {libraryConsoleCopy as copy} from "./frontend/src/i18n/ko";
    import {createHaeryongClient} from "./frontend/src/library/client";
    let cursor = 0, mounted = false, refresh;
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
