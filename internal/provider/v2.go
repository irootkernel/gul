package provider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/push"
	"google.golang.org/protobuf/proto"
)

type EventStreamV2 interface {
	Receive() (*publicv2.RunEventEnvelope, error)
	Close() error
}

type PublicV2Port interface {
	GetCapabilities(ctx context.Context, request *publicv2.GetCapabilitiesRequest) (*publicv2.GetCapabilitiesResponse, error)
	InspectWorkspace(ctx context.Context, request *publicv2.InspectWorkspaceRequest) (*publicv2.InspectWorkspaceResponse, error)
	ListProfiles(ctx context.Context, request *publicv2.ListProfilesRequest) (*publicv2.ListProfilesResponse, error)
	GetProfile(ctx context.Context, request *publicv2.GetProfileRequest) (*publicv2.GetProfileResponse, error)
	ValidateProvisioning(ctx context.Context, request *publicv2.ValidateProvisioningRequest) (*publicv2.ValidateProvisioningResponse, error)
	StartRun(ctx context.Context, request *publicv2.StartRunRequest) (*publicv2.StartRunResponse, error)
	ListRuns(ctx context.Context, request *publicv2.ListRunsRequest) (*publicv2.ListRunsResponse, error)
	GetRun(ctx context.Context, request *publicv2.GetRunRequest) (*publicv2.GetRunResponse, error)
	SubmitTurn(ctx context.Context, request *publicv2.SubmitTurnRequest) (*publicv2.SubmitTurnAccepted, error)
	LookupOperation(ctx context.Context, request *publicv2.LookupOperationRequest) (*publicv2.LookupOperationResponse, error)
	WatchRunEvents(ctx context.Context, request *publicv2.WatchRunEventsRequest) (EventStreamV2, error)
	ListRunTimelineItems(ctx context.Context, request *publicv2.ListRunTimelineItemsRequest) (*publicv2.ListRunTimelineItemsResponse, error)
	ListPendingInteractions(ctx context.Context, request *publicv2.ListPendingInteractionsRequest) (*publicv2.ListPendingInteractionsResponse, error)
	GetControllerInteraction(ctx context.Context, request *publicv2.GetControllerInteractionRequest) (*publicv2.GetControllerInteractionResponse, error)
	ResolveInteraction(ctx context.Context, request *publicv2.ResolveInteractionRequest) (*publicv2.ResolveInteractionResponse, error)
	InterruptTurn(ctx context.Context, request *publicv2.InterruptTurnRequest) (*publicv2.RunMutationResponse, error)
	CloseRun(ctx context.Context, request *publicv2.CloseRunRequest) (*publicv2.RunMutationResponse, error)
	RecoverRun(ctx context.Context, request *publicv2.RecoverRunRequest) (*publicv2.RunMutationResponse, error)
	ReconcileRun(ctx context.Context, request *publicv2.ReconcileRunRequest) (*publicv2.RunMutationResponse, error)
	GetWorkspaceWriterStatus(ctx context.Context, request *publicv2.GetWorkspaceWriterStatusRequest) (*publicv2.GetWorkspaceWriterStatusResponse, error)
	GetOrchestratedSession(ctx context.Context, request *publicv2.GetOrchestratedSessionRequest) (*publicv2.GetOrchestratedSessionResponse, error)
	GetArtifact(ctx context.Context, request *publicv2.GetArtifactRequest) (*publicv2.GetArtifactResponse, error)
	ReadArtifactChunk(ctx context.Context, request *publicv2.ReadArtifactChunkRequest) (*publicv2.ReadArtifactChunkResponse, error)
	VerifyController(ctx context.Context, request *publicv2.VerifyControllerRequest) (*publicv2.VerifyControllerResponse, error)
}

// StartReconciliationV2 is an optional public-v2 capability. A status lookup
// remains available independently of this state-changing operation.
type StartReconciliationV2 interface {
	SupportsStartReconciliation() bool
	ReconcileStartOperation(context.Context, *publicv2.ReconcileStartOperationRequest) (*publicv2.LookupOperationResponse, error)
}

func RequiredReadMethodsV2() []string {
	return []string{
		"RuntimeService.GetCapabilities",
		"RunService.GetRun",
		"ObservationService.WatchRunEvents",
		"ObservationService.ListRunTimelineItems",
		"InteractionService.ListPendingInteractions",
		"OrchestrationService.GetOrchestratedSession",
		"ArtifactService.GetArtifact",
		"ArtifactService.ReadArtifactChunk",
	}
}

func RequiredT1MethodsV2() []string {
	return []string{
		"RuntimeService.GetCapabilities",
		"RuntimeService.InspectWorkspace",
		"RuntimeService.ListProfiles",
		"RuntimeService.GetProfile",
		"ProvisioningService.ValidateProvisioning",
		"RunService.StartRun",
		"RunService.ListRuns",
		"RunService.GetRun",
		"RunService.SubmitTurn",
		"OperationService.LookupOperation",
		"ObservationService.WatchRunEvents",
		"ObservationService.ListRunTimelineItems",
		"InteractionService.ListPendingInteractions",
		"OrchestrationService.GetOrchestratedSession",
		"ArtifactService.GetArtifact",
		"ArtifactService.ReadArtifactChunk",
		"ControllerService.VerifyController",
	}
}

func RequiredOperatorMethodsV2() []string {
	return []string{
		"InteractionService.GetControllerInteraction",
		"InteractionService.ResolveInteraction",
		"RunService.InterruptTurn",
		"RunService.CloseRun",
		"RunService.RecoverRun",
		"RunService.ReconcileRun",
		"WriterService.GetWorkspaceWriterStatus",
	}
}

func RequiredT2MethodsV2() []string {
	return append(RequiredT1MethodsV2(), RequiredOperatorMethodsV2()...)
}

func ValidateCapabilitiesV2(caps *publicv2.GetCapabilitiesResponse, required ...string) error {
	var adm Admission
	if len(required) == 0 {
		required = RequiredReadMethodsV2()
	}
	if err := adm.Negotiate(caps, required...); err != nil {
		return fmt.Errorf("%w: %v", ErrIncompatible, err)
	}
	return nil
}

