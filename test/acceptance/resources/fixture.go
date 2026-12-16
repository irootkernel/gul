// Package resources holds the Haepari v0.1.2 observer fixture and the
// isolated Haepari harness used by E26/E27 acceptance tests. See README.md.
package resources

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	// DefaultInstallation is the fixture's installation_id unless overridden.
	DefaultInstallation = "e26-fixture-installation"
	// ForbiddenCanary is the body of every route Gul must never call.
	ForbiddenCanary = "e26-forbidden-route-canary"
	protocol        = "managed-execution/v1"
	envelopeSchema  = "haepari.envelope/v1"
	observerSchema  = "haepari.observer/v1"
)

//go:embed testdata/describe.template.json testdata/state.json
var testdata embed.FS

// State is the native data the fixture serves. Rows keep the v0.1.1 native
// field names, plus the provisional EPIC-011 attribution fields.
type State struct {
	Resources []map[string]any            `json:"resources"`
	Jobs      []map[string]any            `json:"jobs"`
	Locks     []map[string]any            `json:"locks"`
	Events    map[string][]map[string]any `json:"events"`
}

// LoadDefaultState returns a copy of testdata/state.json. Every handle field
// holds a canary that must never reach a browser.
func LoadDefaultState() (State, error) {
	raw, err := testdata.ReadFile("testdata/state.json")
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(raw, &state); err != nil {
		return State{}, err
	}
	return state, nil
}

// DefaultState is LoadDefaultState for tests.
func DefaultState(t testing.TB) State {
	t.Helper()
	state, err := LoadDefaultState()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// Canaries are the handle values seeded in testdata/state.json.
var Canaries = []string{
	"canary-grant-id", "canary-request-id", "canary-request-key", "canary-plan-token", "canary-page-token",
	"canary-installation", "canary-digest", "canary-object", "aq:haepari:lock-request:canary",
	"aq%3Ahaepari%3Agrant%3Acanary", "aq:haepari:mutation-key:canary", "/tmp/canary/abs",
}

type Options struct {
	InstallationID    string
	HeartbeatInterval time.Duration // Default 50 ms; v0.1.1 uses 15 s.
	// AuditAdvances is a negative control for the R4-14 storm guard: reads
	// carrying Aquarium audit headers advance the generation.
	AuditAdvances bool
	State         *State
	Replay        []Capture // Serve recorded bodies instead of State.
	// Capabilities overrides Describe.capabilities when non-nil (e.g. omitting
	// observer-reads/v1 for v0.1.1 replay tests).
	Capabilities []string
}

// Call is one request the fixture received.
type Call struct {
	Method, Path string
	Query        url.Values
	Header       http.Header
}

// Capture is one recorded real response, replayed for its exact request.
type Capture struct {
	Method      string `json:"method"`
	Path        string `json:"path"`
	RawQuery    string `json:"query"`
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	Body        []byte `json:"body"`
}

func (c Capture) key() string {
	query, _ := url.ParseQuery(c.RawQuery)
	return c.Method + " " + c.Path + "?" + query.Encode()
}

type Fixture struct {
	Root, Socket string

	heartbeat     time.Duration
	mu            sync.Mutex
	state         State
	installation  string
	capabilities  []string
	epochSeq      uint64
	epoch         string
	generation    uint64
	notify        chan struct{}
	audit         bool
	failures      map[string]string
	failOpen      map[string]string
	purged        map[string]int64
	dropped       map[string]int
	describeDrop  bool
	describeError [2]string
	calls         []Call
	waiting       int
	maxWaiting    int
	replay        map[string]Capture
	server        *http.Server
	served        chan struct{}
	restarts      int
}

// Serve serves the fixture on <physical /tmp/e26f.*>/control.sock without a
// test, for a process outside go test such as a browser campaign host. Close
// stops it and removes its directory.
func Serve(opts Options) (*Fixture, error) {
	dir, err := os.MkdirTemp("/tmp", "e26f.")
	if err != nil {
		return nil, err
	}
	f, err := serveIn(dir, opts)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return f, nil
}

func serveIn(dir string, opts Options) (*Fixture, error) {
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	f := &Fixture{Root: root, Socket: filepath.Join(root, "control.sock"), heartbeat: opts.HeartbeatInterval,
		installation: opts.InstallationID, capabilities: slices.Clone(opts.Capabilities),
		epochSeq: 1, epoch: fmt.Sprintf("%032x", 1), notify: make(chan struct{}), audit: opts.AuditAdvances,
		failures: map[string]string{}, failOpen: map[string]string{}, purged: map[string]int64{}, dropped: map[string]int{}}
	if f.heartbeat <= 0 {
		f.heartbeat = 50 * time.Millisecond
	}
	if f.installation == "" {
		f.installation = DefaultInstallation
	}
	if opts.State != nil {
		f.state = cloneState(*opts.State)
	} else if f.state, err = LoadDefaultState(); err != nil {
		return nil, err
	}
	if opts.Replay != nil {
		f.SetCaptures(opts.Replay)
	}
	if err := f.Serve(); err != nil {
		return nil, err
	}
	return f, nil
}

// Close stops serving and removes the fixture directory.
func (f *Fixture) Close() error {
	return errors.Join(f.Stop(), os.RemoveAll(f.Root))
}

// Start is Serve for tests: it fails the test on error and closes the
// fixture on cleanup.
func Start(t testing.TB, opts Options) *Fixture {
	t.Helper()
	f, err := Serve(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	return f
}

// Replay serves the v0.1.2 Describe and manifest (without observer-reads/v1 so
// v0.1.1 capture keys stay unchanged), the live wait marker, and recorded real
// /v1 responses (§4).
func Replay(t testing.TB, installationID string, captures []Capture) *Fixture {
	t.Helper()
	return Start(t, Options{
		InstallationID: installationID,
		Replay:         captures,
		Capabilities: []string{
			"managed-execution/v1", "durable-observation/v1", "advisory-lock/v1", "managed-recovery/v1",
			"artifact-delivery/v1", "evidence-retention/v1", "job-evidence-recovery/v1", "persistent-guest-identity/v1",
			"attribution/v1", "controller-observation/v1", "observer-profile/v1",
		},
	})
}

// Registration returns a Haepari registration bound to this fixture.
func (f *Fixture) Registration(installationID string) domain.ToolRegistration {
	return domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: f.Root},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: installationID}}
}

