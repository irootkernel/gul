import {useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent, type KeyboardEvent, type MouseEvent} from "react";
import {AuthFailure} from "./auth-client";
import {ObservedAt, ResyncNotice, Timestamp} from "./cockpit-observation";
import {CorrelationLinks} from "./components/correlation-links";
import {ErrorCard, extractConnectErrorMetadata, type ObservedErrorMetadata} from "./components/error-card";
import {PageHeader} from "./components/page-header";
import type {CorrelationClient} from "./correlation-client";
import {useDocumentFocus} from "./hooks/use-document-focus";
import {useWideLayout} from "./hooks/use-wide-layout";
import {handoffsCopy as copy, ko} from "./i18n/ko";
import {useImeSubmitGuard} from "./ime-submit";
import type {ReadClients} from "./read-clients";
import type {CockpitDeepLink} from "./read-router";
import {SafeMarkdown} from "./safe-markdown";
import {toolHealthState, useToolHealth, useUnavailableToolRecovery, type ToolHealthState} from "./tool-health";
import {UntrustedText} from "./untrusted-text";
import {artifactIdentityMatches, type HandoffDownloadResult, type HandoffFailureKind, type HandoffOutcome} from "./handoffs-client";
import {
  artifactsDisagree,
  classifyArtifactPreview,
  composeHandoffsArea,
  defaultHandoffFilters,
  formatByteSize,
  HANDOFF_REVIEW_STATES,
  isDefaultHandoffFilters,
  isHandoffDeleted,
  isHandoffDeletionPending,
  isHandoffTerminalReview,
  MAX_INLINE_ARTIFACT_BYTES,
  safeDownloadFilename,
  type Handoff,
  type HandoffArtifact,
  type HandoffFilters,
  type HandoffMutationOutcome,
  type HandoffReviewNote,
  type HandoffsAreaState,
  type SorageProjectRow,
} from "./handoffs-model";
import {HandoffsWatch, initialHandoffsState, type HandoffDetailState, type HandoffsState} from "./handoffs-watch";
import {MemoRecoveryController} from "./memos-recovery";
import {MemoRecoveryBanner, MemosView} from "./memos-view";
import {ChannelsView} from "./channels-view";

const healthInterval = 10_000;

function localizeToken(map: Record<string, string>, value: string) {
  return Object.hasOwn(map, value) ? map[value]! : <UntrustedText text={value} />;
}

function projectLabel(projects: readonly SorageProjectRow[], id: string | null, slug: string | null, senderKind?: string | null): string {
  const match = projects.find(row => (id && row.project.id === id) || (slug && row.project.slug === slug));
  if (match) return match.project.displayName || match.project.slug;
  if (slug) return slug;
  if (id) return id;
  if (senderKind === "unregistered_workspace" || senderKind === "unregistered") return copy.badges.unregisteredSender;
  if (senderKind === "user") return copy.badges.userSender;
  return "—";
}

function reviewStateLabel(state: string): string {
  return copy.reviewStates[state] ?? state;
}

function commentPurposeLabel(purpose: string | null): string {
  if (!purpose) return "—";
  return copy.commentPurposes[purpose] ?? purpose;
}

function canRemoveHandoffReviewNote(
  handoff: Handoff,
  reviewNote: HandoffReviewNote | null | undefined,
): boolean {
  return !isHandoffTerminalReview(handoff) &&
    !isHandoffDeleted(handoff) &&
    (handoff.comment != null || handoff.hasReviewNote || reviewNote != null);
}

function isDestructiveActionEligible(
  action: DestructiveActionKind,
  handoff: Handoff,
  reviewNote: HandoffReviewNote | null | undefined,
): boolean {
  if (isHandoffDeleted(handoff)) return false;
  switch (action) {
    case "deletion_approve":
      return isHandoffDeletionPending(handoff) && isHandoffTerminalReview(handoff);
    case "deletion_reject":
      return isHandoffDeletionPending(handoff);
    case "review_note_remove":
      return canRemoveHandoffReviewNote(handoff, reviewNote);
  }
}

function reviewStateTone(state: string): string {
  if (state === "accepted") return "handoffs-badge handoffs-badge--accent";
  if (state === "declined" || state === "deletion_requested" || state === "deleted" || state === "changes_requested") {
    return "handoffs-badge handoffs-badge--attention";
  }
  return "handoffs-badge";
}

