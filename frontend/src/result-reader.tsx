import {useEffect, useRef, useState, type ReactNode} from "react";
import type {ResultContent, ResultDocument, ResultGroupDocument, SpecialistResult} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";
import {ReadMarkdown} from "./read-markdown";

const maximumResultBytes = 64n * 1024n * 1024n;
const allowedImageMedia = new Set(["image/jpeg", "image/png", "image/gif", "image/webp"]);
type ContentMetadata = Pick<ResultContent, "selector" | "mediaType" | "byteLength" | "sha256" | "availability">;
type PublicationPage = Pick<SpecialistResult, "publicationPageCursor" | "publicationPageLimit">;

export function resultImageDataURL(media: string, data: Uint8Array): string | undefined {
  const normalized = media.split(";")[0]!.trim().toLowerCase();
  if (!allowedImageMedia.has(normalized) || BigInt(data.byteLength) > maximumResultBytes) return undefined;
  let binary = "";
  for (let offset = 0; offset < data.byteLength; offset += 8192) {
    binary += String.fromCharCode(...data.subarray(offset, offset + 8192));
  }
  return `data:${normalized};base64,${btoa(binary)}`;
}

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

const enumPrefixPattern = /^(?:TASK_OUTCOME_|RESULT_STATUS_|RESULT_STATE_|RESULT_|PUBLICATION_STATUS_|PUBLICATION_STATE_|PUBLICATION_|TASK_STATUS_|TASK_STATE_|TASK_|RUN_LIFECYCLE_|RUN_STATUS_|RUN_STATE_|RUN_|SCOPE_KIND_|SCOPE_)/;
const outcomeLabels: Record<string, string> = {
  completed: "완료", failed: "실패", cancelled: "취소", canceled: "취소",
  expired: "만료", unknown: "결과 미확인", missing: "출처 누락", queued: "대기 중",
  running: "실행 중", pending: "대기 중", active: "실행 중", closed: "닫힘",
  available: "읽을 수 있음", unavailable: "읽을 수 없음", published: "게시됨",
  partial: "일부 완료", accepted: "수락됨", rejected: "거부됨",
};
const tokenLabels: Record<string, string> = {
  ...outcomeLabels,
  output_invalid: "출력 형식 오류", timeout: "시간 초과", execution_failed: "실행 실패",
  limit_exceeded: "한도 초과", recovery_required: "런타임 복구 필요",
  orchestrated_session: "오케스트레이션 세션", standalone: "단독 실행", specialist: "전문 작업자",
  observation: "관찰", recommendation: "권장", issue: "문제", risk: "위험", fact: "사실", decision: "결정",
  neutral: "중립", support: "찬성", supporting: "찬성", for: "찬성", oppose: "반대", opposing: "반대", against: "반대", uncertain: "보류",
  high: "높음", medium: "보통", low: "낮음",
  git_object: "Git 개체", file: "파일", command: "명령", artifact: "산출물", line_range: "코드 범위",
  "merge-exact-findings-v1": "정확 일치 항목 병합 (v1)",
  "dolgorae.complete-result/v1": "완료 결과 (v1)",
  "dolgorae.group-assignment/v1": "그룹 배정 (v1)",
  "dolgorae.merged-findings-output/v1": "병합 결과 (v1)",
};

const enumTypedKeys = new Set([
  "state", "status", "terminal_outcome", "safe_failure_code",
  "scope_kind", "kind", "stance", "confidence", "algorithm", "schema",
]);

export function resultOutcomeCopy(value: unknown) {
  if (typeof value !== "string" || !value) return "상태 정보 없음";
  const normalized = value.replace(enumPrefixPattern, "").toLowerCase();
  return outcomeLabels[normalized] ?? "상태 확인 필요";
}

export function resultFieldValueCopy(key: string, value: string): string {
  if (!enumTypedKeys.has(key)) return value;
  if (key === "state" || key === "terminal_outcome" || key === "status") return resultOutcomeCopy(value);
  const direct = tokenLabels[value] ?? tokenLabels[value.toLowerCase()];
  if (direct) return direct;
  if (enumPrefixPattern.test(value)) {
    const stripped = value.replace(enumPrefixPattern, "").toLowerCase();
    return tokenLabels[stripped] ?? "상태 확인 필요";
  }
  if (/^[A-Z][A-Z0-9_]{2,}$/.test(value)) {
    return tokenLabels[value.toLowerCase()] ?? "상태 확인 필요";
  }
  return value;
}

