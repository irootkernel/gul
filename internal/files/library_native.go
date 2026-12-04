package files

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"golang.org/x/sys/unix"
)

var (
	ErrNativeEmptyDirectory = errors.New("empty directory cannot be imported")
	ErrNativeSaveConflict   = errors.New("destination already exists")
	ErrNativeSaveIntegrity  = errors.New("download integrity check failed")
)

const nativeDirectoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

func protectedNativePath(absolute string, directory bool, extra []string) bool {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return true
	}
	home := account.HomeDir
	roots := []string{filepath.Join(home, ".dolgorae"), filepath.Join(home, ".sorage"),
		filepath.Join(home, ".haepari"), filepath.Join(home, "Library/Application Support/Gul"),
		filepath.Join(home, "Library/Application Support/Haeryong")}
	roots = append(roots, extra...)
	for _, root := range roots {
		if root == "" {
			continue
		}
		// macOS system data is also addressable via the APFS data volume.
		name := strings.ToLower(strings.TrimPrefix(absolute, "/System/Volumes/Data"))
		blocked := strings.ToLower(strings.TrimPrefix(root, "/System/Volumes/Data"))
		if name == blocked || strings.HasPrefix(name, blocked+"/") ||
			directory && strings.HasPrefix(blocked, strings.TrimSuffix(name, "/")+"/") {
			return true
		}
	}
	return false
}

// openNativeDirectory walks from /, declining symlinks at each component.
func openNativeDirectory(absolute string) (*os.File, error) {
	if !filepath.IsAbs(absolute) || filepath.Clean(absolute) != absolute {
		return nil, ErrPathUnavailable
	}
	fd, err := unix.Open("/", nativeDirectoryFlags, 0)
	if err != nil {
		return nil, err
	}
	for _, component := range strings.Split(strings.TrimPrefix(absolute, "/"), "/") {
		if component == "" {
			continue
		}
		var before, opened unix.Stat_t
		if err := unix.Fstatat(fd, component, &before, unix.AT_SYMLINK_NOFOLLOW); err != nil || before.Mode&unix.S_IFMT != unix.S_IFDIR {
			unix.Close(fd)
			return nil, ErrPathUnavailable
		}
		next, err := unix.Openat(fd, component, nativeDirectoryFlags, 0)
		_ = unix.Close(fd)
		if err != nil {
			return nil, err
		}
		if unix.Fstat(next, &opened) != nil || before.Dev != opened.Dev || before.Ino != opened.Ino {
			unix.Close(next)
			return nil, ErrPathUnavailable
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), absolute), nil
}

func currentNativeDirectory(directory *os.File) bool {
	current, err := openNativeDirectory(directory.Name())
	if err != nil {
		return false
	}
	defer current.Close()
	a, err := directory.Stat()
	b, otherErr := current.Stat()
	return err == nil && otherErr == nil && os.SameFile(a, b)
}

type NativeImportTree struct {
	root     *os.File
	rootStat unix.Stat_t
	files    []nativeImportEntry
	dirs     []nativeImportEntry
}

type nativeImportEntry struct {
	path string
	stat unix.Stat_t
}

func ScanNativeImport(ctx context.Context, absolute string, private []string) (*NativeImportTree, error) {
	if protectedNativePath(absolute, true, private) {
		return nil, ErrPathUnavailable
	}
	root, err := openNativeDirectory(absolute)
	if err != nil {
		return nil, err
	}
	tree := &NativeImportTree{root: root}
	if err := unix.Fstat(int(root.Fd()), &tree.rootStat); err != nil {
		root.Close()
		return nil, err
	}
	if err := tree.scan(ctx, root, ""); err != nil {
		tree.Close()
		return nil, err
	}
	if !tree.current(ctx) {
		tree.Close()
		return nil, ErrPathUnavailable
	}
	return tree, nil
}

func (t *NativeImportTree) Close() error { return t.root.Close() }

