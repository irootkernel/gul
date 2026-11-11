package deployment

import (
	"encoding/json"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestForeignRoutesCannotReenterOwnServeEndpoint(t *testing.T) {
	base, err := os.ReadFile("testdata/serve-valid.json")
	if err != nil {
		t.Fatal(err)
	}
	want := ServeExpectation{HostPort: "gul.tail123.ts.net:443", LoopbackPort: 18443,
		NodeAddresses: []netip.Addr{netip.MustParseAddr("100.64.0.1"), netip.MustParseAddr("fd7a:115c:a1e0::1")},
		Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: true}
	for _, background := range []bool{false, true} {
		for _, target := range []struct {
			address string
			refused bool
		}{
			{"gul.tail123.ts.net", true}, {"GUL.TAIL123.TS.NET.:443", true}, {"gul:443", true},
			{"100.64.0.1:443", true}, {"[fd7a:115c:a1e0::1]:443", true}, {"[::ffff:100.64.0.1]:443", true},
			{"[fd7a:115c:a1e0::1%utun9]:443", true}, {"[fd7a:115c:a1e0::1%25utun9]:443", true}, {"[::ffff:100.64.0.1%utun9]:443", true},
			{"localhost:443", false}, {"[::1]:443", false},
			{"other.tail123.ts.net:443", false}, {"100.64.0.2:443", false},
			{"external.example:443", false}, {"gul.tail123.ts.net:8443", false},
		} {
			for _, tcp := range []bool{false, true} {
				if tcp && !strings.Contains(target.address, ":") {
					continue
				}
				t.Run(target.address+map[bool]string{false: "/proxy", true: "/tcp"}[tcp]+map[bool]string{false: "/foreground", true: "/background"}[background], func(t *testing.T) {
					var root map[string]any
					if err := json.Unmarshal(base, &root); err != nil {
						t.Fatal(err)
					}
					tcpRoutes := map[string]any{"8771": map[string]any{"HTTPS": true}}
					webRoutes := map[string]any{"other.tail123.ts.net:8771": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "https://" + target.address}}}}
					if tcp {
						tcpRoutes["8771"] = map[string]any{"TCPForward": target.address}
						webRoutes = map[string]any{}
					}
					funnel := map[string]any{"other.tail123.ts.net:8771": true}
					if background {
						root["TCP"].(map[string]any)["8771"] = tcpRoutes["8771"]
						for key, value := range webRoutes {
							root["Web"].(map[string]any)[key] = value
						}
						root["AllowFunnel"] = funnel
					} else {
						root["Foreground"] = map[string]any{"foreign": map[string]any{"TCP": tcpRoutes, "Web": webRoutes, "AllowFunnel": funnel}}
					}
					data, err := json.Marshal(root)
					if err != nil {
						t.Fatal(err)
					}
					if err := ValidateServeStatus(data, want); (err != nil) != target.refused {
						t.Fatalf("target=%s refused=%t: %v", target.address, target.refused, err)
					}
				})
			}
		}
	}
}

func TestForegroundPortGuardIsIndependentOfWebValidation(t *testing.T) {
	want := ServeExpectation{HostPort: "gul.tail123.ts.net:443", LoopbackPort: 18443}
	for _, raw := range []string{
		"{\"TCP\":{\"443\":{\"TCPForward\":\"127.0.0.1:3000\"}}}",
		"{\"TCP\":{\"443\":{\"HTTPS\":true}},\"Web\":{\"alias.tail123.ts.net:443\":{\"Handlers\":{\"/\":{\"Text\":\"alias\"}}}}}",
	} {
		var config serveConfig
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			t.Fatal(err)
		}
		if err := validateRoutes(config, want, "443", false); err == nil || !strings.Contains(err.Error(), "claims Gul's port") {
			t.Fatalf("own-port guard missing: %v", err)
		}
	}
}