const allowedFieldLabels: Record<string, string> = {
  schema: "형식",
  algorithm: "병합 방식",
  terminal_outcome: "완료 상태",
  state: "상태",
  status: "상태",
  role: "역할",
  scope_kind: "실행 범위",
  scope_ref: "범위 참조",
  entry_key: "출처 키",
  worker_ref: "작업자 참조",
  task_ref: "작업 참조",
  result_id: "결과 ID",
  result_digest: "결과 다이제스트",
  role_snapshot_digest: "역할 스냅샷 다이제스트",
  agent_configuration_digest: "에이전트 설정 다이제스트",
  accepted_task_digest: "수락된 작업 다이제스트",
  safe_failure_code: "실패 사유",
  source: "출처",
  entries: "배정 항목",
  changes: "변경 사항",
  attachments: "첨부",
  coverage: "출처별 상태",
  conflicts: "충돌",
  gaps: "누락",
  provenance: "출처 정보",
  finding_key: "항목 키",
  claim: "주장",
  kind: "유형",
  stance: "입장",
  confidence: "신뢰도",
  evidence: "근거",
  covered_questions: "다룬 질문",
  limitations: "제약 사항",
  conflict: "충돌 여부",
  source_entry_keys: "출처 목록",
  groups: "병합 항목",
  variants: "주장 변형",
  object: "개체",
  path: "경로",
  summary: "요약",
};

const allowedFieldOrder = Object.keys(allowedFieldLabels);

function isDigestLike(key: string, value: string): boolean {
  return key.endsWith("_digest") || key === "object" || value.startsWith("sha256:");
}

function renderAllowedValue(key: string, value: unknown, depth: number): ReactNode {
  if (value === null || value === undefined || value === "") return "없음";
  if (typeof value === "boolean") return value ? "예" : "아니오";
  if (typeof value === "number" || typeof value === "bigint") return String(value);
  if (typeof value === "string") {
    const label = resultFieldValueCopy(key, value);
    return isDigestLike(key, label) ? <code>{label}</code> : label;
  }
  if (depth >= 4) return Array.isArray(value) ? `${value.length}건` : "세부 정보 있음";
  if (Array.isArray(value)) {
    if (!value.length) return "없음";
    if (value.every(item => typeof item === "string" || typeof item === "number" || typeof item === "boolean")) {
      return value.map(item => typeof item === "string" ? resultFieldValueCopy(key, item) : String(item)).join(", ");
    }
    return <ul className="read-result-list">{value.map((item, idx) => <li key={idx}>{renderAllowedValue(key, item, depth + 1)}</li>)}</ul>;
  }
  if (typeof value === "object") {
    return <StructuredObject data={value as Record<string, unknown>} depth={depth + 1} />;
  }
  return "없음";
}

function StructuredObject({data, depth = 0}: {data: Record<string, unknown>; depth?: number}) {
  const entries = allowedFieldOrder
    .filter(key => key in data)
    .map(key => [key, data[key]] as const);
  if (!entries.length) return <p className="read-muted-text">표시할 세부 정보가 없습니다.</p>;
  return <dl className="read-result-dl">{entries.map(([key, value]) => <div key={key} className="read-result-row">
    <dt>{allowedFieldLabels[key]}</dt>
    <dd>{renderAllowedValue(key, value, depth)}</dd>
  </div>)}</dl>;
}

function terminalOutcome(text: string) {
  try {return resultOutcomeCopy((JSON.parse(text) as {terminal_outcome?: unknown}).terminal_outcome);} catch {return "상태 정보 없음";}
}

export function StructuredDetails({label, text}: {label: string; text: string}) {
  let parsed: unknown;
  let valid = true;
  try { parsed = JSON.parse(text); } catch { valid = false; }
  return <details className="read-result-details"><summary>{label}</summary>
    {!valid ? <p role="status">메타데이터를 표시할 수 없습니다.</p>
      : Array.isArray(parsed) ? (parsed.length ? <ul className="read-result-list">{parsed.map((item, idx) => <li key={idx}>{renderAllowedValue("entries", item, 0)}</li>)}</ul> : <p className="read-muted-text">항목이 없습니다.</p>)
      : parsed && typeof parsed === "object" ? <StructuredObject data={parsed as Record<string, unknown>} />
      : <p className="read-muted-text">표시할 세부 정보가 없습니다.</p>}
  </details>;
}

