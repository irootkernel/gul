package resources

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

func client(f *Fixture) *http.Client {
	return &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", f.Socket)
		}}}
}

func get(t *testing.T, f *Fixture, target string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://haepari"+target, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := client(f).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func body(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func errorCode(doc map[string]any) string {
	failure, _ := doc["error"].(map[string]any)
	code, _ := failure["code"].(string)
	return code
}

type stream struct {
	t      *testing.T
	reader *bufio.Reader
}

func (s stream) next() map[string]any {
	s.t.Helper()
	for {
		line, err := s.reader.ReadBytes('\n')
		if err != nil {
			s.t.Fatalf("stream: %v", err)
		}
		var record map[string]any
		if err := json.Unmarshal(line, &record); err != nil {
			s.t.Fatal(err)
		}
		if record["type"] != "heartbeat" {
			return record
		}
	}
}

func TestFixtureProtocolAndDiscovery(t *testing.T) {
	f := Start(t, Options{})
	if resp := get(t, f, "/aquarium/v1/describe", nil); resp.StatusCode != 400 || errorCode(body(t, resp)) != "PROTOCOL_UNSUPPORTED" {
		t.Fatalf("describe without headers: %d", resp.StatusCode)
	}
	reg, err := serviceclient.HaepariObserverRegistration(f.Registration(DefaultInstallation))
	if err != nil {
		t.Fatal(err)
	}
	c, err := serviceclient.Connect(t.Context(), reg)
	if err != nil {
		t.Fatal(err)
	}
	c.CloseIdleConnections()
	for _, call := range f.Calls()[1:] {
		if call.Header.Get("X-Haepari-Protocol") != protocol || call.Header.Get("X-Haepari-Protocol-Min") != "1" {
			t.Fatalf("Gul call without protocol headers: %+v", call)
		}
	}
	f.SetInstallation("other")
	if _, err := serviceclient.Connect(t.Context(), reg); err == nil {
		t.Fatal("installation mismatch connected")
	}
	f.DescribeStatus(400, "PROTOCOL_UNSUPPORTED")
	if resp := get(t, f, "/aquarium/v1/describe", protocolHeaders); resp.StatusCode != 400 {
		t.Fatalf("describe status: %d", resp.StatusCode)
	}
	f.DropDescribe()
	if resp := get(t, f, "/aquarium/v1/describe", protocolHeaders); resp.StatusCode != 404 || resp.Header.Get("Content-Type") == "application/json" {
		t.Fatalf("dropped describe: %d", resp.StatusCode)
	}
	if resp := get(t, f, "/v1/jobs/job-auto/logs", protocolHeaders); !strings.Contains(string(must(io.ReadAll(resp.Body))), ForbiddenCanary) ||
		f.RequestCount("logs") != 1 {
		t.Fatal("forbidden route is not observable")
	}
	before, err := os.Stat(f.Socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Restart(); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(f.Socket)
	if err != nil || os.SameFile(before, after) {
		t.Fatalf("restart kept the socket inode: %v", err)
	}
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func TestFixtureReadsPagingAndAudit(t *testing.T) {
	f := Start(t, Options{})
	first := body(t, get(t, f, "/v1/resources?limit=1", protocolHeaders))["data"].(map[string]any)
	cursor, _ := first["next_cursor"].(string)
	if first["more"] != true || cursor == "" || len(first["resources"].([]any)) != 1 {
		t.Fatalf("first page: %v", first)
	}
	second := body(t, get(t, f, "/v1/resources?limit=1&cursor="+cursor, protocolHeaders))["data"].(map[string]any)
	if second["more"] != false || second["next_cursor"] != nil || second["resources"].([]any)[0].(map[string]any)["resource_id"] != "e26-lock" {
		t.Fatalf("second page: %v", second)
	}
	if resp := get(t, f, "/v1/jobs?cursor="+cursor, protocolHeaders); resp.StatusCode != 400 || errorCode(body(t, resp)) != "INVALID_REQUEST" {
		t.Fatal("foreign cursor accepted")
	}
	active := body(t, get(t, f, "/v1/jobs?active=1", protocolHeaders))["data"].(map[string]any)["jobs"].([]any)
	locks := body(t, get(t, f, "/v1/locks?active=1", protocolHeaders))["data"].(map[string]any)["requests"].([]any)
	if len(active) != 2 || len(locks) != 3 {
		t.Fatalf("filters: %d jobs, %d locks", len(active), len(locks))
	}
	// G-02 / G-03: locks.list rejects draft state=, jobs.list rejects active+state,
	// and attribution fields appear only when attribution=1 is requested.
	if resp := get(t, f, "/v1/locks?state=granted", protocolHeaders); resp.StatusCode != 400 || errorCode(body(t, resp)) != "INVALID_REQUEST" {
		t.Fatalf("draft locks state filter accepted: %d", resp.StatusCode)
	}
	if resp := get(t, f, "/v1/jobs?active=1&state=queued", protocolHeaders); resp.StatusCode != 400 || errorCode(body(t, resp)) != "INVALID_REQUEST" {
		t.Fatalf("active+state accepted: %d", resp.StatusCode)
	}
	// Empty state= means no filter, matching Haepari observer contract.
	emptyState := body(t, get(t, f, "/v1/jobs?active=1&state=", protocolHeaders))["data"].(map[string]any)["jobs"].([]any)
	if len(emptyState) != 2 {
		t.Fatalf("active=1&state= jobs = %d, want 2", len(emptyState))
	}
	// On inspect, unknown query keys are ignored while attribution is strictly validated.
	if resp := get(t, f, "/v1/jobs/job-auto?unknown=1&attribution=1", protocolHeaders); resp.StatusCode != 200 {
		t.Fatalf("inspect unknown query rejected: %d", resp.StatusCode)
	} else if got := body(t, resp)["data"].(map[string]any); got["suite"] != "unit" {
		t.Fatalf("inspect attribution=1 with unknown key: %v", got)
	}
	if resp := get(t, f, "/v1/jobs/job-auto?attribution=0", protocolHeaders); resp.StatusCode != 400 || errorCode(body(t, resp)) != "INVALID_REQUEST" {
		t.Fatalf("inspect bad attribution accepted: %d", resp.StatusCode)
	}
	if _, has := active[0].(map[string]any)["suite"]; has {
		t.Fatalf("jobs.list returned suite without attribution=1: %v", active[0])
	}
	withAttr := body(t, get(t, f, "/v1/jobs?active=1&attribution=1", protocolHeaders))["data"].(map[string]any)["jobs"].([]any)
	if withAttr[0].(map[string]any)["suite"] != "integration" {
		t.Fatalf("jobs.list omitted suite with attribution=1: %v", withAttr[0])
	}
	// G-09: jobs.list active=1 covers every non-finished state (e.g. awaiting_manual).
	f.Update(func(s *State) { s.Jobs[1]["receipt"].(map[string]any)["job_state"] = "awaiting_manual" })
	activeManual := body(t, get(t, f, "/v1/jobs?active=1", protocolHeaders))["data"].(map[string]any)["jobs"].([]any)
	if len(activeManual) != 2 {
		t.Fatalf("active=1 missed awaiting_manual: %d", len(activeManual))
	}
	if resp := get(t, f, "/v1/jobs/missing-job", protocolHeaders); resp.StatusCode != 404 {
		t.Fatalf("missing job: %d", resp.StatusCode)
	}
	f.Fail("locks.list", "RECOVERY_BLOCKED")
	if resp := get(t, f, "/v1/locks", protocolHeaders); resp.StatusCode != 409 || errorCode(body(t, resp)) != "RECOVERY_BLOCKED" {
		t.Fatalf("recovery blocked: %d", resp.StatusCode)
	}
	f.Fail("locks.list", "STORAGE_UNAVAILABLE")
	if resp := get(t, f, "/v1/locks", protocolHeaders); resp.StatusCode != 503 || errorCode(body(t, resp)) != "STORAGE_UNAVAILABLE" {
		t.Fatalf("failure: %d", resp.StatusCode)
	}
	f.Fail("locks.list", "")

	audited := map[string]string{"Aquarium-Origin": "local"}
	for name, value := range protocolHeaders {
		audited[name] = value
	}
	_, generation := f.Marker()
	get(t, f, "/v1/locks", audited)
	if _, now := f.Marker(); now != generation {
		t.Fatal("an audited read advanced the generation")
	}
	f.SetAuditAdvances(true)
	get(t, f, "/v1/locks", audited)
	if _, now := f.Marker(); now != generation+1 {
		t.Fatal("AuditAdvances did not advance the generation")
	}
}

func TestFixtureWait(t *testing.T) {
	const epoch1 = "00000000000000000000000000000001"
	const epoch2 = "00000000000000000000000000000002"
	f := Start(t, Options{})
	env := body(t, get(t, f, "/v1/changes/wait?after=none&timeout=0s", protocolHeaders))
	marker, _ := env["data"].(map[string]any)
	if env["schema"] != envelopeSchema || env["operation"] != "changes.wait" || env["ok"] != true ||
		marker["epoch"] != epoch1 || marker["generation"] != float64(0) || len(marker) != 2 {
		t.Fatalf("probe: %v", env)
	}
	f.ResetMaxWaits()
	done := make(chan map[string]any, 1)
	go func() {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://haepari/v1/changes/wait?after="+epoch1+":0&timeout=10s", nil)
		for name, value := range protocolHeaders {
			req.Header.Set(name, value)
		}
		resp, err := client(f).Do(req)
		if err != nil {
			done <- nil
			return
		}
		defer resp.Body.Close()
		var doc map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&doc)
		done <- doc
	}()
	deadline := time.Now().Add(5 * time.Second)
	for f.MaxWaits() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	f.Advance()
	if got := <-done; got["data"].(map[string]any)["generation"] != float64(1) || f.MaxWaits() != 1 {
		t.Fatalf("wait: %v max=%d", got, f.MaxWaits())
	}
	f.RotateEpoch()
	if got := body(t, get(t, f, "/v1/changes/wait?after="+epoch1+":1&timeout=1s", protocolHeaders)); got["data"].(map[string]any)["epoch"] != epoch2 {
		t.Fatalf("rotated: %v", got)
	}
	if resp := get(t, f, "/v1/changes/wait?after=none", protocolHeaders); resp.StatusCode != 200 {
		t.Fatalf("omitted timeout rejected: %d", resp.StatusCode)
	}
	if resp := get(t, f, "/v1/changes/wait?after=bad&timeout=1s", protocolHeaders); resp.StatusCode != 400 {
		t.Fatalf("bad marker: %d", resp.StatusCode)
	}
	if resp := get(t, f, "/v1/changes/wait?after="+epoch2+":00&timeout=1s", protocolHeaders); resp.StatusCode != 400 {
		t.Fatalf("leading-zero generation accepted: %d", resp.StatusCode)
	}
	if resp := get(t, f, "/v1/changes/wait?after="+epoch2+":99&timeout=1s", protocolHeaders); resp.StatusCode != 400 {
		t.Fatalf("future generation accepted: %d", resp.StatusCode)
	}
}

func TestFixtureFollowGolden(t *testing.T) {
	f := Start(t, Options{HeartbeatInterval: time.Hour})
	f.Purge("job-manual", 5)
	resp := get(t, f, "/v1/jobs/job-manual/events?after=5&follow=1", protocolHeaders)
	reader := bufio.NewReader(resp.Body)
	var got []byte
	line := must(reader.ReadBytes('\n'))
	got = append(got, line...)
	f.Update(func(s *State) {
		job := s.Jobs[1]["receipt"].(map[string]any)
		job["job_state"], job["verdict"], job["event_cursor"] = "finished", "passed", 8
		s.Events["job-manual"] = append(s.Events["job-manual"], map[string]any{"cursor": 8, "job_id": "job-manual", "kind": "finished",
			"payload": map[string]any{"verdict": "passed", "cleanup_outcome": "clean", "reason": "done", "grant_id": "canary-grant-id"}})
	})
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, rest...)
	want, err := os.ReadFile("testdata/follow.ndjson")
	if err != nil || string(got) != string(want) {
		t.Fatalf("follow records differ from testdata/follow.ndjson:\n%s", got)
	}
}

