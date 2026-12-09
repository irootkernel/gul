package clirunner

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

var (
	// ErrCadence marks a Mulgae read refused inside its cadence floor.
	ErrCadence = errors.New("Mulgae read is inside its cadence floor")
	// ErrScopeChanged reports that a shared Mulgae read outlived its
	// registration or Workspace scope. It is retryable.
	ErrScopeChanged = fmt.Errorf("%w: Mulgae read scope changed", serviceclient.ErrUnavailable)
)

// CadenceError carries the wait before the same Mulgae read may run again.
type CadenceError struct{ RetryAfter time.Duration }

func (e *CadenceError) Error() string        { return ErrCadence.Error() }
func (e *CadenceError) Is(target error) bool { return target == ErrCadence }

// MulgaeFloor is the Interface Set §6.8 cadence floor of a polled Mulgae read.
// Receipt-addressed reads use the status floor for failed misses.
func MulgaeFloor(id string) time.Duration {
	switch id {
	case "status":
		return 10 * time.Second
	case "runs list":
		return 30 * time.Second
	}
	return 0
}

// MulgaeReceiptRead reports whether a Mulgae read is addressed by a
// publication receipt and served from the receipt cache.
func MulgaeReceiptRead(id string) bool {
	switch id {
	case "inspect", "findings", "read-finding", "read-report":
		return true
	}
	return false
}

// MulgaeKeyArgs returns the canonical native argv of a Mulgae read, joined by
// NUL and without --output and --project-root. It is built by the same code as
// the argv Gul sends, so equal keys mean equal native requests.
func MulgaeKeyArgs(id string, p ReadParams) (string, error) {
	args := arguments{argv: strings.Fields(id)}
	mulgaeArgs(&args, id, &p)
	if args.invalid || p != (ReadParams{}) {
		return "", ErrRead
	}
	return strings.Join(args.argv, "\x00"), nil
}

// mulgaeValue validates a value before token appends it. token clears its
// input, so the predicate runs first.
func mulgaeValue(args *arguments, value string, required bool, valid func(string) bool) {
	if value == "" && !required {
		return
	}
	if !valid(value) {
		args.invalid = true
	}
}

func mulgaeRef(value string) bool {
	_, err := anchors.ParseRef(value)
	return err == nil && !contracts.IsPrivateRef(value)
}

// mulgaeArgs appends the flags of one admitted Mulgae read in a fixed order.
// Gul always sends its defaults, so every distinct native request has its
// own argv (architecture §15.2.4).
func mulgaeArgs(args *arguments, id string, p *ReadParams) {
	switch id {
	case "runs list":
		args.number("--limit", &p.Limit, 100, 20)
		mulgaeValue(args, p.Cursor, false, contracts.MulgaeCursorSafe)
		args.token("--cursor", &p.Cursor, false)
		mulgaeValue(args, p.ContextRef, false, mulgaeRef)
		args.token("--context-ref", &p.ContextRef, false)
	case "status":
		mulgaeValue(args, p.RunID, true, domain.MulgaeRunID)
		args.token("--run", &p.RunID, true)
	case "inspect", "findings":
		mulgaeValue(args, p.RunID, true, domain.MulgaeRunID)
		args.token("--run", &p.RunID, true)
		mulgaeValue(args, p.ProjectBinding, false, domain.MulgaeDigest)
		args.token("--expected-project-binding", &p.ProjectBinding, false)
		mulgaeValue(args, p.PublicationReceipt, true, domain.MulgaeDigest)
		args.token("--expected-publication-receipt", &p.PublicationReceipt, true)
		severity := p.Severity
		p.Severity = ""
		if severity == "" && id == "inspect" {
			severity = "low"
		}
		mulgaeValue(args, severity, true, domain.MulgaeSeverity)
		args.token("--severity", &severity, true)
		args.number("--limit", &p.Limit, 100, 100)
		mulgaeValue(args, p.Cursor, false, contracts.MulgaeCursorSafe)
		args.token("--cursor", &p.Cursor, false)
		args.number("--requirements-limit", &p.RequirementsLimit, 100, 0)
		mulgaeValue(args, p.RequirementsCursor, false, contracts.MulgaeCursorSafe)
		args.token("--requirements-cursor", &p.RequirementsCursor, false)
	case "read-finding", "read-report":
		mulgaeValue(args, p.RunID, true, domain.MulgaeRunID)
		args.token("--run", &p.RunID, true)
		if id == "read-finding" {
			mulgaeValue(args, p.FindingID, true, domain.MulgaeFindingID)
			args.token("--finding", &p.FindingID, true)
		} else {
			if p.Role != "" && p.Requirement != "" {
				args.invalid = true
			}
			mulgaeValue(args, p.Role, false, domain.MulgaeRole)
			args.token("--role", &p.Role, false)
			mulgaeValue(args, p.Requirement, false, domain.MulgaeRequirementID)
			args.token("--requirement", &p.Requirement, false)
		}
		mulgaeValue(args, p.ProjectBinding, false, domain.MulgaeDigest)
		args.token("--expected-project-binding", &p.ProjectBinding, false)
		mulgaeValue(args, p.PublicationReceipt, true, domain.MulgaeDigest)
		args.token("--expected-publication-receipt", &p.PublicationReceipt, true)
		// A continuation needs the receipt and the digest of the first part.
		if p.Offset > 0 && p.ContentSHA256 == "" {
			args.invalid = true
		}
		args.number("--offset", &p.Offset, 0, 0)
		mulgaeValue(args, p.ContentSHA256, false, domain.MulgaeDigest)
		args.token("--expected-content-sha256", &p.ContentSHA256, false)
	default:
		args.invalid = true
	}
}
