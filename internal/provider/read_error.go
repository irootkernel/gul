package provider

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// ReadStage identifies a checked observation, never a mutation effect.
type ReadStage uint8

const (
	ReadSession ReadStage = iota + 1
	ReadReadiness
	ReadBinding
	ReadWorkspace
	ReadController
	ReadPrincipal
	ReadCapabilities
	ReadRun
	ReadVerifyController
	ReadAggregate
	ReadWriter
	ReadInteractions
	ReadTimeline
)

func (s ReadStage) String() string {
	names := [...]string{"unknown", "binding.session", "binding.readiness", "binding.record", "binding.workspace", "binding.controller", "binding.principal", "capabilities", "run", "verify_controller", "aggregate", "writer", "interactions", "timeline"}
	if int(s) >= len(names) {
		return names[0]
	}
	return names[s]
}

func (s ReadStage) operation() pb.OperationKind {
	switch s {
	case ReadCapabilities:
		return pb.OperationKind_OPERATION_KIND_GET_CAPABILITIES
	case ReadRun:
		return pb.OperationKind_OPERATION_KIND_GET_RUN
	case ReadVerifyController:
		return pb.OperationKind_OPERATION_KIND_VERIFY_CONTROLLER
	case ReadAggregate:
		return pb.OperationKind_OPERATION_KIND_GET_ORCHESTRATED_SESSION
	case ReadWriter:
		return pb.OperationKind_OPERATION_KIND_GET_WORKSPACE_WRITER_STATUS
	case ReadInteractions:
		return pb.OperationKind_OPERATION_KIND_LIST_PENDING_INTERACTIONS
	case ReadTimeline:
		return pb.OperationKind_OPERATION_KIND_LIST_RUN_TIMELINE_ITEMS
	}
	return pb.OperationKind_OPERATION_KIND_UNSPECIFIED
}

// ReadFailure retains the exact private cause without rendering its payload.
type ReadFailure struct {
	Stage ReadStage
	cause error
	runID string
}

func ReadFailed(stage ReadStage, runID string, cause error) error {
	if cause == nil {
		return nil
	}
	return &ReadFailure{Stage: stage, cause: cause, runID: runID}
}
func (f *ReadFailure) Error() string { return "provider read failed at " + f.Stage.String() }
func (f *ReadFailure) Unwrap() error { return f.cause }

// ReadDisposition uses existing closed browser symbols. SourceCode is populated
// only with recognized literals after validation, never with provider text.
type ReadDisposition struct {
	Status                   connect.Code
	Code, Action, SourceCode string
}

func blockedRead() ReadDisposition {
	return ReadDisposition{Status: connect.CodeFailedPrecondition, Code: "PROVIDER_BLOCKED", Action: "OPERATOR_REPAIR"}
}

func (f *ReadFailure) Disposition() ReadDisposition {
	out := blockedRead()
	if f.Stage < ReadSession || f.Stage > ReadTimeline {
		return out
	}
	// A transport cause cannot override checked invalid evidence in a joined error.
	if errors.Is(f.cause, ErrInvalid) || errors.Is(f.cause, ErrIncompatible) {
		out.Code = "PROTOCOL_INCOMPATIBLE"
		return out
	}
	if errors.Is(f.cause, ErrSnapshotRace) {
		return ReadDisposition{Status: connect.CodeFailedPrecondition, Code: "RUN_STATE_CONFLICT", Action: "REFRESH_SNAPSHOT"}
	}
	var rpc *connect.Error
	if errors.As(f.cause, &rpc) {
		if readRPCCount(f.cause) != 1 {
			return out
		}
		if len(rpc.Details()) > 0 {
			return f.typedDisposition(rpc)
		}
		switch rpc.Code() {
		case connect.CodeUnavailable:
			return ReadDisposition{Status: rpc.Code(), Code: "TRANSPORT_UNAVAILABLE", Action: "REFRESH_SNAPSHOT"}
		case connect.CodeDeadlineExceeded:
			return ReadDisposition{Status: rpc.Code(), Code: "DEADLINE_EXCEEDED", Action: "REFRESH_SNAPSHOT"}
		case connect.CodeResourceExhausted:
			return ReadDisposition{Status: rpc.Code(), Code: "LIMIT_EXCEEDED", Action: "REFRESH_SNAPSHOT"}
		case connect.CodeCanceled:
			return ReadDisposition{Status: rpc.Code(), Code: "SOURCE_UNAVAILABLE", Action: "ABORT"}
		case connect.CodePermissionDenied, connect.CodeUnauthenticated:
			return ReadDisposition{Status: rpc.Code(), Code: "UNAUTHORIZED", Action: "ABORT"}
		}
		return out
	}
	switch {
	case errors.Is(f.cause, context.Canceled):
		return ReadDisposition{Status: connect.CodeCanceled, Code: "SOURCE_UNAVAILABLE", Action: "ABORT"}
	case errors.Is(f.cause, context.DeadlineExceeded):
		return ReadDisposition{Status: connect.CodeDeadlineExceeded, Code: "DEADLINE_EXCEEDED", Action: "REFRESH_SNAPSHOT"}
	case errors.Is(f.cause, ErrUnavailable):
		return ReadDisposition{Status: connect.CodeUnavailable, Code: "TRANSPORT_UNAVAILABLE", Action: "REFRESH_SNAPSHOT"}
	}
	return out
}

