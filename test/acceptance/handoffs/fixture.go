package handoffs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	DefaultInstallation = "1a2b3c4d-0000-4000-8000-000000000179"
	DefaultVersion      = "0.1.6"
	StateTokenCanary    = "sorage-state-api-token-canary-secret"
	ForbiddenCanary     = "SORAGE_FORBIDDEN_ROUTE_CANARY"

	CanaryBindingDir    = "/Users/canary/private/sorage-alpha-workspace"
	CanaryBindingInst   = "inst-canary-binding-internal"
	CanarySenderPath    = "/Users/canary/unregistered/sender-dir"
	CanaryWorkspaceKey  = "wskey-canary-internal-99"
	CanaryStorageKey    = "/var/canary/vault/artifacts/h-1/r-1.md"
	CanaryBodyPath      = "/Users/canary/.sorage/vault/channels/ch-001/msg-1.md"
	CanaryVaultPath     = "/Users/canary/.sorage/vault"
	CanaryNativeErrText = "NATIVE_ERROR_LEAK_CANARY_/Users/canary/.sorage/state/api-token"
)

// Canaries lists every host path, internal handle, and native error token that
// the fixture embeds in upstream payloads and that Gul must strip before
// returning responses to browsers.
var Canaries = []string{
	CanaryBindingDir,
	CanaryBindingInst,
	CanarySenderPath,
	CanaryWorkspaceKey,
	CanaryStorageKey,
	CanaryBodyPath,
	CanaryVaultPath,
	CanaryNativeErrText,
	StateTokenCanary,
	ForbiddenCanary,
}

type Options struct {
	InstallationID string
	Version        string
	EnableEPIC028  bool // Opt-in non-normative Sorage EPIC-028 context_refs fixture mode.
}

type Call struct {
	Method  string
	Path    string
	Query   string
	Headers http.Header
	Body    string
}

type HandoffRecord struct {
	ID                     string
	Title                  string
	Summary                string
	State                  string
	RowVersion             int
	Revision               int
	Pinned                 bool
	Archived               bool
	SenderProjectID        string
	SenderSlug             string
	SenderName             string
	SenderPath             string
	RecipientID            string
	RecipientSlug          string
	RecipientName          string
	CreatedAt              string
	UpdatedAt              string
	ContextRefs            []string
	ArtifactBody           []byte
	ArtifactETag           string
	ReviewNote             *ReviewNoteRecord
	FirstFetchedAt         string
	PendingDeletionRequest bool
}

type ReviewNoteRecord struct {
	ID         string
	HandoffID  string
	Revision   int
	Body       string
	CreatedAt  string
	UpdatedAt  string
	RowVersion int
}

type MemoRecord struct {
	ID          string
	ProjectID   string
	Title       string
	Body        string
	State       string
	RowVersion  int
	CreatedAt   string
	UpdatedAt   string
	ContextRefs []string
}

type ProjectRecord struct {
	ID          string
	Slug        string
	DisplayName string
	Archived    bool
	CreatedAt   string
	UpdatedAt   string
}

type ChannelParticipantRecord struct {
	Handle    string
	Role      string
	AddedAt   string
	RemovedAt string
}

type ChannelMessageRecord struct {
	Seq         int
	Kind        string
	From        string
	To          string
	Ref         string
	Body        *string
	BodyPath    string
	BodyPending bool
	Handled     bool
	HandledAt   string
	HandleNote  string
	CreatedAt   string
}

type ChannelRecord struct {
	ID           string
	Name         string
	Title        string
	State        string
	Main         string
	Participants []ChannelParticipantRecord
	Messages     []ChannelMessageRecord
	CreatedAt    string
	ClosedAt     string
}

type faultRule struct {
	status int
	code   string
}

type memoReplayEntry struct {
	op          string
	payloadHash string
	response    []byte
}

// Fixture is a non-normative in-process Sorage Gate K6 UDS contract fixture
// for Gul E29 acceptance and regression tests.
type Fixture struct {
	Root           string
	SocketPath     string
	StateTokenPath string

	mu             sync.Mutex
	installationID string
	epoch          string
	version        string
	enableEPIC028  bool
	listener       *net.UnixListener
	server         *http.Server
	pid            int
	startedAt      time.Time
	configRevision int
	gitBackup      map[string]any

	projects            []ProjectRecord
	handoffs            []*HandoffRecord
	memos               []*MemoRecord
	channels            []*ChannelRecord
	capabilities        []string
	memoReplays         map[string]memoReplayEntry
	faults              map[string]faultRule
	nextCursorOverrides map[string]string
	calls               []Call
}

func Start(t *testing.T, opts Options) *Fixture {
	t.Helper()
	fx, err := Serve(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fx.Close() })
	return fx
}

