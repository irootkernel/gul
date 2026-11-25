package settings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type catalog struct {
	provider.PublicV2Port
	instance       string
	fail           bool
	calls          int
	items          []*pb.ProfileProjection
	alter          bool
	beforeValidate func()
}

func (p *catalog) ListProfiles(context.Context, *pb.ListProfilesRequest) (*pb.ListProfilesResponse, error) {
	p.calls++
	if p.fail {
		return nil, ErrUnavailable
	}
	return &pb.ListProfilesResponse{Context: &pb.ResponseContext{ServerInstanceId: p.instance}, Items: p.items}, nil
}
func (p *catalog) GetProfile(_ context.Context, r *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
	for _, v := range p.items {
		if v.Name == r.ProfileName {
			return &pb.GetProfileResponse{Context: &pb.ResponseContext{ServerInstanceId: p.instance}, Profile: v}, nil
		}
	}
	return nil, ErrUnavailable
}
func (p *catalog) ValidateProvisioning(_ context.Context, r *pb.ValidateProvisioningRequest) (*pb.ValidateProvisioningResponse, error) {
	if p.beforeValidate != nil {
		p.beforeValidate()
	}
	in := proto.Clone(r.Input).(*pb.ProvisioningInput)
	if p.alter {
		in.Selection.RoleName = "changed"
	}
	return &pb.ValidateProvisioningResponse{Context: &pb.ResponseContext{ServerInstanceId: p.instance}, Captured: in}, nil
}

type selection struct {
	path  string
	calls int
}

func (p *selection) PickFile(context.Context, string) (string, error) { p.calls++; return p.path, nil }
func profile(name string) *pb.ProfileProjection {
	return &pb.ProfileProjection{Name: name, RuntimeVersion: proto.String("0.172.0"), Compatibility: pb.ProfileCompatibility_PROFILE_COMPATIBILITY_COMPATIBLE, SupportedExecutionLanes: []pb.ExecutionLane{pb.ExecutionLane_EXECUTION_LANE_DEDICATED}, Models: []*pb.ModelCapability{{ModelId: "model", IsDefault: true, SupportedEfforts: []string{"low", "medium", "high"}}}}
}
func setup(t *testing.T) (*Service, *catalog) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	initial := config.Record{Schema: config.Schema, Revision: 1, Port: 17423, Defaults: config.Defaults{Profile: "default", Model: "model", Effort: "medium", Role: "general", Policy: "policy"}, Policies: []string{"policy"}}
	store, err := config.Open(root, initial)
	if err != nil {
		t.Fatal(err)
	}
	p := &catalog{instance: "instance-a", items: []*pb.ProfileProjection{profile("default")}}
	s := &Service{Store: store, Effective: initial, Explicit: map[string]bool{}, Source: func() (provider.PublicV2Port, string) { return p, p.instance }}
	return s, p
}
func TestSettingsProfilesCacheIsInstanceBoundAndStaleCannotAuthorize(t *testing.T) {
	s, p := setup(t)
	for i := 0; i < 2; i++ {
		ps, stale, err := s.Profiles(t.Context(), false)
		if err != nil || stale || len(ps) != 1 {
			t.Fatal(ps, stale, err)
		}
	}
	if p.calls != 1 {
		t.Fatal(p.calls)
	}
	p.fail = true
	ps, stale, err := s.Profiles(t.Context(), true)
	if err == nil || !stale || len(ps) != 1 {
		t.Fatal(ps, stale, err)
	}
	// Instance replacement cannot present a prior instance's warm list as current.
	p.instance = "instance-b"
	ps, stale, err = s.Profiles(t.Context(), true)
	if err == nil || !stale || len(ps) != 0 {
		t.Fatal(ps, stale, err)
	}
	p.fail = false
	p.items = []*pb.ProfileProjection{profile("new")}
	ps, stale, err = s.Profiles(t.Context(), false)
	if err != nil || stale || ps[0].Name != "new" {
		t.Fatal(ps, stale, err)
	}
}
func TestSettingsDefaultsNeverGuessAmbiguousOrIncompatibleSelection(t *testing.T) {
	ps, err := checkedProfiles([]*pb.ProfileProjection{profile("one"), profile("two")})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ResolveDefaults(config.Defaults{}, ps); ok {
		t.Fatal("guessed a Profile")
	}
	got, ok := ResolveDefaults(config.Defaults{Profile: "two"}, ps)
	if !ok || got.Model != "model" || got.Effort != "medium" {
		t.Fatal(got, ok)
	}
	ps[1].Models[0].Default = false
	if _, ok := ResolveDefaults(config.Defaults{Profile: "two"}, ps); ok {
		t.Fatal("invented model default")
	}
	bad := profile("bad")
	bad.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_INCOMPATIBLE
	out, err := checkedProfiles([]*pb.ProfileProjection{bad})
	if err != nil || len(out) != 0 {
		t.Fatal(out, err)
	}
}
func TestSettingsRetainsUnverifiedRuntimeAndAdvertisedDefaults(t *testing.T) {
	newer := profile("newer")
	newer.Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_UNVERIFIED
	newer.RuntimeVersion = proto.String("0.172.1")
	newer.Models[0].ModelId = "advertised-model"
	old := profile("old")
	old.RuntimeVersion = proto.String("0.171.9")
	items, err := checkedProfiles([]*pb.ProfileProjection{newer, old})
	if err != nil || len(items) != 1 || !items[0].Unverified || items[0].Version != "0.172.1" {
		t.Fatal("eligible Unverified status lost or old version admitted", items, err)
	}
	defaults, ok := ResolveDefaults(config.Defaults{}, items)
	if !ok || defaults.Profile != "newer" || defaults.Model != "advertised-model" || defaults.Effort != "medium" {
		t.Fatal("advertised defaults replaced by fixture selection", defaults, ok)
	}
}

