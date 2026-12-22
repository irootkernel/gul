package host

import (
	"bytes"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	settingsconfig "github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/delivery/web"
	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/logging"
	"github.com/rootkernel/gul/internal/push"
	"github.com/rootkernel/gul/internal/settings"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
	"golang.org/x/sys/unix"
)

var ErrAlreadyRunning = errors.New("Gul core is already running; open Gul.app to attach")
var ErrPortCollision = errors.New("Gul loopback port is occupied; identify its owner before stopping it or select an explicit free port")
var ErrUnverifiedOwner = errors.New("existing Gul core could not be verified; do not start a second runtime")
var ErrLocalDeliveryFailed = errors.New("Gul owner is bound, but local HTTPS delivery verification failed")

const NativeHeader = "X-Gul-Native-Host"
const DefaultPort = 17423

func resolveListenPort(port int) (int, error) {
	if port < 0 || port > 65535 {
		return 0, errors.New("invalid Gul loopback port")
	}
	if port == 0 {
		return DefaultPort, nil
	}
	return port, nil
}

// Assembly binds explicit application services to the host-owned store and lifetime.
type Assembly struct {
	manager    *dolgoraev2.Manager
	production *productionLifecycle
	Provider   app.ProviderPort
	Lifecycle  app.LifecyclePort
	Features   func(*app.Core) api.FeatureHandlers
}

type Config struct {
	SettingsInitial     *settingsconfig.Record
	SettingsEffective   settingsconfig.Record
	FlagOverrides       map[string]bool
	ValidatePort        func(int) (string, bool)
	Settings            *settings.Service
	DirectoryPicker     workspace.Picker
	FilePicker          settings.Picker
	LibraryImportPicker api.LibraryImportPicker
	LibrarySavePicker   api.LibrarySavePicker
	DataDirectory       string
	Port                int
	LibraryPort         int // 0 disables the listener; -1 requests an ephemeral fixture port.
	// Remote origins require the host's fresh background Serve proof.
	TailnetHost    string
	ServeInspector ServeInspector
	// Provider configuration is trusted host input, never a browser selection.
	DolgoraeExecutable   string
	DolgoraeSocket       string
	DevelopmentCandidate string
	ProviderHome         string
	WorkspaceRoots       []string
	Policies             []string
	LogDirectory         string
	logger               *logging.Logger
	Provider             app.ProviderPort
	Lifecycle            app.LifecyclePort
	// PushTransport is a trusted typed transport seam; production uses the pinned public HTTPS dialer.
	PushTransport http.RoundTripper
	SessionClock  func() time.Time
	// BoundaryClock controls BrowserBoundary rate-limit windows independently
	// of SessionClock. Nil defaults to time.Now.
	BoundaryClock     func() time.Time
	PrincipalServices PrincipalServiceResolver
	CockpitServices   map[domain.ToolID]CockpitService
	CockpitClock      fanin.Clock
	// Features supplies handlers after startup. Assemble.Features takes precedence.
	// Assemble overrides Provider/Lifecycle before startup; neither selects a fake.
	Features func(*app.Core, *storage.Store) api.FeatureHandlers
	Assemble func(*storage.Store) (Assembly, error)
}

type ownerRecord struct {
	Version    int    `json:"version"`
	PID        int    `json:"pid"`
	Origin     string `json:"origin"`
	Instance   string `json:"instance"`
	Capability string `json:"capability"`
}
type Host struct {
	operation      sync.Mutex
	mu             sync.Mutex
	config         Config
	lock           *os.File
	store          *storage.Store
	Core           *app.Core
	manager        *dolgoraev2.Manager
	production     *productionLifecycle
	Boundary       *api.BrowserBoundary
	listener       net.Listener
	server         *http.Server
	library        *http.Server
	libraryOrigin  string
	cancel         context.CancelFunc
	remote         *remoteGate
	remoteDone     <-chan struct{}
	pushService    *push.Service
	pushDone       <-chan struct{}
	authDone       <-chan struct{}
	principalTools principalTools
	cockpitTools   *cockpitRegistry
	record         ownerRecord
	cert           tls.Certificate
	done           chan struct{}
	serveErr       error
}

