package provider

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"os"
	"strings"
	"testing"
)

func eventBinding() Bound {
	return Bound{Binding: session.Binding{SubjectID: "owner", ID: "session", RunID: "run"}, Workspace: workspace.Attachment{ProviderID: "workspace", CanonicalRoot: "/workspace"}}
}
func eventBase() *publicv1.DurableRunEvent {
	return &publicv1.DurableRunEvent{Cursor: "4", EventId: "event", OccurredAt: timestamppb.Now(), WorkspaceId: "workspace", RunId: "run", ServerKey: "server", ServerEpoch: 1, Projection: publicv1.ProjectionProfile_PROJECTION_PROFILE_MINIMAL, ProjectionVersion: 1, Stamp: &publicv1.ProjectionStamp{CapturedHeadCursor: "4", RunStateRevision: 4}}
}
func TestAllFifteenVariantsKeepOnlyAdmittedStorageClasses(t *testing.T) {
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
		"WorkspaceChanges":       observation.Timeline | observation.Files, "CommandStarted": observation.Timeline,
		"CommandCompleted": observation.Timeline, "UsageReported": 0,
		"DiagnosticReported": 0, "ReasoningSuppressed": 0,
	}
	data, err := os.ReadFile("../../contract/generated/event-invalidation-map.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	// A changed policy invalidates this behavioral matrix even when its variant
	// inventory stays the same. Reconcile expected masks before updating the pin.
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "5349862f48c254bedeb457cfee9144116cec8f310dba8def4b697a1a9330b669" {
		t.Fatal("event policy changed; reconcile the behavioral matrix")
	}
	var policy struct {
		Events []struct {
			Variant string `json:"variant"`
		}
	}
	if err := json.Unmarshal(data, &policy); err != nil {
		t.Fatal(err)
	}
	for _, row := range policy.Events[:15] {
		if _, ok := masks[row.Variant]; !ok {
			t.Fatalf("unclassified policy variant %s", row.Variant)
		}
	}
	if len(policy.Events) != len(masks)+5 {
		t.Fatal("policy added an unclassified envelope or transport rule")
	}
	fields := eventBase().ProtoReflect().Descriptor().Oneofs().ByName("event").Fields()
	if fields.Len() != len(masks) {
		t.Fatal("descriptor added an unclassified event")
	}
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		e := eventBase()
		v := e.ProtoReflect().Mutable(field).Message().Interface()
		switch v := v.(type) {
		case *publicv1.RunStateChanged:
			v.Current = publicv1.RunLifecycle_RUN_LIFECYCLE_IDLE
		case *publicv1.TurnStateChanged:
			v.Current = publicv1.TurnStatus_TURN_STATUS_COMPLETED
			e.TurnId = proto.String("turn")
		case *publicv1.FinalResponseAvailable:
			v.Response = &publicv1.FinalResponse{Value: &publicv1.FinalResponse_InlineUtf8{InlineUtf8: "CANARY-PRIVATE"}}
			e.TurnId = proto.String("turn")
		case *publicv1.InteractionOpenedEvent:
			v.InteractionId = "interaction"
			v.Kind = publicv1.InteractionKind_INTERACTION_KIND_USER_INPUT
		case *publicv1.InteractionResolvedEvent:
			v.InteractionId = "interaction"
			v.Outcome = publicv1.InteractionOutcome_INTERACTION_OUTCOME_ANSWERED
		case *publicv1.WriterStateChangedEvent:
			v.Current = publicv1.WriterAuthorityState_WRITER_AUTHORITY_STATE_NONE
		case *publicv1.RuntimeErrorOccurred:
			v.ErrorCode = "ERROR"
			v.SafeMessage = "CANARY-PRIVATE"
		case *publicv1.GenerationChanged:
			v.RunGeneration = 1
			v.ServerEpoch = 1
		case *publicv1.DiagnosticReported:
			v.SafeMessage = "CANARY-PRIVATE"
		case *publicv1.ReasoningSuppressed:
			v.SafeReason = "CANARY-PRIVATE"
		}
		// Exercise the generated wire decoder, not a hand-built JSON projection.
		wire, err := proto.Marshal(&publicv1.RunEventEnvelope{Item: &publicv1.RunEventEnvelope_DurableEvent{DurableEvent: e}})
		if err != nil {
			t.Fatal(err)
		}
		decoded := &publicv1.RunEventEnvelope{}
		if err := proto.Unmarshal(wire, decoded); err != nil {
			t.Fatal(err)
		}
		got, err := Decode(decoded, eventBinding())
		if err != nil {
			t.Fatalf("%s: %v", field.Name(), err)
		}
		mask, ok := masks[got.Kind]
		if !ok || got.Refresh != mask {
			t.Fatalf("weakened %s: %+v", field.Name(), got)
		}
		encoded, _ := json.Marshal(got)
		if strings.Contains(string(encoded), "CANARY-PRIVATE") {
			t.Fatal("raw content crossed domain boundary")
		}
	}
}
func TestUnknownEnumsAndMalformedIdentityFailClosed(t *testing.T) {
	changes := map[string]func(*publicv1.DurableRunEvent){
		"foreign run":       func(e *publicv1.DurableRunEvent) { e.RunId = "foreign" },
		"foreign workspace": func(e *publicv1.DurableRunEvent) { e.WorkspaceId = "foreign" },
		"noncanonical":      func(e *publicv1.DurableRunEvent) { e.Cursor = "04" },
		"stamp":             func(e *publicv1.DurableRunEvent) { e.Stamp.RunStateRevision = 3 },
		"unknown enum":      func(e *publicv1.DurableRunEvent) { e.GetRunStateChanged().Current = 999 },
		"unknown field":     func(e *publicv1.DurableRunEvent) { e.ProtoReflect().SetUnknown([]byte{0xf8, 0x07, 0x01}) },
		"absent variant":    func(e *publicv1.DurableRunEvent) { e.Event = nil },
		"size":              func(e *publicv1.DurableRunEvent) { e.ServerKey = strings.Repeat("x", 8*1024*1024) },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			e := eventBase()
			e.Event = &publicv1.DurableRunEvent_RunStateChanged{RunStateChanged: &publicv1.RunStateChanged{Current: publicv1.RunLifecycle_RUN_LIFECYCLE_IDLE}}
			change(e)
			if _, err := Decode(&publicv1.RunEventEnvelope{Item: &publicv1.RunEventEnvelope_DurableEvent{DurableEvent: e}}, eventBinding()); err == nil {
				t.Fatal("accepted invalid event")
			}
		})
	}
}
