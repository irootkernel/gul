// Package engine owns isolated session actors and committed read projections.
package engine

import (
	"context"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/session"
)

var ErrNotFound = errors.New("engine session not found")
var ErrInvalid = errors.New("invalid engine request")

type Summary struct {
	SubjectID, ID, WorkspaceID, Name, Preview, Health, Mode string
	Favorite, Archived, Unread, ManualResolution            bool
	Snapshot                                                provider.Snapshot
	LastActivity                                            time.Time
	TimelineCursor, EventCursor                             string
	TimelineHead, HistoryStatus, Freshness                  string
}
type Batch struct {
	Snapshot                            provider.Snapshot
	TimelineCursor, EventCursor, Health string
	Items                               []provider.Item
	Activities                          []provider.Activity
	TimelineHead, HistoryStatus         string
	HistoryOnly                         bool
}
type Page struct {
	Items         []provider.Item
	Before, After string
}
type Repository interface {
	Bindings(context.Context) ([]session.Binding, error)
	Binding(context.Context, string, string) (session.Binding, error)
	List(context.Context, string) ([]Summary, error)
	Get(context.Context, string, string) (Summary, error)
	Commit(context.Context, string, string, Batch) error
	Conversation(context.Context, string, string, string, string, int) (Page, error)
	Prune(context.Context, time.Time, time.Duration) error
	MarkRead(context.Context, string, string) (bool, error)
}
type Authority interface {
	Resolve(context.Context, session.Binding) (provider.Bound, error)
}
type Delta struct {
	Sequence, Version uint64
	SessionID, Kind   string
	At                time.Time
}
type Draft struct {
	Content  string
	Revision uint64
	Conflict bool
}
type SessionPatch struct {
	Name     *string
	Favorite *bool
	Archived *bool
}
