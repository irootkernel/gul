import {useEffect, useRef, useState, type FormEvent} from "react";
import {useQuery, useQueryClient} from "@tanstack/react-query";
import {Code, ConnectError} from "@connectrpc/connect";
import qrcode from "qrcode-generator";
import {HostFileKind, SettingsHealthCode, DiagnosticHealth, type SettingsSnapshot, type SettingsServiceUpdateRequest, type WorkspaceDetails} from "../../api/generated/ts/gul/v2/gul_pb";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata, extractSettingsValidationDetail, type ObservedErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import {SubTabs} from "./components/sub-tabs";
import type {ReadClients} from "./read-clients";
import {ko, diagnosticHealthCopy, type DiagnosticHealthToken} from "./i18n/ko";
import {NotificationSettings} from "./notifications";
import {attentionBadge} from "./platform/pwa";
import {DiagnosticSettings, serveReasonCopy} from "./diagnostic-copy";
import {ToolRegistry} from "./tool-registry";
import {toolsKey, useToolHealth} from "./tool-health";

export const settingsKey = ["settings"];
export const workspacesKey = ["workspaces"];
export function useSettings(clients: ReadClients) {
  return useQuery({queryKey: settingsKey, queryFn: ({signal}) => clients.settings.get({}, {signal}), retry: 0});
}
export function settingsError(error: unknown): string {
  const detail = extractSettingsValidationDetail(error);
  if (detail) {
    switch (detail.code) {
      case "invalid_port": return "포트 번호는 1에서 65535 사이의 정수여야 합니다.";
      case "library_port_conflict": return "Library 뷰어 리스너 포트와 충돌합니다. 다른 포트 번호를 입력해 주세요.";
      case "reserved_port": return "개발 빌드에서는 프로덕션 예약 포트(17423, 17425)를 사용할 수 없습니다. 다른 포트 번호를 입력해 주세요.";
      case "invalid_tailnet_host": return "올바른 Tailnet 주소(예: my-mac.example.ts.net 또는 my-mac.example.ts.net:443)를 입력하거나 비워 두세요.";
      case "missing_expected_revision": return "설정 버전이 확인되지 않았습니다. 최신 설정을 다시 불러와 주세요.";
      case "invalid_host_file_kind": return "선택할 수 없는 파일 종류입니다.";
    }
  }
  switch (ConnectError.from(error).code) {
    case Code.Aborted: return "다른 곳에서 설정이 바뀌었습니다. 입력은 유지했습니다. 변경 내용을 확인하거나 최신 설정으로 되돌려 주세요.";
    case Code.FailedPrecondition: return "준비가 더 필요합니다. 열린 작업을 정리하거나 Mac의 Role·정책 설정을 확인해 주세요.";
    case Code.PermissionDenied: return "이 작업은 Mac의 Gul 데스크톱에서만 할 수 있습니다.";
    case Code.Canceled: return "선택을 취소했습니다.";
    case Code.InvalidArgument: return "입력한 설정 값을 확인해 주세요.";
    default: return "설정을 확인할 수 없습니다. 연결을 확인한 뒤 다시 시도해 주세요.";
  }
}

const serveHealthToken: Record<DiagnosticHealth, DiagnosticHealthToken> = {
  [DiagnosticHealth.UNSPECIFIED]: "unknown",
  [DiagnosticHealth.READY]: "ready",
  [DiagnosticHealth.UNAVAILABLE]: "unavailable",
  [DiagnosticHealth.BLOCKED]: "blocked",
  [DiagnosticHealth.INCOMPATIBLE]: "incompatible",
  [DiagnosticHealth.STORED]: "stored",
  [DiagnosticHealth.NOT_PRESENT]: "not_present",
};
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

