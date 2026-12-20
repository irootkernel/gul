package api

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/storage"
)

func TestLibraryHTTPSFetchMetadata(t *testing.T) {
	const origin = "https://127.0.0.1:17423"
	b := &BrowserBoundary{localOrigin: origin, origins: map[string]bool{origin: true}, now: time.Now}
	handler := b.Protect(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		name, header, alteration, value string
	}{
		{"browser", "", "", ""},
		{"same-origin mode", "Sec-Fetch-Mode", "valid", "same-origin"},
		{"site missing", "Sec-Fetch-Site", "delete", ""},
		{"site changed", "Sec-Fetch-Site", "replace", "same-site"},
		{"site duplicate", "Sec-Fetch-Site", "duplicate", "same-origin"},
		{"mode missing", "Sec-Fetch-Mode", "delete", ""},
		{"mode changed", "Sec-Fetch-Mode", "replace", "navigate"},
		{"mode duplicate", "Sec-Fetch-Mode", "duplicate", "cors"},
		{"destination missing", "Sec-Fetch-Dest", "delete", ""},
		{"destination changed", "Sec-Fetch-Dest", "replace", "document"},
		{"destination duplicate", "Sec-Fetch-Dest", "duplicate", "empty"},
		{"user present", "Sec-Fetch-User", "replace", "?1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, origin+"/gul.v2.AuthService/GetSession", nil)
			req.RemoteAddr = "127.0.0.1:20201"
			req.Header.Set("Origin", origin)
			req.Header.Set(BrowserHeader, "1")
			browserFetchMetadata(req.Header)
			want := http.StatusForbidden
			switch tc.alteration {
			case "delete":
				req.Header.Del(tc.header)
			case "replace":
				req.Header.Set(tc.header, tc.value)
			case "duplicate":
				req.Header.Add(tc.header, tc.value)
			case "valid":
				req.Header.Set(tc.header, tc.value)
				fallthrough
			default:
				want = http.StatusNoContent
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != want {
				t.Fatalf("status %d, want %d", w.Code, want)
			}
		})
	}
}

func TestLibraryGrantBindsOriginalLiveSession(t *testing.T) {
	const origin, library = "https://127.0.0.1:17423", "http://127.0.0.1:17425"
	ctx := t.Context()
	now := time.Now()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.OpenWithClock(ctx, filepath.Join(dir, "fixture.sqlite"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	accounts := auth.NewService(store.Auth())
	setup, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subject, err := accounts.FirstRunSetup(ctx, setup, []byte("library fixture password"))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessionsWithClock(store.Auth(), func() time.Time { return now })
	credentials, err := sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewBrowserBoundary(accounts, sessions, origin)
	if err != nil {
		t.Fatal(err)
	}
	b.now = func() time.Time { return now }
	b.ConfigureLibrary(library)
	grantHandler := b.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { b.issueScopedLibraryGrant(w, r, nil) }))
	issue := func(desktop, csrf string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, origin+libraryGrantPath, strings.NewReader("{}"))
		req.RemoteAddr = "127.0.0.1:10400"
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(BrowserHeader, "1")
		browserFetchMetadata(req.Header)
		req.Header.Set(DesktopHeader, desktop)
		req.Header.Set(CSRFHeader, csrf)
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: credentials.Token})
		w := httptest.NewRecorder()
		grantHandler.ServeHTTP(w, req)
		return w
	}
	for _, w := range []*httptest.ResponseRecorder{issue("", credentials.CSRF), issue(b.GrantNativeDesktop(), "old")} {
		if w.Code != http.StatusForbidden {
			t.Fatalf("grant issued without desktop and CSRF: %d", w.Code)
		}
	}
	issued := issue(b.GrantNativeDesktop(), credentials.CSRF)
	var grant struct{ Origin, Grant string }
	if issued.Code != http.StatusOK || json.Unmarshal(issued.Body.Bytes(), &grant) != nil || grant.Origin != library ||
		!auth.ValidSecret(grant.Grant) || strings.Contains(issued.Body.String(), credentials.Token) || issued.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid desktop Library grant response")
	}
	assertSession := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current, err := sessions.Current(r.Context())
		if err != nil || current.SessionIdentity != credentials.Session.SessionIdentity || r.Header.Get("Cookie") != "" ||
			r.Header.Get(LibraryGrantHeader) != "" {
			t.Fatal("Library request did not bind the original session internally")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	api := b.ProtectLibrary(assertSession, false)
	doc := b.ProtectLibrary(assertSession, true)
	call := func(document bool, mutate func(*http.Request)) int {
		t.Helper()
		handler, method, path := api, http.MethodPost, LibraryPrefix+"Open"
		if document {
			handler, method, path = doc, http.MethodGet, contracts.LibraryViewPath
		}
		req := httptest.NewRequest(method, library+path, nil)
		req.RemoteAddr = "127.0.0.1:20300"
		if !document {
			req.Header.Set("Origin", library)
		}
		req.Header.Set(LibraryGrantHeader, grant.Grant)
		req.AddCookie(&http.Cookie{Name: SessionCookie, Value: credentials.Token})
		if mutate != nil {
			mutate(req)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	for _, tc := range []struct {
		name   string
		doc    bool
		mutate func(*http.Request)
		want   int
	}{
		{"no metadata", false, nil, 204},
		{"cors", false, func(r *http.Request) { browserFetchMetadata(r.Header) }, 204},
		{"tampered metadata", false, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, 403},
		{"other origin", false, func(r *http.Request) { r.Header.Set("Origin", origin) }, 403},
		{"other host", false, func(r *http.Request) { r.Host = "localhost:17425" }, 403},
		{"forwarded", false, func(r *http.Request) { r.Header.Set("Forwarded", "") }, 403},
		{"foreign peer", false, func(r *http.Request) { r.RemoteAddr = "192.0.2.1:1" }, 403},
		{"TLS", false, func(r *http.Request) { r.TLS = &tls.ConnectionState{} }, 403},
		{"cookie only", false, func(r *http.Request) { r.Header.Del(LibraryGrantHeader) }, 401},
		{"tampered grant", false, func(r *http.Request) { r.Header.Set(LibraryGrantHeader, auth.NewSecret()) }, 401},
		{"duplicate grant", false, func(r *http.Request) { r.Header.Add(LibraryGrantHeader, grant.Grant) }, 401},
		{"native entry", true, nil, 204},
		{"native reload", true, func(r *http.Request) {
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			r.Header.Set("Sec-Fetch-Dest", "document")
		}, 204},
		{"iframe", true, func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "iframe") }, 403},
		{"not a document", true, func(r *http.Request) { r.URL.Path = "/settings" }, 403},
		{"document without grant", true, func(r *http.Request) { r.Header.Del(LibraryGrantHeader) }, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := call(tc.doc, tc.mutate); got != tc.want {
				t.Fatalf("status %d, want %d", got, tc.want)
			}
		})
	}
	now = now.Add(libraryGrantTTL + time.Second)
	if call(true, nil) != 401 {
		t.Fatal("idle grant did not expire")
	}
	refreshed := issue(b.GrantNativeDesktop(), credentials.CSRF)
	if refreshed.Code != 200 || json.Unmarshal(refreshed.Body.Bytes(), &grant) != nil || call(true, nil) != 204 {
		t.Fatal("active session could not obtain a replacement grant")
	}
	if err := sessions.Revoke(ctx, credentials.Token); err != nil || call(true, nil) != 401 || call(false, nil) != 401 ||
		issue(b.GrantNativeDesktop(), credentials.CSRF).Code != 401 {
		t.Fatal("revoked session retained Library grant or reissue authority")
	}
}

