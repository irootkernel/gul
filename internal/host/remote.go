package host

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/deployment"
)

// ServeEvidence binds a complete Serve snapshot to the node addresses observed
// in the same read-only probe. Tests supply explicit fixtures.
type ServeEvidence struct {
	Version       string
	Status        []byte
	Complete      bool
	NodeAddresses []netip.Addr
}

// ServeInspector must return when its context is cancelled.
type ServeInspector interface {
	Inspect(context.Context) (ServeEvidence, error)
}

const serveRefreshInterval = 30 * time.Second
const serveProofLifetime = 2 * time.Minute

// A failed status fetch may reuse recent proof; a known unsafe snapshot cannot.
var errUnsafeServe = errors.New("tailnet Serve evidence is unsafe")

type remoteGate struct {
	refreshMu sync.Mutex
	mu        sync.RWMutex
	hostPort  string
	port      uint16
	inspector ServeInspector
	lastGood  time.Time
	version   string
	err       error
}

// Qualified Tailscale Serve preserves the incoming Host, but overwrites these
// proxy headers. Their presence denies local-only routing; it grants no identity
// or authorization. A caller cannot remove the proxy's generated headers.
func proxyMarked(headers http.Header) bool {
	for _, name := range []string{"X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-For", "Forwarded", "Tailscale-Funnel-Request"} {
		if headerPresent(headers, name) {
			return true
		}
	}
	return false
}

func headerPresent(headers http.Header, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// verify is called only by startup, the background worker and explicit tests.
// Native I/O never holds the snapshot lock used by request admission.
func (g *remoteGate) verify(ctx context.Context) error {
	g.refreshMu.Lock()
	defer g.refreshMu.Unlock()
	var err error
	var version string
	if g.inspector == nil {
		err = errUnsafeServe
	} else {
		var evidence ServeEvidence
		evidence, err = g.inspector.Inspect(ctx)
		version = evidence.Version
		if err == nil && len(evidence.NodeAddresses) == 0 {
			err = errors.Join(errUnsafeServe, errors.New("Tailscale node addresses are missing"))
		}
		if err == nil {
			if invalid := deployment.ValidateServeStatus(evidence.Status, deployment.ServeExpectation{HostPort: g.hostPort, LoopbackPort: g.port, NodeAddresses: evidence.NodeAddresses, Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: evidence.Complete}); invalid != nil {
				err = errors.Join(errUnsafeServe, invalid)
			}
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.err = err
	if err == nil {
		g.lastGood = time.Now()
		g.version = version
	} else if errors.Is(err, errUnsafeServe) {
		g.lastGood = time.Time{}
		g.version = ""
	}
	return err
}

func (g *remoteGate) admission() error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	now := time.Now()
	// Also bound wall age: monotonic time may pause during system sleep.
	wallAge := now.Round(0).Sub(g.lastGood.Round(0))
	if !g.lastGood.IsZero() && now.Sub(g.lastGood) >= 0 && now.Sub(g.lastGood) < serveProofLifetime && wallAge >= 0 && wallAge < serveProofLifetime {
		return nil
	}
	if g.err != nil {
		return g.err
	}
	return errors.New("tailnet Serve proof is missing or expired")
}

func (g *remoteGate) start(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(serveRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				probe, cancel := context.WithTimeout(ctx, 3*time.Second)
				_ = g.verify(probe)
				cancel()
			}
		}
	}()
	return done
}

func (g *remoteGate) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if headerPresent(r.Header, "Tailscale-Funnel-Request") {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Funnel access is forbidden", http.StatusForbidden)
			return
		}
		host, _, _ := net.SplitHostPort(g.hostPort)
		origin, _ := remoteOrigin(g.hostPort)
		if r.Host == g.hostPort || r.Host == host || r.Header.Get("Origin") == origin {
			if g.admission() != nil {
				w.Header().Set("Cache-Control", "no-store")
				http.Error(w, "tailnet access unavailable; verify Serve and disable Funnel for Gul", http.StatusServiceUnavailable)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func remoteOrigin(hostPort string) (string, error) {
	host, port, e := deployment.ParseTailnetEndpoint(hostPort)
	if e != nil {
		return "", e
	}
	if port == "443" {
		return "https://" + host, nil
	}
	return "https://" + hostPort, nil
}
