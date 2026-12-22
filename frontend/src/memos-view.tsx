import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type FormEvent,
  type MouseEvent,
} from "react";
import {Timestamp} from "./cockpit-observation";
import {CorrelationLinks} from "./components/correlation-links";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import type {SorageProjectRow} from "./handoffs-model";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import {memosCopy as copy} from "./i18n/ko";
import {useImeSubmitGuard} from "./ime-submit";
import type {MemoFailureKind, MemosClient} from "./memos-client";
import {
  composeMemosArea,
  defaultMemoFilters,
  measureMemoPayloadBytes,
  MEMO_FILTER_STATES,
  MEMO_REQUEST_MAX_BYTES,
  validateMemoBody,
  validateMemoQuery,
  validateMemoTitle,
  type MemoAddPayload,
  type MemoDetail,
  type MemoFilters,
  type MemoFilterState,
  type MemoSummary,
  type MemoUpdatePayload,
} from "./memos-model";
import type {MemoRecoveryController, MemoRecoveryFeedback, MemoRecoverySnapshot} from "./memos-recovery";
import type {AbandonedMemoNotice} from "./memos-storage";
import type {ReadClients} from "./read-clients";
import {SafeMarkdown} from "./safe-markdown";
import {toolHealthState, useToolHealth, useUnavailableToolRecovery} from "./tool-health";
import {UntrustedText} from "./untrusted-text";

function memoStateLabel(state: string): string {
  return copy.memoStates[state] ?? state;
}

function memoStateTone(state: string): string {
  if (state === "open") return "handoffs-badge handoffs-badge--accent";
  if (state === "dismissed") return "handoffs-badge handoffs-badge--attention";
  return "handoffs-badge";
}

function projectLabel(projects: readonly SorageProjectRow[], projectId: string, fallbackName?: string | null, fallbackSlug?: string | null): string {
  const found = projects.find(row => row.project.id === projectId);
  if (found) {
    const base = found.project.displayName || found.project.slug;
    const archived = found.project.archived || found.project.status === "archived";
    return archived ? `${base}${copy.filters.archivedSuffix}` : base;
  }
  return fallbackName || fallbackSlug || projectId;
}

function isProjectArchived(projects: readonly SorageProjectRow[], projectId: string): boolean {
  const found = projects.find(row => row.project.id === projectId);
  return Boolean(found && (found.project.archived || found.project.status === "archived"));
}

function memoActionErrorText(failure: MemoFailureKind): string {
  return copy.actions.errors[failure] ?? copy.actions.errors.unavailable!;
}

function recoveryFeedbackMessage(feedback: MemoRecoveryFeedback): string | undefined {
  switch (feedback.kind) {
    case "committed":
      return feedback.replayed ? copy.actions.success.replayed : copy.actions.success[feedback.operation];
    case "refused":
      return feedback.conflict ? copy.actions.conflictBanner : memoActionErrorText(feedback.failure);
    case "uncertain":
      if (feedback.reason === "replay_unavailable") return copy.replayGate.messages.uncertainReplayUnavailable;
      if (feedback.reason === "idempotency_conflict") return copy.replayGate.messages.uncertainIdempotencyConflict;
      if (feedback.reason === "network") return copy.replayGate.messages.uncertainNetwork;
      return copy.replayGate.messages.uncertainUnrecognized;
    case "not_executed":
      return copy.replayGate.messages.notExecuted;
    case "abandoned":
      return copy.replayGate.messages.abandoned;
    case "notice_cap_reached":
      return copy.replayGate.noticeCapError;
    case "identity_unavailable":
      return copy.replayGate.messages.identityUnavailable;
    case "blocked":
      return copy.replayGate.messages.blocked;
    case "invalid_payload":
      return copy.replayGate.messages.invalidPayload;
    case "installation_mismatch":
      return copy.replayGate.mismatchBanner(feedback.expected, feedback.actual);
    case "storage_persist_failed":
      return feedback.unsent ? copy.replayGate.storagePersistFailedUnsent : copy.replayGate.storagePersistFailedTransition;
    default:
      return undefined;
  }
}

