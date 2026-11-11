package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	gulv1 "github.com/rootkernel/gul/api/generated/go/gul/v1"
	"github.com/rootkernel/gul/api/generated/go/gul/v1/gulv1connect"
	gulv2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/provider"
)

func TestV2ActivityAndFilesShareAuthenticatedWorkspaceIdentity(t *testing.T) {
	f, e := readFixture(t)
	entry, err := f.store.Presentation().Attachment(t.Context(), "owner", "v2-workspace")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(f.fileRoot)
	if err != nil {
		t.Fatal(err)
	}
	identity := info.Sys().(*syscall.Stat_t)
	entry.FileDevice = fmt.Sprint(identity.Dev)
	entry.FileInode = fmt.Sprint(identity.Ino)
	if err = f.store.Presentation().ReplaceAttachment(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.fileRoot, "visible.txt"), []byte("public workspace file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(f.fileRoot, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(f.fileRoot, ".dolgorae"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.fileRoot, ".dolgorae", "secret"), []byte("PRIVATE-FILE-CANARY"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(".dolgorae", filepath.Join(f.fileRoot, "private-alias")); err != nil {
		t.Fatal(err)
	}
	foreign := func(context.Context) (app.Principal, error) { return app.Principal{Subject: "foreign"}, nil }
	routes, err := NewAuthenticatedRoutes(f.boundary, FeatureHandlers{Reads: &ReadHandler{Core: f.core, Engine: e, Principal: foreign}, Files: &FileHandler{Core: f.core, Files: files.NewService(f.store.Presentation()), Principal: foreign}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Config.Handler = routes
	now := time.Now().UTC()
	if err = f.store.Engine().Commit(t.Context(), "owner", "v2-session", engine.Batch{Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Revision: 3, At: now}, Health: "READY", EventCursor: "12", Activities: []provider.Activity{
		{Cursor: "10", TurnID: "turn", Kind: "UsageReported", InputTokens: 123, OutputTokens: 45, At: now},
		{Cursor: "11", TurnID: "turn", Kind: "TurnStateChanged", TurnStatus: "TURN_STATUS_COMPLETED", At: now},
		{Cursor: "12", TurnID: "turn", Kind: "ReasoningSuppressed", ReasoningCount: 1, At: now},
	}}); err != nil {
		t.Fatal(err)
	}
	token, csrf := loginFixture(t, f, "")
	sessions := gulv2connect.NewSessionServiceClient(f.server.Client(), f.server.URL)
	got, err := sessions.GetSession(t.Context(), authHeaders(f, &gulv2.GetSessionRequest{SessionId: "v2-session"}, token, csrf))
	if err != nil {
		t.Fatal(err)
	}
	if got.Msg.ActivitySource != "unknown" {
		t.Fatal("unobserved source must remain explicit", got.Msg.ActivitySource)
	}
	if len(got.Msg.Activity) != 2 || got.Msg.Activity[0].InputTokens != 123 || got.Msg.Activity[0].OutputTokens != 45 || got.Msg.Activity[1].TurnStatus != "TURN_STATUS_COMPLETED" {
		t.Fatal("safe current activity", got)
	}
	client := gulv1connect.NewFileServiceClient(f.server.Client(), f.server.URL)
	workspaceID := got.Msg.Session.WorkspaceId
	list, err := client.ListDirectory(t.Context(), authHeaders(f, &gulv1.ListDirectoryRequest{WorkspaceId: workspaceID, RelativePath: ".", PageSize: 50}, token, csrf))
	if err != nil {
		t.Fatal("v2 workspace did not resolve in FileService", err)
	}
	visible := false
	for _, item := range list.Msg.Entries {
		if item.Name == ".git" || item.Name == "private-alias" || item.Name == "secret" {
			t.Fatal("private directory leak", item)
		}
		visible = visible || item.Name == "visible.txt"
	}
	if !visible {
		t.Fatal("shared workspace file absent", list)
	}
	preview, err := client.ReadPreview(t.Context(), authHeaders(f, &gulv1.ReadPreviewRequest{WorkspaceId: workspaceID, RelativePath: "visible.txt"}, token, csrf))
	if err != nil || preview.Msg.Text != "public workspace file" {
		t.Fatal(preview, err)
	}
	for _, path := range []string{".dolgorae/secret", "private-alias/secret", "../escape"} {
		if _, err = client.ReadPreview(t.Context(), authHeaders(f, &gulv1.ReadPreviewRequest{WorkspaceId: workspaceID, RelativePath: path}, token, csrf)); err == nil {
			t.Fatal("unsafe read accepted", path)
		}
	}
	if _, err = client.ReadPreview(t.Context(), authHeaders(f, &gulv1.ReadPreviewRequest{WorkspaceId: workspaceID, RelativePath: "visible.txt"}, token, "")); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatal("missing CSRF accepted", err)
	}
}
