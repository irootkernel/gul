package router

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

func TestHaepariObserverPoliciesAreReads(t *testing.T) {
	policies := HaepariObserverPolicies()
	if len(policies) != len(contracts.HaepariObserverReads)+1 {
		t.Fatalf("policies: %v", policies)
	}
	for id, policy := range policies {
		if policy.RemoteClass != "read" || policy.NativeOperation != id || policy.ValidateBody != nil || len(policy.BodyFields) != 0 {
			t.Errorf("%s: %+v", id, policy)
		}
		if id != "changes.wait" && !slices.Equal(policy.ResponseSchemas, []string{"haepari.envelope/v1"}) {
			t.Errorf("%s schemas: %v", id, policy.ResponseSchemas)
		}
	}
	if len(policies["changes.wait"].QueryFields) != 0 {
		t.Fatal("changes.wait query fields")
	}
}

func TestHaepariArgumentTable(t *testing.T) {
	q := func(pairs ...string) map[string]string {
		out := map[string]string{}
		for i := 0; i < len(pairs); i += 2 {
			out[pairs[i]] = pairs[i+1]
		}
		return out
	}
	id := map[string]string{"id": "job-1"}
	for _, tc := range []struct {
		op   string
		args Arguments
		ok   bool
	}{
		{"resources.list", Arguments{}, true},
		{"resources.list", Arguments{Query: q("limit", "100", "cursor", "token")}, true},
		{"resources.list", Arguments{Query: q("limit", "101")}, false},
		{"resources.list", Arguments{Query: q("limit", "0")}, false},
		{"resources.list", Arguments{Query: q("limit", "01")}, false},
		{"resources.list", Arguments{Query: q("cursor", "")}, false},
		{"resources.list", Arguments{Query: q("resource", "r")}, false},
		{"resources.list", Arguments{Params: id}, false},
		{"jobs.list", Arguments{Query: q("resource", "e26-local", "state", "queued", "limit", "5")}, true},
		{"jobs.list", Arguments{Query: q("resource", "e26-local", "active", "1", "attribution", "1", "limit", "5")}, true},
		{"jobs.list", Arguments{Query: q("active", "1", "state", "")}, true},
		{"jobs.list", Arguments{Query: q("state", "")}, true},
		{"jobs.list", Arguments{Query: q("state", "queued", "active", "1")}, false},
		{"jobs.list", Arguments{Query: q("state", "Queued")}, false},
		{"jobs.list", Arguments{Query: q("active", "true")}, false},
		{"jobs.list", Arguments{Query: q("attribution", "true")}, false},
		{"jobs.list", Arguments{Query: q("resource", "../x")}, false},
		{"locks.list", Arguments{Query: q("lock", "e26-lock", "active", "1", "attribution", "1")}, true},
		{"locks.list", Arguments{Query: q("state", "granted")}, false},
		{"locks.list", Arguments{Query: q("state", "released")}, false},
		{"locks.list", Arguments{Query: q("active", "true")}, false},
		{"locks.list", Arguments{Query: q("attribution", "0")}, false},
		{"events", Arguments{Params: id, Query: q("after", "0", "limit", "1000")}, true},
		{"events", Arguments{Params: id, Query: q("after", "-1")}, false},
		{"events", Arguments{Params: id, Query: q("after", "+1")}, false},
		{"events", Arguments{Params: id, Query: q("limit", "1001")}, false},
		{"events", Arguments{Params: id, Query: q("follow", "1")}, false},
		{"events", Arguments{}, false},
		{"events", Arguments{Params: map[string]string{"id": "a/b"}}, false},
		{"inspect", Arguments{Params: id}, true},
		{"inspect", Arguments{Params: id, Query: q("attribution", "1")}, true},
		{"inspect", Arguments{Params: id, Query: q("attribution", "0")}, false},
		{"inspect", Arguments{Params: id, Query: q("after", "1")}, false},
		{"resource.inspect", Arguments{Params: map[string]string{"id": "e26-local"}}, true},
		{"resource.inspect", Arguments{Params: map[string]string{"name": "e26-local"}}, false},
		{"inspect", Arguments{Params: id, Headers: map[string]string{"X-Haepari-Lock-Grant": "g"}}, false},
		{"inspect", Arguments{Params: id, Body: json.RawMessage(`{}`)}, false},
		{"changes.wait", Arguments{}, false},
		{"logs", Arguments{Params: id}, false},
	} {
		if got := haepariArguments(tc.op, tc.args); got != tc.ok {
			t.Errorf("%s %+v: %v", tc.op, tc.args, got)
		}
	}
}

