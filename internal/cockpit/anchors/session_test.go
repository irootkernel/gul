package anchors

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSessionRefsReadsLiveHEADWithoutListingWorktrees(t *testing.T) {
	dir := t.TempDir()
	initRepository(t, dir)
	first := fixtureCommit(t, dir, "first")
	second := fixtureCommit(t, dir, "second")
	fixtureGit(t, dir, "checkout", "-q", "--detach", first)
	root := openFixture(t, dir)
	path := diskFixturePath(t, dir)
	want := []Ref{
		expectedPathRef("repo", filepath.Join(path, ".git")),
		expectedPathRef("worktree", path),
		Ref("aq:git:commit:" + first),
		"aq:aquarium:task:E18-T9",
		"aq:aquarium:epic:E18",
	}
	roadmap := RoadmapAnchors{TaskID: "E18-T9", EpicID: "E18"}
	realGit, err := newGitCommand()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANCHOR_TEST_GIT", realGit.binary)
	testGitScript(t, `if [ "$1" = --no-optional-locks ] && [ "$8" = worktree ]; then exit 5; fi
exec "$ANCHOR_TEST_GIT" "$@"
`)
	got, err := SessionRefs(t.Context(), root, roadmap)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("first session refs = %v, want %v: %v", got, want, err)
	}
	// Change HEAD through the real Git with the directory descriptor held open.
	fixtureGit(t, dir, "checkout", "-q", "main")
	want[2] = Ref("aq:git:commit:" + second)
	got, err = SessionRefs(t.Context(), root, roadmap)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("updated session refs = %v, want %v: %v", got, want, err)
	}

	other := t.TempDir()
	initRepository(t, other)
	otherRefs, err := SessionRefs(t.Context(), openFixture(t, other), roadmap)
	if err != nil || len(otherRefs) != 4 || otherRefs[0] == want[0] || !slices.Equal(otherRefs[2:], want[3:]) {
		t.Fatalf("roadmap refs were not scoped by their own repo: %v, %v", otherRefs, err)
	}
}

func TestSessionRefsUnbornAndNonGit(t *testing.T) {
	dir := t.TempDir()
	initRepository(t, dir)
	roadmap := RoadmapAnchors{TaskID: "E18-T9", EpicID: "E18"}
	path := diskFixturePath(t, dir)
	want := []Ref{
		expectedPathRef("repo", filepath.Join(path, ".git")),
		expectedPathRef("worktree", path),
		"aq:aquarium:task:E18-T9",
		"aq:aquarium:epic:E18",
	}
	got, err := SessionRefs(t.Context(), openFixture(t, dir), roadmap)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("unborn session refs = %v, want %v: %v", got, want, err)
	}
	got, err = SessionRefs(t.Context(), openFixture(t, t.TempDir()), roadmap)
	if err != nil || len(got) != 0 {
		t.Errorf("non-Git session refs = %v: %v", got, err)
	}
}

func TestSessionRefsRejectsMissingHEADObject(t *testing.T) {
	for _, mode := range []string{"attached", "detached"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			initRepository(t, dir)
			commit := fixtureCommit(t, dir, "missing commit")
			if mode == "detached" {
				fixtureGit(t, dir, "checkout", "-q", "--detach", commit)
			}
			object := filepath.Join(dir, ".git", "objects", commit[:2], commit[2:])
			if err := os.Remove(object); err != nil {
				t.Fatalf("remove loose commit fixture: %v", err)
			}
			got, err := SessionRefs(t.Context(), openFixture(t, dir), RoadmapAnchors{})
			if !errors.Is(err, errGitHead) || len(got) != 0 || strings.Contains(err.Error(), commit) {
				t.Fatalf("missing commit returned %v: %v", got, err)
			}
		})
	}
}

func TestSessionRefsRejectsBrokenBranchAndMalformedRoadmap(t *testing.T) {
	dir := t.TempDir()
	initRepository(t, dir)
	root := openFixture(t, dir)
	for _, roadmap := range []RoadmapAnchors{{TaskID: "bad/task"}, {EpicID: "bad:epic"}} {
		if got, err := SessionRefs(t.Context(), root, roadmap); !errors.Is(err, errInvalidRef) || len(got) != 0 {
			t.Errorf("malformed roadmap returned %v: %v", got, err)
		}
	}
	branch := filepath.Join(dir, ".git", "refs", "heads", "main")
	for _, content := range []string{"broken\n", "ref: refs/heads/dangling\n"} {
		if err := os.WriteFile(branch, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := SessionRefs(t.Context(), root, RoadmapAnchors{}); !errors.Is(err, errGitHead) || len(got) != 0 {
			t.Errorf("broken HEAD branch returned %v: %v", got, err)
		}
	}
}
