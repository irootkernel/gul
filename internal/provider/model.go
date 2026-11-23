// Package provider is the typed Dolgorae adapter for the rebuild engine.
package provider

import (
	"context"
	"errors"
	"time"

	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/push"
	"github.com/rootkernel/gul/internal/workspace"
)

var ErrInvalid = errors.New("invalid provider projection")
var ErrIncompatible = errors.New("runtime protocol incompatible")
var ErrUnavailable = errors.New("reconnect unavailable")
var ErrSnapshotRace = errors.New("provider snapshot changed during read")

const MaximumInline = 256 << 10
const MaximumOriginal = 64 << 20
const MaximumPage = 4 << 20
const MaximumReceive = 8 << 20

type Bound struct {
	PrincipalRef string
	Binding      session.Binding
	Workspace    workspace.Attachment
	Carrier      session.Carrier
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
	PromptOrdinal              uint64
}
type Activity struct {
	Cursor, TurnID, Kind                      string
	Command                                   []string
	ExitStatus                                *int32
	Paths                                     []string
	PathCount                                 uint64
	InputTokens, OutputTokens, ReasoningCount uint64
	Code                                      string
	TurnStatus                                string
	At                                        time.Time
}
type Card struct {
	ID, Kind  string
	Protected bool
}

type CommandApprovalCard struct {
	Title            string
	Message          string
	Reason           string
	WorkingDirectory string
	Command          []string
}

type FileChangeItem struct {
	Path        string
	MovePath    string
	Kind        string
	UnifiedDiff string
}

type FileChangeApprovalCard struct {
	Title            string
	Message          string
	Reason           string
	SnapshotSHA256   string
	SnapshotRevision uint64
	InlineChanges    []FileChangeItem
	ChangeArtifact   *Artifact
	VerifiedDiff     string
}

type PermissionCard struct {
	Title                string
	Reason               string
	RequestedPermissions []string
	nativeGrants         map[string]string
}

// ClearNativeGrants releases provider-only keys after answer construction.
func (p *PermissionCard) ClearNativeGrants() { clear(p.nativeGrants) }

// ResolveGrants resolves selections against this fresh card only.
func (p *PermissionCard) ResolveGrants(labels []string) ([]string, bool) {
	grants := make([]string, 0, len(labels))
	seen := map[string]bool{}
	for _, label := range labels {
		value, ok := p.nativeGrants[label]
		if !ok || seen[label] {
			clear(grants)
			return nil, false
		}
		seen[label] = true
		grants = append(grants, value)
	}
	return grants, true
}

type InteractionOptionCard struct {
	Label       string
	Description string
}

type InteractionQuestionCard struct {
	ID          string
	Header      string
	Question    string
	AllowsOther bool
	IsSecret    bool
	Options     []InteractionOptionCard
}

type UserInputCard struct {
	IsBlocking bool
	Questions  []InteractionQuestionCard
}

type McpElicitationCard struct {
	Title      string
	ServerName string
	PolicyOnly bool
	Questions  []InteractionQuestionCard
}

type ConnectorApprovalCard struct {
	Title           string
	ConnectorName   string
	RequestedScopes []string
}

type UnsupportedInteractionCard struct {
	OriginalKind string
	Reason       string
	Message      string
}

type CardDetail struct {
	InteractionID          string
	RunID                  string
	Kind                   string
	Status                 string
	ResolutionState        string
	Title                  string
	ControllerKind         string
	RequiresUserEscalation bool
	ContainsProtectedInput bool
	CreatedAt              time.Time
	ExpiresAt              *time.Time
	ResolvedAt             *time.Time
	InteractionRevision    uint64
	ResponseSchemaID       string
	RunRevision            uint64
	WriterRevision         uint64
	HeadCursor             string
	TurnID                 string
	ThreadGeneration       uint64
	ControllerID           string
	ControllerGeneration   uint64
	RecordCompatibility    string
	Decisions              []string
	MaximumResponseBytes   int
	Supported              bool
	CommandApproval        *CommandApprovalCard
	FileChangeApproval     *FileChangeApprovalCard
	Permission             *PermissionCard
	UserInput              *UserInputCard
	McpElicitation         *McpElicitationCard
	ConnectorApproval      *ConnectorApprovalCard
	Unsupported            *UnsupportedInteractionCard
}

type Snapshot struct {
	Lifecycle, Mode, Head            string
	RequestedAccess, EffectiveAccess string
	Attention                        bool
	Revision                         uint64
	Pending                          uint32
	Active, Closed                   bool
	Closing                          bool
	CloseProgressSignature           string
	CloseProgressAt                  time.Time
	TurnID                           string
	ThreadGeneration                 uint64
	ControllerID                     string
	ControllerGeneration             uint64
	RecordCompatibility              string
	Cards                            []Card
	At                               time.Time
}
type AggregateState struct {
	Active, Attention, Closing bool
	Pending                    uint32
	CloseProgress              string
	ProgressSignature          string
	CloseOperationID           string
	RequiredAction             string
	RecoveryClassification     string
}
type TurnTerminal struct{ TurnID, Status, Cursor string }
type Timeline struct {
	Terminals []TurnTerminal
	Items     []Item
	// InlineOriginals holds oversized inline text for the in-memory original cache, indexed by item cursor.
	InlineOriginals map[string]string
	Next, Head      string
	HighestCursor   string // Numeric item sequence, never an opaque page/Watch cursor.
}
type Event struct {
	Cursor, Head, Kind, End string
	Activity                *Activity
	PushSignal              *push.Signal
	Heartbeat               bool
	ActivitySource          string // Last validated stream projection; observational only.
	Refresh                 observation.Refresh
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
