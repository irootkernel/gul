package storage

import (
	"testing"
	"time"

	bindingmodel "github.com/rootkernel/gul/internal/controller/model"
	typedobservation "github.com/rootkernel/gul/internal/provider/observation"
	"github.com/rootkernel/gul/internal/workspace"
)

func observationBinding(t *testing.T, s *Store) typedobservation.Binding {
	t.Helper()
	ctx := t.Context()
	if err := s.Auth().CreateAccount(ctx, "owner", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.Presentation().CreateAttachment(ctx, workspace.Attachment{SubjectID: "owner", ID: "ws", CanonicalRoot: "/workspace", ProviderID: "provider-workspace", FileDevice: "1", FileInode: "2", DisplayName: "Workspace"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Presentation().InsertBinding(ctx, bindingmodel.Binding{SubjectID: "owner", ID: "session", WorkspaceID: "ws", RunID: "run", ControllerBindingID: "controller", ProviderSessionID: "provider-session"}); err != nil {
		t.Fatal(err)
	}
	return typedobservation.Binding{SubjectID: "owner", SessionID: "session", ProviderID: "dolgorae", RunID: "run", WorkspaceID: "provider-workspace", AbsoluteRoot: "/workspace"}
}
