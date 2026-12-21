package contracts

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/domain"
)

type EnvelopeProfile string

const (
	ProfileAquarium  EnvelopeProfile = "aquarium"
	ProfileSorage    EnvelopeProfile = "sorage.envelope/v1"
	ProfileHaeryong  EnvelopeProfile = "haeryong.v1"
	ProfileHaepari   EnvelopeProfile = "haepari.envelope/v1"
	ProfilePodway    EnvelopeProfile = "podway.output/v4"
	ProfileGaori     EnvelopeProfile = "gaori"
	ProfileSanho     EnvelopeProfile = "sanho"
	ProfileGaebokchi EnvelopeProfile = "gaebokchi"
)

const (
	sorageSchema              = "sorage.envelope/v1"
	haepariSchema             = "haepari.envelope/v1"
	observerSchema            = "haepari.observer/v1"
	podwaySchema              = "podway.output/v4"
	podwayErrorSchema         = "podway.error/v2"
	usageSchema               = "gaebokchi.usage-snapshot/v1"
	podwayStatusV1            = "podway.scoped-compact-status-result/v1"
	podwayObserveV8           = "podway.observation-result/v8"
	podwayDAGV1               = "podway.successor-history-dag-result/v1"
	podwayAttemptsV1          = "podway.successor-history-attempts-result/v1"
	podwayBlockersV1          = "podway.successor-history-blockers-result/v1"
	podwayGoalsV1             = "podway.successor-goal-revision-history-result/v1"
	podwayItemV1              = "podway.successor-history-item-result/v1"
	podwayGroupListV1         = "podway.successor-group-list-result/v1"
	podwayGroupShowV1         = "podway.successor-group-show-result/v1"
	podwayPriorWorkV1         = "podway.successor-history-prior-work-result/v1"
	podwayArchiveListV2       = "podway.session-archive-list-result/v2"
	PodwayArchiveListV3       = "podway.session-archive-list-result/v3"
	podwayArchiveShowV1       = "podway.successor-session-archive-show-result/v1"
	PodwaySessionContextV1    = "podway.session-context-result/v1"
	PodwayArchiveDefaultLimit = 32
	PodwayArchiveMaxLimit     = 64
)

// ReadRegistration comes from Gul's allowlist and a verified producer
// declaration. Schemas are per-read, including the inner schema for Podway.
type ReadRegistration struct {
	Tool         domain.ToolID
	ID           string
	Profile      EnvelopeProfile
	Operation    string // Native Haepari operation. The events read defaults to "events".
	Schemas      []string
	Remote       bool
	RemoteFields []string // Optional pinned scalar DTO, scoped to this exact operation and schema.
	ToolVersion  string
	Errors       []ErrorEntry // Verified published or pin-bound error table.
	Class        string       // Verified manifest class of the operation, if any.
}

type ReadInput struct {
	Body               []byte
	Stderr             []byte
	HTTPStatus         int
	ExitCode           *int // nil for a service response
	PodwayArchiveLimit int  // Zero uses the archive v3 default.
}

type ReadMetadata struct {
	Schema      string
	Operation   string
	ToolVersion string
	RequestID   string
	Revision    string
	ETag        string
	GeneratedAt string
	ObservedAt  string
	Stale       *bool
	Sequence    *uint64
	NextCursor  json.RawMessage // Retains string, number or explicit null.
	More        *bool
}

type ReadResult struct {
	remoteFields      []string
	tool              domain.ToolID
	id                string
	remote            bool
	meta              ReadMetadata
	data              any
	hasData           bool
	gaoriExcerptBound bool
	failure           *RemoteError
	nativeError       json.RawMessage
	workspace         json.RawMessage
	stderr            []byte
	// Cancelled marks an interrupted usage read with no replacement snapshot.
	Cancelled bool `json:"-"`
}

func (r ReadResult) Metadata() ReadMetadata {
	meta := r.meta
	meta.NextCursor = slices.Clone(meta.NextCursor)
	if meta.More != nil {
		more := *meta.More
		meta.More = &more
	}
	if meta.Stale != nil {
		stale := *meta.Stale
		meta.Stale = &stale
	}
	if meta.Sequence != nil {
		seq := *meta.Sequence
		meta.Sequence = &seq
	}
	return meta
}

func (r ReadResult) Failure() (RemoteError, bool) {
	if r.failure == nil {
		return RemoteError{}, false
	}
	return *r.failure, true
}

