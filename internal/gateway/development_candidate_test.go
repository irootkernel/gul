package gateway

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDevelopmentCandidateRefusesBeforeFilesystemEffects(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "not-created")
	for _, selection := range []string{"arbitrary-image", FixedH3Candidate, CurrentQualificationCandidate, NativeSpecialistCandidate, Codex169Candidate} {
		g := New(Config{Executable: "/does/not/exist", Home: home, DevelopmentCandidate: selection})
		g.lifetime = t.Context()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err := g.startChild(ctx)
		cancel()
		if !errors.Is(err, ErrIdentity) {
			t.Fatalf("selection %q: %v", selection, err)
		}
		if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("refused selection created provider state")
		}
	}
}

func TestDevelopmentCandidateIsClosedAndDoesNotReplacePublishedPin(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	for selection, expected := range map[string]string{
		FixedH3Candidate:              FixedH3SHA256,
		CurrentQualificationCandidate: CurrentQualificationSHA256,
		NativeSpecialistCandidate:     NativeSpecialistSHA256,
		Codex169Candidate:             Codex169SHA256,
		StartupAncestryCandidate:      StartupAncestrySHA256,
		StartupOwnershipCandidate:     StartupOwnershipSHA256,
		FinalCodex169Candidate:        FinalCodex169SHA256,
		StartupQuiescenceCandidate:    StartupQuiescenceSHA256,
		PreviousH3ReleaseCandidate:    PreviousH3ReleaseSHA256,
		H3ReleaseCandidate:            H3ReleaseSHA256,
	} {
		g := New(Config{Executable: "/absolute/image", Home: home, DevelopmentCandidate: selection})
		digest, err := g.executableDigest(home)
		if developmentCandidates || selection == FixedH3Candidate || selection == Codex169Candidate || selection == StartupAncestryCandidate || selection == StartupOwnershipCandidate || selection == FinalCodex169Candidate || selection == StartupQuiescenceCandidate || selection == PreviousH3ReleaseCandidate || selection == H3ReleaseCandidate {
			if err != nil || digest != expected {
				t.Fatalf("explicit candidate %q: %q %v", selection, digest, err)
			}
		} else if !errors.Is(err, ErrIdentity) {
			t.Fatal("release build accepted a supplemental candidate")
		}
	}
	published, err := New(Config{}).executableDigest("")
	if err != nil || published != releasedExecutableDigest() || published == FixedH3SHA256 || published == CurrentQualificationSHA256 || published == NativeSpecialistSHA256 || published == Codex169SHA256 || FixedH3SHA256 == CurrentQualificationSHA256 {
		t.Fatal("default released-provider identity changed")
	}
	for _, invalid := range []Config{
		{Executable: "/absolute/image", Home: home, DevelopmentCandidate: "unknown"},
		{Executable: "dolgorae", Home: home, DevelopmentCandidate: FixedH3Candidate},
		{Executable: "/absolute/image", DevelopmentCandidate: FixedH3Candidate},
	} {
		if _, err := New(invalid).executableDigest(home); !errors.Is(err, ErrIdentity) {
			t.Fatal("implicit or unqualified candidate admitted")
		}
	}
	if err = os.Chmod(home, 0755); err != nil {
		t.Fatal(err)
	}
	if ValidateDevelopmentCandidate(FixedH3Candidate, home) == nil {
		t.Fatal("publicly accessible candidate HOME admitted")
	}
}

func TestDevelopmentCandidateWrongImagePrecedesAllStartupEffects(t *testing.T) {
	for _, selection := range []string{FixedH3Candidate, CurrentQualificationCandidate, NativeSpecialistCandidate, Codex169Candidate, StartupAncestryCandidate, StartupOwnershipCandidate, FinalCodex169Candidate, StartupQuiescenceCandidate, PreviousH3ReleaseCandidate, H3ReleaseCandidate} {
		t.Run(selection, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			home := filepath.Join(root, "home")
			if err := os.Mkdir(home, 0700); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(root, "wrong-image")
			if err := os.WriteFile(source, []byte("wrong candidate bytes"), 0700); err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(root, "alias")
			if err := os.Symlink(source, alias); err != nil {
				t.Fatal(err)
			}
			for _, executable := range []string{source, alias} {
				prior := &exec.Cmd{}
				g := New(Config{Executable: executable, Home: home, DevelopmentCandidate: selection})
				g.lifetime = t.Context()
				g.child = prior
				if err := g.startChild(t.Context()); !errors.Is(err, ErrIdentity) {
					t.Fatal("wrong image reached startup", err)
				}
				if g.child != prior || len(g.starts) != 0 {
					t.Fatal("rejected input changed prior child or restart accounting")
				}
				if _, err := os.Lstat(filepath.Join(home, "Library")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("rejected input reached cache/orphan preparation", err)
				}
			}
		})
	}
}

func TestDevelopmentCandidateRejectsHomeAlias(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err = os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err = os.Symlink(home, alias); err != nil {
		t.Fatal(err)
	}
	if ValidateDevelopmentCandidate(FixedH3Candidate, alias) == nil {
		t.Fatal("symlink candidate HOME admitted")
	}
}