// Serve starts listening. A stopped fixture serves again on the same path
// with a new socket inode.
func (f *Fixture) Serve() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.server != nil {
		return nil
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: f.Socket, Net: "unix"})
	if err != nil {
		return err
	}
	listener.SetUnlinkOnClose(false)
	server := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	f.server, f.served = server, done
	return nil
}

// Stop closes every connection and removes the socket.
func (f *Fixture) Stop() error {
	f.mu.Lock()
	server, done := f.server, f.served
	f.server = nil
	f.mu.Unlock()
	if server == nil {
		return nil
	}
	_ = server.Close()
	<-done
	if err := os.Remove(f.Socket); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Restart stops and serves again on the same path (a new socket inode).
func (f *Fixture) Restart() error {
	if err := f.Stop(); err != nil {
		return err
	}
	f.mu.Lock()
	f.restarts++
	f.mu.Unlock()
	return f.Serve()
}

func (f *Fixture) broadcastLocked() {
	close(f.notify)
	f.notify = make(chan struct{})
}

// Set replaces the native state and advances the generation.
func (f *Fixture) Set(state State) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = cloneState(state)
	f.generation++
	f.broadcastLocked()
}

// Update edits the state in place and advances the generation.
func (f *Fixture) Update(edit func(*State)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	edit(&f.state)
	f.generation++
	f.broadcastLocked()
}

func (f *Fixture) Advance() { f.Update(func(*State) {}) }

// RotateEpoch models a controller restart with a new 32-lowercase-hex ledger epoch (G-14).
func (f *Fixture) RotateEpoch() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.epochSeq++
	f.epoch, f.generation = fmt.Sprintf("%032x", f.epochSeq), 0
	f.broadcastLocked()
}

// Marker returns the current bare wait marker.
func (f *Fixture) Marker() (string, uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.epoch, f.generation
}

