package host

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/test/acceptance/handoffs"
)

const platformDownload = "/gul.v2.Cockpit/Download"

func sorageRegistrationPB(root string) *pb.ToolRegistration {
	return &pb.ToolRegistration{
		ToolId:  string(domain.ToolSorage),
		Enabled: true,
		Remote:  true,
		Locator: &pb.ToolLocator{Kind: string(domain.LocatorRoot), Path: root},
		Pin:     &pb.ToolIdentityPin{Kind: string(domain.PinDigest), Value: contracts.SorageContractPin},
	}
}

func newSoragePlatform(t *testing.T) (*platformFixture, *handoffs.Fixture) {
	t.Helper()
	fx := handoffs.Start(t, handoffs.Options{})
	fx.ForbidStateTokenRead(t)
	f := platformConfigured(t, config(t), platformSockets(t), "", func(c *Config) {
		c.CockpitServices = nil
	})
	f.desktop.save(t, sorageRegistrationPB(fx.Root))
	return f, fx
}

func assertSorageUpstreamHeaders(t *testing.T, calls []handoffs.Call, wantPaths ...string) {
	t.Helper()
	if len(calls) == 0 {
		t.Fatal("expected at least one recorded Sorage upstream call")
	}
	seen := make(map[string]bool, len(calls))
	for _, c := range calls {
		seen[c.Path] = true
		if auth := c.Headers.Get("Authorization"); auth != "" {
			t.Fatalf("unexpected Authorization header over UDS on %s %s: %q", c.Method, c.Path, auth)
		}
		if actor := c.Headers.Get("Aquarium-Actor"); actor != "user" {
			t.Fatalf("Aquarium-Actor on %s %s = %q, want user (headers=%v)", c.Method, c.Path, actor, c.Headers)
		}
		if via := c.Headers.Get("Aquarium-Actor-Via"); via != "gul" {
			t.Fatalf("Aquarium-Actor-Via on %s %s = %q, want gul (headers=%v)", c.Method, c.Path, via, c.Headers)
		}
		if client := c.Headers.Get("Aquarium-Client"); client == "" {
			t.Fatalf("missing Aquarium-Client on %s %s (headers=%v)", c.Method, c.Path, c.Headers)
		}
	}
	for _, want := range wantPaths {
		if !seen[want] {
			t.Fatalf("expected recorded upstream call for %s; saw %v", want, seen)
		}
	}
}

func sorageClean(t *testing.T, raw []byte) {
	t.Helper()
	for _, canary := range handoffs.Canaries {
		if canary != "" && bytes.Contains(raw, []byte(canary)) {
			t.Fatalf("browser bytes leak canary %q: %s", canary, raw)
		}
	}
}

func (b platformBrowser) invokeNoPace(t *testing.T, in router.Request, status int) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	resp, err := b.post(ctx, t, platformInvoke, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s status=%d want=%d err=%v body=%s", platformInvoke, resp.StatusCode, status, err, body)
	}
	return body
}

func (b platformBrowser) downloadResp(t *testing.T, in router.Request, status int) (*http.Response, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	resp, err := b.post(ctx, t, platformDownload, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatalf("%s status=%d want=%d err=%v body=%s", platformDownload, resp.StatusCode, status, err, body)
	}
	return resp, body
}

func decodeInvokeResult(t *testing.T, raw []byte) router.Result {
	t.Helper()
	var res router.Result
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("decode invoke result: %v: %s", err, raw)
	}
	return res
}

