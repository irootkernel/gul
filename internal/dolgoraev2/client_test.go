package dolgoraev2

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func startUnixTestServer(t *testing.T, handler http.Handler) (string, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("", "gulv2sock")
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "dolgorae.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	go func() { _ = srv.Serve(ln) }()
	cleanup := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = ln.Close()
		_ = os.RemoveAll(dir)
	}
	return sock, cleanup
}

func TestClientCoreEndpointsAndErrors(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Health{Status: "ok", Version: "2.0.0-alpha.1", APIVersion: "v2", PID: 42})
	})
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, r *http.Request) {
		ver := "0.172.0"
		_ = json.NewEncoder(w).Encode(Capabilities{
			APIVersion: "v2",
			Bounds:     SizeBounds{MaxInlineBytes: MaxInlineBytes, MaxArtifactBytes: MaxArtifactBytes, MaxPageBytes: MaxPageBytes, MaxReceiveBytes: MaxReceiveBytes},
			Drivers: []DriverCapabilities{{
				DriverID:                    "codex-app",
				CLIVersion:                  &ver,
				Available:                   true,
				SupportsEffort:              true,
				SupportsInteractiveApproval: true,
				NativeOutputSchema:          true,
				SupportsMCPInjection:        true,
				SupportsResume:              true,
				Models:                      []DriverModel{{ID: "gpt-5.4", DisplayName: "GPT-5.4", Efforts: []string{"low", "high"}}},
			}},
		})
	})
	mux.HandleFunc("GET /v2/roles", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("workspace") != "/tmp/ws" {
			t.Errorf("unexpected workspace query: %q", r.URL.Query().Get("workspace"))
		}
		_ = json.NewEncoder(w).Encode(ListRolesResponse{
			Roles: []RoleSummary{{Name: "reviewer", Source: "workspace", Access: "read_only", ApprovalPolicy: "auto_deny"}},
		})
	})
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req CreateSessionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(SessionSnapshot{
			SessionID:         "sess-1",
			RootSessionID:     "sess-1",
			Driver:            req.Driver,
			Workspace:         req.Workspace,
			Status:            "active",
			Access:            req.Access,
			ApprovalPolicy:    req.ApprovalPolicy,
			SessionGeneration: 1,
			Revision:          1,
			HeadCursor:        "1",
		})
	})
	mux.HandleFunc("POST /v2/sessions/sess-1/interactions/int-1/answer", func(w http.ResponseWriter, r *http.Request) {
		var req AnswerInteractionRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ExpectedSessionRevision != 2 {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"SNAPSHOT_CONFLICT","message":"stale session revision"}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(AnswerInteractionResponse{
			InteractionID:       "int-1",
			Status:              "resolved",
			SessionRevision:     3,
			InteractionRevision: 2,
			HeadCursor:          "3",
		})
	})
	mux.HandleFunc("POST /v2/artifacts", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(ArtifactRef{
			ArtifactID: "art-1",
			SHA256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			MediaType:  r.URL.Query().Get("media_type"),
			ByteLen:    uint64(len(body)),
		})
	})
	mux.HandleFunc("GET /v2/artifacts/art-1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello-artifact"))
	})

	sock, cleanup := startUnixTestServer(t, mux)
	defer cleanup()

	ctx := context.Background()
	c := NewClient(sock)
	defer c.CloseIdleConnections()

	h, err := c.Health(ctx)
	if err != nil || h.APIVersion != "v2" || h.PID != 42 {
		t.Fatalf("Health failed: %+v err=%v", h, err)
	}
	caps, err := c.Capabilities(ctx)
	if err != nil || len(caps.Drivers) != 1 || caps.Drivers[0].DriverID != "codex-app" {
		t.Fatalf("Capabilities failed: %+v err=%v", caps, err)
	}
	roles, err := c.ListRoles(ctx, "/tmp/ws")
	if err != nil || len(roles) != 1 || roles[0].Name != "reviewer" {
		t.Fatalf("ListRoles failed: %+v err=%v", roles, err)
	}
	snap, err := c.CreateSession(ctx, CreateSessionRequest{
		Workspace: "/tmp/ws", Driver: "codex-app", Access: "read_only", ApprovalPolicy: "interactive",
	})
	if err != nil || snap.SessionID != "sess-1" {
		t.Fatalf("CreateSession failed: %+v err=%v", snap, err)
	}

	// Verify 409 SNAPSHOT_CONFLICT decoding
	_, err = c.AnswerInteraction(ctx, "sess-1", "int-1", AnswerInteractionRequest{
		TurnID: "t1", SessionGeneration: 1, ExpectedInteractionRevision: 1, ExpectedSessionRevision: 1, DecisionID: "allow_once",
	})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || !apiErr.IsConflict() {
		t.Fatalf("expected SNAPSHOT_CONFLICT, got %v", err)
	}

	// Retry with current revision succeeds
	ans, err := c.AnswerInteraction(ctx, "sess-1", "int-1", AnswerInteractionRequest{
		TurnID: "t1", SessionGeneration: 1, ExpectedInteractionRevision: 1, ExpectedSessionRevision: 2, DecisionID: "allow_once",
	})
	if err != nil || ans.Status != "resolved" || ans.HeadCursor != "3" {
		t.Fatalf("AnswerInteraction failed: %+v err=%v", ans, err)
	}

	// Artifact round-trip
	ref, err := c.CreateArtifact(ctx, "text/plain", []byte("hello-artifact"))
	if err != nil || ref.ArtifactID != "art-1" || ref.ByteLen != 14 {
		t.Fatalf("CreateArtifact failed: %+v err=%v", ref, err)
	}
	raw, err := c.ReadArtifactAll(ctx, "art-1", 14)
	if err != nil || string(raw) != "hello-artifact" {
		t.Fatalf("ReadArtifactAll failed: %q err=%v", string(raw), err)
	}
}

