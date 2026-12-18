import {type ObservedErrorMetadata} from "./components/error-card";
import {
  isDefinitiveFirstExecuteRefusal,
  newMemoIdempotencyKey,
  type MemoFailureKind,
  type MemoOutcome,
  type MemosClient,
} from "./memos-client";
import {
  validateMemoPayload,
  verifyMemoReceipt,
  type MemoDetail,
  type MemoMutationPayload,
  type MemoOperation,
  type MemoReceipt,
} from "./memos-model";
import {
  clearDraftRecord,
  createAbandonedNotice,
  defaultSessionStorage,
  emptyRecoveryRecord,
  loadDraftRecord,
  loadRecoveryRecord,
  MAX_ABANDONED_NOTICES,
  sanitizeTitlePreview,
  saveDraftRecord,
  saveRecoveryRecord,
  type AbandonedMemoNotice,
  type MemoDraftRecord,
  type MemoRecoveryRecord,
  type PendingMemoAttempt,
  type PendingMemoStatus,
  type StorageLike,
} from "./memos-storage";

export type MemoRecoveryFeedback =
  | {kind: "idle"}
  | {kind: "committed"; operation: MemoOperation; replayed: boolean; memoId: string}
  | {kind: "refused"; failure: MemoFailureKind; code: string; conflict: boolean; fromRetry?: boolean; errorMeta?: ObservedErrorMetadata | undefined}
  | {kind: "uncertain"; code: string; reason: "network" | "replay_unavailable" | "idempotency_conflict" | "unrecognized"; errorMeta?: ObservedErrorMetadata | undefined}
  | {kind: "not_executed"}
  | {kind: "installation_mismatch"; expected: string; actual: string}
  | {kind: "storage_persist_failed"; unsent: boolean}
  | {kind: "notice_cap_reached"}
  | {kind: "abandoned"}
  | {kind: "identity_unavailable"; failure: MemoFailureKind; code: string; errorMeta?: ObservedErrorMetadata | undefined}
  | {kind: "invalid_payload"}
  | {kind: "blocked"};

export type MemoRecoverySnapshot = {
  record: MemoRecoveryRecord;
  draft: MemoDraftRecord | null;
  storageError: "unavailable" | "corrupt" | "persist_failed" | null;
  unsentMaterial: PendingMemoAttempt | null;
  inFlight: boolean;
  writeBlocked: boolean;
  installationId: string | null;
  installationMismatch: {expected: string; actual: string} | null;
  feedback: MemoRecoveryFeedback;
  lastSettledMemo: MemoDetail | null;
  lastSettledWasRecovery: boolean;
  lastSettledReplayed: boolean;
  lastSettledOperation: MemoOperation | null;
  settlementSeq: number;
  consumedSettlementSeq: number;
};

type FlightFence = {
  seq: number;
  installationId: string;
  key: string;
  disposed: boolean;
};

export type StartMemoMutationInput = {
  operation: MemoOperation;
  projectId: string;
  memoId: string | null;
  titlePreview: string;
  payload: MemoMutationPayload;
};

export type MemoRecoveryControllerOptions = {
  storage?: StorageLike | null;
  now?: () => string;
  newKey?: () => string;
};

export class MemoRecoveryController {
  private readonly storage: StorageLike | null;
  private readonly now: () => string;
  private readonly newKey: () => string;
  private readonly listeners = new Set<() => void>();

  private record: MemoRecoveryRecord = emptyRecoveryRecord();
  private raw: string | null = null;
  private draft: MemoDraftRecord | null = null;
  private storageError: "unavailable" | "corrupt" | "persist_failed" | null = null;
  private unsentMaterial: PendingMemoAttempt | null = null;
  private flight: FlightFence | null = null;
  private flightSeq = 0;
  private preparing = false;
  private installationId: string | null = null;
  private installationMismatch: {expected: string; actual: string} | null = null;
  private feedback: MemoRecoveryFeedback = {kind: "idle"};
  private lastSettledMemo: MemoDetail | null = null;
  private lastSettledWasRecovery = false;
  private lastSettledReplayed = false;
  private lastSettledOperation: MemoOperation | null = null;
  private settlementSeq = 0;
  private consumedSettlementSeq = 0;
  private previousStatusBeforeAbandon: Exclude<PendingMemoStatus, "abandoned_confirm"> = "uncertain";
  private cachedSnapshot: MemoRecoverySnapshot | null = null;

