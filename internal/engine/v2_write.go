package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
)

type WorkspaceRevalidator interface {
	Revalidate(ctx context.Context, subjectID, workspaceID string) (workspace.Attachment, error)
}

type AllocatedCredential struct {
	BindingID    string
	ControllerID string
	Generation   uint64
	InstanceID   string
	Carrier      session.Carrier
}

type V2ControllerStore interface {
	Allocate(ctx context.Context, subject string) (AllocatedCredential, error)
	Resolve(ctx context.Context, subject, bindingID string) (session.Carrier, string, error)
}

type v2Repository interface {
	SaveDraftWithAttachments(ctx context.Context, subject, id string, expected uint64, content string, attachmentIDs []string, replaceAttachments bool) (Draft, []string, error)
	StageAttachment(ctx context.Context, subject, sessionID string, a Attachment) error
	ListTombstonedAttachments(ctx context.Context) ([]string, error)
	GetCreationAttempt(ctx context.Context, subject, clientAttemptID string) (CreationAttempt, error)
	ListOpenCreations(ctx context.Context, subject string) ([]CreationAttempt, error)
	BeginCreationAttempt(ctx context.Context, c CreationAttempt) (CreationAttempt, bool, error)
	UpdateCreationAttemptOutcome(ctx context.Context, subject, clientAttemptID, state, substate string, hadUnknown, retryUsed bool, lookupProof, retainedFence, refusalCode, refusalAction string) (CreationAttempt, error)
	ClaimCreationRetry(ctx context.Context, subject, clientAttemptID string) (CreationAttempt, error)
	AcceptCreationAttempt(ctx context.Context, subject, clientAttemptID, runID, providerSessionID, configJSON, receiptID, acceptedDigest string, snap provider.Snapshot, initialDraftText string, initialInputUnavailable bool) (CreationAttempt, Draft, error)
	DiscardRefusedCreation(ctx context.Context, subject, clientAttemptID string) (CreationAttempt, error)
	GetSubmitAttempt(ctx context.Context, subject, sessionID, attemptID string) (SubmitAttempt, error)
	GetSubmitAttemptByClientID(ctx context.Context, subject, sessionID, clientAttemptID string) (SubmitAttempt, error)
	ListSessionSubmitAttempts(ctx context.Context, subject, sessionID string) ([]SubmitAttempt, error)
	BeginSubmitAttempt(ctx context.Context, s SubmitAttempt, expectedContent string, expectedAttachmentIDs []string) (SubmitAttempt, bool, error)
	UpdateSubmitAttemptOutcome(ctx context.Context, subject, sessionID, attemptID, state, substate string, hadUnknown, retryUsed bool, lookupProof, retainedFence, refusalCode, refusalAction string, releaseLock bool) (SubmitAttempt, []string, error)
	ClaimSubmitReplay(ctx context.Context, subject, sessionID, attemptID string, newExpectedRevision uint64, newHeadBefore string) (SubmitAttempt, error)
	AcceptSubmitAttempt(ctx context.Context, subject, sessionID, attemptID, turnID, receiptID, acceptedDigest string) (SubmitAttempt, Draft, []string, error)
	DismissSubmitAttempt(ctx context.Context, subject, sessionID, attemptID string) (SubmitAttempt, []string, error)
	SaveCreationHolder(ctx context.Context, subject, clientAttemptID, runID, profile string) error
	SaveSubmitHolder(ctx context.Context, subject, sessionID, attemptID, runID, profile string) error
	ListWorkspaces(ctx context.Context, subject string) ([]workspace.Attachment, error)
	LastUsedWorkspace(ctx context.Context, subject string) (string, error)
}

type CreateSessionInput struct {
	WorkspaceID     string
	Name            string
	Mode            string
	Model           string
	Effort          string
	ExpectedProfile string
	InitialPrompt   string
	ClientAttemptID string
}

type CreateSessionResult struct {
	Session       *Summary
	Creation      CreationAttempt
	Draft         *Draft
	InitialSubmit *SubmitAttempt
}

// ErrCreationPreflight marks an initial attempt refused before persistence or dispatch.
var ErrCreationPreflight = errors.New("creation rejected before dispatch")

type SubmitResult struct {
	Attempt SubmitAttempt
	Draft   Draft
	Session Summary
}

func (e *Engine) lockAttempt(lockKey string) func() {
	e.attemptMu.Lock()
	if e.attemptLocks == nil {
		e.attemptLocks = make(map[string]*sync.Mutex)
	}
	m := e.attemptLocks[lockKey]
	if m == nil {
		m = &sync.Mutex{}
		e.attemptLocks[lockKey] = m
	}
	e.attemptMu.Unlock()
	m.Lock()
	return m.Unlock
}

func (e *Engine) v2Deps() (v2Repository, provider.PublicV2Port, V2WriteStore, WorkspaceRevalidator, V2ControllerStore, ProvisioningSelector, string, error) {
	repo, ok := e.Repo.(v2Repository)
	if !ok {
		return nil, nil, V2WriteStore{}, nil, nil, nil, "", ErrInvalid
	}
	e.portsMu.RLock()
	port := e.V2Port
	store := e.V2Store
	ws := e.Workspaces
	ctrl := e.Controllers
	prov := e.Provisioning
	provFile := e.ProvisioningFile
	e.portsMu.RUnlock()
	if port == nil || store.Root == "" || ws == nil || ctrl == nil {
		return repo, nil, store, ws, ctrl, prov, provFile, errNotReady
	}
	return repo, port, store, ws, ctrl, prov, provFile, nil
}

func (e *Engine) SaveDraftWithAttachments(ctx context.Context, subject, id string, expected uint64, content string, attachmentIDs []string, replaceAttachments bool) (Draft, error) {
	repo, ok := e.Repo.(v2Repository)
	if !ok {
		return e.SaveDraft(ctx, subject, id, expected, content)
	}
	d, tombstoned, err := repo.SaveDraftWithAttachments(ctx, subject, id, expected, content, attachmentIDs, replaceAttachments)
	if err == nil && len(tombstoned) > 0 {
		e.portsMu.RLock()
		store := e.V2Store
		e.portsMu.RUnlock()
		store.RemoveAttachments(tombstoned)
	}
	return d, err
}

func (e *Engine) ListWorkspaces(ctx context.Context, subject string) ([]workspace.Attachment, error) {
	if repo, ok := e.Repo.(v2Repository); ok {
		return repo.ListWorkspaces(ctx, subject)
	}
	return nil, nil
}

func (e *Engine) LastUsedWorkspace(ctx context.Context, subject string) (string, error) {
	if repo, ok := e.Repo.(v2Repository); ok {
		return repo.LastUsedWorkspace(ctx, subject)
	}
	return "", nil
}

func (e *Engine) ListOpenCreations(ctx context.Context, subject string) ([]CreationAttempt, error) {
	repo, ok := e.Repo.(v2Repository)
	if !ok {
		return nil, nil
	}
	list, err := repo.ListOpenCreations(ctx, subject)
	if err != nil {
		return nil, err
	}
	e.portsMu.RLock()
	store := e.V2Store
	e.portsMu.RUnlock()
	for i := range list {
		e.populateCreationSummary(&list[i], store)
	}
	return list, nil
}

func (e *Engine) ListSessionSubmitAttempts(ctx context.Context, subject, sessionID string) ([]SubmitAttempt, *SubmitAttempt, error) {
	repo, ok := e.Repo.(v2Repository)
	if !ok {
		return nil, nil, nil
	}
	list, err := repo.ListSessionSubmitAttempts(ctx, subject, sessionID)
	if err != nil {
		return nil, nil, err
	}
	binding, err := e.Repo.Binding(ctx, subject, sessionID)
	if err != nil {
		return nil, nil, err
	}
	var open *SubmitAttempt
	for i := range list {
		markSubmitScope(&list[i], binding.ControllerBindingID)
		e.populateSubmitSummary(&list[i])
		if open == nil && (list[i].Locked || list[i].State == "pending" || list[i].State == "unknown" || list[i].State == "rejected" || list[i].State == "manual") {
			v := list[i]
			open = &v
		}
	}
	return list, open, nil
}

