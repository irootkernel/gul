// Package settings coordinates host-local setup through checked public-v2 ports.
package settings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

var ErrUnavailable = errors.New("Gul setup unavailable")
var ErrSetupRequired = errors.New("Gul host setup required")
var ErrCancelled = errors.New("host selection cancelled")

type Picker interface {
	PickFile(context.Context, string) (string, error)
}
type Model struct {
	ID      string
	Default bool
	Efforts []string
}
type Profile struct {
	Name       string
	Version    string
	Unverified bool
	Models     []Model
}
type Service struct {
	Store     *config.Store
	Effective config.Record
	Explicit  map[string]bool
	Picker    Picker
	// Source supplies only the current qualified connection and instance.
	Source     func() (provider.PublicV2Port, string)
	mu         sync.Mutex
	cacheMu    sync.Mutex
	instance   string
	generation uint64
	profiles   []Profile
	fetched    time.Time
	stale      bool
}

func cloneProfiles(ps []Profile) []Profile {
	out := slices.Clone(ps)
	for i := range out {
		out[i].Models = slices.Clone(out[i].Models)
		for j := range out[i].Models {
			out[i].Models[j].Efforts = slices.Clone(out[i].Models[j].Efforts)
		}
	}
	return out
}
func checkedProfiles(items []*pb.ProfileProjection) ([]Profile, error) {
	if len(items) > 64 {
		return nil, ErrUnavailable
	}
	out := []Profile{}
	seen := map[string]bool{}
	for _, p := range items {
		if !provider.CreationProfileEligible(p) {
			continue
		}
		if p.GetName() == "" || !config.ValidName(p.GetName()) || seen[p.GetName()] || len(p.GetModels()) > 128 {
			return nil, ErrUnavailable
		}
		seen[p.GetName()] = true
		entry := Profile{Name: p.GetName(), Version: p.GetRuntimeVersion(), Unverified: p.GetCompatibility() == pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED}
		if !config.ValidName(entry.Version) {
			entry.Version = ""
		}
		models := map[string]bool{}
		for _, m := range p.GetModels() {
			if m == nil || m.GetModelId() == "" || !config.ValidName(m.GetModelId()) || models[m.GetModelId()] || len(m.GetSupportedEfforts()) > 16 {
				return nil, ErrUnavailable
			}
			models[m.GetModelId()] = true
			efforts := []string{}
			seenEffort := map[string]bool{}
			for _, e := range m.GetSupportedEfforts() {
				if e == "" || !config.ValidName(e) || seenEffort[e] {
					return nil, ErrUnavailable
				}
				seenEffort[e] = true
				efforts = append(efforts, e)
			}
			entry.Models = append(entry.Models, Model{ID: m.GetModelId(), Default: m.GetIsDefault(), Efforts: efforts})
		}
		out = append(out, entry)
	}
	return out, nil
}
func (s *Service) Profiles(ctx context.Context, refresh bool) ([]Profile, bool, error) {
	if s == nil || s.Store == nil || s.Source == nil {
		return nil, true, ErrUnavailable
	}
	saved, err := s.Store.Get()
	if err != nil {
		return nil, true, err
	}
	p, instance := s.Source()
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if instance != "" && instance != s.instance {
		s.instance = instance
		s.profiles = nil
		s.fetched = time.Time{}
	}
	if p == nil || instance == "" {
		s.stale = true
		return cloneProfiles(s.profiles), true, ErrUnavailable
	}
	if !refresh && !s.stale && s.generation == saved.Revision && !s.fetched.IsZero() && time.Since(s.fetched) < 30*time.Second {
		return cloneProfiles(s.profiles), false, nil
	}
	resp, err := p.ListProfiles(ctx, &pb.ListProfilesRequest{})
	if err != nil || resp == nil || resp.GetContext().GetServerInstanceId() != instance {
		s.stale = true
		return cloneProfiles(s.profiles), true, ErrUnavailable
	}
	ps, err := checkedProfiles(resp.GetItems())
	if err != nil {
		s.stale = true
		return cloneProfiles(s.profiles), true, err
	}
	s.instance = instance
	s.profiles = ps
	s.generation = saved.Revision
	s.fetched = time.Now()
	s.stale = false
	return cloneProfiles(ps), false, nil
}
func ResolveDefaults(saved config.Defaults, profiles []Profile) (config.Defaults, bool) {
	out := saved
	var selected *Profile
	for i := range profiles {
		if profiles[i].Name == saved.Profile {
			selected = &profiles[i]
		}
	}
	if selected == nil && len(profiles) == 1 {
		selected = &profiles[0]
	}
	if selected == nil {
		return out, false
	}
	out.Profile = selected.Name
	var model *Model
	for i := range selected.Models {
		if selected.Models[i].ID == saved.Model {
			model = &selected.Models[i]
		}
	}
	if model == nil {
		for i := range selected.Models {
			if selected.Models[i].Default {
				if model != nil {
					return out, false
				}
				model = &selected.Models[i]
			}
		}
	}
	if model == nil {
		return out, false
	}
	out.Model = model.ID
	if !slices.Contains(model.Efforts, out.Effort) {
		if slices.Contains(model.Efforts, "medium") {
			out.Effort = "medium"
		} else {
			return out, false
		}
	}
	return out, true
}