export type HostInputDraft = {portInput: string; tailnet: string};
export type HostInputDirty = {port: boolean; tailnet: boolean};
export function reconcileHostInputs(
  saved: {port: number; tailnetHost: string} | undefined,
  current: HostInputDraft,
  dirty: HostInputDirty,
): HostInputDraft {
  if (!saved) return current;
  return {
    tailnet: dirty.tailnet ? current.tailnet : saved.tailnetHost,
    portInput: !dirty.port && saved.port > 0 ? String(saved.port) : current.portInput,
  };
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
  return <form id="settings-defaults" className="gul-card" aria-label="새 세션 기본 설정" onSubmit={event => void submit(event)}>
    <h2>새 세션 기본 설정</h2>
    <p>기본값 변경은 이미 요청한 작업이나 복구할 입력을 바꾸지 않습니다.</p>
    <p>저장된 기본값: {[record.defaults?.profile, record.defaults?.model, record.defaults?.effort].filter(Boolean).join(" · ") || "아직 없습니다."}</p>
    {dolgoraeEnabled && profiles.isError && <ErrorCard message="Profile을 확인하지 못했습니다." error={extractConnectErrorMetadata(profiles.error, "gul.v2.SettingsService/ListProfiles")}>
      <button type="button" onClick={() => void profiles.refetch()}>다시 확인</button>
    </ErrorCard>}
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
  return <div className="gul-card" aria-label="허용된 폴더에서 Workspace 추가">
    <p>Mac에서 허용한 폴더 안에서 선택해 주세요.</p>
    {roots.isError && <ErrorCard message="허용된 폴더를 확인할 수 없습니다." error={extractConnectErrorMetadata(roots.error, "gul.v2.WorkspaceService/ListRoots")}>
      <button type="button" onClick={() => void roots.refetch()}>다시 확인</button>
    </ErrorCard>}
    {roots.data && !roots.data.roots.length && <p>허용된 폴더가 없습니다. Mac의 Gul에서 폴더를 먼저 선택해 주세요.</p>}
    {roots.data && roots.data.roots.length > 1 && roots.data.roots.map(r => <button type="button" key={r.rootId} disabled={disabled} aria-pressed={root === r.rootId} onClick={() => {setRoot(r.rootId);setPath(".");}}>{r.label}</button>)}
    {root && <>
      <p>선택한 폴더: {roots.data?.roots.find(r => r.rootId === root)?.label}{path === "." ? "" : ` / ${path}`}</p>
      {path !== "." && <button type="button" disabled={disabled} onClick={() => setPath(path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : ".")}>상위 폴더</button>}
      {browse.isError && <ErrorCard message="폴더를 확인할 수 없습니다." error={extractConnectErrorMetadata(browse.error, "gul.v2.WorkspaceService/Browse")}>
        <button type="button" onClick={() => void browse.refetch()}>다시 확인</button>
      </ErrorCard>}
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
  return <article className="gul-card">
    <h3>{w.displayName}{w.hidden ? " (숨김)" : ""}</h3>
    <form onSubmit={e => {e.preventDefault();update({workspaceId: w.workspaceId, displayName: name.trim()});}}><label className="read-field">이름<input value={name} maxLength={120} disabled={disabled} onChange={e => setName(e.target.value)} /></label><button disabled={disabled || !name.trim() || name.trim() === w.displayName}>이름 저장</button></form>
    <button type="button" disabled={disabled} onClick={() => update({workspaceId: w.workspaceId, hidden: !w.hidden})}>{w.hidden ? "다시 표시" : "숨기기"}</button>
    <button type="button" disabled={disabled} onClick={() => update({workspaceId: w.workspaceId, favorite: !w.favorite})}>{w.favorite ? "즐겨찾기 해제" : "즐겨찾기"}</button>
    {!confirm ? <button type="button" disabled={disabled} onClick={() => setConfirm(true)}>Workspace 제거</button> : <div role="group" aria-label="Workspace 제거 확인"><p>Gul의 표시와 닫힌 세션 기록만 제거합니다. 원본 폴더는 지우지 않습니다. 진행 중이거나 결과가 불확실한 작업이 있으면 제거할 수 없습니다.</p><button type="button" disabled={disabled} onClick={remove}>제거 확인</button><button type="button" onClick={() => setConfirm(false)}>취소</button></div>}
  </article>;
}

export type SettingsTabId = "general" | "access" | "workspaces" | "tools" | "notifications" | "diagnostics";

export const settingsTabs: ReadonlyArray<{id: SettingsTabId; label: string; tabId: string; panelId: string}> = [
  {id: "general", label: "일반", tabId: "settings-tab-general", panelId: "settings-panel-general"},
  {id: "access", label: "외부 접속·포트·Tailscale", tabId: "settings-tab-access", panelId: "settings-panel-access"},
  {id: "workspaces", label: "워크스페이스", tabId: "settings-tab-workspaces", panelId: "settings-panel-workspaces"},
  {id: "tools", label: "도구 레지스트리", tabId: "settings-tab-tools", panelId: "settings-panel-tools"},
  {id: "notifications", label: "알림", tabId: "settings-tab-notifications", panelId: "settings-panel-notifications"},
  {id: "diagnostics", label: "진단", tabId: "settings-tab-diagnostics", panelId: "settings-panel-diagnostics"},
];

export function resolveSettingsTab(section?: string, addWorkspace = false): SettingsTabId {
  if (addWorkspace) return "workspaces";
  switch (section) {
    case "access":
    case "connection":
      return "access";
    case "workspaces":
      return "workspaces";
    case "tools":
      return "tools";
    case "notifications":
      return "notifications";
    case "diagnostics":
      return "diagnostics";
    case "host":
    default:
      return "general";
  }
}

export function SettingsPanel({clients, wizard = false, section, onSignOut}: {clients: ReadClients; wizard?: boolean; section?: string | undefined; onSignOut?: () => Promise<void>}) {
  const query = useQueryClient();
  const settings = useSettings(clients);
  const tools = useToolHealth(clients);
  const workspaces = useQuery({queryKey: workspacesKey, queryFn: ({signal}) => clients.workspaces.list({}, {signal}), retry: 0});
  const pending = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata} | undefined>();
  const [notice, setNotice] = useState("");
  const errorRef = useRef<HTMLDivElement>(null);
  const tailnetInputRef = useRef<HTMLInputElement>(null);
  const initialAddWorkspace = typeof location !== "undefined" && new URLSearchParams(location.search).has("addWorkspace");
  const [activeTab, setActiveTab] = useState<SettingsTabId>(() => resolveSettingsTab(section, initialAddWorkspace));
  useEffect(() => {if (error) errorRef.current?.scrollIntoView({block: "nearest"});}, [error]);
  useEffect(() => {
    const addWs = typeof location !== "undefined" && new URLSearchParams(location.search).has("addWorkspace");
    setActiveTab(resolveSettingsTab(section, addWs));
  }, [section]);
  useEffect(() => {
    if (!section || !settings.data) return;
    document.getElementById(`settings-${section}`)?.scrollIntoView({block: "start"});
  }, [section, settings.dataUpdatedAt]);
  const [adding, setAdding] = useState(() => initialAddWorkspace);
  const [tailnet, setTailnet] = useState(() => settings.data?.savedHost?.tailnetHost ?? "");
  const [portInput, setPortInput] = useState(() => settings.data?.savedHost?.port ? String(settings.data.savedHost.port) : "");
  const tailnetDirty = useRef(false);
  const portDirty = useRef(false);
  const syncedRevision = useRef<bigint | undefined>(undefined);
  useEffect(() => {
    const rev = settings.data?.revision;
    if (rev !== undefined && rev !== syncedRevision.current) {
      syncedRevision.current = rev;
      if (settings.data?.savedHost) {
        const next = reconcileHostInputs(settings.data.savedHost, {portInput, tailnet}, {port: portDirty.current, tailnet: tailnetDirty.current});
        if (next.tailnet !== tailnet) setTailnet(next.tailnet);
        if (next.portInput !== portInput) setPortInput(next.portInput);
      }
    }
  }, [settings.data]);
  async function refresh() {await Promise.all([query.invalidateQueries({queryKey: settingsKey}), query.invalidateQueries({queryKey: toolsKey}), query.invalidateQueries({queryKey: workspacesKey}), query.invalidateQueries({queryKey: ["workspace-roots"]}), query.invalidateQueries({queryKey: ["creation-workspaces"]}), query.invalidateQueries({queryKey: ["diagnostics"]})]);}
  async function run<T,>(work: () => Promise<T>, operation: string, refusal?: string): Promise<T | undefined> {
    if (pending.current) return undefined;
    pending.current = true;setBusy(true);setError(undefined);setNotice("");
    try {const result = await work();await refresh();return result;}
    catch (cause) {
      const message = refusal && ConnectError.from(cause).code === Code.FailedPrecondition ? refusal : settingsError(cause);
      setError({message, meta: extractConnectErrorMetadata(cause, operation)});
      void settings.refetch();
      return undefined;
    }
    finally {pending.current = false;setBusy(false);}
  }
  async function save(revision: bigint, patch: Patch) {
    return run(async () => {
      const record = await clients.settings.update({expectedRevision: revision, ...patch});
      if (patch.port !== undefined) portDirty.current = false;
      if (patch.tailnetHost !== undefined) tailnetDirty.current = false;
      query.setQueryData(settingsKey, record);
      setNotice("설정을 저장했습니다.");
      return record;
    }, "gul.v2.SettingsService/Update");
  }
  async function signOut() {
    if (!onSignOut || pending.current) return;
    pending.current = true; setBusy(true); setError(undefined);
    try {await onSignOut();await attentionBadge(false, true);}
    catch (cause) {setError({message: settingsError(cause), meta: extractConnectErrorMetadata(cause, "gul.v2.AuthService/Logout")});}
    finally {pending.current = false; setBusy(false);}
  }
  if (settings.isPending) return <section className="gul-area gul-settings-panel">
    <PageHeader kicker="Gul v0.2" title={wizard ? "Gul 초기 설정" : "설정"} headingLevel={1} />
    <EmptyCard message="설정을 불러오는 중입니다." />
  </section>;
  if (settings.isError || !settings.data) return <section className="gul-area gul-settings-panel">
    <PageHeader kicker="Gul v0.2" title="설정" headingLevel={1} />
    <ErrorCard message="저장된 설정을 확인할 수 없습니다." error={extractConnectErrorMetadata(settings.error, "gul.v2.SettingsService/Get")}>
      <button type="button" onClick={() => void settings.refetch()}>다시 확인</button>
    </ErrorCard>
  </section>;
  const record = settings.data;
  const visibleWorkspace = workspaces.data?.workspaces.some(w => !w.hidden);
  const enabledNonDolgoraeTool = tools.data?.tools.some(row => row.toolId !== "dolgorae" && row.registration?.enabled);
  const providerDisabled = record.health?.code === SettingsHealthCode.DISABLED;
  const savedPort = record.savedHost?.port ?? 0;
  const effectivePort = record.effectiveHost?.port ?? 0;
  const savedTailnet = record.savedHost?.tailnetHost ?? "";
  const effectiveTailnet = record.effectiveHost?.tailnetHost ?? "";
  const portFlagOverride = record.flagOverrides.includes("port");
  const tailnetFlagOverride = record.flagOverrides.includes("tailnet-host");
  const serveHealth = record.health?.serveHealth ?? DiagnosticHealth.UNSPECIFIED;
  const serveReason = record.health?.serveReason ?? "";
  const serveHealthLabel = diagnosticHealthCopy[serveHealthToken[serveHealth] ?? "unknown"];
  const serveTarget = effectiveTailnet || savedTailnet;
  const serveHttpsPort = /:([0-9]+)$/.exec(serveTarget)?.[1];
  const tailscaleSavedOn = savedTailnet !== "";
  const tailscaleEffectiveOn = effectiveTailnet !== "";
  function savePort() {
    const parsed = Number(portInput.trim());
    if (!Number.isInteger(parsed) || parsed < 1 || parsed > 65535) {
      setError({message: "포트 번호는 1에서 65535 사이의 정수여야 합니다.", meta: {operation: "gul.v2.SettingsService/Update", code: "invalid_argument", reason: "invalid_port", source: "client"}});
      return;
    }
    void save(record.revision, {port: parsed});
  }
  function toggleTailscale(enabled: boolean) {
    if (!enabled) {
      void save(record.revision, {tailnetHost: ""});
      return;
    }
    const candidate = tailnet.trim() || savedTailnet || effectiveTailnet;
    if (!candidate) {
      setError({message: "Tailscale 원격 접속을 켜려면 먼저 Tailnet 주소(예: my-mac.example.ts.net)를 입력해 주세요.", meta: {operation: "gul.v2.SettingsService/Update", code: "invalid_argument", reason: "invalid_tailnet_host", source: "client"}});
      tailnetInputRef.current?.focus();
      return;
    }
    void save(record.revision, {tailnetHost: candidate});
  }
  const healthCode = record.health?.code ?? SettingsHealthCode.UNSPECIFIED;
  const healthTone = healthCode === SettingsHealthCode.READY ? "gul-status-pill gul-status-pill--ok"
    : healthCode === SettingsHealthCode.DISABLED || healthCode === SettingsHealthCode.OFFLINE ? "gul-status-pill"
    : "gul-status-pill gul-status-pill--attention";
  return <section className="gul-area gul-settings-panel">
    <PageHeader
      kicker="Gul v0.2"
      title={wizard ? "Gul 초기 설정" : "설정"}
      subtitle={wizard ? "비밀번호 설정 후 이 Mac에서 준비를 마쳐 주세요. 창을 닫아도 저장한 설정과 Workspace는 남습니다." : "호스트, 외부 접속, Workspace, 도구 레지스트리, 알림 및 진단을 관리합니다."}
      meta={<span className={healthTone}>{wizard ? "초기 설정" : record.desktop ? "Mac 데스크톱" : "원격 브라우저"}</span>}
      headingLevel={1}
    />
    {wizard && <section className="gul-card" aria-label="초기 설정 단계">
      <h2>초기 설정 단계</h2>
      <ol className="read-setup-steps"><li>비밀번호 설정</li><li>Workspace 또는 도구 등록</li><li>Dolgorae 설정 (선택)</li><li>원격 연결 준비 (선택)</li></ol>
    </section>}
    {error && <div ref={errorRef}><ErrorCard message={error.message} error={error.meta} /></div>}
    {notice && <p role="status" className="read-banner">{notice}</p>}
    <SubTabs
      label="설정 섹션"
      activeId={activeTab}
      onChange={id => setActiveTab(id)}
      items={settingsTabs.map(tab => ({
        id: tab.id,
        label: tab.label,
        controls: tab.panelId,
        tabId: tab.tabId,
        count: tab.id === "workspaces" ? workspaces.data?.workspaces.length : tab.id === "tools" ? tools.data?.tools.length : undefined,
      }))}
    />
    <div id="settings-panel-general" role="tabpanel" aria-labelledby="settings-tab-general" hidden={activeTab !== "general"} className="gul-tabpanel">
      <section id="settings-status" className="gul-card">
        <h2>상태</h2>
        <p role="status">{settingsHealthCopy[healthCode]}</p>
        {record.health?.providerVersion && <p>Dolgorae 버전: {record.health.providerVersion}</p>}
        <div className="gul-toolbar">
          <button type="button" disabled={busy || providerDisabled} onClick={() => void run(async () => {await clients.settings.retryProvider({});await query.invalidateQueries({queryKey: ["settings-profiles"]});}, "gul.v2.SettingsService/RetryProvider")}>연결 상태 다시 확인</button>
        </div>
      </section>
      {record.desktop ? <section id="settings-host" className="gul-card">
        <h2>Mac 호스트</h2>
        <label className="read-checkbox"><input type="checkbox" role="switch" checked={record.effectiveHost?.dolgoraeEnabled ?? true} disabled={busy} onChange={e => void save(record.revision, {dolgoraeEnabled: e.target.checked})} />Dolgorae 사용</label>
        <label className="read-checkbox"><input type="checkbox" role="switch" checked={record.effectiveHost?.dolgoraeAutoStart ?? true} disabled={busy} onChange={e => void save(record.revision, {dolgoraeAutoStart: e.target.checked})} />Dolgorae 자동 시작</label>
        <p>실행 중인 파일: {record.effectiveHost?.dolgoraeExecutable || "PATH에서 찾기"}</p>
        {record.savedHost?.haeryongRemoteAiEnabled !== undefined && <label className="read-checkbox"><input type="checkbox" role="switch" checked={record.savedHost.haeryongRemoteAiEnabled} disabled={busy} onChange={e => void save(record.revision, {haeryongRemoteAiEnabled: e.target.checked})} />원격 Haeryong AI 사용 허용</label>}
        <p>Dolgorae v2 소켓: {record.effectiveHost?.dolgoraeSocket || "~/.dolgorae/run/dolgorae.sock"}</p>
        <p>저장한 파일: {record.savedHost?.dolgoraeExecutable || "PATH에서 찾기"}</p>
        {!record.nativeFilePickerAvailable && <p>현재 백그라운드 호스트에서는 파일 선택 창을 열 수 없습니다. 파일을 바꾸려면 작업을 정리한 뒤 Gul 데스크톱 호스트로 다시 열어 주세요.</p>}
        <div className="gul-toolbar">
          <button type="button" disabled={busy || !record.nativeFilePickerAvailable} onClick={() => void run(() => clients.settings.chooseHostFile({kind: HostFileKind.EXECUTABLE, expectedRevision: record.revision}), "gul.v2.SettingsService/ChooseHostFile")}>Dolgorae 실행 파일 선택</button>
        </div>
      </section> : <EmptyCard title="Mac 호스트" message="실행 파일·허용된 폴더·Role·정책은 Mac의 Gul에서 관리합니다." />}
      <DefaultSettings record={record} clients={clients} disabled={busy} save={save} />
      {record.desktop && <section id="settings-provisioning" className="gul-card"><h2>Dolgorae v2 Markdown Role</h2>
        <p>Dolgorae v2는 별도 캡처 파일 없이 작업 폴더(<code>.dolgorae/roles/</code>)와 사용자 폴더(<code>~/.dolgorae/roles/</code>)의 Markdown Role을 직접 읽어 적용합니다. 상단 메뉴의 <strong>Role</strong> 탭에서 바로 탐색·작성할 수 있습니다.</p>
      </section>}
    </div>
    <div id="settings-panel-access" role="tabpanel" aria-labelledby="settings-tab-access" hidden={activeTab !== "access"} className="gul-tabpanel">
      {record.desktop ? <section id="settings-access" className="gul-card">
        <h2>외부 접속·포트·Tailscale</h2>
        <div className="read-host-access" aria-label="로컬 포트 및 원격 접속 상태">
          <p><strong>포트</strong> · 저장됨: {savedPort || "미지정"} · 실행 중: {effectivePort || "미지정"}{portFlagOverride ? " (실행 플래그 --port 우선 적용)" : ""}</p>
          <label className="read-field">로컬 HTTPS 포트 (1–65535)<input type="number" min={1} max={65535} inputMode="numeric" value={portInput} disabled={busy} onChange={e => {portDirty.current = true; setPortInput(e.target.value);}} /></label>
          <div className="gul-toolbar">
            <button type="button" disabled={busy} onClick={savePort}>포트 저장</button>
          </div>
          <p>포트 변경은 Gul을 닫았다가 다시 열어야 적용됩니다.</p>
          <label className="read-checkbox"><input type="checkbox" role="switch" checked={tailscaleSavedOn} disabled={busy} onChange={e => toggleTailscale(e.target.checked)} />Tailscale 원격 접속</label>
          <p><strong>원격 접속</strong> · 저장됨: {tailscaleSavedOn ? `켜짐 (${savedTailnet})` : "꺼짐"} · 실행 중: {tailscaleEffectiveOn ? `켜짐 (${effectiveTailnet})` : "꺼짐"}{tailnetFlagOverride ? " (실행 플래그 --tailnet-host 우선 적용)" : ""}</p>
          <p><strong>실시간 Tailscale Serve 관측</strong>: {serveHealthLabel}{serveReason && serveReasonCopy[serveReason] ? ` — ${serveReasonCopy[serveReason]}` : ""}</p>
          {!tailscaleSavedOn && tailscaleEffectiveOn && <p role="status">
            {tailnetFlagOverride
              ? `저장된 원격 접속은 껐지만 실행 플래그(--tailnet-host)가 우선 적용 중이어서 재시작만으로는 꺼지지 않습니다. 플래그를 제거하고 Gul을 다시 열어야 현재 원격 리스너(${effectiveTailnet})가 닫힙니다.`
              : `저장된 원격 접속은 껐지만 현재 실행 중인 원격 리스너(${effectiveTailnet})는 재시작 전까지 계속 열려 있습니다.`}
          </p>}
          <p>Tailscale Serve는 <code>tailscale serve --bg https+insecure://127.0.0.1:{effectivePort || savedPort || 17423}</code>처럼 백그라운드(<code>--bg</code>) 영구 모드로만 검증됩니다(포그라운드 <code>tailscale serve</code> 미지원). <code>--bg</code> 설정은 Gul을 재시작하거나 원격 접속을 꺼도 남아 있으므로 비활성화 전 <code>tailscale serve status</code>로 Gul 매핑을 확인한 뒤 {serveHttpsPort ? <><code>tailscale serve --https={serveHttpsPort} off</code> 등으로</> : <><code>tailscale serve --https=&lt;포트&gt; off</code> 등으로</>} Gul 매핑만 정리해 주세요.</p>
        </div>
        {record.flagOverrides.length > 0 && <p role="status">LaunchAgent/실행 플래그가 저장된 설정보다 우선 적용 중입니다: {record.flagOverrides.join(", ")}. 플래그(<code>--port</code>, <code>--tailnet-host</code> 등)를 제거하고 재시작해야 저장된 값이 적용됩니다.</p>}
        {record.restartRequired && <p role="status">플래그로 덮어쓰지 않은 실행 파일·소켓·포트·연결 주소 변경은 재시작 후 적용됩니다. 열려 있는 작업을 확인한 뒤 Gul을 닫았다가 다시 열어 주세요.</p>}
        <label className="read-field">Tailnet 주소 (예: my-mac.example.ts.net, 비우면 원격 접속 끄기)<input ref={tailnetInputRef} value={tailnet} autoCapitalize="none" autoCorrect="off" maxLength={253} disabled={busy} placeholder={record.savedHost?.tailnetHost || "Mac의 Tailnet 주소"} onChange={e => {tailnetDirty.current = true; setTailnet(e.target.value);}} /></label>
        <div className="gul-toolbar">
          <button type="button" disabled={busy} onClick={() => void save(record.revision, {tailnetHost: tailnet.trim()})}>연결 주소 저장</button>
        </div>
      </section> : <EmptyCard title="외부 접속·포트·Tailscale" message="로컬 HTTPS 포트와 Tailscale 원격 접속 설정은 Mac의 Gul 데스크톱에서 관리합니다." />}
      <section className="gul-card">
        {savedTailnet !== effectiveTailnet && (
          tailnetFlagOverride
            ? <p>저장한 원격 접속 설정과 현재 주소가 다르지만 실행 플래그(--tailnet-host)가 우선 적용 중입니다. 플래그를 제거한 뒤 Gul을 다시 열어야 저장한 설정이 적용됩니다.</p>
            : tailscaleSavedOn
              ? <p>연결 주소를 저장했습니다. 재시작하면 적용됩니다.{record.connectionUrl ? " 아래 QR은 현재 사용 중인 주소입니다." : ""}</p>
              : <p>원격 접속 끄기를 저장했습니다. 재시작하면 원격 연결이 닫힙니다.{record.connectionUrl ? " 아래 QR은 현재 열려 있는 주소입니다." : ""}</p>
        )}
        {tailscaleSavedOn && !tailnetFlagOverride && record.restartRequired && !record.connectionUrl
          ? <p>Gul을 다시 열면 저장한 연결 주소의 QR을 확인할 수 있습니다.</p>
          : <ConnectionGuide url={record.connectionUrl} />}
      </section>
    </div>
    <div id="settings-panel-workspaces" role="tabpanel" aria-labelledby="settings-tab-workspaces" hidden={activeTab !== "workspaces"} className="gul-tabpanel">
      <section id="settings-workspaces" className="gul-card">
        <h2>Workspace</h2>
        <div className="gul-toolbar">
          <button type="button" disabled={busy} onClick={() => setAdding(value => !value)}>{adding ? "폴더 선택 닫기" : "Workspace 추가"}</button>
          {record.desktop && <button type="button" disabled={busy || !workspaces.data?.nativePickerAvailable} onClick={() => void run(() => clients.workspaces.registerFromNativePicker({expectedRevision: record.revision}), "gul.v2.WorkspaceService/RegisterFromNativePicker")}>Mac에서 폴더 선택</button>}
        </div>
        {adding && <WorkspaceBrowser clients={clients} disabled={busy} registered={work => {void run(async () => {await work();setAdding(false);setNotice("Workspace를 추가했습니다.");}, "gul.v2.WorkspaceService/Register");}} />}
        {workspaces.isError && <ErrorCard message="Workspace를 불러오지 못했습니다." error={extractConnectErrorMetadata(workspaces.error, "gul.v2.WorkspaceService/List")}>
          <button type="button" onClick={() => void workspaces.refetch()}>다시 확인</button>
        </ErrorCard>}
        {workspaces.data?.workspaces.map(w => <WorkspaceRow key={w.workspaceId} w={w} disabled={busy} update={patch => void run(() => clients.workspaces.update(patch), "gul.v2.WorkspaceService/Update")} remove={() => void run(() => clients.workspaces.remove({workspaceId: w.workspaceId}), "gul.v2.WorkspaceService/Remove", "진행 중이거나 결과가 불확실한 작업이 있어 Workspace를 제거하지 못했습니다.")} />)}
        {workspaces.data && !workspaces.data.workspaces.length && <EmptyCard message="아직 Workspace가 없습니다." />}
      </section>
    </div>
    <div id="settings-panel-tools" role="tabpanel" aria-labelledby="settings-tab-tools" hidden={activeTab !== "tools"} className="gul-tabpanel">
      <ToolRegistry clients={clients} tools={tools} providerDisabled={providerDisabled} workspaces={workspaces.data?.workspaces ?? []} disabled={busy} settingsKey={settingsKey} />
    </div>
    <div id="settings-panel-notifications" role="tabpanel" aria-labelledby="settings-tab-notifications" hidden={activeTab !== "notifications"} className="gul-tabpanel">
      <div id="settings-notifications">
        {record.desktop && <EmptyCard title="알림" message="브라우저 푸시 알림은 모바일 또는 원격 HTTPS 브라우저에서 접속했을 때 이 탭에서 설정합니다." />}
        <NotificationSettings clients={clients} desktop={record.desktop} dolgoraeEnabled={sessionQueriesEnabled(record)} />
      </div>
    </div>
    <div id="settings-panel-diagnostics" role="tabpanel" aria-labelledby="settings-tab-diagnostics" hidden={activeTab !== "diagnostics"} className="gul-tabpanel">
      <div id="settings-diagnostics"><DiagnosticSettings clients={clients} /></div>
    </div>
    <div className="gul-card gul-toolbar">
      {wizard && record.desktop && <button type="button" className="read-primary-btn" disabled={busy || record.restartRequired || !(visibleWorkspace || enabledNonDolgoraeTool)} onClick={() => void run(() => clients.settings.completeSetup({expectedRevision: record.revision}), "gul.v2.SettingsService/CompleteSetup")}>초기 설정 마치기</button>}
      <button type="button" disabled={busy || !onSignOut} onClick={() => void signOut()}>로그아웃</button>
    </div>
  </section>;
}