func (e *Engine) populateCreationSummary(c *CreationAttempt, store V2WriteStore) {
	c.RetryAllowed = !c.ClosedWithoutAcceptance() && !c.RetryUsed && (c.Substate == "retry_same_key" || c.LookupProof == "absent" || c.LookupProof == "not_accepted_retryable")
	c.DiscardAllowed = c.State == "rejected" && c.Substate != "recovery_needed"
	e.portsMu.RLock()
	reconciler, _ := e.V2Port.(provider.StartReconciliationV2)
	e.portsMu.RUnlock()
	c.ReconcileAllowed = c.State == "unknown" && !c.RetryAllowed && reconciler != nil && reconciler.SupportsStartReconciliation()
	if c.HasInitialDraft && (c.State == "rejected" || c.State == "unknown") && store.Root != "" {
		if text, err := store.ReadInitialDraft(c.InitialDraftRelpath, c.InitialDraftSHA256); err == nil {
			c.InitialPrompt = text
		}
	}
}

func markSubmitScope(s *SubmitAttempt, current string) {
	s.OriginalScopeUnavailable = s.CredentialID != "" && s.CredentialID != current && (s.Locked || s.State == "unknown" || s.State == "pending")
}
func (e *Engine) populateSubmitSummary(s *SubmitAttempt) {
	s.ReplayAllowed = s.Locked && !s.RetryUsed && (s.State == "unknown" || s.Substate == "retry_same_key" || s.LookupProof == "absent" || s.LookupProof == "not_accepted_retryable") && s.Substate != "recovery_needed"
	s.DismissAllowed = !s.Locked && s.Substate != "recovery_needed" && (s.State == "rejected" || (s.State == "manual" && s.PrincipalRef == ""))
	if s.OriginalScopeUnavailable {
		s.ReplayAllowed = false
		s.DismissAllowed = false
	}
}

func (e *Engine) SendEligible(s Summary, open *SubmitAttempt) bool {
	if e.controllerPaused(s.SubjectID, s.ID) {
		return false
	}
	if s.Health != "READY" || s.Snapshot.Closed || s.Snapshot.Closing || s.Snapshot.Active || s.Snapshot.Pending > 0 || s.Snapshot.Attention || s.ManualResolution {
		return false
	}
	if s.Mode != "can_edit" && s.Mode != "read_only" {
		return false
	}
	if s.Snapshot.Lifecycle != "RUN_LIFECYCLE_IDLE" || s.Snapshot.Revision == 0 {
		return false
	}
	if open != nil && (open.Locked || open.State == "pending" || open.State == "unknown") {
		return false
	}
	return true
}

func (e *Engine) selectProvisioning(ctx context.Context, port provider.PublicV2Port, prov ProvisioningSelector, provFile, providerWSID, canonicalRoot, mode, model, effort string) (*publicv2.ProvisioningInput, error) {
	var candidate *publicv2.ProvisioningInput
	var err error
	if prov != nil {
		candidate, err = prov(ctx, providerWSID, canonicalRoot, mode, model, effort)
	} else if provFile != "" {
		candidate, err = LoadProvisioningFromFile(provFile, providerWSID, canonicalRoot, mode, model, effort)
	} else {
		return nil, ErrSetupRequired
	}
	if err != nil || candidate == nil {
		return nil, ErrSetupRequired
	}
	return validateProvisioningWithProvider(ctx, port, candidate, providerWSID, canonicalRoot, mode, model, effort)
}

func (e *Engine) CreateSession(ctx context.Context, subject string, in CreateSessionInput) (CreateSessionResult, error) {
	if subject == "" || in.WorkspaceID == "" || len(in.WorkspaceID) > 256 ||
		in.ClientAttemptID == "" || !safeFileKey.MatchString(in.ClientAttemptID) ||
		(in.Mode != "can_edit" && in.Mode != "read_only") ||
		len(in.Model) > 128 || len(in.Effort) > 64 || len(in.ExpectedProfile) > 128 ||
		len(in.InitialPrompt) > provider.MaximumInline || !utf8.ValidString(in.InitialPrompt) {
		return CreateSessionResult{}, ErrInvalid
	}
	if in.InitialPrompt != "" && strings.TrimSpace(in.InitialPrompt) == "" {
		return CreateSessionResult{}, ErrInvalid
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "Session"
	}
	if !workspace.ValidName(name) {
		return CreateSessionResult{}, ErrInvalid
	}
	repo, port, store, wsReval, ctrlStore, prov, provFile, err := e.v2Deps()
	if err != nil {
		return CreateSessionResult{}, err
	}
	if e.Ready != nil {
		if err := e.Ready(ctx); err != nil {
			return CreateSessionResult{}, errors.Join(errNotReady, err)
		}
	}
	unlock := e.lockAttempt("create\x00" + subject + "\x00" + in.ClientAttemptID)
	defer unlock()

	if existing, err := repo.GetCreationAttempt(ctx, subject, in.ClientAttemptID); err == nil {
		var draftSHA string
		if in.InitialPrompt != "" {
			sum := sha256SumHex([]byte(in.InitialPrompt))
			draftSHA = sum
		}
		if existing.WorkspaceID != in.WorkspaceID || existing.RequestedMode != in.Mode ||
			existing.SessionName != name || (in.Model != "" && existing.ModelID != in.Model) ||
			(in.Effort != "" && existing.Effort != in.Effort) ||
			existing.HasInitialDraft != (in.InitialPrompt != "") ||
			(in.InitialPrompt != "" && existing.InitialDraftSHA256 != draftSHA) {
			return CreateSessionResult{}, ErrConflict
		}
		return e.buildExistingCreationResult(ctx, repo, store, subject, existing)
	} else if !errors.Is(err, ErrNotFound) {
		return CreateSessionResult{}, err
	}

	ws, err := wsReval.Revalidate(ctx, subject, in.WorkspaceID)
	if err != nil {
		return CreateSessionResult{}, errors.Join(ErrNotFound, ErrCreationPreflight)
	}
	validatedProv, err := e.selectProvisioning(ctx, port, prov, provFile, ws.ProviderID, ws.CanonicalRoot, in.Mode, in.Model, in.Effort)
	if err != nil {
		return CreateSessionResult{}, errors.Join(err, ErrCreationPreflight)
	}
	if in.ExpectedProfile != "" && validatedProv.GetSelection().GetProfileName() != in.ExpectedProfile {
		return CreateSessionResult{}, errors.Join(ErrSetupRequired, ErrCreationPreflight)
	}
	var alloc AllocatedCredential
	if selected, ok := ctrlStore.(interface {
		AllocateForPolicy(context.Context, string, string) (AllocatedCredential, error)
	}); ok {
		alloc, err = selected.AllocateForPolicy(ctx, subject, validatedProv.GetSelection().GetPolicyName())
	} else {
		alloc, err = ctrlStore.Allocate(ctx, subject)
	}
	if err != nil {
		return CreateSessionResult{}, err
	}
	principal, err := provider.PrincipalRef(alloc.ControllerID, alloc.InstanceID, "interactive_client", subject)
	if err != nil {
		return CreateSessionResult{}, err
	}
	carrierRef := &publicv2.ControllerCarrierRef{
		AbsoluteFilePath:             alloc.Carrier.AbsolutePath,
		ExpectedControllerId:         alloc.ControllerID,
		ExpectedControllerGeneration: alloc.Generation,
	}
	sel := validatedProv.GetSelection()
	cfg := sel.GetConfiguration()
	modelID := cfg.GetModel()
	effort := cfg.GetEffort()

	attemptID := uuid.NewString()
	sessionID := uuid.NewString()
	idemKey := "start-" + attemptID
	startReq := &publicv2.StartRunRequest{
		IdempotencyKey: idemKey,
		Workspace: &publicv2.WorkspaceRef{
			AbsolutePath:        ws.CanonicalRoot,
			ExpectedWorkspaceId: ws.ProviderID,
		},
		Controller:           carrierRef,
		Provisioning:         sel,
		RequestedMode:        cfg.GetRequestedAccess(),
		ExecutionLane:        cfg.GetExecutionLane(),
		Purpose:              cfg.GetPurposeKind(),
		PurposeLabel:         cfg.PurposeLabel,
		RequiredAssurance:    cfg.GetRequiredAssurance(),
		RequiredCapabilities: append([]string(nil), cfg.GetRequiredCapabilities()...),
		Instructions:         validatedProv.GetInstructions(),
	}
	if modelID != "" {
		m := modelID
		startReq.Model = &m
	}
	if effort != "" {
		ef := effort
		startReq.Effort = &ef
	}
	replayRel, replaySHA, err := store.WriteStartRun(attemptID, startReq)
	if err != nil {
		return CreateSessionResult{}, err
	}
	var draftRel, draftSHA string
	hasDraft := in.InitialPrompt != ""
	if hasDraft {
		draftRel, draftSHA, err = store.WriteInitialDraft(attemptID, in.InitialPrompt)
		if err != nil {
			store.RemoveRelpath(replayRel)
			return CreateSessionResult{}, err
		}
	}
	candidate := CreationAttempt{
		SubjectID:           subject,
		ClientAttemptID:     in.ClientAttemptID,
		AttemptID:           attemptID,
		WorkspaceID:         ws.ID,
		ProviderWorkspaceID: ws.ProviderID,
		SessionID:           sessionID,
		SessionName:         name,
		RequestedMode:       in.Mode,
		ModelID:             modelID,
		Effort:              effort,
		IdempotencyKey:      idemKey,
		CredentialID:        alloc.BindingID,
		ControllerID:        alloc.ControllerID,
		ControllerGen:       alloc.Generation,
		PrincipalRef:        principal,
		ReplayRelpath:       replayRel,
		ReplaySHA256:        replaySHA,
		HasInitialDraft:     hasDraft,
		InitialDraftRelpath: draftRel,
		InitialDraftSHA256:  draftSHA,
	}
	persisted, created, err := repo.BeginCreationAttempt(ctx, candidate)
	if err != nil {
		store.RemoveRelpath(replayRel)
		store.RemoveRelpath(draftRel)
		return CreateSessionResult{}, err
	}
	if !created {
		store.RemoveRelpath(replayRel)
		store.RemoveRelpath(draftRel)
		return e.buildExistingCreationResult(ctx, repo, store, subject, persisted)
	}

	return e.dispatchStartRun(ctx, repo, port, store, subject, persisted, startReq, carrierRef, in.InitialPrompt, true)
}

