package fanin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/domain"
)

const (
	faninMulgaeRun1    = "r_0190f000-0000-7000-8000-000000000001"
	faninMulgaeRun2    = "r_0190f000-0000-7000-8000-000000000002"
	faninMulgaeSession = "s_0190f000-0000-7000-8000-000000000003"
)

var faninMulgaeReceipt = "sha256:" + strings.Repeat("a", 64)

func faninMulgaeErrors() []contracts.ErrorEntry {
	entry := func(code string, exit int, class contracts.ActionClass) contracts.ErrorEntry {
		retry := class == contracts.ActionRetry
		return contracts.ErrorEntry{Code: code, ExitCode: &exit, ActionClass: class, Retryable: &retry}
	}
	return []contracts.ErrorEntry{
		entry("run_not_found", 4, contracts.ActionTargetMissing),
		entry("project_binding_mismatch", 5, contracts.ActionRefresh),
		entry("artifact_unavailable", 7, contracts.ActionUnavailable),
		entry("security_rejected", 8, contracts.ActionFixRequest),
		entry("store_repair", 9, contracts.ActionOperatorRepair),
		entry("contract_drift", 10, contracts.ActionIncompatible),
		entry("no_reviews", 11, contracts.ActionEmpty),
		entry("project_denied", 12, contracts.ActionDenied),
		entry("foreign_project", 13, contracts.ActionTargetIncompatible),
		entry("interrupted", 130, contracts.ActionRetry),
	}
}

func faninMulgaeRead(t *testing.T, id, revision, data string) clirunner.Result {
	t.Helper()
	schema := contracts.MulgaeReadBinding(id)
	body := fmt.Sprintf(`{"schema":%q,"tool_version":"v0.2.0","source":{"revision":%q},"data":%s}`, schema, revision, data)
	read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: contracts.ProfileAquarium,
		ToolVersion: "v0.2.0", Schemas: []string{schema}, Remote: true, Errors: faninMulgaeErrors()},
		contracts.ReadInput{Body: []byte(body), ExitCode: new(0)})
	if err != nil {
		t.Fatal(err)
	}
	return clirunner.Result{Read: read, Snapshot: clirunner.Snapshot{Data: read.LocalData(), FetchedAt: time.Now()}}
}

func faninMulgaeFailure(t *testing.T, code string) clirunner.Result {
	t.Helper()
	exit := 0
	for _, entry := range faninMulgaeErrors() {
		if entry.Code == code {
			exit = *entry.ExitCode
		}
	}
	body := fmt.Sprintf(`{"schema":"mulgae.error/v1","tool_version":"v0.2.0","error":{"code":%q,"retryable":false}}`, code)
	read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: "status", Profile: contracts.ProfileAquarium,
		ToolVersion: "v0.2.0", Schemas: []string{contracts.MulgaeReadBinding("status")}, Remote: true, Errors: faninMulgaeErrors()},
		contracts.ReadInput{Body: []byte(body), ExitCode: &exit})
	if err != nil {
		t.Fatal(err)
	}
	return clirunner.Result{Read: read}
}

// faninMulgaeStatus is a status document. A terminal publication sets the
// fields the Gul receipt rule needs.
func faninMulgaeStatus(t *testing.T, run, state string) clirunner.Result {
	t.Helper()
	revision := "rev-" + state
	kind := "diagnostic_status_read"
	extra := ""
	if mulgaeTerminalState(state) {
		revision, kind, extra = faninMulgaeReceipt, "status_read", `,"diagnostic_only":false,"publication_status":"committed"`
	}
	return faninMulgaeRead(t, "status", revision, fmt.Sprintf(
		`{"kind":%q,"run_id":%q,"run_state":%q,"reasons":[{"code":"R","message":"PRIVATE local reason"}]%s}`, kind, run, state, extra))
}

