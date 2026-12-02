// Package dolgoraev2 implements Gul's thin local Unix-domain-socket HTTP/1.1
// JSON + SSE client and independent daemon connector for Dolgorae v2.
package dolgoraev2

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Normative protocol size bounds matching Dolgorae v2 OpenAPI.
const (
	MaxInlineBytes   = 256 << 10 // 256 KiB
	MaxPageBytes     = 4 << 20   // 4 MiB
	MaxReceiveBytes  = 8 << 20   // 8 MiB
	MaxArtifactBytes = 64 << 20  // 64 MiB
)

var (
	ErrDisabled        = errors.New("dolgorae v2 disabled")
	ErrUnavailable     = errors.New("dolgorae v2 daemon unavailable")
	ErrPayloadTooLarge = errors.New("dolgorae v2 payload exceeds size bound")
)

// APIError represents a structured Dolgorae v2 HTTP error envelope.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Details    json.RawMessage
}

func (e *APIError) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Code != "" {
		return fmt.Sprintf("dolgorae v2 %d %s: %s", e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("dolgorae v2 http %d: %s", e.StatusCode, e.Message)
}

func (e *APIError) IsNotFound() bool {
	return e != nil && (e.StatusCode == http.StatusNotFound || e.Code == "NOT_FOUND")
}
func (e *APIError) IsConflict() bool {
	return e != nil && (e.StatusCode == http.StatusConflict || e.Code == "SNAPSHOT_CONFLICT")
}
func (e *APIError) IsUnauthorized() bool {
	return e != nil && (e.StatusCode == http.StatusUnauthorized || e.Code == "UNAUTHORIZED")
}
func (e *APIError) IsForbidden() bool {
	return e != nil && (e.StatusCode == http.StatusForbidden || e.Code == "FORBIDDEN_SCOPE")
}
func (e *APIError) IsDriverMissing() bool { return e != nil && e.Code == "DRIVER_UNAVAILABLE" }

type errorEnvelope struct {
	Error struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details,omitempty"`
	} `json:"error"`
}

type Health struct {
	Status     string `json:"status"`
	Version    string `json:"version"`
	APIVersion string `json:"api_version"`
	PID        int    `json:"pid"`
}

type SizeBounds struct {
	MaxInlineBytes   uint64 `json:"max_inline_bytes"`
	MaxArtifactBytes uint64 `json:"max_artifact_bytes"`
	MaxPageBytes     uint64 `json:"max_page_bytes"`
	MaxReceiveBytes  uint64 `json:"max_receive_bytes"`
}

type DriverModel struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Efforts     []string `json:"efforts"`
}

type DriverCapabilities struct {
	DriverID                    string        `json:"driver_id"`
	CLIVersion                  *string       `json:"cli_version,omitempty"`
	Available                   bool          `json:"available"`
	UnavailableReason           *string       `json:"unavailable_reason,omitempty"`
	Models                      []DriverModel `json:"models"`
	SupportsEffort              bool          `json:"supports_effort"`
	SupportsInteractiveApproval bool          `json:"supports_interactive_approval"`
	NativeOutputSchema          bool          `json:"native_output_schema"`
	SupportsMCPInjection        bool          `json:"supports_mcp_injection"`
	SupportsResume              bool          `json:"supports_resume"`
}

type Capabilities struct {
	APIVersion  string                   `json:"api_version"`
	Bounds      SizeBounds               `json:"bounds"`
	Drivers     []DriverCapabilities     `json:"drivers"`
	ContextRefs *ContextRefsCapabilities `json:"context_refs,omitempty"`
}

type ContextRefsCapabilities struct {
	Supported               bool   `json:"supported"`
	MaxRefs                 int    `json:"max_refs"`
	MaxRefBytes             int    `json:"max_ref_bytes"`
	MaxEnvBytes             int    `json:"max_env_bytes"`
	MaxExportedExternalRefs int    `json:"max_exported_external_refs"`
	EnvVar                  string `json:"env_var"`
	Header                  string `json:"header"`
}

func (c *Capabilities) SupportsContextRefs() bool {
	return c != nil && c.ContextRefs != nil && c.ContextRefs.Supported
}

type RoleSummary struct {
	Name           string  `json:"name"`
	Source         string  `json:"source"`
	Driver         *string `json:"driver,omitempty"`
	Model          *string `json:"model,omitempty"`
	Effort         *string `json:"effort,omitempty"`
	Access         string  `json:"access"`
	ApprovalPolicy string  `json:"approval_policy"`
}

type RoleDetail struct {
	RoleSummary
	Instructions string          `json:"instructions"`
	OutputSchema json.RawMessage `json:"output_schema,omitempty"`
}

type ListRolesResponse struct {
	Roles []RoleSummary `json:"roles"`
}

type SessionPolicy struct {
	MaxDelegationDepth      uint32 `json:"max_delegation_depth"`
	AllowActorCollaboration bool   `json:"allow_actor_collaboration"`
}

