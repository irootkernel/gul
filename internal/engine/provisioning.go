package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"unicode/utf8"

	clientv2 "github.com/rootkernel/gul/contract/generated/go/clientv2"
	publicv2 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/internal/provider"
	"google.golang.org/protobuf/proto"
)

const maxProvisioningFileBytes = 1 << 20

// ProvisioningSelector selects an admitted H1 ProvisioningInput snapshot for
// the requested workspace, creation mode ("can_edit" or "read_only"), model, and effort.
type ProvisioningSelector func(ctx context.Context, providerWorkspaceID, canonicalRoot, mode, model, effort string) (*publicv2.ProvisioningInput, error)

type CreationOption struct {
	Profile string
	Model   string
	Effort  string
}

func AvailableProvisioningOptions(items []*publicv2.ProvisioningInput, workspace, root, mode string) []CreationOption {
	access, ok := creationModeEnum(mode)
	if !ok {
		return nil
	}
	type combination struct{ model, effort string }
	counts := make(map[combination]int)
	var candidates []CreationOption
	for _, item := range items {
		if !matchesProvisioningCandidate(item, workspace, root, access, "", "") {
			continue
		}
		sel := item.GetSelection()
		config := sel.GetConfiguration()
		option := CreationOption{Profile: sel.GetProfileName(), Model: config.GetModel(), Effort: config.GetEffort()}
		if option.Model != "" && option.Effort != "" && option.Profile != "" {
			candidates = append(candidates, option)
			counts[combination{option.Model, option.Effort}]++
		}
	}
	return slices.DeleteFunc(candidates, func(option CreationOption) bool {
		return counts[combination{option.Model, option.Effort}] != 1
	})
}

// LoadProvisioningFromFile reads an owner-only private provisioning-input.json
// containing a bounded list of exact H1 ProvisioningInput snapshots and selects
// the single matching snapshot for the requested workspace, mode, model, and effort.
func LoadProvisioningFromFile(filePath, providerWorkspaceID, canonicalRoot, mode, model, effort string) (*publicv2.ProvisioningInput, error) {
	items, err := LoadProvisioningInputs(filePath)
	if err != nil {
		return nil, err
	}
	return SelectProvisioningInput(items, providerWorkspaceID, canonicalRoot, mode, model, effort)
}

