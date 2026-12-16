package serviceclient

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
	"golang.org/x/sys/unix"
)

type TransportKind string

const (
	UDS                TransportKind = "uds"
	LoopbackCredential TransportKind = "loopback-credential"
)

type Endpoint struct {
	// Current fences an issued Haeryong client to its host registration.
	Current    func() bool
	Transport  TransportKind
	SocketPath string
	Origin     string
	Credential *CredentialBinding
}

type CredentialKind string

const (
	DedicatedClient CredentialKind = "dedicated-client"
)

// CredentialBinding is trusted local registration. VerifyToken identifies the
// issued credential by its content and must be safe for concurrent calls.
type CredentialBinding struct {
	Tool                    domain.ToolID
	Origin                  string
	Kind                    CredentialKind
	Path                    string
	DescribePath            string   // Exact locally registered discovery path.
	AllowedManifestPaths    []string // Exact paths. No templates or prefixes.
	AllowedOperationIDs     []string
	AllowedOperationClasses []string
	AllowedEventPaths       []string // Exact declared paths or resource templates.
	VerifyToken             func(token []byte) bool
	ValidateFD              func(file *os.File, st *unix.Stat_t) error
}

var ErrCredential = errors.New("tool credential rejected")

func loopbackAddress(origin string) (string, error) {
	const prefix = "http://127.0.0.1:"
	port, ok := strings.CutPrefix(origin, prefix)
	number, err := strconv.ParseUint(port, 10, 16)
	if !ok || err != nil || number == 0 || port != strconv.FormatUint(number, 10) {
		return "", errors.New("expected a canonical http://127.0.0.1:<port> origin")
	}
	return "127.0.0.1:" + port, nil
}

func bindCredential(tool domain.ToolID, endpoint Endpoint) (*CredentialBinding, error) {
	b := endpoint.Credential
	if b == nil || b.Tool != tool || b.Origin != endpoint.Origin || b.VerifyToken == nil || !filepath.IsAbs(b.Path) {
		return nil, fmt.Errorf("%w: missing or mismatched endpoint binding", ErrCredential)
	}
	if b.Kind != DedicatedClient || tool != domain.ToolSorage {
		return nil, fmt.Errorf("%w: unsupported tool or credential kind", ErrCredential)
	}
	if err := validateDiscoveryPath(b.DescribePath); err != nil || len(b.AllowedManifestPaths) == 0 {
		return nil, fmt.Errorf("%w: missing or invalid discovery paths", ErrCredential)
	}
	for _, route := range b.AllowedManifestPaths {
		if err := validateDiscoveryPath(route); err != nil {
			return nil, fmt.Errorf("%w: invalid bound manifest path", ErrCredential)
		}
	}
	for _, route := range b.AllowedEventPaths {
		if err := validateRouteTemplate(route); err != nil {
			return nil, fmt.Errorf("%w: invalid bound event path", ErrCredential)
		}
	}
	copy := *b
	copy.AllowedManifestPaths = slices.Clone(b.AllowedManifestPaths)
	copy.AllowedOperationIDs = slices.Clone(b.AllowedOperationIDs)
	copy.AllowedOperationClasses = slices.Clone(b.AllowedOperationClasses)
	copy.AllowedEventPaths = slices.Clone(b.AllowedEventPaths)
	return &copy, nil
}

func (b *CredentialBinding) permitsOperation(op contracts.Operation) bool {
	return slices.Contains(b.AllowedOperationIDs, op.ID) &&
		slices.Contains(b.AllowedOperationClasses, op.Class)
}

const maxCredentialBytes = 64 * 1024

var bearerToken = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)

func (b *CredentialBinding) authorization() (string, error) {
	// Nonblocking open prevents a substituted FIFO from stalling the caller
	// before fstat has established the type.
	fd, err := unix.Open(b.Path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", fmt.Errorf("%w: open credential file", ErrCredential)
	}
	file := os.NewFile(uintptr(fd), b.Path)
	defer file.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || !validCredentialStat(&st) {
		return "", fmt.Errorf("%w: credential must be a current-user regular file with mode 0600 and link count 1", ErrCredential)
	}
	if b.ValidateFD != nil {
		if err := b.ValidateFD(file, &st); err != nil {
			return "", err
		}
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxCredentialBytes+1))
	if err != nil || len(raw) > maxCredentialBytes {
		return "", fmt.Errorf("%w: read credential file", ErrCredential)
	}
	// Give the verifier an isolated copy so the bytes it inspects cannot be
	// changed in the Authorization header through a retained slice.
	token := strings.TrimSpace(string(raw))
	if !bearerToken.MatchString(token) || !b.VerifyToken([]byte(token)) {
		return "", fmt.Errorf("%w: credential identity", ErrCredential)
	}
	return "Bearer " + token, nil
}

func validCredentialStat(st *unix.Stat_t) bool {
	return st.Uid == uint32(os.Getuid()) &&
		st.Mode&(unix.S_IFMT|0o7777) == unix.S_IFREG|0o600 &&
		st.Nlink == 1
}