// PrincipalRef computes the exact fixed-H3 Namespace::delegation principal_ref
// ("sha256:" + hex(SHA256(JCS({"controller_id": ..., "instance_id": ..., "kind": "interactive_client", "subject_id": ...}))))
// excluding capability and generation.
func PrincipalRef(controllerID, instanceID, kind, subjectID string) (string, error) {
	if controllerID == "" || instanceID == "" || kind != "interactive_client" || subjectID == "" ||
		!utf8.ValidString(controllerID) || !utf8.ValidString(instanceID) || !utf8.ValidString(subjectID) {
		return "", fmt.Errorf("%w: invalid principal identity", ErrIncompatible)
	}
	var buf bytes.Buffer
	buf.WriteString(`{"controller_id":`)
	writeJCSString(&buf, controllerID)
	buf.WriteString(`,"instance_id":`)
	writeJCSString(&buf, instanceID)
	buf.WriteString(`,"kind":`)
	writeJCSString(&buf, kind)
	buf.WriteString(`,"subject_id":`)
	writeJCSString(&buf, subjectID)
	buf.WriteByte('}')
	sum := sha256.Sum256(buf.Bytes())
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func writeJCSString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 {
				fmt.Fprintf(b, `\u%04x`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
}

func StartRunOperationRef(principalRef, workspaceID, idempotencyKey string, generation uint64) *publicv2.OperationRef {
	return &publicv2.OperationRef{
		CallerScope: &publicv2.CallerScope{
			ControllerKind:       publicv2.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT,
			PrincipalRef:         principalRef,
			ControllerGeneration: generation,
			WorkspaceId:          workspaceID,
			Aggregate:            &publicv2.CallerScope_ProvisioningScope{ProvisioningScope: "run-start"},
		},
		OperationKind:  publicv2.OperationKind_OPERATION_KIND_START_RUN,
		IdempotencyKey: idempotencyKey,
	}
}

func SubmitTurnOperationRef(principalRef, workspaceID, runID, idempotencyKey string, generation uint64) *publicv2.OperationRef {
	return &publicv2.OperationRef{
		CallerScope: &publicv2.CallerScope{
			ControllerKind:       publicv2.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT,
			PrincipalRef:         principalRef,
			ControllerGeneration: generation,
			WorkspaceId:          workspaceID,
			Aggregate:            &publicv2.CallerScope_RunId{RunId: runID},
		},
		OperationKind:  publicv2.OperationKind_OPERATION_KIND_SUBMIT_TURN,
		IdempotencyKey: idempotencyKey,
	}
}

func ResolveInteractionOperationRef(principalRef, workspaceID, runID, idempotencyKey string, generation uint64) *publicv2.OperationRef {
	return &publicv2.OperationRef{
		CallerScope: &publicv2.CallerScope{
			ControllerKind:       publicv2.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT,
			PrincipalRef:         principalRef,
			ControllerGeneration: generation,
			WorkspaceId:          workspaceID,
			Aggregate:            &publicv2.CallerScope_RunId{RunId: runID},
		},
		OperationKind:  publicv2.OperationKind_OPERATION_KIND_RESOLVE_INTERACTION,
		IdempotencyKey: idempotencyKey,
	}
}

type WriterStatusV2 struct {
	WorkspaceID                        string
	OwnerRunID                         string
	AuthorityState                     string
	WriterGeneration                   uint64
	StateRevision                      uint64
	EffectiveAccess                    string
	PolicyVerified                     bool
	ExecutionLane                      string
	Reconciliation                     string
	BackgroundBlocked, RecoveryBlocked bool
	Stamp                              observation.Stamp
}

func ValidateWriterStateV2(w *publicv2.WriterState, expectedWorkspaceID string) (WriterStatusV2, error) {
	if w == nil || !known(w.ProtoReflect()) || w.WorkspaceId == "" ||
		(expectedWorkspaceID != "" && w.WorkspaceId != expectedWorkspaceID) ||
		w.AuthorityState == 0 || w.Stamp == nil ||
		w.StateRevision != w.Stamp.WriterStateRevision {
		return WriterStatusV2{}, ErrInvalid
	}
	stamp := observation.Stamp{
		Head:        observation.Cursor(w.Stamp.CapturedHeadCursor),
		Run:         w.Stamp.RunStateRevision,
		Writer:      w.Stamp.WriterStateRevision,
		Interaction: w.Stamp.InteractionStateRevision,
	}
	if w.AuthorityState == publicv2.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE {
		if w.OwnerRunId != nil || w.Stamp.CapturedHeadCursor != "" || w.Stamp.RunStateRevision != 0 || w.Stamp.InteractionStateRevision != 0 {
			return WriterStatusV2{}, ErrInvalid
		}
	} else {
		if w.GetOwnerRunId() == "" || w.StateRevision == 0 || w.WriterGeneration == 0 || !stamp.Valid() {
			return WriterStatusV2{}, ErrInvalid
		}
	}
	return WriterStatusV2{
		WorkspaceID:       w.WorkspaceId,
		OwnerRunID:        w.GetOwnerRunId(),
		AuthorityState:    w.AuthorityState.String(),
		WriterGeneration:  w.WriterGeneration,
		StateRevision:     w.StateRevision,
		EffectiveAccess:   w.EffectiveAccess.String(),
		PolicyVerified:    w.AuthorityState == publicv2.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE && w.PolicyVerification == publicv2.PolicyVerification_POLICY_VERIFICATION_VERIFIED,
		ExecutionLane:     w.ExecutionLane.String(),
		Reconciliation:    w.ReconciliationAction.String(),
		BackgroundBlocked: w.GetBackgroundExecutionBlocker() != "",
		RecoveryBlocked:   w.GetRecoveryBlocker() != "",
		Stamp:             stamp,
	}, nil
}

type V2Adapter struct {
	Port             PublicV2Port
	maxTimelineBytes uint32
	maxChunkBytes    uint32
}

func NewV2(port PublicV2Port, caps *publicv2.GetCapabilitiesResponse) (*V2Adapter, error) {
	if port == nil {
		return nil, ErrInvalid
	}
	maxPage := uint32(MaximumPage)
	maxChunk := uint32(256 << 10)
	if caps != nil {
		if err := ValidateCapabilitiesV2(caps, RequiredReadMethodsV2()...); err != nil {
			return nil, err
		}
		if b := caps.GetBounds().GetTimelinePageBytes(); b > 0 && b < maxPage {
			maxPage = b
		}
		if c := caps.GetArtifacts().GetMaximumChunkSize(); c > 0 && c < maxChunk {
			maxChunk = c
		}
	}
	return &V2Adapter{Port: port, maxTimelineBytes: maxPage, maxChunkBytes: maxChunk}, nil
}

func refV2(b Bound) *publicv2.RunRef {
	return &publicv2.RunRef{
		RunId: b.Binding.RunID,
		Workspace: &publicv2.WorkspaceRef{
			AbsolutePath:        b.Workspace.CanonicalRoot,
			ExpectedWorkspaceId: b.Workspace.ProviderID,
		},
	}
}

func carrierV2(b Bound) *publicv2.ControllerCarrierRef {
	return &publicv2.ControllerCarrierRef{
		AbsoluteFilePath:             b.Carrier.AbsolutePath,
		ExpectedControllerId:         b.Carrier.ControllerID,
		ExpectedControllerGeneration: b.Carrier.Generation,
	}
}

func ProjectionFromRunV2(r *publicv2.RunProjection, b Bound) (Snapshot, error) {
	if r == nil || !known(r.ProtoReflect()) {
		return Snapshot{}, ErrInvalid
	}
	stamp := observation.Stamp{
		Head:        observation.Cursor(r.GetStamp().GetCapturedHeadCursor()),
		Run:         r.GetStamp().GetRunStateRevision(),
		Writer:      r.GetStamp().GetWriterStateRevision(),
		Interaction: r.GetStamp().GetInteractionStateRevision(),
	}
	if (b.Binding.RunID != "" && r.RunId != b.Binding.RunID) ||
		(b.Workspace.ProviderID != "" && r.WorkspaceId != b.Workspace.ProviderID) ||
		r.RunId == "" || r.WorkspaceId == "" || r.Lifecycle == 0 || !stamp.Valid() ||
		r.StateRevision != stamp.Run || r.EventCursor != string(stamp.Head) ||
		r.Controller == nil ||
		(b.Carrier.ControllerID != "" && r.Controller.ControllerId != b.Carrier.ControllerID) ||
		(b.Carrier.Generation != 0 && r.Controller.Generation != b.Carrier.Generation) ||
		r.ControlMode != publicv2.ControlMode_CONTROL_MODE_DIRECT_INTERACTIVE ||
		r.Configuration == nil || r.Configuration.Parent != nil {
		return Snapshot{}, ErrInvalid
	}
	mode := "unknown"
	reqAccess := "unknown"
	switch r.RequestedMode {
	case publicv2.CreationMode_CREATION_MODE_WRITABLE:
		mode = "can_edit"
		reqAccess = "writable"
	case publicv2.CreationMode_CREATION_MODE_READ_ONLY:
		mode = "read_only"
		reqAccess = "read_only"
	}
	access := "unverified"
	policy := r.GetEffectivePolicy()
	verified := policy.GetVerification() == publicv2.PolicyVerification_POLICY_VERIFICATION_VERIFIED
	if r.GetWriterAuthority().GetState() == publicv2.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE {
		access = "writer_verified"
		if verified && policy.GetAccess() == publicv2.EffectiveAccess_EFFECTIVE_ACCESS_WRITE {
			access = "write"
		} else if verified && policy.GetAccess() == publicv2.EffectiveAccess_EFFECTIVE_ACCESS_READ {
			access = "writer_read_only"
		}
	} else if policy.GetAccess() == publicv2.EffectiveAccess_EFFECTIVE_ACCESS_WRITE {
		access = "write_policy_unverified"
		if verified {
			access = "write_policy_verified"
		}
	} else if policy.GetAccess() == publicv2.EffectiveAccess_EFFECTIVE_ACCESS_READ {
		access = "read_only_unverified"
		if verified {
			access = "read_only"
		}
	}
	closed := r.Lifecycle == publicv2.RunLifecycle_RUN_LIFECYCLE_CLOSED
	attention := r.Lifecycle == publicv2.RunLifecycle_RUN_LIFECYCLE_RECONCILIATION_REQUIRED ||
		r.Lifecycle == publicv2.RunLifecycle_RUN_LIFECYCLE_START_FAILED ||
		r.Lifecycle == publicv2.RunLifecycle_RUN_LIFECYCLE_OUTCOME_UNKNOWN ||
		r.GetRecovery().GetState() == publicv2.RecoveryState_RECOVERY_STATE_REQUIRED ||
		r.GetRecovery().GetState() == publicv2.RecoveryState_RECOVERY_STATE_RECONCILIATION_REQUIRED ||
		r.GetRecovery().GetState() == publicv2.RecoveryState_RECOVERY_STATE_OUTCOME_UNKNOWN
	return Snapshot{
		Lifecycle:            r.Lifecycle.String(),
		Mode:                 mode,
		RequestedAccess:      reqAccess,
		EffectiveAccess:      access,
		Attention:            attention,
		Head:                 r.EventCursor,
		Revision:             r.StateRevision,
		Pending:              r.PendingInteractionCount,
		Active:               r.ActiveTurn != nil,
		Closed:               closed,
		TurnID:               r.GetActiveTurn().GetTurnId(),
		ThreadGeneration:     r.GetThread().GetThreadGeneration(),
		ControllerID:         r.GetController().GetControllerId(),
		ControllerGeneration: r.GetController().GetGeneration(),
		RecordCompatibility:  r.RecordCompatibility.String(),
		At:                   time.Now().UTC(),
	}, nil
}

func (p *V2Adapter) Snapshot(ctx context.Context, b Bound) (Snapshot, error) {
	v, err := p.Port.GetRun(ctx, &publicv2.GetRunRequest{Run: refV2(b)})
	if err != nil {
		return Snapshot{}, err
	}
	if v == nil || v.Run == nil || !known(v.ProtoReflect()) {
		return Snapshot{}, ErrInvalid
	}
	return ProjectionFromRunV2(v.Run, b)
}

func (p *V2Adapter) WriterStatus(ctx context.Context, b Bound) (WriterStatusV2, error) {
	v, err := p.Port.GetWorkspaceWriterStatus(ctx, &publicv2.GetWorkspaceWriterStatusRequest{
		Workspace: &publicv2.WorkspaceRef{
			AbsolutePath:        b.Workspace.CanonicalRoot,
			ExpectedWorkspaceId: b.Workspace.ProviderID,
		},
	})
	if err != nil {
		return WriterStatusV2{}, err
	}
	if v == nil || v.Writer == nil || !known(v.ProtoReflect()) {
		return WriterStatusV2{}, ErrInvalid
	}
	return ValidateWriterStateV2(v.Writer, b.Workspace.ProviderID)
}

func (p *V2Adapter) Timeline(ctx context.Context, b Bound, after string) (Timeline, error) {
	return p.timelinePage(ctx, b, after, publicv2.TimelineDirection_TIMELINE_DIRECTION_FORWARD)
}

// LatestTimeline paints recent conversation before independent forward backfill.
func (p *V2Adapter) LatestTimeline(ctx context.Context, b Bound) (Timeline, error) {
	return p.timelinePage(ctx, b, "", publicv2.TimelineDirection_TIMELINE_DIRECTION_LATEST)
}

func (p *V2Adapter) timelinePage(ctx context.Context, b Bound, after string, direction publicv2.TimelineDirection) (Timeline, error) {
	if len(after) > 2048 || !utf8.ValidString(after) {
		return Timeline{}, ErrInvalid
	}
	maxBytes := p.maxTimelineBytes
	if maxBytes == 0 || maxBytes > MaximumPage {
		maxBytes = MaximumPage
	}
	page, err := p.Port.ListRunTimelineItems(ctx, &publicv2.ListRunTimelineItemsRequest{
		Run:                 refV2(b),
		Controller:          carrierV2(b),
		AfterCursor:         after,
		Limit:               100,
		TimelineVersion:     1,
		Direction:           direction,
		MaximumEncodedBytes: maxBytes,
	})
	if err != nil {
		return Timeline{}, err
	}
	if err := ValidateTimelineV2(page, b.Binding.RunID, after); err != nil {
		return Timeline{}, err
	}
	if uint32(proto.Size(page)) > maxBytes {
		return Timeline{}, ErrInvalid
	}
	out := Timeline{Head: page.CapturedHeadCursor}
	if page.NextAfterCursor != nil {
		out.Next = *page.NextAfterCursor
	}
	// Timeline v1 item sequence is numeric; the independent page token is opaque.
	lastCursor := uint64(0)
	for _, e := range page.Items {
		cNum, err := strconv.ParseUint(e.Cursor, 10, 64)
		if err != nil || cNum <= lastCursor {
			return Timeline{}, ErrInvalid
		}
		lastCursor = cNum
		if e.Type == publicv2.TimelineItemType_TIMELINE_ITEM_TYPE_TURN_TERMINAL {
			status := ""
			switch e.GetStatus() {
			case publicv2.TimelineItemStatus_TIMELINE_ITEM_STATUS_COMPLETED:
				status = "completed"
			case publicv2.TimelineItemStatus_TIMELINE_ITEM_STATUS_FAILED:
				status = "failed"
			case publicv2.TimelineItemStatus_TIMELINE_ITEM_STATUS_INTERRUPTED:
				status = "interrupted"
			}
			if status != "" && e.TurnId != "" {
				out.Terminals = append(out.Terminals, TurnTerminal{TurnID: e.TurnId, Status: status, Cursor: e.Cursor})
			}
		}
		if e.Type != publicv2.TimelineItemType_TIMELINE_ITEM_TYPE_USER_INPUT_ACCEPTED &&
			e.Type != publicv2.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL {
			continue
		}
		i := Item{Cursor: e.Cursor, TurnID: e.TurnId, Kind: "user", At: e.OccurredAt.AsTime()}
		if e.Type == publicv2.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL {
			i.Kind = "assistant"
		}
		switch c := e.Content.(type) {
		case *publicv2.TimelineItem_InlineText:
			if len(c.InlineText) > MaximumInline {
				if out.InlineOriginals == nil {
					out.InlineOriginals = make(map[string]string)
				}
				out.InlineOriginals[e.Cursor] = c.InlineText
				sum := sha256.Sum256([]byte(c.InlineText))
				i.Artifact = &Artifact{
					ID:        e.Cursor,
					SHA256:    hex.EncodeToString(sum[:]),
					MediaType: "text/plain; charset=utf-8",
					Length:    uint64(len(c.InlineText)),
				}
			} else {
				i.Text = c.InlineText
			}
		case *publicv2.TimelineItem_Artifact:
			a := c.Artifact
			i.Artifact = &Artifact{
				ID:         a.ArtifactId,
				SHA256:     a.Sha256,
				MediaType:  a.MediaType,
				Length:     a.ByteLength,
				Kind:       int32(a.Kind),
				Visibility: int32(a.Visibility),
			}
		}
		out.Items = append(out.Items, i)
	}
	out.HighestCursor = strconv.FormatUint(lastCursor, 10)
	return out, nil
}

func (p *V2Adapter) Cards(ctx context.Context, b Bound) ([]Card, error) {
	cards, _, err := p.pendingCards(ctx, b)
	return cards, err
}

func (p *V2Adapter) pendingCards(ctx context.Context, b Bound) ([]Card, *publicv2.ProjectionStamp, error) {
	v, err := p.Port.ListPendingInteractions(ctx, &publicv2.ListPendingInteractionsRequest{Run: refV2(b)})
	if err != nil {
		return nil, nil, err
	}
	if v == nil || !known(v.ProtoReflect()) || len(v.Items) > 256 {
		return nil, nil, ErrInvalid
	}
	out := []Card{}
	seen := map[string]bool{}
	for _, c := range v.Items {
		if c == nil || c.RunId != b.Binding.RunID || c.InteractionId == "" || len(c.InteractionId) > 256 ||
			seen[c.InteractionId] || c.Kind == 0 || c.Status != publicv2.InteractionStatus_INTERACTION_STATUS_PENDING {
			return nil, nil, ErrInvalid
		}
		seen[c.InteractionId] = true
		out = append(out, Card{ID: c.InteractionId, Kind: c.Kind.String(), Protected: c.ContainsProtectedInput})
	}
	return out, v.Stamp, nil
}

func (p *V2Adapter) Aggregate(ctx context.Context, b Bound) (bool, uint32, error) {
	s, err := p.AggregateState(ctx, b)
	return s.Active, s.Pending, err
}

func (p *V2Adapter) AggregateState(ctx context.Context, b Bound) (AggregateState, error) {
	v, err := p.Port.GetOrchestratedSession(ctx, &publicv2.GetOrchestratedSessionRequest{RootRun: refV2(b), Controller: carrierV2(b)})
	if err != nil {
		return AggregateState{}, err
	}
	if v == nil || v.Session == nil || !known(v.ProtoReflect()) {
		return AggregateState{}, ErrInvalid
	}
	s := v.Session
	if (b.Binding.ProviderSessionID != "" && s.SessionId != b.Binding.ProviderSessionID) ||
		s.SessionId == "" || s.GetPrimaryRun().GetRunId() != b.Binding.RunID ||
		s.AggregateRevision == 0 || s.Lifecycle == 0 || s.PendingApprovalCount > 256 {
		return AggregateState{}, ErrInvalid
	}
	active := s.NonterminalSpawnCount > 0 || s.AcceptedUnfinishedTaskCount > 0 || s.UnknownOutcomeTaskCount > 0
	closing := s.CloseProgress == publicv2.SessionCloseProgress_SESSION_CLOSE_PROGRESS_SETTLING ||
		s.Lifecycle == publicv2.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_COMPLETING ||
		s.Lifecycle == publicv2.OrchestratedSessionLifecycle_ORCHESTRATED_SESSION_LIFECYCLE_ABORTING ||
		(s.CloseIntent != publicv2.SessionCloseIntent_SESSION_CLOSE_INTENT_UNSPECIFIED &&
			s.CloseIntent != publicv2.SessionCloseIntent_SESSION_CLOSE_INTENT_NONE &&
			s.CloseProgress != publicv2.SessionCloseProgress_SESSION_CLOSE_PROGRESS_COMPLETED &&
			s.CloseProgress != publicv2.SessionCloseProgress_SESSION_CLOSE_PROGRESS_ABORTED)
	return AggregateState{
		ProgressSignature:      closeProgressSignature(s),
		Active:                 active,
		Pending:                uint32(s.PendingApprovalCount),
		Attention:              s.CloseProgress == publicv2.SessionCloseProgress_SESSION_CLOSE_PROGRESS_RECOVERY_REQUIRED || s.CloseProgress == publicv2.SessionCloseProgress_SESSION_CLOSE_PROGRESS_OUTCOME_UNKNOWN,
		Closing:                closing,
		CloseProgress:          s.CloseProgress.String(),
		CloseOperationID:       s.GetCloseOperationId(),
		RequiredAction:         s.RequiredAction.String(),
		RecoveryClassification: s.RecoveryClassification.String(),
	}, nil
}

func (p *V2Adapter) Watch(ctx context.Context, b Bound, after string) (Stream, error) {
	if !observation.Cursor(after).Valid() {
		return nil, ErrInvalid
	}
	r := &publicv2.WatchRunEventsRequest{
		Run:               refV2(b),
		AfterCursor:       after,
		Projection:        publicv2.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL,
		ProjectionVersion: 1,
	}
	s, err := p.Port.WatchRunEvents(ctx, r)
	if err != nil && projectionUnsupportedV2(err) {
		r.Projection = publicv2.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
		s, err = p.Port.WatchRunEvents(ctx, r)
	}
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrInvalid
	}
	out := &streamV2{raw: s, bound: b, ctx: ctx, first: true, projection: r.Projection}
	if r.Projection == publicv2.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL {
		out.fallback = func() (EventStreamV2, error) {
			fallback := proto.Clone(r).(*publicv2.WatchRunEventsRequest)
			fallback.Projection = publicv2.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
			return p.Port.WatchRunEvents(ctx, fallback)
		}
	}
	return out, nil
}

func projectionUnsupportedV2(err error) bool {
	var rpc *connect.Error
	if !errors.As(err, &rpc) || len(rpc.Details()) != 1 {
		return false
	}
	for _, d := range rpc.Details() {
		v, e := d.Value()
		if e != nil {
			return false
		}
		if detail, ok := v.(*publicv2.DolgoraeErrorDetail); ok {
			return known(detail.ProtoReflect()) && detail.DetailVersion == 2 &&
				detail.Action == publicv2.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_CAPABILITIES &&
				detail.DolgoraeErrorCode == "PROJECTION_PROFILE_UNSUPPORTED"
		}
	}
	return false
}

type streamV2 struct {
	mu            sync.Mutex
	raw           EventStreamV2
	bound         Bound
	ctx           context.Context
	first, closed bool
	fallback      func() (EventStreamV2, error)
	projection    publicv2.ProjectionProfile
}

func (s *streamV2) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	raw := s.raw
	s.mu.Unlock()
	return raw.Close()
}

