package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

const LibraryPrefix = "/gul.v2.Library/"
const libraryOpenPath = LibraryPrefix + "Open"
const libraryOpenDispatchedHeader = "X-Gul-Open-Dispatched"
const libraryOriginalOpenFailedHeader = "X-Gul-Original-Open-Failed"
const libraryGrantPath = LibraryPrefix + "Grant"
const libraryContextStagePath = LibraryPrefix + "ContextStage"
const LibraryContextHeader = "X-Gul-Library-Context"
const LibraryWatchPath = LibraryPrefix + "Watch"
const LibraryGrantHeader = "X-Gul-Library-Grant"
const libraryGrantTTL = 2 * time.Minute

type libraryGrant struct {
	session   auth.SessionGrant
	expires   time.Time
	workspace string
}

// ConfigureLibrary is called before serving either listener.
func (b *BrowserBoundary) ConfigureLibrary(origin string) { b.libraryOrigin = origin }

func rejectLibraryRequest(w http.ResponseWriter, r *http.Request, message string, status int, code, reason string) {
	ObserveRejection(r.Context(), code, reason, "")
	if r.URL.Path == libraryOpenPath {
		w.Header().Set(libraryOpenDispatchedHeader, "false")
	}
	http.Error(w, message, status)
}

func (b *BrowserBoundary) issueScopedLibraryGrant(w http.ResponseWriter, r *http.Request, routes *router.Router) {
	if b.libraryOrigin == "" || !b.DesktopAllowed(r.Context()) {
		ObserveRejection(r.Context(), "denied", "desktop_authority_required", string(b.requestIngress(r.Context())))
		http.Error(w, "desktop Library unavailable", http.StatusForbidden)
		return
	}
	if err := b.allowProduct(r.Context(), libraryGrantPath); err != nil {
		ObserveRejection(r.Context(), "busy", "rate_limited", string(b.requestIngress(r.Context())))
		http.Error(w, "Library grant unavailable", http.StatusTooManyRequests)
		return
	}
	grant, err := b.Sessions.Grant(r.Context())
	if err != nil {
		ObserveRejection(r.Context(), "unauthenticated", "session_unauthenticated", string(b.requestIngress(r.Context())))
		http.Error(w, "Library session unavailable", http.StatusUnauthorized)
		return
	}
	var selection struct {
		Workspace string `json:"workspace"`
	}
	if !boundedCockpitJSON(w, r, &selection, 4096, "workspace") {
		ObserveRejection(r.Context(), "invalid_request", "fix_request", string(b.requestIngress(r.Context())))
		http.Error(w, "invalid Library grant request", http.StatusBadRequest)
		return
	}
	if selection.Workspace != "" {
		state, _ := r.Context().Value(authRequestKey{}).(*authRequest)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if routes == nil || routes.ConsoleScope(ctx, b.cockpitAccess(state), selection.Workspace) != nil {
			ObserveRejection(r.Context(), "denied", "permission_denied", string(b.requestIngress(r.Context())))
			http.Error(w, "Library workspace denied", http.StatusForbidden)
			return
		}
	}
	token := auth.NewSecret()
	now := b.now()
	b.mu.Lock()
	if b.libraryGrants == nil {
		b.libraryGrants = make(map[string]libraryGrant)
	}
	for key, previous := range b.libraryGrants {
		if previous.session == grant || !now.Before(previous.expires) {
			delete(b.libraryGrants, key)
		}
	}
	if len(b.libraryGrants) >= 128 {
		b.mu.Unlock()
		ObserveRejection(r.Context(), "busy", "rate_limited", string(b.requestIngress(r.Context())))
		http.Error(w, "Library grant unavailable", http.StatusTooManyRequests)
		return
	}
	b.libraryGrants[auth.SecretDigest(token)] = libraryGrant{grant, now.Add(libraryGrantTTL), selection.Workspace}
	b.mu.Unlock()
	writeCockpitJSON(w, http.StatusOK, struct {
		Origin string `json:"origin"`
		Grant  string `json:"grant"`
	}{b.libraryOrigin, token})
}

