package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestContextRefBrowserBoundariesAndPagination(t *testing.T) {
	if pb.MaximumContextRefs != anchors.MaxRefs || pb.MaximumContextRefBytes != anchors.MaxRefBytes {
		t.Fatal("generated API bounds differ from I5 anchor bounds")
	}
	root, err := os.MkdirTemp("/tmp", "gul-k1-api.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	store, err := storage.Open(t.Context(), filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Auth().CreateAccount(t.Context(), "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	core := app.NewCore(app.Dependencies{Authorization: allowOwner{}, Persistence: store})
	if err := core.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Stop(context.Background()) })
	wsPath := filepath.Join(root, "deleted workspace")
	if err := store.Presentation().CreateAttachment(t.Context(), workspace.Attachment{
		SubjectID: "owner", ID: "ws", CanonicalRoot: wsPath, ProviderID: "local", FileDevice: "0", FileInode: "0", DisplayName: "Registered",
	}); err != nil {
		t.Fatal(err)
	}
	valid := "aq:gaori:run:visible"
	gitRef := "aq:git:commit:abc123"
	private := "aq:haepari:lock-request:private"
	credential := "aq:gaori:run:ghp_fixturecredential"
	encoded := "aq%253Agaori%253Arun%253Ask-proj-fixturecredential"
	refs := []string{valid, private, credential, encoded}
	var calls, posts, capability, response atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v2/capabilities", func(w http.ResponseWriter, _ *http.Request) {
		switch capability.Load() {
		case 1:
			_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{APIVersion: "v2"})
		case 2:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case 3:
			_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{APIVersion: "v2", ContextRefs: &dolgoraev2.ContextRefsCapabilities{Supported: false}})
		default:
			_ = json.NewEncoder(w).Encode(dolgoraev2.Capabilities{APIVersion: "v2", ContextRefs: &dolgoraev2.ContextRefsCapabilities{Supported: true}})
		}
	})
	mux.HandleFunc("POST /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		var req dolgoraev2.CreateSessionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !slices.Equal(req.ContextRefs, []string{valid}) || len(r.Header.Values("Aquarium-Context")) != 0 {
			t.Errorf("invalid context create payload: %v", err)
		}
		if response.Load() == 1 {
			http.Error(w, `{"error":{"code":"BAD_REQUEST","message":"provider rejected request"}}`, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(dolgoraev2.SessionSnapshot{SessionID: "created", Workspace: wsPath, Driver: "codex-app", ContextRefs: refs[1:]})
	})
	mux.HandleFunc("GET /v2/sessions", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ref := q.Get("context_ref")
		if q.Get("workspace") != wsPath || (ref != valid && ref != gitRef) {
			t.Errorf("filter translation: %v", q)
		}
		_ = json.NewEncoder(w).Encode(dolgoraev2.ListSessionsResponse{Sessions: []dolgoraev2.SessionSnapshot{
			{SessionID: "foreign", Workspace: filepath.Join(root, "private"), ContextRefs: refs},
			{SessionID: "other-ref", Workspace: wsPath, ContextRefs: []string{"aq:gaori:run:different"}},
			{SessionID: "a", Workspace: wsPath, ContextRefs: refs},
			{SessionID: "b", Workspace: wsPath, ContextRefs: refs},
			{SessionID: "git", Workspace: wsPath, ContextRefs: []string{gitRef}},
		}})
	})
	socket := filepath.Join(root, "api.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		mux.ServeHTTP(w, r)
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	client := dolgoraev2.NewClient(socket)
	t.Cleanup(client.CloseIdleConnections)
	h := &ReadHandler{Core: core, Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "owner"}, nil },
		Engine: engine.New(store.V2Meta(), client, nil, "")}
	ctx := t.Context()
	create := func(refs []string) (*connect.Response[pb.CreateSessionResponse], error) {
		return h.CreateSession(ctx, connect.NewRequest(&pb.CreateSessionRequest{
			WorkspaceId: "ws", Driver: "codex-app", Mode: pb.SessionMode_SESSION_MODE_READ_ONLY, ContextRefs: refs,
		}))
	}
	checkError := func(err error, code connect.Code, kind pb.ErrorCode, preflight bool) {
		t.Helper()
		var ce *connect.Error
		if connect.CodeOf(err) != code || !errors.As(err, &ce) || len(ce.Details()) != 1 {
			t.Fatalf("expected %s with domain detail, got %v", code, err)
		}
		value, err := ce.Details()[0].Value()
		detail, ok := value.(*pb.DomainError)
		if err != nil || !ok || detail.Code != kind || detail.CreationPreflightRejected != preflight {
			t.Fatalf("domain detail: %v (%v), want %s and preflight=%t", value, err, kind, preflight)
		}
	}
	for _, invalid := range append(refs[1:], "", "aq:gaori:run:"+strings.Repeat("x", 256), "aq:git:commit:abc/123") {
		_, err := create([]string{invalid})
		checkError(err, connect.CodeInvalidArgument, pb.ErrorCode_ERROR_CODE_INVALID_REQUEST, true)
		_, err = h.ListSessions(ctx, connect.NewRequest(&pb.ListSessionsRequest{ContextRef: &invalid}))
		checkError(err, connect.CodeInvalidArgument, pb.ErrorCode_ERROR_CODE_INVALID_REQUEST, false)
	}
	_, err = create([]string{gitRef})
	checkError(err, connect.CodeInvalidArgument, pb.ErrorCode_ERROR_CODE_INVALID_REQUEST, true)
	_, err = create(slices.Repeat([]string{valid}, pb.MaximumContextRefs+1))
	checkError(err, connect.CodeInvalidArgument, pb.ErrorCode_ERROR_CODE_INVALID_REQUEST, true)
	foreign, own := "foreign", "ws"
	for _, invalid := range []string{"", strings.Repeat("x", 257)} {
		_, err := h.ListSessions(ctx, connect.NewRequest(&pb.ListSessionsRequest{WorkspaceId: &invalid}))
		checkError(err, connect.CodeInvalidArgument, pb.ErrorCode_ERROR_CODE_INVALID_REQUEST, false)
	}
	_, err = h.ListSessions(ctx, connect.NewRequest(&pb.ListSessionsRequest{WorkspaceId: &foreign}))
	if connect.CodeOf(err) != connect.CodeNotFound || calls.Load() != 0 {
		t.Fatalf("preflight must protect the provider from invalid or unauthorized requests: %v, calls=%d", err, calls.Load())
	}
	for _, absent := range []int32{1, 3} {
		capability.Store(absent)
		_, err := create([]string{valid})
		checkError(err, connect.CodeFailedPrecondition, pb.ErrorCode_ERROR_CODE_PROTOCOL_INCOMPATIBLE, true)
		_, err = h.ListSessions(ctx, connect.NewRequest(&pb.ListSessionsRequest{ContextRef: &valid}))
		checkError(err, connect.CodeFailedPrecondition, pb.ErrorCode_ERROR_CODE_PROTOCOL_INCOMPATIBLE, false)
	}
	capability.Store(2)
	_, err = create([]string{valid})
	checkError(err, connect.CodeUnavailable, pb.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, false)
	if posts.Load() != 0 {
		t.Fatalf("capability rejection allowed %d POSTs", posts.Load())
	}
	capability.Store(0)
	response.Store(1)
	_, err = create([]string{valid})
	checkError(err, connect.CodeInvalidArgument, pb.ErrorCode_ERROR_CODE_INVALID_REQUEST, false)
	response.Store(0)
	created, err := create([]string{valid, valid})
	if err != nil || created.Msg.Session.SessionId != "created" || len(created.Msg.Session.ContextRefs) != 0 || posts.Load() != 2 {
		t.Fatalf("201 must retain its session identity, omit private refs and avoid another POST: %v %v", created, err)
	}
	list := &pb.ListSessionsRequest{WorkspaceId: &own, ContextRef: &valid, Limit: 1}
	first, err := h.ListSessions(ctx, connect.NewRequest(list))
	if err != nil || len(first.Msg.Sessions) != 1 || first.Msg.NextBeforeSessionId != "b" || !slices.Equal(first.Msg.Sessions[0].ContextRefs, []string{valid}) {
		t.Fatalf("authorized exact filters must run before paging and redact output: %v %v", first, err)
	}
	list.BeforeSessionId = first.Msg.NextBeforeSessionId
	second, err := h.ListSessions(ctx, connect.NewRequest(list))
	if err != nil || len(second.Msg.Sessions) != 1 || second.Msg.Sessions[0].SessionId != "a" || second.Msg.NextBeforeSessionId != "" {
		t.Fatalf("unexpected second filtered page: %v %v", second, err)
	}
	gitList := &pb.ListSessionsRequest{WorkspaceId: &own, ContextRef: &gitRef}
	got, err := h.ListSessions(ctx, connect.NewRequest(gitList))
	if err != nil || len(got.Msg.Sessions) != 1 || got.Msg.Sessions[0].SessionId != "git" || !slices.Equal(got.Msg.Sessions[0].ContextRefs, []string{gitRef}) {
		t.Fatalf("short Git wire ref must match as a filter: %v %v", got, err)
	}
}
