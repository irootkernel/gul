import {create} from "@bufbuild/protobuf";
import {Code, ConnectError} from "@connectrpc/connect";
import {useQueryClient} from "@tanstack/react-query";
import {useState, type FormEvent} from "react";
import {ToolRegistrationSchema, type ToolRegistration, type ToolRow, type WorkspaceDetails} from "../../api/generated/ts/gul/v2/gul_pb";
import {clientErrorMetadata, ErrorCard, extractConnectErrorMetadata, extractSettingsValidationDetail, type ObservedErrorMetadata} from "./components/error-card";
import {ko, toolRegistryCopy as copy} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {toolsKey, useToolHealth} from "./tool-health";

const handshakeDefault = ["version", "--json"];
const toolNames: Record<string, string> = {
  dolgorae: "Dolgorae", sorage: "Sorage", haeryong: "Haeryong", haepari: "Haepari",
  podway: "Podway", gaori: "Gaori", mulgae: "Mulgae", sanho: "Sanho", gaebokchi: "Gaebokchi",
};
const binaryTools: Record<string, {pin: string; mode: string; flag?: string}> = {
  podway: {pin: "digest", mode: "flag", flag: "--worktree"},
  gaori: {pin: "schema-range", mode: "flag", flag: "--repo"},
  mulgae: {pin: "schema-range", mode: "flag", flag: "--project-root"},
  sanho: {pin: "version-range", mode: "flag", flag: "-C"},
  gaebokchi: {pin: "schema-range", mode: "none"},
};

// Gate K7 / Sorage EPIC-028 SVC-007 OpenAPI 3.1 contract digest.
const sorageContractPin = "sha256:5db6253e93072bdc52ac40e9aabd0b8311b8a02a40d36a52bb792a1670ef940c";

export function newToolRegistration(toolId: string): ToolRegistration {
  const cli = binaryTools[toolId];
  const kind = cli?.pin ?? (toolId === "haepari" ? "protocol-range" : "digest");
  const environment = toolId === "sanho" ? {PATH: "", HOME: "", GIT_OPTIONAL_LOCKS: "0"} :
    toolId === "mulgae" ? {PATH: ""} :
    toolId === "gaebokchi" ? {
      HOME: "", PATH: "", TMPDIR: "",
      HTTP_PROXY: "", HTTPS_PROXY: "", NO_PROXY: "", ALL_PROXY: "",
      http_proxy: "", https_proxy: "", no_proxy: "", all_proxy: "",
    } : {};
  return create(ToolRegistrationSchema, {
    toolId, enabled: true, locator: {kind: cli ? "binary" : "root"},
    pin: {
      kind,
      value: toolId === "sorage" ? sorageContractPin : "",
      min: toolId === "sanho" ? "v0.2.10" : toolId === "gaebokchi" ? "1" : "",
    },
    ...(cli ? {cli: {
      targetMode: cli.mode, targetFlag: cli.flag ?? "",
      handshakeArgv: toolId === "podway" ? [...handshakeDefault, "--identity"] :
        toolId === "sanho" ? ["version", "--contract", "--json"] : [],
      environment,
      ...(toolId === "gaebokchi" ? {deadlineMillis: 60_000} : {}),
    }} : {}),
  });
}

function environmentText(environment: Record<string, string>): string {
  return Object.entries(environment).map(([key, value]) => value ? key + "=" + value : key).join("\n");
}

export function parseToolEnvironment(text: string): Record<string, string> | undefined {
  const entries = new Map<string, string>();
  for (const line of text.split(/\r?\n/)) {
    if (line === "") continue;
    const separator = line.indexOf("=");
    const name = separator < 0 ? line : line.slice(0, separator);
    if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(name) || entries.has(name)) return undefined;
    entries.set(name, separator < 0 ? "" : line.slice(separator + 1));
  }
  return Object.fromEntries(entries);
}

