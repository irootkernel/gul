// demo-host runs the checked Gul bundle beside a pinned test-owned K1 daemon.
// Its control channel is a private parent/child pipe.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/host"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"github.com/rootkernel/gul/test/acceptance/checks"
)

const remoteName = "gul-init01.fixture.ts.net"

type serveProof struct {
	endpoint string
	port     int
}

func (p serveProof) Inspect(context.Context) (host.ServeEvidence, error) {
	_, port, err := net.SplitHostPort(p.endpoint)
	if err != nil {
		return host.ServeEvidence{}, err
	}
	status := fmt.Sprintf(`{"TCP":{%q:{"HTTPS":true}},"Web":{%q:{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:%d"}}}}}`, port, p.endpoint, p.port)
	return host.ServeEvidence{Status: []byte(status), Complete: true, NodeAddresses: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}, nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "INIT-01 demo host: %v\n", err)
		os.Exit(1)
	}
}

func run() (result error) {
	root := flag.String("root", "", "private INIT-01 scratch directory")
	port := flag.Int("port", 0, "Gul loopback port")
	pid := flag.Int("k1-pid", 0, "test-owned K1 daemon PID")
	attach := flag.Bool("attach-shipped", false, "read the shipped host attachment from scratch")
	flag.Parse()
	if err := validateRoot(*root); err != nil {
		return err
	}
	if *attach {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		view, err := host.Attach(ctx, filepath.Join(*root, "shipped-data"))
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(view)
	}
	if *port < 1 || *port > 65535 || *pid < 1 {
		return errors.New("isolated ports and K1 PID are required")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	workspaceRoot := filepath.Join(*root, "workspace-link")
	k1Home := filepath.Join(*root, "d")
	socket := filepath.Join(k1Home, "k1.sock")
	k1 := dolgoraev2.NewClient(socket)
	defer k1.CloseIdleConnections()
	health, err := k1.Health(ctx)
	if err != nil || health.Status != "ok" || health.Version != "0.2.0" || health.APIVersion != "v2" || health.PID != *pid {
		return errors.New("isolated K1 health did not match the approved version/API/PID")
	}

	var answerMu sync.Mutex
	answers := make(map[string]int)
	relayPath := filepath.Join(*root, "relay.sock")
	dialer := &net.Dialer{}
	k1Transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", socket)
	}}
	defer k1Transport.CloseIdleConnections()
	relay, err := serveUnix(relayPath, &httputil.ReverseProxy{Transport: k1Transport, Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(&url.URL{Scheme: "http", Host: "localhost"})
		if r.In.Method == http.MethodPost && strings.HasSuffix(r.In.URL.Path, "/answer") {
			answerMu.Lock()
			answers[r.In.URL.Path]++
			answerMu.Unlock()
		}
	}})
	if err != nil {
		return err
	}
	defer relay.Close()

	tools, err := newTools(*root)
	if err != nil {
		return err
	}
	defer tools.stopSorage()
	var redirectHits atomic.Int64
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer redirect.Close()
	tools.redirect.Store(redirect.URL + "/off-endpoint")

	remoteListener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer remoteListener.Close()
	remotePort := remoteListener.Addr().(*net.TCPAddr).Port
	endpoint := net.JoinHostPort(remoteName, strconv.Itoa(remotePort))
	data := filepath.Join(*root, "gul")
	record := config.Record{Schema: config.Schema, Revision: 1, Port: *port, TailnetHost: endpoint,
		WorkspaceRoots: []string{workspaceRoot}, SetupComplete: true}
	var elapsed atomic.Int64
	start := time.Now().UTC().Truncate(time.Second)
	var store *storage.Store
	h := host.New(host.Config{DataDirectory: data, Port: *port, TailnetHost: endpoint,
		LogDirectory:   filepath.Join(*root, "logs"),
		ServeInspector: serveProof{endpoint: endpoint, port: *port},
		DolgoraeSocket: relayPath, ProviderHome: k1Home, WorkspaceRoots: record.WorkspaceRoots,
		SettingsInitial: &record, SettingsEffective: record,
		SessionClock:    func() time.Time { return start.Add(time.Duration(elapsed.Load())) },
		CockpitServices: map[domain.ToolID]host.CockpitService{domain.ToolSorage: tools.binding},

		Features: func(_ *app.Core, s *storage.Store) api.FeatureHandlers {
			store = s
			return api.FeatureHandlers{}
		},
	})
	if err := h.Start(ctx); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		result = errors.Join(result, h.Stop(ctx))
	}()
	view, err := host.Attach(ctx, data)
	if err != nil {
		return err
	}
	grant, err := h.Boundary.Accounts.GrantLocalSetup(ctx)
	if err != nil {
		return err
	}
	subject, err := h.Boundary.Accounts.FirstRunSetup(ctx, grant, []byte("isolated cockpit platform password"))
	if err != nil {
		return err
	}

	leaf, err := x509.ParseCertificate(view.CertificateDER)
	if err != nil {
		return err
	}
	trust := x509.NewCertPool()
	trust.AddCert(leaf)
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: trust}}
	defer transport.CloseIdleConnections()
	origin, err := url.Parse(view.Origin)
	if err != nil {
		return err
	}
	proxy := httptest.NewUnstartedServer(&httputil.ReverseProxy{Transport: transport, Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(origin)
		r.Out.Host = r.In.Host
		r.SetXForwarded()
	}})
	proxy.Listener.Close()
	proxy.Listener = remoteListener
	proxy.StartTLS()
	defer proxy.Close()

	workspaces := workspace.NewService(workspace.LocalInspector{}, store.Presentation(), nil, record.WorkspaceRoots)
	encode := json.NewEncoder(os.Stdout)
	if err := encode.Encode(map[string]any{"ok": true, "origin": h.Origin(), "remote": "https://" + endpoint,
		"desktop": view.DesktopCredential, "registrations": []any{tools.sorageRegistration(), tools.gaoriRegistration()}}); err != nil {
		return err
	}
	requests := make(chan []byte)
	go func() {
		defer close(requests)
		scan := bufio.NewScanner(os.Stdin)
		for scan.Scan() {
			select {
			case requests <- append([]byte(nil), scan.Bytes()...):
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case raw, ok := <-requests:
			if !ok {
				return nil
			}
			var req controlRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return err
			}
			if req.Action == "stop" {
				return nil
			}
			response := map[string]any{"ok": true}
			err = nil
			switch req.Action {
			case "sorage":
				err = tools.setSorage(req.State)
				h.InvalidateCockpitRegistration(domain.ToolSorage)
			case "gaori":
				err = tools.setGaori(req.State)
				if req.State == "healthy" || req.State == "incompatible" {
					h.InvalidateCockpitRegistration(domain.ToolGaori)
				}
			case "clock":
				elapsed.Add(int64(time.Duration(req.Milliseconds) * time.Millisecond))
			case "resync":
				tools.snapshot.Store(sorageData("sorage-after-resync", ""))
				err = tools.publish("event: reset\n\n")
			case "snapshot":
				tools.snapshot.Store(sorageData(req.Title, req.Handle))
				h.InvalidateCockpitRegistration(domain.ToolSorage)
			case "event":
				err = tools.publish(fmt.Sprintf("id: %s\ndata: %s\n\n", req.ID, sorageData(req.Title, req.Handle)))
			case "marker":
				err = tools.marker(req.Title)
			case "anchors":
				response["refs"], err = workspaces.DiscoverAnchors(ctx, subject, req.Workspace)
			case "counters":
				response["gaoriReads"] = tools.count(".reads")
				response["gaoriHandshakes"] = tools.count(".handshakes")
				response["adminState"] = tools.admin.Load()
				response["redirectHits"] = redirectHits.Load()
				tools.mu.Lock()
				response["traffic"] = append([]toolCall(nil), tools.calls...)
				tools.mu.Unlock()
				answerMu.Lock()
				response["answers"] = answers[req.Path]
				answerMu.Unlock()
			default:
				err = errors.New("unrecognized control request")
			}
			if err != nil {
				response = map[string]any{"ok": false, "error": err.Error()}
			}
			if err := encode.Encode(response); err != nil {
				return err
			}
		}
	}
}

