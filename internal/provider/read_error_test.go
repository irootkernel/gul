package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

func readConflictDetail() *pb.DolgoraeErrorDetail {
	return &pb.DolgoraeErrorDetail{
		DetailVersion: 2, DolgoraeErrorCode: "RUN_STATE_CONFLICT",
		OperationKind:          pb.OperationKind_OPERATION_KIND_GET_RUN,
		Effect:                 pb.EffectState_EFFECT_STATE_NONE,
		Classification:         pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED,
		RetryClassification:    pb.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN,
		RecoveryClassification: pb.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED,
		Action:                 pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT,
		RunId:                  proto.String("root"),
		Subjects:               &pb.SubjectIdentities{RunId: proto.String("root")},
	}
}

func readRPCError(t *testing.T, code connect.Code, details ...proto.Message) *connect.Error {
	t.Helper()
	err := connect.NewError(code, errors.New("PRIVATE-MESSAGE /private/carrier/SECRET"))
	for _, message := range details {
		detail, e := connect.NewErrorDetail(message)
		if e != nil {
			t.Fatal(e)
		}
		err.AddDetail(detail)
	}
	return err
}

func TestReadFailureKeepsExactCauseWithoutRenderingIt(t *testing.T) {
	original := readRPCError(t, connect.CodeAborted, readConflictDetail())
	wrapped := ReadFailed(ReadRun, "root", original)
	var failure *ReadFailure
	var rpc *connect.Error
	if !errors.As(wrapped, &failure) || !errors.Is(wrapped, original) || !errors.As(wrapped, &rpc) || rpc != original {
		t.Fatal("read wrapper lost original identity")
	}
	if failure.Stage != ReadRun || strings.Contains(wrapped.Error(), "PRIVATE") || strings.Contains(wrapped.Error(), "carrier") {
		t.Fatal("read wrapper lost stage or rendered cause")
	}
	got := failure.Disposition()
	if got.Code != "RUN_STATE_CONFLICT" || got.Action != "REFRESH_SNAPSHOT" || got.SourceCode != "RUN_STATE_CONFLICT" {
		t.Fatal("valid scoped snapshot conflict lost", got)
	}
	if ReadFailed(ReadRun, "root", nil) != nil {
		t.Fatal("nil became failure")
	}
}

