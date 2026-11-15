import {useEffect, useRef, useState} from "react";
import type {ResultContent, ResultDocument, ResultGroupDocument, SpecialistResult} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";
import {ReadMarkdown} from "./read-markdown";

const maximumResultBytes = 64n * 1024n * 1024n;
type ContentMetadata = Pick<ResultContent, "selector" | "mediaType" | "byteLength" | "sha256" | "availability">;
type PublicationPage = Pick<SpecialistResult, "publicationPageCursor" | "publicationPageLimit">;
export async function verifyResultBytes(data: Uint8Array, length: bigint, hash: string) {
  if (length > maximumResultBytes || BigInt(data.length) !== length || !/^[a-f0-9]{64}$/.test(hash)) throw new Error("invalid result length");
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", new Uint8Array(data)));
  if (Array.from(digest, byte => byte.toString(16).padStart(2,"0")).join("") !== hash) throw new Error("invalid result hash");
}
export async function readResultBytes(clients: ReadClients, sessionId: string, kind: string, sourceId: string, resultId: string, content: ContentMetadata, publication?: PublicationPage): Promise<Uint8Array> {
  if (content.availability !== "available" || content.byteLength > maximumResultBytes || !/^[a-f0-9]{64}$/.test(content.sha256)) throw new Error("result unavailable");
  if (kind === "publication") {
    if (!publication || publication.publicationPageLimit < 1 || publication.publicationPageLimit > 100 ||
        publication.publicationPageCursor.length > 4096 || !sourceId || sourceId !== resultId || content.selector !== "final") throw new Error("invalid publication reference");
  } else if (publication) throw new Error("unexpected publication page");
  const data = new Uint8Array(Number(content.byteLength));
  if (kind === "publication" && content.byteLength === 0n) {
    const part = await clients.conversation.readResultChunk({sessionId,kind,sourceId,resultId,selector:content.selector,offset:0n,length:1,expectedByteLength:0n,expectedSha256:content.sha256,...publication});
    if (part.offset !== 0n || part.totalByteLength !== 0n || part.sha256 !== content.sha256 || part.data.length !== 0 || !part.eof) throw new Error("invalid empty publication");
  }
  for (let offset = 0n; offset < content.byteLength;) {
    const length = Number(content.byteLength-offset > 262144n ? 262144n : content.byteLength-offset);
    const part = await clients.conversation.readResultChunk({sessionId,kind,sourceId,resultId,selector:content.selector,offset,length,expectedByteLength:content.byteLength,expectedSha256:content.sha256,...publication});
    if (part.offset !== offset || part.totalByteLength !== content.byteLength || part.sha256 !== content.sha256 ||
        part.data.length === 0 || part.data.length > length || part.eof !== (offset+BigInt(part.data.length) === content.byteLength)) throw new Error("invalid result chunk");
    data.set(part.data,Number(offset)); offset += BigInt(part.data.length);
  }
  await verifyResultBytes(data,content.byteLength,content.sha256);
  return data;
}
export function sameResultSnapshot(a: {sourceRevision: bigint; publicationHead: bigint}, b: {sourceRevision: bigint; publicationHead: bigint}) {
  return a.sourceRevision === b.sourceRevision && a.publicationHead === b.publicationHead;
}
export function sameGroupSnapshot(a: ResultGroupDocument, b: ResultGroupDocument) {
  return a.groupId === b.groupId && a.sourceRevision === b.sourceRevision && a.groupAssignmentDigest === b.groupAssignmentDigest && a.assignmentJson === b.assignmentJson;
}
function availabilityCopy(value: string) {
  return ({available:"읽을 수 있음",unavailable:"원본을 읽을 수 없음",recovery_required:"런타임 복구 필요",not_yet_available:"완료 결과가 아직 없음"} as Record<string,string>)[value] ?? "상태 확인 필요";
}
export function resultOutcomeCopy(value: unknown) {
  if (typeof value !== "string" || !value) return "상태 정보 없음";
  const state = value.startsWith("TASK_OUTCOME_") ? value.slice("TASK_OUTCOME_".length).toLowerCase() : value;
  return ({completed:"완료",failed:"실패",cancelled:"취소",expired:"만료",unknown:"결과 미확인",missing:"출처 누락",queued:"대기 중",running:"실행 중"} as Record<string,string>)[state] ?? "상태 확인 필요";
}
function terminalOutcome(text: string) {
  try {return resultOutcomeCopy((JSON.parse(text) as {terminal_outcome?: unknown}).terminal_outcome);} catch {return "상태 정보 없음";}
}
function JsonDetails({label,text}: {label: string; text: string}) {
  let pretty = text;
  try { pretty = JSON.stringify(JSON.parse(text),(key,value: unknown) => key === "state" || key === "terminal_outcome" ? resultOutcomeCopy(value) : value,2); } catch { /* Display only provider-checked metadata as escaped text. */ }
  return <details><summary>{label}</summary><pre className="read-original">{pretty}</pre></details>;
}
function ContentView({clients,sessionId,kind,sourceId,resultId,content,publication}: {clients:ReadClients;sessionId:string;kind:string;sourceId:string;resultId:string;content:ContentMetadata;publication?:PublicationPage}) {
  const [state,setState] = useState<"idle"|"busy"|"verified"|"error">("idle");
  const [text,setText] = useState<string>();
  const [image,setImage] = useState<string>();
  const alive = useRef(true);
  const objectURL = useRef<string | undefined>(undefined);
  useEffect(() => {alive.current=true;return () => {alive.current=false;if(objectURL.current)URL.revokeObjectURL(objectURL.current);};},[]);
  async function read() {
    if (state === "busy") return;
    setState("busy");
    try {
      const data = await readResultBytes(clients,sessionId,kind,sourceId,resultId,content,publication);
      if (!alive.current) return;
      const media = content.mediaType.split(";")[0]!.trim().toLowerCase();
      if (["text/plain","text/markdown","text/x-diff","text/x-patch","application/json"].includes(media)) {
        setText(new TextDecoder("utf-8",{fatal:true}).decode(data));
      } else if (["image/jpeg","image/png","image/gif","image/webp"].includes(media)) {
        const url=URL.createObjectURL(new Blob([new Uint8Array(data)],{type:media}));
        objectURL.current=url;setImage(url);
      }
      setState("verified");
    } catch {if(alive.current)setState("error");}
  }
  return <section className="read-result-content">
    <h4>{content.selector === "final" ? "최종 답변" : content.selector === "structured" ? "구조화 결과" : content.selector.startsWith("change:") ? "변경 원문" : content.selector.startsWith("attachment:") ? "결과 첨부" : "원문"}</h4>
    <p>{content.mediaType} · {String(content.byteLength)} bytes · {availabilityCopy(content.availability)}</p>
    <details><summary>SHA-256</summary><code>{content.sha256}</code></details>
    {content.availability === "available" && state !== "verified" && <button type="button" disabled={state==="busy"} onClick={() => void read()}>{state==="busy"?"전체 원문 검증 중…":"전체 원문 열기"}</button>}
    {state==="error" && <p role="alert">원문을 검증하지 못했습니다. 부분 결과는 표시하지 않습니다.</p>}
    {state==="verified" && <p role="status">전체 길이·SHA-256 확인됨{text===undefined&&!image?" · 이 형식의 미리보기는 지원하지 않습니다.":""}</p>}
    {text!==undefined && (content.mediaType.startsWith("text/markdown")?<ReadMarkdown text={text}/>:<pre className="read-original">{text}</pre>)}
    {image && <img className="read-result-image" src={image} alt="검증된 결과 이미지"/>}
  </section>;
}
export function PublishedResultView({item,clients,sessionId}: {item:SpecialistResult;clients:ReadClients;sessionId:string}) {
  return <article className="read-result">
    <h3>게시된 결과 {item.resultId}</h3>
    <p>{item.role || "Specialist"} · 게시 순서 {String(item.publicationOrder)}</p>
    <details><summary>게시 출처</summary><p>Task: {item.taskId}</p><p>Specialist: {item.workerRef}</p></details>
    <ContentView key={item.resultId+item.sha256} clients={clients} sessionId={sessionId} kind="publication" sourceId={item.resultId} resultId={item.resultId}
      publication={item} content={{selector:"final",mediaType:"text/plain; charset=utf-8",byteLength:item.byteLength,sha256:item.sha256,availability:"available"}}/>
  </article>;
}
function ResultView({document,clients,sessionId,kind,sourceId}: {document:ResultDocument;clients:ReadClients;sessionId:string;kind:string;sourceId:string}) {
  return <article className="read-result">
    <h3>결과 {document.resultId || document.taskId}</h3>
    <p>{availabilityCopy(document.availability)} · 완료 상태: {terminalOutcome(document.identityJson)}</p>
    {document.resultDigest && <details><summary>Provider 결과 identity</summary><code>{document.resultDigest}</code><p>Provider가 반환한 identity입니다. 원문 bytes 검증은 각 내용에서 별도로 확인합니다.</p></details>}
    {document.identityJson && <JsonDetails label="출처·완료 상태·구성 요소" text={document.identityJson}/>}
    {document.contents.map(content=><ContentView key={content.selector+content.sha256} clients={clients} sessionId={sessionId} kind={kind} sourceId={sourceId} resultId={document.resultId} content={content}/>)}
  </article>;
}
function SourceCoverage({text}: {text:string}) {
  let rows: Record<string,unknown>[]=[];
  try {const value:unknown=JSON.parse(text);if(Array.isArray(value))rows=value;}catch{return <p role="alert">출처 상태를 읽을 수 없습니다.</p>;}
  return <section><h3>출처별 상태 · 누락 포함</h3><ul>{rows.map((row,index)=><li key={String(row.entry_key??index)}><strong>{String(row.entry_key??"확인되지 않은 출처")}</strong> · {resultOutcomeCopy(row.state)}<JsonDetails label="출처 identity" text={JSON.stringify(row)}/></li>)}</ul></section>;
}

