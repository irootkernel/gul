package router

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
)

type panelConfirmation struct {
	target        Target
	subject       string
	action        string
	producerID    string
	documentID    string
	annotationID  string
	versionID     string
	operation     string
	revision      any
	configRev     any
	planDigest    [32]byte
	impactDigest  [32]byte
	binding       string
	plan          json.RawMessage
	impact        json.RawMessage
	inFlight      bool
	dispatched    bool
	jobID         string
	retainedUntil time.Time
}

func (saved confirmation) retained(now time.Time) bool {
	return now.Before(saved.expires) || saved.panel != nil && (saved.panel.inFlight || now.Before(saved.panel.retainedUntil))
}

func (c invocation) panelPreview(ctx context.Context, identity Identity, action string, input LibraryPanelRequest) (Result, *Failure) {
	draft := &panelConfirmation{target: c.target, subject: identity.SubjectID, binding: c.target.Service.BindingIdentity()}
	var request Request
	var view map[string]any
	expires := time.Now().Add(confirmationTTL)
	switch action {
	case "LifecyclePlan":
		if !contracts.ConsoleUUID(input.Document) || !slices.Contains([]string{"trash", "purge"}, input.Operation) {
			return Result{}, invalid()
		}
		if !c.panelPermits("lifecycle-plan-create", "lifecycle-plan-commit") ||
			input.Operation == "purge" && !c.target.Service.HasCapability("features.purge") {
			return Result{}, denied()
		}
		draft.documentID, draft.operation = input.Document, input.Operation
		if input.Operation == "purge" {
			revision, failure := c.panelPurgeRevision(ctx, identity, input.Document)
			if failure != nil {
				return Result{}, failure
			}
			draft.revision = revision
		} else {
			document, _, failure := c.panelRead(ctx, identity, "library-document", panelArgs(input.Document, nil), "")
			if failure != nil {
				return Result{}, failure
			}
			if document.data["document_id"] != input.Document || !positivePanelInteger(document.data["revision"]) ||
				document.data["lifecycle"] == "trash" {
				return Result{}, invalidToolResponse()
			}
			draft.revision = document.data["revision"]
		}
		plan, _, failure := c.panelRead(ctx, identity, "lifecycle-plan-create",
			panelArgs(input.Document, map[string]any{"operation": input.Operation, "expected_revision": draft.revision}), newKey())
		if failure != nil {
			return Result{}, failure
		}
		draft.action, draft.producerID, draft.configRev = "LifecycleCommit", panelString(plan.data, "plan_id"), plan.data["config_revision"]
		var valid bool
		view, draft.impact, valid = lifecyclePanelView(plan, draft)
		if !valid {
			return Result{}, invalidToolResponse()
		}
		draft.plan = plan.raw
		expiration, err := time.Parse(time.RFC3339Nano, panelString(plan.data, "expires_at"))
		if err != nil || !time.Now().Before(expiration) {
			return Result{}, invalidToolResponse()
		}
		if expiration.Before(expires) {
			expires = expiration
		}
		request = Request{Operation: "lifecycle-plan-commit", Arguments: panelArgs(draft.producerID,
			map[string]any{"plan_id": draft.producerID, "expected_revision": draft.revision, "confirmed": true})}
	case "NoteDeletePreview":
		if !contracts.ConsoleUUID(input.Annotation) {
			return Result{}, invalid()
		}
		if !c.panelPermits("delete-annotations-id", "get-annotations-id") {
			return Result{}, denied()
		}
		note, _, failure := c.panelRead(ctx, identity, "get-annotations-id", panelArgs(input.Annotation, nil), "")
		if failure != nil {
			return Result{}, failure
		}
		etags := note.header.Values("ETag")
		anchor, _ := note.data["anchor"].(map[string]any)
		version := panelString(anchor, "version_id")
		document := panelString(note.data, "document_id")
		if note.data["annotation_id"] != input.Annotation || !contracts.ConsoleUUID(document) || !contracts.ConsoleUUID(version) ||
			len(etags) != 1 || note.data["etag"] != etags[0] || !contracts.ConsoleNoteEditable(note.data) {
			return Result{}, denied()
		}
		draft.action, draft.annotationID, draft.documentID = "DeleteNote", input.Annotation, document
		draft.versionID = version
		draft.producerID, draft.revision, draft.plan = newKey(), note.data["revision"], note.raw
		request = Request{Operation: "delete-annotations-id", Key: draft.producerID, Arguments: panelArgs(input.Annotation, nil)}
		request.Arguments.Headers = map[string]string{"If-Match": etags[0]}
		view = selectPanelFields(note.data, "annotation_id document_id revision body")
		view["version_id"] = version
	case "ConfigurationPlan":
		raw, _ := json.Marshal(input.Retention)
		retention, err := contracts.RequestObject(raw)
		if err != nil || input.Confirmed == nil || *input.Confirmed || input.ConfigRevision < 1 || !validPanelRetention(retention) {
			return Result{}, invalid()
		}
		if !c.panelPermits("configuration-plan-create", "configuration-plan-commit") {
			return Result{}, denied()
		}
		plan, _, failure := c.panelRead(ctx, identity, "configuration-plan-create", panelArgs("", map[string]any{
			"scope": map[string]string{"kind": "library"}, "expected_config_revision": input.ConfigRevision,
			"changes": map[string]any{"retention": retention},
		}), newKey())
		if failure != nil {
			return Result{}, failure
		}
		changes, _ := plan.data["normalized_changes"].(map[string]any)
		normalized, _ := changes["retention"].(map[string]any)
		scope, _ := plan.data["scope"].(map[string]any)
		revision, _ := plan.data["base_config_revision"].(json.Number)
		number, _ := revision.Int64()
		draft.action, draft.producerID, draft.configRev = "ConfigurationCommit", panelString(plan.data, "plan_id"), revision
		impact, valid := panelImpact(plan, true)
		expiration, expiryErr := time.Parse(time.RFC3339Nano, panelString(plan.data, "expires_at"))
		if !valid || !validPanelRetention(normalized) || len(changes) != 1 || len(scope) != 1 || scope["kind"] != "library" ||
			number != input.ConfigRevision || !contracts.ConsoleUUID(draft.producerID) || expiryErr != nil || !time.Now().Before(expiration) {
			return Result{}, invalidToolResponse()
		}
		if expiration.Before(expires) {
			expires = expiration
		}
		draft.impact, draft.plan = impact, plan.raw
		request = Request{Operation: "configuration-plan-commit", Arguments: panelArgs(draft.producerID,
			map[string]any{"expected_config_revision": revision, "confirmed": true})}
		view = map[string]any{"base_config_revision": revision, "normalized_changes": map[string]any{"retention": normalized},
			"impact_json": string(impact), "expires_at": expiration}
	}
	draft.planDigest, draft.impactDigest = sha256.Sum256(draft.plan), sha256.Sum256(draft.impact)
	if op, _, failure := c.panelWire(request.Operation, request.Arguments, request.Key); failure != nil {
		return Result{}, failure
	} else if failure := c.authorize(op, identity, true); failure != nil {
		return Result{}, failure
	}
	ref, failure := c.savePanelConfirmation(identity, draft, request, expires)
	if failure != nil {
		return Result{}, failure
	}
	view["reference"] = ref
	return panelResult(view), nil
}

