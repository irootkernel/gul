package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rootkernel/gul/internal/gateway"
)

func TestCandidateCommandHasNoInstallationOrImplicitSelection(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"desktop", "launchd-plist", "diagnose"} {
		if err := guardCandidateCommand(mode, false, gateway.FixedH3Candidate, home, "/image", "/scratch", "/default", ""); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatalf("%s admitted candidate: %v", mode, err)
		}
	}
	for _, input := range []struct {
		release                                       bool
		selection, providerHome, image, data, tailnet string
	}{
		{true, gateway.FixedH3Candidate, home, "/image", "/scratch", ""},
		{false, "", home, "/image", "/scratch", ""},
		{false, "unlisted", home, "/image", "/scratch", ""},
		{false, gateway.FixedH3Candidate, home, "from-path", "/scratch", ""},
		{false, gateway.FixedH3Candidate, home, "/image", "/default", ""},
		{false, gateway.FixedH3Candidate, home, "/image", "/scratch", "node.example:443"},
	} {
		if err := guardCandidateCommand("serve", input.release, input.selection, input.providerHome, input.image, input.data, "/default", input.tailnet); !errors.Is(err, gateway.ErrIdentity) {
			t.Fatalf("unsafe candidate command admitted: %+v %v", input, err)
		}
	}
	if err := guardCandidateCommand("serve", releaseBuild, gateway.FixedH3Candidate, home, "/image", "/scratch", "/default", ""); releaseBuild && err == nil || !releaseBuild && err != nil {
		t.Fatalf("explicit isolated candidate build boundary: %v", err)
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal("candidate validation wrote provider state")
	}
}
