package host

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path"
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

func libraryHandler(boundary *api.BrowserBoundary, routes *router.Router, documents http.Handler, host string) http.Handler {
	assets := web.BrowserHandler()
	document := boundary.ProtectLibrary(documents, true)
	rpc := boundary.ProtectLibrary(boundary.LibraryRoutes(routes), false)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.TLS != nil || !api.DirectLoopback(r) {
			http.Error(w, "Library listener unavailable", http.StatusForbidden)
			return
		}
		switch {
		case isLibraryDocument(r.URL.Path):
			document.ServeHTTP(w, r)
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
	query, err := url.ParseQuery(r.URL.RawQuery)
	if len(parts) != 2 || !contracts.LibraryID(parts[0]) || !contracts.LibraryID(parts[1]) ||
		err != nil || !contracts.LibraryPage(query.Get("page")) {
		http.NotFound(w, r)
		return
	}
	for name, values := range query {
		if name != "page" && name != "page_query" && name != "page_fragment" || len(values) != 1 ||
			len(values[0]) > 4096 || strings.ContainsFunc(values[0], func(r rune) bool { return r < 32 || r == 127 }) {
			http.NotFound(w, r)
			return
		}
	}
	query.Set("document_id", parts[0])
	query.Set("version_id", parts[1])
	http.Redirect(w, r, contracts.LibraryViewPath+"?"+query.Encode(), http.StatusSeeOther)
}
