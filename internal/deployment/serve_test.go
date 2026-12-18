package deployment

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestValidateServeStatus(t *testing.T) {
	want := ServeExpectation{
		HostPort: "gul.tail123.ts.net:443", LoopbackPort: 18443,
		Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: true,
	}
	valid, err := os.ReadFile("testdata/serve-valid.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateServeStatus(valid, want); err != nil {
		t.Fatalf("valid status: %v", err)
	}
	for _, name := range []string{"serve-funnel.json", "serve-uds.json", "serve-misroute.json"} {
		t.Run(name, func(t *testing.T) {
			status, err := os.ReadFile("testdata/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if !json.Valid(status) {
				t.Fatal("negative deployment fixture must reach policy validation")
			}
			if err := ValidateServeStatus(status, want); err == nil {
				t.Fatal("unsafe Serve status accepted")
			}
		})
	}
	for _, test := range []struct{ name, before, after string }{
		{"HTTP ingress", `"HTTPS": true`, `"HTTP": true`},
		{"TCP forward", `"HTTPS": true`, `"TCPForward": "unix:/private/gul.sock"`},
		{"extra mount", `"/": {"Proxy": "https+insecure://127.0.0.1:18443"}`, `"/": {"Proxy": "https+insecure://127.0.0.1:18443"}, "/admin": {"Text": "open"}`},
		{"alternate proxy", `http://127.0.0.1:8080`, `http://127.0.0.1:18443`},
		{"alternate zero-prefixed proxy", `http://127.0.0.1:8080`, `http://127.0.0.1:018443`},
		{"alternate zero-prefixed HTTPS proxy", `http://127.0.0.1:8080`, `https+insecure://127.0.0.1:00018443`},
		{"other TCP forward", `"8443": {"HTTPS": true}`, `"8443": {"TCPForward": "127.0.0.1:18443"}`},
		{"other zero-prefixed TCP forward", `"8443": {"HTTPS": true}`, `"8443": {"TCPForward": "127.0.0.1:018443"}`},
		{"other Unix socket", `http://127.0.0.1:8080`, `unix:/private/dolgorae.sock`},
		{"other TCP Unix socket", `"8443": {"HTTPS": true}`, `"8443": {"TCPForward": "unix:/private/dolgorae.sock"}`},
		{"foreground", `"TCP":`, `"Foreground": {"session": {}}, "TCP":`},
		{"services", `"TCP":`, `"Services": {"svc:gul": {}}, "TCP":`},
		{"unknown field", `"TCP":`, `"Unknown": true, "TCP":`},
	} {
		t.Run(test.name, func(t *testing.T) {
			status := strings.Replace(string(valid), test.before, test.after, 1)
			if err := ValidateServeStatus([]byte(status), want); err == nil {
				t.Fatal("unsafe Serve status accepted")
			}
		})
	}
	for _, status := range [][]byte{nil, []byte(`null`), []byte(`{}`), append(valid, []byte(` {}`)...)} {
		if err := ValidateServeStatus(status, want); err == nil {
			t.Fatalf("invalid status accepted: %q", status)
		}
	}
	withoutProof := want
	withoutProof.Authenticated = false
	if err := ValidateServeStatus(valid, withoutProof); err == nil {
		t.Fatal("unauthenticated listener accepted")
	}
	withoutProof = want
	withoutProof.LocalCertificateVerified = false
	if err := ValidateServeStatus(valid, withoutProof); err == nil {
		t.Fatal("unverified certificate accepted")
	}
	withoutProof = want
	withoutProof.NoServiceRoutesVerified = false
	if err := ValidateServeStatus(valid, withoutProof); err == nil {
		t.Fatal("unverified service routes accepted")
	}
}

