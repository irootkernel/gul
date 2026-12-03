package host

import (
	"errors"
	"fmt"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/domain"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/delivery/web"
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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.TLS != nil || !api.DirectLoopback(r) {
			http.Error(w, "Library listener unavailable", http.StatusForbidden)
			return
		}
		switch {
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
			http.NotFound(w, r)
		}
	})
}

func (r *cockpitRegistry) libraryDocuments(reserved []string, libraryOrigin, appOrigin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; form-action 'none'; frame-ancestors 'none'")
		if req.Method != http.MethodGet || req.URL.RawPath != "" {
			http.NotFound(w, req)
			return
		}
		if scope := api.LibraryGrantWorkspace(req.Context()); scope != "" {
			session, err := r.principals.sessions.Current(req.Context())
			if err != nil {
				http.NotFound(w, req)
				return
			}
			record, err := r.store.Get()
			if err != nil {
				http.NotFound(w, req)
				return
			}
			registration := record.Tools[domain.ToolHaeryong]
			if !registration.Enabled || len(registration.WorkspaceIDs) != 0 && !slices.Contains(registration.WorkspaceIDs, scope) {
				http.NotFound(w, req)
				return
			}
			if _, err := r.cockpitWorkspace(req.Context(), fanin.Viewer{PrincipalRef: session.PrincipalRef, Workspace: scope}); err != nil {
				http.NotFound(w, req)
				return
			}
		}
		if strings.HasPrefix(req.URL.Path, contracts.LibraryLogicalPrefix) {
			libraryLogicalRedirect(w, req)
			return
		}
		desktop := req.TLS == nil && "http://"+req.Host == libraryOrigin
		origins, err := r.libraryOrigins(req.Context(), reserved, desktop)
		key := ""
		if err == nil && len(origins) != 0 {
			key = contracts.LibraryOriginsKey(origins)
		}
		returnOrigin := ""
		if desktop {
			returnOrigin = appOrigin
		}
		web.LibraryDocument(w, origins, key, returnOrigin)
	})
}

func libraryLogicalRedirect(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, contracts.LibraryLogicalPrefix), "/")
	workspace := ""
	if len(parts) == 4 && parts[0] == "w" && contracts.LibraryID(parts[1]) && api.DirectLoopback(r) && r.TLS == nil {
		workspace = parts[1]
		parts = parts[2:]
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if len(parts) != 2 || !contracts.LibraryID(parts[0]) || !contracts.LibraryID(parts[1]) ||
		workspace != "" && (!contracts.ConsoleUUID(parts[0]) || !contracts.ConsoleUUID(parts[1])) ||
		r.URL.RawPath != "" || err != nil || !contracts.ConsolePage(query.Get("page")) ||
		!contracts.ConsolePageQuery(query.Get("page_query")) || !contracts.ConsoleFragment(query.Get("page_fragment")) {
		http.NotFound(w, r)
		return
	}
	for name, values := range query {
		if name != "page" && name != "page_query" && name != "page_fragment" || len(values) != 1 {
			http.NotFound(w, r)
			return
		}
	}
	query.Set("document_id", parts[0])
	query.Set("version_id", parts[1])
	if workspace != "" {
		query.Set("workspace", workspace)
	}
	http.Redirect(w, r, contracts.LibraryViewPath+"?"+query.Encode(), http.StatusSeeOther)
}
