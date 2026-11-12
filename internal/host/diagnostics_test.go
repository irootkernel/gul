package host

import (
	"context"
	"crypto/tls"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
)

func TestDiagnosticHostFactsNeverInspectOrRefreshServe(t *testing.T) {
	now := time.Now()
	pem, err := issueCertificate(now)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(pem)
	cert, err := parseCertificate(pem, now)
	if err != nil {
		t.Fatal(err)
	}
	inspections := 0
	gate := &remoteGate{lastGood: time.Now(), version: "1.102.4", inspector: inspectorFunc(func(context.Context) ([]byte, bool, error) {
		inspections++
		t.Fatal("diagnostic invoked a native Serve inspector")
		return nil, false, nil
	})}
	h := newDiagnostics(nil, nil, cert, gate)
	facts := h.HostFacts()
	if facts.Certificate != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY || facts.Serve != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_READY || facts.TailscaleVersion != "1.102.4" || inspections != 0 {
		t.Fatal("held host facts lost", facts, inspections)
	}
	gate.lastGood = time.Now().Add(-serveProofLifetime)
	facts = h.HostFacts()
	if facts.Serve != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED || inspections != 0 {
		t.Fatal("expired proof refreshed or admitted", facts)
	}
	facts = newDiagnostics(nil, nil, tls.Certificate{}, nil).HostFacts()
	if facts.Certificate != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_BLOCKED || facts.Serve != pb.DiagnosticHealth_DIAGNOSTIC_HEALTH_NOT_PRESENT {
		t.Fatal("missing facts became ready", facts)
	}
}
