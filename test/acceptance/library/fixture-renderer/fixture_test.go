package fixturerenderer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

func shortProfile(t *testing.T) string {
	t.Helper()
	path, err := os.MkdirTemp("/tmp", "gul-e21-renderer-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(path) })
	return path
}

func TestFixtureRegistrationAndRendererNavigation(t *testing.T) {
	fixture, reg, err := fixtureRegistration(shortProfile(t), true)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(fixture.describe)
	if err != nil {
		t.Fatal(err)
	}
	describe, err := contracts.ReadDescribe(raw, reg.Tool.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := contracts.VerifyAPIPin(reg.APIPin, describe, reg.ContractFiles, fixture.manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := contracts.ReadManifest(fixture.manifest, reg.ManifestContract); err != nil {
		t.Fatal(err)
	}

	result := fixtureOpen(t, fixture)
	handler := fixture.Renderer(fixtureRender, fixtureShell)
	if response := fixtureHandoff(handler, result, "null"); response.Code != http.StatusForbidden {
		t.Fatalf("fixture accepted null handoff origin: %d", response.Code)
	}
	if response := fixtureHandoff(handler, result, fixtureShell); response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/index.html?q=%20#section" {
		t.Fatalf("fixture handoff status=%d location=%q", response.Code, response.Header().Get("Location"))
	}
	if response := fixtureHandoff(handler, result, fixtureShell); response.Code != http.StatusForbidden {
		t.Fatalf("fixture handoff replay status=%d", response.Code)
	}
	top := httptest.NewRequest(http.MethodGet, fixtureRender+"/second.html?q=%20", nil)
	top.Header.Set("Sec-Fetch-Mode", "navigate")
	top.Header.Set("Sec-Fetch-Dest", "document")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, top)
	target := fixtureShell + contracts.LibraryLogicalPrefix + DocumentID + "/" + VersionID
	if w.Code != http.StatusOK || w.Header().Get("Location") != "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
		!strings.Contains(w.Body.String(), target) || !strings.Contains(w.Body.String(), `q.set("page_query",location.search.slice(1))`) ||
		!strings.Contains(w.Body.String(), `q.set("page_fragment",location.hash.slice(1))`) {
		t.Fatalf("top redirect status=%d body=%q", w.Code, w.Body)
	}
}

const fixtureShell = "http://127.0.0.1:17425"
const fixtureRender = "http://127.0.0.1:18425"
const fixturePrincipal = "gul-session:fixture_test_principal"
const fixtureOpenPath = "/api/v1/versions/" + VersionID + "/render-sessions"

func fixtureOpen(t *testing.T, fixture *Fixture) router.RenderSession {
	t.Helper()
	fixture.Wire(fixtureShell, "", [2]string{fixtureRender}, [2]string{})
	open := httptest.NewRequest(http.MethodPost, fixtureOpenPath, nil)
	open.Header.Set("Aquarium-Shell-Origin", fixtureShell)
	open.Header.Set(serviceclient.PrincipalRefHeader, fixturePrincipal)
	w := httptest.NewRecorder()
	fixture.control(w, open)
	var result struct {
		Data      router.RenderSession `json:"data"`
		RequestID string               `json:"request_id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
		result.RequestID == "" || result.Data.Session == "" {
		t.Fatalf("fixture Open did not return a native envelope: %d", w.Code)
	}
	return result.Data
}

func fixtureHandoff(handler http.Handler, result router.RenderSession, shell string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, result.Handoff.URL+"?page="+url.QueryEscape("/index.html?q=%20#section"),
		strings.NewReader(url.Values{"secret": {result.Handoff.Secret}}.Encode()))
	req.Header.Set("Origin", shell)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestFixtureRendererCookiesSurviveClosingOneTab(t *testing.T) {
	fixture, _, err := fixtureRegistration(shortProfile(t), true)
	if err != nil {
		t.Fatal(err)
	}
	handler := fixture.Renderer(fixtureRender, fixtureShell)
	first, second := fixtureOpen(t, fixture), fixtureOpen(t, fixture)
	cookies := make([]*http.Cookie, 0, 2)
	for _, session := range []router.RenderSession{first, second} {
		response := fixtureHandoff(handler, session, fixtureShell)
		set := response.Result().Cookies()
		if response.Code != http.StatusSeeOther || len(set) != 1 || set[0].Name != deliveryCookiePrefix+session.Session {
			t.Fatalf("session cookie missing from handoff: %d", response.Code)
		}
		cookies = append(cookies, set[0])
	}
	load := func(cookies ...*http.Cookie) int {
		req := httptest.NewRequest(http.MethodGet, fixtureRender+"/index.html", nil)
		req.Header.Set("Sec-Fetch-Dest", "iframe")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	for _, session := range []router.RenderSession{first, second} {
		req := httptest.NewRequest(http.MethodPost, fixtureOpenPath+"/"+session.Session+"/close", nil)
		req.Header.Set(serviceclient.PrincipalRefHeader, fixturePrincipal)
		w := httptest.NewRecorder()
		fixture.control(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("fixture Close status %d", w.Code)
		}
		if session.Session == first.Session && (load(cookies[0]) != http.StatusGone || load(cookies...) != http.StatusOK) {
			t.Fatal("closing first tab changed authorization for the second delivery cookie")
		}
	}
	if load(cookies...) != http.StatusGone {
		t.Fatal("closed render cookies retained delivery authority")
	}
}