func faninMulgaeTerminalReads(t *testing.T, run string) map[string]clirunner.Result {
	return map[string]clirunner.Result{
		"inspect": faninMulgaeRead(t, "inspect", faninMulgaeReceipt, fmt.Sprintf(
			`{"kind":"review_inspected","run_id":%q,"run_state":"completed","findings":[],"returned_count":0}`, run)),
		"findings": faninMulgaeRead(t, "findings", faninMulgaeReceipt, `{"kind":"findings_listed","findings":[],"returned_count":0}`),
	}
}

func faninMulgaeSource(id, review string) Source {
	source := Source{Key: Key{Tool: domain.ToolMulgae, Stream: id, Resource: "ws"}, Mode: "poll", CLIRead: id, Remote: true,
		DataKey: "mulgae.runs", Mulgae: &MulgaeSource{}}
	if id == "status" {
		source.DataKey, source.Resource = "mulgae.status", "ws\x00"+review
	}
	return source
}

func reviewViewer(origin Origin, review string) Viewer {
	return Viewer{Tool: domain.ToolMulgae, Origin: origin, PrincipalRef: "owner", Workspace: "ws", Review: review}
}

func TestMulgaeCadenceMatchesStoreFloors(t *testing.T) {
	for _, id := range []string{"status", "runs list"} {
		if interval, _ := cadence(Source{Key: Key{Tool: domain.ToolMulgae}, CLIRead: id}, true); interval != clirunner.MulgaeFloor(id) {
			t.Fatalf("%s cadence %s, floor %s", id, interval, clirunner.MulgaeFloor(id))
		}
	}
}

func TestMulgaeSourceValidity(t *testing.T) {
	read := func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
		return clirunner.Result{}, nil
	}
	terminal := func(context.Context, string, bool, func(context.Context) bool) map[string]clirunner.Result {
		return nil
	}
	valid := faninMulgaeSource("status", faninMulgaeRun1)
	valid.Mulgae = &MulgaeSource{Read: read, Terminal: terminal}
	if !valid.valid() {
		t.Fatal("status source rejected")
	}
	for name, change := range map[string]func(*Source){
		"no store": func(s *Source) { s.Mulgae = nil },
		"no read":  func(s *Source) { s.Mulgae = &MulgaeSource{Terminal: terminal} },
		"generic read": func(s *Source) {
			s.Read = func(context.Context, string) (Observation, error) { return Observation{}, nil }
		},
		"stream":            func(s *Source) { s.Mode = "sse" },
		"unpollable":        func(s *Source) { s.CLIRead = "inspect" },
		"terminal on list":  func(s *Source) { s.CLIRead, s.Stream = "runs list", "runs list" },
		"other tool binder": func(s *Source) { s.Tool = domain.ToolGaori },
	} {
		source := valid
		source.Mulgae = &MulgaeSource{Read: read, Terminal: terminal}
		change(&source)
		if source.valid() {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestMulgaeReviewGateBusyAndTerminalOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var first, second, terminals atomic.Int32
		var fetched atomic.Bool
		one := faninMulgaeSource("status", faninMulgaeRun1)
		one.Mulgae.Read = func(ctx context.Context, authorize func(context.Context) bool) (clirunner.Result, error) {
			if !authorize(ctx) {
				return clirunner.Result{}, clirunner.ErrDemand
			}
			if first.Add(1) == 1 {
				return faninMulgaeStatus(t, faninMulgaeRun1, "running"), nil
			}
			return faninMulgaeStatus(t, faninMulgaeRun1, "completed"), nil
		}
		one.Mulgae.Terminal = func(ctx context.Context, receipt string, fetch bool, authorize func(context.Context) bool) map[string]clirunner.Result {
			terminals.Add(1)
			if receipt != faninMulgaeReceipt || !fetch || !authorize(ctx) {
				t.Errorf("terminal receipt=%q fetch=%v", receipt, fetch)
			}
			fetched.Store(true)
			return faninMulgaeTerminalReads(t, faninMulgaeRun1)
		}
		two := faninMulgaeSource("status", faninMulgaeRun2)
		two.Mulgae.Read = func(ctx context.Context, _ func(context.Context) bool) (clirunner.Result, error) {
			second.Add(1)
			return faninMulgaeStatus(t, faninMulgaeRun2, "running"), nil
		}
		b := New(func(_ context.Context, v Viewer, _ domain.ToolID) ([]Source, error) {
			if v.Review == faninMulgaeRun1 {
				return []Source{one}, nil
			}
			return []Source{two}, nil
		}, nil)
		defer b.Close()
		viewerOne := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Visible, "")
		if frame := nextFrame(t, viewerOne, "snapshot"); frame.State != "current" || frame.Data["run_state"] != "running" || frame.ObservedAt == nil {
			t.Fatalf("first status frame %+v", frame)
		}
		viewerTwo := subscribe(t, b, reviewViewer(Remote, faninMulgaeRun2), Visible, "")
		if frame := nextFrame(t, viewerTwo, "snapshot"); frame.Source != "mulgae.status" || frame.State != "busy" || frame.Data != nil {
			t.Fatalf("gated review frame %+v", frame)
		}
		time.Sleep(9 * time.Second)
		synctest.Wait()
		if calls, gated, published := first.Load(), second.Load(), terminals.Load(); calls != 1 || gated != 0 || published != 0 {
			t.Fatalf("status polled too soon or in parallel: %d/%d/%d", calls, gated, published)
		}
		time.Sleep(time.Second)
		if frame := nextFrame(t, viewerOne, "snapshot"); frame.Data["run_state"] != "completed" || frame.Data["publication_receipt"] != faninMulgaeReceipt {
			t.Fatalf("terminal status frame %+v", frame)
		}
		for _, source := range []string{"mulgae.inspect", "mulgae.findings"} {
			if frame := nextFrame(t, viewerOne, "event"); frame.Source != source || frame.State != "current" || frame.Data == nil {
				t.Fatalf("terminal read frame %+v, want %s", frame, source)
			}
		}
		// The gate releases the slot and the second review starts.
		if frame := nextFrame(t, viewerTwo, "snapshot"); frame.State != "current" || frame.Data["run_state"] != "running" {
			t.Fatalf("admitted review frame %+v", frame)
		}
		if data := nextFrameData(t, viewerTwo); data["run_id"] != faninMulgaeRun2 {
			t.Fatalf("remote status DTO %v", data)
		}
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if calls, published := first.Load(), terminals.Load(); calls != 2 || published != 1 || !fetched.Load() {
			t.Fatalf("terminal node kept polling or fetched twice: %d/%d", calls, published)
		}
	})
}