func (r ReadResult) KeepSnapshot() bool { return r.Cancelled }

func (r ReadResult) HasData() bool { return r.hasData }

// LocalData returns a fresh JSON document for Mac-local rendering.
func (r ReadResult) LocalData() json.RawMessage {
	if !r.hasData {
		return nil
	}
	return rawJSON(r.data)
}

// LocalWorkspace returns the Podway workspace, including its Mac-only root.
func (r ReadResult) LocalWorkspace() json.RawMessage { return slices.Clone(r.workspace) }

func (r ReadResult) LocalDiagnostics() (body json.RawMessage, stderr []byte) {
	return slices.Clone(r.nativeError), slices.Clone(r.stderr)
}

var nativeProfiles = map[domain.ToolID]EnvelopeProfile{
	domain.ToolSorage: ProfileSorage, domain.ToolHaeryong: ProfileHaeryong,
	domain.ToolHaepari: ProfileHaepari, domain.ToolPodway: ProfilePodway,
	domain.ToolGaori: ProfileGaori, domain.ToolMulgae: ProfileAquarium,
	domain.ToolSanho: ProfileSanho, domain.ToolGaebokchi: ProfileGaebokchi,
}

func DecodeRead(reg ReadRegistration, input ReadInput) (ReadResult, error) {
	native, known := nativeProfiles[reg.Tool]
	cli := oneOf(string(reg.Tool), "podway", "gaori", "mulgae", "sanho", "gaebokchi")
	if !known || reg.ID == "" && reg.Tool != domain.ToolGaebokchi || cli != (input.ExitCode != nil) ||
		reg.Profile != native && (reg.Profile != ProfileAquarium || cli) {
		return ReadResult{}, fmt.Errorf("%w: unregistered envelope profile or transport status", ErrIncompatible)
	}
	doc, err := jsonObject(input.Body)
	result := ReadResult{tool: reg.Tool, id: reg.ID, remote: reg.Remote, remoteFields: slices.Clone(reg.RemoteFields), stderr: slices.Clone(input.Stderr)}
	if reg.Profile == ProfileGaebokchi {
		return result.decodeUsage(reg, input, doc, err)
	}
	if err != nil {
		return ReadResult{}, err
	}
	// Checked before every other path, so these bytes are never classified.
	if reg.Tool == domain.ToolMulgae && isMulgaeCommandResult(doc) {
		return ReadResult{}, ErrMulgaeCommandResult
	}
	schema, schemaPresent := doc["schema"]
	if _, ok := schema.(string); schemaPresent && !ok {
		return ReadResult{}, fmt.Errorf("%w: response schema is not a string", ErrIncompatible)
	}
	switch reg.Profile {
	case ProfileAquarium, ProfileGaori:
		return result.decodeAquarium(reg, input, doc)
	case ProfileSorage, ProfileHaeryong, ProfileHaepari:
		return result.decodeService(reg, input, doc)
	case ProfilePodway:
		return result.decodePodway(reg, input, doc)
	case ProfileSanho:
		return result.decodeSanho(reg, doc)
	}
	return ReadResult{}, ErrIncompatible
}