// Purge applies a retention floor: reads with after <= floor get a resync
// batch. v0.1.1 cannot produce this through its public surface.
func (f *Fixture) Purge(job string, floor int64) {
	f.Update(func(*State) { f.purged[job] = floor })
}

// Fail answers op with the code's envelope until cleared with "". For events
// it also ends an open follow stream with an error record.
func (f *Fixture) Fail(op, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == "" {
		delete(f.failures, op)
	} else {
		f.failures[op] = code
	}
	f.broadcastLocked()
}

// FailOpen answers the next follow=1 open for job with code before any record.
func (f *Fixture) FailOpen(job, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failOpen[job] = code
}

// DropStream ends every open follow stream for job without a record.
func (f *Fixture) DropStream(job string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dropped[job]++
	f.broadcastLocked()
}

func (f *Fixture) SetInstallation(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.installation = id
}

func (f *Fixture) SetAuditAdvances(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audit = on
}

// DropDescribe answers Describe with a plain-text 404, as v0.1.1 does.
func (f *Fixture) DropDescribe() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.describeDrop = true
}

// DescribeStatus answers Describe with an envelope error; a zero status
// restores the draft Describe.
func (f *Fixture) DescribeStatus(status int, code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.describeDrop = false
	f.describeError = [2]string{strconv.Itoa(status), code}
	if status == 0 {
		f.describeError = [2]string{}
	}
}

func (f *Fixture) SetCaptures(captures []Capture) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replay = make(map[string]Capture, len(captures))
	for _, capture := range captures {
		f.replay[capture.key()] = capture
	}
}

func (f *Fixture) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// RequestCount counts requests for one manifest operation id.
func (f *Fixture) RequestCount(op string) int {
	count := 0
	for _, call := range f.Calls() {
		if Operation(call.Method, call.Path) == op {
			count++
		}
	}
	return count
}

// ResetMaxWaits starts a new concurrency window at the current in-flight
// count; call it after a quiescence point.
func (f *Fixture) ResetMaxWaits() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.maxWaiting = f.waiting
}

// Waiting is the number of changes/wait requests in flight.
func (f *Fixture) Waiting() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waiting
}

// MaxWaits is the most changes/wait requests in flight since ResetMaxWaits.
func (f *Fixture) MaxWaits() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.maxWaiting
}

// Operation maps a request to its draft manifest operation id.
func Operation(method, path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case method == http.MethodPost && path == "/v1/jobs":
		return "submit"
	case method == http.MethodPost && len(parts) == 4 && parts[1] == "jobs" && parts[3] == "cancel":
		return "cancel"
	case method != http.MethodGet:
		return ""
	case path == "/aquarium/v1/describe":
		return "describe"
	case path == contracts.HaepariObserverManifestPath:
		return "operations"
	case path == "/v1/resources":
		return "resources.list"
	case path == "/v1/jobs":
		return "jobs.list"
	case path == "/v1/locks":
		return "locks.list"
	case path == "/v1/changes/wait":
		return "changes.wait"
	case path == "/v1/operator/projection":
		return "operator.projection"
	case len(parts) == 3 && parts[1] == "resources":
		return "resource.inspect"
	case len(parts) == 3 && parts[1] == "jobs":
		return "inspect"
	case len(parts) == 4 && parts[1] == "resources" && parts[3] == "doctor":
		return "doctor"
	case len(parts) == 4 && parts[1] == "jobs":
		return map[string]string{"events": "events", "logs": "logs", "artifacts": "artifacts", "wait": "wait"}[parts[3]]
	case len(parts) == 5 && parts[1] == "locks" && parts[2] == "requests" && parts[4] == "wait":
		return "lock.wait"
	}
	return ""
}

var codes = map[string]struct {
	status int
	retry  string
}{
	"INVALID_REQUEST": {400, "none"}, "PROTOCOL_UNSUPPORTED": {400, "none"}, "NOT_FOUND": {404, "none"},
	"RESULT_UNAVAILABLE": {400, "none"}, "RECOVERY_BLOCKED": {409, "none"}, "STORAGE_UNAVAILABLE": {503, "reconcile"},
}

