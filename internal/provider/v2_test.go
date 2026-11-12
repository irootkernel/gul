package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider/observation"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestV2PrincipalMatchesFixedH3JCSIdentity(t *testing.T) {
	// Fixed-H3 Namespace::delegation hashes exactly these four JCS members.
	// The expected literal is independent of PrincipalRef and excludes credentials.
	got, err := PrincipalRef("controller-1", "instance-1", "interactive_client", "subject-1")
	if err != nil || got != "sha256:3ccb71b59f80dc0b76d4ac5a08ebbcbac953baf9d0d358e7c6f7630217901fa8" {
		t.Fatal(got, err)
	}
	for _, kind := range []string{"", "operator", "INTERACTIVE_CLIENT"} {
		if _, err := PrincipalRef("controller-1", "instance-1", kind, "subject-1"); err == nil {
			t.Fatal("unsupported principal kind admitted", kind)
		}
	}
	if _, err := PrincipalRef("controller-1", "instance-1", "interactive_client", string([]byte{0xff})); err == nil {
		t.Fatal("invalid UTF8 principal admitted")
	}
}

type v2PagePort struct {
	PublicV2Port
	page     *pb.ListRunTimelineItemsResponse
	requests []*pb.ListRunTimelineItemsRequest
}

func (p *v2PagePort) ListRunTimelineItems(_ context.Context, r *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	p.requests = append(p.requests, proto.Clone(r).(*pb.ListRunTimelineItemsRequest))
	return proto.Clone(p.page).(*pb.ListRunTimelineItemsResponse), nil
}

func TestV2ReaderPreservesOpaquePagingAndAdvertisedByteBudget(t *testing.T) {
	p := &v2PagePort{page: &pb.ListRunTimelineItemsResponse{
		CapturedHeadCursor: "signed:head", NextAfterCursor: proto.String("signed:next"), CompletePage: true,
		Items: []*pb.TimelineItem{{RunId: "run", Cursor: "4", Type: pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL, OccurredAt: timestamppb.Now(), Content: &pb.TimelineItem_InlineText{InlineText: "answer"}}},
	}}
	sealPage(p.page)
	a, err := NewV2(p, nil)
	if err != nil {
		t.Fatal(err)
	}
	page, err := a.Timeline(t.Context(), eventBinding(), "signed:previous")
	if err != nil || page.Next != "signed:next" || page.Head != "signed:head" || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	if p.requests[0].AfterCursor != "signed:previous" || p.requests[0].Direction != pb.TimelineDirection_TIMELINE_DIRECTION_FORWARD {
		t.Fatal(p.requests)
	}
	if _, err = a.LatestTimeline(t.Context(), eventBinding()); err != nil {
		t.Fatal(err)
	}
	if p.requests[1].AfterCursor != "" || p.requests[1].Direction != pb.TimelineDirection_TIMELINE_DIRECTION_LATEST {
		t.Fatal(p.requests)
	}
	a.maxTimelineBytes = uint32(proto.Size(p.page) - 1)
	if _, err := a.Timeline(t.Context(), eventBinding(), "signed:next"); !errors.Is(err, ErrInvalid) {
		t.Fatal("advertised byte bound ignored", err)
	}
}

