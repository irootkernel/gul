package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLibraryDocumentCSPAndCacheAreResponseScoped(t *testing.T) {
	for _, path := range []string{"/settings", "/assets/gul.js", "/cockpit/library/library?q=private"} {
		w := httptest.NewRecorder()
		BrowserHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if csp := w.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'none'") || !strings.Contains(csp, "frame-src 'self'") {
			t.Fatalf("%s policy = %q", path, csp)
		}
		if strings.HasPrefix(path, "/cockpit/library/") && w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("Library document did not suppress the search referrer")
		}
	}
	w := httptest.NewRecorder()
	LibraryDocument(w, "digest", "https://127.0.0.1:17423")
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'none'; frame-src 'self'") ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Etag") != "" ||
		!strings.Contains(w.Body.String(), `<meta name="gul-library-origins" content="digest">`) {
		t.Fatal("viewer document did not receive single-gateway CSP and digest")
	}
}
