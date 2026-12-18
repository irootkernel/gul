// Package logging records bounded diagnostic events without provider text.
package logging

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const maxBytes = 10 * 1024 * 1024
const fileCount = 5

var ErrUnsafe = errors.New("Gul log directory or files are not protected")
var ErrWrite = errors.New("Gul diagnostic log could not be written")
var ErrBusy = errors.New("Gul diagnostic log already has an owner")
var ErrTooLarge = errors.New("existing Gul diagnostic log exceeds the rotation limit")

type Event string

const (
	HostStarted    Event = "host.started"
	HostStopped    Event = "host.stopped"
	HostFailed     Event = "host.failed"
	ProviderStderr Event = "provider.stderr [redacted]"
	HTTPRejected   Event = "http.rejected"
)

type HTTPRejectedMetadata struct {
	Status       int
	Code         string
	Reason       string
	RequestID    string
	RoutePattern string
	IngressClass string
}

var (
	safeRequestIDPattern    = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
	safeCodePattern         = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
	safeReasonPattern       = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)
	safeRoutePatternPattern = regexp.MustCompile(`^/[A-Za-z0-9_./*-]{0,95}$`)
)

func ShouldRecordHTTPRejection(status int) bool {
	switch status {
	case 401, 403, 404, 409, 410, 429, 503:
		return true
	default:
		return false
	}
}

func scrubToken(value string, pattern *regexp.Regexp, fallback string) string {
	if pattern.MatchString(value) {
		return value
	}
	return fallback
}

func scrubRoutePattern(value string) string {
	if strings.Contains(value, "..") || !safeRoutePatternPattern.MatchString(value) {
		return "/unmatched"
	}
	return value
}

func scrubIngressClass(value string) string {
	switch value {
	case "desktop-library":
		return "desktop_library"
	case "local", "desktop", "remote", "desktop_library", "native":
		return value
	default:
		return "unknown"
	}
}

type Logger struct {
	mu        sync.Mutex
	directory string
	file      *os.File
	lock      *os.File
	size      int64
	limit     int64
	err       error

	correlationID    string
	runtimeReference string
}

func Open(directory string) (*Logger, error) {
	if err := prepareDirectory(directory); err != nil {
		return nil, ErrUnsafe
	}
	var correlation [16]byte
	if _, err := rand.Read(correlation[:]); err != nil {
		return nil, ErrWrite
	}
	l := &Logger{
		directory: directory, limit: maxBytes,
		correlationID:    hex.EncodeToString(correlation[:]),
		runtimeReference: "gul-process:" + strconv.Itoa(os.Getpid()),
	}
	lockPath := filepath.Join(directory, ".gul-log.lock")
	if err := checkFile(lockPath); err != nil {
		return nil, err
	}
	var err error
	l.lock, _, err = protectedOpen(lockPath)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(l.lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		l.lock.Close()
		return nil, ErrBusy
	}
	opened := false
	defer func() {
		if !opened {
			l.Close()
		}
	}()
	for i := 0; i < fileCount; i++ {
		if err := checkFile(l.path(i)); err != nil {
			return nil, err
		}
	}
	if err := l.open(); err != nil {
		return nil, err
	}
	if l.size > l.limit {
		return nil, ErrTooLarge
	}
	opened = true
	return l, nil
}

func prepareDirectory(directory string) error {
	if !filepath.IsAbs(directory) || filepath.Clean(directory) != directory {
		return ErrUnsafe
	}
	var missing []string
	for p := directory; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			missing = append(missing, p)
		} else if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return ErrUnsafe
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0700); err != nil {
			return ErrUnsafe
		}
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return ErrUnsafe
	}
	var st unix.Stat_t
	if unix.Lstat(directory, &st) != nil || int(st.Uid) != os.Getuid() {
		return ErrUnsafe
	}
	return nil
}

func checkFile(path string) error {
	var st unix.Stat_t
	err := unix.Lstat(path, &st)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0777 != 0600 || int(st.Uid) != os.Getuid() || st.Nlink != 1 {
		return ErrUnsafe
	}
	if st.Size > maxBytes {
		return ErrTooLarge
	}
	return nil
}

func (l *Logger) path(index int) string {
	name := "gul.log"
	if index > 0 {
		name += fmt.Sprintf(".%d", index)
	}
	return filepath.Join(l.directory, name)
}

func (l *Logger) open() error {
	var err error
	l.file, l.size, err = protectedOpen(l.path(0))
	return err
}

func protectedOpen(path string) (*os.File, int64, error) {
	fd, err := unix.Open(path, unix.O_WRONLY|unix.O_APPEND|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, 0, ErrUnsafe
	}
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0777 != 0600 || int(st.Uid) != os.Getuid() || st.Nlink != 1 {
		unix.Close(fd)
		return nil, 0, ErrUnsafe
	}
	return os.NewFile(uintptr(fd), path), st.Size, nil
}

