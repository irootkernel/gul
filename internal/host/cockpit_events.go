package host

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/anchors"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

// CockpitEvent binds a verified Describe entry to its logical data, read
// operations and workspace scope. Inputs resolves typed resource selectors
// from the authorized workspace. The browser never supplies upstream routes.
type CockpitEvent struct {
	invalidationOnly  bool
	DataKey           string
	SnapshotOperation string
	BaselineOperation string
	ResumeQuery       string
	PathPolicy        router.Policy // DTO and §10 read classification for a path-only declaration.
	PathReadID        string
	Remote            bool
	PrincipalFields   []string
	Inputs            func(context.Context, clirunner.Target) ([]serviceclient.Request, error)
	// JobScoped binds one Haepari job stream to the Watch job selector.
	JobScoped bool
}

// explicitFailure reports a tool failure only to a Watch that names it.
// A wildcard Watch skips the tool so it cannot fail other tools.
func explicitFailure(tool domain.ToolID, viewer fanin.Viewer, only domain.ToolID, err error) error {
	if tool != domain.ToolSanho && tool != domain.ToolHaepari || viewer.Tool != tool && only != tool {
		return nil
	}
	if errors.Is(err, contracts.ErrIncompatible) {
		return contracts.ErrIncompatible
	}
	return serviceclient.ErrUnavailable
}

