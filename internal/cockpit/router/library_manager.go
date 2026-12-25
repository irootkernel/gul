package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

// LibraryManagerRequest carries bounded inputs for Mac-local Haeryong EPIC-012
// Wiki Manager operations. All 20 EPIC-012 operations are remote: false; remote
// ingress fails closed with HTTP 403 before resolving upstream.
type LibraryManagerRequest struct {
	Workspace        string   `json:"workspace,omitempty"`
	Cursor           string   `json:"cursor,omitempty"`
	Limit            int      `json:"limit,omitempty"`
	ProjectID        string   `json:"project_id,omitempty"`
	ProjectIDs       []string `json:"project_ids,omitempty"`
	IncludeLibrary   bool     `json:"include_library,omitempty"`
	PersonaID        string   `json:"persona_id,omitempty"`
	WebSearch        bool     `json:"web_search,omitempty"`
	AttemptID        string   `json:"attempt_id,omitempty"`
	ProposalID       string   `json:"proposal_id,omitempty"`
	Kind             string   `json:"kind,omitempty"`
	Status           string   `json:"status,omitempty"`
	NoteID           string   `json:"note_id,omitempty"`
	ScopeKind        string   `json:"scope_kind,omitempty"`
	Topic            string   `json:"topic,omitempty"`
	IncludeExpired   *bool    `json:"include_expired,omitempty"`
	IfMatch          string   `json:"if_match,omitempty"`
	ExpectedRevision *int64   `json:"expected_revision,omitempty"`
	ImpactDigest     string   `json:"impact_digest,omitempty"`
	Key              string   `json:"key,omitempty"`
	OperationID      string   `json:"operation_id,omitempty"`
	Confirmed        *bool    `json:"confirmed,omitempty"`
}

type managerOpSpec struct {
	id         string
	method     string
	path       string
	class      string
	cost       string
	requires   string
	query      []string
	bodyFields []string
}

// Closed table of the 11 admitted EPIC-012 HTTP Wiki Manager operations plus
// operation-outcome reconciliation. post-local-v1-manager-mcp-tool (local_only)
// is deliberately excluded and never routable on any ingress.
var managerOperations = map[string]managerOpSpec{
	"GetProviders": {
		id: "get-manager-providers", method: http.MethodGet, path: "/api/v1/manager/providers", class: "read",
	},
	"GetPersonas": {
		id: "get-manager-personas", method: http.MethodGet, path: "/api/v1/manager/personas", class: "read",
	},
	"ListRuns": {
		id: "get-manager-runs", method: http.MethodGet, path: "/api/v1/manager/runs", class: "read",
		query: []string{"cursor", "limit"},
	},
	"GetAttemptAudit": {
		id: "get-manager-attempt-audit", method: http.MethodGet, path: "/api/v1/manager/attempts/{id}/audit", class: "read",
	},
	"ListProposals": {
		id: "list-manager-proposals", method: http.MethodGet, path: "/api/v1/manager/proposals", class: "read",
		query: []string{"project_id", "kind", "status", "attempt_id", "cursor", "limit"},
	},
	"GetProposal": {
		id: "get-manager-proposal", method: http.MethodGet, path: "/api/v1/manager/proposals/{id}", class: "read",
	},
	"ListNotes": {
		id: "get-manager-notes", method: http.MethodGet, path: "/api/v1/manager/notes", class: "read",
		query: []string{"scope_kind", "project_id", "topic", "include_expired", "cursor", "limit"},
	},
	"GetNote": {
		id: "get-manager-notes-id", method: http.MethodGet, path: "/api/v1/manager/notes/{id}", class: "read",
	},
	"AdmitRun": {
		id: "admit-manager-run", method: http.MethodPost, path: "/api/v1/manager/runs", class: "action",
		cost: "provider", requires: "features.ai",
		bodyFields: []string{"project_ids", "include_library", "persona_id", "web_search"},
	},
	"ApproveProposal": {
		id: "approve-manager-proposal", method: http.MethodPost, path: "/api/v1/manager/proposals/{id}/approve", class: "destructive",
		bodyFields: []string{"expected_revision", "impact_digest"},
	},
	"DeleteNote": {
		id: "delete-manager-notes-id", method: http.MethodDelete, path: "/api/v1/manager/notes/{id}", class: "destructive",
	},
	"GetOperationOutcome": {
		id: "operation-outcome", method: http.MethodGet, path: "/api/v1/operations/{operation_id}", class: "read",
	},
}

type managerIntent struct {
	ingress   Ingress
	workspace string
	op        string
	target    string
	match     string
	digest    [32]byte
}

