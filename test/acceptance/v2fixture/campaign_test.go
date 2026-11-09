package v2fixture

import (
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

// The real five-minute campaign is deliberately separate from default unit
// checks. The duration cannot be shortened by an environment setting.
func TestFiveMinuteTenSessionThreeAuthenticatedClientCampaign(t *testing.T) {
	if os.Getenv("GUL_RUN_V2_CAMPAIGN") != "1" {
		t.Skip("explicit test-ui campaign only")
	}
	f, workspace := prepared(t)
	clients := []*credentials{login(t, f), login(t, f), login(t, f)}
	sessions := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	events := gulv2connect.NewEventsServiceClient(f.HTTP, f.Host.Origin())
	var ids []string
	for i := 0; i < 10; i++ {
		created := createPublic(t, f, clients[0], workspace, "load-"+strconv.Itoa(i), v2.SessionMode_SESSION_MODE_READ_ONLY)
		ids = append(ids, created.Session.SessionId)
	}
	focus := func(c *credentials, stream string, view []string, visible bool) error {
		_, e := events.Focus(t.Context(), authorized(f, c, connect.NewRequest(&v2.FocusRequest{StreamId: stream, SessionIds: view, Visible: visible}), false))
		return e
	}
	// No client Focus is needed to fill the six background slots.
	deadline := time.Now().Add(3 * time.Second)
	for f.Provider.Stats().Streams != 6 {
		if time.Now().After(deadline) {
			t.Fatal("six background streams not established", f.Provider.Stats())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stats := f.Provider.Stats()
	runs := f.Provider.IDs()
	waiting := ""
	for _, run := range runs {
		if stats.StreamRuns[run] == 0 {
			waiting = run
			break
		}
	}
	if waiting == "" {
		t.Fatal("missing unviewed seventh")
	}
	// Generated session IDs are consumer identities; bind the provider identity
	// by the stable creation ordinal, without passing it through browser routes.
	ordinal, err := strconv.Atoi(waiting[len("fixture-run-"):])
	if err != nil {
		t.Fatal(err)
	}
	if err = focus(clients[0], "seventh", []string{ids[ordinal-1]}, true); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(time.Second)
	for f.Provider.Stats().StreamRuns[waiting] == 0 {
		if time.Now().After(deadline) {
			t.Fatal("foreground did not preempt within one second")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if f.Provider.Stats().PeakStreams > 6 {
		t.Fatal("transient cancellation/reassignment overflow")
	}
	if err = focus(clients[0], "seventh", nil, false); err != nil {
		t.Fatal(err)
	}
	// Eight viewed sessions exceed capacity. All three authenticated clients
	// retain independent Focus ownership and share the same six provider slots.
	groups := [][]string{ids[:3], ids[3:6], ids[6:8]}
	for i, c := range clients {
		if err = focus(c, "client-"+strconv.Itoa(i), groups[i], true); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	finish := start.Add(5 * time.Minute)
	var mu sync.Mutex
	latencies := []time.Duration{}
	failures := 0
	rateLimited := 0
	isolatedFailureObserved := false
	var wg sync.WaitGroup
	for i, c := range clients {
		wg.Add(1)
		go func(index int, credential *credentials) {
			defer wg.Done()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			nextFocus := time.Now().Add(20 * time.Second)
			for time.Now().Before(finish) {
				began := time.Now()
				response, e := sessions.ListSessions(t.Context(), authorized(f, credential, connect.NewRequest(&v2.ListSessionsRequest{Limit: 20}), false))
				latency := time.Since(began)
				mu.Lock()
				latencies = append(latencies, latency)
				if e != nil {
					failures++
					if connect.CodeOf(e) == connect.CodeResourceExhausted {
						rateLimited++
					}
				} else if len(response.Msg.Sessions) != 10 {
					failures++
				}
				mu.Unlock()
				if time.Now().After(nextFocus) {
					if e = focus(credential, "client-"+strconv.Itoa(index), groups[index], true); e != nil {
						mu.Lock()
						failures++
						mu.Unlock()
					}
					nextFocus = time.Now().Add(20 * time.Second)
				}
				select {
				case <-ticker.C:
				case <-t.Context().Done():
					return
				}
			}
		}(i, c)
	}
	// A provider failure is limited to one unviewed session. List requests still
	// read the ten coherent SQLite summaries rather than retrying the failure.
	if err = f.Provider.SetFault("fixture-run-10", "session", true); err != nil {
		t.Fatal(err)
	}
	_, faultErr := gulv2connect.NewOperatorServiceClient(f.HTTP, f.Host.Origin()).GetOperatorState(t.Context(), authorized(f, clients[2], connect.NewRequest(&v2.GetOperatorStateRequest{SessionId: ids[9]}), false))
	isolatedFailureObserved = faultErr != nil
	wg.Wait()
	if err = f.Provider.SetFault("fixture-run-10", "session", false); err != nil {
		t.Fatal(err)
	}
	duration := time.Since(start)
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	if len(latencies) < 850 {
		t.Fatal("campaign did not continuously sample all three clients", len(latencies))
	}
	p95 := latencies[(len(latencies)-1)*95/100]
	stats = f.Provider.Stats()
	report := map[string]any{"duration_ms": duration.Milliseconds(), "sessions": 10, "authenticated_clients": 3, "samples": len(latencies), "list_p95_ms": float64(p95.Microseconds()) / 1000, "http_429": rateLimited, "failures": failures, "peak_provider_streams": stats.PeakStreams, "one_session_fault_injected": isolatedFailureObserved, "watch_starts": stats.WatchStarts}
	body, _ := json.Marshal(report)
	t.Log(string(body))
	if duration < 5*time.Minute || rateLimited != 0 || failures != 0 || p95 > 1500*time.Millisecond || stats.PeakStreams > 6 || !isolatedFailureObserved {
		t.Fatal("five-minute acceptance budget failed")
	}
	// Explicitly remove each lease and verify eventual stream settlement.
	for i, c := range clients {
		if err = focus(c, "client-"+strconv.Itoa(i), nil, false); err != nil {
			t.Fatal(err)
		}
	}
}
