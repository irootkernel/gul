package engine

// DirectSessionMetadata is Gul-owned display state. Binding and provider
// identities remain in their separate, immutable authorities.
type DirectSessionMetadata struct {
	SubjectID, SessionID, WorkspaceID, DisplayName string
	Favorite, Archived                             bool
}
