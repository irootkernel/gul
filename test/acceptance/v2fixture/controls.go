package v2fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var _ provider.PublicV2Port = (*Provider)(nil)

// WorkspaceChanged injects a checked activity event through fixture stdin only.
func (p *Provider) WorkspaceChanged(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.run(id)
	if err != nil {
		return err
	}
	p.emit(r, r.run.GetActiveTurn().GetTurnId(), func(event *pb.DurableRunEvent) {
		event.Event = &pb.DurableRunEvent_WorkspaceChanges{WorkspaceChanges: &pb.WorkspaceChanges{
			Paths: []*pb.PathProjection{{Value: &pb.PathProjection_Utf8Path{Utf8Path: "review.txt"}}},
		}}
	})
	return nil
}

// OpenInput supplies generated v2 input to the real engine. The driver cannot
// invoke it through any browser/product route.
func (p *Provider) OpenInput(id string, secret bool) error { return p.OpenCard(id, "input", secret) }

func (p *Provider) OpenCard(id, kind string, secret bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.run(id)
	if err != nil {
		return err
	}
	if r.run.ActiveTurn == nil {
		return invalid()
	}
	card, err := typedCard(kind, secret, r.aggregate.GetPrimaryRun().GetWorkspace().GetAbsolutePath())
	if err != nil {
		return err
	}
	r.run.Stamp.InteractionStateRevision++
	r.run.PendingInteractionCount++
	cardID := fmt.Sprintf("%s-%s-%d", kind, id, r.run.Stamp.InteractionStateRevision)
	card.Summary.InteractionId = cardID
	card.Summary.RunId = id
	card.Summary.Status = pb.InteractionStatus_INTERACTION_STATUS_PENDING
	card.Summary.ControllerKind = pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT
	card.Summary.CreatedAt = timestamppb.Now()
	card.Summary.StateRevision = r.run.Stamp.InteractionStateRevision
	p.emit(r, r.run.ActiveTurn.TurnId, func(e *pb.DurableRunEvent) {
		e.Event = &pb.DurableRunEvent_InteractionOpened{InteractionOpened: &pb.InteractionOpenedEvent{InteractionId: cardID, Kind: card.Summary.Kind}}
	})
	p.addInteractionTimeline(r, card, true)
	card.Stamp = clone(r.run.Stamp)
	r.cards[cardID] = card
	return nil
}

func (p *Provider) SetFault(id, kind string, enabled bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.runs[id]
	if r == nil {
		return missing()
	}
	switch kind {
	case "lookup":
		r.lookupUnavailable = enabled
	case "history":
		r.historyUnavailable = enabled
		if r.run.ActiveTurn != nil {
			p.emit(r, r.run.ActiveTurn.TurnId, func(event *pb.DurableRunEvent) {
				event.Event = &pb.DurableRunEvent_TurnStateChanged{TurnStateChanged: &pb.TurnStateChanged{Current: r.run.ActiveTurn.Status}}
			})
		}
	case "session":
		r.offline = enabled
	case "continuation-required":
		r.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE
		if enabled {
			r.aggregate.RequiredAction = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_CREATE_WRITE_CONTINUATION
		}
		r.aggregate.AggregateRevision++
		r.aggregate.SourceRevision = r.aggregate.AggregateRevision
		p.emit(r, r.run.GetActiveTurn().GetTurnId(), func(event *pb.DurableRunEvent) {
			event.Event = &pb.DurableRunEvent_RunStateChanged{RunStateChanged: &pb.RunStateChanged{Current: r.run.Lifecycle}}
		})
	case "close-rejected":
		if r.closeRejected && !enabled {
			p.emit(r, r.run.GetActiveTurn().GetTurnId(), func(event *pb.DurableRunEvent) {
				event.Event = &pb.DurableRunEvent_RunStateChanged{RunStateChanged: &pb.RunStateChanged{Current: r.run.Lifecycle}}
			})
		}
		r.closeRejected = enabled
	default:
		return invalid()
	}
	close(r.changed)
	r.changed = make(chan struct{})
	return nil
}

type timelineArtifact struct {
	data []byte
	kind pb.ArtifactKind
}

