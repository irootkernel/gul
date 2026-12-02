package dolgoraev2

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fakeDolgoraeEnvironment(t *testing.T) (dir, socket, marker string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	socket, marker = filepath.Join(dir, "d.sock"), filepath.Join(dir, "started")
	t.Setenv("PATH", dir)
	t.Setenv("DOLGORAE_HOME", dir)
	t.Setenv("DOLGORAE_SOCKET", socket)
	t.Setenv("GUL_TEST_AUTOSTART_MARKER", marker)
	t.Setenv("AQUARIUM_CONTEXT", "fixture-context")
	t.Setenv("DOLGORAE_ACTOR_TOKEN", "fixture-token")
	script := "#!/bin/sh\nif [ \"${AQUARIUM_CONTEXT+x}${DOLGORAE_ACTOR_TOKEN+x}\" ]; then exit 1; fi\nprintf '%s\\n' \"$@\" > \"$GUL_TEST_AUTOSTART_MARKER\"\n"
	if err := os.WriteFile(filepath.Join(dir, "dolgorae"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return dir, socket, marker
}

func TestManagerAutoStartModeTransitions(t *testing.T) {
	for _, initial := range []struct {
		name                   string
		disabled, autoStart    bool
		connectOnly, wantSpawn bool
	}{
		{name: "enable provider", disabled: true, autoStart: true, wantSpawn: true},
		{name: "enable auto-start", wantSpawn: true},
		{name: "keep explicit socket connect-only", connectOnly: true},
	} {
		t.Run(initial.name, func(t *testing.T) {
			dir, socket, marker := fakeDolgoraeEnvironment(t)
			m := NewManager(ManagerConfig{
				HomeDir: dir, SocketPath: socket, Disabled: initial.disabled, AutoStart: initial.autoStart,
				ConnectOnly: initial.connectOnly, PollInterval: time.Hour,
			})
			if err := m.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer m.Stop(context.Background())
			if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("initial mode unexpectedly ran the fake executable: %v", err)
			}
			m.SetMode(true, true)
			if !initial.wantSpawn {
				// Let the production initializer finish at least one probe before
				// checking the spawn marker. Calling Probe also verifies the external socket path.
				if err := m.Probe(t.Context()); !socketAbsent(err) {
					t.Fatalf("connect-only probe = %v", err)
				}
				if err := m.Stop(t.Context()); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("connect-only mode started the fake executable: %v", err)
				}
				return
			}
			want := "serve\n--home\n" + dir + "\n--socket\n" + socket + "\n"
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if got, _ := os.ReadFile(marker); string(got) == want {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			got, err := os.ReadFile(marker)
			t.Fatalf("detached fixture arguments = %q, err = %v", got, err)
		})
	}
}

type modeTransport func(*http.Request) (*http.Response, error)

func (f modeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func modeResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestManagerGenerationCancelsReadsAndPreservesAdmittedMutation(t *testing.T) {
	m := NewManager(ManagerConfig{SocketPath: filepath.Join(t.TempDir(), "fixture.sock")})
	c := m.Client()
	old, err := c.Bind(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	mutation, read, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
	c.httpClient.Transport = modeTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method == http.MethodPost {
			close(mutation)
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-finish:
				return modeResponse(`{"turn_id":"accepted"}`), nil
			}
		}
		close(read)
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	c.sseClient.Transport = c.httpClient.Transport
	ctx, cancel := context.WithTimeout(old, 2*time.Second)
	defer cancel()
	probeDone, mutationDone := make(chan error, 1), make(chan error, 1)
	go func() { probeDone <- m.Probe(ctx) }()
	go func() {
		accepted, err := c.SubmitTurn(ctx, "session", SubmitTurnRequest{Text: "fixture"})
		if err == nil && accepted.TurnID != "accepted" {
			err = errors.New("lost accepted turn ID")
		}
		mutationDone <- err
	}()
	for _, arrived := range []chan struct{}{mutation, read} {
		select {
		case <-arrived:
		case <-ctx.Done():
			t.Fatal("transport was not entered")
		}
	}
	m.SetMode(false, false)
	if err := <-probeDone; !errors.Is(err, ErrDisabled) || m.Status().Health != "disabled" || m.Capabilities() != nil {
		t.Fatalf("canceled probe = %v, status = %+v", err, m.Status())
	}
	for name, request := range map[string]func() error{
		"probe":          func() error { return m.Probe(t.Context()) },
		"artifact read":  func() error { _, err := c.GetArtifact(t.Context(), "artifact", 0, 16); return err },
		"artifact write": func() error { _, err := c.CreateArtifact(t.Context(), "text/plain", []byte("fixture")); return err },
		"sse":            func() error { _, err := c.StreamEvents(t.Context(), "session", ""); return err },
	} {
		if err := request(); !errors.Is(err, ErrDisabled) {
			t.Errorf("%s = %v, want disabled", name, err)
		}
	}
	m.SetMode(true, false)
	if _, err := c.Health(old); !errors.Is(err, ErrDisabled) {
		t.Fatalf("old generation re-entered transport: %v", err)
	}
	close(finish)
	if err := <-mutationDone; err != nil || calls.Load() != 2 {
		t.Fatalf("admitted mutation = %v, transports = %d", err, calls.Load())
	}
	if err := m.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.SetMode(false, false)
	m.SetMode(true, false)
	if _, err := c.Bind(t.Context()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("toggle reopened a stopped manager: %v", err)
	}
}

func TestManagerManualConnectsWithoutExecutable(t *testing.T) {
	sock, cleanup := startUnixTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/health":
			_, _ = io.WriteString(w, `{"status":"ok","api_version":"v2","version":"2.0.0"}`)
		case "/v2/capabilities":
			_, _ = io.WriteString(w, `{"api_version":"v2"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer cleanup()
	dir, _, _ := fakeDolgoraeEnvironment(t)
	if err := os.Remove(filepath.Join(dir, "dolgorae")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOLGORAE_SOCKET", sock)
	m := NewManager(ManagerConfig{Executable: filepath.Join(dir, "missing")})
	defer m.Stop(context.Background())
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := m.Ready(t.Context()); err != nil {
		t.Fatalf("manual provider with verified socket = %v", err)
	}
}

func TestManagerDoesNotSpawnFromRelativePATH(t *testing.T) {
	dir, socket, marker := fakeDolgoraeEnvironment(t)
	t.Chdir(dir)
	t.Setenv("PATH", ".")
	// Exercise the absolute-path check even when Go permits relative discovery.
	t.Setenv("GODEBUG", "execerrdot=0")
	m := NewManager(ManagerConfig{SocketPath: socket, HomeDir: dir, AutoStart: true})
	m.mu.Lock()
	m.running = true
	initialize := m.initializerLocked(t.Context())
	m.mu.Unlock()
	initialize()
	m.wg.Wait()
	defer m.Stop(context.Background())
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("relative PATH spawned Dolgorae: %v", err)
	}
}

func TestManagerSerializesSendStartWithDisable(t *testing.T) {
	m := NewManager(ManagerConfig{SocketPath: filepath.Join(t.TempDir(), "fixture.sock")})
	defer m.Stop(context.Background())
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	sent, held := make(chan struct{}), make(chan struct{})
	reply, release := make(chan struct{}), make(chan struct{})
	unblockReply, unblockSend := sync.OnceFunc(func() { close(reply) }), sync.OnceFunc(func() { close(release) })
	defer unblockReply()
	defer unblockSend()
	var requests atomic.Int32
	transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			req, err := http.ReadRequest(bufio.NewReader(server))
			if err != nil {
				return
			}
			requests.Add(1)
			_, _ = io.Copy(io.Discard, req.Body)
			_ = req.Body.Close()
			if req.URL.Path == "/v2/sessions/live/turns" {
				close(sent)
				<-reply
			}
			const body = `{"turn_id":"accepted"}`
			_, _ = fmt.Fprintf(server, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body)
		}()
		return client, nil
	}}
	m.guardTransport(transport)
	m.Client().httpClient.Transport = transport

	await := func(ch <-chan struct{}, message string) {
		t.Helper()
		select {
		case <-ch:
		case <-ctx.Done():
			t.Fatal(message)
		}
	}
	accepted := make(chan error, 1)
	go func() {
		turn, err := m.Client().SubmitTurn(ctx, "live", SubmitTurnRequest{Text: "live"})
		if err == nil && turn.TurnID != "accepted" {
			err = errors.New("lost accepted turn")
		}
		accepted <- err
	}()
	await(sent, "first mutation did not reach the transport")
	beforeSend := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) {
		close(held)
		<-release
	}})
	rejected := make(chan error, 1)
	go func() {
		_, err := m.Client().SubmitTurn(beforeSend, "held", SubmitTurnRequest{Text: "held"})
		rejected <- err
	}()
	await(held, "second mutation did not reach the pre-write boundary")
	m.SetMode(false, false)
	unblockSend()
	unblockReply()
	select {
	case err := <-rejected:
		if !errors.Is(err, ErrDisabled) {
			t.Fatalf("held mutation after disable = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("held mutation did not return")
	}
	select {
	case err := <-accepted:
		if err != nil {
			t.Fatalf("already-sent mutation = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("already-sent mutation did not finish")
	}
	if requests.Load() != 1 {
		t.Fatalf("server received %d mutations, want 1", requests.Load())
	}
}
