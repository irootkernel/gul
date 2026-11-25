package v2fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type runState struct {
	run                *pb.RunProjection
	aggregate          *pb.OrchestratedSessionProjection
	items              []*pb.TimelineItem
	events             []*pb.DurableRunEvent
	cards              map[string]*pb.ControllerInteraction
	artifacts          map[string]timelineArtifact
	changed            chan struct{}
	sequence           uint64
	observationTimes   []time.Time
	historyUnavailable bool
	lookupUnavailable  bool
	closeRejected      bool
	offline            bool
}
type Stats struct {
	Calls        map[string]int `json:"calls"`
	Streams      int            `json:"streams"`
	PeakStreams  int            `json:"peak_streams"`
	Starts       int            `json:"starts"`
	Submits      int            `json:"submits"`
	WriteSubmits int            `json:"write_submits"`
	Resolves     int            `json:"resolves"`
	Closes       int            `json:"closes"`
	StreamRuns   map[string]int `json:"stream_runs"`
	WatchStarts  map[string]int `json:"watch_starts"`
	StartModel   string         `json:"start_model"`
	StartEffort  string         `json:"start_effort"`
}
type Provider struct {
	mu                     sync.Mutex
	workspace, carrierRoot string
	runs                   map[string]*runState
	starts                 map[string]*pb.StartRunResponse
	submits                map[string]*pb.SubmitTurnAccepted
	operations             map[string]*pb.AcceptedOperation
	inputs                 map[string]string
	lost                   map[string]bool
	stats                  Stats
}

