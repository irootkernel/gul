package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	appconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/deployment"
	"github.com/rootkernel/gul/internal/desktop"
	"github.com/rootkernel/gul/internal/host"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return runCommand(ctx, args, func(view host.Attachment, onClose func()) error {
		return (desktop.WailsHost{
			URL:               view.Origin,
			CertificateDER:    view.CertificateDER,
			SetupCredential:   view.SetupCredential,
			DesktopCredential: view.DesktopCredential,
			LibraryOrigin:     view.LibraryOrigin,
		}).RunContext(ctx, onClose)
	})
}

type commandEnv struct {
	userHomeDir       func() (string, error)
	executablePath    func() (string, error)
	lookPath          func(string) (string, error)
	stdout            io.Writer
	stderr            io.Writer
	clearCarriers     func()
	checkTailnetState func(context.Context, string, string, uint16) host.TailnetDiagnostic
}

func defaultCommandEnv() commandEnv {
	return commandEnv{
		userHomeDir:       os.UserHomeDir,
		executablePath:    os.Executable,
		lookPath:          exec.LookPath,
		stdout:            os.Stdout,
		stderr:            os.Stderr,
		clearCarriers:     host.ClearHaepariCarriers,
		checkTailnetState: host.CheckTailnetState,
	}
}

func (e commandEnv) normalized() commandEnv {
	d := defaultCommandEnv()
	if e.userHomeDir == nil {
		e.userHomeDir = d.userHomeDir
	}
	if e.executablePath == nil {
		e.executablePath = d.executablePath
	}
	if e.lookPath == nil {
		e.lookPath = d.lookPath
	}
	if e.stdout == nil {
		e.stdout = d.stdout
	}
	if e.stderr == nil {
		e.stderr = d.stderr
	}
	if e.clearCarriers == nil {
		e.clearCarriers = d.clearCarriers
	}
	if e.checkTailnetState == nil {
		e.checkTailnetState = d.checkTailnetState
	}
	return e
}

func runCommand(ctx context.Context, args []string, openDesktop func(host.Attachment, func()) error) (result error) {
	return runCommandWithEnv(ctx, defaultCommandEnv(), args, openDesktop)
}

