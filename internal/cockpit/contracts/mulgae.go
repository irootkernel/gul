package contracts

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

// ErrMulgaeCommandResult rejects Mulgae's native command-result documents
// (Interface Set §2.3). Gul never classifies or projects them.
var ErrMulgaeCommandResult = fmt.Errorf("%w: Mulgae native command result", ErrIncompatible)

// mulgaeProjection builds one closed DTO. revision is the verified
// source.revision of the read.
type mulgaeProjection func(doc object, revision string) object

type mulgaeRead struct {
	id, schema    string
	local, remote mulgaeProjection
}

// Delivered EPIC-021/022 Mulgae observation read bindings. A nil remote column
// keeps the read local.
var mulgaeReadSet = []mulgaeRead{
	{"runs list", "mulgae.runs-list/v1", mulgaeRunsLocal, mulgaeRunsRemote},
	{"status", "mulgae.run-status/v1", mulgaeStatusLocal, mulgaeStatusRemote},
	{"inspect", "mulgae.review-inspection/v1", mulgaeInspectionLocal, mulgaeInspectionRemote},
	{"findings", "mulgae.review-findings/v1", mulgaeFindingsLocal, mulgaeFindingsRemote},
	{"read-finding", "mulgae.finding-content/v1", projectMulgaeContent, nil},
	{"read-report", "mulgae.report-content/v1", projectMulgaeContent, nil},
}

// MulgaeReadIDs lists the admitted Mulgae reads in table order.
func MulgaeReadIDs() []string {
	ids := make([]string, 0, len(mulgaeReadSet))
	for _, row := range mulgaeReadSet {
		ids = append(ids, row.id)
	}
	return ids
}

// MulgaeReadBinding returns the exact schema admitted for a Mulgae read, or "".
func MulgaeReadBinding(id string) string {
	if row := mulgaeRow(id, ""); row != nil {
		return row.schema
	}
	return ""
}

func mulgaeRow(id, schema string) *mulgaeRead {
	for i := range mulgaeReadSet {
		if row := &mulgaeReadSet[i]; row.id == id && (schema == "" || row.schema == schema) {
			return row
		}
	}
	return nil
}

func isMulgaeCommandResult(doc object) bool {
	_, versioned := doc["schema_version"]
	schema, _ := doc["schema"].(string)
	return versioned || strings.HasPrefix(schema, "mulgae-command-result.")
}

// Field kinds of the closed Mulgae DTOs. Null counts as absent.
type mulgaeKind uint8

const (
	mulgaeText mulgaeKind = iota + 1
	mulgaeCount
	mulgaeFlag
	mulgaeTexts
	mulgaeRefs
	mulgaeRows
	mulgaeObject
)

type mulgaeField struct {
	kind  mulgaeKind
	valid func(string) bool // text and text-list filter
	rows  mulgaeFields      // row and object members
}

type mulgaeFields map[string]mulgaeField

