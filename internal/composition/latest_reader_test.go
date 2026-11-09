package composition

import (
	"context"
	"testing"

	"github.com/rootkernel/gul/internal/provider"
)

type latestReadFixture struct {
	provider.Reader
	calls int
}

func (p *latestReadFixture) LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error) {
	p.calls++
	return provider.Timeline{Head: "opaque-head"}, nil
}

type closedReadFixture struct {
	provider.Reader
	closed bool
	calls  int
}

func (p *closedReadFixture) ConfirmedClosure(context.Context, provider.Bound) (bool, error) {
	p.calls++
	return p.closed, nil
}

type latestClosedReadFixture struct {
	closedReadFixture
}

func (p *latestClosedReadFixture) LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error) {
	return provider.Timeline{Head: "latest"}, nil
}

func TestRetainedReaderPreservesWholeClosureAndLegacyCapabilities(t *testing.T) {
	for _, latest := range []bool{false, true} {
		fixture := &closedReadFixture{}
		var input provider.Reader = fixture
		if latest {
			combined := &latestClosedReadFixture{}
			input = combined
			fixture = &combined.closedReadFixture
		}
		reader := retainReadProvider(input, nil)
		checked, ok := reader.(confirmedClosureReader)
		if !ok {
			t.Fatal("composition hid whole-session closure")
		}
		for _, terminal := range []bool{false, true} {
			fixture.closed = terminal
			if closed, err := checked.ConfirmedClosure(t.Context(), provider.Bound{}); err != nil || closed != terminal {
				t.Fatal("raw Closed bypassed the independent terminal proof", closed, terminal, err)
			}
		}
		if fixture.calls != 2 {
			t.Fatal("closure proof was not delegated", fixture.calls)
		}
		if _, gotLatest := reader.(latestTimelineReader); gotLatest != latest {
			t.Fatal("closure wrapper changed latest-page capability")
		}
	}
	legacy := retainReadProvider(struct{ provider.Reader }{}, nil)
	if _, ok := legacy.(confirmedClosureReader); ok {
		t.Fatal("composition invented whole-closure capability for legacy reader")
	}
}

func TestRetainedReaderPreservesLatestPageCapability(t *testing.T) {
	fixture := &latestReadFixture{}
	reader := retainReadProvider(fixture, nil)
	latest, ok := reader.(latestTimelineReader)
	if !ok {
		t.Fatal("composition hid latest-page support")
	}
	page, err := latest.LatestTimeline(context.Background(), provider.Bound{})
	if err != nil || page.Head != "opaque-head" || fixture.calls != 1 {
		t.Fatalf("latest page was not delegated: %#v, %v, calls=%d", page, err, fixture.calls)
	}
	legacy := retainReadProvider(struct{ provider.Reader }{}, nil)
	if _, ok := legacy.(latestTimelineReader); ok {
		t.Fatal("composition invented latest-page support for the legacy reader")
	}
}
