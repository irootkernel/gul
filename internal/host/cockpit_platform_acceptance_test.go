package host

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	configstore "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
	"github.com/rootkernel/gul/test/acceptance/checks"
	"github.com/rootkernel/gul/test/acceptance/v2/mockdolgorae"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	platformPassword = "isolated cockpit platform password"
	platformRemote   = "https://gul.tail123.ts.net"
	platformInvoke   = "/gul.v2.Cockpit/Invoke"
	platformWatch    = "/gul.v2.Cockpit/Watch"
	platformFocus    = "/gul.v2.Cockpit/Focus"
	platformPrivate  = "native-private-canary"
	platformHandle   = "fixture-principal-handle"
)

func TestCockpitPlatformAcceptance(t *testing.T) {
	t.Run("Registration", platformRegistration)
	t.Run("Absence", platformAbsence)
	t.Run("Incompatibility", platformIncompatibility)
	t.Run("Routing", platformRouting)
	t.Run("StepUp", platformStepUp)
	t.Run("AdminConfig", platformAdminConfig)
	t.Run("CLI", platformCLI)
	t.Run("FanIn", platformFanIn)
	t.Run("WorkspaceAnchors", platformWorkspaceAnchors)
	t.Run("RemotePrivacy", platformRemotePrivacy)
	t.Run("EventPrivacy", platformEventPrivacy)
	t.Run("BusyAndUnavailable", platformBusy)
}

type advancingClock struct {
	offset atomic.Int64
}

func (c *advancingClock) Now() time.Time {
	return time.Now().Add(time.Duration(c.offset.Load()))
}

func (c *advancingClock) Advance(d time.Duration) {
	c.offset.Add(int64(d))
}

type platformFixture struct {
	host           *Host
	local          platformBrowser
	desktop        platformBrowser
	remote         platformBrowser
	dolgorae       *mockdolgorae.Mock
	dolgoraeServer *http.Server
	sorage         *platformSorage
	gaori          platformGaori
	subject        string
	root           string
	sessionAge     atomic.Int64
	clock          *platformClock
	boundaryClock  *advancingClock
}

type platformBrowser struct {
	client        *http.Client
	base          string
	origin        string
	desktop       string
	session       auth.Credentials
	boundaryClock *advancingClock
	mutationAfter *time.Time // fallback only for external shipped-binary tests without BoundaryClock
}

func newPlatform(t *testing.T) *platformFixture {
	t.Helper()
	return platformWithProvider(t, config(t), platformSockets(t), "")
}

func platformSockets(t *testing.T) string {
	t.Helper()
	sockets, err := os.MkdirTemp("/tmp", "gul-cockpit-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	sockets, err = filepath.EvalSymlinks(sockets)
	if err != nil {
		t.Fatal(err)
	}
	return sockets
}

func platformFixtureGit(t *testing.T, root, home string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/usr/bin/git", append([]string{"-C", root, "-c", "core.hooksPath=/dev/null",
		"-c", "user.name=Gul fixture", "-c", "user.email=fixture@gul.invalid"}, args...)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git fixture %v: %v: %s", args, err, out)
	}
}

func platformWithProvider(t *testing.T, c Config, sockets, liveSocket string) *platformFixture {
	t.Helper()
	return platformConfigured(t, c, sockets, liveSocket, nil)
}

func platformConfigured(t *testing.T, c Config, sockets, liveSocket string, configure func(*Config)) *platformFixture {
	t.Helper()
	f := &platformFixture{root: filepath.Dir(c.DataDirectory), clock: newPlatformClock(), boundaryClock: &advancingClock{}}
	workspaceRoot := filepath.Join(f.root, "Workspace")
	platformMkdir(t, workspaceRoot)
	platformMkdir(t, filepath.Join(workspaceRoot, "Other"))
	platformFixtureGit(t, workspaceRoot, f.root, "init", "-q")
	platformFixtureGit(t, filepath.Join(workspaceRoot, "Other"), f.root, "init", "-q")
	c.DolgoraeExecutable = ""
	c.DolgoraeSocket = liveSocket
	if liveSocket == "" {
		c.DolgoraeSocket = filepath.Join(sockets, "d.sock")
		f.dolgorae = mockdolgorae.New(workspaceRoot)
		f.dolgoraeServer = platformServeUnix(t, c.DolgoraeSocket, f.dolgorae.Handler())
	}
	f.sorage = newPlatformSorage(t, filepath.Join(sockets, "s.sock"), filepath.Join(sockets, "sorage"), workspaceRoot)
	f.gaori = newPlatformGaori(t, filepath.Join(f.root, "gaori"))

	c.TailnetHost = "gul.tail123.ts.net:443"
	c.ServeInspector = &fixtureServe{status: serveSnapshot(c.Port, false), source: true}
	workspaceAlias := filepath.Join(f.root, "workspace-link")
	if err := os.Symlink(workspaceRoot, workspaceAlias); err != nil {
		t.Fatal(err)
	}
	c.WorkspaceRoots = []string{workspaceAlias}
	c.LogDirectory = filepath.Join(f.root, "logs")
	c.SettingsEffective = configstore.Record{Schema: configstore.Schema, Revision: 1, Port: c.Port, TailnetHost: c.TailnetHost,
		DolgoraeSocket: c.DolgoraeSocket, WorkspaceRoots: c.WorkspaceRoots, SetupComplete: true}
	c.SettingsInitial = &c.SettingsEffective
	c.CockpitServices = map[domain.ToolID]CockpitService{domain.ToolSorage: f.sorage.binding}
	c.CockpitClock = f.clock

	start := time.Now().UTC().Truncate(time.Second)
	c.SessionClock = func() time.Time { return start.Add(time.Duration(f.sessionAge.Load())) }
	c.BoundaryClock = f.boundaryClock.Now
	if configure != nil {
		configure(&c)
	}
	f.host = started(t, c)
	grant, err := f.host.Boundary.Accounts.GrantLocalSetup(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.subject, err = f.host.Boundary.Accounts.FirstRunSetup(t.Context(), grant, []byte(platformPassword))
	if err != nil {
		t.Fatal(err)
	}
	issue := func() auth.Credentials {
		session, err := f.host.Boundary.Sessions.Issue(t.Context(), f.subject)
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	direct := client(t, f.host)
	origin := f.host.Origin()
	f.local = platformBrowser{base: origin, origin: origin, client: direct, session: issue(), boundaryClock: f.boundaryClock}
	f.desktop = f.local
	if liveSocket == "" {
		f.desktop.desktop = f.host.Boundary.GrantNativeDesktop()
	} else {
		view, err := Attach(t.Context(), c.DataDirectory)
		if err != nil {
			t.Fatal(err)
		}
		f.desktop.desktop = view.DesktopCredential
	}
	backend, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewTLSServer(&httputil.ReverseProxy{
		Transport: direct.Transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(backend)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
		},
	})
	t.Cleanup(proxy.Close)
	f.remote = platformBrowser{base: proxy.URL, origin: platformRemote, client: proxy.Client(), session: issue(), boundaryClock: f.boundaryClock}
	return f
}

func platformMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func platformServeUnix(t *testing.T, path string, handler http.Handler) *http.Server {
	t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	server := &http.Server{Handler: handler}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		_ = server.Close()
		<-done
	})
	return server
}

func (b platformBrowser) post(ctx context.Context, t *testing.T, path string, value any, headers http.Header) (*http.Response, error) {
	t.Helper()
	var raw []byte
	var err error
	if message, ok := value.(proto.Message); ok {
		raw, err = protojson.Marshal(message)
	} else {
		raw, err = json.Marshal(value)
	}
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.base+path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = strings.TrimPrefix(b.origin, "https://")
	req.Header.Set("Origin", b.origin)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set(api.BrowserHeader, "1")
	browserFetchMetadata(req.Header)
	req.Header.Set(api.CSRFHeader, b.session.CSRF)
	req.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: b.session.Token})
	if b.desktop != "" {
		req.Header.Set(api.DesktopHeader, b.desktop)
	}
	for name, values := range headers {
		req.Header[name] = values
	}
	return b.client.Do(req)
}

func (b platformBrowser) request(t *testing.T, path string, value any, status int, headers http.Header) []byte {
	t.Helper()
	switch path {
	case platformInvoke, rpc.SettingsServiceSaveToolProcedure, rpc.WorkspaceServiceRegisterProcedure,
		rpc.SessionServiceCreateSessionProcedure, rpc.SessionServiceSaveDraftProcedure, rpc.SessionServiceSubmitProcedure,
		rpc.OperatorServiceResolveInteractionProcedure, rpc.OperatorServiceCloseProcedure:
		// Advance the injectable BrowserBoundary clock past the 2/s mutation
		// budget without real wall-clock sleeps. External shipped-binary tests
		// without BoundaryClock fall back to real-time pacing.
		if b.boundaryClock != nil {
			defer b.boundaryClock.Advance(600 * time.Millisecond)
		} else if b.mutationAfter != nil {
			if delay := time.Until(*b.mutationAfter); delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-timer.C:
				case <-t.Context().Done():
					t.Fatal(t.Context().Err())
				}
			}
			defer func() { *b.mutationAfter = time.Now().Add(600 * time.Millisecond) }()
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	resp, err := b.post(ctx, t, path, value, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s status=%d want=%d read=%v", path, resp.StatusCode, status, err)
	}
	return body
}