type managerAttempt struct {
	intent  managerIntent
	expires time.Time
	binding consoleBinding
	sent    bool
}

func (r *Router) managerReserve(key consoleKey, intent managerIntent, binding consoleBinding) (*managerAttempt, *Failure) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for k, prev := range r.managerAttempts {
		if !now.Before(prev.expires) {
			delete(r.managerAttempts, k)
		}
	}
	if prev, exists := r.managerAttempts[key]; exists {
		if prev.intent != intent {
			return nil, fail(http.StatusConflict, "IDEMPOTENCY_CONFLICT", contracts.ActionFixRequest)
		}
		if !reflect.DeepEqual(prev.binding, binding) {
			return nil, outcomeUnknown()
		}
		return prev, nil
	}
	if len(r.managerAttempts) >= 2048 {
		return nil, fail(http.StatusTooManyRequests, "BUSY", contracts.ActionRetry)
	}
	if r.managerAttempts == nil {
		r.managerAttempts = make(map[consoleKey]*managerAttempt)
	}
	att := &managerAttempt{intent: intent, expires: now.Add(15 * time.Minute), binding: binding}
	r.managerAttempts[key] = att
	return att, nil
}

func (r *Router) managerLookup(key consoleKey) *managerAttempt {
	r.mu.Lock()
	defer r.mu.Unlock()
	att := r.managerAttempts[key]
	if att != nil && !time.Now().Before(att.expires) {
		delete(r.managerAttempts, key)
		return nil
	}
	return att
}

// LibraryManager executes Mac-local Haeryong EPIC-012 Wiki Manager operations.
// Remote ingress always fails closed with HTTP 403 and zero upstream calls.
func (r *Router) LibraryManager(ctx context.Context, access Access, action string, input LibraryManagerRequest) (Result, *Failure) {
	if access.Ingress != Local && access.Ingress != Desktop {
		return Result{}, denied()
	}
	spec, ok := managerOperations[action]
	if !ok {
		return Result{}, denied()
	}
	identity, failure := access.identity(ctx)
	if failure != nil {
		return Result{}, panelUnauthenticated()
	}
	if spec.class == "destructive" {
		if !identity.hasStepUp() {
			return Result{}, stepUpRequired()
		}
		if input.Confirmed == nil || !*input.Confirmed {
			return Result{}, invalid()
		}
	}
	if action == "AdmitRun" {
		if input.Confirmed == nil || !*input.Confirmed {
			return Result{}, invalid()
		}
	}

	args, key, targetID, failure := buildManagerArguments(action, input)
	if failure != nil {
		return Result{}, failure
	}

	c, failure := r.consoleTarget(ctx, access, input.Workspace)
	if failure != nil {
		return Result{}, failure
	}
	c.purpose = libraryPanel

	if action == "GetOperationOutcome" {
		return c.managerOperationOutcome(ctx, identity, input.Workspace, input.OperationID)
	}

	op, wire, failure := c.managerWire(spec, args, key)
	if failure != nil {
		return Result{}, failure
	}
	if action == "AdmitRun" && !c.target.Service.HasCapability("features.ai") {
		return Result{}, fail(http.StatusServiceUnavailable, "FEATURE_NOT_READY", contracts.ActionUnavailable)
	}

	var attempt *managerAttempt
	if action == "AdmitRun" || action == "ApproveProposal" {
		intent := managerIntent{
			ingress:   access.Ingress,
			workspace: input.Workspace,
			op:        spec.id,
			target:    targetID,
			match:     input.IfMatch,
			digest:    sha256.Sum256(args.Body),
		}
		attempt, failure = r.managerReserve(consoleKey{identity.PrincipalRef, key}, intent, c.consoleBinding())
		if failure != nil {
			return Result{}, failure
		}
	}

	grant := spec.class == "destructive"
	if failure := c.panelHandoff(ctx, identity, op, &wire, key, grant, func(Identity) *Failure {
		if attempt != nil {
			r.mu.Lock()
			attempt.sent = true
			r.mu.Unlock()
		}
		return nil
	}); failure != nil {
		return Result{}, failure
	}

	mutation := spec.method != http.MethodGet
	status, data, headers, failure := c.managerSend(ctx, op, wire, mutation)
	if failure != nil {
		return Result{}, failure
	}

	var projected json.RawMessage
	var err error
	if action == "AdmitRun" && status == http.StatusAccepted {
		// Real Haeryong POST /api/v1/manager/runs returns 202 with {origin, config_revision, jobs}.
		// Also tolerate {operation_id, state} async acceptance receipts.
		if _, hasJobs := data["jobs"]; hasJobs || data["origin"] != nil {
			projected, err = contracts.ProjectHaeryongManagerRunAdmit(data)
		} else {
			projected, err = contracts.ProjectHaeryongManagerAccepted(data, key)
		}
	} else if mutation && status == http.StatusAccepted {
		projected, err = contracts.ProjectHaeryongManagerAccepted(data, key)
	} else {
		projected, err = projectManagerResponse(action, targetID, data)
	}
	if err != nil {
		if mutation {
			return Result{}, outcomeUnknown()
		}
		return Result{}, invalidToolResponse()
	}
	return Result{Status: status, Data: projected, Header: headers}, nil
}

