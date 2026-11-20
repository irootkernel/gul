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
	"google.golang.org/protobuf/proto"
)

func TestEngineUncertainCreationDoesNotLockIndependentSessionInSameWorkspace(t *testing.T) {
	_, e, p, _, _, _, _ := newV2EngineHarness(t)
	p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost response"))
	}
	first, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "independent-a"})
	if err != nil || first.Creation.State != "unknown" {
		t.Fatal(first, err)
	}
	second, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "read_only", ClientAttemptID: "independent-b"})
	if err != nil || second.Creation.State != "unknown" {
		t.Fatal("workspace-wide lock blocked independent creation", second, err)
	}
	if len(p.startRequests) != 2 || first.Creation.ControllerID == second.Creation.ControllerID || first.Creation.IdempotencyKey == second.Creation.IdempotencyKey {
		t.Fatal("independent identities conflated")
	}
}

func TestEngineProvisioningCannotReplaceCapturedSelectionOrInstructions(t *testing.T) {
	store, e, p, _, _, _, _ := newV2EngineHarness(t)
	for name, mutate := range map[string]func(*pb.ProvisioningInput){
		"policy":       func(in *pb.ProvisioningInput) { in.Selection.PolicySnapshotDigest = "different-policy" },
		"instructions": func(in *pb.ProvisioningInput) { in.Instructions.RoleName = "different-role" },
		"workspace":    func(in *pb.ProvisioningInput) { in.Workspace.AbsolutePath += "-different" },
		"capabilities": func(in *pb.ProvisioningInput) {
			in.Selection.Configuration.RequiredCapabilities = []string{"different-capability"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p.validateProvFn = func(_ context.Context, request *pb.ValidateProvisioningRequest) (*pb.ValidateProvisioningResponse, error) {
				captured := proto.Clone(request.Input).(*pb.ProvisioningInput)
				mutate(captured)
				return &pb.ValidateProvisioningResponse{Context: &pb.ResponseContext{ServerInstanceId: "inst-1"}, Captured: captured}, nil
			}
			_, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "changed-" + name})
			if !errors.Is(err, engine.ErrSetupRequired) || len(p.startRequests) != 0 {
				t.Fatal("changed provisioning dispatched", err)
			}
		})
	}
	attempts, err := store.Engine().ListOpenCreations(t.Context(), "sub-1")
	if err != nil || len(attempts) != 0 {
		t.Fatal("invalid provisioning persisted intent", attempts, err)
	}
}

func TestEngineCreationPreservesAdmittedPurposeLabel(t *testing.T) {
	label := "admitted-purpose"
	for _, tc := range []struct {
		name  string
		label *string
	}{{name: "absent"}, {name: "captured", label: &label}} {
		t.Run(tc.name, func(t *testing.T) {
			_, e, p, revalidator, ctrl, writes, root := newV2EngineHarness(t)
			entry, err := revalidator.Revalidate(t.Context(), "sub-1", "ws-local-1")
			if err != nil {
				t.Fatal(err)
			}
			input := makeProvisioningSnapshot(entry.ProviderID, entry.CanonicalRoot, pb.CreationMode_CREATION_MODE_WRITABLE, "gpt-5", "medium")
			input.Selection.Configuration.PurposeLabel = tc.label
			file := writeProvisioningFile(t, root, input)
			e.AttachV2(p, writes, revalidator, ctrl, nil, file)
			p.startRunFn = func(_ context.Context, req *pb.StartRunRequest) (*pb.StartRunResponse, error) {
				if (req.PurposeLabel == nil) != (tc.label == nil) || req.GetPurposeLabel() != input.Selection.Configuration.GetPurposeLabel() {
					t.Fatalf("session name replaced admitted purpose label: got %v, want %v", req.PurposeLabel, tc.label)
				}
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost response"))
			}
			result, err := e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{
				WorkspaceID: "ws-local-1", Mode: "can_edit", Name: "Independent session name", ClientAttemptID: "purpose-" + tc.name,
			})
			if err != nil || result.Creation.State != "unknown" || result.Creation.SessionName != "Independent session name" {
				t.Fatal("creation did not retain independent presentation and admitted selection", result, err)
			}
		})
	}
}

func TestEngineHostProvisioningUsesOnlyDeclaredContainer(t *testing.T) {
	_, _, _, revalidator, _, _, root := newV2EngineHarness(t)
	entry, _ := revalidator.Revalidate(t.Context(), "sub-1", "ws-local-1")
	for i, data := range [][]byte{[]byte("[]"), []byte("{\"items\":[]}"), []byte("{\"schema\":\"future\",\"inputs\":[]}"), []byte("{\"schema\":\"gul.v2.provisioning-inputs/v1\",\"inputs\":[],\"other\":true}"), {0xff}} {
		name := filepath.Join(root, "invalid-"+string(rune('a'+i))+".json")
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := engine.LoadProvisioningFromFile(name, entry.ProviderID, entry.CanonicalRoot, "can_edit", "", ""); !errors.Is(err, engine.ErrSetupRequired) {
			t.Fatal("undeclared container accepted", i, err)
		}
	}
}