func (t *NativeImportTree) scan(ctx context.Context, directory *os.File, prefix string) error {
	entries, err := directory.ReadDir(-1)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return ErrNativeEmptyDirectory
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		relative := path.Join(prefix, entry.Name())
		if !contracts.ConsolePage(relative) || privateComponent(relative) ||
			slices.Contains([]string{".sorage", ".haepari"}, strings.ToLower(entry.Name())) {
			return ErrPathUnavailable
		}
		var expected unix.Stat_t
		if err := unix.Fstatat(int(directory.Fd()), entry.Name(), &expected, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return err
		}
		switch expected.Mode & unix.S_IFMT {
		case unix.S_IFDIR:
			fd, err := unix.Openat(int(directory.Fd()), entry.Name(), nativeDirectoryFlags, 0)
			if err != nil {
				return err
			}
			child := os.NewFile(uintptr(fd), relative)
			if !sameNativeStat(child, expected) {
				child.Close()
				return ErrPathUnavailable
			}
			t.dirs = append(t.dirs, nativeImportEntry{relative, expected})
			err = t.scan(ctx, child, relative)
			child.Close()
			if err != nil {
				return err
			}
		case unix.S_IFREG:
			if expected.Nlink != 1 || expected.Size < 0 {
				return ErrPathUnavailable
			}
			t.files = append(t.files, nativeImportEntry{relative, expected})
		default:
			return ErrPathUnavailable
		}
	}
	return nil
}

func sameNativeStat(f *os.File, expected unix.Stat_t) bool {
	var actual unix.Stat_t
	return unix.Fstat(int(f.Fd()), &actual) == nil && actual.Dev == expected.Dev && actual.Ino == expected.Ino &&
		actual.Mode == expected.Mode && actual.Nlink == expected.Nlink && actual.Size == expected.Size &&
		actual.Uid == expected.Uid && actual.Gid == expected.Gid && actual.Mtim == expected.Mtim && actual.Ctim == expected.Ctim
}

func (t *NativeImportTree) open(relative string, directory bool) (*os.File, error) {
	components := strings.Split(relative, "/")
	parent := int(t.root.Fd())
	for i, part := range components {
		flags := nativeDirectoryFlags
		if !directory && i == len(components)-1 {
			flags = unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		}
		next, err := unix.Openat(parent, part, flags, 0)
		if i != 0 {
			_ = unix.Close(parent)
		}
		if err != nil {
			return nil, err
		}
		parent = next
	}
	return os.NewFile(uintptr(parent), relative), nil
}

func (t *NativeImportTree) current(ctx context.Context) bool {
	if ctx.Err() != nil || !currentNativeDirectory(t.root) || !sameNativeStat(t.root, t.rootStat) {
		return false
	}
	for _, row := range t.dirs {
		child, err := t.open(row.path, true)
		if err != nil {
			return false
		}
		ok := sameNativeStat(child, row.stat)
		child.Close()
		if !ok {
			return false
		}
	}
	return true
}

// Stream calls put with one chunk in flight. The buffer belongs to this
// function and is reused only after put has returned its acknowledgment.
func (t *NativeImportTree) Stream(ctx context.Context, put func(string, int64, int64, []byte) error) error {
	buffer := make([]byte, 1<<20)
	for _, row := range t.files {
		if ctx.Err() != nil || !currentNativeDirectory(t.root) {
			return ErrPathUnavailable
		}
		f, err := t.open(row.path, false)
		if err != nil {
			return err
		}
		err = streamNativeFile(ctx, f, row, buffer, put)
		f.Close()
		if err != nil {
			return err
		}
	}
	if !t.current(ctx) {
		return ErrPathUnavailable
	}
	// A previously transmitted file can be changed while another file uploads.
	for _, row := range t.files {
		f, err := t.open(row.path, false)
		if err != nil {
			return err
		}
		same := sameNativeStat(f, row.stat)
		f.Close()
		if !same {
			return ErrPathUnavailable
		}
	}
	return nil
}

func streamNativeFile(ctx context.Context, f *os.File, row nativeImportEntry, buffer []byte, put func(string, int64, int64, []byte) error) error {
	if !sameNativeStat(f, row.stat) {
		return ErrPathUnavailable
	}
	stop := context.AfterFunc(ctx, func() { _ = f.Close() })
	defer stop()
	var offset int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		length := int(min(int64(len(buffer)), row.stat.Size-offset))
		if _, err := io.ReadFull(f, buffer[:length]); err != nil {
			return err
		}
		if !sameNativeStat(f, row.stat) {
			return ErrPathUnavailable
		}
		if err := put(row.path, offset, row.stat.Size, buffer[:length]); err != nil {
			return err
		}
		offset += int64(length)
		if offset == row.stat.Size {
			return nil
		}
	}
}