func TestFixtureFollowFaults(t *testing.T) {
	f := Start(t, Options{})
	f.FailOpen("job-auto", "NOT_FOUND")
	if resp := get(t, f, "/v1/jobs/job-auto/events?after=4&follow=1", protocolHeaders); resp.StatusCode != 404 {
		t.Fatalf("FailOpen: %d", resp.StatusCode)
	}
	if resp := get(t, f, "/v1/jobs/job-auto/events?after=4&follow=1", protocolHeaders); resp.Header.Get("Content-Type") != "application/x-ndjson" {
		t.Fatal("FailOpen was not one-shot")
	}
	if resp := get(t, f, "/v1/jobs/job-auto/events?after=7", protocolHeaders); resp.StatusCode != 400 || errorCode(body(t, resp)) != "INVALID_REQUEST" {
		t.Fatal("a foreign cursor was accepted")
	}

	manual := stream{t, bufio.NewReader(get(t, f, "/v1/jobs/job-manual/events?after=0&follow=1", protocolHeaders).Body)}
	if record := manual.next(); record["type"] != "page" || record["cursor"] != float64(6) {
		t.Fatalf("first page: %v", record)
	}
	f.Fail("events", "STORAGE_UNAVAILABLE")
	if record := manual.next(); record["type"] != "error" || errorCode(record) != "STORAGE_UNAVAILABLE" ||
		record["error"].(map[string]any)["retry"] != "reconcile" {
		t.Fatalf("error record: %v", record)
	}
	f.Fail("events", "")

	queued := get(t, f, "/v1/jobs/job-queued/events?follow=1", protocolHeaders)
	reader := stream{t, bufio.NewReader(queued.Body)}
	if record := reader.next(); record["type"] != "page" {
		t.Fatalf("queued page: %v", record)
	}
	f.DropStream("job-queued")
	for {
		if _, err := reader.reader.ReadBytes('\n'); err != nil {
			break
		}
	}

	f.Update(func(s *State) { s.Jobs[0]["receipt"].(map[string]any)["result_status"] = "unavailable" })
	if resp := get(t, f, "/v1/jobs/job-auto/events", protocolHeaders); resp.StatusCode != 400 || errorCode(body(t, resp)) != "RESULT_UNAVAILABLE" {
		t.Fatal("tombstone did not answer RESULT_UNAVAILABLE")
	}
}
