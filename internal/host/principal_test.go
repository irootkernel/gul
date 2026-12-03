package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	openRender    = "render.open"
	endRender     = "render-principal-end"
	closeRender   = "render.close"
	toolAPIBase   = "/api/v1"
	toolOpenPath  = toolAPIBase + "/render"
	toolEndPath   = serviceclient.HaeryongPrincipalEndPath
	toolClosePath = toolOpenPath + "/{handle}"
	toolDescribe  = "/aquarium/v1/describe"
	toolManifest  = "/aquarium/v1/operations"
)

func principalToolFixture(t *testing.T, bulk bool, instance *atomic.Value, perform http.HandlerFunc,
	describeOverride ...func(http.ResponseWriter, contracts.Describe),
) PrincipalService {
	t.Helper()
	remote := false
	// The client dispatches the pinned operation path as written.
	operations := []contracts.Operation{{
		ID: openRender, Method: "POST", Path: toolOpenPath, Class: "action", Remote: &remote, Idempotency: "none",
		PrincipalBound: true, RequestHeaders: []string{"Cookie", "X-Gul-CSRF"},
	}}
	if bulk {
		operations = append(operations, contracts.Operation{
			ID: endRender, Method: "POST", Path: toolEndPath, Class: "action", Remote: &remote,
			PrincipalEnd: true, Idempotency: "key-required", Body: "none", Response: "none",
		})
	} else {
		operations = append(operations, contracts.Operation{
			ID: closeRender, Method: "DELETE", Path: toolClosePath, Class: "action", Remote: &remote,
			Idempotency: "natural", Body: "none",
		})
	}
	operations = append(operations, contracts.Operation{ID: "events", Method: "GET", Path: serviceclient.HaeryongLibraryEvents.Path,
		Class: "read", Remote: new(true), Body: "none", Response: "stream", Blocking: true})
	const kind = "json-schema-2020-12"
	tool := domain.ToolHaeryong
	index := make([]contracts.ContractOperation, 0, len(operations))
	for _, op := range operations {
		index = append(index, contracts.ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID})
	}
	contract := []byte(`{"$schema":"https://json-schema.org/draft/2020-12/schema"}`)
	manifest, err := json.Marshal(contracts.Manifest{Schema: "aquarium.operation-manifest/v1", Tool: tool, API: toolAPIBase, Operations: operations})
	if err != nil {
		t.Fatal(err)
	}
	pin := contracts.APIPin{Tool: tool, Base: toolAPIBase, ContractKind: kind, Envelope: string(contracts.ProfileHaeryong),
		ContractDigest: contracts.RawDigest(contract), ManifestDigest: contracts.RawDigest(manifest)}
	contractIndex := contracts.ManifestContract{Tool: tool, Base: toolAPIBase, Kind: kind, Operations: index}
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, contractIndex)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("/tmp", "gul-e21-principal-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	socket, err := serviceclient.HaeryongSocketPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(socket), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("Haeryong received a transport credential")
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Gul-CSRF") != "" {
			t.Error("tool received Gul browser authority")
		}
		switch r.URL.Path {
		case toolDescribe:
			describe := contracts.Describe{
				Schema: "aquarium.describe/v1", Tool: tool, ToolVersion: "v1.0.0", InstanceID: instance.Load().(string),
				Manifest: toolManifest, Events: []contracts.EventSource{serviceclient.HaeryongLibraryEvents}, API: []contracts.API{{Base: toolAPIBase, Contract: kind, Digest: pin.ContractDigest, Envelope: pin.Envelope}},
			}
			if len(describeOverride) > 0 {
				describeOverride[0](w, describe)
			} else {
				_ = json.NewEncoder(w).Encode(describe)
			}
		case toolManifest:
			_, _ = w.Write(manifest)
		default:
			perform(w, r)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return PrincipalService{Registration: serviceclient.Registration{
		Tool: domain.ToolRegistration{ID: tool, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "test"},
			Pin: domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}},
		Endpoint: serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: socket},
		APIPin:   pin, ContractFiles: contracts.ContractFiles{Format: contracts.ContractSingle, Entrypoint: "api.json",
			Files: []contracts.ContractFile{{Path: "api.json", Bytes: contract}}},
		ManifestContract: contractIndex, ManifestContractPin: indexPin,
	}, CloseOperation: closeRender, CloseHandleParam: "handle", LostOpenLease: 30 * time.Second}
}