export function MemoRecoveryBanner({
  recovery,
  client,
  showPassiveNotices,
}: {
  recovery: MemoRecoveryController;
  client?: MemosClient | undefined;
  showPassiveNotices: boolean;
}) {
  const snap = useSyncExternalStore(recovery.subscribe, recovery.getSnapshot, recovery.getSnapshot);
  const lifetime = useRef<AbortController>(undefined);
  const [confirmRemoveKey, setConfirmRemoveKey] = useState<string | null>(null);
  const [copyFeedback, setCopyFeedback] = useState<Record<string, string>>({});

  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    return () => controller.abort();
  }, []);

  const active = snap.record.active;
  const notices = snap.record.notices;
  const hasUrgent = Boolean(snap.storageError || active);
  const hasRetryRefusal = !hasUrgent && snap.feedback.kind === "refused" && Boolean(snap.feedback.fromRetry);
  const hasCommittedNotice = !hasUrgent && snap.feedback.kind === "committed" && snap.settlementSeq > snap.consumedSettlementSeq;
  const hasPassive = showPassiveNotices && notices.length > 0;
  if (!hasUrgent && !hasRetryRefusal && !hasCommittedNotice && !hasPassive) return null;

  const feedbackText = recoveryFeedbackMessage(snap.feedback);
  const regionLabel = snap.storageError
    ? copy.replayGate.storageErrorHeading
    : active
      ? (active.status === "not_executed" ? copy.replayGate.notExecutedHeading : copy.replayGate.bannerHeading)
      : hasRetryRefusal
        ? copy.replayGate.retryRefusedHeading
        : hasCommittedNotice
          ? copy.replayGate.recoveredHeading
          : copy.replayGate.noticesHeading(notices.length);

  async function handleCopyNotice(notice: AbandonedMemoNotice) {
    const id = `${notice.installationId}:${notice.key}`;
    const payload = JSON.stringify(notice, null, 2);
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
        await navigator.clipboard.writeText(payload);
        setCopyFeedback(prev => ({...prev, [id]: copy.replayGate.noticeCopied}));
        return;
      }
    } catch {
      // Fall through to manual textarea guidance.
    }
    setCopyFeedback(prev => ({...prev, [id]: copy.replayGate.noticeCopyFailed}));
  }

  return <section className="memos-recovery-banner" role="region" aria-label={regionLabel}
    data-memo-recovery-banner="" data-memo-write-blocked={String(snap.writeBlocked)}>
    {snap.storageError && <div role="alert" data-memo-storage-error={snap.storageError}>
      <h3>{copy.replayGate.storageErrorHeading}</h3>
      <p>
        {snap.storageError === "unavailable"
          ? copy.replayGate.storageUnavailable
          : snap.storageError === "corrupt"
            ? copy.replayGate.storageCorrupt
            : snap.feedback.kind === "storage_persist_failed" && snap.feedback.unsent
              ? copy.replayGate.storagePersistFailedUnsent
              : copy.replayGate.storagePersistFailedTransition}
      </p>
      {snap.unsentMaterial && <textarea className="memos-recovery-json" readOnly rows={8}
        aria-label={copy.replayGate.unsentMaterialLabel}
        value={JSON.stringify(snap.unsentMaterial, null, 2)} />}
    </div>}

    {active && <div data-memo-pending-status={active.status} data-memo-pending-key={active.key}>
      <h3>{active.status === "not_executed" ? copy.replayGate.notExecutedHeading : copy.replayGate.bannerHeading}</h3>
      <p>
        <strong>{copy.operations[active.operation]}</strong> · <UntrustedText text={active.titlePreview} />
      </p>
      <div className="memos-recovery-meta">
        <span className="handoffs-mono">{copy.replayGate.keyLabel}: {active.key}</span>
        <span className="handoffs-mono">{copy.replayGate.installationLabel}: <UntrustedText text={active.installationId} /></span>
        <span>{copy.replayGate.attemptLabel}: {active.attemptCount}</span>
        <span>{copy.replayGate.createdAtLabel}: <Timestamp value={active.createdAt} /></span>
      </div>

      {snap.installationMismatch && <p className="read-error" role="alert" data-memo-installation-mismatch="true">
        {copy.replayGate.mismatchBanner(snap.installationMismatch.expected, snap.installationMismatch.actual)}
      </p>}

      {feedbackText && snap.feedback.kind !== "installation_mismatch" && (
        (snap.feedback.kind === "refused" || snap.feedback.kind === "identity_unavailable" || snap.feedback.kind === "notice_cap_reached" || snap.feedback.kind === "uncertain")
          ? <ErrorCard
              message={feedbackText}
              error={snap.feedback.kind === "refused" || snap.feedback.kind === "identity_unavailable" || snap.feedback.kind === "uncertain" ? snap.feedback.errorMeta : undefined}
            />
          : <p className="handoffs-notice" role="status">{feedbackText}</p>
      )}

      {active.status === "abandoned_confirm" ? <div className="handoffs-confirm-panel" data-memo-abandon-confirm="true">
        <h4>{copy.replayGate.abandonConfirmTitle}</h4>
        <p>{copy.replayGate.abandonConfirmBody}</p>
        <div className="handoffs-actions-bar">
          <button type="button" className="read-primary-btn" disabled={Boolean(snap.storageError)}
            onClick={() => { recovery.confirmAbandon(); }}>
            {copy.replayGate.abandonConfirmSubmit}
          </button>
          <button type="button" onClick={() => recovery.cancelAbandonConfirm()}>
            {copy.replayGate.abandonConfirmCancel}
          </button>
        </div>
      </div> : <div className="handoffs-actions-bar">
        {client && active.status !== "not_executed" && <button type="button" className="read-primary-btn"
          disabled={snap.inFlight || Boolean(snap.storageError)}
          onClick={() => {
            const signal = lifetime.current?.signal;
            if (signal && !signal.aborted) void recovery.recoverPending(client, signal);
          }}>
          {snap.inFlight ? copy.replayGate.inspecting : copy.replayGate.inspectButton}
        </button>}
        {client && active.status === "not_executed" && <>
          <button type="button" className="read-primary-btn"
            disabled={snap.inFlight || Boolean(snap.storageError)}
            onClick={() => {
              const signal = lifetime.current?.signal;
              if (signal && !signal.aborted) void recovery.retryAfterConfirmedNonExecution(client, signal);
            }}>
            {copy.replayGate.retryButton}
          </button>
          <button type="button" disabled={snap.inFlight || Boolean(snap.storageError)}
            onClick={() => { recovery.dismissNotExecutedToDraft(); }}>
            {copy.replayGate.restoreDraftButton}
          </button>
        </>}
        <button type="button" disabled={Boolean(snap.storageError)}
          onClick={() => { recovery.requestAbandonConfirm(); }}>
          {copy.replayGate.abandonButton}
        </button>
      </div>}
    </div>}

    {hasRetryRefusal && feedbackText && <div data-memo-retry-refusal="true">
      <h3>{copy.replayGate.retryRefusedHeading}</h3>
      <ErrorCard
        message={feedbackText}
        error={snap.feedback.kind === "refused" || snap.feedback.kind === "uncertain" ? snap.feedback.errorMeta : undefined}
      />
      <div className="handoffs-actions-bar">
        <button type="button" onClick={() => recovery.clearFeedback()}>
          {copy.replayGate.dismissFeedback}
        </button>
      </div>
    </div>}

    {hasCommittedNotice && feedbackText && <div role="status" data-memo-recovery-committed="true">
      <h3>{copy.replayGate.recoveredHeading}</h3>
      <p className="handoffs-notice">{feedbackText}</p>
      <div className="handoffs-actions-bar">
        <button type="button" onClick={() => recovery.clearFeedback()}>
          {copy.replayGate.dismissFeedback}
        </button>
      </div>
    </div>}

    {hasPassive && <div className="memos-notices" data-memo-abandoned-notices={String(notices.length)}>
      <h4>{copy.replayGate.noticesHeading(notices.length)}</h4>
      {notices.map(notice => {
        const noticeId = `${notice.installationId}:${notice.key}`;
        const confirming = confirmRemoveKey === noticeId;
        return <details key={noticeId} className="memos-notice-item" data-memo-notice-key={notice.key}>
          <summary>
            <UntrustedText text={notice.titlePreview} /> · {copy.operations[notice.operation]} · <Timestamp value={notice.abandonedAt} />
          </summary>
          <p className="handoffs-notice">{copy.replayGate.noticeDisclaimer}</p>
          <textarea className="memos-recovery-json" readOnly rows={7}
            aria-label={`${copy.replayGate.keyLabel} ${notice.key}`}
            value={JSON.stringify(notice, null, 2)} />
          {copyFeedback[noticeId] && <p role="status" className="handoffs-notice">{copyFeedback[noticeId]}</p>}
          {confirming ? <div className="handoffs-actions-bar">
            <span>{copy.replayGate.noticeRemoveConfirm}</span>
            <button type="button" className="read-primary-btn" disabled={Boolean(snap.storageError)}
              onClick={() => {
                recovery.removeNotice(notice.installationId, notice.key);
                setConfirmRemoveKey(null);
              }}>
              {copy.replayGate.noticeRemoveSubmit}
            </button>
            <button type="button" onClick={() => setConfirmRemoveKey(null)}>{copy.editor.cancel}</button>
          </div> : <div className="handoffs-actions-bar">
            <button type="button" onClick={() => void handleCopyNotice(notice)}>{copy.replayGate.noticeCopyButton}</button>
            <button type="button" disabled={Boolean(snap.storageError)} onClick={() => setConfirmRemoveKey(noticeId)}>
              {copy.replayGate.noticeRemoveButton}
            </button>
          </div>}
        </details>;
      })}
    </div>}
  </section>;
}

