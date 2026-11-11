package engine_test

import (
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"testing"
)

func TestV2WriterReleaseMixedHeadDoesNotBlockInterrupt(t *testing.T) {
	_, e, p, id, _ := releaseFixture(t)
	p.advancePendingHead = true
	p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_RUNNING
	p.run.ActiveTurn = &pb.TurnProjection{TurnId: "live-turn"}
	state, err := e.OperatorState(t.Context(), "sub-1", id)
	if err != nil || !state.CanInterrupt {
		t.Fatal("output between reads blocked Stop", state, err)
	}
	out, err := e.Interrupt(t.Context(), "sub-1", id, "stop-active", true)
	if err != nil || p.interruptCalls != 1 || out.Status != "requested" {
		t.Fatal("fresh revision-guarded Stop blocked by unrelated pending-list head", out, err)
	}
}
