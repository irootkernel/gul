package fixturerenderer

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	loaderReq := httptest.NewRequest(http.MethodGet, fixtureRender+contracts.RenderLoaderPath, nil)
	loaderRes := httptest.NewRecorder()
	handler.ServeHTTP(loaderRes, loaderReq)
	if loaderRes.Code != http.StatusOK || !strings.Contains(loaderRes.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("loader status=%d headers=%v", loaderRes.Code, loaderRes.Header())
	}

	pageReq := httptest.NewRequest(http.MethodGet, fixtureRender+result.EntryURL, nil)
	pageReq.Header.Set("Sec-Fetch-Dest", "iframe")
	pageRes := httptest.NewRecorder()
	handler.ServeHTTP(pageRes, pageReq)
	if pageRes.Code != http.StatusOK || !strings.Contains(pageRes.Body.String(), result.Session) {
		t.Fatalf("capability page status=%d", pageRes.Code)
	}

	top := httptest.NewRequest(http.MethodGet, fixtureRender+result.ContentBaseURL+"second.html?q=%20", nil)
	top.Header.Set("Sec-Fetch-Mode", "navigate")
	top.Header.Set("Sec-Fetch-Dest", "document")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, top)
	if w.Code != http.StatusForbidden {
		t.Fatalf("top navigation allowed: status=%d", w.Code)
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
		result.RequestID == "" || result.Data.Session == "" || !strings.HasPrefix(result.Data.ContentBaseURL, "/r/") {
		t.Fatalf("fixture Open did not return a K10 native envelope: %d %s", w.Code, w.Body.String())
	}
	return result.Data
}

func TestFixtureRendererTokensSurviveClosingOneTab(t *testing.T) {
	fixture, _, err := fixtureRegistration(shortProfile(t), true)
	if err != nil {
		t.Fatal(err)
	}
	handler := fixture.Renderer(fixtureRender, fixtureShell)
	first, second := fixtureOpen(t, fixture), fixtureOpen(t, fixture)
	load := func(entry string) int {
		req := httptest.NewRequest(http.MethodGet, fixtureRender+entry, nil)
		req.Header.Set("Sec-Fetch-Dest", "iframe")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	if load(first.EntryURL) != http.StatusOK || load(second.EntryURL) != http.StatusOK {
		t.Fatal("initial capability loads failed")
	}
	for _, session := range []router.RenderSession{first, second} {
		req := httptest.NewRequest(http.MethodPost, fixtureOpenPath+"/"+session.Session+"/close", nil)
		req.Header.Set(serviceclient.PrincipalRefHeader, fixturePrincipal)
		w := httptest.NewRecorder()
		fixture.control(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("fixture Close status %d", w.Code)
		}
		if session.Session == first.Session && (load(first.EntryURL) != http.StatusGone || load(second.EntryURL) != http.StatusOK) {
			t.Fatal("closing first tab changed authorization for second capability token")
		}
	}
	if load(second.EntryURL) != http.StatusGone {
		t.Fatal("closed render token retained delivery authority")
	}
}
