package host

import (
	"context"
	"time"

	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
)

type controllerFilePicker interface {
	PickFile(context.Context, string) (string, error)
}

func (r *Runtime) AdoptControllerFromPicker(ctx context.Context, subject, id string, picker controllerFilePicker) error {
	if r == nil || r.Controllers == nil || picker == nil || r.config.V2Port == nil || r.config.V2Caps == nil {
		return session.ErrCarrierUnavailable
	}
	trusted, err := r.store.Presentation().AccountSubject(ctx)
	if err != nil || trusted != subject {
		return session.ErrCarrierUnavailable
	}
	selected, err := picker.PickFile(ctx, "controller")
	if err != nil {
		return err
	}
	key, err := r.Controllers.SelectionKey(ctx, selected)
	selected = ""
	if err != nil {
		return err
	}
	return r.AdoptController(ctx, subject, id, key)
}

func (r *Runtime) refreshAdoptedControllerV2(ctx context.Context, bound provider.Bound, expectedServer string) error {
	p := r.config.V2Port
	adapter, err := provider.NewV2(p, nil)
	if err != nil {
		return session.ErrCarrierUnavailable
	}
	fresh, err := adapter.OperatorView(ctx, bound)
	if err != nil {
		return session.ErrCarrierUnavailable
	}
	server := fresh.Capabilities.GetContext().GetServerInstanceId()
	meta, err := r.store.Presentation().ControllerCredential(ctx, bound.Binding.SubjectID, bound.Binding.ControllerBindingID)
	if err != nil || server == "" || (expectedServer != "" && server != expectedServer) || fresh.Run.GetController().GetInstanceId() != meta.InstanceID {
		return session.ErrCarrierUnavailable
	}
	profile, err := p.GetProfile(ctx, &pb.GetProfileRequest{ProfileName: fresh.Run.GetConfiguration().GetProfileName()})
	if err != nil || profile.GetContext().GetServerInstanceId() != server || profile.GetProfile().GetName() != fresh.Run.GetConfiguration().GetProfileName() || (profile.GetProfile().GetCompatibility() != pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE && profile.GetProfile().GetCompatibility() != pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED) {
		return session.ErrCarrierUnavailable
	}
	for _, card := range fresh.Cards {
		if _, err := adapter.CardDetail(ctx, bound, card.ID); err != nil {
			return session.ErrCarrierUnavailable
		}
	}
	if _, err := adapter.LatestTimeline(ctx, bound); err != nil {
		return session.ErrCarrierUnavailable
	}
	// The exact file identity must still match after all dependent reads.
	if _, err := r.Controllers.Resolve(ctx, bound.Binding.SubjectID, bound.Binding.ControllerBindingID); err != nil {
		return session.ErrCarrierUnavailable
	}
	pending, err := r.store.Presentation().ControllerRefreshPending(ctx, bound.Binding.ControllerBindingID)
	if err != nil {
		return err
	}
	if pending {
		return r.store.Presentation().CompleteControllerRefresh(ctx, bound.Binding)
	}
	return nil
}

func (r *Runtime) adoptControllerV2(ctx context.Context, subject, id, key string) error {
	if r.Controllers == nil || r.Reads == nil || subject == "" || id == "" {
		return session.ErrCarrierUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r.syncMu.Lock()
	defer r.syncMu.Unlock()
	return r.Reads.WithControllerAdoption(ctx, subject, id, func() error {
		previous, err := r.store.Presentation().Binding(ctx, subject, id)
		if err != nil {
			return session.ErrCarrierUnavailable
		}
		attachment, err := r.Workspaces.Revalidate(ctx, subject, previous.WorkspaceID)
		if err != nil {
			return session.ErrCarrierUnavailable
		}
		p := r.config.V2Port
		caps, err := p.GetCapabilities(ctx, &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 2, MaximumProtocolVersion: 2})
		if err != nil || provider.ValidateCapabilitiesV2(caps, provider.RequiredT2MethodsV2()...) != nil {
			return session.ErrCarrierUnavailable
		}
		server := caps.GetContext().GetServerInstanceId()
		ref := &pb.RunRef{Workspace: &pb.WorkspaceRef{AbsolutePath: attachment.CanonicalRoot, ExpectedWorkspaceId: attachment.ProviderID}, RunId: previous.RunID}
		response, err := p.GetRun(ctx, &pb.GetRunRequest{Run: ref})
		if err != nil || response.GetContext().GetServerInstanceId() != server {
			return session.ErrCarrierUnavailable
		}
		run := response.GetRun()
		ctrl := run.GetController()
		if _, err := provider.ProjectionFromRunV2(run, provider.Bound{Binding: previous, Workspace: attachment}); err != nil {
			return session.ErrCarrierUnavailable
		}
		if ctrl.GetKind() != pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT || ctrl.GetSubjectId() != subject || ctrl.GetGeneration() == 0 {
			return session.ErrCarrierUnavailable
		}
		meta, carrier, err := r.Controllers.Validate(ctx, subject, key, ctrl.GetControllerId(), ctrl.GetGeneration())
		if err != nil || ctrl.GetInstanceId() != meta.InstanceID {
			return session.ErrCarrierUnavailable
		}
		verified, err := p.VerifyController(ctx, &pb.VerifyControllerRequest{Run: ref, Controller: &pb.ControllerCarrierRef{AbsoluteFilePath: carrier.AbsolutePath, ExpectedControllerId: carrier.ControllerID, ExpectedControllerGeneration: carrier.Generation}})
		if err != nil || verified.GetContext().GetServerInstanceId() != server || verified.GetRunId() != previous.RunID ||
			verified.GetController().GetControllerId() != carrier.ControllerID || verified.GetController().GetGeneration() != carrier.Generation ||
			verified.GetController().GetInstanceId() != meta.InstanceID || verified.GetController().GetSubjectId() != subject ||
			verified.GetController().GetKind() != pb.ControllerKind_CONTROLLER_KIND_INTERACTIVE_CLIENT ||
			len(verified.ProtoReflect().GetUnknown()) != 0 || len(verified.GetController().ProtoReflect().GetUnknown()) != 0 ||
			verified.GetVerifiedAt() == nil || verified.GetVerifiedAt().CheckValid() != nil ||
			verified.GetVerifiedAt().AsTime().After(time.Now().Add(time.Minute)) || time.Since(verified.GetVerifiedAt().AsTime()) > time.Minute {
			return session.ErrCarrierUnavailable
		}
		current, _, err := r.Controllers.Validate(ctx, subject, key, carrier.ControllerID, carrier.Generation)
		if err != nil || current.FileIdentity != meta.FileIdentity {
			return session.ErrCarrierUnavailable
		}
		stored, err := r.store.Presentation().ControllerCredential(ctx, subject, previous.ControllerBindingID)
		binding := previous
		// Retry after a successful CAS and failed refresh rechecks the current
		// exact file without allocating another binding or dropping old records.
		if err != nil || stored.CredentialKey != key || stored.ExpectedControllerID != meta.ExpectedControllerID || stored.Generation != meta.Generation || stored.FileIdentity != meta.FileIdentity {
			identity, err := uuid.NewV7()
			if err != nil {
				return session.ErrCarrierUnavailable
			}
			meta.BindingID = identity.String()
			meta.AllocationStarted = true
			binding, err = r.store.Presentation().AdoptCredentialV2(ctx, previous, meta)
			if err != nil {
				return session.ErrCarrierUnavailable
			}
		}
		return r.refreshAdoptedControllerV2(ctx, provider.Bound{Binding: binding, Workspace: attachment, Carrier: carrier}, server)
	})
}
