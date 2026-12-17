package serviceclient

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

func TestLoopbackSSEAndNDJSONStreams(t *testing.T) {
	f := fixture(t, domain.ToolSorage, nil,
		contracts.EventSource{Mode: "sse", Scope: "resource", Path: "/sessions/{session}/events", ResyncEvent: "refresh_required"},
		contracts.EventSource{Mode: "ndjson", Scope: "tool", Path: "/follow"},
	)
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/sessions/a%2Fb/events":
			if r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Last-Event-ID") != "prior-9" {
				t.Error("SSE resume headers missing")
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			_, _ = io.WriteString(w, ": keepalive\r\n\r\nevent: heartbeat\rdata: {}\r\r"+
				"id: next-10\r\ndata: first line\r\ndata: second line\r\n\r\n"+
				"event: heartbeat\ndata: {}\n\n"+
				"event: refresh_required\ndata: {}\n\nevent: heartbeat\n\n")
		case "/follow":
			if r.Header.Get("Accept") != "application/x-ndjson" {
				t.Error("NDJSON Accept missing")
			}
			w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
			if r.URL.Query().Has("error") {
				_, _ = io.WriteString(w, `{"type":"error","error":{"code":"fixture"}}`+"\n")
				return
			}
			_, _ = io.WriteString(w, `{"type":"page","records":[1]}
{"type":"heartbeat"}
{"type":"resync","records":[]}
{"type":"end"}
`)
		default:
			t.Errorf("unexpected path %s", r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	})
	b.AllowedEventPaths = []string{"/sessions/{session}/events", "/follow"}
	c := connectFixture(t, f)
	ctx := testContext(t)
	events := c.Events()
	events[0].ResyncEvent = "modified by caller"
	input := Request{Params: map[string]string{"session": "a/b"}, TrustedHeader: http.Header{"LAST-EVENT-ID": {"wrong"}}}
	sse, err := c.OpenSSE(ctx, 0, input, "prior-9")
	if err != nil {
		t.Fatal(err)
	}
	defer sse.Close()
	for _, want := range []SSEEvent{
		{ID: "prior-9", Type: "heartbeat", Data: "{}"},
		{ID: "next-10", HasID: true, Type: "message", Data: "first line\nsecond line"},
		{ID: "next-10", Type: "heartbeat", Data: "{}"},
		{Type: "refresh_required", Data: "{}", Resync: true},
		{Type: "heartbeat"},
	} {
		got, err := sse.Next()
		if err != nil || got != want {
			t.Fatalf("SSE = %+v, err=%v, want %+v", got, err, want)
		}
	}
	if _, err := sse.Next(); err != io.EOF {
		t.Fatalf("SSE final Next = %v", err)
	}

	nd, err := c.OpenNDJSON(ctx, 1, Request{})
	if err != nil {
		t.Fatal(err)
	}
	defer nd.Close()
	for _, want := range []NDJSONRecordType{NDJSONPage, NDJSONHeartbeat, NDJSONResync, NDJSONEnd} {
		record, err := nd.Next()
		if err != nil || record.Type != want || record.Resync() != (want == NDJSONResync) || !json.Valid(record.Raw) {
			t.Fatalf("record=%+v err=%v want=%s", record, err, want)
		}
	}
	if _, err := nd.Next(); err != io.EOF {
		t.Fatalf("NDJSON final Next = %v", err)
	}

	ndError, err := c.OpenNDJSON(ctx, 1, Request{Query: url.Values{"error": {"1"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ndError.Close()
	record, err := ndError.Next()
	if err != nil || record.Type != NDJSONError || !strings.Contains(string(record.Raw), `"code":"fixture"`) {
		t.Fatalf("error record=%+v err=%v", record, err)
	}
	if _, err := ndError.Next(); err != io.EOF {
		t.Fatalf("NDJSON after terminal error = %v", err)
	}
}

func TestLoopbackEventResponseChecks(t *testing.T) {
	f := fixture(t, domain.ToolSorage, nil,
		contracts.EventSource{Mode: "sse", Scope: "tool", Path: "/sse", ResyncEvent: "reset"},
		contracts.EventSource{Mode: "ndjson", Scope: "tool", Path: "/ndjson"},
	)
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("bad_status") {
			w.Header().Set("Content-Type", r.Header.Get("Accept"))
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
	})
	b.AllowedEventPaths = []string{"/sse", "/ndjson"}
	c := connectFixture(t, f)
	ctx := testContext(t)
	for _, tc := range []struct {
		query url.Values
		want  string
	}{
		{nil, "Content-Type"},
		{url.Values{"bad_status": {"1"}}, "503"},
	} {
		in := Request{Query: tc.query}
		if stream, err := c.OpenSSE(ctx, 0, in, ""); stream != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("SSE = %v, %v, want %q", stream, err, tc.want)
		}
		if stream, err := c.OpenNDJSON(ctx, 1, in); stream != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("NDJSON = %v, %v, want %q", stream, err, tc.want)
		}
	}
}

