import {useEffect, useRef, useState, type FormEvent} from "react";
import {useQuery, useQueryClient} from "@tanstack/react-query";
import {Code, ConnectError} from "@connectrpc/connect";
import qrcode from "qrcode-generator";
import {HostFileKind, SettingsHealthCode, type SettingsSnapshot, type SettingsServiceUpdateRequest, type WorkspaceDetails} from "../../api/generated/ts/gul/v2/gul_pb";
import type {ReadClients} from "./read-clients";
import {ko} from "./i18n/ko";
import {NotificationSettings} from "./notifications";
import {attentionBadge} from "./platform/pwa";
import {DiagnosticSettings} from "./diagnostic-copy";
import {ToolRegistry} from "./tool-registry";
import {toolsKey, useToolHealth} from "./tool-health";

export const settingsKey = ["settings"];
export const workspacesKey = ["workspaces"];
export function useSettings(clients: ReadClients) {
  return useQuery({queryKey: settingsKey, queryFn: ({signal}) => clients.settings.get({}, {signal}), retry: 0});
}
export function settingsError(error: unknown): string {
  switch (ConnectError.from(error).code) {
    case Code.Aborted: return "다른 곳에서 설정이 바뀌었습니다. 입력은 유지했습니다. 변경 내용을 확인하거나 최신 설정으로 되돌려 주세요.";
    case Code.FailedPrecondition: return "준비가 더 필요합니다. 열린 작업을 정리하거나 Mac의 Role·정책 설정을 확인해 주세요.";
    case Code.PermissionDenied: return "이 작업은 Mac의 Gul 데스크톱에서만 할 수 있습니다.";
    case Code.Canceled: return "선택을 취소했습니다.";
    case Code.InvalidArgument: return "선택한 설정을 확인해 주세요.";
    default: return "설정을 확인할 수 없습니다. 연결을 확인한 뒤 다시 시도해 주세요.";
  }
}
export const settingsHealthCopy: Record<SettingsHealthCode, string> = {
  [SettingsHealthCode.UNSPECIFIED]: "상태를 아직 확인하지 못했습니다.",
  [SettingsHealthCode.READY]: "기본 설정을 확인했습니다. 새 세션에서 Workspace를 다시 검증합니다.",
  [SettingsHealthCode.OFFLINE]: "Dolgorae에 연결되지 않았습니다. 저장된 설정은 확인할 수 있습니다.",
  [SettingsHealthCode.SETUP_REQUIRED]: "Mac에서 Profile과 Markdown Role·정책 준비를 마쳐 주세요.",
  [SettingsHealthCode.RESTART_REQUIRED]: "저장한 호스트 설정을 적용하려면 Gul을 닫았다가 다시 열어 주세요.",
  [SettingsHealthCode.PROVIDER_MISSING]: "Dolgorae 실행 파일을 찾을 수 없습니다. Mac에서 다시 선택해 주세요.",
  [SettingsHealthCode.DISABLED]: ko.dolgoraeDisabled,
  [SettingsHealthCode.INCOMPATIBLE]: "현재 Dolgorae가 Gul의 계약과 맞지 않습니다. Mac에서 실행 파일을 확인해 주세요.",
};

export function sessionQueriesEnabled(record: SettingsSnapshot | undefined): boolean {
  const code = record?.health?.code;
  return code !== undefined && code !== SettingsHealthCode.UNSPECIFIED && code !== SettingsHealthCode.DISABLED;
}

