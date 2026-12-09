package router

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/domain"
)

func TestListWorkspaceRefs(t *testing.T) {
	ref := anchors.Ref("aq:git:repo:" + strings.Repeat("a", 64))
	var calls int
	var result error
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		t.Fatal("Workspace refs resolved a tool")
		return Target{}, nil
	}).WithWorkspaceRefs(func(context.Context) (WorkspaceRefs, error) {
		calls++
		if result != nil {
			return WorkspaceRefs{}, result
		}
		return WorkspaceRefs{Workspaces: []WorkspaceRef{{Workspace: "ws", DisplayName: "A", RepoRef: ref}}, UnresolvedCount: 1}, nil
	})
	for _, ingress := range []Ingress{Local, Desktop, Remote} {
		got, failure := r.ListWorkspaceRefs(t.Context(), access(ingress, time.Time{}))
		if failure != nil || len(got.Workspaces) != 1 || got.Workspaces[0].RepoRef != ref || got.UnresolvedCount != 1 {
			t.Fatalf("%s: %+v %+v", ingress, got, failure)
		}
	}
	if calls != 3 {
		t.Fatalf("%d hook calls", calls)
	}

	library := access(DesktopLibrary, time.Time{})
	if _, failure := r.ListWorkspaceRefs(t.Context(), library); failure == nil || failure.Status != http.StatusForbidden {
		t.Fatalf("Library ingress: %+v", failure)
	}
	broken := access(Remote, time.Time{})
	broken.Current = func(context.Context) (Identity, error) { return Identity{}, errors.New("revoked") }
	if _, failure := r.ListWorkspaceRefs(t.Context(), broken); failure == nil || failure.Status != http.StatusForbidden {
		t.Fatalf("identity failure: %+v", failure)
	}
	if _, failure := r.ListWorkspaceRefs(t.Context(), Access{}); failure == nil || failure.Status != http.StatusForbidden {
		t.Fatalf("missing ingress: %+v", failure)
	}
	if calls != 3 {
		t.Fatalf("a denied request reached the hook: %d calls", calls)
	}

	if _, failure := New(nil).ListWorkspaceRefs(t.Context(), access(Local, time.Time{})); failure == nil || failure.Status != http.StatusForbidden {
		t.Fatalf("nil hook: %+v", failure)
	}
	for err, status := range map[error]int{
		clirunner.ErrRemote:       http.StatusForbidden,
		errors.New("persistence"): http.StatusBadGateway,
	} {
		result = err
		if _, failure := r.ListWorkspaceRefs(t.Context(), access(Remote, time.Time{})); failure == nil || failure.Status != status {
			t.Fatalf("%v: %+v", err, failure)
		}
	}

	result = nil
	empty := New(nil).WithWorkspaceRefs(func(context.Context) (WorkspaceRefs, error) { return WorkspaceRefs{}, nil })
	if got, failure := empty.ListWorkspaceRefs(t.Context(), access(Local, time.Time{})); failure != nil || got.Workspaces == nil {
		t.Fatalf("empty list must encode as []: %+v %+v", got, failure)
	}
}