// nextFrameData returns the remote projection of the stored review 2 status
// and checks that it drops the local reason text.
func nextFrameData(t *testing.T, s *Subscription) map[string]any {
	t.Helper()
	s.broker.mu.Lock()
	defer s.broker.mu.Unlock()
	for key, cached := range s.broker.tool(domain.ToolMulgae).snapshots {
		if strings.HasSuffix(key.Resource, faninMulgaeRun2) && cached.value.Read != nil {
			data, err := contracts.EventReadData(*cached.value.Read, true)
			if err != nil {
				t.Fatal(err)
			}
			if reasons, _ := data["reasons"].([]any); len(reasons) != 0 {
				if row, _ := reasons[0].(map[string]any); row["message"] != nil {
					t.Fatalf("remote status DTO kept a local reason: %v", data)
				}
			}
			return data
		}
	}
	t.Fatal("no cached review 2 status")
	return nil
}

func TestMulgaeOutcomeTable(t *testing.T) {
	for _, tc := range []struct {
		code, read string
		state      string
		stale      bool
		next       time.Duration // 0 means the node stops.
	}{
		{"run_not_found", "status", "target_missing", false, 0},
		{"foreign_project", "status", "target_incompatible", false, 0},
		{"project_binding_mismatch", "status", "unavailable", false, 0},
		{"security_rejected", "status", "unavailable", false, 0},
		{"project_denied", "status", "unavailable", false, 0},
		{"run_not_found", "runs list", "target_missing", false, 60 * time.Second},
		{"project_binding_mismatch", "runs list", "unavailable", false, 60 * time.Second},
		{"artifact_unavailable", "status", "stale", true, 20 * time.Second},
		{"interrupted", "status", "stale", true, 20 * time.Second},
		{"store_repair", "status", "unavailable", true, 60 * time.Second},
		{"no_reviews", "runs list", "empty", false, 30 * time.Second},
	} {
		t.Run(tc.read+" "+tc.code, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls atomic.Int32
				source := faninMulgaeSource(tc.read, faninMulgaeRun1)
				success := faninMulgaeStatus(t, faninMulgaeRun1, "running")
				if tc.read == "runs list" {
					success = faninMulgaeRead(t, "runs list", "rev", `{"runs":[],"omitted_count":0}`)
				}
				source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
					if calls.Add(1) == 1 && tc.stale {
						return success, nil
					}
					return faninMulgaeFailure(t, tc.code), nil
				}
				b := fixtureBroker(source)
				defer b.Close()
				sub := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
				first := nextFrame(t, sub, "snapshot")
				if tc.stale {
					if first.State != "current" {
						t.Fatalf("first frame %+v", first)
					}
					time.Sleep(clirunner.MulgaeFloor(tc.read))
					first = nextFrame(t, sub, "snapshot")
				}
				if first.State != tc.state || first.Error == nil || first.Error.Code != tc.code {
					t.Fatalf("outcome frame %+v", first)
				}
				if (first.Data != nil) != (tc.state == "stale") {
					t.Fatalf("stale data mismatch %+v", first)
				}
				before := calls.Load()
				if tc.next == 0 {
					time.Sleep(5 * time.Minute)
					synctest.Wait()
					if calls.Load() != before {
						t.Fatalf("stopped node polled again: %d", calls.Load())
					}
					return
				}
				time.Sleep(tc.next - time.Millisecond)
				synctest.Wait()
				if calls.Load() != before {
					t.Fatalf("polled before its back-off %s", tc.next)
				}
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if calls.Load() != before+1 {
					t.Fatalf("no poll after back-off %s: %d", tc.next, calls.Load())
				}
			})
		})
	}
}

