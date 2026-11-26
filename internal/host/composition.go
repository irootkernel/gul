package host

import (
	"context"

	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/delivery/api"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/files"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

func defaultFeatures(core *app.Core, store *storage.Store) api.FeatureHandlers {
	local := store.Presentation()
	return api.FeatureHandlers{
		Reads:       &api.ReadHandler{Core: core, Engine: engine.New(store.V2Meta(), nil, nil, "")},
		Workspace:   &api.WorkspaceHandler{Core: core, Workspaces: workspace.NewService(offlineWorkspace{}, local, nil, nil), Metadata: workspace.NewMetadata(local)},
		Files:       &api.FileHandler{Core: core, Files: files.NewService(local)},
		Diagnostics: &api.DiagnosticsHandler{Core: core, Store: store},
	}
}

type offlineWorkspace struct{}

func (offlineWorkspace) InspectWorkspace(context.Context, string, *string) (workspace.Inspection, error) {
	return workspace.Inspection{}, workspace.ErrProviderUnavailable
}