func (b platformBrowser) rpc(t *testing.T, path string, in, out proto.Message) {
	t.Helper()
	body := b.request(t, path, in, http.StatusOK, nil)
	if err := protojson.Unmarshal(body, out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func (b platformBrowser) list(t *testing.T, tool, workspace string) *pb.ListToolsResponse {
	t.Helper()
	in := &pb.ListToolsRequest{}
	if tool != "" {
		in.ToolId = &tool
	}
	if workspace != "" {
		in.WorkspaceId = &workspace
	}
	out := new(pb.ListToolsResponse)
	b.rpc(t, rpc.SettingsServiceListToolsProcedure, in, out)
	return out
}

func (b platformBrowser) save(t *testing.T, reg *pb.ToolRegistration) *pb.ListToolsResponse {
	t.Helper()
	list := b.list(t, "", "")
	out := new(pb.ListToolsResponse)
	b.rpc(t, rpc.SettingsServiceSaveToolProcedure, &pb.SaveToolRequest{ExpectedRevision: list.Revision, Registration: reg}, out)
	return out
}

func platformRow(t *testing.T, list *pb.ListToolsResponse, id domain.ToolID, health domain.ToolHealth) *pb.ToolRow {
	t.Helper()
	for _, row := range list.Tools {
		if row.ToolId == string(id) {
			if row.Health != string(health) {
				t.Fatalf("%s health=%s want=%s", id, row.Health, health)
			}
			return row
		}
	}
	t.Fatalf("missing %s row", id)
	return nil
}

func (f *platformFixture) register(t *testing.T, relative string) string {
	t.Helper()
	roots := new(pb.ListWorkspaceRootsResponse)
	f.desktop.rpc(t, rpc.WorkspaceServiceListRootsProcedure, &pb.WorkspaceServiceListRootsRequest{}, roots)
	if len(roots.Roots) != 1 {
		t.Fatalf("expected one approved Workspace root, got %v", roots.Roots)
	}
	out := new(pb.WorkspaceResponse)
	f.desktop.rpc(t, rpc.WorkspaceServiceRegisterProcedure, &pb.WorkspaceServiceRegisterRequest{
		RootId: roots.Roots[0].RootId, RelativePath: relative,
	}, out)
	if out.GetWorkspace().GetWorkspaceId() == "" {
		t.Fatal("Workspace registration returned no ID")
	}
	return out.Workspace.WorkspaceId
}

func (b platformBrowser) invoke(t *testing.T, in router.Request, status int) []byte {
	t.Helper()
	return b.request(t, platformInvoke, in, status, nil)
}

func (b platformBrowser) stepUp(t *testing.T) {
	t.Helper()
	b.rpc(t, rpc.AuthServiceStepUpProcedure, &pb.StepUpRequest{Password: []byte(platformPassword)}, new(pb.StepUpResponse))
}

type platformToolCall struct {
	path   string
	method string
	header http.Header
	wire   string
}

type platformSorage struct {
	handler      http.Handler
	binding      CockpitService
	server       *http.Server
	socket       string
	incompatible atomic.Bool
	adminChanges atomic.Int32
	snapshot     atomic.Value
	events       chan string
	opened       chan struct{}
	mu           sync.Mutex
	calls        []platformToolCall
	redirect     string
}

func newPlatformSorage(t *testing.T, socket, root, workspaceRoot string) *platformSorage {
	t.Helper()
	platformMkdir(t, root)
	s := &platformSorage{socket: socket, events: make(chan string, 16), opened: make(chan struct{}, 16)}
	s.snapshot.Store(platformSorageData("sorage-initial", ""))
	const base = "/api/v1"
	const contractKind = "openapi-3.1"
	schema := string(contracts.ProfileSorage)
	stream := contracts.EventSource{Mode: "sse", Scope: "tool", Path: base + "/events", ResyncEvent: "reset"}
	localStream := contracts.EventSource{Mode: "sse", Scope: "tool", Path: base + "/local-events", ResyncEvent: "reset"}
	policies := map[string]router.Policy{}
	var operations []contracts.Operation
	index := contracts.ManifestContract{Tool: domain.ToolSorage, Base: base, Kind: contractKind}
	paths := map[string]map[string]any{}
	for _, op := range []struct{ id, route, method, class string }{
		{"handoff.get", "snapshot", "GET", "read"}, {"memo.get", "local-snapshot", "GET", "read"},
		{"handoff.pin", "action", "POST", "action"}, {"handoff.deletion_approve", "delete", "DELETE", "destructive"}, {"runtime.reload", "admin", "POST", "admin_config"},
		{"project.get", "redirect", "GET", "read"}, {"handoff.artifact", "failure", "GET", "read"}, {"memo.list", "provider-read", "GET", "read"},
	} {
		path := base + "/" + op.route
		operations = append(operations, contracts.Operation{ID: op.id, Method: op.method, Path: path, Class: op.class,
			Remote: new(true), Idempotency: "none", Body: "none", Response: "json",
			RequestHeaders: []string{"Cookie", "Authorization", "X-Gul-CSRF", "Aquarium-Principal-Ref", "Aquarium-Origin", "X-Gul-Carrier", "X-Extension"}})
		if op.route == "provider-read" {
			operations[len(operations)-1].Cost = "provider"
		}
		paths[path] = map[string]any{strings.ToLower(op.method): map[string]string{"operationId": op.id}}
		index.Operations = append(index.Operations, contracts.ContractOperation{Method: op.method, Path: path, OperationID: op.id})
		policies[op.id] = router.Policy{RemoteClass: op.class, ResponseSchemas: []string{schema}}
	}
	// The provider manifest permits both routes. Gul's reviewed scope only permits the public feed.
	policies["memo.get"] = router.Policy{ResponseSchemas: []string{schema}}
	// Both fixture feeds describe the one workspace this fake serves.
	workspaceScope := func(_ context.Context, target clirunner.Target, _ router.Arguments) bool {
		return target.WorkspaceID == "" || target.Root == workspaceRoot
	}
	for _, id := range []string{"handoff.get", "memo.get"} {
		policy := policies[id]
		policy.Scope = workspaceScope
		policies[id] = policy
	}
	contract, err := json.Marshal(map[string]any{"openapi": "3.1.0", "paths": paths})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(contracts.Manifest{Schema: "aquarium.operation-manifest/v1", Tool: domain.ToolSorage, API: base,
		Operations: operations, Errors: []contracts.ErrorEntry{{
			Code: "NOT_FOUND", HTTPStatus: new(http.StatusNotFound), ActionClass: contracts.ActionTargetMissing, Retryable: new(false),
		}}})
	if err != nil {
		t.Fatal(err)
	}
	pin := contracts.APIPin{Tool: domain.ToolSorage, Base: base, ContractKind: contractKind, Envelope: schema,
		ContractDigest: contracts.RawDigest(contract), ManifestDigest: contracts.RawDigest(manifest)}
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, index)
	if err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolSorage, Enabled: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}}
	s.binding = CockpitService{
		PrincipalService: PrincipalService{Registration: serviceclient.Registration{
			Tool: reg, Endpoint: serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: socket}, APIPin: pin,
			ContractFiles: contracts.ContractFiles{Format: contracts.ContractSingle, Entrypoint: "api.json",
				Files: []contracts.ContractFile{{Path: "api.json", Bytes: contract}}},
			ManifestContract: index, ManifestContractPin: indexPin,
		}}, Policies: policies,
		Events: map[contracts.EventSource]CockpitEvent{
			stream: {DataKey: "sorage.public", SnapshotOperation: "handoff.get", Remote: true, PathReadID: "handoff.get",
				PathPolicy: router.Policy{RemoteClass: "read", ResponseSchemas: []string{schema}, Scope: workspaceScope}},
			localStream: {DataKey: "sorage.local", SnapshotOperation: "memo.get", PathReadID: "memo.get",
				PathPolicy: router.Policy{ResponseSchemas: []string{schema}, Scope: workspaceScope}},
		},
	}
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, platformToolCall{path: r.URL.Path, method: r.Method, header: r.Header.Clone(),
			wire: r.URL.RequestURI() + "\n" + string(body)})
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case toolDescribe:
			digest := pin.ContractDigest
			if s.incompatible.Load() {
				digest = contracts.RawDigest([]byte("incompatible contract"))
			}
			_ = json.NewEncoder(w).Encode(contracts.Describe{Schema: "aquarium.describe/v1", Tool: domain.ToolSorage,
				ToolVersion: "v1.0.0", InstanceID: "fixture-sorage", Manifest: toolManifest,
				API:    []contracts.API{{Base: base, Contract: contractKind, Digest: digest, Envelope: schema}},
				Events: []contracts.EventSource{stream, localStream}})
		case toolManifest:
			_, _ = w.Write(manifest)
		case base + "/snapshot":
			_, _ = io.WriteString(w, s.snapshot.Load().(string))
		case base + "/local-snapshot":
			_, _ = io.WriteString(w, platformSorageData("local-only-snapshot", ""))
		case base + "/events", base + "/local-events":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			flusher.Flush()
			if r.URL.Path == base+"/local-events" {
				_, _ = fmt.Fprintf(w, "id: local-1\ndata: %s\n\n", platformSorageData("local-only-event", ""))
				flusher.Flush()
				<-r.Context().Done()
				return
			}
			select {
			case s.opened <- struct{}{}:
			case <-r.Context().Done():
				return
			}
			for {
				select {
				case frame := <-s.events:
					_, _ = io.WriteString(w, frame)
					flusher.Flush()
				case <-r.Context().Done():
					return
				}
			}
		case base + "/failure":
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"ok":false,"error":{"code":"NOT_FOUND","message":%q,"details":{"path":%q},"recovery":%q}}`,
				platformPrivate, socket, platformPrivate)
		case base + "/admin":
			s.adminChanges.Add(1)
			_, _ = io.WriteString(w, `{"ok":true,"data":{"applied":[],"restartRequired":[]},"meta":{"requestId":"fixture"}}`)
		case base + "/redirect":
			s.mu.Lock()
			location := s.redirect
			s.mu.Unlock()
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			_, _ = io.WriteString(w, `{"ok":true,"data":{"handoffId":"h1","reviewState":"awaiting_recipient","rowVersion":1,"pinned":true},"meta":{"requestId":"fixture"}}`)
		}
	})
	if socket != "" {
		s.server = platformServeUnix(t, socket, s.handler)
	}
	return s
}

func platformSorageData(title, handle string) string {
	if handle == "" {
		return fmt.Sprintf(`{"ok":true,"data":{"title":%q},"meta":{"requestId":"fixture"}}`, title)
	}
	return fmt.Sprintf(`{"ok":true,"data":{"title":%q,"handle":%q},"meta":{"requestId":"fixture"}}`, title, handle)
}

func (s *platformSorage) registration(remote bool) *pb.ToolRegistration {
	reg := s.binding.Registration.Tool
	return &pb.ToolRegistration{ToolId: string(reg.ID), Enabled: true, Remote: remote,
		Locator: &pb.ToolLocator{Kind: reg.Locator.Kind, Path: reg.Locator.Path},
		Pin:     &pb.ToolIdentityPin{Kind: reg.Pin.Kind, Value: reg.Pin.Value}}
}

func (s *platformSorage) received(path string) []platformToolCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []platformToolCall
	for _, call := range s.calls {
		if path == "" || call.path == path {
			result = append(result, call)
		}
	}
	return result
}

func (s *platformSorage) restart(t *testing.T, incompatible bool) {
	t.Helper()
	if err := s.server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.socket); err != nil {
		t.Fatal(err)
	}
	s.incompatible.Store(incompatible)
	s.server = platformServeUnix(t, s.socket, s.server.Handler)
}

func (s *platformSorage) stopWithSocket(t *testing.T) {
	t.Helper()
	if err := s.server.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(s.socket)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatal("listener stop did not retain the stale UDS file")
	}
}

type platformGaori struct {
	binary string
}

func newPlatformGaori(t *testing.T, binary string) platformGaori {
	t.Helper()
	g := platformGaori{binary: binary}
	g.install(t, false)
	g.output(t, "gaori-initial")
	return g
}

func (g platformGaori) write(t *testing.T, suffix, value string) {
	t.Helper()
	if err := os.WriteFile(g.binary+suffix, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (g platformGaori) remove(t *testing.T, suffix string) {
	t.Helper()
	if err := os.Remove(g.binary + suffix); err != nil {
		t.Fatal(err)
	}
}

func (g platformGaori) output(t *testing.T, label string) {
	t.Helper()
	_, schema := contracts.GaoriReadBinding("runs list")
	g.write(t, ".output", fmt.Sprintf(`{"schema":%q,"tool_version":%q,"source":{"revision":%q},"data":{"runs":[{"command_id":%q}],"skipped_runs":0},"page":{"next_cursor":null}}`, schema, checks.Version, label, label))
}

func platformFrameTitle(frame fanin.Frame) any {
	if frame.Tool == domain.ToolGaori {
		if rows, ok := frame.Data["runs"].([]any); ok && len(rows) > 0 {
			return rows[0].(map[string]any)["command_id"]
		}
	}
	return frame.Data["title"]
}

func (g platformGaori) install(t *testing.T, incompatible bool) {
	t.Helper()
	handshake := checks.Handshake()
	if incompatible {
		handshake.ReadSchemas[6].Schema = "gaori.runs-list/v999"
	}
	// A synthetic additive code exercises checkout-level health isolation.
	handshake.Errors = append(handshake.Errors, contracts.ErrorEntry{
		Code: "checkout_incompatible", ExitCode: new(5), ActionClass: contracts.ActionTargetIncompatible, Retryable: new(false),
	})
	wire, err := json.Marshal(handshake)
	if err != nil {
		t.Fatal(err)
	}
	const script = `#!/bin/sh
