package contracts

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"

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
	{domain.ToolSanho, "status", sanhoStatusSchema}:                            projectSanhoStatus,
	{domain.ToolSanho, "log", sanhoLogSchema}:                                  projectSanhoLog,
	{domain.ToolSanho, "state --all", sanhoStateSchema}:                        projectSanhoState,
	{domain.ToolGaebokchi, "", usageSchema}:                                    projectUsage,
	{domain.ToolMulgae, "status", "mulgae.run-status/v1"}:                      projectMulgaeStatus,
	{domain.ToolPodway, "--contract-generation 2 observe", podwayObserveV6}:    projectPodwayObserve,
	{domain.ToolPodway, "status --compact", "podway.compact-status-result/v5"}: projectPodwayStatus,
	{domain.ToolHaepari, "events", haepariSchema}:                              projectHaepariBatch,
	{domain.ToolHaepari, "events", observerSchema}:                             projectHaepariRecord,
}

// ProjectRemote admits only successful data with a per-read DTO. Failure()
// exposes the separate, already-sanitized RemoteError. The raw native data
// and metadata are retained for Mac-side use.
func ProjectRemote(result ReadResult) (json.RawMessage, error) {
	dto, err := projectRemoteData(result)
	if err != nil {
		return nil, err
	}
	// encoding/json escapes HTML metacharacters. Clients render display text
	// through text nodes, including after parsing.
	return rawJSON(dto), nil
}

// ProjectCLIRead applies the browser's §11 field ceiling to both origins.
// LocalData remains available to native callers that need the original data.
func ProjectCLIRead(result ReadResult, remote bool) (json.RawMessage, error) {
	data := result.data
	if remote {
		projected, err := projectRemoteData(result)
		if err != nil {
			return nil, err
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
			if privateCLIField(key, tool) || ContainsAbsolutePath(key) {
				continue
			}
			if clean, safe := cleanCLIRead(child, tool, key); safe {
				out[key] = clean
			}
		}
		return out, true
	case []any:
		out := make([]any, 0, len(node))
		sanhoPaths := tool == domain.ToolSanho && (field == "paths" || field == "conflicts")
		for _, child := range node {
			// Sanho lists whole filenames, including whitespace in components.
			if name, ok := child.(string); sanhoPaths && ok {
				if !absolutePathPrefix.MatchString(name) {
					out = append(out, name)
				}
				continue
			}
			if clean, safe := cleanCLIRead(child, tool, ""); safe {
				out = append(out, clean)
			}
		}
		return out, true
	case string:
		return node, !ContainsAbsolutePath(node)
	default:
		return node, true
	}
}

func privateCLIField(name string, tool domain.ToolID) bool {
	switch strings.ToLower(cliFieldSeparators.Replace(name)) {
	case "grantid", "requestkey", "mutationkey", "plantoken", "pagetoken", "nextpagetoken", "publicationurl":
		return true
	case "actoremail", "docsrepourl":
		return tool == domain.ToolSanho
	}
	return false
}

