package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	appconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/host"
)

type stubServeInspector struct {
	evidence host.ServeEvidence
	err      error
}

func (s stubServeInspector) Inspect(context.Context) (host.ServeEvidence, error) {
	return s.evidence, s.err
}

func commandConfig(t *testing.T) host.Config {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", base)
	return host.Config{DataDirectory: filepath.Join(base, "Gul"), Port: port, DolgoraeExecutable: filepath.Join(base, "missing-provider")}
}

func noDesktop(host.Attachment, func()) error { return errors.New("unexpected desktop launch") }

func TestCommandDispatchRejectsBadInputWithoutCreatingOwner(t *testing.T) {
	for _, test := range []struct {
		args    []string
		message string
	}{
		{[]string{"unknown"}, "serve|launchd-plist|diagnose"},
		{[]string{"serve", "--unknown"}, "flag provided but not defined"},
		{[]string{"launchd-plist"}, "data root must be"},
		{[]string{"diagnose"}, "no Gul owner state"},
	} {
		c := commandConfig(t)
		args := append(test.args, "--data-directory", c.DataDirectory, "--dolgorae-executable", c.DolgoraeExecutable)
		err := runCommand(t.Context(), args, noDesktop)
		if err == nil || !strings.Contains(err.Error(), test.message) {
			t.Fatalf("%v: %v", args, err)
		}
		if _, err := os.Stat(c.DataDirectory); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dispatch wrote owner state: %v", err)
		}
	}
}

func TestRunCommandClearsHaepariCarriersFirst(t *testing.T) {
	t.Setenv("HAEPARI_PARENT_CONTEXT", "inherited-parent")
	t.Setenv("HAEPARI_LOCK_GRANT", "inherited-grant")
	c := commandConfig(t)
	args := []string{"serve", "--unknown", "--data-directory", c.DataDirectory, "--dolgorae-executable", c.DolgoraeExecutable}
	if err := runCommand(t.Context(), args, noDesktop); err == nil {
		t.Fatal("unknown flag accepted")
	}
	for _, name := range []string{"HAEPARI_PARENT_CONTEXT", "HAEPARI_LOCK_GRANT"} {
		if _, present := os.LookupEnv(name); present {
			t.Fatalf("%s survived runCommand", name)
		}
	}
}

func TestRunCommandWithEnvCallsClearCarriers(t *testing.T) {
	cleared := false
	c := commandConfig(t)
	var stderr bytes.Buffer
	env := commandEnv{
		userHomeDir:    func() (string, error) { return filepath.Dir(c.DataDirectory), nil },
		executablePath: func() (string, error) { return "/usr/local/bin/gul", nil },
		lookPath:       func(string) (string, error) { return "", exec.ErrNotFound },
		stdout:         io.Discard,
		stderr:         &stderr,
		clearCarriers:  func() { cleared = true },
	}
	args := []string{"serve", "--unknown", "--data-directory", c.DataDirectory, "--dolgorae-executable", c.DolgoraeExecutable}
	if err := runCommandWithEnv(t.Context(), env, args, noDesktop); err == nil {
		t.Fatal("unknown flag accepted")
	}
	if !cleared {
		t.Fatal("runCommandWithEnv did not call clearCarriers")
	}
}