func (l *Logger) rotate() error {
	for i := 0; i < fileCount; i++ {
		if err := checkFile(l.path(i)); err != nil {
			return err
		}
	}
	if err := l.file.Close(); err != nil {
		return ErrWrite
	}
	l.file = nil
	if err := os.Remove(l.path(fileCount - 1)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrWrite
	}
	for i := fileCount - 2; i >= 0; i-- {
		if err := os.Rename(l.path(i), l.path(i+1)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ErrWrite
		}
	}
	return l.open()
}

func (l *Logger) Record(event Event) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch event {
	case HostStarted, HostStopped, HostFailed, ProviderStderr:
	default:
		return errors.New("unsupported Gul diagnostic event")
	}
	// References come only from this log owner and the local process. Neither
	// caller fields nor provider text can become diagnostic metadata.
	data, err := json.Marshal(struct {
		Timestamp        string `json:"timestamp"`
		Event            Event  `json:"event"`
		Gul              string `json:"gul"`
		Provider         string `json:"provider"`
		RuntimeReference string `json:"runtime_reference"`
		CorrelationID    string `json:"correlation_id"`
	}{
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano), Event: event,
		Gul: "gul", Provider: "dolgorae",
		RuntimeReference: l.runtimeReference, CorrelationID: l.correlationID,
	})
	if err != nil {
		return ErrWrite
	}
	return l.writeLineLocked(data)
}

func (l *Logger) RecordHTTPRejected(meta HTTPRejectedMetadata) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	status := meta.Status
	if status < 400 || status > 599 {
		status = 0
	}
	data, err := json.Marshal(struct {
		Timestamp        string `json:"timestamp"`
		Event            Event  `json:"event"`
		Gul              string `json:"gul"`
		Provider         string `json:"provider"`
		RuntimeReference string `json:"runtime_reference"`
		CorrelationID    string `json:"correlation_id"`
		Status           int    `json:"status"`
		Code             string `json:"code"`
		Reason           string `json:"reason"`
		RequestID        string `json:"request_id"`
		RoutePattern     string `json:"route_pattern"`
		IngressClass     string `json:"ingress_class"`
	}{
		Timestamp:        time.Now().UTC().Format(time.RFC3339Nano),
		Event:            HTTPRejected,
		Gul:              "gul",
		Provider:         "dolgorae",
		RuntimeReference: l.runtimeReference,
		CorrelationID:    l.correlationID,
		Status:           status,
		Code:             scrubToken(meta.Code, safeCodePattern, "unknown"),
		Reason:           scrubToken(meta.Reason, safeReasonPattern, "unspecified"),
		RequestID:        scrubToken(meta.RequestID, safeRequestIDPattern, "invalid"),
		RoutePattern:     scrubRoutePattern(meta.RoutePattern),
		IngressClass:     scrubIngressClass(meta.IngressClass),
	})
	if err != nil {
		return ErrWrite
	}
	return l.writeLineLocked(data)
}

func (l *Logger) writeLineLocked(data []byte) error {
	if l.err != nil {
		return l.err
	}
	if l.file == nil {
		return ErrWrite
	}
	line := string(data) + "\n"
	if l.size+int64(len(line)) > l.limit {
		if err := l.rotate(); err != nil {
			l.err = err
			return err
		}
	}
	n, err := l.file.WriteString(line)
	l.size += int64(n)
	if err != nil || n != len(line) {
		l.err = ErrWrite
		return l.err
	}
	return nil
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		if err := errors.Join(l.file.Sync(), l.file.Close()); err != nil {
			l.err = ErrWrite
		}
		l.file = nil
	}
	if l.lock != nil {
		if err := errors.Join(unix.Flock(int(l.lock.Fd()), unix.LOCK_UN), l.lock.Close()); err != nil {
			l.err = ErrWrite
		}
		l.lock = nil
	}
	return l.err
}

func (l *Logger) Stderr() io.WriteCloser { return &stderrWriter{logger: l} }

type stderrWriter struct {
	mu      sync.Mutex
	logger  *Logger
	pending bool
	closed  bool
}

func (s *stderrWriter) Write(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, io.ErrClosedPipe
	}
	// Retain no bytes, including unterminated or arbitrarily long provider lines.
	for i, value := range data {
		if value == '\n' {
			s.pending = false
			if err := s.logger.Record(ProviderStderr); err != nil {
				return i + 1, err
			}
		} else {
			s.pending = true
		}
	}
	return len(data), nil
}

func (s *stderrWriter) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.pending {
		return s.logger.Record(ProviderStderr)
	}
	return nil
}
