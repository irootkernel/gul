package host

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	rpc "github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
)

type init01Campaign struct {
	root, repo, python, gul, binary, home, socket, relay string
	client                                               *dolgoraev2.Client
	answers                                              sync.Map
	additive                                             sync.Map
}

func TestINIT01Acceptance(t *testing.T) {
	if os.Getenv("GUL_INIT01_ACCEPTANCE") != "1" {
		t.Skip("set GUL_INIT01_ACCEPTANCE=1 with the pinned K1 Dolgorae binary")
	}
	results := map[string]string{}
	for _, key := range []string{"S1", "S2", "S3", "S4", "S5", "S6", "S7", "S8", "S9", "S10", "S11",
		"5.3.static-errors-and-egress", "5.3.event-snapshot-live-replay", "5.4.busy-unavailable-incompatible-empty", "cleanup"} {
		results[key] = "blocked"
	}
	t.Cleanup(func() {
		if path := os.Getenv("GUL_INIT01_REPORT_OUT"); path != "" {
			if err := init01Report(path, results); err != nil {
				t.Error("cannot write INIT-01 report")
			}
		}
		raw, _ := json.Marshal(results)
		t.Logf("INIT-01 redacted results %s", raw)
	})
	c := newINIT01Campaign(t, results)
	scenario := func(name string, check func(*testing.T)) {
		if t.Run(name, check) {
			results[name] = "pass"
		} else {
			results[name] = "fail"
		}
	}

	// Shipped Gul uses a separate HOME-default K1 socket. It must discover
	// and start K1 with the executable and socket flags omitted.
	shippedK1 := dolgoraev2.NewClient(c.shippedSocket())
	t.Cleanup(shippedK1.CloseIdleConnections)
	var shippedSession, shippedTurn, identity string
	scenario("S1", func(t *testing.T) {
		shipped, data := c.startShipped(t)
		identity = c.identity(t, true)
		local := init01Login(t, data, true)
		init01WaitShippedCompatible(t, local, c.shippedSocket())
		shippedSession = init01Create(t, local, init01Register(t, local, "."), []string{"aq:gaori:run:shipped"}, pb.SessionMode_SESSION_MODE_READ_ONLY)
		shippedTurn = init01Submit(t, local, shippedSession, "basic_stream")
		init01WaitHistory(t, local, shippedK1, shippedSession, shippedTurn)
		shipped.stop(t)
		platformRegistrationWith(t, c.fixture(t))
	})
	scenario("S2", func(t *testing.T) {
		f := c.fixture(t)
		workspace := platformAbsenceWith(t, f)
		init01Lifecycle(t, f.local, c.client, workspace)
	})
	scenario("S3", func(t *testing.T) { platformIncompatibilityWith(t, c.fixture(t)) })
	scenario("S4", func(t *testing.T) { platformRoutingWith(t, c.fixture(t)) })
	scenario("S5", c.stepUp)
	scenario("S6", func(t *testing.T) { platformAdminConfigWith(t, c.fixture(t)) })
	scenario("S7", func(t *testing.T) {
		f := c.fixture(t)
		const termProbe = `import os
from pathlib import Path
import signal
import sys
import time

path = sys.argv[1]
def received(_signal, _frame):
    now = time.time_ns()
    Path(path + ".term").write_text(str(now))
signal.signal(signal.SIGTERM, received)
Path(path + ".pid").write_text(str(os.getpid()))
while True:
    signal.pause()
`
		if err := os.WriteFile(f.gaori.binary+".timeout-probe", []byte("#!"+c.python+"\n"+termProbe), 0o700); err != nil {
			t.Fatal("cannot install the isolated SIGTERM timestamp probe")
		}
		platformCLIWith(t, f)
	})
	scenario("S8", func(t *testing.T) { platformFanInWith(t, c.fixture(t), true) })
	scenario("S9", func(t *testing.T) { platformWorkspaceAnchorsWith(t, c.fixture(t), true) })
	scenario("S10", func(t *testing.T) {
		f := c.fixture(t)
		before := c.identity(t, false)
		init01Lifecycle(t, f.local, c.client, f.register(t, "."))
		for _, kind := range []string{"capabilities", "snapshot"} {
			if _, ok := c.additive.Load(kind); !ok {
				t.Fatalf("no additive K1 %s response reached Gul", kind)
			}
		}
		if err := f.host.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		if c.identity(t, false) != before {
			t.Fatal("Gul.Stop changed the isolated daemon identity")
		}
		if shippedTurn == "" {
			t.Fatal("S1 did not establish the shipped restart session")
		}
		shipped, data := c.startShipped(t)
		if c.identity(t, true) != identity {
			t.Fatal("shipped Gul restart changed K1 PID, start identity or socket owner")
		}
		local := init01Login(t, data, false)
		init01WaitShippedCompatible(t, local, c.shippedSocket())
		init01WaitHistory(t, local, shippedK1, shippedSession, shippedTurn)
		init01Close(t, local, shippedSession)
		init01WaitHistory(t, local, shippedK1, shippedSession, shippedTurn)
		shipped.stop(t)
	})
	scenario("S11", c.contextRefs)
	scenario("5.3.static-errors-and-egress", func(t *testing.T) { platformRemotePrivacyWith(t, c.fixture(t)) })
	scenario("5.3.event-snapshot-live-replay", func(t *testing.T) { platformEventPrivacyWith(t, c.fixture(t)) })
	scenario("5.4.busy-unavailable-incompatible-empty", func(t *testing.T) {
		f := c.fixture(t)
		platformBusyWith(t, f)
		for _, id := range []domain.ToolID{domain.ToolPodway, domain.ToolMulgae, domain.ToolHaepari, domain.ToolHaeryong, domain.ToolSanho, domain.ToolGaebokchi} {
			platformRow(t, f.desktop.list(t, string(id), ""), id, domain.ToolUnregistered)
		}
		out := new(pb.ListSessionsResponse)
		f.local.rpc(t, rpc.SessionServiceListSessionsProcedure, &pb.ListSessionsRequest{ContextRef: new("aq:gaori:run:init01-missing")}, out)
		if len(out.Sessions) != 0 || !out.ContextRefsSupported {
			t.Fatal("supported empty intersection did not return an empty list")
		}
	})
}

