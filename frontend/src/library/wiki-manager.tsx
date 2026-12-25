import {useCallback, useEffect, useRef, useState, type FormEvent} from "react";
import {AuthFailure} from "../auth-client";
import {EmptyCard} from "../components/empty-card";
import {ErrorCard, type ObservedErrorMetadata} from "../components/error-card";
import {SubTabs} from "../components/sub-tabs";
import {Timestamp} from "../components/timestamp";
import {wikiManagerCopy as copy} from "../i18n/ko";
import {useImeSubmitGuard} from "../ime-submit";
import type {LibraryRequest} from "../platform/library-transport";
import {UntrustedText} from "../untrusted-text";
import {
  createLibraryManagerClient, LibraryReadError, type ConsoleClient, type LibraryManagerClient,
} from "./client";
import type {
  LibraryProject, ManagerAttemptAudit, ManagerNoteDetail, ManagerNoteSummaryPage,
  ManagerPersonasView, ManagerProposalApprovalResult, ManagerProposalPage,
  ManagerProposalView, ManagerProvidersView, ManagerRunListPage,
} from "./types";

type WikiTab = "providers" | "runs" | "proposals" | "personas" | "notes";
type ErrorNotice = {message: string; meta?: ObservedErrorMetadata | undefined};

function makeErrorNotice(fallback: string, err: unknown): ErrorNotice {
  if (err instanceof LibraryReadError) {
    return {message: fallback, ...(err.metadata ? {meta: err.metadata} : {})};
  }
  return {message: fallback};
}

function isUncertainWriteError(err: unknown): boolean {
  if (!(err instanceof LibraryReadError)) return true; // network/timeout error
  if (err.code === "OUTCOME_UNKNOWN" || err.code === "OPERATION_CONFLICT") return true;
  if (err.code === "FEATURE_NOT_READY" || err.code === "PROVIDER_UNAVAILABLE" || err.code === "SERVICE_UNAVAILABLE") return false;
  return err.status === 0 || err.status >= 500;
}

function isProposalApprovable(prop: ManagerProposalView): boolean {
  if (prop.kind !== "new_version_proposal" && prop.kind !== "lifecycle_proposal") return false;
  if (prop.status === "proposed") return true;
  if (prop.status === "blocked" && (prop.reason === "attempt_no_final_output" || prop.held_reason === "attempt_no_final_output")) {
    return true;
  }
  return false;
}

// Preserves real line breaks (\n) cleanly in pre-wrap blocks while escaping all
// other control characters (\p{Cc}) and bidi formatting controls (\p{Bidi_Control})
// and rendering HTML inertly as React text.
function MultilineUntrustedText({text}: {text: string}) {
  const safe = text
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map(line => line.replace(/[\p{Cc}\p{Bidi_Control}]/gu, ch =>
      `\\u{${ch.codePointAt(0)!.toString(16).toUpperCase().padStart(4, "0")}}`))
    .join("\n");
  return <>{safe}</>;
}

function StepUpForm({
  stepUp,
  busy,
  onVerified,
  onCancel,
}: {
  stepUp?: ((password: string) => Promise<void>) | undefined;
  busy: boolean;
  onVerified(): void;
  onCancel(): void;
}) {
  const password = useRef<HTMLInputElement>(null);
  const ime = useImeSubmitGuard();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ErrorNotice>();

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!stepUp || !password.current || ime.blocksSubmit() || submitting) return;
    const secret = password.current.value;
    password.current.value = "";
    setSubmitting(true);
    setError(undefined);
    try {
      await stepUp(secret);
      onVerified();
    } catch (failure) {
      const msg = failure instanceof AuthFailure && failure.kind === "credentials"
        ? copy.stepUpFailed
        : failure instanceof AuthFailure && failure.kind === "rate-limit"
          ? copy.stepUpRateLimited
          : copy.stepUpUnavailable;
      setError({message: msg, ...(failure instanceof AuthFailure && failure.metadata ? {meta: failure.metadata} : {})});
    } finally {
      setSubmitting(false);
    }
  }

  return <form
    className="wiki-manager__confirm"
    aria-label={copy.stepUpSubmit}
    onSubmit={submit}
    onKeyDown={ime.onKeyDown}
    onKeyUp={ime.onKeyUp}
  >
    <p>{copy.stepUpPrompt}</p>
    <label>
      비밀번호
      <input
        ref={password}
        type="password"
        required
        autoComplete="current-password"
        disabled={busy || submitting || !stepUp}
        onCompositionStart={ime.onCompositionStart}
        onCompositionEnd={ime.onCompositionEnd}
        onBlur={ime.onInputBlur}
      />
    </label>
    <div className="wiki-manager__actions">
      <button
        type="submit"
        disabled={busy || submitting || !stepUp}
        onClick={ime.explicitSubmit}
        onKeyDown={ime.onSubmitButtonKeyDown}
      >
        {copy.stepUpSubmit}
      </button>
      <button type="button" disabled={busy || submitting} onClick={onCancel}>{copy.cancel}</button>
    </div>
    {error && <ErrorCard message={error.message} error={error.meta} />}
  </form>;
}