func TestCockpitSorageReadsPaginationAndCanaries(t *testing.T) {
	f, fx := newSoragePlatform(t)
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// Verify reads across all three ingresses (local, desktop, remote) and sweep
	// every single byte for R3-09 canaries.
	readCases := []router.Request{
		{Tool: domain.ToolSorage, Operation: "runtime.identity"},
		{Tool: domain.ToolSorage, Operation: "runtime.changes"},
		{Tool: domain.ToolSorage, Operation: "project.list"},
		{Tool: domain.ToolSorage, Operation: "project.get", Arguments: router.Arguments{Params: map[string]string{"id": "alpha"}}},
		{Tool: domain.ToolSorage, Operation: "handoff.list", Arguments: router.Arguments{Query: map[string]string{"limit": "2"}}},
		{Tool: domain.ToolSorage, Operation: "handoff.get", Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}}},
		{Tool: domain.ToolSorage, Operation: "handoff.artifact", Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}}},
		{Tool: domain.ToolSorage, Operation: "handoff.review_note.get", Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}}},
		{Tool: domain.ToolSorage, Operation: "handoff.review_note.get", Arguments: router.Arguments{Params: map[string]string{"id": "h-002"}}},
		{Tool: domain.ToolSorage, Operation: "handoff.events", Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}}},
		{Tool: domain.ToolSorage, Operation: "memo.list", Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1"}}},
		{Tool: domain.ToolSorage, Operation: "memo.get", Arguments: router.Arguments{Params: map[string]string{"id": "m-001"}}},
	}

	for name, browser := range map[string]platformBrowser{"local": f.local, "desktop": f.desktop, "remote": f.remote} {
		t.Run(name, func(t *testing.T) {
			for _, req := range readCases {
				raw := browser.invokeNoPace(t, req, http.StatusOK)
				sorageClean(t, raw)
			}
		})
	}

	// Verify non-empty projected fields on schema-aligned fixture payloads (F-09)
	// and verify non-list Sorage ops return page == nil (F-04).
	idRes := decodeInvokeResult(t, f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "runtime.identity",
	}, http.StatusOK))
	if idRes.Page != nil {
		t.Fatalf("runtime.identity must have nil Page, got %+v", idRes.Page)
	}

	projGetRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "project.get",
		Arguments: router.Arguments{Params: map[string]string{"id": "alpha"}},
	}, http.StatusOK)
	sorageClean(t, projGetRaw)
	var projGet struct {
		Data struct {
			Project struct {
				ID          string `json:"id"`
				Slug        string `json:"slug"`
				DisplayName string `json:"displayName"`
				Status      string `json:"status"`
				Archived    *bool  `json:"archived"`
			} `json:"project"`
			BindingCount int `json:"bindingCount"`
			Bindings     []struct {
				ID          string `json:"id"`
				BindingKind string `json:"bindingKind"`
			} `json:"bindings"`
		} `json:"data"`
	}
	if err := json.Unmarshal(projGetRaw, &projGet); err != nil ||
		projGet.Data.Project.Slug != "alpha" || projGet.Data.Project.Status != "active" ||
		projGet.Data.Project.Archived == nil || projGet.Data.BindingCount != 1 ||
		len(projGet.Data.Bindings) != 1 || projGet.Data.Bindings[0].BindingKind != "git_repository" {
		t.Fatalf("project.get projected payload mismatch: %s (err=%v)", projGetRaw, err)
	}

	hGetRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.get",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusOK)
	sorageClean(t, hGetRaw)
	if res := decodeInvokeResult(t, hGetRaw); res.Page != nil {
		t.Fatalf("handoff.get must have nil Page, got %+v", res.Page)
	}

	rnRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.review_note.get",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusOK)
	sorageClean(t, rnRaw)
	var rn struct {
		Data struct {
			ID              string `json:"id"`
			Body            string `json:"body"`
			AuthorKind      string `json:"authorKind"`
			AuthorProjectID string `json:"authorProjectId"`
			TargetRevision  int    `json:"targetRevision"`
			UpdatedAt       string `json:"updatedAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rnRaw, &rn); err != nil ||
		rn.Data.ID != "rn-001" || rn.Data.Body == "" || rn.Data.AuthorKind != "project" ||
		rn.Data.AuthorProjectID == "" || rn.Data.TargetRevision != 1 || rn.Data.UpdatedAt == "" {
		t.Fatalf("handoff.review_note.get projected payload mismatch: %s (err=%v)", rnRaw, err)
	}

	evRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.events",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusOK)
	sorageClean(t, evRaw)
	var ev struct {
		Data []struct {
			ID         string `json:"id"`
			EventType  string `json:"eventType"`
			ActorKind  string `json:"actorKind"`
			ActorID    string `json:"actorId"`
			RowVersion int    `json:"rowVersion"`
			CreatedAt  string `json:"createdAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(evRaw, &ev); err != nil || len(ev.Data) != 1 ||
		ev.Data[0].EventType != "HANDOFF_CREATED" || ev.Data[0].ActorKind != "project" ||
		ev.Data[0].ActorID == "" || ev.Data[0].RowVersion != 1 || ev.Data[0].CreatedAt == "" {
		t.Fatalf("handoff.events projected payload mismatch: %s (err=%v)", evRaw, err)
	}

	// Verify R1-41 camelCase nextCursor pagination for handoff.list:
	// page 1 has string cursor, page 2 has explicit null cursor.
	page1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "2"}},
	}, http.StatusOK)
	sorageClean(t, page1Raw)
	page1 := decodeInvokeResult(t, page1Raw)
	if page1.Page == nil || string(page1.Page.NextCursor) != `"hcur-2"` {
		t.Fatalf("page1.Page=%+v raw=%s", page1.Page, page1Raw)
	}
	var cursor string
	_ = json.Unmarshal(page1.Page.NextCursor, &cursor)

	page2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "2", "cursor": cursor}},
	}, http.StatusOK)
	sorageClean(t, page2Raw)
	page2 := decodeInvokeResult(t, page2Raw)
	if page2.Page == nil || string(page2.Page.NextCursor) != "null" {
		t.Fatalf("page2.Page=%+v raw=%s", page2.Page, page2Raw)
	}

	// F-07: Verify Memo list multi-page continuation (limit=1 -> string nextCursor -> page 2 null)
	// and non-empty projected summary fields (F-09).
	mPage1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1"}},
	}, http.StatusOK)
	sorageClean(t, mPage1Raw)
	mPage1 := decodeInvokeResult(t, mPage1Raw)
	if mPage1.Page == nil || string(mPage1.Page.NextCursor) != `"mcur-1"` {
		t.Fatalf("memo page1.Page=%+v raw=%s", mPage1.Page, mPage1Raw)
	}
	var mList1 struct {
		Items []struct {
			ID                   string `json:"id"`
			ProjectSlug          string `json:"projectSlug"`
			ProjectDisplayName   string `json:"projectDisplayName"`
			ProjectStatus        string `json:"projectStatus"`
			BodyPreview          string `json:"bodyPreview"`
			BodyPreviewTruncated *bool  `json:"bodyPreviewTruncated"`
		} `json:"items"`
	}
	if err := json.Unmarshal(mPage1.Data, &mList1); err != nil || len(mList1.Items) != 1 ||
		mList1.Items[0].ProjectSlug != "alpha" || mList1.Items[0].ProjectDisplayName != "Alpha Project" ||
		mList1.Items[0].ProjectStatus != "active" || mList1.Items[0].BodyPreview == "" ||
		mList1.Items[0].BodyPreviewTruncated == nil {
		t.Fatalf("memo.list projected summary mismatch: %s (err=%v)", mPage1.Data, err)
	}
	var mCursor string
	_ = json.Unmarshal(mPage1.Page.NextCursor, &mCursor)

	mPage2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true", "limit": "1", "cursor": mCursor}},
	}, http.StatusOK)
	sorageClean(t, mPage2Raw)
	mPage2 := decodeInvokeResult(t, mPage2Raw)
	if mPage2.Page == nil || string(mPage2.Page.NextCursor) != "null" {
		t.Fatalf("memo page2.Page=%+v raw=%s", mPage2.Page, mPage2Raw)
	}

	// F-04: Unsafe path/private-ref nextCursor must be stripped from BOTH
	// data.nextCursor AND page.next_cursor (both become explicit null).
	for _, tc := range []struct {
		op     string
		query  map[string]string
		unsafe string
	}{
		{"handoff.list", map[string]string{"limit": "1"}, handoffs.CanaryVaultPath},
		{"memo.list", map[string]string{"allProjects": "true", "limit": "1"}, "aq:sorage:token:" + handoffs.StateTokenCanary},
	} {
		fx.SetNextCursorOverride(tc.op, tc.unsafe)
		raw := f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: tc.op,
			Arguments: router.Arguments{Query: tc.query},
		}, http.StatusOK)
		fx.SetNextCursorOverride(tc.op, "")
		sorageClean(t, raw)
		res := decodeInvokeResult(t, raw)
		if res.Page == nil || string(res.Page.NextCursor) != "null" {
			t.Fatalf("%s unsafe cursor leaked into page.next_cursor: %+v raw=%s", tc.op, res.Page, raw)
		}
		var dataDoc map[string]json.RawMessage
		if err := json.Unmarshal(res.Data, &dataDoc); err != nil || string(dataDoc["nextCursor"]) != "null" {
			t.Fatalf("%s unsafe cursor not nulled in data.nextCursor: %s", tc.op, res.Data)
		}
	}

	// Verify read-budget non-exhaustion: 12 sequential Sorage reads without pacing
	// must all succeed without hitting the 2/s mutation rate limiter.
	for i := range 12 {
		raw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
		sorageClean(t, raw)
		_ = i
	}

	// Verify native error text never leaks across remote boundary.
	fx.Fail("handoff.get", http.StatusNotFound, "HANDOFF_NOT_FOUND")
	errRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.get",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusNotFound)
	sorageClean(t, errRaw)
	if !strings.Contains(string(errRaw), `"target_missing"`) {
		t.Fatalf("expected target_missing action class: %s", errRaw)
	}
	fx.Fail("handoff.get", 0, "")

	// Verify zero Authorization headers and mandatory Aquarium-Actor: user across
	// discovery and every Invoke call over UDS.
	assertSorageUpstreamHeaders(t, fx.Calls(),
		"/aquarium/v1/describe",
		contracts.SorageManifestPath,
		"/api/v1/health",
		"/api/v1/changes",
		"/api/v1/projects",
		"/api/v1/handoffs",
		"/api/v1/memos",
	)
}