const maxPurgeLookupPages = 64

func (c invocation) panelPurgeRevision(ctx context.Context, identity Identity, document string) (json.Number, *Failure) {
	// K2 excludes trashed documents from ordinary detail reads.
	query := map[string]string{"limit": "50"}
	seen := make(map[string]bool)
	for range maxPurgeLookupPages {
		page, _, failure := c.panelRead(ctx, identity, "get-trash", Arguments{Query: query}, "")
		if failure != nil {
			return "", failure
		}
		for _, value := range page.data["items"].([]any) {
			item := value.(map[string]any)
			if item["document_id"] != document {
				continue
			}
			if item["lifecycle"] != "trash" || !positivePanelInteger(item["revision"]) {
				return "", invalidToolResponse()
			}
			return item["revision"].(json.Number), nil
		}
		if page.data["next_cursor"] == nil {
			return "", fail(http.StatusNotFound, "NOT_FOUND", contracts.ActionTargetMissing)
		}
		next := panelString(page.data, "next_cursor")
		if !contracts.ConsoleCursor(next) || seen[next] {
			return "", invalidToolResponse()
		}
		seen[next] = true
		query["cursor"] = next
	}
	return "", fail(http.StatusServiceUnavailable, "UNAVAILABLE", contracts.ActionUnavailable)
}

