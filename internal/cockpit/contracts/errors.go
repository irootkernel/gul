package contracts

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/rootkernel/gul/internal/domain"
)

type ActionClass string

const (
	ActionEmpty              ActionClass = "empty"
	ActionRetry              ActionClass = "retry"
	ActionRefresh            ActionClass = "refresh"
	ActionReconcile          ActionClass = "reconcile"
	ActionFixRequest         ActionClass = "fix_request"
	ActionDenied             ActionClass = "denied"
	ActionUnavailable        ActionClass = "unavailable"
	ActionTargetMissing      ActionClass = "target_missing"
	ActionTargetIncompatible ActionClass = "target_incompatible"
	ActionIncompatible       ActionClass = "incompatible"
	ActionOperatorRepair     ActionClass = "operator_repair"
)

func (a ActionClass) valid() bool {
	return slices.Contains([]ActionClass{
		ActionEmpty, ActionRetry, ActionRefresh, ActionReconcile, ActionFixRequest, ActionDenied,
		ActionUnavailable, ActionTargetMissing, ActionTargetIncompatible, ActionIncompatible, ActionOperatorRepair,
	}, a)
}

type ErrorEntry struct {
	Code        string      `json:"code,omitempty"`
	HTTPStatus  *int        `json:"http_status,omitempty"`
	ExitCode    *int        `json:"exit_code,omitempty"`
	ActionClass ActionClass `json:"action_class"`
	Retryable   *bool       `json:"retryable"`
}

// RemoteError is the entire remote error wire shape.
type RemoteError struct {
	Code      string      `json:"code"`
	Class     ActionClass `json:"class"`
	Retryable bool        `json:"retryable"`
}

func validateErrors(entries []ErrorEntry, service, byExitCode bool) error {
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.ActionClass == "" || entry.Retryable == nil ||
			service && (entry.HTTPStatus == nil || *entry.HTTPStatus < 100 || *entry.HTTPStatus > 599) ||
			!service && (entry.ExitCode == nil || *entry.ExitCode < 0 || *entry.ExitCode > 255) {
			return fmt.Errorf("%w: invalid static error row", ErrIncompatible)
		}
		key := entry.Code
		if byExitCode {
			key = strconv.Itoa(*entry.ExitCode)
		}
		if key == "" || seen[key] {
			return fmt.Errorf("%w: missing or duplicate static error key", ErrIncompatible)
		}
		seen[key] = true
	}
	return nil
}

type errorEvidence struct {
	code      string
	retryable *bool
	retryMode string
}

func unknownToolError() RemoteError {
	return RemoteError{Code: "UNKNOWN_TOOL_ERROR", Class: ActionOperatorRepair}
}

// ClassifyServiceError classifies a structured rejection against the pinned
// error table. A gateway response without an error envelope has no tool code.
func ClassifyServiceError(profile EnvelopeProfile, entries []ErrorEntry, status int, body []byte) (RemoteError, bool) {
	return ClassifyOperationError(profile, entries, false, status, body)
}

// ClassifyOperationError is ClassifyServiceError for a known operation. read
// reports that the manifest declares the operation with class read, which
// admits the D52/R1-40 observer rule.
func ClassifyOperationError(profile EnvelopeProfile, entries []ErrorEntry, read bool, status int, body []byte) (RemoteError, bool) {
	doc, err := jsonObject(body)
	if err != nil {
		return RemoteError{}, false
	}
	native, ok := doc["error"].(object)
	if profile == ProfileHaeryong {
		_, native, ok = haeryongEnvelope(doc, status)
	}
	if !ok || native == nil {
		return RemoteError{}, false
	}
	if profile == ProfileHaeryong && !validHaeryongError(native) {
		return unknownToolError(), true
	}
	switch profile {
	case ProfileAquarium, ProfileSorage, ProfileHaeryong, ProfileHaepari:
	default:
		return unknownToolError(), true
	}
	code := textField(native, "code")
	i := slices.IndexFunc(entries, func(entry ErrorEntry) bool {
		return entry.Code == code && entry.HTTPStatus != nil && *entry.HTTPStatus == status
	})
	if i < 0 {
		return unknownToolError(), true
	}
	return classifyError(profile, entries[i:i+1], errorEvidence{
		code: code, retryable: boolField(native, "retryable"), retryMode: textField(native, "retry"),
	}, read), true
}