func NewProvider(workspace, home string) *Provider {
	return &Provider{workspace: workspace, carrierRoot: filepath.Join(home, ".dolgorae", "controller-carriers"),
		runs: map[string]*runState{}, starts: map[string]*pb.StartRunResponse{}, submits: map[string]*pb.SubmitTurnAccepted{},
		operations: map[string]*pb.AcceptedOperation{}, inputs: map[string]string{}, lost: map[string]bool{},
		stats: Stats{Calls: map[string]int{}, StreamRuns: map[string]int{}, WatchStarts: map[string]int{}}}
}
func (p *Provider) Ready(ctx context.Context) error { return ctx.Err() }
func unavailable() error {
	return connect.NewError(connect.CodeUnavailable, errors.New("fixture unavailable"))
}
func missing() error {
	return connect.NewError(connect.CodeNotFound, errors.New("fixture item not found"))
}
func invalid() error {
	return connect.NewError(connect.CodeInvalidArgument, errors.New("fixture request rejected"))
}
func (p *Provider) count(method string) { p.stats.Calls[method]++ }
func opKey(op *pb.OperationRef) string {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(op)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func inputHash(q proto.Message) string {
	b, _ := proto.MarshalOptions{Deterministic: true}.Marshal(q)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
func (p *Provider) run(id string) (*runState, error) {
	r := p.runs[id]
	if r == nil {
		return nil, missing()
	}
	if r.offline {
		return nil, unavailable()
	}
	return r, nil
}
func (p *Provider) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.stats
	out.Calls = map[string]int{}
	for k, v := range p.stats.Calls {
		out.Calls[k] = v
	}
	out.StreamRuns = map[string]int{}
	for k, v := range p.stats.StreamRuns {
		out.StreamRuns[k] = v
	}
	out.WatchStarts = map[string]int{}
	for k, v := range p.stats.WatchStarts {
		out.WatchStarts[k] = v
	}
	return out
}
func (p *Provider) LoseNext(method string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lost[method] = true
}
func (p *Provider) lose(method string) bool {
	if !p.lost[method] {
		return false
	}
	delete(p.lost, method)
	return true
}

func (p *Provider) carrier(ref *pb.ControllerCarrierRef) (*pb.ControllerProjection, error) {
	if ref == nil || ref.ExpectedControllerGeneration != 1 {
		return nil, invalid()
	}
	relative, err := filepath.Rel(p.carrierRoot, ref.AbsoluteFilePath)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return nil, invalid()
	}
	info, err := os.Lstat(ref.AbsoluteFilePath)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return nil, invalid()
	}
	body, err := os.ReadFile(ref.AbsoluteFilePath)
	if err != nil || len(body) > 4096 {
		return nil, invalid()
	}
	defer clear(body)
	var credential struct {
		ControllerID string `json:"controller_id"`
		InstanceID   string `json:"instance_id"`
		SubjectID    string `json:"subject_id"`
		Launch       *struct {
			UseCase string `json:"use_case"`
			Policy  string `json:"specialist_policy_name"`
		} `json:"orchestration_launch"`
	}
	if json.Unmarshal(body, &credential) != nil || credential.ControllerID != ref.ExpectedControllerId || credential.InstanceID == "" || credential.SubjectID == "" ||
		credential.Launch == nil || credential.Launch.UseCase != "dolgorae_orchestrated_session" || credential.Launch.Policy != "fixture" {
		return nil, invalid()
	}
	return &pb.ControllerProjection{ControllerId: credential.ControllerID, InstanceId: credential.InstanceID, SubjectId: proto.String(credential.SubjectID), Generation: 1, Kind: pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT}, nil
}
func (p *Provider) receipt(op *pb.OperationRef, q proto.Message, runID, turnID, interactionID string) {
	subjects := &pb.SubjectIdentities{RunId: proto.String(runID)}
	if turnID != "" {
		subjects.TurnId = proto.String(turnID)
	}
	if interactionID != "" {
		subjects.InteractionId = proto.String(interactionID)
	}
	p.operations[opKey(op)] = &pb.AcceptedOperation{CurrentOutcome: pb.OperationOutcome_OPERATION_OUTCOME_UNKNOWN, Receipt: &pb.OperationReceipt{
		Operation: clone(op), ReceiptId: "fixture-" + op.IdempotencyKey, AcceptedInputDigest: inputHash(q), Subjects: subjects, Effect: pb.EffectState_EFFECT_STATE_ACCEPTED}}
}
func (p *Provider) emit(r *runState, turnID string, fill func(*pb.DurableRunEvent)) {
	r.sequence++
	cursor := strconv.FormatUint(r.sequence, 10)
	r.run.EventCursor = cursor
	r.run.Stamp.CapturedHeadCursor = cursor
	r.run.StateRevision = r.sequence
	r.run.Stamp.RunStateRevision = r.sequence
	e := &pb.DurableRunEvent{Cursor: cursor, EventId: r.run.RunId + "-" + cursor, RunId: r.run.RunId, WorkspaceId: r.run.WorkspaceId, OccurredAt: timestamppb.Now(), ServerKey: "fixture", ServerEpoch: 1, Projection: pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, ProjectionVersion: 1, Stamp: clone(r.run.Stamp)}
	if turnID != "" {
		e.TurnId = proto.String(turnID)
	}
	fill(e)
	r.events = append(r.events, e)
	close(r.changed)
	r.changed = make(chan struct{})
}
func (p *Provider) addText(r *runState, turnID, text string, kind pb.TimelineItemType) {
	p.emit(r, turnID, func(e *pb.DurableRunEvent) {
		if kind == pb.TimelineItemType_TIMELINE_ITEM_TYPE_ASSISTANT_RESPONSE_FINAL {
			e.Event = &pb.DurableRunEvent_FinalResponseAvailable{FinalResponseAvailable: &pb.FinalResponseAvailable{Response: &pb.FinalResponse{Value: &pb.FinalResponse_InlineUtf8{InlineUtf8: text}}}}
		} else {
			e.Event = &pb.DurableRunEvent_TurnStateChanged{TurnStateChanged: &pb.TurnStateChanged{Current: pb.TurnStatus_TURN_STATUS_RUNNING}}
		}
	})
	r.items = append(r.items, &pb.TimelineItem{Cursor: r.run.EventCursor, RunId: r.run.RunId, TurnId: turnID, Type: kind, OccurredAt: timestamppb.Now(), Content: &pb.TimelineItem_InlineText{InlineText: text}})
}
func (p *Provider) addInteractionTimeline(r *runState, card *pb.ControllerInteraction, opened bool) {
	kind := pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_RESOLVED
	status := pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_RESOLVED
	if opened {
		kind = pb.TimelineItemType_TIMELINE_ITEM_TYPE_INTERACTION_OPENED
		status = pb.TimelineItemStatus_TIMELINE_ITEM_STATUS_OPENED
	}
	r.items = append(r.items, &pb.TimelineItem{Cursor: r.run.EventCursor, RunId: r.run.RunId, TurnId: r.run.GetActiveTurn().GetTurnId(), Type: kind, OccurredAt: clone(r.events[len(r.events)-1].OccurredAt), InteractionId: proto.String(card.Summary.InteractionId), Status: status.Enum(), InteractionKind: card.Summary.Kind.Enum(), InteractionStatus: card.Summary.Status.Enum(), InteractionSafeTitle: proto.String(card.Summary.SafeTitle)})
}