func TestProtectLibraryDocumentAndDraftViewQueries(t *testing.T) {
	const origin, library = "https://127.0.0.1:17423", "http://127.0.0.1:17425"
	const draftID = "10000000-0000-0000-0000-000000000003"
	const docID = "10000000-0000-0000-0000-000000000001"
	const verID = "10000000-0000-0000-0000-000000000002"
	ctx := t.Context()
	now := time.Now()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.OpenWithClock(ctx, filepath.Join(dir, "fixture.sqlite"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	accounts := auth.NewService(store.Auth())
	setup, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subject, err := accounts.FirstRunSetup(ctx, setup, []byte("library fixture password"))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessionsWithClock(store.Auth(), func() time.Time { return now })
	credentials, err := sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewBrowserBoundary(accounts, sessions, origin)
	if err != nil {
		t.Fatal(err)
	}
	b.now = func() time.Time { return now }
	b.ConfigureLibrary(library)
	grantHandler := b.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { b.issueScopedLibraryGrant(w, r, nil) }))
	grantReq := httptest.NewRequest(http.MethodPost, origin+libraryGrantPath, strings.NewReader("{}"))
	grantReq.RemoteAddr = "127.0.0.1:10400"
	grantReq.Header.Set("Origin", origin)
	grantReq.Header.Set("Content-Type", "application/json")
	grantReq.Header.Set(BrowserHeader, "1")
	browserFetchMetadata(grantReq.Header)
	grantReq.Header.Set(DesktopHeader, b.GrantNativeDesktop())
	grantReq.Header.Set(CSRFHeader, credentials.CSRF)
	grantReq.AddCookie(&http.Cookie{Name: SessionCookie, Value: credentials.Token})
	gw := httptest.NewRecorder()
	grantHandler.ServeHTTP(gw, grantReq)
	var grant struct{ Grant string }
	if gw.Code != http.StatusOK || json.Unmarshal(gw.Body.Bytes(), &grant) != nil {
		t.Fatalf("grant failed: %d %s", gw.Code, gw.Body.String())
	}
	doc := b.ProtectLibrary(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }), true)
	for _, tc := range []struct {
		name  string
		query string
		want  int
	}{
		{"valid draft_id", "?draft_id=" + draftID + "&page=index.html", http.StatusOK},
		{"valid published doc+ver", "?document_id=" + docID + "&version_id=" + verID + "&page=index.html", http.StatusOK},
		{"mixed draft_id and document_id", "?draft_id=" + draftID + "&document_id=" + docID, http.StatusNotFound},
		{"mixed draft_id and version_id", "?draft_id=" + draftID + "&version_id=" + verID, http.StatusNotFound},
		{"non-uuid draft_id", "?draft_id=not-a-uuid", http.StatusNotFound},
		{"mismatched workspace", "?workspace=ws1&draft_id=" + draftID, http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, library+contracts.LibraryViewPath+tc.query, nil)
			req.RemoteAddr = "127.0.0.1:20301"
			req.Header.Set(LibraryGrantHeader, grant.Grant)
			w := httptest.NewRecorder()
			doc.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("query %s: status %d, want %d", tc.query, w.Code, tc.want)
			}
		})
	}
}