export function toolSaveErrorMessage(cause: unknown): string {
  const rejection = ConnectError.from(cause);
  const detail = extractSettingsValidationDetail(cause);
  if (rejection.code === Code.Aborted) return copy.conflict;
  if (detail?.code === "haeryong_socket_path_too_long" || (rejection.code === Code.InvalidArgument && rejection.rawMessage === "Haeryong cockpit socket path exceeds 103 bytes")) {
    return "프로필의 실제 cockpit/api.sock 경로가 103바이트를 넘습니다. 더 짧은 프로필 경로를 선택해 주세요.";
  }
  if (detail?.code === "haepari_socket_path_too_long" || (rejection.code === Code.InvalidArgument && rejection.rawMessage === "Haepari control socket path exceeds 103 bytes")) {
    return "Haepari 루트의 실제 control.sock 경로가 103바이트를 넘습니다. 더 짧은 루트 경로를 선택해 주세요.";
  }
  if (detail?.code === "sorage_socket_path_too_long" || (rejection.code === Code.InvalidArgument && rejection.rawMessage === "Sorage daemon socket path exceeds 103 bytes")) {
    return "Sorage 루트의 실제 run/daemon.sock 경로가 103바이트를 넘습니다. 더 짧은 Sorage 루트 경로를 선택해 주세요.";
  }
  if (detail?.code === "unix_socket_path_too_long" || (rejection.code === Code.InvalidArgument && rejection.rawMessage === "tool Unix socket path exceeds 103 bytes")) {
    return "도구 Unix 소켓 경로가 103바이트를 넘습니다. 더 짧은 경로를 선택해 주세요.";
  }
  if (detail?.code === "workspace_not_attached") {
    return "선택한 Workspace를 찾을 수 없습니다. 목록을 다시 확인한 뒤 저장해 주세요.";
  }
  return copy.saveFailed;
}

function toolHealthPillClass(health: string): string {
  switch (health) {
    case "compatible":
      return "gul-status-pill gul-status-pill--ok";
    case "registered":
      return "gul-status-pill gul-status-pill--accent";
    case "incompatible":
    case "target_incompatible":
      return "gul-status-pill gul-status-pill--danger";
    case "absent":
    case "unregistered":
    case "disabled":
      return "gul-status-pill";
    default:
      return "gul-status-pill gul-status-pill--attention";
  }
}

export function ToolSummary({row}: {row: ToolRow}) {
  const healthLabel = copy.health[row.health] ?? copy.health.unavailable;
  return <div className="gul-tool-card__head">
    <p><strong>{toolNames[row.toolId] ?? row.toolId}</strong> · {healthLabel}{row.builtIn && ` · ${copy.builtIn}`}</p>
    <span className={toolHealthPillClass(row.health)} aria-hidden="true">{healthLabel}</span>
  </div>;
}

function StoredTool({row, open}: {row: ToolRow; open?: boolean}) {
  const value = row.registration;
  if (!value) return null;
  const pin = value.pin;
  return <details open={open}>
    <summary>{copy.latest}</summary>
    <dl className="gul-tool-card__meta">
      <div><dt>{copy.enabled}</dt><dd>{value.enabled ? "켜짐" : "꺼짐"}</dd></div>
      <div><dt>{copy.remote}</dt><dd>{value.remote ? "켜짐" : "꺼짐"}</dd></div>
      <div><dt>{copy.path}</dt><dd>{value.locator?.path}{value.locator?.profile && ` · ${value.locator.profile}`}</dd></div>
      <div><dt>{copy.scope}</dt><dd>{value.workspaceIds.join(", ") || copy.global}</dd></div>
      {pin && <div><dt>{row.builtIn ? copy.consumerPin : copy.pins[pin.kind]}</dt><dd>{pin.value || `[${pin.min}, ${pin.max || "∞"})`}</dd></div>}
      {pin?.installationId && <div><dt>{copy.installation}</dt><dd>{pin.installationId}</dd></div>}
      {row.apiVersion && <div><dt>API</dt><dd>{row.apiVersion}</dd></div>}
      {row.consumerOpenapiCommit && <div><dt>{ko.consumerOpenAPICommit}</dt><dd>{row.consumerOpenapiCommit}</dd></div>}
    </dl>
    {value.cli && <p style={{whiteSpace: "pre-wrap", overflowWrap: "anywhere"}}>
      {copy.target} · {value.cli.targetMode} {value.cli.targetFlag}{"\n"}
      {copy.handshake} · {(value.cli.handshakeArgv.length ? value.cli.handshakeArgv : handshakeDefault).join(" ")}{"\n"}
      {copy.environment}{"\n"}{environmentText(value.cli.environment)}{"\n"}
      {value.cli.deadlineMillis > 0 && `${copy.deadline} · ${value.cli.deadlineMillis}`}
    </p>}
  </details>;
}