func TestCockpitSorageDownloadProxyAndReadWithEffect(t *testing.T) {
	f, fx := newSoragePlatform(t)

	// handoff.content MUST be rejected on Cockpit/Invoke (read_with_effect stream).
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusForbidden)
	if fx.FirstFetchedAt("h-001") != "" {
		t.Fatal("denied Invoke triggered first-fetch side effect")
	}

	// Non-attachment disposition queries (including explicit empty string "") are
	// rejected with HTTP 400 before calling Sorage (zero first-fetch side effects).
	for _, badDisp := range []string{"inline", ""} {
		fx.ResetCalls()
		f.remote.downloadResp(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.content",
			Arguments: router.Arguments{
				Params: map[string]string{"id": "h-001"},
				Query:  map[string]string{"disposition": badDisp},
			},
		}, http.StatusBadRequest)
		if len(fx.Calls()) != 0 || fx.FirstFetchedAt("h-001") != "" {
			t.Fatalf("disposition=%q leaked upstream call: calls=%+v firstFetchedAt=%q", badDisp, fx.Calls(), fx.FirstFetchedAt("h-001"))
		}
	}

	// Full download via Cockpit/Download injects ?disposition=attachment server-side,
	// omits Aquarium-Passive-Read, sends Aquarium-Actor: user without Authorization,
	// and carries safe attachment headers & ETag.
	fx.ResetCalls()
	resp, body := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusOK)
	if !strings.Contains(string(body), "Handoff 1 Artifact") {
		t.Fatalf("unexpected download body: %q", body)
	}
	if calls := fx.Calls(); len(calls) != 1 || calls[0].QueryValues().Get("disposition") != "attachment" || calls[0].Headers.Get("Aquarium-Passive-Read") != "" {
		t.Fatalf("handoff.content upstream call=%+v, want disposition=attachment and no Aquarium-Passive-Read", calls)
	}
	assertSorageUpstreamHeaders(t, fx.Calls(), "/api/v1/handoffs/h-001/artifact/content")
	if fx.FirstFetchedAt("h-001") == "" {
		t.Fatal("expected first-fetch side effect on download")
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("Content-Disposition=%q", resp.Header.Get("Content-Disposition"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("X-Content-Type-Options=%q", resp.Header.Get("X-Content-Type-Options"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control=%q", resp.Header.Get("Cache-Control"))
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("CSP=%q", resp.Header.Get("Content-Security-Policy"))
	}
	if resp.Header.Get("ETag") != `"etag-h-001-r1"` || resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("ETag=%q Accept-Ranges=%q", resp.Header.Get("ETag"), resp.Header.Get("Accept-Ranges"))
	}

	// Partial Range request -> 206 Partial Content with Content-Range.
	resp206, part := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{
			Params:  map[string]string{"id": "h-001"},
			Headers: map[string]string{"Range": "bytes=0-10", "If-Range": `"etag-h-001-r1"`},
		},
	}, http.StatusPartialContent)
	if string(part) != "# Handoff 1" || !strings.HasPrefix(resp206.Header.Get("Content-Range"), "bytes 0-10/") {
		t.Fatalf("206 part=%q range=%q", part, resp206.Header.Get("Content-Range"))
	}

	// Unsatisfiable Range -> 416 with Content-Range: bytes */<size>.
	resp416, _ := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{
			Params:  map[string]string{"id": "h-001"},
			Headers: map[string]string{"Range": "bytes=9999-10000"},
		},
	}, http.StatusRequestedRangeNotSatisfiable)
	if !strings.HasPrefix(resp416.Header.Get("Content-Range"), "bytes */") {
		t.Fatalf("416 Content-Range=%q", resp416.Header.Get("Content-Range"))
	}
}

func TestCockpitSorageHandoffMutationsAndDestructiveGuards(t *testing.T) {
	f, _ := newSoragePlatform(t)

	// Gate K6 mandates expectedRowVersion on pin/unpin/archive/unarchive/deletion_request/deletion_reject:
	// omitting expectedRowVersion fails closed locally at the router (400) against the K6 schema.
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.pin",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusBadRequest)

	// Handoff pin/unpin/archive/unarchive inject asUser: true, honor expectedRowVersion,
	// and return clean projected DTOs without leaking any canaries.
	for i, op := range []string{"handoff.pin", "handoff.unpin", "handoff.archive", "handoff.unarchive"} {
		rv := 1 + i
		raw := f.remote.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: op,
			Arguments: router.Arguments{
				Params: map[string]string{"id": "h-001"},
				Body:   json.RawMessage(`{"expectedRowVersion":` + string(rune('0'+rv)) + `}`),
			},
		}, http.StatusOK)
		sorageClean(t, raw)
	}

	// E28-FB-001: deletion_approve on non-terminal h-001 (still pending at rowVersion=5)
	// fails closed with 409 HANDOFF_NOT_TERMINAL even with step-up + Confirmed.
	f.remote.stepUp(t)
	errRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Confirmed: true,
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-001"},
			Body:   json.RawMessage(`{"expectedRowVersion":5,"confirm":true}`),
		},
	}, http.StatusConflict)
	sorageClean(t, errRaw)

	// Optimistic concurrency precondition mismatch -> 409 conflict with safe error class.
	errRaw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.accept",
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-001"},
			Body:   json.RawMessage(`{"expectedRevision":99,"expectedRowVersion":5}`),
		},
	}, http.StatusConflict)
	sorageClean(t, errRaw)

	// Valid accept (rowVersion incremented 4 times by pin/unpin/archive/unarchive -> 5).
	raw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.accept",
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-001"},
			Body:   json.RawMessage(`{"expectedRevision":1,"expectedRowVersion":5}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)
	if !strings.Contains(string(raw), `"accepted"`) {
		t.Fatalf("accept response=%s", raw)
	}

	// Decline on h-003.
	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.decline",
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-003"},
			Body:   json.RawMessage(`{"reason":"superseded","expectedRowVersion":1}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)

	// Deletion request on h-002 (pinned, rowVersion=2).
	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_request",
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-002"},
			Body:   json.RawMessage(`{"expectedRowVersion":2,"reason":"cleanup"}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)

	// Destructive operations require BOTH step-up AND Confirmed=true.
	// Use f.local (which has not stepped up yet) to prove missing step-up fails with 403.
	f.local.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Confirmed: true,
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-002"},
			Body:   json.RawMessage(`{"expectedRowVersion":3,"confirm":true,"confirmPinned":"h-002"}`),
		},
	}, http.StatusForbidden) // Missing step-up.

	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Confirmed: false,
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-002"},
			Body:   json.RawMessage(`{"expectedRowVersion":3,"confirm":true,"confirmPinned":"h-002"}`),
		},
	}, http.StatusForbidden) // Missing Confirmed=true.

	// Pinned deletion without confirmPinned, with boolean true, or with wrong ID -> 422 PINNED_DELETE_CONFIRMATION (fix_request).
	for _, badBody := range []string{
		`{"expectedRowVersion":3,"confirm":true}`,
		`{"expectedRowVersion":3,"confirm":true,"confirmPinned":true}`,
		`{"expectedRowVersion":3,"confirm":true,"confirmPinned":"h-wrong"}`,
	} {
		errRaw = f.remote.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
			Confirmed: true,
			Arguments: router.Arguments{
				Params: map[string]string{"id": "h-002"},
				Body:   json.RawMessage(badBody),
			},
		}, http.StatusUnprocessableEntity)
		sorageClean(t, errRaw)
		var pinnedErr contracts.RemoteError
		if err := json.Unmarshal(errRaw, &pinnedErr); err != nil ||
			pinnedErr.Code != "PINNED_DELETE_CONFIRMATION" || pinnedErr.Class != contracts.ActionFixRequest {
			t.Fatalf("pinned delete (%s) error = %+v (raw=%s, err=%v), want code=PINNED_DELETE_CONFIRMATION class=fix_request", badBody, pinnedErr, errRaw, err)
		}
	}

	// Destructive review_note.remove on h-001 (rowVersion=6).
	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.review_note.remove",
		Confirmed: true,
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-001"},
			Body:   json.RawMessage(`{"expectedRowVersion":6,"confirm":true}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)
	if !strings.Contains(string(raw), `"rowVersion":7`) {
		t.Fatalf("review_note.remove=%s", raw)
	}

	// Destructive deletion_reject on h-002 (rowVersion=3) then deletion_approve.
	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_reject",
		Confirmed: true,
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-002"},
			Body:   json.RawMessage(`{"expectedRowVersion":3,"reason":"keep briefly"}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)

	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.deletion_approve",
		Confirmed: true,
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-002"},
			Body:   json.RawMessage(`{"expectedRowVersion":4,"confirm":true,"confirmPinned":"h-002"}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)
}

