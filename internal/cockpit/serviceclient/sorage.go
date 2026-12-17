package serviceclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"golang.org/x/sys/unix"
)

const maxDaemonRecordBytes = 64 * 1024

var ErrSorageSocketPathLength = errors.New("Sorage daemon socket path exceeds 103 bytes")

// SorageDaemonRecord is the JSON written to <SORAGE_HOME>/run/daemon.json by
// Sorage EPIC-026 upon bind.
type SorageDaemonRecord struct {
	PID            int    `json:"pid"`
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port,omitempty"`
	SocketPath     string `json:"socketPath"`
	StartedAt      string `json:"startedAt"`
	Version        string `json:"version"`
	InstallationID string `json:"installationId"`
}

// SorageDaemonRecordPath returns the daemon runtime record path for one
// explicit Sorage installation root.
func SorageDaemonRecordPath(sorageHome string) string {
	return filepath.Join(sorageHome, "run", "daemon.json")
}

// SorageSocketPath resolves an explicit Sorage installation root to the
// physical UDS socket path (<physical>/run/daemon.sock) passed to the kernel
// and enforces the 103-byte Darwin sun_path ceiling.
func SorageSocketPath(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", ErrUnavailable
	}
	physical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", errors.Join(ErrUnavailable, err)
	}
	socket := filepath.Join(physical, "run", "daemon.sock")
	if len(socket) > 103 {
		return "", ErrSorageSocketPathLength
	}
	return socket, nil
}

// verifySoragePathPermissions enforces peer_check: "path-permissions" strictly:
// <physical>/run must be a real 0700 directory owned by the current UID, and
// <physical>/run/daemon.sock must be a real 0600 Unix socket owned by the same UID.
func verifySoragePathPermissions(socketPath string) error {
	wantUID := uint32(os.Getuid())
	runDir := filepath.Dir(socketPath)
	runInfo, err := os.Lstat(runDir)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	if !runInfo.IsDir() || runInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: Sorage run directory is not a regular directory", ErrUnavailable)
	}
	runStat, ok := runInfo.Sys().(*syscall.Stat_t)
	if !ok || runStat.Uid != wantUID {
		return fmt.Errorf("%w: Sorage run directory owner mismatch", ErrUnavailable)
	}
	if runInfo.Mode().Perm() != 0o700 {
		return fmt.Errorf("%w: Sorage run directory mode %04o must be 0700", ErrUnavailable, runInfo.Mode().Perm())
	}
	sockInfo, err := os.Lstat(socketPath)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	if sockInfo.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("%w: Sorage socket path is not a Unix socket", ErrUnavailable)
	}
	sockStat, ok := sockInfo.Sys().(*syscall.Stat_t)
	if !ok || sockStat.Uid != wantUID {
		return fmt.Errorf("%w: Sorage socket owner mismatch", ErrUnavailable)
	}
	if sockInfo.Mode().Perm() != 0o600 {
		return fmt.Errorf("%w: Sorage socket mode %04o must be 0600", ErrUnavailable, sockInfo.Mode().Perm())
	}
	return nil
}

func readSorageDaemonRecord(path, expectedSocket string) (SorageDaemonRecord, os.FileInfo, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: open Sorage daemon.json: %w", ErrUnavailable, err)
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: Sorage daemon.json must be a regular file", ErrUnavailable)
	}
	if st.Uid != uint32(os.Getuid()) {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: Sorage daemon.json owner mismatch", ErrUnavailable)
	}
	info, err := file.Stat()
	if err != nil {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: stat Sorage daemon.json: %w", ErrUnavailable, err)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxDaemonRecordBytes+1))
	if err != nil || len(raw) > maxDaemonRecordBytes {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: read Sorage daemon.json", ErrUnavailable)
	}
	var rec SorageDaemonRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: parse Sorage daemon.json", ErrUnavailable)
	}
	if rec.PID <= 0 || strings.TrimSpace(rec.InstallationID) == "" ||
		strings.TrimSpace(rec.Version) == "" || strings.TrimSpace(rec.SocketPath) == "" {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: invalid Sorage daemon.json fields", ErrUnavailable)
	}
	if !filepath.IsAbs(rec.SocketPath) {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: Sorage daemon.json socketPath must be absolute", ErrUnavailable)
	}
	if fi, err := os.Lstat(rec.SocketPath); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: Sorage daemon.json socketPath missing or symlink", ErrUnavailable)
	}
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(rec.SocketPath))
	if err != nil {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: resolve Sorage daemon.json socketPath", ErrUnavailable)
	}
	canonicalSocket := filepath.Join(resolvedParent, filepath.Base(rec.SocketPath))
	if canonicalSocket != expectedSocket {
		return SorageDaemonRecord{}, nil, fmt.Errorf("%w: Sorage daemon.json socketPath does not match expected socket", ErrUnavailable)
	}
	return rec, info, nil
}