type CreateSessionRequest struct {
	Workspace       string          `json:"workspace"`
	Driver          string          `json:"driver,omitempty"`
	Role            string          `json:"role,omitempty"`
	ParentSessionID string          `json:"parent_session_id,omitempty"`
	Model           string          `json:"model,omitempty"`
	Effort          string          `json:"effort,omitempty"`
	Access          string          `json:"access,omitempty"`
	ApprovalPolicy  string          `json:"approval_policy,omitempty"`
	OutputSchema    json.RawMessage `json:"output_schema,omitempty"`
	AllowDelegation bool            `json:"allow_delegation,omitempty"`
	Policy          *SessionPolicy  `json:"policy,omitempty"`
	ContextRefs     []string        `json:"context_refs,omitempty"`
}

type ResumeSessionRequest struct {
	Model          string `json:"model,omitempty"`
	Effort         string `json:"effort,omitempty"`
	Access         string `json:"access,omitempty"`
	ApprovalPolicy string `json:"approval_policy,omitempty"`
}

type SessionSnapshot struct {
	SessionID               string        `json:"session_id"`
	RootSessionID           string        `json:"root_session_id"`
	ParentSessionID         *string       `json:"parent_session_id,omitempty"`
	Depth                   uint32        `json:"depth"`
	Policy                  SessionPolicy `json:"policy"`
	Role                    *string       `json:"role,omitempty"`
	Driver                  string        `json:"driver"`
	Model                   *string       `json:"model,omitempty"`
	Effort                  *string       `json:"effort,omitempty"`
	Workspace               string        `json:"workspace"`
	Status                  string        `json:"status"`
	Access                  string        `json:"access"`
	ApprovalPolicy          string        `json:"approval_policy"`
	SessionGeneration       uint64        `json:"session_generation"`
	Revision                uint64        `json:"revision"`
	HeadCursor              string        `json:"head_cursor"`
	InteractionRevision     uint64        `json:"interaction_revision"`
	ActiveTurnID            *string       `json:"active_turn_id,omitempty"`
	PendingInteractionCount uint32        `json:"pending_interaction_count"`
	ContextRefs             []string      `json:"context_refs,omitempty"`
}

type ListSessionsFilter struct {
	ParentSessionID string
	RootSessionID   string
	Status          string
	Workspace       string
	ContextRef      string
}

type ListSessionsResponse struct {
	Sessions []SessionSnapshot `json:"sessions"`
}

type AttachmentRef struct {
	Path      string `json:"path"`
	MediaType string `json:"media_type,omitempty"`
}

type SubmitTurnRequest struct {
	Text                 string          `json:"text"`
	Effort               string          `json:"effort,omitempty"`
	Attachments          []AttachmentRef `json:"attachments,omitempty"`
	OutputSchemaOverride json.RawMessage `json:"output_schema_override,omitempty"`
}

type TurnAccepted struct {
	SessionID  string `json:"session_id"`
	TurnID     string `json:"turn_id"`
	Revision   uint64 `json:"revision"`
	HeadCursor string `json:"head_cursor"`
}

type InterruptResponse struct {
	SessionID string `json:"session_id"`
	TurnID    string `json:"turn_id"`
	Status    string `json:"status"`
}

type ArtifactRef struct {
	ArtifactID string `json:"artifact_id"`
	SHA256     string `json:"sha256"`
	MediaType  string `json:"media_type"`
	ByteLen    uint64 `json:"byte_len"`
}

