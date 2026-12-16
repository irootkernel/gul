package contracts

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/domain"
)

var ErrRemoteProjection = errors.New("read has no authorized remote projection")

type projectionKey struct {
	tool   domain.ToolID
	read   string
	schema string
}

type readProjection func(object) (object, bool)

var remoteProjections = map[projectionKey]readProjection{
	{domain.ToolSanho, "status", sanhoStatusSchema}:              projectSanhoStatus,
	{domain.ToolSanho, "log", sanhoLogSchema}:                    projectSanhoLog,
	{domain.ToolSanho, "preview", sanhoPreviewSchema}:            projectSanhoPreview,
	{domain.ToolSanho, "sync --inspect", sanhoInspectSchema}:     projectSanhoInspect,
	{domain.ToolGaebokchi, "", usageSchema}:                      projectUsage,
	{domain.ToolPodway, "status --compact", podwayStatusV1}:      projectPodwayStatus,
	{domain.ToolPodway, PodwayObserveID, podwayObserveV8}:        projectPodwayObserve,
	{domain.ToolPodway, "history dag", podwayDAGV1}:              projectPodwayDAG,
	{domain.ToolPodway, "history attempts", podwayAttemptsV1}:    projectPodwayAttempts,
	{domain.ToolPodway, "history blockers", podwayBlockersV1}:    projectPodwayBlockers,
	{domain.ToolPodway, "history goal-revisions", podwayGoalsV1}: projectPodwayGoals,
	{domain.ToolPodway, "group list", podwayGroupListV1}:         projectPodwayGroups,
	{domain.ToolPodway, "group show", podwayGroupShowV1}:         projectPodwayGroup,
	{domain.ToolPodway, "group prior-work", podwayPriorWorkV1}:   projectPodwayPriorWork,
	{domain.ToolPodway, "archive list", podwayArchiveListV2}:     projectPodwayArchiveList,
	{domain.ToolPodway, "archive list", PodwayArchiveListV3}:     projectPodwayArchivePage,
	{domain.ToolPodway, "archive show", podwayArchiveShowV1}:     projectPodwayArchiveShow,
	{domain.ToolHaepari, "events", haepariSchema}:                projectHaepariBatch,
	{domain.ToolHaepari, "events", observerSchema}:               projectHaepariRecord,
	{domain.ToolHaepari, "resources.list", haepariSchema}:        projectHaepariResources,
	{domain.ToolHaepari, "resource.inspect", haepariSchema}:      projectHaepariResource,
	{domain.ToolHaepari, "jobs.list", haepariSchema}:             projectHaepariJobs,
	{domain.ToolHaepari, "inspect", haepariSchema}:               projectHaepariJob,
	{domain.ToolHaepari, "locks.list", haepariSchema}:            projectHaepariLocks,
}

// ProjectRemote admits only successful data with a per-read DTO. Failure()
// exposes the separate, already-sanitized RemoteError. The raw native data
// and metadata are retained for Mac-side use.
func ProjectRemote(result ReadResult) (json.RawMessage, error) {
	if result.tool == domain.ToolSorage {
		dto, err := projectSorageValue(result, true)
		if err != nil {
			return nil, err
		}
		return rawJSON(dto), nil
	}
	dto, err := projectRemoteData(result)
	if err != nil {
		return nil, err
	}
	// encoding/json escapes HTML metacharacters. Clients render display text
	// through text nodes, including after parsing.
	return rawJSON(dto), nil
}

// ProjectLocal applies the closed per-read DTO to Mac-local and desktop
// delivery for tools whose browser projection is closed on every ingress.
func ProjectLocal(result ReadResult) (json.RawMessage, error) {
	if result.tool == domain.ToolSorage {
		dto, err := projectSorageValue(result, false)
		if err != nil {
			return nil, err
		}
		return rawJSON(dto), nil
	}
	dto, err := projectReadData(result)
	if err != nil {
		return nil, err
	}
	return rawJSON(dto), nil
}

// ProjectCLIRead applies the browser's §11 field ceiling to both origins.
// LocalData remains available to native callers that need the original data.
func ProjectCLIRead(result ReadResult, remote bool) (json.RawMessage, error) {
	if result.tool == domain.ToolSanho || result.tool == domain.ToolGaebokchi ||
		result.tool == domain.ToolPodway && result.id == "archive list" && result.meta.Schema == PodwayArchiveListV3 {
		if remote {
			return ProjectRemote(result)
		}
		dto, err := projectReadData(result)
		if err != nil {
			return nil, err
		}
		return rawJSON(dto), nil
	}
	if result.tool == domain.ToolMulgae {
		dto, err := projectMulgae(result, remote)
		if err != nil {
			return nil, err
		}
		return rawJSON(dto), nil
	}
	data := result.data
	if result.tool == domain.ToolGaori {
		dto, err := EventReadData(result, remote)
		if err != nil {
			return nil, err
		}
		return rawJSON(dto), nil
	}
	if remote {
		projected, err := projectRemoteData(result)
		if err != nil {
			return nil, err
		}
		if result.tool == domain.ToolPodway {
			return rawJSON(projected), nil
		}
		data = projected
	} else if !result.hasData {
		return nil, nil
	}
	clean, safe := cleanCLIRead(data, result.tool, "")
	if !safe {
		return nil, ErrIncompatible
	}
	return rawJSON(clean), nil
}

var cliFieldSeparators = strings.NewReplacer("_", "", "-", "")

