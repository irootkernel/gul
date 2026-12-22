package dolgoraev2

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

// ManagerConfig configures Gul's connection to an independent Dolgorae v2 daemon.
type ManagerConfig struct {
	// SocketPath is the Unix domain socket of `dolgorae serve`.
	// Defaults to <HomeDir>/run/dolgorae.sock (or ~/.dolgorae/run/dolgorae.sock).
	SocketPath string
	// HomeDir is the Dolgorae home directory used only when AutoStart spawns `dolgorae serve`.
	HomeDir string
	// Executable is the optional `dolgorae` binary path used only when AutoStart is true.
	Executable string
	// AutoStart spawns a detached `dolgorae serve` (Setsid=true) if the socket is absent or refuses connections.
	// Manager.Stop never kills `dolgorae serve`, preserving active turns across Gul restarts.
	AutoStart   bool
	Disabled    bool
	ConnectOnly bool
	// PollInterval controls background readiness probes (default 3s).
	PollInterval time.Duration
	// Optional zero-default seams for hermetic tests.
	LookPath               func(string) (string, error)
	ReadinessWindow        time.Duration
	AutoStartRetryInterval time.Duration
	DisableEnvFallback     bool
}

// Manager connects Gul to an independent `dolgorae serve` daemon and publishes
// health, capabilities, and readiness without owning the daemon's shutdown.
type Manager struct {
	cfg    ManagerConfig
	client *Client

	probeMu         sync.Mutex
	mu              sync.RWMutex
	caps            *Capabilities
	readyErr        error
	status          app.ProviderStatus
	enabled         bool
	autoStart       bool
	generation      *providerGeneration
	cancelAutoStart context.CancelFunc
	spawning        bool
	spawnTimer      *time.Timer
	running         bool
	stopped         bool
	stopping        chan struct{}
	wg              sync.WaitGroup
	onChange        func()
}

// DefaultSocketPath resolves ~/.dolgorae/run/dolgorae.sock or DOLGORAE_SOCKET/DOLGORAE_HOME.
func DefaultSocketPath(homeOverride string) string {
	if envSock := os.Getenv("DOLGORAE_SOCKET"); envSock != "" {
		return envSock
	}
	home := homeOverride
	if home == "" {
		home = os.Getenv("DOLGORAE_HOME")
	}
	if home == "" {
		if u, err := os.UserHomeDir(); err == nil && u != "" {
			home = filepath.Join(u, ".dolgorae")
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, "run", "dolgorae.sock")
}

func NewManager(cfg ManagerConfig) *Manager {
	if cfg.SocketPath == "" {
		if cfg.DisableEnvFallback {
			if cfg.HomeDir != "" {
				cfg.SocketPath = filepath.Join(cfg.HomeDir, "run", "dolgorae.sock")
			}
		} else {
			cfg.SocketPath = DefaultSocketPath(cfg.HomeDir)
		}
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 3 * time.Second
	}
	m := &Manager{
		cfg:       cfg,
		client:    NewClient(cfg.SocketPath),
		enabled:   !cfg.Disabled,
		autoStart: cfg.AutoStart,
	}
	m.client.manager = m
	m.guardTransport(m.client.httpClient.Transport.(*http.Transport))
	m.guardTransport(m.client.sseClient.Transport.(*http.Transport))
	m.resetGenerationLocked()
	return m
}

func (m *Manager) Client() *Client       { return m.client }
func (m *Manager) SocketPath() string    { return m.cfg.SocketPath }
func (m *Manager) SetOnChange(fn func()) { m.mu.Lock(); m.onChange = fn; m.mu.Unlock() }

func (m *Manager) Mode() (enabled, autoStart bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.enabled, m.autoStart
}

type providerGeneration struct {
	ctx    context.Context
	cancel context.CancelFunc
}

type generationKey struct{}

func (m *Manager) generationLocked(ctx context.Context) (*providerGeneration, error) {
	current := m.generation
	bound, _ := ctx.Value(generationKey{}).(*providerGeneration)
	if current == nil || bound != nil && bound != current {
		return nil, ErrDisabled
	}
	return current, ctx.Err()
}

func (m *Manager) resetGenerationLocked() {
	if m.generation != nil {
		m.generation.cancel()
		m.generation = nil
	}
	m.caps = nil
	m.readyErr = ErrDisabled
	m.status = app.ProviderStatus{Health: "disabled", Protocol: 2}
	if m.enabled && !m.stopped {
		ctx, cancel := context.WithCancel(context.Background())
		m.generation = &providerGeneration{ctx: ctx, cancel: cancel}
		m.readyErr = ErrUnavailable
		m.status.Health = "unavailable"
	}
}

func (m *Manager) SetMode(enabled, autoStart bool) {
	m.mu.Lock()
	enabledChanged := m.enabled != enabled
	if !enabledChanged && m.autoStart == autoStart {
		m.mu.Unlock()
		return
	}
	m.enabled, m.autoStart = enabled, autoStart
	m.cancelAutoStartLocked()
	if enabledChanged {
		m.resetGenerationLocked()
	}
	if m.running && enabled {
		if enabledChanged {
			m.startPollingLocked()
		}
		if enabledChanged || m.canAutoStartLocked() {
			go m.initializerLocked(context.Background())()
		}
	}
	cb := m.onChange
	m.mu.Unlock()
	if enabledChanged && cb != nil {
		cb()
	}
}

func (m *Manager) canAutoStartLocked() bool {
	return m.autoStart && !m.cfg.ConnectOnly
}

func (m *Manager) cancelAutoStartLocked() {
	if m.cancelAutoStart != nil {
		m.cancelAutoStart()
		m.cancelAutoStart = nil
	}
}

func (m *Manager) startPollingLocked() {
	ctx := context.WithValue(m.generation.ctx, generationKey{}, m.generation)
	m.wg.Add(1)
	go m.pollLoop(ctx)
}

func (m *Manager) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	if m.running || m.stopping != nil {
		m.mu.Unlock()
		return nil
	}
	m.running, m.stopped = true, false
	if !m.enabled {
		m.mu.Unlock()
		return nil
	}
	if m.generation == nil {
		m.resetGenerationLocked()
	}
	m.startPollingLocked()
	initialize := m.initializerLocked(ctx)
	m.mu.Unlock()
	initialize()
	return nil
}

