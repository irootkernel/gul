// Package legacy validates frozen public-v1 read records retained by the modern provider adapter.
package legacy

import (
	"errors"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/workspace"
	"time"
)

const (
	MaximumArtifactBytes = 64 << 20
	MaximumChunkBytes    = 256 << 10
	MaximumInlineBytes   = 256 << 10
)

var (
	ErrInvalid     = errors.New("invalid history request")
	ErrAuthority   = errors.New("history authority unavailable")
	ErrUnavailable = errors.New("history source unavailable; refresh traversal")
	ErrBlocked     = errors.New("history source incompatible")
	ErrLimit       = errors.New("history presentation limit exceeded")
)

type Bound struct {
	Floor     observation.Stamp
	Binding   session.Binding
	Workspace workspace.Attachment
	Carrier   session.Carrier
}
type Kind uint8

const (
	Human Kind = iota + 1
	Assistant
	InteractionOpened
	InteractionResolved
	TurnTerminal
)

type Artifact struct {
	ID, MediaType, SHA256 string
	Length                uint64
	Kind, Visibility      uint32
}
type Content struct {
	Inline   *string
	Artifact *Artifact
}
type Image struct {
	Ordinal           uint32
	Detail, MediaType string
	Length            uint64
	SHA256            string
}
type SourceEntry struct {
	Cursor, ProviderID, TurnID, InteractionID         string
	Kind                                              Kind
	Status, InteractionKind, InteractionStatus, Title string
	At                                                time.Time
	Content                                           Content
	Images                                            []Image
}
type Snapshot struct {
	Stamp            observation.Stamp
	State            string
	Final            *Content
	FinalUnavailable bool
}
type Timeline struct {
	Items      []SourceEntry
	Head, Next string
	Stamp      observation.Stamp
}
type SourceResult struct {
	ID, TaskID, SpecialistID, Role string
	Order                          uint64
	At                             time.Time
	Artifact                       Artifact
}
type Results struct {
	Items          []SourceResult
	Head, Revision uint64
	CapturedAt     time.Time
	Next           string
}