func principalFixtureTarget(t *testing.T, reg PrincipalService) auth.CleanupTarget {
	t.Helper()
	client, err := serviceclient.Connect(t.Context(), reg.Registration)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	return reg.clientTarget(client)
}

func hostPasswordOwner(t *testing.T, h *Host) string {
	t.Helper()
	grant, err := h.Boundary.Accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	subject, err := h.Boundary.Accounts.FirstRunSetup(t.Context(), grant, []byte("fake tool lifecycle owner"))
	if err != nil {
		t.Fatal(err)
	}
	return subject
}

func openTestRender(ctx context.Context, tools principalTools, publish func(string) error) error {
	input := serviceclient.Request{Header: http.Header{"Cookie": {"browser bearer"}, "X-Gul-Csrf": {"browser CSRF"}}}
	return tools.Open(ctx, domain.ToolHaeryong, openRender, input, func(resp *serviceclient.Response) (string, error) {
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("open status %d", resp.StatusCode)
		}
		handle, err := io.ReadAll(io.LimitReader(resp.Body, 128))
		return string(handle), err
	}, publish)
}

func awaitPrincipal[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(6 * time.Second):
		t.Fatal("timed out waiting for principal lifecycle")
		var zero T
		return zero
	}
}

func awaitCleanupRecord(t *testing.T, h *Host, at time.Time, principal string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		jobs, err := h.store.Auth().DuePrincipalCleanup(ctx, at, 16)
		if err != nil {
			t.Fatal(err)
		}
		due := false
		for _, job := range jobs {
			due = due || job.PrincipalRef == principal
		}
		if !due {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("cleanup attempt was not durably recorded")
		case <-ticker.C:
		}
	}
}