func readRPCCount(cause error) int {
	count := 0
	if _, ok := cause.(*connect.Error); ok {
		count++
	}
	if joined, ok := cause.(interface{ Unwrap() []error }); ok {
		for _, child := range joined.Unwrap() {
			count += readRPCCount(child)
		}
	} else if child := errors.Unwrap(cause); child != nil {
		count += readRPCCount(child)
	}
	return count
}

func (f *ReadFailure) readDetail(rpc *connect.Error) *pb.DolgoraeErrorDetail {
	if len(rpc.Details()) != 1 || f.Stage.operation() == pb.OperationKind_OPERATION_KIND_UNSPECIFIED {
		return nil
	}
	value, err := rpc.Details()[0].Value()
	d, ok := value.(*pb.DolgoraeErrorDetail)
	if err != nil || !ok || d == nil || d.DetailVersion != 2 || !known(d.ProtoReflect()) ||
		d.OperationKind != f.Stage.operation() || d.Effect != pb.EffectState_EFFECT_STATE_NONE ||
		d.Classification != pb.FailureClassification_FAILURE_CLASSIFICATION_REJECTED ||
		d.RetryClassification != pb.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN ||
		(d.RecoveryClassification != pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE &&
			d.RecoveryClassification != pb.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED) ||
		d.Operation != nil || d.OperationId != nil || d.IdempotencyKey != nil ||
		d.TurnId != nil || d.InteractionId != nil || d.SafeResumeCursor != nil || d.WriterBusy != nil {
		return nil
	}
	scoped := f.Stage == ReadRun || f.Stage == ReadVerifyController || f.Stage == ReadAggregate || f.Stage == ReadInteractions || f.Stage == ReadTimeline
	if d.RunId != nil && (!scoped || f.runID == "" || *d.RunId != f.runID) {
		return nil
	}
	if d.Subjects != nil {
		if !scoped || f.runID == "" || d.Subjects.RunId == nil || d.Subjects.GetRunId() != f.runID {
			return nil
		}
		matching := true
		d.Subjects.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
			matching = field.Name() == "run_id"
			return matching
		})
		if !matching {
			return nil
		}
	}
	return d
}

func (f *ReadFailure) typedDisposition(rpc *connect.Error) ReadDisposition {
	out := blockedRead()
	d := f.readDetail(rpc)
	if d == nil {
		return out
	}
	switch d.DolgoraeErrorCode {
	case "RUN_STATE_CONFLICT":
		out.SourceCode = "RUN_STATE_CONFLICT"
		if f.Stage == ReadRun && rpc.Code() == connect.CodeAborted &&
			d.Action == pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT &&
			d.RecoveryClassification == pb.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED {
			out.Status, out.Code, out.Action = connect.CodeFailedPrecondition, "RUN_STATE_CONFLICT", "REFRESH_SNAPSHOT"
		}
	case "TRANSPORT_FAILURE", "SERVER_SHUTDOWN":
		if d.DolgoraeErrorCode == "TRANSPORT_FAILURE" {
			out.SourceCode = "TRANSPORT_FAILURE"
		} else {
			out.SourceCode = "SERVER_SHUTDOWN"
		}
		if rpc.Code() == connect.CodeUnavailable {
			switch {
			case d.Action == pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT &&
				d.RecoveryClassification == pb.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED:
				out.Status, out.Code, out.Action = connect.CodeUnavailable, "TRANSPORT_UNAVAILABLE", "REFRESH_SNAPSHOT"
			case d.Action == pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_WAIT &&
				d.RecoveryClassification == pb.RecoveryClassification_RECOVERY_CLASSIFICATION_NONE:
				out.Status, out.Code, out.Action = connect.CodeUnavailable, "TRANSPORT_UNAVAILABLE", "WAIT"
			case d.Action == pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_FIX_REQUEST ||
				d.Action == pb.RequiredClientAction_REQUIRED_CLIENT_ACTION_NONE:
				out.Status, out.Code, out.Action = connect.CodeUnavailable, "TRANSPORT_UNAVAILABLE", "REFRESH_SNAPSHOT"
			}
		}
	case "CONTROLLER_MISMATCH", "CONTROL_MODE_CONTROLLER_MISMATCH":
		if rpc.Code() == connect.CodePermissionDenied {
			out.Code = "CONTROLLER_MISMATCH"
			if d.DolgoraeErrorCode == "CONTROLLER_MISMATCH" {
				out.SourceCode = "CONTROLLER_MISMATCH"
			} else {
				out.SourceCode = "CONTROL_MODE_CONTROLLER_MISMATCH"
			}
		}
	case "RUN_NOT_FOUND":
		if rpc.Code() == connect.CodeNotFound {
			out.Status, out.Code, out.Action, out.SourceCode = connect.CodeNotFound, "SOURCE_UNAVAILABLE", "ABORT", "RUN_NOT_FOUND"
		}
	case "PROTOCOL_VERSION_UNSUPPORTED":
		if rpc.Code() == connect.CodeFailedPrecondition {
			out.Code, out.SourceCode = "PROTOCOL_INCOMPATIBLE", "PROTOCOL_VERSION_UNSUPPORTED"
		}
	case "INTERNAL_ERROR":
		if rpc.Code() == connect.CodeInternal {
			out.SourceCode = "INTERNAL_ERROR"
		}
	}
	return out
}
