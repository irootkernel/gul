package host

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/delivery/api"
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
	disabled  bool
	hostPort  string
	port      uint16
	inspector ServeInspector
	checked   bool
	lastGood  time.Time
	version   string
	err       error
	reason    string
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
	var reason string
	if g.inspector == nil {
		err = errUnsafeServe
		reason = "serve_unsafe"
	} else {
		var evidence ServeEvidence
		evidence, err = g.inspector.Inspect(ctx)
		version = evidence.Version
		if g.disabled {
			if err == nil {
				if invalid := deployment.ValidateServeDisabled(evidence.Status, g.port); invalid != nil {
					err = errors.Join(errUnsafeServe, invalid)
					reason = deployment.ServeFailureReason(invalid)
				} else {
					reason = "disabled_clean"
				}
			} else if errors.Is(err, ErrTailscaleUnavailable) {
				err = nil
				reason = "tailscale_unavailable"
			} else {
				reason = classifyServeReason(err)
			}
		} else {
			if err == nil && len(evidence.NodeAddresses) == 0 {
				err = errors.Join(errUnsafeServe, errors.New("Tailscale node addresses are missing"))
				reason = "node_mismatch"
			}
			if err == nil {
				if invalid := deployment.ValidateServeStatus(evidence.Status, deployment.ServeExpectation{HostPort: g.hostPort, LoopbackPort: g.port, NodeAddresses: evidence.NodeAddresses, Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: evidence.Complete}); invalid != nil {
					err = errors.Join(errUnsafeServe, invalid)
					reason = deployment.ServeFailureReason(invalid)
				} else {
					reason = "verified"
				}
			} else {
				reason = classifyServeReason(err)
			}
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.checked = true
	g.err = err
	g.reason = reason
	if err == nil {
		g.lastGood = time.Now()
		g.version = version
	} else if errors.Is(err, errUnsafeServe) {
		g.lastGood = time.Time{}
		g.version = ""
	}
	return err
}

func classifyServeReason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrTailscaleUnavailable):
		return "tailscale_unavailable"
	case strings.Contains(err.Error(), "does not match"):
		return "node_mismatch"
	default:
		if r := deployment.ServeFailureReason(err); r != "serve_unsafe" {
			return r
		}
		return "serve_unsafe"
	}
}

func (g *remoteGate) admission() error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.disabled {
		return errors.New("remote access disabled")
	}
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

func (g *remoteGate) diagnosticState() (checked, unsafe bool, version, reason string) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.checked, g.err != nil && errors.Is(g.err, errUnsafeServe), g.version, g.reason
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

// protectIngress admits direct loopback requests and verified Tailnet requests.
func protectIngress(localHost, remoteOrigin string, remote *remoteGate, next http.Handler) http.Handler {
	remoteHost := strings.TrimPrefix(remoteOrigin, "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deny := func(status int, code, reason, ingressClass, message string) {
			api.ObserveRejection(r.Context(), code, reason, ingressClass)
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, message, status)
		}
		if headerPresent(r.Header, "Tailscale-Funnel-Request") {
			deny(http.StatusForbidden, "permission_denied", "funnel_forbidden", "remote", "Funnel access is forbidden")
			return
		}
		origins := r.Header.Values("Origin")
		sameOrigin := func(origin string) bool {
			return len(origins) == 0 || len(origins) == 1 && origins[0] == origin
		}
		renderNullOrigin := len(origins) == 1 && origins[0] == "null" &&
			(r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			contracts.IsRenderProxyPath(r.URL.EscapedPath())
		switch {
		case r.Host == localHost && api.DirectLoopbackTLS(r) && sameOrigin("https://"+localHost):
			api.SetIngressClass(r.Context(), "local")
			next.ServeHTTP(w, r)
		case remote != nil && !remote.disabled && remoteOrigin != "" && r.TLS != nil && r.Host == remoteHost && (sameOrigin(remoteOrigin) || renderNullOrigin):
			api.SetIngressClass(r.Context(), "remote")
			if remote.admission() != nil {
				deny(http.StatusServiceUnavailable, "unavailable", "tailnet_serve_unavailable", "remote", "tailnet access unavailable; verify Serve and disable Funnel for Gul")
				return
			}
			next.ServeHTTP(w, api.WithVerifiedServe(r))
		default:
			deny(http.StatusForbidden, "permission_denied", "origin_or_host_denied", "", "Gul host unavailable")
		}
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

func admittedLibraryIngress(r *http.Request, tailnetOrigin string) bool {
	return tailnetOrigin != "" && r.TLS != nil && r.Host == strings.TrimPrefix(tailnetOrigin, "https://")
}
