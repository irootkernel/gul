package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

func NativeImportHandlerWithIdleForTest(b *BrowserBoundary, routes *router.Router, picker LibraryImportPicker, idle time.Duration) http.Handler {
	native := newLibraryNative(routes, b.Sessions, picker, nil, nil)
	native.chunkIdle = idle
	return b.Protect(b.libraryPanel("NativeImport", libraryPanelRoutes["NativeImport"], routes, native))
}

func TestLibraryPanelBoundaryErrorsHaveOnlyPublicFields(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	resolver := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		t.Fatal("pre-handler denial reached resolver")
		return router.Target{}, nil
	})
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: resolver})
	if err != nil {
		t.Fatal(err)
	}
	ctx := budgetContext(t, f, token)
	now := time.Now()
	f.boundary.now = func() time.Time { return now }
	for i := 0; i < 90; i++ {
		if err := f.boundary.chargeProduct(ctx, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		status            int
		token, csrf, code string
	}{
		{401, "", csrf, "UNAUTHENTICATED"}, {403, token, "", "DENIED"}, {429, token, csrf, "BUSY"},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://gul.example.ts.net"+LibraryPanelPrefix+"GetBootstrap", strings.NewReader("{}"))
		r = r.WithContext(context.WithValue(r.Context(), verifiedServeKey{}, true))
		r.Header.Set("Origin", "https://gul.example.ts.net")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(BrowserHeader, "1")
		r.Header.Set(CSRFHeader, test.csrf)
		browserFetchMetadata(r.Header)
		if test.token != "" {
			r.AddCookie(&http.Cookie{Name: SessionCookie, Value: test.token})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != test.status || len(body) != 3 ||
			body["code"] != test.code || body["class"] == nil || body["retryable"] == nil {
			t.Fatalf("status %d: got %d %s", test.status, w.Code, w.Body)
		}
	}
}