function triggerBlobDownload(bytes: Uint8Array, filename: string) {
  const copyBytes = new Uint8Array(bytes.byteLength);
  copyBytes.set(bytes);
  const blob = new Blob([copyBytes], {type: "application/octet-stream"});
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.rel = "noopener";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export type InlineBodyState = {
  key: string;
  mode: "markdown" | "plain";
  text: string;
};

export type DestructiveActionKind = "deletion_approve" | "deletion_reject" | "review_note_remove";
export type DestructiveConfirmState = {
  action: DestructiveActionKind;
  handoffId: string;
  rowVersion: number;
};
export type InlineActionFormKind = "decline";

export type HandoffActionFeedback = {
  status?: string | undefined;
  warning?: string | undefined;
  error?: string | undefined;
  errorMeta?: ObservedErrorMetadata | undefined;
  conflict?: boolean | undefined;
  stepUp?: "required" | "verified" | undefined;
};

function actionErrorText(failure: HandoffFailureKind, code = ""): string {
  switch (failure) {
    case "conflict": return copy.actions.errors.conflict!;
    case "stateConflict": return (code && copy.actions.stateErrors[code]) || copy.actions.errors.stateConflict!;
    case "transferFailed": return copy.detail.transferFailedError;
    case "pinnedConfirmRequired": return copy.actions.errors.pinnedConfirmRequired!;
    case "denied": return copy.actions.errors.denied!;
    case "stepUpRequired": return copy.actions.errors.stepUpUnavailable!;
    case "targetMissing": return copy.actions.errors.targetMissing!;
    case "fixRequest": return copy.actions.errors.fixRequest!;
    case "busy": return copy.actions.errors.busy!;
    case "incompatible": return copy.actions.errors.incompatible!;
    case "operatorRepair": return copy.actions.errors.operatorRepair!;
    default: return copy.actions.errors.unavailable!;
  }
}

function reviewNoteErrorText(failure?: HandoffFailureKind): string {
  if (failure === "busy") return copy.detail.reviewNoteBusy;
  if (failure === "denied" || failure === "stepUpRequired") return copy.detail.reviewNoteDenied;
  return copy.detail.reviewNoteError;
}

export type HandoffsObservationProps = {
  area: HandoffsAreaState;
  state: HandoffsState;
  correlationClient?: CorrelationClient | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  toolsError?: ObservedErrorMetadata | undefined;
  wide: boolean;
  onRefresh: () => void;
  onFilterChange: (next: HandoffFilters) => void;
  onMore: () => void;
  onSelect: (id: string | undefined) => void;
  onRefreshDetail: () => void;
  bodyState?: InlineBodyState | undefined;
  bodyBusy: boolean;
  bodyNotice?: string | undefined;
  bodyError?: string | {message: string; meta?: ObservedErrorMetadata | undefined} | undefined;
  onLoadBody: (handoff: Handoff, artifact: HandoffArtifact | null) => void;
  onDownloadAttachment: (handoff: Handoff, artifact: HandoffArtifact | null) => void;
  actionBusy: boolean;
  actionFeedback: HandoffActionFeedback;
  openForm?: InlineActionFormKind | undefined;
  onOpenForm: (form: InlineActionFormKind | undefined) => void;
  confirmAction?: DestructiveConfirmState | undefined;
  onConfirmAction: (confirm: DestructiveConfirmState | undefined) => void;
  canStepUp: boolean;
  onAccept: (handoff: Handoff) => void;
  onDecline: (handoff: Handoff, reason: string) => void;
  onPin: (handoff: Handoff, pinned: boolean) => void;
  onArchive: (handoff: Handoff, archived: boolean) => void;
  onDeletionRequest: (handoff: Handoff) => void;
  onDeletionApprove: (handoff: Handoff, confirmedRowVersion: number, confirmPinned: boolean) => void;
  onDeletionReject: (handoff: Handoff, confirmedRowVersion: number, reason: string) => void;
  onRemoveReviewNote: (handoff: Handoff, confirmedRowVersion: number) => void;
  onStepUp: (password: string) => Promise<void>;
};

function HandoffFilterBar({filters, projects, onChange}: {
  filters: HandoffFilters;
  projects: readonly SorageProjectRow[];
  onChange: (next: HandoffFilters) => void;
}) {
  const stateId = useId();
  const senderId = useId();
  const recipientId = useId();
  const showReset = !isDefaultHandoffFilters(filters);

  return <section className="handoffs-filters" aria-label={copy.filters.label}>
    <label className="read-field" htmlFor={stateId}>
      <span>{copy.filters.state}</span>
      <select id={stateId} value={filters.state} onChange={event => onChange({...filters, state: event.target.value})}>
        <option value="">{copy.filters.stateAll}</option>
        {HANDOFF_REVIEW_STATES.map(value => <option key={value} value={value}>{reviewStateLabel(value)}</option>)}
      </select>
    </label>
    <label className="read-field" htmlFor={senderId}>
      <span>{copy.filters.sender}</span>
      <select id={senderId} value={filters.sender} onChange={event => onChange({...filters, sender: event.target.value})}>
        <option value="">{copy.filters.senderAll}</option>
        {projects.map(row => <option key={row.project.id} value={row.project.slug}>{row.project.displayName || row.project.slug}</option>)}
      </select>
    </label>
    <label className="read-field" htmlFor={recipientId}>
      <span>{copy.filters.recipient}</span>
      <select id={recipientId} value={filters.recipient} onChange={event => onChange({...filters, recipient: event.target.value})}>
        <option value="">{copy.filters.recipientAll}</option>
        {projects.map(row => <option key={row.project.id} value={row.project.slug}>{row.project.displayName || row.project.slug}</option>)}
      </select>
    </label>
    <div className="handoffs-filters-checks">
      <label className="read-checkbox">
        <input type="checkbox" checked={filters.includeArchived} onChange={event => onChange({...filters, includeArchived: event.target.checked})} />
        <span>{copy.filters.includeArchived}</span>
      </label>
      <label className="read-checkbox">
        <input type="checkbox" checked={filters.includeDeleted} onChange={event => onChange({...filters, includeDeleted: event.target.checked})} />
        <span>{copy.filters.includeDeleted}</span>
      </label>
      {showReset && <button type="button" onClick={() => onChange(defaultHandoffFilters)}>{copy.filters.reset}</button>}
    </div>
  </section>;
}

function HandoffDetailPane({
  detail,
  liveRow,
  projects,
  wide,
  correlationClient,
  navigate,
  onClose,
  onRefreshDetail,
  bodyState,
  bodyBusy,
  bodyNotice,
  bodyError,
  onLoadBody,
  onDownloadAttachment,
  actionBusy,
  actionFeedback,
  openForm,
  onOpenForm,
  confirmAction,
  onConfirmAction,
  canStepUp,
  onAccept,
  onDecline,
  onPin,
  onArchive,
  onDeletionRequest,
  onDeletionApprove,
  onDeletionReject,
  onRemoveReviewNote,
  onStepUp,
}: {
  detail: HandoffDetailState;
  liveRow?: Handoff | undefined;
  projects: readonly SorageProjectRow[];
  wide: boolean;
  correlationClient?: CorrelationClient | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  onClose: () => void;
  onRefreshDetail: () => void;
  bodyState?: InlineBodyState | undefined;
  bodyBusy: boolean;
  bodyNotice?: string | undefined;
  bodyError?: string | {message: string; meta?: ObservedErrorMetadata | undefined} | undefined;
  onLoadBody: (handoff: Handoff, artifact: HandoffArtifact | null) => void;
  onDownloadAttachment: (handoff: Handoff, artifact: HandoffArtifact | null) => void;
  actionBusy: boolean;
  actionFeedback: HandoffActionFeedback;
  openForm?: InlineActionFormKind | undefined;
  onOpenForm: (form: InlineActionFormKind | undefined) => void;
  confirmAction?: DestructiveConfirmState | undefined;
  onConfirmAction: (confirm: DestructiveConfirmState | undefined) => void;
  canStepUp: boolean;
  onAccept: (handoff: Handoff) => void;
  onDecline: (handoff: Handoff, reason: string) => void;
  onPin: (handoff: Handoff, pinned: boolean) => void;
  onArchive: (handoff: Handoff, archived: boolean) => void;
  onDeletionRequest: (handoff: Handoff) => void;
  onDeletionApprove: (handoff: Handoff, confirmedRowVersion: number, confirmPinned: boolean) => void;
  onDeletionReject: (handoff: Handoff, confirmedRowVersion: number, reason: string) => void;
  onRemoveReviewNote: (handoff: Handoff, confirmedRowVersion: number) => void;
  onStepUp: (password: string) => Promise<void>;
}) {
  const ime = useImeSubmitGuard();
  const [declineReason, setDeclineReason] = useState("");
  const [declineValidationError, setDeclineValidationError] = useState<string>();
  const [deleteRejectReason, setDeleteRejectReason] = useState("");
  const [confirmPinnedChecked, setConfirmPinnedChecked] = useState(false);
  const passwordInput = useRef<HTMLInputElement>(null);

  const handoff = detail.handoff;
  const artifactMismatch = Boolean(detail.artifactMismatch) ||
    artifactsDisagree(handoff?.currentArtifact, detail.artifact);
  const contentActionsBlocked = artifactMismatch || detail.status === "loading" || detail.refreshing;
  const artifact = artifactMismatch
    ? (handoff?.currentArtifact ?? null)
    : (detail.artifact !== undefined ? detail.artifact : handoff?.currentArtifact ?? null);
  const expectedSha = handoff?.currentArtifact?.sha256 ?? artifact?.sha256 ?? "";
  const previewMode = classifyArtifactPreview(artifact);
  const bodyKey = handoff ? `${handoff.id}:${handoff.revision}:${expectedSha}` : "";
  const activeBody = !artifactMismatch && bodyState && bodyState.key === bodyKey ? bodyState : undefined;
  const deleted = handoff ? isHandoffDeleted(handoff) : false;
  const deletionPending = handoff ? isHandoffDeletionPending(handoff) : false;
  const terminalReview = handoff ? isHandoffTerminalReview(handoff) : false;
  const hasActiveReviewNote = Boolean(detail.reviewNote) || Boolean(handoff?.hasReviewNote);
  const canRemoveReviewNote = Boolean(handoff) && canRemoveHandoffReviewNote(handoff!, detail.reviewNote);
  const activeConfirm = confirmAction &&
    handoff &&
    confirmAction.handoffId === handoff.id &&
    confirmAction.rowVersion === handoff.rowVersion &&
    (!liveRow || liveRow.rowVersion === confirmAction.rowVersion) &&
    isDestructiveActionEligible(confirmAction.action, handoff, detail.reviewNote)
    ? confirmAction
    : undefined;

  useEffect(() => {
    setDeclineReason("");
    setDeclineValidationError(undefined);
    setDeleteRejectReason("");
    setConfirmPinnedChecked(false);
  }, [detail.id, handoff?.rowVersion, openForm, activeConfirm?.action, activeConfirm?.handoffId, activeConfirm?.rowVersion]);

  function submitDecline(event: FormEvent) {
    event.preventDefault();
    if (!handoff || actionBusy || ime.blocksSubmit()) return;
    const trimmed = declineReason.trim();
    if (!trimmed) {
      setDeclineValidationError(copy.actions.errors.declineReasonRequired);
      return;
    }
    setDeclineValidationError(undefined);
    onDecline(handoff, trimmed);
  }

  async function submitStepUp(event: FormEvent) {
    event.preventDefault();
    if (!canStepUp || actionBusy || !passwordInput.current || ime.blocksSubmit()) return;
    const secret = passwordInput.current.value;
    passwordInput.current.value = "";
    if (!secret) return;
    await onStepUp(secret);
  }

  return <article className="handoffs-detail-card" data-handoff-detail={detail.id} data-handoff-detail-status={detail.status}>
    <header className="handoffs-detail-head">
      <h3>{handoff ? <UntrustedText text={handoff.title || handoff.id} /> : <UntrustedText text={detail.id} />}</h3>
      <div className="handoffs-actions-bar">
        <button type="button" disabled={detail.refreshing} onClick={onRefreshDetail}>{copy.refreshLatest}</button>
        {!wide && <button type="button" onClick={onClose}>{copy.closeDetail}</button>}
      </div>
    </header>

    {detail.status === "loading" && !handoff && <p role="status">{copy.detail.loading}</p>}
    {(detail.status === "targetMissing" || detail.status === "unavailable" || detail.status === "denied" || detail.status === "incompatible" || detail.status === "busy") &&
      <ErrorCard message={copy.detail[detail.status]} error={detail.error} className="read-banner" />}
    {detail.stale && <p className="read-banner" role="status" data-handoff-stale="true">{copy.detail.staleNotice}</p>}

    {handoff && <>
      <section className="handoffs-section" aria-label={copy.detail.metadata}>
        <h4>{copy.detail.metadata}</h4>
        <div className="handoffs-badges">
          <span className={reviewStateTone(handoff.reviewState)} data-handoff-review-state={handoff.reviewState}>
            {reviewStateLabel(handoff.reviewState)}
          </span>
          {handoff.pinned && <span className="handoffs-badge">{copy.badges.pinned}</span>}
          {handoff.archivedAt && <span className="handoffs-badge">{copy.badges.archived}</span>}
          {deletionPending && <span className="handoffs-badge handoffs-badge--attention">{copy.badges.pendingDeletion}</span>}
          {deleted && <span className="handoffs-badge handoffs-badge--attention">{copy.badges.deleted}</span>}
          {hasActiveReviewNote && <span className="handoffs-badge">{copy.badges.hasReviewNote}</span>}
          {!hasActiveReviewNote && handoff.comment && <span className="handoffs-badge">{copy.badges.hasComment}</span>}
        </div>
        <dl className="handoffs-fields">
          <dt>{copy.detail.id}</dt><dd className="handoffs-mono"><UntrustedText text={handoff.id} /></dd>
          <dt>{copy.detail.sender}</dt><dd><UntrustedText text={projectLabel(projects, handoff.senderProjectId, handoff.senderProjectSlug, handoff.senderKind)} /></dd>
          <dt>{copy.detail.recipient}</dt><dd><UntrustedText text={projectLabel(projects, handoff.recipientProjectId, handoff.recipientProjectSlug)} /></dd>
          <dt>{copy.detail.revision}</dt><dd data-handoff-revision={String(handoff.revision)}>{handoff.revision}</dd>
          <dt>{copy.detail.rowVersion}</dt><dd data-handoff-row-version={String(handoff.rowVersion)}>{handoff.rowVersion}</dd>
          {handoff.nextActors && (handoff.nextActors.reviewNextActor || handoff.nextActors.administrativeNextActor) && <>
            <dt>{copy.detail.nextActors}</dt>
            <dd>
              {handoff.nextActors.reviewNextActor && <span>{copy.detail.reviewActor}: {localizeToken(copy.actorKinds, handoff.nextActors.reviewNextActor)}</span>}
              {handoff.nextActors.reviewNextActor && handoff.nextActors.administrativeNextActor && " · "}
              {handoff.nextActors.administrativeNextActor && <span>{copy.detail.adminActor}: {localizeToken(copy.actorKinds, handoff.nextActors.administrativeNextActor)}</span>}
            </dd>
          </>}
          <dt>{copy.detail.firstFetchedAt}</dt>
          <dd data-handoff-first-fetched={handoff.firstFetchedAt ?? ""}>
            {handoff.firstFetchedAt ? <Timestamp value={handoff.firstFetchedAt} /> : copy.detail.unread}
          </dd>
          {handoff.read && <>
            <dt>{copy.detail.readStatus}</dt>
            <dd>
              {handoff.read.status ? localizeToken(copy.readStates, handoff.read.status) : "—"}
              {handoff.read.readAt && <> (<Timestamp value={handoff.read.readAt} />)</>}
            </dd>
          </>}
          {handoff.processing && <>
            <dt>{copy.detail.processingStatus}</dt>
            <dd>{handoff.processing.status ? localizeToken(copy.processingStates, handoff.processing.status) : "—"}</dd>
          </>}
          <dt>{copy.detail.createdAt}</dt><dd><Timestamp value={handoff.createdAt} /></dd>
          <dt>{copy.detail.updatedAt}</dt><dd><Timestamp value={handoff.updatedAt} /></dd>
          {handoff.archivedAt && <><dt>{copy.detail.archivedAt}</dt><dd><Timestamp value={handoff.archivedAt} /></dd></>}
          {handoff.deletedAt && <><dt>{copy.detail.deletedAt}</dt><dd><Timestamp value={handoff.deletedAt} /></dd></>}
        </dl>
      </section>

      <CorrelationLinks
        client={correlationClient}
        request={{tool: "sorage", kind: "handoff", record_id: handoff.id, active_tool: "sorage"}}
        enabled={Boolean(correlationClient && detail.status === "ready" && handoff)}
        navigate={navigate}
      />

      <section className="handoffs-section" aria-label={copy.actions.heading}>
        <h4>{copy.actions.heading}</h4>
        {actionFeedback.status && <p role="status" data-handoff-action-status="ok">{actionFeedback.status}</p>}
        {actionFeedback.warning && <p className="read-banner" role="status"><UntrustedText text={actionFeedback.warning} /></p>}
        {actionFeedback.conflict && <div data-handoff-conflict="true">
          <ErrorCard message={actionFeedback.error || copy.actions.errors.conflict!} error={actionFeedback.errorMeta} className="read-banner">
            <button type="button" disabled={detail.refreshing} onClick={onRefreshDetail}>{copy.refreshLatest}</button>
          </ErrorCard>
        </div>}
        {actionFeedback.error && !actionFeedback.conflict && <ErrorCard message={actionFeedback.error} error={actionFeedback.errorMeta} />}

        <div className="handoffs-actions-bar">
          {!deleted && <>
            <button type="button" className="read-primary-btn" disabled={actionBusy || terminalReview || hasActiveReviewNote} onClick={() => onAccept(handoff)}>
              {copy.actions.accept}
            </button>
            <button type="button" disabled={actionBusy || terminalReview} aria-expanded={openForm === "decline"}
              onClick={() => onOpenForm(openForm === "decline" ? undefined : "decline")}>
              {copy.actions.decline}
            </button>
          </>}
          {handoff.pinned
            ? <button type="button" disabled={actionBusy} onClick={() => onPin(handoff, false)}>{copy.actions.unpin}</button>
            : <button type="button" disabled={actionBusy} onClick={() => onPin(handoff, true)}>{copy.actions.pin}</button>}
          {handoff.archivedAt
            ? <button type="button" disabled={actionBusy} onClick={() => onArchive(handoff, false)}>{copy.actions.unarchive}</button>
            : <button type="button" disabled={actionBusy || !terminalReview} onClick={() => onArchive(handoff, true)}>{copy.actions.archive}</button>}
          {!deleted && !deletionPending && <button type="button" disabled={actionBusy}
            onClick={() => onDeletionRequest(handoff)}>
            {copy.actions.deletionRequest}
          </button>}
          {!deleted && deletionPending && <>
            <button type="button" disabled={actionBusy || !terminalReview} aria-expanded={activeConfirm?.action === "deletion_approve"}
              onClick={() => onConfirmAction(activeConfirm?.action === "deletion_approve"
                ? undefined
                : {action: "deletion_approve", handoffId: handoff.id, rowVersion: handoff.rowVersion})}>
              {copy.actions.deletionApprove}
            </button>
            <button type="button" disabled={actionBusy} aria-expanded={activeConfirm?.action === "deletion_reject"}
              onClick={() => onConfirmAction(activeConfirm?.action === "deletion_reject"
                ? undefined
                : {action: "deletion_reject", handoffId: handoff.id, rowVersion: handoff.rowVersion})}>
              {copy.actions.deletionReject}
            </button>
          </>}
          {canRemoveReviewNote && <button type="button" disabled={actionBusy} aria-expanded={activeConfirm?.action === "review_note_remove"}
            onClick={() => onConfirmAction(activeConfirm?.action === "review_note_remove"
              ? undefined
              : {action: "review_note_remove", handoffId: handoff.id, rowVersion: handoff.rowVersion})}>
            {copy.actions.removeReviewNote}
          </button>}
        </div>
        {!deleted && !terminalReview && hasActiveReviewNote && <p className="handoffs-notice" data-handoff-hint="review-note-blocks-accept">
          {copy.actions.hints.reviewNoteBlocksAccept}
        </p>}
        {!deleted && deletionPending && !terminalReview && <p className="handoffs-notice" data-handoff-hint="deletion-approve-terminal">
          {copy.actions.hints.deletionApproveRequiresTerminal}
        </p>}

        {openForm === "decline" && !deleted && <form className="handoffs-action-form" onSubmit={submitDecline} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}>
          <label className="read-field">
            <span>{copy.actions.declineReasonLabel}</span>
            <input type="text" value={declineReason} placeholder={copy.actions.declineReasonPlaceholder} required disabled={actionBusy}
              onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur}
              onChange={event => {setDeclineReason(event.target.value); setDeclineValidationError(undefined);}} />
          </label>
          {declineValidationError && <p className="read-error" role="alert">{declineValidationError}</p>}
          <div className="handoffs-actions-bar">
            <button type="submit" disabled={actionBusy || declineReason.trim() === ""} onClick={ime.explicitSubmit} onKeyDown={ime.onSubmitButtonKeyDown}>
              {actionBusy ? copy.actions.working : copy.actions.declineSubmit}
            </button>
            <button type="button" disabled={actionBusy} onClick={() => onOpenForm(undefined)}>{copy.actions.cancel}</button>
          </div>
        </form>}

        {activeConfirm && !deleted && <div className="handoffs-confirm-panel" role="region" aria-label={
          activeConfirm.action === "deletion_approve" ? copy.actions.confirmDeletionApproveTitle
            : activeConfirm.action === "deletion_reject" ? copy.actions.confirmDeletionRejectTitle
              : copy.actions.confirmRemoveReviewNoteTitle
        } data-handoff-confirm={activeConfirm.action} data-handoff-confirm-version={String(activeConfirm.rowVersion)}>
          <h4>
            {activeConfirm.action === "deletion_approve" ? copy.actions.confirmDeletionApproveTitle
              : activeConfirm.action === "deletion_reject" ? copy.actions.confirmDeletionRejectTitle
                : copy.actions.confirmRemoveReviewNoteTitle}
          </h4>
          <p>
            {activeConfirm.action === "deletion_approve" ? copy.actions.confirmDeletionApproveBody
              : activeConfirm.action === "deletion_reject" ? copy.actions.confirmDeletionRejectBody
                : copy.actions.confirmRemoveReviewNoteBody}
          </p>
          {activeConfirm.action === "deletion_approve" && handoff.pinned && <label className="read-checkbox">
            <input type="checkbox" checked={confirmPinnedChecked} disabled={actionBusy}
              onChange={event => setConfirmPinnedChecked(event.target.checked)} />
            <span>{copy.actions.confirmPinnedCheckbox}</span>
          </label>}
          {activeConfirm.action === "deletion_reject" && <label className="read-field">
            <span>{copy.actions.deletionRejectReasonLabel}</span>
            <input type="text" value={deleteRejectReason} disabled={actionBusy}
              onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur}
              onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}
              onChange={event => setDeleteRejectReason(event.target.value)} />
          </label>}

          {actionFeedback.stepUp === "required" && canStepUp && <form className="handoffs-stepup-form" aria-label={ko.stepUpConfirm} onSubmit={submitStepUp} onKeyDown={ime.onKeyDown} onKeyUp={ime.onKeyUp}>
            <p>{copy.actions.stepUpPrompt}</p>
            <label className="read-field">
              <span>{ko.password}</span>
              <input ref={passwordInput} type="password" autoComplete="current-password" required disabled={actionBusy}
                onCompositionStart={ime.onCompositionStart} onCompositionEnd={ime.onCompositionEnd} onBlur={ime.onInputBlur} />
            </label>
            <button type="submit" disabled={actionBusy} onClick={ime.explicitSubmit} onKeyDown={ime.onSubmitButtonKeyDown}>
              {actionBusy ? ko.stepUpPending : ko.stepUpConfirm}
            </button>
          </form>}
          {actionFeedback.stepUp === "verified" && <p role="status" data-handoff-stepup="verified">{copy.actions.stepUpVerified}</p>}

          <div className="handoffs-actions-bar">
            <button type="button" className="read-primary-btn"
              disabled={actionBusy || actionFeedback.stepUp === "required" || (activeConfirm.action === "deletion_approve" && handoff.pinned && !confirmPinnedChecked)}
              onClick={() => {
                if (
                  handoff.id !== activeConfirm.handoffId ||
                  handoff.rowVersion !== activeConfirm.rowVersion ||
                  (liveRow && liveRow.rowVersion !== activeConfirm.rowVersion) ||
                  !isDestructiveActionEligible(activeConfirm.action, handoff, detail.reviewNote)
                ) {
                  onConfirmAction(undefined);
                  return;
                }
                if (activeConfirm.action === "deletion_approve") {
                  onDeletionApprove(handoff, activeConfirm.rowVersion, Boolean(handoff.pinned && confirmPinnedChecked));
                } else if (activeConfirm.action === "deletion_reject") {
                  onDeletionReject(handoff, activeConfirm.rowVersion, deleteRejectReason.trim());
                } else {
                  onRemoveReviewNote(handoff, activeConfirm.rowVersion);
                }
              }}>
              {actionBusy ? copy.actions.working : copy.actions.confirm}
            </button>
            <button type="button" disabled={actionBusy} onClick={() => onConfirmAction(undefined)}>{copy.actions.cancel}</button>
          </div>
        </div>}
      </section>

      <section className="handoffs-section" aria-label={copy.detail.artifact}>
        <h4>{copy.detail.artifact}</h4>
        {!artifact ? <p className="handoffs-notice">{copy.detail.noArtifact}</p> : <>
          <dl className="handoffs-fields">
            <dt>{copy.detail.fileName}</dt><dd><UntrustedText text={artifact.originalName || "artifact"} /></dd>
            <dt>{copy.detail.mimeType}</dt><dd className="handoffs-mono"><UntrustedText text={artifact.mimeType || "application/octet-stream"} /></dd>
            <dt>{copy.detail.size}</dt><dd>{formatByteSize(artifact.sizeBytes)}</dd>
            {artifact.sha256 && <><dt>{copy.detail.sha256}</dt><dd className="handoffs-mono"><UntrustedText text={artifact.sha256} /></dd></>}
            {artifact.materialized !== null && <><dt>{copy.detail.materialized}</dt><dd>{artifact.materialized ? copy.detail.materializedYes : copy.detail.materializedNo}</dd></>}
          </dl>
          <p className="read-banner" role="note" data-handoff-read-effect="true">{copy.detail.readEffectNotice}</p>
          {artifactMismatch && <div className="read-banner" role="alert" data-handoff-artifact-mismatch="true">
            <p>{copy.detail.artifactMismatchNotice}</p>
            <button type="button" disabled={detail.refreshing} onClick={onRefreshDetail}>{copy.refreshLatest}</button>
          </div>}
          {!artifactMismatch && previewMode === "download-only" && <p className="handoffs-notice" data-handoff-download-only="true">
            {artifact.sizeBytes !== null && artifact.sizeBytes > MAX_INLINE_ARTIFACT_BYTES ? copy.detail.bodyTooLarge : copy.detail.downloadOnlyNotice}
          </p>}
          <div className="handoffs-actions-bar">
            {!artifactMismatch && previewMode !== "download-only" && <button type="button" className="read-primary-btn" disabled={bodyBusy || contentActionsBlocked}
              onClick={() => { if (!contentActionsBlocked) onLoadBody(handoff, artifact); }}>
              {bodyBusy ? copy.detail.loadingBody : copy.detail.loadBody}
            </button>}
            <button type="button" disabled={bodyBusy || contentActionsBlocked}
              onClick={() => { if (!contentActionsBlocked) onDownloadAttachment(handoff, artifact); }}>
              {bodyBusy ? copy.detail.downloadingAttachment : copy.detail.downloadAttachment}
            </button>
          </div>
          {bodyNotice && <p role="status">{bodyNotice}</p>}
          {bodyError && <ErrorCard
            message={typeof bodyError === "string" ? bodyError : bodyError.message}
            error={typeof bodyError === "string" ? undefined : bodyError.meta}
          />}
          {activeBody && <div className="handoffs-body-box" data-handoff-body-mode={activeBody.mode}>
            {activeBody.mode === "markdown"
              ? <SafeMarkdown text={activeBody.text} />
              : <pre className="handoffs-plain-body"><UntrustedText text={activeBody.text} /></pre>}
          </div>}
        </>}
      </section>

      <section className="handoffs-section" aria-label={copy.detail.reviewNote}>
        <h4>{copy.detail.reviewNote}</h4>
        {detail.reviewNoteStatus === "loading" ? <p role="status">{copy.detail.reviewNoteLoading}</p>
          : detail.reviewNoteStatus === "error" ? <div data-handoff-review-note-error="true">
            <ErrorCard message={reviewNoteErrorText(detail.reviewNoteError)} error={detail.reviewNoteErrorMeta} className="read-banner">
              <button type="button" disabled={detail.refreshing} onClick={onRefreshDetail}>{copy.refreshLatest}</button>
            </ErrorCard>
          </div>
            : detail.reviewNoteStatus === "ready" && detail.reviewNote ? <>
              <dl className="handoffs-fields">
                {detail.reviewNote.targetRevision !== null && <><dt>{copy.detail.reviewNoteTargetRev}</dt><dd>{detail.reviewNote.targetRevision}</dd></>}
                {detail.reviewNote.updatedAt && <><dt>{copy.detail.updatedAt}</dt><dd><Timestamp value={detail.reviewNote.updatedAt} /></dd></>}
              </dl>
              <div className="handoffs-body-box" data-handoff-review-note="true">
                <SafeMarkdown text={detail.reviewNote.body} />
              </div>
            </>
              : detail.reviewNoteStatus === "ready" && detail.reviewNote === null && handoff.comment != null ? <>
                <p className="handoffs-notice" data-handoff-comment-notice="true">{copy.detail.commentNotice}</p>
                <dl className="handoffs-fields" data-handoff-comment-meta="true">
                  {handoff.comment.purpose !== null && <>
                    <dt>{copy.detail.commentPurpose}</dt>
                    <dd data-handoff-comment-purpose={handoff.comment.purpose}><UntrustedText text={commentPurposeLabel(handoff.comment.purpose)} /></dd>
                  </>}
                  {handoff.comment.active !== null && <>
                    <dt>{copy.detail.commentActive}</dt>
                    <dd data-handoff-comment-active={String(handoff.comment.active)}>
                      {handoff.comment.active ? copy.detail.commentActiveYes : copy.detail.commentActiveNo}
                    </dd>
                  </>}
                  {handoff.comment.targetRevision !== null && <>
                    <dt>{copy.detail.reviewNoteTargetRev}</dt>
                    <dd>{handoff.comment.targetRevision}</dd>
                  </>}
                  {handoff.comment.updatedAt && <>
                    <dt>{copy.detail.updatedAt}</dt>
                    <dd><Timestamp value={handoff.comment.updatedAt} /></dd>
                  </>}
                </dl>
              </>
                : detail.reviewNoteStatus === "ready" && detail.reviewNote === null && handoff.comment == null ? <p className="handoffs-notice">{copy.detail.noReviewNote}</p>
                  : <p className="handoffs-notice">{copy.detail.reviewNoteUnavailable}</p>}
      </section>

      <section className="handoffs-section" aria-label={copy.detail.events}>
        <h4>{copy.detail.events}</h4>
        {!detail.eventsLoaded && detail.status === "ready" ? <p className="handoffs-notice">{copy.detail.eventsUnavailable}</p>
          : detail.events.length === 0 ? <p className="handoffs-notice">{copy.detail.noEvents}</p>
            : <ol className="handoffs-events">{detail.events.map(event => <li key={event.id}>
              <div>
                <strong><UntrustedText text={event.eventType} /></strong>
                {event.rowVersion !== null && <> <span className="handoffs-badge">v{event.rowVersion}</span></>}
              </div>
              <div className="handoffs-row-meta">
                {(event.actorKind || event.actorId) && <span>
                  {copy.detail.actor}:{" "}
                  {event.actorKind && localizeToken(copy.actorKinds, event.actorKind)}
                  {event.actorKind && event.actorId && " / "}
                  {event.actorId && <UntrustedText text={event.actorId} />}
                </span>}
                <Timestamp value={event.createdAt} />
              </div>
            </li>)}</ol>}
      </section>
    </>}
  </article>;
}

