package provider

import (
	"errors"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestPushHeartbeatWireDoesNotQualifyCompletion(t *testing.T) {
	message := &pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_Heartbeat{Heartbeat: &pb.RunEventHeartbeat{
		RunId: "run", DurableHeadCursor: "7", Lifecycle: pb.RunLifecycle_RUN_LIFECYCLE_IDLE, EmittedAt: timestamppb.Now(),
	}}}
	wire, err := proto.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	if err := proto.Unmarshal(wire, message); err != nil {
		t.Fatal(err)
	}
	got, err := DecodeV2(message, eventBinding())
	if err != nil || !got.Heartbeat || got.PushSignal != nil {
		t.Fatal("heartbeat implied completion", got, err)
	}
}

func TestPushInteractionWireQualification(t *testing.T) {
	for _, kind := range []pb.InteractionKind{
		pb.InteractionKind_INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL,
		pb.InteractionKind_INTERACTION_KIND_FILE_CHANGE_APPROVAL,
		pb.InteractionKind_INTERACTION_KIND_PERMISSION_REQUEST,
		pb.InteractionKind_INTERACTION_KIND_USER_INPUT,
		pb.InteractionKind_INTERACTION_KIND_MCP_ELICITATION,
		pb.InteractionKind_INTERACTION_KIND_CONNECTOR_APPROVAL,
		pb.InteractionKind_INTERACTION_KIND_UNSUPPORTED_REQUEST,
		pb.InteractionKind(99),
	} {
		e := &pb.DurableRunEvent{Cursor: "4", EventId: "event", OccurredAt: timestamppb.Now(), WorkspaceId: "workspace", RunId: "run", ServerKey: "server", ServerEpoch: 1, Projection: pb.ProjectionProfile_PROJECTION_PROFILE_OPERATIONAL, ProjectionVersion: 1, Stamp: &pb.ProjectionStamp{CapturedHeadCursor: "4", RunStateRevision: 4}, Event: &pb.DurableRunEvent_InteractionOpened{InteractionOpened: &pb.InteractionOpenedEvent{InteractionId: "opaque-interaction", Kind: kind}}}
		wire, err := proto.Marshal(&pb.RunEventEnvelope{Item: &pb.RunEventEnvelope_DurableEvent{DurableEvent: e}})
		if err != nil {
			t.Fatal(err)
		}
		message := new(pb.RunEventEnvelope)
		if err = proto.Unmarshal(wire, message); err != nil {
			t.Fatal(err)
		}
		got, err := DecodeV2(message, eventBinding())
		if kind == 99 {
			if !errors.Is(err, ErrInvalid) || got.PushSignal != nil {
				t.Fatal("future interaction admitted", got, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(kind, err)
		}
		if kind == pb.InteractionKind_INTERACTION_KIND_CONNECTOR_APPROVAL || kind == pb.InteractionKind_INTERACTION_KIND_UNSUPPORTED_REQUEST {
			if got.PushSignal != nil {
				t.Fatal("unsupported interaction triggered Push", kind)
			}
		} else if got.PushSignal == nil || got.PushSignal.Source != "interaction" || got.PushSignal.Kind != "approval" || got.PushSignal.ID != "opaque-interaction" || got.PushSignal.Cursor != "4" {
			t.Fatal("qualified interaction lost", kind, got.PushSignal)
		}
		if got.Activity != nil {
			t.Fatal("interaction content crossed safe activity boundary", kind)
		}
	}
}
