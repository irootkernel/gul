package contractprovider

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	publicv1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/internal/mutation"
	"google.golang.org/protobuf/proto"
)

type submitBindings struct{}

func (submitBindings) Resolve(_ context.Context, subject, run, binding, controller string) (string, string, string, uint64, error) {
	if subject != "owner" || run != "run" || binding != "binding" || controller != "controller" {
		return "", "", "", 0, mutation.ErrBlocked
	}
	return "/trusted/workspace", "provider-workspace", "/trusted/carrier", 1, nil
}

type submitWire struct {
	submission *publicv1.SubmitTurnRequest
	reads      int
	badKey     bool
	err        error
}

func (p *submitWire) SubmitTurn(_ context.Context, request *publicv1.SubmitTurnRequest) (*publicv1.SubmitTurnAccepted, error) {
	p.submission = request
	if p.err != nil {
		return nil, p.err
	}
	key := request.GetIdempotencyKey()
	if p.badKey {
		key = "other"
	}
	run := validRun()
	run.RunId = "run"
	return &publicv1.SubmitTurnAccepted{IdempotencyKey: key, AcceptedTurn: &publicv1.TurnProjection{RunId: "run", TurnId: "turn"}, Run: run}, nil
}

func TestSubmitRevisionRefusalRequiresExactPublishedDisposition(t *testing.T) {
	base := &publicv1.DolgoraeErrorDetail{DetailVersion: 1, DolgoraeErrorCode: "RUN_STATE_CONFLICT", RunId: proto.String("run"),
		Action:                 publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT,
		RetryClassification:    publicv1.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN,
		RecoveryClassification: publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED}
	for _, q := range []struct {
		name   string
		change func(*publicv1.DolgoraeErrorDetail)
		status connect.Code
		copies int
		want   bool
	}{
		{"qualified refusal", nil, connect.CodeAborted, 1, true},
		{"status only", nil, connect.CodeAborted, 0, false},
		{"duplicate detail", nil, connect.CodeAborted, 2, false},
		{"wrong status", nil, connect.CodeUnavailable, 1, false},
		{"foreign Run", func(d *publicv1.DolgoraeErrorDetail) { d.RunId = proto.String("foreign") }, connect.CodeAborted, 1, false},
		{"new detail version", func(d *publicv1.DolgoraeErrorDetail) { d.DetailVersion++ }, connect.CodeAborted, 1, false},
		{"transport failure", func(d *publicv1.DolgoraeErrorDetail) { d.DolgoraeErrorCode = "TRANSPORT_FAILURE" }, connect.CodeAborted, 1, false},
		{"unknown effect", func(d *publicv1.DolgoraeErrorDetail) {
			d.RecoveryClassification = publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_OUTCOME_UNKNOWN
		}, connect.CodeAborted, 1, false},
		{"retry exact key", func(d *publicv1.DolgoraeErrorDetail) {
			d.RetryClassification = publicv1.RetryClassification_RETRY_CLASSIFICATION_EXACT_IDEMPOTENCY_KEY
		}, connect.CodeAborted, 1, false},
		{"reconcile required", func(d *publicv1.DolgoraeErrorDetail) {
			d.Action = publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_RECONCILE_RUN
		}, connect.CodeAborted, 1, false},
		{"unknown field", func(d *publicv1.DolgoraeErrorDetail) { d.ProtoReflect().SetUnknown([]byte{0xf8, 0x07, 0x01}) }, connect.CodeAborted, 1, false},
	} {
		t.Run(q.name, func(t *testing.T) {
			d := proto.Clone(base).(*publicv1.DolgoraeErrorDetail)
			if q.change != nil {
				q.change(d)
			}
			rpc := connect.NewError(q.status, errors.New("RUN_STATE_CONFLICT text is not proof"))
			for range q.copies {
				detail, err := connect.NewErrorDetail(d)
				if err != nil {
					t.Fatal(err)
				}
				rpc.AddDetail(detail)
			}
			if got := submitRevisionRejected(rpc, "run"); got != q.want {
				t.Fatalf("qualified refusal=%v, want %v", got, q.want)
			}
		})
	}
}
func (p *submitWire) GetRun(context.Context, *publicv1.GetRunRequest) (*publicv1.GetRunResponse, error) {
	p.reads++
	run := validRun()
	run.RunId = "run"
	return &publicv1.GetRunResponse{Run: run}, nil
}
func (p *submitWire) ListRunTimelineItems(context.Context, *publicv1.ListRunTimelineItemsRequest) (*publicv1.ListRunTimelineItemsResponse, error) {
	p.reads++
	return &publicv1.ListRunTimelineItemsResponse{Items: []*publicv1.TimelineItem{{RunId: "run", TurnId: "unrelated-turn"}}}, nil
}