func cleanCLIRead(value any, tool domain.ToolID, field string) (any, bool) {
	switch node := value.(type) {
	case object:
		out := make(object, len(node))
		for key, child := range node {
			podwayCommand := tool == domain.ToolPodway &&
				(field == "guidance" && key == "available_operations" || field == "lifecycle_guidance" && key == "operations")
			if privateCLIField(key, tool) || podwayCommand || IsPrivateRef(key) || containsCLIPath(key, tool) {
				continue
			}
			if clean, safe := cleanCLIRead(child, tool, key); safe {
				out[key] = clean
			}
		}
		return out, true
	case []any:
		out := make([]any, 0, len(node))
		for _, child := range node {
			if clean, safe := cleanCLIRead(child, tool, ""); safe {
				out = append(out, clean)
			}
		}
		return out, true
	case string:
		if tool == domain.ToolGaori {
			return gaoriDisplayText(field, node)
		}
		if IsPrivateRef(node) {
			return nil, false
		}
		if tool == domain.ToolPodway && oneOf(field, "title", "task_title", "statement", "summary", "reason", "rationale", "text") {
			return redactDisplayPaths(node), true
		}
		return node, !containsCLIPath(node, tool)
	default:
		return node, true
	}
}

func privateCLIField(name string, tool domain.ToolID) bool {
	switch strings.ToLower(cliFieldSeparators.Replace(name)) {
	case "grantid", "requestkey", "mutationkey", "plantoken", "pagetoken", "nextpagetoken", "publicationurl":
		return true
	case "mutationtemplates", "allowedactions", "recovery":
		return tool == domain.ToolPodway
	}
	return false
}

// ProjectPodwayWatch uses the same closed DTOs for local and remote watches.
// Registration exposure and subscriber authority are checked by the broker.
func ProjectPodwayWatch(result ReadResult) (json.RawMessage, error) {
	if result.tool != domain.ToolPodway || !oneOf(result.id, "status --compact", PodwayObserveID, "history dag") {
		return nil, ErrRemoteProjection
	}
	dto, err := projectReadData(result)
	if err != nil {
		return nil, err
	}
	return rawJSON(dto), nil
}

func projectRemoteData(result ReadResult) (object, error) {
	if !result.remote {
		return nil, ErrRemoteProjection
	}
	if result.tool == domain.ToolMulgae {
		return projectMulgae(result, true)
	}
	return projectReadData(result)
}

func projectReadData(result ReadResult) (object, error) {
	if !result.hasData {
		return nil, ErrRemoteProjection
	}
	doc, ok := result.data.(object)
	if !ok {
		return nil, ErrRemoteProjection
	}
	project, ok := remoteProjections[projectionKey{result.tool, result.id, result.meta.Schema}]
	if result.tool == domain.ToolGaori {
		if result.id == "excerpt" && !result.gaoriExcerptBound {
			return nil, ErrRemoteProjection
		}
		project = gaoriProjection(result.id, result.meta.Schema)
		ok = project != nil
	}
	if !ok {
		if result.tool == domain.ToolSorage {
			projected, err := projectSorageValue(result, result.remote)
			if err != nil {
				return nil, err
			}
			obj, isObj := projected.(object)
			if !isObj {
				return nil, ErrRemoteProjection
			}
			return obj, nil
		}
		if result.tool == domain.ToolHaeryong && result.meta.Schema == HaeryongLibrarySchema {
			project, ok = haeryongLibraryProjections[result.id]
		}
	}
	if !ok {
		if result.tool == domain.ToolPodway || result.tool == domain.ToolGaori || result.tool == domain.ToolSanho ||
			result.tool == domain.ToolHaepari || result.tool == domain.ToolMulgae || result.tool == domain.ToolSorage || len(result.remoteFields) == 0 {
			return nil, ErrRemoteProjection
		}
		return scalars(doc, strings.Join(result.remoteFields, " ")), nil
	}
	var dto object
	if result.tool == domain.ToolHaeryong {
		dto, ok = safeHaeryongProjection(project, doc)
	} else {
		dto, ok = project(doc)
	}
	if !ok {
		return nil, ErrRemoteProjection
	}
	if result.tool == domain.ToolPodway || result.tool == domain.ToolGaori {
		clean, _ := cleanCLIRead(dto, result.tool, "")
		return clean.(object), nil
	}
	return dto, nil
}

// EventReadData selects the same DTO as ProjectRemote for remote event
// delivery. The caller must filter the selected object before encoding it
// and must treat it as read-only.
func EventReadData(result ReadResult, remote bool) (map[string]any, error) {
	if remote {
		return projectRemoteData(result)
	}
	if result.tool == domain.ToolMulgae {
		return projectMulgae(result, false)
	}
	if result.tool == domain.ToolGaori || result.tool == domain.ToolSanho || result.tool == domain.ToolHaepari || result.tool == domain.ToolSorage {
		return projectReadData(result)
	}
	doc, ok := result.data.(object)
	if !result.hasData || !ok {
		return nil, ErrIncompatible
	}
	if result.tool == domain.ToolPodway {
		clean, _ := cleanCLIRead(doc, result.tool, "")
		return clean.(object), nil
	}
	return doc, nil
}

// ProjectHaepariEvent applies the same display rules to standalone events,
// batches, and observer records, including Mac-local reads.
func ProjectHaepariEvent(doc map[string]any) (map[string]any, error) {
	var projected object
	var ok bool
	switch {
	case doc["type"] != nil:
		projected, ok = projectHaepariRecord(doc)
	case doc["kind"] != nil:
		projected, ok = projectHaepariEvent(doc)
	default:
		projected, ok = projectHaepariBatch(doc)
	}
	if !ok {
		return nil, ErrIncompatible
	}
	return projected, nil
}

