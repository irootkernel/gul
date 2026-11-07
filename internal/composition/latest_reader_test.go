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