func TestReadFailureRejectsContradictoryOrUnboundDetail(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*pb.DolgoraeErrorDetail)
	}{
		{"version", func(d *pb.DolgoraeErrorDetail) { d.DetailVersion = 3 }},
		{"unknown field", func(d *pb.DolgoraeErrorDetail) { d.ProtoReflect().SetUnknown([]byte{0x98, 0x06, 0x01}) }},
		{"unknown enum", func(d *pb.DolgoraeErrorDetail) { d.Action = 9999 }},
		{"mutation kind", func(d *pb.DolgoraeErrorDetail) { d.OperationKind = pb.OperationKind_OPERATION_KIND_CLOSE_RUN }},
		{"other read kind", func(d *pb.DolgoraeErrorDetail) {
			d.OperationKind = pb.OperationKind_OPERATION_KIND_LIST_PENDING_INTERACTIONS
		}},
		{"operation", func(d *pb.DolgoraeErrorDetail) { d.Operation = &pb.OperationRef{} }},
		{"operation id", func(d *pb.DolgoraeErrorDetail) { d.OperationId = proto.String("PRIVATE") }},
		{"key", func(d *pb.DolgoraeErrorDetail) { d.IdempotencyKey = proto.String("PRIVATE") }},
		{"accepted", func(d *pb.DolgoraeErrorDetail) { d.Effect = pb.EffectState_EFFECT_STATE_ACCEPTED }},
		{"unresolved", func(d *pb.DolgoraeErrorDetail) { d.Effect = pb.EffectState_EFFECT_STATE_UNRESOLVED }},
		{"unknown outcome", func(d *pb.DolgoraeErrorDetail) {
			d.Classification = pb.FailureClassification_FAILURE_CLASSIFICATION_UNKNOWN
		}},
		{"retry", func(d *pb.DolgoraeErrorDetail) {
			d.RetryClassification = pb.RetryClassification_RETRY_CLASSIFICATION_EXACT_IDEMPOTENCY_KEY
		}},
		{"recovery", func(d *pb.DolgoraeErrorDetail) {
			d.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_RECONCILE_REQUIRED
		}},
		{"foreign root", func(d *pb.DolgoraeErrorDetail) { d.RunId = proto.String("PRIVATE") }},
		{"foreign subject", func(d *pb.DolgoraeErrorDetail) { d.Subjects.RunId = proto.String("PRIVATE") }},
		{"subject turn", func(d *pb.DolgoraeErrorDetail) { d.Subjects.TurnId = proto.String("PRIVATE") }},
		{"empty subject", func(d *pb.DolgoraeErrorDetail) { d.Subjects = &pb.SubjectIdentities{} }},
		{"turn", func(d *pb.DolgoraeErrorDetail) { d.TurnId = proto.String("PRIVATE") }},
		{"interaction", func(d *pb.DolgoraeErrorDetail) { d.InteractionId = proto.String("PRIVATE") }},
		{"cursor", func(d *pb.DolgoraeErrorDetail) { d.SafeResumeCursor = proto.String("PRIVATE") }},
		{"writer", func(d *pb.DolgoraeErrorDetail) { d.WriterBusy = &pb.WriterBusyDiagnostic{} }},
		{"wrong action", func(d *pb.DolgoraeErrorDetail) { d.Action = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECOVER_RUN }},
		{"wrong recovery", func(d *pb.DolgoraeErrorDetail) {
			d.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
		}},
		{"CLI-only code", func(d *pb.DolgoraeErrorDetail) { d.DolgoraeErrorCode = "OPERATION_TIMEOUT" }},
		{"private code", func(d *pb.DolgoraeErrorDetail) { d.DolgoraeErrorCode = "PRIVATE-CODE" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := readConflictDetail()
			test.change(d)
			original := readRPCError(t, connect.CodeAborted, d)
			f := ReadFailed(ReadRun, "root", original).(*ReadFailure)
			got := f.Disposition()
			if got.Action != "OPERATOR_REPAIR" || !errors.Is(f, original) || strings.Contains(f.Error(), "PRIVATE") || strings.Contains(got.SourceCode, "PRIVATE") {
				t.Fatal("invalid read detail acquired observation eligibility or leaked", got)
			}
		})
	}
	for _, code := range []connect.Code{connect.CodeUnavailable, connect.CodeDeadlineExceeded, connect.CodeResourceExhausted} {
		for name, messages := range map[string][]proto.Message{
			"duplicate":   {readConflictDetail(), readConflictDetail()},
			"foreign":     {&pb.GetCapabilitiesRequest{}},
			"undecodable": {&anypb.Any{TypeUrl: "type.googleapis.com/" + string(proto.MessageName(&pb.DolgoraeErrorDetail{})), Value: []byte{0xff}}},
		} {
			t.Run(code.String()+"/"+name, func(t *testing.T) {
				f := ReadFailed(ReadRun, "root", readRPCError(t, code, messages...)).(*ReadFailure)
				if f.Disposition().Action != "OPERATOR_REPAIR" {
					t.Fatal("invalid detail fell through to transport status")
				}
			})
		}
	}
}

func TestReadFailureStatusOnlyAndTerminalPrecedence(t *testing.T) {
	for _, test := range []struct {
		code connect.Code
		want string
	}{
		{connect.CodeUnavailable, "REFRESH_SNAPSHOT"}, {connect.CodeDeadlineExceeded, "REFRESH_SNAPSHOT"},
		{connect.CodeResourceExhausted, "REFRESH_SNAPSHOT"}, {connect.CodeCanceled, "ABORT"},
		{connect.CodeUnauthenticated, "ABORT"}, {connect.CodePermissionDenied, "ABORT"}, {connect.CodeDataLoss, "OPERATOR_REPAIR"},
	} {
		f := ReadFailed(ReadRun, "root", readRPCError(t, test.code)).(*ReadFailure)
		if got := f.Disposition(); got.Action != test.want {
			t.Fatal(test.code, got)
		}
	}
	d := readConflictDetail()
	d.DolgoraeErrorCode = "CONTROLLER_MISMATCH"
	d.OperationKind = pb.OperationKind_OPERATION_KIND_VERIFY_CONTROLLER
	d.Action = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST
	d.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
	for _, code := range []connect.Code{connect.CodePermissionDenied, connect.CodeUnavailable, connect.CodeDeadlineExceeded} {
		f := ReadFailed(ReadVerifyController, "root", errors.Join(readRPCError(t, code, d), context.DeadlineExceeded)).(*ReadFailure)
		if got := f.Disposition(); got.Action != "OPERATOR_REPAIR" {
			t.Fatal("terminal detail became transient", got)
		}
	}
	for _, cause := range []error{errors.Join(ErrInvalid, context.DeadlineExceeded), errors.Join(ErrIncompatible, context.Canceled)} {
		f := ReadFailed(ReadRun, "root", cause).(*ReadFailure)
		if f.Disposition().Action != "OPERATOR_REPAIR" {
			t.Fatal("terminal local evidence became transient")
		}
	}
}

