package router

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestLibraryPanelFinalHandoffReturnsConfirmationToPending(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		code   string
		status int
	}{
		{"expired", "STEP_UP_REQUIRED", 403},
		{"expired while waiting", "STEP_UP_REQUIRED", 403},
		{"revoked", "UNAUTHENTICATED", 401},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var deletes, requests, resolves atomic.Int32
			tag := `"note-etag"`
			conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
				requests.Add(1)
				noteID, docID := consoleID, consoleID2
				anchor := map[string]any{"version_id": consoleID, "page_path": nil, "region_id": nil, "page_query": "", "page_fragment": ""}
				note := map[string]any{"annotation_id": noteID, "document_id": docID, "anchor": anchor, "original_anchor": anchor,
					"body": "note", "body_ref": nil, "selected_text": nil, "context_ref": nil, "deleted_at": nil,
					"created_at": "2026-12-01T00:00:00Z", "updated_at": "2026-12-01T00:00:00Z", "revision": 1,
					"etag": tag, "history_url": "/ignored", "resolution": map[string]any{"status": "resolved", "reason": nil},
					"action": "create", "actor_session": consoleID}
				w.Header().Set("Content-Type", "application/json")
				if req.Method == http.MethodDelete {
					deletes.Add(1)
					raw, _ := io.ReadAll(req.Body)
					if len(raw) != 0 || req.Header.Get("Content-Type") != "" || req.Header.Get("If-Match") != tag ||
						req.Header.Get("Aquarium-Auth-Strength") != "step-up" || req.Header.Get("Aquarium-Step-Up-At") == "" {
						t.Error("delete used incorrect body, validator, or grant")
					}
					note["operation_id"] = req.Header.Get("Idempotency-Key")
					note["action"], note["body"], note["deleted_at"], note["revision"] = "delete", nil, "2026-12-01T00:00:00Z", 2
				}
				w.Header().Set("ETag", tag)
				_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "k2", "data": note})
			})
			client, err := serviceclient.Connect(t.Context(), conn)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			router := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
				resolves.Add(1)
				return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
			})
			identity := Identity{PrincipalRef: testPrincipal, SubjectID: "fixture", StepUpAt: time.Now()}
			access := Access{Ingress: Remote, ShellOrigin: "https://tailnet.test",
				Current: func(context.Context) (Identity, error) { return identity, nil }}
			preview, failure := router.LibraryPanel(t.Context(), access, "NoteDeletePreview", LibraryPanelRequest{Annotation: consoleID}, false, false)
			if failure != nil {
				t.Fatalf("preview: %+v", failure)
			}
			var view struct {
				Reference string `json:"reference"`
			}
			if err := json.Unmarshal(preview.Data, &view); err != nil || view.Reference == "" {
				t.Fatalf("no ref: %v %s", err, preview.Data)
			}
			input := LibraryPanelRequest{Reference: view.Reference, Confirmed: new(true)}
			access.Handoff = func(_ context.Context, receive func(Identity)) error {
				if scenario.name == "revoked" {
					return errors.New("session revoked")
				}
				fresh := identity
				if scenario.name == "expired while waiting" {
					var valid atomic.Bool
					valid.Store(true)
					checked := make(chan struct{}, 1)
					fresh.StepUpValid = func() bool {
						active := valid.Load()
						if active {
							checked <- struct{}{}
						}
						return active
					}
					router.mu.Lock()
					finished := make(chan struct{})
					go func() {
						defer close(finished)
						receive(fresh)
					}()
					select {
					case <-checked:
					case <-time.After(2 * time.Second):
						t.Error("handoff did not check the grant before waiting")
					}
					valid.Store(false)
					router.mu.Unlock()
					<-finished
					return nil
				}
				fresh.StepUpAt = time.Time{}
				receive(fresh)
				return nil
			}
			_, failure = router.LibraryPanel(t.Context(), access, "DeleteNote", input, false, false)
			if failure == nil || failure.Status != scenario.status || failure.Error.Code != scenario.code ||
				requests.Load() != 1 || deletes.Load() != 0 || resolves.Load() != 1 {
				t.Fatalf("final guard dispatched or returned incorrect failure: %+v", failure)
			}
			access.Handoff = func(_ context.Context, receive func(Identity)) error { receive(identity); return nil }
			_, failure = router.LibraryPanel(t.Context(), access, "DeleteNote", input, false, false)
			if failure != nil || deletes.Load() != 1 || requests.Load() != 2 || resolves.Load() != 1 {
				t.Fatalf("pending ref failed after fresh grant: %+v", failure)
			}
			if _, failure := router.LibraryPanel(t.Context(), access, "DeleteNote", input, false, false); failure == nil || deletes.Load() != 1 {
				t.Fatal("consumed ref replayed a deletion")
			}
		})
	}
}

