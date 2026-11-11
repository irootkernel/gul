package config

import "testing"

func TestSettingsEndpointUsesHostStartupContract(t *testing.T) {
	for _, tc := range []struct{ input, endpoint, url string }{
		{"mac.example.ts.net", "mac.example.ts.net:443", "https://mac.example.ts.net/"},
		{"mac.example.ts.net:443", "mac.example.ts.net:443", "https://mac.example.ts.net/"},
		{"mac.example.ts.net:8443", "mac.example.ts.net:8443", "https://mac.example.ts.net:8443/"},
	} {
		got, err := NormalizeTailnetEndpoint(tc.input)
		if err != nil || got != tc.endpoint || TailnetURL(got) != tc.url {
			t.Fatalf("%q: %q %v", tc.input, got, err)
		}
		r := initial()
		r.TailnetHost = got
		if !Valid(r) {
			t.Fatal("UI normalized endpoint cannot be loaded at startup", got)
		}
	}
	for _, value := range []string{"example.com", "UPPER.ts.net", "user@mac.ts.net", "mac.ts.net/path", "mac.ts.net?secret=1", "mac.ts.net:0", "mac.ts.net:0443", "mac.ts.net:65536"} {
		if _, err := NormalizeTailnetEndpoint(value); err == nil {
			t.Fatalf("accepted unsupported endpoint %q", value)
		}
	}
}