func (r ReadResult) decodeAquarium(reg ReadRegistration, input ReadInput, doc object) (ReadResult, error) {
	schema := textField(doc, "schema")
	isError := schema == string(reg.Tool)+".error/v1"
	if !isError && (!aquariumSchema(reg.Tool, schema) || !slices.Contains(reg.Schemas, schema) || unsuccessful(input)) {
		return ReadResult{}, fmt.Errorf("%w: unregistered Aquarium response", ErrIncompatible)
	}
	r.meta.Schema = schema
	r.meta.RequestID = textField(doc, "request_id")
	if input.ExitCode != nil {
		r.meta.ToolVersion = textField(doc, "tool_version")
		version := strings.TrimPrefix(r.meta.ToolVersion, "v")
		if version == "" || reg.ToolVersion != "" && version != strings.TrimPrefix(reg.ToolVersion, "v") {
			return ReadResult{}, fmt.Errorf("%w: CLI response version", ErrIncompatible)
		}
	}
	if isError {
		if input.ExitCode != nil && *input.ExitCode == 0 {
			return ReadResult{}, fmt.Errorf("%w: CLI error envelope with exit code 0", ErrIncompatible)
		}
		native, _ := doc["error"].(object)
		return r.fail(reg, native), nil
	}
	if _, present := doc["error"]; present {
		return ReadResult{}, ErrIncompatible
	}
	r.meta.Revision = textField(doc, "revision")
	if input.ExitCode != nil {
		source, _ := doc["source"].(object)
		r.meta.Revision = textField(source, "revision")
		if r.meta.Revision == "" {
			return ReadResult{}, fmt.Errorf("%w: missing CLI source revision", ErrIncompatible)
		}
		r.meta.Sequence = uintField(source, "sequence")
		r.meta.ObservedAt = textField(source, "observed_at")
		r.meta.Stale = boolField(source, "stale")
		r.meta.GeneratedAt = textField(doc, "generated_at")
		page, _ := doc["page"].(object)
		if reg.Profile == ProfileGaori {
			data, _ := doc["data"].(object)
			switch reg.ID {
			case "runs list":
				value, present := page["next_cursor"]
				if _, runs := data["runs"].([]any); !runs || !present || uintField(data, "skipped_runs") == nil {
					return ReadResult{}, fmt.Errorf("%w: incomplete Gaori list page", ErrIncompatible)
				}
				cursor, err := gaoriPageCursor(value)
				if err != nil {
					return ReadResult{}, err
				}
				r.meta.NextCursor = cursor
			case GaoriConfigCheckID:
				if uintField(data, "schema_version") == nil {
					return ReadResult{}, fmt.Errorf("%w: invalid Gaori config schema version", ErrIncompatible)
				}
			}
		} else if reg.Tool == domain.ToolMulgae {
			cursor, err := validateMulgaeDocument(reg.ID, doc["data"], page)
			if err != nil {
				return ReadResult{}, err
			}
			r.meta.NextCursor = cursor
		} else {
			r.meta.NextCursor = cursorField(page, "next_cursor")
		}
	} else {
		r.meta.NextCursor = cursorField(doc, "next_cursor")
	}
	return r.success(doc, "data")
}

func aquariumSchema(tool domain.ToolID, schema string) bool {
	document, ok := strings.CutPrefix(schema, string(tool)+".")
	name, major, version := strings.Cut(document, "/v")
	return ok && version && name != "" && !strings.Contains(name, "/") && decimalToken(major)
}

func decimalToken(value string) bool {
	if value == "" || len(value) > 1 && value[0] == '0' {
		return false
	}
	return strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) == -1
}

func (r ReadResult) decodeService(reg ReadRegistration, input ReadInput, doc object) (ReadResult, error) {
	schema := textField(doc, "schema")
	switch reg.Profile {
	case ProfileSorage:
		if _, present := doc["schema"]; !present {
			schema = sorageSchema
		}
		if schema != sorageSchema {
			return ReadResult{}, ErrIncompatible
		}
		meta, _ := doc["meta"].(object)
		r.meta.RequestID = textField(meta, "requestId")
	case ProfileHaeryong:
		if _, present := doc["schema"]; !present {
			schema = soleSchema(reg)
		}
		r.meta.RequestID = textField(doc, "request_id")
	case ProfileHaepari:
		operation := reg.Operation
		if reg.ID == "events" {
			if !oneOf(operation, "", "events") {
				return ReadResult{}, fmt.Errorf("%w: Haepari events registration", ErrIncompatible)
			}
			operation = "events"
		}
		switch schema {
		case haepariSchema:
			r.meta.Operation = textField(doc, "operation")
			if strings.TrimSpace(operation) == "" || r.meta.Operation != operation {
				return ReadResult{}, fmt.Errorf("%w: Haepari operation does not match the registered read", ErrIncompatible)
			}
		case observerSchema:
			if operation != "events" {
				return ReadResult{}, fmt.Errorf("%w: Haepari observer record requires an events read", ErrIncompatible)
			}
		default:
			return ReadResult{}, ErrIncompatible
		}
	}
	if schema == "" || !slices.Contains(reg.Schemas, schema) {
		return ReadResult{}, fmt.Errorf("%w: unregistered service response", ErrIncompatible)
	}
	r.meta.Schema = schema
	if reg.Profile == ProfileHaepari && schema == observerSchema {
		return r.decodeObserver(reg, input, doc)
	}
	native, isError := doc["error"].(object)
	if reg.Profile == ProfileHaeryong {
		_, rejection, ok := haeryongEnvelope(doc, input.HTTPStatus)
		if !ok {
			return ReadResult{}, ErrIncompatible
		}
		if rejection != nil {
			failure, _ := ClassifyServiceError(reg.Profile, reg.Errors, input.HTTPStatus, input.Body)
			r.failure, r.nativeError = &failure, rawJSON(rejection)
			return r, nil
		}
	} else {
		ok, declared := doc["ok"].(bool)
		if !declared || ok && isError {
			return ReadResult{}, ErrIncompatible
		}
		if !ok {
			return r.fail(reg, native), nil
		}
	}
	if unsuccessful(input) {
		return ReadResult{}, ErrIncompatible
	}
	data, _ := doc["data"].(object)
	if reg.Profile == ProfileSorage {
		if data != nil {
			r.meta.NextCursor = cursorField(data, "nextCursor")
			if len(r.meta.NextCursor) == 0 {
				r.meta.NextCursor = cursorField(data, "next_cursor")
			}
		}
	} else {
		r.meta.NextCursor = cursorField(data, "next_cursor")
	}
	switch reg.Profile {
	case ProfileHaeryong:
		r.meta.Revision = textField(data, "revision")
		r.meta.ETag = textField(data, "etag")
	case ProfileHaepari:
		if data == nil {
			return ReadResult{}, ErrIncompatible
		}
		r.meta.More = boolField(data, "more")
		if r.meta.Operation == "events" {
			projected, err := ProjectHaepariEvent(data)
			if err != nil {
				return ReadResult{}, err
			}
			doc["data"] = projected
		}
	}
	return r.success(doc, "data")
}