func newINIT01Campaign(t *testing.T, results map[string]string) *init01Campaign {
	t.Helper()
	binary := os.Getenv("GUL_INIT01_DOLGORAE_BIN")
	requireK1Digest(t, binary, k1BinarySHA)
	requireK1Digest(t, k1FakeCodex, k1FakeSHA)
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("/tmp", "gul-init01-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	c := &init01Campaign{
		root: root, repo: repo, python: python, gul: filepath.Join(root, "gul-bin"),
		binary: filepath.Join(root, "bin", "dolgorae"), home: filepath.Join(root, "d"),
		socket: filepath.Join(root, "d", "k1.sock"), relay: filepath.Join(root, "relay.sock"),
	}
	t.Cleanup(func() {
		results["cleanup"] = "fail"
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		if _, err := c.isolation(ctx, "cleanup"); err != nil {
			t.Error("INIT-01 owned process/socket audit failed:", init01IsolationDiagnostic(err))
			return
		}
		if err := os.RemoveAll(root); err != nil {
			t.Error("cannot remove INIT-01 scratch")
			return
		}
		results["cleanup"] = "pass"
	})
	if _, err := c.isolation(t.Context(), "prepare", binary, k1FakeCodex); err != nil {
		t.Fatal("stage verified K1 and provider shim:", err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", c.gul, "./cmd/gul")
	cmd.Dir = repo
	if err := cmd.Run(); err != nil {
		t.Fatal("build shipped Gul:", err)
	}
	platformMkdir(t, c.home)
	platformMkdir(t, filepath.Join(root, "shipped-work"))
	c.client = dolgoraev2.NewClient(c.socket)
	daemon := c.start(t, c.binary, "serve", "--home", c.home, "--socket", c.socket)
	t.Cleanup(c.client.CloseIdleConnections)
	c.waitHealth(t, c.client, daemon.cmd.Process.Pid)
	c.startRelay(t)
	return c
}

func (c *init01Campaign) isolation(ctx context.Context, action string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.python, append([]string{
		filepath.Join(c.repo, "test/acceptance/init01/isolation.py"), action, c.root,
	}, args...)...)
	return cmd.Output()
}

func init01IsolationDiagnostic(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		message := strings.TrimSpace(string(exit.Stderr))
		if !strings.ContainsAny(message, "\n\r/") && (strings.HasPrefix(message, "K1 ") ||
			strings.HasPrefix(message, "scratch ") || strings.HasPrefix(message, "owned ") ||
			strings.HasPrefix(message, "unsafe ") || strings.HasPrefix(message, "unexpected ")) {
			return message
		}
	}
	return err.Error()
}