function MemoEditorForm({
  mode,
  projects,
  projectId,
  memo,
  title,
  body,
  editTitleDirty = false,
  editTitleTouched = false,
  editBodyDirty = false,
  draftDiverged = false,
  draftBaseRowVersion = null,
  writeBlocked,
  inFlight,
  restoredDraft,
  onProjectChange,
  onTitleChange,
  onBodyChange,
  onSubmit,
  onCancel,
  onDiscardDraft,
  onApplyDraftToLatest,
  onDiscardUseLatest,
}: {
  mode: "create" | "edit";
  projects: readonly SorageProjectRow[];
  projectId: string;
  memo: MemoDetail | null;
  title: string;
  body: string;
  editTitleDirty?: boolean;
  editTitleTouched?: boolean;
  editBodyDirty?: boolean;
  draftDiverged?: boolean;
  draftBaseRowVersion?: number | null;
  writeBlocked: boolean;
  inFlight: boolean;
  restoredDraft: boolean;
  onProjectChange?: (nextProjectId: string) => void;
  onTitleChange: (next: string) => void;
  onBodyChange: (next: string) => void;
  onSubmit: () => void;
  onCancel: () => void;
  onDiscardDraft: () => void;
  onApplyDraftToLatest?: () => void;
  onDiscardUseLatest?: () => void;
}) {
  const ime = useImeSubmitGuard();
  const projectSelectId = useId();
  const titleId = useId();
  const bodyId = useId();

  const activeProjects = useMemo(
    () => projects.filter(row => !row.project.archived && row.project.status !== "archived"),
    [projects],
  );

  const titleCheck = validateMemoTitle(title);
  const bodyCheck = validateMemoBody(body);

  const titleWillSend = mode === "create" || (editTitleDirty && Boolean(memo && titleCheck.trimmed !== memo.title.trim()));
  const bodyWillSend = mode === "create" || (editBodyDirty && Boolean(memo && body !== memo.body));
  const hasChanges = mode === "create" || titleWillSend || bodyWillSend;

  const payloadPreview = useMemo(() => {
    if (mode === "create") {
      const payload: MemoAddPayload = {projectId, title: titleCheck.trimmed, body};
      return measureMemoPayloadBytes(payload);
    }
    const payload: MemoUpdatePayload = {
      expectedRowVersion: memo?.rowVersion ?? 1,
      ...(titleWillSend ? {title: titleCheck.trimmed} : {}),
      ...(bodyWillSend ? {body} : {}),
    };
    return measureMemoPayloadBytes(payload);
  }, [mode, projectId, titleCheck.trimmed, body, memo, titleWillSend, bodyWillSend]);

  const overPayloadLimit = payloadPreview > MEMO_REQUEST_MAX_BYTES;
  const projectValid = mode === "edit" || (projectId !== "" && activeProjects.some(row => row.project.id === projectId));

  let validationError: string | undefined;
  if (!projectValid) validationError = copy.editor.errors.projectRequired;
  else if ((mode === "create" || editTitleDirty || editTitleTouched) && !titleCheck.valid && titleCheck.reason) validationError = copy.editor.errors[titleCheck.reason];
  else if ((mode === "create" || editBodyDirty) && !bodyCheck.valid && bodyCheck.reason) validationError = copy.editor.errors[bodyCheck.reason];
  else if (overPayloadLimit) validationError = copy.editor.errors.payloadTooLarge;

  const canSubmit = !writeBlocked && !inFlight && !draftDiverged && hasChanges && !validationError;

  function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (!canSubmit || ime.blocksSubmit()) return;
    onSubmit();
  }

  return <form className="memos-editor" aria-label={mode === "create" ? copy.editor.createTitle : copy.editor.editTitle}
    onSubmit={handleSubmit} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}>
    <h4>{mode === "create" ? copy.editor.createTitle : copy.editor.editTitle}</h4>
    {restoredDraft && !draftDiverged && <p className="handoffs-notice" role="status" data-memo-draft-restored="true">{copy.editor.draftRestored}</p>}

    {draftDiverged && memo && draftBaseRowVersion !== null && <div className="read-banner" role="alert" data-memo-draft-diverged="true">
      <h5>{copy.editor.divergedHeading}</h5>
      <p>{copy.editor.divergedBody(draftBaseRowVersion, memo.rowVersion)}</p>
      <dl className="handoffs-fields">
        <dt>{copy.editor.divergedLatestTitle}</dt>
        <dd><UntrustedText text={memo.title} /></dd>
        <dt>{copy.editor.divergedLatestBody}</dt>
        <dd>
          <div className="handoffs-body-box" data-memo-diverged-latest-body="true">
            {memo.body ? <SafeMarkdown text={memo.body} /> : <p className="handoffs-notice">{copy.detail.emptyBody}</p>}
          </div>
        </dd>
        <dt>{copy.editor.divergedUnsavedFields}</dt>
        <dd>
          {editTitleDirty && <div><strong>{copy.editor.titleLabel}:</strong> <UntrustedText text={title} /></div>}
          {editBodyDirty && <div><strong>{copy.editor.bodyLabel}:</strong> <UntrustedText text={body} /></div>}
        </dd>
      </dl>
      <div className="handoffs-actions-bar">
        <button type="button" className="read-primary-btn" disabled={inFlight} onClick={() => onApplyDraftToLatest?.()}>
          {copy.editor.applyToLatest}
        </button>
        <button type="button" disabled={inFlight} onClick={() => onDiscardUseLatest?.()}>
          {copy.editor.discardUseLatest}
        </button>
      </div>
    </div>}

    {mode === "create" && <label className="read-field" htmlFor={projectSelectId}>
      <span>{copy.editor.project}</span>
      <select id={projectSelectId} value={projectId} disabled={writeBlocked || inFlight || activeProjects.length === 0}
        onChange={event => onProjectChange?.(event.target.value)}>
        <option value="">{copy.filters.projectChoose}</option>
        {activeProjects.map(row => <option key={row.project.id} value={row.project.id}>
          {row.project.displayName || row.project.slug}
        </option>)}
      </select>
    </label>}

    <label className="read-field" htmlFor={titleId}>
      <span>{copy.editor.titleLabel}</span>
      <input id={titleId} type="text" value={title} placeholder={copy.editor.titlePlaceholder}
        disabled={inFlight}
        onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur}
        onChange={event => onTitleChange(event.target.value)} />
    </label>

    <label className="read-field" htmlFor={bodyId}>
      <span>{copy.editor.bodyLabel}</span>
      <textarea id={bodyId} value={body} placeholder={copy.editor.bodyPlaceholder}
        disabled={inFlight}
        onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur}
        onChange={event => onBodyChange(event.target.value)} />
    </label>

    <p className={overPayloadLimit || Boolean(validationError) ? "memos-limits memos-limits--over" : "memos-limits"}
      role="status" data-memo-payload-bytes={String(payloadPreview)}>
      <span>{copy.editor.limitsTitle(titleCheck.scalarCount, titleCheck.byteCount)}</span>
      <span>{copy.editor.limitsPayload(payloadPreview)}</span>
    </p>

    {validationError && <p className="read-error" role="alert" data-memo-validation-error="true">{validationError}</p>}

    <div className="handoffs-actions-bar">
      <button type="submit" className="read-primary-btn" disabled={!canSubmit}
        onClick={event => { if (event.detail > 0) ime.explicitSubmit(); }} onKeyDown={ime.onSubmitButtonKeyDown}>
        {inFlight ? copy.editor.saving : mode === "create" ? copy.editor.submitCreate : copy.editor.submitEdit}
      </button>
      <button type="button" disabled={inFlight} onClick={onCancel}>{copy.editor.cancel}</button>
      <button type="button" disabled={inFlight} onClick={onDiscardDraft}>{copy.editor.discardDraft}</button>
    </div>

    <section className="handoffs-section" aria-label={copy.editor.previewHeading}>
      <h4>{copy.editor.previewHeading}</h4>
      <div className="handoffs-body-box" data-memo-preview="true">
        {body ? <SafeMarkdown text={body} /> : <p className="handoffs-notice">{copy.detail.emptyBody}</p>}
      </div>
    </section>
  </form>;
}

type ListState = {
  status: "idle" | "loading" | "ready" | "empty" | "unavailable" | "denied" | "incompatible" | "busy" | "error";
  items: MemoSummary[];
  nextCursor: string | null;
  loadingMore: boolean;
  errorText?: string | undefined;
  errorMeta?: ObservedErrorMetadata | undefined;
};

type DetailState = {
  id: string;
  status: "loading" | "ready" | "targetMissing" | "unavailable" | "denied" | "incompatible" | "busy";
  memo?: MemoDetail | undefined;
  refreshing: boolean;
  fromRecovery?: boolean | undefined;
  errorMeta?: ObservedErrorMetadata | undefined;
};

type EditFieldOverrides = {
  title?: string;
  body?: string;
};

function normalizedEditTitleOverride(next: string, baseTitle: string, baseMatchesMemo: boolean): string | undefined {
  const trimmed = next.trim();
  if (baseMatchesMemo && trimmed === baseTitle.trim()) {
    return undefined;
  }
  return trimmed;
}