func Serve(opts Options) (*Fixture, error) {
	root, err := os.MkdirTemp("/tmp", "e29-fx-*")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(root, 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "run"), 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := os.Chmod(filepath.Join(root, "run"), 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "state"), 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	stateTokenPath := filepath.Join(root, "state", "api-token")
	if err := os.WriteFile(stateTokenPath, []byte(StateTokenCanary+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	inst := opts.InstallationID
	if inst == "" {
		inst = DefaultInstallation
	}
	ver := opts.Version
	if ver == "" {
		ver = DefaultVersion
	}
	fx := &Fixture{
		Root:           root,
		SocketPath:     filepath.Join(root, "run", "daemon.sock"),
		StateTokenPath: stateTokenPath,
		installationID: inst,
		epoch:          inst,
		version:        ver,
		enableEPIC028:  opts.EnableEPIC028,
		pid:            os.Getpid(),
		configRevision: 3,
		gitBackup: map[string]any{
			"enabled":                   false,
			"largeArtifactWarningBytes": 10485760,
			"schedule": map[string]any{
				"at":                    "03:00",
				"timezone":              "UTC",
				"catchUpAfterMissedRun": true,
			},
			"push": map[string]any{
				"enabled": false,
				"remote":  "origin",
				"branch":  "main",
			},
			"localRepoPath": CanaryVaultPath,
		},
		memoReplays:         map[string]memoReplayEntry{},
		faults:              map[string]faultRule{},
		nextCursorOverrides: map[string]string{},
	}
	fx.seedDefault()
	if err := fx.startListener(); err != nil {
		_ = fx.Close()
		return nil, err
	}
	return fx, nil
}

func (f *Fixture) seedDefault() {
	now := "2026-12-16T10:00:00Z"
	later := "2026-12-16T10:05:00Z"
	f.projects = []ProjectRecord{
		{ID: "11111111-1111-4111-8111-111111111111", Slug: "alpha", DisplayName: "Alpha Project", CreatedAt: now, UpdatedAt: now},
		{ID: "22222222-2222-4222-8222-222222222222", Slug: "beta", DisplayName: "Beta Project", CreatedAt: now, UpdatedAt: later},
	}
	body1 := []byte("# Handoff 1 Artifact\n\nSafe markdown body for range and download verification.\n")
	body2 := []byte("# Handoff 2 Artifact\n\nSecond handoff artifact bytes.\n")
	f.handoffs = []*HandoffRecord{
		{
			ID:              "h-001",
			Title:           "API Contract Handoff",
			Summary:         "Ready for recipient review",
			State:           "pending",
			RowVersion:      1,
			Revision:        1,
			SenderProjectID: "", // Unregistered sender to exercise senderPathSnapshot stripping.
			SenderSlug:      "",
			SenderName:      "External Sender",
			SenderPath:      CanarySenderPath,
			RecipientID:     "22222222-2222-4222-8222-222222222222",
			RecipientSlug:   "beta",
			RecipientName:   "Beta Project",
			CreatedAt:       now,
			UpdatedAt:       later,
			ArtifactBody:    body1,
			ArtifactETag:    `"etag-h-001-r1"`,
			ReviewNote: &ReviewNoteRecord{
				ID:         "rn-001",
				HandoffID:  "h-001",
				Revision:   1,
				Body:       "Needs one minor follow-up.",
				CreatedAt:  now,
				UpdatedAt:  later,
				RowVersion: 1,
			},
		},
		{
			ID:              "h-002",
			Title:           "Pinned Release Notes",
			Summary:         "Pinned handoff for deletion guard",
			State:           "accepted",
			RowVersion:      2,
			Revision:        1,
			Pinned:          true,
			SenderProjectID: "11111111-1111-4111-8111-111111111111",
			SenderSlug:      "alpha",
			SenderName:      "Alpha Project",
			SenderPath:      CanaryBindingDir,
			RecipientID:     "22222222-2222-4222-8222-222222222222",
			RecipientSlug:   "beta",
			RecipientName:   "Beta Project",
			CreatedAt:       now,
			UpdatedAt:       now,
			ArtifactBody:    body2,
			ArtifactETag:    `"etag-h-002-r1"`,
		},
		{
			ID:              "h-003",
			Title:           "Third Page Handoff",
			Summary:         "Exercises nextCursor pagination",
			State:           "pending",
			RowVersion:      1,
			Revision:        1,
			SenderProjectID: "11111111-1111-4111-8111-111111111111",
			SenderSlug:      "alpha",
			SenderName:      "Alpha Project",
			SenderPath:      CanaryBindingDir,
			RecipientID:     "22222222-2222-4222-8222-222222222222",
			RecipientSlug:   "beta",
			RecipientName:   "Beta Project",
			CreatedAt:       now,
			UpdatedAt:       "2026-12-16T09:55:00Z",
			ArtifactBody:    []byte("third artifact\n"),
			ArtifactETag:    `"etag-h-003-r1"`,
		},
	}
	f.memos = []*MemoRecord{
		{
			ID:         "m-001",
			ProjectID:  "11111111-1111-4111-8111-111111111111",
			Title:      "Follow up on schema",
			Body:       "Check pagination bounds before Phase 2.",
			State:      "open",
			RowVersion: 1,
			CreatedAt:  now,
			UpdatedAt:  later,
		},
		{
			ID:         "m-002",
			ProjectID:  "22222222-2222-4222-8222-222222222222",
			Title:      "Second memo for paging",
			Body:       "Exercises memo list pagination.",
			State:      "open",
			RowVersion: 1,
			CreatedAt:  now,
			UpdatedAt:  now,
		},
	}
	msg1Body := "Finished /api/v1/changes adapter at /Users/canary/work/adapter.go"
	msg3Body := "Please review page continuation next."
	closedBody := "Release notes archived."
	f.channels = []*ChannelRecord{
		{
			ID:        "33333333-3333-4333-8333-333333333331",
			Name:      "ops-coord",
			Title:     "Operations Coordination",
			State:     "open",
			Main:      "lead",
			CreatedAt: now,
			Participants: []ChannelParticipantRecord{
				{Handle: "lead", Role: "main", AddedAt: now},
				{Handle: "worker-1", Role: "worker", AddedAt: now},
				{Handle: "judge-1", Role: "judge", AddedAt: now, RemovedAt: later},
			},
			Messages: []ChannelMessageRecord{
				{
					Seq:         1,
					Kind:        "report",
					From:        "worker-1",
					To:          "lead",
					Ref:         "E29-T1",
					Body:        &msg1Body,
					BodyPath:    CanaryBodyPath,
					BodyPending: false,
					Handled:     true,
					HandledAt:   later,
					HandleNote:  "Verified at /Users/canary/notes/ack.txt",
					CreatedAt:   now,
				},
				{
					Seq:         2,
					Kind:        "question",
					From:        "worker-1",
					To:          "",
					Ref:         "E29-T2",
					Body:        nil,
					BodyPath:    CanaryBodyPath,
					BodyPending: true,
					Handled:     false,
					CreatedAt:   later,
				},
				{
					Seq:         3,
					Kind:        "relay_request",
					From:        "lead",
					To:          "worker-1",
					Ref:         "",
					Body:        &msg3Body,
					BodyPath:    CanaryBodyPath,
					BodyPending: false,
					Handled:     false,
					CreatedAt:   "2026-12-16T10:10:00Z",
				},
			},
		},
		{
			ID:        "33333333-3333-4333-8333-333333333332",
			Name:      "release-archive",
			Title:     "Closed Release Room",
			State:     "closed",
			Main:      "lead",
			CreatedAt: "2026-12-15T10:00:00Z",
			ClosedAt:  "2026-12-15T12:00:00Z",
			Participants: []ChannelParticipantRecord{
				{Handle: "lead", Role: "main", AddedAt: "2026-12-15T10:00:00Z"},
			},
			Messages: []ChannelMessageRecord{
				{
					Seq:         1,
					Kind:        "report",
					From:        "lead",
					Body:        &closedBody,
					BodyPath:    CanaryBodyPath,
					BodyPending: false,
					Handled:     true,
					HandledAt:   "2026-12-15T11:00:00Z",
					CreatedAt:   "2026-12-15T10:30:00Z",
				},
			},
		},
	}
}

func (f *Fixture) Registration() domain.ToolRegistration {
	return domain.ToolRegistration{
		ID:      domain.ToolSorage,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: f.Root},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageContractPin},
	}
}

func (f *Fixture) startListener() error {
	_ = os.Remove(f.SocketPath)
	rawLn, err := net.Listen("unix", f.SocketPath)
	if err != nil {
		return err
	}
	ln := rawLn.(*net.UnixListener)
	if err := os.Chmod(f.SocketPath, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	srv := &http.Server{Handler: http.HandlerFunc(f.serveHTTP)}
	f.mu.Lock()
	f.listener = ln
	f.server = srv
	f.startedAt = time.Now().UTC()
	f.pid++
	record := map[string]any{
		"pid":            f.pid,
		"socketPath":     f.SocketPath,
		"startedAt":      f.startedAt.Format(time.RFC3339Nano),
		"version":        f.version,
		"installationId": f.installationID,
	}
	f.mu.Unlock()
	raw, err := json.Marshal(record)
	if err != nil {
		_ = ln.Close()
		return err
	}
	daemonPath := filepath.Join(f.Root, "run", "daemon.json")
	tmpPath := daemonPath + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		_ = ln.Close()
		return err
	}
	if err := os.Rename(tmpPath, daemonPath); err != nil {
		_ = ln.Close()
		return err
	}
	go func() { _ = srv.Serve(ln) }()
	return nil
}

// Stop closes the UDS HTTP server and removes run/daemon.json and run/daemon.sock,
// matching `sorage daemon stop`.
func (f *Fixture) Stop() error {
	err := f.stopServer(true)
	_ = os.Remove(filepath.Join(f.Root, "run", "daemon.json"))
	_ = os.Remove(f.SocketPath)
	return err
}

// StopKeepStaleDaemonJSON closes the HTTP server while leaving daemon.json and
// daemon.sock on disk to simulate a crashed daemon.
func (f *Fixture) StopKeepStaleDaemonJSON() error {
	return f.stopServer(false)
}

func (f *Fixture) stopServer(unlink bool) error {
	f.mu.Lock()
	srv := f.server
	ln := f.listener
	f.server = nil
	f.listener = nil
	f.mu.Unlock()
	var err error
	if ln != nil {
		ln.SetUnlinkOnClose(unlink)
	}
	if srv != nil {
		err = srv.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
	return err
}

// Restart stops the current listener and starts a new UDS listener with a fresh
// daemon.sock inode and rewritten daemon.json.
func (f *Fixture) Restart() error {
	_ = f.Stop()
	return f.startListener()
}

// ForbidStateTokenRead chmods <Root>/state/api-token to 0000 for the duration
// of the test (restoring 0600 in t.Cleanup) and verifies that direct reads fail
// with permission denied, proving Gul never opens or reads Sorage's root token.
func (f *Fixture) ForbidStateTokenRead(t *testing.T) {
	t.Helper()
	if err := os.Chmod(f.StateTokenPath, 0o000); err != nil {
		t.Fatalf("chmod 0000 %s: %v", f.StateTokenPath, err)
	}
	t.Cleanup(func() { _ = os.Chmod(f.StateTokenPath, 0o600) })
	if _, err := os.ReadFile(f.StateTokenPath); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected permission error reading chmod-0000 %s, got %v", f.StateTokenPath, err)
	}
}

func (f *Fixture) Close() error {
	_ = os.Chmod(f.StateTokenPath, 0o600)
	err := f.Stop()
	err = errors.Join(err, os.RemoveAll(f.Root))
	return err
}

func (f *Fixture) Fail(op string, status int, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == "" {
		delete(f.faults, op)
		return
	}
	f.faults[op] = faultRule{status: status, code: code}
}