func (r ReadResult) decodeObserver(reg ReadRegistration, input ReadInput, doc object) (ReadResult, error) {
	recordType := textField(doc, "type")
	if recordType == "error" {
		native, _ := doc["error"].(object)
		return r.fail(reg, native), nil
	}
	if unsuccessful(input) || !oneOf(recordType, "page", "resync", "heartbeat", "end") {
		return ReadResult{}, ErrIncompatible
	}
	projected, err := ProjectHaepariEvent(doc)
	if err != nil {
		return ReadResult{}, err
	}
	batch, _ := doc["events"].(object)
	r.meta.NextCursor = cursorField(batch, "next_cursor")
	r.meta.More = boolField(batch, "more")
	r.data, r.hasData = projected, true
	return r, nil
}

func (r ReadResult) decodePodway(reg ReadRegistration, input ReadInput, doc object) (ReadResult, error) {
	r.meta.RequestID = textField(doc, "request_id")
	r.meta.GeneratedAt = textField(doc, "generated_at")
	switch textField(doc, "schema") {
	case podwayErrorSchema:
		r.meta.Schema = podwayErrorSchema
		r.nativeError = rawJSON(doc)
		failure := unknownToolError()
		code, bodyExit := textField(doc, "code"), uintField(doc, "exit_code")
		if *input.ExitCode > 0 && bodyExit != nil && *bodyExit == uint64(*input.ExitCode) {
			for _, entry := range reg.Errors {
				if entry.Code == code && entry.ExitCode != nil && *entry.ExitCode == *input.ExitCode {
					failure = classifyError(ProfilePodway, []ErrorEntry{entry}, errorEvidence{code: code}, false)
					break
				}
			}
		}
		r.failure = &failure
		return r, nil
	case podwaySchema:
		result, _ := doc["result"].(object)
		r.meta.Schema = textField(result, "schema")
		if r.meta.Schema == "" || !slices.Contains(reg.Schemas, r.meta.Schema) || unsuccessful(input) {
			return ReadResult{}, fmt.Errorf("%w: unregistered Podway result", ErrIncompatible)
		}
		workspace, _ := doc["workspace"].(object)
		uuid := textField(workspace, "uuid")
		sequence := uintField(workspace, "latest_workspace_sequence")
		if uuid == "" || sequence == nil || r.meta.GeneratedAt == "" {
			return ReadResult{}, fmt.Errorf("%w: missing Podway source identity", ErrIncompatible)
		}
		r.workspace = rawJSON(workspace)
		r.meta.Sequence = sequence
		r.meta.Revision = fmt.Sprintf("%s:%d", uuid, *sequence)
		r.meta.NextCursor = cursorField(result, "next_page_token")
		if r.id == "archive list" {
			if err := validatePodwayArchive(doc, result, r.meta.Schema, input.PodwayArchiveLimit); err != nil {
				return ReadResult{}, err
			}
			if r.meta.Schema == PodwayArchiveListV3 {
				delete(result, "next_page_token")
			}
		}
		return r.success(doc, "result")
	}
	return ReadResult{}, fmt.Errorf("%w: unregistered Podway envelope", ErrIncompatible)
}