func TestCockpitSorageMemosReplayAndBodyCaps(t *testing.T) {
	f, fx := newSoragePlatform(t)
	const projID = "11111111-1111-4111-8111-111111111111"

	// Browser cannot forge Idempotency-Mode header.
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key: "11111111-1111-4111-8111-111111111111",
		Arguments: router.Arguments{
			Headers: map[string]string{"Idempotency-Mode": "replay-only"},
			Body:    json.RawMessage(`{"projectId":"` + projID + `","title":"Forged","body":"x"}`),
		},
	}, http.StatusBadRequest)

	// Memo add with explicit UUID key (execute mode: Idempotency-Mode omitted).
	addKey := "22222222-2222-4222-8222-222222222222"
	addBody := json.RawMessage(`{"projectId":"` + projID + `","title":"New Memo","body":"Initial note"}`)
	fx.ResetCalls()
	raw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       addKey,
		Arguments: router.Arguments{Body: addBody},
	}, http.StatusOK)
	sorageClean(t, raw)
	if res := decodeInvokeResult(t, raw); res.Page != nil {
		t.Fatalf("memo.add must have nil Page, got %+v", res.Page)
	}
	calls := fx.Calls()
	if len(calls) != 1 || calls[0].Headers.Get("Idempotency-Key") != addKey || calls[0].Headers.Get("Idempotency-Mode") != "" {
		t.Fatalf("memo.add headers=%v", calls)
	}
	if strings.Contains(calls[0].Body, "asUser") {
		t.Fatalf("memo.add must never inject asUser: %s", calls[0].Body)
	}
	var added struct {
		Data struct {
			Memo struct {
				ID         string `json:"id"`
				RowVersion int    `json:"rowVersion"`
			} `json:"memo"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &added)
	if added.Data.Memo.ID == "" {
		t.Fatalf("missing added memo ID: %s", raw)
	}

	// Recover=true emits Idempotency-Mode: replay-only and replays the cached response.
	fx.ResetCalls()
	replayRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       addKey,
		Recover:   true,
		Arguments: router.Arguments{Body: addBody},
	}, http.StatusOK)
	sorageClean(t, replayRaw)
	calls = fx.Calls()
	if len(calls) != 1 || calls[0].Headers.Get("Idempotency-Mode") != "replay-only" {
		t.Fatalf("expected Idempotency-Mode: replay-only, got %v", calls)
	}

	// Recover=true with unseen key -> 409 MEMO_REPLAY_UNAVAILABLE.
	errRaw := f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       "33333333-3333-4333-8333-333333333333",
		Recover:   true,
		Arguments: router.Arguments{Body: addBody},
	}, http.StatusConflict)
	sorageClean(t, errRaw)

	// Complete remaining 4 Memo mutations: update, done, reopen, dismiss.
	id := added.Data.Memo.ID
	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.update",
		Key: "44444444-4444-4444-8444-444444444444",
		Arguments: router.Arguments{
			Params: map[string]string{"id": id},
			Body:   json.RawMessage(`{"expectedRowVersion":1,"title":"Updated Memo","body":"Updated"}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)

	for i, op := range []string{"memo.done", "memo.reopen", "memo.dismiss"} {
		rv := 2 + i
		raw = f.remote.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: op,
			Key: "55555555-5555-4555-8555-55555555555" + string(rune('1'+i)),
			Arguments: router.Arguments{
				Params: map[string]string{"id": id},
				Body:   json.RawMessage(`{"expectedRowVersion":` + string(rune('0'+rv)) + `}`),
			},
		}, http.StatusOK)
		sorageClean(t, raw)
	}

	// Body size cap check: >256 KiB Memo body (~350 KiB) succeeds via 576 KiB cap,
	// whereas >256 KiB non-Memo cockpit control body is rejected with 413.
	largeMemoText := strings.Repeat("m", 320*1024)
	largeMemoBody, _ := json.Marshal(map[string]any{
		"projectId": projID, "title": "Large Memo", "body": largeMemoText,
	})
	raw = f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.add",
		Key:       "66666666-6666-4666-8666-666666666666",
		Arguments: router.Arguments{Body: largeMemoBody},
	}, http.StatusOK)
	sorageClean(t, raw)

	largeNonMemoBody, _ := json.Marshal(map[string]any{
		"reason": strings.Repeat("x", 270*1024), "expectedRowVersion": 1,
	})
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.decline",
		Arguments: router.Arguments{
			Params: map[string]string{"id": "h-001"},
			Body:   largeNonMemoBody,
		},
	}, http.StatusRequestEntityTooLarge)
}

func TestCockpitSorageAdminConfigAndLocalOnlyRefusal(t *testing.T) {
	f, fx := newSoragePlatform(t)
	f.remote.stepUp(t)
	f.desktop.stepUp(t)
	f.local.stepUp(t)

	// admin_config is denied on remote ingress even with step-up + Confirmed.
	f.remote.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "runtime.reload",
		Confirmed: true,
	}, http.StatusForbidden)

	// Gate K6 config.update requires BOTH If-Match and expectedRevision
	// (omitting either fails closed locally at the router with 400 against K6 preconditions).
	f.desktop.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "config.update",
		Confirmed: true,
		Arguments: router.Arguments{
			Headers: map[string]string{"If-Match": fx.ConfigETag()},
			Body:    json.RawMessage(`{"key":"ui.pageSize","value":"50"}`),
		},
	}, http.StatusBadRequest)
	f.desktop.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "config.update",
		Confirmed: true,
		Arguments: router.Arguments{
			Body: json.RawMessage(`{"key":"ui.pageSize","value":"50","expectedRevision":3}`),
		},
	}, http.StatusBadRequest)

	// admin_config succeeds on Mac-local and desktop with step-up + Confirmed,
	// and strips vaultPath canaries.
	raw := f.desktop.invoke(t, router.Request{
		Tool: domain.ToolSorage, Operation: "config.update",
		Confirmed: true,
		Arguments: router.Arguments{
			Headers: map[string]string{"If-Match": fx.ConfigETag()},
			Body:    json.RawMessage(`{"key":"ui.pageSize","value":"50","expectedRevision":3}`),
		},
	}, http.StatusOK)
	sorageClean(t, raw)

	for _, op := range []string{"runtime.reload", "runtime.restart", "backup.enable", "backup.disable", "backup.enable_push", "backup.disable_push"} {
		raw := f.local.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: op,
			Confirmed: true,
		}, http.StatusOK)
		sorageClean(t, raw)
		switch op {
		case "runtime.reload":
			if !strings.Contains(string(raw), `"applied":["ui.pageSize"]`) || !strings.Contains(string(raw), `"restartRequired":[]`) {
				t.Fatalf("runtime.reload missing projected fields: %s", raw)
			}
		case "backup.enable":
			if !strings.Contains(string(raw), `"schedule":{`) || !strings.Contains(string(raw), `"timezone":"UTC"`) || !strings.Contains(string(raw), `"push":{`) {
				t.Fatalf("backup.enable missing nested schedule/push: %s", raw)
			}
		case "backup.enable_push":
			if !strings.Contains(string(raw), `"remote":"origin"`) || !strings.Contains(string(raw), `"branch":"main"`) {
				t.Fatalf("backup.enable_push missing nested push fields: %s", raw)
			}
		}
	}

	// All local_only / excluded / unbound operations (including D16 Item 14
	// Option A & Channel write/ack ops) must be refused with ZERO upstream calls.
	fx.ResetCalls()
	for _, op := range []string{
		"session.exchange", "handoff.upload", "handoff.import_path", "handoff.revise.upload", "handoff.revise.path", "handoff.revise.no_change",
		"handoff.artifact.reveal", "vault.move", "token.rotate", "project.create", "project.bind",
		"diagnostics.get", "channel.create", "channel.add", "channel.remove", "channel.post", "channel.ack", "channel.close", "unknown.sorage.op",
	} {
		f.desktop.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: op, Confirmed: true,
		}, http.StatusForbidden)
	}
	if len(fx.Calls()) != 0 {
		t.Fatalf("local_only operations leaked upstream calls: %+v", fx.Calls())
	}
}