type TimelineItem struct {
	Cursor     string          `json:"cursor"`
	TurnID     *string         `json:"turn_id,omitempty"`
	Kind       string          `json:"kind"`
	CreatedAt  time.Time       `json:"created_at"`
	InlineText *string         `json:"inline_text,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Artifact   *ArtifactRef    `json:"artifact,omitempty"`
}

type TimelinePage struct {
	SessionID     string         `json:"session_id"`
	Revision      uint64         `json:"revision"`
	HeadCursor    string         `json:"head_cursor"`
	HighestCursor string         `json:"highest_cursor"`
	NextPageToken *string        `json:"next_page_token,omitempty"`
	Items         []TimelineItem `json:"items"`
}

type DecisionOption struct {
	DecisionID string `json:"decision_id"`
	Label      string `json:"label"`
	Kind       string `json:"kind"`
}

type FileChangeEntry struct {
	Path        string  `json:"path"`
	MovePath    *string `json:"move_path,omitempty"`
	Kind        string  `json:"kind"`
	UnifiedDiff *string `json:"unified_diff,omitempty"`
}

type QuestionOption struct {
	Label       string  `json:"label"`
	Description *string `json:"description,omitempty"`
}

type UserQuestionItem struct {
	ID          string           `json:"id"`
	Header      *string          `json:"header,omitempty"`
	Question    string           `json:"question"`
	Options     []QuestionOption `json:"options,omitempty"`
	AllowsOther bool             `json:"allows_other"`
	IsSecret    bool             `json:"is_secret"`
}

// InteractionKind holds the discriminated Dolgorae v2 interaction payload.
type InteractionKind struct {
	Kind            string             `json:"kind"`
	Command         []string           `json:"command,omitempty"`
	Cwd             *string            `json:"cwd,omitempty"`
	Reason          *string            `json:"reason,omitempty"`
	Changes         []FileChangeEntry  `json:"changes,omitempty"`
	Permissions     []string           `json:"permissions,omitempty"`
	Questions       []UserQuestionItem `json:"questions,omitempty"`
	ServerName      string             `json:"server_name,omitempty"`
	Message         string             `json:"message,omitempty"`
	RequestedSchema json.RawMessage    `json:"requested_schema,omitempty"`
	OriginalKind    string             `json:"original_kind,omitempty"`
	Payload         json.RawMessage    `json:"payload,omitempty"`
}

type InteractionRecord struct {
	InteractionID       string           `json:"interaction_id"`
	TurnID              string           `json:"turn_id"`
	SessionGeneration   uint64           `json:"session_generation"`
	InteractionRevision uint64           `json:"interaction_revision"`
	SessionRevision     uint64           `json:"session_revision"`
	Kind                InteractionKind  `json:"kind"`
	OriginalKind        string           `json:"original_kind"`
	Title               string           `json:"title"`
	Decisions           []DecisionOption `json:"decisions"`
	Protected           bool             `json:"protected"`
	ResponseSchema      json.RawMessage  `json:"response_schema,omitempty"`
	MaxResponseBytes    *uint64          `json:"max_response_bytes,omitempty"`
	Status              string           `json:"status"`
}

type InteractionList struct {
	SessionRevision     uint64              `json:"session_revision"`
	InteractionRevision uint64              `json:"interaction_revision"`
	HeadCursor          string              `json:"head_cursor"`
	Interactions        []InteractionRecord `json:"interactions"`
}

type AnswerInteractionRequest struct {
	TurnID                      string              `json:"turn_id"`
	SessionGeneration           uint64              `json:"session_generation"`
	ExpectedInteractionRevision uint64              `json:"expected_interaction_revision"`
	ExpectedSessionRevision     uint64              `json:"expected_session_revision"`
	DecisionID                  string              `json:"decision_id"`
	Answers                     map[string][]string `json:"answers,omitempty"`
	Payload                     json.RawMessage     `json:"payload,omitempty"`
}

type AnswerInteractionResponse struct {
	InteractionID       string `json:"interaction_id"`
	Status              string `json:"status"`
	SessionRevision     uint64 `json:"session_revision"`
	InteractionRevision uint64 `json:"interaction_revision"`
	HeadCursor          string `json:"head_cursor"`
}

type MailboxMessage struct {
	MessageID     string       `json:"message_id"`
	Cursor        string       `json:"cursor"`
	SessionID     string       `json:"session_id"`
	FromSessionID *string      `json:"from_session_id,omitempty"`
	Subject       *string      `json:"subject,omitempty"`
	InlineBody    *string      `json:"inline_body,omitempty"`
	Artifact      *ArtifactRef `json:"artifact,omitempty"`
	CreatedAt     time.Time    `json:"created_at"`
}

type MailboxPage struct {
	HighestCursor string           `json:"highest_cursor"`
	NextPageToken *string          `json:"next_page_token,omitempty"`
	Messages      []MailboxMessage `json:"messages"`
}

type PostMailboxRequest struct {
	FromSessionID string   `json:"from_session_id,omitempty"`
	Subject       string   `json:"subject,omitempty"`
	Body          string   `json:"body"`
	ArtifactIDs   []string `json:"artifact_ids,omitempty"`
}

type WaitSessionsRequest struct {
	WaiterSessionID string   `json:"waiter_session_id,omitempty"`
	SessionIDs      []string `json:"session_ids"`
	Mode            string   `json:"mode,omitempty"`
	TimeoutMs       uint64   `json:"timeout_ms,omitempty"`
}

type WaitSessionsResponse struct {
	CompletedSessionIDs []string          `json:"completed_session_ids"`
	TimedOut            bool              `json:"timed_out"`
	Sessions            []SessionSnapshot `json:"sessions"`
}

type WriterLease struct {
	Workspace       string    `json:"workspace"`
	HolderSessionID string    `json:"holder_session_id"`
	AcquiredAt      time.Time `json:"acquired_at"`
}

type ReleaseLeaseResponse struct {
	Released bool `json:"released"`
}

type RefreshRequiredPayload struct {
	Reason        string   `json:"reason,omitempty"`
	Scopes        []string `json:"scopes,omitempty"`
	HeadCursor    string   `json:"head_cursor,omitempty"`
	EarliestValid string   `json:"earliest_valid_cursor,omitempty"`
}

// SSEEvent represents a single decoded frame from GET /v2/sessions/{id}/events.
type SSEEvent struct {
	ID    string
	Event string
	Data  json.RawMessage
}

func (e SSEEvent) IsHeartbeat() bool       { return e.Event == "heartbeat" }
func (e SSEEvent) IsRefreshRequired() bool { return e.Event == "refresh_required" }