export function HandoffsObservation(props: HandoffsObservationProps) {
  const {area, state, wide} = props;
  const stopped = area === "loading" || area === "disabled" || area === "unregistered" || area === "absent" || area === "remoteHidden" ||
    area === "denied" || area === "incompatible" || (area === "unavailable" && state.list.rows.length === 0);
  const showList = wide || !state.detail;
  const showDetail = wide || Boolean(state.detail);
  const rowButtonRefs = useRef(new Map<string, HTMLButtonElement>());
  const restoreFocusId = useRef<string | undefined>(undefined);

  useEffect(() => {
    if (!showList || !restoreFocusId.current) return;
    const target = rowButtonRefs.current.get(restoreFocusId.current);
    restoreFocusId.current = undefined;
    target?.focus();
  }, [showList, state.list.rows]);

  return <div className="handoffs-area" data-handoffs-state={area} data-handoffs-layout={wide ? "wide" : "narrow"}>
    <header className="handoffs-head">
      <h2>{copy.title}</h2>
      <button type="button" onClick={props.onRefresh}>{copy.refresh}</button>
      <span className="handoffs-connection" data-handoffs-connection={state.connection}>{copy.connection[state.connection]}</span>
    </header>

    <div aria-live="polite" className="handoffs-banner">
      {area !== "ready" && ((area === "unavailable" || area === "denied" || area === "incompatible" || area === "busy")
        ? <div data-handoffs-area={area}><ErrorCard message={copy.state[area]} error={area === "unavailable" && props.toolsError ? props.toolsError : state.error} className="read-banner" /></div>
        : <p className="read-banner" role="status" data-handoffs-area={area}>{copy.state[area]}</p>)}
      <ResyncNotice resyncing={state.resyncing} resyncedAt={state.resyncedAt} />
      {state.notice && <p className="handoffs-notice" data-handoffs-notice={state.notice}>{copy.notices[state.notice]}</p>}
    </div>

    {!stopped && <>
      {showList && <HandoffFilterBar filters={state.filters} projects={state.projects} onChange={props.onFilterChange} />}
      <div className="handoffs-split">
        {showList && <section className="handoffs-list-pane" aria-label={copy.title} data-handoffs-list-status={state.list.status}>
          {state.list.status === "loading" && state.list.rows.length === 0 && <p role="status">{copy.state.loading}</p>}
          {state.list.status === "empty" && <p className="handoffs-notice" data-handoffs-empty="true">{copy.empty}</p>}
          {(state.list.status === "unavailable" || state.list.status === "denied" || state.list.status === "incompatible" || state.list.status === "busy") &&
            <ErrorCard message={copy.state[state.list.status]} error={state.list.error} className="read-banner" />}
          {state.list.rows.length > 0 && <ul className="handoffs-list">
            {state.list.rows.map(row => {
              const selected = state.detail?.id === row.id;
              const sender = projectLabel(state.projects, row.senderProjectId, row.senderProjectSlug, row.senderKind);
              const recipient = projectLabel(state.projects, row.recipientProjectId, row.recipientProjectSlug);
              return <li key={row.id}>
                <button type="button" className="handoffs-row-btn" aria-current={selected ? "true" : undefined}
                  ref={el => {
                    if (el) rowButtonRefs.current.set(row.id, el);
                    else rowButtonRefs.current.delete(row.id);
                  }}
                  onClick={() => props.onSelect(row.id)}>
                  <div className="handoffs-row-head">
                    <span className="handoffs-row-title"><UntrustedText text={row.title || row.id} /></span>
                    <span className={reviewStateTone(row.reviewState)}>{reviewStateLabel(row.reviewState)}</span>
                  </div>
                  <div className="handoffs-row-meta">
                    <span><UntrustedText text={sender} /> → <UntrustedText text={recipient} /></span>
                    <span>r{row.revision} · v{row.rowVersion}</span>
                    <Timestamp value={row.updatedAt} />
                  </div>
                  <div className="handoffs-badges">
                    {row.pinned && <span className="handoffs-badge">{copy.badges.pinned}</span>}
                    {row.archivedAt && <span className="handoffs-badge">{copy.badges.archived}</span>}
                    {isHandoffDeletionPending(row) && <span className="handoffs-badge handoffs-badge--attention">{copy.badges.pendingDeletion}</span>}
                    {isHandoffDeleted(row) && <span className="handoffs-badge handoffs-badge--attention">{copy.badges.deleted}</span>}
                    {row.hasReviewNote && <span className="handoffs-badge">{copy.badges.hasReviewNote}</span>}
                  </div>
                </button>
              </li>;
            })}
          </ul>}
          {state.list.nextCursor && <button type="button" disabled={state.list.loadingMore} onClick={props.onMore}>
            {state.list.loadingMore ? copy.loadingMore : copy.more}
          </button>}
          <ObservedAt value={state.list.observedAt} stale={state.list.stale || state.connection !== "live"} />
        </section>}

        {showDetail && <section className="handoffs-detail-pane" aria-label={copy.detail.metadata}>
          {state.detail
            ? <HandoffDetailPane
              detail={state.detail}
              liveRow={state.list.rows.find(row => row.id === state.detail!.id)}
              projects={state.projects}
              wide={wide}
              correlationClient={props.correlationClient}
              navigate={props.navigate}
              onClose={() => {
                restoreFocusId.current = state.detail?.id;
                props.onSelect(undefined);
              }}
              onRefreshDetail={props.onRefreshDetail}
              bodyState={props.bodyState}
              bodyBusy={props.bodyBusy}
              bodyNotice={props.bodyNotice}
              bodyError={props.bodyError}
              onLoadBody={props.onLoadBody}
              onDownloadAttachment={props.onDownloadAttachment}
              actionBusy={props.actionBusy}
              actionFeedback={props.actionFeedback}
              openForm={props.openForm}
              onOpenForm={props.onOpenForm}
              confirmAction={props.confirmAction}
              onConfirmAction={props.onConfirmAction}
              canStepUp={props.canStepUp}
              onAccept={props.onAccept}
              onDecline={props.onDecline}
              onPin={props.onPin}
              onArchive={props.onArchive}
              onDeletionRequest={props.onDeletionRequest}
              onDeletionApprove={props.onDeletionApprove}
              onDeletionReject={props.onDeletionReject}
              onRemoveReviewNote={props.onRemoveReviewNote}
              onStepUp={props.onStepUp}
            />
            : <p className="handoffs-notice">{copy.selectHint}</p>}
        </section>}
      </div>
    </>}
  </div>;
}