func (r *cockpitRegistry) sources(ctx context.Context, viewer fanin.Viewer, only domain.ToolID) ([]fanin.Source, error) {
	if viewer.Workspace == "" && (viewer.Review != "" || router.WorktreeTools(viewer.Tool)) ||
		viewer.Job != "" && (viewer.Tool != domain.ToolHaepari || !domain.HaepariID.MatchString(viewer.Job)) {
		return nil, fanin.ErrSelection
	}
	var attachment workspace.Attachment
	var worktree clirunner.Target
	if viewer.Workspace != "" {
		var err error
		attachment, err = r.cockpitWorkspace(ctx, viewer)
		if err != nil {
			if only == domain.ToolPodway && (errors.Is(err, workspace.ErrReattachRequired) || errors.Is(err, fanin.ErrSelection)) {
				if errors.Is(err, workspace.ErrReattachRequired) {
					if _, owned := r.savedCockpitWorkspace(ctx, viewer); owned {
						return nil, fanin.ErrSelection
					}
				}
				return nil, clirunner.ErrDemand
			}
			return nil, err
		}
		worktree = clirunner.Target{WorkspaceID: attachment.ID, Root: attachment.CanonicalRoot}
	}
	if r.store == nil {
		return nil, nil
	}
	record, err := r.store.Get()
	if err != nil {
		return nil, err
	}

	var sources []fanin.Source
	for _, tool := range domain.ToolIDs() {
		reg, found := record.Tools[tool]
		entry := r.registered[tool]
		if viewer.Tool != "" && viewer.Tool != tool || only != "" && only != tool {
			continue
		}
		if !found || entry == nil || !reg.Enabled || viewer.Origin == fanin.Remote && !reg.Remote ||
			len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, viewer.Workspace) {
			if err := explicitFailure(tool, viewer, only, serviceclient.ErrUnavailable); err != nil {
				return nil, err
			}
			continue
		}
		var rows []anchors.Worktree
		var anchor anchors.Worktree
		if router.WorktreeTools(tool) && worktree.Root != "" {
			rows, anchor, err = r.watchWorktrees(ctx, viewer, attachment, only == "")
			if err != nil {
				if viewer.Tool == tool || only == tool {
					return nil, err
				}
				continue
			}
			if len(rows) == 0 {
				if only == domain.ToolPodway {
					return nil, fanin.ErrSelection
				}
				continue
			}
		}
		binding, hasService, err := r.binding(reg)
		if err != nil {
			if err := explicitFailure(tool, viewer, only, err); err != nil {
				return nil, err
			}
			continue
		}
		service, cli, err := r.verify(ctx, entry, reg, binding, hasService)
		if err != nil {
			if err := explicitFailure(tool, viewer, only, err); err != nil {
				return nil, err
			}
			continue
		}
		entry.mu.Lock()
		current := entry.service == service && entry.cli == cli
		generation, path, file := entry.generation, entry.targetPath, entry.target
		entry.mu.Unlock()
		if !current {
			continue
		}
		source := fanin.Source{
			Key: fanin.Key{Tool: tool}, Generation: generation,
			Allowed: func(ctx context.Context, viewer fanin.Viewer) bool {
				latest, err := r.store.Get()
				if err != nil {
					return false
				}
				if !reflect.DeepEqual(latest.Tools[tool], reg) {
					r.refreshReplaced(tool, entry, generation)
					return false
				}
				if viewer.Origin == fanin.Remote && !reg.Remote {
					return false
				}
				entry.mu.Lock()
				verified := entry.generation == generation && entry.service == service && entry.cli == cli
				entry.mu.Unlock()
				if !verified {
					r.refreshReplaced(tool, entry, generation)
					return false
				}
				if service != nil && service.VerifyBinding() != nil || !sameCockpitTarget(file, cockpitTarget(path, hasService)) {
					r.refreshReplaced(tool, entry, generation)
					return false
				}
				if viewer.Workspace == "" {
					return len(reg.WorkspaceIDs) == 0
				}
				if len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, viewer.Workspace) {
					return false
				}
				current, err := r.cockpitWorkspace(ctx, viewer)
				if tool == domain.ToolPodway {
					// An owned attachment can lose its directory. Keep permission
					// to report the loss while the read path checks disk identity.
					if errors.Is(err, workspace.ErrReattachRequired) {
						var owned bool
						current, owned = r.savedCockpitWorkspace(ctx, viewer)
						if !owned {
							return false
						}
					} else if err != nil {
						return false
					}
					return current.ID == attachment.ID && current.SubjectID == attachment.SubjectID
				}
				return err == nil && sameAttachment(current, attachment)
			},
		}
		switch {
		case service != nil:
			source.Owns = r.principalOwner(binding.clientTarget(service))
			sources = append(sources, serviceSources(ctx, router.Target{
				Registration: reg, Service: service, Policies: binding.Policies, Workspace: worktree,
			}, binding.Events, source, viewer.Job)...)
		case cli != nil && tool == domain.ToolPodway:
			attached := func(ctx context.Context) bool {
				current, err := r.workspaces.VerifyLocalIdentity(ctx, attachment.SubjectID, attachment.ID)
				return err == nil && sameAttachment(current, attachment)
			}
			for _, row := range rows {
				target := cliWorktree(attachment.ID, row, anchor)
				rowSource := podwaySource(cli, row.Ref, target, source, reg.Remote)
				rowSource.Podway.AttachmentCurrent = attached
				sources = append(sources, rowSource)
			}
		case cli != nil && tool == domain.ToolGaori:
			for _, row := range rows {
				target := cliWorktree(attachment.ID, row, anchor)
				rowSource := gaoriSource(cli, row.Ref, target, source, reg.Remote)
				sources = append(sources, rowSource)
			}
		case cli != nil && tool == domain.ToolSanho:
			if !cli.PollSafe() {
				if viewer.Tool == domain.ToolSanho || only == domain.ToolSanho {
					return nil, fanin.ErrSelection
				}
				continue
			}
			if viewer.WorktreeRef == "" && len(viewer.WorktreeRefs) == 0 && anchor.Binding.Root != attachment.CanonicalRoot {
				continue
			}
			for _, row := range rows {
				target := cliWorktree(attachment.ID, row, anchor)
				rowSource := sanhoSource(cli, row.Ref, target, source, reg.Remote)
				sources = append(sources, rowSource)
			}
		case cli != nil && worktree.Root != "":
			sources = append(sources, cliSources(cli, worktree, viewer.Review, source)...)
		}
	}
	return sources, nil
}

func (r *cockpitRegistry) cockpitWorkspace(ctx context.Context, viewer fanin.Viewer) (workspace.Attachment, error) {
	subject, err := r.cockpitWorkspaceSubject(ctx, viewer)
	if err != nil {
		return workspace.Attachment{}, err
	}
	return r.workspaces.VerifyLocalIdentity(ctx, subject, viewer.Workspace)
}

