package serviceclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestHaepariProtocolRangeTable(t *testing.T) {
	for _, tc := range []struct {
		min, max     string
		lower, upper uint64
		ok           bool
	}{
		{"1", "2", 1, 1, true},
		{"1", "", 1, 1, true},
		{"0", "2", 1, 1, true},
		{"1", "1180591620717411303424", 1, 1, true}, // 2^70
		{"2", "", 0, 0, false},
		{"1", "1", 0, 0, false},
		{"18446744073709551616", "", 0, 0, false},
		{"x", "", 0, 0, false},
	} {
		lower, upper, err := haepariProtocolRange(domain.ToolPin{Kind: domain.PinProtocolRange, Min: tc.min, Max: tc.max})
		if (err == nil) != tc.ok || lower != tc.lower || upper != tc.upper || err != nil && !errors.Is(err, contracts.ErrIncompatible) {
			t.Errorf("[%s,%s): %d..%d %v", tc.min, tc.max, lower, upper, err)
		}
	}
}

func shortRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gul-hp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestHaepariSocketPathBoundaryAndSymlinks(t *testing.T) {
	base := shortRoot(t)
	physical, _ := filepath.EvalSymlinks(base)
	// 103 bytes is accepted and 104 is rejected with Haepari wording.
	fill := 103 - len(physical) - len("/") - len("/control.sock")
	ok := filepath.Join(base, strings.Repeat("a", fill))
	long := filepath.Join(base, strings.Repeat("b", fill+1))
	for _, dir := range []string{ok, long} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if socket, err := HaepariSocketPath(ok); err != nil || len(socket) != 103 {
		t.Fatalf("103: %q %v", socket, err)
	}
	if _, err := HaepariSocketPath(long); !errors.Is(err, ErrHaepariSocketPathLength) ||
		err.Error() != "Haepari control socket path exceeds 103 bytes" || strings.Contains(err.Error(), "Haeryong") {
		t.Fatalf("104: %v", err)
	}
	for _, root := range []string{"relative", filepath.Join(base, "missing")} {
		if _, err := HaepariSocketPath(root); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s: %v", root, err)
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(ok, link); err != nil {
		t.Fatal(err)
	}
	if socket, err := HaepariSocketPath(link); err != nil || filepath.Dir(socket) != filepath.Join(physical, filepath.Base(ok)) {
		t.Fatalf("symlink resolves physically: %q %v", socket, err)
	}
	// A persisted root that is later a symlink is no longer physical.
	reg := domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: link},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", Max: "2", InstallationID: "install-a"}}
	registration, err := HaepariObserverRegistration(reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Connect(testContext(t), registration); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("symlinked root: %v", err)
	}
}

func TestHaepariRegistrationHeadersWaitAndProtocol(t *testing.T) {
	root := shortRoot(t)
	reg, err := HaepariObserverRegistration(domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: "install-a"}})
	if err != nil {
		t.Fatal(err)
	}
	want := http.Header{"X-Haepari-Protocol-Min": {"1"}, "X-Haepari-Protocol-Max": {"1"}, "X-Haepari-Protocol": {"managed-execution/v1"}}
	if fmt.Sprint(reg.BootstrapHeaders) != fmt.Sprint(want) || fmt.Sprint(reg.ProtocolHeaders) != fmt.Sprint(want) {
		t.Fatalf("headers: %v %v", reg.BootstrapHeaders, reg.ProtocolHeaders)
	}
	if err := validateProtocolHeaders(reg.ProtocolHeaders); err != nil {
		t.Fatal(err)
	}
	encode := reg.WaitEncodings[contracts.HaepariChangesEvent]
	probe := reg.WaitPolicies[contracts.HaepariChangesEvent]
	if q, body, _ := probe.Probe(ChangeMarker{}, 0); q.Encode() != "after=none&timeout=0s" || body != nil {
		t.Fatalf("probe: %s", q.Encode())
	}
	if q, _, _ := encode(ChangeMarker{Epoch: "e1", Generation: 7}, 25*time.Second); q.Encode() != "after=e1%3A7&timeout=25s" {
		t.Fatalf("wait: %s", q.Encode())
	}
	if probe.MaxTimeout != 30*time.Second {
		t.Fatal(probe.MaxTimeout)
	}
	for raw, want := range map[string]string{`{"protocol_version":1}`: "1", `{"protocol_version":"1"}`: "",
		`{"protocol_version":1.0}`: "", `{"protocol_version":01}`: "", `{}`: "", `{"protocol_version":12}`: "12"} {
		if got := reg.ObserveProtocol([]byte(raw), nil); got != want {
			t.Errorf("%s: %q", raw, got)
		}
	}
}

