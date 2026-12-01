//go:build darwin

package serviceclient

import (
	"errors"
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// VerifyPeerUID checks the connected socket independently of Describe policy.
func VerifyPeerUID(conn net.Conn) error {
	return verifyPeerUID(conn, uint32(os.Getuid()))
}

func verifyPeerUID(conn net.Conn, wantUID uint32) error {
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
		return fmt.Errorf("verify peer credentials: %w", credErr)
	}
	if cred.Uid != wantUID {
		return fmt.Errorf("peer uid %d does not match current uid %d", cred.Uid, wantUID)
	}
	return nil
}
