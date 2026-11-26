package dolgoraev2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"github.com/rootkernel/gul/internal/workspace"
)

// WorkspaceInspector implements workspace.Provider for Dolgorae v2.
// Any readable local directory is compatible without legacy v0.1 provisioning.
type WorkspaceInspector struct {
	Client *Client
}

func (w WorkspaceInspector) InspectWorkspace(ctx context.Context, path string, _ *string) (workspace.Inspection, error) {
	if w.Client == nil {
		return workspace.Inspection{}, workspace.ErrProviderUnavailable
	}
	if _, err := w.Client.Health(ctx); err != nil {
		return workspace.Inspection{}, workspace.ErrProviderUnavailable
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return workspace.Inspection{}, err
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return workspace.Inspection{}, os.ErrNotExist
	}
	sum := sha256.Sum256([]byte(canonical))
	return workspace.Inspection{
		CanonicalRoot: canonical,
		ProviderID:    "ws-" + hex.EncodeToString(sum[:12]),
		Compatible:    true,
	}, nil
}

var _ workspace.Provider = WorkspaceInspector{}
