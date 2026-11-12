package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/provider/observation"
)

type pushTestRepository struct {
	*testRepo
	batches  []Batch
	baseline bool
}

func (r *pushTestRepository) Commit(ctx context.Context, subject, id string, batch Batch) error {
	if err := r.testRepo.Commit(ctx, subject, id, batch); err != nil {
		return err
	}
	r.batches = append(r.batches, batch)
	if batch.PushTimelineBaseline != "" {
		r.baseline = true
	}
	return nil
}
func (r *pushTestRepository) PushTimelineBaseline(context.Context, string, string, string) (bool, error) {
	return r.baseline, nil
}

type pushTestReader struct {
	testProvider
	cards       []provider.Card
	cardError   error
	latest      provider.Timeline
	latestCalls int
}

func (p *pushTestReader) Cards(context.Context, provider.Bound) ([]provider.Card, error) {
	return p.cards, p.cardError
}
func (p *pushTestReader) LatestTimeline(context.Context, provider.Bound) (provider.Timeline, error) {
	p.latestCalls++
	return p.latest, nil
}
func TestPushApprovalsRequireFreshSupportedCards(t *testing.T) {
	r := &pushTestRepository{testRepo: repo("one")}
	p := &pushTestReader{}
	for i, kind := range []string{
		"INTERACTION_KIND_COMMAND_EXECUTION_APPROVAL", "INTERACTION_KIND_FILE_CHANGE_APPROVAL",
		"INTERACTION_KIND_PERMISSION_REQUEST", "INTERACTION_KIND_USER_INPUT", "INTERACTION_KIND_MCP_ELICITATION",
		"INTERACTION_KIND_CONNECTOR_APPROVAL", "INTERACTION_KIND_UNSUPPORTED_REQUEST", "99",
	} {
		p.cards = append(p.cards, provider.Card{ID: string(rune('a' + i)), Kind: kind})
	}
	e := New(r, p, testAuthority{}, nil)
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one", ControllerBindingID: "binding"}}
	if _, _, err := e.resyncScope(t.Context(), a, nil, "", observation.Run|observation.Interaction); err != nil {
		t.Fatal(err)
	}
	signals := r.batches[len(r.batches)-1].PushSignals
	if len(signals) != 5 {
		t.Fatal("unsupported card qualified", signals)
	}
	for i, signal := range signals {
		if signal.Source != "interaction" || signal.Kind != "approval" || signal.ID != string(rune('a'+i)) {
			t.Fatal("card identity changed", signal)
		}
	}
	// Cached cards must not qualify again during a Run-only refresh.
	if _, _, err := e.resyncScope(t.Context(), a, nil, "", observation.Run); err != nil {
		t.Fatal(err)
	}
	if got := r.batches[len(r.batches)-1].PushSignals; len(got) != 0 {
		t.Fatal("cached cards qualified", got)
	}
	count := len(r.batches)
	p.cardError = errors.New("pending read unavailable")
	if _, _, err := e.resyncScope(t.Context(), a, nil, "", observation.Interaction); err == nil || len(r.batches) != count {
		t.Fatal("failed pending read committed Push", err)
	}
}
func TestPushHistoryBaselineKeepsItemSequenceSeparateFromOpaqueHead(t *testing.T) {
	r := &pushTestRepository{testRepo: repo("one")}
	p := &pushTestReader{latest: provider.Timeline{Head: "opaque-captured-head", HighestCursor: "500"}}
	e := New(r, p, testAuthority{}, nil)
	// No methods are called on this marker: the read port below supplies the
	// validated timeline and the marker selects the modern baseline path.
	e.V2Port = struct{ provider.PublicV2Port }{}
	a := &actor{binding: session.Binding{SubjectID: "owner", ID: "one", ControllerBindingID: "binding"}}
	b := provider.Bound{Binding: a.binding}
	page, err := e.pushBaseline(t.Context(), a, b)
	if err != nil || page == nil || page.Head != "opaque-captured-head" || p.latestCalls != 1 {
		t.Fatal(page, err)
	}
	batch := r.batches[len(r.batches)-1]
	if !batch.HistoryOnly || batch.PushTimelineBaseline != "500" || len(batch.PushSignals) != 0 {
		t.Fatal("head used as baseline", batch)
	}
	if page, err = e.pushBaseline(t.Context(), a, b); err != nil || page != nil || p.latestCalls != 1 {
		t.Fatal("baseline fetched again", page, err)
	}
}
func TestPushHistoryTerminalsDoNotMakeInvalidMetadataAProjectionFailure(t *testing.T) {
	signals := terminalSignals([]provider.TurnTerminal{
		{TurnID: "done", Status: "completed", Cursor: "501"},
		{TurnID: "failed", Status: "failed", Cursor: "502"},
		{TurnID: "interrupted", Status: "interrupted", Cursor: "503"},
		{TurnID: "unknown", Status: "unknown", Cursor: "504"},
		{TurnID: strings.Repeat("x", 257), Status: "completed", Cursor: "505"},
		{TurnID: "non-canonical", Status: "completed", Cursor: "opaque"},
		{TurnID: "", Status: "completed", Cursor: "506"},
	})
	if len(signals) != 2 || signals[0].ID != "done" || signals[0].Kind != "done" || signals[1].ID != "failed" || signals[1].Kind != "failed" {
		t.Fatal(signals)
	}
	for _, signal := range signals {
		if signal.CursorDomain != "timeline" {
			t.Fatal(signal)
		}
	}
}