func validatePodwayArchive(doc, result object, schema string, limit int) error {
	if textField(doc, "command") != "session.archive_list" {
		return fmt.Errorf("%w: Podway archive command", ErrIncompatible)
	}
	rows, rowsOK := result["sessions"].([]any)
	if schema == podwayArchiveListV2 {
		if !rowsOK || len(rows) > 256 {
			return fmt.Errorf("%w: Podway archive window", ErrIncompatible)
		}
		return nil
	}
	if limit == 0 {
		limit = PodwayArchiveDefaultLimit
	}
	truncated := boolField(result, "truncated")
	token, present := result["next_page_token"]
	cursor, isString := token.(string)
	if !rowsOK ||
		limit < 1 || limit > PodwayArchiveMaxLimit || len(rows) > limit ||
		uintField(result, "total") == nil || truncated == nil || !present ||
		(token != nil && (!isString || len(cursor) > 256 || !podwayArchiveToken.MatchString(cursor))) || *truncated != isString {
		return fmt.Errorf("%w: Podway archive page", ErrIncompatible)
	}
	return nil
}

// WithPodwayDAGGraph replaces transport framing with an assembled graph.
func (r ReadResult) WithPodwayDAGGraph(raw []byte) (ReadResult, error) {
	page, ok := r.data.(object)
	if r.tool != domain.ToolPodway || r.id != "history dag" || r.meta.Schema != podwayDAGV1 || !ok {
		return ReadResult{}, ErrIncompatible
	}
	graph, err := jsonObject(raw)
	if err != nil {
		return ReadResult{}, err
	}
	detail, _ := page["detail"].(object)
	if textField(graph, "definition_digest") != textField(detail, "definition_digest") {
		return ReadResult{}, ErrIncompatible
	}
	data := scalars(page, "schema workspace session session_location session_revision")
	data["detail"], data["graph"] = detail, graph
	r.data, r.meta.NextCursor = data, nil
	return r, nil
}

// SanhoSiblingsDegraded reports whether a Sanho status document signaled
// siblings_status.known == false (TASK-015 / R5-17).
func (r ReadResult) SanhoSiblingsDegraded() (reason string, degraded bool) {
	if r.tool != domain.ToolSanho || r.meta.Schema != sanhoStatusSchema || !r.hasData {
		return "", false
	}
	doc, ok := r.data.(object)
	if !ok {
		return "", false
	}
	status, ok := doc["siblings_status"].(object)
	if !ok {
		return "", false
	}
	known, ok := status["known"].(bool)
	if !ok || known {
		return "", false
	}
	return textField(status, "reason"), true
}

func (r ReadResult) decodeSanho(reg ReadRegistration, doc object) (ReadResult, error) {
	if _, present := doc["schema"]; present || soleSchema(reg) == "" {
		return ReadResult{}, ErrIncompatible
	}
	r.meta.Schema = soleSchema(reg)
	if value, present := doc["error"]; present {
		native, ok := value.(object)
		if !ok {
			return ReadResult{}, ErrIncompatible
		}
		return r.fail(reg, native), nil
	}
	switch r.meta.Schema {
	case sanhoStatusSchema:
		canonical, ok := doc["canonical"].(object)
		if !ok {
			return ReadResult{}, ErrIncompatible
		}
		age, present := canonical["data_age_seconds"]
		delete(canonical, "data_age_seconds")
		r.meta.Revision = RawDigest(rawJSON(doc))
		if present {
			canonical["data_age_seconds"] = age
		}
	case sanhoLogSchema:
		if _, ok := doc["entries"].([]any); !ok {
			return ReadResult{}, ErrIncompatible
		}
	case sanhoPreviewSchema:
		_, blocked := doc["blocked"].(bool)
		_, verdict := doc["verdict"].(string)
		if !blocked || !verdict {
			return ReadResult{}, ErrIncompatible
		}
	case sanhoInspectSchema:
		_, state := doc["state"].(string)
		_, checks := doc["checks"].([]any)
		if !state || !checks {
			return ReadResult{}, ErrIncompatible
		}
	case sanhoStateSchema:
		_, projects := doc["projects"].([]any)
		_, workspaces := doc["workspaces"].([]any)
		if !projects || !workspaces {
			return ReadResult{}, ErrIncompatible
		}
	}
	r.data, r.hasData = doc, true
	return r, nil
}