func TestLibraryPanelRejectsConfigurationIngressBeforeResolve(t *testing.T) {
	router := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		t.Fatal("non-Desktop config reached K2 resolver")
		return Target{}, nil
	})
	for _, source := range []Ingress{Local, DesktopLibrary, Remote} {
		for _, action := range []string{"GetConfiguration", "ConfigurationPlan", "ConfigurationCommit", "GetConfigurationOutcome"} {
			if _, failure := router.LibraryPanel(t.Context(), access(source, time.Now()), action, LibraryPanelRequest{}, false, false); failure == nil || failure.Status != 403 {
				t.Fatalf("%s %s: %+v", source, action, failure)
			}
		}
	}
}

func TestHaeryongAdminConfigAuthorizerRequiresDesktop(t *testing.T) {
	call := invocation{
		purpose: invoke,
		target:  Target{Registration: domain.ToolRegistration{ID: domain.ToolHaeryong}},
		access:  Access{Ingress: Local},
	}
	op := contracts.Operation{Class: "admin_config"}
	identity := Identity{StepUpAt: time.Now()}
	if failure := call.authorize(op, identity, true); failure == nil || failure.Status != http.StatusForbidden {
		t.Fatalf("Haeryong loopback admin authorization: %+v", failure)
	}
	call.access.Ingress = Desktop
	if failure := call.authorize(op, identity, true); failure != nil {
		t.Fatalf("Haeryong Desktop admin authorization: %+v", failure)
	}
}

func TestLibraryPanelConfigurationPreviewKeyAndNaturalCommit(t *testing.T) {
	var previews, commits atomic.Int32
	keys := make(chan string, 2)
	conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		key := req.Header.Get("Idempotency-Key")
		if req.Header.Get("Aquarium-Auth-Strength") != "step-up" {
			t.Error("configuration call missing step-up")
		}
		exposure := map[string]any{
			"management_origin":         "https://mgmt.fixture.ts.net:24445",
			"configured_local_endpoint": "http://127.0.0.1:23481",
			"local_forwarding_endpoint": "http://127.0.0.1:23482",
		}
		shellOrigins := []any{map[string]any{
			"origin": "https://shell.fixture.ts.net:24443", "scope": "remote",
			"reader_route_template": contracts.LibraryLogicalPrefix + "{document_id}/{version_id}",
		}}
		impact := map[string]any{
			"requires_confirmation": true,
			"exposure":              map[string]any{"before": exposure, "after": exposure},
			"shell_origins":         map[string]any{"before": shellOrigins, "after": shellOrigins},
		}
		var data map[string]any
		switch req.Method + " " + req.URL.Path {
		case "POST /api/v1/configuration/plans":
			previews.Add(1)
			if !keyPattern.MatchString(key) {
				t.Error("configuration preview missing a valid idempotency key")
			}
			keys <- key
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Errorf("preview request: %v", err)
			}
			data = map[string]any{"plan_id": consoleID, "base_config_revision": 1,
				"scope": body["scope"], "normalized_changes": body["changes"], "impact": impact,
				"expires_at": time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)}
		case "POST /api/v1/configuration/plans/" + consoleID + "/commit":
			commits.Add(1)
			if len(req.Header.Values("Idempotency-Key")) != 0 {
				t.Error("natural configuration commit sent an idempotency key")
			}
			data = map[string]any{"plan_id": consoleID, "config_revision": 2, "impact": impact}
		default:
			t.Errorf("unexpected configuration call %s %s", req.Method, req.URL.Path)
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "k2", "data": data})
	})
	client, err := serviceclient.Connect(t.Context(), conn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
	})
	desktop := access(Desktop, time.Now())
	input := LibraryPanelRequest{Confirmed: new(false), ConfigRevision: 1, Retention: PanelRetention{
		Trash: "indefinite", Backups: "indefinite", CompletedJobs: "indefinite", Diagnostics: "indefinite", AutoPurge: new(false),
	}}
	var view struct {
		Reference string `json:"reference"`
		Impact    string `json:"impact_json"`
	}
	for range 2 {
		result, failure := routes.LibraryPanel(t.Context(), desktop, "ConfigurationPlan", input, false, false)
		if failure != nil || json.Unmarshal(result.Data, &view) != nil || view.Reference == "" ||
			!strings.Contains(view.Impact, "https://shell.fixture.ts.net:24443") ||
			!strings.Contains(view.Impact, "https://mgmt.fixture.ts.net:24445") {
			t.Fatalf("configuration preview: %s, %+v", result.Data, failure)
		}
	}
	if previews.Load() != 2 || (<-keys) == (<-keys) {
		t.Fatal("configuration preview did not use fresh keys")
	}
	result, failure := routes.LibraryPanel(t.Context(), desktop, "ConfigurationCommit",
		LibraryPanelRequest{Reference: view.Reference, Confirmed: new(true)}, false, false)
	if failure != nil || result.Status != http.StatusOK || commits.Load() != 1 {
		t.Fatalf("configuration commit: %s, %+v", result.Data, failure)
	}
}