export function ResultReader({clients,sessionId}: {clients:ReadClients;sessionId:string}) {
  const [items,setItems]=useState<SpecialistResult[]>([]);
  const [cursor,setCursor]=useState("");
  const [availability,setAvailability]=useState("");
  const [busy,setBusy]=useState(false);const [error,setError]=useState("");
  const [selectedPublication,setSelectedPublication]=useState<SpecialistResult>();
  const [groupID,setGroupID]=useState("");const [group,setGroup]=useState<ResultGroupDocument>();
  const [groupResults,setGroupResults]=useState<ResultDocument[]>([]);const [coverage,setCoverage]=useState<Record<string,unknown>[]>([]);
  const [mergedID,setMergedID]=useState("");const [merged,setMerged]=useState<{json:string;hash:string;length:bigint;media:string;checked:boolean;id:string}>();
  const snapshot=useRef<{sourceRevision:bigint;publicationHead:bigint} | undefined>(undefined);
  const generation=useRef(0);const reservation=useRef(false);
  useEffect(()=>{void list(false);return()=>{generation.current++;};},[sessionId]);
  async function operation(run:(token:number)=>Promise<void>) {
    if(reservation.current)return;
    reservation.current=true;setBusy(true);setError("");
    const token=generation.current;
    try {await run(token);}catch{if(token===generation.current)setError("조회 또는 원문 무결성을 확인하지 못했습니다. 해당 목록·그룹·병합 원문을 다시 읽어 주세요.");}
    finally{reservation.current=false;if(token===generation.current)setBusy(false);}
  }
  async function list(append:boolean) {
    await operation(async token=>{
      const page=await clients.conversation.listResults({sessionId,pageCursor:append?cursor:"",limit:50});
      if(token!==generation.current)return;
      if(append&&snapshot.current&&!sameResultSnapshot(snapshot.current,page))throw Error("snapshot changed");
      const prior=append?items:[];
      const seen=new Set(prior.map(item=>item.resultId));
      let previous=prior.at(-1)?.publicationOrder??0n;
      for(const item of page.items){if(!item.resultId||seen.has(item.resultId)||item.publicationOrder<=previous||item.publicationOrder>page.publicationHead)throw Error("invalid page");seen.add(item.resultId);previous=item.publicationOrder;}
      if(page.nextPageCursor&&(page.nextPageCursor===cursor&&append||!page.items.length))throw Error("invalid cursor");
      snapshot.current={sourceRevision:page.sourceRevision,publicationHead:page.publicationHead};
      setItems([...prior,...page.items]);setCursor(page.nextPageCursor);setAvailability(page.availability);
    });
  }
  async function openGroup(append=false) {
    await operation(async token=>{
      const next=await clients.conversation.getResultGroup({sessionId,groupId:append?group!.groupId:groupID.trim(),pageCursor:append?group!.nextPageCursor:"",limit:20});
      if(token!==generation.current)return;
      if(append&&group&&!sameGroupSnapshot(group,next))throw Error("group changed");
      const rows:unknown=JSON.parse(next.coverageJson||"[]");if(!Array.isArray(rows))throw Error("invalid coverage");
      const all=[...(append?coverage:[]),...rows] as Record<string,unknown>[];
      const keys=new Set<string>();for(const row of all){const key=String(row.entry_key);if(keys.has(key))throw Error("duplicate source");keys.add(key);}
      if(next.availability==="available"&&!next.nextPageCursor){const assignment=JSON.parse(next.assignmentJson);if(!Array.isArray(assignment.entries)||assignment.entries.length!==all.length)throw Error("incomplete coverage");}
      const documents=[...(append?groupResults:[]),...next.results];if(new Set(documents.map(doc=>doc.resultId)).size!==documents.length)throw Error("duplicate result");
      setGroup(next);setCoverage(all);setGroupResults(documents);
    });
  }
  async function openMerged() {
    await operation(async token=>{
      const value=await clients.conversation.getMergedResult({sessionId,artifactId:mergedID.trim()});
      if(value.checkedMergedBody)await verifyResultBytes(new TextEncoder().encode(value.mergedJson),value.byteLength,value.sha256);
      if(token===generation.current)setMerged({json:value.mergedJson,hash:value.sha256,length:value.byteLength,media:value.mediaType,checked:value.checkedMergedBody,id:value.artifactId});
    });
  }
  return <section className="read-results" aria-label="Specialist 결과">
    <h2>Specialist 결과</h2>
    <button type="button" disabled={busy} onClick={()=>void list(false)}>목록 새로 읽기</button>
    {availability&&<p role="status">{availabilityCopy(availability)}</p>}
    {availability==="available"&&!items.length&&<p>게시된 개별 결과가 없습니다.</p>}
    <ul>{items.map(item=><li key={item.resultId}><button type="button" disabled={busy} onClick={()=>setSelectedPublication(item)}>{item.role||"Specialist"} · 결과 {String(item.publicationOrder)}</button><small>{String(item.byteLength)} bytes · {item.sha256}</small></li>)}</ul>
    {cursor&&<button type="button" disabled={busy} onClick={()=>void list(true)}>개별 결과 더 읽기</button>}
    {selectedPublication&&<PublishedResultView key={selectedPublication.resultId} item={selectedPublication} clients={clients} sessionId={sessionId}/>}
    <details><summary>기존 그룹·병합 결과 열기</summary>
      <p>현재 공개 목록은 그룹·병합 ID를 자동으로 찾지 않습니다. Primary가 제공한 기존 참조를 사용해 주세요. Gul은 병합이나 합성을 실행하지 않습니다.</p>
      <label>기존 그룹 ID<input autoCapitalize="off" autoCorrect="off" spellCheck={false} value={groupID} maxLength={256} onChange={e=>setGroupID(e.target.value)}/></label><button type="button" disabled={busy||!groupID.trim()} onClick={()=>void openGroup()}>그룹 읽기</button>
      {group&&<section><h3 className="read-text">열린 그룹: {group.groupId}</h3><p>{availabilityCopy(group.availability)} · revision {String(group.sourceRevision)}</p><code>{group.groupAssignmentDigest}</code>{group.assignmentJson&&<JsonDetails label="그룹 assignment identity" text={group.assignmentJson}/>}<SourceCoverage text={JSON.stringify(coverage)}/>{group.nextPageCursor&&<><p>아직 읽지 않은 출처가 있습니다.</p><button type="button" disabled={busy} onClick={()=>void openGroup(true)}>그룹 출처 더 읽기</button></>}{groupResults.map(doc=><ResultView key={doc.resultId} document={doc} clients={clients} sessionId={sessionId} kind="group" sourceId={group.groupId}/>)}</section>}
      <label>기존 병합 artifact ID<input autoCapitalize="off" autoCorrect="off" spellCheck={false} value={mergedID} maxLength={256} onChange={e=>setMergedID(e.target.value)}/></label><button type="button" disabled={busy||!mergedID.trim()} onClick={()=>void openMerged()}>기존 병합 원문 읽기</button>
      <p>Primary의 응답에만 inline으로 남은 병합 결과는 이 참조 조회로 읽을 수 없습니다.</p>
      {merged&&<section><h3 className="read-text">열린 artifact: {merged.id}</h3><p>{String(merged.length)} bytes · {merged.media}</p><code>{merged.hash}</code><p>병합 identity digest와 그룹 연결은 확인되지 않았습니다.</p>{merged.checked?<MergedBody text={merged.json}/>:<><p>일반 artifact입니다. 병합 스키마와 일치하지 않습니다. 원문 열기에서 전체 길이·SHA-256을 확인합니다.</p><ContentView key={`${merged.id}:${merged.hash}:${merged.length}:${merged.media}`} clients={clients} sessionId={sessionId} kind="merged" sourceId={merged.id} resultId="" content={{selector:"body",mediaType:merged.media,byteLength:merged.length,sha256:merged.hash,availability:"available"}}/></>}</section>}
    </details>
    {busy&&<p role="status">결과 읽는 중…</p>}
    {error&&<p role="alert">{error} 이전 화면은 마지막으로 읽은 기준이며 현재 상태를 보장하지 않습니다.</p>}
  </section>;
}
function MergedBody({text}:{text:string}) {
  const body=JSON.parse(text) as {algorithm:string;coverage:Record<string,unknown>[];groups:{finding_key:string;conflict:boolean;variants:{finding:Record<string,unknown>;source_entry_keys:string[]}[]}[]};
  return <section><h3>검증된 병합 원문</h3><p>출처별 동일 주장 비교</p><SourceCoverage text={JSON.stringify(body.coverage)}/>{body.groups.map(group=><article key={group.finding_key}><h4>{group.finding_key} · {group.conflict?"충돌 있음":"단일 주장"}</h4>{group.variants.map((variant,index)=><section key={index}><p>출처: {variant.source_entry_keys.join(", ")}</p><p className="read-text">{String(variant.finding.claim)}</p><JsonDetails label="근거·신뢰도·제약" text={JSON.stringify(variant.finding)}/></section>)}</article>)}<JsonDetails label="전체 병합 구조" text={text}/></section>;
}
