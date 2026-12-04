package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/storage"
)

type k2SmokeRule struct {
	method string
	path   *regexp.Regexp
}

type k2SmokeGuard struct {
	mu      sync.Mutex
	methods []k2SmokeRule
	sent    int
	blocked int
}

func newK2SmokeGuard(t *testing.T) *k2SmokeGuard {
	t.Helper()
	const allowed = `
		get-trash lifecycle-plan-create get-lifecycle-plans-id lifecycle-plan-commit
		post-versions-id-annotations get-annotations-id patch-annotations-id get-annotations-id-history library-annotations delete-annotations-id
		get-configuration head-configuration configuration-plan-create configuration-plan-commit operation-outcome
		post-uploads upload-entry-put get-uploads-id get-uploads-id-ranges post-uploads-id-complete post-uploads-id-abandon post-imports library-files library-file
		library-capabilities library-status library-projects library-documents library-document library-versions library-version
		get-versions-id-render-bootstrap get-versions-id-metadata get-versions-id-references get-versions-id-backlinks
		library-review put-versions-id-review get-versions-id-review-history library-revisit put-documents-id-revisit
		get-versions-id-reader-preference get-versions-id-reading-position put-versions-id-reading-position get-versions-id-page-position
		get-jobs get-jobs-id post-jobs-id-cancel events
	`
	index, err := contracts.HaeryongContract()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := contracts.ReadManifest(contracts.HaeryongManifestBytes(), index)
	if err != nil {
		t.Fatal(err)
	}
	rules := &k2SmokeGuard{}
	add := func(method, path string) {
		quoted := regexp.QuoteMeta(path)
		quoted = strings.NewReplacer(`\{id\}`, "[^/]+", `\{operation_id\}`, "[^/]+").Replace(quoted)
		rules.methods = append(rules.methods, k2SmokeRule{method, regexp.MustCompile("^" + quoted + "$")})
	}
	add("GET", "/aquarium/v1/describe")
	add("GET", "/aquarium/v1/operations")
	for _, id := range strings.Fields(allowed) {
		found := false
		for _, op := range manifest.Operations {
			if op.ID == id {
				add(op.Method, op.Path)
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("smoke allowlist operation missing: %s", id)
		}
	}
	return rules
}

func (g *k2SmokeGuard) check(method, path string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, pattern := range g.methods {
		if method == pattern.method && pattern.path.MatchString(path) {
			g.sent++
			return nil
		}
	}
	g.blocked++
	return fmt.Errorf("smoke refused unlisted method/path %s %s", method, path)
}

func (g *k2SmokeGuard) verify(t *testing.T) {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.blocked != 0 {
		t.Fatalf("%d operations tried to leave the smoke allowlist", g.blocked)
	}
	t.Logf("profile transport checked %d requests with 0 render Opens", g.sent)
}

type k2SmokePicker struct{ input, output string }

func (p k2SmokePicker) PickLibraryFolder(context.Context) (string, error)       { return p.input, nil }
func (p k2SmokePicker) PickLibrarySave(context.Context, string) (string, error) { return p.output, nil }

func haeryongPanelSmoke(t *testing.T, ctx context.Context, scratch string, reg serviceclient.Registration, project string) {
	t.Helper()
	client, err := serviceclient.Connect(ctx, reg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	gul := filepath.Join(scratch, "gul")
	if err := os.Mkdir(gul, 0700); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(ctx, filepath.Join(gul, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	accounts := auth.NewService(store.Auth())
	grant, err := accounts.GrantLocalSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const password = "isolated K2 Library smoke password"
	subject, err := accounts.FirstRunSetup(ctx, grant, []byte(password))
	if err != nil {
		t.Fatal(err)
	}
	sessions := auth.NewSessions(store.Auth())
	login, err := sessions.Issue(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://127.0.0.1:443"
	boundary, err := api.NewBrowserBoundary(accounts, sessions, origin)
	if err != nil {
		t.Fatal(err)
	}
	picker := k2SmokePicker{input: filepath.Join(scratch, "intake"), output: filepath.Join(scratch, "saved.html")}
	if err := os.MkdirAll(filepath.Join(picker.input, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	const content = "<html><body>Gul E21-T4 nested intake</body></html>"
	for filename, data := range map[string]string{"index.html": content, "nested/part.txt": "nested fixture", "nested/empty.txt": ""} {
		if err := os.WriteFile(filepath.Join(picker.input, filename), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{Registration: reg.Tool, Service: client, Policies: router.HaeryongLibraryPolicies()}, nil
	})
	handler, err := api.NewAuthenticatedRoutes(boundary, api.FeatureHandlers{Cockpit: routes, Library: routes,
		LibraryImportPicker: picker, LibrarySavePicker: picker, LibraryPrivatePaths: []string{gul}})
	if err != nil {
		t.Fatal(err)
	}
	desktop := boundary.GrantNativeDesktop()
	post := func(path string, payload any, status int) []byte {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequestWithContext(ctx, "POST", origin+path, bytes.NewReader(raw))
		r.RemoteAddr = "127.0.0.1:12345"
		r.Header = http.Header{"Origin": {origin}, "Content-Type": {"application/json"}, "Connect-Protocol-Version": {"1"},
			"Sec-Fetch-Site": {"same-origin"}, "Sec-Fetch-Mode": {"cors"}, "Sec-Fetch-Dest": {"empty"}}
		r.Header.Set(api.BrowserHeader, "1")
		r.Header.Set(api.DesktopHeader, desktop)
		r.Header.Set(api.CSRFHeader, auth.CSRFToken(login.Token))
		r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: login.Token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s HTTP %d want %d: %.350s", path, w.Code, status, w.Body.Bytes())
		}
		return w.Body.Bytes()
	}
	panel := func(method string, payload any, status int) map[string]any {
		t.Helper()
		raw := post(api.LibraryPanelPrefix+method, payload, status)
		var result map[string]any
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return result
	}
	native := func(method string, payload any, phase string) {
		t.Helper()
		raw := bytes.TrimSpace(post(api.LibraryPanelPrefix+method, payload, 200))
		lines := bytes.Split(raw, []byte("\n"))
		last, err := contracts.RequestObject(lines[len(lines)-1])
		if err != nil || last["phase"] != phase {
			t.Fatalf("%s did not reach %s: %s", method, phase, raw)
		}
	}
	budget := func() { time.Sleep(550 * time.Millisecond) }
	bootstrap := panel("GetBootstrap", map[string]any{}, 200)
	for _, key := range []string{"lifecycle", "purge", "note_delete", "admin_config", "native_import", "native_save"} {
		if bootstrap[key] != true {
			t.Fatalf("bootstrap omitted %s: %+v", key, bootstrap)
		}
	}
	native("NativeImport", map[string]any{"project_id": project, "title": "Gul E21 T4 native smoke"}, "imported")
	bound, release, err := sessions.Bind(ctx, login.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	// Keep the actual API-issued grant and principal on Console setup calls.
	access := router.Access{Ingress: router.Desktop, ShellOrigin: origin, Current: func(c context.Context) (router.Identity, error) {
		session, err := sessions.Current(c)
		return router.Identity{PrincipalRef: session.PrincipalRef, SubjectID: session.SubjectID, StepUpAt: session.StepUpAt}, err
	}}
	console := func(method, path string, input any, status int) map[string]any {
		t.Helper()
		req := router.ConsoleRequest{Method: method, Path: "/api/v1" + path}
		if input != nil {
			req.Body, _ = json.Marshal(input)
			req.Headers = map[string]string{"Content-Type": "application/json", "Idempotency-Key": uuid.NewString()}
		}
		op, failure := router.ParseConsole(req, router.Desktop)
		if failure != nil {
			t.Fatalf("%s: %+v", path, failure)
		}
		result, failure := routes.Console(bound, access, op)
		if failure != nil || result.Status != status {
			t.Fatalf("%s %s HTTP %d: %+v", method, path, result.Status, failure)
		}
		out, err := contracts.RequestObject(result.Data)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	documents := console("GET", "/documents", nil, 200)
	var doc, version string
	for _, row := range documents["items"].([]any) {
		item := row.(map[string]any)
		if item["title"] == "Gul E21 T4 native smoke" {
			doc, _ = item["document_id"].(string)
			version, _ = item["latest_version_id"].(string)
		}
	}
	if !contracts.ConsoleUUID(doc) || !contracts.ConsoleUUID(version) {
		t.Fatal("native import did not publish a document and version")
	}
	native("NativeSave", map[string]any{"document_id": doc, "version_id": version, "path": "index.html"}, "saved")
	if raw, err := os.ReadFile(picker.output); err != nil || string(raw) != content {
		t.Fatal("native save bytes differed", err)
	}
	note := console("POST", "/versions/"+version+"/annotations", map[string]any{"body": "isolated smoke note", "selected_text": nil,
		"body_ref": nil, "context": nil, "context_ref": nil, "page_path": nil, "page_query": "", "page_fragment": "", "region_id": nil}, 201)
	noteInput := map[string]any{"annotation_id": note["annotation_id"]}
	budget()
	if result := panel("NoteDeletePreview", noteInput, 403); result["code"] != "STEP_UP_REQUIRED" {
		t.Fatal("missing step-up was not reported")
	}
	post("/gul.v2.AuthService/StepUp", map[string]any{"password": []byte(password)}, 200)
	budget()
	preview := panel("NoteDeletePreview", noteInput, 200)
	budget()
	confirmed := func(draft map[string]any) map[string]any {
		return map[string]any{"reference": draft["reference"], "confirmed": true}
	}
	outcome := func(draft map[string]any) map[string]any { return map[string]any{"reference": draft["reference"]} }
	panel("DeleteNote", confirmed(preview), 200)
	if result := panel("GetMutationOutcome", outcome(preview), 200); result["state"] != "completed" {
		t.Fatal("Note deletion did not reconcile")
	}

	config := panel("GetConfiguration", map[string]any{}, 200)
	retention := config["retention"].(map[string]any)
	retention["trash"] = "7d"
	budget()
	plan := panel("ConfigurationPlan", map[string]any{"config_revision": config["config_revision"], "retention": retention, "confirmed": false}, 200)
	budget()
	panel("ConfigurationCommit", confirmed(plan), 200)
	if result := panel("GetConfigurationOutcome", outcome(plan), 200); result["state"] != "completed" {
		t.Fatal("configuration did not reconcile")
	}
	current := panel("GetConfiguration", map[string]any{}, 200)
	if current["config_revision"] == config["config_revision"] || current["retention"].(map[string]any)["trash"] != "7d" {
		t.Fatal("configuration readback did not advance")
	}

	budget()
	trash := panel("LifecyclePlan", map[string]any{"document_id": doc, "operation": "trash"}, 200)
	budget()
	panel("LifecycleCommit", confirmed(trash), 200)
	page := panel("GetTrash", map[string]any{}, 200)
	trashRows, err := json.Marshal(page["items"])
	if err != nil || !bytes.Contains(trashRows, []byte(doc)) {
		t.Fatal("trashed document was not listed")
	}
	budget()
	purge := panel("LifecyclePlan", map[string]any{"document_id": doc, "operation": "purge"}, 200)
	if purge["to_lifecycle"] != "purged" {
		t.Fatal("unexpected purge plan target")
	}
	budget()
	result := panel("LifecycleCommit", confirmed(purge), 200)
	jobID, _ := result["job_id"].(string)
	if !contracts.ConsoleUUID(jobID) {
		t.Fatal("purge commit did not return a job ID")
	}
	deadline := time.Now().Add(8 * time.Second)
	for {
		observed := panel("GetMutationOutcome", outcome(purge), 200)
		job, _ := observed["job"].(map[string]any)
		progress, _ := job["result"].(map[string]any)
		protectedGC := job["state"] == "paused" && progress["metadata_removed"] == true &&
			progress["stage"] == "gc" && progress["reason"] == "protected"
		if job["job_id"] == jobID && (job["state"] == "completed" || protectedGC) {
			t.Logf("live purge job state=%v stage=%v reason=%v metadata_removed=%v",
				job["state"], progress["stage"], progress["reason"], progress["metadata_removed"])
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("purge job did not complete or pause in protected GC after metadata removal: state=%v stage=%v reason=%v metadata_removed=%v",
				job["state"], progress["stage"], progress["reason"], progress["metadata_removed"])
		}
		time.Sleep(200 * time.Millisecond)
	}
	afterPurge := panel("GetTrash", map[string]any{}, 200)
	items, ok := afterPurge["items"].([]any)
	if !ok || afterPurge["next_cursor"] != nil {
		t.Fatal("isolated Trash did not return a complete listing after purge")
	}
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok || row["document_id"] == doc {
			t.Fatal("Trash still lists the purged document or returned an invalid row")
		}
	}
	t.Log("live purge removed the document from Trash")
	t.Log("live cockpit step-up, bodyless note deletion, configuration, native intake/save, and lifecycle panel round trips passed")
}
