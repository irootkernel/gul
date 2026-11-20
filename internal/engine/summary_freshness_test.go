package engine

import (
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/provider"
)

func TestSummaryFreshnessSeparatesLifecycleFromStreamCapacity(t *testing.T) {
	for _, test := range []struct {
		name     string
		snapshot provider.Snapshot
		viewed   bool
		leased   bool
		paused   bool
		want     string
	}{
		{"closed viewed", provider.Snapshot{Closed: true}, true, false, false, "polling"},
		{"closed with retiring lease", provider.Snapshot{Closed: true}, true, true, false, "polling"},
		{"close needs attention", provider.Snapshot{Closing: true, Attention: true}, true, false, false, "stale"},
		{"close needs attention with lease", provider.Snapshot{Closing: true, Attention: true}, true, true, false, "stale"},
		{"viewed waiting for capacity", provider.Snapshot{Active: true}, true, false, false, "capacity_degraded"},
		{"viewed streaming", provider.Snapshot{Active: true}, true, true, false, "streaming"},
		{"paused", provider.Snapshot{Active: true}, true, true, true, "stale"},
		{"background polling", provider.Snapshot{}, false, false, false, "polling"},
	} {
		t.Run(test.name, func(t *testing.T) {
			repository := repo("session")
			stored := repository.states["session"]
			stored.Snapshot = test.snapshot
			repository.states["session"] = stored
			e := New(repository, nil, nil, nil)
			k := key("owner", "session")
			if test.viewed {
				e.focus["browser"] = focus{subject: "owner", ids: map[string]bool{"session": true}, expires: time.Now().Add(time.Minute)}
			}
			// An actor's allocation cache may still contain its pre-close view.
			// Read APIs must classify the actual stored lifecycle instead.
			e.candidates[k] = candidate{Summary{SubjectID: "owner", ID: "session", Snapshot: provider.Snapshot{Active: true}}, time.Now()}
			if test.leased {
				e.leases[k] = &watchLease{}
				e.desired[k] = true
			}
			e.paused = map[string]bool{k: test.paused}
			got, err := e.Get(t.Context(), "owner", "session")
			if err != nil || got.Freshness != test.want {
				t.Errorf("Get freshness = %q, %v; want %q", got.Freshness, err, test.want)
			}
			rows, err := e.List(t.Context(), "owner")
			if err != nil || len(rows) != 1 {
				t.Fatalf("List = %v, %v", rows, err)
			}
			if rows[0].Freshness != test.want {
				t.Errorf("List freshness = %q; want %q", rows[0].Freshness, test.want)
			}
		})
	}
}
