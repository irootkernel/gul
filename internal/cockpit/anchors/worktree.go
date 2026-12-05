package anchors

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// FileID is the local identity of a directory. It is never a browser selector.
type FileID struct {
	Device uint64
	Inode  uint64
}

func DirectoryID(path string) (FileID, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return FileID{}, errDirectoryIdentity
	}
	stat := info.Sys().(*syscall.Stat_t)
	return FileID{Device: uint64(stat.Dev), Inode: stat.Ino}, nil
}

type WorktreeBinding struct {
	Root     string
	RootID   FileID
	admin    string
	adminID  FileID
	common   string
	commonID FileID
}

func bindWorktree(root, common string) (WorktreeBinding, error) {
	rootID, err := DirectoryID(root)
	if err != nil {
		return WorktreeBinding{}, err
	}
	admin, actual, err := gitMetadataPaths(root)
	if err != nil || common != actual {
		return WorktreeBinding{}, errDirectoryIdentity
	}
	adminID, err := DirectoryID(admin)
	if err != nil {
		return WorktreeBinding{}, err
	}
	commonID, err := DirectoryID(common)
	if err != nil {
		return WorktreeBinding{}, err
	}
	return WorktreeBinding{Root: root, RootID: rootID, admin: admin, adminID: adminID, common: common, commonID: commonID}, nil
}

// PrivatePaths returns the local paths a browser label must never disclose.
func (b WorktreeBinding) PrivatePaths() []string { return []string{b.Root, b.admin, b.common} }

func (b WorktreeBinding) SameRepository(other WorktreeBinding) bool {
	return b.common != "" && b.common == other.common && b.commonID == other.commonID
}

// Valid rechecks the physical worktree and its Git common directory without
// starting Git. Gitfiles and commondir values may contain relative paths.
func (b WorktreeBinding) Valid() bool {
	rootID, err := DirectoryID(b.Root)
	if err != nil || rootID != b.RootID {
		return false
	}
	admin, common, err := gitMetadataPaths(b.Root)
	if err != nil || admin != b.admin || common != b.common {
		return false
	}
	adminID, err := DirectoryID(admin)
	if err != nil || adminID != b.adminID {
		return false
	}
	commonID, err := DirectoryID(common)
	return err == nil && commonID == b.commonID
}

func gitMetadataPaths(root string) (admin, common string, err error) {
	gitdir := filepath.Join(root, ".git")
	info, err := os.Lstat(gitdir)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		gitfile, err := gitMetadata(gitdir)
		path, ok := strings.CutPrefix(gitfile, "gitdir: ")
		if err != nil || !ok || path == "" {
			return "", "", errDirectoryIdentity
		}
		gitdir = relativeGitPath(root, path)
	}
	admin, err = canonicalDirectory(gitdir)
	if err != nil {
		return "", "", err
	}
	path, err := gitMetadata(filepath.Join(admin, "commondir"))
	if os.IsNotExist(err) {
		return admin, admin, nil
	}
	if err != nil || path == "" {
		return "", "", errDirectoryIdentity
	}
	common, err = canonicalDirectory(relativeGitPath(admin, path))
	return admin, common, err
}

func relativeGitPath(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return base + string(filepath.Separator) + path
}

func gitMetadata(path string) (string, error) {
	// Nonblocking, no symlink following, and bounded even for a file changed
	// after open. Only regular metadata files are accepted.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errDirectoryIdentity
	}
	raw, err := io.ReadAll(io.LimitReader(file, gitPathLimit+1))
	if err != nil || int64(len(raw)) > gitPathLimit || strings.ContainsRune(string(raw), 0) {
		return "", errDirectoryIdentity
	}
	return strings.TrimRight(string(raw), "\r\n"), nil
}

func ParseWorktreeRef(raw string) (Ref, error) {
	ref, err := ParseRef(raw)
	if err != nil || !strings.HasPrefix(raw, "aq:git:worktree:") {
		return "", errInvalidRef
	}
	return ref, nil
}
