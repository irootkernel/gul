package dolgoraev2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/domain"
)

func startUnixTestServer(t *testing.T, handler http.Handler) (string, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gulv2sock")
	if err != nil {
		t.Fatal(err)
	}
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		os.RemoveAll(dir)
		t.Fatal(err)
	}
	sock := filepath.Join(physical, "dolgorae.sock")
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestListSessionsUnpagedReceiveLimit(t *testing.T) {
	const limit = 8 * 1024 * 1024
	if MaxReceiveBytes != limit {
		t.Fatalf("MaxReceiveBytes = %d, want %d", MaxReceiveBytes, limit)
	}
	for _, tc := range []struct {
		name string
		size int
		want error
	}{
		{"exact limit", limit, nil},
		{"over limit", limit + 1, ErrPayloadTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &Client{httpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/v2/sessions" {
					t.Errorf("unpaged request = %s %s", r.Method, r.URL.RequestURI())
				}
				raw := []byte(`{"sessions":[]}`)
				body := io.MultiReader(bytes.NewReader(raw), bytes.NewReader(bytes.Repeat([]byte(" "), tc.size-len(raw))))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			})}}
			sessions, err := client.ListSessions(context.Background(), ListSessionsFilter{})
			if !errors.Is(err, tc.want) || len(sessions) != 0 || calls != 1 {
				t.Fatalf("sessions = %v, err = %v, requests = %d", sessions, err, calls)
			}
			if tc.want == nil && sessions == nil {
				t.Fatal("expected decoded empty session list")
			}
		})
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
			APIVersion:  "v2",
			Drivers:     []DriverCapabilities{{DriverID: "agy-acp", Available: true}},
			ContextRefs: &ContextRefsCapabilities{Supported: true, MaxRefs: 16},
		})
	})
	sock, cleanup := startUnixTestServer(t, mux)
	defer cleanup()

	mgr := NewManager(ManagerConfig{SocketPath: sock, PollInterval: 50 * time.Millisecond})
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if mgr.RegistryHealth() != domain.ToolCompatible {
		t.Fatal("registry did not reflect ready v2 probe")
	}
	if err := mgr.Ready(context.Background()); err != nil {
		t.Fatalf("expected ready, got %v", err)
	}
	st := mgr.Status()
	if st.Health != "ready" || st.Protocol != 2 || !st.ChannelReady {
		t.Fatalf("unexpected status: %+v", st)
	}
	caps := mgr.Capabilities()
	if !caps.SupportsContextRefs() || len(caps.Drivers) != 1 || caps.Drivers[0].DriverID != "agy-acp" {
		t.Fatalf("unexpected caps: %+v", caps)
	}
	caps.ContextRefs.Supported = false
	caps.Drivers[0].DriverID = "caller mutation"
	if fresh := mgr.Capabilities(); !fresh.SupportsContextRefs() || fresh.Drivers[0].DriverID != "agy-acp" {
		t.Fatalf("caller mutated cached capabilities: %+v", fresh)
	}
	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Daemon socket MUST remain alive after Manager.Stop!
	if _, err := NewClient(sock).Health(context.Background()); err != nil {
		t.Fatalf("daemon should remain reachable after manager stop: %v", err)
	}
}

func TestManagerAutoStartOnlyForAbsentSocket(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "fixture.sock")
	m := NewManager(ManagerConfig{SocketPath: sock})
	if err := m.Probe(t.Context()); !errors.Is(err, ErrUnavailable) || !errors.Is(err, os.ErrNotExist) || m.RegistryHealth() != domain.ToolStopped {
		t.Fatalf("missing socket cause/status: %v, %v", err, m.RegistryHealth())
	}
	calls := 0
	spawn := func() error { calls++; return nil }
	if !m.startIfAbsent(t.Context(), t.Context(), spawn) || calls != 1 {
		t.Fatalf("missing socket starts %d times", calls)
	}
	startup, cancel := context.WithCancel(t.Context())
	cancel()
	if m.startIfAbsent(t.Context(), startup, spawn) || m.startIfAbsent(startup, t.Context(), spawn) || calls != 1 {
		t.Fatalf("cancelled request triggered spawn: %d", calls)
	}
	if err := os.WriteFile(sock, []byte("not a socket"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.Probe(t.Context()); !errors.Is(err, ErrUnavailable) || socketAbsent(err) || m.RegistryHealth() != domain.ToolUnavailable {
		t.Fatalf("invalid socket: %v, %v", err, m.RegistryHealth())
	}
	if m.startIfAbsent(t.Context(), t.Context(), spawn) || calls != 1 {
		t.Fatalf("invalid socket triggered spawn: %d", calls)
	}
}

func TestManagerRechecksSocketBeforeAutoStart(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gul-recheck-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "fixture.sock")
	m := NewManager(ManagerConfig{SocketPath: socket})
	if err := m.Probe(t.Context()); !socketAbsent(err) {
		t.Fatal(err)
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	defer listener.Close()
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/health":
			_ = json.NewEncoder(w).Encode(Health{Status: "ok", APIVersion: APIVersion})
		case "/v2/capabilities":
			_ = json.NewEncoder(w).Encode(Capabilities{APIVersion: APIVersion})
		}
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	calls := 0
	spawn := func() error { calls++; return nil }
	if m.startIfAbsent(t.Context(), t.Context(), spawn) || calls != 0 {
		t.Fatalf("newly ready daemon triggered spawn: %d", calls)
	}
	if err := m.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	m.Client().CloseIdleConnections()
	if err := m.Probe(t.Context()); !errors.Is(err, syscall.ECONNREFUSED) || m.RegistryHealth() != domain.ToolStopped {
		t.Fatalf("verified refused socket: %v, %v", err, m.RegistryHealth())
	}
	if !m.startIfAbsent(t.Context(), t.Context(), spawn) || calls != 1 {
		t.Fatalf("verified refused socket starts %d times", calls)
	}
}

func TestManagerStartLaunchesFixtureWhenSocketIsMissing(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	executable, marker := filepath.Join(dir, "dolgorae"), filepath.Join(dir, "started")
	t.Setenv("GUL_TEST_AUTOSTART_MARKER", marker)
	t.Setenv("AQUARIUM_CONTEXT", "fixture-context")
	t.Setenv("DOLGORAE_ACTOR_TOKEN", "fixture-token")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nif [ \"${AQUARIUM_CONTEXT+x}${DOLGORAE_ACTOR_TOKEN+x}\" ]; then exit 1; fi\nprintf '%s\\n' \"$@\" > \"$GUL_TEST_AUTOSTART_MARKER\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "missing.sock")
	m := NewManager(ManagerConfig{SocketPath: socket, HomeDir: dir, Executable: executable, AutoStart: true})
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	want := "serve\n--home\n" + dir + "\n--socket\n" + socket + "\n"
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ := os.ReadFile(marker); string(got) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, err := os.ReadFile(marker)
	t.Fatalf("detached fixture arguments = %q, err = %v", got, err)
}
