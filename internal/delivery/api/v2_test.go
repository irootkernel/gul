package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/rootkernel/gul/api/generated/go/gul/v1/gulv1connect"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/workspace"
)

func readFixture(t *testing.T) (*authFixture, *engine.Engine) {
	t.Helper()
	f := newAuthFixture(t, true)
	e := engine.New(f.store.Engine(), nil, nil, nil)
	if err := f.store.Presentation().CreateAttachment(t.Context(), workspace.Attachment{SubjectID: "owner", ID: "v2-workspace", DisplayName: "Fixture", CanonicalRoot: f.fileRoot, ProviderID: "v2-provider", FileDevice: "1", FileInode: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Presentation().InsertBinding(t.Context(), session.Binding{SubjectID: "owner", ID: "v2-session", WorkspaceID: "v2-workspace", RunID: "v2-run", ControllerBindingID: "v2-binding", ProviderSessionID: "v2-aggregate"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "read_only", Revision: 2, At: now}, Health: "READY", TimelineCursor: "2", EventCursor: "2", Items: []provider.Item{{Cursor: "1", Kind: "user", Text: "PROMPT-CANARY", At: now}, {Cursor: "2", Kind: "assistant", Text: "답변", At: now}}}); err != nil {
		t.Fatal(err)
	}
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Reads: &ReadHandler{Core: f.core, Engine: e, Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "foreign"}, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = routes
	return f, e
}
func TestV2ReadsUseAuthenticatedSubjectAndCSRFAndBoundedPages(t *testing.T) {
	f, _ := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
	listed, err := client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, token, csrf))
	if err != nil || len(listed.Msg.Sessions) != 1 || listed.Msg.Sessions[0].SessionId != "v2-session" || !listed.Msg.Sessions[0].Unread {
		t.Fatal(listed, err)
	}
	for _, credentials := range [][2]string{{"", csrf}, {token, ""}} {
		if _, err = client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 auth/CSRF bypass")
		}
		if _, err = client.GetDraft(t.Context(), authHeaders(f, &gulv2.GetDraftRequest{SessionId: "v2-session"}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 GetDraft auth/CSRF bypass")
		}
		if _, err = client.SaveDraft(t.Context(), authHeaders(f, &gulv2.SaveDraftRequest{SessionId: "v2-session", Content: "x"}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 SaveDraft auth/CSRF bypass")
		}
		fav := true
		if _, err = client.UpdateSession(t.Context(), authHeaders(f, &gulv2.UpdateSessionRequest{SessionId: "v2-session", Favorite: &fav}, credentials[0], credentials[1])); err == nil {
			t.Fatal("v2 UpdateSession auth/CSRF bypass")
		}
	}
	if _, err = client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "foreign"}, token, csrf)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("foreign session", err)
	}
	if _, err = client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{Limit: 101}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("page bound", err)
	}
	opened, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || opened.Msg.Session.Unread || opened.Msg.SendEligible {
		t.Fatal("read view permissions/mark", opened, err)
	}
	conversation := gulv2connect.NewConversationServiceClient(f.server.Client(), f.server.URL)
	page, err := conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Limit: 1}, token, csrf))
	if err != nil || len(page.Msg.Items) != 1 || page.Msg.Items[0].Cursor != "2" || page.Msg.Before != "2" {
		t.Fatal(page, err)
	}
	older, err := conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Before: page.Msg.Before}, token, csrf))
	if err != nil || len(older.Msg.Items) != 1 || older.Msg.Items[0].Text != "PROMPT-CANARY" {
		t.Fatal(older, err)
	}
	if _, err = conversation.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Before: "2", After: "1"}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("ambiguous paging", err)
	}
	original, err := conversation.ReadOriginal(t.Context(), authHeaders(f, &gulv2.ReadOriginalRequest{SessionId: "v2-session", Cursor: "1"}, token, csrf))
	if err != nil || original.Msg.ByteLength != uint64(len("PROMPT-CANARY")) || original.Msg.Sha256 != fmt.Sprintf("%x", sha256.Sum256([]byte("PROMPT-CANARY"))) {
		t.Fatal(original, err)
	}
}

