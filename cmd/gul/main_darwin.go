package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	appconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/deployment"
	"github.com/rootkernel/gul/internal/desktop"
	"github.com/rootkernel/gul/internal/gateway"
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
		return (desktop.WailsHost{URL: view.Origin, CertificateDER: view.CertificateDER, SetupCredential: view.SetupCredential, DesktopCredential: view.DesktopCredential}).RunContext(ctx, onClose)
	})
}

func runCommand(ctx context.Context, args []string, openDesktop func(host.Attachment, func()) error) (result error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	mode := "desktop"
	if len(args) > 0 && (args[0] == "serve" || args[0] == "launchd-plist" || args[0] == "diagnose") {
		mode = args[0]
		args = args[1:]
	}
	home, e := os.UserHomeDir()
	if e != nil {
		return errors.New("Gul home directory unavailable")
	}
	if packageChannel != "production" && packageChannel != "candidate" {
		return errors.New("unknown Gul package channel")
	}
	root, defaultPort, logDirectory := packageDefaults(home)
	protectedDefault := root
	candidateDefault := ""
	if packageChannel == "candidate" {
		protectedDefault = filepath.Join(home, "Library", "Application Support", "Gul")
		candidateDefault = gateway.StartupQuiescenceCandidate
	}
	flags := flag.NewFlagSet("gul", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	data := flags.String("data-directory", root, "absolute protected Gul data directory")
	port := flags.Int("port", defaultPort, "fixed loopback HTTPS port")
	tailnet := flags.String("tailnet-host", "", "expected tailnet DNS name and HTTPS port")
	executable := flags.String("dolgorae-executable", "", "qualified Dolgorae executable (defaults to PATH)")
	candidate := flags.String("development-provider-candidate", candidateDefault, "explicit fixed isolated provider qualification candidate")
	providerHome := flags.String("provider-home", "", "isolated provider HOME for candidate qualification")
	var roots, policies repeatedStrings
	flags.Var(&roots, "workspace-root", "approved absolute Workspace root; may repeat")
	flags.Var(&policies, "policy", "approved launch policy; may repeat")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 {
		return errors.New("usage: gul [serve|launchd-plist|diagnose] [--data-directory PATH] [--port PORT] [--tailnet-host HOST:PORT] [--dolgorae-executable PATH] [--workspace-root PATH ...] [--policy NAME ...]")
	}
	if !filepath.IsAbs(*data) || filepath.Clean(*data) != *data {
		return errors.New("Gul data directory must be absolute and clean")
	}
	if packageChannel == "candidate" && *providerHome == "" {
		*providerHome = candidateProviderHome(home)
	}
	// Validate package identity and the command boundary before reading saved state.
	if e := guardDeliveryCommand(home, mode, *candidate, *providerHome, *executable, *data, protectedDefault, *tailnet); e != nil {
		return e
	}
	if e := guardCandidateIsolation(*candidate, home, *data, protectedDefault, *port); e != nil {
		return e
	}
	if e := guardDevelopment(home, *data, *port, releaseBuild); e != nil {
		return e
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	initial := appconfig.Record{Schema: appconfig.Schema, Revision: 1, Port: *port, TailnetHost: *tailnet, DolgoraeExecutable: *executable, WorkspaceRoots: roots, Policies: policies, Defaults: appconfig.Defaults{EnterToSend: true}}
	if initial.DolgoraeExecutable == "" && *candidate == "" {
		if found, err := exec.LookPath("dolgorae"); err == nil {
			initial.DolgoraeExecutable, _ = filepath.Abs(found)
		}
	}
	settingsInitial := initial
	if *candidate != "" {
		settingsInitial.DolgoraeExecutable = ""
	}
	saved, configErr := settingsInitial, error(nil)
	// Diagnose first verifies native ownership and preserves its unsafe-state classification.
	if mode != "diagnose" {
		saved, configErr = appconfig.Load(*data)
	}
	if errors.Is(configErr, os.ErrNotExist) {
		saved = settingsInitial
	} else if configErr != nil {
		return configErr
	}
	effective := appconfig.Effective(saved, initial, explicit)
	// An explicitly isolated candidate never inherits a production executable.
	if *candidate != "" && packageChannel != "candidate" && !explicit["dolgorae-executable"] {
		effective.DolgoraeExecutable = ""
	}
	*port, *tailnet, *executable = effective.Port, effective.TailnetHost, effective.DolgoraeExecutable
	roots, policies = repeatedStrings(effective.WorkspaceRoots), repeatedStrings(effective.Policies)
	if e := guardDeliveryCommand(home, mode, *candidate, *providerHome, *executable, *data, protectedDefault, *tailnet); e != nil {
		return e
	}
	if e := guardCandidateIsolation(*candidate, home, *data, protectedDefault, *port); e != nil {
		return e
	}
	if e := guardDevelopment(home, *data, *port, releaseBuild); e != nil {
		return e
	}
	if *data != root {
		logDirectory = filepath.Join(*data, "logs")
	}
	if mode == "launchd-plist" {
		home, e := os.UserHomeDir()
		if e != nil {
			return e
		}
		binary, e := os.Executable()
		if e != nil {
			return e
		}
		plist, e := deployment.RenderLaunchdPlist(deployment.LaunchdConfig{Home: home, BinaryPath: binary, DataRoot: *data, Port: *port, TailnetHost: *tailnet, DolgoraeExecutable: *executable, WorkspaceRoots: roots, Policies: policies, LogDirectory: logDirectory, Development: !releaseBuild, ExplicitFlags: explicit})
		if e != nil {
			return e
		}
		_, e = os.Stdout.Write(plist)
		return e
	}
	if mode == "diagnose" {
		if !filepath.IsAbs(*data) || filepath.Clean(*data) != *data {
			return errors.New("Gul data directory must be absolute and clean")
		}
		if _, err := os.Lstat(*data); errors.Is(err, os.ErrNotExist) {
			return errors.New("no Gul owner state at the selected directory; check the path or start Gul")
		}
		if _, e := host.Verify(ctx, *data); e != nil {
			return e
		}
		if *tailnet != "" {
			return host.CheckTailnet(ctx, *data, *tailnet)
		}
		fmt.Fprintln(os.Stdout, "Gul local HTTPS owner verified; remote access not selected")
		return nil
	}
	if packageChannel == "candidate" {
		if err := os.MkdirAll(*providerHome, 0700); err != nil {
			return err
		}
		if err := gateway.ValidateDevelopmentCandidate(*candidate, *providerHome); err != nil {
			return err
		}
	}
	hostConfig := host.Config{SettingsInitial: &saved, SettingsEffective: effective, FlagOverrides: explicit, DataDirectory: *data, Port: *port, TailnetHost: *tailnet, DolgoraeExecutable: *executable, DevelopmentCandidate: *candidate, ProviderHome: *providerHome, WorkspaceRoots: roots, Policies: policies, ServeInspector: host.TailscaleInspector{HostPort: *tailnet}, LogDirectory: logDirectory}
	if mode == "desktop" {
		hostConfig.DirectoryPicker = desktop.WailsDirectoryPicker{}
		hostConfig.FilePicker = desktop.WailsFilePicker{}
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
	// Only a verified attachment reaches the native WebView. An attached window
	// never receives lifecycle authority over the existing headless owner.
	return openDesktop(view, cancel)
}

type repeatedStrings []string

func (s *repeatedStrings) String() string         { return fmt.Sprint([]string(*s)) }
func (s *repeatedStrings) Set(value string) error { *s = append(*s, value); return nil }
