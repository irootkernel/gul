package host

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/dolgoraev2"
)

const (
	k1BinarySHA = "92ec5a5aaf5d6a097ffdfc767faebcb3c42011bc7679d8a127d0a4bd57b0b066"
	k1FakeCodex = "/Volumes/RootKernel/RootKernel/aquarium-tools/dolgorae/crates/drivers/driver-codex-app/tests/fake_codex.py"
	k1FakeSHA   = "d22a06bacbd1a96d7e07bc37474b127a5e037b3f59aaec37a3f5760315384941"
)

func requireK1Digest(t *testing.T, path, expected string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != expected {
		t.Fatalf("digest of %s = %s, want %s", filepath.Base(path), got, expected)
	}
}

func TestK1DolgoraeContext(t *testing.T) {
	if os.Getenv("GUL_K1_DOLGORAE_E2E") != "1" {
		t.Skip("set GUL_K1_DOLGORAE_E2E=1 to verify the K1 correlation contract")
	}
	binary, err := filepath.EvalSymlinks(os.Getenv("GUL_K1_DOLGORAE_BIN"))
	if err != nil || !filepath.IsAbs(binary) {
		t.Fatalf("GUL_K1_DOLGORAE_BIN must be the absolute path to the pinned binary: %v", err)
	}
	requireK1Digest(t, binary, k1BinarySHA)
	requireK1Digest(t, k1FakeCodex, k1FakeSHA)
	t.Logf("K1 Dolgorae v0.2.0 binary SHA-256 verified: %s", k1BinarySHA)
	lsof, err := exec.LookPath("lsof")
	if err != nil {
		t.Fatal(err)
	}
	scratch, err := os.MkdirTemp("/tmp", "gul-k1-context.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(scratch); err != nil {
			t.Error(err)
		}
	})
	root, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	home, dHome := filepath.Join(root, "home"), filepath.Join(root, "dolgorae")
	wsRoot := filepath.Join(root, "workspaces")
	a, b := filepath.Join(wsRoot, "a"), filepath.Join(wsRoot, "b")
	for _, dir := range []string{home, dHome, a, b} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	git := func(args ...string) string {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", a, "-c", "core.hooksPath=/dev/null"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	git("clone", "--quiet", "--shared", "--no-checkout", repo, ".")
	head := git("rev-parse", "HEAD")
	socket := filepath.Join(root, "dolgorae.sock")
	daemon, ids := startK1Daemon(t, lsof, root, binary, home, dHome, socket)

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "gul")
	h := started(t, Config{Port: port, DataDirectory: data, ProviderHome: dHome, DolgoraeSocket: socket, WorkspaceRoots: []string{wsRoot}})
	operator, err := Attach(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	hc := client(t, h)
	hc.Jar, err = cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	csrf := ""
	headers := func(header http.Header) {
		header.Set("Origin", h.Origin())
		header.Set(api.BrowserHeader, "1")
		browserFetchMetadata(header)
		header.Set(api.DesktopHeader, operator.DesktopCredential)
		if csrf != "" {
			header.Set(api.CSRFHeader, csrf)
		}
	}
	ctx := t.Context()
	auth := gulv2connect.NewAuthServiceClient(hc, h.Origin())
	password := []byte("K1-isolated-test-password!")
	setup := connect.NewRequest(&pb.FirstRunSetupRequest{Password: password})
	headers(setup.Header())
	setup.Header().Set(api.SetupHeader, operator.SetupCredential)
	if _, err := auth.FirstRunSetup(ctx, setup); err != nil {
		t.Fatal(err)
	}
	login := connect.NewRequest(&pb.LoginRequest{Password: password})
	headers(login.Header())
	authenticated, err := auth.Login(ctx, login)
	if err != nil || authenticated.Msg.Session.GetCsrfToken() == "" {
		t.Fatalf("Gul K1 login failed: %v", err)
	}
	csrf = authenticated.Msg.Session.CsrfToken
	workspaces := gulv2connect.NewWorkspaceServiceClient(hc, h.Origin())
	listRoots := connect.NewRequest(&pb.WorkspaceServiceListRootsRequest{})
	headers(listRoots.Header())
	roots, err := workspaces.ListRoots(ctx, listRoots)
	if err != nil || len(roots.Msg.Roots) != 1 {
		t.Fatalf("Gul K1 workspace roots: %v", err)
	}
	// Workspace registration and session creation share Gul's 2/s mutation
	// budget. Leave time for a token to refill after each response.
	const mutationGap = 600 * time.Millisecond
	var nextMutation time.Time
	register := func(relative string) string {
		t.Helper()
		req := connect.NewRequest(&pb.WorkspaceServiceRegisterRequest{RootId: roots.Msg.Roots[0].RootId, RelativePath: relative})
		headers(req.Header())
		time.Sleep(time.Until(nextMutation))
		row, err := workspaces.Register(ctx, req)
		nextMutation = time.Now().Add(mutationGap)
		if err != nil || row.Msg.Workspace.GetWorkspaceId() == "" {
			t.Fatalf("register %s: %v", relative, err)
		}
		return row.Msg.Workspace.WorkspaceId
	}
	wsA, wsB := register("a"), register("b")
	sessions := gulv2connect.NewSessionServiceClient(hc, h.Origin())
	options := connect.NewRequest(&pb.GetCreationOptionsRequest{WorkspaceId: wsA})
	headers(options.Header())
	choices, err := sessions.GetCreationOptions(ctx, options)
	if err != nil || !choices.Msg.ContextRefsSupported {
		t.Fatalf("Gul K1 creation capability: %v", err)
	}
	shared, other := "aq:gaori:run:K1-shared", "aq:gaori:run:K1-other"
	create := func(workspaceID, ref, task, epic string) *pb.SessionSummary {
		t.Helper()
		req := connect.NewRequest(&pb.CreateSessionRequest{
			WorkspaceId: workspaceID, Mode: pb.SessionMode_SESSION_MODE_READ_ONLY, Driver: "codex-app",
			ContextRefs: []string{ref}, AnchorTaskId: task, AnchorEpicId: epic,
		})
		headers(req.Header())
		time.Sleep(time.Until(nextMutation))
		row, err := sessions.CreateSession(ctx, req)
		nextMutation = time.Now().Add(mutationGap)
		if err != nil || row.Msg.Session.GetSessionId() == "" {
			t.Fatalf("create session: %v", err)
		}
		*ids = append(*ids, row.Msg.Session.SessionId)
		return row.Msg.Session
	}
	first := create(wsA, shared, "E19-T1", "E19")
	second := create(wsB, shared, "", "")
	third := create(wsA, other, "", "")
	refs := first.ContextRefs
	if len(refs) != 6 || refs[0] != shared || !strings.HasPrefix(refs[1], "aq:git:repo:") ||
		!strings.HasPrefix(refs[2], "aq:git:worktree:") ||
		!slices.Equal(refs[3:], []string{"aq:git:commit:" + head, "aq:aquarium:task:E19-T1", "aq:aquarium:epic:E19"}) ||
		!slices.Equal(second.ContextRefs, []string{shared}) || len(third.ContextRefs) != 4 {
		t.Fatalf("unexpected created refs: %v / %v / %v", refs, second.ContextRefs, third.ContextRefs)
	}
	get := connect.NewRequest(&pb.GetSessionRequest{SessionId: first.SessionId})
	headers(get.Header())
	readback, err := sessions.GetSession(ctx, get)
	if err != nil || !slices.Equal(readback.Msg.Session.GetContextRefs(), refs) {
		t.Fatalf("creation detail readback: %v", err)
	}
	t.Log("Created and read back ordered explicit, Git and roadmap refs across three sessions")
	missing := "aq:gaori:run:K1-missing"
	for _, filter := range []struct {
		name, workspaceID, ref string
		ids                    []string
	}{
		{"unfiltered", "", "", []string{first.SessionId, second.SessionId, third.SessionId}},
		{"workspace", wsA, "", []string{first.SessionId, third.SessionId}},
		{"context_ref", "", shared, []string{first.SessionId, second.SessionId}},
		{"workspace AND context_ref", wsA, shared, []string{first.SessionId}},
		{"empty intersection", wsA, missing, nil},
	} {
		msg := &pb.ListSessionsRequest{}
		if filter.workspaceID != "" {
			msg.WorkspaceId = &filter.workspaceID
		}
		if filter.ref != "" {
			msg.ContextRef = &filter.ref
		}
		req := connect.NewRequest(msg)
		headers(req.Header())
		listed, err := sessions.ListSessions(ctx, req)
		if err != nil || !listed.Msg.ContextRefsSupported {
			t.Fatalf("list %s: %v", filter.name, err)
		}
		var got []string
		for _, session := range listed.Msg.Sessions {
			got = append(got, session.SessionId)
		}
		slices.Sort(got)
		slices.Sort(filter.ids)
		if !slices.Equal(got, filter.ids) {
			t.Fatalf("filter %s: got %v, want %v", filter.name, got, filter.ids)
		}
		t.Logf("Filter %s: %d sessions", filter.name, len(got))
	}
	stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := h.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
	if err := daemon.verify(stopCtx); err != nil {
		t.Fatal(err)
	}
	t.Logf("Gul.Stop left the same K1 daemon PID %d serving its isolated socket", daemon.cmd.Process.Pid)
}

