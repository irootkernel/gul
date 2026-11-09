package engine

import (
	"fmt"
	"github.com/rootkernel/gul/internal/provider"
	"testing"
	"time"
)

func TestSelectedWaitingActorSurvivesRefreshAndReservationExpires(t *testing.T) {
	e := New(repo(), nil, nil, nil)
	now := time.Now()
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("waiting-%d", i)
		e.candidates[key("owner", id)] = candidate{Summary{SubjectID: "owner", ID: id, Snapshot: provider.Snapshot{Active: true}}, now.Add(time.Duration(i) * time.Second)}
	}
	e.mu.Lock()
	e.rebalance(now)
	selected := ""
	for k := range e.desired {
		selected = k
		break
	}
	current := e.candidates[selected]
	current.observed = now.Add(time.Hour)
	e.candidates[selected] = current
	e.rebalance(now.Add(time.Second))
	if !e.desired[selected] {
		e.mu.Unlock()
		t.Fatal("ready actor lost selected slot while refreshing before acquire")
	}
	e.rebalance(now.Add(10 * time.Second))
	if e.desired[selected] {
		e.mu.Unlock()
		t.Fatal("unacquired reservation did not yield after its bounded setup interval")
	}
	e.mu.Unlock()
}
