package composition

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	pb "github.com/rootkernel/gul/contract/generated/go/dolgorae/public/v1"
	"github.com/rootkernel/gul/contract/scenario"
	"github.com/rootkernel/gul/internal/controller"
	"github.com/rootkernel/gul/internal/engine"
	"github.com/rootkernel/gul/internal/storage"
)

func TestV2ControllerRequiresOneExplicitApprovedLaunchPolicy(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	home, work := filepath.Join(root, "home"), filepath.Join(root, "workspace")
	for _, path := range []string{home, work} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	db, err := storage.Open(t.Context(), filepath.Join(root, "gul.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const subject = "v2-policy-owner"
	if err := db.Auth().CreateAccount(t.Context(), subject, time.Now()); err != nil {
		t.Fatal(err)
	}
	caps, err := scenario.NewRealtime().GetCapabilities(t.Context(), &pb.GetCapabilitiesRequest{MinimumProtocolVersion: 1, MaximumProtocolVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	store, err := controller.New(t.Context(), db, home, []string{work}, caps)
	if err != nil {
		t.Fatal(err)
	}
	for _, policies := range [][]string{nil, {""}, {"first", "second"}} {
		adapter := v2ControllerAdapter{controllers: store, policies: policies}
		got, err := adapter.Allocate(t.Context(), subject)
		if !errors.Is(err, engine.ErrSetupRequired) || got.BindingID != "" {
			t.Fatal("unselected or ambiguous launch policy allocated a credential", err)
		}
	}
	adapter := v2ControllerAdapter{controllers: store, policies: []string{"explicit-approved"}}
	got, err := adapter.Allocate(t.Context(), subject)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(got.Carrier.AbsolutePath)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(body)
	var credential struct {
		Launch *struct {
			UseCase string `json:"use_case"`
			Policy  string `json:"specialist_policy_name"`
		} `json:"orchestration_launch"`
	}
	if err := json.Unmarshal(body, &credential); err != nil {
		t.Fatal(err)
	}
	if credential.Launch == nil || credential.Launch.UseCase != "dolgorae_orchestrated_session" || credential.Launch.Policy != "explicit-approved" {
		t.Fatal("configured launch intent was not preserved")
	}
}