export function HandoffsView({
  clients,
  saveBlob = triggerBlobDownload,
  sharedWatch,
  sharedHealth,
  sharedToolsError,
  sharedCheckHealth,
  targetHandoffId,
  navigate,
}: {
  clients: ReadClients;
  saveBlob?: (bytes: Uint8Array, filename: string) => void;
  sharedWatch?: HandoffsWatch | undefined;
  sharedHealth?: ToolHealthState | undefined;
  sharedToolsError?: ObservedErrorMetadata | undefined;
  sharedCheckHealth?: ((force?: boolean) => void) | undefined;
  targetHandoffId?: string | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
}) {
  const client = clients.handoffs!;
  const queue = clients.cockpitQueue!;
  const tools = useToolHealth(clients, "sorage", undefined, {manual: true});
  const health = sharedHealth ?? toolHealthState(tools, "sorage");
  const toolsError = sharedToolsError ?? (tools.isError
    ? extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")
    : undefined);
  const [state, setState] = useState<HandoffsState>(sharedWatch?.snapshot ?? initialHandoffsState);
  const lastHealth = useRef(Number.NEGATIVE_INFINITY);
  const {refetch} = tools;

  const ownCheckHealth = useCallback((force = false) => {
    const now = Date.now();
    if (!force && now - lastHealth.current < healthInterval) return;
    lastHealth.current = now;
    void refetch();
  }, [refetch]);
  const checkHealth = sharedCheckHealth ?? ownCheckHealth;

  const ownWatch = useRef<HandoffsWatch>(undefined);
  const docFocus = useDocumentFocus();
  const docFocusRef = useRef(docFocus);
  docFocusRef.current = docFocus;
  if (!sharedWatch) {
    ownWatch.current ??= new HandoffsWatch({
      client,
      queue,
      focus: () => docFocusRef.current,
      checkHealth: () => checkHealth(),
      update: setState,
    });
  }
  const watch = useRef<HandoffsWatch>(undefined);
  watch.current = sharedWatch ?? ownWatch.current!;

  const actionLifetime = useRef<AbortController>(undefined);
  useEffect(() => {
    const scope = new AbortController();
    actionLifetime.current = scope;
    if (sharedWatch) {
      setState(sharedWatch.snapshot);
      const unsubscribe = sharedWatch.subscribeState(setState);
      return () => {
        scope.abort();
        unsubscribe();
      };
    }
    const current = ownWatch.current!;
    return () => {
      scope.abort();
      current.dispose();
    };
  }, [sharedWatch]);

  const prevFocus = useRef(docFocus);
  useEffect(() => {
    if (sharedWatch || prevFocus.current === docFocus) return;
    const wasVisible = prevFocus.current !== "hidden";
    const isVisible = docFocus !== "hidden";
    prevFocus.current = docFocus;
    if (wasVisible !== isVisible) ownWatch.current!.visibility(isVisible);
    else ownWatch.current!.focusChanged();
  }, [docFocus, sharedWatch]);

  useUnavailableToolRecovery({
    unavailable: !sharedWatch && health === "unavailable",
    visible: docFocus !== "hidden",
    recover: () => checkHealth(true),
  });

  const generation = tools.dataUpdatedAt + tools.errorUpdatedAt;
  useEffect(() => {
    if (sharedWatch) return;
    ownWatch.current!.setHealth(health, generation);
  }, [health, generation, sharedWatch]);

  // Amendment 4: gate deep-link handoff selection on usable health to preserve stop-state zero-Invoke invariant.
  const appliedHandoffRef = useRef("");
  useEffect(() => {
    if (!targetHandoffId || health !== "usable") return;
    if (appliedHandoffRef.current === targetHandoffId) return;
    appliedHandoffRef.current = targetHandoffId;
    watch.current!.select(targetHandoffId);
  }, [targetHandoffId, health]);

  const [bodyState, setBodyState] = useState<InlineBodyState>();
  const [bodyBusy, setBodyBusy] = useState(false);
  const [bodyNotice, setBodyNotice] = useState<string>();
  const [bodyError, setBodyError] = useState<{message: string; meta?: ObservedErrorMetadata | undefined}>();

  const [actionBusy, setActionBusy] = useState(false);
  const [actionFeedback, setActionFeedback] = useState<HandoffActionFeedback>({});
  const [openForm, setOpenForm] = useState<InlineActionFormKind>();
  const [confirmAction, setConfirmAction] = useState<DestructiveConfirmState>();

  const selectedId = state.detail?.id;
  const detailHandoff = state.detail?.handoff;
  const detailReviewNote = state.detail?.reviewNote;
  const liveRow = selectedId ? state.list.rows.find(row => row.id === selectedId) : undefined;
  const selectedIdRef = useRef<string | undefined>(selectedId);
  const selectionGenRef = useRef(0);
  if (selectedIdRef.current !== selectedId) {
    selectedIdRef.current = selectedId;
    selectionGenRef.current++;
  }
  useEffect(() => {
    setBodyState(undefined);
    setBodyNotice(undefined);
    setBodyError(undefined);
    setActionFeedback({});
    setOpenForm(undefined);
    setConfirmAction(undefined);
  }, [selectedId]);

  useEffect(() => {
    if (!confirmAction) return;
    if (
      !detailHandoff ||
      detailHandoff.id !== confirmAction.handoffId ||
      detailHandoff.rowVersion !== confirmAction.rowVersion ||
      (liveRow && liveRow.rowVersion !== confirmAction.rowVersion) ||
      !isDestructiveActionEligible(confirmAction.action, detailHandoff, detailReviewNote)
    ) {
      setConfirmAction(undefined);
      setActionFeedback(prev => prev.stepUp ? {} : prev);
    }
  }, [confirmAction, detailHandoff, detailReviewNote, liveRow]);

  const handleSelect = useCallback((id: string | undefined) => {
    if (selectedIdRef.current !== id) {
      selectedIdRef.current = id;
      selectionGenRef.current++;
    }
    watch.current!.select(id);
  }, []);

  const wide = useWideLayout();
  const area = useMemo(
    () => composeHandoffsArea(health, state.connection, state.failure, state.list.status),
    [health, state.connection, state.failure, state.list.status],
  );

  const handleRefresh = useCallback(() => {
    checkHealth(true);
    watch.current!.refresh();
  }, [checkHealth]);

  const handleRefreshDetail = useCallback(() => {
    setActionFeedback(prev => prev.conflict ? {} : prev);
    void watch.current!.refreshDetail();
  }, []);

  const handleLoadBody = useCallback(async (handoff: Handoff, artifact: HandoffArtifact | null) => {
    const signal = actionLifetime.current?.signal;
    if (!signal || signal.aborted || bodyBusy) return;
    const liveDetail = watch.current!.snapshot.detail;
    if (
      !liveDetail ||
      liveDetail.id !== handoff.id ||
      liveDetail.artifactMismatch ||
      artifactsDisagree(handoff.currentArtifact, artifact)
    ) {
      setBodyError({message: copy.detail.artifactMismatchNotice});
      return;
    }
    if (liveDetail.status === "loading" || liveDetail.refreshing) {
      return;
    }
    const mode = classifyArtifactPreview(artifact);
    if (mode === "download-only") {
      setBodyError({message: copy.detail.downloadOnlyNotice});
      return;
    }
    const expectedSha = handoff.currentArtifact?.sha256 ?? artifact?.sha256;
    const gen = selectionGenRef.current;
    const isCurrent = () => !signal.aborted && gen === selectionGenRef.current && selectedIdRef.current === handoff.id;
    setBodyBusy(true);
    setBodyNotice(undefined);
    setBodyError(undefined);
    try {
      let outcome: HandoffOutcome<HandoffDownloadResult>;
      try {
        outcome = await client.downloadContent(handoff.id, signal);
      } catch {
        return;
      }
      if (!outcome.ok) {
        if (isCurrent()) {
          setBodyError({message: actionErrorText(outcome.failure, outcome.code), meta: outcome.errorMeta});
          if (outcome.readMayHaveOccurred) {
            void watch.current!.refreshDetail();
          }
        }
        return;
      }
      if (!artifactIdentityMatches(expectedSha, outcome.value)) {
        if (isCurrent()) {
          setBodyError({message: copy.detail.artifactChangedNotice});
          void watch.current!.refreshDetail();
        }
        return;
      }
      if (outcome.value.bytes.byteLength > MAX_INLINE_ARTIFACT_BYTES) {
        if (isCurrent()) {
          setBodyError({message: copy.detail.bodyTooLarge});
          void watch.current!.refreshDetail();
        }
        return;
      }
      let decoded: string;
      try {
        decoded = new TextDecoder("utf-8", {fatal: true}).decode(outcome.value.bytes);
      } catch {
        if (isCurrent()) {
          setBodyError({message: copy.detail.bodyDecodeError});
          void watch.current!.refreshDetail();
        }
        return;
      }
      if (!isCurrent()) return;
      const key = `${handoff.id}:${handoff.revision}:${expectedSha!}`;
      setBodyState({key, mode, text: decoded});
      const refreshed = await watch.current!.refreshDetail();
      if (isCurrent()) {
        setBodyNotice(refreshed ? copy.detail.bodyLoadedNotice : copy.detail.bodyLoadedRefreshPendingNotice);
      }
    } finally {
      if (!signal.aborted) setBodyBusy(false);
    }
  }, [bodyBusy, client]);

  const handleDownloadAttachment = useCallback(async (handoff: Handoff, artifact: HandoffArtifact | null) => {
    const signal = actionLifetime.current?.signal;
    if (!signal || signal.aborted || bodyBusy) return;
    const liveDetail = watch.current!.snapshot.detail;
    if (
      !liveDetail ||
      liveDetail.id !== handoff.id ||
      liveDetail.artifactMismatch ||
      artifactsDisagree(handoff.currentArtifact, artifact)
    ) {
      setBodyError({message: copy.detail.artifactMismatchNotice});
      return;
    }
    if (liveDetail.status === "loading" || liveDetail.refreshing) {
      return;
    }
    const expectedSha = handoff.currentArtifact?.sha256 ?? artifact?.sha256;
    const gen = selectionGenRef.current;
    const isCurrent = () => !signal.aborted && gen === selectionGenRef.current && selectedIdRef.current === handoff.id;
    setBodyBusy(true);
    setBodyNotice(undefined);
    setBodyError(undefined);
    try {
      let outcome: HandoffOutcome<HandoffDownloadResult>;
      try {
        outcome = await client.downloadContent(handoff.id, signal);
      } catch {
        return;
      }
      if (!outcome.ok) {
        if (isCurrent()) {
          setBodyError({message: actionErrorText(outcome.failure, outcome.code), meta: outcome.errorMeta});
          if (outcome.readMayHaveOccurred) {
            void watch.current!.refreshDetail();
          }
        }
        return;
      }
      if (!isCurrent()) return;
      const matched = artifactIdentityMatches(expectedSha, outcome.value);
      const cdName = outcome.value.contentDisposition
        ? safeDownloadFilename(null, outcome.value.contentDisposition, "")
        : "";
      const filename = matched
        ? safeDownloadFilename(artifact?.originalName, outcome.value.contentDisposition)
        : (cdName && cdName !== "artifact" ? cdName : safeDownloadFilename(`handoff-${handoff.id}-artifact`, null));
      saveBlob(outcome.value.bytes, filename);
      if (!matched) {
        setBodyError({message: copy.detail.downloadChangedNotice});
        void watch.current!.refreshDetail();
        return;
      }
      const refreshed = await watch.current!.refreshDetail();
      if (isCurrent()) {
        setBodyNotice(refreshed ? copy.detail.downloadCompleteNotice : copy.detail.downloadCompleteRefreshPendingNotice);
      }
    } finally {
      if (!signal.aborted) setBodyBusy(false);
    }
  }, [bodyBusy, client, saveBlob]);

  const runMutation = useCallback(async (
    targetId: string,
    run: (signal: AbortSignal) => Promise<HandoffOutcome<HandoffMutationOutcome>>,
    successMessage: string,
    destructive = false,
  ) => {
    const signal = actionLifetime.current?.signal;
    if (!signal || signal.aborted || actionBusy) return;
    const gen = selectionGenRef.current;
    const isCurrent = () => !signal.aborted && gen === selectionGenRef.current && selectedIdRef.current === targetId;
    setActionBusy(true);
    setActionFeedback(prev => destructive && prev.stepUp === "verified" ? {stepUp: "verified"} : {});
    try {
      let outcome: HandoffOutcome<HandoffMutationOutcome>;
      try {
        outcome = await run(signal);
      } catch {
        return;
      }
      if (signal.aborted) return;
      if (!outcome.ok) {
        if (!isCurrent()) return;
        if (outcome.failure === "stepUpRequired") {
          if (clients.stepUp) {
            setActionFeedback({stepUp: "required"});
          } else {
            setActionFeedback({error: copy.actions.errors.stepUpUnavailable, errorMeta: outcome.errorMeta});
          }
          return;
        }
        if (outcome.failure === "conflict" || outcome.failure === "stateConflict") {
          setActionFeedback({conflict: true, error: actionErrorText(outcome.failure, outcome.code), errorMeta: outcome.errorMeta});
          return;
        }
        if (outcome.failure === "pinnedConfirmRequired") {
          setActionFeedback({error: copy.actions.errors.pinnedConfirmRequired, errorMeta: outcome.errorMeta});
          void watch.current!.refreshDetail();
          return;
        }
        setActionFeedback({error: actionErrorText(outcome.failure, outcome.code), errorMeta: outcome.errorMeta});
        return;
      }
      if (isCurrent()) {
        setOpenForm(undefined);
        setConfirmAction(undefined);
        setActionFeedback({
          status: successMessage,
          ...(outcome.value.warning ? {warning: outcome.value.warning} : {}),
        });
        await watch.current!.refreshDetail();
      }
      watch.current!.refreshList();
    } finally {
      if (!signal.aborted) setActionBusy(false);
    }
  }, [actionBusy, clients.stepUp]);

  const handleStepUp = useCallback(async (password: string) => {
    const signal = actionLifetime.current?.signal;
    if (!clients.stepUp || !signal || signal.aborted || actionBusy) return;
    const gen = selectionGenRef.current;
    const targetId = selectedIdRef.current;
    const confirmed = confirmAction;
    const isCurrent = () => !signal.aborted && gen === selectionGenRef.current && selectedIdRef.current === targetId;
    const isConfirmedCurrent = () => {
      const liveSnapshot = watch.current!.snapshot;
      const liveDetail = liveSnapshot.detail;
      const liveHandoff = liveDetail?.handoff;
      const liveListRow = confirmed ? liveSnapshot.list.rows.find(row => row.id === confirmed.handoffId) : undefined;
      return Boolean(
        confirmed &&
        liveHandoff &&
        liveHandoff.id === confirmed.handoffId &&
        liveHandoff.rowVersion === confirmed.rowVersion &&
        (!liveListRow || liveListRow.rowVersion === confirmed.rowVersion) &&
        isDestructiveActionEligible(confirmed.action, liveHandoff, liveDetail?.reviewNote),
      );
    };
    setActionBusy(true);
    setActionFeedback({stepUp: "required"});
    try {
      await clients.stepUp(password);
      if (!isCurrent()) return;
      if (!isConfirmedCurrent()) {
        setConfirmAction(undefined);
        setActionFeedback({});
        return;
      }
      setActionFeedback({stepUp: "verified"});
    } catch (error) {
      if (!isCurrent()) return;
      if (!isConfirmedCurrent()) {
        setConfirmAction(undefined);
        setActionFeedback({});
        return;
      }
      const msg = error instanceof AuthFailure && error.kind === "credentials"
        ? ko.badPassword
        : error instanceof AuthFailure && error.kind === "rate-limit"
          ? ko.rateLimit
          : ko.stepUpError;
      setActionFeedback({
        stepUp: "required",
        error: msg,
        errorMeta: error instanceof AuthFailure ? error.metadata : undefined,
      });
    } finally {
      if (!signal.aborted) setActionBusy(false);
    }
  }, [actionBusy, clients.stepUp, confirmAction]);

  const verifyConfirmed = useCallback((
    action: DestructiveActionKind,
    handoff: Handoff,
    confirmedRowVersion: number,
  ): number | undefined => {
    const liveSnapshot = watch.current!.snapshot;
    const liveDetail = liveSnapshot.detail;
    const liveHandoff = liveDetail?.handoff;
    const liveListRow = confirmAction ? liveSnapshot.list.rows.find(row => row.id === confirmAction.handoffId) : undefined;
    if (
      !confirmAction ||
      confirmAction.action !== action ||
      confirmAction.handoffId !== handoff.id ||
      confirmAction.rowVersion !== confirmedRowVersion ||
      !liveHandoff ||
      liveHandoff.id !== confirmAction.handoffId ||
      liveHandoff.rowVersion !== confirmAction.rowVersion ||
      (liveListRow && liveListRow.rowVersion !== confirmAction.rowVersion) ||
      !isDestructiveActionEligible(action, liveHandoff, liveDetail?.reviewNote)
    ) {
      setConfirmAction(undefined);
      setActionFeedback(prev => prev.stepUp ? {} : prev);
      return undefined;
    }
    return confirmAction.rowVersion;
  }, [confirmAction]);

  return <HandoffsObservation
    area={area}
    state={state}
    correlationClient={clients.correlation}
    navigate={navigate}
    toolsError={toolsError}
    wide={wide}
    onRefresh={handleRefresh}
    onFilterChange={next => watch.current!.setFilters(next)}
    onMore={() => void watch.current!.more()}
    onSelect={handleSelect}
    onRefreshDetail={handleRefreshDetail}
    bodyState={bodyState}
    bodyBusy={bodyBusy}
    bodyNotice={bodyNotice}
    bodyError={bodyError}
    onLoadBody={(handoff, artifact) => void handleLoadBody(handoff, artifact)}
    onDownloadAttachment={(handoff, artifact) => void handleDownloadAttachment(handoff, artifact)}
    actionBusy={actionBusy}
    actionFeedback={actionFeedback}
    openForm={openForm}
    onOpenForm={next => {setConfirmAction(undefined); setActionFeedback({}); setOpenForm(next);}}
    confirmAction={confirmAction}
    onConfirmAction={next => {setOpenForm(undefined); setActionFeedback({}); setConfirmAction(next);}}
    canStepUp={Boolean(clients.stepUp)}
    onAccept={handoff => void runMutation(
      handoff.id,
      signal => client.accept(handoff.id, handoff.revision, handoff.rowVersion, signal),
      copy.actions.success.accept,
    )}
    onDecline={(handoff, reason) => void runMutation(
      handoff.id,
      signal => client.decline(handoff.id, reason, handoff.rowVersion, signal),
      copy.actions.success.decline,
    )}
    onPin={(handoff, pinned) => void runMutation(
      handoff.id,
      signal => pinned ? client.pin(handoff.id, handoff.rowVersion, signal) : client.unpin(handoff.id, handoff.rowVersion, signal),
      pinned ? copy.actions.success.pin : copy.actions.success.unpin,
    )}
    onArchive={(handoff, archived) => void runMutation(
      handoff.id,
      signal => archived ? client.archive(handoff.id, handoff.rowVersion, signal) : client.unarchive(handoff.id, handoff.rowVersion, signal),
      archived ? copy.actions.success.archive : copy.actions.success.unarchive,
    )}
    onDeletionRequest={handoff => void runMutation(
      handoff.id,
      signal => client.deletionRequest(handoff.id, handoff.rowVersion, signal),
      copy.actions.success.deletionRequest,
    )}
    onDeletionApprove={(handoff, confirmedRowVersion, confirmPinned) => {
      const version = verifyConfirmed("deletion_approve", handoff, confirmedRowVersion);
      if (version === undefined) return;
      void runMutation(
        handoff.id,
        signal => client.deletionApprove(handoff.id, version, confirmPinned, signal),
        copy.actions.success.deletionApprove,
        true,
      );
    }}
    onDeletionReject={(handoff, confirmedRowVersion, reason) => {
      const version = verifyConfirmed("deletion_reject", handoff, confirmedRowVersion);
      if (version === undefined) return;
      void runMutation(
        handoff.id,
        signal => client.deletionReject(handoff.id, version, reason, signal),
        copy.actions.success.deletionReject,
        true,
      );
    }}
    onRemoveReviewNote={(handoff, confirmedRowVersion) => {
      const version = verifyConfirmed("review_note_remove", handoff, confirmedRowVersion);
      if (version === undefined) return;
      void runMutation(
        handoff.id,
        signal => client.removeReviewNote(handoff.id, version, signal),
        copy.actions.success.removeReviewNote,
        true,
      );
    }}
    onStepUp={handleStepUp}
  />;
}