if [ "$1" = version ]; then
    [ "$*" = "version --json" ] && [ "$PWD" = / ] || exit 90
    printf 'h\n' >> "$0.handshakes"
    printf '%s\n' '` + "HANDSHAKE_PLACEHOLDER" + `'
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
printf 'r\n' >> "$0.reads"
if [ -f "$0.timeout" ]; then
    if [ -x "$0.timeout-probe" ]; then
        exec "$0.timeout-probe" "$0"
    fi
    trap 'printf "%s\n" term > "$0.term"' TERM
    printf '%s\n' "$$" > "$0.pid"
    while :; do /bin/sleep 0.05; done
fi
while [ -f "$0.busy" ]; do /bin/sleep 0.02; done
if [ -f "$0.error" ]; then
    /bin/cat "$0.error"
    IFS= read -r code < "$0.exit"
    case "$code" in
        3) /bin/rm -f "$0.error";;
    esac
    exit "$code"
fi
/bin/cat "$0.output"
`
	body := strings.Replace(script, "HANDSHAKE_PLACEHOLDER", string(wire), 1)
	newBinary := g.binary + ".new"
	if err := os.WriteFile(newBinary, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(newBinary, g.binary); err != nil {
		t.Fatal(err)
	}
}

func (g platformGaori) registration(remote bool) *pb.ToolRegistration {
	return &pb.ToolRegistration{ToolId: "gaori", Enabled: true, Remote: remote,
		Locator: &pb.ToolLocator{Kind: "binary", Path: g.binary}, Pin: &pb.ToolIdentityPin{Kind: "schema-range", Min: "1", Max: "2"},
		Cli: &pb.ToolCliDeclaration{TargetMode: "flag", TargetFlag: "--repo",
			DeadlineMillis: 1200}}
}

func (g platformGaori) count(t *testing.T, suffix string) int {
	t.Helper()
	data, err := os.ReadFile(g.binary + suffix)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Count(data, []byte("\n"))
}

func platformRegistration(t *testing.T) {
	platformRegistrationWith(t, newPlatform(t))
}

func platformRegistrationWith(t *testing.T, f *platformFixture) {
	workspaceID := f.register(t, ".")
	other := f.register(t, "Other")
	initial := f.desktop.list(t, "", "")
	platformRow(t, initial, domain.ToolDolgorae, domain.ToolCompatible)
	sorage := f.sorage.registration(false)
	sorage.WorkspaceIds = []string{workspaceID}
	f.desktop.save(t, sorage)
	gaori := f.gaori.registration(false)
	list := f.desktop.save(t, gaori)
	if !list.Desktop || list.Revision != initial.Revision+2 ||
		!proto.Equal(platformRow(t, list, domain.ToolSorage, domain.ToolCompatible).Registration, sorage) ||
		!proto.Equal(platformRow(t, list, domain.ToolGaori, domain.ToolCompatible).Registration, gaori) {
		t.Fatal("desktop registry did not return the saved pins and locators")
	}
	if f.gaori.count(t, ".reads") != 0 || len(f.sorage.received(toolDescribe)) == 0 {
		t.Fatal("registry health should verify identity without reading area data")
	}
	if rows := f.desktop.list(t, "sorage", other).Tools; len(rows) != 0 {
		t.Fatal("a Workspace outside the registration scope received tool metadata")
	}
	if rows := f.desktop.list(t, "sorage", workspaceID).Tools; len(rows) != 1 {
		t.Fatal("scoped registry did not select exactly the requested tool")
	}
	for _, tool := range []string{"", "Gaori", "unknown"} {
		f.desktop.request(t, rpc.SettingsServiceListToolsProcedure, &pb.ListToolsRequest{ToolId: &tool}, 400, nil)
	}
	for _, id := range []string{"", "detached-workspace"} {
		f.desktop.request(t, rpc.SettingsServiceListToolsProcedure, &pb.ListToolsRequest{WorkspaceId: &id}, 400, nil)
	}
	f.host.InvalidateCockpitRegistration(domain.ToolSorage)
	f.host.InvalidateCockpitRegistration(domain.ToolGaori)
	discovery, handshakes := len(f.sorage.received(toolDescribe)), f.gaori.count(t, ".handshakes")
	remote := f.remote.list(t, "", "")
	if remote.Desktop || remote.Revision != 0 || len(remote.Tools) != 1 || remote.Tools[0].Registration != nil ||
		len(f.remote.list(t, "sorage", workspaceID).Tools) != 0 || len(f.remote.list(t, "gaori", "").Tools) != 0 {
		t.Fatal("remote list exposed a private tool or editing metadata")
	}
	if len(f.sorage.received(toolDescribe)) != discovery || f.gaori.count(t, ".handshakes") != handshakes {
		t.Fatal("remote list verified a tool before its exposure check")
	}
	f.remote.request(t, rpc.SettingsServiceSaveToolProcedure, &pb.SaveToolRequest{ExpectedRevision: list.Revision, Registration: sorage}, 403,
		http.Header{api.DesktopHeader: {f.desktop.desktop}})
	if f.desktop.list(t, "", "").Revision != list.Revision {
		t.Fatal("remote save advanced the registry revision")
	}
}

func platformAbsence(t *testing.T) {
	f := newPlatform(t)
	platformDolgoraeLifecycle(t, f, platformAbsenceWith(t, f))
}

func platformDolgoraeLifecycle(t *testing.T, f *platformFixture, workspaceID string) {
	t.Helper()
	id := f.createDolgorae(t, workspaceID)
	draft := new(pb.GetDraftResponse)
	f.local.rpc(t, rpc.SessionServiceGetDraftProcedure, &pb.GetDraftRequest{SessionId: id}, draft)
	saved := new(pb.SaveDraftResponse)
	f.local.rpc(t, rpc.SessionServiceSaveDraftProcedure, &pb.SaveDraftRequest{SessionId: id, ExpectedRevision: draft.Revision,
		Content: "Please check the workspace"}, saved)
	if saved.Conflict || saved.Content != "Please check the workspace" {
		t.Fatal("Dolgorae draft did not persist")
	}
	submitted := new(pb.SubmitResponse)
	f.local.rpc(t, rpc.SessionServiceSubmitProcedure, &pb.SubmitRequest{
		SessionId: id, ConsumedDraftRevision: saved.Revision, ClientAttemptId: "fixture-submit",
	}, submitted)
	if submitted.GetAttempt().GetStatus() != pb.AttemptStatus_ATTEMPT_STATUS_ACCEPTED {
		t.Fatal("Dolgorae prompt was not accepted")
	}
	answer := f.approval(t, id, "command_approval")
	f.local.rpc(t, rpc.OperatorServiceResolveInteractionProcedure, answer, new(pb.ResolveInteractionResponse))
	if err := f.dolgorae.CompleteTurn(id, "Workspace checked"); err != nil {
		t.Fatal(err)
	}
	out := new(pb.RunActionResponse)
	f.local.rpc(t, rpc.OperatorServiceCloseProcedure, &pb.CloseRequest{SessionId: id, Confirmed: true, ClientRequestId: "fixture-close"}, out)
	if out.Status != pb.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED {
		t.Fatal("Dolgorae close was not confirmed")
	}
	history := new(pb.ListConversationResponse)
	f.local.rpc(t, rpc.ConversationServiceListConversationProcedure, &pb.ListConversationRequest{SessionId: id, Limit: 20}, history)
	for _, text := range []string{"Please check the workspace", "Workspace checked"} {
		if !slices.ContainsFunc(history.Items, func(item *pb.ConversationItem) bool { return strings.Contains(item.Text, text) }) {
			t.Fatalf("closed Dolgorae session lost %q from history", text)
		}
	}
	_, stats := f.dolgorae.Stats()
	for _, key := range []string{"starts", "submits", "resolves", "closes"} {
		if stats[key] != 1 {
			t.Fatalf("native Dolgorae lifecycle calls %+v", stats)
		}
	}
}

func platformAbsenceWith(t *testing.T, f *platformFixture) string {
	workspaceID := f.register(t, ".")
	f.desktop.save(t, f.sorage.registration(false))
	f.desktop.save(t, f.gaori.registration(false))
	platformRow(t, f.desktop.list(t, "sorage", workspaceID), domain.ToolSorage, domain.ToolCompatible)
	f.sorage.stopWithSocket(t)
	platformRow(t, f.desktop.list(t, "sorage", workspaceID), domain.ToolSorage, domain.ToolUnavailable)
	entry := f.host.cockpitTools.registered[domain.ToolSorage]
	entry.mu.Lock()
	cached := entry.service
	entry.mu.Unlock()
	if cached != nil {
		t.Fatal("stopped service remained cached")
	}
	platformRow(t, f.desktop.list(t, "gaori", workspaceID), domain.ToolGaori, domain.ToolCompatible)
	f.gaori.remove(t, "")
	after := f.desktop.list(t, "", workspaceID)
	platformRow(t, after, domain.ToolGaori, domain.ToolUnavailable)
	platformRow(t, after, domain.ToolDolgorae, domain.ToolCompatible)

	return workspaceID
}

func (f *platformFixture) createDolgorae(t *testing.T, workspace string) string {
	t.Helper()
	out := new(pb.CreateSessionResponse)
	f.local.rpc(t, rpc.SessionServiceCreateSessionProcedure, &pb.CreateSessionRequest{
		WorkspaceId: workspace, Name: "Cockpit acceptance", Mode: pb.SessionMode_SESSION_MODE_CAN_EDIT,
		Driver: "codex-app", Model: "gpt-5.4", Effort: "medium", ApprovalPolicy: "interactive", ClientAttemptId: "fixture-create",
	}, out)
	if id := out.GetSession().GetSessionId(); id != "" {
		return id
	}
	t.Fatal("Dolgorae session was not created")
	return ""
}

func (f *platformFixture) approval(t *testing.T, session, kind string) *pb.ResolveInteractionRequest {
	t.Helper()
	if err := f.dolgorae.InjectCard(session, kind); err != nil {
		t.Fatal(err)
	}
	out := new(pb.ListInteractionsResponse)
	f.local.rpc(t, rpc.OperatorServiceListInteractionsProcedure, &pb.ListInteractionsRequest{SessionId: session}, out)
	for _, card := range slices.Backward(out.Cards) {
		if card.State != pb.InteractionState_INTERACTION_STATE_PENDING {
			continue
		}
		if card.ContainsProtectedInput != (kind == "protected") {
			t.Fatal("protected approval policy fixture mismatch")
		}
		return &pb.ResolveInteractionRequest{SessionId: session, InteractionId: card.InteractionId, ClientAttemptId: card.InteractionId + "-answer",
			RunRevision: card.RunRevision, ThreadGeneration: card.ThreadGeneration, InteractionRevision: card.InteractionRevision,
			TurnRef: card.TurnRef, Decision: pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE}
	}
	t.Fatal("Dolgorae published no pending approval")
	return nil
}

func platformIncompatibility(t *testing.T) {
	platformIncompatibilityWith(t, newPlatform(t))
}

func platformIncompatibilityWith(t *testing.T, f *platformFixture) {
	first, second := f.register(t, "."), f.register(t, "Other")
	f.desktop.save(t, f.sorage.registration(true))
	f.desktop.save(t, f.gaori.registration(false))
	f.sorage.restart(t, true)
	f.gaori.install(t, true)
	bad := f.desktop.list(t, "", "")
	platformRow(t, bad, domain.ToolSorage, domain.ToolIncompatible)
	platformRow(t, bad, domain.ToolGaori, domain.ToolIncompatible)
	f.sorage.stopWithSocket(t)
	platformRow(t, f.desktop.list(t, "sorage", ""), domain.ToolSorage, domain.ToolUnavailable)
	entry := f.host.cockpitTools.registered[domain.ToolSorage]
	entry.mu.Lock()
	cachedErr := entry.err
	entry.mu.Unlock()
	if cachedErr != nil {
		t.Fatal("stopped service retained its cached incompatibility")
	}

	f.sorage.restart(t, false)
	f.gaori.install(t, false)
	f.gaori.write(t, ".error", `{"schema":"gaori.error/v1","tool_version":"v0.2.0","error":{"code":"checkout_incompatible","retryable":false}}`)
	f.gaori.write(t, ".exit", "5\n")
	read := router.Request{Tool: domain.ToolGaori, Operation: "runs list", Workspace: first}
	body := f.local.invoke(t, read, 502)
	platformStaticError(t, body, "checkout_incompatible", contracts.ActionTargetIncompatible)
	platformRow(t, f.desktop.list(t, "gaori", first), domain.ToolGaori, domain.ToolTargetIncompatible)
	platformRow(t, f.desktop.list(t, "gaori", second), domain.ToolGaori, domain.ToolCompatible)
	platformRow(t, f.desktop.list(t, "gaori", ""), domain.ToolGaori, domain.ToolCompatible)
	f.gaori.remove(t, ".error")
	f.local.invoke(t, read, 200)
	platformRow(t, f.desktop.list(t, "gaori", first), domain.ToolGaori, domain.ToolCompatible)

	f.sorage.snapshot.Store(`{"schema":"sorage.envelope/v999","ok":true,"data":{"title":"unknown-schema-partial"}}`)
	body = f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Workspace: first}, 409)
	platformStaticError(t, body, "incompatible", contracts.ActionIncompatible)
	if bytes.Contains(body, []byte("unknown-schema-partial")) {
		t.Fatal("unknown service schema yielded partial data")
	}
	platformRow(t, f.desktop.list(t, "sorage", ""), domain.ToolSorage, domain.ToolIncompatible)
	platformRow(t, f.remote.list(t, "sorage", second), domain.ToolSorage, domain.ToolIncompatible)
	f.sorage.snapshot.Store(platformSorageData("compatible-again", ""))
	platformRow(t, f.desktop.list(t, "sorage", ""), domain.ToolSorage, domain.ToolIncompatible)
	f.host.InvalidateCockpitRegistration(domain.ToolSorage)
	platformRow(t, f.desktop.list(t, "sorage", ""), domain.ToolSorage, domain.ToolCompatible)
}

func platformRouting(t *testing.T) {
	platformRoutingWith(t, newPlatform(t))
}

func platformRoutingWith(t *testing.T, f *platformFixture) {
	f.desktop.save(t, f.sorage.registration(true))
	for _, op := range []struct{ id, route, method, want string }{
		{"handoff.get", "snapshot", "GET", `"title"`},
		{"handoff.pin", "action", "POST", `"handoffId"`},
	} {
		body := f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: op.id}, 200)
		if !bytes.Contains(body, []byte(op.want)) {
			t.Fatal("permitted operation lacked its pinned remote projection")
		}
		calls := f.sorage.received("/api/v1/" + op.route)
		if len(calls) != 1 || calls[0].method != op.method {
			t.Fatalf("allowlisted %s dispatch mismatch", op.id)
		}
		headers := calls[0].header
		for name, want := range map[string]string{
			"Aquarium-Origin": "remote", "Aquarium-Shell-Origin": platformRemote, "Aquarium-Principal-Ref": f.remote.session.Session.PrincipalRef,
			"Aquarium-Auth-Strength": "session", "Aquarium-Actor": "user", "Aquarium-Actor-Via": "gul", "Aquarium-Client": "gul/0.2.0",
		} {
			if headers.Get(name) != want {
				t.Fatalf("%s has unexpected I2 context on %s", op.id, name)
			}
		}
		if headers.Get("Aquarium-Request-Id") == "" || headers.Get("Aquarium-Step-Up-At") != "" ||
			headers.Get("Aquarium-Passive-Read") != "" {
			t.Fatal("foreground I2 request identity or authority mismatch")
		}
	}
	for _, pair := range [][2]string{{"memo.get", "local-snapshot"}, {"memo.list", "provider-read"}} {
		f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: pair[0]}, 403)
		if len(f.sorage.received("/api/v1/"+pair[1])) != 0 {
			t.Fatalf("%s escaped Gul's first-release remote scope", pair[0])
		}
	}
}

func platformStepUp(t *testing.T) {
	f := newPlatform(t)
	f.desktop.save(t, f.sorage.registration(true))
	id := f.createDolgorae(t, f.register(t, "."))
	approval := f.approval(t, id, "protected")
	destroy := router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_approve", Confirmed: true}

	check := func(allowed bool) {
		t.Helper()
		status, delta := 403, 0
		if allowed {
			status, delta = 200, 1
		}
		_, before := f.dolgorae.Stats()
		deletes := len(f.sorage.received("/api/v1/delete"))
		f.remote.invoke(t, destroy, status)
		f.remote.request(t, rpc.OperatorServiceResolveInteractionProcedure, approval, status, nil)
		_, after := f.dolgorae.Stats()
		if len(f.sorage.received("/api/v1/delete")) != deletes+delta || after["resolves"] != before["resolves"]+delta {
			t.Fatal("step-up did not gate provider dispatch")
		}
	}
	check(false)
	f.remote.stepUp(t)
	f.sessionAge.Store(int64(auth.StepUpLifetime - time.Millisecond))
	check(true)
	call := f.sorage.received("/api/v1/delete")[0]
	if call.header.Get("Aquarium-Auth-Strength") != "step-up" || call.header.Get("Aquarium-Step-Up-At") == "" {
		t.Fatal("valid elevated request did not carry I2 step-up context")
	}
	approval = f.approval(t, id, "protected")
	f.sessionAge.Store(int64(auth.StepUpLifetime))
	check(false)
	f.local.rpc(t, rpc.OperatorServiceResolveInteractionProcedure, approval, new(pb.ResolveInteractionResponse))
	if _, stats := f.dolgorae.Stats(); stats["resolves"] != 2 {
		t.Fatal("existing Mac-local approval policy changed")
	}
}

func platformAdminConfig(t *testing.T) {
	platformAdminConfigWith(t, newPlatform(t))
}

func platformAdminConfigWith(t *testing.T, f *platformFixture) {
	f.desktop.save(t, f.sorage.registration(true))
	input := router.Request{Tool: domain.ToolSorage, Operation: "runtime.reload", Confirmed: true}
	f.local.list(t, "sorage", "")
	f.remote.stepUp(t)
	f.remote.invoke(t, input, 403)
	f.local.invoke(t, input, 403)
	f.local.stepUp(t)
	input.Confirmed = false
	f.local.invoke(t, input, 403)
	if len(f.sorage.received("/api/v1/admin")) != 0 || f.sorage.adminChanges.Load() != 0 {
		t.Fatal("unsolicited or unauthorized admin call reached the fake tool")
	}
	input.Confirmed = true
	f.local.invoke(t, input, 200)
	if calls := f.sorage.received("/api/v1/admin"); len(calls) != 1 || f.sorage.adminChanges.Load() != 1 ||
		calls[0].header.Get("Aquarium-Origin") != "local" || calls[0].header.Get("Aquarium-Auth-Strength") != "step-up" {
		t.Fatal("Mac-local admin must execute only after step-up and confirmation")
	}
}

func platformStaticError(t *testing.T, raw []byte, code string, class contracts.ActionClass) {
	t.Helper()
	want, err := json.Marshal(contracts.RemoteError{Code: code, Class: class})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(raw), want) {
		t.Fatalf("expected static error %s, got %s", want, raw)
	}
}

func platformCLI(t *testing.T) {
	platformCLIWith(t, newPlatform(t))
}

func platformCLIWith(t *testing.T, f *platformFixture) {
	workspaceID := f.register(t, ".")
	f.desktop.save(t, f.gaori.registration(false))
	watch := f.local.watch(t, workspaceID, "", 12*time.Second)
	watch.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolGaori && frame.Type == "snapshot" && platformFrameTitle(frame) == "gaori-initial"
	})
	input := router.Request{Tool: domain.ToolGaori, Operation: "runs list", Workspace: workspaceID}
	ctx, release, err := f.host.Boundary.Sessions.Bind(t.Context(), f.local.session.Token, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	target, err := f.host.cockpitTools.resolve(ctx, domain.ToolGaori, workspaceID, false)
	if err != nil {
		t.Fatal(err)
	}
	read := clirunner.Request{ReadID: "runs list", Target: target.Workspace, Purpose: clirunner.PurposeUserRequest}
	prior, err := target.CLI.Read(ctx, read, clirunner.Snapshot{})
	if err != nil || prior.Snapshot.FetchedAt.IsZero() || !bytes.Contains(prior.Snapshot.Data, []byte("gaori-initial")) {
		t.Fatalf("complete CLI snapshot missing: %v", err)
	}

	// A complete but unpaged document exceeds the 8 MiB production cap.
	f.gaori.write(t, ".output", `{"schema":"gaori.runs-list/v1","tool_version":"v0.2.0","source":{"revision":"r"},"data":{"title":"`+
		strings.Repeat("z", 8<<20)+`"}}`)
	overflow := f.local.invoke(t, input, 502)
	platformStaticError(t, overflow, "output_overflow", contracts.ActionOperatorRepair)
	retained, err := target.CLI.Read(ctx, read, prior.Snapshot)
	var typed *clirunner.OutputOverflow
	if !errors.As(err, &typed) || !bytes.Equal(retained.Snapshot.Data, prior.Snapshot.Data) ||
		!retained.Snapshot.FetchedAt.Equal(prior.Snapshot.FetchedAt) {
		t.Fatalf("overflow changed the previous complete snapshot or observed time: %v", err)
	}

	// The broker must keep the same complete observation after its own overflow.
	reads := f.gaori.count(t, ".reads")
	platformEventually(t, f.clock.hasTimer)
	f.clock.advance(10 * time.Second)
	platformEventually(t, func() bool { return f.gaori.count(t, ".reads") == reads+1 })
	platformEventually(t, func() bool { return f.clock.hasTimer() })
	retainedWatch := f.local.watch(t, workspaceID, "", 5*time.Second)
	cached := retainedWatch.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolGaori && frame.Type == "snapshot"
	})
	retainedWatch.close()
	if platformFrameTitle(cached) != "gaori-initial" || cached.Cursor != "" {
		t.Fatal("fan-in replaced its complete snapshot after output overflow")
	}
	watch.close()

	f.gaori.output(t, "after-retry")
	for _, test := range []struct {
		retry      bool
		wantReads  int
		wantStatus int
	}{{true, 2, 200}, {false, 1, 502}} {
		f.gaori.write(t, ".error", fmt.Sprintf(`{"schema":"gaori.error/v1","tool_version":"v0.2.0","error":{"code":"publish_in_progress","retryable":%t}}`, test.retry))
		f.gaori.write(t, ".exit", "3\n")
		before := f.gaori.count(t, ".reads")
		f.local.invoke(t, input, test.wantStatus)
		if got := f.gaori.count(t, ".reads") - before; got != test.wantReads {
			t.Fatalf("retryable=%t: ran %d commands, want %d", test.retry, got, test.wantReads)
		}
	}

	f.gaori.write(t, ".timeout", "enabled")
	// This individual request needs the production 3-second termination grace.
	slow := f.local
	copyClient := *slow.client
	copyClient.Timeout = 8 * time.Second
	slow.client = &copyClient
	started := time.Now()
	slow.invoke(t, input, 502)
	finished := time.Now()
	term, err := os.ReadFile(f.gaori.binary + ".term")
	graceBound := time.Duration(f.gaori.registration(false).Cli.DeadlineMillis)*time.Millisecond + 3*time.Second
	if err != nil || finished.Sub(started) < graceBound {
		t.Fatalf("CLI did not receive SIGTERM followed by the full grace period: %v", err)
	}
	if stamp := strings.TrimSpace(string(term)); stamp != "term" {
		nanos, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil || finished.Sub(time.Unix(0, nanos)) < 3*time.Second {
			t.Fatal("CLI exited less than three seconds after observing SIGTERM")
		}
	}
	rawPID, err := os.ReadFile(f.gaori.binary + ".pid")
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if err != nil || pid <= 0 || !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		t.Fatalf("fake CLI did not exit after its SIGTERM trap: %v", err)
	}
}

