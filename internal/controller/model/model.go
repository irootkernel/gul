// Package model contains passive Gul binding and credential references shared
// by persistence, the controller store and provider adapters. It owns no service,
// cache, process or provider lifecycle.
package model

import (
	"context"
	"errors"
	"unicode/utf8"
)

var (
	ErrInvalid                = errors.New("invalid session request")
	ErrNotFound               = errors.New("session not found")
	ErrUnavailable            = errors.New("session provider unavailable")
	ErrIncompatible           = errors.New("session provider incompatible")
	ErrBusy                   = errors.New("session provider busy")
	ErrDegraded               = errors.New("session provider degraded")
	ErrCarrierUnavailable     = errors.New("session controller carrier unavailable")
	ErrInvalidProjection      = errors.New("invalid provider session projection")
	ErrBindingConflict        = errors.New("primary run already bound")
	ErrPersistenceUnavailable = errors.New("session persistence unavailable")
)

// Carrier is resolved by a trusted backend credential store, never a browser.
type Carrier struct {
	AbsolutePath string
	ControllerID string
	Generation   uint64
}

type CarrierResolver interface {
	Resolve(context.Context, string, string) (Carrier, error)
}

type Binding struct {
	SubjectID           string
	ID                  string
	WorkspaceID         string
	RunID               string
	ControllerBindingID string
	ProviderSessionID   string
	Configuration       Configuration
}

// Configuration retains the stored legacy creation metadata without inferring
// modern creation authority from an observed writer or cached session mode.
type Configuration struct {
	ProfileName           string   `json:"profile_name"`
	Purpose               string   `json:"purpose"`
	PurposeLabel          string   `json:"purpose_label"`
	ModelID               string   `json:"model_id"`
	DefaultEffort         string   `json:"default_effort"`
	RequiredCapabilities  []string `json:"required_capabilities"`
	InstructionSchema     string   `json:"instruction_schema"`
	CommonPrefixVersion   uint32   `json:"common_prefix_version"`
	ModePrefixVersion     uint32   `json:"mode_prefix_version"`
	PurposePrefixVersion  uint32   `json:"purpose_prefix_version"`
	InstructionByteLength uint64   `json:"instruction_byte_length"`
	InstructionSHA256     string   `json:"instruction_sha256"`
}

// ValidID bounds Gul-owned session, request and attempt identities.
func ValidID(value string) bool { return value != "" && len(value) <= 256 && utf8.ValidString(value) }

// ValidCloseOperationID bounds backend-only provider correlation before storage.
func ValidCloseOperationID(value string) bool {
	return value != "" && len(value) <= 1024 && utf8.ValidString(value)
}
