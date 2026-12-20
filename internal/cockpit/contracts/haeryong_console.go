package contracts

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

const ConsoleRendererReason = "renderer_unavailable"

var consoleUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var consoleToken = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
var consoleDecimal = regexp.MustCompile(`^(0|[1-9][0-9]{0,19})$`)
var consoleDigest = regexp.MustCompile(`^(sha256:)?[0-9a-f]{64}$`)
var consolePathInText = regexp.MustCompile(`(?i)(^|[^\pL\pN_/])(?:/[^\s\pZ]|[a-z]:[/\\])|\\\\|file:|~/`)
var consoleClosingTag = regexp.MustCompile(`</[a-zA-Z][a-zA-Z0-9:-]*\s*>`)
var consoleSelfClosingTag = regexp.MustCompile(`(<[a-zA-Z][a-zA-Z0-9:-]*(?:[^<>"']|"[^"]*"|'[^']*')*)/>`)
var consoleWebScheme = regexp.MustCompile(`(?i)\bhttps?://`)
var consoleEscape = regexp.MustCompile(`(?i)%[0-9a-f]{2}|\\u00[0-9a-f]{2}`)
var consoleCredential = regexp.MustCompile(`(?i)\b(bearer[\s:+]|(authorization|cookie|csrf|grant|secret|token|context[_-]ref|principal[_-]ref|api[_-]key|password|x-gul-[a-z-]+)\s*[:=]|(gul-session|gul-actor):)[^\s]*`)

func ConsoleUUID(text string) bool { return consoleUUID.MatchString(text) }

func ConsoleToken(text string, max int) bool {
	return len(text) <= max && consoleToken.MatchString(text) && text != "." && text != ".."
}

func ConsoleCursor(text string) bool {
	return len(text) <= 4096 && text != "" && ConsoleText(text) &&
		!strings.ContainsAny(text, "/\\%?#& \t\r\n")
}

func ConsoleETag(text string) bool {
	return len(text) <= 256 && validHaeryongETag(text) && ConsoleText(text) && !strings.ContainsAny(text, "%,")
}

func ConsolePage(text string) bool {
	return utf8.ValidString(text) && LibraryPage(text) && ConsoleText(text) &&
		!strings.ContainsAny(text, ":%?#~") && !strings.ContainsFunc(text, unicode.IsControl)
}

func ConsolePageQuery(text string) bool {
	if text == "" {
		return true
	}
	if len(text) > 1024 || strings.ContainsAny(text, "%+") {
		return false
	}
	pairs := strings.Split(text, "&")
	if len(pairs) > 16 {
		return false
	}
	seen := map[string]bool{}
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || !slices.Contains([]string{"answer", "chapter", "from", "mode", "part"}, key) || !ConsoleToken(value, 128) || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func ConsoleFragment(text string) bool {
	if text == "" {
		return true
	}
	return ConsoleToken(text, 128)
}

// Inspect decoded representations too. The initial value remains literal text.
func ConsoleText(text string) bool {
	if len(text) > 65536 {
		return false
	}
	for range 5 {
		decoded := html.UnescapeString(text)
		pathText := consoleSelfClosingTag.ReplaceAllString(consoleClosingTag.ReplaceAllString(decoded, " "), "$1>")
		if !utf8.ValidString(text) || consolePathInText.MatchString(consoleWebScheme.ReplaceAllString(pathText, "https:")) || consoleCredential.MatchString(text) ||
			strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) {
			return false
		}
		normalized := strings.ReplaceAll(decoded, `\/`, "/")
		normalized = consoleEscape.ReplaceAllStringFunc(normalized, func(escape string) string {
			byteValue, _ := strconv.ParseUint(escape[len(escape)-2:], 16, 8)
			return string([]byte{byte(byteValue)})
		})
		if normalized == text {
			return true
		}
		text = normalized
	}
	return false
}

