// Package router dispatches only registered cockpit operations.
package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
)

type Ingress string

const (
	Local          Ingress = "local"
	Desktop        Ingress = "desktop"
	DesktopLibrary Ingress = "desktop-library"
	Remote         Ingress = "remote"
)

type Identity struct {
	SubjectID    string
	PrincipalRef string
	StepUpAt     time.Time   // Zero unless the current session has valid step-up.
	StepUpValid  func() bool // Rechecks a captured grant without reacquiring the principal gate.
}

type Access struct {
	Ingress       Ingress
	ShellOrigin   string
	LibraryOrigin string // Exact server-owned HTTP origin, only set by the Library listener.
	Current       func(context.Context) (Identity, error)
	Handoff       func(context.Context, func(Identity)) error
}

type Arguments struct {
	Params  map[string]string `json:"params,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    json.RawMessage   `json:"body,omitempty"`
}

type Request struct {
	Tool         domain.ToolID         `json:"tool"`
	Operation    string                `json:"operation"`
	Workspace    string                `json:"workspace,omitempty"`
	WorktreeRef  string                `json:"worktree_ref,omitempty"`
	Arguments    Arguments             `json:"arguments,omitempty"`
	CLI          *clirunner.ReadParams `json:"cli,omitempty"`
	Key          string                `json:"key,omitempty"`
	Recover      bool                  `json:"recover,omitempty"`
	Confirmed    bool                  `json:"confirmed,omitempty"`
	Confirmation string                `json:"confirmation,omitempty"`
	Plan         *Arguments            `json:"plan,omitempty"`
}

type Input struct {
	Request
	Header        http.Header
	Stream        io.ReadCloser
	ContentLength *int64
	AbortUpload   func()
}

type Result struct {
	Library    *LibraryCapabilities `json:"library,omitempty"`
	Data       json.RawMessage      `json:"data,omitempty"`
	Page       *ReadPage            `json:"page,omitempty"`
	State      string               `json:"state,omitempty"`
	ObservedAt *time.Time           `json:"observed_at,omitempty"`
	// LocalIngress tells Mulgae views whether provider content may render here.
	LocalIngress *bool           `json:"local_ingress,omitempty"`
	Impact       json.RawMessage `json:"impact,omitempty"`
	Confirmation string          `json:"confirmation,omitempty"`
	Key          string          `json:"key,omitempty"`
	Header       http.Header     `json:"-"`
	Download     io.ReadCloser   `json:"-"`
	Status       int             `json:"-"`
	native       json.RawMessage
}

type ReadPage struct {
	NextCursor json.RawMessage `json:"next_cursor"`
}

type Failure struct {
	Status                int
	Error                 contracts.RemoteError
	Header                http.Header
	OpenNotDispatched     bool
	OriginalOpenFailed    bool
	RecoveredSession      string
	LeaseExpiresAt        string
	contractMismatch      bool
	rendererRemoteIngress bool
}

func fail(status int, code string, class contracts.ActionClass) *Failure {
	return &Failure{Status: status, Error: contracts.RemoteError{Code: code, Class: class}}
}

func invalid() *Failure {
	return fail(http.StatusBadRequest, "invalid_request", contracts.ActionFixRequest)
}
func denied() *Failure { return fail(http.StatusForbidden, "denied", contracts.ActionDenied) }
func incompatible() *Failure {
	return fail(http.StatusConflict, string(domain.ToolIncompatible), contracts.ActionIncompatible)
}

func classify(err error) *Failure {
	var overflow *clirunner.OutputOverflow
	var cadence *clirunner.CadenceError
	switch {
	case errors.As(err, &overflow):
		return fail(http.StatusBadGateway, "output_overflow", contracts.ActionOperatorRepair)
	case errors.As(err, &cadence):
		// Interface Set §6.8: inside the floor with no cached success.
		failure := fail(http.StatusTooManyRequests, "mulgae_cadence", contracts.ActionUnavailable)
		failure.Header = http.Header{"Retry-After": {strconv.Itoa(int(math.Ceil(max(cadence.RetryAfter, time.Second).Seconds())))}}
		return failure
	case errors.Is(err, contracts.ErrIncompatible):
		failure := incompatible()
		failure.contractMismatch = true
		return failure
	case errors.Is(err, contracts.ErrGaoriExcerptEvidence):
		return fail(http.StatusConflict, "excerpt_evidence_changed", contracts.ActionRefresh)
	case errors.Is(err, contracts.ErrRemoteProjection):
		return incompatible()
	case errors.Is(err, serviceclient.ErrUpstreamUnauthorized):
		return fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
	case errors.Is(err, serviceclient.ErrOperation), errors.Is(err, clirunner.ErrRead), errors.Is(err, clirunner.ErrTarget):
		return invalid()
	case errors.Is(err, serviceclient.ErrCredential), errors.Is(err, clirunner.ErrRemote), errors.Is(err, clirunner.ErrPurpose), errors.Is(err, clirunner.ErrDemand):
		return denied()
	default:
		return fail(http.StatusBadGateway, "unavailable", contracts.ActionUnavailable)
	}
}

// Policy is supplied by the reviewed Gul-side contract binding for this
// operation ID. RemoteClass names the independently approved §10 class.
type Policy struct {
	RemoteClass  string
	Requires     string
	QueryFields  []string
	BodyFields   []string
	ValidateBody func(map[string]any) bool
	// Scope binds operation arguments to an authorized workspace when the
	// target must be inferred from native resource parameters.
	Scope           func(context.Context, clirunner.Target, Arguments) bool
	ResponseSchemas []string
	RemoteFields    []string
	NativeOperation string
	DownloadName    string
	// BindPlan checks the native plan and binds its identity into the
	// proposed commit arguments. The browser receives impact and a ref.
	BindPlan        func(plan json.RawMessage, proposed Arguments) (Arguments, error)
	Replay          func(originalKey string, args Arguments) (Arguments, error)
	Outcome         func(originalKey string, recovered json.RawMessage) (Arguments, error)
	PrincipalHandle func(data json.RawMessage) (string, error)
}

type PrincipalOpen func(context.Context, string, serviceclient.Request, func(*serviceclient.Response) (string, error), func(string) error) error

type Target struct {
	Registration        domain.ToolRegistration
	Service             *serviceclient.Client
	Policies            map[string]Policy
	CLI                 *clirunner.Tool
	Workspace           clirunner.Target
	OpenPrincipal       PrincipalOpen
	OwnsPrincipal       func(context.Context, string) (bool, error)
	ClosePrincipal      func(context.Context, string, string) error
	ObserveIncompatible func()
	ObserveSanhoStatus  func(workspace string, worktree anchors.WorktreeBinding, marker string)
	// MulgaeRead serves Mulgae reads through the host store, which applies the
	// cadence floors, the receipt cache and shared flights (§15.2.4).
	MulgaeRead          func(context.Context, clirunner.Request) (clirunner.Result, error)
	CurrentRegistration func() bool
	CurrentWorkspace    func(context.Context, string) bool
	RemoteAIEnabled     func() bool
	WatchLibrary        func(context.Context, Access, string, string, func(string) error) error
}

type Resolver func(ctx context.Context, tool domain.ToolID, workspace string, remote bool) (Target, error)

// ReadFence is a value-type pre-read epoch snapshot captured before upstream
// I/O begins so passive correlation indexing cannot resurrect cleared state.
type ReadFence struct {
	ToolEpoch, WorkspaceEpoch, PodwayResetEpoch uint64
}

// ReadObservation carries one completed read's native payload to the host's
// passive correlation observer without coupling router to correlation.
type ReadObservation struct {
	Tool        domain.ToolID
	Operation   string
	WorkspaceID string
	WorktreeRef anchors.Ref
	Workspace   json.RawMessage
	NativeData  json.RawMessage
	Fence       ReadFence
}

type Router struct {
	resolve              Resolver
	resolveRenderProxy   func(ctx context.Context, subjectID, principalRef, workspace string, remote bool) (Target, error)
	usageSnapshot        Resolver
	now                  func() time.Time
	worktree             ResolveWorktree
	worktrees            ListWorktrees
	workspaceRefs        ListWorkspaceRefs
	beginRead            func(domain.ToolID, string) ReadFence
	observeRead          func(ReadObservation)
	contexts             map[string]stagedContext
	renderLeases         map[renderContextKey]time.Time
	renderBindings       map[renderContextKey]*renderBinding
	renderTokens         map[string]*renderTokenBinding
	renderOpenKeys       map[renderOpenKey]renderOpenRecord
	renderOpening        int
	mu                   sync.Mutex
	confirmations        map[string]confirmation
	refreshUntil         time.Time
	refreshActive        bool
	lastUsage            usageSnapshot
	consoleAttempts      map[consoleKey]*consoleAttempt
	managerAttempts      map[consoleKey]*managerAttempt
	archivePages         *domain.PageTokens
	haepariPages         *domain.PageTokens // Separate capacity from the Podway archive store.
	allowSyntheticSorage bool
}

func New(resolve Resolver) *Router {
	return &Router{resolve: resolve, now: time.Now, confirmations: make(map[string]confirmation), contexts: make(map[string]stagedContext),
		renderLeases: make(map[renderContextKey]time.Time), renderTokens: make(map[string]*renderTokenBinding),
		renderOpenKeys: make(map[renderOpenKey]renderOpenRecord),
		archivePages:   domain.NewPageTokens(), haepariPages: domain.NewPageTokens()}
}

// WithRenderProxyResolver configures the unauthenticated proxy resolver used by
// AuthorizeRenderProxy and ResolveRenderLoader when verifying live Haeryong
// bindings without a user cookie or desktop Library grant on iframe subrequests.
func (r *Router) WithRenderProxyResolver(fn func(ctx context.Context, subjectID, principalRef, workspace string, remote bool) (Target, error)) *Router {
	r.resolveRenderProxy = fn
	return r
}

// WithReadObserver installs pre-read fence capture and post-read passive
// observation callbacks for host-owned correlation indexing.
func (r *Router) WithReadObserver(begin func(domain.ToolID, string) ReadFence, observe func(ReadObservation)) *Router {
	r.beginRead = begin
	r.observeRead = observe
	return r
}

func (r *Router) startReadFence(tool domain.ToolID, workspaceID string) ReadFence {
	if r == nil || r.beginRead == nil {
		return ReadFence{}
	}
	return r.beginRead(tool, workspaceID)
}

func (r *Router) emitReadObservation(obs ReadObservation) {
	if r == nil || r.observeRead == nil || len(obs.NativeData) == 0 {
		return
	}
	r.observeRead(obs)
}

// ConfigureUsage is called before serving requests. The snapshot resolver
// observes the registration without probing the binary.
func (r *Router) ConfigureUsage(snapshot Resolver, now func() time.Time) {
	r.usageSnapshot = snapshot
	if now != nil {
		r.now = now
	}
}

type purpose uint8

const (
	invoke purpose = iota
	download
	background
	console
	libraryPanel
)

func (r *Router) Invoke(ctx context.Context, access Access, input Input) (Result, *Failure) {
	return r.route(ctx, access, input, invoke)
}

func (r *Router) Download(ctx context.Context, access Access, input Input) (Result, *Failure) {
	return r.route(ctx, access, input, download)
}

// Read is for server-owned background reads.
func (r *Router) Read(ctx context.Context, access Access, input Input) (Result, *Failure) {
	return r.route(ctx, access, input, background)
}

func (r *Router) route(ctx context.Context, access Access, input Input, why purpose) (_ Result, failure *Failure) {
	if r == nil || r.resolve == nil || input.Tool == domain.ToolDolgorae || !slices.Contains(domain.ToolIDs(), input.Tool) {
		return Result{}, denied()
	}
	if access.Ingress != Local && access.Ingress != Desktop && access.Ingress != Remote {
		return Result{}, denied()
	}
	identity, failure := access.identity(ctx)
	if failure != nil {
		return Result{}, failure
	}
	remote := access.Ingress == Remote
	if input.Tool == domain.ToolGaebokchi {
		if why != invoke {
			return Result{}, denied()
		}
		if !UsageInvoke(input) {
			return Result{}, invalid()
		}
		return r.usage(ctx, access, identity, input.Operation)
	}
	if input.Tool == domain.ToolSanho {
		if why != invoke || input.Operation == "version" || input.Operation == "state --all" {
			return Result{}, denied()
		}
		if input.Workspace == "" || contracts.SanhoReadSchema(input.Operation) == "" || !validCLIReadInput(input) {
			return Result{}, invalid()
		}
	}
	if input.Tool == domain.ToolGaori {
		if input.Operation == contracts.GaoriConfigCheckID {
			return Result{}, denied()
		}
		if input.Workspace == "" {
			return Result{}, invalid()
		}
	}
	if input.Tool == domain.ToolHaeryong {
		if consoleOnlyOperation(input.Operation) || libraryPanelOnly(input.Operation) {
			return Result{}, denied()
		}
		switch input.Operation {
		case "get-configuration", "head-configuration":
			if access.Ingress != Desktop {
				return Result{}, denied()
			}
		case "context-create", "get-contexts-id":
			return Result{}, denied()
		}
	}
	if input.Tool == domain.ToolMulgae && (input.Workspace == "" || input.WorktreeRef != "") {
		// Mulgae reads one Workspace project root; Gul supplies the root.
		return Result{}, invalid()
	}
	if input.Tool == domain.ToolHaepari && (input.Workspace != "" || input.WorktreeRef != "") {
		// Haepari observations are installation-wide; no Workspace scope applies.
		return Result{}, invalid()
	}
	if input.Tool == domain.ToolSorage && !r.allowSyntheticSorage {
		if !sorageAdmittedOperation(input.Operation) {
			return Result{}, denied()
		}
	}
	if remote && macOnlyCLIRead(input.Tool, input.Operation) {
		return Result{}, denied()
	}
	var target Target
	var err error
	if input.WorktreeRef == "" {
		target, err = r.resolve(ctx, input.Tool, input.Workspace, remote)
	} else {
		ref, parseErr := anchors.ParseWorktreeRef(input.WorktreeRef)
		if parseErr != nil || !WorktreeTools(input.Tool) || why != invoke || input.Workspace == "" || r.worktree == nil {
			return Result{}, invalid()
		}
		target, err = r.worktree(ctx, input.Tool, input.Workspace, ref, remote)
	}
	if err != nil {
		if input.Tool == domain.ToolSanho && errors.Is(err, ErrSanhoSubdirectory) {
			return Result{State: "empty"}, nil
		}
		return Result{}, classify(err)
	}
	reg := target.Registration
	if reg.ID != input.Tool || !reg.Enabled || remote && !reg.Remote ||
		target.Workspace.WorkspaceID != input.Workspace ||
		len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, input.Workspace) {
		return Result{}, denied()
	}
	if target.ObserveIncompatible != nil {
		defer func() {
			if failure != nil && failure.contractMismatch {
				target.ObserveIncompatible()
			}
		}()
	}
	if target.Service == nil {
		return r.readCLI(ctx, target, input, access, identity, why)
	}
	if input.CLI != nil || input.WorktreeRef != "" || input.Operation == "" {
		return Result{}, invalid()
	}
	call := invocation{router: r, target: target, access: access, purpose: why}
	switch {
	case input.Plan != nil:
		return call.plan(ctx, identity, input)
	case input.Confirmation != "":
		return call.commit(ctx, identity, input)
	default:
		return call.execute(ctx, input, false)
	}
}

// These native reads stay on the Mac even if a newer handshake marks them
// remote. Apply the ceiling before resolution can start a CLI handshake.
func macOnlyCLIRead(tool domain.ToolID, id string) bool {
	switch tool {
	case domain.ToolMulgae:
		return id == "read-finding" || id == "read-report"
	case domain.ToolPodway:
		return id == "history item"
	default:
		return false
	}
}

func validCLIReadInput(input Input) bool {
	return input.Plan == nil && !input.Confirmed && input.Confirmation == "" && !input.Recover &&
		input.Key == "" && input.Stream == nil && input.Arguments.empty() &&
		(input.Operation != "" || input.Tool == domain.ToolGaebokchi)
}

func (r *Router) readCLI(ctx context.Context, target Target, input Input, access Access, identity Identity, why purpose) (Result, *Failure) {
	remote := access.Ingress == Remote
	if target.CLI == nil {
		return Result{}, fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
	}
	if why == download || !validCLIReadInput(input) {
		return Result{}, invalid()
	}
	params := clirunner.ReadParams{}
	if input.CLI != nil {
		params = *input.CLI
	}
	mode := clirunner.PurposeUserRequest
	if why == background {
		mode = clirunner.PurposePoll
	}
	workspace := target.Workspace
	if target.CLI.Targetless(input.Operation) {
		if input.WorktreeRef != "" {
			return Result{}, invalid()
		}
		workspace = clirunner.Target{}
	}
	var archiveBinding domain.PageBinding
	if input.Tool == domain.ToolPodway && input.Operation == "archive list" {
		root := workspace.Git.RootID
		archiveBinding = domain.PageBinding{
			SourceIdentity: fmt.Sprintf("%q %q %q %q %d:%d", access.Ingress, workspace.WorkspaceID,
				target.Registration.Pin.Value, workspace.Root, root.Device, root.Inode),
			AccountID: identity.SubjectID, SessionID: identity.PrincipalRef,
			Query: domain.PodwayArchiveQuery, ProjectionVersion: 3,
		}
		if params.Cursor != "" {
			page, err := r.archivePages.Resolve(archiveBinding, params.Cursor, time.Now())
			if err != nil {
				return Result{}, fail(http.StatusBadRequest, "archive_cursor_invalid", contracts.ActionRefresh)
			}
			params.Cursor = page.Position.ProviderCursor
		}
	}
	request := clirunner.Request{ReadID: input.Operation, Params: params, Target: workspace, Remote: remote, Purpose: mode}
	if why == invoke && (WorktreeTools(input.Tool) || input.Tool == domain.ToolMulgae) && target.Workspace.WorkspaceID != "" {
		request.Authorize = func(ctx context.Context) bool {
			current, failure := access.identity(ctx)
			return failure == nil && current.SubjectID == identity.SubjectID && current.PrincipalRef == identity.PrincipalRef &&
				(target.CurrentRegistration == nil || target.CurrentRegistration()) &&
				(target.CurrentWorkspace == nil || target.CurrentWorkspace(ctx, identity.SubjectID))
		}
	}
	read := func(ctx context.Context, req clirunner.Request) (clirunner.Result, error) {
		return target.CLI.Read(ctx, req, clirunner.Snapshot{})
	}
	if input.Tool == domain.ToolMulgae {
		if target.MulgaeRead == nil {
			return Result{}, fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
		}
		read = target.MulgaeRead
	}
	fence := r.startReadFence(input.Tool, workspace.WorkspaceID)
	out, err := read(ctx, request)
	if err != nil {
		return Result{}, classify(err)
	}
	if failure, ok := out.Read.Failure(); ok {
		if input.Tool == domain.ToolSanho && failure.Code == "not_in_workspace" {
			if input.Operation == "status" && target.ObserveSanhoStatus != nil {
				target.ObserveSanhoStatus(workspace.WorkspaceID, workspace.Git, "empty")
			}
			return Result{State: "empty"}, nil
		}
		status := http.StatusBadGateway
		if input.Tool == domain.ToolGaori {
			switch {
			case failure.Class == contracts.ActionEmpty && failure.Code == "config_not_found":
				return Result{State: "empty"}, nil
			case failure.Class == contracts.ActionRefresh && failure.Code == "attempt_mismatch":
				status = http.StatusConflict
			case failure.Class == contracts.ActionRefresh && failure.Code == "cursor_invalid":
				status = http.StatusBadRequest
			}
		}
		return Result{}, &Failure{Status: status, Error: failure}
	}
	data, err := contracts.ProjectCLIRead(out.Read, remote)
	if err != nil {
		return Result{}, classify(err)
	}
	r.emitReadObservation(ReadObservation{
		Tool:        input.Tool,
		Operation:   input.Operation,
		WorkspaceID: workspace.WorkspaceID,
		WorktreeRef: anchors.Ref(input.WorktreeRef),
		Workspace:   out.Read.LocalWorkspace(),
		NativeData:  out.Read.LocalData(),
		Fence:       fence,
	})
	result := Result{Data: data}
	if input.Tool == domain.ToolSanho {
		result.ObservedAt = new(out.Snapshot.FetchedAt.UTC())
		if input.Operation == "status" && target.ObserveSanhoStatus != nil {
			target.ObserveSanhoStatus(workspace.WorkspaceID, workspace.Git, "current:"+out.Read.Metadata().Revision)
		}
	}
	if archiveBinding.Query == domain.PodwayArchiveQuery {
		meta := out.Read.Metadata()
		if meta.Schema == contracts.PodwayArchiveListV3 && string(meta.NextCursor) != "null" {
			var native string
			if err := json.Unmarshal(meta.NextCursor, &native); err != nil || native == "" {
				return Result{}, classify(contracts.ErrIncompatible)
			}
			now := time.Now()
			cursor, err := r.archivePages.Issue(domain.PageScope{PageBinding: archiveBinding, SnapshotID: meta.Revision},
				domain.PagePosition{ProviderCursor: native}, now, now.Add(10*time.Minute))
			if err != nil {
				return Result{}, fail(http.StatusServiceUnavailable, "archive_cursor_unavailable", contracts.ActionUnavailable)
			}
			result.Page = &ReadPage{NextCursor: json.RawMessage(strconv.Quote(cursor))}
		}
	}
	if input.Tool == domain.ToolMulgae {
		// The native cursor passed the decode-time safety checks.
		if cursor := out.Read.Metadata().NextCursor; len(cursor) != 0 && slices.Contains([]string{"runs list", "inspect", "findings"}, input.Operation) {
			result.Page = &ReadPage{NextCursor: cursor}
		}
		result.ObservedAt = new(out.Snapshot.FetchedAt.UTC())
		result.LocalIngress = new(access.Ingress == Local || access.Ingress == Desktop)
	}
	if input.Tool == domain.ToolGaori {
		if input.Operation == "runs list" {
			if cursor := out.Read.Metadata().NextCursor; len(cursor) != 0 {
				result.Page = &ReadPage{NextCursor: cursor}
			}
		}
		if input.Operation == "runs list" || input.Operation == "runs show" {
			result.ObservedAt = new(out.Snapshot.FetchedAt.UTC())
		}
	}
	return result, nil
}

type invocation struct {
	router  *Router
	target  Target
	access  Access
	purpose purpose
}

func (c invocation) inScope(ctx context.Context, policy Policy, args Arguments) bool {
	if policy.Scope != nil {
		return policy.Scope(ctx, c.target.Workspace, args)
	}
	return len(c.target.Registration.WorkspaceIDs) == 0
}

func (c invocation) operation(id string) (contracts.Operation, Policy, *Failure) {
	op, found := c.target.Service.Operation(id)
	policy, bound := c.target.Policies[id]
	if c.target.Registration.ID == domain.ToolHaeryong &&
		slices.Contains([]string{
			serviceclient.RenderOpenPath, serviceclient.RenderRenewPath, serviceclient.RenderClosePath,
			serviceclient.DraftRenderOpenPath, serviceclient.DraftRenderRenewPath, serviceclient.DraftRenderClosePath,
			"/api/v1/contexts", "/api/v1/contexts/{id}",
		}, op.Path) {
		return op, policy, denied()
	}
	if c.target.Registration.ID == domain.ToolHaeryong && (op.Path == "/api/v1/configuration" || op.Class == "admin_config") && c.access.Ingress != Desktop {
		return op, policy, denied()
	}
	if !found || !bound || op.Blocking || op.PrincipalEnd || op.Class == "local_only" || op.Actor == "project" ||
		strings.HasPrefix(op.Path, "/local/v1/") || op.Path == "/local/v1" {
		return op, policy, denied()
	}
	if read, library := serviceclient.HaeryongLibraryReadByID(id); c.target.Registration.ID == domain.ToolHaeryong &&
		library && c.purpose != libraryPanel && !c.checkLibraryOperation(op, policy, read) {
		return op, policy, denied()
	}
	if (op.Requires != "" && !c.target.Service.HasCapability(op.Requires)) ||
		(policy.Requires != "" && !c.target.Service.HasCapability(policy.Requires)) {
		return op, policy, denied()
	}
	switch c.haeryongContent(op) {
	case haeryongChunk:
		if c.access.Ingress == Remote || c.purpose != invoke && c.purpose != libraryPanel || op.Confirm != nil {
			return op, policy, denied()
		}
		if op.Body != "stream" || op.Shape == nil || op.Response == "stream" || op.PrincipalBound {
			return op, policy, incompatible()
		}
	case haeryongFile:
		if c.purpose != download || op.Confirm != nil {
			return op, policy, denied()
		}
		if op.Response != "stream" || op.Body != "" && op.Body != "none" {
			return op, policy, incompatible()
		}
	}
	if c.access.Ingress == Remote && (c.target.Registration.ID == domain.ToolHaeryong &&
		(op.Response == "stream" && op.ID != "library-file" && op.ID != "get-drafts-id-file" ||
			op.Path == "/api/v1/configuration" ||
			op.Cost == "provider" && (op.Requires != "features.ai" || c.purpose != invoke ||
				c.target.RemoteAIEnabled == nil || !c.target.RemoteAIEnabled())) ||
		!remotePermitted(c.target.Registration.ID, op, policy)) {
		return op, policy, denied()
	}
	if c.purpose == background && (op.Class != "read" || op.Cost != "" || len(op.Effects) != 0 ||
		op.PrincipalBound || op.Method != http.MethodGet && op.Method != http.MethodHead ||
		c.target.Registration.ID == domain.ToolSanho) {
		return op, policy, denied()
	}
	if c.purpose == download {
		if op.Response != "stream" || policy.DownloadName == "" || op.Body == "stream" || op.PrincipalBound ||
			op.Class != "read" && op.Class != "read_with_effect" {
			return op, policy, denied()
		}
	} else if op.Response == "stream" || policy.DownloadName != "" {
		return op, policy, denied()
	}
	return op, policy, nil
}

type haeryongContent uint8

const (
	haeryongChunk haeryongContent = iota + 1
	haeryongFile
)

func (c invocation) haeryongContent(op contracts.Operation) haeryongContent {
	if c.target.Registration.ID != domain.ToolHaeryong {
		return 0
	}
	switch {
	case op.Method == http.MethodPut && op.Path == "/api/v1/uploads/{id}/entries":
		return haeryongChunk
	case op.Method == http.MethodGet && (op.Path == "/api/v1/versions/{id}/file" || op.Path == "/api/v1/drafts/{id}/file"):
		return haeryongFile
	}
	return 0
}

func remotePermitted(tool domain.ToolID, op contracts.Operation, policy Policy) bool {
	usageRefresh := tool == domain.ToolGaebokchi && op.Class == "read_with_effect"
	if op.Remote == nil || !*op.Remote || policy.RemoteClass != op.Class ||
		op.Cost == "provider" && tool != domain.ToolHaeryong ||
		slices.Contains(op.Effects, "provider-network") && !usageRefresh &&
			!(tool == domain.ToolHaeryong && op.Cost == "provider") {
		return false
	}
	switch tool {
	case domain.ToolSanho:
		return op.Class == "read"
	case domain.ToolHaepari, domain.ToolMulgae, domain.ToolGaori, domain.ToolPodway:
		return op.Class == "read"
	case domain.ToolGaebokchi:
		return op.Class == "read" || op.Class == "read_with_effect"
	case domain.ToolHaeryong:
		if op.Path == "/api/v1/contexts" || op.Path == "/api/v1/contexts/{id}" || op.Path == "/api/v1/configuration" {
			return false
		}
		fallthrough
	case domain.ToolSorage:
		return slices.Contains([]string{"read", "read_with_effect", "action", "destructive"}, op.Class)
	}
	return false
}

// UsageInvoke identifies the two global unary requests that use the read budget.
func UsageInvoke(input Input) bool {
	return input.Tool == domain.ToolGaebokchi && (input.Operation == "" || input.Operation == "snapshot") &&
		input.Workspace == "" && input.WorktreeRef == "" && validCLIReadInput(input) &&
		(input.CLI == nil || *input.CLI == (clirunner.ReadParams{}))
}

type usageSnapshot struct {
	clirunner.Snapshot
	registration  domain.ToolRegistration
	current       func() bool
	remoteAllowed bool
}

func (r *Router) usage(ctx context.Context, access Access, identity Identity, operation string) (_ Result, failure *Failure) {
	remote := access.Ingress == Remote
	if r.usageSnapshot == nil {
		return Result{}, usageUnavailable()
	}
	target, err := r.usageSnapshot(ctx, domain.ToolGaebokchi, "", remote)
	if err != nil {
		rejected := usageResolveFailure(err)
		// An observed transient probe failure can be retried explicitly when
		// the snapshot resolver still returns a current executable registration.
		if operation == "snapshot" || rejected.Status != http.StatusServiceUnavailable || target.Registration.ID == "" {
			return Result{}, rejected
		}
	}
	if !usageTargetAllowed(target, remote) {
		return Result{}, denied()
	}
	if operation != "snapshot" {
		at, release, failure := r.reserveRefresh(ctx, remote)
		if failure != nil {
			return Result{}, failure
		}
		defer release()
		target, err = r.resolve(ctx, domain.ToolGaebokchi, "", remote)
		if remote && usageTargetAllowed(target, remote) {
			r.mu.Lock()
			r.refreshUntil = at.Add(5 * time.Minute)
			r.mu.Unlock()
		}
		if err != nil {
			return Result{}, usageResolveFailure(err)
		}
	}
	reg := target.Registration
	current := func() bool {
		return usageTargetAllowed(target, remote) &&
			(target.CurrentRegistration == nil || target.CurrentRegistration())
	}
	if ctx.Err() != nil || !current() {
		return Result{}, denied()
	}
	previous, accessible := r.usageFor(reg, remote)
	if operation == "snapshot" {
		if !accessible {
			return Result{}, denied()
		}
		if previous.Data == nil {
			return Result{State: "empty"}, nil
		}
		return usageResult("ready", previous), nil
	}
	if target.CLI == nil {
		return Result{}, usageUnavailable()
	}
	if target.ObserveIncompatible != nil {
		defer func() {
			if failure != nil && failure.contractMismatch {
				target.ObserveIncompatible()
			}
		}()
	}
	out, err := target.CLI.Read(ctx, clirunner.Request{
		Remote: remote, Purpose: clirunner.PurposeUserRequest,
		Authorize: func(context.Context) bool {
			if ctx.Err() != nil {
				return false
			}
			session, failure := access.identity(ctx)
			return failure == nil && session.SubjectID == identity.SubjectID &&
				session.PrincipalRef == identity.PrincipalRef && current()
		},
	}, clirunner.Snapshot{})
	if !current() {
		return Result{}, denied()
	}
	switch {
	case errors.Is(err, clirunner.ErrTimeout):
		return usageResult("timeout", previous), nil
	case errors.Is(err, clirunner.ErrCancelled), out.Read.KeepSnapshot():
		return usageResult("cancelled", previous), nil
	case err != nil:
		return Result{}, classify(err)
	}
	if failure, ok := out.Read.Failure(); ok {
		return Result{}, &Failure{Status: http.StatusBadGateway, Error: failure}
	}
	// Both origins use the same DTO. Keep the projection's verified remote
	// read policy with the cached data when falling back to a local projection.
	data, err := out.ProjectRemote()
	remoteAllowed := err == nil
	if !remote && !remoteAllowed {
		data, err = contracts.ProjectCLIRead(out.Read, false)
	}
	if err != nil {
		return Result{}, classify(err)
	}
	snapshot := clirunner.Snapshot{Data: data, FetchedAt: out.Snapshot.FetchedAt}
	r.mu.Lock()
	r.lastUsage = usageSnapshot{Snapshot: snapshot, registration: reg.Clone(), current: target.CurrentRegistration, remoteAllowed: remoteAllowed}
	r.mu.Unlock()
	state := "ready"
	switch {
	case errors.Is(out.Interruption, context.DeadlineExceeded):
		state = "timeout"
	case errors.Is(out.Interruption, context.Canceled):
		state = "cancelled"
	}
	return usageResult(state, snapshot), nil
}

func usageTargetAllowed(target Target, remote bool) bool {
	reg := target.Registration
	return reg.ID == domain.ToolGaebokchi && reg.Enabled && (!remote || reg.Remote) &&
		target.Workspace == (clirunner.Target{})
}

func usageResolveFailure(err error) *Failure {
	switch {
	case errors.Is(err, contracts.ErrIncompatible), errors.Is(err, domain.ErrInvalidTool):
		return incompatible()
	case errors.Is(err, clirunner.ErrRemote):
		return denied()
	default:
		return usageUnavailable()
	}
}

func (r *Router) usageCooldown(ctx context.Context) *Failure {
	failure := fail(http.StatusTooManyRequests, "usage_cooldown", contracts.ActionUnavailable)
	if r.usageSnapshot == nil {
		return failure
	}
	target, err := r.usageSnapshot(ctx, domain.ToolGaebokchi, "", true)
	if errors.Is(err, clirunner.ErrRemote) || err == nil && (!target.Registration.Enabled || !target.Registration.Remote) {
		return denied()
	}
	previous, _ := r.usageFor(target.Registration, true)
	if err == nil && !previous.FetchedAt.IsZero() {
		failure.Header = make(http.Header)
		failure.Header.Set("X-Gul-Usage-Fetched-At", previous.FetchedAt.UTC().Format(time.RFC3339))
	}
	return failure
}

func usageUnavailable() *Failure {
	return fail(http.StatusServiceUnavailable, "unavailable", contracts.ActionUnavailable)
}

func usageResult(state string, snapshot clirunner.Snapshot) Result {
	result := Result{State: state, Data: slices.Clone(snapshot.Data)}
	if !snapshot.FetchedAt.IsZero() {
		result.ObservedAt = new(snapshot.FetchedAt.UTC())
	}
	return result
}

func (r *Router) usageFor(reg domain.ToolRegistration, remote bool) (snapshot clirunner.Snapshot, accessible bool) {
	r.mu.Lock()
	cached := r.lastUsage
	r.mu.Unlock()
	if !reflect.DeepEqual(cached.registration, reg) || cached.current != nil && !cached.current() {
		return clirunner.Snapshot{}, true
	}
	if remote && !cached.remoteAllowed {
		return clirunner.Snapshot{}, false
	}
	return cached.Snapshot, true
}

func (r *Router) reserveRefresh(ctx context.Context, remote bool) (time.Time, func(), *Failure) {
	r.mu.Lock()
	if r.refreshActive {
		r.mu.Unlock()
		return time.Time{}, nil, fail(http.StatusTooManyRequests, "busy", contracts.ActionUnavailable)
	}
	var at time.Time
	if remote {
		at = r.now()
		if at.Before(r.refreshUntil) {
			r.mu.Unlock()
			return time.Time{}, nil, r.usageCooldown(ctx)
		}
	}
	r.refreshActive = true
	r.mu.Unlock()
	return at, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.refreshActive = false
	}, nil
}