type k1Daemon struct {
	cmd    *exec.Cmd
	client *dolgoraev2.Client
	lsof   string
	binary string
	socket string
}

func (d k1Daemon) ownsFile(ctx context.Context, name string, selector ...string) bool {
	args := append([]string{"-a", "-p", strconv.Itoa(d.cmd.Process.Pid), "-Fn"}, selector...)
	out, err := exec.CommandContext(ctx, d.lsof, args...).Output()
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if line == "n"+name || strings.HasPrefix(line, "n"+name+" type=") {
			return true
		}
	}
	return false
}

func (d k1Daemon) verify(ctx context.Context) error {
	health, err := d.client.Health(ctx)
	if err != nil || health.Status != "ok" || health.PID != d.cmd.Process.Pid || health.Version != "0.2.0" || health.APIVersion != "v2" {
		return fmt.Errorf("K1 socket does not identify child PID %d: %+v, %v", d.cmd.Process.Pid, health, err)
	}
	if !d.ownsFile(ctx, d.binary, "-d", "txt") || !d.ownsFile(ctx, d.socket, "-U") {
		return fmt.Errorf("K1 child PID %d does not own its pinned binary and socket", health.PID)
	}
	return nil
}

func startK1Daemon(t *testing.T, lsof, root, binary, home, dHome, socket string) (k1Daemon, *[]string) {
	t.Helper()
	d := k1Daemon{lsof: lsof, binary: binary, socket: socket, client: dolgoraev2.NewClient(socket)}
	var ids []string
	d.cmd = exec.Command(binary, "serve", "--home", dHome, "--socket", socket)
	d.cmd.Dir = root
	d.cmd.Env = []string{"HOME=" + home, "DOLGORAE_HOME=" + dHome, "DOLGORAE_CODEX_BIN=" + k1FakeCodex, "PATH=/usr/bin:/bin", "TMPDIR=" + root}
	logPath := filepath.Join(root, "daemon.log")
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	d.cmd.Stdout, d.cmd.Stderr = log, log
	done := make(chan error, 1)
	if err := d.cmd.Start(); err != nil {
		_ = log.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer d.client.CloseIdleConnections()
		const checkTimeout = 5 * time.Second
		select {
		case err := <-done:
			t.Errorf("K1 daemon exited before cleanup: %v", err)
		default:
			verifyCtx, cancelVerify := context.WithTimeout(context.Background(), checkTimeout)
			err := d.verify(verifyCtx)
			cancelVerify()
			if err != nil {
				t.Error(err)
				// Before bind, the direct child still has the exact isolated socket
				// argument. An existing socket must be owned by this child.
				ownsFile := func(path string, selector ...string) bool {
					ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
					defer cancel()
					return d.ownsFile(ctx, path, selector...)
				}
				_, socketErr := os.Lstat(socket)
				if !ownsFile(binary, "-d", "txt") || (!errors.Is(socketErr, os.ErrNotExist) && !ownsFile(socket, "-U")) {
					return
				}
			} else {
				for _, id := range ids {
					closeCtx, stop := context.WithTimeout(context.Background(), checkTimeout)
					snap, err := d.client.CloseSession(closeCtx, id)
					stop()
					if err != nil || snap.Status != "closed" {
						t.Errorf("close K1 session %s: status=%q, error=%v", id, snap.Status, err)
					}
				}
				t.Logf("K1 cleanup closed %d test sessions", len(ids))
			}
			if err := d.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Error(err)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("K1 daemon exit: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("K1 daemon did not exit after SIGTERM")
				_ = d.cmd.Process.Kill()
				<-done
			}
		}
		_, socketErr := os.Lstat(socket)
		socketRemoved := errors.Is(socketErr, os.ErrNotExist)
		if !socketRemoved {
			t.Errorf("K1 socket remained after child exit: %v", socketErr)
		}
		probeCtx, stop := context.WithTimeout(context.Background(), checkTimeout)
		defer stop()
		out, err := exec.CommandContext(probeCtx, lsof, "-t", "+D", root).CombinedOutput()
		var exit *exec.ExitError
		if len(out) != 0 || !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Errorf("K1 isolated process scan: %v %s", err, out)
		} else if socketRemoved {
			t.Logf("K1 daemon PID %d reaped, socket removed, 0 orphans", d.cmd.Process.Pid)
		}
		if t.Failed() {
			if contents, err := os.ReadFile(logPath); err == nil {
				t.Logf("K1 isolated daemon log:\n%s", contents)
			}
		}
	})
	go func() { done <- d.cmd.Wait() }()
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	ready, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		err = d.verify(ready)
		if err == nil {
			t.Logf("K1 daemon serving: PID %d", d.cmd.Process.Pid)
			return d, &ids
		}
		select {
		case exitErr := <-done:
			done <- exitErr
			t.Fatalf("K1 daemon exited before readiness: %v", exitErr)
		case <-ready.Done():
			t.Fatalf("K1 daemon readiness: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}
