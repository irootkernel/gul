package workspace

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rootkernel/gul/internal/cockpit/anchors"
)

type anchorRepository struct {
	Repository
	entry Attachment
}

func (r anchorRepository) Attachment(_ context.Context, subject, id string) (Attachment, error) {
	if r.entry.SubjectID != subject || r.entry.ID != id {
		return Attachment{}, ErrAttachmentNotFound
	}
	return r.entry, nil
}

type anchorProvider func(string, *string) (Inspection, error)

func (p anchorProvider) InspectWorkspace(_ context.Context, path string, expected *string) (Inspection, error) {
	return p(path, expected)
}

func anchorService(t *testing.T) (*Service, string, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "registered")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "--initial-branch=main"},
		{"-c", "user.name=Anchor Fixture", "-c", "user.email=anchors@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "initial"},
	} {
		cmd := exec.Command(git, append([]string{"-C", root}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_NOSYSTEM=1"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Git fixture: %v: %s", err, out)
		}
	}
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	device, inode, ok := fileIdentity(info)
	if !ok {
		t.Fatal("fixture does not expose device/inode")
	}
	entry := Attachment{SubjectID: "owner", ID: "workspace", CanonicalRoot: root,
		ProviderID: "provisioned", FileDevice: device, FileInode: inode}
	provider := anchorProvider(func(path string, expected *string) (Inspection, error) {
		if path != root || expected == nil || *expected != entry.ProviderID {
			t.Fatalf("unexpected workspace inspection path or identity")
		}
		return Inspection{CanonicalRoot: root, ProviderID: entry.ProviderID, Compatible: true}, nil
	})
	return NewService(provider, anchorRepository{entry: entry}, nil, nil), root, git
}

func TestWorkspaceAnchorEntryPoints(t *testing.T) {
	service, _, _ := anchorService(t)
	ctx := t.Context()
	discovery, err := service.DiscoverAnchors(ctx, "owner", "workspace")
	if err != nil || discovery.Repo == "" || discovery.Worktree == "" ||
		!slices.Equal(discovery.Worktrees, []anchors.Ref{discovery.Worktree}) {
		t.Fatalf("workspace discovery = %+v, %v", discovery, err)
	}
	roadmap := anchors.RoadmapAnchors{TaskID: "E18-T9"}
	refs, err := service.SessionAnchorRefs(ctx, "owner", "workspace", roadmap)
	if err != nil || len(refs) != 4 || refs[0] != discovery.Repo || refs[1] != discovery.Worktree ||
		refs[3] != "aq:aquarium:task:E18-T9" {
		t.Fatalf("workspace session refs = %v, %v", refs, err)
	}
	if refs, err := service.SessionAnchorRefs(ctx, "other subject", "workspace", roadmap); !errors.Is(err, ErrReattachRequired) || len(refs) != 0 {
		t.Errorf("foreign attachment resolved: %v, %v", refs, err)
	}
}

func TestWorkspaceAnchorsRejectReplacementAfterRevalidation(t *testing.T) {
	service, root, _ := anchorService(t)
	displaced := root + "-displaced"
	service.provider = anchorProvider(func(_ string, expected *string) (Inspection, error) {
		if err := os.Rename(root, displaced); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
		// The provider still names the same directory Revalidate opened.
		return Inspection{CanonicalRoot: displaced, ProviderID: *expected, Compatible: true}, nil
	})
	_, err := withAnchorRoot(t.Context(), service, "owner", "workspace", func(context.Context, *os.File) (int, error) {
		t.Fatal("replacement root reached Git query")
		return 0, nil
	})
	if !errors.Is(err, ErrReattachRequired) {
		t.Fatalf("root replacement = %v", err)
	}
}

func TestWorkspaceAnchorsRejectReplacementDuringGit(t *testing.T) {
	for _, mode := range []string{"discovery", "session"} {
		t.Run(mode, func(t *testing.T) {
			service, root, realGit := anchorService(t)
			bin := t.TempDir()
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("GUL_TEST_ANCHOR_REAL_GIT", realGit)
			t.Setenv("GUL_TEST_ANCHOR_ROOT", root)
			t.Setenv("GUL_TEST_ANCHOR_MODE", mode)
			script := `#!/bin/sh
set -eu
"$GUL_TEST_ANCHOR_REAL_GIT" "$@"
if [ "$GUL_TEST_ANCHOR_MODE:$8" = discovery:worktree ] ||
   [ "$GUL_TEST_ANCHOR_MODE:$8:$9" = session:rev-parse:--verify ]; then
    /bin/mv "$GUL_TEST_ANCHOR_ROOT" "$GUL_TEST_ANCHOR_ROOT-displaced"
    /bin/mkdir "$GUL_TEST_ANCHOR_ROOT"
fi
`
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			if mode == "discovery" {
				got, err := service.DiscoverAnchors(t.Context(), "owner", "workspace")
				if !errors.Is(err, ErrReattachRequired) || got.Repo != "" || got.Worktree != "" || len(got.Worktrees) != 0 {
					t.Fatalf("replacement discovery returned %+v: %v", got, err)
				}
			} else {
				got, err := service.SessionAnchorRefs(t.Context(), "owner", "workspace", anchors.RoadmapAnchors{})
				if !errors.Is(err, ErrReattachRequired) || len(got) != 0 {
					t.Fatalf("replacement session returned %v: %v", got, err)
				}
			}
			if _, err := os.Stat(root + "-displaced"); err != nil {
				t.Fatalf("fixture did not replace the registered directory: %v", err)
			}
		})
	}
}
