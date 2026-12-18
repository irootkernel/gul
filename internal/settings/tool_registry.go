package settings

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/rootkernel/gul/internal/cockpit/serviceclient"
	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/domain"
	"github.com/rootkernel/gul/internal/workspace"
)

type ToolRow struct {
	ID                             domain.ToolID
	Health                         domain.ToolHealth
	Registration                   *domain.ToolRegistration
	BuiltIn                        bool
	APIVersion                     string
	ObservedContractManifestDigest string
	PollingEnabled                 bool
}

type ToolHealthObservation struct {
	Health                         domain.ToolHealth
	ObservedContractManifestDigest string
	PollingEnabled                 bool
}

func (s *Service) ListTools(dolgorae ToolRow, remote bool) (uint64, []ToolRow, error) {
	return s.ListToolSelection(dolgorae, remote, "", "", nil)
}

// ListToolSelection applies visibility and workspace scope before observing a
// registration. Without an observer, the rows contain only local metadata.
func (s *Service) ListToolSelection(dolgorae ToolRow, remote bool, tool domain.ToolID, workspaceID string, observe func(domain.ToolRegistration, domain.ToolHealth) ToolHealthObservation) (uint64, []ToolRow, error) {
	rec, err := s.Store.Get()
	if err != nil {
		return 0, nil, err
	}
	var rows []ToolRow
	if enabled, _ := s.DolgoraeMode(); (!remote || enabled) && (tool == "" || tool == domain.ToolDolgorae) {
		rows = append(rows, dolgorae)
	}
	for _, id := range domain.ToolIDs() {
		if id == domain.ToolDolgorae || tool != "" && id != tool {
			continue
		}
		reg, ok := rec.Tools[id]
		if remote && (!ok || !reg.Remote) {
			continue
		}
		row := ToolRow{ID: id, Health: domain.ToolUnregistered}
		if ok {
			if workspaceID != "" && len(reg.WorkspaceIDs) != 0 && !slices.Contains(reg.WorkspaceIDs, workspaceID) {
				continue
			}
			row.Registration = &reg
			row.Health = toolHealth(reg, os.Stat, nil)
			if observe != nil {
				obs := observe(reg, row.Health)
				row.Health = obs.Health
				row.ObservedContractManifestDigest = obs.ObservedContractManifestDigest
				row.PollingEnabled = obs.PollingEnabled
			}
		}
		rows = append(rows, row)
	}
	return rec.Revision, rows, nil
}

func (s *Service) SaveTool(ctx context.Context, expected uint64, registration domain.ToolRegistration, subject string, workspaces *workspace.Service) error {
	if registration.ID == domain.ToolGaebokchi && registration.CLI != nil && registration.CLI.DeadlineMillis == 0 {
		registration = registration.Clone()
		registration.CLI.DeadlineMillis = domain.GaebokchiDefaultDeadlineMillis
	}
	if expected == 0 {
		return &ValidationError{Field: "expected_revision", Code: "missing_expected_revision"}
	}
	if registration.Validate() != nil ||
		registration.ID == domain.ToolMulgae && !domain.MulgaeSaveValid(registration) {
		return &ValidationError{Field: "registration", Code: "invalid_tool_registration"}
	}
	if registration.ID == domain.ToolHaeryong {
		socket, err := serviceclient.HaeryongSocketPath(registration.Locator.Path)
		if err != nil {
			if errors.Is(err, serviceclient.ErrSocketPathLength) {
				return &ValidationError{Field: "locator.path", Code: "haeryong_socket_path_too_long", Cause: err}
			}
			return &ValidationError{Field: "locator.path", Code: "tool_path_unavailable", Cause: err}
		}
		// Persist the same physical profile whose socket length was checked.
		registration.Locator.Path = filepath.Dir(filepath.Dir(socket))
	}
	if registration.ID == domain.ToolHaepari {
		socket, err := serviceclient.HaepariSocketPath(registration.Locator.Path)
		if err != nil {
			if errors.Is(err, serviceclient.ErrHaepariSocketPathLength) {
				return &ValidationError{Field: "locator.path", Code: "haepari_socket_path_too_long", Cause: err}
			}
			return &ValidationError{Field: "locator.path", Code: "tool_path_unavailable", Cause: err}
		}
		// Persist the physical root (D14). Connect requires it to stay physical.
		registration.Locator.Path = filepath.Dir(socket)
	}
	if registration.ID == domain.ToolSorage {
		socket, err := serviceclient.SorageSocketPath(registration.Locator.Path)
		if err != nil {
			if errors.Is(err, serviceclient.ErrSorageSocketPathLength) {
				return &ValidationError{Field: "locator.path", Code: "sorage_socket_path_too_long", Cause: err}
			}
			return &ValidationError{Field: "locator.path", Code: "tool_path_unavailable", Cause: err}
		}
		// Persist the physical root whose run/daemon.sock length was checked.
		registration.Locator.Path = filepath.Dir(filepath.Dir(socket))
	}
	if len(registration.WorkspaceIDs) != 0 {
		if workspaces == nil {
			return workspace.ErrSelectionUnavailable
		}
		entries, err := workspaces.List(ctx, subject)
		if err != nil {
			return err
		}
		attached := make(map[string]bool, len(entries))
		for _, entry := range entries {
			attached[entry.ID] = true
		}
		for _, id := range registration.WorkspaceIDs {
			if !attached[id] {
				return &ValidationError{Field: "workspace_ids", Code: "workspace_not_attached"}
			}
		}
	}
	_, err := s.Store.Update(expected, func(rec *config.Record) error {
		if rec.Tools == nil {
			rec.Tools = make(map[domain.ToolID]domain.ToolRegistration)
		}
		rec.Tools[registration.ID] = registration.Clone()
		return nil
	})
	return err
}

// Health uses only file metadata. Observation is optional until readers are available.
func toolHealth(reg domain.ToolRegistration, stat func(string) (fs.FileInfo, error), observation *domain.ToolObservation) domain.ToolHealth {
	if !reg.Enabled {
		return domain.ToolUnavailable
	}
	info, err := stat(reg.Locator.Path)
	if errors.Is(err, fs.ErrNotExist) {
		if reg.Locator.Kind == domain.LocatorSocket {
			return domain.ToolStopped
		}
		return domain.ToolAbsent
	}
	if err != nil {
		return domain.ToolUnavailable
	}
	mode := info.Mode()
	switch reg.Locator.Kind {
	case domain.LocatorBinary:
		if !mode.IsRegular() || mode.Perm()&0111 == 0 {
			return domain.ToolUnavailable
		}
	case domain.LocatorRoot:
		if !info.IsDir() || mode.Perm()&0111 == 0 {
			return domain.ToolUnavailable
		}
	case domain.LocatorSocket:
		if mode&os.ModeSocket == 0 {
			return domain.ToolUnavailable
		}
	}
	if observation != nil {
		return reg.ObservedHealth(*observation)
	}
	return domain.ToolRegistered
}

// BuiltInDolgoraeRow projects the existing default instance without registering it.
func BuiltInDolgoraeRow(socket, apiVersion, digest string, health domain.ToolHealth, enabled bool) ToolRow {
	return ToolRow{
		ID: domain.ToolDolgorae, Health: health, BuiltIn: true, APIVersion: apiVersion,
		Registration: &domain.ToolRegistration{
			ID: domain.ToolDolgorae, Enabled: enabled, Remote: true,
			Locator: domain.ToolLocator{Kind: domain.LocatorSocket, Path: socket},
			Pin:     domain.ToolPin{Kind: domain.PinDigest, Value: digest},
		},
	}
}
