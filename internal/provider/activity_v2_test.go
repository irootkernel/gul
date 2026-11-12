package provider

import (
	"connectrpc.com/connect"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// These fixtures use the pinned generated operational-v2 oneof and exercise the
// same wire decoder as WatchRunEvents. They are constructed, not runtime proof.
func TestV2SafeActivityWireFixtures(t *testing.T) {
	status := int32(0)
	base := &pb.DurableRunEvent{Cursor: "4", EventId: "event", OccurredAt: timestamppb.Now(), WorkspaceId: "workspace", RunId: "run", ServerKey: "server", ServerEpoch: 1, TurnId: proto.String("turn"), Projection: pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, ProjectionVersion: 1, Stamp: &pb.ProjectionStamp{CapturedHeadCursor: "4", RunStateRevision: 4}}
	cases := []struct {
		name string
		set  func(*pb.DurableRunEvent)
	}{
		{"command-start", func(e *pb.DurableRunEvent) {
			e.Event = &pb.DurableRunEvent_CommandStarted{CommandStarted: &pb.CommandStarted{SafeCommand: []string{"echo", "[redacted]"}}}
		}},
		{"command-complete", func(e *pb.DurableRunEvent) {
			e.Event = &pb.DurableRunEvent_CommandCompleted{CommandCompleted: &pb.CommandCompleted{SafeCommand: []string{"echo", "[redacted]"}, ExitStatus: &status}}
		}},
		{"usage", func(e *pb.DurableRunEvent) {
			e.Event = &pb.DurableRunEvent_UsageReported{UsageReported: &pb.UsageReported{InputTokens: 123, OutputTokens: 45}}
		}},
		{"reasoning", func(e *pb.DurableRunEvent) {
			e.Event = &pb.DurableRunEvent_ReasoningSuppressed{ReasoningSuppressed: &pb.ReasoningSuppressed{SafeReason: "PRIVATE-REASONING-CANARY"}}
		}},
		{"paths", func(e *pb.DurableRunEvent) {
			e.Event = &pb.DurableRunEvent_WorkspaceChanges{WorkspaceChanges: &pb.WorkspaceChanges{Paths: []*pb.PathProjection{{Value: &pb.PathProjection_Utf8Path{Utf8Path: "safe/file.go"}}, {Value: &pb.PathProjection_Utf8Path{Utf8Path: ".dolgorae/private"}}, {Value: &pb.PathProjection_Utf8Path{Utf8Path: ".DoLgOrAe/private"}}, {Value: &pb.PathProjection_Utf8Path{Utf8Path: ".GiT/config"}}, {Value: &pb.PathProjection_Utf8Path{Utf8Path: "../escape"}}}}}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := proto.Clone(base).(*pb.DurableRunEvent)
			c.set(e)
			data, err := proto.Marshal(&pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_DurableEvent{DurableEvent: e}})
			if err != nil {
				t.Fatal(err)
			}
			wire := new(pb.RunEventEnvelope)
			if err = proto.Unmarshal(data, wire); err != nil {
				t.Fatal(err)
			}
			got, err := DecodeV2(wire, eventBinding())
			if err != nil || got.Activity == nil {
				t.Fatal(got, err)
			}
			minimal := proto.Clone(wire).(*pb.RunEventEnvelope)
			minimal.GetDurableEvent().Projection = pb.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
			if _, err := DecodeV2(minimal, eventBinding()); !errors.Is(err, ErrInvalid) {
				t.Fatal("operational-only activity admitted in MINIMAL", c.name, err)
			}
			a := got.Activity
			encoded, _ := json.Marshal(a)
			if strings.Contains(string(encoded), "PRIVATE-REASONING-CANARY") || strings.Contains(string(encoded), ".dolgorae") || strings.Contains(string(encoded), ".DoLgOrAe") || strings.Contains(strings.ToLower(string(encoded)), ".git") {
				t.Fatal("private activity leak", string(encoded))
			}
			if (c.name == "command-start" || c.name == "command-complete") && (len(a.Command) != 2 || a.Command[0] != "echo" || a.Command[1] != "[redacted]" || a.Kind != map[string]string{"command-start": "CommandStarted", "command-complete": "CommandCompleted"}[c.name]) {
				t.Fatal("safe command lost", a)
			}
			if c.name == "usage" && (a.InputTokens != 123 || a.OutputTokens != 45) {
				t.Fatal(a)
			}
			if c.name == "paths" && (len(a.Paths) != 1 || a.Paths[0] != "safe/file.go" || a.PathCount != 1) {
				t.Fatal(a)
			}
			if c.name == "command-complete" && (a.ExitStatus == nil || *a.ExitStatus != 0) {
				t.Fatal(a)
			}
		})
	}
	for _, state := range []pb.TurnStatus{pb.TurnStatus_TURN_STATUS_COMPLETED, pb.TurnStatus_TURN_STATUS_FAILED, pb.TurnStatus_TURN_STATUS_INTERRUPTED, pb.TurnStatus_TURN_STATUS_OUTCOME_UNKNOWN, pb.TurnStatus(99)} {
		e := proto.Clone(base).(*pb.DurableRunEvent)
		e.Event = &pb.DurableRunEvent_TurnStateChanged{TurnStateChanged: &pb.TurnStateChanged{Current: state}}
		got, err := DecodeV2(&pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_DurableEvent{DurableEvent: e}}, eventBinding())
		if state == 99 {
			if err == nil {
				t.Fatal("future enum accepted as a typed state")
			}
			continue
		}
		if err != nil || got.Activity == nil || got.Activity.TurnStatus != state.String() {
			t.Fatal(state, got, err)
		}
		want := map[pb.TurnStatus]string{pb.TurnStatus_TURN_STATUS_COMPLETED: "done", pb.TurnStatus_TURN_STATUS_FAILED: "failed"}[state]
		if want == "" {
			if got.PushSignal != nil {
				t.Fatal("non-completion triggered Push", state, got.PushSignal)
			}
		} else if got.PushSignal == nil || got.PushSignal.Kind != want || got.PushSignal.ID != "turn" || got.PushSignal.CursorDomain != "watch" {
			t.Fatal("terminal Push identity lost", state, got.PushSignal)
		}
	}
}