func (r *cockpitRegistry) cockpitWorkspaceSubject(ctx context.Context, viewer fanin.Viewer) (string, error) {
	if r.principals.sessions == nil || r.workspaces == nil {
		return "", fanin.ErrSelection
	}
	session, err := r.principals.sessions.Current(ctx)
	if err != nil || session.PrincipalRef != viewer.PrincipalRef {
		return "", fanin.ErrSelection
	}
	return session.SubjectID, nil
}

func (r *cockpitRegistry) savedCockpitWorkspace(ctx context.Context, viewer fanin.Viewer) (workspace.Attachment, bool) {
	subject, err := r.cockpitWorkspaceSubject(ctx, viewer)
	if err != nil {
		return workspace.Attachment{}, false
	}
	entries, err := r.workspaces.List(ctx, subject)
	if err == nil {
		for _, entry := range entries {
			if entry.ID == viewer.Workspace {
				return entry, true
			}
		}
	}
	return workspace.Attachment{}, false
}

func (r *cockpitRegistry) watchWorktrees(ctx context.Context, viewer fanin.Viewer, attachment workspace.Attachment, connect bool) ([]anchors.Worktree, anchors.Worktree, error) {
	var inventory anchors.Inventory
	if connect {
		var err error
		inventory, err = r.worktreeInventory(ctx, attachment)
		if err != nil {
			return nil, anchors.Worktree{}, err
		}
	} else {
		cached := r.cachedWorktrees(inventoryKey{attachment.SubjectID, attachment.ID})
		if sameAttachment(attachment, cached.attachment) {
			inventory = cached.inventory
		} else {
			current, err := attachment.CurrentWorktree(ctx)
			if err != nil {
				return nil, anchors.Worktree{}, err
			}
			if current.Ref != "" && !slices.ContainsFunc(current.Binding.PrivatePaths(), workspace.IsPrivatePath) {
				inventory.Worktree, inventory.Current, inventory.Rows = current.Ref, current, []anchors.Worktree{current}
			}
		}
	}
	refs := viewer.WorktreeRefs
	if len(refs) == 0 {
		switch {
		case viewer.WorktreeRef != "":
			refs = []anchors.Ref{viewer.WorktreeRef}
		case inventory.Worktree != "":
			refs = []anchors.Ref{inventory.Worktree}
		}
	}
	anchor := inventory.Current
	byRef := make(map[anchors.Ref]anchors.Worktree, len(refs))
	for _, row := range inventory.Rows {
		if slices.Contains(refs, row.Ref) {
			byRef[row.Ref] = row
		}
	}
	if len(refs) != 0 && (anchor.Ref == "" || !anchor.Binding.Valid() || slices.ContainsFunc(anchor.Binding.PrivatePaths(), workspace.IsPrivatePath)) {
		return nil, anchors.Worktree{}, fanin.ErrSelection
	}
	selected := make([]anchors.Worktree, 0, len(refs))
	for _, ref := range refs {
		row, exists := byRef[ref]
		if !exists || !row.Binding.Valid() {
			return nil, anchors.Worktree{}, fanin.ErrSelection
		}
		selected = append(selected, row)
	}
	return selected, anchor, nil
}

func podwaySource(cli *clirunner.Tool, ref anchors.Ref, target clirunner.Target, source fanin.Source, remote bool) fanin.Source {
	source.Stream, source.Resource, source.Mode, source.CLIRead, source.DataKey = "status --compact", string(ref), "poll", "status --compact", "podway.status"
	// E22-T1 verifies all three remote read bindings during the handshake.
	source.Remote = remote
	source.Podway = &fanin.PodwaySource{Ref: ref, Target: target,
		Read: func(ctx context.Context, id string, params clirunner.ReadParams, authorize func(context.Context) bool) (contracts.ReadResult, error) {
			purpose := clirunner.PurposeMarker
			if id == "status --compact" {
				purpose = clirunner.PurposePoll
			}
			result, err := cli.Read(ctx, clirunner.Request{ReadID: id, Params: params, Target: target, Purpose: purpose, Authorize: authorize}, clirunner.Snapshot{})
			return result.Read, err
		},
	}
	return source
}

