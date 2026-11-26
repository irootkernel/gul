package dolgoraev2

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/rootkernel/gul/internal/app"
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
	// AutoStart spawns a detached `dolgorae serve` (Setsid=true) if the socket is unreachable.
	// Manager.Stop never kills `dolgorae serve`, preserving active turns across Gul restarts.
	AutoStart bool
	// PollInterval controls background readiness probes (default 3s).
	PollInterval time.Duration
}

// Manager connects Gul to an independent `dolgorae serve` daemon and publishes
// health, capabilities, and readiness without owning the daemon's shutdown.
type Manager struct {
	cfg    ManagerConfig
	client *Client

	mu       sync.RWMutex
	health   *Health
	caps     *Capabilities
	readyErr error
	status   app.ProviderStatus
	cancel   context.CancelFunc
	done     chan struct{}
	onChange func()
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
		cfg.SocketPath = DefaultSocketPath(cfg.HomeDir)
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 3 * time.Second
	}
	return &Manager{
		cfg:      cfg,
		client:   NewClient(cfg.SocketPath),
		readyErr: ErrUnavailable,
		status: app.ProviderStatus{
			Health:   "unavailable",
			Protocol: 2,
		},
	}
}

func (m *Manager) Client() *Client       { return m.client }
func (m *Manager) SocketPath() string    { return m.cfg.SocketPath }
func (m *Manager) SetOnChange(fn func()) { m.mu.Lock(); m.onChange = fn; m.mu.Unlock() }

func (m *Manager) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return nil
	}
	life, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.cancel, m.done = cancel, done
	m.mu.Unlock()

	if err := m.Probe(ctx); err != nil && m.cfg.AutoStart && m.cfg.Executable != "" {
		_ = m.spawnDetached()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if ctx.Err() != nil {
				break
			}
			if m.Probe(ctx) == nil {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
	}

	go m.pollLoop(life, done)
	return nil
}

// Stop stops Gul's background health poller and closes idle client sockets.
// It deliberately does NOT terminate `dolgorae serve` so active AI turns survive Gul restarts.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	cancel, done := m.cancel, m.done
	m.cancel, m.done = nil, nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	m.client.CloseIdleConnections()
	return nil
}

func (m *Manager) pollLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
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

func (m *Manager) spawnDetached() error {
	args := []string{"serve"}
	if m.cfg.HomeDir != "" {
		args = append(args, "--home", m.cfg.HomeDir)
	}
	if m.cfg.SocketPath != "" {
		args = append(args, "--socket", m.cfg.SocketPath)
	}
	cmd := exec.Command(m.cfg.Executable, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Release so the OS reaps the independent daemon cleanly without tying its life to Gul.
	return cmd.Process.Release()
}

// Probe refreshes health and capabilities from Dolgorae v2.
func (m *Manager) Probe(ctx context.Context) error {
	h, err := m.client.Health(ctx)
	if err != nil {
		m.setUnavailable(err)
		return err
	}
	if h.Status != "ok" || h.APIVersion != "v2" {
		incompat := errors.New("dolgorae daemon is not v2 compatible")
		m.setIncompatible(h.Version, incompat)
		return incompat
	}
	caps, err := m.client.Capabilities(ctx)
	if err != nil {
		m.setUnavailable(err)
		return err
	}
	m.setReady(h, caps)
	return nil
}

func (m *Manager) setReady(h Health, caps Capabilities) {
	m.mu.Lock()
	prevReady := m.status.ChannelReady
	m.health = &h
	m.caps = &caps
	m.readyErr = nil
	m.status = app.ProviderStatus{
		Health:              "ready",
		Version:             h.Version,
		Protocol:            2,
		ChannelReady:        true,
		PersistentRuns:      true,
		EventReplay:         true,
		ControllerBinding:   false,
		Artifacts:           true,
		ReaderWriter:        true,
		DedicatedWriter:     true,
		DurableWriter:       true,
		FirstWriteViaSubmit: true,
	}
	cb := m.onChange
	m.mu.Unlock()
	if !prevReady && cb != nil {
		cb()
	}
}

func (m *Manager) setIncompatible(version string, err error) {
	m.mu.Lock()
	prevReady := m.status.ChannelReady
	m.readyErr = err
	m.status = app.ProviderStatus{
		Health:       "incompatible",
		Version:      version,
		Protocol:     2,
		ChannelReady: false,
	}
	cb := m.onChange
	m.mu.Unlock()
	if prevReady && cb != nil {
		cb()
	}
}

func (m *Manager) setUnavailable(err error) {
	m.mu.Lock()
	prevReady := m.status.ChannelReady
	m.readyErr = err
	m.status.Health = "unavailable"
	m.status.ChannelReady = false
	cb := m.onChange
	m.mu.Unlock()
	if prevReady && cb != nil {
		cb()
	}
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

func (m *Manager) Capabilities() *Capabilities {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.caps == nil {
		return nil
	}
	cp := *m.caps
	cp.Drivers = append([]DriverCapabilities(nil), m.caps.Drivers...)
	return &cp
}

var (
	_ app.LifecyclePort       = (*Manager)(nil)
	_ app.ProviderPort        = (*Manager)(nil)
	_ app.ProviderDiagnostics = (*Manager)(nil)
)