func (f *Fixture) SetInstallation(id string) {
	f.mu.Lock()
	f.installationID = id
	f.mu.Unlock()
}

// RotateEpoch updates the runtime.changes epoch UUID to exercise fanin resync.
func (f *Fixture) RotateEpoch(epoch string) {
	f.mu.Lock()
	f.epoch = epoch
	f.mu.Unlock()
}

// ConfigETag returns the current configuration ETag for If-Match tests.
func (f *Fixture) ConfigETag() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.configETagLocked()
}

func (f *Fixture) configETagLocked() string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("config-rev-%d", f.configRevision)))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// SetNextCursorOverride injects a synthetic nextCursor value for handoff.list
// or memo.list (empty string clears the override).
func (f *Fixture) SetNextCursorOverride(op, cursor string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cursor == "" {
		delete(f.nextCursorOverrides, op)
		return
	}
	f.nextCursorOverrides[op] = cursor
}

func (f *Fixture) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Call, len(f.calls))
	for i, c := range f.calls {
		c.Headers = c.Headers.Clone()
		out[i] = c
	}
	return out
}

func (f *Fixture) ResetCalls() {
	f.mu.Lock()
	f.calls = nil
	f.mu.Unlock()
}

// SetCapabilities overrides the capabilities advertised by /aquarium/v1/describe
// (pass nil to restore the default ["handoffs", "memos", "channels.read", "context_refs"]).
func (f *Fixture) SetCapabilities(caps []string) {
	f.mu.Lock()
	if caps == nil {
		f.capabilities = nil
	} else {
		f.capabilities = append([]string(nil), caps...)
	}
	f.mu.Unlock()
}

// AddChannelMessage appends a message to the named/UUID Channel, bumping the
// domains.channels marker in runtime.changes.
func (f *Fixture) AddChannelMessage(channelKey string, msg ChannelMessageRecord) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := f.findChannelLocked(channelKey)
	if ch == nil {
		return false
	}
	if msg.Seq <= 0 {
		maxSeq := 0
		for _, m := range ch.Messages {
			if m.Seq > maxSeq {
				maxSeq = m.Seq
			}
		}
		msg.Seq = maxSeq + 1
	}
	if msg.BodyPath == "" {
		msg.BodyPath = CanaryBodyPath
	}
	ch.Messages = append(ch.Messages, msg)
	return true
}

func (f *Fixture) AddHandoff(h HandoffRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := h
	f.handoffs = append([]*HandoffRecord{&cp}, f.handoffs...)
}

func (f *Fixture) UpdateHandoff(id string, fn func(*HandoffRecord)) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, h := range f.handoffs {
		if h.ID == id {
			fn(h)
			return true
		}
	}
	return false
}

func (f *Fixture) FirstFetchedAt(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, h := range f.handoffs {
		if h.ID == id {
			return h.FirstFetchedAt
		}
	}
	return ""
}

func (f *Fixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	bodyBytes, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	inst := f.installationID
	ver := f.version
	startedAt := f.startedAt
	f.calls = append(f.calls, Call{
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   r.URL.RawQuery,
		Headers: r.Header.Clone(),
		Body:    string(bodyBytes),
	})
	f.mu.Unlock()

	// Gate K6 UDS Host check (HTTP 421 HOST_NOT_ALLOWED otherwise).
	if r.Host != "localhost" {
		writeSorageError(w, http.StatusMisdirectedRequest, "HOST_NOT_ALLOWED")
		return
	}

	// Gate K6 live Aquarium discovery endpoints (bearer-free over UDS).
	if r.Method == http.MethodGet && r.URL.Path == "/aquarium/v1/describe" {
		f.mu.Lock()
		caps := f.capabilities
		epic028 := f.enableEPIC028
		f.mu.Unlock()
		if caps == nil {
			caps = []string{"handoffs", "memos", "channels.read"}
			if epic028 {
				caps = append(caps, "context_refs")
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"schema":       "aquarium.describe/v1",
			"tool":         string(domain.ToolSorage),
			"tool_version": ver,
			"instance_id":  inst,
			"peer_check":   "path-permissions",
			"api": []map[string]any{{
				"base":     contracts.SorageBase,
				"contract": contracts.SorageKind,
				"digest":   contracts.SorageContractPin,
				"envelope": string(contracts.ProfileSorage),
			}},
			"manifest": contracts.SorageManifestPath,
			"events": []map[string]any{{
				"mode":      contracts.SorageChangesPollEvent.Mode,
				"scope":     contracts.SorageChangesPollEvent.Scope,
				"operation": contracts.SorageChangesPollEvent.Operation,
				"marker":    contracts.SorageChangesPollEvent.Marker,
			}},
			"required_headers": []string{},
			"capabilities":     caps,
			"content_origins":  []string{},
		})
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == contracts.SorageManifestPath {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(contracts.SorageManifestBytes())
		return
	}

	// D9 passive-read guard: Aquarium-Passive-Read: 1 is forbidden on mutations
	// and on read_with_effect handoff.content.
	if r.Header.Get("Aquarium-Passive-Read") == "1" {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
			strings.HasSuffix(r.URL.Path, "/artifact/content") {
			writeSorageError(w, http.StatusUnprocessableEntity, "CONFIG_INVALID")
			return
		}
	}

	// Health probe.
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/health" {
		if f.maybeFault(w, "runtime.identity") {
			return
		}
		writeSorageOK(w, map[string]any{
			"status":         "ok",
			"version":        ver,
			"installationId": inst,
			"startedAt":      startedAt.Format(time.RFC3339),
			"vaultPath":      CanaryVaultPath,
		})
		return
	}

	// Deterministic zero-write per-domain change markers (runtime.changes).
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/changes" {
		f.handleRuntimeChanges(w, r)
		return
	}

	// Forbidden / local_only routes emit ForbiddenCanary so tests catch leaks.
	if isForbiddenRoute(r.Method, r.URL.Path) {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok": false,
			"error": map[string]any{
				"code":    "FORBIDDEN_ACTOR",
				"message": ForbiddenCanary,
			},
			"meta": map[string]any{"requestId": nextRequestID()},
		})
		return
	}

	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/api/v1/projects":
		f.handleProjectList(w)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/projects/"):
		f.handleProjectGet(w, strings.TrimPrefix(path, "/api/v1/projects/"))
	case r.Method == http.MethodGet && path == "/api/v1/handoffs":
		f.handleHandoffList(w, r)
	case f.enableEPIC028 && r.Method == http.MethodPost && path == "/api/v1/handoffs":
		f.handleHandoffCreateEPIC028(w, r, bodyBytes)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/handoffs/") && strings.HasSuffix(path, "/artifact/content"):
		id := trimMiddle(path, "/api/v1/handoffs/", "/artifact/content")
		f.handleHandoffContent(w, r, id)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/handoffs/") && strings.HasSuffix(path, "/artifact"):
		id := trimMiddle(path, "/api/v1/handoffs/", "/artifact")
		f.handleHandoffArtifact(w, id)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/handoffs/") && strings.HasSuffix(path, "/review-note"):
		id := trimMiddle(path, "/api/v1/handoffs/", "/review-note")
		f.handleReviewNoteGet(w, id)
	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/api/v1/handoffs/") && strings.HasSuffix(path, "/review-note"):
		id := trimMiddle(path, "/api/v1/handoffs/", "/review-note")
		f.handleReviewNoteRemove(w, r, id, bodyBytes)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/handoffs/") && strings.HasSuffix(path, "/events"):
		id := trimMiddle(path, "/api/v1/handoffs/", "/events")
		f.handleHandoffEvents(w, id)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/handoffs/") && !strings.Contains(strings.TrimPrefix(path, "/api/v1/handoffs/"), "/"):
		id := strings.TrimPrefix(path, "/api/v1/handoffs/")
		f.handleHandoffGet(w, id)
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/api/v1/handoffs/"):
		f.handleHandoffMutation(w, path, bodyBytes)
	case r.Method == http.MethodGet && path == "/api/v1/memos":
		f.handleMemoList(w, r)
	case r.Method == http.MethodPost && path == "/api/v1/memos":
		f.handleMemoAdd(w, r, bodyBytes)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/memos/") && !strings.Contains(strings.TrimPrefix(path, "/api/v1/memos/"), "/"):
		f.handleMemoGet(w, r, strings.TrimPrefix(path, "/api/v1/memos/"))
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/api/v1/memos/") && !strings.Contains(strings.TrimPrefix(path, "/api/v1/memos/"), "/"):
		f.handleMemoUpdate(w, r, strings.TrimPrefix(path, "/api/v1/memos/"), bodyBytes)
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/api/v1/memos/"):
		f.handleMemoStateMutation(w, r, path, bodyBytes)
	case r.Method == http.MethodGet && path == "/api/v1/channels":
		f.handleChannelList(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/channels/") && strings.HasSuffix(path, "/messages"):
		chKey := trimMiddle(path, "/api/v1/channels/", "/messages")
		f.handleChannelMessages(w, r, chKey)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/api/v1/channels/") && !strings.Contains(strings.TrimPrefix(path, "/api/v1/channels/"), "/"):
		f.handleChannelGet(w, strings.TrimPrefix(path, "/api/v1/channels/"))
	case r.Method == http.MethodGet && path == "/api/v1/config":
		f.handleConfigGet(w)
	case r.Method == http.MethodPut && path == "/api/v1/config":
		f.handleConfigUpdate(w, r, bodyBytes)
	case r.Method == http.MethodPost && path == "/api/v1/runtime/reload":
		f.handleRuntimeReload(w)
	case r.Method == http.MethodPost && path == "/api/v1/runtime/restart":
		f.handleRuntimeRestart(w)
	case r.Method == http.MethodPost && strings.HasPrefix(path, "/api/v1/backup/"):
		f.handleBackup(w, strings.TrimPrefix(path, "/api/v1/backup/"), bodyBytes)
	default:
		writeSorageError(w, http.StatusNotFound, "NOT_FOUND")
	}
}