func (c invocation) managerOperationOutcome(ctx context.Context, identity Identity, workspace, operationID string) (Result, *Failure) {
	att := c.router.managerLookup(consoleKey{identity.PrincipalRef, operationID})
	if att == nil || att.intent.ingress != c.access.Ingress || att.intent.workspace != workspace ||
		!reflect.DeepEqual(att.binding, c.consoleBinding()) {
		return Result{}, outcomeUnknown()
	}
	c.router.mu.Lock()
	sent := att.sent
	c.router.mu.Unlock()
	if !sent {
		return Result{}, outcomeUnknown()
	}
	spec := managerOperations["GetOperationOutcome"]
	args := Arguments{Params: map[string]string{"operation_id": operationID}}
	op, wire, failure := c.managerWire(spec, args, "")
	if failure != nil {
		return Result{}, failure
	}
	if failure := c.panelHandoff(ctx, identity, op, &wire, "", false, nil); failure != nil {
		return Result{}, failure
	}
	status, data, headers, failure := c.managerSend(ctx, op, wire, false)
	if failure != nil {
		return Result{}, failure
	}
	projected, err := contracts.ProjectHaeryongManagerOutcome(data, operationID, att.intent.op, att.intent.target)
	if err != nil {
		return Result{}, invalidToolResponse()
	}
	return Result{Status: status, Data: projected, Header: headers}, nil
}