// provisioningInputs resolves the host configuration once and limits the capture
// to the selected Profile, Role and policy before any workspace selection.
func (s *Service) provisioningInputs(ctx context.Context) ([]*pb.ProvisioningInput, config.Defaults, error) {
	saved, err := s.Store.Get()
	if err != nil {
		return nil, config.Defaults{}, ErrSetupRequired
	}
	def := saved.Defaults
	if saved.ProvisioningFile == "" && def.Profile == "" && def.Role == "" && def.Policy == "" {
		items, err := engine.LoadProvisioningInputs(filepath.Join(s.Store.Root(), "provisioning-input.json"))
		return items, def, err
	}
	profiles, stale, err := s.Profiles(ctx, false)
	if err != nil || stale {
		return nil, config.Defaults{}, ErrSetupRequired
	}
	def, ok := ResolveDefaults(def, profiles)
	if !ok || def.Role == "" || def.Policy == "" || saved.ProvisioningFile == "" || !slices.Contains(s.ActiveHostFor(saved).Policies, def.Policy) {
		return nil, config.Defaults{}, ErrSetupRequired
	}
	items, err := engine.LoadProvisioningInputs(filepath.Join(s.Store.Root(), saved.ProvisioningFile))
	if err != nil {
		return nil, config.Defaults{}, ErrSetupRequired
	}
	filtered := slices.DeleteFunc(items, func(item *pb.ProvisioningInput) bool {
		sel := item.GetSelection()
		return sel.GetProfileName() != def.Profile || sel.GetRoleName() != def.Role || sel.GetPolicyName() != def.Policy
	})
	return filtered, def, nil
}

func (s *Service) CreationOptions(ctx context.Context, workspace, root, mode string) ([]engine.CreationOption, error) {
	items, defaults, err := s.provisioningInputs(ctx)
	if err != nil {
		return nil, err
	}
	profiles, stale, err := s.Profiles(ctx, false)
	if err != nil || stale {
		return nil, ErrSetupRequired
	}
	options := engine.AvailableProvisioningOptions(items, workspace, root, mode)
	// Managed inputs have already been scoped to the configured Profile.
	// For host-prepared inputs each exact capture identifies its own Profile.
	return slices.DeleteFunc(options, func(option engine.CreationOption) bool {
		if defaults.Profile != "" && option.Profile != defaults.Profile {
			return true
		}
		return !slices.ContainsFunc(profiles, func(profile Profile) bool {
			return profile.Name == option.Profile && slices.ContainsFunc(profile.Models, func(model Model) bool {
				return model.ID == option.Model && slices.Contains(model.Efforts, option.Effort)
			})
		})
	}), nil
}