// ConsoleNoteEditable evaluates native fields that never enter the browser DTO.
func ConsoleNoteEditable(note map[string]any) bool {
	body, ok := note["body"].(string)
	if !ok || !ConsoleText(body) || !ConsoleETag(textField(note, "etag")) {
		return false
	}
	for _, field := range []string{"body_ref", "context_ref", "deleted_at"} {
		if value, present := note[field]; !present || value != nil {
			return false
		}
	}
	if note["context"] != nil || note["action"] == "delete" {
		return false
	}
	selected := note["selected_text"]
	return selected == nil || ConsoleText(textField(note, "selected_text")) && selected == textField(note, "selected_text")
}

func consoleNote(doc object) object {
	out := libraryAnnotation(doc)
	delete(out, "has_body_ref")
	out["editability"] = "protected"
	if ConsoleNoteEditable(doc) {
		out["editability"] = "editable"
	}
	return out
}

func consoleLocationParts(out object) {
	if value, exists := out["page_query"]; exists && (value != textField(out, "page_query") || !ConsolePageQuery(textField(out, "page_query"))) {
		out["page_query"] = ""
	}
	if value, exists := out["page_fragment"]; exists && (value != textField(out, "page_fragment") || !ConsoleFragment(textField(out, "page_fragment"))) {
		out["page_fragment"] = ""
	}
}

func consoleCAS(doc object, fields string) (object, bool) {
	out := scalars(doc, "document_id version_id exists revision etag required_precondition")
	out["page_position_url"] = nil
	exists, ok := doc["exists"].(bool)
	value, valueOK := doc["value"].(object)
	if !ok || !valueOK {
		return nil, false
	}
	if exists {
		if !ConsoleETag(textField(doc, "etag")) || !consoleNumber(doc["revision"]) {
			return nil, false
		}
	} else {
		out["etag"], out["revision"], out["required_precondition"] = nil, nil, "if_none_match_star"
	}
	safe := make(object)
	for _, field := range strings.Fields(fields) {
		entry, present := value[field]
		if !present {
			return nil, false
		}
		safe[field] = entry
	}
	consoleLocationParts(safe)
	if safe["page_query"] == "" && !strings.Contains(fields, "page_query") {
		delete(safe, "page_query")
	}
	if safe["page_fragment"] == "" && !strings.Contains(fields, "page_fragment") {
		delete(safe, "page_fragment")
	}
	if state, present := safe["state"]; present && state != "unreviewed" && state != "reviewing" && state != "reviewed" {
		return nil, false
	}
	if flag, present := safe["flag"]; present {
		if _, ok := flag.(bool); !ok {
			return nil, false
		}
	}
	if opened, present := safe["opened"]; present {
		if _, ok := opened.(bool); !ok {
			return nil, false
		}
	}
	out["value"] = safe
	return out, true
}

func consoleNumber(value any) bool {
	switch n := value.(type) {
	case json.Number:
		return consoleDecimal.MatchString(n.String())
	case string:
		return consoleDecimal.MatchString(n)
	}
	return false
}

func consoleReader(doc object, target string) (object, bool) {
	if doc["version_id"] != target {
		return nil, false
	}
	out := scalars(doc, "version_id viewer_profile default_page selected_page requested_page navigation_path")
	for _, field := range strings.Fields("default_page selected_page requested_page navigation_path") {
		out[field] = doc[field]
	}
	out["files_url"] = "/api/v1/versions/" + target + "/files"
	out["selected_file_url"], out["render_sessions_url"] = nil, nil
	out["renderer_available"], out["renderer_unavailable_reason"] = false, ConsoleRendererReason
	out["delivery"] = "authenticated_attachment"
	return out, out["viewer_profile"] == "html_js_v1"
}

func consoleEndpoint(doc object) object {
	out := scalars(doc, "document_id version_id page_path region_id requested_path resolved_path page_query page_fragment")
	consoleLocationParts(out)
	if text := textField(out, "region_id"); text != "" && !ConsoleToken(text, 128) {
		out["region_id"] = nil
	}
	return out
}

