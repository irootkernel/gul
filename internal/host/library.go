package host

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/delivery/web"
	"github.com/rootkernel/gul/internal/domain"
)

const DefaultLibraryPort = 17425

func (h *Host) LibraryOrigin() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.libraryOrigin
}

func listenLibrary(port int) (net.Listener, error) {
	if port == 0 {
		return nil, nil
	}
	if port < -1 || port > 65535 {
		return nil, errors.New("invalid Gul Library loopback port")
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(max(port, 0)))
	listener, err := net.Listen("tcp4", address)
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("bind Gul loopback Library listener: %w", err)
	}
	return listener, nil
}

func isLibraryDocument(path string) bool {
	return path == contracts.LibraryViewPath || strings.HasPrefix(path, contracts.LibraryLogicalPrefix)
}

func libraryHandler(boundary *api.BrowserBoundary, routes, console *router.Router, documents http.Handler, host string) http.Handler {
	assets := web.BrowserHandler()
	document := boundary.ProtectLibrary(documents, true)
	rpc := boundary.ProtectLibrary(boundary.LibraryRoutes(routes), false)
	consoleRPC := boundary.ProtectLibrary(boundary.LibraryConsole(console, nil), false)
	renderProxy := boundary.LibraryRenderProxy(routes)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.TLS != nil || !api.DirectLoopback(r) {
			api.ObserveRejection(r.Context(), "permission_denied", "library_origin_denied", "desktop_library")
			http.Error(w, "Library listener unavailable", http.StatusForbidden)
			return
		}
		api.SetIngressClass(r.Context(), "desktop_library")
		switch {
		case contracts.IsRenderProxyPath(r.URL.EscapedPath()):
			renderProxy.ServeHTTP(w, r)
		case isLibraryDocument(r.URL.Path):
			document.ServeHTTP(w, r)
		case api.IsLibraryConsole(r.URL.Path):
			consoleRPC.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, api.LibraryPrefix):
			rpc.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/assets/") && r.URL.Path == path.Clean(r.URL.Path) &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead):
			assets.ServeHTTP(w, r)
		default:
			api.ObserveRejection(r.Context(), "not_found", "route_not_found", "desktop_library")
			http.NotFound(w, r)
		}
	})
}

func (r *cockpitRegistry) libraryDocuments(boundary *api.BrowserBoundary, routes *router.Router, libraryOrigin, appOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'none'; frame-ancestors 'none'")
		if req.Method != http.MethodGet || req.URL.RawPath != "" {
			api.ObserveRejection(req.Context(), "not_found", "route_not_found", "")
			http.NotFound(w, req)
			return
		}
		desktop := req.TLS == nil && "http://"+req.Host == libraryOrigin
		returnOrigin := ""
		var access router.Access
		authenticated := desktop
		if desktop {
			returnOrigin = appOrigin
			access = boundary.LocalLibraryDocumentAccess(req.Context())
		} else {
			var release func()
			req, access, release, authenticated = boundary.BindLibraryDocument(req)
			defer release()
		}
		logical := strings.HasPrefix(req.URL.Path, contracts.LibraryLogicalPrefix)
		if logical {
			if !authenticated {
				api.ObserveRejection(req.Context(), "not_found", "route_not_found", "")
				http.NotFound(w, req)
				return
			}
		}
		if !authenticated {
			web.LibraryDocument(w, "", returnOrigin)
			return
		}
		query, err := url.ParseQuery(req.URL.RawQuery)
		if logical && err == nil {
			query, err = libraryLogicalSelection(req, api.LibraryGrantWorkspace(req.Context()))
		}
		if err != nil || !validLibraryViewQuery(query) {
			api.ObserveRejection(req.Context(), "not_found", "route_not_found", "")
			http.NotFound(w, req)
			return
		}
		ctx, cancel := context.WithTimeout(req.Context(), 5*time.Second)
		defer cancel()
		in := router.ReaderRequest{Document: query.Get("document_id"), Version: query.Get("version_id"), Draft: query.Get("draft_id"), Workspace: query.Get("workspace")}
		if !desktop && !query.Has("workspace") && (in.Version != "" || in.Draft != "") {
			scopes := r.libraryDocumentScopes(ctx)
			switch len(scopes) {
			case 0:
			case 1:
				in.Workspace = scopes[0]
				query.Set("workspace", in.Workspace)
				if in.Version != "" {
					logical = true
				}
			default:
				if logical {
					http.Redirect(w, req, contracts.LibraryViewPath+"?"+query.Encode(), http.StatusSeeOther)
					return
				}
				web.LibraryDocument(w, "", returnOrigin, scopes...)
				return
			}
		}
		var policy contracts.LibraryPolicy
		if in.Version != "" || in.Draft != "" {
			var failure *router.Failure
			policy, failure = routes.LibraryDocumentPolicy(ctx, access, in, boundary.LibraryReservedOrigins())
			if logical && failure != nil {
				http.NotFound(w, req)
				return
			}
		}
		if logical {
			http.Redirect(w, req, contracts.LibraryViewPath+"?"+query.Encode(), http.StatusSeeOther)
			return
		}
		web.LibraryDocument(w, policy.Key, returnOrigin)
	})
}