type platformClock struct {
	mu     sync.Mutex
	now    time.Time
	timers map[*platformTimer]time.Time
}

type platformTimer struct {
	clock *platformClock
	done  chan time.Time
}

func newPlatformClock() *platformClock {
	return &platformClock{now: time.Now(), timers: make(map[*platformTimer]time.Time)}
}

func (c *platformClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *platformClock) NewTimer(delay time.Duration) fanin.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &platformTimer{clock: c, done: make(chan time.Time, 1)}
	if delay <= 0 {
		timer.done <- c.now
	} else {
		c.timers[timer] = c.now.Add(delay)
	}
	return timer
}

func (t *platformTimer) Done() <-chan time.Time { return t.done }

func (t *platformTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	_, active := t.clock.timers[t]
	delete(t.clock.timers, t)
	return active
}

func (c *platformClock) advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
	for timer, deadline := range c.timers {
		if !deadline.After(c.now) {
			timer.done <- c.now
			delete(c.timers, timer)
		}
	}
}

func (c *platformClock) hasTimer() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers) != 0
}

func platformEventually(t *testing.T, condition func() bool) {
	t.Helper()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for !condition() {
		select {
		case <-tick.C:
		case <-timer.C:
			t.Fatal("fixture did not reach the expected state")
		}
	}
}

