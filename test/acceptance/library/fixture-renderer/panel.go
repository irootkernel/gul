package fixturerenderer

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const fixtureDownload = "<p>fixture file</p>"
const purgeFixtureJob = "10000000-0000-0000-0000-000000000016"
const importFixtureJob = "10000000-0000-0000-0000-000000000017"

type libraryPanelState struct {
	lifecycle      string
	revision       int
	configRevision int
	retention      fixtureRecord
	plans          map[string]fixtureRecord
	uploads        map[string]*fixtureUpload
	importDelay    time.Duration
	importReadyAt  time.Time
}

func (f *Fixture) DelayNativeImport(delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.panel.importDelay = delay
}

type fixtureUpload struct {
	owner, state string
	generation   int
	bytes        int64
	target       fixtureRecord
}

func (s *libraryPanelState) document() (string, int) {
	if s.revision == 0 {
		return "active", 1
	}
	return s.lifecycle, s.revision
}

func nativeFixtureFile(name, content string) fixtureRecord {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	return fixtureRecord{"path": name, "kind": "file", "byte_size": strconv.Itoa(len(content)), "bytes_sha256": digest,
		"preview": "download", "file_url": "/api/v1/versions/" + VersionID + "/file?path=" + name, "etag": `"sha256-` + digest + `"`}
}

