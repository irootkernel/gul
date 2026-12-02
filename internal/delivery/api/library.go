package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

const LibraryPrefix = "/gul.v2.Library/"
const libraryGrantPath = LibraryPrefix + "Grant"
const LibraryWatchPath = LibraryPrefix + "Watch"
const LibraryGrantHeader = "X-Gul-Library-Grant"
const libraryGrantTTL = 2 * time.Minute

type libraryGrant struct {
	session auth.SessionGrant
	expires time.Time
}

// ConfigureLibrary is called before serving either listener.
func (b *BrowserBoundary) ConfigureLibrary(origin string) { b.libraryOrigin = origin }

func (b *BrowserBoundary) issueLibraryGrant(w http.ResponseWriter, r *http.Request) {
	if b.libraryOrigin == "" || !b.DesktopAllowed(r.Context()) {
		http.Error(w, "desktop Library unavailable", http.StatusForbidden)
		return
	}
	if err := b.allowProduct(r.Context(), libraryGrantPath); err != nil {
		http.Error(w, "Library grant unavailable", http.StatusTooManyRequests)
		return
	}
	grant, err := b.Sessions.Grant(r.Context())
	if err != nil {
		http.Error(w, "Library session unavailable", http.StatusUnauthorized)
		return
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
		http.Error(w, "Library grant unavailable", http.StatusTooManyRequests)
		return
	}
	b.libraryGrants[auth.SecretDigest(token)] = libraryGrant{grant, now.Add(libraryGrantTTL)}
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
			http.Error(w, "Library origin denied", http.StatusForbidden)
			return
		}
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
			http.Error(w, "Library request denied", http.StatusForbidden)
			return
		}
		values := r.Header.Values(LibraryGrantHeader)
		r.Header.Del(LibraryGrantHeader)
		if len(values) != 1 || !auth.ValidSecret(values[0]) {
			http.Error(w, "Library grant required", http.StatusUnauthorized)
			return
		}
		key := auth.SecretDigest(values[0])
		now := b.now()
		b.mu.Lock()
		grant, ok := b.libraryGrants[key]
		b.mu.Unlock()
		if !ok || !now.Before(grant.expires) {
			http.Error(w, "Library grant expired", http.StatusUnauthorized)
			return
		}
		state := &authRequest{owner: b, ingress: ingress(router.DesktopLibrary), origin: b.libraryOrigin}
		ctx := context.WithValue(r.Context(), authRequestKey{}, state)
		bound, release, err := b.Sessions.BindGrant(ctx, grant.session, r.URL.Path == LibraryWatchPath)
		if err != nil {
			http.Error(w, "Library session unavailable", http.StatusUnauthorized)
			return
		}
		defer release()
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
		if !ok || state.owner != b || state.ingress != remoteIngress && state.ingress != ingress(router.DesktopLibrary) {
			http.Error(w, "Library ingress denied", http.StatusForbidden)
			return
		}
		if routes == nil {
			http.NotFound(w, r)
			return
		}
		access := b.cockpitAccess(state)
		access.LibraryOrigin = b.libraryOrigin
		if r.URL.Path == LibraryPrefix+"Context" {
			if err := b.allowProduct(ctx, r.URL.Path); err != nil {
				http.Error(w, "Library request unavailable", http.StatusTooManyRequests)
				return
			}
			var in router.FixtureContextRequest
			if !boundedCockpitJSON(w, r, &in, (router.MaxFixtureContext+2)/3*4+8192) {
				http.Error(w, "invalid Library context", http.StatusBadRequest)
				return
			}
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			result, failure := routes.FixtureContext(ctx, access, in)
			if failure != nil {
				writeCockpitJSON(w, failure.Status, failure.Error)
			} else {
				writeCockpitJSON(w, http.StatusOK, result)
			}
			return
		}
		var path string
		switch r.URL.Path {
		case LibraryPrefix + "Open":
			path = serviceclient.RenderOpenPath
		case LibraryPrefix + "Renew":
			path = serviceclient.RenderRenewPath
		case LibraryPrefix + "Close":
			path = serviceclient.RenderClosePath
		case LibraryWatchPath:
		default:
			http.NotFound(w, r)
			return
		}
		if err := b.allowProduct(ctx, r.URL.Path); err != nil {
			http.Error(w, "Library request unavailable", http.StatusTooManyRequests)
			return
		}
		var input router.RenderRequest
		if !cockpitEventRequest(w, r, &input) {
			http.Error(w, "invalid Library request", http.StatusBadRequest)
			return
		}
		if r.URL.Path == LibraryWatchPath {
			release, err := b.reserveStream(ctx)
			if err != nil {
				http.Error(w, "Library watch unavailable", http.StatusTooManyRequests)
				return
			}
			defer release()
			controller := http.NewResponseController(w)
			defer interruptResponseOnCancel(ctx, controller, false)()
			w.Header().Set("Content-Type", "application/x-ndjson")
			encoder := json.NewEncoder(w)
			failure := routes.WatchRender(ctx, access, input, func(event string) error {
				if err := encoder.Encode(event); err != nil {
					return err
				}
				return controller.Flush()
			})
			if failure != nil {
				writeCockpitJSON(w, failure.Status, failure.Error)
			}
			return
		}
		reserved := []string{b.libraryOrigin}
		for origin := range b.origins {
			reserved = append(reserved, origin)
		}
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		result, failure := routes.Render(ctx, access, input, path, reserved)
		if failure != nil {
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

func (b *BrowserBoundary) cockpitAccess(state *authRequest) router.Access {
	return router.Access{Ingress: router.Ingress(state.ingress), ShellOrigin: state.origin,
		Current: func(ctx context.Context) (router.Identity, error) {
			session, err := b.Sessions.Current(ctx)
			result := router.Identity{PrincipalRef: session.PrincipalRef}
			if session.StepUpValid {
				result.StepUpAt = session.StepUpAt
			}
			return result, err
		},
	}
}
