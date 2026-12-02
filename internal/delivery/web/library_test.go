package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLibraryDocumentCSPAndCacheAreResponseScoped(t *testing.T) {
	const renderer = "http://127.0.0.1:18401"
	for _, path := range []string{"/settings", "/assets/gul.js"} {
		w := httptest.NewRecorder()
		BrowserHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'none'") || strings.Contains(csp, "frame-src") {
			t.Fatalf("%s policy = %q", path, csp)
		}
	}
	w := httptest.NewRecorder()
	LibraryDocument(w, []string{renderer}, "digest", "https://127.0.0.1:17423")
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action "+renderer+"; frame-src "+renderer) ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Etag") != "" ||
		!strings.Contains(w.Body.String(), `<meta name="gul-library-origins" content="digest">`) {
		t.Fatal("viewer document did not receive response-specific CSP and digest")
	}
}
