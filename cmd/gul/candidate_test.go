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
		{true, gateway.CurrentQualificationCandidate, home, "/image", "/scratch", ""},
		{true, gateway.NativeSpecialistCandidate, home, "/image", "/scratch", ""},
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
	if err := guardCandidateCommand("serve", releaseBuild, gateway.FixedH3Candidate, home, "/image", "/scratch", "/default", ""); err != nil {
		t.Fatalf("explicit isolated candidate build boundary: %v", err)
	}
	for _, release := range []bool{false, true} {
		for _, mode := range []string{"serve", "desktop"} {
			if err := guardCandidateCommand(mode, release, gateway.Codex169Candidate, home, "/image", "/scratch", "/default", ""); err != nil {
				t.Fatal("approved isolated successor refused", mode, err)
			}
		}
		for _, mode := range []string{"launchd-plist", "diagnose"} {
			if err := guardCandidateCommand(mode, release, gateway.Codex169Candidate, home, "/image", "/scratch", "/default", ""); !errors.Is(err, gateway.ErrIdentity) {
				t.Fatal("successor admitted outside explicit qualification modes", mode, err)
			}
		}
	}
	for _, release := range []bool{false, true} {
		for _, selection := range []string{gateway.FixedH3Candidate, gateway.CurrentQualificationCandidate, gateway.NativeSpecialistCandidate, "unlisted"} {
			if err := guardCandidateCommand("desktop", release, selection, home, "/image", "/scratch", "/default", ""); !errors.Is(err, gateway.ErrIdentity) {
				t.Fatalf("unapproved desktop selector admitted: %q %v", selection, err)
			}
		}
		for _, input := range []struct {
			image, data, tailnet string
		}{
			{"from-path", "/scratch", ""},
			{"/image", "/default", ""},
			{"/image", "/scratch", "node.example:443"},
		} {
			if err := guardCandidateCommand("desktop", release, gateway.Codex169Candidate, home, input.image, input.data, "/default", input.tailnet); !errors.Is(err, gateway.ErrIdentity) {
				t.Fatalf("unsafe desktop command admitted: %+v %v", input, err)
			}
		}
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatal("candidate validation wrote provider state")
	}
}