function ContentView({clients,sessionId,kind,sourceId,resultId,content,publication}: {clients:ReadClients;sessionId:string;kind:string;sourceId:string;resultId:string;content:ContentMetadata;publication?:PublicationPage}) {
  const [state,setState] = useState<"idle"|"busy"|"verified"|"error">("idle");
  const [text,setText] = useState<string>();
  const [image,setImage] = useState<string>();
  const alive = useRef(true);
  useEffect(() => {alive.current=true;return () => {alive.current=false;};},[]);
  async function read() {
    if (state === "busy") return;
    setState("busy");
    try {
      const data = await readResultBytes(clients,sessionId,kind,sourceId,resultId,content,publication);
      if (!alive.current) return;
      const media = content.mediaType.split(";")[0]!.trim().toLowerCase();
      if (["text/plain","text/markdown","text/x-diff","text/x-patch","application/json"].includes(media)) {
        setText(new TextDecoder("utf-8",{fatal:true}).decode(data));
      } else if (allowedImageMedia.has(media)) {
        const url = resultImageDataURL(media, data);
        if (!url) throw new Error("unsupported result image");
        setImage(url);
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
    <details><summary>게시 출처</summary><p>작업: {item.taskId}</p><p>작업자: {item.workerRef}</p></details>
    <ContentView key={item.resultId+item.sha256} clients={clients} sessionId={sessionId} kind="publication" sourceId={item.resultId} resultId={item.resultId}
      publication={item} content={{selector:"final",mediaType:"text/plain; charset=utf-8",byteLength:item.byteLength,sha256:item.sha256,availability:"available"}}/>
  </article>;
}
function ResultView({document,clients,sessionId,kind,sourceId}: {document:ResultDocument;clients:ReadClients;sessionId:string;kind:string;sourceId:string}) {
  return <article className="read-result">
    <h3>결과 {document.resultId || document.taskId}</h3>
    <p>{availabilityCopy(document.availability)} · 완료 상태: {terminalOutcome(document.identityJson)}</p>
    {document.resultDigest && <details><summary>제공자 결과 식별자</summary><code>{document.resultDigest}</code><p>제공자가 반환한 식별자입니다. 원문 바이트 검증은 각 내용에서 별도로 확인합니다.</p></details>}
    {document.identityJson && <StructuredDetails label="출처·완료 상태·구성 요소" text={document.identityJson}/>}
    {document.contents.map(content=><ContentView key={content.selector+content.sha256} clients={clients} sessionId={sessionId} kind={kind} sourceId={sourceId} resultId={document.resultId} content={content}/>)}
  </article>;
}
function SourceCoverage({text}: {text:string}) {
  let rows: Record<string,unknown>[]=[];
  try {const value:unknown=JSON.parse(text);if(Array.isArray(value))rows=value;}catch{return <p role="alert">출처 상태를 읽을 수 없습니다.</p>;}
  return <section><h3>출처별 상태 · 누락 포함</h3><ul className="read-result-list">{rows.map((row,index)=><li key={String(row.entry_key??index)}><strong>{String(row.entry_key??"확인되지 않은 출처")}</strong> · {resultOutcomeCopy(row.state)}{typeof row.safe_failure_code==="string"&&row.safe_failure_code?` · ${resultFieldValueCopy("safe_failure_code",row.safe_failure_code)}`:""}<StructuredDetails label="출처 상세" text={JSON.stringify(row)}/></li>)}</ul></section>;
}

export function ResultReader({clients,sessionId,selectedResultId,onSelectResult}: {clients:ReadClients;sessionId:string;selectedResultId?:string | undefined;onSelectResult?:(resultId:string)=>void}) {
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
  useEffect(()=>{
    if(!selectedResultId)return;
    const found=items.find(item=>item.resultId===selectedResultId);
    if(found&&selectedPublication?.resultId!==found.resultId)setSelectedPublication(found);
  },[selectedResultId,items]);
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
  function choosePublication(item: SpecialistResult) {
    setSelectedPublication(item);
    onSelectResult?.(item.resultId);
  }
  return <section className="read-results" aria-label="Specialist 결과">
    <h2>Specialist 결과</h2>
    <button type="button" disabled={busy} onClick={()=>void list(false)}>목록 새로 읽기</button>
    {availability&&<p role="status">{availabilityCopy(availability)}</p>}
    {availability==="available"&&!items.length&&<p>게시된 개별 결과가 없습니다.</p>}
    <ul>{items.map(item=><li key={item.resultId}><button type="button" disabled={busy} aria-pressed={selectedPublication?.resultId===item.resultId} onClick={()=>choosePublication(item)}>{item.role||"Specialist"} · 결과 {String(item.publicationOrder)}</button><small>{String(item.byteLength)} bytes · {item.sha256}</small></li>)}</ul>
    {cursor&&<button type="button" disabled={busy} onClick={()=>void list(true)}>개별 결과 더 읽기</button>}
    {selectedPublication&&<PublishedResultView key={selectedPublication.resultId} item={selectedPublication} clients={clients} sessionId={sessionId}/>}
    <details><summary>기존 그룹·병합 결과 열기</summary>
      <p>현재 공개 목록은 그룹·병합 ID를 자동으로 찾지 않습니다. Primary가 제공한 기존 참조를 사용해 주세요. Gul은 병합이나 합성을 실행하지 않습니다.</p>
      <label>기존 그룹 ID<input autoCapitalize="off" autoCorrect="off" spellCheck={false} value={groupID} maxLength={256} onChange={e=>setGroupID(e.target.value)}/></label><button type="button" disabled={busy||!groupID.trim()} onClick={()=>void openGroup()}>그룹 읽기</button>
      {group&&<section><h3 className="read-text">열린 그룹: {group.groupId}</h3><p>{availabilityCopy(group.availability)} · 리비전 {String(group.sourceRevision)}</p><code>{group.groupAssignmentDigest}</code>{group.assignmentJson&&<StructuredDetails label="그룹 배정 상세" text={group.assignmentJson}/>}<SourceCoverage text={JSON.stringify(coverage)}/>{group.nextPageCursor&&<><p>아직 읽지 않은 출처가 있습니다.</p><button type="button" disabled={busy} onClick={()=>void openGroup(true)}>그룹 출처 더 읽기</button></>}{groupResults.map(doc=><ResultView key={doc.resultId} document={doc} clients={clients} sessionId={sessionId} kind="group" sourceId={group.groupId}/>)}</section>}
      <label>기존 병합 산출물 ID<input autoCapitalize="off" autoCorrect="off" spellCheck={false} value={mergedID} maxLength={256} onChange={e=>setMergedID(e.target.value)}/></label><button type="button" disabled={busy||!mergedID.trim()} onClick={()=>void openMerged()}>기존 병합 원문 읽기</button>
      <p>Primary의 응답에만 본문으로 남은 병합 결과는 이 참조 조회로 읽을 수 없습니다.</p>
      {merged&&<section><h3 className="read-text">열린 산출물: {merged.id}</h3><p>{String(merged.length)} bytes · {merged.media}</p><code>{merged.hash}</code><p>병합 식별자 다이제스트와 그룹 연결은 확인되지 않았습니다.</p>{merged.checked?<MergedBody text={merged.json}/>:<><p>일반 산출물입니다. 병합 스키마와 일치하지 않습니다. 원문 열기에서 전체 길이·SHA-256을 확인합니다.</p><ContentView key={`${merged.id}:${merged.hash}:${merged.length}:${merged.media}`} clients={clients} sessionId={sessionId} kind="merged" sourceId={merged.id} resultId="" content={{selector:"body",mediaType:merged.media,byteLength:merged.length,sha256:merged.hash,availability:"available"}}/></>}</section>}
    </details>
    {busy&&<p role="status">결과 읽는 중…</p>}
    {error&&<p role="alert">{error} 이전 화면은 마지막으로 읽은 기준이며 현재 상태를 보장하지 않습니다.</p>}
  </section>;
}
export function MergedBody({text}:{text:string}) {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    return <p role="alert">병합 결과를 표시할 수 없습니다.</p>;
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
    return <p role="alert">병합 결과를 표시할 수 없습니다.</p>;
  }
  const body = parsed as Record<string, unknown>;
  const algorithm = typeof body.algorithm === "string" ? body.algorithm : "";
  const coverage = Array.isArray(body.coverage) ? body.coverage : [];
  const rawGroups = Array.isArray(body.groups) ? body.groups : [];
  const groups = rawGroups.filter((g): g is Record<string, unknown> => Boolean(g && typeof g === "object" && !Array.isArray(g)));
  return <section><h3>검증된 병합 원문</h3><p>출처별 동일 주장 비교{algorithm ? ` · ${resultFieldValueCopy("algorithm", algorithm)}` : ""}</p><SourceCoverage text={JSON.stringify(coverage)}/>{groups.map((group, groupIndex) => {
    const findingKey = typeof group.finding_key === "string" && group.finding_key ? group.finding_key : `항목 ${groupIndex + 1}`;
    const conflict = Boolean(group.conflict);
    const variants = (Array.isArray(group.variants) ? group.variants : []).filter((v): v is Record<string, unknown> => Boolean(v && typeof v === "object" && !Array.isArray(v)));
    return <article key={`${findingKey}-${groupIndex}`} className="read-result"><h4>{findingKey} · {conflict ? "충돌 있음" : "단일 주장"}</h4>{variants.map((variant, index) => {
      const sourceKeys = Array.isArray(variant.source_entry_keys) ? variant.source_entry_keys.filter((k): k is string => typeof k === "string") : [];
      const finding = variant.finding && typeof variant.finding === "object" && !Array.isArray(variant.finding) ? variant.finding as Record<string, unknown> : {};
      const claim = typeof finding.claim === "string" ? finding.claim : "";
      return <section key={index}><p>출처: {sourceKeys.join(", ") || "없음"}</p>{claim && <p className="read-text">{claim}</p>}<StructuredDetails label="근거·신뢰도·제약" text={JSON.stringify(finding)}/></section>;
    })}</article>;
  })}<StructuredDetails label="병합 요약 정보" text={text}/></section>;
}
