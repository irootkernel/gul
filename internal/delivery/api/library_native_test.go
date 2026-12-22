package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

type panelFixturePicker struct{ folder, destination string }

func (p panelFixturePicker) PickLibraryFolder(context.Context) (string, error) { return p.folder, nil }
func (p panelFixturePicker) PickLibrarySave(context.Context, string) (string, error) {
	return p.destination, nil
}

func TestLibraryPanelNativeTransferWithFixture(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-e21-api-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	private := filepath.Join(root, "auth")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(t.Context(), filepath.Join(private, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	accounts := auth.NewService(store.Auth())
	grant, err := accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := accounts.FirstRunSetup(t.Context(), grant, []byte("isolated Library API password"))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessions(store.Auth())
	login, err := sessions.Issue(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://127.0.0.1:443"
	var clockOffset atomic.Int64
	boundary, err := api.NewBrowserBoundaryWithClock(accounts, sessions, func() time.Time {
		return time.Now().Add(time.Duration(clockOffset.Load()))
	}, origin)
	if err != nil {
		t.Fatal(err)
	}
	token, csrf := login.Token, auth.CSRFToken(login.Token)
	fixture, reg, err := fixturerenderer.StartProducer(root, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixture.Close() })
	k2, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k2.CloseIdleConnections)
	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{Registration: reg.Tool, Service: k2, Policies: router.HaeryongLibraryPolicies()}, nil
	})
	picker := panelFixturePicker{filepath.Join(root, "input"), filepath.Join(root, "output")}
	if err := os.Mkdir(picker.folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(picker.folder, "index.html"), []byte("fixture import"), 0600); err != nil {
		t.Fatal(err)
	}
	handler, err := api.NewAuthenticatedRoutes(boundary, api.FeatureHandlers{Cockpit: routes, LibraryImportPicker: picker, LibrarySavePicker: picker})
	if err != nil {
		t.Fatal(err)
	}
	desktop := boundary.GrantNativeDesktop()
	check := func(t *testing.T, handler http.Handler, method, body, phase, code string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, origin+api.LibraryPanelPrefix+method, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.BrowserHeader, "1")
		r.Header.Set(api.CSRFHeader, csrf)
		r.Header.Set(api.DesktopHeader, desktop)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Sec-Fetch-Mode", "cors")
		r.Header.Set("Sec-Fetch-Dest", "empty")
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		var progress struct {
			Phase string `json:"phase"`
			Code  string `json:"code"`
		}
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &progress); err != nil || w.Code != 200 || progress.Phase != phase || progress.Code != code {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), root) {
			t.Fatal("native path was serialized")
		}
	}
	const importInput = `{"project_id":"10000000-0000-0000-0000-000000000003","title":"Fixture"}`
	check(t, handler, "NativeImport", importInput, "imported", "")
	t.Run("sealing and import job outlast chunk idle", func(t *testing.T) {
		const idle = 500 * time.Millisecond
		fixture.DelayNativeImport(2 * idle)
		check(t, api.NativeImportHandlerWithIdleForTest(boundary, routes, picker, idle), "NativeImport", importInput, "imported", "")
		counts := fixture.Counts()
		if counts.NativeAbandons != 0 || counts.NativeImportJobReads < 2 {
			t.Fatalf("abandon=%d import Job reads=%d", counts.NativeAbandons, counts.NativeImportJobReads)
		}
	})
	t.Run("NativeReplaceDraft succeeds on Desktop and rejects Remote with 403", func(t *testing.T) {
		clockOffset.Add(int64(600 * time.Millisecond))
		replaceInput := `{"project_id":"10000000-0000-0000-0000-000000000003","draft_id":"` + fixturerenderer.DraftID + `","if_match":"\"draft-1\"","title":"Replaced Draft","default_page":"index.html"}`
		check(t, handler, "NativeReplaceDraft", replaceInput, "replaced", "")

		r := httptest.NewRequest(http.MethodPost, origin+api.LibraryPanelPrefix+"NativeReplaceDraft", strings.NewReader(replaceInput))
		r.RemoteAddr = "100.64.0.2:12345"
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(api.BrowserHeader, "1")
		r.Header.Set(api.CSRFHeader, csrf)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("Sec-Fetch-Mode", "cors")
		r.Header.Set("Sec-Fetch-Dest", "empty")
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("remote NativeReplaceDraft: status %d, want 403 (%s)", w.Code, w.Body.String())
		}
	})
	const save = `{"document_id":"10000000-0000-0000-0000-000000000001","version_id":"10000000-0000-0000-0000-000000000002","path":"index.html"}`
	check(t, handler, "NativeSave", save, "saved", "")
	check(t, handler, "NativeSave", save, "error", "FILE_EXISTS")
	if contents, err := os.ReadFile(picker.destination); err != nil || string(contents) != "<p>fixture file</p>" {
		t.Fatal("native save final bytes did not match", err)
	}
}