func (e *Engine) buildExistingCreationResult(ctx context.Context, repo v2Repository, store V2WriteStore, subject string, c CreationAttempt) (CreateSessionResult, error) {
	e.populateCreationSummary(&c, store)
	out := CreateSessionResult{Creation: c}
	if c.State == "accepted" {
		if s, err := e.Get(ctx, subject, c.SessionID); err == nil {
			out.Session = &s
		}
		if d, err := e.GetDraft(ctx, subject, c.SessionID); err == nil {
			out.Draft = &d
		}
	}
	return out, nil
}

func (e *Engine) dispatchStartRun(ctx context.Context, repo v2Repository, port provider.PublicV2Port, store V2WriteStore, subject string, attempt CreationAttempt, req *publicv2.StartRunRequest, carrierRef *publicv2.ControllerCarrierRef, initialPrompt string, autoSubmitOnAccept bool) (CreateSessionResult, error) {
	originalOp := provider.StartRunOperationRef(attempt.PrincipalRef, attempt.ProviderWorkspaceID, attempt.IdempotencyKey, attempt.ControllerGen)
	resp, err := port.StartRun(ctx, req)
	if err != nil {
		updated, errUpdate := e.recordStartRunFailure(ctx, repo, subject, attempt, originalOp, err)
		if errUpdate != nil {
			return CreateSessionResult{}, errUpdate
		}
		if updated.State == "rejected" && updated.Substate == "none" {
			store.RemoveRelpath(updated.ReplayRelpath)
		}
		e.populateCreationSummary(&updated, store)
		return CreateSessionResult{Creation: updated}, nil
	}
	run := resp.GetRun()
	if run == nil || run.GetRunId() == "" || run.GetWorkspaceId() != attempt.ProviderWorkspaceID {
		updated, errUpdate := repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, "", "")
		if errUpdate != nil {
			return CreateSessionResult{}, errUpdate
		}
		e.populateCreationSummary(&updated, store)
		return CreateSessionResult{Creation: updated}, nil
	}
	lookupResp, err := port.LookupOperation(ctx, &publicv2.LookupOperationRequest{
		Controller: carrierRef,
		Operation:  originalOp,
	})
	if err != nil || clientv2.ValidateLookup(lookupResp, originalOp) != nil || lookupResp.GetAccepted() == nil ||
		lookupResp.GetAccepted().GetReceipt().GetSubjects().GetRunId() != run.GetRunId() {
		updated, errUpdate := repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, "", "")
		if errUpdate != nil {
			return CreateSessionResult{}, errUpdate
		}
		e.populateCreationSummary(&updated, store)
		return CreateSessionResult{Creation: updated}, nil
	}
	return e.finalizeAcceptedCreation(ctx, repo, store, subject, attempt, run, lookupResp.GetAccepted().GetReceipt(), initialPrompt, autoSubmitOnAccept)
}

func (e *Engine) finalizeAcceptedCreation(ctx context.Context, repo v2Repository, store V2WriteStore, subject string, attempt CreationAttempt, run *publicv2.RunProjection, receipt *publicv2.OperationReceipt, initialPrompt string, autoSubmitOnAccept bool) (CreateSessionResult, error) {
	snap, err := provider.ProjectionFromRunV2(run, provider.Bound{
		Binding:   session.Binding{RunID: receipt.GetSubjects().GetRunId()},
		Workspace: workspace.Attachment{ProviderID: attempt.ProviderWorkspaceID},
		Carrier:   session.Carrier{ControllerID: attempt.ControllerID, Generation: attempt.ControllerGen},
	})
	if err != nil {
		return CreateSessionResult{}, err
	}
	initialInputUnavailable := false
	if initialPrompt == "" && attempt.HasInitialDraft {
		text, readErr := store.ReadInitialDraft(attempt.InitialDraftRelpath, attempt.InitialDraftSHA256)
		if readErr != nil || strings.TrimSpace(text) == "" {
			initialInputUnavailable = true
		} else {
			initialPrompt = text
		}
	}
	configuration := run.GetConfiguration()
	cfgBytes, err := json.Marshal(session.Configuration{
		ProfileName:           configuration.GetProfileName(),
		Purpose:               configuration.GetPurpose().String(),
		PurposeLabel:          configuration.GetPurposeLabel(),
		ModelID:               configuration.GetModelId(),
		DefaultEffort:         configuration.GetDefaultEffort(),
		RequiredCapabilities:  append([]string(nil), configuration.GetRequiredCapabilities()...),
		InstructionSchema:     configuration.GetInstructionContract().GetSchemaId(),
		CommonPrefixVersion:   configuration.GetInstructionContract().GetCommonPrefixVersion(),
		ModePrefixVersion:     configuration.GetInstructionContract().GetModePrefixVersion(),
		PurposePrefixVersion:  configuration.GetInstructionContract().GetPurposePrefixVersion(),
		InstructionByteLength: configuration.GetControllerInstructionsByteLength(),
		InstructionSHA256:     configuration.GetControllerInstructionsSha256(),
	})
	if err != nil {
		return CreateSessionResult{}, err
	}
	accepted, savedDraft, err := repo.AcceptCreationAttempt(ctx, subject, attempt.ClientAttemptID, run.GetRunId(), run.GetRunId(), string(cfgBytes), receipt.GetReceiptId(), receipt.GetAcceptedInputDigest(), snap, initialPrompt, initialInputUnavailable)
	if err != nil {
		return CreateSessionResult{}, err
	}
	store.RemoveRelpath(accepted.ReplayRelpath)
	store.RemoveRelpath(accepted.InitialDraftRelpath)
	if binding, bindErr := e.Repo.Binding(ctx, subject, accepted.SessionID); bindErr == nil {
		e.mu.Lock()
		if e.cancel != nil {
			e.add(binding)
		}
		e.mu.Unlock()
		e.Wake(subject, accepted.SessionID)
	}
	e.Hub.Publish(subject, accepted.SessionID, "summary")
	e.Hub.Publish(subject, accepted.SessionID, "state")

	e.populateCreationSummary(&accepted, store)
	out := CreateSessionResult{
		Creation: accepted,
		Draft:    &savedDraft,
	}
	if autoSubmitOnAccept && savedDraft.Revision == 1 && strings.TrimSpace(savedDraft.Content) != "" {
		subRes, subErr := e.Submit(ctx, subject, accepted.SessionID, 1, accepted.ClientAttemptID+"-init", accepted.Effort)
		if subErr == nil {
			out.InitialSubmit = &subRes.Attempt
			out.Draft = &subRes.Draft
			out.Session = &subRes.Session
			return out, nil
		}
	}
	if s, getErr := e.Get(ctx, subject, accepted.SessionID); getErr == nil {
		out.Session = &s
	}
	if d, draftErr := e.GetDraft(ctx, subject, accepted.SessionID); draftErr == nil {
		out.Draft = &d
	}
	return out, nil
}