func TestReadFailureJoinedTerminalCausesStayClosed(t *testing.T) {
	terminal := readConflictDetail()
	terminal.DolgoraeErrorCode = "CONTROLLER_MISMATCH"
	terminal.OperationKind = pb.OperationKind_OPERATION_KIND_VERIFY_CONTROLLER
	terminal.Action = pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST
	terminal.RecoveryClassification = pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE
	transient := readRPCError(t, connect.CodeUnavailable)
	authority := readRPCError(t, connect.CodePermissionDenied, terminal)
	for _, cause := range []error{
		errors.Join(ErrInvalid, transient), errors.Join(transient, ErrInvalid),
		errors.Join(ErrIncompatible, transient), errors.Join(transient, ErrIncompatible),
		errors.Join(transient, authority), errors.Join(authority, transient),
		connect.NewError(connect.CodeUnavailable, authority),
	} {
		f := ReadFailed(ReadVerifyController, "root", cause).(*ReadFailure)
		if got := f.Disposition(); got.Action != "OPERATOR_REPAIR" {
			t.Fatal("joined terminal evidence became transient", got)
		}
		if !errors.Is(f, cause) || f.Unwrap() != cause || strings.Contains(f.Error(), "PRIVATE") {
			t.Fatal("joined cause identity or privacy changed")
		}
	}
}

func TestReadFailureTransportRequiresExactReadEnvelope(t *testing.T) {
	for _, stage := range []ReadStage{ReadCapabilities, ReadRun, ReadVerifyController, ReadAggregate, ReadWriter, ReadInteractions, ReadTimeline} {
		for _, code := range []string{"TRANSPORT_FAILURE", "SERVER_SHUTDOWN"} {
			for _, mode := range []struct {
				name     string
				action   pb.RequiredClientAction
				recovery pb.RecoveryClassification
				want     string
			}{
				{"refresh", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT, pb.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED, "REFRESH_SNAPSHOT"},
				{"wait", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_WAIT, pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, "WAIT"},
				{"fix_request", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST, pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, "REFRESH_SNAPSHOT"},
				{"none", pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE, pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE, "REFRESH_SNAPSHOT"},
			} {
				d := readConflictDetail()
				d.OperationKind = stage.operation()
				d.DolgoraeErrorCode = code
				d.Action = mode.action
				d.RecoveryClassification = mode.recovery
				if stage == ReadCapabilities || stage == ReadWriter {
					d.RunId = nil
					d.Subjects = nil
				}
				f := ReadFailed(stage, "root", readRPCError(t, connect.CodeUnavailable, d)).(*ReadFailure)
				if got := f.Disposition(); got.Code != "TRANSPORT_UNAVAILABLE" || got.Action != mode.want {
					t.Fatal(stage, mode.name, got)
				}
				d.RunId = proto.String("PRIVATE")
				if got := ReadFailed(stage, "root", readRPCError(t, connect.CodeUnavailable, d)).(*ReadFailure).Disposition(); got.Action != "OPERATOR_REPAIR" {
					t.Fatal("unbound transport detail admitted", stage, got)
				}
			}
		}
	}
	// Binding reads have no checked provider read kind in this wrapper.
	if got := ReadFailed(ReadBinding, "root", readRPCError(t, connect.CodeUnavailable, readConflictDetail())).(*ReadFailure).Disposition(); got.Action != "OPERATOR_REPAIR" {
		t.Fatal(got)
	}
	// Snapshot races between sequential RPCs map to retryable RUN_STATE_CONFLICT.
	race := ReadFailed(ReadInteractions, "root", ErrSnapshotRace).(*ReadFailure).Disposition()
	if race.Status != connect.CodeFailedPrecondition || race.Code != "RUN_STATE_CONFLICT" || race.Action != "REFRESH_SNAPSHOT" {
		t.Fatal("snapshot race lost retryable disposition", race)
	}
	joined := ReadFailed(ReadInteractions, "root", errors.Join(ErrInvalid, ErrSnapshotRace)).(*ReadFailure).Disposition()
	if joined.Code != "PROTOCOL_INCOMPATIBLE" || joined.Action != "OPERATOR_REPAIR" {
		t.Fatal("ErrInvalid lost precedence over ErrSnapshotRace", joined)
	}
}