func TestConfigurationImpactRejectsPrivatePathsAndUnscopedURLs(t *testing.T) {
	for _, tc := range []struct{ path, value string }{
		{"/exposure/before/management_origin", "http://mgmt.fixture.ts.net:24445"},
		{"/exposure/before/management_origin", "https://user:secret@mgmt.fixture.ts.net"},
		{"/exposure/before/management_origin", "https://mgmt.fixture.ts.net/var/private"},
		{"/exposure/after/management_origin", "https://mgmt.fixture.ts.net?token=private"},
		{"/exposure/after/management_origin", "https://mgmt.fixture.ts.net?"},
		{"/exposure/after/configured_local_endpoint", "http://fixture.ts.net:23481"},
		{"/exposure/after/local_forwarding_endpoint", "http://127.0.0.1:23482/var/private"},
		{"/shell_origins/after/origin", "https://fixture.ts.net?"},
		{"/shell_origins/after/reader_route_template", "/var/private"},
		{"/exposure/before/external_base_url", "https://fixture.ts.net"},
		{"/exposure/before/allowed_origins", "https://fixture.ts.net"},
		{"/exposure/before/shell_origins/origin", "https://fixture.ts.net"},
		{"/exposure/before/shell_origins/reader_route_template", contracts.LibraryLogicalPrefix + "{document_id}/{version_id}"},
		{"/other/configured_local_endpoint", "http://127.0.0.1:23481"},
		{"/other/local_forwarding_endpoint", "http://127.0.0.1:23482"},
		{"/private_source", "/var/private"},
	} {
		if safeConfigurationImpact(tc.value, tc.path) {
			t.Errorf("accepted %q at %s", tc.value, tc.path)
		}
	}
}

