// Package serviceclient connects to one registered Aquarium I1 service.
package serviceclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
)

const unixOrigin = "http://localhost"

var ErrUnavailable = errors.New("tool service unavailable")
var ErrUnixSocketPathLength = errors.New("tool Unix socket path exceeds 103 bytes")

type bindSocketPathLengthError struct{}

func (bindSocketPathLengthError) Error() string { return ErrUnixSocketPathLength.Error() }

func (bindSocketPathLengthError) Is(target error) bool {
	return target == ErrUnixSocketPathLength || target == ErrSocketPathLength
}

// NewUnixTransport fixes every dial to socketPath. Callers use http://localhost
// as the request origin on this transport.
func NewUnixTransport(socketPath string) *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return http11Transport(func(ctx context.Context, _, _ string) (net.Conn, error) {
		return DialVerifiedUnix(ctx, dialer, socketPath)
	})
}

func http11Transport(dial func(context.Context, string, string) (net.Conn, error)) *http.Transport {
	var protocols http.Protocols
	protocols.SetHTTP1(true)
	return &http.Transport{
		DialContext:        dial,
		Protocols:          &protocols,
		MaxIdleConns:       16,
		IdleConnTimeout:    60 * time.Second,
		DisableCompression: true,
	}
}

// Drop Location before http.Client interprets it. This preserves even a
// malformed redirect as a response for the router to reject.
type endpointTransport struct{ *http.Transport }

func (t endpointTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var conn *responseHeaderConn
	var capture *responseHeaderCapture
	upload, _ := req.Body.(*uploadBody)
	if upload != nil && upload.abort == nil {
		upload = nil
	}
	trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
		conn, _ = info.Conn.(*responseHeaderConn)
		if conn != nil {
			capture = conn.beginResponse(upload)
		}
	}}
	resp, err := t.Transport.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		return nil, err
	}
	if resp.Close && resp.ProtoAtLeast(1, 1) && len(resp.Header.Values("Connection")) == 0 &&
		(conn == nil || !conn.restoreConnection(resp, capture)) {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("%w: could not verify closing response headers", ErrUnavailable)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		resp.Header.Del("Location")
	}
	return resp, nil
}

// DialVerifiedUnix preserves filesystem and dial errors for native callers.
func DialVerifiedUnix(ctx context.Context, dialer *net.Dialer, socketPath string) (net.Conn, error) {
	if err := VerifySocketPath(socketPath); err != nil {
		return nil, err
	}
	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, err
	}
	if err := VerifyPeerUID(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// VerifySocketPath checks socket type, ownership and the containing directory.
func VerifySocketPath(socketPath string) error {
	if socketPath == "" {
		return errors.New("socket path is empty")
	}
	fi, err := os.Lstat(socketPath)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("socket path %q is not a unix socket", socketPath)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("unable to inspect socket ownership")
	}
	wantUID := uint32(os.Getuid())
	if st.Uid != wantUID {
		return fmt.Errorf("socket owner uid %d does not match current uid %d", st.Uid, wantUID)
	}
	parent, err := os.Stat(filepath.Dir(socketPath))
	if err != nil {
		return err
	}
	mode := parent.Mode()
	// A sticky directory such as /tmp protects entries owned by other users.
	if mode&0o022 != 0 && mode&os.ModeSticky == 0 {
		return fmt.Errorf("socket parent directory has unsafe mode %o", mode.Perm())
	}
	return nil
}

// socketBinding fixes a client to one filesystem generation. Once invalidated
// it cannot resume a request even if the original socket name reappears.
type socketBinding struct {
	path    string
	file    os.FileInfo
	dead    atomic.Bool
	current func() bool
}

func bindSocket(path string, current func() bool) (*socketBinding, error) {
	if len(path) > 103 {
		return nil, bindSocketPathLengthError{}
	}
	file, err := socketIdentity(path)
	if err != nil {
		return nil, err
	}
	return &socketBinding{path: path, file: file, current: current}, nil
}

func socketIdentity(path string) (os.FileInfo, error) {
	parent := filepath.Dir(path)
	physical, err := filepath.EvalSymlinks(parent)
	if err != nil || physical != parent {
		return nil, ErrUnavailable
	}
	if err := VerifySocketPath(path); err != nil {
		return nil, errors.Join(ErrUnavailable, err)
	}
	return os.Lstat(path)
}

func (b *socketBinding) identity() string {
	st := b.file.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d:%d", st.Dev, st.Ino, b.file.ModTime().UnixNano())
}

func (b *socketBinding) verify() error {
	if !b.dead.Load() && (b.current == nil || b.current()) {
		current, err := socketIdentity(b.path)
		if err == nil && os.SameFile(b.file, current) && b.file.ModTime().Equal(current.ModTime()) &&
			b.file.Mode() == current.Mode() && !b.dead.Load() {
			return nil
		}
	}
	b.dead.Store(true)
	return errors.Join(ErrUnavailable, ErrInstanceChanged)
}

func (b *socketBinding) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	if len(b.path) > 103 {
		return nil, bindSocketPathLengthError{}
	}
	if err := b.verify(); err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := DialVerifiedUnix(ctx, dialer, b.path)
	if err != nil {
		return nil, err
	}
	if err := b.verify(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &boundSocketConn{Conn: conn, binding: b}, nil
}

type boundSocketConn struct {
	net.Conn
	binding *socketBinding
}

func (c *boundSocketConn) Write(p []byte) (int, error) {
	if err := c.binding.verify(); err != nil {
		_ = c.Close()
		return 0, err
	}
	return c.Conn.Write(p)
}

func (c *boundSocketConn) Read(p []byte) (int, error) {
	// Retire an otherwise quiet SSE connection when its socket is replaced.
	for {
		if err := c.binding.verify(); err != nil {
			_ = c.Close()
			return 0, err
		}
		_ = c.Conn.SetReadDeadline(time.Now().Add(time.Second))
		n, err := c.Conn.Read(p)
		if bindingErr := c.binding.verify(); bindingErr != nil {
			_ = c.Close()
			return 0, bindingErr
		}
		var timeout net.Error
		if n != 0 || !errors.As(err, &timeout) || !timeout.Timeout() {
			return n, err
		}
	}
}
