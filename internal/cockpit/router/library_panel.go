package router

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
)

type LibraryPanelRequest struct {
	Workspace      string         `json:"workspace"`
	Document       string         `json:"document_id"`
	Annotation     string         `json:"annotation_id"`
	Operation      string         `json:"operation"`
	Cursor         string         `json:"cursor"`
	Reference      string         `json:"reference"`
	Confirmed      *bool          `json:"confirmed"`
	ConfigRevision int64          `json:"config_revision"`
	Retention      PanelRetention `json:"retention"`
}

type PanelRetention struct {
	Trash         string `json:"trash"`
	Backups       string `json:"backups"`
	CompletedJobs string `json:"completed_job_detail"`
	Diagnostics   string `json:"diagnostic_data"`
	AutoPurge     *bool  `json:"auto_purge_enabled"`
}

type LibraryPanelCapabilities struct {
	Lifecycle             bool `json:"lifecycle"`
	Purge                 bool `json:"purge"`
	NoteDelete            bool `json:"note_delete"`
	AdminConfig           bool `json:"admin_config"`
	NativeImport          bool `json:"native_import"`
	NativeSave            bool `json:"native_save"`
	NativePickerAvailable bool `json:"native_picker_available"`
}

var panelOperations = map[string]Policy{
	"get-trash":                 {RemoteClass: "read", QueryFields: []string{"cursor", "limit", "project_id"}},
	"lifecycle-plan-create":     {RemoteClass: "action", BodyFields: []string{"operation", "expected_revision"}},
	"get-lifecycle-plans-id":    {RemoteClass: "read", QueryFields: []string{"cursor", "limit"}},
	"lifecycle-plan-commit":     {RemoteClass: "destructive", BodyFields: []string{"plan_id", "expected_revision", "confirmed"}},
	"delete-annotations-id":     {RemoteClass: "destructive"},
	"configuration-plan-create": {BodyFields: []string{"scope", "expected_config_revision", "changes"}},
	"configuration-plan-commit": {BodyFields: []string{"expected_config_revision", "confirmed"}},
	"post-uploads":              {BodyFields: []string{"purpose", "input_mode", "target"}},
	"get-uploads-id":            {},
	"get-uploads-id-ranges":     {QueryFields: []string{"path", "cursor"}},
	"post-uploads-id-complete":  {BodyFields: []string{"checkpoint"}},
	"post-uploads-id-abandon":   {},
	"post-imports":              {BodyFields: []string{"upload_id", "document_id", "project_id", "metadata"}},
}

var panelReadOperations = map[string]Policy{
	"get-annotations-id":  {RemoteClass: "read"},
	"operation-outcome":   {RemoteClass: "read"},
	"get-jobs-id":         {RemoteClass: "read"},
	"post-jobs-id-cancel": {RemoteClass: "action"},
}

func libraryPanelOnly(id string) bool {
	// The earlier generic streaming upload remains available with its own
	// policy. Panel control operations and confirmations have a separate API.
	if _, ok := panelOperations[id]; ok {
		return true
	}
	return slices.Contains([]string{"post-projects", "post-retention-reconcile-clock",
		"post-versions-id-indexes-rebuild", "post-versions-id-source-observations"}, id)
}

func (r *Router) panelTarget(ctx context.Context, access Access, workspace string) (invocation, *Failure) {
	if access.Ingress != Desktop && access.Ingress != Remote {
		return invocation{}, denied()
	}
	c, failure := r.consoleTarget(ctx, access, workspace)
	c.purpose = libraryPanel
	return c, failure
}

func (c invocation) panelOperation(id string) (contracts.Operation, Policy, *Failure) {
	policy, own := panelOperations[id]
	if !own {
		policy, own = panelReadOperations[id]
	}
	if !own {
		return c.operation(id)
	}
	c.target.Policies = map[string]Policy{id: policy}
	return c.operation(id)
}

func (c invocation) panelPermits(ids ...string) bool {
	for _, id := range ids {
		op, _, failure := c.panelOperation(id)
		if failure != nil || op.Cost != "" || op.Blocking || op.PrincipalBound {
			return false
		}
	}
	return true
}

