package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// LocalInspector identifies Workspace directories without contacting a provider.
type LocalInspector struct{}

func (LocalInspector) InspectWorkspace(ctx context.Context, path string, _ *string) (Inspection, error) {
	if err := ctx.Err(); err != nil {
		return Inspection{}, err
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Inspection{}, err
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return Inspection{}, err
	}
	if !info.IsDir() {
		return Inspection{}, os.ErrNotExist
	}
	sum := sha256.Sum256([]byte(canonical))
	return Inspection{
		CanonicalRoot: canonical,
		ProviderID:    "ws-" + hex.EncodeToString(sum[:12]),
		Compatible:    true,
	}, nil
}

var _ Provider = LocalInspector{}