func TestLoopbackPollAndWait(t *testing.T) {
	poll := contracts.EventSource{Mode: "poll", Scope: "tool", Operation: "list", Marker: "updatedSince"}
	wait := contracts.EventSource{Mode: "wait", Scope: "resource", Path: "/jobs/{job}/wait"}
	jsonWait := contracts.EventSource{Mode: "wait", Scope: "tool", Operation: "wait-json"}
	blockingWait := operation("wait-json", "POST", "/wait-json", "read")
	blockingWait.Blocking = true
	f := fixture(t, domain.ToolSorage, []contracts.Operation{
		operation("list", "GET", "/items", "read"), blockingWait,
	}, poll, wait, jsonWait)
	f.reg.WaitEncodings = map[contracts.EventSource]WaitEncoding{
		wait: func(after ChangeMarker, timeout time.Duration) (url.Values, []byte, error) {
			return url.Values{
				"after":   {after.Epoch + ":" + strconv.FormatUint(after.Generation, 10)},
				"timeout": {strconv.FormatInt(timeout.Milliseconds(), 10)},
			}, nil, nil
		},
		jsonWait: func(after ChangeMarker, timeout time.Duration) (url.Values, []byte, error) {
			raw, err := json.Marshal(map[string]any{"after": after, "timeout_ms": timeout.Milliseconds()})
			return nil, raw, err
		},
	}
	f.reg.WaitPolicies = map[contracts.EventSource]WaitPolicy{
		wait: {MaxTimeout: 2 * time.Second, Probe: func(after ChangeMarker, timeout time.Duration) (url.Values, []byte, error) {
			if after != (ChangeMarker{}) || timeout != 0 {
				t.Fatalf("incorrect probe arguments: %+v %v", after, timeout)
			}
			return url.Values{"after": {"none"}, "timeout": {"0"}}, nil, nil
		}},
	}
	b := loopbackFixture(t, f, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/api/v1/items":
			if r.Method != "GET" || r.URL.Query().Get("updatedSince") != "rev:7/+" || r.URL.Query().Get("scope") != "shown" {
				t.Errorf("poll request %s", requestURI(r))
			}
			_, _ = io.WriteString(w, `{"items":[]}`)
		case "/jobs/job%2F42/wait":
			query := r.URL.Query()
			normal := query.Get("timeout") == "1500" && strings.HasSuffix(query.Get("after"), ":7")
			probe := query.Get("timeout") == "0" && query.Get("after") == "none"
			if r.Method != "GET" || !normal && !probe {
				t.Errorf("query wait request %s", requestURI(r))
			}
			_, _ = io.WriteString(w, `{"epoch":"epoch-2","generation":0}`)
		case "/api/v1/wait-json":
			var doc struct {
				After   ChangeMarker `json:"after"`
				Timeout int64        `json:"timeout_ms"`
			}
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" ||
				json.NewDecoder(r.Body).Decode(&doc) != nil ||
				doc.After != (ChangeMarker{Epoch: "epoch-1", Generation: 7}) || doc.Timeout != 1500 {
				t.Errorf("wrong JSON wait request: %+v", doc)
			}
			_, _ = io.WriteString(w, `{"epoch":"epoch-2"}`)
		default:
			t.Errorf("unexpected request %s", requestURI(r))
			http.NotFound(w, r)
		}
	})
	b.AllowedOperationIDs = []string{"list", "wait-json"}
	b.AllowedOperationClasses = []string{"read"}
	b.AllowedEventPaths = []string{"/items", "/jobs/{job}/wait", "/wait-json"}
	c := connectFixture(t, f)
	ctx := testContext(t)
	input := Request{Query: url.Values{"scope": {"shown"}, "updatedSince": {"wrong"}}}
	resp, err := c.Poll(ctx, 0, input, "rev:7/+")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || input.Query.Get("updatedSince") != "wrong" {
		t.Fatal("wrong poll response or mutated caller query")
	}
	params := map[string]string{"job": "job/42"}
	marker, err := c.Wait(ctx, 1, params, ChangeMarker{Epoch: "epoch-1", Generation: 7}, 1500*time.Millisecond)
	if err != nil || marker.ChangeMarker != (ChangeMarker{Epoch: "epoch-2", Generation: 0}) || !marker.EpochChanged {
		t.Fatalf("wait=%+v err=%v", marker, err)
	}
	if _, err := c.Wait(ctx, 1, params, ChangeMarker{Epoch: "epoch-2", Generation: 7}, 1500*time.Millisecond); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("wait accepted generation regression: %v", err)
	}
	for _, timeout := range []time.Duration{-time.Second, 0, 2*time.Second + 1} {
		if _, err := c.Wait(ctx, 1, params, ChangeMarker{Epoch: "epoch-1", Generation: 7}, timeout); !errors.Is(err, ErrOperation) {
			t.Fatalf("wait accepted out-of-range timeout %s: %v", timeout, err)
		}
	}
	if _, err := c.Wait(ctx, 1, params, ChangeMarker{}, time.Second); !errors.Is(err, ErrOperation) {
		t.Fatalf("normal wait accepted no marker: %v", err)
	}
	if _, err := c.ProbeWait(ctx, 2, Request{}); !errors.Is(err, ErrOperation) {
		t.Fatalf("unregistered zero-timeout probe was accepted: %v", err)
	}
	got, err := c.ProbeWait(ctx, 1, Request{Params: params})
	if err != nil || got != (ChangeMarker{Epoch: "epoch-2"}) {
		t.Fatalf("registered probe = %+v %v", got, err)
	}
	if _, err := c.Wait(ctx, 2, nil, ChangeMarker{Epoch: "epoch-1", Generation: 7}, 1500*time.Millisecond); err == nil {
		t.Fatal("wait accepted marker without generation")
	}
	if _, err := c.Poll(ctx, 1, Request{}, ""); !errors.Is(err, ErrOperation) {
		t.Errorf("poll called wrong event mode: %v", err)
	}
	if f.requests.Load() != 7 {
		t.Fatalf("sent %d requests, want 7", f.requests.Load())
	}
}

