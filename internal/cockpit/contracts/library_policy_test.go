package contracts

import (
	"encoding/json"
	"testing"
)

func TestLibraryPolicySelectsSingleGatewayUpstreamAndChecksCollisions(t *testing.T) {
	const shell = "https://gul.fixture.ts.net"
	const desktop = "http://127.0.0.1:17425"
	const upstream = "http://127.0.0.1:23001"
	bindings, _ := json.Marshal(map[string]any{
		"local":    []string{upstream},
		"upstream": []any{},
		"remote":   []any{},
	})
	desc := Describe{
		InstanceID:     "fixture",
		ContentOrigins: []string{upstream},
		OriginBindings: bindings,
	}
	remotePolicy, err := SelectLibraryPolicy(desc, shell+":443", "socket", nil)
	if err != nil || remotePolicy.Upstream != upstream || remotePolicy.Shell != shell || remotePolicy.Key == "" {
		t.Fatalf("unexpected remote single-gateway policy: %+v (%v)", remotePolicy, err)
	}
	desktopPolicy, err := SelectLibraryPolicy(desc, desktop, "socket", nil)
	if err != nil || desktopPolicy.Upstream != upstream || desktopPolicy.Shell != desktop || desktopPolicy.Key == remotePolicy.Key {
		t.Fatalf("unexpected desktop single-gateway policy: %+v (%v)", desktopPolicy, err)
	}
	differentSocket, err := SelectLibraryPolicy(desc, shell, "new-socket", nil)
	if err != nil || differentSocket.Key == remotePolicy.Key {
		t.Fatalf("binding change did not rotate policy key: %+v (%v)", differentSocket, err)
	}
	noBindings := Describe{InstanceID: "fixture", ContentOrigins: []string{upstream}}
	if got, err := SelectLibraryPolicy(noBindings, shell, "socket", nil); err != nil || got.Upstream != upstream {
		t.Fatalf("describe without content_origin_bindings failed: %+v (%v)", got, err)
	}

	for _, test := range []struct {
		name     string
		desc     Describe
		shell    string
		reserved []string
	}{
		{"Gul collision", desc, shell, []string{upstream}},
		{"shell collision", desc, upstream, nil},
		{"empty content origins", Describe{InstanceID: "fixture"}, shell, nil},
		{"duplicate flat entry", Describe{InstanceID: "fixture", ContentOrigins: []string{upstream, upstream}, OriginBindings: bindings}, shell, nil},
		{"non-loopback local binding", Describe{InstanceID: "fixture", ContentOrigins: []string{"https://fixture.ts.net:24443"}}, shell, nil},
		{"invalid port", Describe{InstanceID: "fixture", ContentOrigins: []string{"http://127.0.0.1:65536"}}, shell, nil},
		{"unknown bindings key", Describe{InstanceID: "fixture", ContentOrigins: []string{upstream}, OriginBindings: json.RawMessage(`{"future":true}`)}, shell, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := SelectLibraryPolicy(test.desc, test.shell, "socket", test.reserved); err == nil {
				t.Fatalf("malformed or colliding policy accepted: %+v", got)
			}
		})
	}
}