func (s *Service) SelectProvisioning(ctx context.Context, workspace, root, mode, model, effort string) (*pb.ProvisioningInput, error) {
	items, def, err := s.provisioningInputs(ctx)
	if err != nil {
		return nil, err
	}
	if model == "" {
		model = def.Model
	}
	if effort == "" {
		effort = def.Effort
	}
	if def.Profile != "" {
		p, instance := s.Source()
		if p == nil || instance == "" {
			return nil, ErrSetupRequired
		}
		fresh, err := p.GetProfile(ctx, &pb.GetProfileRequest{ProfileName: def.Profile})
		if err != nil || fresh == nil || fresh.GetContext().GetServerInstanceId() != instance {
			return nil, ErrSetupRequired
		}
		checked, err := checkedProfiles([]*pb.ProfileProjection{fresh.GetProfile()})
		if err != nil || len(checked) != 1 || checked[0].Name != def.Profile {
			return nil, ErrSetupRequired
		}
		requested := def
		requested.Model = model
		requested.Effort = effort
		resolved, ok := ResolveDefaults(requested, checked)
		if !ok || resolved.Model != model || resolved.Effort != effort {
			return nil, ErrSetupRequired
		}
	}
	return engine.SelectProvisioningInput(items, workspace, root, mode, model, effort)
}

// ActiveHost permits only safe allowlist/default changes without replacing
// the running provider. Explicit root/policy flags retain process precedence.
func (s *Service) ActiveHost() config.Record {
	saved, err := s.Store.Get()
	if err != nil {
		return s.Effective
	}
	return s.ActiveHostFor(saved)
}

func (s *Service) ActiveHostFor(saved config.Record) config.Record {
	r := s.Effective
	if !s.Explicit["workspace-root"] {
		r.WorkspaceRoots = saved.WorkspaceRoots
	}
	if !s.Explicit["policy"] {
		r.Policies = saved.Policies
	}
	return r
}

