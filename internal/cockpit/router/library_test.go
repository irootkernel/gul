package router

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestReaderPageAcceptsCanonicalK2Selection(t *testing.T) {
	const version = "10000000-0000-0000-0000-000000000002"
	const document = "10000000-0000-0000-0000-000000000001"
	const requested, canonical = "cafe\u0301.html", "nested/café.html"
	reg := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		data := map[string]any{"version_id": version, "document_id": document}
		switch req.URL.Path {
		case "/api/v1/versions/" + version:
		case "/api/v1/versions/" + version + "/render-bootstrap":
			switch page := req.URL.Query().Get("page_path"); page {
			case requested:
				data["selected_page"] = canonical
			case "unsafe.html":
				data["selected_page"] = "../host.html"
			case "absent.html":
				data["selected_page"] = nil
			case "wrong-version.html":
				data["selected_page"], data["version_id"] = canonical, document
			default:
				t.Errorf("unexpected page query %q", page)
			}
		default:
			t.Errorf("unexpected K2 read %s", req.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "fixture", "data": data})
	})
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	a := access(Remote, time.Time{})
	identity, failure := a.identity(t.Context())
	if failure != nil {
		t.Fatal(failure)
	}
	c := invocation{access: a, target: Target{Registration: reg.Tool, Service: client}}
	if selected, failure := c.readerPage(t.Context(), identity, version, document, requested); failure != nil || selected != canonical {
		t.Fatalf("canonical selection=%q failure=%+v", selected, failure)
	}
	for _, page := range []string{"unsafe.html", "absent.html", "wrong-version.html"} {
		if selected, failure := c.readerPage(t.Context(), identity, version, document, page); failure == nil || selected != "" {
			t.Fatalf("accepted invalid selection %q for %q: %+v", selected, page, failure)
		}
	}
}

func TestRenderPositionIntentKeepsRecentKeysInFIFOOrder(t *testing.T) {
	var binding renderBinding
	intent := func(i int) PagePositionRequest {
		return PagePositionRequest{Key: fmt.Sprintf("10000000-0000-0000-0000-%012x", i), Query: "q=one"}
	}
	const total = 2100
	for i := range total {
		if !binding.acceptPositionIntent(intent(i)) || len(binding.positions) != min(i+1, 64) {
			t.Fatalf("save %d failed or exceeded capacity: %d", i, len(binding.positions))
		}
	}
	oldest := intent(total - 64)
	if !binding.acceptPositionIntent(oldest) {
		t.Fatal("exact retry was rejected")
	}
	oldest.Query = "q=changed"
	if binding.acceptPositionIntent(oldest) {
		t.Fatal("a recent key was rebound to different intent")
	}
	if !binding.acceptPositionIntent(intent(total)) || !binding.acceptPositionIntent(oldest) {
		t.Fatal("an exact retry refreshed the oldest key's FIFO position")
	}
	if len(binding.positions) != 64 {
		t.Fatalf("unexpected retained position count %d", len(binding.positions))
	}
}

func TestLibraryRenderRenewalRequiresNativeEnvelopeAndActiveTuple(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"actual renewal", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\"},\"request_id\":\"one\"}", true},
		{"optional expiry", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\",\"lease_expires_at\":\"2026-12-03T00:00:20Z\"},\"request_id\":\"one\"}", true},
		{"elapsed expiry", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\",\"lease_expires_at\":\"2026-12-03T00:00:00Z\"},\"request_id\":\"one\"}", false},
		{"bare", "{\"session_id\":\"session-one\",\"state\":\"active\",\"request_id\":\"one\"}", false},
		{"other session", "{\"data\":{\"session_id\":\"other\",\"state\":\"active\"},\"request_id\":\"one\"}", false},
		{"closed", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"closed\"},\"request_id\":\"one\"}", false},
		{"no request id", "{\"data\":{\"session_id\":\"session-one\",\"state\":\"active\"}}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &serviceclient.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body)), ContentType: []string{"application/json"}}
			if _, ok := decodeRenderRenewal(resp, "session-one", now); ok != tc.want {
				t.Fatalf("renewal accepted=%t, want %t", ok, tc.want)
			}
		})
	}
}