// LoadProvisioningInputs reads only exact host-prepared captures. It never
// derives instruction identities or changes an admitted selection.
func LoadProvisioningInputs(filePath string) ([]*publicv2.ProvisioningInput, error) {
	if filePath == "" || !filepath.IsAbs(filePath) || filepath.Clean(filePath) != filePath {
		return nil, ErrSetupRequired
	}
	if err := validatePrivateDir(filepath.Dir(filePath)); err != nil {
		return nil, ErrSetupRequired
	}
	info, err := os.Lstat(filePath)
	if err != nil {
		return nil, ErrSetupRequired
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Getuid() || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrSetupRequired
	}
	if info.Size() <= 0 || info.Size() > maxProvisioningFileBytes {
		return nil, ErrSetupRequired
	}
	fd, err := syscall.Open(filePath, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, ErrSetupRequired
	}
	f := os.NewFile(uintptr(fd), filePath)
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || opened.Mode().Perm() != 0600 || !os.SameFile(info, opened) {
		return nil, ErrSetupRequired
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxProvisioningFileBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxProvisioningFileBytes || !utf8.Valid(raw) {
		return nil, ErrSetupRequired
	}
	rawItems, err := parseProvisioningContainer(raw)
	if err != nil || len(rawItems) == 0 || len(rawItems) > 64 {
		return nil, ErrSetupRequired
	}
	var candidates []*publicv2.ProvisioningInput
	for _, rawItem := range rawItems {
		var item publicv2.ProvisioningInput
		if err := clientv2.Decode(rawItem, &item); err != nil {
			return nil, ErrSetupRequired
		}
		candidates = append(candidates, &item)
	}
	return candidates, nil
}

func parseProvisioningContainer(raw []byte) ([]json.RawMessage, error) {
	var container struct {
		Schema string            `json:"schema"`
		Inputs []json.RawMessage `json:"inputs"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, ErrSetupRequired
	}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return nil, ErrSetupRequired
		}
		seen[key] = true
		switch key {
		case "schema":
			err = decoder.Decode(&container.Schema)
		case "inputs":
			err = decoder.Decode(&container.Inputs)
		default:
			return nil, ErrSetupRequired
		}
		if err != nil {
			return nil, ErrSetupRequired
		}
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') || container.Schema != "gul.v2.provisioning-inputs/v1" {
		return nil, ErrSetupRequired
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, ErrSetupRequired
	}
	return container.Inputs, nil
}

// SelectProvisioningInput matches an unchanged H1 ProvisioningInput entry for
// the inspected workspace, requested creation mode, model, and effort.
func SelectProvisioningInput(items []*publicv2.ProvisioningInput, providerWorkspaceID, canonicalRoot, mode, model, effort string) (*publicv2.ProvisioningInput, error) {
	wantAccess, ok := creationModeEnum(mode)
	if !ok || providerWorkspaceID == "" || canonicalRoot == "" {
		return nil, ErrSetupRequired
	}
	var matched []*publicv2.ProvisioningInput
	for _, item := range items {
		if !matchesProvisioningCandidate(item, providerWorkspaceID, canonicalRoot, wantAccess, model, effort) {
			continue
		}
		matched = append(matched, item)
	}
	if len(matched) != 1 {
		return nil, ErrSetupRequired
	}
	return proto.Clone(matched[0]).(*publicv2.ProvisioningInput), nil
}

func creationModeEnum(mode string) (publicv2.CreationMode, bool) {
	switch mode {
	case "can_edit":
		return publicv2.CreationMode_CREATION_MODE_WRITABLE, true
	case "read_only":
		return publicv2.CreationMode_CREATION_MODE_READ_ONLY, true
	default:
		return publicv2.CreationMode_CREATION_MODE_UNSPECIFIED, false
	}
}

func matchesProvisioningCandidate(item *publicv2.ProvisioningInput, providerWorkspaceID, canonicalRoot string, wantAccess publicv2.CreationMode, model, effort string) bool {
	if item == nil || item.GetWorkspace() == nil || item.GetSelection() == nil || item.GetSelection().GetConfiguration() == nil || item.GetInstructions() == nil {
		return false
	}
	ws := item.GetWorkspace()
	if ws.GetExpectedWorkspaceId() != providerWorkspaceID {
		return false
	}
	if ws.GetAbsolutePath() != canonicalRoot {
		return false
	}
	cfg := item.GetSelection().GetConfiguration()
	if cfg.GetRequestedAccess() != wantAccess ||
		cfg.GetExecutionLane() != publicv2.ExecutionLane_EXECUTION_LANE_DEDICATED ||
		cfg.GetPurposeKind() != publicv2.PurposeKind_PURPOSE_KIND_INTERACTIVE {
		return false
	}
	if model != "" && cfg.GetModel() != model {
		return false
	}
	if effort != "" && cfg.GetEffort() != effort {
		return false
	}
	return true
}

func validateProvisioningWithProvider(ctx context.Context, port provider.PublicV2Port, input *publicv2.ProvisioningInput, providerWorkspaceID, canonicalRoot, mode, model, effort string) (*publicv2.ProvisioningInput, error) {
	wantAccess, ok := creationModeEnum(mode)
	if !ok || port == nil || !matchesProvisioningCandidate(input, providerWorkspaceID, canonicalRoot, wantAccess, model, effort) {
		return nil, ErrSetupRequired
	}
	prepared := proto.Clone(input).(*publicv2.ProvisioningInput)
	selection := prepared.GetSelection()
	profile, err := port.GetProfile(ctx, &publicv2.GetProfileRequest{ProfileName: selection.GetProfileName()})
	if err != nil {
		return nil, err
	}
	server := profile.GetContext().GetServerInstanceId()
	current := profile.GetProfile()
	if server == "" || current.GetName() != selection.GetProfileName() || !provider.CreationProfileEligible(current) {
		return nil, ErrSetupRequired
	}
	cfg := selection.GetConfiguration()
	matches := 0
	for _, model := range current.GetModels() {
		if model.GetModelId() == cfg.GetModel() && slices.Contains(model.GetSupportedEfforts(), cfg.GetEffort()) {
			matches++
		}
	}
	if matches != 1 {
		return nil, ErrSetupRequired
	}
	resp, err := port.ValidateProvisioning(ctx, &publicv2.ValidateProvisioningRequest{
		Input: prepared,
	})
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.GetContext().GetServerInstanceId() != server || len(resp.GetBlockers()) > 0 || resp.GetCaptured() == nil || resp.GetCaptured().GetSelection() == nil {
		return nil, ErrSetupRequired
	}
	captured := resp.GetCaptured()
	if !proto.Equal(captured, prepared) {
		return nil, ErrSetupRequired
	}
	return proto.Clone(captured).(*publicv2.ProvisioningInput), nil
}
