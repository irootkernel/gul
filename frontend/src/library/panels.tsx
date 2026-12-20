import {useEffect, useLayoutEffect, useRef, useState, type FormEvent} from "react";
import {AuthFailure} from "../auth-client";
import {ErrorCard, type ObservedErrorMetadata} from "../components/error-card";
import {useImeSubmitGuard} from "../ime-submit";
import {libraryConsoleCopy as copy} from "../i18n/ko";
import {consolePage, k2Id} from "../read-router";
import type {LibraryRequest} from "../platform/library-transport";
import {
  createLibraryPanelClient, LibraryReadError, type ConsoleClient, type LibraryPanelCapabilities,
  type LibraryPanelClient, type NativeProgress, type PanelImpact, type Retention,
} from "./client";
import {ImpactText} from "./impact";
import type {LibraryRefresh} from "./notes";

type Intent = {kind: "trash" | "purge"; id: string} | {kind: "note"; id: string} | {kind: "config"};
type Preview = {kind: "note"; reference: string; body: string} | {kind: "impact"; data: PanelImpact};
type Projects = {items: {project_id: string; name: string}[]; next_cursor: string | null};
type Files = {items: {path: string; kind: string}[]; next_cursor: string | null};
type Trash = {items: {document_id: string; title: string}[]; next_cursor: string | null};

const labels = {
  trash: {preview: "휴지통 이동 영향 확인", apply: "이 계획으로 휴지통 이동"},
  purge: {preview: "영구 삭제 영향 확인", apply: "이 계획으로 영구 삭제"},
  note: {preview: "노트 삭제 확인", apply: "노트 삭제 확인"},
  config: {preview: "변경 영향 보기", apply: "이 계획으로 변경 적용"},
};

export function useLibraryPanel(request: LibraryRequest, workspace: string, readerKey: string) {
  const [panel,setPanel] = useState<{client:LibraryPanelClient; caps:LibraryPanelCapabilities}>();
  const [note,setNote] = useState<{id:string; readerKey:string}>();
  useLayoutEffect(() => setNote(undefined), [readerKey]);
  useEffect(() => {
    const controller = new AbortController();
    const client = createLibraryPanelClient(request, workspace, controller.signal);
    setPanel(undefined);
    void client.call("GetBootstrap", {}).then(caps => {
      if (!controller.signal.aborted) setPanel({client,caps});
    }).catch(() => {});
    return () => controller.abort();
  },[request,workspace]);
  return {panel, note: note?.readerKey === readerKey ? note : undefined,
    deleteNote: (id:string) => setNote({id,readerKey}),
    clearNote: () => setNote(undefined)};
}

function errorCopy(error: unknown, intent?: Intent) {
  if (!(error instanceof LibraryReadError)) return "Haeryong 요청을 완료할 수 없습니다.";
  switch (error.code) {
    case "STALE_PLAN":
    case "PRECONDITION_FAILED":
    case "PRECONDITION_REQUIRED":
      return intent?.kind === "note" ? "노트가 변경되었습니다. 다시 확인해 주세요." : "변경된 상태를 읽고 새 계획을 확인해 주세요.";
    case "OUTCOME_UNKNOWN": return "요청 결과를 확인해 주세요.";
    case "OPERATION_CONFLICT": return "이 요청의 결과를 먼저 확인해 주세요.";
    case "FILE_EXISTS": return "같은 이름의 파일이 있습니다. 다른 이름을 선택해 주세요.";
    case "EMPTY_DIRECTORY": return "비어 있는 폴더는 가져올 수 없습니다.";
    case "FILE_INTEGRITY": return "파일 내용을 확인할 수 없어 저장을 중단했습니다.";
    case "TRANSFER_INTERRUPTED": return "전송이 중단되었습니다.";
    default: return error.state === "busy" ? "요청이 많습니다. 잠시 후 다시 시도해 주세요." : "Haeryong 요청을 완료할 수 없습니다.";
  }
}