function AdoptPodwayDigest({registration, observed, revision, disabled, save, refresh}: {
  registration: ToolRegistration; observed: string; revision: bigint; disabled: boolean;
  save: (revision: bigint, registration: ToolRegistration) => Promise<void>; refresh: () => Promise<unknown>;
}) {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState<{message: string; meta?: ObservedErrorMetadata} | undefined>();
  const pin = registration.pin!;
  async function adopt() {
    setBusy(true);
    setError(undefined);
    try {
      await save(revision, {...registration, pin: {...pin, value: observed}});
    } catch (cause) {
      const stale = ConnectError.from(cause).code === Code.Aborted;
      setConflict(stale);
      setError({message: stale ? copy.digestConflict : copy.saveFailed, meta: extractConnectErrorMetadata(cause, "gul.v2.SettingsService/SaveTool")});
      setConfirming(false);
    } finally {
      setBusy(false);
    }
  }
  return <div>
    <p style={{overflowWrap: "anywhere"}}>{copy.savedDigest} · <code>{pin.value}</code></p>
    <p style={{overflowWrap: "anywhere"}}>{copy.observedDigest} · <code>{observed}</code></p>
    {error && <ErrorCard message={error.message} error={error.meta} />}
    {conflict ? <button type="button" disabled={disabled} onClick={() => void refresh()}>{copy.reviewLatest}</button>
      : confirming ? <>
        <button type="button" disabled={disabled || busy} onClick={() => void adopt()}>{copy.confirmDigest}</button>
        <button type="button" disabled={busy} onClick={() => {setConfirming(false);setError(undefined);}}>{copy.cancelDigest}</button>
      </> : <button type="button" disabled={disabled} onClick={() => setConfirming(true)}>{copy.adoptDigest}</button>}
  </div>;
}