func (f *Fixture) handleRuntimeChanges(w http.ResponseWriter, r *http.Request) {
	if f.maybeFault(w, "runtime.changes") {
		return
	}
	if len(r.URL.RawQuery) > 0 {
		writeSorageError(w, http.StatusUnprocessableEntity, "CONFIG_INVALID")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	hRaw, _ := json.Marshal(f.handoffs)
	mRaw, _ := json.Marshal(f.memos)
	cRaw, _ := json.Marshal(f.channels)
	hSum := sha256.Sum256(hRaw)
	mSum := sha256.Sum256(mRaw)
	cSum := sha256.Sum256(cRaw)
	hHex := hex.EncodeToString(hSum[:])
	mHex := hex.EncodeToString(mSum[:])
	cHex := hex.EncodeToString(cSum[:])
	allSum := sha256.Sum256([]byte(f.epoch + ":" + hHex + ":" + mHex + ":" + cHex))
	writeSorageOK(w, map[string]any{
		"epoch":  f.epoch,
		"marker": hex.EncodeToString(allSum[:]),
		"domains": map[string]any{
			"handoffs": hHex,
			"memos":    mHex,
			"channels": cHex,
		},
		"vaultPath": CanaryVaultPath,
	})
}

func (f *Fixture) handleConfigGet(w http.ResponseWriter) {
	f.mu.Lock()
	rev := f.configRevision
	etag := f.configETagLocked()
	f.mu.Unlock()
	w.Header().Set("ETag", etag)
	writeSorageOK(w, map[string]any{
		"config": map[string]any{
			"configRevision": rev,
		},
		"vaultPath": CanaryVaultPath,
	})
}

func isForbiddenRoute(method, path string) bool {
	switch {
	case path == "/api/v1/diagnostics",
		path == "/api/v1/handoffs/upload",
		path == "/api/v1/handoffs/import-path",
		path == "/api/v1/vault/move",
		path == "/api/v1/token/rotate",
		strings.HasSuffix(path, "/revise"),
		strings.HasSuffix(path, "/artifact/reveal"),
		strings.HasSuffix(path, "/bind"),
		method == http.MethodPost && path == "/api/v1/projects",
		method != http.MethodGet && strings.HasPrefix(path, "/api/v1/channels"):
		return true
	}
	return false
}

func (f *Fixture) maybeFault(w http.ResponseWriter, op string) bool {
	f.mu.Lock()
	rule, ok := f.faults[op]
	f.mu.Unlock()
	if !ok {
		return false
	}
	writeSorageError(w, rule.status, rule.code)
	return true
}

func (f *Fixture) handleProjectList(w http.ResponseWriter) {
	if f.maybeFault(w, "project.list") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]map[string]any, 0, len(f.projects))
	for _, p := range f.projects {
		items = append(items, map[string]any{
			"project": map[string]any{
				"id":          p.ID,
				"slug":        p.Slug,
				"displayName": p.DisplayName,
				"status":      "active",
				"createdAt":   p.CreatedAt,
				"updatedAt":   p.UpdatedAt,
			},
			"bindingCount": 1,
			"unbound":      false,
		})
	}
	writeSorageOK(w, items)
}

func (f *Fixture) handleProjectGet(w http.ResponseWriter, slug string) {
	if f.maybeFault(w, "project.get") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.projects {
		if p.Slug == slug || p.ID == slug {
			status := "active"
			if p.Archived {
				status = "archived"
			}
			writeSorageOK(w, map[string]any{
				"project": map[string]any{
					"id":          p.ID,
					"slug":        p.Slug,
					"displayName": p.DisplayName,
					"status":      status,
					"archived":    p.Archived,
					"createdAt":   p.CreatedAt,
					"updatedAt":   p.UpdatedAt,
				},
				"bindingCount": 1,
				"bindings": []map[string]any{{
					"id":             "bind-" + p.Slug,
					"projectId":      p.ID,
					"bindingKind":    "git_repository",
					"directory":      CanaryBindingDir,
					"physicalPath":   CanaryBindingDir,
					"installationId": CanaryBindingInst,
					"active":         true,
					"createdAt":      p.CreatedAt,
					"updatedAt":      p.UpdatedAt,
				}},
			})
			return
		}
	}
	writeSorageError(w, http.StatusNotFound, "PROJECT_NOT_FOUND")
}

func (f *Fixture) handleHandoffList(w http.ResponseWriter, r *http.Request) {
	if f.maybeFault(w, "handoff.list") {
		return
	}
	q := r.URL.Query()
	// Reject non-RFC3339 updatedSince (like "null" or a digest) just like Sorage v0.1.6.
	if since := q.Get("updatedSince"); since != "" {
		if _, err := time.Parse(time.RFC3339Nano, since); err != nil {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
	}
	offset := 0
	if cur := q.Get("cursor"); cur != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(cur, "hcur-"))
		if err != nil || !strings.HasPrefix(cur, "hcur-") || n < 0 {
			writeSorageError(w, http.StatusUnprocessableEntity, "CURSOR_INVALID")
			return
		}
		offset = n
	}
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 200 {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		limit = n
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	filtered := make([]*HandoffRecord, 0, len(f.handoffs))
	for _, h := range f.handoffs {
		if h.Archived && q.Get("includeArchived") != "true" {
			continue
		}
		if st := q.Get("state"); st != "" && h.State != st {
			continue
		}
		filtered = append(filtered, h)
	}
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := min(offset+limit, len(filtered))
	page := make([]map[string]any, 0, end-offset)
	for _, h := range filtered[offset:end] {
		page = append(page, f.handoffView(h))
	}
	var nextCursor any = nil
	if end < len(filtered) {
		nextCursor = fmt.Sprintf("hcur-%d", end)
	}
	if override, ok := f.nextCursorOverrides["handoff.list"]; ok {
		nextCursor = override
	}
	writeSorageOK(w, map[string]any{
		"handoffs":   page,
		"nextCursor": nextCursor,
	})
}