func TestStreamEventsSSE(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/sessions/sess-1/events", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Last-Event-ID"); got != "5" {
			t.Errorf("expected Last-Event-ID=5, got %q", got)
		}
		if got := r.URL.Query().Get("after"); got != "5" {
			t.Errorf("expected after=5, got %q", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, ": keepalive comment\n\n")
		fmt.Fprint(w, "event: heartbeat\ndata: {}\n\n")
		fmt.Fprint(w, "id: 6\nevent: timeline_item\ndata: {\"cursor\":\"6\",\"kind\":\"assistant_message\",\"inline_text\":\"hi\"}\n\n")
		fmt.Fprint(w, "event: refresh_required\ndata: {\"reason\":\"lagged\",\"scopes\":[\"timeline\",\"interactions\"]}\n\n")
		flusher.Flush()
	})
	sock, cleanup := startUnixTestServer(t, mux)
	defer cleanup()

	c := NewClient(sock)
	defer c.CloseIdleConnections()

	stream, err := c.StreamEvents(context.Background(), "sess-1", "5")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	ev1, err := stream.Next()
	if err != nil || !ev1.IsHeartbeat() {
		t.Fatalf("expected heartbeat, got %+v err=%v", ev1, err)
	}
	ev2, err := stream.Next()
	if err != nil || ev2.ID != "6" || ev2.Event != "timeline_item" {
		t.Fatalf("expected timeline_item id=6, got %+v err=%v", ev2, err)
	}
	var item TimelineItem
	if err := json.Unmarshal(ev2.Data, &item); err != nil || item.Cursor != "6" || item.InlineText == nil || *item.InlineText != "hi" {
		t.Fatalf("failed decoding timeline item: %+v err=%v", item, err)
	}
	ev3, err := stream.Next()
	if err != nil || !ev3.IsRefreshRequired() {
		t.Fatalf("expected refresh_required, got %+v err=%v", ev3, err)
	}
	var rr RefreshRequiredPayload
	if err := json.Unmarshal(ev3.Data, &rr); err != nil || rr.Reason != "lagged" || len(rr.Scopes) != 2 {
		t.Fatalf("failed decoding refresh_required: %+v err=%v", rr, err)
	}
	if _, err := stream.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF, got %v", err)
	}
}

func TestManagerProbeAndNonKillingStop(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/health", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Health{Status: "ok", Version: "2.0.0-alpha.1", APIVersion: "v2", PID: 100})
	})
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Capabilities{
			APIVersion: "v2",
			Drivers:    []DriverCapabilities{{DriverID: "agy-acp", Available: true}},
		})
	})
	sock, cleanup := startUnixTestServer(t, mux)
	defer cleanup()

	mgr := NewManager(ManagerConfig{SocketPath: sock, PollInterval: 50 * time.Millisecond})
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Ready(context.Background()); err != nil {
		t.Fatalf("expected ready, got %v", err)
	}
	st := mgr.Status()
	if st.Health != "ready" || st.Protocol != 2 || !st.ChannelReady {
		t.Fatalf("unexpected status: %+v", st)
	}
	caps := mgr.Capabilities()
	if caps == nil || len(caps.Drivers) != 1 || caps.Drivers[0].DriverID != "agy-acp" {
		t.Fatalf("unexpected caps: %+v", caps)
	}
	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Daemon socket MUST remain alive after Manager.Stop!
	if _, err := NewClient(sock).Health(context.Background()); err != nil {
		t.Fatalf("daemon should remain reachable after manager stop: %v", err)
	}
}