func (b *BrowserBoundary) ProtectLibrary(next http.Handler, document bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if b.libraryOrigin == "" || r.TLS != nil || r.Host != strings.TrimPrefix(b.libraryOrigin, "http://") || !DirectLoopback(r) {
			ObserveRejection(r.Context(), "permission_denied", "library_origin_denied", string(router.DesktopLibrary))
			if r.URL.Path == libraryOpenPath {
				w.Header().Set(libraryOpenDispatchedHeader, "false")
			}
			http.Error(w, "Library origin denied", http.StatusForbidden)
			return
		}
		SetIngressClass(r.Context(), string(router.DesktopLibrary))
		origin := r.Header.Values("Origin")
		admitted := r.Method == http.MethodPost && r.URL.RawQuery == "" && !r.URL.ForceQuery &&
			slices.Equal(origin, []string{b.libraryOrigin}) && fetchMetadata(r.Header, false)
		if document {
			mode, dest := r.Header.Values("Sec-Fetch-Mode"), r.Header.Values("Sec-Fetch-Dest")
			admitted = r.Method == http.MethodGet && (len(origin) == 0 || slices.Equal(origin, []string{b.libraryOrigin})) &&
				(len(mode) == 0 || slices.Equal(mode, []string{"navigate"})) &&
				(len(dest) == 0 || slices.Equal(dest, []string{"document"})) &&
				(r.URL.Path == contracts.LibraryViewPath || strings.HasPrefix(r.URL.Path, contracts.LibraryLogicalPrefix))
		}
		if !admitted {
			rejectLibraryRequest(w, r, "Library request denied", http.StatusForbidden, "permission_denied", "library_boundary_denied")
			return
		}
		values := r.Header.Values(LibraryGrantHeader)
		r.Header.Del(LibraryGrantHeader)
		if len(values) != 1 || !auth.ValidSecret(values[0]) {
			rejectLibraryRequest(w, r, "Library grant required", http.StatusUnauthorized, "unauthenticated", "library_grant_unauthenticated")
			return
		}
		key := auth.SecretDigest(values[0])
		now := b.now()
		b.mu.Lock()
		grant, ok := b.libraryGrants[key]
		b.mu.Unlock()
		if !ok || !now.Before(grant.expires) {
			rejectLibraryRequest(w, r, "Library grant expired", http.StatusUnauthorized, "unauthenticated", "library_grant_expired")
			return
		}
		state := &authRequest{owner: b, ingress: ingress(router.DesktopLibrary), origin: b.libraryOrigin, libraryWorkspace: grant.workspace}
		ctx := context.WithValue(r.Context(), authRequestKey{}, state)
		bound, release, err := b.Sessions.BindGrant(ctx, grant.session, r.URL.Path == LibraryWatchPath || r.URL.Path == libraryContextStagePath)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrSessionCapacity):
				rejectLibraryRequest(w, r, "Library session capacity exceeded", http.StatusServiceUnavailable, "unavailable", "session_capacity_exceeded")
			case errors.Is(err, auth.ErrUnavailable):
				rejectLibraryRequest(w, r, "Library session service unavailable", http.StatusServiceUnavailable, "unavailable", "session_unavailable")
			default:
				rejectLibraryRequest(w, r, "Library session unavailable", http.StatusUnauthorized, "unauthenticated", "session_unauthenticated")
			}
			return
		}
		defer release()
		if document && !libraryDocumentMatches(r, grant.workspace) {
			ObserveRejection(bound, "not_found", "route_not_found", string(router.DesktopLibrary))
			http.NotFound(w, r)
			return
		}
		b.mu.Lock()
		if _, active := b.libraryGrants[key]; active {
			grant.expires = now.Add(libraryGrantTTL)
			b.libraryGrants[key] = grant
		}
		b.mu.Unlock()
		// HTTPS authority is neither consumed nor forwarded at this ingress.
		r.Header.Del("Cookie")
		r.Header.Del(DesktopHeader)
		r.Header.Del(CSRFHeader)
		next.ServeHTTP(w, r.WithContext(bound))
	})
}

