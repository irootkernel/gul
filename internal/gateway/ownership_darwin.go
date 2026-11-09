package gateway

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	contract "github.com/rootkernel/gul/contract"
	"golang.org/x/sys/unix"
)

type processIdentity struct {
	PID          int   `json:"pid"`
	Seconds      int64 `json:"seconds"`
	Microseconds int32 `json:"microseconds"`
}
type gatewayOwner struct {
	Version int             `json:"version"`
	Host    processIdentity `json:"host"`
	Child   processIdentity `json:"child"`
	SHA256  string          `json:"executable_sha256"`
}

func publishRuntimeImage(source, destination string) error {
	return unix.RenamexNp(source, destination, unix.RENAME_EXCL)
}

func identity(pid int) (processIdentity, error) {
	if pid <= 0 {
		return processIdentity{}, ErrSocket
	}
	infos, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil {
		return processIdentity{}, err
	}
	if len(infos) == 0 {
		return processIdentity{}, unix.ESRCH
	}
	if len(infos) != 1 {
		return processIdentity{}, ErrSocket
	}
	info := infos[0]
	if info.Proc.P_pid != int32(pid) || info.Proc.P_stat == 5 {
		return processIdentity{}, unix.ESRCH
	}
	if info.Eproc.Ucred.Uid != uint32(os.Getuid()) {
		return processIdentity{}, ErrSocket
	}
	return processIdentity{pid, info.Proc.P_starttime.Sec, info.Proc.P_starttime.Usec}, nil
}
func writeOwner(parent string, pid int) error {
	return writeOwnerForDigest(parent, pid, releasedExecutableDigest())
}

func writeOwnerForDigest(parent string, pid int, digest string) error {
	host, err := identity(os.Getpid())
	if err != nil {
		return ErrSocket
	}
	child, err := identity(pid)
	if errors.Is(err, unix.ESRCH) {
		return errChildExited
	}
	if err != nil {
		return ErrSocket
	}
	data, err := json.Marshal(gatewayOwner{Version: 1, Host: host, Child: child, SHA256: digest})
	if err != nil {
		return ErrSocket
	}
	fd, err := unix.Open(filepath.Join(parent, "owner.json"), unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return ErrSocket
	}
	file := os.NewFile(uintptr(fd), "gateway owner")
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	directory, err := os.Open(parent)
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}
func readOwner(parent, expectedDigest string) (gatewayOwner, error) {
	var owner gatewayOwner
	if err := socketParents(filepath.Join(parent, "owner.json")); err != nil {
		return owner, err
	}
	fd, err := unix.Open(filepath.Join(parent, "owner.json"), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return owner, err
	}
	file := os.NewFile(uintptr(fd), "gateway owner")
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return owner, ErrSocket
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Getuid()) || stat.Nlink != 1 || info.Size() > 4096 {
		return owner, ErrSocket
	}
	decoder := json.NewDecoder(io.LimitReader(file, 4097))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&owner) != nil || decoder.Decode(new(any)) != io.EOF || owner.Version != 1 || owner.Host.PID <= 0 || owner.Child.PID <= 0 || owner.Host.Seconds <= 0 || owner.Child.Seconds <= 0 || owner.SHA256 != expectedDigest {
		return owner, ErrSocket
	}
	return owner, nil
}
func matchesExecutable(parent string, pid int, digest string) bool {
	if len(digest) != 64 {
		return false
	}
	args, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(args) < 5 {
		return false
	}
	count := int(binary.LittleEndian.Uint32(args[:4]))
	if count != 4 {
		return false
	}
	raw := args[4:]
	end := bytes.IndexByte(raw, 0)
	if end < 0 {
		return false
	}
	path := string(raw[:end])
	// Preserve recorded legacy gateway generations while admitting only the
	// exact stable-image layout for new gateways, never an arbitrary argv path.
	if path != filepath.Join(parent, "dolgorae") && path != runtimeImagePath(filepath.Dir(parent), digest) {
		return false
	}
	if err := verifyExecutable(context.Background(), path, digest, true); err != nil {
		return false
	}
	raw = bytes.TrimLeft(raw[end:], "\x00")
	want := []string{path, "serve", "--socket", filepath.Join(parent, "rpc.sock")}
	for _, arg := range want {
		end = bytes.IndexByte(raw, 0)
		if end < 0 || string(raw[:end]) != arg {
			return false
		}
		raw = raw[end+1:]
	}
	return true
}
func settleOrphans(ctx context.Context, root string) error {
	return settleSelectedOrphans(ctx, root, contract.QualifiedRelease().Executable.SHA256)
}

