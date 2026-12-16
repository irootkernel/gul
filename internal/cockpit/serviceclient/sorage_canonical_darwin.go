//go:build darwin

package serviceclient

import (
	"bytes"
	"errors"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

const isDarwin = true

func descriptorPathFD(fd int) (string, error) {
	buffer := make([]byte, 1024) // Darwin MAXPATHLEN, required by F_GETPATH.
	_, _, errno := syscall.Syscall(unix.SYS_FCNTL, uintptr(fd), uintptr(unix.F_GETPATH), uintptr(unsafe.Pointer(&buffer[0])))
	runtime.KeepAlive(buffer)
	if errno != 0 {
		return "", errno
	}
	end := bytes.IndexByte(buffer, 0)
	if end < 0 {
		return "", errors.New("unterminated F_GETPATH result")
	}
	return string(buffer[:end]), nil
}

// canonicalExistingPath resolves symlinks and APFS case-aliases for an existing
// path via O_EVTONLY + F_GETPATH without opening the file for reading or
// blocking on FIFOs.
func canonicalExistingPath(target string) (string, error) {
	fd, err := unix.Open(target, unix.O_EVTONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer unix.Close(fd)
	return descriptorPathFD(fd)
}