func consoleReference(doc object, backlink bool) (object, bool) {
	out := scalars(doc, "id edge_id reference_id relation label resolution reason")
	if !ConsoleToken(textField(out, "reason"), 96) && out["reason"] != nil {
		return nil, false
	}
	out["reader_url"] = nil
	from, ok := doc["from"].(object)
	if !ok {
		return nil, false
	}
	out["from"] = consoleEndpoint(from)
	target, has := doc["target"].(object)
	out["target"] = nil
	if has {
		out["target"] = consoleEndpoint(target)
	}
	link := target
	if backlink {
		link = from
	}
	if !backlink && !slices.Contains([]string{"resolved", "unresolved", "unavailable", "tombstoned"}, textField(out, "resolution")) {
		return nil, false
	}
	if backlink || out["resolution"] == "resolved" || out["resolution"] == "unresolved" && has {
		d, v := textField(link, "document_id"), textField(link, "version_id")
		if !ConsoleUUID(d) || !ConsoleUUID(v) {
			return nil, false
		}
		values := url.Values{}
		if page := textField(link, "page_path"); page != "" {
			if !ConsolePage(page) {
				return nil, false
			}
			values.Set("page", page)
		}
		if q := textField(link, "page_query"); q != "" && ConsolePageQuery(q) {
			values.Set("page_query", q)
		}
		if fragment := textField(link, "page_fragment"); fragment != "" && ConsoleFragment(fragment) {
			values.Set("page_fragment", fragment)
		}
		href := "/documents/" + d + "/versions/" + v
		if len(values) > 0 {
			href += "?" + values.Encode()
		}
		if region := textField(link, "region_id"); ConsoleToken(region, 128) {
			href += "#region=" + region
		}
		out["reader_url"] = href
	}
	return out, true
}

func consoleReferencePage(doc object, backlink bool, target string) (object, bool) {
	valid := true
	out, ok := libraryList("ignored", func(object) object { return nil })(object{"items": nil, "next_cursor": doc["next_cursor"]})
	if !ok {
		return nil, false
	}
	if doc["items"] != nil {
		ok = projectRows(out, doc, "items", func(row object) object {
			safe, accepted := consoleReference(row, backlink)
			if backlink {
				endpoint, _ := row["target"].(object)
				accepted = accepted && endpoint["version_id"] == target
			}
			valid = valid && accepted
			return safe
		})
	}
	if backlink {
		scope, _ := doc["scope"].(object)
		if scope["version_id"] != target {
			return nil, false
		}
		out["scope"] = consoleEndpoint(scope)
	} else {
		nestedScalars(out, doc, "materialization", "state reason updated_at")
	}
	nestedScalars(out, doc, "counts", "total resolved unresolved unavailable tombstoned edge_count referenced_document_count referring_document_count")
	return out, ok && valid
}

func consoleJob(doc object) object {
	out := scalars(doc, "job_id kind state revision updated_at created_at")
	if refs := libraryCorrelationRefs(doc["context_refs"]); refs != nil {
		out["context_refs"] = refs
	}
	return out
}

func consoleJobValid(doc object) bool {
	return ConsoleUUID(textField(doc, "job_id")) && slices.Contains(strings.Fields("queued running paused interrupted reconciling cancelling completed failed cancelled"), textField(doc, "state")) &&
		slices.Contains(strings.Fields("local_authoring upload_seal import generation question scan maintenance lifecycle backup export derived_index restore"), textField(doc, "kind"))
}