func haepariInvocation(r *Router, ingress Ingress, installation string) invocation {
	return invocation{router: r, access: Access{Ingress: ingress},
		target: Target{Registration: domain.ToolRegistration{ID: domain.ToolHaepari,
			Pin: domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: installation}}}}
}

func TestHaepariPageTokensBindScope(t *testing.T) {
	r := New(nil)
	identity := Identity{SubjectID: "subject", PrincipalRef: testPrincipal}
	c := haepariInvocation(r, Local, "install-a")
	wire := serviceclient.Request{Query: url.Values{"limit": {"1"}}}
	binding := c.haepariPageBinding("jobs.list", wire, identity)
	page, failure := c.issueHaepariPage("jobs.list", json.RawMessage(`{"jobs":[],"more":true,"next_cursor":"native-1"}`), binding)
	if failure != nil || page == nil || strings.Contains(string(page.NextCursor), "native") {
		t.Fatalf("page=%+v failure=%+v", page, failure)
	}
	var token string
	_ = json.Unmarshal(page.NextCursor, &token)
	resolve := func(c invocation, op string, query url.Values, id Identity) *Failure {
		query = cloneValues(query)
		query.Set("cursor", token)
		wire := serviceclient.Request{Query: query}
		failure := c.resolveHaepariCursor(op, wire, c.haepariPageBinding(op, wire, id))
		if failure == nil && wire.Query.Get("cursor") != "native-1" {
			t.Fatalf("native cursor not restored: %v", wire.Query)
		}
		return failure
	}
	if failure := resolve(c, "jobs.list", url.Values{"limit": {"1"}}, identity); failure != nil {
		t.Fatalf("same scope: %+v", failure)
	}
	for name, attempt := range map[string]func() *Failure{
		"principal": func() *Failure {
			return resolve(c, "jobs.list", url.Values{"limit": {"1"}}, Identity{SubjectID: "subject", PrincipalRef: "other"})
		},
		"subject": func() *Failure {
			return resolve(c, "jobs.list", url.Values{"limit": {"1"}}, Identity{SubjectID: "other", PrincipalRef: testPrincipal})
		},
		"ingress": func() *Failure {
			return resolve(haepariInvocation(r, Remote, "install-a"), "jobs.list", url.Values{"limit": {"1"}}, identity)
		},
		"installation": func() *Failure {
			return resolve(haepariInvocation(r, Local, "install-b"), "jobs.list", url.Values{"limit": {"1"}}, identity)
		},
		"operation": func() *Failure { return resolve(c, "locks.list", url.Values{"limit": {"1"}}, identity) },
		"query":     func() *Failure { return resolve(c, "jobs.list", url.Values{"limit": {"2"}}, identity) },
	} {
		if failure := attempt(); failure == nil || failure.Status != http.StatusBadRequest || failure.Error.Class != contracts.ActionRefresh {
			t.Errorf("%s reuse: %+v", name, failure)
		}
	}
	// Expired tokens refresh.
	scope := domain.PageScope{PageBinding: binding, SnapshotID: "install-a"}
	past := time.Now().Add(-time.Hour)
	expired, _ := r.haepariPages.Issue(scope, domain.PagePosition{ProviderCursor: "old"}, past, past.Add(time.Minute))
	wire = serviceclient.Request{Query: url.Values{"limit": {"1"}, "cursor": {expired}}}
	if failure := c.resolveHaepariCursor("jobs.list", wire, binding); failure == nil || failure.Error.Class != contracts.ActionRefresh {
		t.Fatalf("expired: %+v", failure)
	}
	// events keeps its integer cursor and is never wrapped.
	if page, failure := c.issueHaepariPage("events", json.RawMessage(`{"more":true,"next_cursor":7}`), binding); page != nil || failure != nil {
		t.Fatalf("events page: %+v %+v", page, failure)
	}
	for _, native := range []string{`{"more":true,"next_cursor":""}`, `{"more":true}`, `{"more":true,"next_cursor":7}`, `{"more":true,"next_cursor":null}`} {
		if _, failure := c.issueHaepariPage("locks.list", json.RawMessage(native), binding); failure == nil || failure.Error.Class != contracts.ActionIncompatible {
			t.Errorf("%s: %+v", native, failure)
		}
	}
	if page, failure := c.issueHaepariPage("locks.list", json.RawMessage(`{"requests":[]}`), binding); page != nil || failure != nil {
		t.Fatalf("last page: %+v %+v", page, failure)
	}
}