export function safeConnectionURL(value: string): string | undefined {
  try {
    const u = new URL(value);
    if (value.length > 300 || u.protocol !== "https:" || u.username || u.password || u.search || u.hash || u.pathname !== "/") return undefined;
    return u.href;
  } catch { return undefined; }
}
export function ConnectionGuide({url}: {url: string}) {
  const safe = safeConnectionURL(url);
  if (!safe) return <p>이 Mac에서는 원격 연결 주소 없이 사용할 수 있습니다. 다른 기기에서 연결하려면 Mac에서 Tailnet 주소와 원격 접속을 준비해 주세요. 네트워크 공개 설정은 자동으로 바꾸지 않습니다.</p>;
  const qr = qrcode(0, "M"); qr.addData(safe, "Byte"); qr.make();
  const size = qr.getModuleCount();
  let path = "";
  for (let row = 0; row < size; row++) for (let col = 0; col < size; col++) if (qr.isDark(row, col)) path += `M${col + 4} ${row + 4}h1v1h-1z`;
  return <section id="settings-connection" className="read-connection-guide">
    <h2>다른 기기에서 연결</h2>
    <p>같은 Tailnet에 연결한 브라우저에서 이 주소를 열어 주세요. 주소 설정은 연결 성공을 뜻하지 않습니다.</p>
    <a href={safe} rel="noreferrer">{safe}</a>
    <svg role="img" aria-label="Gul 연결 주소 QR 코드" viewBox={`0 0 ${size + 8} ${size + 8}`} width="192" height="192" shapeRendering="crispEdges"><rect width={size + 8} height={size + 8} fill="white" /><path d={path} fill="black" /></svg>
    <p>비밀번호와 인증 정보는 QR에 포함되지 않습니다. 휴대전화에서는 Safari에서 연 뒤 홈 화면에 추가할 수 있습니다.</p>
  </section>;
}

export type ThemePreference = "system" | "light" | "dark";
export function normalizeTheme(value: string | undefined): ThemePreference {
  return value === "light" || value === "dark" ? value : "system";
}

type Patch = Partial<Pick<SettingsServiceUpdateRequest, "profile" | "model" | "effort" | "role" | "policy" | "enterToSend" | "theme" | "tailnetHost" | "port" | "dolgoraeEnabled" | "dolgoraeAutoStart" | "haeryongRemoteAiEnabled">>;
export type DefaultDraft = {profile: string; model: string; effort: string; role: string; policy: string; enterToSend: boolean; theme: ThemePreference};

function defaultValues(record: SettingsSnapshot): DefaultDraft {
  return {
    profile: record.resolvedDefaults?.profile || record.defaults?.profile || "",
    model: record.resolvedDefaults?.model || record.defaults?.model || "",
    effort: record.resolvedDefaults?.effort || record.defaults?.effort || "",
    role: record.defaults?.role ?? "",
    policy: record.defaults?.policy ?? "",
    enterToSend: record.defaults?.enterToSend ?? false,
    theme: normalizeTheme(record.defaults?.theme),
  };
}

export function buildDefaultSettingsPatch(draft: DefaultDraft, initial: DefaultDraft, desktop: boolean): Patch {
  const patch = Object.fromEntries(
    Object.entries(draft).filter(([key, value]) => value !== initial[key as keyof DefaultDraft]),
  ) as Patch;
  if (!desktop) {delete patch.role; delete patch.policy;}
  return patch;
}

export function canSaveDefaultSettings(draft: DefaultDraft, initial: DefaultDraft, options: {desktop: boolean; profilesStale: boolean; effortRequired?: boolean}): boolean {
  const patch = buildDefaultSettingsPatch(draft, initial, options.desktop);
  if (!Object.keys(patch).length) return false;
  const providerChanged = patch.profile !== undefined || patch.model !== undefined || patch.effort !== undefined;
  const requireEffort = options.effortRequired ?? true;
  if (providerChanged && (!draft.profile || !draft.model || (requireEffort && !draft.effort) || options.profilesStale)) return false;
  return true;
}

