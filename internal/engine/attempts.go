package engine

import (
	"errors"
	"time"
)

var (
	ErrAttemptPersistence  = errors.New("attempt persistence unavailable")
	ErrAttemptNotFound     = errors.New("operation attempt not found")
	ErrAttemptConflict     = errors.New("conflicting mutation attempt")
	ErrCloseInvalid        = errors.New("invalid close request")
	ErrCloseConflict       = errors.New("conflicting session operation")
	ErrCloseUnavailable    = errors.New("session operation unavailable")
	ErrCloseRepairRequired = errors.New("retained lifecycle rejection requires repair")
)

// These passive records retain the existing persisted field names and meanings.
// Moving their owner never resolves an attempt or grants a replay.
type ControllerReference struct {
	Role                 string
	ExpectedControllerID string
	CredentialKey        string
	BindingID            string
}
type OperationAttempt struct {
	OperationID          string
	SubjectID            string
	Kind                 string
	RequestSHA256        string
	ReplayKey            string
	ReplayAvailable      bool
	ControllerReferences []ControllerReference
	State                string
	CreatedAt            time.Time
}
type MutationAttempt struct {
	OperationAttempt
	TargetRef                 string
	DeadlineAt                time.Time
	ReconciliationRoute       string
	OutcomeRef                string
	WriterRevisionBefore      uint64
	WriterGenerationBefore    uint64
	WriterRunRevisionBefore   uint64
	WriterDispatchFinished    bool
	InterruptTurnID           string
	InterruptRevisionBefore   uint64
	InterruptHeadBefore       string
	InterruptDispatchFinished bool
}
type InterruptAttempt struct {
	ID, TurnID, Head, State, Outcome string
	Revision                         uint64
	DispatchFinished                 bool
}

type CloseStatus string

const (
	CloseRejected         CloseStatus = "rejected"
	CloseInProgress       CloseStatus = "in_progress"
	CloseConfirmed        CloseStatus = "confirmed"
	CloseOutcomeUnknown   CloseStatus = "outcome_unknown"
	CloseRecoveryRequired CloseStatus = "recovery_required"
)

type CloseKind string

const (
	CloseRunKind     CloseKind = "CloseRun"
	RecoverRunKind   CloseKind = "RecoverRun"
	ReconcileRunKind CloseKind = "ReconcileRun"
	CloseTimeout               = 10 * time.Second
	RecoveryTimeout            = 60 * time.Second
)

// CloseOutcome contains Gul-owned references and closed error codes only.
type CloseOutcome struct {
	Status                  CloseStatus
	AttemptID, OperationRef string
	Code, NextAction        string
}
type CloseAttempt struct {
	ID, SubjectID, SessionID, RequestID, RequestSHA256 string
	Kind                                               CloseKind
	AuthoritySHA256                                    string
	Interrupt                                          bool
	DispatchFinished                                   bool
	CreatedAt                                          time.Time
	Outcome                                            CloseOutcome
}
