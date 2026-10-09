// Package provider is the typed Dolgorae adapter for the rebuild engine.
package provider

import (
	"context"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/session"
	"github.com/rootkernel/gul/internal/workspace"
)

var ErrInvalid = errors.New("invalid provider projection")

const MaximumInline = 256 << 10
const MaximumOriginal = 64 << 20

type Bound struct {
	Binding   session.Binding
	Workspace workspace.Attachment
	Carrier   session.Carrier
}
type Artifact struct {
	ID, SHA256, MediaType string
	Length                uint64
	Kind, Visibility      int32
}
type Item struct {
	Cursor, TurnID, Kind, Text string
	Artifact                   *Artifact
	At                         time.Time
}
type Activity struct {
	Cursor, TurnID, Kind                      string
	Command                                   []string
	ExitStatus                                *int32
	Paths                                     []string
	PathCount                                 uint64
	InputTokens, OutputTokens, ReasoningCount uint64
	Code                                      string
	At                                        time.Time
}
type Card struct {
	ID, Kind  string
	Protected bool
}
type Snapshot struct {
	Lifecycle, Mode, Head string
	Revision              uint64
	Pending               uint32
	Active, Closed        bool
	Cards                 []Card
	At                    time.Time
}
type Timeline struct {
	Items      []Item
	Next, Head string
}
type Event struct {
	Cursor, Head, Kind, End string
	Activity                *Activity
	Heartbeat               bool
	Refresh                 bool
}
type Stream interface {
	Receive() (Event, error)
	Close() error
}
type Reader interface {
	Snapshot(context.Context, Bound) (Snapshot, error)
	Timeline(context.Context, Bound, string) (Timeline, error)
	Cards(context.Context, Bound) ([]Card, error)
	Aggregate(context.Context, Bound) (bool, uint32, error)
	Watch(context.Context, Bound, string) (Stream, error)
	ReadOriginal(context.Context, Bound, Artifact) ([]byte, error)
}