func DefaultDirectory() (string, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(home, "Library", "Application Support", "Gul"), nil
}
func New(c Config) *Host       { return &Host{config: c} }
func (h *Host) Origin() string { h.mu.Lock(); defer h.mu.Unlock(); return h.record.Origin }
func (h *Host) CertificateDER() []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.cert.Certificate) == 0 {
		return nil
	}
	return append([]byte(nil), h.cert.Certificate[0]...)
}
func (h *Host) Start(ctx context.Context) (err error) {
	h.operation.Lock()
	defer h.operation.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.server != nil {
		return nil
	}
	root := h.config.DataDirectory
	if e := privateDirectory(root); e != nil {
		return e
	}
	lock, e := privateOpen(filepath.Join(root, "core.lock"), unix.O_RDWR|unix.O_CREAT)
	if e != nil {
		return e
	}
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		lock.Close()
		if e == unix.EWOULDBLOCK {
			return ErrAlreadyRunning
		}
		return e
	}
	h.lock = lock
	defer func() {
		if err != nil {
			if h.cockpitTools != nil {
				h.cockpitTools.close()
				h.cockpitTools = nil
			}
			if h.pushService != nil {
				h.pushService.Close()
				h.pushService = nil
			}
			if h.config.logger != nil {
				err = errors.Join(err, h.config.logger.Record(logging.HostFailed))
			}
			if h.listener != nil {
				h.listener.Close()
				h.listener = nil
			}
			h.libraryOrigin = ""
			if h.Core != nil {
				stop, c := context.WithTimeout(context.Background(), 10*time.Second)
				defer c()
				if stopErr := h.Core.Stop(stop); stopErr != nil {
					err = errors.Join(err, stopErr)
					return // Keep persistence and ownership until explicit Stop succeeds.
				}
			}
			if h.store != nil {
				if h.production != nil {
					stop, c := context.WithTimeout(context.Background(), 10*time.Second)
					stopErr := h.production.Stop(stop)
					c()
					if stopErr != nil {
						err = errors.Join(err, stopErr)
						return
					}
					h.production = nil
				}
				h.store.Close()
				h.store = nil
			}
			if h.config.logger != nil {
				err = errors.Join(err, h.config.logger.Close())
				h.config.logger = nil
			}
			unix.Flock(int(lock.Fd()), unix.LOCK_UN)
			lock.Close()
			h.lock = nil
		}
	}()
	if h.config.SettingsInitial != nil && h.config.Settings == nil {
		store, err := settingsconfig.Open(root, *h.config.SettingsInitial)
		if err != nil {
			return err
		}
		h.config.Settings = &settings.Service{Store: store, Effective: h.config.SettingsEffective, Explicit: h.config.FlagOverrides, Picker: h.config.FilePicker}
	}
	if h.config.LogDirectory != "" {
		h.config.logger, e = logging.Open(h.config.LogDirectory)
		if e != nil {
			return e
		}
	}
	if h.config.DirectoryPicker != nil {
		home := h.config.ProviderHome
		if home == "" {
			home, _ = os.UserHomeDir()
		}
		h.config.DirectoryPicker = protectedDirectoryPicker{picker: h.config.DirectoryPicker, private: []string{root, filepath.Join(home, ".dolgorae"), filepath.Join(home, "Library", "Caches", "Gul", "runtime")}}
	}
	h.cert, e = certificate(root)
	if e != nil {
		return e
	}
	port, e := resolveListenPort(h.config.Port)
	if e != nil {
		return e
	}
	h.listener, e = net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if e != nil {
		if errors.Is(e, unix.EADDRINUSE) {
			return errors.Join(ErrPortCollision, e)
		}
		return fmt.Errorf("bind Gul loopback HTTPS listener: %w", e)
	}
	libraryListener, e := listenLibrary(h.config.LibraryPort)
	if e != nil {
		return e
	}
	h.libraryOrigin = ""
	if libraryListener != nil {
		defer func() {
			if err != nil {
				_ = libraryListener.Close()
			}
		}()
		h.libraryOrigin = "http://" + libraryListener.Addr().String()
	}
	h.record = ownerRecord{Version: 1, PID: os.Getpid(), Origin: "https://" + h.listener.Addr().String(), Instance: auth.NewSecret(), Capability: auth.NewSecret()}
	now := h.config.SessionClock
	if now == nil {
		now = time.Now
	}
	h.store, e = storage.OpenWithClock(ctx, filepath.Join(root, "gul.sqlite"), now)
	if e != nil {
		return e
	}
	var remoteOrigins []string
	var remote *remoteGate
	if h.config.TailnetHost != "" {
		origin, e := remoteOrigin(h.config.TailnetHost)
		if e != nil {
			return e
		}
		remoteOrigins = []string{origin}
		remote = &remoteGate{hostPort: h.config.TailnetHost, port: uint16(port), inspector: h.config.ServeInspector}
	} else if h.config.ServeInspector != nil {
		remote = &remoteGate{disabled: true, port: uint16(port), inspector: h.config.ServeInspector}
	}
	accounts := auth.NewService(h.store.Auth())
	sessions := auth.NewSessionsWithClock(h.store.Auth(), now)
	if e = sessions.SweepExpired(ctx); e != nil {
		return e
	}
	tools := principalTools{sessions: sessions, repo: h.store.Auth(), resolve: h.config.PrincipalServices}
	if h.config.Settings != nil {
		tools.registry = h.config.Settings.Store
	}
	tools.resolve = func(tool domain.ToolID) (PrincipalService, bool, error) {
		if binding, ok := h.config.CockpitServices[tool]; ok {
			return binding.PrincipalService, true, nil
		}
		if h.config.PrincipalServices != nil {
			if binding, found, err := h.config.PrincipalServices(tool); found || err != nil {
				return binding, found, err
			}
		}
		if tool == domain.ToolHaeryong && tools.registry != nil {
			record, err := tools.registry.Get()
			if err != nil {
				return PrincipalService{}, false, err
			}
			binding, err := haeryongService(record.Tools[tool])
			return binding.PrincipalService, err == nil, err
		}
		return PrincipalService{}, false, nil
	}
	h.Boundary, e = api.NewBrowserBoundaryWithClock(accounts, sessions, h.config.BoundaryClock, h.record.Origin, remoteOrigins...)
	if e != nil {
		return e
	}
	provider, lifecycle := h.config.Provider, h.config.Lifecycle
	var assembled Assembly
	if h.config.Assemble != nil {
		assembled, e = h.config.Assemble(h.store)
		if e != nil {
			return e
		}
		provider, lifecycle = assembled.Provider, assembled.Lifecycle
	} else if provider == nil && lifecycle == nil {
		assembled, e = productionAssembly(ctx, h.store, h.config)
		if e != nil {
			return e
		}
		provider, lifecycle = assembled.Provider, assembled.Lifecycle
	}
	h.manager = assembled.manager
	if h.config.Settings != nil && h.manager != nil {
		mgr := h.manager
		h.config.Settings.Manager = mgr
		h.config.Settings.Capabilities = func(ctx context.Context, refresh bool) (*dolgoraev2.Capabilities, error) {
			if refresh || mgr.Capabilities() == nil {
				if err := mgr.Probe(ctx); err != nil {
					return nil, err
				}
			}
			return mgr.Capabilities(), nil
		}
	}
	h.production = assembled.production
	h.Core = app.NewCore(app.Dependencies{Authorization: h.Boundary, Persistence: h.store, Provider: provider, Lifecycle: lifecycle})
	h.remote = remote
	diagnostics := newDiagnostics(h.Core, h.store, h.cert, remote)
	if h.production != nil {
		h.production.diagnostics = diagnostics
	}
	var readEngine *engine.Engine
	h.pushService, e = push.NewService(ctx, h.store.Push(), h.config.PushTransport, func(subject, id string) bool { return readEngine != nil && readEngine.Viewed(subject, id) })
	if e != nil {
		return e
	}
	tailnetHost := h.config.TailnetHost
	if tailnetHost == "" {
		tailnetHost = h.config.SettingsEffective.TailnetHost
	}
	if sub := strings.TrimSuffix(settingsconfig.TailnetURL(tailnetHost), "/"); sub != "" {
		h.pushService.SetSubject(sub)
	}
	pushHandler := &api.PushHandler{Core: h.Core, Service: h.pushService}
	if h.production != nil {
		h.production.pushHandler = pushHandler
		if h.production.reads != nil {
			h.production.reads.SetOnPushSignal(h.pushService.Notify)
		}
	}
	if e = h.Core.Start(ctx); e != nil {
		return e
	}
	features := defaultFeatures(h.Core, h.store)
	if h.config.Features != nil {
		features = h.config.Features(h.Core, h.store)
	}
	if assembled.Features != nil {
		features = assembled.Features(h.Core)
	}
	if h.config.Settings != nil {
		manager := h.manager
		features.Settings = &api.SettingsHandler{Core: h.Core, Service: h.config.Settings, HostFacts: diagnostics.HostFacts, DolgoraeRow: func() settings.ToolRow { return dolgoraeRow(manager) }}
		if h.manager != nil {
			features.Settings.RetryProbe = h.manager.Probe
		}
		features.Settings.ValidatePort = h.config.ValidatePort
	}
	features.Push = pushHandler
	features.Diagnostics = diagnostics
	if features.Reads != nil {
		readEngine = features.Reads.Engine
	}
	if readEngine != nil {
		readEngine.SetOnPushSignal(h.pushService.Notify)
	}
	var workspaces *workspace.Service
	if features.Workspace != nil {
		workspaces = features.Workspace.Workspaces
	}
	h.cockpitTools = newCockpitRegistry(tools.registry, workspaces, tools, h.config.CockpitServices, h.config.CockpitClock)
	h.cockpitTools.correlation.attachDolgorae(readEngine, h.manager)
	features.Cockpit = router.NewWithWorktrees(h.cockpitTools.resolve, h.cockpitTools.resolveWorktree, h.cockpitTools.listWorktrees).
		WithWorkspaceRefs(h.cockpitTools.listWorkspaceRefs).
		WithReadObserver(h.cockpitTools.correlation.beginRouterRead, h.cockpitTools.correlation.observeRouterRead)
	var usageNow func() time.Time
	if h.config.CockpitClock != nil {
		usageNow = h.config.CockpitClock.Now
	}
	features.Cockpit.ConfigureUsage(h.cockpitTools.resolveUsageSnapshot, usageNow)
	features.Library = router.New(h.cockpitTools.resolveLibrary).WithRenderProxyResolver(h.cockpitTools.resolveLibraryRenderProxy)
	features.LibraryImportPicker = h.config.LibraryImportPicker
	features.LibrarySavePicker = h.config.LibrarySavePicker
	features.LibraryPrivatePaths = []string{h.config.DataDirectory}
	h.Boundary.ConfigureLibrary(h.libraryOrigin)
	features.CockpitEvents = h.cockpitTools.events
	features.Correlation = h.cockpitTools.correlation.ResolveCorrelation
	if features.Workspace != nil {
		features.Workspace.OnWorkspaceRemoved = h.cockpitTools.clearWorkspace
	}
	if features.Settings != nil {
		features.Settings.ToolChanged = h.cockpitTools.invalidate
		features.Settings.ToolHealth = h.cockpitTools.health
	}
	routes, e := api.NewAuthenticatedRoutes(h.Boundary, features)
	if e != nil {
		return e
	}
	var tailnetOrigin string
	if len(remoteOrigins) != 0 {
		tailnetOrigin = remoteOrigins[0]
	}
	libraryDocuments := h.cockpitTools.libraryDocuments(h.Boundary, features.Library, h.libraryOrigin, h.record.Origin)
	libraryRenderProxy := h.Boundary.LibraryRenderProxy(features.Library)
	mux := http.NewServeMux()

	// All RPCs share the same boundary; unmatched service names fail closed.
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == strings.TrimSuffix(contracts.LibrarySavePrefix, "/") || strings.HasPrefix(r.URL.Path, contracts.LibrarySavePrefix) {
			api.ObserveRejection(r.Context(), "not_found", "route_not_found", "")
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/gul.v1.") {
			api.ObserveRejection(r.Context(), "not_found", "retired_api_not_found", "")
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/gul.v2.") {
			routes.ServeHTTP(w, r)
			return
		}
		if contracts.IsRenderProxyPath(r.URL.EscapedPath()) {
			if !admittedLibraryIngress(r, tailnetOrigin) {
				api.ObserveRejection(r.Context(), "not_found", "route_not_found", "")
				w.Header().Set("Cache-Control", "no-store")
				http.NotFound(w, r)
				return
			}
			libraryRenderProxy.ServeHTTP(w, r)
			return
		}
		if isLibraryDocument(r.URL.Path) {
			if !admittedLibraryIngress(r, tailnetOrigin) {
				api.ObserveRejection(r.Context(), "not_found", "route_not_found", "")
				w.Header().Set("Cache-Control", "no-store")
				http.NotFound(w, r)
				return
			}
			libraryDocuments.ServeHTTP(w, r)
			return
		}
		web.BrowserHandler().ServeHTTP(w, r)
	}))
	mux.HandleFunc("/_gul/verify", h.nativeHandler)
	mux.HandleFunc("/_gul/native-bootstrap", h.nativeHandler)
	handler := api.ObserveHTTP(h.config.logger, protectIngress(h.listener.Addr().String(), tailnetOrigin, remote, mux))
	// Publish ownership before admitting handlers. A publication failure can
	// then close persistence without racing a request against that store.
	if h.config.logger != nil {
		if e := h.config.logger.Record(logging.HostStarted); e != nil {
			return e
		}
	}
	data, _ := json.Marshal(h.record)
	if e = writePrivate(filepath.Join(root, "core.json"), data); e != nil {
		return e
	}
	serverCtx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.server = &http.Server{Handler: handler, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{h.cert}}, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024, BaseContext: func(net.Listener) context.Context { return serverCtx }}
	if libraryListener != nil {
		h.library = &http.Server{
			Handler:           api.ObserveHTTP(h.config.logger, libraryHandler(h.Boundary, features.Library, features.Cockpit, libraryDocuments, libraryListener.Addr().String())),
			ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 * 1024,
			BaseContext: func(net.Listener) context.Context { return serverCtx },
		}
		library := h.library
		go func() { _ = library.Serve(libraryListener) }()
	}
	h.done = make(chan struct{})
	h.serveErr = nil
	server := h.server
	listener := h.listener
	done := h.done
	go func() {
		e := server.ServeTLS(listener, "", "")
		h.mu.Lock()
		if !errors.Is(e, http.ErrServerClosed) {
			h.serveErr = e
		}
		h.mu.Unlock()
		close(done)
	}()
	if remote != nil {
		probeCtx, c := context.WithTimeout(ctx, 3*time.Second)
		_ = remote.verify(probeCtx)
		c()
		h.remoteDone = remote.start(serverCtx)
	}
	pushDone := make(chan struct{})
	h.pushDone = pushDone
	go func() { defer close(pushDone); h.pushService.Run(serverCtx) }()
	h.pushService.Notify()
	authDone := make(chan struct{})
	h.authDone = authDone
	h.principalTools = tools
	go func() {
		defer close(authDone)
		sessions.RunLifecycle(serverCtx, tools.repo, tools)
	}()
	return nil
}
func dolgoraeRow(manager *dolgoraev2.Manager) settings.ToolRow {
	if manager == nil {
		return settings.BuiltInDolgoraeRow("", dolgoraev2.APIVersion, dolgoraev2.ConsumerOpenAPIDigest, domain.ToolUnavailable, true)
	}
	enabled, _ := manager.Mode()
	return settings.BuiltInDolgoraeRow(manager.SocketPath(), dolgoraev2.APIVersion, dolgoraev2.ConsumerOpenAPIDigest, manager.RegistryHealth(), enabled)
}