func (r *Router) LibraryPanel(ctx context.Context, access Access, action string, input LibraryPanelRequest, importPicker, savePicker bool) (Result, *Failure) {
	if access.Ingress != Desktop && access.Ingress != Remote {
		return Result{}, denied()
	}
	if strings.Contains(action, "Configuration") && access.Ingress != Desktop {
		return Result{}, denied()
	}
	identity, failure := access.identity(ctx)
	if failure != nil {
		return Result{}, panelUnauthenticated()
	}
	switch action {
	case "LifecyclePlan", "LifecycleCommit", "NoteDeletePreview", "DeleteNote", "ConfigurationPlan", "ConfigurationCommit":
		if identity.StepUpAt.IsZero() {
			return Result{}, stepUpRequired()
		}
	}
	switch action {
	case "LifecycleCommit", "DeleteNote", "ConfigurationCommit":
		return r.panelCommit(ctx, access, identity, action, input)
	case "GetLifecycleImpactPage", "GetMutationOutcome", "GetConfigurationOutcome":
		return r.panelRecover(ctx, access, identity, action, input)
	}
	c, failure := r.panelTarget(ctx, access, input.Workspace)
	if failure != nil {
		return Result{}, failure
	}
	switch action {
	case "GetBootstrap":
		lifecycle := c.panelPermits("get-trash", "lifecycle-plan-create", "get-lifecycle-plans-id", "lifecycle-plan-commit", "operation-outcome")
		info := LibraryPanelCapabilities{
			Lifecycle: lifecycle, Purge: lifecycle && c.target.Service.HasCapability("features.purge"),
			NoteDelete: c.panelPermits("get-annotations-id", "delete-annotations-id", "operation-outcome"),
		}
		if access.Ingress == Desktop {
			info.AdminConfig = c.panelPermits("get-configuration", "configuration-plan-create", "configuration-plan-commit", "operation-outcome")
			info.NativePickerAvailable = importPicker || savePicker
			info.NativeImport = importPicker && c.nativeImportAllowed()
			file := c
			file.purpose = download
			info.NativeSave = savePicker && c.panelPermits("library-files") && file.panelPermits("library-file")
		}
		return panelResult(info), nil
	case "GetTrash":
		return c.panelTrash(ctx, identity, input.Cursor)
	case "GetConfiguration":
		native, _, failure := c.panelRead(ctx, identity, "get-configuration", Arguments{}, "")
		if failure != nil {
			return Result{}, failure
		}
		config, _ := native.data["configuration"].(map[string]any)
		retention, _ := config["retention"].(map[string]any)
		if !validPanelRetention(retention) || !positivePanelInteger(native.data["config_revision"]) {
			return Result{}, invalidToolResponse()
		}
		return panelResult(map[string]any{"config_revision": native.data["config_revision"], "retention": retention}), nil
	case "LifecyclePlan", "NoteDeletePreview", "ConfigurationPlan":
		return c.panelPreview(ctx, identity, action, input)
	default:
		return Result{}, invalid()
	}
}

func panelUnauthenticated() *Failure { return fail(401, "UNAUTHENTICATED", contracts.ActionDenied) }
func stepUpRequired() *Failure       { return fail(403, "STEP_UP_REQUIRED", contracts.ActionDenied) }

func panelResult(data any) Result {
	raw, _ := json.Marshal(data)
	return Result{Status: http.StatusOK, Data: raw}
}

func panelArgs(id string, body any) Arguments {
	args := Arguments{}
	if id != "" {
		args.Params = map[string]string{"id": id}
	}
	if body != nil {
		args.Body, _ = json.Marshal(body)
	}
	return args
}

type panelNative struct {
	data   map[string]any
	raw    json.RawMessage
	header http.Header
	status int
}

func (c invocation) panelWire(id string, args Arguments, key string) (contracts.Operation, serviceclient.Request, *Failure) {
	op, policy, failure := c.panelOperation(id)
	if failure != nil {
		return op, serviceclient.Request{}, failure
	}
	if !c.panelPermits(id) {
		return op, serviceclient.Request{}, denied()
	}
	if op.Idempotency != "key-optional" || key != "" {
		if _, failure := keyFor(op, key); failure != nil {
			return op, serviceclient.Request{}, failure
		}
	}
	if !panelRequestValid(id, args.Body) {
		return op, serviceclient.Request{}, invalid()
	}
	wire, failure := c.wire(op, policy, Input{Request: Request{Arguments: args}}, make(http.Header))
	return op, wire, failure
}

func panelRequestValid(id string, raw json.RawMessage) bool {
	switch id {
	case "lifecycle-plan-create", "lifecycle-plan-commit", "post-uploads", "post-uploads-id-complete", "post-imports":
		body, err := contracts.RequestObject(raw)
		return err == nil && contracts.ValidateHaeryongPanelRequest(id, body)
	}
	return true
}

// panelHandoff checks live registration, the same socket/peer binding and
// current session at the dispatch boundary. A successful callback owns the send.
func (c invocation) panelHandoff(ctx context.Context, initial Identity, op contracts.Operation, wire *serviceclient.Request, key string, grant bool, enter func(Identity) *Failure) *Failure {
	if ctx.Err() != nil {
		return panelUnauthenticated()
	}
	if c.target.CurrentRegistration != nil && !c.target.CurrentRegistration() ||
		c.target.CurrentWorkspace != nil && !c.target.CurrentWorkspace(ctx, initial.SubjectID) ||
		c.target.Service.VerifyBinding() != nil {
		return denied()
	}
	failure := panelUnauthenticated()
	handoff := func(fresh Identity) {
		if ctx.Err() != nil || fresh.PrincipalRef != initial.PrincipalRef || fresh.SubjectID != initial.SubjectID {
			return
		}
		if grant && !fresh.hasStepUp() {
			failure = stepUpRequired()
			return
		}
		if enter != nil {
			if failure = enter(fresh); failure != nil {
				return
			}
		}
		for name, values := range c.trusted(fresh, key) {
			wire.TrustedHeader[name] = values
		}
		failure = nil
	}
	if c.access.Handoff != nil {
		if err := c.access.Handoff(ctx, handoff); err != nil {
			return panelUnauthenticated()
		}
	} else if fresh, bad := c.access.identity(ctx); bad == nil {
		handoff(fresh)
	}
	return failure
}

