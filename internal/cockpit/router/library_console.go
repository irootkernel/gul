package router

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

type consoleRow struct {
	id, method, path, query, fields string
	cas                             bool
}

// This table is Gul's D16 ceiling. The verified manifest can only narrow it.
var consoleRows = []consoleRow{
	{id: "library-capabilities", method: "GET", path: "capabilities"},
	{id: "library-status", method: "GET", path: "status"},
	{id: "library-projects", method: "GET", path: "projects", query: "cursor"},
	{id: "library-documents", method: "GET", path: "documents", query: "project_id lifecycle review revisit cursor document_purpose context_ref"},
	{id: "library-document", method: "GET", path: "documents/{id}"},
	{id: "library-versions", method: "GET", path: "documents/{id}/versions", query: "cursor"},
	{id: "library-version", method: "GET", path: "versions/{id}"},
	{id: "library-files", method: "GET", path: "versions/{id}/files", query: "cursor"},
	{id: "library-search", method: "GET", path: "search", query: "q project_id lifecycle versions kind cursor limit document_purpose"},
	{id: "get-versions-id-render-bootstrap", method: "GET", path: "versions/{id}/render-bootstrap", query: "page_path"},
	{id: "get-versions-id-metadata", method: "GET", path: "versions/{id}/metadata", query: "kind"},
	{id: "get-versions-id-references", method: "GET", path: "versions/{id}/references", query: "cursor limit"},
	{id: "get-versions-id-references-resolve", method: "GET", path: "versions/{id}/references/resolve", query: "reference_id page_path region_id"},
	{id: "get-versions-id-backlinks", method: "GET", path: "versions/{id}/backlinks", query: "cursor limit page_path region_id"},
	{id: "library-review", method: "GET", path: "versions/{id}/review"},
	{id: "get-versions-id-review-history", method: "GET", path: "versions/{id}/review/history", query: "cursor"},
	{id: "put-versions-id-review", method: "PUT", path: "versions/{id}/review", fields: "action state", cas: true},
	{id: "library-revisit", method: "GET", path: "documents/{id}/revisit"},
	{id: "put-documents-id-revisit", method: "PUT", path: "documents/{id}/revisit", fields: "flag", cas: true},
	{id: "library-annotations", method: "GET", path: "versions/{id}/annotations", query: "cursor"},
	{id: "get-annotations-id", method: "GET", path: "annotations/{id}"},
	{id: "get-annotations-id-history", method: "GET", path: "annotations/{id}/history", query: "cursor"},
	{id: "post-versions-id-annotations", method: "POST", path: "versions/{id}/annotations", fields: "page_path region_id page_query page_fragment selected_text context context_ref body body_ref"},
	{id: "patch-annotations-id", method: "PATCH", path: "annotations/{id}", fields: "action selected_text context context_ref body body_ref", cas: true},
	{id: "get-versions-id-reader-preference", method: "GET", path: "versions/{id}/reader-preference"},
	{id: "put-versions-id-reader-preference", method: "PUT", path: "versions/{id}/reader-preference", fields: "default_page", cas: true},
	{id: "get-versions-id-reading-position", method: "GET", path: "versions/{id}/reading-position"},
	{id: "put-versions-id-reading-position", method: "PUT", path: "versions/{id}/reading-position", fields: "page_path page_query page_fragment opened", cas: true},
	{id: "get-versions-id-page-position", method: "GET", path: "versions/{id}/page-position", query: "page"},
	{id: "get-drafts", method: "GET", path: "drafts", query: "project_id cursor scan_job_id"},
	{id: "get-drafts-id", method: "GET", path: "drafts/{id}"},
	{id: "patch-drafts-id", method: "PATCH", path: "drafts/{id}", fields: "title default_page upload_id document_purpose", cas: true},
	{id: "get-drafts-id-files", method: "GET", path: "drafts/{id}/files", query: "revision cursor"},
	{id: "get-drafts-id-history", method: "GET", path: "drafts/{id}/history", query: "cursor"},
	{id: "post-drafts-id-publish", method: "POST", path: "drafts/{id}/publish", cas: true},
	{id: "post-drafts-id-reject", method: "POST", path: "drafts/{id}/reject", cas: true},
	{id: "get-jobs", method: "GET", path: "jobs", query: "context_ref"},
	{id: "get-jobs-id", method: "GET", path: "jobs/{id}"},
	{id: "post-jobs-id-cancel", method: "POST", path: "jobs/{id}/cancel"},
	{id: "operation-outcome", method: "GET", path: "operations/{operation_id}"},
}