func consoleJobs(doc object) (object, bool) {
	out := object{"items": []object{}}
	if cursor, present := doc["next_cursor"]; present && cursor != nil {
		text, ok := cursor.(string)
		if !ok || !ConsoleCursor(text) {
			return nil, false
		}
		out["next_cursor"] = text
	} else {
		out["next_cursor"] = nil
	}
	key := "items"
	if _, exists := doc[key]; !exists {
		key = "jobs"
	}
	rows, ok := doc[key]
	if !ok {
		return nil, false
	}
	if rows == nil {
		return out, true
	}
	valid := true
	projected := object{}
	ok = projectRows(projected, doc, key, func(row object) object { valid = valid && consoleJobValid(row); return consoleJob(row) })
	out["items"] = projected[key]
	return out, valid && ok
}

func ConsoleProject(operation, target, parent string, doc map[string]any) (json.RawMessage, error) {
	var out object
	var ok bool
	switch operation {
	case "library-capabilities":
		out, ok = projectLibraryCapabilities(doc)
		if ok {
			features := out["features"].(object)
			for _, key := range strings.Fields("ai provider generation questions scans lifecycle purge management_overlays scheduler renderer source_verification streamed_files byte_ranges resumable_uploads atomic_import backup") {
				features[key] = false
			}
			out["renderer_unavailable_reason"] = ConsoleRendererReason
		}
	case "library-search":
		out, ok = projectLibrarySearch(doc)
		delete(out, "query")
	case "library-review", "put-versions-id-review":
		out, ok = consoleCAS(doc, "state reviewed_at")
		ok = ok && doc["version_id"] == target
	case "library-revisit", "put-documents-id-revisit":
		out, ok = consoleCAS(doc, "flag")
		ok = ok && doc["document_id"] == target
	case "get-versions-id-reader-preference", "put-versions-id-reader-preference":
		out, ok = consoleCAS(doc, "default_page")
		ok = ok && (doc["version_id"] == nil || doc["version_id"] == target)
	case "get-versions-id-reading-position", "put-versions-id-reading-position":
		out, ok = consoleCAS(doc, "page_path page_query page_fragment opened")
		ok = ok && (doc["version_id"] == nil || doc["version_id"] == target)
	case "get-versions-id-render-bootstrap":
		out, ok = consoleReader(doc, target)
	case "library-annotations", "get-annotations-id-history":
		out, ok = libraryList("annotation_id", consoleNote)(doc)
		if ok {
			items, _ := out["items"].([]any)
			for _, row := range items {
				item, _ := row.(object)
				anchor, _ := item["anchor"].(object)
				if operation == "library-annotations" && anchor["version_id"] != target {
					ok = false
				}
				if operation == "get-annotations-id-history" && item["annotation_id"] != target {
					ok = false
				}
			}
		}
	case "get-annotations-id", "patch-annotations-id", "post-versions-id-annotations":
		out, ok = libraryRecord("annotation_id", consoleNote)(doc)
		if operation == "post-versions-id-annotations" {
			anchor, _ := doc["anchor"].(object)
			ok = ok && anchor["version_id"] == target && doc["document_id"] == parent
		} else {
			ok = ok && doc["annotation_id"] == target
		}
	case "get-versions-id-review-history":
		out, ok = libraryList("event_id", func(row object) object {
			return scalars(row, "event_id version_id action old_state new_state created_at")
		})(doc)
	case "get-versions-id-references", "get-versions-id-backlinks":
		out, ok = consoleReferencePage(doc, operation == "get-versions-id-backlinks", target)
	case "get-versions-id-references-resolve":
		out, ok = consoleReference(doc, false)
	case "get-jobs":
		out, ok = consoleJobs(doc)
	case "get-jobs-id", "post-jobs-id-cancel":
		out, ok = consoleJob(doc), consoleJobValid(doc) && doc["job_id"] == target
	case "get-drafts-id", "patch-drafts-id", "post-drafts-id-reject":
		out, ok = libraryRecord("draft_id", libraryDraft)(doc)
		ok = ok && out["draft_id"] == target
	case "post-drafts-id-publish":
		out, ok = libraryRecord("draft_id", libraryDraftPublish)(doc)
		ok = ok && out["draft_id"] == target
	case "get-drafts", "get-drafts-id-files", "get-drafts-id-history":
		if project := haeryongLibraryProjections[operation]; project != nil {
			out, ok = project(doc)
		}
		if operation == "get-drafts-id-history" && ok {
			if rows, _ := out["items"].([]any); ok {
				for _, row := range rows {
					item, _ := row.(object)
					ok = ok && item["draft_id"] == target
				}
			}
		}
	default:
		if project := haeryongLibraryProjections[operation]; project != nil {
			out, ok = project(doc)
		}
		switch operation {
		case "library-document":
			ok = ok && out["document_id"] == target
		case "library-version":
			ok = ok && out["version_id"] == target && ConsoleUUID(textField(out, "document_id"))
		case "operation-outcome":
			ok = ok && out["operation_id"] == target
		case "library-versions":
			if rows, _ := out["items"].([]any); ok {
				for _, row := range rows {
					item, _ := row.(object)
					ok = ok && item["document_id"] == target
				}
			}
		}
	}
	if !ok || !consoleFields(out) {
		return nil, ErrIncompatible
	}
	return rawJSON(out), nil
}