var (
	mulgaeOID          = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	mulgaeToken        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:+-]*$`)
	mulgaeEncoded      = regexp.MustCompile(`^([A-Za-z0-9_-]+)\.[0-9a-f]+$`)
	mulgaeIntegerToken = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)
)

func mulgaeRunRef(text string) bool {
	id, ok := strings.CutPrefix(text, "aq:mulgae:run:")
	return ok && domain.MulgaeRunID(id)
}

func mulgaeProjectRef(text string) bool {
	_, err := anchors.ParseRef(text)
	return err == nil
}

func mulgaeHeadState(text string) bool {
	return oneOf(text, "resolved", "unborn", "not_applicable", "unknown")
}

func mulgaeMediaType(text string) bool {
	return oneOf(text, "application/json", "text/markdown")
}

func mulgaeEncoding(text string) bool {
	return text == "utf8"
}

// mulgaeSpec merges member sets. Later sets replace earlier members.
func mulgaeSpec(sets ...mulgaeFields) mulgaeFields {
	out := mulgaeFields{}
	for _, set := range sets {
		for key, field := range set {
			out[key] = field
		}
	}
	return out
}

// mulgaeTextFields declares text members with one optional filter.
func mulgaeTextFields(names string, valid func(string) bool) mulgaeFields {
	out := mulgaeFields{}
	for _, name := range strings.Fields(names) {
		out[name] = mulgaeField{kind: mulgaeText, valid: valid}
	}
	return out
}

// mulgaeCountFields declares non-negative integer members.
func mulgaeCountFields(names string) mulgaeFields {
	out := mulgaeFields{}
	for _, name := range strings.Fields(names) {
		out[name] = mulgaeField{kind: mulgaeCount}
	}
	return out
}

var (
	mulgaeRunIDField     = mulgaeTextFields("run_id", domain.MulgaeRunID)
	mulgaeSessionIDField = mulgaeTextFields("session_id", domain.MulgaeSessionID)
	mulgaeReason         = mulgaeSpec(mulgaeTextFields("code category", nil), mulgaeFields{"retryable": {kind: mulgaeFlag}})
	mulgaeLocalReason    = mulgaeSpec(mulgaeReason, mulgaeTextFields("message", nil))
	mulgaeAttempt        = mulgaeSpec(
		mulgaeTextFields("review_id attempt_id availability", nil),
		mulgaeTextFields("role", domain.MulgaeRole), mulgaeSessionIDField, mulgaeRunIDField,
		mulgaeTextFields("publication_receipt source_identity_sha256", domain.MulgaeDigest),
		mulgaeFields{"reused": {kind: mulgaeFlag}},
	)
	// Lineage, admission HEAD and refs, shared by run rows and the inspection.
	mulgaeLineage = mulgaeSpec(
		mulgaeTextFields("head_oid base_oid", mulgaeOID.MatchString),
		mulgaeTextFields("head_state", mulgaeHeadState),
		mulgaeTextFields("parent_run_ref", mulgaeRunRef),
		mulgaeTextFields("parent_run_id", domain.MulgaeRunID),
		mulgaeFields{"context_refs": {kind: mulgaeRefs}},
	)
	mulgaeRunRow = mulgaeSpec(
		mulgaeLineage, mulgaeRunIDField, mulgaeSessionIDField,
		mulgaeTextFields("kind run_state publication_status coverage_status content_verdict ci_decision run_type started_at updated_at completed_at scope", nil),
		mulgaeCountFields("role_path_total role_path_completed role_path_failed last_seq"),
		mulgaeTextFields("run_ref", mulgaeRunRef),
		mulgaeFields{
			"diagnostic_only": {kind: mulgaeFlag},
			"selected_roles":  {kind: mulgaeTexts, valid: domain.MulgaeRole},
		},
	)
	mulgaeRemoteRunsPage = mulgaeSpec(
		mulgaeTextFields("project_ref", mulgaeProjectRef),
		mulgaeTextFields("project_binding", domain.MulgaeDigest),
		mulgaeCountFields("omitted_count"),
		mulgaeFields{
			"runs":    {kind: mulgaeRows, rows: mulgaeRunRow},
			"reasons": {kind: mulgaeRows, rows: mulgaeReason},
		},
	)
	mulgaeLocalRunsPage = mulgaeSpec(mulgaeRemoteRunsPage, mulgaeFields{"reasons": {kind: mulgaeRows, rows: mulgaeLocalReason}})
	mulgaeRemoteStatus  = mulgaeSpec(
		mulgaeRunRow, mulgaeTextFields("terminal_cause terminal_phase", nil),
		mulgaeFields{
			"composite_attempts": {kind: mulgaeRows, rows: mulgaeAttempt},
			"reasons":            {kind: mulgaeRows, rows: mulgaeReason},
		},
	)
	mulgaeLocalStatus = mulgaeSpec(mulgaeRemoteStatus, mulgaeFields{"reasons": {kind: mulgaeRows, rows: mulgaeLocalReason}})
	mulgaeFinding     = mulgaeSpec(
		mulgaeTextFields("confidence lifecycle fingerprint provider title", nil),
		mulgaeTextFields("id", domain.MulgaeFindingID),
		mulgaeTextFields("severity", domain.MulgaeSeverity),
		mulgaeTextFields("role", domain.MulgaeRole),
	)
	mulgaeRemoteFindingsPage = mulgaeSpec(
		mulgaeCountFields("returned_count finding_count"),
		mulgaeTextFields("minimum_severity", domain.MulgaeSeverity),
		mulgaeFields{
			"findings": {kind: mulgaeRows, rows: mulgaeFinding},
			"reasons":  {kind: mulgaeRows, rows: mulgaeReason},
		},
	)
	mulgaeLocalFindingsPage = mulgaeSpec(mulgaeRemoteFindingsPage, mulgaeFields{"reasons": {kind: mulgaeRows, rows: mulgaeLocalReason}})
	mulgaeRequirementItem   = mulgaeSpec(
		mulgaeTextFields("verdict origin reason", nil),
		mulgaeTextFields("requirement_id", domain.MulgaeRequirementID),
		mulgaeTextFields("owner_role", domain.MulgaeRole),
		mulgaeTextFields("content_sha256", domain.MulgaeDigest),
		mulgaeCountFields("content_byte_length"),
	)
	mulgaeRequirements = mulgaeSpec(
		mulgaeTextFields("availability", nil),
		mulgaeCountFields("evaluated_count selected_count"),
		mulgaeTextFields("next_cursor", MulgaeCursorSafe),
		mulgaeFields{"items": {kind: mulgaeRows, rows: mulgaeRequirementItem}},
	)
	mulgaeRoleReport = mulgaeSpec(
		mulgaeTextFields("role", domain.MulgaeRole), mulgaeCountFields("byte_length"),
		mulgaeTextFields("sha256", domain.MulgaeDigest),
	)
	mulgaeRemoteInspection = mulgaeSpec(
		mulgaeLineage, mulgaeRemoteFindingsPage, mulgaeRunIDField, mulgaeSessionIDField,
		mulgaeTextFields("kind review_id run_state run_type scope publication_state publication_status ci_decision content_verdict coverage_status structured_extraction_status terminal_cause terminal_phase started_at updated_at completed_at", nil),
		mulgaeTextFields("run_ref", mulgaeRunRef),
		mulgaeTextFields("publication_receipt", domain.MulgaeDigest),
		mulgaeCountFields("role_path_total role_path_completed role_path_failed last_seq"),
		mulgaeFields{
			"diagnostic_only":    {kind: mulgaeFlag},
			"selected_roles":     {kind: mulgaeTexts, valid: domain.MulgaeRole},
			"composite_attempts": {kind: mulgaeRows, rows: mulgaeAttempt},
			"role_reports":       {kind: mulgaeRows, rows: mulgaeRoleReport},
			"requirements":       {kind: mulgaeObject, rows: mulgaeRequirements},
		},
	)
	mulgaeLocalInspection = mulgaeSpec(mulgaeRemoteInspection, mulgaeFields{"reasons": {kind: mulgaeRows, rows: mulgaeLocalReason}})
	mulgaeContent         = mulgaeSpec(
		mulgaeRunIDField,
		mulgaeTextFields("finding_id", domain.MulgaeFindingID),
		mulgaeTextFields("role", domain.MulgaeRole),
		mulgaeTextFields("requirement_id", domain.MulgaeRequirementID),
		mulgaeTextFields("media_type", mulgaeMediaType),
		mulgaeTextFields("encoding", mulgaeEncoding),
		mulgaeCountFields("offset next_offset total_bytes returned_bytes"),
		mulgaeTextFields("content_sha256 publication_receipt", domain.MulgaeDigest),
		mulgaeFields{"reasons": {kind: mulgaeRows, rows: mulgaeLocalReason}},
	)
)

// mulgaeShapes is the type schema validated at decode time. Each entry is the
// widest DTO of its read.
var mulgaeShapes = map[string]mulgaeFields{
	"runs list": mulgaeLocalRunsPage, "status": mulgaeLocalStatus, "inspect": mulgaeLocalInspection, "findings": mulgaeLocalFindingsPage,
	"read-finding": mulgaeSpec(mulgaeContent, mulgaeTextFields("content", nil)),
	"read-report":  mulgaeSpec(mulgaeContent, mulgaeTextFields("content", nil)),
}

func mulgaeInteger(value any) bool {
	number, ok := value.(json.Number)
	return ok && uintField(object{"n": number}, "n") != nil
}

// mulgaeTyped reports whether every present member has its declared type.
func mulgaeTyped(doc object, fields mulgaeFields) bool {
	for key, field := range fields {
		value, present := doc[key]
		if !present || value == nil {
			continue
		}
		var ok bool
		switch field.kind {
		case mulgaeText:
			_, ok = value.(string)
		case mulgaeCount:
			ok = mulgaeInteger(value)
		case mulgaeFlag:
			_, ok = value.(bool)
		case mulgaeTexts, mulgaeRefs:
			items, list := value.([]any)
			ok = list && !slices.ContainsFunc(items, func(item any) bool { _, text := item.(string); return !text })
		case mulgaeRows:
			items, list := value.([]any)
			ok = list && !slices.ContainsFunc(items, func(item any) bool {
				row, isRow := item.(object)
				return !isRow || !mulgaeTyped(row, field.rows)
			})
		case mulgaeObject:
			nested, isObject := value.(object)
			ok = isObject && mulgaeTyped(nested, field.rows)
		}
		if !ok {
			return false
		}
	}
	return true
}

func mulgaeNullableText(doc object, key string) bool {
	value, present := doc[key]
	if !present {
		return false
	}
	if value == nil {
		return true
	}
	_, isText := value.(string)
	return isText
}

// validateMulgaeDocument checks the delivered required members and member
// types, then both cursors. A violation is a contract mismatch.
func validateMulgaeDocument(id string, data any, page object) (json.RawMessage, error) {
	doc, ok := data.(object)
	text := func(key string, valid func(string) bool) bool {
		value, isText := doc[key].(string)
		return isText && (valid == nil || valid(value))
	}
	list := func(key string) bool { _, isList := doc[key].([]any); return isList }
	if ok {
		switch id {
		case "runs list":
			rows, _ := doc["runs"].([]any)
			ok = list("runs") && mulgaeInteger(doc["omitted_count"]) && !slices.ContainsFunc(rows, func(item any) bool {
				row, isRow := item.(object)
				run, _ := row["run_id"].(string)
				return !isRow || !domain.MulgaeRunID(run) || !mulgaeNullableText(row, "run_state") ||
					!oneOf(textField(row, "kind"), "status_read", "diagnostic_status_read")
			})
		case "status":
			ok = text("run_id", domain.MulgaeRunID) && mulgaeNullableText(doc, "run_state") &&
				oneOf(textField(doc, "kind"), "status_read", "diagnostic_status_read")
		case "inspect":
			kind := textField(doc, "kind")
			statusShaped := oneOf(kind, "status_read", "diagnostic_status_read")
			_, hasFindings := doc["findings"]
			ok = text("run_id", domain.MulgaeRunID) && mulgaeNullableText(doc, "run_state") &&
				((statusShaped && !hasFindings) || (kind == "review_inspected" && list("findings")))
		case "findings":
			ok = list("findings") && mulgaeInteger(doc["returned_count"]) &&
				textField(doc, "kind") == "findings_listed"
		case "read-finding", "read-report":
			_, hasKind := doc["kind"]
			next, hasNext := doc["next_offset"]
			nextOK := hasNext
			if hasNext && next != nil {
				n := uintField(doc, "next_offset")
				nextOK = n != nil && *n >= 1
			}
			mediaType := textField(doc, "media_type")
			mediaOK := mediaType == "application/json"
			if id == "read-report" {
				if req, hasReq := doc["requirement_id"]; hasReq {
					_, hasRole := doc["role"]
					_, reqText := req.(string)
					mediaOK = reqText && !hasRole && mediaType == "application/json"
				} else {
					mediaOK = mediaType == "text/markdown"
				}
			}
			ok = !hasKind && text("content", nil) && mulgaeInteger(doc["offset"]) &&
				mulgaeInteger(doc["total_bytes"]) && mulgaeInteger(doc["returned_bytes"]) &&
				text("content_sha256", domain.MulgaeDigest) && nextOK &&
				mediaOK && text("encoding", mulgaeEncoding) && list("reasons")
		default:
			ok = false
		}
	}
	if !ok || !mulgaeTyped(doc, mulgaeShapes[id]) {
		return nil, fmt.Errorf("%w: malformed Mulgae %s document", ErrIncompatible, id)
	}
	requirements, _ := doc["requirements"].(object)
	value, present := requirements["next_cursor"]
	if _, err := mulgaeCursor(value, present); err != nil {
		return nil, err
	}
	value, present = page["next_cursor"]
	return mulgaeCursor(value, present)
}

// MulgaeCursorSafe applies the surface checks to a native Mulgae cursor: a
// bounded non-path token that names no private ref. A cursor of the known
// <base64url>.<hex> form must carry a JSON payload; the payload text and
// every string in it are checked too. Any other payload fails closed.
func MulgaeCursorSafe(text string) bool {
	if len(text) > 4096 || !mulgaeToken.MatchString(text) || haepariUnsafe(text) {
		return false
	}
	match := mulgaeEncoded.FindStringSubmatch(text)
	if match == nil {
		return true
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(match[1])
	if err != nil || haepariUnsafe(string(raw)) {
		return false
	}
	var payload any
	if json.Unmarshal(raw, &payload) != nil {
		return false
	}
	safe := true
	var walk func(any)
	walk = func(value any) {
		switch v := value.(type) {
		case string:
			safe = safe && !haepariUnsafe(v)
		case []any:
			for _, item := range v {
				walk(item)
			}
		case map[string]any:
			for key, item := range v {
				walk(key)
				walk(item)
			}
		}
	}
	walk(payload)
	return safe
}

// mulgaeCursor accepts a safe string cursor. Null or absence means no page.
func mulgaeCursor(value any, present bool) (json.RawMessage, error) {
	switch v := value.(type) {
	case nil:
		if present {
			return rawJSON(nil), nil
		}
		return nil, nil
	case string:
		if MulgaeCursorSafe(v) {
			return rawJSON(v), nil
		}
	}
	return nil, fmt.Errorf("%w: unsafe Mulgae cursor", ErrIncompatible)
}

// projectMulgae selects the local or remote column of mulgaeReadSet.
func projectMulgae(result ReadResult, remote bool) (object, error) {
	row := mulgaeRow(result.id, result.meta.Schema)
	doc, ok := result.data.(object)
	if row == nil || !result.hasData || !ok || remote && (row.remote == nil || !result.remote) {
		return nil, ErrRemoteProjection
	}
	project := row.local
	if remote {
		project = row.remote
	}
	out := project(doc, result.meta.Revision)
	stripMulgaeURIs(out, row.remote == nil)
	return out, nil
}

// mulgaeScalars copies the declared members. Strings holding a host path or a
// private ref are dropped whole on every ingress.
func mulgaeScalars(doc object, fields mulgaeFields) object {
	out := object{}
	for key, field := range fields {
		value, present := doc[key]
		if !present || value == nil {
			continue
		}
		switch field.kind {
		case mulgaeText:
			if text, ok := value.(string); ok && !haepariUnsafe(text) && (field.valid == nil || field.valid(text)) {
				out[key] = text
			}
		case mulgaeCount, mulgaeFlag:
			out[key] = value
		case mulgaeTexts:
			var kept []any
			for _, item := range value.([]any) {
				if text := item.(string); !haepariUnsafe(text) && (field.valid == nil || field.valid(text)) {
					kept = append(kept, text)
				}
			}
			if kept != nil {
				out[key] = kept
			}
		case mulgaeRefs:
			if refs := publicContextRefs(value); len(refs) != 0 {
				out[key] = refs
			}
		case mulgaeRows:
			rows := make([]any, 0)
			for _, item := range value.([]any) {
				rows = append(rows, mulgaeScalars(item.(object), field.rows))
			}
			out[key] = rows
		case mulgaeObject:
			out[key] = mulgaeScalars(value.(object), field.rows)
		}
	}
	return out
}

func mulgaeRunsLocal(doc object, _ string) object  { return mulgaeScalars(doc, mulgaeLocalRunsPage) }
func mulgaeRunsRemote(doc object, _ string) object { return mulgaeScalars(doc, mulgaeRemoteRunsPage) }

func mulgaeStatusLocal(doc object, revision string) object {
	return projectMulgaeStatus(doc, revision, false)
}

func mulgaeStatusRemote(doc object, revision string) object {
	return projectMulgaeStatus(doc, revision, true)
}

// projectMulgaeStatus drops the native publication_receipt and sets the
// verified receipt only when the terminal rule holds. reasons[].message stays
// local.
func projectMulgaeStatus(doc object, revision string, remote bool) object {
	fields := mulgaeLocalStatus
	if remote {
		fields = mulgaeRemoteStatus
	}
	out := mulgaeScalars(doc, fields)
	if receipt := mulgaeReceipt(doc, revision); receipt != "" {
		out["publication_receipt"] = receipt
	}
	return out
}

func mulgaeInspectionLocal(doc object, _ string) object {
	return mulgaeScalars(doc, mulgaeLocalInspection)
}

func mulgaeInspectionRemote(doc object, _ string) object {
	return mulgaeScalars(doc, mulgaeRemoteInspection)
}

func mulgaeFindingsLocal(doc object, _ string) object {
	return mulgaeScalars(doc, mulgaeLocalFindingsPage)
}

func mulgaeFindingsRemote(doc object, _ string) object {
	return mulgaeScalars(doc, mulgaeRemoteFindingsPage)
}

func projectMulgaeContent(doc object, _ string) object {
	out := mulgaeScalars(doc, mulgaeContent)
	if text, ok := doc["content"].(string); ok {
		out["content"] = redactMulgaeContent(text)
	}
	return out
}

func mulgaeTerminal(state string) bool {
	return oneOf(state, "completed", "degraded", "failed", "cancelled")
}

// mulgaeComputedStatusRevision reproduces Mulgae's computed fallback revision
// for mulgae.run-status/v1: sha256 of canonical JSON
// ["mulgae.run-status/v1", {"run": run_id}, dataWithoutContextRefsAndRevision].
func mulgaeComputedStatusRevision(doc object) (string, bool) {
	runID, ok := doc["run_id"].(string)
	if !ok || runID == "" {
		return "", false
	}
	input := make(object, len(doc))
	for name, value := range doc {
		if name == "context_refs" || name == "revision" {
			continue
		}
		input[name] = value
	}
	if _, present := input["next_cursor"]; present {
		input["next_cursor"] = nil
	}
	var out bytes.Buffer
	if !writeMulgaeCanonicalJSON(&out, []any{"mulgae.run-status/v1", object{"run": runID}, input}) {
		return "", false
	}
	sum := sha256.Sum256(out.Bytes())
	return "sha256:" + hex.EncodeToString(sum[:]), true
}

func encodeMulgaeCanonicalString(out *bytes.Buffer, value string) bool {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return false
	}
	out.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return true
}

func writeMulgaeCanonicalJSON(out *bytes.Buffer, value any) bool {
	switch v := value.(type) {
	case nil:
		out.WriteString("null")
	case bool:
		if v {
			out.WriteString("true")
		} else {
			out.WriteString("false")
		}
	case json.Number:
		if !mulgaeIntegerToken.MatchString(string(v)) {
			return false
		}
		out.WriteString(string(v))
	case string:
		return encodeMulgaeCanonicalString(out, v)
	case []any:
		out.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				out.WriteByte(',')
			}
			if !writeMulgaeCanonicalJSON(out, item) {
				return false
			}
		}
		out.WriteByte(']')
	case object:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		out.WriteByte('{')
		for i, key := range keys {
			if i > 0 {
				out.WriteByte(',')
			}
			if !encodeMulgaeCanonicalString(out, key) {
				return false
			}
			out.WriteByte(':')
			if !writeMulgaeCanonicalJSON(out, v[key]) {
				return false
			}
		}
		out.WriteByte('}')
	default:
		return false
	}
	return true
}

// mulgaeReceipt returns the verified publication receipt of a terminal,
// committed, non-diagnostic run status, or "". The receipt is the status
// source.revision, compared for equality only (R4-16). Delivered status_read
// documents omit diagnostic_only when non-diagnostic; explicit null or true
// fails closed. Even a committed status_read falls back to a computed SHA-256
// observation revision when project binding is unavailable or unstable; that
// computed digest is never a publication receipt.
func mulgaeReceipt(doc object, revision string) string {
	if textField(doc, "kind") != "status_read" {
		return ""
	}
	if rawDiag, present := doc["diagnostic_only"]; present {
		flag, ok := rawDiag.(bool)
		if !ok || flag {
			return ""
		}
	}
	if !mulgaeTerminal(textField(doc, "run_state")) ||
		textField(doc, "publication_status") != "committed" || !domain.MulgaeDigest(revision) {
		return ""
	}
	if computed, ok := mulgaeComputedStatusRevision(doc); !ok || revision == computed {
		return ""
	}
	return revision
}

// MulgaeTerminalReceipt returns the receipt that addresses the inspection and
// findings of a terminal run status, or "" when the status fetches nothing.
func MulgaeTerminalReceipt(result ReadResult) string {
	doc, ok := result.data.(object)
	if result.tool != domain.ToolMulgae || result.id != "status" || !result.hasData || !ok {
		return ""
	}
	return mulgaeReceipt(doc, result.meta.Revision)
}

var mulgaeLocatorKeys = strings.Fields("final_artifact_uri role_report_uris detail_uri evidence requirement_content_uris review_artifact_uri artifact_uri evidence_resource_uri content_path")

func mulgaeDecoded(text string) string {
	for range 2 {
		next, err := url.PathUnescape(text)
		if err != nil || next == text {
			break
		}
		text = next
	}
	return text
}

// stripMulgaeURIs removes Mulgae private artifact locators from a DTO at any
// depth. Gul never opens them. A content DTO keeps its content field, which
// redactMulgaeContent has already redacted.
func stripMulgaeURIs(doc object, content bool) {
	locator := func(text string) bool {
		for _, form := range []string{strings.ToLower(text), strings.ToLower(mulgaeDecoded(text))} {
			if strings.Contains(form, ".mulgae/") || strings.Contains(form, "mulgae://") {
				return true
			}
		}
		return false
	}
	var clean func(value any) (any, bool)
	clean = func(value any) (any, bool) {
		switch v := value.(type) {
		case string:
			return v, !locator(v)
		case []any:
			kept := v[:0]
			for _, item := range v {
				if next, keep := clean(item); keep {
					kept = append(kept, next)
				}
			}
			return kept, true
		case object:
			for key, item := range v {
				if slices.Contains(mulgaeLocatorKeys, key) {
					delete(v, key)
				} else if next, keep := clean(item); keep {
					v[key] = next
				} else {
					delete(v, key)
				}
			}
			return v, true
		}
		return value, true
	}
	for key, value := range doc {
		if content && key == "content" {
			continue
		}
		if slices.Contains(mulgaeLocatorKeys, key) {
			delete(doc, key)
		} else if next, keep := clean(value); keep {
			doc[key] = next
		} else {
			delete(doc, key)
		}
	}
}

var (
	mulgaeContentToken = regexp.MustCompile(`\S+`)
	// A bearer credential spans two tokens, so it is replaced as one span.
	mulgaeBearer = regexp.MustCompile(`(?i)\bbearer\s+\S+`)
)

// redactMulgaeContent keeps the prose of local content and replaces each
// bearer credential, each token naming a private ref or a Mulgae locator,
// then each host path.
func redactMulgaeContent(text string) string {
	text = mulgaeBearer.ReplaceAllString(text, "[redacted]")
	text = mulgaeContentToken.ReplaceAllStringFunc(text, func(token string) string {
		for _, form := range []string{strings.ToLower(token), strings.ToLower(mulgaeDecoded(token))} {
			if strings.Contains(form, ".mulgae/") || strings.Contains(form, "mulgae://") {
				return "[redacted]"
			}
		}
		if IsPrivateRef(token) {
			return "[redacted]"
		}
		return token
	})
	return redactDisplayPaths(text)
}