func (p *Provider) GetCapabilities(ctx context.Context, _ *pb.GetCapabilitiesRequest) (*pb.GetCapabilitiesResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetCapabilities")
	return capabilities(), ctx.Err()
}
func (p *Provider) workspaceID(path string) string {
	switch path {
	case p.workspace:
		return "fixture-workspace"
	case filepath.Join(p.workspace, "secondary"):
		return "fixture-workspace-secondary"
	default:
		return ""
	}
}

func (p *Provider) InspectWorkspace(ctx context.Context, q *pb.InspectWorkspaceRequest) (*pb.InspectWorkspaceResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("InspectWorkspace")
	id := p.workspaceID(q.AbsolutePath)
	if id == "" || q.ExpectedWorkspaceId != nil && *q.ExpectedWorkspaceId != id {
		return nil, invalid()
	}
	return &pb.InspectWorkspaceResponse{WorkspaceId: id, CanonicalPath: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: q.AbsolutePath}}, Status: pb.WorkspaceInspectionStatus_WORKSPACE_INSPECTION_STATUS_COMPATIBLE}, ctx.Err()
}
func fixtureProfile() *pb.ProfileProjection {
	return &pb.ProfileProjection{Name: "fixture", RuntimeVersion: proto.String("0.172.0"), ServerKey: "fixture", ServerEpoch: proto.Uint64(1), Compatibility: pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE, Models: []*pb.ModelCapability{
		{ModelId: "fixture-model", IsDefault: true, SupportedEfforts: []string{"low", "medium", "high"}},
		{ModelId: "fixture-alternate", SupportedEfforts: []string{"high"}},
	}, SupportedExecutionLanes: []pb.ExecutionLane{pb.ExecutionLane_EXECUTION_LANE_DEDICATED}}
}
func (p *Provider) ListProfiles(ctx context.Context, _ *pb.ListProfilesRequest) (*pb.ListProfilesResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ListProfiles")
	return &pb.ListProfilesResponse{Context: capabilities().Context, Items: []*pb.ProfileProjection{fixtureProfile()}}, ctx.Err()
}
func (p *Provider) GetProfile(ctx context.Context, q *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetProfile")
	if q.ProfileName != "fixture" {
		return nil, missing()
	}
	return &pb.GetProfileResponse{Context: capabilities().Context, Profile: fixtureProfile()}, ctx.Err()
}
func (p *Provider) ValidateProvisioning(ctx context.Context, q *pb.ValidateProvisioningRequest) (*pb.ValidateProvisioningResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ValidateProvisioning")
	ws := q.GetInput().GetWorkspace()
	if id := p.workspaceID(ws.GetAbsolutePath()); id == "" || id != ws.GetExpectedWorkspaceId() {
		return nil, invalid()
	}
	return &pb.ValidateProvisioningResponse{Context: capabilities().Context, Captured: clone(q.Input)}, ctx.Err()
}
func (p *Provider) ListRuns(ctx context.Context, _ *pb.ListRunsRequest) (*pb.ListRunsResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ListRuns")
	out := &pb.ListRunsResponse{}
	for _, r := range p.runs {
		out.Items = append(out.Items, clone(r.run))
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].RunId < out.Items[j].RunId })
	return out, ctx.Err()
}
func (p *Provider) GetRun(ctx context.Context, q *pb.GetRunRequest) (*pb.GetRunResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetRun")
	if r := p.runs[q.GetRun().GetRunId()]; r != nil {
		r.observationTimes = append(r.observationTimes, time.Now())
	}
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	return &pb.GetRunResponse{Run: clone(r.run)}, ctx.Err()
}
func (p *Provider) LookupOperation(ctx context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("LookupOperation")
	if _, err := p.carrier(q.Controller); err != nil {
		return nil, err
	}
	if receipt := p.operations[opKey(q.Operation)]; receipt != nil {
		if r := p.runs[receipt.Receipt.Subjects.GetRunId()]; r != nil && r.lookupUnavailable {
			return nil, unavailable()
		}
		return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Accepted{Accepted: clone(receipt)}}, ctx.Err()
	}
	return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{Operation: clone(q.Operation), CompleteAuthoritativeLookup: true, RetainedNamespaceFence: "fixture-fence"}}}, ctx.Err()
}
func (p *Provider) VerifyController(ctx context.Context, q *pb.VerifyControllerRequest) (*pb.VerifyControllerResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("VerifyController")
	c, err := p.carrier(q.Controller)
	if err != nil {
		return nil, err
	}
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	if c.ControllerId != r.run.Controller.ControllerId {
		return nil, invalid()
	}
	return &pb.VerifyControllerResponse{RunId: r.run.RunId, Controller: c, VerifiedAt: timestamppb.Now()}, ctx.Err()
}
func (p *Provider) GetOrchestratedSession(ctx context.Context, q *pb.GetOrchestratedSessionRequest) (*pb.GetOrchestratedSessionResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetOrchestratedSession")
	r, err := p.run(q.GetRootRun().GetRunId())
	if err != nil {
		return nil, err
	}
	out := clone(r.aggregate)
	out.AggregateRevision = r.run.StateRevision
	out.SourceRevision = r.run.StateRevision
	out.CapturedAt = timestamppb.Now()
	out.PendingApprovalCount = uint64(r.run.PendingInteractionCount)
	return &pb.GetOrchestratedSessionResponse{Session: out}, ctx.Err()
}
func (p *Provider) GetWorkspaceWriterStatus(ctx context.Context, q *pb.GetWorkspaceWriterStatusRequest) (*pb.GetWorkspaceWriterStatusResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("GetWorkspaceWriterStatus")
	return &pb.GetWorkspaceWriterStatusResponse{Writer: p.currentWriter(q.GetWorkspace().GetExpectedWorkspaceId())}, ctx.Err()
}
func (p *Provider) ListRunTimelineItems(ctx context.Context, q *pb.ListRunTimelineItemsRequest) (*pb.ListRunTimelineItemsResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("ListRunTimelineItems")
	r, err := p.run(q.GetRun().GetRunId())
	if err != nil {
		return nil, err
	}
	if r.historyUnavailable {
		return nil, unavailable()
	}
	start := 0
	if q.AfterCursor != "" {
		if strings.HasPrefix(q.AfterCursor, "fixture-page:") {
			var n int
			if _, err := fmt.Sscanf(q.AfterCursor, "fixture-page:%d", &n); err != nil || n < 0 || n > len(r.items) {
				return nil, invalid()
			}
			start = n
		} else {
			after, err := strconv.ParseUint(q.AfterCursor, 10, 64)
			if err != nil {
				return nil, invalid()
			}
			start = len(r.items)
			for i, item := range r.items {
				cursor, _ := strconv.ParseUint(item.Cursor, 10, 64)
				if cursor > after {
					start = i
					break
				}
			}
		}
	}
	limit := int(q.Limit)
	if limit < 1 || limit > 100 {
		limit = 100
	}
	if q.Direction == pb.TimelineDirection_TIMELINE_DIRECTION_LATEST && q.AfterCursor == "" {
		start = max(0, len(r.items)-limit)
	}
	out := &pb.ListRunTimelineItemsResponse{CapturedHeadCursor: r.run.EventCursor, Stamp: clone(r.run.Stamp), CompletePage: true}
	end := min(start+limit, len(r.items))
	for _, item := range r.items[start:end] {
		out.Items = append(out.Items, clone(item))
	}
	if end < len(r.items) {
		out.NextAfterCursor = proto.String(fmt.Sprintf("fixture-page:%d", end))
	}
	budget := q.MaximumEncodedBytes
	if budget == 0 {
		budget = 4 << 20
	}
	for {
		for out.EncodedByteLength != uint32(proto.Size(out)) {
			out.EncodedByteLength = uint32(proto.Size(out))
		}
		if out.EncodedByteLength <= budget {
			break
		}
		if len(out.Items) <= 1 {
			return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("fixture item exceeds requested budget"))
		}
		if q.Direction == pb.TimelineDirection_TIMELINE_DIRECTION_LATEST && q.AfterCursor == "" {
			out.Items = out.Items[1:]
		} else {
			end--
			out.Items = out.Items[:len(out.Items)-1]
			out.NextAfterCursor = proto.String(fmt.Sprintf("fixture-page:%d", end))
		}
	}
	return out, ctx.Err()
}

