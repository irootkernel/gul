package router

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

const testPrincipal = "gul-session:1234567890abcdef"
const fixtureToken = "router-fixture-token"
const fixtureSchema = "sorage.envelope/v1"

var i2Grammar = map[string]*regexp.Regexp{
	"Aquarium-Client":        regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}/[A-Za-z0-9][A-Za-z0-9.+-]{0,63}$`),
	"Aquarium-Actor":         regexp.MustCompile(`^user$`),
	"Aquarium-Actor-Via":     regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`),
	"Aquarium-Principal-Ref": regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}:[A-Za-z0-9_-]{16,128}$`),
	"Aquarium-Request-Id":    regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`),
	"Aquarium-Origin":        regexp.MustCompile(`^(local|remote)$`),
	"Aquarium-Shell-Origin":  regexp.MustCompile(`^https?://[A-Za-z0-9.-]{1,253}(:[0-9]{1,5})?$`),
	"Aquarium-Auth-Strength": regexp.MustCompile(`^(session|step-up)$`),
	"Aquarium-Step-Up-At":    regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`),
	"Aquarium-Passive-Read":  regexp.MustCompile(`^1$`),
	"Idempotency-Key":        regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`),
}

func checkI2Headers(t *testing.T, h http.Header) {
	t.Helper()
	for name, grammar := range i2Grammar {
		values := h.Values(name)
		if name == "Aquarium-Step-Up-At" && h.Get("Aquarium-Auth-Strength") != "step-up" {
			if len(values) != 0 {
				t.Errorf("unexpected %s: %v", name, values)
			}
			continue
		}
		if len(values) == 0 && (name == "Aquarium-Passive-Read" || name == "Idempotency-Key") {
			continue
		}
		if len(values) != 1 || !grammar.MatchString(values[0]) {
			t.Errorf("%s violates I2 grammar: %v", name, values)
		}
	}
	for name := range h {
		if strings.HasPrefix(name, "Aquarium-") && i2Grammar[name] == nil {
			t.Errorf("unexpected I2 header: %s", name)
		}
	}
}

func operation(id, method, class string) contracts.Operation {
	return contracts.Operation{ID: id, Method: method, Path: "/api/" + id, Class: class,
		Remote: new(true), Response: "json", Idempotency: "none"}
}

func access(source Ingress, step time.Time) Access {
	return Access{Ingress: source, ShellOrigin: "https://gul.example.test:443",
		Current: func(context.Context) (Identity, error) {
			return Identity{PrincipalRef: testPrincipal, StepUpAt: step}, nil
		}}
}

func request(operation string) Input {
	return Input{Request: Request{Tool: domain.ToolSorage, Operation: operation}}
}

type fixtureOptions struct {
	tool            domain.ToolID
	operations      []contracts.Operation
	policies        map[string]Policy
	index           []contracts.ContractOperation
	changeManifest  func([]byte) []byte
	protocolHeaders http.Header
}

func registerFixture(t *testing.T, opts fixtureOptions, handler http.HandlerFunc) (Target, *atomic.Int32, error) {
	t.Helper()
	const manifestPath = contracts.HaeryongManifestPath
	kind := "openapi-3.1"
	contract := []byte(`{"openapi":"3.1.0","paths":{}}`)
	index := contracts.ManifestContract{Tool: domain.ToolSorage, Base: "/api", Kind: kind, Operations: opts.index}
	if opts.tool != "" {
		index.Tool = opts.tool
		index.Base = "/api/v1"
		kind = "json-schema-2020-12"
		index.Kind = kind
		opts.operations = append(opts.operations, contracts.Operation{ID: "events", Method: "GET", Path: serviceclient.HaeryongLibraryEvents.Path, Body: "none", Response: "stream", Class: "read", Blocking: true, Remote: new(true)})
		if opts.index != nil {
			index.Operations = append(index.Operations, contracts.ContractOperation{Method: "GET", Path: serviceclient.HaeryongLibraryEvents.Path, OperationID: "events"})
		}
	}
	ids, classes := []string{}, []string{}
	for _, op := range opts.operations {
		if opts.index == nil {
			index.Operations = append(index.Operations, contracts.ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID})
		}
		ids, classes = append(ids, op.ID), append(classes, op.Class)
	}
	status, retry := http.StatusConflict, true
	manifest, err := json.Marshal(contracts.Manifest{Schema: "aquarium.operation-manifest/v1", Tool: index.Tool, API: index.Base,
		Operations: opts.operations, Errors: []contracts.ErrorEntry{{Code: "STALE", ActionClass: contracts.ActionRetry, HTTPStatus: &status, Retryable: &retry}}})
	if err != nil {
		t.Fatal(err)
	}
	if opts.changeManifest != nil {
		manifest = opts.changeManifest(manifest)
	}
	pin := contracts.APIPin{Tool: index.Tool, Base: index.Base, ContractKind: kind,
		ContractDigest: contracts.RawDigest(contract), ManifestDigest: contracts.RawDigest(manifest), Envelope: fixtureSchema}
	if opts.tool == domain.ToolHaeryong {
		pin.Envelope = string(contracts.ProfileHaeryong)
	}
	desc := contracts.Describe{Schema: "aquarium.describe/v1", Tool: index.Tool, ToolVersion: "1.0.0", Manifest: manifestPath,
		API: []contracts.API{{Base: pin.Base, Contract: kind, Digest: pin.ContractDigest, Envelope: pin.Envelope}}}
	if opts.tool == domain.ToolHaeryong {
		desc.InstanceID = "fixture"
		desc.Events = []contracts.EventSource{serviceclient.HaeryongLibraryEvents}
	}
	var calls atomic.Int32
	wireHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/aquarium/v1/describe" && r.URL.Path != manifestPath {
			calls.Add(1)
		}
		if opts.tool != domain.ToolHaeryong && r.Header.Get("Authorization") != "Bearer "+fixtureToken {
			t.Error("wrong endpoint credential")
		}
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			_ = json.NewEncoder(w).Encode(desc)
		case manifestPath:
			_, _ = w.Write(manifest)
		default:
			checkI2Headers(t, r.Header)
			handler(w, r)
		}
	})
	root := t.TempDir()
	if opts.tool == domain.ToolHaeryong {
		var err error
		root, err = os.MkdirTemp("/tmp", "gul-e21-proxy-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(root) })
	}
	indexPin, err := serviceclient.ManifestContractDigest(pin.ContractDigest, index)
	if err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: index.Tool, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: pin.ContractDigest}}
	if reg.ID == domain.ToolHaeryong {
		reg.Locator.Profile = "test-profile"
	}
	var endpoint serviceclient.Endpoint
	if reg.ID == domain.ToolHaeryong {
		socket, err := serviceclient.HaeryongSocketPath(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Dir(socket), 0700); err != nil {
			t.Fatal(err)
		}
		listener, err := net.Listen("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: wireHandler}
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() { _ = server.Close() })
		endpoint = serviceclient.Endpoint{Transport: serviceclient.UDS, SocketPath: socket}
	} else {
		server := httptest.NewServer(wireHandler)
		t.Cleanup(server.Close)
		tokenFile := filepath.Join(root, "token")
		if err := os.WriteFile(tokenFile, []byte(fixtureToken), 0600); err != nil {
			t.Fatal(err)
		}
		endpoint = serviceclient.Endpoint{Transport: serviceclient.LoopbackCredential, Origin: server.URL,
			Credential: &serviceclient.CredentialBinding{Tool: reg.ID, Origin: server.URL, Kind: serviceclient.DedicatedClient,
				Path: tokenFile, DescribePath: "/aquarium/v1/describe", AllowedManifestPaths: []string{manifestPath},
				AllowedOperationIDs: ids, AllowedOperationClasses: classes,
				VerifyToken: func(token []byte) bool { return string(token) == fixtureToken },
			}}
	}
	client, err := serviceclient.Connect(t.Context(), serviceclient.Registration{Tool: reg, Endpoint: endpoint, APIPin: pin,
		ContractFiles: contracts.ContractFiles{Format: contracts.ContractSingle, Entrypoint: "api.json",
			Files: []contracts.ContractFile{{Path: "api.json", Bytes: contract}}},
		ManifestContract: index, ManifestContractPin: indexPin, ProtocolHeaders: opts.protocolHeaders})
	if client != nil {
		t.Cleanup(client.CloseIdleConnections)
	}
	return Target{Registration: reg, Service: client, Policies: opts.policies}, &calls, err
}

func fixtureRouter(t *testing.T, opts fixtureOptions, handler http.HandlerFunc) (*Router, *atomic.Int32) {
	t.Helper()
	target, calls, err := registerFixture(t, opts, handler)
	if err != nil {
		t.Fatal(err)
	}
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) { return target, nil })
	r.allowSyntheticSorage = true
	return r, calls
}

func jsonPolicy(class string, fields ...string) Policy {
	return Policy{RemoteClass: class, ResponseSchemas: []string{fixtureSchema}, RemoteFields: fields}
}

func writeData(w http.ResponseWriter, data string) {
	_, _ = io.WriteString(w, `{"ok":true,"data":`+data+`}`)
}