type init01Process struct {
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

func (c *init01Campaign) start(t *testing.T, program string, args ...string) *init01Process {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = c.root
	cmd.Env = []string{"HOME=" + filepath.Join(c.root, "home"),
		"PATH=" + filepath.Join(c.root, "bin") + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"TMPDIR=" + filepath.Join(c.root, "tmp"), "USER=gul-init01", "LANG=en_US.UTF-8",
		"DOLGORAE_ACTOR_TOKEN=init01-isolated-actor-canary",
		`AQUARIUM_CONTEXT={"v":1,"refs":["aq:gaori:run:stale-init01-canary"]}`}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	log, err := os.CreateTemp(c.root, "process-*.log")
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	p := &init01Process{cmd: cmd, done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.stop(t) })
	go func() { p.err = cmd.Wait(); close(p.done) }()
	return p
}

func (p *init01Process) stop(t *testing.T) {
	t.Helper()
	select {
	case <-p.done:
	default:
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-p.done:
		case <-time.After(10 * time.Second):
			_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
			<-p.done
			t.Error("owned process needed SIGKILL")
		}
	}
	if p.err != nil {
		t.Error("owned process did not exit cleanly:", p.err)
	}
}

func (c *init01Campaign) shippedSocket() string {
	return filepath.Join(c.root, "home", ".dolgorae", "run", "dolgorae.sock")
}

func (c *init01Campaign) startShipped(t *testing.T) (*init01Process, string) {
	t.Helper()
	data := filepath.Join(c.root, "shipped-data")
	var port string
	if raw, err := os.ReadFile(filepath.Join(c.root, "shipped-port")); err == nil {
		port = string(raw)
	} else {
		port = fmt.Sprint(init01FreePort(t))
		if err := os.WriteFile(filepath.Join(c.root, "shipped-port"), []byte(port), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := c.start(t, c.gul, "serve", "--data-directory", data, "--port", port, "--library-port=-1",
		"--provider-home", filepath.Join(c.root, "home", ".dolgorae"), "--workspace-root", filepath.Join(c.root, "shipped-work"))
	return p, data
}

func (c *init01Campaign) waitHealth(t *testing.T, client *dolgoraev2.Client, pid int) dolgoraev2.Health {
	t.Helper()
	var health dolgoraev2.Health
	init01Eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		observed, err := client.Health(ctx)
		health = observed
		return err == nil && health.Status == "ok" && health.Version == "0.2.0" && health.APIVersion == "v2" &&
			health.PID > 0 && (pid == 0 || pid == health.PID)
	})
	return health
}

func (c *init01Campaign) identity(t *testing.T, shipped bool) string {
	t.Helper()
	home, socket := c.home, c.socket
	if shipped {
		home = filepath.Join(c.root, "home", ".dolgorae")
		socket = c.shippedSocket()
	}
	client := dolgoraev2.NewClient(socket)
	defer client.CloseIdleConnections()
	health := c.waitHealth(t, client, 0)
	raw, err := c.isolation(t.Context(), "identity", fmt.Sprint(health.PID), home, socket)
	if err != nil {
		t.Fatal("cannot verify K1 ownership:", init01IsolationDiagnostic(err))
	}
	return string(raw)
}

