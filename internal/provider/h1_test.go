package provider

import (
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	v2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func originalOperation() *v2.OperationRef {
	return &v2.OperationRef{OperationKind: v2.OperationKind_OPERATION_KIND_SUBMIT_TURN, IdempotencyKey: "original-key", CallerScope: &v2.CallerScope{ControllerKind: v2.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT, PrincipalRef: "principal", ControllerGeneration: 3, WorkspaceId: "workspace", Aggregate: &v2.CallerScope_RunId{RunId: "run"}}}
}
func TestMutationEffectsRequireMethodScopeAndAttemptContext(t *testing.T) {
	op := originalOperation()
	attempt := AttemptContext{Method: "RunService.SubmitTurn", Mutation: true, Original: op}
	detail := &v2.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "RUN_STATE_CONFLICT", Action: v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, OperationKind: op.OperationKind, Operation: op, Effect: v2.EffectState_EFFECT_STATE_NONE, Classification: v2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED}
	for _, row := range []struct {
		name   string
		change func(*v2.DolgoraeErrorDetail, *AttemptContext)
		want   Classification
	}{
		{"definitive refusal", func(*v2.DolgoraeErrorDetail, *AttemptContext) {}, Rejected},
		{"prior uncertainty", func(_ *v2.DolgoraeErrorDetail, a *AttemptContext) { a.PriorUnknown = true }, Unknown},
		{"different method", func(_ *v2.DolgoraeErrorDetail, a *AttemptContext) { a.Method = "RunService.StartRun" }, Unknown},
		{"different generation", func(d *v2.DolgoraeErrorDetail, _ *AttemptContext) { d.Operation.CallerScope.ControllerGeneration++ }, Unknown},
		{"empty original run", func(d *v2.DolgoraeErrorDetail, a *AttemptContext) {
			a.Original = proto.Clone(a.Original).(*v2.OperationRef)
			a.Original.CallerScope.Aggregate = &v2.CallerScope_RunId{}
			d.Operation = proto.Clone(a.Original).(*v2.OperationRef)
		}, Unknown},
		{"wrong original scope", func(d *v2.DolgoraeErrorDetail, a *AttemptContext) {
			a.Original = proto.Clone(a.Original).(*v2.OperationRef)
			a.Original.CallerScope.Aggregate = &v2.CallerScope_ProvisioningScope{ProvisioningScope: "run-start"}
			d.Operation = proto.Clone(a.Original).(*v2.OperationRef)
		}, Unknown},
		{"unspecified controller", func(d *v2.DolgoraeErrorDetail, a *AttemptContext) {
			a.Original = proto.Clone(a.Original).(*v2.OperationRef)
			a.Original.CallerScope.ControllerKind = v2.ControllerKind_CONTROLLER_KIND_UNSPECIFIED
			d.Operation = proto.Clone(a.Original).(*v2.OperationRef)
		}, Unknown},
		{"missing operation", func(d *v2.DolgoraeErrorDetail, _ *AttemptContext) { d.Operation = nil }, Unknown},
		{"internal error", func(d *v2.DolgoraeErrorDetail, _ *AttemptContext) { d.DolgoraeErrorCode = "INTERNAL_ERROR" }, Unknown},
		{"future code", func(d *v2.DolgoraeErrorDetail, _ *AttemptContext) { d.DolgoraeErrorCode = "FUTURE_ERROR" }, Unknown},
		{"accepted cannot refuse", func(d *v2.DolgoraeErrorDetail, _ *AttemptContext) { d.Effect = v2.EffectState_EFFECT_STATE_ACCEPTED }, Unknown},
		{"exact key instruction", func(d *v2.DolgoraeErrorDetail, _ *AttemptContext) {
			d.Classification = v2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY
			d.Action = v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_RETRY_EXACT_IDEMPOTENCY_KEY
		}, RetrySameKey},
		{"state mutation has no exact-key replay", func(d *v2.DolgoraeErrorDetail, a *AttemptContext) {
			a.Method = "RunService.PauseRun"
			a.Original = proto.Clone(a.Original).(*v2.OperationRef)
			a.Original.OperationKind = v2.OperationKind_OPERATION_KIND_PAUSE_RUN
			d.Operation = proto.Clone(a.Original).(*v2.OperationRef)
			d.OperationKind = a.Original.OperationKind
			d.Classification = v2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY
			d.Action = v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_RETRY_EXACT_IDEMPOTENCY_KEY
		}, Unknown},
		{"recovery retains uncertainty", func(d *v2.DolgoraeErrorDetail, a *AttemptContext) {
			d.Classification = v2.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED
			d.Effect = v2.EffectState_EFFECT_STATE_UNRESOLVED
			d.Action = v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION
			a.PriorUnknown = true
		}, RecoveryNeeded},
	} {
		t.Run(row.name, func(t *testing.T) {
			d := proto.Clone(detail).(*v2.DolgoraeErrorDetail)
			a := attempt
			row.change(d, &a)
			rpc := connect.NewError(connect.CodeAborted, errors.New("PRIVATE status text"))
			typed, err := connect.NewErrorDetail(d)
			if err != nil {
				t.Fatal(err)
			}
			rpc.AddDetail(typed)
			if got := Classify(rpc, a); got != row.want {
				t.Fatalf("got %v want %v", got, row.want)
			}
		})
	}
	for _, err := range []error{nil, errors.New("connection lost"), connect.NewError(connect.CodeUnavailable, errors.New("refused"))} {
		if Classify(err, attempt) != Unknown {
			t.Fatal("missing mutation effect became definitive")
		}
	}
}
func TestH1AdmissionRequiresRuntimeSubsetAndInvalidatesInstance(t *testing.T) {
	a := Admission{}
	if a.CheckInstance("server") == nil {
		t.Fatal("contract publication admitted a runtime")
	}
	caps := &v2.GetCapabilitiesResponse{Context: &v2.ResponseContext{ProtocolVersion: 2, ServerInstanceId: "server"}, DescriptorSha256: H1Descriptor, SupportedMethods: []string{"RunService.GetRun"}}
	if err := a.Negotiate(caps, "RunService.GetRun"); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckInstance("changed"); err == nil {
		t.Fatal("instance change retained admission")
	}
	if err := a.CheckInstance("server"); err == nil {
		t.Fatal("old instance restored admission")
	}
	if err := a.Negotiate(caps, "RunService.SubmitTurn"); err == nil {
		t.Fatal("descriptor substituted for runtime method")
	}
}