func TestIncompatibleRegistrationNeverDispatches(t *testing.T) {
	op := operation("item", http.MethodGet, "read")
	op.Preconditions = []contracts.Precondition{{In: "header", Name: "If-Match"}}
	for _, opts := range []fixtureOptions{
		{operations: []contracts.Operation{op}, changeManifest: func(raw []byte) []byte {
			return []byte(strings.Replace(string(raw), `"in":"header"`, `"in":"header","future_policy":true`, 1))
		}},
		{operations: []contracts.Operation{op}, protocolHeaders: http.Header{"aQuArIuM-Actor": {"project"}}},
		{operations: []contracts.Operation{op}, protocolHeaders: http.Header{"cOnNeCtIoN": {"X-Protocol"}, "X-Protocol": {"override"}}},
	} {
		target, calls, err := registerFixture(t, opts, func(http.ResponseWriter, *http.Request) { t.Error("incompatible operation dispatched") })
		if !errors.Is(err, contracts.ErrIncompatible) {
			t.Fatalf("registration = %v", err)
		}
		r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) { return target, err })
		r.allowSyntheticSorage = true
		_, failure := r.Invoke(t.Context(), access(Local, time.Time{}), request(op.ID))
		if failure == nil || failure.Error.Code != "incompatible" || calls.Load() != 0 {
			t.Fatalf("failure=%+v calls=%d", failure, calls.Load())
		}
	}
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		t.Error("Dolgorae entered generic resolution")
		return Target{}, nil
	})
	input := request(op.ID)
	input.Tool = domain.ToolDolgorae
	if _, failure := r.Invoke(t.Context(), access(Local, time.Time{}), input); failure == nil {
		t.Fatal("Dolgorae accepted")
	}
}

func TestTrustedContextProjectionAndRedirect(t *testing.T) {
	var leaked atomic.Int32
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Add(1) }))
	defer outside.Close()
	op := operation("handoff.get", http.MethodGet, "read")
	op.RequestHeaders = []string{"Aquarium-*", "Authorization", "Proxy-Authorization", "Cookie", "Origin", "Forwarded",
		"X-Forwarded-*", "X-Real-Ip", "Referer", "Sec-*", "Idempotency-Key", "X-Idempotency-Key", "X-Nominated"}
	policy := jsonPolicy("read")
	policy.QueryFields = []string{"redirect"}
	step := time.Date(2026, time.December, 2, 12, 11, 10, 123, time.FixedZone("KST", 9*3600))
	r, calls := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{op}, policies: map[string]Policy{op.ID: policy}},
		func(w http.ResponseWriter, r *http.Request) {
			expected := map[string]string{"Aquarium-Origin": "remote", "Aquarium-Shell-Origin": "https://gul.example.test:443",
				"Aquarium-Principal-Ref": testPrincipal, "Aquarium-Actor": "user", "Aquarium-Auth-Strength": "session",
				"Aquarium-Client": "gul/0.2.0", "Aquarium-Actor-Via": "gul"}
			if r.URL.Query().Has("redirect") {
				expected["Aquarium-Auth-Strength"] = "step-up"
				expected["Aquarium-Step-Up-At"] = "2026-12-02T03:11:10Z"
			}
			for name, value := range expected {
				if got := r.Header.Values(name); len(got) != 1 || got[0] != value {
					t.Errorf("%s=%v, want single %q", name, got, value)
				}
			}
			for _, name := range []string{"Proxy-Authorization", "Cookie", "Origin", "Forwarded", "X-Forwarded-Host",
				"X-Real-Ip", "Referer", "Sec-Fetch-Site", "Aquarium-Context", "Idempotency-Key", "X-Idempotency-Key", "X-Nominated"} {
				if r.Header.Get(name) != "" {
					t.Errorf("forwarded %s", name)
				}
			}
			if !keyPattern.MatchString(r.Header.Get("Aquarium-Request-Id")) {
				t.Error("missing generated request ID")
			}
			switch r.URL.Query().Get("redirect") {
			case "elsewhere":
				w.Header().Set("Location", outside.URL+"/collect")
				w.WriteHeader(http.StatusTemporaryRedirect)
			case "same":
				w.Header().Set("Location", "/unregistered")
				w.WriteHeader(http.StatusFound)
			case "malformed":
				w.Header().Set("Location", "https://[broken")
				w.WriteHeader(http.StatusPermanentRedirect)
			case "stale":
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"ok":false,"error":{"code":"STALE","message":"private filesystem path"}}`)
			default:
				if r.Header.Get("Aquarium-Step-Up-At") != "" {
					t.Error("session request sent step-up timestamp")
				}
				writeData(w, `{"title":"yes","local_secret":"/private/host"}`)
			}
		})
	input := request(op.ID)
	input.Header = http.Header{"aQuArIuM-Origin": {"local"}, "Aquarium-Context": {"forged"}, "Aquarium-Step-Up-At": {"forged"},
		"Aquarium-Principal-Ref": {"forged"}, "Idempotency-Key": {"forged"}, "X-Idempotency-Key": {"forged"},
		"Authorization": {"forged"}, "Proxy-Authorization": {"forged"}, "Cookie": {"forged"}, "Origin": {"forged"},
		"Forwarded": {"forged"}, "X-Forwarded-Host": {"forged"}, "X-Real-Ip": {"forged"}, "Referer": {"forged"},
		"Sec-Fetch-Site": {"forged"}, "Connection": {"X-Nominated, Aquarium-Origin"}, "X-Nominated": {"forged"}}
	result, failure := r.Invoke(t.Context(), access(Remote, time.Time{}), input)
	if failure != nil || string(result.Data) != `{"title":"yes"}` || result.Download != nil {
		t.Fatalf("projection=%+v failure=%+v", result, failure)
	}
	for _, where := range []string{"elsewhere", "same", "malformed", "stale"} {
		input.Arguments.Query = map[string]string{"redirect": where}
		_, failure = r.Invoke(t.Context(), access(Remote, step), input)
		want := "tool_redirect"
		if where == "stale" {
			want = "STALE"
		}
		if failure == nil || failure.Error.Code != want {
			t.Fatalf("%s failure=%+v", where, failure)
		}
	}
	if leaked.Load() != 0 || calls.Load() != 5 {
		t.Fatalf("redirect escaped: outside=%d tool=%d", leaked.Load(), calls.Load())
	}
}

func TestNonReplayableSendsAfterWarmConnectionEOF(t *testing.T) {
	for _, tc := range []struct{ mode, method string }{{"none", http.MethodGet}, {"key-replay-only", http.MethodPost}} {
		t.Run(tc.mode, func(t *testing.T) {
			warm := operation("warm", http.MethodGet, "read")
			warm.Idempotency, warm.Response = "natural", "none"
			drop := operation("drop", tc.method, "read_with_effect")
			drop.Idempotency, drop.Response, drop.Effects = tc.mode, "none", []string{"read-receipt"}
			if tc.method == http.MethodPost {
				drop.Body = "json"
			}
			policy := Policy{BodyFields: []string{"v"}}
			r, calls := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{warm, drop},
				policies: map[string]Policy{warm.ID: {}, drop.ID: policy}}, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == warm.Path {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if !r.Close || (r.Header.Get("Idempotency-Key") != "") != (tc.mode == "key-replay-only") {
					t.Errorf("replayable wire request: close=%v key=%q", r.Close, r.Header.Get("Idempotency-Key"))
				}
				_, _ = io.Copy(io.Discard, r.Body)
				conn, _, err := http.NewResponseController(w).Hijack()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Close()
			})
			a := access(Local, time.Time{})
			if _, failure := r.Invoke(t.Context(), a, request(warm.ID)); failure != nil {
				t.Fatalf("warm failed: %+v", failure)
			}
			input := request(drop.ID)
			if drop.Body == "json" {
				input.Arguments.Body = json.RawMessage(`{"v":1}`)
				input.Key = "00000000-0000-4000-8000-000000000001"
			}
			var connections atomic.Int32
			ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) {
				connections.Add(1)
				if info.Reused {
					t.Error("non-replayable send used the warm connection")
				}
			}})
			if _, failure := r.Invoke(ctx, a, input); failure == nil || calls.Load() != 2 || connections.Load() != 1 {
				t.Fatalf("failure=%+v tool calls=%d connections=%d", failure, calls.Load(), connections.Load())
			}
		})
	}
}

func TestSection10Ceiling(t *testing.T) {
	for _, tc := range []struct {
		tool           domain.ToolID
		class, allowed string
		want           bool
	}{
		{domain.ToolHaepari, "read", "read", true},
		{domain.ToolMulgae, "action", "action", false},
		{domain.ToolGaori, "read", "action", false},
		{domain.ToolPodway, "action", "action", false},
		{domain.ToolSanho, "read_with_effect", "read_with_effect", false},
		{domain.ToolGaebokchi, "read_with_effect", "read_with_effect", true},
		{domain.ToolSorage, "action", "action", true},
		{domain.ToolSorage, "read", "", false},
		{domain.ToolSorage, "admin_config", "admin_config", false},
		{domain.ToolHaeryong, "destructive", "destructive", true},
		{domain.ToolHaeryong, "read", "", false},
		{domain.ToolDolgorae, "read", "read", false},
	} {
		op := operation("fixture", http.MethodGet, tc.class)
		if tc.tool == domain.ToolGaebokchi && tc.class == "read_with_effect" {
			op.Effects = []string{"provider-network"}
		}
		policy := Policy{RemoteClass: tc.allowed}
		if got := remotePermitted(tc.tool, op, policy); got != tc.want {
			t.Errorf("%s %s with %s = %v", tc.tool, tc.class, tc.allowed, got)
		}
		op.Remote = new(false)
		if remotePermitted(tc.tool, op, policy) {
			t.Errorf("%s manifest could not narrow remote ceiling", tc.tool)
		}
	}
}

func TestRemoteCLICeilingRejectsMacOnlyReadsBeforeResolve(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "mulgae")
	script := `#!/bin/sh
printf x >> "$0.calls"
printf '%s\n' '{"name":"mulgae","version":"1.0.0","read_schemas":[{"command":"runs list","schema":"mulgae.runs-list/v1","remote":true,"class":"read","target":"project"},{"command":"status","schema":"mulgae.run-status/v1","remote":true,"class":"read","target":"project"},{"command":"inspect","schema":"mulgae.review-inspection/v1","remote":true,"class":"read","target":"project"},{"command":"findings","schema":"mulgae.review-findings/v1","remote":true,"class":"read","target":"project"},{"command":"read-finding","schema":"mulgae.finding-content/v1","remote":true,"class":"read","target":"project"},{"command":"read-report","schema":"mulgae.report-content/v1","remote":true,"class":"read","target":"project"}],"errors":[{"code":"run_not_found","exit_code":4,"action_class":"target_missing","retryable":false}]}'
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolMulgae, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinSchemaRange, Min: "1"},
		CLI:     &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--project-root", Environment: map[string]string{"PATH": "/usr/bin:/bin"}}}
	tool, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	resolves := 0
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolves++
		return Target{CLI: tool, Registration: reg, Workspace: clirunner.Target{WorkspaceID: "ws", Root: filepath.Dir(binary)}}, nil
	})
	for _, id := range []string{"read-finding", "read-report"} {
		input := Input{Request: Request{Tool: reg.ID, Operation: id, Workspace: "ws",
			CLI: &clirunner.ReadParams{RunID: "run", FindingID: "finding"}}}
		if _, f := r.Invoke(t.Context(), access(Remote, time.Time{}), input); f == nil || f.Status != http.StatusForbidden {
			t.Fatalf("%s failure=%+v", id, f)
		}
	}
	log, err := os.ReadFile(binary + ".calls")
	if err != nil || string(log) != "x" || resolves != 0 {
		t.Fatalf("resolution calls=%d subprocess log=%q err=%v", resolves, log, err)
	}
}