func TestValidateServeStatusImplicitProxyPort(t *testing.T) {
	valid, err := os.ReadFile("testdata/serve-valid.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		port    uint16
		proxy   string
		wantErr bool
	}{
		{"HTTP default targets Gul", 80, "http://127.0.0.1", true},
		{"HTTPS default targets Gul", 443, "https://127.0.0.1/", true},
		{"insecure HTTPS default targets Gul", 443, "https+insecure://127.0.0.1", true},
		{"HTTP default targets another port", 443, "http://127.0.0.1/", false},
		{"HTTPS default targets another port", 80, "https://127.0.0.1", false},
		{"insecure HTTPS default targets another port", 80, "https+insecure://127.0.0.1/", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := ServeExpectation{
				HostPort: "gul.tail123.ts.net:443", LoopbackPort: test.port,
				Authenticated: true, LocalCertificateVerified: true, NoServiceRoutesVerified: true,
			}
			status := strings.Replace(string(valid), ":18443", ":"+strconv.FormatUint(uint64(test.port), 10), 1)
			status = strings.Replace(status, "http://127.0.0.1:8080", test.proxy, 1)
			if err := ValidateServeStatus([]byte(status), want); (err != nil) != test.wantErr {
				t.Fatalf("ValidateServeStatus() = %v, want error %t", err, test.wantErr)
			}
		})
	}
}

func TestValidateServeDisabledCatchesServices(t *testing.T) {
	targetingService := []byte(`{"TCP":{},"Web":{},"Services":{"svc:gul":{"Web":{"svc.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"https+insecure://127.0.0.1:17424"}}}}}}}`)
	if err := ValidateServeDisabled(targetingService, 17424); !errors.Is(err, ErrServeStaleWhenDisabled) {
		t.Fatalf("expected ErrServeStaleWhenDisabled for Service proxy, got %v", err)
	}
	tcpForwardService := []byte(`{"Services":{"svc:gul":{"TCP":{"443":{"TCPForward":"127.0.0.1:17424"}}}}}`)
	if err := ValidateServeDisabled(tcpForwardService, 17424); !errors.Is(err, ErrServeStaleWhenDisabled) {
		t.Fatalf("expected ErrServeStaleWhenDisabled for Service TCPForward, got %v", err)
	}
	unrelatedService := []byte(`{"Services":{"svc:other":{"Web":{"other.tail123.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000"}}}}}}}`)
	if err := ValidateServeDisabled(unrelatedService, 17424); err != nil {
		t.Fatalf("unrelated Service rejected: %v", err)
	}
	malformedService := []byte(`{"Services":{"svc:broken":null}}`)
	if err := ValidateServeDisabled(malformedService, 17424); !errors.Is(err, ErrServeStatusInvalid) {
		t.Fatalf("expected ErrServeStatusInvalid for null Service, got %v", err)
	}
	wrongTypeService := []byte(`{"Services":{"svc:broken":{"TCP":42}}}`)
	if err := ValidateServeDisabled(wrongTypeService, 17424); !errors.Is(err, ErrServeStatusInvalid) {
		t.Fatalf("expected ErrServeStatusInvalid for non-object TCP in Service, got %v", err)
	}
	staticText := []byte(`{"Web":{"svc.tail123.ts.net:443":{"Handlers":{"/":{"Text":"http://127.0.0.1:17424"}}}},"Services":{"svc:text":{"Web":{"svc.tail123.ts.net:443":{"Handlers":{"/":{"Text":"127.0.0.1:17424"}}}}}}}`)
	if err := ValidateServeDisabled(staticText, 17424); err != nil {
		t.Fatalf("static Text content falsely rejected: %v", err)
	}
	nestedForeground := []byte(`{"Foreground":{"sess":{"Foreground":{"inner":{"TCP":{"443":{"TCPForward":"127.0.0.1:17424"}}}}}}}`)
	if err := ValidateServeDisabled(nestedForeground, 17424); !errors.Is(err, ErrServeStaleWhenDisabled) {
		t.Fatalf("expected ErrServeStaleWhenDisabled for nested Foreground, got %v", err)
	}
}
