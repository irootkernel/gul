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
  {"command":"runs list","schema":"gaori.runs-list/v1","remote":true,"local_flags":["--config"],"network_flags":["--network"],"local_effects":["lock","cache"]},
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
				LocalFlags: []string{"--config"}, NetworkFlags: []string{"--network"}, LocalEffects: []string{"lock", "cache"}},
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

const podwayIdentityFixture = `{"command":"version","generated_at":"2026-12-07T13:31:02.190Z","request_id":"c4cbbad4-e135-40fa-93e1-9c8ec5bcb3c4","result":{"build_identity":"sha256:4faa324d9f48e4966c3d5974f258deb7157c27c54a4bdd7c4fbbfe4bf20e34b7","contract_manifest_digest":"` + PodwayV0219Digest + `","contract_manifest_schema":"podway.contract-manifest/v2","product":"podway","schema":"podway.version-result/v2","source_commit":null,"read_schemas":{"new/read~":true},"errors":false,"target":"aarch64-apple-darwin","version":"v0.2.19"},"schema":"podway.output/v4","warnings":[]}`

const podwayProfileFixture = `{"command":"version","generated_at":"2026-12-07T13:31:02Z","request_id":"554dc15a-a85e-4370-9e21-6adf2ef0bfdc","schema":"podway.output/v4","warnings":[],"result":{
	"schema":"podway.read-profile-result/v1","product":"podway","version":"v0.2.19",
	"contract_manifest_schema":"podway.contract-manifest/v2","contract_manifest_digest":"` + PodwayV0219Digest + `",
	"default_contract_generation":1,"envelopes":{"success":"podway.output/v4","error":"podway.error/v2"},
	"read_schemas":[{"command":"observe","route":"session.observe","target":"worktree","remote":true,"local_effects":["lock"],
		"selector":"contract_generation","variants":[{"schema":"podway.observation-result/v8","selector_value":2}]}],
	"errors":[{"code":"WORKSPACE_BUSY","exit_code":4,"action_class":"retry","retryable":true}]}}`

func TestWrappedPodwayIdentityIgnoresPolicyFields(t *testing.T) {
	identity, err := ReadPodwayIdentity([]byte(podwayIdentityFixture))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := identity.InterimHandshake()
	if !ok || !reflect.DeepEqual(got.ReadSchemas, podwayReads()) || !reflect.DeepEqual(got.Errors, podwayErrors()) {
		t.Fatalf("identity did not select the pinned policy: %+v", got)
	}
}

func TestPodwayTargetlessProbeEnvelope(t *testing.T) {
	identity, err := ReadPodwayIdentity([]byte(podwayIdentityFixture))
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		name, raw string
		read      func([]byte) error
	}{
		{"identity", podwayIdentityFixture, func(raw []byte) error { _, err := ReadPodwayIdentity(raw); return err }},
		{"profile", podwayProfileFixture, func(raw []byte) error { _, err := ReadPodwayProfile(raw, identity); return err }},
	} {
		t.Run(probe.name, func(t *testing.T) {
			for _, bad := range []string{
				`"workspace":null,"warnings":[]`,
				`"session":{},"warnings":[]`,
				`"warnings":[{}]`,
				`"warnings":[{"code":1,"path":"version","message":"warning"}]`,
				`"warnings":[{"code":"TEST","path":"","message":"warning"}]`,
				`"warnings":[{"code":"TEST","path":"version"}]`,
			} {
				if err := probe.read([]byte(strings.Replace(probe.raw, `"warnings":[]`, bad, 1))); !errors.Is(err, ErrIncompatible) {
					t.Fatalf("accepted %s: %v", bad, err)
				}
			}
			valid := strings.Replace(probe.raw, `"warnings":[]`, `"warnings":[{"code":"TEST","path":"version","message":"warning"}]`, 1)
			if err := probe.read([]byte(valid)); err != nil {
				t.Fatalf("valid warning rejected: %v", err)
			}
		})
	}
}