func TestSanhoCLIReadScrubsMacInternalFields(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "/usr/bin/git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init worktree fixture: %v: %s", err, out)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	row, err := anchors.CurrentWorktree(t.Context(), dir)
	if err != nil || row.Ref == "" {
		t.Fatalf("resolve worktree fixture: %v", err)
	}
	binary := filepath.Join(root, "sanho")
	script := `#!/bin/sh
if [ "$1" = version ]; then
    if [ "$2" = --contract ]; then
        printf '%s\n' '{"error":{"code":"invalid_arguments","message":"unknown flag: --contract"}}'
        exit 1
    fi
    printf '%s\n' '{"name":"sanho","version":"v0.2.10"}'
else
    printf '%s\n' '{"project":"gul","workspace_id":"/private/workspace","canonical":{"head":"abc123","publication_url":"git@example.invalid:private/repo"},"siblings":[{"workspace_id":"opaque-id","grant_id":"grant","request_key":"request","mutation_key":"mutation","plan_token":"plan","page_token":"page","notes":["at /private/file","safe note"]}],"paths":["dir /file.md","/Users/example/secret"],"conflicts":["dir /conflict.md","/tmp/conflict"]}'
fi
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolSanho, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinVersionRange, Min: "v0.2.10"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetCWD,
			Environment: map[string]string{"PATH": "/usr/bin:/bin", "GIT_OPTIONAL_LOCKS": "0", "SANHO_HOME": root}}}
	cli, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: reg, CLI: cli, Workspace: clirunner.Target{
			WorkspaceID: "ws", Root: root, Git: row.Binding, Anchor: row.Binding,
		}}, nil
	})
	input := Input{Request: Request{Tool: reg.ID, Operation: "status", Workspace: "ws"}}
	for _, origin := range []Ingress{Local, Desktop, Remote} {
		got, failure := r.Invoke(t.Context(), access(origin, time.Time{}), input)
		const want = `{"canonical":{"head":"abc123"},"project":"gul","siblings":[{}]}`
		if failure != nil || string(got.Data) != want || got.ObservedAt == nil || got.ObservedAt.Location() != time.UTC {
			t.Fatalf("%s CLI read data=%s failure=%+v", origin, got.Data, failure)
		}
	}
}

func TestSanhoRouterRejectsInternalAndBackgroundReadsBeforeResolving(t *testing.T) {
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		t.Fatal("Sanho resolved outside a browser observation")
		return Target{}, nil
	})
	for _, origin := range []Ingress{Local, Desktop, Remote} {
		for _, op := range []string{"version", "state --all"} {
			input := Input{Request: Request{Tool: domain.ToolSanho, Operation: op, Workspace: "ws"}}
			if _, failure := r.Invoke(t.Context(), access(origin, time.Time{}), input); failure == nil || failure.Status != http.StatusForbidden {
				t.Fatalf("%s/%s failure=%+v", origin, op, failure)
			}
		}
		for _, op := range []string{"status", "version"} {
			input := Input{Request: Request{Tool: domain.ToolSanho, Operation: op, Workspace: "ws"}}
			if _, failure := r.Read(t.Context(), access(origin, time.Time{}), input); failure == nil || failure.Status != http.StatusForbidden {
				t.Fatalf("background %s/%s failure=%+v", origin, op, failure)
			}
		}
	}
}

func TestGaebokchiRemoteDisabledIsDeniedBeforeBusy(t *testing.T) {
	reg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	entered := make(chan struct{})
	r := New(func(ctx context.Context, _ domain.ToolID, _ string, remote bool) (Target, error) {
		if remote {
			t.Error("remote-disabled refresh reached the subprocess resolver")
			return Target{}, clirunner.ErrRemote
		}
		close(entered)
		<-ctx.Done()
		return Target{}, ctx.Err()
	})
	r.ConfigureUsage(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: reg}, nil
	}, nil)
	input := Input{Request: Request{Tool: reg.ID}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Invoke(ctx, access(Desktop, time.Time{}), input)
	}()
	defer func() {
		cancel()
		<-done
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("Mac refresh did not reserve the slot")
	}
	if _, f := r.Invoke(ctx, access(Desktop, time.Time{}), input); f == nil ||
		f.Status != http.StatusTooManyRequests || f.Error.Code != "busy" {
		t.Fatalf("active Mac refresh failed to hold the slot: %+v", f)
	}
	if _, f := r.Invoke(ctx, access(Remote, time.Time{}), input); f == nil ||
		f.Status != http.StatusForbidden || f.Error.Code != "denied" {
		t.Fatalf("remote-disabled refresh should be denied before busy: %+v", f)
	}
}

func TestGaebokchiSnapshotPreservesRemoteFalseReadPolicy(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "gaebokchi")
	const script = `#!/bin/sh
case "$*" in
    'version --json') printf '%s\n' '{"name":"gaebokchi","version":"1.0.0","read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":false,"class":"read_with_effect","effects":["provider-network"],"target":"none"}],"errors":[{"exit_code":1,"action_class":"operator_repair","retryable":false},{"exit_code":2,"action_class":"operator_repair","retryable":false},{"exit_code":130,"action_class":"empty","retryable":false},{"exit_code":143,"action_class":"empty","retryable":false}]}' ;;
    --json) printf '%s\n' '{"results":[{"target_id":"codex:0","provider":"codex","account":"work","status":"ok"}]}' ;;
    *) exit 2 ;;
esac
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinExactVersion, Value: "1.0.0"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: 3000,
			Environment: map[string]string{"HOME": root, "TMPDIR": root, "PATH": "/usr/bin:/bin"}}}
	tool, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: reg, CLI: tool}, nil
	})
	r.ConfigureUsage(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: reg}, nil
	}, nil)
	refresh := Input{Request: Request{Tool: reg.ID}}
	snapshot := Input{Request: Request{Tool: reg.ID, Operation: "snapshot"}}
	mac, remote := access(Desktop, time.Time{}), access(Remote, time.Time{})
	if out, failure := r.Invoke(t.Context(), remote, snapshot); failure != nil || out.State != "empty" {
		t.Fatalf("empty snapshot: %+v %+v", out, failure)
	}
	refreshed, failure := r.Invoke(t.Context(), mac, refresh)
	if failure != nil || refreshed.ObservedAt == nil || !strings.Contains(string(refreshed.Data), `"account":"work"`) {
		t.Fatalf("Mac refresh: %+v %+v", refreshed, failure)
	}
	if out, failure := r.Invoke(t.Context(), mac, snapshot); failure != nil || out.State != "ready" ||
		string(out.Data) != string(refreshed.Data) || out.ObservedAt == nil || !out.ObservedAt.Equal(*refreshed.ObservedAt) {
		t.Fatalf("Mac snapshot: %+v %+v", out, failure)
	}
	if out, failure := r.Invoke(t.Context(), remote, snapshot); failure == nil ||
		failure.Status != http.StatusForbidden || failure.Error.Code != "denied" || out.Data != nil || out.ObservedAt != nil {
		t.Fatalf("remote snapshot: %+v %+v", out, failure)
	}
}