type platformStream struct {
	id     string
	decode *json.Decoder
	ctx    context.Context
	close  func()
	forbid []string
}

func (b platformBrowser) watch(t *testing.T, workspaceID, after string, timeout time.Duration) *platformStream {
	t.Helper()
	return b.openCockpitWatch(t, map[string]string{"workspace": workspaceID, "after": after, "focus": "focused"}, timeout)
}

func (b platformBrowser) openCockpitWatch(t *testing.T, input any, timeout time.Duration) *platformStream {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	// The stream owns its timeout; ordinary RPCs keep their separate budget.
	streamClient := *b.client
	streamClient.Timeout = 0
	b.client = &streamClient
	resp, err := b.post(ctx, t, platformWatch, input, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	stream := &platformStream{ctx: ctx, decode: json.NewDecoder(resp.Body), close: func() { cancel(); _ = resp.Body.Close() }}
	t.Cleanup(stream.close)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/x-ndjson" {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("Cockpit Watch HTTP %d: %s", resp.StatusCode, raw)
	}
	ready := stream.next(t)
	if ready.Type != "ready" || ready.Subscription == "" {
		t.Fatalf("Cockpit Watch did not establish a subscription: %+v", ready)
	}
	stream.id = ready.Subscription
	return stream
}

func (s *platformStream) next(t *testing.T) fanin.Frame {
	t.Helper()
	var raw json.RawMessage
	if err := s.decode.Decode(&raw); err != nil {
		t.Fatalf("Cockpit NDJSON frame: %v", err)
	}
	for _, forbidden := range s.forbid {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatal("Cockpit serialized filtered data")
		}
	}
	var frame fanin.Frame
	if err := json.Unmarshal(raw, &frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func (s *platformStream) until(t *testing.T, match func(fanin.Frame) bool) fanin.Frame {
	t.Helper()
	for {
		frame := s.next(t)
		if match(frame) {
			return frame
		}
	}
}

func (s *platformStream) assertQuiet(t *testing.T) {
	t.Helper()
	// Cancel the open connection after a bounded read. An early EOF does not
	// count as evidence that a live Watch filtered its frames.
	timer := time.AfterFunc(400*time.Millisecond, s.close)
	defer timer.Stop()
	var raw json.RawMessage
	if err := s.decode.Decode(&raw); err == nil || timer.Stop() || !errors.Is(s.ctx.Err(), context.Canceled) {
		t.Fatalf("expected an open, quiet remote Watch, got %s: %v", raw, err)
	}
}

func (b platformBrowser) focus(t *testing.T, stream *platformStream, focus fanin.Focus) {
	t.Helper()
	b.request(t, platformFocus, map[string]string{"subscription": stream.id, "focus": string(focus)}, 204, nil)
}

func platformFanIn(t *testing.T) {
	platformFanInWith(t, newPlatform(t), false)
}

func platformFanInWith(t *testing.T, f *platformFixture, checkResume bool) {
	workspaceID := f.register(t, ".")
	sorage := f.sorage.registration(true)
	sorage.WorkspaceIds = []string{workspaceID}
	f.desktop.save(t, sorage)
	f.gaori.install(t, false)
	gaori := f.gaori.registration(false)
	gaori.WorkspaceIds = []string{workspaceID}
	f.desktop.save(t, gaori)
	f.local.invoke(t, router.Request{Tool: domain.ToolGaori, Operation: "runs list", Workspace: "unattached"}, 403)
	if f.gaori.count(t, ".reads") != 0 {
		t.Fatal("Gaori read escaped Workspace admission")
	}
	stream := f.local.watch(t, workspaceID, "", 12*time.Second)
	seen := map[domain.ToolID]bool{}
	for !seen[domain.ToolSorage] || !seen[domain.ToolGaori] {
		frame := stream.next(t)
		for tool, title := range map[domain.ToolID]string{domain.ToolSorage: "sorage-initial", domain.ToolGaori: "gaori-initial"} {
			if frame.Tool == tool && frame.Type == "snapshot" && platformFrameTitle(frame) == title {
				seen[tool] = true
			}
		}
	}
	f.sorage.snapshot.Store(platformSorageData("sorage-after-resync", ""))
	f.sorage.events <- "event: reset\n\n"
	stream.until(t, func(frame fanin.Frame) bool { return frame.Type == "resync" && frame.Tool == domain.ToolSorage })
	stream.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "snapshot" && frame.Tool == domain.ToolSorage && frame.Data["title"] == "sorage-after-resync"
	})
	if len(f.sorage.received("/api/v1/snapshot")) != 2 || f.gaori.count(t, ".reads") != 1 {
		t.Fatal("Sorage resync should re-read only Sorage")
	}
	f.gaori.output(t, "gaori-after-marker")
	platformEventually(t, f.clock.hasTimer)
	f.clock.advance(10 * time.Second)
	stream.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolGaori && platformFrameTitle(frame) == "gaori-after-marker"
	})
	if f.gaori.count(t, ".reads") != 2 {
		t.Fatal("Gaori change marker did not cause exactly one read")
	}
	f.local.focus(t, stream, fanin.Hidden)
	platformEventually(t, func() bool { return !f.clock.hasTimer() })
	f.clock.advance(time.Hour)
	if f.clock.hasTimer() || f.gaori.count(t, ".reads") != 2 {
		t.Fatal("hidden view continued marker or area polling")
	}
	if !checkResume {
		return
	}
	f.gaori.output(t, "gaori-after-resume")
	f.local.focus(t, stream, fanin.Focused)
	platformEventually(t, f.clock.hasTimer)
	f.clock.advance(10 * time.Second)
	stream.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolGaori && platformFrameTitle(frame) == "gaori-after-resume"
	})
	if f.gaori.count(t, ".reads") != 3 {
		t.Fatal("visible view failed to resume Gaori reads exactly once")
	}
}