func (f *Fixture) handleHandoffGet(w http.ResponseWriter, id string) {
	if f.maybeFault(w, "handoff.get") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.findHandoffLocked(id)
	if h == nil {
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	writeSorageOK(w, f.handoffView(h))
}

func (f *Fixture) handleHandoffArtifact(w http.ResponseWriter, id string) {
	if f.maybeFault(w, "handoff.artifact") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.findHandoffLocked(id)
	if h == nil {
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	writeSorageOK(w, map[string]any{"artifact": artifactView(h)})
}

func (f *Fixture) handleHandoffContent(w http.ResponseWriter, r *http.Request, id string) {
	if f.maybeFault(w, "handoff.content") {
		return
	}
	disp := r.URL.Query().Get("disposition")
	if disp != "" && disp != "attachment" {
		writeSorageError(w, http.StatusUnprocessableEntity, "CONFIG_INVALID")
		return
	}
	f.mu.Lock()
	h := f.findHandoffLocked(id)
	if h == nil {
		f.mu.Unlock()
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	if h.FirstFetchedAt == "" {
		h.FirstFetchedAt = time.Now().UTC().Format(time.RFC3339)
	}
	content := append([]byte(nil), h.ArtifactBody...)
	etag := h.ArtifactETag
	f.mu.Unlock()

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	if disp == "attachment" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.md"`, id))
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Accept-Ranges", "bytes")
	size := len(content)
	if rng := r.Header.Get("Range"); rng != "" {
		if ifRange := r.Header.Get("If-Range"); ifRange == "" || ifRange == etag {
			start, end, ok := parseByteRange(rng, size)
			if !ok {
				// Sorage v0.1.6 returns 416 with an empty body and Content-Range: bytes */<size>.
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			slice := content[start : end+1]
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
			w.Header().Set("Content-Length", strconv.Itoa(len(slice)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(slice)
			return
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(size))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func parseByteRange(header string, size int) (int, int, bool) {
	spec, ok := strings.CutPrefix(header, "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	startStr, endStr, ok := strings.Cut(spec, "-")
	if !ok || startStr == "" {
		return 0, 0, false
	}
	start, err := strconv.Atoi(startStr)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if endStr != "" {
		end, err = strconv.Atoi(endStr)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= size {
			end = size - 1
		}
	}
	return start, end, true
}

func (f *Fixture) handleReviewNoteGet(w http.ResponseWriter, id string) {
	if f.maybeFault(w, "handoff.review_note.get") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.findHandoffLocked(id)
	if h == nil {
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	if h.ReviewNote == nil {
		writeSorageOK(w, nil)
		return
	}
	writeSorageOK(w, map[string]any{
		"id":              h.ReviewNote.ID,
		"handoffId":       h.ReviewNote.HandoffID,
		"authorKind":      "project",
		"authorProjectId": h.RecipientID,
		"targetRevision":  h.ReviewNote.Revision,
		"body":            h.ReviewNote.Body,
		"createdAt":       h.ReviewNote.CreatedAt,
		"updatedAt":       h.ReviewNote.UpdatedAt,
		"rowVersion":      h.ReviewNote.RowVersion,
		"vaultPath":       CanaryVaultPath,
	})
}

func (f *Fixture) handleReviewNoteRemove(w http.ResponseWriter, r *http.Request, id string, bodyBytes []byte) {
	if f.maybeFault(w, "handoff.review_note.remove") {
		return
	}
	var doc map[string]any
	if err := json.Unmarshal(bodyBytes, &doc); err != nil {
		writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
		return
	}
	if doc["asUser"] != true {
		writeSorageError(w, http.StatusForbidden, "USER_CONTEXT_REQUIRED")
		return
	}
	confirm, _ := doc["confirm"].(bool)
	if !confirm && r.URL.Query().Get("confirm") != "true" {
		writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.findHandoffLocked(id)
	if h == nil {
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	exp, ok := intField(doc, "expectedRowVersion")
	if !ok {
		writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
		return
	}
	if exp != h.RowVersion {
		writeSorageError(w, http.StatusConflict, "ROW_VERSION_CONFLICT")
		return
	}
	h.ReviewNote = nil
	h.RowVersion++
	writeSorageOK(w, map[string]any{
		"handoff": map[string]any{
			"id":          h.ID,
			"reviewState": h.State,
			"rowVersion":  h.RowVersion,
			"revision":    h.Revision,
		},
		"vaultPath": CanaryVaultPath,
	})
}

func (f *Fixture) handleHandoffEvents(w http.ResponseWriter, id string) {
	if f.maybeFault(w, "handoff.events") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.findHandoffLocked(id)
	if h == nil {
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	writeSorageOK(w, []map[string]any{
		{
			"id":            "ev-1",
			"handoffId":     h.ID,
			"eventType":     "HANDOFF_CREATED",
			"actorKind":     "project",
			"actorId":       "11111111-1111-4111-8111-111111111111",
			"rowVersion":    1,
			"createdAt":     h.CreatedAt,
			"workspacePath": CanarySenderPath,
		},
	})
}

func (f *Fixture) handleHandoffMutation(w http.ResponseWriter, path string, bodyBytes []byte) {
	rest := strings.TrimPrefix(path, "/api/v1/handoffs/")
	id, action, ok := strings.Cut(rest, "/")
	if !ok {
		writeSorageError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	opName := map[string]string{
		"accept":           "handoff.accept",
		"decline":          "handoff.decline",
		"pin":              "handoff.pin",
		"unpin":            "handoff.unpin",
		"archive":          "handoff.archive",
		"unarchive":        "handoff.unarchive",
		"deletion-request": "handoff.deletion_request",
		"deletion-approve": "handoff.deletion_approve",
		"deletion-reject":  "handoff.deletion_reject",
	}[action]
	if opName == "" {
		writeSorageError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	if f.maybeFault(w, opName) {
		return
	}
	var doc map[string]any
	if err := json.Unmarshal(bodyBytes, &doc); err != nil {
		writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
		return
	}
	if doc["asUser"] != true {
		writeSorageError(w, http.StatusForbidden, "USER_CONTEXT_REQUIRED")
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.findHandoffLocked(id)
	if h == nil {
		writeSorageError(w, http.StatusNotFound, "HANDOFF_NOT_FOUND")
		return
	}
	exp, hasExp := intField(doc, "expectedRowVersion")
	if !hasExp {
		writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
		return
	}
	if exp != h.RowVersion {
		writeSorageError(w, http.StatusConflict, "ROW_VERSION_CONFLICT")
		return
	}
	switch action {
	case "accept":
		expRev, ok := intField(doc, "expectedRevision")
		if !ok {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		if expRev != h.Revision {
			writeSorageError(w, http.StatusConflict, "REVISION_CONFLICT")
			return
		}
		h.State = "accepted"
		h.RowVersion++
	case "decline":
		reason, _ := doc["reason"].(string)
		if strings.TrimSpace(reason) == "" {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		h.State = "declined"
		h.RowVersion++
	case "pin":
		h.Pinned = true
		h.RowVersion++
	case "unpin":
		h.Pinned = false
		h.RowVersion++
	case "archive":
		h.Archived = true
		h.RowVersion++
	case "unarchive":
		h.Archived = false
		h.RowVersion++
	case "deletion-request":
		if h.State == "deleted" {
			writeSorageError(w, http.StatusConflict, "HANDOFF_DELETED")
			return
		}
		if h.PendingDeletionRequest {
			writeSorageError(w, http.StatusConflict, "DELETION_ALREADY_REQUESTED")
			return
		}
		h.PendingDeletionRequest = true
		h.RowVersion++
	case "deletion-approve":
		if doc["confirm"] != true {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		if h.State == "deleted" {
			writeSorageError(w, http.StatusConflict, "HANDOFF_DELETED")
			return
		}
		if h.State != "accepted" && h.State != "declined" {
			writeSorageError(w, http.StatusConflict, "HANDOFF_NOT_TERMINAL")
			return
		}
		if h.Pinned {
			confirmPinned, ok := doc["confirmPinned"].(string)
			if !ok || confirmPinned != h.ID {
				writeSorageError(w, http.StatusUnprocessableEntity, "PINNED_DELETE_CONFIRMATION")
				return
			}
		}
		h.State = "deleted"
		h.PendingDeletionRequest = false
		h.RowVersion++
	case "deletion-reject":
		if h.State == "deleted" {
			writeSorageError(w, http.StatusConflict, "HANDOFF_DELETED")
			return
		}
		h.PendingDeletionRequest = false
		h.RowVersion++
	}
	h.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	switch action {
	case "accept", "decline":
		out := map[string]any{
			"handoffId":   h.ID,
			"reviewState": h.State,
			"revision":    h.Revision,
			"rowVersion":  h.RowVersion,
			"vaultPath":   CanaryVaultPath,
		}
		if action == "accept" {
			out["acceptedRevision"] = h.Revision
		}
		writeSorageOK(w, out)
	default:
		writeSorageOK(w, map[string]any{
			"handoffId":              h.ID,
			"reviewState":            h.State,
			"rowVersion":             h.RowVersion,
			"pinned":                 h.Pinned,
			"archived":               h.Archived,
			"deleted":                h.State == "deleted",
			"pendingDeletionRequest": h.PendingDeletionRequest,
			"replayed":               false,
			"vaultPath":              CanaryVaultPath,
		})
	}
}

func (f *Fixture) handleMemoList(w http.ResponseWriter, r *http.Request) {
	if f.maybeFault(w, "memo.list") {
		return
	}
	q := r.URL.Query()
	allowed := []string{"projectId", "allProjects", "state", "query", "limit", "cursor"}
	for key := range q {
		if !slices.Contains(allowed, key) {
			writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
			return
		}
	}
	projectID := q.Get("projectId")
	allProjects := q.Get("allProjects") == "true"
	if projectID == "" && !allProjects {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return
	}
	offset := 0
	if cur := q.Get("cursor"); cur != "" {
		n, err := strconv.Atoi(strings.TrimPrefix(cur, "mcur-"))
		if err != nil || !strings.HasPrefix(cur, "mcur-") || n < 0 {
			writeSorageError(w, http.StatusUnprocessableEntity, "CURSOR_INVALID")
			return
		}
		offset = n
	}
	limit := 50
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 200 {
			writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
			return
		}
		limit = n
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	filtered := make([]*MemoRecord, 0, len(f.memos))
	for _, m := range f.memos {
		if !allProjects && m.ProjectID != projectID {
			continue
		}
		if st := q.Get("state"); st != "" && m.State != st {
			continue
		}
		filtered = append(filtered, m)
	}
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := min(offset+limit, len(filtered))
	items := make([]map[string]any, 0, end-offset)
	for _, m := range filtered[offset:end] {
		items = append(items, f.memoSummaryViewLocked(m))
	}
	var nextCursor any = nil
	if end < len(filtered) {
		nextCursor = fmt.Sprintf("mcur-%d", end)
	}
	if override, ok := f.nextCursorOverrides["memo.list"]; ok {
		nextCursor = override
	}
	writeSorageOK(w, map[string]any{
		"items":      items,
		"nextCursor": nextCursor,
	})
}

func (f *Fixture) handleMemoGet(w http.ResponseWriter, r *http.Request, id string) {
	if f.maybeFault(w, "memo.get") {
		return
	}
	for key := range r.URL.Query() {
		if key != "projectId" {
			writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.findMemoLocked(id)
	if m == nil {
		writeSorageError(w, http.StatusNotFound, "MEMO_NOT_FOUND")
		return
	}
	writeSorageOK(w, f.memoView(m))
}

func (f *Fixture) checkMemoStrictRequest(w http.ResponseWriter, r *http.Request, bodyBytes []byte, allowedFields []string) (map[string]any, bool) {
	if len(r.URL.RawQuery) > 0 {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return nil, false
	}
	if len(bodyBytes) > 512*1024 {
		writeSorageError(w, http.StatusRequestEntityTooLarge, "MEMO_TOO_LARGE")
		return nil, false
	}
	var doc map[string]any
	if err := json.Unmarshal(bodyBytes, &doc); err != nil {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return nil, false
	}
	for key := range doc {
		if !slices.Contains(allowedFields, key) {
			writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
			return nil, false
		}
	}
	return doc, true
}

func (f *Fixture) checkMemoIdempotencyLocked(w http.ResponseWriter, r *http.Request, op string, bodyBytes []byte) (string, string, bool) {
	key := r.Header.Get("Idempotency-Key")
	mode := r.Header.Get("Idempotency-Mode")
	if mode != "" && mode != "execute" && mode != "replay-only" {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return "", "", true
	}
	if mode == "replay-only" && key == "" {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return "", "", true
	}
	sum := sha256.Sum256(f.idempotencyHashBytes(op, bodyBytes))
	hash := hex.EncodeToString(sum[:])
	if key != "" {
		if prev, exists := f.memoReplays[key]; exists {
			if prev.op != op || prev.payloadHash != hash {
				writeSorageError(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
				return "", "", true
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(prev.response)
			return "", "", true
		}
		if mode == "replay-only" {
			writeSorageError(w, http.StatusConflict, "MEMO_REPLAY_UNAVAILABLE")
			return "", "", true
		}
	}
	return key, hash, false
}

func (f *Fixture) finishMemoMutationLocked(w http.ResponseWriter, key, op, hash string, payload map[string]any) {
	execPayload := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		execPayload[k] = v
	}
	if _, ok := execPayload["changed"]; !ok {
		execPayload["changed"] = true
	}
	execPayload["replayed"] = false
	raw, _ := json.Marshal(map[string]any{
		"ok":   true,
		"data": execPayload,
		"meta": map[string]any{"requestId": nextRequestID()},
	})
	if key != "" {
		replayPayload := make(map[string]any, len(execPayload))
		for k, v := range execPayload {
			replayPayload[k] = v
		}
		replayPayload["replayed"] = true
		replayRaw, _ := json.Marshal(map[string]any{
			"ok":   true,
			"data": replayPayload,
			"meta": map[string]any{"requestId": nextRequestID()},
		})
		f.memoReplays[key] = memoReplayEntry{op: op, payloadHash: hash, response: replayRaw}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (f *Fixture) handleMemoAdd(w http.ResponseWriter, r *http.Request, bodyBytes []byte) {
	if f.maybeFault(w, "memo.add") {
		return
	}
	allowed := []string{"projectId", "title", "body"}
	if f.enableEPIC028 {
		allowed = append(allowed, "context_refs")
	}
	doc, ok := f.checkMemoStrictRequest(w, r, bodyBytes, allowed)
	if !ok {
		return
	}
	var refs []string
	if f.enableEPIC028 {
		var valid bool
		refs, valid = parseEPIC028RequestContextRefs(doc)
		if !valid {
			writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key, hash, done := f.checkMemoIdempotencyLocked(w, r, "memo.add", bodyBytes)
	if done {
		return
	}
	projectID, _ := doc["projectId"].(string)
	title, _ := doc["title"].(string)
	body, _ := doc["body"].(string)
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(title) == "" {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	m := &MemoRecord{
		ID:          fmt.Sprintf("m-%03d", len(f.memos)+1),
		ProjectID:   projectID,
		Title:       title,
		Body:        body,
		State:       "open",
		RowVersion:  1,
		CreatedAt:   now,
		UpdatedAt:   now,
		ContextRefs: refs,
	}
	f.memos = append([]*MemoRecord{m}, f.memos...)
	f.finishMemoMutationLocked(w, key, "memo.add", hash, map[string]any{"memo": f.memoView(m), "vaultPath": CanaryVaultPath})
}

func (f *Fixture) handleMemoUpdate(w http.ResponseWriter, r *http.Request, id string, bodyBytes []byte) {
	if f.maybeFault(w, "memo.update") {
		return
	}
	doc, ok := f.checkMemoStrictRequest(w, r, bodyBytes, []string{"expectedRowVersion", "projectId", "title", "body"})
	if !ok {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key, hash, done := f.checkMemoIdempotencyLocked(w, r, "memo.update:"+id, bodyBytes)
	if done {
		return
	}
	m := f.findMemoLocked(id)
	if m == nil {
		writeSorageError(w, http.StatusNotFound, "MEMO_NOT_FOUND")
		return
	}
	exp, ok := intField(doc, "expectedRowVersion")
	if !ok {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return
	}
	if exp != m.RowVersion {
		writeSorageError(w, http.StatusConflict, "ROW_VERSION_CONFLICT")
		return
	}
	if title, ok := doc["title"].(string); ok {
		m.Title = title
	}
	if body, ok := doc["body"].(string); ok {
		m.Body = body
	}
	m.RowVersion++
	m.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	f.finishMemoMutationLocked(w, key, "memo.update:"+id, hash, map[string]any{"memo": f.memoView(m), "vaultPath": CanaryVaultPath})
}

func (f *Fixture) handleMemoStateMutation(w http.ResponseWriter, r *http.Request, path string, bodyBytes []byte) {
	rest := strings.TrimPrefix(path, "/api/v1/memos/")
	id, action, ok := strings.Cut(rest, "/")
	if !ok || !slices.Contains([]string{"done", "dismiss", "reopen"}, action) {
		writeSorageError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	op := "memo." + action
	if f.maybeFault(w, op) {
		return
	}
	doc, valid := f.checkMemoStrictRequest(w, r, bodyBytes, []string{"expectedRowVersion", "projectId"})
	if !valid {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	key, hash, done := f.checkMemoIdempotencyLocked(w, r, op+":"+id, bodyBytes)
	if done {
		return
	}
	m := f.findMemoLocked(id)
	if m == nil {
		writeSorageError(w, http.StatusNotFound, "MEMO_NOT_FOUND")
		return
	}
	exp, has := intField(doc, "expectedRowVersion")
	if !has {
		writeSorageError(w, http.StatusUnprocessableEntity, "MEMO_INVALID_INPUT")
		return
	}
	if exp != m.RowVersion {
		writeSorageError(w, http.StatusConflict, "ROW_VERSION_CONFLICT")
		return
	}
	switch action {
	case "done":
		m.State = "done"
	case "dismiss":
		m.State = "dismissed"
	case "reopen":
		m.State = "open"
	}
	m.RowVersion++
	m.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	f.finishMemoMutationLocked(w, key, op+":"+id, hash, map[string]any{"memo": f.memoView(m), "vaultPath": CanaryVaultPath})
}

func (f *Fixture) handleConfigUpdate(w http.ResponseWriter, r *http.Request, bodyBytes []byte) {
	if f.maybeFault(w, "config.update") {
		return
	}
	var doc map[string]any
	if err := json.Unmarshal(bodyBytes, &doc); err != nil {
		writeSorageError(w, http.StatusUnprocessableEntity, "CONFIG_INVALID")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ifMatch := strings.TrimSpace(r.Header.Get("If-Match"))
	expRev, hasRev := intField(doc, "expectedRevision")
	if ifMatch == "" || !hasRev {
		writeSorageError(w, http.StatusUnprocessableEntity, "CONFIG_INVALID")
		return
	}
	if strings.Trim(ifMatch, `"`) != f.configETagLocked() && strings.Trim(ifMatch, `"`) != strconv.Itoa(f.configRevision) {
		writeSorageError(w, http.StatusConflict, "CONFIG_CONFLICT")
		return
	}
	if expRev != f.configRevision {
		writeSorageError(w, http.StatusConflict, "CONFIG_CONFLICT")
		return
	}
	f.configRevision++
	newETag := f.configETagLocked()
	key, _ := doc["key"].(string)
	w.Header().Set("ETag", newETag)
	writeSorageOK(w, map[string]any{
		"key":             key,
		"value":           doc["value"],
		"configRevision":  f.configRevision,
		"etag":            newETag,
		"applied":         []string{key},
		"restartRequired": []string{},
		"vaultPath":       CanaryVaultPath,
	})
}

func (f *Fixture) handleRuntimeReload(w http.ResponseWriter) {
	if f.maybeFault(w, "runtime.reload") {
		return
	}
	f.mu.Lock()
	rev := f.configRevision
	f.mu.Unlock()
	writeSorageOK(w, map[string]any{
		"applied":         []string{"ui.pageSize"},
		"restartRequired": []string{},
		"configRevision":  rev,
		"vaultPath":       CanaryVaultPath,
	})
}

func (f *Fixture) handleRuntimeRestart(w http.ResponseWriter) {
	if f.maybeFault(w, "runtime.restart") {
		return
	}
	f.mu.Lock()
	pid := f.pid
	f.mu.Unlock()
	writeSorageOK(w, map[string]any{
		"restarting": true,
		"pid":        pid,
		"vaultPath":  CanaryVaultPath,
	})
}

func (f *Fixture) handleBackup(w http.ResponseWriter, action string, bodyBytes []byte) {
	op := map[string]string{
		"enable":       "backup.enable",
		"disable":      "backup.disable",
		"enable-push":  "backup.enable_push",
		"disable-push": "backup.disable_push",
	}[action]
	if op == "" {
		writeSorageError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	if f.maybeFault(w, op) {
		return
	}
	var doc map[string]any
	if err := json.Unmarshal(bodyBytes, &doc); err != nil || doc["asUser"] != true {
		writeSorageError(w, http.StatusForbidden, "USER_CONTEXT_REQUIRED")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	sched := f.gitBackup["schedule"].(map[string]any)
	push := f.gitBackup["push"].(map[string]any)
	switch action {
	case "enable":
		f.gitBackup["enabled"] = true
		if v, ok := doc["dailyAt"].(string); ok && v != "" {
			sched["at"] = v
		}
		if v, ok := doc["timezone"].(string); ok && v != "" {
			sched["timezone"] = v
		}
	case "disable":
		f.gitBackup["enabled"] = false
	case "enable-push":
		push["enabled"] = true
		if v, ok := doc["remote"].(string); ok && v != "" {
			push["remote"] = v
		}
		if v, ok := doc["branch"].(string); ok && v != "" {
			push["branch"] = v
		}
	case "disable-push":
		push["enabled"] = false
	}
	writeSorageOK(w, map[string]any{"gitBackup": f.gitBackup})
}

func (f *Fixture) findHandoffLocked(id string) *HandoffRecord {
	for _, h := range f.handoffs {
		if h.ID == id {
			return h
		}
	}
	return nil
}

func (f *Fixture) findMemoLocked(id string) *MemoRecord {
	for _, m := range f.memos {
		if m.ID == id {
			return m
		}
	}
	return nil
}

func (f *Fixture) findChannelLocked(key string) *ChannelRecord {
	if decoded, err := url.PathUnescape(key); err == nil {
		key = decoded
	}
	for _, ch := range f.channels {
		if ch.ID == key || ch.Name == key {
			return ch
		}
	}
	return nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func channelSummaryView(ch *ChannelRecord) map[string]any {
	return map[string]any{
		"id":        ch.ID,
		"name":      ch.Name,
		"title":     nullableString(ch.Title),
		"state":     ch.State,
		"main":      ch.Main,
		"createdAt": ch.CreatedAt,
		"closedAt":  nullableString(ch.ClosedAt),
		"vaultPath": CanaryVaultPath,
	}
}

func channelDetailView(ch *ChannelRecord) map[string]any {
	participants := make([]map[string]any, 0, len(ch.Participants))
	activeParticipants := 0
	for _, p := range ch.Participants {
		if p.RemovedAt == "" {
			activeParticipants++
		}
		participants = append(participants, map[string]any{
			"handle":        p.Handle,
			"role":          p.Role,
			"addedAt":       p.AddedAt,
			"removedAt":     nullableString(p.RemovedAt),
			"workspacePath": CanaryBindingDir,
		})
	}
	unhandled := 0
	for _, m := range ch.Messages {
		if !m.Handled {
			unhandled++
		}
	}
	return map[string]any{
		"id":               ch.ID,
		"name":             ch.Name,
		"title":            nullableString(ch.Title),
		"state":            ch.State,
		"main":             ch.Main,
		"participantCount": activeParticipants,
		"messageCount":     len(ch.Messages),
		"unhandledCount":   unhandled,
		"participants":     participants,
		"createdAt":        ch.CreatedAt,
		"closedAt":         nullableString(ch.ClosedAt),
		"vaultPath":        CanaryVaultPath,
	}
}

func channelMessageView(m ChannelMessageRecord) map[string]any {
	var body any
	if m.Body != nil {
		body = *m.Body
	}
	return map[string]any{
		"seq":         m.Seq,
		"kind":        m.Kind,
		"from":        m.From,
		"to":          nullableString(m.To),
		"ref":         nullableString(m.Ref),
		"body":        body,
		"bodyPath":    nullableString(m.BodyPath),
		"bodyPending": m.BodyPending,
		"handled":     m.Handled,
		"handledAt":   nullableString(m.HandledAt),
		"handleNote":  nullableString(m.HandleNote),
		"createdAt":   m.CreatedAt,
	}
}

func (f *Fixture) handleChannelList(w http.ResponseWriter, r *http.Request) {
	if f.maybeFault(w, "channel.list") {
		return
	}
	q := r.URL.Query()
	for name := range q {
		if !slices.Contains([]string{"state", "limit", "cursor"}, name) {
			writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
			return
		}
	}
	stateFilter := q.Get("state")
	if stateFilter == "" {
		stateFilter = "all"
	}
	if stateFilter != "all" && stateFilter != "open" && stateFilter != "closed" {
		writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
		return
	}
	limit := 50
	if rawLimit := q.Get("limit"); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n < 1 || n > 200 {
			writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
			return
		}
		limit = n
	}
	offset := 0
	if cur := q.Get("cursor"); cur != "" {
		rest, ok := strings.CutPrefix(cur, "ccur-")
		n, err := strconv.Atoi(rest)
		if !ok || err != nil || n < 0 {
			writeSorageError(w, http.StatusUnprocessableEntity, "CURSOR_INVALID")
			return
		}
		offset = n
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	filtered := make([]*ChannelRecord, 0, len(f.channels))
	for _, ch := range f.channels {
		if stateFilter != "all" && ch.State != stateFilter {
			continue
		}
		filtered = append(filtered, ch)
	}
	if offset > len(filtered) {
		offset = len(filtered)
	}
	end := min(offset+limit, len(filtered))
	items := make([]map[string]any, 0, end-offset)
	for _, ch := range filtered[offset:end] {
		items = append(items, channelSummaryView(ch))
	}
	var nextCursor any
	if end < len(filtered) {
		nextCursor = fmt.Sprintf("ccur-%d", end)
	}
	if override, ok := f.nextCursorOverrides["channel.list"]; ok {
		nextCursor = override
	}
	writeSorageOK(w, map[string]any{
		"items":      items,
		"nextCursor": nextCursor,
		"vaultPath":  CanaryVaultPath,
	})
}

func (f *Fixture) handleChannelGet(w http.ResponseWriter, channelKey string) {
	if f.maybeFault(w, "channel.get") {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := f.findChannelLocked(channelKey)
	if ch == nil {
		writeSorageError(w, http.StatusNotFound, "CHN_NOT_FOUND")
		return
	}
	writeSorageOK(w, map[string]any{
		"channel":   channelDetailView(ch),
		"vaultPath": CanaryVaultPath,
	})
}

func (f *Fixture) handleChannelMessages(w http.ResponseWriter, r *http.Request, channelKey string) {
	if f.maybeFault(w, "channel.messages") {
		return
	}
	q := r.URL.Query()
	for name := range q {
		if !slices.Contains([]string{"all", "after", "from", "kind", "limit"}, name) {
			writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
			return
		}
	}
	includeAll := false
	if rawAll := q.Get("all"); rawAll != "" {
		switch rawAll {
		case "true":
			includeAll = true
		case "false":
			includeAll = false
		default:
			writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
			return
		}
	}
	after := 0
	if rawAfter := q.Get("after"); rawAfter != "" {
		n, err := strconv.Atoi(rawAfter)
		if err != nil || n < 0 {
			writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
			return
		}
		after = n
	}
	kindFilter := q.Get("kind")
	if kindFilter != "" && !slices.Contains([]string{"report", "question", "relay_request"}, kindFilter) {
		writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
		return
	}
	fromFilter := q.Get("from")
	limit := 50
	if rawLimit := q.Get("limit"); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n < 1 || n > 200 {
			writeSorageError(w, http.StatusUnprocessableEntity, "CHN_INVALID_INPUT")
			return
		}
		limit = n
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := f.findChannelLocked(channelKey)
	if ch == nil {
		writeSorageError(w, http.StatusNotFound, "CHN_NOT_FOUND")
		return
	}
	if fromFilter != "" {
		active := false
		for _, p := range ch.Participants {
			if p.Handle == fromFilter && p.RemovedAt == "" {
				active = true
				break
			}
		}
		if !active {
			writeSorageError(w, http.StatusNotFound, "CHN_PARTICIPANT_NOT_FOUND")
			return
		}
	}
	items := make([]map[string]any, 0, len(ch.Messages))
	for _, m := range ch.Messages {
		if !includeAll && m.Handled {
			continue
		}
		if m.Seq <= after {
			continue
		}
		if kindFilter != "" && m.Kind != kindFilter {
			continue
		}
		if fromFilter != "" && m.From != fromFilter {
			continue
		}
		items = append(items, channelMessageView(m))
		if len(items) >= limit {
			break
		}
	}
	writeSorageOK(w, map[string]any{
		"items":     items,
		"vaultPath": CanaryVaultPath,
	})
}

func (f *Fixture) handoffView(h *HandoffRecord) map[string]any {
	senderKind := "project"
	if h.SenderProjectID == "" {
		senderKind = "unregistered"
	}
	out := map[string]any{
		"id":                     h.ID,
		"title":                  h.Title,
		"reviewState":            h.State,
		"rowVersion":             h.RowVersion,
		"revision":               h.Revision,
		"pinned":                 h.Pinned,
		"senderKind":             senderKind,
		"senderProjectId":        h.SenderProjectID,
		"senderProjectSlug":      h.SenderSlug,
		"senderPathSnapshot":     h.SenderPath,
		"senderWorkspaceKey":     CanaryWorkspaceKey,
		"recipientProjectId":     h.RecipientID,
		"recipientProjectSlug":   h.RecipientSlug,
		"currentArtifact":        artifactView(h),
		"createdAt":              h.CreatedAt,
		"updatedAt":              h.UpdatedAt,
		"pendingDeletionRequest": h.PendingDeletionRequest,
		"hasReviewNote":          h.ReviewNote != nil,
	}
	if f.enableEPIC028 {
		out["context_refs"] = verbatimContextRefs(h.ContextRefs)
	}
	return out
}

func artifactView(h *HandoffRecord) map[string]any {
	sum := sha256.Sum256(h.ArtifactBody)
	return map[string]any{
		"id":           "art-" + h.ID,
		"mimeType":     "text/markdown",
		"sizeBytes":    len(h.ArtifactBody),
		"sha256":       hex.EncodeToString(sum[:]),
		"originalName": h.ID + ".md",
		"materialized": true,
		"storageKey":   CanaryStorageKey,
	}
}

func (f *Fixture) memoSummaryViewLocked(m *MemoRecord) map[string]any {
	slug, displayName, status := "", "", "active"
	for _, p := range f.projects {
		if p.ID == m.ProjectID {
			slug = p.Slug
			displayName = p.DisplayName
			if p.Archived {
				status = "archived"
			}
			break
		}
	}
	out := map[string]any{
		"id":                   m.ID,
		"projectId":            m.ProjectID,
		"projectSlug":          slug,
		"projectDisplayName":   displayName,
		"projectStatus":        status,
		"title":                m.Title,
		"bodyPreview":          m.Body,
		"bodyPreviewTruncated": false,
		"state":                m.State,
		"rowVersion":           m.RowVersion,
		"createdAt":            m.CreatedAt,
		"updatedAt":            m.UpdatedAt,
		"closedAt":             nil,
		"vaultPath":            CanaryVaultPath,
	}
	if f.enableEPIC028 {
		out["context_refs"] = verbatimContextRefs(m.ContextRefs)
	}
	return out
}

func (f *Fixture) memoView(m *MemoRecord) map[string]any {
	out := map[string]any{
		"id":         m.ID,
		"projectId":  m.ProjectID,
		"title":      m.Title,
		"body":       m.Body,
		"state":      m.State,
		"rowVersion": m.RowVersion,
		"createdAt":  m.CreatedAt,
		"updatedAt":  m.UpdatedAt,
		"vaultPath":  CanaryVaultPath,
	}
	if f.enableEPIC028 {
		out["context_refs"] = verbatimContextRefs(m.ContextRefs)
	}
	return out
}

func intField(doc map[string]any, name string) (int, bool) {
	v, ok := doc[name]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	}
	return 0, false
}

func trimMiddle(path, prefix, suffix string) string {
	return strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
}

var fixtureReqSeq atomic.Uint64

func nextRequestID() string {
	return fmt.Sprintf("fx-req-%d", fixtureReqSeq.Add(1))
}

func writeSorageOK(w http.ResponseWriter, data any) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"data": data,
		"meta": map[string]any{"requestId": nextRequestID()},
	})
}

func writeSorageError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{
		"ok": false,
		"error": map[string]any{
			"code":     code,
			"message":  CanaryNativeErrText,
			"details":  map[string]any{"path": CanaryVaultPath},
			"recovery": "Run local repair against " + CanaryVaultPath,
		},
		"meta": map[string]any{"requestId": nextRequestID()},
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(value)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// QueryValues parses a recorded Call's query string.
func (c Call) QueryValues() url.Values {
	v, _ := url.ParseQuery(c.Query)
	return v
}