export function WikiManagerView({
  request,
  client,
  workspace,
  desktop,
  stepUp,
  onOpenPath,
}: {
  request: LibraryRequest;
  client: ConsoleClient;
  workspace: string;
  desktop: boolean;
  stepUp?: ((password: string) => Promise<void>) | undefined;
  onOpenPath(subpath: string): void;
}) {
  const [accessState, setAccessState] = useState<"checking" | "local" | "remote" | "error">(desktop ? "local" : "checking");
  const [accessError, setAccessError] = useState<ErrorNotice>();
  const [accessAttempt, setAccessAttempt] = useState(0);
  const [activeTab, setActiveTab] = useState<WikiTab>("providers");
  const [managerClient, setManagerClient] = useState<LibraryManagerClient>();

  // Shared reference data (providers + personas + projects)
  const [providers, setProviders] = useState<ManagerProvidersView>();
  const [personas, setPersonas] = useState<ManagerPersonasView>();
  const [projects, setProjects] = useState<LibraryProject[]>([]);
  const [runsPage, setRunsPage] = useState<ManagerRunListPage>();
  const [selectedAttemptId, setSelectedAttemptId] = useState<string>("");
  const [attemptAudit, setAttemptAudit] = useState<ManagerAttemptAudit>();
  const [auditLoading, setAuditLoading] = useState(false);

  // Proposals state
  const [proposalStatusFilter, setProposalStatusFilter] = useState("");
  const [proposalKindFilter, setProposalKindFilter] = useState("");
  const [proposalsPage, setProposalsPage] = useState<ManagerProposalPage>();
  const [selectedProposal, setSelectedProposal] = useState<ManagerProposalView>();
  const [approveConfirmOpen, setApproveConfirmOpen] = useState(false);
  const [approveStepUpNeeded, setApproveStepUpNeeded] = useState(false);
  const [approveResult, setApproveResult] = useState<ManagerProposalApprovalResult>();
  const [approvePendingOpId, setApprovePendingOpId] = useState<string>("");

  // Notes state
  const [noteScopeFilter, setNoteScopeFilter] = useState("");
  const [noteIncludeExpired, setNoteIncludeExpired] = useState(true);
  const [notesPage, setNotesPage] = useState<ManagerNoteSummaryPage>();
  const [selectedNote, setSelectedNote] = useState<ManagerNoteDetail>();
  const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
  const [deleteStepUpNeeded, setDeleteStepUpNeeded] = useState(false);

  // Run Admission form state
  const [admitIncludeLibrary, setAdmitIncludeLibrary] = useState(false);
  const [admitProjectIds, setAdmitProjectIds] = useState<string[]>([]);
  const [admitPersonaId, setAdmitPersonaId] = useState("");
  const [admitWebSearch, setAdmitWebSearch] = useState(false);
  const [admitConfirmed, setAdmitConfirmed] = useState(false);
  const [admitPendingOpId, setAdmitPendingOpId] = useState<string>("");

  const [busy, setBusy] = useState(false);
  const [statusMessage, setStatusMessage] = useState("");
  const [error, setError] = useState<ErrorNotice>();

  // Monotonic sequence counters to guard against stale out-of-order responses
  // and stale in-flight Step-Up verification callbacks after close/switch.
  const runsReqSeq = useRef(0);
  const proposalsReqSeq = useRef(0);
  const notesReqSeq = useRef(0);
  const auditReqSeq = useRef(0);
  const approveStepUpGenRef = useRef(0);
  const deleteStepUpGenRef = useRef(0);

  // Determine Mac-local vs Remote access without conflating Local loopback with Remote,
  // and without falsely showing "Mac-local only" on transient ConsoleIdentity errors.
  useEffect(() => {
    if (desktop) {
      setAccessState("local");
      setAccessError(undefined);
      return;
    }
    const controller = new AbortController();
    setAccessState("checking");
    setAccessError(undefined);
    void client.identity().then(id => {
      if (controller.signal.aborted) return;
      setAccessState(id.local_ingress === true ? "local" : "remote");
    }).catch(err => {
      if (controller.signal.aborted) return;
      setAccessState("error");
      setAccessError(makeErrorNotice(copy.accessCheckFailed, err));
    });
    return () => controller.abort();
  }, [client, desktop, accessAttempt]);

  // Create manager client only when Mac-local is confirmed.
  useEffect(() => {
    if (accessState !== "local") {
      setManagerClient(undefined);
      return;
    }
    const controller = new AbortController();
    const mgr = createLibraryManagerClient(request, workspace, controller.signal);
    setManagerClient(mgr);
    return () => controller.abort();
  }, [accessState, request, workspace]);

  const handleManagerFailure = useCallback((fallback: string, err: unknown) => {
    if (err instanceof LibraryReadError && err.status === 403 && err.code === "DENIED") {
      setAccessState("remote");
      return;
    }
    setError(makeErrorNotice(fallback, err));
  }, []);

  const loadProviders = useCallback(async (mgr: LibraryManagerClient) => {
    const res = await mgr.call("GetProviders", {});
    setProviders(res.data);
  }, []);

  const loadPersonas = useCallback(async (mgr: LibraryManagerClient) => {
    const res = await mgr.call("GetPersonas", {});
    setPersonas(res.data);
  }, []);

  const loadRuns = useCallback(async (mgr: LibraryManagerClient, cursor?: string) => {
    const seq = ++runsReqSeq.current;
    const res = await mgr.call("ListRuns", {limit: 50, ...(cursor ? {cursor} : {})});
    if (seq !== runsReqSeq.current) return;
    setRunsPage(prev => cursor && prev
      ? {items: [...prev.items, ...res.data.items], next_cursor: res.data.next_cursor}
      : res.data);
  }, []);

  const loadProposals = useCallback(async (mgr: LibraryManagerClient, cursor?: string) => {
    const seq = ++proposalsReqSeq.current;
    const res = await mgr.call("ListProposals", {
      limit: 50,
      ...(proposalStatusFilter ? {status: proposalStatusFilter} : {}),
      ...(proposalKindFilter ? {kind: proposalKindFilter} : {}),
      ...(cursor ? {cursor} : {}),
    });
    if (seq !== proposalsReqSeq.current) return;
    setProposalsPage(prev => cursor && prev
      ? {items: [...prev.items, ...res.data.items], next_cursor: res.data.next_cursor}
      : res.data);
  }, [proposalKindFilter, proposalStatusFilter]);

  const loadNotes = useCallback(async (mgr: LibraryManagerClient, cursor?: string) => {
    const seq = ++notesReqSeq.current;
    const res = await mgr.call("ListNotes", {
      limit: 50,
      include_expired: noteIncludeExpired,
      ...(noteScopeFilter ? {scope_kind: noteScopeFilter} : {}),
      ...(cursor ? {cursor} : {}),
    });
    if (seq !== notesReqSeq.current) return;
    setNotesPage(prev => cursor && prev
      ? {items: [...prev.items, ...res.data.items], next_cursor: res.data.next_cursor}
      : res.data);
  }, [noteIncludeExpired, noteScopeFilter]);

  // Load providers & personas baseline once when Mac-local client mounts.
  useEffect(() => {
    if (!managerClient) return;
    let active = true;
    setError(undefined);
    void Promise.all([
      loadProviders(managerClient),
      loadPersonas(managerClient),
      client.projects().then(res => { if (active) setProjects(res.items); }).catch(() => {}),
    ]).catch(err => {
      if (active) handleManagerFailure(copy.loadFailed, err);
    });
    return () => { active = false; };
  }, [managerClient, client, loadProviders, loadPersonas, handleManagerFailure]);

  // Load tab-specific data on tab switch or filter change.
  useEffect(() => {
    if (!managerClient) return;
    let active = true;
    setError(undefined);
    const work = async () => {
      if (activeTab === "providers") await loadProviders(managerClient);
      else if (activeTab === "runs") await loadRuns(managerClient);
      else if (activeTab === "proposals") await loadProposals(managerClient);
      else if (activeTab === "personas") await loadPersonas(managerClient);
      else if (activeTab === "notes") await loadNotes(managerClient);
    };
    void work().catch(err => {
      if (active) handleManagerFailure(copy.loadFailed, err);
    });
    return () => { active = false; };
  }, [managerClient, activeTab, loadProviders, loadRuns, loadProposals, loadPersonas, loadNotes, handleManagerFailure]);

  async function refreshCurrentTab() {
    if (!managerClient || busy) return;
    setBusy(true);
    setError(undefined);
    setStatusMessage("");
    try {
      if (activeTab === "providers") await loadProviders(managerClient);
      else if (activeTab === "runs") {
        await Promise.all([loadProviders(managerClient), loadRuns(managerClient)]);
      } else if (activeTab === "proposals") await loadProposals(managerClient);
      else if (activeTab === "personas") await loadPersonas(managerClient);
      else if (activeTab === "notes") await loadNotes(managerClient);
    } catch (err) {
      handleManagerFailure(copy.loadFailed, err);
    } finally {
      setBusy(false);
    }
  }

  async function loadMore(kind: "runs" | "proposals" | "notes", cursor: string) {
    if (!managerClient || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      if (kind === "runs") await loadRuns(managerClient, cursor);
      else if (kind === "proposals") await loadProposals(managerClient, cursor);
      else await loadNotes(managerClient, cursor);
    } catch (err) {
      handleManagerFailure(copy.loadFailed, err);
    } finally {
      setBusy(false);
    }
  }

  async function inspectAttempt(attemptId: string) {
    if (!managerClient) return;
    const seq = ++auditReqSeq.current;
    setSelectedAttemptId(attemptId);
    setAttemptAudit(undefined);
    setAuditLoading(true);
    setError(undefined);
    try {
      const res = await managerClient.call("GetAttemptAudit", {attempt_id: attemptId});
      if (seq === auditReqSeq.current) setAttemptAudit(res.data);
    } catch (err) {
      if (seq === auditReqSeq.current) handleManagerFailure(copy.runs.auditFailed, err);
    } finally {
      if (seq === auditReqSeq.current) setAuditLoading(false);
    }
  }

  async function submitAdmitRun(event: FormEvent) {
    event.preventDefault();
    if (!managerClient || busy || !providers?.ai_enabled || !admitConfirmed) return;
    if (!admitIncludeLibrary && admitProjectIds.length === 0) {
      setError({message: copy.runs.admitNeedScope});
      return;
    }
    setBusy(true);
    setError(undefined);
    setStatusMessage("");
    // Reuse retained idempotency key when retrying an uncertain run admission.
    const hadUncertain = admitPendingOpId !== "";
    const key = admitPendingOpId || crypto.randomUUID();
    let admitted = false;
    try {
      const res = await managerClient.call("AdmitRun", {
        ...(admitProjectIds.length > 0 ? {project_ids: admitProjectIds} : {}),
        ...(admitIncludeLibrary ? {include_library: true} : {}),
        ...(admitPersonaId ? {persona_id: admitPersonaId} : {}),
        ...(admitWebSearch ? {web_search: true} : {}),
        key,
        confirmed: true,
      });
      admitted = true;
      setAdmitConfirmed(false);
      // Real Haeryong returns 202 with {origin, config_revision, jobs}.
      if (res.data.jobs && Array.isArray(res.data.jobs)) {
        setAdmitPendingOpId("");
        setStatusMessage(`${copy.runs.admitted} (${res.data.jobs.length})`);
      } else if (res.status === 202 && res.data.operation_id) {
        setAdmitPendingOpId(res.data.operation_id);
        setStatusMessage(copy.runs.admitPending);
      } else {
        setAdmitPendingOpId("");
        setStatusMessage(copy.runs.admitted);
      }
    } catch (err) {
      if (isUncertainWriteError(err)) {
        setAdmitPendingOpId(key);
        handleManagerFailure(copy.outcomeUncertain, err);
      } else if (hadUncertain && err instanceof LibraryReadError && (err.status === 429 || err.code === "FEATURE_NOT_READY")) {
        // Preserve previously uncertain key so outcome lookup remains available.
        setAdmitPendingOpId(key);
        handleManagerFailure(copy.outcomeUncertain, err);
      } else {
        setAdmitPendingOpId("");
        handleManagerFailure(copy.runs.admitFailed, err);
      }
    }
    if (admitted) {
      try {
        await loadRuns(managerClient);
      } catch (reloadErr) {
        handleManagerFailure(copy.refreshAfterWriteFailed, reloadErr);
      }
    }
    setBusy(false);
  }

  async function checkOperationOutcome(operationId: string, kind: "run" | "proposal") {
    if (!managerClient || busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const res = await managerClient.call("GetOperationOutcome", {operation_id: operationId});
      if (res.data.state === "completed") {
        if (kind === "run") {
          setAdmitPendingOpId("");
          setAdmitConfirmed(false);
          setStatusMessage(copy.runs.admitted);
          await loadRuns(managerClient).catch(reloadErr => handleManagerFailure(copy.refreshAfterWriteFailed, reloadErr));
        } else {
          approveStepUpGenRef.current++;
          setApprovePendingOpId("");
          setApproveConfirmOpen(false);
          setApproveStepUpNeeded(false);
          setStatusMessage(copy.proposals.approved);
          if (res.data.result && typeof res.data.result === "object") {
            setApproveResult(res.data.result as ManagerProposalApprovalResult);
          }
          await loadProposals(managerClient).catch(reloadErr => handleManagerFailure(copy.refreshAfterWriteFailed, reloadErr));
          if (selectedProposal) {
            const refreshed = await managerClient.call("GetProposal", {proposal_id: selectedProposal.finding_id}).catch(() => undefined);
            if (refreshed) setSelectedProposal(refreshed.data);
          }
        }
      } else if (res.data.state === "failed") {
        if (kind === "run") setAdmitPendingOpId("");
        else setApprovePendingOpId("");
        setError({message: kind === "run" ? copy.runs.admitFailed : copy.proposals.approveFailed});
      } else {
        setStatusMessage(kind === "run" ? copy.runs.admitPending : copy.proposals.approvePending);
      }
    } catch (err) {
      handleManagerFailure(copy.outcomeUncertain, err);
    } finally {
      setBusy(false);
    }
  }

  async function openProposal(findingId: string) {
    if (!managerClient) return;
    approveStepUpGenRef.current++;
    setError(undefined);
    setStatusMessage("");
    setApproveConfirmOpen(false);
    setApproveStepUpNeeded(false);
    setApproveResult(undefined);
    setApprovePendingOpId("");
    setBusy(true);
    try {
      const res = await managerClient.call("GetProposal", {proposal_id: findingId});
      setSelectedProposal(res.data);
    } catch (err) {
      handleManagerFailure(copy.loadFailed, err);
    } finally {
      setBusy(false);
    }
  }

  async function executeApproveProposal() {
    if (!managerClient || !selectedProposal || busy) return;
    if (selectedProposal.correction?.base_is_current === false) {
      setError({message: copy.proposals.staleBaseWarning});
      return;
    }
    setBusy(true);
    setError(undefined);
    setStatusMessage("");
    setApproveStepUpNeeded(false);
    // Reuse retained idempotency key when retrying an uncertain proposal approval.
    const hadUncertain = approvePendingOpId !== "";
    const key = approvePendingOpId || crypto.randomUUID();
    const expectedRev = selectedProposal.lifecycle?.expected_revision !== undefined
      ? Number(selectedProposal.lifecycle.expected_revision)
      : undefined;
    const impactDigest = selectedProposal.lifecycle?.impact_digest || undefined;
    let succeeded = false;
    try {
      const res = await managerClient.call("ApproveProposal", {
        proposal_id: selectedProposal.finding_id,
        if_match: selectedProposal.etag,
        ...(expectedRev && Number.isFinite(expectedRev) ? {expected_revision: expectedRev} : {}),
        ...(impactDigest ? {impact_digest: impactDigest} : {}),
        key,
        confirmed: true,
      });
      succeeded = true;
      setApproveConfirmOpen(false);
      if (res.status === 202 && res.data.operation_id) {
        setApprovePendingOpId(res.data.operation_id);
        setStatusMessage(copy.proposals.approvePending);
      } else {
        setApprovePendingOpId("");
        setApproveResult(res.data);
        setStatusMessage(copy.proposals.approved);
      }
    } catch (err) {
      if (err instanceof LibraryReadError && err.code === "STEP_UP_REQUIRED") {
        setApproveStepUpNeeded(true);
      } else if (isUncertainWriteError(err)) {
        // Check uncertain outcomes (including 409 OUTCOME_UNKNOWN / OPERATION_CONFLICT) BEFORE 409/412 conflict refresh!
        setApprovePendingOpId(key);
        handleManagerFailure(copy.outcomeUncertain, err);
      } else if (hadUncertain && err instanceof LibraryReadError && (err.status === 429 || err.code === "FEATURE_NOT_READY")) {
        // Preserve previously uncertain key so outcome lookup remains available.
        setApprovePendingOpId(key);
        handleManagerFailure(copy.outcomeUncertain, err);
      } else if (err instanceof LibraryReadError && (err.status === 412 || err.status === 409)) {
        // Stale ETag or status transition conflict: clear pending key and auto-refresh proposal detail.
        setApprovePendingOpId("");
        setApproveConfirmOpen(false);
        handleManagerFailure(copy.proposals.approveConflictRefreshed, err);
        const refreshed = await managerClient.call("GetProposal", {proposal_id: selectedProposal.finding_id}).catch(() => undefined);
        if (refreshed) setSelectedProposal(refreshed.data);
        await loadProposals(managerClient).catch(() => {});
      } else {
        setApprovePendingOpId("");
        handleManagerFailure(copy.proposals.approveFailed, err);
      }
    }
    if (succeeded) {
      try {
        await loadProposals(managerClient);
        const refreshed = await managerClient.call("GetProposal", {proposal_id: selectedProposal.finding_id}).catch(() => undefined);
        if (refreshed) setSelectedProposal(refreshed.data);
      } catch (reloadErr) {
        handleManagerFailure(copy.refreshAfterWriteFailed, reloadErr);
      }
    }
    setBusy(false);
  }

  async function openNote(noteId: string) {
    if (!managerClient) return;
    deleteStepUpGenRef.current++;
    setError(undefined);
    setStatusMessage("");
    setDeleteConfirmOpen(false);
    setDeleteStepUpNeeded(false);
    setBusy(true);
    try {
      const res = await managerClient.call("GetNote", {note_id: noteId});
      setSelectedNote(res.data);
    } catch (err) {
      handleManagerFailure(copy.loadFailed, err);
    } finally {
      setBusy(false);
    }
  }

  async function executeDeleteNote() {
    if (!managerClient || !selectedNote || busy) return;
    setBusy(true);
    setError(undefined);
    setStatusMessage("");
    setDeleteStepUpNeeded(false);
    let deleted = false;
    let uncertain = false;
    try {
      await managerClient.call("DeleteNote", {note_id: selectedNote.note_id, confirmed: true});
      deleted = true;
      setDeleteConfirmOpen(false);
      setSelectedNote(undefined);
      setStatusMessage(copy.notes.deleted);
    } catch (err) {
      if (err instanceof LibraryReadError && err.code === "STEP_UP_REQUIRED") {
        setDeleteStepUpNeeded(true);
      } else if (isUncertainWriteError(err)) {
        uncertain = true;
        setDeleteConfirmOpen(false);
        handleManagerFailure(copy.notes.deleteUncertain, err);
      } else {
        handleManagerFailure(copy.notes.deleteFailed, err);
      }
    }
    if (deleted || uncertain) {
      try {
        await loadNotes(managerClient);
      } catch (reloadErr) {
        if (deleted) handleManagerFailure(copy.refreshAfterWriteFailed, reloadErr);
      }
    }
    setBusy(false);
  }

  if (accessState === "checking") {
    return <section className="library-panel wiki-manager" data-library-slot="epic-012-wiki-manager" data-wiki-manager-state="checking" aria-label={copy.title}>
      <h2>{copy.title}</h2>
      <p role="status">{copy.checkingAccess}</p>
    </section>;
  }

  if (accessState === "error") {
    return <section className="library-panel wiki-manager" data-library-slot="epic-012-wiki-manager" data-wiki-manager-state="access-error" aria-label={copy.title}>
      <h2>{copy.title}</h2>
      <ErrorCard message={accessError?.message ?? copy.accessCheckFailed} error={accessError?.meta} />
      <div className="wiki-manager__actions">
        <button type="button" onClick={() => setAccessAttempt(n => n + 1)}>{copy.retry}</button>
      </div>
    </section>;
  }

  if (accessState === "remote") {
    return <section className="library-panel wiki-manager" data-library-slot="epic-012-wiki-manager" data-wiki-manager-state="remote-blocked" aria-label={copy.title}>
      <h2>{copy.title}</h2>
      <EmptyCard title={copy.remoteOnlyTitle} message={copy.remoteOnlyMessage} />
    </section>;
  }

  const personaEntries = Object.entries(personas?.items ?? {});
  const projectBindings = Object.entries(personas?.projects ?? {});
  const projectNameMap = new Map(projects.map(p => [p.project_id, p.name]));
  const proposalCanApprove = selectedProposal ? isProposalApprovable(selectedProposal) : false;
  const proposalStaleBase = selectedProposal?.correction?.base_is_current === false;
  const proposalBlockedOverride = selectedProposal?.status === "blocked" &&
    (selectedProposal.reason === "attempt_no_final_output" || selectedProposal.held_reason === "attempt_no_final_output");

  return <section className="library-panel wiki-manager" data-library-slot="epic-012-wiki-manager" data-wiki-manager-state="local" aria-label={copy.title}>
    <div className="wiki-manager__header">
      <div>
        <h2>{copy.title}</h2>
        <p className="library-console-scope">{copy.subtitle}</p>
      </div>
      <button type="button" disabled={busy} onClick={() => void refreshCurrentTab()}>{copy.refresh}</button>
    </div>

    <SubTabs<WikiTab>
      label={copy.tabsLabel}
      activeId={activeTab}
      onChange={tab => {
        approveStepUpGenRef.current++;
        deleteStepUpGenRef.current++;
        setActiveTab(tab);
        setError(undefined);
        setStatusMessage("");
        setApproveConfirmOpen(false);
        setApproveStepUpNeeded(false);
        setApprovePendingOpId("");
        setDeleteConfirmOpen(false);
        setDeleteStepUpNeeded(false);
      }}
      items={[
        {id: "providers", label: copy.tabs.providers, count: providers?.items.length},
        {id: "runs", label: copy.tabs.runs, count: runsPage?.items.length},
        {id: "proposals", label: copy.tabs.proposals, count: proposalsPage?.items.length},
        {id: "personas", label: copy.tabs.personas, count: personaEntries.length},
        {id: "notes", label: copy.tabs.notes, count: notesPage?.items.length},
      ]}
    />

    {statusMessage && <p role="status">{statusMessage}</p>}
    {error && <ErrorCard message={error.message} error={error.meta} />}

    {activeTab === "providers" && <section aria-label={copy.providers.title} className="wiki-manager">
      <h3>{copy.providers.title}</h3>
      {!providers ? <p role="status">{copy.loading}</p> : <>
        <div className="wiki-manager__summary">
          <span className="library-badge" data-ai-enabled={String(providers.ai_enabled)}>
            {providers.ai_enabled ? copy.providers.aiEnabled : copy.providers.aiDisabled}
          </span>
          <span className="library-badge">
            {providers.dolgorae_configured ? copy.providers.dolgoraeConfigured : copy.providers.dolgoraeNotConfigured}
          </span>
          <span className="library-badge" data-dolgorae-ready={String(providers.dolgorae_ready)}>
            {providers.dolgorae_ready ? copy.providers.dolgoraeReady : copy.providers.dolgoraeNotReady}
          </span>
          <span className="library-badge tabular-nums">rev {String(providers.config_revision)}</span>
        </div>

        <div>
          <h4>{copy.providers.defaultsTitle}</h4>
          <ul className="gul-list-stack">
            {Object.entries(providers.defaults).map(([kind, prov]) => (
              <li key={kind}>
                <strong>{copy.providers.sessionKinds[kind] ?? kind}</strong>:{" "}
                <UntrustedText plain text={prov} />
              </li>
            ))}
          </ul>
        </div>

        {providers.items.length === 0 ? <EmptyCard message={copy.providers.empty} /> : (
          <div className="wiki-manager__grid">
            {providers.items.map(item => (
              <article key={item.provider_id} className="wiki-manager__card" data-provider-id={item.provider_id}>
                <div className="wiki-manager__header">
                  <strong><UntrustedText plain text={item.provider_id} /></strong>
                  <span className="library-badge">
                    {copy.providers.stateLabels[item.state] ?? item.state}
                  </span>
                </div>
                <p>
                  {copy.providers.driver}: <span className="wiki-manager__mono"><UntrustedText plain text={item.driver_id ?? "—"} /></span>
                  {item.minimum_version && <> · {copy.providers.minVersion}: <UntrustedText plain text={item.minimum_version} /></>}
                </p>
                <p>
                  {copy.providers.authMode}: <UntrustedText plain text={item.authentication_mode ?? "unknown"} />
                  {item.version && <> · <UntrustedText plain text={item.version} /></>}
                </p>
                {item.reason && <p><UntrustedText plain text={item.reason} /></p>}
                <div className="wiki-manager__summary">
                  {item.standing_agy_applied && <span className="library-badge">{copy.providers.standingAgy}</span>}
                  {item.web_search_present !== undefined && (
                    <span className="library-badge">{copy.providers.webSearchPresent}: {item.web_search_present ? copy.providers.yes : copy.providers.no}</span>
                  )}
                  {item.workspace_file_deletion !== undefined && (
                    <span className="library-badge">{copy.providers.workspaceFileDeletion}: {item.workspace_file_deletion ? copy.providers.yes : copy.providers.no}</span>
                  )}
                </div>
                <p>
                  {copy.providers.approvals}:{" "}
                  {item.approvals.length === 0 ? copy.providers.none : item.approvals.join(", ")}
                </p>
              </article>
            ))}
          </div>
        )}
      </>}
    </section>}

    {activeTab === "runs" && <section aria-label={copy.runs.title} className="wiki-manager">
      <h3>{copy.runs.admitTitle}</h3>
      {providers && !providers.ai_enabled && (
        <p role="status" data-wiki-ai-disabled="true">{copy.runs.aiDisabledNotice}</p>
      )}
      <form className="wiki-manager__card" onSubmit={submitAdmitRun} aria-label={copy.runs.admitTitle}>
        <label className="read-checkbox">
          <input
            type="checkbox"
            checked={admitIncludeLibrary}
            disabled={busy || !providers?.ai_enabled}
            onChange={e => { setAdmitIncludeLibrary(e.target.checked); setAdmitPendingOpId(""); setAdmitConfirmed(false); }}
          />
          {copy.runs.scopeLibrary}
        </label>

        {projects.length > 0 && <fieldset disabled={busy || !providers?.ai_enabled}>
          <legend>{copy.runs.scopeProjects}</legend>
          <div className="wiki-manager__actions">
            {projects.map(p => (
              <label key={p.project_id} className="read-checkbox">
                <input
                  type="checkbox"
                  checked={admitProjectIds.includes(p.project_id)}
                  onChange={e => {
                    setAdmitPendingOpId("");
                    setAdmitConfirmed(false);
                    setAdmitProjectIds(prev => e.target.checked
                      ? [...prev, p.project_id]
                      : prev.filter(id => id !== p.project_id));
                  }}
                />
                <UntrustedText plain text={p.name} />
              </label>
            ))}
          </div>
        </fieldset>}

        <label>
          {copy.runs.personaLabel}
          <select
            value={admitPersonaId}
            disabled={busy || !providers?.ai_enabled}
            onChange={e => { setAdmitPersonaId(e.target.value); setAdmitPendingOpId(""); setAdmitConfirmed(false); }}
          >
            <option value="">{copy.runs.personaDefault}</option>
            {personaEntries.map(([id, p]) => (
              <option key={id} value={id}>{p.name} ({id})</option>
            ))}
          </select>
        </label>

        <label className="read-checkbox">
          <input
            type="checkbox"
            checked={admitWebSearch}
            disabled={busy || !providers?.ai_enabled}
            onChange={e => { setAdmitWebSearch(e.target.checked); setAdmitPendingOpId(""); setAdmitConfirmed(false); }}
          />
          {copy.runs.webSearchLabel}
        </label>

        <label className="read-checkbox">
          <input
            type="checkbox"
            data-wiki-admit-confirm="true"
            checked={admitConfirmed}
            disabled={busy || !providers?.ai_enabled}
            onChange={e => setAdmitConfirmed(e.target.checked)}
          />
          {copy.runs.admitConfirmLabel}
        </label>

        <div className="wiki-manager__actions">
          <button type="submit" disabled={busy || !providers?.ai_enabled || !admitConfirmed}>
            {copy.runs.admitButton}
          </button>
          {admitPendingOpId && (
            <button type="button" disabled={busy} onClick={() => void checkOperationOutcome(admitPendingOpId, "run")}>
              {copy.checkOutcome}
            </button>
          )}
        </div>
      </form>

      <h3>{copy.runs.listTitle}</h3>
      {!runsPage ? <p role="status">{copy.loading}</p> :
        runsPage.items.length === 0 ? <EmptyCard message={copy.runs.empty} /> : <>
          <div className="wiki-manager__grid">
            {runsPage.items.map(run => (
              <article key={run.job_id} className="wiki-manager__card">
                <div className="wiki-manager__header">
                  <span className="wiki-manager__mono">{run.job_id}</span>
                  <span className="library-badge"><UntrustedText plain text={run.state} /></span>
                </div>
                <p>
                  {run.scope_kind}
                  {run.provider_id && <> · <UntrustedText plain text={run.provider_id} /></>}
                  {run.persona_id && <> · <UntrustedText plain text={run.persona_id} /></>}
                  {run.gates_passed !== undefined && (
                    <> · {run.gates_passed ? copy.runs.gatesPassed : copy.runs.gatesRefused}</>
                  )}
                </p>
                {run.refusal_reason && <p><UntrustedText plain text={run.refusal_reason} /></p>}
                <p><Timestamp value={run.updated_at} /></p>
                {run.attempt_ids.length > 0 && (
                  <div className="wiki-manager__actions">
                    {run.attempt_ids.map(attId => (
                      <button key={attId} type="button" onClick={() => void inspectAttempt(attId)}>
                        {copy.runs.attemptsLabel}: {attId}
                      </button>
                    ))}
                  </div>
                )}
              </article>
            ))}
          </div>
          {runsPage.next_cursor && (
            <button type="button" disabled={busy} onClick={() => void loadMore("runs", runsPage.next_cursor ?? "")}>
              {copy.more}
            </button>
          )}
        </>}

      <section aria-label={copy.runs.auditTitle} className="wiki-manager__card">
        <h4>{copy.runs.auditTitle}</h4>
        {auditLoading ? <p role="status">{copy.runs.auditLoading}</p> :
          !attemptAudit ? <p>{copy.runs.auditEmpty}</p> : <>
            <div className="wiki-manager__header">
              <strong className="wiki-manager__mono"><UntrustedText plain text={attemptAudit.attempt_id} /></strong>
              <span className="library-badge"><UntrustedText plain text={attemptAudit.state} /></span>
            </div>
            <p>
              job: <span className="wiki-manager__mono">{attemptAudit.job_id}</span>
              {attemptAudit.provider_id && <> · provider: <UntrustedText plain text={attemptAudit.provider_id} /></>}
              {attemptAudit.persona_id && <> · persona: <UntrustedText plain text={attemptAudit.persona_id} /></>}
            </p>
            {attemptAudit.reason && <p><UntrustedText plain text={attemptAudit.reason} /></p>}
            {attemptAudit.dolgorae && <>
              <div className="wiki-manager__summary">
                <span className="library-badge">
                  {attemptAudit.dolgorae.gates_passed ? copy.runs.gatesPassed : copy.runs.gatesRefused}
                </span>
                {attemptAudit.dolgorae.driver_id && <span className="library-badge"><UntrustedText plain text={attemptAudit.dolgorae.driver_id} /></span>}
                {attemptAudit.dolgorae.session_kind && <span className="library-badge"><UntrustedText plain text={attemptAudit.dolgorae.session_kind} /></span>}
                {attemptAudit.dolgorae.caller_ref && <span className="library-badge wiki-manager__mono"><UntrustedText plain text={attemptAudit.dolgorae.caller_ref} /></span>}
              </div>
              {attemptAudit.dolgorae.daemon_binary?.version && (
                <p className="wiki-manager__mono">daemon: <UntrustedText plain text={attemptAudit.dolgorae.daemon_binary.version} /></p>
              )}
              {attemptAudit.dolgorae.driver_binary?.version && (
                <p className="wiki-manager__mono">driver: <UntrustedText plain text={attemptAudit.dolgorae.driver_binary.version} /></p>
              )}
              {attemptAudit.dolgorae.refusal_reason && <p><UntrustedText plain text={attemptAudit.dolgorae.refusal_reason} /></p>}
              {attemptAudit.dolgorae.gates && attemptAudit.dolgorae.gates.length > 0 && <>
                <table className="wiki-manager__audit-table">
                  <thead>
                    <tr>
                      <th>Gate</th>
                      <th>{copy.runs.gateOutcome}</th>
                      <th>{copy.runs.gateEvidence}</th>
                      <th>사유</th>
                    </tr>
                  </thead>
                  <tbody>
                    {attemptAudit.dolgorae.gates.map(g => (
                      <tr key={g.gate}>
                        <td className="wiki-manager__mono"><UntrustedText plain text={g.gate} /></td>
                        <td><UntrustedText plain text={g.outcome} /></td>
                        <td><UntrustedText plain text={g.evidence ?? "—"} /></td>
                        <td><UntrustedText plain text={g.reason ?? "—"} /></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                <div className="wiki-manager__audit-cards" aria-label={copy.runs.auditTitle}>
                  {attemptAudit.dolgorae.gates.map(g => (
                    <div key={g.gate} className="wiki-manager__card">
                      <strong className="wiki-manager__mono"><UntrustedText plain text={g.gate} /></strong>
                      <p>
                        {copy.runs.gateOutcome}: <UntrustedText plain text={g.outcome} /> ·{" "}
                        {copy.runs.gateEvidence}: <UntrustedText plain text={g.evidence ?? "—"} />
                      </p>
                      {g.reason && <p><UntrustedText plain text={g.reason} /></p>}
                    </div>
                  ))}
                </div>
              </>}
              {attemptAudit.dolgorae.exit_proof && (
                <p>
                  <strong>{copy.runs.exitProof}</strong>: leader_exit={String(attemptAudit.dolgorae.exit_proof.leader_exit)} · pgid_empty=<UntrustedText plain text={attemptAudit.dolgorae.exit_proof.pgid_empty ?? "unknown"} />
                </p>
              )}
              {attemptAudit.dolgorae.purge && (
                <p>
                  <strong>{copy.runs.purgeResult}</strong>: attempted={String(attemptAudit.dolgorae.purge.attempted)} · confirmed={String(attemptAudit.dolgorae.purge.confirmed)}
                  {attemptAudit.dolgorae.purge.error && <> · <UntrustedText plain text={attemptAudit.dolgorae.purge.error} /></>}
                </p>
              )}
              {attemptAudit.dolgorae.web_search_activity && (
                <p>
                  <strong>{copy.runs.webSearchActivity}</strong>: used={String(attemptAudit.dolgorae.web_search_activity.used)}
                  {attemptAudit.dolgorae.web_search_activity.note && <> · <UntrustedText plain text={attemptAudit.dolgorae.web_search_activity.note} /></>}
                </p>
              )}
              {attemptAudit.dolgorae.changed_paths && attemptAudit.dolgorae.changed_paths.length > 0 && (
                <p><strong>{copy.runs.changedPaths}</strong>: <UntrustedText plain text={attemptAudit.dolgorae.changed_paths.join(", ")} /></p>
              )}
              {attemptAudit.dolgorae.removed_paths && attemptAudit.dolgorae.removed_paths.length > 0 && (
                <p><strong>{copy.runs.removedPaths}</strong>: <UntrustedText plain text={attemptAudit.dolgorae.removed_paths.join(", ")} /></p>
              )}
            </>}
            {selectedAttemptId && (
              <button type="button" onClick={() => { setSelectedAttemptId(""); setAttemptAudit(undefined); }}>
                {copy.close}
              </button>
            )}
          </>}
      </section>
    </section>}

    {activeTab === "proposals" && <section aria-label={copy.proposals.title} className="wiki-manager">
      <h3>{copy.proposals.title}</h3>
      <div className="library-toolbar">
        <label>
          {copy.proposals.statusFilter}
          <select value={proposalStatusFilter} onChange={e => setProposalStatusFilter(e.target.value)}>
            <option value="">{copy.proposals.all}</option>
            {Object.entries(copy.proposals.statusLabels).map(([val, label]) => (
              <option key={val} value={val}>{label}</option>
            ))}
          </select>
        </label>
        <label>
          {copy.proposals.kindFilter}
          <select value={proposalKindFilter} onChange={e => setProposalKindFilter(e.target.value)}>
            <option value="">{copy.proposals.all}</option>
            {Object.entries(copy.proposals.kindLabels).map(([val, label]) => (
              <option key={val} value={val}>{label}</option>
            ))}
          </select>
        </label>
      </div>

      {!proposalsPage ? <p role="status">{copy.loading}</p> :
        proposalsPage.items.length === 0 ? <EmptyCard message={copy.proposals.empty} /> : <>
          <div className="wiki-manager__grid">
            {proposalsPage.items.map(prop => (
              <article key={prop.finding_id} className="wiki-manager__card">
                <div className="wiki-manager__header">
                  <strong>{copy.proposals.kindLabels[prop.kind] ?? prop.kind}</strong>
                  <span className="library-badge">{copy.proposals.statusLabels[prop.status] ?? prop.status}</span>
                </div>
                <p><UntrustedText plain text={prop.rationale} /></p>
                <p className="wiki-manager__mono">
                  {prop.finding_id}
                  {prop.document_id && <> · doc {prop.document_id}</>}
                </p>
                <p><Timestamp value={prop.updated_at} /></p>
                <button type="button" disabled={busy} onClick={() => void openProposal(prop.finding_id)}>
                  {copy.proposals.openDetail}
                </button>
              </article>
            ))}
          </div>
          {proposalsPage.next_cursor && (
            <button type="button" disabled={busy} onClick={() => void loadMore("proposals", proposalsPage.next_cursor ?? "")}>
              {copy.more}
            </button>
          )}
        </>}

      {selectedProposal && <section aria-label={copy.proposals.detailTitle} className="wiki-manager__card">
        <div className="wiki-manager__header">
          <h4>{copy.proposals.detailTitle}</h4>
          <button type="button" onClick={() => {
            approveStepUpGenRef.current++;
            setSelectedProposal(undefined);
            setApproveConfirmOpen(false);
            setApproveStepUpNeeded(false);
            setApprovePendingOpId("");
          }}>
            {copy.close}
          </button>
        </div>
        <p className="wiki-manager__mono">
          {selectedProposal.finding_id} · rev {String(selectedProposal.revision)} · {selectedProposal.etag}
        </p>
        <p>
          <strong>{copy.proposals.targetProject}</strong>:{" "}
          <span className="wiki-manager__mono">
            <UntrustedText plain text={projectNameMap.get(selectedProposal.project_id) ?? selectedProposal.project_id} /> ({selectedProposal.project_id})
          </span>
          {selectedProposal.document_id && <> · <strong>{copy.proposals.targetDocument}</strong>: <span className="wiki-manager__mono">{selectedProposal.document_id}</span></>}
          {selectedProposal.version_id && <> · <strong>{copy.proposals.targetVersion}</strong>: <span className="wiki-manager__mono">{selectedProposal.version_id}</span></>}
        </p>
        <p><strong>{copy.proposals.rationale}</strong>: <UntrustedText plain text={selectedProposal.rationale} /></p>
        {selectedProposal.uncertainty && (
          <p><strong>{copy.proposals.uncertainty}</strong>: <UntrustedText plain text={selectedProposal.uncertainty} /></p>
        )}
        {selectedProposal.held_reason && (
          <p><strong>{copy.proposals.heldReason}</strong>: <UntrustedText plain text={selectedProposal.held_reason} /></p>
        )}
        {selectedProposal.correction && <>
          <p className="wiki-manager__mono"><UntrustedText plain text={selectedProposal.correction.page_path} /></p>
          {proposalStaleBase && (
            <p role="alert" data-wiki-stale-base="true">{copy.proposals.staleBaseWarning}</p>
          )}
          <div>
            <strong>{copy.proposals.beforeText}</strong>
            <pre className="wiki-manager__pre"><MultilineUntrustedText text={selectedProposal.correction.before_text} /></pre>
          </div>
          <div>
            <strong>{copy.proposals.afterText}</strong>
            <pre className="wiki-manager__pre"><MultilineUntrustedText text={selectedProposal.correction.after_text} /></pre>
          </div>
        </>}
        {selectedProposal.lifecycle && (
          <div>
            <p>
              <strong>{copy.proposals.lifecycleImpact}</strong>:{" "}
              <UntrustedText plain text={selectedProposal.lifecycle.current_lifecycle} /> →{" "}
              <UntrustedText plain text={selectedProposal.lifecycle.operation} /> (
              <UntrustedText plain text={selectedProposal.lifecycle.reason_class} />)
            </p>
            {selectedProposal.lifecycle.replacing_document_id && (
              <p>
                <strong>{copy.proposals.replacingDocument}</strong>:{" "}
                <span className="wiki-manager__mono">{selectedProposal.lifecycle.replacing_document_id}</span>
              </p>
            )}
            <p className="tabular-nums">
              {copy.proposals.expectedRevision}: {String(selectedProposal.lifecycle.expected_revision)} ·{" "}
              {copy.proposals.affectedReferences}: {String(selectedProposal.lifecycle.affected_references)}
            </p>
            {Object.keys(selectedProposal.lifecycle.impact).length > 0 && (
              <p className="wiki-manager__mono">
                <strong>{copy.proposals.impactBreakdown}</strong>:{" "}
                {Object.entries(selectedProposal.lifecycle.impact).map(([k, v]) => `${k}=${String(v)}`).join(", ")}
              </p>
            )}
          </div>
        )}

        {proposalBlockedOverride && (
          <p role="alert" data-wiki-blocked-override="true">{copy.proposals.blockedNoOutputWarning}</p>
        )}

        {proposalCanApprove && !approveConfirmOpen && !approvePendingOpId && (
          <div className="wiki-manager__actions">
            <button
              type="button"
              disabled={busy || proposalStaleBase}
              onClick={() => { setApproveConfirmOpen(true); setApproveStepUpNeeded(false); }}
            >
              {copy.proposals.prepareApprove}
            </button>
          </div>
        )}

        {approveConfirmOpen && !approveStepUpNeeded && (
          <div className="wiki-manager__confirm" role="region" aria-label={copy.proposals.confirmApprove}>
            <p>{copy.proposals.approveWarning}</p>
            <p className="wiki-manager__mono">
              {copy.proposals.targetProject}: {selectedProposal.project_id}
              {selectedProposal.document_id && <> · {copy.proposals.targetDocument}: {selectedProposal.document_id}</>}
              {selectedProposal.lifecycle?.replacing_document_id && <> · {copy.proposals.replacingDocument}: {selectedProposal.lifecycle.replacing_document_id}</>}
            </p>
            {selectedProposal.lifecycle && Object.keys(selectedProposal.lifecycle.impact).length > 0 && (
              <p className="wiki-manager__mono">
                {copy.proposals.impactBreakdown}: {Object.entries(selectedProposal.lifecycle.impact).map(([k, v]) => `${k}=${String(v)}`).join(", ")}
              </p>
            )}
            <div className="wiki-manager__actions">
              <button type="button" disabled={busy || proposalStaleBase} onClick={() => void executeApproveProposal()}>
                {copy.proposals.confirmApprove}
              </button>
              <button type="button" disabled={busy} onClick={() => { setApproveConfirmOpen(false); setApprovePendingOpId(""); }}>
                {copy.cancel}
              </button>
            </div>
          </div>
        )}

        {approveStepUpNeeded && (() => {
          const expectedGen = approveStepUpGenRef.current;
          return <StepUpForm
            stepUp={stepUp}
            busy={busy}
            onVerified={() => {
              if (approveStepUpGenRef.current !== expectedGen) return;
              setApproveStepUpNeeded(false);
              setStatusMessage(copy.stepUpVerified);
              void executeApproveProposal();
            }}
            onCancel={() => {
              approveStepUpGenRef.current++;
              setApproveStepUpNeeded(false);
              setApproveConfirmOpen(false);
            }}
          />;
        })()}

        {approvePendingOpId && (
          <button type="button" disabled={busy} onClick={() => void checkOperationOutcome(approvePendingOpId, "proposal")}>
            {copy.checkOutcome}
          </button>
        )}

        {approveResult?.draft_id && (
          <button type="button" onClick={() => onOpenPath(`/drafts/${approveResult.draft_id}`)}>
            {copy.proposals.openDraft}
          </button>
        )}
      </section>}
    </section>}

    {activeTab === "personas" && <section aria-label={copy.personas.title} className="wiki-manager">
      <h3>{copy.personas.title}</h3>
      {!personas ? <p role="status">{copy.loading}</p> : <>
        <p>
          <strong>{copy.personas.defaultPersona}</strong>:{" "}
          {personas.default_persona_id ? <UntrustedText plain text={personas.default_persona_id} /> : copy.personas.none}
          {" · "}rev {String(personas.config_revision)}
        </p>

        {personaEntries.length === 0 ? <EmptyCard message={copy.personas.empty} /> : (
          <div className="wiki-manager__grid">
            {personaEntries.map(([id, p]) => (
              <article key={id} className="wiki-manager__card">
                <div className="wiki-manager__header">
                  <strong><UntrustedText plain text={p.name} /></strong>
                  <span className="wiki-manager__mono">{id}</span>
                </div>
                <pre className="wiki-manager__pre"><MultilineUntrustedText text={p.instructions} /></pre>
                <div className="wiki-manager__summary">
                  {p.driver && <span className="library-badge"><UntrustedText plain text={p.driver} /></span>}
                  {p.model && <span className="library-badge"><UntrustedText plain text={p.model} /></span>}
                  {p.effort && <span className="library-badge"><UntrustedText plain text={p.effort} /></span>}
                  {p.web_search !== undefined && (
                    <span className="library-badge">web_search: {String(p.web_search)}</span>
                  )}
                </div>
              </article>
            ))}
          </div>
        )}

        <div>
          <h4>{copy.personas.projectsTitle}</h4>
          {projectBindings.length === 0 ? <p>{copy.personas.projectsEmpty}</p> : (
            <ul className="gul-list-stack">
              {projectBindings.map(([projId, binding]) => (
                <li key={projId}>
                  <strong><UntrustedText plain text={projectNameMap.get(projId) ?? projId} /></strong>:{" "}
                  {binding.persona_ids.join(", ") || copy.personas.none}
                  {binding.default_persona_id && <> (기본: <UntrustedText plain text={binding.default_persona_id} />)</>}
                </li>
              ))}
            </ul>
          )}
        </div>

        <div>
          <h4>{copy.personas.contractsTitle}</h4>
          <ul className="gul-list-stack">
            {personas.role_contracts.map(rc => (
              <li key={rc.session_kind} className="wiki-manager__mono">
                {rc.session_kind} · sha256:{rc.sha256.slice(0, 12)}… · {String(rc.byte_size)} B
              </li>
            ))}
          </ul>
        </div>

        <p className="library-console-scope">{copy.personas.editGuidance}</p>
      </>}
    </section>}

    {activeTab === "notes" && <section aria-label={copy.notes.title} className="wiki-manager">
      <h3>{copy.notes.title}</h3>
      <div className="library-toolbar">
        <label>
          {copy.notes.scopeFilter}
          <select value={noteScopeFilter} onChange={e => setNoteScopeFilter(e.target.value)}>
            <option value="">{copy.proposals.all}</option>
            {Object.entries(copy.notes.scopeLabels).map(([val, label]) => (
              <option key={val} value={val}>{label}</option>
            ))}
          </select>
        </label>
        <label className="read-checkbox">
          <input
            type="checkbox"
            checked={noteIncludeExpired}
            onChange={e => setNoteIncludeExpired(e.target.checked)}
          />
          {copy.notes.includeExpired}
        </label>
      </div>

      {!notesPage ? <p role="status">{copy.loading}</p> :
        notesPage.items.length === 0 ? <EmptyCard message={copy.notes.empty} /> : <>
          <div className="wiki-manager__grid">
            {notesPage.items.map(note => (
              <article key={note.note_id} className="wiki-manager__card">
                <div className="wiki-manager__header">
                  <strong>{copy.notes.scopeLabels[note.scope_kind] ?? note.scope_kind} · <UntrustedText plain text={note.kind} /></strong>
                  <span className="library-badge">{note.expired ? copy.notes.expired : copy.notes.active}</span>
                </div>
                <p className="wiki-manager__mono">{note.note_id}</p>
                <p className="tabular-nums">{String(note.body_bytes)} B · <Timestamp value={note.created_at} /></p>
                <button type="button" disabled={busy} onClick={() => void openNote(note.note_id)}>
                  {copy.notes.openDetail}
                </button>
              </article>
            ))}
          </div>
          {notesPage.next_cursor && (
            <button type="button" disabled={busy} onClick={() => void loadMore("notes", notesPage.next_cursor ?? "")}>
              {copy.more}
            </button>
          )}
        </>}

      {selectedNote && <section aria-label={copy.notes.detailTitle} className="wiki-manager__card">
        <div className="wiki-manager__header">
          <h4>{copy.notes.detailTitle}</h4>
          <button type="button" onClick={() => {
            deleteStepUpGenRef.current++;
            setSelectedNote(undefined);
            setDeleteConfirmOpen(false);
            setDeleteStepUpNeeded(false);
          }}>
            {copy.close}
          </button>
        </div>
        <p className="wiki-manager__mono">
          {selectedNote.note_id} · {copy.notes.scopeLabels[selectedNote.scope_kind] ?? selectedNote.scope_kind} · <UntrustedText plain text={selectedNote.kind} />
        </p>
        <pre className="wiki-manager__pre"><MultilineUntrustedText text={selectedNote.body} /></pre>
        <p>
          attempt: <span className="wiki-manager__mono">{selectedNote.origin_attempt_id}</span> · <Timestamp value={selectedNote.created_at} />
        </p>

        {!deleteConfirmOpen && (
          <div className="wiki-manager__actions">
            <button type="button" disabled={busy} onClick={() => { setDeleteConfirmOpen(true); setDeleteStepUpNeeded(false); }}>
              {copy.notes.deletePrepare}
            </button>
          </div>
        )}

        {deleteConfirmOpen && !deleteStepUpNeeded && (
          <div className="wiki-manager__confirm" role="region" aria-label={copy.notes.deleteConfirm}>
            <p>{copy.notes.deleteWarning}</p>
            <div className="wiki-manager__actions">
              <button type="button" disabled={busy} onClick={() => void executeDeleteNote()}>
                {copy.notes.deleteConfirm}
              </button>
              <button type="button" disabled={busy} onClick={() => setDeleteConfirmOpen(false)}>
                {copy.cancel}
              </button>
            </div>
          </div>
        )}

        {deleteStepUpNeeded && (() => {
          const expectedGen = deleteStepUpGenRef.current;
          return <StepUpForm
            stepUp={stepUp}
            busy={busy}
            onVerified={() => {
              if (deleteStepUpGenRef.current !== expectedGen) return;
              setDeleteStepUpNeeded(false);
              setStatusMessage(copy.stepUpVerified);
              void executeDeleteNote();
            }}
            onCancel={() => {
              deleteStepUpGenRef.current++;
              setDeleteStepUpNeeded(false);
              setDeleteConfirmOpen(false);
            }}
          />;
        })()}
      </section>}
    </section>}
  </section>;
}
