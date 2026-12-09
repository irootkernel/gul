package domain

import (
	"regexp"
	"slices"
	"strings"
)

// Mulgae identifier grammar, as Mulgae 027e31a validates it
// (domain/identifiers.go, domain/review_identity.go). The EPIC-021 contract is
// still a draft; E27-T2 re-checks these against the delivered build.
var (
	mulgaeUUIDv7      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	mulgaeDigest      = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	mulgaeFinding     = regexp.MustCompile(`^F[0-9]{3,63}$`)
	mulgaeRequirement = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
)

const mulgaeZeroUUID = "00000000-0000-7000-8000-000000000000"

func mulgaePrefixedID(text, prefix string) bool {
	id, ok := strings.CutPrefix(text, prefix)
	return ok && id != mulgaeZeroUUID && mulgaeUUIDv7.MatchString(id)
}

// MulgaeRunID reports whether text is an issued `r_`+UUIDv7 run identifier.
func MulgaeRunID(text string) bool { return mulgaePrefixedID(text, "r_") }

// MulgaeSessionID reports whether text is an issued `s_`+UUIDv7 session identifier.
func MulgaeSessionID(text string) bool { return mulgaePrefixedID(text, "s_") }

// MulgaeDigest reports whether text is a non-zero `sha256:` digest.
func MulgaeDigest(text string) bool {
	return mulgaeDigest.MatchString(text) && strings.Trim(strings.TrimPrefix(text, "sha256:"), "0") != ""
}

// MulgaeFindingID reports whether text is a Mulgae finding identifier.
func MulgaeFindingID(text string) bool { return mulgaeFinding.MatchString(text) }

// MulgaeRole reports whether text is one of the seven fixed review roles.
func MulgaeRole(text string) bool {
	return slices.Contains([]string{"logic", "security", "maintainability", "product", "documentation", "testing", "artist"}, text)
}

// MulgaeRequirementID reports whether text is a requirement identifier.
func MulgaeRequirementID(text string) bool { return mulgaeRequirement.MatchString(text) }

// MulgaeSeverity reports whether text is a severity floor Mulgae accepts.
func MulgaeSeverity(text string) bool {
	return slices.Contains([]string{"low", "medium", "high", "critical", "blocker"}, text)
}

// MulgaeHolder parses a Haepari lock holder that Mulgae wrote. Mulgae writes
// exactly "mulgae:"+sessionID+":"+runID (ports/review_coordination.go). Any
// other text stays unattributed.
func MulgaeHolder(text string) (session, run string, ok bool) {
	rest, found := strings.CutPrefix(text, "mulgae:")
	if !found {
		return "", "", false
	}
	session, run, found = strings.Cut(rest, ":")
	if !found || !MulgaeSessionID(session) || !MulgaeRunID(run) {
		return "", "", false
	}
	return session, run, true
}

// MulgaeSaveValid holds the Mulgae rules that Settings enforces at save time
// in addition to Validate: a declared PATH and the `version --json` probe.
// Validate stays unchanged so that a stored legacy row still loads; the runner
// reports such a row as incompatible instead (architecture §15.2.4).
func MulgaeSaveValid(r ToolRegistration) bool {
	if r.ID != ToolMulgae || r.CLI == nil {
		return false
	}
	_, declared := r.CLI.Environment["PATH"]
	return declared && slices.Equal(r.CLI.EffectiveHandshake(), []string{"version", "--json"})
}
