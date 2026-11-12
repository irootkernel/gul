// Package observation defines checked provider cursors, projection stamps and
// typed invalidations. It owns no browser delivery journal or global cache.
package observation

import (
	"errors"
	"strconv"
	"time"
)

var (
	ErrInvalid = errors.New("invalid provider observation")
	ErrRefresh = errors.New("observation requires snapshot")
)

// Cursor retains the provider wire value. It is never a browser sequence.
type Cursor string

func (c Cursor) Valid() bool {
	n, err := strconv.ParseUint(string(c), 10, 64)
	return err == nil && strconv.FormatUint(n, 10) == string(c)
}
func (c Cursor) Compare(other Cursor) int {
	if len(c) < len(other) {
		return -1
	}
	if len(c) > len(other) {
		return 1
	}
	if c < other {
		return -1
	}
	if c > other {
		return 1
	}
	return 0
}

type Stamp struct {
	Head                     Cursor
	Run, Writer, Interaction uint64
}

func (s Stamp) Valid() bool {
	return s.Head.Valid() && s.Run > 0 && s.Head == Cursor(strconv.FormatUint(s.Run, 10)) && s.Interaction <= s.Run
}
func (s Stamp) Covers(f Stamp) bool {
	return s.Head.Compare(f.Head) >= 0 && s.Run >= f.Run && s.Writer >= f.Writer && s.Interaction >= f.Interaction
}

type Refresh uint16

const (
	Run Refresh = 1 << iota
	Writer
	Interaction
	Timeline
	Artifacts
	Files
	Profile
	Session
)
const AllAggregates = Run | Writer | Interaction | Timeline

// Event contains only validated identity and invalidation metadata. Sensitive
// interaction details, commands, paths and runtime diagnostics never cross it.
type Event struct {
	Kind                   string
	Cursor                 Cursor
	ID, RunID, WorkspaceID string
	Stamp                  Stamp
	At                     time.Time
	Replay                 bool
	Refresh                Refresh
	Priority               bool
}
type Envelope struct {
	Event     *Event
	RunID     string
	Head      Cursor
	Heartbeat time.Time
	End       string // terminal or shutdown; never SLOW_CONSUMER
}
type Binding struct {
	SubjectID, SessionID, ProviderID, RunID, WorkspaceID, AbsoluteRoot string
}

func (b Binding) Valid() bool {
	return b.SubjectID != "" && b.SessionID != "" && b.ProviderID != "" && b.RunID != "" && b.WorkspaceID != "" && b.AbsoluteRoot != ""
}