func TestLibraryPanelPurgeUsesTrashRevision(t *testing.T) {
	for _, tc := range []struct {
		name   string
		pages  int32
		status int
		code   string
	}{
		{"target on second page", 2, 200, ""},
		{"target absent", 1, 404, "NOT_FOUND"},
		{"invalid target revision", 1, 502, "invalid_tool_response"},
		{"cursor repeats", 2, 502, "invalid_tool_response"},
		{"page limit", maxPurgeLookupPages, 503, "UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pages, detailReads, plans atomic.Int32
			conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
				write := func(status int, payload map[string]any) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(status)
					_ = json.NewEncoder(w).Encode(payload)
				}
				switch req.Method + " " + req.URL.Path {
				case "GET /api/v1/documents/" + consoleID:
					detailReads.Add(1)
					write(http.StatusNotFound, map[string]any{"request_id": "k2", "error": map[string]any{
						"code": "NOT_FOUND", "message": "document is in trash", "retryable": false, "details": map[string]any{},
					}})
				case "GET /api/v1/trash":
					page := pages.Add(1)
					cursor := req.URL.Query().Get("cursor")
					expectedCursor := ""
					if page > 1 {
						expectedCursor = strconv.Itoa(int(page - 1))
					}
					if cursor != expectedCursor || req.URL.Query().Get("limit") != "50" {
						t.Errorf("incorrect trash pagination: %s", req.URL.RawQuery)
					}
					row := map[string]any{
						"document_id": consoleID2, "project_id": consoleID2, "title": "trashed document", "latest_version_id": nil,
						"revision": 7, "lifecycle": "trash", "previous_lifecycle": "active", "trashed_at": "2026-12-01T00:00:00Z", "purge_eligible_at": nil,
					}
					var next any
					switch tc.name {
					case "target on second page":
						if page == 1 {
							next = "1"
						} else {
							row["document_id"] = consoleID
						}
					case "invalid target revision":
						row["document_id"], row["revision"] = consoleID, 0
					case "cursor repeats":
						next = "1"
					case "page limit":
						next = strconv.Itoa(int(page))
					}
					write(http.StatusOK, map[string]any{"request_id": "k2", "data": map[string]any{"items": []any{row}, "next_cursor": next}})
				case "POST /api/v1/documents/" + consoleID + "/lifecycle-plans":
					plans.Add(1)
					var body struct {
						Operation string `json:"operation"`
						Revision  int    `json:"expected_revision"`
					}
					if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.Operation != "purge" || body.Revision != 7 {
						t.Errorf("purge plan didn't use the trash row revision: %+v, %v", body, err)
					}
					plan := map[string]any{
						"plan_id": consoleID2, "document_id": consoleID, "operation": "purge", "state": "open",
						"from_lifecycle": "trash", "to_lifecycle": "purged", "expected_revision": 7, "config_revision": 1,
						"expires_at": time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano),
						"impact":     map[string]int{"version": 1}, "result": nil, "items": []any{}, "next_cursor": nil,
					}
					write(http.StatusCreated, map[string]any{"request_id": "k2", "data": plan})
				default:
					t.Errorf("unexpected K2 call %s %s", req.Method, req.URL.Path)
					http.NotFound(w, req)
				}
			}, "features.lifecycle", "features.purge")
			client, err := serviceclient.Connect(t.Context(), conn)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
				return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
			})
			result, failure := routes.LibraryPanel(t.Context(), access(Remote, time.Now()), "LifecyclePlan",
				LibraryPanelRequest{Document: consoleID, Operation: "purge"}, false, false)
			if tc.status == 200 {
				if failure != nil || result.Status != tc.status || plans.Load() != 1 {
					t.Fatalf("purge preview failed: status=%d failure=%+v plans=%d", result.Status, failure, plans.Load())
				}
			} else if failure == nil || failure.Status != tc.status || failure.Error.Code != tc.code || plans.Load() != 0 {
				t.Fatalf("unexpected purge preview outcome: failure=%+v plans=%d", failure, plans.Load())
			}
			if detailReads.Load() != 0 || pages.Load() != tc.pages {
				t.Fatalf("purge reads: detail=%d trash pages=%d", detailReads.Load(), pages.Load())
			}
		})
	}
}

