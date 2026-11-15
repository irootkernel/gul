import {expect,test} from "bun:test";
import {create} from "@bufbuild/protobuf";
import {DraftAttachmentSchema,ResultContentSchema,ReadResultChunkResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import {createDraftSaveMachine} from "./read-app";
import {resizedImageDimensions} from "./attachments";
import {readResultBytes,verifyResultBytes,sameResultSnapshot,resultOutcomeCopy} from "./result-reader";
import type {ReadClients} from "./read-clients";

test("attachment CAS preserves edits made during an upload",async()=>{
  const machine=createDraftSaveMachine(async q=>({...q,revision:q.expectedRevision+1n,conflict:false}));
  machine.hydrateFromServer("saved",1n);
  let complete!:(v:{content:string;revision:bigint;conflict:boolean;attachments:ReturnType<typeof attachment>[]})=>void;
  const pending=machine.mutateAttachment(()=>new Promise(resolve=>{complete=resolve;}),async()=>({content:"saved",revision:2n}));
  machine.edit("B typed while image uploaded");
  complete({content:"saved",revision:2n,conflict:false,attachments:[attachment()]});
  expect(await pending).toBe(true);
  expect(machine.getSnapshot()).toMatchObject({text:"B typed while image uploaded",revision:2n,dirty:true,status:"dirty"});
  expect(machine.getSnapshot().attachments).toHaveLength(1);
});
function attachment(){return create(DraftAttachmentSchema,{attachmentId:"shared",mediaType:"image/jpeg",byteLength:1n});}
test("ambiguous attachment is never retried and authoritative refetch keeps newer text",async()=>{
  const machine=createDraftSaveMachine(async q=>({...q,revision:q.expectedRevision+1n,conflict:false}));
  machine.hydrateFromServer("saved",1n);let uploads=0;
  const pending=machine.mutateAttachment(async()=>{uploads++;machine.edit("new B");throw Error("lost");},async()=>({content:"saved",revision:2n,attachments:[attachment()]}));
  expect(await pending).toBe(false);
  expect(uploads).toBe(1);
  expect(machine.getSnapshot()).toMatchObject({text:"new B",revision:2n,status:"dirty",conflict:undefined,attachmentUncertain:false});
  expect(await machine.save()).toBe(true);
});
test("failed authoritative refetch fences later attachment and text saves",async()=>{
  const machine=createDraftSaveMachine(async q=>({...q,revision:q.expectedRevision+1n,conflict:false}));
  machine.hydrateFromServer("saved",1n);
  expect(await machine.mutateAttachment(async()=>{throw Error("lost");},async()=>{throw Error("offline");})).toBe(false);
  expect(machine.getSnapshot().attachmentUncertain).toBe(true);
  expect(await machine.save()).toBe(false);
  let effects=0;expect(await machine.mutateAttachment(async()=>{effects++;return {content:"",revision:3n,conflict:false};},async()=>({content:"",revision:3n}))).toBe(false);
  expect(effects).toBe(0);
  machine.hydrateFromServer("saved",2n,[attachment()],machine.attachmentReadToken());
  expect(machine.getSnapshot().attachmentUncertain).toBe(false);
});
test("a draft read begun before an uncertain attachment cannot clear its fence",async()=>{
  const machine=createDraftSaveMachine(async q=>({...q,revision:q.expectedRevision+1n,conflict:false}));
  machine.hydrateFromServer("saved",1n);
  const staleRead=machine.attachmentReadToken();
  await machine.mutateAttachment(async()=>{throw Error("lost");},async()=>{throw Error("offline");});
  machine.hydrateFromServer("saved",1n,[],staleRead);
  expect(machine.getSnapshot().attachmentUncertain).toBe(true);
  machine.hydrateFromServer("saved",2n,[attachment()]);
  expect(machine.getSnapshot().attachmentUncertain).toBe(true);
  expect(await machine.save()).toBe(false);
  machine.hydrateFromServer("saved",2n,[attachment()],machine.attachmentReadToken());
  expect(machine.getSnapshot().attachmentUncertain).toBe(false);
});
test("same-revision authoritative attachment reconciliation notifies the UI",async()=>{
  const machine=createDraftSaveMachine(async q=>({...q,revision:q.expectedRevision+1n,conflict:false}));
  machine.hydrateFromServer("saved",1n);machine.edit("saved");await machine.save();
  await machine.mutateAttachment(async()=>{throw Error("lost");},async()=>{throw Error("offline");});
  let observed=true;
  machine.subscribe(()=>{observed=machine.getSnapshot().attachmentUncertain;});
  const current=machine.getSnapshot();
  machine.hydrateFromServer(current.text,current.revision,current.attachments,machine.attachmentReadToken());
  expect(observed).toBe(false);
});
test("a queued text save runs after attachment completion without losing the image",async()=>{
  const saved:string[]=[];
  const machine=createDraftSaveMachine(async q=>{saved.push(q.content);return {...q,revision:q.expectedRevision+1n,conflict:false,attachments:[attachment()]};});
  machine.hydrateFromServer("saved",1n);
  let finish!:(v:{content:string;revision:bigint;conflict:boolean;attachments:ReturnType<typeof attachment>[]})=>void;
  const pending=machine.mutateAttachment(()=>new Promise(resolve=>{finish=resolve;}),async()=>({content:"saved",revision:1n}));
  machine.edit("later B");
  expect(machine.getSnapshot().attachmentBusy).toBe(true);
  expect(await machine.save()).toBe(false);
  finish({content:"saved",revision:2n,conflict:false,attachments:[attachment()]});
  await pending;
  expect(saved).toEqual(["later B"]);
  expect(machine.getSnapshot()).toMatchObject({text:"later B",revision:3n,status:"saved",attachmentBusy:false,dirty:false});
  expect(machine.getSnapshot().attachments).toHaveLength(1);
});
test("a different server text remains an explicit conflict after attachment recovery",async()=>{
  const machine=createDraftSaveMachine(async q=>({...q,revision:q.expectedRevision+1n,conflict:false}));
  machine.hydrateFromServer("saved",1n);
  await machine.mutateAttachment(async()=>{machine.edit("my B");throw Error("lost");},async()=>({content:"other client text",revision:3n}));
  expect(machine.getSnapshot()).toMatchObject({text:"my B",status:"conflict",conflict:{content:"other client text",revision:3n},attachmentUncertain:false});
});
test("typed API outcomes and merged-body outcomes use the same Korean labels",()=>{
  for(const state of ["completed","failed","cancelled","expired","unknown","missing","queued","running"]){
    expect(resultOutcomeCopy("TASK_OUTCOME_"+state.toUpperCase())).toBe(resultOutcomeCopy(state));
    expect(resultOutcomeCopy(state)).not.toContain("TASK_OUTCOME_");
  }
  expect(resultOutcomeCopy(undefined)).not.toBe(resultOutcomeCopy("unknown"));
});
test("resize keeps aspect ratio within2048 without upscaling",()=>{
  expect(resizedImageDimensions(4000,2000)).toEqual({width:2048,height:1024});
  expect(resizedImageDimensions(100,200)).toEqual({width:100,height:200});
  expect(()=>resizedImageDimensions(0,200)).toThrow();
});
test("empty publications require current server authorization before verification",async()=>{
  const sha=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",new Uint8Array())),n=>n.toString(16).padStart(2,"0")).join("");
  const content=create(ResultContentSchema,{selector:"final",mediaType:"text/plain",byteLength:0n,sha256:sha,availability:"available"});
  let calls=0;let failure:Error|undefined;let eof=true;
  const clients={conversation:{async readResultChunk(q:{offset:bigint;length:number}){
    calls++;expect(q).toMatchObject({offset:0n,length:1});
    if(failure)throw failure;
    return create(ReadResultChunkResponseSchema,{data:new Uint8Array(),offset:0n,totalByteLength:0n,sha256:sha,eof});
  }}} as unknown as ReadClients;
  const read=()=>readResultBytes(clients,"s","publication","empty","empty",content,{publicationPageCursor:"",publicationPageLimit:1});
  expect(await read()).toEqual(new Uint8Array());expect(calls).toBe(1);
  failure=new Error("current publication authority unavailable");
  await expect(read()).rejects.toThrow();expect(calls).toBe(2);
  failure=undefined;eof=false;
  await expect(read()).rejects.toThrow();expect(calls).toBe(3);
});
test("publication chunks preserve the listed page and never collect a successor Task",async()=>{
  const data=new TextEncoder().encode("published 한글 result");
  const sha=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",data)),n=>n.toString(16).padStart(2,"0")).join("");
  const content=create(ResultContentSchema,{selector:"final",mediaType:"text/plain",byteLength:BigInt(data.length),sha256:sha,availability:"available"});
  const calls:Record<string,unknown>[]=[];
  const clients={conversation:{
    async getResult(){throw Error("publication Task is absent from Broker");},
    async readResultChunk(q:Record<string,unknown>){calls.push(q);return create(ReadResultChunkResponseSchema,{data,offset:0n,totalByteLength:BigInt(data.length),sha256:sha,eof:true});}
  }} as unknown as ReadClients;
  const page={publicationPageCursor:"original-page",publicationPageLimit:17};
  expect(await readResultBytes(clients,"s","publication","published-result","published-result",content,page)).toEqual(data);
  expect(calls).toHaveLength(1);
  expect(calls[0]).toMatchObject({kind:"publication",sourceId:"published-result",resultId:"published-result",publicationPageCursor:"original-page",publicationPageLimit:17});
  await expect(readResultBytes(clients,"s","publication","published-result","other",content,page)).rejects.toThrow();
  await expect(readResultBytes(clients,"s","publication","published-result","published-result",content)).rejects.toThrow();
  await expect(readResultBytes(clients,"s","individual","task","result",content,page)).rejects.toThrow();
  expect(calls).toHaveLength(1);
});
test("result reader verifies complete bytes and rejects corrupted chunks",async()=>{
  const data=new TextEncoder().encode("complete 한글 result");
  const sha=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",data)),n=>n.toString(16).padStart(2,"0")).join("");
  const content=create(ResultContentSchema,{selector:"final",mediaType:"text/plain",byteLength:BigInt(data.length),sha256:sha,availability:"available"});
  let corrupt=false;
  const clients={conversation:{async readResultChunk(q:{offset:bigint;length:number}){const part=data.slice(Number(q.offset),Number(q.offset)+q.length);if(corrupt)part[0]=part[0]!^1;return create(ReadResultChunkResponseSchema,{data:part,offset:q.offset,totalByteLength:BigInt(data.length),sha256:sha,eof:true});}}} as unknown as ReadClients;
  expect(await readResultBytes(clients,"s","individual","task","result",content)).toEqual(data);
  corrupt=true;await expect(readResultBytes(clients,"s","individual","task","result",content)).rejects.toThrow();
  await expect(verifyResultBytes(data,content.byteLength+1n,sha)).rejects.toThrow();
  expect(sameResultSnapshot({sourceRevision:1n,publicationHead:2n},{sourceRevision:2n,publicationHead:2n})).toBe(false);
});