func platformWorkspaceAnchors(t *testing.T) {
	platformWorkspaceAnchorsWith(t, newPlatform(t), os.Getenv("GUL_REQUIRE_APFS_ANCHOR_TEST") == "1")
}

func platformWorkspaceAnchorsWith(t *testing.T, f *platformFixture, requireCaseInsensitive bool) {
	root := filepath.Join(f.root, "Workspace")
	main := filepath.Join(root, "Repository")
	platformMkdir(t, main)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", main, "-c", "core.hooksPath=/dev/null",
			"-c", "user.name=Gul fixture", "-c", "user.email=fixture@gul.invalid"}, args...)...)
		for _, env := range os.Environ() {
			name, _, _ := strings.Cut(env, "=")
			if !strings.HasPrefix(name, "GIT_") && name != "HOME" && name != "XDG_CONFIG_HOME" {
				cmd.Env = append(cmd.Env, env)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TEMPLATE_DIR="+f.root+"/empty-template",
			"HOME="+f.root, "XDG_CONFIG_HOME="+f.root)
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, raw)
		}
	}
	platformMkdir(t, filepath.Join(f.root, "empty-template"))
	run("init", "--quiet")
	run("commit", "--quiet", "--allow-empty", "-m", "Anchor fixture")
	expected := func(kind, path string) string { return fmt.Sprintf("aq:git:%s:%x", kind, sha256.Sum256([]byte(path))) }
	var worktrees []string
	for _, name := range []string{"First-Worktree", "Second-Worktree"} {
		run("worktree", "add", "--quiet", "--detach", filepath.Join(root, name))
		alias := strings.ToLower(name)
		candidate := filepath.Join(f.root, "workspace-link", alias)
		aliasInfo, err := os.Stat(candidate)
		if errors.Is(err, os.ErrNotExist) && !requireCaseInsensitive {
			t.Log("case-sensitive fixture volume; exercising the stored spelling")
			alias = name
		} else if err != nil {
			t.Fatalf("case-insensitive APFS fixture required: %v", err)
		} else if stored, err := os.Stat(filepath.Join(root, name)); err != nil || !os.SameFile(aliasInfo, stored) {
			t.Fatal("symlinked case alias resolved a different directory")
		}
		workspaceID := f.register(t, alias)
		got, err := f.host.cockpitTools.workspaces.DiscoverAnchors(t.Context(), f.subject, workspaceID)
		wantRepo, wantWorktree := expected("repo", filepath.Join(main, ".git")), expected("worktree", filepath.Join(root, name))
		if err != nil || string(got.Repo) != wantRepo || string(got.Worktree) != wantWorktree {
			t.Fatalf("registered Workspace anchors: %+v, want %s and %s: %v", got, wantRepo, wantWorktree, err)
		}
		worktrees = append(worktrees, string(got.Worktree))
	}
	if worktrees[0] == worktrees[1] {
		t.Fatal("linked worktrees received the same ref")
	}
}