func TestGaebokchiDeadlinePublishesGraceSnapshot(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "gaebokchi")
	const script = `#!/bin/sh
if [ "$*" = "version --json" ]; then
    printf '%s\n' '{"name":"gaebokchi","version":"v0.1.2","read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true,"class":"read_with_effect","effects":["provider-network"],"target":"none"}],"errors":[{"exit_code":1,"action_class":"operator_repair","retryable":false},{"exit_code":2,"action_class":"operator_repair","retryable":false},{"exit_code":130,"action_class":"empty","retryable":false},{"exit_code":143,"action_class":"empty","retryable":false}]}'
    exit
fi
[ "$*" = "--json" ] || exit 2
if [ ! -f "$HOME/deadline" ]; then
    printf '%s\n' '{"results":[{"target_id":"codex:0","provider":"codex","status":"ok","used_percent":3}]}'
    exit
fi
publish() {
    printf '%s\n' '{"results":[{"target_id":"codex:0","provider":"codex","status":"ok","used_percent":6}]}'
    exit 143
}
trap publish TERM
while :; do /bin/sleep 0.1; done
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinExactVersion, Value: "v0.1.2"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: 1000,
			Environment: map[string]string{"HOME": root, "TMPDIR": root, "PATH": root}}}
	tool, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: reg, CLI: tool}, nil
	})
	r.ConfigureUsage(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: reg}, nil
	}, nil)
	mac := access(Desktop, time.Time{})
	invoke := func(operation string) Result {
		t.Helper()
		out, failure := r.Invoke(t.Context(), mac, Input{Request: Request{Tool: reg.ID, Operation: operation}})
		if failure != nil {
			t.Fatalf("%q: %+v", operation, failure)
		}
		return out
	}
	prior := invoke("")
	if prior.State != "ready" || prior.ObservedAt == nil || !strings.Contains(string(prior.Data), `"used_percent":3`) {
		t.Fatalf("initial snapshot: %+v", prior)
	}
	if err := os.WriteFile(filepath.Join(root, "deadline"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	timedOut := invoke("")
	if timedOut.State != "timeout" || timedOut.ObservedAt == nil || !timedOut.ObservedAt.After(*prior.ObservedAt) ||
		!strings.Contains(string(timedOut.Data), `"used_percent":6`) {
		t.Fatalf("deadline did not return the new grace document: %+v", timedOut)
	}
	cached := invoke("snapshot")
	if cached.State != "ready" || cached.ObservedAt == nil || !cached.ObservedAt.Equal(*timedOut.ObservedAt) ||
		string(cached.Data) != string(timedOut.Data) {
		t.Fatalf("deadline grace document did not replace the snapshot: %+v", cached)
	}
}

func TestGaebokchiRefreshCooldownStartsAtAdmission(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "gaebokchi")
	script := `#!/bin/sh
if [ "$1" = version ]; then
    printf '%s\n' '{"name":"gaebokchi","version":"1.0.0","read_schemas":[{"command":"","schema":"gaebokchi.usage-snapshot/v1","remote":true,"class":"read_with_effect","effects":["provider-network"],"target":"none"}],"errors":[{"exit_code":1,"action_class":"operator_repair","retryable":false},{"exit_code":2,"action_class":"operator_repair","retryable":false},{"exit_code":130,"action_class":"empty","retryable":false},{"exit_code":143,"action_class":"empty","retryable":false}]}'
    exit
fi
if [ ! -f "$0.calls" ]; then
    printf x > "$0.calls"
    exit 1
fi
printf x >> "$0.calls"
printf '%s\n' '{"results":[]}'
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolGaebokchi, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary},
		Pin:     domain.ToolPin{Kind: domain.PinExactVersion, Value: "1.0.0"},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetNone, DeadlineMillis: 3000,
			Environment: map[string]string{"HOME": filepath.Dir(binary), "TMPDIR": filepath.Dir(binary), "PATH": "/usr/bin:/bin"}}}
	tool, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{CLI: tool, Registration: reg}, nil
	}
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	r := New(resolve)
	r.ConfigureUsage(resolve, func() time.Time { return now })
	input := Input{Request: Request{Tool: reg.ID}}
	snapshot := Input{Request: Request{Tool: reg.ID, Operation: "snapshot"}}
	remote := access(Remote, time.Time{})
	for _, request := range []Input{input, snapshot} {
		if _, f := r.Read(t.Context(), remote, request); f == nil || f.Status != http.StatusForbidden {
			t.Fatalf("background usage admitted: %+v", f)
		}
	}
	if _, f := r.Invoke(t.Context(), remote, input); f == nil || f.Error.Code != "USAGE_QUERY_FAILED" ||
		!r.refreshUntil.Equal(now.Add(5*time.Minute)) {
		t.Fatalf("failed remote refresh: failure=%+v until=%v", f, r.refreshUntil)
	}
	until := r.refreshUntil
	if _, f := r.Invoke(t.Context(), remote, input); f == nil || f.Status != http.StatusTooManyRequests ||
		f.Error.Code != "usage_cooldown" || f.Error.Class != contracts.ActionUnavailable || f.Error.Retryable || len(f.Header) != 0 {
		t.Fatalf("cooldown after a failed refresh with no cache: %+v", f)
	}
	for _, origin := range []Ingress{Local, Desktop} {
		if _, f := r.Invoke(t.Context(), access(origin, time.Time{}), input); f != nil {
			t.Fatalf("%s refresh during remote cooldown: %+v", origin, f)
		}
	}
	cached, f := r.Invoke(t.Context(), remote, snapshot)
	if f != nil || cached.State != "ready" || cached.ObservedAt == nil || !r.refreshUntil.Equal(until) {
		t.Fatalf("Mac refresh changed the cooldown or lost the snapshot: %+v %+v", cached, f)
	}
	now = until.Add(-time.Nanosecond)
	if _, f := r.Invoke(t.Context(), remote, input); f == nil || f.Error.Code != "usage_cooldown" ||
		f.Header.Get("X-Gul-Usage-Fetched-At") != cached.ObservedAt.Format(time.RFC3339) {
		t.Fatalf("remote cooldown before the boundary: %+v", f)
	}
	now = until
	if _, f := r.Invoke(t.Context(), remote, input); f != nil {
		t.Fatalf("remote cooldown after five minutes: %+v", f)
	}
	log, err := os.ReadFile(binary + ".calls")
	if err != nil || string(log) != "xxxx" || !r.refreshUntil.Equal(until.Add(5*time.Minute)) {
		t.Fatalf("subprocess log=%q remote cooldown=%v err=%v", log, r.refreshUntil, err)
	}
}