func (c invocation) savePanelConfirmation(identity Identity, panel *panelConfirmation, request Request, expires time.Time) (string, *Failure) {
	r := c.router
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for ref, saved := range r.confirmations {
		if !saved.retained(now) {
			delete(r.confirmations, ref)
		}
	}
	if len(r.confirmations) >= maxConfirmations {
		return "", fail(429, "BUSY", contracts.ActionRetry)
	}
	ref := newKey()
	r.confirmations[ref] = confirmation{panel: panel, expires: expires, client: c.target.Service, workspace: c.target.Workspace,
		principal: identity.PrincipalRef, origin: c.access.ShellOrigin, ingress: c.access.Ingress, request: request}
	return ref, nil
}

func (r *Router) matchPanelConfirmation(ref string, access Access, identity Identity, workspaceID string) (confirmation, bool) {
	saved, ok := r.confirmations[ref]
	return saved, ok && saved.panel != nil && saved.principal == identity.PrincipalRef && saved.panel.subject == identity.SubjectID &&
		saved.workspace.WorkspaceID == workspaceID && saved.origin == access.ShellOrigin && saved.ingress == access.Ingress &&
		saved.client.BindingIdentity() == saved.panel.binding
}

func (r *Router) panelCommit(ctx context.Context, access Access, identity Identity, action string, input LibraryPanelRequest) (Result, *Failure) {
	if input.Confirmed == nil || !*input.Confirmed || !keyPattern.MatchString(input.Reference) {
		return Result{}, invalid()
	}
	r.mu.Lock()
	saved, ok := r.matchPanelConfirmation(input.Reference, access, identity, input.Workspace)
	ok = ok && saved.panel.action == action && time.Now().Before(saved.expires) &&
		!saved.panel.inFlight && !saved.panel.dispatched &&
		saved.panel.planDigest == sha256.Sum256(saved.panel.plan) && saved.panel.impactDigest == sha256.Sum256(saved.panel.impact)
	if ok {
		saved.panel.inFlight = true
	}
	r.mu.Unlock()
	if !ok {
		return Result{}, denied()
	}
	defer func() {
		r.mu.Lock()
		saved.panel.inFlight = false
		r.mu.Unlock()
	}()
	c := invocation{router: r, target: saved.panel.target, access: access, purpose: libraryPanel}
	op, wire, failure := c.panelWire(saved.request.Operation, saved.request.Arguments, saved.request.Key)
	if failure != nil {
		return Result{}, failure
	}
	if failure := c.authorize(op, identity, true); failure != nil {
		return Result{}, failure
	}
	failure = c.panelHandoff(ctx, identity, op, &wire, saved.request.Key, true, func(fresh Identity) *Failure {
		r.mu.Lock()
		defer r.mu.Unlock()
		if ctx.Err() != nil {
			return panelUnauthenticated()
		}
		if !time.Now().Before(saved.expires) || !saved.panel.inFlight || saved.panel.dispatched {
			return denied()
		}
		if !fresh.hasStepUp() {
			return stepUpRequired()
		}
		saved.panel.dispatched = true
		saved.panel.retainedUntil = time.Now().Add(30 * time.Minute)
		return nil
	})
	if failure != nil {
		return Result{}, failure
	}
	native, failure := c.panelSend(ctx, op, wire, true)
	if failure != nil {
		return Result{}, failure
	}
	if action == "DeleteNote" {
		tags := native.header.Values("ETag")
		if len(tags) != 1 || tags[0] != native.data["etag"] || !contracts.ConsoleETag(tags[0]) {
			return Result{}, outcomeUnknown()
		}
	}
	view, job, valid := panelMutationView(saved.panel, native.data)
	if !valid {
		return Result{}, outcomeUnknown()
	}
	r.mu.Lock()
	saved.panel.jobID = job
	r.mu.Unlock()
	return panelResult(view), nil
}

