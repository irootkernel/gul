package deployment

import (
	"encoding/json"
	"os"
	"testing"
)

func TestServeAllowsOnlyDisjointForeignRoutes(t *testing.T) {
	base, err := os.ReadFile("testdata/serve-valid.json")
	if err != nil {
		t.Fatal(err)
	}
	want := ServeExpectation{HostPort: "gul.tail123.ts.net:443", LoopbackPort: 18443, Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: true}
	foreign := func() map[string]any {
		return map[string]any{
			"TCP":         map[string]any{"8771": map[string]any{"HTTPS": true}},
			"Web":         map[string]any{"other.tail123.ts.net:8771": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "http://127.0.0.1:3000"}}}},
			"AllowFunnel": map[string]any{"other.tail123.ts.net:8771": true},
		}
	}
	for _, test := range []struct {
		name    string
		edit    func(map[string]any, map[string]any)
		wantErr bool
	}{
		{"foreign background Funnel", func(root, _ map[string]any) { root["AllowFunnel"] = map[string]any{"other.tail123.ts.net:8443": true} }, false},
		{"foreign foreground Funnel", func(_, _ map[string]any) {}, false},
		{"Gul Funnel alias", func(root, _ map[string]any) { root["AllowFunnel"] = map[string]any{"other.tail123.ts.net:443": true} }, true},
		{"malformed Funnel key", func(root, _ map[string]any) { root["AllowFunnel"] = map[string]any{"gul.tail123.ts.net": true} }, true},
		{"foreground Gul TCP", func(_, fg map[string]any) {
			fg["TCP"].(map[string]any)["443"] = map[string]any{"HTTPS": true}
		}, true},
		{"foreground Gul TCP only", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{}
			fg["TCP"] = map[string]any{"443": map[string]any{"TCPForward": "127.0.0.1:3000"}}
		}, true},
		{"foreground Gul Web alias", func(_, fg map[string]any) {
			fg["TCP"].(map[string]any)["443"] = map[string]any{"HTTPS": true}
			fg["Web"] = map[string]any{"alias.tail123.ts.net:443": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Text": "alias"}}}}
		}, true},
		{"background Gul Web alias", func(root, _ map[string]any) {
			root["Web"].(map[string]any)["alias.tail123.ts.net:443"] = map[string]any{"Handlers": map[string]any{"/": map[string]any{"Text": "alias"}}}
		}, true},
		{"foreground Gul Funnel", func(_, fg map[string]any) { fg["AllowFunnel"] = map[string]any{"alias.tail123.ts.net:443": true} }, true},
		{"foreground malformed Funnel", func(_, fg map[string]any) { fg["AllowFunnel"] = map[string]any{"*": true} }, true},
		{"foreground Gul proxy", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{"other.tail123.ts.net:8771": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "https+insecure://127.0.0.1:18443"}}}}
		}, true},
		{"foreground Gul forward", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{}
			fg["TCP"] = map[string]any{"8771": map[string]any{"TCPForward": "127.0.0.1:18443"}}
		}, true},
		{"foreground Unix proxy", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{"other.tail123.ts.net:8771": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "unix:/private/owned.sock"}}}}
		}, true},
		{"foreground relative Unix forward", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{}
			fg["TCP"] = map[string]any{"8771": map[string]any{"TCPForward": "unix:8080"}}
		}, true},
		{"foreground Unix forward", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{}
			fg["TCP"] = map[string]any{"8771": map[string]any{"TCPForward": "unix:/private/owned.sock"}}
		}, true},
		{"foreground mixed delivery", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{"other.tail123.ts.net:8771": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "http://127.0.0.1:3000", "Text": "extra"}}}}
		}, true},
		{"foreground unknown", func(_, fg map[string]any) { fg["NewRoute"] = true }, true},
		{"foreground nested", func(_, fg map[string]any) { fg["Foreground"] = map[string]any{"nested": foreign()} }, true},
		{"foreground service", func(_, fg map[string]any) { fg["Services"] = map[string]any{"svc:other": map[string]any{}} }, true},
		{"foreground null", func(root, _ map[string]any) { root["Foreground"] = map[string]any{"foreign": nil} }, true},
		{"foreground empty", func(root, _ map[string]any) { root["Foreground"] = map[string]any{"foreign": map[string]any{}} }, true},
		{"foreground is not Gul root", func(root, _ map[string]any) {
			delete(root["TCP"].(map[string]any), "443")
			delete(root["Web"].(map[string]any), want.HostPort)
		}, true},
		{"foreign null Web", func(_, fg map[string]any) { fg["Web"] = map[string]any{"other.tail123.ts.net:8771": nil} }, true},
		{"foreign malformed proxy", func(_, fg map[string]any) {
			fg["Web"] = map[string]any{"other.tail123.ts.net:8771": map[string]any{"Handlers": map[string]any{"/": map[string]any{"Proxy": "unknown:18443"}}}}
		}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var root map[string]any
			if err := json.Unmarshal(base, &root); err != nil {
				t.Fatal(err)
			}
			fg := foreign()
			root["Foreground"] = map[string]any{"foreign": fg}
			test.edit(root, fg)
			status, err := json.Marshal(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateServeStatus(status, want); (err != nil) != test.wantErr {
				t.Fatalf("ValidateServeStatus: %v; want error %t", err, test.wantErr)
			}
		})
	}
}