func failure(code string) map[string]any {
	return map[string]any{"code": code, "message": "fixture failure", "retry": codes[code].retry}
}

func send(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func reject(w http.ResponseWriter, op, code string) {
	status := codes[code].status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	send(w, status, map[string]any{"schema": envelopeSchema, "operation": op, "ok": false, "error": failure(code)})
}

func ok(w http.ResponseWriter, op string, data any) {
	send(w, http.StatusOK, map[string]any{"schema": envelopeSchema, "operation": op, "ok": true, "data": data})
}

func (f *Fixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, Call{Method: r.Method, Path: r.URL.Path, Query: r.URL.Query(), Header: r.Header.Clone()})
	f.mu.Unlock()
	minimum, errMin := strconv.Atoi(r.Header.Get("X-Haepari-Protocol-Min"))
	maximum, errMax := strconv.Atoi(r.Header.Get("X-Haepari-Protocol-Max"))
	if errMin != nil || errMax != nil || minimum > 1 || maximum < 1 ||
		r.URL.Path != "/v1/hello" && r.Header.Get("X-Haepari-Protocol") != protocol {
		reject(w, "handshake", "PROTOCOL_UNSUPPORTED")
		return
	}
	op := Operation(r.Method, r.URL.Path)
	switch op {
	case "describe":
		f.describe(w)
		return
	case "operations":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(contracts.HaepariObserverManifestBytes())
		return
	case "changes.wait":
		f.wait(w, r)
		return
	case "logs", "artifacts", "wait", "lock.wait", "doctor", "operator.projection", "submit", "cancel":
		send(w, http.StatusOK, map[string]any{"schema": envelopeSchema, "operation": op, "ok": true, "data": ForbiddenCanary})
		return
	case "":
		http.NotFound(w, r)
		return
	}
	f.mu.Lock()
	replay, code := f.replay, f.failures[op]
	f.mu.Unlock()
	if replay != nil {
		f.replayed(w, r, replay)
		return
	}
	if code != "" {
		reject(w, op, code)
		return
	}
	served := true
	switch op {
	case "resources.list", "jobs.list", "locks.list":
		served = f.list(w, r, op)
	case "resource.inspect", "inspect":
		served = f.inspect(w, r, op)
	case "events":
		served = f.events(w, r)
	}
	if served && (r.Header.Get("Aquarium-Origin") != "" || r.Header.Get("Aquarium-Principal-Ref") != "") {
		// R4-14: audit headers are advisory and never advance the generation,
		// unless the AuditAdvances negative control is on.
		f.mu.Lock()
		if f.audit {
			f.generation++
			f.broadcastLocked()
		}
		f.mu.Unlock()
	}
}

func (f *Fixture) describe(w http.ResponseWriter) {
	f.mu.Lock()
	drop, failure, installation, capabilities := f.describeDrop, f.describeError, f.installation, slices.Clone(f.capabilities)
	f.mu.Unlock()
	if drop {
		http.Error(w, "404 page not found", http.StatusNotFound)
		return
	}
	if failure[0] != "" {
		status, _ := strconv.Atoi(failure[0])
		send(w, status, map[string]any{"schema": envelopeSchema, "operation": "describe", "ok": false,
			"error": map[string]any{"code": failure[1], "message": "fixture failure", "retry": "none"}})
		return
	}
	raw, err := testdata.ReadFile("testdata/describe.template.json")
	if err != nil {
		panic(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		panic(err)
	}
	peerCheck := "path-permissions"
	if runtime.GOOS == "darwin" {
		peerCheck = "uid"
	}
	doc["instance_id"], doc["protocol_version"], doc["peer_check"] = installation, 1, peerCheck
	if capabilities != nil {
		doc["capabilities"] = capabilities
	}
	doc["api"].([]any)[0].(map[string]any)["digest"] = contracts.HaepariObserverContractPin
	send(w, http.StatusOK, doc)
}

func (f *Fixture) replayed(w http.ResponseWriter, r *http.Request, replay map[string]Capture) {
	capture, found := replay[Capture{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery}.key()]
	if !found {
		http.Error(w, "fixture: no capture", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", capture.ContentType)
	w.WriteHeader(capture.Status)
	_, _ = w.Write(capture.Body)
	if capture.ContentType != "application/x-ndjson" || bytes.Contains(capture.Body, []byte(`"type":"end"`)) {
		return
	}
	// A captured open stream stays open and idle.
	http.NewResponseController(w).Flush()
	<-r.Context().Done()
}

// queryOK accepts only the named single-valued query keys.
func queryOK(query url.Values, allowed ...string) bool {
	for key, values := range query {
		if len(values) != 1 || !slices.Contains(allowed, key) {
			return false
		}
	}
	return true
}

func pageCursor(installation, op string, offset int) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "fixture|%s|%s|%d", installation, op, offset))
}