func TestMulgaeIncompatibleQuarantinesTool(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		for _, failure := range []error{nil, contracts.ErrMulgaeCommandResult} {
			calls.Store(0)
			source := faninMulgaeSource("runs list", "")
			source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
				calls.Add(1)
				if failure != nil {
					return clirunner.Result{}, failure
				}
				return faninMulgaeFailure(t, "contract_drift"), nil
			}
			b := fixtureBroker(source)
			sub := subscribe(t, b, reviewViewer(Local, ""), Focused, "")
			nextFrame(t, sub, "resync")
			nextFrame(t, sub, "incompatible")
			time.Sleep(5 * time.Minute)
			synctest.Wait()
			if calls.Load() != 1 {
				t.Fatalf("%v: quarantined source polled again", failure)
			}
			b.Close()
		}
	})
}

func TestMulgaeCadenceErrorAndDemand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		var mu sync.Mutex
		var times []time.Duration
		start := time.Now()
		source := faninMulgaeSource("status", faninMulgaeRun1)
		source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
			mu.Lock()
			times = append(times, time.Since(start))
			mu.Unlock()
			switch calls.Add(1) {
			case 1:
				return clirunner.Result{}, &clirunner.CadenceError{RetryAfter: 25 * time.Second}
			case 2:
				return clirunner.Result{}, &clirunner.CadenceError{RetryAfter: 3 * time.Second}
			case 3:
				return clirunner.Result{}, clirunner.ErrDemand
			default:
				return faninMulgaeStatus(t, faninMulgaeRun1, "running"), nil
			}
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		mu.Lock()
		got := append([]time.Duration(nil), times...)
		mu.Unlock()
		// A floor refusal reschedules at max(Retry-After, interval) without
		// doubling; a demand refusal waits for a demand change.
		if want := []time.Duration{0, 25 * time.Second, 35 * time.Second}; fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("poll times %v, want %v", got, want)
		}
		if !b.Focus(sub.ID, sub.viewer, Visible) {
			t.Fatal("focus change refused")
		}
		synctest.Wait()
		if calls.Load() != 4 {
			t.Fatalf("demand change did not resume polling: %d", calls.Load())
		}
		if frame := nextFrame(t, sub, "snapshot"); frame.State != "current" {
			t.Fatalf("frame %+v", frame)
		}
	})
}

func TestMulgaeScopeChangeEmitsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		source := faninMulgaeSource("runs list", "")
		source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
			if calls.Add(1) == 1 {
				return clirunner.Result{}, clirunner.ErrScopeChanged
			}
			return faninMulgaeRead(t, "runs list", "rev", `{"runs":[],"omitted_count":0}`), nil
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub := subscribe(t, b, reviewViewer(Local, ""), Focused, "")
		synctest.Wait()
		if got := pending(sub); len(got) != 0 {
			t.Fatalf("scope change emitted %v", got)
		}
		// A scope change keeps the 30 s cadence; it never doubles the backoff.
		time.Sleep(30*time.Second - time.Millisecond)
		synctest.Wait()
		if calls.Load() != 1 || len(pending(sub)) != 0 {
			t.Fatalf("polled early: calls=%d", calls.Load())
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if calls.Load() != 2 {
			t.Fatalf("no poll at 30 s: calls=%d", calls.Load())
		}
		if frame := nextFrame(t, sub, "snapshot"); frame.State != "current" {
			t.Fatalf("frame %+v", frame)
		}
	})
}

func TestMulgaeLateViewersUseCachedTerminalReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads atomic.Int32
		var lookups []bool
		var mu sync.Mutex
		source := faninMulgaeSource("status", faninMulgaeRun1)
		source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
			reads.Add(1)
			return faninMulgaeStatus(t, faninMulgaeRun1, "completed"), nil
		}
		source.Mulgae.Terminal = func(ctx context.Context, receipt string, fetch bool, authorize func(context.Context) bool) map[string]clirunner.Result {
			mu.Lock()
			lookups = append(lookups, fetch)
			mu.Unlock()
			if !authorize(ctx) {
				return nil
			}
			return faninMulgaeTerminalReads(t, faninMulgaeRun1)
		}
		b := fixtureBroker(source)
		defer b.Close()
		first := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Visible, "")
		nextFrame(t, first, "snapshot")
		nextFrame(t, first, "event")
		nextFrame(t, first, "event")
		hidden := subscribe(t, b, reviewViewer(Remote, faninMulgaeRun1), Hidden, "")
		late := subscribe(t, b, reviewViewer(Remote, faninMulgaeRun1), Visible, "")
		if frame := nextFrame(t, late, "snapshot"); frame.Data["run_state"] != "completed" {
			t.Fatalf("late status %+v", frame)
		}
		for _, want := range []string{"mulgae.inspect", "mulgae.findings"} {
			if frame := nextFrame(t, late, "event"); frame.Source != want || frame.Data == nil {
				t.Fatalf("late terminal frame %+v", frame)
			}
		}
		synctest.Wait()
		if got := pending(hidden); len(got) != 0 {
			t.Fatalf("hidden viewer received %v", got)
		}
		if !b.Focus(hidden.ID, hidden.viewer, Visible) {
			t.Fatal("focus refused")
		}
		synctest.Wait()
		var sources []string
		for len(pending(hidden)) != 0 {
			frame, err := hidden.Next()
			if err != nil {
				t.Fatal(err)
			}
			sources = append(sources, frame.Source)
		}
		if !strings.Contains(strings.Join(sources, " "), "mulgae.inspect mulgae.findings") {
			t.Fatalf("visible again: %v", sources)
		}
		mu.Lock()
		defer mu.Unlock()
		// The transition run was not active, so nothing was fetched.
		if reads.Load() != 1 || fmt.Sprint(lookups) != "[false false false]" {
			t.Fatalf("reads=%d lookups=%v", reads.Load(), lookups)
		}
	})
}

