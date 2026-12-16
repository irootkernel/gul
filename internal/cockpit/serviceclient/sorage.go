package serviceclient

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"golang.org/x/sys/unix"
)

const (
	sorageHealthPath     = "/api/v1/health"
	maxDaemonRecordBytes = 64 * 1024
)

// SorageDaemonRecord is the JSON written to <SORAGE_HOME>/run/daemon.json by
// sorage v0.1.6 upon bind.
type SorageDaemonRecord struct {
	PID            int    `json:"pid"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	StartedAt      string `json:"startedAt"`
	Version        string `json:"version"`
	InstallationID string `json:"installationId"`
}

// SorageV1Options configures optional credential pinning for
// ConnectSorageV1WithOptions.
type SorageV1Options struct {
	// TokenSHA256 optionally pins the expected SHA-256 digest of the trimmed
	// bearer token bytes. When nil, ConnectSorageV1 captures the SHA-256 digest
	// of the verified Gul-owned credential file at connection setup so in-place
	// replacement with a different token fails VerifyToken and invalidates the
	// binding.
	TokenSHA256 *[sha256.Size]byte
	// VerifyToken optionally supplies an additional constant-time content
	// verifier for the trimmed bearer token.
	VerifyToken func(token []byte) bool
	// PinInode optionally enforces host-level same-inode token pinning. It is
	// called after FD validation (same UID, 0600, Nlink == 1, outside
	// <SORAGE_HOME>/state/) and before any network I/O with the opened FD's
	// (dev, ino) and trimmed bearer token SHA-256. Returning false rejects the
	// credential with ErrCredential.
	PinInode func(dev, ino uint64, digest [sha256.Size]byte) bool
}

// SorageDaemonRecordPath returns the daemon runtime record path for one
// explicit Sorage installation root.
func SorageDaemonRecordPath(sorageHome string) string {
	return filepath.Join(sorageHome, "run", "daemon.json")
}

// ValidateSorageCredentialPath enforces R2-12: Gul's Sorage client credential
// must live outside <SORAGE_HOME>/state/ (even across symlinked parents,
// parent-symlink + ".." traversals, APFS case-aliases, or hard links) and must
// never alias any file inside <SORAGE_HOME>/state/.
func ValidateSorageCredentialPath(sorageHome, credPath string) error {
	_, err := resolveSorageCredentialPath(sorageHome, credPath)
	return err
}

func resolveSorageCredentialPath(sorageHome, credPath string) (string, error) {
	if !filepath.IsAbs(sorageHome) || !filepath.IsAbs(credPath) {
		return "", fmt.Errorf("%w: Sorage home and credential path must be absolute", ErrCredential)
	}
	// Check the raw leaf before any lexical cleaning so parent-symlink/..
	// traversals and leaf symlinks/hard-links are evaluated by the OS kernel.
	credInfo, credStatErr := os.Lstat(credPath)
	if credStatErr == nil {
		if credInfo.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: Sorage credential path must not be a symlink", ErrCredential)
		}
		if st, ok := credInfo.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
			return "", fmt.Errorf("%w: Sorage credential path must not be a hard link", ErrCredential)
		}
	}
	resolvedHome, err := resolveCanonicalPath(sorageHome)
	if err != nil {
		return "", fmt.Errorf("%w: resolve Sorage home directory", ErrCredential)
	}
	resolvedState, err := resolveCanonicalPath(filepath.Join(resolvedHome, "state"))
	if err != nil {
		return "", fmt.Errorf("%w: resolve Sorage state directory", ErrCredential)
	}
	resolvedCred, err := resolveCanonicalPath(credPath)
	if err != nil {
		return "", fmt.Errorf("%w: resolve Sorage credential path", ErrCredential)
	}
	if credStatErr != nil {
		if fi, err := os.Lstat(resolvedCred); err == nil {
			credInfo = fi
			credStatErr = nil
			if fi.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("%w: Sorage credential path must not be a symlink", ErrCredential)
			}
			if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink != 1 {
				return "", fmt.Errorf("%w: Sorage credential path must not be a hard link", ErrCredential)
			}
		}
	}
	var infoForCheck os.FileInfo
	if credStatErr == nil {
		infoForCheck = credInfo
	}
	if err := checkSorageStateIsolation(resolvedState, resolvedCred, infoForCheck); err != nil {
		return "", err
	}
	return resolvedCred, nil
}

func checkSorageStateIsolation(resolvedState, resolvedCred string, credInfo os.FileInfo) error {
	if pathInsideDir(resolvedCred, resolvedState) {
		return fmt.Errorf("%w: Sorage credential path resolves inside <SORAGE_HOME>/state", ErrCredential)
	}
	stateInfo, err := os.Lstat(resolvedState)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("%w: stat Sorage state directory", ErrCredential)
	}
	if credInfo != nil && os.SameFile(credInfo, stateInfo) {
		return fmt.Errorf("%w: Sorage credential path aliases <SORAGE_HOME>/state", ErrCredential)
	}
	// Verify every ancestor directory against <SORAGE_HOME>/state via metadata.
	cur := filepath.Dir(resolvedCred)
	for {
		if dirInfo, dErr := os.Lstat(cur); dErr == nil && os.SameFile(dirInfo, stateInfo) {
			return fmt.Errorf("%w: Sorage credential ancestor aliases <SORAGE_HOME>/state", ErrCredential)
		}
		if dirInfo, dErr := os.Stat(cur); dErr == nil && os.SameFile(dirInfo, stateInfo) {
			return fmt.Errorf("%w: Sorage credential ancestor aliases <SORAGE_HOME>/state", ErrCredential)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	// Metadata-only check against every entry inside <SORAGE_HOME>/state
	// (including its daemon token file when present) without ever opening or
	// reading any file bytes inside state/.
	if credInfo != nil && stateInfo.IsDir() {
		entries, err := os.ReadDir(resolvedState)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("%w: inspect Sorage state directory metadata", ErrCredential)
		}
		for _, entry := range entries {
			entryInfo, eErr := entry.Info()
			if eErr == nil && os.SameFile(credInfo, entryInfo) {
				return fmt.Errorf("%w: Sorage credential aliases a file inside <SORAGE_HOME>/state", ErrCredential)
			}
		}
	}
	return nil
}

func pathInsideDir(candidate, dir string) bool {
	if rel, err := filepath.Rel(dir, candidate); err != nil {
		return true
	} else if rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." && !filepath.IsAbs(rel)) {
		return true
	}
	if isDarwin {
		// APFS defaults to case-insensitive matching; guard non-existent
		// paths like <SORAGE_HOME>/STATE/token even before state/ exists.
		if rel, err := filepath.Rel(strings.ToLower(dir), strings.ToLower(candidate)); err != nil {
			return true
		} else if rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." && !filepath.IsAbs(rel)) {
			return true
		}
	}
	return false
}

func trimTrailingSeparators(p string) string {
	for len(p) > 1 && os.IsPathSeparator(p[len(p)-1]) {
		p = p[:len(p)-1]
	}
	return p
}

func splitRawLastSegment(p string) (parent, base string, ok bool) {
	p = trimTrailingSeparators(p)
	if p == "" || p == string(filepath.Separator) {
		return "", "", false
	}
	idx := strings.LastIndexByte(p, filepath.Separator)
	if idx < 0 {
		return "", "", false
	}
	base = p[idx+1:]
	if idx == 0 {
		return string(filepath.Separator), base, true
	}
	return trimTrailingSeparators(p[:idx]), base, true
}

// resolveCanonicalPath resolves symlinks and APFS on-disk casing through the
// deepest existing ancestor without lexically collapsing ".." over symlinked
// segments.
func resolveCanonicalPath(target string) (string, error) {
	if !filepath.IsAbs(target) {
		return "", fmt.Errorf("%w: path must be absolute", ErrCredential)
	}
	if resolved, err := canonicalExistingPath(target); err == nil {
		return resolved, nil
	}
	cur := trimTrailingSeparators(target)
	var tail []string
	for {
		if fi, err := os.Lstat(cur); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: dangling symlink in path", ErrCredential)
		}
		parent, base, ok := splitRawLastSegment(cur)
		if !ok {
			return "", fmt.Errorf("%w: cannot resolve path root", ErrCredential)
		}
		if base == ".." {
			return "", fmt.Errorf("%w: unresolved parent traversal in path", ErrCredential)
		}
		if base != "" && base != "." {
			tail = append(tail, base)
		}
		cur = parent
		if resolved, err := canonicalExistingPath(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return resolved, nil
		}
	}
}

// fileBinding pins a Sorage loopback client to its observed daemon.json and
// canonical credential file stats plus the host registration epoch check.
type fileBinding struct {
	daemonPath string
	daemonInfo os.FileInfo
	credPath   string
	credInfo   os.FileInfo
	sorageHome string
	dead       atomic.Bool
	current    func() bool
}

func bindSorageFiles(sorageHome, daemonPath, canonicalCredPath string, expectedCredInfo os.FileInfo, expectedDev, expectedIno uint64, current func() bool) (*fileBinding, error) {
	dInfo, err := os.Lstat(daemonPath)
	if err != nil || !dInfo.Mode().IsRegular() {
		return nil, ErrUnavailable
	}
	cInfo, err := os.Lstat(canonicalCredPath)
	if err != nil || !cInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: Sorage credential file missing or irregular", ErrCredential)
	}
	st, ok := cInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, fmt.Errorf("%w: stat Sorage credential identity", ErrCredential)
	}
	if st.Nlink != 1 {
		return nil, fmt.Errorf("%w: Sorage credential file must not be a hard link", ErrCredential)
	}
	if expectedCredInfo == nil || uint64(st.Dev) != expectedDev || uint64(st.Ino) != expectedIno || !sameFileStat(expectedCredInfo, cInfo) {
		return nil, errors.Join(ErrCredential, ErrInstanceChanged)
	}
	return &fileBinding{
		daemonPath: daemonPath,
		daemonInfo: dInfo,
		credPath:   canonicalCredPath,
		credInfo:   cInfo,
		sorageHome: sorageHome,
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
		canonicalCred, err := resolveSorageCredentialPath(b.sorageHome, b.credPath)
		if err != nil {
			b.dead.Store(true)
			return err
		}
		if canonicalCred != b.credPath {
			b.dead.Store(true)
			return fmt.Errorf("%w: Sorage credential canonical path changed", ErrCredential)
		}
		dInfo, dErr := os.Lstat(b.daemonPath)
		cInfo, cErr := os.Lstat(b.credPath)
		if dErr == nil && cErr == nil &&
			sameFileStat(b.daemonInfo, dInfo) &&
			sameFileStat(b.credInfo, cInfo) && !b.dead.Load() {
			return nil
		}
	}
	b.dead.Store(true)
	return errors.Join(ErrUnavailable, ErrInstanceChanged)
}

func sameFileStat(a, b os.FileInfo) bool {
	return os.SameFile(a, b) && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func readSorageDaemonRecord(path string) (SorageDaemonRecord, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return SorageDaemonRecord{}, fmt.Errorf("%w: open Sorage daemon.json: %w", ErrUnavailable, err)
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return SorageDaemonRecord{}, fmt.Errorf("%w: Sorage daemon.json must be a regular file", ErrUnavailable)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxDaemonRecordBytes+1))
	if err != nil || len(raw) > maxDaemonRecordBytes {
		return SorageDaemonRecord{}, fmt.Errorf("%w: read Sorage daemon.json", ErrUnavailable)
	}
	var rec SorageDaemonRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return SorageDaemonRecord{}, fmt.Errorf("%w: parse Sorage daemon.json", ErrUnavailable)
	}
	if rec.Host != "127.0.0.1" || rec.Port < 1 || rec.Port > 65535 || rec.PID <= 0 ||
		strings.TrimSpace(rec.InstallationID) == "" || strings.TrimSpace(rec.Version) == "" {
		return SorageDaemonRecord{}, fmt.Errorf("%w: invalid Sorage daemon.json fields", ErrUnavailable)
	}
	return rec, nil
}

func probeSorageHealthUnauthenticated(ctx context.Context, origin string, rec SorageDaemonRecord) (string, error) {
	address, err := loopbackAddress(origin)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	baseTransport := http11Transport(func(ctx context.Context, _, _ string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, "tcp4", address)
		if err != nil {
			return nil, err
		}
		return &responseHeaderConn{Conn: conn}, nil
	})
	baseTransport.DisableKeepAlives = true
	defer baseTransport.CloseIdleConnections()
	hc := &http.Client{
		Transport: endpointTransport{Transport: baseTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+sorageHealthPath, nil)
	if err != nil {
		return "", fmt.Errorf("%w: build Sorage health request: %w", ErrUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	// Deliberately omit Authorization so no bearer token is ever transmitted
	// before installationId matches daemon.json.
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: Sorage health probe failed: %w", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return "", fmt.Errorf("%w: Sorage health status: %w", ErrUnavailable, err)
	}
	raw, err := readControl(resp.Body)
	if err != nil {
		return "", fmt.Errorf("%w: read Sorage health response: %w", ErrUnavailable, err)
	}
	var health struct {
		OK   bool `json:"ok"`
		Data struct {
			InstallationID string `json:"installationId"`
			Version        string `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &health); err != nil || !health.OK ||
		health.Data.InstallationID != rec.InstallationID || strings.TrimSpace(health.Data.Version) == "" {
		return "", fmt.Errorf("%w: Sorage health identity mismatch", ErrUnavailable)
	}
	return health.Data.Version, nil
}

