package router

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestLibraryManagerRemoteFailsClosedZeroUpstreamCalls(t *testing.T) {
	var resolves atomic.Int32
	routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolves.Add(1)
		t.Fatal("remote LibraryManager request must never resolve upstream")
		return Target{}, nil
	})
	for _, ing := range []Ingress{Remote, DesktopLibrary} {
		for action := range managerOperations {
			_, failure := routes.LibraryManager(t.Context(), access(ing, time.Now()), action, LibraryManagerRequest{})
			if failure == nil || failure.Status != http.StatusForbidden {
				t.Fatalf("ingress=%s action=%s expected 403, got %+v", ing, action, failure)
			}
		}
	}
	if resolves.Load() != 0 {
		t.Fatalf("expected 0 upstream resolves on remote ingress, got %d", resolves.Load())
	}
}

func TestLibraryManagerMCPToolNeverRoutable(t *testing.T) {
	var upstream atomic.Int32
	conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		upstream.Add(1)
		http.NotFound(w, req)
	})
	client, err := serviceclient.Connect(t.Context(), conn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
	})
	for _, ing := range []Ingress{Desktop, Local, Remote} {
		if _, failure := routes.LibraryManager(t.Context(), access(ing, time.Now()), "post-local-v1-manager-mcp-tool", LibraryManagerRequest{}); failure == nil || failure.Status != http.StatusForbidden {
			t.Fatalf("LibraryManager mcp-tool ingress=%s: %+v", ing, failure)
		}
		if _, failure := routes.Invoke(t.Context(), access(ing, time.Now()), Input{
			Request: Request{Tool: domain.ToolHaeryong, Operation: "post-local-v1-manager-mcp-tool"},
		}); failure == nil || failure.Status != http.StatusForbidden {
			t.Fatalf("Invoke mcp-tool ingress=%s: %+v", ing, failure)
		}
	}
	if upstream.Load() != 0 {
		t.Fatalf("mcp-tool reached upstream %d times", upstream.Load())
	}
}