func (e *Engine) RecoverCreation(ctx context.Context, subject, clientAttemptID, action string) (CreateSessionResult, error) {
	if subject == "" || clientAttemptID == "" || !safeFileKey.MatchString(clientAttemptID) {
		return CreateSessionResult{}, ErrInvalid
	}
	repo, port, store, wsReval, ctrlStore, _, _, err := e.v2Deps()
	if err != nil && action != "DISCARD_REFUSED" {
		return CreateSessionResult{}, err
	}
	unlock := e.lockAttempt("create\x00" + subject + "\x00" + clientAttemptID)
	defer unlock()

	attempt, err := repo.GetCreationAttempt(ctx, subject, clientAttemptID)
	if err != nil {
		return CreateSessionResult{}, err
	}
	if action == "DISCARD_REFUSED" {
		retired, err := repo.DiscardRefusedCreation(ctx, subject, clientAttemptID)
		if err != nil {
			return CreateSessionResult{}, err
		}
		store.RemoveRelpath(retired.ReplayRelpath)
		store.RemoveRelpath(retired.InitialDraftRelpath)
		e.populateCreationSummary(&retired, store)
		return CreateSessionResult{Creation: retired}, nil
	}
	if attempt.State == "accepted" {
		return e.buildExistingCreationResult(ctx, repo, store, subject, attempt)
	}
	if action != "CHECK_STATUS" && action != "RETRY_SAME_KEY" && action != "RECONCILE_START" {
		return CreateSessionResult{}, ErrInvalid
	}
	if attempt.State == "retired" || attempt.ClosedWithoutAcceptance() {
		if action == "RETRY_SAME_KEY" {
			return CreateSessionResult{}, ErrConflict
		}
		return e.buildExistingCreationResult(ctx, repo, store, subject, attempt)
	}
	reconciler, _ := port.(provider.StartReconciliationV2)
	if action == "RECONCILE_START" &&
		(attempt.State != "unknown" || reconciler == nil || !reconciler.SupportsStartReconciliation()) {
		return CreateSessionResult{}, ErrConflict
	}
	if e.Ready != nil {
		if err := e.Ready(ctx); err != nil {
			return CreateSessionResult{}, errors.Join(errNotReady, err)
		}
	}
	ws, err := wsReval.Revalidate(ctx, subject, attempt.WorkspaceID)
	if err != nil || ws.ProviderID != attempt.ProviderWorkspaceID {
		return CreateSessionResult{}, ErrConflict
	}
	carrier, _, err := ctrlStore.Resolve(ctx, subject, attempt.CredentialID)
	if err != nil || carrier.ControllerID != attempt.ControllerID || carrier.Generation != attempt.ControllerGen {
		return CreateSessionResult{}, ErrConflict
	}
	carrierRef := &publicv2.ControllerCarrierRef{
		AbsoluteFilePath:             carrier.AbsolutePath,
		ExpectedControllerId:         carrier.ControllerID,
		ExpectedControllerGeneration: carrier.Generation,
	}
	originalOp := provider.StartRunOperationRef(attempt.PrincipalRef, attempt.ProviderWorkspaceID, attempt.IdempotencyKey, attempt.ControllerGen)

	if attempt.State == "unknown" || (action == "RETRY_SAME_KEY" && attempt.Substate != "retry_same_key" && attempt.LookupProof != "absent" && attempt.LookupProof != "not_accepted_retryable") {
		var lookupResp *publicv2.LookupOperationResponse
		var lErr error
		if action == "RECONCILE_START" {
			lookupResp, lErr = reconciler.ReconcileStartOperation(ctx, &publicv2.ReconcileStartOperationRequest{
				Controller: carrierRef, Operation: originalOp,
			})
		} else {
			lookupResp, lErr = port.LookupOperation(ctx, &publicv2.LookupOperationRequest{
				Controller: carrierRef, Operation: originalOp,
			})
		}
		if lErr != nil || clientv2.ValidateLookup(lookupResp, originalOp) != nil {
			substate, proof, fence := "none", attempt.LookupProof, attempt.RetainedFence
			if action == "RECONCILE_START" {
				substate, proof, fence = "recovery_needed", "", ""
			}
			updated, uErr := repo.UpdateCreationAttemptOutcome(ctx, subject, clientAttemptID, "unknown", substate, true, attempt.RetryUsed, proof, fence, attempt.RefusalCode, attempt.RefusalAction)
			if uErr != nil {
				return CreateSessionResult{}, uErr
			}
			e.populateCreationSummary(&updated, store)
			return CreateSessionResult{Creation: updated}, nil
		}
		switch res := lookupResp.GetResult().(type) {
		case *publicv2.LookupOperationResponse_Accepted:
			receipt := res.Accepted.GetReceipt()
			runID := receipt.GetSubjects().GetRunId()
			runResp, rErr := port.GetRun(ctx, &publicv2.GetRunRequest{
				Run: &publicv2.RunRef{
					Workspace: &publicv2.WorkspaceRef{AbsolutePath: ws.CanonicalRoot, ExpectedWorkspaceId: ws.ProviderID},
					RunId:     runID,
				},
			})
			if rErr != nil {
				return CreateSessionResult{}, rErr
			}
			if runResp.GetRun() == nil {
				return CreateSessionResult{}, provider.ErrInvalid
			}
			return e.finalizeAcceptedCreation(ctx, repo, store, subject, attempt, runResp.GetRun(), receipt, "", false)
		case *publicv2.LookupOperationResponse_Unresolved:
			code, next := attempt.RefusalCode, attempt.RefusalAction
			if code == "" {
				code = "OUTCOME_UNKNOWN"
			}
			if next == "" || attempt.RefusalCode == "OUTCOME_UNKNOWN" {
				next = res.Unresolved.GetRequiredAction().String()
			}
			updated, uErr := repo.UpdateCreationAttemptOutcome(ctx, subject, clientAttemptID, "unknown", "recovery_needed", true, attempt.RetryUsed, "", "", code, next)
			if uErr != nil {
				return CreateSessionResult{}, uErr
			}
			e.populateCreationSummary(&updated, store)
			return CreateSessionResult{Creation: updated}, nil
		case *publicv2.LookupOperationResponse_ClosedWithoutAcceptance:
			closed := res.ClosedWithoutAcceptance
			fence := startClosureFencePrefix + strconv.FormatUint(closed.GetDurableWatermark(), 10) + ":" + closed.GetClosureReceiptDigest()
			updated, uErr := repo.UpdateCreationAttemptOutcome(ctx, subject, clientAttemptID, "rejected", "none", true, attempt.RetryUsed, "", fence, attempt.RefusalCode, attempt.RefusalAction)
			if uErr != nil {
				return CreateSessionResult{}, uErr
			}
			if updated.ClosedWithoutAcceptance() {
				store.RemoveRelpath(updated.ReplayRelpath)
			}
			e.populateCreationSummary(&updated, store)
			return CreateSessionResult{Creation: updated}, nil
		case *publicv2.LookupOperationResponse_NotAccepted:
			if action == "RECONCILE_START" {
				return CreateSessionResult{}, provider.ErrInvalid
			}
			na := res.NotAccepted
			state := "rejected"
			substate := "none"
			lookupProof := ""
			if na.GetOriginalKeyRetryPermitted() && !attempt.RetryUsed {
				substate = "not_accepted_retryable"
				lookupProof = "not_accepted_retryable"
			}
			updated, uErr := repo.UpdateCreationAttemptOutcome(ctx, subject, clientAttemptID, state, substate, true, attempt.RetryUsed, lookupProof, "", na.GetDefinitiveRefusalCode(), "")
			if uErr != nil {
				return CreateSessionResult{}, uErr
			}
			if updated.State == "rejected" && updated.Substate == "none" {
				store.RemoveRelpath(updated.ReplayRelpath)
			}
			attempt = updated
		case *publicv2.LookupOperationResponse_Absent:
			if action == "RECONCILE_START" {
				return CreateSessionResult{}, provider.ErrInvalid
			}
			ab := res.Absent
			state := "unknown"
			substate := "retry_same_key"
			if attempt.RetryUsed {
				state = "rejected"
				substate = "none"
			}
			updated, uErr := repo.UpdateCreationAttemptOutcome(ctx, subject, clientAttemptID, state, substate, true, attempt.RetryUsed, "absent", ab.GetRetainedNamespaceFence(), "", "")
			if uErr != nil {
				return CreateSessionResult{}, uErr
			}
			if updated.State == "rejected" && updated.Substate == "none" {
				store.RemoveRelpath(updated.ReplayRelpath)
			}
			attempt = updated
		}
	}

	if action != "RETRY_SAME_KEY" {
		e.populateCreationSummary(&attempt, store)
		return CreateSessionResult{Creation: attempt}, nil
	}
	if attempt.RetryUsed || (attempt.Substate != "retry_same_key" && attempt.LookupProof != "absent" && attempt.LookupProof != "not_accepted_retryable") {
		return CreateSessionResult{}, ErrConflict
	}
	frozenReq, err := store.ReadStartRun(attempt.ReplayRelpath, attempt.ReplaySHA256)
	if err != nil {
		return CreateSessionResult{}, ErrConflict
	}
	var initialPrompt string
	if attempt.HasInitialDraft {
		initialPrompt, err = store.ReadInitialDraft(attempt.InitialDraftRelpath, attempt.InitialDraftSHA256)
		if err != nil {
			return CreateSessionResult{}, ErrConflict
		}
	}
	claimed, err := repo.ClaimCreationRetry(ctx, subject, clientAttemptID)
	if err != nil {
		return CreateSessionResult{}, err
	}
	outbound := proto.Clone(frozenReq).(*publicv2.StartRunRequest)
	outbound.Controller = carrierRef
	if outbound.Workspace != nil {
		outbound.Workspace.AbsolutePath = ws.CanonicalRoot
	}
	return e.dispatchStartRun(ctx, repo, port, store, subject, claimed, outbound, carrierRef, initialPrompt, false)
}