func (r *cockpitRegistry) refreshReplaced(tool domain.ToolID, entry *cockpitRegistration, generation uint64) {
	entry.mu.Lock()
	if entry.replacing < generation {
		entry.replacing = generation
		go r.events.Refresh(tool)
	}
	entry.mu.Unlock()
}

func (r *cockpitRegistry) principalOwner(target auth.CleanupTarget) func(context.Context, fanin.Viewer, string) bool {
	repo, ok := r.principals.repo.(interface {
		OwnsPrincipalHandle(context.Context, string, auth.CleanupTarget, string) (bool, error)
	})
	if !ok || target.InstanceID == "" {
		return nil
	}
	return func(ctx context.Context, viewer fanin.Viewer, handle string) bool {
		session, err := r.principals.sessions.Current(ctx)
		if err != nil || session.PrincipalRef != viewer.PrincipalRef {
			return false
		}
		owned, err := repo.OwnsPrincipalHandle(ctx, session.PrincipalRef, target, handle)
		return err == nil && owned
	}
}

func serviceSources(ctx context.Context, target router.Target, bindings map[contracts.EventSource]CockpitEvent, base fanin.Source, job string) []fanin.Source {
	var sources []fanin.Source
	client := target.Service
	declarations := client.Events()
	streamed := make(map[string]bool)
	for _, decl := range declarations {
		if binding, ok := bindings[decl]; ok && decl.Mode != "poll" {
			streamed[binding.DataKey] = true
		}
	}
	for index, decl := range declarations {
		binding, ok := bindings[decl]
		if !ok || decl.Mode == "poll" && streamed[binding.DataKey] {
			continue
		}
		inputs := []serviceclient.Request{{}}
		if binding.JobScoped {
			if job == "" {
				continue
			}
			inputs = []serviceclient.Request{{Params: map[string]string{"id": job}}}
		} else if binding.Inputs != nil {
			var err error
			inputs, err = binding.Inputs(ctx, target.Workspace)
			if err != nil {
				continue
			}
		} else if decl.Scope == "resource" {
			continue
		}
		stream, _ := json.Marshal(decl)
		workspaceScope := ""
		if len(target.Registration.WorkspaceIDs) != 0 {
			workspaceScope = "\x00" + target.Workspace.WorkspaceID
		}
		for _, input := range inputs {
			source := base
			var resource string
			if len(input.Params) != 0 {
				params, _ := json.Marshal(input.Params)
				resource = string(params)
			}
			source.Stream, source.Resource = string(stream), resource
			if decl.Mode == "wait" {
				source.ScopeKey = input.Query.Encode() + workspaceScope
			} else {
				source.Resource += "\x00" + input.Query.Encode() + workspaceScope
			}
			source.DataKey, source.PrincipalFields = binding.DataKey, slices.Clone(binding.PrincipalFields)
			source.ResourceParams = maps.Clone(input.Params)
			event, local, remote := eventRead(ctx, target, decl, binding, input)
			if !local {
				continue
			}
			resolved := fanin.ServiceBinding{Event: event, Baseline: binding.BaselineOperation, ResumeQuery: binding.ResumeQuery, InvalidationOnly: binding.invalidationOnly}
			if binding.JobScoped {
				resolved.StreamQuery, resolved.ResourceStream = url.Values{"follow": {"1"}}, true
			}
			for _, op := range []string{binding.SnapshotOperation, binding.BaselineOperation} {
				if op == "" {
					continue
				}
				dto, localRead, remoteRead := serviceRead(ctx, target, op, input)
				local, remote = local && localRead, remote && remoteRead
				if op == binding.SnapshotOperation {
					resolved.Snapshot = fanin.ServiceRead{Operation: op, DTO: dto}
					remote = remote && contracts.HasRemoteProjection(dto)
				}
			}
			if !local {
				continue
			}
			source.Remote = remote && binding.Remote
			source, err := fanin.BindService(source, client, index, input, resolved)
			if err == nil {
				sources = append(sources, source)
			}
		}
	}
	return sources
}

