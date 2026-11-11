package host

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestNativeOutputBoundCannotBeBypassedByReaderFrom(t *testing.T) {
	output := &boundedOutput{limit: 1 << 20}
	// Hide WriterTo so io.Copy also exercises the destination's interface set.
	source := struct{ io.Reader }{strings.NewReader(strings.Repeat("x", (1<<20)+1))}
	_, err := io.Copy(output, source)
	if !errors.Is(err, errUnsafeServe) || !output.overflow || output.buffer.Len() > 1<<20 {
		t.Fatalf("oversized output lost its bound or unsafe classification: bytes=%d overflow=%t err=%v", output.buffer.Len(), output.overflow, err)
	}
}

func TestNativeNodeAddressesFenceSelfServeAndMissingProof(t *testing.T) {
	var status map[string]any
	if err := json.Unmarshal(serveSnapshot(18443, false), &status); err != nil {
		t.Fatal(err)
	}
	status["TCP"].(map[string]any)["8443"] = map[string]any{"HTTPS": true}
	status["Web"].(map[string]any)["gul.tail123.ts.net:8443"] = map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "https://100.64.0.1"}}}
	status["AllowFunnel"] = map[string]any{"gul.tail123.ts.net:8443": true}
	raw, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	for _, ips := range []string{`["100.64.0.1","fd7a:115c:a1e0::1"]`, `[]`, `["invalid"]`} {
		read := func(_ context.Context, args ...string) ([]byte, error) {
			switch strings.Join(args, " ") {
			case "version --daemon --json":
				return []byte(qualifiedVersion), nil
			case "status --json":
				return []byte(`{"BackendState":"Running","Self":{"Online":true,"DNSName":"gul.tail123.ts.net.","TailscaleIPs":` + ips + `}}`), nil
			default:
				return raw, nil
			}
		}
		evidence, err := (TailscaleInspector{HostPort: "gul.tail123.ts.net:443"}).inspect(t.Context(), read)
		if ips != `["100.64.0.1","fd7a:115c:a1e0::1"]` {
			if !errors.Is(err, errUnsafeServe) {
				t.Fatalf("missing/invalid node address proof not unsafe: %v", err)
			}
			continue
		}
		if err != nil || len(evidence.NodeAddresses) != 2 {
			t.Fatalf("node identities lost: %+v %v", evidence, err)
		}
		g := testRemoteGate(&fixtureServe{status: evidence.Status, source: evidence.Complete, addresses: evidence.NodeAddresses})
		if err := g.verify(t.Context()); !errors.Is(err, errUnsafeServe) || g.admission() == nil {
			t.Fatalf("self-Serve reentry admitted: %v", err)
		}
	}
	g := testRemoteGate(&fixtureServe{status: serveSnapshot(18443, false), source: true, addresses: []netip.Addr{}})
	if err := g.verify(t.Context()); !errors.Is(err, errUnsafeServe) {
		t.Fatalf("incomplete node proof admitted: %v", err)
	}
}

func TestServeProofRejectsExpiredAndFutureWallTime(t *testing.T) {
	g := testRemoteGate(&fixtureServe{status: serveSnapshot(18443, false), source: true})
	for _, age := range []time.Duration{-time.Second, serveProofLifetime, serveProofLifetime + time.Second} {
		g.lastGood = time.Now().Add(-age).Round(0)
		if g.admission() == nil {
			t.Fatalf("invalid wall age admitted: %v", age)
		}
	}
	if err := g.verify(t.Context()); err != nil || g.admission() != nil {
		t.Fatalf("fresh proof not restored: %v", err)
	}
}