type NativeSave struct {
	parent *os.File
	name   string
	linkAt func(oldDir int, oldPath string, newDir int, newPath string, flags int) error
}

func OpenNativeSave(destination string, private []string) (*NativeSave, error) {
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination ||
		!contracts.ConsolePage(filepath.Base(destination)) || protectedNativePath(destination, false, private) {
		return nil, ErrPathUnavailable
	}
	parent, err := openNativeDirectory(filepath.Dir(destination))
	if err != nil {
		return nil, err
	}
	name := filepath.Base(destination)
	var target unix.Stat_t
	if err := unix.Fstatat(int(parent.Fd()), name, &target, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, unix.ENOENT) {
		parent.Close()
		if err != nil {
			return nil, err
		}
		return nil, ErrNativeSaveConflict
	}
	return &NativeSave{parent: parent, name: name, linkAt: unix.Linkat}, nil
}

func (s *NativeSave) Close() error { return s.parent.Close() }

func (s *NativeSave) Write(ctx context.Context, source io.ReadCloser, expected int64, digest, nonce string, progress func(int64) error, publish func(func() error) error) error {
	if expected < 0 || !contracts.ConsoleUUID(nonce) || !currentNativeDirectory(s.parent) {
		return ErrPathUnavailable
	}
	parent := int(s.parent.Fd())
	stageName := ".gul-save-" + nonce
	if err := unix.Mkdirat(parent, stageName, 0700); err != nil {
		return err
	}
	defer unix.Unlinkat(parent, stageName, unix.AT_REMOVEDIR)
	stage, err := unix.Openat(parent, stageName, nativeDirectoryFlags, 0)
	if err != nil {
		return err
	}
	defer unix.Close(stage)
	var stageStat unix.Stat_t
	if unix.Fstat(stage, &stageStat) != nil || stageStat.Uid != uint32(os.Geteuid()) || stageStat.Mode&0777 != 0700 {
		return ErrNativeSaveIntegrity
	}
	fd, err := unix.Openat(stage, "part", unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	output := os.NewFile(uintptr(fd), "part")
	defer output.Close()
	defer unix.Unlinkat(stage, "part", 0)
	stop := context.AfterFunc(ctx, func() { _ = source.Close(); _ = output.Close() })
	defer stop()
	hash := sha256.New()
	buffer := make([]byte, 1<<20)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := source.Read(buffer)
		if int64(n) > expected-written {
			return ErrNativeSaveIntegrity
		}
		if n > 0 {
			if _, err := output.Write(buffer[:n]); err != nil {
				return err
			}
			_, _ = hash.Write(buffer[:n])
			written += int64(n)
			if err := progress(written); err != nil {
				return err
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if written != expected || digest != "" && hex.EncodeToString(hash.Sum(nil)) != digest {
		return ErrNativeSaveIntegrity
	}
	if err := output.Sync(); err != nil {
		return err
	}
	// Publication retains the verified descriptor and checks revocation inside
	// the final handoff. The read/write cancellation callback ends here.
	if !stop() {
		return ctx.Err()
	}
	return publish(func() error {
		if ctx.Err() != nil || !currentNativeDirectory(s.parent) {
			return ErrPathUnavailable
		}
		var verified, staged unix.Stat_t
		if unix.Fstat(fd, &verified) != nil || verified.Mode&unix.S_IFMT != unix.S_IFREG || verified.Nlink != 1 ||
			unix.Fstatat(stage, "part", &staged, unix.AT_SYMLINK_NOFOLLOW) != nil || !sameNativeInode(verified, staged) {
			return ErrNativeSaveIntegrity
		}
		if err := s.linkAt(stage, "part", parent, s.name, 0); err != nil {
			if errors.Is(err, unix.EEXIST) {
				return ErrNativeSaveConflict
			}
			return fmt.Errorf("publish native file: %w", err)
		}
		var linked, destination unix.Stat_t
		if unix.Fstat(fd, &linked) != nil || linked.Nlink != 2 ||
			unix.Fstatat(parent, s.name, &destination, unix.AT_SYMLINK_NOFOLLOW) != nil || !sameNativeInode(verified, destination) {
			// A concurrent writer can replace the destination. The deferred
			// cleanup only removes the private staging entry.
			return ErrNativeSaveIntegrity
		}
		return nil
	})
}

func sameNativeInode(a, b unix.Stat_t) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino
}
