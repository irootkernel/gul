package composition

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v2"
	"github.com/rootkernel/gul/contract/port"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
)

type v2WorkspaceFixture struct {
	provider.PublicV2Port
	calls int
}

func (p *v2WorkspaceFixture) InspectWorkspace(_ context.Context, q *pb.InspectWorkspaceRequest) (*pb.InspectWorkspaceResponse, error) {
	p.calls++
	return &pb.InspectWorkspaceResponse{WorkspaceId: "v2-workspace", CanonicalPath: &pb.PathProjection{Value: &pb.PathProjection_Utf8Path{Utf8Path: q.AbsolutePath}}, Status: pb.WorkspaceInspectionStatus_WORKSPACE_INSPECTION_STATUS_COMPATIBLE}, nil
}

type refusedLegacyWorkspace struct {
	port.PublicContractPort
	calls int
}

func (p *refusedLegacyWorkspace) InspectWorkspace(context.Context, *v1.InspectWorkspaceRequest) (*v1.InspectWorkspaceResponse, error) {
	p.calls++
	return nil, errors.New("v1 unavailable")
}

func TestQualifiedV2UsesV2WorkspaceEvenWithLegacyLifecyclePort(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "gul-v2-composition-")
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	store, err := storage.Open(t.Context(), filepath.Join(root, "gul.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Auth().CreateAccount(t.Context(), "owner", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	v2 := &v2WorkspaceFixture{}
	legacy := &refusedLegacyWorkspace{}
	r, err := NewQualifiedV2(store, Config{Port: legacy, V2Port: v2, Carriers: &countedCarriers{}, Roots: []string{root}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	attached, err := r.Workspaces.RegisterFromAllowlistPath(t.Context(), "owner", "root-1", ".")
	if err != nil || attached.ProviderID != "v2-workspace" || v2.calls == 0 || legacy.calls != 0 {
		t.Fatal("v2 runtime used unavailable v1 workspace path", err)
	}
	if _, err = r.Workspaces.Revalidate(t.Context(), "owner", attached.ID); err != nil || legacy.calls != 0 {
		t.Fatal("v2 revalidation used v1", err)
	}
}