func (a timelineArtifact) ref(id string) *pb.ArtifactRef {
	sum := sha256.Sum256(a.data)
	return &pb.ArtifactRef{ArtifactId: id, Kind: a.kind, Visibility: pb.ArtifactVisibility_ARTIFACT_VISIBILITY_CONTROLLER_ONLY, MediaType: "text/plain; charset=utf-8", ByteLength: uint64(len(a.data)), Sha256: hex.EncodeToString(sum[:])}
}
func (p *Provider) GetArtifact(ctx context.Context, q *pb.GetArtifactRequest) (*pb.GetArtifactResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetArtifact")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	a, ok := r.artifacts[q.ArtifactId]
	if !ok {
		return nil, missing()
	}
	return &pb.GetArtifactResponse{Artifact: a.ref(q.ArtifactId), MaximumChunkSize: 256 << 10}, ctx.Err()
}
func (p *Provider) ReadArtifactChunk(ctx context.Context, q *pb.ReadArtifactChunkRequest) (*pb.ReadArtifactChunkResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ReadArtifactChunk")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	a, ok := r.artifacts[q.ArtifactId]
	if !ok {
		return nil, missing()
	}
	if q.Offset > uint64(len(a.data)) || q.Length == 0 || q.Length > 256<<10 {
		return nil, invalid()
	}
	end := min(q.Offset+uint64(q.Length), uint64(len(a.data)))
	data := append([]byte(nil), a.data[q.Offset:end]...)
	ref := a.ref(q.ArtifactId)
	return &pb.ReadArtifactChunkResponse{ArtifactId: q.ArtifactId, Offset: q.Offset, Length: uint32(len(data)), Data: data, Eof: end == uint64(len(a.data)), TotalByteLength: uint64(len(a.data)), Sha256: ref.Sha256}, ctx.Err()
}

func (p *Provider) AppendPromptArtifact(id, text string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.run(id)
	if err != nil {
		return "", err
	}
	p.addText(r, fmt.Sprintf("artifact-prompt-%d", r.sequence), "", pb.TimelineItemType_TIMELINE_ITEM_TYPE_USER_INPUT_ACCEPTED)
	item := r.items[len(r.items)-1]
	artifactID := "prompt-" + item.Cursor
	a := timelineArtifact{data: []byte(text), kind: pb.ArtifactKind_ARTIFACT_KIND_USER_INPUT}
	r.artifacts[artifactID] = a
	item.Content = &pb.TimelineItem_Artifact{Artifact: a.ref(artifactID)}
	return item.Cursor, nil
}

// AppendHistory creates fixture data, not native execution evidence. It retains
// full oversized originals as generated ArtifactRef content.
func (p *Provider) AppendHistory(id string, turns int, final string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.run(id)
	if err != nil {
		return err
	}
	if turns < 0 || turns > 1000 {
		return invalid()
	}
	for i := 0; i < turns; i++ {
		turn := fmt.Sprintf("history-%d", i)
		prompt := fmt.Sprintf("이전 지시 %d", i)
		if i >= turns-2 {
			prompt = "같은 내용의 별도 지시"
		}
		p.addText(r, turn, prompt, pb.TimelineItemType_TIMELINE_ITEM_TYPE_USER_INPUT_ACCEPTED)
		p.addText(r, turn, fmt.Sprintf("이전 답변 %d", i), pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL)
	}
	if final != "" {
		p.addText(r, "latest", final, pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL)
		if len(final) > 64<<10 {
			a := timelineArtifact{data: []byte(final), kind: pb.ArtifactKind_ARTIFACT_KIND_FINAL_RESPONSE}
			ref := a.ref("oversized-" + id)
			r.artifacts[ref.ArtifactId] = a
			r.items[len(r.items)-1].Content = &pb.TimelineItem_Artifact{Artifact: ref}
		}
	}
	return nil
}

// DefinitiveRefusal injects only a typed, original-operation refusal. It is
// deliberately separate from lost-after-commit controls.
func DefinitiveRefusal(op *pb.OperationRef) error {
	if op == nil {
		return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("operation required"))
	}
	return refusal(op, "RUN_STATE_CONFLICT")
}

// IDs returns opaque fixture Run identities without credentials or content.
func (p *Provider) IDs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := make([]string, 0, len(p.runs))
	for id := range p.runs {
		ids = append(ids, id)
	}
	return ids
}

func (p *Provider) currentWriter(workspaceID string) *pb.WriterState {
	out := &pb.WriterState{WorkspaceId: workspaceID, AuthorityState: pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE, Stamp: &pb.ProjectionStamp{}}
	for _, r := range p.runs {
		if r.run.WorkspaceId == workspaceID && r.run.GetWriterAuthority().GetState() == pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE {
			out.AuthorityState = pb.WriterAuthorityState_WRITER_AUTHORITY_STATE_ACTIVE
			out.OwnerRunId = proto.String(r.run.RunId)
			out.WriterGeneration = 1
			out.StateRevision = r.run.Stamp.WriterStateRevision
			out.Stamp = clone(r.run.Stamp)
			out.EffectiveAccess = pb.EffectiveAccess_EFFECTIVE_ACCESS_WRITE
			out.PolicyVerification = pb.PolicyVerification_POLICY_VERIFICATION_VERIFIED
			out.ExecutionLane = pb.ExecutionLane_EXECUTION_LANE_DEDICATED
			break
		}
	}
	return out
}