func captureFile(t *testing.T, root string) *pb.ProvisioningInput {
	t.Helper()
	in := &pb.ProvisioningInput{Workspace: &pb.WorkspaceRef{AbsolutePath: root, ExpectedWorkspaceId: "workspace"}, Selection: &pb.ProvisioningSelection{ProfileName: "default", RoleName: "general", PolicyName: "policy", Configuration: &pb.AdmittedConfiguration{Model: "model", Effort: "medium", PurposeKind: pb.PurposeKind_PURPOSE_KIND_INTERACTIVE, ExecutionLane: pb.ExecutionLane_EXECUTION_LANE_DEDICATED, RequestedAccess: pb.CreationMode_CREATION_MODE_WRITABLE}}, Instructions: &pb.CapturedInstructions{RoleName: "general"}}
	body, err := protojson.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	container, err := json.Marshal(struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}{"gul.v2.provisioning-inputs/v1", []json.RawMessage{body}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "input.json"), container, 0600); err != nil {
		t.Fatal(err)
	}
	return in
}
func TestSettingsCaptureImportChecksCASProviderAndExactCreationSelection(t *testing.T) {
	s, p := setup(t)
	root := s.Store.Root()
	_ = captureFile(t, root)
	picker := &selection{path: filepath.Join(root, "input.json")}
	s.Picker = picker
	if _, err := s.Choose(t.Context(), "provisioning", 9); !errors.Is(err, config.ErrConflict) || picker.calls != 0 {
		t.Fatal(err, picker.calls)
	}
	p.alter = true
	if _, err := s.Choose(t.Context(), "provisioning", 1); !errors.Is(err, ErrSetupRequired) {
		t.Fatal("changed producer capture accepted", err)
	}
	r, _ := s.Store.Get()
	if r.Revision != 1 || r.ProvisioningFile != "" {
		t.Fatal("partial config commit", r)
	}
	p.alter = false
	r, err := s.Choose(t.Context(), "provisioning", 1)
	if err != nil || r.Revision != 2 || r.ProvisioningFile == "" {
		t.Fatal(r, err)
	}
	input, err := s.SelectProvisioning(t.Context(), "workspace", root, "can_edit", "", "")
	if err != nil || input.Selection.RoleName != "general" {
		t.Fatal(input, err)
	}
	if _, err = s.SelectProvisioning(t.Context(), "different", root, "can_edit", "", ""); err == nil {
		t.Fatal("foreign Workspace")
	}
	if _, err = s.SelectProvisioning(t.Context(), "workspace", root, "can_edit", "other-model", ""); err == nil {
		t.Fatal("invented configuration")
	}
	p.items[0].Compatibility = pb.ProfileCompatibility_PROFILE_COMPATIBILITY_INCOMPATIBLE
	if _, err = s.SelectProvisioning(t.Context(), "workspace", root, "can_edit", "", ""); err == nil {
		t.Fatal("warm cache bypassed fresh GetProfile")
	}
}
func TestSettingsCaptureCASConflictCleansOnlyItsNewUnreferencedCopy(t *testing.T) {
	s, p := setup(t)
	root := s.Store.Root()
	_ = captureFile(t, root)
	s.Picker = &selection{path: filepath.Join(root, "input.json")}
	p.beforeValidate = func() {
		p.beforeValidate = nil
		if _, err := s.Store.Update(1, func(r *config.Record) error { r.Defaults.EnterToSend = true; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Choose(t.Context(), "provisioning", 1); !errors.Is(err, config.ErrConflict) {
		t.Fatal(err)
	}
	saved, err := s.Store.Get()
	if err != nil || saved.ProvisioningFile != "" || !saved.Defaults.EnterToSend {
		t.Fatal(saved, err)
	}
	files, err := filepath.Glob(filepath.Join(root, "provisioning-*.json"))
	if err != nil || len(files) != 0 {
		t.Fatal("rejected import retained its new copy", files, err)
	}
	if _, err := os.Stat(filepath.Join(root, "input.json")); err != nil {
		t.Fatal("deleted operator source", err)
	}
}

func TestSettingsRootAndPolicyFlagsKeepSavedEditsPending(t *testing.T) {
	s, _ := setup(t)
	s.Effective.WorkspaceRoots = []string{"/effective"}
	s.Effective.Policies = []string{"effective-policy"}
	s.Explicit["workspace-root"] = true
	s.Explicit["policy"] = true
	_, err := s.Store.Update(1, func(r *config.Record) error {
		r.WorkspaceRoots = []string{"/saved"}
		r.Policies = []string{"saved-policy"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.ActiveHost().WorkspaceRoots[0] != "/effective" || s.ApprovedPolicies()[0] != "effective-policy" {
		t.Fatal("lost flag precedence")
	}
	delete(s.Explicit, "workspace-root")
	delete(s.Explicit, "policy")
	if s.ActiveHost().WorkspaceRoots[0] != "/saved" || s.ApprovedPolicies()[0] != "saved-policy" {
		t.Fatal("safe allowlist/default updates did not apply")
	}
}

func TestSettingsLegacyPreparedFileAndManagedSelectionBoundary(t *testing.T) {
	svc, p := setup(t)
	root := svc.Store.Root()
	captureFile(t, root)
	body, err := os.ReadFile(filepath.Join(root, "input.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "provisioning-input.json"), body, 0600); err != nil {
		t.Fatal(err)
	}
	current, err := svc.Store.Update(1, func(r *config.Record) error {
		r.Defaults.Profile = ""
		r.Defaults.Role = ""
		r.Defaults.Policy = ""
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	input, err := svc.SelectProvisioning(t.Context(), "workspace", root, "can_edit", "", "")
	if err != nil || input.GetSelection().GetRoleName() != "general" {
		t.Fatal("existing host prerequisite lost", input, err)
	}
	p.items = append(p.items, profile("other"))
	options, err := svc.CreationOptions(t.Context(), "workspace", root, "can_edit")
	if err != nil || len(options) != 1 || options[0].Profile != "default" || options[0].Model != "model" || options[0].Effort != "medium" {
		t.Fatal("exact capture did not select its own Profile", options, err)
	}
	p.items[0].Models[0].SupportedEfforts = []string{"high"}
	if _, _, err := svc.Profiles(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	options, err = svc.CreationOptions(t.Context(), "workspace", root, "can_edit")
	if err != nil || len(options) != 0 {
		t.Fatal("another Profile advertised the captured effort", options, err)
	}
	current, err = svc.Store.Update(current.Revision, func(r *config.Record) error { r.Defaults.Effort = "high"; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SelectProvisioning(t.Context(), "workspace", root, "can_edit", "", ""); err == nil {
		t.Fatal("fixed-file prerequisite ignored a saved default", err)
	}
	if _, err = svc.Store.Update(current.Revision, func(r *config.Record) error { r.Defaults.Profile = "default"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.SelectProvisioning(t.Context(), "workspace", root, "can_edit", "", ""); !errors.Is(err, ErrSetupRequired) {
		t.Fatal("managed selection silently used fixed-file fallback", err)
	}
}

func TestSettingsImportIgnoresInterruptedCopyAndRetainsAmbiguousRoles(t *testing.T) {
	svc, _ := setup(t)
	root := svc.Store.Root()
	in := captureFile(t, root)
	source := filepath.Join(root, "input.json")
	orphan := filepath.Join(root, "provisioning-interrupted.json")
	if err := os.WriteFile(orphan, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	other := proto.Clone(in).(*pb.ProvisioningInput)
	other.Selection.RoleName = "other"
	other.Instructions.RoleName = "other"
	a, _ := protojson.Marshal(in)
	b, _ := protojson.Marshal(other)
	body, _ := json.Marshal(struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}{"gul.v2.provisioning-inputs/v1", []json.RawMessage{a, b}})
	if err := os.WriteFile(source, body, 0600); err != nil {
		t.Fatal(err)
	}
	current, err := svc.Store.Update(1, func(r *config.Record) error {
		r.Defaults.Role = ""
		r.Defaults.Policy = ""
		r.SetupComplete = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Picker = &selection{path: source}
	saved, err := svc.Choose(t.Context(), "provisioning", current.Revision)
	if err != nil || saved.ProvisioningFile == "" || saved.ProvisioningFile == filepath.Base(orphan) || saved.Defaults.Role != "" || saved.Defaults.Policy != "" || !saved.SetupComplete {
		t.Fatal("import guessed Role or reused incomplete file", saved, err)
	}
	if _, err = os.Stat(orphan); err != nil {
		t.Fatal("removed an earlier copy", err)
	}
}
