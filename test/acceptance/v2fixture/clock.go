package v2fixture

import (
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"time"
)

// LatestFinalTime is a fixture-owned clock correlation, never a native timing claim.
func (p *Provider) LatestFinalTime(id string) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.runs[id]
	if r == nil {
		return time.Time{}
	}
	for i := len(r.events) - 1; i >= 0; i-- {
		if _, ok := r.events[i].Event.(*pb.DurableRunEvent_FinalResponseAvailable); ok {
			return r.events[i].OccurredAt.AsTime()
		}
	}
	return time.Time{}
}
