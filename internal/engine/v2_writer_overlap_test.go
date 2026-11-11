package engine_test

import (
	"context"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"google.golang.org/protobuf/proto"
	"strings"
	"testing"
	"time"
)

func TestV2WriterReleaseUnfinishedAndLegacyStillExcludeOtherMutations(t *testing.T) {
	for _, kind := range []string{"unfinished-v2", "legacy"} {
		for _, action := range []string{"submit", "interaction", "close"} {
			t.Run(kind+"/"+action, func(t *testing.T) {
				store, e, p, id, _ := releaseFixture(t)
				ctx := t.Context()
				b, err := store.Engine().Binding(ctx, "sub-1", id)
				if err != nil {
					t.Fatal(err)
				}
				ws, err := e.Workspaces.Revalidate(ctx, "sub-1", b.WorkspaceID)
				if err != nil {
					t.Fatal(err)
				}
				carrier, _, err := e.Controllers.Resolve(ctx, "sub-1", b.ControllerBindingID)
				if err != nil {
					t.Fatal(err)
				}
				bound := provider.Bound{Binding: b, Workspace: ws, Carrier: carrier}
				if kind == "unfinished-v2" {
					_, dispatch, err := store.Engine().BeginV2Release(ctx, bound, "reserved", 7, provider.WriterStatusV2{StateRevision: 5, WriterGeneration: 3})
					if err != nil || !dispatch {
						t.Fatal("reserve unfinished release", dispatch, err)
					}
				} else {
					now := time.Now().UTC()
					a, dispatch, err := store.Attempts().BeginMutation(ctx, storage.MutationAttempt{OperationAttempt: storage.OperationAttempt{OperationID: "legacy-release", SubjectID: "sub-1", Kind: "ReleaseWriter", RequestSHA256: strings.Repeat("a", 64), ControllerReferences: []storage.ControllerReference{{Role: "source", BindingID: b.ControllerBindingID, ExpectedControllerID: carrier.ControllerID}}, State: "pending", CreatedAt: now}, TargetRef: b.RunID, DeadlineAt: now.Add(time.Minute), ReconciliationRoute: "run_writer", WriterRevisionBefore: 5, WriterGenerationBefore: 3})
					if err != nil || !dispatch {
						t.Fatal("reserve legacy release", dispatch, err)
					}
					if err = store.WriterAttempts().FinishWriter(ctx, a.OperationID, ""); err != nil {
						t.Fatal(err)
					}
				}
				var mutationErr error
				switch action {
				case "submit":
					draft, err := e.SaveDraft(ctx, "sub-1", id, 0, "blocked request")
					if err != nil {
						t.Fatal(err)
					}
					p.submitTurnFn = func(context.Context, *pb.SubmitTurnRequest) (*pb.SubmitTurnAccepted, error) {
						t.Error("overlapping Submit dispatched")
						return nil, nil
					}
					_, mutationErr = e.Submit(ctx, "sub-1", id, draft.Revision, "blocked-submit", "")
				case "interaction":
					p.run.Lifecycle = pb.RunLifecycle_RUN_LIFECYCLE_RUNNING
					p.run.ActiveTurn = &pb.TurnProjection{TurnId: "turn-active"}
					p.run.PendingInteractionCount = 1
					p.pending = true
					p.card.Stamp = proto.Clone(p.run.Stamp).(*pb.ProjectionStamp)
					_, mutationErr = e.ResolveInteraction(ctx, "sub-1", id, interactionInput())
				case "close":
					_, mutationErr = e.Close(ctx, "sub-1", id, "blocked-close", true, false)
				}
				if mutationErr == nil || len(p.submitRequests) != 0 || len(p.requests) != 0 || p.closeCalls != 0 || p.releases.Load() != 0 {
					t.Fatal("noneligible SQL exception admitted overlap", mutationErr)
				}
			})
		}
	}
}