func projectRemoteData(result ReadResult) (object, error) {
	if !result.remote || !result.hasData {
		return nil, ErrRemoteProjection
	}
	doc, ok := result.data.(object)
	if !ok {
		return nil, ErrRemoteProjection
	}
	project, ok := remoteProjections[projectionKey{result.tool, result.id, result.meta.Schema}]
	if !ok {
		if result.tool == domain.ToolHaeryong && result.meta.Schema == HaeryongLibrarySchema {
			project, ok = haeryongLibraryProjections[result.id]
		}
	}
	if !ok {
		if len(result.remoteFields) == 0 {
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
	return dto, nil
}

// EventReadData selects the same DTO as ProjectRemote for remote event
// delivery. The caller must filter the selected object before encoding it
// and must treat it as read-only.
func EventReadData(result ReadResult, remote bool) (map[string]any, error) {
	if remote {
		return projectRemoteData(result)
	}
	doc, ok := result.data.(object)
	if !result.hasData || !ok {
		return nil, ErrIncompatible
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
		return projectHaepariEvent(doc), nil
	default:
		projected, ok = projectHaepariBatch(doc)
	}
	if !ok {
		return nil, ErrIncompatible
	}
	return projected, nil
}

func HasRemoteProjection(reg ReadRegistration) bool {
	if reg.Tool == domain.ToolHaeryong && slices.Contains(reg.Schemas, HaeryongLibrarySchema) && haeryongLibraryProjections[reg.ID] != nil {
		return true
	}
	return len(reg.Schemas) > 0 && (len(reg.RemoteFields) > 0 || slices.ContainsFunc(reg.Schemas, func(schema string) bool {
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
	nestedScalars(out, doc, "working_copy", "known docs_clean")
	ok := projectRows(out, doc, "siblings", func(row object) object {
		return scalars(row, "base_commit base_tree vs_mine vs_head last_updated_at")
	})
	return out, ok
}

func projectSanhoLog(doc object) (object, bool) {
	out := scalars(doc, "branch fetched_ever data_age_seconds")
	ok := projectRows(out, doc, "entries", func(row object) object {
		entry := scalars(row, "commit tree committed_at subject kind")
		nestedScalars(entry, row, "source", "repository branch application_commit")
		if subjects, ok := row["application_subjects"].([]any); ok {
			text := make([]string, 0, len(subjects))
			for _, item := range subjects {
				if subject, ok := item.(string); ok {
					text = append(text, subject)
				}
			}
			entry["application_subjects"] = text
		}
		return entry
	})
	return out, ok
}

func projectSanhoState(doc object) (object, bool) {
	out := scalars(doc, "scope")
	projectsOK := projectRows(out, doc, "projects", func(row object) object {
		return scalars(row, "name head")
	})
	workspacesOK := projectRows(out, doc, "workspaces", func(row object) object {
		return scalars(row, "project base_commit base_tree last_updated_at")
	})
	return out, projectsOK && workspacesOK
}

func projectUsage(doc object) (object, bool) {
	out := object{}
	ok := projectRows(out, doc, "results", func(row object) object {
		result := scalars(row, "target_id provider status used_percent cleanup_failed period reset_at")
		if account, ok := row["account"].(string); ok {
			result["account"] = account
		}
		return result
	})
	return out, ok
}

func projectMulgaeStatus(doc object) (object, bool) {
	out := scalars(doc, "run_id session_id run_state diagnostic_only publication_status coverage_status content_verdict ci_decision redaction_configured omitted_count")
	ok := projectRows(out, doc, "reasons", func(row object) object {
		return scalars(row, "code")
	})
	return out, ok
}

func projectPodwayStatus(doc object) (object, bool) {
	out := scalars(doc, "schema")
	nestedScalars(out, doc, "session", "id lifecycle")
	return out, true
}

func projectPodwayObserve(doc object) (object, bool) {
	out := scalars(doc, "schema active_items_total active_items_truncated")
	if status, ok := doc["status"].(object); ok {
		out["status"], _ = projectPodwayStatus(status)
	}
	return out, true
}

const pathRoot = `(?:/|[a-z]:[\\/]|\\\\|~/)`

var absolutePath = regexp.MustCompile(`(?i)(^|[\s=:()<>"'‘’“”\x60\[\],{}])` + pathRoot)
var absolutePathPrefix = regexp.MustCompile(`(?i)^` + pathRoot)

// ContainsAbsolutePath recognizes host paths inside display text.
func ContainsAbsolutePath(value string) bool { return absolutePath.MatchString(value) }

func haepariScalars(doc object, names string) object {
	out := scalars(doc, names)
	for key, value := range out {
		if text, ok := value.(string); ok && ContainsAbsolutePath(text) {
			delete(out, key)
		}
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
	nestedScalars(out, doc, "snapshot", receipt)
	nestedScalars(out, doc, "resync", receipt)
	ok := projectRows(out, doc, "events", projectHaepariEvent)
	return out, ok
}

func projectHaepariEvent(doc object) object {
	out := haepariScalars(doc, "cursor job_id kind")
	if payload, ok := doc["payload"].(object); ok {
		switch textField(doc, "kind") {
		case "finished":
			out["payload"] = haepariScalars(payload, "verdict cleanup_outcome reason")
		case "interrupted":
			out["payload"] = haepariScalars(payload, "from reason")
		}
	}
	return out
}