func TestHostPrincipalLifecycle(t *testing.T) {
	t.Run("revoke-racing-open-retry-and-restart", func(t *testing.T) {
		var instance atomic.Value
		instance.Store("fake-instance-a")
		var attempts atomic.Int32
		entered, releaseOpen := make(chan string, 1), make(chan struct{})
		defer func() {
			select {
			case <-releaseOpen:
			default:
				close(releaseOpen)
			}
		}()
		type endCall struct{ principal, key string }
		ended := make(chan endCall, 4)
		reg := principalToolFixture(t, true, &instance, func(w http.ResponseWriter, r *http.Request) {
			ref := r.Header.Get(serviceclient.PrincipalRefHeader)
			switch r.URL.Path {
			case toolOpenPath:
				entered <- ref
				select {
				case <-releaseOpen:
					_, _ = io.WriteString(w, "late-render")
				case <-r.Context().Done():
				}
			case toolEndPath:
				attempt := attempts.Add(1)
				if attempt == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
				} else {
					w.WriteHeader(http.StatusNoContent)
				}
				ended <- endCall{ref, r.Header.Get("Idempotency-Key")}
			default:
				http.NotFound(w, r)
			}
		})
		cfg := config(t)
		start := time.Now().UTC()
		var elapsed atomic.Int64
		cfg.SessionClock = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
		cfg.PrincipalServices = func(domain.ToolID) (PrincipalService, bool, error) { return reg, true, nil }
		h := started(t, cfg)
		sessions := h.Boundary.Sessions
		creds, err := sessions.Issue(t.Context(), hostPasswordOwner(t, h))
		if err != nil {
			t.Fatal(err)
		}
		bound, release, err := sessions.Bind(t.Context(), creds.Token, false)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		tools := h.principalTools
		result := make(chan error, 1)
		go func() {
			result <- openTestRender(bound, tools, func(string) error {
				t.Error("late tool handle reached browser publication")
				return nil
			})
		}()
		select {
		case ref := <-entered:
			if ref != creds.Session.PrincipalRef {
				t.Fatal("tool received wrong principal ref")
			}
		case err := <-result:
			t.Fatalf("open returned before reaching the tool handler: %v", err)
		case <-time.After(6 * time.Second):
			t.Fatal("timed out waiting for the tool to receive the open")
		}
		if err := sessions.Revoke(t.Context(), creds.Token); err != nil || bound.Err() == nil {
			t.Fatal("local revocation did not cancel authority", err)
		}
		if err := openTestRender(bound, tools, func(string) error { return nil }); !errors.Is(err, auth.ErrInvalidSession) {
			t.Fatal("revoked principal admitted a new open", err)
		}
		close(releaseOpen)
		if err := awaitPrincipal(t, result); !errors.Is(err, auth.ErrInvalidSession) {
			t.Fatal("late open survived revocation", err)
		}
		first := awaitPrincipal(t, ended)
		if first.principal != creds.Session.PrincipalRef || first.key == "" {
			t.Fatal("principal_end omitted its ref or stable operation key")
		}
		awaitCleanupRecord(t, h, cfg.SessionClock(), creds.Session.PrincipalRef)
		if err := h.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		elapsed.Store(int64(2 * time.Second))
		started(t, cfg)
		if second := awaitPrincipal(t, ended); second != first {
			t.Fatal("restarted worker changed cleanup identity")
		}
	})

	t.Run("idle-and-startup-expiry", func(t *testing.T) {
		var instance atomic.Value
		instance.Store("fake-instance-a")
		ended := make(chan string, 3)
		reg := principalToolFixture(t, true, &instance, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case toolOpenPath:
				_, _ = io.WriteString(w, "render")
			case toolEndPath:
				w.WriteHeader(http.StatusNoContent)
				ended <- r.Header.Get(serviceclient.PrincipalRefHeader)
			default:
				http.NotFound(w, r)
			}
		})
		cfg := config(t)
		start := time.Now().UTC()
		var elapsed atomic.Int64
		cfg.SessionClock = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
		cfg.PrincipalServices = func(domain.ToolID) (PrincipalService, bool, error) { return reg, true, nil }
		h := started(t, cfg)
		subject := hostPasswordOwner(t, h)
		var devices []auth.Credentials
		for i := range 2 {
			elapsed.Store(int64(time.Duration(i) * time.Minute))
			creds, err := h.Boundary.Sessions.Issue(t.Context(), subject)
			if err != nil {
				t.Fatal(err)
			}
			bound, release, err := h.Boundary.Sessions.Bind(t.Context(), creds.Token, false)
			if err != nil {
				t.Fatal(err)
			}
			err = openTestRender(bound, h.principalTools, func(handle string) error {
				if handle != "render" {
					return errors.New("wrong confirmed handle")
				}
				return nil
			})
			release()
			if err != nil {
				t.Fatal(err)
			}
			devices = append(devices, creds)
		}
		elapsed.Store(int64(auth.SessionLifetime))
		if ref := awaitPrincipal(t, ended); ref != devices[0].Session.PrincipalRef {
			t.Fatal("idle sweep ended the wrong device")
		}
		awaitCleanupRecord(t, h, cfg.SessionClock(), devices[0].Session.PrincipalRef)
		if err := h.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		elapsed.Add(int64(time.Minute))
		restarted := started(t, cfg)
		rows, err := restarted.store.Auth().ListDeviceSessions(t.Context(), subject, cfg.SessionClock())
		if err != nil || len(rows) != 2 || rows[0].EndReason != auth.EndExpired ||
			!rows[0].EndedAt.Equal(devices[1].Session.ExpiresAt) {
			t.Fatal("startup sweep did not commit exact expiration before returning", rows, err)
		}
		if ref := awaitPrincipal(t, ended); ref != devices[1].Session.PrincipalRef {
			t.Fatal("startup sweep ended the wrong device")
		}
	})
}