function DefaultSettings({record, clients, disabled, save}: {record: SettingsSnapshot; clients: ReadClients; disabled: boolean; save: (revision: bigint, patch: Patch) => Promise<SettingsSnapshot | undefined>}) {
  const [draft, setDraft] = useState<DefaultDraft>(() => defaultValues(record));
  const initialDraft = useRef<DefaultDraft>({...draft});
  const [base, setBase] = useState(record.revision);
  const [dirty, setDirty] = useState(false);
  const dolgoraeEnabled = sessionQueriesEnabled(record);
  const profiles = useQuery({queryKey: ["settings-profiles"], queryFn: ({signal}) => clients.settings.listProfiles({}, {signal}), enabled: dolgoraeEnabled, retry: 0});
  const availableProfiles = dolgoraeEnabled ? profiles.data?.profiles : undefined;
  function reset() {const next = defaultValues(record);setDraft(next);initialDraft.current = next;setBase(record.revision);setDirty(false);}
  useEffect(() => {if (!dirty) reset();}, [record.revision]);
  const profile = availableProfiles?.find(p => p.name === draft.profile);
  const model = profile?.models.find(m => m.modelId === draft.model);
  const effortRequired = (model?.efforts.length ?? 0) > 0;
  const canSave = !disabled && canSaveDefaultSettings(draft, initialDraft.current, {desktop: record.desktop, profilesStale: Boolean(profiles.data?.stale), effortRequired});
  async function submit(event: FormEvent) {
    event.preventDefault();
    const patch = buildDefaultSettingsPatch(draft, initialDraft.current, record.desktop);
    if (!Object.keys(patch).length) {setDirty(false);return;}
    const result = await save(base, patch);
    if (result) {initialDraft.current = {...draft};setDirty(false); setBase(result.revision);}
  }
  return <form id="settings-defaults" className="read-form-card" aria-label="새 세션 기본 설정" onSubmit={event => void submit(event)}>
    <h2>새 세션 기본 설정</h2>
    <p>기본값 변경은 이미 요청한 작업이나 복구할 입력을 바꾸지 않습니다.</p>
    <p>저장된 기본값: {[record.defaults?.profile, record.defaults?.model, record.defaults?.effort].filter(Boolean).join(" · ") || "아직 없습니다."}</p>
    {dolgoraeEnabled && profiles.isError && <p role="alert">Profile을 확인하지 못했습니다. <button type="button" onClick={() => void profiles.refetch()}>다시 확인</button></p>}
    {dolgoraeEnabled && profiles.data?.stale && <p role="status">이전 연결에서 확인한 목록입니다. 새 Profile·모델 선택은 연결을 다시 확인한 뒤 저장할 수 있습니다.</p>}
    {base !== record.revision && dirty && <p role="alert">최신 설정이 바뀌었습니다. 입력을 유지하고 있습니다. <button type="button" onClick={reset}>입력 버리고 최신 설정 불러오기</button></p>}
    <label className="read-field">Profile<select value={draft.profile} disabled={disabled} onChange={e => {
      const p = availableProfiles?.find(p => p.name === e.target.value);
      const m = p?.models.find(m => m.isDefault);
      setDraft({...draft, profile: e.target.value, model: m?.modelId ?? "", effort: m?.efforts.includes("medium") ? "medium" : ""}); setDirty(true);
    }}><option value="">선택해 주세요</option>{draft.profile && !profile && <option value={draft.profile}>{draft.profile} (저장됨)</option>}{availableProfiles?.map(p => <option key={p.name} value={p.name}>{p.name}</option>)}</select></label>
    {profile && <p>{profile.name} {profile.runtimeVersion}{profile.runtimeUnverified ? " · 미검증 버전" : ""}</p>}
    <label className="read-field">모델<select value={draft.model} disabled={disabled} onChange={e => {const m = profile?.models.find(m => m.modelId === e.target.value);setDraft({...draft, model: e.target.value, effort: m?.efforts.includes(draft.effort) ? draft.effort : m?.efforts.includes("medium") ? "medium" : ""});setDirty(true);}}><option value="">선택해 주세요</option>{draft.model && !model && <option value={draft.model}>{draft.model} (저장됨)</option>}{profile?.models.map(m => <option key={m.modelId} value={m.modelId}>{m.modelId}{m.isDefault ? " (기본)" : ""}</option>)}</select></label>
    {(effortRequired || Boolean(draft.effort)) && <label className="read-field">추론 수준<select value={draft.effort} disabled={disabled || !effortRequired} onChange={e => {setDraft({...draft, effort: e.target.value});setDirty(true);}}><option value="">선택해 주세요</option>{draft.effort && !model?.efforts.includes(draft.effort) && <option value={draft.effort}>{draft.effort} (저장됨)</option>}{model?.efforts.map(e => <option key={e} value={e}>{e}</option>)}</select></label>}
    {record.desktop && <>
      <label className="read-field">Markdown Role<input value={draft.role} maxLength={128} disabled={disabled} onChange={e => {setDraft({...draft, role: e.target.value});setDirty(true);}} /></label>
      <label className="read-field">정책<input value={draft.policy} maxLength={128} disabled={disabled} onChange={e => {setDraft({...draft, policy: e.target.value});setDirty(true);}} /></label>
    </>}
    <label className="read-field">{ko.themeLabel}<select aria-label={ko.themeLabel} value={draft.theme} disabled={disabled} onChange={e => {setDraft({...draft, theme: normalizeTheme(e.target.value)});setDirty(true);}}>
      <option value="system">{ko.themeSystem}</option>
      <option value="light">{ko.themeLight}</option>
      <option value="dark">{ko.themeDark}</option>
    </select></label>
    <label className="read-checkbox"><input type="checkbox" checked={draft.enterToSend} disabled={disabled} onChange={e => {setDraft({...draft, enterToSend: e.target.checked});setDirty(true);}} />Enter로 보내기</label>
    <button type="submit" disabled={!canSave}>기본 설정 저장</button>
  </form>;
}