func consoleFields(value any) bool {
	switch node := value.(type) {
	case object:
		for key, value := range node {
			if value == nil {
				continue
			}
			text, _ := value.(string)
			switch key {
			case "document_id", "latest_version_id", "version_id", "published_version_id", "project_id", "base_version_id", "draft_id", "annotation_id", "job_id", "event_id", "edge_id", "purpose_version_id", "last_reviewed_version_id", "continue_review_version_id", "unfiled_project_id":
				if !ConsoleUUID(text) {
					return false
				}
			case "path", "page_path", "default_page", "selected_page", "requested_page", "navigation_path", "resolved_path", "requested_path":
				if !ConsolePage(text) {
					return false
				}
			case "id", "library_id", "runtime_generation", "stream_epoch", "source_id", "region_id", "reference_id":
				if !ConsoleToken(text, 128) {
					return false
				}
			case "next_cursor":
				if !ConsoleCursor(text) {
					return false
				}
			case "etag":
				if !ConsoleETag(text) {
					return false
				}
			case "sequence", "revision", "byte_size", "total_matches", "version_count", "permissions_revision", "edge_count", "referenced_document_count", "referring_document_count":
				if !consoleNumber(value) {
					return false
				}
			case "created_at", "updated_at", "reviewed_at", "deleted_at":
				if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
					return false
				}
			case "payload_sha256", "bytes_sha256", "manifest_sha256", "supplied_metadata_sha256":
				if !consoleDigest.MatchString(text) {
					return false
				}
			case "title", "title_snapshot", "project_name_snapshot", "name", "label", "snippet", "relation", "selected_text", "body":
				if _, isText := value.(string); !isText || !ConsoleText(text) {
					node[key] = nil
				}
			case "state", "kind", "status", "reason", "code", "lifecycle", "review_state", "anchor_state", "body_state", "document_purpose", "viewer_profile", "old_state", "new_state", "action", "preview", "required_precondition", "source_basis", "candidate_origin":
				if !ConsoleToken(text, 96) {
					return false
				}
			case "media_type":
				if !validHaeryongMediaType(text) || !ConsoleText(text) {
					return false
				}
			case "features":
				features, ok := value.(object)
				if !ok {
					return false
				}
				for _, feature := range features {
					if _, ok := feature.(bool); !ok {
						return false
					}
				}
			case "reader_url", "files_url":
				// These URLs are emitted only by the checked constructors above.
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
				if !consoleFields(value) {
					return false
				}
			}
		}
	case []object:
		for _, row := range node {
			if !consoleFields(row) {
				return false
			}
		}
	case []any:
		for _, row := range node {
			if !consoleFields(row) {
				return false
			}
		}
	case []string:
		for _, row := range node {
			if !ConsoleToken(row, 128) {
				return false
			}
		}
	case string:
		return ConsoleText(node)
	}
	return true
}