func (s *streamV2) Receive() (Event, error) {
	s.mu.Lock()
	raw, closed := s.raw, s.closed
	s.mu.Unlock()
	if closed {
		return Event{}, context.Canceled
	}
	v, err := raw.Receive()
	first := s.first
	s.first = false
	if err != nil && first && s.ctx.Err() == nil && s.fallback != nil && projectionUnsupportedV2(err) {
		_ = raw.Close()
		fresh, openErr := s.fallback()
		if openErr != nil {
			return Event{}, openErr
		}
		if fresh == nil {
			return Event{}, ErrInvalid
		}
		s.mu.Lock()
		closed = s.closed
		if !closed {
			s.raw = fresh
			s.projection = publicv2.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
		}
		s.mu.Unlock()
		if closed {
			_ = fresh.Close()
			return Event{}, context.Canceled
		}
		v, err = fresh.Receive()
	}
	if err != nil {
		return Event{}, err
	}
	decoded, err := DecodeV2(v, s.bound)
	if err != nil {
		return Event{}, err
	}
	s.mu.Lock()
	projection := s.projection
	s.mu.Unlock()
	if durable := v.GetDurableEvent(); durable != nil && durable.Projection != projection {
		return Event{}, ErrInvalid
	}
	switch projection {
	case publicv2.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL:
		decoded.ActivitySource = "operational"
	case publicv2.ProjectionProfile_PROJECTION_PROFILE_MINIMAL:
		decoded.ActivitySource = "minimal"
	}
	return decoded, nil
}

