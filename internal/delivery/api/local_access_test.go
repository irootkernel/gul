package api

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/rootkernel/gul/api/generated/go/gul/v2"
	"github.com/rootkernel/gul/internal/app"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/workspace"
)

// Retains the original failure taxonomy and no-provider-probe assertions on
// the current handlers, after retiring the browser-v1 handler wrappers.
func TestLocalAccessPreservesFailureClassesAcrossHandlers(t *testing.T) {
	for _, row := range []struct {
		name        string
		persistence app.PersistencePort
		authorize   app.AuthorizationPort
		stopped     bool
		code        connect.Code
		domain      pb.ErrorCode
		action      pb.ActionClass
	}{
		{"stopped", ready{}, allow{}, true, connect.CodeUnavailable, pb.ErrorCode_ERROR_CODE_SOURCE_UNAVAILABLE, pb.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"persistence unavailable", unavailable{}, allow{}, false, connect.CodeUnavailable, pb.ErrorCode_ERROR_CODE_PERSISTENCE_UNAVAILABLE, pb.ActionClass_ACTION_CLASS_OPERATOR_REPAIR},
		{"unauthorized", ready{}, deny{}, false, connect.CodePermissionDenied, pb.ErrorCode_ERROR_CODE_UNAUTHORIZED, pb.ActionClass_ACTION_CLASS_ABORT},
		{"provider offline", ready{}, allow{}, false, 0, 0, 0},
	} {
		t.Run(row.name, func(t *testing.T) {
			provider := &unavailableCounter{}
			core := app.NewCore(app.Dependencies{Provider: provider, Persistence: row.persistence, Authorization: row.authorize})
			if !row.stopped {
				if err := core.Start(t.Context()); err != nil {
					t.Fatal(err)
				}
				defer core.Stop(context.Background())
			}
			principal := func(context.Context) (app.Principal, error) { return app.Principal{Subject: "owner"}, nil }
			read := &ReadHandler{Core: core, Engine: engine.New(nil, nil, nil, nil), Principal: principal}
			ws := &WorkspaceV2Handler{Local: &WorkspaceHandler{Core: core, Metadata: workspace.NewMetadata(nil), Principal: principal}}
			for name, access := range map[string]func(context.Context) (string, error){"read": read.access, "workspace": ws.local, "diagnostics": func(ctx context.Context) (string, error) { return localAccess(ctx, core, principal) }} {
				t.Run(name, func(t *testing.T) {
					subject, err := access(t.Context())
					if row.code == 0 {
						if err != nil || subject != "owner" {
							t.Fatal(subject, err)
						}
					} else {
						assertWorkspaceError(t, err, row.code, row.domain, row.action)
						if subject != "" {
							t.Fatal("failed access returned subject")
						}
					}
				})
			}
			if provider.calls != 0 {
				t.Fatal("local access probed provider")
			}
		})
	}
}