export type HandoffsMemosSubview = "handoffs" | "memos" | "channels";

const SUBVIEW_ORDER: readonly HandoffsMemosSubview[] = ["handoffs", "memos", "channels"];

function SorageWatchedArea({
  subview,
  clients,
  saveBlob,
  targetHandoffId,
  targetChannelId,
  navigate,
  recoveryBackoffMs,
}: {
  subview: "handoffs" | "channels";
  clients: ReadClients;
  saveBlob?: ((bytes: Uint8Array, filename: string) => void) | undefined;
  targetHandoffId?: string | undefined;
  targetChannelId?: string | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  recoveryBackoffMs?: readonly number[] | undefined;
}) {
  const tools = useToolHealth(clients, "sorage", undefined, {manual: true});
  const health = toolHealthState(tools, "sorage");
  const toolsError = tools.isError
    ? extractConnectErrorMetadata(tools.error, "gul.v2.SettingsService/ListTools")
    : undefined;
  const lastHealth = useRef(Number.NEGATIVE_INFINITY);
  const {refetch} = tools;

  const checkHealth = useCallback((force = false) => {
    const now = Date.now();
    if (!force && now - lastHealth.current < healthInterval) return;
    lastHealth.current = now;
    void refetch();
  }, [refetch]);

  const docFocus = useDocumentFocus();
  const docFocusRef = useRef(docFocus);
  docFocusRef.current = docFocus;
  const watchRef = useRef<HandoffsWatch>(undefined);
  watchRef.current ??= new HandoffsWatch({
    client: clients.handoffs!,
    queue: clients.cockpitQueue!,
    handoffsActive: subview === "handoffs",
    focus: () => docFocusRef.current,
    checkHealth: () => checkHealth(),
    update: () => {},
  });

  useEffect(() => {
    const current = watchRef.current!;
    return () => {
      current.dispose();
    };
  }, []);

  const prevFocus = useRef(docFocus);
  useEffect(() => {
    if (prevFocus.current === docFocus) return;
    const wasVisible = prevFocus.current !== "hidden";
    const isVisible = docFocus !== "hidden";
    prevFocus.current = docFocus;
    if (wasVisible !== isVisible) watchRef.current!.visibility(isVisible);
    else watchRef.current!.focusChanged();
  }, [docFocus]);

  useUnavailableToolRecovery({
    unavailable: health === "unavailable",
    visible: docFocus !== "hidden",
    recover: () => checkHealth(true),
    ...(recoveryBackoffMs ? {backoffMs: recoveryBackoffMs} : {}),
  });

  const generation = tools.dataUpdatedAt + tools.errorUpdatedAt;
  useEffect(() => {
    watchRef.current!.setHealth(health, generation);
  }, [health, generation]);

  useEffect(() => {
    watchRef.current!.setHandoffsActive(subview === "handoffs");
  }, [subview]);

  if (subview === "handoffs") {
    return <HandoffsView
      clients={clients}
      sharedWatch={watchRef.current}
      sharedHealth={health}
      sharedToolsError={toolsError}
      sharedCheckHealth={checkHealth}
      targetHandoffId={targetHandoffId}
      navigate={navigate}
      {...(saveBlob ? {saveBlob} : {})}
    />;
  }
  if (!clients.channels) {
    return <section className="gul-empty-card cockpit-empty-card" data-channels-unavailable="true">
      <h2>{copy.tabs.channels}</h2>
      <p>{copy.state.unavailable}</p>
    </section>;
  }
  return <ChannelsView
    clients={clients}
    sharedWatch={watchRef.current}
    sharedHealth={health}
    sharedToolsError={toolsError}
    sharedCheckHealth={checkHealth}
    targetChannelId={targetChannelId}
  />;
}