func TestPodwayPanelProfileClosesRootAndRequiresNumericSelectors(t *testing.T) {
	identity, err := ReadPodwayIdentity([]byte(podwayIdentityFixture))
	if err != nil {
		t.Fatal(err)
	}
	unknown := strings.Replace(podwayProfileFixture, `"default_contract_generation":1`, `"future_policy":true,"default_contract_generation":1`, 1)
	_, err = ReadPodwayProfile([]byte(unknown), identity)
	expectPolicyKeys(t, err, UnknownPolicyKey{"future_policy", "/result/future_policy"})
	for _, raw := range []string{`"2"`, "0", "-1", "2.5"} {
		doc := strings.Replace(podwayProfileFixture, `"selector_value":2`, `"selector_value":`+raw, 1)
		if _, err := ReadPodwayProfile([]byte(doc), identity); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted selector %s: %v", raw, err)
		}
	}
	for _, raw := range []string{"2", "null"} {
		doc := strings.Replace(podwayProfileFixture, `"selector_value":2`, `"selector_value":`+raw, 1)
		if _, err := ReadPodwayProfile([]byte(doc), identity); err != nil {
			t.Fatalf("rejected selector %s: %v", raw, err)
		}
	}
}

const gaebokchiHandshakeFixture = `{"name":"gaebokchi","version":"0.5.9",
	"read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true,"class":"read_with_effect","effects":["provider-network"],"target":"none"}],
	"errors":[{"exit_code":1,"action_class":"refresh","retryable":true},
		{"exit_code":2,"action_class":"operator_repair","retryable":false},
		{"exit_code":130,"action_class":"unavailable","retryable":false},
		{"exit_code":143,"action_class":"empty","retryable":false}]}`

func gaebokchiRegistration() domain.ToolRegistration {
	return domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.5.9"}}
}

func TestGaebokchiHandshakeAcceptsExitKeyedErrors(t *testing.T) {
	got, err := ReadHandshake([]byte(gaebokchiHandshakeFixture), gaebokchiRegistration())
	if err != nil || len(got.Errors) != 4 || got.Errors[0].Code != "" ||
		got.Errors[0].ExitCode == nil || *got.Errors[0].ExitCode != 1 || got.Errors[0].ActionClass != ActionRefresh {
		t.Fatalf("exit-keyed table: %+v %v", got.Errors, err)
	}
	schemaReg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}}
	if _, err := ReadHandshake([]byte(gaebokchiHandshakeFixture), schemaReg); err != nil {
		t.Fatalf("schema-range Gaebokchi handshake: %v", err)
	}
	for _, replacement := range []string{`"code":"different","exit_code":1,`, ""} {
		raw := strings.Replace(gaebokchiHandshakeFixture, `"exit_code":130,`, replacement, 1)
		if _, err := ReadHandshake([]byte(raw), gaebokchiRegistration()); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted duplicate or missing exit code: %v", err)
		}
	}
	if _, err := ReadHandshake([]byte(strings.Replace(gaebokchiHandshakeFixture, `"action_class":"refresh"`, `"action_class":"future_unknown"`, 1)), gaebokchiRegistration()); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted invalid action_class: %v", err)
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
		{"gaori.second/v2", ""},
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
		if err != nil || len(got.ReadSchemas) != 6 || got.ObservationReadsHardened ||
			got.ReadSchemas[4].Command != "state --all" || *got.ReadSchemas[4].Remote {
			t.Fatalf("%s: %+v %v", version, got, err)
		}
	}
	for _, version := range []string{"v0.2.9", "vv0.2.10", "v0.02.10", "v0.3.0-dev", "v0.2.11-dev.d3dca29", "v0.3.0+build", "0.3"} {
		if _, err := ReadHandshake([]byte(`{"name":"sanho","version":"`+version+`"}`), sanho); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted %s: %v", version, err)
		}
	}
	// Pre-EPIC-016 bare Gaebokchi version --json without read_schemas/errors fails closed.
	gb := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.1.1"}}
	if _, err := ReadHandshake([]byte(`{"name":"gaebokchi","version":"v0.1.1"}`), gb); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted bare Gaebokchi without read_schemas/errors: %v", err)
	}
	gbSchema := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Pin: domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"}}
	if _, err := ReadHandshake([]byte(`{"name":"gaebokchi","version":"v0.1.1"}`), gbSchema); !errors.Is(err, ErrIncompatible) {
		t.Fatalf("accepted bare Gaebokchi under schema-range: %v", err)
	}
	if _, err := ReadPodwayIdentity([]byte(`{"name":"podway","version":"v0.2.19","contract_manifest_digest":"` + PodwayV0219Digest + `"}`)); !errors.Is(err, ErrIncompatible) {
		t.Fatal("accepted bare Podway identity")
	}
}