type controlRequest struct {
	Action, State, Title, ID, Workspace, Path, Handle string
	Milliseconds                                      int
}

func validateRoot(root string) error {
	physical, err := filepath.EvalSymlinks(root)
	tmp, tmpErr := filepath.EvalSymlinks("/tmp")
	info, statErr := os.Lstat(root)
	if err != nil || tmpErr != nil || statErr != nil || root != physical || filepath.Dir(root) != tmp || !info.IsDir() ||
		info.Mode().Perm() != 0o700 || !strings.HasPrefix(filepath.Base(root), "gul-init01-demo-") {
		return errors.New("demo-host requires private, physical INIT-01 scratch")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return errors.New("unexpected scratch owner")
	}
	return nil
}

func serveUnix(path string, handler http.Handler) (*http.Server, error) {
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		listener.Close()
		return nil, err
	}
	s := &http.Server{Handler: handler, ReadHeaderTimeout: 3 * time.Second}
	go func() { _ = s.Serve(listener) }()
	return s, nil
}

type toolCall struct {
	Path   string      `json:"path"`
	Method string      `json:"method"`
	Header http.Header `json:"headers"`
	Wire   string      `json:"wire"`
}

type demoTools struct {
	root, socket, gaori string
	binding             host.CockpitService
	sorage              *http.Server
	handler             http.Handler
	events              chan string
	snapshot            atomic.Value
	redirect            atomic.Value
	incompatible        atomic.Bool
	mu                  sync.Mutex
	calls               []toolCall
	admin               atomic.Int64
}