func (e *Engine) Submit(ctx context.Context, subject, sessionID string, consumedDraftRevision uint64, clientAttemptID, effort string) (SubmitResult, error) {
	if subject == "" || sessionID == "" || len(sessionID) > 256 || consumedDraftRevision == 0 ||
		clientAttemptID == "" || !safeFileKey.MatchString(clientAttemptID) || len(effort) > 64 {
		return SubmitResult{}, ErrInvalid
	}
	repo, port, store, wsReval, ctrlStore, _, _, err := e.v2Deps()
	if err != nil {
		return SubmitResult{}, err
	}
	if e.Ready != nil {
		if err := e.Ready(ctx); err != nil {
			return SubmitResult{}, errors.Join(errNotReady, err)
		}
	}
	unlockSession := e.lockAttempt("session-submit\x00" + subject + "\x00" + sessionID)
	defer unlockSession()

	if existing, err := repo.GetSubmitAttemptByClientID(ctx, subject, sessionID, clientAttemptID); err == nil {
		if existing.ConsumedDraftRevision != consumedDraftRevision || (effort != "" && existing.Effort != effort) {
			return SubmitResult{}, ErrConflict
		}
		return e.buildSubmitResult(ctx, subject, sessionID, existing)
	} else if !errors.Is(err, ErrNotFound) {
		return SubmitResult{}, err
	}
	if e.controllerPaused(subject, sessionID) {
		return SubmitResult{}, ErrProviderBlocked
	}
	if consumedDraftRevision >= uint64(math.MaxInt64) {
		return SubmitResult{}, ErrInvalid
	}
	draft, err := e.GetDraft(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	if draft.Revision != consumedDraftRevision {
		return SubmitResult{}, ErrConflict
	}
	if draft.Revision >= uint64(math.MaxInt64) || strings.TrimSpace(draft.Content) == "" {
		return SubmitResult{}, ErrInvalid
	}

	binding, err := e.Repo.Binding(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, ErrNotFound
	}
	ws, err := wsReval.Revalidate(ctx, subject, binding.WorkspaceID)
	if err != nil {
		return SubmitResult{}, err
	}
	carrier, instanceID, err := ctrlStore.Resolve(ctx, subject, binding.ControllerBindingID)
	if err != nil {
		return SubmitResult{}, err
	}
	principal, err := provider.PrincipalRef(carrier.ControllerID, instanceID, "interactive_client", subject)
	if err != nil {
		return SubmitResult{}, err
	}
	carrierRef := &publicv2.ControllerCarrierRef{
		AbsoluteFilePath:             carrier.AbsolutePath,
		ExpectedControllerId:         carrier.ControllerID,
		ExpectedControllerGeneration: carrier.Generation,
	}
	runResp, err := port.GetRun(ctx, &publicv2.GetRunRequest{
		Run: &publicv2.RunRef{
			Workspace: &publicv2.WorkspaceRef{AbsolutePath: ws.CanonicalRoot, ExpectedWorkspaceId: ws.ProviderID},
			RunId:     binding.RunID,
		},
	})
	if err != nil {
		return SubmitResult{}, err
	}
	snap, err := provider.ProjectionFromRunV2(runResp.GetRun(), provider.Bound{Binding: binding, Workspace: ws, Carrier: carrier})
	if err != nil {
		return SubmitResult{}, err
	}
	// A remembered creation mode cannot grant mutations to a currently legacy
	// record. Check the fresh provider projection before writing replay material.
	if runResp.GetRun().GetRecordCompatibility() != publicv2.RecordCompatibility_RECORD_COMPATIBILITY_MODERN {
		return SubmitResult{}, ErrProviderBlocked
	}
	if snap.Closed || snap.Active || snap.Pending > 0 || snap.Attention || snap.Lifecycle != "RUN_LIFECYCLE_IDLE" || snap.Revision == 0 {
		return SubmitResult{}, ErrConflict
	}
	currentSummary, err := e.Repo.Get(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	if currentSummary.Snapshot.Revision != snap.Revision || currentSummary.Snapshot.Active != snap.Active {
		if err := e.Repo.Commit(ctx, subject, sessionID, Batch{
			BindingID:           binding.ControllerBindingID,
			Snapshot:            snap,
			Health:              "READY",
			TimelineCursor:      currentSummary.TimelineCursor,
			PreserveEventCursor: true,
		}); err != nil {
			return SubmitResult{}, err
		}
	}
	var writeIntent string
	var writeIntentEnum publicv2.WriteIntent
	switch currentSummary.Mode {
	case "can_edit":
		writeIntent = "write"
		writeIntentEnum = publicv2.WriteIntent_WRITE_INTENT_WRITE
	case "read_only":
		writeIntent = "read"
		writeIntentEnum = publicv2.WriteIntent_WRITE_INTENT_READ
	default:
		return SubmitResult{}, ErrInvalid
	}

	attIDs := make([]string, len(draft.Attachments))
	images := make([]*publicv2.ImageInput, len(draft.Attachments))
	for i, att := range draft.Attachments {
		fullPath, err := store.VerifyAttachment(att)
		if err != nil {
			return SubmitResult{}, ErrConflict
		}
		attIDs[i] = att.ID
		images[i] = &publicv2.ImageInput{
			AbsoluteFilePath: fullPath,
			Detail:           imageDetailEnum(att.Detail),
		}
	}

	attemptID := uuid.NewString()
	idemKey := "submit-" + attemptID
	selectedEffort := effort
	if selectedEffort == "" {
		selectedEffort = binding.Configuration.DefaultEffort
	}
	submitReq := &publicv2.SubmitTurnRequest{
		IdempotencyKey: idemKey,
		Run: &publicv2.RunRef{
			Workspace: &publicv2.WorkspaceRef{
				AbsolutePath:        ws.CanonicalRoot,
				ExpectedWorkspaceId: ws.ProviderID,
			},
			RunId: binding.RunID,
		},
		Controller:            carrierRef,
		ExpectedStateRevision: snap.Revision,
		WriteIntent:           writeIntentEnum,
		Message:               draft.Content,
		Images:                images,
	}
	if selectedEffort != "" {
		ef := selectedEffort
		submitReq.Effort = &ef
	}
	replayRel, replaySHA, err := store.WriteSubmitTurn(attemptID, submitReq)
	if err != nil {
		return SubmitResult{}, err
	}
	unlockAttempt := e.lockAttempt("submit\x00" + subject + "\x00" + sessionID + "\x00" + attemptID)
	defer unlockAttempt()

	headBefore := snap.Head
	if headBefore == "" {
		headBefore = "0"
	}
	candidate := SubmitAttempt{
		SubjectID:             subject,
		SessionID:             sessionID,
		AttemptID:             attemptID,
		ClientAttemptID:       clientAttemptID,
		ConsumedDraftRevision: consumedDraftRevision,
		ProviderWorkspaceID:   ws.ProviderID,
		RunID:                 binding.RunID,
		WriteIntent:           writeIntent,
		Effort:                selectedEffort,
		ExpectedStateRevision: snap.Revision,
		HeadBefore:            headBefore,
		IdempotencyKey:        idemKey,
		CredentialID:          binding.ControllerBindingID,
		ControllerID:          carrier.ControllerID,
		ControllerGen:         carrier.Generation,
		PrincipalRef:          principal,
		ReplayRelpath:         replayRel,
		ReplaySHA256:          replaySHA,
	}
	persisted, created, err := repo.BeginSubmitAttempt(ctx, candidate, draft.Content, attIDs)
	if err != nil {
		store.RemoveRelpath(replayRel)
		return SubmitResult{}, err
	}
	if !created {
		store.RemoveRelpath(replayRel)
		return e.buildSubmitResult(ctx, subject, sessionID, persisted)
	}
	e.Hub.Publish(subject, sessionID, "attempt")
	return e.dispatchSubmitTurn(ctx, repo, port, store, subject, sessionID, persisted, submitReq, carrierRef)
}

func (e *Engine) dispatchSubmitTurn(ctx context.Context, repo v2Repository, port provider.PublicV2Port, store V2WriteStore, subject, sessionID string, attempt SubmitAttempt, req *publicv2.SubmitTurnRequest, carrierRef *publicv2.ControllerCarrierRef) (SubmitResult, error) {
	originalOp := provider.SubmitTurnOperationRef(attempt.PrincipalRef, attempt.ProviderWorkspaceID, attempt.RunID, attempt.IdempotencyKey, attempt.ControllerGen)
	accepted, err := port.SubmitTurn(ctx, req)
	if err != nil {
		updated, tombstoned, uErr := e.recordSubmitTurnFailure(ctx, repo, subject, sessionID, attempt, originalOp, err)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		store.RemoveAttachments(tombstoned)
		if !updated.Locked && updated.State == "rejected" {
			store.RemoveRelpath(updated.ReplayRelpath)
		}
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, updated)
	}
	turn := accepted.GetAcceptedTurn()
	if accepted == nil || turn == nil || turn.GetTurnId() == "" || turn.GetRunId() != attempt.RunID {
		updated, _, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, "", "", false)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, updated)
	}
	lookupResp, err := lookupSubmitAccepted(ctx, port, carrierRef, originalOp)
	if err != nil || clientv2.ValidateLookup(lookupResp, originalOp) != nil || lookupResp.GetAccepted() == nil ||
		lookupResp.GetAccepted().GetReceipt().GetSubjects().GetRunId() != attempt.RunID ||
		lookupResp.GetAccepted().GetReceipt().GetSubjects().GetTurnId() != turn.GetTurnId() {
		updated, _, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, "", "", false)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, updated)
	}
	return e.finalizeAcceptedSubmit(ctx, repo, store, subject, sessionID, attempt.AttemptID, turn.GetTurnId(), lookupResp.GetAccepted().GetReceipt())
}