function WorkspaceBrowser({clients, disabled, registered}: {clients: ReadClients; disabled: boolean; registered: (work: () => Promise<unknown>) => void}) {
  const roots = useQuery({queryKey: ["workspace-roots"], queryFn: ({signal}) => clients.workspaces.listRoots({}, {signal}), retry: 0});
  const [selectedRoot, setRoot] = useState("");
  const [path, setPath] = useState(".");
  const root = selectedRoot || (roots.data?.roots.length === 1 ? roots.data.roots[0]!.rootId : "");
  const browse = useQuery({queryKey: ["workspace-browse", root, path], queryFn: ({signal}) => clients.workspaces.browse({rootId: root, relativePath: path}, {signal}), enabled: Boolean(root), retry: 0});
  return <div className="read-form-card" aria-label="허용된 폴더에서 Workspace 추가">
    <p>Mac에서 허용한 폴더 안에서 선택해 주세요.</p>
    {roots.isError && <p role="alert">허용된 폴더를 확인할 수 없습니다. <button type="button" onClick={() => void roots.refetch()}>다시 확인</button></p>}
    {roots.data && !roots.data.roots.length && <p>허용된 폴더가 없습니다. Mac의 Gul에서 폴더를 먼저 선택해 주세요.</p>}
    {roots.data && roots.data.roots.length > 1 && roots.data.roots.map(r => <button type="button" key={r.rootId} disabled={disabled} aria-pressed={root === r.rootId} onClick={() => {setRoot(r.rootId);setPath(".");}}>{r.label}</button>)}
    {root && <>
      <p>선택한 폴더: {roots.data?.roots.find(r => r.rootId === root)?.label}{path === "." ? "" : ` / ${path}`}</p>
      {path !== "." && <button type="button" disabled={disabled} onClick={() => setPath(path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : ".")}>상위 폴더</button>}
      {browse.isError && <p role="alert">폴더를 확인할 수 없습니다. <button type="button" onClick={() => void browse.refetch()}>다시 확인</button></p>}
      {browse.data?.directories.map(d => <button type="button" key={d.relativePath} disabled={disabled} onClick={() => setPath(d.relativePath)}>{d.name} 열기</button>)}
      <button type="button" disabled={disabled || browse.isPending || browse.isError} onClick={() => registered(() => clients.workspaces.register({rootId: root, relativePath: path}))}>이 폴더를 Workspace로 추가</button>
    </>}
  </div>;
}

