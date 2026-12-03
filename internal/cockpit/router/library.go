package router

import (
	"context"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"sync"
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
	Document  string `json:"document_id,omitempty"`
	Page      string `json:"page,omitempty"`
}

type RenderHandoff struct {
	URL       string    `json:"url"`
	Secret    string    `json:"secret"`
	ExpiresAt time.Time `json:"expires_at"`
}

type RenderSession struct {
	Version      string        `json:"version_id"`
	Page         string        `json:"page"`
	RenderOrigin string        `json:"render_origin"`
	Session      string        `json:"session_id"`
	LeaseExpires time.Time     `json:"lease_expires_at"`
	Handoff      RenderHandoff `json:"handoff"`
}

type renderContextKey struct {
	principal, producer, version, session string
}

type renderBinding struct {
	mu                                         sync.Mutex
	workspace, shell, policy, origin, document string
	ingress                                    Ingress
	acknowledged                               bool
	closed                                     time.Time
	positions                                  map[string]string
	positionKeys                               [64]string
	nextPositionKey                            int
	retireAfter                                time.Time // guarded by Router.mu
}

func (r *Router) renderBinding(key renderContextKey, access Access, workspace string) *renderBinding {
	r.mu.Lock()
	defer r.mu.Unlock()
	binding := r.renderBindings[key]
	if binding == nil || binding.workspace != workspace || binding.shell != access.ShellOrigin || binding.ingress != access.Ingress {
		return nil
	}
	return binding
}

func contextRenderKey(client *serviceclient.Client, identity Identity, version, session string) renderContextKey {
	return renderContextKey{identity.PrincipalRef, client.InstanceID() + ":" + client.BindingIdentity(), version, session}
}

func (r *Router) revokeRenderContexts(key renderContextKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.renderLeases, key)
	for ref, receipt := range r.contexts {
		if receipt.render == key {
			delete(r.contexts, ref)
		}
	}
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
	target, err := r.resolve(ctx, domain.ToolHaeryong, input.Workspace, access.Ingress == Remote)
	if err != nil {
		return Target{}, Identity{}, classify(err)
	}
	if target.Service == nil || target.Registration.ID != domain.ToolHaeryong || !target.Registration.Enabled ||
		access.Ingress == Remote && !target.Registration.Remote || target.Workspace.WorkspaceID != input.Workspace {
		return Target{}, Identity{}, denied()
	}
	if existing {
		key := contextRenderKey(target.Service, identity, input.Version, input.Session)
		if r.renderBinding(key, access, input.Workspace) == nil {
			target.Service.CloseIdleConnections()
			return Target{}, Identity{}, denied()
		}
	}
	return target, identity, nil
}

func ownsRender(ctx context.Context, target Target, input RenderRequest) *Failure {
	if target.OwnsPrincipal == nil {
		return denied()
	}
	ok, err := target.OwnsPrincipal(ctx, serviceclient.RenderHandle(input.Version, input.Session))
	if err != nil {
		return classify(err)
	}
	if !ok {
		return denied()
	}
	return nil
}