func (b *BrowserBoundary) LibraryRoutes(routes *router.Router) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		state, ok := ctx.Value(authRequestKey{}).(*authRequest)
		bootstrap := r.URL.Path == LibraryPrefix+"ReadBootstrap"
		if !ok || state.owner != b || state.ingress != remoteIngress && state.ingress != ingress(router.DesktopLibrary) && !(bootstrap && state.ingress == desktopIngress) {
			rejectLibraryRequest(w, r, "Library ingress denied", http.StatusForbidden, "permission_denied", "library_ingress_denied")
			return
		}
		if routes == nil {
			rejectLibraryRequest(w, r, "404 page not found", http.StatusNotFound, "not_found", "route_not_found")
			return
		}
		access := b.cockpitAccess(state)
		access.LibraryOrigin = b.libraryOrigin
		if r.URL.Path == LibraryPrefix+"ReadPagePosition" || r.URL.Path == LibraryPrefix+"SavePagePosition" {
			var in router.PagePositionRequest
			if !boundedCockpitJSON(w, r, &in, 8192, "workspace", "version_id", "session_id", "document_id", "page",
				"page_query", "page_fragment", "position", "key", "if_match", "if_none_match") ||
				access.Ingress == router.DesktopLibrary && in.Workspace != state.libraryWorkspace {
				ObserveRejection(ctx, "invalid_request", "fix_request", string(state.ingress))
				http.Error(w, "invalid Library position", http.StatusBadRequest)
				return
			}
			if err := b.allowProduct(ctx, r.URL.Path); err != nil {
				ObserveRejection(ctx, "busy", "rate_limited", string(state.ingress))
				http.Error(w, "Library position unavailable", http.StatusTooManyRequests)
				return
			}
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			out, failure := routes.LibraryPagePosition(ctx, access, in, r.URL.Path == LibraryPrefix+"SavePagePosition", b.LibraryReservedOrigins())
			if failure != nil {
				ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
				writeCockpitJSON(w, failure.Status, failure.Error)
			} else {
				writeCockpitJSON(w, http.StatusOK, out)
			}
			return
		}
		if bootstrap {
			var input router.ReaderRequest
			if !boundedCockpitJSON(w, r, &input, 8192, "workspace", "document_id", "version_id", "draft_id", "revision", "page", "cursor") ||
				access.Ingress == router.DesktopLibrary && input.Workspace != state.libraryWorkspace {
				ObserveRejection(ctx, "invalid_request", "fix_request", string(state.ingress))
				http.Error(w, "invalid Library request", http.StatusBadRequest)
				return
			}
			if err := b.allowProduct(ctx, r.URL.Path); err != nil {
				ObserveRejection(ctx, "busy", "rate_limited", string(state.ingress))
				http.Error(w, "Library request unavailable", http.StatusTooManyRequests)
				return
			}
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			out, failure := routes.ReadBootstrap(ctx, access, input, b.LibraryReservedOrigins())
			if failure != nil {
				ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
				writeCockpitJSON(w, failure.Status, failure.Error)
			} else {
				writeCockpitJSON(w, http.StatusOK, out)
			}
			return
		}
		if r.URL.Path == LibraryPrefix+"Context" || r.URL.Path == libraryContextStagePath {
			b.libraryContext(w, r, routes, access)
			return
		}
		var path string
		switch r.URL.Path {
		case libraryOpenPath:
			path = serviceclient.RenderOpenPath
		case LibraryPrefix + "Renew":
			path = serviceclient.RenderRenewPath
		case LibraryPrefix + "Close":
			path = serviceclient.RenderClosePath
		case LibraryWatchPath:
		default:
			ObserveRejection(ctx, "not_found", "route_not_found", string(state.ingress))
			http.NotFound(w, r)
			return
		}
		if err := b.allowProduct(ctx, r.URL.Path); err != nil {
			rejectLibraryRequest(w, r, "Library request unavailable", http.StatusTooManyRequests, "busy", "rate_limited")
			return
		}
		var input router.RenderRequest
		if !boundedCockpitJSON(w, r, &input, 8192, "workspace", "document_id", "version_id", "draft_id", "if_match", "session_id", "content_origins_key", "page", "key", "recover") ||
			access.Ingress == router.DesktopLibrary && input.Workspace != state.libraryWorkspace {
			rejectLibraryRequest(w, r, "invalid Library request", http.StatusBadRequest, "invalid_request", "fix_request")
			return
		}
		if r.URL.Path == LibraryWatchPath {
			release, err := b.reserveStream(ctx)
			if err != nil {
				ObserveRejection(ctx, "busy", "rate_limited", string(state.ingress))
				http.Error(w, "Library watch unavailable", http.StatusTooManyRequests)
				return
			}
			defer release()
			controller := http.NewResponseController(w)
			defer interruptResponseOnCancel(ctx, controller, false)()
			w.Header().Set("Content-Type", "application/x-ndjson")
			encoder := json.NewEncoder(w)
			started := false
			failure := routes.WatchRender(ctx, access, input, b.LibraryReservedOrigins(), func(event string) error {
				started = true
				if err := encoder.Encode(event); err != nil {
					return err
				}
				return controller.Flush()
			})
			if failure != nil && !started {
				ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
				writeCockpitJSON(w, failure.Status, failure.Error)
			}
			return
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		result, failure := routes.Render(ctx, access, input, path, b.LibraryReservedOrigins())
		if failure != nil {
			ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(state.ingress))
			if path == serviceclient.RenderOpenPath && failure.OpenNotDispatched {
				w.Header().Set(libraryOpenDispatchedHeader, "false")
			}
			if path == serviceclient.RenderOpenPath && failure.OriginalOpenFailed {
				w.Header().Set(libraryOriginalOpenFailedHeader, "true")
			}
			if path == serviceclient.RenderOpenPath && (failure.RecoveredSession != "" || failure.LeaseExpiresAt != "") {
				writeCockpitJSON(w, failure.Status, struct {
					contracts.RemoteError
					SessionID      string `json:"session_id,omitempty"`
					LeaseExpiresAt string `json:"lease_expires_at,omitempty"`
				}{
					RemoteError:    failure.Error,
					SessionID:      failure.RecoveredSession,
					LeaseExpiresAt: failure.LeaseExpiresAt,
				})
				return
			}
			writeCockpitJSON(w, failure.Status, failure.Error)
			return
		}
		switch path {
		case serviceclient.RenderOpenPath:
			writeCockpitJSON(w, http.StatusCreated, result)
		case serviceclient.RenderClosePath:
			w.WriteHeader(http.StatusNoContent)
		default:
			writeCockpitJSON(w, http.StatusOK, result)
		}
	})
}