func (r *Router) panelRecover(ctx context.Context, access Access, identity Identity, action string, input LibraryPanelRequest) (Result, *Failure) {
	if !keyPattern.MatchString(input.Reference) {
		return Result{}, invalid()
	}
	now := time.Now()
	r.mu.Lock()
	saved, ok := r.matchPanelConfirmation(input.Reference, access, identity, input.Workspace)
	var dispatched bool
	var knownJob string
	if ok {
		dispatched = saved.panel.dispatched
		knownJob = saved.panel.jobID
		ok = saved.retained(now)
	}
	r.mu.Unlock()
	if !ok || (saved.panel.action == "ConfigurationCommit") != (action == "GetConfigurationOutcome") {
		return Result{}, denied()
	}
	c := invocation{router: r, target: saved.panel.target, access: access, purpose: libraryPanel}
	if action == "GetLifecycleImpactPage" {
		if dispatched || saved.panel.action != "LifecycleCommit" || !now.Before(saved.expires) || !contracts.ConsoleCursor(input.Cursor) {
			return Result{}, denied()
		}
		args := panelArgs(saved.panel.producerID, nil)
		args.Query = map[string]string{"cursor": input.Cursor}
		page, _, failure := c.panelRead(ctx, identity, "get-lifecycle-plans-id", args, "")
		if failure != nil {
			return Result{}, failure
		}
		view, impact, valid := lifecyclePanelView(page, saved.panel)
		if !valid || sha256.Sum256(impact) != saved.panel.impactDigest {
			return Result{}, invalidToolResponse()
		}
		return panelResult(view), nil
	}
	if !dispatched {
		return Result{}, denied()
	}
	out, _, failure := c.panelRead(ctx, identity, "operation-outcome",
		Arguments{Params: map[string]string{"operation_id": saved.panel.producerID}}, "")
	if failure != nil {
		return Result{}, failure
	}
	state := panelString(out.data, "state")
	if out.data["operation_id"] != saved.panel.producerID || !slices.Contains([]string{"accepted", "pending", "reconciling", "completed", "failed"}, state) {
		return Result{}, invalidToolResponse()
	}
	view := map[string]any{"state": state}
	job := knownJob
	if state == "completed" {
		status, validStatus := panelDecimal(out.data["original_status"])
		if !validStatus || status != 200 && status != 202 {
			return Result{}, invalidToolResponse()
		}
		result, _ := out.data["result_metadata"].(map[string]any)
		receipt, resultJob, valid := panelMutationView(saved.panel, result)
		if !valid || knownJob != "" && knownJob != resultJob {
			return Result{}, invalidToolResponse()
		}
		job = resultJob
		view["result"] = receipt
		view["original_status"] = status
	} else if saved.panel.operation == "purge" && out.data["job_id"] != nil {
		outcomeJob := panelString(out.data, "job_id")
		if !contracts.ConsoleUUID(outcomeJob) || knownJob != "" && outcomeJob != knownJob {
			return Result{}, invalidToolResponse()
		}
		job = outcomeJob
	}
	if job != "" {
		progress, _, failure := c.panelRead(ctx, identity, "get-jobs-id", panelArgs(job, nil), "")
		if failure != nil {
			return Result{}, failure
		}
		projected := panelJob(progress.data, job)
		scope, _ := progress.data["scope"].(map[string]any)
		if projected == nil || saved.panel.operation != "purge" || progress.data["kind"] != "lifecycle" ||
			scope["purge_plan_id"] != saved.panel.producerID {
			return Result{}, invalidToolResponse()
		}
		value, present := progress.data["result"]
		if !present && (projected["state"] == "queued" || projected["state"] == "running") {
			// K2 omits progress before the worker's first result. Keep a
			// bound receipt pending until its Job progress can be validated.
			return panelResult(map[string]any{"state": "pending"}), nil
		}
		evidence, valid := value.(map[string]any)
		// K2 uses an empty string when no retry is scheduled.
		retryAt := evidence["next_retry_at"]
		if !valid || !contracts.ValidateHaeryongDefinition("purge_job_progress", evidence) || evidence["purge_plan_id"] != saved.panel.producerID ||
			retryAt != "" && !panelTime(retryAt) {
			return Result{}, invalidToolResponse()
		}
		projected["result"] = evidence
		view["job"] = projected
	}
	return panelResult(view), nil
}

