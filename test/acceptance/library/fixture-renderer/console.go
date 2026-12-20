package fixturerenderer

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const projectID = "10000000-0000-0000-0000-000000000003"
const fixtureNoteID = "10000000-0000-0000-0000-000000000004"
const protectedNoteID = "10000000-0000-0000-0000-000000000005"
const jobOK = "10000000-0000-0000-0000-000000000006"
const jobFailure = "10000000-0000-0000-0000-000000000008"
const jobAccepted = "10000000-0000-0000-0000-000000000007"
const fixtureTime = "2026-12-01T00:00:00Z"
const fixturePrivate = "%252FUsers%252FPRIVATE_K2_CONSOLE"

type fixtureRecord = map[string]any
type consoleState struct {
	review, revisit                                                fixtureRecord
	positions, preferences                                         map[string]fixtureRecord
	scroll, scrollReplies                                          map[string]fixtureRecord
	notes                                                          map[string]fixtureRecord
	drafts                                                         map[string]fixtureRecord
	noteHistory                                                    map[string][]fixtureRecord
	jobs, outcomes                                                 map[string]fixtureRecord
	failedSearch, failJobs, busy, loseNote, hideOutcome, failNotes bool
	cancelKeys                                                     map[string]string
}

func (f *Fixture) initConsole() {
	s := &f.console
	if s.notes != nil {
		return
	}
	s.positions = make(map[string]fixtureRecord)
	s.preferences = make(map[string]fixtureRecord)
	s.notes = map[string]fixtureRecord{
		fixtureNoteID:   fixtureNote(fixtureNoteID, "<strong>fixture note</strong>", 1),
		protectedNoteID: fixtureNote(protectedNoteID, fixturePrivate, 1),
	}
	protected := s.notes[protectedNoteID]
	protected["context_ref"] = "10000000-0000-0000-0000-000000000009"
	protected["body_ref"] = fixtureRecord{"bytes_sha256": strings.Repeat("a", 64), "byte_size": "7", "media_type": "text/plain", "content_url": fixturePrivate}
	s.noteHistory = make(map[string][]fixtureRecord)
	s.jobs = map[string]fixtureRecord{
		jobOK:       {"job_id": jobOK, "kind": "import", "state": "running", "revision": 1, "cancel_requested": false},
		jobAccepted: {"job_id": jobAccepted, "kind": "derived_index", "state": "running", "revision": 1, "cancel_requested": false},
	}
	s.jobs[jobFailure] = fixtureRecord{"job_id": jobFailure, "kind": "maintenance", "state": "running", "revision": 1, "cancel_requested": false}
	s.drafts = map[string]fixtureRecord{
		DraftID: {
			"draft_id": DraftID, "project_id": projectID, "document_id": DocumentID, "base_version_id": VersionID,
			"job_id": jobOK, "state": "ready", "intent": "draft", "revision": 1, "created_at": fixtureTime,
			"updated_at": fixtureTime, "payload_sha256": strings.Repeat("a", 64), "metadata_sha256": strings.Repeat("b", 64),
			"published_version_id": nil, "failure_reason": nil, "etag": `"draft-1"`, "candidate_origin": "local_authoring",
			"title": "Fixture Draft", "default_page": "index.html",
		},
		DraftRejectID: {
			"draft_id": DraftRejectID, "project_id": projectID, "document_id": nil, "base_version_id": nil,
			"job_id": jobOK, "state": "ready", "intent": "draft", "revision": 1, "created_at": fixtureTime,
			"updated_at": fixtureTime, "payload_sha256": strings.Repeat("a", 64), "metadata_sha256": strings.Repeat("b", 64),
			"published_version_id": nil, "failure_reason": nil, "etag": `"draft-rej-1"`, "candidate_origin": "local_authoring",
			"title": "Rejectable Draft", "default_page": "index.html",
		},
	}
	s.outcomes = make(map[string]fixtureRecord)
	s.cancelKeys = make(map[string]string)
}