func TestCockpitSorageForbiddenOpsZeroCallsColdAndPostRestart(t *testing.T) {
	f, fx := newSoragePlatform(t)
	f.desktop.stepUp(t)
	fx.ResetCalls()

	forbiddenOps := []string{
		"diagnostics.get",
		"session.exchange",
		"handoff.upload",
		"handoff.import_path",
		"handoff.revise.upload",
		"handoff.revise.path",
		"unknown.unregistered.op",
	}

	// Cold start (before any health/list or valid invoke): 0 upstream calls
	// including ZERO /api/v1/health probes.
	for _, op := range forbiddenOps {
		f.desktop.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: op, Confirmed: true,
		}, http.StatusForbidden)
	}
	if len(fx.Calls()) != 0 {
		t.Fatalf("F-05 cold forbidden ops sent upstream calls: %+v", fx.Calls())
	}

	// Warm connection, then restart daemon so cached client is invalidated.
	raw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	sorageClean(t, raw)
	if err := fx.Restart(); err != nil {
		t.Fatal(err)
	}
	fx.ResetCalls()

	// Immediately post-restart (client invalidated): forbidden ops still make 0 upstream calls!
	for _, op := range forbiddenOps {
		f.desktop.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: op, Confirmed: true,
		}, http.StatusForbidden)
	}
	if len(fx.Calls()) != 0 {
		t.Fatalf("F-05 post-restart forbidden ops sent upstream calls: %+v", fx.Calls())
	}
}

func TestCockpitSorageUDSBearerFreeAndPermissionsFailClosed(t *testing.T) {
	f, fx := newSoragePlatform(t)
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	raw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	sorageClean(t, raw)
	_, dlBody := f.remote.downloadResp(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.content",
		Arguments: router.Arguments{Params: map[string]string{"id": "h-001"}},
	}, http.StatusOK)
	if len(dlBody) == 0 {
		t.Fatal("expected non-empty download body with state/api-token mode 0000")
	}

	// Confirm zero Authorization headers and Aquarium-Actor: user on every UDS
	// request (discovery, Invoke, Download) while state/api-token is chmod 0000.
	assertSorageUpstreamHeaders(t, fx.Calls(),
		"/aquarium/v1/describe",
		contracts.SorageManifestPath,
		"/api/v1/projects",
		"/api/v1/handoffs/h-001/artifact/content",
	)

	// Loosening <SORAGE_HOME>/run/daemon.sock from 0600 to 0644 fails closed with 0 upstream calls.
	if err := os.Chmod(fx.SocketPath, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(fx.SocketPath, 0o600) })
	fx.ResetCalls()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)
	if len(fx.Calls()) != 0 {
		t.Fatalf("0644 daemon.sock leaked upstream calls: %+v", fx.Calls())
	}

	// Restoring 0600 recovers cleanly.
	if err := os.Chmod(fx.SocketPath, 0o600); err != nil {
		t.Fatal(err)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	raw = f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	sorageClean(t, raw)

	// Loosening <SORAGE_HOME>/run from 0700 to 0755 also fails closed with 0 upstream calls.
	runDir := filepath.Join(fx.Root, "run")
	if err := os.Chmod(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(runDir, 0o700) })
	fx.ResetCalls()
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)
	if len(fx.Calls()) != 0 {
		t.Fatalf("0755 run dir leaked upstream calls: %+v", fx.Calls())
	}
	if err := os.Chmod(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// daemon.json installationId != describe.instance_id fails closed on reconnect.
	fx.SetInstallation("inst-mismatched-identity")
	f.host.InvalidateCockpitRegistration(domain.ToolSorage)
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
}

