package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateRootComparisonResolvesFutureDirectoryAncestor(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(child, alias); err != nil {
		t.Fatal(err)
	}
	if !privateDirectoriesOverlap(root, filepath.Join(alias, "future", "replay")) {
		t.Fatal("future private directory escaped through parent alias")
	}
}

func TestRuntimePrivateMaterialCannotOverlapWorkspaceRoots(t *testing.T) {
	r, db, _, _, _, _ := adoptionV2Fixture(t)
	for _, field := range []string{"replay", "images"} {
		t.Run(field, func(t *testing.T) {
			c := r.config
			private := filepath.Join(c.Roots[0], "private-inputs")
			if field == "replay" {
				c.V2WriteRoot = private
			} else {
				c.InputRoot = private
			}
			runtime, err := NewRuntimeV2(db, c, c.V2Caps)
			if err == nil || runtime != nil {
				t.Fatal("workspace exposed private material root", err)
			}
		})
	}
}

func TestRuntimePrivateMaterialRejectsWorkspaceAliases(t *testing.T) {
	r, db, _, _, _, _ := adoptionV2Fixture(t)
	for _, field := range []string{"replay", "images"} {
		private := r.config.V2WriteRoot
		if field == "images" {
			private = r.config.InputRoot
		}
		if private == "" {
			private = filepath.Join(t.TempDir(), "inputs")
		}
		if err := os.MkdirAll(private, 0700); err != nil {
			t.Fatal(err)
		}
		alias := filepath.Join(t.TempDir(), "workspace-alias")
		if err := os.Symlink(filepath.Dir(private), alias); err != nil {
			t.Fatal(err)
		}
		inside := filepath.Join(private, "workspace")
		if err := os.MkdirAll(inside, 0700); err != nil {
			t.Fatal(err)
		}
		childAlias := filepath.Join(t.TempDir(), "workspace-child-alias")
		if err := os.Symlink(inside, childAlias); err != nil {
			t.Fatal(err)
		}
		cases := map[string]string{"symlink-parent": alias, "reverse": inside, "symlink-child": childAlias}
		caseAlias := filepath.Join(filepath.Dir(private), strings.ToUpper(filepath.Base(private)))
		if a, err := os.Stat(caseAlias); err == nil {
			b, err := os.Stat(private)
			if err == nil && os.SameFile(a, b) {
				cases["case-alias"] = caseAlias
			}
		}
		valid := r.config
		if field == "images" {
			valid.InputRoot = private
		}
		current, err := NewRuntimeV2(db, valid, valid.V2Caps)
		if err != nil {
			t.Fatal(err)
		}
		for name, root := range cases {
			t.Run(field+"/"+name, func(t *testing.T) {
				if err := current.Features(nil).Workspace.ValidateRoots([]string{root}); err == nil {
					t.Error("saved-root policy admitted private alias")
				}
				c := r.config
				c.Roots = []string{root}
				if field == "images" {
					c.InputRoot = private
				}
				runtime, err := NewRuntimeV2(db, c, c.V2Caps)
				if err == nil || runtime != nil {
					t.Fatal("workspace alias exposed private material", err)
				}
			})
		}
	}
}