func (f *Fixture) panelControl(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	method := r.Method
	prefix := "/api/v1/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	s := &f.panel
	f.initConsole()
	if s.plans == nil {
		s.plans = make(map[string]fixtureRecord)
		s.uploads = make(map[string]*fixtureUpload)
		s.configRevision = 1
		s.retention = fixtureRecord{"trash": "indefinite", "backups": "indefinite", "completed_job_detail": "indefinite", "diagnostic_data": "indefinite", "auto_purge_enabled": false}
	}
	send := func(status int, data any) bool { reply(w, status, renderEnvelope(r, data)); return true }
	reject := func(status int, code, reason string) bool { consoleFixtureError(w, status, code, reason); return true }
	read := func() fixtureRecord {
		input := fixtureRecord{}
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if dec.Decode(&input) != nil {
			return nil
		}
		return input
	}
	complete := func(id string, data fixtureRecord) {
		f.console.outcomes[id] = fixtureRecord{"operation_id": id, "state": "completed", "original_status": 200, "result_metadata": data, "result_ref": nil, "job_id": nil}
	}
	step := r.Header.Get("Aquarium-Auth-Strength") == "step-up" && r.Header.Get("Aquarium-Step-Up-At") != ""
	key := r.Header.Get("Idempotency-Key")
	switch {
	case path == prefix+"trash" && method == "GET":
		items := []fixtureRecord{}
		if lifecycle, revision := s.document(); lifecycle == "trash" {
			items = append(items, fixtureRecord{"document_id": DocumentID, "project_id": projectID, "latest_version_id": VersionID,
				"title": "Fixture <b>Library</b>", "revision": revision, "lifecycle": "trash", "previous_lifecycle": "active", "trashed_at": fixtureTime, "purge_eligible_at": nil})
		}
		return send(200, fixtureRecord{"items": items, "next_cursor": nil})
	case path == prefix+"documents/"+DocumentID+"/lifecycle-plans" && method == "POST":
		input := read()
		lifecycle, revision := s.document()
		operation, _ := input["operation"].(string)
		target := "trash"
		if operation == "purge" {
			target = "purged"
		}
		if !step || (operation != "trash" && operation != "purge") || fmt.Sprint(input["expected_revision"]) != strconv.Itoa(revision) ||
			(operation == "purge") != (lifecycle == "trash") {
			return reject(409, "STALE_PLAN", "plan")
		}
		id := uuid.NewString()
		item := fixtureRecord{"kind": "version", "id": VersionID, "version_id": VersionID, "revision": 0, "page_path": nil, "region_id": nil, "source_document_id": nil, "resolution": nil}
		row := fixtureRecord{"plan_id": id, "document_id": DocumentID, "operation": operation, "state": "open", "from_lifecycle": lifecycle, "to_lifecycle": target,
			"expected_revision": revision, "config_revision": s.configRevision, "expires_at": time.Now().Add(time.Minute * 5).UTC().Format(time.RFC3339Nano),
			"impact": json.RawMessage(`{"10":9007199254740993,"2":0}`), "items": []fixtureRecord{item}, "next_cursor": "fixture-page-2", "result": nil}
		s.plans[id] = row
		return send(201, row)
	case len(parts) == 2 && parts[0] == "lifecycle-plans" && method == "GET":
		if plan := s.plans[parts[1]]; plan != nil && r.URL.Query().Get("cursor") == "fixture-page-2" {
			next := fixtureRecord{}
			for k, v := range plan {
				next[k] = v
			}
			item := fixtureRecord{"kind": "annotation_history", "id": fixtureNoteID + "/1", "version_id": VersionID, "revision": 1, "page_path": nil, "region_id": nil, "source_document_id": nil, "resolution": nil}
			next["items"], next["next_cursor"] = []fixtureRecord{item}, nil
			return send(200, next)
		}
		return reject(404, "NOT_FOUND", "plan")
	case len(parts) == 3 && parts[0] == "lifecycle-plans" && parts[2] == "commit" && method == "POST":
		id := parts[1]
		input := read()
		plan := s.plans[id]
		_, revision := s.document()
		if !step || key != "" || plan == nil || input["confirmed"] != true || input["plan_id"] != id ||
			fmt.Sprint(input["expected_revision"]) != strconv.Itoa(revision) || plan["state"] != "open" {
			return reject(409, "STALE_PLAN", "plan")
		}
		f.counts.PanelWrites++
		s.lifecycle, s.revision = plan["to_lifecycle"].(string), revision+1
		plan["state"] = "committed"
		data := fixtureRecord{"plan_id": id, "operation_id": id, "document_id": DocumentID, "lifecycle": s.lifecycle,
			"previous_lifecycle": "active", "trashed_at": fixtureTime, "revision": s.revision, "changed": true}
		if s.lifecycle == "purged" {
			data["job_id"] = purgeFixtureJob
			f.console.jobs[purgeFixtureJob] = fixtureRecord{"job_id": purgeFixtureJob, "state": "completed", "kind": "lifecycle",
				"scope": fixtureRecord{"purge_plan_id": id}, "cancel_requested": false,
				"result": fixtureRecord{"purge_plan_id": id, "stage": "complete", "remaining": 0, "metadata_removed": true}}
		}
		complete(id, data)
		return send(200, data)
	case len(parts) == 2 && parts[0] == "annotations" && method == "DELETE":
		body, _ := io.ReadAll(r.Body)
		row := f.console.notes[parts[1]]
		if !step || key == "" || len(body) != 0 {
			return reject(400, "INVALID_REQUEST", "body")
		}
		if row == nil || row["deleted_at"] != nil || row["context_ref"] != nil || row["etag"] != r.Header.Get("If-Match") {
			return reject(412, "PRECONDITION_FAILED", "cas")
		}
		result := fixtureRecord{}
		for k, v := range row {
			result[k] = v
		}
		result["body"], result["deleted_at"], result["action"], result["operation_id"] = nil, fixtureTime, "delete", key
		result["revision"], result["etag"] = row["revision"].(int)+1, `"note-deleted"`
		delete(f.console.notes, parts[1])
		w.Header().Set("ETag", `"note-deleted"`)
		f.counts.PanelWrites++
		complete(key, result)
		return send(200, result)
	case path == prefix+"configuration" && method == "GET":
		f.counts.ConfigurationCalls++
		return send(200, fixtureRecord{"config_revision": s.configRevision, "configuration": fixtureRecord{"retention": s.retention, "private": fixturePrivate}})
	case path == prefix+"configuration/plans" && method == "POST":
		f.counts.ConfigurationCalls++
		input := read()
		if !step || key == "" || fmt.Sprint(input["expected_config_revision"]) != strconv.Itoa(s.configRevision) {
			return reject(409, "STALE_PLAN", "config")
		}
		id := uuid.NewString()
		plan := fixtureRecord{"plan_id": id, "base_config_revision": s.configRevision, "scope": input["scope"], "normalized_changes": input["changes"],
			"impact":     fixtureRecord{"requires_confirmation": true, "retention": fixtureRecord{"duration_reduced": true}},
			"expires_at": time.Now().Add(5 * time.Minute).UTC().Format(time.RFC3339Nano)}
		s.plans[id] = plan
		return send(200, plan)
	case len(parts) == 4 && parts[0] == "configuration" && parts[1] == "plans" && parts[3] == "commit" && method == "POST":
		f.counts.ConfigurationCalls++
		plan := s.plans[parts[2]]
		input := read()
		if !step || key != "" || plan == nil || input["confirmed"] != true ||
			fmt.Sprint(input["expected_config_revision"]) != strconv.Itoa(s.configRevision) {
			return reject(409, "STALE_PLAN", "config")
		}
		s.retention = fixtureRecord(plan["normalized_changes"].(map[string]any)["retention"].(map[string]any))
		s.configRevision++
		data := fixtureRecord{"plan_id": parts[2], "config_revision": s.configRevision, "impact": plan["impact"]}
		complete(parts[2], data)
		return send(200, data)
	case len(parts) == 2 && parts[0] == "jobs" && parts[1] == purgeFixtureJob && method == "GET":
		return send(200, f.console.jobs[purgeFixtureJob])
	case path == prefix+"jobs/"+importFixtureJob && method == "GET" && !s.importReadyAt.IsZero():
		f.counts.NativeImportJobReads++
		state := "running"
		if !time.Now().Before(s.importReadyAt) {
			state = "completed"
		}
		return send(200, fixtureRecord{"job_id": importFixtureJob, "kind": "import", "state": state, "cancel_requested": false})
	case path == prefix+"uploads" && method == "POST":
		f.counts.NativeUploadCalls++
		in := read()
		target, _ := in["target"].(map[string]any)
		if key == "" || in["selection_name"] != nil || in["input_mode"] != "directory" || target["project_id"] != projectID {
			return reject(400, "INVALID_REQUEST", "upload")
		}
		id := uuid.NewString()
		u := &fixtureUpload{owner: r.Header.Get("Aquarium-Principal-Ref"), state: "open", generation: 1, target: target}
		s.uploads[id] = u
		return send(201, fixtureRecord{"upload_id": id, "state": u.state, "checkpoint": u.checkpoint()})
	case len(parts) >= 2 && parts[0] == "uploads":
		f.counts.NativeUploadCalls++
		id := parts[1]
		u := s.uploads[id]
		if u == nil || u.owner != r.Header.Get("Aquarium-Principal-Ref") {
			return reject(404, "NOT_FOUND", "upload")
		}
		if len(parts) == 2 && method == "GET" {
			return send(200, u.detail(id))
		}
		if len(parts) != 3 {
			return reject(400, "INVALID_REQUEST", "upload")
		}
		switch parts[2] {
		case "entries":
			offset, err := strconv.ParseInt(r.Header.Get("Haeryong-Upload-Offset"), 10, 64)
			raw, readErr := io.ReadAll(io.LimitReader(r.Body, 1<<21))
			if method != "PUT" || err != nil || readErr != nil || r.URL.Query().Get("kind") != "file" || r.Header.Get("Haeryong-Upload-Chunk-SHA256") != fmt.Sprintf("%x", sha256.Sum256(raw)) {
				return reject(400, "INVALID_REQUEST", "chunk")
			}
			u.bytes += int64(len(raw))
			u.generation++
			return send(200, fixtureRecord{"accepted_offset": strconv.FormatInt(offset+int64(len(raw)), 10), "checkpoint": u.checkpoint()})
		case "complete":
			change, _ := read()["checkpoint"].(map[string]any)
			if key == "" || fmt.Sprint(change["generation"]) != strconv.Itoa(u.generation+1) ||
				change["accepted_bytes"] != strconv.FormatInt(u.bytes, 10) || change["complete_input"] != true {
				return reject(400, "INVALID_REQUEST", "checkpoint")
			}
			time.Sleep(s.importDelay)
			u.state = "sealed"
			u.generation++
			return send(200, fixtureRecord{"upload_id": id})
		case "abandon":
			f.counts.NativeAbandons++
			u.state = "abandoned"
			return send(200, fixtureRecord{"upload_id": id, "state": u.state})
		}
		return reject(400, "INVALID_REQUEST", "upload")
	case path == prefix+"imports" && method == "POST":
		f.counts.NativeUploadCalls++
		in := read()
		id, _ := in["upload_id"].(string)
		if u := s.uploads[id]; key == "" || u == nil || u.state != "sealed" || in["project_id"] != projectID {
			return reject(400, "INVALID_REQUEST", "upload")
		}
		if s.importDelay > 0 {
			s.importReadyAt = time.Now().Add(s.importDelay)
			return send(202, fixtureRecord{"operation_id": key, "job_id": importFixtureJob, "context_refs": []any{}})
		}
		return send(200, fixtureRecord{"document_id": DocumentID, "version_id": VersionID, "context_refs": []any{}})
	}
	return false
}

