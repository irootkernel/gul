package v2fixture

import (
	"encoding/json"
	"maps"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	v2 "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/api/generated/go/gul/v2/gulv2connect"
)

func TestRealEngineSQLitePoolPreemptionFairnessAndBackgroundObservation(t *testing.T) {
	f, workspace := prepared(t)
	clients := []*credentials{login(t, f), login(t, f), login(t, f)}
	var ids []string
	for i := 0; i < 10; i++ {
		ids = append(ids, createPublic(t, f, clients[0], workspace, "pool-"+strconv.Itoa(i), v2.SessionMode_SESSION_MODE_READ_ONLY).Session.SessionId)
	}
	events := gulv2connect.NewEventsServiceClient(f.HTTP, f.Host.Origin())
	sessions := gulv2connect.NewSessionServiceClient(f.HTTP, f.Host.Origin())
	focus := func(i int, stream string, view []string, visible bool) {
		t.Helper()
		_, e := events.Focus(t.Context(), authorized(f, clients[i], connect.NewRequest(&v2.FocusRequest{StreamId: stream, SessionIds: view, Visible: visible}), false))
		if e != nil {
			t.Fatal(e)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for f.Provider.Stats().Streams != 6 {
		if time.Now().After(deadline) {
			t.Fatal("background pool did not fill")
		}
		time.Sleep(20 * time.Millisecond)
	}
	state := f.Provider.Stats()
	waiting := ""
	for _, run := range f.Provider.IDs() {
		if state.StreamRuns[run] == 0 {
			waiting = run
			break
		}
	}
	if waiting == "" {
		t.Fatal("no seventh background Run")
	}
	ordinal, e := strconv.Atoi(waiting[len("fixture-run-"):])
	if e != nil {
		t.Fatal(e)
	}
	focused := ids[ordinal-1]
	focus(0, "handoff", []string{focused}, true)
	deadline = time.Now().Add(time.Second)
	for f.Provider.Stats().StreamRuns[waiting] == 0 {
		if time.Now().After(deadline) {
			t.Fatal("seventh did not preempt within 1s")
		}
		time.Sleep(10 * time.Millisecond)
	}
	began := time.Now()
	if e = f.Provider.OpenCard(waiting, "command", false); e != nil {
		t.Fatal(e)
	}
	for {
		r, e := sessions.GetSession(t.Context(), authorized(f, clients[0], connect.NewRequest(&v2.GetSessionRequest{SessionId: focused}), false))
		if e == nil && len(r.Msg.Cards) > 0 {
			break
		}
		if time.Since(began) > time.Second {
			t.Fatal("approval invalidation exceeded 1s after focus handoff", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	handoff := time.Since(began)
	// Keep six distinct foreground sessions, leaving healthy background runs to
	// the independent <=10s observation path.
	groups := [][]string{ids[:2], ids[2:4], ids[4:6]}
	focus(0, "handoff", nil, false)
	for i := range clients {
		focus(i, "steady-"+strconv.Itoa(i), groups[i], true)
	}
	measuredStart := time.Now()
	time.Sleep(11 * time.Second)
	measuredEnd := time.Now()
	f.Provider.mu.Lock()
	maxGap := time.Duration(0)
	for i := 6; i < 10; i++ {
		run := f.Provider.runs["fixture-run-"+strconv.Itoa(i+1)]
		previous := measuredStart
		observed := 0
		for _, at := range run.observationTimes {
			if at.Before(measuredStart) {
				continue
			}
			gap := at.Sub(previous)
			maxGap = max(maxGap, gap)
			previous = at
			observed++
		}
		maxGap = max(maxGap, measuredEnd.Sub(previous))
		if observed == 0 {
			f.Provider.mu.Unlock()
			t.Fatal("background session had no observation attempt")
		}
	}
	f.Provider.mu.Unlock()
	if maxGap > 10*time.Second {
		t.Fatal("background observation exceeded 10s", maxGap)
	}
	// More than six viewed sessions are labelled degraded; equal-priority peers
	// must rotate rather than hiding starvation behind that label.
	for i := range clients {
		focus(i, "steady-"+strconv.Itoa(i), nil, false)
	}
	focus(0, "overload", ids[:8], true)
	baseline := f.Provider.Stats()
	stableSince := time.Now()
	deadline = time.Now().Add(3 * time.Second)
	for baseline.Streams != 6 || time.Since(stableSince) < 250*time.Millisecond {
		if time.Now().After(deadline) {
			t.Fatal("overload allocation did not stabilize", baseline)
		}
		time.Sleep(20 * time.Millisecond)
		next := f.Provider.Stats()
		if next.Streams != 6 || !maps.Equal(next.WatchStarts, baseline.WatchStarts) {
			stableSince = time.Now()
		}
		baseline = next
	}
	waitingPeers := map[string]int{}
	for i := 0; i < 8; i++ {
		run := "fixture-run-" + strconv.Itoa(i+1)
		if baseline.StreamRuns[run] == 0 {
			waitingPeers[run] = baseline.WatchStarts[run]
		}
	}
	if len(waitingPeers) < 2 {
		t.Fatal("overload must include at least two non-streaming peers", baseline)
	}
	degraded := 0
	for _, id := range ids[:8] {
		r, e := sessions.GetSession(t.Context(), authorized(f, clients[1], connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
		if e != nil {
			t.Fatal(e)
		}
		if r.Msg.Session.Freshness == "capacity_degraded" {
			degraded++
		}
	}
	if degraded < 2 {
		t.Fatal("over-capacity views were not labelled", degraded)
	}
	deadline = time.Now().Add(12 * time.Second)
	for {
		after := f.Provider.Stats()
		all := true
		for run, starts := range waitingPeers {
			if after.WatchStarts[run] <= starts {
				all = false
			}
		}
		if all {
			break
		}
		if time.Now().After(deadline) {
			for _, id := range ids {
				row, _ := sessions.GetSession(t.Context(), authorized(f, clients[1], connect.NewRequest(&v2.GetSessionRequest{SessionId: id}), false))
				if row != nil {
					t.Logf("session %s state=%s freshness=%s health=%s", id, row.Msg.Session.State, row.Msg.Session.Freshness, row.Msg.Session.Health)
				}
			}
			t.Fatal("degraded foreground peers starved", after)
		}
		time.Sleep(50 * time.Millisecond)
	}
	focus(0, "overload", nil, false)
	stats := f.Provider.Stats()
	if stats.PeakStreams > 6 {
		t.Fatal("transient stream overflow", stats.PeakStreams)
	}
	body, _ := json.Marshal(map[string]any{"peak_provider_streams": stats.PeakStreams, "approval_after_focus_ms": float64(handoff.Microseconds()) / 1000, "background_max_observation_gap_ms": float64(maxGap.Microseconds()) / 1000, "degraded_views": degraded, "background_window_ms": measuredEnd.Sub(measuredStart).Milliseconds()})
	t.Log(string(body))
}