// Render uses a dedicated router with a fresh resolver for the library API.
// Only its Open route can obtain and publish a one-use handoff.
func (r *Router) Render(ctx context.Context, access Access, input RenderRequest, path string, reserved []string) (result any, failure *Failure) {
	open := path == serviceclient.RenderOpenPath
	if !open && path != serviceclient.RenderRenewPath && path != serviceclient.RenderClosePath {
		return nil, denied()
	}
	mayHaveDispatched := false
	if open {
		defer func() {
			if !mayHaveDispatched && failure != nil && failure.Status >= 400 && failure.Status < 500 {
				failure.OpenNotDispatched = true
			}
		}()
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
	call := invocation{router: r, access: access, target: target, purpose: invoke}
	wire := serviceclient.Request{
		Params:        map[string]string{"id": input.Version},
		TrustedHeader: call.trusted(identity, key),
	}
	if open {
		r.mu.Lock()
		now := time.Now()
		for key, entry := range r.renderBindings {
			if !now.Before(entry.retireAfter) {
				delete(r.renderBindings, key)
			}
		}
		full := len(r.renderBindings)+r.renderOpening >= 1024
		if !full {
			r.renderOpening++
		}
		r.mu.Unlock()
		if full {
			return nil, fail(http.StatusTooManyRequests, "busy", contracts.ActionRefresh)
		}
		defer func() {
			r.mu.Lock()
			r.renderOpening--
			r.mu.Unlock()
		}()
		policy, failure := readerPolicy(target.Service, access, input.Version, reserved)
		if failure != nil {
			return nil, failure
		}
		if policy.Block != "" {
			return nil, fail(http.StatusConflict, policy.Block, contracts.ActionRefresh)
		}
		if input.Origins != policy.Key {
			return nil, fail(http.StatusConflict, "stale_content_origins", contracts.ActionRefresh)
		}
		if len(policy.Origins) == 0 || target.OpenPrincipal == nil || op.Response != "json" {
			return nil, incompatible()
		}
		if !contracts.ConsolePage(input.Page) || !contracts.ConsoleUUID(input.Document) {
			return nil, invalid()
		}
		page, failure := call.readerPage(ctx, identity, input.Version, input.Document, input.Page)
		if failure != nil {
			return nil, failure
		}
		input.Page = page
		if target.CurrentRegistration != nil && !target.CurrentRegistration() {
			return nil, denied()
		}
		mayHaveDispatched = true
		result, rejection := call.openRenderSession(ctx, identity, op.ID, wire, input, policy)
		if rejection != nil && rejection.rendererRemoteIngress && access.Ingress == Remote {
			fresh, _, failure := r.libraryTarget(ctx, access, input, false)
			if failure == nil {
				defer fresh.Service.CloseIdleConnections()
				current, failure := readerPolicy(fresh.Service, access, input.Version, reserved)
				if failure != nil {
					return nil, failure
				}
				if current.Block == contracts.RendererRemoteUnmapped {
					return nil, fail(http.StatusConflict, current.Block, contracts.ActionRefresh)
				}
			}
		}
		return result, rejection
	}
	render := contextRenderKey(target.Service, identity, input.Version, input.Session)
	binding := r.renderBinding(render, access, input.Workspace)
	if binding == nil {
		return nil, denied()
	}
	binding.mu.Lock()
	defer binding.mu.Unlock()
	if current, failure := access.identity(ctx); failure != nil || current.PrincipalRef != identity.PrincipalRef {
		return nil, denied()
	}
	if target.CurrentRegistration != nil && !target.CurrentRegistration() || target.Service.VerifyBinding() != nil {
		return nil, denied()
	}
	closeSession := path == serviceclient.RenderClosePath
	if !binding.closed.IsZero() {
		if closeSession && time.Since(binding.closed) < time.Minute {
			return nil, nil
		}
		return nil, denied()
	}
	if failure := ownsRender(ctx, target, input); failure != nil {
		return nil, failure
	}
	if closeSession && target.ClosePrincipal == nil {
		return nil, incompatible()
	}
	wire.Params["session_id"] = input.Session
	if !closeSession && !r.renderPolicyCurrent(target, access, input.Version, render, binding, reserved) {
		return nil, fail(http.StatusConflict, "stale_content_origins", contracts.ActionRefresh)
	}
	now := time.Now()
	var resp *serviceclient.Response
	if !closeSession || !binding.acknowledged {
		var err error
		resp, err = target.Service.Do(ctx, op.ID, wire)
		if err != nil {
			return nil, classify(err)
		}
		defer resp.Body.Close()
		if failure := renderRejection(target.Service, resp); failure != nil {
			return nil, failure
		}
		if closeSession && resp.StatusCode != http.StatusNoContent {
			return nil, invalidToolResponse()
		}
	}
	if closeSession {
		binding.acknowledged = true
		r.revokeRenderContexts(render)
		// The tool already acknowledged Close. Complete the local deletion
		// even if the browser disconnects before reading its response.
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if err := target.ClosePrincipal(persist, identity.PrincipalRef, serviceclient.RenderHandle(input.Version, input.Session)); err != nil {
			return nil, classify(err)
		}
		binding.closed = time.Now()
		r.mu.Lock()
		binding.retireAfter = binding.closed.Add(time.Minute)
		r.mu.Unlock()
		return nil, nil
	}
	if path != serviceclient.RenderRenewPath || resp.StatusCode != http.StatusOK {
		return nil, invalidToolResponse()
	}
	renewed, ok := decodeRenderRenewal(resp, input.Session, now)
	if !ok {
		return nil, invalidToolResponse()
	}
	expires := now.Add(serviceclient.LostOpenLease)
	if renewed.LeaseExpires != nil {
		expires = *renewed.LeaseExpires
	}
	renewed.LeaseExpires = &expires
	r.mu.Lock()
	if _, open := r.renderLeases[render]; open {
		r.renderLeases[render] = expires
		binding.retireAfter = expires.Add(serviceclient.LostOpenLease)
	}
	r.mu.Unlock()
	return renewed, nil
}

func (r *Router) renderPolicyCurrent(target Target, access Access, version string, key renderContextKey, binding *renderBinding, reserved []string) bool {
	policy, err := target.Service.LibraryPolicy(access.ShellOrigin, version, reserved, access.Ingress == DesktopLibrary)
	return err == nil && r.renderContextActive(key) && policy.Key == binding.policy && slices.Contains(policy.Origins, binding.origin)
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

func (c invocation) openRenderSession(ctx context.Context, identity Identity, operation string, wire serviceclient.Request, input RenderRequest, policy contracts.LibraryPolicy) (any, *Failure) {
	version := input.Version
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
		origin, handoff, ok := contracts.LibraryHandoff(dto.RenderOrigin, dto.Handoff.URL, policy.Origins)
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
		if dto.Session != "" && c.target.ClosePrincipal != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			if op, ok := c.target.Service.OperationAt(http.MethodPost, serviceclient.RenderClosePath); ok {
				req := serviceclient.Request{Params: map[string]string{"id": version, "session_id": dto.Session},
					TrustedHeader: c.trusted(identity, "")}
				response, err := c.target.Service.Do(cleanup, op.ID, req)
				if err == nil {
					response.Body.Close()
					if response.StatusCode == http.StatusNoContent {
						_ = c.target.ClosePrincipal(cleanup, identity.PrincipalRef, serviceclient.RenderHandle(version, dto.Session))
					}
				}
			}
		}
		return nil, rejection
	}
	if _, failure := c.access.identity(ctx); failure != nil {
		return nil, failure
	}
	c.router.mu.Lock()
	now := time.Now()
	for key, expires := range c.router.renderLeases {
		if !now.Before(expires) {
			delete(c.router.renderLeases, key)
		}
	}
	key := contextRenderKey(c.target.Service, identity, version, dto.Session)
	c.router.renderLeases[key] = dto.LeaseExpires
	if c.router.renderBindings == nil {
		c.router.renderBindings = make(map[renderContextKey]*renderBinding)
	}
	c.router.renderBindings[key] = &renderBinding{
		workspace: input.Workspace, shell: c.access.ShellOrigin, ingress: c.access.Ingress,
		policy: policy.Key, origin: dto.RenderOrigin, document: input.Document, retireAfter: dto.LeaseExpires.Add(serviceclient.LostOpenLease),
	}
	c.router.mu.Unlock()
	dto.Page = input.Page
	return dto, nil
}