func (u *fixtureUpload) checkpoint() fixtureRecord {
	return fixtureRecord{"generation": u.generation, "inventory_sha256": strings.Repeat("a", 64),
		"accepted_bytes": strconv.FormatInt(u.bytes, 10), "complete_input": u.state == "sealed"}
}

func (u *fixtureUpload) detail(id string) fixtureRecord {
	return fixtureRecord{"upload_id": id, "state": u.state, "target": u.target, "purpose": "result", "input_mode": "directory", "selection_name": nil,
		"originating_principal_id": DocumentID, "originating_device_id": nil, "created_at": fixtureTime, "updated_at": fixtureTime,
		"byte_size": strconv.FormatInt(u.bytes, 10), "staging_bytes": strconv.FormatInt(u.bytes, 10), "reusable": false, "unavailable_reason": nil,
		"pin_summary": fixtureRecord{"staging": 0, "adopted": 0, "active_work": 0, "recovery": 0}, "pins_url": "/fixture", "detail_url": "/fixture", "ranges_url": "/fixture", "entries_url": "/fixture",
		"checkpoint": u.checkpoint(), "error": nil, "seal_job_id": nil, "seal_operation_id": nil, "sealed_content_set_id": nil,
		"sealed_object_ref": nil, "revision": u.generation, "etag": `"upload-fixture"`}
}
