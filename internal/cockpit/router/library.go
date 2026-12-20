package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

type RenderRequest struct {
	Workspace string `json:"workspace"`
	Version   string `json:"version_id,omitempty"`
	Draft     string `json:"draft_id,omitempty"`
	IfMatch   string `json:"if_match,omitempty"`
	Session   string `json:"session_id,omitempty"`
	Origins   string `json:"content_origins_key,omitempty"`
	Document  string `json:"document_id,omitempty"`
	Page      string `json:"page,omitempty"`
	Key       string `json:"key,omitempty"`
	Recover   bool   `json:"recover,omitempty"`
}

type renderOpenKey struct {
	principal, producer, target, key string
}

type renderOpenRecord struct {
	sessionID string
	workspace string
	shell     string
	ingress   Ingress
	expires   time.Time
}

func (in RenderRequest) isDraft() bool { return in.Draft != "" }

func (in RenderRequest) targetID() string {
	if in.Draft != "" {
		return in.Draft
	}
	return in.Version
}

func (in RenderRequest) renderHandle(session string) string {
	if in.Draft != "" {
		return serviceclient.DraftRenderHandle(in.Draft, session)
	}
	return serviceclient.RenderHandle(in.Version, session)
}

type RenderSession struct {
	Version        string    `json:"version_id,omitempty"`
	Draft          string    `json:"draft_id,omitempty"`
	Page           string    `json:"page"`
	Session        string    `json:"session_id"`
	Delivery       string    `json:"delivery"`
	ContentBaseURL string    `json:"content_base_url"`
	EntryURL       string    `json:"entry_url"`
	SessionProof   string    `json:"session_proof"`
	LeaseExpires   time.Time `json:"lease_expires_at"`
}

type renderContextKey struct {
	principal, producer, target, session string
}

type renderBinding struct {
	mu                                           sync.Mutex
	workspace, shell, policy, upstream, document string
	tokenHash, handle                            string
	ingress                                      Ingress
	acknowledged                                 bool
	closed                                       time.Time
	positions                                    map[string]string
	positionKeys                                 [64]string
	nextPositionKey                              int
	retireAfter                                  time.Time // guarded by Router.mu
}