func TestUnitInvalidEventBindings(t *testing.T) {
	c := Client{operations: map[string]contracts.Operation{
		"write":    operation("write", "GET", "/write", "read_with_effect"),
		"blocking": {Method: "GET", Path: "/wait", Class: "read", Blocking: true},
		"read":     operation("read", "GET", "/read", "read"),
	}}
	for _, source := range []contracts.EventSource{
		{Mode: "poll", Scope: "tool", Operation: "write", Marker: "revision"},
		{Mode: "poll", Scope: "tool", Operation: "blocking", Marker: "revision"},
		{Mode: "poll", Scope: "tool", Operation: "read"},
		{Mode: "poll", Scope: "tool", Path: "/direct", Marker: "revision"},
		{Mode: "poll", Scope: "tool", Operation: "unbound", Marker: "revision"},
		{Mode: "ndjson", Scope: "resource", Path: "/missing-template"},
		{Mode: "wait", Scope: "tool", Path: "/wait-without-encoding"},
	} {
		if err := c.bindEvents([]contracts.EventSource{source}, nil); !errors.Is(err, contracts.ErrIncompatible) {
			t.Errorf("invalid event %+v: %v", source, err)
		}
	}
}

func TestUnitEventFrameLimitsAndIncompleteRecords(t *testing.T) {
	for _, raw := range []string{
		"data: " + strings.Repeat("a", MaxEventFrameBytes) + "\n\n",
		strings.Repeat("data: "+strings.Repeat("a", 255)+"\n", MaxEventFrameBytes/255) + "\n",
	} {
		scanner := eventScanner(strings.NewReader(raw))
		scanner.Split(scanSSELine)
		sse := &SSEStream{lines: scanner}
		if _, err := sse.Next(); !errors.Is(err, ErrPayloadTooLarge) {
			t.Errorf("oversized SSE = %v", err)
		}
	}
	incomplete := &SSEStream{lines: eventScanner(strings.NewReader("id: 2\ndata: truncated\n"))}
	incomplete.lines.Split(scanSSELine)
	if _, err := incomplete.Next(); err != io.EOF || incomplete.lastID != "" {
		t.Errorf("incomplete SSE changed resume marker: %q, %v", incomplete.lastID, err)
	}
	oversize := &NDJSONStream{lines: eventScanner(strings.NewReader(strings.Repeat("x", MaxEventFrameBytes+1) + "\n"))}
	if _, err := oversize.Next(); !errors.Is(err, ErrPayloadTooLarge) {
		t.Errorf("oversized NDJSON = %v", err)
	}
	broken := &NDJSONStream{lines: eventScanner(strings.NewReader(`{"type":"page"}` + "\n"))}
	if _, err := broken.Next(); err != nil {
		t.Fatal(err)
	}
	if _, err := broken.Next(); err != io.ErrUnexpectedEOF {
		t.Errorf("NDJSON without terminal record = %v", err)
	}
}