func TestHaeryongLibraryCredentialRejectionIsUnavailable(t *testing.T) {
	for _, id := range []string{"library-projects", "library-file"} {
		t.Run(id, func(t *testing.T) {
			read, _ := serviceclient.HaeryongLibraryReadByID(id)
			call := invocation{target: Target{Registration: domain.ToolRegistration{ID: domain.ToolHaeryong}, Service: new(serviceclient.Client)}}
			if read.File {
				call.purpose = download
			}
			resp := &serviceclient.Response{StatusCode: http.StatusUnauthorized,
				Header: http.Header{"Www-Authenticate": {"Bearer"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"UNAUTHORIZED"}}`))}
			_, native, failure := call.consume(resp, read.Operation(), HaeryongLibraryPolicies()[id], contracts.ReadRegistration{}, serviceclient.Request{})
			if failure == nil || failure.Status != http.StatusServiceUnavailable || failure.Error.Code != "unavailable" ||
				failure.Error.Class != contracts.ActionUnavailable || len(failure.Header) != 0 || native != nil {
				t.Fatalf("upstream credential rejection escaped the Library boundary: %+v", failure)
			}
		})
	}
}

func TestHaeryongLibraryProjectionFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		request    Request
		path, body string
		status     int
		code       string
		class      contracts.ActionClass
		observed   int
	}{
		{
			request: Request{Operation: "library-projects"}, path: "/api/v1/projects",
			body:   `{"data":{"items":[{"name":"missing project ID"}],"next_cursor":null},"request_id":"fixture-request"}`,
			status: http.StatusConflict, code: "incompatible", class: contracts.ActionIncompatible, observed: 1,
		},
		{
			request: Request{Operation: "library-file", Arguments: Arguments{
				Params: map[string]string{"id": "fixture-version"}, Query: map[string]string{"path": "notes"},
			}}, path: "/api/v1/versions/fixture-version/file",
			body:   `{"data":{"path":"../escape","kind":"directory"},"request_id":"fixture-request"}`,
			status: http.StatusBadGateway, code: "invalid_tool_response", class: contracts.ActionOperatorRepair,
		},
	} {
		t.Run(tc.request.Operation, func(t *testing.T) {
			binding := haeryongRouterFixture(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/capabilities":
					_, _ = io.WriteString(w, `{"data":{"api_version":"1.0","library_id":"fixture-library","features":{"streamed_files":true}}}`)
				case tc.path:
					_, _ = io.WriteString(w, tc.body)
				default:
					t.Errorf("unexpected Library request: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			client, err := serviceclient.Connect(t.Context(), binding)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.CloseIdleConnections)
			observed := 0
			r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
				return Target{Registration: binding.Tool, Service: client, Policies: HaeryongLibraryPolicies(),
					ObserveIncompatible: func() { observed++ }}, nil
			})
			input := Input{Request: tc.request}
			input.Tool = domain.ToolHaeryong
			call := r.Invoke
			if input.Operation == "library-file" {
				call = r.Download
			}
			result, failure := call(t.Context(), access(Remote, time.Time{}), input)
			if failure == nil || failure.Status != tc.status || failure.Error.Code != tc.code || failure.Error.Class != tc.class ||
				failure.contractMismatch != (tc.observed > 0) || observed != tc.observed || result.Data != nil || result.Download != nil {
				t.Fatalf("malformed Library DTO: result=%+v failure=%+v observed=%d", result, failure, observed)
			}
		})
	}
}

func haeryongRouterFixture(t *testing.T, handler http.HandlerFunc, extraCapabilities ...string) serviceclient.Registration {
	t.Helper()
	return haeryongRouterFixtureWithCapabilities(t, handler, append([]string{"features.streamed_files", "features.ai",
		"features.renderer", "features.annotations", "features.review", "features.drafts"}, extraCapabilities...))
}

func haeryongRouterFixtureWithCapabilities(t *testing.T, handler http.HandlerFunc, capabilities []string) serviceclient.Registration {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "gul-e21-router-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	reg := domain.ToolRegistration{ID: domain.ToolHaeryong, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root, Profile: "fixture"},
		Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: contracts.HaeryongSchemaPin}}
	binding, err := serviceclient.HaeryongK2Registration(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Dir(binding.Endpoint.SocketPath), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", binding.Endpoint.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pin := binding.APIPin
		switch r.URL.Path {
		case "/aquarium/v1/describe":
			_ = json.NewEncoder(w).Encode(contracts.Describe{Schema: "aquarium.describe/v1", Tool: reg.ID, ToolVersion: "1", InstanceID: "fixture",
				Manifest: contracts.HaeryongManifestPath, Events: []contracts.EventSource{serviceclient.HaeryongLibraryEvents},
				Capabilities:   capabilities,
				ContentOrigins: []string{"http://127.0.0.1:28426"},
				OriginBindings: json.RawMessage(`{"local":["http://127.0.0.1:28426"],"remote":[],"upstream":[]}`),
				API:            []contracts.API{{Base: pin.Base, Contract: pin.ContractKind, Envelope: pin.Envelope, Digest: pin.ContractDigest}},
			})
		case contracts.HaeryongManifestPath:
			_, _ = w.Write(contracts.HaeryongManifestBytes())
		default:
			handler(w, r)
		}
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return binding
}

func TestHaeryongK2ContextReceiptAndProof(t *testing.T) {
	var calls atomic.Int32
	var proofStatus atomic.Int32
	var explicitRenewal atomic.Bool
	nativeExpiry := time.Now().Add(15 * time.Minute).UTC()
	proofStatus.Store(http.StatusNotModified)
	const tag = `"sha256-44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"`
	const digest = "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a"
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		if req.Header.Get(serviceclient.PrincipalRefHeader) != testPrincipal {
			t.Error("unexpected principal")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/versions/version/render-sessions/session/renew":
			data := renderRenewal{Session: "session", State: "active"}
			if explicitRenewal.Load() {
				data.LeaseExpires = &nativeExpiry
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"request_id": "fixture", "data": data})
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/contexts":
			if req.URL.Query().Get("page_path") != "page.html" || req.Header.Get("Content-Type") != "application/json" {
				t.Error("incorrect context staging binding")
			}
			_, _ = io.Copy(io.Discard, req.Body)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"request_id":"fixture","data":{"context_ref":"ref-one","bytes_sha256":"`+digest+`"}}`)
		case req.Method == http.MethodGet && req.URL.Path == "/api/v1/contexts/ref-one":
			raw, decodeErr := base64.RawURLEncoding.DecodeString(req.Header.Get(contextBinding))
			var page ContextPage
			if req.Header.Get("If-None-Match") != tag || decodeErr != nil || json.Unmarshal(raw, &page) != nil ||
				page != (ContextPage{Version: "version", Page: "page.html", Instance: "render-instance"}) {
				t.Error("invalid generated proof headers")
			}
			w.Header().Set("ETag", tag)
			w.Header().Set(contextVerified, "fresh")
			status := int(proofStatus.Load())
			w.WriteHeader(status)
			if status == http.StatusPreconditionFailed {
				_, _ = io.WriteString(w, `{"request_id":"fixture","data":null,"error":{"code":"PRECONDITION_FAILED","retryable":false,"message":"precondition failed","details":{}}}`)
			} else if status == http.StatusOK {
				_, _ = io.WriteString(w, "PRIVATE_CONTEXT_BODY")
			}
		default:
			t.Error("unexpected upstream operation")
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	resolves := 0
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolves++
		return Target{Registration: binding.Tool, Service: client,
			OwnsPrincipal: func(_ context.Context, handle string) (bool, error) { return handle == "version/session", nil }}, nil
	})
	local := access(DesktopLibrary, time.Time{})
	local.LibraryOrigin, local.ShellOrigin = "http://127.0.0.1:17425", "http://127.0.0.1:17425"
	in := LibraryContextRequest{RenderRequest: RenderRequest{Version: "version", Session: "session"},
		Document: "doc", Page: "page.html", Instance: "render-instance", Digest: digest}
	key := contextRenderKey(client, Identity{PrincipalRef: testPrincipal}, in.Version, in.Session)
	r.renderLeases[key] = time.Now().Add(time.Minute)
	policy, err := client.LibraryPolicy(local.ShellOrigin, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.renderBindings = map[renderContextKey]*renderBinding{key: {
		shell: local.ShellOrigin, ingress: local.Ingress, upstream: policy.Upstream, policy: policy.Key,
	}}
	upload := func() ContextUpload {
		return ContextUpload{Body: io.NopCloser(strings.NewReader("{}")), ContentLength: new(int64(2))}
	}
	if got, status, failure := r.LibraryContext(t.Context(), local, in, upload()); got == nil || status != 201 || failure != nil {
		t.Fatalf("staging: %v %d %+v", got, status, failure)
	}
	in.Ref = "ref-one"
	other := local
	other.Current = func(context.Context) (Identity, error) {
		return Identity{PrincipalRef: "gul-session:another_principal"}, nil
	}
	for _, ingress := range []Access{other, access(Remote, time.Time{})} {
		if _, _, failure := r.LibraryContext(t.Context(), ingress, in, ContextUpload{}); failure == nil || failure.Status != 403 {
			t.Fatalf("ref reused across principal or ingress: %+v", failure)
		}
	}
	if calls.Load() != 1 || resolves != 1 {
		t.Fatalf("rejected proofs contacted upstream: calls=%d resolves=%d", calls.Load(), resolves)
	}
	for _, upstream := range []int{304, 412, 200} {
		proofStatus.Store(int32(upstream))
		got, code, failure := r.LibraryContext(t.Context(), local, in, ContextUpload{})
		if got != nil || upstream == 200 && (failure == nil || failure.Status != 502) ||
			upstream != 200 && (failure != nil || code != upstream) {
			t.Fatalf("proof from HTTP %d: %v %d %+v", upstream, got, code, failure)
		}
	}
	r.renderLeases[key] = time.Now()
	before := calls.Load()
	if _, _, failure := r.LibraryContext(t.Context(), local, in, ContextUpload{}); failure == nil || failure.Status != 403 {
		t.Fatalf("proof after expiry: %+v", failure)
	}
	in.Ref = ""
	if _, _, failure := r.LibraryContext(t.Context(), local, in, upload()); failure == nil || failure.Status != 403 {
		t.Fatalf("staging after expiry: %+v", failure)
	}
	if calls.Load() != before {
		t.Fatalf("expired render contacted producer: before=%d after=%d", before, calls.Load())
	}

	if _, failure := r.Render(t.Context(), local, in.RenderRequest, serviceclient.RenderRenewPath, nil); failure == nil {
		t.Fatal("expired lease was renewed")
	}
	// An active lease may be renewed even when K2 omits the expiry.
	r.renderLeases[key] = time.Now().Add(time.Minute)
	beforeRenew := time.Now()
	if _, failure := r.Render(t.Context(), local, in.RenderRequest, serviceclient.RenderRenewPath, nil); failure != nil {
		t.Fatalf("renew without expiry: %+v", failure)
	}
	expires := r.renderLeases[key]
	if expires.Before(beforeRenew.Add(serviceclient.LostOpenLease)) || expires.After(time.Now().Add(serviceclient.LostOpenLease)) {
		t.Fatalf("renewed expiry = %v, want 30 minutes from Renew", expires)
	}
	proofStatus.Store(http.StatusNotModified)
	in.Ref = "ref-one"
	if _, status, failure := r.LibraryContext(t.Context(), local, in, ContextUpload{}); failure != nil || status != http.StatusNotModified {
		t.Fatalf("proof after renewal: %d %+v", status, failure)
	}
	in.Ref = ""
	if got, status, failure := r.LibraryContext(t.Context(), local, in, upload()); failure != nil || status != http.StatusCreated || got == nil {
		t.Fatalf("staging after renewal: %v %d %+v", got, status, failure)
	}
	explicitRenewal.Store(true)
	if _, failure := r.Render(t.Context(), local, in.RenderRequest, serviceclient.RenderRenewPath, nil); failure != nil {
		t.Fatalf("renew with expiry: %+v", failure)
	}
	if expires := r.renderLeases[key]; !expires.Equal(nativeExpiry) {
		t.Fatalf("renewed expiry = %v, want native expiry %v", expires, nativeExpiry)
	}
}

func TestHaeryongK2RemoteAILivePolicy(t *testing.T) {
	var calls atomic.Int32
	var absentCalls atomic.Int32
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"data":{"state":"accepted"},"request_id":"fixture"}`)
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	absent := haeryongRouterFixtureWithCapabilities(t, func(w http.ResponseWriter, _ *http.Request) {
		absentCalls.Add(1)
		http.Error(w, "unexpected provider dispatch", http.StatusInternalServerError)
	}, []string{"features.streamed_files"})
	absentClient, err := serviceclient.Connect(t.Context(), absent)
	if err != nil {
		t.Fatal(err)
	}
	defer absentClient.CloseIdleConnections()
	policies := HaeryongLibraryPolicies()
	remote := access(Remote, time.Time{})
	enabled := false
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: binding.Tool, Service: client, Policies: policies,
			RemoteAIEnabled: func() bool { return enabled }}, nil
	})
	withoutAI := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: absent.Tool, Service: absentClient, Policies: policies,
			RemoteAIEnabled: func() bool { return true }}, nil
	})
	for _, id := range []string{"post-generations", "post-jobs-id-resume", "post-scans", "post-versions-id-questions"} {
		t.Run(id, func(t *testing.T) {
			op, ok := client.Operation(id)
			if !ok || op.Cost != "provider" || op.Requires != "features.ai" {
				t.Fatal("provider gate drifted")
			}
			input := Input{Request: Request{Tool: binding.Tool.ID, Operation: id, Key: newKey(), Arguments: Arguments{Body: json.RawMessage("{}")}}}
			if strings.Contains(op.Path, "{id}") {
				input.Arguments.Params = map[string]string{"id": "fixture"}
			}
			if len(op.Preconditions) != 0 {
				input.Header = http.Header{"If-Match": {`"fixture"`}}
			}
			enabled = true
			if _, failure := r.Invoke(t.Context(), remote, input); failure == nil || failure.Status != 403 {
				t.Fatalf("production binding exposed AI: %+v", failure)
			}
			policies[id] = Policy{RemoteClass: "action", ResponseSchemas: []string{"haeryong.ai-acceptance/v1"}, RemoteFields: []string{"state"}}
			t.Run("features_ai_absent_toggle_true", func(t *testing.T) {
				if _, failure := withoutAI.Invoke(t.Context(), remote, input); failure == nil || failure.Status != 403 || absentCalls.Load() != 0 {
					t.Fatalf("missing AI capability: dispatches=%d failure=%+v", absentCalls.Load(), failure)
				}
			})
			start := calls.Load()
			for _, flag := range []bool{false, true, false} {
				enabled = flag
				result, failure := r.Invoke(t.Context(), remote, input)
				if flag {
					if failure != nil || string(result.Data) != `{"state":"accepted"}` {
						t.Fatalf("enabled: %+v %+v", result, failure)
					}
				} else if failure == nil || failure.Status != 403 {
					t.Fatalf("disabled: %+v", failure)
				}
			}
			if _, failure := r.Read(t.Context(), remote, input); failure == nil || failure.Status != 403 || calls.Load() != start+1 {
				t.Fatalf("background or disabled traffic: calls=%d failure=%+v", calls.Load()-start, failure)
			}
		})
	}
}

func TestHaeryongK10DraftRetryAndMacOnlyRemoteDenials(t *testing.T) {
	var calls atomic.Int32
	const id = "10000000-0000-0000-0000-000000000001"
	const id2 = "10000000-0000-0000-0000-000000000002"
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"request_id":"k10","data":{"operation_id":%q,"job_id":%q,"draft_id":%q,"intent":"draft","job_url":"/api/v1/jobs/%s"}}`, id, id2, id, id2)
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	absent := haeryongRouterFixtureWithCapabilities(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("missing features.ai dispatched")
	}, []string{"features.drafts", "features.streamed_files"})
	absentClient, err := serviceclient.Connect(t.Context(), absent)
	if err != nil {
		t.Fatal(err)
	}
	defer absentClient.CloseIdleConnections()
	enabled := false
	policies := HaeryongLibraryPolicies()
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: binding.Tool, Service: client, Policies: policies, RemoteAIEnabled: func() bool { return enabled }}, nil
	})
	withoutAI := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: absent.Tool, Service: absentClient, Policies: policies, RemoteAIEnabled: func() bool { return true }}, nil
	})
	remote := access(Remote, time.Time{})
	retryIn := Input{
		Request: Request{Tool: binding.Tool.ID, Operation: "post-drafts-id-retry", Key: newKey(), Arguments: Arguments{
			Params: map[string]string{"id": id},
			Body:   json.RawMessage(`{}`),
		}},
		Header: http.Header{"If-Match": {`"draft-1"`}},
	}
	if _, failure := withoutAI.Invoke(t.Context(), remote, retryIn); failure == nil || failure.Status != 403 {
		t.Fatalf("draft retry allowed without features.ai: %+v", failure)
	}
	enabled = false
	if _, failure := r.Invoke(t.Context(), remote, retryIn); failure == nil || failure.Status != 403 || calls.Load() != 0 {
		t.Fatalf("draft retry allowed with RemoteAIEnabled=false: %+v", failure)
	}
	enabled = true
	res, failure := r.Invoke(t.Context(), remote, retryIn)
	if failure != nil || strings.Contains(string(res.Data), "job_url") || !strings.Contains(string(res.Data), `"draft_id":"`+id+`"`) {
		t.Fatalf("draft retry projection failed: %s %+v", res.Data, failure)
	}
	// Mac-only operations remain denied (403) on Remote Invoke with zero dispatch.
	before := calls.Load()
	for _, macOp := range []string{"patch-drafts-id", "post-uploads", "post-imports", "get-configuration", "get-providers", "delete-session", "delete-sessions-id"} {
		if _, failure := r.Invoke(t.Context(), remote, Input{Request: Request{Tool: binding.Tool.ID, Operation: macOp}}); failure == nil || failure.Status != 403 {
			t.Fatalf("remote Invoke allowed mac-only %s: %+v", macOp, failure)
		}
	}
	if calls.Load() != before {
		t.Fatal("denied remote Invoke dispatched upstream")
	}
}