func transientLookupError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil || errors.Is(err, context.Canceled) ||
		errors.Is(err, provider.ErrInvalid) || errors.Is(err, provider.ErrIncompatible) {
		return false
	}
	var rpc *connect.Error
	if errors.As(err, &rpc) {
		switch rpc.Code() {
		case connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeResourceExhausted,
			connect.CodeAborted, connect.CodeUnknown, connect.CodeInternal:
			return true
		default:
			return false
		}
	}
	return true
}

func lookupSubmitAccepted(ctx context.Context, port provider.PublicV2Port, carrierRef *publicv2.ControllerCarrierRef, originalOp *publicv2.OperationRef) (*publicv2.LookupOperationResponse, error) {
	backoffs := [...]time.Duration{100 * time.Millisecond, 200 * time.Millisecond}
	var resp *publicv2.LookupOperationResponse
	var err error
	for i := 0; ; i++ {
		resp, err = port.LookupOperation(ctx, &publicv2.LookupOperationRequest{
			Controller: carrierRef,
			Operation:  originalOp,
		})
		if err == nil || i >= len(backoffs) || !transientLookupError(ctx, err) {
			return resp, err
		}
		timer := time.NewTimer(backoffs[i])
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (e *Engine) finalizeAcceptedSubmit(ctx context.Context, repo v2Repository, store V2WriteStore, subject, sessionID, attemptID, turnID string, receipt *publicv2.OperationReceipt) (SubmitResult, error) {
	updated, draft, tombstoned, err := repo.AcceptSubmitAttempt(ctx, subject, sessionID, attemptID, turnID, receipt.GetReceiptId(), receipt.GetAcceptedInputDigest())
	if err != nil {
		return SubmitResult{}, err
	}
	store.RemoveAttachments(tombstoned)
	store.RemoveRelpath(updated.ReplayRelpath)
	e.Wake(subject, sessionID)
	e.Hub.Publish(subject, sessionID, "attempt")
	e.Hub.Publish(subject, sessionID, "state")
	e.populateSubmitSummary(&updated)
	s, err := e.Get(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	return SubmitResult{Attempt: updated, Draft: draft, Session: s}, nil
}

func (e *Engine) ResolveUnknownSubmit(ctx context.Context, subject, sessionID, attemptID, action string) (SubmitResult, error) {
	if subject == "" || sessionID == "" || len(sessionID) > 256 || attemptID == "" || len(attemptID) > 256 {
		return SubmitResult{}, ErrInvalid
	}
	repo, port, store, wsReval, ctrlStore, _, _, err := e.v2Deps()
	if err != nil && action != "DISMISS_REFUSED" {
		return SubmitResult{}, err
	}
	unlockSession := e.lockAttempt("session-submit\x00" + subject + "\x00" + sessionID)
	defer unlockSession()
	unlockAttempt := e.lockAttempt("submit\x00" + subject + "\x00" + sessionID + "\x00" + attemptID)
	defer unlockAttempt()

	if action == "DISMISS_REFUSED" {
		retired, tombstoned, err := repo.DismissSubmitAttempt(ctx, subject, sessionID, attemptID)
		if err != nil {
			return SubmitResult{}, err
		}
		store.RemoveAttachments(tombstoned)
		store.RemoveRelpath(retired.ReplayRelpath)
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, retired)
	}
	if action != "CHECK_STATUS" && action != "REPLAY_EXACT" {
		return SubmitResult{}, ErrInvalid
	}
	attempt, err := repo.GetSubmitAttempt(ctx, subject, sessionID, attemptID)
	if err != nil {
		return SubmitResult{}, err
	}
	if attempt.State == "accepted" || attempt.State == "retired" {
		return e.buildSubmitResult(ctx, subject, sessionID, attempt)
	}
	if e.Ready != nil {
		if err := e.Ready(ctx); err != nil {
			return SubmitResult{}, errors.Join(errNotReady, err)
		}
	}
	binding, err := e.Repo.Binding(ctx, subject, sessionID)
	if err != nil || binding.RunID != attempt.RunID {
		return SubmitResult{}, ErrConflict
	}
	if binding.ControllerBindingID != attempt.CredentialID {
		return e.buildSubmitResult(ctx, subject, sessionID, attempt)
	}
	ws, err := wsReval.Revalidate(ctx, subject, binding.WorkspaceID)
	if err != nil || ws.ProviderID != attempt.ProviderWorkspaceID {
		return SubmitResult{}, ErrConflict
	}
	carrier, _, err := ctrlStore.Resolve(ctx, subject, attempt.CredentialID)
	if err != nil || carrier.ControllerID != attempt.ControllerID || carrier.Generation != attempt.ControllerGen {
		return SubmitResult{}, ErrConflict
	}
	carrierRef := &publicv2.ControllerCarrierRef{
		AbsoluteFilePath:             carrier.AbsolutePath,
		ExpectedControllerId:         carrier.ControllerID,
		ExpectedControllerGeneration: carrier.Generation,
	}
	originalOp := provider.SubmitTurnOperationRef(attempt.PrincipalRef, attempt.ProviderWorkspaceID, attempt.RunID, attempt.IdempotencyKey, attempt.ControllerGen)

	// TE-N8: Every user-initiated CHECK_STATUS or REPLAY_EXACT first performs
	// original-key LookupOperation under the attempt guard before reopening replay files.
	lookupResp, lErr := port.LookupOperation(ctx, &publicv2.LookupOperationRequest{
		Controller: carrierRef,
		Operation:  originalOp,
	})
	if lErr != nil || clientv2.ValidateLookup(lookupResp, originalOp) != nil {
		updated, _, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, attempt.RefusalCode, attempt.RefusalAction, false)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, updated)
	}
	switch res := lookupResp.GetResult().(type) {
	case *publicv2.LookupOperationResponse_Accepted:
		receipt := res.Accepted.GetReceipt()
		turnID := receipt.GetSubjects().GetTurnId()
		if receipt.GetSubjects().GetRunId() != attempt.RunID || turnID == "" {
			return SubmitResult{}, ErrConflict
		}
		return e.finalizeAcceptedSubmit(ctx, repo, store, subject, sessionID, attemptID, turnID, receipt)
	case *publicv2.LookupOperationResponse_Unresolved:
		updated, _, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "unknown", "recovery_needed", true, attempt.RetryUsed, "", "", "OUTCOME_UNKNOWN", res.Unresolved.GetRequiredAction().String(), false)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, updated)
	case *publicv2.LookupOperationResponse_NotAccepted:
		na := res.NotAccepted
		if na.GetOriginalKeyRetryPermitted() && !attempt.RetryUsed {
			updated, _, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "rejected", "not_accepted_retryable", true, attempt.RetryUsed, "not_accepted_retryable", "", na.GetDefinitiveRefusalCode(), "", false)
			if uErr != nil {
				return SubmitResult{}, uErr
			}
			attempt = updated
		} else {
			updated, tombstoned, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "rejected", "none", true, attempt.RetryUsed, "not_accepted_retryable", "", na.GetDefinitiveRefusalCode(), "", true)
			if uErr != nil {
				return SubmitResult{}, uErr
			}
			store.RemoveAttachments(tombstoned)
			store.RemoveRelpath(updated.ReplayRelpath)
			e.Hub.Publish(subject, sessionID, "attempt")
			return e.buildSubmitResult(ctx, subject, sessionID, updated)
		}
	case *publicv2.LookupOperationResponse_Absent:
		ab := res.Absent
		if attempt.RetryUsed {
			updated, tombstoned, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "rejected", "none", true, true, "absent", ab.GetRetainedNamespaceFence(), "", "", true)
			if uErr != nil {
				return SubmitResult{}, uErr
			}
			store.RemoveAttachments(tombstoned)
			store.RemoveRelpath(updated.ReplayRelpath)
			e.Hub.Publish(subject, sessionID, "attempt")
			return e.buildSubmitResult(ctx, subject, sessionID, updated)
		}
		updated, _, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "unknown", "retry_same_key", true, false, "absent", ab.GetRetainedNamespaceFence(), "", "", false)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		attempt = updated
	}

	if action == "CHECK_STATUS" {
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, attempt)
	}
	if !attempt.Locked || attempt.RetryUsed || (attempt.LookupProof != "absent" && attempt.LookupProof != "not_accepted_retryable" && attempt.Substate != "retry_same_key") {
		return SubmitResult{}, ErrConflict
	}

	// TE-N8: Freshly read and validate original Run state before new admission.
	runResp, err := port.GetRun(ctx, &publicv2.GetRunRequest{
		Run: &publicv2.RunRef{
			Workspace: &publicv2.WorkspaceRef{AbsolutePath: ws.CanonicalRoot, ExpectedWorkspaceId: ws.ProviderID},
			RunId:     attempt.RunID,
		},
	})
	if err != nil {
		return SubmitResult{}, err
	}
	snap, err := provider.ProjectionFromRunV2(runResp.GetRun(), provider.Bound{Binding: binding, Workspace: ws, Carrier: carrier})
	if err != nil {
		return SubmitResult{}, err
	}
	if snap.Closed || snap.Lifecycle == "RUN_LIFECYCLE_START_FAILED" {
		// Complete lookup proved absence/refusal and Run is closed/incompatible:
		// record definitive non-admission locally and release the operation lock.
		updated, tombstoned, uErr := repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attemptID, "retired", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, "RUN_NOT_ACCEPTING_TURNS", "", true)
		if uErr != nil {
			return SubmitResult{}, uErr
		}
		store.RemoveAttachments(tombstoned)
		store.RemoveRelpath(updated.ReplayRelpath)
		e.Hub.Publish(subject, sessionID, "attempt")
		return e.buildSubmitResult(ctx, subject, sessionID, updated)
	}
	if runResp.GetRun().GetRecordCompatibility() != publicv2.RecordCompatibility_RECORD_COMPATIBILITY_MODERN {
		// A current legacy classification cannot authorize replay. Keep the
		// original attempt, lookup evidence and immutable material unresolved.
		return e.buildSubmitResult(ctx, subject, sessionID, attempt)
	}
	if snap.Active || snap.Pending > 0 || snap.Attention || snap.Lifecycle != "RUN_LIFECYCLE_IDLE" || snap.Revision == 0 {
		// TE-N8: Run is active/not idle: offer wait/check with no dispatch and no retry-budget consumption.
		return e.buildSubmitResult(ctx, subject, sessionID, attempt)
	}

	frozenReq, err := store.ReadSubmitTurn(attempt.ReplayRelpath, attempt.ReplaySHA256)
	if err != nil || len(frozenReq.GetImages()) != len(attempt.Attachments) {
		return e.buildSubmitResult(ctx, subject, sessionID, attempt)
	}
	outbound := proto.Clone(frozenReq).(*publicv2.SubmitTurnRequest)
	outbound.Controller = carrierRef
	if outbound.Run != nil && outbound.Run.Workspace != nil {
		outbound.Run.Workspace.AbsolutePath = ws.CanonicalRoot
	}
	for i, att := range attempt.Attachments {
		fullPath, err := store.VerifyAttachment(att)
		if err != nil {
			return e.buildSubmitResult(ctx, subject, sessionID, attempt)
		}
		outbound.Images[i].AbsoluteFilePath = fullPath
	}
	// TE-N8: Override ONLY expected_state_revision from fresh authorized Run snapshot.
	outbound.ExpectedStateRevision = snap.Revision
	headBefore := snap.Head
	if headBefore == "" {
		headBefore = "0"
	}
	claimed, err := repo.ClaimSubmitReplay(ctx, subject, sessionID, attemptID, snap.Revision, headBefore)
	if err != nil {
		return SubmitResult{}, err
	}
	return e.dispatchSubmitTurn(ctx, repo, port, store, subject, sessionID, claimed, outbound, carrierRef)
}

