// Package engine coordinates Gul's multi-provider session view, drafts, SSE
// fan-out, and operator actions over Dolgorae v2's local UDS HTTP+SSE API.
package engine

import (
	"context"
	"errors"
	"time"

	"github.com/rootkernel/gul/internal/dolgoraev2"
	"github.com/rootkernel/gul/internal/workspace"
)

var (
	ErrNotFound             = errors.New("session or resource not found")
	ErrInvalid              = errors.New("invalid request")
	ErrConflict             = errors.New("state conflict; refresh and retry")
	ErrUnavailable          = errors.New("dolgorae v2 runtime unavailable")
	ErrSetupRequired        = errors.New("host setup required")
	ErrProviderBlocked      = errors.New("provider rejected operation")
	ErrProtocolIncompatible = errors.New("dolgorae context refs unsupported")
	ErrCreationPreflight    = errors.New("creation rejected before provider request")
)

// DirectSessionMetadata retains Gul-local UI metadata (custom name, favorite, archived).
type DirectSessionMetadata struct {
	SubjectID   string
	SessionID   string
	WorkspaceID string
	DisplayName string
	Favorite    bool
	Archived    bool
	Unread      bool
	UpdatedAt   time.Time
}

type Attachment struct {
	ID         string
	MediaType  string
	ByteLength uint64
	SHA256     string
	Detail     string
	LocalPath  string
}

type Draft struct {
	Content     string
	Revision    uint64
	Attachments []Attachment
}

// MetaStore persists Gul-local UI metadata, drafts, attachments, and workspace registry.
type MetaStore interface {
	ListSessionMeta(ctx context.Context, subjectID string) ([]DirectSessionMetadata, error)
	GetSessionMeta(ctx context.Context, subjectID, sessionID string) (DirectSessionMetadata, error)
	UpsertSessionMeta(ctx context.Context, meta DirectSessionMetadata) error
	UpdateSessionFlags(ctx context.Context, subjectID, sessionID string, name *string, favorite, archived *bool) (DirectSessionMetadata, error)

	GetDraft(ctx context.Context, subjectID, sessionID string) (Draft, error)
	SaveDraft(ctx context.Context, subjectID, sessionID string, expectedRev uint64, content string, attachmentIDs []string, replaceAttachments bool) (Draft, bool, []string, error)
	ConsumeDraft(ctx context.Context, subjectID, sessionID string, expectedRev uint64) (Draft, []string, error)
	StageAttachment(ctx context.Context, subjectID, sessionID string, expectedRev uint64, att Attachment) (Draft, error)
	DiscardAttachment(ctx context.Context, subjectID, sessionID string, expectedRev uint64, attachmentID string) (Draft, []string, error)

	ListWorkspaces(ctx context.Context, subjectID string) ([]workspace.Attachment, error)
	WorkspaceByID(ctx context.Context, subjectID, workspaceID string) (workspace.Attachment, error)
	WorkspaceByPath(ctx context.Context, subjectID, canonicalPath string) (workspace.Attachment, error)
	TouchWorkspaceUsage(ctx context.Context, subjectID, workspaceID string) error
	LastUsedWorkspace(ctx context.Context, subjectID string) (string, error)
}

type Summary struct {
	ID               string
	WorkspaceID      string
	Name             string
	Driver           string
	Role             string
	Model            string
	Effort           string
	ParentSessionID  string
	RootSessionID    string
	Depth            uint32
	Access           string // "read_only" | "workspace_write"
	ApprovalPolicy   string // "interactive" | "auto_deny" | "auto_approve_scoped"
	AllowDelegation  bool
	Status           string // "active" | "idle" | "closed" | "failed"
	Health           string // "READY" | "OFFLINE" | "UNAVAILABLE"
	Revision         uint64
	SessionGen       uint64
	HeadCursor       string
	ActiveTurnID     string
	PendingApprovals uint32
	Preview          string
	Unread           bool
	Favorite         bool
	Archived         bool
	LastActivity     time.Time
	ContextRefs      []string
}

type ConversationItem struct {
	Cursor         string
	TurnID         string
	Kind           string // "user" | "assistant"
	Text           string
	HasOriginal    bool
	OriginalLength uint64
	OriginalSHA256 string
	ArtifactID     string
	OccurredAt     time.Time
	PromptOrdinal  uint64
}

type Activity struct {
	Cursor       string
	TurnID       string
	Kind         string
	Command      []string
	ExitStatus   *int32
	Paths        []string
	PathCount    uint64
	InputTokens  uint64
	OutputTokens uint64
	ErrorCode    string
	TurnStatus   string
	OccurredAt   time.Time
}

type MailboxEntry struct {
	MessageID     string
	Cursor        string
	FromSessionID string
	Subject       string
	Body          string
	CreatedAt     time.Time
}

type SessionDetail struct {
	Summary        Summary
	SendEligible   bool
	Cards          []dolgoraev2.InteractionRecord
	Activities     []Activity
	Children       []Summary
	Mailbox        []MailboxEntry
	ActivitySource string
}

type CreateParams struct {
	WorkspaceID        string
	Name               string
	Driver             string
	Role               string
	Model              string
	Effort             string
	Access             string
	ApprovalPolicy     string
	InitialPrompt      string
	AllowDelegation    bool
	MaxDelegationDepth uint32
	ContextRefs        []string
	AnchorTaskID       string
	AnchorEpicID       string
}

type ListParams struct {
	WorkspaceID string
	ContextRef  string
}

type CreateResult struct {
	Summary       Summary
	Draft         Draft
	InitialTurnID string
}

type SubmitResult struct {
	TurnID  string
	Draft   Draft
	Summary *Summary
}

type CreationOptions struct {
	Drivers              []dolgoraev2.DriverCapabilities
	Roles                []dolgoraev2.RoleSummary
	ContextRefsSupported bool
}

type OperatorState struct {
	CanInterrupt     bool
	CanClose         bool
	CanResume        bool
	CanResolve       bool
	Attention        bool
	ActiveTurnID     string
	WriterState      string
	WriterOwned      bool
	CanReleaseWriter bool
}

type ResolveParams struct {
	SubjectID                   string
	SessionID                   string
	InteractionID               string
	TurnID                      string
	SessionGeneration           uint64
	ExpectedInteractionRevision uint64
	ExpectedSessionRevision     uint64
	DecisionID                  string
	Answers                     map[string][]string
	Payload                     []byte
	BeforeAnswer                func(context.Context, dolgoraev2.InteractionRecord) error
}

type WatchEvent struct {
	Sequence      uint64
	EntityVersion uint64
	SessionID     string
	Kind          string // "summary"|"state"|"conversation"|"activity"|"interaction"|"health"|"resync"|"heartbeat"
	EmittedAt     time.Time
}