export function LibraryPanels({panel, client, reader, note, desktop, register, stepUp, changed, onNoteCleared}: {
  panel: {client: LibraryPanelClient; caps: LibraryPanelCapabilities}; client: ConsoleClient;
  reader?: {document: string; version: string} | undefined; note?: {id:string} | undefined; desktop: boolean;
  register: LibraryRefresh; stepUp?: ((password: string) => Promise<void>) | undefined; changed: (intent?: Intent) => void;
  onNoteCleared?: (() => void) | undefined;
}) {
  const {client: api,caps} = panel;
  const [intent,setIntent] = useState<Intent>();
  const [preview,setPreview] = useState<Preview>();
  const [expanded,setExpanded] = useState<"trash"|"config"|"import"|"save">();
  const [trash,setTrash] = useState<Trash>();
  const [config,setConfig] = useState<{config_revision: number; retention: Retention}>();
  const [retention,setRetention] = useState<Retention>();
  const [projects,setProjects] = useState<Projects>();
  const [files,setFiles] = useState<Files>();
  const [transfer,setTransfer] = useState<NativeProgress>();
  const [transferring,setTransferring] = useState(false);
  const [outcome,setOutcome] = useState(false);
  const [grant,setGrant] = useState<"required"|"verified">();
  const [status,setStatus] = useState("");
  const [error,setErrorState] = useState<{message: string; meta?: ObservedErrorMetadata | undefined}>();
  const setError = (value: string, meta?: ObservedErrorMetadata) => setErrorState(value ? {message: value, ...(meta ? {meta} : {})} : undefined);
  const [busy,setBusy] = useState(false);
  const pending = useRef(false);
  const lifetime = useRef<AbortController>(undefined);
  const password = useRef<HTMLInputElement>(null);
  const ime = useImeSubmitGuard();

  useLayoutEffect(() => {
    const scope = new AbortController();
    lifetime.current = scope;
    return () => scope.abort();
  }, []);

  function select(next: Intent | undefined) {
    if (!next && intent?.kind === "note") onNoteCleared?.();
    setIntent(next); setPreview(undefined); setOutcome(false); setGrant(undefined); setError(""); setStatus("");
  }
  useEffect(() => {
    if (note && caps.note_delete) {
      const next = {kind:"note",id:note.id} as const;
      select(next);
      void previewIntent(next);
    }
  },[note,caps.note_delete,api]);

  async function loadTrash(cursor?: string) {
    const result = await api.call("GetTrash",cursor ? {cursor} : {});
    setTrash(previous => ({...result,items:cursor ? [...previous?.items ?? [],...result.items] : result.items}));
  }
  useEffect(() => register(async () => {
    if (expanded === "trash") await loadTrash().catch(failure => setError("휴지통을 불러오지 못했습니다.", failure instanceof LibraryReadError ? failure.metadata : undefined));
  }),[register, expanded, api]);

  async function operation(run: (scope: AbortSignal) => Promise<void>, committing = false) {
    const scope = lifetime.current?.signal;
    if (!scope || scope.aborted || pending.current) return;
    pending.current = true; setBusy(true); setError("");
    try { await run(scope); }
    catch (failure) {
      if (scope.aborted) return;
      if (failure instanceof LibraryReadError && failure.code === "STEP_UP_REQUIRED") {
        setGrant("required");
      } else {
        const code = failure instanceof LibraryReadError ? failure.code : "";
        if (committing && (code === "OUTCOME_UNKNOWN" || code === "OPERATION_CONFLICT" ||
          !(failure instanceof LibraryReadError) || failure.status >= 500)) setOutcome(true);
        if (["STALE_PLAN", "PRECONDITION_FAILED", "PRECONDITION_REQUIRED"].includes(code)) {
          setPreview(undefined);
          if (intent?.kind === "config") void api.call("GetConfiguration",{}).then(setConfig).catch(() => {});
          changed();
        }
        setError(errorCopy(failure,intent), failure instanceof LibraryReadError ? failure.metadata : undefined);
      }
    } finally { pending.current = false; if (!scope.aborted) setBusy(false); }
  }

  async function verify(event: FormEvent) {
    event.preventDefault();
    if (!stepUp || !password.current || ime.blocksSubmit()) return;
    const secret = password.current.value;
    password.current.value = "";
    await operation(async () => {
      try { await stepUp(secret); setGrant("verified"); }
      catch (failure) {
        setError(failure instanceof AuthFailure && failure.kind === "credentials" ? "비밀번호가 일치하지 않습니다." :
          failure instanceof AuthFailure && failure.kind === "rate-limit" ? "잠시 후 다시 시도해 주세요." : "비밀번호를 확인할 수 없습니다.",
          failure instanceof AuthFailure ? failure.metadata : undefined);
      }
    });
  }

  function previewIntent(next: Intent) {
    return operation(async scope => {
      if (next.kind === "note") {
        const result = await api.call("NoteDeletePreview",{annotation_id:next.id},scope);
        if (!scope.aborted) setPreview({kind:"note",...result});
      } else if (next.kind === "config" && config && retention) {
        const result = await api.call("ConfigurationPlan",{config_revision:config.config_revision,retention,confirmed:false},scope);
        if (!scope.aborted) setPreview({kind:"impact",data:result});
      } else if (next.kind === "trash" || next.kind === "purge") {
        const result = await api.call("LifecyclePlan",{document_id:next.id,operation:next.kind},scope);
        if (!scope.aborted) setPreview({kind:"impact",data:result});
      }
    });
  }

  const reference = preview && (preview.kind === "note" ? preview.reference : preview.data.reference);
  function commit() {
    if (!reference || !intent) return;
    return operation(async scope => {
      const input = {reference,confirmed:true} as const;
      if (intent.kind === "note") await api.call("DeleteNote",input,scope);
      else if (intent.kind === "config") {
        await api.call("ConfigurationCommit",input,scope);
        const current = await api.call("GetConfiguration",{},scope);
        if (scope.aborted) return;
        setConfig(current); setRetention(current.retention);
      } else {
        const result = await api.call("LifecycleCommit",input,scope);
        if (scope.aborted) return;
        if (result.job_id) {
          setOutcome(true); setStatus("영구 삭제 진행 중");
          return;
        }
      }
      if (scope.aborted) return;
      select(undefined); setStatus("변경 사항을 적용했습니다.");
      if (expanded === "trash") await loadTrash();
      if (!scope.aborted) changed(intent);
    },true);
  }

  function checkOutcome() {
    if (!reference || !intent) return;
    return operation(async scope => {
      const result = intent.kind === "config" ? await api.call("GetConfigurationOutcome",{reference},scope) : await api.call("GetMutationOutcome",{reference},scope);
      if (scope.aborted) return;
      const progress = result.job?.result;
      if (intent.kind === "purge" && result.state === "completed" && result.job?.state === "paused" &&
        progress?.stage === "gc" && progress.reason === "protected" && progress.metadata_removed === true) {
        select(undefined); setStatus(copy.purgeProtected);
        await loadTrash();
        return;
      }
      if (result.state === "completed" && (!result.job || result.job.state === "completed")) {
        if (intent.kind === "config") {
          const current = await api.call("GetConfiguration",{},scope);
          if (scope.aborted) return;
          setConfig(current); setRetention(current.retention);
        }
        select(undefined); setStatus("변경 사항을 확인했습니다.");
        if (expanded === "trash") await loadTrash();
        if (!scope.aborted) changed(intent);
      } else if (result.state === "failed" || result.job?.state === "failed" || result.job?.state === "cancelled") {
        select(undefined);
        setError("Haeryong에서 작업을 완료하지 못했습니다.");
      } else setStatus(intent.kind === "purge" ? "영구 삭제 진행 중" : "Haeryong에서 결과를 확인하는 중입니다.");
    });
  }

  function impactPage() {
    if (preview?.kind !== "impact" || !preview.data.next_cursor) return;
    const current = preview.data, cursor = preview.data.next_cursor;
    return operation(async scope => {
      const result = await api.call("GetLifecycleImpactPage",{reference:current.reference,cursor},scope);
      if (scope.aborted) return;
      setPreview({kind:"impact",data:{...current, items:[...current.items ?? [],...result.items ?? []],
        next_cursor:result.next_cursor ?? null}});
    });
  }

  function openPanel(area: NonNullable<typeof expanded>) {
    select(undefined);
    setExpanded(area);
    return operation(async () => {
      if (area === "trash") await loadTrash();
      else if (area === "config") {
        const current = await api.call("GetConfiguration",{});
        setConfig(current); setRetention(current.retention);
        setIntent({kind:"config"});
      } else if (area === "import") {
        const page = await client.read<Projects>("/projects");
        setProjects(page);
      } else if (reader) setFiles(await client.read<Files>("/versions/"+reader.version+"/files"));
    });
  }

  function transferFile(request: {type:"import"; project_id:string; title:string} | {type:"save"; path:string}) {
    if (transferring || busy) return;
    setTransferring(true); setError(""); setTransfer(undefined);
    void operation(async () => {
      try {
        const result = request.type === "import" ? await api.transfer("NativeImport",{
          project_id:request.project_id,title:request.title,
        },setTransfer) : reader && await api.transfer("NativeSave",{
          document_id:reader.document,version_id:reader.version,path:request.path,
        },setTransfer);
        if (result?.phase === "error") throw new LibraryReadError("unavailable",result.code);
        if (result?.phase === "imported") changed();
      } finally { setTransferring(false); }
    });
  }

  function importFolder(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const project_id = String(form.get("project") ?? ""), title = String(form.get("title") ?? "").trim();
    if (k2Id(project_id) && title) transferFile({type:"import",project_id,title});
  }

  const retentionFields = [["trash","휴지통 보관 기간"],["backups","백업 보관 기간"],["completed_job_detail","완료 작업 보관 기간"],
    ["diagnostic_data","진단 데이터 보관 기간"]] as const;
  return <section className="library-panel" onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}>
    <div className="library-panel-actions">
      {caps.lifecycle && reader && <button type="button" disabled={busy} onClick={() => {
        const next = {kind:"trash",id:reader.document} as const;
        select(next); void previewIntent(next);
      }}>휴지통으로 이동</button>}
      {caps.lifecycle && <button type="button" disabled={busy} onClick={() => void openPanel("trash")}>휴지통</button>}
      {desktop && caps.admin_config && <button type="button" disabled={busy} onClick={() => void openPanel("config")}>Haeryong 설정</button>}
      {desktop && caps.native_import && <button type="button" disabled={busy} onClick={() => void openPanel("import")}>폴더 가져오기</button>}
      {desktop && caps.native_save && reader && <button type="button" disabled={busy} onClick={() => void openPanel("save")}>파일 저장…</button>}
    </div>
    {expanded === "trash" && trash && <section><h2>휴지통</h2><ul>
      {trash.items.map(row => <li key={row.document_id}>{row.title} {caps.purge &&
        <button type="button" disabled={busy} onClick={() => {
          const next = {kind:"purge",id:row.document_id} as const;
          select(next); void previewIntent(next);
        }}>영구 삭제</button>}</li>)}</ul>
      {trash.next_cursor && <button type="button" disabled={busy} onClick={() => void operation(() => loadTrash(trash.next_cursor ?? undefined))}>{copy.more}</button>}
    </section>}
    {desktop && expanded === "config" && retention && <section>
      <h2>Haeryong 설정</h2>
      <fieldset disabled={busy || outcome}>
        {retentionFields.map(([key,label]) => <label key={key}>{label}<input value={retention[key]} maxLength={32}
          onChange={event => {setRetention({...retention,[key]:event.target.value});setPreview(undefined);}} /></label>)}
        <label className="read-checkbox"><input type="checkbox" checked={retention.auto_purge_enabled}
          onChange={event => {setRetention({...retention,auto_purge_enabled:event.target.checked});setPreview(undefined);}}/>자동 영구 삭제</label>
      </fieldset>
    </section>}
    {desktop && expanded === "import" && projects && <form onSubmit={importFolder}>
      <label>프로젝트<select name="project" required>{projects.items.map(project =>
        <option key={project.project_id} value={project.project_id}>{project.name}</option>)}</select></label>
      <label>표시 제목<input name="title" maxLength={256} required /></label>
      <button type="submit" disabled={busy}>폴더 선택…</button>
      {projects.next_cursor && <button type="button" disabled={busy} onClick={() => void operation(async () => {
        const page = await client.read<Projects>("/projects?"+new URLSearchParams({cursor:projects.next_cursor ?? ""}));
        setProjects({...page,items:[...projects.items,...page.items]});
      })}>{copy.more}</button>}
    </form>}
    {desktop && expanded === "save" && reader && files && <section><h2>파일 저장</h2>
      <ul>{files.items.filter(file => file.kind === "file" && consolePage(file.path)).map(file => <li key={file.path}>
        <button type="button" disabled={busy} onClick={() => transferFile({type:"save",path:file.path})}>{file.path}</button>
      </li>)}</ul>
      {files.next_cursor && <button type="button" disabled={busy} onClick={() => void operation(async () => {
        const page = await client.read<Files>("/versions/"+reader.version+"/files?"+new URLSearchParams({cursor:files.next_cursor ?? ""}));
        setFiles({...page,items:[...files.items,...page.items]});
      })}>{copy.more}</button>}
    </section>}
    {transfer && <p role="status">{transferLabel(transfer.phase)}
      {transfer.accepted_bytes !== undefined && <span> {transfer.accepted_bytes} B</span>}</p>}
    {transferring && transfer && <button type="button" onClick={() => void api.call("CancelNativeTransfer",{reference:transfer.reference}).catch(failure => setError(errorCopy(failure), failure instanceof LibraryReadError ? failure.metadata : undefined))}>{copy.cancel}</button>}
    {intent && <section aria-label={labels[intent.kind].preview}>
      {preview?.kind === "note" && <><h2>이 노트를 삭제할까요?</h2><p className="library-note-text">{preview.body}</p></>}
      {preview?.kind === "impact" && <><h2>{labels[intent.kind].preview}</h2>
        {preview.data.from_lifecycle && <p>{preview.data.from_lifecycle} → {preview.data.to_lifecycle}</p>}
        <ImpactText source={preview.data.impact_json}/>
        {preview.data.items && <ul>{preview.data.items.map(item => <li key={item.kind+":"+item.id}>{item.kind} · {item.id}</li>)}</ul>}
        {preview.data.next_cursor && <button type="button" disabled={busy || outcome} onClick={() => void impactPage()}>영향 목록 더 보기</button>}
      </>}
      {grant === "required" ? <form onSubmit={verify} aria-label="비밀번호 확인">
        <label>Gul 비밀번호를 다시 입력해 주세요.<input ref={password} type="password" required autoComplete="current-password"
          onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur}/></label>
        <button type="submit" disabled={busy || !stepUp} onClick={ime.explicitSubmit} onKeyDown={ime.onSubmitButtonKeyDown}>비밀번호 확인</button>
      </form> : outcome ? <button type="button" disabled={busy} onClick={() => void checkOutcome()}>
        {intent.kind === "note" ? "삭제 결과 확인" : intent.kind === "purge" ? "작업 보기" : "결과 확인"}</button> :
        preview ? <button type="button" disabled={busy} onClick={() => void commit()}>{labels[intent.kind].apply}</button> :
          <button type="button" disabled={busy} onClick={() => void previewIntent(intent)}>{labels[intent.kind].preview}</button>}
      <button type="button" disabled={busy} onClick={() => select(undefined)}>{copy.cancel}</button>
    </section>}
    {status && <p role="status">{status}</p>}
    {error && <ErrorCard message={error.message} error={error.meta} />}
  </section>;
}

function transferLabel(phase: string) {
  switch (phase) {
    case "selecting": return "파일 선택을 기다리는 중입니다.";
    case "scanning": return "폴더 확인 중";
    case "uploading": return "전송 중";
    case "importing": return "Haeryong에서 가져오는 중";
    case "saving": return "파일 저장 중";
    case "saved": return "파일을 저장했습니다.";
    case "imported": return "폴더를 가져왔습니다.";
    case "cancelled": return "전송을 취소했습니다.";
    case "cancel_requested": return "Haeryong에 작업 취소를 요청했습니다.";
    default: return "전송 상태를 확인해 주세요.";
  }
}