func TestSubmitAdapterUsesTrustedPathsAndDoesNotInferAcceptanceFromHistory(t *testing.T) {
	message := &publicv1.SubmitTurnRequest{Run: &publicv1.RunRef{Workspace: &publicv1.WorkspaceRef{AbsolutePath: "/browser/untrusted",
		ExpectedWorkspaceId: "provider-workspace"}, RunId: "run"},
		Controller:     &publicv1.ControllerCarrierRef{AbsoluteFilePath: "/browser/untrusted-carrier", ExpectedControllerId: "controller", ExpectedControllerGeneration: 1},
		IdempotencyKey: "same-key", Message: "prompt-canary", ExpectedStateRevision: 4}
	b, err := proto.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	port := &submitWire{}
	provider := SubmitProvider{Port: port, Bindings: submitBindings{}}
	request := mutation.SubmitRequest{OperationID: "attempt", SubjectID: "owner", RunID: "run", BindingID: "binding", ControllerID: "controller",
		IdempotencyKey: "same-key", Canonical: b, CreatedAt: time.Now()}
	turn, err := provider.SubmitTurn(t.Context(), request)
	if err != nil || turn != "turn" || port.submission.GetRun().GetWorkspace().GetAbsolutePath() != "/trusted/workspace" ||
		port.submission.GetController().GetAbsoluteFilePath() != "/trusted/carrier" {
		t.Fatalf("submit path reconstruction = %q, %+v, %v", turn, port.submission, err)
	}
	proof, err := provider.ReconcileTurn(t.Context(), mutation.SubmitReference{OperationID: "attempt", SubjectID: "owner", RunID: "run", BindingID: "binding", ControllerID: "controller"})
	if err != nil || proof.Status != "unknown" || port.reads != 2 {
		t.Fatalf("history inferred acceptance = %+v, %v, reads=%d", proof, err, port.reads)
	}
	port.badKey = true
	if _, err := provider.SubmitTurn(t.Context(), request); !errors.Is(err, ErrInvalidProjection) {
		t.Fatalf("mismatched accepted key = %v", err)
	}
	port.badKey = false
	detail, err := connect.NewErrorDetail(&publicv1.DolgoraeErrorDetail{DetailVersion: 1, DolgoraeErrorCode: "RUN_STATE_CONFLICT", RunId: proto.String("run"),
		Action:                 publicv1.RequiredClientAction_REQUIRED_CLIENT_ACTION_REFRESH_SNAPSHOT,
		RetryClassification:    publicv1.RetryClassification_RETRY_CLASSIFICATION_FORBIDDEN,
		RecoveryClassification: publicv1.RecoveryClassification_RECOVERY_CLASSIFICATION_SNAPSHOT_REQUIRED})
	if err != nil {
		t.Fatal(err)
	}
	rpc := connect.NewError(connect.CodeAborted, errors.New("private provider message"))
	rpc.AddDetail(detail)
	port.err = rpc
	if _, err := provider.SubmitTurn(t.Context(), request); !errors.Is(err, mutation.ErrSubmitRejected) {
		t.Fatalf("qualified revision refusal became unknown: %v", err)
	}
	port.err = context.DeadlineExceeded
	if _, err := provider.SubmitTurn(t.Context(), request); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, mutation.ErrSubmitRejected) {
		t.Fatalf("deadline became a no-effect refusal: %v", err)
	}
	port.err = nil
	port.submission = nil
	request.Canonical = append(append([]byte(nil), b...), 0xf8, 0x07, 0x01)
	if _, err := provider.SubmitTurn(t.Context(), request); !errors.Is(err, mutation.ErrInvalid) || port.submission != nil {
		t.Fatalf("unknown request field reached provider: %v", err)
	}
}