func eventRead(ctx context.Context, target router.Target, decl contracts.EventSource, binding CockpitEvent, input serviceclient.Request) (contracts.ReadRegistration, bool, bool) {
	if decl.Operation != "" {
		dto, local, remote := serviceRead(ctx, target, decl.Operation, input)
		return dto, local, remote && (decl.Mode == "wait" || contracts.HasRemoteProjection(dto))
	}
	policy := binding.PathPolicy
	local := !strings.HasPrefix(decl.Path+"/", "/local/v1/") && scopedRead(ctx, target, policy, input)
	remote := local && policy.RemoteClass == "read" && remoteEvents(target.Registration.ID)
	dto := target.Service.ReadRegistration(binding.PathReadID, policy.NativeOperation, policy.ResponseSchemas, policy.RemoteFields, remote)
	return dto, local, remote && (binding.invalidationOnly || binding.PathReadID != "" && contracts.HasRemoteProjection(dto))
}

func serviceRead(ctx context.Context, target router.Target, id string, input serviceclient.Request) (contracts.ReadRegistration, bool, bool) {
	op, declared := target.Service.Operation(id)
	policy, reviewed := target.Policies[id]
	local := declared && reviewed && op.Class == "read" && op.Cost == "" && len(op.Effects) == 0 &&
		!op.PrincipalBound && op.Body != "stream" && !strings.HasPrefix(op.Path+"/", "/local/v1/") &&
		(op.Method == http.MethodGet || op.Method == http.MethodHead || op.Method == http.MethodPost) &&
		(op.Requires == "" || target.Service.HasCapability(op.Requires)) && scopedRead(ctx, target, policy, input)
	remote := local && op.Remote != nil && *op.Remote && policy.RemoteClass == "read" && remoteEvents(target.Registration.ID)
	dto := target.Service.ReadRegistration(id, policy.NativeOperation, policy.ResponseSchemas, policy.RemoteFields, remote)
	return dto, local, remote
}

func scopedRead(ctx context.Context, target router.Target, policy router.Policy, input serviceclient.Request) bool {
	if policy.Scope == nil {
		return len(target.Registration.WorkspaceIDs) == 0 ||
			target.Registration.ID == domain.ToolHaeryong && target.Workspace.WorkspaceID != "" &&
				slices.Contains(target.Registration.WorkspaceIDs, target.Workspace.WorkspaceID)
	}
	query := make(map[string]string, len(input.Query))
	for key, values := range input.Query {
		if len(values) != 1 {
			return false
		}
		query[key] = values[0]
	}
	return policy.Scope(ctx, target.Workspace, router.Arguments{Params: input.Params, Query: query})
}

func remoteEvents(tool domain.ToolID) bool {
	switch tool {
	case domain.ToolSorage, domain.ToolHaeryong, domain.ToolHaepari,
		domain.ToolPodway, domain.ToolMulgae, domain.ToolGaori, domain.ToolSanho:
		return true
	default:
		return false
	}
}

func sanhoSource(cli *clirunner.Tool, ref anchors.Ref, target clirunner.Target, source fanin.Source, remote bool) fanin.Source {
	source.Stream, source.Resource, source.Mode, source.CLIRead, source.DataKey = "status", string(ref), "poll", "status", "sanho.status"
	source.Remote = remote
	source.Sanho = &fanin.SanhoSource{Ref: ref, Target: target,
		Read: func(ctx context.Context, authorize func(context.Context) bool) (contracts.ReadResult, error) {
			req := clirunner.Request{ReadID: "status", Target: target, Purpose: clirunner.PurposePoll, Authorize: authorize}
			result, err := cli.Read(ctx, req, clirunner.Snapshot{})
			return result.Read, err
		},
	}
	return source
}

