package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
)

type settingsPicker struct {
	path  string
	calls int
}

func (p *settingsPicker) PickFile(context.Context, string) (string, error) {
	p.calls++
	return p.path, nil
}

type settingsDirectory struct {
	path   string
	calls  int
	before func()
}

func (p *settingsDirectory) PickDirectory(context.Context) (string, error) {
	p.calls++
	if p.before != nil {
		p.before()
	}
	return p.path, nil
}

type settingsWorkspaceProvider struct{}

func (settingsWorkspaceProvider) InspectWorkspace(_ context.Context, path string, _ *string) (workspace.Inspection, error) {
	return workspace.Inspection{ProviderID: "settings-provider-workspace", CanonicalRoot: path, Compatible: true}, nil
}

func TestSettingsRealRoutesNativeAuthorityRemoteRedactionAndCAS(t *testing.T) {
	f := newAuthFixture(t, true)
	core := app.NewCore(app.Dependencies{Authorization: f.boundary, Persistence: ready{}, Provider: ready{}})
	if err := core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Stop(context.Background()) })
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(root, "fixture-executable")
	if err = os.WriteFile(binary, []byte("fixture, never executed"), 0700); err != nil {
		t.Fatal(err)
	}
	initial := config.Record{Schema: config.Schema, Revision: 1, Port: 17423, DolgoraeExecutable: binary, WorkspaceRoots: []string{f.fileRoot}, SetupComplete: true}
	store, err := config.Open(root, initial)
	if err != nil {
		t.Fatal(err)
	}
	picker := &settingsPicker{path: binary}
	directory := &settingsDirectory{path: f.fileRoot}
	service := &settings.Service{Store: store, Effective: initial, Picker: picker}
	ws := workspace.NewService(settingsWorkspaceProvider{}, f.store.Presentation(), directory, initial.WorkspaceRoots)
	adoptions := 0
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Settings: &SettingsHandler{Core: core, Service: service, ControllerAdopter: func(_ context.Context, subject, id string) error {
		if subject == "" || id != "owned-session" {
			return errors.New("invalid adoption scope")
		}
		adoptions++
		return nil
	}}, Workspace: &WorkspaceHandler{Core: core, Workspaces: ws, Metadata: workspace.NewMetadata(f.store.Presentation())}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = routes
	token, csrf := loginFixture(t, f, "")
	tick := time.Now()
	f.boundary.now = func() time.Time { tick = tick.Add(2 * time.Second); return tick }
	call := func(path, body, origin, credential, session, csrfToken string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, f.server.URL+path, strings.NewReader(body))
		if origin == "" {
			origin = f.server.URL
		}
		req.Header.Set("Origin", origin)
		req.Header.Set(BrowserHeader, "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		if strings.Contains(origin, "gul.example") {
			req.Host = "gul.example.ts.net"
		}
		if session != "" {
			req.Header.Set("Cookie", SessionCookie+"="+session)
		}
		if csrfToken != "" {
			req.Header.Set(CSRFHeader, csrfToken)
		}
		if credential != "" {
			req.Header.Set(DesktopHeader, credential)
		}
		out := httptest.NewRecorder()
		routes.ServeHTTP(out, req)
		return out
	}
	get := gulv2connect.SettingsServiceGetProcedure
	for _, pair := range [][2]string{{"", csrf}, {token, ""}} {
		if r := call(get, "{}", "", "", pair[0], pair[1]); r.Code == 200 {
			t.Fatal("auth/CSRF bypass")
		}
	}
	secret := f.boundary.GrantNativeDesktop()
	for _, origin := range []string{f.server.URL, "https://gul.example.ts.net"} {
		r := call(get, "{}", origin, "", token, csrf)
		if r.Code != 200 {
			t.Fatal("offline settings inaccessible", r.Code)
		}
		if bytes.Contains(r.Body.Bytes(), []byte(binary)) || bytes.Contains(r.Body.Bytes(), []byte(f.fileRoot)) || bytes.Contains(r.Body.Bytes(), []byte(secret)) {
			t.Fatal("native state disclosed remotely")
		}
	}
	for _, c := range []struct{ path, body string }{
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","role":""}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","policy":""}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","tailnetHost":""}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","port":17423}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","role":"other"}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","policy":"other"}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","tailnetHost":"other.example.ts.net"}`},
		{gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"1","port":17424}`},
		{gulv2connect.SettingsServiceChooseHostFileProcedure, `{"expectedRevision":"1","kind":"HOST_FILE_KIND_EXECUTABLE"}`},
		{gulv2connect.SettingsServiceChooseHostFileProcedure, `{"expectedRevision":"1","kind":"HOST_FILE_KIND_PROVISIONING"}`},
		{gulv2connect.SettingsServiceAdoptControllerProcedure, `{"sessionId":"owned-session","confirmed":true}`},
		{gulv2connect.SettingsServiceCompleteSetupProcedure, `{"expectedRevision":"1"}`},
		{gulv2connect.WorkspaceServiceRegisterFromNativePickerProcedure, `{"expectedRevision":"1"}`},
	} {
		// A remote-capable cookie and forged local Origin/Host confer no native authority.
		for _, credential := range []string{"", strings.Repeat("x", 43)} {
			r := call(c.path, c.body, "", credential, token, csrf)
			if r.Code != http.StatusForbidden {
				t.Fatalf("native authority bypass %s status=%d", c.path, r.Code)
			}
		}
	}
	if picker.calls != 0 || directory.calls != 0 || adoptions != 0 {
		t.Fatal("denied native operation reached picker or adopter")
	}
	adopt := gulv2connect.SettingsServiceAdoptControllerProcedure
	for _, credentials := range [][2]string{{"", csrf}, {token, ""}} {
		if r := call(adopt, `{"sessionId":"owned-session","confirmed":true}`, "", secret, credentials[0], credentials[1]); r.Code == 200 {
			t.Fatal("native adoption bypassed auth/CSRF")
		}
	}
	for _, body := range []string{`{"sessionId":"owned-session"}`, `{"confirmed":true}`} {
		if r := call(adopt, body, "", secret, token, csrf); r.Code == 200 {
			t.Fatal("unconfirmed or unscoped adoption accepted")
		}
	}
	if r := call(adopt, `{"sessionId":"owned-session","confirmed":true}`, "", secret, token, csrf); r.Code != 200 || adoptions != 1 {
		t.Fatal("authenticated native adoption unavailable", r.Code, adoptions)
	}
	r := call(get, "{}", "", secret, token, csrf)
	if r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(binary)) || bytes.Contains(r.Body.Bytes(), []byte(secret)) {
		t.Fatal("native bootstrap credential did not confer bounded desktop view")
	}
	if r := call(gulv2connect.SettingsServiceChooseHostFileProcedure, `{"expectedRevision":"1","kind":"HOST_FILE_KIND_EXECUTABLE"}`, "https://gul.example.ts.net", secret, token, csrf); r.Code != 403 {
		t.Fatal("native credential accepted outside local origin", r.Code)
	}
	r = call(gulv2connect.SettingsServiceChooseHostFileProcedure, `{"expectedRevision":"1","kind":"HOST_FILE_KIND_EXECUTABLE"}`, "", secret, token, csrf)
	if r.Code != 200 || picker.calls != 1 {
		t.Fatal("authorized file selection failed", r.Code, picker.calls)
	}
	r = call(gulv2connect.SettingsServiceChooseHostFileProcedure, `{"expectedRevision":"1","kind":"HOST_FILE_KIND_EXECUTABLE"}`, "", secret, token, csrf)
	if r.Code != 409 || picker.calls != 1 {
		t.Fatal("stale config reached native picker", r.Code, picker.calls)
	}
	r = call(gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"2","enterToSend":true,"theme":"dark"}`, "https://gul.example.ts.net", "", token, csrf)
	if r.Code != 200 {
		t.Fatal("remote default update failed", r.Code, r.Body.String())
	}
	saved, err := store.Get()
	if err != nil || saved.Revision != 3 || !saved.Defaults.EnterToSend || saved.Defaults.Theme != "dark" || saved.DolgoraeExecutable != binary {
		t.Fatal("wrong saved settings", saved, err)
	}
	if !bytes.Contains(r.Body.Bytes(), []byte(`"theme":"dark"`)) {
		t.Fatalf("settings response missing theme: %s", r.Body.String())
	}
	// Invalid theme value must be rejected without mutating saved revision.
	if bad := call(gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"3","theme":"neon"}`, "https://gul.example.ts.net", "", token, csrf); bad.Code != 400 {
		t.Fatalf("invalid theme admitted: status=%d body=%s", bad.Code, bad.Body.String())
	}
	// Independent theme/enterToSend save works remotely with offline provider and unset profile/model/effort.
	r = call(gulv2connect.SettingsServiceUpdateProcedure, `{"expectedRevision":"3","theme":"light"}`, "https://gul.example.ts.net", "", token, csrf)
	if r.Code != 200 {
		t.Fatalf("independent theme update failed: %d %s", r.Code, r.Body.String())
	}
	saved, err = store.Get()
	if err != nil || saved.Revision != 4 || saved.Defaults.Theme != "light" || !saved.Defaults.EnterToSend {
		t.Fatalf("independent theme save corrupted defaults: %+v err=%v", saved.Defaults, err)
	}
	r = call(gulv2connect.WorkspaceServiceRegisterFromNativePickerProcedure, `{"expectedRevision":"4"}`, "", secret, token, csrf)
	if r.Code != 200 || directory.calls != 1 {
		t.Fatal("authorized directory selection failed", r.Code, directory.calls)
	}
	var result map[string]any
	if err = json.Unmarshal(r.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(r.Body.Bytes(), []byte(f.fileRoot)) {
		t.Fatal("native absolute directory reached browser")
	}
	roots := call(gulv2connect.WorkspaceServiceListRootsProcedure, "{}", "https://gul.example.ts.net", "", token, csrf)
	if roots.Code != 200 || bytes.Contains(roots.Body.Bytes(), []byte(f.fileRoot)) {
		t.Fatal("remote roots expose native paths", roots.Code)
	}
	newRoot, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	directory.path = newRoot
	before, _ := store.Get()
	directory.before = func() {
		directory.before = nil
		if _, err := store.Update(before.Revision, func(c *config.Record) error { c.Defaults.EnterToSend = false; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	body, _ := json.Marshal(map[string]string{"expectedRevision": fmt.Sprint(before.Revision)})
	r = call(gulv2connect.WorkspaceServiceRegisterFromNativePickerProcedure, string(body), "", secret, token, csrf)
	if r.Code != 409 {
		t.Fatal("modal revision race was not refused", r.Code)
	}
	entries, err := f.store.Presentation().ListAttachments(t.Context(), "owner")
	if err != nil || len(entries) != 1 || entries[0].CanonicalRoot != f.fileRoot {
		t.Fatal("CAS refusal changed attachment", entries, err)
	}
	current, _ := store.Get()
	body, _ = json.Marshal(map[string]string{"expectedRevision": fmt.Sprint(current.Revision)})
	r = call(gulv2connect.WorkspaceServiceRegisterFromNativePickerProcedure, string(body), "", secret, token, csrf)
	current, _ = store.Get()
	if r.Code != 200 || !current.SetupComplete || !slices.Contains(current.WorkspaceRoots, newRoot) {
		t.Fatal("native root save lost completion/approval", r.Code, current)
	}
}