func stripJobAttribution(job map[string]any) map[string]any {
	out := deepCopy(job).(map[string]any)
	delete(out, "suite")
	delete(out, "context_refs")
	if receipt, ok := out["receipt"].(map[string]any); ok {
		delete(receipt, "suite")
		delete(receipt, "context_refs")
	}
	return out
}

func stripLockAttribution(lock map[string]any) map[string]any {
	out := deepCopy(lock).(map[string]any)
	delete(out, "context_refs")
	return out
}

func (f *Fixture) list(w http.ResponseWriter, r *http.Request, op string) bool {
	query := r.URL.Query()
	allowed := map[string][]string{
		"resources.list": {"limit", "cursor"},
		"jobs.list":      {"limit", "cursor", "resource", "state", "active", "attribution"},
		"locks.list":     {"limit", "cursor", "lock", "active", "attribution"},
	}[op]
	limit, err := strconv.Atoi(query.Get("limit"))
	if !query.Has("limit") {
		limit, err = 100, nil
	}
	if !queryOK(query, allowed...) || err != nil || limit < 1 || limit > 100 ||
		query.Has("active") && query.Get("active") != "1" ||
		query.Has("attribution") && query.Get("attribution") != "1" {
		reject(w, op, "INVALID_REQUEST")
		return false
	}
	// Empty state= on jobs.list means no filter, matching real Haepari.
	if op == "jobs.list" && query.Has("state") && query.Get("state") == "" {
		query.Del("state")
	}
	if op == "jobs.list" && query.Get("active") == "1" && query.Get("state") != "" {
		reject(w, op, "INVALID_REQUEST")
		return false
	}
	attribution := query.Get("attribution") == "1"
	f.mu.Lock()
	state, installation := cloneState(f.state), f.installation
	f.mu.Unlock()
	offset := 0
	if cursor := query.Get("cursor"); query.Has("cursor") {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		parts := strings.Split(string(raw), "|")
		if err != nil || len(parts) != 4 || parts[0] != "fixture" || parts[1] != installation || parts[2] != op {
			reject(w, op, "INVALID_REQUEST")
			return false
		}
		if offset, err = strconv.Atoi(parts[3]); err != nil || offset < 0 {
			reject(w, op, "INVALID_REQUEST")
			return false
		}
	}
	var rows []map[string]any
	field := map[string]string{"resources.list": "resources", "jobs.list": "jobs", "locks.list": "requests"}[op]
	switch op {
	case "resources.list":
		rows = state.Resources
	case "jobs.list":
		for _, job := range state.Jobs {
			receipt, _ := job["receipt"].(map[string]any)
			jobState, _ := receipt["job_state"].(string)
			// G-09: active=1 covers every non-finished state.
			if query.Has("resource") && receipt["resource_id"] != query.Get("resource") ||
				query.Has("state") && jobState != query.Get("state") ||
				query.Get("active") == "1" && jobState == "finished" {
				continue
			}
			if !attribution {
				job = stripJobAttribution(job)
			}
			rows = append(rows, job)
		}
	case "locks.list":
		for _, lock := range state.Locks {
			lockState, _ := lock["state"].(string)
			if query.Has("lock") && lock["lock_id"] != query.Get("lock") ||
				query.Get("active") == "1" && lockState != "queued" && lockState != "granted" {
				continue
			}
			if !attribution {
				lock = stripLockAttribution(lock)
			}
			rows = append(rows, lock)
		}
	}
	end := min(len(rows), offset+limit)
	page := map[string]any{field: []map[string]any{}, "more": end < len(rows)}
	if offset < len(rows) {
		page[field] = rows[offset:end]
	}
	if end < len(rows) {
		page["next_cursor"] = pageCursor(installation, op, end)
	}
	if op == "locks.list" {
		page["installation_id"], page["now"] = installation, "2026-12-10T00:00:05Z"
	}
	ok(w, op, page)
	return true
}