func TestCockpitWorkspaceScopeWithDolgoraeStopped(t *testing.T) {
	f := newPlatform(t)
	id := f.register(t, ".")
	reg := f.sorage.registration(true)
	reg.WorkspaceIds = []string{id}
	f.desktop.save(t, reg)
	if err := f.dolgoraeServer.Close(); err != nil {
		t.Fatal(err)
	}
	workspaces := f.host.cockpitTools.workspaces
	if _, err := workspaces.Revalidate(t.Context(), f.subject, id); err != nil {
		t.Fatalf("Workspace revalidation after Dolgorae stopped: %v", err)
	}
	other := f.register(t, "Other")
	if other == id {
		t.Fatal("registration while Dolgorae was stopped reused a different Workspace ID")
	}
	if got, err := workspaces.Revalidate(t.Context(), f.subject, other); err != nil || filepath.Base(got.CanonicalRoot) != "Other" {
		t.Fatalf("new Workspace after Dolgorae stopped: %+v, %v", got, err)
	}

	in := router.Request{Tool: domain.ToolSorage, Operation: "handoff.get", Workspace: id}
	f.remote.invoke(t, in, http.StatusOK)
	stream := f.remote.watch(t, id, "", 10*time.Second)
	stream.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolSorage && frame.Type == "snapshot" && frame.Data["title"] == "sorage-initial"
	})
	f.sorage.events <- fmt.Sprintf("id: live\ndata: %s\n\n", platformSorageData("sorage-live", ""))
	stream.until(t, func(frame fanin.Frame) bool {
		return frame.Tool == domain.ToolSorage && frame.Type == "event" && frame.Data["title"] == "sorage-live"
	})

	root := filepath.Join(f.root, "Workspace")
	if err := os.Rename(root, root+".old"); err != nil {
		t.Fatal(err)
	}
	platformMkdir(t, root)
	if _, err := workspaces.VerifyLocalIdentity(t.Context(), f.subject, id); !errors.Is(err, workspace.ErrReattachRequired) {
		t.Fatalf("expected Workspace reattachment after directory replacement: %v", err)
	}
	f.sorage.events <- fmt.Sprintf("id: replaced\ndata: %s\n\n", platformSorageData("sorage-after-replacement", ""))
	stream.assertQuiet(t)
	body := f.remote.invoke(t, in, http.StatusForbidden)
	platformStaticError(t, body, "denied", contracts.ActionDenied)
	f.remote.request(t, platformWatch, map[string]string{"workspace": id}, http.StatusConflict, nil)
	if len(f.sorage.received("/api/v1/snapshot")) != 2 || len(f.sorage.received("/api/v1/events")) != 1 {
		t.Fatal("a replaced Workspace reached the upstream operation or event source")
	}
}

func TestCockpitWatchOmitsServiceReadsWithoutWorkspaceScope(t *testing.T) {
	f := newPlatform(t)
	id := f.register(t, ".")
	for decl, event := range f.sorage.binding.Events {
		if event.Remote {
			event.PathPolicy.Scope = nil
			f.sorage.binding.Events[decl] = event
		} else {
			policy := f.sorage.binding.Policies[event.SnapshotOperation]
			policy.Scope = nil
			f.sorage.binding.Policies[event.SnapshotOperation] = policy
		}
	}
	reg := f.sorage.registration(true)
	reg.WorkspaceIds = []string{id}
	f.desktop.save(t, reg)
	f.local.watch(t, id, "", 3*time.Second).assertQuiet(t)
	for _, path := range []string{"events", "local-events", "snapshot", "local-snapshot"} {
		if len(f.sorage.received("/api/v1/"+path)) != 0 {
			t.Fatalf("Watch contacted unscoped read or source %s", path)
		}
	}
}

func platformRemotePrivacy(t *testing.T) {
	platformRemotePrivacyWith(t, newPlatform(t))
}

func platformRemotePrivacyWith(t *testing.T, f *platformFixture) {
	f.desktop.save(t, f.sorage.registration(true))
	var redirected atomic.Int32
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(redirect.Close)
	f.sorage.mu.Lock()
	f.sorage.redirect = redirect.URL + "/off-endpoint"
	f.sorage.mu.Unlock()
	const credential = "fixture-outbound-credential"
	carrier := filepath.Join(f.root, "private-carrier")
	scope := router.Request{Tool: domain.ToolSorage, Operation: "handoff.artifact", Arguments: router.Arguments{Headers: map[string]string{
		"Aquarium-Principal-Ref": "forged-principal", "Aquarium-Origin": "local", "Authorization": "Bearer " + credential,
		"X-Gul-Carrier": carrier, "X-Extension": "permitted-extension",
	}}}
	response := f.remote.request(t, platformInvoke, scope, 404, nil)
	platformStaticError(t, response, "NOT_FOUND", contracts.ActionTargetMissing)
	reply := f.remote.invoke(t, router.Request{Tool: domain.ToolSorage, Operation: "project.get"}, 502)
	platformStaticError(t, reply, "tool_redirect", contracts.ActionOperatorRepair)
	if redirected.Load() != 0 {
		t.Fatal("tool redirected Gul to a different endpoint")
	}
	calls := f.sorage.received("/api/v1/failure")
	if len(calls) != 1 || calls[0].header.Get("Aquarium-Origin") != "remote" ||
		calls[0].header.Get("Aquarium-Principal-Ref") != f.remote.session.Session.PrincipalRef {
		t.Fatal("Tailscale Serve loopback request did not retain trusted remote I2 authority")
	}
	if calls[0].header.Get("X-Extension") != "permitted-extension" {
		t.Fatal("expected a permitted extension as a header-filter control")
	}
	for _, name := range []string{"Cookie", "Authorization", api.CSRFHeader, api.DesktopHeader, "X-Gul-Carrier", "X-Forwarded-For"} {
		if calls[0].header.Get(name) != "" {
			t.Fatalf("browser header %s reached the tool", name)
		}
	}
	var outputs []string
	outputs = append(outputs, string(response), string(reply))
	for _, call := range f.sorage.received("") {
		headers, _ := json.Marshal(call.header)
		outputs = append(outputs, call.wire, string(headers))
	}
	logs := filepath.Join(f.root, "logs")
	if err := filepath.WalkDir(logs, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		outputs = append(outputs, string(raw))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, output := range outputs {
		for _, secret := range []string{credential, carrier, platformPassword, platformPrivate, "forged-principal",
			f.remote.session.Token, f.remote.session.CSRF, f.desktop.desktop, f.sorage.socket, f.host.config.DolgoraeSocket, redirect.URL} {
			if strings.Contains(output, secret) {
				t.Fatal("private native or browser data escaped into tool traffic, remote output or logs")
			}
		}
	}
}

func platformEventPrivacy(t *testing.T) {
	platformEventPrivacyWith(t, newPlatform(t))
}

func platformEventPrivacyWith(t *testing.T, f *platformFixture) {
	f.desktop.save(t, f.sorage.registration(true))
	platformRow(t, f.desktop.list(t, "sorage", ""), domain.ToolSorage, domain.ToolCompatible)
	entry := f.host.cockpitTools.registered[domain.ToolSorage]
	entry.mu.Lock()
	generation := entry.service.BindingIdentity()
	entry.mu.Unlock()
	repo := f.host.store.Auth()
	target := f.sorage.binding.PrincipalService.target("fixture-sorage", generation)
	job, err := repo.BeginPrincipalOpen(t.Context(), f.remote.session.Session.PrincipalRef, target, auth.CleanupPrincipalEnd, time.Now(), time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.FinishPrincipalOpen(t.Context(), job, platformHandle); err != nil {
		t.Fatal(err)
	}
	f.sorage.snapshot.Store(platformSorageData("owner-only-snapshot", platformHandle))
	owner := f.remote.watch(t, "", "", 12*time.Second)
	owner.forbid = []string{"local-only", platformHandle}
	cursor := owner.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "snapshot" && frame.Data["title"] == "owner-only-snapshot"
	}).Cursor
	if cursor == "" {
		t.Fatal("owner snapshot did not establish a replay cursor")
	}
	stranger := f.remote
	stranger.session = f.local.session
	blocked := stranger.watch(t, "", "", 12*time.Second)
	blocked.forbid = []string{"local-only", platformHandle, "owner-only"}
	local := f.local.watch(t, "", "", 12*time.Second)
	local.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "snapshot" && frame.Data["title"] == "local-only-snapshot"
	})
	local.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "event" && frame.Data["title"] == "local-only-event"
	})
	publish := func(id, title, handle string) {
		f.sorage.events <- fmt.Sprintf("id: %s\ndata: %s\n\n", id, platformSorageData(title, handle))
	}
	publish("owner", "owner-only-event", platformHandle)
	publish("public", "public-event", "")
	owner.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "event" && frame.Data["title"] == "owner-only-event"
	})
	blocked.until(t, func(frame fanin.Frame) bool { return frame.Type == "event" && frame.Data["title"] == "public-event" })
	replay := stranger.watch(t, "", cursor, 8*time.Second)
	replay.forbid = blocked.forbid
	replay.until(t, func(frame fanin.Frame) bool { return frame.Type == "event" && frame.Data["title"] == "public-event" })
	replay.close()
	owner.close()

	f.sorage.snapshot.Store(platformSorageData("desktop-after-toggle", ""))
	f.desktop.save(t, f.sorage.registration(false))
	local.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "snapshot" && frame.Data["title"] == "desktop-after-toggle"
	})
	publish("after-toggle", "local-live-after-toggle", "")
	local.until(t, func(frame fanin.Frame) bool {
		return frame.Type == "event" && frame.Data["title"] == "local-live-after-toggle"
	})
	blocked.assertQuiet(t)

	before := len(f.sorage.received(toolDescribe))
	for _, after := range []string{cursor, ""} {
		private := stranger.watch(t, "", after, 3*time.Second)
		private.assertQuiet(t)
	}
	if len(f.sorage.received(toolDescribe)) != before {
		t.Fatal("remote Watch rediscovered a tool with exposure disabled")
	}
}