func (e *Engine) buildSubmitResult(ctx context.Context, subject, sessionID string, attempt SubmitAttempt) (SubmitResult, error) {
	binding, err := e.Repo.Binding(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	markSubmitScope(&attempt, binding.ControllerBindingID)
	e.populateSubmitSummary(&attempt)
	d, err := e.GetDraft(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	s, err := e.Get(ctx, subject, sessionID)
	if err != nil {
		return SubmitResult{}, err
	}
	return SubmitResult{Attempt: attempt, Draft: d, Session: s}, nil
}

func extractDolgoraeErrorDetail(err error) *publicv2.DolgoraeErrorDetail {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return nil
	}
	var found *publicv2.DolgoraeErrorDetail
	for _, d := range connectErr.Details() {
		msg, vErr := d.Value()
		if vErr != nil {
			return nil
		}
		detail, ok := msg.(*publicv2.DolgoraeErrorDetail)
		if !ok {
			continue
		}
		if found != nil {
			return nil
		}
		found = detail
	}
	return found
}

func classifyMutationError(err error, expectedKind publicv2.OperationKind, originalOp *publicv2.OperationRef) (publicv2.FailureClassification, *publicv2.DolgoraeErrorDetail) {
	detail := extractDolgoraeErrorDetail(err)
	if detail == nil || detail.GetOperationKind() != expectedKind {
		return publicv2.FailureClassification_FAILURE_CLASSIFICATION_UNKNOWN, nil
	}
	if detail.GetOperation() != nil && !proto.Equal(detail.GetOperation(), originalOp) {
		return publicv2.FailureClassification_FAILURE_CLASSIFICATION_UNKNOWN, nil
	}
	if detail.IdempotencyKey != nil && detail.GetIdempotencyKey() != originalOp.GetIdempotencyKey() {
		return publicv2.FailureClassification_FAILURE_CLASSIFICATION_UNKNOWN, nil
	}
	return clientv2.MutationClassification(detail), detail
}

func safeWriterHolder(detail *publicv2.DolgoraeErrorDetail) (string, string) {
	if detail.GetDolgoraeErrorCode() != "WRITER_BUSY" {
		return "", ""
	}
	holder := detail.GetWriterBusy()
	runID, profile := holder.GetHolderRunId(), holder.GetHolderProfile()
	if len(runID) > 256 || !safeFileKey.MatchString(runID) {
		runID = ""
	}
	if len(profile) > 128 || !workspace.ValidName(profile) || strings.ContainsAny(profile, "/\\\x00\r\n") {
		profile = ""
	}
	return runID, profile
}

func (e *Engine) recordStartRunFailure(ctx context.Context, repo v2Repository, subject string, attempt CreationAttempt, originalOp *publicv2.OperationRef, rpcErr error) (CreationAttempt, error) {
	cls, detail := classifyMutationError(rpcErr, publicv2.OperationKind_OPERATION_KIND_START_RUN, originalOp)
	code, action := "", ""
	if detail != nil {
		code = detail.GetDolgoraeErrorCode()
		action = detail.GetAction().String()
	}
	if code == "WRITER_BUSY" && (cls == publicv2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED || cls == publicv2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY || cls == publicv2.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED) {
		holderRun, holderProfile := safeWriterHolder(detail)
		if err := repo.SaveCreationHolder(ctx, subject, attempt.ClientAttemptID, holderRun, holderProfile); err != nil {
			return CreationAttempt{}, err
		}
	}
	hasPriorProof := !attempt.HadUnknown || attempt.LookupProof == "absent" || attempt.LookupProof == "not_accepted_retryable"
	switch cls {
	case publicv2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED:
		if hasPriorProof {
			return repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, "rejected", "none", attempt.HadUnknown, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action)
		}
		return repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action)
	case publicv2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY:
		state := "rejected"
		if attempt.HadUnknown || detail.GetEffect() != publicv2.EffectState_EFFECT_STATE_NONE {
			state = "unknown"
		}
		sub := "retry_same_key"
		if attempt.RetryUsed && state == "rejected" {
			sub = "none"
		}
		return repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, state, sub, state == "unknown", attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action)
	case publicv2.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED:
		return repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, "unknown", "recovery_needed", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action)
	default:
		return repo.UpdateCreationAttemptOutcome(ctx, subject, attempt.ClientAttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action)
	}
}

