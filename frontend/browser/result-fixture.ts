import {create} from "@bufbuild/protobuf";
import {ListResultsResponseSchema,ResultDocumentSchema,ResultGroupDocumentSchema,MergedResultDocumentSchema,ReadResultChunkResponseSchema} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "../src/read-clients";

const answer=new TextEncoder().encode("전체 결과 원문입니다.\n출처를 보존합니다.\n");
async function hash(bytes:Uint8Array){return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",new Uint8Array(bytes))),n=>n.toString(16).padStart(2,"0")).join("");}
const digest="sha256:"+"a".repeat(64);
const source=(key:string,state:string)=>({entry_key:key,worker_ref:state==="missing"?null:"worker-"+key,task_ref:state==="missing"?null:"task-"+key,role_snapshot_digest:state==="missing"?null:digest,agent_configuration_digest:state==="missing"?null:digest,accepted_task_digest:state==="missing"?null:digest,state,result_digest:["unknown","missing"].includes(state)?null:digest,safe_failure_code:state==="failed"?"OUTPUT_INVALID":null});
const coverage=[source("one","completed"),source("two","completed"),source("failed","failed"),source("expired","expired"),source("unknown","unknown"),source("missing","missing")];
const finding=(claim:string)=>({finding_key:"same-key",claim,kind:"observation",stance:"neutral",confidence:"high",evidence:[{kind:"git_object",object:"a".repeat(40)}],covered_questions:["question"],limitations:[]});
const mergedText=JSON.stringify({schema:"dolgorae.merged-findings-output/v1",algorithm:"merge-exact-findings-v1",groups:[{finding_key:"same-key",conflict:true,variants:[{finding:finding("첫 출처의 주장"),source_entry_keys:["one"]},{finding:finding("두 번째 출처의 다른 주장"),source_entry_keys:["two"]}]}],coverage});
const mergedBytes=new TextEncoder().encode(mergedText);
export const resultControl={badHash:false,pageChanged:false,groupChanged:false,unavailable:false,calls:[] as string[]};
Object.assign(window,{fixtureResults:resultControl});
async function document(task="task-one",id="result-one"){
  const sha256=await hash(answer);
  return create(ResultDocumentSchema,{resultId:id,taskId:task,resultDigest:digest,availability:"available",identityJson:JSON.stringify({schema:"dolgorae.complete-result/v1",source:{scope_kind:"orchestrated_session",scope_ref:"fixture-managed",worker_ref:"worker-one",task_ref:task,role_snapshot_digest:digest,agent_configuration_digest:digest,accepted_task_digest:digest},terminal_outcome:"TASK_OUTCOME_COMPLETED",changes:[],attachments:[]}),contents:[{selector:"final",mediaType:"text/plain",byteLength:BigInt(answer.length),sha256,availability:"available"}]});
}
export const resultFixture:Pick<ReadClients["conversation"],"listResults"|"getResult"|"getResultGroup"|"getMergedResult"|"readResultChunk">={
  async listResults(q){
    resultControl.calls.push("list");
    if(resultControl.unavailable)return create(ListResultsResponseSchema,{availability:"unavailable"});
    const second=Boolean(q.pageCursor);const sha256=await hash(answer);
    return create(ListResultsResponseSchema,{availability:"available",sourceRevision:second&&resultControl.pageChanged?8n:7n,publicationHead:2n,items:[{resultId:second?"result-two":"result-one",taskId:second?"task-two":"task-one",workerRef:second?"worker-two":"worker-one",role:second?"검증자":"분석자",publicationOrder:second?2n:1n,byteLength:BigInt(answer.length),sha256}],nextPageCursor:second?"":"next"});
  },
  async getResult(q){resultControl.calls.push("individual");return document(q.taskId,q.taskId==="task-two"?"result-two":"result-one");},
  async getResultGroup(q){
    resultControl.calls.push("group");
    const second=Boolean(q.pageCursor);
    return create(ResultGroupDocumentSchema,{groupId:q.groupId??"",groupAssignmentDigest:digest,sourceRevision:second&&resultControl.groupChanged?10n:9n,assignmentJson:JSON.stringify({schema:"dolgorae.group-assignment/v1",scope_kind:"orchestrated_session",scope_ref:"fixture-managed",entries:coverage.map(row=>({entry_key:row.entry_key,role_snapshot_digest:digest,agent_configuration_digest:digest,accepted_task_digest:digest}))}),coverageJson:JSON.stringify((second?coverage.slice(2):coverage.slice(0,2)).map(row=>({...row,state:"TASK_OUTCOME_"+row.state.toUpperCase()}))),results:second?[]:[await document()],nextPageCursor:second?"":"group-next",availability:"available"});
  },
  async getMergedResult(q){resultControl.calls.push("merged");return create(MergedResultDocumentSchema,{artifactId:q.artifactId??"",byteLength:BigInt(mergedBytes.length),sha256:await hash(mergedBytes),mediaType:"application/json",availability:"available",checkedMergedBody:true,mergedJson:mergedText});},
  async readResultChunk(q){
    resultControl.calls.push("chunk:"+q.kind);
    const data=q.kind==="merged"?mergedBytes:answer;
    const start=Number(q.offset??0n),end=Math.min(data.length,start+(q.length??0));
    const part=data.slice(start,end);if(resultControl.badHash&&part.length)part[0]=part[0]!^1;
    return create(ReadResultChunkResponseSchema,{data:part,offset:BigInt(start),totalByteLength:BigInt(data.length),sha256:await hash(data),eof:end===data.length});
  },
};
