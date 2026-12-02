package anchors

import (
	"context"
	"errors"
	"os"
	"strings"
)

type RoadmapAnchors struct {
	TaskID string
	EpicID string
}

var errGitHead = errors.New("git HEAD commit unavailable")

// SessionRefs reads live Git refs and appends optional repository-scoped
// roadmap refs. Workspaces outside a worktree supply an empty ref list.
func SessionRefs(parent context.Context, root *os.File, roadmap RoadmapAnchors) ([]Ref, error) {
	var roadmapRefs []Ref
	for _, anchor := range []struct{ kind, id string }{{"task", roadmap.TaskID}, {"epic", roadmap.EpicID}} {
		if anchor.id == "" {
			continue
		}
		ref, err := ParseRef("aq:aquarium:" + anchor.kind + ":" + anchor.id)
		if err != nil {
			return nil, err
		}
		roadmapRefs = append(roadmapRefs, ref)
	}
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	path, err := DirectoryPath(root)
	if err != nil {
		return nil, err
	}
	git, err := newGitCommand()
	if err != nil {
		return nil, err
	}
	dirs, err := git.workspace(ctx, root, path)
	if err != nil || dirs.top == "" {
		return nil, err
	}
	commit, err := git.head(ctx, path)
	if err != nil {
		return nil, err
	}
	if live, err := DirectoryPath(root); err != nil || live != path {
		return nil, errDirectoryIdentity
	}
	gitRefs := dirs.refs()
	refs := []Ref{gitRefs.Repo, gitRefs.Worktree}
	if commit != "" {
		refs = append(refs, commit)
	}
	return append(refs, roadmapRefs...), nil
}

func (git gitCommand) head(ctx context.Context, path string) (Ref, error) {
	head, err := git.run(ctx, path, gitHeadLimit, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if head.status == 0 {
		return ParseRef("aq:git:commit:" + gitLine(head.stdout))
	}
	target, err := git.run(ctx, path, gitPathLimit, "symbolic-ref", "--no-recurse", "-q", "HEAD")
	if err != nil {
		return "", err
	}
	branch := gitLine(target.stdout)
	if target.status != 0 || !strings.HasPrefix(branch, "refs/heads/") {
		return "", errGitHead
	}
	format, err := git.run(ctx, path, gitHeadLimit, "check-ref-format", branch)
	if err != nil {
		return "", err
	}
	if format.status != 0 {
		return "", errGitHead
	}
	exact, err := git.run(ctx, path, gitHeadLimit, "show-ref", "--verify", "--quiet", "--", branch)
	if err != nil {
		return "", err
	}
	if exact.status != 1 || len(exact.stderr) != 0 {
		return "", errGitHead
	}
	// The Git 2.39-compatible exact lookup can also report status 1 for a
	// broken ref. Rev-parse diagnoses broken refs and dangling symbolic refs.
	lookup, err := git.run(ctx, path, gitPathLimit, "rev-parse", "--verify", "--quiet", "--end-of-options", branch)
	if err != nil {
		return "", err
	}
	if (lookup.status != 0 && lookup.status != 1) || len(lookup.stderr) != 0 {
		return "", errGitHead
	}
	return "", nil
}