func (e *Engine) recordSubmitTurnFailure(ctx context.Context, repo v2Repository, subject, sessionID string, attempt SubmitAttempt, originalOp *publicv2.OperationRef, rpcErr error) (SubmitAttempt, []string, error) {
	cls, detail := classifyMutationError(rpcErr, publicv2.OperationKind_OPERATION_KIND_SUBMIT_TURN, originalOp)
	code, action := "", ""
	if detail != nil {
		code = detail.GetDolgoraeErrorCode()
		action = detail.GetAction().String()
	}
	if code == "WRITER_BUSY" && (cls == publicv2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED || cls == publicv2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY || cls == publicv2.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED) {
		holderRun, holderProfile := safeWriterHolder(detail)
		if err := repo.SaveSubmitHolder(ctx, subject, sessionID, attempt.AttemptID, holderRun, holderProfile); err != nil {
			return SubmitAttempt{}, nil, err
		}
	}
	hasPriorProof := !attempt.HadUnknown || attempt.LookupProof == "absent" || attempt.LookupProof == "not_accepted_retryable"
	switch cls {
	case publicv2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED:
		if hasPriorProof {
			return repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "rejected", "none", attempt.HadUnknown, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action, true)
		}
		return repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action, false)
	case publicv2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY:
		state := "rejected"
		if attempt.HadUnknown || detail.GetEffect() != publicv2.EffectState_EFFECT_STATE_NONE {
			state = "unknown"
		}
		if attempt.RetryUsed && hasPriorProof && detail.GetEffect() == publicv2.EffectState_EFFECT_STATE_NONE {
			return repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "rejected", "none", attempt.HadUnknown, true, attempt.LookupProof, attempt.RetainedFence, code, action, true)
		}
		return repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, state, "retry_same_key", state == "unknown", attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action, false)
	case publicv2.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED:
		return repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "unknown", "recovery_needed", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action, false)
	default:
		return repo.UpdateSubmitAttemptOutcome(ctx, subject, sessionID, attempt.AttemptID, "unknown", "none", true, attempt.RetryUsed, attempt.LookupProof, attempt.RetainedFence, code, action, false)
	}
}

func imageDetailEnum(detail string) publicv2.ImageDetail {
	switch detail {
	case "low":
		return publicv2.ImageDetail_IMAGE_DETAIL_LOW
	case "high":
		return publicv2.ImageDetail_IMAGE_DETAIL_HIGH
	default:
		return publicv2.ImageDetail_IMAGE_DETAIL_AUTO
	}
}

func sha256SumHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