export function MemosView({
  clients,
  recovery,
  targetMemoId,
  navigate,
  recoveryBackoffMs,
}: {
  clients: ReadClients;
  recovery: MemoRecoveryController;
  targetMemoId?: string | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  recoveryBackoffMs?: readonly number[] | undefined;
}) {
  const client = clients.memos!;
  const tools = useToolHealth(clients, "sorage", undefined, {manual: true});
  const health = toolHealthState(tools, "sorage");
  const {refetch} = tools;

  const snap: MemoRecoverySnapshot = useSyncExternalStore(recovery.subscribe, recovery.getSnapshot, recovery.getSnapshot);
  const wide = useWideLayout();
  const docFocus = useDocumentFocus();

  const [projects, setProjects] = useState<SorageProjectRow[]>([]);
  const [projectsLoaded, setProjectsLoaded] = useState(false);
  const [areaFailure, setAreaFailure] = useState<"denied" | "unavailable" | "incompatible" | "busy" | undefined>();
  const [areaError, setAreaError] = useState<ObservedErrorMetadata | undefined>();
  const [filters, setFilters] = useState<MemoFilters>(defaultMemoFilters);
  const [queryInput, setQueryInput] = useState("");
  const [queryError, setQueryError] = useState<string>();
  const [list, setList] = useState<ListState>({status: "idle", items: [], nextCursor: null, loadingMore: false});
  const [detail, setDetail] = useState<DetailState | undefined>();

  // Create/Edit editor state (backed by per-tab draft storage in recovery controller).
  const initialCreateDraft = snap.draft?.mode === "create" ? snap.draft : null;
  const [creating, setCreating] = useState<boolean>(Boolean(initialCreateDraft));
  const [editing, setEditing] = useState<boolean>(false);
  const [draftProjectId, setDraftProjectId] = useState<string>(initialCreateDraft?.projectId ?? "");
  const [draftTitle, setDraftTitle] = useState<string>(initialCreateDraft?.title ?? "");
  const [draftBody, setDraftBody] = useState<string>(initialCreateDraft?.body ?? "");
  const [editBaseRowVersion, setEditBaseRowVersion] = useState<number | null>(null);
  const [editOverrides, setEditOverrides] = useState<EditFieldOverrides>({});
  const [editTitleInput, setEditTitleInput] = useState<string | null>(null);
  const [restoredDraft, setRestoredDraft] = useState<boolean>(Boolean(initialCreateDraft));

  const [conflictActive, setConflictActive] = useState(false);
  const [actionNotice, setActionNotice] = useState<string>();
  const [actionError, setActionError] = useState<{message: string; meta?: ObservedErrorMetadata | undefined}>();

  const lifetimeRef = useRef<AbortController>(undefined);
  const listAbortRef = useRef<AbortController | null>(null);
  const detailAbortRef = useRef<AbortController | null>(null);
  const selectedDetailIdRef = useRef<string | null>(null);
  const listReqGen = useRef(0);
  const detailReqGen = useRef(0);
  const filtersRef = useRef(filters);
  filtersRef.current = filters;
  const detailRef = useRef(detail);
  detailRef.current = detail;
  const projectsRef = useRef(projects);
  projectsRef.current = projects;

  const rowButtonRefs = useRef(new Map<string, HTMLButtonElement>());
  const restoreFocusId = useRef<string | undefined>(undefined);
  const imeSearch = useImeSubmitGuard();
  const projectFilterId = useId();
  const stateFilterId = useId();
  const searchFilterId = useId();

  useEffect(() => {
    const controller = new AbortController();
    lifetimeRef.current = controller;
    return () => {
      listAbortRef.current?.abort();
      listAbortRef.current = null;
      detailAbortRef.current?.abort();
      detailAbortRef.current = null;
      controller.abort();
    };
  }, []);

  const invalidateListRequests = useCallback(() => {
    listReqGen.current++;
    listAbortRef.current?.abort();
    listAbortRef.current = null;
  }, []);

  const invalidateDetailRequests = useCallback((nextId: string | null) => {
    detailReqGen.current++;
    selectedDetailIdRef.current = nextId;
    detailAbortRef.current?.abort();
    detailAbortRef.current = null;
  }, []);

  const loadListPage = useCallback(async (nextFilters: MemoFilters, cursor?: string) => {
    const lifetimeSignal = lifetimeRef.current?.signal;
    if (!lifetimeSignal || lifetimeSignal.aborted) return;
    invalidateListRequests();
    if (!nextFilters.allProjects && !nextFilters.projectId) {
      setList({status: "idle", items: [], nextCursor: null, loadingMore: false});
      return;
    }
    const gen = listReqGen.current;
    const reqAbort = new AbortController();
    listAbortRef.current = reqAbort;
    const onLifetimeAbort = () => reqAbort.abort();
    lifetimeSignal.addEventListener("abort", onLifetimeAbort, {once: true});

    if (cursor) {
      setList(prev => ({...prev, loadingMore: true}));
    } else {
      // Reset prior rows on filter change just like Handoffs.
      setList({status: "loading", items: [], nextCursor: null, loadingMore: false});
    }
    let outcome;
    try {
      outcome = await client.listMemos(nextFilters, reqAbort.signal, cursor);
    } catch {
      return;
    } finally {
      lifetimeSignal.removeEventListener("abort", onLifetimeAbort);
      if (listAbortRef.current === reqAbort) listAbortRef.current = null;
    }
    if (lifetimeSignal.aborted || reqAbort.signal.aborted || gen !== listReqGen.current) return;
    if (!outcome.ok) {
      if (outcome.failure === "cursorInvalid" && cursor) {
        void loadListPage(nextFilters);
        return;
      }
      if (outcome.failure === "denied" || outcome.failure === "unavailable" || outcome.failure === "incompatible" || outcome.failure === "busy") {
        setAreaFailure(outcome.failure);
        setAreaError(outcome.errorMeta);
        setList(prev => ({
          status: outcome.failure as ListState["status"],
          items: cursor ? prev.items : [],
          nextCursor: null,
          loadingMore: false,
          errorMeta: outcome.errorMeta,
        }));
      } else {
        setList(prev => ({
          status: "error",
          items: cursor ? prev.items : [],
          nextCursor: null,
          loadingMore: false,
          errorText: memoActionErrorText(outcome.failure),
          errorMeta: outcome.errorMeta,
        }));
      }
      return;
    }
    setAreaFailure(undefined);
    setAreaError(undefined);
    setList(prev => {
      const merged = cursor ? [...prev.items, ...outcome.value.items] : outcome.value.items;
      return {
        status: merged.length === 0 ? "empty" : "ready",
        items: merged,
        nextCursor: outcome.value.nextCursor,
        loadingMore: false,
      };
    });
  }, [client, invalidateListRequests]);

  const loadDetail = useCallback(async (
    id: string,
    projectId?: string,
    options?: {clearMemo?: boolean | undefined; fromRecovery?: boolean | undefined},
  ) => {
    const lifetimeSignal = lifetimeRef.current?.signal;
    if (!lifetimeSignal || lifetimeSignal.aborted) return;
    invalidateDetailRequests(id);
    const gen = detailReqGen.current;
    const reqAbort = new AbortController();
    detailAbortRef.current = reqAbort;
    const onLifetimeAbort = () => reqAbort.abort();
    lifetimeSignal.addEventListener("abort", onLifetimeAbort, {once: true});

    setDetail(prev => !options?.clearMemo && prev && prev.id === id
      ? {...prev, refreshing: true, fromRecovery: options?.fromRecovery}
      : {id, status: "loading", memo: undefined, refreshing: Boolean(options?.fromRecovery), fromRecovery: options?.fromRecovery});

    let outcome;
    try {
      outcome = await client.getMemo(id, reqAbort.signal, projectId);
    } catch {
      return;
    } finally {
      lifetimeSignal.removeEventListener("abort", onLifetimeAbort);
      if (detailAbortRef.current === reqAbort) detailAbortRef.current = null;
    }
    if (lifetimeSignal.aborted || reqAbort.signal.aborted || gen !== detailReqGen.current || selectedDetailIdRef.current !== id) {
      return;
    }
    if (!outcome.ok) {
      const status: DetailState["status"] =
        outcome.failure === "targetMissing" ? "targetMissing"
          : outcome.failure === "denied" ? "denied"
            : outcome.failure === "incompatible" ? "incompatible"
              : outcome.failure === "busy" ? "busy"
                : "unavailable";
      setDetail(prev => ({
        id,
        status,
        memo: !options?.clearMemo && prev?.id === id ? prev.memo : undefined,
        refreshing: false,
        fromRecovery: options?.fromRecovery,
        errorMeta: outcome.errorMeta,
      }));
      return;
    }
    const loaded = outcome.value;
    setDetail({id: loaded.id, status: "ready", memo: loaded, refreshing: false});
    // Restore sparse unsaved edit draft for this Memo if present in per-tab draft storage.
    const storedDraft = recovery.getSnapshot().draft;
    setEditTitleInput(null);
    if (storedDraft && storedDraft.mode === "edit" && storedDraft.memoId === loaded.id) {
      const restoredTitle = storedDraft.title !== undefined
        ? normalizedEditTitleOverride(storedDraft.title, loaded.title, storedDraft.baseRowVersion === loaded.rowVersion)
        : undefined;
      const restoredBody = storedDraft.body !== undefined
        && !(storedDraft.baseRowVersion === loaded.rowVersion && storedDraft.body === loaded.body)
        ? storedDraft.body
        : undefined;
      if (restoredTitle !== undefined || restoredBody !== undefined) {
        setEditing(loaded.state === "open");
        setEditBaseRowVersion(storedDraft.baseRowVersion);
        setEditOverrides({
          ...(restoredTitle !== undefined ? {title: restoredTitle} : {}),
          ...(restoredBody !== undefined ? {body: restoredBody} : {}),
        });
        setRestoredDraft(true);
      } else {
        recovery.clearDraft();
        setEditing(false);
        setEditBaseRowVersion(loaded.rowVersion);
        setEditOverrides({});
        setRestoredDraft(false);
      }
    } else {
      setEditBaseRowVersion(loaded.rowVersion);
      setEditOverrides({});
      setRestoredDraft(false);
    }
  }, [client, invalidateDetailRequests, recovery]);

  const bootstrap = useCallback(async () => {
    const signal = lifetimeRef.current?.signal;
    if (!signal || signal.aborted) return;
    setAreaFailure(undefined);
    // Probe runtime.identity and project.list explicitly (zero Watch/polling).
    const [idOutcome, projOutcome] = await Promise.all([
      client.getIdentity(signal).catch(() => null),
      client.listProjects(signal).catch(() => null),
    ]);
    if (signal.aborted) return;
    if (idOutcome?.ok) {
      recovery.setInstallationId(idOutcome.value.installationId);
    }
    if (!projOutcome) return;
    if (!projOutcome.ok) {
      if (projOutcome.failure === "denied" || projOutcome.failure === "unavailable" || projOutcome.failure === "incompatible" || projOutcome.failure === "busy") {
        setAreaFailure(projOutcome.failure);
      } else {
        setAreaFailure("unavailable");
      }
      setAreaError(projOutcome.errorMeta);
      return;
    }
    setAreaError(undefined);
    const rows = projOutcome.value;
    setProjects(rows);
    setProjectsLoaded(true);

    const cur = filtersRef.current;
    let nextFilters = cur;
    if (!cur.allProjects) {
      const stillExists = cur.projectId && rows.some(r => r.project.id === cur.projectId);
      if (!stillExists) {
        const snapNow = recovery.getSnapshot();
        const unconsumedProject = snapNow.settlementSeq > snapNow.consumedSettlementSeq
          ? rows.find(r => r.project.id === snapNow.lastSettledMemo?.projectId)
          : undefined;
        const firstActive = unconsumedProject
          ?? rows.find(r => !r.project.archived && r.project.status !== "archived")
          ?? rows[0];
        nextFilters = {...cur, projectId: firstActive?.project.id ?? ""};
        setFilters(nextFilters);
      }
    }
    if (!draftProjectId && rows.length > 0) {
      const firstActive = rows.find(r => !r.project.archived && r.project.status !== "archived");
      if (firstActive) setDraftProjectId(firstActive.project.id);
    }
    void loadListPage(nextFilters);
    if (selectedDetailIdRef.current && detailRef.current) {
      void loadDetail(detailRef.current.id);
    }
  }, [client, draftProjectId, loadDetail, loadListPage, recovery]);

  // Run explicit bootstrap when Sorage becomes usable.
  const bootstrappedRef = useRef(false);
  useEffect(() => {
    if (health === "usable") {
      if (!bootstrappedRef.current) {
        bootstrappedRef.current = true;
        void bootstrap();
      }
    } else if (health !== "loading") {
      bootstrappedRef.current = false;
    }
  }, [health, bootstrap]);

  // Amendment 4: gate deep-link memo load on usable health + projectsLoaded.
  const appliedMemoRef = useRef("");
  useEffect(() => {
    if (!targetMemoId || health !== "usable" || !projectsLoaded) return;
    if (appliedMemoRef.current === targetMemoId) return;
    appliedMemoRef.current = targetMemoId;
    setCreating(false);
    setEditing(false);
    void loadDetail(targetMemoId);
  }, [targetMemoId, health, projectsLoaded, loadDetail]);

  const recoverMemos = useCallback(async () => {
    const res = await refetch();
    const row = res?.data?.tools.find(t => t.toolId === "sorage");
    const nextHealth = row?.registration?.enabled === false
      ? "disabled"
      : row?.health === "compatible" || row?.health === "registered"
        ? "usable"
        : undefined;
    if (nextHealth === "usable" && bootstrappedRef.current) {
      void bootstrap();
    }
  }, [refetch, bootstrap]);

  const recoveryUnavailable =
    health === "unavailable" ||
    (areaFailure === "unavailable" && (health === "usable" || health === "busy"));

  useUnavailableToolRecovery({
    unavailable: recoveryUnavailable,
    visible: docFocus !== "hidden",
    recover: recoverMemos,
    ...(recoveryBackoffMs ? {backoffMs: recoveryBackoffMs} : {}),
  });

  // React to confirmed settlement from MemoRecoveryController (both fresh execute & replay-only recovery,
  // including settlements completed while the user was on the Handoffs tab before switching back to Memos).
  const initialUnconsumedSeqRef = useRef(
    snap.settlementSeq > snap.consumedSettlementSeq ? snap.settlementSeq : 0,
  );
  useEffect(() => {
    if (snap.settlementSeq <= snap.consumedSettlementSeq) return;
    if (!projectsLoaded) return;
    const settled = snap.lastSettledMemo;
    const fromPriorMount = snap.settlementSeq === initialUnconsumedSeqRef.current;
    if (fromPriorMount) {
      initialUnconsumedSeqRef.current = 0;
    }
    recovery.markSettlementConsumed(snap.settlementSeq);
    if (!settled) return;
    const settledNotice = snap.lastSettledReplayed
      ? copy.actions.success.replayed
      : (snap.lastSettledOperation ? copy.actions.success[snap.lastSettledOperation] : recoveryFeedbackMessage(snap.feedback));
    const survivingDraft = recovery.getSnapshot().draft;
    const keepSurvivingEdit = Boolean(
      survivingDraft
      && survivingDraft.mode === "edit"
      && survivingDraft.memoId === settled.id,
    );
    setConflictActive(false);
    setActionError(undefined);
    setActionNotice(settledNotice);
    setCreating(false);
    if (keepSurvivingEdit && survivingDraft?.mode === "edit") {
      setEditBaseRowVersion(survivingDraft.baseRowVersion);
      setEditOverrides({
        ...(survivingDraft.title !== undefined ? {title: survivingDraft.title} : {}),
        ...(survivingDraft.body !== undefined ? {body: survivingDraft.body} : {}),
      });
      if (survivingDraft.title === undefined) {
        setEditTitleInput(null);
      }
      if (!snap.lastSettledWasRecovery && !fromPriorMount) {
        setEditing(settled.state === "open");
      }
    } else {
      setEditing(false);
      setEditOverrides({});
      setEditTitleInput(null);
      setRestoredDraft(false);
    }
    if (snap.lastSettledWasRecovery || fromPriorMount) {
      // Do NOT promote a historical replay-only receipt (or cross-tab settlement) to actionable current detail:
      // keep the historical confirmation banner separate and fetch fresh memo.get first.
      void loadDetail(settled.id, settled.projectId, {clearMemo: true, fromRecovery: true});
    } else {
      invalidateDetailRequests(settled.id);
      if (!keepSurvivingEdit) {
        setEditBaseRowVersion(settled.rowVersion);
      }
      setDetail({id: settled.id, status: "ready", memo: settled, refreshing: false});
    }
    if (!fromPriorMount) {
      void loadListPage(filtersRef.current);
    }
  }, [
    projectsLoaded,
    snap.settlementSeq,
    snap.consumedSettlementSeq,
    snap.lastSettledMemo,
    snap.lastSettledWasRecovery,
    snap.lastSettledReplayed,
    snap.lastSettledOperation,
    snap.feedback,
    recovery,
    invalidateDetailRequests,
    loadDetail,
    loadListPage,
  ]);

  // Surface retry conflict refusals triggered from MemoRecoveryBanner in the open detail pane too.
  useEffect(() => {
    if (snap.feedback.kind === "refused" && snap.feedback.fromRetry && snap.feedback.conflict) {
      setConflictActive(true);
      setActionError({message: copy.actions.conflictBanner, meta: snap.feedback.errorMeta});
    }
  }, [snap.feedback]);

  const area = useMemo(
    () => composeMemosArea(health, areaFailure, projectsLoaded),
    [health, areaFailure, projectsLoaded],
  );
  const toolsError = tools.isError
    ? extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")
    : undefined;

  const stopped = area === "loading" || area === "disabled" || area === "unregistered" || area === "absent" ||
    area === "remoteHidden" || area === "denied" || area === "incompatible" ||
    ((area === "unavailable" || area === "busy") && list.items.length === 0 && !projectsLoaded);

  const showDetailPane = wide || creating || Boolean(detail);
  const showListPane = wide || !showDetailPane;

  useEffect(() => {
    if (!showListPane || !restoreFocusId.current) return;
    const target = rowButtonRefs.current.get(restoreFocusId.current);
    restoreFocusId.current = undefined;
    target?.focus();
  }, [showListPane, list.items]);

  function applyFilters(next: MemoFilters) {
    setFilters(next);
    setActionNotice(undefined);
    setActionError(undefined);
    void loadListPage(next);
  }

  function handleQuerySubmit(event: FormEvent) {
    event.preventDefault();
    if (imeSearch.blocksSubmit()) return;
    const check = validateMemoQuery(queryInput);
    if (!check.valid) {
      setQueryError(copy.filters.queryInvalid);
      return;
    }
    setQueryError(undefined);
    applyFilters({...filters, query: queryInput});
  }

  function handleSelectMemo(id: string) {
    setCreating(false);
    setEditing(false);
    setEditTitleInput(null);
    setConflictActive(false);
    setActionNotice(undefined);
    setActionError(undefined);
    void loadDetail(id);
  }

  function handleOpenCreate() {
    invalidateDetailRequests(null);
    setDetail(undefined);
    setEditing(false);
    setEditOverrides({});
    setEditTitleInput(null);
    setEditBaseRowVersion(null);
    setConflictActive(false);
    setActionNotice(undefined);
    setActionError(undefined);
    setCreating(true);
    const stored = recovery.getSnapshot().draft;
    if (stored && stored.mode === "create") {
      setDraftProjectId(stored.projectId);
      setDraftTitle(stored.title);
      setDraftBody(stored.body);
      setRestoredDraft(true);
    } else {
      const defaultProj = !filters.allProjects && filters.projectId && !isProjectArchived(projects, filters.projectId)
        ? filters.projectId
        : (projects.find(r => !r.project.archived && r.project.status !== "archived")?.project.id ?? "");
      setDraftProjectId(defaultProj);
      setDraftTitle("");
      setDraftBody("");
      setRestoredDraft(false);
    }
  }

  function handleOpenEdit(memo: MemoDetail) {
    setCreating(false);
    setConflictActive(false);
    setActionNotice(undefined);
    setActionError(undefined);
    setEditing(true);
    setEditTitleInput(null);
    const stored = recovery.getSnapshot().draft;
    if (stored && stored.mode === "edit" && stored.memoId === memo.id) {
      const restoredTitle = stored.title !== undefined
        ? normalizedEditTitleOverride(stored.title, memo.title, stored.baseRowVersion === memo.rowVersion)
        : undefined;
      const restoredBody = stored.body !== undefined
        && !(stored.baseRowVersion === memo.rowVersion && stored.body === memo.body)
        ? stored.body
        : undefined;
      if (restoredTitle !== undefined || restoredBody !== undefined) {
        setEditBaseRowVersion(stored.baseRowVersion);
        setEditOverrides({
          ...(restoredTitle !== undefined ? {title: restoredTitle} : {}),
          ...(restoredBody !== undefined ? {body: restoredBody} : {}),
        });
        setRestoredDraft(true);
      } else {
        recovery.clearDraft();
        setEditBaseRowVersion(memo.rowVersion);
        setEditOverrides({});
        setRestoredDraft(false);
      }
    } else {
      setEditBaseRowVersion(memo.rowVersion);
      setEditOverrides({});
      setRestoredDraft(false);
    }
  }

  function persistCreateDraft(nextProjectId: string, nextTitle: string, nextBody: string) {
    if (nextTitle === "" && nextBody === "") {
      recovery.clearDraft();
      return;
    }
    recovery.saveDraft({
      mode: "create",
      projectId: nextProjectId,
      memoId: null,
      baseRowVersion: null,
      title: nextTitle,
      body: nextBody,
    });
  }

  function persistSparseEditDraft(memo: MemoDetail, baseVersion: number, nextOverrides: EditFieldOverrides) {
    setEditOverrides(nextOverrides);
    if (nextOverrides.title === undefined && nextOverrides.body === undefined) {
      recovery.clearDraft();
      setRestoredDraft(false);
      return;
    }
    recovery.saveDraft({
      mode: "edit",
      projectId: memo.projectId,
      memoId: memo.id,
      baseRowVersion: baseVersion,
      ...(nextOverrides.title !== undefined ? {title: nextOverrides.title} : {}),
      ...(nextOverrides.body !== undefined ? {body: nextOverrides.body} : {}),
    });
  }

  function handleEditTitleChange(memo: MemoDetail, next: string) {
    setEditTitleInput(next);
    const baseVersion = editBaseRowVersion ?? memo.rowVersion;
    const nextOverrides: EditFieldOverrides = {...editOverrides};
    const normalized = normalizedEditTitleOverride(next, memo.title, baseVersion === memo.rowVersion);
    if (normalized === undefined) {
      delete nextOverrides.title;
    } else {
      nextOverrides.title = normalized;
    }
    persistSparseEditDraft(memo, baseVersion, nextOverrides);
  }

  function handleEditBodyChange(memo: MemoDetail, next: string) {
    const baseVersion = editBaseRowVersion ?? memo.rowVersion;
    const nextOverrides: EditFieldOverrides = {...editOverrides};
    if (baseVersion === memo.rowVersion && next === memo.body) {
      delete nextOverrides.body;
    } else {
      nextOverrides.body = next;
    }
    persistSparseEditDraft(memo, baseVersion, nextOverrides);
  }

  function handleApplyDraftToLatest(memo: MemoDetail) {
    const nextOverrides: EditFieldOverrides = {};
    if (editOverrides.title !== undefined) {
      const normalized = normalizedEditTitleOverride(editOverrides.title, memo.title, true);
      if (normalized !== undefined) {
        nextOverrides.title = normalized;
      }
    }
    if (editOverrides.body !== undefined && editOverrides.body !== memo.body) {
      nextOverrides.body = editOverrides.body;
    }
    setEditTitleInput(null);
    setEditBaseRowVersion(memo.rowVersion);
    setConflictActive(false);
    setActionError(undefined);
    persistSparseEditDraft(memo, memo.rowVersion, nextOverrides);
  }

  function handleDiscardDraftUseLatest(memo: MemoDetail) {
    recovery.clearDraft();
    setEditBaseRowVersion(memo.rowVersion);
    setEditOverrides({});
    setEditTitleInput(null);
    setRestoredDraft(false);
    setConflictActive(false);
    setActionError(undefined);
  }

  async function runCreate() {
    const signal = lifetimeRef.current?.signal;
    if (!signal || signal.aborted) return;
    setActionNotice(undefined);
    setActionError(undefined);
    setConflictActive(false);
    const trimmedTitle = draftTitle.trim();
    const result = await recovery.startMutation(client, {
      operation: "add",
      projectId: draftProjectId,
      memoId: null,
      titlePreview: trimmedTitle,
      payload: {projectId: draftProjectId, title: trimmedTitle, body: draftBody},
    }, signal);
    if (result.kind === "refused") {
      setActionError({message: memoActionErrorText(result.failure), meta: result.errorMeta});
    } else if (result.kind === "identity_unavailable") {
      setActionError({message: copy.replayGate.messages.identityUnavailable, meta: result.errorMeta});
    }
  }

  async function runEdit(memo: MemoDetail) {
    const signal = lifetimeRef.current?.signal;
    if (!signal || signal.aborted) return;
    if (editBaseRowVersion !== null && editBaseRowVersion !== memo.rowVersion) return;
    setActionNotice(undefined);
    setActionError(undefined);
    setConflictActive(false);
    const titleChanged = editOverrides.title !== undefined && editOverrides.title.trim() !== memo.title.trim();
    const bodyChanged = editOverrides.body !== undefined && editOverrides.body !== memo.body;
    if (!titleChanged && !bodyChanged) return;
    const trimmedTitle = titleChanged ? editOverrides.title!.trim() : undefined;
    const payload: MemoUpdatePayload = {
      expectedRowVersion: memo.rowVersion,
      ...(trimmedTitle !== undefined ? {title: trimmedTitle} : {}),
      ...(bodyChanged ? {body: editOverrides.body!} : {}),
    };
    const result = await recovery.startMutation(client, {
      operation: "update",
      projectId: memo.projectId,
      memoId: memo.id,
      titlePreview: trimmedTitle ?? memo.title,
      payload,
    }, signal);
    if (result.kind === "refused") {
      if (result.conflict) {
        setConflictActive(true);
        setActionError({message: copy.actions.conflictBanner, meta: result.errorMeta});
      } else {
        setActionError({message: memoActionErrorText(result.failure), meta: result.errorMeta});
      }
    } else if (result.kind === "identity_unavailable") {
      setActionError({message: copy.replayGate.messages.identityUnavailable, meta: result.errorMeta});
    }
  }

  async function runStateTransition(memo: MemoDetail, operation: "done" | "dismiss" | "reopen") {
    const signal = lifetimeRef.current?.signal;
    if (!signal || signal.aborted) return;
    setActionNotice(undefined);
    setActionError(undefined);
    setConflictActive(false);
    const result = await recovery.startMutation(client, {
      operation,
      projectId: memo.projectId,
      memoId: memo.id,
      titlePreview: memo.title,
      payload: {expectedRowVersion: memo.rowVersion},
    }, signal);
    if (result.kind === "refused") {
      if (result.conflict) {
        setConflictActive(true);
        setActionError({message: copy.actions.conflictBanner, meta: result.errorMeta});
      } else {
        setActionError({message: memoActionErrorText(result.failure), meta: result.errorMeta});
      }
    } else if (result.kind === "identity_unavailable") {
      setActionError({message: copy.replayGate.messages.identityUnavailable, meta: result.errorMeta});
    }
  }

  const activeProjects = useMemo(
    () => projects.filter(row => !row.project.archived && row.project.status !== "archived"),
    [projects],
  );
  const activeMemo = detail?.memo;
  const activeMemoArchived = activeMemo ? isProjectArchived(projects, activeMemo.projectId) : false;
  const detailActionsDisabled = snap.writeBlocked || detail?.status !== "ready" || Boolean(detail?.refreshing);
  const editDraftDiverged = Boolean(editing && activeMemo && editBaseRowVersion !== null && editBaseRowVersion !== activeMemo.rowVersion);

  return <div className="memos-area" data-memos-state={area} data-memos-layout={wide ? "wide" : "narrow"}>
    <header className="memos-head">
      <h2>{copy.title}</h2>
      <button type="button" onClick={() => {
        void refetch();
        if (health === "usable") void bootstrap();
      }}>{copy.refresh}</button>
      {!stopped && <button type="button" className="read-primary-btn"
        disabled={snap.writeBlocked || activeProjects.length === 0}
        onClick={handleOpenCreate}>
        {copy.newMemo}
      </button>}
    </header>

    <div aria-live="polite" className="handoffs-banner">
      {area !== "ready" && ((area === "unavailable" || area === "denied" || area === "incompatible" || area === "busy")
        ? <div data-memos-area={area}><ErrorCard message={copy.state[area]} error={area === "unavailable" && toolsError ? toolsError : areaError} className="read-banner" /></div>
        : <p className="read-banner" role="status" data-memos-area={area}>{copy.state[area]}</p>)}
      <p className="handoffs-notice">{copy.boundaryNotice}</p>
    </div>

    {!stopped && <>
      <section className="memos-filters" aria-label={copy.filters.label}>
        <label className="read-field" htmlFor={projectFilterId}>
          <span>{copy.filters.project}</span>
          <select id={projectFilterId} value={filters.allProjects ? "" : filters.projectId}
            disabled={filters.allProjects || projects.length === 0}
            onChange={event => applyFilters({...filters, allProjects: false, projectId: event.target.value})}>
            <option value="">{copy.filters.projectChoose}</option>
            {projects.map(row => {
              const archived = row.project.archived || row.project.status === "archived";
              return <option key={row.project.id} value={row.project.id}>
                {(row.project.displayName || row.project.slug) + (archived ? copy.filters.archivedSuffix : "")}
              </option>;
            })}
          </select>
        </label>

        <label className="read-field" htmlFor={stateFilterId}>
          <span>{copy.filters.state}</span>
          <select id={stateFilterId} value={filters.state}
            onChange={event => applyFilters({...filters, state: event.target.value as MemoFilterState})}>
            {MEMO_FILTER_STATES.map(state => <option key={state} value={state}>{memoStateLabel(state)}</option>)}
          </select>
        </label>

        <label className="read-checkbox">
          <input type="checkbox" checked={filters.allProjects}
            onChange={event => {
              const allProjects = event.target.checked;
              const fallbackProject = filters.projectId || projectsRef.current[0]?.project.id || "";
              applyFilters({
                ...filters,
                allProjects,
                projectId: allProjects ? "" : fallbackProject,
              });
            }} />
          <span>{copy.filters.allProjects}</span>
        </label>

        <form className="memos-filters-search" onSubmit={handleQuerySubmit}
          onKeyDown={imeSearch.onKeyDown} onKeyUp={imeSearch.onKeyUp}>
          <label className="read-field" htmlFor={searchFilterId}>
            <span>{copy.filters.query}</span>
            <input id={searchFilterId} type="search" value={queryInput} placeholder={copy.filters.queryPlaceholder}
              onCompositionStart={imeSearch.onCompositionStart} onCompositionEnd={imeSearch.onCompositionEnd}
              onBlur={imeSearch.onInputBlur}
              onChange={event => { setQueryInput(event.target.value); setQueryError(undefined); }} />
          </label>
          <button type="submit" onClick={event => { if (event.detail > 0) imeSearch.explicitSubmit(); }}
            onKeyDown={imeSearch.onSubmitButtonKeyDown}>
            {copy.filters.apply}
          </button>
          {(queryInput !== "" || filters.query !== "") && <button type="button" onClick={() => {
            setQueryInput("");
            setQueryError(undefined);
            applyFilters({...filters, query: ""});
          }}>
            {copy.filters.clearQuery}
          </button>}
        </form>
        {queryError && <p className="read-error" role="alert">{queryError}</p>}
      </section>

      {projectsLoaded && projects.length === 0 ? <p className="handoffs-notice" data-memos-no-projects="true">
        {copy.noProjects}
      </p> : <div className="handoffs-split">
        {showListPane && <section className="handoffs-list-pane" aria-label={copy.title} data-memos-list-status={list.status}>
          {list.status === "idle" && <p className="handoffs-notice">{copy.selectProjectPrompt}</p>}
          {list.status === "loading" && list.items.length === 0 && <p role="status">{copy.state.loading}</p>}
          {list.status === "empty" && <p className="handoffs-notice" data-memos-empty="true">{copy.empty}</p>}
          {(list.status === "unavailable" || list.status === "denied" || list.status === "incompatible" || list.status === "busy") &&
            <ErrorCard message={copy.state[list.status]} error={list.errorMeta} className="read-banner" />}
          {list.status === "error" && list.errorText && <ErrorCard message={list.errorText} error={list.errorMeta} />}

          {list.items.length > 0 && <ul className="handoffs-list">
            {list.items.map(row => {
              const selected = !creating && detail?.id === row.id;
              return <li key={row.id}>
                <button type="button" className="handoffs-row-btn" aria-current={selected ? "true" : undefined}
                  ref={el => {
                    if (el) rowButtonRefs.current.set(row.id, el);
                    else rowButtonRefs.current.delete(row.id);
                  }}
                  onClick={() => handleSelectMemo(row.id)}>
                  <div className="handoffs-row-head">
                    <span className="handoffs-row-title"><UntrustedText text={row.title} /></span>
                    <span className={memoStateTone(row.state)}>{memoStateLabel(row.state)}</span>
                  </div>
                  <div className="handoffs-row-meta">
                    <span><UntrustedText text={projectLabel(projects, row.projectId, row.projectDisplayName, row.projectSlug)} /></span>
                    <span>v{row.rowVersion}</span>
                    <Timestamp value={row.updatedAt} />
                  </div>
                  {row.bodyPreview && <p className="memos-preview">
                    <UntrustedText text={row.bodyPreview + (row.bodyPreviewTruncated ? "…" : "")} />
                  </p>}
                </button>
              </li>;
            })}
          </ul>}

          {list.nextCursor && <button type="button" disabled={list.loadingMore}
            onClick={() => void loadListPage(filters, list.nextCursor!)}>
            {list.loadingMore ? copy.loadingMore : copy.more}
          </button>}
        </section>}

        {showDetailPane && <section className="handoffs-detail-pane" aria-label={copy.detail.metadata}>
          {creating ? <article className="handoffs-detail-card" data-memo-editor="create">
            <header className="handoffs-detail-head">
              <h3>{copy.editor.createTitle}</h3>
              {!wide && <button type="button" onClick={() => setCreating(false)}>{copy.closeDetail}</button>}
            </header>
            {actionError && <ErrorCard message={actionError.message} error={actionError.meta} />}
            {activeProjects.length === 0 ? <p className="handoffs-notice">{copy.editor.noActiveProject}</p>
              : <MemoEditorForm
                mode="create"
                projects={projects}
                projectId={draftProjectId}
                memo={null}
                title={draftTitle}
                body={draftBody}
                writeBlocked={snap.writeBlocked}
                inFlight={snap.inFlight}
                restoredDraft={restoredDraft}
                onProjectChange={next => {
                  setDraftProjectId(next);
                  persistCreateDraft(next, draftTitle, draftBody);
                }}
                onTitleChange={next => {
                  setDraftTitle(next);
                  persistCreateDraft(draftProjectId, next, draftBody);
                }}
                onBodyChange={next => {
                  setDraftBody(next);
                  persistCreateDraft(draftProjectId, draftTitle, next);
                }}
                onSubmit={() => void runCreate()}
                onCancel={() => setCreating(false)}
                onDiscardDraft={() => {
                  recovery.clearDraft();
                  setDraftTitle("");
                  setDraftBody("");
                  setRestoredDraft(false);
                }}
              />}
          </article> : detail ? <article className="handoffs-detail-card" data-memo-detail={detail.id}
            data-memo-detail-status={detail.status}>
            <header className="handoffs-detail-head">
              <h3>{activeMemo ? <UntrustedText text={activeMemo.title} /> : <UntrustedText text={detail.id} />}</h3>
              <div className="handoffs-actions-bar">
                <button type="button" disabled={detail.refreshing}
                  onClick={() => {
                    setConflictActive(false);
                    setActionError(undefined);
                    void loadDetail(detail.id);
                  }}>
                  {copy.refreshLatest}
                </button>
                {!wide && <button type="button" onClick={() => {
                  restoreFocusId.current = detail.id;
                  invalidateDetailRequests(null);
                  setDetail(undefined);
                  setEditing(false);
                  setEditTitleInput(null);
                }}>{copy.closeDetail}</button>}
              </div>
            </header>

            {actionNotice && !activeMemo && <p role="status" data-memo-action-status="ok">{actionNotice}</p>}
            {detail.status === "loading" && !activeMemo && <p role="status">
              {detail.fromRecovery ? copy.detail.refreshingAfterRecovery : copy.detail.loading}
            </p>}
            {(detail.status === "targetMissing" || detail.status === "unavailable" || detail.status === "denied" || detail.status === "incompatible" || detail.status === "busy") &&
              <ErrorCard message={copy.detail[detail.status]} error={detail.errorMeta} className="read-banner" />}
            {detail.status !== "ready" && detail.status !== "loading" && <div className="handoffs-actions-bar">
              <button type="button" disabled={detail.refreshing}
                onClick={() => void loadDetail(detail.id, activeMemo?.projectId, {clearMemo: !activeMemo, fromRecovery: detail.fromRecovery})}>
                {copy.detail.retryRefresh}
              </button>
            </div>}

            {activeMemo && <>
              <div className="handoffs-badges">
                <span className={memoStateTone(activeMemo.state)} data-memo-state={activeMemo.state}>
                  {memoStateLabel(activeMemo.state)}
                </span>
              </div>

              <dl className="handoffs-fields">
                <dt>{copy.detail.id}</dt><dd className="handoffs-mono"><UntrustedText text={activeMemo.id} /></dd>
                <dt>{copy.detail.project}</dt><dd><UntrustedText text={projectLabel(projects, activeMemo.projectId)} /></dd>
                <dt>{copy.detail.rowVersion}</dt><dd data-memo-row-version={String(activeMemo.rowVersion)}>{activeMemo.rowVersion}</dd>
                <dt>{copy.detail.createdAt}</dt><dd><Timestamp value={activeMemo.createdAt} /></dd>
                <dt>{copy.detail.updatedAt}</dt><dd><Timestamp value={activeMemo.updatedAt} /></dd>
                <dt>{copy.detail.closedAt}</dt><dd>{activeMemo.closedAt ? <Timestamp value={activeMemo.closedAt} /> : copy.detail.notClosed}</dd>
              </dl>

              <CorrelationLinks
                client={clients.correlation}
                request={{tool: "sorage", kind: "memo", record_id: activeMemo.id, active_tool: "sorage"}}
                enabled={Boolean(clients.correlation && detail?.status === "ready" && activeMemo)}
                navigate={navigate}
              />

              {activeMemoArchived && <p className="read-banner" role="note">{copy.detail.archivedNotice}</p>}

              <section className="handoffs-section" aria-label={copy.actions.heading}>
                <h4>{copy.actions.heading}</h4>
                {actionNotice && <p role="status" data-memo-action-status="ok">{actionNotice}</p>}
                {conflictActive && <div data-memo-conflict="true">
                  <ErrorCard message={copy.actions.conflictBanner} error={actionError?.meta} className="read-banner">
                    <button type="button" disabled={detail.refreshing}
                      onClick={() => {
                        setConflictActive(false);
                        setActionError(undefined);
                        void loadDetail(activeMemo.id);
                      }}>
                      {copy.refreshLatest}
                    </button>
                  </ErrorCard>
                </div>}
                {actionError && !conflictActive && <ErrorCard message={actionError.message} error={actionError.meta} />}

                {activeMemo.state === "open" ? <div className="handoffs-actions-bar">
                  <button type="button" disabled={detailActionsDisabled || editing}
                    onClick={() => handleOpenEdit(activeMemo)}>
                    {copy.actions.edit}
                  </button>
                  <button type="button" className="read-primary-btn" disabled={detailActionsDisabled}
                    onClick={() => void runStateTransition(activeMemo, "done")}>
                    {copy.actions.done}
                  </button>
                  <button type="button" disabled={detailActionsDisabled}
                    onClick={() => void runStateTransition(activeMemo, "dismiss")}>
                    {copy.actions.dismiss}
                  </button>
                </div> : <>
                  <p className="handoffs-notice" data-memo-closed-readonly="true">{copy.detail.closedReadOnly}</p>
                  <div className="handoffs-actions-bar">
                    <button type="button" className="read-primary-btn"
                      disabled={detailActionsDisabled || activeMemoArchived}
                      onClick={() => void runStateTransition(activeMemo, "reopen")}>
                      {copy.actions.reopen}
                    </button>
                  </div>
                </>}
              </section>

              {activeMemo.state === "open" && editing ? <section className="handoffs-section" data-memo-editor="edit">
                <MemoEditorForm
                  mode="edit"
                  projects={projects}
                  projectId={activeMemo.projectId}
                  memo={activeMemo}
                  title={editTitleInput ?? editOverrides.title ?? activeMemo.title}
                  body={editOverrides.body ?? activeMemo.body}
                  editTitleDirty={editOverrides.title !== undefined}
                  editTitleTouched={editTitleInput !== null}
                  editBodyDirty={editOverrides.body !== undefined}
                  draftDiverged={editDraftDiverged}
                  draftBaseRowVersion={editBaseRowVersion}
                  writeBlocked={snap.writeBlocked || detail.status !== "ready"}
                  inFlight={snap.inFlight}
                  restoredDraft={restoredDraft}
                  onTitleChange={next => handleEditTitleChange(activeMemo, next)}
                  onBodyChange={next => handleEditBodyChange(activeMemo, next)}
                  onSubmit={() => void runEdit(activeMemo)}
                  onCancel={() => { setEditing(false); setEditTitleInput(null); }}
                  onDiscardDraft={() => handleDiscardDraftUseLatest(activeMemo)}
                  onApplyDraftToLatest={() => handleApplyDraftToLatest(activeMemo)}
                  onDiscardUseLatest={() => handleDiscardDraftUseLatest(activeMemo)}
                />
              </section> : <section className="handoffs-section" aria-label={copy.detail.body}>
                <h4>{copy.detail.body}</h4>
                <div className="handoffs-body-box" data-memo-body="true">
                  {activeMemo.body ? <SafeMarkdown text={activeMemo.body} /> : <p className="handoffs-notice">{copy.detail.emptyBody}</p>}
                </div>
              </section>}
            </>}
          </article> : <p className="handoffs-notice">{copy.selectHint}</p>}
        </section>}
      </div>}
    </>}
  </div>;
}