function ToolEditor({row, revision, workspaces, disabled, refresh, save, close}: {
  row: ToolRow; revision: bigint; workspaces: WorkspaceDetails[]; disabled: boolean;
  refresh: () => Promise<bigint | undefined>;
  save: (revision: bigint, registration: ToolRegistration) => Promise<void>; close: () => void;
}) {
  const [draft, setDraft] = useState(() => row.registration ?? newToolRegistration(row.toolId));
  const [base, setBase] = useState(revision);
  const [argv, setArgv] = useState(() => draft.cli?.handshakeArgv.join("\n") ?? "");
  const [environment, setEnvironment] = useState(() => environmentText(draft.cli?.environment ?? {}));
  const [busyTool, setBusy] = useState(false);
  const [conflictTool, setConflict] = useState(false);
  const [editorError, setError] = useState<{message: string; meta?: ObservedErrorMetadata} | undefined>();
  const busy = busyTool;
  const conflict = conflictTool;
  const locator = draft.locator!;
  const pin = draft.pin!;
  const cli = draft.cli;
  const range = pin.kind.endsWith("-range");
  const usage = draft.toolId === "gaebokchi";
  const global = draft.toolId === "haepari" || usage;
  const lock = disabled || busy;
  const attached = new Map(workspaces.map(w => [w.workspaceId, w.displayName || w.workspaceId]));
  for (const id of draft.workspaceIds) {
    if (!attached.has(id)) attached.set(id, id);
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (lock || conflict) return;
    const declaredEnvironment = parseToolEnvironment(environment);
    if (cli && !declaredEnvironment) {
      setError({message: copy.saveFailed, meta: clientErrorMetadata("gul.v2.SettingsService/SaveTool", "invalid_environment")});
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      await save(base, {...draft, cli: cli && {...cli, environment: declaredEnvironment!, handshakeArgv: argv === "" ? [] : argv.split("\n")}});
    } catch (cause) {
      const meta = extractConnectErrorMetadata(cause, "gul.v2.SettingsService/SaveTool");
      if (ConnectError.from(cause).code === Code.Aborted) {
        setConflict(true);
      }
      setError({message: toolSaveErrorMessage(cause), meta});
    } finally {
      setBusy(false);
    }
  }
  async function reviewLatest() {
    setBusy(true);
    try {
      const latest = await refresh();
      if (latest !== undefined) {
        setBase(latest);
        setConflict(false);
        setError(undefined);
      } else {
        setError({message: copy.loadFailed, meta: clientErrorMetadata("gul.v2.SettingsService/ListTools")});
      }
    } finally {
      setBusy(false);
    }
  }
  const patch = (update: Partial<ToolRegistration>) => setDraft(current => ({...current, ...update}));
  return <form className="gul-card" onSubmit={submit}>
    {editorError && <ErrorCard message={editorError.message} error={editorError.meta} />}
    {conflict && <button type="button" disabled={lock} onClick={() => void reviewLatest()}>{copy.reviewLatest}</button>}
    <fieldset disabled={lock} style={{minInlineSize: 0}}>
      <legend>{toolNames[draft.toolId]} {copy.edit}</legend>
      <label className="read-checkbox"><input type="checkbox" checked={draft.enabled} onChange={e => patch({enabled: e.target.checked})} /> {copy.enabled}</label>
      <label className="read-checkbox"><input type="checkbox" checked={draft.remote} onChange={e => patch({remote: e.target.checked})} /> {copy.remote}</label>
      <label className="read-field">{draft.toolId === "haeryong" ? "Haeryong 프로필 디렉터리" : copy.path}<input required value={locator.path} onChange={e => patch({locator: {...locator, path: e.target.value}})} /></label>
      {draft.toolId === "haeryong" && <label className="read-field">{copy.profile}<input required value={locator.profile} onChange={e => patch({locator: {...locator, profile: e.target.value}})} /></label>}
      <p>{copy.pin} · {copy.pins[pin.kind]}</p>
      {range ? <>
        <label className="read-field">{copy.min}<input required value={pin.min} readOnly={draft.toolId === "sanho"} onChange={e => patch({pin: {...pin, min: e.target.value}})} /></label>
        {draft.toolId !== "sanho" && <label className="read-field">{copy.max}<input value={pin.max} onChange={e => patch({pin: {...pin, max: e.target.value}})} /></label>}
      </> : <label className="read-field">{copy.identity}
        {usage && <small><code>version --json</code>에서 확인한 버전을 입력하세요.</small>}
        <input required value={pin.value} onChange={e => patch({pin: {...pin, value: e.target.value}})} />
      </label>}
      {draft.toolId === "haepari" && <label className="read-field">{copy.installation}<input required value={pin.installationId} onChange={e => patch({pin: {...pin, installationId: e.target.value}})} /></label>}
      {global ? <p>{copy.scope} · {copy.global}</p> : <fieldset style={{minInlineSize: 0}}><legend>{copy.scope}</legend>
        <p>{copy.globalHint}</p>
        {[...attached].map(([id, name]) => <label key={id} className="read-checkbox"><input type="checkbox" checked={draft.workspaceIds.includes(id)}
          onChange={e => patch({workspaceIds: e.target.checked ? [...draft.workspaceIds, id] : draft.workspaceIds.filter(value => value !== id)})} /> {name}</label>)}
      </fieldset>}
      {cli && <>
        <p>{copy.target} · {cli.targetMode} {cli.targetFlag}</p>
        <label className="read-field">{copy.handshake}<textarea rows={3} placeholder={handshakeDefault.join("\n")} readOnly={draft.toolId === "podway" || usage} value={usage ? handshakeDefault.join("\n") : argv} onChange={e => setArgv(e.target.value)} /></label>
        <label className="read-field">{copy.environment}<textarea rows={3} value={environment} onChange={e => setEnvironment(e.target.value)} /></label>
        <label className="read-field">{copy.deadline}<input type="number" required={draft.toolId === "gaebokchi"} min="1" max="4294967295" value={cli.deadlineMillis || ""} onChange={e => patch({cli: {...cli, deadlineMillis: Number(e.target.value)}})} /></label>
      </>}
    </fieldset>
    <button type="submit" disabled={lock || conflict}>{copy.save}</button>
    <button type="button" disabled={busy} onClick={close}>{copy.close}</button>
  </form>;
}

