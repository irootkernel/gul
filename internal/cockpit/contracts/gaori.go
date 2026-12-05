package contracts

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

// gaoriReadSet owns the exact envelope schema and DTO for each Checks read.
var gaoriReadSet = [...]struct {
	id, alias, schema string
	project           readProjection
}{
	{"runs list", "", "gaori.runs-list/v1", projectGaoriList},
	{"runs show", "", "gaori.runs-show/v1", projectGaoriShow},
	{"excerpt", "", "gaori.excerpt/v1", projectGaoriExcerpt},
	{"runs stats", "stats", "gaori.runs-stats/v1", projectGaoriStats},
	{"runs estimate", "estimate", "gaori.runs-estimate/v1", projectGaoriEstimate},
}

func GaoriReadIDs() []string {
	ids := make([]string, 0, len(gaoriReadSet))
	for _, row := range gaoriReadSet {
		ids = append(ids, row.id)
	}
	return ids
}

func GaoriReadBinding(command string) (id, schema string) {
	for _, row := range gaoriReadSet {
		if command == row.id || row.alias != "" && command == row.alias {
			return row.id, row.schema
		}
	}
	return "", ""
}

func gaoriProjection(id, schema string) readProjection {
	for _, row := range gaoriReadSet {
		if row.id == id && row.schema == schema {
			return row.project
		}
	}
	return nil
}

func projectGaoriList(doc object) (object, bool) {
	out := scalars(doc, "skipped_runs")
	_, present := doc["runs"].([]any)
	return out, present && projectRows(out, doc, "runs", projectGaoriRun)
}

var ErrGaoriExcerptEvidence = errors.New("Gaori excerpt evidence changed or is invalid")

var gaoriNativeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func projectGaoriRun(doc object) object {
	out := scalars(doc, "attempt_id command_id scope run_id status liveness mode started_at ended_at updated_at timeout_sec duration_ms git_dirty exit_code extractor_status failure_count warning_count redaction_configured")
	id := textField(doc, "native_id")
	if gaoriNativeID.MatchString(id) && len(id) <= 4096 {
		out["native_id"] = id
		if ref, err := anchors.ParseWireRef("aq:gaori:run:" + id); err == nil {
			out["run_ref"] = string(ref)
		}
	}
	gaoriGitRevision(out, doc)
	if tags, ok := doc["tags"].([]any); ok {
		labels := make([]any, 0, len(tags))
		for _, tag := range tags {
			if label, ok := tag.(string); ok {
				labels = append(labels, label)
			}
		}
		out["tags"] = labels
	}
	return out
}

func projectGaoriShow(doc object) (object, bool) {
	out := projectGaoriRun(doc)
	return out, projectRows(out, doc, "failures", func(row object) object {
		return scalars(row, "id kind signature line test_name")
	})
}

func projectGaoriStats(doc object) (object, bool) {
	out := scalars(doc, "schema command_id limit availability observed_terminal_count skipped_runs oldest_sample_at newest_sample_at classified_failed_runs unclassified_failed_runs degraded_failure_evidence_runs")
	projectGaoriInsights(out, doc)
	if outcomes, ok := doc["outcomes"].(object); ok {
		byStatus := object{}
		for _, status := range []string{"passed", "failed", "timed_out", "killed", "internal_error"} {
			if sample, ok := outcomes[status].(object); ok {
				row := scalars(sample, "count percentage")
				nestedScalars(row, sample, "distribution", "count min_ms max_ms mean_ms median_ms p80_ms p90_ms")
				byStatus[status] = row
			}
		}
		out["outcomes"] = byStatus
	}
	return out, projectRows(out, doc, "recurring_failures", func(row object) object {
		return scalars(row, "signature run_count latest_run_at latest_failure_id")
	})
}

func projectGaoriEstimate(doc object) (object, bool) {
	out := scalars(doc, "schema command_id elapsed_ms successful_sample_count availability historical_completed_count historical_completed_percent")
	projectGaoriInsights(out, doc)
	nestedScalars(out, doc, "conditional", "availability count mean_ms median_ms p80_ms")
	if targets, ok := doc["targets"].(object); ok {
		byPercentile := object{}
		for _, percentile := range []string{"mean", "median", "p80", "p90"} {
			nestedScalars(byPercentile, targets, percentile, "target_ms remaining_ms target_reached")
		}
		out["targets"] = byPercentile
	}
	return out, true
}