func (b *BrowserBoundary) LibraryReservedOrigins() []string {
	reserved := []string{b.libraryOrigin}
	for origin := range b.origins {
		reserved = append(reserved, origin)
	}
	return reserved
}

// BindLibraryDocument binds only a verified top-level HTTPS navigation.
// Anonymous navigations can still receive the login shell with closed CSP.
func (b *BrowserBoundary) BindLibraryDocument(r *http.Request) (*http.Request, router.Access, func(), bool) {
	verified, _ := r.Context().Value(verifiedServeKey{}).(bool)
	origin := "https://" + r.Host
	h := r.Header
	if !verified || r.TLS == nil || !b.origins[origin] || origin == b.localOrigin ||
		!slices.Equal(h.Values("Sec-Fetch-Mode"), []string{"navigate"}) ||
		!slices.Equal(h.Values("Sec-Fetch-Dest"), []string{"document"}) {
		return r, router.Access{}, func() {}, false
	}
	token, err := cookieToken(r)
	if err != nil || token == "" {
		return r, router.Access{}, func() {}, false
	}
	state := &authRequest{owner: b, ingress: remoteIngress, origin: origin}
	ctx := context.WithValue(r.Context(), authRequestKey{}, state)
	ctx, release, err := b.Sessions.Bind(ctx, token, false)
	if err != nil {
		return r, router.Access{}, func() {}, false
	}
	return r.WithContext(ctx), b.cockpitAccess(state), release, true
}

func (b *BrowserBoundary) LocalLibraryDocumentAccess(ctx context.Context) router.Access {
	state, _ := ctx.Value(authRequestKey{}).(*authRequest)
	if state == nil || state.owner != b || state.ingress != ingress(router.DesktopLibrary) {
		return router.Access{}
	}
	access := b.cockpitAccess(state)
	access.LibraryOrigin = b.libraryOrigin
	return access
}

