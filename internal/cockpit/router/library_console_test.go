package router

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const consoleID = "10000000-0000-0000-0000-000000000001"
const consoleID2 = "10000000-0000-0000-0000-000000000002"
const noteBody = `{"action":"edit","body":"updated","selected_text":null,"body_ref":null,"context":null,"context_ref":null}`

func TestConsoleRoutesAndLoopback(t *testing.T) {
	index, err := contracts.HaeryongContract()
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := contracts.ReadManifest(contracts.HaeryongManifestBytes(), index)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range consoleRows {
		t.Run(row.id, func(t *testing.T) {
			found := false
			for _, op := range manifest.Operations {
				if op.ID == row.id {
					found = op.Method == row.method && op.Path == "/api/v1/"+row.path && op.Cost == ""
				}
			}
			if !found {
				t.Fatal("console row drifted from pin")
			}
			path := "/api/v1/" + strings.NewReplacer("{id}", consoleID, "{operation_id}", consoleID).Replace(row.path)
			if row.id == "put-versions-id-reading-position" {
				if _, failure := ConsoleSave(SaveReadingPosition{Version: consoleID, Page: "index.html", Key: newKey(), IfNoneMatch: "*"}, DesktopLibrary); failure != nil {
					t.Fatal(failure)
				}
			}
			_, failure := ParseConsole(ConsoleRequest{Method: row.method, Path: path}, DesktopLibrary)
			accepted := row.id == "get-versions-id-reading-position"
			if (failure == nil) != accepted {
				t.Fatalf("unexpected loopback decision: %+v", failure)
			}
		})
	}
	for _, input := range []ConsoleRequest{
		{Method: "GET", Path: "https://host/api/v1/status"},
		{Method: "GET", Path: "/api/v1/projects?cursor=a&cursor=b"},
		{Method: "GET", Path: "/api/v1/projects?cursor=%xz"},
		{Method: "GET", Path: "/api/v1/versions/" + consoleID + "%2freading-position"},
		{Method: "GET", Path: "/api/v1/versions/../review"},
		{Method: "GET", Path: "/api/v1/status", Body: json.RawMessage(`{}`)},
		{Method: "GET", Path: "/api/v1/status", Headers: map[string]string{"Aquarium-Origin": "local"}},
		{Method: "GET", Path: "/api/v1/search?q=private"},
	} {
		if _, failure := ParseConsole(input, Remote); failure == nil {
			t.Fatalf("invalid console request passed")
		}
	}
}

func TestConsoleProviderCostHasNoDispatch(t *testing.T) {
	var business atomic.Int32
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		business.Add(1)
		http.Error(w, "unexpected", 500)
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	enabled := false
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: binding.Tool, Service: client, Policies: HaeryongLibraryPolicies(), RemoteAIEnabled: func() bool { return enabled }}, nil
	})
	before := business.Load()
	for _, id := range []string{"post-generations", "post-scans", "post-versions-id-questions", "post-drafts-id-retry", "post-jobs-id-resume"} {
		op, _ := client.Operation(id)
		for _, source := range []Ingress{Desktop, Remote} {
			for _, enabled = range []bool{false, true} {
				in := ConsoleRequest{Method: op.Method, Path: strings.ReplaceAll(op.Path, "{id}", consoleID)}
				if _, failure := ParseConsole(in, source); failure == nil || failure.Status != 403 {
					t.Fatalf("console allowed %s", id)
				}
				if id == "post-drafts-id-retry" && (source != Remote || enabled) {
					continue
				}
				if _, failure := r.Invoke(t.Context(), access(source, time.Time{}), Input{Request: Request{Tool: binding.Tool.ID, Operation: id}}); failure == nil || failure.Status != 403 {
					t.Fatalf("forged Invoke allowed %s", id)
				}
			}
		}
	}
	if business.Load() != before {
		t.Fatal("provider dispatch occurred")
	}
}