type ConsoleRequest struct {
	Workspace string            `json:"workspace"`
	Method    string            `json:"method"`
	Path      string            `json:"path"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      json.RawMessage   `json:"body,omitempty"`
	Passive   bool              `json:"passive"`
	Search    *ConsoleSearch    `json:"search,omitempty"`
}

type ConsoleSearch struct {
	Query   string            `json:"q"`
	Filters map[string]string `json:"filters"`
	Cursor  *string           `json:"cursor"`
}

type SaveReadingPosition struct {
	Workspace   string `json:"workspace"`
	Version     string `json:"version_id"`
	Page        string `json:"page_path"`
	Query       string `json:"page_query"`
	Fragment    string `json:"page_fragment"`
	Key         string `json:"key"`
	IfMatch     string `json:"if_match,omitempty"`
	IfNoneMatch string `json:"if_none_match,omitempty"`
}

type ConsoleCall struct {
	row   consoleRow
	input Input
}

func ConsoleSave(input SaveReadingPosition, ingress Ingress) (ConsoleCall, *Failure) {
	headers := map[string]string{"Idempotency-Key": input.Key, "Content-Type": "application/json"}
	if input.IfMatch != "" {
		headers["If-Match"] = input.IfMatch
	}
	if input.IfNoneMatch != "" {
		headers["If-None-Match"] = input.IfNoneMatch
	}
	body, _ := json.Marshal(map[string]any{"page_path": input.Page, "page_query": input.Query, "page_fragment": input.Fragment, "opened": true})
	return parseConsole(ConsoleRequest{Workspace: input.Workspace, Method: "PUT", Path: "/api/v1/versions/" + input.Version + "/reading-position", Headers: headers, Body: body}, ingress, true)
}

func ParseConsole(input ConsoleRequest, ingress Ingress) (ConsoleCall, *Failure) {
	return parseConsole(input, ingress, false)
}

func (call ConsoleCall) Read() bool        { return call.row.method == "GET" }
func (call ConsoleCall) Workspace() string { return call.input.Workspace }

func parseConsole(in ConsoleRequest, ingress Ingress, save bool) (ConsoleCall, *Failure) {
	if in.Workspace != "" && !contracts.LibraryID(in.Workspace) || len(in.Path) > 8192 || !utf8.ValidString(in.Path) {
		return ConsoleCall{}, invalid()
	}
	path, rawQuery, hasQuery := strings.Cut(in.Path, "?")
	if !strings.HasPrefix(path, "/api/v1/") || strings.ContainsAny(path, "%\\#") || strings.ContainsRune(rawQuery, '#') {
		return ConsoleCall{}, invalid()
	}
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	var row consoleRow
	var params map[string]string
	for _, candidate := range consoleRows {
		if in.Method != candidate.method {
			continue
		}
		expected := strings.Split(candidate.path, "/")
		if len(expected) != len(parts) {
			continue
		}
		values := map[string]string{}
		match := true
		for i, piece := range expected {
			switch piece {
			case "{id}", "{operation_id}":
				match = match && contracts.ConsoleUUID(parts[i])
				values[piece[1:len(piece)-1]] = parts[i]
			default:
				match = match && parts[i] == piece
			}
		}
		if match {
			row, params = candidate, values
			break
		}
	}
	if row.id == "" || (row.id == "put-versions-id-reading-position") != save ||
		ingress == DesktopLibrary && row.id != "get-versions-id-reading-position" && !save ||
		row.id == "patch-drafts-id" && ingress == Remote {
		return ConsoleCall{}, denied()
	}
	if row.method != "GET" && in.Passive {
		return ConsoleCall{}, denied()
	}
	query := make(map[string]string)
	if row.id == "library-search" {
		if in.Search == nil || hasQuery {
			return ConsoleCall{}, invalid()
		}
		for name, value := range in.Search.Filters {
			if name == "q" || name == "cursor" {
				return ConsoleCall{}, invalid()
			}
			query[name] = value
		}
		query["q"] = in.Search.Query
		if in.Search.Cursor != nil {
			query["cursor"] = *in.Search.Cursor
		}
	} else {
		if in.Search != nil {
			return ConsoleCall{}, invalid()
		}
		values, err := url.ParseQuery(rawQuery)
		if err != nil || hasQuery && rawQuery == "" {
			return ConsoleCall{}, invalid()
		}
		for name, value := range values {
			if len(value) != 1 {
				return ConsoleCall{}, invalid()
			}
			query[name] = value[0]
		}
	}
	if !validConsoleQuery(row, query) {
		return ConsoleCall{}, invalid()
	}
	headers, ok := requestHeaders(Arguments{Headers: in.Headers}, nil)
	if !ok {
		return ConsoleCall{}, invalid()
	}
	key := headers.Get("Idempotency-Key")
	args := Arguments{Params: params, Query: query, Body: in.Body}
	if row.method == "GET" {
		if len(headers) != 0 || len(in.Body) != 0 {
			return ConsoleCall{}, invalid()
		}
	} else {
		if !keyPattern.MatchString(key) || headers.Get("Content-Type") != "application/json" || !utf8.Valid(in.Body) {
			return ConsoleCall{}, invalid()
		}
		body, err := contracts.RequestObject(in.Body)
		if err != nil || !validConsoleWrite(row, body) {
			return ConsoleCall{}, invalid()
		}
		args.Body, _ = json.Marshal(body)
		headers.Del("Idempotency-Key")
		headers.Del("Content-Type")
		match, none := headers.Get("If-Match"), headers.Get("If-None-Match")
		if row.cas {
			allowNoneMatch := row.method != "PATCH" && row.id != "post-drafts-id-publish" && row.id != "post-drafts-id-reject"
			if len(headers) != 1 || !(contracts.ConsoleETag(match) && none == "" ||
				allowNoneMatch && len(headers.Values("If-Match")) == 0 && none == "*") {
				return ConsoleCall{}, invalid()
			}
		} else if len(headers) != 0 {
			return ConsoleCall{}, invalid()
		}
	}
	return ConsoleCall{row, Input{Request: Request{Tool: domain.ToolHaeryong, Operation: row.id, Workspace: in.Workspace, Arguments: args, Key: key}, Header: headers}}, nil
}

func validConsoleQuery(row consoleRow, query map[string]string) bool {
	for key, value := range query {
		if !slices.Contains(strings.Fields(row.query), key) || !utf8.ValidString(value) {
			return false
		}
		switch key {
		case "q":
			if len(value) > 1024 || !validQueryValue(value) {
				return false
			}
		case "cursor":
			if !contracts.ConsoleCursor(value) {
				return false
			}
		case "project_id", "scan_job_id":
			if !contracts.ConsoleUUID(value) {
				return false
			}
		case "revision":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 1 || strconv.FormatInt(n, 10) != value {
				return false
			}
		case "context_ref":
			if !contracts.ValidPublicContextRef(value) {
				return false
			}
		case "page", "page_path":
			if !contracts.ConsolePage(value) {
				return false
			}
		case "reference_id", "region_id":
			if !contracts.ConsoleToken(value, 128) {
				return false
			}
		case "limit":
			n, err := strconv.Atoi(value)
			if err != nil || !decimalDigits(value) || n < 1 || n > 100 {
				return false
			}
		default:
			enums := map[string]string{"lifecycle": "active archived all", "review": "unreviewed reviewing reviewed",
				"revisit": "true false", "versions": "latest all", "kind": "document page region source attachment",
				"document_purpose": "plan result_report decision_request investigation explanation unclassified"}
			if row.id == "get-versions-id-metadata" {
				if value != "supplied" {
					return false
				}
			} else if !slices.Contains(strings.Fields(enums[key]), value) {
				return false
			}
		}
	}
	switch row.id {
	case "get-versions-id-page-position":
		return query["page"] != ""
	case "get-versions-id-metadata":
		return query["kind"] == "supplied"
	case "get-versions-id-references-resolve":
		return query["reference_id"] != ""
	case "library-search":
		return query["q"] != ""
	case "get-drafts-id-files":
		return query["revision"] != ""
	default:
		return true
	}
}

func consoleString(fields map[string]any, key string) string {
	value, _ := fields[key].(string)
	return value
}

func validConsoleWrite(row consoleRow, body map[string]any) bool {
	if row.id == "patch-drafts-id" {
		return validDraftPatch(body)
	}
	fields := strings.Fields(row.fields)
	if len(fields) != len(body) {
		return false
	}
	for _, key := range fields {
		if _, ok := body[key]; !ok {
			return false
		}
	}
	switch row.id {
	case "put-versions-id-review":
		state := map[string]string{"start": "reviewing", "complete": "reviewed", "reopen": "reviewing", "clear": "unreviewed"}
		return state[consoleString(body, "action")] != "" && body["state"] == state[consoleString(body, "action")]
	case "put-documents-id-revisit":
		_, ok := body["flag"].(bool)
		return ok
	case "put-versions-id-reader-preference":
		return body["default_page"] == nil || contracts.ConsolePage(consoleString(body, "default_page"))
	case "put-versions-id-reading-position":
		return body["opened"] == true && validConsoleLocation(body, false)
	case "post-versions-id-annotations", "patch-annotations-id":
		text, ok := body["body"].(string)
		selected, hasSelected := body["selected_text"].(string)
		return ok && contracts.ConsoleText(text) && (body["selected_text"] == nil || hasSelected && contracts.ConsoleText(selected)) &&
			body["context"] == nil && body["context_ref"] == nil && body["body_ref"] == nil &&
			(row.method == "PATCH" && body["action"] == "edit" || row.method == "POST" && validConsoleLocation(body, true))
	default:
		return row.id == "post-jobs-id-cancel" || row.id == "post-drafts-id-publish" || row.id == "post-drafts-id-reject"
	}
}

func validDraftPatch(body map[string]any) bool {
	if len(body) == 0 {
		return false
	}
	for key, val := range body {
		switch key {
		case "title":
			text, ok := val.(string)
			if !ok || strings.TrimSpace(text) == "" || len(text) > 256 || !contracts.ConsoleText(text) {
				return false
			}
		case "default_page":
			if val != nil {
				page, ok := val.(string)
				if !ok || !contracts.ConsolePage(page) {
					return false
				}
			}
		case "upload_id":
			id, ok := val.(string)
			if !ok || !contracts.ConsoleUUID(id) {
				return false
			}
		case "document_purpose":
			purpose, ok := val.(string)
			if !ok || !slices.Contains([]string{"plan", "result_report", "decision_request", "investigation", "explanation"}, purpose) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validConsoleLocation(body map[string]any, nullable bool) bool {
	query, ok := body["page_query"].(string)
	fragment, fragOK := body["page_fragment"].(string)
	if !ok || !fragOK || !contracts.ConsolePageQuery(query) || !contracts.ConsoleFragment(fragment) {
		return false
	}
	if nullable && body["page_path"] == nil {
		return body["region_id"] == nil && query == "" && fragment == ""
	}
	return contracts.ConsolePage(consoleString(body, "page_path")) &&
		(body["region_id"] == nil || contracts.ConsoleToken(consoleString(body, "region_id"), 128))
}

func consoleOnlyOperation(id string) bool {
	for _, row := range consoleRows {
		if row.id == id {
			_, legacy := serviceclient.HaeryongLibraryReadByID(id)
			return !legacy
		}
	}
	return false
}

func (r *Router) consoleTarget(ctx context.Context, access Access, workspace string) (invocation, *Failure) {
	if r == nil || r.resolve == nil || access.Ingress != Local && access.Ingress != Desktop && access.Ingress != Remote && access.Ingress != DesktopLibrary ||
		workspace != "" && !contracts.LibraryID(workspace) {
		return invocation{}, denied()
	}
	remote := access.Ingress == Remote
	target, err := r.resolve(ctx, domain.ToolHaeryong, workspace, remote)
	if err != nil {
		return invocation{}, classify(err)
	}
	reg := target.Registration
	if reg.ID != domain.ToolHaeryong || !reg.Enabled || remote && !reg.Remote || target.Service == nil ||
		target.Workspace.WorkspaceID != workspace || len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, workspace) {
		return invocation{}, denied()
	}
	return invocation{router: r, target: target, access: access, purpose: console}, nil
}

type consoleKey struct{ principal, key string }
type consoleIntent struct {
	ingress                            Ingress
	workspace, op, target, match, none string
	digest                             [32]byte
}
type consoleBinding struct {
	registration         domain.ToolRegistration
	instance, generation string
}
type consoleAttempt struct {
	intent  consoleIntent
	expires time.Time
	ready   chan struct{}
	binding consoleBinding
	parent  string
	sent    bool
	failure *Failure
}

func (r *Router) consoleReserve(key consoleKey, intent consoleIntent) (*consoleAttempt, bool, *Failure) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	previous := r.consoleAttempts[key]
	for name, attempt := range r.consoleAttempts {
		select {
		case <-attempt.ready:
			if !now.Before(attempt.expires) {
				delete(r.consoleAttempts, name)
			}
		default:
		}
	}
	if previous != nil {
		if !now.Before(previous.expires) {
			return nil, false, outcomeUnknown()
		}
		if previous.intent != intent {
			return nil, false, fail(409, "IDEMPOTENCY_CONFLICT", contracts.ActionFixRequest)
		}
		return previous, false, nil
	}
	if len(r.consoleAttempts) >= 2048 {
		return nil, false, fail(429, "BUSY", contracts.ActionRetry)
	}
	if r.consoleAttempts == nil {
		r.consoleAttempts = make(map[consoleKey]*consoleAttempt)
	}
	attempt := &consoleAttempt{intent: intent, expires: now.Add(15 * time.Minute), ready: make(chan struct{})}
	r.consoleAttempts[key] = attempt
	return attempt, true, nil
}

func (r *Router) consoleLookup(key consoleKey) *consoleAttempt {
	r.mu.Lock()
	defer r.mu.Unlock()
	attempt := r.consoleAttempts[key]
	if attempt != nil && !time.Now().Before(attempt.expires) {
		select {
		case <-attempt.ready:
			delete(r.consoleAttempts, key)
		default:
		}
		return nil
	}
	return attempt
}

func outcomeUnknown() *Failure { return fail(409, "OUTCOME_UNKNOWN", contracts.ActionReconcile) }

func (c invocation) consoleBinding() consoleBinding {
	return consoleBinding{c.target.Registration, c.target.Service.InstanceID(), c.target.Service.BindingIdentity()}
}

func (r *Router) Console(ctx context.Context, access Access, call ConsoleCall) (result Result, failure *Failure) {
	identity, failure := access.identity(ctx)
	if failure != nil {
		return Result{}, failure
	}
	row, input := call.row, call.input
	if row.id == "" || access.Ingress == DesktopLibrary && row.id != "get-versions-id-reading-position" && row.id != "put-versions-id-reading-position" ||
		row.id == "patch-drafts-id" && access.Ingress == Remote {
		return Result{}, denied()
	}
	var attempt *consoleAttempt
	first := false
	if !call.Read() {
		key := consoleKey{identity.PrincipalRef, input.Key}
		intent := consoleIntent{access.Ingress, input.Workspace, row.id, input.Arguments.Params["id"], input.Header.Get("If-Match"), input.Header.Get("If-None-Match"), sha256.Sum256(input.Arguments.Body)}
		attempt, first, failure = r.consoleReserve(key, intent)
		if failure != nil {
			return Result{}, failure
		}
		if first {
			defer func() { attempt.failure = failure; close(attempt.ready) }()
		}
	} else if row.id == "operation-outcome" {
		attempt = r.consoleLookup(consoleKey{identity.PrincipalRef, input.Arguments.Params["operation_id"]})
		if attempt == nil || attempt.intent.ingress != access.Ingress || attempt.intent.workspace != input.Workspace {
			return Result{}, outcomeUnknown()
		}
	}
	if attempt != nil && !first {
		select {
		case <-attempt.ready:
		case <-ctx.Done():
			return Result{}, outcomeUnknown()
		}
		if !attempt.sent {
			if row.id == "operation-outcome" {
				return Result{}, outcomeUnknown()
			}
			return Result{}, attempt.failure
		}
	}
	c, failure := r.consoleTarget(ctx, access, input.Workspace)
	if failure != nil {
		return Result{}, failure
	}
	if attempt != nil {
		if first {
			attempt.binding = c.consoleBinding()
		} else if !reflect.DeepEqual(attempt.binding, c.consoleBinding()) {
			return Result{}, outcomeUnknown()
		}
	}
	if row.id == "operation-outcome" {
		outcome, failure := c.readConsoleOutcome(ctx, identity, input.Arguments.Params["operation_id"], attempt)
		if failure != nil {
			return Result{}, failure
		}
		return Result{Status: 200, Data: outcome.PublicData}, nil
	}
	if attempt != nil && !first {
		if attempt.failure != nil && attempt.failure.Status < 500 && row.id != "patch-annotations-id" {
			return Result{}, attempt.failure
		}
		outcome, failure := c.readConsoleOutcome(ctx, identity, input.Key, attempt)
		if failure != nil {
			if noteOutcomeNotFound(row.id, failure) {
				// Keep the original binding, target and key. Only the native
				// absence receipt makes another dispatch eligible.
				retry := *attempt
				return c.consoleDispatch(ctx, identity, row, input, &retry)
			}
			return Result{}, failure
		}
		switch outcome.State {
		case "completed":
			status := outcome.OriginalStatus
			if status == 0 {
				return Result{}, invalidToolResponse()
			}
			if status == http.StatusAccepted {
				status = http.StatusOK // The recovery read returned a terminal job, not an acceptance receipt.
			}
			return Result{Status: status, Data: outcome.Metadata, Header: outcome.Header}, nil
		case "accepted", "pending", "reconciling":
			return Result{Status: 202, Data: outcome.PublicData}, nil
		default:
			return Result{}, outcomeUnknown()
		}
	}
	if first {
		target := input.Arguments.Params["id"]
		switch row.id {
		case "patch-annotations-id":
			note, tag, failure := c.consoleNativeRead(ctx, identity, "get-annotations-id", target)
			if failure != nil {
				return Result{}, failure
			}
			if note["annotation_id"] != target || !contracts.ConsoleNoteEditable(note) ||
				tag == "" || tag != note["etag"] {
				return Result{}, fail(409, "PROTECTED_NOTE", contracts.ActionDenied)
			}
			if tag != input.Header.Get("If-Match") {
				return Result{}, fail(412, "PRECONDITION_FAILED", contracts.ActionRefresh)
			}
		case "post-versions-id-annotations":
			version, _, failure := c.consoleNativeRead(ctx, identity, "library-version", target)
			if failure != nil {
				return Result{}, failure
			}
			attempt.parent = consoleString(version, "document_id")
			if version["version_id"] != target || !contracts.ConsoleUUID(attempt.parent) {
				return Result{}, invalidToolResponse()
			}
		}
	}
	return c.consoleDispatch(ctx, identity, row, input, attempt)
}

func consoleRowByID(id string) consoleRow {
	for _, row := range consoleRows {
		if row.id == id {
			return row
		}
	}
	return consoleRow{}
}

func (c invocation) consoleWire(ctx context.Context, identity Identity, row consoleRow, input Input) (contracts.Operation, serviceclient.Request, *Failure) {
	op, ok := c.target.Service.Operation(row.id)
	if !ok || op.Method != row.method || op.Path != "/api/v1/"+row.path || op.Cost != "" || op.Blocking || op.PrincipalBound ||
		op.Confirm != nil || op.Requires != "" && !c.target.Service.HasCapability(op.Requires) || len(op.Effects) != 0 ||
		op.Remote == nil || (!*op.Remote && !(row.id == "patch-drafts-id" && (c.access.Ingress == Desktop || c.access.Ingress == Local))) ||
		(op.Method == "GET" && op.Class != "read") || (op.Method != "GET" && op.Class != "action") ||
		op.Response != "json" && row.id != "get-versions-id-metadata" {
		return op, serviceclient.Request{}, denied()
	}
	policy := Policy{RemoteClass: op.Class, QueryFields: strings.Fields(row.query), BodyFields: strings.Fields(row.fields)}
	if failure := c.authorize(op, identity, false); failure != nil {
		return op, serviceclient.Request{}, failure
	}
	if _, failure := keyFor(op, input.Key); failure != nil {
		return op, serviceclient.Request{}, failure
	}
	headers := c.trusted(identity, input.Key)
	if op.Method == "GET" {
		headers.Set("Aquarium-Passive-Read", "1")
	}
	wire, failure := c.wire(op, policy, input, headers)
	if failure != nil {
		return op, wire, failure
	}
	effective := c.target.Service.EffectiveHeaders(op, wire)
	for _, name := range []string{"If-Match", "If-None-Match"} {
		if !slices.Equal(effective.Values(name), input.Header.Values(name)) {
			return op, wire, incompatible()
		}
	}
	if op.Method != "GET" && effective.Get("Idempotency-Key") != input.Key {
		return op, wire, incompatible()
	}
	return op, wire, nil
}

func (c invocation) consoleNativeRead(ctx context.Context, identity Identity, id, target string) (map[string]any, string, *Failure) {
	row := consoleRowByID(id)
	key := "id"
	if id == "operation-outcome" {
		key = "operation_id"
	}
	input := Input{Request: Request{Arguments: Arguments{Params: map[string]string{key: target}}}}
	op, wire, failure := c.consoleWire(ctx, identity, row, input)
	if failure != nil {
		return nil, "", failure
	}
	_, data, headers, failure := c.consoleSend(ctx, identity, op, row, wire, false, nil)
	return data, headers.Get("ETag"), failure
}

func (c invocation) consoleDispatch(ctx context.Context, identity Identity, row consoleRow, input Input, attempt *consoleAttempt) (Result, *Failure) {
	op, wire, failure := c.consoleWire(ctx, identity, row, input)
	if failure != nil {
		return Result{}, failure
	}
	switch row.id {
	case "get-versions-id-metadata":
		return Result{}, fail(404, "METADATA_NOT_SUPPLIED", contracts.ActionTargetMissing)
	case "get-versions-id-page-position":
		return Result{Status: 200, Data: json.RawMessage(`{"exists":false,"value":{"page_query":"","page_fragment":"","position":{}},"revision":null,"etag":null,"required_precondition":"if_none_match_star","page_position_url":null}`)}, nil
	}
	if attempt != nil {
		if !reflect.DeepEqual(attempt.binding, c.consoleBinding()) || c.target.Service.VerifyBinding() != nil {
			return Result{}, outcomeUnknown()
		}
	}
	var fence ReadFence
	if row.method == "GET" {
		fence = c.router.startReadFence(domain.ToolHaeryong, c.target.Workspace.WorkspaceID)
	}
	status, data, headers, failure := c.consoleSend(ctx, identity, op, row, wire, input.Arguments.Query["cursor"] != "", attempt)
	if failure != nil {
		return Result{}, failure
	}
	if data == nil {
		return Result{Status: status, Header: headers}, nil
	}
	if row.method == "GET" {
		if native, err := json.Marshal(data); err == nil {
			c.router.emitReadObservation(ReadObservation{
				Tool:        domain.ToolHaeryong,
				Operation:   row.id,
				WorkspaceID: c.target.Workspace.WorkspaceID,
				NativeData:  native,
				Fence:       fence,
			})
		}
	}
	target := input.Arguments.Params["id"]
	parent := ""
	if attempt != nil {
		parent = attempt.parent
	}
	if etag := headers.Get("ETag"); etag != "" && data["etag"] != nil && data["etag"] != etag {
		return Result{}, invalidToolResponse()
	}
	if row.id == "get-versions-id-references-resolve" && data["id"] != input.Arguments.Query["reference_id"] {
		return Result{}, invalidToolResponse()
	}
	var projected json.RawMessage
	var err error
	if status == 202 {
		projected, err = consoleAccepted(data, input.Key)
	} else {
		projected, err = contracts.ConsoleProject(row.id, target, parent, data)
	}
	if err != nil {
		return Result{}, invalidToolResponse()
	}
	return Result{Status: status, Data: projected, Header: headers}, nil
}

func (c invocation) consoleSend(ctx context.Context, identity Identity, op contracts.Operation, row consoleRow, wire serviceclient.Request, cursor bool, attempt *consoleAttempt) (int, map[string]any, http.Header, *Failure) {
	key := wire.TrustedHeader.Get("Idempotency-Key")
	wire.TrustedHeader.Del("Aquarium-Step-Up-At")
	if failure := c.panelHandoff(ctx, identity, op, &wire, key, op.Class == "destructive", func(Identity) *Failure {
		if attempt != nil {
			attempt.sent = true
		}
		return nil
	}); failure != nil {
		return 0, nil, nil, failure
	}
	response, err := c.target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		return 0, nil, nil, classify(err)
	}
	defer response.Body.Close()
	status := response.StatusCode
	headers := make(http.Header)
	if values := response.Header.Values("ETag"); len(values) == 1 && contracts.ConsoleETag(values[0]) {
		headers.Set("ETag", values[0])
	}
	if status == 401 {
		return 0, nil, nil, fail(503, "UNAVAILABLE", contracts.ActionUnavailable)
	}
	if status == 204 && op.Response == "none" || status == 304 && row.method == "GET" && headers.Get("ETag") != "" {
		return status, nil, headers, nil
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, serviceclient.MaxControlBytes+1))
	if err != nil || len(raw) > serviceclient.MaxControlBytes {
		return 0, nil, nil, invalidToolResponse()
	}
	if status >= 400 {
		headers.Del("ETag")
		if classified, ok := c.target.Service.ClassifyError(status, raw); ok && classified.Code != "UNKNOWN_TOOL_ERROR" {
			if status == 400 && classified.Code == "INVALID_REQUEST" && cursor && slices.Contains(strings.Fields(row.query), "cursor") {
				envelope, _ := contracts.RequestObject(raw)
				native, _ := envelope["error"].(map[string]any)
				details, _ := native["details"].(map[string]any)
				if details["reason"] == "cursor_mismatch" {
					classified.Code = "CURSOR_MISMATCH"
				}
			}
			if n, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && n >= 0 && n <= 300 {
				headers.Set("Retry-After", strconv.Itoa(n))
			}
			return 0, nil, nil, &Failure{Status: status, Error: classified, Header: headers}
		}
		return 0, nil, nil, invalidToolResponse()
	}
	contentType := ""
	if len(response.ContentType) == 1 {
		contentType, _, _ = mime.ParseMediaType(response.ContentType[0])
	}
	if contentType != "application/json" || len(response.ContentEncoding) != 0 ||
		!consoleSuccessStatus(row, status) {
		return 0, nil, nil, invalidToolResponse()
	}
	data, err := contracts.HaeryongConsoleData(status, raw)
	if err != nil {
		return 0, nil, nil, invalidToolResponse()
	}
	return status, data, headers, nil
}

func consoleAccepted(data map[string]any, key string) (json.RawMessage, error) {
	state := consoleString(data, "state")
	if data["operation_id"] != key || !slices.Contains([]string{"accepted", "pending", "reconciling"}, state) {
		return nil, contracts.ErrIncompatible
	}
	return json.Marshal(map[string]any{"operation_id": key, "state": state, "operation_url": "/api/v1/operations/" + key})
}

func consoleSuccessStatus(row consoleRow, status int) bool {
	if row.method != http.MethodGet && status == http.StatusAccepted {
		return true
	}
	if row.id == "post-versions-id-annotations" {
		return status == http.StatusCreated
	}
	return status == http.StatusOK
}

func consoleOriginalStatus(row consoleRow, state string, value any) (int, bool) {
	if value == nil && (state == "accepted" || state == "pending" || state == "reconciling" || state == "failed") {
		return 0, true
	}
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	status, err := strconv.Atoi(number.String())
	if err != nil {
		return 0, false
	}
	switch state {
	case "accepted", "pending", "reconciling":
		return status, status == http.StatusAccepted
	case "completed":
		return status, consoleSuccessStatus(row, status) && (status != http.StatusAccepted || row.id == "post-jobs-id-cancel")
	case "failed":
		switch status {
		case 400, 403, 404, 409, 422, 429, 500, 502, 503, 504:
			return status, true
		case 412, 428:
			return status, row.cas
		}
	}
	return 0, false
}

func noteOutcomeNotFound(operation string, failure *Failure) bool {
	return operation == "post-versions-id-annotations" && failure.Status == http.StatusNotFound && failure.Error.Code == "NOT_FOUND"
}

func operationOutcomeNotFound(operation string, failure *Failure) bool {
	return failure.Status == http.StatusNotFound && failure.Error.Code == "NOT_FOUND" &&
		(operation == "post-versions-id-annotations" || operation == "post-drafts-id-publish" || operation == "post-drafts-id-reject")
}

type consoleOutcomeResult struct {
	State          string
	OriginalStatus int
	PublicData     json.RawMessage
	Metadata       json.RawMessage
	Header         http.Header
}

func (c invocation) readConsoleOutcome(ctx context.Context, identity Identity, key string, attempt *consoleAttempt) (consoleOutcomeResult, *Failure) {
	doc, _, failure := c.consoleNativeRead(ctx, identity, "operation-outcome", key)
	if failure != nil {
		if operationOutcomeNotFound(attempt.intent.op, failure) {
			return consoleOutcomeResult{}, failure
		}
		return consoleOutcomeResult{}, outcomeUnknown()
	}
	state := consoleString(doc, "state")
	if doc["operation_id"] != key || !slices.Contains([]string{"accepted", "pending", "completed", "failed", "reconciling"}, state) {
		return consoleOutcomeResult{}, invalidToolResponse()
	}
	status, valid := consoleOriginalStatus(consoleRowByID(attempt.intent.op), state, doc["original_status"])
	if !valid {
		return consoleOutcomeResult{}, invalidToolResponse()
	}
	publicData, err := contracts.ConsoleProject("operation-outcome", key, "", doc)
	if err != nil {
		return consoleOutcomeResult{}, invalidToolResponse()
	}
	out := consoleOutcomeResult{
		State:          state,
		OriginalStatus: status,
		PublicData:     publicData,
		Header:         make(http.Header),
	}
	if state == "completed" {
		metadata, ok := doc["result_metadata"].(map[string]any)
		if attempt.intent.op == "post-jobs-id-cancel" {
			if id, present := metadata["job_id"]; present && id != attempt.intent.target {
				return consoleOutcomeResult{}, invalidToolResponse()
			}
			if _, full := metadata["kind"]; !full {
				metadata, _, failure = c.consoleNativeRead(ctx, identity, "get-jobs-id", attempt.intent.target)
				if failure != nil {
					return consoleOutcomeResult{}, failure
				}
				ok = true
			}
		}
		if !ok {
			return consoleOutcomeResult{}, outcomeUnknown()
		}
		if attempt.intent.op == "patch-annotations-id" || attempt.intent.op == "post-versions-id-annotations" {
			id := consoleString(metadata, "annotation_id")
			if !contracts.ConsoleUUID(id) || attempt.intent.op == "patch-annotations-id" && id != attempt.intent.target {
				return consoleOutcomeResult{}, invalidToolResponse()
			}
			live, tag, failure := c.consoleNativeRead(ctx, identity, "get-annotations-id", id)
			if failure != nil {
				return consoleOutcomeResult{}, outcomeUnknown()
			}
			if live["annotation_id"] != id || !contracts.ConsoleNoteEditable(live) || tag == "" || tag != live["etag"] {
				return consoleOutcomeResult{}, fail(409, "PROTECTED_NOTE", contracts.ActionDenied)
			}
			if tag != metadata["etag"] {
				return consoleOutcomeResult{}, outcomeUnknown()
			}
			metadata = live
			out.Header.Set("ETag", tag)
		}
		projected, err := contracts.ConsoleProject(attempt.intent.op, attempt.intent.target, attempt.parent, metadata)
		if err != nil {
			return consoleOutcomeResult{}, invalidToolResponse()
		}
		out.Metadata = projected
	}
	return out, nil
}

func (r *Router) ConsoleScope(ctx context.Context, access Access, workspace string) *Failure {
	if _, failure := access.identity(ctx); failure != nil {
		return failure
	}
	_, failure := r.consoleTarget(ctx, access, workspace)
	return failure
}

type ConsoleIdentity struct {
	Principal string `json:"principal_id"`
	Library   string `json:"library_id"`
	Scope     struct {
		Kind string `json:"kind"`
	} `json:"scope"`
	Journal      string `json:"journalScopeId"`
	LocalIngress bool   `json:"local_ingress"`
}

func (r *Router) ConsoleIdentity(ctx context.Context, access Access, workspace string) (ConsoleIdentity, *Failure) {
	var out ConsoleIdentity
	identity, failure := access.identity(ctx)
	if failure != nil {
		return out, failure
	}
	c, failure := r.consoleTarget(ctx, access, workspace)
	if failure != nil {
		return out, failure
	}
	row := consoleRowByID("library-capabilities")
	result, failure := c.consoleDispatch(ctx, identity, row, Input{}, nil)
	if failure != nil {
		return out, failure
	}
	caps, err := contracts.RequestObject(result.Data)
	if err != nil || identity.SubjectID == "" {
		return out, invalidToolResponse()
	}
	out.Library = consoleString(caps, "library_id")
	out.Scope.Kind = "owner"
	principal := sha256.Sum256([]byte("gul-library-account\x00" + identity.SubjectID))
	journal := sha256.Sum256([]byte("gul-library-journal\x00" + identity.SubjectID + "\x00" + out.Library + "\x00" + workspace + "\x00owner"))
	out.Principal, out.Journal = hex.EncodeToString(principal[:]), hex.EncodeToString(journal[:])
	out.LocalIngress = access.Ingress == Desktop || access.Ingress == Local
	return out, nil
}