func TestPreconditionsAndActorPins(t *testing.T) {
	op := operation("handoff.accept", http.MethodPost, "action")
	op.Body, op.Actor = "json", "either"
	op.RequestHeaders = []string{"If-Match"}
	op.Preconditions = []contracts.Precondition{{In: "body", Name: "rev"}, {In: "header", Name: "If-Match"}, {In: "query", Name: "epoch"}}
	policy := jsonPolicy("action")
	policy.QueryFields, policy.BodyFields = []string{"epoch", "as"}, []string{"rev", "actor", "asUser"}
	r, calls := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{op}, policies: map[string]Policy{op.ID: policy}},
		func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"actor":"user","asUser":true,"rev":12}` || r.URL.Query().Get("as") != "user" ||
				r.URL.Query().Get("epoch") != "7" || r.Header.Get("If-Match") != `"r12"` {
				t.Errorf("wire body=%s query=%s header=%v", body, r.URL.RawQuery, r.Header)
			}
			writeData(w, `{"handoffId":"h1","reviewState":"accepted","revision":1,"rowVersion":2}`)
		})
	for _, tc := range []struct {
		name  string
		alter func(*Input)
	}{
		{"body missing", func(i *Input) { i.Arguments.Body = json.RawMessage(`{"actor":"project"}`) }},
		{"body duplicate", func(i *Input) { i.Arguments.Body = json.RawMessage(`{"rev":12,"rev":12}`) }},
		{"header nominated", func(i *Input) { i.Header.Set("Connection", "if-match") }},
		{"header duplicate", func(i *Input) { i.Header.Add("If-Match", `"r12"`) }},
		{"query missing", func(i *Input) { delete(i.Arguments.Query, "epoch") }},
		{"unknown query", func(i *Input) { i.Arguments.Query["path"] = "/private" }},
		{"unknown param", func(i *Input) { i.Arguments.Params = map[string]string{"url": "http://elsewhere"} }},
		{"valid", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := request(op.ID)
			input.Arguments.Body = json.RawMessage(`{"rev":12,"actor":"project","asUser":false}`)
			input.Arguments.Query = map[string]string{"epoch": "7", "as": "project"}
			input.Header = http.Header{"If-Match": {`"r12"`}}
			if tc.alter != nil {
				tc.alter(&input)
			}
			if _, f := r.Invoke(t.Context(), access(Remote, time.Time{}), input); (f == nil) != (tc.alter == nil) {
				t.Fatalf("failure=%+v", f)
			}
		})
	}
	if calls.Load() != 1 {
		t.Fatalf("tool received %d precondition calls", calls.Load())
	}
}

func TestPurposeCapabilitiesAndRemoteDTO(t *testing.T) {
	read := operation("handoff.get", http.MethodGet, "read")
	withEffect := operation("effect", http.MethodGet, "read_with_effect")
	withEffect.Effects = []string{"read-receipt"}
	blocking := operation("blocking", http.MethodGet, "read")
	blocking.Blocking = true
	cost := operation("cost", http.MethodGet, "read")
	cost.Cost = "provider"
	requires := operation("requires", http.MethodGet, "read")
	requires.Requires = "feature.not-advertised"
	project := operation("project", http.MethodGet, "read")
	project.Actor = "project"
	end := operation("end", http.MethodPost, "action")
	end.PrincipalEnd = true
	dto := operation("no-dto", http.MethodGet, "read")
	policies := make(map[string]Policy)
	ops := []contracts.Operation{read, withEffect, blocking, cost, requires, project, end, dto}
	for _, op := range ops {
		policies[op.ID] = jsonPolicy(op.Class, "value")
	}
	policies[dto.ID] = jsonPolicy("read")
	r, calls := fixtureRouter(t, fixtureOptions{operations: ops, policies: policies}, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == read.Path && r.Header.Get("Aquarium-Passive-Read") != "1" {
			t.Error("background read missing passive marker")
		}
		writeData(w, `{"value":true}`)
	})
	local, remote := access(Local, time.Time{}), access(Remote, time.Time{})
	for _, op := range []contracts.Operation{withEffect, blocking, cost, requires} {
		if _, failure := r.Read(t.Context(), local, request(op.ID)); failure == nil {
			t.Errorf("background %s was allowed", op.ID)
		}
	}
	for _, op := range []contracts.Operation{requires, project, end, dto, cost} {
		if _, failure := r.Invoke(t.Context(), remote, request(op.ID)); failure == nil {
			t.Errorf("remote %s was allowed", op.ID)
		}
	}
	if _, failure := r.Read(t.Context(), local, request(read.ID)); failure != nil || calls.Load() != 1 {
		t.Fatalf("background read failure=%+v calls=%d", failure, calls.Load())
	}
}

func TestBrowserInvokeAndDownloadRejectBlockingOperations(t *testing.T) {
	invoke := operation("blocking-invoke", http.MethodGet, "read")
	invoke.Blocking = true
	download := operation("blocking-download", http.MethodGet, "read")
	download.Blocking, download.Response = true, "stream"
	r, calls := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{invoke, download},
		policies: map[string]Policy{invoke.ID: jsonPolicy("read", "done"), download.ID: {
			RemoteClass: "read", DownloadName: "fixture.txt",
		}}}, func(http.ResponseWriter, *http.Request) { t.Error("blocking operation dispatched") })
	for _, origin := range []Ingress{Local, Desktop, Remote} {
		a := access(origin, time.Time{})
		if _, f := r.Invoke(t.Context(), a, request(invoke.ID)); f == nil || f.Status != http.StatusForbidden {
			t.Fatalf("%s Invoke failure=%+v", origin, f)
		}
		if _, f := r.Download(t.Context(), a, request(download.ID)); f == nil || f.Status != http.StatusForbidden {
			t.Fatalf("%s Download failure=%+v", origin, f)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("blocking wire calls=%d", calls.Load())
	}
}

func TestKeyModesAndRegisteredRecovery(t *testing.T) {
	optional := operation("handoff.deletion_approve", http.MethodPost, "action")
	optional.Idempotency = "key-optional"
	required := operation("handoff.accept", http.MethodPost, "action")
	required.Idempotency = "key-required"
	natural := operation("handoff.pin", http.MethodPut, "action")
	natural.Idempotency = "natural"
	replay := operation("memo.add", http.MethodPost, "action")
	replay.Idempotency, replay.OutcomeLookup = "key-replay-only", "memo.get"
	lookup := operation("memo.get", http.MethodGet, "read")
	unwired := operation("memo.done", http.MethodPost, "action")
	unwired.Idempotency = "key-replay-only"
	const key = "ab000000-0000-4000-8000-000000000001"
	policies := map[string]Policy{}
	ops := []contracts.Operation{optional, required, natural, replay, lookup, unwired}
	for _, op := range ops {
		policies[op.ID] = jsonPolicy(op.Class, "done")
	}
	policy := policies[replay.ID]
	policy.QueryFields = []string{"replay"}
	policy.Replay = func(_ string, args Arguments) (Arguments, error) {
		args.Query = map[string]string{"replay": "true"}
		return args, nil
	}
	policy.Outcome = func(key string, _ json.RawMessage) (Arguments, error) {
		return Arguments{Query: map[string]string{"original_key": key}}, nil
	}
	policies[replay.ID] = policy
	policy = policies[lookup.ID]
	policy.QueryFields = []string{"original_key"}
	policies[lookup.ID] = policy

	r, calls := fixtureRouter(t, fixtureOptions{operations: ops, policies: policies}, func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Idempotency-Key")
		switch r.URL.Path {
		case optional.Path:
			if !keyPattern.MatchString(got) {
				t.Error("optional key was not generated")
			}
		case required.Path, replay.Path:
			if got != key || r.URL.Path == replay.Path && r.URL.Query().Get("replay") != "true" {
				t.Errorf("key=%q query=%s", got, r.URL.RawQuery)
			}
		case lookup.Path:
			if got != "" || r.URL.Query().Get("original_key") != key {
				t.Error("lookup lost original key")
			}
		case natural.Path:
			if got != "" {
				t.Error("natural operation sent a key")
			}
		default:
			t.Error("unregistered replay encoding ran")
		}
		writeData(w, `{"handoffId":"h1","reviewState":"accepted","rowVersion":1,"memo":{"id":"m1","title":"done"},"changed":true,"replayed":false,"title":"done"}`)
	})
	a := access(Local, time.Time{})
	for _, id := range []string{required.ID, replay.ID} {
		if _, failure := r.Invoke(t.Context(), a, request(id)); failure == nil || failure.Status != http.StatusBadRequest {
			t.Fatalf("%s was accepted without a caller key: %+v", id, failure)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("keyless wire calls=%d", calls.Load())
	}
	for _, op := range []contracts.Operation{optional, natural, required, required, replay} {
		input := request(op.ID)
		if op.ID == required.ID || op.ID == replay.ID {
			input.Key = key
		}
		input.Recover = op.ID == replay.ID
		res, failure := r.Invoke(t.Context(), a, input)
		if failure != nil || input.Key != "" && res.Key != input.Key || op.ID == optional.ID && !keyPattern.MatchString(res.Key) {
			t.Fatalf("%s result=%+v failure=%+v", op.ID, res, failure)
		}
	}
	for _, id := range []string{natural.ID, required.ID, unwired.ID} {
		input := request(id)
		input.Key = key
		if id == required.ID {
			input.Key = strings.ToUpper(key)
		}
		input.Recover = id == unwired.ID
		if _, failure := r.Invoke(t.Context(), a, input); failure == nil {
			t.Fatalf("%s permitted invalid key or replay", id)
		}
	}
	if calls.Load() != 6 {
		t.Fatalf("wire calls=%d", calls.Load())
	}
}

func TestPlanCommitAndAdminIngress(t *testing.T) {
	plan := operation("handoff.get", http.MethodPost, "action")
	commit := operation("config.update", http.MethodPost, "admin_config")
	commit.Body = "json"
	commit.Idempotency = "key-required"
	commit.Confirm = &contracts.Confirmation{Plan: plan.ID, ImpactField: "title"}
	admin := operation("runtime.reload", http.MethodPost, "admin_config")
	policy := jsonPolicy("admin_config")
	policy.BodyFields = []string{"plan_id"}
	policy.BindPlan = func(raw json.RawMessage, proposed Arguments) (Arguments, error) {
		doc, err := contracts.RequestObject(raw)
		if err != nil || doc["plan_id"] != "p1" || !proposed.empty() {
			return Arguments{}, errors.New("plan mismatch")
		}
		return Arguments{Body: json.RawMessage(`{"plan_id":"p1"}`)}, nil
	}
	commitKey := make(chan string, 1)
	r, calls := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{plan, commit, admin},
		policies: map[string]Policy{plan.ID: jsonPolicy("action"), commit.ID: policy, admin.ID: jsonPolicy("admin_config")}},
		func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == plan.Path {
				writeData(w, `{"plan_id":"p1","title":"one service restarts"}`)
				return
			}
			if r.Header.Get("Aquarium-Auth-Strength") != "step-up" || r.Header.Get("Aquarium-Origin") != "local" {
				t.Errorf("admin auth %v", r.Header)
			}
			if r.URL.Path == commit.Path {
				commitKey <- r.Header.Get("Idempotency-Key")
				body, _ := io.ReadAll(r.Body)
				if string(body) != `{"plan_id":"p1"}` {
					t.Errorf("commit body=%s", body)
				}
			}
			writeData(w, `{"key":"ui.pageSize","configRevision":1,"applied":[],"restartRequired":[]}`)
		})
	input := request(commit.ID)
	input.Plan = &Arguments{}
	local, desktop := access(Local, time.Now()), access(Desktop, time.Now())
	result, failure := r.Invoke(t.Context(), desktop, input)
	if failure != nil || !keyPattern.MatchString(result.Confirmation) || !keyPattern.MatchString(result.Key) ||
		string(result.Impact) != `"one service restarts"` || result.Data != nil {
		t.Fatalf("plan=%+v failure=%+v", result, failure)
	}
	input = request(commit.ID)
	input.Confirmed = true
	if _, failure := r.Invoke(t.Context(), desktop, input); failure == nil {
		t.Fatal("direct commit accepted")
	}
	input.Confirmation = result.Confirmation
	for _, wrong := range []Access{access(Remote, time.Now()), access(Desktop, time.Time{}), access("", time.Now())} {
		if _, failure := r.Invoke(t.Context(), wrong, input); failure == nil {
			t.Fatal("wrong ingress or missing step-up accepted")
		}
	}
	input.Arguments.Body = json.RawMessage(`{"plan_id":"p2"}`)
	if _, failure := r.Invoke(t.Context(), desktop, input); failure == nil {
		t.Fatal("plan substitution accepted")
	}
	input.Arguments = Arguments{}
	input.Key = "ab000000-0000-4000-8000-000000000099"
	if _, failure := r.Invoke(t.Context(), desktop, input); failure == nil {
		t.Fatal("substituted commit key accepted")
	}
	input.Key = result.Key
	if _, failure := r.Invoke(t.Context(), desktop, input); failure != nil {
		t.Fatalf("valid commit failed: %+v", failure)
	}
	if got := <-commitKey; got != result.Key {
		t.Fatalf("commit key=%q, plan key=%q", got, result.Key)
	}
	if _, failure := r.Invoke(t.Context(), desktop, input); failure == nil {
		t.Fatal("confirmation replay accepted")
	}
	input = request(admin.ID)
	if _, failure := r.Invoke(t.Context(), desktop, input); failure == nil {
		t.Fatal("unconfirmed admin accepted")
	}
	input.Confirmed = true
	if _, failure := r.Read(t.Context(), desktop, input); failure == nil {
		t.Fatal("automatic admin accepted")
	}
	if _, failure := r.Invoke(t.Context(), desktop, input); failure != nil || calls.Load() != 3 {
		t.Fatalf("desktop admin failure=%+v calls=%d", failure, calls.Load())
	}
	if _, failure := r.Invoke(t.Context(), local, input); failure != nil || calls.Load() != 4 {
		t.Fatalf("local admin failure=%+v calls=%d", failure, calls.Load())
	}
}

func TestPinnedShapesAndStreamingDownload(t *testing.T) {
	entry := operation("handoff.pin", http.MethodPost, "action")
	entry.Path = "/api/shared"
	entry.Operation, entry.Body, entry.Shape = "shared", "json", &contracts.RequestShape{ContentType: "application/json", Variant: "a"}
	other := entry
	other.ID, other.Shape = "handoff.unpin", &contracts.RequestShape{ContentType: "application/json", Variant: "b"}
	upload := operation("handoff.archive", http.MethodPost, "action")
	upload.Operation, upload.Body = upload.ID, "stream"
	upload.Shape = &contracts.RequestShape{ContentType: "multipart/form-data", Variant: "ReviseUpload"}
	upload.Preconditions = []contracts.Precondition{{In: "header", Name: "If-Match"}}
	upload.RequestHeaders = []string{"If-Match"}
	standalone := upload
	standalone.ID, standalone.Path, standalone.Operation, standalone.Shape = "handoff.unarchive", "/api/standalone", "", nil
	download := operation("download", http.MethodGet, "read")
	download.Response = "stream"
	download.Idempotency = "natural"
	download.ResponseHeaders = []string{"Content-Disposition", "X-Content-Type-Options", "Cache-Control", "Content-Security-Policy",
		"Authorization", "Proxy-Authorization", "Cookie", "Set-Cookie", "Aquarium-*", "Idempotency-Key", "X-Idempotency-Key",
		"Forwarded", "Via", "X-Forwarded-*", "X-Real-Ip", "Upgrade", "Location", "Origin", "Referer", "Sec-*", "Clear-Site-Data", "Refresh",
		"Strict-Transport-Security", "Content-Range", "ETag", "Last-Modified"}
	shapePolicy := jsonPolicy("action", "done")
	shapePolicy.BodyFields = []string{"kind"}
	const size = serviceclient.MaxControlBytes + 1024
	payload := strings.Repeat("x", size)
	r, calls := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{entry, other, upload, standalone, download},
		policies: map[string]Policy{entry.ID: shapePolicy, other.ID: shapePolicy, upload.ID: jsonPolicy("", "done"),
			standalone.ID: jsonPolicy("", "done"),
			download.ID:   {RemoteClass: "read", DownloadName: "../unsafe/\r\nx.txt", QueryFields: []string{"close"}}},
		index: []contracts.ContractOperation{
			{Method: entry.Method, Path: entry.Path, OperationID: "shared", Requests: map[string]contracts.RequestMedia{"application/json": {
				Variants: map[string]json.RawMessage{
					"a": json.RawMessage(`{"type":"object","required":["kind"],"properties":{"kind":{"const":"a"}}}`),
					"b": json.RawMessage(`{"type":"object","required":["kind"],"properties":{"kind":{"const":"b"}}}`),
				}}}},
			{Method: upload.Method, Path: upload.Path, OperationID: upload.ID, Requests: map[string]contracts.RequestMedia{"multipart/form-data": {
				Variants: map[string]json.RawMessage{"ReviseUpload": json.RawMessage(`{"type":"string"}`)},
			}}},
			{Method: standalone.Method, Path: standalone.Path, OperationID: standalone.ID},
			{Method: download.Method, Path: download.Path, OperationID: download.ID},
		}}, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case upload.Path, standalone.Path:
			n, err := io.Copy(io.Discard, r.Body)
			if n != size || err != nil || r.Header.Get("Content-Type") != "Multipart/Form-Data; boundary=fixture" {
				t.Errorf("upload size=%d type=%q err=%v", n, r.Header.Get("Content-Type"), err)
			}
		case download.Path:
			for _, name := range download.ResponseHeaders {
				if !strings.Contains(name, "*") && name != "Upgrade" && name != "Content-Range" {
					w.Header().Set(name, "unsafe")
				}
			}
			w.Header().Set("Connection", "ETag")
			w.Header().Set("Aquarium-Principal-Ref", "must not leak")
			w.Header().Set("Last-Modified", "Thu, 01 Jan 2026 00:00:00 GMT")
			if r.URL.Query().Has("close") {
				w.Header().Set("Connection", "close, ETag")
				w.Header().Set("Content-Range", "bytes 0-15/32")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = io.WriteString(w, "closing download")
				return
			}
			_, _ = io.WriteString(w, payload)
			return
		}
		writeData(w, `{"done":true}`)
	})
	a := access(Remote, time.Time{})
	input := request(entry.ID)
	input.Arguments.Body = json.RawMessage(`{"kind":"b"}`)
	if _, failure := r.Invoke(t.Context(), a, input); failure == nil {
		t.Fatal("sibling shape accepted")
	}
	input.Operation = other.ID
	if _, failure := r.Invoke(t.Context(), a, input); failure != nil {
		t.Fatalf("pinned variant failed: %+v", failure)
	}
	input = request(upload.ID)
	input.Header = http.Header{"Content-Type": {"application/octet-stream"}, "If-Match": {"revision"}}
	input.Stream = io.NopCloser(strings.NewReader(payload))
	local := access(Local, time.Time{})
	if _, failure := r.Invoke(t.Context(), local, input); failure == nil {
		t.Fatal("mismatched stream type accepted")
	}
	input.Header.Set("Content-Type", "Multipart/Form-Data; boundary=fixture")
	if _, failure := r.Invoke(t.Context(), local, input); failure != nil {
		t.Fatalf("stream rejected: %+v", failure)
	}
	input.Operation = standalone.ID
	input.Stream = io.NopCloser(strings.NewReader(payload))
	input.Header.Set("Content-Type", "multipart/*")
	if _, failure := r.Invoke(t.Context(), local, input); failure == nil {
		t.Fatal("wildcard content type accepted for standalone stream")
	}
	input.Header.Set("Content-Type", "Multipart/Form-Data; boundary=fixture")
	if _, failure := r.Invoke(t.Context(), local, input); failure != nil {
		t.Fatalf("standalone stream rejected: %+v", failure)
	}
	input = request(download.ID)
	if _, failure := r.Invoke(t.Context(), a, input); failure == nil {
		t.Fatal("inline download accepted")
	}
	result, failure := r.Download(t.Context(), a, input)
	if failure != nil || result.Data != nil || result.Download == nil || result.Status != http.StatusOK {
		t.Fatalf("download=%+v failure=%+v", result, failure)
	}
	defer result.Download.Close()
	for name, want := range map[string]string{"Content-Disposition": "attachment; filename=__x.txt", "X-Content-Type-Options": "nosniff",
		"Cache-Control": "no-store", "Content-Security-Policy": "default-src 'none'; sandbox; frame-ancestors 'none'", "ETag": "",
		"Set-Cookie": "", "Location": "", "Aquarium-Principal-Ref": "", "Refresh": "", "Via": "", "Strict-Transport-Security": "",
		"Last-Modified": "Thu, 01 Jan 2026 00:00:00 GMT"} {
		if value := result.Header.Get(name); value != want {
			t.Errorf("%s=%q want %q", name, value, want)
		}
	}
	if n, err := io.Copy(io.Discard, result.Download); n != size || err != nil || calls.Load() != 4 {
		t.Fatalf("download bytes=%d err=%v tool calls=%d", n, err, calls.Load())
	}
	input.Arguments.Query = map[string]string{"close": "1"}
	result, failure = r.Download(t.Context(), a, input)
	if failure != nil || result.Download == nil || result.Status != http.StatusPartialContent {
		t.Fatalf("closing download failed: %+v", failure)
	}
	defer result.Download.Close()
	if result.Header.Get("ETag") != "" || result.Header.Get("Last-Modified") != "Thu, 01 Jan 2026 00:00:00 GMT" ||
		result.Header.Get("Content-Range") != "bytes 0-15/32" {
		t.Fatalf("closing partial download headers: %v", result.Header)
	}
	if body, err := io.ReadAll(result.Download); string(body) != "closing download" || err != nil {
		t.Fatalf("closing download body=%q err=%v", body, err)
	}
}

func TestDownloadCancellationReachesTool(t *testing.T) {
	op := operation("download", http.MethodGet, "read")
	op.Response = "stream"
	done := make(chan struct{})
	r, _ := fixtureRouter(t, fixtureOptions{operations: []contracts.Operation{op},
		policies: map[string]Policy{op.ID: {RemoteClass: "read", DownloadName: "fixture.txt"}}},
		func(w http.ResponseWriter, req *http.Request) {
			_, _ = io.WriteString(w, "first bytes")
			_ = http.NewResponseController(w).Flush()
			<-req.Context().Done()
			close(done)
		})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result, failure := r.Download(ctx, access(Remote, time.Time{}), request(op.ID))
	if failure != nil || result.Download == nil {
		t.Fatalf("download did not start %+v", failure)
	}
	defer result.Download.Close()
	if _, err := io.ReadFull(result.Download, make([]byte, len("first bytes"))); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("tool download survived cancellation")
	}
}

func TestHaeryongContentHeaders(t *testing.T) {
	digest := strings.Repeat("a", 64)
	file := contracts.Operation{RequestHeaders: []string{"range", "IF-RANGE", "etag", "If-Match", "If-None-Match", "Authorization", "X-Gul-*", "X-Other"}}
	chunk := contracts.Operation{RequestHeaders: []string{"Haeryong-Upload-*"}}
	for _, tc := range []struct {
		name string
		kind haeryongContent
		op   contracts.Operation
		in   http.Header
		want http.Header
	}{
		{"closed range", haeryongFile, file, http.Header{"Range": {"bytes=1-2"}, "If-Range": {`"r"`}}, http.Header{"Range": {"bytes=1-2"}, "If-Range": {`"r"`}}},
		{"open range and date", haeryongFile, file, http.Header{"Range": {"bytes=1-"}, "If-Range": {"Thu, 01 Jan 2026 00:00:00 GMT"}}, http.Header{"Range": {"bytes=1-"}, "If-Range": {"Thu, 01 Jan 2026 00:00:00 GMT"}}},
		{"suffix and weak tag", haeryongFile, file, http.Header{"Range": {"bytes=-2"}, "If-Range": {`W/"r"`}}, http.Header{"Range": {"bytes=-2"}, "If-Range": {`W/"r"`}}},
		{"manifest strips If-Range", haeryongFile, contracts.Operation{RequestHeaders: []string{"Range"}}, http.Header{"Range": {"bytes=1-2"}, "If-Range": {`"r"`}}, nil},
		{"connection strips If-Range", haeryongFile, file, http.Header{"Connection": {"If-Range"}, "Range": {"bytes=1-2"}, "If-Range": {`"r"`}}, nil},
		{"manifest strips Range", haeryongFile, contracts.Operation{}, http.Header{"Range": {"bytes=1-2"}}, nil},
		{"connection strips Range", haeryongFile, file, http.Header{"Connection": {"Range"}, "Range": {"bytes=1-2"}}, nil},
		{"manifest strips If-Match", haeryongFile, contracts.Operation{}, http.Header{"If-Match": {`"r"`}}, nil},
		{"connection strips If-Match", haeryongFile, file, http.Header{"Connection": {"If-Match"}, "If-Match": {`"r"`}}, nil},
		{"manifest strips If-None-Match", haeryongFile, contracts.Operation{}, http.Header{"If-None-Match": {"*"}}, nil},
		{"connection strips If-None-Match", haeryongFile, file, http.Header{"Connection": {"If-None-Match"}, "If-None-Match": {"*"}}, nil},
		{"undeclared and nominated", haeryongFile, file, http.Header{"Connection": {"close, eTAG"}, "Etag": {`"r"`}, "Authorization": {"fake"}, "If-Match": {`"revision"`}, "X-Gul-Test": {"fake"}, "X-Other": {"fake"}}, http.Header{"If-Match": {`"revision"`}}},
		{"duplicate range", haeryongFile, file, http.Header{"Range": {"bytes=1-", "bytes=0-"}}, nil},
		{"multiple ranges", haeryongFile, file, http.Header{"Range": {"bytes=0-1,2-3"}}, nil},
		{"empty range", haeryongFile, file, http.Header{"Range": {""}}, nil},
		{"reversed range", haeryongFile, file, http.Header{"Range": {"bytes=3-2"}}, nil},
		{"validator without range", haeryongFile, file, http.Header{"If-Range": {`"r"`}}, nil},
		{"control in header", haeryongFile, file, http.Header{"If-Match": {"\"a\tb\""}}, nil},
		{"chunk", haeryongChunk, chunk, http.Header{uploadOffset: {"0"}, uploadDigest: {digest}, uploadLength: {"65536"}, uploadFinal: {"true"}, "Haeryong-Upload-Unknown": {"fake"}}, http.Header{uploadOffset: {"0"}, uploadDigest: {digest}, uploadLength: {"65536"}, uploadFinal: {"true"}}},
		{"chunk bad offset", haeryongChunk, chunk, http.Header{uploadOffset: {"-1"}, uploadDigest: {digest}}, nil},
		{"chunk bad digest", haeryongChunk, chunk, http.Header{uploadOffset: {"1"}, uploadDigest: {"xyz"}}, nil},
		{"chunk bad length", haeryongChunk, chunk, http.Header{uploadOffset: {"0"}, uploadDigest: {digest}, uploadLength: {"-1"}}, nil},
		{"chunk bad final", haeryongChunk, chunk, http.Header{uploadOffset: {"0"}, uploadDigest: {digest}, uploadFinal: {"false"}}, nil},
		{"chunk nominated offset", haeryongChunk, chunk, http.Header{uploadOffset: {"0"}, uploadDigest: {digest}, "Connection": {uploadOffset}}, nil},
		{"chunk nominated encoding", haeryongChunk, chunk, http.Header{uploadOffset: {"0"}, uploadDigest: {digest}, "Content-Encoding": {"gzip"}, "Connection": {"Content-Encoding"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := tc.kind.requestHeaders(tc.in, tc.op)
			if ok != (tc.want != nil) || !maps.EqualFunc(got, tc.want, slices.Equal) {
				t.Fatalf("headers=%v valid=%v, want %v", got, ok, tc.want)
			}
		})
	}
}

func TestHaeryongFileJSONResponse(t *testing.T) {
	c := invocation{target: Target{Registration: domain.ToolRegistration{ID: domain.ToolHaeryong}}, purpose: download}
	op := contracts.Operation{Method: http.MethodGet, Path: "/api/v1/versions/{id}/file", Response: "stream"}
	reg := contracts.ReadRegistration{Tool: domain.ToolHaeryong, ID: "file", Profile: contracts.ProfileHaeryong,
		Schemas: []string{string(contracts.ProfileHaeryong)}}
	for _, tc := range []struct {
		name, data string
		status     int
		valid      bool
	}{
		{"directory", `{"path":"dir","kind":"directory"}`, http.StatusOK, true},
		{"symlink", `{"path":"link","kind":"symlink"}`, http.StatusOK, true},
		{"missing path", `{"kind":"directory"}`, http.StatusOK, false},
		{"empty path", `{"path":"","kind":"directory"}`, http.StatusOK, false},
		{"non-string path", `{"path":123,"kind":"directory"}`, http.StatusOK, false},
		{"invalid kind", `{"path":"a.txt","kind":"file"}`, http.StatusOK, false},
		{"JSON partial response", `{"path":"dir","kind":"directory"}`, http.StatusPartialContent, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &serviceclient.Response{StatusCode: tc.status, ContentType: []string{"application/json; charset=utf-8"},
				ContentLength: 1, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader(`{"data":` + tc.data + `,"request_id":"fixture"}`))}
			result, _, failure := c.consume(resp, op, Policy{}, reg, serviceclient.Request{})
			if result.Download != nil {
				_ = result.Download.Close()
				t.Fatal("JSON response was exposed as an attachment")
			}
			if tc.valid {
				if failure != nil || len(result.Data) == 0 {
					t.Fatalf("metadata result=%+v failure=%+v", result, failure)
				}
			} else if failure == nil || failure.Status != http.StatusBadGateway || failure.Error.Code != "invalid_tool_response" {
				t.Fatalf("invalid metadata failure=%+v", failure)
			}
		})
	}
}

func TestHaeryongContentPolicyBeforeDispatch(t *testing.T) {
	chunk := operation("chunk", http.MethodPut, "destructive")
	chunk.Path = "/api/v1/uploads/{id}/entries"
	chunk.Body, chunk.Response, chunk.Idempotency = "stream", "json", "key-required"
	chunk.Operation, chunk.Shape = chunk.ID, &contracts.RequestShape{ContentType: "application/octet-stream"}
	chunk.RequestHeaders = []string{"Haeryong-Upload-*", "If-Match"}
	chunk.Preconditions = []contracts.Precondition{{In: "header", Name: "If-Match"}, {In: "query", Name: "path"}}
	direct := operation("direct", http.MethodPost, "action")
	direct.Path, direct.Body, direct.Response = "/api/v1/contexts", "stream", "json"
	direct.Operation, direct.Shape = direct.ID, &contracts.RequestShape{ContentType: "application/octet-stream"}
	direct.Confirm = &contracts.Confirmation{Plan: "plan", ImpactField: "impact"}
	direct.Remote = new(true)
	plan := operation("plan", http.MethodGet, "read")
	plan.Path = "/api/v1/plan"
	policy := func(class string, fields ...string) Policy {
		return Policy{RemoteClass: class, QueryFields: fields, ResponseSchemas: []string{string(contracts.ProfileHaeryong)}}
	}
	index := []contracts.ContractOperation{}
	for _, op := range []contracts.Operation{chunk, direct, plan} {
		binding := contracts.ContractOperation{Method: op.Method, Path: op.Path, OperationID: op.ID}
		if op.Shape != nil {
			binding.Requests = map[string]contracts.RequestMedia{"application/octet-stream": {Schema: json.RawMessage(`{"type":"string"}`)}}
		}
		index = append(index, binding)
	}
	opts := fixtureOptions{tool: domain.ToolHaeryong, operations: []contracts.Operation{chunk, direct, plan}, index: index,
		policies: map[string]Policy{chunk.ID: policy("destructive", "kind", "path"), direct.ID: policy("action", "version_id"), plan.ID: policy("read")}}
	handler := func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"data":{"done":true},"request_id":"fixture"}`)
	}
	upload := func() Input {
		return Input{Request: Request{Tool: domain.ToolHaeryong, Operation: chunk.ID, Confirmed: true, Key: newKey(), Arguments: Arguments{
			Params: map[string]string{"id": "upload"}, Query: map[string]string{"kind": "file", "path": "dir/a.txt"},
		}}, Stream: http.NoBody, ContentLength: new(int64), Header: http.Header{
			"Content-Type": {"application/octet-stream"}, uploadOffset: {"0"}, uploadDigest: {strings.Repeat("a", 64)}, "If-Match": {`"rev"`},
		}}
	}
	local := access(Local, time.Now())
	r, calls := fixtureRouter(t, opts, handler)
	for _, tc := range []struct {
		name   string
		access Access
		edit   func(*Input)
		status int
	}{
		{"D16 remote write", access(Remote, time.Now()), func(*Input) {}, 403},
		{"missing step-up", access(Local, time.Time{}), func(*Input) {}, 403},
		{"missing confirmation", local, func(in *Input) { in.Confirmed = false }, 403},
		{"confirmation cannot bind stream", local, func(in *Input) { in.Operation = direct.ID }, 403},
		{"D16 remote context", access(Remote, time.Now()), func(in *Input) { in.Operation = direct.ID }, 403},
		{"pinned shape", local, func(in *Input) { in.Header.Set("Content-Type", "text/plain") }, 400},
		{"required key", local, func(in *Input) { in.Key = "" }, 400},
		{"no replay", local, func(in *Input) { in.Recover = true }, 400},
		{"no embedded headers", local, func(in *Input) { in.Arguments.Headers = map[string]string{} }, 400},
		{"no embedded body", local, func(in *Input) { in.Arguments.Body = json.RawMessage(`null`) }, 400},
		{"required path", local, func(in *Input) { delete(in.Arguments.Query, "path") }, 400},
		{"required wire precondition", local, func(in *Input) { in.Header.Set("Connection", "if-match") }, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := upload()
			tc.edit(&input)
			_, failure := r.Invoke(t.Context(), tc.access, input)
			if failure == nil || failure.Status != tc.status || calls.Load() != 0 {
				t.Fatalf("failure=%+v tool calls=%d", failure, calls.Load())
			}
		})
	}
	if _, failure := r.Invoke(t.Context(), local, upload()); failure != nil || calls.Load() != 1 {
		t.Fatalf("authorized chunk failure=%+v tool calls=%d", failure, calls.Load())
	}

}