func buildManagerArguments(action string, in LibraryManagerRequest) (Arguments, string, string, *Failure) {
	if in.Workspace != "" && !contracts.LibraryID(in.Workspace) {
		return Arguments{}, "", "", invalid()
	}
	limitStr := ""
	if in.Limit != 0 {
		if in.Limit < 1 || in.Limit > 200 {
			return Arguments{}, "", "", invalid()
		}
		limitStr = strconv.Itoa(in.Limit)
	}
	if in.Cursor != "" && !contracts.ConsoleCursor(in.Cursor) {
		return Arguments{}, "", "", invalid()
	}
	switch action {
	case "GetProviders", "GetPersonas":
		return Arguments{}, "", "", nil
	case "ListRuns":
		q := map[string]string{}
		if in.Cursor != "" {
			q["cursor"] = in.Cursor
		}
		if limitStr != "" {
			q["limit"] = limitStr
		}
		return Arguments{Query: q}, "", "", nil
	case "GetAttemptAudit":
		if !contracts.ManagerAttemptID(in.AttemptID) {
			return Arguments{}, "", "", invalid()
		}
		return Arguments{Params: map[string]string{"id": in.AttemptID}}, "", in.AttemptID, nil
	case "ListProposals":
		q := map[string]string{}
		if in.ProjectID != "" {
			if !contracts.ConsoleUUID(in.ProjectID) {
				return Arguments{}, "", "", invalid()
			}
			q["project_id"] = in.ProjectID
		}
		if in.Kind != "" {
			if !slices.Contains([]string{"new_version_proposal", "lifecycle_proposal"}, in.Kind) {
				return Arguments{}, "", "", invalid()
			}
			q["kind"] = in.Kind
		}
		if in.Status != "" {
			if !slices.Contains([]string{"proposed", "applied", "rejected", "stale", "blocked", "undone"}, in.Status) {
				return Arguments{}, "", "", invalid()
			}
			q["status"] = in.Status
		}
		if in.AttemptID != "" {
			if !contracts.ManagerAttemptID(in.AttemptID) {
				return Arguments{}, "", "", invalid()
			}
			q["attempt_id"] = in.AttemptID
		}
		if in.Cursor != "" {
			q["cursor"] = in.Cursor
		}
		if limitStr != "" {
			q["limit"] = limitStr
		}
		return Arguments{Query: q}, "", "", nil
	case "GetProposal":
		if !contracts.ConsoleUUID(in.ProposalID) {
			return Arguments{}, "", "", invalid()
		}
		return Arguments{Params: map[string]string{"id": in.ProposalID}}, "", in.ProposalID, nil
	case "ListNotes":
		q := map[string]string{}
		if in.ScopeKind != "" {
			if !slices.Contains([]string{"project", "projects", "library", "topic"}, in.ScopeKind) {
				return Arguments{}, "", "", invalid()
			}
			q["scope_kind"] = in.ScopeKind
		}
		if in.ProjectID != "" {
			if !contracts.ConsoleUUID(in.ProjectID) {
				return Arguments{}, "", "", invalid()
			}
			q["project_id"] = in.ProjectID
		}
		if in.Topic != "" {
			if !contracts.ManagerTopicSlug(in.Topic) {
				return Arguments{}, "", "", invalid()
			}
			q["topic"] = in.Topic
		}
		if in.IncludeExpired != nil {
			q["include_expired"] = strconv.FormatBool(*in.IncludeExpired)
		}
		if in.Cursor != "" {
			q["cursor"] = in.Cursor
		}
		if limitStr != "" {
			q["limit"] = limitStr
		}
		return Arguments{Query: q}, "", "", nil
	case "GetNote":
		if !contracts.ConsoleToken(in.NoteID, 128) {
			return Arguments{}, "", "", invalid()
		}
		return Arguments{Params: map[string]string{"id": in.NoteID}}, "", in.NoteID, nil
	case "AdmitRun":
		if !keyPattern.MatchString(in.Key) || len(in.ProjectIDs) > 64 {
			return Arguments{}, "", "", invalid()
		}
		if len(in.ProjectIDs) == 0 && !in.IncludeLibrary {
			return Arguments{}, "", "", invalid()
		}
		for _, id := range in.ProjectIDs {
			if !contracts.ConsoleUUID(id) {
				return Arguments{}, "", "", invalid()
			}
		}
		if in.PersonaID != "" && !contracts.ManagerPersonaID(in.PersonaID) {
			return Arguments{}, "", "", invalid()
		}
		payload := map[string]any{}
		if len(in.ProjectIDs) > 0 {
			payload["project_ids"] = in.ProjectIDs
		}
		if in.IncludeLibrary {
			payload["include_library"] = true
		}
		if in.PersonaID != "" {
			payload["persona_id"] = in.PersonaID
		}
		if in.WebSearch {
			payload["web_search"] = true
		}
		raw, _ := json.Marshal(payload)
		return Arguments{Body: raw}, in.Key, "", nil
	case "ApproveProposal":
		if !contracts.ConsoleUUID(in.ProposalID) || !contracts.ConsoleETag(in.IfMatch) || !keyPattern.MatchString(in.Key) {
			return Arguments{}, "", "", invalid()
		}
		payload := map[string]any{}
		if in.ExpectedRevision != nil {
			if *in.ExpectedRevision < 1 {
				return Arguments{}, "", "", invalid()
			}
			payload["expected_revision"] = *in.ExpectedRevision
		}
		if in.ImpactDigest != "" {
			if !contracts.ManagerSHA256(in.ImpactDigest) {
				return Arguments{}, "", "", invalid()
			}
			payload["impact_digest"] = in.ImpactDigest
		}
		raw, _ := json.Marshal(payload)
		return Arguments{
			Params:  map[string]string{"id": in.ProposalID},
			Headers: map[string]string{"If-Match": in.IfMatch},
			Body:    raw,
		}, in.Key, in.ProposalID, nil
	case "DeleteNote":
		if !contracts.ConsoleToken(in.NoteID, 128) {
			return Arguments{}, "", "", invalid()
		}
		return Arguments{Params: map[string]string{"id": in.NoteID}}, "", in.NoteID, nil
	case "GetOperationOutcome":
		if !keyPattern.MatchString(in.OperationID) {
			return Arguments{}, "", "", invalid()
		}
		return Arguments{Params: map[string]string{"operation_id": in.OperationID}}, "", in.OperationID, nil
	default:
		return Arguments{}, "", "", denied()
	}
}