func cloneValues(values url.Values) url.Values {
	out := make(url.Values, len(values))
	for k, v := range values {
		out[k] = slices.Clone(v)
	}
	return out
}

func TestHaepariPageStoreCapacityIsIndependent(t *testing.T) {
	identity := Identity{SubjectID: "subject", PrincipalRef: testPrincipal}
	now := time.Now()
	fill := func(store *domain.PageTokens, query domain.QueryKind) {
		scope := domain.PageScope{PageBinding: domain.PageBinding{SourceIdentity: "fill", AccountID: "a", SessionID: "s",
			Query: query, ProjectionVersion: 1}, SnapshotID: "fill"}
		for i := range domain.MaximumLivePageTokens {
			if _, err := store.Issue(scope, domain.PagePosition{ProviderCursor: fmt.Sprint(i)}, now, now.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	archive := domain.PageScope{PageBinding: domain.PageBinding{SourceIdentity: "archive", AccountID: "a", SessionID: "s",
		Query: domain.PodwayArchiveQuery, ProjectionVersion: 3}, SnapshotID: "rev"}
	more := json.RawMessage(`{"more":true,"next_cursor":"native"}`)

	r := New(nil)
	fill(r.haepariPages, domain.HaepariObserverQuery)
	c := haepariInvocation(r, Local, "install-a")
	// E26-FB-007: when the live Haepari page store is full, the page still
	// succeeds with more:true and omitted next_cursor (page == nil).
	if page, failure := c.issueHaepariPage("resources.list", more, c.haepariPageBinding("resources.list", serviceclient.Request{}, identity)); failure != nil || page != nil {
		t.Fatalf("full Haepari store: page=%+v failure=%+v", page, failure)
	}
	if _, err := r.archivePages.Issue(archive, domain.PagePosition{ProviderCursor: "p"}, now, now.Add(time.Minute)); err != nil {
		t.Fatalf("Podway archive store affected: %v", err)
	}

	r = New(nil)
	fill(r.archivePages, domain.PodwayArchiveQuery)
	if _, err := r.archivePages.Issue(archive, domain.PagePosition{ProviderCursor: "p"}, now, now.Add(time.Minute)); err == nil {
		t.Fatal("archive store not full")
	}
	c = haepariInvocation(r, Local, "install-a")
	if page, failure := c.issueHaepariPage("resources.list", more, c.haepariPageBinding("resources.list", serviceclient.Request{}, identity)); failure != nil || page == nil {
		t.Fatalf("Haepari store affected: %+v", failure)
	}
}

func TestHaepariRouteRejectsWorkspaceScope(t *testing.T) {
	var resolved bool
	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		resolved = true
		return Target{}, nil
	})
	for _, request := range []Request{
		{Tool: domain.ToolHaepari, Operation: "jobs.list", Workspace: "workspace"},
		{Tool: domain.ToolHaepari, Operation: "jobs.list", WorktreeRef: "aq:git:worktree:" + strings.Repeat("a", 64)},
	} {
		_, failure := r.Invoke(t.Context(), access(Local, time.Time{}), Input{Request: request})
		if failure == nil || failure.Status != http.StatusBadRequest {
			t.Fatalf("%+v: %+v", request, failure)
		}
	}
	if resolved {
		t.Fatal("Haepari resolved with a Workspace scope")
	}
}

func TestHaepariCapabilityGatingStripsWithoutObserverReads(t *testing.T) {
	r := New(nil)
	c := haepariInvocation(r, Local, "install-a")
	// Without a Service declaring observer-reads/v1, both active and attribution
	// are stripped before page-token binding.
	for _, op := range []string{"jobs.list", "locks.list", "inspect"} {
		wire := serviceclient.Request{Query: url.Values{"active": {"1"}, "attribution": {"1"}, "limit": {"10"}}}
		c.gateHaepariObserverReads(op, &wire)
		if wire.Query.Has("active") || wire.Query.Has("attribution") || wire.Query.Get("limit") != "10" {
			t.Fatalf("%s without capability: %v", op, wire.Query)
		}
	}
}

func TestHaepariInvokeReturnsPageWhenTokenStoreFull(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gul-hpr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	_ = os.Chmod(dir, 0o700)
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	peerCheck := "path-permissions"
	if runtime.GOOS == "darwin" {
		peerCheck = "uid"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/aquarium/v1/describe", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"schema": "aquarium.describe/v1", "tool": "haepari", "tool_version": "0.1.2",
			"instance_id": "install-a", "peer_check": peerCheck, "protocol_version": 1,
			"manifest": "/aquarium/v1/operations",
			"api": []map[string]string{{"base": "/v1", "contract": "json-schema-2020-12",
				"digest": contracts.HaepariObserverContractPin, "envelope": "haepari.envelope/v1"}},
			"events":           []contracts.EventSource{contracts.HaepariChangesEvent, contracts.HaepariJobEventsEvent},
			"required_headers": []string{"X-Haepari-Protocol-Min", "X-Haepari-Protocol-Max", "X-Haepari-Protocol"},
			"capabilities":     []string{"managed-execution/v1", "observer-reads/v1", "controller-observation/v1", "observer-profile/v1"},
			"content_origins":  []string{},
		})
	})
	mux.HandleFunc("/aquarium/v1/operations", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(contracts.HaepariObserverManifestBytes())
	})
	mux.HandleFunc("/v1/resources", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"resources.list","ok":true,"data":{"resources":[{"resource_id":"r1","kind":"local","availability":"available"}],"more":true,"next_cursor":"native-cursor-1"}}`))
	})
	var jobsQueries []url.Values
	mux.HandleFunc("/v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		jobsQueries = append(jobsQueries, r.URL.Query())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"schema":"haepari.envelope/v1","operation":"jobs.list","ok":true,"data":{"jobs":[],"more":false}}`))
	})
	ln, err := net.Listen("unix", filepath.Join(root, "control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	toolReg := domain.ToolRegistration{
		ID: domain.ToolHaepari, Enabled: true, Remote: true,
		Locator: domain.ToolLocator{Kind: domain.LocatorRoot, Path: root},
		Pin:     domain.ToolPin{Kind: domain.PinProtocolRange, Min: "1", InstallationID: "install-a"},
	}
	reg, err := serviceclient.HaepariObserverRegistration(toolReg)
	if err != nil {
		t.Fatal(err)
	}
	client, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)

	r := New(func(context.Context, domain.ToolID, string, bool) (Target, error) {
		return Target{Registration: toolReg, Service: client, Policies: HaepariObserverPolicies()}, nil
	})
	now := time.Now()
	scope := domain.PageScope{PageBinding: domain.PageBinding{
		SourceIdentity: "fill", AccountID: "a", SessionID: "s", Query: domain.HaepariObserverQuery, ProjectionVersion: 1,
	}, SnapshotID: "fill"}
	for i := range domain.MaximumLivePageTokens {
		if _, err := r.haepariPages.Issue(scope, domain.PagePosition{ProviderCursor: fmt.Sprint(i)}, now, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	res, failure := r.Invoke(t.Context(), access(Remote, time.Time{}), Input{
		Request: Request{Tool: domain.ToolHaepari, Operation: "resources.list", Arguments: Arguments{Query: map[string]string{"limit": "1"}}},
	})
	if failure != nil || res.Page != nil {
		t.Fatalf("saturated Invoke: page=%+v failure=%+v", res.Page, failure)
	}
	if !strings.Contains(string(res.Data), `"more":true`) || !strings.Contains(string(res.Data), `"resource_id":"r1"`) ||
		strings.Contains(string(res.Data), "native-cursor") {
		t.Fatalf("saturated Invoke data = %s", res.Data)
	}
	// Empty jobs.list state="" is normalized to omitted state before validation,
	// page-token binding, and upstream dispatch.
	if _, failure := r.Invoke(t.Context(), access(Remote, time.Time{}), Input{
		Request: Request{Tool: domain.ToolHaepari, Operation: "jobs.list", Arguments: Arguments{Query: map[string]string{"active": "1", "state": ""}}},
	}); failure != nil {
		t.Fatalf("jobs.list?active=1&state= failed: %+v", failure)
	}
	if len(jobsQueries) != 1 || jobsQueries[0].Has("state") || jobsQueries[0].Get("active") != "1" || jobsQueries[0].Get("attribution") != "1" {
		t.Fatalf("normalized jobs.list query = %v", jobsQueries)
	}
}