func newTools(root string) (*demoTools, error) {
	s := &demoTools{root: filepath.Join(root, "sorage"), socket: filepath.Join(root, "i1.sock"), gaori: filepath.Join(root, "gaori"), events: make(chan string, 16)}
	if err := os.Mkdir(s.root, 0o700); err != nil {
		return nil, err
	}
	s.snapshot.Store(sorageData("sorage-initial", ""))
	const base = "/api/v1"
	const schema = string(contracts.ProfileSorage)
	const contractKind = "openapi-3.1"
	stream := contracts.EventSource{Mode: "sse", Scope: "tool", Path: base + "/events", ResyncEvent: "reset"}
	localStream := contracts.EventSource{Mode: "sse", Scope: "tool", Path: base + "/local-events", ResyncEvent: "reset"}
	policies := make(map[string]router.Policy)
	index := contracts.ManifestContract{Tool: domain.ToolSorage, Base: base, Kind: contractKind}
	var operations []contracts.Operation
	paths := make(map[string]map[string]any)
	for _, op := range []struct{ id, route, method, class string }{
		{"handoff.get", "snapshot", "GET", "read"}, {"memo.get", "local-snapshot", "GET", "read"}, {"handoff.artifact", "failure", "GET", "read"}, {"project.get", "redirect", "GET", "read"}, {"memo.list", "provider-read", "GET", "read"},
		{"handoff.pin", "action", "POST", "action"}, {"handoff.deletion_approve", "delete", "DELETE", "destructive"}, {"runtime.reload", "admin", "POST", "admin_config"},
	} {
		path := base + "/" + op.route
		entry := contracts.Operation{ID: op.id, Method: op.method, Path: path, Class: op.class, Remote: new(true), Idempotency: "none", Body: "none", Response: "json",
			RequestHeaders: []string{"Cookie", "Authorization", "X-Gul-CSRF", "X-Gul-Carrier", "Aquarium-Origin", "Aquarium-Principal-Ref", "X-Extension"}}
		if op.route == "provider-read" {
			entry.Cost = "provider"
		}
		operations = append(operations, entry)
		paths[path] = map[string]any{strings.ToLower(op.method): map[string]string{"operationId": op.id}}
		index.Operations = append(index.Operations, contracts.ContractOperation{Method: op.method, Path: path, OperationID: op.id})
		policies[op.id] = router.Policy{RemoteClass: op.class, ResponseSchemas: []string{schema}}
	}
	policies["memo.get"] = router.Policy{ResponseSchemas: []string{schema}}
	contract, err := json.Marshal(map[string]any{"openapi": "3.1.0", "paths": paths})
	if err != nil {
		return nil, err
	}
	manifest, err := json.Marshal(contracts.Manifest{Schema: "aquarium.operation-manifest/v1", Tool: domain.ToolSorage, API: base, Operations: operations,
		Errors: []contracts.ErrorEntry{{Code: "NOT_FOUND", HTTPStatus: new(http.StatusNotFound), ActionClass: contracts.ActionTargetMissing, Retryable: new(false)}}})
	if err != nil {
		return nil, err
	}
	pin := contracts.APIPin{Tool: domain.ToolSorage, Base: base, ContractKind: contractKind, Envelope: schema, ContractDigest: contracts.RawDigest(contract),
		ManifestDigest: contracts.RawDigest(manifest)}
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, index)
	if err != nil {
		return nil, err
	}
	reg := domain.ToolRegistration{ID: domain.ToolSorage, Enabled: true, Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: s.root},
		Pin: domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}}
	s.binding = host.CockpitService{PrincipalService: host.PrincipalService{Registration: serviceclient.Registration{
		Tool: reg, Endpoint: serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: s.socket}, APIPin: pin,
		ContractFiles:    contracts.ContractFiles{Format: contracts.ContractSingle, Entrypoint: "api.json", Files: []contracts.ContractFile{{Path: "api.json", Bytes: contract}}},
		ManifestContract: index, ManifestContractPin: indexPin}}, Policies: policies, Events: map[contracts.EventSource]host.CockpitEvent{
		stream: {DataKey: "sorage.public", SnapshotOperation: "handoff.get", Remote: true, PathReadID: "handoff.get",
			PathPolicy: router.Policy{RemoteClass: "read", ResponseSchemas: []string{schema}}},
		localStream: {DataKey: "sorage.local", SnapshotOperation: "memo.get", PathReadID: "memo.get", PathPolicy: router.Policy{ResponseSchemas: []string{schema}}},
	}}
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 16<<10))
		s.mu.Lock()
		s.calls = append(s.calls, toolCall{Path: r.URL.Path, Method: r.Method, Header: r.Header.Clone(), Wire: r.URL.RequestURI() + "\n" + string(body)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			digest := pin.ContractDigest
			if s.incompatible.Load() {
				digest = contracts.RawDigest([]byte("incompatible fixture"))
			}
			_ = json.NewEncoder(w).Encode(contracts.Describe{Schema: "aquarium.describe/v1", Tool: domain.ToolSorage,
				ToolVersion: "v1.0.0", InstanceID: "fixture-sorage", Manifest: "/aquarium/v1/operations",
				API: []contracts.API{{Base: base, Contract: contractKind, Digest: digest, Envelope: schema}}, Events: []contracts.EventSource{stream, localStream}})
		case "/aquarium/v1/operations":
			_, _ = w.Write(manifest)
		case base + "/snapshot":
			_, _ = io.WriteString(w, s.snapshot.Load().(string))
		case base + "/local-snapshot":
			_, _ = io.WriteString(w, sorageData("local-only-snapshot", ""))
		case base + "/events", base + "/local-events":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			flusher.Flush()
			if r.URL.Path == base+"/local-events" {
				_, _ = fmt.Fprintf(w, "id: local\ndata: %s\n\n", sorageData("local-only-event", ""))
				flusher.Flush()
				<-r.Context().Done()
				return
			}
			for {
				select {
				case <-r.Context().Done():
					return
				case event := <-s.events:
					_, _ = io.WriteString(w, event)
					flusher.Flush()
				}
			}
		case base + "/admin":
			s.admin.Add(1)
			_, _ = io.WriteString(w, `{"ok":true,"data":{"applied":[],"restartRequired":[]},"meta":{"requestId":"fixture"}}`)
		case base + "/failure":
			w.WriteHeader(404)
			_, _ = fmt.Fprintf(w, `{"ok":false,"error":{"code":"NOT_FOUND","message":"native-private-canary","details":{"path":%q},"recovery":"native-private-canary"}}`, s.socket)
		case base + "/redirect":
			w.Header().Set("Location", s.redirect.Load().(string))
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			_, _ = io.WriteString(w, `{"ok":true,"data":{"handoffId":"h1","reviewState":"awaiting_recipient","rowVersion":1,"pinned":true},"meta":{"requestId":"fixture"}}`)
		}
	})
	if err := s.setGaori("healthy"); err != nil {
		return nil, err
	}
	if err := s.marker("gaori-initial"); err != nil {
		return nil, err
	}
	if err := s.setSorage("healthy"); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *demoTools) publish(event string) error {
	select {
	case s.events <- event:
		return nil
	default:
		return errors.New("Sorage event buffer full")
	}
}