func TestMulgaeReconnectPeeksStoreOnce(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var reads, peeks, lookups atomic.Int32
			state := "running"
			if terminal {
				state = "completed"
			}
			source := faninMulgaeSource("status", faninMulgaeRun1)
			source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
				reads.Add(1)
				return faninMulgaeStatus(t, faninMulgaeRun1, "running"), nil
			}
			source.Mulgae.Peek = func(ctx context.Context, authorize func(context.Context) bool) (clirunner.Result, bool) {
				peeks.Add(1)
				return faninMulgaeStatus(t, faninMulgaeRun1, state), authorize(ctx)
			}
			source.Mulgae.Terminal = func(context.Context, string, bool, func(context.Context) bool) map[string]clirunner.Result {
				lookups.Add(1)
				return faninMulgaeTerminalReads(t, faninMulgaeRun1)
			}
			b := fixtureBroker(source)
			defer b.Close()
			sub := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
			nextFrame(t, sub, "snapshot")
			sub.Close()
			time.Sleep(4 * time.Second)
			again := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
			if frame := nextFrame(t, again, "snapshot"); frame.Data["run_state"] != state {
				t.Fatalf("peeked frame %+v", frame)
			}
			time.Sleep(2 * time.Minute)
			synctest.Wait()
			wantReads := int32(1)
			if !terminal {
				wantReads = 2 + int32((2*time.Minute-6*time.Second)/(10*time.Second))
			}
			if reads.Load() != wantReads || peeks.Load() != 1 || (lookups.Load() == 1) != terminal {
				t.Fatalf("terminal=%v reads=%d peeks=%d lookups=%d", terminal, reads.Load(), peeks.Load(), lookups.Load())
			}
		})
	}
}

// A sole viewer that leaves while the read completes still leaves the floor
// behind: the reconnect peeks the store instead of reading again.
func TestMulgaeReconnectAfterLeaveDuringRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var reads, peeks atomic.Int32
		var sub *Subscription
		ready := make(chan struct{})
		source := faninMulgaeSource("status", faninMulgaeRun1)
		source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
			if reads.Add(1) == 1 {
				<-ready
				sub.Close()
			}
			return faninMulgaeStatus(t, faninMulgaeRun1, "running"), nil
		}
		source.Mulgae.Peek = func(ctx context.Context, authorize func(context.Context) bool) (clirunner.Result, bool) {
			peeks.Add(1)
			return faninMulgaeStatus(t, faninMulgaeRun1, "running"), authorize(ctx)
		}
		b := fixtureBroker(source)
		defer b.Close()
		sub = subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
		close(ready)
		synctest.Wait()
		time.Sleep(4 * time.Second)
		again := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
		nextFrame(t, again, "snapshot")
		synctest.Wait()
		if reads.Load() != 1 || peeks.Load() != 1 {
			t.Fatalf("inside the floor: reads=%d peeks=%d", reads.Load(), peeks.Load())
		}
		// The next read waits for the floor of the read that completed.
		time.Sleep(6*time.Second - time.Millisecond)
		synctest.Wait()
		if reads.Load() != 1 {
			t.Fatalf("read before the floor: reads=%d", reads.Load())
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if reads.Load() != 2 {
			t.Fatalf("after the floor: reads=%d", reads.Load())
		}
	})
}

