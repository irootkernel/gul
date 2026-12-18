import {useEffect, useRef, useState, type FormEvent, type MouseEvent} from "react";
import {useQuery, useQueryClient} from "@tanstack/react-query";
import type {RoleOption} from "../../api/generated/ts/gul/v2/gul_pb";
import {EmptyCard} from "./components/empty-card";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {approvalPolicyCopy, formatApprovalPolicy, formatDriverName, ko} from "./i18n/ko";
import type {ReadClients} from "./read-clients";
import {ReadMarkdown} from "./read-markdown";
import {writeErrorMessage} from "./read-write";
import {useSettings} from "./settings";

export const VALID_ROLE_NAME = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const MAX_ROLE_INSTRUCTIONS_BYTES = 64 * 1024;

export function hasOutputSchema(outputSchemaJson?: string): boolean {
  const trimmed = (outputSchemaJson ?? "").trim();
  return trimmed.length > 0 && trimmed !== "null";
}

export function validateRoleDraft(draft: {
  name: string;
  instructions: string;
  mode?: "create" | "edit" | "clone";
  existingWorkspaceNames?: ReadonlySet<string>;
}): string | undefined {
  if (!VALID_ROLE_NAME.test(draft.name)) return ko.roleInvalidName;
  if (draft.mode !== "edit" && draft.existingWorkspaceNames?.has(draft.name)) {
    return ko.roleAlreadyExists;
  }
  if (!draft.instructions.trim()) return ko.roleEmptyInstructions;
  if (new TextEncoder().encode(draft.instructions).length > MAX_ROLE_INSTRUCTIONS_BYTES) return ko.roleTooLarge;
  return undefined;
}

type EditorMode = "closed" | "create" | "edit" | "clone";

