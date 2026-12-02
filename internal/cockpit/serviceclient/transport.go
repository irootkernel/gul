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
	"syscall"
	"time"
)

const unixOrigin = "http://localhost"

var ErrUnavailable = errors.New("tool service unavailable")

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
