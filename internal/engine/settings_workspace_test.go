package engine_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestSettingsWorkspaceRemovalPreservesUnboundUnknownCreation(t *testing.T) {
	store, e, p, _, _, material, _ := newV2EngineHarness(t)
	p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost acknowledgement"))
	}
	result, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Name: "Unknown", Mode: "read_only", Model: "gpt-5", Effort: "low", InitialPrompt: "retained initial draft", ClientAttemptID: "settings-remove-unknown"})
	if err != nil || result.Creation.State != "unknown" {
		t.Fatal(result, err)
	}
	replayPath := filepath.Join(material.Root, result.Creation.ReplayRelpath)
	before, err := os.ReadFile(replayPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Presentation().RemoveWorkspace(t.Context(), "sub-1", "ws-local-1"); !errors.Is(err, workspace.ErrMetadataBusy) {
		t.Fatal("unknown creation was removable", err)
	}
	after, err := os.ReadFile(replayPath)
	if err != nil || string(after) != string(before) {
		t.Fatal("refusal altered replay material", err)
	}
	again, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Name: "Unknown", Mode: "read_only", Model: "gpt-5", Effort: "low", InitialPrompt: "retained initial draft", ClientAttemptID: "settings-remove-unknown"})
	if err != nil || again.Creation.IdempotencyKey != result.Creation.IdempotencyKey || len(p.startRequests) != 1 {
		t.Fatal("removal refusal retired or replayed original identity", err)
	}
}

func TestSettingsWorkspaceRemovalRacesCreationReservation(t *testing.T) {
	for range 8 {
		store, e, p, _, _, _, _ := newV2EngineHarness(t)
		p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost acknowledgement"))
		}
		begin := make(chan struct{})
		created := make(chan error, 1)
		removed := make(chan error, 1)
		go func() {
			<-begin
			_, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Name: "race", Mode: "read_only", Model: "gpt-5", Effort: "low", ClientAttemptID: "removal-race"})
			created <- err
		}()
		go func() { <-begin; removed <- store.Presentation().RemoveWorkspace(t.Context(), "sub-1", "ws-local-1") }()
		close(begin)
		createErr, removeErr := <-created, <-removed
		if removeErr == nil {
			if createErr == nil || len(p.startRequests) != 0 {
				t.Fatal("provider mutation after removal", createErr, len(p.startRequests))
			}
		} else if !errors.Is(removeErr, workspace.ErrMetadataBusy) || createErr != nil || len(p.startRequests) != 1 {
			t.Fatal("reservation/removal did not serialize", createErr, removeErr, len(p.startRequests))
		}
	}
}