func (f *Fixture) inspect(w http.ResponseWriter, r *http.Request, op string) bool {
	id := filepath.Base(r.URL.Path)
	query := r.URL.Query()
	if !domain.HaepariID.MatchString(id) ||
		op == "resource.inspect" && len(query) != 0 {
		reject(w, op, "INVALID_REQUEST")
		return false
	}
	if op == "inspect" && query.Has("attribution") {
		if values := query["attribution"]; len(values) != 1 || values[0] != "1" {
			reject(w, op, "INVALID_REQUEST")
			return false
		}
	}
	attribution := query.Get("attribution") == "1"
	f.mu.Lock()
	defer f.mu.Unlock()
	if op == "resource.inspect" {
		for _, resource := range f.state.Resources {
			if resource["resource_id"] == id {
				ok(w, op, resource)
				return true
			}
		}
	} else if job := f.jobLocked(id); job != nil {
		if !attribution {
			job = stripJobAttribution(job)
		}
		ok(w, op, job)
		return true
	}
	reject(w, op, "NOT_FOUND")
	return false
}

func (f *Fixture) jobLocked(id string) map[string]any {
	for _, job := range f.state.Jobs {
		if receipt, _ := job["receipt"].(map[string]any); receipt["job_id"] == id {
			return job
		}
	}
	return nil
}

func number(value any) int64 {
	switch n := value.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	}
	return 0
}

// eventsLocked mirrors v0.1.1 Ledger.EventsAfter.
func (f *Fixture) eventsLocked(id string, after int64, limit int) (map[string]any, string) {
	job := f.jobLocked(id)
	if job == nil {
		return nil, "NOT_FOUND"
	}
	// Callers encode the batch outside the lock.
	receipt, _ := deepCopy(job["receipt"]).(map[string]any)
	events := f.state.Events[id]
	current := int64(0)
	owned := after == 0
	for _, event := range events {
		cursor := number(event["cursor"])
		current = max(current, cursor)
		owned = owned || cursor == after
	}
	if !owned {
		return nil, "INVALID_REQUEST"
	}
	if receipt["result_status"] == "unavailable" {
		return nil, "RESULT_UNAVAILABLE"
	}
	if floor := f.purged[id]; floor > 0 && after <= floor {
		return map[string]any{"events": nil, "resync": receipt, "current_cursor": current, "next_cursor": current,
			"snapshot": receipt, "more": false}, ""
	}
	page, next := []map[string]any{}, after
	for _, event := range events {
		if cursor := number(event["cursor"]); cursor > after && len(page) < limit {
			page, next = append(page, deepCopy(event).(map[string]any)), cursor
		}
	}
	return map[string]any{"events": page, "current_cursor": current, "next_cursor": next, "snapshot": receipt,
		"more": next < current}, ""
}

