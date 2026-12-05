package contracts

import "testing"

func TestWorktreeBranchLabelsExcludePathCanaries(t *testing.T) {
	paths := []string{"/private/tmp/gui-canary"}
	for _, name := range []string{
		"branch/%2Fprivate%2Ftmp%2Funknown-path", "prefix/private/tmp/gui-canary", "private/tmp/gui-canary", "feat/%2Fprivate%2Ftmp%2Fgui-canary",
		"%252Fprivate%252Ftmp%252Fgui-canary", "has\u0001control",
	} {
		if label := WorktreeBranchLabel(name, paths); label != "" {
			t.Fatalf("private name %q exposed as %q", name, label)
		}
	}
	if label := WorktreeBranchLabel("feat/worktree", paths); label != "feat/worktree" {
		t.Fatalf("safe hierarchical branch changed: %q", label)
	}
}