func (s *Service) ApprovedPolicies() []string {
	if s.Explicit["policy"] {
		return slices.Clone(s.Effective.Policies)
	}
	r, err := s.Store.Get()
	if err != nil {
		return nil
	}
	return slices.Clone(r.Policies)
}
func (s *Service) Choose(ctx context.Context, kind string, revision uint64) (config.Record, error) {
	if s == nil || s.Store == nil || s.Picker == nil {
		return config.Record{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.Store.Get()
	if err != nil {
		return current, err
	}
	if current.Revision != revision {
		return current, config.ErrConflict
	}
	if kind != "executable" && kind != "provisioning" {
		return current, config.ErrInvalid
	}
	path, err := s.Picker.PickFile(ctx, kind)
	if err != nil {
		return current, err
	}
	if path == "" {
		return current, ErrCancelled
	}
	if kind == "executable" {
		path, err = filepath.EvalSymlinks(path)
	}
	if err != nil || !filepath.IsAbs(path) {
		return current, ErrUnavailable
	}
	if kind == "executable" {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return current, ErrUnavailable
		}
		return s.Store.Update(revision, func(r *config.Record) error { r.DolgoraeExecutable = path; return nil })
	}
	items, err := engine.LoadProvisioningInputs(path)
	if err != nil {
		return current, ErrSetupRequired
	}
	if s.Source == nil {
		return current, ErrUnavailable
	}
	p, instance := s.Source()
	if p == nil || instance == "" {
		return current, ErrUnavailable
	}
	profiles, stale, err := s.Profiles(ctx, true)
	if err != nil || stale {
		return current, ErrSetupRequired
	}
	encoded := make([]json.RawMessage, 0, len(items))
	for _, item := range items {
		sel := item.GetSelection()
		cfg := sel.GetConfiguration()
		ins := item.GetInstructions()
		ws := item.GetWorkspace()
		if ws == nil || ws.GetExpectedWorkspaceId() == "" || !filepath.IsAbs(ws.GetAbsolutePath()) || sel == nil || cfg == nil || ins == nil ||
			sel.GetProfileName() == "" || sel.GetRoleName() == "" || sel.GetPolicyName() == "" || !config.ValidName(sel.GetProfileName()) || !config.ValidName(sel.GetRoleName()) || !config.ValidName(sel.GetPolicyName()) ||
			ins.GetRoleName() != sel.GetRoleName() || cfg.GetPurposeKind() != pb.PurposeKind_PURPOSE_KIND_INTERACTIVE || cfg.GetExecutionLane() != pb.ExecutionLane_EXECUTION_LANE_DEDICATED {
			return current, ErrSetupRequired
		}
		def := config.Defaults{Profile: sel.GetProfileName(), Model: cfg.GetModel(), Effort: cfg.GetEffort()}
		resolved, ok := ResolveDefaults(def, profiles)
		if !ok || resolved.Profile != def.Profile || resolved.Model != def.Model || resolved.Effort != def.Effort {
			return current, ErrSetupRequired
		}
		response, err := p.ValidateProvisioning(ctx, &pb.ValidateProvisioningRequest{Input: proto.Clone(item).(*pb.ProvisioningInput)})
		if err != nil || response == nil || response.GetContext().GetServerInstanceId() != instance || len(response.GetBlockers()) != 0 || !proto.Equal(item, response.GetCaptured()) {
			return current, ErrSetupRequired
		}
		raw, err := protojson.Marshal(item)
		if err != nil {
			return current, ErrSetupRequired
		}
		encoded = append(encoded, raw)
	}
	body, err := json.Marshal(struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}{"gul.v2.provisioning-inputs/v1", encoded})
	if err != nil {
		return current, ErrSetupRequired
	}
	sum := sha256.Sum256(body)
	f, err := os.CreateTemp(s.Store.Root(), "provisioning-"+hex.EncodeToString(sum[:])+"-*.json")
	if err != nil {
		return current, ErrUnavailable
	}
	target := f.Name()
	name := filepath.Base(target)
	{
		// Only this operation's new copy is disposable. An ambiguous config
		// write or failed authoritative read conservatively retains the file.
		defer func() {
			saved, readErr := s.Store.Get()
			if readErr == nil && saved.ProvisioningFile != name {
				_ = os.Remove(target)
			}
		}()
		_, writeErr := f.Write(body)
		if writeErr == nil {
			writeErr = f.Sync()
		}
		writeErr = errors.Join(writeErr, f.Close())
		if writeErr != nil {
			os.Remove(target)
			return current, ErrUnavailable
		}
	}
	// The complete private copy is not referenced by configuration until its CAS commit.
	reloaded, err := engine.LoadProvisioningInputs(target)
	if err != nil || len(reloaded) != len(items) {
		return current, ErrUnavailable
	}
	for i := range items {
		if !proto.Equal(items[i], reloaded[i]) {
			return current, ErrUnavailable
		}
	}
	// Import never guesses among compatible Profiles. A single advertised
	// compatible Profile can supply defaults; otherwise keep explicit selection due.
	defaults, resolved := ResolveDefaults(current.Defaults, profiles)
	var chosen *pb.ProvisioningSelection
	ambiguous := false
	for _, item := range items {
		sel := item.GetSelection()
		if !resolved || sel.GetProfileName() != defaults.Profile || sel.GetConfiguration().GetModel() != defaults.Model || sel.GetConfiguration().GetEffort() != defaults.Effort {
			continue
		}
		if current.Defaults.Role != "" && current.Defaults.Role != sel.GetRoleName() || current.Defaults.Policy != "" && current.Defaults.Policy != sel.GetPolicyName() {
			continue
		}
		if chosen != nil && (chosen.GetRoleName() != sel.GetRoleName() || chosen.GetPolicyName() != sel.GetPolicyName()) {
			ambiguous = true
		}
		chosen = sel
	}
	if ambiguous {
		chosen = nil
	}
	return s.Store.Update(revision, func(r *config.Record) error {
		r.ProvisioningFile = name
		if chosen != nil {
			r.Defaults.Profile = chosen.GetProfileName()
			r.Defaults.Role = chosen.GetRoleName()
			r.Defaults.Policy = chosen.GetPolicyName()
			r.Defaults.Model = chosen.GetConfiguration().GetModel()
			r.Defaults.Effort = chosen.GetConfiguration().GetEffort()
		}
		for _, item := range items {
			policy := item.GetSelection().GetPolicyName()
			if !slices.Contains(r.Policies, policy) {
				r.Policies = append(r.Policies, policy)
			}
		}
		return nil
	})
}
