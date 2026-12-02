package router

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

type RenderRequest struct {
	Workspace string `json:"workspace"`
	Version   string `json:"version_id"`
	Session   string `json:"session_id,omitempty"`
	Origins   string `json:"content_origins_key,omitempty"`
}

type RenderHandoff struct {
	URL       string    `json:"url"`
	Secret    string    `json:"secret"`
	ExpiresAt time.Time `json:"expires_at"`
}

type RenderSession struct {
	Version      string        `json:"version_id"`
	RenderOrigin string        `json:"render_origin"`
	Session      string        `json:"session_id"`
	LeaseExpires time.Time     `json:"lease_expires_at"`
	Handoff      RenderHandoff `json:"handoff"`
}

func (r *Router) libraryTarget(ctx context.Context, access Access, input RenderRequest, existing bool) (Target, Identity, *Failure) {
	if r == nil || r.resolve == nil || access.Ingress != DesktopLibrary && access.Ingress != Remote {
		return Target{}, Identity{}, denied()
	}
	if !contracts.LibraryID(input.Version) || existing && !contracts.LibraryID(input.Session) || !existing && input.Session != "" {
		return Target{}, Identity{}, invalid()
	}
	identity, failure := access.identity(ctx)
	if failure != nil {
		return Target{}, Identity{}, failure
	}
	if r.ownerPairing {
		return Target{}, Identity{}, denied()
	}
	target, err := r.resolve(ctx, domain.ToolHaeryong, input.Workspace, access.Ingress == Remote)
	if err != nil {
		return Target{}, Identity{}, classify(err)
	}
	if target.Service == nil || target.Registration.ID != domain.ToolHaeryong || !target.Registration.Enabled ||
		access.Ingress == Remote && !target.Registration.Remote || target.Workspace.WorkspaceID != input.Workspace {
		return Target{}, Identity{}, denied()
	}
	if existing {
		if target.OwnsPrincipal == nil {
			return Target{}, Identity{}, denied()
		}
		ok, err := target.OwnsPrincipal(ctx, serviceclient.RenderHandle(input.Version, input.Session))
		if err != nil {
			return Target{}, Identity{}, classify(err)
		}
		if !ok {
			return Target{}, Identity{}, denied()
		}
	}
	return target, identity, nil
}

// Render uses a dedicated router with a fresh resolver for the library API.
// Only its Open route can obtain and publish a one-use handoff.
func (r *Router) Render(ctx context.Context, access Access, input RenderRequest, path string, reserved []string) (any, *Failure) {
	open := path == serviceclient.RenderOpenPath
	if !open && path != serviceclient.RenderRenewPath && path != serviceclient.RenderClosePath {
		return nil, denied()
	}
	target, identity, failure := r.libraryTarget(ctx, access, input, !open)
	if failure != nil {
		return nil, failure
	}
	defer target.Service.CloseIdleConnections()
	op, ok := target.Service.OperationAt(http.MethodPost, path)
	if !ok || op.Class != "action" || op.PrincipalBound != open || op.PrincipalEnd ||
		op.Blocking || op.Cost != "" || op.Actor == "project" || op.Confirm != nil || len(op.Preconditions) != 0 ||
		op.Body != "" && op.Body != "none" || op.Requires != "" && !target.Service.HasCapability(op.Requires) ||
		access.Ingress == Remote && !remotePermitted(domain.ToolHaeryong, op, Policy{RemoteClass: "action"}) {
		return nil, incompatible()
	}
	var requestKey string
	if op.Idempotency == "key-required" {
		requestKey = newKey()
	}
	key, failure := keyFor(op, requestKey)
	if failure != nil {
		return nil, failure
	}
	call := invocation{access: access, target: target, purpose: invoke}
	wire := serviceclient.Request{
		Params:        map[string]string{"id": input.Version},
		TrustedHeader: call.trusted(identity, key),
	}
	if open {
		origins, err := contracts.LibraryOrigins(target.Service.ContentOrigins(), reserved, access.Ingress == DesktopLibrary)
		if err != nil {
			return nil, incompatible()
		}
		if input.Origins != contracts.LibraryOriginsKey(origins) {
			return nil, fail(http.StatusConflict, "stale_content_origins", contracts.ActionRefresh)
		}
		if len(origins) == 0 || target.OpenPrincipal == nil || op.Response != "json" {
			return nil, incompatible()
		}
		return call.openRenderSession(ctx, op.ID, wire, input.Version, origins)
	}
	wire.Params["session_id"] = input.Session
	resp, err := target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		return nil, classify(err)
	}
	defer resp.Body.Close()
	if failure := renderRejection(target.Service, resp); failure != nil {
		return nil, failure
	}
	if path == serviceclient.RenderClosePath && resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if path != serviceclient.RenderRenewPath || resp.StatusCode != http.StatusOK {
		return nil, invalidToolResponse()
	}
	renewed, ok := decodeRenderRenewal(resp, input.Session, time.Now())
	if !ok {
		return nil, invalidToolResponse()
	}
	return renewed, nil
}

