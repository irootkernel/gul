package host

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/rootkernel/gul/internal/auth"
	"github.com/rootkernel/gul/internal/cockpit/clirunner"
	"github.com/rootkernel/gul/internal/cockpit/contracts"
	"github.com/rootkernel/gul/internal/cockpit/fanin"
	"github.com/rootkernel/gul/internal/cockpit/router"
	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/domain"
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
}

func (r *cockpitRegistry) sources(ctx context.Context, viewer fanin.Viewer, only domain.ToolID) ([]fanin.Source, error) {
	if viewer.Review != "" && viewer.Workspace == "" {
		return nil, fanin.ErrSelection
	}
	var worktree clirunner.Target
	if viewer.Workspace != "" {
		var err error
		worktree, err = r.cockpitWorkspace(ctx, viewer)
		if err != nil {
			return nil, err
		}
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
		if viewer.Tool != "" && viewer.Tool != tool || only != "" && only != tool || !found || entry == nil || !reg.Enabled || viewer.Origin == fanin.Remote && !reg.Remote ||
			len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, viewer.Workspace) {
			continue
		}
		binding, hasService, err := r.binding(reg)
		if err != nil {
			continue
		}
		service, cli, err := r.verify(ctx, entry, reg, binding, hasService)
		if err != nil {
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
					return false
				}
				if service != nil && service.VerifyBinding() != nil || !sameCockpitTarget(file, cockpitTarget(path, hasService)) {
					r.refreshReplaced(tool, entry, generation)
					return false
				}
				if viewer.Workspace == "" {
					return len(reg.WorkspaceIDs) == 0
				}
				_, err = r.cockpitWorkspace(ctx, viewer)
				return err == nil && (len(reg.WorkspaceIDs) == 0 || slices.Contains(reg.WorkspaceIDs, viewer.Workspace))
			},
		}
		switch {
		case service != nil:
			source.Owns = r.principalOwner(binding.clientTarget(service))
			sources = append(sources, serviceSources(ctx, router.Target{
				Registration: reg, Service: service, Policies: binding.Policies, Workspace: worktree,
			}, binding.Events, source)...)
		case cli != nil && worktree.Root != "":
			sources = append(sources, r.cliSources(cli, worktree, viewer.Review, source)...)
		}
	}
	return sources, nil
}

func (r *cockpitRegistry) cockpitWorkspace(ctx context.Context, viewer fanin.Viewer) (clirunner.Target, error) {
	if r.principals.sessions == nil || r.workspaces == nil {
		return clirunner.Target{}, fanin.ErrSelection
	}
	session, err := r.principals.sessions.Current(ctx)
	if err != nil || session.PrincipalRef != viewer.PrincipalRef {
		return clirunner.Target{}, fanin.ErrSelection
	}
	attachment, err := r.workspaces.VerifyLocalIdentity(ctx, session.SubjectID, viewer.Workspace)
	if err != nil {
		return clirunner.Target{}, err
	}
	return clirunner.Target{WorkspaceID: viewer.Workspace, Root: attachment.CanonicalRoot}, nil
}

func (r *cockpitRegistry) refreshReplaced(tool domain.ToolID, entry *cockpitRegistration, generation uint64) {
	entry.mu.Lock()
	if entry.generation == generation && entry.replacing != generation {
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

func serviceSources(ctx context.Context, target router.Target, bindings map[contracts.EventSource]CockpitEvent, base fanin.Source) []fanin.Source {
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
		if binding.Inputs != nil {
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
		domain.ToolPodway, domain.ToolMulgae, domain.ToolGaori:
		return true
	default:
		return false
	}
}

func (r *cockpitRegistry) cliSources(cli *clirunner.Tool, worktree clirunner.Target, review string, base fanin.Source) []fanin.Source {
	var sources []fanin.Source
	base.Resource = worktree.Root
	add := func(id, dataKey string, params clirunner.ReadParams, change func(context.Context) (string, error)) {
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
		source.Change = change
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
	case domain.ToolPodway:
		add("status --compact", "podway.status", clirunner.ReadParams{}, nil)
	case domain.ToolMulgae:
		add("runs list", "mulgae.runs", clirunner.ReadParams{}, nil)
		if review != "" {
			add("status", "mulgae.status", clirunner.ReadParams{RunID: review}, nil)
		}
	case domain.ToolGaori:
		if r.gaoriMarker != nil {
			add("runs list", "gaori.runs", clirunner.ReadParams{}, func(ctx context.Context) (string, error) {
				return r.gaoriMarker(ctx, worktree)
			})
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