func (p *V2Adapter) ReadOriginal(ctx context.Context, b Bound, a Artifact) ([]byte, error) {
	if a.ID == "" || a.Length > MaximumOriginal || len(a.SHA256) != 64 || a.SHA256 != strings.ToLower(a.SHA256) {
		return nil, ErrInvalid
	}
	if _, err := hex.DecodeString(a.SHA256); err != nil {
		return nil, ErrInvalid
	}
	if a.Kind == 0 {
		after := ""
		direction := publicv2.TimelineDirection_TIMELINE_DIRECTION_LATEST
		seen := map[string]bool{}
		maxBytes := min(p.maxTimelineBytes, uint32(MaximumPage))
		if maxBytes == 0 {
			maxBytes = MaximumPage
		}
		for {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			page, err := p.Port.ListRunTimelineItems(ctx, &publicv2.ListRunTimelineItemsRequest{
				Run: refV2(b), Controller: carrierV2(b), AfterCursor: after,
				Limit: 100, TimelineVersion: 1, Direction: direction, MaximumEncodedBytes: maxBytes,
			})
			if err != nil {
				return nil, err
			}
			if err := ValidateTimelineV2(page, b.Binding.RunID, after); err != nil || uint32(proto.Size(page)) > maxBytes {
				return nil, ErrInvalid
			}
			for _, item := range page.Items {
				if item.Cursor != a.ID {
					continue
				}
				inline, ok := item.Content.(*publicv2.TimelineItem_InlineText)
				if !ok {
					return nil, ErrInvalid
				}
				data := []byte(inline.InlineText)
				sum := sha256.Sum256(data)
				if uint64(len(data)) != a.Length || hex.EncodeToString(sum[:]) != a.SHA256 {
					clear(data)
					return nil, ErrInvalid
				}
				return data, nil
			}
			if direction == publicv2.TimelineDirection_TIMELINE_DIRECTION_LATEST {
				direction, after = publicv2.TimelineDirection_TIMELINE_DIRECTION_FORWARD, "0"
				continue
			}
			next := page.GetNextAfterCursor()
			if next == "" || seen[next] {
				return nil, ErrInvalid
			}
			seen[next] = true
			after = next
		}
	}
	var ctrl *publicv2.ControllerCarrierRef
	if publicv2.ArtifactVisibility(a.Visibility) == publicv2.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY {
		ctrl = carrierV2(b)
	}
	meta, err := p.Port.GetArtifact(ctx, &publicv2.GetArtifactRequest{
		Run:        refV2(b),
		ArtifactId: a.ID,
		Controller: ctrl,
	})
	if err != nil {
		return nil, err
	}
	if meta == nil || meta.Artifact == nil || !known(meta.ProtoReflect()) ||
		meta.Artifact.ArtifactId != a.ID || int32(meta.Artifact.Kind) != a.Kind ||
		int32(meta.Artifact.Visibility) != a.Visibility || meta.Artifact.ByteLength != a.Length ||
		meta.Artifact.Sha256 != a.SHA256 || (a.MediaType != "" && meta.Artifact.MediaType != a.MediaType) || meta.MaximumChunkSize == 0 {
		return nil, ErrInvalid
	}
	chunkSize := meta.MaximumChunkSize
	if p.maxChunkBytes > 0 && chunkSize > p.maxChunkBytes {
		chunkSize = p.maxChunkBytes
	}
	out := make([]byte, 0, a.Length)
	for offset := uint64(0); offset < a.Length; {
		want := uint32(min(uint64(chunkSize), a.Length-offset))
		chunk, err := p.Port.ReadArtifactChunk(ctx, &publicv2.ReadArtifactChunkRequest{
			Run:        refV2(b),
			ArtifactId: a.ID,
			Offset:     offset,
			Length:     want,
			Controller: ctrl,
		})
		if err != nil {
			clear(out)
			return nil, err
		}
		if chunk == nil || !known(chunk.ProtoReflect()) || chunk.ArtifactId != a.ID ||
			chunk.Offset != offset || len(chunk.Data) == 0 || uint32(len(chunk.Data)) != chunk.Length ||
			chunk.Length > want || chunk.TotalByteLength != a.Length || chunk.Sha256 != a.SHA256 {
			clear(out)
			return nil, ErrInvalid
		}
		out = append(out, chunk.Data...)
		offset += uint64(len(chunk.Data))
		if chunk.Eof && offset != a.Length {
			clear(out)
			return nil, ErrInvalid
		}
	}
	sum := sha256.Sum256(out)
	if uint64(len(out)) != a.Length || hex.EncodeToString(sum[:]) != a.SHA256 || !utf8.Valid(out) {
		clear(out)
		return nil, ErrInvalid
	}
	return out, nil
}