func TestLibraryPanelPurgeOutcomeAcceptsUnscheduledRetry(t *testing.T) {
	const jobID = "10000000-0000-0000-0000-000000000003"
	const privatePath = "/Users/private-k2-job/path"
	for _, tc := range []struct {
		name   string
		status int
	}{
		{"empty retry sentinel", http.StatusOK},
		{"protected GC", http.StatusOK},
		{"queued without progress", http.StatusOK},
		{"early running without progress", http.StatusOK},
		{"nonempty host path", http.StatusBadGateway},
		{"extra progress property", http.StatusBadGateway},
		{"missing job id", http.StatusBadGateway},
		{"wrong job kind", http.StatusBadGateway},
		{"missing job scope", http.StatusBadGateway},
		{"wrong scope plan", http.StatusBadGateway},
		{"wrong result plan", http.StatusBadGateway},
		{"missing terminal result", http.StatusBadGateway},
		{"explicit null result", http.StatusBadGateway},
		{"non-object result", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
				var data map[string]any
				switch req.Method + " " + req.URL.Path {
				case "GET /api/v1/operations/" + consoleID:
					data = map[string]any{"operation_id": consoleID, "original_status": 202, "state": "completed",
						"job_id": nil, "result_ref": nil, "result_metadata": map[string]any{
							"operation_id": consoleID, "plan_id": consoleID, "document_id": consoleID2,
							"lifecycle": "purged", "previous_lifecycle": nil, "trashed_at": nil,
							"revision": 4, "changed": true, "job_id": jobID, "job_url": "/api/v1/jobs/" + jobID,
						}}
					if tc.name == "missing job id" {
						receipt := data["result_metadata"].(map[string]any)
						receipt["job_id"], receipt["job_url"] = nil, nil
					}
				case "GET /api/v1/jobs/" + jobID:
					progress := map[string]any{"purge_plan_id": consoleID, "stage": "personal",
						"reason": "", "remaining": 0, "metadata_removed": false, "next_retry_at": ""}
					data = map[string]any{"job_id": jobID, "state": "running", "kind": "lifecycle", "cancel_requested": false,
						"result": progress, "scope": map[string]any{"purge_plan_id": consoleID, "private_path": privatePath}}
					switch tc.name {
					case "protected GC":
						data["state"] = "paused"
						progress["stage"], progress["reason"], progress["metadata_removed"] = "gc", "protected", true
					case "queued without progress":
						data["state"] = "queued"
						delete(data, "result")
					case "early running without progress":
						delete(data, "result")
					case "nonempty host path":
						progress["next_retry_at"] = privatePath
					case "extra progress property":
						progress["path"] = privatePath
					case "missing job id":
						t.Error("purge without a job id reached Job lookup")
					case "wrong job kind":
						data["kind"] = "import"
					case "missing job scope":
						delete(data, "scope")
					case "wrong scope plan":
						data["scope"] = map[string]any{"purge_plan_id": consoleID2}
					case "wrong result plan":
						progress["purge_plan_id"] = consoleID2
					case "missing terminal result":
						data["state"] = "completed"
						delete(data, "result")
					case "explicit null result":
						data["result"] = nil
					case "non-object result":
						data["result"] = []any{}
					}
				default:
					t.Errorf("unexpected K2 call %s %s", req.Method, req.URL.Path)
					http.NotFound(w, req)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "k2", "data": data})
			})
			client, err := serviceclient.Connect(t.Context(), conn)
			if err != nil {
				t.Fatal(err)
			}
			defer client.CloseIdleConnections()
			routes := New(nil)
			access := access(Remote, time.Time{})
			ref := newKey()
			knownJob := jobID
			if tc.name == "missing job id" {
				knownJob = ""
			}
			routes.confirmations[ref] = confirmation{client: client, principal: testPrincipal, ingress: access.Ingress,
				origin: access.ShellOrigin, expires: time.Now().Add(time.Minute), panel: &panelConfirmation{
					action: "LifecycleCommit", operation: "purge", producerID: consoleID, documentID: consoleID2,
					dispatched: true, jobID: knownJob, binding: client.BindingIdentity(),
					target: Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()},
				}}
			result, failure := routes.LibraryPanel(t.Context(), access, "GetMutationOutcome", LibraryPanelRequest{Reference: ref}, false, false)
			if tc.status != http.StatusOK {
				if failure == nil || failure.Status != tc.status || failure.Error.Code != "invalid_tool_response" || result.Data != nil {
					t.Fatalf("unsafe progress passed: result=%+v failure=%+v", result, failure)
				}
				return
			}
			if tc.name == "queued without progress" || tc.name == "early running without progress" {
				if failure != nil || result.Status != tc.status || string(result.Data) != `{"state":"pending"}` {
					t.Fatalf("early outcome exposed unvalidated progress: %s failure=%+v", result.Data, failure)
				}
				return
			}
			var reply struct {
				OriginalStatus int `json:"original_status"`
				Job            struct {
					ID     string `json:"job_id"`
					State  string `json:"state"`
					Result struct {
						NextRetryAt     *string `json:"next_retry_at"`
						Stage           string  `json:"stage"`
						Reason          string  `json:"reason"`
						MetadataRemoved bool    `json:"metadata_removed"`
					} `json:"result"`
				} `json:"job"`
			}
			if failure != nil || result.Status != tc.status || json.Unmarshal(result.Data, &reply) != nil ||
				reply.OriginalStatus != 202 || reply.Job.ID != jobID ||
				reply.Job.Result.NextRetryAt == nil || *reply.Job.Result.NextRetryAt != "" ||
				strings.Contains(string(result.Data), privatePath) || strings.Contains(string(result.Data), "job_url") {
				t.Fatalf("unexpected purge outcome: %s failure=%+v", result.Data, failure)
			}
			if tc.name == "protected GC" {
				if reply.Job.State != "paused" || reply.Job.Result.Stage != "gc" ||
					reply.Job.Result.Reason != "protected" || !reply.Job.Result.MetadataRemoved {
					t.Fatalf("protected purge progress was lost: %s", result.Data)
				}
			} else if reply.Job.State != "running" {
				t.Fatalf("running purge progress was lost: %s", result.Data)
			}
		})
	}
}

