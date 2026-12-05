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

// Discover returns the registered root's Git refs and its live worktree refs.
func Discover(parent context.Context, root *os.File) (Discovery, error) {
	inventory, err := discover(parent, root, false)
	if err != nil {
		return Discovery{}, err
	}
	refs := Discovery{GitRefs: inventory.GitRefs}
	for _, row := range inventory.Rows {
		refs.Worktrees = append(refs.Worktrees, row.Ref)
	}
	if refs.Worktree != "" && !slices.Contains(refs.Worktrees, refs.Worktree) {
		refs.Worktrees = append(refs.Worktrees, refs.Worktree)
	}
	return refs, nil
}

type Worktree struct {
	Ref      Ref
	Binding  WorktreeBinding
	Branch   string
	HeadOID  string
	Detached bool
	Primary  bool
}

type Inventory struct {
	GitRefs
	Rows    []Worktree
	Current Worktree
}

// ListWorktrees returns the live CLI-addressable checkouts in Git's order.
func ListWorktrees(parent context.Context, root *os.File) (Inventory, error) {
	return discover(parent, root, true)
}

// CurrentWorktree resolves the checkout containing the attachment without
// enumerating sibling worktrees.
func CurrentWorktree(parent context.Context, root *os.File) (Worktree, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	_, path, dirs, err := workspaceDirectories(ctx, root)
	if err != nil || dirs.top == "" {
		return Worktree{}, err
	}
	binding, err := bindWorktree(dirs.top, dirs.common)
	if err != nil {
		return Worktree{}, errDirectoryIdentity
	}
	if live, err := DirectoryPath(root); err != nil || live != path {
		return Worktree{}, errDirectoryIdentity
	}
	return Worktree{Ref: dirs.refs().Worktree, Binding: binding}, nil
}

func workspaceDirectories(ctx context.Context, root *os.File) (gitCommand, string, gitDirectories, error) {
	path, err := DirectoryPath(root)
	if err != nil {
		return gitCommand{}, "", gitDirectories{}, err
	}
	git, err := newGitCommand()
	if err != nil {
		return gitCommand{}, "", gitDirectories{}, err
	}
	dirs, err := git.workspace(ctx, root, path)
	return git, path, dirs, err
}

func discover(parent context.Context, root *os.File, inventory bool) (Inventory, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	git, path, dirs, err := workspaceDirectories(ctx, root)
	if err != nil || dirs.top == "" {
		return Inventory{}, err
	}
	var current WorktreeBinding
	if inventory {
		current, err = bindWorktree(dirs.top, dirs.common)
		if err != nil {
			return Inventory{}, err
		}
	}
	list, err := git.run(ctx, path, gitListLimit, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return Inventory{}, err
	}
	if list.status != 0 {
		return Inventory{}, errGitFailed
	}
	rows, err := git.worktrees(ctx, dirs.common, current.commonID, string(list.stdout), inventory)
	if err != nil {
		return Inventory{}, err
	}
	if live, err := DirectoryPath(root); err != nil || live != path || inventory && !current.Valid() {
		return Inventory{}, errDirectoryIdentity
	}
	refs := dirs.refs()
	return Inventory{GitRefs: refs, Rows: rows, Current: Worktree{Ref: refs.Worktree, Binding: current}}, nil
}

func (git gitCommand) worktrees(ctx context.Context, common string, commonID FileID, list string, inventory bool) ([]Worktree, error) {
	var rows []Worktree
	seen := make(map[Ref]bool)
	for primary := true; list != ""; primary = false {
		record, rest, ok := strings.Cut(list, "\x00\x00")
		if !ok {
			return nil, errGitFailed
		}
		list = rest
		entry, fields, _ := strings.Cut(record, "\x00")
		path, ok := strings.CutPrefix(entry, "worktree ")
		if !ok || excludedWorktree(fields) || inventory && strings.ContainsAny(path, "\r\n") {
			continue
		}
		canonical, err := canonicalDirectory(path)
		if err != nil || inventory && strings.ContainsAny(canonical, "\r\n") {
			continue
		}
		var binding WorktreeBinding
		if inventory {
			binding, err = bindWorktree(canonical, common)
			if err != nil || binding.commonID != commonID {
				continue
			}
		}
		dirs, err := git.directories(ctx, canonical)
		if errors.Is(err, errDirectoryIdentity) || errors.Is(err, errGitFailed) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ref := pathRef("worktree", canonical)
		if dirs.top != canonical || dirs.common != common || seen[ref] {
			continue
		}
		row := Worktree{Ref: ref, Binding: binding, Primary: primary}
		if inventory {
			if err := git.worktreeLabels(ctx, canonical, fields, &row); err != nil {
				return nil, err
			}
		}
		if inventory && !binding.Valid() {
			continue
		}
		seen[ref] = true
		rows = append(rows, row)
	}
	return rows, ctx.Err()
}

func (git gitCommand) worktreeLabels(ctx context.Context, path, fields string, row *Worktree) error {
	for field := range strings.SplitSeq(fields, "\x00") {
		key, value, _ := strings.Cut(field, " ")
		switch key {
		case "HEAD":
			if _, err := ParseRef("aq:git:commit:" + value); err == nil && strings.Trim(value, "0") != "" {
				row.HeadOID = value
			}
		case "branch":
			if branch, ok := strings.CutPrefix(value, "refs/heads/"); ok && branch != "" {
				result, err := git.run(ctx, path, gitHeadLimit, "check-ref-format", value)
				if err != nil {
					return err
				}
				if result.status == 0 {
					row.Branch = branch
				}
			}
		case "detached":
			row.Detached = true
		}
	}
	return nil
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