func (r *cockpitRegistry) libraryDocumentScopes(ctx context.Context) []string {
	if r.workspaces == nil {
		return nil
	}
	session, err := r.principals.sessions.Current(ctx)
	if err != nil {
		return nil
	}
	record, err := r.store.Get()
	if err != nil {
		return nil
	}
	reg := record.Tools[domain.ToolHaeryong]
	if !reg.Enabled || !reg.Remote {
		return nil
	}
	attachments, err := r.workspaces.List(ctx, session.SubjectID)
	if err != nil {
		return nil
	}
	var scopes []string
	for _, attachment := range attachments {
		if contracts.LibraryID(attachment.ID) && (len(reg.WorkspaceIDs) == 0 || slices.Contains(reg.WorkspaceIDs, attachment.ID)) {
			if _, err := r.workspaces.VerifyLocalIdentity(ctx, session.SubjectID, attachment.ID); err == nil {
				scopes = append(scopes, attachment.ID)
			}
		}
	}
	slices.Sort(scopes)
	return scopes
}

func validLibraryViewQuery(query url.Values) bool {
	for name, values := range query {
		if len(values) != 1 || !slices.Contains([]string{"workspace", "document_id", "version_id", "draft_id", "page", "page_query", "page_fragment"}, name) {
			return false
		}
	}
	if len(query) == 0 {
		return true
	}
	common := (query.Get("workspace") == "" || contracts.LibraryID(query.Get("workspace"))) &&
		(!query.Has("page") || contracts.ConsolePage(query.Get("page"))) &&
		contracts.ConsolePageQuery(query.Get("page_query")) && contracts.ConsoleFragment(query.Get("page_fragment"))
	if !common {
		return false
	}
	if query.Has("draft_id") {
		return contracts.ConsoleUUID(query.Get("draft_id")) && !query.Has("document_id") && !query.Has("version_id")
	}
	return contracts.ConsoleUUID(query.Get("document_id")) && contracts.ConsoleUUID(query.Get("version_id"))
}

func libraryLogicalSelection(r *http.Request, grantWorkspace string) (url.Values, error) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, contracts.LibraryLogicalPrefix), "/")
	workspace := ""
	if len(parts) == 4 && parts[0] == "w" && contracts.LibraryID(parts[1]) {
		workspace = parts[1]
		parts = parts[2:]
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if len(parts) != 2 || !contracts.LibraryID(parts[0]) || !contracts.LibraryID(parts[1]) ||
		workspace != "" && (!contracts.ConsoleUUID(parts[0]) || !contracts.ConsoleUUID(parts[1])) ||
		r.URL.RawPath != "" || err != nil || query.Has("page") && !contracts.ConsolePage(query.Get("page")) ||
		!contracts.ConsolePageQuery(query.Get("page_query")) || !contracts.ConsoleFragment(query.Get("page_fragment")) {
		return nil, errors.New("invalid Library logical route")
	}
	for name, values := range query {
		if name != "page" && name != "page_query" && name != "page_fragment" || len(values) != 1 {
			return nil, errors.New("invalid Library logical query")
		}
	}
	query.Set("document_id", parts[0])
	query.Set("version_id", parts[1])
	if workspace == "" {
		workspace = grantWorkspace
	}
	if workspace != "" {
		query.Set("workspace", workspace)
	}
	return query, nil
}
