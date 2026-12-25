package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
)

func TestLibraryManagerRemoteBoundaryFailsClosedZeroUpstreamCalls(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	var resolves atomic.Int32
	resolver := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		resolves.Add(1)
		t.Fatal("remote LibraryManager request reached resolver")
		return router.Target{}, nil
	})
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: resolver})
	if err != nil {
		t.Fatal(err)
	}
	for method := range libraryManagerRoutes {
		r := httptest.NewRequest(http.MethodPost, "https://gul.example.ts.net"+LibraryManagerPrefix+method, strings.NewReader("{}"))
		r = r.WithContext(context.WithValue(r.Context(), verifiedServeKey{}, true))
		r.Header.Set("Origin", "https://gul.example.ts.net")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(BrowserHeader, "1")
		r.Header.Set(CSRFHeader, csrf)
		browserFetchMetadata(r.Header)
		r.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusForbidden ||
			body["code"] != "DENIED" || body["class"] != "denied" {
			t.Fatalf("remote %s: expected 403 DENIED, got %d %s", method, w.Code, w.Body)
		}
	}
	if resolves.Load() != 0 {
		t.Fatalf("remote LibraryManager resolved upstream %d times", resolves.Load())
	}
}

func TestLibraryManagerLocalIngressValidatesJSONAndAllowsLoopback(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	var resolves atomic.Int32
	resolver := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		resolves.Add(1)
		return router.Target{}, errors.New("tool unavailable")
	})
	handler, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Cockpit: resolver})
	if err != nil {
		t.Fatal(err)
	}

	sendLocal := func(method, payload string, desktop bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, f.boundary.localOrigin+LibraryManagerPrefix+method, strings.NewReader(payload))
		r.TLS = &tls.ConnectionState{}
		r.RemoteAddr = "127.0.0.1:54321"
		r.Header.Set("Origin", f.boundary.localOrigin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(BrowserHeader, "1")
		r.Header.Set(CSRFHeader, csrf)
		if desktop {
			r.Header.Set(DesktopHeader, f.boundary.GrantNativeDesktop())
		}
		browserFetchMetadata(r.Header)
		r.AddCookie(&http.Cookie{Name: SessionCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	// Unknown JSON field rejected with 400 before hitting router.
	w := sendLocal("GetProviders", `{"unknown_field":1}`, false)
	if w.Code != http.StatusBadRequest || resolves.Load() != 0 {
		t.Fatalf("expected 400 on unknown field, got %d (resolves=%d)", w.Code, resolves.Load())
	}

	// Local loopback browser and Desktop both pass boundary ingress check and reach router.
	wLocal := sendLocal("GetProviders", `{}`, false)
	wDesktop := sendLocal("GetProviders", `{}`, true)
	if wLocal.Code == http.StatusForbidden || wDesktop.Code == http.StatusForbidden || resolves.Load() != 2 {
		t.Fatalf("local/desktop should reach router: local=%d desktop=%d resolves=%d", wLocal.Code, wDesktop.Code, resolves.Load())
	}
}