func TestV2ReadsKeepCreationChoiceIndependentOfObservedAccess(t *testing.T) {
	for _, creation := range []struct {
		mode string
		want gulv2.SessionMode
	}{{"unknown", gulv2.SessionMode_SESSION_MODE_UNKNOWN}, {"read_only", gulv2.SessionMode_SESSION_MODE_READ_ONLY}, {"can_edit", gulv2.SessionMode_SESSION_MODE_CAN_EDIT}} {
		t.Run(creation.mode, func(t *testing.T) {
			f, _ := readFixture(t)
			if creation.mode != "unknown" {
				if err := f.store.Engine().RecordCreationMode(t.Context(), "owner", "v2-session", creation.mode); err != nil {
					t.Fatal(err)
				}
			}
			token, csrf := loginFixture(t, f, "")
			client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
			for _, observed := range []string{"can_edit", "read_only", "unknown"} {
				if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Mode: observed, EffectiveAccess: observed, At: time.Now().UTC()}, Health: "READY", TimelineCursor: "2", EventCursor: "2"}); err != nil {
					t.Fatal(err)
				}
				listed, err := client.ListSessions(t.Context(), authHeaders(f, &gulv2.ListSessionsRequest{}, token, csrf))
				if err != nil || len(listed.Msg.Sessions) != 1 || listed.Msg.Sessions[0].Mode != creation.want || listed.Msg.Sessions[0].EffectiveAccess != observed {
					t.Fatal("list changed immutable creation choice", listed, err)
				}
				opened, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
				if err != nil || opened.Msg.Session.Mode != creation.want || opened.Msg.Session.EffectiveAccess != observed {
					t.Fatal("get changed immutable creation choice", opened, err)
				}
			}
		})
	}
}
func TestV2AuthAliasAndRevocationCancelIdleWatch(t *testing.T) {
	f, e := readFixture(t)
	authClient := gulv2connect.NewAuthServiceClient(f.server.Client(), f.server.URL)
	login, err := authClient.Login(t.Context(), authHeaders(f, &gulv1.LoginRequest{Password: []byte("browser password 한글 😀")}, "", ""))
	if err != nil || !login.Msg.Session.Authenticated {
		t.Fatal("v2 auth boundary", login, err)
	}
	token, csrf := loginFixture(t, f, "")
	events := gulv2connect.NewEventsServiceClient(f.server.Client(), f.server.URL)
	if _, err = events.Focus(t.Context(), authHeaders(f, &gulv2.FocusRequest{StreamId: "tab", SessionIds: []string{"foreign"}, Visible: true}, token, csrf)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatal("foreign focus", err)
	}
	e.Hub.Publish("owner", "v2-session", "state")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := events.Watch(ctx, authHeaders(f, &gulv2.WatchRequest{StreamId: "tab"}, token, csrf))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Receive() || stream.Msg().Sequence != 1 || stream.Msg().SessionId != "v2-session" {
		t.Fatal("watch delivery", stream.Err())
	}
	if _, err = f.client.Logout(t.Context(), authHeaders(f, &gulv1.LogoutRequest{}, token, csrf)); err != nil {
		t.Fatal(err)
	}
	if stream.Receive() {
		t.Fatal("revoked idle stream continued")
	}
	if stream.Err() == nil {
		t.Fatal("revocation was not observed")
	}
}

type corruptOriginalSource struct {
	provider.Reader
	data []byte
	err  error
}

func (p corruptOriginalSource) ReadOriginal(context.Context, provider.Bound, provider.Artifact) ([]byte, error) {
	return append([]byte(nil), p.data...), p.err
}

type originalAuthority struct{}