func decodeInvalidationV2(message *publicv2.RunEventEnvelope, b observation.Binding) (observation.Envelope, error) {
	bad := func() (observation.Envelope, error) { return observation.Envelope{}, observation.ErrInvalid }
	if message == nil || !b.Valid() || proto.Size(message) > 8*1024*1024 || !known(message.ProtoReflect()) {
		return bad()
	}
	switch item := message.Item.(type) {
	case *publicv2.RunEventEnvelope_DurableEvent:
		e := item.DurableEvent
		if e == nil || e.RunId != b.RunID || e.WorkspaceId != b.WorkspaceID || e.EventId == "" || len(e.EventId) > 256 ||
			len(e.GetTurnId()) > 256 || e.ServerKey == "" || e.ServerEpoch == 0 ||
			(e.Projection != publicv2.ProjectionProfile_PROJECTION_PROFILE_MINIMAL && e.Projection != publicv2.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL) ||
			e.ProjectionVersion != 1 || e.OccurredAt == nil || !e.OccurredAt.IsValid() || e.Stamp == nil {
			return bad()
		}
		if e.Projection == publicv2.ProjectionProfile_PROJECTION_PROFILE_MINIMAL {
			switch e.Event.(type) {
			case *publicv2.DurableRunEvent_RunStateChanged, *publicv2.DurableRunEvent_TurnStateChanged,
				*publicv2.DurableRunEvent_FinalResponseAvailable, *publicv2.DurableRunEvent_InteractionOpened,
				*publicv2.DurableRunEvent_InteractionResolved, *publicv2.DurableRunEvent_RuntimeErrorOccurred,
				*publicv2.DurableRunEvent_WriterStateChanged, *publicv2.DurableRunEvent_RecoveryRequired:
			default:
				return bad()
			}
		}
		stamp := observation.Stamp{
			Head:        observation.Cursor(e.Stamp.CapturedHeadCursor),
			Run:         e.Stamp.RunStateRevision,
			Writer:      e.Stamp.WriterStateRevision,
			Interaction: e.Stamp.InteractionStateRevision,
		}
		if !stamp.Valid() || string(stamp.Head) != e.Cursor {
			return bad()
		}
		result := &observation.Event{
			Cursor:      observation.Cursor(e.Cursor),
			ID:          e.EventId,
			RunID:       e.RunId,
			WorkspaceID: e.WorkspaceId,
			Stamp:       stamp,
			At:          e.OccurredAt.AsTime(),
			Replay:      e.Replay,
		}
		switch v := e.Event.(type) {
		case *publicv2.DurableRunEvent_RunStateChanged:
			if v.RunStateChanged == nil || v.RunStateChanged.Current == 0 {
				return bad()
			}
			result.Kind = "RunStateChanged"
			result.Refresh = observation.Run | observation.Writer
		case *publicv2.DurableRunEvent_TurnStateChanged:
			if v.TurnStateChanged == nil || v.TurnStateChanged.Current == 0 || e.GetTurnId() == "" {
				return bad()
			}
			result.Kind = "TurnStateChanged"
			result.Refresh = observation.Run | observation.Timeline
		case *publicv2.DurableRunEvent_FinalResponseAvailable:
			if v.FinalResponseAvailable == nil || e.GetTurnId() == "" || v.FinalResponseAvailable.GetResponse().GetValue() == nil {
				return bad()
			}
			result.Kind = "FinalResponseAvailable"
			result.Refresh = observation.Run | observation.Timeline | observation.Artifacts
		case *publicv2.DurableRunEvent_InteractionOpened:
			if v.InteractionOpened == nil || v.InteractionOpened.InteractionId == "" || v.InteractionOpened.Kind == 0 {
				return bad()
			}
			result.Kind = "InteractionOpened"
			result.Refresh = observation.Run | observation.Interaction
			result.Priority = true
		case *publicv2.DurableRunEvent_InteractionResolved:
			if v.InteractionResolved == nil || v.InteractionResolved.InteractionId == "" || v.InteractionResolved.Outcome == 0 {
				return bad()
			}
			result.Kind = "InteractionResolved"
			result.Refresh = observation.Run | observation.Interaction | observation.Timeline
		case *publicv2.DurableRunEvent_WriterStateChanged:
			if v.WriterStateChanged == nil || v.WriterStateChanged.Current == 0 {
				return bad()
			}
			result.Kind = "WriterStateChanged"
			result.Refresh = observation.Run | observation.Writer
		case *publicv2.DurableRunEvent_RecoveryRequired:
			if v.RecoveryRequired == nil {
				return bad()
			}
			result.Kind = "RecoveryRequired"
			result.Refresh = observation.Run | observation.Writer
			result.Priority = true
		case *publicv2.DurableRunEvent_RuntimeErrorOccurred:
			if v.RuntimeErrorOccurred == nil || v.RuntimeErrorOccurred.ErrorCode == "" {
				return bad()
			}
			result.Kind = "RuntimeErrorOccurred"
			result.Refresh = observation.Run
		case *publicv2.DurableRunEvent_GenerationChanged:
			if v.GenerationChanged == nil || v.GenerationChanged.RunGeneration == 0 || v.GenerationChanged.ServerEpoch == 0 {
				return bad()
			}
			result.Kind = "GenerationChanged"
			result.Refresh = observation.Run | observation.Writer | observation.Interaction | observation.Profile
		case *publicv2.DurableRunEvent_WorkspaceChanges:
			if v.WorkspaceChanges == nil {
				return bad()
			}
			result.Kind = "WorkspaceChanges"
			result.Refresh = observation.Timeline | observation.Files
		case *publicv2.DurableRunEvent_CommandStarted:
			if v.CommandStarted == nil {
				return bad()
			}
			result.Kind = "CommandStarted"
			result.Refresh = observation.Timeline
		case *publicv2.DurableRunEvent_CommandCompleted:
			if v.CommandCompleted == nil {
				return bad()
			}
			result.Kind = "CommandCompleted"
			result.Refresh = observation.Timeline
		case *publicv2.DurableRunEvent_UsageReported:
			if v.UsageReported == nil {
				return bad()
			}
			result.Kind = "UsageReported"
		case *publicv2.DurableRunEvent_DiagnosticReported:
			if v.DiagnosticReported == nil {
				return bad()
			}
			result.Kind = "DiagnosticReported"
		case *publicv2.DurableRunEvent_ReasoningSuppressed:
			if v.ReasoningSuppressed == nil {
				return bad()
			}
			result.Kind = "ReasoningSuppressed"
		default:
			return bad()
		}
		return observation.Envelope{Event: result}, nil
	case *publicv2.RunEventEnvelope_Heartbeat:
		h := item.Heartbeat
		if h == nil || h.RunId != b.RunID || !observation.Cursor(h.DurableHeadCursor).Valid() || h.Lifecycle == 0 || h.EmittedAt == nil || !h.EmittedAt.IsValid() {
			return bad()
		}
		return observation.Envelope{RunID: h.RunId, Head: observation.Cursor(h.DurableHeadCursor), Heartbeat: h.EmittedAt.AsTime()}, nil
	case *publicv2.RunEventEnvelope_StreamEnd:
		end := item.StreamEnd
		if end == nil || end.RunId != b.RunID || !observation.Cursor(end.DurableHeadCursor).Valid() {
			return bad()
		}
		reason := ""
		switch end.Reason {
		case publicv2.StreamEndReason_STREAM_END_REASON_RUN_TERMINAL:
			reason = "terminal"
		case publicv2.StreamEndReason_STREAM_END_REASON_SERVER_SHUTDOWN:
			reason = "shutdown"
		default:
			return bad()
		}
		return observation.Envelope{RunID: end.RunId, Head: observation.Cursor(end.DurableHeadCursor), End: reason}, nil
	default:
		return bad()
	}
}