type activityProjectionStream struct {
	frames     []*pb.RunEventEnvelope
	firstError error
}

func (s *activityProjectionStream) Receive() (*pb.RunEventEnvelope, error) {
	if s.firstError != nil {
		err := s.firstError
		s.firstError = nil
		return nil, err
	}
	if len(s.frames) == 0 {
		return nil, io.EOF
	}
	next := s.frames[0]
	s.frames = s.frames[1:]
	return next, nil
}
func (*activityProjectionStream) Close() error { return nil }

type activityProjectionPort struct {
	PublicV2Port
	calls        []pb.ProjectionProfile
	firstReceive bool
	refusal      error
}

func (p *activityProjectionPort) WatchRunEvents(_ context.Context, req *pb.WatchRunEventsRequest) (EventStreamV2, error) {
	p.calls = append(p.calls, req.Projection)
	if req.Projection == pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL {
		if p.firstReceive {
			return &activityProjectionStream{firstError: p.refusal}, nil
		}
		return nil, p.refusal
	}
	return &activityProjectionStream{frames: []*pb.RunEventEnvelope{{Item: &pb.RunEventEnvelope_Heartbeat{Heartbeat: &pb.RunEventHeartbeat{RunId: "run", DurableHeadCursor: "7", Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_IDLE, EmittedAt: timestamppb.Now()}}}}}, nil
}
func TestV2ActivityProjectionFallbackAndValidation(t *testing.T) {
	detail := &pb.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "PROJECTION_PROFILE_UNSUPPORTED", Action: pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_CAPABILITIES}
	typed, err := connect.NewErrorDetail(detail)
	if err != nil {
		t.Fatal(err)
	}
	refusal := connect.NewError(connect.CodeFailedPrecondition, nil)
	refusal.AddDetail(typed)
	for _, delayed := range []bool{false, true} {
		p := &activityProjectionPort{firstReceive: delayed, refusal: refusal}
		a := &V2Adapter{Port: p}
		s, err := a.Watch(t.Context(), eventBinding(), "7")
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.Receive()
		s.Close()
		if err != nil || !v.Heartbeat || v.ActivitySource != "minimal" || len(p.calls) != 2 {
			t.Fatal(v, err, p.calls)
		}
	}
	textOnly := connect.NewError(connect.CodeUnavailable, errors.New("PROJECTION_PROFILE_UNSUPPORTED"))
	if projectionUnsupportedV2(textOnly) {
		t.Fatal("status text admitted")
	}
	for _, change := range []func(*pb.DolgoraeErrorDetail){
		func(d *pb.DolgoraeErrorDetail) { d.DetailVersion = 1 },
		func(d *pb.DolgoraeErrorDetail) { d.Action = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_WAIT },
		func(d *pb.DolgoraeErrorDetail) { d.DolgoraeErrorCode = "OTHER" },
	} {
		d := proto.Clone(detail).(*pb.DolgoraeErrorDetail)
		change(d)
		typed, _ := connect.NewErrorDetail(d)
		bad := connect.NewError(connect.CodeFailedPrecondition, nil)
		bad.AddDetail(typed)
		if projectionUnsupportedV2(bad) {
			t.Fatal("invalid refusal admitted", d)
		}
	}
	duplicate := connect.NewError(connect.CodeFailedPrecondition, nil)
	duplicate.AddDetail(typed)
	duplicate.AddDetail(typed)
	if projectionUnsupportedV2(duplicate) {
		t.Fatal("duplicate detail admitted")
	}
	for _, selected := range []pb.ProjectionProfile{pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, pb.ProjectionProfile_PROJECTION_PROFILE_MINIMAL} {
		event := &pb.DurableRunEvent{Cursor: "4", EventId: "event", OccurredAt: timestamppb.Now(), WorkspaceId: "workspace", RunId: "run", ServerKey: "server", ServerEpoch: 1, Projection: selected, ProjectionVersion: 1, Stamp: &pb.ProjectionStamp{CapturedHeadCursor: "4", RunStateRevision: 4}, Event: &pb.DurableRunEvent_UsageReported{UsageReported: &pb.UsageReported{InputTokens: 1}}}
		if selected == pb.ProjectionProfile_PROJECTION_PROFILE_MINIMAL {
			event.TurnId = proto.String("turn")
			event.Event = &pb.DurableRunEvent_TurnStateChanged{TurnStateChanged: &pb.TurnStateChanged{Current: pb.TurnStatus_TURN_STATUS_COMPLETED}}
		}
		envelope := &pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_DurableEvent{DurableEvent: event}}
		s := &streamV2{raw: &activityProjectionStream{frames: []*pb.RunEventEnvelope{envelope}}, bound: eventBinding(), ctx: t.Context(), projection: selected}
		v, err := s.Receive()
		if err != nil || v.ActivitySource != map[pb.ProjectionProfile]string{pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL: "operational", pb.ProjectionProfile_PROJECTION_PROFILE_MINIMAL: "minimal"}[selected] {
			t.Fatal(v, err)
		}
		// Use a payload valid in either profile, so this exercises the selected-profile guard independently.
		event.TurnId = proto.String("turn")
		event.Event = &pb.DurableRunEvent_TurnStateChanged{TurnStateChanged: &pb.TurnStateChanged{Current: pb.TurnStatus_TURN_STATUS_COMPLETED}}
		event.Projection = pb.ProjectionProfile_PROJECTION_PROFILE_MINIMAL
		if selected == event.Projection {
			event.Projection = pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL
		}
		s.raw = &activityProjectionStream{frames: []*pb.RunEventEnvelope{envelope}}
		if _, err := s.Receive(); !errors.Is(err, ErrInvalid) {
			t.Fatal("mismatched projection admitted", err)
		}
	}
}