func sorageData(title, handle string) string {
	if handle == "" {
		return fmt.Sprintf(`{"ok":true,"data":{"title":%q},"meta":{"requestId":"fixture"}}`, title)
	}
	return fmt.Sprintf(`{"ok":true,"data":{"title":%q,"handle":%q},"meta":{"requestId":"fixture"}}`, title, handle)
}

func (s *demoTools) stopSorage() error {
	if s.sorage == nil {
		return nil
	}
	err := s.sorage.Close()
	s.sorage = nil
	return err
}

func (s *demoTools) setSorage(state string) error {
	switch state {
	case "stopped":
		return s.stopSorage()
	case "unknown-schema":
		s.snapshot.Store(`{"schema":"sorage.envelope/v999","ok":true,"data":{"title":"unknown-schema-partial"}}`)
		return nil
	case "healthy", "incompatible":
		if err := s.stopSorage(); err != nil {
			return err
		}
		s.incompatible.Store(state == "incompatible")
		s.snapshot.Store(sorageData("sorage-initial", ""))
		var err error
		s.sorage, err = serveUnix(s.socket, s.handler)
		return err
	default:
		return errors.New("invalid Sorage fixture state")
	}
}

func (s *demoTools) sorageRegistration() map[string]any {
	reg := s.binding.Registration.Tool
	return map[string]any{"toolId": "sorage", "enabled": true, "remote": true,
		"locator": map[string]string{"kind": "root", "path": reg.Locator.Path},
		"pin":     map[string]string{"kind": "digest", "value": reg.Pin.Value}}
}