type renderRenewal struct {
	Session      string     `json:"session_id"`
	State        string     `json:"state"`
	LeaseExpires *time.Time `json:"lease_expires_at,omitempty"`
}

func decodeRenderRenewal(resp *serviceclient.Response, session string, now time.Time) (renderRenewal, bool) {
	var renewed renderRenewal
	ok := renderData(resp, &renewed) && renewed.State == "active" && renewed.Session == session &&
		(renewed.LeaseExpires == nil || renewed.LeaseExpires.After(now))
	return renewed, ok
}

func (c invocation) openRenderSession(ctx context.Context, operation string, wire serviceclient.Request, version string, origins []string) (any, *Failure) {
	var dto RenderSession
	var rejection *Failure
	var published bool
	err := c.target.OpenPrincipal(ctx, operation, wire, func(resp *serviceclient.Response) (string, error) {
		rejection = renderRejection(c.target.Service, resp)
		if rejection != nil {
			return "", contracts.ErrIncompatible
		}
		if resp.StatusCode != http.StatusCreated || !renderData(resp, &dto) ||
			dto.Version != version || !contracts.LibraryID(dto.Session) {
			rejection = invalidToolResponse()
			return "", contracts.ErrIncompatible
		}
		origin, handoff, ok := contracts.LibraryHandoff(dto.RenderOrigin, dto.Handoff.URL, origins)
		if !ok || len(dto.Handoff.Secret) > 1024 || !validHeaderValue(dto.Handoff.Secret) ||
			strings.ContainsAny(dto.Handoff.Secret, " ") || !dto.Handoff.ExpiresAt.After(time.Now()) || dto.LeaseExpires.Before(dto.Handoff.ExpiresAt) {
			rejection = invalidToolResponse()
		}
		dto.RenderOrigin, dto.Handoff.URL = origin, handoff
		// The confirmed IDs are useful for cleanup even when presentation
		// fields in the same response are unusable.
		return serviceclient.RenderHandle(version, dto.Session), nil
	}, func(string) error {
		published = rejection == nil
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, denied()
		}
		if rejection != nil {
			return nil, rejection
		}
		return nil, classify(err)
	}
	if !published {
		return nil, rejection
	}
	if _, failure := c.access.identity(ctx); failure != nil {
		return nil, failure
	}
	return dto, nil
}

func renderData(resp *serviceclient.Response, dst any) bool {
	var envelope struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}
	if !renderJSON(resp, &envelope) || strings.TrimSpace(envelope.RequestID) == "" {
		return false
	}
	_, err := contracts.RequestObject(envelope.Data)
	return err == nil && json.Unmarshal(envelope.Data, dst) == nil
}

func renderJSON(resp *serviceclient.Response, dst any) bool {
	if len(resp.ContentType) != 1 || len(resp.ContentEncoding) != 0 {
		return false
	}
	media, _, err := mime.ParseMediaType(resp.ContentType[0])
	if err != nil || media != "application/json" {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	if err != nil || len(raw) > 16384 {
		return false
	}
	_, err = contracts.RequestObject(raw)
	return err == nil && json.Unmarshal(raw, dst) == nil
}

func renderRejection(client *serviceclient.Client, resp *serviceclient.Response) *Failure {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if remote, ok := client.ClassifyError(resp.StatusCode, raw); ok {
		return &Failure{Status: resp.StatusCode, Error: remote}
	}
	return invalidToolResponse()
}

func (r *Router) WatchRender(ctx context.Context, access Access, input RenderRequest, emit func(string) error) *Failure {
	target, identity, failure := r.libraryTarget(ctx, access, input, true)
	if failure != nil {
		return failure
	}
	defer target.Service.CloseIdleConnections()
	call := invocation{access: access, target: target, purpose: invoke}
	for index, source := range target.Service.Events() {
		if source.Mode != "sse" || source.Scope != "tool" || source.Path != "/api/v1/events" {
			continue
		}
		stream, err := target.Service.OpenSSE(ctx, index, serviceclient.Request{TrustedHeader: call.trusted(identity, "")}, "")
		if err != nil {
			return classify(err)
		}
		defer stream.Close()
		if emit("ready") != nil {
			return nil
		}
		for ctx.Err() == nil {
			event, err := stream.Next()
			if err != nil {
				return nil
			}
			if event.Resync {
				err = emit("resync.required")
			} else {
				switch event.Type {
				case "document.lifecycle_changed", "library.invalidated", "resource.invalidated", "policy.changed":
					err = emit(event.Type)
				}
			}
			if err != nil {
				return nil
			}
		}
		return nil
	}
	return incompatible()
}