func settleSelectedOrphans(ctx context.Context, root, digest string) error {
	return settleOwnedRoot(ctx, root, digest)
}
func settleOwnedRoot(ctx context.Context, root, expectedDigest string) error {
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) > 128 {
		return ErrSocket
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !strings.HasPrefix(entry.Name(), "g-") {
			continue
		}
		parent := filepath.Join(root, entry.Name())
		owner, err := readOwner(parent, expectedDigest)
		if errors.Is(err, os.ErrNotExist) {
			if _, socketErr := os.Lstat(filepath.Join(parent, "rpc.sock")); !errors.Is(socketErr, os.ErrNotExist) {
				return errStaleSocket
			}
			continue
		}
		if err != nil {
			return ErrSocket
		}
		// A reaped child may leave its provider-owned socket behind even while
		// this host is alive. Report unsafe cleanup before the host collision.
		if _, err := identity(owner.Child.PID); errors.Is(err, unix.ESRCH) {
			if _, err := os.Lstat(filepath.Join(parent, "rpc.sock")); !errors.Is(err, os.ErrNotExist) {
				return errStaleSocket
			}
		}
		if err := settleOrphan(ctx, parent, owner); err != nil {
			return err
		}
		if _, err := os.Lstat(filepath.Join(parent, "rpc.sock")); !errors.Is(err, os.ErrNotExist) {
			return errStaleSocket
		}
	}
	return nil
}
func settleOrphan(ctx context.Context, parent string, owner gatewayOwner) error {
	// A live matching host retains ownership, even when no socket responds.
	host, err := identity(owner.Host.PID)
	if err == nil && host == owner.Host {
		return ErrAlreadyRunning
	}
	if err != nil && !errors.Is(err, unix.ESRCH) {
		return ErrSocket
	}
	child, err := identity(owner.Child.PID)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	if err != nil || child != owner.Child || !matchesExecutable(parent, owner.Child.PID, owner.SHA256) {
		return ErrSocket
	}
	// Recheck kernel generation immediately before every signal. PID alone never
	// grants ownership; the private record, image and exact argv must also match.
	signal := func(sig syscall.Signal) error {
		current, err := identity(owner.Child.PID)
		if errors.Is(err, unix.ESRCH) {
			return nil
		}
		if err != nil || current != owner.Child || !matchesExecutable(parent, owner.Child.PID, owner.SHA256) {
			return ErrSocket
		}
		return unix.Kill(owner.Child.PID, sig)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := signal(syscall.SIGTERM); err != nil && !errors.Is(err, unix.ESRCH) {
		return ErrSocket
	}
	grace := time.NewTimer(750 * time.Millisecond)
	defer grace.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	killed := false
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	for {
		current, err := identity(owner.Child.PID)
		if errors.Is(err, unix.ESRCH) {
			return nil
		}
		if err != nil || current != owner.Child {
			return ErrSocket
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return ErrSocket
		case <-grace.C:
			if !killed {
				if err := signal(syscall.SIGKILL); err != nil && !errors.Is(err, unix.ESRCH) {
					return ErrSocket
				}
				killed = true
			}
		case <-ticker.C:
		}
	}
}
