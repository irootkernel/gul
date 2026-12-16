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
	DefaultInstallation = "inst-sorage-e28-fixture"
	DefaultVersion      = "0.1.6"
	DefaultSessionToken = "sorage-e28-fixture-session-token"
	StateTokenCanary    = "sorage-state-api-token-canary-secret"
	ForbiddenCanary     = "SORAGE_FORBIDDEN_ROUTE_CANARY"

	CanaryBindingDir    = "/Users/canary/private/sorage-alpha-workspace"
	CanaryBindingInst   = "inst-canary-binding-internal"
	CanarySenderPath    = "/Users/canary/unregistered/sender-dir"
	CanaryWorkspaceKey  = "wskey-canary-internal-99"
	CanaryStorageKey    = "/var/canary/vault/artifacts/h-1/r-1.md"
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
	CanaryVaultPath,
	CanaryNativeErrText,
	StateTokenCanary,
	DefaultSessionToken,
	ForbiddenCanary,
}

type Options struct {
	InstallationID string
	Version        string
	Phase2Preview  bool
}

type Call struct {
	Method  string
	Path    string
	Query   string
	Headers http.Header
	Body    string
}

type HandoffRecord struct {
	ID              string
	Title           string
	Summary         string
	State           string
	RowVersion      int
	Revision        int
	Pinned          bool
	Archived        bool
	SenderProjectID string
	SenderSlug      string
	SenderName      string
	SenderPath      string
	RecipientID     string
	RecipientSlug   string
	RecipientName   string
	CreatedAt       string
	UpdatedAt       string
	ArtifactBody    []byte
	ArtifactETag    string
	ReviewNote      *ReviewNoteRecord
	FirstFetchedAt  string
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
	ID         string
	ProjectID  string
	Title      string
	Body       string
	State      string
	RowVersion int
	CreatedAt  string
	UpdatedAt  string
}

type ProjectRecord struct {
	ID          string
	Slug        string
	DisplayName string
	Archived    bool
	CreatedAt   string
	UpdatedAt   string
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

// Fixture is a non-normative in-process Sorage v0.1.6 /api/v1 contract fixture
// for Gul E28 acceptance and Phase 2 Sorage EPIC-026 cutover tests.
type Fixture struct {
	Root           string
	CredDir        string
	CredPath       string
	StateTokenPath string
	Token          string

	mu             sync.Mutex
	installationID string
	version        string
	phase2Preview  bool
	listener       net.Listener
	server         *http.Server
	hostAddr       string
	port           int
	pid            int
	startedAt      time.Time
	configRevision int
	gitBackup      map[string]any

	projects            []ProjectRecord
	handoffs            []*HandoffRecord
	memos               []*MemoRecord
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
	root, err := os.MkdirTemp("/tmp", "gul-e28-fx-*")
	if err != nil {
		return nil, err
	}
	credDir, err := os.MkdirTemp("/tmp", "gul-e28-cred-*")
	if err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "run"), 0o700); err != nil {
		_ = os.RemoveAll(root)
		_ = os.RemoveAll(credDir)
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, "state"), 0o700); err != nil {
		_ = os.RemoveAll(root)
		_ = os.RemoveAll(credDir)
		return nil, err
	}
	stateTokenPath := filepath.Join(root, "state", "api-token")
	if err := os.WriteFile(stateTokenPath, []byte(StateTokenCanary+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(root)
		_ = os.RemoveAll(credDir)
		return nil, err
	}
	credPath := filepath.Join(credDir, "sorage-client.token")
	if err := os.WriteFile(credPath, []byte(DefaultSessionToken+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(root)
		_ = os.RemoveAll(credDir)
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
		CredDir:        credDir,
		CredPath:       credPath,
		StateTokenPath: stateTokenPath,
		Token:          DefaultSessionToken,
		installationID: inst,
		version:        ver,
		phase2Preview:  opts.Phase2Preview,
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
}

func (f *Fixture) Registration() domain.ToolRegistration {
	return domain.ToolRegistration{
		ID:      domain.ToolSorage,
		Enabled: true,
		Remote:  true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: f.Root},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.SorageV016ContractPin},
	}
}