func gaoriSource(cli *clirunner.Tool, ref anchors.Ref, target clirunner.Target, source fanin.Source, remote bool) fanin.Source {
	source.Stream, source.Resource, source.Mode, source.CLIRead, source.DataKey = "runs list", string(ref), "poll", "runs list", "gaori.runs"
	source.Remote = remote
	source.Gaori = &fanin.GaoriSource{Target: target,
		Read: func(ctx context.Context, params clirunner.ReadParams, authorize func(context.Context) bool) (contracts.ReadResult, error) {
			req := clirunner.Request{ReadID: "runs list", Params: params, Target: target, Purpose: clirunner.PurposePoll, Authorize: authorize}
			result, err := cli.Read(ctx, req, clirunner.Snapshot{})
			return result.Read, err
		},
	}
	return source
}

func cliSources(cli *clirunner.Tool, worktree clirunner.Target, review string, base fanin.Source) []fanin.Source {
	var sources []fanin.Source
	base.Resource = worktree.WorkspaceID
	add := func(id, dataKey string, params clirunner.ReadParams) {
		request := clirunner.Request{ReadID: id, Params: params, Target: worktree, Purpose: clirunner.PurposePoll}
		validation := request
		if cli.Targetless(id) {
			validation.Target = clirunner.Target{}
		}
		dto, err := cli.BackgroundRead(validation)
		if err != nil {
			return
		}
		source := base
		source.Stream, source.Mode, source.CLIRead, source.DataKey = id, "poll", id, dataKey
		source.Remote = dto.Remote && contracts.HasRemoteProjection(dto)
		source.Read = func(ctx context.Context, _ string) (fanin.Observation, error) {
			return cliObservation(ctx, cli, request)
		}
		if source.Tool == domain.ToolMulgae && id == "status" {
			source.Resource += "\x00" + review
			source.Terminal = func(ctx context.Context, receipt string) (string, []fanin.Observation) {
				return mulgaeTerminal(ctx, cli, request, receipt)
			}
		}
		sources = append(sources, source)
	}
	switch base.Tool {
	case domain.ToolMulgae:
		add("runs list", "mulgae.runs", clirunner.ReadParams{})
		if review != "" {
			add("status", "mulgae.status", clirunner.ReadParams{RunID: review})
		}

	}
	return sources
}

func cliObservation(ctx context.Context, cli *clirunner.Tool, request clirunner.Request) (fanin.Observation, error) {
	if cli.Targetless(request.ReadID) {
		request.Target = clirunner.Target{}
	}
	result, err := cli.Read(ctx, request, clirunner.Snapshot{})
	if err != nil {
		return fanin.Observation{}, err
	}
	return fanin.FromRead(result.Read)
}

func mulgaeTerminal(ctx context.Context, cli *clirunner.Tool, request clirunner.Request, receipt string) (string, []fanin.Observation) {
	request.Purpose = clirunner.PurposeTerminal
	var out []fanin.Observation
	for _, command := range []string{"inspect", "findings"} {
		request.ReadID = command
		value, err := cliObservation(ctx, cli, request)
		if err != nil {
			continue
		}
		data, _ := contracts.EventReadData(*value.Read, false)
		published, _ := data["publication_receipt"].(string)
		if published == "" || receipt != "" && receipt != published {
			continue
		}
		receipt = published
		out = append(out, value)
	}
	return receipt, out
}

func (r *cockpitRegistry) watchLibrary(ctx context.Context, access router.Access, principal, workspace string, emit func(string) error) error {
	origin := fanin.Desktop
	if access.Ingress == router.Remote {
		origin = fanin.Remote
	}
	sub, err := r.events.Subscribe(ctx, fanin.Viewer{Tool: domain.ToolHaeryong, Origin: origin,
		PrincipalRef: principal, Workspace: workspace}, fanin.Visible, "")
	if err != nil {
		return err
	}
	defer sub.Close()
	if err := emit("ready"); err != nil {
		return nil
	}
	for {
		frame, err := sub.Next()
		if err != nil {
			return err
		}
		switch frame.Type {
		case "event":
			if frame.LibraryPolicyChanged {
				err = emit("policy.changed")
			} else {
				err = emit("library.invalidated")
			}
		case "resync":
			err = emit("resync.required")
		case "incompatible":
			return contracts.ErrIncompatible
		}
		if err != nil {
			return nil
		}
	}
}