func TestMulgaeLiveLossFrame(t *testing.T) {
	for _, failure := range []error{errors.New("gone"), contracts.ErrIncompatible} {
		synctest.Test(t, func(t *testing.T) {
			source := faninMulgaeSource("runs list", "")
			source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
				return faninMulgaeRead(t, "runs list", "rev", `{"runs":[],"omitted_count":0}`), nil
			}
			var lost atomic.Bool
			b := New(func(_ context.Context, _ Viewer, tool domain.ToolID) ([]Source, error) {
				if lost.Load() {
					return nil, failure
				}
				return []Source{source}, nil
			}, nil)
			defer b.Close()
			sub := subscribe(t, b, reviewViewer(Remote, ""), Visible, "")
			nextFrame(t, sub, "snapshot")
			lost.Store(true)
			b.Refresh(domain.ToolMulgae)
			synctest.Wait()
			want := contracts.ActionUnavailable
			if errors.Is(failure, contracts.ErrIncompatible) {
				want = contracts.ActionIncompatible
			}
			frame := nextFrame(t, sub, "snapshot")
			if frame.Source != "mulgae.runs" || frame.State != string(want) || frame.Error == nil || frame.Error.Class != want ||
				frame.Error.Code != BindingLost || frame.Cursor != "" {
				t.Fatalf("live loss %+v", frame)
			}
			b.Refresh(domain.ToolMulgae)
			synctest.Wait()
			if got := pending(sub); len(got) != 0 {
				t.Fatalf("second loss frame %v", got)
			}
		})
	}
}

// A tool-declared binding_lost code never reaches a poll or stale frame: only
// the live-loss frame carries it.
func TestMulgaeStateFramesNeverBindingLost(t *testing.T) {
	declared := func(t *testing.T, id string, class contracts.ActionClass) clirunner.Result {
		t.Helper()
		exit, retry := 20, class == contracts.ActionUnavailable
		errorsTable := append(faninMulgaeErrors(), contracts.ErrorEntry{Code: BindingLost, ExitCode: &exit, ActionClass: class, Retryable: &retry})
		body := fmt.Sprintf(`{"schema":"mulgae.error/v1","tool_version":"v0.2.0","error":{"code":%q,"retryable":%t}}`, BindingLost, retry)
		read, err := contracts.DecodeRead(contracts.ReadRegistration{Tool: domain.ToolMulgae, ID: id, Profile: contracts.ProfileAquarium,
			ToolVersion: "v0.2.0", Schemas: []string{contracts.MulgaeReadBinding(id)}, Remote: true, Errors: errorsTable},
			contracts.ReadInput{Body: []byte(body), ExitCode: &exit})
		if err != nil {
			t.Fatal(err)
		}
		if failure, failed := read.Failure(); !failed || failure.Code != BindingLost {
			t.Fatalf("declared failure %+v", failure)
		}
		return clirunner.Result{Read: read}
	}
	for _, tc := range []struct {
		read  string
		class contracts.ActionClass
		state string
		stale bool
	}{
		{"status", contracts.ActionUnavailable, "stale", true},
		{"runs list", contracts.ActionUnavailable, "unavailable", false},
		{"runs list", contracts.ActionTargetMissing, "target_missing", false},
		{"runs list", contracts.ActionEmpty, "empty", false},
	} {
		t.Run(tc.read+" "+string(tc.class), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var calls atomic.Int32
				source := faninMulgaeSource(tc.read, faninMulgaeRun1)
				success := faninMulgaeStatus(t, faninMulgaeRun1, "running")
				source.Mulgae.Read = func(context.Context, func(context.Context) bool) (clirunner.Result, error) {
					if calls.Add(1) == 1 && tc.stale {
						return success, nil
					}
					return declared(t, tc.read, tc.class), nil
				}
				b := fixtureBroker(source)
				defer b.Close()
				sub := subscribe(t, b, reviewViewer(Local, faninMulgaeRun1), Focused, "")
				frame := nextFrame(t, sub, "snapshot")
				if tc.stale {
					time.Sleep(clirunner.MulgaeFloor(tc.read))
					frame = nextFrame(t, sub, "snapshot")
				}
				if frame.State != tc.state || frame.Error == nil || frame.Error.Code == BindingLost || frame.Error.Class != tc.class {
					t.Fatalf("state frame %+v", frame)
				}
				if (frame.Data != nil) != tc.stale {
					t.Fatalf("stale data mismatch %+v", frame)
				}
			})
		})
	}
}