export function ToolRegistry({clients, tools, providerDisabled = false, workspaces, disabled, settingsKey}: {
  clients: ReadClients; tools: ReturnType<typeof useToolHealth>; providerDisabled?: boolean; workspaces: WorkspaceDetails[]; disabled: boolean; settingsKey: string[];
}) {
  const query = useQueryClient();
  const [editing, setEditing] = useState("");
  const [saved, setSaved] = useState(false);
  const [reviewing, setReviewing] = useState(false);
  async function save(revision: bigint, registration: ToolRegistration) {
    const result = await clients.settings.saveTool({expectedRevision: revision, registration});
    await query.cancelQueries({queryKey: toolsKey});
    query.setQueryData(toolsKey, result);
    void query.invalidateQueries({queryKey: toolsKey, predicate: entry => entry.queryKey.length > toolsKey.length});
    void query.invalidateQueries({queryKey: settingsKey});
    setEditing("");
    setReviewing(false);
    setSaved(true);
  }

  return <section id="settings-tools" className="gul-card">
    <div className="gul-card-head">
      <h2>{copy.heading}</h2>
      <button type="button" disabled={tools.isFetching} onClick={() => void tools.refetch()}>{copy.retry}</button>
    </div>
    {tools.isPending && <p role="status">{copy.loading}</p>}
    {tools.isError && <ErrorCard message={copy.loadFailed} error={extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")} />}
    {saved && <p role="status">{copy.saved}</p>}
    {tools.data && <>
      {!tools.data.desktop && <p>{copy.desktopGuide}</p>}
      {tools.data.tools.filter(row => tools.data.desktop || !providerDisabled || row.toolId !== "dolgorae").map(row => <section key={row.toolId} className="gul-tool-card">
        <ToolSummary row={row} />
        {tools.data.desktop && <StoredTool row={row} {...(reviewing && editing === row.toolId ? {open: true} : {})} />}
        {tools.data.desktop && row.toolId === "podway" && row.health === "incompatible" &&
          row.registration?.pin && row.observedContractManifestDigest &&
          row.registration.pin.value !== row.observedContractManifestDigest && !editing &&
          <AdoptPodwayDigest key={JSON.stringify([String(tools.data.revision), row.registration.pin.value, row.observedContractManifestDigest])}
            registration={row.registration} observed={row.observedContractManifestDigest} revision={tools.data.revision}
            disabled={disabled || tools.isFetching} save={save} refresh={() => tools.refetch()} />}
        {tools.data.desktop && !row.builtIn && (editing === row.toolId
          ? <ToolEditor row={row} revision={tools.data.revision} workspaces={workspaces} disabled={disabled}
              save={save} close={() => {setEditing("");setReviewing(false);}} refresh={async () => {
                const latest = await tools.refetch();
                if (!latest.isSuccess) return undefined;
                setReviewing(true);
                return latest.data.revision;
              }} />
          : <button type="button" disabled={disabled || Boolean(editing)} onClick={() => {
              setSaved(false);setEditing(row.toolId);
            }}>{toolNames[row.toolId]} {copy.edit}</button>)}
      </section>)}
    </>}
  </section>;
}