func TestConsoleDraftReadsPublishRejectAndMacOnlyDenials(t *testing.T) {
	var dispatches atomic.Int32
	route, _ := consoleTestRouter(t, func(w http.ResponseWriter, req *http.Request) {
		dispatches.Add(1)
		w.Header().Set("Content-Type", "application/json")
		draft := fmt.Sprintf(`{"draft_id":%q,"project_id":%q,"document_id":%q,"base_version_id":null,"published_version_id":%q,"document_purpose":"plan","project_name_snapshot":"SecretProject","job_id":%q,"state":"ready","intent":"draft","revision":1,"etag":"\"draft-1\"","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","candidate_origin":"local_authoring","title":"Draft Title","default_page":"index.html","failure_reason":"/Users/PRIVATE"}`,
			consoleID, consoleID2, consoleID, consoleID2, consoleID2)
		switch req.Method + " " + req.URL.Path {
		case "GET /api/v1/drafts":
			fmt.Fprintf(w, `{"request_id":"k10","data":{"items":[%s],"next_cursor":null}}`, draft)
		case "GET /api/v1/drafts/" + consoleID:
			w.Header().Set("ETag", `"draft-1"`)
			fmt.Fprintf(w, `{"request_id":"k10","data":%s}`, draft)
		case "GET /api/v1/drafts/" + consoleID + "/files":
			if req.URL.Query().Get("revision") != "1" {
				t.Errorf("missing revision query: %s", req.URL.RawQuery)
			}
			fmt.Fprint(w, `{"request_id":"k10","data":{"items":[{"path":"index.html","kind":"file","byte_size":"12","bytes_sha256":"`+strings.Repeat("a", 64)+`","media_type":"text/html","etag":"\"f1\""}],"next_cursor":null}}`)
		case "GET /api/v1/drafts/" + consoleID + "/history":
			fmt.Fprintf(w, `{"request_id":"k10","data":{"items":[{"draft_id":%q,"revision":1,"state":"ready","created_at":"2026-12-01T00:00:00Z","candidate_origin":"local_authoring","title":"Draft Title","default_page":"index.html"}],"next_cursor":null}}`, consoleID)
		case "POST /api/v1/drafts/" + consoleID + "/reject":
			if req.Header.Get("If-Match") != `"draft-1"` || req.Header.Get("Idempotency-Key") == "" {
				t.Errorf("reject headers missing If-Match or Idempotency-Key: %v", req.Header)
			}
			w.Header().Set("ETag", `"draft-2"`)
			fmt.Fprintf(w, `{"request_id":"k10","data":%s}`, strings.ReplaceAll(draft, `"state":"ready"`, `"state":"rejected"`))
		case "PATCH /api/v1/drafts/" + consoleID:
			if req.Header.Get("If-Match") != `"draft-1"` || req.Header.Get("Idempotency-Key") == "" {
				t.Errorf("patch headers missing If-Match or Idempotency-Key: %v", req.Header)
			}
			w.Header().Set("ETag", `"draft-2"`)
			patched := strings.ReplaceAll(draft, `"title":"Draft Title"`, `"title":"Updated Draft"`)
			fmt.Fprintf(w, `{"request_id":"k10","data":%s}`, patched)
		case "POST /api/v1/drafts/" + consoleID + "/publish":
			w.Header().Set("ETag", `"draft-2"`)
			fmt.Fprintf(w, `{"request_id":"k10","data":%s}`, strings.ReplaceAll(draft, `"state":"ready"`, `"state":"published"`))
		default:
			t.Errorf("unexpected draft call %s %s", req.Method, req.URL.RequestURI())
			http.NotFound(w, req)
		}
	})
	for _, ingress := range []Ingress{Desktop, Remote} {
		idAccess := access(ingress, time.Time{})
		for _, req := range []ConsoleRequest{
			{Method: "GET", Path: "/api/v1/drafts"},
			{Method: "GET", Path: "/api/v1/drafts/" + consoleID},
			{Method: "GET", Path: "/api/v1/drafts/" + consoleID + "/files?revision=1"},
			{Method: "GET", Path: "/api/v1/drafts/" + consoleID + "/history"},
			{Method: "POST", Path: "/api/v1/drafts/" + consoleID + "/reject", Body: json.RawMessage(`{}`),
				Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`}},
			{Method: "POST", Path: "/api/v1/drafts/" + consoleID + "/publish", Body: json.RawMessage(`{}`),
				Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`}},
		} {
			res, failure := runConsoleTest(t, route, idAccess, req)
			if failure != nil {
				t.Fatalf("%s %s %s failed: %+v", ingress, req.Method, req.Path, failure)
			}
			if strings.Contains(string(res.Data), "PRIVATE") || strings.Contains(string(res.Data), "failure_reason") ||
				strings.Contains(string(res.Data), "document_purpose") || strings.Contains(string(res.Data), "project_name_snapshot") {
				t.Fatalf("%s %s leaked non-allowlisted fields: %s", ingress, req.Path, res.Data)
			}
			if !strings.HasSuffix(req.Path, "/publish") && strings.Contains(string(res.Data), "published_version_id") {
				t.Fatalf("%s %s unexpectedly exposed published_version_id outside publish: %s", ingress, req.Path, res.Data)
			}
			if strings.HasSuffix(req.Path, "/publish") && !strings.Contains(string(res.Data), consoleID2) {
				t.Fatalf("%s %s missing published_version_id on publish: %s", ingress, req.Path, res.Data)
			}
		}
		// Reject/Publish require closed {} body and If-Match (never If-None-Match: *).
		for _, bad := range []ConsoleRequest{
			{Method: "POST", Path: "/api/v1/drafts/" + consoleID + "/reject", Body: json.RawMessage(`{"extra":true}`),
				Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`}},
			{Method: "POST", Path: "/api/v1/drafts/" + consoleID + "/reject", Body: json.RawMessage(`{}`),
				Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-None-Match": "*"}},
		} {
			if _, failure := ParseConsole(bad, ingress); failure == nil || failure.Status != 400 {
				t.Fatalf("invalid reject request accepted (%s): %+v", ingress, failure)
			}
		}
	}
	// Mac-local PATCH drafts/{id} succeeds on Desktop and Local ingress; unknown fields fail with 400.
	for _, macIngress := range []Ingress{Desktop, Local} {
		res, failure := runConsoleTest(t, route, access(macIngress, time.Time{}), ConsoleRequest{
			Method: "PATCH", Path: "/api/v1/drafts/" + consoleID,
			Body:    json.RawMessage(`{"title":"Updated Draft","default_page":"index.html"}`),
			Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`},
		})
		if failure != nil {
			t.Fatalf("%s PATCH drafts/{id} failed: %+v", macIngress, failure)
		}
		if !strings.Contains(string(res.Data), `"Updated Draft"`) || strings.Contains(string(res.Data), "PRIVATE") {
			t.Fatalf("%s PATCH drafts/{id} unexpected response: %s", macIngress, res.Data)
		}
	}
	if _, failure := ParseConsole(ConsoleRequest{
		Method: "PATCH", Path: "/api/v1/drafts/" + consoleID,
		Body:    json.RawMessage(`{"action":"reject"}`),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`},
	}, Desktop); failure == nil || failure.Status != 400 {
		t.Fatalf("invalid PATCH body field allowed on Desktop: %+v", failure)
	}
	// Mac-local-only routes stay 403 over Remote Console ingress.
	before := dispatches.Load()
	for _, macOnly := range []ConsoleRequest{
		{Method: "PATCH", Path: "/api/v1/drafts/" + consoleID, Body: json.RawMessage(`{"action":"reject"}`),
			Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`}},
		{Method: "POST", Path: "/api/v1/uploads", Body: json.RawMessage(`{}`),
			Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey()}},
		{Method: "POST", Path: "/api/v1/imports", Body: json.RawMessage(`{}`),
			Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey()}},
		{Method: "GET", Path: "/api/v1/configuration"},
		{Method: "GET", Path: "/api/v1/providers"},
		{Method: "DELETE", Path: "/api/v1/session"},
	} {
		if _, failure := ParseConsole(macOnly, Remote); failure == nil || failure.Status != 403 {
			t.Fatalf("mac-only %s %s allowed over Remote Console: %+v", macOnly.Method, macOnly.Path, failure)
		}
	}
	if dispatches.Load() != before {
		t.Fatal("denied mac-only route dispatched upstream")
	}
	desktopPatchCall, failure := ParseConsole(ConsoleRequest{
		Method: "PATCH", Path: "/api/v1/drafts/" + consoleID,
		Body:    json.RawMessage(`{"title":"Updated Draft","default_page":"index.html"}`),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": newKey(), "If-Match": `"draft-1"`},
	}, Desktop)
	if failure != nil {
		t.Fatalf("Desktop ParseConsole for PATCH drafts/{id} failed: %+v", failure)
	}
	if _, failure := route.Console(t.Context(), access(Remote, time.Time{}), desktopPatchCall); failure == nil || failure.Status != 403 {
		t.Fatalf("route.Console allowed Remote ingress for patch-drafts-id: %+v", failure)
	}
	if dispatches.Load() != before {
		t.Fatal("Remote route.Console dispatched patch-drafts-id upstream")
	}
}

