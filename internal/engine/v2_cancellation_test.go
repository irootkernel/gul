package engine_test

import (
	"context"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

type cancellingLifecyclePort struct {
	*lifecyclePort
	cancel context.CancelFunc
}

func (p cancellingLifecyclePort) InterruptTurn(ctx context.Context, q *pb.InterruptTurnRequest) (*pb.RunMutationResponse, error) {
	out, err := p.lifecyclePort.InterruptTurn(ctx, q)
	p.cancel()
	return out, err
}
func (p cancellingLifecyclePort) CloseRun(ctx context.Context, q *pb.CloseRunRequest) (*pb.RunMutationResponse, error) {
	out, err := p.lifecyclePort.CloseRun(ctx, q)
	p.cancel()
	return out, err
}
func TestV2TokenlessCancellationAfterDispatchPersistsWithoutReplay(t *testing.T) {
	for _, kind := range []string{"interrupt", "close"} {
		t.Run(kind, func(t *testing.T) {
			_, e, p, id, _ := lifecycleFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			wrapped := cancellingLifecyclePort{lifecyclePort: p, cancel: cancel}
			e.AttachV2(wrapped, e.V2Store, e.Workspaces, e.Controllers, nil, e.ProvisioningFile)
			if kind == "interrupt" {
				p.run.ActiveTurn = &pb.TurnProjection{TurnId: "captured"}
				out, err := e.Interrupt(ctx, "sub-1", id, "cancel-after-dispatch", true)
				if err != nil || out.Status != "requested" || ctx.Err() == nil {
					t.Fatal("cancelled caller lost persisted acknowledgement", out, err)
				}
				duplicate, err := e.Interrupt(t.Context(), "sub-1", id, "cancel-after-dispatch", true)
				if err != nil || duplicate.AttemptID != out.AttemptID || p.interruptCalls != 1 {
					t.Fatal("cancelled interrupt resent", err)
				}
			} else {
				out, err := e.Close(ctx, "sub-1", id, "cancel-after-dispatch", true, false)
				if err != nil || out.Status != "in_progress" || ctx.Err() == nil {
					t.Fatal("cancelled caller lost retained close", out, err)
				}
				duplicate, err := e.Close(t.Context(), "sub-1", id, "cancel-after-dispatch", true, false)
				if err != nil || duplicate.AttemptID != out.AttemptID || p.closeCalls != 1 || duplicate.Status == "confirmed" {
					t.Fatal("cancelled close resent or fabricated terminal result", err)
				}
			}
		})
	}
}
