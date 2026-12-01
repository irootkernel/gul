package contracts

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/rootkernel/gul/internal/domain"
)

const describeFixture = `{
 "schema":"aquarium.describe/v1","tool":"sorage","tool_version":"v1.2.3",
 "instance_id":"installation","peer_check":"path-permissions","manifest":"/aquarium/v1/operations",
 "api":[{"base":"/api/v1","contract":"openapi-3.1","digest":"sha256:44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a","envelope":"sorage.envelope/v1"}],
 "events":[{"mode":"sse","scope":"resource","path":"/jobs/{id}","resync_event":"reset"},{"mode":"poll","scope":"tool","operation":"handoff.list","marker":"updatedSince"}],
 "required_headers":["Aquarium-Origin"],"capabilities":["handoffs"],"content_origins":["https://renderer.example"],
 "errors":[{"code":"CONFLICT","http_status":409,"action_class":"refresh","retryable":false}],
 "future":{"arbitrary":true},"TOOL":"ignored"
}`

const handshakeFixture = `{
 "name":"gaori","version":"v1.2.3","future":{"arbitrary":true},"NAME":"ignored",
 "read_schemas":[
  {"command":"runs list","schema":"gaori.runs-list/v1","remote":true,"local_flags":["--config"],"network_flags":["--refresh"],"local_effects":["lock","cache"]},
  {"command":"","schemas":["gaori.first/v1","gaori.second/v2"],"selector":"contract_generation","remote":false,"class":"read_with_effect","effects":["provider-network"]}
 ],
 "errors":[{"code":"config_not_found","exit_code":2,"action_class":"empty","retryable":false}]
}`