func TestHaeryongK10DraftAndVersionRenderSessionProxyAuth(t *testing.T) {
	const id = "10000000-0000-0000-0000-000000000001"
	const sessID = "20000000-0000-0000-0000-000000000001"
	tok := strings.Repeat("ab", 32)
	owned := true
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.Method + " " + req.URL.Path {
		case "GET /api/v1/drafts/" + id:
			fmt.Fprintf(w, `{"request_id":"k10","data":{"draft_id":%q,"project_id":%q,"document_id":%q,"base_version_id":null,"state":"ready","revision":1,"etag":"\"draft-1\"","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z","default_page":"index.html"}}`, id, id, id)
		case "POST /api/v1/drafts/" + id + "/render-sessions":
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"request_id":"k10","data":{"draft_id":%q,"session_id":%q,"delivery":"single_port_opaque_sandbox","state":"active","expires_at":%q,"content_base_url":"/rd/%s/","entry_url":"/rd/%s/index.html"}}`,
				id, sessID, time.Now().Add(10*time.Minute).UTC().Format(time.RFC3339Nano), tok, tok)
		case "POST /api/v1/drafts/" + id + "/render-sessions/" + sessID + "/renew":
			fmt.Fprintf(w, `{"request_id":"k10","data":{"session_id":%q,"state":"active","expires_at":%q}}`,
				sessID, time.Now().Add(15*time.Minute).UTC().Format(time.RFC3339Nano))
		case "DELETE /api/v1/drafts/" + id + "/render-sessions/" + sessID:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected render call %s %s", req.Method, req.URL.Path)
			http.NotFound(w, req)
		}
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{
			Registration:   binding.Tool,
			Service:        client,
			Policies:       HaeryongLibraryPolicies(),
			OwnsPrincipal:  func(context.Context, string) (bool, error) { return owned, nil },
			ClosePrincipal: func(context.Context, string, string) error { return nil },
			OpenPrincipal: func(ctx context.Context, opID string, req serviceclient.Request, confirm func(*serviceclient.Response) (string, error), publish func(string) error) error {
				resp, err := client.Do(ctx, opID, req)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				h, err := confirm(resp)
				if err != nil {
					return err
				}
				return publish(h)
			},
		}, nil
	})
	remote := access(Remote, time.Time{})
	policy, err := client.LibraryPolicy(remote.ShellOrigin, nil)
	if err != nil {
		t.Fatal(err)
	}
	openReq := RenderRequest{Draft: id, IfMatch: `"draft-1"`, Document: id, Origins: policy.Key}
	openedAny, failure := r.Render(t.Context(), remote, openReq, serviceclient.DraftRenderOpenPath, nil)
	if failure != nil {
		t.Fatalf("draft render open: %+v", failure)
	}
	opened := openedAny.(RenderSession)
	if opened.Draft != id || opened.ContentBaseURL != "/rd/"+tok+"/" || opened.SessionProof == "" {
		t.Fatalf("unexpected draft render session: %+v", opened)
	}
	if up, ok := r.AuthorizeRenderProxy(t.Context(), remote.ShellOrigin, Remote, "draft", tok, nil); !ok || up != policy.Upstream {
		t.Fatalf("AuthorizeRenderProxy failed: %q %t", up, ok)
	}
	if _, ok := r.AuthorizeRenderProxy(t.Context(), remote.ShellOrigin, Remote, "version", tok, nil); ok {
		t.Fatal("draft token authorized for version /r/ route")
	}
	if _, failure := r.Render(t.Context(), remote, RenderRequest{Draft: id, Session: opened.Session}, serviceclient.DraftRenderRenewPath, nil); failure != nil {
		t.Fatalf("draft render renew: %+v", failure)
	}
	if _, failure := r.Render(t.Context(), remote, RenderRequest{Draft: id, Session: opened.Session}, serviceclient.DraftRenderClosePath, nil); failure != nil {
		t.Fatalf("draft render close: %+v", failure)
	}
	if _, ok := r.AuthorizeRenderProxy(t.Context(), remote.ShellOrigin, Remote, "draft", tok, nil); ok {
		t.Fatal("closed draft token still authorized")
	}
}

func TestVersionRenderNonDefaultPageMissingExpiryAndSameKeyRecovery(t *testing.T) {
	const version = "10000000-0000-0000-0000-000000000002"
	const document = "10000000-0000-0000-0000-000000000001"
	const sessID = "20000000-0000-0000-0000-000000000099"
	const openKey = "30000000-0000-0000-0000-000000000001"
	tok := strings.Repeat("cd", 32)
	key3 := "30000000-0000-0000-0000-000000000003"
	key4 := "30000000-0000-0000-0000-000000000004"
	key5 := "30000000-0000-0000-0000-000000000005"
	key6 := "30000000-0000-0000-0000-000000000006"
	var mode string
	var nilOwnsPrincipal bool
	var closedHandles []string
	var lastOpenKey string
	owned := map[string]bool{}
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.Method + " " + req.URL.Path {
		case "GET /api/v1/versions/" + version:
			fmt.Fprintf(w, `{"request_id":"k10","data":{"version_id":%q,"document_id":%q}}`, version, document)
		case "GET /api/v1/versions/" + version + "/render-bootstrap":
			page := req.URL.Query().Get("page_path")
			fmt.Fprintf(w, `{"request_id":"k10","data":{"version_id":%q,"selected_page":%q}}`, version, page)
		case "POST /api/v1/versions/" + version + "/render-sessions":
			lastOpenKey = req.Header.Get("Idempotency-Key")
			switch mode {
			case "conflict-reconciling", "conflict-completed", "conflict-failed", "conflict-wrong-op", "conflict-wrong-target":
				// K10 409 bodies need not carry operation_id; Gul queries GET /api/v1/operations/{Idempotency-Key}.
				w.WriteHeader(http.StatusConflict)
				fmt.Fprintf(w, `{"request_id":"k10","error":{"code":"OPERATION_RECONCILIATION_REQUIRED","message":"reconciling"}}`)
			case "missing-expiry":
				w.WriteHeader(http.StatusCreated)
				fmt.Fprintf(w, `{"request_id":"k10","data":{"version_id":%q,"session_id":%q,"delivery":"single_port_opaque_sandbox","state":"active","content_base_url":"/r/%s/","entry_url":"/r/%s/index.html"}}`,
					version, sessID, tok, tok)
			case "hash-only-replay":
				w.WriteHeader(http.StatusCreated)
				fmt.Fprintf(w, `{"request_id":"k10","data":{"version_id":%q,"session_id":%q,"delivery":"single_port_opaque_sandbox","state":"active","expires_at":%q}}`,
					version, sessID, time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339Nano))
			default:
				w.WriteHeader(http.StatusCreated)
				// Upstream K10 always echoes default entry_url even when non-default page is requested.
				fmt.Fprintf(w, `{"request_id":"k10","data":{"version_id":%q,"session_id":%q,"delivery":"single_port_opaque_sandbox","state":"active","expires_at":%q,"content_base_url":"/r/%s/","entry_url":"/r/%s/index.html"}}`,
					version, sessID, time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339Nano), tok, tok)
			}
		case "GET /api/v1/operations/" + key3:
			if mode == "conflict-failed" {
				fmt.Fprintf(w, `{"request_id":"k10","data":{"operation_id":%q,"state":"failed"}}`, key3)
				return
			}
			fmt.Fprintf(w, `{"request_id":"k10","data":{"operation_id":%q,"state":"reconciling"}}`, key3)
		case "GET /api/v1/operations/" + key4:
			fmt.Fprintf(w, `{"request_id":"k10","data":{"operation_id":%q,"state":"completed","original_status":201,"result_metadata":{"version_id":%q,"session_id":%q,"expires_at":%q}}}`,
				key4, version, sessID, time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339Nano))
		case "GET /api/v1/operations/" + key5:
			// Wrong operation_id must be rejected without registering ownership.
			fmt.Fprintf(w, `{"request_id":"k10","data":{"operation_id":"other-op-id","state":"completed","original_status":201,"result_metadata":{"version_id":%q,"session_id":%q,"expires_at":%q}}}`,
				version, sessID, time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339Nano))
		case "GET /api/v1/operations/" + key6:
			// Draft-only result_metadata for a version open must be rejected without registering ownership.
			fmt.Fprintf(w, `{"request_id":"k10","data":{"operation_id":%q,"state":"completed","original_status":201,"result_metadata":{"draft_id":%q,"session_id":%q,"expires_at":%q}}}`,
				key6, version, sessID, time.Now().Add(30*time.Minute).UTC().Format(time.RFC3339Nano))
		case "POST /api/v1/versions/" + version + "/render-sessions/" + sessID + "/close":
			if mode == "close-410" {
				w.WriteHeader(http.StatusGone)
				fmt.Fprintf(w, `{"request_id":"k10","error":{"code":"session_expired","message":"gone"}}`)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected render call %s %s", req.Method, req.URL.Path)
			http.NotFound(w, req)
		}
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		owns := func(_ context.Context, handle string) (bool, error) { return owned[handle], nil }
		if nilOwnsPrincipal {
			owns = nil
		}
		return Target{
			Registration:  binding.Tool,
			Service:       client,
			Policies:      HaeryongLibraryPolicies(),
			OwnsPrincipal: owns,
			ClosePrincipal: func(_ context.Context, _ string, handle string) error {
				delete(owned, handle)
				closedHandles = append(closedHandles, handle)
				return nil
			},
			OpenPrincipal: func(ctx context.Context, opID string, req serviceclient.Request, confirm func(*serviceclient.Response) (string, error), publish func(string) error) error {
				resp, err := client.Do(ctx, opID, req)
				if err != nil {
					return err
				}
				defer resp.Body.Close()
				h, err := confirm(resp)
				if err != nil {
					return err
				}
				owned[h] = true
				return publish(h)
			},
		}, nil
	})
	remote := access(Remote, time.Time{})
	policy, err := client.LibraryPolicy(remote.ShellOrigin, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Missing expires_at must fail cleanly without nil dereference panic and clean up session.
	mode = "missing-expiry"
	if _, failure := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "nested/guide.html", Origins: policy.Key, Key: openKey}, serviceclient.RenderOpenPath, nil); failure == nil {
		t.Fatal("missing expiry succeeded")
	}
	if len(closedHandles) != 1 {
		t.Fatalf("missing expiry cleanup not run: %v", closedHandles)
	}

	// 2. Same-key hash-only replay recovery populates RecoveredSession and permits exact Close(session_id).
	mode = "hash-only-replay"
	_, failure := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "nested/guide.html", Origins: policy.Key, Key: openKey, Recover: true}, serviceclient.RenderOpenPath, nil)
	if failure == nil || failure.Status != http.StatusConflict || failure.RecoveredSession != sessID || failure.LeaseExpiresAt == "" || lastOpenKey != openKey {
		t.Fatalf("expected recovered 409 for hash-only replay with caller key %s: %+v (lastOpenKey=%q)", openKey, failure, lastOpenKey)
	}
	if _, failure := r.Render(t.Context(), remote, RenderRequest{Version: version, Session: sessID}, serviceclient.RenderClosePath, nil); failure != nil {
		t.Fatalf("close recovered hash-only session failed: %+v", failure)
	}

	// 3. Non-default page overrides upstream default entry_url.
	mode = "non-default"
	key2 := "30000000-0000-0000-0000-000000000002"
	openedAny, failure := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "nested/guide.html", Origins: policy.Key, Key: key2}, serviceclient.RenderOpenPath, nil)
	if failure != nil {
		t.Fatalf("non-default page open failed: %+v", failure)
	}
	opened := openedAny.(RenderSession)
	if opened.EntryURL != "/r/"+tok+"/nested/guide.html" || opened.Page != "nested/guide.html" {
		t.Fatalf("non-default EntryURL wrong: %+v", opened)
	}

	// 4. Local journal recovery hits 409 open_recovered without re-dispatching.
	_, recFail := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "nested/guide.html", Origins: policy.Key, Key: key2, Recover: true}, serviceclient.RenderOpenPath, nil)
	if recFail == nil || recFail.Status != http.StatusConflict || recFail.RecoveredSession != sessID {
		t.Fatalf("local journal recovery failed: %+v", recFail)
	}

	// 5. ResolveRenderLoader & AuthorizeRenderProxy fail closed without OwnsPrincipal or ownership.
	if _, ok := r.ResolveRenderLoader(t.Context(), remote.ShellOrigin, Remote, nil); !ok {
		t.Fatal("ResolveRenderLoader rejected active owned session")
	}
	nilOwnsPrincipal = true
	if _, ok := r.ResolveRenderLoader(t.Context(), remote.ShellOrigin, Remote, nil); ok {
		t.Fatal("ResolveRenderLoader skipped check when OwnsPrincipal == nil")
	}
	if _, ok := r.AuthorizeRenderProxy(t.Context(), remote.ShellOrigin, Remote, "version", tok, nil); ok {
		t.Fatal("AuthorizeRenderProxy skipped check when OwnsPrincipal == nil")
	}
	nilOwnsPrincipal = false
	delete(owned, version+"/"+sessID)
	if _, ok := r.ResolveRenderLoader(t.Context(), remote.ShellOrigin, Remote, nil); ok {
		t.Fatal("ResolveRenderLoader authorized unowned/revoked session")
	}
	owned[version+"/"+sessID] = true

	// 6. Close returning 410 Gone retires cleanly and removes loader authorization.
	mode = "close-410"
	if _, failure := r.Render(t.Context(), remote, RenderRequest{Version: version, Session: sessID}, serviceclient.RenderClosePath, nil); failure != nil {
		t.Fatalf("410 close failed instead of retiring cleanly: %+v", failure)
	}
	if _, ok := r.ResolveRenderLoader(t.Context(), remote.ShellOrigin, Remote, nil); ok {
		t.Fatal("ResolveRenderLoader authorized after close")
	}

	// 7. 409 conflicts reconcile via GET /api/v1/operations/{Idempotency-Key} including K10 result_metadata & Close.
	mode = "conflict-reconciling"
	_, reconFail := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "index.html", Origins: policy.Key, Key: key3}, serviceclient.RenderOpenPath, nil)
	if reconFail == nil || reconFail.Status != http.StatusConflict || reconFail.Error.Code != "OPERATION_RECONCILIATION_REQUIRED" {
		t.Fatalf("409 reconciling outcome failed: %+v", reconFail)
	}
	mode = "conflict-failed"
	_, failedFail := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "index.html", Origins: policy.Key, Key: key3}, serviceclient.RenderOpenPath, nil)
	if failedFail == nil || !failedFail.OpenNotDispatched || !failedFail.OriginalOpenFailed {
		t.Fatalf("409 failed outcome did not mark OriginalOpenFailed: %+v", failedFail)
	}
	mode = "conflict-wrong-op"
	_, wrongOpFail := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "index.html", Origins: policy.Key, Key: key5, Recover: true}, serviceclient.RenderOpenPath, nil)
	if wrongOpFail == nil || wrongOpFail.RecoveredSession != "" {
		t.Fatalf("mismatched operation_id recovered cross-op session: %+v", wrongOpFail)
	}
	mode = "conflict-wrong-target"
	_, wrongTargetFail := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "index.html", Origins: policy.Key, Key: key6, Recover: true}, serviceclient.RenderOpenPath, nil)
	if wrongTargetFail == nil || wrongTargetFail.RecoveredSession != "" {
		t.Fatalf("wrong target kind/id recovered cross-target session: %+v", wrongTargetFail)
	}
	mode = "conflict-completed"
	_, compFail := r.Render(t.Context(), remote, RenderRequest{Version: version, Document: document, Page: "index.html", Origins: policy.Key, Key: key4, Recover: true}, serviceclient.RenderOpenPath, nil)
	if compFail == nil || compFail.Status != http.StatusConflict || compFail.RecoveredSession != sessID || compFail.LeaseExpiresAt == "" {
		t.Fatalf("409 completed result_metadata recovery failed: %+v", compFail)
	}
	mode = ""
	if _, failure := r.Render(t.Context(), remote, RenderRequest{Version: version, Session: sessID}, serviceclient.RenderClosePath, nil); failure != nil {
		t.Fatalf("close after result_metadata recovery failed: %+v", failure)
	}
}

func TestReadBootstrapDraftReadyAndPreparing(t *testing.T) {
	const draftID = "10000000-0000-0000-0000-000000000001"
	const docID = "10000000-0000-0000-0000-000000000002"
	const pubVerID = "10000000-0000-0000-0000-000000000003"
	draftState := "ready"
	draftDocJSON := "null"
	draftPubVerJSON := "null"
	draftFailureJSON := "null"
	var gotFilesQuery string
	binding := haeryongRouterFixture(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/drafts/" + draftID:
			_, _ = io.WriteString(w, `{"request_id":"k10","data":{"draft_id":"`+draftID+`","project_id":"`+docID+`","document_id":`+draftDocJSON+`,"base_version_id":null,"job_id":"`+docID+`","state":"`+draftState+`","intent":"draft","revision":3,"etag":"\"draft-3\"","created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:01:00Z","payload_sha256":null,"metadata_sha256":null,"published_version_id":`+draftPubVerJSON+`,"failure_reason":`+draftFailureJSON+`,"default_page":"guide/intro.html","title":"Draft Title"}}`)
		case "/api/v1/drafts/" + draftID + "/files":
			gotFilesQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"request_id":"k10","data":{"items":[{"path":"guide/intro.html","kind":"file","byte_size":128},{"path":"notes.txt","kind":"file","byte_size":32}],"next_cursor":null}}`)
		default:
			http.NotFound(w, r)
		}
	})
	client, err := serviceclient.Connect(t.Context(), binding)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	localAccess := access(Remote, time.Time{})
	localAccess.ShellOrigin = "https://gul.tail.ts.net"
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: binding.Tool, Service: client, Policies: HaeryongLibraryPolicies()}, nil
	})
	boot, failure := r.ReadBootstrap(t.Context(), localAccess, ReaderRequest{Draft: draftID}, nil)
	if failure != nil {
		t.Fatalf("draft ready ReadBootstrap: %+v", failure)
	}
	if boot.State != "ready" || boot.Page != "guide/intro.html" || boot.Revision != 3 || boot.ETag != `"draft-3"` || len(boot.Files) != 2 || gotFilesQuery != "revision=3" {
		t.Fatalf("unexpected draft bootstrap: %+v query=%q", boot, gotFilesQuery)
	}
	if pinned, pinFail := r.ReadBootstrap(t.Context(), localAccess, ReaderRequest{Draft: draftID, Revision: 3}, nil); pinFail != nil || pinned.Revision != 3 {
		t.Fatalf("matching pinned revision failed: %+v %+v", pinned, pinFail)
	}
	if _, mismatch := r.ReadBootstrap(t.Context(), localAccess, ReaderRequest{Draft: draftID, Revision: 2}, nil); mismatch == nil || mismatch.Status != http.StatusConflict || mismatch.Error.Code != "revision_mismatch" {
		t.Fatalf("expected 409 revision_mismatch for stale pinned revision, got %+v", mismatch)
	}
	draftState = "preparing"
	prep, failure := r.ReadBootstrap(t.Context(), localAccess, ReaderRequest{Draft: draftID}, nil)
	if failure != nil || prep.State != "preparing" || prep.Revision != 3 {
		t.Fatalf("draft preparing ReadBootstrap: %+v %+v", prep, failure)
	}
	draftState = "published"
	draftDocJSON = `"` + docID + `"`
	draftPubVerJSON = `"` + pubVerID + `"`
	draftFailureJSON = `"/Users/SECRET"`
	pubBoot, failure := r.ReadBootstrap(t.Context(), localAccess, ReaderRequest{Draft: draftID}, nil)
	if failure != nil || pubBoot.State != "published" || pubBoot.Document != docID || pubBoot.Revision != 3 {
		t.Fatalf("draft published ReadBootstrap: %+v %+v", pubBoot, failure)
	}
	encoded, err := json.Marshal(pubBoot)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, forbidden := range []string{"published_version_id", pubVerID, "SECRET", "failure_reason", "job_id"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("draft ReadBootstrap leaked sensitive/unprojected %q in %s", forbidden, text)
		}
	}
}