func socketAbsent(err error) bool {
	var dial *net.OpError
	return errors.Is(err, os.ErrNotExist) ||
		errors.As(err, &dial) && dial.Op == "dial" && dial.Net == "unix" && errors.Is(dial, syscall.ECONNREFUSED)
}

func (m *Manager) startIfAbsent(ctx, startup context.Context, spawn func() error) bool {
	if ctx.Err() != nil || startup.Err() != nil {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	stop := context.AfterFunc(startup, cancel)
	defer stop()
	conn, err := serviceclient.DialVerifiedUnix(probe, &net.Dialer{}, m.SocketPath())
	if conn != nil {
		conn.Close()
	}
	if !socketAbsent(err) || probe.Err() != nil || ctx.Err() != nil || startup.Err() != nil {
		return false
	}
	return spawn() == nil
}

// initializerLocked binds the first probe and any queued spawn to the current mode.
func (m *Manager) initializerLocked(startup context.Context) func() {
	life := context.WithValue(m.generation.ctx, generationKey{}, m.generation)
	autoStart := m.canAutoStartLocked()
	if autoStart {
		life, m.cancelAutoStart = context.WithCancel(life)
	}
	m.wg.Add(1)
	return func() {
		defer m.wg.Done()
		probeCtx, cancel := context.WithTimeout(life, 500*time.Millisecond)
		stop := context.AfterFunc(startup, cancel)
		err := m.Probe(probeCtx)
		stop()
		cancel()
		if !autoStart || !socketAbsent(err) || life.Err() != nil || startup.Err() != nil {
			return
		}

		m.mu.Lock()
		if m.spawning || life.Err() != nil || startup.Err() != nil {
			m.mu.Unlock()
			return
		}
		executable := m.cfg.Executable
		if executable == "" {
			lookPath := m.cfg.LookPath
			if lookPath == nil {
				lookPath = exec.LookPath
			}
			if found, err := lookPath("dolgorae"); err == nil && filepath.IsAbs(found) {
				executable = found
			}
		}
		if executable != "" {
			m.wg.Add(1)
			go m.autoStartOnce(life, startup, executable)
		}
		m.mu.Unlock()
	}
}

func (m *Manager) autoStartOnce(ctx, startup context.Context, executable string) {
	defer m.wg.Done()
	readinessWindow := m.cfg.ReadinessWindow
	if readinessWindow <= 0 {
		readinessWindow = 8 * time.Second
	}
	retryInterval := m.cfg.AutoStartRetryInterval
	if retryInterval <= 0 {
		retryInterval = 150 * time.Millisecond
	}
	if !m.startIfAbsent(ctx, startup, func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.spawning || !m.running || !m.enabled || !m.canAutoStartLocked() || ctx.Err() != nil || startup.Err() != nil {
			return ErrDisabled
		}
		var timer *time.Timer
		finish := func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.spawnTimer == timer {
				timer.Stop()
				m.spawnTimer = nil
				m.spawning = false
			}
		}
		if err := m.spawnDetached(executable, finish); err != nil {
			return err
		}
		m.spawning = true
		timer = time.AfterFunc(readinessWindow, finish)
		m.spawnTimer = timer
		return nil
	}) {
		return
	}
	deadline := time.Now().Add(readinessWindow)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		probeCtx, cancel := context.WithTimeout(ctx, time.Second)
		err := m.Probe(probeCtx)
		cancel()
		if err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryInterval):
		}
	}
}