type renderTokenBinding struct {
	key          renderContextKey
	binding      *renderBinding
	kind         string
	principalRef string
	subjectID    string
	workspace    string
	serviceID    string
	bindingID    string
	upstream     string
	shell        string
	ingress      Ingress
	policy       string
	handle       string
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

func contextRenderKey(client *serviceclient.Client, identity Identity, targetID, session string) renderContextKey {
	return renderContextKey{identity.PrincipalRef, client.InstanceID() + ":" + client.BindingIdentity(), targetID, session}
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (r *Router) revokeRenderContexts(key renderContextKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.renderLeases, key)
	if b := r.renderBindings[key]; b != nil && b.tokenHash != "" {
		delete(r.renderTokens, b.tokenHash)
	}
	for ref, receipt := range r.contexts {
		if receipt.render == key {
			delete(r.contexts, ref)
		}
	}
}

// RevokePrincipal invalidates all active render leases, tokens, bindings, and
// staged contexts belonging to principalRef immediately on Gul session end.
func (r *Router) RevokePrincipal(principalRef string) {
	if r == nil || principalRef == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.renderLeases {
		if key.principal == principalRef {
			delete(r.renderLeases, key)
		}
	}
	for key, b := range r.renderBindings {
		if key.principal == principalRef {
			if b != nil && b.tokenHash != "" {
				delete(r.renderTokens, b.tokenHash)
			}
			delete(r.renderBindings, key)
		}
	}
	for tokenHash, tok := range r.renderTokens {
		if tok.principalRef == principalRef {
			delete(r.renderTokens, tokenHash)
		}
	}
	for ref, receipt := range r.contexts {
		if receipt.render.principal == principalRef {
			delete(r.contexts, ref)
		}
	}
}

func (r *Router) libraryTarget(ctx context.Context, access Access, input RenderRequest, existing bool) (Target, Identity, *Failure) {
	if r == nil || r.resolve == nil || access.Ingress != DesktopLibrary && access.Ingress != Remote {
		return Target{}, Identity{}, denied()
	}
	if (input.Version == "") == (input.Draft == "") || !contracts.LibraryID(input.targetID()) ||
		existing && !contracts.LibraryID(input.Session) || !existing && input.Session != "" {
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
		key := contextRenderKey(target.Service, identity, input.targetID(), input.Session)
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
	ok, err := target.OwnsPrincipal(ctx, input.renderHandle(input.Session))
	if err != nil {
		return classify(err)
	}
	if !ok {
		return denied()
	}
	return nil
}

func resolveRenderRoute(path string, isDraft bool) (method, opPath, mode string, ok bool) {
	switch path {
	case serviceclient.RenderOpenPath, serviceclient.DraftRenderOpenPath:
		if isDraft {
			return http.MethodPost, serviceclient.DraftRenderOpenPath, "open", true
		}
		return http.MethodPost, serviceclient.RenderOpenPath, "open", true
	case serviceclient.RenderRenewPath, serviceclient.DraftRenderRenewPath:
		if isDraft {
			return http.MethodPost, serviceclient.DraftRenderRenewPath, "renew", true
		}
		return http.MethodPost, serviceclient.RenderRenewPath, "renew", true
	case serviceclient.RenderClosePath, serviceclient.DraftRenderClosePath:
		if isDraft {
			return http.MethodDelete, serviceclient.DraftRenderClosePath, "close", true
		}
		return http.MethodPost, serviceclient.RenderClosePath, "close", true
	default:
		return "", "", "", false
	}
}

// Render uses a dedicated router with a fresh resolver for the library API.
// Open binds a single-port opaque-sandbox capability token hash to the shell origin.
func (r *Router) Render(ctx context.Context, access Access, input RenderRequest, path string, reserved []string) (result any, failure *Failure) {
	method, opPath, mode, validPath := resolveRenderRoute(path, input.isDraft())
	if !validPath {
		return nil, denied()
	}
	open := mode == "open"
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
	op, ok := target.Service.OperationAt(method, opPath)
	if !ok || op.Class != "action" || op.PrincipalBound != open || op.PrincipalEnd ||
		op.Blocking || op.Cost != "" || op.Actor == "project" || op.Confirm != nil ||
		op.Requires != "" && !target.Service.HasCapability(op.Requires) ||
		access.Ingress == Remote && !remotePermitted(domain.ToolHaeryong, op, Policy{RemoteClass: "action"}) {
		return nil, incompatible()
	}
	if !open || !input.isDraft() {
		if len(op.Preconditions) != 0 || op.Body != "" && op.Body != "none" {
			return nil, incompatible()
		}
	} else {
		if len(op.Preconditions) != 1 || op.Preconditions[0].In != "header" || op.Preconditions[0].Name != "If-Match" || op.Body != "json" {
			return nil, incompatible()
		}
	}
	var requestKey string
	if op.Idempotency == "key-required" {
		if input.Key != "" {
			if !keyPattern.MatchString(input.Key) {
				return nil, invalid()
			}
			requestKey = input.Key
		} else {
			requestKey = newKey()
		}
	} else if input.Recover {
		return nil, invalid()
	}
	if input.Recover && input.Key == "" {
		return nil, invalid()
	}
	key, failure := keyFor(op, requestKey)
	if failure != nil {
		return nil, failure
	}
	if open && input.Recover {
		okKey := renderOpenKey{identity.PrincipalRef, target.Service.InstanceID() + ":" + target.Service.BindingIdentity(), input.targetID(), input.Key}
		r.mu.Lock()
		rec, found := r.renderOpenKeys[okKey]
		r.mu.Unlock()
		if found && r.now().Before(rec.expires) &&
			rec.workspace == input.Workspace && rec.shell == access.ShellOrigin && rec.ingress == access.Ingress &&
			r.renderContextActive(contextRenderKey(target.Service, identity, input.targetID(), rec.sessionID)) {
			if target.OwnsPrincipal != nil {
				owned, err := target.OwnsPrincipal(ctx, input.renderHandle(rec.sessionID))
				if err == nil && owned {
					return nil, &Failure{
						Status:           http.StatusConflict,
						Error:            contracts.RemoteError{Code: "open_recovered", Class: contracts.ActionRefresh},
						RecoveredSession: rec.sessionID,
						LeaseExpiresAt:   rec.expires.UTC().Format(time.RFC3339Nano),
					}
				}
			}
		}
	}
	call := invocation{router: r, access: access, target: target, purpose: invoke}
	wire := serviceclient.Request{
		Params:        map[string]string{"id": input.targetID()},
		TrustedHeader: call.trusted(identity, key),
	}
	if open {
		r.mu.Lock()
		now := time.Now()
		for k, entry := range r.renderBindings {
			if !now.Before(entry.retireAfter) {
				if entry.tokenHash != "" {
					delete(r.renderTokens, entry.tokenHash)
				}
				delete(r.renderBindings, k)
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
		policy, failure := readerPolicy(target.Service, access, reserved)
		if failure != nil {
			return nil, failure
		}
		if input.Origins != policy.Key {
			return nil, fail(http.StatusConflict, "stale_content_origins", contracts.ActionRefresh)
		}
		if policy.Upstream == "" || target.OpenPrincipal == nil || op.Response != "json" {
			return nil, incompatible()
		}
		if input.Page != "" && !contracts.ConsolePage(input.Page) {
			return nil, invalid()
		}
		if input.isDraft() {
			if input.Document != "" && !contracts.ConsoleUUID(input.Document) || !contracts.ConsoleETag(input.IfMatch) {
				return nil, invalid()
			}
			if input.Page == "" {
				draft, _, failure := call.consoleNativeRead(ctx, identity, "get-drafts-id", input.Draft)
				if failure != nil {
					return nil, failure
				}
				if dp, _ := draft["default_page"].(string); dp != "" && contracts.ConsolePage(dp) {
					input.Page = dp
				} else {
					input.Page = "index.html"
				}
			}
			body, _ := json.Marshal(map[string]string{"page_path": input.Page})
			wire.Body = io.NopCloser(bytes.NewReader(body))
			wire.ContentLength = new(int64(len(body)))
			wire.TrustedHeader.Set("Content-Type", "application/json")
			wire.Header = http.Header{"If-Match": {input.IfMatch}}
		} else {
			if !contracts.ConsolePage(input.Page) || !contracts.ConsoleUUID(input.Document) {
				return nil, invalid()
			}
			page, failure := call.readerPage(ctx, identity, input.Version, input.Document, input.Page)
			if failure != nil {
				return nil, failure
			}
			input.Page = page
		}
		if target.CurrentRegistration != nil && !target.CurrentRegistration() {
			return nil, denied()
		}
		mayHaveDispatched = true
		return call.openRenderSession(ctx, identity, op.ID, wire, input, policy)
	}

	targetID := input.targetID()
	render := contextRenderKey(target.Service, identity, targetID, input.Session)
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
	closeSession := mode == "close"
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
	if !closeSession && !r.renderPolicyCurrent(target, access, render, binding, reserved) {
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
			if !closeSession || resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusGone {
				return nil, failure
			}
		}
		if closeSession && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusGone {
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
		if err := target.ClosePrincipal(persist, identity.PrincipalRef, input.renderHandle(input.Session)); err != nil {
			return nil, classify(err)
		}
		binding.closed = time.Now()
		r.mu.Lock()
		binding.retireAfter = binding.closed.Add(time.Minute)
		r.mu.Unlock()
		return nil, nil
	}
	if mode != "renew" || resp.StatusCode != http.StatusOK {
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

func (r *Router) renderPolicyCurrent(target Target, access Access, key renderContextKey, binding *renderBinding, reserved []string) bool {
	policy, err := target.Service.LibraryPolicy(access.ShellOrigin, reserved)
	return err == nil && r.renderContextActive(key) && policy.Key == binding.policy && policy.Upstream == binding.upstream
}

type renderRenewal struct {
	Session      string     `json:"session_id"`
	State        string     `json:"state"`
	LeaseExpires *time.Time `json:"lease_expires_at,omitempty"`
}

func decodeRenderRenewal(resp *serviceclient.Response, session string, now time.Time) (renderRenewal, bool) {
	var raw struct {
		Session      string     `json:"session_id"`
		State        string     `json:"state"`
		ExpiresAt    *time.Time `json:"expires_at,omitempty"`
		LeaseExpires *time.Time `json:"lease_expires_at,omitempty"`
	}
	if !renderData(resp, &raw) {
		return renderRenewal{}, false
	}
	expires := raw.ExpiresAt
	if expires == nil {
		expires = raw.LeaseExpires
	}
	ok := raw.State == "active" && raw.Session == session && (expires == nil || expires.After(now))
	return renderRenewal{Session: raw.Session, State: raw.State, LeaseExpires: expires}, ok
}

func (c invocation) openRenderSession(ctx context.Context, identity Identity, operation string, wire serviceclient.Request, input RenderRequest, policy contracts.LibraryPolicy) (any, *Failure) {
	targetID := input.targetID()
	isDraft := input.isDraft()
	expectedKind := "version"
	if isDraft {
		expectedKind = "draft"
	}
	var dto RenderSession
	var tokenHash string
	var rejection *Failure
	var published bool
	var hashOnlyReplay bool
	err := c.target.OpenPrincipal(ctx, operation, wire, func(resp *serviceclient.Response) (string, error) {
		if resp.StatusCode == http.StatusConflict {
			rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
			recoveredID, recoveredExpires, conflictFailure := c.reconcileOpenConflict(ctx, identity, targetID, isDraft, input.Key, rawBody)
			if recoveredID != "" {
				hashOnlyReplay = true
				dto = RenderSession{
					Version:      upstreamVersionFor(isDraft, targetID),
					Draft:        upstreamDraftFor(isDraft, targetID),
					Page:         input.Page,
					Session:      recoveredID,
					Delivery:     "single_port_opaque_sandbox",
					LeaseExpires: recoveredExpires,
				}
				return input.renderHandle(dto.Session), nil
			}
			rejection = conflictFailure
			return "", contracts.ErrIncompatible
		}
		rejection = renderRejection(c.target.Service, resp)
		if rejection != nil {
			return "", contracts.ErrIncompatible
		}
		var upstream struct {
			Version        string     `json:"version_id"`
			Draft          string     `json:"draft_id"`
			Session        string     `json:"session_id"`
			Delivery       string     `json:"delivery"`
			ContentBaseURL string     `json:"content_base_url"`
			EntryURL       string     `json:"entry_url"`
			ExpiresAt      *time.Time `json:"expires_at"`
			LeaseExpires   *time.Time `json:"lease_expires_at"`
		}
		if resp.StatusCode != http.StatusCreated || !renderData(resp, &upstream) || !contracts.LibraryID(upstream.Session) {
			rejection = invalidToolResponse()
			return "", contracts.ErrIncompatible
		}
		if !isDraft && upstream.Version != targetID {
			rejection = invalidToolResponse()
			return "", contracts.ErrIncompatible
		}
		if isDraft && upstream.Draft != "" && upstream.Draft != targetID {
			rejection = invalidToolResponse()
			return "", contracts.ErrIncompatible
		}
		expires := upstream.ExpiresAt
		if expires == nil {
			expires = upstream.LeaseExpires
		}
		var leaseExpires time.Time
		if expires != nil {
			leaseExpires = *expires
		}
		if input.Key != "" && upstream.ContentBaseURL == "" && upstream.EntryURL == "" &&
			upstream.Delivery == "single_port_opaque_sandbox" && expires != nil && expires.After(time.Now()) {
			hashOnlyReplay = true
			dto = RenderSession{
				Version:      upstream.Version,
				Draft:        upstream.Draft,
				Page:         input.Page,
				Session:      upstream.Session,
				Delivery:     upstream.Delivery,
				LeaseExpires: leaseExpires,
			}
			if isDraft && dto.Draft == "" {
				dto.Draft = targetID
			}
			return input.renderHandle(dto.Session), nil
		}
		baseKind, baseTok, baseRest, baseOK := contracts.ParseRenderProxyPath(upstream.ContentBaseURL)
		entryKind, entryTok, _, entryOK := contracts.ParseRenderProxyPath(upstream.EntryURL)
		if upstream.Delivery != "single_port_opaque_sandbox" ||
			!baseOK || baseKind != expectedKind || baseRest != "" ||
			!entryOK || entryKind != expectedKind || entryTok != baseTok ||
			expires == nil || !expires.After(time.Now()) {
			rejection = invalidToolResponse()
		}
		entryURL := upstream.EntryURL
		if input.Page != "" && upstream.ContentBaseURL != "" {
			segments := strings.Split(input.Page, "/")
			for i, seg := range segments {
				segments[i] = url.PathEscape(seg)
			}
			entryURL = upstream.ContentBaseURL + strings.Join(segments, "/")
		}
		tokenHash = sha256Hex(baseTok)
		dto = RenderSession{
			Version:        upstream.Version,
			Draft:          upstream.Draft,
			Page:           input.Page,
			Session:        upstream.Session,
			Delivery:       upstream.Delivery,
			ContentBaseURL: upstream.ContentBaseURL,
			EntryURL:       entryURL,
			SessionProof:   sha256Hex("haeryong.viewer.session.v1:" + baseTok),
			LeaseExpires:   leaseExpires,
		}
		if isDraft && dto.Draft == "" {
			dto.Draft = targetID
		}
		// The confirmed IDs are useful for cleanup even when presentation
		// fields in the same response are unusable.
		return input.renderHandle(dto.Session), nil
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
			closeMethod, closePath := http.MethodPost, serviceclient.RenderClosePath
			if isDraft {
				closeMethod, closePath = http.MethodDelete, serviceclient.DraftRenderClosePath
			}
			if op, ok := c.target.Service.OperationAt(closeMethod, closePath); ok {
				req := serviceclient.Request{Params: map[string]string{"id": targetID, "session_id": dto.Session},
					TrustedHeader: c.trusted(identity, "")}
				response, err := c.target.Service.Do(cleanup, op.ID, req)
				if err == nil {
					response.Body.Close()
					if response.StatusCode == http.StatusNoContent {
						_ = c.target.ClosePrincipal(cleanup, identity.PrincipalRef, input.renderHandle(dto.Session))
					}
				}
			}
		}
		return nil, rejection
	}
	if _, failure := c.access.identity(ctx); failure != nil {
		return nil, failure
	}
	handle := input.renderHandle(dto.Session)
	c.router.mu.Lock()
	now := time.Now()
	for k, expires := range c.router.renderLeases {
		if !now.Before(expires) {
			delete(c.router.renderLeases, k)
		}
	}
	for k, rec := range c.router.renderOpenKeys {
		if !now.Before(rec.expires) {
			delete(c.router.renderOpenKeys, k)
		}
	}
	key := contextRenderKey(c.target.Service, identity, targetID, dto.Session)
	c.router.renderLeases[key] = dto.LeaseExpires
	if c.router.renderBindings == nil {
		c.router.renderBindings = make(map[renderContextKey]*renderBinding)
	}
	if c.router.renderTokens == nil {
		c.router.renderTokens = make(map[string]*renderTokenBinding)
	}
	if c.router.renderOpenKeys == nil {
		c.router.renderOpenKeys = make(map[renderOpenKey]renderOpenRecord)
	}
	binding := &renderBinding{
		workspace: input.Workspace, shell: c.access.ShellOrigin, ingress: c.access.Ingress,
		policy: policy.Key, upstream: policy.Upstream, document: input.Document,
		tokenHash: tokenHash, handle: handle,
		retireAfter: dto.LeaseExpires.Add(serviceclient.LostOpenLease),
	}
	c.router.renderBindings[key] = binding
	if !hashOnlyReplay {
		c.router.renderTokens[tokenHash] = &renderTokenBinding{
			key: key, binding: binding, kind: expectedKind, principalRef: identity.PrincipalRef, subjectID: identity.SubjectID,
			workspace: input.Workspace, serviceID: c.target.Service.InstanceID(), bindingID: c.target.Service.BindingIdentity(),
			upstream: policy.Upstream, shell: c.access.ShellOrigin, ingress: c.access.Ingress, policy: policy.Key, handle: handle,
		}
	}
	if input.Key != "" {
		okKey := renderOpenKey{identity.PrincipalRef, c.target.Service.InstanceID() + ":" + c.target.Service.BindingIdentity(), targetID, input.Key}
		c.router.renderOpenKeys[okKey] = renderOpenRecord{
			sessionID: dto.Session, workspace: input.Workspace, shell: c.access.ShellOrigin, ingress: c.access.Ingress, expires: dto.LeaseExpires,
		}
	}
	c.router.mu.Unlock()
	if hashOnlyReplay {
		return nil, &Failure{
			Status:           http.StatusConflict,
			Error:            contracts.RemoteError{Code: "open_recovered", Class: contracts.ActionRefresh},
			RecoveredSession: dto.Session,
			LeaseExpiresAt:   dto.LeaseExpires.UTC().Format(time.RFC3339Nano),
		}
	}
	return dto, nil
}

// AuthorizeRenderProxy validates a live capability token binding, UDS peer
// binding, shell origin policy, and session lease for /r/ or /rd/ proxying.
func (r *Router) AuthorizeRenderProxy(ctx context.Context, shellOrigin string, ingress Ingress, kind, rawToken string, reserved []string) (string, bool) {
	if r == nil || r.resolve == nil || (kind != "version" && kind != "draft") || rawToken == "" {
		return "", false
	}
	hash := sha256Hex(rawToken)
	r.mu.Lock()
	tok := r.renderTokens[hash]
	if tok == nil || tok.kind != kind || tok.shell != shellOrigin || tok.ingress != ingress || !r.now().Before(r.renderLeases[tok.key]) {
		r.mu.Unlock()
		return "", false
	}
	binding := tok.binding
	workspace, subjectID, principalRef, serviceID, bindingID, upstream, policyKey, handle, key := tok.workspace, tok.subjectID, tok.principalRef, tok.serviceID, tok.bindingID, tok.upstream, tok.policy, tok.handle, tok.key
	r.mu.Unlock()

	binding.mu.Lock()
	closed := !binding.closed.IsZero()
	binding.mu.Unlock()
	if closed {
		return "", false
	}
	var (
		target Target
		err    error
	)
	if r.resolveRenderProxy != nil {
		target, err = r.resolveRenderProxy(ctx, subjectID, principalRef, workspace, ingress == Remote)
	} else {
		target, err = r.resolve(ctx, domain.ToolHaeryong, workspace, ingress == Remote)
	}
	if err != nil || target.Service == nil || target.Registration.ID != domain.ToolHaeryong || !target.Registration.Enabled ||
		ingress == Remote && !target.Registration.Remote || target.CurrentRegistration != nil && !target.CurrentRegistration() {
		return "", false
	}
	defer target.Service.CloseIdleConnections()
	if target.Service.InstanceID() != serviceID || target.Service.BindingIdentity() != bindingID || target.Service.VerifyBinding() != nil {
		return "", false
	}
	policy, err := target.Service.LibraryPolicy(shellOrigin, reserved)
	if err != nil || policy.Key != policyKey || policy.Upstream != upstream {
		return "", false
	}
	if target.OwnsPrincipal == nil {
		return "", false
	}
	owned, err := target.OwnsPrincipal(ctx, handle)
	if err != nil || !owned {
		return "", false
	}
	if !r.renderContextActive(key) {
		return "", false
	}
	return upstream, true
}

// ResolveRenderLoader verifies live Haeryong UDS registration, policy, and
// an active owned render session for serving /__haeryong/loader.js on shellOrigin.
func (r *Router) ResolveRenderLoader(ctx context.Context, shellOrigin string, ingress Ingress, reserved []string) (string, bool) {
	if r == nil || r.resolve == nil || ingress != DesktopLibrary && ingress != Remote {
		return "", false
	}
	type loaderCandidate struct {
		workspace, subjectID, principalRef, serviceID, bindingID, upstream, policy, handle string
		key                                                                                renderContextKey
		binding                                                                            *renderBinding
	}
	var candidates []loaderCandidate
	r.mu.Lock()
	now := r.now()
	for _, tok := range r.renderTokens {
		if tok.shell == shellOrigin && tok.ingress == ingress && now.Before(r.renderLeases[tok.key]) {
			candidates = append(candidates, loaderCandidate{
				workspace: tok.workspace, subjectID: tok.subjectID, principalRef: tok.principalRef,
				serviceID: tok.serviceID, bindingID: tok.bindingID, upstream: tok.upstream,
				policy: tok.policy, handle: tok.handle, key: tok.key, binding: tok.binding,
			})
		}
	}
	r.mu.Unlock()
	for _, cand := range candidates {
		if cand.binding != nil {
			cand.binding.mu.Lock()
			closed := !cand.binding.closed.IsZero()
			cand.binding.mu.Unlock()
			if closed {
				continue
			}
		}
		var (
			target Target
			err    error
		)
		if r.resolveRenderProxy != nil {
			target, err = r.resolveRenderProxy(ctx, cand.subjectID, cand.principalRef, cand.workspace, ingress == Remote)
		} else {
			target, err = r.resolve(ctx, domain.ToolHaeryong, cand.workspace, ingress == Remote)
		}
		if err != nil || target.Service == nil || target.Registration.ID != domain.ToolHaeryong || !target.Registration.Enabled ||
			ingress == Remote && !target.Registration.Remote || target.CurrentRegistration != nil && !target.CurrentRegistration() {
			if target.Service != nil {
				target.Service.CloseIdleConnections()
			}
			continue
		}
		if cand.serviceID != "" && target.Service.InstanceID() != cand.serviceID ||
			cand.bindingID != "" && target.Service.BindingIdentity() != cand.bindingID ||
			target.Service.VerifyBinding() != nil {
			target.Service.CloseIdleConnections()
			continue
		}
		policy, err := target.Service.LibraryPolicy(shellOrigin, reserved)
		if err != nil || policy.Upstream == "" || cand.policy != "" && policy.Key != cand.policy || policy.Upstream != cand.upstream {
			target.Service.CloseIdleConnections()
			continue
		}
		if target.OwnsPrincipal == nil {
			target.Service.CloseIdleConnections()
			continue
		}
		owned, err := target.OwnsPrincipal(ctx, cand.handle)
		if err != nil || !owned {
			target.Service.CloseIdleConnections()
			continue
		}
		target.Service.CloseIdleConnections()
		if !r.renderContextActive(cand.key) {
			continue
		}
		return cand.upstream, true
	}
	return "", false
}

func upstreamVersionFor(isDraft bool, targetID string) string {
	if isDraft {
		return ""
	}
	return targetID
}

func upstreamDraftFor(isDraft bool, targetID string) string {
	if !isDraft {
		return ""
	}
	return targetID
}

func (c invocation) reconcileOpenConflict(ctx context.Context, identity Identity, targetID string, isDraft bool, openKey string, rawBody []byte) (string, time.Time, *Failure) {
	failure := renderRejectionRaw(c.target.Service, http.StatusConflict, rawBody)
	var envelope struct {
		Code        string `json:"code"`
		OperationID string `json:"operation_id"`
		Data        struct {
			OperationID string `json:"operation_id"`
		} `json:"data"`
		Error struct {
			Code        string `json:"code"`
			OperationID string `json:"operation_id"`
			Details     struct {
				OperationID string `json:"operation_id"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(rawBody, &envelope) == nil {
		rawCode := envelope.Code
		if rawCode == "" {
			rawCode = envelope.Error.Code
		}
		if rawCode == "OPERATION_RECONCILIATION_REQUIRED" {
			failure = &Failure{Status: http.StatusConflict, Error: contracts.RemoteError{Code: "OPERATION_RECONCILIATION_REQUIRED", Class: contracts.ActionRefresh}}
		}
	}
	// In Haeryong K10 (431e5bab), Open's operation_id is the caller Idempotency-Key.
	opID := openKey
	if opID == "" {
		opID = envelope.OperationID
		if opID == "" {
			opID = envelope.Data.OperationID
		}
		if opID == "" {
			opID = envelope.Error.OperationID
		}
		if opID == "" {
			opID = envelope.Error.Details.OperationID
		}
	}
	if !contracts.LibraryID(opID) {
		return "", time.Time{}, failure
	}
	op, ok := c.target.Service.OperationAt(http.MethodGet, "/api/v1/operations/{operation_id}")
	if !ok {
		return "", time.Time{}, failure
	}
	resp, err := c.target.Service.Do(ctx, op.ID, serviceclient.Request{
		Params:        map[string]string{"operation_id": opID},
		TrustedHeader: c.trusted(identity, ""),
	})
	if err != nil {
		return "", time.Time{}, failure
	}
	defer resp.Body.Close()
	var oc struct {
		OperationID    string          `json:"operation_id"`
		State          string          `json:"state"`
		OriginalStatus *int            `json:"original_status"`
		ResultMetadata json.RawMessage `json:"result_metadata"`
	}
	if resp.StatusCode != http.StatusOK || !renderData(resp, &oc) || oc.OperationID != opID {
		return "", time.Time{}, failure
	}
	switch oc.State {
	case "accepted", "pending", "reconciling":
		return "", time.Time{}, &Failure{Status: http.StatusConflict, Error: contracts.RemoteError{Code: "OPERATION_RECONCILIATION_REQUIRED", Class: contracts.ActionRefresh}}
	case "failed":
		failure.OpenNotDispatched = true
		failure.OriginalOpenFailed = true
		return "", time.Time{}, failure
	case "completed":
		if oc.OriginalStatus != nil && *oc.OriginalStatus >= 400 {
			failure.OpenNotDispatched = true
			failure.OriginalOpenFailed = true
			return "", time.Time{}, failure
		}
		if len(oc.ResultMetadata) > 0 && string(oc.ResultMetadata) != "null" {
			var meta struct {
				VersionID    string     `json:"version_id"`
				DraftID      string     `json:"draft_id"`
				SessionID    string     `json:"session_id"`
				ExpiresAt    *time.Time `json:"expires_at"`
				LeaseExpires *time.Time `json:"lease_expires_at"`
			}
			if json.Unmarshal(oc.ResultMetadata, &meta) == nil && contracts.LibraryID(meta.SessionID) {
				targetMatch := !isDraft && meta.VersionID == targetID && meta.DraftID == "" ||
					isDraft && meta.DraftID == targetID
				if targetMatch {
					exp := time.Now().Add(serviceclient.LostOpenLease)
					if meta.ExpiresAt != nil && meta.ExpiresAt.After(time.Now()) {
						exp = *meta.ExpiresAt
					} else if meta.LeaseExpires != nil && meta.LeaseExpires.After(time.Now()) {
						exp = *meta.LeaseExpires
					}
					return meta.SessionID, exp, nil
				}
			}
		}
		return "", time.Time{}, &Failure{Status: http.StatusConflict, Error: contracts.RemoteError{Code: "OPERATION_RECONCILIATION_REQUIRED", Class: contracts.ActionRefresh}}
	}
	return "", time.Time{}, failure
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
	return renderRejectionRaw(client, resp.StatusCode, raw)
}

func renderRejectionRaw(client *serviceclient.Client, status int, raw []byte) *Failure {
	remote, ok := client.ClassifyError(status, raw)
	if status == http.StatusUnauthorized {
		return fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
	}
	if ok {
		return &Failure{Status: status, Error: remote}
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
	key := contextRenderKey(target.Service, identity, input.targetID(), input.Session)
	binding := r.renderBinding(key, access, input.Workspace)
	if binding == nil || !r.renderPolicyCurrent(target, access, key, binding, reserved) {
		return denied()
	}
	if target.WatchLibrary == nil {
		return incompatible()
	}
	err := target.WatchLibrary(ctx, access, identity.PrincipalRef, input.Workspace, func(event string) error {
		if _, failure := access.identity(ctx); failure != nil {
			return serviceclient.ErrUnavailable
		}
		owned, err := target.OwnsPrincipal(ctx, input.renderHandle(input.Session))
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
			currentKey := contextRenderKey(fresh.Service, current, input.targetID(), input.Session)
			if currentKey != key || !r.renderPolicyCurrent(fresh, access, key, binding, reserved) {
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
