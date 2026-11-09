package storage

import (
	"errors"
	"testing"
	"time"

	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
)

func TestV2ClosedPresentationRejectsLatePreterminalObservation(t *testing.T) {
	for _, preserve := range []bool{false, true} {
		t.Run(map[bool]string{false: "actor", true: "operator"}[preserve], func(t *testing.T) {
			s, path := interactionStore(t)
			at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
			terminal := provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_CLOSED", Head: "37", Revision: 37, Closed: true, CloseProgressSignature: "aborted|original-close", At: at}
			if err := s.Engine().Commit(t.Context(), "owner", "session", engine.Batch{Snapshot: terminal, Health: "READY", TimelineCursor: "34", EventCursor: "32"}); err != nil {
				t.Fatal(err)
			}
			stale := terminal
			stale.Closed = false
			stale.Closing = true
			stale.Attention = true
			stale.CloseProgressSignature = "settling|original-close"
			stale.At = at.Add(time.Millisecond)
			if err := s.Engine().Commit(t.Context(), "owner", "session", engine.Batch{Snapshot: stale, Health: "READY", TimelineCursor: "34", EventCursor: "32", PreserveEventCursor: preserve}); !errors.Is(err, engine.ErrConflict) {
				t.Fatal("late preterminal observation was accepted", err)
			}
			// History remains independently writable after terminal authority.
			if err := s.Engine().Commit(t.Context(), "owner", "session", engine.Batch{HistoryOnly: true, TimelineCursor: "37", HistoryStatus: "pending"}); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			got, err := s.Engine().Get(t.Context(), "owner", "session")
			if err != nil || !got.Snapshot.Closed || got.Snapshot.Closing || got.Snapshot.Attention || got.Snapshot.CloseProgressSignature != terminal.CloseProgressSignature || got.EventCursor != "32" || got.TimelineCursor != "37" {
				t.Fatal("terminal presentation changed after late observation or restart", got, err)
			}
		})
	}
}

func TestV2CloseProgressSurvivesNoiseRestartAndResumes(t *testing.T) {
	s, path := interactionStore(t)
	at := time.Date(2026, 11, 8, 0, 0, 0, 0, time.UTC)
	snapshot := provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Head: "1", Revision: 1, Closing: true, CloseProgressSignature: "settling|owner-action|2", At: at}
	commit := func() {
		t.Helper()
		if err := s.Engine().Commit(t.Context(), "owner", "session", engine.Batch{Snapshot: snapshot, Health: "READY", TimelineCursor: "0", EventCursor: "1"}); err != nil {
			t.Fatal(err)
		}
	}
	commit()
	initial, err := s.Engine().Get(t.Context(), "owner", "session")
	if err != nil || !initial.Snapshot.Closing || initial.Snapshot.Attention {
		t.Fatal("advancing settling incorrectly requires attention", err)
	}
	if (&engine.Engine{}).SendEligible(initial, nil) {
		t.Fatal("zero-counter close admitted Submit")
	}
	snapshot.At = at.Add(9 * time.Minute)
	snapshot.Revision = 99
	commit()
	current, _ := s.Engine().Get(t.Context(), "owner", "session")
	if current.Snapshot.Attention || !current.Snapshot.CloseProgressAt.Equal(at) {
		t.Fatal("observation noise became progress")
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snapshot.At = at.Add(10 * time.Minute)
	snapshot.Revision = 100
	commit()
	current, _ = s.Engine().Get(t.Context(), "owner", "session")
	if !current.Snapshot.Closing || !current.Snapshot.Attention || !current.Snapshot.CloseProgressAt.Equal(at) {
		t.Fatal("restart lost no-progress threshold")
	}
	snapshot.At = at.Add(11 * time.Minute)
	snapshot.CloseProgressSignature = "settling|owner-action|1"
	commit()
	current, _ = s.Engine().Get(t.Context(), "owner", "session")
	if !current.Snapshot.Closing || current.Snapshot.Attention || !current.Snapshot.CloseProgressAt.Equal(snapshot.At) {
		t.Fatal("actual progress did not reset attention")
	}
}
