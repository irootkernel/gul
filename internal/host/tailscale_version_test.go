package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestServeVersionMinimumAndIdentity(t *testing.T) {
	var base map[string]string
	if err := json.Unmarshal([]byte(qualifiedVersion), &base); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, version, long, commit string
		valid                       bool
	}{
		{"minimum", "1.102.4", "1.102.4-t3caf7d9e7-g084ee3b64", base["gitCommit"], true},
		{"installed", "1.104.2", "1.104.2-tc3430f0d2-g598b63867", "c3430f0d2b8a1d646ad3ae867e3470bac07f1fe0", true},
		{"newer patch", "1.102.5", "1.102.5-t3caf7d9e7-g084ee3b64", base["gitCommit"], true},
		{"older patch", "1.102.3", "1.102.3-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"older minor", "1.100.99", "1.100.99-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"old major", "0.999.99", "0.999.99-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"leading zero", "1.0102.4", "1.0102.4-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"overflow", "1.4294967296.4", "1.4294967296.4-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"incomplete", "1.104", "1.104-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"suffix", "1.104.2-beta", "1.104.2-beta-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"long mismatch", "1.104.2", "1.102.4-t3caf7d9e7-g084ee3b64", base["gitCommit"], false},
		{"commit mismatch", "1.102.4", "1.102.4-tc3430f0d2-g084ee3b64", base["gitCommit"], false},
		{"invalid commit", "1.102.4", "1.102.4-t3caf7d9e7-g084ee3b64", "unknown", false},
		{"invalid build", "1.102.4", "1.102.4-t3caf7d9e7-gunknownxx", base["gitCommit"], false},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, _ := json.Marshal(map[string]string{"majorMinorPatch": test.version, "long": test.long, "daemonLong": test.long, "gitCommit": test.commit})
			if got := completeServeVersion(data); got != test.valid {
				t.Fatalf("version admitted=%v, want %v", got, test.valid)
			}
		})
	}
}

func TestInspectorSeparatesFetchLossFromUnsafeEvidence(t *testing.T) {
	for _, step := range []string{"version --daemon --json", "status --json", "serve status --json"} {
		for _, fetchFailure := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fetch=%t", step, fetchFailure), func(t *testing.T) {
				read := func(_ context.Context, args ...string) ([]byte, error) {
					command := strings.Join(args, " ")
					if command == step {
						if fetchFailure {
							return nil, errors.New("transport unavailable")
						}
						return []byte("{}"), nil
					}
					switch command {
					case "version --daemon --json":
						return []byte(qualifiedVersion), nil
					case "status --json":
						return []byte(`{"BackendState":"Running","Self":{"Online":true,"DNSName":"gul.tail123.ts.net.","TailscaleIPs":["100.64.0.1","fd7a:115c:a1e0::1"]}}`), nil
					default:
						return serveSnapshot(18443, false), nil
					}
				}
				evidence, err := (TailscaleInspector{HostPort: "gul.tail123.ts.net:443"}).inspect(t.Context(), read)
				status := evidence.Status
				if fetchFailure {
					if err == nil || errors.Is(err, errUnsafeServe) {
						t.Fatalf("fetch failure wrongly classified: %v", err)
					}
				} else if step == "serve status --json" {
					// Shape/route validation is deliberately performed by the gate.
					g := testRemoteGate(&fixtureServe{status: status, source: true})
					if err := g.verify(t.Context()); !errors.Is(err, errUnsafeServe) {
						t.Fatalf("bad route proof not unsafe: %v", err)
					}
				} else if !errors.Is(err, errUnsafeServe) {
					t.Fatalf("known bad evidence not unsafe: %v", err)
				}
			})
		}
	}
}