func (r ReadResult) decodeUsage(reg ReadRegistration, input ReadInput, doc object, parseErr error) (ReadResult, error) {
	if !slices.Contains(reg.Schemas, usageSchema) {
		return ReadResult{}, ErrIncompatible
	}
	r.meta.Schema = usageSchema
	if _, present := doc["schema"]; present {
		return ReadResult{}, fmt.Errorf("%w: Gaebokchi snapshot must be bare", ErrIncompatible)
	}
	if UsageDocumentExit(*input.ExitCode) && parseErr == nil && usageRows(doc) {
		r.data, r.hasData = doc, true
		return r, nil
	}
	failure, cancelled := gaebokchiExit(*input.ExitCode, reg.Errors)
	if failure == nil {
		return ReadResult{}, fmt.Errorf("%w: invalid usage snapshot", ErrIncompatible)
	}
	r.failure, r.Cancelled = failure, cancelled
	return r, nil
}

func usageRows(doc object) bool {
	rows, ok := doc["results"].([]any)
	if !ok {
		return false
	}
	for _, value := range rows {
		row, ok := value.(object)
		status, statusOK := row["status"].(string)
		if !ok || !statusOK || textField(row, "target_id") == "" || textField(row, "provider") == "" {
			return false
		}
		if !oneOf(status, "ok", "not_applicable/monthly", "not_applicable/api_key", "unavailable/no_weekly",
			"unavailable/period", "unavailable/no_data", "auth_required", "unsupported", "cli_not_found",
			"home_not_found", "home_error", "timeout", "protocol_error", "provider_error", "cancelled") {
			row["status"] = "unknown_status"
		}
		percentage, measured := row["used_percent"].(json.Number)
		if measured && status == "ok" && textField(row, "provider") == "grok" {
			significand, _, _ := strings.Cut(strings.ToLower(percentage.String()), "e")
			if strings.Trim(significand, "-0.") == "" {
				row["status"] = "not_measured"
			}
		}
		if row["status"] != "ok" || !measured {
			delete(row, "used_percent")
		}
		if period := textField(row, "period"); period == "" || ContainsAbsolutePath(period) {
			delete(row, "period")
		}
		if resetAt := textField(row, "reset_at"); resetAt == "" || ContainsAbsolutePath(resetAt) {
			delete(row, "reset_at")
		}
	}
	return true
}

func (r ReadResult) success(doc object, key string) (ReadResult, error) {
	r.data, r.hasData = doc[key]
	if !r.hasData {
		return ReadResult{}, fmt.Errorf("%w: missing response data", ErrIncompatible)
	}
	return r, nil
}

func (r ReadResult) fail(reg ReadRegistration, native object) ReadResult {
	failure := classifyError(reg.Profile, reg.errorTable(), errorEvidence{
		code: textField(native, "code"), retryable: boolField(native, "retryable"), retryMode: textField(native, "retry"),
	}, reg.Class == "read")
	r.failure, r.nativeError = &failure, rawJSON(native)
	return r
}

func unsuccessful(input ReadInput) bool {
	return input.HTTPStatus >= 400 || input.ExitCode != nil && *input.ExitCode != 0
}

func soleSchema(reg ReadRegistration) string {
	if len(reg.Schemas) == 1 {
		return reg.Schemas[0]
	}
	return ""
}

func rawJSON(value any) json.RawMessage {
	// Values originate in parseJSON or in a DTO of JSON-compatible fields.
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}

func textField(doc object, key string) string {
	value, _ := doc[key].(string)
	return value
}

func boolField(doc object, key string) *bool {
	if value, ok := doc[key].(bool); ok {
		return &value
	}
	return nil
}

func uintField(doc object, key string) *uint64 {
	value, ok := doc[key].(json.Number)
	if !ok {
		return nil
	}
	var decoded uint64
	if json.Unmarshal([]byte(value), &decoded) != nil {
		return nil
	}
	return &decoded
}

func cursorField(doc object, key string) json.RawMessage {
	switch value := doc[key].(type) {
	case string, json.Number:
		return rawJSON(value)
	case nil:
		if _, exists := doc[key]; exists {
			return rawJSON(nil)
		}
	}
	return nil
}