func TestRev150SelectorsAndClosedPolicies(t *testing.T) {
	document := func(entry string) string {
		return `{"name":"gaori","version":"v1.2.3","read_schemas":[{"command":"runs list","remote":true,` + entry + `}],"errors":[]}`
	}
	for _, tc := range []struct{ token, value string }{
		{"2", "2"}, {"2.0", "2"}, {"2e0", "2"}, {"20e-1", "2"}, {"-0", "0"}, {`"0002"`, "2"},
		{`"-0"`, "0"}, {`"v2"`, "v2"}, {"null", "any"}, {"1e257", "1" + strings.Repeat("0", 257)},
		{"-1200.00e257", "-12" + strings.Repeat("0", 259)}, {"200e-2", "2"},
	} {
		raw := document(`"target":"none","route":"runs.list-v1","selector":"generation","variants":[{"schema":"gaori.runs-list/v1","selector_value":` + tc.token + `}]`)
		result, err := ReadHandshake([]byte(raw), gaoriRegistration())
		if err != nil {
			t.Fatalf("%s: %v", tc.token, err)
		}
		read := result.ReadSchemas[0]
		if got := read.DeclaredSchemas("generation", tc.value); !reflect.DeepEqual(got, []string{"gaori.runs-list/v1"}) ||
			read.Target == nil || *read.Target != "none" || read.Route == nil || *read.Route != "runs.list-v1" {
			t.Fatalf("%s: read=%+v, matching=%v", tc.token, read, got)
		}
	}
	for _, token := range []string{"2.5", "1e-1", "1e-1000000", "1.00001e-1", "true", "[]", "{}"} {
		raw := document(`"selector":"generation","variants":[{"schema":"gaori.runs-list/v1","selector_value":` + token + `}]`)
		if _, err := ReadHandshake([]byte(raw), gaoriRegistration()); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted selector %s: %v", token, err)
		}
	}
	for _, entry := range []string{
		`"schema":"gaori.runs-list/v1","schemas":[]`,
		`"schema":"gaori.runs-list/v1","variants":null`,
		`"schema":"gaori.runs-list/v1","selector":"generation"`,
		`"schema":"gaori.runs-list/v1","target":null`,
		`"schema":"gaori.runs-list/v1","target":"worktree"`,
		`"schema":"gaori.runs-list/v1","route":"Runs.List"`,
		`"schema":"gaori.runs-list/v1","route":null`,
		`"schemas":[]`, `"variants":[],"selector":"generation"`,
		`"selector":"","variants":[{"schema":"gaori.runs-list/v1","selector_value":null}]`,
		`"selector":" ","variants":[{"schema":"gaori.runs-list/v1","selector_value":null}]`,
		`"selector":"generation","variants":[{"schema":"gaori.runs-list/v1"}]`,
		`"selector":"generation","variants":[{"schema":"gaori.runs-list/v1","selector_value":2},{"schema":"gaori.runs-list/v1","selector_value":"02"}]`,
	} {
		if _, err := ReadHandshake([]byte(document(entry)), gaoriRegistration()); !errors.Is(err, ErrIncompatible) {
			t.Fatalf("accepted %s: %v", entry, err)
		}
	}
	for _, suffix := range []string{"", `,"selector":""`, `,"selector":"generation"`} {
		got, err := ReadHandshake([]byte(document(`"schemas":["gaori.runs-list/v1"]`+suffix)), gaoriRegistration())
		if err != nil || !reflect.DeepEqual(got.ReadSchemas[0].DeclaredSchemas("", ""), []string{"gaori.runs-list/v1"}) {
			t.Fatalf("informational selector %q: %+v, %v", suffix, got, err)
		}
	}
	huge := CLIReadVariant{SelectorValue: []byte("1e1000000")}
	if got, wildcard, ok := huge.selector(); !ok || wildcard || got != (selectorValue{digits: "1", zeroes: 1000000}) {
		t.Fatalf("large exponent did not retain a compact identity: %+v", got)
	}
	raw := document(`"selector":"generation","variants":[{"schema":"gaori.runs-list/v1","selector_value":null,"policy/extra~":true}]`)
	_, err := ReadHandshake([]byte(raw), gaoriRegistration())
	expectPolicyKeys(t, err, UnknownPolicyKey{"policy/extra~", "/read_schemas/0/variants/0/policy~1extra~0"})
}