func (b *BrowserBoundary) libraryContext(w http.ResponseWriter, r *http.Request, routes *router.Router, access router.Access) {
	ctx := r.Context()
	if access.Ingress != router.DesktopLibrary {
		ObserveRejection(ctx, "denied", "library_ingress_denied", string(access.Ingress))
		http.Error(w, "Library context denied", http.StatusForbidden)
		return
	}
	if err := b.allowProduct(ctx, r.URL.Path); err != nil {
		ObserveRejection(ctx, "busy", "rate_limited", string(access.Ingress))
		http.Error(w, "Library request unavailable", http.StatusTooManyRequests)
		return
	}
	var in router.LibraryContextRequest
	state, _ := ctx.Value(authRequestKey{}).(*authRequest)
	var upload router.ContextUpload
	var aborted func() bool
	if r.URL.Path == libraryContextStagePath {
		if !libraryContextMetadata(r, &in) || in.Ref != "" || in.Workspace != state.libraryWorkspace {
			ObserveRejection(ctx, "invalid_request", "fix_request", string(access.Ingress))
			http.Error(w, "invalid Library context", http.StatusBadRequest)
			return
		}
		release, err := b.reserveStream(ctx)
		if err != nil {
			ObserveRejection(ctx, "busy", "rate_limited", string(access.Ingress))
			http.Error(w, "Library upload unavailable", http.StatusTooManyRequests)
			return
		}
		defer release()
		controller := http.NewResponseController(w)
		_ = controller.EnableFullDuplex()
		abort, isAborted, cleanup := watchCockpitStream(ctx, controller, true, nil)
		defer cleanup()
		aborted = isAborted
		upload = router.ContextUpload{Body: r.Body, Abort: abort}
		if r.ContentLength >= 0 {
			upload.ContentLength = &r.ContentLength
		}
	} else {
		if !cockpitEventRequest(w, r, &in) || in.Ref == "" || in.Workspace != state.libraryWorkspace {
			ObserveRejection(ctx, "invalid_request", "fix_request", string(access.Ingress))
			http.Error(w, "invalid Library context", http.StatusBadRequest)
			return
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	result, status, failure := routes.LibraryContext(ctx, access, in, upload)
	if aborted != nil && r.ProtoMajor == 1 && aborted() {
		w.Header().Set("Connection", "close")
	}
	if failure != nil {
		ObserveRejection(ctx, failure.Error.Code, safeCockpitReason(failure.Error), string(access.Ingress))
		writeCockpitJSON(w, failure.Status, failure.Error)
	} else if result == nil {
		w.WriteHeader(status)
	} else {
		writeCockpitJSON(w, status, result)
	}
}

func libraryContextMetadata(r *http.Request, dst *router.LibraryContextRequest) bool {
	values := r.Header.Values(LibraryContextHeader)
	if len(values) != 1 || len(values[0]) > cockpitStreamMetadataLimit ||
		len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0 {
		return false
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return false
	}
	decoded, err := url.PathUnescape(values[0])
	if err != nil {
		return false
	}
	raw := []byte(decoded)
	if _, err := contracts.RequestObject(raw); err != nil {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil
}

func (b *BrowserBoundary) cockpitAccess(state *authRequest) router.Access {
	identity := func(session auth.Session) router.Identity {
		result := router.Identity{PrincipalRef: session.PrincipalRef, SubjectID: session.SubjectID}
		if session.StepUpValid {
			result.StepUpAt = session.StepUpAt
			result.StepUpValid = func() bool { return b.Sessions.StepUpStillValid(session) }
		}
		return result
	}
	return router.Access{Ingress: router.Ingress(state.ingress), ShellOrigin: state.origin,
		Current: func(ctx context.Context) (router.Identity, error) {
			session, err := b.Sessions.Current(ctx)
			return identity(session), err
		},
		Handoff: func(ctx context.Context, send func(router.Identity)) error {
			return b.Sessions.WithCurrent(ctx, func(session auth.Session) { send(identity(session)) })
		},
	}
}

// LibraryGrantWorkspace is available only after ProtectLibrary binds a grant.
func LibraryGrantWorkspace(ctx context.Context) string {
	state, _ := ctx.Value(authRequestKey{}).(*authRequest)
	if state == nil || state.ingress != ingress(router.DesktopLibrary) {
		return ""
	}
	return state.libraryWorkspace
}

func libraryDocumentMatches(r *http.Request, workspace string) bool {
	if r.URL.RawPath != "" {
		return false
	}
	if r.URL.Path == contracts.LibraryViewPath {
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || query.Get("workspace") != workspace {
			return false
		}
		if len(query) == 0 {
			return workspace == ""
		}
		for name, values := range query {
			if len(values) != 1 {
				return false
			}
			switch name {
			case "workspace", "document_id", "version_id", "draft_id", "page", "page_query", "page_fragment":
			default:
				return false
			}
		}
		hasDraft := len(query["draft_id"]) == 1
		hasDocOrVer := len(query["document_id"]) > 0 || len(query["version_id"]) > 0
		if hasDraft == hasDocOrVer {
			return false
		}
		if hasDraft {
			if !contracts.ConsoleUUID(query.Get("draft_id")) {
				return false
			}
		} else if !contracts.LibraryID(query.Get("document_id")) || !contracts.LibraryID(query.Get("version_id")) ||
			workspace != "" && (!contracts.ConsoleUUID(query.Get("document_id")) || !contracts.ConsoleUUID(query.Get("version_id"))) {
			return false
		}
		return (len(query["page"]) == 0 || contracts.ConsolePage(query.Get("page"))) && contracts.ConsolePageQuery(query.Get("page_query")) && contracts.ConsoleFragment(query.Get("page_fragment"))
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, contracts.LibraryLogicalPrefix), "/")
	return len(parts) == 2 || len(parts) == 4 && parts[0] == "w" && parts[1] == workspace
}
