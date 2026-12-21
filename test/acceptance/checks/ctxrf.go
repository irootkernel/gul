package checks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

// CTXRFHandshake returns a non-normative Gaori CTXRF handshake based on
// OBSRV-006 that advertises the "context_refs" capability so Gul enables
// runs list --context-ref filtering.
func CTXRFHandshake() contracts.Handshake {
	h := Handshake()
	h.Capabilities = []string{"context_refs"}
	return h
}

// CTXRFStatusDocument models Gaori's status.json payload under CTXRF where
// context_refs is stored alongside status metadata without entering status_hash.
type CTXRFStatusDocument struct {
	RunID       string   `json:"run_id"`
	CommandID   string   `json:"command_id"`
	Status      string   `json:"status"`
	ExitCode    int      `json:"exit_code"`
	StatusHash  string   `json:"status_hash"`
	ContextRefs []string `json:"context_refs,omitempty"`
}

// CTXRFRunningMarker models Gaori's .running.json marker carrying context_refs.
type CTXRFRunningMarker struct {
	RunID       string   `json:"run_id"`
	CommandID   string   `json:"command_id"`
	Status      string   `json:"status"`
	ContextRefs []string `json:"context_refs,omitempty"`
}

// CTXRFSummaryDocument models Gaori's summary.json payload, which MUST remain
// byte-for-byte identical regardless of context_refs (R4-21).
type CTXRFSummaryDocument struct {
	RunID     string `json:"run_id"`
	CommandID string `json:"command_id"`
	Passed    bool   `json:"passed"`
	Duration  int64  `json:"duration_ms"`
}

// ComputeStatusHash hashes only the canonical status inputs, deliberately
// excluding context_refs so adding or changing refs never alters status_hash.
func ComputeStatusHash(runID, commandID, status string, exitCode int) string {
	raw, _ := json.Marshal(struct {
		RunID     string `json:"run_id"`
		CommandID string `json:"command_id"`
		Status    string `json:"status"`
		ExitCode  int    `json:"exit_code"`
	}{
		RunID:     runID,
		CommandID: commandID,
		Status:    status,
		ExitCode:  exitCode,
	})
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ComputeSummaryBytes returns deterministic summary.json bytes and its
// summary_sha256 digest (R4-21: independent of context_refs).
func ComputeSummaryBytes(doc CTXRFSummaryDocument) ([]byte, string) {
	raw, _ := json.Marshal(doc)
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

// BuildCTXRFRunRow constructs a Gaori runs list / runs show row with optional
// context_refs. When native_id exceeds the 187-byte scoped.<run-id>.<command-id>
// limit (R1-27/R4-18), no run_ref self-ref is emitted while caller context_refs
// remain intact.
func BuildCTXRFRunRow(nativeID, commandID, status string, contextRefs []string, summarySHA256 string) map[string]any {
	row := map[string]any{
		"native_id":      nativeID,
		"command_id":     commandID,
		"status":         status,
		"summary_sha256": summarySHA256,
		"context_refs":   contextRefs,
	}
	// R1-27 / R4-18: omit run_ref when "aq:gaori:run:"+nativeID would exceed
	// the 200-byte / 187-byte scoped native-id ceiling while keeping context_refs.
	if len(nativeID) <= 187 {
		row["run_ref"] = "aq:gaori:run:" + nativeID
	}
	return row
}

// OversizedScopedNativeID returns a >187-byte scoped.<run-id>.<command-id>
// native ID for R1-27 / R4-18 omission testing.
func OversizedScopedNativeID() string {
	return "scoped." + strings.Repeat("r", 96) + "." + strings.Repeat("c", 96)
}