func TestCockpitSorageWatchPollingAndDaemonStopInvalidation(t *testing.T) {
	f, fx := newSoragePlatform(t)
	fx.ResetCalls()

	stream := f.remote.openCockpitWatch(t, map[string]any{
		"tool":  string(domain.ToolSorage),
		"focus": "focused",
	}, 30*time.Second)
	defer stream.close()

	frames := make(chan fanin.Frame, 64)
	go func() {
		defer close(frames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
			}
			sorageClean(t, raw)
			var fr fanin.Frame
			if json.Unmarshal(raw, &fr) == nil {
				frames <- fr
			}
		}
	}()

	waitFor := func(desc string, match func(fanin.Frame) bool) fanin.Frame {
		t.Helper()
		deadline := time.NewTimer(10 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		var seen []fanin.Frame
		for {
			select {
			case fr, ok := <-frames:
				if !ok {
					t.Fatalf("Watch closed before %s (seen=%+v, calls=%+v)", desc, seen, fx.Calls())
				}
				seen = append(seen, fr)
				if match(fr) {
					return fr
				}
			case <-tick.C:
				f.clock.advance(time.Second)
			case <-deadline.C:
				t.Fatalf("timed out waiting for %s (seen=%+v, calls=%+v)", desc, seen, fx.Calls())
			}
		}
	}

	type changesPayload struct {
		Epoch   string `json:"epoch"`
		Marker  string `json:"marker"`
		Domains struct {
			Handoffs string `json:"handoffs"`
			Memos    string `json:"memos"`
			Channels string `json:"channels"`
		} `json:"domains"`
	}
	decodeChanges := func(fr fanin.Frame) changesPayload {
		t.Helper()
		raw, err := json.Marshal(fr.Data)
		if err != nil {
			t.Fatalf("marshal sorage.changes data=%+v err=%v", fr.Data, err)
		}
		var out changesPayload
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode sorage.changes data=%s err=%v", raw, err)
		}
		return out
	}
	tryDecodeChanges := func(fr fanin.Frame) (changesPayload, bool) {
		raw, err := json.Marshal(fr.Data)
		if err != nil {
			return changesPayload{}, false
		}
		var out changesPayload
		if err := json.Unmarshal(raw, &out); err != nil {
			return changesPayload{}, false
		}
		return out, true
	}

	// Wait for initial live snapshot of sorage.changes.
	snap := waitFor("initial sorage.changes snapshot", func(fr fanin.Frame) bool {
		return fr.Tool == domain.ToolSorage && fr.Source == SorageChangesDataKey && fr.Type == "snapshot" && fr.State == "" && len(fr.Data) > 0
	})
	initial := decodeChanges(snap)
	if initial.Epoch == "" || initial.Marker == "" || initial.Domains.Handoffs == "" {
		t.Fatalf("expected non-empty sorage.changes snapshot fields, got %+v", initial)
	}

	countChangesPolls := func() int {
		n := 0
		for _, c := range fx.Calls() {
			if c.Method == http.MethodGet && c.Path == "/api/v1/changes" {
				n++
			}
		}
		return n
	}

	// Unchanged poll ticks advance upstream poll count without emitting
	// duplicate Watch frames and send zero query parameters.
	pollsBefore := countChangesPolls()
	deadline := time.Now().Add(5 * time.Second)
	for countChangesPolls() < pollsBefore+2 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for unchanged poll ticks (before=%d now=%d)", pollsBefore, countChangesPolls())
		}
		f.clock.advance(10 * time.Second)
		time.Sleep(30 * time.Millisecond)
	}
	select {
	case dup := <-frames:
		if dup.Tool == domain.ToolSorage && dup.Source == SorageChangesDataKey && (dup.Type == "snapshot" || dup.Type == "event") {
			t.Fatalf("unchanged poll tick emitted duplicate frame: %+v", dup)
		}
	case <-time.After(100 * time.Millisecond):
	}

	// Adding new Handoffs bumps domains.handoffs on Watch sorage.changes and
	// preserves R2-03/R3-03 redaction parity on handoff.list Invoke.
	fx.AddHandoff(handoffs.HandoffRecord{
		ID:              "h-004-api-path",
		Title:           "Fix /api/v1/memos",
		State:           "pending",
		RowVersion:      1,
		Revision:        1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111",
		SenderSlug:      "alpha",
		SenderPath:      handoffs.CanarySenderPath,
		RecipientID:     "22222222-2222-4222-8222-222222222222",
		RecipientSlug:   "beta",
		CreatedAt:       "2026-12-16T11:00:00Z",
		UpdatedAt:       "2026-12-16T11:00:00Z",
		ArtifactBody:    []byte("live body\n"),
		ArtifactETag:    `"etag-h-004-r1"`,
	})
	fx.AddHandoff(handoffs.HandoffRecord{
		ID:              "h-005-host-leak",
		Title:           "Leak /Users/canary/secret/doc.md",
		State:           "pending",
		RowVersion:      1,
		Revision:        1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111",
		SenderSlug:      "alpha",
		SenderPath:      handoffs.CanarySenderPath,
		RecipientID:     "22222222-2222-4222-8222-222222222222",
		RecipientSlug:   "beta",
		CreatedAt:       "2026-12-16T11:00:01Z",
		UpdatedAt:       "2026-12-16T11:00:01Z",
		ArtifactBody:    []byte("live body 2\n"),
		ArtifactETag:    `"etag-h-005-r1"`,
	})
	fx.AddHandoff(handoffs.HandoffRecord{
		ID:              "h-006-r303-quoted",
		Title:           `Fix "/api/v1/memos at /Users/canary/secret.md"`,
		State:           "pending",
		RowVersion:      1,
		Revision:        1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111",
		SenderSlug:      "alpha",
		SenderPath:      handoffs.CanarySenderPath,
		RecipientID:     "22222222-2222-4222-8222-222222222222",
		RecipientSlug:   "beta",
		CreatedAt:       "2026-12-16T11:00:02Z",
		UpdatedAt:       "2026-12-16T11:00:02Z",
		ArtifactBody:    []byte("live body 3\n"),
		ArtifactETag:    `"etag-h-006-r1"`,
	})
	fx.AddHandoff(handoffs.HandoffRecord{
		ID:              "h-007-r303-query",
		Title:           "Fix /api/v1/memos?path=/Users/canary/secret.md",
		State:           "pending",
		RowVersion:      1,
		Revision:        1,
		SenderProjectID: "11111111-1111-4111-8111-111111111111",
		SenderSlug:      "alpha",
		SenderPath:      handoffs.CanarySenderPath,
		RecipientID:     "22222222-2222-4222-8222-222222222222",
		RecipientSlug:   "beta",
		CreatedAt:       "2026-12-16T11:00:03Z",
		UpdatedAt:       "2026-12-16T11:00:03Z",
		ArtifactBody:    []byte("live body 4\n"),
		ArtifactETag:    `"etag-h-007-r1"`,
	})
	live := waitFor("live sorage.changes update after AddHandoff", func(fr fanin.Frame) bool {
		if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey || (fr.Type != "snapshot" && fr.Type != "event") || fr.Cursor == snap.Cursor {
			return false
		}
		ch, ok := tryDecodeChanges(fr)
		return ok && ch.Domains.Handoffs != initial.Domains.Handoffs
	})
	if live.Cursor == "" || live.Cursor == snap.Cursor {
		t.Fatalf("expected new cursor on live update frame: initial=%q live=%+v", snap.Cursor, live)
	}
	invokeListRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "handoff.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "20"}},
	}, http.StatusOK)
	sorageClean(t, invokeListRaw)
	payload := string(invokeListRaw)
	if !strings.Contains(payload, `"title":"Fix /api/v1/memos"`) {
		t.Fatalf("R2-03 Invoke dropped/mangled API-path title: %s", payload)
	}
	if !strings.Contains(payload, `"title":"Leak [path redacted]"`) {
		t.Fatalf("R2-03 Invoke did not redact host-path title: %s", payload)
	}
	if !strings.Contains(payload, `"title":"Fix \"/api/v1/memos at [path redacted]\""`) {
		t.Fatalf("R3-03 Invoke did not redact quoted mixed title: %s", payload)
	}
	if !strings.Contains(payload, `"title":"Fix /api/v1/memos?path=[path redacted]"`) {
		t.Fatalf("R3-03 Invoke did not redact query mixed title: %s", payload)
	}
	if strings.Contains(payload, "/Users/canary") || strings.Contains(payload, "canary/secret") || strings.Contains(payload, "secret.md") {
		t.Fatalf("R2-03/R3-03 Invoke leaked host path canary: %s", payload)
	}

	// Rotating runtime.changes epoch emits a resync frame followed by a fresh snapshot.
	fx.RotateEpoch("inst-epoch-rotated")
	waitFor("resync on epoch rotation", func(fr fanin.Frame) bool {
		return fr.Tool == domain.ToolSorage && fr.Source == SorageChangesDataKey && fr.Type == "resync"
	})
	postResync := waitFor("post-resync sorage.changes snapshot", func(fr fanin.Frame) bool {
		if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey || fr.Type != "snapshot" || len(fr.Data) == 0 {
			return false
		}
		ch, ok := tryDecodeChanges(fr)
		return ok && ch.Epoch == "inst-epoch-rotated"
	})
	if decodeChanges(postResync).Epoch != "inst-epoch-rotated" {
		t.Fatalf("unexpected post-resync snapshot: %+v", postResync)
	}

	// Transitioning Watch focus to Hidden pauses polling.
	f.remote.focus(t, stream, fanin.Hidden)
	time.Sleep(80 * time.Millisecond)
	pollsAtHidden := countChangesPolls()
	for range 3 {
		f.clock.advance(15 * time.Second)
		time.Sleep(40 * time.Millisecond)
	}
	if afterHidden := countChangesPolls(); afterHidden != pollsAtHidden {
		t.Fatalf("Hidden focus did not pause Sorage polling: before=%d after=%d", pollsAtHidden, afterHidden)
	}

	// Verify Watch polled ONLY /api/v1/changes with zero query params, sent
	// Aquarium-Passive-Read: 1, sent Aquarium-Actor: user on Watch/Invoke,
	// never sent Authorization, and never polled handoff.content or diagnostics (R3-11).
	assertSorageUpstreamHeaders(t, fx.Calls(),
		"/api/v1/changes",
		"/api/v1/handoffs",
	)
	for _, c := range fx.Calls() {
		if strings.Contains(c.Path, "/diagnostics") || strings.Contains(c.Path, "/artifact/content") {
			t.Fatalf("Watch polled forbidden route: %+v", c)
		}
		if c.Path == "/api/v1/changes" {
			if c.Query != "" {
				t.Fatalf("Watch sent query %q to /api/v1/changes, want empty query", c.Query)
			}
			if c.Headers.Get("Aquarium-Passive-Read") != "1" {
				t.Fatalf("Watch /api/v1/changes missing Aquarium-Passive-Read: 1: %+v", c.Headers)
			}
		}
	}

	// Stop the Sorage daemon -> Gul immediately invalidates cached client and
	// reports unavailable (never stale data, never incompatible).
	if err := fx.Stop(); err != nil {
		t.Fatal(err)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusBadGateway)

	// Restart Sorage UDS listener -> Gul reconnects automatically!
	fx.ResetCalls()
	if err := fx.Restart(); err != nil {
		t.Fatal(err)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	raw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "project.list"}, http.StatusOK)
	sorageClean(t, raw)
	assertSorageUpstreamHeaders(t, fx.Calls(),
		"/aquarium/v1/describe",
		contracts.SorageManifestPath,
		"/api/v1/projects",
	)

	// Stale daemon.json (daemon crashed without deleting daemon.json) -> unavailable.
	if err := fx.StopKeepStaleDaemonJSON(); err != nil {
		t.Fatal(err)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolUnavailable)
}

