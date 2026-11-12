package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrMetadataInvalid     = errors.New("invalid presentation request")
	ErrMetadataBusy        = errors.New("workspace has live or unresolved sessions")
	ErrMetadataNotFound    = errors.New("presentation not found")
	ErrMetadataUnavailable = errors.New("presentation persistence unavailable")
)

// Metadata and Navigation are Gul-owned presentation, never provider authority.
type Metadata struct {
	SubjectID, WorkspaceID, DisplayName string
	Favorite, Hidden                    bool
}
type Navigation struct{ WorkspaceID, SessionID string }
type MetadataRepository interface {
	Workspace(context.Context, string, string) (Metadata, error)
	RenameWorkspace(context.Context, string, string, string) error
	SetWorkspaceFavorite(context.Context, string, string, bool) error
	SetWorkspaceHidden(context.Context, string, string, bool) error
	RemoveWorkspace(context.Context, string, string) error
	Navigation(context.Context, string) (Navigation, error)
	SetNavigation(context.Context, string, Navigation) error
}
type MetadataService struct{ repo MetadataRepository }

func NewMetadata(repo MetadataRepository) *MetadataService { return &MetadataService{repo: repo} }

func (s *MetadataService) Workspace(ctx context.Context, subject, id string) (Metadata, error) {
	if s == nil || s.repo == nil || subject == "" || id == "" {
		return Metadata{}, ErrMetadataInvalid
	}
	entry, err := s.repo.Workspace(ctx, subject, id)
	return entry, metadataError(err)
}
func (s *MetadataService) RenameWorkspace(ctx context.Context, subject, id, name string) (Metadata, error) {
	if s == nil || s.repo == nil || subject == "" || id == "" || !ValidName(name) {
		return Metadata{}, ErrMetadataInvalid
	}
	if err := s.repo.RenameWorkspace(ctx, subject, id, name); err != nil {
		return Metadata{}, metadataError(err)
	}
	return s.Workspace(ctx, subject, id)
}
func (s *MetadataService) SetWorkspaceFavorite(ctx context.Context, subject, id string, favorite bool) (Metadata, error) {
	if s == nil || s.repo == nil || subject == "" || id == "" {
		return Metadata{}, ErrMetadataInvalid
	}
	if err := s.repo.SetWorkspaceFavorite(ctx, subject, id, favorite); err != nil {
		return Metadata{}, metadataError(err)
	}
	return s.Workspace(ctx, subject, id)
}
func (s *MetadataService) SetWorkspaceHidden(ctx context.Context, subject, id string, hidden bool) (Metadata, error) {
	if s == nil || s.repo == nil || subject == "" || id == "" {
		return Metadata{}, ErrMetadataInvalid
	}
	if err := s.repo.SetWorkspaceHidden(ctx, subject, id, hidden); err != nil {
		return Metadata{}, metadataError(err)
	}
	return s.Workspace(ctx, subject, id)
}
func (s *MetadataService) RemoveWorkspace(ctx context.Context, subject, id string) error {
	if s == nil || s.repo == nil || subject == "" || id == "" {
		return ErrMetadataInvalid
	}
	return metadataError(s.repo.RemoveWorkspace(ctx, subject, id))
}
func (s *MetadataService) Navigation(ctx context.Context, subject string) (Navigation, error) {
	if s == nil || s.repo == nil || subject == "" {
		return Navigation{}, ErrMetadataInvalid
	}
	value, err := s.repo.Navigation(ctx, subject)
	return value, metadataError(err)
}
func (s *MetadataService) SetNavigation(ctx context.Context, subject string, value Navigation) (Navigation, error) {
	if s == nil || s.repo == nil || subject == "" || value.SessionID != "" && value.WorkspaceID == "" {
		return Navigation{}, ErrMetadataInvalid
	}
	if err := s.repo.SetNavigation(ctx, subject, value); err != nil {
		return Navigation{}, metadataError(err)
	}
	return s.Navigation(ctx, subject)
}
func ValidName(name string) bool {
	if !utf8.ValidString(name) || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 120 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func metadataError(err error) error {
	if err == nil || errors.Is(err, ErrMetadataNotFound) || errors.Is(err, ErrMetadataInvalid) || errors.Is(err, ErrMetadataBusy) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrMetadataUnavailable, err)
}