func gaoriRegistration() domain.ToolRegistration {
	return domain.ToolRegistration{ID: domain.ToolGaori, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1", Max: "3"}}
}

func TestReadDescribePreservesFields(t *testing.T) {
	got, err := ReadDescribe([]byte(describeFixture), domain.ToolSorage)
	if err != nil {
		t.Fatal(err)
	}
	want := Describe{
		Schema: describeSchema, Tool: domain.ToolSorage, ToolVersion: "v1.2.3", InstanceID: "installation",
		PeerCheck: "path-permissions", Manifest: "/aquarium/v1/operations",
		API: []API{{Base: "/api/v1", Contract: "openapi-3.1", Digest: RawDigest([]byte("{}")), Envelope: sorageSchema}},
		Events: []EventSource{
			{Mode: "sse", Scope: "resource", Path: "/jobs/{id}", ResyncEvent: "reset"},
			{Mode: "poll", Scope: "tool", Operation: "handoff.list", Marker: "updatedSince"},
		},
		RequiredHeaders: []string{"Aquarium-Origin"}, Capabilities: []string{"handoffs"},
		ContentOrigins: []string{"https://renderer.example"},
		Errors:         []ErrorEntry{{Code: "CONFLICT", HTTPStatus: new(409), ActionClass: ActionRefresh, Retryable: new(false)}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestReadDescribePeerCheckAndSSEResync(t *testing.T) {
	for _, peer := range []string{"uid", "path-permissions"} {
		raw := strings.Replace(describeFixture, "path-permissions", peer, 1)
		got, err := ReadDescribe([]byte(raw), domain.ToolSorage)
		if err != nil || got.PeerCheck != peer {
			t.Fatalf("peer_check %q: %+v %v", peer, got, err)
		}
	}
	for _, tc := range []struct{ name, from, to string }{
		{"unknown peer", `"peer_check":"path-permissions"`, `"peer_check":"automatic"`},
		{"blank peer", `"peer_check":"path-permissions"`, `"peer_check":""`},
		{"null peer", `"peer_check":"path-permissions"`, `"peer_check":null`},
		{"missing SSE resync", `,"resync_event":"reset"`, ""},
		{"empty SSE resync", `"resync_event":"reset"`, `"resync_event":""`},
		{"whitespace SSE resync", `"resync_event":"reset"`, `"resync_event":" \t "`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(describeFixture, tc.from, tc.to, 1)
			got, err := ReadDescribe([]byte(raw), domain.ToolSorage)
			if !errors.Is(err, ErrIncompatible) || got.API != nil {
				t.Fatalf("expected incompatible with zero describe, got %+v %v", got, err)
			}
		})
	}
}

func TestReadHandshakePreservesFields(t *testing.T) {
	got, err := ReadHandshake([]byte(handshakeFixture), gaoriRegistration())
	if err != nil {
		t.Fatal(err)
	}
	want := Handshake{
		Name: domain.ToolGaori, Version: "v1.2.3",
		ReadSchemas: []CLIRead{
			{Command: "runs list", Schema: "gaori.runs-list/v1", Remote: new(true), Class: "read",
				LocalFlags: []string{"--config"}, NetworkFlags: []string{"--refresh"}, LocalEffects: []string{"lock", "cache"}},
			{Command: "", Schemas: []string{"gaori.first/v1", "gaori.second/v2"}, Remote: new(false),
				Class: "read_with_effect", Effects: []string{"provider-network"}, Selector: "contract_generation"},
		},
		Errors: []ErrorEntry{{Code: "config_not_found", ExitCode: new(2), ActionClass: ActionEmpty, Retryable: new(false)}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func expectPolicyKeys(t *testing.T, err error, want ...UnknownPolicyKey) {
	t.Helper()
	var policy *PolicyError
	if !errors.Is(err, ErrIncompatible) || !errors.As(err, &policy) || !reflect.DeepEqual(policy.UnknownPolicyKeys, want) {
		t.Fatalf("expected policy keys %#v, got %#v (%v)", want, policy, err)
	}
}

func TestDocumentUnknownPolicyKeys(t *testing.T) {
	raw := strings.NewReplacer(
		`"base":`, `"new/limit~":true,"base":`,
		`"mode":"sse"`, `"extra":true,"mode":"sse"`,
		`"http_status":`, `"HTTP_Status":200,"http_status":`,
	).Replace(describeFixture)
	_, err := ReadDescribe([]byte(raw), domain.ToolSorage)
	expectPolicyKeys(t, err, UnknownPolicyKey{"new/limit~", "/api/0/new~1limit~0"},
		UnknownPolicyKey{"HTTP_Status", "/errors/0/HTTP_Status"}, UnknownPolicyKey{"extra", "/events/0/extra"})

	raw = strings.NewReplacer(`"command":"runs list"`, `"future_effect":true,"command":"runs list"`,
		`"exit_code":`, `"new_retry_policy":false,"exit_code":`).Replace(handshakeFixture)
	_, err = ReadHandshake([]byte(raw), gaoriRegistration())
	expectPolicyKeys(t, err, UnknownPolicyKey{"new_retry_policy", "/errors/0/new_retry_policy"},
		UnknownPolicyKey{"future_effect", "/read_schemas/0/future_effect"})
}

func TestWrappedPodwayHandshakePolicyPaths(t *testing.T) {
	reg := domain.ToolRegistration{ID: domain.ToolPodway, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinDigest, Value: "opaque-pin"}}
	raw := []byte(`{"schema":"podway.output/v4","command":"version","result":{
		"schema":"podway.version-result/v2","product":"podway","version":"v0.2.0","contract_manifest_digest":"opaque-pin",
		"read_schemas":[{"command":"observe","schema":"podway.observation-result/v6","remote":true,"new/read~":true}],
		"errors":[{"code":"BUSY","exit_code":4,"action_class":"retry","retryable":true,"new_error":true}]}}`)
	_, err := ReadHandshake(raw, reg)
	expectPolicyKeys(t, err, UnknownPolicyKey{"new_error", "/result/errors/0/new_error"},
		UnknownPolicyKey{"new/read~", "/result/read_schemas/0/new~1read~0"})
}

const gaebokchiHandshakeFixture = `{"name":"gaebokchi","version":"0.5.9",
	"read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true}],
	"errors":[{"exit_code":1,"action_class":"refresh","retryable":true},
		{"exit_code":130,"action_class":"unavailable","retryable":false}]}`

func gaebokchiRegistration() domain.ToolRegistration {
	return domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.5.9"}}
}

func TestGaebokchiHandshakeAcceptsExitKeyedErrors(t *testing.T) {
	got, err := ReadHandshake([]byte(gaebokchiHandshakeFixture), gaebokchiRegistration())
	if err != nil || len(got.Errors) != 2 || got.Errors[0].Code != "" ||
		got.Errors[0].ExitCode == nil || *got.Errors[0].ExitCode != 1 || got.Errors[0].ActionClass != ActionRefresh {
		t.Fatalf("exit-keyed table: %+v %v", got.Errors, err)
	}
	for _, replacement := range []string{`"code":"different","exit_code":1,`, ""} {
		raw := strings.Replace(gaebokchiHandshakeFixture, `"exit_code":130,`, replacement, 1)
		if _, err := ReadHandshake([]byte(raw), gaebokchiRegistration()); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted duplicate or missing exit code: %v", err)
		}
	}
	raw := strings.Replace(handshakeFixture, `"code":"config_not_found",`, "", 1)
	if _, err := ReadHandshake([]byte(raw), gaoriRegistration()); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted code-keyed error without code: %v", err)
	}
}

func TestDocumentsRejectBadVocabularyAndDuplicateKeys(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"aquarium.describe/v1", "aquarium.describe/v2"}, {`"sse"`, `"stream"`}, {`"resource"`, `"installation"`},
		{`"scope":"tool"`, `"scope":"tool","scope":"resource"`},
	} {
		t.Run(tc.to, func(t *testing.T) {
			got, err := ReadDescribe([]byte(strings.Replace(describeFixture, tc.from, tc.to, 1)), domain.ToolSorage)
			if !errors.Is(err, ErrIncompatible) || got.API != nil {
				t.Fatalf("partial describe or missing error: %+v, %v", got, err)
			}
		})
	}
	for _, tc := range []struct{ from, to string }{
		{"read_with_effect", "action"}, {"provider-network", "network-v2"}, {"cache", "overwrite"},
		{"gaori.second/v2", "gaori.second/v3"}, {"gaori.second/v2", "mulgae.second/v2"},
		{`"remote":true`, `"remote":true,"remote":false`}, {`"command":"runs list"`, `"command":null`},
	} {
		t.Run(tc.to, func(t *testing.T) {
			got, err := ReadHandshake([]byte(strings.Replace(handshakeFixture, tc.from, tc.to, 1)), gaoriRegistration())
			if !errors.Is(err, ErrIncompatible) || got.ReadSchemas != nil {
				t.Fatalf("partial handshake or missing error: %+v, %v", got, err)
			}
		})
	}
}

func TestInterimHandshakeIdentitiesAndReadSets(t *testing.T) {
	sanho := domain.ToolRegistration{ID: domain.ToolSanho, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"}}
	for _, version := range []string{"v0.2.10", "0.2.11", "v0.10.0", "10000000000000000000000000.0.0"} {
		got, err := ReadHandshake([]byte(`{"name":"sanho","version":"`+version+`"}`), sanho)
		if err != nil || len(got.ReadSchemas) != 6 || *got.ReadSchemas[5].Remote {
			t.Fatalf("%s: %+v %v", version, got, err)
		}
	}
	for _, version := range []string{"v0.2.9", "vv0.2.10", "v0.02.10", "v0.3.0-dev", "v0.3.0+build", "0.3"} {
		if _, err := ReadHandshake([]byte(`{"name":"sanho","version":"`+version+`"}`), sanho); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted %s: %v", version, err)
		}
	}
	gb := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.5.9"}}
	got, err := ReadHandshake([]byte(`{"name":"gaebokchi","version":"0.5.9"}`), gb)
	if err != nil || got.ReadSchemas[0].Command != "" || got.ReadSchemas[0].Class != "read_with_effect" {
		t.Fatalf("Gaebokchi: %+v %v", got, err)
	}
	for _, version := range []string{"v0.6.0", "vv0.5.9"} {
		if _, err := ReadHandshake([]byte(`{"name":"gaebokchi","version":"`+version+`"}`), gb); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted Gaebokchi %s", version)
		}
	}
	pod := domain.ToolRegistration{ID: domain.ToolPodway, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinDigest, Value: "opaque-pin"}}
	for _, raw := range []string{
		`{"name":"podway","version":"v0.1.0","contract_manifest_digest":"opaque-pin"}`,
		`{"schema":"podway.output/v4","command":"version","result":{"schema":"podway.version-result/v2","product":"podway","version":"v0.2.0","contract_manifest_digest":"opaque-pin"}}`,
	} {
		got, err := ReadHandshake([]byte(raw), pod)
		if err != nil || len(got.ReadSchemas) != 12 || *got.ReadSchemas[11].Remote || got.ReadSchemas[1].Schema != podwayObserveV6 {
			t.Fatalf("Podway: %+v %v", got, err)
		}
		if _, err := ReadHandshake([]byte(strings.Replace(raw, "opaque-pin", "other", 1)), pod); !errors.Is(err, ErrIncompatible) {
			t.Fatal("accepted changed Podway pin")
		}
	}
}
