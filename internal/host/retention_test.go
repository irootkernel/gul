package host

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	appconfig "github.com/rootkernel/gul/internal/config"
	session "github.com/rootkernel/gul/internal/controller/model"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/gateway"
	"github.com/rootkernel/gul/internal/provider"
	"github.com/rootkernel/gul/internal/storage"
	"github.com/rootkernel/gul/internal/workspace"
)

func TestProductionConversationRetentionUsesSavedPolicyAndPreservesOtherContent(t *testing.T) {
	for _, test := range []struct {
		name string
		days uint32
	}{
		{"legacy-default", 0},
		{"shorter-policy", 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(root, 0700); err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(t.Context(), filepath.Join(root, "gul.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			initial := appconfig.Record{Schema: appconfig.Schema, Revision: 1, Port: 17423, ConversationRetentionDays: test.days}
			if _, err := appconfig.Open(root, initial); err != nil {
				t.Fatal(err)
			}
			saved, err := appconfig.Load(root)
			if err != nil {
				t.Fatal(err)
			}
			effective := appconfig.Effective(saved, appconfig.Record{}, nil)
			assembly, err := assembleGateway(store, Config{DataDirectory: root, SettingsEffective: effective}, gateway.New(gateway.Config{}))
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
			const subject = "retention-owner"
			if err := store.Auth().CreateAccount(t.Context(), subject, now); err != nil {
				t.Fatal(err)
			}
			if err := store.Presentation().CreateAttachment(t.Context(), workspace.Attachment{
				SubjectID: subject, ID: "workspace", CanonicalRoot: "/workspace",
				ProviderID: "provider-workspace", FileDevice: "1", FileInode: "2", DisplayName: "Workspace",
			}); err != nil {
				t.Fatal(err)
			}
			cases := []struct {
				id     string
				age    time.Duration
				closed bool
			}{
				{"older", 31 * 24 * time.Hour, true},
				{"eight-days", 8 * 24 * time.Hour, true},
				{"seven-days", 7 * 24 * time.Hour, true},
				{"recent", 6 * 24 * time.Hour, true},
				{"active", 31 * 24 * time.Hour, false},
			}
			for _, item := range cases {
				if _, err := store.Presentation().InsertBinding(t.Context(), session.Binding{
					SubjectID: subject, ID: item.id, WorkspaceID: "workspace",
					RunID: "run-" + item.id, ControllerBindingID: "controller-" + item.id, ProviderSessionID: "provider-" + item.id,
				}); err != nil {
					t.Fatal(err)
				}
				if _, err := store.Engine().SaveDraft(t.Context(), subject, item.id, 0, "draft-"+item.id); err != nil {
					t.Fatal(err)
				}
				at := now.Add(-item.age)
				batch := engine.Batch{
					Snapshot: provider.Snapshot{Lifecycle: "RUN_LIFECYCLE_IDLE", Mode: "read_only", Closed: item.closed, Head: "1", Revision: 1, At: at},
					Health:   "READY", TimelineCursor: "1", EventCursor: "1",
					Items: []provider.Item{{Cursor: "1", TurnID: "turn-" + item.id, Kind: "assistant", Text: "conversation-" + item.id, At: at}},
				}
				if err := store.Engine().Commit(t.Context(), subject, item.id, batch); err != nil {
					t.Fatal(err)
				}
			}
			// This is the retained production engine and the same method called
			// by its periodic maintenance. The explicit clock avoids real waits.
			if err := assembly.production.reads.PruneConversation(t.Context(), now); err != nil {
				t.Fatal(err)
			}
			for _, item := range cases {
				page, err := store.Engine().Conversation(t.Context(), subject, item.id, "", "", 100)
				if err != nil {
					t.Fatal(err)
				}
				deleted := item.id == "older" || (test.days == 7 && item.id == "eight-days")
				expected := 1
				if deleted {
					expected = 0
				}
				if len(page.Items) != expected {
					t.Fatalf("%s: retained %d items, want %d", item.id, len(page.Items), expected)
				}
				draft, err := store.Engine().GetDraft(t.Context(), subject, item.id)
				if err != nil || draft.Content != "draft-"+item.id {
					t.Fatal("conversation pruning changed a draft", err)
				}
			}
		})
	}
}