export function HandoffsMemosArea({clients, saveBlob, initialSubview = "handoffs", recovery, target, navigate, recoveryBackoffMs}: {
  clients: ReadClients;
  saveBlob?: (bytes: Uint8Array, filename: string) => void;
  initialSubview?: HandoffsMemosSubview;
  recovery?: MemoRecoveryController;
  target?: CockpitDeepLink | undefined;
  navigate?: ((event: MouseEvent<HTMLAnchorElement>) => void) | undefined;
  recoveryBackoffMs?: readonly number[] | undefined;
}) {
  const [subview, setSubview] = useState<HandoffsMemosSubview>(target?.subview ?? initialSubview);
  const targetToken = `${target?.subview ?? ""}|${target?.handoff ?? ""}|${target?.memo ?? ""}|${target?.channel ?? ""}`;
  const lastTargetTokenRef = useRef(targetToken);
  // Amendment 4: sync subview on intra-area deep-link changes without remounting.
  useEffect(() => {
    if (lastTargetTokenRef.current === targetToken) return;
    lastTargetTokenRef.current = targetToken;
    if (target?.subview) setSubview(target.subview);
    else if (target?.channel) setSubview("channels");
    else if (target?.memo) setSubview("memos");
    else if (target?.handoff) setSubview("handoffs");
  }, [targetToken, target?.subview, target?.handoff, target?.memo, target?.channel]);
  const recoveryRef = useRef<MemoRecoveryController | undefined>(recovery);
  recoveryRef.current ??= new MemoRecoveryController();
  const activeRecovery = recovery ?? recoveryRef.current;
  const handoffsTabId = useId();
  const memosTabId = useId();
  const channelsTabId = useId();
  const panelId = useId();
  const handoffsTabRef = useRef<HTMLButtonElement>(null);
  const memosTabRef = useRef<HTMLButtonElement>(null);
  const channelsTabRef = useRef<HTMLButtonElement>(null);

  function focusTab(target: HandoffsMemosSubview) {
    const ref = target === "handoffs" ? handoffsTabRef : target === "memos" ? memosTabRef : channelsTabRef;
    ref.current?.focus();
  }

  function handleTabKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const idx = SUBVIEW_ORDER.indexOf(subview);
    let next: HandoffsMemosSubview | undefined;
    if (event.key === "ArrowRight") {
      next = SUBVIEW_ORDER[(idx + 1) % SUBVIEW_ORDER.length];
    } else if (event.key === "ArrowLeft") {
      next = SUBVIEW_ORDER[(idx + SUBVIEW_ORDER.length - 1) % SUBVIEW_ORDER.length];
    } else if (event.key === "Home") {
      next = "handoffs";
    } else if (event.key === "End") {
      next = "channels";
    }
    if (!next) return;
    event.preventDefault();
    setSubview(next);
    focusTab(next);
  }

  const activeTabId = subview === "handoffs" ? handoffsTabId : subview === "memos" ? memosTabId : channelsTabId;

  return <section className="gul-area gul-card handoffs-memos-shell" data-handoffs-memos-area="">
    <PageHeader kicker="Gul v0.2" title={copy.areaTitle} />
    <div role="tablist" aria-label={copy.tabs.label} className="gul-subtabs cockpit-subtabs" onKeyDown={handleTabKeyDown}>
      <button ref={handoffsTabRef} type="button" role="tab" id={handoffsTabId}
        tabIndex={subview === "handoffs" ? 0 : -1}
        aria-selected={subview === "handoffs"} aria-controls={panelId}
        data-handoffs-subview-tab="handoffs" onClick={() => setSubview("handoffs")}>
        {copy.tabs.handoffs}
      </button>
      <button ref={memosTabRef} type="button" role="tab" id={memosTabId}
        tabIndex={subview === "memos" ? 0 : -1}
        aria-selected={subview === "memos"} aria-controls={panelId}
        data-handoffs-subview-tab="memos" onClick={() => setSubview("memos")}>
        {copy.tabs.memos}
      </button>
      <button ref={channelsTabRef} type="button" role="tab" id={channelsTabId}
        tabIndex={subview === "channels" ? 0 : -1}
        aria-selected={subview === "channels"} aria-controls={panelId}
        data-handoffs-subview-tab="channels" onClick={() => setSubview("channels")}>
        {copy.tabs.channels}
      </button>
    </div>
    <MemoRecoveryBanner recovery={activeRecovery} client={clients.memos} showPassiveNotices={subview === "memos"} />
    <div id={panelId} role="tabpanel" aria-labelledby={activeTabId} className="cockpit-subpanel">
      {subview === "memos"
        ? clients.memos
          ? <MemosView clients={clients} recovery={activeRecovery} targetMemoId={target?.memo} navigate={navigate} recoveryBackoffMs={recoveryBackoffMs} />
          : <section className="gul-empty-card cockpit-empty-card" data-memos-unavailable="true">
            <h2>{copy.tabs.memos}</h2>
            <p>{copy.state.unavailable}</p>
          </section>
        : <SorageWatchedArea subview={subview} clients={clients} saveBlob={saveBlob}
            targetHandoffId={target?.handoff} targetChannelId={target?.channel} navigate={navigate} recoveryBackoffMs={recoveryBackoffMs} />}
    </div>
  </section>;
}