func TestConsoleDraftOperationOutcomeNotFoundAndRestartUnknown(t *testing.T) {
	missingKey := newKey()
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/drafts/" + consoleID + "/publish":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"code":"SERVICE_RECOVERING","details":{},"message":"busy","retryable":false},"request_id":"upstream"}`)
		case "/api/v1/operations/" + missingKey:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"NOT_FOUND","details":{},"message":"missing","retryable":false},"request_id":"upstream"}`)
		default:
			http.NotFound(w, r)
		}
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	route := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: binding.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
	})
	// Unknown operation key before any attempt (post-restart case) returns 409 OUTCOME_UNKNOWN.
	if _, failure := runConsoleTest(t, route, access(Remote, time.Time{}), ConsoleRequest{
		Method: "GET", Path: "/api/v1/operations/" + newKey(),
	}); failure == nil || failure.Status != 409 || failure.Error.Code != "OUTCOME_UNKNOWN" {
		t.Fatalf("post-restart outcome lookup: %+v", failure)
	}
	// Trigger failed publish to register attempt in router memory, then lookup upstream 404 -> returns 404 NOT_FOUND.
	if _, failure := runConsoleTest(t, route, access(Remote, time.Time{}), ConsoleRequest{
		Method: "POST", Path: "/api/v1/drafts/" + consoleID + "/publish",
		Body:    json.RawMessage(`{}`),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": missingKey, "If-Match": `"draft-1"`},
	}); failure == nil || failure.Status != 503 {
		t.Fatalf("expected 503 from failed publish: %+v", failure)
	}
	if _, failure := runConsoleTest(t, route, access(Remote, time.Time{}), ConsoleRequest{
		Method: "GET", Path: "/api/v1/operations/" + missingKey,
	}); failure == nil || failure.Status != 404 || failure.Error.Code != "NOT_FOUND" {
		t.Fatalf("expected 404 NOT_FOUND pass-through for draft publish outcome: %+v", failure)
	}
}

func TestConsoleProtectedNotePreflightAndIntent(t *testing.T) {
	var reads, writes, resolves atomic.Int32
	var protected, changed atomic.Bool
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/v1/annotations/"+consoleID {
			t.Error("unexpected business path")
			http.NotFound(w, r)
			return
		}
		contextRef := "null"
		if protected.Load() {
			contextRef = `"private"`
		}
		switch r.Method {
		case "GET":
			reads.Add(1)
			if r.Header.Get("Aquarium-Passive-Read") != "1" || r.Header.Get("If-Match") != "" {
				t.Error("Note preflight headers")
			}
			w.Header().Set("ETag", `"note-1"`)
		case "PATCH":
			writes.Add(1)
			if r.Header.Get("Aquarium-Passive-Read") != "" || r.Header.Get("If-Match") != `"note-1"` {
				t.Error("Note PATCH headers")
			}
			if changed.Load() {
				w.WriteHeader(412)
				_, _ = io.WriteString(w, `{"error":{"code":"PRECONDITION_FAILED","details":{},"message":"private","retryable":false},"request_id":"upstream"}`)
				return
			}
		default:
			t.Error("unexpected method")
		}
		fmt.Fprintf(w, `{"data":{"annotation_id":%q,"document_id":%q,"body":"body","body_ref":null,"context_ref":%s,"deleted_at":null,"etag":"\"note-1\"","revision":1},"request_id":"upstream"}`, consoleID, consoleID2, contextRef)
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	route := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolves.Add(1)
		return Target{Registration: binding.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
	})
	current := access(Remote, time.Time{})
	execute := func(key, id, tag, body string) *Failure {
		t.Helper()
		call, failure := ParseConsole(ConsoleRequest{Method: "PATCH", Path: "/api/v1/annotations/" + id,
			Body: json.RawMessage(body), Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": key, "If-Match": tag}}, Remote)
		if failure != nil {
			t.Fatalf("fixture parse: %+v", failure)
		}
		_, failure = route.Console(t.Context(), current, call)
		return failure
	}
	protected.Store(true)
	key := newKey()
	if failure := execute(key, consoleID, `"note-1"`, noteBody); failure == nil || failure.Error.Code != "PROTECTED_NOTE" {
		t.Fatalf("protected edit: %+v", failure)
	}
	for _, drift := range []struct{ id, tag, body string }{
		{consoleID2, `"note-1"`, noteBody},
		{consoleID, `"note-2"`, noteBody},
		{consoleID, `"note-1"`, strings.Replace(noteBody, "updated", "drift", 1)},
	} {
		if failure := execute(key, drift.id, drift.tag, drift.body); failure == nil || failure.Error.Code != "IDEMPOTENCY_CONFLICT" {
			t.Fatalf("intent drift: %+v", failure)
		}
	}
	if resolves.Load() != 1 || reads.Load() != 1 || writes.Load() != 0 {
		t.Fatal("protected or drifted edit dispatched")
	}
	protected.Store(false)
	if failure := execute(newKey(), consoleID, `"stale"`, noteBody); failure == nil || failure.Status != 412 || writes.Load() != 0 {
		t.Fatalf("stale preflight: %+v", failure)
	}
	changed.Store(true)
	if failure := execute(newKey(), consoleID, `"note-1"`, noteBody); failure == nil || failure.Status != 412 || writes.Load() != 1 {
		t.Fatalf("intervening write was not rejected by producer CAS: %+v", failure)
	}
}

func TestConsoleReviewResponseLoss(t *testing.T) {
	for _, tc := range []struct {
		name, reply, original, target, change, want string
	}{
		{name: "5xx", reply: "unavailable", original: "200", target: consoleID},
		{name: "malformed reply", reply: "malformed", original: "200", target: consoleID},
		{name: "wrong outcome target", reply: "unavailable", original: "200", target: consoleID2, want: "invalid_tool_response"},
		{name: "wrong HTTP status", reply: "unavailable", original: "201", target: consoleID, want: "invalid_tool_response"},
		{name: "untyped HTTP status", reply: "unavailable", original: `"200"`, target: consoleID, want: "invalid_tool_response"},
		{name: "changed socket", reply: "unavailable", original: "200", target: consoleID, change: "socket", want: "OUTCOME_UNKNOWN"},
		{name: "changed registration", reply: "unavailable", original: "200", target: consoleID, change: "registration", want: "OUTCOME_UNKNOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := newKey()
			var writes, outcomes atomic.Int32
			handler := func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch req.URL.Path {
				case "/api/v1/versions/" + consoleID + "/review":
					writes.Add(1)
					if req.Header.Get("Idempotency-Key") != key {
						t.Error("wrong native idempotency key")
					}
					if tc.reply == "unavailable" {
						w.WriteHeader(503)
						_, _ = io.WriteString(w, `{"error":{"code":"UNAVAILABLE","details":{},"message":"private","retryable":true},"request_id":"upstream"}`)
					} else {
						_, _ = io.WriteString(w, `{"lost":true}`)
					}
				case "/api/v1/operations/" + key:
					outcomes.Add(1)
					fmt.Fprintf(w, `{"data":{"operation_id":%q,"state":"completed","original_status":%s,"result_metadata":{"version_id":%q,"exists":true,"etag":"\"review-1\"","revision":1,"value":{"state":"reviewing","reviewed_at":null}}},"request_id":"upstream"}`, key, tc.original, tc.target)
				default:
					t.Error("unexpected native path")
					http.NotFound(w, req)
				}
			}
			route, target := consoleTestRouter(t, handler)
			identity := access(Remote, time.Time{})
			review := ConsoleRequest{Method: "PUT", Path: "/api/v1/versions/" + consoleID + "/review",
				Body:    json.RawMessage(`{"action":"start","state":"reviewing"}`),
				Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": key, "If-None-Match": "*"}}
			if _, failure := runConsoleTest(t, route, identity, review); failure == nil || failure.Status < 500 {
				t.Fatalf("first response: %+v", failure)
			}
			switch tc.change {
			case "socket":
				// Keep the registration identity unchanged while using a
				// client bound to another, independently verified socket.
				_, fresh := consoleTestRouter(t, handler)
				target.Service = fresh.Service
			case "registration":
				target.Registration.Locator.Profile = "different"
			}
			outcomeRequest := ConsoleRequest{Method: "GET", Path: "/api/v1/operations/" + key}
			receipt, failure := runConsoleTest(t, route, identity, outcomeRequest)
			if tc.want != "" {
				if failure == nil || failure.Error.Code != tc.want || len(receipt.Data) != 0 ||
					tc.change != "" && outcomes.Load() != 0 {
					t.Fatalf("wrong failure: %+v", failure)
				}
				return
			}
			if failure != nil || receipt.Status != 200 || !strings.Contains(string(receipt.Data), `"original_status":200`) {
				t.Fatalf("recovery receipt: %s, %+v", receipt.Data, failure)
			}
			result, failure := runConsoleTest(t, route, identity, review)
			if failure != nil || result.Status != 200 || !strings.Contains(string(result.Data), `"state":"reviewing"`) ||
				writes.Load() != 1 || outcomes.Load() != 2 {
				t.Fatalf("same-key recovery: %s, %+v writes=%d outcomes=%d", result.Data, failure, writes.Load(), outcomes.Load())
			}
		})
	}
}

func TestConsoleCompletedNoteReplayChecksCurrentVisibility(t *testing.T) {
	key := newKey()
	var reads, writes, outcomes atomic.Int32
	var protected atomic.Bool
	const body = `"prior-visible-note"`
	note := func(contextRef string) string {
		return fmt.Sprintf(`{"annotation_id":%q,"document_id":%q,"body":%s,"body_ref":null,"context_ref":%s,"deleted_at":null,"etag":"\"note-1\"","revision":1}`, consoleID, consoleID2, body, contextRef)
	}
	route, _ := consoleTestRouter(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/operations/" + key:
			outcomes.Add(1)
			fmt.Fprintf(w, `{"data":{"operation_id":%q,"state":"completed","original_status":200,"result_metadata":%s},"request_id":"upstream"}`, key, note("null"))
		case "/api/v1/annotations/" + consoleID:
			contextRef := "null"
			if req.Method == "PATCH" {
				writes.Add(1)
			} else {
				reads.Add(1)
				if protected.Load() {
					contextRef = `"private"`
				}
			}
			w.Header().Set("ETag", `"note-1"`)
			fmt.Fprintf(w, `{"data":%s,"request_id":"upstream"}`, note(contextRef))
		default:
			t.Error("unexpected native path")
			http.NotFound(w, req)
		}
	})
	identity := access(Remote, time.Time{})
	write := ConsoleRequest{Method: "PATCH", Path: "/api/v1/annotations/" + consoleID, Body: json.RawMessage(noteBody),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": key, "If-Match": `"note-1"`}}
	for i := 0; i < 2; i++ {
		if result, failure := runConsoleTest(t, route, identity, write); failure != nil || result.Status != 200 || !strings.Contains(string(result.Data), body) {
			t.Fatalf("visible Note edit/replay: %s, %+v", result.Data, failure)
		}
	}
	protected.Store(true)
	for _, req := range []ConsoleRequest{write, {Method: "GET", Path: "/api/v1/operations/" + key}} {
		if result, failure := runConsoleTest(t, route, identity, req); failure == nil || failure.Error.Code != "PROTECTED_NOTE" || len(result.Data) != 0 {
			t.Fatalf("protected Note replay: %s, %+v", result.Data, failure)
		}
	}
	if writes.Load() != 1 || reads.Load() != 4 || outcomes.Load() != 3 {
		t.Fatalf("wrong live calls: writes=%d reads=%d outcomes=%d", writes.Load(), reads.Load(), outcomes.Load())
	}
}

func TestConsoleNoteRetryAfterNativeNotFound(t *testing.T) {
	key := newKey()
	var writes atomic.Int32
	route, _ := consoleTestRouter(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/versions/" + consoleID:
			fmt.Fprintf(w, `{"data":{"version_id":%q,"document_id":%q},"request_id":"upstream"}`, consoleID, consoleID2)
		case "/api/v1/operations/" + key:
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"error":{"code":"NOT_FOUND","details":{},"message":"missing","retryable":false},"request_id":"upstream"}`)
		case "/api/v1/versions/" + consoleID + "/annotations":
			if req.Method != "POST" || req.Header.Get("Idempotency-Key") != key {
				t.Error("create retry changed the request identity")
			}
			if writes.Add(1) == 1 {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{"error":{"code":"UNAVAILABLE","details":{},"message":"private","retryable":true},"request_id":"upstream"}`)
				return
			}
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"data":{"annotation_id":%q,"document_id":%q,"anchor":{"version_id":%q},"body":"new note","body_ref":null,"context_ref":null,"deleted_at":null,"etag":"\"note-1\"","revision":1},"request_id":"upstream"}`,
				"10000000-0000-0000-0000-000000000004", consoleID2, consoleID)
		default:
			t.Error("unexpected native path")
			http.NotFound(w, req)
		}
	})
	identity := access(Remote, time.Time{})
	write := ConsoleRequest{Method: "POST", Path: "/api/v1/versions/" + consoleID + "/annotations",
		Body:    json.RawMessage(`{"body":"new note","selected_text":null,"context":null,"context_ref":null,"body_ref":null,"page_path":null,"region_id":null,"page_query":"","page_fragment":""}`),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": key}}
	if _, failure := runConsoleTest(t, route, identity, write); failure == nil || failure.Status < 500 {
		t.Fatalf("first write response: %+v", failure)
	}
	read := ConsoleRequest{Method: "GET", Path: "/api/v1/operations/" + key}
	if result, failure := runConsoleTest(t, route, identity, read); failure == nil || failure.Status != 404 ||
		failure.Error.Code != "NOT_FOUND" || len(result.Data) != 0 || writes.Load() != 1 {
		t.Fatalf("absence receipt: %s, %+v writes=%d", result.Data, failure, writes.Load())
	}
	if result, failure := runConsoleTest(t, route, identity, write); failure != nil || result.Status != 201 || writes.Load() != 2 {
		t.Fatalf("explicit retry: %s, %+v writes=%d", result.Data, failure, writes.Load())
	}
}