func HasRemoteProjection(reg ReadRegistration) bool {
	if reg.Tool == domain.ToolMulgae {
		return slices.ContainsFunc(reg.Schemas, func(schema string) bool {
			row := mulgaeRow(reg.ID, schema)
			return row != nil && row.remote != nil
		})
	}
	if reg.Tool == domain.ToolGaori {
		return slices.ContainsFunc(reg.Schemas, func(schema string) bool { return gaoriProjection(reg.ID, schema) != nil })
	}
	if reg.Tool == domain.ToolHaeryong && slices.Contains(reg.Schemas, HaeryongLibrarySchema) && haeryongLibraryProjections[reg.ID] != nil {
		return true
	}
	if reg.Tool == domain.ToolSorage {
		return slices.ContainsFunc(reg.Schemas, func(schema string) bool {
			return hasSorageRemoteProjection(reg.ID, schema)
		})
	}
	return len(reg.Schemas) > 0 && (reg.Tool != domain.ToolPodway && len(reg.RemoteFields) > 0 || slices.ContainsFunc(reg.Schemas, func(schema string) bool {
		return remoteProjections[projectionKey{reg.Tool, reg.ID, schema}] != nil
	}))
}

// Scalars never copy objects or arrays from the native response. Every
// nested object and array has its own allowlist at the use site.
func scalars(doc object, names string) object {
	out := object{}
	for _, key := range strings.Fields(names) {
		switch value := doc[key].(type) {
		case string:
			if !strings.Contains(value, "aq:haepari:lock-request:") {
				out[key] = value
			}
		case bool, json.Number:
			out[key] = value
		case nil:
			if _, present := doc[key]; present {
				out[key] = nil
			}
		}
	}
	return out
}

func nestedScalars(out, doc object, field, names string) {
	if nested, ok := doc[field].(object); ok {
		out[field] = scalars(nested, names)
	} else if value, exists := doc[field]; exists && value == nil {
		out[field] = nil
	}
}

func projectRows(out, doc object, field string, project func(object) object) bool {
	values, ok := doc[field].([]any)
	if !ok {
		_, present := doc[field]
		return !present
	}
	rows := make([]any, 0, len(values))
	for _, value := range values {
		row, ok := value.(object)
		if !ok {
			return false
		}
		rows = append(rows, project(row))
	}
	out[field] = rows
	return true
}

func projectSanhoStatus(doc object) (object, bool) {
	out := scalars(doc, "project sync_in_progress")
	nestedScalars(out, doc, "base", "commit tree")
	nestedScalars(out, doc, "canonical", "head tree empty fetched_ever data_age_seconds publication_branch")
	nestedScalars(out, doc, "relation", "known behind ahead")
	nestedScalars(out, doc, "publication", "known pending")
	nestedScalars(out, doc, "sync_preview", "known clean")
	if preview, ok := out["sync_preview"].(object); ok {
		sanhoPaths(preview, doc["sync_preview"].(object), "conflicts")
	}
	nestedScalars(out, doc, "working_copy", "known docs_clean")
	if readiness, ok := doc["local_readiness"].(object); ok {
		projected := object{}
		for _, action := range []string{"sync", "pull"} {
			if row, ok := readiness[action].(object); ok {
				detail := scalars(row, "ready")
				if reasons := sanhoStrings(row["blocked_by"]); reasons != nil {
					detail["blocked_by"] = reasons
				}
				projected[action] = detail
			}
		}
		out["local_readiness"] = projected
	}
	ok := projectRows(out, doc, "siblings", func(row object) object {
		return scalars(row, "base_commit base_tree vs_mine vs_head last_updated_at")
	})
	if status, present := doc["siblings_status"].(object); present {
		projected := scalars(status, "known")
		sanhoSiblingsReason(projected, status, "reason")
		out["siblings_status"] = projected
	}
	return out, ok
}

func projectSanhoLog(doc object) (object, bool) {
	out := scalars(doc, "branch fetched_ever data_age_seconds")
	ok := projectRows(out, doc, "entries", func(row object) object {
		entry := scalars(row, "commit tree committed_at kind")
		sanhoDisplay(entry, row, "subject")
		nestedScalars(entry, row, "source", "application_commit")
		if source, ok := entry["source"].(object); ok {
			sanhoDisplay(source, row["source"].(object), "repository", "branch")
		}
		if subjects := sanhoStrings(row["application_subjects"]); subjects != nil {
			for i, subject := range subjects {
				subjects[i] = redactDisplayPaths(subject)
			}
			entry["application_subjects"] = subjects
		}
		return entry
	})
	return out, ok
}

func projectSanhoPreview(doc object) (object, bool) {
	out := scalars(doc, "branch tip verdict publishes blocked")
	nestedScalars(out, doc, "canonical", "head empty fetched_ever data_age_seconds")
	sanhoPaths(out, doc, "conflicts")
	return out, true
}

func projectSanhoInspect(doc object) (object, bool) {
	out := scalars(doc, "state head")
	nestedScalars(out, doc, "note", "entry_head entry_docs_tree merged_tree")
	if note, ok := out["note"].(object); ok {
		native := doc["note"].(object)
		nestedScalars(note, native, "previous_base", "commit tree")
		nestedScalars(note, native, "target", "commit tree")
		sanhoPaths(note, native, "conflicts")
	}
	ok := projectRows(out, doc, "checks", func(row object) object {
		check := scalars(row, "name state")
		sanhoDisplay(check, row, "reason")
		sanhoPaths(check, row, "paths")
		return check
	})
	nestedScalars(out, doc, "comparison", "expected_tree actual_tree")
	if comparison, ok := out["comparison"].(object); ok {
		native := doc["comparison"].(object)
		sanhoPaths(comparison, native, "allowed_changes")
		sanhoPaths(comparison, native, "unexpected_changes")
	}
	if native, ok := doc["continuation"].(object); ok {
		continuation := scalars(native, "ready recovery_id")
		sanhoDisplay(continuation, native, "reason")
		sanhoPaths(continuation, native, "paths")
		out["continuation"] = continuation
	}
	return out, ok
}