func TestGroupMutationEffectsRetainExternalAndManagedOriginalScopes(t *testing.T) {
	for _, method := range []struct {
		name string
		kind v2.OperationKind
	}{
		{"GroupService.AssignGroup", v2.OperationKind_OPERATION_KIND_ASSIGN_GROUP},
		{"GroupService.MergeGroupResults", v2.OperationKind_OPERATION_KIND_MERGE_GROUP_RESULTS},
		{"GroupService.AssignSynthesis", v2.OperationKind_OPERATION_KIND_ASSIGN_SYNTHESIS},
	} {
		for _, scope := range []struct {
			name  string
			set   func(*v2.CallerScope)
			valid bool
		}{
			{"external", func(s *v2.CallerScope) {
				s.Aggregate = &v2.CallerScope_ExternalEngagementId{ExternalEngagementId: "engagement"}
			}, true},
			{"managed", func(s *v2.CallerScope) {
				s.Aggregate = &v2.CallerScope_OrchestratedSessionId{OrchestratedSessionId: "session"}
			}, true},
			{"wrong run", func(s *v2.CallerScope) { s.Aggregate = &v2.CallerScope_RunId{RunId: "run"} }, false},
			{"empty external", func(s *v2.CallerScope) { s.Aggregate = &v2.CallerScope_ExternalEngagementId{} }, false},
			{"empty managed", func(s *v2.CallerScope) { s.Aggregate = &v2.CallerScope_OrchestratedSessionId{} }, false},
		} {
			for _, effect := range []struct {
				class  v2.FailureClassification
				effect v2.EffectState
				action v2.RequiredClientAction
				want   Classification
			}{
				{v2.FailureClassification_FAILURE_CLASSIFICATION_REJECTED, v2.EffectState_EFFECT_STATE_NONE, v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, Rejected},
				{v2.FailureClassification_FAILURE_CLASSIFICATION_RETRY_SAME_KEY, v2.EffectState_EFFECT_STATE_NONE, v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_RETRY_EXACT_IDEMPOTENCY_KEY, RetrySameKey},
				{v2.FailureClassification_FAILURE_CLASSIFICATION_RECOVERY_NEEDED, v2.EffectState_EFFECT_STATE_UNRESOLVED, v2.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_OPERATION, RecoveryNeeded},
			} {
				t.Run(method.name+"/"+scope.name+"/"+effect.class.String(), func(t *testing.T) {
					op := originalOperation()
					op.OperationKind = method.kind
					scope.set(op.CallerScope)
					detail := &v2.DolgoraeErrorDetail{DetailVersion: 2, DolgoraeErrorCode: "RUN_STATE_CONFLICT", OperationKind: method.kind, Operation: proto.Clone(op).(*v2.OperationRef), Effect: effect.effect, Classification: effect.class, Action: effect.action}
					typed, err := connect.NewErrorDetail(detail)
					if err != nil {
						t.Fatal(err)
					}
					rpc := connect.NewError(connect.CodeAborted, errors.New("scope fixture"))
					rpc.AddDetail(typed)
					want := effect.want
					if !scope.valid {
						want = Unknown
					}
					if got := Classify(rpc, AttemptContext{Method: method.name, Mutation: true, Original: op}); got != want {
						t.Fatalf("got %v want %v", got, want)
					}
				})
			}
		}
	}
}
func TestSafeCommandWireProjectionRetainsStatusAndTime(t *testing.T) {
	e := eventBase()
	status := int32(7)
	e.Event = &v1.DurableRunEvent_CommandCompleted{CommandCompleted: &v1.CommandCompleted{SafeCommand: []string{"echo", "[redacted]"}, ExitStatus: &status}}
	wire, err := proto.Marshal(&v1.RunEventEnvelope{Item: &v1.RunEventEnvelope_DurableEvent{DurableEvent: e}})
	if err != nil {
		t.Fatal(err)
	}
	decoded := &v1.RunEventEnvelope{}
	if err = proto.Unmarshal(wire, decoded); err != nil {
		t.Fatal(err)
	}
	out, err := Decode(decoded, eventBinding())
	if err != nil || out.Activity == nil || strings.Join(out.Activity.Command, " ") != "echo [redacted]" || *out.Activity.ExitStatus != 7 || !out.Activity.At.Equal(e.OccurredAt.AsTime()) {
		t.Fatal(out, err)
	}
	e.GetCommandCompleted().SafeCommand = []string{"/private/SECRET-CANARY"}
	if _, err = Decode(&v1.RunEventEnvelope{Item: &v1.RunEventEnvelope_DurableEvent{DurableEvent: e}}, eventBinding()); err == nil {
		t.Fatal("private command path retained")
	}
}
func sealPage(page *v2.ListRunTimelineItemsResponse) {
	for page.EncodedByteLength != uint32(proto.Size(page)) {
		page.EncodedByteLength = uint32(proto.Size(page))
	}
}
func TestV2PageLimitsOpaqueTokensAndCompletePage(t *testing.T) {
	page := &v2.ListRunTimelineItemsResponse{CapturedHeadCursor: "opaque/head", NextAfterCursor: proto.String("signed:next"), CompletePage: true, Items: []*v2.TimelineItem{{RunId: "run", Cursor: "4", OccurredAt: timestamppb.Now(), Content: &v2.TimelineItem_InlineText{InlineText: "answer"}}}}
	sealPage(page)
	if err := ValidateTimelineV2(page, "run", "signed:previous"); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*v2.ListRunTimelineItemsResponse){func(p *v2.ListRunTimelineItemsResponse) { p.CompletePage = false }, func(p *v2.ListRunTimelineItemsResponse) { p.NextAfterCursor = proto.String("signed:previous") }, func(p *v2.ListRunTimelineItemsResponse) { p.Items[0].RunId = "foreign" }, func(p *v2.ListRunTimelineItemsResponse) {
		p.Items[0].Content = &v2.TimelineItem_InlineText{InlineText: strings.Repeat("x", 1<<20+1)}
	}} {
		bad := proto.Clone(page).(*v2.ListRunTimelineItemsResponse)
		change(bad)
		sealPage(bad)
		if ValidateTimelineV2(bad, "run", "signed:previous") == nil {
			t.Fatal("accepted invalid page")
		}
	}
}
