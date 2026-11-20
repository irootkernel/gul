package storage

import (
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestConversationRetentionBeforeAtAndAfterCutoff(t *testing.T) {
	s, _ := openTestStore(t)
	b := observationBinding(t, s)
	r := s.Engine()
	closed := time.Unix(1_900_000_000, 0).UTC()
	retention := 30 * 24 * time.Hour
	batch := engine.Batch{
		Snapshot: provider.Snapshot{Mode: "read_only", Closed: true, At: closed},
		Health:   "READY", TimelineCursor: "1", EventCursor: "1",
		Items: []provider.Item{{Cursor: "1", TurnID: "turn", Kind: "assistant", Text: "retained result", At: closed}},
	}
	if err := r.Commit(t.Context(), b.SubjectID, b.SessionID, batch); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		offset time.Duration
		count  int
	}{
		{-time.Nanosecond, 1},
		{0, 1},
		{time.Nanosecond, 0},
	} {
		if err := r.Prune(t.Context(), closed.Add(retention).Add(step.offset), retention); err != nil {
			t.Fatal(err)
		}
		page, err := r.Conversation(t.Context(), b.SubjectID, b.SessionID, "", "", 100)
		if err != nil || len(page.Items) != step.count {
			t.Fatalf("cutoff %+v: count %d, error %v", step.offset, len(page.Items), err)
		}
		if _, err := r.Binding(t.Context(), b.SubjectID, b.SessionID); err != nil {
			t.Fatal("retention removed durable binding", err)
		}
	}
}