func TestHostPrincipalCleanupCloseAndReplacement(t *testing.T) {
	var instance atomic.Value
	instance.Store("fake-instance-a")
	closed := make(chan string, 2)
	reg := principalToolFixture(t, false, &instance, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != toolOpenPath+"/confirmed" || r.Method != http.MethodDelete {
			t.Errorf("unexpected cleanup operation %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		closed <- r.Header.Get(serviceclient.PrincipalRefHeader)
	})
	target := principalFixtureTarget(t, reg)
	job := auth.CleanupJob{ID: 1, PrincipalRef: "gul-session:opaque-fixture-principal", Target: target,
		Mode: auth.CleanupClose, HandleID: "confirmed"}
	tools := principalTools{resolve: func(domain.ToolID) (PrincipalService, bool, error) { return reg, true, nil }}
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "" || err != nil {
		t.Fatal("individual close failed", reason, err)
	}
	if ref := awaitPrincipal(t, closed); ref != job.PrincipalRef {
		t.Fatal("individual close missing principal ref")
	}
	job.Mode = auth.CleanupLease
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "" || err != nil {
		t.Fatal("lease settlement failed", reason, err)
	}
	job.Mode = auth.CleanupClose
	instance.Store("service-replaced")
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "tool_instance_changed" || err != nil {
		t.Fatal("instance replacement did not abandon cleanup", reason, err)
	}
	reg.Registration.APIPin.ManifestDigest = contracts.RawDigest([]byte("different pinned manifest"))
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "registration_changed" || err != nil {
		t.Fatal("pin replacement did not abandon cleanup", reason, err)
	}
	instance.Store("fake-instance-a")
	job.Target.PinID = reg.target("fake-instance-a", "").PinID
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "tool_identity_changed" || err != nil {
		t.Fatal("fetched manifest pin mismatch did not abandon cleanup", reason, err)
	}
	tools.resolve = nil
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "" || !errors.Is(err, auth.ErrUnavailable) {
		t.Fatal("missing registration authority did not keep cleanup retryable", reason, err)
	}
	tools.resolve = func(domain.ToolID) (PrincipalService, bool, error) { return PrincipalService{}, false, nil }
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "registration_removed" || err != nil {
		t.Fatal("removed registration did not abandon cleanup", reason, err)
	}
	select {
	case got := <-closed:
		t.Fatal("unexpected dispatch", got)
	default:
	}
}

func TestHostPrincipalLostResponseWaitsForLease(t *testing.T) {
	var instance atomic.Value
	instance.Store("fake-instance-a")
	var dispatches atomic.Int32
	reg := principalToolFixture(t, false, &instance, func(w http.ResponseWriter, r *http.Request) {
		dispatches.Add(1)
		if r.URL.Path != toolOpenPath || r.Method != http.MethodPost {
			t.Errorf("unexpected operation during lost-response test: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close() // The tool accepted the open, but its response was lost.
	})
	cfg := config(t)
	start := time.Now().UTC()
	var elapsed atomic.Int64
	cfg.SessionClock = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
	cfg.PrincipalServices = func(domain.ToolID) (PrincipalService, bool, error) { return reg, true, nil }
	h := started(t, cfg)
	s := h.Boundary.Sessions
	creds, err := s.Issue(t.Context(), hostPasswordOwner(t, h))
	if err != nil {
		t.Fatal(err)
	}
	bound, release, err := s.Bind(t.Context(), creds.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := openTestRender(bound, h.principalTools, func(string) error {
		t.Error("lost open was published")
		return nil
	}); !errors.Is(err, serviceclient.ErrUnavailable) || dispatches.Load() != 1 {
		t.Fatal("fake tool did not lose its accepted response", err)
	}
	if err := s.Revoke(t.Context(), creds.Token); err != nil {
		t.Fatal(err)
	}
	if jobs, err := h.store.Auth().DuePrincipalCleanup(t.Context(), start, 16); err != nil || len(jobs) != 0 {
		t.Fatal("lease was eligible before expiry", jobs, err)
	}
	later := start.Add(time.Hour)
	if jobs, err := h.store.Auth().DuePrincipalCleanup(t.Context(), later, 16); err != nil ||
		len(jobs) != 1 || jobs[0].Mode != auth.CleanupLease || jobs[0].HandleID != "" {
		t.Fatal("lost open did not retain its lease disposition", jobs, err)
	}
	elapsed.Store(int64(time.Hour))
	awaitCleanupRecord(t, h, later, creds.Session.PrincipalRef)
	if dispatches.Load() != 1 {
		t.Fatal("lease settlement dispatched another tool operation")
	}
}

func TestHostPrincipalEndWaitsForLateOpenLeaseAfterRestart(t *testing.T) {
	var instance atomic.Value
	instance.Store("fake-instance-a")
	var renderOpen atomic.Bool
	var endCalls atomic.Int32
	allowLateOpen, lateOpen := make(chan struct{}), make(chan struct{})
	ended := make(chan bool, 2)
	reg := principalToolFixture(t, true, &instance, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case toolOpenPath:
			// A tool can still finish an accepted open after its client times out.
			select {
			case <-allowLateOpen:
				renderOpen.Store(true)
				close(lateOpen)
			case <-t.Context().Done():
			}
		case toolEndPath:
			endCalls.Add(1)
			hadOpen := renderOpen.Swap(false)
			w.WriteHeader(http.StatusNoContent)
			ended <- hadOpen
		default:
			http.NotFound(w, r)
		}
	})
	cfg := config(t)
	start := time.Now().UTC()
	var elapsed atomic.Int64
	cfg.SessionClock = func() time.Time { return start.Add(time.Duration(elapsed.Load())) }
	cfg.PrincipalServices = func(domain.ToolID) (PrincipalService, bool, error) { return reg, true, nil }
	h := started(t, cfg)
	s := h.Boundary.Sessions
	creds, err := s.Issue(t.Context(), hostPasswordOwner(t, h))
	if err != nil {
		t.Fatal(err)
	}
	bound, release, err := s.Bind(t.Context(), creds.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := openTestRender(bound, h.principalTools, func(string) error {
		t.Error("timed-out open published a handle")
		return nil
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("open did not time out", err)
	}
	if err := h.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	restarted := started(t, cfg)
	if err := restarted.Boundary.Sessions.Revoke(t.Context(), creds.Token); err != nil {
		t.Fatal(err)
	}
	if awaitPrincipal(t, ended) {
		t.Fatal("fixture completed the open before the early principal_end")
	}
	awaitCleanupRecord(t, restarted, start, creds.Session.PrincipalRef)
	close(allowLateOpen)
	awaitPrincipal(t, lateOpen)
	beforeLease := start.Add(reg.LostOpenLease - time.Nanosecond)
	if jobs, err := restarted.store.Auth().DuePrincipalCleanup(t.Context(), beforeLease, 16); err != nil || len(jobs) != 0 {
		t.Fatal("early acknowledgement made lease cleanup eligible before expiry", jobs, err)
	}
	afterLease := start.Add(time.Hour)
	if jobs, err := restarted.store.Auth().DuePrincipalCleanup(t.Context(), afterLease, 16); err != nil ||
		len(jobs) != 1 || jobs[0].Mode != auth.CleanupLease || !renderOpen.Load() {
		t.Fatal("late open lost its lease recovery record", jobs, err)
	}
	renderOpen.Store(false) // The tool's unrenewed lease has expired.
	elapsed.Store(int64(time.Hour))
	awaitCleanupRecord(t, restarted, afterLease, creds.Session.PrincipalRef)
	if endCalls.Load() != 1 {
		t.Fatal("lease settlement issued another tool call", endCalls.Load())
	}
}

func TestHostPrincipalCleanupRetriesIncompleteDiscoveryAndDetectsVerifiedMismatch(t *testing.T) {
	const (
		invalidDescribe = iota
		unavailableDescribe
		validDescribe
		changedDigest
	)
	var state atomic.Int32
	var instance atomic.Value
	instance.Store("fake-instance-a")
	var closed atomic.Int32
	reg := principalToolFixture(t, false, &instance, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != toolOpenPath+"/confirmed" || r.Method != http.MethodDelete {
			t.Errorf("unexpected cleanup operation %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		closed.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}, func(w http.ResponseWriter, doc contracts.Describe) {
		switch state.Load() {
		case invalidDescribe:
			_, _ = io.WriteString(w, `{"schema":`)
			return
		case unavailableDescribe:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case changedDigest:
			doc.API[0].Digest = contracts.RawDigest([]byte("different pinned contract"))
		}
		_ = json.NewEncoder(w).Encode(doc)
	})
	tools := principalTools{resolve: func(domain.ToolID) (PrincipalService, bool, error) { return reg, true, nil }}
	state.Store(validDescribe)
	target := principalFixtureTarget(t, reg)
	state.Store(invalidDescribe)

	job := auth.CleanupJob{ID: 1, PrincipalRef: "gul-session:opaque-fixture-principal",
		Target: target, Mode: auth.CleanupClose, HandleID: "confirmed"}
	for _, next := range []int32{invalidDescribe, unavailableDescribe} {
		state.Store(next)
		if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "" || err == nil || closed.Load() != 0 {
			t.Fatal("discovery outage was not retryable", next, reason, err)
		}
	}
	state.Store(validDescribe)
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "" || err != nil || closed.Load() != 1 {
		t.Fatal("same tool did not recover", reason, err)
	}
	state.Store(changedDigest)
	if reason, err := tools.CleanupPrincipal(t.Context(), job); reason != "tool_identity_changed" || err != nil || closed.Load() != 1 {
		t.Fatal("verified digest mismatch was not terminal", reason, err)
	}
}