func (f *Fixture) ConsoleChange(action string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initConsole()
	s := &f.console
	switch action {
	case "console-busy", "console-ready":
		s.busy = action == "console-busy"
		return
	case "draft-bump":
		if draft := s.drafts[DraftID]; draft != nil && draft["state"] == "ready" {
			rev := draft["revision"].(int) + 1
			draft["revision"] = rev
			draft["etag"] = fmt.Sprintf(`"draft-%d"`, rev)
		}
		return
	case "console-lose-note":
		s.loseNote, s.hideOutcome = true, true
		return
	case "console-show-outcome":
		s.hideOutcome = false
		return
	case "console-notes-fail":
		s.failNotes = true
	case "console-resync-fail":
		s.failJobs = true
	case "console-terminal-fail":
		s.failJobs = true
		s.jobs[jobAccepted]["state"] = "cancelled"
		key := s.cancelKeys[jobAccepted]
		s.outcomes[key] = fixtureRecord{"operation_id": key, "state": "completed", "original_status": 200,
			"result_metadata": fixtureRecord{"job_id": jobAccepted}}
	case "console-cancel-failure":
		s.jobs[jobFailure]["cancel_requested"] = false
		key := s.cancelKeys[jobFailure]
		s.outcomes[key] = fixtureRecord{"operation_id": key, "state": "failed", "original_status": 409}
	}
	f.counts.ConsoleInvalidations++
	event := "library.invalidated"
	if action == "console-resync-fail" {
		event = "resync.required"
	}
	for sub := range f.subscribers {
		select {
		case sub <- event:
		default:
		}
	}
}

func fixtureList(items ...fixtureRecord) fixtureRecord {
	return fixtureRecord{"items": items, "next_cursor": nil}
}
func fixtureNote(id, body string, rev int) fixtureRecord {
	anchor := fixtureRecord{"version_id": VersionID, "page_path": nil, "region_id": nil, "page_query": "", "page_fragment": ""}
	return fixtureRecord{"annotation_id": id, "document_id": DocumentID, "body": body, "selected_text": nil,
		"created_at": fixtureTime, "updated_at": fixtureTime, "revision": rev, "etag": fmt.Sprintf(`"note-%d"`, rev),
		"anchor": anchor, "original_anchor": anchor, "resolution": fixtureRecord{"status": "resolved", "reason": nil},
		"history_url": "/api/v1/annotations/" + id + "/history", "actor_session": DocumentID,
		"context_ref": nil, "body_ref": nil, "deleted_at": nil, "action": "create"}
}

func consoleFixtureError(w http.ResponseWriter, status int, code, reason string) {
	reply(w, status, fixtureRecord{"request_id": "tool-fixture", "error": fixtureRecord{"code": code, "retryable": false, "message": fixturePrivate, "details": fixtureRecord{"reason": reason, "private": fixturePrivate}}})
}

func fixtureCAS(w http.ResponseWriter, r *http.Request, record *fixtureRecord, defaults fixtureRecord, identity fixtureRecord) bool {
	current := *record
	status := http.StatusOK
	if current == nil {
		current = fixtureRecord{"exists": false, "revision": nil, "etag": nil, "value": defaults, "required_precondition": "if_none_match_star"}
		for k, v := range identity {
			current[k] = v
		}
	}
	if r.Method == http.MethodPut {
		if current["exists"] == false && r.Header.Get("If-None-Match") != "*" ||
			current["exists"] == true && current["etag"] != r.Header.Get("If-Match") {
			consoleFixtureError(w, 412, "PRECONDITION_FAILED", "cas")
			return true
		}
		var data fixtureRecord
		if json.NewDecoder(r.Body).Decode(&data) != nil {
			consoleFixtureError(w, 400, "INVALID_REQUEST", "json")
			return true
		}
		if _, ok := data["action"]; ok {
			delete(data, "action")
			data["reviewed_at"] = nil
		}
		n, _ := current["revision"].(int)
		current["exists"], current["revision"], current["value"], current["etag"] = true, n+1, data, fmt.Sprintf(`"cas-%d"`, n+1)
		delete(current, "required_precondition")
		*record = current
	}
	if tag, ok := current["etag"].(string); ok {
		w.Header().Set("ETag", tag)
	}
	reply(w, status, renderEnvelope(r, current))
	return true
}