func (s *demoTools) gaoriRegistration() map[string]any {
	return map[string]any{"toolId": "gaori", "enabled": true, "remote": false,
		"locator": map[string]string{"kind": "binary", "path": s.gaori},
		"pin":     map[string]string{"kind": "schema-range", "min": "1", "max": "2"},
		"cli":     map[string]any{"targetMode": "flag", "targetFlag": "--repo", "deadlineMillis": 8000}}
}

func (s *demoTools) setGaori(state string) error {
	switch state {
	case "removed":
		return os.Remove(s.gaori)
	case "release":
		return os.Remove(s.gaori + ".busy")
	case "busy":
		return os.WriteFile(s.gaori+".busy", nil, 0o600)
	case "target":
		return os.WriteFile(s.gaori+".target", nil, 0o600)
	case "healthy", "incompatible":
		if err := os.Remove(s.gaori + ".target"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		handshake := checks.Handshake()
		if state == "incompatible" {
			handshake.ReadSchemas[6].Schema = "gaori.runs-list/v999"
		}
		handshake.Errors = append(handshake.Errors, contracts.ErrorEntry{Code: "checkout_incompatible", ExitCode: new(5), ActionClass: contracts.ActionTargetIncompatible, Retryable: new(false)})
		wire, err := json.Marshal(handshake)
		if err != nil {
			return err
		}
		const script = `#!/bin/sh
if [ "$*" = "version --json" ]; then
    printf 'h\n' >> "$0.handshakes"
    printf '%s\n' 'HANDSHAKE'
    exit 0
fi
[ "$1 $2" = "runs list" ] || exit 91
shift 2
if [ "$1 $2 $3 $4 $5" = "--limit 50 --include-running --scope all" ]; then
    shift 5
elif [ "$1" = "--include-running" ]; then
    shift
fi
[ "$#" -eq 3 ] && [ "$1 $2" = "--json --repo" ] && [ -d "$3" ] || exit 91
printf '%s\n' "$3" >> "$0.reads"
while [ -f "$0.busy" ]; do /bin/sleep 0.02; done
if [ -f "$0.target" ]; then
    printf '%s\n' '{"schema":"gaori.error/v1","tool_version":"v0.2.0","error":{"code":"checkout_incompatible","retryable":false}}'
    exit 5
fi
/bin/cat "$0.output"
`
		if err := os.WriteFile(s.gaori+".new", []byte(strings.Replace(script, "HANDSHAKE", string(wire), 1)), 0o700); err != nil {
			return err
		}
		return os.Rename(s.gaori+".new", s.gaori)
	default:
		return errors.New("invalid Gaori fixture state")
	}
}

func (s *demoTools) marker(title string) error {
	_, schema := contracts.GaoriReadBinding("runs list")
	raw := fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":%q},"data":{"runs":[{"command_id":%q}],"skipped_runs":0},"page":{"next_cursor":null}}`, schema, checks.Version, title, title)
	return os.WriteFile(s.gaori+".output", []byte(raw), 0o600)
}

func (s *demoTools) count(suffix string) int {
	raw, _ := os.ReadFile(s.gaori + suffix)
	return strings.Count(string(raw), "\n")
}