function WorkspaceRow({w, disabled, update, remove}: {w: WorkspaceDetails; disabled: boolean; update: (patch: {workspaceId: string; displayName?: string; hidden?: boolean; favorite?: boolean}) => void; remove: () => void}) {
  const [name, setName] = useState(w.displayName);
  const previousName = useRef(w.displayName);
  useEffect(() => {if (name === previousName.current) setName(w.displayName);previousName.current = w.displayName;}, [w.displayName]);
  const [confirm, setConfirm] = useState(false);
  return <article className="read-form-card">
    <h3>{w.displayName}{w.hidden ? " (숨김)" : ""}</h3>
    <form onSubmit={e => {e.preventDefault();update({workspaceId: w.workspaceId, displayName: name.trim()});}}><label className="read-field">이름<input value={name} maxLength={120} disabled={disabled} onChange={e => setName(e.target.value)} /></label><button disabled={disabled || !name.trim() || name.trim() === w.displayName}>이름 저장</button></form>
    <button type="button" disabled={disabled} onClick={() => update({workspaceId: w.workspaceId, hidden: !w.hidden})}>{w.hidden ? "다시 표시" : "숨기기"}</button>
    <button type="button" disabled={disabled} onClick={() => update({workspaceId: w.workspaceId, favorite: !w.favorite})}>{w.favorite ? "즐겨찾기 해제" : "즐겨찾기"}</button>
    {!confirm ? <button type="button" disabled={disabled} onClick={() => setConfirm(true)}>Workspace 제거</button> : <div role="group" aria-label="Workspace 제거 확인"><p>Gul의 표시와 닫힌 세션 기록만 제거합니다. 원본 폴더는 지우지 않습니다. 진행 중이거나 결과가 불확실한 작업이 있으면 제거할 수 없습니다.</p><button type="button" disabled={disabled} onClick={remove}>제거 확인</button><button type="button" onClick={() => setConfirm(false)}>취소</button></div>}
  </article>;
}

