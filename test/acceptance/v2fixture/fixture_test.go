package v2fixture

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	"github.com/rootkernel/gul/api/generated/go/gul/v1/gulv1connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/delivery/api"
)

type credentials struct {
	cookie, csrf string
	next         time.Time
}

func login(t *testing.T, f *Fixture) *credentials {
	t.Helper()
	q := connect.NewRequest(&v1.LoginRequest{Password: []byte(Password)})
	q.Header().Set("Origin", f.Host.Origin())
	q.Header().Set(api.BrowserHeader, "1")
	r, err := gulv1connect.NewAuthServiceClient(f.HTTP, f.Host.Origin()).Login(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	return &credentials{cookie: strings.Split(r.Header().Get("Set-Cookie"), ";")[0], csrf: r.Msg.Session.CsrfToken}
}
func authorized[T any](f *Fixture, c *credentials, q *connect.Request[T], mutation bool) *connect.Request[T] {
	if mutation {
		if delay := time.Until(c.next); delay > 0 {
			time.Sleep(delay)
		}
		c.next = time.Now().Add(510 * time.Millisecond)
	}
	q.Header().Set("Origin", f.Host.Origin())
	q.Header().Set(api.BrowserHeader, "1")
	q.Header().Set("Cookie", c.cookie)
	q.Header().Set(api.CSRFHeader, c.csrf)
	return q
}
func prepared(t *testing.T) (*Fixture, string) {
	t.Helper()
	scratch, err := os.MkdirTemp("/tmp", "gul-t3-v2-")
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	f, err := New(filepath.Join(root, "data"), filepath.Join(root, "workspace"), filepath.Join(root, "home"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := f.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	workspace, err := f.Initialize(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return f, workspace.ID
}
func TestStatefulV2HostSharesFirstWriteAndRevisionedDraftAcrossClients(t *testing.T) {
	f, workspace := prepared(t)
	one, two := login(t, f), login(t, f)
	client := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	created, err := client.CreateSession(t.Context(), authorized(f, one, connect.NewRequest(&v2.CreateSessionRequest{WorkspaceId: workspace, Name: "Shared session", Mode: v2.SessionMode_SESSION_MODE_CAN_EDIT, InitialPrompt: "First WRITE canary", ClientAttemptId: "create-first"}), true))
	if err != nil {
		t.Fatalf("public create: %v; provider counters: %+v", err, f.Provider.Stats())
	}
	if created.Msg.Session == nil || created.Msg.Creation.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || created.Msg.InitialSubmit == nil || created.Msg.InitialSubmit.Status != v2.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
		t.Fatalf("creation and first WRITE: %v", created.Msg)
	}
	id := created.Msg.Session.SessionId
	stats := f.Provider.Stats()
	if stats.Starts != 1 || stats.Submits != 1 || stats.WriteSubmits != 1 {
		t.Fatal("first WRITE not exercised", stats)
	}
	first, err := client.SaveDraft(t.Context(), authorized(f, one, connect.NewRequest(&v2.SaveDraftRequest{SessionId: id, ExpectedRevision: created.Msg.Draft.Revision, Content: "newer draft"}), true))
	if err != nil || first.Msg.Conflict {
		t.Fatalf("save: %v %v", first, err)
	}
	read, err := client.GetDraft(t.Context(), authorized(f, two, connect.NewRequest(&v2.GetDraftRequest{SessionId: id}), false))
	if err != nil || read.Msg.Content != "newer draft" || read.Msg.Revision != first.Msg.Revision {
		t.Fatal("client-local draft state", read, err)
	}
	conflict, err := client.SaveDraft(t.Context(), authorized(f, two, connect.NewRequest(&v2.SaveDraftRequest{SessionId: id, ExpectedRevision: created.Msg.Draft.Revision, Content: "stale edit"}), true))
	if err != nil || !conflict.Msg.Conflict {
		t.Fatalf("cross-client CAS: %v %v", conflict, err)
	}
	if err = f.Provider.Complete(f.Provider.IDs()[0], "완료된 답변"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		current, err := client.GetSession(t.Context(), authorized(f, two, connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
		if err == nil && current.Msg.SendEligible {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("foreground state did not converge: %v %v", current, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A different auth cookie reaches the same core state; request guards remain real.
	unsafe := connect.NewRequest(&v2.GetDraftRequest{SessionId: id})
	unsafe.Header().Set("Cookie", two.cookie)
	unsafe.Header().Set(api.BrowserHeader, "1")
	if _, err = client.GetDraft(t.Context(), unsafe); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("Origin guard: %v", err)
	}
}