func (i Identity) hasStepUp() bool {
	return !i.StepUpAt.IsZero() && (i.StepUpValid == nil || i.StepUpValid())
}

func (c invocation) panelSend(ctx context.Context, op contracts.Operation, wire serviceclient.Request, mutation bool) (panelNative, *Failure) {
	response, err := c.target.Service.Do(ctx, op.ID, wire)
	if err != nil {
		if mutation {
			return panelNative{}, outcomeUnknown()
		}
		return panelNative{}, classify(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, serviceclient.MaxControlBytes+1))
	if err != nil || len(raw) > serviceclient.MaxControlBytes {
		if mutation {
			return panelNative{}, outcomeUnknown()
		}
		return panelNative{}, invalidToolResponse()
	}
	if response.StatusCode >= 400 {
		failure := invalidToolResponse()
		if response.StatusCode == http.StatusUnauthorized {
			failure = fail(503, "UNAVAILABLE", contracts.ActionUnavailable)
		} else if remote, ok := c.target.Service.ClassifyError(response.StatusCode, raw); ok && remote.Code != "UNKNOWN_TOOL_ERROR" {
			switch remote.Code {
			case "STALE_PLAN", "PRECONDITION_FAILED", "PRECONDITION_REQUIRED":
				remote.Class = contracts.ActionRefresh
			case "OPERATION_CONFLICT":
				remote.Class = contracts.ActionReconcile
			}
			failure = &Failure{Status: response.StatusCode, Error: remote}
		}
		return panelNative{}, failure
	}
	contentType := ""
	if len(response.ContentType) == 1 {
		contentType, _, _ = mime.ParseMediaType(response.ContentType[0])
	}
	data, native, err := contracts.DecodeHaeryongPanelData(response.StatusCode, raw)
	if contentType != "application/json" || len(response.ContentEncoding) != 0 || err != nil {
		if mutation {
			return panelNative{}, outcomeUnknown()
		}
		return panelNative{}, invalidToolResponse()
	}
	switch op.ID {
	case "library-document", "get-trash", "get-lifecycle-plans-id", "lifecycle-plan-create",
		"lifecycle-plan-commit", "get-annotations-id", "delete-annotations-id", "library-files", "post-imports":
		if !contracts.ValidateHaeryongPanelResponse(op.ID, data) {
			return panelNative{}, invalidToolResponse()
		}
	}
	return panelNative{data: data, raw: native, header: response.Header, status: response.StatusCode}, nil
}

func (c invocation) panelRead(ctx context.Context, identity Identity, id string, args Arguments, key string) (panelNative, contracts.Operation, *Failure) {
	op, wire, failure := c.panelWire(id, args, key)
	if failure != nil {
		return panelNative{}, op, failure
	}
	grant := id == "lifecycle-plan-create" || id == "configuration-plan-create"
	if failure = c.panelHandoff(ctx, identity, op, &wire, key, grant, nil); failure != nil {
		return panelNative{}, op, failure
	}
	native, failure := c.panelSend(ctx, op, wire, false)
	return native, op, failure
}

func (c invocation) nativeImportAllowed() bool {
	return c.panelPermits("post-uploads", "upload-entry-put", "get-uploads-id", "get-uploads-id-ranges",
		"post-uploads-id-complete", "post-uploads-id-abandon", "post-imports", "get-jobs-id", "post-jobs-id-cancel")
}

func (c invocation) panelTrash(ctx context.Context, identity Identity, cursor string) (Result, *Failure) {
	query := map[string]string{"limit": "50"}
	if cursor != "" {
		if !contracts.ConsoleCursor(cursor) {
			return Result{}, invalid()
		}
		query["cursor"] = cursor
	}
	native, _, failure := c.panelRead(ctx, identity, "get-trash", Arguments{Query: query}, "")
	if failure != nil {
		return Result{}, failure
	}
	rows := []map[string]any{}
	for _, value := range native.data["items"].([]any) {
		item := value.(map[string]any)
		if !contracts.ConsoleText(panelString(item, "title")) || !panelTime(item["purge_eligible_at"]) {
			return Result{}, invalidToolResponse()
		}
		rows = append(rows, selectPanelFields(item, "document_id title revision purge_eligible_at"))
	}
	if !validPanelCursor(native.data["next_cursor"]) {
		return Result{}, invalidToolResponse()
	}
	return panelResult(map[string]any{"items": rows, "next_cursor": native.data["next_cursor"]}), nil
}