func projectGaoriInsights(out, doc object) {
	selector, _ := doc["selector"].(object)
	if selector != nil {
		selected := scalars(selector, "policy")
		gaoriGitRevision(selected, selector)
		out["selector"] = selected
	}
	nestedScalars(out, doc, "recent_change", "availability direction delta_ms delta_percent")
}

func gaoriGitRevision(out, doc object) {
	if oid := textField(doc, "git_revision"); strings.Trim(oid, "0") != "" {
		if _, err := anchors.ParseRef("aq:git:commit:" + oid); err == nil {
			out["git_revision"] = oid
		}
	}
}

func projectGaoriExcerpt(doc object) (object, bool) {
	switch textField(doc, "digest_status") {
	case "verified", "legacy_unverified":
		return scalars(doc, "attempt_id failure_id redaction_configured digest_status content"), true
	default:
		return nil, false
	}
}

// MatchesGaoriAttempt requires the producer to identify the selected attempt.
func (r ReadResult) MatchesGaoriAttempt(attempt string) bool {
	doc, _ := r.data.(object)
	return attempt != "" && textField(doc, "attempt_id") == attempt
}

// SelectGaoriExcerpt obtains the digest for the requested failure from an
// already attempt-bound show response.
func SelectGaoriExcerpt(show ReadResult, finding string) (string, error) {
	doc, ok := show.data.(object)
	if !ok {
		return "", ErrGaoriExcerptEvidence
	}
	evidence := doc
	if rows, present := doc["failures"]; present {
		failures, _ := rows.([]any)
		evidence = nil
		for _, row := range failures {
			failure, _ := row.(object)
			if textField(failure, "id") == finding {
				if evidence != nil {
					return "", ErrGaoriExcerptEvidence
				}
				evidence = failure
			}
		}
		if evidence == nil {
			return "", ErrGaoriExcerptEvidence
		}
	}
	value := evidence["excerpt_sha256"]
	if value == nil || value == "" {
		return "", nil
	}
	digest, _ := value.(string)
	if !validDigest("sha256:" + digest) {
		return "", ErrGaoriExcerptEvidence
	}
	return digest, nil
}

// VerifyGaoriExcerpt assembles a response only after checking the decoded
// bytes. Path redaction and JSON escaping happen after the digest comparison.
func VerifyGaoriExcerpt(show, excerpt ReadResult, attempt, finding, digest string) (ReadResult, error) {
	data := object{"attempt_id": attempt, "failure_id": finding, "digest_status": "legacy_unverified"}
	showData := show.data.(object)
	if redaction := boolField(showData, "redaction_configured"); redaction != nil {
		data["redaction_configured"] = *redaction
	}
	if digest != "" {
		doc, _ := excerpt.data.(object)
		content, ok := doc["content"].(string)
		if !ok || textField(doc, "failure_id") != finding ||
			!excerpt.MatchesGaoriAttempt(attempt) ||
			RawDigest([]byte(content)) != "sha256:"+digest {
			return ReadResult{}, ErrGaoriExcerptEvidence
		}
		if redaction := boolField(doc, "redaction_configured"); redaction != nil {
			if prior, present := data["redaction_configured"]; !present || prior == true {
				data["redaction_configured"] = *redaction
			}
		}
		data["digest_status"] = "verified"
		data["content"] = redactDisplayPaths(content)
	} else {
		_, schema := GaoriReadBinding("excerpt")
		excerpt = ReadResult{tool: domain.ToolGaori, id: "excerpt", remote: show.remote, meta: ReadMetadata{Schema: schema}}
	}
	excerpt.data, excerpt.hasData, excerpt.gaoriExcerptBound = data, true, true
	return excerpt, nil
}

func gaoriPageCursor(value any) (json.RawMessage, error) {
	// Publish only cursors that can make the round trip through --cursor.
	if value == nil {
		return rawJSON(nil), nil
	}
	token, ok := value.(string)
	if !ok || len(token) > 4096 || !gaoriCursorToken.MatchString(token) {
		return nil, ErrIncompatible
	}
	return rawJSON(token), nil
}

var gaoriCursorToken = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:+-]*$`)

func gaoriDisplayText(field, value string) (string, bool) {
	if IsPrivateRef(value) {
		return "", false
	}
	if field == "content" {
		return value, true // VerifyGaoriExcerpt already redacted it.
	}
	return value, !strings.Contains(value, ".gaori/") && !containsCLIPath(value, domain.ToolGaori)
}