func (f *Fixture) startListener() error {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	addr := ln.Addr().(*net.TCPAddr)
	srv := &http.Server{Handler: http.HandlerFunc(f.serveHTTP)}
	f.mu.Lock()
	f.listener = ln
	f.server = srv
	f.port = addr.Port
	f.hostAddr = fmt.Sprintf("127.0.0.1:%d", addr.Port)
	f.startedAt = time.Now().UTC()
	f.pid++
	record := map[string]any{
		"pid":            f.pid,
		"host":           "127.0.0.1",
		"port":           f.port,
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

// Stop closes the loopback HTTP server and removes run/daemon.json, matching
// `sorage daemon stop`.
func (f *Fixture) Stop() error {
	err := f.StopKeepStaleDaemonJSON()
	_ = os.Remove(filepath.Join(f.Root, "run", "daemon.json"))
	return err
}

// StopKeepStaleDaemonJSON closes the HTTP server while leaving daemon.json on
// disk to simulate a crashed daemon.
func (f *Fixture) StopKeepStaleDaemonJSON() error {
	f.mu.Lock()
	srv := f.server
	ln := f.listener
	f.server = nil
	f.listener = nil
	f.mu.Unlock()
	var err error
	if srv != nil {
		err = srv.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
	return err
}

// Restart stops the current listener and starts a new one on a fresh port with
// a rewritten daemon.json (new inode + port + pid).
func (f *Fixture) Restart() error {
	_ = f.Stop()
	return f.startListener()
}

func (f *Fixture) Close() error {
	err := f.Stop()
	err = errors.Join(err, os.RemoveAll(f.Root), os.RemoveAll(f.CredDir))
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

func (f *Fixture) EnablePhase2Preview(enabled bool) {
	f.mu.Lock()
	f.phase2Preview = enabled
	f.mu.Unlock()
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

// RotateToken updates the fixture's accepted bearer token and atomically
// replaces CredPath (mode 0600) while leaving run/daemon.json untouched.
func (f *Fixture) RotateToken(newToken string) error {
	tmpPath := f.CredPath + ".rot"
	if err := os.WriteFile(tmpPath, []byte(newToken+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, f.CredPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	f.mu.Lock()
	f.Token = newToken
	f.mu.Unlock()
	return nil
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
	expectedHost := f.hostAddr
	inst := f.installationID
	ver := f.version
	startedAt := f.startedAt
	phase2 := f.phase2Preview
	expectedToken := f.Token
	f.calls = append(f.calls, Call{
		Method:  r.Method,
		Path:    r.URL.Path,
		Query:   r.URL.RawQuery,
		Headers: r.Header.Clone(),
		Body:    string(bodyBytes),
	})
	f.mu.Unlock()

	// Sorage §17.2 Host allowlist check before auth (HTTP 421 per §15).
	if r.Host != expectedHost && r.Host != fmt.Sprintf("localhost:%d", f.port) && r.Host != fmt.Sprintf("[::1]:%d", f.port) {
		writeSorageError(w, http.StatusMisdirectedRequest, "HOST_NOT_ALLOWED")
		return
	}

	// Optional Phase 2 Sorage EPIC-026 preview endpoints conforming to aquarium.describe/v1.
	if phase2 && r.Method == http.MethodGet && r.URL.Path == "/aquarium/v1/describe" {
		writeJSON(w, http.StatusOK, map[string]any{
			"schema":       "aquarium.describe/v1",
			"tool":         string(domain.ToolSorage),
			"tool_version": ver,
			"instance_id":  inst,
			"peer_check":   "uid",
			"api": []map[string]any{{
				"base":     contracts.SorageV016Base,
				"contract": contracts.SorageV016Kind,
				"digest":   contracts.SorageV016ContractPin,
				"envelope": string(contracts.ProfileSorage),
			}},
			"manifest": "/aquarium/v1/operations",
			"events": []map[string]any{{
				"mode":      contracts.SorageHandoffsPollEvent.Mode,
				"scope":     contracts.SorageHandoffsPollEvent.Scope,
				"operation": contracts.SorageHandoffsPollEvent.Operation,
				"marker":    contracts.SorageHandoffsPollEvent.Marker,
			}},
			"required_headers": []string{},
			"capabilities":     []string{},
			"content_origins":  []string{},
		})
		return
	}
	if phase2 && r.Method == http.MethodGet && r.URL.Path == "/aquarium/v1/operations" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(contracts.SorageV016ManifestBytes())
		return
	}

	// Unauthenticated health probe.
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

	// Authenticate Bearer token for all remaining /api/v1 routes.
	if r.Header.Get("Authorization") != "Bearer "+expectedToken {
		writeSorageError(w, http.StatusUnauthorized, "TOKEN_INVALID")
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
		method == http.MethodPost && path == "/api/v1/projects":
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
		page = append(page, handoffView(h))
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
	writeSorageOK(w, handoffView(h))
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
	if exp, has := intField(doc, "expectedRowVersion"); has && exp != h.RowVersion {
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
		if _, ok := intField(doc, "expectedRowVersion"); !ok {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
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
		if _, ok := intField(doc, "expectedRowVersion"); !ok {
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
		if _, ok := intField(doc, "expectedRowVersion"); !ok {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		h.State = "deletion_requested"
		h.RowVersion++
	case "deletion-approve":
		if _, ok := intField(doc, "expectedRowVersion"); !ok || doc["confirm"] != true {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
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
		h.RowVersion++
	case "deletion-reject":
		if _, ok := intField(doc, "expectedRowVersion"); !ok {
			writeSorageError(w, http.StatusUnprocessableEntity, "HANDOFF_INVALID_INPUT")
			return
		}
		h.State = "pending"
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
			"handoffId":   h.ID,
			"reviewState": h.State,
			"rowVersion":  h.RowVersion,
			"pinned":      h.Pinned,
			"archived":    h.Archived,
			"deleted":     h.State == "deleted",
			"replayed":    false,
			"vaultPath":   CanaryVaultPath,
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
	writeSorageOK(w, memoView(m))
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
	sum := sha256.Sum256(bodyBytes)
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
	doc, ok := f.checkMemoStrictRequest(w, r, bodyBytes, []string{"projectId", "title", "body"})
	if !ok {
		return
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
		ID:         fmt.Sprintf("m-%03d", len(f.memos)+1),
		ProjectID:  projectID,
		Title:      title,
		Body:       body,
		State:      "open",
		RowVersion: 1,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	f.memos = append([]*MemoRecord{m}, f.memos...)
	f.finishMemoMutationLocked(w, key, "memo.add", hash, map[string]any{"memo": memoView(m), "vaultPath": CanaryVaultPath})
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
	f.finishMemoMutationLocked(w, key, "memo.update:"+id, hash, map[string]any{"memo": memoView(m), "vaultPath": CanaryVaultPath})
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
	f.finishMemoMutationLocked(w, key, op+":"+id, hash, map[string]any{"memo": memoView(m), "vaultPath": CanaryVaultPath})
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
	ifMatch := strings.Trim(r.Header.Get("If-Match"), `"`)
	if ifMatch != "" && ifMatch != strconv.Itoa(f.configRevision) {
		writeSorageError(w, http.StatusConflict, "CONFIG_CONFLICT")
		return
	}
	f.configRevision++
	key, _ := doc["key"].(string)
	writeSorageOK(w, map[string]any{
		"key":             key,
		"configRevision":  f.configRevision,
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

func handoffView(h *HandoffRecord) map[string]any {
	senderKind := "project"
	if h.SenderProjectID == "" {
		senderKind = "unregistered"
	}
	return map[string]any{
		"id":                   h.ID,
		"title":                h.Title,
		"reviewState":          h.State,
		"rowVersion":           h.RowVersion,
		"revision":             h.Revision,
		"pinned":               h.Pinned,
		"senderKind":           senderKind,
		"senderProjectId":      h.SenderProjectID,
		"senderProjectSlug":    h.SenderSlug,
		"senderPathSnapshot":   h.SenderPath,
		"senderWorkspaceKey":   CanaryWorkspaceKey,
		"recipientProjectId":   h.RecipientID,
		"recipientProjectSlug": h.RecipientSlug,
		"currentArtifact":      artifactView(h),
		"createdAt":            h.CreatedAt,
		"updatedAt":            h.UpdatedAt,
		"hasReviewNote":        h.ReviewNote != nil,
	}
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
	return map[string]any{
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
}

func memoView(m *MemoRecord) map[string]any {
	return map[string]any{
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
