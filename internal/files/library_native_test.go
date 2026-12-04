package files

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const nativeTestNonce = "10000000-0000-0000-0000-000000000001"

func nativeTestDirectory(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestNativeSaveExclusivePublish(t *testing.T) {
	root := nativeTestDirectory(t)
	parent := filepath.Join(root, "original")
	other := filepath.Join(root, "other")
	for _, dir := range []string{parent, other} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	selected := filepath.Join(parent, "document")
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}
	if save, err := OpenNativeSave(filepath.Join(alias, "document"), nil); err == nil {
		save.Close()
		t.Fatal("save accepted pre-open parent symlink")
	}
	run := func(data string, length int64, beforePublish func() error) error {
		t.Helper()
		save, err := OpenNativeSave(selected, nil)
		if err != nil {
			return err
		}
		defer save.Close()
		return save.Write(t.Context(), io.NopCloser(strings.NewReader(data)), length, "", nativeTestNonce,
			func(int64) error { return nil }, func(publish func() error) error {
				if err := beforePublish(); err != nil {
					return err
				}
				return publish()
			})
	}
	pass := func() error { return nil }
	if err := run("short", 7, pass); !errors.Is(err, ErrNativeSaveIntegrity) {
		t.Fatalf("truncated download: %v", err)
	}
	if err := run("long", 3, pass); !errors.Is(err, ErrNativeSaveIntegrity) {
		t.Fatalf("overflow download: %v", err)
	}
	if err := run("valid", 5, func() error { return os.WriteFile(selected, []byte("existing"), 0600) }); !errors.Is(err, ErrNativeSaveConflict) {
		t.Fatalf("concurrent save conflict: %v", err)
	}
	raw, err := os.ReadFile(selected)
	if err != nil || string(raw) != "existing" {
		t.Fatal("save changed existing bytes")
	}
	if err := os.Remove(selected); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(root, "moved")
	if err := run("valid", 5, func() error {
		if err := os.Rename(parent, moved); err != nil {
			return err
		}
		return os.Rename(other, parent)
	}); !errors.Is(err, ErrPathUnavailable) {
		t.Fatalf("pre-publish directory swap: %v", err)
	}
	for _, dir := range []string{parent, moved} {
		children, err := os.ReadDir(dir)
		if err != nil || len(children) != 0 {
			t.Fatalf("unexpected published or temporary files in %s: %v", dir, children)
		}
	}
	if err := run("valid", 5, pass); err != nil {
		t.Fatal(err)
	}
}

func TestNativeSaveRejectsSwappedStagingEntry(t *testing.T) {
	for _, kind := range []string{"file", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := nativeTestDirectory(t)
			destination := filepath.Join(root, "document")
			save, err := OpenNativeSave(destination, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer save.Close()
			err = save.Write(t.Context(), io.NopCloser(strings.NewReader("verified")), 8, "", nativeTestNonce,
				func(int64) error { return nil }, func(publish func() error) error {
					stage := filepath.Join(root, ".gul-save-"+nativeTestNonce)
					info, err := os.Stat(stage)
					if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
						t.Fatalf("staging directory is not private: %v, %v", info, err)
					}
					part := filepath.Join(stage, "part")
					if err := os.Remove(part); err != nil {
						t.Fatal(err)
					}
					if kind == "symlink" {
						err = os.Symlink("unverified", part)
					} else {
						err = os.WriteFile(part, []byte("unverified"), 0600)
					}
					if err != nil {
						t.Fatal(err)
					}
					return publish()
				})
			if !errors.Is(err, ErrNativeSaveIntegrity) {
				t.Fatalf("swapped entry: %v", err)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("published or staged entries remain: %v, %v", entries, err)
			}
		})
	}
}

func TestNativeSavePreservesDestinationReplacedAfterLink(t *testing.T) {
	root := nativeTestDirectory(t)
	parent := filepath.Join(root, "save")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(parent, "document")
	foreign := filepath.Join(root, "foreign")
	if err := os.WriteFile(foreign, []byte("other writer"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(foreign)
	if err != nil {
		t.Fatal(err)
	}
	save, err := OpenNativeSave(destination, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer save.Close()
	save.linkAt = func(oldDir int, oldPath string, newDir int, newPath string, flags int) error {
		if err := unix.Linkat(oldDir, oldPath, newDir, newPath, flags); err != nil {
			t.Fatalf("link staged file: %v", err)
		}
		// Move the published link aside so the verified FD still has two
		// links when Write checks the replacement's inode.
		if err := os.Rename(destination, filepath.Join(root, "moved")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(foreign, destination); err != nil {
			t.Fatal(err)
		}
		return nil
	}
	err = save.Write(t.Context(), io.NopCloser(strings.NewReader("verified")), 8, "", nativeTestNonce,
		func(int64) error { return nil }, func(publish func() error) error { return publish() })
	if !errors.Is(err, ErrNativeSaveIntegrity) {
		t.Fatalf("post-link verification: %v", err)
	}
	info, err := os.Stat(destination)
	if err != nil || !os.SameFile(original, info) {
		t.Fatalf("replacement inode changed or disappeared: %v", err)
	}
	if raw, err := os.ReadFile(destination); err != nil || string(raw) != "other writer" {
		t.Fatalf("replacement contents: %q, %v", raw, err)
	}
	if children, err := os.ReadDir(parent); err != nil || len(children) != 1 || children[0].Name() != "document" {
		t.Fatalf("unexpected entries after staging cleanup: %v, %v", children, err)
	}
}

func TestNativeImportBackpressureAndChangedFile(t *testing.T) {
	root := nativeTestDirectory(t)
	big := filepath.Join(root, "a")
	if err := os.WriteFile(big, []byte(strings.Repeat("x", (1<<20)+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := ScanNativeImport(t.Context(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	sizes := []int{1 << 20, 1, 0}
	var calls int
	if err := tree.Stream(t.Context(), func(_ string, _, _ int64, data []byte) error {
		if calls >= len(sizes) || len(data) != sizes[calls] {
			t.Fatalf("chunk %d size %d", calls, len(data))
		}
		calls++
		return nil
	}); err != nil || calls != len(sizes) {
		t.Fatalf("stream ended after %d calls: %v", calls, err)
	}
	err = tree.Stream(t.Context(), func(file string, offset, length int64, data []byte) error {
		if file == "b" {
			return os.WriteFile(big, []byte("changed"), 0600)
		}
		return nil
	})
	if !errors.Is(err, ErrPathUnavailable) {
		t.Fatalf("post-upload file replacement passed: %v", err)
	}
}
