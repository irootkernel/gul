//go:build unix

package host

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const haeryongK8BinaryPin = "sha256:58cac8de865d04c8fbdd7d115b81adf2d0b80e5384e86c7872aa37a8e9e17c05"

// TestHaeryongK8WikiManagerLive verifies Gul's Gate K8 contract handshake,
// Mac-local EPIC-012 Wiki Manager reads/errors, AI-disabled run-admission gate,
// and fail-closed Remote 403 boundary against the isolated Gate K8 haeryong binary.
func TestHaeryongK8WikiManagerLive(t *testing.T) {
	if os.Getenv("GUL_E32_LIVE_HAERYONG") != "1" {
		t.Skip("set GUL_E32_LIVE_HAERYONG=1 to run live isolated Gate K8 Haeryong Wiki Manager verification")
	}
	binPath := os.Getenv("GUL_E32_HAERYONG_BIN")
	if binPath == "" {
		abs, err := filepath.Abs(filepath.Join("..", "..", "..", ".producer-packets", "init08-bins", "haeryong-epic012", "haeryong"))
		if err != nil {
			t.Fatal(err)
		}
		binPath = abs
	}
	rawBin, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("read Gate K8 haeryong binary %s: %v", binPath, err)
	}
	if got := contracts.RawDigest(rawBin); got != haeryongK8BinaryPin {
		t.Fatalf("Gate K8 haeryong binary digest = %s, want %s", got, haeryongK8BinaryPin)
	}

	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	realOriginState := filepath.Join(account.HomeDir, "Library", "Application Support", "Haeryong", "origin-state")
	beforeInfo, beforeErr := os.Stat(realOriginState)
	t.Cleanup(func() {
		afterInfo, afterErr := os.Stat(realOriginState)
		if (beforeErr == nil) != (afterErr == nil) ||
			(beforeErr == nil && !reflect.DeepEqual(beforeInfo.ModTime(), afterInfo.ModTime())) {
			t.Error("real user Haeryong origin-state changed")
		}
	})

	root, err := os.MkdirTemp("/tmp", "gul-e32-k8-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "h")
	dataDir := filepath.Join(root, "d")
	for _, dir := range []string{home, dataDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	env := []string{
		"PATH=/usr/bin:/bin",
		"HOME=" + home,
		"CFFIXED_USER_HOME=" + home,
		"TMPDIR=" + root,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "xdg-cfg"),
		"XDG_DATA_HOME=" + filepath.Join(home, "xdg-data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "xdg-cache"),
	}
	initCtx, initCancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer initCancel()
	initCmd := exec.CommandContext(initCtx, binPath, "init", "--profile", "e32", "--data-dir", dataDir, "--json", "--no-input")
	initCmd.Dir = root
	initCmd.Env = env
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("haeryong init failed: %v\n%s", err, out)
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	logFile, err := os.Create(filepath.Join(root, "haeryong.log"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := exec.Command(binPath, "daemon", "run", "--port", strconv.Itoa(port), "--profile", "e32", "--data-dir", dataDir, "--json", "--no-input")
	daemon.Dir = root
	daemon.Env = env
	daemon.Stdout, daemon.Stderr = logFile, logFile
	daemon.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := daemon.Start(); err != nil {
		_ = logFile.Close()
		t.Fatalf("start Gate K8 haeryong: %v", err)
	}
	_ = logFile.Close()
	var exitErr error
	done := make(chan struct{})
	go func() {
		exitErr = daemon.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		select {
		case <-done:
			return
		default:
		}
		_ = syscall.Kill(-daemon.Process.Pid, syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			_ = syscall.Kill(-daemon.Process.Pid, syscall.SIGKILL)
			<-done
		}
	})

	sock := filepath.Join(dataDir, "cockpit", "api.sock")
	waitCtx, waitCancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer waitCancel()
	for {
		if info, lerr := os.Lstat(sock); lerr == nil && info.Mode()&os.ModeSocket != 0 {
			if conn, derr := (&net.Dialer{Timeout: 250 * time.Millisecond}).Dial("unix", sock); derr == nil {
				_ = conn.Close()
				break
			}
		}
		select {
		case <-done:
			rawLog, _ := os.ReadFile(filepath.Join(root, "haeryong.log"))
			t.Fatalf("haeryong exited early: %v\n%s", exitErr, rawLog)
		case <-waitCtx.Done():
			rawLog, _ := os.ReadFile(filepath.Join(root, "haeryong.log"))
			t.Fatalf("haeryong socket not ready: %s", rawLog)
		case <-time.After(30 * time.Millisecond):
		}
	}

	tool := domain.ToolRegistration{
		ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: dataDir, Profile: "e32"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin},
	}
	reg, err := serviceclient.HaeryongK2Registration(tool)
	if err != nil {
		t.Fatalf("HaeryongK2Registration: %v", err)
	}
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatalf("Gate K8 UDS handshake failed: %v", err)
	}
	defer client.CloseIdleConnections()

	routes := router.New(func(context.Context, domain.ToolID, string, bool) (router.Target, error) {
		return router.Target{Registration: tool, Service: client, Policies: router.HaeryongLibraryPolicies()}, nil
	})

	mkAccess := func(ingress router.Ingress, stepUp time.Time) router.Access {
		return router.Access{
			Ingress:     ingress,
			ShellOrigin: "https://127.0.0.1:17423",
			Current: func(context.Context) (router.Identity, error) {
				return router.Identity{
					SubjectID:    "e32-live-subject",
					PrincipalRef: "gul-session:1234567890abcdef",
					StepUpAt:     stepUp,
				}, nil
			},
		}
	}

	// 1. ConsoleIdentity reports local_ingress accurately.
	localID, fail := routes.ConsoleIdentity(t.Context(), mkAccess(router.Local, time.Time{}), "")
	if fail != nil || !localID.LocalIngress {
		t.Fatalf("Local ConsoleIdentity: id=%+v fail=%+v", localID, fail)
	}
	remoteID, fail := routes.ConsoleIdentity(t.Context(), mkAccess(router.Remote, time.Time{}), "")
	if fail != nil || remoteID.LocalIngress {
		t.Fatalf("Remote ConsoleIdentity: id=%+v fail=%+v", remoteID, fail)
	}

	// 2. Mac-local reads succeed on both Local and Desktop ingresses against live K8.
	for _, ing := range []router.Ingress{router.Local, router.Desktop} {
		acc := mkAccess(ing, time.Time{})
		prov, fail := routes.LibraryManager(t.Context(), acc, "GetProviders", router.LibraryManagerRequest{})
		if fail != nil || prov.Status != http.StatusOK {
			t.Fatalf("GetProviders (%s): status=%d fail=%+v", ing, prov.Status, fail)
		}
		var provDoc map[string]any
		if err := json.Unmarshal(prov.Data, &provDoc); err != nil || provDoc["ai_enabled"] != false {
			t.Fatalf("unexpected live providers payload: %s (%v)", prov.Data, err)
		}
		pers, fail := routes.LibraryManager(t.Context(), acc, "GetPersonas", router.LibraryManagerRequest{})
		if fail != nil || pers.Status != http.StatusOK || !strings.Contains(string(pers.Data), `"role_contracts"`) {
			t.Fatalf("GetPersonas (%s): data=%s fail=%+v", ing, pers.Data, fail)
		}
		for _, listAct := range []string{"ListRuns", "ListProposals", "ListNotes"} {
			res, fail := routes.LibraryManager(t.Context(), acc, listAct, router.LibraryManagerRequest{})
			if fail != nil || res.Status != http.StatusOK || !strings.Contains(string(res.Data), `"items":[]`) {
				t.Fatalf("%s (%s): data=%s fail=%+v", listAct, ing, res.Data, fail)
			}
		}
	}

	// 3. Live 3-field NOT_FOUND error classification on missing note / proposal / audit.
	missingID := uuid.NewString()
	localAcc := mkAccess(router.Local, time.Now())
	for _, tc := range []struct {
		action string
		req    router.LibraryManagerRequest
	}{
		{"GetNote", router.LibraryManagerRequest{NoteID: missingID}},
		{"GetProposal", router.LibraryManagerRequest{ProposalID: missingID}},
		{"DeleteNote", router.LibraryManagerRequest{NoteID: missingID, Confirmed: new(true)}},
	} {
		_, fail := routes.LibraryManager(t.Context(), localAcc, tc.action, tc.req)
		if fail == nil || fail.Status != http.StatusNotFound || fail.Error.Code != "NOT_FOUND" {
			t.Fatalf("live %s missing record expected 404 NOT_FOUND, got %+v", tc.action, fail)
		}
	}

	// 4. AdmitRun fails closed with 503 FEATURE_NOT_READY when ai.enabled=false.
	_, fail = routes.LibraryManager(t.Context(), localAcc, "AdmitRun", router.LibraryManagerRequest{
		IncludeLibrary: true, Key: uuid.NewString(), Confirmed: new(true),
	})
	if fail == nil || fail.Status != http.StatusServiceUnavailable || fail.Error.Code != "FEATURE_NOT_READY" {
		t.Fatalf("live AdmitRun expected 503 FEATURE_NOT_READY, got %+v", fail)
	}

	// 5. Remote ingress fails closed with 403 DENIED across all manager actions.
	remoteAcc := mkAccess(router.Remote, time.Now())
	for _, action := range []string{
		"GetProviders", "GetPersonas", "ListRuns", "GetAttemptAudit",
		"ListProposals", "GetProposal", "ListNotes", "GetNote",
		"AdmitRun", "ApproveProposal", "DeleteNote", "GetOperationOutcome",
	} {
		_, fail := routes.LibraryManager(t.Context(), remoteAcc, action, router.LibraryManagerRequest{})
		if fail == nil || fail.Status != http.StatusForbidden {
			t.Fatalf("remote %s expected 403, got %+v", action, fail)
		}
	}
}