func (h *Host) nativeHandler(w http.ResponseWriter, r *http.Request) {
	api.SetIngressClass(r.Context(), "native")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	origin, _ := url.Parse(h.record.Origin)
	if !api.DirectLoopbackTLS(r) || r.Host != origin.Host || r.Method != http.MethodPost || r.URL.RawQuery != "" || len(r.Header.Values(NativeHeader)) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get(NativeHeader)), []byte(h.record.Capability)) != 1 || len(r.Header.Values("Origin")) != 0 {
		api.ObserveRejection(r.Context(), "permission_denied", "native_host_denied", "native")
		http.Error(w, "native host unavailable", http.StatusForbidden)
		return
	}
	var in struct {
		Challenge string `json:"challenge"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || !auth.ValidSecret(in.Challenge) || d.Decode(new(any)) != io.EOF {
		api.ObserveRejection(r.Context(), "invalid_request", "fix_request", "native")
		http.Error(w, "native host unavailable", http.StatusBadRequest)
		return
	}
	out := struct {
		Instance          string        `json:"instance"`
		Challenge         string        `json:"challenge"`
		SetupCredential   string        `json:"setupCredential,omitempty"`
		DesktopCredential string        `json:"desktopCredential,omitempty"`
		LibraryOrigin     string        `json:"libraryOrigin,omitempty"`
		Runtime           *RuntimeState `json:"runtime,omitempty"`
	}{Instance: h.record.Instance, Challenge: in.Challenge}
	if r.URL.Path == "/_gul/verify" {
		effectivePort := h.config.Port
		if effectivePort == 0 {
			if parsed, parseErr := url.Parse(h.record.Origin); parseErr == nil {
				if p, convErr := strconv.Atoi(parsed.Port()); convErr == nil {
					effectivePort = p
				}
			}
		}
		var overrides []string
		for _, key := range []string{"port", "tailnet-host", "dolgorae-executable", "dolgorae-socket", "workspace-root", "policy"} {
			if h.config.FlagOverrides[key] {
				overrides = append(overrides, key)
			}
		}
		remoteEnabled := h.config.TailnetHost != ""
		remoteAllowed := false
		remoteReason := ""
		if remoteEnabled {
			if h.remote == nil {
				remoteReason = "serve_unsafe"
			} else if h.remote.admission() == nil {
				remoteAllowed = true
				remoteReason = "verified"
			} else {
				_, _, _, reason := h.remote.diagnosticState()
				if reason == "" || reason == "verified" {
					reason = "proof_expired"
				}
				remoteReason = reason
			}
		} else if h.remote != nil {
			checked, unsafe, _, reason := h.remote.diagnosticState()
			if unsafe && reason != "" {
				remoteReason = reason
			} else if !checked {
				remoteReason = "not_tested"
			} else if reason != "" {
				remoteReason = reason
			} else {
				remoteReason = "disabled_clean"
			}
		}
		restartRequired := false
		if h.config.Settings != nil && h.config.Settings.Store != nil {
			if saved, getErr := h.config.Settings.Store.Get(); getErr == nil {
				restartRequired = api.RestartRequired(saved, h.config.Settings.Effective, h.config.Settings.Explicit)
			}
		} else if h.config.Settings != nil {
			if saved, effective, snapErr := h.config.Settings.HostSnapshot(); snapErr == nil {
				restartRequired = api.RestartRequired(saved, effective, h.config.FlagOverrides)
			}
		} else if h.config.DataDirectory != "" {
			if saved, loadErr := settingsconfig.Load(h.config.DataDirectory); loadErr == nil {
				effective := settingsconfig.Record{
					Port:               effectivePort,
					TailnetHost:        h.config.TailnetHost,
					DolgoraeExecutable: h.config.DolgoraeExecutable,
					DolgoraeSocket:     h.config.DolgoraeSocket,
				}
				restartRequired = api.RestartRequired(saved, effective, h.config.FlagOverrides)
			}
		}
		out.Runtime = &RuntimeState{
			EffectivePort:        effectivePort,
			EffectiveTailnetHost: h.config.TailnetHost,
			RemoteEnabled:        remoteEnabled,
			RemoteAllowed:        remoteAllowed,
			RemoteReason:         remoteReason,
			RestartRequired:      restartRequired,
			FlagOverrides:        overrides,
		}
	}
	if r.URL.Path == "/_gul/native-bootstrap" {
		secret, e := h.Boundary.GrantNativeSetup(r.Context())
		if e != nil && !errors.Is(e, auth.ErrAlreadyConfigured) {
			api.ObserveRejection(r.Context(), "unavailable", "native_setup_unavailable", "native")
			http.Error(w, "native setup unavailable", http.StatusServiceUnavailable)
			return
		}
		out.SetupCredential = secret
		out.DesktopCredential = h.Boundary.GrantNativeDesktop()
		out.LibraryOrigin = h.libraryOrigin
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
func (h *Host) Stop(ctx context.Context) error {
	h.operation.Lock()
	defer h.operation.Unlock()
	h.mu.Lock()
	server, library := h.server, h.library
	if server == nil && h.lock == nil {
		h.mu.Unlock()
		return nil
	}
	if h.cancel != nil {
		h.cancel()
	}
	remoteDone := h.remoteDone
	pushDone := h.pushDone
	authDone := h.authDone
	h.mu.Unlock()
	var err error
	if library != nil {
		err = library.Shutdown(ctx)
		if err != nil {
			err = errors.Join(err, library.Close())
		}
	}
	if server != nil {
		if shutdownErr := server.Shutdown(ctx); shutdownErr != nil {
			err = errors.Join(err, shutdownErr, server.Close())
		}
	}
	if h.cockpitTools != nil {
		h.cockpitTools.close()
		h.cockpitTools = nil
	}
	h.mu.Lock()
	if h.Core != nil {
		if stopErr := h.Core.Stop(ctx); stopErr != nil {
			h.mu.Unlock()
			return errors.Join(err, stopErr)
		}
	}
	if h.store != nil && h.production != nil {
		if stopErr := h.production.Stop(ctx); stopErr != nil {
			h.mu.Unlock()
			return errors.Join(err, stopErr)
		}
		h.production = nil
	}
	h.mu.Unlock()
	if pushDone != nil {
		select {
		case <-pushDone:
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		}
	}
	if authDone != nil {
		select {
		case <-authDone:
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		}
	}
	// The read-only inspector must not consume the provider's stop budget.
	// Retain ownership and persistence until both runtime and inspection settle.
	if remoteDone != nil {
		select {
		case <-remoteDone:
		default:
			select {
			case <-remoteDone:
			case <-ctx.Done():
				return errors.Join(err, ctx.Err())
			}
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.remote = nil
	h.remoteDone = nil
	h.pushDone = nil
	h.authDone = nil
	h.principalTools = principalTools{}
	h.pushService = nil
	if h.store != nil {
		err = errors.Join(err, h.store.Close())
	}
	if h.config.logger != nil {
		err = errors.Join(err, h.config.logger.Record(logging.HostStopped), h.config.logger.Close())
		h.config.logger = nil
	}
	// Keep the stable lock inode and private record. A successor rewrites only
	// after acquiring this lock; attach always performs a fresh nonce exchange.
	err = errors.Join(err, unix.Flock(int(h.lock.Fd()), unix.LOCK_UN), h.lock.Close())
	h.server = nil
	h.library, h.libraryOrigin = nil, ""
	h.lock = nil
	h.store = nil
	h.manager = nil
	h.production = nil
	return err
}

// Attachment owns no core lifecycle. Closing a desktop window attached to a
// headless host must never stop the existing owner's runtime.
type RuntimeState struct {
	EffectivePort        int      `json:"effectivePort"`
	EffectiveTailnetHost string   `json:"effectiveTailnetHost"`
	RemoteEnabled        bool     `json:"remoteEnabled"`
	RemoteAllowed        bool     `json:"remoteAllowed"`
	RemoteReason         string   `json:"remoteReason,omitempty"`
	RestartRequired      bool     `json:"restartRequired"`
	FlagOverrides        []string `json:"flagOverrides,omitempty"`
}

type Attachment struct {
	Origin            string
	CertificateDER    []byte
	SetupCredential   string
	DesktopCredential string
	LibraryOrigin     string
	Runtime           *RuntimeState
}

func Attach(ctx context.Context, root string) (Attachment, error) { return attach(ctx, root, true) }
func Verify(ctx context.Context, root string) (Attachment, error) { return attach(ctx, root, false) }
func attach(ctx context.Context, root string, bootstrap bool) (Attachment, error) {
	if e := checkPrivateDirectory(root, false); e != nil {
		return Attachment{}, errors.Join(ErrUnverifiedOwner, e)
	}
	lock, e := privateOpen(filepath.Join(root, "core.lock"), unix.O_RDWR)
	if e != nil {
		return Attachment{}, ErrUnverifiedOwner
	}
	defer lock.Close()
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e == nil {
		unix.Flock(int(lock.Fd()), unix.LOCK_UN)
		return Attachment{}, ErrUnverifiedOwner
	} else if e != unix.EWOULDBLOCK {
		return Attachment{}, ErrUnverifiedOwner
	}
	data, e := readPrivate(filepath.Join(root, "core.json"))
	if e != nil {
		return Attachment{}, ErrUnverifiedOwner
	}
	var rec ownerRecord
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.DisallowUnknownFields()
	if d.Decode(&rec) != nil || d.Decode(new(any)) != io.EOF || rec.Version != 1 || rec.PID <= 0 || unix.Kill(rec.PID, 0) != nil || !auth.ValidSecret(rec.Instance) || !auth.ValidSecret(rec.Capability) {
		return Attachment{}, ErrUnverifiedOwner
	}
	u, e := url.Parse(rec.Origin)
	if e != nil || u.Scheme != "https" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil || u.String() != rec.Origin {
		return Attachment{}, ErrUnverifiedOwner
	}
	// Attach never creates/rotates a certificate; only the singleton owner may.
	pemBytes, e := readPrivate(filepath.Join(root, "localhost.pem"))
	if e != nil {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	pair, e := tls.X509KeyPair(pemBytes, pemBytes)
	clear(pemBytes)
	if e != nil {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	transport := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, VerifyConnection: func(state tls.ConnectionState) error {
		if len(state.PeerCertificates) == 0 || !bytes.Equal(state.PeerCertificates[0].Raw, pair.Certificate[0]) {
			return ErrUnverifiedOwner
		}
		return nil
	}}, Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	challenge := auth.NewSecret()
	body, _ := json.Marshal(map[string]string{"challenge": challenge})
	endpoint := "/_gul/verify"
	if bootstrap {
		endpoint = "/_gul/native-bootstrap"
	}
	request, e := http.NewRequestWithContext(ctx, http.MethodPost, rec.Origin+endpoint, strings.NewReader(string(body)))
	if e != nil {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	request.Header.Set(NativeHeader, rec.Capability)
	request.Header.Set("Content-Type", "application/json")
	response, e := client.Do(request)
	if e != nil {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	var result struct {
		Instance          string        `json:"instance"`
		Challenge         string        `json:"challenge"`
		SetupCredential   string        `json:"setupCredential"`
		DesktopCredential string        `json:"desktopCredential"`
		LibraryOrigin     string        `json:"libraryOrigin"`
		Runtime           *RuntimeState `json:"runtime"`
	}
	d = json.NewDecoder(io.LimitReader(response.Body, 4097))
	d.DisallowUnknownFields()
	if d.Decode(&result) != nil || d.Decode(new(any)) != io.EOF ||
		result.LibraryOrigin != "" && (!bootstrap || !contracts.DesktopLibraryOrigin(result.LibraryOrigin)) || result.Instance != rec.Instance || result.Challenge != challenge || (result.SetupCredential != "" && !auth.ValidSecret(result.SetupCredential)) || (bootstrap && !auth.ValidSecret(result.DesktopCredential)) || (!bootstrap && result.DesktopCredential != "") || (bootstrap && result.Runtime != nil) {
		return Attachment{Origin: rec.Origin}, errors.Join(ErrUnverifiedOwner, ErrLocalDeliveryFailed)
	}
	return Attachment{Origin: rec.Origin, CertificateDER: append([]byte(nil), pair.Certificate[0]...), SetupCredential: result.SetupCredential, DesktopCredential: result.DesktopCredential, LibraryOrigin: result.LibraryOrigin, Runtime: result.Runtime}, nil
}
func (h *Host) NativeView(ctx context.Context) (Attachment, error) {
	return Attach(ctx, h.config.DataDirectory)
}
func (h *Host) Wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-h.done:
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.serveErr == nil {
			return nil
		}
		return fmt.Errorf("Gul host stopped: %w", h.serveErr)
	}
}
