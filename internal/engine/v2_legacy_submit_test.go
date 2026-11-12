package engine_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
)

func TestAcceptedLegacyCannotReplayModernUnknownOrAlterOriginalMaterial(t *testing.T) {
	_, e, p, _, _, files, _ := newV2EngineHarness(t)
	created := bindEdgeSession(t, e, p)
	id := created.Session.ID
	draft, err := e.SaveDraft(t.Context(), "sub-1", id, 0, "original request")
	if err != nil {
		t.Fatal(err)
	}
	p.submitTurnFn = func(context.Context, *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("fixture dispatch outcome unknown"))
	}
	unknown, err := e.Submit(t.Context(), "sub-1", id, draft.Revision, "unknown-before-legacy", "")
	if err != nil || !unknown.Attempt.Locked || unknown.Attempt.State != "unknown" {
		t.Fatal(unknown, err)
	}
	original := unknown.Attempt
	filename := filepath.Join(files.Root, original.ReplayRelpath)
	before, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	newer, err := e.SaveDraft(t.Context(), "sub-1", id, draft.Revision, "newer unsent draft")
	if err != nil {
		t.Fatal(err)
	}
	get := p.getRunFn
	p.getRunFn = func(ctx context.Context, q *pb.GetRunRequest) (*pb.GetRunResponse, error) {
		v, err := get(ctx, q)
		if err == nil {
			v.Run.RecordCompatibility = pb.RecordCompatibility_RECORD_COMPATIBILITY_ACCEPTED_LEGACY_READ_RECOVER_CLOSE
		}
		return v, err
	}
	p.lookupOpFn = func(_ context.Context, q *pb.LookupOperationRequest) (*pb.LookupOperationResponse, error) {
		return &pb.LookupOperationResponse{Result: &pb.LookupOperationResponse_Absent{Absent: &pb.AbsentOperation{Operation: q.Operation, CompleteAuthoritativeLookup: true, RetainedNamespaceFence: "original-fixture-fence"}}}, nil
	}
	lookups, submits := len(p.lookupRequests), len(p.submitRequests)
	out, err := e.ResolveUnknownSubmit(t.Context(), "sub-1", id, original.AttemptID, "REPLAY_EXACT")
	if err != nil || !out.Attempt.Locked || out.Attempt.State != "unknown" || out.Attempt.RetryUsed ||
		out.Attempt.IdempotencyKey != original.IdempotencyKey || out.Attempt.CredentialID != original.CredentialID ||
		out.Attempt.ReplaySHA256 != original.ReplaySHA256 || len(p.lookupRequests) != lookups+1 || len(p.submitRequests) != submits ||
		out.Draft.Revision != newer.Revision || out.Draft.Content != newer.Content {
		t.Fatal("legacy classification changed uncertainty or authorized replay", out, err)
	}
	after, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("original immutable request changed", err)
	}
}
