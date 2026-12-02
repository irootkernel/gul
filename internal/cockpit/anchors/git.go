package anchors

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

type GitRefs struct {
	Repo     Ref
	Worktree Ref
}

type Discovery struct {
	GitRefs
	Worktrees []Ref
}

var errDirectoryIdentity = errors.New("anchor directory identity unavailable")

// DirectoryPath resolves the live path of an open directory and checks that
// the path still names the same directory. Use it only for local verification.
func DirectoryPath(root *os.File) (string, error) {
	if root == nil {
		return "", errDirectoryIdentity
	}
	info, err := root.Stat()
	if err != nil || !info.IsDir() {
		return "", errDirectoryIdentity
	}
	path, err := descriptorPath(root)
	if err != nil || !filepath.IsAbs(path) {
		return "", errDirectoryIdentity
	}
	live, err := os.Stat(path)
	if err != nil || !os.SameFile(info, live) {
		return "", errDirectoryIdentity
	}
	if trimmed := strings.TrimRight(path, "/"); trimmed != "" {
		return trimmed, nil
	}
	return "/", nil
}

func canonicalDirectory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errDirectoryIdentity
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", errDirectoryIdentity
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	return DirectoryPath(file)
}

func gitLine(output []byte) string {
	return string(bytes.TrimSuffix(output, []byte{'\n'}))
}

type gitDirectories struct {
	common string
	top    string
}

func pathRef(kind, path string) Ref {
	hash := sha256.Sum256([]byte(path))
	return Ref("aq:git:" + kind + ":" + hex.EncodeToString(hash[:]))
}

func (dirs gitDirectories) refs() GitRefs {
	return GitRefs{Repo: pathRef("repo", dirs.common), Worktree: pathRef("worktree", dirs.top)}
}

func (git gitCommand) directories(ctx context.Context, dir string) (gitDirectories, error) {
	inside, err := git.run(ctx, dir, gitPathLimit, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return gitDirectories{}, err
	}
	if inside.status == 128 && bytes.HasPrefix(inside.stderr, []byte("fatal: not a git repository")) {
		return gitDirectories{}, nil
	}
	switch {
	case inside.status != 0:
		return gitDirectories{}, errGitFailed
	case string(inside.stdout) == "false\n":
		return gitDirectories{}, nil
	case string(inside.stdout) != "true\n":
		return gitDirectories{}, errGitFailed
	}
	top, err := git.directory(ctx, dir, "--show-toplevel")
	if err != nil {
		return gitDirectories{}, err
	}
	common, err := git.directory(ctx, dir, "--git-common-dir")
	if err != nil {
		return gitDirectories{}, err
	}
	return gitDirectories{top: top, common: common}, nil
}

func (git gitCommand) directory(ctx context.Context, dir, option string) (string, error) {
	result, err := git.run(ctx, dir, gitPathLimit, "rev-parse", "--path-format=absolute", option)
	if err != nil {
		return "", err
	}
	if result.status != 0 || !bytes.HasSuffix(result.stdout, []byte{'\n'}) {
		return "", errGitFailed
	}
	return canonicalDirectory(gitLine(result.stdout))
}

func (git gitCommand) workspace(ctx context.Context, root *os.File, path string) (gitDirectories, error) {
	dirs, err := git.directories(ctx, path)
	if err != nil || dirs.top == "" {
		return dirs, err
	}
	live, err := DirectoryPath(root)
	if err != nil || live != path {
		return gitDirectories{}, errDirectoryIdentity
	}
	if live != dirs.top && !strings.HasPrefix(live, strings.TrimSuffix(dirs.top, "/")+"/") {
		return gitDirectories{}, errDirectoryIdentity
	}
	return dirs, nil
}

// Discover returns the registered root's Git refs and the live worktrees of
// its repository in Git's discovery order.
func Discover(parent context.Context, root *os.File) (Discovery, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	path, err := DirectoryPath(root)
	if err != nil {
		return Discovery{}, err
	}
	git, err := newGitCommand()
	if err != nil {
		return Discovery{}, err
	}
	dirs, err := git.workspace(ctx, root, path)
	if err != nil || dirs.top == "" {
		return Discovery{}, err
	}
	list, err := git.run(ctx, path, gitListLimit, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return Discovery{}, err
	}
	if list.status != 0 {
		return Discovery{}, errGitFailed
	}
	worktrees, err := git.worktrees(ctx, dirs.common, string(list.stdout))
	if err != nil {
		return Discovery{}, err
	}
	if live, err := DirectoryPath(root); err != nil || live != path {
		return Discovery{}, errDirectoryIdentity
	}
	refs := dirs.refs()
	if !slices.Contains(worktrees, refs.Worktree) {
		worktrees = append(worktrees, refs.Worktree)
	}
	return Discovery{GitRefs: refs, Worktrees: worktrees}, nil
}

func (git gitCommand) worktrees(ctx context.Context, common, list string) ([]Ref, error) {
	var refs []Ref
	seen := make(map[Ref]bool)
	for list != "" {
		record, rest, ok := strings.Cut(list, "\x00\x00")
		if !ok {
			return nil, errGitFailed
		}
		list = rest
		entry, rest, _ := strings.Cut(record, "\x00")
		path, ok := strings.CutPrefix(entry, "worktree ")
		if !ok || excludedWorktree(rest) {
			continue
		}
		canonical, err := canonicalDirectory(path)
		if err != nil {
			continue
		}
		dirs, err := git.directories(ctx, canonical)
		if errors.Is(err, errDirectoryIdentity) || errors.Is(err, errGitFailed) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if dirs.top == canonical && dirs.common == common {
			ref := pathRef("worktree", dirs.top)
			if !seen[ref] {
				seen[ref] = true
				refs = append(refs, ref)
			}
		}
	}
	return refs, ctx.Err()
}

func excludedWorktree(fields string) bool {
	for field := range strings.SplitSeq(fields, "\x00") {
		key, _, _ := strings.Cut(field, " ")
		if key == "bare" || key == "prunable" {
			return true
		}
	}
	return false
}