func TestV2EventsPreserveRefreshMasksAndPrivateContentBoundary(t *testing.T) {
	masks := map[string]observation.Refresh{
		"RunStateChanged":        observation.Run | observation.Writer,
		"TurnStateChanged":       observation.Run | observation.Timeline,
		"FinalResponseAvailable": observation.Run | observation.Timeline | observation.Artifacts,
		"InteractionOpened":      observation.Run | observation.Interaction,
		"InteractionResolved":    observation.Run | observation.Interaction | observation.Timeline,
		"WriterStateChanged":     observation.Run | observation.Writer,
		"RecoveryRequired":       observation.Run | observation.Writer,
		"RuntimeErrorOccurred":   observation.Run,
		"GenerationChanged":      observation.Run | observation.Writer | observation.Interaction | observation.Profile,
		"WorkspaceChanges":       observation.Timeline | observation.Files,
		"CommandStarted":         observation.Timeline, "CommandCompleted": observation.Timeline,
		"UsageReported": 0, "DiagnosticReported": 0, "ReasoningSuppressed": 0,
	}
	base := &pb.DurableRunEvent{Cursor: "4", EventId: "event", OccurredAt: timestamppb.Now(), WorkspaceId: "workspace", RunId: "run", ServerKey: "server", ServerEpoch: 1, Projection: pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, ProjectionVersion: 1, Stamp: &pb.ProjectionStamp{CapturedHeadCursor: "4", RunStateRevision: 4}}
	fields := base.ProtoReflect().Descriptor().Oneofs().ByName("event").Fields()
	if fields.Len() != len(masks) {
		t.Fatal("unclassified v2 event variant")
	}
	for i := 0; i < fields.Len(); i++ {
		e := proto.Clone(base).(*pb.DurableRunEvent)
		switch v := e.ProtoReflect().Mutable(fields.Get(i)).Message().Interface().(type) {
		case *pb.RunStateChanged:
			v.Current = pb.RunLifecycle_RUN_LIFECYCLE_IDLE
		case *pb.TurnStateChanged:
			v.Current = pb.TurnStatus_TURN_STATUS_COMPLETED
			e.TurnId = proto.String("turn")
		case *pb.FinalResponseAvailable:
			v.Response = &pb.FinalResponse{Value: &pb.FinalResponse_InlineUtf8{InlineUtf8: "PRIVATE-CANARY"}}
			e.TurnId = proto.String("turn")
		case *pb.InteractionOpenedEvent:
			v.InteractionId = "interaction"
			v.Kind = pb.InteractionKind_INTERACTION_KIND_USER_INPUT
		case *pb.InteractionResolvedEvent:
			v.InteractionId = "interaction"
			v.Outcome = pb.InteractionOutcome_INTERACTION_OUTCOME_ANSWERED
		case *pb.WriterStateChangedEvent:
			v.Current = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
		case *pb.RuntimeErrorOccurred:
			v.ErrorCode = "ERROR"
			v.SafeMessage = "PRIVATE-CANARY"
		case *pb.GenerationChanged:
			v.RunGeneration = 1
			v.ServerEpoch = 1
		case *pb.DiagnosticReported:
			v.SafeMessage = "PRIVATE-CANARY"
		case *pb.ReasoningSuppressed:
			v.SafeReason = "PRIVATE-CANARY"
		}
		got, err := DecodeV2(&pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_DurableEvent{DurableEvent: e}}, eventBinding())
		if err != nil {
			t.Fatalf("%s: %v", fields.Get(i).Name(), err)
		}
		if want, ok := masks[got.Kind]; !ok || got.Refresh != want {
			t.Fatal(got)
		}
		encoded, _ := json.Marshal(got)
		if strings.Contains(string(encoded), "PRIVATE-CANARY") {
			t.Fatal("private event text leaked")
		}
		if got.Kind != "TurnStateChanged" && got.Kind != "InteractionOpened" && got.PushSignal != nil {
			t.Fatal("non-trigger event produced Push", got.Kind, got.PushSignal)
		}
	}
}

type v2ArtifactPort struct {
	PublicV2Port
	data []byte
	hash string
	mode string
}

func (p *v2ArtifactPort) GetArtifact(_ context.Context, r *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	if p.mode == "missing" {
		return nil, errors.New("source unavailable")
	}
	if r.Controller == nil {
		return nil, ErrInvalid
	}
	return &pb.GetArtifactResponse{Artifact: &pb.ArtifactRef{ArtifactId: r.ArtifactId, Kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, ByteLength: uint64(len(p.data)), Sha256: p.hash}, MaximumChunkSize: 3}, nil
}
func (p *v2ArtifactPort) ReadArtifactChunk(_ context.Context, r *pb.ReadArtifactChunkRequest) (*pb.ReadArtifactChunkResponse, error) {
	if r.Controller == nil || r.Length > 3 {
		return nil, ErrInvalid
	}
	end := min(r.Offset+uint64(r.Length), uint64(len(p.data)))
	data := append([]byte(nil), p.data[r.Offset:end]...)
	if p.mode == "corrupt" {
		data[0] ^= 1
	}
	return &pb.ReadArtifactChunkResponse{ArtifactId: r.ArtifactId, Offset: r.Offset, Length: uint32(len(data)), Data: data, Eof: p.mode == "truncated" || end == uint64(len(p.data)), TotalByteLength: uint64(len(p.data)), Sha256: p.hash}, nil
}
func TestV2OriginalChecksCompleteChunksAndReportsMissingSource(t *testing.T) {
	data := []byte("complete UTF8 answer 한글")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	for _, mode := range []string{"valid", "missing", "corrupt", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			p := &v2ArtifactPort{data: data, hash: hash, mode: mode}
			a, err := NewV2(p, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := a.ReadOriginal(t.Context(), eventBinding(), Artifact{ID: "artifact", SHA256: hash, Length: uint64(len(data)), Kind: int32(pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE), Visibility: int32(pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY)})
			if mode == "valid" {
				if err != nil || string(got) != string(data) {
					t.Fatal(string(got), err)
				}
			} else if err == nil || got != nil {
				t.Fatal("missing/corrupt source presented as content", got, err)
			}
		})
	}
}

type v2WriterPort struct {
	PublicV2Port
	writer *pb.WriterState
	err    error
}

func (p *v2WriterPort) GetWorkspaceWriterStatus(_ context.Context, r *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	if p.err != nil {
		return nil, p.err
	}
	if r.GetWorkspace().GetAbsolutePath() == "" || r.GetWorkspace().GetExpectedWorkspaceId() == "" {
		return nil, ErrInvalid
	}
	return &pb.GetWorkspaceWriterStatusResponse{Writer: p.writer}, nil
}