func (c invocation) managerWire(spec managerOpSpec, args Arguments, key string) (contracts.Operation, serviceclient.Request, *Failure) {
	if spec.id == "post-local-v1-manager-mcp-tool" {
		return contracts.Operation{}, serviceclient.Request{}, denied()
	}
	op, ok := c.target.Service.Operation(spec.id)
	if !ok || op.Class == "local_only" || op.Method != spec.method || op.Path != spec.path ||
		op.Class != spec.class || op.Cost != spec.cost || op.Requires != spec.requires ||
		op.Blocking || op.PrincipalBound || op.Response != "json" {
		return op, serviceclient.Request{}, denied()
	}
	// All EPIC-012 manager ops must stay remote: false in the pinned manifest.
	if spec.id != "operation-outcome" && (op.Remote == nil || *op.Remote) {
		return op, serviceclient.Request{}, denied()
	}
	if _, failure := keyFor(op, key); failure != nil {
		return op, serviceclient.Request{}, failure
	}
	policy := Policy{
		QueryFields: spec.query,
		BodyFields:  spec.bodyFields,
	}
	wire, failure := c.wire(op, policy, Input{Request: Request{Tool: domain.ToolHaeryong, Operation: op.ID, Arguments: args, Key: key}}, make(http.Header))
	if failure != nil {
		return op, serviceclient.Request{}, failure
	}
	return op, wire, nil
}

func (c invocation) managerSend(ctx context.Context, op contracts.Operation, wire serviceclient.Request, mutation bool) (int, map[string]any, http.Header, *Failure) {
	response, err := c.target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		if mutation {
			return 0, nil, nil, outcomeUnknown()
		}
		return 0, nil, nil, classify(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, serviceclient.MaxControlBytes+1))
	if err != nil || len(raw) > serviceclient.MaxControlBytes {
		if mutation {
			return 0, nil, nil, outcomeUnknown()
		}
		return 0, nil, nil, invalidToolResponse()
	}
	status := response.StatusCode
	headers := make(http.Header)
	if values := response.Header.Values("ETag"); len(values) == 1 && contracts.ConsoleETag(values[0]) {
		headers.Set("ETag", values[0])
	}
	if status >= 400 {
		if status == http.StatusUnauthorized {
			return 0, nil, nil, fail(http.StatusServiceUnavailable, "UNAVAILABLE", contracts.ActionUnavailable)
		}
		if remote, ok := c.target.Service.ClassifyError(status, raw); ok && remote.Code != "UNKNOWN_TOOL_ERROR" {
			switch remote.Code {
			case "STALE_PLAN", "PRECONDITION_FAILED", "PRECONDITION_REQUIRED", "VERSION_CONFLICT":
				remote.Class = contracts.ActionRefresh
			case "OPERATION_CONFLICT":
				remote.Class = contracts.ActionReconcile
			}
			return 0, nil, nil, &Failure{Status: status, Error: remote}
		}
		return 0, nil, nil, invalidToolResponse()
	}
	contentType := ""
	if len(response.ContentType) == 1 {
		contentType, _, _ = mime.ParseMediaType(response.ContentType[0])
	}
	if contentType != "application/json" || len(response.ContentEncoding) != 0 {
		if mutation {
			return 0, nil, nil, outcomeUnknown()
		}
		return 0, nil, nil, invalidToolResponse()
	}
	if !(status == http.StatusOK || mutation && (status == http.StatusCreated || status == http.StatusAccepted)) {
		if mutation {
			return 0, nil, nil, outcomeUnknown()
		}
		return 0, nil, nil, invalidToolResponse()
	}
	data, err := contracts.HaeryongConsoleData(status, raw)
	if err != nil {
		if mutation {
			return 0, nil, nil, outcomeUnknown()
		}
		return 0, nil, nil, invalidToolResponse()
	}
	return status, data, headers, nil
}

func projectManagerResponse(action, targetID string, data map[string]any) (json.RawMessage, error) {
	switch action {
	case "GetProviders":
		return contracts.ProjectHaeryongManagerProviders(data)
	case "GetPersonas":
		return contracts.ProjectHaeryongManagerPersonas(data)
	case "ListRuns":
		return contracts.ProjectHaeryongManagerRuns(data)
	case "GetAttemptAudit":
		return contracts.ProjectHaeryongManagerAttemptAudit(data, targetID)
	case "ListProposals":
		return contracts.ProjectHaeryongManagerProposals(data)
	case "GetProposal":
		return contracts.ProjectHaeryongManagerProposal(data, targetID)
	case "ListNotes":
		return contracts.ProjectHaeryongManagerNotes(data)
	case "GetNote":
		return contracts.ProjectHaeryongManagerNote(data, targetID)
	case "AdmitRun":
		return contracts.ProjectHaeryongManagerRunAdmit(data)
	case "ApproveProposal":
		return contracts.ProjectHaeryongManagerApproval(data, targetID)
	case "DeleteNote":
		return contracts.ProjectHaeryongManagerNoteDelete(data, targetID)
	default:
		return nil, contracts.ErrIncompatible
	}
}