func TestPodwayRemoteInvokeProjectionAndMacOnlyAdmission(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("init worktree fixture: %v: %s", err, out)
	}
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	row, err := anchors.CurrentWorktree(t.Context(), dir)
	if err != nil || row.Ref == "" {
		t.Fatalf("resolve worktree fixture: %v", err)
	}
	binary := filepath.Join(root, "podway")
	script := `#!/bin/sh
if [ "$1" = version ]; then
    [ "$PWD" = / ] || exit 88
    printf '%s\n' '{"command":"version","generated_at":"2026-12-07T13:31:02.190Z","request_id":"c4cbbad4-e135-40fa-93e1-9c8ec5bcb3c4","result":{"build_identity":"sha256:4faa324d9f48e4966c3d5974f258deb7157c27c54a4bdd7c4fbbfe4bf20e34b7","contract_manifest_digest":"` + contracts.PodwayV0219Digest + `","contract_manifest_schema":"podway.contract-manifest/v2","product":"podway","schema":"podway.version-result/v2","source_commit":null,"target":"aarch64-apple-darwin","version":"v0.2.19"},"schema":"podway.output/v4","warnings":[]}'
    exit
fi
printf x >> "$0.calls"
if [ "$3 $4" = "history item" ]; then
    printf '%s\n' '{"schema":"podway.output/v4","generated_at":"now","workspace":{"uuid":"w","latest_workspace_sequence":1},"result":{"schema":"podway.successor-history-item-result/v1","data":"local proof","allowed_actions":["secret"]}}'
else
    printf '%s\n' '{"schema":"podway.output/v4","generated_at":"now","workspace":{"uuid":"w","latest_workspace_sequence":1},"result":{"schema":"podway.observation-result/v8","title":"See /private/project and https://example.invalid/doc","cursor":{"session":"aq%3Apodway%3Aplan-token%3APRIVATE","aq:podway:token:PRIVATE":"secret"},"goal":{"statement":"plain text","criteria":[{"id":"safe","actor":"secret"}]}}}'
fi
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	reg := domain.ToolRegistration{ID: domain.ToolPodway, Enabled: true, Remote: true, WorkspaceIDs: []string{"workspace"},
		Locator: domain.ToolLocator{Kind: domain.LocatorBinary, Path: binary}, Pin: domain.ToolPin{Kind: domain.PinDigest, Value: contracts.PodwayV0219Digest},
		CLI: &domain.ToolCLI{TargetMode: domain.TargetFlag, TargetFlag: "--worktree", HandshakeArgv: []string{"version", "--json", "--identity"}}}
	tool, err := clirunner.New().Register(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	resolves := 0
	router := New(func(_ context.Context, _ domain.ToolID, ws string, _ bool) (Target, error) {
		resolves++
		return Target{CLI: tool, Registration: reg, Workspace: clirunner.Target{WorkspaceID: ws, Root: root, Git: row.Binding, Anchor: row.Binding}}, nil
	})
	item := Input{Request: Request{Tool: reg.ID, Operation: "history item", Workspace: "workspace", CLI: &clirunner.ReadParams{
		SessionID: "session", ItemID: "proof", Attempt: &clirunner.PodwayAttempt{BaseDigest: "sha256:base", Node: "work", AttemptID: "attempt"},
	}}}
	if _, f := router.Invoke(t.Context(), access(Remote, time.Time{}), item); f == nil || f.Status != http.StatusForbidden || resolves != 0 {
		t.Fatalf("Mac-local history item reached remote resolution: %+v, resolves=%d", f, resolves)
	}
	got, f := router.Invoke(t.Context(), access(Local, time.Time{}), item)
	if f != nil || !strings.Contains(string(got.Data), "local proof") || strings.Contains(string(got.Data), "secret") {
		t.Fatalf("local history item: %s, %+v", got.Data, f)
	}
	observe := Input{Request: Request{Tool: reg.ID, Operation: contracts.PodwayObserveID, Workspace: "unattached"}}
	if _, f := router.Invoke(t.Context(), access(Remote, time.Time{}), observe); f == nil || f.Status != http.StatusForbidden {
		t.Fatalf("unregistered Workspace: %+v", f)
	}
	observe.Workspace = "workspace"
	got, f = router.Invoke(t.Context(), access(Remote, time.Time{}), observe)
	raw := string(got.Data)
	if f != nil || !strings.Contains(raw, "See [path redacted] and https://example.invalid/doc") || strings.Contains(raw, "PRIVATE") || strings.Contains(raw, "secret") {
		t.Fatalf("remote observe: %s, %+v", raw, f)
	}
	calls, err := os.ReadFile(binary + ".calls")
	if err != nil || string(calls) != "xx" {
		t.Fatalf("Podway dispatched unauthorized calls: %q, %v", calls, err)
	}
}

func TestSorageForbiddenOperationDeniedBeforeResolve(t *testing.T) {
	resolves := 0
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolves++
		return Target{}, nil
	})
	for _, op := range []string{
		"",
		"diagnostics.get",
		"session.exchange",
		"handoff.upload",
		"handoff.import_path",
		"handoff.revise.upload",
		"handoff.revise.path",
		"handoff.artifact.reveal",
		"vault.move",
		"token.rotate",
		"project.create",
		"project.bind",
		"unknown.operation",
	} {
		if _, f := r.Invoke(t.Context(), access(Desktop, time.Now()), request(op)); f == nil || f.Status != http.StatusForbidden {
			t.Fatalf("op %q: got failure %+v, want 403 denied", op, f)
		}
	}
	if resolves != 0 {
		t.Fatalf("forbidden Sorage operations invoked resolver %d times, want 0", resolves)
	}
}