func TestLifecyclePanelViewAcceptsCompositeUUIDAndDecimalIDs(t *testing.T) {
	saved := &panelConfirmation{
		action:     "LifecycleCommit",
		operation:  "trash",
		producerID: consoleID,
		documentID: consoleID2,
		revision:   json.Number("2"),
		configRev:  json.Number("3"),
	}
	mkPlan := func(items []map[string]any) panelNative {
		doc := map[string]any{
			"plan_id":           consoleID,
			"document_id":       consoleID2,
			"operation":         "trash",
			"state":             "open",
			"from_lifecycle":    "active",
			"to_lifecycle":      "trash",
			"expected_revision": json.Number("2"),
			"config_revision":   json.Number("3"),
			"expires_at":        time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano),
			"impact":            map[string]any{"reading_position": json.Number("1"), "review": json.Number("1"), "revisit": json.Number("1")},
			"items":             items,
			"next_cursor":       nil,
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var parsed map[string]any
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.UseNumber()
		if err := dec.Decode(&parsed); err != nil {
			t.Fatal(err)
		}
		return panelNative{data: parsed, raw: raw}
	}

	validItems := []map[string]any{
		{"kind": "annotation", "id": consoleID, "revision": json.Number("1")},
		{"kind": "annotation_history", "id": consoleID + "/1", "revision": json.Number("1")},
		{"kind": "reading_position", "id": consoleID + "/" + consoleID2, "revision": json.Number("1")},
		{"kind": "review", "id": consoleID + "/" + consoleID2, "revision": json.Number("1")},
		{"kind": "revisit", "id": consoleID + "/" + consoleID2, "revision": json.Number("1")},
		{"kind": "reader_preference", "id": consoleID + "/" + consoleID2, "revision": json.Number("1")},
		{"kind": "page_position", "id": consoleID + "/" + consoleID2 + "/index.html", "revision": json.Number("1")},
		{"kind": "page_position", "id": consoleID + "/" + consoleID2 + "/chapters/intro.html", "revision": json.Number("1")},
		{"kind": "page_position", "id": consoleID + "/" + consoleID2 + "/part-1/intro.html", "revision": json.Number("1")},
		{"kind": "incoming", "id": consoleID + "/context-1", "revision": json.Number("1")},
	}
	view, _, ok := lifecyclePanelView(mkPlan(validItems), saved)
	if !ok || len(view["items"].([]map[string]any)) != len(validItems) {
		t.Fatalf("expected kind-specific lifecycle item IDs to pass, got ok=%v view=%+v", ok, view)
	}

	for _, tc := range []struct {
		kind string
		id   string
	}{
		{"reading_position", consoleID + "/../etc/passwd"},
		{"reading_position", consoleID + "/" + consoleID2 + "/extra"},
		{"reading_position", consoleID + "/not-a-uuid-or-digits"},
		{"reading_position", "/Users/private/secret"},
		{"page_position", consoleID + "/" + consoleID2 + "/../etc/passwd"},
		{"page_position", consoleID + "/" + consoleID2 + "/chapters//intro.html"},
		{"page_position", consoleID + "/" + consoleID2 + "/"},
		{"page_position", consoleID + "/not-a-uuid/index.html"},
		{"page_position", consoleID + "/" + consoleID2 + "/bad\x00page.html"},
		{"page_position", consoleID + "/" + consoleID2 + "/a\\b.html"},
		{"incoming", "not-a-uuid/context-1"},
		{"incoming", consoleID + "/a/b"},
		{"incoming", consoleID + "/.."},
		{"annotation_history", consoleID + "/" + consoleID2},
		{"annotation_history", consoleID + "/abc"},
		{"annotation", consoleID + "/1"},
		{"annotation", consoleID + "/" + consoleID2},
	} {
		if _, _, ok := lifecyclePanelView(mkPlan([]map[string]any{
			{"kind": tc.kind, "id": tc.id, "revision": json.Number("1")},
		}), saved); ok {
			t.Fatalf("unsafe lifecycle item (kind=%q id=%q) unexpectedly accepted", tc.kind, tc.id)
		}
	}
}