func (c *init01Campaign) startRelay(t *testing.T) {
	t.Helper()
	dialer := net.Dialer{}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", c.socket)
	}}
	t.Cleanup(transport.CloseIdleConnections)
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "http", Host: "localhost"})
			if r.In.Method == http.MethodPost && strings.HasSuffix(r.In.URL.Path, "/answer") {
				path := r.In.URL.Path
				previous, _ := c.answers.LoadOrStore(path, new(atomic.Int64))
				previous.(*atomic.Int64).Add(1)
			}
		},
		ModifyResponse: func(r *http.Response) error {
			kind := ""
			switch {
			case r.Request.URL.Path == "/v2/capabilities":
				kind = "capabilities"
			case strings.HasPrefix(r.Request.URL.Path, "/v2/sessions/") && strings.Count(r.Request.URL.Path, "/") == 3 && r.Request.Method == http.MethodGet:
				kind = "snapshot"
			}
			if kind == "" || r.StatusCode != 200 {
				return nil
			}
			defer r.Body.Close()
			var document map[string]json.RawMessage
			if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&document); err != nil {
				return err
			}
			document["init01_future_addition"] = json.RawMessage(`{"version":99}`)
			raw, err := json.Marshal(document)
			if err != nil {
				return err
			}
			r.Body = io.NopCloser(bytes.NewReader(raw))
			r.ContentLength = int64(len(raw))
			r.Header.Del("Content-Length")
			c.additive.Store(kind, true)
			return nil
		},
	}
	platformServeUnix(t, c.relay, proxy)
	t.Cleanup(func() { _ = os.Remove(c.relay) })
}

func (c *init01Campaign) answerCount(req *pb.ResolveInteractionRequest) int {
	key := "/v2/sessions/" + req.SessionId + "/interactions/" + req.InteractionId + "/answer"
	counter, ok := c.answers.Load(key)
	if !ok {
		return 0
	}
	return int(counter.(*atomic.Int64).Load())
}

func (c *init01Campaign) fixture(t *testing.T) *platformFixture {
	t.Helper()
	root, err := os.MkdirTemp(c.root, "f-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		path := filepath.Join(root, "s.sock")
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error("cannot remove the closed I1 fixture socket")
		}
	})
	cf := Config{Port: init01FreePort(t), DataDirectory: filepath.Join(root, "gul"), ProviderHome: c.home}
	return platformWithProvider(t, cf, root, c.relay)
}

func init01FreePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func init01Eventually(t *testing.T, check func() bool) {
	t.Helper()
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for !check() {
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-timer.C:
			t.Fatal("INIT-01 observable state did not converge")
		case <-tick.C:
		}
	}
}

func init01WaitShippedCompatible(t *testing.T, browser platformBrowser, socket string) {
	t.Helper()
	// Socket health is visible as soon as K1 binds. ListTools reflects
	// Gul's separate background health and capability probe.
	deadline, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		rows := browser.list(t, string(domain.ToolDolgorae), "").GetTools()
		if len(rows) != 1 || rows[0].GetToolId() != string(domain.ToolDolgorae) ||
			rows[0].GetRegistration().GetLocator().GetPath() != socket {
			t.Fatal("shipped Gul registry did not identify the isolated default K1 socket")
		}
		health := domain.ToolHealth(rows[0].GetHealth())
		switch health {
		case domain.ToolCompatible:
			return
		case domain.ToolStopped, domain.ToolUnavailable:
		default:
			t.Fatalf("unexpected shipped K1 registry health %q", health)
		}
		select {
		case <-deadline.Done():
			t.Fatalf("shipped K1 registry health remained %q while waiting for the capability probe", health)
		case <-tick.C:
		}
	}
}

func init01Login(t *testing.T, data string, setup bool) platformBrowser {
	t.Helper()
	var view Attachment
	init01Eventually(t, func() bool {
		attached, err := Attach(t.Context(), data)
		view = attached
		return err == nil
	})
	leaf, err := x509.ParseCertificate(view.CertificateDER)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	t.Cleanup(transport.CloseIdleConnections)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	hc := &http.Client{Transport: transport, Jar: jar, Timeout: 10 * time.Second}
	service := rpc.NewAuthServiceClient(hc, view.Origin)
	headers := func(h http.Header) {
		h.Set("Origin", view.Origin)
		h.Set(api.BrowserHeader, "1")
		browserFetchMetadata(h)
		h.Set(api.DesktopHeader, view.DesktopCredential)
	}
	if setup {
		req := connect.NewRequest(&pb.FirstRunSetupRequest{Password: []byte(platformPassword)})
		headers(req.Header())
		req.Header().Set(api.SetupHeader, view.SetupCredential)
		if _, err := service.FirstRunSetup(t.Context(), req); err != nil {
			t.Fatal("shipped Gul setup failed:", connect.CodeOf(err))
		}
	}
	req := connect.NewRequest(&pb.LoginRequest{Password: []byte(platformPassword)})
	headers(req.Header())
	resp, err := service.Login(t.Context(), req)
	if err != nil {
		t.Fatal("shipped Gul login failed:", connect.CodeOf(err))
	}
	origin, _ := url.Parse(view.Origin)
	for _, cookie := range jar.Cookies(origin) {
		if cookie.Name == api.SessionCookie && resp.Msg.GetSession().GetCsrfToken() != "" {
			return platformBrowser{base: view.Origin, origin: view.Origin, client: &http.Client{Transport: transport, Timeout: 10 * time.Second},
				desktop: view.DesktopCredential, mutationAfter: new(time.Time),
				session: auth.Credentials{Token: cookie.Value, CSRF: resp.Msg.Session.CsrfToken}}
		}
	}
	t.Fatal("shipped Gul login returned no session credential")
	return platformBrowser{}
}