// read is true only for an operation the manifest declares with class read.
func classifyError(profile EnvelopeProfile, entries []ErrorEntry, native errorEvidence, read bool) RemoteError {
	i := slices.IndexFunc(entries, func(entry ErrorEntry) bool { return entry.Code == native.code })
	if native.code == "" || i < 0 || !entries[i].ActionClass.valid() || entries[i].Retryable == nil {
		return unknownToolError()
	}
	entry := entries[i]
	finalRetryable := *entry.Retryable
	switch profile {
	case ProfileHaeryong:
		return RemoteError{Code: entry.Code, Class: entry.ActionClass, Retryable: finalRetryable && native.retryable != nil && *native.retryable}
	case ProfileAquarium, ProfileGaori:
		if native.retryable == nil || *native.retryable != finalRetryable {
			finalRetryable = false
		}
	case ProfileHaepari:
		// D52/R1-40: an observer read has no mutation to reconcile. Its
		// reconcile retry on an unavailable entry means the store is unavailable.
		if read && entry.ActionClass == ActionUnavailable && native.retryMode == "reconcile" {
			return RemoteError{Code: entry.Code, Class: ActionUnavailable}
		}
		if (native.retryMode == "reconcile") != (entry.ActionClass == ActionReconcile) {
			return unknownToolError()
		}
		finalRetryable = finalRetryable && native.retryMode == "retry_same_key"
	}
	return RemoteError{Code: entry.Code, Class: entry.ActionClass, Retryable: entry.ActionClass == ActionRetry && finalRetryable}
}

func exitEntry(code string, exit int, class ActionClass) ErrorEntry {
	retry := class == ActionRetry
	return ErrorEntry{Code: code, ExitCode: &exit, ActionClass: class, Retryable: &retry}
}

// This table belongs to the PodwayV0219Digest contract mapping.
func podwayErrors() []ErrorEntry {
	return []ErrorEntry{
		exitEntry("WORKSPACE_NOT_INITIALIZED", 5, ActionEmpty),
		exitEntry("SESSION_NOT_FOUND", 1, ActionEmpty),
		exitEntry("WORKSPACE_BUSY", 4, ActionRetry),
		exitEntry("WORKSPACE_MAINTENANCE", 4, ActionRetry),
		exitEntry("HISTORY_PAGE_TOKEN_STALE", 4, ActionRefresh),
		exitEntry("WORKSPACE_CONTRACT_MISMATCH", 5, ActionTargetIncompatible),
		exitEntry("LEGACY_RUNTIME_STATE_UNSUPPORTED", 5, ActionTargetIncompatible),
		exitEntry("WORKSPACE_SCHEMA_UNSUPPORTED", 5, ActionTargetIncompatible),
		exitEntry("NOT_A_GIT_WORKTREE", 5, ActionTargetMissing),
		exitEntry("WORKTREE_GONE", 5, ActionTargetMissing),
		exitEntry("WORKSPACE_STATE_UNREADABLE", 5, ActionOperatorRepair),
	}
}

func sanhoErrors() []ErrorEntry {
	return []ErrorEntry{
		exitEntry("not_in_workspace", 1, ActionEmpty),
		exitEntry("v1_workspace", 1, ActionTargetIncompatible),
		exitEntry("registry_lock_timeout", 1, ActionRetry),
		exitEntry("canonical_unreachable", 1, ActionUnavailable),
		exitEntry("inspection_unavailable", 1, ActionUnavailable),
		exitEntry("invalid_arguments", 1, ActionFixRequest),
		exitEntry("unknown_target", 1, ActionFixRequest),
		exitEntry("clone_missing", 1, ActionOperatorRepair),
		exitEntry("config_corrupt", 1, ActionOperatorRepair),
		exitEntry("base_corrupt", 1, ActionOperatorRepair),
		exitEntry("too_large", 1, ActionOperatorRepair),
		exitEntry("internal", 2, ActionOperatorRepair),
	}
}

// UsageDocumentExit lists the exits on which Gaebokchi publishes results.
func UsageDocumentExit(exit int) bool {
	return exit == 0 || exit == 1 || exit == 130 || exit == 143
}

func gaebokchiExit(exit int, published []ErrorEntry) (failure *RemoteError, cancelled bool) {
	cancelled = exit == 130 || exit == 143
	code := "USAGE_QUERY_FAILED"
	if cancelled {
		code = "USAGE_QUERY_CANCELLED"
	}
	for _, entry := range published {
		if entry.ExitCode == nil || *entry.ExitCode != exit {
			continue
		}
		if !entry.ActionClass.valid() || entry.Retryable == nil {
			return new(unknownToolError()), cancelled
		}
		if entry.Code != "" {
			code = entry.Code
		}
		return &RemoteError{Code: code, Class: entry.ActionClass,
			Retryable: !cancelled && entry.ActionClass == ActionRetry && *entry.Retryable}, cancelled
	}
	switch exit {
	case 0:
		return nil, false
	case 1, 2:
		return &RemoteError{Code: code, Class: ActionOperatorRepair}, false
	case 130, 143:
		return &RemoteError{Code: code, Class: ActionEmpty}, true
	default:
		return new(unknownToolError()), false
	}
}

func (r ReadRegistration) errorTable() []ErrorEntry {
	if r.Errors != nil {
		return r.Errors
	}
	switch r.Tool {
	case domain.ToolSanho:
		return sanhoErrors()
	default:
		return nil
	}
}
