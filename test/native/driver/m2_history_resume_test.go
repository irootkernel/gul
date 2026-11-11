package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

type submitStatusProbe struct {
	submitStatusChecker
	responses []*v2.SubmitAttemptSummary
	requests  []*v2.ResolveUnknownSubmitRequest
}

func (p *submitStatusProbe) ResolveUnknownSubmit(_ context.Context, q *connect.Request[v2.ResolveUnknownSubmitRequest]) (*connect.Response[v2.ResolveUnknownSubmitResponse], error) {
	p.requests = append(p.requests, q.Msg)
	index := min(len(p.requests)-1, len(p.responses)-1)
	return connect.NewResponse(&v2.ResolveUnknownSubmitResponse{Attempt: p.responses[index]}), nil
}

func TestM2UnknownSubmitObservesOriginalWithoutReplay(t *testing.T) {
	original := &v2.SubmitAttemptSummary{AttemptId: "attempt", ClientAttemptId: "original-key", SessionId: "session", Status: v2.AttemptStatus_ATTEMPT_STATUS_UNKNOWN, ReplayAllowed: true}
	accepted := &v2.SubmitAttemptSummary{AttemptId: "attempt", ClientAttemptId: "original-key", SessionId: "session", Status: v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED, AcceptedTurnId: "original-turn"}
	probe := &submitStatusProbe{responses: []*v2.SubmitAttemptSummary{original, accepted}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := observeUnknownSubmit(ctx, probe, original, connect.NewRequest[v2.ResolveUnknownSubmitRequest])
	if err != nil || got != accepted || len(probe.requests) != 2 {
		t.Fatalf("original result not reconciled: %v %v", got, err)
	}
	for _, q := range probe.requests {
		if q.SessionId != "session" || q.AttemptId != "attempt" || q.Action != v2.SubmitRecoveryAction_SUBMIT_RECOVERY_ACTION_CHECK_STATUS {
			t.Fatalf("changed operation or replayed: %v", q)
		}
	}
	probe = &submitStatusProbe{responses: []*v2.SubmitAttemptSummary{original}}
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := observeUnknownSubmit(ctx, probe, original, connect.NewRequest[v2.ResolveUnknownSubmitRequest]); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("not-found/replay-allowed result escaped observation bound: %v", err)
	}
	probe = &submitStatusProbe{responses: []*v2.SubmitAttemptSummary{{AttemptId: "another", ClientAttemptId: "original-key", SessionId: "session", Status: v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED, AcceptedTurnId: "turn"}}}
	if _, err := observeUnknownSubmit(context.Background(), probe, original, connect.NewRequest[v2.ResolveUnknownSubmitRequest]); err == nil {
		t.Fatal("accepted changed operation identity")
	}
}
