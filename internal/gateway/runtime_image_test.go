//go:build darwin && arm64

package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

func runtimeImageFixture(t *testing.T) (string, string, string, []byte) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "selected")
	data := []byte("qualified image bytes")
	if err := os.WriteFile(source, data, 0700); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	return root, source, hex.EncodeToString(digest[:]), data
}

func TestRuntimeImageSurvivesGatewayCleanupAndReuse(t *testing.T) {
	root, source, digest, data := runtimeImageFixture(t)
	image, err := prepareRuntimeImage(t.Context(), source, root, digest)
	if err != nil {
		t.Fatal(err)
	}
	consumer, err := os.Open(image)
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()
	before, _ := consumer.Stat()
	// Provider temporary entries do not make image reuse depend on emptiness.
	foreign := filepath.Join(filepath.Dir(image), "provider-entry")
	if err := os.WriteFile(foreign, []byte("retain"), 0600); err != nil {
		t.Fatal(err)
	}
	parent, err := os.MkdirTemp(root, "g-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "owner.json"), []byte("owner"), 0600); err != nil {
		t.Fatal(err)
	}
	g := New(Config{})
	g.parent, g.socket = parent, filepath.Join(parent, "rpc.sock")
	if err := g.cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(parent); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty gateway directory retained", err)
	}
	again, err := prepareRuntimeImage(t.Context(), source, root, digest)
	if err != nil || again != image {
		t.Fatal("same-build image not reused", again, err)
	}
	after, err := os.Lstat(again)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("persistent consumer inode changed", err)
	}
	read, err := io.ReadAll(consumer)
	if err != nil || !bytes.Equal(read, data) {
		t.Fatal("open consumer image changed", err)
	}
	if read, err := os.ReadFile(foreign); err != nil || string(read) != "retain" {
		t.Fatal("provider entry removed", err)
	}
}

func TestRuntimeImageRefusesChangedSelectionAndUnsafeCache(t *testing.T) {
	for _, kind := range []string{"bytes", "mode", "symlink", "hardlink", "fifo", "directory", "parent", "source-bytes", "source-symlink", "source-writable"} {
		t.Run(kind, func(t *testing.T) {
			root, source, digest, _ := runtimeImageFixture(t)
			image, err := prepareRuntimeImage(t.Context(), source, root, digest)
			if err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "bytes":
				err = os.WriteFile(image, []byte("changed"), 0700)
			case "mode":
				err = os.Chmod(image, 0755)
			case "symlink", "fifo", "directory":
				if err = os.Remove(image); err != nil {
					t.Fatal(err)
				}
				switch kind {
				case "symlink":
					err = os.Symlink(source, image)
				case "fifo":
					err = unix.Mkfifo(image, 0700)
				case "directory":
					err = os.Mkdir(image, 0700)
				}
			case "hardlink":
				err = os.Link(image, filepath.Join(root, "extra-link"))
			case "parent":
				err = os.Chmod(filepath.Dir(image), 0755)
			case "source-writable":
				err = os.Chmod(source, 0775)
			case "source-bytes":
				err = os.WriteFile(source, []byte("changed selection"), 0700)
			case "source-symlink":
				target := source + "-original"
				if err = os.Rename(source, target); err == nil {
					err = os.Symlink(target, source)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(image)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := prepareRuntimeImage(t.Context(), source, root, digest); !errors.Is(err, ErrIdentity) && !errors.Is(err, ErrSocket) {
				t.Fatal("unsafe image admitted", err)
			}
			after, err := os.Lstat(image)
			if err != nil || !os.SameFile(before, after) || before.Mode() != after.Mode() || before.Size() != after.Size() {
				t.Fatal("rejected image repaired or replaced", err)
			}
		})
	}
}

func TestRuntimeImagePublicationIsAtomicAndDoesNotReplace(t *testing.T) {
	root, source, digest, data := runtimeImageFixture(t)
	parent := filepath.Dir(runtimeImagePath(root, digest))
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	incomplete := filepath.Join(parent, ".interrupted-copy")
	if err := os.WriteFile(incomplete, []byte("partial"), 0700); err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	paths, errs := make([]string, 6), make([]error, 6)
	for i := range paths {
		wait.Add(1)
		go func() {
			defer wait.Done()
			paths[i], errs[i] = prepareRuntimeImage(t.Context(), source, root, digest)
		}()
	}
	wait.Wait()
	for i, err := range errs {
		if err != nil || paths[i] != paths[0] {
			t.Fatal("concurrent publication", i, paths[i], err)
		}
	}
	image := paths[0]
	before, _ := os.Lstat(image)
	temp := filepath.Join(parent, "competing-image")
	if err := os.WriteFile(temp, []byte("unqualified competitor"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := publishRuntimeImage(temp, image); !errors.Is(err, os.ErrExist) {
		t.Fatal("publication replaced an existing image", err)
	}
	after, err := os.Lstat(image)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("published inode changed", err)
	}
	if read, err := os.ReadFile(image); err != nil || !bytes.Equal(read, data) {
		t.Fatal("partial or competing image published", err)
	}
	if read, err := os.ReadFile(incomplete); err != nil || string(read) != "partial" {
		t.Fatal("foreign interrupted copy removed", err)
	}
}

func TestGatewayCleanupRetainsLegacyImageAndStaleOwner(t *testing.T) {
	root, source, _, data := runtimeImageFixture(t)
	parent := filepath.Join(root, "g-legacy")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(parent, "dolgorae")
	if err := os.Rename(source, image); err != nil {
		t.Fatal(err)
	}
	owner, socket := filepath.Join(parent, "owner.json"), filepath.Join(parent, "rpc.sock")
	for _, path := range []string{owner, socket} {
		if err := os.WriteFile(path, []byte("retain"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g := New(Config{})
	g.parent, g.socket = parent, socket
	if err := g.cleanup(); !errors.Is(err, errStaleSocket) || !g.Status().SocketCleanupUnsafe {
		t.Fatal("stale cleanup accepted", err)
	}
	for _, path := range []string{owner, socket, image} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatal("unsafe cleanup removed artifact", path, err)
		}
	}
	if err := os.Remove(socket); err != nil {
		t.Fatal(err)
	}
	if err := g.cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(owner); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("settled gateway owner retained", err)
	}
	if read, err := os.ReadFile(image); err != nil || !bytes.Equal(read, data) {
		t.Fatal("legacy persistent image removed", err)
	}
}