  constructor(options: MemoRecoveryControllerOptions = {}) {
    const explicitStorage = options.storage !== undefined;
    this.storage = explicitStorage ? (options.storage ?? null) : defaultSessionStorage();
    this.now = options.now ?? (() => new Date().toISOString());
    this.newKey = options.newKey ?? newMemoIdempotencyKey;
    const isBrowserOrExplicit = explicitStorage || typeof window !== "undefined";
    if (isBrowserOrExplicit) {
      this.reloadFromStorage();
    }
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  getSnapshot = (): MemoRecoverySnapshot => {
    if (!this.cachedSnapshot) {
      this.cachedSnapshot = {
        record: this.record,
        draft: this.draft,
        storageError: this.storageError,
        unsentMaterial: this.unsentMaterial,
        inFlight: Boolean(this.flight || this.preparing),
        writeBlocked: this.isWriteBlocked(),
        installationId: this.installationId,
        installationMismatch: this.installationMismatch,
        feedback: this.feedback,
        lastSettledMemo: this.lastSettledMemo,
        lastSettledWasRecovery: this.lastSettledWasRecovery,
        lastSettledReplayed: this.lastSettledReplayed,
        lastSettledOperation: this.lastSettledOperation,
        settlementSeq: this.settlementSeq,
        consumedSettlementSeq: this.consumedSettlementSeq,
      };
    }
    return this.cachedSnapshot;
  };

  isWriteBlocked(): boolean {
    return Boolean(this.storageError || this.record.active || this.flight || this.preparing);
  }

  private emit() {
    this.cachedSnapshot = null;
    for (const listener of this.listeners) listener();
  }

  reloadFromStorage() {
    const loaded = loadRecoveryRecord(this.storage);
    if (!loaded.ok) {
      this.storageError = loaded.error;
      this.record = emptyRecoveryRecord();
      this.raw = null;
    } else {
      this.storageError = null;
      this.record = loaded.record;
      this.raw = loaded.raw;
      // On fresh tab reload, any persisted "pending" or "abandoned_confirm" attempt
      // has an unknown server outcome until inspected with replay-only.
      if (this.record.active && (this.record.active.status === "pending" || this.record.active.status === "abandoned_confirm")) {
        const normalized: MemoRecoveryRecord = {
          version: 1,
          active: {...this.record.active, status: "uncertain"},
          notices: this.record.notices,
        };
        const saved = saveRecoveryRecord(this.storage, normalized, this.raw);
        if (saved.ok) {
          this.record = normalized;
          this.raw = saved.raw;
        }
      }
    }
    this.draft = loadDraftRecord(this.storage);
    this.emit();
  }

  setInstallationId(installationId: string) {
    this.installationId = installationId;
    if (this.record.active && this.record.active.installationId !== installationId) {
      this.installationMismatch = {expected: this.record.active.installationId, actual: installationId};
    } else {
      this.installationMismatch = null;
    }
    this.emit();
  }

  saveDraft(
    input:
      | Omit<Extract<MemoDraftRecord, {mode: "create"}>, "version" | "updatedAt">
      | Omit<Extract<MemoDraftRecord, {mode: "edit"}>, "version" | "updatedAt">,
  ): boolean {
    if (input.mode === "edit" && input.title === undefined && input.body === undefined) {
      this.clearDraft();
      return true;
    }
    const draft: MemoDraftRecord = input.mode === "create"
      ? {
        version: 1,
        mode: "create",
        projectId: input.projectId,
        memoId: null,
        baseRowVersion: null,
        title: input.title,
        body: input.body,
        updatedAt: this.now(),
      }
      : {
        version: 1,
        mode: "edit",
        projectId: input.projectId,
        memoId: input.memoId,
        baseRowVersion: input.baseRowVersion,
        ...(input.title !== undefined ? {title: input.title} : {}),
        ...(input.body !== undefined ? {body: input.body} : {}),
        updatedAt: this.now(),
      };
    this.draft = draft;
    const saved = saveDraftRecord(this.storage, draft);
    this.emit();
    return saved;
  }

  clearDraft() {
    this.draft = null;
    clearDraftRecord(this.storage);
    this.emit();
  }

  clearFeedback() {
    if (this.feedback.kind === "idle") return;
    this.feedback = {kind: "idle"};
    this.emit();
  }

  markSettlementConsumed(seq: number) {
    const next = Math.min(seq, this.settlementSeq);
    if (next <= this.consumedSettlementSeq) return;
    this.consumedSettlementSeq = next;
    this.emit();
  }

  private matchesActive(pending: Pick<PendingMemoAttempt, "installationId" | "key">): boolean {
    const active = this.record.active;
    return Boolean(active && active.installationId === pending.installationId && active.key === pending.key);
  }

  private isFenceCurrent(fence: FlightFence): boolean {
    return !fence.disposed && this.flight === fence && this.matchesActive(fence);
  }

  private persist(next: MemoRecoveryRecord, unsentCandidate: PendingMemoAttempt | null): boolean {
    if (this.storageError) return false;
    const saved = saveRecoveryRecord(this.storage, next, this.raw);
    if (!saved.ok) {
      this.storageError = "persist_failed";
      this.unsentMaterial = unsentCandidate ?? this.record.active;
      this.feedback = {kind: "storage_persist_failed", unsent: unsentCandidate !== null};
      this.emit();
      return false;
    }
    this.record = next;
    this.raw = saved.raw;
    return true;
  }

  private clearDraftIfSettled(pending: PendingMemoAttempt, settled: MemoDetail) {
    if (!this.draft) return;
    if (pending.operation === "add" && this.draft.mode === "create" && this.draft.projectId === pending.projectId) {
      const addTitle = "title" in pending.payload && typeof pending.payload.title === "string" ? pending.payload.title.trim() : "";
      const addBody = "body" in pending.payload && typeof pending.payload.body === "string" ? pending.payload.body : "";
      if (this.draft.title.trim() === addTitle && this.draft.body === addBody) {
        this.draft = null;
        clearDraftRecord(this.storage);
      }
      return;
    }
    if (pending.operation === "update" && this.draft.mode === "edit") {
      const expectedRowVersion = "expectedRowVersion" in pending.payload ? pending.payload.expectedRowVersion : undefined;
      if (this.draft.memoId !== pending.memoId || this.draft.memoId !== settled.id || this.draft.baseRowVersion !== expectedRowVersion) {
        return;
      }
      const payloadTitle = "title" in pending.payload && typeof pending.payload.title === "string" ? pending.payload.title.trim() : undefined;
      const payloadBody = "body" in pending.payload && typeof pending.payload.body === "string" ? pending.payload.body : undefined;
      const remainingTitle = this.draft.title !== undefined && payloadTitle !== undefined && this.draft.title.trim() === payloadTitle
        ? undefined
        : this.draft.title;
      const remainingBody = this.draft.body !== undefined && payloadBody !== undefined && this.draft.body === payloadBody
        ? undefined
        : this.draft.body;
      if (remainingTitle === undefined && remainingBody === undefined) {
        this.draft = null;
        clearDraftRecord(this.storage);
        return;
      }
      if (remainingTitle !== this.draft.title || remainingBody !== this.draft.body) {
        const pruned: MemoDraftRecord = {
          version: 1,
          mode: "edit",
          projectId: this.draft.projectId,
          memoId: this.draft.memoId,
          baseRowVersion: this.draft.baseRowVersion,
          ...(remainingTitle !== undefined ? {title: remainingTitle} : {}),
          ...(remainingBody !== undefined ? {body: remainingBody} : {}),
          updatedAt: this.now(),
        };
        this.draft = pruned;
        saveDraftRecord(this.storage, pruned);
      }
    }
  }

  /**
   * Starts a brand-new Memo mutation (`execute` mode, `recover: undefined`).
   * Strictly fail-closed: fetches runtime.identity and persists the pending-attempt
   * record to per-tab storage BEFORE dispatching any network mutation!
   */
  async startMutation(
    client: MemosClient,
    input: StartMemoMutationInput,
    signal: AbortSignal,
  ): Promise<MemoRecoveryFeedback> {
    if (this.isWriteBlocked()) {
      this.feedback = {kind: "blocked"};
      this.emit();
      return this.feedback;
    }
    if (!validateMemoPayload(input.operation, input.payload, input.projectId, input.memoId)) {
      this.feedback = {kind: "invalid_payload"};
      this.emit();
      return this.feedback;
    }

    this.preparing = true;
    this.feedback = {kind: "idle"};
    this.emit();

    let installationId: string;
    try {
      const idOutcome = await client.getIdentity(signal);
      if (signal.aborted) {
        this.preparing = false;
        this.emit();
        return {kind: "idle"};
      }
      if (!idOutcome.ok) {
        this.preparing = false;
        this.feedback = {kind: "identity_unavailable", failure: idOutcome.failure, code: idOutcome.code, errorMeta: idOutcome.errorMeta};
        this.emit();
        return this.feedback;
      }
      installationId = idOutcome.value.installationId;
      this.installationId = installationId;
    } catch {
      this.preparing = false;
      this.emit();
      return {kind: "idle"};
    }

    // Re-check write gate after async identity call before persisting.
    if (this.storageError || this.record.active || this.flight) {
      this.preparing = false;
      this.feedback = {kind: "blocked"};
      this.emit();
      return this.feedback;
    }

    const pending: PendingMemoAttempt = {
      installationId,
      key: this.newKey(),
      operation: input.operation,
      projectId: input.projectId,
      memoId: input.memoId,
      titlePreview: sanitizeTitlePreview(input.titlePreview),
      payload: input.payload,
      createdAt: this.now(),
      dispatched: false,
      attemptCount: 0,
      status: "pending",
    };

    // FAIL-CLOSED BEFORE FIRST DISPATCH:
    // Persist pending record to per-tab storage BEFORE sending any mutation request.
    if (!this.persist({version: 1, active: pending, notices: this.record.notices}, pending)) {
      this.preparing = false;
      this.emit();
      return this.feedback;
    }

    this.preparing = false;
    return this.dispatchAttempt(client, pending, false, signal);
  }

  /**
   * Strictly `replay-only` recovery (`recover: true`) for the active pending attempt.
   * Verifies runtime.identity first and refuses cross-installation replay.
   */
  async recoverPending(client: MemosClient, signal: AbortSignal): Promise<MemoRecoveryFeedback> {
    const active = this.record.active;
    if (!active || this.storageError || this.flight || this.preparing) {
      return this.feedback;
    }

    this.preparing = true;
    this.feedback = {kind: "idle"};
    this.emit();

    let currentInstallation: string;
    try {
      const idOutcome = await client.getIdentity(signal);
      if (signal.aborted) {
        this.preparing = false;
        this.emit();
        return {kind: "idle"};
      }
      if (!idOutcome.ok) {
        this.preparing = false;
        this.feedback = {kind: "identity_unavailable", failure: idOutcome.failure, code: idOutcome.code, errorMeta: idOutcome.errorMeta};
        this.emit();
        return this.feedback;
      }
      currentInstallation = idOutcome.value.installationId;
      this.installationId = currentInstallation;
    } catch {
      this.preparing = false;
      this.emit();
      return {kind: "idle"};
    }

    if (!this.matchesActive(active)) {
      this.preparing = false;
      this.emit();
      return this.feedback;
    }

    // Installation mismatch guard: NEVER replay against a different Sorage installation!
    if (currentInstallation !== active.installationId) {
      this.preparing = false;
      this.installationMismatch = {expected: active.installationId, actual: currentInstallation};
      this.feedback = {kind: "installation_mismatch", expected: active.installationId, actual: currentInstallation};
      this.emit();
      return this.feedback;
    }

    this.installationMismatch = null;
    this.preparing = false;
    return this.dispatchAttempt(client, active, true, signal);
  }

  /**
   * Conditional explicit user-triggered retry permitted ONLY if a producer explicitly
   * returns a confirmed-miss response (`IDEMPOTENCY_NOT_FOUND` -> status === "not_executed").
   * Note: pinned `sorage v0.1.6` returns `409 MEMO_REPLAY_UNAVAILABLE` (unknown outcome) for
   * missing/expired replay keys, so this branch is a conditional forward-compat guard only
   * and is never auto-invoked. Verifies `installationId` BEFORE replacing the stored record.
   */
  async retryAfterConfirmedNonExecution(client: MemosClient, signal: AbortSignal): Promise<MemoRecoveryFeedback> {
    const active = this.record.active;
    if (!active || active.status !== "not_executed" || this.storageError || this.flight || this.preparing) {
      return this.feedback;
    }
    if (!validateMemoPayload(active.operation, active.payload, active.projectId, active.memoId)) {
      this.feedback = {kind: "invalid_payload"};
      this.emit();
      return this.feedback;
    }

    this.preparing = true;
    this.feedback = {kind: "idle"};
    this.emit();

    let currentInstallation: string;
    try {
      const idOutcome = await client.getIdentity(signal);
      if (signal.aborted) {
        this.preparing = false;
        this.emit();
        return {kind: "idle"};
      }
      if (!idOutcome.ok) {
        this.preparing = false;
        this.feedback = {kind: "identity_unavailable", failure: idOutcome.failure, code: idOutcome.code, errorMeta: idOutcome.errorMeta};
        this.emit();
        return this.feedback;
      }
      currentInstallation = idOutcome.value.installationId;
      this.installationId = currentInstallation;
    } catch {
      this.preparing = false;
      this.emit();
      return {kind: "idle"};
    }

    if (!this.matchesActive(active) || this.record.active?.status !== "not_executed") {
      this.preparing = false;
      this.emit();
      return this.feedback;
    }

    // Preserve the stored pending record untouched if installation changed!
    if (currentInstallation !== active.installationId) {
      this.preparing = false;
      this.installationMismatch = {expected: active.installationId, actual: currentInstallation};
      this.feedback = {kind: "installation_mismatch", expected: active.installationId, actual: currentInstallation};
      this.emit();
      return this.feedback;
    }

    const replacement: PendingMemoAttempt = {
      installationId: active.installationId,
      key: this.newKey(),
      operation: active.operation,
      projectId: active.projectId,
      memoId: active.memoId,
      titlePreview: sanitizeTitlePreview(active.titlePreview),
      payload: active.payload,
      createdAt: this.now(),
      dispatched: false,
      attemptCount: 0,
      status: "pending",
    };

    if (!this.persist({version: 1, active: replacement, notices: this.record.notices}, replacement)) {
      this.preparing = false;
      this.emit();
      return this.feedback;
    }

    this.installationMismatch = null;
    this.preparing = false;
    return this.dispatchAttempt(client, replacement, false, signal, true);
  }

  /**
   * Clears a confirmed-not-executed pending attempt and restores its edited fields
   * into the sparse editor draft (when applicable) so the user can edit or discard.
   */
  dismissNotExecutedToDraft(): boolean {
    const active = this.record.active;
    if (!active || active.status !== "not_executed" || this.storageError || this.flight) return false;
    if (active.operation === "add" && "title" in active.payload && "body" in active.payload) {
      this.saveDraft({
        mode: "create",
        projectId: active.projectId,
        memoId: null,
        baseRowVersion: null,
        title: active.payload.title,
        body: active.payload.body,
      });
    } else if (active.operation === "update" && active.memoId) {
      const upd = active.payload as {expectedRowVersion: number; title?: string; body?: string};
      const existingEdit = this.draft?.mode === "edit" && this.draft.memoId === active.memoId ? this.draft : null;
      const nextTitle = upd.title ?? existingEdit?.title;
      const nextBody = upd.body ?? existingEdit?.body;
      if (nextTitle !== undefined || nextBody !== undefined) {
        this.saveDraft({
          mode: "edit",
          projectId: active.projectId,
          memoId: active.memoId,
          baseRowVersion: upd.expectedRowVersion,
          ...(nextTitle !== undefined ? {title: nextTitle} : {}),
          ...(nextBody !== undefined ? {body: nextBody} : {}),
        });
      }
    }
    if (!this.persist({version: 1, active: null, notices: this.record.notices}, null)) {
      return false;
    }
    this.installationMismatch = null;
    this.feedback = {kind: "idle"};
    this.emit();
    return true;
  }

  private async dispatchAttempt(
    client: MemosClient,
    pending: PendingMemoAttempt,
    recover: boolean,
    signal: AbortSignal,
    fromRetry = false,
  ): Promise<MemoRecoveryFeedback> {
    if (!this.matchesActive(pending) || this.storageError || this.flight) {
      return this.feedback;
    }

    const updatedPending: PendingMemoAttempt = {
      ...pending,
      dispatched: true,
      attemptCount: pending.attemptCount + 1,
      status: recover ? pending.status : "pending",
    };
    if (!this.persist({version: 1, active: updatedPending, notices: this.record.notices}, null)) {
      return this.feedback;
    }

    const fence: FlightFence = {
      seq: ++this.flightSeq,
      installationId: pending.installationId,
      key: pending.key,
      disposed: false,
    };
    this.flight = fence;
    this.emit();

    let outcome: MemoOutcome<MemoReceipt>;
    try {
      outcome = await client.mutate(
        pending.operation,
        {
          key: pending.key,
          ...(recover ? {recover: true as const} : {}),
          memoId: pending.memoId,
          payload: pending.payload,
        },
        signal,
      );
    } catch {
      // Aborted or thrown: if still fenced, mark uncertain (never clear!).
      if (this.isFenceCurrent(fence)) {
        this.flight = null;
        this.markUncertain(updatedPending, "", "network");
      }
      return this.feedback;
    }

    // Late-callback fencing: ignore if abandoned, replaced, or settled while in flight!
    if (!this.isFenceCurrent(fence)) {
      return this.feedback;
    }
    this.flight = null;

    if (outcome.ok) {
      if (verifyMemoReceipt(outcome.value, pending.operation, pending.projectId, pending.memoId, pending.payload, recover)) {
        if (!this.persist({version: 1, active: null, notices: this.record.notices}, null)) {
          return this.feedback;
        }
        this.installationMismatch = null;
        this.clearDraftIfSettled(pending, outcome.value.memo);
        this.lastSettledMemo = outcome.value.memo;
        this.lastSettledWasRecovery = recover;
        this.lastSettledReplayed = outcome.value.replayed;
        this.lastSettledOperation = pending.operation;
        this.settlementSeq++;
        this.feedback = {
          kind: "committed",
          operation: pending.operation,
          replayed: outcome.value.replayed,
          memoId: outcome.value.memo.id,
        };
        this.emit();
        return this.feedback;
      }
      // Malformed or mismatched receipt: outcome remains unknown!
      this.markUncertain(updatedPending, "invalid_receipt", "unrecognized");
      return this.feedback;
    }

    // First execute (`recover === false`) definitive non-executed refusal clears pending record.
    if (!recover && isDefinitiveFirstExecuteRefusal(outcome)) {
      if (!this.persist({version: 1, active: null, notices: this.record.notices}, null)) {
        return this.feedback;
      }
      this.installationMismatch = null;
      this.feedback = {
        kind: "refused",
        failure: outcome.failure,
        code: outcome.code,
        conflict: outcome.failure === "conflict" || outcome.failure === "memoNotOpen",
        ...(fromRetry ? {fromRetry: true} : {}),
        errorMeta: outcome.errorMeta,
      };
      this.emit();
      return this.feedback;
    }

    // Conditional forward-compat branch: if a future producer explicitly declares confirmed
    // non-execution (`IDEMPOTENCY_NOT_FOUND`), mark `not_executed` without auto-executing.
    // Pinned `sorage v0.1.6` returns `409 MEMO_REPLAY_UNAVAILABLE` (handled below as uncertain).
    if (recover && outcome.failure === "idempotencyNotFound") {
      const notExecuted: PendingMemoAttempt = {...updatedPending, status: "not_executed"};
      if (!this.persist({version: 1, active: notExecuted, notices: this.record.notices}, null)) {
        return this.feedback;
      }
      this.feedback = {kind: "not_executed"};
      this.emit();
      return this.feedback;
    }

    // All other failures (including MEMO_REPLAY_UNAVAILABLE, IDEMPOTENCY_CONFLICT, 5xx, network):
    // outcome remains UNKNOWN, pending record stays persisted and write gate stays locked!
    const reason = outcome.failure === "replayUnavailable"
      ? "replay_unavailable"
      : outcome.failure === "idempotencyConflict"
        ? "idempotency_conflict"
        : outcome.status === 0
          ? "network"
          : "unrecognized";
    this.markUncertain(updatedPending, outcome.code, reason, outcome.errorMeta);
    return this.feedback;
  }

  private markUncertain(
    pending: PendingMemoAttempt,
    code: string,
    reason: "network" | "replay_unavailable" | "idempotency_conflict" | "unrecognized",
    errorMeta?: ObservedErrorMetadata,
  ) {
    const uncertain: PendingMemoAttempt = {...pending, status: "uncertain"};
    this.persist({version: 1, active: uncertain, notices: this.record.notices}, null);
    if (!this.storageError) {
      this.feedback = {kind: "uncertain", code, reason, ...(errorMeta ? {errorMeta} : {})};
      this.emit();
    }
  }

  /**
   * Step 1 of explicit Abandon flow. Refuses cleanly when 32 notices already exist
   * (NO silent eviction!).
   */
  requestAbandonConfirm(): boolean {
    const active = this.record.active;
    if (!active || this.storageError) return false;
    if (this.record.notices.length >= MAX_ABANDONED_NOTICES) {
      this.feedback = {kind: "notice_cap_reached"};
      this.emit();
      return false;
    }
    if (active.status !== "abandoned_confirm") {
      this.previousStatusBeforeAbandon = active.status;
    }
    const confirming: PendingMemoAttempt = {...active, status: "abandoned_confirm"};
    if (!this.persist({version: 1, active: confirming, notices: this.record.notices}, null)) {
      return false;
    }
    this.emit();
    return true;
  }

  cancelAbandonConfirm() {
    const active = this.record.active;
    if (!active || active.status !== "abandoned_confirm" || this.storageError) return;
    const restored: PendingMemoAttempt = {...active, status: this.previousStatusBeforeAbandon};
    this.persist({version: 1, active: restored, notices: this.record.notices}, null);
    this.emit();
  }

  /**
   * Step 2 of explicit Abandon flow: fences any in-flight request, records a bounded
   * metadata-only abandoned notice (strictly omitting body/payload), enforces the 32-notice
   * cap with NO silent eviction, and releases the active write gate.
   */
  confirmAbandon(): {ok: true; notice: AbandonedMemoNotice} | {ok: false; reason: "none" | "storage_error" | "notice_cap_reached"} {
    const active = this.record.active;
    if (!active) return {ok: false, reason: "none"};
    if (this.storageError) return {ok: false, reason: "storage_error"};
    if (this.record.notices.length >= MAX_ABANDONED_NOTICES) {
      this.feedback = {kind: "notice_cap_reached"};
      this.emit();
      return {ok: false, reason: "notice_cap_reached"};
    }

    // Fence any currently in-flight callback so its late arrival cannot touch state.
    if (this.flight) {
      this.flight.disposed = true;
      this.flight = null;
    }

    const notice = createAbandonedNotice(active, this.now());
    const next: MemoRecoveryRecord = {
      version: 1,
      active: null,
      notices: [...this.record.notices, notice],
    };
    if (!this.persist(next, null)) {
      return {ok: false, reason: "storage_error"};
    }
    this.installationMismatch = null;
    this.feedback = {kind: "abandoned"};
    this.emit();
    return {ok: true, notice};
  }

  removeNotice(installationId: string, key: string): boolean {
    if (this.storageError) return false;
    const filtered = this.record.notices.filter(
      item => !(item.installationId === installationId && item.key === key),
    );
    if (filtered.length === this.record.notices.length) return false;
    if (!this.persist({version: 1, active: this.record.active, notices: filtered}, null)) {
      return false;
    }
    if (this.feedback.kind === "notice_cap_reached") {
      this.feedback = {kind: "idle"};
    }
    this.emit();
    return true;
  }
}