func (f *Fixture) consoleControl(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/api/v1/search" {
		return f.consoleSearch(w, r)
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return false
	}
	method := r.Method
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initConsole()
	s := &f.console
	if len(parts) == 3 && parts[0] == "versions" && slices.Contains([]string{VersionID, MappedVersionID, unmappedVersionID}, parts[1]) {
		version := parts[1]
		id := fixtureRecord{"version_id": version}
		page := any("index.html")
		if version == unmappedVersionID {
			page = nil
		}
		switch parts[2] {
		case "page-position":
			key := r.Header.Get("Aquarium-Principal-Ref") + ":" + version + ":" + r.URL.Query().Get("page")
			if s.scroll == nil {
				s.scroll = make(map[string]fixtureRecord)
				s.scrollReplies = make(map[string]fixtureRecord)
			}
			id := r.Header.Get("Idempotency-Key")
			if previous := s.scrollReplies[id]; method == http.MethodPut && previous != nil {
				w.Header().Set("ETag", previous["etag"].(string))
				reply(w, 200, renderEnvelope(r, previous))
				return true
			}
			record := s.scroll[key]
			before := ""
			if record != nil {
				before, _ = record["etag"].(string)
			}
			handled := fixtureCAS(w, r, &record, fixtureRecord{"page_query": "", "page_fragment": "", "position": fixtureRecord{}}, nil)
			if method == http.MethodPut && record != nil && record["etag"] != before && record["exists"] == true {
				s.scroll[key], s.scrollReplies[id] = record, record
				f.counts.ScrollWrites++
			}
			return handled
		case "review":
			return fixtureCAS(w, r, &s.review, fixtureRecord{"state": "unreviewed", "reviewed_at": nil}, id)
		case "reader-preference", "reading-position":
			records := s.positions
			defaults := fixtureRecord{"opened": false, "page_path": nil, "page_query": "", "page_fragment": ""}
			if parts[2] == "reader-preference" {
				records = s.preferences
				defaults = fixtureRecord{"default_page": nil}
			}
			key := r.Header.Get("Aquarium-Principal-Ref") + ":" + version
			record := records[key]
			if method == "PUT" && parts[2] == "reading-position" {
				f.counts.PositionWrites++
			}
			handled := fixtureCAS(w, r, &record, defaults, nil)
			if record != nil {
				records[key] = record
			}
			return handled
		case "render-bootstrap":
			selected := page
			if path := r.URL.Query().Get("page_path"); path != "" {
				if !slices.Contains([]string{"index.html", "second.html", "submitted.html", "card.svg", unmappedFile}, path) {
					consoleFixtureError(w, 404, "NOT_FOUND", "missing_page")
					return true
				}
				selected = path
			}
			reply(w, 200, renderEnvelope(r, fixtureRecord{"version_id": version, "viewer_profile": "html_js_v1", "default_page": page,
				"selected_page": selected, "requested_page": selected, "navigation_path": selected, "renderer_available": version != unmappedVersionID, "private_path": fixturePrivate}))
			return true
		case "annotations":
			if method == "POST" {
				var in struct {
					Body string `json:"body"`
				}
				if json.NewDecoder(r.Body).Decode(&in) != nil {
					consoleFixtureError(w, 400, "INVALID_REQUEST", "json")
					return true
				}
				id := "10000000-0000-0000-0000-000000000010"
				row := fixtureNote(id, in.Body, 1)
				s.notes[id] = row
				f.counts.NoteWrites++
				key := r.Header.Get("Idempotency-Key")
				s.outcomes[key] = fixtureRecord{"operation_id": key, "state": "completed", "original_status": 201, "result_metadata": row}
				if s.loseNote {
					s.loseNote = false
					consoleFixtureError(w, 503, "UNAVAILABLE", "fixture")
					return true
				}
				reply(w, 201, renderEnvelope(r, row))
				return true
			}
			if s.failNotes {
				s.failNotes = false
				consoleFixtureError(w, 503, "UNAVAILABLE", "fixture")
				return true
			}
			var items []fixtureRecord
			for _, id := range []string{fixtureNoteID, protectedNoteID, "10000000-0000-0000-0000-000000000010"} {
				if note := s.notes[id]; note != nil && version == VersionID {
					items = append(items, note)
				}
			}
			reply(w, 200, renderEnvelope(r, fixtureList(items...)))
			return true
		case "references", "backlinks":
			data := fixtureList()
			endpoint := fixtureRecord{"document_id": DocumentID, "version_id": VersionID, "page_path": "index.html", "region_id": nil}
			if parts[2] == "references" {
				data["materialization"] = fixtureRecord{"state": "ready"}
				data["items"] = []fixtureRecord{fixtureReference()}
			} else {
				data["scope"] = fixtureRecord{"version_id": version}
				if version == VersionID {
					data["items"] = []fixtureRecord{{"edge_id": "10000000-0000-0000-0000-000000000011",
						"reference_id": "fixture-reference", "from": endpoint, "target": endpoint, "label": "Fixture backlink", "reader_url": fixturePrivate}}
				}
			}
			data["counts"] = fixtureRecord{"edge_count": "1", "referenced_document_count": "1", "referring_document_count": "1"}
			reply(w, 200, renderEnvelope(r, data))
			return true
		}
	}
	if len(parts) == 4 && parts[0] == "versions" && parts[2] == "references" && parts[3] == "resolve" {
		reply(w, 200, renderEnvelope(r, fixtureReference()))
		return true
	}
	if len(parts) == 4 && parts[0] == "versions" && parts[2] == "review" && parts[3] == "history" {
		reply(w, 200, renderEnvelope(r, fixtureList()))
		return true
	}
	if len(parts) == 3 && parts[0] == "documents" && parts[1] == DocumentID && parts[2] == "revisit" {
		return fixtureCAS(w, r, &s.revisit, fixtureRecord{"flag": false}, fixtureRecord{"document_id": DocumentID})
	}
	if len(parts) >= 1 && parts[0] == "drafts" {
		if len(parts) == 1 && method == http.MethodGet {
			reply(w, 200, renderEnvelope(r, fixtureList(s.drafts[DraftID], s.drafts[DraftRejectID])))
			return true
		}
		draftID := ""
		if len(parts) >= 2 {
			draftID = parts[1]
		}
		draft := s.drafts[draftID]
		if draft == nil {
			return false
		}
		if len(parts) == 2 && method == http.MethodGet {
			w.Header().Set("ETag", draft["etag"].(string))
			reply(w, 200, renderEnvelope(r, draft))
			return true
		}
		if len(parts) == 2 && method == http.MethodPatch {
			if r.Header.Get("If-Match") != draft["etag"] {
				consoleFixtureError(w, 412, "PRECONDITION_FAILED", "cas")
				return true
			}
			var in struct {
				Title           *string `json:"title"`
				DefaultPage     *string `json:"default_page"`
				UploadID        *string `json:"upload_id"`
				DocumentPurpose *string `json:"document_purpose"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				consoleFixtureError(w, 400, "INVALID_REQUEST", "json")
				return true
			}
			if in.Title != nil {
				draft["title"] = *in.Title
			}
			if in.DefaultPage != nil {
				draft["default_page"] = *in.DefaultPage
			}
			if in.DocumentPurpose != nil {
				draft["document_purpose"] = *in.DocumentPurpose
			}
			if in.UploadID != nil && *in.UploadID != "" {
				if u := f.panel.uploads[*in.UploadID]; u == nil || u.state != "sealed" {
					consoleFixtureError(w, 409, "UPLOAD_NOT_SEALED", "upload")
					return true
				}
			}
			rev := draft["revision"].(int) + 1
			draft["revision"] = rev
			if draftID == DraftRejectID {
				draft["etag"] = fmt.Sprintf(`"draft-rej-%d"`, rev)
			} else {
				draft["etag"] = fmt.Sprintf(`"draft-%d"`, rev)
			}
			draft["updated_at"] = "2026-12-20T00:00:02Z"
			w.Header().Set("ETag", draft["etag"].(string))
			reply(w, 200, renderEnvelope(r, draft))
			return true
		}
		if len(parts) == 3 {
			switch parts[2] {
			case "files":
				reply(w, 200, renderEnvelope(r, fixtureList(nativeFixtureFile("index.html", fixtureDownload), nativeFixtureFile("card.svg", fixtureDownload))))
				return true
			case "history":
				reply(w, 200, renderEnvelope(r, fixtureList(fixtureRecord{
					"draft_id": draftID, "revision": draft["revision"], "state": draft["state"], "created_at": fixtureTime,
					"candidate_origin": "local_authoring", "title": draft["title"], "default_page": "index.html",
				})))
				return true
			case "file":
				if r.URL.Query().Get("path") != "index.html" {
					w.WriteHeader(http.StatusNotFound)
					return true
				}
				w.Header().Set("ETag", nativeFixtureFile("index.html", fixtureDownload)["etag"].(string))
				http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(fixtureDownload))
				return true
			case "publish", "reject":
				if method != http.MethodPost {
					return false
				}
				if r.Header.Get("If-Match") != draft["etag"] {
					consoleFixtureError(w, 412, "PRECONDITION_FAILED", "cas")
					return true
				}
				if draft["state"] != "ready" {
					consoleFixtureError(w, 409, "OPERATION_CONFLICT", "draft_not_ready")
					return true
				}
				rev := draft["revision"].(int) + 1
				draft["revision"] = rev
				if draftID == DraftRejectID {
					draft["etag"] = fmt.Sprintf(`"draft-rej-%d"`, rev)
				} else {
					draft["etag"] = fmt.Sprintf(`"draft-%d"`, rev)
				}
				draft["updated_at"] = "2026-12-20T00:00:01Z"
				if parts[2] == "publish" {
					draft["state"] = "published"
					draft["published_version_id"] = VersionID
				} else {
					draft["state"] = "rejected"
				}
				w.Header().Set("ETag", draft["etag"].(string))
				reply(w, 200, renderEnvelope(r, draft))
				return true
			}
		}
	}
	if len(parts) >= 2 && parts[0] == "annotations" {
		id := parts[1]
		row := s.notes[id]
		if row == nil {
			return false
		}
		if len(parts) == 3 && parts[2] == "history" {
			reply(w, 200, renderEnvelope(r, fixtureList(s.noteHistory[id]...)))
			return true
		}
		if len(parts) != 2 {
			return false
		}
		if method == "PATCH" {
			if r.Header.Get("If-Match") != row["etag"] {
				consoleFixtureError(w, 412, "PRECONDITION_FAILED", "cas")
				return true
			}
			var in struct {
				Body string `json:"body"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil {
				consoleFixtureError(w, 400, "INVALID_REQUEST", "json")
				return true
			}
			s.noteHistory[id] = append(s.noteHistory[id], row)
			row = fixtureNote(id, in.Body, row["revision"].(int)+1)
			row["action"] = "edit"
			s.notes[id] = row
			f.counts.NoteWrites++
		}
		w.Header().Set("ETag", row["etag"].(string))
		reply(w, 200, renderEnvelope(r, row))
		return true
	}
	if len(parts) == 1 && parts[0] == "jobs" {
		if s.failJobs {
			s.failJobs = false
			consoleFixtureError(w, 503, "UNAVAILABLE", "fixture")
			return true
		}
		if strings.HasPrefix(r.URL.Query().Get("context_ref"), "aq:haeryong:draft:") {
			reply(w, 200, renderEnvelope(r, fixtureList(s.jobs[jobOK])))
			return true
		}
		reply(w, 200, renderEnvelope(r, fixtureList(s.jobs[jobOK], s.jobs[jobAccepted], s.jobs[jobFailure])))
		return true
	}
	if len(parts) >= 2 && parts[0] == "jobs" && s.jobs[parts[1]] != nil {
		job := s.jobs[parts[1]]
		if len(parts) == 3 && parts[2] == "cancel" && method == "POST" {
			job["cancel_requested"] = true
			if parts[1] != jobOK {
				key := r.Header.Get("Idempotency-Key")
				if parts[1] == jobAccepted {
					job["state"] = "cancelling"
				}
				s.cancelKeys[parts[1]] = key
				s.outcomes[key] = fixtureRecord{"operation_id": key, "state": "accepted", "operation_url": fixturePrivate}
				reply(w, 202, renderEnvelope(r, s.outcomes[key]))
				return true
			}
			job["state"] = "cancelled"
		}
		reply(w, 200, renderEnvelope(r, job))
		return true
	}
	if len(parts) == 2 && parts[0] == "operations" && s.outcomes[parts[1]] != nil {
		if s.hideOutcome && s.outcomes[parts[1]]["original_status"] == 201 {
			consoleFixtureError(w, 503, "UNAVAILABLE", "fixture")
			return true
		}
		reply(w, 200, renderEnvelope(r, s.outcomes[parts[1]]))
		return true
	}
	return false
}

