// fixture-host runs the checked Gul host beside isolated renderer fixtures.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/host"
	fixturerenderer "github.com/rootkernel/gul/test/acceptance/library/fixture-renderer"
)

const tailnetName = "gul-library.fixture.ts.net"
const password = "gul-library-fixture-password"

type nativePicker struct {
	root   string
	cancel atomic.Bool
}

func (p *nativePicker) PickLibraryFolder(context.Context) (string, error) {
	if p.cancel.Load() {
		return "", nil
	}
	return filepath.Join(p.root, "PRIVATE_K2_NATIVE_INPUT"), nil
}

func (p *nativePicker) PickLibrarySave(context.Context, string) (string, error) {
	if p.cancel.Load() {
		return "", nil
	}
	return filepath.Join(p.root, "PRIVATE_K2_NATIVE_OUTPUT"), nil
}

type serveProof struct {
	endpoint string
	port     int
}

func (p serveProof) Inspect(context.Context) (host.ServeEvidence, error) {
	port := strconv.Itoa(p.port)
	status := fmt.Sprintf(`{"TCP":{%q:{"HTTPS":true}},"Web":{%q:{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:%d"}}}}}`, port, p.endpoint, p.port)
	return host.ServeEvidence{Status: []byte(status), Complete: true, NodeAddresses: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}, nil
}

func run() error {
	root := flag.String("root", "", "private physical scratch directory")
	port := flag.Int("port", 0, "fixture Gul HTTPS port")
	flag.Parse()
	info, err := os.Stat(*root)
	real, realErr := filepath.EvalSymlinks(*root)
	scratch, scratchErr := filepath.EvalSymlinks("/tmp")
	if err != nil || realErr != nil || scratchErr != nil || real != *root || filepath.Dir(real) != scratch ||
		!strings.HasPrefix(filepath.Base(real), "gul-e21-shell-") || !info.IsDir() || info.Mode().Perm() != 0o700 || *port <= 0 {
		return errors.New("a private Gul Library scratch root and fixture port are required")
	}
	if err := os.MkdirAll(filepath.Join(*root, "workspaces", "library"), 0700); err != nil {
		return err
	}
	ctx := context.Background()
	picker := &nativePicker{root: *root}
	intake := filepath.Join(*root, "PRIVATE_K2_NATIVE_INPUT")
	if err := os.MkdirAll(filepath.Join(intake, "nested"), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(intake, "index.html"), []byte("<p>input</p>"), 0600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(intake, "nested", "empty.txt"), nil, 0600); err != nil {
		return err
	}
	fixture, registration, err := fixturerenderer.StartProducer(*root, true)
	if err != nil {
		return err
	}
	defer fixture.Close()
	endpoint := net.JoinHostPort(tailnetName, strconv.Itoa(*port))
	tailnet := "https://" + endpoint
	record := config.Record{Schema: config.Schema, Revision: 1, Port: *port, TailnetHost: endpoint,
		WorkspaceRoots: []string{filepath.Join(*root, "workspaces")}, DolgoraeEnabled: new(false), DolgoraeAutoStart: new(false), SetupComplete: true,
		Tools: map[domain.ToolID]domain.ToolRegistration{domain.ToolHaeryong: registration.Tool}}
	h := host.New(host.Config{
		LibraryImportPicker: picker, LibrarySavePicker: picker,
		DataDirectory: filepath.Join(*root, "gul"), Port: *port, LibraryPort: -1, TailnetHost: endpoint,
		ProviderHome: filepath.Join(*root, "provider"), WorkspaceRoots: []string{filepath.Join(*root, "workspaces")},
		ServeInspector: serveProof{endpoint, *port}, SettingsInitial: &record, SettingsEffective: record,
		CockpitServices: map[domain.ToolID]host.CockpitService{domain.ToolHaeryong: {
			PrincipalService: host.PrincipalService{Registration: registration, LostOpenLease: fixturerenderer.Lease},
			Policies:         router.HaeryongLibraryPolicies(), Events: host.HaeryongLibraryEvents(),
		}},
	})
	if err := h.Start(ctx); err != nil {
		return err
	}
	defer func() {
		stop, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_ = h.Stop(stop)
	}()
	grant, err := h.Boundary.Accounts.GrantLocalSetup(ctx)
	if err != nil {
		return err
	}
	if _, err := h.Boundary.Accounts.FirstRunSetup(ctx, grant, []byte(password)); err != nil {
		return err
	}

	var origins [3][2]string
	var remotePorts []int
	for i := range origins {
		local := httptest.NewUnstartedServer(nil)
		origins[i][0] = "http://" + local.Listener.Addr().String()
		local.Config.Handler = fixture.Renderer(origins[i][0], h.LibraryOrigin())
		local.Start()
		defer local.Close()
		remote := httptest.NewUnstartedServer(nil)
		renderPort := remote.Listener.Addr().(*net.TCPAddr).Port
		remotePorts = append(remotePorts, renderPort)
		origins[i][1] = "https://" + net.JoinHostPort(tailnetName, strconv.Itoa(renderPort))
		remote.Config.Handler = fixture.Renderer(origins[i][1], tailnet)
		remote.StartTLS()
		defer remote.Close()
	}
	fixture.Wire(h.LibraryOrigin(), tailnet, origins[0], origins[1])
	fixture.MapVersion(origins[2])
	out := json.NewEncoder(os.Stdout)
	if err := out.Encode(map[string]any{"origin": h.Origin(), "library": h.LibraryOrigin(), "tailnet": tailnet,
		"tailnet_name": tailnetName, "render_ports": remotePorts, "render_origins": origins,
		"desktop": h.Boundary.GrantNativeDesktop(), "password": password}); err != nil {
		return err
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		action := in.Text()
		switch action {
		case "stop":
			return nil
		case "rotate":
			fixture.RotateOrigins()
		case "document.lifecycle_changed", "library.invalidated", "resource.invalidated", "restore", "drop", "resync.required":
			fixture.Change(action)
		case "console-terminal-fail", "console-resync-fail", "console-replay", "console-busy", "console-ready", "console-lose-note", "console-show-outcome", "console-notes-fail", "console-cancel-failure":
			fixture.ConsoleChange(action)
		case "counts":
		case "native-cancel", "native-select":
			picker.cancel.Store(action == "native-cancel")
		default:
			return errors.New("unknown Library fixture action")
		}
		if err := out.Encode(fixture.Counts()); err != nil {
			return err
		}
	}
	return in.Err()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