func panelMutationView(panel *panelConfirmation, data map[string]any) (map[string]any, string, bool) {
	switch panel.action {
	case "LifecycleCommit":
		if !contracts.ValidateHaeryongDefinition("lifecycle_result", data) || data["operation_id"] != panel.producerID ||
			data["plan_id"] != panel.producerID || data["document_id"] != panel.documentID || !panelTime(data["trashed_at"]) {
			return nil, "", false
		}
		expected := "trash"
		if panel.operation == "purge" {
			expected = "purged"
		}
		job := panelString(data, "job_id")
		if data["lifecycle"] != expected && !(panel.operation == "purge" && data["lifecycle"] == "trash" && job != "") ||
			(panel.operation == "purge" || job != "") && !contracts.ConsoleUUID(job) {
			return nil, "", false
		}
		return selectPanelFields(data, "plan_id document_id lifecycle previous_lifecycle trashed_at revision changed job_id"), job, true
	case "DeleteNote":
		anchor, _ := data["anchor"].(map[string]any)
		valid := contracts.ValidateHaeryongDefinition("annotation_view", data) && data["action"] == "delete" &&
			data["annotation_id"] == panel.annotationID && data["document_id"] == panel.documentID &&
			data["operation_id"] == panel.producerID && anchor["version_id"] == panel.versionID && data["deleted_at"] != nil && panelTime(data["deleted_at"])
		return selectPanelFields(data, "annotation_id document_id deleted_at revision"), "", valid
	case "ConfigurationCommit":
		valid := safeConfigurationImpact(data["impact"], "")
		return selectPanelFields(data, "config_revision plan_id"), "", valid && data["plan_id"] == panel.producerID &&
			positivePanelInteger(data["config_revision"])
	}
	return nil, "", false
}

func lifecyclePanelView(native panelNative, saved *panelConfirmation) (map[string]any, json.RawMessage, bool) {
	data := native.data
	impact, valid := panelImpact(native, false)
	if !valid || !contracts.ConsoleUUID(saved.producerID) || data["document_id"] != saved.documentID ||
		data["plan_id"] != saved.producerID || data["operation"] != saved.operation || data["state"] != "open" ||
		data["expected_revision"] != saved.revision || data["config_revision"] != saved.configRev ||
		!validPanelCursor(data["next_cursor"]) || !panelTime(data["expires_at"]) {
		return nil, nil, false
	}
	items := []map[string]any{}
	for _, item := range data["items"].([]any) {
		row := item.(map[string]any)
		kind := panelString(row, "kind")
		id := panelString(row, "id")
		if !validLifecycleItemID(kind, id) {
			return nil, nil, false
		}
		items = append(items, selectPanelFields(row, "kind id revision"))
	}
	view := selectPanelFields(data, "operation from_lifecycle to_lifecycle expires_at next_cursor")
	view["impact_json"], view["items"] = string(impact), items
	return view, impact, true
}

func validLifecycleItemID(kind, id string) bool {
	if id == "" || strings.HasPrefix(id, "/") {
		return false
	}
	switch kind {
	case "page_position":
		principal, rest, ok := strings.Cut(id, "/")
		if !ok || !contracts.ConsoleToken(principal, 128) {
			return false
		}
		versionID, pagePath, ok := strings.Cut(rest, "/")
		if !ok || !contracts.ConsoleUUID(versionID) {
			return false
		}
		return pagePath != "" && utf8.ValidString(pagePath) && contracts.LibraryPage(pagePath)
	case "incoming":
		base, refID, ok := strings.Cut(id, "/")
		return ok && contracts.ConsoleUUID(base) && contracts.ConsoleToken(refID, 128)
	case "annotation_history":
		base, rev, ok := strings.Cut(id, "/")
		return ok && contracts.ConsoleUUID(base) && decimalDigits(rev)
	case "reading_position", "review", "revisit", "reader_preference":
		base, target, composite := strings.Cut(id, "/")
		if !composite {
			return contracts.ConsoleUUID(id)
		}
		return contracts.ConsoleToken(base, 128) && contracts.ConsoleUUID(target)
	default:
		return contracts.ConsoleUUID(id) || contracts.ConsoleToken(id, 128)
	}
}