func TestLibraryManagerLocalAndDesktopReadsAndMutations(t *testing.T) {
	const projID = "10000000-0000-0000-0000-000000000001"
	const jobID = "10000000-0000-0000-0000-000000000002"
	const propID = "10000000-0000-0000-0000-000000000003"
	const noteID = "10000000-0000-0000-0000-000000000004"
	const draftID = "10000000-0000-0000-0000-000000000005"
	const verID = "10000000-0000-0000-0000-000000000006"
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	var approveCalls, deleteCalls, admitCalls atomic.Int32
	conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Aquarium-Origin") != "local" {
			t.Errorf("expected Aquarium-Origin=local, got %q", req.Header.Get("Aquarium-Origin"))
		}
		w.Header().Set("Content-Type", "application/json")
		write := func(status int, data any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "k8", "data": data})
		}
		switch req.Method + " " + req.URL.Path {
		case "GET /api/v1/manager/providers":
			write(200, map[string]any{
				"ai_enabled": true, "config_revision": 2, "dolgorae_configured": true, "dolgorae_ready": true,
				"defaults": map[string]string{"judgment": "codex", "manager": "codex", "workspace_writing": "codex"},
				"items": []any{map[string]any{
					"provider_id": "codex", "driver_id": "codex-app", "transport_id": "dolgorae",
					"minimum_version": "0.1.0", "enabled": true, "state": "ready",
					"authentication_mode": "oauth", "approvals": []string{"read_scope"},
				}},
			})
		case "GET /api/v1/manager/personas":
			write(200, map[string]any{
				"config_revision": 2, "default_persona_id": "archivist",
				"items":          map[string]any{"archivist": map[string]any{"name": "Archivist", "instructions": "Be concise."}},
				"projects":       map[string]any{projID: map[string]any{"persona_ids": []string{"archivist"}, "default_persona_id": "archivist"}},
				"role_contracts": []any{map[string]any{"session_kind": "manager", "sha256": sha, "byte_size": 120}},
			})
		case "GET /api/v1/manager/runs":
			write(200, map[string]any{"items": []any{map[string]any{
				"job_id": jobID, "scope_kind": "project", "project_ids": []string{projID},
				"provider_id": "codex", "web_search": false, "state": "completed",
				"attempt_ids": []string{"att-1"}, "gates_passed": true,
				"created_at": "2026-12-25T10:00:00Z", "updated_at": "2026-12-25T10:01:00Z",
			}}, "next_cursor": nil})
		case "GET /api/v1/manager/attempts/att-1/audit":
			write(200, map[string]any{
				"attempt_id": "att-1", "job_id": jobID, "provider_id": "codex", "state": "completed",
				"active_approvals": []string{"read_scope"},
				"dolgorae": map[string]any{
					"transport_id": "dolgorae", "driver_id": "codex-app", "session_kind": "manager",
					"daemon_binary": map[string]any{"path": "/Users/secret/dolgorae", "sha256": sha, "version": "0.1.5", "qualified": true},
					"driver_binary": map[string]any{"path": "/Users/secret/codex", "sha256": sha, "version": "1.0.0", "qualified": true},
					"gates_passed":  true, "gates": []any{map[string]any{"gate": "read_scope", "outcome": "approved_unverified", "evidence": "unverified"}},
				},
			})
		case "POST /api/v1/manager/runs":
			admitCalls.Add(1)
			if !keyPattern.MatchString(req.Header.Get("Idempotency-Key")) {
				t.Errorf("admit run missing Idempotency-Key")
			}
			// Real Haeryong 090b78e returns HTTP 202 with {origin, config_revision, jobs}.
			write(202, map[string]any{
				"origin": "manual", "config_revision": 2,
				"jobs": []any{map[string]any{
					"job_id": jobID, "scope_kind": "library", "project_ids": []string{},
					"web_search": false, "state": "queued", "coalesced": false, "scope_hash": sha,
				}},
			})
		case "GET /api/v1/manager/proposals":
			write(200, map[string]any{"items": []any{}, "next_cursor": nil})
		case "GET /api/v1/manager/proposals/" + propID:
			w.Header().Set("ETag", `"prop-1"`)
			write(200, map[string]any{
				"finding_id": propID, "job_id": jobID, "kind": "new_version_proposal", "status": "proposed",
				"approval_required": true, "rationale": "Fix typo", "project_id": projID,
				"document_id": nil, "version_id": nil, "revision": 1, "etag": `"prop-1"`,
				"created_at": "2026-12-25T10:00:00Z", "updated_at": "2026-12-25T10:00:00Z",
			})
		case "POST /api/v1/manager/proposals/" + propID + "/approve":
			approveCalls.Add(1)
			if req.Header.Get("Aquarium-Auth-Strength") != "step-up" || req.Header.Get("If-Match") != `"prop-1"` ||
				!keyPattern.MatchString(req.Header.Get("Idempotency-Key")) {
				t.Errorf("approve missing step-up, If-Match, or Idempotency-Key: %+v", req.Header)
			}
			write(200, map[string]any{
				"finding_id": propID, "draft_id": draftID, "base_version_id": verID, "page_path": "index.html",
			})
		case "GET /api/v1/manager/notes":
			write(200, map[string]any{"items": []any{}, "next_cursor": nil})
		case "GET /api/v1/manager/notes/" + noteID:
			write(200, map[string]any{
				"note_id": noteID, "scope_kind": "library", "scope_targets": []string{},
				"kind": "handoff", "body": "Safe note", "origin_attempt_id": "att-1",
				"created_at": "2026-12-25T10:00:00Z", "expires_at": nil,
			})
		case "DELETE /api/v1/manager/notes/" + noteID:
			deleteCalls.Add(1)
			if req.Header.Get("Aquarium-Auth-Strength") != "step-up" {
				t.Errorf("delete note missing step-up")
			}
			write(200, map[string]any{"note_id": noteID, "deleted": true})
		case "GET /api/v1/operations/" + consoleID:
			write(200, map[string]any{
				"operation_id": consoleID, "state": "completed", "original_status": 200,
				"result_metadata": map[string]any{
					"origin": "manual", "config_revision": 2,
					"jobs": []any{map[string]any{
						"job_id": jobID, "scope_kind": "library", "project_ids": []string{},
						"web_search": false, "state": "queued", "coalesced": false, "scope_hash": sha,
					}},
				},
			})
		default:
			t.Errorf("unexpected manager call: %s %s", req.Method, req.URL.Path)
			http.NotFound(w, req)
		}
	}, "features.ai")
	client, err := serviceclient.Connect(t.Context(), conn)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
	})

	// Both Local (loopback browser) and Desktop (Gul.app) can read manager surfaces.
	for _, ing := range []Ingress{Local, Desktop} {
		res, failure := routes.LibraryManager(t.Context(), access(ing, time.Time{}), "GetProviders", LibraryManagerRequest{})
		if failure != nil || res.Status != 200 || !strings.Contains(string(res.Data), `"ai_enabled":true`) {
			t.Fatalf("GetProviders (%s): res=%s failure=%+v", ing, res.Data, failure)
		}
		res, failure = routes.LibraryManager(t.Context(), access(ing, time.Time{}), "GetAttemptAudit", LibraryManagerRequest{AttemptID: "att-1"})
		if failure != nil || strings.Contains(string(res.Data), "/Users/secret") {
			t.Fatalf("GetAttemptAudit (%s) leaked path or failed: %s %+v", ing, res.Data, failure)
		}
	}

	// Destructive mutations MUST require Step-Up + explicit confirmation.
	noStepUp := access(Local, time.Time{})
	if _, failure := routes.LibraryManager(t.Context(), noStepUp, "ApproveProposal", LibraryManagerRequest{
		ProposalID: propID, IfMatch: `"prop-1"`, Key: newKey(), Confirmed: new(true),
	}); failure == nil || failure.Status != 403 || failure.Error.Code != "STEP_UP_REQUIRED" {
		t.Fatalf("ApproveProposal without step-up: %+v", failure)
	}
	if _, failure := routes.LibraryManager(t.Context(), noStepUp, "DeleteNote", LibraryManagerRequest{
		NoteID: noteID, Confirmed: new(true),
	}); failure == nil || failure.Status != 403 || failure.Error.Code != "STEP_UP_REQUIRED" {
		t.Fatalf("DeleteNote without step-up: %+v", failure)
	}
	withStepUp := access(Local, time.Now())
	if _, failure := routes.LibraryManager(t.Context(), withStepUp, "ApproveProposal", LibraryManagerRequest{
		ProposalID: propID, IfMatch: `"prop-1"`, Key: newKey(), Confirmed: new(false),
	}); failure == nil || failure.Status != 400 {
		t.Fatalf("ApproveProposal unconfirmed: %+v", failure)
	}
	if approveCalls.Load() != 0 || deleteCalls.Load() != 0 {
		t.Fatalf("guarded destructive mutations reached upstream")
	}

	// Confirmed + Step-Up ApproveProposal and DeleteNote succeed.
	res, failure := routes.LibraryManager(t.Context(), withStepUp, "ApproveProposal", LibraryManagerRequest{
		ProposalID: propID, IfMatch: `"prop-1"`, Key: newKey(), Confirmed: new(true),
	})
	if failure != nil || res.Status != 200 || !strings.Contains(string(res.Data), draftID) {
		t.Fatalf("ApproveProposal failed: %s %+v", res.Data, failure)
	}
	res, failure = routes.LibraryManager(t.Context(), withStepUp, "DeleteNote", LibraryManagerRequest{
		NoteID: noteID, Confirmed: new(true),
	})
	if failure != nil || res.Status != 200 || !strings.Contains(string(res.Data), `"deleted":true`) {
		t.Fatalf("DeleteNote failed: %s %+v", res.Data, failure)
	}

	// AdmitRun returns real producer HTTP 202 {origin, config_revision, jobs} + GetOperationOutcome reconciliation.
	res, failure = routes.LibraryManager(t.Context(), noStepUp, "AdmitRun", LibraryManagerRequest{
		IncludeLibrary: true, Key: consoleID, Confirmed: new(true),
	})
	if failure != nil || res.Status != 202 || !strings.Contains(string(res.Data), `"origin":"manual"`) || !strings.Contains(string(res.Data), jobID) {
		t.Fatalf("AdmitRun failed: status=%d data=%s failure=%+v", res.Status, res.Data, failure)
	}
	// ListProposals accepts exact pinned schema statuses (including stale, blocked, undone) and rejects invalid legacy names.
	for _, validStatus := range []string{"proposed", "applied", "rejected", "stale", "blocked", "undone"} {
		if _, fail := routes.LibraryManager(t.Context(), noStepUp, "ListProposals", LibraryManagerRequest{Status: validStatus}); fail != nil {
			t.Fatalf("ListProposals valid status %q failed: %+v", validStatus, fail)
		}
	}
	for _, badStatus := range []string{"accepted", "superseded", "held"} {
		if _, fail := routes.LibraryManager(t.Context(), noStepUp, "ListProposals", LibraryManagerRequest{Status: badStatus}); fail == nil || fail.Status != 400 {
			t.Fatalf("ListProposals invalid status %q expected 400, got %+v", badStatus, fail)
		}
	}
	// Expired step-up fails closed at handoff with 403 STEP_UP_REQUIRED.
	expiredStepUp := access(Local, time.Now())
	expiredStepUp.Handoff = func(_ context.Context, receive func(Identity)) error {
		receive(Identity{PrincipalRef: testPrincipal, StepUpAt: time.Now(), StepUpValid: func() bool { return false }})
		return nil
	}
	if _, fail := routes.LibraryManager(t.Context(), expiredStepUp, "DeleteNote", LibraryManagerRequest{
		NoteID: noteID, Confirmed: new(true),
	}); fail == nil || fail.Status != 403 || fail.Error.Code != "STEP_UP_REQUIRED" {
		t.Fatalf("expired step-up expected 403 STEP_UP_REQUIRED, got %+v", fail)
	}
	outRes, failure := routes.LibraryManager(t.Context(), noStepUp, "GetOperationOutcome", LibraryManagerRequest{
		OperationID: consoleID,
	})
	if failure != nil || outRes.Status != 200 || !strings.Contains(string(outRes.Data), `"state":"completed"`) {
		t.Fatalf("GetOperationOutcome failed: %s %+v", outRes.Data, failure)
	}
	if admitCalls.Load() != 1 || approveCalls.Load() != 1 || deleteCalls.Load() != 1 {
		t.Fatalf("unexpected call counts admit=%d approve=%d delete=%d", admitCalls.Load(), approveCalls.Load(), deleteCalls.Load())
	}
}