func fixtureReference() fixtureRecord {
	return fixtureRecord{"id": "fixture-reference", "edge_id": "10000000-0000-0000-0000-000000000011", "resolution": "resolved",
		"from": fixtureRecord{"page_path": "index.html", "region_id": nil}, "reason": nil, "label": "Fixture reference",
		"target":     fixtureRecord{"document_id": DocumentID, "version_id": VersionID, "page_path": "index.html", "region_id": "sec-1", "page_fragment": "heading", "page_query": "token=hidden"},
		"reader_url": fixturePrivate}
}

func (f *Fixture) consoleSearch(w http.ResponseWriter, r *http.Request) bool {
	if !strings.Contains(r.URL.Query().Get("q"), "fixture") {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initConsole()
	cursor := r.URL.Query().Get("cursor")
	if cursor != "" && !f.console.failedSearch {
		f.console.failedSearch = true
		consoleFixtureError(w, 400, "INVALID_REQUEST", "cursor_mismatch")
		return true
	}
	data := fixtureList(fixtureRecord{"project_id": projectID, "document_id": DocumentID, "version_id": VersionID, "kind": "page",
		"title": "Fixture <b>Library</b>", "page_path": "index.html", "snippet": "<em>fixture search</em>"},
		fixtureRecord{"project_id": projectID, "document_id": DocumentID, "version_id": VersionID, "kind": "page", "title": `(/oddroot/PRIVATE_K2_PATH)`, "snippet": `"/private/var/PRIVATE_K2_PATH"`},
		fixtureRecord{"project_id": projectID, "document_id": DocumentID, "version_id": VersionID, "kind": "page",
			"title": `C:\dir\PRIVATE_K2_PATH`, "snippet": "[%252Funlisted%252FPRIVATE_K2_PATH]"},
		fixtureRecord{"project_id": projectID, "document_id": DocumentID, "version_id": VersionID, "kind": "page", "title": fixturePrivate, "snippet": fixturePrivate})
	if !f.console.failedSearch {
		data["next_cursor"] = "fixture-cursor"
	}
	data["total_matches"] = "4"
	data["query"] = fixtureRecord{"text": r.URL.Query().Get("q")}
	data["index"] = fixtureRecord{"state": "complete", "discovery_complete": true}
	reply(w, 200, renderEnvelope(r, data))
	return true
}