func init01Register(t *testing.T, b platformBrowser, path string) string {
	t.Helper()
	roots := new(pb.ListWorkspaceRootsResponse)
	b.rpc(t, rpc.WorkspaceServiceListRootsProcedure, &pb.WorkspaceServiceListRootsRequest{}, roots)
	if len(roots.Roots) != 1 {
		t.Fatal("expected one approved Workspace root")
	}
	out := new(pb.WorkspaceResponse)
	b.rpc(t, rpc.WorkspaceServiceRegisterProcedure, &pb.WorkspaceServiceRegisterRequest{
		RootId: roots.Roots[0].RootId, RelativePath: path,
	}, out)
	id := out.GetWorkspace().GetWorkspaceId()
	if id == "" {
		t.Fatal("workspace registration returned no identity")
	}
	return id
}

func init01Create(t *testing.T, b platformBrowser, workspace string, refs []string, mode pb.SessionMode) string {
	t.Helper()
	choices := new(pb.GetCreationOptionsResponse)
	b.rpc(t, rpc.SessionServiceGetCreationOptionsProcedure, &pb.GetCreationOptionsRequest{WorkspaceId: workspace}, choices)
	if !choices.ContextRefsSupported {
		t.Fatal("expected K1 capability for context refs")
	}
	out := new(pb.CreateSessionResponse)
	b.rpc(t, rpc.SessionServiceCreateSessionProcedure, &pb.CreateSessionRequest{
		WorkspaceId: workspace, Name: "INIT-01 " + uuid.NewString(), Driver: "codex-app",
		Mode: mode, ApprovalPolicy: "interactive", ContextRefs: refs,
		ClientAttemptId: uuid.NewString(),
	}, out)
	id := out.GetSession().GetSessionId()
	if id == "" {
		t.Fatal("real K1 session was not created")
	}
	return id
}

func init01Submit(t *testing.T, b platformBrowser, id, prompt string) string {
	t.Helper()
	draft := new(pb.GetDraftResponse)
	b.rpc(t, rpc.SessionServiceGetDraftProcedure, &pb.GetDraftRequest{SessionId: id}, draft)
	saved := new(pb.SaveDraftResponse)
	b.rpc(t, rpc.SessionServiceSaveDraftProcedure, &pb.SaveDraftRequest{SessionId: id, ExpectedRevision: draft.Revision, Content: prompt}, saved)
	if saved.Conflict || saved.Content != prompt {
		t.Fatal("K1 draft was not saved")
	}
	out := new(pb.SubmitResponse)
	b.rpc(t, rpc.SessionServiceSubmitProcedure, &pb.SubmitRequest{SessionId: id, ConsumedDraftRevision: saved.Revision, ClientAttemptId: uuid.NewString()}, out)
	attempt := out.GetAttempt()
	if attempt.GetStatus() != pb.AttemptStatus_ATTEMPT_STATUS_ACCEPTED || attempt.GetAcceptedTurnId() == "" {
		t.Fatal("K1 did not accept the turn with a turn ID")
	}
	return attempt.GetAcceptedTurnId()
}