func panelImpact(native panelNative, configuration bool) (json.RawMessage, bool) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(native.raw, &raw); err != nil {
		return nil, false
	}
	impact, ok := native.data["impact"].(map[string]any)
	if !ok {
		return nil, false
	}
	if configuration {
		return raw["impact"], safeConfigurationImpact(impact, "")
	}
	for key, value := range impact {
		if _, ok := value.(json.Number); !ok || !contracts.ConsoleToken(key, 96) || !contracts.ConsoleText(key) {
			return nil, false
		}
	}
	return raw["impact"], true
}

func safeConfigurationImpact(value any, path string) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if !contracts.ConsoleToken(key, 96) || !contracts.ConsoleText(key) {
				return false
			}
			if !safeConfigurationImpact(item, path+"/"+key) {
				return false
			}
		}
	case []any:
		for _, item := range v {
			if !safeConfigurationImpact(item, path) {
				return false
			}
		}
	case string:
		parts := strings.SplitN(path, "/", 4)
		if len(parts) == 4 && parts[0] == "" && (parts[2] == "before" || parts[2] == "after") {
			switch parts[1] + "/" + parts[3] {
			case "exposure/management_origin":
				return strings.HasPrefix(v, "https://") && contracts.ValidLibraryOrigin(v)
			case "exposure/configured_local_endpoint", "exposure/local_forwarding_endpoint":
				return configurationLoopbackOrigin(v)
			case "shell_origins/origin":
				return contracts.ValidLibraryOrigin(v)
			case "shell_origins/reader_route_template":
				return v == contracts.LibraryLogicalPrefix+"{document_id}/{version_id}"
			}
		}
		return !strings.Contains(v, "://") && contracts.ConsoleText(v)
	case nil, bool, json.Number:
	default:
		return false
	}
	return true
}

func configurationLoopbackOrigin(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Hostname() == "127.0.0.1" && u.Port() != "" && contracts.ValidLibraryOrigin(value)
}

var panelRetentionDuration = regexp.MustCompile(`^(indefinite|[1-9][0-9]*[smhdw])$`)

func validPanelRetention(value map[string]any) bool {
	if len(value) != 5 {
		return false
	}
	for _, key := range []string{"trash", "backups", "completed_job_detail", "diagnostic_data"} {
		v := panelString(value, key)
		if len(v) > 32 || !panelRetentionDuration.MatchString(v) {
			return false
		}
	}
	_, ok := value["auto_purge_enabled"].(bool)
	return ok
}

func panelString(data map[string]any, field string) string {
	value, _ := data[field].(string)
	return value
}

func panelTime(value any) bool {
	if value == nil {
		return true
	}
	s, ok := value.(string)
	_, err := time.Parse(time.RFC3339Nano, s)
	return ok && err == nil
}

func positivePanelInteger(value any) bool {
	n, _ := value.(json.Number)
	number, err := n.Int64()
	return err == nil && number > 0
}

func validPanelCursor(value any) bool {
	cursor, ok := value.(string)
	return value == nil || ok && contracts.ConsoleCursor(cursor)
}

func selectPanelFields(input map[string]any, fields string) map[string]any {
	out := make(map[string]any)
	for _, key := range strings.Fields(fields) {
		if value, ok := input[key]; ok {
			out[key] = value
		}
	}
	return out
}

func panelJob(input map[string]any, id string) map[string]any {
	if input["job_id"] != id || !slices.Contains([]string{"queued", "running", "paused", "interrupted", "reconciling", "cancelling", "completed", "failed", "cancelled"}, panelString(input, "state")) {
		return nil
	}
	out := selectPanelFields(input, "job_id state")
	if value, ok := input["cancel_requested"].(bool); ok {
		out["cancel_requested"] = value
	}
	return out
}