func TestLaunchdPlistUsesCommandEnvSeam(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, port, logDir := packageDefaults(home)
	for _, dir := range []string{data, logDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, logFile := range []string{"stdout.log", "stderr.log"} {
		if err := os.WriteFile(filepath.Join(logDir, logFile), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	cleared := false
	env := commandEnv{
		userHomeDir:    func() (string, error) { return home, nil },
		executablePath: func() (string, error) { return "/Applications/Gul.app/Contents/MacOS/gul", nil },
		lookPath: func(name string) (string, error) {
			if name == "dolgorae" {
				return "", exec.ErrNotFound
			}
			return "", errors.New("unexpected lookPath: " + name)
		},
		stdout:        &stdout,
		stderr:        &stderr,
		clearCarriers: func() { cleared = true },
	}
	args := []string{"launchd-plist", "--data-directory", data, "--port", strconv.Itoa(port)}
	if err := runCommandWithEnv(t.Context(), env, args, noDesktop); err != nil {
		t.Fatalf("launchd-plist failed: %v (%s)", err, stderr.String())
	}
	if !cleared {
		t.Fatal("launchd-plist did not call clearCarriers")
	}
	if !strings.Contains(stdout.String(), "/Applications/Gul.app/Contents/MacOS/gul") {
		t.Fatalf("launchd-plist did not use injected executablePath: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), data) {
		t.Fatalf("launchd-plist did not use injected data directory: %s", stdout.String())
	}
}

func TestAttachedDesktopClosePreservesHeadlessOwner(t *testing.T) {
	c := commandConfig(t)
	owner := host.New(c)
	if err := owner.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	opened := false
	err := runCommand(t.Context(), []string{"--data-directory", c.DataDirectory}, func(view host.Attachment, closeWindow func()) error {
		opened = true
		if view.Origin != owner.Origin() || len(view.CertificateDER) == 0 {
			t.Fatal("unverified desktop attachment")
		}
		closeWindow()
		return nil
	})
	if err != nil || !opened {
		t.Fatalf("attach/close: %v", err)
	}
	if _, err := host.Verify(t.Context(), c.DataDirectory); err != nil {
		t.Fatalf("window close stopped owner: %v", err)
	}
	if err := host.New(c).Start(t.Context()); !errors.Is(err, host.ErrAlreadyRunning) {
		t.Fatalf("window close released owner lock: %v", err)
	}
	if err := runCommand(t.Context(), []string{"diagnose", "--data-directory", c.DataDirectory}, noDesktop); err != nil {
		t.Fatalf("diagnose owner: %v", err)
	}
	if err := runCommand(t.Context(), []string{"serve", "--data-directory", c.DataDirectory}, noDesktop); !errors.Is(err, host.ErrAlreadyRunning) {
		t.Fatalf("second headless invocation: %v", err)
	}
}

func TestServeCancellationStopsOwnedHost(t *testing.T) {
	c := commandConfig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- runCommand(ctx, []string{"serve", "--data-directory", c.DataDirectory, "--port", strconv.Itoa(c.Port), "--library-port=-1"}, noDesktop)
	}()
	ready := false
	for !ready {
		if _, err := host.Verify(ctx, c.DataDirectory); err == nil {
			ready = true
			break
		}
		select {
		case err := <-result:
			t.Fatalf("serve ended before readiness: %v", err)
		case <-ctx.Done():
			t.Fatal("serve readiness timed out")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("serve cancel: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("serve drain timed out")
	}
	if _, err := host.Verify(t.Context(), c.DataDirectory); !errors.Is(err, host.ErrUnverifiedOwner) {
		t.Fatalf("stopped owner still healthy: %v", err)
	}
	next := host.New(c)
	if err := next.Start(t.Context()); err != nil {
		t.Fatalf("serve retained released lock: %v", err)
	}
	if err := next.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestOwnedDesktopCloseDrainsHost(t *testing.T) {
	c := commandConfig(t)
	opened := false
	err := runCommand(t.Context(), []string{"--data-directory", c.DataDirectory, "--port", strconv.Itoa(c.Port), "--library-port=-1"}, func(view host.Attachment, closeWindow func()) error {
		opened = true
		if _, err := host.Verify(t.Context(), c.DataDirectory); err != nil {
			t.Fatalf("desktop owner unverified: %v", err)
		}
		closeWindow()
		return nil
	})
	if err != nil || !opened {
		t.Fatalf("owned desktop close: %v", err)
	}
	if _, err := host.Verify(t.Context(), c.DataDirectory); !errors.Is(err, host.ErrUnverifiedOwner) {
		t.Fatalf("owned desktop did not drain: %v", err)
	}
	next := host.New(c)
	if err := next.Start(t.Context()); err != nil {
		t.Fatalf("owned desktop retained lock: %v", err)
	}
	if err := next.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnoseSeparatesInvalidPathAndUnsafeState(t *testing.T) {
	if err := runCommand(t.Context(), []string{"diagnose", "--data-directory", "Gul"}, noDesktop); err == nil || !strings.Contains(err.Error(), "absolute and clean") {
		t.Fatalf("invalid input misclassified: %v", err)
	}
	c := commandConfig(t)
	if err := os.Mkdir(c.DataDirectory, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(c.DataDirectory, 0755); err != nil {
		t.Fatal(err)
	}
	if err := runCommand(t.Context(), []string{"diagnose", "--data-directory", c.DataDirectory}, noDesktop); !errors.Is(err, host.ErrUnsafeState) {
		t.Fatalf("unsafe state misclassified: %v", err)
	}
}

func TestLibraryPortDevelopmentIsolation(t *testing.T) {
	if got := defaultLibraryPort(false); got != 17426 {
		t.Fatalf("Gul-dev Library port = %d", got)
	}
	if got := defaultLibraryPort(true); got != host.DefaultLibraryPort {
		t.Fatalf("Gul Library port = %d", got)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	data, _, _ := commandDefaults(home, false)
	if err := guardDevelopment(home, data, host.DefaultLibraryPort, false); !errors.Is(err, errDevelopmentState) {
		t.Fatalf("development accepted the production Library port as its HTTPS port: %v", err)
	}
	if err := guardDevelopment(home, data, defaultLibraryPort(false), false); err != nil {
		t.Fatalf("development rejected its Library port: %v", err)
	}
	if !releaseBuild {
		err := runCommand(t.Context(), []string{"diagnose", "--library-port", strconv.Itoa(host.DefaultLibraryPort)}, noDesktop)
		if !errors.Is(err, errDevelopmentState) {
			t.Fatalf("development accepted the production Library override: %v", err)
		}
	}
}

func captureDiagnoseJSON(t *testing.T, args []string) (diagnoseReport, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	env := defaultCommandEnv()
	env.stdout = &stdout
	env.stderr = &stderr
	cmdErr := runCommandWithEnv(t.Context(), env, args, noDesktop)
	var rep diagnoseReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("diagnose --json output=%q stderr=%q unmarshal err=%v", stdout.String(), stderr.String(), err)
	}
	return rep, cmdErr
}

func TestRunDiagnoseJSONFiveStateSeparation(t *testing.T) {
	// Isolate PATH upfront so host-installed Tailscale never flakes unbound/local subcases.
	t.Setenv("PATH", t.TempDir())
	c := commandConfig(t)
	// 1. Unbound / unconfigured JSON separates bound from local_delivery/remote_verified via not_tested
	// and truthfully marks effective runtime config as unknown.
	rep, err := captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory})
	if err == nil || rep.Schema != "gul.diagnose/v1" || rep.OK {
		t.Fatalf("unbound diagnose = %+v, err=%v", rep, err)
	}
	if rep.Configured.Status != "unconfigured" || rep.Configured.EffectiveState != "unknown" || rep.Bound.Status != "not_bound" || rep.LocalDelivery.Status != "not_tested" || rep.Remote.Status != "not_tested" {
		t.Fatalf("unexpected unbound breakdown: %+v", rep)
	}
	if strings.Join(rep.NotTested, ",") != "local_delivery,remote_verified" {
		t.Fatalf("unexpected not_tested: %v", rep.NotTested)
	}

	// 2a. FlagOverrides["port"] overrides saved.Port -> RestartRequired MUST stay false when only port differs.
	savedPort := c.Port + 1
	c.FlagOverrides = map[string]bool{"port": true}
	h := host.New(c)
	if err := h.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Stop(context.Background()) })
	store, err := appconfig.Open(c.DataDirectory, appconfig.Record{Port: savedPort, DolgoraeExecutable: c.DolgoraeExecutable})
	if err != nil {
		t.Fatal(err)
	}
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory})
	if err != nil {
		t.Fatalf("bound diagnose failed: %v (%+v)", err, rep)
	}
	if !rep.OK || rep.Configured.Status != "configured" || rep.Configured.EffectiveState != "observed" {
		t.Fatalf("unexpected configured state: %+v", rep.Configured)
	}
	if rep.Configured.SavedPort != savedPort || rep.Configured.EffectivePort != c.Port || rep.Configured.RestartRequired || rep.Configured.RemoteEnabled {
		t.Fatalf("flag-overridden port should not trigger restart_required: %+v", rep.Configured)
	}
	if len(rep.Configured.FlagOverrides) != 1 || rep.Configured.FlagOverrides[0] != "port" {
		t.Fatalf("missing port flag override from running host: %v", rep.Configured.FlagOverrides)
	}

	// 2b. Editing un-overridden tailnet_host without restarting sets RestartRequired=true while preserving live remote_enabled=false.
	cur, err := store.Get()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(cur.Revision, func(r *appconfig.Record) error {
		r.TailnetHost = "stale.tail123.ts.net:443"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory})
	if err != nil {
		t.Fatalf("bound diagnose with pending tailnet change failed: %v (%+v)", err, rep)
	}
	if !rep.OK || !rep.Configured.RestartRequired || rep.Configured.RemoteEnabled {
		t.Fatalf("pending tailnet change not reflected cleanly: %+v", rep.Configured)
	}
	if rep.Bound.Status != "bound" || rep.LocalDelivery.Status != "verified" {
		t.Fatalf("unexpected bound/local_delivery: %+v / %+v", rep.Bound, rep.LocalDelivery)
	}
	if rep.Remote.Status != "not_tested" || len(rep.NotTested) != 1 || rep.NotTested[0] != "remote_verified" {
		t.Fatalf("unexpected disabled remote state: %+v / %v", rep.Remote, rep.NotTested)
	}

	// 2c. Explicit --tailnet-host target when running owner has remote OFF MUST fail (R03).
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory, "--tailnet-host", "stale.tail123.ts.net:443"})
	if err == nil || rep.OK || rep.Remote.Status != "failed" || rep.Remote.Reason != "owner_remote_disabled" {
		t.Fatalf("explicit --tailnet-host against disabled owner did not fail cleanly: %+v err=%v", rep, err)
	}

	// 2d. R21: Changing DolgoraeExecutable in config.json without --dolgorae-executable flag sets RestartRequired=true with zero leaked paths.
	cur, err = store.Get()
	if err != nil {
		t.Fatal(err)
	}
	otherExec := filepath.Join(filepath.Dir(c.DataDirectory), "other-dolgorae-canary")
	if _, err := store.Update(cur.Revision, func(r *appconfig.Record) error {
		r.TailnetHost = ""
		r.DolgoraeExecutable = otherExec
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory})
	if err != nil {
		t.Fatalf("bound diagnose with pending executable change failed: %v (%+v)", err, rep)
	}
	if !rep.OK || !rep.Configured.RestartRequired {
		t.Fatalf("DolgoraeExecutable drift did not trigger restart_required: %+v", rep.Configured)
	}
	encodedRep, _ := json.Marshal(rep)
	if strings.Contains(string(encodedRep), "other-dolgorae-canary") {
		t.Fatalf("diagnose leaked DolgoraeExecutable path: %s", string(encodedRep))
	}

	// 2e. R21: Clean SettingsInitial/SettingsEffective + real Manager (empty DolgoraeSocket) reports restart_required=false;
	// editing DolgoraeSocket in config.json without --dolgorae-socket flips restart_required=true with zero leaked paths.
	dc := commandConfig(t)
	dcInitial := appconfig.Record{Port: dc.Port, DolgoraeExecutable: dc.DolgoraeExecutable}
	dc.SettingsInitial = &dcInitial
	dc.SettingsEffective = dcInitial
	dh := host.New(dc)
	if err := dh.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dh.Stop(context.Background()) })
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", dc.DataDirectory})
	if err != nil {
		t.Fatalf("clean SettingsEffective diagnose failed: %v (%+v)", err, rep)
	}
	if !rep.OK || rep.Configured.RestartRequired {
		t.Fatalf("clean default startup falsely reported restart_required: %+v", rep.Configured)
	}
	dcStore, err := appconfig.Open(dc.DataDirectory, dcInitial)
	if err != nil {
		t.Fatal(err)
	}
	dcCur, err := dcStore.Get()
	if err != nil {
		t.Fatal(err)
	}
	otherSocket := filepath.Join(filepath.Dir(dc.DataDirectory), "other-dolgorae-sock")
	if _, err := dcStore.Update(dcCur.Revision, func(r *appconfig.Record) error {
		r.DolgoraeSocket = otherSocket
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", dc.DataDirectory})
	if err != nil {
		t.Fatalf("diagnose with pending DolgoraeSocket drift failed: %v (%+v)", err, rep)
	}
	if !rep.OK || !rep.Configured.RestartRequired {
		t.Fatalf("DolgoraeSocket drift did not trigger restart_required: %+v", rep.Configured)
	}
	encodedSocketRep, _ := json.Marshal(rep)
	if strings.Contains(string(encodedSocketRep), "other-dolgorae-sock") {
		t.Fatalf("diagnose leaked DolgoraeSocket path: %s", string(encodedSocketRep))
	}

	// 3. Corrupt config.json MUST report configured.status="invalid" and ok=false (R04).
	if err := os.WriteFile(filepath.Join(c.DataDirectory, "config.json"), []byte("{not-json"), 0600); err != nil {
		t.Fatal(err)
	}
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory})
	if err == nil || rep.OK || rep.Configured.Status != "invalid" {
		t.Fatalf("corrupt config.json = %+v, err=%v", rep, err)
	}

	// 4. Bound owner whose local TLS delivery fails MUST report bound + local_delivery=failed, not not_bound.
	if err := os.WriteFile(filepath.Join(c.DataDirectory, "localhost.pem"), []byte("corrupt-pem"), 0600); err != nil {
		t.Fatal(err)
	}
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", c.DataDirectory})
	if err == nil || rep.OK {
		t.Fatalf("expected failed diagnose on broken local delivery, got ok=%v err=%v", rep.OK, err)
	}
	if rep.Bound.Status != "bound" || rep.LocalDelivery.Status != "failed" || rep.Remote.Status != "not_tested" {
		t.Fatalf("broken local delivery misclassified: %+v", rep)
	}
	if strings.Join(rep.NotTested, ",") != "remote_verified" {
		t.Fatalf("unexpected not_tested on local delivery failure: %v", rep.NotTested)
	}

	// 5. R01 hardening: Running owner with remote enabled whose own gate blocks Serve STILL fails diagnose --json
	// even when standalone `tailscale` CLI on PATH reports a passing Serve snapshot!
	binDir := t.TempDir()
	stubTailscale := filepath.Join(binDir, "tailscale")
	stubScript := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  version) echo '{\"majorMinorPatch\":\"1.102.4\",\"gitCommit\":\"3caf7d9e7dcaba589cfc58beda596929733e4fea\",\"long\":\"1.102.4-t3caf7d9e7-g084ee3b64\",\"daemonLong\":\"1.102.4-t3caf7d9e7-g084ee3b64\"}' ;;\n" +
		"  status) echo '{\"BackendState\":\"Running\",\"Self\":{\"Online\":true,\"DNSName\":\"blocked.tail123.ts.net.\",\"TailscaleIPs\":[\"100.64.0.1\"]}}' ;;\n" +
		"  serve) echo '{\"TCP\":{\"443\":{\"HTTPS\":true}},\"Web\":{\"blocked.tail123.ts.net:443\":{\"Handlers\":{\"/\":{\"Proxy\":\"https+insecure://127.0.0.1:" + "'\"$GUL_TEST_PORT\"'\"}}}}}' ;;\n" +
		"esac\n"
	rc := commandConfig(t)
	rc.TailnetHost = "blocked.tail123.ts.net:443"
	stubScript = strings.ReplaceAll(stubScript, "'\"$GUL_TEST_PORT\"'", strconv.Itoa(rc.Port))
	if err := os.WriteFile(stubTailscale, []byte(stubScript), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	rh := host.New(rc)
	if err := rh.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rh.Stop(context.Background()) })
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", rc.DataDirectory})
	if err == nil || rep.OK || rep.Remote.Status != "failed" || !rep.Configured.RemoteEnabled {
		t.Fatalf("blocked owner remote gate must override passing CLI probe: %+v, err=%v", rep, err)
	}

	// 6. R20: Disabled owner that observed stale Serve preserves remote_verified="failed" even when `tailscale` CLI is missing.
	t.Setenv("PATH", t.TempDir())
	sc := commandConfig(t)
	sc.ServeInspector = stubServeInspector{
		evidence: host.ServeEvidence{
			Complete:      true,
			NodeAddresses: []netip.Addr{netip.MustParseAddr("100.64.0.1")},
			Status:        []byte(`{"TCP":{"443":{"HTTPS":true}},"Web":{"stale.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:` + strconv.Itoa(sc.Port) + `"}}}}}`),
		},
	}
	sh := host.New(sc)
	if err := sh.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sh.Stop(context.Background()) })
	rep, err = captureDiagnoseJSON(t, []string{"diagnose", "--json", "--data-directory", sc.DataDirectory})
	if err == nil || rep.OK || rep.Remote.Status != "failed" || rep.Remote.Reason != "stale_serve_when_disabled" {
		t.Fatalf("disabled owner unsafe Serve lost when tailscale CLI absent: %+v, err=%v", rep, err)
	}
}