func init01WaitHistory(t *testing.T, b platformBrowser, provider *dolgoraev2.Client, id, turn string) {
	t.Helper()
	// K1 stores the accepted prompt on turn_started. Gul's conversation
	// projection exposes the assistant message, linked by the same turn ID.
	var promptSeen, turnCompleted, replySeen bool
	deadline, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for {
		if !promptSeen || !turnCompleted {
			timeline, err := provider.GetTimeline(deadline, id, "", 50)
			if err != nil && deadline.Err() == nil {
				t.Fatal("cannot read the K1 turn timeline:", err)
			}
			for _, item := range timeline.Items {
				if item.TurnID == nil || *item.TurnID != turn {
					continue
				}
				switch item.Kind {
				case "turn_started":
					promptSeen = item.InlineText != nil && *item.InlineText == "basic_stream"
				case "turn_completed":
					var result struct {
						Status string `json:"status"`
					}
					if err := json.Unmarshal(item.Payload, &result); err != nil || result.Status != "completed" {
						t.Fatal("K1 ordinary Turn did not complete successfully")
					}
					turnCompleted = true
				}
			}
		}
		if !replySeen && deadline.Err() == nil {
			out := new(pb.ListConversationResponse)
			b.rpc(t, rpc.ConversationServiceListConversationProcedure, &pb.ListConversationRequest{SessionId: id, Limit: 50}, out)
			replySeen = slices.ContainsFunc(out.Items, func(item *pb.ConversationItem) bool {
				return item.Kind == pb.ConversationKind_CONVERSATION_KIND_ASSISTANT && item.TurnId == turn &&
					strings.Contains(item.Text, `{"ok":true}`)
			})
		}
		if promptSeen && turnCompleted && replySeen {
			return
		}
		select {
		case <-deadline.Done():
			t.Fatalf("accepted Turn history did not converge (K1 prompt=%t, completed=%t, Gul assistant reply=%t)",
				promptSeen, turnCompleted, replySeen)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func init01Card(t *testing.T, b platformBrowser, id string, kind pb.InteractionKind, decision pb.InteractionDecision) *pb.ResolveInteractionRequest {
	t.Helper()
	var card *pb.OperatorCard
	init01Eventually(t, func() bool {
		out := new(pb.ListInteractionsResponse)
		b.rpc(t, rpc.OperatorServiceListInteractionsProcedure, &pb.ListInteractionsRequest{SessionId: id}, out)
		for _, candidate := range out.Cards {
			if candidate.State == pb.InteractionState_INTERACTION_STATE_PENDING {
				card = candidate
				return true
			}
		}
		return false
	})
	if card.Kind != kind || !slices.Contains(card.Decisions, decision) {
		t.Fatal("unexpected pending K1 interaction kind or decisions", card.Kind)
	}
	return &pb.ResolveInteractionRequest{SessionId: id, InteractionId: card.InteractionId, RunRevision: card.RunRevision,
		InteractionRevision: card.InteractionRevision, ThreadGeneration: card.ThreadGeneration, TurnRef: card.TurnRef,
		Decision: decision, ClientAttemptId: uuid.NewString()}
}

func init01Protected(t *testing.T, b platformBrowser, workspace string) *pb.ResolveInteractionRequest {
	t.Helper()
	id := init01Create(t, b, workspace, nil, pb.SessionMode_SESSION_MODE_CAN_EDIT)
	init01Submit(t, b, id, "interactive_all")
	req := init01PrecedingCards(t, b, id)
	return req
}

func init01PrecedingCards(t *testing.T, b platformBrowser, id string) *pb.ResolveInteractionRequest {
	t.Helper()
	for _, step := range []struct {
		kind     pb.InteractionKind
		decision pb.InteractionDecision
	}{
		{pb.InteractionKind_INTERACTION_KIND_COMMAND, pb.InteractionDecision_INTERACTION_DECISION_ACCEPT_ONCE},
		{pb.InteractionKind_INTERACTION_KIND_FILE, pb.InteractionDecision_INTERACTION_DECISION_DECLINE},
		{pb.InteractionKind_INTERACTION_KIND_PERMISSION, pb.InteractionDecision_INTERACTION_DECISION_DECLINE},
	} {
		b.rpc(t, rpc.OperatorServiceResolveInteractionProcedure, init01Card(t, b, id, step.kind, step.decision), new(pb.ResolveInteractionResponse))
	}
	req := init01Card(t, b, id, pb.InteractionKind_INTERACTION_KIND_INPUT, pb.InteractionDecision_INTERACTION_DECISION_ANSWER)
	out := new(pb.GetInteractionResponse)
	b.rpc(t, rpc.OperatorServiceGetInteractionProcedure, &pb.GetInteractionRequest{SessionId: id, InteractionId: req.InteractionId}, out)
	if !out.GetCard().GetContainsProtectedInput() || !slices.ContainsFunc(out.GetCard().GetInput().GetQuestions(),
		func(q *pb.InteractionQuestionCard) bool { return q.GetQuestionId() == "q-secret" && q.GetIsSecret() }) {
		t.Fatal("K1 did not expose the expected protected question")
	}
	req.Answers = []*pb.InteractionAnswer{{QuestionId: "q-secret", Values: []string{"use-env"}}}
	return req
}

func init01FinishCards(t *testing.T, b platformBrowser, id string) {
	t.Helper()
	req := init01Card(t, b, id, pb.InteractionKind_INTERACTION_KIND_MCP, pb.InteractionDecision_INTERACTION_DECISION_DECLINE)
	b.rpc(t, rpc.OperatorServiceResolveInteractionProcedure, req, new(pb.ResolveInteractionResponse))
}

func init01Close(t *testing.T, b platformBrowser, id string) {
	t.Helper()
	out := new(pb.RunActionResponse)
	b.rpc(t, rpc.OperatorServiceCloseProcedure, &pb.CloseRequest{SessionId: id, Confirmed: true, InterruptConsent: true, ClientRequestId: uuid.NewString()}, out)
	if out.Status != pb.RunActionStatus_RUN_ACTION_STATUS_CONFIRMED {
		t.Fatal("K1 close was not confirmed")
	}
}

func init01Lifecycle(t *testing.T, b platformBrowser, provider *dolgoraev2.Client, workspace string) {
	t.Helper()
	id := init01Create(t, b, workspace, nil, pb.SessionMode_SESSION_MODE_CAN_EDIT)
	turn := init01Submit(t, b, id, "basic_stream")
	init01WaitHistory(t, b, provider, id, turn)
	init01Submit(t, b, id, "interactive_all")
	req := init01PrecedingCards(t, b, id)
	b.rpc(t, rpc.OperatorServiceResolveInteractionProcedure, req, new(pb.ResolveInteractionResponse))
	init01FinishCards(t, b, id)
	init01Close(t, b, id)
	init01WaitHistory(t, b, provider, id, turn)
}

func (c *init01Campaign) stepUp(t *testing.T) {
	f := c.fixture(t)
	f.desktop.save(t, f.sorage.registration(true))
	workspace := f.register(t, ".")
	destroy := router.Request{Tool: domain.ToolSorage, Operation: "handoff.deletion_approve", Confirmed: true}
	protected := init01Protected(t, f.local, workspace)
	check := func(req *pb.ResolveInteractionRequest, allowed bool) {
		t.Helper()
		want, delta := http.StatusForbidden, 0
		if allowed {
			want, delta = http.StatusOK, 1
		}
		deletes := len(f.sorage.received("/api/v1/delete"))
		f.remote.invoke(t, destroy, want)
		raw := f.remote.request(t, rpc.OperatorServiceResolveInteractionProcedure, req, want, nil)
		if !allowed && !bytes.Contains(raw, []byte(`"permission_denied"`)) {
			t.Fatal("protected answer did not return PermissionDenied")
		}
		if len(f.sorage.received("/api/v1/delete")) != deletes+delta || c.answerCount(req) != delta {
			t.Fatal("D47/D48 dispatch count disagrees with the grant boundary")
		}
	}
	check(protected, false)
	f.remote.stepUp(t)
	f.sessionAge.Store(int64(auth.StepUpLifetime - time.Millisecond))
	check(protected, true)
	c.nativeReply(t, protected.SessionId)
	init01FinishCards(t, f.local, protected.SessionId)
	init01Close(t, f.local, protected.SessionId)

	expired := init01Protected(t, f.local, workspace)
	f.sessionAge.Store(int64(auth.StepUpLifetime))
	check(expired, false)
	init01Close(t, f.local, expired.SessionId)

	local := init01Protected(t, f.local, workspace)
	f.local.rpc(t, rpc.OperatorServiceResolveInteractionProcedure, local, new(pb.ResolveInteractionResponse))
	if c.answerCount(local) != 1 {
		t.Fatal("Mac-local protected answer did not dispatch exactly once")
	}
	c.nativeReply(t, local.SessionId)
	init01FinishCards(t, f.local, local.SessionId)
	init01Close(t, f.local, local.SessionId)
}

func (c *init01Campaign) nativeReply(t *testing.T, id string) {
	t.Helper()
	init01Eventually(t, func() bool {
		_, err := c.isolation(t.Context(), "reply", id)
		return err == nil
	})
}

func (c *init01Campaign) contextRefs(t *testing.T) {
	f := c.fixture(t)
	a, b := f.register(t, "."), f.register(t, "Other")
	refs := []string{"aq:gaori:run:init01-shared"}
	for i := 1; i < 16; i++ {
		refs = append(refs, fmt.Sprintf("aq:gaori:run:init01-%02d", i))
	}
	first := init01Create(t, f.local, a, refs, pb.SessionMode_SESSION_MODE_READ_ONLY)
	second := init01Create(t, f.local, b, refs[:1], pb.SessionMode_SESSION_MODE_READ_ONLY)
	third := init01Create(t, f.local, a, []string{"aq:gaori:run:init01-other"}, pb.SessionMode_SESSION_MODE_READ_ONLY)
	out := new(pb.GetSessionResponse)
	f.local.rpc(t, rpc.SessionServiceGetSessionProcedure, &pb.GetSessionRequest{SessionId: first}, out)
	if !slices.Equal(out.GetSession().GetContextRefs(), refs) {
		t.Fatal("ordered K1 context ref readback differs from submission")
	}
	snapshot, err := c.client.GetSession(t.Context(), first)
	if err != nil || snapshot.RootSessionID != first || !slices.Equal(snapshot.ContextRefs, refs) {
		t.Fatal("K1 did not persist the same ordered refs and root identity")
	}
	for _, filter := range []struct {
		ws, ref *string
		want    []string
	}{
		{&a, nil, []string{first, third}}, {nil, &refs[0], []string{first, second}}, {&a, &refs[0], []string{first}},
		{&b, new("aq:gaori:run:init01-other"), nil},
	} {
		out := new(pb.ListSessionsResponse)
		f.local.rpc(t, rpc.SessionServiceListSessionsProcedure, &pb.ListSessionsRequest{WorkspaceId: filter.ws, ContextRef: filter.ref}, out)
		var got []string
		for _, row := range out.Sessions {
			got = append(got, row.SessionId)
		}
		slices.Sort(got)
		slices.Sort(filter.want)
		if !out.ContextRefsSupported || !slices.Equal(got, filter.want) {
			t.Fatal("workspace/context filter returned unexpected membership")
		}
	}
	turn := init01Submit(t, f.local, first, "basic_stream")
	init01WaitHistory(t, f.local, c.client, first, turn)
	raw, _ := json.Marshal(refs)
	if _, err := c.isolation(t.Context(), "context", first, string(raw)); err != nil {
		t.Fatal("provider environment capture failed validation")
	}
	for _, id := range []string{first, second, third} {
		init01Close(t, f.local, id)
	}
}

// Resolve the existing ancestors before creating report directories. This
// also checks destinations reached through a symlink with missing children.
func init01ReportPath(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return resolved, err
	}
	parent, err := init01ReportPath(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func init01Report(path string, checks map[string]string) error {
	dir, err := init01ReportPath(filepath.Dir(path))
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	for _, relative := range []string{".dolgorae", filepath.Join("Library", "Application Support", "Gul")} {
		private, err := init01ReportPath(filepath.Join(home, relative))
		if err != nil {
			return err
		}
		foldedDir, foldedPrivate := strings.ToLower(dir), strings.ToLower(private)
		if foldedDir == foldedPrivate || strings.HasPrefix(foldedDir, foldedPrivate+string(filepath.Separator)) {
			return errors.New("report destination is inside real application state")
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path = filepath.Join(dir, filepath.Base(path))
	file, err := os.CreateTemp(dir, ".init01-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	report := struct {
		Schema     string            `json:"schema"`
		K1SHA256   string            `json:"k1_expected_sha256"`
		FakeSHA256 string            `json:"fake_codex_expected_sha256"`
		Checks     map[string]string `json:"checks"`
	}{"gul.init01.acceptance/v1", k1BinarySHA, k1FakeSHA, checks}
	if err := json.NewEncoder(file).Encode(report); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