export function SettingsPanel({clients, wizard = false, section, onSignOut}: {clients: ReadClients; wizard?: boolean; section?: string | undefined; onSignOut?: () => Promise<void>}) {
  const query = useQueryClient();
  const settings = useSettings(clients);
  const tools = useToolHealth(clients);
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: 0});
  const pending = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const errorRef = useRef<HTMLParagraphElement>(null);
  useEffect(() => {if (error) errorRef.current?.scrollIntoView({block: "nearest"});}, [error]);
  useEffect(() => {
    if (!section || !settings.data) return;
    document.getElementById(`settings-${section}`)?.scrollIntoView({block: "start"});
  }, [section, settings.dataUpdatedAt]);
  const [adding, setAdding] = useState(() => new URLSearchParams(location.search).has("addWorkspace"));
  const [tailnet, setTailnet] = useState("");
  async function refresh() {await Promise.all([query.invalidateQueries({queryKey: settingsKey}), query.invalidateQueries({queryKey: toolsKey}), query.invalidateQueries({queryKey: workspacesKey}), query.invalidateQueries({queryKey: ["workspace-roots"]}), query.invalidateQueries({queryKey: ["creation-workspaces"]})]);}
  async function run<T,>(work: () => Promise<T>, refusal?: string): Promise<T | undefined> {
    if (pending.current) return undefined;
    pending.current = true;setBusy(true);setError("");setNotice("");
    try {const result = await work();await refresh();return result;}
    catch (error) {setError(refusal && ConnectError.from(error).code === Code.FailedPrecondition ? refusal : settingsError(error));void settings.refetch();return undefined;}
    finally {pending.current = false;setBusy(false);}
  }
  async function save(revision: bigint, patch: Patch) {
    return run(async () => {const record = await clients.settings.update({expectedRevision: revision, ...patch});query.setQueryData(settingsKey, record);setNotice("설정을 저장했습니다.");return record;});
  }
  async function signOut() {
    if (!onSignOut || pending.current) return;
    pending.current = true; setBusy(true); setError("");
    try {await onSignOut();await attentionBadge(false, true);}
    catch (error) {setError(settingsError(error));}
    finally {pending.current = false; setBusy(false);}
  }
  if (settings.isPending) return <section className="read-list"><h1>{wizard ? "Gul 초기 설정" : "설정"}</h1><p role="status">설정을 불러오는 중입니다.</p></section>;
  if (settings.isError || !settings.data) return <section className="read-list"><h1>설정</h1><p role="alert">저장된 설정을 확인할 수 없습니다.</p><button type="button" onClick={() => void settings.refetch()}>다시 확인</button></section>;
  const record = settings.data;
  const visibleWorkspace = workspaces.data?.workspaces.some(w => !w.hidden);
  const enabledNonDolgoraeTool = tools.data?.tools.some(row => row.toolId !== "dolgorae" && row.registration?.enabled);
  const providerDisabled = record.health?.code === SettingsHealthCode.DISABLED;
  return <section className="read-list">
    <h1>{wizard ? "Gul 초기 설정" : "설정"}</h1>
    {wizard && <><p>비밀번호 설정 후 이 Mac에서 준비를 마쳐 주세요. 창을 닫아도 저장한 설정과 Workspace는 남습니다.</p><ol className="read-setup-steps"><li>비밀번호 설정</li><li>Workspace 또는 도구 등록</li><li>Dolgorae 설정 (선택)</li><li>원격 연결 준비 (선택)</li></ol></>}
    {error && <p ref={errorRef} role="alert" className="read-error">{error}</p>}
    {notice && <p role="status">{notice}</p>}
    <section id="settings-status" className="read-form-card"><h2>상태</h2><p role="status">{settingsHealthCopy[record.health?.code ?? SettingsHealthCode.UNSPECIFIED]}</p>
      {record.health?.providerVersion && <p>Dolgorae 버전: {record.health.providerVersion}</p>}
      <button type="button" disabled={busy || providerDisabled} onClick={() => void run(async () => {await clients.settings.retryProvider({});await query.invalidateQueries({queryKey: ["settings-profiles"]});})}>연결 상태 다시 확인</button>
    </section>
    {record.desktop ? <section id="settings-host" className="read-form-card"><h2>Mac 호스트</h2>
      <label className="read-checkbox"><input type="checkbox" role="switch" checked={record.effectiveHost?.dolgoraeEnabled ?? true} disabled={busy} onChange={e => void save(record.revision, {dolgoraeEnabled: e.target.checked})} />Dolgorae 사용</label>
      <label className="read-checkbox"><input type="checkbox" role="switch" checked={record.effectiveHost?.dolgoraeAutoStart ?? true} disabled={busy} onChange={e => void save(record.revision, {dolgoraeAutoStart: e.target.checked})} />Dolgorae 자동 시작</label>
      <p>실행 중인 파일: {record.effectiveHost?.dolgoraeExecutable || "PATH에서 찾기"}</p>
      {record.savedHost?.haeryongRemoteAiEnabled !== undefined && <label className="read-checkbox"><input type="checkbox" role="switch" checked={record.savedHost.haeryongRemoteAiEnabled} disabled={busy} onChange={e => void save(record.revision, {haeryongRemoteAiEnabled: e.target.checked})} />원격 Haeryong AI 사용 허용</label>}
      <p>Dolgorae v2 소켓: {record.effectiveHost?.dolgoraeSocket || "~/.dolgorae/run/dolgorae.sock"}</p>
      <p>저장한 파일: {record.savedHost?.dolgoraeExecutable || "PATH에서 찾기"}</p>
      <p>저장한 포트: {record.savedHost?.port} · 사용 중인 포트: {record.effectiveHost?.port}</p>
      {record.flagOverrides.length > 0 && <p>실행 플래그가 우선 적용 중입니다: {record.flagOverrides.join(", ")}. 저장값은 플래그 없이 다시 실행하면 적용됩니다.</p>}
      {record.restartRequired && <p role="status">실행 파일·소켓·포트·연결 주소 변경은 재시작 후 적용됩니다. 열려 있는 작업을 확인한 뒤 Gul을 닫았다가 다시 열어 주세요.</p>}
      {!record.nativeFilePickerAvailable && <p>현재 백그라운드 호스트에서는 파일 선택 창을 열 수 없습니다. 파일을 바꾸려면 작업을 정리한 뒤 Gul 데스크톱 호스트로 다시 열어 주세요.</p>}
      <button type="button" disabled={busy || !record.nativeFilePickerAvailable} onClick={() => void run(() => clients.settings.chooseHostFile({kind: HostFileKind.EXECUTABLE, expectedRevision: record.revision}))}>Dolgorae 실행 파일 선택</button>
      <label className="read-field">Tailnet 주소 (예: my-mac.example.ts.net)<input value={tailnet} autoCapitalize="none" autoCorrect="off" maxLength={253} disabled={busy} placeholder={record.savedHost?.tailnetHost || "Mac의 Tailnet 주소"} onChange={e => setTailnet(e.target.value)} /></label>
      <button type="button" disabled={busy || !tailnet.trim()} onClick={() => void save(record.revision, {tailnetHost: tailnet.trim()})}>연결 주소 저장</button>
    </section> : <p>실행 파일·허용된 폴더·Role·정책은 Mac의 Gul에서 관리합니다.</p>}
    <section id="settings-workspaces"><h2>Workspace</h2>
      <button type="button" disabled={busy} onClick={() => setAdding(value => !value)}>{adding ? "폴더 선택 닫기" : "Workspace 추가"}</button>
      {record.desktop && <button type="button" disabled={busy || !workspaces.data?.nativePickerAvailable} onClick={() => void run(() => clients.workspaces.registerFromNativePicker({expectedRevision: record.revision}))}>Mac에서 폴더 선택</button>}
      {adding && <WorkspaceBrowser clients={clients} disabled={busy} registered={work => {void run(async () => {await work();setAdding(false);setNotice("Workspace를 추가했습니다.");});}} />}
      {workspaces.isError && <p role="alert">Workspace를 불러오지 못했습니다. <button type="button" onClick={() => void workspaces.refetch()}>다시 확인</button></p>}
      {workspaces.data?.workspaces.map(w => <WorkspaceRow key={w.workspaceId} w={w} disabled={busy} update={patch => void run(() => clients.workspaces.update(patch))} remove={() => void run(() => clients.workspaces.remove({workspaceId: w.workspaceId}), "진행 중이거나 결과가 불확실한 작업이 있어 Workspace를 제거하지 못했습니다.")} />)}
      {workspaces.data && !workspaces.data.workspaces.length && <p>아직 Workspace가 없습니다.</p>}
    </section>
    <ToolRegistry clients={clients} tools={tools} providerDisabled={providerDisabled} workspaces={workspaces.data?.workspaces ?? []} disabled={busy} settingsKey={settingsKey} />
    <DefaultSettings record={record} clients={clients} disabled={busy} save={save} />
    <div id="settings-notifications"><NotificationSettings clients={clients} desktop={record.desktop} dolgoraeEnabled={sessionQueriesEnabled(record)} /></div>
    <div id="settings-diagnostics"><DiagnosticSettings clients={clients} /></div>
    {record.desktop && <section id="settings-provisioning" className="read-form-card"><h2>Dolgorae v2 Markdown Role</h2>
      <p>Dolgorae v2는 별도 캡처 파일 없이 작업 폴더(<code>.dolgorae/roles/</code>)와 사용자 폴더(<code>~/.dolgorae/roles/</code>)의 Markdown Role을 직접 읽어 적용합니다. 상단 메뉴의 <strong>Role</strong> 탭에서 바로 탐색·작성할 수 있습니다.</p>
    </section>}
    {record.restartRequired && record.savedHost?.tailnetHost !== record.effectiveHost?.tailnetHost && <p>연결 주소를 저장했습니다. 재시작하면 적용됩니다. 아래 QR은 현재 사용 중인 주소입니다.</p>}
    {record.restartRequired && !record.connectionUrl ? <p>Gul을 다시 열면 저장한 연결 주소의 QR을 확인할 수 있습니다.</p> : <ConnectionGuide url={record.connectionUrl} />}
    {wizard && record.desktop && <button type="button" className="read-primary-btn" disabled={busy || record.restartRequired || !(visibleWorkspace || enabledNonDolgoraeTool)} onClick={() => void run(() => clients.settings.completeSetup({expectedRevision: record.revision}))}>초기 설정 마치기</button>}
    <button type="button" disabled={busy || !onSignOut} onClick={() => void signOut()}>로그아웃</button>
  </section>;
}