func TestValidateConfiguredPortRejectsDevLibraryCollisions(t *testing.T) {
	if code, ok := validateConfiguredPort(host.DefaultLibraryPort, 0, true); !ok || code != "" {
		t.Fatalf("release disabled library port (--library-port=0) blocked %d: (%q, %v)", host.DefaultLibraryPort, code, ok)
	}
	if code, ok := validateConfiguredPort(host.DefaultLibraryPort, host.DefaultLibraryPort, true); ok || code != "library_port_conflict" {
		t.Fatalf("release active library port %d collision allowed: (%q, %v)", host.DefaultLibraryPort, code, ok)
	}
	if code, ok := validateConfiguredPort(18999, 18999, true); ok || code != "library_port_conflict" {
		t.Fatalf("release custom active library port collision allowed: (%q, %v)", code, ok)
	}
	if code, ok := validateConfiguredPort(18999, 18999, false); ok || code != "library_port_conflict" {
		t.Fatalf("dev active library port collision allowed: (%q, %v)", code, ok)
	}
	if code, ok := validateConfiguredPort(17426, 17426, false); ok || code != "library_port_conflict" {
		t.Fatalf("dev default library port collision allowed: (%q, %v)", code, ok)
	}
	for _, reserved := range []int{host.DefaultPort, host.DefaultLibraryPort} {
		if code, ok := validateConfiguredPort(reserved, 18999, false); ok || code != "reserved_port" {
			t.Fatalf("dev reserved port %d allowed: (%q, %v)", reserved, code, ok)
		}
	}
	if code, ok := validateConfiguredPort(17424, 17426, false); !ok || code != "" {
		t.Fatalf("allowed dev port rejected: (%q, %v)", code, ok)
	}
	if _, ok := validateConfiguredPort(host.DefaultPort, 0, true); !ok {
		t.Fatal("release build rejected default port")
	}
}