func (originalAuthority) Resolve(_ context.Context, b session.Binding) (provider.Bound, error) {
	return provider.Bound{Binding: b}, nil
}
func TestV2OriginalSourceFailuresAreNotInvalidRequests(t *testing.T) {
	f, e := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	data := []byte("expected source")
	sum := sha256.Sum256(data)
	now := time.Now().UTC()
	if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Mode: "read_only", At: now}, Health: "READY", TimelineCursor: "3", EventCursor: "3", Items: []provider.Item{{Cursor: "3", Kind: "assistant", Artifact: &provider.Artifact{ID: "source", Length: uint64(len(data)), SHA256: fmt.Sprintf("%x", sum)}, At: now}}}); err != nil {
		t.Fatal(err)
	}
	c := gulv2connect.NewConversationServiceClient(f.server.Client(), f.server.URL)
	for _, source := range []corruptOriginalSource{{data: []byte("corrupt source")}, {err: provider.ErrInvalid}} {
		e.Attach(source, originalAuthority{})
		_, err := c.ReadOriginal(t.Context(), authHeaders(f, &gulv2.ReadOriginalRequest{SessionId: "v2-session", Cursor: "3"}, token, csrf))
		if connect.CodeOf(err) != connect.CodeUnavailable {
			t.Fatal("valid original request blamed on caller", err)
		}
		ce, ok := err.(*connect.Error)
		if !ok {
			t.Fatal(err)
		}
		found := false
		for _, detail := range ce.Details() {
			v, de := detail.Value()
			if de != nil {
				t.Fatal(de)
			}
			if d, ok := v.(*gulv1.DomainError); ok {
				found = true
				if d.Code != gulv1.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE {
					t.Fatal("source domain", d)
				}
			}
		}
		if !found {
			t.Fatal("missing source domain detail")
		}
	}
	if _, err := c.ListConversation(t.Context(), authHeaders(f, &gulv2.ListConversationRequest{SessionId: "v2-session", Limit: 101}, token, csrf)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal("actual caller bound", err)
	}
}