type stream struct {
	p      *Provider
	id     string
	cursor uint64
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
	read   sync.Mutex
}

func (p *Provider) WatchRunEvents(ctx context.Context, q *pb.WatchRunEventsRequest) (provider.EventStreamV2, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count("WatchRunEvents")
	if _, err := p.run(q.GetRun().GetRunId()); err != nil {
		return nil, err
	}
	cursor, err := strconv.ParseUint(q.AfterCursor, 10, 64)
	if q.AfterCursor == "" {
		cursor = 0
		err = nil
	}
	if err != nil {
		return nil, invalid()
	}
	child, cancel := context.WithCancel(ctx)
	p.stats.Streams++
	p.stats.PeakStreams = max(p.stats.PeakStreams, p.stats.Streams)
	p.stats.StreamRuns[q.Run.RunId]++
	p.stats.WatchStarts[q.Run.RunId]++
	return &stream{p: p, id: q.Run.RunId, cursor: cursor, ctx: child, cancel: cancel}, nil
}
func (s *stream) Close() error {
	s.once.Do(func() {
		s.cancel()
		s.read.Lock()
		defer s.read.Unlock()
		s.p.mu.Lock()
		s.p.stats.Streams--
		s.p.stats.StreamRuns[s.id]--
		s.p.mu.Unlock()
	})
	return nil
}
func (s *stream) Receive() (*pb.RunEventEnvelope, error) {
	s.read.Lock()
	defer s.read.Unlock()
	for {
		if s.ctx.Err() != nil {
			return nil, io.EOF
		}
		s.p.mu.Lock()
		r, err := s.p.run(s.id)
		if err != nil {
			s.p.mu.Unlock()
			return nil, err
		}
		for _, e := range r.events {
			n, _ := strconv.ParseUint(e.Cursor, 10, 64)
			if n > s.cursor {
				s.cursor = n
				out := clone(e)
				s.p.mu.Unlock()
				return &pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_DurableEvent{DurableEvent: out}}, nil
			}
		}
		changed := r.changed
		head := r.run.EventCursor
		life := r.run.Lifecycle
		s.p.mu.Unlock()
		timer := time.NewTimer(time.Second)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return nil, io.EOF
		case <-changed:
			timer.Stop()
		case <-timer.C:
			return &pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_Heartbeat{Heartbeat: &pb.RunEventHeartbeat{RunId: s.id, DurableHeadCursor: head, Lifecycle: life, EmittedAt: timestamppb.Now()}}}, nil
		}
	}
}