func runCommandWithEnv(ctx context.Context, env commandEnv, args []string, openDesktop func(host.Attachment, func()) error) (result error) {
	env = env.normalized()
	env.clearCarriers()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	mode := "desktop"
	if len(args) > 0 && (args[0] == "serve" || args[0] == "launchd-plist" || args[0] == "diagnose") {
		mode = args[0]
		args = args[1:]
	}
	home, e := env.userHomeDir()
	if e != nil {
		return errors.New("Gul home directory unavailable")
	}
	if packageChannel != "production" && packageChannel != "candidate" {
		return errors.New("unknown Gul package channel")
	}
	root, defaultPort, logDirectory := packageDefaults(home)
	flags := flag.NewFlagSet("gul", flag.ContinueOnError)
	flags.SetOutput(env.stderr)
	data := flags.String("data-directory", root, "absolute protected Gul data directory")
	port := flags.Int("port", defaultPort, "fixed loopback HTTPS port")
	libraryPort := flags.Int("library-port", defaultLibraryPort(releaseBuild), "loopback HTTP port for the native Library shell")
	tailnet := flags.String("tailnet-host", "", "expected tailnet DNS name and HTTPS port")
	executable := flags.String("dolgorae-executable", "", "optional Dolgorae v2 executable for detached auto-start")
	socketPath := flags.String("dolgorae-socket", "", "Dolgorae v2 Unix domain socket path (defaults to ~/.dolgorae/run/dolgorae.sock)")
	providerHome := flags.String("provider-home", "", "optional Dolgorae v2 home directory")
	jsonOutput := flags.Bool("json", false, "emit machine-readable JSON diagnostics (diagnose mode only)")
	var roots, policies repeatedStrings
	flags.Var(&roots, "workspace-root", "approved absolute Workspace root; may repeat")
	flags.Var(&policies, "policy", "approved launch policy; may repeat")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if *jsonOutput && mode != "diagnose" {
		return errors.New("--json is only supported with gul diagnose")
	}
	if flags.NArg() != 0 {
		return errors.New("usage: gul [serve|launchd-plist|diagnose] [--json] [--data-directory PATH] [--port PORT] [--library-port PORT] [--tailnet-host HOST:PORT] [--dolgorae-socket PATH] [--dolgorae-executable PATH] [--provider-home PATH] [--workspace-root PATH ...] [--policy NAME ...]")
	}
	if !filepath.IsAbs(*data) || filepath.Clean(*data) != *data {
		return errors.New("Gul data directory must be absolute and clean")
	}
	if e := guardDevelopment(home, *data, *port, releaseBuild); e != nil {
		return e
	}
	if !releaseBuild && *libraryPort != -1 && *libraryPort != 0 && !developmentPortAllowed(*libraryPort) {
		return errDevelopmentState
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	initial := appconfig.Record{
		Schema:             appconfig.Schema,
		Revision:           1,
		Port:               *port,
		TailnetHost:        *tailnet,
		DolgoraeExecutable: *executable,
		DolgoraeSocket:     *socketPath,
		WorkspaceRoots:     roots,
		Policies:           policies,
		Defaults:           appconfig.Defaults{EnterToSend: true},
	}
	saved, configErr := initial, error(nil)
	if mode != "diagnose" {
		saved, configErr = appconfig.Load(*data)
	}
	if errors.Is(configErr, os.ErrNotExist) {
		saved = initial
	} else if configErr != nil {
		return configErr
	}
	effective := appconfig.Effective(saved, initial, explicit)
	*port, *tailnet, *executable, *socketPath = effective.Port, effective.TailnetHost, effective.DolgoraeExecutable, effective.DolgoraeSocket
	roots, policies = repeatedStrings(effective.WorkspaceRoots), repeatedStrings(effective.Policies)
	if e := guardDevelopment(home, *data, *port, releaseBuild); e != nil {
		return e
	}
	if *data != root {
		logDirectory = filepath.Join(*data, "logs")
	}
	if mode == "launchd-plist" {
		enabled, autoStart := effective.DolgoraeMode()
		if enabled && autoStart && *executable == "" && *socketPath == "" {
			if found, err := env.lookPath("dolgorae"); err == nil {
				*executable, _ = filepath.Abs(found)
			}
		}
		binary, e := env.executablePath()
		if e != nil {
			return e
		}
		plist, e := deployment.RenderLaunchdPlist(deployment.LaunchdConfig{
			Home:               home,
			BinaryPath:         binary,
			DataRoot:           *data,
			Port:               *port,
			TailnetHost:        *tailnet,
			DolgoraeExecutable: *executable,
			WorkspaceRoots:     roots,
			Policies:           policies,
			LogDirectory:       logDirectory,
			Development:        !releaseBuild,
			ExplicitFlags:      explicit,
		})
		if e != nil {
			return e
		}
		_, e = env.stdout.Write(plist)
		return e
	}
	if mode == "diagnose" {
		return runDiagnoseWithEnv(ctx, env, *data, initial, explicit, *jsonOutput)
	}
	hostConfig := host.Config{
		SettingsInitial:   &saved,
		SettingsEffective: effective,
		FlagOverrides:     explicit,
		ValidatePort: func(candidate int) (string, bool) {
			return validateConfiguredPort(candidate, *libraryPort, releaseBuild)
		},
		DataDirectory:      *data,
		Port:               *port,
		LibraryPort:        *libraryPort,
		TailnetHost:        *tailnet,
		DolgoraeExecutable: *executable,
		DolgoraeSocket:     *socketPath,
		ProviderHome:       *providerHome,
		WorkspaceRoots:     roots,
		Policies:           policies,
		ServeInspector:     host.TailscaleInspector{HostPort: *tailnet, LoopbackPort: uint16(*port)},
		LogDirectory:       logDirectory,
	}
	if mode == "desktop" {
		hostConfig.DirectoryPicker = desktop.WailsDirectoryPicker{}
		hostConfig.FilePicker = desktop.WailsFilePicker{}
		libraryPicker := &desktop.WailsLibraryPicker{}
		hostConfig.LibraryImportPicker = libraryPicker
		hostConfig.LibrarySavePicker = libraryPicker
	}
	h := host.New(hostConfig)
	e = h.Start(ctx)
	owned := e == nil
	if e != nil && (mode == "serve" || !errors.Is(e, host.ErrAlreadyRunning)) {
		return e
	}
	if owned {
		defer func() {
			stop, c := context.WithTimeout(context.Background(), 10*time.Second)
			defer c()
			result = errors.Join(result, h.Stop(stop))
		}()
	}
	if mode == "serve" {
		e = h.Wait(ctx)
		if errors.Is(e, context.Canceled) {
			return nil
		}
		return e
	}
	view, e := host.Attach(ctx, *data)
	if e != nil {
		return e
	}
	return openDesktop(view, cancel)
}

type repeatedStrings []string

func (s *repeatedStrings) String() string         { return fmt.Sprint([]string(*s)) }
func (s *repeatedStrings) Set(value string) error { *s = append(*s, value); return nil }

type diagnoseConfigured struct {
	Status               string   `json:"status"`
	EffectiveState       string   `json:"effective_state,omitempty"`
	SavedPort            int      `json:"saved_port,omitempty"`
	EffectivePort        int      `json:"effective_port,omitempty"`
	SavedTailnetHost     string   `json:"saved_tailnet_host"`
	EffectiveTailnetHost string   `json:"effective_tailnet_host"`
	RemoteEnabled        bool     `json:"remote_enabled"`
	RestartRequired      bool     `json:"restart_required"`
	FlagOverrides        []string `json:"flag_overrides"`
}

type diagnoseBound struct {
	Status string `json:"status"`
	Origin string `json:"origin,omitempty"`
	Port   uint16 `json:"port,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type diagnoseLocalDelivery struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type diagnoseRemoteVerified struct {
	Status           string `json:"status"`
	TailscaleVersion string `json:"tailscale_version,omitempty"`
	Reason           string `json:"reason,omitempty"`
}

type diagnoseReport struct {
	Schema        string                 `json:"schema"`
	OK            bool                   `json:"ok"`
	Configured    diagnoseConfigured     `json:"configured"`
	Bound         diagnoseBound          `json:"bound"`
	LocalDelivery diagnoseLocalDelivery  `json:"local_delivery"`
	Remote        diagnoseRemoteVerified `json:"remote_verified"`
	NotTested     []string               `json:"not_tested"`
}

func validateConfiguredPort(candidate, libraryPort int, release bool) (string, bool) {
	if candidate <= 0 || candidate > 65535 {
		return "invalid_port", false
	}
	if libraryPort > 0 && candidate == libraryPort {
		return "library_port_conflict", false
	}
	if !release && !developmentPortAllowed(candidate) {
		return "reserved_port", false
	}
	return "", true
}

func runDiagnose(ctx context.Context, dataDir string, initial appconfig.Record, explicit map[string]bool, jsonOut bool) error {
	return runDiagnoseWithEnv(ctx, defaultCommandEnv(), dataDir, initial, explicit, jsonOut)
}

func runDiagnoseWithEnv(ctx context.Context, env commandEnv, dataDir string, initial appconfig.Record, explicit map[string]bool, jsonOut bool) error {
	env = env.normalized()
	configured := diagnoseConfigured{
		Status:         "unconfigured",
		EffectiveState: "unknown",
		FlagOverrides:  []string{},
	}
	for _, key := range []string{"port", "tailnet-host", "dolgorae-executable", "dolgorae-socket", "workspace-root", "policy"} {
		if explicit[key] {
			configured.FlagOverrides = append(configured.FlagOverrides, key)
		}
	}
	saved, configErr := appconfig.Load(dataDir)
	switch {
	case configErr == nil:
		configured.Status = "configured"
		configured.SavedPort = saved.Port
		configured.SavedTailnetHost = saved.TailnetHost
	case errors.Is(configErr, os.ErrNotExist):
		configured.Status = "unconfigured"
	default:
		configured.Status = "invalid"
	}
	report := diagnoseReport{
		Schema:        "gul.diagnose/v1",
		Configured:    configured,
		Bound:         diagnoseBound{Status: "not_tested"},
		LocalDelivery: diagnoseLocalDelivery{Status: "not_tested"},
		Remote:        diagnoseRemoteVerified{Status: "not_tested"},
		NotTested:     []string{},
	}
	emit := func(err error) error {
		if jsonOut {
			enc := json.NewEncoder(env.stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		}
		return err
	}
	if _, err := os.Lstat(dataDir); errors.Is(err, os.ErrNotExist) {
		report.Bound.Status = "not_bound"
		report.Bound.Reason = "missing_data_directory"
		report.NotTested = []string{"local_delivery", "remote_verified"}
		if configErr != nil && !errors.Is(configErr, os.ErrNotExist) {
			return emit(configErr)
		}
		return emit(errors.New("no Gul owner state at the selected directory; check the path or start Gul"))
	}
	parsePort := func(rawOrigin string) uint16 {
		if parsed, err := url.Parse(rawOrigin); err == nil {
			if p, err := strconv.ParseUint(parsed.Port(), 10, 16); err == nil {
				return uint16(p)
			}
		}
		return 0
	}
	view, verifyErr := host.Verify(ctx, dataDir)
	if verifyErr != nil {
		switch {
		case errors.Is(verifyErr, host.ErrLocalDeliveryFailed):
			report.Bound = diagnoseBound{
				Status: "bound",
				Origin: view.Origin,
				Port:   parsePort(view.Origin),
			}
			report.LocalDelivery = diagnoseLocalDelivery{Status: "failed", Reason: "local_delivery_failed"}
			report.NotTested = []string{"remote_verified"}
		case errors.Is(verifyErr, host.ErrUnsafeState):
			report.Bound.Status = "unsafe"
			report.Bound.Reason = "unsafe_state"
			report.NotTested = []string{"local_delivery", "remote_verified"}
		case errors.Is(verifyErr, host.ErrUnverifiedOwner):
			report.Bound.Status = "not_bound"
			report.Bound.Reason = "owner_not_running"
			report.NotTested = []string{"local_delivery", "remote_verified"}
		default:
			report.Bound.Status = "failed"
			report.Bound.Reason = "verify_failed"
			report.LocalDelivery = diagnoseLocalDelivery{Status: "failed", Reason: "local_delivery_failed"}
			report.NotTested = []string{"remote_verified"}
		}
		if configErr != nil && !errors.Is(configErr, os.ErrNotExist) && !errors.Is(verifyErr, host.ErrUnsafeState) {
			return emit(configErr)
		}
		return emit(verifyErr)
	}
	boundPort := parsePort(view.Origin)
	if view.Runtime != nil {
		configured.EffectiveState = "observed"
		configured.EffectivePort = view.Runtime.EffectivePort
		configured.EffectiveTailnetHost = view.Runtime.EffectiveTailnetHost
		configured.RemoteEnabled = view.Runtime.RemoteEnabled
		configured.FlagOverrides = append([]string{}, view.Runtime.FlagOverrides...)
		if configErr == nil {
			portPending := !slices.Contains(configured.FlagOverrides, "port") && saved.Port != view.Runtime.EffectivePort
			hostPending := !slices.Contains(configured.FlagOverrides, "tailnet-host") && saved.TailnetHost != view.Runtime.EffectiveTailnetHost
			configured.RestartRequired = view.Runtime.RestartRequired || portPending || hostPending
		}
		if boundPort == 0 && view.Runtime.EffectivePort > 0 && view.Runtime.EffectivePort <= 65535 {
			boundPort = uint16(view.Runtime.EffectivePort)
		}
	}
	report.Configured = configured
	report.Bound = diagnoseBound{
		Status: "bound",
		Origin: view.Origin,
		Port:   boundPort,
	}
	report.LocalDelivery = diagnoseLocalDelivery{Status: "verified"}
	if configErr != nil && !errors.Is(configErr, os.ErrNotExist) {
		report.NotTested = []string{"remote_verified"}
		return emit(configErr)
	}
	if view.Runtime == nil {
		report.Remote.Reason = "runtime_unverified"
		report.NotTested = []string{"remote_verified"}
		return emit(errors.New("running Gul owner did not report runtime configuration"))
	}
	inspectHost := view.Runtime.EffectiveTailnetHost
	if explicit["tailnet-host"] {
		inspectHost = initial.TailnetHost
	}
	tailnetDiag := env.checkTailnetState(ctx, dataDir, inspectHost, boundPort)
	report.Remote.TailscaleVersion = tailnetDiag.TailscaleVersion
	report.Remote.Reason = tailnetDiag.Reason
	if explicit["tailnet-host"] {
		if initial.TailnetHost == "" && view.Runtime.RemoteEnabled {
			report.Remote.Status = "failed"
			report.Remote.Reason = "tailnet_host_mismatch"
			report.OK = false
			return emit(errors.New("explicit --tailnet-host is empty while running Gul owner has remote access enabled"))
		}
		if initial.TailnetHost != "" && !view.Runtime.RemoteEnabled {
			report.Remote.Status = "failed"
			report.Remote.Reason = "owner_remote_disabled"
			report.OK = false
			return emit(errors.New("explicit --tailnet-host target rejected because running Gul owner has remote access disabled"))
		}
		if initial.TailnetHost != view.Runtime.EffectiveTailnetHost {
			report.Remote.Status = "failed"
			report.Remote.Reason = "tailnet_host_mismatch"
			report.OK = false
			return emit(fmt.Errorf("explicit --tailnet-host %q does not match running Gul owner %q", initial.TailnetHost, view.Runtime.EffectiveTailnetHost))
		}
	}
	if view.Runtime.RemoteEnabled && !view.Runtime.RemoteAllowed {
		report.Remote.Status = "failed"
		if view.Runtime.RemoteReason != "" {
			report.Remote.Reason = view.Runtime.RemoteReason
		} else {
			report.Remote.Reason = "owner_remote_blocked"
		}
		report.OK = false
		return emit(fmt.Errorf("running Gul owner blocks remote ingress (%s)", report.Remote.Reason))
	}
	switch tailnetDiag.Status {
	case "verified":
		report.Remote.Status = "verified"
		report.OK = true
		return emit(nil)
	case "disabled_clean":
		report.Remote.Status = "not_tested"
		report.NotTested = []string{"remote_verified"}
		report.OK = true
		if !jsonOut {
			fmt.Fprintln(env.stdout, "Gul local HTTPS owner verified; remote access not selected")
			return nil
		}
		return emit(nil)
	case "not_tested":
		if !view.Runtime.RemoteEnabled && view.Runtime.RemoteReason != "" && view.Runtime.RemoteReason != "disabled_clean" && view.Runtime.RemoteReason != "not_tested" && view.Runtime.RemoteReason != "tailscale_unavailable" {
			report.Remote.Status = "failed"
			report.Remote.Reason = view.Runtime.RemoteReason
			report.OK = false
			return emit(fmt.Errorf("running Gul owner reported unsafe Serve while remote access is disabled (%s)", view.Runtime.RemoteReason))
		}
		report.Remote.Status = "not_tested"
		report.NotTested = []string{"remote_verified"}
		report.OK = true
		if !jsonOut {
			fmt.Fprintln(env.stdout, "Gul local HTTPS owner verified; remote access not selected")
			return nil
		}
		return emit(nil)
	default:
		if tailnetDiag.Reason == "local_delivery_unverified" {
			report.LocalDelivery = diagnoseLocalDelivery{Status: "failed", Reason: "local_delivery_unverified"}
		}
		report.Remote.Status = "failed"
		report.OK = false
		return emit(tailnetDiag.Err)
	}
}
