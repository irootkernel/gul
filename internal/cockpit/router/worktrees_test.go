package router

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/domain"
)

func TestWorktreeRequestsFailBeforeDispatch(t *testing.T) {
	ref := "aq:git:worktree:" + strings.Repeat("a", 64)
	var calls int
	r := NewWithWorktrees(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		t.Fatal("request resolved without worktree scope")
		return Target{}, nil
	}, func(_ context.Context, _ domain.ToolID, _ string, got anchors.Ref, remote bool) (Target, error) {
		calls++
		if string(got) != ref || !remote {
			t.Fatalf("wrong worktree binding: %s remote=%t", got, remote)
		}
		return Target{}, clirunner.ErrTarget
	}, func(context.Context, domain.ToolID, string, bool) (Worktrees, error) {
		t.Fatal("unauthorized inventory dispatch")
		return Worktrees{}, nil
	})
	remote := access(Remote, time.Time{})
	input := Input{Request: Request{Tool: domain.ToolPodway, Workspace: "workspace", Operation: "archive show", WorktreeRef: ref}}
	if _, failure := r.Download(t.Context(), remote, input); failure == nil || calls != 0 {
		t.Fatalf("download accepted a worktree ref: %+v", failure)
	}
	input.Tool = domain.ToolMulgae
	if _, failure := r.Invoke(t.Context(), remote, input); failure == nil || calls != 0 {
		t.Fatalf("Mulgae accepted a worktree ref: %+v", failure)
	}
	input.Tool, input.WorktreeRef = domain.ToolPodway, "aq:git:repo:"+strings.Repeat("a", 64)
	if _, failure := r.Invoke(t.Context(), remote, input); failure == nil || calls != 0 {
		t.Fatalf("non-worktree ref reached resolution: %+v", failure)
	}
	input.WorktreeRef = ref
	for i, tool := range []domain.ToolID{domain.ToolPodway, domain.ToolGaori} {
		input.Tool = tool
		if _, failure := r.Invoke(t.Context(), remote, input); failure == nil || calls != i+1 {
			t.Fatalf("%s did not use worktree resolution: %+v", tool, failure)
		}
	}
	input.Workspace, input.WorktreeRef = "", ""
	if _, failure := r.Invoke(t.Context(), remote, input); failure == nil || calls != 2 {
		t.Fatalf("Gaori read without an authorized Workspace reached resolution: %+v", failure)
	}
	if _, failure := r.ListWorktrees(t.Context(), Access{}, domain.ToolPodway, "workspace"); failure == nil {
		t.Fatal("unauthenticated inventory request passed")
	}
}
