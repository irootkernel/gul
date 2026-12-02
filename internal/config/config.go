// Package config owns Gul's revisioned, host-local settings.
package config

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/deployment"
	"github.com/rootkernel/gul/internal/domain"
	"golang.org/x/sys/unix"
)

var ErrInvalid = errors.New("Gul settings unavailable")
var ErrConflict = errors.New("Gul settings changed; reload before saving")

const Schema = "gul.config/v1"
const maximumBytes = 64 << 10

type Defaults struct {
	Profile     string `json:"profile"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Role        string `json:"role"`
	Policy      string `json:"policy"`
	EnterToSend bool   `json:"enter_to_send"`
	Theme       string `json:"theme,omitempty"`
}

func ValidTheme(s string) bool {
	return s == "" || s == "system" || s == "light" || s == "dark"
}

// HaeryongOwnerPairing is the temporary D18 Mac-local binding.
type HaeryongOwnerPairing struct {
	Profile          string `json:"profile"`
	Origin           string `json:"origin"`
	LibraryID        string `json:"library_id"`
	CredentialFile   string `json:"credential_file"`
	TokenFingerprint string `json:"token_fingerprint"`
}

func (b HaeryongOwnerPairing) valid() bool {
	port, ok := strings.CutPrefix(b.Origin, "http://127.0.0.1:")
	number, err := strconv.ParseUint(port, 10, 16)
	if !ok || err != nil || number == 0 || port != strconv.FormatUint(number, 10) {
		return false
	}
	sum, err := hex.DecodeString(strings.TrimPrefix(b.TokenFingerprint, "sha256:"))
	return err == nil && len(sum) == 32 && contracts.LibraryID(b.Profile) && contracts.LibraryID(b.LibraryID) &&
		filepath.IsAbs(b.CredentialFile) && filepath.Clean(b.CredentialFile) == b.CredentialFile &&
		!strings.ContainsAny(b.CredentialFile, "\x00\r\n")
}

type Record struct {
	Schema               string                                    `json:"schema"`
	Revision             uint64                                    `json:"revision"`
	Port                 int                                       `json:"port"`
	TailnetHost          string                                    `json:"tailnet_host"`
	DolgoraeExecutable   string                                    `json:"dolgorae_executable"`
	DolgoraeEnabled      *bool                                     `json:"dolgorae_enabled,omitempty"`
	DolgoraeAutoStart    *bool                                     `json:"dolgorae_auto_start,omitempty"`
	DolgoraeSocket       string                                    `json:"dolgorae_socket,omitempty"`
	WorkspaceRoots       []string                                  `json:"workspace_roots"`
	Policies             []string                                  `json:"policies"`
	Defaults             Defaults                                  `json:"defaults"`
	ProvisioningFile     string                                    `json:"provisioning_file,omitempty"`
	SetupComplete        bool                                      `json:"setup_complete"`
	Tools                map[domain.ToolID]domain.ToolRegistration `json:"tools,omitempty"`
	HaeryongOwnerPairing *HaeryongOwnerPairing                     `json:"haeryong_owner_pairing,omitempty"`
	// Zero preserves the default for existing host-local settings files.
	ConversationRetentionDays uint32 `json:"conversation_retention_days,omitempty"`
}

func (r Record) DolgoraeMode() (enabled, autoStart bool) {
	return r.DolgoraeEnabled == nil || *r.DolgoraeEnabled, r.DolgoraeAutoStart == nil || *r.DolgoraeAutoStart
}

type Store struct {
	mu   sync.Mutex
	root string
}

func clone(r Record) Record {
	if r.HaeryongOwnerPairing != nil {
		r.HaeryongOwnerPairing = new(*r.HaeryongOwnerPairing)
	}
	if r.DolgoraeEnabled != nil {
		enabled := *r.DolgoraeEnabled
		r.DolgoraeEnabled = &enabled
	}
	if r.DolgoraeAutoStart != nil {
		autoStart := *r.DolgoraeAutoStart
		r.DolgoraeAutoStart = &autoStart
	}
	r.WorkspaceRoots = slices.Clone(r.WorkspaceRoots)
	r.Policies = slices.Clone(r.Policies)
	if r.Tools != nil {
		tools := make(map[domain.ToolID]domain.ToolRegistration, len(r.Tools))
		for id, tool := range r.Tools {
			tools[id] = tool.Clone()
		}
		r.Tools = tools
	}
	return r
}
func ValidName(s string) bool {
	return len(s) <= 128 && utf8.ValidString(s) && !strings.ContainsAny(s, "/\\") && !strings.ContainsFunc(s, func(r rune) bool { return r < 32 || r == 127 })
}

// NormalizeTailnetEndpoint uses the same endpoint contract as host startup.
func NormalizeTailnetEndpoint(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	u, err := url.Parse("https://" + value)
	if err != nil || u.Host != value || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || len(value) > 253 {
		return "", ErrInvalid
	}
	endpoint := value
	if u.Port() == "" {
		endpoint = net.JoinHostPort(u.Hostname(), "443")
	}
	if _, _, err := deployment.ParseTailnetEndpoint(endpoint); err != nil {
		return "", ErrInvalid
	}
	return endpoint, nil
}

func TailnetURL(endpoint string) string {
	host, port, err := deployment.ParseTailnetEndpoint(endpoint)
	if err != nil {
		return ""
	}
	if port == "443" {
		return "https://" + host + "/"
	}
	return "https://" + endpoint + "/"
}

// ConversationRetention resolves the host-local closed-content policy.
// It never governs unresolved replay material or attachment ownership.
func (r Record) ConversationRetention() (time.Duration, error) {
	days := r.ConversationRetentionDays
	if days == 0 {
		days = 30
	}
	if uint64(days) > uint64(math.MaxInt64/int64(24*time.Hour)) {
		return 0, ErrInvalid
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

func Valid(r Record) bool {
	if r.HaeryongOwnerPairing != nil && !r.HaeryongOwnerPairing.valid() {
		return false
	}
	if _, err := r.ConversationRetention(); err != nil {
		return false
	}
	if r.Schema != Schema || r.Revision == 0 || r.Port < 1 || r.Port > 65535 || len(r.WorkspaceRoots) > 64 || len(r.Policies) > 64 {
		return false
	}
	if r.DolgoraeExecutable != "" && (!filepath.IsAbs(r.DolgoraeExecutable) || filepath.Clean(r.DolgoraeExecutable) != r.DolgoraeExecutable) {
		return false
	}
	if r.DolgoraeSocket != "" && (!filepath.IsAbs(r.DolgoraeSocket) || filepath.Clean(r.DolgoraeSocket) != r.DolgoraeSocket) {
		return false
	}
	if r.TailnetHost != "" {
		normalized, err := NormalizeTailnetEndpoint(r.TailnetHost)
		if err != nil || normalized != r.TailnetHost {
			return false
		}
	}
	for _, root := range r.WorkspaceRoots {
		if !filepath.IsAbs(root) || filepath.Clean(root) != root || strings.ContainsAny(root, "\x00\r\n") {
			return false
		}
		for _, p := range strings.Split(root, string(filepath.Separator)) {
			if strings.EqualFold(p, ".dolgorae") {
				return false
			}
		}
	}
	for _, s := range append(slices.Clone(r.Policies), r.Defaults.Profile, r.Defaults.Model, r.Defaults.Effort, r.Defaults.Role, r.Defaults.Policy) {
		if !ValidName(s) {
			return false
		}
	}
	for id, tool := range r.Tools {
		if id != tool.ID || tool.Validate() != nil {
			return false
		}
	}
	if !ValidTheme(r.Defaults.Theme) {
		return false
	}
	if r.ProvisioningFile != "" && (filepath.Base(r.ProvisioningFile) != r.ProvisioningFile || !strings.HasPrefix(r.ProvisioningFile, "provisioning-") || !strings.HasSuffix(r.ProvisioningFile, ".json")) {
		return false
	}
	return true
}
func privateRoot(root string) error {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return ErrInvalid
	}
	info, err := os.Lstat(root)
	if err != nil {
		return ErrInvalid
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || !info.IsDir() || info.Mode().Perm() != 0700 || info.Mode()&os.ModeSymlink != 0 {
		return ErrInvalid
	}
	actual, err := filepath.EvalSymlinks(root)
	if err != nil || actual != root {
		return ErrInvalid
	}
	return nil
}

// Load never creates files and is safe for diagnose/plist commands.
func Load(root string) (Record, error) {
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return Record{}, os.ErrNotExist
	}
	if err := privateRoot(root); err != nil {
		return Record{}, err
	}
	f, err := openPrivate(filepath.Join(root, "config.json"), unix.O_RDONLY)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Record{}, os.ErrNotExist
		}
		return Record{}, ErrInvalid
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, maximumBytes+1))
	if err != nil || len(body) > maximumBytes {
		return Record{}, ErrInvalid
	}
	var r Record
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || d.Decode(new(any)) != io.EOF || !Valid(r) {
		return Record{}, ErrInvalid
	}
	// Duplicate keys are not accepted as implicit patches.
	tokens := json.NewDecoder(bytes.NewReader(body))
	if err := uniqueJSON(tokens); err != nil {
		return Record{}, ErrInvalid
	}
	return clone(r), nil
}
func uniqueJSON(d *json.Decoder) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			s, ok := k.(string)
			s = strings.ToLower(s)
			if e != nil || !ok || seen[s] {
				return ErrInvalid
			}
			seen[s] = true
			if uniqueJSON(d) != nil {
				return ErrInvalid
			}
		}
		t, err = d.Token()
		if err != nil || t != json.Delim('}') {
			return ErrInvalid
		}
	case json.Delim('['):
		for d.More() {
			if uniqueJSON(d) != nil {
				return ErrInvalid
			}
		}
		t, err = d.Token()
		if err != nil || t != json.Delim(']') {
			return ErrInvalid
		}
	}
	return nil
}
func openPrivate(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, ErrInvalid
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || st.Nlink != 1 {
		f.Close()
		return nil, ErrInvalid
	}
	return f, nil
}
func Open(root string, initial Record) (*Store, error) {
	if err := privateRoot(root); err != nil {
		return nil, err
	}
	s := &Store{root: root}
	err := s.locked(func() error {
		_, err := Load(root)
		if err == nil {
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		initial.Schema = Schema
		initial.Revision = 1
		return s.write(initial)
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}
func (s *Store) locked(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := privateRoot(s.root); err != nil {
		return err
	}
	f, err := openPrivate(filepath.Join(s.root, "config.lock"), unix.O_RDWR|unix.O_CREAT)
	if err != nil {
		return ErrInvalid
	}
	defer f.Close()
	if unix.Flock(int(f.Fd()), unix.LOCK_EX) != nil {
		return ErrInvalid
	}
	defer unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return fn()
}
func (s *Store) Get() (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Load(s.root)
}
func (s *Store) Update(expected uint64, change func(*Record) error) (Record, error) {
	var result Record
	err := s.locked(func() error {
		current, err := Load(s.root)
		if err != nil {
			return err
		}
		result = current
		if current.Revision != expected {
			return ErrConflict
		}
		next := clone(current)
		if err := change(&next); err != nil {
			return err
		}
		if current.Revision == math.MaxUint64 {
			return ErrInvalid
		}
		next.Schema = Schema
		next.Revision = current.Revision + 1
		if err := s.write(next); err != nil {
			return err
		}
		result = clone(next)
		return nil
	})
	return result, err
}
func (s *Store) write(r Record) error {
	if !Valid(r) {
		return ErrInvalid
	}
	body, err := json.Marshal(r)
	if err != nil || len(body) > maximumBytes {
		return ErrInvalid
	}
	f, err := os.CreateTemp(s.root, ".config-*")
	if err != nil {
		return ErrInvalid
	}
	name := f.Name()
	defer os.Remove(name)
	if f.Chmod(0600) != nil {
		f.Close()
		return ErrInvalid
	}
	_, err = f.Write(body)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return ErrInvalid
	}
	target := filepath.Join(s.root, "config.json")
	if old, err := openPrivate(target, unix.O_RDONLY); err == nil {
		old.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		return ErrInvalid
	}
	if os.Rename(name, target) != nil {
		return ErrInvalid
	}
	dir, err := os.Open(s.root)
	if err != nil {
		return ErrInvalid
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return ErrInvalid
	}
	return nil
}
func (s *Store) Root() string { return s.root }

// Effective retains explicit flags for the process lifetime without changing saved state.
func Effective(saved, flags Record, explicit map[string]bool) Record {
	r := clone(saved)
	if explicit["port"] {
		r.Port = flags.Port
	}
	if explicit["tailnet-host"] {
		r.TailnetHost = flags.TailnetHost
	}
	if explicit["dolgorae-executable"] {
		r.DolgoraeExecutable = flags.DolgoraeExecutable
	}
	if explicit["dolgorae-socket"] {
		r.DolgoraeSocket = flags.DolgoraeSocket
	}
	if explicit["workspace-root"] {
		r.WorkspaceRoots = slices.Clone(flags.WorkspaceRoots)
	}
	if explicit["policy"] {
		r.Policies = slices.Clone(flags.Policies)
	}
	return r
}
