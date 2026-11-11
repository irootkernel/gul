package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

func runtimeImagePath(root, digest string) string {
	return filepath.Join(root, "i-"+digest[:10], "dolgorae")
}

// prepareRuntimeImage keeps the executable identity independent of the gateway's
// disposable socket/cwd directory. Persistent Runs can outlive the gateway.
func prepareRuntimeImage(ctx context.Context, source, root, digest string) (string, error) {
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != sha256.Size || hex.EncodeToString(decoded) != digest {
		return "", ErrIdentity
	}
	if err := verifyExecutable(ctx, source, digest, false); err != nil {
		return "", err
	}
	path := runtimeImagePath(root, digest)
	parent := filepath.Dir(path)
	if err := privateParents(root, parent); err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return path, verifyExecutable(ctx, path, digest, true)
	}
	// An interrupted copy never occupies the published name. No other start's
	// temporary entries or published image are removed or repaired.
	staging, err := os.MkdirTemp(parent, ".copy-")
	if err != nil {
		return "", ErrIdentity
	}
	temporary := filepath.Join(staging, "dolgorae")
	defer func() { _ = os.Remove(temporary); _ = os.Remove(staging) }()
	if err := copyExecutable(ctx, source, temporary, digest); err != nil {
		return "", err
	}
	if err := verifyExecutable(ctx, temporary, digest, true); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := publishRuntimeImage(temporary, path); err != nil && !errors.Is(err, os.ErrExist) {
		return "", ErrIdentity
	}
	directory, err := os.Open(parent)
	if err != nil {
		return "", ErrIdentity
	}
	if err := errors.Join(directory.Sync(), directory.Close()); err != nil {
		return "", ErrIdentity
	}
	return path, verifyExecutable(ctx, path, digest, true)
}

func verifyExecutable(ctx context.Context, path, digest string, cached bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return ErrIdentity
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ErrIdentity
	}
	if cached {
		if err := socketParents(absolute); err != nil {
			return ErrIdentity
		}
	} else {
		parent, err := filepath.EvalSymlinks(filepath.Dir(absolute))
		if err != nil {
			return ErrIdentity
		}
		absolute = filepath.Join(parent, filepath.Base(absolute))
	}
	fd, err := unix.Open(absolute, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return ErrIdentity
	}
	file := os.NewFile(uintptr(fd), "provider image")
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 || info.Size() > 256<<20 {
		return ErrIdentity
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || info.Mode().Perm()&0022 != 0 || stat.Uid != 0 && stat.Uid != uint32(os.Getuid()) {
		return ErrIdentity
	}
	if cached {
		if info.Mode().Perm() != 0700 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 {
			return ErrIdentity
		}
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(file, (256<<20)+1)); err != nil || hex.EncodeToString(hash.Sum(nil)) != digest {
		return ErrIdentity
	}
	current, err := os.Lstat(absolute)
	if err != nil || !os.SameFile(info, current) {
		return ErrIdentity
	}
	return ctx.Err()
}
