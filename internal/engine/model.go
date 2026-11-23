// Package engine owns isolated session actors and committed read projections.
package engine

import (
	"context"
	"errors"
	"strings"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/push"
)

var ErrNotFound = errors.New("engine session not found")
var ErrInvalid = errors.New("invalid engine request")
var ErrConflict = errors.New("engine state conflict")
var ErrClosedSnapshot = errors.New("terminal engine snapshot is already durable")
var ErrAttemptLocked = errors.New("session attempt locked")
var ErrSetupRequired = errors.New("provisioning setup required")
var ErrProviderBlocked = errors.New("provider blocked")

type Summary struct {
	SubjectID, ID, WorkspaceID, Name, Preview, Health, Mode string
	Favorite, Archived, Unread, ManualResolution            bool
	InitialInputUnavailable                                 bool
	Snapshot                                                provider.Snapshot
	LastActivity                                            time.Time
	TimelineCursor, EventCursor                             string
	TimelineHead, HistoryStatus, Freshness                  string
}
type Batch struct {
	// BindingID fences results captured before native Controller adoption.
	BindingID                           string
	Snapshot                            provider.Snapshot
	TimelineCursor, EventCursor, Health string
	Items                               []provider.Item
	InlineOriginals                     map[string]string
	Activities                          []provider.Activity
	PushSignals                         []push.Signal
	// Numeric timeline-item sequence is separate from the opaque page token and Watch cursor.
	PushTimelineBaseline        string
	TimelineHead, HistoryStatus string
	HistoryOnly                 bool
	// Snapshot-only refreshes must not advance or rewind the consumed Watch cursor.
	PreserveEventCursor bool
}
type Page struct {
	Items                    []provider.Item
	Before, After            string
	RetainedWhileUnavailable bool
}
type ConversationQuery struct {
	Before, After, Around, Kind string
	Limit                       int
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
type Attachment struct {
	ID           string
	MediaType    string
	ByteLength   uint64
	SHA256       string
	Detail       string
	RelativeName string
}
type Draft struct {
	Content     string
	Revision    uint64
	Conflict    bool
	Attachments []Attachment
}
type SessionPatch struct {
	Name     *string
	Favorite *bool
	Archived *bool
}

const startClosureFencePrefix = "closed_without_acceptance:"

type CreationAttempt struct {
	SubjectID                  string
	ClientAttemptID            string
	AttemptID                  string
	State                      string
	Substate                   string
	HadUnknown                 bool
	WorkspaceID                string
	ProviderWorkspaceID        string
	SessionID                  string
	SessionName                string
	RequestedMode              string
	ModelID                    string
	Effort                     string
	IdempotencyKey             string
	CredentialID               string
	ControllerID               string
	ControllerGen              uint64
	PrincipalRef               string
	ReplayRelpath              string
	ReplaySHA256               string
	HasInitialDraft            bool
	InitialInputUnavailable    bool
	HolderRunID, HolderProfile string
	InitialDraftRelpath        string
	InitialDraftSHA256         string
	RetryUsed                  bool
	LookupProof                string
	RetainedFence              string
	ReceiptID                  string
	AcceptedInputDigest        string
	AllocatedRunID             string
	RefusalCode                string
	RefusalAction              string
	RetryAllowed               bool
	ReconcileAllowed           bool
	DiscardAllowed             bool
	InitialPrompt              string
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

// ClosedWithoutAcceptance records a verified producer key closure. Existing
// absence proofs carry a different fence and can authorize exact replay.
func (c CreationAttempt) ClosedWithoutAcceptance() bool {
	return (c.State == "rejected" || c.State == "retired") &&
		c.LookupProof == "" && strings.HasPrefix(c.RetainedFence, startClosureFencePrefix)
}

type SubmitAttempt struct {
	SubjectID                  string
	SessionID                  string
	AttemptID                  string
	ClientAttemptID            string
	State                      string
	Substate                   string
	HadUnknown                 bool
	Locked                     bool
	ConsumedDraftRevision      uint64
	ProviderWorkspaceID        string
	RunID                      string
	WriteIntent                string
	Effort                     string
	ExpectedStateRevision      uint64
	HeadBefore                 string
	IdempotencyKey             string
	CredentialID               string
	ControllerID               string
	ControllerGen              uint64
	PrincipalRef               string
	ReplayRelpath              string
	ReplaySHA256               string
	RetryUsed                  bool
	LookupProof                string
	RetainedFence              string
	ReceiptID                  string
	AcceptedInputDigest        string
	AcceptedTurnID             string
	RefusalCode                string
	RefusalAction              string
	HolderRunID, HolderProfile string
	ReplayAllowed              bool
	OriginalScopeUnavailable   bool
	DismissAllowed             bool
	Attachments                []Attachment
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

type QuestionAnswerInput struct {
	QuestionID string
	Answers    []string
}

type ResolveInteractionInput struct {
	ClientAttemptID             string
	InteractionID               string
	ExpectedInteractionRevision uint64
	ExpectedRunRevision         uint64
	ExpectedTurnID              string
	ExpectedThreadGeneration    uint64
	Decision                    string
	Answers                     []QuestionAnswerInput
	GrantedPermissions          []string
}

type InteractionAttempt struct {
	AttemptID                string
	ClientAttemptID          string
	SubjectID                string
	SessionID                string
	WorkspaceID              string
	ProviderWorkspaceID      string
	RunID                    string
	InteractionID            string
	InteractionKind          string
	State                    string
	Substate                 string
	HadUnknown               bool
	IdempotencyKey           string
	CredentialID             string
	ControllerID             string
	ControllerGen            uint64
	PrincipalRef             string
	ExpectedInteractionRev   uint64
	ExpectedRunRev           uint64
	ExpectedTurnID           string
	ExpectedThreadGen        uint64
	ContainsProtectedInput   bool
	RetryUsed                bool
	LookupProof              string
	ReceiptID                string
	ResolvedInteractionRev   uint64
	ResolutionReason         string
	RefusalCode              string
	RefusalAction            string
	HolderRunID              string
	HolderProfile            string
	MemoryAnswerAvailable    bool
	OriginalScopeUnavailable bool
	RetryAllowed             bool
	ReentryRequired          bool
	DismissAllowed           bool
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

type ResolveInteractionResult struct {
	Attempt InteractionAttempt
	Card    provider.CardDetail
}