var sanhoURLToken = regexp.MustCompile(`(?i)\b(?:https?|ssh|file|git)://[^\s<>"'\x60,;)(\[\]{}]+`)
var sanhoScpToken = regexp.MustCompile(`(?i)\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+:[^\s<>"'\x60,;)(\[\]{}]+`)
var sanhoEmailToken = regexp.MustCompile(`(?i)\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)

func sanhoSiblingsReason(out, doc object, field string) {
	value, present := doc[field]
	if text, ok := value.(string); ok && !IsPrivateRef(text) {
		text = sanhoURLToken.ReplaceAllString(text, "[url redacted]")
		text = sanhoScpToken.ReplaceAllString(text, "[url redacted]")
		text = sanhoEmailToken.ReplaceAllString(text, "[email redacted]")
		out[field] = redactDisplayPaths(text)
	} else if present && value == nil {
		out[field] = nil
	}
}

func sanhoDisplay(out, doc object, fields ...string) {
	for _, field := range fields {
		value, present := doc[field]
		if text, ok := value.(string); ok && !IsPrivateRef(text) {
			out[field] = redactDisplayPaths(text)
		} else if present && value == nil {
			out[field] = nil
		}
	}
}

func sanhoStrings(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok && !IsPrivateRef(text) {
			out = append(out, text)
		}
	}
	return out
}

var sanhoURLPrefix = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

func sanhoPaths(out, doc object, field string) {
	if paths := sanhoStrings(doc[field]); paths != nil {
		out[field] = slices.DeleteFunc(paths, func(path string) bool {
			return strings.HasPrefix(path, "/") || sanhoURLPrefix.MatchString(path)
		})
	}
}

func projectUsage(doc object) (object, bool) {
	out := object{}
	ok := projectRows(out, doc, "results", func(row object) object {
		result := scalars(row, "target_id provider status used_percent cleanup_failed")
		if period := textField(row, "period"); period != "" && !IsPrivateRef(period) && !ContainsAbsolutePath(period) {
			result["period"] = period
		}
		if resetAt := textField(row, "reset_at"); resetAt != "" && !IsPrivateRef(resetAt) && !ContainsAbsolutePath(resetAt) {
			result["reset_at"] = resetAt
		}
		if account, ok := row["account"].(string); ok && !IsPrivateRef(account) {
			result["account"] = redactDisplayPaths(account)
		}
		return result
	})
	return out, ok
}

const pathRoot = `(?:/|[a-z]:[\\/]|\\\\|~/)`

var absolutePath = regexp.MustCompile(`(?i)(^|[\s@=:()<>"'‘’“”\x60\[\],{}]|\x1b\[[0-?]*[ -/]*[@-~])` + pathRoot +
	`|(?:^|[\s"'‘’“”\x60])(-[a-z])/`)
var webURLScheme = regexp.MustCompile(`(?i)(?:^|[^a-z0-9+.-])https?$`)
var closingTag = regexp.MustCompile(`^/([a-zA-Z][a-zA-Z0-9-]*)>`)
var pathEnd = regexp.MustCompile(`[\s\x1b<>"'‘’“”\x60\[\],{}();]`)

// ContainsAbsolutePath recognizes host paths inside display text.
func ContainsAbsolutePath(value string) bool {
	return len(displayPaths(value)) != 0
}

func displayPaths(value string) [][2]int {
	var paths [][2]int
	for _, match := range absolutePath.FindAllStringSubmatchIndex(value, -1) {
		start, end := match[3], match[1]
		prefixEnd := start
		if match[4] >= 0 {
			prefixEnd, start = match[4], match[5]
		}
		if len(paths) > 0 && start < paths[len(paths)-1][1] {
			continue
		}
		if start > 0 && value[start-1] == ':' && strings.HasPrefix(value[start:], "//") &&
			webURLScheme.MatchString(value[:start-1]) {
			continue
		}
		if start > 0 {
			if value[start-1] == '<' {
				tag := closingTag.FindStringSubmatch(value[start:])
				if len(tag) != 0 && strings.Contains(value[:start-1], "<"+tag[1]+">") {
					continue
				}
			}
			open, _ := utf8.DecodeLastRuneInString(value[:prefixEnd])
			close := map[rune]rune{'"': '"', '\'': '\'', '`': '`', '‘': '’', '“': '”'}[open]
			if close != 0 {
				if at := strings.IndexRune(value[end:], close); at >= 0 {
					paths = append(paths, [2]int{start, end + at})
					continue
				}
			}
		}
		stop := len(value)
		if at := pathEnd.FindStringIndex(value[end:]); at != nil {
			stop = end + at[0]
		}
		stop = end + len(strings.TrimRight(value[end:stop], ".:!?"))
		paths = append(paths, [2]int{start, stop})
	}
	return paths
}

func containsCLIPath(value string, tool domain.ToolID) bool {
	if tool == domain.ToolPodway || tool == domain.ToolGaori {
		return len(podwayDisplayPaths(value)) != 0
	}
	return ContainsAbsolutePath(value)
}

// Scan percent escapes as decoded text, but replace spans in the original
// string so other text and URLs keep their original encoding.
func podwayDisplayPaths(value string) [][2]int {
	decoded := value
	var offsets []int
	for range 2 {
		if !strings.Contains(decoded, "%") {
			break
		}
		var next strings.Builder
		next.Grow(len(decoded))
		starts := make([]int, 0, len(decoded)+1)
		for i := 0; i < len(decoded); {
			start, b := i, decoded[i]
			i++
			if b == '%' && i+1 < len(decoded) {
				if code, err := strconv.ParseUint(decoded[i:i+2], 16, 8); err == nil {
					b, i = byte(code), i+2
				}
			}
			if offsets != nil {
				start = offsets[start]
			}
			starts = append(starts, start)
			next.WriteByte(b)
		}
		if next.Len() == len(decoded) {
			break
		}
		decoded, offsets = next.String(), append(starts, len(value))
	}
	paths := displayPaths(decoded)
	if offsets == nil {
		return paths
	}
	var spans [][2]int
	for _, path := range paths {
		start, end := offsets[path[0]], offsets[path[1]]
		if len(spans) != 0 && start < spans[len(spans)-1][1] {
			continue
		}
		// Encoded spaces inside an unquoted path are part of its token.
		if path[1] < len(decoded) && value[end] == '%' {
			r, _ := utf8.DecodeRuneInString(decoded[path[1]:])
			if unicode.IsSpace(r) {
				stop := len(value)
				if at := pathEnd.FindStringIndex(value[end:]); at != nil {
					stop = end + at[0]
				}
				end = end + len(strings.TrimRight(value[end:stop], ".:!?"))
			}
		}
		spans = append(spans, [2]int{start, end})
	}
	return spans
}

func redactDisplayPaths(value string) string {
	return redactSpans(value, podwayDisplayPaths(value))
}

func redactSpans(value string, spans [][2]int) string {
	var out strings.Builder
	last := 0
	for _, match := range spans {
		out.WriteString(value[last:match[0]])
		out.WriteString("[path redacted]")
		last = match[1]
	}
	if last == 0 {
		return value
	}
	out.WriteString(value[last:])
	return out.String()
}

// ContainsHostPath reports whether value contains a real OS host path (Unix
// system/user root prefix, Windows drive path, UNC path, home-relative path, or
// file:// URI, including percent-encoded forms) while ignoring ordinary
// non-host slash strings such as API routes ("/api/v1/memos").
func ContainsHostPath(value string) bool {
	return len(hostPathSpans(value)) != 0
}

// RedactHostPaths replaces real OS host paths in value with "[path redacted]"
// while preserving ordinary non-host slash strings such as "/api/v1/memos".
// Both Invoke projections and Watch event filtering share this rule for Sorage
// user-authored prose fields.
func RedactHostPaths(value string) string {
	return redactSpans(value, hostPathSpans(value))
}

// IsSorageProseField reports whether field is a Sorage user-authored prose
// display field that preserves non-host slash strings (e.g. "/api/v1/memos")
// while redacting real OS host paths across both Invoke and Watch.
func IsSorageProseField(field string) bool {
	return oneOf(field, "title", "displayName", "projectDisplayName", "description", "body", "bodyPreview")
}

const hostPathTrimRight = ".:!?*_~^"

func hostPathSpans(value string) [][2]int {
	decoded := value
	var offsets []int
	for range 2 {
		if !strings.Contains(decoded, "%") {
			break
		}
		var next strings.Builder
		next.Grow(len(decoded))
		starts := make([]int, 0, len(decoded)+1)
		for i := 0; i < len(decoded); {
			start, b := i, decoded[i]
			i++
			if b == '%' && i+1 < len(decoded) {
				if code, err := strconv.ParseUint(decoded[i:i+2], 16, 8); err == nil {
					b, i = byte(code), i+2
				}
			}
			if offsets != nil {
				start = offsets[start]
			}
			starts = append(starts, start)
			next.WriteByte(b)
		}
		if next.Len() == len(decoded) {
			break
		}
		decoded, offsets = next.String(), append(starts, len(value))
	}
	var filtered [][2]int
	var openTagPos map[string]int
	var missingClose map[rune]bool
	for i := 0; i < len(decoded); i++ {
		b := decoded[i]
		if b != '/' && b != '\\' {
			continue
		}
		start, end, prefixEnd, isFileURI, ok := matchHostPathAt(decoded, i)
		if !ok {
			continue
		}
		if len(filtered) != 0 && start < filtered[len(filtered)-1][1] {
			continue
		}
		if !isFileURI {
			if start > 0 && decoded[start-1] == ':' && strings.HasPrefix(decoded[start:], "//") &&
				hasWebURLScheme(decoded[:start-1]) {
				continue
			}
			if !isHostPathSpan(decoded[start:]) {
				continue
			}
			if start > 0 && decoded[start-1] == '<' {
				tag := closingTag.FindStringSubmatch(decoded[start:])
				if len(tag) != 0 {
					if openTagPos == nil {
						openTagPos = make(map[string]int)
					}
					pos, cached := openTagPos[tag[1]]
					if !cached {
						pos = strings.Index(decoded, "<"+tag[1]+">")
						openTagPos[tag[1]] = pos
					}
					if pos >= 0 && pos < start-1 {
						continue
					}
				}
			}
		}
		stop := end + findHostPathEnd(decoded[end:])
		stop = end + len(strings.TrimRight(decoded[end:stop], hostPathTrimRight))
		if prefixEnd > 0 {
			open, _ := utf8.DecodeLastRuneInString(decoded[:prefixEnd])
			close := map[rune]rune{'"': '"', '\'': '\'', '`': '`', '‘': '’', '“': '”'}[open]
			if close != 0 && !missingClose[close] {
				if at := strings.IndexRune(decoded[end:], close); at >= 0 {
					stop = end + at
				} else {
					if missingClose == nil {
						missingClose = make(map[rune]bool)
					}
					missingClose[close] = true
				}
			}
		}
		filtered = append(filtered, [2]int{start, stop})
		i = stop - 1
	}
	if offsets == nil {
		return filtered
	}
	var spans [][2]int
	for _, path := range filtered {
		start, end := offsets[path[0]], offsets[path[1]]
		if len(spans) != 0 && start < spans[len(spans)-1][1] {
			continue
		}
		if path[1] < len(decoded) && value[end] == '%' {
			r, _ := utf8.DecodeRuneInString(decoded[path[1]:])
			if unicode.IsSpace(r) {
				stop := end + findHostPathEnd(value[end:])
				end = end + len(strings.TrimRight(value[end:stop], hostPathTrimRight))
			}
		}
		spans = append(spans, [2]int{start, end})
	}
	return spans
}

func matchHostPathAt(decoded string, i int) (start, end, prefixEnd int, isFileURI, ok bool) {
	if decoded[i] == '\\' {
		if i >= 2 && decoded[i-1] == ':' && isASCIILetter(decoded[i-2]) && isHostPathBoundaryBefore(decoded, i-2) {
			return i - 2, i + 1, i - 2, false, true
		}
		if i+1 < len(decoded) && decoded[i+1] == '\\' && isHostPathBoundaryBefore(decoded, i) {
			return i, i + 2, i, false, true
		}
		return 0, 0, 0, false, false
	}
	// decoded[i] == '/'
	if i >= 5 && i+1 < len(decoded) && decoded[i+1] == '/' &&
		strings.EqualFold(decoded[i-5:i], "file:") && isHostPathBoundaryBefore(decoded, i-5) {
		return i - 5, i + 2, i - 5, true, true
	}
	if i >= 1 && decoded[i-1] == '~' {
		tildes := 0
		for i-1-tildes >= 0 && decoded[i-1-tildes] == '~' {
			tildes++
		}
		if (tildes == 1 && isHostPathBoundaryBefore(decoded, i-1)) || (tildes >= 3 && tildes%2 == 1) {
			return i - 1, i + 1, i - 1, false, true
		}
		return i, i + 1, i, false, true
	}
	if i >= 2 && decoded[i-1] == ':' && isASCIILetter(decoded[i-2]) && isHostPathBoundaryBefore(decoded, i-2) {
		return i - 2, i + 1, i - 2, false, true
	}
	if i >= 2 && decoded[i-2] == '-' && isASCIILetter(decoded[i-1]) && isHostPathFlagBoundaryBefore(decoded, i-2) {
		return i, i + 1, i - 2, false, true
	}
	if isHostPathBoundaryBefore(decoded, i) {
		return i, i + 1, i, false, true
	}
	return 0, 0, 0, false, false
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isHostPathBoundaryBefore(s string, p int) bool {
	if p == 0 {
		return true
	}
	b := s[p-1]
	if b < utf8.RuneSelf {
		switch b {
		case ' ', '\t', '\n', '\f', '\r',
			'@', '=', ':', ';', '?', '&', '(', ')', '#', '<', '>', '"', '\'', '`', '[', ']', ',', '{', '}',
			'*', '_', '~', '|', '^', '!':
			return true
		}
		return endsWithANSICSI(s[:p])
	}
	r, _ := utf8.DecodeLastRuneInString(s[:p])
	return r == '‘' || r == '’' || r == '“' || r == '”'
}

func isHostPathFlagBoundaryBefore(s string, p int) bool {
	if p == 0 {
		return true
	}
	b := s[p-1]
	if b < utf8.RuneSelf {
		switch b {
		case ' ', '\t', '\n', '\f', '\r', '"', '\'', '`', '*', '_', '~', '|', '^':
			return true
		}
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:p])
	return r == '‘' || r == '’' || r == '“' || r == '”'
}

func endsWithANSICSI(s string) bool {
	i := len(s) - 1
	if i < 2 || s[i] < '@' || s[i] > '~' {
		return false
	}
	i--
	for i >= 2 && s[i] >= ' ' && s[i] <= '/' {
		i--
	}
	for i >= 2 && s[i] >= '0' && s[i] <= '?' {
		i--
	}
	return i >= 1 && s[i] == '[' && s[i-1] == '\x1b'
}

func findHostPathEnd(s string) int {
	for i := 0; i < len(s); {
		b := s[i]
		if b < utf8.RuneSelf {
			if isHostPathEndASCII(b) {
				return i
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if isHostPathEndRune(r) {
			return i
		}
		i += size
	}
	return len(s)
}

func isHostPathEndASCII(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\f', '\r', '\x1b', '<', '>', '"', '\'', '`', '[', ']', ',', '{', '}', '(', ')', ';', '|':
		return true
	}
	return false
}

func hasWebURLScheme(prefix string) bool {
	n := len(prefix)
	var schemeLen int
	if n >= 5 && strings.EqualFold(prefix[n-5:], "https") {
		schemeLen = 5
	} else if n >= 4 && strings.EqualFold(prefix[n-4:], "http") {
		schemeLen = 4
	} else {
		return false
	}
	if n == schemeLen {
		return true
	}
	b := prefix[n-schemeLen-1]
	return !((b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '+' || b == '.' || b == '-')
}

func isHostPathTrimByte(b byte) bool {
	switch b {
	case '.', ':', '!', '?', '*', '_', '~', '^':
		return true
	}
	return false
}

func isHostPathEndRune(r rune) bool {
	if r < utf8.RuneSelf {
		return isHostPathEndASCII(byte(r))
	}
	return r == '‘' || r == '’' || r == '“' || r == '”'
}

func isHostPathSpan(span string) bool {
	if len(span) == 0 {
		return false
	}
	if len(span) >= 3 && ((span[0] >= 'a' && span[0] <= 'z') || (span[0] >= 'A' && span[0] <= 'Z')) &&
		span[1] == ':' && (span[2] == '\\' || span[2] == '/') {
		return true
	}
	if strings.HasPrefix(span, `\\`) || strings.HasPrefix(span, "~/") {
		return true
	}
	if span[0] != '/' {
		return false
	}
	i := 0
	for i < len(span) && span[i] == '/' {
		i++
	}
	segStart := i
	const maxHostRootLen = 12 // len("applications")
	for i < len(span) && i-segStart <= maxHostRootLen &&
		((span[i] >= 'a' && span[i] <= 'z') || (span[i] >= 'A' && span[i] <= 'Z')) {
		i++
	}
	seg := span[segStart:i]
	if len(seg) < 3 || len(seg) > maxHostRootLen {
		return false
	}
	switch strings.ToLower(seg) {
	case "users", "volumes", "private", "tmp", "var", "etc", "home",
		"opt", "library", "system", "applications", "root",
		"usr", "bin", "sbin", "dev", "proc", "sys", "run",
		"mnt", "media", "srv", "cores":
	default:
		return false
	}
	if i == len(span) || span[i] == '/' || span[i] == '\\' {
		return true
	}
	for i < len(span) && isHostPathTrimByte(span[i]) {
		i++
	}
	if i == len(span) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(span[i:])
	return isHostPathEndRune(r)
}

func haepariScalars(doc object, names string) object {
	out := scalars(doc, names)
	for key, value := range out {
		if text, ok := value.(string); ok && haepariUnsafe(text) {
			delete(out, key)
		}
	}
	return out
}

// haepariUnsafe reports an absolute path or a private ref, also in its
// percent-encoded forms, as the Watch event filter does.
func haepariUnsafe(text string) bool {
	decoded := text
	for range 2 {
		next, err := url.PathUnescape(decoded)
		if err != nil || next == decoded {
			break
		}
		decoded = next
	}
	return ContainsAbsolutePath(text) || ContainsAbsolutePath(decoded) || IsPrivateRef(text)
}

// Closed Haepari observer DTOs (architecture §15.2.3). Handles, request
// keys, digests, installation identities and native list cursors never
// leave the Mac. The router adds a Gul page token for list cursors.
const (
	haepariResourceFields = "resource_id kind availability reason capacity occupancy config_revision availability_revision lease_generation advisory_grants advisory_queued idle_since"
	haepariReceiptFields  = "job_id job_revision job_state result_status resource_id slot verdict resource_availability event_cursor"
	haepariLockFields     = "lock_id holder state sequence generation slot queued_at queue_deadline granted_at liveness_deadline max_hold_deadline liveness_seconds max_hold_seconds ended_at reason forced"
)

// haepariRows projects a list field. A native null list is an empty list.
func haepariRows(out, doc object, field string, project func(object) (object, bool)) bool {
	value, present := doc[field]
	if !present || value == nil {
		out[field] = []any{}
		return true
	}
	values, ok := value.([]any)
	if !ok {
		return false
	}
	rows := make([]any, 0, len(values))
	for _, item := range values {
		row, ok := item.(object)
		if !ok {
			return false
		}
		projected, ok := project(row)
		if !ok {
			return false
		}
		rows = append(rows, projected)
	}
	out[field] = rows
	return true
}

func projectHaepariResource(doc object) (object, bool) {
	return haepariScalars(doc, haepariResourceFields), true
}

func projectHaepariResources(doc object) (object, bool) {
	out := haepariScalars(doc, "more")
	return out, haepariRows(out, doc, "resources", projectHaepariResource)
}

// projectHaepariJob serves both a jobs.list item and an inspect body. In the
// released Haepari v0.1.2 contract, suite and context_refs appear only as
// siblings beside receipt; nested fields inside receipt are never read.
func projectHaepariJob(doc object) (object, bool) {
	receipt, ok := doc["receipt"].(object)
	if !ok {
		return nil, false
	}
	projected := haepariScalars(receipt, haepariReceiptFields)
	if admission, ok := receipt["admission"].(object); ok {
		projected["admission"] = haepariScalars(admission, "sequence admitted_at")
	}
	out := haepariScalars(doc, "queue_position")
	out["receipt"] = projected
	if suite, ok := haepariScalars(doc, "suite")["suite"].(string); ok {
		out["suite"] = suite
	}
	if refs := publicContextRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out, true
}

func projectHaepariJobs(doc object) (object, bool) {
	out := haepariScalars(doc, "more")
	return out, haepariRows(out, doc, "jobs", projectHaepariJob)
}

func projectHaepariLock(doc object) (object, bool) {
	out := haepariScalars(doc, haepariLockFields)
	if refs := publicContextRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out, true
}

func projectHaepariLocks(doc object) (object, bool) {
	out := haepariScalars(doc, "more now")
	return out, haepariRows(out, doc, "requests", projectHaepariLock)
}

// publicContextRefs keeps producer-stored, caller-computed refs that pass
// the I5 grammar and carry no handle or path (R1-37). Haepari and Mulgae
// projections share it; Gul never derives refs from tool rows. The result
// keeps order, drops duplicates and is bounded by D10/D37; an empty result
// omits the field.
func publicContextRefs(value any) []any {
	values, ok := value.([]any)
	if !ok {
		return nil
	}
	var out []any
	seen := make(map[string]bool, anchors.MaxRefs)
	for _, item := range values {
		if len(out) == anchors.MaxRefs {
			break
		}
		text, ok := item.(string)
		if !ok || seen[text] || haepariUnsafe(text) {
			continue
		}
		if _, err := anchors.ParseRef(text); err != nil {
			continue
		}
		seen[text] = true
		out = append(out, text)
	}
	return out
}

func projectHaepariRecord(doc object) (object, bool) {
	out := haepariScalars(doc, "schema type job_id cursor reason")
	if textField(doc, "type") == "page" || textField(doc, "type") == "resync" {
		batch, ok := doc["events"].(object)
		if !ok {
			return nil, false
		}
		projected, ok := projectHaepariBatch(batch)
		if !ok {
			return nil, false
		}
		out["events"] = projected
	}
	return out, true
}

func projectHaepariBatch(doc object) (object, bool) {
	out := haepariScalars(doc, "current_cursor next_cursor more")
	const receipt = "job_id job_revision job_state verdict event_cursor"
	for _, field := range []string{"snapshot", "resync"} {
		if nested, ok := doc[field].(object); ok {
			out[field] = haepariScalars(nested, receipt)
		} else if value, exists := doc[field]; exists && value == nil {
			out[field] = nil
		}
	}
	// A v0.1.1 resync batch carries "events":null. Unlisted event kinds are
	// omitted from the browser events slice while outer cursors stay intact.
	value, present := doc["events"]
	if !present || value == nil {
		out["events"] = []any{}
		return out, true
	}
	values, ok := value.([]any)
	if !ok {
		return nil, false
	}
	rows := make([]any, 0, len(values))
	for _, item := range values {
		row, ok := item.(object)
		if !ok {
			return nil, false
		}
		if projected, allowed := projectHaepariEvent(row); allowed {
			rows = append(rows, projected)
		}
	}
	out["events"] = rows
	return out, true
}

// haepariEventScalarFields maps the 54 emitted Haepari event kinds to their
// allowlisted top-level scalar payload fields (observer.md sensitivity table).
// Zero-payload kinds map to ""; unlisted kinds are denied by omission.
var haepariEventScalarFields = map[string]string{
	"admitted":                   "resource_id submitted_digest",
	"reserved":                   "slot lease_generation reserved_at",
	"ready":                      "from",
	"collecting":                 "from",
	"cleaning":                   "from",
	"settling":                   "from",
	"run_intent":                 "",
	"runner_receipt":             "kind",
	"workload_observed":          "started workload_outcome native_exit_code native_signal",
	"execution_deadline":         "termination",
	"cancel_requested":           "from to deferred",
	"preparation_stopped":        "reason no_owned_effect",
	"termination_proven":         "NoOwnedEffect",
	"finished":                   "verdict cleanup_outcome reason",
	"interrupted":                "reason from",
	"queue_blocked":              "reason",
	"resource_availability":      "availability cause",
	"awaiting_manual":            "lease_generation manual_deadline",
	"manual_completed":           "",
	"manual_aborted":             "reason",
	"manual_abandonment_intent":  "reason",
	"manual_preparation_stopped": "",
	"manual_prepare_intent":      "",
	"local_workspace":            "",
	"no_effect_observed":         "",
	"power_start_refused":        "",
	"phase_reconciled":           "",
	"vm_plan":                    "",
	"vm_prepared":                "",
	"vm_retained":                "",
	"vm_transport_binding":       "",
	"vm_transport_admission":     "",
	"diagnostic":                 "schema cause",
	"reconciliation_required":    "reason",
	"clock_discontinuity":        "observed_at",
	"live_reconciliation":        "reason from quarantine_revision",
	"live_availability_restored": "resource_id quarantine_revision",
	"phase_intent":               "phase budget_seconds started_at deadline observed_at completed outcome evidence_completeness",
	"phase_observed":             "phase budget_seconds started_at deadline observed_at completed outcome evidence_completeness",
	"recovery_intent":            "action next_state automatic no_owned_effect",
	"no_effect_classified":       "failure_kind vm_unavailable availability_revision",
	"power_effect_intent":        "effect",
	"power_command_returned":     "effect success",
	"power_observed":             "state stage no_command",
	"power_cessation":            "expected_stage target_power victim_power",
	"purge_intent":               "expected_revision",
	"purge_completed":            "expected_revision",
	"evidence_recovery_intent":   "action",
	"evidence_recovery_observed": "stage complete",
	"vm_retire_intent":           "deadline",
	"vm_ssh_exchange_start":      "operation complete duration_ms exit_code transport_failed archive_bytes runner_bytes stdout_bytes stderr_bytes",
	"vm_ssh_exchange_complete":   "operation complete duration_ms exit_code transport_failed archive_bytes runner_bytes stdout_bytes stderr_bytes",
	"vm_ssh_measurement_gap":     "reason",
	"resync_checkpoint":          "purged_through",
}

func haepariNestedEventScalars(out, payload object, field, names string) {
	nested, ok := payload[field].(object)
	if !ok {
		return
	}
	if clean := haepariScalars(nested, names); len(clean) != 0 {
		out[field] = clean
	}
}

func haepariSafeStringSlice(value any) []any {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok && !haepariUnsafe(text) {
			out = append(out, text)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func projectHaepariEvent(doc object) (object, bool) {
	kind := textField(doc, "kind")
	fields, known := haepariEventScalarFields[kind]
	if !known {
		return nil, false
	}
	out := haepariScalars(doc, "cursor job_id kind")
	payload, ok := doc["payload"].(object)
	if !ok {
		return out, true
	}
	projected := object{}
	if fields != "" {
		projected = haepariScalars(payload, fields)
	}
	switch kind {
	case "preparation_stopped", "manual_preparation_stopped":
		haepariNestedEventScalars(projected, payload, "outcome", "started workload_outcome native_exit_code native_signal")
	case "interrupted":
		haepariNestedEventScalars(projected, payload, "resource", "resource_id availability capacity occupancy")
	case "queue_blocked":
		haepariNestedEventScalars(projected, payload, "details", "resource_id")
	case "awaiting_manual":
		if scenarios := haepariSafeStringSlice(payload["required_scenarios"]); scenarios != nil {
			projected["required_scenarios"] = scenarios
		}
	case "manual_completed":
		if raw, ok := payload["scenarios"].([]any); ok {
			scenarios := make([]any, 0, len(raw))
			for _, item := range raw {
				if row, ok := item.(object); ok {
					if clean := haepariScalars(row, "id status"); len(clean) != 0 {
						scenarios = append(scenarios, clean)
					}
				}
			}
			if len(scenarios) != 0 {
				projected["scenarios"] = scenarios
			}
		}
	}
	if len(projected) != 0 {
		out["payload"] = projected
	}
	return out, true
}