// Stop closes the client generation and waits for Gul's background work.
// The independent Dolgorae daemon keeps running.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	if m.stopping == nil && !m.stopped {
		m.running, m.stopped = false, true
		m.cancelAutoStartLocked()
		m.resetGenerationLocked()
		done := make(chan struct{})
		m.stopping = done
		go func() {
			m.wg.Wait()
			m.mu.Lock()
			m.client.CloseIdleConnections()
			close(done)
			m.stopping = nil
			m.mu.Unlock()
		}()
	}
	done := m.stopping
	m.mu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) pollLoop(ctx context.Context) {
	defer m.wg.Done()
	ticker := time.NewTicker(m.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = m.Probe(probeCtx)
			cancel()
		}
	}
}

func (m *Manager) spawnDetached(executable string, onExit func()) error {
	args := []string{"serve"}
	if m.cfg.HomeDir != "" {
		args = append(args, "--home", m.cfg.HomeDir)
	}
	if m.cfg.SocketPath != "" {
		args = append(args, "--socket", m.cfg.SocketPath)
	}
	cmd := exec.Command(executable, args...)
	environ := cmd.Environ()
	cmd.Env = make([]string, 0, len(environ))
	for _, entry := range environ {
		key, _, _ := strings.Cut(entry, "=")
		if key != "AQUARIUM_CONTEXT" && key != "DOLGORAE_ACTOR_TOKEN" {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
		onExit()
	}()
	return nil
}

// Probe refreshes health and capabilities from Dolgorae v2.
func (m *Manager) Probe(ctx context.Context) error {
	ctx, err := m.client.Bind(ctx)
	if err != nil {
		return err
	}
	m.probeMu.Lock()
	defer m.probeMu.Unlock()
	status := app.ProviderStatus{Health: "unavailable", Protocol: 2}
	h, err := m.client.Health(ctx)
	var caps Capabilities
	if err == nil {
		if h.Status != "ok" || h.APIVersion != APIVersion {
			status.Health, status.Version = "incompatible", h.Version
			err = errors.New("dolgorae daemon is not v2 compatible")
		} else {
			caps, err = m.client.Capabilities(ctx)
		}
	}
	m.mu.Lock()
	if _, currentErr := m.generationLocked(context.WithoutCancel(ctx)); currentErr != nil {
		m.mu.Unlock()
		return currentErr
	}
	if ctx.Err() == context.Canceled || err == nil && ctx.Err() != nil {
		m.mu.Unlock()
		return ctx.Err()
	}
	prevReady := m.status.ChannelReady
	m.caps, m.readyErr = nil, err
	if err == nil {
		m.caps = &caps
		if m.spawnTimer != nil {
			m.spawnTimer.Stop()
			m.spawnTimer = nil
			m.spawning = false
		}
		status = app.ProviderStatus{
			Health:              "ready",
			Version:             h.Version,
			Protocol:            2,
			ChannelReady:        true,
			PersistentRuns:      true,
			EventReplay:         true,
			Artifacts:           true,
			ReaderWriter:        true,
			DedicatedWriter:     true,
			DurableWriter:       true,
			FirstWriteViaSubmit: true,
		}
	}
	m.status = status
	cb := m.onChange
	m.mu.Unlock()
	if prevReady != status.ChannelReady && cb != nil {
		cb()
	}
	return err
}

func (m *Manager) Ready(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.RLock()
	err := m.readyErr
	m.mu.RUnlock()
	return err
}

func (m *Manager) Status() app.ProviderStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

// RegistryHealth reflects the last v2 probe without contacting the daemon.
func (m *Manager) RegistryHealth() domain.ToolHealth {
	m.mu.RLock()
	defer m.mu.RUnlock()
	switch {
	case m.status.ChannelReady:
		return domain.ToolCompatible
	case m.status.Health == "incompatible":
		return domain.ToolIncompatible
	case socketAbsent(m.readyErr):
		return domain.ToolStopped
	default:
		return domain.ToolUnavailable
	}
}

func (m *Manager) Capabilities() *Capabilities {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.caps == nil {
		return nil
	}
	cp := *m.caps
	cp.Drivers = append([]DriverCapabilities(nil), m.caps.Drivers...)
	if m.caps.ContextRefs != nil {
		refs := *m.caps.ContextRefs
		cp.ContextRefs = &refs
	}
	return &cp
}

var (
	_ app.LifecyclePort       = (*Manager)(nil)
	_ app.ProviderPort        = (*Manager)(nil)
	_ app.ProviderDiagnostics = (*Manager)(nil)
)
