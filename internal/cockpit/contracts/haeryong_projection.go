package contracts

import (
	"encoding/json"
	"strings"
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
	"library-capabilities": projectLibraryCapabilities,
	"library-projects":     libraryList("project_id", libraryProject),
	"library-documents":    libraryList("document_id", libraryDocument),
	"library-document":     libraryRecord("document_id", libraryDocument),
	"library-versions":     libraryList("version_id", libraryVersion),
	"library-version":      libraryRecord("version_id", libraryVersion),
	"library-files":        libraryList("path", libraryFile),
	"library-search":       projectLibrarySearch,
	"library-annotations":  libraryList("annotation_id", libraryAnnotation),
	"library-review":       projectLibraryReview,
	"library-revisit":      projectLibraryRevisit,
	"library-file":         libraryRecord("path", libraryFile),
}

func ProjectHaeryongLibrary(result ReadResult) (json.RawMessage, error) {
	project := haeryongLibraryProjections[result.id]
	doc, ok := result.data.(object)
	if project == nil || result.meta.Schema != HaeryongLibrarySchema || !result.hasData || !ok {
		return nil, ErrIncompatible
	}
	out, ok := project(doc)
	if !ok {
		return nil, ErrIncompatible
	}
	return rawJSON(out), nil
}

func projectLibraryCapabilities(doc object) (object, bool) {
	out := scalars(doc, "library_id api_version")
	for _, field := range []string{"runtime_generation", "stream_epoch", "unfiled_project_id"} {
		if id := textField(doc, field); LibraryID(id) {
			out[field] = id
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

func libraryList(identity string, row func(object) object) readProjection {
	return func(doc object) (object, bool) {
		out := make(object)
		cursor, present := doc["next_cursor"]
		if text, ok := cursor.(string); ok {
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
	if path := textField(doc, key); LibraryPage(path) {
		out[key] = path
	} else {
		out[key] = nil
	}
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
	for _, field := range []string{"anchor", "original_anchor"} {
		if anchor, ok := doc[field].(object); ok {
			safe := scalars(anchor, "version_id region_id page_query page_fragment")
			libraryPageField(safe, anchor, "page_path")
			out[field] = safe
		}
	}
	nestedScalars(out, doc, "resolution", "status reason")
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