func TestCockpitSorageChannelsReadOnlyAndCapabilityGate(t *testing.T) {
	f, fx := newSoragePlatform(t)
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)

	// 1. Verify read-only Channel ops across local, desktop, and remote ingresses:
	// ZERO bodyPath keys, ZERO Canaries, and honest bodyPending/body:null preservation.
	channelReqs := []router.Request{
		{Tool: domain.ToolSorage, Operation: "channel.list", Arguments: router.Arguments{Query: map[string]string{"limit": "1"}}},
		{Tool: domain.ToolSorage, Operation: "channel.list", Arguments: router.Arguments{Query: map[string]string{"state": "open"}}},
		{Tool: domain.ToolSorage, Operation: "channel.list", Arguments: router.Arguments{Query: map[string]string{"state": "closed"}}},
		{Tool: domain.ToolSorage, Operation: "channel.get", Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}}},
		{Tool: domain.ToolSorage, Operation: "channel.messages", Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}}},
		{Tool: domain.ToolSorage, Operation: "channel.messages", Arguments: router.Arguments{
			Params: map[string]string{"channel": "ops-coord"},
			Query:  map[string]string{"all": "true"},
		}},
	}
	for name, browser := range map[string]platformBrowser{"local": f.local, "desktop": f.desktop, "remote": f.remote} {
		t.Run(name, func(t *testing.T) {
			for _, req := range channelReqs {
				raw := browser.invokeNoPace(t, req, http.StatusOK)
				sorageClean(t, raw)
				if bytes.Contains(raw, []byte(`"bodyPath"`)) {
					t.Fatalf("%s %s leaked bodyPath key: %s", name, req.Operation, raw)
				}
			}
		})
	}

	// 2. Verify channel.list nextCursor pagination (limit=1 -> string -> page 2 null)
	// and unsafe cursor stripping.
	cPage1Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1"}},
	}, http.StatusOK)
	sorageClean(t, cPage1Raw)
	cPage1 := decodeInvokeResult(t, cPage1Raw)
	if cPage1.Page == nil || string(cPage1.Page.NextCursor) != `"ccur-1"` {
		t.Fatalf("channel.list page1.Page=%+v raw=%s", cPage1.Page, cPage1Raw)
	}
	var cCursor string
	_ = json.Unmarshal(cPage1.Page.NextCursor, &cCursor)
	cPage2Raw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1", "cursor": cCursor}},
	}, http.StatusOK)
	sorageClean(t, cPage2Raw)
	cPage2 := decodeInvokeResult(t, cPage2Raw)
	if cPage2.Page == nil || string(cPage2.Page.NextCursor) != "null" {
		t.Fatalf("channel.list page2.Page=%+v raw=%s", cPage2.Page, cPage2Raw)
	}

	fx.SetNextCursorOverride("channel.list", handoffs.CanaryVaultPath)
	unsafeCurRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.list",
		Arguments: router.Arguments{Query: map[string]string{"limit": "1"}},
	}, http.StatusOK)
	fx.SetNextCursorOverride("channel.list", "")
	sorageClean(t, unsafeCurRaw)
	if res := decodeInvokeResult(t, unsafeCurRaw); res.Page == nil || string(res.Page.NextCursor) != "null" {
		t.Fatalf("channel.list unsafe cursor not nulled: %+v raw=%s", res.Page, unsafeCurRaw)
	}

	// 3. Verify channel.get roster & counts (Page == nil).
	cGetRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.get",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}},
	}, http.StatusOK)
	sorageClean(t, cGetRaw)
	cGetRes := decodeInvokeResult(t, cGetRaw)
	if cGetRes.Page != nil {
		t.Fatalf("channel.get must have nil Page, got %+v", cGetRes.Page)
	}
	var chDetail struct {
		Channel struct {
			Name             string `json:"name"`
			ParticipantCount int    `json:"participantCount"`
			MessageCount     int    `json:"messageCount"`
			UnhandledCount   int    `json:"unhandledCount"`
			Participants     []struct {
				Handle    string  `json:"handle"`
				Role      string  `json:"role"`
				RemovedAt *string `json:"removedAt"`
			} `json:"participants"`
		} `json:"channel"`
	}
	if err := json.Unmarshal(cGetRes.Data, &chDetail); err != nil ||
		chDetail.Channel.Name != "ops-coord" || chDetail.Channel.ParticipantCount != 2 ||
		chDetail.Channel.MessageCount != 3 || chDetail.Channel.UnhandledCount != 2 ||
		len(chDetail.Channel.Participants) != 3 || chDetail.Channel.Participants[2].RemovedAt == nil {
		t.Fatalf("channel.get projected payload mismatch: %s (err=%v)", cGetRes.Data, err)
	}

	// 4. Verify channel.messages: default all=false (unhandled only), explicit all=true
	// (with host-path redaction preserving /api/v1/changes), after continuation, kind, from,
	// bodyPending:true + body:null, and Page == nil (never invents nextCursor).
	defMsgsRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}},
	}, http.StatusOK)
	sorageClean(t, defMsgsRaw)
	defMsgsRes := decodeInvokeResult(t, defMsgsRaw)
	if defMsgsRes.Page != nil {
		t.Fatalf("channel.messages must have nil Page, got %+v", defMsgsRes.Page)
	}
	var msgList struct {
		Items []struct {
			Seq         int     `json:"seq"`
			Kind        string  `json:"kind"`
			From        string  `json:"from"`
			Body        *string `json:"body"`
			BodyPending bool    `json:"bodyPending"`
			Handled     bool    `json:"handled"`
			HandleNote  *string `json:"handleNote"`
		} `json:"items"`
	}
	if err := json.Unmarshal(defMsgsRes.Data, &msgList); err != nil || len(msgList.Items) != 2 ||
		msgList.Items[0].Seq != 2 || msgList.Items[0].Body != nil || !msgList.Items[0].BodyPending ||
		msgList.Items[1].Seq != 3 {
		t.Fatalf("default channel.messages mismatch: %s (err=%v)", defMsgsRes.Data, err)
	}

	allMsgsRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{
			Params: map[string]string{"channel": "ops-coord"},
			Query:  map[string]string{"all": "true"},
		},
	}, http.StatusOK)
	sorageClean(t, allMsgsRaw)
	if !strings.Contains(string(allMsgsRaw), `"Finished /api/v1/changes adapter at [path redacted]"`) ||
		!strings.Contains(string(allMsgsRaw), `"Verified at [path redacted]"`) {
		t.Fatalf("channel.messages host-path redaction mismatch: %s", allMsgsRaw)
	}

	afterMsgsRaw := f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "channel.messages",
		Arguments: router.Arguments{
			Params: map[string]string{"channel": "ops-coord"},
			Query:  map[string]string{"after": "2", "limit": "5", "kind": "relay_request", "from": "lead"},
		},
	}, http.StatusOK)
	sorageClean(t, afterMsgsRaw)
	msgList.Items = nil
	if err := json.Unmarshal(decodeInvokeResult(t, afterMsgsRaw).Data, &msgList); err != nil ||
		len(msgList.Items) != 1 || msgList.Items[0].Seq != 3 {
		t.Fatalf("channel.messages after/kind/from mismatch: %s (err=%v)", afterMsgsRaw, err)
	}

	// 5. Refuse blocking wait/timeout/interval/asUser queries (400) and all Channel write/ack
	// ops (403) with ZERO upstream calls.
	fx.ResetCalls()
	for _, badQuery := range []map[string]string{
		{"wait": "true"},
		{"timeout": "30"},
		{"interval": "1"},
		{"asUser": "true"},
	} {
		f.remote.invokeNoPace(t, router.Request{
			Tool: domain.ToolSorage, Operation: "channel.messages",
			Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}, Query: badQuery},
		}, http.StatusBadRequest)
	}
	for _, writeOp := range []string{"channel.create", "channel.add", "channel.remove", "channel.post", "channel.ack", "channel.close"} {
		f.remote.invoke(t, router.Request{
			Tool: domain.ToolSorage, Operation: writeOp,
		}, http.StatusForbidden)
	}
	if len(fx.Calls()) != 0 {
		t.Fatalf("refused wait/write Channel requests leaked upstream calls: %+v", fx.Calls())
	}

	// 6. Read-budget non-exhaustion: 12 unpaced channel.list calls succeed.
	for range 12 {
		raw := f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "channel.list"}, http.StatusOK)
		sorageClean(t, raw)
	}
	assertSorageUpstreamHeaders(t, fx.Calls(), "/api/v1/channels")

	// 7. Watch sorage.changes reflects domains.channels bump on AddChannelMessage.
	stream := f.remote.openCockpitWatch(t, map[string]any{"tool": "sorage", "focus": "focused"}, 15*time.Second)
	defer stream.close()
	frames := make(chan fanin.Frame, 32)
	go func() {
		defer close(frames)
		for {
			var raw json.RawMessage
			if err := stream.decode.Decode(&raw); err != nil {
				return
			}
			var fr fanin.Frame
			if json.Unmarshal(raw, &fr) == nil {
				frames <- fr
			}
		}
	}()
	type chMarkerDoc struct {
		Domains struct {
			Channels string `json:"channels"`
		} `json:"domains"`
	}
	decodeChMarker := func(fr fanin.Frame) string {
		raw, _ := json.Marshal(fr.Data)
		var doc chMarkerDoc
		if json.Unmarshal(raw, &doc) != nil {
			return ""
		}
		return doc.Domains.Channels
	}
	waitChFrame := func(desc string, match func(fanin.Frame) bool) fanin.Frame {
		t.Helper()
		deadline := time.NewTimer(8 * time.Second)
		defer deadline.Stop()
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case fr, ok := <-frames:
				if !ok {
					t.Fatalf("Watch closed before %s", desc)
				}
				if match(fr) {
					return fr
				}
			case <-tick.C:
				f.clock.advance(time.Second)
			case <-deadline.C:
				t.Fatalf("timed out waiting for %s", desc)
			}
		}
	}
	snap := waitChFrame("initial sorage.changes snapshot", func(fr fanin.Frame) bool {
		return fr.Tool == domain.ToolSorage && fr.Source == SorageChangesDataKey && decodeChMarker(fr) != ""
	})
	initialChMarker := decodeChMarker(snap)
	newBody := "Watch channels bump"
	if !fx.AddChannelMessage("ops-coord", handoffs.ChannelMessageRecord{
		Kind: "report", From: "worker-1", Body: &newBody, CreatedAt: "2026-12-16T10:20:00Z",
	}) {
		t.Fatal("AddChannelMessage failed")
	}
	waitChFrame("domains.channels bump", func(fr fanin.Frame) bool {
		if fr.Tool != domain.ToolSorage || fr.Source != SorageChangesDataKey {
			return false
		}
		mk := decodeChMarker(fr)
		return mk != "" && mk != initialChMarker
	})

	// 8. Missing channels.read capability in describe.capabilities fails closed (403)
	// with ZERO upstream channel calls while handoff.list & memo.list still succeed.
	fx.SetCapabilities([]string{"handoffs", "memos"})
	if err := fx.Restart(); err != nil {
		t.Fatal(err)
	}
	platformRow(t, f.desktop.list(t, string(domain.ToolSorage), ""), domain.ToolSorage, domain.ToolCompatible)
	fx.ResetCalls()
	for _, req := range []router.Request{
		{Tool: domain.ToolSorage, Operation: "channel.list"},
		{Tool: domain.ToolSorage, Operation: "channel.get", Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}}},
		{Tool: domain.ToolSorage, Operation: "channel.messages", Arguments: router.Arguments{Params: map[string]string{"channel": "ops-coord"}}},
	} {
		f.remote.invokeNoPace(t, req, http.StatusForbidden)
		f.local.invokeNoPace(t, req, http.StatusForbidden)
	}
	for _, c := range fx.Calls() {
		if strings.HasPrefix(c.Path, "/api/v1/channels") {
			t.Fatalf("capability-absent Channel request leaked upstream call: %+v", c)
		}
	}
	f.remote.invokeNoPace(t, router.Request{Tool: domain.ToolSorage, Operation: "handoff.list"}, http.StatusOK)
	f.remote.invokeNoPace(t, router.Request{
		Tool: domain.ToolSorage, Operation: "memo.list",
		Arguments: router.Arguments{Query: map[string]string{"allProjects": "true"}},
	}, http.StatusOK)
}