func renderData(resp *serviceclient.Response, dst any) bool {
	if len(resp.ContentType) != 1 || len(resp.ContentEncoding) != 0 {
		return false
	}
	media, _, err := mime.ParseMediaType(resp.ContentType[0])
	if err != nil || media != "application/json" {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16385))
	return err == nil && len(raw) <= 16384 && contracts.DecodeHaeryongData(resp.StatusCode, raw, dst) == nil
}

func renderRejection(client *serviceclient.Client, resp *serviceclient.Response) *Failure {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	remote, ok := client.ClassifyError(resp.StatusCode, raw)
	if resp.StatusCode == http.StatusUnauthorized {
		return fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
	}
	if ok {
		rejection := &Failure{Status: resp.StatusCode, Error: remote}
		if resp.StatusCode == http.StatusConflict && remote.Code == "INVALID_TRANSITION" ||
			resp.StatusCode == http.StatusServiceUnavailable && remote.Code == "FEATURE_NOT_READY" {
			envelope, _ := contracts.RequestObject(raw)
			native, _ := envelope["error"].(map[string]any)
			details, _ := native["details"].(map[string]any)
			if remote.Code == "INVALID_TRANSITION" && details["reason"] == "renderer_bind_conflict" {
				return fail(http.StatusConflict, "renderer_bind_conflict", contracts.ActionOperatorRepair)
			}
			rejection.rendererRemoteIngress = remote.Code == "FEATURE_NOT_READY" && details["reason"] == "renderer_remote_ingress"
		}
		return rejection
	}
	return invalidToolResponse()
}

func (r *Router) WatchRender(ctx context.Context, access Access, input RenderRequest, reserved []string, emit func(string) error) *Failure {
	target, identity, failure := r.libraryTarget(ctx, access, input, true)
	if failure != nil {
		return failure
	}
	defer target.Service.CloseIdleConnections()
	if failure := ownsRender(ctx, target, input); failure != nil {
		return failure
	}
	key := contextRenderKey(target.Service, identity, input.Version, input.Session)
	binding := r.renderBinding(key, access, input.Workspace)
	if binding == nil || !r.renderPolicyCurrent(target, access, input.Version, key, binding, reserved) {
		return denied()
	}
	if target.WatchLibrary == nil {
		return incompatible()
	}
	err := target.WatchLibrary(ctx, access, identity.PrincipalRef, input.Workspace, func(event string) error {
		if _, failure := access.identity(ctx); failure != nil {
			return serviceclient.ErrUnavailable
		}
		owned, err := target.OwnsPrincipal(ctx, serviceclient.RenderHandle(input.Version, input.Session))
		if err != nil || !owned || target.Service.VerifyBinding() != nil ||
			target.CurrentRegistration != nil && !target.CurrentRegistration() {
			return serviceclient.ErrUnavailable
		}
		if event == "policy.changed" || event == "resync.required" {
			fresh, current, failure := r.libraryTarget(ctx, access, input, true)
			if failure != nil {
				return serviceclient.ErrUnavailable
			}
			defer fresh.Service.CloseIdleConnections()
			currentKey := contextRenderKey(fresh.Service, current, input.Version, input.Session)
			if currentKey != key || !r.renderPolicyCurrent(fresh, access, input.Version, key, binding, reserved) {
				return serviceclient.ErrUnavailable
			}
		}
		return emit(event)
	})
	if err != nil && ctx.Err() == nil {
		return classify(err)
	}
	return nil
}