export function RolesView({
  clients,
  navigate,
  initialWorkspaceId,
  initialRoleName,
  onSelect,
  onLockChange,
}: {
  clients: ReadClients;
  navigate: (event: MouseEvent<HTMLAnchorElement>) => void;
  initialWorkspaceId?: string | undefined;
  initialRoleName?: string | undefined;
  onSelect?: ((workspaceId: string, roleName: string) => void) | undefined;
  onLockChange?: ((locked: boolean) => void) | undefined;
}) {
  const query = useQueryClient();
  const settings = useSettings(clients);
  const canAutoApprove = Boolean(settings.data?.desktop);

  const workspacesQuery = useQuery({
    queryKey: ["creation-workspaces"],
    queryFn: ({signal}) => clients.sessions.listSessions({limit: 1}, {signal}),
    retry: 0,
  });
  const workspaces = workspacesQuery.data?.workspaces ?? [];

  const [workspaceId, setWorkspaceId] = useState(initialWorkspaceId ?? "");
  const [selectedName, setSelectedName] = useState(initialRoleName ?? "");
  const [selectedSource, setSelectedSource] = useState("");
  const [editorMode, setEditorMode] = useState<EditorMode>("closed");

  // Author/Edit form state
  const [formName, setFormName] = useState("");
  const [formDriver, setFormDriver] = useState("");
  const [formModel, setFormModel] = useState("");
  const [formEffort, setFormEffort] = useState("");
  const [formAccess, setFormAccess] = useState<"read_only" | "workspace_write">("read_only");
  const [formPolicy, setFormPolicy] = useState("interactive");
  const [formInstructions, setFormInstructions] = useState("");
  const [policyDowngraded, setPolicyDowngraded] = useState(false);
  const [saveBusy, setSaveBusy] = useState(false);
  const [saveError, setSaveError] = useState<{message: string; meta?: ObservedErrorMetadata | undefined} | null>(null);
  const [saveNotice, setSaveNotice] = useState("");
  const prevInitialWorkspaceRef = useRef(initialWorkspaceId);
  const prevInitialRoleRef = useRef(initialRoleName);

  function applyWorkspaceTransition(nextWs: string) {
    setWorkspaceId(nextWs);
    setSelectedName("");
    setSelectedSource("");
    setEditorMode("closed");
    setPolicyDowngraded(false);
    setSaveError(null);
    setSaveNotice("");
  }

  useEffect(() => {
    if (!workspaceId && workspaces.length > 0) {
      const fallback = (initialWorkspaceId && workspaces.some(w => w.workspaceId === initialWorkspaceId))
        ? initialWorkspaceId
        : workspaces[0]!.workspaceId;
      setWorkspaceId(fallback);
    }
  }, [workspaceId, workspaces, initialWorkspaceId]);

  useEffect(() => {
    if (prevInitialWorkspaceRef.current === initialWorkspaceId) return;
    prevInitialWorkspaceRef.current = initialWorkspaceId;
    if (saveBusy || !initialWorkspaceId || initialWorkspaceId === workspaceId) return;
    applyWorkspaceTransition(initialWorkspaceId);
  }, [initialWorkspaceId, workspaceId, saveBusy]);

  useEffect(() => {
    if (prevInitialRoleRef.current === initialRoleName) return;
    prevInitialRoleRef.current = initialRoleName;
    if (saveBusy || editorMode !== "closed") return;
    if (initialRoleName && initialRoleName !== selectedName) {
      setSelectedName(initialRoleName);
      setSelectedSource("");
    }
  }, [initialRoleName, selectedName, saveBusy, editorMode]);

  useEffect(() => {
    onLockChange?.(saveBusy);
    return () => onLockChange?.(false);
  }, [saveBusy, onLockChange]);

  const activeWorkspaceId = workspaces.some(w => w.workspaceId === workspaceId) ? workspaceId : (workspaces[0]?.workspaceId ?? "");

  const rolesQuery = useQuery({
    queryKey: ["roles", activeWorkspaceId],
    queryFn: ({signal}) => clients.sessions.listRoles({workspaceId: activeWorkspaceId}, {signal}),
    retry: 0,
  });
  const roles = rolesQuery.data?.roles ?? [];
  const editing = editorMode !== "closed";

  useEffect(() => {
    if (!editing && !selectedName && roles.length > 0) {
      setSelectedName(roles[0]!.name);
      setSelectedSource(roles[0]!.source);
    }
  }, [editing, selectedName, roles]);

  const workspaceRoles = roles.filter(r => r.source === "workspace");
  const workspaceRoleNames = new Set(workspaceRoles.map(r => r.name));
  const userRoles = roles.filter(r => r.source !== "workspace");

  const activeRoleSummary = roles.find(r => r.name === selectedName && (!selectedSource || r.source === selectedSource))
    ?? roles.find(r => r.name === selectedName);

  const detailQuery = useQuery({
    queryKey: ["role-detail", activeWorkspaceId, selectedName],
    queryFn: ({signal}) => clients.sessions.getRole({workspaceId: activeWorkspaceId, name: selectedName}, {signal}),
    enabled: !editing && Boolean(selectedName) && VALID_ROLE_NAME.test(selectedName),
    retry: 0,
  });

  const detailMeta = detailQuery.data?.meta ?? activeRoleSummary;
  const schemaProtected = hasOutputSchema(detailQuery.data?.outputSchemaJson);
  const canEditDetail = Boolean(activeWorkspaceId && detailQuery.isSuccess && detailMeta && !schemaProtected);

  function openNewForm() {
    setEditorMode("create");
    setPolicyDowngraded(false);
    setSaveError(null);
    setSaveNotice("");
    setFormName("");
    setFormDriver("");
    setFormModel("");
    setFormEffort("");
    setFormAccess("read_only");
    setFormPolicy("interactive");
    setFormInstructions("# Role Instructions\n\n이 Role의 목적과 제약 사항을 작성해 주세요.\n");
  }

  function openEditFromDetail() {
    if (!canEditDetail || !detailMeta || !detailQuery.data) return;
    const isWorkspace = detailMeta.source === "workspace";
    setEditorMode(isWorkspace ? "edit" : "clone");
    setSaveError(null);
    setSaveNotice("");
    setFormName(isWorkspace ? detailMeta.name : (workspaceRoleNames.has(detailMeta.name) ? `${detailMeta.name}-local` : detailMeta.name));
    setFormDriver(detailMeta.driver);
    setFormModel(detailMeta.model);
    setFormEffort(detailMeta.effort);
    setFormAccess(detailMeta.access === "workspace_write" ? "workspace_write" : "read_only");
    const downgraded = detailMeta.approvalPolicy === "auto_approve_scoped" && !canAutoApprove;
    setPolicyDowngraded(downgraded);
    setFormPolicy(
      detailMeta.approvalPolicy === "auto_deny" || (detailMeta.approvalPolicy === "auto_approve_scoped" && canAutoApprove)
        ? detailMeta.approvalPolicy
        : "interactive",
    );
    setFormInstructions(detailQuery.data.instructions);
  }

  function selectRole(role: RoleOption) {
    setEditorMode("closed");
    setPolicyDowngraded(false);
    setSaveError(null);
    setSaveNotice("");
    setSelectedName(role.name);
    setSelectedSource(role.source);
    onSelect?.(activeWorkspaceId, role.name);
  }

  async function submitRole(event: FormEvent) {
    event.preventDefault();
    if (saveBusy || !activeWorkspaceId || editorMode === "closed") return;
    const trimmedName = formName.trim();
    const validationError = validateRoleDraft({
      name: trimmedName,
      instructions: formInstructions,
      mode: editorMode,
      existingWorkspaceNames: workspaceRoleNames,
    });
    if (validationError) {
      setSaveError({message: validationError});
      return;
    }
    const effectivePolicy = formPolicy === "auto_approve_scoped" && !canAutoApprove ? "interactive" : formPolicy;
    setSaveBusy(true);
    setSaveError(null);
    setSaveNotice("");
    try {
      const saved = await clients.sessions.saveWorkspaceRole({
        workspaceId: activeWorkspaceId,
        name: trimmedName,
        driver: formDriver,
        model: formModel.trim(),
        effort: formEffort,
        access: formAccess,
        approvalPolicy: effectivePolicy,
        instructions: formInstructions,
      });
      await Promise.all([
        query.invalidateQueries({queryKey: ["roles", activeWorkspaceId]}),
        query.invalidateQueries({queryKey: ["role-detail", activeWorkspaceId, trimmedName]}),
        query.invalidateQueries({queryKey: ["creation-options"]}),
      ]);
      const savedName = saved.meta?.name || trimmedName;
      setSelectedName(savedName);
      setSelectedSource("workspace");
      setEditorMode("closed");
      setPolicyDowngraded(false);
      setSaveNotice(ko.roleSavedNotice);
      onSelect?.(activeWorkspaceId, savedName);
    } catch (error) {
      setSaveError({
        message: writeErrorMessage(error),
        meta: extractConnectErrorMetadata(error, "sessions.saveWorkspaceRole"),
      });
    } finally {
      setSaveBusy(false);
    }
  }

  function renderRoleButton(r: RoleOption) {
    const resolvedSource = selectedSource || activeRoleSummary?.source || "";
    const selected = !editing && r.name === selectedName && r.source === resolvedSource;
    const shadowed = r.source !== "workspace" && workspaceRoleNames.has(r.name);
    return (
      <button
        key={`${r.source}:${r.name}`}
        type="button"
        className={`cockpit-list-item ${selected ? "cockpit-list-item-active" : ""}`}
        aria-pressed={selected}
        onClick={() => selectRole(r)}
      >
        <span className="cockpit-list-title">
          <strong>@{r.name}</strong>
          {selected && <span className="cockpit-selected-mark" aria-hidden="true">✓</span>}
        </span>
        <div className="read-pill-group">
          {r.driver && <span className="read-pill read-pill-driver">{r.driver}</span>}
          <span className="read-pill">{r.access === "workspace_write" ? "수정 가능" : "읽기 전용"}</span>
          {shadowed && <span className="read-pill">{ko.roleShadowedBadge}</span>}
        </div>
      </button>
    );
  }

  const launchHref = detailMeta
    ? `/new?${new URLSearchParams({...(activeWorkspaceId ? {workspace: activeWorkspaceId} : {}), role: detailMeta.name}).toString()}`
    : "/new";

  return (
    <section className="cockpit-wide gul-area">
      <header className="gul-page-header">
        <div className="gul-page-header__main">
          <p className="gul-page-header__kicker">Gul v0.2</p>
          <h1 className="gul-page-header__title">{ko.rolesTitle}</h1>
          <p className="gul-page-header__subtitle">{ko.rolesSubtitle}</p>
        </div>
        <div className="gul-page-header__actions">
          <button type="button" className="read-primary-btn" disabled={!activeWorkspaceId} onClick={openNewForm}>
            + {ko.newWorkspaceRole}
          </button>
        </div>
      </header>

      {workspaces.length > 0 && (
        <label className="gul-workspace-picker cockpit-ws-picker">
          <span className="gul-picker-label">{ko.workspaceLabel}</span>
          <select
            className="gul-picker-select"
            aria-label={ko.workspaceLabel}
            value={activeWorkspaceId}
            disabled={saveBusy}
            onChange={event => {
              const nextWs = event.target.value;
              applyWorkspaceTransition(nextWs);
              onSelect?.(nextWs, "");
            }}
          >
            {workspaces.map(w => (
              <option key={w.workspaceId} value={w.workspaceId}>{w.displayName || ko.workspaceLabel}</option>
            ))}
          </select>
        </label>
      )}

      {saveNotice && <p className="read-banner" role="status">{saveNotice}</p>}
      {rolesQuery.isError && (
        <ErrorCard
          message={ko.readError}
          error={extractConnectErrorMetadata(rolesQuery.error, "sessions.listRoles")}
        >
          <button type="button" onClick={() => void rolesQuery.refetch()}>{ko.retry}</button>
        </ErrorCard>
      )}

      <div className="cockpit-split">
        <aside className="cockpit-split-nav" aria-label={ko.rolesListLabel}>
          {rolesQuery.isPending && <p role="status">{ko.loading}</p>}
          <section className="cockpit-role-group">
            <h2>{ko.workspaceRolesGroup}</h2>
            {workspaceRoles.length === 0 ? (
              <p className="read-muted-text">{ko.noWorkspaceRoles}</p>
            ) : (
              <div className="cockpit-list-stack">{workspaceRoles.map(renderRoleButton)}</div>
            )}
          </section>
          <section className="cockpit-role-group">
            <h2>{ko.userRolesGroup}</h2>
            {userRoles.length === 0 ? (
              <p className="read-muted-text">{ko.noUserRoles}</p>
            ) : (
              <div className="cockpit-list-stack">{userRoles.map(renderRoleButton)}</div>
            )}
          </section>
        </aside>

        <div className="cockpit-split-main">
          {editing ? (
            <form className="gul-card" onSubmit={event => void submitRole(event)}>
              <h2>{editorMode === "edit" ? ko.editRole : ko.roleEditorTitle}</h2>
              <p className="read-muted-text">{ko.roleEditorPathHint}</p>
              {policyDowngraded && <p className="read-banner" role="status">{ko.rolePolicyDowngradedNotice}</p>}
              <label className="read-field">
                {ko.roleNameLabel}
                <input
                  aria-label={ko.roleNameLabel}
                  value={formName}
                  maxLength={64}
                  disabled={saveBusy || editorMode === "edit"}
                  placeholder="reviewer"
                  onChange={event => {setFormName(event.target.value); setSaveError(null);}}
                />
              </label>
              <div className="cockpit-form-row">
                <label className="read-field">
                  {ko.driverLabel}
                  <select aria-label={ko.driverLabel} value={formDriver} disabled={saveBusy} onChange={event => setFormDriver(event.target.value)}>
                    <option value="">{ko.roleDriverDefault}</option>
                    <option value="codex-app">{formatDriverName("codex-app")}</option>
                    <option value="claude-wire">{formatDriverName("claude-wire")}</option>
                    <option value="agy-acp">{formatDriverName("agy-acp")}</option>
                  </select>
                </label>
                <label className="read-field">
                  {ko.roleModelLabel}
                  <input value={formModel} maxLength={128} disabled={saveBusy} placeholder="gpt-5.4 / claude-sonnet-4-6" onChange={event => setFormModel(event.target.value)} />
                </label>
                <label className="read-field">
                  {ko.roleEffortLabel}
                  <select aria-label={ko.roleEffortLabel} value={formEffort} disabled={saveBusy} onChange={event => setFormEffort(event.target.value)}>
                    <option value="">기본</option>
                    <option value="low">low</option>
                    <option value="medium">medium</option>
                    <option value="high">high</option>
                    <option value="xhigh">xhigh</option>
                    <option value="max">max</option>
                  </select>
                </label>
              </div>
              <div className="cockpit-form-row">
                <label className="read-field">
                  {ko.roleAccessLabel}
                  <select aria-label={ko.roleAccessLabel} value={formAccess} disabled={saveBusy} onChange={event => setFormAccess(event.target.value === "workspace_write" ? "workspace_write" : "read_only")}>
                    <option value="read_only">읽기 전용 (read_only)</option>
                    <option value="workspace_write">파일 수정 가능 (workspace_write)</option>
                  </select>
                </label>
                <label className="read-field">
                  {ko.approvalPolicyLabel}
                  <select aria-label={ko.approvalPolicyLabel} value={formPolicy} disabled={saveBusy} onChange={event => setFormPolicy(event.target.value)}>
                    <option value="interactive">{approvalPolicyCopy.interactive}</option>
                    <option value="auto_deny">{approvalPolicyCopy.auto_deny}</option>
                    {canAutoApprove && <option value="auto_approve_scoped">{approvalPolicyCopy.auto_approve_scoped}</option>}
                  </select>
                </label>
              </div>
              <label className="read-field">
                {ko.roleInstructionsLabel}
                <textarea
                  aria-label={ko.roleInstructionsLabel}
                  rows={12}
                  value={formInstructions}
                  disabled={saveBusy}
                  onChange={event => {setFormInstructions(event.target.value); setSaveError(null);}}
                />
              </label>
              {saveError && <ErrorCard message={saveError.message} error={saveError.meta} />}
              <div className="read-approval-actions">
                <button type="submit" className="read-primary-btn" disabled={saveBusy}>
                  {saveBusy ? ko.loading : ko.saveWorkspaceRole}
                </button>
                <button type="button" disabled={saveBusy} onClick={() => setEditorMode("closed")}>{ko.cancelAction}</button>
              </div>
            </form>
          ) : detailQuery.isError && !detailMeta ? (
            <ErrorCard
              message={ko.readError}
              error={extractConnectErrorMetadata(detailQuery.error, "sessions.getRole")}
            >
              <button type="button" onClick={() => void detailQuery.refetch()}>{ko.retry}</button>
            </ErrorCard>
          ) : detailMeta ? (
            <article className="cockpit-role-detail">
              <header className="read-list-head">
                <div>
                  <h2>@{detailMeta.name}</h2>
                  <div className="read-pill-group">
                    <span className="read-pill">{detailMeta.source === "workspace" ? ko.workspaceRoleBadge : ko.userRoleBadge}</span>
                    {detailMeta.driver && <span className="read-pill read-pill-driver">{formatDriverName(detailMeta.driver)}</span>}
                    {detailMeta.model && <span className="read-pill">{detailMeta.model}</span>}
                    {detailMeta.effort && <span className="read-pill">{detailMeta.effort}</span>}
                  </div>
                </div>
                <div className="read-approval-actions">
                  <a className="read-new-btn" href={launchHref} onClick={navigate}>{ko.startSessionWithRole}</a>
                  {activeWorkspaceId && (
                    <button type="button" disabled={!canEditDetail} onClick={openEditFromDetail}>
                      {detailMeta.source === "workspace" ? ko.editRole : ko.cloneToWorkspaceRole}
                    </button>
                  )}
                </div>
              </header>

              {schemaProtected && (
                <p className="read-banner" role="status">{ko.roleOutputSchemaProtected}</p>
              )}

              <dl className="read-inspector-dl cockpit-role-meta">
                <dt>{ko.roleAccessLabel}</dt>
                <dd>{detailMeta.access === "workspace_write" ? "workspace_write (파일 수정 가능)" : "read_only (읽기 전용)"}</dd>
                <dt>{ko.approvalPolicyLabel}</dt>
                <dd>{formatApprovalPolicy(detailMeta.approvalPolicy)}</dd>
              </dl>

              {detailQuery.isPending && <p role="status">{ko.loading}</p>}
              {detailQuery.isError && (
                <ErrorCard
                  message={ko.readError}
                  error={extractConnectErrorMetadata(detailQuery.error, "sessions.getRole")}
                >
                  <button type="button" onClick={() => void detailQuery.refetch()}>{ko.retry}</button>
                </ErrorCard>
              )}
              {detailQuery.data?.instructions && (
                <div className="cockpit-role-body">
                  <h3>{ko.roleInstructionsLabel}</h3>
                  <ReadMarkdown text={detailQuery.data.instructions} />
                </div>
              )}
            </article>
          ) : (
            <EmptyCard message={ko.selectRoleHint} />
          )}
        </div>
      </div>
    </section>
  );
}