func TestRetainedV1WatchLeaseUsesAuthenticatedSubjectAndReleasesOnRevocation(t *testing.T) {
	f, e := readFixture(t)
	type focusCall struct {
		subject, owner string
		visible        bool
	}
	var mu sync.Mutex
	var calls []focusCall
	focus := func(ctx context.Context, subject, owner string, ids []string, visible bool) error {
		if err := e.Focus(ctx, subject, owner, ids, visible); err != nil {
			return err
		}
		mu.Lock()
		calls = append(calls, focusCall{subject, owner, visible})
		mu.Unlock()
		return nil
	}
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Events: &ClientEventHandler{Core: f.core, Events: f.store.Observation(), FocusReads: focus, Principal: func(context.Context) (app.Principal, error) { return app.Principal{Subject: "foreign"}, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = routes
	token, csrf := loginFixture(t, f, "")
	client := gulv1connect.NewClientEventServiceClient(f.server.Client(), f.server.URL)
	badCtx, badCancel := context.WithTimeout(t.Context(), time.Second)
	denied, err := client.WatchClientEvents(badCtx, authHeaders(f, &gulv1.WatchClientEventsRequest{SessionId: "v2-session"}, "", csrf))
	if err == nil {
		defer denied.Close()
		if denied.Receive() {
			t.Fatal("unauthenticated lease stream")
		}
		err = denied.Err()
	}
	badCancel()
	if err == nil {
		t.Fatal("missing auth accepted")
	}
	mu.Lock()
	before := len(calls)
	mu.Unlock()
	if before != 0 {
		t.Fatal("unauthenticated request acquired focus", before)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stream, err := client.WatchClientEvents(ctx, authHeaders(f, &gulv1.WatchClientEventsRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if !stream.Receive() {
		t.Fatal(stream.Err())
	}
	mu.Lock()
	opened := append([]focusCall(nil), calls...)
	mu.Unlock()
	if len(opened) != 1 || opened[0].subject != "owner" || !opened[0].visible || !strings.HasPrefix(opened[0].owner, "v1:") {
		t.Fatal("authenticated lease", opened)
	}
	if _, err = f.client.Logout(t.Context(), authHeaders(f, &gulv1.LogoutRequest{}, token, csrf)); err != nil {
		t.Fatal(err)
	}
	for stream.Receive() {
	}
	if stream.Err() == nil {
		t.Fatal("revoked v1 watch did not stop")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(calls)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 2 || calls[1].visible || calls[1].subject != calls[0].subject || calls[1].owner != calls[0].owner {
		t.Fatal("lease not released exactly for its stream", calls)
	}
}

func TestV2DraftCASUpdateSessionAndChronologicalActivity(t *testing.T) {
	f, _ := readFixture(t)
	token, csrf := loginFixture(t, f, "")
	now := time.Now().UTC()
	status := int32(0)
	if err := f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{
		Snapshot:    provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "can_edit", EffectiveAccess: "writer_verified", Revision: 3, At: now},
		Health:      "READY",
		EventCursor: "10",
		Activities: []provider.Activity{
			{Cursor: "8", TurnID: "turn-1", Kind: "CommandCompleted", Command: []string{"go", "test", "./..."}, ExitStatus: &status, At: now},
			{Cursor: "9", TurnID: "turn-1", Kind: "WorkspaceChanges", Paths: []string{"internal/engine/engine.go"}, PathCount: 1, At: now},
		},
	}); err != nil {
		t.Fatal(err)
	}
	client := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
	got, err := client.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || len(got.Msg.Activity) != 2 || got.Msg.Activity[0].Kind != "CommandCompleted" || got.Msg.Activity[1].Kind != "WorkspaceChanges" || len(got.Msg.Activity[1].ChangedPaths) != 1 {
		t.Fatal("chronological activity projection", got, err)
	}
	draft0, err := client.GetDraft(t.Context(), authHeaders(f, &gulv2.GetDraftRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil || draft0.Msg.Revision != 0 || draft0.Msg.Content != "" {
		t.Fatal("initial draft", draft0, err)
	}
	saved, err := client.SaveDraft(t.Context(), authHeaders(f, &gulv2.SaveDraftRequest{SessionId: "v2-session", ExpectedRevision: 0, Content: "새 지시 초안"}, token, csrf))
	if err != nil || saved.Msg.Conflict || saved.Msg.Revision != 1 || saved.Msg.Content != "새 지시 초안" {
		t.Fatal("save draft", saved, err)
	}
	conflict, err := client.SaveDraft(t.Context(), authHeaders(f, &gulv2.SaveDraftRequest{SessionId: "v2-session", ExpectedRevision: 0, Content: "충돌 초안"}, token, csrf))
	if err != nil || !conflict.Msg.Conflict || conflict.Msg.Revision != 1 || conflict.Msg.Content != "새 지시 초안" {
		t.Fatal("draft conflict", conflict, err)
	}
	fav := true
	name := "자율 실행 세션"
	if _, err = client.UpdateSession(t.Context(), authHeaders(f, &gulv2.UpdateSessionRequest{SessionId: "v2-session", Name: &name, Favorite: &fav}, token, csrf)); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("expected mutation rate limit on 3rd burst mutation", err)
	}
	f.boundary.mu.Lock()
	f.boundary.now = func() time.Time { return now.Add(2 * time.Second) }
	f.boundary.mu.Unlock()
	updated, err := client.UpdateSession(t.Context(), authHeaders(f, &gulv2.UpdateSessionRequest{SessionId: "v2-session", Name: &name, Favorite: &fav}, token, csrf))
	if err != nil || updated.Msg.Session.Name != name || !updated.Msg.Session.Favorite {
		t.Fatal("update session", updated, err)
	}
}