// fileBinding pins a Sorage UDS client to its observed daemon.json stat and
// strict path-permissions state so daemon stop, restart, or permission drift
// immediately invalidates the cached client.
type fileBinding struct {
	daemonPath string
	daemonInfo os.FileInfo
	socketPath string
	dead       atomic.Bool
	current    func() bool
}

func bindSorageDaemonFile(daemonPath string, daemonInfo os.FileInfo, socketPath string, current func() bool) (*fileBinding, error) {
	if daemonInfo == nil || !daemonInfo.Mode().IsRegular() {
		return nil, ErrUnavailable
	}
	dInfo, err := os.Lstat(daemonPath)
	if err != nil || !sameFileStat(daemonInfo, dInfo) {
		return nil, errors.Join(ErrUnavailable, ErrInstanceChanged)
	}
	if err := verifySoragePathPermissions(socketPath); err != nil {
		return nil, err
	}
	return &fileBinding{
		daemonPath: daemonPath,
		daemonInfo: dInfo,
		socketPath: socketPath,
		current:    current,
	}, nil
}

func (b *fileBinding) identity() string {
	st, ok := b.daemonInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return b.daemonPath
	}
	return fmt.Sprintf("%d:%d:%d", st.Dev, st.Ino, b.daemonInfo.ModTime().UnixNano())
}

func (b *fileBinding) verify() error {
	if !b.dead.Load() && (b.current == nil || b.current()) {
		if err := verifySoragePathPermissions(b.socketPath); err == nil {
			dInfo, dErr := os.Lstat(b.daemonPath)
			if dErr == nil && sameFileStat(b.daemonInfo, dInfo) && !b.dead.Load() {
				return nil
			}
		}
	}
	b.dead.Store(true)
	return errors.Join(ErrUnavailable, ErrInstanceChanged)
}

func sameFileStat(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

type sorageRoute struct {
	method   string
	segments []string
}

var sorageGuardRoutes = sync.OnceValues(func() ([]sorageRoute, error) {
	manifest, err := contracts.SorageManifest()
	if err != nil {
		return nil, err
	}
	routes := []sorageRoute{
		{http.MethodGet, strings.Split(describePath, "/")},
		{http.MethodGet, strings.Split(contracts.SorageManifestPath, "/")},
	}
	for _, op := range manifest.Operations {
		if !contracts.SorageAdmittedOperation(op.ID) || op.Class == "local_only" || op.Method == "" || op.Path == "" {
			continue
		}
		resolved := resolveAPIPath(contracts.SorageBase, op.Path)
		routes = append(routes, sorageRoute{op.Method, strings.Split(resolved, "/")})
	}
	return routes, nil
})

func sorageRequestGuard(method, path string) error {
	routes, err := sorageGuardRoutes()
	if err != nil {
		return ErrOperation
	}
	segments := strings.Split(path, "/")
	for _, route := range routes {
		if route.method != method || len(route.segments) != len(segments) {
			continue
		}
		match := true
		for i, part := range route.segments {
			if routeParameter(part) != "" {
				match = segments[i] != "" && segments[i] != "." && segments[i] != ".." && !strings.ContainsAny(segments[i], "/\\")
			} else {
				match = part == segments[i]
			}
			if !match {
				break
			}
		}
		if match {
			return nil
		}
	}
	return ErrOperation
}

var sorageIndexPin = sync.OnceValues(func() (string, error) {
	index, err := contracts.SorageContract()
	if err != nil {
		return "", err
	}
	return ManifestContractDigest(contracts.SorageContractPin, index)
})

// SorageRegistration builds the Gate K6 UDS Registration for one registered
// Sorage installation root. Connect validates daemon.json, strict 0700/0600
// path permissions, LOCAL_PEERCRED peer UID, live /aquarium/v1/describe +
// /aquarium/v1/operations pins, and installationId == instance_id parity with
// zero bearer tokens or loopback fallback.
func SorageRegistration(tool domain.ToolRegistration) (Registration, error) {
	if tool.ID != domain.ToolSorage || tool.Pin.Kind != domain.PinDigest {
		return Registration{}, contracts.ErrIncompatible
	}
	if tool.Pin.Value != contracts.SorageContractPin {
		return Registration{}, errors.Join(contracts.ErrIncompatible, ErrPinChanged)
	}
	socket, err := SorageSocketPath(tool.Locator.Path)
	if err != nil {
		return Registration{}, err
	}
	index, err := contracts.SorageContract()
	if err != nil {
		return Registration{}, err
	}
	indexPin, err := sorageIndexPin()
	if err != nil {
		return Registration{}, err
	}
	return Registration{
		Tool:                tool,
		Endpoint:            Endpoint{Transport: UDS, SocketPath: socket},
		APIPin:              contracts.SorageAPIPin(),
		ContractFiles:       contracts.SorageFiles(),
		ManifestContract:    index,
		ManifestContractPin: indexPin,
		RequestGuard:        sorageRequestGuard,
		sorageProfile:       true,
	}, nil
}