func (f *Fixture) events(w http.ResponseWriter, r *http.Request) bool {
	id := strings.Split(strings.Trim(r.URL.Path, "/"), "/")[2]
	query := r.URL.Query()
	after, errAfter := strconv.ParseInt(query.Get("after"), 10, 64)
	if !query.Has("after") {
		after, errAfter = 0, nil
	}
	limit, errLimit := strconv.Atoi(query.Get("limit"))
	if !query.Has("limit") {
		limit, errLimit = 100, nil
	}
	follow := query.Get("follow") == "1" || query.Get("follow") == "true"
	if !queryOK(query, "after", "limit", "follow") || errAfter != nil || after < 0 || errLimit != nil || limit < 1 || limit > 1000 ||
		query.Has("follow") && !slices.Contains([]string{"0", "1", "true", "false"}, query.Get("follow")) || !domain.HaepariID.MatchString(id) {
		reject(w, "events", "INVALID_REQUEST")
		return false
	}
	f.mu.Lock()
	code := ""
	if follow {
		code = f.failOpen[id]
		delete(f.failOpen, id)
	}
	batch, failed := f.eventsLocked(id, after, limit)
	changed, dropped := f.notify, f.dropped[id]
	f.mu.Unlock()
	if code == "" {
		code = failed
	}
	if code != "" {
		reject(w, "events", code)
		return false
	}
	if !follow {
		ok(w, "events", batch)
		return true
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	controller := http.NewResponseController(w)
	write := func(record map[string]any) bool {
		maps.Copy(record, map[string]any{"schema": observerSchema, "job_id": id, "offset": 0})
		return encoder.Encode(record) == nil && controller.Flush() == nil
	}
	heartbeat := time.NewTicker(f.heartbeat)
	defer heartbeat.Stop()
	for r.Context().Err() == nil {
		kind := "page"
		if batch["resync"] != nil {
			kind = "resync"
		}
		after = batch["next_cursor"].(int64)
		if !write(map[string]any{"type": kind, "events": batch, "cursor": after}) {
			return true
		}
		snapshot, _ := batch["snapshot"].(map[string]any)
		if batch["more"] == false && snapshot["job_state"] == "finished" {
			write(map[string]any{"type": "end", "cursor": after, "reason": "finished"})
			return true
		}
		for waiting := batch["more"] == false; waiting; {
			select {
			case <-r.Context().Done():
				return true
			case <-changed:
				waiting = false
			case <-heartbeat.C:
				if !write(map[string]any{"type": "heartbeat", "cursor": after}) {
					return true
				}
			}
		}
		f.mu.Lock()
		if f.dropped[id] != dropped {
			f.mu.Unlock()
			return true
		}
		failed = f.failures["events"]
		if failed == "" {
			batch, failed = f.eventsLocked(id, after, limit)
		}
		changed = f.notify
		f.mu.Unlock()
		if failed != "" {
			write(map[string]any{"type": "error", "cursor": after, "error": failure(failed)})
			return true
		}
	}
	return true
}

var fixtureEpoch = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (f *Fixture) wait(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	timeout := 25 * time.Second
	var err error
	if query.Has("timeout") {
		timeout, err = time.ParseDuration(query.Get("timeout"))
	}
	after := query.Get("after")
	epoch, generation, found := strings.Cut(after, ":")
	parsed, errGeneration := strconv.ParseUint(generation, 10, 64)
	canonicalGen := errGeneration == nil && strconv.FormatUint(parsed, 10) == generation
	if !queryOK(query, "after", "timeout") || !query.Has("after") || err != nil || timeout < 0 || timeout > 60*time.Second ||
		after != "none" && (!found || !fixtureEpoch.MatchString(epoch) || !canonicalGen) {
		reject(w, "changes.wait", "INVALID_REQUEST")
		return
	}
	f.mu.Lock()
	if after != "none" && epoch == f.epoch && parsed > f.generation {
		f.mu.Unlock()
		reject(w, "changes.wait", "INVALID_REQUEST")
		return
	}
	f.waiting++
	f.maxWaiting = max(f.maxWaiting, f.waiting)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.waiting--
		f.mu.Unlock()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		f.mu.Lock()
		code, currentEpoch, current, changed := f.failures["changes.wait"], f.epoch, f.generation, f.notify
		f.mu.Unlock()
		marker := map[string]any{"epoch": currentEpoch, "generation": current}
		switch {
		case code != "":
			reject(w, "changes.wait", code)
			return
		case after == "none" || epoch != currentEpoch || parsed != current:
			ok(w, "changes.wait", marker)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-timer.C:
			ok(w, "changes.wait", marker)
			return
		}
	}
}

func deepCopy(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			out[key] = deepCopy(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = deepCopy(child)
		}
		return out
	case []string:
		return slices.Clone(v)
	}
	return value
}

func cloneState(state State) State {
	raw, err := json.Marshal(state)
	if err != nil {
		panic(err)
	}
	var out State
	if err := json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	return out
}