func TestDecodeChangeMarkerStrictPair(t *testing.T) {
	for _, raw := range []string{
		`{}`, `[]`, `null`, `{"epoch":"e1"}`, `{"generation":1}`,
		`{"epoch":"","generation":0}`, `{"epoch":null,"generation":0}`,
		`{"epoch":"e1","epoch":"e2","generation":0}`, `{"epoch":"e1","generation":0,"generation":1}`,
		`{"epoch":"e1","generation":0,"extra":0}`, `{"Epoch":"e1","generation":0}`,
		`{"epoch":"e1","generation":-1}`, `{"epoch":"e1","generation":1.0}`,
		`{"epoch":"e1","generation":1e0}`, `{"epoch":"e1","generation":"1"}`,
		`{"epoch":"e1","generation":null}`, `{"epoch":"e1","generation":18446744073709551616}`,
		`{"epoch":"e1","generation":0} {}`,
	} {
		if got, err := DecodeChangeMarker([]byte(raw)); !errors.Is(err, contracts.ErrIncompatible) {
			t.Errorf("accepted %s as %+v: %v", raw, got, err)
		}
	}
	for _, tc := range []struct {
		raw  string
		want uint64
	}{
		{`{"generation":0,"epoch":"e1"}`, 0},
		{`{"epoch":"e1","generation":18446744073709551615}`, ^uint64(0)},
	} {
		got, err := ReadChangeMarker(strings.NewReader(tc.raw))
		if err != nil || got != (ChangeMarker{Epoch: "e1", Generation: tc.want}) {
			t.Errorf("baseline %s: %+v %v", tc.raw, got, err)
		}
	}
}

func TestWaitOperationMustBeBlocking(t *testing.T) {
	source := contracts.EventSource{Mode: "wait", Scope: "tool", Operation: "read"}
	encodings := map[contracts.EventSource]WaitEncoding{
		source: func(ChangeMarker, time.Duration) (url.Values, []byte, error) { return nil, nil, nil },
	}
	op := operation("read", "GET", "/changes", "read")
	c := Client{operations: map[string]contracts.Operation{"read": op}}
	if err := c.bindEvents([]contracts.EventSource{source}, encodings); !errors.Is(err, contracts.ErrIncompatible) {
		t.Fatalf("nonblocking wait: %v", err)
	}
	op.Blocking = true
	c.operations["read"] = op
	if err := c.bindEvents([]contracts.EventSource{source}, encodings); err != nil {
		t.Fatalf("blocking wait: %v", err)
	}
}
