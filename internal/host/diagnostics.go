package host

import (
	"crypto/tls"
	"crypto/x509"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/storage"
)

func newDiagnostics(core *app.Core, store *storage.Store, cert tls.Certificate, remote *remoteGate) *api.DiagnosticsHandler {
	var leaf *x509.Certificate
	if len(cert.Certificate) == 1 {
		leaf, _ = x509.ParseCertificate(cert.Certificate[0])
	}
	return &api.DiagnosticsHandler{Core: core, Store: store, HostFacts: func() api.DiagnosticHostFacts {
		facts := api.DiagnosticHostFacts{
			Certificate: pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED,
			Serve:       pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT,
		}
		now := time.Now()
		if leaf != nil && !now.Before(leaf.NotBefore) && now.Before(leaf.NotAfter) {
			facts.Certificate = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY
		}
		if remote != nil {
			facts.Serve = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED
			if remote.admission() == nil {
				facts.Serve = pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY
			}
			remote.mu.RLock()
			facts.TailscaleVersion = remote.version
			remote.mu.RUnlock()
		}
		return facts
	}}
}