func DecodeV2(message *publicv2.RunEventEnvelope, b Bound) (Event, error) {
	binding := observation.Binding{
		SubjectID:    b.Binding.SubjectID,
		SessionID:    b.Binding.ID,
		ProviderID:   "dolgorae",
		RunID:        b.Binding.RunID,
		WorkspaceID:  b.Workspace.ProviderID,
		AbsoluteRoot: b.Workspace.CanonicalRoot,
	}
	validated, err := decodeInvalidationV2(message, binding)
	if err != nil {
		return Event{}, ErrInvalid
	}
	if validated.Event == nil {
		return Event{Head: string(validated.Head), Heartbeat: !validated.Heartbeat.IsZero(), End: validated.End}, nil
	}
	e := message.GetDurableEvent()
	out := Event{Cursor: e.Cursor, Head: e.Cursor, Kind: validated.Event.Kind, Refresh: validated.Event.Refresh}
	a := Activity{Cursor: e.Cursor, TurnID: e.GetTurnId(), Kind: out.Kind, At: e.OccurredAt.AsTime()}
	switch v := e.Event.(type) {
	case *publicv2.DurableRunEvent_CommandStarted:
		a.Command, err = safeCommand(v.CommandStarted.GetSafeCommand())
		if err != nil {
			return Event{}, err
		}
	case *publicv2.DurableRunEvent_CommandCompleted:
		a.Command, err = safeCommand(v.CommandCompleted.GetSafeCommand())
		if err != nil {
			return Event{}, err
		}
		a.ExitStatus = v.CommandCompleted.ExitStatus
	case *publicv2.DurableRunEvent_WorkspaceChanges:
		if len(v.WorkspaceChanges.Paths) > 1000 {
			return Event{}, ErrInvalid
		}
		pathBytes := 0
		for _, p := range v.WorkspaceChanges.Paths {
			value := p.GetUtf8Path()
			if !utf8.ValidString(value) || len(value) > 4096 || strings.ContainsAny(value, "\\\x00") ||
				path.IsAbs(value) || value == "" || path.Clean(value) != value || value == ".." || strings.HasPrefix(value, "../") {
				continue
			}
			private := false
			for _, part := range strings.Split(value, "/") {
				if strings.EqualFold(part, ".dolgorae") || strings.EqualFold(part, ".git") {
					private = true
				}
			}
			if !private {
				a.PathCount++
				encoded, _ := json.Marshal(value)
				if pathBytes+len(encoded)+1 <= 16<<10 {
					a.Paths = append(a.Paths, value)
					pathBytes += len(encoded) + 1
				}
			}
		}
	case *publicv2.DurableRunEvent_UsageReported:
		a.InputTokens = v.UsageReported.InputTokens
		a.OutputTokens = v.UsageReported.OutputTokens
	case *publicv2.DurableRunEvent_TurnStateChanged:
		// Only known typed states cross the safe activity boundary. Unknown
		// future values remain invalid rather than implying a terminal Turn.
		status := v.TurnStateChanged.Current
		if _, ok := publicv2.TurnStatus_name[int32(status)]; !ok {
			return Event{}, ErrInvalid
		}
		a.TurnStatus = status.String()
		kind := ""
		switch status {
		case publicv2.TurnStatus_TURN_STATUS_COMPLETED:
			kind = "done"
		case publicv2.TurnStatus_TURN_STATUS_FAILED:
			kind = "failed"
		}
		if kind != "" {
			out.PushSignal = &push.Signal{Source: "turn", ID: e.GetTurnId(), Kind: kind, Cursor: e.Cursor, CursorDomain: "watch"}
		}
	case *publicv2.DurableRunEvent_InteractionOpened:
		if PushInteractionKind(v.InteractionOpened.Kind.String()) {
			out.PushSignal = &push.Signal{Source: "interaction", ID: v.InteractionOpened.InteractionId, Kind: "approval", Cursor: e.Cursor, CursorDomain: "watch"}
		}
		return out, nil
	case *publicv2.DurableRunEvent_RuntimeErrorOccurred:
		a.Code = "RUNTIME_ERROR"
	case *publicv2.DurableRunEvent_ReasoningSuppressed:
		a.ReasoningCount = 1
	default:
		return out, nil
	}
	out.Activity = &a
	return out, nil
}
