package engine

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/workspace"
)

func (e *Engine) ContextRefsSupported() bool {
	return e.CachedCapabilities != nil && e.CachedCapabilities().SupportsContextRefs()
}

func (e *Engine) requireContextRefs(ctx context.Context) error {
	caps, err := e.Client.Capabilities(ctx)
	if err != nil {
		return ErrUnavailable
	}
	if caps.APIVersion != dolgoraev2.APIVersion || !caps.SupportsContextRefs() {
		return ErrProtocolIncompatible
	}
	return nil
}

func (e *Engine) sessionFilter(ctx context.Context, subject string, params ListParams) (dolgoraev2.ListSessionsFilter, error) {
	filter := dolgoraev2.ListSessionsFilter{ContextRef: params.ContextRef}
	if params.ContextRef != "" {
		if _, err := anchors.ParseWireRef(params.ContextRef); err != nil || contracts.IsPrivateRef(params.ContextRef) {
			return filter, ErrInvalid
		}
	}
	if params.WorkspaceID != "" {
		if e.Meta == nil {
			return filter, ErrNotFound
		}
		ws, err := e.Meta.WorkspaceByID(ctx, subject, params.WorkspaceID)
		if err != nil {
			return filter, ErrNotFound
		}
		filter.Workspace = ws.CanonicalRoot
	}
	if params != (ListParams{}) {
		return filter, e.requireContextRefs(ctx)
	}
	return filter, nil
}

func (e *Engine) creationContextRefs(ctx context.Context, ws workspace.Attachment, params CreateParams) ([]string, error) {
	invalid := errors.Join(ErrCreationPreflight, ErrInvalid)
	explicit, err := anchors.ParseExplicit(params.ContextRefs)
	if err != nil {
		return nil, invalid
	}
	for _, ref := range explicit {
		if contracts.IsPrivateRef(string(ref)) {
			return nil, invalid
		}
	}
	var roadmapRefs []anchors.Ref
	for _, input := range []struct{ kind, id string }{{"task", params.AnchorTaskID}, {"epic", params.AnchorEpicID}} {
		if input.id == "" {
			continue
		}
		ref, err := anchors.ParseRef("aq:aquarium:" + input.kind + ":" + input.id)
		if err != nil || contracts.IsPrivateRef(string(ref)) {
			return nil, invalid
		}
		roadmapRefs = append(roadmapRefs, ref)
	}
	gitRefs, err := ws.CreationAnchorRefs(ctx, anchors.RoadmapAnchors{TaskID: params.AnchorTaskID, EpicID: params.AnchorEpicID})
	if err != nil || len(gitRefs) == 0 {
		slog.Warn("Session Git anchors unavailable")
	}
	if len(roadmapRefs) > 0 && (err != nil || len(gitRefs) == 0) {
		return nil, invalid
	}
	if len(explicit) == 0 && len(gitRefs) == 0 {
		return nil, nil
	}

	merged := mergeCreationRefs(explicit, gitRefs, roadmapRefs)
	if merged == nil {
		return nil, invalid
	}
	if err := e.requireContextRefs(ctx); err != nil {
		if len(explicit) == 0 && len(roadmapRefs) == 0 {
			return nil, nil
		}
		if errors.Is(err, ErrProtocolIncompatible) {
			return nil, errors.Join(ErrCreationPreflight, err)
		}
		return nil, err
	}
	return anchors.EncodeExplicit(merged)
}

func mergeCreationRefs(explicit, gitRefs, roadmap []anchors.Ref) []anchors.Ref {
	refs := make([]anchors.Ref, 0, anchors.MaxRefs)
	refs = append(refs, explicit...)
	var required []anchors.Ref
	if len(roadmap) > 0 {
		required = append([]anchors.Ref{gitRefs[0]}, roadmap...)
	}
	reserved := 0
	for _, ref := range required {
		if !slices.Contains(refs, ref) {
			reserved++
		}
	}
	if len(refs)+reserved > anchors.MaxRefs {
		return nil
	}
	for _, ref := range gitRefs {
		if slices.Contains(refs, ref) {
			continue
		}
		if slices.Contains(required, ref) {
			reserved--
		} else if len(refs)+reserved == anchors.MaxRefs {
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}