func TestLibraryManagerAdmitRunFailsClosedWhenAIDisabled(t *testing.T) {
	t.Run("capability absent fails closed with zero upstream calls", func(t *testing.T) {
		var upstream atomic.Int32
		conn := haeryongRouterFixtureWithCapabilities(t, func(w http.ResponseWriter, req *http.Request) {
			upstream.Add(1)
			http.NotFound(w, req)
		}, []string{"features.drafts"}) // features.ai NOT advertised
		client, err := serviceclient.Connect(t.Context(), conn)
		if err != nil {
			t.Fatal(err)
		}
		defer client.CloseIdleConnections()
		routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
			return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
		})
		_, failure := routes.LibraryManager(t.Context(), access(Local, time.Now()), "AdmitRun", LibraryManagerRequest{
			IncludeLibrary: true, Key: newKey(), Confirmed: new(true),
		})
		if failure == nil || failure.Status != http.StatusServiceUnavailable || failure.Error.Code != "FEATURE_NOT_READY" ||
			failure.Error.Class != contracts.ActionUnavailable || upstream.Load() != 0 {
			t.Fatalf("expected 503 FEATURE_NOT_READY with 0 upstream calls, got %+v (upstream=%d)", failure, upstream.Load())
		}
	})
	t.Run("upstream 3-field 503 FEATURE_NOT_READY forwarded cleanly", func(t *testing.T) {
		conn := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"request_id":"k8","error":{"code":"FEATURE_NOT_READY","message":"feature not ready","retryable":false}}`))
		})
		client, err := serviceclient.Connect(t.Context(), conn)
		if err != nil {
			t.Fatal(err)
		}
		defer client.CloseIdleConnections()
		routes := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
			return Target{Registration: conn.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
		})
		_, failure := routes.LibraryManager(t.Context(), access(Local, time.Now()), "AdmitRun", LibraryManagerRequest{
			IncludeLibrary: true, Key: newKey(), Confirmed: new(true),
		})
		if failure == nil || failure.Status != http.StatusServiceUnavailable || failure.Error.Code != "FEATURE_NOT_READY" ||
			failure.Error.Class != contracts.ActionUnavailable {
			t.Fatalf("expected 503 FEATURE_NOT_READY, got %+v", failure)
		}
	})
}
