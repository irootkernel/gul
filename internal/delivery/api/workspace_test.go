package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/workspace"
	"google.golang.org/protobuf/encoding/protojson"
)

type ready struct{}

func (ready) Ready(context.Context) error { return nil }

type unavailable struct{}

func (unavailable) Ready(context.Context) error { return errors.New("offline") }

type allow struct{}

func (allow) Authorize(context.Context, app.Principal) error { return nil }

type deny struct{}

func (deny) Authorize(context.Context, app.Principal) error { return errors.New("denied") }

type unavailableCounter struct{ calls int }

func (p *unavailableCounter) Ready(context.Context) error {
	p.calls++
	return errors.New("provider offline")
}

func assertWorkspaceError(t *testing.T, err error, code connect.Code, domainCode pb.ErrorCode, action pb.ActionClass) {
	t.Helper()
	var failure *connect.Error
	if !errors.As(err, &failure) || failure.Code() != code {
		t.Fatalf("connect error %v; want %s", err, code)
	}
	for _, detail := range failure.Details() {
		v, err := detail.Value()
		if typed, ok := v.(*pb.DomainError); err == nil && ok && typed.Code == domainCode && typed.Action == action {
			return
		}
	}
	t.Fatal("missing typed domain error", domainCode, action)
}

func TestWorkspaceV2SavedRootsRetainHostPrivatePolicy(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(root, "blocked")
	allowed := filepath.Join(root, "allowed")
	if err := os.Mkdir(allowed, 0700); err != nil {
		t.Fatal(err)
	}
	initial := config.Record{Schema: config.Schema, Revision: 1, Port: 17424, WorkspaceRoots: []string{blocked}, Defaults: config.Defaults{Profile: "default", Model: "model", Effort: "high", Role: "general", Policy: "policy"}}
	store, err := config.Open(root, initial)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	h := WorkspaceV2Handler{Settings: &settings.Service{Store: store, Effective: initial}, Local: &WorkspaceHandler{
		Workspaces: workspace.NewService(nil, nil, nil, nil),
		ValidateRoots: func(roots []string) error {
			calls++
			if len(roots) != 1 || roots[0] != allowed {
				return workspace.ErrSelectionUnavailable
			}
			return nil
		},
	}}
	if h.workspaces() != nil || calls != 1 {
		t.Fatal("saved roots bypassed host policy")
	}
	if _, err := store.Update(initial.Revision, func(c *config.Record) error {
		c.WorkspaceRoots = []string{allowed}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	current := h.workspaces()
	if current == nil || len(current.ListRegistrableRoots()) != 1 || calls != 2 {
		t.Fatal("safe saved roots unavailable")
	}
}

func TestWorkspaceV2MetadataUsesLocalAuthorityAndOneAtomicAction(t *testing.T) {
	f := newAuthFixture(t, true)
	token, csrf := loginFixture(t, f, "")
	var tick atomic.Int64
	f.boundary.now = func() time.Time { return time.Now().Add(time.Duration(tick.Load()) * time.Second) }
	entry := workspace.Attachment{SubjectID: "owner", ID: "metadata-work", CanonicalRoot: f.fileRoot, ProviderID: "private-provider-canary", FileDevice: "1", FileInode: "2", DisplayName: "Before"}
	if err := f.store.Presentation().CreateAttachment(t.Context(), entry); err != nil {
		t.Fatal(err)
	}
	client := gulv2connect.NewWorkspaceServiceClient(f.server.Client(), f.server.URL)
	for _, q := range []*pb.WorkspaceServiceUpdateRequest{
		{WorkspaceId: entry.ID},
		{WorkspaceId: entry.ID, DisplayName: func() *string { v := "partial"; return &v }(), Favorite: func() *bool { v := true; return &v }()},
	} {
		tick.Add(1)
		_, err := client.Update(t.Context(), authHeaders(f, q, token, csrf))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatal("invalid metadata patch", err)
		}
	}
	unchanged, err := f.store.Presentation().Workspace(t.Context(), "owner", entry.ID)
	if err != nil || unchanged.DisplayName != "Before" || unchanged.Favorite {
		t.Fatal("partial metadata patch committed", err)
	}
	name, flag := "After 한글", true
	for _, q := range []*pb.WorkspaceServiceUpdateRequest{
		{WorkspaceId: entry.ID, DisplayName: &name}, {WorkspaceId: entry.ID, Favorite: &flag}, {WorkspaceId: entry.ID, Hidden: &flag},
	} {
		tick.Add(1)
		if _, err := client.Update(t.Context(), authHeaders(f, q, token, csrf)); err != nil {
			t.Fatal("offline local metadata refused", err)
		}
	}
	list, err := client.List(t.Context(), authHeaders(f, &pb.WorkspaceServiceListRequest{}, token, csrf))
	if err != nil || len(list.Msg.Workspaces) != 1 || list.Msg.Workspaces[0].DisplayName != name || !list.Msg.Workspaces[0].Favorite || !list.Msg.Workspaces[0].Hidden {
		t.Fatal("metadata projection", list, err)
	}
	data, err := protojson.Marshal(list.Msg)
	if err != nil || strings.Contains(string(data), f.fileRoot) || strings.Contains(string(data), "private-provider-canary") {
		t.Fatal("private workspace authority leaked")
	}
	tick.Add(1)
	if _, err := client.Remove(t.Context(), authHeaders(f, &pb.WorkspaceServiceRemoveRequest{WorkspaceId: entry.ID}, token, csrf)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.fileRoot); err != nil {
		t.Fatal("local metadata removal changed original folder", err)
	}
}

func TestWorkspaceErrorRetainsTypedProviderBlockers(t *testing.T) {
	for _, row := range []struct {
		err  error
		code pb.ErrorCode
	}{
		{workspace.ErrWorkspaceUninitialized, pb.ErrorCode_ERROR_CODE_WORKSPACE_NOT_PROVISIONED},
		{workspace.ErrProfileMissing, pb.ErrorCode_ERROR_CODE_PROFILE_MISSING},
		{workspace.ErrProfileServerUnavailable, pb.ErrorCode_ERROR_CODE_PROFILE_SERVER_UNAVAILABLE},
		{workspace.ErrWorkspaceBlocked, pb.ErrorCode_ERROR_CODE_PROVIDER_BLOCKED},
	} {
		assertWorkspaceError(t, workspaceError(row.err), connect.CodeFailedPrecondition, row.code, pb.ActionClass_ACTION_CLASS_OPERATOR_REPAIR)
	}
}
