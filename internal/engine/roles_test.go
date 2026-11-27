package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveWorkspaceRoleSafetyAndRendering(t *testing.T) {
	wsDir := t.TempDir()
	eng := New(newMemMetaStore(wsDir), nil, nil, t.TempDir())
	ctx := context.Background()

	// Valid workspace Role write
	saved, err := eng.SaveWorkspaceRole(ctx, "subj-1", SaveRoleParams{
		WorkspaceID:    "ws-1",
		Name:           "code-reviewer",
		Driver:         "claude-wire",
		Model:          "claude-opus-4-6",
		Effort:         "high",
		Access:         "read_only",
		ApprovalPolicy: "auto_deny",
		Instructions:   "Review code carefully and report findings.",
	})
	if err != nil {
		t.Fatalf("SaveWorkspaceRole failed: %v", err)
	}
	if saved.Name != "code-reviewer" || saved.Source != "workspace" || saved.Access != "read_only" {
		t.Fatalf("unexpected saved role: %+v", saved)
	}
	raw, err := os.ReadFile(filepath.Join(wsDir, ".dolgorae", "roles", "code-reviewer.md"))
	if err != nil {
		t.Fatalf("read written role file: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, `name: "code-reviewer"`) || !strings.Contains(text, `driver: "claude-wire"`) || !strings.Contains(text, "Review code carefully") {
		t.Fatalf("unexpected role markdown:\n%s", text)
	}

	// Invalid names, unknown drivers, unattached workspace, and empty instructions must fail closed
	for _, bad := range []SaveRoleParams{
		{WorkspaceID: "ws-1", Name: "../escape", Access: "read_only", Instructions: "x"},
		{WorkspaceID: "ws-1", Name: "BadUpper", Access: "read_only", Instructions: "x"},
		{WorkspaceID: "ws-1", Name: "ok-role", Driver: "unknown-driver", Access: "read_only", Instructions: "x"},
		{WorkspaceID: "ws-1", Name: "ok-role", Access: "root_all", Instructions: "x"},
		{WorkspaceID: "ws-1", Name: "ok-role", Access: "read_only", ApprovalPolicy: "always_allow", Instructions: "x"},
		{WorkspaceID: "ws-1", Name: "ok-role", Access: "read_only", Instructions: "   "},
		{WorkspaceID: "ws-1", Name: "ok-role", Model: "bad\n---", Access: "read_only", Instructions: "x"},
	} {
		if _, err := eng.SaveWorkspaceRole(ctx, "subj-1", bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("expected ErrInvalid for %+v, got %v", bad, err)
		}
	}
	if _, err := eng.SaveWorkspaceRole(ctx, "subj-1", SaveRoleParams{
		WorkspaceID: "missing-ws", Name: "ok-role", Access: "read_only", Instructions: "x",
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unattached workspace, got %v", err)
	}

	// Symlink target escape must be refused
	outsideFile := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outsideFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(wsDir, ".dolgorae", "roles", "linked-role.md")
	if err := os.Symlink(outsideFile, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.SaveWorkspaceRole(ctx, "subj-1", SaveRoleParams{
		WorkspaceID: "ws-1", Name: "linked-role", Access: "read_only", Instructions: "overwrite attempt",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid on symlink role target, got %v", err)
	}
	gotOutside, _ := os.ReadFile(outsideFile)
	if string(gotOutside) != "keep" {
		t.Fatalf("symlink escape overwrote outside file: %q", string(gotOutside))
	}

	// M2: Role with output_schema must not be silently overwritten/stripped
	existing := "---\nname: structured\naccess: read_only\napproval_policy: interactive\noutput_schema:\n  type: object\n---\nKeep schema.\n"
	if err := os.WriteFile(filepath.Join(wsDir, ".dolgorae", "roles", "structured.md"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.SaveWorkspaceRole(ctx, "subj-1", SaveRoleParams{
		WorkspaceID: "ws-1", Name: "structured", Access: "read_only", Instructions: "Updated without schema",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid when overwriting role with output_schema, got %v", err)
	}
}
