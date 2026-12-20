package contracts

import (
	"encoding/json"
	"mime"
	"regexp"
	"strings"
	"unicode"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

const HaeryongLibrarySchema = "haeryong.library/v1"

// Haeryong Library responses use one reviewed DTO per operation at both
// browser ingresses. Native URLs, filesystem locations and auth fields have
// no place in these DTOs.
var haeryongLibraryProjections = map[string]readProjection{
	"library-status": func(doc object) (object, bool) {
		out := scalars(doc, "state ready control_ready")
		nestedScalars(out, doc, "storage", "state ready")
		return out, true
	},
	"library-capabilities":   projectLibraryCapabilities,
	"library-projects":       libraryList("project_id", libraryProject),
	"library-documents":      libraryList("document_id", libraryDocument),
	"library-document":       libraryRecord("document_id", libraryDocument),
	"library-versions":       libraryList("version_id", libraryVersion),
	"library-version":        libraryRecord("version_id", libraryVersion),
	"library-files":          libraryList("path", libraryFile),
	"library-search":         projectLibrarySearch,
	"library-annotations":    libraryList("annotation_id", libraryAnnotation),
	"library-review":         projectLibraryReview,
	"library-revisit":        projectLibraryRevisit,
	"library-file":           libraryRecord("path", libraryFile),
	"get-drafts":             libraryList("draft_id", libraryDraft),
	"get-drafts-id":          libraryRecord("draft_id", libraryDraft),
	"get-drafts-id-files":    libraryList("path", libraryFile),
	"get-drafts-id-file":     libraryRecord("path", libraryFile),
	"get-drafts-id-history":  libraryList("draft_id", libraryDraftHistory),
	"get-jobs":               libraryList("job_id", libraryJob),
	"get-jobs-id":            libraryRecord("job_id", libraryJob),
	"operation-outcome":      projectOperationOutcome,
	"post-drafts-id-publish": libraryRecord("draft_id", libraryDraftPublish),
	"post-drafts-id-reject":  libraryRecord("draft_id", libraryDraft),
	"post-drafts-id-retry":   projectDraftRetry,
}

var haeryongState = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
var haeryongRegionScheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

// Check structured fields in the projected DTO. Titles and prose retain their
// text semantics, and declared logical path fields have their own grammar.
func validHaeryongFields(value any) bool {
	switch node := value.(type) {
	case object:
		for key, value := range node {
			if value == nil {
				continue
			}
			switch key {
			case "state", "status", "lifecycle", "review_state", "anchor_state", "body_state", "kind", "preview", "required_precondition", "candidate_origin", "intent":
				if token, ok := value.(string); !ok || !haeryongState.MatchString(token) {
					return false
				}
			case "etag":
				if tag, ok := value.(string); !ok || !validHaeryongETag(tag) {
					return false
				}
			case "media_type":
				if media, ok := value.(string); !ok || !validHaeryongMediaType(media) {
					return false
				}
			case "region_id":
				if id, ok := value.(string); !ok || id == "" || strings.ContainsAny(id, `/\`) ||
					id == ".." || strings.ContainsFunc(id, unicode.IsControl) ||
					haeryongRegionScheme.MatchString(strings.TrimSpace(id)) {
					return false
				}
			case "ready", "control_ready":
				if _, ok := value.(bool); !ok {
					return false
				}
			case "path", "page_path", "asset_path", "default_page":
				if value != nil {
					path, ok := value.(string)
					if !ok || !LibraryPage(path) {
						return false
					}
				}
			case "changed_paths":
				items, ok := value.([]any)
				if value != nil && !ok {
					return false
				}
				for _, item := range items {
					if path, ok := item.(string); !ok || !LibraryPage(path) {
						return false
					}
				}
			case "context_refs":
				refs, ok := value.([]string)
				if !ok || len(refs) > anchors.MaxRefs {
					return false
				}
				for _, ref := range refs {
					if !ValidPublicContextRef(ref) {
						return false
					}
				}
			default:
				if strings.HasSuffix(key, "_id") {
					if id, ok := value.(string); !ok || !LibraryID(id) {
						return false
					}
				}
				if !validHaeryongFields(value) {
					return false
				}
			}
		}
	case []any:
		for _, item := range node {
			if !validHaeryongFields(item) {
				return false
			}
		}
	}
	return true
}

func validHaeryongETag(value string) bool {
	return len(value) > 2 && value[0] == '"' && value[len(value)-1] == '"' &&
		!strings.ContainsFunc(value[1:len(value)-1], func(c rune) bool {
			return c <= ' ' || c == 127 || strings.ContainsRune(`"\/`, c)
		})
}

func validHaeryongMediaType(value string) bool {
	if strings.Count(value, "/") != 1 || strings.ContainsAny(value, `\:`) || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	media, params, err := mime.ParseMediaType(value)
	if err != nil || !strings.Contains(media, "/") || strings.ContainsRune(media, '*') {
		return false
	}
	// Encoded MIME parameters can introduce separators after parsing.
	for _, param := range params {
		if strings.ContainsAny(param, `/\:`) || strings.ContainsFunc(param, unicode.IsControl) {
			return false
		}
	}
	return true
}

func safeHaeryongProjection(project readProjection, doc object) (object, bool) {
	dto, ok := project(doc)
	return dto, ok && validHaeryongFields(dto)
}

func ProjectHaeryongLibrary(result ReadResult) (json.RawMessage, error) {
	project := haeryongLibraryProjections[result.id]
	doc, ok := result.data.(object)
	if project == nil || result.meta.Schema != HaeryongLibrarySchema || !result.hasData || !ok {
		return nil, ErrIncompatible
	}
	out, ok := safeHaeryongProjection(project, doc)
	if !ok {
		return nil, ErrIncompatible
	}
	return rawJSON(out), nil
}

func projectLibraryCapabilities(doc object) (object, bool) {
	out := scalars(doc, "library_id api_version")
	for _, field := range []string{"runtime_generation", "stream_epoch", "unfiled_project_id"} {
		if value, present := doc[field]; present && value != nil {
			if id, ok := value.(string); !ok || !LibraryID(id) {
				return nil, false
			}
			out[field] = value
		}
	}
	features, ok := doc["features"].(object)
	if !ok || textField(doc, "api_version") != "1.0" || !LibraryID(textField(doc, "library_id")) {
		return nil, false
	}
	bools := make(object)
	for _, key := range strings.Fields("ai drafts provider generation questions scans scheduler management_overlays document_purpose purpose_discovery resumable_uploads atomic_import cursor_files streamed_files byte_ranges source_verification html_js_v1 multi_page_loader renderer preview search references backlinks review annotations revisit lifecycle purge backup") {
		if flag, ok := features[key].(bool); ok {
			bools[key] = flag
		}
	}
	out["features"] = bools
	return out, true
}

func libraryRecord(identity string, row func(object) object) readProjection {
	return func(doc object) (object, bool) {
		if identity == "path" {
			return row(doc), LibraryPage(textField(doc, identity))
		}
		return row(doc), LibraryID(textField(doc, identity))
	}
}

func opaqueLibraryCursor(value string) bool {
	return len(value) <= 4096 && !ContainsAbsolutePath(value)
}

func libraryList(identity string, row func(object) object) readProjection {
	return func(doc object) (object, bool) {
		out := make(object)
		cursor, present := doc["next_cursor"]
		if text, ok := cursor.(string); ok && opaqueLibraryCursor(text) {
			out["next_cursor"] = text
		} else if !present || cursor != nil {
			return nil, false
		} else {
			out["next_cursor"] = nil
		}
		valid := true
		project := libraryRecord(identity, row)
		ok := projectRows(out, doc, "items", func(item object) object {
			result, ok := project(item)
			valid = valid && ok
			return result
		})
		// Native collections can encode an empty slice as null.
		if rows, present := doc["items"]; present && rows == nil {
			out["items"] = []object{}
			ok = true
		}
		return out, ok && valid && out["items"] != nil
	}
}

func libraryProject(doc object) object {
	return scalars(doc, "project_id name lifecycle revision permissions_revision updated_at etag")
}

func libraryDocument(doc object) object {
	return scalars(doc, "document_id project_id title lifecycle latest_version_id revision updated_at document_purpose project_name_snapshot purpose_version_id review_state revisit reviewed_at last_reviewed_version_id updated_since_review continue_review_version_id etag")
}

func libraryPageField(out, doc object, key string) {
	out[key] = doc[key]
}

func libraryVersion(doc object) object {
	out := scalars(doc, "version_id document_id sequence base_version_id title_snapshot viewer_profile source_basis payload_sha256 manifest_sha256 supplied_metadata_sha256 document_purpose project_name_snapshot etag")
	libraryPageField(out, doc, "default_page")
	return out
}

func libraryFile(doc object) object {
	return scalars(doc, "path kind byte_size bytes_sha256 media_type preview etag")
}

func projectLibrarySearch(doc object) (object, bool) {
	out, ok := libraryList("document_id", func(hit object) object {
		row := scalars(hit, "kind project_id document_id version_id sequence title lifecycle region_id source_id anchor_state body_state snippet document_purpose project_name_snapshot")
		row["match_fields"] = libraryStrings(hit["match_fields"])
		libraryPageField(row, hit, "page_path")
		return row
	})(doc)
	if !ok {
		return nil, false
	}
	index, ok := doc["index"].(object)
	if !ok {
		return nil, false
	}
	stats := scalars(index, "state versions_total versions_complete files_total files_discovered html_total html_complete html_pending html_failed unsupported_bodies discovery_complete")
	stats["limitations"] = libraryStrings(index["limitations"])
	projectRows(stats, index, "reasons", func(row object) object { return scalars(row, "code version_count") })
	out["index"] = stats
	nestedScalars(out, doc, "query", "text normalized mode")
	nestedScalars(out, doc, "filters", "document_purpose project_id lifecycle versions kind")
	out["total_matches"] = doc["total_matches"]
	if _, ok := out["total_matches"].(string); !ok {
		return nil, false
	}
	return out, true
}

func libraryStrings(value any) []string {
	result := []string{}
	items, _ := value.([]any)
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func libraryAnnotation(doc object) object {
	out := scalars(doc, "annotation_id document_id body selected_text created_at updated_at deleted_at revision etag action")
	if body, present := doc["body"]; present && body == nil && doc["body_ref"] != nil {
		out["has_body_ref"] = true
	}
	for _, field := range []string{"body", "selected_text"} {
		value, ok := doc[field].(string)
		if !ok || !ConsoleText(value) {
			out[field] = nil
		}
	}
	for _, field := range []string{"anchor", "original_anchor"} {
		if anchor, ok := doc[field].(object); ok {
			safe := scalars(anchor, "version_id region_id page_query page_fragment")
			libraryPageField(safe, anchor, "page_path")
			consoleLocationParts(safe)
			out[field] = safe
		}
	}
	nestedScalars(out, doc, "resolution", "status reason")
	if resolution, ok := out["resolution"].(object); ok && !ConsoleToken(textField(resolution, "reason"), 96) {
		delete(resolution, "reason")
	}
	return out
}

func projectLibraryReview(doc object) (object, bool) {
	out := scalars(doc, "version_id exists revision etag required_precondition")
	nestedScalars(out, doc, "value", "state reviewed_at")
	return out, LibraryID(textField(doc, "version_id")) && out["value"] != nil
}

func projectLibraryRevisit(doc object) (object, bool) {
	out := scalars(doc, "document_id exists revision etag required_precondition")
	nestedScalars(out, doc, "value", "flag")
	return out, LibraryID(textField(doc, "document_id")) && out["value"] != nil
}

func ValidPublicContextRef(ref string) bool {
	if haepariUnsafe(ref) {
		return false
	}
	_, err := anchors.ParseRef(ref)
	return err == nil
}

func libraryCorrelationRefs(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, min(len(items), anchors.MaxRefs))
	seen := make(map[string]bool, anchors.MaxRefs)
	for _, item := range items {
		if len(out) == anchors.MaxRefs {
			break
		}
		ref, ok := item.(string)
		if !ok || seen[ref] || !ValidPublicContextRef(ref) {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

func libraryDraft(doc object) object {
	out := scalars(doc, "draft_id project_id document_id base_version_id state revision etag created_at updated_at candidate_origin")
	if _, has := doc["title"]; has {
		if title, ok := doc["title"].(string); ok && ConsoleText(title) {
			out["title"] = title
		} else {
			out["title"] = nil
		}
	}
	if _, has := doc["default_page"]; has {
		libraryPageField(out, doc, "default_page")
	}
	return out
}

func libraryDraftPublish(doc object) object {
	out := libraryDraft(doc)
	if _, has := doc["published_version_id"]; has {
		if verID, ok := doc["published_version_id"].(string); ok && ConsoleUUID(verID) {
			out["published_version_id"] = verID
		} else {
			out["published_version_id"] = nil
		}
	}
	return out
}

func libraryDraftHistory(doc object) object {
	out := scalars(doc, "draft_id revision state created_at candidate_origin")
	if _, has := doc["title"]; has {
		if title, ok := doc["title"].(string); ok && ConsoleText(title) {
			out["title"] = title
		} else {
			out["title"] = nil
		}
	}
	if _, has := doc["default_page"]; has {
		libraryPageField(out, doc, "default_page")
	}
	return out
}

func libraryJob(doc object) object {
	out := scalars(doc, "job_id kind state revision created_at updated_at")
	if refs := libraryCorrelationRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out
}

func projectOperationOutcome(doc object) (object, bool) {
	out := scalars(doc, "operation_id state original_status job_id")
	return out, LibraryID(textField(doc, "operation_id")) && haeryongState.MatchString(textField(doc, "state"))
}

func projectDraftRetry(doc object) (object, bool) {
	out := scalars(doc, "operation_id job_id draft_id intent")
	return out, LibraryID(textField(doc, "operation_id")) && LibraryID(textField(doc, "job_id")) && LibraryID(textField(doc, "draft_id"))
}