func platformBusy(t *testing.T) {
	platformBusyWith(t, newPlatform(t))
}

func platformBusyWith(t *testing.T, f *platformFixture) {
	workspaceID := f.register(t, ".")
	reg := f.gaori.registration(false)
	reg.Cli.DeadlineMillis = 8000
	f.desktop.save(t, reg)
	f.gaori.write(t, ".busy", "enabled")
	first := f.local.watch(t, workspaceID, "", 10*time.Second)
	platformEventually(t, func() bool { return f.gaori.count(t, ".reads") == 1 })
	second := f.local.watch(t, workspaceID, "", 10*time.Second)
	f.local.focus(t, first, fanin.Visible)
	f.local.focus(t, second, fanin.Focused)
	for range 2 {
		platformRow(t, f.desktop.list(t, "gaori", workspaceID), domain.ToolGaori, domain.ToolBusy)
	}
	if f.gaori.count(t, ".reads") != 1 || f.gaori.count(t, ".handshakes") != 1 {
		t.Fatal("Watch, Focus or registry health issued a duplicate read")
	}
	f.gaori.remove(t, ".busy")
	for _, stream := range []*platformStream{first, second} {
		stream.until(t, func(frame fanin.Frame) bool {
			return frame.Tool == domain.ToolGaori && frame.Type == "snapshot" && platformFrameTitle(frame) == "gaori-initial"
		})
	}
	platformRow(t, f.desktop.list(t, "gaori", workspaceID), domain.ToolGaori, domain.ToolCompatible)
	f.gaori.remove(t, "")
	platformRow(t, f.desktop.list(t, "gaori", workspaceID), domain.ToolGaori, domain.ToolUnavailable)
	if f.gaori.count(t, ".reads") != 1 {
		t.Fatal("busy recovery duplicated the in-flight read")
	}
}

func TestCockpitPodwayWorktreeInventoryAndInvoke(t *testing.T) {
	f := newPlatform(t)
	root := filepath.Join(f.root, "Workspace")
	main, linked := filepath.Join(root, "repo"), filepath.Join(root, "linked worktree")
	platformMkdir(t, main)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "/usr/bin/git", append([]string{"-C", main, "-c", "core.hooksPath=/dev/null",
			"-c", "user.name=Gul fixture", "-c", "user.email=fixture@gul.invalid"}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + f.root, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q", "--initial-branch=main")
	git("commit", "-q", "--allow-empty", "-m", "Podway fixture")
	git("worktree", "add", "-q", "-b", "branch/%2Fprivate%2Ftmp%2Fpath-canary", linked)
	id := f.register(t, "repo")
	outside := f.register(t, "Other")

	binary := filepath.Join(f.root, "podway")
	const base = `"workspace":"workspace","workspace_sequence":1,"base":{"digest":"sha256:base"},"cursor":{"session":"session","session_revision":0,"selected_group":null}`
	const graph = `{"definition_digest":"sha256:base","nodes":[],"edges":[]}`
	dag := fmt.Sprintf(`"workspace":"workspace","session":"session","session_revision":0,"session_location":"current","detail":{"scope":{"kind":"base"},"definition_digest":"sha256:base","projection_digest":%q,"encoding":"canonical_json"},"offset":0,"total":%d,"size":%d,"unit":"unicode_scalar","truncated":false,"next_page_token":null,"data":%q`,
		contracts.RawDigest([]byte(graph)), len(graph), len(graph), graph)
	envelope := func(schema, fields string) string {
		return fmt.Sprintf(`{"schema":"podway.output/v4","workspace":{"uuid":"workspace","latest_workspace_sequence":1,"root":"/private/tmp/path-canary"},"generated_at":"now","result":{"schema":%q,%s}}`, schema, fields)
	}
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> "$0.calls"
case "$1 $3" in
    "version --identity") printf '%%s\n' '{"command":"version","generated_at":"2026-12-07T13:31:02.190Z","request_id":"c4cbbad4-e135-40fa-93e1-9c8ec5bcb3c4","result":{"build_identity":"sha256:4faa324d9f48e4966c3d5974f258deb7157c27c54a4bdd7c4fbbfe4bf20e34b7","contract_manifest_digest":%q,"contract_manifest_schema":"podway.contract-manifest/v2","product":"podway","schema":"podway.version-result/v2","source_commit":null,"target":"aarch64-apple-darwin","version":"v0.2.19"},"schema":"podway.output/v4","warnings":[]}' ;;
    "--contract-generation status") printf '%%s\n' '%s' ;;
    "--contract-generation observe") printf '%%s\n' '%s' ;;
    "--contract-generation history") printf '%%s\n' '%s' ;;
    *) exit 90 ;;
esac
`, contracts.PodwayV0219Digest,
		envelope("podway.scoped-compact-status-result/v1", base),
		envelope("podway.observation-result/v8", base+`,"title":"%2Fprivate%2Ftmp%2Fpath-canary"`),
		envelope("podway.successor-history-dag-result/v1", dag))
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolPodway, Enabled: true, WorkspaceIDs: []string{id},
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.PodwayV0219Digest},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--worktree",
			HandshakeArgv: []string{"version", "--json", "--identity"}}}
	// The Settings RPC observes tool health. Seed the store directly so the
	// inventory requests exercise a registration that has never been probed.
	save := func() {
		t.Helper()
		store := f.host.cockpitTools.store
		current, err := store.Get()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Update(current.Revision, func(record *configstore.Record) error {
			if record.Tools == nil {
				record.Tools = make(map[domain.ToolID]domain.ToolRegistration)
			}
			record.Tools[reg.ID] = reg
			return nil
		}); err != nil {
			t.Fatalf("save Podway fixture registration: %v", err)
		}
	}
	save()
	const list = "/gul.v2.Cockpit/ListWorktrees"
	input := map[string]string{"tool": "podway", "workspace": id}
	f.remote.request(t, list, input, http.StatusForbidden, nil)
	f.local.request(t, list, map[string]string{"tool": "podway", "workspace": outside}, http.StatusForbidden, nil)
	reg.Remote = true
	save()
	var dto router.Worktrees
	for _, browser := range []platformBrowser{f.local, f.remote} {
		body := browser.request(t, list, input, http.StatusOK, nil)
		if strings.Contains(string(body), "path-canary") || bytes.Contains(body, []byte(root)) ||
			json.Unmarshal(body, &dto) != nil || len(dto.Worktrees) != 2 ||
			dto.CurrentWorktreeRef != dto.Worktrees[0].WorktreeRef || !dto.Worktrees[0].Primary || dto.Worktrees[1].Branch != nil {
			t.Fatalf("unsafe or incomplete inventory: %s", body)
		}
	}
	if _, err := os.Stat(binary + ".calls"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inventory started a CLI process: %v", err)
	}

	selected := router.Request{Tool: reg.ID, Workspace: id, WorktreeRef: string(dto.Worktrees[1].WorktreeRef), Operation: "status --compact"}
	body := f.remote.invoke(t, selected, http.StatusOK)
	if strings.Contains(string(body), "path-canary") || bytes.Contains(body, []byte(linked)) {
		t.Fatalf("Invoke leaked physical identity: %s", body)
	}
	watch := func(after string) fanin.Frame {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		input := map[string]any{"tool": "podway", "workspace": id, "worktree_ref": selected.WorktreeRef,
			"worktree_refs": []string{selected.WorktreeRef}, "focus": "focused", "after": after}
		response, err := f.remote.post(ctx, t, platformWatch, input, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/x-ndjson" {
			t.Fatalf("Watch response: %s, %v", response.Status, response.Header)
		}
		decoder := json.NewDecoder(response.Body)
		for {
			var raw json.RawMessage
			if err := decoder.Decode(&raw); err != nil {
				t.Fatalf("Watch NDJSON: %v", err)
			}
			var frame fanin.Frame
			if strings.Contains(string(raw), "path-canary") || bytes.Contains(raw, []byte(linked)) || json.Unmarshal(raw, &frame) != nil {
				t.Fatalf("unsafe Watch frame: %s", raw)
			}
			if frame.State == "current" {
				if string(frame.WorktreeRef) != selected.WorktreeRef || frame.ObservedAt == nil || frame.Data == nil ||
					frame.Observe == nil || frame.DAG == nil {
					t.Fatalf("incomplete Watch frame: %s", raw)
				}
				return frame
			}
		}
	}
	first := watch("")
	if first.Cursor == "" {
		t.Fatal("complete Watch observation lacked a cursor")
	}
	if replay := watch(first.Cursor); !replay.ObservedAt.Equal(*first.ObservedAt) {
		t.Fatal("Watch reconnect changed observation time")
	}
	if err := os.Rename(linked, linked+".gone"); err != nil {
		t.Fatal(err)
	}
	platformMkdir(t, linked)
	f.remote.invoke(t, selected, http.StatusBadRequest)
	calls, err := os.ReadFile(binary + ".calls")
	if err != nil || strings.Count(string(calls), "\n") != 5 || strings.Count(string(calls), "--worktree "+linked+"\n") != 4 {
		t.Fatalf("wanted one handshake and four bound reads: %s, %v", calls, err)
	}
}
