package engine_test

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/engine"
	"google.golang.org/protobuf/proto"
)

func TestEngineCreationProfileRefusalHasNoEffects(t *testing.T) {
	for name, change := range map[string]func(*pb.GetProfileResponse){
		"old-compatible": func(r *pb.GetProfileResponse) { r.Profile.RuntimeVersion = proto.String("0.171.9") },
		"old-unverified": func(r *pb.GetProfileResponse) {
			r.Profile.RuntimeVersion = proto.String("0.171.9")
			r.Profile.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED
		},
		"missing-version": func(r *pb.GetProfileResponse) { r.Profile.RuntimeVersion = nil },
		"unavailable": func(r *pb.GetProfileResponse) {
			r.Profile.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNAVAILABLE
		},
		"blocked":         func(r *pb.GetProfileResponse) { r.Profile.Blockers = []*pb.CapabilityBlocker{{}} },
		"wrong-name":      func(r *pb.GetProfileResponse) { r.Profile.Name = "other" },
		"missing-context": func(r *pb.GetProfileResponse) { r.Context = nil },
		"missing-lane":    func(r *pb.GetProfileResponse) { r.Profile.SupportedExecutionLanes = nil },
		"model-absent":    func(r *pb.GetProfileResponse) { r.Profile.Models[0].ModelId = "other" },
		"effort-absent":   func(r *pb.GetProfileResponse) { r.Profile.Models[0].SupportedEfforts = []string{"low"} },
		"duplicate-model": func(r *pb.GetProfileResponse) {
			r.Profile.Models = append(r.Profile.Models, proto.Clone(r.Profile.Models[0]).(*pb.ModelCapability))
		},
		"foreign-validation-context": func(*pb.GetProfileResponse) {},
	} {
		t.Run(name, func(t *testing.T) {
			store, e, p, _, ctrl, _, _ := newV2EngineHarness(t)
			current, err := p.GetProfile(t.Context(), &pb.GetProfileRequest{ProfileName: "default"})
			if err != nil {
				t.Fatal(err)
			}
			change(current)
			p.getProfileFn = func(context.Context, *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
				return current, nil
			}
			if name == "foreign-validation-context" {
				p.validateProvFn = func(_ context.Context, req *pb.ValidateProvisioningRequest) (*pb.ValidateProvisioningResponse, error) {
					return &pb.ValidateProvisioningResponse{Context: &pb.ResponseContext{ServerInstanceId: "other-server"}, Captured: req.Input}, nil
				}
			}
			_, err = e.CreateSession(t.Context(), "sub-1", engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "refused"})
			if !errors.Is(err, engine.ErrSetupRequired) || ctrl.seq != 0 || len(p.startRequests) != 0 {
				t.Fatal("refused Profile reached allocation or dispatch", err, ctrl.seq, len(p.startRequests))
			}
			open, err := store.Engine().ListOpenCreations(t.Context(), "sub-1")
			if err != nil || len(open) != 0 {
				t.Fatal("refused Profile persisted creation", open, err)
			}
		})
	}
}

func TestEngineHostCaptureAcceptsUnverifiedSuccessorAndKeepsOriginalAttempt(t *testing.T) {
	_, e, p, ws, ctrl, writes, root := newV2EngineHarness(t)
	entry, err := ws.Revalidate(t.Context(), "sub-1", "ws-local-1")
	if err != nil {
		t.Fatal(err)
	}
	input := makeProvisioningSnapshot(entry.ProviderID, entry.CanonicalRoot, pb.CreationMode_CREATION_MODE_WRITABLE, "gpt-5", "medium")
	file := writeProvisioningFile(t, root, input)
	e.AttachV2(p, writes, ws, ctrl, nil, file)
	current, err := p.GetProfile(t.Context(), &pb.GetProfileRequest{ProfileName: "default"})
	if err != nil {
		t.Fatal(err)
	}
	current.Profile.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED
	current.Profile.RuntimeVersion = proto.String("0.172.1")
	p.getProfileFn = func(context.Context, *pb.GetProfileRequest) (*pb.GetProfileResponse, error) { return current, nil }
	p.startRunFn = func(context.Context, *pb.StartRunRequest) (*pb.StartRunResponse, error) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("lost response"))
	}
	in := engine.CreateSessionInput{WorkspaceID: "ws-local-1", Mode: "can_edit", ClientAttemptID: "original"}
	first, err := e.CreateSession(t.Context(), "sub-1", in)
	if err != nil || first.Creation.State != "unknown" || ctrl.seq != 1 || len(p.startRequests) != 1 {
		t.Fatal("eligible Unverified host capture refused", first, err)
	}
	p.getProfileFn = func(context.Context, *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
		t.Fatal("existing attempt passed through new-creation gate")
		return nil, nil
	}
	again, err := e.CreateSession(t.Context(), "sub-1", in)
	if err != nil || again.Creation.AttemptID != first.Creation.AttemptID || ctrl.seq != 1 || len(p.startRequests) != 1 {
		t.Fatal("original attempt changed binding or redispatched", again, err)
	}
}
