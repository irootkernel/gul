//go:build darwin

package dolgoraev2

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func dialVerifiedUnix(ctx context.Context, dialer *net.Dialer, socketPath string) (net.Conn, error) {
	if err := verifySocketPath(socketPath); err != nil {
		return nil, err
	}
	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, err
	}
	if err := verifyPeerUID(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func verifySocketPath(socketPath string) error {
	if socketPath == "" {
		return errors.New("dolgorae socket path is empty")
	}
	fi, err := os.Lstat(socketPath)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("dolgorae socket path %q is not a unix socket", socketPath)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("unable to inspect dolgorae socket ownership")
	}
	wantUID := uint32(os.Getuid())
	if st.Uid != wantUID {
		return fmt.Errorf("dolgorae socket owner uid %d does not match current uid %d", st.Uid, wantUID)
	}
	parentInfo, err := os.Stat(filepath.Dir(socketPath))
	if err != nil {
		return err
	}
	parentMode := parentInfo.Mode()
	// Reject group/world-writable parent directories unless sticky bit is set (e.g. /tmp).
	if parentMode&0o022 != 0 && parentMode&os.ModeSticky == 0 {
		return fmt.Errorf("dolgorae socket parent directory has unsafe mode %o", parentMode.Perm())
	}
	return nil
}

func verifyPeerUID(conn net.Conn) error {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return errors.New("expected unix domain socket connection")
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return err
	}
	var cred *unix.Xucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); err != nil {
		return err
	}
	if credErr != nil {
		return fmt.Errorf("verify dolgorae peer credentials: %w", credErr)
	}
	wantUID := uint32(os.Getuid())
	if cred.Uid != wantUID {
		return fmt.Errorf("dolgorae peer uid %d does not match current uid %d", cred.Uid, wantUID)
	}
	return nil
}