func TestConsoleReadCompatibility(t *testing.T) {
	var native atomic.Int32
	route, _ := consoleTestRouter(t, func(w http.ResponseWriter, req *http.Request) {
		native.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"error":{"code":"INVALID_REQUEST","details":{"reason":"cursor_mismatch","private":"canary"},"message":"private","retryable":false},"request_id":"upstream"}`)
	})
	for _, tc := range []struct {
		path, code, body string
		status, calls    int
	}{
		{"/projects?cursor=cursor", "CURSOR_MISMATCH", "", 400, 1},
		{"/projects", "INVALID_REQUEST", "", 400, 2},
		{"/versions/" + consoleID + "/metadata?kind=supplied", "METADATA_NOT_SUPPLIED", "", 404, 2},
		{"/versions/" + consoleID + "/page-position?page=index.html", "", `"required_precondition":"if_none_match_star"`, 200, 2},
	} {
		t.Run(tc.path, func(t *testing.T) {
			result, failure := runConsoleTest(t, route, access(Remote, time.Time{}), ConsoleRequest{Method: "GET", Path: "/api/v1" + tc.path})
			if native.Load() != int32(tc.calls) {
				t.Fatalf("unexpected native calls: %d", native.Load())
			}
			if tc.code != "" {
				if failure == nil || failure.Status != tc.status || failure.Error.Code != tc.code || len(result.Data) != 0 {
					t.Fatalf("read failure: %+v", failure)
				}
			} else if failure != nil || result.Status != tc.status || !strings.Contains(string(result.Data), tc.body) {
				t.Fatalf("read result: %s, %+v", result.Data, failure)
			}
		})
	}
}

func TestConsoleAttemptExpiryPrunesRecords(t *testing.T) {
	r := New(nil)
	first, second := consoleKey{"principal", "first"}, consoleKey{"principal", "second"}
	for _, key := range []consoleKey{first, second} {
		attempt, _, _ := r.consoleReserve(key, consoleIntent{})
		attempt.expires = time.Now().Add(-time.Minute)
		close(attempt.ready)
	}
	if r.consoleLookup(first) != nil || r.consoleAttempts[first] != nil {
		t.Fatal("lookup retained an expired attempt")
	}
	if _, _, failure := r.consoleReserve(second, consoleIntent{}); failure == nil || failure.Error.Code != "OUTCOME_UNKNOWN" ||
		len(r.consoleAttempts) != 0 {
		t.Fatal("reserve retained an expired attempt or treated it as a new write")
	}
}

func TestConsoleRemotePublishOutcomeOmitsResultMetadata(t *testing.T) {
	const draftID = "10000000-0000-0000-0000-000000000011"
	const projectID = "10000000-0000-0000-0000-000000000012"
	const docID = "10000000-0000-0000-0000-000000000013"
	const pubVerID = "10000000-0000-0000-0000-000000000014"
	key := newKey()
	var writes, outcomes atomic.Int32
	route, _ := consoleTestRouter(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/drafts/" + draftID + "/publish":
			writes.Add(1)
			w.WriteHeader(503)
			_, _ = io.WriteString(w, `{"error":{"code":"UNAVAILABLE","details":{},"message":"busy","retryable":true},"request_id":"upstream"}`)
		case "/api/v1/operations/" + key:
			outcomes.Add(1)
			fmt.Fprintf(w, `{"data":{"operation_id":%q,"state":"completed","original_status":200,"job_id":null,"result_ref":"/local/secret","result_metadata":{"draft_id":%q,"project_id":%q,"document_id":%q,"base_version_id":null,"published_version_id":%q,"state":"published","revision":2,"etag":"\"draft-2\"","created_at":"2026-12-20T00:00:00Z","updated_at":"2026-12-20T00:01:00Z","candidate_origin":"owner_replacement","title":"Published","default_page":"index.html","failure_reason":"/Users/SECRET","payload_sha256":"%s"}},"request_id":"upstream"}`,
				key, draftID, projectID, docID, pubVerID, strings.Repeat("a", 64))
		default:
			t.Errorf("unexpected native path: %s", req.URL.Path)
			http.NotFound(w, req)
		}
	})
	identity := access(Remote, time.Time{})
	publishReq := ConsoleRequest{
		Method:  "POST",
		Path:    "/api/v1/drafts/" + draftID + "/publish",
		Body:    json.RawMessage(`{}`),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": key, "If-Match": `"draft-1"`},
	}
	if _, failure := runConsoleTest(t, route, identity, publishReq); failure == nil || failure.Status < 500 {
		t.Fatalf("expected 503 failure on first publish, got %+v", failure)
	}
	receipt, failure := runConsoleTest(t, route, identity, ConsoleRequest{Method: "GET", Path: "/api/v1/operations/" + key})
	if failure != nil || receipt.Status != 200 || len(receipt.Header) != 0 {
		t.Fatalf("unexpected operation-outcome receipt: status=%d hdr=%v fail=%+v", receipt.Status, receipt.Header, failure)
	}
	var fields map[string]any
	if err := json.Unmarshal(receipt.Data, &fields); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"operation_id": true, "state": true, "original_status": true, "job_id": true}
	for k := range fields {
		if !allowed[k] {
			t.Fatalf("external operation-outcome returned disallowed field %q in %s", k, receipt.Data)
		}
	}
	receiptText := string(receipt.Data)
	for _, forbidden := range []string{"result_metadata", "result_ref", "published_version_id", pubVerID, "SECRET", "operation_url"} {
		if strings.Contains(receiptText, forbidden) {
			t.Fatalf("external operation-outcome leaked %q in %s", forbidden, receiptText)
		}
	}
	replayed, failure := runConsoleTest(t, route, identity, publishReq)
	if failure != nil || replayed.Status != 200 || writes.Load() != 1 || outcomes.Load() != 2 {
		t.Fatalf("replayed publish failed: status=%d fail=%+v writes=%d outcomes=%d", replayed.Status, failure, writes.Load(), outcomes.Load())
	}
	replayText := string(replayed.Data)
	if !strings.Contains(replayText, `"published_version_id":"`+pubVerID+`"`) {
		t.Fatalf("replayed publish omitted published_version_id: %s", replayText)
	}
	for _, forbidden := range []string{"SECRET", "failure_reason", "payload_sha256"} {
		if strings.Contains(replayText, forbidden) {
			t.Fatalf("replayed publish leaked %q in %s", forbidden, replayText)
		}
	}
}

func TestConsoleLinkedJobsContextRefsAndCancelRecovery(t *testing.T) {
	const draftID = "10000000-0000-0000-0000-000000000021"
	const jobID = "10000000-0000-0000-0000-000000000022"
	key := newKey()
	var cancels, outcomes atomic.Int32
	jobJSON := fmt.Sprintf(`{"job_id":%q,"kind":"generation","state":"running","revision":3,"created_at":"2026-12-20T00:00:00Z","updated_at":"2026-12-20T00:01:00Z","context_refs":["aq:haeryong:draft:%s","aq:haepari:lock-request:SECRET","aq:haepari:grant:SECRET","/Users/SECRET","aq:haeryong:draft:%s"]}`,
		jobID, draftID, draftID)
	route, _ := consoleTestRouter(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/api/v1/jobs":
			fmt.Fprintf(w, `{"data":{"items":[%s],"next_cursor":null},"request_id":"upstream"}`, jobJSON)
		case "/api/v1/jobs/" + jobID + "/cancel":
			cancels.Add(1)
			w.WriteHeader(503)
			_, _ = io.WriteString(w, `{"error":{"code":"UNAVAILABLE","details":{},"message":"busy","retryable":true},"request_id":"upstream"}`)
		case "/api/v1/operations/" + key:
			outcomes.Add(1)
			fmt.Fprintf(w, `{"data":{"operation_id":%q,"state":"completed","original_status":200,"result_metadata":%s},"request_id":"upstream"}`, key, jobJSON)
		default:
			t.Errorf("unexpected native path: %s", req.URL.Path)
			http.NotFound(w, req)
		}
	})
	identity := access(Remote, time.Time{})
	jobsRes, failure := runConsoleTest(t, route, identity, ConsoleRequest{
		Method: "GET",
		Path:   "/api/v1/jobs?context_ref=aq:haeryong:draft:" + draftID,
	})
	if failure != nil || jobsRes.Status != 200 {
		t.Fatalf("GET /jobs failed: status=%d fail=%+v", jobsRes.Status, failure)
	}
	wantRef := `"context_refs":["aq:haeryong:draft:` + draftID + `"]`
	if !strings.Contains(string(jobsRes.Data), wantRef) {
		t.Fatalf("GET /jobs omitted filtered context_refs %s in %s", wantRef, jobsRes.Data)
	}
	for _, forbidden := range []string{"aq:haepari", "lock-request", "grant", "SECRET"} {
		if strings.Contains(string(jobsRes.Data), forbidden) {
			t.Fatalf("GET /jobs leaked %q in %s", forbidden, jobsRes.Data)
		}
	}

	cancelReq := ConsoleRequest{
		Method:  "POST",
		Path:    "/api/v1/jobs/" + jobID + "/cancel",
		Body:    json.RawMessage(`{}`),
		Headers: map[string]string{"Content-Type": "application/json", "Idempotency-Key": key},
	}
	if _, failure := runConsoleTest(t, route, identity, cancelReq); failure == nil || failure.Status < 500 {
		t.Fatalf("expected 503 on initial cancel, got %+v", failure)
	}
	replayed, failure := runConsoleTest(t, route, identity, cancelReq)
	if failure != nil || replayed.Status != 200 || cancels.Load() != 1 || outcomes.Load() != 1 {
		t.Fatalf("replayed cancel failed: status=%d fail=%+v cancels=%d outcomes=%d", replayed.Status, failure, cancels.Load(), outcomes.Load())
	}
	if !strings.Contains(string(replayed.Data), wantRef) {
		t.Fatalf("replayed cancel omitted filtered context_refs %s in %s", wantRef, replayed.Data)
	}
	for _, forbidden := range []string{"aq:haepari", "lock-request", "grant", "SECRET"} {
		if strings.Contains(string(replayed.Data), forbidden) {
			t.Fatalf("replayed cancel leaked %q in %s", forbidden, replayed.Data)
		}
	}

	if _, badQuery := ParseConsole(ConsoleRequest{Method: "GET", Path: "/api/v1/jobs?context_ref=aq:haepari:lock-request:SECRET"}, identity.Ingress); badQuery == nil {
		t.Fatal("expected private context_ref query parameter to be rejected")
	}
}

func consoleTestRouter(t *testing.T, handler http.HandlerFunc) (*Router, *Target) {
	t.Helper()
	binding := haeryongRouterFixture(t, handler)
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	target := Target{Registration: binding.Tool, Service: client, Policies: HaeryongLibraryPolicies()}
	return New(func(context.Context, domain.ToolID, string, bool) (Target, error) { return target, nil }), &target
}

func runConsoleTest(t *testing.T, route *Router, identity Access, request ConsoleRequest) (Result, *Failure) {
	t.Helper()
	call, failure := ParseConsole(request, identity.Ingress)
	if failure != nil {
		t.Fatalf("test request: %+v", failure)
	}
	return route.Console(t.Context(), identity, call)
}