func TestHaepariRequestGuardTwoWay(t *testing.T) {
	manifest, err := contracts.HaepariObserverManifest()
	if err != nil {
		t.Fatal(err)
	}
	admitted := map[string]bool{"changes.wait": true}
	for _, id := range contracts.HaepariObserverReads {
		admitted[id] = true
	}
	for _, op := range manifest.Operations {
		path := strings.ReplaceAll(op.Path, "{id}", "job-1")
		err := haepariRequestGuard(op.Method, path)
		if admitted[op.ID] != (err == nil) {
			t.Errorf("%s %s: %v", op.ID, path, err)
		}
		if admitted[op.ID] {
			for _, method := range []string{http.MethodPost, http.MethodHead, http.MethodDelete} {
				if haepariRequestGuard(method, path) == nil {
					t.Errorf("%s %s admitted", method, path)
				}
			}
		}
	}
	for _, path := range []string{"/aquarium/v1/describe", "/aquarium/v1/operations", "/v1/locks", "/v1/jobs/j.1/events"} {
		if err := haepariRequestGuard(http.MethodGet, path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	for _, path := range []string{"/v1/hello", "/v1/jobs/a%2Fb/events", "/v1/jobs/-x", "/v1/jobs/j/logs", "/v1/locks/requests/r/wait",
		"/v1/operator/projection", "/v1/jobs/j/wait", "/v1/resources/r/doctor", "/v1/jobs/j/events/x"} {
		if !errors.Is(haepariRequestGuard(http.MethodGet, path), ErrOperation) {
			t.Errorf("%s admitted", path)
		}
	}
}

func TestHaepariToolFailureUnwrapAndCarriersReserved(t *testing.T) {
	for class, want := range map[contracts.ActionClass]error{
		contracts.ActionUnavailable: ErrUnavailable, contracts.ActionIncompatible: contracts.ErrIncompatible,
		contracts.ActionOperatorRepair: contracts.ErrIncompatible, contracts.ActionFixRequest: nil,
		contracts.ActionTargetMissing: nil, contracts.ActionEmpty: nil,
	} {
		failure := &ToolFailure{Failure: contracts.RemoteError{Code: "X", Class: class}}
		if got := failure.Unwrap(); got != want {
			t.Errorf("%s: %v", class, got)
		}
	}
	for _, name := range []string{"X-Haepari-Parent-Context", "x-haepari-lock-grant"} {
		if !reservedHeader(name) || validateProtocolHeaders(http.Header{http.CanonicalHeaderKey(name): {"v"}}) == nil {
			t.Errorf("%s is not reserved", name)
		}
	}
	if FilterRequestHeaders(http.Header{"X-Haepari-Lock-Grant": {"grant"}}, []string{"X-Haepari-*"}).Get("X-Haepari-Lock-Grant") != "" {
		t.Fatal("carrier forwarded")
	}
}

// haepariServer serves the embedded Haepari v0.1.2 contract over a Haepari-shaped socket.
type haepariServer struct {
	mu        sync.Mutex
	describe  func(http.ResponseWriter, *http.Request) bool
	handlers  map[string]http.HandlerFunc
	requests  []string
	installID string
}

func (s *haepariServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, r.Method+" "+r.URL.RequestURI())
	s.mu.Unlock()
	if r.Header.Get("X-Haepari-Protocol-Min") != "1" || r.Header.Get("X-Haepari-Protocol-Max") != "1" ||
		r.URL.Path != "/aquarium/v1/describe" && r.Header.Get("X-Haepari-Protocol") != "managed-execution/v1" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"handshake","ok":false,"error":{"code":"PROTOCOL_UNSUPPORTED","message":"protocol version mismatch","retry":"none"}}`))
		return
	}
	switch r.URL.Path {
	case "/aquarium/v1/describe":
		if s.describe != nil && s.describe(w, r) {
			return
		}
		peerCheck := "path-permissions"
		if runtime.GOOS == "darwin" {
			peerCheck = "uid"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema": "aquarium.describe/v1", "tool": "haepari", "tool_version": "0.1.2", "instance_id": s.installID,
			"peer_check": peerCheck, "protocol_version": 1, "manifest": "/aquarium/v1/operations",
			"api": []map[string]string{{"base": "/v1", "contract": "json-schema-2020-12",
				"digest": contracts.HaepariObserverContractPin, "envelope": "haepari.envelope/v1"}},
			"events":           []contracts.EventSource{contracts.HaepariChangesEvent, contracts.HaepariJobEventsEvent},
			"required_headers": []string{"X-Haepari-Protocol-Min", "X-Haepari-Protocol-Max", "X-Haepari-Protocol"},
			"capabilities": []string{
				"managed-execution/v1", "durable-observation/v1", "advisory-lock/v1", "managed-recovery/v1",
				"artifact-delivery/v1", "evidence-retention/v1", "job-evidence-recovery/v1", "persistent-guest-identity/v1",
				"attribution/v1", "observer-reads/v1", "controller-observation/v1", "observer-profile/v1",
			},
			"content_origins": []string{},
		})
	case "/aquarium/v1/operations":
		_, _ = w.Write(contracts.HaepariObserverManifestBytes())
	default:
		if handler := s.handlers[r.URL.Path]; handler != nil {
			handler(w, r)
			return
		}
		http.NotFound(w, r)
	}
}

func connectHaepari(t *testing.T, server *haepariServer) (*Client, Registration) {
	t.Helper()
	server.installID = "install-a"
	root, _, _ := haepariUnixFixture(t, server)
	reg, err := HaepariObserverRegistration(domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", Max: "2", InstallationID: "install-a"}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := Connect(testContext(t), reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c, reg
}

func TestHaepariConnectDescribeClassification(t *testing.T) {
	for _, tc := range []struct {
		name     string
		describe func(http.ResponseWriter, *http.Request) bool
		want     error
	}{
		{"protocol unsupported", func(w http.ResponseWriter, _ *http.Request) bool {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"handshake","ok":false,"error":{"code":"PROTOCOL_UNSUPPORTED","message":"m","retry":"none"}}`))
			return true
		}, contracts.ErrIncompatible},
		{"missing describe", func(w http.ResponseWriter, r *http.Request) bool { http.NotFound(w, r); return true }, ErrUnavailable},
		{"storage", func(w http.ResponseWriter, _ *http.Request) bool {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"describe","ok":false,"error":{"code":"STORAGE_UNAVAILABLE","message":"m","retry":"reconcile"}}`))
			return true
		}, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &haepariServer{describe: tc.describe, installID: "install-a"}
			root, _, _ := haepariUnixFixture(t, server)
			reg, err := HaepariObserverRegistration(domain.ToolRegistration{ID: domain.ToolHaepari, Enabled: true,
				Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
				Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: "install-a"}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Connect(testContext(t), reg)
			if !errors.Is(err, tc.want) || tc.want == ErrUnavailable && errors.Is(err, contracts.ErrIncompatible) {
				t.Fatalf("err=%v", err)
			}
			if len(server.requests) != 1 {
				t.Fatalf("requests after failed describe: %v", server.requests)
			}
		})
	}
	// A matching describe connects with all three headers on every call.
	server := &haepariServer{}
	c, _ := connectHaepari(t, server)
	if c.instanceID != "install-a" || len(server.requests) != 2 {
		t.Fatalf("requests: %v", server.requests)
	}
	if _, err := c.Do(testContext(t), "wait", Request{Params: map[string]string{"id": "j"}}); !errors.Is(err, ErrOperation) {
		t.Fatalf("guard: %v", err)
	}
}

func TestHaepariWaitAndStreamOpenClassification(t *testing.T) {
	server := &haepariServer{handlers: map[string]http.HandlerFunc{}}
	c, _ := connectHaepari(t, server)
	var waitIndex, streamIndex int
	for i, source := range c.Events() {
		switch source {
		case contracts.HaepariChangesEvent:
			waitIndex = i
		case contracts.HaepariJobEventsEvent:
			streamIndex = i
		}
	}
	envelope := func(status int, code, retry string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = fmt.Fprintf(w, `{"schema":"haepari.envelope/v1","operation":"events","ok":false,"error":{"code":%q,"message":"m","retry":%q}}`, code, retry)
		}
	}
	server.handlers["/v1/changes/wait"] = envelope(503, "STORAGE_UNAVAILABLE", "reconcile")
	_, err := c.ProbeWait(testContext(t), waitIndex, Request{})
	var failure *ToolFailure
	if !errors.As(err, &failure) || failure.Failure.Class != contracts.ActionUnavailable || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("wait 503: %v", err)
	}
	server.handlers["/v1/changes/wait"] = envelope(400, "INVALID_REQUEST", "none")
	_, err = c.WaitWithRequest(testContext(t), waitIndex, Request{}, ChangeMarker{Epoch: "00000000000000000000000000000001", Generation: 1}, time.Second)
	if !errors.As(err, &failure) || failure.Failure.Class != contracts.ActionFixRequest || errors.Is(err, ErrUnavailable) {
		t.Fatalf("wait 400: %v", err)
	}
	server.handlers["/v1/changes/wait"] = envelope(409, "RECOVERY_BLOCKED", "none")
	_, err = c.ProbeWait(testContext(t), waitIndex, Request{})
	if !errors.As(err, &failure) || failure.Failure.Class != contracts.ActionOperatorRepair || !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("wait 409 RECOVERY_BLOCKED: %v", err)
	}
	server.handlers["/v1/changes/wait"] = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) }
	if _, err = c.ProbeWait(testContext(t), waitIndex, Request{}); !errors.Is(err, ErrUnavailable) || errors.As(err, &failure) {
		t.Fatalf("unclassified wait: %v", err)
	}
	for code, class := range map[string]contracts.ActionClass{"NOT_FOUND": contracts.ActionTargetMissing,
		"RESULT_UNAVAILABLE": contracts.ActionEmpty, "INVALID_REQUEST": contracts.ActionFixRequest} {
		status := 400
		if code == "NOT_FOUND" {
			status = 404
		}
		server.handlers["/v1/jobs/j1/events"] = envelope(status, code, "none")
		_, err := c.OpenNDJSON(testContext(t), streamIndex, Request{Params: map[string]string{"id": "j1"}})
		if !errors.As(err, &failure) || failure.Failure.Class != class {
			t.Errorf("open %s: %v", code, err)
		}
	}
}

func TestHaepariChangesWaitEnvelopeAndQueryGuard(t *testing.T) {
	const epoch1 = "00000000000000000000000000000001"
	const epoch2 = "00000000000000000000000000000002"
	server := &haepariServer{handlers: map[string]http.HandlerFunc{}}
	c, _ := connectHaepari(t, server)
	waitIndex := -1
	for i, source := range c.Events() {
		if source == contracts.HaepariChangesEvent {
			waitIndex = i
		}
	}
	if waitIndex < 0 {
		t.Fatal("missing changes.wait event source")
	}
	// Extra query parameters are refused before sending a request (G-13).
	before := len(server.requests)
	if _, err := c.ProbeWait(testContext(t), waitIndex, Request{Query: url.Values{"extra": {"1"}}}); !errors.Is(err, ErrOperation) {
		t.Fatalf("extra query on probe: %v", err)
	}
	if _, err := c.WaitWithRequest(testContext(t), waitIndex, Request{Query: url.Values{"after": {"bad"}}},
		ChangeMarker{Epoch: epoch1, Generation: 1}, time.Second); !errors.Is(err, ErrOperation) {
		t.Fatalf("extra query on wait: %v", err)
	}
	if len(server.requests) != before {
		t.Fatalf("extra query reached server: %v", server.requests[before:])
	}

	// Valid enveloped marker preserves uint64 max generation (G-01, G-14, G-15).
	server.handlers["/v1/changes/wait"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after") != "none" && r.URL.Query().Get("after") != epoch1+":1" {
			t.Errorf("unexpected after: %s", r.URL.RawQuery)
		}
		if len(r.URL.Query()) != 2 || !r.URL.Query().Has("after") || !r.URL.Query().Has("timeout") {
			t.Errorf("unexpected wait query keys: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":true,"data":{"epoch":"` + epoch2 + `","generation":18446744073709551615}}`))
	}
	probe, err := c.ProbeWait(testContext(t), waitIndex, Request{})
	if err != nil || probe != (ChangeMarker{Epoch: epoch2, Generation: ^uint64(0)}) {
		t.Fatalf("probe = %+v, err=%v", probe, err)
	}
	got, err := c.WaitWithRequest(testContext(t), waitIndex, Request{}, ChangeMarker{Epoch: epoch1, Generation: 1}, time.Second)
	if err != nil || !got.EpochChanged || got.ChangeMarker != (ChangeMarker{Epoch: epoch2, Generation: ^uint64(0)}) {
		t.Fatalf("wait = %+v, err=%v", got, err)
	}

	// Bare markers, wrong operations, ok:false, non-32-hex epochs, and duplicate keys are rejected.
	for _, raw := range []string{
		`{"epoch":"` + epoch1 + `","generation":1}`,
		`{"schema":"haepari.envelope/v1","operation":"other","ok":true,"data":{"epoch":"` + epoch1 + `","generation":1}}`,
		`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":false,"data":{"epoch":"` + epoch1 + `","generation":1}}`,
		`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":true,"error":{"code":"X"},"data":{"epoch":"` + epoch1 + `","generation":1}}`,
		`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":true,"data":{"epoch":"e1","generation":1}}`,
		`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":true,"data":{"epoch":"0000000000000000000000000000000G","generation":1}}`,
		`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":true,"ok":true,"data":{"epoch":"` + epoch1 + `","generation":1}}`,
		`{"schema":"haepari.envelope/v1","operation":"changes.wait","ok":true,"data":{"epoch":"` + epoch1 + `","generation":1,"extra":true}}`,
	} {
		server.handlers["/v1/changes/wait"] = func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(raw))
		}
		if _, err := c.ProbeWait(testContext(t), waitIndex, Request{}); !errors.Is(err, contracts.ErrIncompatible) {
			t.Errorf("accepted invalid changes.wait body %s: %v", raw, err)
		}
	}
}