func TestV2WriterStatusAndResolveOperationRef(t *testing.T) {
	if len(RequiredT2MethodsV2()) != len(RequiredT1MethodsV2())+len(RequiredOperatorMethodsV2()) {
		t.Fatal("unexpected RequiredT2MethodsV2 count")
	}
	opRef := ResolveInteractionOperationRef("sha256:abc", "ws-1", "run-1", "key-1", 3)
	if opRef.GetOperationKind() != pb.OperationKind_OPERATION_KIND_RESOLVE_INTERACTION ||
		opRef.GetIdempotencyKey() != "key-1" ||
		opRef.GetCallerScope().GetRunId() != "run-1" ||
		opRef.GetCallerScope().GetWorkspaceId() != "ws-1" ||
		opRef.GetCallerScope().GetControllerGeneration() != 3 {
		t.Fatal("unexpected ResolveInteractionOperationRef", opRef)
	}
	owner := "run"
	validWriter := &pb.WriterState{
		WorkspaceId:        "workspace",
		AuthorityState:     pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE,
		OwnerRunId:         &owner,
		WriterGeneration:   2,
		EffectiveAccess:    pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE,
		PolicyVerification: pb.PolicyVerification_POLICY_VERIFICATION_VERIFIED,
		StateRevision:      5,
		Stamp: &pb.ProjectionStamp{
			CapturedHeadCursor:       "4",
			RunStateRevision:         4,
			WriterStateRevision:      5,
			InteractionStateRevision: 1,
		},
	}
	a, err := NewV2(&v2WriterPort{writer: validWriter}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := a.WriterStatus(t.Context(), eventBinding())
	if err != nil || ws.WorkspaceID != "workspace" || ws.OwnerRunID != "run" || ws.StateRevision != 5 || !ws.PolicyVerified {
		t.Fatal("valid WriterStatus rejected", ws, err)
	}
	badRev := proto.Clone(validWriter).(*pb.WriterState)
	badRev.StateRevision = 99
	aBad, _ := NewV2(&v2WriterPort{writer: badRev}, nil)
	if _, err := aBad.WriterStatus(t.Context(), eventBinding()); !errors.Is(err, ErrInvalid) {
		t.Fatal("mismatched writer stamp revision admitted", err)
	}

	// Fixed-H3 src/gateway_projection_v2.rs:622-663 ownerless_writer_state shape:
	// authority NONE, owner_run_id None, effective_access UNKNOWN, policy UNVERIFIED,
	// empty captured_head_cursor, run_state_revision 0, interaction_state_revision 0,
	// independent writer_state_revision == authority_revision.
	for _, writerRev := range []uint64{0, 7} {
		ownerless := &pb.WriterState{
			WorkspaceId:        "workspace",
			AuthorityState:     pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE,
			WriterGeneration:   writerRev,
			EffectiveAccess:    pb.EffectiveAccess_EFFECTIVE_ACCESS_UNKNOWN,
			PolicyVerification: pb.PolicyVerification_POLICY_VERIFICATION_UNVERIFIED,
			StateRevision:      writerRev,
			Stamp: &pb.ProjectionStamp{
				CapturedHeadCursor:       "",
				RunStateRevision:         0,
				WriterStateRevision:      writerRev,
				InteractionStateRevision: 0,
			},
		}
		aOwnerless, err := NewV2(&v2WriterPort{writer: ownerless}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := aOwnerless.WriterStatus(t.Context(), eventBinding())
		if err != nil || got.WorkspaceID != "workspace" || got.OwnerRunID != "" ||
			got.AuthorityState != pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE.String() ||
			got.EffectiveAccess != pb.EffectiveAccess_EFFECTIVE_ACCESS_UNKNOWN.String() ||
			got.PolicyVerified || got.StateRevision != writerRev || got.Stamp.Writer != writerRev ||
			got.Stamp.Run != 0 || got.Stamp.Head != "" {
			t.Fatalf("H3 ownerless writer state rejected or invented authority (rev=%d): %+v err=%v", writerRev, got, err)
		}
	}

	// Malformed ownerless shapes and malformed owned shapes must still refuse.
	ownerlessWithOwner := &pb.WriterState{
		WorkspaceId:        "workspace",
		AuthorityState:     pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE,
		OwnerRunId:         &owner,
		EffectiveAccess:    pb.EffectiveAccess_EFFECTIVE_ACCESS_UNKNOWN,
		PolicyVerification: pb.PolicyVerification_POLICY_VERIFICATION_UNVERIFIED,
		StateRevision:      2,
		Stamp:              &pb.ProjectionStamp{WriterStateRevision: 2},
	}
	aBadOwnerless, _ := NewV2(&v2WriterPort{writer: ownerlessWithOwner}, nil)
	if _, err := aBadOwnerless.WriterStatus(t.Context(), eventBinding()); !errors.Is(err, ErrInvalid) {
		t.Fatal("ownerless writer state with owner_run_id admitted", err)
	}
	activeWithoutOwner := proto.Clone(validWriter).(*pb.WriterState)
	activeWithoutOwner.OwnerRunId = nil
	aBadActive, _ := NewV2(&v2WriterPort{writer: activeWithoutOwner}, nil)
	if _, err := aBadActive.WriterStatus(t.Context(), eventBinding()); !errors.Is(err, ErrInvalid) {
		t.Fatal("active writer state without owner_run_id admitted", err)
	}
}