type sorageRoute struct {
	method   string
	segments []string
}

var sorageGuardRoutes = sync.OnceValues(func() ([]sorageRoute, error) {
	manifest, err := contracts.SorageV016Manifest()
	if err != nil {
		return nil, err
	}
	routes := []sorageRoute{
		{http.MethodGet, strings.Split(sorageHealthPath, "/")},
	}
	for _, op := range manifest.Operations {
		if op.Class == "local_only" || op.Method == "" || op.Path == "" {
			continue
		}
		routes = append(routes, sorageRoute{op.Method, strings.Split(op.Path, "/")})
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
	index, err := contracts.SorageV016Contract()
	if err != nil {
		return "", err
	}
	return ManifestContractDigest(contracts.SorageV016ContractPin, index)
})

// ConnectSorageV1 connects to a live Sorage v0.1.6 daemon on 127.0.0.1 using
// <SORAGE_HOME>/run/daemon.json and Gul's embedded v0.1.6 /api/v1 contract and
// manifest pins, plus a Gul-owned mode 0600 dedicated credential outside
// <SORAGE_HOME>/state/ (R2-12). Replaced by Connect (live Describe) in E29-T1.
func ConnectSorageV1(ctx context.Context, tool domain.ToolRegistration, credPath string, current func() bool) (*Client, error) {
	return ConnectSorageV1WithOptions(ctx, tool, credPath, current, SorageV1Options{})
}

// ConnectSorageV1WithOptions connects to Sorage v0.1.6 with optional token
// SHA-256 pinning or custom constant-time token verification.
func ConnectSorageV1WithOptions(ctx context.Context, tool domain.ToolRegistration, credPath string, current func() bool, opts SorageV1Options) (*Client, error) {
	if !tool.Enabled {
		return nil, ErrUnavailable
	}
	if err := tool.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", contracts.ErrIncompatible, err)
	}
	if tool.ID != domain.ToolSorage || tool.Pin.Kind != domain.PinDigest {
		return nil, contracts.ErrIncompatible
	}
	if tool.Pin.Value != contracts.SorageV016ContractPin {
		return nil, errors.Join(contracts.ErrIncompatible, ErrPinChanged)
	}
	canonicalCredPath, err := resolveSorageCredentialPath(tool.Locator.Path, credPath)
	if err != nil {
		return nil, err
	}
	daemonPath := SorageDaemonRecordPath(tool.Locator.Path)
	rec, err := readSorageDaemonRecord(daemonPath)
	if err != nil {
		return nil, err
	}
	contract, err := contracts.SorageV016Contract()
	if err != nil {
		return nil, err
	}
	indexPin, err := sorageIndexPin()
	if err != nil {
		return nil, err
	}
	manifest, err := contracts.SorageV016Manifest()
	if err != nil {
		return nil, err
	}
	// Verify the embedded contract and manifest digests match the pinned constants.
	pin := contracts.SorageV016APIPin()
	if digest, err := contracts.ContractDigest(contracts.SorageV016Files()); err != nil || digest != pin.ContractDigest {
		return nil, contracts.ErrIncompatible
	}
	if gotPin, err := ManifestContractDigest(pin.ContractDigest, contract); err != nil || gotPin != indexPin {
		return nil, contracts.ErrIncompatible
	}

	sorageHome := tool.Locator.Path
	validateFD := func(file *os.File, _ *unix.Stat_t) error {
		resolvedHome, err := resolveCanonicalPath(sorageHome)
		if err != nil {
			return fmt.Errorf("%w: resolve Sorage home directory", ErrCredential)
		}
		resolvedState, err := resolveCanonicalPath(filepath.Join(resolvedHome, "state"))
		if err != nil {
			return fmt.Errorf("%w: resolve Sorage state directory", ErrCredential)
		}
		fdPath := canonicalCredPath
		if actual, err := descriptorPathFD(int(file.Fd())); err == nil && actual != "" {
			fdPath = actual
		} else if isDarwin {
			return fmt.Errorf("%w: resolve opened credential descriptor path", ErrCredential)
		}
		fi, err := file.Stat()
		if err != nil {
			return fmt.Errorf("%w: stat opened credential descriptor", ErrCredential)
		}
		return checkSorageStateIsolation(resolvedState, fdPath, fi)
	}

	// Verify the Gul-owned credential file locally before any network I/O and
	// capture its SHA-256 digest so in-place substitution triggers VerifyToken
	// failure and invalidates the client binding.
	var pinnedDigest [sha256.Size]byte
	var pinnedDev, pinnedIno uint64
	var pinnedCredInfo os.FileInfo
	var haveStat, captured bool
	probeCred := &CredentialBinding{
		Path: canonicalCredPath,
		ValidateFD: func(file *os.File, st *unix.Stat_t) error {
			if err := validateFD(file, st); err != nil {
				return err
			}
			fi, err := file.Stat()
			if err != nil {
				return fmt.Errorf("%w: stat opened credential descriptor", ErrCredential)
			}
			pinnedCredInfo = fi
			pinnedDev, pinnedIno = uint64(st.Dev), uint64(st.Ino)
			haveStat = true
			return nil
		},
		VerifyToken: func(token []byte) bool {
			if !haveStat {
				return false
			}
			sum := sha256.Sum256(token)
			if opts.TokenSHA256 != nil && subtle.ConstantTimeCompare(sum[:], opts.TokenSHA256[:]) != 1 {
				return false
			}
			if opts.VerifyToken != nil && !opts.VerifyToken(token) {
				return false
			}
			if opts.PinInode != nil && !opts.PinInode(pinnedDev, pinnedIno, sum) {
				return false
			}
			pinnedDigest = sum
			captured = true
			return true
		},
	}
	if _, err := probeCred.authorization(); err != nil {
		return nil, err
	}
	if !captured {
		return nil, fmt.Errorf("%w: credential identity", ErrCredential)
	}

	// Probe GET /api/v1/health WITHOUT any Authorization header first (F-02),
	// verifying installationId parity with daemon.json and non-empty version
	// before constructing the authenticated CredentialBinding client.
	origin := fmt.Sprintf("http://127.0.0.1:%d", rec.Port)
	healthVersion, err := probeSorageHealthUnauthenticated(ctx, origin, rec)
	if err != nil {
		return nil, err
	}

	binding, err := bindSorageFiles(sorageHome, daemonPath, canonicalCredPath, pinnedCredInfo, pinnedDev, pinnedIno, current)
	if err != nil {
		return nil, err
	}
	allowedOps := make([]string, 0, len(manifest.Operations))
	for _, op := range manifest.Operations {
		if op.Class != "local_only" && op.Method != "" {
			allowedOps = append(allowedOps, op.ID)
		}
	}
	cred := &CredentialBinding{
		Tool:                    domain.ToolSorage,
		Origin:                  origin,
		Kind:                    DedicatedClient,
		Path:                    canonicalCredPath,
		DescribePath:            sorageHealthPath,
		AllowedManifestPaths:    []string{sorageHealthPath},
		AllowedOperationIDs:     allowedOps,
		AllowedOperationClasses: []string{"read", "read_with_effect", "action", "destructive", "admin_config"},
		AllowedEventPaths:       []string{"/api/v1/handoffs"},
		ValidateFD: func(file *os.File, st *unix.Stat_t) error {
			if err := validateFD(file, st); err != nil {
				binding.dead.Store(true)
				return err
			}
			if uint64(st.Dev) != pinnedDev || uint64(st.Ino) != pinnedIno {
				binding.dead.Store(true)
				return errors.Join(ErrCredential, ErrInstanceChanged)
			}
			return nil
		},
		VerifyToken: func(token []byte) bool {
			sum := sha256.Sum256(token)
			ok := subtle.ConstantTimeCompare(sum[:], pinnedDigest[:]) == 1
			if ok && opts.VerifyToken != nil {
				ok = opts.VerifyToken(token)
			}
			if !ok {
				binding.dead.Store(true)
			}
			return ok
		},
	}
	ep := Endpoint{
		Current:    current,
		Transport:  LoopbackCredential,
		Origin:     origin,
		Credential: cred,
	}
	c, err := clientForEndpoint(domain.ToolSorage, ep)
	if err != nil {
		return nil, err
	}
	c.file = binding
	c.requestGuard = sorageRequestGuard

	c.operations = make(map[string]contracts.Operation, len(manifest.Operations))
	for _, op := range manifest.Operations {
		if op.Method != "" {
			if err := validateRouteTemplate(op.Path); err != nil {
				c.CloseIdleConnections()
				return nil, err
			}
			c.operations[op.ID] = op
		}
	}
	c.apiPin = pin
	c.instanceID = rec.InstallationID
	c.version = healthVersion
	c.contract = contract
	c.errorProfile = contracts.ProfileSorage
	c.operationErrors = slices.Clone(manifest.Errors)
	c.describe = contracts.Describe{
		Schema:      "aquarium.describe/v1",
		Tool:        domain.ToolSorage,
		ToolVersion: healthVersion,
		InstanceID:  rec.InstallationID,
		Manifest:    sorageHealthPath,
		API: []contracts.API{{
			Base:     pin.Base,
			Contract: pin.ContractKind,
			Digest:   pin.ContractDigest,
			Envelope: pin.Envelope,
		}},
		Events: []contracts.EventSource{contracts.SorageHandoffsPollEvent},
	}
	if err := c.bindEvents(c.describe.Events, nil); err != nil {
		c.CloseIdleConnections()
		return nil, err
	}
	return c, nil
}
